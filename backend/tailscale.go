package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	tailscaleSocketPath     = "/var/run/tailscale/tailscaled.sock"
	tailscaleIfaceName      = "tailscale0"
	tsGuardCommentProcess   = "daex:tailscale-guard process"
	tsGuardCommentCGNAT     = "daex:tailscale-guard cgnat"
	tsGuardCommentWireGuard = "daex:tailscale-guard wireguard"
	tsGuardCommentPrefix    = "daex:tailscale-guard"
)

var (
	tsHostnameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,61}[a-zA-Z0-9]?$`)

	tsPrefsMu    sync.RWMutex
	tsEventsMu   sync.Mutex
	tsEventsList []TailscaleReconcileEvent
)

// TailscalePrefs persists user preferences for safe dae + Tailscale orchestration.
type TailscalePrefs struct {
	AutoReconcile       bool   `json:"autoReconcile"`       // Default true: auto-detach stale tailscale0 on down, auto-attach on up
	ExitNodeProxyViaDae bool   `json:"exitNodeProxyViaDae"` // Attach tailscale0 to dae lan_interface when running
	AdvertiseExitNode   bool   `json:"advertiseExitNode"`
	AdvertiseRoutes     string `json:"advertiseRoutes"` // Comma-separated IPv4/IPv6 CIDRs, e.g. "192.168.3.0/24"
	AcceptDNS           bool   `json:"acceptDns"`       // Default false to prevent DNS loop with dae
	AcceptRoutes        bool   `json:"acceptRoutes"`    // Default false on transparent gateways
	LoginServer         string `json:"loginServer"`     // Optional Headscale URL
	Hostname            string `json:"hostname"`        // Optional custom Tailnet hostname
	UpdatedAt           string `json:"updatedAt,omitempty"`
}

// TailscaleReconcileEvent records automatic safety/self-heal actions taken by the watcher.
type TailscaleReconcileEvent struct {
	Time     string `json:"time"`
	Kind     string `json:"kind"`     // self_heal | auto_attach | guard_apply | safe_detach
	Severity string `json:"severity"` // ok | warn | danger
	Message  string `json:"message"`
}

// TailscaleAuditCheck represents one safety/coexistence check between Tailscale and dae.
type TailscaleAuditCheck struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Status  string `json:"status"` // ok | warn | danger | info
	Detail  string `json:"detail"`
	Fixable bool   `json:"fixable,omitempty"`
}

// TailscaleDaeAudit summarizes dae × Tailscale coexistence health and outage risks.
type TailscaleDaeAudit struct {
	Status           string                `json:"status"` // idle | ok | warn | danger
	Score            int                   `json:"score"`  // 0..100
	Summary          string                `json:"summary"`
	Checks           []TailscaleAuditCheck `json:"checks"`
	CanOneClickFix   bool                  `json:"canOneClickFix"`
	HasManagedRules  bool                  `json:"hasManagedRules"`
	Tailscale0InDae  bool                  `json:"tailscale0InDae"`
	Tailscale0Exists bool                  `json:"tailscale0Exists"`
	StaleIfaceDanger bool                  `json:"staleIfaceDanger"`
}

// TailscaleSelfInfo describes this gateway node inside the Tailnet.
type TailscaleSelfInfo struct {
	HostName       string   `json:"hostName"`
	DNSName        string   `json:"dnsName"`
	TailscaleIPs   []string `json:"tailscaleIps"`
	Online         bool     `json:"online"`
	ExitNodeOption bool     `json:"exitNodeOption"`
	UsingExitNode  bool     `json:"usingExitNode"`
	Relay          string   `json:"relay,omitempty"`
}

// TailscalePeerInfo describes a peer device in the Tailnet.
type TailscalePeerInfo struct {
	ID          string `json:"id"`
	HostName    string `json:"hostName"`
	DNSName     string `json:"dnsName"`
	OS          string `json:"os"`
	TailscaleIP string `json:"tailscaleIp"`
	Online      bool   `json:"online"`
	Active      bool   `json:"active"`
	Direct      bool   `json:"direct"`
	Relay       string `json:"relay,omitempty"`
	CurAddr     string `json:"curAddr,omitempty"`
	ExitNode    bool   `json:"exitNode"`
	RxBytes     int64  `json:"rxBytes"`
	TxBytes     int64  `json:"txBytes"`
}

// TailscaleStatusResponse is the full payload returned by GET /api/tailscale/status.
type TailscaleStatusResponse struct {
	OK                    bool                      `json:"ok"`
	Installed             bool                      `json:"installed"`
	BinPath               string                    `json:"binPath,omitempty"`
	ServiceActive         bool                      `json:"serviceActive"`
	SocketReady           bool                      `json:"socketReady"`
	Version               string                    `json:"version,omitempty"`
	BackendState          string                    `json:"backendState"` // NotInstalled | Stopped | NeedsLogin | Starting | Running | NoState
	AuthURL               string                    `json:"authUrl,omitempty"`
	TailnetName           string                    `json:"tailnetName,omitempty"`
	MagicDNSSuffix        string                    `json:"magicDnsSuffix,omitempty"`
	HealthWarnings        []string                  `json:"healthWarnings,omitempty"`
	Self                  *TailscaleSelfInfo        `json:"self,omitempty"`
	Peers                 []TailscalePeerInfo       `json:"peers"`
	DetectedLanCIDRs      []string                  `json:"detectedLanCidrs"`
	LanOnlyEnabled        bool                      `json:"lanOnlyEnabled"`
	AllowTailscaleLanOnly bool                      `json:"allowTailscaleLanOnly"`
	Prefs                 TailscalePrefs            `json:"prefs"`
	DaeAudit              TailscaleDaeAudit         `json:"daeAudit"`
	ReconcileEvents       []TailscaleReconcileEvent `json:"reconcileEvents"`
	InstallCommand        string                    `json:"installCommand"`
}

// Raw Tailscale LocalAPI / `tailscale status --json` schema (only fields we need).
type tsRawStatus struct {
	Version        string   `json:"Version"`
	BackendState   string   `json:"BackendState"`
	AuthURL        string   `json:"AuthURL"`
	MagicDNSSuffix string   `json:"MagicDNSSuffix"`
	Health         []string `json:"Health"`
	CurrentTailnet *struct {
		Name            string `json:"Name"`
		MagicDNSSuffix  string `json:"MagicDNSSuffix"`
		MagicDNSEnabled bool   `json:"MagicDNSEnabled"`
	} `json:"CurrentTailnet"`
	ExitNodeStatus *struct {
		ID           string   `json:"ID"`
		Online       bool     `json:"Online"`
		TailscaleIPs []string `json:"TailscaleIPs"`
	} `json:"ExitNodeStatus"`
	Self *tsRawPeer            `json:"Self"`
	Peer map[string]*tsRawPeer `json:"Peer"`
}

type tsRawPeer struct {
	ID             string   `json:"ID"`
	HostName       string   `json:"HostName"`
	DNSName        string   `json:"DNSName"`
	OS             string   `json:"OS"`
	TailscaleIPs   []string `json:"TailscaleIPs"`
	Online         bool     `json:"Online"`
	Active         bool     `json:"Active"`
	CurAddr        string   `json:"CurAddr"`
	Relay          string   `json:"Relay"`
	ExitNode       bool     `json:"ExitNode"`
	ExitNodeOption bool     `json:"ExitNodeOption"`
	RxBytes        int64    `json:"RxBytes"`
	TxBytes        int64    `json:"TxBytes"`
}

func defaultTailscalePrefs() TailscalePrefs {
	return TailscalePrefs{
		AutoReconcile:       true,
		ExitNodeProxyViaDae: false,
		AdvertiseExitNode:   false,
		AdvertiseRoutes:     "",
		AcceptDNS:           false,
		AcceptRoutes:        false,
		LoginServer:         "",
		Hostname:            "",
	}
}

func getTailscalePrefsPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "tailscale_prefs.json")
}

func loadTailscalePrefs(cfgDir string) TailscalePrefs {
	tsPrefsMu.RLock()
	defer tsPrefsMu.RUnlock()
	p := getTailscalePrefsPath(cfgDir)
	b, err := os.ReadFile(p)
	if err == nil {
		prefs := defaultTailscalePrefs()
		if json.Unmarshal(b, &prefs) == nil {
			return prefs
		}
	}
	return defaultTailscalePrefs()
}

func saveTailscalePrefs(cfgDir string, prefs TailscalePrefs) error {
	tsPrefsMu.Lock()
	defer tsPrefsMu.Unlock()
	prefs.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getTailscalePrefsPath(cfgDir), b, 0600)
}

func recordTailscaleEvent(kind, severity, msg string) {
	tsEventsMu.Lock()
	defer tsEventsMu.Unlock()
	ev := TailscaleReconcileEvent{
		Time:     time.Now().Format("2006-01-02 15:04:05"),
		Kind:     kind,
		Severity: severity,
		Message:  msg,
	}
	tsEventsList = append([]TailscaleReconcileEvent{ev}, tsEventsList...)
	if len(tsEventsList) > 30 {
		tsEventsList = tsEventsList[:30]
	}
}

func listTailscaleEvents() []TailscaleReconcileEvent {
	tsEventsMu.Lock()
	defer tsEventsMu.Unlock()
	out := make([]TailscaleReconcileEvent, len(tsEventsList))
	copy(out, tsEventsList)
	return out
}

// isTailscaleIP reports whether remoteAddr belongs to Tailscale's CGNAT (100.64.0.0/10)
// or Tailscale IPv6 ULA prefix (fd7a:115c:a1e0::/48).
func isTailscaleIP(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 => first byte 100, second byte 64..127 (0x40..0x7f)
		return ip4[0] == 100 && (ip4[1]&0xc0) == 0x40
	}
	if len(ip) == net.IPv6len {
		// fd7a:115c:a1e0::/48
		return ip[0] == 0xfd && ip[1] == 0x7a && ip[2] == 0x11 && ip[3] == 0x5c && ip[4] == 0xa1 && ip[5] == 0xe0
	}
	return false
}

func findTailscaleBin() (string, bool) {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p, true
	}
	for _, dir := range []string{"/usr/bin", "/usr/local/bin", "/sbin", "/usr/sbin"} {
		cand := filepath.Join(dir, "tailscale")
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand, true
		}
	}
	return "", false
}

func isTailscaleInterfaceUp() (exists bool, up bool) {
	iface, err := net.InterfaceByName(tailscaleIfaceName)
	if err != nil || iface == nil {
		return false, false
	}
	return true, (iface.Flags & net.FlagUp) != 0
}

func isTailscaledServiceActive(ctx context.Context) bool {
	if _, err := os.Stat(tailscaleSocketPath); err == nil {
		// Socket exists; verify via systemd or live LocalAPI ping
		if out, err := exec.CommandContext(ctx, "systemctl", "is-active", "tailscaled").Output(); err == nil {
			if strings.TrimSpace(string(out)) == "active" {
				return true
			}
		}
		// Non-systemd fallback (e.g. procd/OpenWrt/Docker): check socket connect
		conn, dialErr := net.DialTimeout("unix", tailscaleSocketPath, 500*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return true
		}
	}
	if out, err := exec.CommandContext(ctx, "systemctl", "is-active", "tailscaled").Output(); err == nil {
		return strings.TrimSpace(string(out)) == "active"
	}
	return false
}

// queryTailscaleLocalAPI queries tailscaled directly via its Unix domain socket (zero fork overhead).
func queryTailscaleLocalAPI(ctx context.Context) (*tsRawStatus, error) {
	transport := &http.Transport{
		DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(dctx, "unix", tailscaleSocketPath)
		},
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local-tailscaled.sock/localapi/v0/status", nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("localapi HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var st tsRawStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return nil, err
	}
	return &st, nil
}

func queryTailscaleStatus(ctx context.Context, binPath string) (*tsRawStatus, bool) {
	if st, err := queryTailscaleLocalAPI(ctx); err == nil && st != nil {
		return st, true
	}
	if binPath == "" {
		return nil, false
	}
	out, err := exec.CommandContext(ctx, binPath, "status", "--json").Output()
	if err != nil || len(out) == 0 {
		return nil, false
	}
	var st tsRawStatus
	if json.Unmarshal(out, &st) == nil {
		return &st, false
	}
	return nil, false
}

// detectLocalLanCIDRs discovers non-loopback, non-virtual private IPv4 LAN subnets for 1-click Subnet Router setup.
func detectLocalLanCIDRs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return []string{}
	}
	seen := make(map[string]bool)
	out := make([]string, 0, 4)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		name := strings.ToLower(iface.Name)
		if name == "tailscale0" || strings.HasPrefix(name, "dae") ||
			strings.HasPrefix(name, "docker") || strings.HasPrefix(name, "veth") ||
			strings.HasPrefix(name, "wg") || strings.HasPrefix(name, "tun") ||
			strings.HasPrefix(name, "virbr") || strings.HasPrefix(name, "cni") {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || !ip4.IsPrivate() {
				continue
			}
			ones, bits := ipNet.Mask.Size()
			if bits != 32 || ones < 8 || ones > 30 {
				continue
			}
			netIP := ip4.Mask(ipNet.Mask)
			cidr := fmt.Sprintf("%s/%d", netIP.String(), ones)
			if !seen[cidr] {
				seen[cidr] = true
				out = append(out, cidr)
			}
		}
	}
	sort.Strings(out)
	return out
}

// --- Safe dae config.dae helpers for Tailscale coexistence ---

func parseLanInterfaces(raw string) []string {
	trimmed := strings.Trim(strings.TrimSpace(raw), "'\"")
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	out := make([]string, 0, len(parts))
	seen := make(map[string]bool)
	for _, p := range parts {
		name := strings.Trim(strings.TrimSpace(p), "'\"")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func hasLanInterface(model *DaeConfigModel, target string) bool {
	if model == nil {
		return false
	}
	for _, n := range parseLanInterfaces(model.Globals["lan_interface"]) {
		if strings.EqualFold(n, target) {
			return true
		}
	}
	return false
}

func addLanInterface(model *DaeConfigModel, target string) bool {
	if model == nil || target == "" {
		return false
	}
	list := parseLanInterfaces(model.Globals["lan_interface"])
	for _, n := range list {
		if strings.EqualFold(n, target) {
			return false
		}
	}
	list = append(list, target)
	model.Globals["lan_interface"] = strings.Join(list, ", ")
	return true
}

func removeLanInterface(model *DaeConfigModel, target string) bool {
	if model == nil || target == "" {
		return false
	}
	list := parseLanInterfaces(model.Globals["lan_interface"])
	next := make([]string, 0, len(list))
	removed := false
	for _, n := range list {
		if strings.EqualFold(n, target) {
			removed = true
			continue
		}
		next = append(next, n)
	}
	if !removed {
		return false
	}
	if len(next) == 0 {
		delete(model.Globals, "lan_interface")
	} else {
		model.Globals["lan_interface"] = strings.Join(next, ", ")
	}
	return true
}

func hasTailscaleProcessBypass(model *DaeConfigModel) bool {
	if model == nil {
		return false
	}
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		tgt := strings.ToLower(strings.TrimSpace(r.Target))
		if tgt != "must_direct" && tgt != "direct" {
			continue
		}
		c := strings.ToLower(r.Condition)
		if strings.Contains(c, "pname(") && strings.Contains(c, "tailscaled") {
			return true
		}
	}
	return false
}

func hasTailscaleCGNATBypass(model *DaeConfigModel) bool {
	if model == nil {
		return false
	}
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		tgt := strings.ToLower(strings.TrimSpace(r.Target))
		if tgt != "must_direct" && tgt != "direct" {
			continue
		}
		c := strings.ToLower(r.Condition)
		if strings.Contains(c, "100.64.0.0/10") {
			return true
		}
	}
	return false
}

func hasTailscaleWireGuardBypass(model *DaeConfigModel) bool {
	if model == nil {
		return false
	}
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		tgt := strings.ToLower(strings.TrimSpace(r.Target))
		if tgt != "must_direct" && tgt != "direct" {
			continue
		}
		c := strings.ToLower(r.Condition)
		if strings.Contains(c, "l4proto(udp)") && strings.Contains(c, "41641") {
			return true
		}
	}
	return false
}

func hasManagedTailscaleRules(model *DaeConfigModel) bool {
	if model == nil {
		return false
	}
	for _, r := range model.RoutingRules {
		if strings.Contains(r.Comment, tsGuardCommentPrefix) {
			return true
		}
	}
	return false
}

// applyTailscaleGuardToModel idempotently injects anti-loop & P2P-preserving rules at the top of routing {},
// and safely manages tailscale0 inside lan_interface according to attachIface & tailscale0Exists.
func applyTailscaleGuardToModel(model *DaeConfigModel, attachIface bool, tailscale0Exists bool) (changed bool, notes []string) {
	if model == nil {
		return false, nil
	}
	var toPrepend []ConfigRouteRule
	if !hasTailscaleProcessBypass(model) {
		toPrepend = append(toPrepend, ConfigRouteRule{
			Condition: "pname(tailscaled)",
			Target:    "must_direct",
			Comment:   tsGuardCommentProcess,
		})
		notes = append(notes, "add pname(tailscaled) -> must_direct")
	}
	if !hasTailscaleCGNATBypass(model) {
		toPrepend = append(toPrepend, ConfigRouteRule{
			Condition: "dip(100.64.0.0/10, 'fd7a:115c:a1e0::/48')",
			Target:    "must_direct",
			Comment:   tsGuardCommentCGNAT,
		})
		notes = append(notes, "add dip(100.64.0.0/10, fd7a:115c:a1e0::/48) -> must_direct")
	}
	if !hasTailscaleWireGuardBypass(model) {
		toPrepend = append(toPrepend, ConfigRouteRule{
			Condition: "l4proto(udp) && dport(41641)",
			Target:    "must_direct",
			Comment:   tsGuardCommentWireGuard,
		})
		notes = append(notes, "add l4proto(udp) && dport(41641) -> must_direct")
	}
	if len(toPrepend) > 0 {
		model.RoutingRules = append(toPrepend, model.RoutingRules...)
		changed = true
	}

	// Never leave a dead tailscale0 in lan_interface (causes dae startup/reload outage!)
	if !tailscale0Exists && hasLanInterface(model, tailscaleIfaceName) {
		if removeLanInterface(model, tailscaleIfaceName) {
			changed = true
			notes = append(notes, "remove stale tailscale0 from lan_interface")
		}
	} else if attachIface && tailscale0Exists {
		if addLanInterface(model, tailscaleIfaceName) {
			changed = true
			notes = append(notes, "attach tailscale0 to lan_interface")
		}
	} else if !attachIface && hasLanInterface(model, tailscaleIfaceName) {
		if removeLanInterface(model, tailscaleIfaceName) {
			changed = true
			notes = append(notes, "detach tailscale0 from lan_interface")
		}
	}
	return changed, notes
}

func removeTailscaleGuardFromModel(model *DaeConfigModel) (changed bool) {
	if model == nil {
		return false
	}
	next := make([]ConfigRouteRule, 0, len(model.RoutingRules))
	for _, r := range model.RoutingRules {
		if strings.Contains(r.Comment, tsGuardCommentPrefix) {
			changed = true
			continue
		}
		next = append(next, r)
	}
	model.RoutingRules = next
	if removeLanInterface(model, tailscaleIfaceName) {
		changed = true
	}
	return changed
}

func isResolvConfPointingToTailscale() bool {
	b, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return false
	}
	txt := string(b)
	return strings.Contains(txt, "100.100.100.100")
}

func isIPv4ForwardingEnabled() bool {
	b, err := os.ReadFile("/proc/sys/net/ipv4/ip_forward")
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(b)) == "1"
}

// auditTailscaleDaeCoexistence performs a 6-point safety & outage-prevention audit between dae and Tailscale.
func auditTailscaleDaeCoexistence(model *DaeConfigModel, installed bool, running bool, ts0Exists bool, raw *tsRawStatus, prefs TailscalePrefs) TailscaleDaeAudit {
	ts0InDae := hasLanInterface(model, tailscaleIfaceName)
	hasManaged := hasManagedTailscaleRules(model)
	audit := TailscaleDaeAudit{
		Status:           "idle",
		Score:            100,
		Checks:           make([]TailscaleAuditCheck, 0, 6),
		HasManagedRules:  hasManaged,
		Tailscale0InDae:  ts0InDae,
		Tailscale0Exists: ts0Exists,
	}

	// Emergency check: even if Tailscale is NOT installed/running, having tailscale0 in config.dae is a CRITICAL outage hazard!
	if ts0InDae && !ts0Exists {
		audit.StaleIfaceDanger = true
		audit.CanOneClickFix = true
		audit.Status = "danger"
		audit.Score = 20
		audit.Summary = "高危断网风险：dae 的 lan_interface 包含不存在的 tailscale0，下次重载将导致 dae 失败断网，请立即一键清理！"
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:      "lan_interface_safety",
			Title:   "lan_interface 接口存活性（防断网红线）",
			Status:  "danger",
			Detail:  "config.dae 引用了 tailscale0，但系统当前无 tailscale0 网卡；若现在重载或重启 dae 将直接报错中断局域网",
			Fixable: true,
		})
		return audit
	}

	if !installed && !ts0Exists && !hasManaged {
		audit.Status = "idle"
		audit.Score = 100
		audit.Summary = "未检测到 Tailscale 运行，当前 dae 网关零额外开销且无冲突风险"
		return audit
	}

	score := 100
	hasDanger := false
	hasWarn := false

	// 1. Process bypass: pname(tailscaled) -> must_direct
	if hasTailscaleProcessBypass(model) {
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "process_bypass",
			Title:  "tailscaled 进程防环路直连",
			Status: "ok",
			Detail: "已配置 pname(tailscaled) -> must_direct，杜绝隧道流量套娃进入代理死循环",
		})
	} else {
		score -= 25
		hasDanger = true
		audit.CanOneClickFix = true
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:      "process_bypass",
			Title:   "tailscaled 进程防环路直连",
			Status:  "danger",
			Detail:  "缺少 pname(tailscaled) -> must_direct；dae 可能劫持 Tailscale 控制面与打洞包导致断连或死循环",
			Fixable: true,
		})
	}

	// 2. CGNAT & Tailscale IPv6 bypass
	if hasTailscaleCGNATBypass(model) {
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "cgnat_bypass",
			Title:  "Tailnet 内网段 (100.64.0.0/10) 直连放行",
			Status: "ok",
			Detail: "已放行 100.64.0.0/10 与 fd7a:115c:a1e0::/48，确保节点间内网直达不被代理劫持",
		})
	} else {
		score -= 20
		hasWarn = true
		audit.CanOneClickFix = true
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:      "cgnat_bypass",
			Title:   "Tailnet 内网段 (100.64.0.0/10) 直连放行",
			Status:  "warn",
			Detail:  "未显式直连 100.64.0.0/10；Tailnet 互访流量可能被误送入海外代理节点",
			Fixable: true,
		})
	}

	// 3. WireGuard UDP 41641 P2P hole-punching protection
	if hasTailscaleWireGuardBypass(model) {
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "wireguard_udp",
			Title:  "WireGuard UDP 41641 直连保 P2P 打洞",
			Status: "ok",
			Detail: "已放行 UDP 41641 直连，避免 P2P 打洞失败降级为慢速 DERP 中继",
		})
	} else {
		score -= 10
		hasWarn = true
		audit.CanOneClickFix = true
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:      "wireguard_udp",
			Title:   "WireGuard UDP 41641 直连保 P2P 打洞",
			Status:  "warn",
			Detail:  "建议放行 l4proto(udp) && dport(41641) -> must_direct，提升异地 P2P 直连成功率",
			Fixable: true,
		})
	}

	// 4. lan_interface safety & Exit Node forwarding alignment
	exitOption := prefs.AdvertiseExitNode || (raw != nil && raw.Self != nil && raw.Self.ExitNodeOption)
	if ts0Exists && ts0InDae {
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "lan_interface_safety",
			Title:  "tailscale0 透明分流挂载",
			Status: "ok",
			Detail: "tailscale0 在线且已安全挂载至 dae lan_interface，远端 Exit Node 流量可经 dae 分流与 AI 防封保护",
		})
	} else if ts0Exists && exitOption && prefs.ExitNodeProxyViaDae {
		score -= 10
		hasWarn = true
		audit.CanOneClickFix = true
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:      "lan_interface_safety",
			Title:   "tailscale0 透明分流挂载",
			Status:  "warn",
			Detail:  "已开启 Exit Node 走 dae 分流，但 tailscale0 尚未挂载到 lan_interface，点击一键修复即可生效",
			Fixable: true,
		})
	} else {
		detail := "tailscale0 未挂载至 lan_interface（仅作远程安全管理/子网回家，对 dae 零侵入）"
		if exitOption {
			detail = "当前作为直连 Exit Node 运行（远端流量直接出站，不经 dae 代理）；如需走 dae 分流可开启「Exit Node 走 dae 分流」"
		}
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "lan_interface_safety",
			Title:  "tailscale0 接口边界安全",
			Status: "ok",
			Detail: detail,
		})
	}

	// 5. DNS isolation (Tailscale MagicDNS 100.100.100.100 vs dae DNS)
	if isResolvConfPointingToTailscale() || (running && prefs.AcceptDNS) {
		score -= 20
		hasDanger = true
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "dns_isolation",
			Title:  "DNS 防冲突隔离 (--accept-dns=false)",
			Status: "danger",
			Detail: "检测到本机 DNS 指向 Tailscale MagicDNS (100.100.100.100)，极易与 dae 透明 DNS 冲突导致解析失效，强烈建议关闭「接受 Tailscale DNS」",
		})
	} else {
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "dns_isolation",
			Title:  "DNS 防冲突隔离 (--accept-dns=false)",
			Status: "ok",
			Detail: "/etc/resolv.conf 未被 Tailscale 覆盖，由 dae 防污染 DNS 引擎统一接管",
		})
	}

	// 6. Gateway forwarding & conflicting upstream exit-node usage
	usingOtherExit := raw != nil && raw.ExitNodeStatus != nil && raw.ExitNodeStatus.ID != ""
	if usingOtherExit {
		score -= 15
		hasDanger = true
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "gateway_forwarding",
			Title:  "网关路由冲突检测",
			Status: "danger",
			Detail: "本机正在使用另一台 Tailscale 节点作为 Exit Node，会与 dae 透明网关默认路由冲突，请在本机取消使用外部 Exit Node",
		})
	} else if (exitOption || strings.TrimSpace(prefs.AdvertiseRoutes) != "") && !isIPv4ForwardingEnabled() {
		score -= 15
		hasWarn = true
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "gateway_forwarding",
			Title:  "内核 IPv4 转发 (ip_forward)",
			Status: "warn",
			Detail: "开启了 Exit Node 或子网路由，但 net.ipv4.ip_forward 未开启，远端设备将无法转发流量",
		})
	} else {
		audit.Checks = append(audit.Checks, TailscaleAuditCheck{
			ID:     "gateway_forwarding",
			Title:  "网关转发与路由边界",
			Status: "ok",
			Detail: "无 Exit Node 嵌套冲突，内核转发状态正常",
		})
	}

	if score < 0 {
		score = 0
	}
	audit.Score = score
	switch {
	case hasDanger:
		audit.Status = "danger"
		audit.Summary = "检测到 dae × Tailscale 高风险冲突，建议立即应用防冲突护栏避免断网或 DNS 异常"
	case hasWarn:
		audit.Status = "warn"
		audit.Summary = "存在可优化项（缺少部分防环路/P2P 规则），点击「一键应用安全护栏」即可自动补齐"
	default:
		audit.Status = "ok"
		audit.Summary = "dae 与 Tailscale 安全共存：防环路、内网放行、DNS 隔离与接口存活性均已通过"
	}
	return audit
}

// applyDaeModelSafelyWithRollback validates via `dae validate`, creates a backup, writes atomically,
// reloads `dae`, and AUTOMATICALLY rolls back to the pre-change backup if reload fails!
func applyDaeModelSafelyWithRollback(ctx context.Context, o Options, backupTag string, mutate func(*DaeConfigModel) (bool, []string)) (changed bool, notes []string, reloaded bool, err error) {
	configWriteMu.Lock()
	defer configWriteMu.Unlock()

	raw, readErr := os.ReadFile(o.DaeConfig)
	if readErr != nil {
		return false, nil, false, fmt.Errorf("读取 dae 配置失败: %w", readErr)
	}
	model := parseDaeConfigToModel(string(raw))
	changed, notes = mutate(&model)
	if !changed {
		return false, notes, false, nil
	}

	newContent := serializeModelToDae(model)
	if _, statErr := os.Stat(o.DaeBin); statErr == nil {
		if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
			return false, notes, false, fmt.Errorf("安全拦截：dae validate 校验未通过，已放弃写入 (%s)", msg)
		}
	}

	_ = os.MkdirAll(o.BackupDir, 0750)
	bakPath := filepath.Join(o.BackupDir, fmt.Sprintf("config.%s.%s.dae", backupTag, time.Now().Format("20060102-150405")))
	_ = atomicWriteFile(bakPath, raw, 0640)

	if wErr := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); wErr != nil {
		return false, notes, false, fmt.Errorf("写入 dae 配置失败: %w", wErr)
	}

	// Only reload if dae is actually active/installed on Linux
	if _, statErr := os.Stat(o.DaeBin); statErr == nil {
		if rErr := reloadOrRestartDae(ctx, o.DaeService); rErr != nil {
			// CRITICAL ANTI-OUTAGE ROLLBACK: restore original config immediately!
			_ = atomicWriteFile(o.DaeConfig, raw, 0640)
			_ = reloadOrRestartDae(ctx, o.DaeService)
			return false, notes, false, fmt.Errorf("dae 重载失败，已自动无损回滚至修改前配置 (%v)", rErr)
		}
		reloaded = true
	}
	return true, notes, reloaded, nil
}

func validateCIDRList(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parts := strings.Split(trimmed, ",")
	clean := make([]string, 0, len(parts))
	seen := make(map[string]bool)
	for _, p := range parts {
		item := strings.TrimSpace(p)
		if item == "" {
			continue
		}
		_, ipNet, err := net.ParseCIDR(item)
		if err != nil {
			return nil, fmt.Errorf("无效的子网 CIDR: %s（示例：192.168.3.0/24）", item)
		}
		norm := ipNet.String()
		if !seen[norm] {
			seen[norm] = true
			clean = append(clean, norm)
		}
	}
	return clean, nil
}

func validateLoginServerURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("自定义控制服务器必须是合法的 http:// 或 https:// 地址")
	}
	return strings.TrimRight(s, "/"), nil
}

func tryEnableUDPGROForwarding(ctx context.Context) {
	ethtoolBin, ok := findSbinTool("ethtool")
	if !ok {
		return
	}
	// Best-effort enable rx-udp-gro-forwarding on default route device (official Tailscale Linux Exit Node tuning)
	out, err := exec.CommandContext(ctx, "ip", "-o", "route", "get", "1.1.1.1").Output()
	if err != nil {
		return
	}
	fields := strings.Fields(string(out))
	for i := 0; i < len(fields)-1; i++ {
		if fields[i] == "dev" && fields[i+1] != "" && fields[i+1] != tailscaleIfaceName {
			_ = exec.CommandContext(ctx, ethtoolBin, "-K", fields[i+1], "rx-udp-gro-forwarding", "on", "rx-gro-list", "off").Run()
			break
		}
	}
}

func buildTailscaleStatus(ctx context.Context, o Options) TailscaleStatusResponse {
	cfgDir := filepath.Dir(o.DaeConfig)
	prefs := loadTailscalePrefs(cfgDir)
	u := loadWebUIUser(cfgDir)

	binPath, installed := findTailscaleBin()
	ts0Exists, _ := isTailscaleInterfaceUp()
	svcActive := false
	if installed {
		svcActive = isTailscaledServiceActive(ctx)
	}

	var raw *tsRawStatus
	socketReady := false
	if installed && svcActive {
		raw, socketReady = queryTailscaleStatus(ctx, binPath)
	}

	resp := TailscaleStatusResponse{
		OK:                    true,
		Installed:             installed,
		BinPath:               binPath,
		ServiceActive:         svcActive,
		SocketReady:           socketReady,
		BackendState:          "NotInstalled",
		Peers:                 make([]TailscalePeerInfo, 0),
		DetectedLanCIDRs:      detectLocalLanCIDRs(),
		LanOnlyEnabled:        u.LanOnly,
		AllowTailscaleLanOnly: u.AllowTailscale,
		Prefs:                 prefs,
		ReconcileEvents:       listTailscaleEvents(),
		InstallCommand:        "curl -fsSL https://tailscale.com/install.sh | sh",
	}

	if installed {
		if !svcActive {
			resp.BackendState = "Stopped"
		} else if raw != nil {
			resp.Version = raw.Version
			resp.BackendState = raw.BackendState
			if resp.BackendState == "" {
				resp.BackendState = "NoState"
			}
			resp.AuthURL = raw.AuthURL
			resp.MagicDNSSuffix = raw.MagicDNSSuffix
			if raw.CurrentTailnet != nil {
				resp.TailnetName = raw.CurrentTailnet.Name
				if raw.CurrentTailnet.MagicDNSSuffix != "" {
					resp.MagicDNSSuffix = raw.CurrentTailnet.MagicDNSSuffix
				}
			}
			resp.HealthWarnings = raw.Health
			if raw.Self != nil {
				resp.Self = &TailscaleSelfInfo{
					HostName:       raw.Self.HostName,
					DNSName:        strings.TrimSuffix(raw.Self.DNSName, "."),
					TailscaleIPs:   raw.Self.TailscaleIPs,
					Online:         raw.Self.Online,
					ExitNodeOption: raw.Self.ExitNodeOption,
					UsingExitNode:  raw.ExitNodeStatus != nil && raw.ExitNodeStatus.ID != "",
					Relay:          raw.Self.Relay,
				}
			}
			for _, p := range raw.Peer {
				if p == nil {
					continue
				}
				ip := ""
				if len(p.TailscaleIPs) > 0 {
					ip = p.TailscaleIPs[0]
				}
				resp.Peers = append(resp.Peers, TailscalePeerInfo{
					ID:          p.ID,
					HostName:    p.HostName,
					DNSName:     strings.TrimSuffix(p.DNSName, "."),
					OS:          p.OS,
					TailscaleIP: ip,
					Online:      p.Online,
					Active:      p.Active,
					Direct:      strings.TrimSpace(p.CurAddr) != "",
					Relay:       p.Relay,
					CurAddr:     p.CurAddr,
					ExitNode:    p.ExitNode,
					RxBytes:     p.RxBytes,
					TxBytes:     p.TxBytes,
				})
			}
			sort.Slice(resp.Peers, func(i, j int) bool {
				if resp.Peers[i].Online != resp.Peers[j].Online {
					return resp.Peers[i].Online
				}
				return strings.ToLower(resp.Peers[i].HostName) < strings.ToLower(resp.Peers[j].HostName)
			})
		} else {
			resp.BackendState = "Starting"
		}
	}

	var model *DaeConfigModel
	if cfgBytes, err := os.ReadFile(o.DaeConfig); err == nil {
		m := parseDaeConfigToModel(string(cfgBytes))
		model = &m
	}
	running := resp.BackendState == "Running"
	resp.DaeAudit = auditTailscaleDaeCoexistence(model, installed, running, ts0Exists, raw, prefs)
	return resp
}

// --- HTTP Handlers ---

func handleTailscaleStatus(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		writeJSON(w, http.StatusOK, buildTailscaleStatus(ctx, o))
	}
}

func handleTailscaleUp(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		binPath, installed := findTailscaleBin()
		if !installed {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": "宿主机尚未安装 Tailscale，请先执行官方一键安装命令后再刷新检测",
			})
			return
		}

		var req struct {
			LoginServer         string `json:"loginServer"`
			AuthKey             string `json:"authKey"`
			Hostname            string `json:"hostname"`
			AdvertiseExitNode   bool   `json:"advertiseExitNode"`
			AdvertiseRoutes     string `json:"advertiseRoutes"`
			AcceptDNS           bool   `json:"acceptDns"`
			AcceptRoutes        bool   `json:"acceptRoutes"`
			ExitNodeProxyViaDae bool   `json:"exitNodeProxyViaDae"`
			ApplyDaeGuard       *bool  `json:"applyDaeGuard"`
			AllowTailscalePanel *bool  `json:"allowTailscalePanel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的 Tailscale 配置参数"})
			return
		}

		loginServer, err := validateLoginServerURL(req.LoginServer)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		cidrs, err := validateCIDRList(req.AdvertiseRoutes)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		hostname := strings.TrimSpace(req.Hostname)
		if hostname != "" && !tsHostnameRe.MatchString(hostname) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "主机名仅允许字母、数字和连字符 (-)"})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()

		cfgDir := filepath.Dir(o.DaeConfig)
		prefs := loadTailscalePrefs(cfgDir)
		prefs.LoginServer = loginServer
		prefs.Hostname = hostname
		prefs.AdvertiseExitNode = req.AdvertiseExitNode
		prefs.AdvertiseRoutes = strings.Join(cidrs, ",")
		prefs.AcceptDNS = req.AcceptDNS
		prefs.AcceptRoutes = req.AcceptRoutes
		prefs.ExitNodeProxyViaDae = req.ExitNodeProxyViaDae

		applyGuard := true
		if req.ApplyDaeGuard != nil {
			applyGuard = *req.ApplyDaeGuard
		}

		// SAFETY STEP 1: Inject anti-loop rules into dae BEFORE bringing Tailscale up!
		// Do NOT attach tailscale0 yet (it may not exist yet).
		if applyGuard {
			ts0Exists, _ := isTailscaleInterfaceUp()
			changed, notes, _, guardErr := applyDaeModelSafelyWithRollback(ctx, o, "tailscale-preup", func(m *DaeConfigModel) (bool, []string) {
				// Keep existing tailscale0 attachment state until after tailscale up confirms interface exists
				keepAttach := ts0Exists && hasLanInterface(m, tailscaleIfaceName)
				return applyTailscaleGuardToModel(m, keepAttach, ts0Exists)
			})
			if guardErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": guardErr.Error()})
				return
			}
			if changed {
				recordTailscaleEvent("guard_apply", "ok", "启动前已自动写入 dae 防环路护栏: "+strings.Join(notes, "; "))
			}
		}

		// SAFETY STEP 2: Ensure tailscaled systemd daemon is running
		if !isTailscaledServiceActive(ctx) {
			if out, startErr := exec.CommandContext(ctx, "systemctl", "enable", "--now", "tailscaled").CombinedOutput(); startErr != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{
					"error": "启动 tailscaled 服务失败: " + strings.TrimSpace(string(out)),
				})
				return
			}
			time.Sleep(800 * time.Millisecond)
		}

		// SAFETY STEP 3: Enable kernel IPv4 forwarding & UDP GRO if advertising exit node or routes
		if req.AdvertiseExitNode || len(cidrs) > 0 {
			if !isIPv4ForwardingEnabled() {
				_ = writeSysctlValue(ctx, "/proc/sys/net/ipv4/ip_forward", "net.ipv4.ip_forward", "1")
			}
			tryEnableUDPGROForwarding(ctx)
		}

		// SAFETY STEP 4: Execute `tailscale up` with explicit non-shell argv and short timeout (returns AuthURL cleanly if NeedsLogin)
		args := []string{
			"up",
			fmt.Sprintf("--accept-dns=%t", req.AcceptDNS),
			fmt.Sprintf("--accept-routes=%t", req.AcceptRoutes),
			fmt.Sprintf("--advertise-exit-node=%t", req.AdvertiseExitNode),
			"--advertise-routes=" + strings.Join(cidrs, ","),
			"--timeout=8s",
		}
		if loginServer != "" {
			args = append(args, "--login-server="+loginServer)
		}
		if hostname != "" {
			args = append(args, "--hostname="+hostname)
		}
		if authKey := strings.TrimSpace(req.AuthKey); authKey != "" {
			args = append(args, "--auth-key="+authKey)
		}

		var cmdBuf bytes.Buffer
		cmd := exec.CommandContext(ctx, binPath, args...)
		cmd.Stdout = &cmdBuf
		cmd.Stderr = &cmdBuf
		upErr := cmd.Run()
		cmdOut := strings.TrimSpace(cmdBuf.String())

		// Re-query status immediately (Note: when NeedsLogin, `tailscale up --timeout=8s` may exit non-zero while AuthURL is ready!)
		status := buildTailscaleStatus(ctx, o)
		if upErr != nil && status.BackendState != "NeedsLogin" && status.BackendState != "Running" {
			// Also extract login URL from stderr if LocalAPI didn't surface it yet
			if strings.Contains(cmdOut, "https://") {
				for _, f := range strings.Fields(cmdOut) {
					if strings.HasPrefix(f, "https://") {
						status.AuthURL = f
						status.BackendState = "NeedsLogin"
						break
					}
				}
			}
			if status.BackendState != "NeedsLogin" {
				writeJSON(w, http.StatusInternalServerError, map[string]any{
					"error":  "执行 tailscale up 失败: " + cmdOut,
					"status": status,
				})
				return
			}
		}

		// Persist user preferences (so post-login auto-reconciler attaches tailscale0 cleanly once login finishes)
		_ = saveTailscalePrefs(cfgDir, prefs)

		// Optional: sync LAN-Only Tailscale allowlist
		if req.AllowTailscalePanel != nil {
			u := loadWebUIUser(cfgDir)
			if u.AllowTailscale != *req.AllowTailscalePanel {
				u.AllowTailscale = *req.AllowTailscalePanel
				_ = saveWebUIUser(cfgDir, u)
			}
		}

		// SAFETY STEP 5: Only attach tailscale0 to dae lan_interface if tailscale0 ACTUALLY exists AND BackendState == Running!
		ts0Exists, _ := isTailscaleInterfaceUp()
		wantAttach := req.ExitNodeProxyViaDae && ts0Exists && status.BackendState == "Running"
		if applyGuard || !wantAttach {
			changed, notes, _, attachErr := applyDaeModelSafelyWithRollback(ctx, o, "tailscale-postup", func(m *DaeConfigModel) (bool, []string) {
				return applyTailscaleGuardToModel(m, wantAttach, ts0Exists)
			})
			if attachErr != nil {
				writeJSON(w, http.StatusOK, map[string]any{
					"ok":      true,
					"warning": attachErr.Error(),
					"status":  buildTailscaleStatus(ctx, o),
				})
				return
			}
			if changed {
				recordTailscaleEvent("auto_attach", "ok", "已同步 dae 接口策略: "+strings.Join(notes, "; "))
			}
		}

		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "tailscale.up", fmt.Sprintf("exitNode=%v proxyViaDae=%v routes=%s state=%s", req.AdvertiseExitNode, req.ExitNodeProxyViaDae, prefs.AdvertiseRoutes, status.BackendState), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"output": cmdOut,
			"status": buildTailscaleStatus(ctx, o),
		})
	}
}

