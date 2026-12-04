package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestParseDiagnosticInput(t *testing.T) {
	host, ip, port, probeURL, err := parseDiagnosticInput("https://api.openai.com/v1/models")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if host != "api.openai.com" || ip != "" || port != "443" || probeURL != "https://api.openai.com/v1/models" {
		t.Fatalf("unexpected parse result: host=%q ip=%q port=%q url=%q", host, ip, port, probeURL)
	}

	host, ip, port, probeURL, err = parseDiagnosticInput("1.1.1.1")
	if err != nil || host != "1.1.1.1" || ip != "1.1.1.1" || port != "443" || probeURL != "https://1.1.1.1" {
		t.Fatalf("IP parse mismatch: host=%q ip=%q port=%q url=%q err=%v", host, ip, port, probeURL, err)
	}

	if _, _, _, _, err := parseDiagnosticInput("   "); err == nil {
		t.Fatalf("expected error on empty target")
	}
}

func TestValidateQuickRuleInputSip(t *testing.T) {
	cond, err := validateQuickRuleInputWithType("192.168.100.42", "proxy", "sip")
	if err != nil || cond != "sip(192.168.100.42)" {
		t.Fatalf("expected sip(192.168.100.42), got %q err=%v", cond, err)
	}
	cond, err = validateQuickRuleInputWithType("192.168.100.0/24", "direct", "sip")
	if err != nil || cond != "sip(192.168.100.0/24)" {
		t.Fatalf("expected sip(192.168.100.0/24), got %q err=%v", cond, err)
	}
	if _, err := validateQuickRuleInputWithType("not-an-ip", "direct", "sip"); err == nil {
		t.Fatalf("expected error on invalid sip")
	}
}

func TestAggregateLANDevices(t *testing.T) {
	events := []ConnectionAuditItem{
		{Timestamp: "2026-12-03 10:00:01", SrcIP: "192.168.100.20:51234", Domain: "www.google.com", Outbound: "main_proxy"},
		{Timestamp: "2026-12-03 10:00:05", SrcIP: "192.168.100.20:51235", Domain: "github.com", Outbound: "main_proxy"},
		{Timestamp: "2026-12-03 10:00:08", SrcIP: "192.168.100.20:51236", Domain: "www.baidu.com", Outbound: "direct"},
		{Timestamp: "2026-12-03 10:00:02", SrcIP: "192.168.100.55:44321", Domain: "netflix.com", Outbound: "main_proxy"},
		{Timestamp: "2026-12-03 10:00:03", SrcIP: "127.0.0.1:1234", Domain: "localhost", Outbound: "direct"},
	}
	arp := map[string][2]string{
		"192.168.100.20": {"aa:bb:cc:dd:ee:01", "eth0"},
	}
	devices := aggregateLANDevices(events, arp)
	if len(devices) != 2 {
		t.Fatalf("expected 2 non-loopback devices, got %d", len(devices))
	}
	if devices[0].IP != "192.168.100.20" || devices[0].ConnCount != 3 || devices[0].MAC != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("unexpected top device: %+v", devices[0])
	}
	if devices[0].Outbounds["main_proxy"] != 2 || devices[0].Outbounds["direct"] != 1 {
		t.Fatalf("unexpected outbound counts: %+v", devices[0].Outbounds)
	}
}

func TestHandleGetBackupContent(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.dae")
	bakDir := filepath.Join(dir, "backups")
	_ = os.MkdirAll(bakDir, 0700)
	_ = os.WriteFile(cfgPath, []byte("global { log_level: info }\n"), 0600)
	_ = os.WriteFile(filepath.Join(bakDir, "config-old.dae"), []byte("global { log_level: warn }\n"), 0600)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/backups/{name}/content", handleGetBackupContent(Options{
		DaeConfig: cfgPath,
		BackupDir: bakDir,
	}))

	req := httptest.NewRequest(http.MethodGet, "/api/backups/config-old.dae/content", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK             bool   `json:"ok"`
		BackupContent  string `json:"backupContent"`
		CurrentContent string `json:"currentContent"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if resp.BackupContent != "global { log_level: warn }\n" || resp.CurrentContent != "global { log_level: info }\n" {
		t.Fatalf("content mismatch: %+v", resp)
	}
}

func TestHandleSelectGroupPolicyValidation(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.dae")
	_ = os.WriteFile(cfgPath, []byte("group {\n    proxy {\n        policy: min_moving_avg\n    }\n}\n"), 0600)

	h := handleSelectGroupPolicy(Options{DaeConfig: cfgPath, BackupDir: filepath.Join(dir, "backups"), DaeBin: "/bin/true"})

	// Reject invalid policy syntax
	badBody := bytes.NewBufferString(`{"group":"proxy","policy":"rm -rf /"}`)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/nodes/group/select", badBody))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid policy, got %d", rec.Code)
	}

	// Reject unknown group
	missBody := bytes.NewBufferString(`{"group":"nonexistent","policy":"fixed(0)"}`)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/nodes/group/select", missBody))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown group, got %d", rec.Code)
	}
}
