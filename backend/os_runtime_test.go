package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeServiceName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"dae", "dae"},
		{"dae.service", "dae"},
		{"daex-dev-api.service", "daex-dev-api"},
		{"  tailscaled  ", "tailscaled"},
		{"", "dae"},
		{"dae; rm -rf /", "daerm-rf"},
		{"!!!", "dae"},
	}
	for _, tc := range cases {
		if got := sanitizeServiceName(tc.in); got != tc.want {
			t.Errorf("sanitizeServiceName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseProcdUbusServiceList(t *testing.T) {
	runningJSON := `{
		"dae": {
			"instances": {
				"dae": {
					"running": true,
					"pid": 2481
				}
			}
		}
	}`
	running, pid := parseProcdUbusServiceList([]byte(runningJSON), "dae")
	if !running || pid != 2481 {
		t.Fatalf("expected running=true pid=2481, got running=%v pid=%d", running, pid)
	}

	stoppedJSON := `{
		"dae": {
			"instances": {
				"dae": {
					"running": false,
					"pid": 0
				}
			}
		}
	}`
	running, pid = parseProcdUbusServiceList([]byte(stoppedJSON), "dae")
	if running || pid != 0 {
		t.Fatalf("expected running=false pid=0, got running=%v pid=%d", running, pid)
	}

	if r, p := parseProcdUbusServiceList([]byte("not-json"), "dae"); r || p != 0 {
		t.Fatalf("expected invalid JSON to return false, 0; got %v, %d", r, p)
	}
}

func TestParseProcStatusVmRSS(t *testing.T) {
	sample := "Name:\tdaex\nState:\tS (sleeping)\nVmPeak:\t  124000 kB\nVmRSS:\t   14208 kB\nThreads:\t7\n"
	got := parseProcStatusVmRSS(sample)
	want := uint64(14208 * 1024)
	if got != want {
		t.Fatalf("parseProcStatusVmRSS() = %d, want %d", got, want)
	}
	if parseProcStatusVmRSS("Name:\tdaex\n") != 0 {
		t.Fatalf("expected 0 when VmRSS absent")
	}
}

func TestParseMemInfoMB(t *testing.T) {
	modern := "MemTotal:         262144 kB\nMemFree:           65536 kB\nMemAvailable:     131072 kB\n"
	tot, avail := parseMemInfoMB(modern)
	if tot != 256 || avail != 128 {
		t.Fatalf("modern meminfo: got total=%d avail=%d, want 256, 128", tot, avail)
	}

	legacy := "MemTotal:         524288 kB\nMemFree:          102400 kB\nBuffers:           10240 kB\nCached:            92160 kB\n"
	tot, avail = parseMemInfoMB(legacy)
	if tot != 512 || avail != 200 {
		t.Fatalf("legacy meminfo: got total=%d avail=%d, want 512, 200", tot, avail)
	}
}

func TestResolveLowMemDecision(t *testing.T) {
	// 256MB router in auto mode -> lowMem=true, 24MiB, GOGC=30
	active, norm, lim, gogc := resolveLowMemDecision("auto", 0, 256)
	if !active || norm != "auto" || lim != defaultLowMemLimitMB || gogc != 30 {
		t.Fatalf("256MB auto: got active=%v norm=%s lim=%d gogc=%d", active, norm, lim, gogc)
	}

	// 2048MB host in auto mode -> lowMem=false, 48MiB, GOGC=50
	active, norm, lim, gogc = resolveLowMemDecision("auto", 0, 2048)
	if active || norm != "auto" || lim != defaultStdMemLimitMB || gogc != 50 {
		t.Fatalf("2048MB auto: got active=%v norm=%s lim=%d gogc=%d", active, norm, lim, gogc)
	}

	// Explicit on with custom limit 32MiB
	active, norm, lim, gogc = resolveLowMemDecision("on", 32, 4096)
	if !active || norm != "on" || lim != 32 || gogc != 30 {
		t.Fatalf("explicit on: got active=%v norm=%s lim=%d gogc=%d", active, norm, lim, gogc)
	}

	// Explicit off on 256MB router
	active, norm, lim, gogc = resolveLowMemDecision("off", 0, 256)
	if active || norm != "off" || lim != defaultStdMemLimitMB || gogc != 50 {
		t.Fatalf("explicit off: got active=%v norm=%s lim=%d gogc=%d", active, norm, lim, gogc)
	}
}

func TestGeoDataProfilePersistenceAndHTTP(t *testing.T) {
	tmpDir := t.TempDir()
	prevLowMem := lowMemActiveFlag.Swap(false)
	defer lowMemActiveFlag.Store(prevLowMem)

	if got := loadGeoDataProfile(tmpDir); got != "full" {
		t.Fatalf("default profile when lowMem=false should be full, got %q", got)
	}

	if err := saveGeoDataProfile(tmpDir, "lite"); err != nil {
		t.Fatalf("saveGeoDataProfile(lite) failed: %v", err)
	}
	if got := loadGeoDataProfile(tmpDir); got != "lite" {
		t.Fatalf("expected persisted lite profile, got %q", got)
	}

	// HTTP handler round-trip
	opts := Options{DaeConfig: filepath.Join(tmpDir, "config.dae")}
	h := handleGeoDataProfile(opts)

	reqGet := httptest.NewRequest(http.MethodGet, "/api/update/geodata-profile", nil)
	recGet := httptest.NewRecorder()
	h.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", recGet.Code)
	}
	var resp struct {
		OK      bool   `json:"ok"`
		Profile string `json:"profile"`
	}
	if err := json.Unmarshal(recGet.Body.Bytes(), &resp); err != nil || !resp.OK || resp.Profile != "lite" {
		t.Fatalf("unexpected GET body: %s", recGet.Body.String())
	}

	// Invalid POST returns 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/update/geodata-profile", bytes.NewBufferString(`{"profile":"ultra"}`))
	recBad := httptest.NewRecorder()
	h.ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("invalid POST status = %d, want 400", recBad.Code)
	}

	// Valid POST switches back to full
	reqPost := httptest.NewRequest(http.MethodPost, "/api/update/geodata-profile", bytes.NewBufferString(`{"profile":"full"}`))
	recPost := httptest.NewRecorder()
	h.ServeHTTP(recPost, reqPost)
	if recPost.Code != http.StatusOK {
		t.Fatalf("POST full status = %d, want 200", recPost.Code)
	}
	if got := loadGeoDataProfile(tmpDir); got != "full" {
		t.Fatalf("expected full after POST, got %q", got)
	}
}

