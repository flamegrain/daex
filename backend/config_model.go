package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type DnsUpstreamItem struct {
	Tag     string `json:"tag"`
	Address string `json:"address"`
}

type DnsRequestRule struct {
	Condition string `json:"condition"`
	Target    string `json:"target"`
}

type DnsConfig struct {
	Bind             string            `json:"bind,omitempty"`
	IpVersionPrefer  int               `json:"ipVersionPrefer"`
	FixedDomainTTL   int               `json:"fixedDomainTTL"`
	OptimisticCache  bool              `json:"optimisticCache"`
	Upstreams        []DnsUpstreamItem `json:"upstreams"`
	RequestRules     []DnsRequestRule  `json:"requestRules"`
	Fallback         string            `json:"fallback"`
	ResponseRules    []DnsRequestRule  `json:"responseRules"`
	ResponseFallback string            `json:"responseFallback"`
	RawExtraLines    []string          `json:"rawExtraLines,omitempty"`
}

// DaeConfigModel represents parsed sections of a dae configuration file with lossless preservation.
type DaeConfigModel struct {
	Globals       map[string]string `json:"globals"`
	Subscriptions []ConfigSubItem   `json:"subscriptions"`
	Nodes         []ConfigNodeItem  `json:"nodes"`
	Dns           DnsConfig         `json:"dns"`
	Groups        []ConfigGroupItem `json:"groups"`
	RoutingRules  []ConfigRouteRule `json:"routingRules"`
	IncludeLines  []string          `json:"includeLines,omitempty"`
	RawDnsBlock   string            `json:"rawDnsBlock"`
	RawOtherLines []string          `json:"rawOtherLines"`
}

type ConfigSubItem struct {
	Tag string `json:"tag"`
	URL string `json:"url"`
}

