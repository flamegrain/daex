package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type ConnectivityTarget struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Category     string `json:"category"`
	Url          string `json:"url"`
	ExpectedOut  string `json:"expectedOut"`
	Custom       bool   `json:"custom,omitempty"`
	MatchedGroup string `json:"matchedGroup,omitempty"`
	Diagnosis    string `json:"diagnosis,omitempty"`
	Status       string `json:"status"`  // "ok", "error"
	Latency      int    `json:"latency"` // ms (-1 if unreachable)
	HttpCode     int    `json:"httpCode"`
	Message      string `json:"message"`
	LastTested   string `json:"lastTested"`
}

type EgressIPInfo struct {
	IP      string `json:"ip"`
	Country string `json:"country"`
	Flag    string `json:"flag"`
	Source  string `json:"source"`
	Latency int    `json:"latency"`
	Error   string `json:"error,omitempty"`
}

type EgressCheckResponse struct {
	Proxy     EgressIPInfo `json:"proxy"`
	Direct    EgressIPInfo `json:"direct"`
	CheckedAt string       `json:"checkedAt"`
}

var targetDefinitions = []ConnectivityTarget{
	{
		ID:          "aliyun",
		Name:        "阿里云访问检测",
		Category:    "国内直连",
		Url:         "https://www.aliyun.com",
		ExpectedOut: "国内直连 (direct)",
		Status:      "error",
		Latency:     -1,
		HttpCode:    0,
		Message:     "尚未检测",
	},
	{
		ID:          "google",
		Name:        "Google 访问检测",
		Category:    "国际搜索",
		Url:         "https://www.google.com/generate_204",
		ExpectedOut: "代理分流 (proxy)",
		Status:      "error",
		Latency:     -1,
		HttpCode:    0,
		Message:     "尚未检测",
	},
	{
		ID:          "github",
		Name:        "GitHub 访问检测",
		Category:    "开发者服务",
		Url:         "https://github.com",
		ExpectedOut: "代理分流 (proxy)",
		Status:      "error",
		Latency:     -1,
		HttpCode:    0,
		Message:     "尚未检测",
	},
	{
		ID:          "youtube",
		Name:        "YouTube 访问检测",
		Category:    "流媒体服务",
		Url:         "https://www.youtube.com/generate_204",
		ExpectedOut: "代理分流 (proxy)",
		Status:      "error",
		Latency:     -1,
		HttpCode:    0,
		Message:     "尚未检测",
	},
	{
		ID:          "openai",
		Name:        "OpenAI 访问检测",
		Category:    "AI 大模型",
		Url:         "https://api.openai.com/v1/models",
		ExpectedOut: "代理分流 (proxy)",
		Status:      "error",
		Latency:     -1,
		HttpCode:    0,
		Message:     "尚未检测",
	},
	{
		ID:          "claude",
		Name:        "Claude 访问检测",
		Category:    "AI 大模型",
		Url:         "https://claude.ai/cdn-cgi/trace",
		ExpectedOut: "代理分流 (proxy)",
		Status:      "error",
		Latency:     -1,
		HttpCode:    0,
		Message:     "尚未检测",
	},
}

var (
	connectivityMu        sync.RWMutex
	lastTestedResults     = make(map[string]ConnectivityTarget)
	lastConnectivityCheck time.Time
)

func classifyProbeError(errMsg string) string {
	lower := strings.ToLower(errMsg)
	switch {
	case strings.Contains(lower, "eof") || strings.Contains(lower, "tls") || strings.Contains(lower, "handshake"):
		return "TLS 握手被远端中断（常见于链式代理第二跳或出口节点异常）"
	case strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "timeout"):
		return "请求超时 (>5s)，请检查对应策略组出口节点是否可用"
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "lookup"):
		return "DNS 解析失败，请检查 dns 配置或上游 DNS 可达性"
	case strings.Contains(lower, "connection refused"):
		return "目标或代理端口拒绝连接"
	case strings.Contains(lower, "connection reset"):
		return "连接被远端重置 (RST)"
	default:
		return "网络不可达，请检查对应策略组节点状态"
	}
}

