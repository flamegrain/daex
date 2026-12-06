package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// =====================================================================
// Shared Clash / Surge / QX Rule Translator -> dae routing expression
// =====================================================================

func translateCommaRuleToDae(ruleLine string) (convertedRule, bool, string) {
	line := strings.TrimSpace(ruleLine)
	line = strings.TrimPrefix(line, "- ")
	line = strings.Trim(line, `"'`)
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") {
		return convertedRule{}, false, ""
	}
	parts := strings.Split(line, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) < 2 {
		return convertedRule{}, false, ""
	}

	kind := strings.ToUpper(parts[0])
	switch kind {
	case "MATCH", "FINAL":
		return convertedRule{RawTarget: parts[1], IsFinal: true}, true, ""
	case "DOMAIN", "HOST":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("domain(full: %s)", parts[1]), RawTarget: parts[2]}, true, ""
		}
	case "DOMAIN-SUFFIX", "HOST-SUFFIX":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("domain(suffix: %s)", parts[1]), RawTarget: parts[2]}, true, ""
		}
	case "DOMAIN-KEYWORD", "HOST-KEYWORD":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("domain(keyword: %s)", parts[1]), RawTarget: parts[2]}, true, ""
		}
	case "DOMAIN-REGEX":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("domain(regex: '%s')", strings.ReplaceAll(parts[1], "'", "\\'")), RawTarget: parts[2]}, true, ""
		}
	case "GEOSITE":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("domain(geosite:%s)", strings.ToLower(parts[1])), RawTarget: parts[2]}, true, ""
		}
	case "GEOIP":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("dip(geoip:%s)", strings.ToLower(parts[1])), RawTarget: parts[2]}, true, ""
		}
	case "IP-CIDR", "IP-CIDR6", "IP6-CIDR":
		if len(parts) >= 3 && parts[1] != "" {
			val := parts[1]
			if strings.Contains(val, ":") {
				val = "'" + val + "'"
			}
			return convertedRule{Condition: fmt.Sprintf("dip(%s)", val), RawTarget: parts[2]}, true, ""
		}
	case "SRC-IP-CIDR":
		if len(parts) >= 3 && parts[1] != "" {
			val := parts[1]
			if strings.Contains(val, ":") {
				val = "'" + val + "'"
			}
			return convertedRule{Condition: fmt.Sprintf("sip(%s)", val), RawTarget: parts[2]}, true, ""
		}
	case "DST-PORT":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("dport(%s)", parts[1]), RawTarget: parts[2]}, true, ""
		}
	case "SRC-PORT":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("sport(%s)", parts[1]), RawTarget: parts[2]}, true, ""
		}
	case "PROCESS-NAME":
		if len(parts) >= 3 && parts[1] != "" {
			return convertedRule{Condition: fmt.Sprintf("pname(%s)", parts[1]), RawTarget: parts[2]}, true, ""
		}
	case "RULE-SET":
		return convertedRule{}, false, fmt.Sprintf("已跳过外链规则集: %s", line)
	}
	return convertedRule{}, false, fmt.Sprintf("暂不支持的规则类型: %s", kind)
}

// =====================================================================
// 1. Clash / Mihomo YAML Parser (Zero-dependency Go stdlib)
// =====================================================================

func parseClashYAMLToExternal(raw string) (parsedExternalConfig, error) {
	out := parsedExternalConfig{Format: "clash"}

	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	section := ""
	var sectionLines = map[string][]string{}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := countLeadingSpaces(line)
		if indent == 0 && strings.Contains(trimmed, ":") && !strings.HasPrefix(trimmed, "-") {
			k, _, _ := strings.Cut(trimmed, ":")
			section = strings.TrimSpace(k)
			continue
		}
		if section != "" {
			sectionLines[section] = append(sectionLines[section], line)
		}
	}

	// 1) proxy-providers -> subscriptions
	parseClashProviders(sectionLines["proxy-providers"], &out)

	// 2) proxies -> nodes
	proxyMaps := parseYAMLObjectList(sectionLines["proxies"])
	for _, pm := range proxyMaps {
		node, ok, warn := clashProxyMapToNode(pm)
		if ok {
			out.Nodes = append(out.Nodes, node)
		} else {
			out.SkippedNodes++
			if warn != "" && len(out.Warnings) < 12 {
				out.Warnings = append(out.Warnings, warn)
			}
		}
	}

	// 3) proxy-groups -> groups
	groupMaps := parseYAMLObjectList(sectionLines["proxy-groups"])
	for _, gm := range groupMaps {
		name := yamlStr(gm, "name")
		if name == "" {
			continue
		}
		gType := strings.ToLower(yamlStr(gm, "type"))
		policy := "min_moving_avg"
		switch gType {
		case "load-balance":
			policy = "random"
		case "select":
			policy = "min_moving_avg"
		case "url-test", "fallback":
			policy = "min_moving_avg"
		}
		out.Groups = append(out.Groups, convertedGroup{
			RawName:    name,
			Policy:     policy,
			MemberRefs: yamlStrSlice(gm, "proxies"),
			UseSubs:    yamlStrSlice(gm, "use"),
			Filter:     yamlStr(gm, "filter"),
		})
	}

	// 4) rules -> routing
	skippedRuleSet := 0
	for _, rl := range sectionLines["rules"] {
		trimmed := strings.TrimSpace(rl)
		if !strings.HasPrefix(trimmed, "-") {
			continue
		}
		ruleText := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
		ruleText = unquoteYAML(ruleText)
		if r, ok, warn := translateCommaRuleToDae(ruleText); ok {
			out.Rules = append(out.Rules, r)
		} else if warn != "" {
			out.SkippedRules++
			if strings.Contains(warn, "外链规则集") {
				skippedRuleSet++
			}
		}
	}
	if skippedRuleSet > 0 {
		out.Warnings = append(out.Warnings, fmt.Sprintf("已跳过 %d 条 Clash 外链 RULE-SET 规则（建议在 dae 分流规则中改用 geosite/geoip 替代）", skippedRuleSet))
	}

	return out, nil
}

