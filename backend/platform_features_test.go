package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGzipAndSecurityHeadersMiddleware(t *testing.T) {
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hello":"world","data":"` + strings.Repeat("x", 200) + `"}`))
	})
	h := securityHeadersMiddleware(gzipMiddleware(inner))

	req := httptest.NewRequest(http.MethodGet, "/api/dashboard", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options: nosniff")
	}
	if rec.Header().Get("X-Frame-Options") != "SAMEORIGIN" {
		t.Fatalf("missing X-Frame-Options: SAMEORIGIN")
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", rec.Header().Get("Content-Encoding"))
	}
	gzr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatalf("invalid gzip body: %v", err)
	}
	plain, err := io.ReadAll(gzr)
	_ = gzr.Close()
	if err != nil || !strings.Contains(string(plain), `"hello":"world"`) {
		t.Fatalf("unexpected decompressed body: %q (err=%v)", string(plain), err)
	}

	// SSE stream endpoints must bypass gzip
	reqSSE := httptest.NewRequest(http.MethodGet, "/api/logs/stream", nil)
	reqSSE.Header.Set("Accept-Encoding", "gzip")
	recSSE := httptest.NewRecorder()
	h.ServeHTTP(recSSE, reqSSE)
	if recSSE.Header().Get("Content-Encoding") != "" {
		t.Fatalf("SSE endpoint must skip gzip, got %q", recSSE.Header().Get("Content-Encoding"))
	}
}

func TestPersistentHMACSessionAndRevocation(t *testing.T) {
	cfgDir := t.TempDir()
	u := WebUIUserConfig{Username: "admin", TokenVersion: 1}

	tok := createSession(cfgDir, u)
	if !strings.Contains(tok, ".") {
		t.Fatalf("expected signed token format, got %q", tok)
	}

	// Simulate process restart by clearing in-memory secret cache
	authMu.Lock()
	delete(sessionSecrets, cfgDir)
	authMu.Unlock()

	if sess, ok := verifySessionToken(cfgDir, tok, u); !ok || sess.Username != "admin" {
		t.Fatalf("token should remain valid across restart via .session_secret, got ok=%v sess=%+v", ok, sess)
	}

	// Password change bumps TokenVersion -> old tokens immediately invalidated
	uChanged := WebUIUserConfig{Username: "admin", TokenVersion: 2}
	if _, ok := verifySessionToken(cfgDir, tok, uChanged); ok {
		t.Fatal("old token must be rejected after TokenVersion increments")
	}

	// Explicit logout revokes current token
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: tok})
	deleteSessionFromRequest(req)
	if _, ok := verifySessionToken(cfgDir, tok, u); ok {
		t.Fatal("revoked token must be rejected")
	}

	// Expired token rejected
	expiredTok := signSessionToken(cfgDir, u.Username, u.TokenVersion, time.Now().Add(-time.Minute))
	if _, ok := verifySessionToken(cfgDir, expiredTok, u); ok {
		t.Fatal("expired token must be rejected")
	}
}

func buildSyntheticGeoSiteDat() []byte {
	makeAttr := func(k string) []byte {
		return encodeBytesField(1, []byte(k))
	}
	makeDomain := func(domType uint64, val string, attrs ...string) []byte {
		var d []byte
		d = append(d, encodeVarintField(1, domType)...)
		d = append(d, encodeBytesField(2, []byte(val))...)
		for _, a := range attrs {
			d = append(d, encodeBytesField(3, makeAttr(a))...)
		}
		return d
	}
	makeSite := func(code string, domains ...[]byte) []byte {
		var e []byte
		e = append(e, encodeBytesField(1, []byte(code))...)
		for _, d := range domains {
			e = append(e, encodeBytesField(2, d)...)
		}
		return encodeBytesField(1, e)
	}

	var dat []byte
	dat = append(dat, makeSite("apple",
		makeDomain(2, "icloud.com"),
		makeDomain(3, "exact.apple.test"),
		makeDomain(0, "applecdn"),
		makeDomain(1, `^cdn-[0-9]+\.apple\.net$`),
		makeDomain(2, "apple.cn", "cn"),
	)...)
	return dat
}

func TestMatchGeositeInBytes(t *testing.T) {
	dat := buildSyntheticGeoSiteDat()
	cases := []struct {
		site    string
		domain  string
		wantHit bool
	}{
		{"apple", "www.icloud.com", true},
		{"apple", "icloud.com", true},
		{"apple", "exact.apple.test", true},
		{"apple", "sub.exact.apple.test", false},
		{"apple", "img.applecdn.org", true},
		{"apple", "cdn-42.apple.net", true},
		{"apple@cn", "www.apple.cn", true},
		{"apple@cn", "www.icloud.com", false},
		{"apple", "www.google.com", false},
	}
	for _, tc := range cases {
		found, hit := matchGeositeInBytes(dat, tc.site, tc.domain)
		if !found || hit != tc.wantHit {
			t.Errorf("matchGeositeInBytes(%q, %q) = (found=%v, hit=%v), want (true, %v)", tc.site, tc.domain, found, hit, tc.wantHit)
		}
	}
}

func TestCustomConnectivityTargetsAndAutomationPersistence(t *testing.T) {
	dir := t.TempDir()
	fakeCfg := filepath.Join(dir, "config.dae")

	custom := []ConnectivityTarget{{ID: "custom_1234", Name: "Claude", Url: "https://claude.ai", Custom: true}}
	if err := saveCustomConnectivityTargets(fakeCfg, custom); err != nil {
		t.Fatalf("saveCustomConnectivityTargets failed: %v", err)
	}
	loaded := loadCustomConnectivityTargets(fakeCfg)
	if len(loaded) != 1 || loaded[0].Name != "Claude" || !loaded[0].Custom {
		t.Fatalf("unexpected loaded custom targets: %+v", loaded)
	}

	autoCfg := AutomationConfig{
		SubAutoRefresh:   true,
		SubIntervalHours: 6,
		RulesAutoUpdate:  true,
		RulesFrequency:   "daily",
		RulesTime:        "04:30",
	}
	if err := saveAutomationConfig(dir, autoCfg); err != nil {
		t.Fatalf("saveAutomationConfig failed: %v", err)
	}
	gotAuto := loadAutomationConfig(dir)
	if !gotAuto.SubAutoRefresh || gotAuto.SubIntervalHours != 6 || !gotAuto.RulesAutoUpdate || gotAuto.RulesTime != "04:30" {
		t.Fatalf("unexpected automation config round-trip: %+v", gotAuto)
	}
}
