package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ConvertConfigStats summarizes how many entities were translated into dae syntax.
type ConvertConfigStats struct {
	Nodes         int `json:"nodes"`
	Subscriptions int `json:"subscriptions"`
	Groups        int `json:"groups"`
	RoutingRules  int `json:"routingRules"`
	DnsUpstreams  int `json:"dnsUpstreams"`
	SkippedNodes  int `json:"skippedNodes"`
	SkippedRules  int `json:"skippedRules"`
}

// ConvertConfigResult holds the converted dae configuration text, diagnostics, and dae validate outcome.
type ConvertConfigResult struct {
	OK             bool               `json:"ok"`
	DetectedFormat string             `json:"detectedFormat"`
	FormatLabel    string             `json:"formatLabel"`
	Converted      bool               `json:"converted"` // false when input is already native .dae
	SuggestedName  string             `json:"suggestedName"`
	SuggestedNote  string             `json:"suggestedNote"`
	Content        string             `json:"content"`
	Stats          ConvertConfigStats `json:"stats"`
	Warnings       []string           `json:"warnings"`
	Valid          bool               `json:"valid"`
	ValidateMsg    string             `json:"validateMsg,omitempty"`
}

// Intermediate neutral representation produced by every format-specific parser.
type convertedProxyNode struct {
	RawName string
	URI     string
	Proto   string
}

type convertedSubItem struct {
	RawTag string
	URL    string
}

type convertedGroup struct {
	RawName    string
	Policy     string   // min_moving_avg | random | fixed(0)
	MemberRefs []string // raw node names or sub tags
	UseSubs    []string // raw subscription tags
	Filter     string   // optional regex/keyword filter
}

type convertedRule struct {
	Condition string
	RawTarget string
	IsFinal   bool
}

type parsedExternalConfig struct {
	Format        string
	Nodes         []convertedProxyNode
	Subscriptions []convertedSubItem
	Groups        []convertedGroup
	Rules         []convertedRule
	DnsUpstreams  []DnsUpstreamItem
	Warnings      []string
	SkippedNodes  int
	SkippedRules  int
}

var (
	nonIdentRe    = regexp.MustCompile(`[^a-zA-Z0-9_]+`)
	multiUnderRe  = regexp.MustCompile(`_+`)
	uriSchemeLine = regexp.MustCompile(`(?i)^(vless|vmess|trojan|ss|ssr|hysteria2|hy2|tuic|socks5|socks|http|https|juicity)://`)
)

func formatDisplayLabel(code string) string {
	switch code {
	case "dae":
		return "dae (Native)"
	case "clash":
		return "Clash / Mihomo (YAML)"
	case "singbox":
		return "sing-box (JSON)"
	case "v2ray":
		return "V2Ray / Xray / v2rayN (JSON)"
	case "surge":
		return "Surge / Shadowrocket / Loon (INI)"
	case "quantumultx":
		return "Quantumult X (CONF)"
	case "uri_list":
		return "Node URI List / Base64 Subscription"
	default:
		return "Unknown"
	}
}

