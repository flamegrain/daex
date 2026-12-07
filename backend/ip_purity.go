package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// IPPurityFactor explains one scoring signal (positive or negative deduction).
type IPPurityFactor struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Category string `json:"category"` // network | origin | blacklist | rpki | ptr
	Severity string `json:"severity"` // ok | info | warn | danger
	Delta    int    `json:"delta"`    // 0 or negative deduction
	Detail   string `json:"detail"`
}

// DNSBLCheckItem reports the lookup result against a single DNS-based blocklist.
type DNSBLCheckItem struct {
	List      string `json:"list"`
	Zone      string `json:"zone"`
	Category  string `json:"category"` // spam | abuse | proxy | blocklist
	Listed    bool   `json:"listed"`
	Response  string `json:"response,omitempty"`
	LatencyMs int    `json:"latencyMs"`
}

// ScenarioFit grades how suitable this IP is for a target business/AI scenario.
type ScenarioFit struct {
	Scenario string `json:"scenario"` // claude | openai | gemini | cursor | streaming | ecommerce
	Label    string `json:"label"`
	Level    string `json:"level"` // recommended | caution | not_recommended
	Reason   string `json:"reason"`
}

// IPPurityReport is the comprehensive CleanIP-style IP intelligence & purity report.
type IPPurityReport struct {
	IP           string            `json:"ip"`
	IPVersion    int               `json:"ipVersion"` // 4 or 6
	Score        int               `json:"score"`     // 0..100
	Grade        string            `json:"grade"`     // A+ | A | B | C | D | F
	RiskLevel    string            `json:"riskLevel"` // clean | low | medium | high | critical
	Country      string            `json:"country,omitempty"`
	CountryCode  string            `json:"countryCode,omitempty"`
	Flag         string            `json:"flag,omitempty"`
	Region       string            `json:"region,omitempty"`
	City         string            `json:"city,omitempty"`
	Timezone     string            `json:"timezone,omitempty"`
	ISP          string            `json:"isp,omitempty"`
	Org          string            `json:"org,omitempty"`
	ASN          string            `json:"asn,omitempty"`
	ASName       string            `json:"asName,omitempty"`
	RegCountry   string            `json:"regCountry,omitempty"`
	OriginType   string            `json:"originType"` // native | broadcast | unknown
	GeoConflict  bool              `json:"geoConflict"`
	GeoSources   map[string]string `json:"geoSources,omitempty"`
	NetworkType  string            `json:"networkType"` // residential | mobile | isp | datacenter | vpn_proxy | unknown
	IsHosting    bool              `json:"isHosting"`
	IsProxy      bool              `json:"isProxy"`
	IsMobile     bool              `json:"isMobile"`
	PTR          string            `json:"ptr,omitempty"`
	RPKIStatus   string            `json:"rpkiStatus"` // valid | invalid | not_found | unknown
	RPKIPrefix   string            `json:"rpkiPrefix,omitempty"`
	DNSBLChecked int                   `json:"dnsblChecked"`
	DNSBLListed  int                   `json:"dnsblListed"`
	DNSBLResults []DNSBLCheckItem      `json:"dnsblResults"`
	FraudScore   int                   `json:"fraudScore"` // -1 when no BYOK fraud provider is configured
	IntelSignals []IntelProviderSignal `json:"intelSignals,omitempty"`
	Factors      []IPPurityFactor      `json:"factors"`
	Scenarios    []ScenarioFit     `json:"scenarios"`
	Cached       bool              `json:"cached"`
	CheckedAt    string            `json:"checkedAt"`
	Error        string            `json:"error,omitempty"`
}

type ipPurityCacheEntry struct {
	report IPPurityReport
	at     time.Time
}

var (
	ipPurityCacheMu sync.RWMutex
	ipPurityCache   = make(map[string]ipPurityCacheEntry)
)

const ipPurityCacheTTL = 6 * time.Hour

type dnsblSpec struct {
	Name     string
	Zone     string
	Category string
	Penalty  int
}

var defaultDNSBLSpecs = []dnsblSpec{
	{Name: "Spamhaus ZEN", Zone: "zen.spamhaus.org", Category: "abuse", Penalty: 20},
	{Name: "Barracuda", Zone: "b.barracudacentral.org", Category: "abuse", Penalty: 18},
	{Name: "SpamCop", Zone: "bl.spamcop.net", Category: "spam", Penalty: 15},
	{Name: "DroneBL", Zone: "dnsbl.dronebl.org", Category: "proxy", Penalty: 22},
	{Name: "S5H Blocklist", Zone: "all.s5h.net", Category: "proxy", Penalty: 16},
	{Name: "UCEPROTECT L1", Zone: "dnsbl-1.uceprotect.net", Category: "blocklist", Penalty: 10},
}

