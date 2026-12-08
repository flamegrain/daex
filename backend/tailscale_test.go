package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatDaeGlobalValue_MultiLanInterface(t *testing.T) {
	model := parseDaeConfigToModel(defaultBlankDaeConfig)
	if !addLanInterface(&model, "tailscale0") {
		t.Fatal("expected addLanInterface to report change")
	}
	if addLanInterface(&model, "tailscale0") {
		t.Fatal("expected duplicate addLanInterface to be idempotent")
	}
	out := serializeModelToDae(model)
	if !strings.Contains(out, "lan_interface: eth0, tailscale0\n") {
		t.Fatalf("expected unquoted comma list for lan_interface, got:\n%s", out)
	}
	if strings.Contains(out, "'eth0, tailscale0'") {
		t.Fatalf("lan_interface must NOT wrap multi-interface list in quotes:\n%s", out)
	}

	// Removing tailscale0 preserves eth0 cleanly
	if !removeLanInterface(&model, "tailscale0") {
		t.Fatal("expected removeLanInterface to remove tailscale0")
	}
	out2 := serializeModelToDae(model)
	if !strings.Contains(out2, "lan_interface: eth0\n") {
		t.Fatalf("expected eth0 preserved after detach, got:\n%s", out2)
	}
}

func TestIsTailscaleIP_AndLanOnlyMiddleware(t *testing.T) {
	cases := []struct {
		addr string
		want bool
	}{
		{"100.64.0.1:54321", true},
		{"100.100.100.100:80", true},
		{"100.127.255.254:9091", true},
		{"[fd7a:115c:a1e0::42]:9091", true},
		{"100.63.255.255:1234", false},
		{"100.128.0.1:1234", false},
		{"1.1.1.1:443", false},
		{"192.168.1.10:1234", false},
	}
	for _, tc := range cases {
		if got := isTailscaleIP(tc.addr); got != tc.want {
			t.Errorf("isTailscaleIP(%q) = %v, want %v", tc.addr, got, tc.want)
		}
	}

	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.dae")
	u := loadWebUIUser(tmpDir)
	u.LanOnly = true
	u.AllowTailscale = false
	if err := saveWebUIUser(tmpDir, u); err != nil {
		t.Fatalf("saveWebUIUser: %v", err)
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mw := authMiddleware(Options{DaeConfig: cfgPath}, okHandler)

	// Blocked when AllowTailscale=false
	req1 := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req1.RemoteAddr = "100.64.10.5:50000"
	rec1 := httptest.NewRecorder()
	mw.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for Tailscale IP when allowTailscale=false, got %d", rec1.Code)
	}

	// Allowed when AllowTailscale=true
	u.AllowTailscale = true
	if err := saveWebUIUser(tmpDir, u); err != nil {
		t.Fatalf("saveWebUIUser: %v", err)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req2.RemoteAddr = "100.64.10.5:50000"
	rec2 := httptest.NewRecorder()
	mw.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for Tailscale IP when allowTailscale=true, got %d", rec2.Code)
	}

	// Public internet IP still blocked even when AllowTailscale=true
	req3 := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	req3.RemoteAddr = "203.0.113.5:50000"
	rec3 := httptest.NewRecorder()
	mw.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for public IP even when allowTailscale=true, got %d", rec3.Code)
	}
}

