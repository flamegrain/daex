package main

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type GroupE2EHealth struct {
	Status     string `json:"status"` // "ok", "degraded", "error"
	OKCount    int    `json:"okCount"`
	TotalCount int    `json:"totalCount"`
	AvgLatency int    `json:"avgLatency,omitempty"`
	SampleDiag string `json:"sampleDiag,omitempty"`
	LastTested string `json:"lastTested,omitempty"`
}

type GroupOverviewItem struct {
	Name         string          `json:"name"`
	Policy       string          `json:"policy"`
	Filters      []string        `json:"filters"`
	NodeKeys     []string        `json:"nodeKeys"`
	NodeCount    int             `json:"nodeCount"`
	SelectedNode *NodeItem       `json:"selectedNode,omitempty"`
	E2EHealth    *GroupE2EHealth `json:"e2eHealth,omitempty"`
}

type SubscriptionOverviewItem struct {
	Tag       string `json:"tag"`
	URL       string `json:"url"`
	NodeCount int    `json:"nodeCount"`
}

type NodesOverviewResponse struct {
	ActiveProfile string                     `json:"activeProfile"`
	Nodes         []NodeItem                 `json:"nodes"`
	Groups        []GroupOverviewItem        `json:"groups"`
	Subscriptions []SubscriptionOverviewItem `json:"subscriptions"`
	TotalNodes    int                        `json:"totalNodes"`
	ActiveNodes   int                        `json:"activeNodes"`
	LastTestedAt  int64                      `json:"lastTestedAt,omitempty"`
}

type NodePingResult struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	Latency  int    `json:"latency"` // ms
	Status   string `json:"status"`  // "ok", "slow", "timeout"
	Message  string `json:"message"`
}

type RouteTraceRequest struct {
	Domain   string `json:"domain"`
	IP       string `json:"ip"`
	Port     string `json:"port"`
	Protocol string `json:"protocol"` // tcp / udp
	Process  string `json:"process"`
}

type RouteTraceResult struct {
	Matched      bool      `json:"matched"`
	MatchedRule  string    `json:"matchedRule"`
	Target       string    `json:"target"`
	TargetType   string    `json:"targetType"` // "direct", "block", "group", "node"
	SelectedNode *NodeItem `json:"selectedNode,omitempty"`
	TraceSteps   []string  `json:"traceSteps"`
}

var (
	latencyMu      sync.RWMutex
	nodeLatencies  = make(map[string]int)
	globalLastTest int64
)

// probeNodeTCP performs a real TCP handshake to address:port and returns (latencyMs, status, message).
// Returns latencyMs = -1 and status = "timeout" when the address is a placeholder or TCP connection fails.
func probeNodeTCP(address, port string, timeout time.Duration) (int, string, string) {
	addr := strings.TrimSpace(address)
	p := strings.TrimSpace(port)
	if addr == "" || addr == "-" || strings.EqualFold(addr, "link") || strings.EqualFold(addr, "ip") || strings.Contains(addr, " ") {
		return -1, "timeout", fmt.Sprintf("示例占位地址 (%s:%s)，无法建立真实连接", addr, p)
	}
	if p == "" || p == "-" || strings.EqualFold(p, "port") {
		return -1, "timeout", fmt.Sprintf("无效端口 (%s)，无法建立连接", p)
	}
	portNum, err := strconv.Atoi(p)
	if err != nil || portNum <= 0 || portNum > 65535 {
		return -1, "timeout", fmt.Sprintf("无效端口号 (%s)", p)
	}

	start := time.Now()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(addr, p), timeout)
	if err != nil {
		return -1, "timeout", "TCP 连接失败: " + err.Error()
	}
	_ = conn.Close()
	ms := int(time.Since(start).Milliseconds())
	if ms <= 0 {
		ms = 1
	}
	if ms > 200 {
		return ms, "slow", fmt.Sprintf("TCP 连接成功 (%d ms，延迟偏高)", ms)
	}
	return ms, "ok", fmt.Sprintf("TCP 连接正常 (%d ms)", ms)
}