type ConfigNodeItem struct {
	Key      string `json:"key"`
	URL      string `json:"url"`
	Protocol string `json:"protocol"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Port     string `json:"port"`
}

type ConfigGroupItem struct {
	Name          string            `json:"name"`
	Policy        string            `json:"policy"`
	Filters       []string          `json:"filters"`
	ExtraSettings map[string]string `json:"extraSettings,omitempty"`
}

type ConfigRouteRule struct {
	Condition string `json:"condition"`
	Target    string `json:"target"`
	Disabled  bool   `json:"disabled,omitempty"`
	Comment   string `json:"comment,omitempty"`
}

func extractInlineComment(s string) (code string, comment string) {
	inSingle := false
	inDouble := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if ch == '#' && !inSingle && !inDouble {
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
		}
	}
	return strings.TrimSpace(s), ""
}

func parseDaeConfigToModel(text string) DaeConfigModel {
	model := DaeConfigModel{
		Globals:       make(map[string]string),
		Subscriptions: []ConfigSubItem{},
		Nodes:         []ConfigNodeItem{},
		Groups:        []ConfigGroupItem{},
		RoutingRules:  []ConfigRouteRule{},
		IncludeLines:  []string{},
		RawOtherLines: []string{},
	}

	lines := strings.Split(text, "\n")
	currentSection := ""
	currentGroup := (*ConfigGroupItem)(nil)
	var dnsLines []string
	var routingBuf []string
	var routingComment string
	dnsDepth := 0
	unknownDepth := 0

	for _, rawLine := range lines {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" {
			continue
		}

		// Preserve unknown top-level blocks (e.g. custom blocks) verbatim
		if unknownDepth > 0 {
			model.RawOtherLines = append(model.RawOtherLines, rawLine)
			unknownDepth += strings.Count(rawLine, "{") - strings.Count(rawLine, "}")
			if unknownDepth < 0 {
				unknownDepth = 0
			}
			continue
		}

		if strings.HasPrefix(trimmed, "#") {
			// Support per-rule disable/enable persistence inside routing {}
			if currentSection == "routing" {
				lower := strings.ToLower(trimmed)
				if strings.HasPrefix(lower, "# [disabled]") || strings.HasPrefix(lower, "#[disabled]") {
					rest := trimmed
					if idx := strings.Index(lower, "[disabled]"); idx != -1 {
						rest = strings.TrimSpace(trimmed[idx+len("[disabled]"):])
					}
					restCode, restComment := extractInlineComment(rest)
					if cond, target, ok := strings.Cut(restCode, "->"); ok {
						model.RoutingRules = append(model.RoutingRules, ConfigRouteRule{
							Condition: strings.TrimSpace(cond),
							Target:    strings.TrimSpace(target),
							Disabled:  true,
							Comment:   restComment,
						})
					} else if strings.HasPrefix(restCode, "fallback:") {
						target := strings.TrimSpace(strings.TrimPrefix(restCode, "fallback:"))
						model.RoutingRules = append(model.RoutingRules, ConfigRouteRule{
							Condition: "fallback",
							Target:    target,
							Disabled:  true,
							Comment:   restComment,
						})
					}
				}
			}
			continue
		}

		if currentSection == "dns" {
			dnsLines = append(dnsLines, rawLine)
			if strings.Contains(rawLine, "{") {
				dnsDepth += strings.Count(rawLine, "{")
			}
			if strings.Contains(rawLine, "}") {
				dnsDepth -= strings.Count(rawLine, "}")
				if dnsDepth <= 0 {
					currentSection = ""
					dnsDepth = 0
				}
			}
			continue
		}

		// Section headers
		if strings.HasSuffix(trimmed, "{") {
			secName := strings.TrimSpace(strings.TrimSuffix(trimmed, "{"))
			switch secName {
			case "global", "subscription", "node", "group", "routing", "include":
				currentSection = secName
				continue
			case "dns":
				currentSection = "dns"
				dnsLines = append(dnsLines, rawLine)
				dnsDepth = 1
				continue
			default:
				if currentSection == "group" {
					currentGroup = &ConfigGroupItem{
						Name: secName,
					}
					continue
				}
				if currentSection == "" {
					model.RawOtherLines = append(model.RawOtherLines, rawLine)
					unknownDepth = strings.Count(rawLine, "{") - strings.Count(rawLine, "}")
					continue
				}
			}
		}

		if trimmed == "}" {
			if currentSection == "group" && currentGroup != nil {
				model.Groups = append(model.Groups, *currentGroup)
				currentGroup = nil
				continue
			} else {
				currentSection = ""
				routingBuf = nil
				routingComment = ""
				continue
			}
		}

		switch currentSection {
		case "include":
			cleanLine := stripInlineComment(trimmed)
			if cleanLine != "" {
				model.IncludeLines = append(model.IncludeLines, cleanLine)
			}
		case "global":
			cleanLine := stripInlineComment(trimmed)
			if k, v, ok := strings.Cut(cleanLine, ":"); ok {
				k = strings.TrimSpace(k)
				v = strings.Trim(strings.TrimSpace(v), "',\"")
				model.Globals[k] = v
			}
		case "subscription":
			cleanLine := stripInlineComment(trimmed)
			if strings.Contains(cleanLine, "://") {
				schemeIdx := strings.Index(cleanLine, "://")
				beforeScheme := cleanLine[:schemeIdx]
				var k, v string
				if colonIdx := strings.Index(beforeScheme, ":"); colonIdx != -1 {
					k = strings.TrimSpace(beforeScheme[:colonIdx])
					v = strings.Trim(strings.TrimSpace(cleanLine[colonIdx+1:]), "',\"")
				} else {
					v = strings.Trim(cleanLine, "',\"")
					k = fmt.Sprintf("sub_%d", len(model.Subscriptions)+1)
				}
				model.Subscriptions = append(model.Subscriptions, ConfigSubItem{
					Tag: k,
					URL: v,
				})
			}
		case "node":
			cleanLine := stripInlineComment(trimmed)
			if strings.Contains(cleanLine, "://") || strings.Contains(cleanLine, "->") {
				var k, v string
				if strings.Contains(cleanLine, "://") {
					schemeIdx := strings.Index(cleanLine, "://")
					beforeScheme := cleanLine[:schemeIdx]
					if colonIdx := strings.Index(beforeScheme, ":"); colonIdx != -1 {
						k = strings.TrimSpace(beforeScheme[:colonIdx])
						v = strings.Trim(strings.TrimSpace(cleanLine[colonIdx+1:]), "',\"")
					} else {
						v = strings.Trim(cleanLine, "',\"")
						k = fmt.Sprintf("node_%d", len(model.Nodes)+1)
					}
				} else if colonIdx := strings.Index(cleanLine, ":"); colonIdx != -1 {
					// Chain node syntax: e.g. my_chain: 'hk_01 -> us_02' or my_chain: 'chain: hk_01 -> us_02'
					k = strings.TrimSpace(cleanLine[:colonIdx])
					v = strings.Trim(strings.TrimSpace(cleanLine[colonIdx+1:]), "',\"")
				} else {
					v = strings.Trim(cleanLine, "',\"")
					k = fmt.Sprintf("chain_%d", len(model.Nodes)+1)
				}
				parsed := parseNodeURL(k, v)
				proto := parsed.Protocol
				if parsed.IsChain && (proto == "" || proto == "UNKNOWN") {
					proto = "CHAIN"
				}
				model.Nodes = append(model.Nodes, ConfigNodeItem{
					Key:      k,
					URL:      v,
					Protocol: proto,
					Name:     parsed.Name,
					Address:  parsed.Address,
					Port:     parsed.Port,
				})
			}
		case "dns":
			dnsLines = append(dnsLines, rawLine)
		case "group":
			if currentGroup == nil {
				// Support single-line group blocks like: proxy { policy: min_moving_avg }
				cleanLine := stripInlineComment(trimmed)
				if openIdx := strings.Index(cleanLine, "{"); openIdx > 0 && strings.HasSuffix(cleanLine, "}") {
					gName := strings.TrimSpace(cleanLine[:openIdx])
					inner := strings.TrimSpace(cleanLine[openIdx+1 : len(cleanLine)-1])
					g := ConfigGroupItem{Name: gName}
					for _, stmt := range strings.Split(inner, ";") {
						stmt = strings.TrimSpace(stmt)
						if k, v, ok := strings.Cut(stmt, ":"); ok {
							k = strings.TrimSpace(k)
							v = strings.TrimSpace(v)
							if k == "policy" {
								g.Policy = v
							} else if k == "filter" {
								g.Filters = append(g.Filters, v)
							} else if k != "" && v != "" {
								if g.ExtraSettings == nil {
									g.ExtraSettings = make(map[string]string)
								}
								g.ExtraSettings[k] = strings.Trim(v, "',\"")
							}
						}
					}
					if g.Name != "" {
						model.Groups = append(model.Groups, g)
					}
				}
			} else {
				cleanLine := stripInlineComment(trimmed)
				if k, v, ok := strings.Cut(cleanLine, ":"); ok {
					k = strings.TrimSpace(k)
					v = strings.TrimSpace(v)
					if k == "policy" {
						currentGroup.Policy = v
					} else if k == "filter" {
						currentGroup.Filters = append(currentGroup.Filters, v)
					} else if k != "" && v != "" {
						if currentGroup.ExtraSettings == nil {
							currentGroup.ExtraSettings = make(map[string]string)
						}
						currentGroup.ExtraSettings[k] = strings.Trim(v, "',\"")
					}
				}
			}
		case "routing":
			cleanLine, cmt := extractInlineComment(trimmed)
			if cleanLine == "" {
				continue
			}
			if cmt != "" && routingComment == "" {
				routingComment = cmt
			}
			if len(routingBuf) == 0 && strings.HasPrefix(cleanLine, "fallback:") {
				target := strings.TrimSpace(strings.TrimPrefix(cleanLine, "fallback:"))
				model.RoutingRules = append(model.RoutingRules, ConfigRouteRule{
					Condition: "fallback",
					Target:    target,
					Comment:   routingComment,
				})
				routingComment = ""
				continue
			}
			routingBuf = append(routingBuf, cleanLine)
			joined := normalizeMultiLineRoutingStmt(routingBuf)
			if strings.Contains(joined, "->") && strings.Count(joined, "(") <= strings.Count(joined, ")") {
				if cond, target, ok := strings.Cut(joined, "->"); ok {
					model.RoutingRules = append(model.RoutingRules, ConfigRouteRule{
						Condition: strings.TrimSpace(cond),
						Target:    strings.TrimSpace(target),
						Comment:   routingComment,
					})
				}
				routingBuf = nil
				routingComment = ""
			}
		default:
			if trimmed != "" {
				model.RawOtherLines = append(model.RawOtherLines, rawLine)
			}
		}
	}

	model.RawDnsBlock = strings.Join(dnsLines, "\n")
	model.Dns = parseDnsBlock(dnsLines)
	return model
}

// normalizeMultiLineRoutingStmt joins multi-line dae routing rules (e.g. domain(\n a,\n b\n) -> group)
// into a clean, valid single-line dae expression.
func normalizeMultiLineRoutingStmt(parts []string) string {
	var sb strings.Builder
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if i > 0 {
			prev := sb.String()
			if !strings.HasSuffix(prev, "(") && !strings.HasPrefix(p, ")") && !strings.HasPrefix(p, ",") {
				sb.WriteByte(' ')
			}
		}
		sb.WriteString(p)
	}
	res := sb.String()
	res = strings.ReplaceAll(res, ", )", ")")
	res = strings.ReplaceAll(res, ",)", ")")
	return strings.TrimSpace(res)
}

func parseDnsBlock(lines []string) DnsConfig {
	cfg := DnsConfig{
		IpVersionPrefer: 4,
		Upstreams:       []DnsUpstreamItem{},
		RequestRules:    []DnsRequestRule{},
		ResponseRules:   []DnsRequestRule{},
		RawExtraLines:   []string{},
	}
	subSection := ""
	subDepth := 0
	var stmtBuf []string

	for i, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Skip outer "dns {" and final "}"
		if i == 0 && strings.HasPrefix(trimmed, "dns") && strings.HasSuffix(trimmed, "{") {
			continue
		}
		if i == len(lines)-1 && trimmed == "}" && subSection == "" {
			continue
		}

		if subSection == "extra" {
			cfg.RawExtraLines = append(cfg.RawExtraLines, raw)
			subDepth += strings.Count(raw, "{") - strings.Count(raw, "}")
			if subDepth <= 0 {
				subSection = ""
				subDepth = 0
			}
			continue
		}

		if strings.HasSuffix(trimmed, "{") {
			header := strings.TrimSpace(strings.TrimSuffix(trimmed, "{"))
			switch header {
			case "upstream":
				subSection = "upstream"
				continue
			case "routing":
				continue
			case "request":
				subSection = "request"
				stmtBuf = nil
				continue
			case "response":
				subSection = "response"
				stmtBuf = nil
				continue
			default:
				// Preserve unknown nested blocks (e.g., fixed_domain_ttl { ... }) losslessly
				subSection = "extra"
				subDepth = 1
				cfg.RawExtraLines = append(cfg.RawExtraLines, raw)
				continue
			}
		}
		if trimmed == "}" {
			if subSection != "" {
				subSection = ""
				stmtBuf = nil
			}
			continue
		}

		switch subSection {
		case "upstream":
			cleanLine := stripInlineComment(trimmed)
			if k, v, ok := strings.Cut(cleanLine, ":"); ok {
				tag := strings.TrimSpace(k)
				addr := strings.Trim(strings.TrimSpace(v), "',\"")
				cfg.Upstreams = append(cfg.Upstreams, DnsUpstreamItem{
					Tag:     tag,
					Address: addr,
				})
			}
		case "request", "response":
			cleanLine := stripInlineComment(trimmed)
			if cleanLine == "" {
				continue
			}
			if len(stmtBuf) == 0 && strings.HasPrefix(cleanLine, "fallback:") {
				val := strings.TrimSpace(strings.TrimPrefix(cleanLine, "fallback:"))
				if subSection == "request" {
					cfg.Fallback = val
				} else {
					cfg.ResponseFallback = val
				}
				continue
			}
			stmtBuf = append(stmtBuf, cleanLine)
			joined := normalizeMultiLineRoutingStmt(stmtBuf)
			if strings.Contains(joined, "->") && strings.Count(joined, "(") <= strings.Count(joined, ")") {
				if cond, target, ok := strings.Cut(joined, "->"); ok {
					rule := DnsRequestRule{
						Condition: strings.TrimSpace(cond),
						Target:    strings.TrimSpace(target),
					}
					if subSection == "request" {
						cfg.RequestRules = append(cfg.RequestRules, rule)
					} else {
						cfg.ResponseRules = append(cfg.ResponseRules, rule)
					}
				}
				stmtBuf = nil
			}
		default:
			cleanLine := stripInlineComment(trimmed)
			if strings.HasPrefix(cleanLine, "bind:") {
				cfg.Bind = strings.Trim(strings.TrimSpace(strings.TrimPrefix(cleanLine, "bind:")), "',\"")
			} else if strings.HasPrefix(cleanLine, "ipversion_prefer:") {
				val := strings.TrimSpace(strings.TrimPrefix(cleanLine, "ipversion_prefer:"))
				if n, err := strconv.Atoi(val); err == nil {
					cfg.IpVersionPrefer = n
				}
			} else if strings.HasPrefix(cleanLine, "fixed_domain_ttl:") {
				val := strings.TrimSpace(strings.TrimPrefix(cleanLine, "fixed_domain_ttl:"))
				if n, err := strconv.Atoi(val); err == nil {
					cfg.FixedDomainTTL = n
				}
			} else if strings.HasPrefix(cleanLine, "optimistic_cache:") {
				val := strings.TrimSpace(strings.TrimPrefix(cleanLine, "optimistic_cache:"))
				cfg.OptimisticCache = strings.EqualFold(val, "true")
			} else if cleanLine != "" {
				cfg.RawExtraLines = append(cfg.RawExtraLines, raw)
			}
		}
	}

	// Default fallback if empty
	if cfg.Fallback == "" && len(cfg.Upstreams) > 0 {
		cfg.Fallback = cfg.Upstreams[len(cfg.Upstreams)-1].Tag
	}
	if len(cfg.Upstreams) == 0 {
		cfg.Upstreams = []DnsUpstreamItem{
			{Tag: "alidns", Address: "udp://223.5.5.5:53"},
			{Tag: "googledns", Address: "tcp+udp://dns.google:53"},
		}
		cfg.RequestRules = []DnsRequestRule{
			{Condition: "qname(geosite:cn)", Target: "alidns"},
		}
		cfg.Fallback = "googledns"
	}
	return cfg
}

func serializeDnsBlock(dns DnsConfig) string {
	var sb strings.Builder
	sb.WriteString("dns {\n")
	if strings.TrimSpace(dns.Bind) != "" {
		sb.WriteString(fmt.Sprintf("    bind: '%s'\n", strings.Trim(strings.TrimSpace(dns.Bind), "'\"")))
	}
	if dns.IpVersionPrefer > 0 {
		sb.WriteString(fmt.Sprintf("    ipversion_prefer: %d\n", dns.IpVersionPrefer))
	}
	if dns.FixedDomainTTL > 0 {
		sb.WriteString(fmt.Sprintf("    fixed_domain_ttl: %d\n", dns.FixedDomainTTL))
	}
	if dns.OptimisticCache {
		sb.WriteString("    optimistic_cache: true\n")
	}
	for _, extra := range dns.RawExtraLines {
		if strings.TrimSpace(extra) != "" {
			sb.WriteString(extra + "\n")
		}
	}

	upstreams := dns.Upstreams
	if len(upstreams) == 0 {
		upstreams = []DnsUpstreamItem{
			{Tag: "alidns", Address: "udp://223.5.5.5:53"},
			{Tag: "googledns", Address: "tcp+udp://dns.google:53"},
		}
	}
	sb.WriteString("    upstream {\n")
	for _, u := range upstreams {
		addr := strings.Trim(strings.TrimSpace(u.Address), "'\"")
		sb.WriteString(fmt.Sprintf("        %s: '%s'\n", u.Tag, addr))
	}
	sb.WriteString("    }\n")

	sb.WriteString("    routing {\n        request {\n")
	for _, r := range dns.RequestRules {
		if strings.TrimSpace(r.Condition) == "" || strings.TrimSpace(r.Target) == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf("            %s -> %s\n", strings.TrimSpace(r.Condition), strings.TrimSpace(r.Target)))
	}
	fb := dns.Fallback
	if fb == "" && len(upstreams) > 0 {
		fb = upstreams[len(upstreams)-1].Tag
	}
	if fb != "" {
		sb.WriteString(fmt.Sprintf("            fallback: %s\n", fb))
	}
	sb.WriteString("        }\n")

	if len(dns.ResponseRules) > 0 || strings.TrimSpace(dns.ResponseFallback) != "" {
		sb.WriteString("        response {\n")
		for _, r := range dns.ResponseRules {
			if strings.TrimSpace(r.Condition) == "" || strings.TrimSpace(r.Target) == "" {
				continue
			}
			sb.WriteString(fmt.Sprintf("            %s -> %s\n", strings.TrimSpace(r.Condition), strings.TrimSpace(r.Target)))
		}
		respFb := strings.TrimSpace(dns.ResponseFallback)
		if respFb == "" {
			respFb = "accept"
		}
		sb.WriteString(fmt.Sprintf("            fallback: %s\n", respFb))
		sb.WriteString("        }\n")
	}

	sb.WriteString("    }\n}\n")
	return sb.String()
}

func formatDaeScalar(v string) string {
	if strings.ContainsAny(v, " ,:") {
		return fmt.Sprintf("'%s'", strings.Trim(v, "'\""))
	}
	return v
}

// formatDaeGlobalValue formats global block entries. For list-typed keys like lan_interface / wan_interface,
// multiple comma-separated interfaces must NOT be wrapped in outer quotes so dae parses them as a list.
func formatDaeGlobalValue(key, v string) string {
	if key == "lan_interface" || key == "wan_interface" {
		raw := strings.Trim(strings.TrimSpace(v), "'\"")
		parts := strings.Split(raw, ",")
		clean := make([]string, 0, len(parts))
		for _, p := range parts {
			item := strings.Trim(strings.TrimSpace(p), "'\"")
			if item == "" {
				continue
			}
			if strings.ContainsAny(item, " :") {
				clean = append(clean, fmt.Sprintf("'%s'", item))
			} else {
				clean = append(clean, item)
			}
		}
		if len(clean) > 0 {
			return strings.Join(clean, ", ")
		}
	}
	return formatDaeScalar(v)
}

func serializeModelToDae(model DaeConfigModel) string {
	var sb strings.Builder

	// Include block (lossless preservation)
	if len(model.IncludeLines) > 0 {
		sb.WriteString("include {\n")
		for _, inc := range model.IncludeLines {
			if strings.TrimSpace(inc) != "" {
				sb.WriteString("    " + strings.TrimSpace(inc) + "\n")
			}
		}
		sb.WriteString("}\n\n")
	}

	// Global block
	sb.WriteString("global {\n")
	standardGlobals := []string{
		"log_level", "lan_interface", "wan_interface", "tproxy_port", "tproxy_port_protect",
		"so_mark_from_dae", "tcp_check_url", "udp_check_dns", "check_interval", "check_tolerance",
		"dial_mode", "allow_insecure", "sniffing_timeout", "disable_waiting_network", "auto_config_kernel_parameter",
	}
	writtenGlobals := make(map[string]bool)
	for _, k := range standardGlobals {
		if v, ok := model.Globals[k]; ok && v != "" {
			sb.WriteString(fmt.Sprintf("    %s: %s\n", k, formatDaeGlobalValue(k, v)))
			writtenGlobals[k] = true
		}
	}
	var extraKeys []string
	for k := range model.Globals {
		if !writtenGlobals[k] && model.Globals[k] != "" {
			extraKeys = append(extraKeys, k)
		}
	}
	sort.Strings(extraKeys)
	for _, k := range extraKeys {
		sb.WriteString(fmt.Sprintf("    %s: %s\n", k, formatDaeGlobalValue(k, model.Globals[k])))
	}
	sb.WriteString("}\n\n")

	// Subscription block
	if len(model.Subscriptions) > 0 {
		sb.WriteString("subscription {\n")
		for _, s := range model.Subscriptions {
			sb.WriteString(fmt.Sprintf("    %s: '%s'\n", s.Tag, s.URL))
		}
		sb.WriteString("}\n\n")
	}

	// Node block (supports standard URLs and chain nodes)
	if len(model.Nodes) > 0 {
		sb.WriteString("node {\n")
		for _, n := range model.Nodes {
			sb.WriteString(fmt.Sprintf("    %s: '%s'\n", n.Key, strings.Trim(n.URL, "'\"")))
		}
		sb.WriteString("}\n\n")
	}

	// DNS block (use model.Dns if populated or raw)
	if len(model.Dns.Upstreams) > 0 {
		sb.WriteString(serializeDnsBlock(model.Dns))
		sb.WriteString("\n")
	} else if strings.TrimSpace(model.RawDnsBlock) != "" {
		sb.WriteString(model.RawDnsBlock)
		sb.WriteString("\n\n")
	} else {
		sb.WriteString(serializeDnsBlock(DnsConfig{}))
		sb.WriteString("\n")
	}

	// Group block
	if len(model.Groups) > 0 {
		sb.WriteString("group {\n")
		for _, g := range model.Groups {
			sb.WriteString(fmt.Sprintf("    %s {\n", g.Name))
			for _, f := range g.Filters {
				sb.WriteString(fmt.Sprintf("        filter: %s\n", f))
			}
			if g.Policy != "" {
				sb.WriteString(fmt.Sprintf("        policy: %s\n", g.Policy))
			}
			if len(g.ExtraSettings) > 0 {
				var gKeys []string
				for k := range g.ExtraSettings {
					gKeys = append(gKeys, k)
				}
				sort.Strings(gKeys)
				for _, k := range gKeys {
					sb.WriteString(fmt.Sprintf("        %s: %s\n", k, formatDaeScalar(g.ExtraSettings[k])))
				}
			}
			sb.WriteString("    }\n\n")
		}
		sb.WriteString("}\n\n")
	}

	// Routing block
	if len(model.RoutingRules) > 0 {
		sb.WriteString("routing {\n")
		for _, r := range model.RoutingRules {
			prefix := "    "
			if r.Disabled {
				prefix = "    # [disabled] "
			}
			commentSuffix := ""
			if strings.TrimSpace(r.Comment) != "" {
				commentSuffix = " # " + strings.TrimSpace(r.Comment)
			}
			if r.Condition == "fallback" {
				sb.WriteString(fmt.Sprintf("%sfallback: %s%s\n", prefix, r.Target, commentSuffix))
			} else {
				sb.WriteString(fmt.Sprintf("%s%s -> %s%s\n", prefix, r.Condition, r.Target, commentSuffix))
			}
		}
		sb.WriteString("}\n")
	}

	// Preserve any unknown top-level blocks losslessly
	if len(model.RawOtherLines) > 0 {
		sb.WriteString("\n")
		for _, line := range model.RawOtherLines {
			sb.WriteString(line + "\n")
		}
	}

	return strings.TrimSpace(sb.String()) + "\n"
}
