package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// NodeBenchmarkItem holds multi-sample network benchmark metrics and dual-scenario scores for one proxy node.
type NodeBenchmarkItem struct {
	Key        string `json:"key"`
	Name       string `json:"name"`
	Protocol   string `json:"protocol"`
	Country    string `json:"country,omitempty"`
	CountryCC  string `json:"countryCc,omitempty"`
	Flag       string `json:"flag,omitempty"`
	Address    string `json:"address"`
	Port       string `json:"port"`
	Samples    int    `json:"samples"`
	Success    int    `json:"success"`
	AvgMs      int    `json:"avgMs"`
	MinMs      int    `json:"minMs"`
	MaxMs      int    `json:"maxMs"`
	JitterMs   int    `json:"jitterMs"`
	LossPct    int    `json:"lossPct"`
	TLSMs      int    `json:"tlsMs"`
	TLSVersion string `json:"tlsVersion,omitempty"`
	DailyScore int    `json:"dailyScore"`
	DailyGrade string `json:"dailyGrade"` // S | A | B | C | D
	AIScore    int    `json:"aiScore"`
	AIGrade    string `json:"aiGrade"` // S | A | B | C | D
	AIEligible         bool   `json:"aiEligible"`
	Status             string `json:"status"` // ok | degraded | timeout
	Reason             string `json:"reason"`
	CheckedAt          string `json:"checkedAt"`
	IsChain            bool   `json:"isChain,omitempty"`
	HopsCount          int    `json:"hopsCount,omitempty"`
	LandingIP          string `json:"landingIp,omitempty"`
	LandingOrigin      string `json:"landingOrigin,omitempty"`
	LandingNetwork     string `json:"landingNetwork,omitempty"`
	LandingPurityScore int    `json:"landingPurityScore,omitempty"`
	LandingPurityGrade string `json:"landingPurityGrade,omitempty"`
	LandingTTFBMs      int    `json:"landingTtfbMs,omitempty"`
	LandingProbeMode   string `json:"landingProbeMode,omitempty"`
}

type nodeBenchmarkCacheState struct {
	mu        sync.RWMutex
	results   []NodeBenchmarkItem
	checkedAt string
}

var nodeBenchmarkCache nodeBenchmarkCacheState

var (
	benchHKPattern = regexp.MustCompile(`(?i)(香港|hong\s*kong|\bhk\b|🇭🇰|澳門|澳门|macau|\bmo\b|🇲🇴|中国|china|\bcn\b|🇨🇳|俄罗斯|russia|\bru\b|🇷🇺)`)
	benchGoodAIPat = regexp.MustCompile(`(?i)(美国|美國|united\s*states|\busa?\b|los\s*angeles|san\s*jose|silicon|seattle|new\s*york|🇺🇸|日本|japan|tokyo|osaka|\bjp\b|🇯🇵|新加坡|狮城|singapore|\bsg\b|🇸🇬|台湾|台灣|taiwan|taipei|\btw\b|🇹🇼|英国|英國|london|\buk\b|\bgb\b|🇬🇧|德国|德國|frankfurt|\bde\b|🇩🇪|荷兰|荷蘭|amsterdam|\bnl\b|🇳🇱|韩国|韓國|seoul|\bkr\b|🇰🇷|加拿大|canada|\bca\b|🇨🇦|澳洲|澳大利亚|australia|sydney|\bau\b|🇦🇺)`)
)

