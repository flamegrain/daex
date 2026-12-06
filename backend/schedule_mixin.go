package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ---------- 1. Scheduled Routing Policies ----------

type RoutingSchedule struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Days       []int  `json:"days"`                // 0=Sun..6=Sat; empty = every day
	Time       string `json:"time"`                // "HH:MM" 24-hour local time
	Action     string `json:"action"`              // "mode_rule" | "mode_global" | "mode_direct" | "device_policy"
	Target     string `json:"target,omitempty"`    // proxy group or policy (must_direct/block/default/<group>)
	DeviceKey  string `json:"deviceKey,omitempty"` // MAC or IP when action == "device_policy"
	LastRunAt  string `json:"lastRunAt,omitempty"`
	LastRunKey string `json:"-"` // YYYY-MM-DD HH:MM dedup key
}

var (
	scheduleMu     sync.RWMutex
	lastScheduleAt = make(map[string]string)
)

func getSchedulesPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "routing_schedules.json")
}

func loadRoutingSchedules(cfgDir string) []RoutingSchedule {
	scheduleMu.RLock()
	defer scheduleMu.RUnlock()
	var list []RoutingSchedule
	if b, err := os.ReadFile(getSchedulesPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	if list == nil {
		list = make([]RoutingSchedule, 0)
	}
	return list
}

func saveRoutingSchedules(cfgDir string, list []RoutingSchedule) error {
	scheduleMu.Lock()
	defer scheduleMu.Unlock()
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getSchedulesPath(cfgDir), b, 0600)
}

func scheduleMatchesTime(s RoutingSchedule, now time.Time) bool {
	if !s.Enabled {
		return false
	}
	if strings.TrimSpace(s.Time) != now.Format("15:04") {
		return false
	}
	if len(s.Days) == 0 {
		return true
	}
	wd := int(now.Weekday())
	for _, d := range s.Days {
		if d == wd {
			return true
		}
	}
	return false
}

func executeRoutingSchedule(ctx context.Context, o Options, s RoutingSchedule) error {
	cfgDir := filepath.Dir(o.DaeConfig)
	switch s.Action {
	case "mode_rule", "mode_global", "mode_direct":
		targetMode := strings.TrimPrefix(s.Action, "mode_")
		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		snapPath := getRuleModeSnapshotPath(cfgDir)
		curState, model, err := buildModeState(o.DaeConfig)
		if err != nil {
			return err
		}
		if curState.Mode == "rule" && targetMode != "rule" {
			snap := ruleModeSnapshot{SavedAt: time.Now().Format(time.RFC3339), RoutingRules: model.RoutingRules}
			if b, err := json.MarshalIndent(snap, "", "  "); err == nil {
				_ = atomicWriteFile(snapPath, b, 0600)
			}
		}
		var savedRules []ConfigRouteRule
		if targetMode == "rule" {
			if b, err := os.ReadFile(snapPath); err == nil {
				var snap ruleModeSnapshot
				if json.Unmarshal(b, &snap) == nil {
					savedRules = snap.RoutingRules
				}
			}
		}
		grp := strings.TrimSpace(s.Target)
		if grp == "" {
			grp = curState.ProxyGroup
		}
		nextModel, err := applyRoutingModeToModel(model, targetMode, grp, savedRules)
		if err != nil {
			return err
		}
		newContent := serializeModelToDae(nextModel)
		if _, statErr := os.Stat(o.DaeBin); statErr == nil {
			if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
				return fmt.Errorf("dae validate failed: %s", msg)
			}
		}
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			return err
		}
		_ = reloadOrRestartDae(ctx, o.DaeService)
		recordAudit(cfgDir, "scheduler", "127.0.0.1", "schedule.run", fmt.Sprintf("%s -> %s (%s)", s.Name, s.Action, grp), "ok")
		return nil

	case "device_policy":
		normKey, keyType, ok := isValidDeviceKey(s.DeviceKey)
		if !ok {
			return fmt.Errorf("invalid device key %q", s.DeviceKey)
		}
		policy := strings.TrimSpace(s.Target)
		if policy == "" {
			policy = "default"
		}
		configWriteMu.Lock()
		defer configWriteMu.Unlock()
		policies := loadDevicePolicies(cfgDir)
		if policy == "default" {
			delete(policies, normKey)
		} else {
			policies[normKey] = DevicePolicyRecord{
				Key:       normKey,
				KeyType:   keyType,
				Policy:    policy,
				Alias:     s.Name,
				UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
			}
		}
		if _, _, err := syncDevicePoliciesToConfig(ctx, o, policies); err != nil {
			return err
		}
		_ = saveDevicePolicies(cfgDir, policies)
		recordAudit(cfgDir, "scheduler", "127.0.0.1", "schedule.run", fmt.Sprintf("%s -> device %s=%s", s.Name, normKey, policy), "ok")
		return nil
	}
	return fmt.Errorf("unknown schedule action %q", s.Action)
}

