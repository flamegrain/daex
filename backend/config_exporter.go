package main

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ExportTokenConfig controls the opt-in read-only subscription pull URL (/api/sub/export).
type ExportTokenConfig struct {
	Enabled   bool   `json:"enabled"`
	Token     string `json:"token"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

var exportTokenMu sync.RWMutex

func getExportTokenPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "export_token.json")
}

func loadExportTokenConfig(cfgDir string) ExportTokenConfig {
	exportTokenMu.RLock()
	defer exportTokenMu.RUnlock()
	var cfg ExportTokenConfig
	if b, err := os.ReadFile(getExportTokenPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	return cfg
}

func saveExportTokenConfig(cfgDir string, cfg ExportTokenConfig) error {
	exportTokenMu.Lock()
	defer exportTokenMu.Unlock()
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getExportTokenPath(cfgDir), b, 0600)
}

func verifyExportToken(cfgDir, candidate string) bool {
	cfg := loadExportTokenConfig(cfgDir)
	if !cfg.Enabled || len(cfg.Token) < 16 || len(candidate) < 16 {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(cfg.Token), []byte(candidate)) == 1
}

type ExportResult struct {
	Format     string   `json:"format"`
	Filename   string   `json:"filename"`
	Content    string   `json:"content"`
	NodesCount int      `json:"nodesCount"`
	Groups     int      `json:"groupsCount"`
	RulesCount int      `json:"rulesCount"`
	Warnings   []string `json:"warnings,omitempty"`
}

type parsedExportNode struct {
	Name       string
	Protocol   string
	Server     string
	Port       int
	UUID       string
	Password   string
	Method     string
	TLS        bool
	SNI        string
	Network    string
	Path       string
	Host       string
	Flow       string
	RealityPK  string
	RealitySID string
	SkipCert   bool
	RawURL     string
}

func parseNodeForExport(n NodeItem) (parsedExportNode, bool) {
	out := parsedExportNode{
		Name:     n.Name,
		Protocol: strings.ToLower(strings.TrimSpace(n.Protocol)),
		Server:   strings.TrimSpace(n.Address),
		RawURL:   strings.TrimSpace(n.URL),
	}
	if out.Name == "" {
		out.Name = n.Key
	}
	if p, err := strconv.Atoi(strings.TrimSpace(n.Port)); err == nil && p > 0 {
		out.Port = p
	}
	if out.Server == "" || out.Server == "-" || out.Port <= 0 {
		return out, false
	}

	raw := out.RawURL
	if strings.Contains(raw, "->") {
		// Chain nodes cannot be directly represented as single flat URI; export first hop with warning
		parts := strings.Split(raw, "->")
		raw = strings.Trim(strings.TrimSpace(parts[0]), "'\"")
	}

	switch out.Protocol {
	case "vmess":
		_, rest, ok := strings.Cut(raw, "://")
		if !ok {
			return out, false
		}
		if idx := strings.Index(rest, "#"); idx != -1 {
			rest = rest[:idx]
		}
		dec, err := base64DecodeString(rest)
		if err != nil {
			return out, false
		}
		var vm map[string]any
		if json.Unmarshal(dec, &vm) != nil {
			return out, false
		}
		if s, ok := vm["id"].(string); ok {
			out.UUID = s
		}
		if s, ok := vm["net"].(string); ok && s != "" {
			out.Network = s
		}
		if s, ok := vm["path"].(string); ok {
			out.Path = s
		}
		if s, ok := vm["host"].(string); ok {
			out.Host = s
		}
		if s, ok := vm["sni"].(string); ok && s != "" {
			out.SNI = s
		}
		if s, ok := vm["tls"].(string); ok && strings.EqualFold(s, "tls") {
			out.TLS = true
		}
		return out, out.UUID != ""

	case "ss":
		_, rest, ok := strings.Cut(raw, "://")
		if !ok {
			return out, false
		}
		if idx := strings.Index(rest, "#"); idx != -1 {
			rest = rest[:idx]
		}
		if idx := strings.Index(rest, "?"); idx != -1 {
			rest = rest[:idx]
		}
		if userinfo, _, hasAt := strings.Cut(rest, "@"); hasAt {
			if decoded, err := base64DecodeString(userinfo); err == nil && strings.Contains(string(decoded), ":") {
				userinfo = string(decoded)
			} else if unesc, err := url.QueryUnescape(userinfo); err == nil {
				userinfo = unesc
			}
			m, p, ok2 := strings.Cut(userinfo, ":")
			if ok2 {
				out.Method = m
				out.Password = p
			}
		} else if decoded, err := base64DecodeString(rest); err == nil {
			if cred, _, ok2 := strings.Cut(string(decoded), "@"); ok2 {
				m, p, ok3 := strings.Cut(cred, ":")
				if ok3 {
					out.Method = m
					out.Password = p
				}
			}
		}
		return out, out.Method != "" && out.Password != ""

	case "vless", "trojan", "hysteria2", "hy2", "tuic", "socks5", "http", "https":
		u, err := url.Parse(raw)
		if err != nil {
			return out, false
		}
		if u.User != nil {
			user := u.User.Username()
			pass, hasPass := u.User.Password()
			if out.Protocol == "vless" || out.Protocol == "tuic" {
				out.UUID = user
				out.Password = pass
			} else if out.Protocol == "trojan" || out.Protocol == "hysteria2" || out.Protocol == "hy2" {
				out.Password = user
				if hasPass && pass != "" {
					out.Password = user + ":" + pass
				}
			} else {
				out.UUID = user
				out.Password = pass
			}
		}
		q := u.Query()
		sec := strings.ToLower(q.Get("security"))
		out.TLS = sec == "tls" || sec == "reality" || out.Protocol == "trojan" || out.Protocol == "hysteria2" || out.Protocol == "hy2" || out.Protocol == "tuic" || out.Protocol == "https"
		out.SNI = firstNonEmpty(q.Get("sni"), q.Get("peer"), q.Get("servername"))
		out.Network = firstNonEmpty(q.Get("type"), q.Get("net"), "tcp")
		out.Path = q.Get("path")
		out.Host = q.Get("host")
		out.Flow = q.Get("flow")
		out.RealityPK = q.Get("pbk")
		out.RealitySID = q.Get("sid")
		out.SkipCert = q.Get("allowInsecure") == "1" || q.Get("insecure") == "1" || strings.EqualFold(q.Get("skip-cert-verify"), "true")
		return out, true
	}
	return out, false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func yamlQuote(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	return "\"" + s + "\""
}

func mapDaeTargetToExternal(target string) string {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "direct", "must_direct":
		return "DIRECT"
	case "block":
		return "REJECT"
	default:
		return strings.TrimSpace(target)
	}
}

// exportDaeConfig converts a dae config into Clash YAML, sing-box JSON, or standard Base64 URI list.
func exportDaeConfig(ctx context.Context, cfgContent, cfgPath, format string, includeSubNodes bool) (ExportResult, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "clash"
	}

	model := parseDaeConfigToModel(cfgContent)
	rawNodes := parseNodesFromConfig(cfgContent)
	if includeSubNodes {
		for _, sub := range model.Subscriptions {
			subNodes, err := fetchSubscriptionNodes(ctx, sub.Tag, sub.URL, cfgPath)
			if err == nil {
				rawNodes = append(rawNodes, subNodes...)
			}
		}
	}

	var warnings []string
	parsedNodes := make([]parsedExportNode, 0, len(rawNodes))
	seenNames := make(map[string]int)
	for _, n := range rawNodes {
		if n.IsChain {
			warnings = append(warnings, fmt.Sprintf("链式节点 %s 仅导出首跳地址", n.Name))
		}
		pn, ok := parseNodeForExport(n)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("节点 %s (%s) 缺少导出所需的完整参数，已跳过", n.Name, n.Protocol))
			continue
		}
		seenNames[pn.Name]++
		if seenNames[pn.Name] > 1 {
			pn.Name = fmt.Sprintf("%s #%d", pn.Name, seenNames[pn.Name])
		}
		parsedNodes = append(parsedNodes, pn)
	}

	switch format {
	case "base64", "uri":
		lines := make([]string, 0, len(parsedNodes))
		for _, pn := range parsedNodes {
			if pn.RawURL != "" && !strings.Contains(pn.RawURL, "->") {
				lines = append(lines, pn.RawURL)
			}
		}
		content := strings.Join(lines, "\n")
		filename := "daex-nodes.txt"
		if format == "base64" {
			content = base64.StdEncoding.EncodeToString([]byte(content))
			filename = "daex-subscription.txt"
		}
		return ExportResult{
			Format:     format,
			Filename:   filename,
			Content:    content,
			NodesCount: len(lines),
			Groups:     0,
			RulesCount: 0,
			Warnings:   warnings,
		}, nil

	case "clash", "mihomo":
		return buildClashExport(model, parsedNodes, warnings), nil

	case "singbox", "sing-box":
		return buildSingBoxExport(model, parsedNodes, warnings), nil

	default:
		return ExportResult{}, fmt.Errorf("unsupported export format %q (expected clash, singbox, base64, uri)", format)
	}
}

func buildClashExport(model DaeConfigModel, nodes []parsedExportNode, warnings []string) ExportResult {
	var sb strings.Builder
	sb.WriteString("# Generated by daeX Reverse Exporter\n")
	sb.WriteString("mixed-port: 7890\nallow-lan: true\nmode: rule\nlog-level: info\n\n")
	sb.WriteString("dns:\n  enable: true\n  enhanced-mode: fake-ip\n  nameserver:\n    - 223.5.5.5\n    - 119.29.29.29\n  fallback:\n    - https://1.1.1.1/dns-query\n    - https://8.8.8.8/dns-query\n\n")

	sb.WriteString("proxies:\n")
	proxyNames := make([]string, 0, len(nodes))
	for _, n := range nodes {
		switch n.Protocol {
		case "ss":
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: ss\n    server: %s\n    port: %d\n    cipher: %s\n    password: %s\n",
				yamlQuote(n.Name), yamlQuote(n.Server), n.Port, yamlQuote(n.Method), yamlQuote(n.Password)))
		case "vmess":
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: vmess\n    server: %s\n    port: %d\n    uuid: %s\n    alterId: 0\n    cipher: auto\n    tls: %v\n",
				yamlQuote(n.Name), yamlQuote(n.Server), n.Port, yamlQuote(n.UUID), n.TLS))
			if n.SNI != "" {
				sb.WriteString(fmt.Sprintf("    servername: %s\n", yamlQuote(n.SNI)))
			}
			if n.Network != "" && n.Network != "tcp" {
				sb.WriteString(fmt.Sprintf("    network: %s\n", n.Network))
				if n.Network == "ws" {
					sb.WriteString("    ws-opts:\n")
					if n.Path != "" {
						sb.WriteString(fmt.Sprintf("      path: %s\n", yamlQuote(n.Path)))
					}
					if n.Host != "" {
						sb.WriteString(fmt.Sprintf("      headers:\n        Host: %s\n", yamlQuote(n.Host)))
					}
				}
			}
		case "vless":
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: vless\n    server: %s\n    port: %d\n    uuid: %s\n    tls: %v\n    udp: true\n",
				yamlQuote(n.Name), yamlQuote(n.Server), n.Port, yamlQuote(n.UUID), n.TLS))
			if n.Flow != "" {
				sb.WriteString(fmt.Sprintf("    flow: %s\n", yamlQuote(n.Flow)))
			}
			if n.SNI != "" {
				sb.WriteString(fmt.Sprintf("    servername: %s\n", yamlQuote(n.SNI)))
			}
			if n.RealityPK != "" {
				sb.WriteString(fmt.Sprintf("    reality-opts:\n      public-key: %s\n", yamlQuote(n.RealityPK)))
				if n.RealitySID != "" {
					sb.WriteString(fmt.Sprintf("      short-id: %s\n", yamlQuote(n.RealitySID)))
				}
			}
			if n.Network != "" && n.Network != "tcp" {
				sb.WriteString(fmt.Sprintf("    network: %s\n", n.Network))
			}
		case "trojan":
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: trojan\n    server: %s\n    port: %d\n    password: %s\n    udp: true\n",
				yamlQuote(n.Name), yamlQuote(n.Server), n.Port, yamlQuote(n.Password)))
			if n.SNI != "" {
				sb.WriteString(fmt.Sprintf("    sni: %s\n", yamlQuote(n.SNI)))
			}
			if n.SkipCert {
				sb.WriteString("    skip-cert-verify: true\n")
			}
		case "hysteria2", "hy2":
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: hysteria2\n    server: %s\n    port: %d\n    password: %s\n",
				yamlQuote(n.Name), yamlQuote(n.Server), n.Port, yamlQuote(n.Password)))
			if n.SNI != "" {
				sb.WriteString(fmt.Sprintf("    sni: %s\n", yamlQuote(n.SNI)))
			}
			if n.SkipCert {
				sb.WriteString("    skip-cert-verify: true\n")
			}
		case "tuic":
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: tuic\n    server: %s\n    port: %d\n    uuid: %s\n    password: %s\n",
				yamlQuote(n.Name), yamlQuote(n.Server), n.Port, yamlQuote(n.UUID), yamlQuote(n.Password)))
			if n.SNI != "" {
				sb.WriteString(fmt.Sprintf("    sni: %s\n", yamlQuote(n.SNI)))
			}
		case "socks5", "http", "https":
			t := n.Protocol
			if t == "https" {
				t = "http"
			}
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: %s\n    server: %s\n    port: %d\n",
				yamlQuote(n.Name), t, yamlQuote(n.Server), n.Port))
			if n.UUID != "" {
				sb.WriteString(fmt.Sprintf("    username: %s\n", yamlQuote(n.UUID)))
			}
			if n.Password != "" {
				sb.WriteString(fmt.Sprintf("    password: %s\n", yamlQuote(n.Password)))
			}
		default:
			warnings = append(warnings, fmt.Sprintf("Clash 不支持协议 %s (%s)，已跳过", n.Protocol, n.Name))
			continue
		}
		proxyNames = append(proxyNames, n.Name)
	}

	sb.WriteString("\nproxy-groups:\n")
	groupsCount := 0
	if len(model.Groups) == 0 {
		sb.WriteString("  - name: proxy\n    type: select\n    proxies:\n")
		for _, pn := range proxyNames {
			sb.WriteString("      - " + yamlQuote(pn) + "\n")
		}
		if len(proxyNames) == 0 {
			sb.WriteString("      - DIRECT\n")
		}
		groupsCount = 1
	} else {
		for _, g := range model.Groups {
			gType := "select"
			if strings.Contains(g.Policy, "min") {
				gType = "url-test"
			}
			sb.WriteString(fmt.Sprintf("  - name: %s\n    type: %s\n", yamlQuote(g.Name), gType))
			if gType == "url-test" {
				sb.WriteString("    url: http://www.gstatic.com/generate_204\n    interval: 300\n")
			}
			sb.WriteString("    proxies:\n")
			for _, pn := range proxyNames {
				sb.WriteString("      - " + yamlQuote(pn) + "\n")
			}
			if len(proxyNames) == 0 {
				sb.WriteString("      - DIRECT\n")
			}
			groupsCount++
		}
	}

	sb.WriteString("\nrules:\n")
	rulesCount := 0
	fallbackTarget := "DIRECT"
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		c := strings.TrimSpace(r.Condition)
		tgt := mapDaeTargetToExternal(r.Target)
		if c == "fallback" {
			fallbackTarget = tgt
			continue
		}
		clashRules := convertDaeRuleToClash(c, tgt)
		for _, cr := range clashRules {
			sb.WriteString("  - " + cr + "\n")
			rulesCount++
		}
	}
	sb.WriteString("  - MATCH," + fallbackTarget + "\n")
	rulesCount++

	return ExportResult{
		Format:     "clash",
		Filename:   "daex-clash.yaml",
		Content:    sb.String(),
		NodesCount: len(proxyNames),
		Groups:     groupsCount,
		RulesCount: rulesCount,
		Warnings:   warnings,
	}
}

func convertDaeRuleToClash(cond, target string) []string {
	var out []string
	lower := strings.ToLower(strings.TrimSpace(cond))
	if strings.HasPrefix(lower, "domain(") && strings.HasSuffix(lower, ")") {
		inner := cond[7 : len(cond)-1]
		for _, item := range strings.Split(inner, ",") {
			v := strings.Trim(strings.TrimSpace(item), "'\"")
			if v == "" {
				continue
			}
			switch {
			case strings.HasPrefix(v, "geosite:"):
				out = append(out, fmt.Sprintf("GEOSITE,%s,%s", strings.TrimPrefix(v, "geosite:"), target))
			case strings.HasPrefix(v, "full:"):
				out = append(out, fmt.Sprintf("DOMAIN,%s,%s", strings.TrimPrefix(v, "full:"), target))
			case strings.HasPrefix(v, "keyword:"):
				out = append(out, fmt.Sprintf("DOMAIN-KEYWORD,%s,%s", strings.TrimPrefix(v, "keyword:"), target))
			case strings.HasPrefix(v, "suffix:"):
				out = append(out, fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", strings.TrimPrefix(v, "suffix:"), target))
			default:
				out = append(out, fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", v, target))
			}
		}
		return out
	}
	if strings.HasPrefix(lower, "dip(") && strings.HasSuffix(lower, ")") {
		inner := cond[4 : len(cond)-1]
		for _, item := range strings.Split(inner, ",") {
			v := strings.Trim(strings.TrimSpace(item), "'\"")
			if v == "" {
				continue
			}
			switch {
			case strings.HasPrefix(v, "geoip:"):
				code := strings.ToUpper(strings.TrimPrefix(v, "geoip:"))
				out = append(out, fmt.Sprintf("GEOIP,%s,%s,no-resolve", code, target))
			case strings.Contains(v, "/"):
				if strings.Contains(v, ":") {
					out = append(out, fmt.Sprintf("IP-CIDR6,%s,%s,no-resolve", v, target))
				} else {
					out = append(out, fmt.Sprintf("IP-CIDR,%s,%s,no-resolve", v, target))
				}
			}
		}
		return out
	}
	if strings.HasPrefix(lower, "pname(") && strings.HasSuffix(lower, ")") {
		inner := cond[6 : len(cond)-1]
		for _, item := range strings.Split(inner, ",") {
			v := strings.Trim(strings.TrimSpace(item), "'\"")
			if v != "" {
				out = append(out, fmt.Sprintf("PROCESS-NAME,%s,%s", v, target))
			}
		}
		return out
	}
	if strings.HasPrefix(lower, "dport(") && strings.HasSuffix(lower, ")") {
		inner := cond[6 : len(cond)-1]
		for _, item := range strings.Split(inner, ",") {
			v := strings.Trim(strings.TrimSpace(item), "'\"")
			if v != "" {
				out = append(out, fmt.Sprintf("DST-PORT,%s,%s", v, target))
			}
		}
	}
	return out
}

func buildSingBoxExport(model DaeConfigModel, nodes []parsedExportNode, warnings []string) ExportResult {
	outbounds := make([]map[string]any, 0, len(nodes)+4)
	tags := make([]string, 0, len(nodes))

	for _, n := range nodes {
		ob := map[string]any{
			"tag":         n.Name,
			"server":      n.Server,
			"server_port": n.Port,
		}
		switch n.Protocol {
		case "ss":
			ob["type"] = "shadowsocks"
			ob["method"] = n.Method
			ob["password"] = n.Password
		case "vmess":
			ob["type"] = "vmess"
			ob["uuid"] = n.UUID
			ob["security"] = "auto"
			if n.TLS {
				ob["tls"] = map[string]any{"enabled": true, "server_name": n.SNI}
			}
		case "vless":
			ob["type"] = "vless"
			ob["uuid"] = n.UUID
			if n.Flow != "" {
				ob["flow"] = n.Flow
			}
			if n.TLS {
				tlsObj := map[string]any{"enabled": true, "server_name": n.SNI}
				if n.RealityPK != "" {
					tlsObj["reality"] = map[string]any{"enabled": true, "public_key": n.RealityPK, "short_id": n.RealitySID}
				}
				ob["tls"] = tlsObj
			}
		case "trojan":
			ob["type"] = "trojan"
			ob["password"] = n.Password
			ob["tls"] = map[string]any{"enabled": true, "server_name": n.SNI, "insecure": n.SkipCert}
		case "hysteria2", "hy2":
			ob["type"] = "hysteria2"
			ob["password"] = n.Password
			ob["tls"] = map[string]any{"enabled": true, "server_name": n.SNI, "insecure": n.SkipCert}
		case "tuic":
			ob["type"] = "tuic"
			ob["uuid"] = n.UUID
			ob["password"] = n.Password
			ob["tls"] = map[string]any{"enabled": true, "server_name": n.SNI}
		case "socks5":
			ob["type"] = "socks"
			if n.UUID != "" {
				ob["username"] = n.UUID
			}
			if n.Password != "" {
				ob["password"] = n.Password
			}
		case "http", "https":
			ob["type"] = "http"
			if n.UUID != "" {
				ob["username"] = n.UUID
			}
			if n.Password != "" {
				ob["password"] = n.Password
			}
		default:
			continue
		}
		outbounds = append(outbounds, ob)
		tags = append(tags, n.Name)
	}

	groupCount := 0
	for _, g := range model.Groups {
		gType := "selector"
		if strings.Contains(g.Policy, "min") {
			gType = "urltest"
		}
		members := tags
		if len(members) == 0 {
			members = []string{"direct"}
		}
		outbounds = append(outbounds, map[string]any{
			"type":      gType,
			"tag":       g.Name,
			"outbounds": members,
		})
		groupCount++
	}
	outbounds = append(outbounds,
		map[string]any{"type": "direct", "tag": "direct"},
		map[string]any{"type": "block", "tag": "block"},
	)

	rules := make([]map[string]any, 0)
	finalOutbound := "direct"
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		c := strings.TrimSpace(r.Condition)
		tgt := strings.TrimSpace(r.Target)
		if tgt == "must_direct" {
			tgt = "direct"
		}
		if c == "fallback" {
			finalOutbound = tgt
			continue
		}
		lower := strings.ToLower(c)
		if strings.HasPrefix(lower, "domain(") && strings.HasSuffix(lower, ")") {
			var suffixes, fulls, keywords, ruleSets []string
			for _, item := range strings.Split(c[7:len(c)-1], ",") {
				v := strings.Trim(strings.TrimSpace(item), "'\"")
				switch {
				case strings.HasPrefix(v, "geosite:"):
					ruleSets = append(ruleSets, "geosite-"+strings.TrimPrefix(v, "geosite:"))
				case strings.HasPrefix(v, "full:"):
					fulls = append(fulls, strings.TrimPrefix(v, "full:"))
				case strings.HasPrefix(v, "keyword:"):
					keywords = append(keywords, strings.TrimPrefix(v, "keyword:"))
				case strings.HasPrefix(v, "suffix:"):
					suffixes = append(suffixes, strings.TrimPrefix(v, "suffix:"))
				case v != "":
					suffixes = append(suffixes, v)
				}
			}
			rule := map[string]any{"outbound": tgt}
			if len(suffixes) > 0 {
				rule["domain_suffix"] = suffixes
			}
			if len(fulls) > 0 {
				rule["domain"] = fulls
			}
			if len(keywords) > 0 {
				rule["domain_keyword"] = keywords
			}
			if len(ruleSets) > 0 {
				rule["rule_set"] = ruleSets
			}
			if len(rule) > 1 {
				rules = append(rules, rule)
			}
		} else if strings.HasPrefix(lower, "dip(") && strings.HasSuffix(lower, ")") {
			var cidrs []string
			isPrivate := false
			for _, item := range strings.Split(c[4:len(c)-1], ",") {
				v := strings.Trim(strings.TrimSpace(item), "'\"")
				if v == "geoip:private" {
					isPrivate = true
				} else if strings.Contains(v, "/") {
					cidrs = append(cidrs, v)
				}
			}
			rule := map[string]any{"outbound": tgt}
			if isPrivate {
				rule["ip_is_private"] = true
			}
			if len(cidrs) > 0 {
				rule["ip_cidr"] = cidrs
			}
			if len(rule) > 1 {
				rules = append(rules, rule)
			}
		}
	}

	doc := map[string]any{
		"log": map[string]any{"level": "info"},
		"inbounds": []map[string]any{
			{"type": "mixed", "tag": "mixed-in", "listen": "127.0.0.1", "listen_port": 7890},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": rules,
			"final": finalOutbound,
		},
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	return ExportResult{
		Format:     "singbox",
		Filename:   "daex-singbox.json",
		Content:    string(b),
		NodesCount: len(tags),
		Groups:     groupCount,
		RulesCount: len(rules),
		Warnings:   warnings,
	}
}

func handleExportConfigFormat(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Format          string `json:"format"`
			Profile         string `json:"profile"`
			IncludeSubNodes bool   `json:"includeSubNodes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		targetPath := o.DaeConfig
		if strings.TrimSpace(req.Profile) != "" {
			p := filepath.Join(filepath.Dir(o.DaeConfig), filepath.Base(strings.TrimSpace(req.Profile)))
			if _, err := os.Stat(p); err == nil {
				targetPath = p
			}
		}
		b, err := os.ReadFile(targetPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		res, err := exportDaeConfig(ctx, string(b), targetPath, req.Format, req.IncludeSubNodes)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}
}