func inferNodeRegionCode(n NodeItem) string {
	combined := n.Name + " " + n.Key + " " + n.Country + " " + n.Flag
	lower := strings.ToLower(combined)
	switch {
	case strings.Contains(combined, "香港") || strings.Contains(combined, "🇭🇰") || regexp.MustCompile(`(?i)\bhk\b|hong\s*kong`).MatchString(combined):
		return "HK"
	case strings.Contains(combined, "澳门") || strings.Contains(combined, "澳門") || strings.Contains(combined, "🇲🇴"):
		return "MO"
	case strings.Contains(combined, "俄罗斯") || strings.Contains(combined, "🇷🇺") || regexp.MustCompile(`(?i)\bru\b|russia`).MatchString(combined):
		return "RU"
	case strings.Contains(combined, "美国") || strings.Contains(combined, "美國") || strings.Contains(combined, "🇺🇸") || regexp.MustCompile(`(?i)\busa?\b|united\s*states|los\s*angeles|san\s*jose|seattle`).MatchString(combined):
		return "US"
	case strings.Contains(combined, "日本") || strings.Contains(combined, "🇯🇵") || regexp.MustCompile(`(?i)\bjp\b|japan|tokyo|osaka`).MatchString(combined):
		return "JP"
	case strings.Contains(combined, "新加坡") || strings.Contains(combined, "狮城") || strings.Contains(combined, "🇸🇬") || regexp.MustCompile(`(?i)\bsg\b|singapore`).MatchString(combined):
		return "SG"
	case strings.Contains(combined, "台湾") || strings.Contains(combined, "台灣") || strings.Contains(combined, "🇹🇼") || regexp.MustCompile(`(?i)\btw\b|taiwan|taipei`).MatchString(combined):
		return "TW"
	case strings.Contains(combined, "英国") || strings.Contains(combined, "英國") || strings.Contains(combined, "🇬🇧") || regexp.MustCompile(`(?i)\buk\b|\bgb\b|london`).MatchString(combined):
		return "GB"
	case strings.Contains(combined, "德国") || strings.Contains(combined, "德國") || strings.Contains(combined, "🇩🇪") || regexp.MustCompile(`(?i)\bde\b|frankfurt|germany`).MatchString(combined):
		return "DE"
	case strings.Contains(combined, "韩国") || strings.Contains(combined, "韓國") || strings.Contains(combined, "🇰🇷") || regexp.MustCompile(`(?i)\bkr\b|seoul|korea`).MatchString(combined):
		return "KR"
	case strings.Contains(combined, "荷兰") || strings.Contains(combined, "🇳🇱") || strings.Contains(lower, "amsterdam"):
		return "NL"
	case strings.Contains(combined, "加拿大") || strings.Contains(combined, "🇨🇦") || strings.Contains(lower, "canada"):
		return "CA"
	case strings.Contains(combined, "澳") || strings.Contains(combined, "🇦🇺") || strings.Contains(lower, "australia") || strings.Contains(lower, "sydney"):
		return "AU"
	default:
		return ""
	}
}

func scoreToTier(score int) string {
	switch {
	case score >= 88:
		return "S"
	case score >= 75:
		return "A"
	case score >= 60:
		return "B"
	case score >= 40:
		return "C"
	default:
		return "D"
	}
}

