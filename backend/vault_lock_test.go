package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestVaultEncryptDecryptRoundTrip(t *testing.T) {
	secret := "849201"
	plain := []byte("subscription { my_sub: 'https://example.com/sub?token=secret123' }")

	enc, err := encryptVaultPayload(plain, secret)
	if err != nil {
		t.Fatalf("encryptVaultPayload failed: %v", err)
	}
	if strings.Contains(string(enc), "secret123") {
		t.Fatalf("ciphertext leaked plaintext!")
	}

	got, err := decryptVaultPayload(enc, secret)
	if err != nil {
		t.Fatalf("decryptVaultPayload failed: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("round-trip mismatch: got %q want %q", string(got), string(plain))
	}

	// Wrong PIN must be rejected
	if _, err := decryptVaultPayload(enc, "000000"); err == nil {
		t.Fatalf("expected error on wrong PIN, got nil")
	}
}

func TestVaultAntiLossLockAndUnlock(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.dae")
	origCfg := "global {\n  lan_interface: eth0\n}\nsubscription {\n  vip_airport: 'https://secret.example/sub'\n}\nrouting {\n  fallback: proxy\n}\n"
	if err := os.WriteFile(cfgPath, []byte(origCfg), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	intelPath := filepath.Join(getVaultDataDir(tmp), "guard_intel.json")
	origIntel := `{"abuseipdbKey":"super-secret-api-key"}`
	_ = os.WriteFile(intelPath, []byte(origIntel), 0600)

	opts := Options{DaeConfig: cfgPath, DaeService: "nonexistent-test-dae"}
	pin := "6294"

	if err := sealSensitiveVaultBundle(tmp, opts, pin); err != nil {
		t.Fatalf("sealSensitiveVaultBundle failed: %v", err)
	}
	if err := saveVaultState(tmp, VaultState{Enabled: true, LockOnBoot: true, Locked: false}); err != nil {
		t.Fatalf("saveVaultState failed: %v", err)
	}

	// Simulate cold-boot auto lock
	applyVaultColdStartGuard(context.Background(), opts)
	if st := loadVaultState(tmp); !st.Locked {
		t.Fatalf("expected vault to be locked after cold-start guard")
	}

	// Verify plaintext secrets were scrubbed from disk
	lockedCfg, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(lockedCfg), "secret.example") {
		t.Fatalf("locked config still contains subscription URL: %s", string(lockedCfg))
	}
	if _, err := os.Stat(intelPath); !os.IsNotExist(err) {
		t.Fatalf("expected guard_intel.json to be scrubbed while locked")
	}

	// Wrong PIN fails unlock
	if err := unlockVaultWithPIN(context.Background(), tmp, opts, "9999"); err == nil {
		t.Fatalf("expected unlock with wrong PIN to fail")
	}

	// Correct PIN restores exact original config & intel file
	if err := unlockVaultWithPIN(context.Background(), tmp, opts, pin); err != nil {
		t.Fatalf("unlockVaultWithPIN failed: %v", err)
	}
	if st := loadVaultState(tmp); st.Locked {
		t.Fatalf("expected vault unlocked")
	}
	restoredCfg, _ := os.ReadFile(cfgPath)
	if string(restoredCfg) != origCfg {
		t.Fatalf("restored config mismatch:\ngot:\n%s\nwant:\n%s", string(restoredCfg), origCfg)
	}
	restoredIntel, _ := os.ReadFile(intelPath)
	if string(restoredIntel) != origIntel {
		t.Fatalf("restored intel mismatch: got %q want %q", string(restoredIntel), origIntel)
	}
}

func TestCloudSyncWebDAVPushAndPull(t *testing.T) {
	// In-memory mock WebDAV server requiring Basic Auth
	var mu sync.Mutex
	store := make(map[string][]byte)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "alice" || p != "davpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			store[r.URL.Path] = b
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			b, exists := store[r.URL.Path]
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(b)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer srv.Close()

	// Box A: Push encrypted snapshot
	dirA := t.TempDir()
	cfgA := filepath.Join(dirA, "config.dae")
	origContent := "global {\n  lan_interface: br-lan\n}\nrouting {\n  fallback: proxy\n}\n"
	_ = os.WriteFile(cfgA, []byte(origContent), 0600)
	optsA := Options{DaeConfig: cfgA, BackupDir: filepath.Join(dirA, "backups"), DaeService: "nonexistent-test-dae"}

	cloudCfg := CloudSyncConfig{
		Enabled:     true,
		Provider:    "webdav",
		EndpointURL: srv.URL + "/dav",
		RemotePath:  "daex-box.enc",
		Username:    "alice",
		Password:    "davpass",
		Passphrase:  "my-e2e-passphrase-2026",
	}

	n, err := pushEncryptedCloudSnapshot(context.Background(), dirA, optsA, cloudCfg, "")
	if err != nil || n == 0 {
		t.Fatalf("pushEncryptedCloudSnapshot failed: n=%d err=%v", n, err)
	}
	// Verify WebDAV server only ever stored ciphertext
	if strings.Contains(string(store["/dav/daex-box.enc"]), "br-lan") {
		t.Fatalf("WebDAV received unencrypted snapshot!")
	}

	// Box B (brand-new hardware): Pull and decrypt with wrong passphrase -> must fail
	dirB := t.TempDir()
	cfgB := filepath.Join(dirB, "config.dae")
	_ = os.WriteFile(cfgB, []byte("# blank new box\n"), 0600)
	optsB := Options{DaeConfig: cfgB, BackupDir: filepath.Join(dirB, "backups"), DaeService: "nonexistent-test-dae"}

	if _, err := pullEncryptedCloudSnapshot(context.Background(), dirB, optsB, cloudCfg, "wrong-passphrase"); err == nil {
		t.Fatalf("expected pull with wrong passphrase to fail")
	}

	// Box B: Pull with correct passphrase -> restores Box A's exact config.dae!
	restored, err := pullEncryptedCloudSnapshot(context.Background(), dirB, optsB, cloudCfg, "")
	if err != nil || len(restored) == 0 {
		t.Fatalf("pullEncryptedCloudSnapshot failed: restored=%v err=%v", restored, err)
	}
	gotB, _ := os.ReadFile(cfgB)
	if string(gotB) != origContent {
		t.Fatalf("Box B config mismatch:\ngot:\n%s\nwant:\n%s", string(gotB), origContent)
	}
}
