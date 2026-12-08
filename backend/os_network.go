package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// OSCapabilities describes the host's hardware and network management capabilities.
// Frontend uses this to progressively reveal Router / Wi-Fi modules without cluttering wired VMs.
type OSCapabilities struct {
	InitSystem     InitSystemType `json:"initSystem"`
	IsOpenWrt      bool           `json:"isOpenWrt"`
	HasWifi        bool           `json:"hasWifi"`
	WifiInterfaces []string       `json:"wifiInterfaces"`
	HasUci         bool           `json:"hasUci"`
	HasNmcli       bool           `json:"hasNmcli"`
	HasIw          bool           `json:"hasIw"`
	CanManageWan   bool           `json:"canManageWan"`
	CanManageAp    bool           `json:"canManageAp"`
	DeviceRole     string         `json:"deviceRole"`     // "router" | "gateway"
	NetworkBackend string         `json:"networkBackend"` // "uci" | "nmcli" | "ip"
}

type OSNetInterface struct {
	Name  string   `json:"name"`
	MAC   string   `json:"mac"`
	IPv4  []string `json:"ipv4"`
	IPv6  []string `json:"ipv6"`
	State string   `json:"state"` // "up" | "down"
	Role  string   `json:"role"`  // "wan" | "lan" | "wifi" | "vpn" | "other"
	MTU   int      `json:"mtu"`
}

type OSWanConfig struct {
	Protocol  string   `json:"protocol"` // "dhcp" | "pppoe" | "static" | "wisp"
	Interface string   `json:"interface"`
	IP        string   `json:"ip"`
	Netmask   string   `json:"netmask"`
	Gateway   string   `json:"gateway"`
	DNS       []string `json:"dns"`
	PPPoEUser string   `json:"pppoeUser,omitempty"`
	Connected bool     `json:"connected"`
}

type OSLanConfig struct {
	Interface   string `json:"interface"`
	IP          string `json:"ip"`
	Netmask     string `json:"netmask"`
	DhcpEnabled bool   `json:"dhcpEnabled"`
	DhcpStart   int    `json:"dhcpStart"`
	DhcpLimit   int    `json:"dhcpLimit"`
}

type OSNetworkOverview struct {
	Capabilities      OSCapabilities   `json:"capabilities"`
	Wan               OSWanConfig      `json:"wan"`
	Lan               OSLanConfig      `json:"lan"`
	Interfaces        []OSNetInterface `json:"interfaces"`
	DefaultRouteIface string           `json:"defaultRouteIface"`
	DefaultGateway    string           `json:"defaultGateway"`
}

type WifiScanNetwork struct {
	SSID      string `json:"ssid"`
	BSSID     string `json:"bssid"`
	Signal    int    `json:"signal"` // 0..100%
	DBm       int    `json:"dbm"`
	Security  string `json:"security"` // "WPA3" | "WPA2/WPA3" | "WPA2" | "Open"
	Channel   int    `json:"channel"`
	Band      string `json:"band"` // "2.4G" | "5G"
	Connected bool   `json:"connected"`
}

type WifiAPConfig struct {
	Enabled    bool   `json:"enabled"`
	SSID       string `json:"ssid"`
	Password   string `json:"password"`
	Band       string `json:"band"`       // "dual" | "5g" | "2.4g"
	Encryption string `json:"encryption"` // "psk2" | "sae-mixed" | "none"
	Hidden     bool   `json:"hidden"`
	QRPayload  string `json:"qrPayload"`
}

type CaptiveBypassState struct {
	Active       bool   `json:"active"`
	RemainingSec int    `json:"remainingSec"`
	DurationSec  int    `json:"durationSec,omitempty"`
	StartedAt    string `json:"startedAt,omitempty"`
	ExpiresAt    string `json:"expiresAt,omitempty"`
}

type WifiStatusResponse struct {
	Available       bool               `json:"available"`
	UplinkConnected bool               `json:"uplinkConnected"`
	UplinkSSID      string             `json:"uplinkSsid"`
	UplinkSignal    int                `json:"uplinkSignal"`
	UplinkIP        string             `json:"uplinkIp"`
	AP              WifiAPConfig       `json:"ap"`
	CaptiveBypass   CaptiveBypassState `json:"captiveBypass"`
}

// Thread-safe captive portal temporary direct bypass manager.
var (
	captiveMu              sync.Mutex
	captiveActive          bool
	captiveStartedAt       time.Time
	captiveExpiresAt       time.Time
	captiveDurationSec     int
	captiveSavedConfigData []byte
	captiveTimer           *time.Timer
)

