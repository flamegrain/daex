package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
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
	AIEligible bool   `json:"aiEligible"`
	Status     string `json:"status"` // ok | degraded | timeout
	Reason     string `json:"reason"`
	CheckedAt  string `json:"checkedAt"`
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
	return results, nil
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
