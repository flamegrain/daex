package main

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MosDNSGeoConfig stores scheduled update settings for MosDNS GeoIP, GeoSite, and Adblock text files.
type MosDNSGeoConfig struct {
	AutoUpdate    bool   `json:"autoUpdate"`
	UpdateCycle   string `json:"updateCycle"` // "daily" | "sunday" | "monday" | "tuesday" | "wednesday" | "thursday" | "friday" | "saturday"
	UpdateHour    int    `json:"updateHour"`  // 0 - 23
	GeoIPType     string `json:"geoipType"`   // "lite" | "full"
	GitHubProxy   string `json:"githubProxy"` // "" or proxy prefix e.g. "https://ghfast.top/"
	LastUpdatedAt string `json:"lastUpdatedAt,omitempty"`
	LastStatus    string `json:"lastStatus,omitempty"`
}

type MosDNSGeoFileStatus struct {
	Key         string `json:"key"`
	FileName    string `json:"fileName"`
	Path        string `json:"path"`
	Exists      bool   `json:"exists"`
	SizeBytes   int64  `json:"sizeBytes"`
	SizeLabel   string `json:"sizeLabel"`
	EntryCount  int    `json:"entryCount"`
	UpdatedAt   string `json:"updatedAt"`
}

// MosDNSQueryLogEntry represents one parsed DNS query from MosDNS query_summary logs.
type MosDNSQueryLogEntry struct {
	ID        uint64  `json:"id"`
	Time      string  `json:"time"`
	ClientIP  string  `json:"clientIp"`
	Domain    string  `json:"domain"`
	QType     string  `json:"qtype"`
	Status    string  `json:"status"` // "BLOCKED" | "CACHED" | "LOCAL" | "REMOTE" | "DAE" | "HOSTS" | "ERROR"
	Answer    string  `json:"answer"`
	ElapsedMs float64 `json:"elapsedMs"`
}

type MosDNSTopItem struct {
	Name  string `json:"name"`
	Count uint64 `json:"count"`
}

type MosDNSSparkPoint struct {
	Timestamp   int64   `json:"ts"`
	QPS         float64 `json:"qps"`
	BlockedRate float64 `json:"blockedRate"`
	CacheRate   float64 `json:"cacheRate"`
	LatencyMs   float64 `json:"latencyMs"`
}

type MosDNSStatsResponse struct {
	TotalQueries     uint64                `json:"totalQueries"`
	BlockedTotal     uint64                `json:"blockedTotal"`
	BlockedPercent   float64               `json:"blockedPercent"`
	CacheHits        uint64                `json:"cacheHits"`
	CacheHitPercent  float64               `json:"cacheHitPercent"`
	CacheSizeCurrent uint64                `json:"cacheSizeCurrent"`
	AvgLatencyMs     float64               `json:"avgLatencyMs"`
	CurrentQPS       float64               `json:"currentQps"`
	MetricsSource    string                `json:"metricsSource"` // "prometheus" | "log" | "none"
	History          []MosDNSSparkPoint    `json:"history"`
	TopDomains       []MosDNSTopItem       `json:"topDomains"`
	TopBlocked       []MosDNSTopItem       `json:"topBlocked"`
	TopClients       []MosDNSTopItem       `json:"topClients"`
	RecentQueries    []MosDNSQueryLogEntry `json:"recentQueries"`
	UpdatedAt        string                `json:"updatedAt"`
}

// mosdnsTelemetry manages bounded in-memory metrics history, log tailer state, and Top-10 counters.
type mosdnsTelemetry struct {
	mu sync.RWMutex

	// Prometheus last sample for delta QPS
	promAvailable    bool
	promTotal        uint64
	promBlocked      uint64
	promCacheHit     uint64
	promCacheQuery   uint64
	promCacheSize    uint64
	promLatencySumMs float64
	promLatencyCount uint64
	lastSampleAt     time.Time
	lastSampleTotal  uint64
	currentQPS       float64

	// Sparkline history (max 30 points)
	history []MosDNSSparkPoint

	// Log tailer state
	logPath       string
	logOffset     int64
	nextQueryID   uint64
	logTotal      uint64
	logBlocked    uint64
	logCached     uint64
	logLatencySum float64

	// Bounded recent query ring (newest last, max 500)
	recent []MosDNSQueryLogEntry

	// Bounded Top-K maps (capped to prevent unbounded RAM on low-mem routers)
	domainCounts  map[string]uint64
	blockedCounts map[string]uint64
	clientCounts  map[string]uint64
}

const (
	mosdnsMaxRecentQueries = 500
	mosdnsMaxSparkPoints   = 30
	mosdnsMaxTopMapKeys    = 2000
)

var mosdnsStats = &mosdnsTelemetry{
	history:       make([]MosDNSSparkPoint, 0, mosdnsMaxSparkPoints),
	recent:        make([]MosDNSQueryLogEntry, 0, mosdnsMaxRecentQueries),
	domainCounts:  make(map[string]uint64),
	blockedCounts: make(map[string]uint64),
	clientCounts:  make(map[string]uint64),
}

func (m *mosdnsTelemetry) clearQueryStats() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.recent = m.recent[:0]
	m.domainCounts = make(map[string]uint64)
	m.blockedCounts = make(map[string]uint64)
	m.clientCounts = make(map[string]uint64)
	m.logTotal = 0
	m.logBlocked = 0
	m.logCached = 0
	m.logLatencySum = 0
}