func countLeadingSpaces(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func unquoteYAML(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"') {
			return s[1 : len(s)-1]
		}
	}
	// Strip trailing inline comment when not inside quotes
	if idx := strings.Index(s, " #"); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	return s
}

func parseClashProviders(lines []string, out *parsedExternalConfig) {
	if len(lines) == 0 {
		return
	}
	minIndent := -1
	curTag := ""
	for _, l := range lines {
		indent := countLeadingSpaces(l)
		trimmed := strings.TrimSpace(l)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if minIndent == -1 {
			minIndent = indent
		}
		if indent == minIndent && strings.HasSuffix(trimmed, ":") {
			curTag = strings.TrimSuffix(trimmed, ":")
			continue
		}
		if curTag != "" && indent > minIndent {
			if k, v, ok := strings.Cut(trimmed, ":"); ok {
				if strings.TrimSpace(k) == "url" {
					u := unquoteYAML(v)
					if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
						out.Subscriptions = append(out.Subscriptions, convertedSubItem{
							RawTag: curTag,
							URL:    u,
						})
					}
				}
			}
		}
	}
}

// parseYAMLObjectList parses both block YAML lists (`- name: x\n  type: ss`) and flow maps (`- {name: x, type: ss}`).
func parseYAMLObjectList(lines []string) []map[string]any {
	var items []map[string]any
	if len(lines) == 0 {
		return items
	}

	var cur map[string]any
	itemIndent := -1
	subKey := ""
	subIndent := -1
	inSubList := false

	flush := func() {
		if cur != nil && len(cur) > 0 {
			items = append(items, cur)
		}
		cur = nil
		subKey = ""
		subIndent = -1
		inSubList = false
	}

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := countLeadingSpaces(rawLine)

		// Start of a new list element (`- ...`) at the top item indent
		if strings.HasPrefix(trimmed, "-") && (itemIndent == -1 || indent <= itemIndent) {
			flush()
			itemIndent = indent
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))

			// Flow-style object: - { name: ..., type: ... }
			if strings.HasPrefix(rest, "{") {
				if m := parseYAMLFlowMap(rest); len(m) > 0 {
					items = append(items, m)
				}
				continue
			}

			cur = make(map[string]any)
			if k, v, ok := strings.Cut(rest, ":"); ok {
				key := strings.TrimSpace(k)
				val := strings.TrimSpace(v)
				if val == "" {
					subKey = key
					subIndent = indent + 2
				} else {
					cur[key] = parseYAMLValue(val)
				}
			}
			continue
		}

		if cur == nil {
			continue
		}

		// Nested list item under subKey (e.g. proxies: \n - HK01)
		if subKey != "" && strings.HasPrefix(trimmed, "-") && indent >= itemIndent+1 {
			inSubList = true
			elem := unquoteYAML(strings.TrimSpace(strings.TrimPrefix(trimmed, "-")))
			arr, _ := cur[subKey].([]string)
			arr = append(arr, elem)
			cur[subKey] = arr
			continue
		}

		// Nested map key under subKey (e.g. ws-opts:\n  path: /ws)
		if subKey != "" && !inSubList && indent > subIndent {
			if k, v, ok := strings.Cut(trimmed, ":"); ok {
				nk := strings.TrimSpace(k)
				nv := strings.TrimSpace(v)
				m, _ := cur[subKey].(map[string]any)
				if m == nil {
					m = make(map[string]any)
				}
				if nv != "" {
					m[nk] = parseYAMLValue(nv)
				}
				cur[subKey] = m
			}
			continue
		}

		// Direct key-value inside current object
		if k, v, ok := strings.Cut(trimmed, ":"); ok {
			key := strings.TrimSpace(k)
			val := strings.TrimSpace(v)
			subKey = ""
			inSubList = false
			if val == "" {
				subKey = key
				subIndent = indent
			} else if strings.HasPrefix(val, "{") {
				cur[key] = parseYAMLFlowMap(val)
			} else if strings.HasPrefix(val, "[") {
				cur[key] = parseYAMLFlowList(val)
			} else {
				cur[key] = parseYAMLValue(val)
			}
		}
	}
	flush()
	return items
}

