package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateMosDNSPresetYAML(t *testing.T) {
	tmp := t.TempDir()
	paths := MosDNSPaths{
		BinPath:     "/usr/local/bin/mosdns",
		ServiceName: "mosdns",
		ConfigPath:  filepath.Join(tmp, "config.yaml"),
		ConfigDir:   tmp,
		WorkDir:     filepath.Join(tmp, "work"),
		RulesDir:    filepath.Join(tmp, "rules"),
		DataDir:     filepath.Join(tmp, "data"),
		StatePath:   filepath.Join(tmp, "mosdns_config.json"),
		GeoState:    filepath.Join(tmp, "mosdns_geodata.json"),
	}
	ensureMosDNSRuleFiles(paths)
	// Populate whitelist & blocklist to verify rule loading
	if err := os.WriteFile(filepath.Join(paths.RulesDir, "whitelist.txt"), []byte("# MosDNS Rules\npingpongx.com\nairwallex.com\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.RulesDir, "blocklist.txt"), []byte("ads.example.com\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.DataDir, "geosite_cn.txt"), []byte("baidu.com\nqq.com\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.DataDir, "geoip_cn.txt"), []byte("223.5.5.0/24\n"), 0644); err != nil {
		t.Fatal(err)
	}

	cfg := defaultMosDNSConfig()
	cfg.ListenPort = 5335
	cfg.CloudflareEnabled = true
	cfg.CloudflareIPs = []string{"104.16.132.229"}
	cfg.DaeIntegrationMode = "dae_upstream"

	yamlOut := generateMosDNSPresetYAML(cfg, paths)
	mustContain := []string{
		`http: "127.0.0.1:8338"`,
		"tag: whitelist",
		"tag: blocklist",
		"tag: geosite_cn",
		"tag: geoip_cn",
		"tag: cloudflare_cidr",
		"tag: lazy_cache",
		"tag: forward_local",
		"tag: forward_remote",
		"exec: metrics_collector all",
		"exec: query_summary blocked",
		"exec: black_hole 104.16.132.229",
		`listen: ":5335"`,
	}
	for _, needle := range mustContain {
		if !strings.Contains(yamlOut, needle) {
			t.Errorf("expected generated YAML to contain %q, got:\n%s", needle, yamlOut)
		}
	}
	if cnt := strings.Count(yamlOut, "metrics_collector blocked"); cnt != 1 {
		t.Errorf("expected exactly 1 metrics_collector blocked registration, got %d", cnt)
	}

	// Verify dae_frontend mode generates forward_dae passthrough
	cfg.DaeIntegrationMode = "dae_frontend"
	cfg.ListenPort = 53
	yamlFrontend := generateMosDNSPresetYAML(cfg, paths)
	if !strings.Contains(yamlFrontend, "tag: forward_dae") || !strings.Contains(yamlFrontend, "exec: $forward_dae") {
		t.Errorf("expected dae_frontend mode to include forward_dae, got:\n%s", yamlFrontend)
	}
}

func TestParseMosDNSPrometheusAndQueryLog(t *testing.T) {
	sampleMetrics := `
# HELP mosdns_cache_hit_total cache hits
mosdns_cache_hit_total{tag="lazy_cache"} 120
mosdns_cache_lazy_hit_total{tag="lazy_cache"} 30
mosdns_cache_query_total{tag="lazy_cache"} 200
mosdns_cache_size_current{tag="lazy_cache"} 85
mosdns_metrics_collector_query_total{name="all"} 500
mosdns_metrics_collector_query_total{name="blocked"} 100
mosdns_metrics_collector_response_latency_millisecond_sum{name="all"} 2500
mosdns_metrics_collector_response_latency_millisecond_count{name="all"} 500
`
	p := parseMosDNSPrometheusMetrics(sampleMetrics)
	if p.total != 500 || p.blocked != 100 || p.cacheHit != 120 || p.cacheLazyHit != 30 || p.cacheSize != 85 {
		t.Fatalf("unexpected parsed prometheus metrics: %+v", p)
	}
	if p.latencySumMs != 2500 || p.latencyCount != 500 {
		t.Fatalf("unexpected latency metrics: sum=%v count=%d", p.latencySumMs, p.latencyCount)
	}

	line := `2026-12-16T19:29:10.758+0800	INFO	main_seq.r1	blocked	{"uqid": 1, "client": "127.0.0.1", "qname": "play.googleapis.com.", "qtype": 1, "qclass": 1, "rcode": 0, "elapsed": "80.32µs"}`
	entry, ok := parseMosDNSQuerySummaryLine(line)
	if !ok {
		t.Fatalf("expected query_summary line to parse")
	}
	if entry.Domain != "play.googleapis.com." || entry.Status != "BLOCKED" || entry.QType != "A" || entry.ClientIP != "127.0.0.1" {
		t.Fatalf("unexpected parsed entry: %+v", entry)
	}
	if entry.Time != "19:29:10" {
		t.Fatalf("expected time 19:29:10, got %s", entry.Time)
	}
}

func TestSyncMosDNSWithDaeUpstreamAndRevert(t *testing.T) {
	tmp := t.TempDir()
	daeCfgPath := filepath.Join(tmp, "config.dae")
	if err := os.WriteFile(daeCfgPath, []byte(defaultBlankDaeConfig), 0600); err != nil {
		t.Fatal(err)
	}
	o := Options{
		DaeBin:     "/nonexistent/dae", // skips binary validate in unit test
		DaeConfig:  daeCfgPath,
		DaeService: "dae",
		BackupDir:  filepath.Join(tmp, "backups"),
	}
	_ = os.MkdirAll(o.BackupDir, 0700)

	cfg := defaultMosDNSConfig()
	cfg.Enabled = true
	cfg.ListenPort = 5335
	cfg.DaeIntegrationMode = "dae_upstream"
	cfg.DNSForward = true

	changed, _, err := syncMosDNSWithDae(context.Background(), o, cfg)
	if err != nil {
		t.Fatalf("syncMosDNSWithDae failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected config.dae to change")
	}

	b, err := os.ReadFile(daeCfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	if !strings.Contains(text, "mosdns: 'udp://127.0.0.1:5335'") {
		t.Errorf("expected mosdns upstream in config.dae, got:\n%s", text)
	}
	if !strings.Contains(text, "pname(mosdns) && l4proto(udp) && dport(53) -> must_direct") {
		t.Errorf("expected anti-loop guard in config.dae, got:\n%s", text)
	}

	linked, _ := inspectDaeMosDNSLink(o, cfg)
	if !linked {
		t.Errorf("expected inspectDaeMosDNSLink to report linked=true")
	}

	// Switch to dae_frontend -> should cleanly remove mosdns upstream & anti-loop guard
	cfg.DaeIntegrationMode = "dae_frontend"
	cfg.ListenPort = 53
	changed2, _, err := syncMosDNSWithDae(context.Background(), o, cfg)
	if err != nil {
		t.Fatalf("syncMosDNSWithDae revert failed: %v", err)
	}
	if !changed2 {
		t.Fatalf("expected revert to change config.dae")
	}
	b2, _ := os.ReadFile(daeCfgPath)
	text2 := string(b2)
	if strings.Contains(text2, "mosdns: 'udp://127.0.0.1:5335'") {
		t.Errorf("expected mosdns upstream removed in dae_frontend mode, got:\n%s", text2)
	}
	if strings.Contains(text2, "auto-managed by daeX") {
		t.Errorf("expected auto-managed mosdns anti-loop removed in dae_frontend mode, got:\n%s", text2)
	}
}