func detectWifiInterfaces() []string {
	var ifaces []string
	seen := make(map[string]bool)
	entries, err := os.ReadDir("/sys/class/net")
	if err == nil {
		for _, e := range entries {
			name := e.Name()
			if _, statErr := os.Stat(filepath.Join("/sys/class/net", name, "wireless")); statErr == nil {
				if !seen[name] {
					seen[name] = true
					ifaces = append(ifaces, name)
				}
			}
		}
	}
	sort.Strings(ifaces)
	return ifaces
}

func collectOSCapabilities() OSCapabilities {
	initSys := detectInitSystem()
	_, isOwrErr := os.Stat("/etc/openwrt_release")
	isOpenWrt := isOwrErr == nil || initSys == InitProcd
	_, uciErr := exec.LookPath("uci")
	_, nmErr := exec.LookPath("nmcli")
	_, iwErr := exec.LookPath("iw")
	_, iwinfoErr := exec.LookPath("iwinfo")

	hasUci := uciErr == nil
	hasNmcli := nmErr == nil
	hasIw := iwErr == nil || iwinfoErr == nil
	wifiIfaces := detectWifiInterfaces()
	hasWifi := len(wifiIfaces) > 0 || detectHasWifiHardware()

	backend := "ip"
	if isOpenWrt && hasUci {
		backend = "uci"
	} else if hasNmcli {
		backend = "nmcli"
	}

	canManageWan := (isOpenWrt && hasUci) || hasNmcli
	canManageAp := hasWifi && (hasUci || hasNmcli)
	deviceRole := "gateway"
	if isOpenWrt || hasWifi {
		deviceRole = "router"
	}

	return OSCapabilities{
		InitSystem:     initSys,
		IsOpenWrt:      isOpenWrt,
		HasWifi:        hasWifi,
		WifiInterfaces: wifiIfaces,
		HasUci:         hasUci,
		HasNmcli:       hasNmcli,
		HasIw:          hasIw,
		CanManageWan:   canManageWan,
		CanManageAp:    canManageAp,
		DeviceRole:     deviceRole,
		NetworkBackend: backend,
	}
}

func readDefaultRoute(ctx context.Context) (iface string, gw string) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, "ip", "-4", "route", "show", "default").Output()
	if err != nil {
		return "", ""
	}
	return parseDefaultRouteLine(string(out))
}

func parseDefaultRouteLine(output string) (iface string, gw string) {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 0 || fields[0] != "default" {
			continue
		}
		for i := 1; i < len(fields)-1; i++ {
			if fields[i] == "via" && gw == "" {
				gw = fields[i+1]
			}
			if fields[i] == "dev" && iface == "" {
				iface = fields[i+1]
			}
		}
		if iface != "" || gw != "" {
			break
		}
	}
	return iface, gw
}

func readSystemDNSServers() []string {
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil
	}
	var servers []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(b), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) >= 2 && fields[0] == "nameserver" {
			ip := fields[1]
			if !seen[ip] {
				seen[ip] = true
				servers = append(servers, ip)
			}
		}
	}
	return servers
}