// computeNodeBenchmarkScores computes deterministic DailyScore (0..100) and AIScore (0..100).
func computeNodeBenchmarkScores(item *NodeBenchmarkItem, rawURL string) {
	if item.Success == 0 || item.AvgMs <= 0 {
		item.Status = "timeout"
		item.DailyScore = 0
		item.DailyGrade = "D"
		item.AIScore = 0
		item.AIGrade = "D"
		item.AIEligible = false
		item.Reason = "节点不可达或超时"
		return
	}

	// 1. Latency score (0..40)
	latScore := 8
	switch {
	case item.AvgMs <= 50:
		latScore = 40
	case item.AvgMs <= 100:
		latScore = 36
	case item.AvgMs <= 160:
		latScore = 30
	case item.AvgMs <= 240:
		latScore = 22
	case item.AvgMs <= 350:
		latScore = 15
	}

	// 2. Stability score from packet loss & jitter (0..35)
	stabScore := 35
	if item.LossPct > 0 {
		stabScore -= item.LossPct / 2
	}
	switch {
	case item.JitterMs > 120:
		stabScore -= 14
	case item.JitterMs > 60:
		stabScore -= 9
	case item.JitterMs > 25:
		stabScore -= 4
	}
	if stabScore < 0 {
		stabScore = 0
	}

	// 3. Protocol & transport security score (0..15)
	proto := strings.ToUpper(strings.TrimSpace(item.Protocol))
	rawLower := strings.ToLower(rawURL)
	protoScore := 10
	switch proto {
	case "VLESS", "HYSTERIA2", "TUIC", "TROJAN", "ANYTLS":
		protoScore = 15
	case "VMESS", "SS", "SHADOWSOCKS", "SS2022":
		protoScore = 12
	case "HTTP", "HTTPS", "SOCKS5":
		protoScore = 8
	}
	if strings.Contains(rawLower, "reality") || item.TLSVersion == "TLS 1.3" {
		if protoScore < 15 {
			protoScore = 15
		}
	}

	// 4. Region & junk filter bonus (0..10)
	junkRe := regexp.MustCompile("(?i)" + DefaultJunkNodeRegex)
	isJunk := junkRe.MatchString(item.Name) || junkRe.MatchString(item.Key)
	regionBonus := 8
	if isJunk {
		regionBonus = 0
	} else if item.CountryCC != "" {
		regionBonus = 10
	}

	daily := latScore + stabScore + protoScore + regionBonus
	if isJunk && daily > 20 {
		daily = 20
	}
	if daily > 100 {
		daily = 100
	}
	item.DailyScore = daily
	item.DailyGrade = scoreToTier(daily)

	// --- AI-Dedicated Score (Claude / OpenAI / Gemini focus) ---
	cc := strings.ToUpper(strings.TrimSpace(item.CountryCC))
	isRestricted := claudeUnsupportedRegions[cc] || benchHKPattern.MatchString(item.Name+" "+item.Key+" "+item.Country+" "+item.Flag)
	isGoodAIRegion := (!isRestricted) && (cc != "" || benchGoodAIPat.MatchString(item.Name+" "+item.Key+" "+item.Country+" "+item.Flag))

	if isJunk {
		item.AIScore = 0
		item.AIGrade = "D"
		item.AIEligible = false
		item.Status = "degraded"
		item.Reason = "疑似订阅公告/信息伪节点"
		return
	}

	if isRestricted {
		item.AIScore = 12
		item.AIGrade = "D"
		item.AIEligible = false
		item.Status = "ok"
		if item.AvgMs > 240 || item.LossPct > 0 {
			item.Status = "degraded"
		}
		item.Reason = fmt.Sprintf("日常可用 (%d ms)，但地区 (%s) 受 Claude/OpenAI 限制", item.AvgMs, cc)
		return
	}

	// Region compliance (40 pts) + Stability (30 pts) + Protocol (15 pts) + Latency (15 pts)
	aiRegion := 24
	if isGoodAIRegion {
		aiRegion = 40
	}
	aiStab := int(math.Round(float64(stabScore) * (30.0 / 35.0)))
	aiLat := int(math.Round(float64(latScore) * (15.0 / 40.0)))
	aiScore := aiRegion + aiStab + protoScore + aiLat
	if aiScore > 100 {
		aiScore = 100
	}
	item.AIScore = aiScore
	item.AIGrade = scoreToTier(aiScore)
	item.AIEligible = item.LossPct == 0 && aiScore >= 60

	if item.LossPct > 0 || item.AvgMs > 250 || item.JitterMs > 80 {
		item.Status = "degraded"
		item.Reason = fmt.Sprintf("存在抖动/高延迟 (均值 %d ms, 抖动 %d ms, 丢包 %d%%)", item.AvgMs, item.JitterMs, item.LossPct)
	} else {
		item.Status = "ok"
		if isGoodAIRegion {
			item.Reason = fmt.Sprintf("稳定低抖动 (%d ms)，地区适合固定为 AI 节点", item.AvgMs)
		} else {
			item.Reason = fmt.Sprintf("连接稳定 (%d ms)，建议结合纯净度核验地区", item.AvgMs)
		}
	}
}

