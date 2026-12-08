package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// InitSystemType identifies the host service manager.
type InitSystemType string

const (
	InitSystemd InitSystemType = "systemd"
	InitProcd   InitSystemType = "procd"
	InitGeneric InitSystemType = "generic"
)

// OSPlatformInfo summarizes the detected host OS, init system, filesystem, and memory posture.
type OSPlatformInfo struct {
	InitSystem     InitSystemType `json:"initSystem"`     // systemd | procd | generic
	Distro         string         `json:"distro"`         // e.g. "Debian GNU/Linux 13", "OpenWrt 24.10"
	Arch           string         `json:"arch"`           // amd64 | arm64
	Kernel         string         `json:"kernel"`         // uname -r
	IsOpenWrt      bool           `json:"isOpenWrt"`      // true on OpenWrt / ImmortalWrt
	IsReadOnlyRoot bool           `json:"isReadOnlyRoot"` // true when root uses SquashFS + OverlayFS / ro mount
	TotalMemMB     int64          `json:"totalMemMb"`
	AvailMemMB     int64          `json:"availMemMb"`
	ZramTotalMB    int64          `json:"zramTotalMb"`
	LowMemMode     bool           `json:"lowMemMode"`
	LowMemSetting  string         `json:"lowMemSetting"` // auto | on | off
	MemLimitMB     int64          `json:"memLimitMb"`
	GoHeapAllocMB  float64        `json:"goHeapAllocMb"`
	GoSysMB        float64        `json:"goSysMb"`
	HasWifi        bool           `json:"hasWifi"`
	HasUci         bool           `json:"hasUci"`
	HasNmcli       bool           `json:"hasNmcli"`
}

var (
	initSysOnce   sync.Once
	cachedInitSys InitSystemType
)

// detectInitSystem identifies whether the host runs systemd (Debian/Ubuntu/Armbian),
// procd (OpenWrt/ImmortalWrt), or a generic/container environment.
func detectInitSystem() InitSystemType {
	initSysOnce.Do(func() {
		// 1. systemd is active when /run/systemd/system exists and systemctl is available
		if fi, err := os.Stat("/run/systemd/system"); err == nil && fi.IsDir() {
			if _, lookErr := exec.LookPath("systemctl"); lookErr == nil {
				cachedInitSys = InitSystemd
				return
			}
		}
		// 2. OpenWrt / ImmortalWrt procd
		if _, err := os.Stat("/etc/openwrt_release"); err == nil {
			cachedInitSys = InitProcd
			return
		}
		if _, err := os.Stat("/sbin/procd"); err == nil {
			cachedInitSys = InitProcd
			return
		}
		if _, err := exec.LookPath("ubus"); err == nil {
			if _, initErr := os.Stat("/etc/init.d"); initErr == nil {
				cachedInitSys = InitProcd
				return
			}
		}
		// 3. Fallback: if systemctl binary exists (e.g. non-standard container)
		if _, lookErr := exec.LookPath("systemctl"); lookErr == nil {
			cachedInitSys = InitSystemd
			return
		}
		cachedInitSys = InitGeneric
	})
	return cachedInitSys
}

// sanitizeServiceName ensures service names passed to init scripts contain only safe chars.
func sanitizeServiceName(name string) string {
	s := strings.TrimSpace(name)
	s = strings.TrimSuffix(s, ".service")
	if s == "" {
		return "dae"
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "dae"
	}
	return b.String()
}

// osServiceIsActive reports whether the named service is currently active/running
// across systemd, OpenWrt procd, and generic hosts.
func osServiceIsActive(ctx context.Context, serviceName string) bool {
	svc := sanitizeServiceName(serviceName)
	switch detectInitSystem() {
	case InitSystemd:
		out, err := exec.CommandContext(ctx, "systemctl", "is-active", svc).Output()
		return err == nil && strings.TrimSpace(string(out)) == "active"
	case InitProcd:
		props := getProcdServiceProps(ctx, svc)
		return props["ActiveState"] == "active"
	default:
		return findPIDByName(ctx, svc) > 0
	}
}

