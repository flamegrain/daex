package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDevicePoliciesInjectionAndExpiry(t *testing.T) {
	rawCfg := `global {
    lan_interface: eth0
    wan_interface: auto
}
group {
    proxy { policy: min_moving_avg }
    media { policy: min_moving_avg }
}
routing {
    pname(NetworkManager, daex) -> must_direct
    dip(geoip:private) -> direct
    domain(geosite:cn) -> direct
    fallback: proxy
}
`
	model := parseDaeConfigToModel(rawCfg)
	policies := map[string]DevicePolicyRecord{
		"aa:bb:cc:dd:ee:01": {
			Key:       "aa:bb:cc:dd:ee:01",
			KeyType:   "mac",
			Policy:    "must_direct",
			Alias:     "NAS",
			ExpiresAt: 0,
		},
		"aa:bb:cc:dd:ee:02": {
			Key:       "aa:bb:cc:dd:ee:02",
			KeyType:   "mac",
			Policy:    "media",
			Alias:     "AppleTV",
			ExpiresAt: time.Now().Add(30 * time.Minute).Unix(),
		},
		"aa:bb:cc:dd:ee:03": {
			Key:       "aa:bb:cc:dd:ee:03",
			KeyType:   "mac",
			Policy:    "block",
			ExpiresAt: time.Now().Add(-5 * time.Minute).Unix(), // expired
		},
	}

	out := applyDevicePoliciesToModel(model, policies)
	// Device policies must appear AFTER pname & geoip:private guard rules and BEFORE domain(geosite:cn)
	if len(out.RoutingRules) != 6 {
		t.Fatalf("expected 6 routing rules, got %d: %+v", len(out.RoutingRules), out.RoutingRules)
	}
	if !strings.Contains(out.RoutingRules[2].Condition, "aa:bb:cc:dd:ee:01") || out.RoutingRules[2].Target != "must_direct" {
		t.Fatalf("expected NAS device rule at index 2, got %+v", out.RoutingRules[2])
	}
	if !strings.Contains(out.RoutingRules[3].Condition, "aa:bb:cc:dd:ee:02") || out.RoutingRules[3].Target != "media" {
		t.Fatalf("expected AppleTV device rule at index 3, got %+v", out.RoutingRules[3])
	}
	// Expired policy must be excluded
	for _, r := range out.RoutingRules {
		if strings.Contains(r.Condition, "aa:bb:cc:dd:ee:03") {
			t.Fatalf("expired device policy should not be injected")
		}
	}
}

func TestDNSWireQueryAndMultiDimRouteSimulate(t *testing.T) {
	pkt, _ := buildDNSQueryPacket("example.com")
	if len(pkt) < 20 {
		t.Fatalf("expected valid DNS query packet, got len=%d", len(pkt))
	}

	rawCfg := `dns {
    upstream {
        alidns: 'udp://223.5.5.5:53'
        googledns: 'https://dns.google/dns-query'
    }
    routing {
        request {
            qname(suffix:baidu.com) -> alidns
            fallback: googledns
        }
    }
}
group {
    proxy { policy: min_moving_avg }
    media { policy: min_moving_avg }
}
routing {
    mac('aa:bb:cc:dd:ee:ff') -> media
    sip(10.0.0.50) -> must_direct
    domain(suffix:baidu.com) -> direct
    fallback: proxy
}
`
	model := parseDaeConfigToModel(rawCfg)

	// MAC-matched device goes to media
	res1 := simulateRoute(&model, RouteSimulateRequest{
		Domain: "netflix.com",
		MAC:    "AA:BB:CC:DD:EE:FF",
	})
	if res1.Outbound != "media" || res1.DNSUpstream != "googledns" {
		t.Fatalf("unexpected MAC route sim: %+v", res1)
	}

	// SIP-matched device goes to must_direct
	res2 := simulateRoute(&model, RouteSimulateRequest{
		Domain: "github.com",
		SIP:    "10.0.0.50",
	})
	if res2.Outbound != "must_direct" {
		t.Fatalf("unexpected SIP route sim: %+v", res2)
	}

	// Domestic domain hits alidns + direct
	res3 := simulateRoute(&model, RouteSimulateRequest{
		Domain: "www.baidu.com",
	})
	if res3.Outbound != "direct" || res3.DNSUpstream != "alidns" {
		t.Fatalf("unexpected CN route sim: %+v", res3)
	}
}

func TestRuleLinterAndAutoFix(t *testing.T) {
	rawCfg := `group {
    proxy { policy: min_moving_avg }
}
routing {
    domain(suffix:google.com) -> proxy
    domain(full:mail.google.com) -> proxy
    domain(suffix:google.com) -> direct
    domain(suffix:example.org) -> missing_group
    fallback: proxy
    domain(suffix:after.com) -> direct
}
`
	model := parseDaeConfigToModel(rawCfg)
	rep := lintRoutingRules(model)
	if len(rep.Issues) < 4 {
		t.Fatalf("expected at least 4 lint issues, got %d: %+v", len(rep.Issues), rep.Issues)
	}

	codes := map[string]bool{}
	for _, is := range rep.Issues {
		codes[is.Code] = true
	}
	for _, want := range []string{"shadowed", "duplicate", "dangling_group", "after_fallback"} {
		if !codes[want] {
			t.Fatalf("expected lint code %q in %+v", want, rep.Issues)
		}
	}

	fixed, removed := autoFixRoutingRules(model)
	if removed != 3 {
		t.Fatalf("expected 3 auto-fixed rules (shadowed + duplicate + after_fallback), got %d", removed)
	}
	if len(fixed.RoutingRules) != 3 {
		t.Fatalf("expected 3 remaining rules, got %d", len(fixed.RoutingRules))
	}
}