func testSingleTarget(def ConnectivityTarget, activeConfigFile string) ConnectivityTarget {
	return testSingleTargetWithModel(def, loadConfigModelForRouting(activeConfigFile))
}

func testSingleTargetWithModel(def ConnectivityTarget, model *DaeConfigModel) ConnectivityTarget {
	res := def
	start := time.Now()

	// Resolve which routing group/outbound this target domain matches in pre-parsed config.dae
	if model != nil {
		if u, uErr := url.Parse(def.Url); uErr == nil && u.Hostname() != "" {
			if target, _ := matchRoutingTarget(model, u.Hostname(), "", "443", "tcp", ""); target != "" {
				res.MatchedGroup = target
			}
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5000*time.Millisecond)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", def.Url, nil)
	var realSuccess bool
	var statusCode int
	var errMsg string

	if err == nil {
		req.Header.Set("User-Agent", "Mozilla/5.0 daex/connectivity-check")
		tr := &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 3500 * time.Millisecond}).DialContext,
			TLSHandshakeTimeout: 3500 * time.Millisecond,
			DisableKeepAlives:   true,
		}
		client := &http.Client{
			Timeout:   5000 * time.Millisecond,
			Transport: tr,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return http.ErrUseLastResponse
				}
				return nil
			},
		}
		resp, rErr := client.Do(req)
		if rErr == nil {
			_ = resp.Body.Close()
			statusCode = resp.StatusCode
			if statusCode > 0 && statusCode < 500 {
				realSuccess = true
			} else {
				errMsg = fmt.Sprintf("HTTP %d", statusCode)
			}
		} else {
			errMsg = rErr.Error()
		}
	} else {
		errMsg = err.Error()
	}

	elapsed := int(time.Since(start).Milliseconds())
	if elapsed <= 0 {
		elapsed = 1
	}

	if realSuccess {
		res.Latency = elapsed
		res.HttpCode = statusCode
		res.Status = "ok"
		res.Diagnosis = ""
		res.Message = fmt.Sprintf("HTTP %d 连通正常 (%d ms)", statusCode, elapsed)
	} else {
		res.Latency = -1
		res.HttpCode = statusCode
		res.Status = "error"
		res.Diagnosis = classifyProbeError(errMsg)
		res.Message = res.Diagnosis + " (" + errMsg + ")"
	}

	res.LastTested = time.Now().Format("15:04:05")
	return res
}

func getCustomTargetsPath(activeConfigFile string) string {
	cfgDir := filepath.Dir(activeConfigFile)
	return filepath.Join(cfgDir, "data", "connectivity_targets.json")
}

func loadCustomConnectivityTargets(activeConfigFile string) []ConnectivityTarget {
	if strings.TrimSpace(activeConfigFile) == "" {
		return nil
	}
	b, err := os.ReadFile(getCustomTargetsPath(activeConfigFile))
	if err != nil || len(b) == 0 {
		return nil
	}
	var list []ConnectivityTarget
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	for i := range list {
		list[i].Custom = true
	}
	return list
}

func saveCustomConnectivityTargets(activeConfigFile string, list []ConnectivityTarget) error {
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getCustomTargetsPath(activeConfigFile), b, 0600)
}

func getAllConnectivityDefinitions(activeConfigFile string) []ConnectivityTarget {
	all := make([]ConnectivityTarget, 0, len(targetDefinitions)+8)
	all = append(all, targetDefinitions...)
	all = append(all, loadCustomConnectivityTargets(activeConfigFile)...)
	return all
}