func ensureNodesProbed(nodes []NodeItem) int64 {
	now := time.Now().Unix()
	latencyMu.RLock()
	lastTest := globalLastTest
	needProbe := (now - lastTest) > 15
	hasMissing := false
	if !needProbe {
		for _, n := range nodes {
			if _, ok := nodeLatencies[n.Key]; !ok {
				needProbe = true
				hasMissing = true
				break
			}
		}
	}
	latencyMu.RUnlock()

	if !needProbe {
		return lastTest
	}

	// Deduplicate concurrent refresh attempts (singleflight-style)
	appState.probeMu.Lock()
	if appState.probeInFlight {
		appState.probeMu.Unlock()
		return lastTest
	}
	appState.probeInFlight = true
	appState.probeMu.Unlock()

	runProbe := func(targetNodes []NodeItem) int64 {
		defer func() {
			appState.probeMu.Lock()
			appState.probeInFlight = false
			appState.probeMu.Unlock()
		}()
		results := probeNodesBounded(targetNodes, 1200*time.Millisecond)
		ts := time.Now().Unix()
		latencyMu.Lock()
		for k, v := range results {
			nodeLatencies[k] = v
		}
		globalLastTest = ts
		latencyMu.Unlock()
		return ts
	}

	// Cold start (first load or brand new node keys): run bounded probe synchronously so UI has real data.
	// Warm cache (>15s stale): Stale-While-Revalidate asynchronously so HTTP polling stays <5ms!
	if lastTest == 0 || hasMissing {
		return runProbe(nodes)
	}
	nodesCopy := make([]NodeItem, len(nodes))
	copy(nodesCopy, nodes)
	go runProbe(nodesCopy)
	return lastTest
}

// buildGroupE2EHealthMap aggregates cached connectivity probe results by MatchedGroup
// without issuing any extra network probes.
func buildGroupE2EHealthMap() map[string]*GroupE2EHealth {
	connectivityMu.RLock()
	snapshot := make([]ConnectivityTarget, 0, len(lastTestedResults))
	for _, t := range lastTestedResults {
		snapshot = append(snapshot, t)
	}
	connectivityMu.RUnlock()

	type accum struct {
		okCount    int
		totalCount int
		latSum     int
		diag       string
		lastTested string
	}
	byGroup := make(map[string]*accum)
	for _, t := range snapshot {
		g := strings.TrimSpace(t.MatchedGroup)
		if g == "" || g == "direct" || g == "block" || g == "reject" {
			continue
		}
		ac, ok := byGroup[g]
		if !ok {
			ac = &accum{}
			byGroup[g] = ac
		}
		ac.totalCount++
		if t.Status == "ok" {
			ac.okCount++
			if t.Latency > 0 {
				ac.latSum += t.Latency
			}
		} else if ac.diag == "" {
			if t.Diagnosis != "" {
				ac.diag = t.Diagnosis
			} else if t.Message != "" {
				ac.diag = t.Message
			}
		}
		if t.LastTested > ac.lastTested {
			ac.lastTested = t.LastTested
		}
	}

	out := make(map[string]*GroupE2EHealth, len(byGroup))
	for g, ac := range byGroup {
		status := "error"
		if ac.okCount == ac.totalCount && ac.totalCount > 0 {
			status = "ok"
		} else if ac.okCount > 0 {
			status = "degraded"
		}
		avgLat := 0
		if ac.okCount > 0 {
			avgLat = ac.latSum / ac.okCount
		}
		out[g] = &GroupE2EHealth{
			Status:     status,
			OKCount:    ac.okCount,
			TotalCount: ac.totalCount,
			AvgLatency: avgLat,
			SampleDiag: ac.diag,
			LastTested: ac.lastTested,
		}
	}
	return out
}