func benchmarkSingleNode(ctx context.Context, n NodeItem, samples int) NodeBenchmarkItem {
	if samples < 1 {
		samples = 3
	}
	if samples > 5 {
		samples = 5
	}
	item := NodeBenchmarkItem{
		Key:       n.Key,
		Name:      n.Name,
		Protocol:  n.Protocol,
		Country:   n.Country,
		CountryCC: inferNodeRegionCode(n),
		Flag:      n.Flag,
		Address:   n.Address,
		Port:      n.Port,
		Samples:   samples,
		AvgMs:     -1,
		MinMs:     -1,
		MaxMs:     -1,
		TLSMs:     -1,
		Status:    "timeout",
		CheckedAt: time.Now().Format("15:04:05"),
	}

	addr := strings.TrimSpace(n.Address)
	port := strings.TrimSpace(n.Port)
	if addr == "" || addr == "-" || port == "" || port == "-" {
		computeNodeBenchmarkScores(&item, n.URL)
		return item
	}

	rtts := make([]int, 0, samples)
	for i := 0; i < samples; i++ {
		if ctx.Err() != nil {
			break
		}
		ms, st, _ := probeNodeTCP(addr, port, 1600*time.Millisecond)
		if st != "timeout" && ms > 0 {
			rtts = append(rtts, ms)
		}
	}

	item.Success = len(rtts)
	item.LossPct = int(math.Round(float64(samples-item.Success) / float64(samples) * 100))
	if len(rtts) > 0 {
		sum := 0
		minV, maxV := rtts[0], rtts[0]
		for _, v := range rtts {
			sum += v
			if v < minV {
				minV = v
			}
			if v > maxV {
				maxV = v
			}
		}
		item.AvgMs = sum / len(rtts)
		item.MinMs = minV
		item.MaxMs = maxV
		item.JitterMs = maxV - minV

		// Optional lightweight TLS check when node uses TLS
		rawLower := strings.ToLower(n.URL)
		if n.Protocol == "TROJAN" || n.Protocol == "HTTPS" || strings.Contains(rawLower, "security=tls") || strings.Contains(rawLower, "tls=1") {
			sni := addr
			if u, err := url.Parse(n.URL); err == nil {
				if s := strings.TrimSpace(u.Query().Get("sni")); s != "" {
					sni = s
				}
			}
			tStart := time.Now()
			tCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			tc, err := (&tls.Dialer{
				NetDialer: &net.Dialer{Timeout: 2000 * time.Millisecond},
				Config:    &tls.Config{ServerName: sni, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12},
			}).DialContext(tCtx, "tcp", net.JoinHostPort(addr, port))
			cancel()
			if err == nil {
				item.TLSMs = int(time.Since(tStart).Milliseconds())
				if tlsConn, ok := tc.(*tls.Conn); ok {
					item.TLSVersion = tlsVersionName(tlsConn.ConnectionState().Version)
				}
				_ = tc.Close()
			}
		}
	}

	computeNodeBenchmarkScores(&item, n.URL)
	return item
}

func runNodesBenchmark(ctx context.Context, daeConfigPath string, filterKeys []string, samples int) ([]NodeBenchmarkItem, error) {
	b, err := os.ReadFile(daeConfigPath)
	if err != nil {
		return nil, err
	}
	allNodes := collectAllNodesForWizard(ctx, string(b), daeConfigPath)
	// Deduplicate by Key
	seen := make(map[string]bool, len(allNodes))
	unique := make([]NodeItem, 0, len(allNodes))
	for _, n := range allNodes {
		k := strings.TrimSpace(n.Key)
		if k == "" {
			k = strings.TrimSpace(n.Name)
		}
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		unique = append(unique, n)
	}

	if len(filterKeys) > 0 {
		allow := make(map[string]bool, len(filterKeys))
		for _, k := range filterKeys {
			allow[strings.TrimSpace(k)] = true
		}
		filtered := make([]NodeItem, 0, len(filterKeys))
		for _, n := range unique {
			if allow[n.Key] || allow[n.Name] {
				filtered = append(filtered, n)
			}
		}
		unique = filtered
	}

	// Cap batch size to 80 nodes to keep UI responsive
	if len(unique) > 80 {
		unique = unique[:80]
	}

	results := make([]NodeBenchmarkItem, len(unique))
	sem := make(chan struct{}, 12)
	var wg sync.WaitGroup
	for i, node := range unique {
		wg.Add(1)
		go func(idx int, n NodeItem) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[idx] = benchmarkSingleNode(ctx, n, samples)
		}(i, node)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		if results[i].AIScore != results[j].AIScore {
			return results[i].AIScore > results[j].AIScore
		}
		if results[i].DailyScore != results[j].DailyScore {
			return results[i].DailyScore > results[j].DailyScore
		}
		if results[i].AvgMs > 0 && results[j].AvgMs > 0 {
			return results[i].AvgMs < results[j].AvgMs
		}
		return results[i].Name < results[j].Name
	})

	if len(filterKeys) == 0 {
		nodeBenchmarkCache.mu.Lock()
		nodeBenchmarkCache.results = results
		nodeBenchmarkCache.checkedAt = time.Now().Format("15:04:05")
		nodeBenchmarkCache.mu.Unlock()
	}
	recordNodeBenchmarkSLA(filepath.Dir(daeConfigPath), results)
	return results, nil
}