func TestTailscaleGuardIdempotentAndStaleIfaceSelfHeal(t *testing.T) {
	model := parseDaeConfigToModel(defaultBlankDaeConfig)
	origCount := len(model.RoutingRules)

	// 1. Apply guardrails while tailscale0 is UP and attachIface=true
	changed, notes := applyTailscaleGuardToModel(&model, true, true)
	if !changed || len(notes) < 4 {
		t.Fatalf("expected guardrails + tailscale0 attach, changed=%v notes=%v", changed, notes)
	}
	if !hasLanInterface(&model, "tailscale0") {
		t.Fatal("expected tailscale0 in lan_interface")
	}
	if !hasTailscaleProcessBypass(&model) || !hasTailscaleCGNATBypass(&model) || !hasTailscaleWireGuardBypass(&model) {
		t.Fatal("expected all 3 anti-loop guard rules installed")
	}

	// Verify serialized syntax quotes IPv6 CIDR properly for dae lexer
	serialized := serializeModelToDae(model)
	if !strings.Contains(serialized, "dip(100.64.0.0/10, 'fd7a:115c:a1e0::/48') -> must_direct") {
		t.Fatalf("expected quoted IPv6 CIDR in routing rule, got:\n%s", serialized)
	}

	// 2. Idempotency check
	changed2, _ := applyTailscaleGuardToModel(&model, true, true)
	if changed2 {
		t.Fatal("expected second applyTailscaleGuardToModel to be idempotent")
	}

	// 3. Simulate tailscale0 disappearing externally -> audit MUST raise critical StaleIfaceDanger!
	audit := auditTailscaleDaeCoexistence(&model, true, false, false, nil, defaultTailscalePrefs())
	if !audit.StaleIfaceDanger || audit.Status != "danger" || !audit.CanOneClickFix {
		t.Fatalf("expected critical StaleIfaceDanger audit when tailscale0 missing, got %+v", audit)
	}

	// 4. Self-heal with tailscale0Exists=false MUST remove stale tailscale0 even if attachIface=true
	healed, _ := applyTailscaleGuardToModel(&model, true, false)
	if !healed || hasLanInterface(&model, "tailscale0") || !hasLanInterface(&model, "eth0") {
		t.Fatalf("expected stale tailscale0 removed and eth0 kept, lan_interface=%q", model.Globals["lan_interface"])
	}

	// 5. Full remove cleans only managed rules and preserves user rules
	if !removeTailscaleGuardFromModel(&model) {
		t.Fatal("expected removeTailscaleGuardFromModel to remove managed rules")
	}
	if len(model.RoutingRules) != origCount {
		t.Fatalf("expected original %d user rules preserved, got %d", origCount, len(model.RoutingRules))
	}
}

func TestTailscaleAuditDNSAndUpstreamExitConflict(t *testing.T) {
	model := parseDaeConfigToModel(defaultBlankDaeConfig)
	applyTailscaleGuardToModel(&model, false, true)

	prefs := defaultTailscalePrefs()
	prefs.AcceptDNS = true
	raw := &tsRawStatus{
		BackendState: "Running",
		ExitNodeStatus: &struct {
			ID           string   `json:"ID"`
			Online       bool     `json:"Online"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		}{ID: "remote-exit", Online: true},
	}

	audit := auditTailscaleDaeCoexistence(&model, true, true, true, raw, prefs)
	if audit.Status != "danger" {
		t.Fatalf("expected danger when AcceptDNS=true and using upstream ExitNode, got %+v", audit)
	}
	foundDNS, foundGw := false, false
	for _, c := range audit.Checks {
		if c.ID == "dns_isolation" && c.Status == "danger" {
			foundDNS = true
		}
		if c.ID == "gateway_forwarding" && c.Status == "danger" {
			foundGw = true
		}
	}
	if !foundDNS || !foundGw {
		t.Fatalf("expected both dns_isolation and gateway_forwarding danger checks, got %+v", audit.Checks)
	}
}

func TestTailscaleInputValidators(t *testing.T) {
	cidrs, err := validateCIDRList("192.168.3.10/24, 10.0.0.0/24, 192.168.3.0/24")
	if err != nil || len(cidrs) != 2 || cidrs[0] != "192.168.3.0/24" {
		t.Fatalf("unexpected CIDR normalization: %v err=%v", cidrs, err)
	}
	if _, err := validateCIDRList("not-a-cidr"); err == nil {
		t.Fatal("expected error for invalid CIDR")
	}
	if u, err := validateLoginServerURL("https://headscale.example.com/"); err != nil || u != "https://headscale.example.com" {
		t.Fatalf("unexpected loginServer validation: %q err=%v", u, err)
	}
	if _, err := validateLoginServerURL("ftp://bad.example.com"); err == nil {
		t.Fatal("expected error for non-http loginServer")
	}
}