func runUciGet(ctx context.Context, key string) string {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, "uci", "-q", "get", key).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func collectOSNetworkOverview(ctx context.Context) OSNetworkOverview {
	caps := collectOSCapabilities()
	defIface, defGw := readDefaultRoute(ctx)

	wifiSet := make(map[string]bool)
	for _, w := range caps.WifiInterfaces {
		wifiSet[w] = true
	}

	var ifList []OSNetInterface
	rawIfaces, _ := net.Interfaces()
	for _, ni := range rawIfaces {
		if (ni.Flags & net.FlagLoopback) != 0 {
			continue
		}
		state := "down"
		if (ni.Flags & net.FlagUp) != 0 {
			state = "up"
		}
		var v4s, v6s []string
		addrs, _ := ni.Addrs()
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			if ipNet.IP.To4() != nil {
				v4s = append(v4s, ipNet.String())
			} else if !ipNet.IP.IsLinkLocalUnicast() {
				v6s = append(v6s, ipNet.String())
			}
		}
		role := "other"
		low := strings.ToLower(ni.Name)
		switch {
		case strings.HasPrefix(low, "tailscale") || strings.HasPrefix(low, "wg") || strings.HasPrefix(low, "tun") || strings.HasPrefix(low, "zt"):
			role = "vpn"
		case wifiSet[ni.Name] || strings.HasPrefix(low, "wlan") || strings.HasPrefix(low, "phy") || strings.HasPrefix(low, "ra"):
			role = "wifi"
		case ni.Name == defIface || strings.Contains(low, "wan"):
			role = "wan"
		case strings.HasPrefix(low, "br-lan") || strings.Contains(low, "lan") || strings.HasPrefix(low, "eth") || strings.HasPrefix(low, "ens") || strings.HasPrefix(low, "enp"):
			role = "lan"
		}
		ifList = append(ifList, OSNetInterface{
			Name:  ni.Name,
			MAC:   ni.HardwareAddr.String(),
			IPv4:  v4s,
			IPv6:  v6s,
			State: state,
			Role:  role,
			MTU:   ni.MTU,
		})
	}

	wan := OSWanConfig{
		Protocol:  "dhcp",
		Interface: defIface,
		Gateway:   defGw,
		DNS:       readSystemDNSServers(),
		Connected: defIface != "" && defGw != "",
	}
	lan := OSLanConfig{
		Interface:   "br-lan",
		Netmask:     "255.255.255.0",
		DhcpEnabled: false,
		DhcpStart:   100,
		DhcpLimit:   150,
	}

	// Fill live IPs from discovered interfaces
	for _, it := range ifList {
		if it.Name == defIface && len(it.IPv4) > 0 {
			if ip, ipNet, err := net.ParseCIDR(it.IPv4[0]); err == nil {
				wan.IP = ip.String()
				wan.Netmask = formatIPv4Mask(ipNet.Mask)
			}
		}
		if (it.Name == "br-lan" || it.Role == "lan") && lan.IP == "" && len(it.IPv4) > 0 {
			if ip, ipNet, err := net.ParseCIDR(it.IPv4[0]); err == nil {
				lan.Interface = it.Name
				lan.IP = ip.String()
				lan.Netmask = formatIPv4Mask(ipNet.Mask)
			}
		}
	}
	// On single-NIC gateways (like PVE Debian VM), default interface serves both WAN & LAN management
	if lan.IP == "" && wan.IP != "" {
		lan.Interface = wan.Interface
		lan.IP = wan.IP
		lan.Netmask = wan.Netmask
	}

	// Enrich from OpenWrt UCI when available
	if caps.IsOpenWrt && caps.HasUci {
		if proto := runUciGet(ctx, "network.wan.proto"); proto != "" {
			wan.Protocol = proto
		}
		if dev := runUciGet(ctx, "network.wan.device"); dev != "" {
			wan.Interface = dev
		}
		if u := runUciGet(ctx, "network.wan.username"); u != "" {
			wan.PPPoEUser = u
		}
		if lip := runUciGet(ctx, "network.lan.ipaddr"); lip != "" {
			lan.IP = lip
		}
		if lmask := runUciGet(ctx, "network.lan.netmask"); lmask != "" {
			lan.Netmask = lmask
		}
		ignoreDhcp := runUciGet(ctx, "dhcp.lan.ignore")
		lan.DhcpEnabled = ignoreDhcp != "1"
		if st, err := strconv.Atoi(runUciGet(ctx, "dhcp.lan.start")); err == nil && st > 0 {
			lan.DhcpStart = st
		}
		if lim, err := strconv.Atoi(runUciGet(ctx, "dhcp.lan.limit")); err == nil && lim > 0 {
			lan.DhcpLimit = lim
		}
	}

	return OSNetworkOverview{
		Capabilities:      caps,
		Wan:               wan,
		Lan:               lan,
		Interfaces:        ifList,
		DefaultRouteIface: defIface,
		DefaultGateway:    defGw,
	}
}

func formatIPv4Mask(mask net.IPMask) string {
	if len(mask) != 4 {
		return "255.255.255.0"
	}
	return fmt.Sprintf("%d.%d.%d.%d", mask[0], mask[1], mask[2], mask[3])
}

