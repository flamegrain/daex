package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// UnlockProbeItem represents a single real HTTP/TLS service unlock probe result.
type UnlockProbeItem struct {
	Service   string `json:"service"`   // "google" | "openai" | "claude" | "youtube" | "netflix"
	Name      string `json:"name"`      // Human-friendly service name
	Status    string `json:"status"`    // "unlocked" | "full" | "originals" | "blocked" | "error"
	Region    string `json:"region,omitempty"`
	LatencyMs int64  `json:"latencyMs"`
	Detail    string `json:"detail,omitempty"`
}

// UnlockCheckResponse aggregates end-to-end exit unlock probes & egress identity.
type UnlockCheckResponse struct {
	OK        bool              `json:"ok"`
	CheckedAt string            `json:"checkedAt"`
	EgressIP  string            `json:"egressIp,omitempty"`
	Country   string            `json:"country,omitempty"`
	ISP       string            `json:"isp,omitempty"`
	Items     []UnlockProbeItem `json:"items"`
}

const probeBrowserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var ytRegionRe = regexp.MustCompile(`"(?:countryCode|INNERTUBE_CONTEXT_GL)":"([A-Z]{2})"`)

func newUnlockHTTPClient() *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func probeGetBody(ctx context.Context, client *http.Client, targetURL string, maxBytes int64) (int, string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return 0, "", 0, err
	}
	req.Header.Set("User-Agent", probeBrowserUA)
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")

	start := time.Now()
	resp, err := client.Do(req)
	lat := time.Since(start).Milliseconds()
	if err != nil {
		return 0, "", lat, err
	}
	defer resp.Body.Close()

	var body string
	if maxBytes > 0 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
		body = string(b)
	}
	return resp.StatusCode, body, lat, nil
}

