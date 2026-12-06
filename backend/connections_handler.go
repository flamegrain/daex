package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

type ConnectionAuditItem struct {
	Timestamp   string `json:"timestamp"`
	SrcIP       string `json:"srcIp"`
	Destination string `json:"destination"`
	Domain      string `json:"domain"`
	Outbound    string `json:"outbound"`
	Dialer      string `json:"dialer"`
	Network     string `json:"network"`
	Status      string `json:"status"` // "ok", "warn", "error"
	Raw         string `json:"raw"`
}

var (
	reKVField              = regexp.MustCompile(`(\w+)=([^\s]+)`)
	reQName                = regexp.MustCompile(`Name:([a-zA-Z0-9._-]+)\.`)
	reValidQuickRuleDomain = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9._-]{0,251}[a-zA-Z0-9])?$`)
	reValidQuickRuleTarget = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
)

func validateQuickRuleInputWithType(domainOrIP, target, matchType string) (cond string, err error) {
	d := strings.TrimSpace(strings.TrimSuffix(domainOrIP, "."))
	t := strings.TrimSpace(target)
	if d == "" || t == "" {
		return "", fmt.Errorf("域名与目标出口不能为空")
	}
	if !reValidQuickRuleTarget.MatchString(t) {
		return "", fmt.Errorf("目标出口包含非法字符: %q", t)
	}
	if strings.EqualFold(strings.TrimSpace(matchType), "mac") {
		hw, mErr := net.ParseMAC(d)
		if mErr != nil {
			return "", fmt.Errorf("设备 MAC 地址格式非法: %q", d)
		}
		return fmt.Sprintf("mac('%s')", strings.ToLower(hw.String())), nil
	}
	if strings.EqualFold(strings.TrimSpace(matchType), "sip") {
		ip := net.ParseIP(d)
		if ip == nil {
			if _, ipNet, cErr := net.ParseCIDR(d); cErr == nil && ipNet != nil {
				return fmt.Sprintf("sip(%s)", ipNet.String()), nil
			}
			return "", fmt.Errorf("来源设备 IP 格式非法: %q", d)
		}
		return fmt.Sprintf("sip(%s)", ip.String()), nil
	}
	if ip := net.ParseIP(d); ip != nil {
		return fmt.Sprintf("dip(%s)", ip.String()), nil
	}
	if !reValidQuickRuleDomain.MatchString(d) {
		return "", fmt.Errorf("域名或 IP 格式非法: %q", d)
	}
	return fmt.Sprintf("domain(suffix: %s)", strings.ToLower(d)), nil
}

func validateQuickRuleInput(domainOrIP, target string) (cond string, err error) {
	return validateQuickRuleInputWithType(domainOrIP, target, "")
}

// resolveQuickRuleTarget maps generic "proxy" requests to the active config's actual fallback/first proxy group
// when no group is literally named "proxy".
func resolveQuickRuleTarget(model *DaeConfigModel, requestedTarget string) string {
	t := strings.TrimSpace(requestedTarget)
	if model == nil || t != "proxy" {
		return t
	}
	for _, g := range model.Groups {
		if strings.TrimSpace(g.Name) == "proxy" {
			return "proxy"
		}
	}
	for _, rule := range model.RoutingRules {
		if rule.Disabled {
			continue
		}
		if strings.TrimSpace(rule.Condition) == "fallback" {
			fb := strings.TrimSpace(rule.Target)
			if fb != "" && fb != "direct" && fb != "block" && fb != "reject" && fb != "must_direct" {
				return fb
			}
		}
	}
	if len(model.Groups) > 0 && strings.TrimSpace(model.Groups[0].Name) != "" {
		return strings.TrimSpace(model.Groups[0].Name)
	}
	return t
}

// parseLogEntryToConnection converts a single parsed journald LogEntry into a ConnectionAuditItem if relevant.
func parseLogEntryToConnection(e LogEntry) (ConnectionAuditItem, bool) {
	raw := e.Raw
	lower := strings.ToLower(raw)
	if !strings.Contains(lower, "outbound=") &&
		!strings.Contains(lower, "sniffed=") &&
		!strings.Contains(lower, "question=") &&
		!strings.Contains(lower, "to=") &&
		!strings.Contains(lower, "dialer=") {
		return ConnectionAuditItem{}, false
	}

	kv := make(map[string]string)
	for _, m := range reKVField.FindAllStringSubmatch(raw, -1) {
		if len(m) == 3 {
			kv[strings.ToLower(m[1])] = strings.Trim(m[2], `"'[]`)
		}
	}

	domain := kv["sniffed"]
	if domain == "" {
		if qm := reQName.FindStringSubmatch(raw); len(qm) == 2 {
			domain = qm[1]
		}
	}

	src := kv["src"]
	dst := kv["to"]
	if dst == "" {
		dst = kv["dst"]
	}
	if dst == "" {
		dst = kv["target"]
	}
	outbound := kv["outbound"]
	if outbound == "" {
		outbound = kv["group"]
	}
	dialer := kv["dialer"]
	network := kv["orig_network_type"]
	if network == "" {
		network = kv["network"]
	}

	if domain == "" && dst == "" && src == "" {
		return ConnectionAuditItem{}, false
	}

	status := "ok"
	if e.Level == "ERROR" || strings.Contains(lower, "failed") || strings.Contains(lower, "no alive dialer") || strings.Contains(lower, "servfail") {
		status = "error"
	} else if e.Level == "WARN" {
		status = "warn"
	}

	return ConnectionAuditItem{
		Timestamp:   e.Timestamp,
		SrcIP:       src,
		Destination: dst,
		Domain:      domain,
		Outbound:    outbound,
		Dialer:      dialer,
		Network:     network,
		Status:      status,
		Raw:         e.Message,
	}, true
}