// aiUnsupportedRegions lists countries/regions where Anthropic/OpenAI enforce hard geo restrictions.
var aiUnsupportedRegions = map[string]bool{
	"CN": true, "HK": true, "MO": true, "RU": true, "BY": true,
	"IR": true, "KP": true, "SY": true, "CU": true, "VE": true,
}

// claudeUnsupportedRegions lists regions restricted by Anthropic Claude.
var claudeUnsupportedRegions = map[string]bool{
	"CN": true, "HK": true, "MO": true, "RU": true, "BY": true,
	"IR": true, "KP": true, "SY": true, "CU": true,
}

func reverseIPv4ForDNSBL(ipStr string) (string, bool) {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return "", false
	}
	v4 := ip.To4()
	if v4 == nil {
		return "", false
	}
	return fmt.Sprintf("%d.%d.%d.%d", v4[3], v4[2], v4[1], v4[0]), true
}

// isDNSBLErrorReturn filters well-known DNSBL rate-limit / public-resolver error codes
// (e.g. Spamhaus 127.255.255.252/.254/.255) so they are never treated as true blacklistings.
func isDNSBLErrorReturn(zone, ipStr string) bool {
	if strings.HasPrefix(ipStr, "127.255.255.") {
		return true
	}
	if zone == "zen.spamhaus.org" && !strings.HasPrefix(ipStr, "127.0.0.") {
		return true
	}
	return false
}

func scanDNSBLs(ctx context.Context, ipStr string) []DNSBLCheckItem {
	rev, ok := reverseIPv4ForDNSBL(ipStr)
	if !ok {
		return []DNSBLCheckItem{}
	}
	results := make([]DNSBLCheckItem, len(defaultDNSBLSpecs))
	var wg sync.WaitGroup
	resolver := &net.Resolver{}

	for i, spec := range defaultDNSBLSpecs {
		wg.Add(1)
		go func(idx int, s dnsblSpec) {
			defer wg.Done()
			qCtx, cancel := context.WithTimeout(ctx, 2200*time.Millisecond)
			defer cancel()
			start := time.Now()
			qName := rev + "." + s.Zone
			ips, err := resolver.LookupIP(qCtx, "ip4", qName)
			lat := int(time.Since(start).Milliseconds())
			item := DNSBLCheckItem{
				List:      s.Name,
				Zone:      s.Zone,
				Category:  s.Category,
				LatencyMs: lat,
			}
			if err == nil && len(ips) > 0 {
				var validHits []string
				for _, hit := range ips {
					hs := hit.String()
					if strings.HasPrefix(hs, "127.") && !isDNSBLErrorReturn(s.Zone, hs) {
						validHits = append(validHits, hs)
					}
				}
				if len(validHits) > 0 {
					item.Listed = true
					item.Response = strings.Join(validHits, ",")
				}
			}
			results[idx] = item
		}(i, spec)
	}
	wg.Wait()
	return results
}

func classifyNetworkType(isMobile, isHosting, isProxy bool, isp, org, asName, ptr string) string {
	combined := strings.ToLower(strings.Join([]string{isp, org, asName, ptr}, " "))
	vpnKeywords := []string{
		"vpn", "mullvad", "nordvpn", "expressvpn", "surfshark", "proton", "tor-exit",
		"tor exit", "exit-node", "proxy", "socks", "anonymizer", "hide.me", "windscribe",
		"private internet access", "cyberghost", "hotspot shield",
	}
	for _, kw := range vpnKeywords {
		if strings.Contains(combined, kw) {
			return "vpn_proxy"
		}
	}
	if isProxy {
		return "vpn_proxy"
	}
	if isMobile {
		return "mobile"
	}
	dcKeywords := []string{
		"amazon", "aws", "google cloud", "microsoft", "azure", "digitalocean", "vultr",
		"linode", "akamai connected cloud", "hetzner", "ovh", "choopa", "contabo",
		"oracle cloud", "alibaba", "tencent", "racknerd", "colocrossing", "bandwagon",
		"it7", "dmit", "datacamp", "cdn77", "m247", "leaseweb", "psychz", "zenlayer",
		"hosting", "datacenter", "data center", "cloud", "server", "vps",
	}
	for _, kw := range dcKeywords {
		if strings.Contains(combined, kw) {
			return "datacenter"
		}
	}
	if isHosting {
		return "datacenter"
	}
	// Dual-ISP / Business ISP vs consumer residential heuristics
	resKeywords := []string{
		"comcast", "xfinity", "verizon", "at&t", "charter", "spectrum", "cox",
		"t-mobile", "bt ", "virgin media", "deutsche telekom", "vodafone", "orange",
		"ntt", "kddi", "softbank", "singtel", "starhub", "chunghwa", "hinet",
		"bell canada", "rogers", "telus", "optus", "telstra", "broadband", "fiber",
		"residential", "home", "cable", "dsl", "ftth",
	}
	for _, kw := range resKeywords {
		if strings.Contains(combined, kw) {
			return "residential"
		}
	}
	if isp != "" && org != "" && !strings.EqualFold(isp, org) {
		return "isp"
	}
	if isp != "" {
		return "residential"
	}
	return "unknown"
}