func (m *mosdnsTelemetry) scrapePrometheus(ctx context.Context, apiAddr string) bool {
	if strings.TrimSpace(apiAddr) == "" {
		return false
	}
	u := apiAddr
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		if strings.HasPrefix(u, ":") {
			u = "http://127.0.0.1" + u
		} else {
			u = "http://" + u
		}
	}
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(c, http.MethodGet, strings.TrimRight(u, "/")+"/metrics", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return false
	}

	parsed := parseMosDNSPrometheusMetrics(string(body))
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.promAvailable = true
	if !m.lastSampleAt.IsZero() && parsed.total >= m.lastSampleTotal {
		dt := now.Sub(m.lastSampleAt).Seconds()
		if dt >= 0.5 {
			m.currentQPS = float64(parsed.total-m.lastSampleTotal) / dt
		}
	} else {
		m.currentQPS = 0
	}
	m.lastSampleAt = now
	m.lastSampleTotal = parsed.total

	m.promTotal = parsed.total
	m.promBlocked = parsed.blocked
	m.promCacheHit = parsed.cacheHit + parsed.cacheLazyHit
	m.promCacheQuery = parsed.cacheQuery
	m.promCacheSize = parsed.cacheSize
	m.promLatencySumMs = parsed.latencySumMs
	m.promLatencyCount = parsed.latencyCount

	avgMs := 0.0
	if m.promLatencyCount > 0 {
		avgMs = m.promLatencySumMs / float64(m.promLatencyCount)
	}
	blkPct := 0.0
	if m.promTotal > 0 {
		blkPct = float64(m.promBlocked) * 100.0 / float64(m.promTotal)
	}
	cacheDenom := m.promCacheQuery
	if cacheDenom == 0 {
		cacheDenom = m.promTotal
	}
	cachePct := 0.0
	if cacheDenom > 0 {
		cachePct = float64(m.promCacheHit) * 100.0 / float64(cacheDenom)
		if cachePct > 100 {
			cachePct = 100
		}
	}

	pt := MosDNSSparkPoint{
		Timestamp:   now.Unix(),
		QPS:         round2(m.currentQPS),
		BlockedRate: round2(blkPct),
		CacheRate:   round2(cachePct),
		LatencyMs:   round2(avgMs),
	}
	if len(m.history) >= mosdnsMaxSparkPoints {
		copy(m.history, m.history[1:])
		m.history[len(m.history)-1] = pt
	} else {
		m.history = append(m.history, pt)
	}
	return true
}

type parsedPromMetrics struct {
	total        uint64
	blocked      uint64
	cacheHit     uint64
	cacheLazyHit uint64
	cacheQuery   uint64
	cacheSize    uint64
	latencySumMs float64
	latencyCount uint64
}

func parseMosDNSPrometheusMetrics(text string) parsedPromMetrics {
	var p parsedPromMetrics
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		metric := fields[0]
		val, err := strconv.ParseFloat(fields[len(fields)-1], 64)
		if err != nil {
			continue
		}
		switch {
		case strings.HasPrefix(metric, `mosdns_metrics_collector_query_total{name="all"}`):
			p.total = uint64(val)
		case strings.HasPrefix(metric, `mosdns_metrics_collector_query_total{name="blocked"}`):
			p.blocked = uint64(val)
		case strings.HasPrefix(metric, `mosdns_metrics_collector_response_latency_millisecond_sum{name="all"}`):
			p.latencySumMs = val
		case strings.HasPrefix(metric, `mosdns_metrics_collector_response_latency_millisecond_count{name="all"}`):
			p.latencyCount = uint64(val)
		case strings.HasPrefix(metric, "mosdns_cache_hit_total{"):
			p.cacheHit += uint64(val)
		case strings.HasPrefix(metric, "mosdns_cache_lazy_hit_total{"):
			p.cacheLazyHit += uint64(val)
		case strings.HasPrefix(metric, "mosdns_cache_query_total{"):
			p.cacheQuery += uint64(val)
		case strings.HasPrefix(metric, "mosdns_cache_size_current{"):
			p.cacheSize += uint64(val)
		}
	}
	return p
}

// ingestLogFile reads newly appended lines from MosDNS's log file and enforces max size rotation.
func (m *mosdnsTelemetry) ingestLogFile(logPath string, maxSizeMB int) {
	if strings.TrimSpace(logPath) == "" {
		return
	}
	fi, err := os.Stat(logPath)
	if err != nil || fi.IsDir() {
		return
	}

	m.mu.Lock()
	if m.logPath != logPath {
		m.logPath = logPath
		// Start near tail (last 256KB) on initial attach so we capture recent history without stalling startup
		if fi.Size() > 256*1024 {
			m.logOffset = fi.Size() - 256*1024
		} else {
			m.logOffset = 0
		}
	}
	if fi.Size() < m.logOffset {
		m.logOffset = 0
	}
	startOffset := m.logOffset
	m.mu.Unlock()

	if fi.Size() == startOffset {
		return
	}

	f, err := os.Open(logPath)
	if err != nil {
		return
	}
	if startOffset > 0 {
		_, _ = f.Seek(startOffset, io.SeekStart)
	}
	// Read up to 1MB per tick
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	_ = f.Close()
	if err != nil || len(data) == 0 {
		return
	}

	// Only consume up to the last newline so partial lines aren't split
	lastNL := strings.LastIndexByte(string(data), '\n')
	if lastNL < 0 {
		return
	}
	consumed := int64(lastNL + 1)
	chunk := string(data[:consumed])

	entries := make([]MosDNSQueryLogEntry, 0, 32)
	for _, line := range strings.Split(chunk, "\n") {
		if entry, ok := parseMosDNSQuerySummaryLine(line); ok {
			entries = append(entries, entry)
		}
	}

	m.mu.Lock()
	m.logOffset = startOffset + consumed
	for _, e := range entries {
		m.nextQueryID++
		e.ID = m.nextQueryID
		m.logTotal++
		m.logLatencySum += e.ElapsedMs
		if e.Status == "BLOCKED" {
			m.logBlocked++
			incrementCapped(m.blockedCounts, e.Domain, mosdnsMaxTopMapKeys)
		} else if e.Status == "CACHED" {
			m.logCached++
		}
		incrementCapped(m.domainCounts, e.Domain, mosdnsMaxTopMapKeys)
		clientLabel := e.ClientIP
		if clientLabel == "127.0.0.1" || clientLabel == "::1" {
			clientLabel = "localhost (" + clientLabel + ")"
		}
		incrementCapped(m.clientCounts, clientLabel, mosdnsMaxTopMapKeys)

		if len(m.recent) >= mosdnsMaxRecentQueries {
			copy(m.recent, m.recent[1:])
			m.recent[len(m.recent)-1] = e
		} else {
			m.recent = append(m.recent, e)
		}
	}
	m.mu.Unlock()

	// Enforce log file max size limit (configured in MB) by truncating if exceeded
	if maxSizeMB > 0 && fi.Size() > int64(maxSizeMB)*1024*1024 {
		if truncErr := os.Truncate(logPath, 0); truncErr == nil {
			m.mu.Lock()
			m.logOffset = 0
			m.mu.Unlock()
		}
	}
}

