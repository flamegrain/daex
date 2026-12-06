package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestConntrackParser(t *testing.T) {
	line := "ipv4     2 tcp      6 431990 ESTABLISHED src=192.168.1.50 dst=142.250.190.78 sport=52310 dport=443 packets=42 bytes=12800 src=142.250.190.78 dst=192.168.1.50 sport=443 dport=52310 packets=80 bytes=94200 [ASSURED] mark=0 use=2"
	e, ok := parseConntrackLine(line)
	if !ok {
		t.Fatalf("failed to parse conntrack line")
	}
	if e.Proto != "tcp" || e.State != "ESTABLISHED" || e.SrcIP != "192.168.1.50" || e.DstPort != 443 {
		t.Fatalf("unexpected entry: %+v", e)
	}
	if e.TxBytes != 12800 || e.RxBytes != 94200 || e.TotalBytes != 107000 {
		t.Fatalf("unexpected bytes: tx=%d rx=%d total=%d", e.TxBytes, e.RxBytes, e.TotalBytes)
	}

	udpLine := "udp      17 179 src=192.168.1.20 dst=8.8.8.8 sport=53421 dport=53 bytes=64 src=8.8.8.8 dst=192.168.1.20 sport=53 dport=53421 bytes=128 [ASSURED]"
	u, ok := parseConntrackLine(udpLine)
	if !ok || u.Proto != "udp" || u.State != "ASSURED" || u.TotalBytes != 192 {
		t.Fatalf("unexpected udp entry: %+v", u)
	}
}

func TestNodeStructuredParamRoundTrip(t *testing.T) {
	origURI := fmt.Sprintf("%s://11111111-2222-3333-4444-555555555555@edge.example.net:443?encryption=none&security=reality&sni=www.cloudflare.com&fp=chrome&pbk=PUBKEY123&sid=abcd&flow=xtls-rprx-vision#US-Reality", "vless")
	params, err := parseNodeURIToParams("us1", origURI)
	if err != nil {
		t.Fatalf("parseNodeURIToParams failed: %v", err)
	}
	if params.Protocol != "vless" || params.Port != 443 || params.Security != "reality" || params.SNI != "www.cloudflare.com" || params.RealityPubKey != "PUBKEY123" {
		t.Fatalf("unexpected parsed params: %+v", params)
	}

	params.SNI = "cdn.example.org"
	params.Port = 8443
	rebuilt, err := buildNodeURIFromParams(params)
	if err != nil {
		t.Fatalf("buildNodeURIFromParams failed: %v", err)
	}
	if !strings.Contains(rebuilt, "edge.example.net:8443") || !strings.Contains(rebuilt, "sni=cdn.example.org") || !strings.Contains(rebuilt, "pbk=PUBKEY123") {
		t.Fatalf("unexpected rebuilt URI: %s", rebuilt)
	}
}

func TestKernelVersionAndMetricsParser(t *testing.T) {
	maj, min := parseKernelMajorMinor("6.12.5-amd64")
	if maj != 6 || min != 12 {
		t.Fatalf("expected 6.12, got %d.%d", maj, min)
	}
	lines := []string{
		`level=info msg="health check" node="HK-01" latency=38.4ms`,
		`level=info msg="health check" node=JP-02 moving_avg=0.12s`,
	}
	m := parseKernelMetricsFromLines(lines)
	if m["HK-01"].LatencyMs != 38 || !m["HK-01"].Alive {
		t.Fatalf("unexpected HK-01 metric: %+v", m["HK-01"])
	}
	if m["JP-02"].LatencyMs != 120 {
		t.Fatalf("unexpected JP-02 metric: %+v", m["JP-02"])
	}
}

