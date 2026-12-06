package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLANDeviceAliasesAndBindings(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.dae")
	sampleCfg := `
group {
	proxy { policy: min_moving_avg }
	hk_group { policy: min }
}
routing {
	mac('aa:bb:cc:dd:ee:01') -> direct
	sip(10.0.0.50) -> hk_group
	fallback: proxy
}
`
	if err := os.WriteFile(cfgPath, []byte(sampleCfg), 0600); err != nil {
		t.Fatal(err)
	}

	aliases := map[string]LANDeviceAlias{
		"aa:bb:cc:dd:ee:01": {Key: "aa:bb:cc:dd:ee:01", Alias: "Apple TV", Icon: "tv"},
		"10.0.0.50":         {Key: "10.0.0.50", Alias: "Workstation", Icon: "desktop"},
	}
	if err := saveLANDeviceAliases(tmp, aliases); err != nil {
		t.Fatalf("saveLANDeviceAliases failed: %v", err)
	}

	items := []LANDeviceItem{
		{IP: "10.0.0.21", MAC: "AA:BB:CC:DD:EE:01"},
		{IP: "10.0.0.50", MAC: "00:11:22:33:44:55"},
	}
	items, groups := enrichLANDevices(items, cfgPath)
	if len(groups) != 2 {
		t.Fatalf("expected 2 available groups, got %v", groups)
	}
	if items[0].Alias != "Apple TV" || items[0].Icon != "tv" || items[0].BoundAction != "direct" || items[0].BoundBy != "mac" {
		t.Fatalf("unexpected device[0]: %+v", items[0])
	}
	if items[1].Alias != "Workstation" || items[1].Icon != "desktop" || items[1].BoundAction != "hk_group" || items[1].BoundBy != "sip" {
		t.Fatalf("unexpected device[1]: %+v", items[1])
	}

	// Validate MAC quick rule helper
	lhs, err := validateQuickRuleInputWithType("AA:BB:CC:DD:EE:01", "proxy", "mac")
	if err != nil {
		t.Fatalf("expected valid mac quick rule, got err: %v", err)
	}
	if lhs != "mac('aa:bb:cc:dd:ee:01')" {
		t.Fatalf("unexpected mac lhs: %s", lhs)
	}
	if _, err := validateQuickRuleInputWithType("not-a-mac", "proxy", "mac"); err == nil {
		t.Fatalf("expected invalid mac to fail")
	}
}

func TestSubFetchSettingsValidationAndSafeAbort(t *testing.T) {
	tmp := t.TempDir()

	// Invalid proxy URL rejected
	err := saveSubFetchSettings(tmp, SubscriptionFetchSettings{
		FetchMode: "proxy",
		ProxyURL:  "ftp://127.0.0.1:8080",
	})
	if err == nil {
		t.Fatalf("expected unsupported proxy scheme to fail")
	}

	// Valid settings persist and sync with AutomationConfig
	err = saveSubFetchSettings(tmp, SubscriptionFetchSettings{
		FetchMode:            "proxy",
		ProxyURL:             "http://127.0.0.1:7890",
		UserAgent:            "v2rayN/6.40",
		TimeoutSeconds:       15,
		AutoRefreshEnabled:   true,
		RefreshIntervalHours: 6,
	})
	if err != nil {
		t.Fatalf("saveSubFetchSettings failed: %v", err)
	}
	loaded := loadSubFetchSettings(tmp)
	if loaded.FetchMode != "proxy" || loaded.UserAgent != "v2rayN/6.40" || !loaded.AutoRefreshEnabled || loaded.RefreshIntervalHours != 6 {
		t.Fatalf("unexpected loaded settings: %+v", loaded)
	}
	autoCfg := loadAutomationConfig(tmp)
	if !autoCfg.SubAutoRefresh || autoCfg.SubIntervalHours != 6 {
		t.Fatalf("expected AutomationConfig synced, got: %+v", autoCfg)
	}

	// Safe auto-refresh aborts when subscription returns empty content (0 nodes)
	emptySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("# empty subscription\n"))
	}))
	defer emptySrv.Close()

	// Switch back to direct mode so test server is reached directly
	_ = saveSubFetchSettings(tmp, SubscriptionFetchSettings{
		FetchMode: "direct",
		UserAgent: "test-agent/1.0",
	})

	cfgPath := filepath.Join(tmp, "config.dae")
	cfgText := "subscription {\n  test_sub: '" + emptySrv.URL + "'\n}\n"
	if err := os.WriteFile(cfgPath, []byte(cfgText), 0600); err != nil {
		t.Fatal(err)
	}

	report := runSafeSubscriptionAutoRefresh(context.Background(), Options{
		DaeConfig:  cfgPath,
		DaeBin:     "true",
		DaeService: "nonexistent-test-dae",
	}, "test")

	if !report.Aborted || report.Reloaded || report.OK {
		t.Fatalf("expected safe abort on 0 nodes, got %+v", report)
	}
	if !strings.Contains(report.AbortReason, "安全中止") {
		t.Fatalf("unexpected abort reason: %s", report.AbortReason)
	}
}

func TestUnlockProbeParsers(t *testing.T) {
	trace := parseCloudflareTrace("fl=123f\nh=chatgpt.com\nip=198.51.100.1\nloc=JP\ncolo=NRT\nwarp=off\n")
	if trace["loc"] != "JP" || trace["colo"] != "NRT" {
		t.Fatalf("unexpected trace parse: %+v", trace)
	}
	m := ytRegionRe.FindStringSubmatch(`{"INNERTUBE_CONTEXT_GL":"SG","other":1}`)
	if len(m) != 2 || m[1] != "SG" {
		t.Fatalf("expected SG from ytRegionRe, got %v", m)
	}
}
