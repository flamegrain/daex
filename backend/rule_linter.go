package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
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

// RuleLintIssue describes one static analysis finding in config.dae routing rules.
type RuleLintIssue struct {
	Severity   string `json:"severity"` // "error" | "warn" | "info"
	Code       string `json:"code"`     // "duplicate" | "shadowed" | "dangling_group" | "after_fallback" | "empty_target"
	Line       int    `json:"line"`     // 1-based rule index
	Rule       string `json:"rule"`
	Message    string `json:"message"`
	AutoFixable bool  `json:"autoFixable"`
}

type RuleLintReport struct {
	TotalRules   int             `json:"totalRules"`
	EnabledRules int             `json:"enabledRules"`
	Issues       []RuleLintIssue `json:"issues"`
	AutoFixCount int             `json:"autoFixCount"`
}

func lintRoutingRules(model DaeConfigModel) RuleLintReport {
	report := RuleLintReport{
		TotalRules: len(model.RoutingRules),
		Issues:     make([]RuleLintIssue, 0),
	}

	validTargets := map[string]bool{
		"direct":      true,
		"must_direct": true,
		"block":       true,
		"must_rules":  true,
		"proxy":       false, // only valid if defined in groups
	}
	for _, g := range model.Groups {
		if g.Name != "" {
			validTargets[g.Name] = true
		}
	}

	seenCond := make(map[string]int)       // normalized condition -> first line
	seenSuffix := make(map[string]int)     // domain suffix -> first line
	fallbackLine := 0

	for idx, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		report.EnabledRules++
		line := idx + 1
		cond := strings.TrimSpace(r.Condition)
		tgt := strings.TrimSpace(r.Target)
		ruleExpr := cond + " -> " + tgt
		if cond == "fallback" {
			ruleExpr = "fallback: " + tgt
		}

		if tgt == "" {
			report.Issues = append(report.Issues, RuleLintIssue{
				Severity: "error",
				Code:     "empty_target",
				Line:     line,
				Rule:     ruleExpr,
				Message:  "规则缺少出站目标 (target)",
			})
			continue
		}

		// 1. Dangling outbound group check
		if ok := validTargets[tgt]; !ok {
			report.Issues = append(report.Issues, RuleLintIssue{
				Severity: "error",
				Code:     "dangling_group",
				Line:     line,
				Rule:     ruleExpr,
				Message:  fmt.Sprintf("目标策略组 %q 未在 group 区块中定义", tgt),
			})
		}

		// 2. Rules placed after fallback are unreachable
		if fallbackLine > 0 {
			report.Issues = append(report.Issues, RuleLintIssue{
				Severity:    "warn",
				Code:        "after_fallback",
				Line:        line,
				Rule:        ruleExpr,
				Message:     fmt.Sprintf("此规则位于第 %d 行 fallback 之后，永远不会被命中", fallbackLine),
				AutoFixable: true,
			})
		}
		if cond == "fallback" {
			if fallbackLine > 0 {
				report.Issues = append(report.Issues, RuleLintIssue{
					Severity:    "warn",
					Code:        "duplicate",
					Line:        line,
					Rule:        ruleExpr,
					Message:     fmt.Sprintf("重复的 fallback 兜底规则（已在第 %d 行定义）", fallbackLine),
					AutoFixable: true,
				})
			} else {
				fallbackLine = line
			}
			continue
		}

		// 3. Exact duplicate condition
		normCond := strings.ToLower(strings.Join(strings.Fields(cond), " "))
		if firstLine, exists := seenCond[normCond]; exists {
			report.Issues = append(report.Issues, RuleLintIssue{
				Severity:    "warn",
				Code:        "duplicate",
				Line:        line,
				Rule:        ruleExpr,
				Message:     fmt.Sprintf("与第 %d 行条件完全重复，永远不会被命中", firstLine),
				AutoFixable: true,
			})
		} else {
			seenCond[normCond] = line
		}

		// 4. Shadowed domain check (e.g. full:sub.example.com or suffix:sub.example.com after suffix:example.com)
		lower := strings.ToLower(cond)
		if strings.HasPrefix(lower, "domain(") && strings.HasSuffix(lower, ")") && !strings.Contains(cond, ",") {
			inner := strings.Trim(strings.TrimSpace(cond[7:len(cond)-1]), "'\"")
			var kind, dom string
			switch {
			case strings.HasPrefix(inner, "suffix:"):
				kind = "suffix"
				dom = strings.ToLower(strings.TrimPrefix(inner, "suffix:"))
			case strings.HasPrefix(inner, "full:"):
				kind = "full"
				dom = strings.ToLower(strings.TrimPrefix(inner, "full:"))
			case !strings.Contains(inner, ":"):
				kind = "suffix"
				dom = strings.ToLower(inner)
			}
			if dom != "" {
				// Check if any parent suffix already appeared earlier
				parts := strings.Split(dom, ".")
				for i := 1; i < len(parts)-1; i++ {
					parent := strings.Join(parts[i:], ".")
					if parentLine, ok := seenSuffix[parent]; ok {
						report.Issues = append(report.Issues, RuleLintIssue{
							Severity:    "warn",
							Code:        "shadowed",
							Line:        line,
							Rule:        ruleExpr,
							Message:     fmt.Sprintf("被第 %d 行的更宽泛后缀规则 (%s) 遮蔽，永远无法命中", parentLine, parent),
							AutoFixable: true,
						})
						break
					}
				}
				if kind == "suffix" {
					if _, exists := seenSuffix[dom]; !exists {
						seenSuffix[dom] = line
					}
				}
			}
		}
	}

	for _, is := range report.Issues {
		if is.AutoFixable {
			report.AutoFixCount++
		}
	}
	return report
}