func handleGetExportToken(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := loadExportTokenConfig(filepath.Dir(o.DaeConfig))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
		})
	}
}

func handleSaveExportToken(o Options) http.HandlerFunc {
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
		cfg := loadExportTokenConfig(cfgDir)
		cfg.Enabled = req.Enabled
		if (cfg.Enabled && cfg.Token == "") || req.Rotate {
			cfg.Token = generateRandomHex(20)
		}
		cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
		if err := saveExportTokenConfig(cfgDir, cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "export.token", fmt.Sprintf("enabled=%v rotate=%v", cfg.Enabled, req.Rotate), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": cfg,
		})
	}
}

// handlePublicSubExport serves a read-only Clash/sing-box/Base64 subscription when authenticated by export token.
func handlePublicSubExport(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimSpace(r.URL.Query().Get("token"))
		cfgDir := filepath.Dir(o.DaeConfig)
		if !verifyExportToken(cfgDir, token) {
			http.Error(w, "401 Unauthorized: invalid or disabled export token", http.StatusUnauthorized)
			return
		}
		format := strings.TrimSpace(r.URL.Query().Get("format"))
		if format == "" {
			format = "clash"
		}
		includeSub := r.URL.Query().Get("subs") != "0"

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			http.Error(w, "failed to read active config", http.StatusInternalServerError)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		res, err := exportDaeConfig(ctx, string(b), o.DaeConfig, format, includeSub)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		ct := "text/plain; charset=utf-8"
		if format == "singbox" || format == "sing-box" {
			ct = "application/json; charset=utf-8"
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", res.Filename))
		_, _ = w.Write([]byte(res.Content))
	}
}
