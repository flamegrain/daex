package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// SysDoctorCheck describes a single Linux kernel / eBPF / gateway health check.
type SysDoctorCheck struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"` // "ok" | "warn" | "err"
	Value   string `json:"value"`
	Detail  string `json:"detail"`
	Fixable bool   `json:"fixable,omitempty"`
	FixID   string `json:"fixId,omitempty"`
}

func parseKernelMajorMinor(rel string) (int, int) {
	parts := strings.Split(strings.TrimSpace(rel), ".")
	if len(parts) < 2 {
		return 0, 0
	}
	maj, _ := strconv.Atoi(parts[0])
	minStr := parts[1]
	for i, ch := range minStr {
		if ch < '0' || ch > '9' {
			minStr = minStr[:i]
			break
		}
	}
	min, _ := strconv.Atoi(minStr)
	return maj, min
}

func runSystemDoctor(ctx context.Context, o Options) []SysDoctorCheck {
	checks := make([]SysDoctorCheck, 0, 8)

	// 1. Kernel version (>= 5.17 recommended for full eBPF dae)
	kRel := "unknown"
	if out, err := exec.CommandContext(ctx, "uname", "-r").Output(); err == nil {
		kRel = strings.TrimSpace(string(out))
	}
	maj, min := parseKernelMajorMinor(kRel)
	if maj > 5 || (maj == 5 && min >= 17) {
		checks = append(checks, SysDoctorCheck{
			ID: "kernel", Title: "Linux Kernel (eBPF)", Status: "ok", Value: kRel,
			Detail: "内核版本满足 dae eBPF 透明代理要求 (>= 5.17)",
		})
	} else {
		checks = append(checks, SysDoctorCheck{
			ID: "kernel", Title: "Linux Kernel (eBPF)", Status: "err", Value: kRel,
			Detail: "dae 需要 Linux 内核 >= 5.17，建议升级内核",
		})
	}

	// 2. Kernel BTF support
	if _, err := os.Stat("/sys/kernel/btf/vmlinux"); err == nil {
		checks = append(checks, SysDoctorCheck{
			ID: "btf", Title: "Kernel BTF (/sys/kernel/btf/vmlinux)", Status: "ok", Value: "Enabled",
			Detail: "CO-RE eBPF BTF 已就绪",
		})
	} else {
		checks = append(checks, SysDoctorCheck{
			ID: "btf", Title: "Kernel BTF (/sys/kernel/btf/vmlinux)", Status: "err", Value: "Missing",
			Detail: "缺少 BTF 支持，dae 将无法加载 eBPF 程序，请确认内核开启 CONFIG_DEBUG_INFO_BTF=y",
		})
	}

	// 3. IPv4 Forwarding
	v4Fwd := "0"
	if b, err := os.ReadFile("/proc/sys/net/ipv4/ip_forward"); err == nil {
		v4Fwd = strings.TrimSpace(string(b))
	}
	if v4Fwd == "1" {
		checks = append(checks, SysDoctorCheck{
			ID: "ip_forward", Title: "IPv4 Forwarding", Status: "ok", Value: "1 (Enabled)",
			Detail: "透明网关数据包转发已开启",
		})
	} else {
		checks = append(checks, SysDoctorCheck{
			ID: "ip_forward", Title: "IPv4 Forwarding", Status: "warn", Value: v4Fwd,
			Detail: "未开启 net.ipv4.ip_forward=1，旁路由/网关模式下局域网设备无法转发流量",
			Fixable: true, FixID: "enable_ip_forward",
		})
	}

	// 4. Conntrack Accounting (per-device byte stats)
	if isConntrackAcctEnabled() {
		checks = append(checks, SysDoctorCheck{
			ID: "conntrack_acct", Title: "Conntrack Traffic Accounting", Status: "ok", Value: "1 (Enabled)",
			Detail: "已开启单连接与按设备字节级流量统计 (nf_conntrack_acct=1)",
		})
	} else {
		checks = append(checks, SysDoctorCheck{
			ID: "conntrack_acct", Title: "Conntrack Traffic Accounting", Status: "warn", Value: "0 (Disabled)",
			Detail: "开启 net.netfilter.nf_conntrack_acct=1 后可在「活跃连接」统计每台设备的真实流量 (MB/GB)",
			Fixable: true, FixID: "enable_conntrack_acct",
		})
	}

	// 5. NTP / System Clock Sync (critical for VMess / TLS)
	ntpVal := "unknown"
	ntpStatus := "ok"
	ntpDetail := "系统时间正常"
	if out, err := exec.CommandContext(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value").Output(); err == nil {
		synced := strings.TrimSpace(string(out))
		if synced == "yes" {
			ntpVal = "NTP Synced"
			ntpDetail = "时钟已与 NTP 同步，VMess/TLS 握手无漂移风险"
		} else {
			ntpVal = "Unsynced"
			ntpStatus = "warn"
			ntpDetail = "NTP 未同步，时钟偏移超过 90 秒会导致 VMess 协议和 TLS 证书握手失败"
		}
	} else {
		ntpVal = time.Now().Format("15:04:05 MST")
	}
	checks = append(checks, SysDoctorCheck{
		ID: "ntp", Title: "System Clock / NTP", Status: ntpStatus, Value: ntpVal, Detail: ntpDetail,
	})

	// 6. Port 53 listener check (systemd-resolved / dnsmasq awareness)
	p53Detail := "未发现冲突的本地 53 端口监听"
	p53Val := "Clear"
	p53Status := "ok"
	if out, err := exec.CommandContext(ctx, "ss", "-tulnp").Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, ":53 ") || strings.Contains(line, ":53\t") {
				if strings.Contains(line, "systemd-resolve") {
					p53Val = "systemd-resolved"
					p53Detail = "systemd-resolved 正在监听 53 端口；若启用 dae dns.bind，请确认无端口冲突"
					p53Status = "ok"
				} else if strings.Contains(line, "dnsmasq") {
					p53Val = "dnsmasq"
					p53Detail = "dnsmasq 正在监听 53 端口（请确认 pname(dnsmasq) -> must_direct 已配置）"
				}
				break
			}
		}
	}
	checks = append(checks, SysDoctorCheck{
		ID: "port53", Title: "DNS Port 53 Listener", Status: p53Status, Value: p53Val, Detail: p53Detail,
	})

	// 7. File Descriptor Limit
	var rlim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rlim); err == nil {
		status := "ok"
		detail := "文件描述符上限充足"
		if rlim.Cur < 4096 {
			status = "warn"
			detail = "当前进程文件描述符上限偏低 (< 4096)，高并发时建议调高 LimitNOFILE"
		}
		checks = append(checks, SysDoctorCheck{
			ID: "nofile", Title: "File Descriptor Limit", Status: status,
			Value: fmt.Sprintf("%d / %d", rlim.Cur, rlim.Max), Detail: detail,
		})
	}

	// 8. GeoSite / GeoIP Asset Files
	geoDir := "/usr/local/share/dae"
	_, gsErr := os.Stat(filepath.Join(geoDir, "geosite.dat"))
	_, giErr := os.Stat(filepath.Join(geoDir, "geoip.dat"))
	if gsErr == nil && giErr == nil {
		checks = append(checks, SysDoctorCheck{
			ID: "geodata", Title: "GeoSite & GeoIP Assets", Status: "ok", Value: "Present",
			Detail: "geosite.dat 与 geoip.dat 规则库文件齐全",
		})
	} else {
		checks = append(checks, SysDoctorCheck{
			ID: "geodata", Title: "GeoSite & GeoIP Assets", Status: "warn", Value: "Incomplete",
			Detail: "缺少部分地理规则库文件，请前往「更新中心」一键更新规则库",
		})
	}

	return checks
}

func handleSystemDoctor(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		checks := runSystemDoctor(ctx, o)
		okCount, warnCount, errCount := 0, 0, 0
		for _, c := range checks {
			switch c.Status {
			case "ok":
				okCount++
			case "warn":
				warnCount++
			case "err":
				errCount++
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"checks":    checks,
			"summary":   map[string]int{"ok": okCount, "warn": warnCount, "err": errCount},
			"checkedAt": time.Now().Format("15:04:05"),
		})
	}
}

func handleSystemDoctorFix(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			FixID string `json:"fixId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()

		var sysctlKey string
		switch strings.TrimSpace(req.FixID) {
		case "enable_ip_forward":
			sysctlKey = "net.ipv4.ip_forward=1"
		case "enable_conntrack_acct":
			sysctlKey = "net.netfilter.nf_conntrack_acct=1"
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported fixId"})
			return
		}

		out, err := exec.CommandContext(ctx, "sysctl", "-w", sysctlKey).CombinedOutput()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("sysctl failed: %s", strings.TrimSpace(string(out)))})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "system.doctor.fix", sysctlKey, "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"checks": runSystemDoctor(ctx, o),
		})
	}
}