func autoFixRoutingRules(model DaeConfigModel) (DaeConfigModel, int) {
	report := lintRoutingRules(model)
	removeLines := make(map[int]bool)
	for _, is := range report.Issues {
		if is.AutoFixable {
			removeLines[is.Line] = true
		}
	}
	if len(removeLines) == 0 {
		return model, 0
	}
	cleaned := make([]ConfigRouteRule, 0, len(model.RoutingRules))
	removed := 0
	for idx, r := range model.RoutingRules {
		if !r.Disabled && removeLines[idx+1] {
			removed++
			continue
		}
		cleaned = append(cleaned, r)
	}
	model.RoutingRules = cleaned
	return model, removed
}

func handleLintRoutingRules(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		report := lintRoutingRules(model)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"report": report,
		})
	}
}

func handleLintFixRoutingRules(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		nextModel, removed := autoFixRoutingRules(model)
		if removed == 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"removed": 0,
				"report":  lintRoutingRules(model),
			})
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
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "routing.lint.fix", fmt.Sprintf("removed=%d", removed), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"removed":  removed,
			"reloaded": reloaded,
			"report":   lintRoutingRules(nextModel),
		})
	}
}

// ---------- Remote Rule Providers ----------

const ruleProviderCommentPrefix = "daex-rp:"

type RemoteRuleProvider struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Format      string `json:"format"` // "auto" | "domain" | "ip" | "clash"
	Target      string `json:"target"` // "block" | "direct" | "<group>"
	Enabled     bool   `json:"enabled"`
	MaxEntries  int    `json:"maxEntries,omitempty"` // default 500
	RuleCount   int    `json:"ruleCount"`
	LastSyncAt  string `json:"lastSyncAt,omitempty"`
	LastSyncErr string `json:"lastSyncErr,omitempty"`
	CachedRules []string `json:"-"` // persisted separately in cache file
}

var ruleProviderMu sync.RWMutex

func getRuleProvidersPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "rule_providers.json")
}

func getRuleProviderCachePath(cfgDir, id string) string {
	cacheDir := filepath.Join(cfgDir, "data", "rule_provider_cache")
	_ = os.MkdirAll(cacheDir, 0700)
	return filepath.Join(cacheDir, sanitizeFileSlug(id)+".json")
}