// getNodesOverview reads and parses the active config into high-level models with real TCP reachability.
func getNodesOverview(activeConfigFile string) (NodesOverviewResponse, error) {
	model, nodes, err := appState.getParsedConfigCached(activeConfigFile)
	if err != nil {
		return NodesOverviewResponse{}, err
	}
	lastTested := ensureNodesProbed(nodes)

	latencyMu.RLock()
	cachedLatencies := make(map[string]int, len(nodeLatencies))
	for k, v := range nodeLatencies {
		cachedLatencies[k] = v
	}
	latencyMu.RUnlock()

	nodeMap := make(map[string]NodeItem)
	for i := range nodes {
		nodes[i].Active = false
		if lat, ok := cachedLatencies[nodes[i].Key]; ok {
			nodes[i].Latency = lat
		} else {
			nodes[i].Latency = -1
		}
		if nodes[i].Latency > 200 {
			nodes[i].Status = "slow"
		} else if nodes[i].Latency > 0 {
			nodes[i].Status = "ok"
		} else {
			nodes[i].Status = "timeout"
		}
		nodeMap[nodes[i].Key] = nodes[i]
	}

	selectedByGroup := make(map[string]bool)

	e2eHealthMap := buildGroupE2EHealthMap()
	nodeE2EGroup := make(map[string]string)
	nodeE2EStatus := make(map[string]string)
	nodeE2EDiag := make(map[string]string)

	// Parse Groups and match nodes
	groupOverviews := []GroupOverviewItem{}
	for _, g := range model.Groups {
		matchedKeys := make(map[string]bool)

		if len(g.Filters) == 0 {
			// No filter means all nodes in pool are candidates
			for _, n := range nodes {
				matchedKeys[n.Key] = true
			}
		} else {
			for _, filter := range g.Filters {
				f := strings.TrimSpace(filter)
				if idx := strings.Index(f, "["); idx != -1 {
					f = strings.TrimSpace(f[:idx])
				}
				if strings.HasPrefix(f, "name(") && strings.HasSuffix(f, ")") {
					inner := strings.TrimSuffix(strings.TrimPrefix(f, "name("), ")")
					if strings.HasPrefix(inner, "keyword:") {
						kw := strings.Trim(strings.TrimPrefix(inner, "keyword:"), " '\"")
						for _, n := range nodes {
							if strings.Contains(strings.ToUpper(n.Name), strings.ToUpper(kw)) ||
								strings.Contains(strings.ToUpper(n.Key), strings.ToUpper(kw)) {
								matchedKeys[n.Key] = true
							}
						}
					} else {
						parts := strings.Split(inner, ",")
						for _, p := range parts {
							key := strings.Trim(strings.TrimSpace(p), " '\"")
							if _, exists := nodeMap[key]; exists {
								matchedKeys[key] = true
							}
						}
					}
				} else if strings.HasPrefix(f, "subtag(") && strings.HasSuffix(f, ")") {
					sub := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(f, "subtag("), ")"), " '\"")
					for _, n := range nodes {
						if strings.Contains(strings.ToLower(n.Key), strings.ToLower(sub)) ||
							strings.Contains(strings.ToLower(n.Name), strings.ToLower(sub)) {
							matchedKeys[n.Key] = true
						}
					}
				}
			}
		}

		// Collect matched keys in order
		var keyList []string
		for _, n := range nodes {
			if matchedKeys[n.Key] {
				keyList = append(keyList, n.Key)
			}
		}

		policyStr := g.Policy
		if policyStr == "" {
			policyStr = "min_moving_avg"
		}

		// Select optimal node ONLY among reachable nodes (Latency > 0)
		var selNode *NodeItem
		if len(keyList) > 0 {
			if strings.HasPrefix(policyStr, "fixed(") && strings.HasSuffix(policyStr, ")") {
				idxStr := strings.TrimSuffix(strings.TrimPrefix(policyStr, "fixed("), ")")
				if fixedIdx, err := strconv.Atoi(strings.TrimSpace(idxStr)); err == nil {
					if fixedIdx >= 0 && fixedIdx < len(keyList) {
						cand := nodeMap[keyList[fixedIdx]]
						if cand.Latency > 0 {
							selNode = &cand
						}
					}
				}
			}
			if selNode == nil {
				bestIdx := -1
				bestLat := 999999
				for idx, k := range keyList {
					n := nodeMap[k]
					if n.Latency > 0 && n.Latency < bestLat {
						bestLat = n.Latency
						bestIdx = idx
					}
				}
				if bestIdx >= 0 {
					chosen := nodeMap[keyList[bestIdx]]
					selNode = &chosen
				}
			}
		}

		if selNode != nil && selNode.Latency > 0 {
			selectedByGroup[selNode.Key] = true
		}

		e2eHealth := e2eHealthMap[g.Name]
		if e2eHealth != nil {
			for _, k := range keyList {
				prev := nodeE2EStatus[k]
				// Prefer surfacing error/degraded diagnostics if a node belongs to multiple groups
				if prev == "" || (prev == "ok" && e2eHealth.Status != "ok") || (prev == "degraded" && e2eHealth.Status == "error") {
					nodeE2EGroup[k] = g.Name
					nodeE2EStatus[k] = e2eHealth.Status
					nodeE2EDiag[k] = e2eHealth.SampleDiag
				}
			}
			if selNode != nil {
				selNode.E2EGroup = g.Name
				selNode.E2EStatus = e2eHealth.Status
				selNode.E2EDiagnosis = e2eHealth.SampleDiag
			}
		}

		groupOverviews = append(groupOverviews, GroupOverviewItem{
			Name:         g.Name,
			Policy:       policyStr,
			Filters:      g.Filters,
			NodeKeys:     keyList,
			NodeCount:    len(keyList),
			SelectedNode: selNode,
			E2EHealth:    e2eHealth,
		})
	}

	// Mark nodes Active only if they are reachable and actively selected by a group
	activeCount := 0
	for i := range nodes {
		if nodes[i].Latency > 0 && selectedByGroup[nodes[i].Key] {
			nodes[i].Active = true
			activeCount++
		}
		if st := nodeE2EStatus[nodes[i].Key]; st != "" {
			nodes[i].E2EStatus = st
			nodes[i].E2EGroup = nodeE2EGroup[nodes[i].Key]
			nodes[i].E2EDiagnosis = nodeE2EDiag[nodes[i].Key]
		}
	}

	// Subscriptions (only count actually matched nodes, never fake 3)
	subOverviews := []SubscriptionOverviewItem{}
	for _, s := range model.Subscriptions {
		cnt := 0
		for _, n := range nodes {
			if strings.Contains(strings.ToLower(n.Key), strings.ToLower(s.Tag)) ||
				strings.Contains(strings.ToLower(n.Name), strings.ToLower(s.Tag)) {
				cnt++
			}
		}
		subOverviews = append(subOverviews, SubscriptionOverviewItem{
			Tag:       s.Tag,
			URL:       s.URL,
			NodeCount: cnt,
		})
	}

	return NodesOverviewResponse{
		ActiveProfile: filepath.Base(activeConfigFile),
		Nodes:         nodes,
		Groups:        groupOverviews,
		Subscriptions: subOverviews,
		TotalNodes:    len(nodes),
		ActiveNodes:   activeCount,
		LastTestedAt:  lastTested,
	}, nil
}

