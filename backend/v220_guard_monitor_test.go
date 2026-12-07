package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvaluateGuardPatrolDecision(t *testing.T) {
	cfg := AIGuardMonitorConfig{
		Enabled:         true,
		IntervalMin:     15,
		MinPurityScore:  60,
		RequireClaudeOK: true,
		AlertOnIPChange: true,
		KillSwitchMode:  "strict_block",
	}
	prev := AIGuardMonitorStatus{
		LastEgressIP:    "198.51.100.10",
		LastCountryCode: "US",
	}

	// Case 1: Clean IP changed from US -> JP, purity ok, Claude ok -> IPChanged only, no kill-switch
	auditOK := AIRiskAuditResponse{
		Purity: IPPurityReport{IP: "203.0.113.20", CountryCode: "JP", Score: 85, Grade: "A"},
		Claude: ClaudeRiskAssessment{Score: 88, Grade: "A", RiskLevel: "safe"},
	}
	d1 := evaluateGuardPatrolDecision(cfg, prev, auditOK)
	if !d1.IPChanged || d1.RiskTriggered || d1.ShouldTripKS {
		t.Fatalf("expected IPChanged only, got %+v", d1)
	}

	// Case 2: Jurisdiction veto (HK) -> triggers strict kill-switch
	auditVeto := AIRiskAuditResponse{
		Purity: IPPurityReport{IP: "203.0.113.99", CountryCode: "HK", Score: 90, Grade: "A+"},
		Claude: ClaudeRiskAssessment{Score: 0, Grade: "F", RiskLevel: "critical", Vetoed: true, VetoReason: "HK unsupported"},
	}
	d2 := evaluateGuardPatrolDecision(cfg, prev, auditVeto)
	if !d2.RiskTriggered || !d2.ShouldTripKS {
		t.Fatalf("expected kill-switch trip on jurisdiction veto, got %+v", d2)
	}

	// Case 3: Purity dropped below threshold in alert_only mode -> RiskTriggered but no kill-switch trip
	cfgAlert := cfg
	cfgAlert.KillSwitchMode = "alert_only"
	auditDirty := AIRiskAuditResponse{
		Purity: IPPurityReport{IP: "198.51.100.10", CountryCode: "US", Score: 42, Grade: "D", DNSBLListed: 1},
		Claude: ClaudeRiskAssessment{Score: 52, Grade: "D", RiskLevel: "high"},
	}
	d3 := evaluateGuardPatrolDecision(cfgAlert, prev, auditDirty)
	if !d3.RiskTriggered || d3.ShouldTripKS {
		t.Fatalf("expected alert without kill-switch in alert_only mode, got %+v", d3)
	}
}

func TestTripAndRestoreAIKillSwitchRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.dae")
	bakDir := filepath.Join(tmp, "backups")
	origCfg := `global {
  lan_interface: eth0
}
group {
  ai_proxy {
    policy: fixed(0)
  }
}
routing {
  dip(geoip:private) -> direct
  domain(suffix: claude.ai) -> ai_proxy
  fallback: ai_proxy
}
`
	if err := os.WriteFile(cfgPath, []byte(origCfg), 0640); err != nil {
		t.Fatal(err)
	}

	// Pre-seed one protected device with an existing custom policy (ai_proxy) and another with default policy
	macA := "aa:bb:cc:dd:ee:01"
	macB := "aa:bb:cc:dd:ee:02"
	if err := saveDevicePolicies(tmp, map[string]DevicePolicyRecord{
		macA: {Key: macA, KeyType: "mac", Policy: "ai_proxy", Alias: "MacBook-AI"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := setDeviceKillSwitchProtection(tmp, macA, true); err != nil {
		t.Fatal(err)
	}
	if err := setDeviceKillSwitchProtection(tmp, macB, true); err != nil {
		t.Fatal(err)
	}

	opts := Options{
		DaeConfig:  cfgPath,
		BackupDir:  bakDir,
		DaeBin:     "/nonexistent-dae-bin-skip-validate",
		DaeService: "nonexistent-service-test",
	}

	// 1. Trip Kill-Switch
	if err := tripAIKillSwitch(context.Background(), opts, "test HK drift"); err != nil {
		t.Fatalf("tripAIKillSwitch failed: %v", err)
	}
	trippedCfg, _ := os.ReadFile(cfgPath)
	trippedText := string(trippedCfg)
	if !strings.Contains(trippedText, aiKillSwitchComment) || !strings.Contains(trippedText, "mac('"+macA+"') -> block") || !strings.Contains(trippedText, "mac('"+macB+"') -> block") {
		t.Fatalf("expected kill-switch block rules for AI domains & both protected MACs, got:\n%s", trippedText)
	}
	st := loadAIGuardMonitorState(tmp)
	if !st.Status.KillSwitchTripped || len(st.Status.SavedBlockedKeys) != 2 {
		t.Fatalf("expected KillSwitchTripped=true with 2 saved keys, got %+v", st.Status)
	}

	// 2. Restore Kill-Switch
	if err := restoreAIKillSwitch(context.Background(), opts, "admin", "127.0.0.1"); err != nil {
		t.Fatalf("restoreAIKillSwitch failed: %v", err)
	}
	restoredCfg, _ := os.ReadFile(cfgPath)
	restoredText := string(restoredCfg)
	if strings.Contains(restoredText, aiKillSwitchComment) {
		t.Fatalf("expected killswitch rule removed after restore, got:\n%s", restoredText)
	}
	if !strings.Contains(restoredText, "mac('"+macA+"') -> ai_proxy") {
		t.Fatalf("expected macA restored to ai_proxy, got:\n%s", restoredText)
	}
	if strings.Contains(restoredText, macB) {
		t.Fatalf("expected macB (previously default) to have no block rule after restore, got:\n%s", restoredText)
	}
	st2 := loadAIGuardMonitorState(tmp)
	if st2.Status.KillSwitchTripped {
		t.Fatalf("expected KillSwitchTripped=false after restore")
	}
}

func TestLockNodeToGroupInModel(t *testing.T) {
	cfg := `
node {
  us_clean: 'http://198.51.100.1:8080#US-Clean'
}
group {
  ai_proxy {
    filter: subtag(my_sub)
    policy: min_moving_avg
  }
}
`
	model := parseDaeConfigToModel(cfg)
	grp, filt, err := lockNodeToGroupInModel(&model, "ai_proxy", "us_clean", "US-Clean")
	if err != nil {
		t.Fatalf("lockNodeToGroupInModel error: %v", err)
	}
	if grp != "ai_proxy" || filt != "name(us_clean)" {
		t.Fatalf("unexpected grp=%q filt=%q", grp, filt)
	}
	if model.Groups[0].Policy != "fixed(0)" || model.Groups[0].Filters[0] != "name(us_clean)" || len(model.Groups[0].Filters) != 2 {
		t.Fatalf("expected fixed(0) with pinned filter first + fallback kept, got %+v", model.Groups[0])
	}
}

func TestV220RBACPermissions(t *testing.T) {
	if !isRolePermitted("viewer", "GET", "/api/guard/monitor") {
		t.Fatalf("viewer should be able to GET /api/guard/monitor")
	}
	if !isRolePermitted("operator", "POST", "/api/guard/monitor/run") {
		t.Fatalf("operator should be able to trigger manual patrol")
	}
	if isRolePermitted("operator", "POST", "/api/guard/monitor") || isRolePermitted("operator", "POST", "/api/guard/monitor/trip") || isRolePermitted("operator", "POST", "/api/nodes/benchmark/lock") {
		t.Fatalf("operator must NOT mutate guard config, trip kill-switch, or lock group nodes")
	}
	if !isRolePermitted("admin", "POST", "/api/guard/monitor/restore") || !isRolePermitted("admin", "POST", "/api/nodes/benchmark/lock") {
		t.Fatalf("admin must be permitted to restore kill-switch and lock benchmark nodes")
	}
}