func TestParseRemoteRuleListAndInject(t *testing.T) {
	sample := `payload:
  - DOMAIN-SUFFIX,ads.example.com
  - '+.tracker.test'
  - ||banner.sample.org^
  - 0.0.0.0 telemetry.demo.net
  - IP-CIDR,203.0.113.0/24,no-resolve
`
	doms, cidrs := parseRemoteRuleList(sample, "auto", 100)
	if len(doms) != 4 {
		t.Fatalf("expected 4 domains, got %v", doms)
	}
	if len(cidrs) != 1 || cidrs[0] != "203.0.113.0/24" {
		t.Fatalf("expected 1 CIDR 203.0.113.0/24, got %v", cidrs)
	}
}

func TestConfigReverseExporterAndTokens(t *testing.T) {
	vlessURI := fmt.Sprintf("%s://11111111-2222-3333-4444-555555555555@node.example.net:443?security=tls&sni=node.example.net#US-Node", "vless")
	trojanURI := fmt.Sprintf("%s://secretpass@jp.example.net:443?sni=jp.example.net#JP-Node", "trojan")
	rawCfg := fmt.Sprintf(`node {
    us1: '%s'
    jp1: '%s'
}
group {
    proxy { policy: min_moving_avg }
}
routing {
    dip(geoip:private) -> direct
    domain(geosite:cn) -> direct
    fallback: proxy
}
`, vlessURI, trojanURI)

	clashRes, err := exportDaeConfig(context.Background(), rawCfg, "", "clash", false)
	if err != nil {
		t.Fatalf("clash export failed: %v", err)
	}
	if clashRes.NodesCount != 2 || !strings.Contains(clashRes.Content, "type: vless") || !strings.Contains(clashRes.Content, "type: trojan") || !strings.Contains(clashRes.Content, "MATCH,proxy") {
		t.Fatalf("unexpected clash export:\n%s", clashRes.Content)
	}

	sbRes, err := exportDaeConfig(context.Background(), rawCfg, "", "singbox", false)
	if err != nil {
		t.Fatalf("singbox export failed: %v", err)
	}
	var sbDoc map[string]any
	if err := json.Unmarshal([]byte(sbRes.Content), &sbDoc); err != nil {
		t.Fatalf("invalid singbox json: %v", err)
	}
	if sbRes.NodesCount != 2 {
		t.Fatalf("expected 2 singbox nodes, got %d", sbRes.NodesCount)
	}

	b64Res, err := exportDaeConfig(context.Background(), rawCfg, "", "base64", false)
	if err != nil {
		t.Fatalf("base64 export failed: %v", err)
	}
	dec, err := base64.StdEncoding.DecodeString(b64Res.Content)
	if err != nil || !strings.Contains(string(dec), "US-Node") || !strings.Contains(string(dec), "JP-Node") {
		t.Fatalf("unexpected base64 export: %v / %s", err, string(dec))
	}

	// Verify export token & quick token auth isolation
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.dae")
	_ = os.WriteFile(cfgPath, []byte(rawCfg), 0640)
	o := Options{DaeConfig: cfgPath}

	tok := generateRandomHex(20)
	_ = saveExportTokenConfig(tmpDir, ExportTokenConfig{Enabled: true, Token: tok})
	_ = saveQuickTokenConfig(tmpDir, QuickTokenConfig{Enabled: true, Token: tok})

	// Unauthorized request blocked
	recUnauth := httptest.NewRecorder()
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/sub/export?format=clash&token=wrong", nil)
	handlePublicSubExport(o).ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong export token, got %d", recUnauth.Code)
	}

	// Authorized export works
	recOK := httptest.NewRecorder()
	reqOK := httptest.NewRequest(http.MethodGet, "/api/sub/export?format=clash&subs=0&token="+tok, nil)
	handlePublicSubExport(o).ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusOK || !strings.Contains(recOK.Body.String(), "US-Node") {
		t.Fatalf("expected 200 clash export, got %d: %s", recOK.Code, recOK.Body.String())
	}

	// Quick status with Bearer token works
	recQuick := httptest.NewRecorder()
	reqQuick := httptest.NewRequest(http.MethodGet, "/api/quick/status", nil)
	reqQuick.Header.Set("Authorization", "Bearer "+tok)
	handleQuickStatus(o).ServeHTTP(recQuick, reqQuick)
	if recQuick.Code != http.StatusOK || !strings.Contains(recQuick.Body.String(), `"mode":"rule"`) {
		t.Fatalf("expected 200 quick status, got %d: %s", recQuick.Code, recQuick.Body.String())
	}
}

func TestLatencyHistorySummary(t *testing.T) {
	now := time.Now()
	peakTime := time.Date(now.Year(), now.Month(), now.Day(), 21, 30, 0, 0, now.Location())
	pts := []LatencyPoint{
		{Timestamp: peakTime.Add(-6 * time.Hour).Unix(), Latencies: map[string]int{"google": 80, "openai": 120}},
		{Timestamp: peakTime.Unix(), Latencies: map[string]int{"google": 140, "openai": 220}},
		{Timestamp: peakTime.Add(10 * time.Minute).Unix(), Latencies: map[string]int{"google": 160, "openai": -1}},
	}
	sums := summarizeLatencyHistory(pts)
	found := false
	for _, s := range sums {
		if s.ID == "google" {
			found = true
			if s.PeakAvgMs != 150 || s.UptimePct != 100.0 {
				t.Fatalf("unexpected google latency summary: %+v", s)
			}
		}
		if s.ID == "openai" && s.UptimePct >= 70.0 {
			t.Fatalf("expected openai uptime ~66.6%%, got %+v", s)
		}
	}
	if !found {
		t.Fatalf("google summary missing")
	}
}