func incrementCapped(mp map[string]uint64, key string, capKeys int) {
	if key == "" {
		return
	}
	if _, exists := mp[key]; exists || len(mp) < capKeys {
		mp[key]++
	}
}

func dnsQTypeName(code int) string {
	switch code {
	case 1:
		return "A"
	case 2:
		return "NS"
	case 5:
		return "CNAME"
	case 6:
		return "SOA"
	case 12:
		return "PTR"
	case 15:
		return "MX"
	case 16:
		return "TXT"
	case 28:
		return "AAAA"
	case 33:
		return "SRV"
	case 64:
		return "SVCB"
	case 65:
		return "HTTPS"
	case 255:
		return "ANY"
	default:
		return fmt.Sprintf("TYPE%d", code)
	}
}

func parseElapsedToMs(raw string) float64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	if d, err := time.ParseDuration(raw); err == nil {
		return round2(float64(d.Microseconds()) / 1000.0)
	}
	return 0
}

// parseMosDNSQuerySummaryLine parses MosDNS v5 zap tab-separated query_summary log lines:
// 2026-12-16T19:29:10.758+0800\tINFO\tmain_seq.r1\tblocked\t{"uqid": 1, "client": "127.0.0.1", "qname": "blocked.test.", "qtype": 1, "qclass": 1, "rcode": 0, "elapsed": "80.32µs"}
func parseMosDNSQuerySummaryLine(line string) (MosDNSQueryLogEntry, bool) {
	line = strings.TrimSpace(line)
	if line == "" || !strings.Contains(line, `"qname"`) {
		return MosDNSQueryLogEntry{}, false
	}
	jsonStart := strings.IndexByte(line, '{')
	if jsonStart < 0 {
		return MosDNSQueryLogEntry{}, false
	}

	prefix := strings.TrimSpace(line[:jsonStart])
	parts := strings.Split(prefix, "\t")
	tsStr := ""
	tagStr := ""
	if len(parts) >= 1 {
		if t, err := time.Parse("2006-01-02T15:04:05.000-0700", parts[0]); err == nil {
			tsStr = t.Format("15:04:05")
		} else if len(parts[0]) >= 19 {
			tsStr = parts[0][11:19]
		} else {
			tsStr = parts[0]
		}
	}
	if len(parts) >= 4 {
		tagStr = strings.ToLower(strings.TrimSpace(parts[3]))
	}

	var payload struct {
		Client  string `json:"client"`
		QName   string `json:"qname"`
		QType   int    `json:"qtype"`
		RCode   int    `json:"rcode"`
		Elapsed string `json:"elapsed"`
		Resp    string `json:"resp"`
		Error   string `json:"error"`
	}
	if err := json.Unmarshal([]byte(line[jsonStart:]), &payload); err != nil || payload.QName == "" {
		return MosDNSQueryLogEntry{}, false
	}

	qtypeName := dnsQTypeName(payload.QType)
	status := "LOCAL"
	answer := "NOERROR"
	switch tagStr {
	case "blocked":
		status = "BLOCKED"
		if payload.RCode == 3 {
			answer = "NXDOMAIN"
		} else {
			answer = fmt.Sprintf("0.0.0.0 (%s)", qtypeName)
		}
	case "cached":
		status = "CACHED"
		answer = fmt.Sprintf("CACHE HIT (%s)", qtypeName)
	case "local":
		status = "LOCAL"
		answer = fmt.Sprintf("LOCAL DNS (%s)", qtypeName)
	case "remote":
		status = "REMOTE"
		answer = fmt.Sprintf("REMOTE DNS (%s)", qtypeName)
	case "dae":
		status = "DAE"
		answer = fmt.Sprintf("DAE DNS (%s)", qtypeName)
	case "hosts":
		status = "HOSTS"
		answer = fmt.Sprintf("HOSTS (%s)", qtypeName)
	default:
		if payload.RCode != 0 {
			status = "ERROR"
			answer = fmt.Sprintf("RCODE %d", payload.RCode)
		}
	}
	if payload.Error != "" || payload.RCode == 2 {
		status = "ERROR"
		if payload.Error != "" {
			answer = payload.Error
		} else {
			answer = "SERVFAIL"
		}
	}
	if payload.Resp != "" {
		answer = payload.Resp
	}

	client := payload.Client
	if client == "" {
		client = "127.0.0.1"
	}

	return MosDNSQueryLogEntry{
		Time:      tsStr,
		ClientIP:  client,
		Domain:    payload.QName,
		QType:     qtypeName,
		Status:    status,
		Answer:    answer,
		ElapsedMs: parseElapsedToMs(payload.Elapsed),
	}, true
}

