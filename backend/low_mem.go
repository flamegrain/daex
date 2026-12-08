package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// lowMemAutoThresholdMB automatically engages low-memory mode on 256MB-class routers.
	lowMemAutoThresholdMB int64 = 384
	defaultLowMemLimitMB  int64 = 24
	defaultStdMemLimitMB  int64 = 48
)

var (
	lowMemActiveFlag atomic.Bool
	lowMemSettingVal atomic.Value // "auto" | "on" | "off"
	memLimitMBVal    atomic.Int64
)

func init() {
	lowMemSettingVal.Store("auto")
}

// isLowMemMode reports whether daeX is currently running in 256MB-friendly low-memory mode.
func isLowMemMode() bool {
	return lowMemActiveFlag.Load()
}

func getLowMemSetting() string {
	if v, ok := lowMemSettingVal.Load().(string); ok && v != "" {
		return v
	}
	return "auto"
}

func getConfiguredMemLimitMB() int64 {
	return memLimitMBVal.Load()
}

// resolveLowMemDecision determines low-memory mode & Go soft memory limit given setting, explicit limit, and host RAM.
func resolveLowMemDecision(setting string, explicitLimitMB int64, hostTotalMemMB int64) (active bool, normalizedSetting string, effectiveLimitMB int64, gcPercent int) {
	s := strings.ToLower(strings.TrimSpace(setting))
	switch s {
	case "1", "true", "on", "yes":
		normalizedSetting = "on"
		active = true
	case "0", "false", "off", "no":
		normalizedSetting = "off"
		active = false
	default:
		normalizedSetting = "auto"
		active = hostTotalMemMB > 0 && hostTotalMemMB <= lowMemAutoThresholdMB
	}

	if explicitLimitMB > 0 {
		effectiveLimitMB = explicitLimitMB
	} else if active {
		effectiveLimitMB = defaultLowMemLimitMB
	} else {
		effectiveLimitMB = defaultStdMemLimitMB
	}

	if active {
		gcPercent = 30
	} else {
		gcPercent = 50
	}
	return active, normalizedSetting, effectiveLimitMB, gcPercent
}

// initLowMemRuntime configures Go runtime memory soft limits, GC aggressiveness,
// and an optional periodic OS memory release loop for constrained 256MB/512MB routers.
func initLowMemRuntime(ctx context.Context, setting string, explicitLimitMB int64) {
	hostTotalMB, _ := readHostMemInfoMB()
	active, norm, limitMB, gcPct := resolveLowMemDecision(setting, explicitLimitMB, hostTotalMB)

	lowMemActiveFlag.Store(active)
	lowMemSettingVal.Store(norm)
	memLimitMBVal.Store(limitMB)

	// Respect external GOMEMLIMIT / GOGC if explicitly configured by systemd/procd;
	// otherwise enforce daeX's calibrated soft limits so Go heap never bloats to 80-128MB.
	if strings.TrimSpace(os.Getenv("GOMEMLIMIT")) == "" && limitMB > 0 {
		debug.SetMemoryLimit(limitMB * 1024 * 1024)
	}
	if strings.TrimSpace(os.Getenv("GOGC")) == "" {
		debug.SetGCPercent(gcPct)
	}

	log.Printf("[os-runtime] init=%s totalMem=%dMB lowMem=%v (mode=%s) memLimit=%dMiB gogc=%d",
		detectInitSystem(), hostTotalMB, active, norm, limitMB, gcPct)

	// Periodic idle memory return: gently returns unused heap spans to the kernel.
	interval := 5 * time.Minute
	if active {
		interval = 90 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if isLowMemMode() {
					clearGeositeMemoryIndex()
				}
				debug.FreeOSMemory()
			}
		}
	}()
}

// GeoDataProfilePrefs stores whether the user prefers full (~28MB) or lite (~1.5MB) GeoData.
type GeoDataProfilePrefs struct {
	Profile   string `json:"profile"` // "full" | "lite"
	UpdatedAt string `json:"updatedAt,omitempty"`
}

func getGeoDataProfilePath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "geodata_profile.json")
}

func loadGeoDataProfile(cfgDir string) string {
	if cfgDir != "" {
		if b, err := os.ReadFile(getGeoDataProfilePath(cfgDir)); err == nil {
			var p GeoDataProfilePrefs
			if json.Unmarshal(b, &p) == nil && (p.Profile == "full" || p.Profile == "lite") {
				return p.Profile
			}
		}
	}
	if isLowMemMode() {
		return "lite"
	}
	return "full"
}

func saveGeoDataProfile(cfgDir, profile string) error {
	norm := strings.ToLower(strings.TrimSpace(profile))
	if norm != "lite" {
		norm = "full"
	}
	p := GeoDataProfilePrefs{
		Profile:   norm,
		UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getGeoDataProfilePath(cfgDir), b, 0600)
}

func handleOSRuntimeInfo(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info := collectOSPlatformInfo()
		cfgDir := filepath.Dir(o.DaeConfig)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"platform":       info,
			"geodataProfile": loadGeoDataProfile(cfgDir),
		})
	}
}

func handleGeoDataProfile(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		if r.Method == http.MethodGet {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":         true,
				"profile":    loadGeoDataProfile(cfgDir),
				"lowMemMode": isLowMemMode(),
			})
			return
		}
		var req struct {
			Profile string `json:"profile"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		norm := strings.ToLower(strings.TrimSpace(req.Profile))
		if norm != "full" && norm != "lite" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "profile must be 'full' or 'lite'"})
			return
		}
		if err := saveGeoDataProfile(cfgDir, norm); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "update.geodata_profile", "profile="+norm, "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"profile": norm,
		})
	}
}