// pingNodes tests nodes latency using real concurrent TCP handshakes.
func pingNodes(keys []string, activeConfigFile string) ([]NodePingResult, int64, error) {
	b, err := os.ReadFile(activeConfigFile)
	if err != nil {
		return nil, 0, err
	}
	nodes := parseNodesFromConfig(string(b))

	targetKeys := make(map[string]bool)
	for _, k := range keys {
		targetKeys[strings.TrimSpace(k)] = true
	}
	allKeys := len(keys) == 0

	var toTest []NodeItem
	for _, n := range nodes {
		if allKeys || targetKeys[n.Key] {
			toTest = append(toTest, n)
		}
	}

	now := time.Now().Unix()
	results := make([]NodePingResult, len(toTest))
	sem := make(chan struct{}, maxProbeConcurrent)
	var wg sync.WaitGroup
	for i, n := range toTest {
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, item NodeItem) {
			defer wg.Done()
			defer func() { <-sem }()
			ms, status, msg := probeNodeTCP(item.Address, item.Port, 1800*time.Millisecond)
			results[idx] = NodePingResult{
				Key:      item.Key,
				Name:     item.Name,
				Protocol: item.Protocol,
				Latency:  ms,
				Status:   status,
				Message:  msg,
			}
		}(i, n)
	}
	wg.Wait()

	latencyMu.Lock()
	for _, r := range results {
		nodeLatencies[r.Key] = r.Latency
	}
	globalLastTest = now
	latencyMu.Unlock()

	return results, now, nil
}