func topNFromMap(mp map[string]uint64, n int) []MosDNSTopItem {
	items := make([]MosDNSTopItem, 0, len(mp))
	for k, v := range mp {
		items = append(items, MosDNSTopItem{Name: k, Count: v})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return items[i].Name < items[j].Name
	})
	if len(items) > n {
		items = items[:n]
	}
	return items
}

func (m *mosdnsTelemetry) snapshot(searchQuery, statusFilter string, limit int) MosDNSStatsResponse {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if limit <= 0 || limit > mosdnsMaxRecentQueries {
		limit = 100
	}

	var total, blocked, cacheHits, cacheSize uint64
	var blockedPct, cachePct, avgLatency, qps float64
	src := "none"

	if m.promAvailable && m.promTotal >= m.logTotal {
		src = "prometheus"
		total = m.promTotal
		blocked = m.promBlocked
		cacheHits = m.promCacheHit
		cacheSize = m.promCacheSize
		qps = m.currentQPS
		if m.promLatencyCount > 0 {
			avgLatency = m.promLatencySumMs / float64(m.promLatencyCount)
		}
		if total > 0 {
			blockedPct = float64(blocked) * 100.0 / float64(total)
		}
		denom := m.promCacheQuery
		if denom == 0 {
			denom = total
		}
		if denom > 0 {
			cachePct = float64(cacheHits) * 100.0 / float64(denom)
			if cachePct > 100 {
				cachePct = 100
			}
		}
	} else if m.logTotal > 0 {
		src = "log"
		total = m.logTotal
		blocked = m.logBlocked
		cacheHits = m.logCached
		avgLatency = m.logLatencySum / float64(m.logTotal)
		blockedPct = float64(blocked) * 100.0 / float64(total)
		cachePct = float64(cacheHits) * 100.0 / float64(total)
	}

	histCopy := make([]MosDNSSparkPoint, len(m.history))
	copy(histCopy, m.history)

	qLower := strings.ToLower(strings.TrimSpace(searchQuery))
	stFilter := strings.ToUpper(strings.TrimSpace(statusFilter))
	recentOut := make([]MosDNSQueryLogEntry, 0, limit)
	for i := len(m.recent) - 1; i >= 0 && len(recentOut) < limit; i-- {
		e := m.recent[i]
		if stFilter != "" && stFilter != "ALL" && e.Status != stFilter {
			continue
		}
		if qLower != "" &&
			!strings.Contains(strings.ToLower(e.Domain), qLower) &&
			!strings.Contains(strings.ToLower(e.ClientIP), qLower) &&
			!strings.Contains(strings.ToLower(e.Answer), qLower) {
			continue
		}
		recentOut = append(recentOut, e)
	}

	return MosDNSStatsResponse{
		TotalQueries:     total,
		BlockedTotal:     blocked,
		BlockedPercent:   round2(blockedPct),
		CacheHits:        cacheHits,
		CacheHitPercent:  round2(cachePct),
		CacheSizeCurrent: cacheSize,
		AvgLatencyMs:     round2(avgLatency),
		CurrentQPS:       round2(qps),
		MetricsSource:    src,
		History:          histCopy,
		TopDomains:       topNFromMap(m.domainCounts, 10),
		TopBlocked:       topNFromMap(m.blockedCounts, 10),
		TopClients:       topNFromMap(m.clientCounts, 10),
		RecentQueries:    recentOut,
		UpdatedAt:        time.Now().Format("15:04:05"),
	}
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100.0
}

// startMosDNSCollector runs a lightweight background loop polling MosDNS /metrics and tailing query logs.
func startMosDNSCollector(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cfg := loadMosDNSConfig(o)
				paths := resolveMosDNSPaths(o)
				if !osServiceIsActive(ctx, paths.ServiceName) {
					continue
				}
				if cfg.APIEnabled && cfg.APIAddress != "" {
					mosdnsStats.scrapePrometheus(ctx, cfg.APIAddress)
				}
				if cfg.LogFile != "" {
					mosdnsStats.ingestLogFile(cfg.LogFile, cfg.LogMaxSizeMB)
				}
			}
		}
	}()
}

// =============================================================================
// MosDNS GeoData & Adblock Updater + Scheduler
// =============================================================================

func defaultMosDNSGeoConfig() MosDNSGeoConfig {
	return MosDNSGeoConfig{
		AutoUpdate:  true,
		UpdateCycle: "sunday",
		UpdateHour:  3,
		GeoIPType:   "lite",
		GitHubProxy: "",
	}
}

func loadMosDNSGeoConfig(o Options) MosDNSGeoConfig {
	paths := resolveMosDNSPaths(o)
	if b, err := os.ReadFile(paths.GeoState); err == nil {
		var cfg MosDNSGeoConfig
		if json.Unmarshal(b, &cfg) == nil && cfg.UpdateCycle != "" {
			if cfg.GeoIPType != "lite" && cfg.GeoIPType != "full" {
				cfg.GeoIPType = "lite"
			}
			return cfg
		}
	}
	return defaultMosDNSGeoConfig()
}

