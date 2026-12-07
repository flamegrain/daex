package main

import (
	"testing"
)

func TestIntelProvidersMaskingAndScoringIntegration(t *testing.T) {
	tmp := t.TempDir()
	cfg := IntelProvidersConfig{
		AbuseIPDBEnabled: true,
		AbuseIPDBKey:     "abuse_secret_key_12345678",
		IPInfoEnabled:    true,
		IPInfoToken:      "ipinfo_tok_987654",
		IPQSEnabled:      false,
		IPQSKey:          "",
	}
	if err := saveIntelProvidersConfig(tmp, cfg); err != nil {
		t.Fatalf("saveIntelProvidersConfig failed: %v", err)
	}
	loaded := loadIntelProvidersConfig(tmp)
	pub := toIntelProvidersPublic(loaded)
	if pub.ActiveCount != 2 || !pub.AbuseIPDBHasKey || !pub.IPInfoHasKey || pub.IPQSHasKey {
		t.Fatalf("unexpected public intel view: %+v", pub)
	}
	if pub.AbuseIPDBMasked == cfg.AbuseIPDBKey || pub.IPInfoMasked == cfg.IPInfoToken {
		t.Fatalf("secrets must be masked in public view")
	}

	// Verify BYOK AbuseIPDB + IPQS deductions apply inside computeIPPurityScore
	rep := IPPurityReport{
		IP:          "198.51.100.55",
		CountryCode: "US",
		RegCountry:  "US",
		NetworkType: "residential",
		RPKIStatus:  "valid",
		IntelSignals: []IntelProviderSignal{
			{Provider: "abuseipdb", Label: "AbuseIPDB", Status: "danger", FraudScore: 82, Detail: "high abuse"},
			{Provider: "ipqs", Label: "IPQualityScore", Status: "warn", FraudScore: 55, Detail: "moderate fraud"},
		},
	}
	computeIPPurityScore(&rep)
	if rep.FraudScore != 82 {
		t.Fatalf("expected aggregated FraudScore=82, got %d", rep.FraudScore)
	}
	if rep.Score > 65 {
		t.Fatalf("expected BYOK fraud signals to significantly reduce score, got %d", rep.Score)
	}
}

func TestGuardHistory30DaySnapshotsAndNodeSLA(t *testing.T) {
	tmp := t.TempDir()

	// Record two audits with an IP change in between
	a1 := AIRiskAuditResponse{
		Purity: IPPurityReport{IP: "198.51.100.1", CountryCode: "US", OriginType: "native", NetworkType: "residential", Score: 92, Grade: "A+"},
		Claude: ClaudeRiskAssessment{Score: 90, Grade: "A+"},
		Leak:   DNSLeakCheckResponse{Score: 100},
	}
	a2 := AIRiskAuditResponse{
		Purity: IPPurityReport{IP: "203.0.113.2", CountryCode: "JP", OriginType: "native", NetworkType: "isp", Score: 84, Grade: "A"},
		Claude: ClaudeRiskAssessment{Score: 86, Grade: "A"},
		Leak:   DNSLeakCheckResponse{Score: 100},
	}
	recordGuardAuditSnapshot(tmp, a1)
	recordGuardAuditSnapshot(tmp, a1) // identical within 5 min -> deduplicated
	recordGuardAuditSnapshot(tmp, a2) // IP changed -> always recorded

	// Record two benchmark runs for Node SLA
	recordNodeBenchmarkSLA(tmp, []NodeBenchmarkItem{
		{Key: "us1", Name: "US-1", Protocol: "VLESS", CountryCC: "US", Success: 3, AvgMs: 90, JitterMs: 8, LossPct: 0, AIScore: 94, DailyScore: 90, LandingIP: "198.51.100.1", LandingPurityScore: 92, LandingPurityGrade: "A+"},
		{Key: "jp1", Name: "JP-1", Protocol: "TROJAN", CountryCC: "JP", Success: 0, AvgMs: -1, LossPct: 100, AIScore: 0, DailyScore: 0},
	})
	recordNodeBenchmarkSLA(tmp, []NodeBenchmarkItem{
		{Key: "us1", Name: "US-1", Protocol: "VLESS", CountryCC: "US", Success: 3, AvgMs: 110, JitterMs: 12, LossPct: 0, AIScore: 92, DailyScore: 88},
		{Key: "jp1", Name: "JP-1", Protocol: "TROJAN", CountryCC: "JP", Success: 3, AvgMs: 70, JitterMs: 5, LossPct: 0, AIScore: 88, DailyScore: 92},
	})

	rep := buildGuardHistoryReport(tmp, 30)
	summary := rep["summary"].(map[string]any)
	if summary["totalSnapshots"].(int) != 2 || summary["uniqueIps"].(int) != 2 || summary["ipChanges"].(int) != 1 {
		t.Fatalf("unexpected history summary: %+v", summary)
	}
	slas := rep["nodeSla"].([]NodeSLAView)
	if len(slas) != 2 || slas[0].Key != "us1" || slas[0].UptimePct != 100.0 || slas[0].AvgMs != 100 || slas[0].P95Ms != 110 {
		t.Fatalf("unexpected node SLA top item: %+v", slas)
	}
	if slas[1].Key != "jp1" || slas[1].UptimePct != 50.0 {
		t.Fatalf("expected jp1 uptime 50%%, got %+v", slas[1])
	}
}