// computeIPPurityScore calculates deterministic 0..100 purity score, grade, factors and scenario fits.
func computeIPPurityScore(rep *IPPurityReport) {
	score := 100
	factors := make([]IPPurityFactor, 0, 8)

	// 1. Network identity classification
	switch rep.NetworkType {
	case "residential":
		factors = append(factors, IPPurityFactor{
			Key: "network_residential", Label: "住宅宽带出口", Category: "network", Severity: "ok", Delta: 0,
			Detail: "ISP 宽带属性良好，风控信任度最高",
		})
	case "mobile":
		score -= 2
		factors = append(factors, IPPurityFactor{
			Key: "network_mobile", Label: "移动蜂窝网络", Category: "network", Severity: "ok", Delta: -2,
			Detail: "移动蜂窝 NAT 出口，整体风控友好",
		})
	case "isp":
		score -= 6
		factors = append(factors, IPPurityFactor{
			Key: "network_isp", Label: "商业宽带 / 双 ISP", Category: "network", Severity: "info", Delta: -6,
			Detail: "商业宽带或双 ISP 属性，适合绝大多数 AI 与业务场景",
		})
	case "datacenter":
		score -= 24
		factors = append(factors, IPPurityFactor{
			Key: "network_datacenter", Label: "机房 / 云服务器 IP (IDC)", Category: "network", Severity: "warn", Delta: -24,
			Detail: "归属公有云或托管数据中心，高风控平台（Claude/支付）容易触发挑战或封禁",
		})
	case "vpn_proxy":
		score -= 48
		factors = append(factors, IPPurityFactor{
			Key: "network_vpn_proxy", Label: "公开代理 / 商业 VPN 标记", Category: "network", Severity: "danger", Delta: -48,
			Detail: "被识别为公共代理或商业 VPN 出口，账号风控风险极高",
		})
	default:
		score -= 10
		factors = append(factors, IPPurityFactor{
			Key: "network_unknown", Label: "网络类型未知", Category: "network", Severity: "info", Delta: -10,
			Detail: "未能获取完整 ASN/ISP 归属特征",
		})
	}

	// 2. Native vs Broadcast origin consistency
	regCC := strings.ToUpper(strings.TrimSpace(rep.RegCountry))
	geoCC := strings.ToUpper(strings.TrimSpace(rep.CountryCode))
	if regCC != "" && geoCC != "" {
		if regCC == geoCC {
			rep.OriginType = "native"
			factors = append(factors, IPPurityFactor{
				Key: "origin_native", Label: "原生 IP (Native)", Category: "origin", Severity: "ok", Delta: 0,
				Detail: fmt.Sprintf("RIR 注册国 (%s) 与实际地理定位 (%s) 一致", regCC, geoCC),
			})
		} else {
			rep.OriginType = "broadcast"
			score -= 15
			factors = append(factors, IPPurityFactor{
				Key: "origin_broadcast", Label: "广播 IP (Broadcast)", Category: "origin", Severity: "warn", Delta: -15,
				Detail: fmt.Sprintf("注册国为 %s，但当前广播定位至 %s，易被流媒体与 AI 风控识别为非原生线路", regCC, geoCC),
			})
		}
	} else {
		rep.OriginType = "unknown"
	}

	if rep.GeoConflict {
		score -= 8
		factors = append(factors, IPPurityFactor{
			Key: "geo_conflict", Label: "多库地理定位冲突", Category: "origin", Severity: "warn", Delta: -8,
			Detail: "不同 GeoIP 数据库对该 IP 的国家定位不一致，可能触发跨区风控",
		})
	}

	// 3. DNSBL blacklist hits
	listedCount := 0
	dnsblPenalty := 0
	var listedNames []string
	penaltyByZone := make(map[string]int, len(defaultDNSBLSpecs))
	for _, sp := range defaultDNSBLSpecs {
		penaltyByZone[sp.Zone] = sp.Penalty
	}
	for _, item := range rep.DNSBLResults {
		if item.Listed {
			listedCount++
			listedNames = append(listedNames, item.List)
			p := penaltyByZone[item.Zone]
			if p <= 0 {
				p = 15
			}
			dnsblPenalty += p
		}
	}
	if dnsblPenalty > 45 {
		dnsblPenalty = 45
	}
	rep.DNSBLChecked = len(rep.DNSBLResults)
	rep.DNSBLListed = listedCount
	if listedCount > 0 {
		score -= dnsblPenalty
		factors = append(factors, IPPurityFactor{
			Key: "dnsbl_listed", Label: fmt.Sprintf("命中 %d 个黑名单 (DNSBL)", listedCount), Category: "blacklist", Severity: "danger", Delta: -dnsblPenalty,
			Detail: "命中列表: " + strings.Join(listedNames, ", ") + "；存在历史滥用或垃圾邮件/扫描记录",
		})
	} else if rep.DNSBLChecked > 0 {
		factors = append(factors, IPPurityFactor{
			Key: "dnsbl_clean", Label: fmt.Sprintf("DNSBL 黑名单清白 (%d/%d)", rep.DNSBLChecked, rep.DNSBLChecked), Category: "blacklist", Severity: "ok", Delta: 0,
			Detail: "未命中 Spamhaus / Barracuda / DroneBL 等主流滥用黑名单",
		})
	}

	// 4. BGP RPKI route authorization
	switch rep.RPKIStatus {
	case "valid":
		factors = append(factors, IPPurityFactor{
			Key: "rpki_valid", Label: "BGP RPKI 路由校验通过", Category: "rpki", Severity: "ok", Delta: 0,
			Detail: "BGP 宣告前缀已通过 ROA 加密授权 (" + rep.RPKIPrefix + ")",
		})
	case "invalid":
		score -= 12
		factors = append(factors, IPPurityFactor{
			Key: "rpki_invalid", Label: "BGP RPKI 校验失败 (Invalid)", Category: "rpki", Severity: "danger", Delta: -12,
			Detail: "该 IP 段路由宣告未匹配合法 ROA，网络信誉偏低",
		})
	case "not_found":
		score -= 3
		factors = append(factors, IPPurityFactor{
			Key: "rpki_not_found", Label: "BGP RPKI 未签名 (NotFound)", Category: "rpki", Severity: "info", Delta: -3,
			Detail: "该前缀尚未配置 RPKI ROA，属中性状态",
		})
	}

	// 5. PTR reverse DNS signal
	ptrLower := strings.ToLower(rep.PTR)
	if ptrLower != "" && rep.NetworkType != "vpn_proxy" {
		if strings.Contains(ptrLower, "vpn") || strings.Contains(ptrLower, "proxy") || strings.Contains(ptrLower, "tor") {
			score -= 12
			factors = append(factors, IPPurityFactor{
				Key: "ptr_proxy_hint", Label: "rDNS 反向解析含代理特征", Category: "ptr", Severity: "warn", Delta: -12,
				Detail: "PTR 记录: " + rep.PTR,
			})
		}
	}

	// 6. Optional BYOK Commercial Threat Intelligence Signals (AbuseIPDB / IPInfo / IPQS)
	maxFraud := -1
	for _, sig := range rep.IntelSignals {
		if sig.Status == "error" {
			continue
		}
		if sig.FraudScore > maxFraud {
			maxFraud = sig.FraudScore
		}
		delta := 0
		sev := "ok"
		if sig.Provider == "abuseipdb" {
			if sig.FraudScore >= 60 || sig.IsTor {
				delta = -25
				sev = "danger"
			} else if sig.FraudScore >= 20 {
				delta = -12
				sev = "warn"
			}
		} else if sig.Provider == "ipqs" {
			if sig.FraudScore >= 75 || sig.IsTor {
				delta = -25
				sev = "danger"
			} else if sig.FraudScore >= 45 {
				delta = -12
				sev = "warn"
			}
		} else if sig.Provider == "ipinfo" {
			if (sig.IsVPN || sig.IsProxy || sig.IsTor) && rep.NetworkType != "vpn_proxy" {
				delta = -20
				sev = "danger"
			}
		}
		score += delta
		factors = append(factors, IPPurityFactor{
			Key:      "intel_" + sig.Provider,
			Label:    fmt.Sprintf("商业情报 · %s", sig.Label),
			Category: "blacklist",
			Severity: sev,
			Delta:    delta,
			Detail:   sig.Detail,
		})
	}
	rep.FraudScore = maxFraud

	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	rep.Score = score
	rep.Factors = factors

	switch {
	case score >= 90:
		rep.Grade = "A+"
		rep.RiskLevel = "clean"
	case score >= 80:
		rep.Grade = "A"
		rep.RiskLevel = "low"
	case score >= 68:
		rep.Grade = "B"
		rep.RiskLevel = "low"
	case score >= 52:
		rep.Grade = "C"
		rep.RiskLevel = "medium"
	case score >= 35:
		rep.Grade = "D"
		rep.RiskLevel = "high"
	default:
		rep.Grade = "F"
		rep.RiskLevel = "critical"
	}

	// 6. Scenario suitability matrix
	isAIBlocked := aiUnsupportedRegions[geoCC]
	isClaudeBlocked := claudeUnsupportedRegions[geoCC]

	claudeFit := ScenarioFit{Scenario: "claude", Label: "Claude / Claude Code"}
	switch {
	case isClaudeBlocked:
		claudeFit.Level = "not_recommended"
		claudeFit.Reason = fmt.Sprintf("所在地区 (%s) 不在 Anthropic 官方支持列表，登录即高危封号", geoCC)
	case rep.Score >= 78 && rep.DNSBLListed == 0 && rep.NetworkType != "vpn_proxy":
		claudeFit.Level = "recommended"
		claudeFit.Reason = "地区合规且出口纯净，适合固定为 Claude / Claude Code 专属节点"
	case rep.Score >= 55 && rep.DNSBLListed == 0:
		claudeFit.Level = "caution"
		claudeFit.Reason = "机房或广播属性偏多，建议固定单节点并关闭 QUIC，避免高频切换"
	default:
		claudeFit.Level = "not_recommended"
		claudeFit.Reason = "纯净度偏低或命中黑名单，存在封号/验证码拦截风险"
	}

	openaiFit := ScenarioFit{Scenario: "openai", Label: "ChatGPT / OpenAI"}
	switch {
	case isAIBlocked:
		openaiFit.Level = "not_recommended"
		openaiFit.Reason = fmt.Sprintf("地区 (%s) 受限，无法正常使用 ChatGPT / API", geoCC)
	case rep.Score >= 70 && rep.DNSBLListed == 0:
		openaiFit.Level = "recommended"
		openaiFit.Reason = "纯净度良好，Web 与 API 均稳定可用"
	case rep.Score >= 48:
		openaiFit.Level = "caution"
		openaiFit.Reason = "可能偶尔触发 Cloudflare 质询或降智，API 相对稳定"
	default:
		openaiFit.Level = "not_recommended"
		openaiFit.Reason = "高风控 IP，容易触发 403 / 无法登录"
	}

	geminiFit := ScenarioFit{Scenario: "gemini", Label: "Google Gemini / AI Studio"}
	switch {
	case isAIBlocked:
		geminiFit.Level = "not_recommended"
		geminiFit.Reason = fmt.Sprintf("地区 (%s) 不支持 Gemini 服务", geoCC)
	case rep.Score >= 65 && rep.DNSBLListed == 0:
		geminiFit.Level = "recommended"
		geminiFit.Reason = "地区与信誉均符合 Google AI 访问要求"
	default:
		geminiFit.Level = "caution"
		geminiFit.Reason = "可能触发人机验证或地区降级"
	}

	cursorFit := ScenarioFit{Scenario: "cursor", Label: "Cursor / GitHub Copilot"}
	switch {
	case rep.Score >= 60 && rep.DNSBLListed == 0:
		cursorFit.Level = "recommended"
		cursorFit.Reason = "IDE 补全与 Agent 通道适配良好"
	case rep.Score >= 40:
		cursorFit.Level = "caution"
		cursorFit.Reason = "建议配合固定出口使用以防认证失效"
	default:
		cursorFit.Level = "not_recommended"
		cursorFit.Reason = "高风险代理出口，可能触发风控限流"
	}

	streamFit := ScenarioFit{Scenario: "streaming", Label: "流媒体 (Netflix / YouTube)"}
	switch {
	case rep.OriginType == "native" && (rep.NetworkType == "residential" || rep.NetworkType == "isp" || rep.NetworkType == "mobile"):
		streamFit.Level = "recommended"
		streamFit.Reason = "原生非机房出口，流媒体完整解锁概率高"
	case rep.OriginType == "native" && rep.Score >= 65:
		streamFit.Level = "caution"
		streamFit.Reason = "原生但属机房段，可能仅解锁自制剧"
	default:
		streamFit.Level = "not_recommended"
		streamFit.Reason = "广播或高风控机房 IP，易受流媒体区域限制"
	}

	ecomFit := ScenarioFit{Scenario: "ecommerce", Label: "跨境电商 / 支付账号"}
	switch {
	case rep.Score >= 85 && rep.OriginType == "native" && (rep.NetworkType == "residential" || rep.NetworkType == "isp") && rep.DNSBLListed == 0:
		ecomFit.Level = "recommended"
		ecomFit.Reason = "原生住宅/双 ISP 且无黑名单，符合高风控账务标准"
	case rep.Score >= 70 && rep.DNSBLListed == 0:
		ecomFit.Level = "caution"
		ecomFit.Reason = "建议独享固定使用，避免多账号混用"
	default:
		ecomFit.Level = "not_recommended"
		ecomFit.Reason = "非原生住宅或存在黑名单信号，不建议用于店铺/支付登录"
	}

	rep.Scenarios = []ScenarioFit{claudeFit, openaiFit, geminiFit, cursorFit, streamFit, ecomFit}
}