// traceRouting simulates dae's routing evaluation pipeline.
func traceRouting(req RouteTraceRequest, activeConfigFile string) (RouteTraceResult, error) {
	model, nodes, err := appState.getParsedConfigCached(activeConfigFile)
	if err != nil {
		return RouteTraceResult{}, err
	}

	nodeMap := make(map[string]NodeItem)
	for _, n := range nodes {
		nodeMap[n.Key] = n
	}

	var traceSteps []string
	reqDomain := strings.ToLower(strings.TrimSpace(req.Domain))
	reqIP := strings.TrimSpace(req.IP)
	reqPort := strings.TrimSpace(req.Port)
	if reqPort == "" {
		reqPort = "443"
	}
	reqProto := strings.ToLower(strings.TrimSpace(req.Protocol))
	if reqProto == "" {
		reqProto = "tcp"
	}
	reqProcess := strings.ToLower(strings.TrimSpace(req.Process))

	traceSteps = append(traceSteps, "=== 🚀 开始 dae 语法规则链仿真评估 ===")
	traceSteps = append(traceSteps, "入站流量特征: 域名="+reqDomain+", 目标IP="+reqIP+", 端口="+reqPort+", 协议="+strings.ToUpper(reqProto)+", 进程="+reqProcess)

	var matchedRule string
	var target string

	// Iterate routing rules in sequential order
	ruleIndex := 0
	for _, rule := range model.RoutingRules {
		if rule.Disabled {
			continue
		}
		ruleIndex++
		cond := strings.TrimSpace(rule.Condition)
		tgt := strings.TrimSpace(rule.Target)

		if cond == "fallback" {
			traceSteps = append(traceSteps, "[$规则 "+strconv.Itoa(ruleIndex)+"] fallback: "+tgt+" -> 命中终底兜底规则")
			matchedRule = "fallback: " + tgt
			target = tgt
			break
		}

		// Evaluate conditions
		hit, reason := evalCondition(cond, reqDomain, reqIP, reqPort, reqProto, reqProcess)
		if hit {
			traceSteps = append(traceSteps, "[$规则 "+strconv.Itoa(ruleIndex)+"] "+cond+" -> 命中！("+reason+")")
			matchedRule = cond + " -> " + tgt
			target = tgt
			break
		} else {
			traceSteps = append(traceSteps, "[$规则 "+strconv.Itoa(ruleIndex)+"] "+cond+" -> 未命中 ("+reason+")")
		}
	}

	if target == "" {
		target = "direct"
		matchedRule = "默认直连 (default direct)"
		traceSteps = append(traceSteps, "未命中任何规则，使用默认直连策略")
	}

	res := RouteTraceResult{
		Matched:     true,
		MatchedRule: matchedRule,
		Target:      target,
		TraceSteps:  traceSteps,
	}

	// Classify target
	switch target {
	case "direct":
		res.TargetType = "direct"
		traceSteps = append(traceSteps, "✅ 最终分流结果: 直连 (direct) 出口，不经代理")
	case "block", "reject":
		res.TargetType = "block"
		traceSteps = append(traceSteps, "🛑 最终分流结果: 丢弃阻断 (block/reject)，连接重置")
	default:
		// Check if target is a group or specific node
		res.TargetType = "group"
		traceSteps = append(traceSteps, "🎯 匹配出站策略组: '"+target+"'")

		// Find group and best node
		var group *ConfigGroupItem
		for _, g := range model.Groups {
			if g.Name == target {
				group = &g
				break
			}
		}

		if group != nil {
			policy := group.Policy
			if policy == "" {
				policy = "min_latency"
			}
			traceSteps = append(traceSteps, "策略组调度算法: "+policy)

			// Select node
			overview, _ := getNodesOverview(activeConfigFile)
			for _, govw := range overview.Groups {
				if govw.Name == target && govw.SelectedNode != nil {
					res.SelectedNode = govw.SelectedNode
					traceSteps = append(traceSteps, "出口路由选路: 命中主力节点 '"+govw.SelectedNode.Name+"' ("+govw.SelectedNode.Protocol+", 延迟: "+strconv.Itoa(govw.SelectedNode.Latency)+"ms, 国家: "+govw.SelectedNode.Country+" "+govw.SelectedNode.Flag+")")
					break
				}
			}
		}

		if res.SelectedNode == nil {
			traceSteps = append(traceSteps, "❌ 出口路由选路失败: 策略组 '"+target+"' 中没有任何可连接的活跃代理节点，连接将中断")
		}
	}

	res.TraceSteps = traceSteps
	return res, nil
}

