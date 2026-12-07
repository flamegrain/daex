package main

import (
	"strings"
	"testing"
)

func TestReverseIPv4ForDNSBL(t *testing.T) {
	rev, ok := reverseIPv4ForDNSBL("198.51.100.42")
	if !ok || rev != "42.100.51.198" {
		t.Fatalf("expected 42.100.51.198, got ok=%v rev=%q", ok, rev)
	}
	if _, ok := reverseIPv4ForDNSBL("2001:db8::1"); ok {
		t.Fatalf("expected IPv6 to return ok=false for IPv4 DNSBL reversal")
	}
	if !isDNSBLErrorReturn("zen.spamhaus.org", "127.255.255.254") {
		t.Fatalf("expected Spamhaus public resolver error code to be filtered")
	}
	if isDNSBLErrorReturn("zen.spamhaus.org", "127.0.0.4") {
		t.Fatalf("expected real Spamhaus hit 127.0.0.4 not to be filtered")
	}
}

func TestComputeIPPurityScoreNativeVsBroadcastAndDNSBL(t *testing.T) {
	cleanRes := IPPurityReport{
		IP:          "198.51.100.10",
		CountryCode: "US",
		RegCountry:  "US",
		NetworkType: "residential",
		RPKIStatus:  "valid",
		DNSBLResults: []DNSBLCheckItem{
			{List: "Spamhaus ZEN", Zone: "zen.spamhaus.org", Listed: false},
			{List: "DroneBL", Zone: "dnsbl.dronebl.org", Listed: false},
		},
	}
	computeIPPurityScore(&cleanRes)
	if cleanRes.Score != 100 || cleanRes.Grade != "A+" || cleanRes.OriginType != "native" {
		t.Fatalf("expected 100/A+/native for clean US residential, got %d/%s/%s", cleanRes.Score, cleanRes.Grade, cleanRes.OriginType)
	}
	if len(cleanRes.Scenarios) != 6 || cleanRes.Scenarios[0].Scenario != "claude" || cleanRes.Scenarios[0].Level != "recommended" {
		t.Fatalf("expected claude scenario recommended, got %+v", cleanRes.Scenarios)
	}

	dirtyDC := IPPurityReport{
		IP:          "203.0.113.7",
		CountryCode: "US",
		RegCountry:  "NL",
		GeoConflict: true,
		NetworkType: "datacenter",
		RPKIStatus:  "invalid",
		DNSBLResults: []DNSBLCheckItem{
			{List: "Spamhaus ZEN", Zone: "zen.spamhaus.org", Listed: true, Response: "127.0.0.2"},
		},
	}
	computeIPPurityScore(&dirtyDC)
	if dirtyDC.OriginType != "broadcast" {
		t.Fatalf("expected broadcast origin type, got %q", dirtyDC.OriginType)
	}
	if dirtyDC.Score >= 40 || dirtyDC.Grade == "A+" || dirtyDC.Grade == "A" || dirtyDC.Grade == "B" {
		t.Fatalf("expected low score for dirty broadcast datacenter IP, got %d/%s", dirtyDC.Score, dirtyDC.Grade)
	}
	if dirtyDC.Scenarios[0].Level != "not_recommended" {
		t.Fatalf("expected claude not_recommended for listed datacenter IP, got %+v", dirtyDC.Scenarios[0])
	}

	hkRes := IPPurityReport{
		IP:          "198.51.100.88",
		CountryCode: "HK",
		RegCountry:  "HK",
		NetworkType: "residential",
		RPKIStatus:  "valid",
	}
	computeIPPurityScore(&hkRes)
	if hkRes.Scenarios[0].Level != "not_recommended" {
		t.Fatalf("expected HK to be not_recommended for Claude regardless of purity, got %+v", hkRes.Scenarios[0])
	}
}