// extractFinalHopURL returns the final landing hop URL for chain nodes ("hop1 -> hop2") or the trimmed single URL.
func extractFinalHopURL(rawURL string) (string, bool, int) {
	trimmed := strings.TrimSpace(rawURL)
	if !strings.Contains(trimmed, "->") {
		return strings.Trim(trimmed, "'\""), false, 1
	}
	parts := strings.Split(trimmed, "->")
	last := strings.Trim(strings.TrimSpace(parts[len(parts)-1]), "'\"")
	return last, true, len(parts)
}

// dialViaSOCKS5 connects to targetAddr through a SOCKS5 proxy using pure Go stdlib (RFC 1928 / RFC 1929).
func dialViaSOCKS5(ctx context.Context, proxyAddr, user, pass, targetAddr string) (net.Conn, error) {
	conn, err := (&net.Dialer{Timeout: 3500 * time.Millisecond}).DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(4500 * time.Millisecond))
	useAuth := user != "" || pass != ""
	if useAuth {
		_, err = conn.Write([]byte{0x05, 0x02, 0x00, 0x02})
	} else {
		_, err = conn.Write([]byte{0x05, 0x01, 0x00})
	}
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	var mResp [2]byte
	if _, err := io.ReadFull(conn, mResp[:]); err != nil || mResp[0] != 0x05 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 greeting failed")
	}
	if mResp[1] == 0x02 {
		ub, pb := []byte(user), []byte(pass)
		if len(ub) > 255 || len(pb) > 255 {
			_ = conn.Close()
			return nil, fmt.Errorf("socks5 credentials too long")
		}
		buf := make([]byte, 0, 3+len(ub)+len(pb))
		buf = append(buf, 0x01, byte(len(ub)))
		buf = append(buf, ub...)
		buf = append(buf, byte(len(pb)))
		buf = append(buf, pb...)
		if _, err := conn.Write(buf); err != nil {
			_ = conn.Close()
			return nil, err
		}
		var aResp [2]byte
		if _, err := io.ReadFull(conn, aResp[:]); err != nil || aResp[1] != 0x00 {
			_ = conn.Close()
			return nil, fmt.Errorf("socks5 auth rejected")
		}
	} else if mResp[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 unsupported auth method %d", mResp[1])
	}

	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	portInt := 443
	_, _ = fmt.Sscanf(portStr, "%d", &portInt)
	req := make([]byte, 0, 7+len(host))
	req = append(req, 0x05, 0x01, 0x00, 0x03, byte(len(host)))
	req = append(req, []byte(host)...)
	req = append(req, byte(portInt>>8), byte(portInt&0xff))
	if _, err := conn.Write(req); err != nil {
		_ = conn.Close()
		return nil, err
	}
	var hdr [4]byte
	if _, err := io.ReadFull(conn, hdr[:]); err != nil || hdr[1] != 0x00 {
		_ = conn.Close()
		return nil, fmt.Errorf("socks5 connect failed (rep=%d)", hdr[1])
	}
	switch hdr[3] {
	case 0x01:
		var skip [6]byte
		_, _ = io.ReadFull(conn, skip[:])
	case 0x03:
		var l [1]byte
		_, _ = io.ReadFull(conn, l[:])
		skip := make([]byte, int(l[0])+2)
		_, _ = io.ReadFull(conn, skip)
	case 0x04:
		var skip [18]byte
		_, _ = io.ReadFull(conn, skip[:])
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

// probeNodeLandingEgress attempts real E2E landing IP & purity verification for HTTP/HTTPS/SOCKS5/Chain nodes.
func probeNodeLandingEgress(ctx context.Context, item *NodeBenchmarkItem, rawURL string) {
	finalHop, isChain, hopCnt := extractFinalHopURL(rawURL)
	item.IsChain = isChain
	item.HopsCount = hopCnt

	u, err := url.Parse(finalHop)
	if err != nil || u.Host == "" {
		return
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	var landingIP string
	var ttfbMs int

	// Tier 1: Direct E2E probe through HTTP/HTTPS or SOCKS5 proxy
	if scheme == "http" || scheme == "https" {
		item.LandingProbeMode = "e2e_http"
		start := time.Now()
		client := &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				Proxy:             http.ProxyURL(u),
				DisableKeepAlives: true,
			},
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org", nil)
		if resp, rErr := client.Do(req); rErr == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if parsed := net.ParseIP(strings.TrimSpace(string(body))); parsed != nil {
					landingIP = parsed.String()
					ttfbMs = int(time.Since(start).Milliseconds())
				}
			}
		}
	} else if scheme == "socks5" || scheme == "socks5h" || scheme == "socks" {
		item.LandingProbeMode = "e2e_socks5"
		proxyHost := u.Host
		if _, _, err := net.SplitHostPort(proxyHost); err != nil {
			proxyHost = net.JoinHostPort(u.Hostname(), "1080")
		}
		user := ""
		pass := ""
		if u.User != nil {
			user = u.User.Username()
			pass, _ = u.User.Password()
		}
		start := time.Now()
		client := &http.Client{
			Timeout: 5 * time.Second,
			Transport: &http.Transport{
				DialContext: func(dCtx context.Context, _, addr string) (net.Conn, error) {
					return dialViaSOCKS5(dCtx, proxyHost, user, pass, addr)
				},
				DisableKeepAlives: true,
			},
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org", nil)
		if resp, rErr := client.Do(req); rErr == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				if parsed := net.ParseIP(strings.TrimSpace(string(body))); parsed != nil {
					landingIP = parsed.String()
					ttfbMs = int(time.Since(start).Milliseconds())
				}
			}
		}
	}

	// Tier 2: Resolve final landing hop hostname/IP (accurate for direct overseas nodes & chain final hops)
	if landingIP == "" {
		host := strings.TrimSpace(u.Hostname())
		if isChain {
			item.LandingProbeMode = "chain_last_hop"
		} else {
			item.LandingProbeMode = "entry_resolved"
		}
		if parsed := net.ParseIP(host); parsed != nil && !isPrivateIP(parsed.String()) {
			landingIP = parsed.String()
		} else if host != "" {
			rCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			ips, lErr := (&net.Resolver{}).LookupIP(rCtx, "ip4", host)
			cancel()
			if lErr == nil && len(ips) > 0 && !isPrivateIP(ips[0].String()) {
				landingIP = ips[0].String()
			}
		}
	}

	if landingIP == "" {
		return
	}
	item.LandingIP = landingIP
	if ttfbMs > 0 {
		item.LandingTTFBMs = ttfbMs
	}

	// Skip purity lookup if entry_resolved lands on a domestic CN relay IP (relay != actual overseas landing)
	if item.LandingProbeMode == "entry_resolved" {
		if parsed := net.ParseIP(landingIP); parsed != nil {
			if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{parsed}); ccMap != nil && strings.ToUpper(ccMap[landingIP]) == "CN" {
				return
			}
		}
	}

	pCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	purity := inspectIPPurity(pCtx, landingIP, false)
	if purity.Error != "" {
		return
	}
	item.LandingOrigin = purity.OriginType
	item.LandingNetwork = purity.NetworkType
	item.LandingPurityScore = purity.Score
	item.LandingPurityGrade = purity.Grade
	if purity.CountryCode != "" && item.CountryCC == "" {
		item.CountryCC = purity.CountryCode
	}

	// Blend real landing IP purity into AIScore (50% network/region + 50% real landing purity)
	if claudeUnsupportedRegions[strings.ToUpper(purity.CountryCode)] {
		item.AIScore = 10
		item.AIGrade = "D"
		item.AIEligible = false
		item.Reason = fmt.Sprintf("落地 IP (%s · %s) 位于 Claude 不支持地区", landingIP, purity.CountryCode)
		return
	}
	if item.Success > 0 {
		blended := int(math.Round(float64(item.AIScore)*0.55 + float64(purity.Score)*0.45))
		if purity.DNSBLListed > 0 && blended > 40 {
			blended = 40
		}
		if blended > 100 {
			blended = 100
		}
		item.AIScore = blended
		item.AIGrade = scoreToTier(blended)
		item.AIEligible = item.LossPct == 0 && blended >= 60 && purity.DNSBLListed == 0
		item.Reason = fmt.Sprintf("落地 %s (%s/%s · 纯净度 %d) · 均延 %d ms", landingIP, purity.OriginType, purity.NetworkType, purity.Score, item.AvgMs)
	}
}

