package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type LANDeviceAlias struct {
	Key       string `json:"key"` // normalized lowercase MAC or IP
	Alias     string `json:"alias"`
	Icon      string `json:"icon,omitempty"` // "laptop" | "phone" | "tv" | "server" | "gamepad" | "iot"
	UpdatedAt string `json:"updatedAt,omitempty"`
}

var lanAliasMu sync.RWMutex

func getLANAliasesPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "lan_device_aliases.json")
}

func normalizeDeviceKey(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func loadLANDeviceAliases(cfgDir string) map[string]LANDeviceAlias {
	lanAliasMu.RLock()
	defer lanAliasMu.RUnlock()

	out := make(map[string]LANDeviceAlias)
	b, err := os.ReadFile(getLANAliasesPath(cfgDir))
	if err != nil {
		return out
	}
	var list []LANDeviceAlias
	if json.Unmarshal(b, &list) == nil {
		for _, item := range list {
			k := normalizeDeviceKey(item.Key)
			if k != "" && strings.TrimSpace(item.Alias) != "" {
				item.Key = k
				out[k] = item
			}
		}
	}
	return out
}

func saveLANDeviceAliases(cfgDir string, m map[string]LANDeviceAlias) error {
	lanAliasMu.Lock()
	defer lanAliasMu.Unlock()

	list := make([]LANDeviceAlias, 0, len(m))
	for _, v := range m {
		list = append(list, v)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getLANAliasesPath(cfgDir), b, 0600)
}

// extractPerDeviceBindings scans active config routing rules for mac('...') -> target and sip(...) -> target bindings.
func extractPerDeviceBindings(cfgPath string) (bindings map[string]string, groups []string) {
	bindings = make(map[string]string)
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return bindings, groups
	}
	model := parseDaeConfigToModel(string(b))
	for _, g := range model.Groups {
		if g.Name != "" {
			groups = append(groups, g.Name)
		}
	}
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		c := strings.TrimSpace(r.Condition)
		lower := strings.ToLower(c)
		if strings.HasPrefix(lower, "mac(") && strings.HasSuffix(lower, ")") {
			inner := strings.Trim(strings.TrimSpace(c[4:len(c)-1]), "'\"")
			k := normalizeDeviceKey(inner)
			if k != "" {
				if _, exists := bindings[k]; !exists {
					bindings[k] = strings.TrimSpace(r.Target)
				}
			}
		} else if strings.HasPrefix(lower, "sip(") && strings.HasSuffix(lower, ")") {
			inner := strings.Trim(strings.TrimSpace(c[4:len(c)-1]), "'\"")
			k := normalizeDeviceKey(inner)
			if k != "" {
				if _, exists := bindings[k]; !exists {
					bindings[k] = strings.TrimSpace(r.Target)
				}
			}
		}
	}
	return bindings, groups
}

func enrichLANDevices(devices []LANDeviceItem, cfgPath string) ([]LANDeviceItem, []string) {
	cfgDir := filepath.Dir(cfgPath)
	aliases := loadLANDeviceAliases(cfgDir)
	bindings, groups := extractPerDeviceBindings(cfgPath)

	for i := range devices {
		macKey := normalizeDeviceKey(devices[i].MAC)
		ipKey := normalizeDeviceKey(devices[i].IP)
		if macKey != "" {
			if a, ok := aliases[macKey]; ok {
				devices[i].Alias = a.Alias
				devices[i].Icon = a.Icon
			}
			if act, ok := bindings[macKey]; ok {
				devices[i].BoundAction = act
				devices[i].BoundBy = "mac"
			}
		}
		if devices[i].Alias == "" && ipKey != "" {
			if a, ok := aliases[ipKey]; ok {
				devices[i].Alias = a.Alias
				devices[i].Icon = a.Icon
			}
		}
		if devices[i].BoundAction == "" && ipKey != "" {
			if act, ok := bindings[ipKey]; ok {
				devices[i].BoundAction = act
				devices[i].BoundBy = "sip"
			}
		}
	}
	return devices, groups
}

func handleGetLANDeviceAliases(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m := loadLANDeviceAliases(filepath.Dir(o.DaeConfig))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "aliases": m})
	}
}

func handleSaveLANDeviceAlias(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req LANDeviceAlias
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		k := normalizeDeviceKey(req.Key)
		if k == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "device key (MAC or IP) is required"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		m := loadLANDeviceAliases(cfgDir)
		alias := strings.TrimSpace(req.Alias)
		if alias == "" {
			delete(m, k)
		} else {
			if len([]rune(alias)) > 48 {
				alias = string([]rune(alias)[:48])
			}
			icon := strings.TrimSpace(req.Icon)
			if icon == "" {
				icon = "laptop"
			}
			m[k] = LANDeviceAlias{
				Key:       k,
				Alias:     alias,
				Icon:      icon,
				UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
			}
		}
		if err := saveLANDeviceAliases(cfgDir, m); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "device.alias", k+"="+alias, "ok")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "aliases": m})
	}
}