func TestEvaluateClaudeRiskAndHardening(t *testing.T) {
	cfgText := `
global {
  lan_interface: eth0
}
dns {
  upstream {
    alidns: 'udp://223.5.5.5:53'
    googledns: 'https://dns.google/dns-query'
  }
  routing {
    request {
      qname(geosite:cn) -> alidns
      fallback: alidns
    }
  }
}
group {
  ai_proxy {
    policy: min_moving_avg
  }
}
routing {
  dip(geoip:private) -> direct
  domain(suffix: claude.ai) -> ai_proxy
  fallback: direct
}
`
	model := parseDaeConfigToModel(cfgText)
	model.Nodes = []ConfigNodeItem{
		{Key: "us1", Name: "US-1"},
		{Key: "us2", Name: "US-2"},
	}

	purity := IPPurityReport{
		IP:          "198.51.100.20",
		CountryCode: "US",
		RegCountry:  "US",
		OriginType:  "native",
		NetworkType: "residential",
		Score:       95,
		Grade:       "A+",
	}
	leak := DNSLeakCheckResponse{Verdict: "no_leak", Score: 100, IPv6LeakStatus: "ipv6_disabled"}

	// Before hardening: platform.claude.com falls back to direct, group is min_moving_avg, QUIC not blocked
	before := evaluateClaudeRisk(
		&model, purity, leak,
		map[string]string{"ip": "198.51.100.20", "loc": "US", "colo": "SJC"}, 200, 120, "",
		map[string]string{"ip": "203.0.113.5", "loc": "US", "colo": "LAX"}, 200, 130,
		401, "", 140, "",
	)
	if before.Score > 45 {
		t.Fatalf("expected score capped <=45 when Claude domains leak to direct / split IP, got %d", before.Score)
	}
	if before.QUICBlocked {
		t.Fatalf("expected QUICBlocked=false before hardening")
	}

	// Apply all 4 one-click hardening actions
	applied, _, tgt := applyAIHardeningToModel(&model, []string{
		"add_claude_domains",
		"lock_ai_group_fixed",
		"block_anthropic_quic",
		"add_ai_dns_remote",
	}, "ai_proxy")
	if tgt != "ai_proxy" || len(applied) != 4 {
		t.Fatalf("expected 4 actions applied on ai_proxy, got applied=%v tgt=%q", applied, tgt)
	}

	serialized := serializeModelToDae(model)
	reloaded := parseDaeConfigToModel(serialized)
	reloaded.Nodes = model.Nodes

	after := evaluateClaudeRisk(
		&reloaded, purity, leak,
		map[string]string{"ip": "198.51.100.20", "loc": "US", "colo": "SJC"}, 200, 110, "",
		map[string]string{"ip": "198.51.100.20", "loc": "US", "colo": "SJC"}, 200, 115,
		401, "", 120, "",
	)
	if after.Score < 90 || after.Grade != "A+" {
		t.Fatalf("expected A+ (>=90) after full hardening, got %d/%s (%+v)", after.Score, after.Grade, after.Dimensions)
	}
	if !after.QUICBlocked || !strings.HasPrefix(after.TargetGroupPolicy, "fixed(") {
		t.Fatalf("expected QUIC blocked and fixed policy, got quic=%v policy=%q", after.QUICBlocked, after.TargetGroupPolicy)
	}

	// Verify jurisdiction veto
	vetoRes := evaluateClaudeRisk(
		&reloaded, purity, leak,
		map[string]string{"ip": "198.51.100.20", "loc": "HK", "colo": "HKG"}, 200, 80, "",
		map[string]string{"ip": "198.51.100.20", "loc": "HK", "colo": "HKG"}, 200, 85,
		403, "cloudflare", 90, "",
	)
	if !vetoRes.Vetoed || vetoRes.Score != 0 || vetoRes.RiskLevel != "critical" {
		t.Fatalf("expected veto/0/critical for HK exit, got veto=%v score=%d level=%s", vetoRes.Vetoed, vetoRes.Score, vetoRes.RiskLevel)
	}
}

func TestNodeBenchmarkScoring(t *testing.T) {
	usGood := NodeBenchmarkItem{
		Key:       "us_clean",
		Name:      "🇺🇸 US-Silicon-01",
		Protocol:  "VLESS",
		CountryCC: "US",
		Samples:   3,
		Success:   3,
		AvgMs:     85,
		MinMs:     80,
		MaxMs:     90,
		JitterMs:  10,
		LossPct:   0,
		TLSVersion: "TLS 1.3",
	}
	computeNodeBenchmarkScores(&usGood, "security=reality")
	if usGood.AIScore < 88 || usGood.AIGrade != "S" || !usGood.AIEligible {
		t.Fatalf("expected US low-jitter VLESS node to get S tier AI score, got %d/%s eligible=%v", usGood.AIScore, usGood.AIGrade, usGood.AIEligible)
	}

	hkFast := NodeBenchmarkItem{
		Key:       "hk_fast",
		Name:      "🇭🇰 HK-Edge-01",
		Protocol:  "TROJAN",
		CountryCC: "HK",
		Samples:   3,
		Success:   3,
		AvgMs:     28,
		MinMs:     25,
		MaxMs:     30,
		JitterMs:  5,
		LossPct:   0,
	}
	computeNodeBenchmarkScores(&hkFast, "")
	if hkFast.DailyScore < 90 || hkFast.AIEligible || hkFast.AIScore > 20 {
		t.Fatalf("expected HK node to have high daily score but be AI ineligible, got daily=%d ai=%d eligible=%v", hkFast.DailyScore, hkFast.AIScore, hkFast.AIEligible)
	}
}

func TestV210RBACPermissions(t *testing.T) {
	if !isRolePermitted("viewer", "GET", "/api/diagnostics/ip-purity") {
		t.Fatalf("viewer should be allowed to GET ip-purity")
	}
	if !isRolePermitted("viewer", "POST", "/api/diagnostics/ai-risk-audit") {
		t.Fatalf("viewer should be allowed to POST read-only ai-risk-audit")
	}
	if isRolePermitted("viewer", "POST", "/api/diagnostics/ai-risk-fix") {
		t.Fatalf("viewer must NOT be allowed to mutate config via ai-risk-fix")
	}
	if isRolePermitted("operator", "POST", "/api/diagnostics/ai-risk-fix") {
		t.Fatalf("operator must NOT be allowed to mutate config via ai-risk-fix")
	}
	if !isRolePermitted("admin", "POST", "/api/diagnostics/ai-risk-fix") {
		t.Fatalf("admin must be allowed to POST ai-risk-fix")
	}
}