// buildWifiQRPayload constructs an ISO/ZXing compliant WIFI QR string: WIFI:T:WPA;S:<ssid>;P:<pass>;;
func buildWifiQRPayload(ssid, password, encryption string, hidden bool) string {
	esc := func(s string) string {
		r := strings.NewReplacer(`\`, `\\`, `;`, `\;`, `,`, `\,`, `:`, `\:`, `"`, `\"`)
		return r.Replace(s)
	}
	tVal := "WPA"
	if strings.EqualFold(encryption, "none") || strings.TrimSpace(password) == "" {
		tVal = "nopass"
	}
	hPart := ""
	if hidden {
		hPart = "H:true;"
	}
	if tVal == "nopass" {
		return fmt.Sprintf("WIFI:T:nopass;S:%s;%s;", esc(ssid), hPart)
	}
	return fmt.Sprintf("WIFI:T:%s;S:%s;P:%s;%s;", tVal, esc(ssid), esc(password), hPart)
}

func dbmToSignalPercent(dbm int) int {
	if dbm >= -50 {
		return 100
	}
	if dbm <= -100 {
		return 0
	}
	return 2 * (dbm + 100)
}

// parseNmcliWifiScan parses `nmcli -t -f IN-USE,SSID,BSSID,SIGNAL,SECURITY,FREQ,CHAN dev wifi list` output.
func parseNmcliWifiScan(raw string) []WifiScanNetwork {
	var out []WifiScanNetwork
	seen := make(map[string]int)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// nmcli escapes literal colons as `\:`
		parts := splitNmcliEscaped(line)
		if len(parts) < 7 {
			continue
		}
		inUse := strings.TrimSpace(parts[0]) == "*"
		ssid := strings.TrimSpace(parts[1])
		if ssid == "" {
			continue
		}
		bssid := strings.TrimSpace(parts[2])
		sig, _ := strconv.Atoi(strings.TrimSpace(parts[3]))
		sec := normalizeWifiSecurity(parts[4])
		freqStr := strings.Fields(parts[5])
		freqMHz := 0
		if len(freqStr) > 0 {
			freqMHz, _ = strconv.Atoi(freqStr[0])
		}
		ch, _ := strconv.Atoi(strings.TrimSpace(parts[6]))
		band := "2.4G"
		if freqMHz >= 4900 || ch >= 36 {
			band = "5G"
		}
		dbm := -100 + sig/2
		item := WifiScanNetwork{
			SSID:      ssid,
			BSSID:     bssid,
			Signal:    sig,
			DBm:       dbm,
			Security:  sec,
			Channel:   ch,
			Band:      band,
			Connected: inUse,
		}
		key := ssid + "|" + band
		if idx, exists := seen[key]; exists {
			if item.Signal > out[idx].Signal || item.Connected {
				out[idx] = item
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Connected != out[j].Connected {
			return out[i].Connected
		}
		return out[i].Signal > out[j].Signal
	})
	return out
}

func splitNmcliEscaped(line string) []string {
	var parts []string
	var cur strings.Builder
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == ':' {
			parts = append(parts, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	parts = append(parts, cur.String())
	return parts
}

var (
	reIwinfoCell   = regexp.MustCompile(`Cell\s+\d+\s+-\s+Address:\s*([0-9A-Fa-f:]+)`)
	reIwinfoESSID  = regexp.MustCompile(`ESSID:\s*"([^"]*)"`)
	reIwinfoChan   = regexp.MustCompile(`Channel:\s*(\d+)`)
	reIwinfoSignal = regexp.MustCompile(`Signal:\s*(-?\d+)\s*dBm`)
	reIwinfoEnc    = regexp.MustCompile(`Encryption:\s*(.+)`)
)

// parseIwinfoScanOutput parses OpenWrt `iwinfo <iface> scan` output.
func parseIwinfoScanOutput(raw string) []WifiScanNetwork {
	var out []WifiScanNetwork
	seen := make(map[string]int)
	blocks := strings.Split(raw, "Cell ")
	for _, blk := range blocks[1:] {
		full := "Cell " + blk
		var bssid, ssid, sec string
		var ch, dbm int
		if m := reIwinfoCell.FindStringSubmatch(full); len(m) > 1 {
			bssid = strings.ToUpper(strings.TrimSpace(m[1]))
		}
		if m := reIwinfoESSID.FindStringSubmatch(full); len(m) > 1 {
			ssid = strings.TrimSpace(m[1])
		}
		if ssid == "" || ssid == "unknown" {
			continue
		}
		if m := reIwinfoChan.FindStringSubmatch(full); len(m) > 1 {
			ch, _ = strconv.Atoi(m[1])
		}
		if m := reIwinfoSignal.FindStringSubmatch(full); len(m) > 1 {
			dbm, _ = strconv.Atoi(m[1])
		}
		if m := reIwinfoEnc.FindStringSubmatch(full); len(m) > 1 {
			sec = normalizeWifiSecurity(m[1])
		}
		band := "2.4G"
		if ch >= 36 {
			band = "5G"
		}
		sig := dbmToSignalPercent(dbm)
		item := WifiScanNetwork{
			SSID:     ssid,
			BSSID:    bssid,
			Signal:   sig,
			DBm:      dbm,
			Security: sec,
			Channel:  ch,
			Band:     band,
		}
		key := ssid + "|" + band
		if idx, exists := seen[key]; exists {
			if item.Signal > out[idx].Signal {
				out[idx] = item
			}
			continue
		}
		seen[key] = len(out)
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Signal > out[j].Signal
	})
	return out
}

func normalizeWifiSecurity(raw string) string {
	u := strings.ToUpper(strings.TrimSpace(raw))
	switch {
	case u == "" || u == "--" || strings.Contains(u, "NONE") || strings.Contains(u, "OPEN"):
		return "Open"
	case strings.Contains(u, "WPA3") && strings.Contains(u, "WPA2"):
		return "WPA2/WPA3"
	case strings.Contains(u, "WPA3") || strings.Contains(u, "SAE"):
		return "WPA3"
	case strings.Contains(u, "WPA2"):
		return "WPA2"
	default:
		return "WPA"
	}
}

func getAPPrefsPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "wifi_ap.json")
}