func startRoutingScheduleWatcher(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				cfgDir := filepath.Dir(o.DaeConfig)
				list := loadRoutingSchedules(cfgDir)
				minuteKey := now.Format("2006-01-02 15:04")
				updated := false
				for i := range list {
					if !scheduleMatchesTime(list[i], now) {
						continue
					}
					scheduleMu.RLock()
					prevKey := lastScheduleAt[list[i].ID]
					scheduleMu.RUnlock()
					if prevKey == minuteKey {
						continue
					}
					scheduleMu.Lock()
					lastScheduleAt[list[i].ID] = minuteKey
					scheduleMu.Unlock()

					runCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
					if err := executeRoutingSchedule(runCtx, o, list[i]); err != nil {
						log.Printf("[schedule] %s failed: %v", list[i].Name, err)
					} else {
						list[i].LastRunAt = now.Format("2006-01-02 15:04:05")
						updated = true
					}
					cancel()
				}
				if updated {
					_ = saveRoutingSchedules(cfgDir, list)
				}
			}
		}
	}()
}

func handleGetRoutingSchedules(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list := loadRoutingSchedules(filepath.Dir(o.DaeConfig))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"schedules": list,
		})
	}
}

func handleSaveRoutingSchedule(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RoutingSchedule
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.Time = strings.TrimSpace(req.Time)
		if req.Name == "" || len(req.Time) != 5 || req.Time[2] != ':' {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name and HH:MM time are required"})
			return
		}
		if req.Action != "mode_rule" && req.Action != "mode_global" && req.Action != "mode_direct" && req.Action != "device_policy" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid action"})
			return
		}
		if req.Action == "device_policy" {
			if _, _, ok := isValidDeviceKey(req.DeviceKey); !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid MAC or IP is required for device_policy"})
				return
			}
		}
		if req.ID == "" {
			req.ID = "sch_" + generateRandomHex(6)
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		list := loadRoutingSchedules(cfgDir)
		replaced := false
		for i := range list {
			if list[i].ID == req.ID {
				req.LastRunAt = list[i].LastRunAt
				list[i] = req
				replaced = true
				break
			}
		}
		if !replaced {
			list = append(list, req)
		}
		if err := saveRoutingSchedules(cfgDir, list); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"schedules": list,
		})
	}
}

func handleDeleteRoutingSchedule(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		cfgDir := filepath.Dir(o.DaeConfig)
		list := loadRoutingSchedules(cfgDir)
		next := make([]RoutingSchedule, 0, len(list))
		for _, s := range list {
			if s.ID != id {
				next = append(next, s)
			}
		}
		if err := saveRoutingSchedules(cfgDir, next); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"schedules": next,
		})
	}
}

// ---------- 2. Cross-Profile Global Mixin / Override ----------

const globalMixinCommentPrefix = "daex-mixin"

type GlobalMixinConfig struct {
	Enabled             bool              `json:"enabled"`
	AutoApplyOnActivate bool              `json:"autoApplyOnActivate"`
	ExtraGlobals        map[string]string `json:"extraGlobals"`
	ExtraRoutingRules   []ConfigRouteRule `json:"extraRoutingRules"`
	UpdatedAt           string            `json:"updatedAt,omitempty"`
}