func saveMosDNSGeoConfig(o Options, cfg MosDNSGeoConfig) error {
	paths := resolveMosDNSPaths(o)
	if cfg.GeoIPType != "lite" && cfg.GeoIPType != "full" {
		cfg.GeoIPType = "lite"
	}
	if cfg.UpdateHour < 0 || cfg.UpdateHour > 23 {
		cfg.UpdateHour = 3
	}
	if cfg.UpdateCycle == "" {
		cfg.UpdateCycle = "sunday"
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(paths.GeoState, b, 0600)
}

func listMosDNSGeoFiles(o Options) []MosDNSGeoFileStatus {
	paths := resolveMosDNSPaths(o)
	defs := []struct {
		Key      string
		FileName string
	}{
		{"geoip_cn", "geoip_cn.txt"},
		{"geosite_cn", "geosite_cn.txt"},
		{"geosite_no_cn", "geosite_geolocation-!cn.txt"},
		{"geosite_apple_cn", "geosite_apple_cn.txt"},
		{"geosite_ads", "geosite_category-ads-all.txt"},
		{"cloudflare_cidr", "cloudflare_cidr.txt"},
	}
	out := make([]MosDNSGeoFileStatus, 0, len(defs))
	for _, d := range defs {
		p := filepath.Join(paths.DataDir, d.FileName)
		item := MosDNSGeoFileStatus{
			Key:      d.Key,
			FileName: d.FileName,
			Path:     p,
		}
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			item.Exists = true
			item.SizeBytes = fi.Size()
			item.SizeLabel = formatFileSize(fi.Size())
			item.UpdatedAt = fi.ModTime().Format("2006-01-02 15:04:05")
			item.EntryCount = countActiveRuleLines(p)
		} else {
			item.SizeLabel = "-"
			item.UpdatedAt = "-"
		}
		out = append(out, item)
	}
	return out
}

func countActiveRuleLines(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	n := 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		s := strings.TrimSpace(sc.Text())
		if s != "" && !strings.HasPrefix(s, "#") {
			n++
		}
	}
	return n
}

func buildGitHubMirrorURLs(rawGitHubURL, jsDelivrURL, githubProxy string) []string {
	urls := make([]string, 0, 4)
	proxy := strings.TrimRight(strings.TrimSpace(githubProxy), "/")
	if proxy != "" && rawGitHubURL != "" {
		urls = append(urls, proxy+"/"+rawGitHubURL)
	}
	if jsDelivrURL != "" {
		urls = append(urls, jsDelivrURL)
	}
	if rawGitHubURL != "" {
		urls = append(urls, rawGitHubURL)
		if proxy == "" {
			urls = append(urls, "https://ghfast.top/"+rawGitHubURL)
		}
	}
	return urls
}

// sanitizeMosDNSDomainList normalizes v2ray-rules-dat text rules (e.g. `full:`, `domain:`, `regexp:`, bare domains)
// into clean MosDNS v5 domain_set syntax.
func sanitizeMosDNSDomainList(raw []byte) []byte {
	var sb strings.Builder
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, " #"); idx > 0 {
			line = strings.TrimSpace(line[:idx])
		}
		// Strip unsupported @attr suffixes
		if idx := strings.Index(line, " @"); idx > 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" || strings.HasPrefix(line, "include:") {
			continue
		}
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

