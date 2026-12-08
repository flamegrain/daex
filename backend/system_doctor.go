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
		val := "0 (Disabled)"
		detail := "开启 net.netfilter.nf_conntrack_acct=1 后可在「设备管理 / 活跃连接」统计每台设备的真实流量 (MB/GB)"
		if _, err := os.Stat("/proc/sys/net/netfilter/nf_conntrack_acct"); os.IsNotExist(err) {
			val = "Module Unloaded"
			detail = "内核模块 nf_conntrack 尚未加载，点击修复将自动加载模块并开启字节级流量统计"
		}
		checks = append(checks, SysDoctorCheck{
			ID: "conntrack_acct", Title: "Conntrack Traffic Accounting", Status: "warn", Value: val,
			Detail:  detail,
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

	// 9. Tailscale × dae Coexistence Guard (auto-detected when Tailscale or tailscale0 is present)
	tsStatus := buildTailscaleStatus(ctx, o)
	if tsStatus.Installed || tsStatus.DaeAudit.Tailscale0InDae || tsStatus.DaeAudit.Tailscale0Exists {
		docStatus := "ok"
		if tsStatus.DaeAudit.Status == "danger" {
			docStatus = "err"
		} else if tsStatus.DaeAudit.Status == "warn" {
			docStatus = "warn"
		}
		checks = append(checks, SysDoctorCheck{
			ID:      "tailscale_coexistence",
			Title:   "Tailscale × dae Coexistence Guard",
			Status:  docStatus,
			Value:   fmt.Sprintf("%s (%d/100)", tsStatus.BackendState, tsStatus.DaeAudit.Score),
			Detail:  tsStatus.DaeAudit.Summary,
			Fixable: tsStatus.DaeAudit.CanOneClickFix,
			FixID:   "fix_tailscale_dae",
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

func findSbinTool(name string) (string, bool) {
	if p, err := exec.LookPath(name); err == nil {
		return p, true
	}
	for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin"} {
		cand := filepath.Join(dir, name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, true
		}
	}
	return "", false
}

func writeSysctlValue(ctx context.Context, procPath, sysctlKey, val string) error {
	// Prefer direct procfs write (fast, zero-dependency, clear error)
	if err := os.WriteFile(procPath, []byte(val+"\n"), 0644); err == nil {
		return nil
	} else if sysctlBin, ok := findSbinTool("sysctl"); ok {
		out, cmdErr := exec.CommandContext(ctx, sysctlBin, "-w", sysctlKey+"="+val).CombinedOutput()
		if cmdErr == nil {
			return nil
		}
		msg := strings.TrimSpace(string(out))
		if strings.Contains(strings.ToLower(msg), "read-only file system") || strings.Contains(strings.ToLower(err.Error()), "read-only file system") {
			return fmt.Errorf("内核参数目录 /proc/sys 为只读（若通过 systemd 运行，请移除 daex.service 中的 ProtectKernelTunables=true 后重启服务）")
		}
		return fmt.Errorf("sysctl failed: %s", msg)
	} else {
		if strings.Contains(strings.ToLower(err.Error()), "read-only file system") {
			return fmt.Errorf("内核参数目录 /proc/sys 为只读（若通过 systemd 运行，请移除 daex.service 中的 ProtectKernelTunables=true 后重启服务）")
		}
		return err
	}
}

func ensureConntrackHook(ctx context.Context) {
	// Linux 5.1+ uses lazy nf_conntrack hook registration: /proc/net/nf_conntrack
	// remains empty unless at least one netfilter rule references `ct`.
	if nftBin, ok := findSbinTool("nft"); ok {
		if out, err := exec.CommandContext(ctx, nftBin, "list", "ruleset").Output(); err == nil {
			if strings.Contains(string(out), "ct ") {
				return
			}
		}
		script := "table inet daex_conntrack {\n  chain track {\n    type filter hook prerouting priority 0; policy accept;\n    ct state new accept\n  }\n}\n"
		cmd := exec.CommandContext(ctx, nftBin, "-f", "-")
		cmd.Stdin = strings.NewReader(script)
		_ = cmd.Run()
		return
	}
	if raw, err := os.ReadFile("/proc/net/nf_conntrack"); err == nil && len(strings.TrimSpace(string(raw))) > 0 {
		return
	}
	if iptBin, ok := findSbinTool("iptables"); ok {
		if err := exec.CommandContext(ctx, iptBin, "-C", "INPUT", "-m", "conntrack", "--ctstate", "NEW", "-j", "ACCEPT").Run(); err != nil {
			_ = exec.CommandContext(ctx, iptBin, "-A", "INPUT", "-m", "conntrack", "--ctstate", "NEW", "-j", "ACCEPT").Run()
		}
	}
}

func enableConntrackAcct(ctx context.Context) error {
	const procPath = "/proc/sys/net/netfilter/nf_conntrack_acct"
	// Step 1: Load nf_conntrack kernel module if procfs entry doesn't exist yet
	if _, err := os.Stat(procPath); os.IsNotExist(err) {
		modprobeBin, ok := findSbinTool("modprobe")
		if !ok {
			return fmt.Errorf("内核模块 nf_conntrack 未加载，且未找到 modprobe 命令")
		}
		if out, modErr := exec.CommandContext(ctx, modprobeBin, "nf_conntrack").CombinedOutput(); modErr != nil {
			return fmt.Errorf("加载 nf_conntrack 内核模块失败: %s", strings.TrimSpace(string(out)))
		}
	}
	// Best-effort persist module load across reboots
	if info, statErr := os.Stat("/etc/modules-load.d"); statErr == nil && info.IsDir() {
		_ = os.WriteFile("/etc/modules-load.d/daex-conntrack.conf", []byte("nf_conntrack\n"), 0644)
	}

	// Step 2: Enable byte accounting
	if err := writeSysctlValue(ctx, procPath, "net.netfilter.nf_conntrack_acct", "1"); err != nil {
		return err
	}
	// Best-effort persist sysctl across reboots
	if info, statErr := os.Stat("/etc/sysctl.d"); statErr == nil && info.IsDir() {
		_ = os.WriteFile("/etc/sysctl.d/99-daex-conntrack.conf", []byte("net.netfilter.nf_conntrack_acct = 1\n"), 0644)
	}

	// Step 3: Ensure netfilter conntrack hook is active on Linux 5.1+
	ensureConntrackHook(ctx)
	return nil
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
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()

		var auditTarget string
		switch strings.TrimSpace(req.FixID) {
		case "enable_ip_forward":
			auditTarget = "net.ipv4.ip_forward=1"
			if err := writeSysctlValue(ctx, "/proc/sys/net/ipv4/ip_forward", "net.ipv4.ip_forward", "1"); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			if info, statErr := os.Stat("/etc/sysctl.d"); statErr == nil && info.IsDir() {
				_ = os.WriteFile("/etc/sysctl.d/99-daex-forward.conf", []byte("net.ipv4.ip_forward = 1\n"), 0644)
			}
		case "enable_conntrack_acct":
			auditTarget = "net.netfilter.nf_conntrack_acct=1"
			if err := enableConntrackAcct(ctx); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
		case "fix_tailscale_dae":
			auditTarget = "tailscale_dae_guard"
			ts0Exists, _ := isTailscaleInterfaceUp()
			prefs := loadTailscalePrefs(filepath.Dir(o.DaeConfig))
			attach := prefs.ExitNodeProxyViaDae && ts0Exists
			if _, _, _, err := applyDaeModelSafelyWithRollback(ctx, o, "doctor-ts", func(m *DaeConfigModel) (bool, []string) {
				return applyTailscaleGuardToModel(m, attach, ts0Exists)
			}); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported fixId"})
			return
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "system.doctor.fix", auditTarget, "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"checks": runSystemDoctor(ctx, o),
		})
	}
}