func sanitizeFileSlug(s string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			out.WriteRune(r)
		}
	}
	if out.Len() == 0 {
		return "provider"
	}
	return out.String()
}

func loadRuleProviders(cfgDir string) []RemoteRuleProvider {
	ruleProviderMu.RLock()
	defer ruleProviderMu.RUnlock()
	var list []RemoteRuleProvider
	if b, err := os.ReadFile(getRuleProvidersPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	if list == nil {
		list = make([]RemoteRuleProvider, 0)
	}
	return list
}

func saveRuleProviders(cfgDir string, list []RemoteRuleProvider) error {
	ruleProviderMu.Lock()
	defer ruleProviderMu.Unlock()
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getRuleProvidersPath(cfgDir), b, 0600)
}

// parseRemoteRuleList converts Clash classical/domain/ip-cidr/plain-text lists into dae conditions.
func parseRemoteRuleList(rawContent, format string, maxEntries int) (domains []string, cidrs []string) {
	if maxEntries <= 0 {
		maxEntries = 500
	}
	seenDom := make(map[string]bool)
	seenIP := make(map[string]bool)

	addDomain := func(d string) {
		d = strings.ToLower(strings.Trim(strings.TrimSpace(d), "'\"*."))
		if d == "" || len(d) > 253 || strings.ContainsAny(d, " \t/\\") || !strings.Contains(d, ".") {
			return
		}
		if len(domains) < maxEntries && !seenDom[d] {
			seenDom[d] = true
			domains = append(domains, d)
		}
	}
	addCIDR := func(c string) {
		c = strings.Trim(strings.TrimSpace(c), "'\"")
		if _, _, err := net.ParseCIDR(c); err != nil {
			if ip := net.ParseIP(c); ip != nil {
				if ip.To4() != nil {
					c += "/32"
				} else {
					c += "/128"
				}
			} else {
				return
			}
		}
		if len(cidrs) < maxEntries && !seenIP[c] {
			seenIP[c] = true
			cidrs = append(cidrs, c)
		}
	}

	scanner := bufio.NewScanner(strings.NewReader(rawContent))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "payload:") {
			continue
		}
		line = strings.TrimSpace(strings.TrimPrefix(line, "-"))
		line = strings.Trim(line, "'\"")
		if line == "" {
			continue
		}

		// Handle AdGuard / hosts style: ||example.com^ or 0.0.0.0 example.com
		if strings.HasPrefix(line, "||") && strings.Contains(line, "^") {
			dom := strings.TrimPrefix(line, "||")
			if idx := strings.Index(dom, "^"); idx != -1 {
				dom = dom[:idx]
			}
			addDomain(dom)
			continue
		}
		if strings.HasPrefix(line, "0.0.0.0 ") || strings.HasPrefix(line, "127.0.0.1 ") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				addDomain(fields[1])
			}
			continue
		}

		// Handle Clash / Surge classical CSV lines: DOMAIN-SUFFIX,example.com[,...]
		if strings.Contains(line, ",") {
			parts := strings.Split(line, ",")
			kind := strings.ToUpper(strings.TrimSpace(parts[0]))
			val := strings.TrimSpace(parts[1])
			switch kind {
			case "DOMAIN":
				addDomain(val)
			case "DOMAIN-SUFFIX", "HOST-SUFFIX":
				addDomain(val)
			case "IP-CIDR", "IP-CIDR6":
				addCIDR(val)
			}
			continue
		}

		// Plain domain or CIDR
		if format == "ip" || strings.Contains(line, "/") || net.ParseIP(line) != nil {
			addCIDR(line)
		} else {
			line = strings.TrimPrefix(line, "+.")
			line = strings.TrimPrefix(line, ".")
			addDomain(line)
		}
	}
	return domains, cidrs
}