func runDeepNodesBenchmark(ctx context.Context, daeConfigPath string, filterKeys []string, samples int) ([]NodeBenchmarkItem, error) {
	results, err := runNodesBenchmark(ctx, daeConfigPath, filterKeys, samples)
	if err != nil {
		return nil, err
	}
	b, _ := os.ReadFile(daeConfigPath)
	allNodes := collectAllNodesForWizard(ctx, string(b), daeConfigPath)
	urlByKey := make(map[string]string, len(allNodes))
	for _, n := range allNodes {
		if n.Key != "" {
			urlByKey[n.Key] = n.URL
		}
	}

	// Deep landing probe on top 24 reachable nodes (bounded concurrency 6 to stay friendly to upstream RIR/DNSBL)
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	probed := 0
	for i := range results {
		if results[i].Success == 0 || probed >= 24 {
			continue
		}
		probed++
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			probeNodeLandingEgress(ctx, &results[idx], urlByKey[results[idx].Key])
		}(i)
	}
	wg.Wait()

	sort.Slice(results, func(i, j int) bool {
		if results[i].AIScore != results[j].AIScore {
			return results[i].AIScore > results[j].AIScore
		}
		if results[i].LandingPurityScore != results[j].LandingPurityScore {
			return results[i].LandingPurityScore > results[j].LandingPurityScore
		}
		return results[i].DailyScore > results[j].DailyScore
	})

	if len(filterKeys) == 0 {
		nodeBenchmarkCache.mu.Lock()
		nodeBenchmarkCache.results = results
		nodeBenchmarkCache.checkedAt = time.Now().Format("15:04:05")
		nodeBenchmarkCache.mu.Unlock()
	}
	recordNodeBenchmarkSLA(filepath.Dir(daeConfigPath), results)
	return results, nil
}