func executeMosDNSGeoUpdate(ctx context.Context, o Options, geoCfg MosDNSGeoConfig) UpdateExecutionResult {
	paths := resolveMosDNSPaths(o)
	_ = os.MkdirAll(paths.DataDir, 0755)
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	addLog(fmt.Sprintf("开始更新 MosDNS 数据库 (GeoIP: %s, 反代: %s)...", geoCfg.GeoIPType, func() string {
		if strings.TrimSpace(geoCfg.GitHubProxy) == "" {
			return "未指定"
		}
		return geoCfg.GitHubProxy
	}()))

	type targetSpec struct {
		FileName   string
		Label      string
		RawGitHub  string
		JsDelivr   string
		IsDomain   bool
		MinBytes   int
	}

	targets := []targetSpec{
		{
			FileName:  "geoip_cn.txt",
			Label:     "GeoIP CN",
			RawGitHub: "https://raw.githubusercontent.com/Loyalsoldier/geoip/release/text/cn.txt",
			JsDelivr:  "https://testingcf.jsdelivr.net/gh/Loyalsoldier/geoip@release/text/cn.txt",
			IsDomain:  false,
			MinBytes:  1024,
		},
		{
			FileName:  "geosite_cn.txt",
			Label:     "GeoSite CN (直连域名)",
			RawGitHub: "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/direct-list.txt",
			JsDelivr:  "https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/direct-list.txt",
			IsDomain:  true,
			MinBytes:  4096,
		},
		{
			FileName:  "geosite_geolocation-!cn.txt",
			Label:     "GeoSite 非中国域名 (代理)",
			RawGitHub: "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/proxy-list.txt",
			JsDelivr:  "https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/proxy-list.txt",
			IsDomain:  true,
			MinBytes:  4096,
		},
		{
			FileName:  "geosite_apple_cn.txt",
			Label:     "Apple CN 优化列表",
			RawGitHub: "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/apple-cn.txt",
			JsDelivr:  "https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/apple-cn.txt",
			IsDomain:  true,
			MinBytes:  200,
		},
		{
			FileName:  "geosite_category-ads-all.txt",
			Label:     "广告过滤规则库",
			RawGitHub: "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/reject-list.txt",
			JsDelivr:  "https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/reject-list.txt",
			IsDomain:  true,
			MinBytes:  4096,
		},
	}

	updatedCount := 0
	failedNames := []string{}

	for _, tg := range targets {
		urls := buildGitHubMirrorURLs(tg.RawGitHub, tg.JsDelivr, geoCfg.GitHubProxy)
		addLog(fmt.Sprintf("正在下载 %s (%s)...", tg.Label, tg.FileName))
		var data []byte
		var lastErr error
		for i, u := range urls {
			d, err := downloadFileToMemory(ctx, u)
			if err == nil && len(d) >= tg.MinBytes {
				data = d
				lastErr = nil
				break
			}
			if err != nil {
				lastErr = err
			} else {
				lastErr = fmt.Errorf("文件过小 (%d B)", len(d))
			}
			addLog(fmt.Sprintf("  ↳ 源 [%d/%d] 失败: %v", i+1, len(urls), lastErr))
		}
		if len(data) == 0 {
			addLog(fmt.Sprintf("❌ %s 下载失败: %v", tg.FileName, lastErr))
			failedNames = append(failedNames, tg.FileName)
			continue
		}
		if tg.IsDomain {
			data = sanitizeMosDNSDomainList(data)
		}
		dest := filepath.Join(paths.DataDir, tg.FileName)
		if err := atomicWriteFile(dest, data, 0644); err != nil {
			addLog(fmt.Sprintf("❌ 写入 %s 失败: %v", dest, err))
			failedNames = append(failedNames, tg.FileName)
			continue
		}
		updatedCount++
		addLog(fmt.Sprintf("✓ %s 更新成功 (%s, %d 条)", tg.FileName, formatFileSize(int64(len(data))), countActiveRuleLines(dest)))
	}

	// Also refresh default Cloudflare CIDRs
	cfPath := filepath.Join(paths.DataDir, "cloudflare_cidr.txt")
	if _, err := os.Stat(cfPath); os.IsNotExist(err) {
		_ = atomicWriteFile(cfPath, []byte(defaultCloudflareCIDRs+"\n"), 0644)
	}

	geoCfg.LastUpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	if len(failedNames) == 0 {
		geoCfg.LastStatus = fmt.Sprintf("成功更新 %d 份规则库", updatedCount)
	} else {
		geoCfg.LastStatus = fmt.Sprintf("成功 %d 份，失败: %s", updatedCount, strings.Join(failedNames, ", "))
	}
	_ = saveMosDNSGeoConfig(o, geoCfg)

	// Regenerate preset YAML & restart MosDNS if active and in preset mode so new geodata files take effect immediately
	cfg := loadMosDNSConfig(o)
	if updatedCount > 0 && cfg.ConfigMode == "preset" && osServiceIsActive(ctx, paths.ServiceName) {
		addLog("正在重新生成预设配置并重载 MosDNS 服务...")
		if _, err := applyMosDNSConfig(ctx, o, cfg, false); err != nil {
			addLog("⚠️ 重载 MosDNS 失败: " + err.Error())
		} else {
			addLog("✓ MosDNS 已重载并启用最新数据库")
		}
	}

	success := len(failedNames) == 0
	msg := geoCfg.LastStatus
	return UpdateExecutionResult{
		Success: success,
		Message: msg,
		Logs:    logs,
	}
}

func startMosDNSGeoScheduler(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(30 * time.Minute)
		defer ticker.Stop()
		lastRunDay := ""
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				geoCfg := loadMosDNSGeoConfig(o)
				if !geoCfg.AutoUpdate {
					continue
				}
				dayKey := now.Format("2006-01-02")
				if dayKey == lastRunDay || now.Hour() != geoCfg.UpdateHour {
					continue
				}
				matchDay := geoCfg.UpdateCycle == "daily" || strings.EqualFold(geoCfg.UpdateCycle, now.Weekday().String())
				if !matchDay {
					continue
				}
				lastRunDay = dayKey
				runCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
				res := executeMosDNSGeoUpdate(runCtx, o, geoCfg)
				cancel()
				log.Printf("[MosDNS GeoScheduler] auto-update finished: ok=%v msg=%s", res.Success, res.Message)
			}
		}
	}()
}

// extractBinaryFromZip extracts the named executable from a zip archive using Go stdlib.
func extractBinaryFromZip(zipPath, binaryName string) ([]byte, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if base == binaryName && !f.FileInfo().IsDir() {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 128<<20))
		}
	}
	return nil, fmt.Errorf("未在压缩包中找到可执行文件 %s", binaryName)
}

// =============================================================================
// HTTP API Route Registration
// =============================================================================

