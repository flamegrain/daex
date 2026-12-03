package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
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
	MatchedGroup string `json:"matchedGroup,omitempty"`
	Diagnosis    string `json:"diagnosis,omitempty"`
	Status       string `json:"status"`  // "ok", "error"
	Latency      int    `json:"latency"` // ms (-1 if unreachable)
	HttpCode     int    `json:"httpCode"`
	Message      string `json:"message"`
	LastTested   string `json:"lastTested"`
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

func runAllConnectivityProbes(activeConfigFile string) []ConnectivityTarget {
	model := loadConfigModelForRouting(activeConfigFile)
	results := make([]ConnectivityTarget, len(targetDefinitions))
	var wg sync.WaitGroup
	for i, def := range targetDefinitions {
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

		connectivityMu.RLock()
		defer connectivityMu.RUnlock()

		var list []ConnectivityTarget
		for _, def := range targetDefinitions {
			if item, exists := lastTestedResults[def.ID]; exists {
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
		for _, def := range targetDefinitions {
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
