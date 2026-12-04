package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAtomicWriteFile(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "config.dae")

	if err := atomicWriteFile(target, []byte("first-version"), 0600); err != nil {
		t.Fatalf("initial atomicWriteFile failed: %v", err)
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat failed: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected perm 0600, got %o", info.Mode().Perm())
	}

	if err := atomicWriteFile(target, []byte("second-version"), 0600); err != nil {
		t.Fatalf("overwrite atomicWriteFile failed: %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if string(got) != "second-version" {
		t.Fatalf("content = %q, want second-version", string(got))
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.dae" {
		t.Fatalf("unexpected leftover temp files in dir: %v", entries)
	}
}

func TestBodyLimitMiddleware(t *testing.T) {
	readAll := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	h := bodyLimitMiddleware(64, readAll)

	// Oversized regular API request must fail
	req1 := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(strings.Repeat("a", 128)))
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized /api/config, got %d", rec1.Code)
	}

	// Small regular API request must succeed
	req2 := httptest.NewRequest(http.MethodPost, "/api/config", strings.NewReader(`{"ok":true}`))
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 for small /api/config, got %d", rec2.Code)
	}

	// Upload endpoint is exempt from global small body cap
	req3 := httptest.NewRequest(http.MethodPost, "/api/update/dae/upload", strings.NewReader(strings.Repeat("b", 128)))
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 for exempt upload endpoint, got %d", rec3.Code)
	}
}

func TestValidateQuickRuleInput(t *testing.T) {
	cond, err := validateQuickRuleInput("Example.COM.", "direct")
	if err != nil || cond != "domain(suffix: example.com)" {
		t.Fatalf("domain validation got (%q, %v)", cond, err)
	}

	condIP, err := validateQuickRuleInput("1.1.1.1", "main_proxy")
	if err != nil || condIP != "dip(1.1.1.1)" {
		t.Fatalf("IP validation got (%q, %v)", condIP, err)
	}

	badInputs := [][2]string{
		{"", "direct"},
		{"example.com", ""},
		{"example.com) -> direct\n#", "direct"},
		{"example.com", "direct\nfallback: block"},
		{"bad domain with space", "direct"},
	}
	for _, pair := range badInputs {
		if _, err := validateQuickRuleInput(pair[0], pair[1]); err == nil {
			t.Errorf("expected error for invalid input (%q, %q), got nil", pair[0], pair[1])
		}
	}
}

func TestResolveQuickRuleTarget(t *testing.T) {
	cfgFallback := `
group {
    main_proxy {
        policy: min_moving_avg
    }
    ai_proxy {
        policy: min_moving_avg
    }
}
routing {
    domain(geosite:cn) -> direct
    fallback: main_proxy
}
`
	m1 := parseDaeConfigToModel(cfgFallback)
	if got := resolveQuickRuleTarget(&m1, "proxy"); got != "main_proxy" {
		t.Fatalf("expected proxy -> main_proxy via fallback, got %q", got)
	}
	if got := resolveQuickRuleTarget(&m1, "direct"); got != "direct" {
		t.Fatalf("expected direct unchanged, got %q", got)
	}

	cfgExplicitProxy := `
group {
    proxy {
        policy: min_moving_avg
    }
    main_proxy {
        policy: min_moving_avg
    }
}
routing {
    fallback: main_proxy
}
`
	m2 := parseDaeConfigToModel(cfgExplicitProxy)
	if got := resolveQuickRuleTarget(&m2, "proxy"); got != "proxy" {
		t.Fatalf("expected explicit proxy group preserved, got %q", got)
	}
}

func TestParseLogEntryToConnectionAndSSE(t *testing.T) {
	entry := parseLogLine(`Dec 03 13:20:01 dae-gateway dae[100]: level=info msg="dialer" src=192.168.100.20:54321 to=142.250.1.1:443 sniffed=www.google.com outbound=main_proxy network=tcp`)
	item, ok := parseLogEntryToConnection(entry)
	if !ok {
		t.Fatal("expected relevant log line to parse into ConnectionAuditItem")
	}
	if item.Domain != "www.google.com" || item.Outbound != "main_proxy" || item.SrcIP != "192.168.100.20:54321" {
		t.Fatalf("unexpected parsed connection item: %+v", item)
	}

	irrelevant := parseLogLine(`Dec 03 13:20:01 dae-gateway dae[100]: heartbeat passed memory=18MB`)
	if _, ok := parseLogEntryToConnection(irrelevant); ok {
		t.Fatal("expected unrelated heartbeat line not to match ConnectionAuditItem")
	}

	rec := httptest.NewRecorder()
	prepareSSEHeaders(rec)
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream header, got %q", ct)
	}
	if rec.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("expected X-Accel-Buffering: no, got %q", rec.Header().Get("X-Accel-Buffering"))
	}
	if err := writeSSEEvent(rec, rec, "connection", item); err != nil {
		t.Fatalf("writeSSEEvent failed: %v", err)
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "event: connection\ndata: ") || !strings.HasSuffix(body, "\n\n") {
		t.Fatalf("unexpected SSE framing: %q", body)
	}
}

func TestFetchSubscriptionNodesBlocksPathTraversal(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.dae")
	_ = os.WriteFile(cfgPath, []byte(""), 0600)

	badInputs := []string{
		"file:///etc/passwd",
		"file://../../../etc/passwd",
		"../../etc/passwd",
		"/etc/hosts",
	}
	for _, raw := range badInputs {
		if _, err := fetchSubscriptionNodes(context.Background(), "sub", raw, cfgPath); err == nil {
			t.Fatalf("expected path traversal subscription %q to be rejected", raw)
		}
	}
}