// DetectProxyConfigFormat inspects filename and content signatures to identify the source client format.
func DetectProxyConfigFormat(raw, filename string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "unknown"
	}
	lower := strings.ToLower(trimmed)
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))

	// 1. Native dae config check
	if looksLikeNativeDae(lower) {
		return "dae"
	}

	// 2. JSON-based formats (sing-box vs V2Ray/Xray)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") || ext == ".json" {
		var obj map[string]any
		if json.Unmarshal([]byte(trimmed), &obj) == nil && obj != nil {
			if _, hasOut := obj["outbounds"]; hasOut {
				if _, hasRoute := obj["route"]; hasRoute {
					return "singbox"
				}
				if _, hasRouting := obj["routing"]; hasRouting {
					return "v2ray"
				}
				if outs, ok := obj["outbounds"].([]any); ok {
					for _, item := range outs {
						if m, ok := item.(map[string]any); ok {
							if _, hasType := m["type"]; hasType {
								return "singbox"
							}
							if _, hasProto := m["protocol"]; hasProto {
								return "v2ray"
							}
						}
					}
				}
				return "singbox"
			}
		}
	}

	// 3. INI-style formats (Quantumult X vs Surge / Shadowrocket / Loon)
	if strings.Contains(lower, "[server_local]") || strings.Contains(lower, "[filter_local]") || strings.Contains(lower, "[server_remote]") {
		return "quantumultx"
	}
	if strings.Contains(lower, "[proxy]") || strings.Contains(lower, "[proxy group]") || (strings.Contains(lower, "[rule]") && strings.Contains(lower, "[general]")) {
		return "surge"
	}

	// 4. Clash / Mihomo YAML
	if ext == ".yaml" || ext == ".yml" ||
		hasYAMLTopKey(trimmed, "proxies") ||
		hasYAMLTopKey(trimmed, "proxy-groups") ||
		hasYAMLTopKey(trimmed, "proxy-providers") ||
		(hasYAMLTopKey(trimmed, "rules") && (hasYAMLTopKey(trimmed, "mixed-port") || hasYAMLTopKey(trimmed, "port") || hasYAMLTopKey(trimmed, "mode"))) {
		return "clash"
	}

	// 5. Raw or Base64-encoded proxy URI list
	if looksLikeURIList(trimmed) {
		return "uri_list"
	}
	if dec, err := base64DecodeString(trimmed); err == nil && len(dec) > 0 && looksLikeURIList(string(dec)) {
		return "uri_list"
	}

	if ext == ".dae" {
		return "dae"
	}
	return "unknown"
}

func looksLikeNativeDae(lower string) bool {
	hasSection := 0
	for _, marker := range []string{"global {", "global{", "routing {", "routing{", "group {", "group{", "node {", "node{", "dns {", "dns{", "subscription {", "subscription{"} {
		if strings.Contains(lower, marker) {
			hasSection++
		}
	}
	return hasSection >= 2 || (hasSection == 1 && (strings.Contains(lower, "lan_interface") || strings.Contains(lower, "wan_interface") || strings.Contains(lower, "dip(geoip:")))
}

func hasYAMLTopKey(raw, key string) bool {
	target := key + ":"
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, target) {
			return true
		}
	}
	return false
}

func looksLikeURIList(raw string) bool {
	hits := 0
	for _, line := range strings.Split(raw, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if uriSchemeLine.MatchString(l) {
			hits++
		}
	}
	return hits > 0
}

// sanitizeDaeIdent converts arbitrary names (with spaces, emojis, CJK) into a valid dae identifier.
func sanitizeDaeIdent(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	// Map common Chinese / Clash group names to intuitive English identifiers
	lower := strings.ToLower(s)
	switch {
	case strings.Contains(lower, "节点选择") || strings.Contains(lower, "手动选择") || lower == "proxy" || lower == "proxies" || lower == "select":
		return "proxy"
	case strings.Contains(lower, "自动选择") || lower == "auto" || strings.Contains(lower, "url-test") || strings.Contains(lower, "urltest"):
		return "auto_proxy"
	case strings.Contains(lower, "故障转移") || lower == "fallback":
		return "fallback_proxy"
	case strings.Contains(lower, "openai") || strings.Contains(lower, "chatgpt") || strings.Contains(lower, "claude") || strings.Contains(lower, "ai"):
		return "ai_proxy"
	case strings.Contains(lower, "netflix") || strings.Contains(lower, "流媒体") || strings.Contains(lower, "streaming") || strings.Contains(lower, "media"):
		return "streaming"
	case strings.Contains(lower, "youtube"):
		return "youtube_proxy"
	case strings.Contains(lower, "telegram"):
		return "telegram_proxy"
	case strings.Contains(lower, "apple"):
		return "apple_proxy"
	case strings.Contains(lower, "microsoft"):
		return "microsoft_proxy"
	case strings.Contains(lower, "google"):
		return "google_proxy"
	case strings.Contains(lower, "游戏") || strings.Contains(lower, "game"):
		return "game_proxy"
	case strings.Contains(lower, "香港") || strings.Contains(lower, "hong kong") || lower == "hk":
		return "hk_proxy"
	case strings.Contains(lower, "日本") || strings.Contains(lower, "japan") || lower == "jp":
		return "jp_proxy"
	case strings.Contains(lower, "美国") || strings.Contains(lower, "united states") || lower == "us":
		return "us_proxy"
	case strings.Contains(lower, "新加坡") || strings.Contains(lower, "singapore") || lower == "sg":
		return "sg_proxy"
	case strings.Contains(lower, "台湾") || strings.Contains(lower, "taiwan") || lower == "tw":
		return "tw_proxy"
	}

	cleaned := nonIdentRe.ReplaceAllString(s, "_")
	cleaned = multiUnderRe.ReplaceAllString(cleaned, "_")
	cleaned = strings.Trim(cleaned, "_")
	if cleaned == "" {
		return fallback
	}
	if cleaned[0] >= '0' && cleaned[0] <= '9' {
		cleaned = "n_" + cleaned
	}
	cleaned = strings.ToLower(cleaned)
	// Avoid reserved dae keywords
	switch cleaned {
	case "direct", "must_direct", "block", "reject", "global", "dns", "routing", "group", "node", "subscription", "fallback", "include":
		cleaned = cleaned + "_grp"
	}
	if len(cleaned) > 36 {
		cleaned = strings.TrimRight(cleaned[:36], "_")
	}
	return cleaned
}