// buildCleanAIGroupInModel creates or updates a dedicated AI group pinned to Top-N cleanest nodes with fixed(0).
func buildCleanAIGroupInModel(model *DaeConfigModel, groupName string, chosen []NodeBenchmarkItem) (string, []string, error) {
	gName := strings.TrimSpace(groupName)
	if gName == "" {
		gName = pickPreferredAIGroup(model, "")
	}
	if gName == "" {
		gName = "ai_clean"
	}
	if len(chosen) == 0 {
		return "", nil, fmt.Errorf("未找到符合 AI 标准的可用节点")
	}

	manualKeys := make(map[string]string, len(model.Nodes))
	for _, n := range model.Nodes {
		manualKeys[n.Key] = n.Key
		if n.Name != "" {
			manualKeys[n.Name] = n.Key
		}
	}

	filters := make([]string, 0, len(chosen))
	seen := make(map[string]bool)
	for _, c := range chosen {
		tok := strings.TrimSpace(c.Name)
		if mk, ok := manualKeys[c.Key]; ok {
			tok = mk
		} else if mk, ok := manualKeys[c.Name]; ok {
			tok = mk
		}
		if tok == "" {
			tok = c.Key
		}
		f := formatDaeNodeNameFilter(tok)
		if !seen[f] {
			seen[f] = true
			filters = append(filters, f)
		}
	}
	if len(filters) == 0 {
		return "", nil, fmt.Errorf("无法生成有效的节点过滤规则")
	}

	updated := false
	for i := range model.Groups {
		if model.Groups[i].Name == gName {
			model.Groups[i].Policy = "fixed(0)"
			model.Groups[i].Filters = filters
			updated = true
			break
		}
	}
	if !updated {
		model.Groups = append(model.Groups, ConfigGroupItem{
			Name:    gName,
			Policy:  "fixed(0)",
			Filters: filters,
		})
	}
	return gName, filters, nil
}

func handleRunDeepNodesBenchmark(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Keys    []string `json:"keys"`
			Samples int      `json:"samples"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Samples <= 0 {
			req.Samples = 3
		}
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		results, err := runDeepNodesBenchmark(ctx, o.DaeConfig, req.Keys, req.Samples)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"deep":      true,
			"results":   results,
			"checkedAt": time.Now().Format("15:04:05"),
		})
	}
}

func handleBuildCleanAIGroup(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			GroupName string `json:"groupName"`
			TopN      int    `json:"topN"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		topN := req.TopN
		if topN <= 0 || topN > 5 {
			topN = 3
		}

		nodeBenchmarkCache.mu.RLock()
		cached := append([]NodeBenchmarkItem(nil), nodeBenchmarkCache.results...)
		nodeBenchmarkCache.mu.RUnlock()

		chosen := make([]NodeBenchmarkItem, 0, topN)
		for _, item := range cached {
			if item.AIEligible && item.Success > 0 {
				chosen = append(chosen, item)
				if len(chosen) >= topN {
					break
				}
			}
		}
		if len(chosen) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先运行节点测速打分，再一键生成纯净 AI 策略组"})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		raw, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(raw))
		gName, filters, err := buildCleanAIGroupInModel(&model, req.GroupName, chosen)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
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

		_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "ai-clean-group")
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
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
		recordAudit(cfgDir, actor, clientIP, "nodes.build_ai_group", fmt.Sprintf("group=%s nodes=%d", gName, len(filters)), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"targetGroup": gName,
			"filters":     filters,
			"count":       len(filters),
			"reloaded":    reloaded,
			"reloadErr":   reloadErr,
		})
	}
}