var mixinMu sync.RWMutex

func getGlobalMixinPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "global_mixin.json")
}

func loadGlobalMixin(cfgDir string) GlobalMixinConfig {
	mixinMu.RLock()
	defer mixinMu.RUnlock()
	cfg := GlobalMixinConfig{
		ExtraGlobals:      make(map[string]string),
		ExtraRoutingRules: make([]ConfigRouteRule, 0),
	}
	if b, err := os.ReadFile(getGlobalMixinPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.ExtraGlobals == nil {
		cfg.ExtraGlobals = make(map[string]string)
	}
	if cfg.ExtraRoutingRules == nil {
		cfg.ExtraRoutingRules = make([]ConfigRouteRule, 0)
	}
	return cfg
}

func saveGlobalMixin(cfgDir string, cfg GlobalMixinConfig) error {
	mixinMu.Lock()
	defer mixinMu.Unlock()
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getGlobalMixinPath(cfgDir), b, 0600)
}

func applyGlobalMixinToModel(model DaeConfigModel, mixin GlobalMixinConfig) DaeConfigModel {
	if !mixin.Enabled {
		return model
	}
	if model.Globals == nil {
		model.Globals = make(map[string]string)
	}
	for k, v := range mixin.ExtraGlobals {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			model.Globals[k] = v
		}
	}

	// Strip old mixin rules before re-injecting cleanly
	base := make([]ConfigRouteRule, 0, len(model.RoutingRules))
	for _, r := range model.RoutingRules {
		if strings.HasPrefix(strings.TrimSpace(r.Comment), globalMixinCommentPrefix) {
			continue
		}
		base = append(base, r)
	}

	injected := make([]ConfigRouteRule, 0, len(mixin.ExtraRoutingRules))
	for _, r := range mixin.ExtraRoutingRules {
		c := strings.TrimSpace(r.Condition)
		tgt := strings.TrimSpace(r.Target)
		if c == "" || tgt == "" || r.Disabled {
			continue
		}
		injected = append(injected, ConfigRouteRule{
			Condition: c,
			Target:    tgt,
			Comment:   globalMixinCommentPrefix,
		})
	}
	if len(injected) == 0 {
		model.RoutingRules = base
		return model
	}

	insertIdx := 0
	for i, r := range base {
		c := strings.ToLower(strings.TrimSpace(r.Condition))
		cm := strings.TrimSpace(r.Comment)
		if strings.HasPrefix(cm, devicePolicyCommentPrefix) ||
			strings.HasPrefix(c, "pname(") ||
			strings.Contains(c, "224.0.0.0/3") ||
			strings.Contains(c, "geoip:private") {
			insertIdx = i + 1
			continue
		}
		break
	}
	merged := make([]ConfigRouteRule, 0, len(base)+len(injected))
	merged = append(merged, base[:insertIdx]...)
	merged = append(merged, injected...)
	merged = append(merged, base[insertIdx:]...)
	model.RoutingRules = merged
	return model
}

func handleGetGlobalMixin(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := loadGlobalMixin(filepath.Dir(o.DaeConfig))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"mixin": cfg,
		})
	}
}

func handleSaveGlobalMixin(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req GlobalMixinConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		if err := saveGlobalMixin(cfgDir, req); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"mixin": loadGlobalMixin(cfgDir),
		})
	}
}

func handleApplyGlobalMixin(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		cfgDir := filepath.Dir(o.DaeConfig)
		mixin := loadGlobalMixin(cfgDir)
		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		nextModel := applyGlobalMixinToModel(model, mixin)
		newContent := serializeModelToDae(nextModel)

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if _, statErr := os.Stat(o.DaeBin); statErr == nil {
			if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "dae validate failed: " + msg})
				return
			}
		}
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		reloaded := reloadOrRestartDae(ctx, o.DaeService) == nil
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "config.mixin.apply", fmt.Sprintf("rules=%d globals=%d", len(mixin.ExtraRoutingRules), len(mixin.ExtraGlobals)), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"reloaded": reloaded,
		})
	}
}