func uniqueIdent(base string, used map[string]bool) string {
	if !used[base] {
		used[base] = true
		return base
	}
	for i := 2; i < 10000; i++ {
		cand := fmt.Sprintf("%s_%d", base, i)
		if !used[cand] {
			used[cand] = true
			return cand
		}
	}
	return base + "_x"
}

func inheritGatewayInterfaces(activeCfgPath string) (lanIf, wanIf string) {
	lanIf = "eth0"
	wanIf = "auto"
	if activeCfgPath == "" {
		return lanIf, wanIf
	}
	if b, err := os.ReadFile(activeCfgPath); err == nil {
		m := parseDaeConfigToModel(string(b))
		if v := strings.TrimSpace(m.Globals["lan_interface"]); v != "" {
			lanIf = v
		}
		if v := strings.TrimSpace(m.Globals["wan_interface"]); v != "" {
			wanIf = v
		}
	}
	return lanIf, wanIf
}

// ConvertProxyConfig detects and converts any supported proxy client config into a validated dae configuration.
func ConvertProxyConfig(ctx context.Context, raw, filename, formatHint, activeCfgPath, daeBin string) (ConvertConfigResult, error) {
	res := ConvertConfigResult{
		Warnings: []string{},
	}

	format := strings.ToLower(strings.TrimSpace(formatHint))
	if format == "" || format == "auto" {
		format = DetectProxyConfigFormat(raw, filename)
	}
	res.DetectedFormat = format
	res.FormatLabel = formatDisplayLabel(format)

	baseName := strings.TrimSuffix(filepath.Base(strings.TrimSpace(filename)), filepath.Ext(strings.TrimSpace(filename)))
	baseName = nonIdentRe.ReplaceAllString(baseName, "-")
	baseName = strings.Trim(baseName, "-")
	if baseName == "" {
		baseName = "imported-" + format
	}
	res.SuggestedName = baseName + ".dae"

	if format == "unknown" {
		return res, fmt.Errorf("无法识别该配置文件格式（支持 Clash/Mihomo YAML、sing-box JSON、V2Ray/Xray JSON、Surge/Shadowrocket/Quantumult X CONF、节点 URI 列表及原生 .dae）")
	}

	// Native dae config: pass through cleanly without rewriting
	if format == "dae" {
		res.OK = true
		res.Converted = false
		res.Content = raw
		res.SuggestedNote = "导入的原生 dae 配置"
		m := parseDaeConfigToModel(raw)
		res.Stats = ConvertConfigStats{
			Nodes:         len(m.Nodes),
			Subscriptions: len(m.Subscriptions),
			Groups:        len(m.Groups),
			RoutingRules:  len(m.RoutingRules),
			DnsUpstreams:  len(m.Dns.Upstreams),
		}
		if daeBin != "" {
			if _, err := os.Stat(daeBin); err == nil {
				valid, msg := validateDaeConfig(ctx, daeBin, raw)
				res.Valid = valid
				res.ValidateMsg = msg
			} else {
				res.Valid = true
			}
		} else {
			res.Valid = true
		}
		return res, nil
	}

	var parsed parsedExternalConfig
	var parseErr error
	switch format {
	case "clash":
		parsed, parseErr = parseClashYAMLToExternal(raw)
	case "singbox":
		parsed, parseErr = parseSingBoxJSONToExternal(raw)
	case "v2ray":
		parsed, parseErr = parseV2RayJSONToExternal(raw)
	case "surge":
		parsed, parseErr = parseSurgeConfToExternal(raw)
	case "quantumultx":
		parsed, parseErr = parseQuantumultXToExternal(raw)
	case "uri_list":
		parsed, parseErr = parseURIListToExternal(raw)
	default:
		return res, fmt.Errorf("不支持的源配置格式: %s", format)
	}
	if parseErr != nil {
		return res, parseErr
	}

	if len(parsed.Nodes) == 0 && len(parsed.Subscriptions) == 0 {
		return res, fmt.Errorf("在 %s 配置中未解析到任何可用代理节点或订阅源", res.FormatLabel)
	}

	model, buildWarnings := assembleDaeModelFromExternal(parsed, activeCfgPath)
	allWarnings := append(parsed.Warnings, buildWarnings...)
	if allWarnings == nil {
		allWarnings = []string{}
	}

	note := fmt.Sprintf("自动转换自 %s (%d 节点 / %d 规则)", res.FormatLabel, len(model.Nodes), len(model.RoutingRules))
	content := fmt.Sprintf("# note: %s\n%s", note, serializeModelToDae(model))

	res.OK = true
	res.Converted = true
	res.SuggestedNote = note
	res.Content = content
	res.Warnings = allWarnings
	res.Stats = ConvertConfigStats{
		Nodes:         len(model.Nodes),
		Subscriptions: len(model.Subscriptions),
		Groups:        len(model.Groups),
		RoutingRules:  len(model.RoutingRules),
		DnsUpstreams:  len(model.Dns.Upstreams),
		SkippedNodes:  parsed.SkippedNodes,
		SkippedRules:  parsed.SkippedRules,
	}

	if daeBin != "" {
		if _, err := os.Stat(daeBin); err == nil {
			valid, msg := validateDaeConfig(ctx, daeBin, content)
			res.Valid = valid
			res.ValidateMsg = msg
		} else {
			res.Valid = true
		}
	} else {
		res.Valid = true
	}

	return res, nil
}