func handleTailscaleDown(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		binPath, installed := findTailscaleBin()
		if !installed {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "宿主机未安装 Tailscale"})
			return
		}
		var req struct {
			StopService bool `json:"stopService"`
			Logout      bool `json:"logout"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()

		cfgDir := filepath.Dir(o.DaeConfig)

		// CRITICAL ANTI-OUTAGE STEP 1: Detach tailscale0 from dae BEFORE stopping Tailscale!
		changed, _, _, detachErr := applyDaeModelSafelyWithRollback(ctx, o, "tailscale-predown", func(m *DaeConfigModel) (bool, []string) {
			if removeLanInterface(m, tailscaleIfaceName) {
				return true, []string{"detach tailscale0 before tailscale down"}
			}
			return false, nil
		})
		if detachErr != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error": "安全拦截：在断开 Tailscale 前卸载 dae tailscale0 失败，已中止断开以防断网: " + detachErr.Error(),
			})
			return
		}
		if changed {
			recordTailscaleEvent("safe_detach", "ok", "断开 Tailscale 前已自动从 dae lan_interface 安全卸载 tailscale0，防止重载断网")
		}

		// Persist ExitNodeProxyViaDae = false so watcher won't re-enable after user explicitly disconnected
		prefs := loadTailscalePrefs(cfgDir)
		prefs.ExitNodeProxyViaDae = false
		_ = saveTailscalePrefs(cfgDir, prefs)

		// STEP 2: Disconnect or logout Tailscale
		subCmd := "down"
		if req.Logout {
			subCmd = "logout"
		}
		out, err := exec.CommandContext(ctx, binPath, subCmd).CombinedOutput()
		if err != nil {
			// If service is already stopped, ignore benign errors
			if isTailscaledServiceActive(ctx) {
				writeJSON(w, http.StatusInternalServerError, map[string]any{
					"error": fmt.Sprintf("执行 tailscale %s 失败: %s", subCmd, strings.TrimSpace(string(out))),
				})
				return
			}
		}

		if req.StopService {
			_ = exec.CommandContext(ctx, "systemctl", "stop", "tailscaled").Run()
		}

		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "tailscale."+subCmd, fmt.Sprintf("stopService=%v detachedDae=%v", req.StopService, changed), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": buildTailscaleStatus(ctx, o),
		})
	}
}

func handleTailscaleDaeGuard(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Action              string `json:"action"` // apply | remove | clean_stale
			ExitNodeProxyViaDae *bool  `json:"exitNodeProxyViaDae"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效请求参数"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()

		cfgDir := filepath.Dir(o.DaeConfig)
		prefs := loadTailscalePrefs(cfgDir)
		if req.ExitNodeProxyViaDae != nil {
			prefs.ExitNodeProxyViaDae = *req.ExitNodeProxyViaDae
			_ = saveTailscalePrefs(cfgDir, prefs)
		}

		ts0Exists, _ := isTailscaleInterfaceUp()
		var changed bool
		var notes []string
		var reloaded bool
		var err error

		switch strings.TrimSpace(req.Action) {
		case "remove":
			changed, notes, reloaded, err = applyDaeModelSafelyWithRollback(ctx, o, "tailscale-remove", func(m *DaeConfigModel) (bool, []string) {
				ok := removeTailscaleGuardFromModel(m)
				return ok, []string{"remove daex:tailscale-guard rules and tailscale0"}
			})
		case "clean_stale":
			changed, notes, reloaded, err = applyDaeModelSafelyWithRollback(ctx, o, "tailscale-clean", func(m *DaeConfigModel) (bool, []string) {
				if !ts0Exists && removeLanInterface(m, tailscaleIfaceName) {
					return true, []string{"clean stale tailscale0 from lan_interface"}
				}
				return false, nil
			})
		default: // "apply"
			attach := prefs.ExitNodeProxyViaDae && ts0Exists
			changed, notes, reloaded, err = applyDaeModelSafelyWithRollback(ctx, o, "tailscale-guard", func(m *DaeConfigModel) (bool, []string) {
				return applyTailscaleGuardToModel(m, attach, ts0Exists)
			})
		}

		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if changed {
			recordTailscaleEvent("guard_apply", "ok", "已更新 dae × Tailscale 安全护栏: "+strings.Join(notes, "; "))
		}

		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "tailscale.dae_guard", fmt.Sprintf("action=%s changed=%v reloaded=%v", req.Action, changed, reloaded), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"changed":  changed,
			"reloaded": reloaded,
			"notes":    notes,
			"status":   buildTailscaleStatus(ctx, o),
		})
	}
}

