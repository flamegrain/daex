package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// QuickTokenConfig powers minimal-privilege automation (iOS Shortcuts, Stream Deck, Alfred, webhooks).
type QuickTokenConfig struct {
	Enabled   bool   `json:"enabled"`
	Token     string `json:"token"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

var quickTokenMu sync.RWMutex

func getQuickTokenPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "quick_token.json")
}

func loadQuickTokenConfig(cfgDir string) QuickTokenConfig {
	quickTokenMu.RLock()
	defer quickTokenMu.RUnlock()
	var cfg QuickTokenConfig
	if b, err := os.ReadFile(getQuickTokenPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	return cfg
}

func saveQuickTokenConfig(cfgDir string, cfg QuickTokenConfig) error {
	quickTokenMu.Lock()
	defer quickTokenMu.Unlock()
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getQuickTokenPath(cfgDir), b, 0600)
}

func extractQuickToken(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if h := strings.TrimSpace(r.Header.Get("X-Daex-Token")); h != "" {
		return h
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

func verifyQuickToken(cfgDir string, r *http.Request) bool {
	cfg := loadQuickTokenConfig(cfgDir)
	candidate := extractQuickToken(r)
	if !cfg.Enabled || len(cfg.Token) < 16 || len(candidate) < 16 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cfg.Token), []byte(candidate)) == 1
}

func handleGetQuickToken(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := loadQuickTokenConfig(filepath.Dir(o.DaeConfig))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
		})
	}
}

func handleSaveQuickToken(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled bool `json:"enabled"`
			Rotate  bool `json:"rotate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadQuickTokenConfig(cfgDir)
		cfg.Enabled = req.Enabled
		if (cfg.Enabled && cfg.Token == "") || req.Rotate {
			cfg.Token = generateRandomHex(20)
		}
		cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
		if err := saveQuickTokenConfig(cfgDir, cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "quick.token", fmt.Sprintf("enabled=%v rotate=%v", cfg.Enabled, req.Rotate), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
		})
	}
}

func handleQuickStatus(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		if !verifyQuickToken(cfgDir, r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or disabled quick token"})
			return
		}
		state, _, _ := buildModeState(o.DaeConfig)
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		st := daeStatus(ctx, o)
		activeName := getActiveProfile(o.DaeConfig)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"version":       version,
			"active":        st["active"],
			"daeVersion":    st["version"],
			"mode":          state.Mode,
			"proxyGroup":    state.ProxyGroup,
			"groups":        state.AvailableGroups,
			"activeProfile": activeName,
			"time":          time.Now().Format("2006-01-02 15:04:05"),
		})
	}
}

func handleQuickModeSwitch(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		if !verifyQuickToken(cfgDir, r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or disabled quick token"})
			return
		}
		mode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mode")))
		group := strings.TrimSpace(r.URL.Query().Get("group"))
		if mode == "" && r.Body != nil {
			var req struct {
				Mode  string `json:"mode"`
				Group string `json:"group"`
			}
			if json.NewDecoder(r.Body).Decode(&req) == nil {
				mode = strings.ToLower(strings.TrimSpace(req.Mode))
				if group == "" {
					group = strings.TrimSpace(req.Group)
				}
			}
		}
		if mode != "rule" && mode != "global" && mode != "direct" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "mode must be rule, global, or direct"})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		snapPath := getRuleModeSnapshotPath(cfgDir)
		curState, model, err := buildModeState(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if curState.Mode == "rule" && mode != "rule" {
			snap := ruleModeSnapshot{SavedAt: time.Now().Format(time.RFC3339), RoutingRules: model.RoutingRules}
			if b, err := json.MarshalIndent(snap, "", "  "); err == nil {
				_ = atomicWriteFile(snapPath, b, 0600)
			}
		}
		var savedRules []ConfigRouteRule
		if mode == "rule" {
			if b, err := os.ReadFile(snapPath); err == nil {
				var snap ruleModeSnapshot
				if json.Unmarshal(b, &snap) == nil {
					savedRules = snap.RoutingRules
				}
			}
		}
		if group == "" {
			group = curState.ProxyGroup
		}
		nextModel, err := applyRoutingModeToModel(model, mode, group, savedRules)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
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
		recordAudit(cfgDir, "quick-token", clientIPKey(r.RemoteAddr), "quick.mode", fmt.Sprintf("mode=%s group=%s", mode, group), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"mode":     mode,
			"group":    group,
			"reloaded": reloaded,
		})
	}
}

func handleQuickSubRefresh(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		if !verifyQuickToken(cfgDir, r) {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid or disabled quick token"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		res := runSafeSubscriptionAutoRefresh(ctx, o, "quick-token")
		recordAudit(cfgDir, "quick-token", clientIPKey(r.RemoteAddr), "quick.sub_refresh", "triggered", "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}
}