func assembleDaeModelFromExternal(ext parsedExternalConfig, activeCfgPath string) (DaeConfigModel, []string) {
	var warnings []string
	lanIf, wanIf := inheritGatewayInterfaces(activeCfgPath)

	model := DaeConfigModel{
		Globals: map[string]string{
			"log_level":                    "info",
			"lan_interface":                lanIf,
			"wan_interface":                wanIf,
			"auto_config_kernel_parameter": "true",
			"dial_mode":                    "domain",
			"tcp_check_http_method":        "HEAD",
			"check_interval":               "30s",
			"check_tolerance":              "50ms",
		},
		Dns: DnsConfig{
			IpVersionPrefer: 4,
			OptimisticCache: true,
			Upstreams: []DnsUpstreamItem{
				{Tag: "alidns", Address: "udp://223.5.5.5:53"},
				{Tag: "googledns", Address: "tcp+udp://dns.google:53"},
			},
			RequestRules: []DnsRequestRule{
				{Condition: "qname(geosite:cn)", Target: "alidns"},
			},
			Fallback: "googledns",
			ResponseRules: []DnsRequestRule{
				{Condition: "upstream(googledns)", Target: "accept"},
				{Condition: "!qname(geosite:cn) && ip(geoip:private)", Target: "googledns"},
			},
			ResponseFallback: "accept",
		},
	}

	// 1. Subscriptions
	usedSubTags := make(map[string]bool)
	subTagMap := make(map[string]string) // raw tag -> dae tag
	for i, s := range ext.Subscriptions {
		tag := uniqueIdent(sanitizeDaeIdent(s.RawTag, fmt.Sprintf("sub_%d", i+1)), usedSubTags)
		subTagMap[s.RawTag] = tag
		subTagMap[strings.ToLower(s.RawTag)] = tag
		model.Subscriptions = append(model.Subscriptions, ConfigSubItem{
			Tag: tag,
			URL: s.URL,
		})
	}

	// 2. Nodes
	usedNodeKeys := make(map[string]bool)
	nodeKeyMap := make(map[string]string) // raw name -> dae key
	allNodeKeys := make([]string, 0, len(ext.Nodes))
	for i, n := range ext.Nodes {
		key := uniqueIdent(sanitizeDaeIdent(n.RawName, fmt.Sprintf("node_%d", i+1)), usedNodeKeys)
		nodeKeyMap[n.RawName] = key
		nodeKeyMap[strings.ToLower(n.RawName)] = key
		allNodeKeys = append(allNodeKeys, key)
		model.Nodes = append(model.Nodes, ConfigNodeItem{
			Key: key,
			URL: n.URI,
		})
	}

	// 3. Groups (guarantee valid dae identifiers and non-empty filters)
	usedGroupNames := make(map[string]bool)
	groupNameMap := make(map[string]string) // raw group name -> dae group name
	definedGroups := make(map[string]bool)

	for i, g := range ext.Groups {
		gName := uniqueIdent(sanitizeDaeIdent(g.RawName, fmt.Sprintf("group_%d", i+1)), usedGroupNames)
		groupNameMap[g.RawName] = gName
		groupNameMap[strings.ToLower(g.RawName)] = gName

		var filters []string
		// Map subscription providers used by this group
		for _, rawSub := range g.UseSubs {
			if tag, ok := subTagMap[rawSub]; ok {
				filters = append(filters, fmt.Sprintf("subtag(%s)", tag))
			} else if tag, ok := subTagMap[strings.ToLower(rawSub)]; ok {
				filters = append(filters, fmt.Sprintf("subtag(%s)", tag))
			}
		}
		// Map direct node references in this group
		var matchedKeys []string
		seenMember := make(map[string]bool)
		for _, mRef := range g.MemberRefs {
			low := strings.ToLower(strings.TrimSpace(mRef))
			if low == "direct" || low == "reject" || low == "reject-drop" || low == "block" {
				continue
			}
			if k, ok := nodeKeyMap[mRef]; ok && !seenMember[k] {
				seenMember[k] = true
				matchedKeys = append(matchedKeys, k)
			} else if k, ok := nodeKeyMap[low]; ok && !seenMember[k] {
				seenMember[k] = true
				matchedKeys = append(matchedKeys, k)
			}
		}
		if len(matchedKeys) > 0 {
			filters = append(filters, fmt.Sprintf("name(%s)", strings.Join(matchedKeys, ", ")))
		}
		if len(filters) == 0 {
			// Group referenced nested selector groups rather than leaf nodes; attach all available nodes/subs so it remains valid in dae
			if len(model.Subscriptions) > 0 {
				var tags []string
				for _, s := range model.Subscriptions {
					tags = append(tags, s.Tag)
				}
				filters = append(filters, fmt.Sprintf("subtag(%s)", strings.Join(tags, ", ")))
			}
			if len(allNodeKeys) > 0 {
				filters = append(filters, fmt.Sprintf("name(%s)", strings.Join(allNodeKeys, ", ")))
			}
		}

		pol := strings.TrimSpace(g.Policy)
		if pol == "" {
			pol = "min_moving_avg"
		}
		model.Groups = append(model.Groups, ConfigGroupItem{
			Name:    gName,
			Policy:  pol,
			Filters: filters,
		})
		definedGroups[gName] = true
	}

	// Ensure at least one primary proxy group exists
	primaryGroup := "proxy"
	if len(model.Groups) == 0 {
		var filters []string
		if len(model.Subscriptions) > 0 {
			var tags []string
			for _, s := range model.Subscriptions {
				tags = append(tags, s.Tag)
			}
			filters = append(filters, fmt.Sprintf("subtag(%s)", strings.Join(tags, ", ")))
		}
		if len(allNodeKeys) > 0 {
			filters = append(filters, fmt.Sprintf("name(%s)", strings.Join(allNodeKeys, ", ")))
		}
		model.Groups = append(model.Groups, ConfigGroupItem{
			Name:    "proxy",
			Policy:  "min_moving_avg",
			Filters: filters,
		})
		definedGroups["proxy"] = true
	} else if !definedGroups["proxy"] {
		primaryGroup = model.Groups[0].Name
	}

	// Helper to resolve any source rule target to a valid dae outbound
	resolveRuleTarget := func(rawTarget string) string {
		t := strings.TrimSpace(rawTarget)
		low := strings.ToLower(t)
		switch low {
		case "", "proxy", "proxies":
			return primaryGroup
		case "direct", "domestic", "cn", "china":
			return "direct"
		case "reject", "reject-drop", "block", "adblock":
			return "block"
		}
		if g, ok := groupNameMap[t]; ok && definedGroups[g] {
			return g
		}
		if g, ok := groupNameMap[low]; ok && definedGroups[g] {
			return g
		}
		if definedGroups[low] {
			return low
		}
		return primaryGroup
	}

	// 4. Routing Rules — always start with mandatory gateway & private LAN bypass rules
	model.RoutingRules = append(model.RoutingRules,
		ConfigRouteRule{Condition: "pname(NetworkManager, systemd-resolved, dnsmasq, daex)", Target: "must_direct"},
		ConfigRouteRule{Condition: "dip(224.0.0.0/3, 'ff00::/8')", Target: "direct"},
		ConfigRouteRule{Condition: "dip(geoip:private)", Target: "direct"},
	)

	seenRules := make(map[string]bool)
	fallbackTarget := primaryGroup
	hasExplicitFallback := false
	userRuleCount := 0

	for _, r := range ext.Rules {
		if r.IsFinal {
			fallbackTarget = resolveRuleTarget(r.RawTarget)
			hasExplicitFallback = true
			continue
		}
		cond := strings.TrimSpace(r.Condition)
		if cond == "" {
			continue
		}
		target := resolveRuleTarget(r.RawTarget)
		key := cond + "->" + target
		if seenRules[key] {
			continue
		}
		seenRules[key] = true
		model.RoutingRules = append(model.RoutingRules, ConfigRouteRule{
			Condition: cond,
			Target:    target,
		})
		userRuleCount++
	}

	// If source config had no routing rules (e.g. URI list or node-only export), add standard CN split rules
	if userRuleCount == 0 {
		model.RoutingRules = append(model.RoutingRules,
			ConfigRouteRule{Condition: "l4proto(udp) && dport(443)", Target: "block"},
			ConfigRouteRule{Condition: "dip(geoip:cn)", Target: "direct"},
			ConfigRouteRule{Condition: "domain(geosite:cn)", Target: "direct"},
		)
		if !hasExplicitFallback {
			fallbackTarget = primaryGroup
		}
		warnings = append(warnings, "源配置未包含分流规则，已自动补充标准国内外分流规则（LAN + 中国直连 / 海外走代理）")
	}

	model.RoutingRules = append(model.RoutingRules, ConfigRouteRule{
		Condition: "fallback",
		Target:    fallbackTarget,
	})

	if len(ext.DnsUpstreams) > 0 {
		// Append unique valid extra DNS upstreams if any were parsed, keeping default alidns/googledns intact
		existing := map[string]bool{"alidns": true, "googledns": true}
		for _, up := range ext.DnsUpstreams {
			name := sanitizeDaeIdent(up.Tag, "dns_up")
			if !existing[name] && up.Address != "" {
				existing[name] = true
				model.Dns.Upstreams = append(model.Dns.Upstreams, DnsUpstreamItem{Tag: name, Address: up.Address})
			}
		}
	}

	return model, warnings
}