func handleTailscalePrefs(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AutoReconcile       *bool `json:"autoReconcile"`
			AllowTailscalePanel *bool `json:"allowTailscalePanel"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的偏好参数"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		prefs := loadTailscalePrefs(cfgDir)
		if req.AutoReconcile != nil {
			prefs.AutoReconcile = *req.AutoReconcile
			if err := saveTailscalePrefs(cfgDir, prefs); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存配置失败: " + err.Error()})
				return
			}
		}
		if req.AllowTailscalePanel != nil {
			u := loadWebUIUser(cfgDir)
			u.AllowTailscale = *req.AllowTailscalePanel
			if err := saveWebUIUser(cfgDir, u); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存面板访问策略失败: " + err.Error()})
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"status": buildTailscaleStatus(ctx, o),
		})
	}
}

// startTailscaleGuardWatcher continuously monitors tailscale0 interface liveness vs config.dae
// to prevent outages if Tailscale is stopped/restarted externally via CLI or during boot.
func startTailscaleGuardWatcher(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()

		missingStreak := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cfgDir := filepath.Dir(o.DaeConfig)
				prefs := loadTailscalePrefs(cfgDir)
				if !prefs.AutoReconcile {
					missingStreak = 0
					continue
				}

				raw, err := os.ReadFile(o.DaeConfig)
				if err != nil {
					continue
				}
				model := parseDaeConfigToModel(string(raw))
				inDae := hasLanInterface(&model, tailscaleIfaceName)
				ts0Exists, ts0Up := isTailscaleInterfaceUp()

				// CASE 1: Emergency Anti-Outage Self-Heal!
				// tailscale0 is referenced in config.dae but disappeared from kernel (e.g. `tailscale down` via SSH).
				if inDae && !ts0Exists {
					missingStreak++
					if missingStreak >= 2 {
						healCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
						changed, _, _, healErr := applyDaeModelSafelyWithRollback(healCtx, o, "tailscale-selfheal", func(m *DaeConfigModel) (bool, []string) {
							if removeLanInterface(m, tailscaleIfaceName) {
								return true, []string{"auto-removed missing tailscale0 from lan_interface"}
							}
							return false, nil
						})
						cancel()
						missingStreak = 0
						if healErr == nil && changed {
							msg := "自动防断网自愈：检测到 tailscale0 已离线，已自动从 dae lan_interface 卸载并重载，避免 dae 启动/重载失败"
							log.Printf("[tailscale-guard] %s", msg)
							recordTailscaleEvent("self_heal", "warn", msg)
							recordAudit(cfgDir, "system", "127.0.0.1", "tailscale.self_heal", "removed stale tailscale0 from lan_interface", "ok")
						}
					}
					continue
				}
				missingStreak = 0

				// CASE 2: Post-Login / Post-Reboot Auto-Attach!
				// User wants Exit Node traffic routed via dae, tailscale0 is now UP, and not yet attached.
				if prefs.ExitNodeProxyViaDae && ts0Exists && ts0Up && !inDae {
					chkCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
					st, _ := queryTailscaleLocalAPI(chkCtx)
					cancel()
					if st != nil && st.BackendState == "Running" {
						attCtx, attCancel := context.WithTimeout(ctx, 12*time.Second)
						changed, notes, _, attErr := applyDaeModelSafelyWithRollback(attCtx, o, "tailscale-autoattach", func(m *DaeConfigModel) (bool, []string) {
							return applyTailscaleGuardToModel(m, true, true)
						})
						attCancel()
						if attErr == nil && changed {
							msg := "检测到 Tailscale 已恢复在线，已自动挂载 tailscale0 至 dae 分流并校验重载 (" + strings.Join(notes, "; ") + ")"
							log.Printf("[tailscale-guard] %s", msg)
							recordTailscaleEvent("auto_attach", "ok", msg)
						}
					}
				}
			}
		}
	}()
}