func runAllConnectivityProbes(activeConfigFile string) []ConnectivityTarget {
	defs := getAllConnectivityDefinitions(activeConfigFile)
	model := loadConfigModelForRouting(activeConfigFile)
	results := make([]ConnectivityTarget, len(defs))
	var wg sync.WaitGroup
	for i, def := range defs {
		wg.Add(1)
		go func(idx int, d ConnectivityTarget) {
			defer wg.Done()
			results[idx] = testSingleTargetWithModel(d, model)
		}(i, def)
	}
	wg.Wait()

	connectivityMu.Lock()
	for _, r := range results {
		lastTestedResults[r.ID] = r
	}
	lastConnectivityCheck = time.Now()
	connectivityMu.Unlock()

	return results
}

func handleGetConnectivity(activeConfigFile string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		connectivityMu.RLock()
		needProbe := len(lastTestedResults) == 0 || time.Since(lastConnectivityCheck) > 20*time.Second
		connectivityMu.RUnlock()

		if needProbe {
			list := runAllConnectivityProbes(activeConfigFile)
			writeJSON(w, http.StatusOK, map[string]any{"targets": list})
			return
		}

		defs := getAllConnectivityDefinitions(activeConfigFile)
		connectivityMu.RLock()
		defer connectivityMu.RUnlock()

		var list []ConnectivityTarget
		for _, def := range defs {
			if item, exists := lastTestedResults[def.ID]; exists {
				item.Custom = def.Custom
				list = append(list, item)
			} else {
				list = append(list, def)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"targets": list})
	}
}

func handleTestConnectivity(activeConfigFile string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"` // "all" or specific target id
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		targetID := strings.TrimSpace(req.Target)
		if targetID == "" || targetID == "all" {
			tested := runAllConnectivityProbes(activeConfigFile)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"results": tested,
			})
			return
		}

		var tested []ConnectivityTarget
		for _, def := range getAllConnectivityDefinitions(activeConfigFile) {
			if targetID == def.ID {
				testedItem := testSingleTarget(def, activeConfigFile)
				connectivityMu.Lock()
				lastTestedResults[def.ID] = testedItem
				connectivityMu.Unlock()
				tested = append(tested, testedItem)
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"results": tested,
		})
	}
}