// loadConfigModelForRouting reads and parses the active dae config once for routing lookups.
func loadConfigModelForRouting(activeConfigFile string) *DaeConfigModel {
	if strings.TrimSpace(activeConfigFile) == "" {
		return nil
	}
	b, err := os.ReadFile(activeConfigFile)
	if err != nil {
		return nil
	}
	m := parseDaeConfigToModel(string(b))
	return &m
}

// matchRoutingTarget evaluates routing rules in a pre-parsed config model without disk I/O or node probing.
func matchRoutingTarget(model *DaeConfigModel, domain, ipStr, port, proto, process string) (target, matchedRule string) {
	if model == nil {
		return "", ""
	}
	reqDomain := strings.ToLower(strings.TrimSpace(domain))
	reqIP := strings.TrimSpace(ipStr)
	reqPort := strings.TrimSpace(port)
	if reqPort == "" {
		reqPort = "443"
	}
	reqProto := strings.ToLower(strings.TrimSpace(proto))
	if reqProto == "" {
		reqProto = "tcp"
	}
	reqProcess := strings.ToLower(strings.TrimSpace(process))

	for _, rule := range model.RoutingRules {
		if rule.Disabled {
			continue
		}
		cond := strings.TrimSpace(rule.Condition)
		tgt := strings.TrimSpace(rule.Target)
		if cond == "fallback" {
			return tgt, "fallback: " + tgt
		}
		if hit, _ := evalCondition(cond, reqDomain, reqIP, reqPort, reqProto, reqProcess); hit {
			return tgt, cond + " -> " + tgt
		}
	}
	return "direct", "默认直连 (default direct)"
}

