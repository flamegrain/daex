package main

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCSRFProtectionMiddleware(t *testing.T) {
	okHandler := csrfProtectionMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	cases := []struct {
		name     string
		method   string
		path     string
		host     string
		origin   string
		sfs      string
		wantCode int
	}{
		{"GET allowed even cross-site", http.MethodGet, "/api/dashboard", "10.0.0.1:9091", "https://evil.example", "cross-site", http.StatusOK},
		{"POST without Origin/Sec-Fetch-Site (CLI) allowed", http.MethodPost, "/api/routing/mode", "10.0.0.1:9091", "", "", http.StatusOK},
		{"POST same-origin allowed", http.MethodPost, "/api/routing/mode", "10.0.0.1:9091", "http://10.0.0.1:9091", "same-origin", http.StatusOK},
		{"POST cross-site Sec-Fetch-Site blocked", http.MethodPost, "/api/routing/mode", "10.0.0.1:9091", "http://10.0.0.1:9091", "cross-site", http.StatusForbidden},
		{"POST cross-origin Origin blocked", http.MethodPost, "/api/routing/mode", "10.0.0.1:9091", "https://evil.example", "", http.StatusForbidden},
		{"POST null origin blocked", http.MethodDelete, "/api/backups/foo", "10.0.0.1:9091", "null", "", http.StatusForbidden},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			if tc.sfs != "" {
				req.Header.Set("Sec-Fetch-Site", tc.sfs)
			}
			rec := httptest.NewRecorder()
			okHandler.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("got HTTP %d, want %d (body=%s)", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}

func TestAppCacheConfigAndUserInvalidation(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.dae")
	cfg1 := "group {\n  g1 { policy: min }\n}\n"
	if err := os.WriteFile(cfgPath, []byte(cfg1), 0600); err != nil {
		t.Fatal(err)
	}

	cache := newAppCache()
	m1, _, err := cache.getParsedConfigCached(cfgPath)
	if err != nil || len(m1.Groups) != 1 || m1.Groups[0].Name != "g1" {
		t.Fatalf("unexpected initial parse: %+v err=%v", m1.Groups, err)
	}

	// Update config with distinct size + mtime -> cache must auto-invalidate
	cfg2 := "group {\n  g1 { policy: min }\n  g2 { policy: random }\n}\n"
	future := time.Now().Add(2 * time.Second)
	if err := os.WriteFile(cfgPath, []byte(cfg2), 0600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(cfgPath, future, future)

	m2, _, err := cache.getParsedConfigCached(cfgPath)
	if err != nil || len(m2.Groups) != 2 {
		t.Fatalf("expected cache invalidation to see 2 groups, got %+v err=%v", m2.Groups, err)
	}

	// Verify loadWebUIUser cache & saveWebUIUser invalidation
	u1 := loadWebUIUser(tmp)
	if u1.Username != "admin" || u1.LanOnly {
		t.Fatalf("unexpected default user: %+v", u1)
	}
	u1.LanOnly = true
	if err := saveWebUIUser(tmp, u1); err != nil {
		t.Fatalf("saveWebUIUser failed: %v", err)
	}
	u2 := loadWebUIUser(tmp)
	if !u2.LanOnly {
		t.Fatalf("expected cached user to reflect LanOnly=true immediately after save")
	}
}

func appendProtoBytes(dst []byte, fieldNum uint64, payload []byte) []byte {
	dst = binary.AppendUvarint(dst, (fieldNum<<3)|2)
	dst = binary.AppendUvarint(dst, uint64(len(payload)))
	return append(dst, payload...)
}

func appendProtoVarint(dst []byte, fieldNum uint64, val uint64) []byte {
	dst = binary.AppendUvarint(dst, (fieldNum<<3)|0)
	return binary.AppendUvarint(dst, val)
}

func TestGeositeIndexAndLocalCache(t *testing.T) {
	// Build a minimal valid geosite.dat with two site entries: CN and OPENAI
	var domCN []byte
	domCN = appendProtoVarint(domCN, 1, 2) // type=Domain (suffix)
	domCN = appendProtoBytes(domCN, 2, []byte("baidu.com"))
	var entryCN []byte
	entryCN = appendProtoBytes(entryCN, 1, []byte("CN"))
	entryCN = appendProtoBytes(entryCN, 2, domCN)

	var domAI []byte
	domAI = appendProtoVarint(domAI, 1, 2) // type=Domain
	domAI = appendProtoBytes(domAI, 2, []byte("openai.com"))
	var entryAI []byte
	entryAI = appendProtoBytes(entryAI, 1, []byte("OPENAI"))
	entryAI = appendProtoBytes(entryAI, 2, domAI)

	var dat []byte
	dat = appendProtoBytes(dat, 1, entryCN)
	dat = appendProtoBytes(dat, 1, entryAI)

	idx := buildGeositeIndex(dat)
	if len(idx) != 2 || idx["CN"] == nil || idx["OPENAI"] == nil {
		t.Fatalf("expected 2 indexed sites, got keys=%d", len(idx))
	}

	tmp := t.TempDir()
	datPath := filepath.Join(tmp, "geosite.dat")
	if err := os.WriteFile(datPath, dat, 0644); err != nil {
		t.Fatal(err)
	}

	origPaths := geositeSearchPaths
	geositeSearchPaths = []string{datPath}
	defer func() { geositeSearchPaths = origPaths }()

	avail, hit := matchGeositeLocal("cn", "www.baidu.com")
	if !avail || !hit {
		t.Fatalf("expected cn match for www.baidu.com, got avail=%v hit=%v", avail, hit)
	}
	// Second query on different site hits in-memory index without re-reading disk
	avail2, hit2 := matchGeositeLocal("openai", "api.openai.com")
	if !avail2 || !hit2 {
		t.Fatalf("expected openai match for api.openai.com, got avail=%v hit=%v", avail2, hit2)
	}
	avail3, hit3 := matchGeositeLocal("openai", "example.org")
	if !avail3 || hit3 {
		t.Fatalf("expected openai non-match for example.org, got avail=%v hit=%v", avail3, hit3)
	}
}

func TestProbeNodesBounded(t *testing.T) {
	nodes := make([]NodeItem, 24)
	for i := range nodes {
		nodes[i] = NodeItem{Key: "placeholder_" + string(rune('a'+i)), Address: "link", Port: "port"}
	}
	res := probeNodesBounded(nodes, 50*time.Millisecond)
	if len(res) != 24 {
		t.Fatalf("expected 24 results, got %d", len(res))
	}
	for k, v := range res {
		if v != -1 {
			t.Fatalf("expected placeholder %s to return -1, got %d", k, v)
		}
	}
}