func loadWifiAPConfig(ctx context.Context, cfgDir string) WifiAPConfig {
	ap := WifiAPConfig{
		Enabled:    true,
		SSID:       "daeX-Go-5G",
		Password:   "daex123456",
		Band:       "dual",
		Encryption: "psk2",
	}
	if b, err := os.ReadFile(getAPPrefsPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &ap)
	}
	caps := collectOSCapabilities()
	if caps.IsOpenWrt && caps.HasUci {
		if s := runUciGet(ctx, "wireless.default_radio0.ssid"); s != "" {
			ap.SSID = s
		}
		if k := runUciGet(ctx, "wireless.default_radio0.key"); k != "" {
			ap.Password = k
		}
		if dis := runUciGet(ctx, "wireless.default_radio0.disabled"); dis != "" {
			ap.Enabled = dis != "1"
		}
	}
	ap.QRPayload = buildWifiQRPayload(ap.SSID, ap.Password, ap.Encryption, ap.Hidden)
	return ap
}

func getCaptiveBypassSnapshot() CaptiveBypassState {
	captiveMu.Lock()
	defer captiveMu.Unlock()
	if !captiveActive {
		return CaptiveBypassState{Active: false}
	}
	rem := int(time.Until(captiveExpiresAt).Seconds())
	if rem < 0 {
		rem = 0
	}
	return CaptiveBypassState{
		Active:       true,
		RemainingSec: rem,
		DurationSec:  captiveDurationSec,
		StartedAt:    captiveStartedAt.Format("2006-01-02 15:04:05"),
		ExpiresAt:    captiveExpiresAt.Format("2006-01-02 15:04:05"),
	}
}

func startCaptivePortalBypass(ctx context.Context, o Options, durationSec int) (CaptiveBypassState, error) {
	if durationSec < 60 {
		durationSec = 180
	}
	if durationSec > 600 {
		durationSec = 600
	}

	rawOrig, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		return CaptiveBypassState{}, fmt.Errorf("读取 dae 配置失败: %w", err)
	}

	model := parseDaeConfigToModel(string(rawOrig))
	// Build a minimal direct-passthrough rule set for hotel captive portal login
	model.RoutingRules = []ConfigRouteRule{
		{Condition: "pname(NetworkManager, systemd-resolved, dnsmasq)", Target: "must_direct"},
		{Condition: "fallback", Target: "direct"},
	}
	directContent := serializeModelToDae(model)

	captiveMu.Lock()
	if captiveTimer != nil {
		captiveTimer.Stop()
		captiveTimer = nil
	}
	// Preserve original non-bypass config if re-extending an active bypass
	if !captiveActive || len(captiveSavedConfigData) == 0 {
		captiveSavedConfigData = append([]byte(nil), rawOrig...)
	}
	captiveMu.Unlock()

	configWriteMu.Lock()
	writeErr := atomicWriteFile(o.DaeConfig, []byte(directContent), 0600)
	configWriteMu.Unlock()
	if writeErr != nil {
		return CaptiveBypassState{}, fmt.Errorf("写入临时直连配置失败: %w", writeErr)
	}
	_ = reloadOrRestartDae(ctx, o.DaeService)

	now := time.Now()
	captiveMu.Lock()
	captiveActive = true
	captiveStartedAt = now
	captiveExpiresAt = now.Add(time.Duration(durationSec) * time.Second)
	captiveDurationSec = durationSec
	captiveTimer = time.AfterFunc(time.Duration(durationSec)*time.Second, func() {
		bgCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if rErr := stopCaptivePortalBypass(bgCtx, o, "auto_expired"); rErr != nil {
			log.Printf("[captive-bypass] auto-restore failed: %v", rErr)
		}
	})
	captiveMu.Unlock()

	return getCaptiveBypassSnapshot(), nil
}