func parseYAMLValue(raw string) any {
	v := unquoteYAML(raw)
	if v == "true" || v == "True" || v == "TRUE" {
		return true
	}
	if v == "false" || v == "False" || v == "FALSE" {
		return false
	}
	return v
}

func parseYAMLFlowList(raw string) []string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[")
	if idx := strings.LastIndex(s, "]"); idx >= 0 {
		s = s[:idx]
	}
	var out []string
	for _, p := range splitFlowTopLevel(s, ',') {
		v := unquoteYAML(p)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func parseYAMLFlowMap(raw string) map[string]any {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "{")
	if idx := strings.LastIndex(s, "}"); idx >= 0 {
		s = s[:idx]
	}
	res := make(map[string]any)
	for _, part := range splitFlowTopLevel(s, ',') {
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		key := unquoteYAML(k)
		val := strings.TrimSpace(v)
		if strings.HasPrefix(val, "{") {
			res[key] = parseYAMLFlowMap(val)
		} else if strings.HasPrefix(val, "[") {
			res[key] = parseYAMLFlowList(val)
		} else {
			res[key] = parseYAMLValue(val)
		}
	}
	return res
}

func splitFlowTopLevel(s string, sep rune) []string {
	var parts []string
	var buf strings.Builder
	depth := 0
	var quote rune
	for _, r := range s {
		if quote != 0 {
			buf.WriteRune(r)
			if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '\'', '"':
			quote = r
			buf.WriteRune(r)
		case '{', '[':
			depth++
			buf.WriteRune(r)
		case '}', ']':
			if depth > 0 {
				depth--
			}
			buf.WriteRune(r)
		case sep:
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(buf.String()))
				buf.Reset()
			} else {
				buf.WriteRune(r)
			}
		default:
			buf.WriteRune(r)
		}
	}
	if tail := strings.TrimSpace(buf.String()); tail != "" {
		parts = append(parts, tail)
	}
	return parts
}

func yamlStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch tv := v.(type) {
			case string:
				if strings.TrimSpace(tv) != "" {
					return strings.TrimSpace(tv)
				}
			case float64:
				return strconv.FormatInt(int64(tv), 10)
			case int:
				return strconv.Itoa(tv)
			case bool:
				return strconv.FormatBool(tv)
			}
		}
	}
	return ""
}

func yamlInt(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch tv := v.(type) {
			case int:
				return tv
			case float64:
				return int(tv)
			case string:
				if n, err := strconv.Atoi(strings.TrimSpace(tv)); err == nil {
					return n
				}
			}
		}
	}
	return 0
}

func yamlBool(m map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			switch tv := v.(type) {
			case bool:
				return tv
			case string:
				return strings.EqualFold(strings.TrimSpace(tv), "true") || strings.TrimSpace(tv) == "1"
			}
		}
	}
	return false
}

func yamlMap(m map[string]any, key string) map[string]any {
	if v, ok := m[key]; ok {
		if sub, ok2 := v.(map[string]any); ok2 {
			return sub
		}
	}
	return nil
}