func parseCloudflareTrace(body string) map[string]string {
	res := make(map[string]string)
	for _, line := range strings.Split(body, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok {
			res[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return res
}

func probeGoogle(ctx context.Context, client *http.Client) UnlockProbeItem {
	item := UnlockProbeItem{Service: "google", Name: "Google"}
	code, _, lat, err := probeGetBody(ctx, client, "https://www.google.com/generate_204", 0)
	item.LatencyMs = lat
	if err != nil {
		item.Status = "error"
		item.Detail = err.Error()
		return item
	}
	if code == http.StatusNoContent || code == http.StatusOK {
		item.Status = "unlocked"
		item.Detail = fmt.Sprintf("HTTP %d", code)
		return item
	}
	item.Status = "blocked"
	item.Detail = fmt.Sprintf("HTTP %d", code)
	return item
}

func probeOpenAI(ctx context.Context, client *http.Client) UnlockProbeItem {
	item := UnlockProbeItem{Service: "openai", Name: "ChatGPT / OpenAI"}
	code, body, lat, err := probeGetBody(ctx, client, "https://chatgpt.com/cdn-cgi/trace", 4096)
	item.LatencyMs = lat
	if err != nil {
		item.Status = "error"
		item.Detail = err.Error()
		return item
	}
	trace := parseCloudflareTrace(body)
	loc := strings.ToUpper(trace["loc"])
	item.Region = loc

	// Known OpenAI unsupported jurisdictions
	unsupported := map[string]bool{
		"CN": true, "HK": true, "MO": true, "RU": true, "BY": true,
		"IR": true, "KP": true, "SY": true, "CU": true, "VE": true,
	}
	if loc != "" && unsupported[loc] {
		item.Status = "blocked"
		item.Detail = fmt.Sprintf("Region %s unsupported", loc)
		return item
	}

	// Probe API gateway to confirm non-403 reachability (401 Unauthorized = API reachable & unblocked)
	apiCode, _, apiLat, apiErr := probeGetBody(ctx, client, "https://api.openai.com/v1/models", 512)
	if apiLat > 0 {
		item.LatencyMs = apiLat
	}
	if apiErr != nil {
		if code == http.StatusOK && loc != "" {
			item.Status = "unlocked"
			item.Detail = fmt.Sprintf("Web reachable (%s)", loc)
			return item
		}
		item.Status = "error"
		item.Detail = apiErr.Error()
		return item
	}
	if apiCode == http.StatusUnauthorized || apiCode == http.StatusOK {
		item.Status = "unlocked"
		item.Detail = fmt.Sprintf("API HTTP %d", apiCode)
		return item
	}
	item.Status = "blocked"
	item.Detail = fmt.Sprintf("API HTTP %d", apiCode)
	return item
}

func probeClaude(ctx context.Context, client *http.Client) UnlockProbeItem {
	item := UnlockProbeItem{Service: "claude", Name: "Claude"}
	code, body, lat, err := probeGetBody(ctx, client, "https://claude.ai/cdn-cgi/trace", 4096)
	item.LatencyMs = lat
	if err != nil {
		item.Status = "error"
		item.Detail = err.Error()
		return item
	}
	trace := parseCloudflareTrace(body)
	loc := strings.ToUpper(trace["loc"])
	item.Region = loc

	unsupported := map[string]bool{
		"CN": true, "HK": true, "MO": true, "RU": true, "BY": true,
		"IR": true, "KP": true, "SY": true, "CU": true,
	}
	if loc != "" && unsupported[loc] {
		item.Status = "blocked"
		item.Detail = fmt.Sprintf("Region %s unsupported", loc)
		return item
	}
	if code == http.StatusOK && loc != "" {
		item.Status = "unlocked"
		item.Detail = fmt.Sprintf("CF edge %s", trace["colo"])
		return item
	}
	item.Status = "blocked"
	item.Detail = fmt.Sprintf("HTTP %d", code)
	return item
}

func probeYouTube(ctx context.Context, client *http.Client) UnlockProbeItem {
	item := UnlockProbeItem{Service: "youtube", Name: "YouTube"}
	code, body, lat, err := probeGetBody(ctx, client, "https://www.youtube.com/premium", 65536)
	item.LatencyMs = lat
	if err != nil {
		item.Status = "error"
		item.Detail = err.Error()
		return item
	}
	if m := ytRegionRe.FindStringSubmatch(body); len(m) == 2 {
		item.Region = m[1]
	}
	if code >= 200 && code < 400 {
		if strings.Contains(body, "YouTube Premium is not available in your country") {
			item.Status = "blocked"
			item.Detail = "Premium unavailable"
			return item
		}
		item.Status = "unlocked"
		if item.Region != "" {
			item.Detail = fmt.Sprintf("Region %s", item.Region)
		} else {
			item.Detail = fmt.Sprintf("HTTP %d", code)
		}
		return item
	}
	item.Status = "blocked"
	item.Detail = fmt.Sprintf("HTTP %d", code)
	return item
}

func probeNetflix(ctx context.Context, client *http.Client) UnlockProbeItem {
	item := UnlockProbeItem{Service: "netflix", Name: "Netflix"}
	// 80018499 = Netflix Original; 70143836 = Licensed non-original (Breaking Bad)
	origCode, _, lat1, err1 := probeGetBody(ctx, client, "https://www.netflix.com/title/80018499", 4096)
	item.LatencyMs = lat1
	if err1 != nil {
		item.Status = "error"
		item.Detail = err1.Error()
		return item
	}
	if origCode == http.StatusForbidden || origCode == http.StatusNotFound {
		item.Status = "blocked"
		item.Detail = fmt.Sprintf("HTTP %d", origCode)
		return item
	}
	licCode, _, lat2, err2 := probeGetBody(ctx, client, "https://www.netflix.com/title/70143836", 4096)
	if lat2 > 0 {
		item.LatencyMs = (lat1 + lat2) / 2
	}
	if err2 != nil {
		item.Status = "originals"
		item.Detail = "Originals reachable"
		return item
	}
	if licCode == http.StatusOK {
		item.Status = "full"
		item.Detail = "Full catalog"
		return item
	}
	if origCode == http.StatusOK {
		item.Status = "originals"
		item.Detail = "Originals only"
		return item
	}
	item.Status = "blocked"
	item.Detail = fmt.Sprintf("HTTP %d/%d", origCode, licCode)
	return item
}

func probeEgressSummary(ctx context.Context, client *http.Client) (ip, country, isp string) {
	code, body, _, err := probeGetBody(ctx, client, "https://ipwho.is/", 8192)
	if err == nil && code == http.StatusOK {
		var r struct {
			Success     bool   `json:"success"`
			IP          string `json:"ip"`
			Country     string `json:"country"`
			CountryCode string `json:"country_code"`
			Connection  struct {
				ISP string `json:"isp"`
				Org string `json:"org"`
			} `json:"connection"`
		}
		if json.Unmarshal([]byte(body), &r) == nil && r.Success && r.IP != "" {
			c := r.CountryCode
			if r.Country != "" {
				c = fmt.Sprintf("%s (%s)", r.Country, r.CountryCode)
			}
			org := r.Connection.ISP
			if org == "" {
				org = r.Connection.Org
			}
			return r.IP, c, org
		}
	}
	code2, body2, _, err2 := probeGetBody(ctx, client, "https://ipinfo.io/json", 4096)
	if err2 == nil && code2 == http.StatusOK {
		var r struct {
			IP      string `json:"ip"`
			Country string `json:"country"`
			Org     string `json:"org"`
		}
		if json.Unmarshal([]byte(body2), &r) == nil && r.IP != "" {
			return r.IP, r.Country, r.Org
		}
	}
	return "", "", ""
}

func handleUnlockCheck() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()

		client := newUnlockHTTPClient()
		items := make([]UnlockProbeItem, 5)
		var ip, country, isp string

		var wg sync.WaitGroup
		wg.Add(6)
		go func() {
			defer wg.Done()
			ip, country, isp = probeEgressSummary(ctx, client)
		}()
		go func() {
			defer wg.Done()
			items[0] = probeGoogle(ctx, client)
		}()
		go func() {
			defer wg.Done()
			items[1] = probeOpenAI(ctx, client)
		}()
		go func() {
			defer wg.Done()
			items[2] = probeClaude(ctx, client)
		}()
		go func() {
			defer wg.Done()
			items[3] = probeYouTube(ctx, client)
		}()
		go func() {
			defer wg.Done()
			items[4] = probeNetflix(ctx, client)
		}()
		wg.Wait()

		writeJSON(w, http.StatusOK, UnlockCheckResponse{
			OK:        true,
			CheckedAt: time.Now().Format("2006-01-02 15:04:05"),
			EgressIP:  ip,
			Country:   country,
			ISP:       isp,
			Items:     items,
		})
	}
}