// parseConnectionEventsFromLogs extracts real routing/DNS/dialer connection audit events from journalctl -u dae.
func parseConnectionEventsFromLogs(serviceName string, limit int) []ConnectionAuditItem {
	entries, _ := getDaeLogs(serviceName, limit)
	var items []ConnectionAuditItem

	for i := len(entries) - 1; i >= 0; i-- {
		if item, ok := parseLogEntryToConnection(entries[i]); ok {
			items = append(items, item)
			if len(items) >= 200 {
				break
			}
		}
	}
	return items
}

func handleGetConnectionsAudit(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		svc := o.DaeService
		if svc == "" {
			svc = "dae"
		}
		items := parseConnectionEventsFromLogs(svc, 800)

		q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
		if q != "" {
			var filtered []ConnectionAuditItem
			for _, it := range items {
				if strings.Contains(strings.ToLower(it.Domain), q) ||
					strings.Contains(strings.ToLower(it.SrcIP), q) ||
					strings.Contains(strings.ToLower(it.Destination), q) ||
					strings.Contains(strings.ToLower(it.Outbound), q) {
					filtered = append(filtered, it)
				}
			}
			items = filtered
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"total":       len(items),
			"connections": items,
			"updatedAt":   time.Now().Format("2006-01-02 15:04:05"),
		})
	}
}

// handleQuickAddRoutingRule inserts a domain/IP rule at the top of routing {} (right after LAN bypass) and reloads dae.
func handleQuickAddRoutingRule(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Domain    string `json:"domain"`
			Target    string `json:"target"`    // "direct", "proxy", "block", "__remove__", or group name
			MatchType string `json:"matchType"` // "" (auto domain/dip), "sip", or "mac"
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效请求参数"})
			return
		}
		isRemove := strings.EqualFold(strings.TrimSpace(req.Target), "__remove__")
		validateTarget := req.Target
		if isRemove {
			validateTarget = "direct"
		}
		cond, vErr := validateQuickRuleInputWithType(req.Domain, validateTarget, req.MatchType)
		if vErr != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": vErr.Error()})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取配置失败: " + err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		target := resolveQuickRuleTarget(&model, req.Target)

		// For per-device rules (mac/sip), remove or replace any existing rule matching the same condition
		isDeviceRule := strings.EqualFold(req.MatchType, "mac") || strings.EqualFold(req.MatchType, "sip")
		if isRemove {
			filtered := make([]ConfigRouteRule, 0, len(model.RoutingRules))
			for _, r := range model.RoutingRules {
				if strings.EqualFold(strings.TrimSpace(r.Condition), cond) {
					continue
				}
				filtered = append(filtered, r)
			}
			model.RoutingRules = filtered
		} else {
			// Avoid duplicate exact rule
			for _, r := range model.RoutingRules {
				if strings.EqualFold(strings.TrimSpace(r.Condition), cond) && strings.TrimSpace(r.Target) == target && !r.Disabled {
					writeJSON(w, http.StatusOK, map[string]any{
						"ok":      true,
						"message": fmt.Sprintf("规则 [%s -> %s] 已存在", cond, target),
					})
					return
				}
			}

			if isDeviceRule {
				// Replace previous binding for same MAC/IP cleanly instead of stacking conflicting rules
				deduped := make([]ConfigRouteRule, 0, len(model.RoutingRules))
				for _, r := range model.RoutingRules {
					if strings.EqualFold(strings.TrimSpace(r.Condition), cond) {
						continue
					}
					deduped = append(deduped, r)
				}
				model.RoutingRules = deduped
			}

			// Insert right after initial pname / geoip:private rules
			insertIdx := 0
			for i, rule := range model.RoutingRules {
				c := strings.ToLower(rule.Condition)
				if strings.HasPrefix(c, "pname(") || strings.Contains(c, "geoip:private") || strings.Contains(c, "224.0.0.0/3") {
					insertIdx = i + 1
				} else {
					break
				}
			}

			newRule := ConfigRouteRule{Condition: cond, Target: target}
			updated := make([]ConfigRouteRule, 0, len(model.RoutingRules)+1)
			updated = append(updated, model.RoutingRules[:insertIdx]...)
			updated = append(updated, newRule)
			updated = append(updated, model.RoutingRules[insertIdx:]...)
			model.RoutingRules = updated
		}

		newContent := serializeModelToDae(model)
		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, newContent)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "规则语法校验未通过", "details": msg})
			return
		}

		_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "quick-rule")
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "写入配置失败: " + err.Error()})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		reloadNote := "并重载生效"
		if rErr := reloadOrRestartDae(ctx, o.DaeService); rErr != nil {
			reloadNote = fmt.Sprintf("（配置已写入，但服务重载失败: %v）", rErr)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"rule":    fmt.Sprintf("%s -> %s", cond, target),
			"message": fmt.Sprintf("已添加分流规则 [%s -> %s]%s", cond, target, reloadNote),
		})
	}
}