func yamlStrSlice(m map[string]any, key string) []string {
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch tv := v.(type) {
	case []string:
		return tv
	case []any:
		out := make([]string, 0, len(tv))
		for _, item := range tv {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		if strings.TrimSpace(tv) != "" {
			return []string{strings.TrimSpace(tv)}
		}
	}
	return nil
}

func clashProxyMapToNode(m map[string]any) (convertedProxyNode, bool, string) {
	name := yamlStr(m, "name")
	ptype := strings.ToLower(yamlStr(m, "type"))
	server := yamlStr(m, "server")
	port := yamlInt(m, "port")
	if server == "" || port <= 0 {
		return convertedProxyNode{}, false, fmt.Sprintf("跳过无效节点 %q（缺少服务器或端口）", name)
	}

	wsOpts := yamlMap(m, "ws-opts")
	grpcOpts := yamlMap(m, "grpc-opts")
	realityOpts := yamlMap(m, "reality-opts")
	wsPath := yamlStr(wsOpts, "path")
	wsHost := ""
	if wsOpts != nil {
		if hdr := yamlMap(wsOpts, "headers"); hdr != nil {
			wsHost = yamlStr(hdr, "Host", "host")
		}
	}
	grpcSvc := yamlStr(grpcOpts, "grpc-service-name")
	network := strings.ToLower(yamlStr(m, "network"))
	sni := yamlStr(m, "servername", "sni")
	insecure := yamlBool(m, "skip-cert-verify")

	var uri string
	switch ptype {
	case "ss", "shadowsocks":
		uri = buildShadowsocksURI(name, server, port, yamlStr(m, "cipher"), yamlStr(m, "password"))
	case "vmess":
		uri = buildVMessURI(name, server, port, yamlStr(m, "uuid"), yamlInt(m, "alterId"), yamlStr(m, "cipher"), network, wsPath, wsHost, grpcSvc, yamlBool(m, "tls"), sni)
	case "vless":
		sec := ""
		pbk := yamlStr(realityOpts, "public-key")
		sid := yamlStr(realityOpts, "short-id")
		if pbk != "" {
			sec = "reality"
		} else if yamlBool(m, "tls") {
			sec = "tls"
		}
		uri = buildVLESSURI(name, server, port, yamlStr(m, "uuid"), yamlStr(m, "flow"), network, wsPath, wsHost, grpcSvc, sec, sni, yamlStr(m, "client-fingerprint"), pbk, sid, insecure)
	case "trojan":
		uri = buildTrojanURI(name, server, port, yamlStr(m, "password"), sni, network, wsPath, wsHost, grpcSvc, insecure)
	case "hysteria2", "hy2":
		uri = buildHysteria2URI(name, server, port, yamlStr(m, "password"), sni, yamlStr(m, "obfs"), yamlStr(m, "obfs-password"), insecure)
	case "tuic":
		alpn := strings.Join(yamlStrSlice(m, "alpn"), ",")
		uri = buildTUICURI(name, server, port, yamlStr(m, "uuid"), yamlStr(m, "password"), sni, yamlStr(m, "congestion-controller"), alpn, insecure)
	case "socks5":
		uri = buildBasicProxyURI("socks5", name, server, port, yamlStr(m, "username"), yamlStr(m, "password"))
	case "http":
		uri = buildBasicProxyURI("http", name, server, port, yamlStr(m, "username"), yamlStr(m, "password"))
	default:
		return convertedProxyNode{}, false, fmt.Sprintf("节点 %q 使用了暂不支持自动转换的协议 %q", name, ptype)
	}

	if uri == "" {
		return convertedProxyNode{}, false, fmt.Sprintf("节点 %q (%s) 缺少必要鉴权字段，已跳过", name, ptype)
	}
	return convertedProxyNode{RawName: name, URI: uri, Proto: ptype}, true, ""
}

// =====================================================================
// 2. sing-box JSON Parser
// =====================================================================

func parseSingBoxJSONToExternal(raw string) (parsedExternalConfig, error) {
	out := parsedExternalConfig{Format: "singbox"}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return out, fmt.Errorf("sing-box JSON 解析失败: %v", err)
	}

	outs, _ := doc["outbounds"].([]any)
	for _, item := range outs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		typ := strings.ToLower(yamlStr(m, "type"))
		tag := yamlStr(m, "tag")
		switch typ {
		case "direct", "block", "dns":
			continue
		case "selector", "urltest":
			pol := "min_moving_avg"
			out.Groups = append(out.Groups, convertedGroup{
				RawName:    tag,
				Policy:     pol,
				MemberRefs: yamlStrSlice(m, "outbounds"),
			})
			continue
		}

		server := yamlStr(m, "server")
		port := yamlInt(m, "server_port")
		tlsObj := yamlMap(m, "tls")
		tlsEnabled := yamlBool(tlsObj, "enabled")
		sni := yamlStr(tlsObj, "server_name")
		insecure := yamlBool(tlsObj, "insecure")
		fp := yamlStr(yamlMap(tlsObj, "utls"), "fingerprint")
		realityObj := yamlMap(tlsObj, "reality")
		pbk := yamlStr(realityObj, "public_key")
		sid := yamlStr(realityObj, "short_id")

		trObj := yamlMap(m, "transport")
		netType := strings.ToLower(yamlStr(trObj, "type"))
		wsPath := yamlStr(trObj, "path")
		wsHost := yamlStr(yamlMap(trObj, "headers"), "Host", "host")
		grpcSvc := yamlStr(trObj, "service_name")

		var uri string
		switch typ {
		case "shadowsocks":
			uri = buildShadowsocksURI(tag, server, port, yamlStr(m, "method"), yamlStr(m, "password"))
		case "vmess":
			uri = buildVMessURI(tag, server, port, yamlStr(m, "uuid"), yamlInt(m, "alter_id"), yamlStr(m, "security"), netType, wsPath, wsHost, grpcSvc, tlsEnabled, sni)
		case "vless":
			sec := ""
			if pbk != "" {
				sec = "reality"
			} else if tlsEnabled {
				sec = "tls"
			}
			uri = buildVLESSURI(tag, server, port, yamlStr(m, "uuid"), yamlStr(m, "flow"), netType, wsPath, wsHost, grpcSvc, sec, sni, fp, pbk, sid, insecure)
		case "trojan":
			uri = buildTrojanURI(tag, server, port, yamlStr(m, "password"), sni, netType, wsPath, wsHost, grpcSvc, insecure)
		case "hysteria2":
			obfsObj := yamlMap(m, "obfs")
			uri = buildHysteria2URI(tag, server, port, yamlStr(m, "password"), sni, yamlStr(obfsObj, "type"), yamlStr(obfsObj, "password"), insecure)
		case "tuic":
			alpn := strings.Join(yamlStrSlice(tlsObj, "alpn"), ",")
			uri = buildTUICURI(tag, server, port, yamlStr(m, "uuid"), yamlStr(m, "password"), sni, yamlStr(m, "congestion_control"), alpn, insecure)
		case "socks":
			uri = buildBasicProxyURI("socks5", tag, server, port, yamlStr(m, "username"), yamlStr(m, "password"))
		case "http":
			uri = buildBasicProxyURI("http", tag, server, port, yamlStr(m, "username"), yamlStr(m, "password"))
		default:
			out.SkippedNodes++
			if len(out.Warnings) < 12 {
				out.Warnings = append(out.Warnings, fmt.Sprintf("sing-box 出站 %q (type=%s) 暂不支持自动转换，已跳过", tag, typ))
			}
			continue
		}
		if uri != "" {
			out.Nodes = append(out.Nodes, convertedProxyNode{RawName: tag, URI: uri, Proto: typ})
		} else {
			out.SkippedNodes++
		}
	}

	// Route rules
	if routeObj := yamlMap(doc, "route"); routeObj != nil {
		if rules, ok := routeObj["rules"].([]any); ok {
			for _, ri := range rules {
				rm, ok := ri.(map[string]any)
				if !ok {
					continue
				}
				target := yamlStr(rm, "outbound")
				if target == "" || strings.EqualFold(target, "dns-out") || strings.EqualFold(target, "dns") {
					continue
				}
				var clauses []string
				if doms := yamlStrSlice(rm, "domain"); len(doms) > 0 {
					var args []string
					for _, d := range doms {
						args = append(args, "full: "+d)
					}
					clauses = append(clauses, "domain("+strings.Join(args, ", ")+")")
				}
				if sufs := yamlStrSlice(rm, "domain_suffix"); len(sufs) > 0 {
					var args []string
					for _, d := range sufs {
						args = append(args, "suffix: "+strings.TrimPrefix(d, "."))
					}
					clauses = append(clauses, "domain("+strings.Join(args, ", ")+")")
				}
				if kws := yamlStrSlice(rm, "domain_keyword"); len(kws) > 0 {
					var args []string
					for _, d := range kws {
						args = append(args, "keyword: "+d)
					}
					clauses = append(clauses, "domain("+strings.Join(args, ", ")+")")
				}
				if gs := yamlStrSlice(rm, "geosite"); len(gs) > 0 {
					var args []string
					for _, g := range gs {
						args = append(args, "geosite:"+strings.ToLower(g))
					}
					clauses = append(clauses, "domain("+strings.Join(args, ", ")+")")
				}
				if gi := yamlStrSlice(rm, "geoip"); len(gi) > 0 {
					var args []string
					for _, g := range gi {
						args = append(args, "geoip:"+strings.ToLower(g))
					}
					clauses = append(clauses, "dip("+strings.Join(args, ", ")+")")
				}
				if cidrs := yamlStrSlice(rm, "ip_cidr"); len(cidrs) > 0 {
					var args []string
					for _, c := range cidrs {
						if strings.Contains(c, ":") {
							args = append(args, "'"+c+"'")
						} else {
							args = append(args, c)
						}
					}
					clauses = append(clauses, "dip("+strings.Join(args, ", ")+")")
				}
				if scidrs := yamlStrSlice(rm, "source_ip_cidr"); len(scidrs) > 0 {
					clauses = append(clauses, "sip("+strings.Join(scidrs, ", ")+")")
				}
				if pnames := yamlStrSlice(rm, "process_name"); len(pnames) > 0 {
					clauses = append(clauses, "pname("+strings.Join(pnames, ", ")+")")
				}
				if len(clauses) > 0 {
					out.Rules = append(out.Rules, convertedRule{
						Condition: strings.Join(clauses, " && "),
						RawTarget: target,
					})
				} else {
					out.SkippedRules++
				}
			}
		}
		if fin := yamlStr(routeObj, "final"); fin != "" {
			out.Rules = append(out.Rules, convertedRule{RawTarget: fin, IsFinal: true})
		}
	}

	return out, nil
}