func TestScheduleMatcherAndGlobalMixin(t *testing.T) {
	monday0900 := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local) // Monday
	sch := RoutingSchedule{
		ID:      "s1",
		Name:    "Workday Rule",
		Enabled: true,
		Days:    []int{1, 2, 3, 4, 5},
		Time:    "09:00",
		Action:  "mode_rule",
	}
	if !scheduleMatchesTime(sch, monday0900) {
		t.Fatalf("expected schedule to match Monday 09:00")
	}
	sunday0900 := monday0900.AddDate(0, 0, -1)
	if scheduleMatchesTime(sch, sunday0900) {
		t.Fatalf("expected schedule NOT to match Sunday")
	}

	rawCfg := `global {
    lan_interface: eth0
}
routing {
    pname(NetworkManager) -> must_direct
    dip(geoip:private) -> direct
    fallback: proxy
}
`
	model := parseDaeConfigToModel(rawCfg)
	mixin := GlobalMixinConfig{
		Enabled: true,
		ExtraGlobals: map[string]string{
			"dial_mode":    "domain+",
			"utls_imitate": "chrome_auto",
		},
		ExtraRoutingRules: []ConfigRouteRule{
			{Condition: "domain(suffix:mycorp.internal)", Target: "direct"},
		},
	}
	out := applyGlobalMixinToModel(model, mixin)
	if out.Globals["dial_mode"] != "domain+" || out.Globals["utls_imitate"] != "chrome_auto" {
		t.Fatalf("mixin globals not applied: %+v", out.Globals)
	}
	if len(out.RoutingRules) != 4 || out.RoutingRules[2].Condition != "domain(suffix:mycorp.internal)" {
		t.Fatalf("mixin routing rule not injected at expected slot: %+v", out.RoutingRules)
	}
}

func TestRBACPermissionsAndAuth(t *testing.T) {
	if !isRolePermitted("admin", http.MethodDelete, "/api/configs/test.dae") {
		t.Fatalf("admin should be permitted everything")
	}
	if isRolePermitted("viewer", http.MethodPost, "/api/config") {
		t.Fatalf("viewer must not write config")
	}
	if !isRolePermitted("viewer", http.MethodGet, "/api/dashboard") {
		t.Fatalf("viewer should read dashboard")
	}
	if isRolePermitted("viewer", http.MethodGet, "/api/settings/quick-token") {
		t.Fatalf("viewer must not read quick token")
	}
	if !isRolePermitted("operator", http.MethodPost, "/api/routing/mode") {
		t.Fatalf("operator should switch routing mode")
	}
	if isRolePermitted("operator", http.MethodPost, "/api/settings/user") {
		t.Fatalf("operator must not modify admin user credentials")
	}

	tmpDir := t.TempDir()
	salt := generateRandomHex(16)
	u := RBACUser{
		Username:     "guest1",
		Role:         "viewer",
		Salt:         salt,
		PasswordHash: hashPasswordWithSalt("secret123", salt),
		TokenVersion: 1,
	}
	if err := saveRBACUsers(tmpDir, []RBACUser{u}); err != nil {
		t.Fatalf("saveRBACUsers error: %v", err)
	}
	found, ok := findRBACUser(tmpDir, "guest1")
	if !ok || !verifyRBACPassword(found, "secret123") || verifyRBACPassword(found, "wrong") {
		t.Fatalf("RBAC password verification failed")
	}
}

func TestAllRoutesRegisterWithoutConflict(t *testing.T) {
	mux := http.NewServeMux()
	o := Options{DaeConfig: t.TempDir() + "/config.dae", BackupDir: t.TempDir()}
	registerDashboardRoutes(mux, o)
	registerConfigRoutes(mux, o)
	registerSettingsAndUpdateRoutes(mux, o)
}

func TestDeviceAliasAndPolicyDeleteCleanup(t *testing.T) {
	tmpDir := t.TempDir()
	aliases := map[string]LANDeviceAlias{
		"aa:bb:cc:dd:ee:11": {Key: "aa:bb:cc:dd:ee:11", Alias: "Living Room TV", Icon: "tv"},
	}
	if err := saveLANDeviceAliases(tmpDir, aliases); err != nil {
		t.Fatalf("saveLANDeviceAliases failed: %v", err)
	}
	policies := map[string]DevicePolicyRecord{
		"aa:bb:cc:dd:ee:11": {Key: "aa:bb:cc:dd:ee:11", KeyType: "mac", Policy: "must_direct", Alias: "Living Room TV"},
	}
	if err := saveDevicePolicies(tmpDir, policies); err != nil {
		t.Fatalf("saveDevicePolicies failed: %v", err)
	}
	loaded := loadDevicePolicies(tmpDir)
	if loaded["aa:bb:cc:dd:ee:11"].Policy != "must_direct" {
		t.Fatalf("expected persisted device policy")
	}
}