func stopCaptivePortalBypass(ctx context.Context, o Options, reason string) error {
	captiveMu.Lock()
	if !captiveActive {
		captiveMu.Unlock()
		return nil
	}
	if captiveTimer != nil {
		captiveTimer.Stop()
		captiveTimer = nil
	}
	restoreBytes := captiveSavedConfigData
	captiveActive = false
	captiveSavedConfigData = nil
	captiveMu.Unlock()

	if len(restoreBytes) > 0 {
		configWriteMu.Lock()
		err := atomicWriteFile(o.DaeConfig, restoreBytes, 0600)
		configWriteMu.Unlock()
		if err != nil {
			return err
		}
		_ = reloadOrRestartDae(ctx, o.DaeService)
		recordAudit(filepath.Dir(o.DaeConfig), "system", "local", "os.captive_bypass.restore", "reason="+reason, "ok")
	}
	return nil
}

func isPrivateIPv4(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 10 ||
		(v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31) ||
		(v4[0] == 192 && v4[1] == 168)
}

// --- HTTP Handlers ---

func handleOSCapabilities(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"capabilities": collectOSCapabilities(),
		})
	}
}

func handleOSNetworkOverview(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"network": collectOSNetworkOverview(r.Context()),
		})
	}
}

func handleOSNetworkWanUpdate(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Protocol  string   `json:"protocol"` // dhcp | pppoe | static
			IP        string   `json:"ip"`
			Netmask   string   `json:"netmask"`
			Gateway   string   `json:"gateway"`
			DNS       []string `json:"dns"`
			PPPoEUser string   `json:"pppoeUser"`
			PPPoEPass string   `json:"pppoePass"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的 WAN 配置请求"})
			return
		}
		proto := strings.ToLower(strings.TrimSpace(req.Protocol))
		if proto != "dhcp" && proto != "pppoe" && proto != "static" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "不支持的 WAN 协议，仅支持 dhcp / pppoe / static"})
			return
		}
		if proto == "pppoe" && strings.TrimSpace(req.PPPoEUser) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "宽带拨号 (PPPoE) 必须填写宽带账号"})
			return
		}
		if proto == "static" {
			if net.ParseIP(strings.TrimSpace(req.IP)) == nil || net.ParseIP(strings.TrimSpace(req.Gateway)) == nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "静态 IP 模式必须填写合法的 IP 地址与默认网关"})
				return
			}
		}

		caps := collectOSCapabilities()
		if !caps.CanManageWan {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "当前宿主（非 OpenWrt / 无 NetworkManager）处于只读网卡观察模式，不支持直接改写系统 WAN 配置",
			})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()

		if caps.IsOpenWrt && caps.HasUci {
			cmds := [][]string{{"set", "network.wan.proto=" + proto}}
			switch proto {
			case "pppoe":
				cmds = append(cmds,
					[]string{"set", "network.wan.username=" + strings.TrimSpace(req.PPPoEUser)},
					[]string{"set", "network.wan.password=" + req.PPPoEPass},
				)
			case "static":
				mask := strings.TrimSpace(req.Netmask)
				if mask == "" {
					mask = "255.255.255.0"
				}
				cmds = append(cmds,
					[]string{"set", "network.wan.ipaddr=" + strings.TrimSpace(req.IP)},
					[]string{"set", "network.wan.netmask=" + mask},
					[]string{"set", "network.wan.gateway=" + strings.TrimSpace(req.Gateway)},
				)
				if len(req.DNS) > 0 {
					cmds = append(cmds, []string{"set", "network.wan.dns=" + strings.Join(req.DNS, " ")})
				}
			}
			for _, args := range cmds {
				if out, err := exec.CommandContext(ctx, "uci", args...).CombinedOutput(); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "uci 配置写入失败: " + strings.TrimSpace(string(out))})
					return
				}
			}
			_ = exec.CommandContext(ctx, "uci", "commit", "network").Run()
			_, _ = osServiceAction(ctx, "network", "reload")
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "当前非 OpenWrt 宿主暂仅支持只读网卡查看，WAN 拨号写入需在 OpenWrt 路由器底座执行",
			})
			return
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "os.network.wan", "proto="+proto, "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "WAN 上网配置已保存并触发网络重载",
			"network": collectOSNetworkOverview(ctx),
		})
	}
}

func handleOSNetworkLanUpdate(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req OSLanConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的 LAN 配置请求"})
			return
		}
		if !isPrivateIPv4(req.IP) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "LAN 管理 IP 必须为私有内网 IPv4（如 192.168.x.1 / 10.x.x.1）"})
			return
		}
		caps := collectOSCapabilities()
		if !(caps.IsOpenWrt && caps.HasUci) {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "当前宿主非 OpenWrt 路由底座，为防 SSH/管理失联已锁定 LAN IP 改写",
			})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		mask := strings.TrimSpace(req.Netmask)
		if mask == "" {
			mask = "255.255.255.0"
		}
		_ = exec.CommandContext(ctx, "uci", "set", "network.lan.ipaddr="+strings.TrimSpace(req.IP)).Run()
		_ = exec.CommandContext(ctx, "uci", "set", "network.lan.netmask="+mask).Run()
		if req.DhcpEnabled {
			_ = exec.CommandContext(ctx, "uci", "set", "dhcp.lan.ignore=0").Run()
			if req.DhcpStart > 0 {
				_ = exec.CommandContext(ctx, "uci", "set", fmt.Sprintf("dhcp.lan.start=%d", req.DhcpStart)).Run()
			}
			if req.DhcpLimit > 0 {
				_ = exec.CommandContext(ctx, "uci", "set", fmt.Sprintf("dhcp.lan.limit=%d", req.DhcpLimit)).Run()
			}
		} else {
			_ = exec.CommandContext(ctx, "uci", "set", "dhcp.lan.ignore=1").Run()
		}
		_ = exec.CommandContext(ctx, "uci", "commit", "network").Run()
		_ = exec.CommandContext(ctx, "uci", "commit", "dhcp").Run()
		_, _ = osServiceAction(ctx, "network", "reload")
		_, _ = osServiceAction(ctx, "dnsmasq", "reload")

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "os.network.lan", fmt.Sprintf("ip=%s dhcp=%v", req.IP, req.DhcpEnabled), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "LAN 与 DHCP 配置已应用",
			"network": collectOSNetworkOverview(ctx),
		})
	}
}

func handleOSWifiStatus(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		caps := collectOSCapabilities()
		cfgDir := filepath.Dir(o.DaeConfig)
		ap := loadWifiAPConfig(ctx, cfgDir)

		resp := WifiStatusResponse{
			Available:     caps.HasWifi,
			AP:            ap,
			CaptiveBypass: getCaptiveBypassSnapshot(),
		}

		if caps.IsOpenWrt && caps.HasUci {
			if ssid := runUciGet(ctx, "wireless.wwan.ssid"); ssid != "" {
				resp.UplinkSSID = ssid
				resp.UplinkConnected = true
			}
		} else if caps.HasWifi && caps.HasNmcli {
			c, cancel := context.WithTimeout(ctx, 2*time.Second)
			out, err := exec.CommandContext(c, "nmcli", "-t", "-f", "ACTIVE,SSID,SIGNAL", "dev", "wifi").Output()
			cancel()
			if err == nil {
				for _, line := range strings.Split(string(out), "\n") {
					parts := splitNmcliEscaped(strings.TrimSpace(line))
					if len(parts) >= 3 && parts[0] == "yes" {
						resp.UplinkConnected = true
						resp.UplinkSSID = parts[1]
						resp.UplinkSignal, _ = strconv.Atoi(parts[2])
						break
					}
				}
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"wifi": resp,
		})
	}
}

func handleOSWifiScan(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		caps := collectOSCapabilities()
		if !caps.HasWifi {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"available": false,
				"networks":  []WifiScanNetwork{},
			})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		var nets []WifiScanNetwork
		if _, err := exec.LookPath("iwinfo"); err == nil && len(caps.WifiInterfaces) > 0 {
			if out, cmdErr := exec.CommandContext(ctx, "iwinfo", caps.WifiInterfaces[0], "scan").Output(); cmdErr == nil {
				nets = parseIwinfoScanOutput(string(out))
			}
		} else if caps.HasNmcli {
			_ = exec.CommandContext(ctx, "nmcli", "dev", "wifi", "rescan").Run()
			if out, cmdErr := exec.CommandContext(ctx, "nmcli", "-t", "-f", "IN-USE,SSID,BSSID,SIGNAL,SECURITY,FREQ,CHAN", "dev", "wifi", "list").Output(); cmdErr == nil {
				nets = parseNmcliWifiScan(string(out))
			}
		}
		if nets == nil {
			nets = []WifiScanNetwork{}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"available": true,
			"networks":  nets,
		})
	}
}

func handleOSWifiConnect(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SSID     string `json:"ssid"`
			Password string `json:"password"`
			Security string `json:"security"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.SSID) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请选择或输入目标 Wi-Fi 名称 (SSID)"})
			return
		}
		caps := collectOSCapabilities()
		if !caps.HasWifi {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "当前设备未检测到物理无线网卡，无法进行 Wi-Fi 中继"})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()

		ssid := strings.TrimSpace(req.SSID)
		if caps.IsOpenWrt && caps.HasUci {
			enc := "psk2"
			if strings.EqualFold(req.Security, "open") || req.Password == "" {
				enc = "none"
			}
			cmds := [][]string{
				{"set", "wireless.wwan=wifi-iface"},
				{"set", "wireless.wwan.device=radio0"},
				{"set", "wireless.wwan.mode=sta"},
				{"set", "wireless.wwan.network=wwan"},
				{"set", "wireless.wwan.ssid=" + ssid},
				{"set", "wireless.wwan.encryption=" + enc},
				{"set", "wireless.wwan.disabled=0"},
			}
			if enc != "none" {
				cmds = append(cmds, []string{"set", "wireless.wwan.key=" + req.Password})
			}
			for _, args := range cmds {
				if out, err := exec.CommandContext(ctx, "uci", args...).CombinedOutput(); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "配置 WISP 中继失败: " + strings.TrimSpace(string(out))})
					return
				}
			}
			_ = exec.CommandContext(ctx, "uci", "commit", "wireless").Run()
			_ = exec.CommandContext(ctx, "wifi", "reload").Run()
		} else if caps.HasNmcli {
			args := []string{"dev", "wifi", "connect", ssid}
			if req.Password != "" {
				args = append(args, "password", req.Password)
			}
			if out, err := exec.CommandContext(ctx, "nmcli", args...).CombinedOutput(); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "连接 Wi-Fi 失败: " + strings.TrimSpace(string(out))})
				return
			}
		} else {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 uci 或 nmcli 无线管理工具"})
			return
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "os.wifi.connect", "ssid="+ssid, "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": fmt.Sprintf("正在连接上游 Wi-Fi「%s」，本地热点保持不断连", ssid),
		})
	}
}