func handleGetNodesBenchmark() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		nodeBenchmarkCache.mu.RLock()
		res := append([]NodeBenchmarkItem(nil), nodeBenchmarkCache.results...)
		at := nodeBenchmarkCache.checkedAt
		nodeBenchmarkCache.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"results":   res,
			"checkedAt": at,
		})
	}
}

func formatDaeNodeNameFilter(raw string) string {
	clean := strings.TrimSpace(raw)
	escaped := strings.ReplaceAll(clean, "'", "")
	// Simple identifier needs no quotes; anything with spaces/emoji/punctuation uses single quotes
	simple := true
	for _, r := range escaped {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			simple = false
			break
		}
	}
	if simple && escaped != "" {
		return fmt.Sprintf("name(%s)", escaped)
	}
	return fmt.Sprintf("name('%s')", escaped)
}

// lockNodeToGroupInModel pins a chosen node to index 0 of targetGroup with fixed(0) policy.
func lockNodeToGroupInModel(model *DaeConfigModel, groupName, nodeKey, nodeName string) (string, string, error) {
	targetGroup := pickPreferredAIGroup(model, groupName)
	if targetGroup == "" {
		return "", "", fmt.Errorf("未找到可用的目标策略组")
	}

	// Prefer exact manual node key when present in node {}, else use nodeName
	matchToken := strings.TrimSpace(nodeName)
	for _, n := range model.Nodes {
		if (nodeKey != "" && n.Key == nodeKey) || (nodeName != "" && n.Name == nodeName) {
			matchToken = n.Key
			break
		}
	}
	if matchToken == "" {
		matchToken = strings.TrimSpace(nodeKey)
	}
	if matchToken == "" {
		return "", "", fmt.Errorf("缺少节点标识")
	}

	pinFilter := formatDaeNodeNameFilter(matchToken)
	found := false
	for i := range model.Groups {
		if model.Groups[i].Name == targetGroup {
			found = true
			model.Groups[i].Policy = "fixed(0)"
			// Keep existing non-duplicate filters after the pinned filter so fallback nodes remain visible
			rest := make([]string, 0, len(model.Groups[i].Filters)+1)
			rest = append(rest, pinFilter)
			for _, f := range model.Groups[i].Filters {
				ft := strings.TrimSpace(f)
				if ft == "" || ft == pinFilter {
					continue
				}
				rest = append(rest, ft)
			}
			model.Groups[i].Filters = rest
			break
		}
	}
	if !found {
		return "", "", fmt.Errorf("未找到策略组 %q", targetGroup)
	}
	return targetGroup, pinFilter, nil
}

func handleLockBenchmarkNode(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			GroupName string `json:"groupName"`
			NodeKey   string `json:"nodeKey"`
			NodeName  string `json:"nodeName"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		if strings.TrimSpace(req.NodeKey) == "" && strings.TrimSpace(req.NodeName) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "nodeKey or nodeName is required"})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		raw, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(raw))
		targetGroup, pinFilter, err := lockNodeToGroupInModel(&model, req.GroupName, req.NodeKey, req.NodeName)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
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

		_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "benchmark-lock")
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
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
		recordAudit(cfgDir, actor, clientIP, "nodes.benchmark_lock", fmt.Sprintf("group=%s filter=%s", targetGroup, pinFilter), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"targetGroup": targetGroup,
			"filter":      pinFilter,
			"policy":      "fixed(0)",
			"reloaded":    reloaded,
			"reloadErr":   reloadErr,
		})
	}
}

func handleRunNodesBenchmark(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Keys    []string `json:"keys"`
			Samples int      `json:"samples"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Samples <= 0 {
			req.Samples = 3
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		results, err := runNodesBenchmark(ctx, o.DaeConfig, req.Keys, req.Samples)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"results":   results,
			"checkedAt": time.Now().Format("15:04:05"),
		})
	}
}