func inspectIPPurity(ctx context.Context, rawIP string, force bool) IPPurityReport {
	ipStr := strings.TrimSpace(rawIP)
	if ipStr == "" {
		// Use cached proxy egress IP if available, else probe fresh
		egressCacheMu.Lock()
		if !force && egressCacheResp != nil && egressCacheResp.Proxy.IP != "" && time.Since(egressCacheAt) < egressCacheTTL {
			ipStr = egressCacheResp.Proxy.IP
		}
		egressCacheMu.Unlock()
		if ipStr == "" {
			info := probePlainIPFromEndpoints(ctx, []string{
				"https://api.ipify.org",
				"https://icanhazip.com",
				"https://ifconfig.me/ip",
			})
			ipStr = info.IP
		}
	}

	parsed := net.ParseIP(ipStr)
	if parsed == nil {
		return IPPurityReport{
			IP:        ipStr,
			Grade:     "F",
			RiskLevel: "critical",
			CheckedAt: time.Now().Format("15:04:05"),
			Error:     "无法获取有效公网 IP，请检查代理连通性或输入合法 IP 地址",
		}
	}
	ipStr = parsed.String()
	if isPrivateIP(ipStr) {
		return IPPurityReport{
			IP:        ipStr,
			Grade:     "C",
			RiskLevel: "medium",
			CheckedAt: time.Now().Format("15:04:05"),
			Error:     "该地址为局域网私网 IP，无法执行公网纯净度评估",
		}
	}

	if !force {
		ipPurityCacheMu.RLock()
		if entry, ok := ipPurityCache[ipStr]; ok && time.Since(entry.at) < ipPurityCacheTTL {
			rep := entry.report
			rep.Cached = true
			ipPurityCacheMu.RUnlock()
			return rep
		}
		ipPurityCacheMu.RUnlock()
	}

	rep := IPPurityReport{
		IP:           ipStr,
		IPVersion:    4,
		OriginType:   "unknown",
		NetworkType:  "unknown",
		RPKIStatus:   "unknown",
		FraudScore:   -1,
		GeoSources:   make(map[string]string),
		DNSBLResults: []DNSBLCheckItem{},
		CheckedAt:    time.Now().Format("15:04:05"),
	}
	if parsed.To4() == nil {
		rep.IPVersion = 6
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	httpClient := &http.Client{Timeout: 4500 * time.Millisecond}

	var src1CC, src2CC string
	var asnNum, rpkiPrefix string

	// 1. Primary GeoIP + hosting/proxy/mobile + reverse (ip-api.com)
	wg.Add(1)
	go func() {
		defer wg.Done()
		u := fmt.Sprintf("http://ip-api.com/json/%s?fields=status,country,countryCode,regionName,city,timezone,isp,org,as,asname,reverse,mobile,proxy,hosting", url.PathEscape(ipStr))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		var g struct {
			Status      string `json:"status"`
			Country     string `json:"country"`
			CountryCode string `json:"countryCode"`
			RegionName  string `json:"regionName"`
			City        string `json:"city"`
			Timezone    string `json:"timezone"`
			ISP         string `json:"isp"`
			Org         string `json:"org"`
			AS          string `json:"as"`
			ASName      string `json:"asname"`
			Reverse     string `json:"reverse"`
			Mobile      bool   `json:"mobile"`
			Proxy       bool   `json:"proxy"`
			Hosting     bool   `json:"hosting"`
		}
		if json.Unmarshal(body, &g) == nil && g.Status == "success" {
			mu.Lock()
			rep.Country = g.Country
			rep.CountryCode = strings.ToUpper(g.CountryCode)
			src1CC = rep.CountryCode
			if src1CC != "" {
				rep.GeoSources["ip-api"] = src1CC
			}
			rep.Region = g.RegionName
			rep.City = g.City
			rep.Timezone = g.Timezone
			rep.ISP = g.ISP
			rep.Org = g.Org
			rep.ASN = g.AS
			rep.ASName = g.ASName
			if g.Reverse != "" {
				rep.PTR = g.Reverse
			}
			rep.IsMobile = g.Mobile
			rep.IsProxy = g.Proxy
			rep.IsHosting = g.Hosting
			mu.Unlock()
		}
	}()

	// 2. Secondary GeoIP cross-check (ipwho.is)
	wg.Add(1)
	go func() {
		defer wg.Done()
		u := fmt.Sprintf("https://ipwho.is/%s", url.PathEscape(ipStr))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", "daex-ip-purity/2.1")
		resp, err := httpClient.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
		var w struct {
			Success     bool   `json:"success"`
			Country     string `json:"country"`
			CountryCode string `json:"country_code"`
			Region      string `json:"region"`
			City        string `json:"city"`
			Connection  struct {
				ASN int    `json:"asn"`
				Org string `json:"org"`
				ISP string `json:"isp"`
			} `json:"connection"`
			Timezone struct {
				ID string `json:"id"`
			} `json:"timezone"`
		}
		if json.Unmarshal(body, &w) == nil && w.Success {
			mu.Lock()
			cc := strings.ToUpper(strings.TrimSpace(w.CountryCode))
			src2CC = cc
			if cc != "" {
				rep.GeoSources["ipwhois"] = cc
			}
			if rep.CountryCode == "" && cc != "" {
				rep.CountryCode = cc
				rep.Country = w.Country
			}
			if rep.City == "" {
				rep.City = w.City
			}
			if rep.Region == "" {
				rep.Region = w.Region
			}
			if rep.Timezone == "" {
				rep.Timezone = w.Timezone.ID
			}
			if rep.ISP == "" {
				rep.ISP = w.Connection.ISP
			}
			if rep.Org == "" {
				rep.Org = w.Connection.Org
			}
			if rep.ASN == "" && w.Connection.ASN > 0 {
				rep.ASN = fmt.Sprintf("AS%d", w.Connection.ASN)
			}
			mu.Unlock()
		}
	}()

	// 3. RIPEstat WHOIS registration country + BGP prefix/ASN + RPKI validation
	wg.Add(1)
	go func() {
		defer wg.Done()
		// 3a. Network info (prefix + announced ASN)
		niURL := fmt.Sprintf("https://stat.ripe.net/data/network-info/data.json?resource=%s", url.QueryEscape(ipStr))
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, niURL, nil); err == nil {
			if resp, err := httpClient.Do(req); err == nil {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
				_ = resp.Body.Close()
				var ni struct {
					Status string `json:"status"`
					Data   struct {
						Prefix string   `json:"prefix"`
						ASNs   []string `json:"asns"`
					} `json:"data"`
				}
				if json.Unmarshal(body, &ni) == nil && ni.Status == "ok" {
					mu.Lock()
					rpkiPrefix = ni.Data.Prefix
					rep.RPKIPrefix = rpkiPrefix
					if len(ni.Data.ASNs) > 0 {
						asnNum = ni.Data.ASNs[0]
					}
					mu.Unlock()
				}
			}
		}

		// 3b. WHOIS registration country (global across ARIN/RIPE/APNIC/LACNIC/AFRINIC)
		whURL := fmt.Sprintf("https://stat.ripe.net/data/whois/data.json?resource=%s", url.QueryEscape(ipStr))
		if req, err := http.NewRequestWithContext(ctx, http.MethodGet, whURL, nil); err == nil {
			if resp, err := httpClient.Do(req); err == nil {
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 65536))
				_ = resp.Body.Close()
				var wh struct {
					Status string `json:"status"`
					Data   struct {
						Records [][]struct {
							Key   string `json:"key"`
							Value string `json:"value"`
						} `json:"records"`
					} `json:"data"`
				}
				if json.Unmarshal(body, &wh) == nil && wh.Status == "ok" {
					regCC := ""
					for _, rec := range wh.Data.Records {
						for _, kv := range rec {
							if strings.EqualFold(kv.Key, "country") {
								v := strings.ToUpper(strings.TrimSpace(kv.Value))
								if len(v) == 2 && v != "EU" {
									regCC = v
									break
								}
							}
						}
						if regCC != "" {
							break
						}
					}
					if regCC != "" {
						mu.Lock()
						rep.RegCountry = regCC
						mu.Unlock()
					}
				}
			}
		}

		// 3c. RPKI ROA validation when ASN & prefix are known
		mu.Lock()
		aNum, pfx := asnNum, rpkiPrefix
		mu.Unlock()
		if aNum != "" && pfx != "" {
			rpkiURL := fmt.Sprintf("https://stat.ripe.net/data/rpki-validation/data.json?resource=%s&prefix=%s", url.QueryEscape(aNum), url.QueryEscape(pfx))
			if req, err := http.NewRequestWithContext(ctx, http.MethodGet, rpkiURL, nil); err == nil {
				if resp, err := httpClient.Do(req); err == nil {
					body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
					_ = resp.Body.Close()
					var rv struct {
						Status string `json:"status"`
						Data   struct {
							Status string `json:"status"` // valid | invalid | unknown
						} `json:"data"`
					}
					if json.Unmarshal(body, &rv) == nil && rv.Status == "ok" {
						st := strings.ToLower(strings.TrimSpace(rv.Data.Status))
						mu.Lock()
						switch st {
						case "valid":
							rep.RPKIStatus = "valid"
						case "invalid", "invalid_asn", "invalid_length":
							rep.RPKIStatus = "invalid"
						case "unknown":
							rep.RPKIStatus = "not_found"
						}
						mu.Unlock()
					}
				}
			}
		}
	}()

	// 4. Native concurrent DNSBL scan (IPv4)
	wg.Add(1)
	go func() {
		defer wg.Done()
		dnsblRes := scanDNSBLs(ctx, ipStr)
		mu.Lock()
		rep.DNSBLResults = dnsblRes
		mu.Unlock()
	}()

	// 5. Local PTR fallback
	wg.Add(1)
	go func() {
		defer wg.Done()
		pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if names, err := (&net.Resolver{}).LookupAddr(pCtx, ipStr); err == nil && len(names) > 0 {
			ptr := strings.TrimSuffix(strings.TrimSpace(names[0]), ".")
			if ptr != "" {
				mu.Lock()
				if rep.PTR == "" {
					rep.PTR = ptr
				}
				mu.Unlock()
			}
		}
	}()

	// 6. Optional BYOK Commercial Intelligence providers (AbuseIPDB / IPInfo / IPQS)
	if cfgDir := getActiveGuardCfgDir(); cfgDir != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sigs := queryConfiguredIntelProviders(ctx, cfgDir, ipStr)
			if len(sigs) > 0 {
				mu.Lock()
				rep.IntelSignals = sigs
				for _, s := range sigs {
					if s.Provider == "ipinfo" && s.Status != "error" {
						if s.IsVPN || s.IsProxy || s.IsTor {
							rep.IsProxy = true
						}
						if s.IsHosting {
							rep.IsHosting = true
						}
					}
				}
				mu.Unlock()
			}
		}()
	}

	wg.Wait()

	// Local GeoIP fallback if remote GeoIP calls failed
	if rep.CountryCode == "" {
		if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{parsed}); ccMap != nil {
			if cc := strings.ToUpper(ccMap[ipStr]); cc != "" {
				rep.CountryCode = cc
				rep.GeoSources["local-geoip"] = cc
			}
		}
	}
	if rep.CountryCode != "" {
		if cnName, fl, ok := countryInfoFromISO(rep.CountryCode); ok {
			if rep.Country == "" {
				rep.Country = cnName
			}
			rep.Flag = fl
		}
	}
	if src1CC != "" && src2CC != "" && src1CC != src2CC {
		rep.GeoConflict = true
	}

	rep.NetworkType = classifyNetworkType(rep.IsMobile, rep.IsHosting, rep.IsProxy, rep.ISP, rep.Org, rep.ASName, rep.PTR)
	computeIPPurityScore(&rep)

	// Cache result (bounded to 128 entries)
	ipPurityCacheMu.Lock()
	if len(ipPurityCache) >= 128 {
		for k, v := range ipPurityCache {
			if time.Since(v.at) > ipPurityCacheTTL || len(ipPurityCache) >= 128 {
				delete(ipPurityCache, k)
				if len(ipPurityCache) < 96 {
					break
				}
			}
		}
	}
	ipPurityCache[ipStr] = ipPurityCacheEntry{report: rep, at: time.Now()}
	ipPurityCacheMu.Unlock()

	return rep
}

func handleIPPurityCheck() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		targetIP := strings.TrimSpace(r.URL.Query().Get("ip"))
		force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"

		if r.Method == http.MethodPost && r.Body != nil {
			var req struct {
				IP    string `json:"ip"`
				Force bool   `json:"force"`
			}
			if json.NewDecoder(r.Body).Decode(&req) == nil {
				if strings.TrimSpace(req.IP) != "" {
					targetIP = strings.TrimSpace(req.IP)
				}
				if req.Force {
					force = true
				}
			}
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		report := inspectIPPurity(ctx, targetIP, force)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     report.Error == "",
			"report": report,
		})
	}
}