// osServiceAction executes start | stop | restart | reload | enable | disable against
// systemd or OpenWrt procd init scripts.
func osServiceAction(ctx context.Context, serviceName, action string) (string, error) {
	svc := sanitizeServiceName(serviceName)
	act := strings.ToLower(strings.TrimSpace(action))
	switch act {
	case "start", "stop", "restart", "reload", "enable", "disable":
	default:
		return "", fmt.Errorf("unsupported service action: %s", action)
	}

	switch detectInitSystem() {
	case InitSystemd:
		out, err := exec.CommandContext(ctx, "systemctl", act, svc).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	case InitProcd:
		script := filepath.Join("/etc/init.d", svc)
		if _, statErr := os.Stat(script); statErr != nil {
			return "", fmt.Errorf("procd init script not found: %s", script)
		}
		out, err := exec.CommandContext(ctx, script, act).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	default:
		if act == "reload" && svc == "dae" {
			out, err := exec.CommandContext(ctx, "dae", "reload").CombinedOutput()
			return strings.TrimSpace(string(out)), err
		}
		return "", fmt.Errorf("no supported init system available for %s %s", act, svc)
	}
}

// osServiceEnableAndStart enables and immediately starts a service (used for tailscaled, etc.).
func osServiceEnableAndStart(ctx context.Context, serviceName string) (string, error) {
	svc := sanitizeServiceName(serviceName)
	switch detectInitSystem() {
	case InitSystemd:
		out, err := exec.CommandContext(ctx, "systemctl", "enable", "--now", svc).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	case InitProcd:
		_, _ = osServiceAction(ctx, svc, "enable")
		return osServiceAction(ctx, svc, "start")
	default:
		return "", fmt.Errorf("no supported init system to start %s", svc)
	}
}

// osServiceProps returns normalized systemd-compatible property keys:
// ActiveState, SubState, MainPID, ActiveEnterTimestamp, UnitFileState, MemoryCurrent, CPUUsageNSec.
func osServiceProps(ctx context.Context, serviceName string) map[string]string {
	svc := sanitizeServiceName(serviceName)
	switch detectInitSystem() {
	case InitSystemd:
		return getSystemdPropsRaw(ctx, svc)
	case InitProcd:
		return getProcdServiceProps(ctx, svc)
	default:
		res := map[string]string{
			"ActiveState": "inactive",
			"SubState":    "dead",
			"MainPID":     "0",
		}
		if pid := findPIDByName(ctx, svc); pid > 0 {
			res["ActiveState"] = "active"
			res["SubState"] = "running"
			res["MainPID"] = strconv.Itoa(pid)
			if mem := readProcVmRSSBytes(pid); mem > 0 {
				res["MemoryCurrent"] = strconv.FormatUint(mem, 10)
			}
		}
		return res
	}
}

func getSystemdPropsRaw(ctx context.Context, serviceName string) map[string]string {
	res := make(map[string]string)
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	out, err := exec.CommandContext(c, "systemctl", "show", serviceName,
		"--property=ActiveState,SubState,MainPID,ActiveEnterTimestamp,UnitFileState,MemoryCurrent,CPUUsageNSec").Output()
	if err != nil {
		return res
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			res[k] = v
		}
	}
	return res
}