func handleOSWifiAPUpdate(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req WifiAPConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的热点配置参数"})
			return
		}
		req.SSID = strings.TrimSpace(req.SSID)
		if req.SSID == "" || len(req.SSID) > 32 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "热点名称 (SSID) 需为 1-32 个字符"})
			return
		}
		if req.Encryption != "none" && len(req.Password) < 8 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "加密热点密码至少需要 8 位字符"})
			return
		}
		if req.Band == "" {
			req.Band = "dual"
		}
		if req.Encryption == "" {
			req.Encryption = "psk2"
		}
		req.QRPayload = buildWifiQRPayload(req.SSID, req.Password, req.Encryption, req.Hidden)

		cfgDir := filepath.Dir(o.DaeConfig)
		if b, err := json.MarshalIndent(req, "", "  "); err == nil {
			_ = atomicWriteFile(getAPPrefsPath(cfgDir), b, 0600)
		}

		caps := collectOSCapabilities()
		appliedLive := false
		if caps.IsOpenWrt && caps.HasUci {
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			dis := "0"
			if !req.Enabled {
				dis = "1"
			}
			_ = exec.CommandContext(ctx, "uci", "set", "wireless.default_radio0.ssid="+req.SSID).Run()
			_ = exec.CommandContext(ctx, "uci", "set", "wireless.default_radio0.encryption="+req.Encryption).Run()
			if req.Encryption != "none" {
				_ = exec.CommandContext(ctx, "uci", "set", "wireless.default_radio0.key="+req.Password).Run()
			}
			_ = exec.CommandContext(ctx, "uci", "set", "wireless.default_radio0.disabled="+dis).Run()
			_ = exec.CommandContext(ctx, "uci", "commit", "wireless").Run()
			_ = exec.CommandContext(ctx, "wifi", "reload").Run()
			appliedLive = true
		}

		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "os.wifi.ap", fmt.Sprintf("ssid=%s enabled=%v live=%v", req.SSID, req.Enabled, appliedLive), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"appliedLive": appliedLive,
			"ap":          req,
			"message":     "热点配置与连接二维码已更新",
		})
	}
}

func handleOSCaptiveBypass(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, ip := auditActorFromRequest(r, cfgDir)

		if r.Method == http.MethodDelete {
			if err := stopCaptivePortalBypass(r.Context(), o, "user_finished"); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "恢复透明代理保护失败: " + err.Error()})
				return
			}
			recordAudit(cfgDir, actor, ip, "os.captive_bypass.stop", "manual", "ok")
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"captiveBypass": getCaptiveBypassSnapshot(),
				"message":       "已结束酒店认证放行并恢复透明代理与防封护盾",
			})
			return
		}

		var req struct {
			DurationSec int `json:"durationSec"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.DurationSec <= 0 {
			req.DurationSec = 180
		}

		state, err := startCaptivePortalBypass(r.Context(), o, req.DurationSec)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		recordAudit(cfgDir, actor, ip, "os.captive_bypass.start", fmt.Sprintf("duration=%ds", state.DurationSec), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"captiveBypass": state,
			"message":       fmt.Sprintf("已开启 %d 秒临时直连放行，请完成酒店网页认证", state.DurationSec),
		})
	}
}