func buildDaeRulesForProvider(p RemoteRuleProvider, domains, cidrs []string) []ConfigRouteRule {
	var out []ConfigRouteRule
	const chunkSize = 40
	comment := ruleProviderCommentPrefix + p.ID + " " + p.Name

	for i := 0; i < len(domains); i += chunkSize {
		end := i + chunkSize
		if end > len(domains) {
			end = len(domains)
		}
		quoted := make([]string, 0, end-i)
		for _, d := range domains[i:end] {
			quoted = append(quoted, "suffix:"+d)
		}
		out = append(out, ConfigRouteRule{
			Condition: "domain(" + strings.Join(quoted, ", ") + ")",
			Target:    p.Target,
			Comment:   comment,
		})
	}
	for i := 0; i < len(cidrs); i += chunkSize {
		end := i + chunkSize
		if end > len(cidrs) {
			end = len(cidrs)
		}
		out = append(out, ConfigRouteRule{
			Condition: "dip(" + strings.Join(cidrs[i:end], ", ") + ")",
			Target:    p.Target,
			Comment:   comment,
		})
	}
	return out
}

func applyRuleProvidersToModel(model DaeConfigModel, cfgDir string, providers []RemoteRuleProvider) DaeConfigModel {
	// Strip existing managed rule-provider rules
	base := make([]ConfigRouteRule, 0, len(model.RoutingRules))
	for _, r := range model.RoutingRules {
		if strings.HasPrefix(strings.TrimSpace(r.Comment), ruleProviderCommentPrefix) {
			continue
		}
		base = append(base, r)
	}

	var injected []ConfigRouteRule
	for _, p := range providers {
		if !p.Enabled {
			continue
		}
		b, err := os.ReadFile(getRuleProviderCachePath(cfgDir, p.ID))
		if err != nil {
			continue
		}
		var cached struct {
			Domains []string `json:"domains"`
			CIDRs   []string `json:"cidrs"`
		}
		if json.Unmarshal(b, &cached) == nil {
			injected = append(injected, buildDaeRulesForProvider(p, cached.Domains, cached.CIDRs)...)
		}
	}
	if len(injected) == 0 {
		model.RoutingRules = base
		return model
	}

	// Insert right after guard & device rules (before general geosite/fallback rules)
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

func syncAllRuleProviders(ctx context.Context, o Options) ([]RemoteRuleProvider, bool, error) {
	cfgDir := filepath.Dir(o.DaeConfig)
	providers := loadRuleProviders(cfgDir)
	client, ua := buildSubHTTPClient(cfgDir)

	for i := range providers {
		if !providers[i].Enabled {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, providers[i].URL, nil)
		if err != nil {
			providers[i].LastSyncErr = err.Error()
			continue
		}
		req.Header.Set("User-Agent", ua)
		resp, err := client.Do(req)
		if err != nil {
			providers[i].LastSyncErr = err.Error()
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != 200 {
			providers[i].LastSyncErr = fmt.Sprintf("HTTP %d", resp.StatusCode)
			continue
		}
		domains, cidrs := parseRemoteRuleList(string(body), providers[i].Format, providers[i].MaxEntries)
		sort.Strings(domains)
		sort.Strings(cidrs)
		cachePayload, _ := json.Marshal(map[string]any{"domains": domains, "cidrs": cidrs})
		_ = atomicWriteFile(getRuleProviderCachePath(cfgDir, providers[i].ID), cachePayload, 0600)
		providers[i].RuleCount = len(domains) + len(cidrs)
		providers[i].LastSyncAt = time.Now().Format("2006-01-02 15:04:05")
		providers[i].LastSyncErr = ""
	}

	if err := saveRuleProviders(cfgDir, providers); err != nil {
		return providers, false, err
	}

	configWriteMu.Lock()
	defer configWriteMu.Unlock()
	b, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		return providers, false, err
	}
	model := parseDaeConfigToModel(string(b))
	nextModel := applyRuleProvidersToModel(model, cfgDir, providers)
	newContent := serializeModelToDae(nextModel)

	if _, statErr := os.Stat(o.DaeBin); statErr == nil {
		if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
			return providers, false, fmt.Errorf("dae validate failed: %s", msg)
		}
	}
	if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
		return providers, false, err
	}
	reloaded := reloadOrRestartDae(ctx, o.DaeService) == nil
	return providers, reloaded, nil
}