func evalCondition(cond, domain, ipStr, port, proto, process string) (bool, string) {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return false, "空条件"
	}

	// Compound OR conditions (lower precedence than &&)
	if strings.Contains(cond, "||") {
		branches := strings.Split(cond, "||")
		for _, branch := range branches {
			if hit, reason := evalCondition(branch, domain, ipStr, port, proto, process); hit {
				return true, reason
			}
		}
		return false, "所有 || 分支均未满足"
	}

	// Compound AND conditions: all sub-clauses must match
	if strings.Contains(cond, "&&") {
		clauses := strings.Split(cond, "&&")
		var reasons []string
		for _, clause := range clauses {
			hit, reason := evalCondition(clause, domain, ipStr, port, proto, process)
			if !hit {
				return false, strings.TrimSpace(clause) + " 未满足 (" + reason + ")"
			}
			reasons = append(reasons, reason)
		}
		return true, strings.Join(reasons, " && ")
	}

	// Negation prefix: !clause
	if strings.HasPrefix(cond, "!") {
		hit, reason := evalCondition(strings.TrimSpace(cond[1:]), domain, ipStr, port, proto, process)
		return !hit, "取反(" + reason + ")"
	}

	// 1. Process name
	if strings.HasPrefix(cond, "pname(") && strings.HasSuffix(cond, ")") {
		inner := strings.TrimSuffix(strings.TrimPrefix(cond, "pname("), ")")
		proc := strings.ToLower(strings.TrimSpace(process))
		parts := strings.Split(inner, ",")
		for _, p := range parts {
			p = strings.ToLower(strings.Trim(strings.TrimSpace(p), "'\""))
			if proc != "" && p != "" && (proc == p || strings.Contains(proc, p)) {
				return true, "进程名称匹配 " + p
			}
		}
		return false, "进程名未命中"
	}

	// 2. dip(...) — supports geoip:private, geoip:cn, exact IP, and CIDR ranges
	if strings.HasPrefix(cond, "dip(") && strings.HasSuffix(cond, ")") {
		inner := strings.TrimSuffix(strings.TrimPrefix(cond, "dip("), ")")
		parsedIP := net.ParseIP(strings.TrimSpace(ipStr))
		for _, raw := range strings.Split(inner, ",") {
			item := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "'\""))
			if item == "" {
				continue
			}
			switch {
			case item == "geoip:private":
				if isPrivateIP(ipStr) {
					return true, ipStr + " 属于局域网私有网段"
				}
			case item == "geoip:cn":
				if strings.HasPrefix(ipStr, "114.") || strings.HasPrefix(ipStr, "223.") || strings.HasPrefix(ipStr, "180.") {
					return true, ipStr + " 匹配中国大陆IP网段 (geoip:cn)"
				}
			case strings.Contains(item, "/"):
				if parsedIP != nil {
					if _, ipNet, err := net.ParseCIDR(item); err == nil && ipNet.Contains(parsedIP) {
						return true, ipStr + " 命中 CIDR 网段 " + item
					}
				}
			default:
				if parsedIP != nil {
					if targetIP := net.ParseIP(item); targetIP != nil && targetIP.Equal(parsedIP) {
						return true, ipStr + " 精确命中目标 IP " + item
					}
				}
			}
		}
		return false, "目标 IP 未命中"
	}

	// 3. domain(...) — supports geosite:, full:, suffix:, keyword:, and bare suffix args
	if strings.HasPrefix(cond, "domain(") && strings.HasSuffix(cond, ")") {
		inner := strings.TrimSuffix(strings.TrimPrefix(cond, "domain("), ")")
		d := strings.ToLower(strings.TrimSpace(domain))
		if d == "" {
			return false, "请求未包含域名"
		}
		for _, raw := range strings.Split(inner, ",") {
			item := strings.ToLower(strings.Trim(strings.TrimSpace(raw), "'\""))
			if item == "" {
				continue
			}
			switch {
			case strings.HasPrefix(item, "geosite:"):
				site := strings.TrimSpace(strings.TrimPrefix(item, "geosite:"))
				if matchGeosite(site, d) {
					return true, "域名匹配 geosite:" + site
				}
			case strings.HasPrefix(item, "full:"):
				full := strings.TrimSpace(strings.TrimPrefix(item, "full:"))
				if full != "" && d == full {
					return true, "域名精确匹配 " + full
				}
			case strings.HasPrefix(item, "keyword:"):
				kw := strings.TrimSpace(strings.TrimPrefix(item, "keyword:"))
				if kw != "" && strings.Contains(d, kw) {
					return true, "域名包含关键字 " + kw
				}
			case strings.HasPrefix(item, "suffix:"):
				suf := strings.TrimSpace(strings.TrimPrefix(item, "suffix:"))
				if suf != "" && (d == suf || strings.HasSuffix(d, "."+suf)) {
					return true, "域名后缀匹配 " + suf
				}
			default:
				if d == item || strings.HasSuffix(d, "."+item) {
					return true, "域名后缀匹配 " + item
				}
			}
		}
		return false, "域名规则未命中"
	}

	// 4. dport(...) — supports single ports and port ranges (e.g. 80-443)
	if strings.Contains(cond, "dport(") {
		inner := extractParenInner(cond, "dport(")
		portNum, portErr := strconv.Atoi(strings.TrimSpace(port))
		for _, p := range strings.Split(inner, ",") {
			p = strings.Trim(strings.TrimSpace(p), "'\"")
			if p == "" {
				continue
			}
			if p == port {
				return true, "目标端口 " + port + " 命中"
			}
			if portErr == nil && strings.Contains(p, "-") {
				bounds := strings.SplitN(p, "-", 2)
				lo, err1 := strconv.Atoi(strings.TrimSpace(bounds[0]))
				hi, err2 := strconv.Atoi(strings.TrimSpace(bounds[1]))
				if err1 == nil && err2 == nil && portNum >= lo && portNum <= hi {
					return true, "目标端口 " + port + " 命中范围 " + p
				}
			}
		}
		return false, "目标端口未命中"
	}

	// 5. l4proto(...)
	if strings.Contains(cond, "l4proto(") {
		inner := extractParenInner(cond, "l4proto(")
		for _, pr := range strings.Split(inner, ",") {
			pr = strings.ToLower(strings.Trim(strings.TrimSpace(pr), "'\""))
			if pr != "" && pr == proto {
				return true, "传输层协议 " + proto + " 命中"
			}
		}
		return false, "协议未命中"
	}

	return false, "条件未满足"
}