// parseProcdUbusServiceList parses `ubus call service list '{"name":"<svc>"}'` JSON output.
func parseProcdUbusServiceList(raw []byte, serviceName string) (running bool, pid int) {
	if len(raw) == 0 {
		return false, 0
	}
	var top map[string]struct {
		Instances map[string]struct {
			Running bool `json:"running"`
			PID     int  `json:"pid"`
		} `json:"instances"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		return false, 0
	}
	entry, ok := top[serviceName]
	if !ok {
		for _, v := range top {
			entry = v
			ok = true
			break
		}
	}
	if !ok {
		return false, 0
	}
	for _, inst := range entry.Instances {
		if inst.Running {
			return true, inst.PID
		}
	}
	return false, 0
}

func getProcdServiceProps(ctx context.Context, serviceName string) map[string]string {
	res := map[string]string{
		"ActiveState":   "inactive",
		"SubState":      "dead",
		"MainPID":       "0",
		"UnitFileState": "disabled",
	}

	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// Check enabled status via /etc/init.d/<svc> enabled
	script := filepath.Join("/etc/init.d", serviceName)
	if _, err := os.Stat(script); err == nil {
		if exec.CommandContext(c, script, "enabled").Run() == nil {
			res["UnitFileState"] = "enabled"
		}
	}

	running := false
	pid := 0
	if out, err := exec.CommandContext(c, "ubus", "call", "service", "list", fmt.Sprintf(`{"name":"%s"}`, serviceName)).Output(); err == nil {
		running, pid = parseProcdUbusServiceList(out, serviceName)
	}
	if !running {
		// Fallback to pidof / /etc/init.d/<svc> running
		if p := findPIDByName(c, serviceName); p > 0 {
			running = true
			pid = p
		}
	}

	if running {
		res["ActiveState"] = "active"
		res["SubState"] = "running"
		if pid > 0 {
			res["MainPID"] = strconv.Itoa(pid)
			if mem := readProcVmRSSBytes(pid); mem > 0 {
				res["MemoryCurrent"] = strconv.FormatUint(mem, 10)
			}
			if startedAt := readProcStartTimeRFC3339(pid); startedAt != "" {
				res["ActiveEnterTimestamp"] = startedAt
			}
		}
	}
	return res
}

func findPIDByName(ctx context.Context, name string) int {
	if out, err := exec.CommandContext(ctx, "pidof", name).Output(); err == nil {
		fields := strings.Fields(strings.TrimSpace(string(out)))
		if len(fields) > 0 {
			if p, pErr := strconv.Atoi(fields[0]); pErr == nil && p > 0 {
				return p
			}
		}
	}
	return 0
}

// readProcVmRSSBytes reads VmRSS from /proc/<pid>/status in bytes.
func readProcVmRSSBytes(pid int) uint64 {
	if pid <= 0 {
		return 0
	}
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0
	}
	return parseProcStatusVmRSS(string(b))
}

func parseProcStatusVmRSS(statusText string) uint64 {
	for _, line := range strings.Split(statusText, "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kb, err := strconv.ParseUint(fields[1], 10, 64)
				if err == nil {
					return kb * 1024
				}
			}
		}
	}
	return 0
}

func readProcStartTimeRFC3339(pid int) string {
	fi, err := os.Stat(fmt.Sprintf("/proc/%d", pid))
	if err != nil {
		return ""
	}
	return fi.ModTime().Format(time.RFC3339)
}

// osReadServiceLogs retrieves recent service log lines via journalctl (systemd)
// or logread (OpenWrt procd).
func osReadServiceLogs(ctx context.Context, serviceName string, limit int) (raw []byte, source string, err error) {
	svc := sanitizeServiceName(serviceName)
	if limit <= 0 || limit > 2000 {
		limit = 200
	}
	switch detectInitSystem() {
	case InitSystemd:
		out, cmdErr := exec.CommandContext(ctx, "journalctl", "-u", svc, "-n", strconv.Itoa(limit), "--no-pager").CombinedOutput()
		return out, "journalctl (" + svc + ")", cmdErr
	case InitProcd:
		out, cmdErr := exec.CommandContext(ctx, "logread", "-e", svc, "-l", strconv.Itoa(limit)).CombinedOutput()
		return out, "logread (" + svc + ")", cmdErr
	default:
		if _, lookErr := exec.LookPath("logread"); lookErr == nil {
			out, cmdErr := exec.CommandContext(ctx, "logread", "-e", svc, "-l", strconv.Itoa(limit)).CombinedOutput()
			return out, "logread (" + svc + ")", cmdErr
		}
		out, cmdErr := exec.CommandContext(ctx, "journalctl", "-u", svc, "-n", strconv.Itoa(limit), "--no-pager").CombinedOutput()
		return out, "journalctl (" + svc + ")", cmdErr
	}
}

// osBuildLogStreamCommand constructs a streaming log command (`journalctl -f` or `logread -f`).
func osBuildLogStreamCommand(ctx context.Context, serviceName string, initialLines int) (*exec.Cmd, string) {
	svc := sanitizeServiceName(serviceName)
	if initialLines <= 0 || initialLines > 1000 {
		initialLines = 150
	}
	switch detectInitSystem() {
	case InitProcd:
		return exec.CommandContext(ctx, "logread", "-f", "-e", svc, "-l", strconv.Itoa(initialLines)), "logread SSE (" + svc + ")"
	default:
		return exec.CommandContext(ctx, "journalctl", "-u", svc, "-n", strconv.Itoa(initialLines), "-f", "--no-pager"), "journalctl SSE (" + svc + ")"
	}
}

// parseMemInfoMB extracts MemTotal and MemAvailable (in MiB) from /proc/meminfo text.
func parseMemInfoMB(meminfoText string) (totalMB int64, availMB int64) {
	var totalKB, availKB, freeKB, buffersKB, cachedKB int64
	scanner := bufio.NewScanner(strings.NewReader(meminfoText))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		val, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch fields[0] {
		case "MemTotal:":
			totalKB = val
		case "MemAvailable:":
			availKB = val
		case "MemFree:":
			freeKB = val
		case "Buffers:":
			buffersKB = val
		case "Cached:":
			cachedKB = val
		}
	}
	if availKB == 0 && freeKB > 0 {
		availKB = freeKB + buffersKB + cachedKB
	}
	return totalKB / 1024, availKB / 1024
}

func readHostMemInfoMB() (totalMB int64, availMB int64) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	return parseMemInfoMB(string(b))
}

func readZramTotalMB() int64 {
	b, err := os.ReadFile("/proc/swaps")
	if err != nil {
		return 0
	}
	var totalKB int64
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "/dev/zram") {
			fields := strings.Fields(line)
			if len(fields) >= 3 {
				if kb, convErr := strconv.ParseInt(fields[2], 10, 64); convErr == nil {
					totalKB += kb
				}
			}
		}
	}
	return totalKB / 1024
}

func detectReadOnlyRootFS() bool {
	b, err := os.ReadFile("/proc/mounts")
	if err != nil {
		return false
	}
	hasSquashOverlay := false
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		mnt, fsType, opts := fields[1], fields[2], fields[3]
		if mnt == "/" && fsType == "overlay" && strings.Contains(opts, "lowerdir=/rom") {
			hasSquashOverlay = true
		}
		if mnt == "/rom" && fsType == "squashfs" {
			hasSquashOverlay = true
		}
	}
	return hasSquashOverlay
}

func detectDistroPrettyName() string {
	for _, p := range []string{"/etc/os-release", "/etc/openwrt_release"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "PRETTY_NAME=") || strings.HasPrefix(line, "DISTRIB_DESCRIPTION=") {
				_, v, _ := strings.Cut(line, "=")
				v = strings.Trim(strings.TrimSpace(v), `"'`)
				if v != "" {
					return v
				}
			}
		}
	}
	return runtime.GOOS + "/" + runtime.GOARCH
}

