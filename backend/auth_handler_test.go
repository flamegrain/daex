package main

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPasswordHashingAndVerification(t *testing.T) {
	hash := hashPassword("s3cr3t-pass!")
	if !strings.HasPrefix(hash, "sha256$") {
		t.Fatalf("expected sha256$ prefix, got %q", hash)
	}

	u := WebUIUserConfig{Username: "admin", PasswordHash: hash}
	if !verifyPassword(u, "s3cr3t-pass!") {
		t.Fatal("expected valid password to verify")
	}
	if verifyPassword(u, "wrong-pass") {
		t.Fatal("expected wrong password to fail verification")
	}

	legacy := WebUIUserConfig{Username: "admin", Password: "legacy-plain"}
	if !verifyPassword(legacy, "legacy-plain") {
		t.Fatal("expected legacy plaintext password compatibility to verify")
	}
	if verifyPassword(legacy, "other") {
		t.Fatal("expected mismatched legacy password to fail")
	}
}

func TestLoginRateLimitAndPruning(t *testing.T) {
	ip := "198.51.100.42"
	clearLoginFailures(ip)
	defer clearLoginFailures(ip)

	for i := 1; i < loginMaxFailures; i++ {
		recordLoginFailure(ip)
		if blocked, _ := checkLoginRateLimit(ip); blocked {
			t.Fatalf("unexpected block after %d failures (threshold %d)", i, loginMaxFailures)
		}
	}

	recordLoginFailure(ip)
	blocked, retrySec := checkLoginRateLimit(ip)
	if !blocked || retrySec < 1 {
		t.Fatalf("expected block after %d failures, got blocked=%v retrySec=%d", loginMaxFailures, blocked, retrySec)
	}

	// Verify expired entries are pruned while active blocks remain
	staleIP := "198.51.100.99"
	loginRateMu.Lock()
	loginAttempts[staleIP] = &loginAttemptRecord{
		Failures:    3,
		WindowStart: time.Now().Add(-loginFailureWindow - time.Minute),
	}
	pruneExpiredLoginAttemptsLocked(time.Now())
	_, staleStillThere := loginAttempts[staleIP]
	_, activeStillThere := loginAttempts[ip]
	loginRateMu.Unlock()

	if staleStillThere {
		t.Fatal("expected expired login attempt record to be pruned")
	}
	if !activeStillThere {
		t.Fatal("expected active blocked IP record to be retained")
	}

	clearLoginFailures(ip)
	if blocked, _ := checkLoginRateLimit(ip); blocked {
		t.Fatal("expected block cleared after clearLoginFailures")
	}
}

func TestIsSecureRequest(t *testing.T) {
	plain := httptest.NewRequest(http.MethodPost, "http://example.local/api/auth/login", nil)
	if isSecureRequest(plain) {
		t.Fatal("plain HTTP request should not be considered secure")
	}

	proxied := httptest.NewRequest(http.MethodPost, "http://example.local/api/auth/login", nil)
	proxied.Header.Set("X-Forwarded-Proto", "https")
	if !isSecureRequest(proxied) {
		t.Fatal("X-Forwarded-Proto: https request should be considered secure")
	}

	directTLS := httptest.NewRequest(http.MethodPost, "https://example.local/api/auth/login", nil)
	directTLS.TLS = &tls.ConnectionState{}
	if !isSecureRequest(directTLS) {
		t.Fatal("direct TLS request should be considered secure")
	}
}
