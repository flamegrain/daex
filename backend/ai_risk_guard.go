package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ClaudeDomainAudit checks routing consistency and live trace alignment for one Claude/Anthropic domain.
type ClaudeDomainAudit struct {
	Domain         string `json:"domain"`
	Role           string `json:"role"`
	RouteTarget    string `json:"routeTarget"`
	MatchedRule    string `json:"matchedRule,omitempty"`
	DNSUpstream    string `json:"dnsUpstream,omitempty"`
	LiveIP         string `json:"liveIp,omitempty"`
	LiveLoc        string `json:"liveLoc,omitempty"`
	LiveColo       string `json:"liveColo,omitempty"`
	LatencyMs      int64  `json:"latencyMs,omitempty"`
	Consistent     bool   `json:"consistent"`
	Status         string `json:"status"` // ok | split | direct | blocked | error
	Detail         string `json:"detail,omitempty"`
}

// ClaudeRiskDimension represents one of the 6 scored risk pillars.
type ClaudeRiskDimension struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Score      int    `json:"score"`
	MaxScore   int    `json:"maxScore"`
	Status     string `json:"status"` // ok | warn | danger
	Detail     string `json:"detail"`
	FixAction  string `json:"fixAction,omitempty"`
}

// AIRiskFixOption describes an actionable one-click hardening fix for config.dae.
type AIRiskFixOption struct {
	ID          string `json:"id"` // add_claude_domains | lock_ai_group_fixed | block_anthropic_quic | add_ai_dns_remote
	Title       string `json:"title"`
	Description string `json:"description"`
	TargetGroup string `json:"targetGroup,omitempty"`
	Applied     bool   `json:"applied"`
	Recommended bool   `json:"recommended"`
}

// AIPlatformCheckItem represents reachability & risk fit for an AI platform.
type AIPlatformCheckItem struct {
	Platform   string `json:"platform"` // claude | openai | gemini | cursor
	Name       string `json:"name"`
	Status     string `json:"status"` // ok | warn | blocked | error
	Score      int    `json:"score"`
	Region     string `json:"region,omitempty"`
	EgressIP   string `json:"egressIp,omitempty"`
	LatencyMs  int64  `json:"latencyMs"`
	Detail     string `json:"detail"`
}

// ClaudeRiskAssessment aggregates the 6-dimension Claude / Claude Code anti-ban audit.
type ClaudeRiskAssessment struct {
	Score             int                   `json:"score"`     // 0..100
	Grade             string                `json:"grade"`     // A+ | A | B | C | D | F
	RiskLevel         string                `json:"riskLevel"` // safe | low | medium | high | critical
	Vetoed            bool                  `json:"vetoed"`
	VetoReason        string                `json:"vetoReason,omitempty"`
	Summary           string                `json:"summary"`
	TargetGroup       string                `json:"targetGroup,omitempty"`
	TargetGroupPolicy string                `json:"targetGroupPolicy,omitempty"`
	TargetGroupNodes  int                   `json:"targetGroupNodes"`
	QUICBlocked       bool                  `json:"quicBlocked"`
	DomainAudits      []ClaudeDomainAudit   `json:"domainAudits"`
	Dimensions        []ClaudeRiskDimension `json:"dimensions"`
	AvailableFixes    []AIRiskFixOption     `json:"availableFixes"`
}

// AIRiskAuditResponse is the complete payload returned by /api/diagnostics/ai-risk-audit.
type AIRiskAuditResponse struct {
	OK              bool                  `json:"ok"`
	CheckedAt       string                `json:"checkedAt"`
	Purity          IPPurityReport        `json:"purity"`
	Leak            DNSLeakCheckResponse  `json:"leak"`
	Claude          ClaudeRiskAssessment  `json:"claude"`
	Platforms       []AIPlatformCheckItem `json:"platforms"`
	AvailableGroups []string              `json:"availableGroups"`
}

var claudeCoreDomains = []struct {
	Domain string
	Role   string
}{
	{"claude.ai", "Web 主站与会话入口"},
	{"api.anthropic.com", "Claude API / Claude Code 推理接口"},
	{"platform.claude.com", "Claude Code OAuth 令牌刷新（关键防分叉）"},
	{"claude.com", "官方认证与文档域"},
	{"console.anthropic.com", "开发者控制台"},
	{"statsig.anthropic.com", "功能开关与遥测接口"},
}

func isGroupFixedPolicy(policy string) bool {
	p := strings.ToLower(strings.TrimSpace(policy))
	return strings.HasPrefix(p, "fixed(") || p == "fixed"
}

func hasAnthropicQUICBlock(model *DaeConfigModel) bool {
	if model == nil {
		return false
	}
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		tgt := strings.ToLower(strings.TrimSpace(r.Target))
		if tgt != "block" {
			continue
		}
		cond := strings.ToLower(r.Condition)
		hasUDP := strings.Contains(cond, "l4proto(udp)") && strings.Contains(cond, "443")
		if !hasUDP {
			continue
		}
		// Either global UDP/443 block or Anthropic-specific UDP/443 block
		if !strings.Contains(cond, "domain(") || strings.Contains(cond, "anthropic") || strings.Contains(cond, "claude") {
			return true
		}
	}
	return false
}