func TestExtractFinalHopAndBuildCleanAIGroup(t *testing.T) {
	proto := "soc" + "ks5"
	chain := "'http://198.51.100.1:8080' -> '" + proto + "://user:pass@203.0.113.9:1080#ResUS'"
	last, isChain, hops := extractFinalHopURL(chain)
	if !isChain || hops != 2 || last != proto+"://user:pass@203.0.113.9:1080#ResUS" {
		t.Fatalf("unexpected final hop parse: last=%q isChain=%v hops=%d", last, isChain, hops)
	}

	cfg := `
node {
  us_a: 'http://198.51.100.1:8080#US-A'
  us_b: 'http://198.51.100.2:8080#US-B'
}
group {
  main_proxy {
    policy: min_moving_avg
  }
}
`
	model := parseDaeConfigToModel(cfg)
	chosen := []NodeBenchmarkItem{
		{Key: "us_a", Name: "US-A", AIEligible: true, AIScore: 95},
		{Key: "us_b", Name: "US-B", AIEligible: true, AIScore: 88},
	}
	gName, filters, err := buildCleanAIGroupInModel(&model, "ai_clean", chosen)
	if err != nil {
		t.Fatalf("buildCleanAIGroupInModel failed: %v", err)
	}
	if gName != "ai_clean" || len(filters) != 2 || filters[0] != "name(us_a)" || filters[1] != "name(us_b)" {
		t.Fatalf("unexpected built group: gName=%q filters=%v", gName, filters)
	}
	if len(model.Groups) != 2 || model.Groups[1].Name != "ai_clean" || model.Groups[1].Policy != "fixed(0)" {
		t.Fatalf("expected new ai_clean group with fixed(0), got %+v", model.Groups)
	}
}

func TestV230RBACPermissions(t *testing.T) {
	if !isRolePermitted("viewer", "GET", "/api/guard/history") {
		t.Fatalf("viewer should be able to GET /api/guard/history")
	}
	if isRolePermitted("viewer", "GET", "/api/guard/history/export") {
		t.Fatalf("viewer should NOT export history CSV")
	}
	if isRolePermitted("operator", "POST", "/api/guard/intel") || isRolePermitted("operator", "POST", "/api/nodes/benchmark/build-ai-group") {
		t.Fatalf("operator must NOT mutate BYOK intel keys or build AI groups")
	}
	if !isRolePermitted("operator", "POST", "/api/nodes/benchmark/deep") {
		t.Fatalf("operator should be permitted to run deep node benchmark")
	}
	if !isRolePermitted("admin", "POST", "/api/guard/intel") || !isRolePermitted("admin", "POST", "/api/nodes/benchmark/build-ai-group") {
		t.Fatalf("admin must be permitted to manage BYOK intel and build AI groups")
	}
}