func registerMosDNSRoutes(mux *http.ServeMux, o Options) {
	mux.HandleFunc("GET /api/mosdns/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, getMosDNSStatus(r.Context(), o))
	})

	mux.HandleFunc("POST /api/mosdns/service", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数格式错误"})
			return
		}
		paths := resolveMosDNSPaths(o)
		if _, err := os.Stat(paths.BinPath); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "未检测到 mosdns 二进制文件，请先安装 MosDNS"})
			return
		}
		_ = ensureMosDNSServiceUnit(paths)
		out, err := osServiceAction(r.Context(), paths.ServiceName, req.Action)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error":  fmt.Sprintf("执行 mosdns %s 失败: %v", req.Action, err),
				"output": out,
			})
			return
		}
		recordAudit(filepath.Dir(o.DaeConfig), "admin", r.RemoteAddr, "mosdns.service."+req.Action, out, "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": fmt.Sprintf("MosDNS 服务已执行 %s", req.Action),
			"status":  getMosDNSStatus(r.Context(), o),
		})
	})

	mux.HandleFunc("POST /api/mosdns/install", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			GitHubProxy string `json:"githubProxy"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		res, err := installMosDNSOnline(r.Context(), o, req.GitHubProxy)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		recordAudit(filepath.Dir(o.DaeConfig), "admin", r.RemoteAddr, "mosdns.install", fmt.Sprint(res["version"]), "ok")
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /api/mosdns/config", func(w http.ResponseWriter, r *http.Request) {
		paths := resolveMosDNSPaths(o)
		cfg := loadMosDNSConfig(o)
		preview := generateMosDNSPresetYAML(cfg, paths)
		writeJSON(w, http.StatusOK, map[string]any{
			"config":        cfg,
			"generatedYaml": preview,
			"configPath":    paths.ConfigPath,
		})
	})

	mux.HandleFunc("POST /api/mosdns/config", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Config   MosDNSConfig `json:"config"`
			SaveOnly bool         `json:"saveOnly"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "配置参数解析失败: " + err.Error()})
			return
		}
		res, err := applyMosDNSConfig(r.Context(), o, req.Config, req.SaveOnly)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		recordAudit(filepath.Dir(o.DaeConfig), "admin", r.RemoteAddr, "mosdns.config.apply", fmt.Sprintf("mode=%s port=%d saveOnly=%v", req.Config.DaeIntegrationMode, req.Config.ListenPort, req.SaveOnly), "ok")
		res["status"] = getMosDNSStatus(r.Context(), o)
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/mosdns/config/reset", func(w http.ResponseWriter, r *http.Request) {
		cfg := defaultMosDNSConfig()
		if err := saveMosDNSConfigState(o, cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		paths := resolveMosDNSPaths(o)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"config":        cfg,
			"generatedYaml": generateMosDNSPresetYAML(cfg, paths),
			"message":       "已恢复 MosDNS 默认参数（请点击保存并应用生效）",
		})
	})

	mux.HandleFunc("GET /api/mosdns/rules", func(w http.ResponseWriter, r *http.Request) {
		paths := resolveMosDNSPaths(o)
		ensureMosDNSRuleFiles(paths)
		list := make([]MosDNSRuleMeta, 0, len(mosdnsRuleDefs))
		for _, def := range mosdnsRuleDefs {
			p := filepath.Join(paths.RulesDir, def.FileName)
			contentBytes, _ := os.ReadFile(p)
			content := string(contentBytes)
			meta := MosDNSRuleMeta{
				Key:        def.Key,
				FileName:   def.FileName,
				Path:       p,
				Content:    content,
				LineCount:  len(strings.Split(strings.TrimRight(content, "\n"), "\n")),
				EntryCount: countActiveRuleLines(p),
			}
			if fi, err := os.Stat(p); err == nil {
				meta.SizeBytes = fi.Size()
				meta.UpdatedAt = fi.ModTime().Format("2006-01-02 15:04:05")
			}
			list = append(list, meta)
		}
		writeJSON(w, http.StatusOK, map[string]any{"rules": list})
	})

	mux.HandleFunc("POST /api/mosdns/rules", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Key     string `json:"key"`
			Content string `json:"content"`
			Apply   bool   `json:"apply"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求参数错误"})
			return
		}
		var targetFile string
		for _, def := range mosdnsRuleDefs {
			if def.Key == req.Key {
				targetFile = def.FileName
				break
			}
		}
		if targetFile == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "未知规则列表类型: " + req.Key})
			return
		}
		paths := resolveMosDNSPaths(o)
		ensureMosDNSRuleFiles(paths)
		dest := filepath.Join(paths.RulesDir, targetFile)
		if !strings.HasSuffix(req.Content, "\n") && req.Content != "" {
			req.Content += "\n"
		}
		if err := atomicWriteFile(dest, []byte(req.Content), 0644); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "写入规则文件失败: " + err.Error()})
			return
		}
		msg := fmt.Sprintf("规则列表 %s 已保存（%d 条有效规则）", targetFile, countActiveRuleLines(dest))
		if req.Apply {
			cfg := loadMosDNSConfig(o)
			if cfg.ConfigMode == "preset" {
				if _, err := applyMosDNSConfig(r.Context(), o, cfg, false); err != nil {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": "规则已保存，但应用 MosDNS 配置失败: " + err.Error()})
					return
				}
				msg = fmt.Sprintf("规则列表 %s 已保存并重启 MosDNS 生效", targetFile)
			}
		}
		recordAudit(filepath.Dir(o.DaeConfig), "admin", r.RemoteAddr, "mosdns.rules.save", fmt.Sprintf("%s apply=%v", targetFile, req.Apply), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"message":    msg,
			"entryCount": countActiveRuleLines(dest),
		})
	})

	mux.HandleFunc("GET /api/mosdns/geodata", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"config": loadMosDNSGeoConfig(o),
			"files":  listMosDNSGeoFiles(o),
		})
	})

	mux.HandleFunc("POST /api/mosdns/geodata/config", func(w http.ResponseWriter, r *http.Request) {
		var cfg MosDNSGeoConfig
		if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "参数格式错误"})
			return
		}
		prev := loadMosDNSGeoConfig(o)
		cfg.LastUpdatedAt = prev.LastUpdatedAt
		cfg.LastStatus = prev.LastStatus
		if err := saveMosDNSGeoConfig(o, cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"config":  cfg,
			"message": "数据库自动更新设置已保存",
		})
	})

	mux.HandleFunc("POST /api/mosdns/geodata/update", func(w http.ResponseWriter, r *http.Request) {
		var req MosDNSGeoConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err == nil && req.GeoIPType != "" {
			prev := loadMosDNSGeoConfig(o)
			req.LastUpdatedAt = prev.LastUpdatedAt
			req.LastStatus = prev.LastStatus
			_ = saveMosDNSGeoConfig(o, req)
		}
		geoCfg := loadMosDNSGeoConfig(o)
		res := executeMosDNSGeoUpdate(r.Context(), o, geoCfg)
		writeJSON(w, http.StatusOK, map[string]any{
			"result": res,
			"config": loadMosDNSGeoConfig(o),
			"files":  listMosDNSGeoFiles(o),
		})
	})

	mux.HandleFunc("GET /api/mosdns/stats", func(w http.ResponseWriter, r *http.Request) {
		cfg := loadMosDNSConfig(o)
		paths := resolveMosDNSPaths(o)
		if osServiceIsActive(r.Context(), paths.ServiceName) {
			if cfg.APIEnabled && cfg.APIAddress != "" {
				mosdnsStats.scrapePrometheus(r.Context(), cfg.APIAddress)
			}
			if cfg.LogFile != "" {
				mosdnsStats.ingestLogFile(cfg.LogFile, cfg.LogMaxSizeMB)
			}
		}
		q := r.URL.Query().Get("q")
		st := r.URL.Query().Get("status")
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		writeJSON(w, http.StatusOK, mosdnsStats.snapshot(q, st, limit))
	})

	mux.HandleFunc("POST /api/mosdns/stats/clear", func(w http.ResponseWriter, r *http.Request) {
		mosdnsStats.clearQueryStats()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "查询统计与实时查询日志已清空",
		})
	})

	mux.HandleFunc("POST /api/mosdns/cache/flush", func(w http.ResponseWriter, r *http.Request) {
		cfg := loadMosDNSConfig(o)
		if !cfg.APIEnabled || strings.TrimSpace(cfg.APIAddress) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请先在 API 选项中启用 MosDNS HTTP API"})
			return
		}
		u := cfg.APIAddress
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			if strings.HasPrefix(u, ":") {
				u = "http://127.0.0.1" + u
			} else {
				u = "http://" + u
			}
		}
		c, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(c, http.MethodGet, strings.TrimRight(u, "/")+"/plugins/lazy_cache/flush", nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": "连接 MosDNS API 失败: " + err.Error()})
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": fmt.Sprintf("清空缓存失败 (HTTP %d)", resp.StatusCode)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "MosDNS DNS 内存缓存已清空",
		})
	})

	mux.HandleFunc("GET /api/mosdns/logs", func(w http.ResponseWriter, r *http.Request) {
		cfg := loadMosDNSConfig(o)
		paths := resolveMosDNSPaths(o)
		linesCount, _ := strconv.Atoi(r.URL.Query().Get("lines"))
		if linesCount <= 0 || linesCount > 1000 {
			linesCount = 200
		}
		lines, source := readMosDNSExecutionLogs(r.Context(), cfg.LogFile, paths.ServiceName, linesCount)
		writeJSON(w, http.StatusOK, map[string]any{
			"lines":   lines,
			"source":  source,
			"logFile": cfg.LogFile,
		})
	})

	mux.HandleFunc("POST /api/mosdns/logs/clear", func(w http.ResponseWriter, r *http.Request) {
		cfg := loadMosDNSConfig(o)
		if cfg.LogFile != "" {
			if _, err := os.Stat(cfg.LogFile); err == nil {
				if err := os.Truncate(cfg.LogFile, 0); err != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "清空日志文件失败: " + err.Error()})
					return
				}
				mosdnsStats.mu.Lock()
				mosdnsStats.logOffset = 0
				mosdnsStats.mu.Unlock()
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "MosDNS 日志文件已清空",
		})
	})

	mux.HandleFunc("POST /api/mosdns/test-integration", func(w http.ResponseWriter, r *http.Request) {
		res := runMosDNSIntegrationTest(r.Context(), o)
		writeJSON(w, http.StatusOK, res)
	})
}

func readMosDNSExecutionLogs(ctx context.Context, logFile, svcName string, maxLines int) ([]string, string) {
	if logFile != "" {
		if b, err := os.ReadFile(logFile); err == nil && len(b) > 0 {
			raw := strings.TrimRight(string(b), "\n")
			if raw != "" {
				all := strings.Split(raw, "\n")
				if len(all) > maxLines {
					all = all[len(all)-maxLines:]
				}
				return all, logFile
			}
		}
	}

	// Fallback to systemd journalctl or OpenWrt logread
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	switch detectInitSystem() {
	case InitSystemd:
		if out, err := exec.CommandContext(c, "journalctl", "-u", svcName, "-n", strconv.Itoa(maxLines), "--no-pager", "-o", "short-iso").Output(); err == nil {
			raw := strings.TrimSpace(string(out))
			if raw != "" && !strings.Contains(raw, "-- No entries --") {
				return strings.Split(raw, "\n"), "journald:" + svcName
			}
		}
	case InitProcd:
		if out, err := exec.CommandContext(c, "logread", "-e", svcName, "-l", strconv.Itoa(maxLines)).Output(); err == nil {
			raw := strings.TrimSpace(string(out))
			if raw != "" {
				return strings.Split(raw, "\n"), "logread:" + svcName
			}
		}
	}
	return []string{}, logFile
}