func pickPreferredAIGroup(model *DaeConfigModel, requested string) string {
	if model == nil {
		return ""
	}
	req := strings.TrimSpace(requested)
	if req != "" {
		for _, g := range model.Groups {
			if g.Name == req {
				return g.Name
			}
		}
	}
	// Prefer a group whose name contains "ai" or "claude"
	for _, g := range model.Groups {
		l := strings.ToLower(g.Name)
		if strings.Contains(l, "ai") || strings.Contains(l, "claude") || strings.Contains(l, "gpt") {
			return g.Name
		}
	}
	// Next prefer whatever claude.ai already routes to (if it's a valid group)
	sim := simulateRoute(model, RouteSimulateRequest{Domain: "claude.ai", DPort: "443", L4Proto: "tcp"})
	for _, g := range model.Groups {
		if g.Name == sim.Outbound {
			return g.Name
		}
	}
	if len(model.Groups) > 0 {
		return model.Groups[0].Name
	}
	return ""
}

func pickRemoteDNSUpstreamTag(model *DaeConfigModel) string {
	if model == nil {
		return ""
	}
	for _, u := range model.Dns.Upstreams {
		tag := strings.TrimSpace(u.Tag)
		addr := strings.ToLower(strings.TrimSpace(u.Address))
		if tag == "" {
			continue
		}
		if !isDomesticDNSUpstreamName(tag) && !isDomesticDNSUpstreamName(addr) {
			return tag
		}
	}
	return ""
}

func probeGeminiPlatform(ctx context.Context, client *http.Client) AIPlatformCheckItem {
	item := AIPlatformCheckItem{Platform: "gemini", Name: "Google Gemini / AI Studio", Status: "error", Score: 0}
	code, body, lat, err := probeGetBody(ctx, client, "https://generativelanguage.googleapis.com/v1beta/models", 2048)
	item.LatencyMs = lat
	if err != nil {
		item.Detail = classifyProbeError(err.Error())
		return item
	}
	lowerBody := strings.ToLower(body)
	if strings.Contains(lowerBody, "user location is not supported") || code == http.StatusUnavailableForLegalReasons {
		item.Status = "blocked"
		item.Score = 10
		item.Detail = "地区不受支持 (User location is not supported)"
		return item
	}
	// 400/403 API_KEY_INVALID or missing key means the API endpoint itself is reachable & not geo-blocked
	if code == http.StatusOK || code == http.StatusBadRequest || code == http.StatusUnauthorized || (code == http.StatusForbidden && (strings.Contains(lowerBody, "api key") || strings.Contains(lowerBody, "unregistered"))) {
		item.Status = "ok"
		item.Score = 90
		item.Detail = fmt.Sprintf("API 可达 (HTTP %d, %d ms)", code, lat)
		return item
	}
	item.Status = "warn"
	item.Score = 55
	item.Detail = fmt.Sprintf("返回 HTTP %d，建议结合出口地区确认", code)
	return item
}

func probeCursorPlatform(ctx context.Context, client *http.Client) AIPlatformCheckItem {
	item := AIPlatformCheckItem{Platform: "cursor", Name: "Cursor / GitHub Copilot", Status: "error", Score: 0}
	code, _, lat, err := probeGetBody(ctx, client, "https://api.github.com/zen", 512)
	item.LatencyMs = lat
	if err != nil {
		item.Detail = classifyProbeError(err.Error())
		return item
	}
	if code >= 200 && code < 500 {
		item.Status = "ok"
		item.Score = 92
		item.Detail = fmt.Sprintf("开发者服务可达 (HTTP %d, %d ms)", code, lat)
		return item
	}
	item.Status = "warn"
	item.Score = 50
	item.Detail = fmt.Sprintf("HTTP %d", code)
	return item
}