func startRuleProviderScheduler(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(12 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				providers := loadRuleProviders(filepath.Dir(o.DaeConfig))
				hasEnabled := false
				for _, p := range providers {
					if p.Enabled {
						hasEnabled = true
						break
					}
				}
				if hasEnabled {
					subCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
					if _, _, err := syncAllRuleProviders(subCtx, o); err != nil {
						log.Printf("[rule-providers] scheduled sync failed: %v", err)
					}
					cancel()
				}
			}
		}
	}()
}

func handleGetRuleProviders(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list := loadRuleProviders(filepath.Dir(o.DaeConfig))
		presets := []map[string]string{
			{
				"name":   "Reject / 去广告精简列表 (Loyalsoldier)",
				"url":    "https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/reject.txt",
				"format": "clash",
				"target": "block",
			},
			{
				"name":   "OpenAI & AI Services (Sukka)",
				"url":    "https://ruleset.skk.moe/Clash/non_ip/ai.txt",
				"format": "clash",
				"target": "proxy",
			},
			{
				"name":   "国内直连增强列表 (Loyalsoldier Direct)",
				"url":    "https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/direct.txt",
				"format": "clash",
				"target": "direct",
			},
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"providers": list,
			"presets":   presets,
		})
	}
}

func handleSaveRuleProvider(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RemoteRuleProvider
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		req.URL = strings.TrimSpace(req.URL)
		req.Target = strings.TrimSpace(req.Target)
		if req.Name == "" || (!strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://")) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name and valid http(s) URL are required"})
			return
		}
		if req.Target == "" {
			req.Target = "block"
		}
		if req.Format == "" {
			req.Format = "auto"
		}
		if req.MaxEntries <= 0 || req.MaxEntries > 2000 {
			req.MaxEntries = 500
		}
		if req.ID == "" {
			req.ID = "rp_" + generateRandomHex(6)
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		list := loadRuleProviders(cfgDir)
		updated := false
		for i := range list {
			if list[i].ID == req.ID {
				req.RuleCount = list[i].RuleCount
				req.LastSyncAt = list[i].LastSyncAt
				req.LastSyncErr = list[i].LastSyncErr
				list[i] = req
				updated = true
				break
			}
		}
		if !updated {
			list = append(list, req)
		}
		if err := saveRuleProviders(cfgDir, list); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"provider":  req,
			"providers": list,
		})
	}
}

func handleDeleteRuleProvider(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		cfgDir := filepath.Dir(o.DaeConfig)
		list := loadRuleProviders(cfgDir)
		next := make([]RemoteRuleProvider, 0, len(list))
		for _, p := range list {
			if p.ID != id {
				next = append(next, p)
			}
		}
		_ = os.Remove(getRuleProviderCachePath(cfgDir, id))
		if err := saveRuleProviders(cfgDir, next); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		// Re-apply config so deleted provider's managed rules are removed immediately
		configWriteMu.Lock()
		defer configWriteMu.Unlock()
		if b, err := os.ReadFile(o.DaeConfig); err == nil {
			model := parseDaeConfigToModel(string(b))
			nextModel := applyRuleProvidersToModel(model, cfgDir, next)
			newContent := serializeModelToDae(nextModel)
			ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			if _, statErr := os.Stat(o.DaeBin); statErr != nil || func() bool { ok, _ := validateDaeConfig(ctx, o.DaeBin, newContent); return ok }() {
				_ = atomicWriteFile(o.DaeConfig, []byte(newContent), 0640)
				_ = reloadOrRestartDae(ctx, o.DaeService)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"providers": next,
		})
	}
}

func handleSyncRuleProviders(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		providers, reloaded, err := syncAllRuleProviders(ctx, o)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":     err.Error(),
				"providers": providers,
			})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "routing.providers.sync", fmt.Sprintf("count=%d reloaded=%v", len(providers), reloaded), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"providers": providers,
			"reloaded":  reloaded,
		})
	}
}
