package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditLogRingBuffer(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 5; i++ {
		recordAudit(dir, "admin", "192.168.100.20", "test.action", "step", "ok")
	}
	auditMu.Lock()
	entries := loadAuditEntriesLocked(dir)
	auditMu.Unlock()
	if len(entries) != 5 {
		t.Fatalf("expected 5 audit entries, got %d", len(entries))
	}
	if entries[0].Actor != "admin" || entries[0].Action != "test.action" {
		t.Fatalf("unexpected entry: %+v", entries[0])
	}
}

func TestNotifyWebhookDispatchAndValidation(t *testing.T) {
	if err := validateNotifyURL("ftp://example.com"); err == nil {
		t.Fatal("expected ftp:// URL to be rejected")
	}
	if err := validateNotifyURL("https://hooks.example.com/notify"); err != nil {
		t.Fatalf("expected https URL valid, got %v", err)
	}

	var received map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&received)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := defaultNotifyConfig()
	cfg.Enabled = true
	cfg.Channel = "webhook"
	cfg.WebhookURL = srv.URL

	if err := sendNotification(context.Background(), cfg, "Alert Title", "Alert Body"); err != nil {
		t.Fatalf("sendNotification failed: %v", err)
	}
	if received["title"] != "Alert Title" || received["message"] != "Alert Body" {
		t.Fatalf("unexpected webhook payload: %+v", received)
	}
}

func TestSystemSnapshotExportExcludesSecretsAndValidatesEntries(t *testing.T) {
	dir := t.TempDir()
	cfgFile := filepath.Join(dir, "config.dae")
	_ = os.WriteFile(cfgFile, []byte("global {}\n"), 0600)
	_ = os.MkdirAll(filepath.Join(dir, "configs"), 0700)
	_ = os.WriteFile(filepath.Join(dir, "configs", "alt.dae"), []byte("global {}\n"), 0600)
	_ = os.MkdirAll(filepath.Join(dir, "data"), 0700)
	_ = os.WriteFile(filepath.Join(dir, "data", ".session_secret"), []byte("topsecret"), 0600)
	_ = os.WriteFile(filepath.Join(dir, "data", "webui_user.json"), []byte(`{"username":"admin"}`), 0600)
	_ = os.WriteFile(filepath.Join(dir, "data", "notify_config.json"), []byte(`{"enabled":false}`), 0600)

	archive, manifest, err := buildSystemSnapshotArchive(Options{DaeConfig: cfgFile})
	if err != nil {
		t.Fatalf("buildSystemSnapshotArchive failed: %v", err)
	}
	if len(manifest.Files) < 3 {
		t.Fatalf("expected >= 3 exported files, got %v", manifest.Files)
	}

	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatalf("gzip open failed: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	seen := map[string]bool{}
	for {
		hdr, nextErr := tr.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			t.Fatalf("tar read failed: %v", nextErr)
		}
		seen[hdr.Name] = true
	}

	if !seen["config.dae"] || !seen["configs/alt.dae"] || !seen["data/notify_config.json"] {
		t.Fatalf("missing expected snapshot entries: %+v", seen)
	}
	if seen["data/.session_secret"] || seen["data/webui_user.json"] {
		t.Fatalf("secrets must NEVER be included in snapshot export: %+v", seen)
	}

	if isAllowedSnapshotEntry("data/.session_secret") || isAllowedSnapshotEntry("../etc/passwd") || isAllowedSnapshotEntry("configs/a/b.dae") {
		t.Fatal("unsafe snapshot entry should be rejected")
	}
	if !isAllowedSnapshotEntry("config.dae") || !isAllowedSnapshotEntry("configs/alt.dae") || !isAllowedSnapshotEntry("data/notify_config.json") {
		t.Fatal("valid snapshot entries should be allowed")
	}
}

func TestIsVirtualInterface(t *testing.T) {
	for _, virt := range []string{"lo", "docker0", "br-123456", "veth98ab12", "dae0", "wg0", "tailscale0"} {
		if !isVirtualInterface(virt) {
			t.Fatalf("expected %q to be classified as virtual interface", virt)
		}
	}
	for _, phys := range []string{"eth0", "ens18", "enp3s0", "wlan0"} {
		if isVirtualInterface(phys) {
			t.Fatalf("expected %q to be classified as physical interface", phys)
		}
	}
}

func TestSecurityHeadersIncludeCSPAndHSTS(t *testing.T) {
	h := securityHeadersMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("expected strict CSP header, got %q", csp)
	}
	if hsts := rec.Header().Get("Strict-Transport-Security"); !strings.Contains(hsts, "max-age=") {
		t.Fatalf("expected HSTS header on HTTPS request, got %q", hsts)
	}
}