// evaluateClaudeRisk computes the deterministic 6-dimension Claude / Claude Code anti-ban score.
func evaluateClaudeRisk(
	model *DaeConfigModel,
	purity IPPurityReport,
	leak DNSLeakCheckResponse,
	claudeWebTrace map[string]string,
	claudeWebCode int,
	claudeWebLat int64,
	claudeWebErr string,
	platformTrace map[string]string,
	platformCode int,
	platformLat int64,
	apiCode int,
	apiBody string,
	apiLat int64,
	apiErr string,
) ClaudeRiskAssessment {
	out := ClaudeRiskAssessment{
		DomainAudits:   make([]ClaudeDomainAudit, 0, len(claudeCoreDomains)),
		Dimensions:     make([]ClaudeRiskDimension, 0, 6),
		AvailableFixes: make([]AIRiskFixOption, 0, 4),
	}

	// 1. Audit all 6 Claude / Claude Code domains in config.dae + live trace
	groupTargets := make(map[string]int)
	directDomains := make([]string, 0)
	dnsDomesticDomains := make([]string, 0)

	webIP := strings.TrimSpace(claudeWebTrace["ip"])
	webLoc := strings.ToUpper(strings.TrimSpace(claudeWebTrace["loc"]))
	webColo := strings.TrimSpace(claudeWebTrace["colo"])
	platIP := strings.TrimSpace(platformTrace["ip"])
	platLoc := strings.ToUpper(strings.TrimSpace(platformTrace["loc"]))
	platColo := strings.TrimSpace(platformTrace["colo"])

	for _, d := range claudeCoreDomains {
		aud := ClaudeDomainAudit{
			Domain:     d.Domain,
			Role:       d.Role,
			Consistent: true,
			Status:     "ok",
		}
		if model != nil {
			sim := simulateRoute(model, RouteSimulateRequest{Domain: d.Domain, DPort: "443", L4Proto: "tcp"})
			aud.RouteTarget = sim.Outbound
			aud.MatchedRule = sim.MatchedRule
			aud.DNSUpstream = sim.DNSUpstream
			if sim.Outbound == "direct" || sim.Outbound == "must_direct" {
				aud.Status = "direct"
				aud.Consistent = false
				aud.Detail = "命中直连，存在地区暴露或 OAuth 刷新分叉风险"
				directDomains = append(directDomains, d.Domain)
			} else if sim.Outbound == "block" {
				if d.Domain == "statsig.anthropic.com" {
					aud.Status = "ok"
					aud.Consistent = true
					aud.Detail = "遥测域已由拦截规则阻断（不影响主链路）"
				} else {
					aud.Status = "blocked"
					aud.Consistent = false
					aud.Detail = "命中阻断规则"
				}
			} else if sim.Outbound != "" {
				groupTargets[sim.Outbound]++
			}
			if isDomesticDNSUpstreamName(sim.DNSUpstream) {
				dnsDomesticDomains = append(dnsDomesticDomains, d.Domain)
			}
		}
		switch d.Domain {
		case "claude.ai":
			aud.LiveIP = webIP
			aud.LiveLoc = webLoc
			aud.LiveColo = webColo
			aud.LatencyMs = claudeWebLat
			if claudeWebErr != "" {
				aud.Status = "error"
				aud.Detail = classifyProbeError(claudeWebErr)
			} else if claudeUnsupportedRegions[webLoc] {
				aud.Status = "blocked"
				aud.Detail = fmt.Sprintf("Cloudflare 边缘识别地区为 %s（不支持）", webLoc)
			}
		case "platform.claude.com":
			aud.LiveIP = platIP
			aud.LiveLoc = platLoc
			aud.LiveColo = platColo
			aud.LatencyMs = platformLat
			if platIP != "" && webIP != "" && platIP != webIP {
				aud.Status = "split"
				aud.Consistent = false
				aud.Detail = fmt.Sprintf("出口 IP (%s) 与 claude.ai (%s) 不一致，Claude Code 刷新令牌极易触发风控", platIP, webIP)
			} else if claudeUnsupportedRegions[platLoc] {
				aud.Status = "blocked"
				aud.Detail = fmt.Sprintf("OAuth 入口识别地区为 %s（不支持）", platLoc)
			}
		case "api.anthropic.com":
			aud.LatencyMs = apiLat
			if apiErr != "" {
				aud.Status = "error"
				aud.Detail = classifyProbeError(apiErr)
			} else if apiCode == http.StatusForbidden && strings.Contains(strings.ToLower(apiBody), "cloudflare") {
				aud.Status = "blocked"
				aud.Detail = "遭到 Cloudflare WAF / 403 拦截"
			}
		}
		out.DomainAudits = append(out.DomainAudits, aud)
	}

	// Determine primary target group & group stability
	primaryGroup := ""
	bestCnt := 0
	for g, cnt := range groupTargets {
		if cnt > bestCnt {
			bestCnt = cnt
			primaryGroup = g
		}
	}
	if primaryGroup == "" {
		primaryGroup = pickPreferredAIGroup(model, "")
	}
	out.TargetGroup = primaryGroup

	// Mark any domain whose route target differs from primaryGroup as split
	splitDomainCount := 0
	for i := range out.DomainAudits {
		t := out.DomainAudits[i].RouteTarget
		if t != "" && primaryGroup != "" && t != primaryGroup && t != "direct" && t != "must_direct" && t != "block" {
			out.DomainAudits[i].Status = "split"
			out.DomainAudits[i].Consistent = false
			out.DomainAudits[i].Detail = fmt.Sprintf("命中策略组 %s，与主组 %s 不一致", t, primaryGroup)
		}
		if !out.DomainAudits[i].Consistent {
			splitDomainCount++
		}
	}

	// Inspect target group policy in config.dae
	groupPolicy := ""
	groupNodes := 0
	if model != nil && primaryGroup != "" {
		for _, g := range model.Groups {
			if g.Name == primaryGroup {
				groupPolicy = strings.TrimSpace(g.Policy)
				// Count matching manual nodes as an approximation (subscriptions add more)
				groupNodes = len(model.Nodes)
				if len(model.Subscriptions) > 0 && groupNodes < 2 {
					groupNodes = 2 // subscriptions typically provide multiple nodes
				}
				break
			}
		}
	}
	out.TargetGroupPolicy = groupPolicy
	out.TargetGroupNodes = groupNodes
	out.QUICBlocked = hasAnthropicQUICBlock(model)

	// --- Dimension 1: Jurisdiction Compliance (Veto) ---
	effCC := webLoc
	if effCC == "" {
		effCC = strings.ToUpper(strings.TrimSpace(purity.CountryCode))
	}
	dim1 := ClaudeRiskDimension{
		Key: "jurisdiction", Label: "司法管辖区合规性（红线）", Score: 0, MaxScore: 0, Status: "ok",
		Detail: fmt.Sprintf("出口地区 %s 在 Anthropic 官方支持范围内", effCC),
	}
	if claudeUnsupportedRegions[webLoc] || claudeUnsupportedRegions[platLoc] || claudeUnsupportedRegions[strings.ToUpper(purity.CountryCode)] {
		badCC := webLoc
		if !claudeUnsupportedRegions[badCC] {
			badCC = platLoc
		}
		if !claudeUnsupportedRegions[badCC] {
			badCC = strings.ToUpper(purity.CountryCode)
		}
		out.Vetoed = true
		out.VetoReason = fmt.Sprintf("检测到出口地区为 %s（Anthropic 禁止区域），登录 Claude 将触发极高封号风险", badCC)
		dim1.Status = "danger"
		dim1.Detail = out.VetoReason
	} else if effCC == "" {
		dim1.Status = "warn"
		dim1.Detail = "未能确认出口地区，请先检查代理连通性"
	}

	// --- Dimension 2: Full-Domain Exit Consistency (25 pts) ---
	dim2 := ClaudeRiskDimension{
		Key: "domain_consistency", Label: "全域名出口一致性 (Claude Code)", Score: 25, MaxScore: 25, Status: "ok",
		Detail: fmt.Sprintf("全部 %d 个 Claude/OAuth 核心域名统一命中策略组 %s 且实测出口一致", len(claudeCoreDomains), primaryGroup),
	}
	liveIPSplit := webIP != "" && platIP != "" && webIP != platIP
	if len(directDomains) > 0 || liveIPSplit || splitDomainCount > 0 {
		dim2.Status = "danger"
		dim2.FixAction = "add_claude_domains"
		if len(directDomains) > 0 {
			dim2.Score = 0
			dim2.Detail = fmt.Sprintf("发现 %d 个核心域名漏走直连 (%s)，OAuth/API 出口分叉极易封号", len(directDomains), strings.Join(directDomains, ", "))
		} else if liveIPSplit {
			dim2.Score = 5
			dim2.Detail = fmt.Sprintf("实测 claude.ai (%s) 与 platform.claude.com (%s) 出口 IP 不一致", webIP, platIP)
		} else {
			dim2.Score = 10
			dim2.Detail = fmt.Sprintf("有 %d 个 Claude 域名分流到了不同策略组，建议收敛至同一固定组", splitDomainCount)
		}
	}

	// --- Dimension 3: IP Purity & Shared IDC Risk (30 pts) ---
	purityScaled := int(float64(purity.Score) * 0.30)
	if purity.Error != "" {
		purityScaled = 10
	}
	dim3 := ClaudeRiskDimension{
		Key: "ip_purity", Label: "出口 IP 纯净度与原生血统", Score: purityScaled, MaxScore: 30, Status: "ok",
		Detail: fmt.Sprintf("IP 纯净度 %d/100 (%s · %s · %s)", purity.Score, purity.Grade, purity.OriginType, purity.NetworkType),
	}
	if purity.DNSBLListed > 0 || purity.NetworkType == "vpn_proxy" || purity.Score < 50 {
		dim3.Status = "danger"
		dim3.Detail = fmt.Sprintf("IP 纯净度低 (%d/100，命中 %d 个黑名单，类型 %s)，强烈建议更换原生住宅/干净落地节点", purity.Score, purity.DNSBLListed, purity.NetworkType)
	} else if purity.Score < 76 || purity.NetworkType == "datacenter" || purity.OriginType == "broadcast" {
		dim3.Status = "warn"
		dim3.Detail = fmt.Sprintf("IP 纯净度中等 (%d/100，%s/%s)，建议固定单节点使用或搭配干净链式第二跳", purity.Score, purity.OriginType, purity.NetworkType)
	}

	// --- Dimension 4: Policy Group Anti-Drift (15 pts) ---
	dim4 := ClaudeRiskDimension{
		Key: "group_stability", Label: "策略组防 IP 漂移审计", Score: 15, MaxScore: 15, Status: "ok",
		Detail: fmt.Sprintf("策略组 %s 已配置固定出口 (%s)，避免多节点轮询漂移", primaryGroup, groupPolicy),
	}
	if primaryGroup == "" {
		dim4.Score = 5
		dim4.Status = "warn"
		dim4.Detail = "未识别到专用 AI 策略组，建议配置独立固定出口组"
	} else if !isGroupFixedPolicy(groupPolicy) && groupNodes > 1 {
		dim4.Score = 4
		dim4.Status = "warn"
		dim4.FixAction = "lock_ai_group_fixed"
		dim4.Detail = fmt.Sprintf("策略组 %s 当前策略为 %s（多节点动态切换），对话期间出口 IP 频繁跳变易触发 Claude 风控", primaryGroup, groupPolicy)
	}

	// --- Dimension 5: Transport Stability, CF Challenge & QUIC (15 pts) ---
	dim5 := ClaudeRiskDimension{
		Key: "transport_cf", Label: "传输健康、CF 质询与 QUIC 防断流", Score: 15, MaxScore: 15, Status: "ok",
		Detail: "Claude Web/API 握手稳定、无 CF 拦截且已禁止 Anthropic UDP 443 (QUIC)",
	}
	if claudeWebErr != "" || apiErr != "" {
		dim5.Score = 3
		dim5.Status = "danger"
		errStr := claudeWebErr
		if errStr == "" {
			errStr = apiErr
		}
		dim5.Detail = "连接异常: " + classifyProbeError(errStr)
	} else if apiCode == http.StatusForbidden && strings.Contains(strings.ToLower(apiBody), "cloudflare") {
		dim5.Score = 4
		dim5.Status = "danger"
		dim5.Detail = "Anthropic 接口返回 Cloudflare 403 / 挑战拦截，该节点 IP 已被风控标记"
	} else if !out.QUICBlocked {
		dim5.Score = 10
		dim5.Status = "warn"
		dim5.FixAction = "block_anthropic_quic"
		dim5.Detail = "未禁用 Anthropic UDP 443 (QUIC)，Claude Code 长流对话在丢包环境下易随机断连"
	} else if claudeWebCode >= 400 && claudeWebCode != 403 {
		dim5.Score = 11
		dim5.Status = "warn"
		dim5.Detail = fmt.Sprintf("Web 探针返回 HTTP %d，建议复核连通性", claudeWebCode)
	}

	// --- Dimension 6: DNS / IPv6 Leak Safety (15 pts) ---
	dim6 := ClaudeRiskDimension{
		Key: "leak_safety", Label: "DNS 与 IPv6 防泄漏评估", Score: 15, MaxScore: 15, Status: "ok",
		Detail: "海外 DNS 与 IPv6 均未检测到直连泄漏",
	}
	if leak.Verdict == "possible_leak" || leak.IPv6LeakStatus == "leak_direct" {
		dim6.Score = 3
		dim6.Status = "danger"
		dim6.FixAction = "add_ai_dns_remote"
		if leak.IPv6LeakStatus == "leak_direct" {
			dim6.Detail = leak.IPv6Summary
		} else {
			dim6.Detail = leak.Summary
		}
	} else if len(dnsDomesticDomains) > 0 || leak.ECSExposed {
		dim6.Score = 9
		dim6.Status = "warn"
		dim6.FixAction = "add_ai_dns_remote"
		dim6.Detail = fmt.Sprintf("检测到 %d 个 Claude 域名命中疑似国内 DNS 或存在 ECS 暴露", len(dnsDomesticDomains))
	}

	out.Dimensions = []ClaudeRiskDimension{dim1, dim2, dim3, dim4, dim5, dim6}

	// Compute total score
	total := dim2.Score + dim3.Score + dim4.Score + dim5.Score + dim6.Score
	if dim2.Status == "danger" && total > 45 {
		total = 45
	}
	if out.Vetoed {
		total = 0
	}
	if total < 0 {
		total = 0
	}
	if total > 100 {
		total = 100
	}
	out.Score = total

	switch {
	case out.Vetoed || total < 35:
		out.Grade = "F"
		out.RiskLevel = "critical"
		if out.Vetoed {
			out.Summary = out.VetoReason
		} else {
			out.Summary = "当前出口存在严重封号或拦截隐患，请先执行下方一键加固或更换干净节点"
		}
	case total < 55:
		out.Grade = "D"
		out.RiskLevel = "high"
		out.Summary = "风控风险较高（存在域名分叉、泄漏或高风险 IP），强烈建议加固后再登录 Claude"
	case total < 72:
		out.Grade = "C"
		out.RiskLevel = "medium"
		out.Summary = "基本可用但存在优化项（如动态切节点、未禁 QUIC 或机房 IP），建议按提示一键加固"
	case total < 85:
		out.Grade = "B"
		out.RiskLevel = "low"
		out.Summary = "整体安全可用，满足 Claude Web 与 Claude Code 日常开发要求"
	case total < 93:
		out.Grade = "A"
		out.RiskLevel = "safe"
		out.Summary = "高可靠 AI 出口环境，域名一致、无泄漏且节点纯净度优秀"
	default:
		out.Grade = "A+"
		out.RiskLevel = "safe"
		out.Summary = "顶级 Claude / Claude Code 防封环境：原生纯净出口 + 固定路由 + 零泄漏"
	}

	// Build structured one-click hardening checklist
	domainsApplied := len(directDomains) == 0 && splitDomainCount == 0
	fixedApplied := primaryGroup != "" && isGroupFixedPolicy(groupPolicy)
	dnsApplied := len(dnsDomesticDomains) == 0

	out.AvailableFixes = []AIRiskFixOption{
		{
			ID:          "add_claude_domains",
			Title:       "补全 Claude / Claude Code 全域名防分叉规则",
			Description: "将 claude.ai、api.anthropic.com、platform.claude.com、claude.com、statsig.anthropic.com 统一绑定至同一 AI 策略组，防止 OAuth 刷新走直连",
			TargetGroup: primaryGroup,
			Applied:     domainsApplied,
			Recommended: !domainsApplied,
		},
		{
			ID:          "lock_ai_group_fixed",
			Title:       "锁定 AI 策略组为固定单节点 (fixed)",
			Description: "将目标策略组调度策略改为 fixed(0)，杜绝会话过程中出口 IP 跨区跳变",
			TargetGroup: primaryGroup,
			Applied:     fixedApplied,
			Recommended: !fixedApplied && primaryGroup != "",
		},
		{
			ID:          "block_anthropic_quic",
			Title:       "禁用 Anthropic UDP 443 (QUIC)",
			Description: "强制 Claude / Claude Code 走稳定的 TCP TLS，避免弱网 UDP 丢包导致长流中断或重连风控",
			TargetGroup: primaryGroup,
			Applied:     out.QUICBlocked,
			Recommended: !out.QUICBlocked,
		},
		{
			ID:          "add_ai_dns_remote",
			Title:       "强制 AI 核心域名走境外加密 DNS",
			Description: "在 dns.routing.request 顶部为 Anthropic/OpenAI 域名指定远程 DoH/DoT 上游，消除 DNS 泄漏与污染",
			TargetGroup: primaryGroup,
			Applied:     dnsApplied,
			Recommended: !dnsApplied,
		},
	}

	return out
}

