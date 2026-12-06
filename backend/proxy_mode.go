package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type RoutingModeState struct {
	Mode               string   `json:"mode"` // "rule" | "global" | "direct"
	ProxyGroup         string   `json:"proxyGroup"`
	AvailableGroups    []string `json:"availableGroups"`
	HasSavedRuleBackup bool     `json:"hasSavedRuleBackup"`
}

type ruleModeSnapshot struct {
	SavedAt      string            `json:"savedAt"`
	RoutingRules []ConfigRouteRule `json:"routingRules"`
}

const (
	modeMarkerGlobalPrefix = "daex-mode:global:"
	modeMarkerDirect       = "daex-mode:direct"
)

func getRuleModeSnapshotPath(cfgDir string) string {
	return filepath.Join(cfgDir, "daex_rule_mode_snapshot.json")
}

func detectRoutingModeFromModel(model DaeConfigModel) (mode string, proxyGroup string) {
	mode = "rule"
	for _, r := range model.RoutingRules {
		if strings.HasPrefix(r.Comment, modeMarkerGlobalPrefix) {
			mode = "global"
			proxyGroup = strings.TrimSpace(strings.TrimPrefix(r.Comment, modeMarkerGlobalPrefix))
			break
		}
		if r.Comment == modeMarkerDirect {
			mode = "direct"
			break
		}
	}
	if proxyGroup == "" {
		// Infer preferred proxy group from fallback or first group
		for _, r := range model.RoutingRules {
			if r.Condition == "fallback" && r.Target != "" && r.Target != "direct" && r.Target != "must_direct" && r.Target != "block" {
				proxyGroup = r.Target
				break
			}
		}
		if proxyGroup == "" && len(model.Groups) > 0 {
			proxyGroup = model.Groups[0].Name
		}
	}
	return mode, proxyGroup
}

func buildModeState(cfgPath string) (RoutingModeState, DaeConfigModel, error) {
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return RoutingModeState{}, DaeConfigModel{}, err
	}
	model := parseDaeConfigToModel(string(b))
	mode, proxyGroup := detectRoutingModeFromModel(model)
	groups := make([]string, 0, len(model.Groups))
	for _, g := range model.Groups {
		if g.Name != "" {
			groups = append(groups, g.Name)
		}
	}
	_, snapErr := os.Stat(getRuleModeSnapshotPath(filepath.Dir(cfgPath)))
	return RoutingModeState{
		Mode:               mode,
		ProxyGroup:         proxyGroup,
		AvailableGroups:    groups,
		HasSavedRuleBackup: snapErr == nil,
	}, model, nil
}

func applyRoutingModeToModel(model DaeConfigModel, targetMode, proxyGroup string, savedRules []ConfigRouteRule) (DaeConfigModel, error) {
	switch targetMode {
	case "rule":
		if len(savedRules) > 0 {
			model.RoutingRules = savedRules
		} else {
			// Strip mode markers if snapshot doesn't exist
			cleaned := make([]ConfigRouteRule, 0, len(model.RoutingRules))
			for _, r := range model.RoutingRules {
				if strings.HasPrefix(r.Comment, modeMarkerGlobalPrefix) || r.Comment == modeMarkerDirect {
					r.Comment = ""
				}
				cleaned = append(cleaned, r)
			}
			model.RoutingRules = cleaned
		}
		return model, nil
	case "direct":
		model.RoutingRules = []ConfigRouteRule{
			{Condition: "pname(NetworkManager, systemd-resolved, dnsmasq, daex)", Target: "must_direct", Comment: modeMarkerDirect},
			{Condition: "dip(224.0.0.0/3, 'ff00::/8')", Target: "direct"},
			{Condition: "dip(geoip:private)", Target: "direct"},
			{Condition: "fallback", Target: "direct"},
		}
		return model, nil
	case "global":
		grp := strings.TrimSpace(proxyGroup)
		if grp == "" && len(model.Groups) > 0 {
			grp = model.Groups[0].Name
		}
		if grp == "" {
			return model, fmt.Errorf("no outbound proxy group configured for global mode")
		}
		model.RoutingRules = []ConfigRouteRule{
			{Condition: "pname(NetworkManager, systemd-resolved, dnsmasq, daex)", Target: "must_direct", Comment: modeMarkerGlobalPrefix + grp},
			{Condition: "dip(224.0.0.0/3, 'ff00::/8')", Target: "direct"},
			{Condition: "dip(geoip:private)", Target: "direct"},
			{Condition: "fallback", Target: grp},
		}
		return model, nil
	default:
		return model, fmt.Errorf("invalid routing mode %q (expected rule, global, or direct)", targetMode)
	}
}

func handleGetRoutingMode(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		state, _, err := buildModeState(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"state": state,
		})
	}
}

func handleSwitchRoutingMode(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode       string `json:"mode"`
			ProxyGroup string `json:"proxyGroup"`
			Group      string `json:"group"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		targetMode := strings.ToLower(strings.TrimSpace(req.Mode))
		if targetMode != "rule" && targetMode != "global" && targetMode != "direct" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "mode must be rule, global, or direct"})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		cfgDir := filepath.Dir(o.DaeConfig)
		snapPath := getRuleModeSnapshotPath(cfgDir)

		curState, model, err := buildModeState(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		// Save original rule-mode routing table before leaving rule mode
		if curState.Mode == "rule" && targetMode != "rule" {
			snap := ruleModeSnapshot{
				SavedAt:      time.Now().Format(time.RFC3339),
				RoutingRules: model.RoutingRules,
			}
			if b, err := json.MarshalIndent(snap, "", "  "); err == nil {
				_ = atomicWriteFile(snapPath, b, 0600)
			}
		}

		var savedRules []ConfigRouteRule
		if targetMode == "rule" {
			if b, err := os.ReadFile(snapPath); err == nil {
				var snap ruleModeSnapshot
				if json.Unmarshal(b, &snap) == nil && len(snap.RoutingRules) > 0 {
					savedRules = snap.RoutingRules
				}
			}
		}

		chosenGroup := strings.TrimSpace(req.ProxyGroup)
		if chosenGroup == "" {
			chosenGroup = strings.TrimSpace(req.Group)
		}
		if chosenGroup == "" {
			chosenGroup = curState.ProxyGroup
		}
		nextModel, err := applyRoutingModeToModel(model, targetMode, chosenGroup, savedRules)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}

		newContent := serializeModelToDae(nextModel)

		// Validate via dae binary if available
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

		reloaded := false
		reloadErr := ""
		if err := reloadOrRestartDae(ctx, o.DaeService); err == nil {
			reloaded = true
		} else {
			reloadErr = err.Error()
		}

		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "routing.mode", fmt.Sprintf("mode=%s group=%s", targetMode, chosenGroup), "ok")

		nextState, _, _ := buildModeState(o.DaeConfig)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"state":     nextState,
			"reloaded":  reloaded,
			"reloadErr": reloadErr,
		})
	}
}
