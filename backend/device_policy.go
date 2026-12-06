package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const devicePolicyCommentPrefix = "daex-dev:"

// DevicePolicyRecord persists managed per-device routing policies (including temporary overrides).
type DevicePolicyRecord struct {
	Key        string `json:"key"`                 // lowercase MAC (preferred) or IP
	KeyType    string `json:"keyType"`             // "mac" | "ip"
	Policy     string `json:"policy"`              // "must_direct" | "direct" | "block" | "<group>"
	PrevPolicy string `json:"prevPolicy,omitempty"` // previous policy before temp override
	ExpiresAt  int64  `json:"expiresAt,omitempty"` // unix seconds; 0 = permanent
	Alias      string `json:"alias,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

// DevicePolicyView merges live LAN device info, alias, and managed/manual routing policy.
type DevicePolicyView struct {
	Key          string `json:"key"`
	KeyType      string `json:"keyType"` // "mac" | "ip"
	IP           string `json:"ip"`
	MAC          string `json:"mac,omitempty"`
	Alias        string `json:"alias,omitempty"`
	Icon         string `json:"icon,omitempty"`
	Policy       string `json:"policy"` // "default" | "must_direct" | "direct" | "block" | "<group>"
	Managed      bool   `json:"managed"`
	ExpiresAt    int64  `json:"expiresAt,omitempty"`
	RemainingSec int64  `json:"remainingSec,omitempty"`
	Conns        int    `json:"conns"`
	LastSeen     string `json:"lastSeen,omitempty"`
	Online       bool   `json:"online"`
}

var devicePolicyMu sync.RWMutex

func getDevicePoliciesPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "device_policies.json")
}

func loadDevicePolicies(cfgDir string) map[string]DevicePolicyRecord {
	devicePolicyMu.RLock()
	defer devicePolicyMu.RUnlock()

	out := make(map[string]DevicePolicyRecord)
	b, err := os.ReadFile(getDevicePoliciesPath(cfgDir))
	if err != nil {
		return out
	}
	var list []DevicePolicyRecord
	if json.Unmarshal(b, &list) == nil {
		for _, r := range list {
			k := normalizeDeviceKey(r.Key)
			if k == "" || strings.TrimSpace(r.Policy) == "" {
				continue
			}
			r.Key = k
			if r.KeyType == "" {
				r.KeyType = inferDeviceKeyType(k)
			}
			out[k] = r
		}
	}
	return out
}

func saveDevicePolicies(cfgDir string, m map[string]DevicePolicyRecord) error {
	devicePolicyMu.Lock()
	defer devicePolicyMu.Unlock()

	list := make([]DevicePolicyRecord, 0, len(m))
	for _, v := range m {
		list = append(list, v)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Key < list[j].Key })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getDevicePoliciesPath(cfgDir), b, 0600)
}

func inferDeviceKeyType(key string) string {
	if _, err := net.ParseMAC(key); err == nil {
		return "mac"
	}
	if net.ParseIP(key) != nil {
		return "ip"
	}
	if strings.Contains(key, ":") && len(key) == 17 {
		return "mac"
	}
	return "ip"
}

func isValidDeviceKey(key string) (string, string, bool) {
	k := normalizeDeviceKey(key)
	if k == "" {
		return "", "", false
	}
	if mac, err := net.ParseMAC(k); err == nil {
		return strings.ToLower(mac.String()), "mac", true
	}
	if ip := net.ParseIP(k); ip != nil {
		return ip.String(), "ip", true
	}
	return "", "", false
}

func buildDevicePolicyCondition(key, keyType string) string {
	if keyType == "mac" {
		return fmt.Sprintf("mac('%s')", key)
	}
	return fmt.Sprintf("sip(%s)", key)
}

// applyDevicePoliciesToModel injects/replaces all managed `daex-dev:*` rules near the top of routing
// (right after system process / multicast / private-IP guard rules) so they override generic domain rules.
func applyDevicePoliciesToModel(model DaeConfigModel, policies map[string]DevicePolicyRecord) DaeConfigModel {
	now := time.Now().Unix()

	// Collect active managed records sorted deterministically
	active := make([]DevicePolicyRecord, 0, len(policies))
	for _, rec := range policies {
		if rec.ExpiresAt > 0 && rec.ExpiresAt <= now {
			continue
		}
		if rec.Policy == "" || rec.Policy == "default" {
			continue
		}
		active = append(active, rec)
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Key < active[j].Key })

	// Strip existing managed device rules and any exact-duplicate manual rules for managed keys
	managedConds := make(map[string]bool, len(active))
	for _, rec := range active {
		managedConds[strings.ToLower(buildDevicePolicyCondition(rec.Key, rec.KeyType))] = true
	}

	base := make([]ConfigRouteRule, 0, len(model.RoutingRules))
	for _, r := range model.RoutingRules {
		if strings.HasPrefix(strings.TrimSpace(r.Comment), devicePolicyCommentPrefix) {
			continue
		}
		if managedConds[strings.ToLower(strings.TrimSpace(r.Condition))] {
			continue
		}
		base = append(base, r)
	}

	if len(active) == 0 {
		model.RoutingRules = base
		return model
	}

	// Build managed rules
	managedRules := make([]ConfigRouteRule, 0, len(active))
	for _, rec := range active {
		comment := devicePolicyCommentPrefix + rec.Key
		if rec.Alias != "" {
			safeAlias := strings.ReplaceAll(rec.Alias, "\n", " ")
			comment += " " + safeAlias
		}
		if rec.ExpiresAt > 0 {
			comment += fmt.Sprintf(" (temp until %s)", time.Unix(rec.ExpiresAt, 0).Format("15:04"))
		}
		managedRules = append(managedRules, ConfigRouteRule{
			Condition: buildDevicePolicyCondition(rec.Key, rec.KeyType),
			Target:    rec.Policy,
			Comment:   comment,
		})
	}

	// Find safe insertion point right after guard rules (pname / multicast / geoip:private / loopback)
	insertIdx := 0
	for i, r := range base {
		c := strings.ToLower(strings.TrimSpace(r.Condition))
		if strings.HasPrefix(c, "pname(") ||
			strings.Contains(c, "224.0.0.0/3") ||
			strings.Contains(c, "geoip:private") ||
			strings.Contains(c, "127.0.0.0/8") {
			insertIdx = i + 1
			continue
		}
		break
	}

	merged := make([]ConfigRouteRule, 0, len(base)+len(managedRules))
	merged = append(merged, base[:insertIdx]...)
	merged = append(merged, managedRules...)
	merged = append(merged, base[insertIdx:]...)
	model.RoutingRules = merged
	return model
}

// syncDevicePoliciesToConfig writes updated managed device rules to active config.dae, validates & reloads.
func syncDevicePoliciesToConfig(ctx context.Context, o Options, policies map[string]DevicePolicyRecord) (bool, string, error) {
	b, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		return false, "", err
	}
	model := parseDaeConfigToModel(string(b))
	nextModel := applyDevicePoliciesToModel(model, policies)
	newContent := serializeModelToDae(nextModel)

	if _, statErr := os.Stat(o.DaeBin); statErr == nil {
		if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
			return false, "", fmt.Errorf("dae validate failed: %s", msg)
		}
	}
	if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
		return false, "", err
	}
	reloaded := false
	reloadErr := ""
	if err := reloadOrRestartDae(ctx, o.DaeService); err == nil {
		reloaded = true
	} else {
		reloadErr = err.Error()
	}
	return reloaded, reloadErr, nil
}

// startDevicePolicyExpiryWatcher reverts temporary per-device overrides when their TTL expires.
func startDevicePolicyExpiryWatcher(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				expireTemporaryDevicePolicies(ctx, o)
			}
		}
	}()
}

func expireTemporaryDevicePolicies(ctx context.Context, o Options) {
	cfgDir := filepath.Dir(o.DaeConfig)
	policies := loadDevicePolicies(cfgDir)
	now := time.Now().Unix()
	changed := false

	for k, rec := range policies {
		if rec.ExpiresAt > 0 && rec.ExpiresAt <= now {
			changed = true
			if rec.PrevPolicy != "" && rec.PrevPolicy != "default" {
				rec.Policy = rec.PrevPolicy
				rec.PrevPolicy = ""
				rec.ExpiresAt = 0
				rec.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
				policies[k] = rec
			} else {
				delete(policies, k)
			}
		}
	}
	if !changed {
		return
	}

	configWriteMu.Lock()
	defer configWriteMu.Unlock()
	if err := saveDevicePolicies(cfgDir, policies); err != nil {
		log.Printf("[device-policy] save expired state error: %v", err)
		return
	}
	subCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if _, _, err := syncDevicePoliciesToConfig(subCtx, o, policies); err != nil {
		log.Printf("[device-policy] sync expired policy error: %v", err)
	} else {
		recordAudit(cfgDir, "system", "127.0.0.1", "device.policy.expire", "Expired temporary device policy reverted", "ok")
	}
}

func handleGetDevicePolicies(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		aliases := loadLANDeviceAliases(cfgDir)
		managed := loadDevicePolicies(cfgDir)
		bindings, groups := extractPerDeviceBindings(o.DaeConfig)
		arpMap := readARPTable("/proc/net/arp")
		now := time.Now().Unix()

		// Gather live devices from recent audit connections + ARP table
		byKey := make(map[string]*DevicePolicyView)
		ipToKey := make(map[string]string)

		// 1. Seed from ARP neighbors (real LAN devices even if currently idle)
		for ip, entry := range arpMap {
			mk := normalizeDeviceKey(entry[0])
			key := mk
			keyType := "mac"
			if key == "" {
				key = normalizeDeviceKey(ip)
				keyType = "ip"
			}
			if key == "" {
				continue
			}
			byKey[key] = &DevicePolicyView{
				Key:     key,
				KeyType: keyType,
				IP:      ip,
				MAC:     mk,
				Policy:  "default",
				Online:  true,
			}
			ipToKey[ip] = key
		}

		// 2. Enrich with active connection stats from journal logs
		events := parseConnectionEventsFromLogs(o.DaeService, 800)
		for _, rec := range events {
			if rec.SrcIP == "" {
				continue
			}
			mac := normalizeDeviceKey(arpMap[rec.SrcIP][0])
			key := mac
			keyType := "mac"
			if key == "" {
				key = normalizeDeviceKey(rec.SrcIP)
				keyType = "ip"
			}
			dev, exists := byKey[key]
			if !exists {
				dev = &DevicePolicyView{
					Key:     key,
					KeyType: keyType,
					IP:      rec.SrcIP,
					MAC:     mac,
					Policy:  "default",
					Online:  true,
				}
				byKey[key] = dev
			}
			dev.Conns++
			if rec.Timestamp > dev.LastSeen {
				dev.LastSeen = rec.Timestamp
			}
		}

		// 3. Ensure saved managed policies & aliases are always visible even if device is offline
		for k, rec := range managed {
			if rec.ExpiresAt > 0 && rec.ExpiresAt <= now {
				continue
			}
			dev, exists := byKey[k]
			if !exists {
				dev = &DevicePolicyView{
					Key:     k,
					KeyType: rec.KeyType,
					Online:  false,
				}
				if rec.KeyType == "mac" {
					dev.MAC = k
				} else {
					dev.IP = k
				}
				byKey[k] = dev
			}
			dev.Policy = rec.Policy
			dev.Managed = true
			if rec.ExpiresAt > 0 {
				dev.ExpiresAt = rec.ExpiresAt
				dev.RemainingSec = rec.ExpiresAt - now
			}
			if dev.Alias == "" && rec.Alias != "" {
				dev.Alias = rec.Alias
			}
		}

		for k, al := range aliases {
			if dev, ok := byKey[k]; ok {
				dev.Alias = al.Alias
				dev.Icon = al.Icon
			} else if targetKey, ok := ipToKey[k]; ok {
				if dev, ok2 := byKey[targetKey]; ok2 && dev.Alias == "" {
					dev.Alias = al.Alias
					dev.Icon = al.Icon
				}
			}
		}

		// 4. Reflect any manual mac()/sip() rules not managed by daex-dev
		for _, dev := range byKey {
			if dev.Policy == "default" {
				if dev.MAC != "" {
					if t, ok := bindings[dev.MAC]; ok && t != "" {
						dev.Policy = t
					}
				}
				if dev.Policy == "default" && dev.IP != "" {
					if t, ok := bindings[normalizeDeviceKey(dev.IP)]; ok && t != "" {
						dev.Policy = t
					}
				}
			}
		}

		list := make([]DevicePolicyView, 0, len(byKey))
		for _, d := range byKey {
			list = append(list, *d)
		}
		sort.Slice(list, func(i, j int) bool {
			// Managed policies first, then by connections desc, then online, then key
			if (list[i].Policy != "default") != (list[j].Policy != "default") {
				return list[i].Policy != "default"
			}
			if list[i].Conns != list[j].Conns {
				return list[i].Conns > list[j].Conns
			}
			if list[i].Online != list[j].Online {
				return list[i].Online
			}
			return list[i].Key < list[j].Key
		})

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"devices": list,
			"groups":  groups,
		})
	}
}

func handleSaveDevicePolicy(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Key        string `json:"key"`
			Policy     string `json:"policy"` // "default" | "must_direct" | "direct" | "block" | "<group>"
			Alias      string `json:"alias"`
			TTLMinutes int    `json:"ttlMinutes"` // optional temporary override duration
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		normKey, keyType, ok := isValidDeviceKey(req.Key)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid MAC or IP address"})
			return
		}
		policy := strings.TrimSpace(req.Policy)
		if policy == "" {
			policy = "default"
		}
		if req.TTLMinutes < 0 || req.TTLMinutes > 1440 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ttlMinutes must be between 0 and 1440"})
			return
		}

		// Validate target policy against built-ins + defined groups
		if policy != "default" && policy != "direct" && policy != "must_direct" && policy != "block" && policy != "must_rules" {
			_, groups := extractPerDeviceBindings(o.DaeConfig)
			validGroup := false
			for _, g := range groups {
				if g == policy {
					validGroup = true
					break
				}
			}
			if !validGroup {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("unknown outbound group %q", policy)})
				return
			}
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		cfgDir := filepath.Dir(o.DaeConfig)
		policies := loadDevicePolicies(cfgDir)

		if policy == "default" {
			delete(policies, normKey)
		} else {
			prev := ""
			if existing, exists := policies[normKey]; exists && existing.ExpiresAt == 0 {
				prev = existing.Policy
			}
			rec := DevicePolicyRecord{
				Key:       normKey,
				KeyType:   keyType,
				Policy:    policy,
				Alias:     strings.TrimSpace(req.Alias),
				UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
			}
			if req.TTLMinutes > 0 {
				rec.ExpiresAt = time.Now().Add(time.Duration(req.TTLMinutes) * time.Minute).Unix()
				rec.PrevPolicy = prev
			}
			policies[normKey] = rec
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		reloaded, reloadErr, err := syncDevicePoliciesToConfig(ctx, o, policies)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := saveDevicePolicies(cfgDir, policies); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		actor, clientIP := auditActorFromRequest(r, cfgDir)
		detail := fmt.Sprintf("device=%s policy=%s", normKey, policy)
		if req.TTLMinutes > 0 {
			detail += fmt.Sprintf(" ttl=%dm", req.TTLMinutes)
		}
		recordAudit(cfgDir, actor, clientIP, "device.policy", detail, "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"key":       normKey,
			"policy":    policy,
			"reloaded":  reloaded,
			"reloadErr": reloadErr,
		})
	}
}