func detectHasWifiHardware() bool {
	entries, err := os.ReadDir("/sys/class/ieee80211")
	if err == nil && len(entries) > 0 {
		return true
	}
	netEntries, err := os.ReadDir("/sys/class/net")
	if err == nil {
		for _, e := range netEntries {
			if _, statErr := os.Stat(filepath.Join("/sys/class/net", e.Name(), "wireless")); statErr == nil {
				return true
			}
		}
	}
	return false
}

func collectOSPlatformInfo() OSPlatformInfo {
	totalMB, availMB := readHostMemInfoMB()
	initSys := detectInitSystem()
	_, isOwr := os.Stat("/etc/openwrt_release")
	_, uciErr := exec.LookPath("uci")
	_, nmErr := exec.LookPath("nmcli")

	kRel := ""
	if out, err := exec.Command("uname", "-r").Output(); err == nil {
		kRel = strings.TrimSpace(string(out))
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)

	return OSPlatformInfo{
		InitSystem:     initSys,
		Distro:         detectDistroPrettyName(),
		Arch:           runtime.GOARCH,
		Kernel:         kRel,
		IsOpenWrt:      isOwr == nil || initSys == InitProcd,
		IsReadOnlyRoot: detectReadOnlyRootFS(),
		TotalMemMB:     totalMB,
		AvailMemMB:     availMB,
		ZramTotalMB:    readZramTotalMB(),
		LowMemMode:     isLowMemMode(),
		LowMemSetting:  getLowMemSetting(),
		MemLimitMB:     getConfiguredMemLimitMB(),
		GoHeapAllocMB:  float64(int(float64(ms.HeapAlloc)/(1024*1024)*10)) / 10.0,
		GoSysMB:        float64(int(float64(ms.Sys)/(1024*1024)*10)) / 10.0,
		HasWifi:        detectHasWifiHardware(),
		HasUci:         uciErr == nil,
		HasNmcli:       nmErr == nil,
	}
}