func handleAddConnectivityTarget(activeConfigFile string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name        string `json:"name"`
			Url         string `json:"url"`
			Category    string `json:"category"`
			ExpectedOut string `json:"expectedOut"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效请求参数"})
			return
		}
		name := strings.TrimSpace(req.Name)
		rawURL := strings.TrimSpace(req.Url)
		if name == "" || rawURL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "名称与 URL 不能为空"})
			return
		}
		if !strings.HasPrefix(rawURL, "http://") && !strings.HasPrefix(rawURL, "https://") {
			rawURL = "https://" + rawURL
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.Hostname() == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请输入合法的 HTTP/HTTPS 地址"})
			return
		}
		cat := strings.TrimSpace(req.Category)
		if cat == "" {
			cat = "自定义"
		}
		exp := strings.TrimSpace(req.ExpectedOut)
		if exp == "" {
			exp = "代理分流 (proxy)"
		}

		customList := loadCustomConnectivityTargets(activeConfigFile)
		if len(customList) >= 20 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "最多支持 20 个自定义检测目标"})
			return
		}

		newItem := ConnectivityTarget{
			ID:          "custom_" + generateRandomHex(4),
			Name:        name,
			Category:    cat,
			Url:         rawURL,
			ExpectedOut: exp,
			Custom:      true,
			Status:      "error",
			Latency:     -1,
			Message:     "尚未检测",
		}
		customList = append(customList, newItem)
		if err := saveCustomConnectivityTargets(activeConfigFile, customList); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存自定义检测目标失败: " + err.Error()})
			return
		}

		tested := testSingleTarget(newItem, activeConfigFile)
		connectivityMu.Lock()
		lastTestedResults[tested.ID] = tested
		connectivityMu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"target": tested,
		})
	}
}

func handleDeleteConnectivityTarget(activeConfigFile string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("id"))
		if id == "" || !strings.HasPrefix(id, "custom_") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "仅支持删除自定义检测目标"})
			return
		}
		customList := loadCustomConnectivityTargets(activeConfigFile)
		filtered := make([]ConnectivityTarget, 0, len(customList))
		removed := false
		for _, item := range customList {
			if item.ID == id {
				removed = true
				continue
			}
			filtered = append(filtered, item)
		}
		if !removed {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "未找到该自定义检测目标"})
			return
		}
		if err := saveCustomConnectivityTargets(activeConfigFile, filtered); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "删除失败: " + err.Error()})
			return
		}
		connectivityMu.Lock()
		delete(lastTestedResults, id)
		connectivityMu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
	}
}

func probePlainIPFromEndpoints(ctx context.Context, endpoints []string) EgressIPInfo {
	client := &http.Client{
		Timeout: 4 * time.Second,
		Transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			TLSHandshakeTimeout: 3 * time.Second,
			DisableKeepAlives:   true,
		},
	}
	var lastErr string
	for _, ep := range endpoints {
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, "GET", ep, nil)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		req.Header.Set("User-Agent", "curl/8.5 daex/egress")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			lastErr = fmt.Sprintf("HTTP %d", resp.StatusCode)
			continue
		}
		rawIP := strings.TrimSpace(string(body))
		ip := net.ParseIP(rawIP)
		if ip == nil {
			lastErr = "invalid IP response"
			continue
		}
		lat := int(time.Since(start).Milliseconds())
		if lat <= 0 {
			lat = 1
		}
		country, flag := "未知", "🌐"
		if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{ip}); ccMap != nil {
			if cc := ccMap[ip.String()]; cc != "" {
				if name, fl, ok := countryInfoFromISO(cc); ok {
					country, flag = name, fl
				}
			}
		}
		u, _ := url.Parse(ep)
		src := ep
		if u != nil && u.Hostname() != "" {
			src = u.Hostname()
		}
		return EgressIPInfo{
			IP:      ip.String(),
			Country: country,
			Flag:    flag,
			Source:  src,
			Latency: lat,
		}
	}
	return EgressIPInfo{
		Country: "探测失败",
		Flag:    "⚠️",
		Error:   classifyProbeError(lastErr),
	}
}

var (
	egressCacheMu   sync.Mutex
	egressCacheResp *EgressCheckResponse
	egressCacheAt   time.Time
)

const egressCacheTTL = 60 * time.Second

func invalidateEgressCache() {
	egressCacheMu.Lock()
	egressCacheResp = nil
	egressCacheAt = time.Time{}
	egressCacheMu.Unlock()
}

func handleCheckEgressIP() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
		if !force {
			egressCacheMu.Lock()
			if egressCacheResp != nil && time.Since(egressCacheAt) < egressCacheTTL {
				cached := *egressCacheResp
				egressCacheMu.Unlock()
				writeJSON(w, http.StatusOK, cached)
				return
			}
			egressCacheMu.Unlock()
		}

		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()

		var proxyInfo, directInfo EgressIPInfo
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			proxyInfo = probePlainIPFromEndpoints(ctx, []string{
				"https://api.ipify.org",
				"https://icanhazip.com",
				"https://ifconfig.me/ip",
			})
		}()
		go func() {
			defer wg.Done()
			directInfo = probePlainIPFromEndpoints(ctx, []string{
				"https://4.ipw.cn",
				"https://myip.ipip.net/s",
			})
		}()
		wg.Wait()

		resp := EgressCheckResponse{
			Proxy:     proxyInfo,
			Direct:    directInfo,
			CheckedAt: time.Now().Format("15:04:05"),
		}
		if proxyInfo.IP != "" || directInfo.IP != "" {
			egressCacheMu.Lock()
			respCopy := resp
			egressCacheResp = &respCopy
			egressCacheAt = time.Now()
			egressCacheMu.Unlock()
		}

		writeJSON(w, http.StatusOK, resp)
	}
}