// =====================================================================
// 3. V2Ray / Xray / v2rayN JSON Parser
// =====================================================================

func parseV2RayJSONToExternal(raw string) (parsedExternalConfig, error) {
	out := parsedExternalConfig{Format: "v2ray"}
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return out, fmt.Errorf("V2Ray/Xray JSON 解析失败: %v", err)
	}

	outs, _ := doc["outbounds"].([]any)
	for i, item := range outs {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		proto := strings.ToLower(yamlStr(m, "protocol"))
		tag := yamlStr(m, "tag")
		if tag == "" {
			tag = fmt.Sprintf("xray_%d", i+1)
		}
		if proto == "freedom" || proto == "blackhole" || proto == "dns" {
			continue
		}
		settings := yamlMap(m, "settings")
		stream := yamlMap(m, "streamSettings")
		netType := strings.ToLower(yamlStr(stream, "network"))
		security := strings.ToLower(yamlStr(stream, "security"))
		tlsSet := yamlMap(stream, "tlsSettings")
		realitySet := yamlMap(stream, "realitySettings")
		sni := yamlStr(tlsSet, "serverName")
		if sni == "" {
			sni = yamlStr(realitySet, "serverName")
		}
		insecure := yamlBool(tlsSet, "allowInsecure")
		fp := yamlStr(tlsSet, "fingerprint")
		if fp == "" {
			fp = yamlStr(realitySet, "fingerprint")
		}
		pbk := yamlStr(realitySet, "publicKey")
		sid := yamlStr(realitySet, "shortId")

		wsSet := yamlMap(stream, "wsSettings")
		wsPath := yamlStr(wsSet, "path")
		wsHost := yamlStr(yamlMap(wsSet, "headers"), "Host", "host")
		grpcSvc := yamlStr(yamlMap(stream, "grpcSettings"), "serviceName")

		var uri string
		switch proto {
		case "vless":
			if vnext, ok := settings["vnext"].([]any); ok && len(vnext) > 0 {
				if vn, ok := vnext[0].(map[string]any); ok {
					addr := yamlStr(vn, "address")
					port := yamlInt(vn, "port")
					if users, ok := vn["users"].([]any); ok && len(users) > 0 {
						if u, ok := users[0].(map[string]any); ok {
							uri = buildVLESSURI(tag, addr, port, yamlStr(u, "id"), yamlStr(u, "flow"), netType, wsPath, wsHost, grpcSvc, security, sni, fp, pbk, sid, insecure)
						}
					}
				}
			}
		case "vmess":
			if vnext, ok := settings["vnext"].([]any); ok && len(vnext) > 0 {
				if vn, ok := vnext[0].(map[string]any); ok {
					addr := yamlStr(vn, "address")
					port := yamlInt(vn, "port")
					if users, ok := vn["users"].([]any); ok && len(users) > 0 {
						if u, ok := users[0].(map[string]any); ok {
							uri = buildVMessURI(tag, addr, port, yamlStr(u, "id"), yamlInt(u, "alterId"), yamlStr(u, "security"), netType, wsPath, wsHost, grpcSvc, security == "tls", sni)
						}
					}
				}
			}
		case "trojan":
			if srvs, ok := settings["servers"].([]any); ok && len(srvs) > 0 {
				if sv, ok := srvs[0].(map[string]any); ok {
					uri = buildTrojanURI(tag, yamlStr(sv, "address"), yamlInt(sv, "port"), yamlStr(sv, "password"), sni, netType, wsPath, wsHost, grpcSvc, insecure)
				}
			}
		case "shadowsocks":
			if srvs, ok := settings["servers"].([]any); ok && len(srvs) > 0 {
				if sv, ok := srvs[0].(map[string]any); ok {
					uri = buildShadowsocksURI(tag, yamlStr(sv, "address"), yamlInt(sv, "port"), yamlStr(sv, "method"), yamlStr(sv, "password"))
				}
			}
		case "socks", "http":
			scheme := "socks5"
			if proto == "http" {
				scheme = "http"
			}
			if srvs, ok := settings["servers"].([]any); ok && len(srvs) > 0 {
				if sv, ok := srvs[0].(map[string]any); ok {
					var user, pass string
					if users, ok := sv["users"].([]any); ok && len(users) > 0 {
						if u, ok := users[0].(map[string]any); ok {
							user = yamlStr(u, "user")
							pass = yamlStr(u, "pass")
						}
					}
					uri = buildBasicProxyURI(scheme, tag, yamlStr(sv, "address"), yamlInt(sv, "port"), user, pass)
				}
			}
		default:
			out.SkippedNodes++
			continue
		}
		if uri != "" {
			out.Nodes = append(out.Nodes, convertedProxyNode{RawName: tag, URI: uri, Proto: proto})
		} else {
			out.SkippedNodes++
		}
	}

	// V2Ray routing.rules
	if routing := yamlMap(doc, "routing"); routing != nil {
		if rules, ok := routing["rules"].([]any); ok {
			for _, ri := range rules {
				rm, ok := ri.(map[string]any)
				if !ok {
					continue
				}
				target := yamlStr(rm, "outboundTag")
				if target == "" {
					continue
				}
				lowT := strings.ToLower(target)
				if lowT == "direct" || lowT == "freedom" {
					target = "direct"
				} else if lowT == "block" || lowT == "blackhole" {
					target = "block"
				}

				var clauses []string
				if doms := yamlStrSlice(rm, "domain"); len(doms) > 0 {
					var args []string
					for _, d := range doms {
						switch {
						case strings.HasPrefix(d, "geosite:"):
							args = append(args, "geosite:"+strings.ToLower(strings.TrimPrefix(d, "geosite:")))
						case strings.HasPrefix(d, "full:"):
							args = append(args, "full: "+strings.TrimPrefix(d, "full:"))
						case strings.HasPrefix(d, "domain:"):
							args = append(args, "suffix: "+strings.TrimPrefix(d, "domain:"))
						case strings.HasPrefix(d, "regexp:"):
							args = append(args, fmt.Sprintf("regex: '%s'", strings.TrimPrefix(d, "regexp:")))
						default:
							args = append(args, "keyword: "+d)
						}
					}
					clauses = append(clauses, "domain("+strings.Join(args, ", ")+")")
				}
				if ips := yamlStrSlice(rm, "ip"); len(ips) > 0 {
					var args []string
					for _, ip := range ips {
						if strings.HasPrefix(ip, "geoip:") {
							args = append(args, "geoip:"+strings.ToLower(strings.TrimPrefix(ip, "geoip:")))
						} else if strings.Contains(ip, ":") {
							args = append(args, "'"+ip+"'")
						} else {
							args = append(args, ip)
						}
					}
					clauses = append(clauses, "dip("+strings.Join(args, ", ")+")")
				}
				if p := yamlStr(rm, "port"); p != "" {
					clauses = append(clauses, "dport("+p+")")
				}
				if len(clauses) > 0 {
					out.Rules = append(out.Rules, convertedRule{
						Condition: strings.Join(clauses, " && "),
						RawTarget: target,
					})
				} else {
					out.SkippedRules++
				}
			}
		}
	}

	return out, nil
}