func extractParenInner(s, prefix string) string {
	idx := strings.Index(s, prefix)
	if idx == -1 {
		return ""
	}
	sub := s[idx+len(prefix):]
	end := strings.Index(sub, ")")
	if end != -1 {
		return sub[:end]
	}
	return sub
}

func isPrivateIP(ipStr string) bool {
	if ipStr == "" {
		return false
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	return ip.IsPrivate() || ip.IsLoopback()
}

func matchGeosite(site, domain string) bool {
	if available, matched := matchGeositeLocal(site, domain); available {
		return matched
	}
	d := strings.ToLower(domain)
	switch site {
	case "google":
		return strings.Contains(d, "google") || strings.Contains(d, "youtube") || strings.Contains(d, "gmail") || strings.Contains(d, "gstatic")
	case "github":
		return strings.Contains(d, "github") || strings.Contains(d, "githubusercontent")
	case "netflix":
		return strings.Contains(d, "netflix") || strings.Contains(d, "nflxvideo")
	case "disney":
		return strings.Contains(d, "disney") || strings.Contains(d, "disneyplus")
	case "openai":
		return strings.Contains(d, "openai") || strings.Contains(d, "chatgpt")
	case "category-ai-chat-!cn":
		return strings.Contains(d, "claude") || strings.Contains(d, "anthropic") || strings.Contains(d, "cohere")
	case "cn":
		return strings.HasSuffix(d, ".cn") || strings.Contains(d, "baidu") || strings.Contains(d, "qq.com") ||
			strings.Contains(d, "alibaba") || strings.Contains(d, "aliyun") || strings.Contains(d, "taobao") ||
			strings.Contains(d, "bilibili") || strings.Contains(d, "jd.com") || strings.Contains(d, "163.com") ||
			strings.Contains(d, "zhihu.com") || strings.Contains(d, "weixin") || strings.Contains(d, "wechat") ||
			strings.Contains(d, "mi.com") || strings.Contains(d, "douyin") || strings.Contains(d, "feishu")
	case "category-ads-all":
		return strings.Contains(d, "ad.") || strings.Contains(d, "ads.") || strings.Contains(d, "doubleclick") || strings.Contains(d, "telemetry")
	default:
		return strings.Contains(d, site)
	}
}