func TestGetGeoDataMirrors(t *testing.T) {
	liteMirrors, liteMin, liteNorm := getGeoDataMirrors("lite")
	if liteNorm != "lite" || liteMin != 50*1024 {
		t.Fatalf("unexpected lite metadata: norm=%s min=%d", liteNorm, liteMin)
	}
	if len(liteMirrors["geoip"]) == 0 || !strings.Contains(liteMirrors["geoip"][0], "geoip-only-cn-private.dat") {
		t.Fatalf("unexpected lite geoip mirror: %v", liteMirrors["geoip"])
	}
	if len(liteMirrors["geosite"]) == 0 || !strings.Contains(liteMirrors["geosite"][0], "dlc.dat") {
		t.Fatalf("unexpected lite geosite mirror: %v", liteMirrors["geosite"])
	}

	fullMirrors, fullMin, fullNorm := getGeoDataMirrors("full")
	if fullNorm != "full" || fullMin != 100*1024 {
		t.Fatalf("unexpected full metadata: norm=%s min=%d", fullNorm, fullMin)
	}
	if len(fullMirrors["geoip"]) == 0 || !strings.Contains(fullMirrors["geoip"][0], "v2ray-rules-dat") {
		t.Fatalf("unexpected full geoip mirror: %v", fullMirrors["geoip"])
	}
}