// =====================================================================
// 4. Surge / Shadowrocket / Loon INI Parser
// =====================================================================

func parseSurgeConfToExternal(raw string) (parsedExternalConfig, error) {
	out := parsedExternalConfig{Format: "surge"}
	section := ""

	for _, rawLine := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}

		switch section {
		case "proxy":
			name, rhs, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			name = strings.TrimSpace(name)
			rhs = strings.TrimSpace(rhs)
			parts := strings.Split(rhs, ",")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			if len(parts) < 3 {
				continue
			}
			ptype := strings.ToLower(parts[0])
			if ptype == "direct" || ptype == "reject" || ptype == "reject-tinygif" {
				continue
			}
			server := parts[1]
			port, _ := strconv.Atoi(parts[2])
			kv := parseSurgeKV(parts[3:])
			var uri string
			switch ptype {
			case "ss", "shadowsocks":
				uri = buildShadowsocksURI(name, server, port, kv["encrypt-method"], kv["password"])
			case "trojan":
				uri = buildTrojanURI(name, server, port, kv["password"], kv["sni"], "", kv["ws-path"], kv["ws-headers"], "", kv["skip-cert-verify"] == "true")
			case "vmess":
				netType := "tcp"
				if kv["ws"] == "true" {
					netType = "ws"
				}
				uri = buildVMessURI(name, server, port, kv["username"], 0, "auto", netType, kv["ws-path"], "", "", kv["tls"] == "true", kv["sni"])
			case "hysteria2", "hy2":
				uri = buildHysteria2URI(name, server, port, kv["password"], kv["sni"], kv["obfs"], kv["obfs-password"], kv["skip-cert-verify"] == "true")
			case "socks5", "socks5-tls":
				user, pass := "", ""
				if len(parts) >= 5 && !strings.Contains(parts[3], "=") {
					user, pass = parts[3], parts[4]
				}
				uri = buildBasicProxyURI("socks5", name, server, port, user, pass)
			case "http", "https":
				user, pass := "", ""
				if len(parts) >= 5 && !strings.Contains(parts[3], "=") {
					user, pass = parts[3], parts[4]
				}
				uri = buildBasicProxyURI("http", name, server, port, user, pass)
			default:
				out.SkippedNodes++
				continue
			}
			if uri != "" {
				out.Nodes = append(out.Nodes, convertedProxyNode{RawName: name, URI: uri, Proto: ptype})
			} else {
				out.SkippedNodes++
			}

		case "proxy group":
			name, rhs, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			parts := strings.Split(rhs, ",")
			if len(parts) < 2 {
				continue
			}
			gType := strings.ToLower(strings.TrimSpace(parts[0]))
			pol := "min_moving_avg"
			if gType == "load-balance" {
				pol = "random"
			}
			var members []string
			for _, p := range parts[1:] {
				p = strings.TrimSpace(p)
				if p == "" || strings.Contains(p, "=") {
					continue
				}
				members = append(members, p)
			}
			out.Groups = append(out.Groups, convertedGroup{
				RawName:    strings.TrimSpace(name),
				Policy:     pol,
				MemberRefs: members,
			})

		case "rule":
			if r, ok, warn := translateCommaRuleToDae(line); ok {
				out.Rules = append(out.Rules, r)
			} else if warn != "" {
				out.SkippedRules++
			}
		}
	}

	return out, nil
}