// =====================================================================
// Standard Proxy Node URI Builders (dae-compatible)
// =====================================================================

func buildShadowsocksURI(name, server string, port int, cipher, password string) string {
	if server == "" || port <= 0 || cipher == "" {
		return ""
	}
	userInfo := base64.RawURLEncoding.EncodeToString([]byte(cipher + ":" + password))
	u := fmt.Sprintf("%s://%s@%s:%d", "ss", userInfo, formatHostForURI(server), port)
	if name != "" {
		u += "#" + url.QueryEscape(name)
	}
	return u
}

func buildVMessURI(name, server string, port int, uuid string, aid int, cipher, network, wsPath, wsHost, grpcSvc string, tls bool, sni string) string {
	if server == "" || port <= 0 || uuid == "" {
		return ""
	}
	if network == "" {
		network = "tcp"
	}
	if cipher == "" {
		cipher = "auto"
	}
	payload := map[string]any{
		"v":    "2",
		"ps":   name,
		"add":  server,
		"port": strconv.Itoa(port),
		"id":   uuid,
		"aid":  strconv.Itoa(aid),
		"scy":  cipher,
		"net":  network,
		"type": "none",
		"host": wsHost,
		"path": wsPath,
		"tls":  "",
		"sni":  sni,
	}
	if network == "grpc" && grpcSvc != "" {
		payload["path"] = grpcSvc
	}
	if tls {
		payload["tls"] = "tls"
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

func buildVLESSURI(name, server string, port int, uuid, flow, network, wsPath, wsHost, grpcSvc, security, sni, fp, pbk, sid string, insecure bool) string {
	if server == "" || port <= 0 || uuid == "" {
		return ""
	}
	q := url.Values{}
	q.Set("encryption", "none")
	if network != "" {
		q.Set("type", network)
	} else {
		q.Set("type", "tcp")
	}
	if security != "" {
		q.Set("security", security)
	}
	if sni != "" {
		q.Set("sni", sni)
	}
	if fp != "" {
		q.Set("fp", fp)
	}
	if pbk != "" {
		q.Set("pbk", pbk)
	}
	if sid != "" {
		q.Set("sid", sid)
	}
	if flow != "" {
		q.Set("flow", flow)
	}
	if wsPath != "" {
		q.Set("path", wsPath)
	}
	if wsHost != "" {
		q.Set("host", wsHost)
	}
	if grpcSvc != "" {
		q.Set("serviceName", grpcSvc)
	}
	if insecure {
		q.Set("allowInsecure", "1")
	}
	u := fmt.Sprintf("%s://%s@%s:%d?%s", "vless", url.PathEscape(uuid), formatHostForURI(server), port, q.Encode())
	if name != "" {
		u += "#" + url.QueryEscape(name)
	}
	return u
}

func buildTrojanURI(name, server string, port int, password, sni, network, wsPath, wsHost, grpcSvc string, insecure bool) string {
	if server == "" || port <= 0 || password == "" {
		return ""
	}
	q := url.Values{}
	if sni != "" {
		q.Set("sni", sni)
	}
	if network != "" && network != "tcp" {
		q.Set("type", network)
	}
	if wsPath != "" {
		q.Set("path", wsPath)
	}
	if wsHost != "" {
		q.Set("host", wsHost)
	}
	if grpcSvc != "" {
		q.Set("serviceName", grpcSvc)
	}
	if insecure {
		q.Set("allowInsecure", "1")
	}
	qs := q.Encode()
	u := fmt.Sprintf("%s://%s@%s:%d", "trojan", url.QueryEscape(password), formatHostForURI(server), port)
	if qs != "" {
		u += "?" + qs
	}
	if name != "" {
		u += "#" + url.QueryEscape(name)
	}
	return u
}

func buildHysteria2URI(name, server string, port int, password, sni, obfs, obfsPass string, insecure bool) string {
	if server == "" || port <= 0 || password == "" {
		return ""
	}
	q := url.Values{}
	if sni != "" {
		q.Set("sni", sni)
	}
	if obfs != "" {
		q.Set("obfs", obfs)
	}
	if obfsPass != "" {
		q.Set("obfs-password", obfsPass)
	}
	if insecure {
		q.Set("insecure", "1")
	}
	qs := q.Encode()
	u := fmt.Sprintf("%s://%s@%s:%d", "hysteria2", url.QueryEscape(password), formatHostForURI(server), port)
	if qs != "" {
		u += "?" + qs
	}
	if name != "" {
		u += "#" + url.QueryEscape(name)
	}
	return u
}

func buildTUICURI(name, server string, port int, uuid, password, sni, cc, alpn string, insecure bool) string {
	if server == "" || port <= 0 || uuid == "" {
		return ""
	}
	q := url.Values{}
	if sni != "" {
		q.Set("sni", sni)
	}
	if cc != "" {
		q.Set("congestion_control", cc)
	}
	if alpn != "" {
		q.Set("alpn", alpn)
	}
	if insecure {
		q.Set("allow_insecure", "1")
	}
	qs := q.Encode()
	u := fmt.Sprintf("%s://%s:%s@%s:%d", "tuic", url.PathEscape(uuid), url.PathEscape(password), formatHostForURI(server), port)
	if qs != "" {
		u += "?" + qs
	}
	if name != "" {
		u += "#" + url.QueryEscape(name)
	}
	return u
}

func buildBasicProxyURI(scheme, name, server string, port int, user, pass string) string {
	if server == "" || port <= 0 {
		return ""
	}
	auth := ""
	if user != "" {
		auth = url.PathEscape(user) + ":" + url.PathEscape(pass) + "@"
	}
	u := fmt.Sprintf("%s://%s%s:%d", scheme, auth, formatHostForURI(server), port)
	if name != "" {
		u += "#" + url.QueryEscape(name)
	}
	return u
}

func formatHostForURI(host string) string {
	h := strings.TrimSpace(host)
	if strings.Contains(h, ":") && !strings.HasPrefix(h, "[") {
		return "[" + h + "]"
	}
	return h
}

// =====================================================================
// HTTP Handlers: Preview Convert + Save Converted Config
// =====================================================================

// handleConvertProxyConfig parses & converts uploaded/pasted foreign proxy config and returns a preview without writing to disk.
func handleConvertProxyConfig(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var raw, filename, formatHint string

		ct := strings.ToLower(r.Header.Get("Content-Type"))
		if strings.Contains(ct, "multipart/form-data") {
			if err := r.ParseMultipartForm(4 << 20); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "解析上传文件失败: " + err.Error()})
				return
			}
			file, header, err := r.FormFile("file")
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "未提供配置文件"})
				return
			}
			defer file.Close()
			b, err := io.ReadAll(io.LimitReader(file, 4<<20))
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取文件失败: " + err.Error()})
				return
			}
			raw = string(b)
			filename = header.Filename
			formatHint = r.FormValue("format")
		} else {
			var req struct {
				Content  string `json:"content"`
				Filename string `json:"filename"`
				Format   string `json:"format"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的请求格式"})
				return
			}
			raw = req.Content
			filename = req.Filename
			formatHint = req.Format
		}

		if strings.TrimSpace(raw) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "配置内容为空"})
			return
		}

		res, err := ConvertProxyConfig(r.Context(), raw, filename, formatHint, o.DaeConfig, o.DaeBin)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":          err.Error(),
				"detectedFormat": res.DetectedFormat,
			})
			return
		}
		writeJSON(w, http.StatusOK, res)
	}
}

// handleSaveConvertedConfig saves converted (or edited) .dae content as a new profile in config management.
func handleSaveConvertedConfig(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name    string `json:"name"`
			Note    string `json:"note"`
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "配置内容不能为空"})
			return
		}

		name := filepath.Base(strings.TrimSpace(req.Name))
		if name == "" || name == "." || name == "/" {
			name = "imported.dae"
		}
		if !strings.HasSuffix(strings.ToLower(name), ".dae") {
			name += ".dae"
		}
		// Prevent overwriting currently active running config directly
		if name == filepath.Base(o.DaeConfig) || name == getActiveProfile(o.DaeConfig) {
			name = strings.TrimSuffix(name, ".dae") + "_imported.dae"
		}

		content := req.Content
		if note := strings.TrimSpace(req.Note); note != "" && !strings.Contains(content, "# note:") {
			content = fmt.Sprintf("# note: %s\n%s", note, content)
		}

		targetPath := resolveProfilePath(o.DaeConfig, name)
		if err := atomicWriteFile(targetPath, []byte(content), 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "写入配置方案失败: " + err.Error()})
			return
		}

		valid := true
		errMsg := ""
		if _, statErr := os.Stat(o.DaeBin); statErr == nil {
			valid, errMsg = validateDaeConfig(r.Context(), o.DaeBin, content)
		}
		errFile := getProfileErrorFile(o.DaeConfig, name)
		if !valid {
			_ = os.WriteFile(errFile, []byte(errMsg), 0600)
		} else {
			_ = os.Remove(errFile)
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "config.import_convert", fmt.Sprintf("saved=%s valid=%v", name, valid), "ok")

		profiles, _ := listConfigProfiles(o.DaeConfig)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"name":     name,
			"valid":    valid,
			"errorMsg": errMsg,
			"configs":  profiles,
		})
	}
}