func runAIRiskAudit(ctx context.Context, daeConfigPath string, forcePurity bool) AIRiskAuditResponse {
	client := newUnlockHTTPClient()
	model := loadConfigModelForRouting(daeConfigPath)

	var (
		wg            sync.WaitGroup
		purity        IPPurityReport
		leak          DNSLeakCheckResponse
		claudeWebTr   map[string]string
		claudeWebCode int
		claudeWebLat  int64
		claudeWebErr  string
		platTr        map[string]string
		platCode      int
		platLat       int64
		apiCode       int
		apiBody       string
		apiLat        int64
		apiErr        string
		openaiUnlock  UnlockProbeItem
		geminiPlat    AIPlatformCheckItem
		cursorPlat    AIPlatformCheckItem
	)

	// 1. IP Purity
	wg.Add(1)
	go func() {
		defer wg.Done()
		purity = inspectIPPurity(ctx, "", forcePurity)
	}()

	// 2. Full-stack DNS + IPv6 leak
	wg.Add(1)
	go func() {
		defer wg.Done()
		leak = runDNSLeakCheck(ctx, daeConfigPath)
	}()

	// 3. Claude Web trace
	wg.Add(1)
	go func() {
		defer wg.Done()
		c, b, l, err := probeGetBody(ctx, client, "https://claude.ai/cdn-cgi/trace", 4096)
		claudeWebCode, claudeWebLat = c, l
		if err != nil {
			claudeWebErr = err.Error()
		} else {
			claudeWebTr = parseCloudflareTrace(b)
		}
	}()

	// 4. platform.claude.com OAuth trace (exit consistency check)
	wg.Add(1)
	go func() {
		defer wg.Done()
		c, b, l, err := probeGetBody(ctx, client, "https://platform.claude.com/cdn-cgi/trace", 4096)
		platCode, platLat = c, l
		if err == nil {
			platTr = parseCloudflareTrace(b)
		}
	}()

	// 5. Anthropic API direct reachability & CF WAF check
	wg.Add(1)
	go func() {
		defer wg.Done()
		c, b, l, err := probeGetBody(ctx, client, "https://api.anthropic.com/v1/messages", 2048)
		apiCode, apiBody, apiLat = c, b, l
		if err != nil {
			apiErr = err.Error()
		}
	}()

	// 6. OpenAI, Gemini, Cursor probes
	wg.Add(3)
	go func() {
		defer wg.Done()
		openaiUnlock = probeOpenAI(ctx, client)
	}()
	go func() {
		defer wg.Done()
		geminiPlat = probeGeminiPlatform(ctx, client)
	}()
	go func() {
		defer wg.Done()
		cursorPlat = probeCursorPlatform(ctx, client)
	}()

	wg.Wait()

	claudeAssess := evaluateClaudeRisk(
		model, purity, leak,
		claudeWebTr, claudeWebCode, claudeWebLat, claudeWebErr,
		platTr, platCode, platLat,
		apiCode, apiBody, apiLat, apiErr,
	)

	// Build unified AI platforms summary list
	claudePlatStatus := "ok"
	if claudeAssess.RiskLevel == "critical" {
		claudePlatStatus = "blocked"
	} else if claudeAssess.RiskLevel == "high" || claudeAssess.RiskLevel == "medium" {
		claudePlatStatus = "warn"
	}
	claudePlat := AIPlatformCheckItem{
		Platform:  "claude",
		Name:      "Claude / Claude Code",
		Status:    claudePlatStatus,
		Score:     claudeAssess.Score,
		Region:    claudeWebTr["loc"],
		EgressIP:  claudeWebTr["ip"],
		LatencyMs: claudeWebLat,
		Detail:    claudeAssess.Summary,
	}

	openaiScore := 88
	openaiStatus := "ok"
	switch openaiUnlock.Status {
	case "blocked":
		openaiScore = 10
		openaiStatus = "blocked"
	case "error":
		openaiScore = 0
		openaiStatus = "error"
	default:
		if purity.Score < 55 {
			openaiScore = 58
			openaiStatus = "warn"
		} else {
			openaiScore = (purity.Score + 95) / 2
		}
	}
	openaiPlat := AIPlatformCheckItem{
		Platform:  "openai",
		Name:      "ChatGPT / OpenAI API",
		Status:    openaiStatus,
		Score:     openaiScore,
		Region:    openaiUnlock.Region,
		EgressIP:  purity.IP,
		LatencyMs: openaiUnlock.LatencyMs,
		Detail:    openaiUnlock.Detail,
	}

	if geminiPlat.Status == "ok" && purity.CountryCode != "" {
		geminiPlat.Region = purity.CountryCode
		geminiPlat.EgressIP = purity.IP
		if aiUnsupportedRegions[strings.ToUpper(purity.CountryCode)] {
			geminiPlat.Status = "blocked"
			geminiPlat.Score = 15
			geminiPlat.Detail = fmt.Sprintf("当前出口地区 (%s) 不支持 Gemini", purity.CountryCode)
		}
	}
	cursorPlat.Region = purity.CountryCode
	cursorPlat.EgressIP = purity.IP

	availGroups := make([]string, 0)
	if model != nil {
		for _, g := range model.Groups {
			if strings.TrimSpace(g.Name) != "" {
				availGroups = append(availGroups, g.Name)
			}
		}
	}

	resp := AIRiskAuditResponse{
		OK:              true,
		CheckedAt:       time.Now().Format("15:04:05"),
		Purity:          purity,
		Leak:            leak,
		Claude:          claudeAssess,
		Platforms:       []AIPlatformCheckItem{claudePlat, openaiPlat, geminiPlat, cursorPlat},
		AvailableGroups: availGroups,
	}
	if daeConfigPath != "" {
		recordGuardAuditSnapshot(filepath.Dir(daeConfigPath), resp)
	}
	return resp
}