func splitHostPortSafe(s string) (string, string) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[") {
		if idx := strings.LastIndex(s, "]:"); idx > 0 {
			return s[1:idx], s[idx+2:]
		}
		return strings.Trim(s, "[]"), ""
	}
	if idx := strings.LastIndex(s, ":"); idx > 0 {
		return s[:idx], s[idx+1:]
	}
	return s, ""
}

func parseSurgeKV(parts []string) map[string]string {
	m := make(map[string]string)
	for _, p := range parts {
		if k, v, ok := strings.Cut(p, "="); ok {
			m[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return m
}

// =====================================================================
// 5. Quantumult X CONF Parser
// =====================================================================

func parseQuantumultXToExternal(raw string) (parsedExternalConfig, error) {
	out := parsedExternalConfig{Format: "quantumultx"}
	section := ""
	subIdx := 0

	for _, rawLine := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}

		switch section {
		case "server_remote":
			parts := strings.Split(line, ",")
			u := strings.TrimSpace(parts[0])
			if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
				kv := parseSurgeKV(parts[1:])
				subIdx++
				tag := kv["tag"]
				if tag == "" {
					tag = fmt.Sprintf("qx_sub_%d", subIdx)
				}
				out.Subscriptions = append(out.Subscriptions, convertedSubItem{RawTag: tag, URL: u})
			}

		case "server_local":
			ptype, rhs, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			ptype = strings.ToLower(strings.TrimSpace(ptype))
			parts := strings.Split(rhs, ",")
			if len(parts) < 2 {
				continue
			}
			hostPort := strings.TrimSpace(parts[0])
			server, portStr := splitHostPortSafe(hostPort)
			port, _ := strconv.Atoi(portStr)
			kv := parseSurgeKV(parts[1:])
			name := kv["tag"]
			if name == "" {
				name = server
			}
			var uri string
			switch ptype {
			case "shadowsocks":
				uri = buildShadowsocksURI(name, server, port, kv["method"], kv["password"])
			case "vmess":
				netType := "tcp"
				tls := false
				if strings.Contains(kv["obfs"], "ws") {
					netType = "ws"
				}
				if strings.Contains(kv["obfs"], "tls") || kv["obfs"] == "wss" {
					tls = true
				}
				uri = buildVMessURI(name, server, port, kv["password"], 0, kv["method"], netType, kv["obfs-uri"], kv["obfs-host"], "", tls, kv["obfs-host"])
			case "trojan":
				uri = buildTrojanURI(name, server, port, kv["password"], kv["tls-host"], "", "", "", "", kv["tls-verification"] == "false")
			case "vless":
				sec := ""
				if kv["obfs"] == "over-tls" || kv["obfs"] == "wss" {
					sec = "tls"
				}
				netType := "tcp"
				if kv["obfs"] == "ws" || kv["obfs"] == "wss" {
					netType = "ws"
				}
				uri = buildVLESSURI(name, server, port, kv["password"], "", netType, kv["obfs-uri"], kv["obfs-host"], "", sec, kv["obfs-host"], "", "", "", false)
			case "http", "socks5":
				uri = buildBasicProxyURI(ptype, name, server, port, kv["username"], kv["password"])
			default:
				out.SkippedNodes++
				continue
			}
			if uri != "" {
				out.Nodes = append(out.Nodes, convertedProxyNode{RawName: name, URI: uri, Proto: ptype})
			} else {
				out.SkippedNodes++
			}

		case "filter_local":
			if r, ok, warn := translateCommaRuleToDae(line); ok {
				out.Rules = append(out.Rules, r)
			} else if warn != "" {
				out.SkippedRules++
			}
		}
	}

	return out, nil
}

// =====================================================================
// 6. URI List / Base64 Subscription Parser
// =====================================================================

func parseURIListToExternal(raw string) (parsedExternalConfig, error) {
	out := parsedExternalConfig{Format: "uri_list"}
	text := strings.TrimSpace(raw)
	if !looksLikeURIList(text) {
		if dec, err := base64DecodeString(text); err == nil && len(dec) > 0 {
			text = string(dec)
		}
	}

	idx := 0
	for _, rawLine := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l := strings.TrimSpace(rawLine)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if !uriSchemeLine.MatchString(l) {
			continue
		}
		idx++
		name := fmt.Sprintf("node_%d", idx)
		if hashIdx := strings.LastIndex(l, "#"); hashIdx > 0 && hashIdx < len(l)-1 {
			if unesc, err := url.QueryUnescape(l[hashIdx+1:]); err == nil && strings.TrimSpace(unesc) != "" {
				name = strings.TrimSpace(unesc)
			}
		}
		proto, _, _ := strings.Cut(l, "://")
		out.Nodes = append(out.Nodes, convertedProxyNode{
			RawName: name,
			URI:     l,
			Proto:   strings.ToLower(proto),
		})
	}
	return out, nil
}