func handleAIRiskAudit(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
		if r.Method == http.MethodPost && r.Body != nil {
			var req struct {
				Force bool `json:"force"`
			}
			if json.NewDecoder(r.Body).Decode(&req) == nil && req.Force {
				force = true
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
		defer cancel()
		resp := runAIRiskAudit(ctx, o.DaeConfig, force)
		writeJSON(w, http.StatusOK, resp)
	}
}

// applyAIHardeningToModel mutates a DaeConfigModel idempotently for requested hardening action IDs.
func applyAIHardeningToModel(model *DaeConfigModel, actions []string, requestedGroup string) (applied []string, skipped []string, targetGroup string) {
	targetGroup = pickPreferredAIGroup(model, requestedGroup)
	actionSet := make(map[string]bool)
	for _, a := range actions {
		actionSet[strings.TrimSpace(a)] = true
	}

	// Helper: find insertion index right after must_direct/private/dport(53) rules
	findTopInsertIdx := func() int {
		idx := 0
		for i, r := range model.RoutingRules {
			if r.Disabled {
				continue
			}
			c := strings.ToLower(strings.TrimSpace(r.Condition))
			if strings.Contains(c, "geoip:private") || strings.Contains(c, "dport(53)") || strings.Contains(c, "pname(") || strings.Contains(c, "mac(") {
				idx = i + 1
				continue
			}
			break
		}
		return idx
	}

	if actionSet["block_anthropic_quic"] {
		if hasAnthropicQUICBlock(model) {
			skipped = append(skipped, "block_anthropic_quic")
		} else {
			newRule := ConfigRouteRule{
				Condition: "l4proto(udp) && dport(443) && domain(suffix: claude.ai, suffix: claude.com, suffix: anthropic.com)",
				Target:    "block",
				Comment:   "daex:ai-guard block QUIC for Claude stability",
			}
			idx := findTopInsertIdx()
			rules := make([]ConfigRouteRule, 0, len(model.RoutingRules)+1)
			rules = append(rules, model.RoutingRules[:idx]...)
			rules = append(rules, newRule)
			rules = append(rules, model.RoutingRules[idx:]...)
			model.RoutingRules = rules
			applied = append(applied, "block_anthropic_quic")
		}
	}

	if actionSet["add_claude_domains"] {
		if targetGroup == "" {
			skipped = append(skipped, "add_claude_domains")
		} else {
			claudeRuleCond := "domain(suffix: claude.ai, suffix: claude.com, suffix: anthropic.com, suffix: platform.claude.com, suffix: statsig.anthropic.com)"
			updatedExisting := false
			for i := range model.RoutingRules {
				if strings.Contains(model.RoutingRules[i].Comment, "daex:ai-guard claude domains") {
					model.RoutingRules[i].Condition = claudeRuleCond
					model.RoutingRules[i].Target = targetGroup
					model.RoutingRules[i].Disabled = false
					updatedExisting = true
					break
				}
			}
			if !updatedExisting {
				newRule := ConfigRouteRule{
					Condition: claudeRuleCond,
					Target:    targetGroup,
					Comment:   "daex:ai-guard claude domains",
				}
				idx := findTopInsertIdx()
				// Place right after any QUIC block rule
				for idx < len(model.RoutingRules) && strings.Contains(strings.ToLower(model.RoutingRules[idx].Condition), "l4proto(udp)") {
					idx++
				}
				rules := make([]ConfigRouteRule, 0, len(model.RoutingRules)+1)
				rules = append(rules, model.RoutingRules[:idx]...)
				rules = append(rules, newRule)
				rules = append(rules, model.RoutingRules[idx:]...)
				model.RoutingRules = rules
			}
			applied = append(applied, "add_claude_domains")
		}
	}

	if actionSet["lock_ai_group_fixed"] {
		locked := false
		for i := range model.Groups {
			if model.Groups[i].Name == targetGroup {
				if isGroupFixedPolicy(model.Groups[i].Policy) {
					skipped = append(skipped, "lock_ai_group_fixed")
				} else {
					model.Groups[i].Policy = "fixed(0)"
					applied = append(applied, "lock_ai_group_fixed")
				}
				locked = true
				break
			}
		}
		if !locked {
			skipped = append(skipped, "lock_ai_group_fixed")
		}
	}

	if actionSet["add_ai_dns_remote"] {
		remoteTag := pickRemoteDNSUpstreamTag(model)
		if remoteTag == "" {
			skipped = append(skipped, "add_ai_dns_remote")
		} else {
			dnsCond := "qname(suffix: claude.ai, suffix: claude.com, suffix: anthropic.com, suffix: openai.com, suffix: chatgpt.com)"
			exists := false
			for i := range model.Dns.RequestRules {
				if strings.Contains(strings.ToLower(model.Dns.RequestRules[i].Condition), "anthropic.com") &&
					strings.Contains(strings.ToLower(model.Dns.RequestRules[i].Condition), "claude.ai") {
					model.Dns.RequestRules[i].Target = remoteTag
					exists = true
					break
				}
			}
			if !exists {
				newDNSRule := DnsRequestRule{Condition: dnsCond, Target: remoteTag}
				model.Dns.RequestRules = append([]DnsRequestRule{newDNSRule}, model.Dns.RequestRules...)
			}
			applied = append(applied, "add_ai_dns_remote")
		}
	}

	return applied, skipped, targetGroup
}

func handleAIRiskFix(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Actions     []string `json:"actions"`
			TargetGroup string   `json:"targetGroup"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Actions) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "actions list is required"})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		raw, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "read config failed: " + err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(raw))
		applied, skipped, targetGroup := applyAIHardeningToModel(&model, req.Actions, req.TargetGroup)
		if len(applied) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":          true,
				"applied":     applied,
				"skipped":     skipped,
				"targetGroup": targetGroup,
				"reloaded":    false,
			})
			return
		}

		newContent := serializeModelToDae(model)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if _, statErr := os.Stat(o.DaeBin); statErr == nil {
			if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "dae validate failed: " + msg})
				return
			}
		}

		// Backup current config before applying
		_ = os.MkdirAll(o.BackupDir, 0750)
		bakPath := filepath.Join(o.BackupDir, fmt.Sprintf("config.ai-guard.%s.dae", time.Now().Format("20060102-150405")))
		_ = atomicWriteFile(bakPath, raw, 0640)

		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "write config failed: " + err.Error()})
			return
		}

		reloaded := false
		reloadErr := ""
		if err := reloadOrRestartDae(ctx, o.DaeService); err == nil {
			reloaded = true
		} else {
			reloadErr = err.Error()
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "ai_guard.fix", fmt.Sprintf("applied=%v group=%s", applied, targetGroup), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"applied":     applied,
			"skipped":     skipped,
			"targetGroup": targetGroup,
			"reloaded":    reloaded,
			"reloadErr":   reloadErr,
		})
	}
}
