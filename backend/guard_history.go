package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GuardHistorySnapshot records one point-in-time egress IP, purity, Claude risk & leak reading.
type GuardHistorySnapshot struct {
	Timestamp   int64  `json:"ts"`
	Time        string `json:"time"`
	Date        string `json:"date"` // YYYY-MM-DD
	EgressIP    string `json:"egressIp"`
	CountryCode string `json:"countryCode,omitempty"`
	OriginType  string `json:"originType,omitempty"`
	NetworkType string `json:"networkType,omitempty"`
	PurityScore int    `json:"purityScore"`
	PurityGrade string `json:"purityGrade,omitempty"`
	ClaudeScore int    `json:"claudeScore"`
	ClaudeGrade string `json:"claudeGrade,omitempty"`
	LeakScore   int    `json:"leakScore"`
	IPChanged   bool   `json:"ipChanged,omitempty"`
}

// NodeSLARecord accumulates 30-day rolling benchmark & landing purity metrics per proxy node.
type NodeSLARecord struct {
	Key             string `json:"key"`
	Name            string `json:"name"`
	Protocol        string `json:"protocol"`
	Flag            string `json:"flag,omitempty"`
	CountryCC       string `json:"countryCc,omitempty"`
	Runs            int    `json:"runs"`
	OKRuns          int    `json:"okRuns"`
	TotalMs         int64  `json:"totalMs"`
	RecentMs        []int  `json:"recentMs,omitempty"` // ring of up to 40 RTT readings for P95
	PeakRuns        int    `json:"peakRuns"`           // 20:00..23:59 local evening peak
	PeakTotalMs     int64  `json:"peakTotalMs"`
	TotalJitter     int64  `json:"totalJitter"`
	TotalLoss       int64  `json:"totalLoss"`
	TotalAIScore    int64  `json:"totalAiScore"`
	BestAIScore     int    `json:"bestAiScore"`
	LastAIScore     int    `json:"lastAiScore"`
	LastDailyScore  int    `json:"lastDailyScore"`
	LastLandingIP   string `json:"lastLandingIp,omitempty"`
	LastPurityScore int    `json:"lastPurityScore"`
	LastPurityGrade string `json:"lastPurityGrade,omitempty"`
	LastSeen        string `json:"lastSeen"`
	UpdatedUnix     int64  `json:"updatedUnix"`
}

// GuardHistoryStore is the atomic 30-day persistent archive in data/guard_history_30d.json.
type GuardHistoryStore struct {
	Snapshots []GuardHistorySnapshot   `json:"snapshots"`
	NodeSLA   map[string]NodeSLARecord `json:"nodeSla"`
}

// GuardDailyTrendItem aggregates one calendar day's average purity & Claude risk scores.
type GuardDailyTrendItem struct {
	Date      string `json:"date"`
	Samples   int    `json:"samples"`
	AvgPurity int    `json:"avgPurity"`
	MinPurity int    `json:"minPurity"`
	AvgClaude int    `json:"avgClaude"`
	IPChanges int    `json:"ipChanges"`
}

// EgressIPHistoryItem summarizes one unique egress IP seen within the lookback window.
type EgressIPHistoryItem struct {
	IP          string `json:"ip"`
	CountryCode string `json:"countryCode,omitempty"`
	OriginType  string `json:"originType,omitempty"`
	NetworkType string `json:"networkType,omitempty"`
	Appearances int    `json:"appearances"`
	AvgPurity   int    `json:"avgPurity"`
	AvgClaude   int    `json:"avgClaude"`
	FirstSeen   string `json:"firstSeen"`
	LastSeen    string `json:"lastSeen"`
}

// NodeSLAView is the ranked 30-day Node SLA leaderboard item returned to the UI.
type NodeSLAView struct {
	Key             string  `json:"key"`
	Name            string  `json:"name"`
	Protocol        string  `json:"protocol"`
	Flag            string  `json:"flag,omitempty"`
	CountryCC       string  `json:"countryCc,omitempty"`
	Runs            int     `json:"runs"`
	UptimePct       float64 `json:"uptimePct"`
	AvgMs           int     `json:"avgMs"`
	P95Ms           int     `json:"p95Ms"`
	PeakAvgMs       int     `json:"peakAvgMs"`
	AvgJitterMs     int     `json:"avgJitterMs"`
	AvgLossPct      int     `json:"avgLossPct"`
	AvgAIScore      int     `json:"avgAiScore"`
	BestAIScore     int     `json:"bestAiScore"`
	LastLandingIP   string  `json:"lastLandingIp,omitempty"`
	LastPurityScore int     `json:"lastPurityScore"`
	LastPurityGrade string  `json:"lastPurityGrade,omitempty"`
	LastSeen        string  `json:"lastSeen"`
}

var guardHistoryMu sync.Mutex

func getGuardHistoryPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "guard_history_30d.json")
}

func loadGuardHistoryLocked(cfgDir string) GuardHistoryStore {
	store := GuardHistoryStore{
		Snapshots: []GuardHistorySnapshot{},
		NodeSLA:   make(map[string]NodeSLARecord),
	}
	if strings.TrimSpace(cfgDir) == "" {
		return store
	}
	b, err := os.ReadFile(getGuardHistoryPath(cfgDir))
	if err != nil || len(b) == 0 {
		return store
	}
	if json.Unmarshal(b, &store) != nil {
		return GuardHistoryStore{Snapshots: []GuardHistorySnapshot{}, NodeSLA: make(map[string]NodeSLARecord)}
	}
	if store.NodeSLA == nil {
		store.NodeSLA = make(map[string]NodeSLARecord)
	}
	return store
}

func saveGuardHistoryLocked(cfgDir string, store GuardHistoryStore) error {
	if strings.TrimSpace(cfgDir) == "" {
		return nil
	}
	cutoff := time.Now().Add(-30 * 24 * time.Hour).Unix()
	kept := make([]GuardHistorySnapshot, 0, len(store.Snapshots))
	for _, s := range store.Snapshots {
		if s.Timestamp >= cutoff {
			kept = append(kept, s)
		}
	}
	if len(kept) > 1500 {
		kept = kept[len(kept)-1500:]
	}
	store.Snapshots = kept

	for k, v := range store.NodeSLA {
		if v.UpdatedUnix > 0 && v.UpdatedUnix < cutoff {
			delete(store.NodeSLA, k)
		}
	}
	b, err := json.Marshal(store)
	if err != nil {
		return err
	}
	return atomicWriteFile(getGuardHistoryPath(cfgDir), b, 0600)
}

// recordGuardAuditSnapshot appends an AI/IP audit reading into the 30-day persistent archive.
// Throttles identical-IP consecutive entries to >= 5 minutes apart so manual UI refreshes don't spam.
func recordGuardAuditSnapshot(cfgDir string, audit AIRiskAuditResponse) {
	if strings.TrimSpace(cfgDir) == "" || strings.TrimSpace(audit.Purity.IP) == "" {
		return
	}
	now := time.Now()
	guardHistoryMu.Lock()
	defer guardHistoryMu.Unlock()

	store := loadGuardHistoryLocked(cfgDir)
	ipChanged := false
	if n := len(store.Snapshots); n > 0 {
		last := store.Snapshots[n-1]
		if last.EgressIP != "" && last.EgressIP != audit.Purity.IP {
			ipChanged = true
		} else if now.Unix()-last.Timestamp < 300 && last.PurityScore == audit.Purity.Score && last.ClaudeScore == audit.Claude.Score {
			// Skip duplicate reading within 5 minutes
			return
		}
	}

	snap := GuardHistorySnapshot{
		Timestamp:   now.Unix(),
		Time:        now.Format("2006-01-02 15:04:05"),
		Date:        now.Format("2006-01-02"),
		EgressIP:    audit.Purity.IP,
		CountryCode: audit.Purity.CountryCode,
		OriginType:  audit.Purity.OriginType,
		NetworkType: audit.Purity.NetworkType,
		PurityScore: audit.Purity.Score,
		PurityGrade: audit.Purity.Grade,
		ClaudeScore: audit.Claude.Score,
		ClaudeGrade: audit.Claude.Grade,
		LeakScore:   audit.Leak.Score,
		IPChanged:   ipChanged,
	}
	store.Snapshots = append(store.Snapshots, snap)
	_ = saveGuardHistoryLocked(cfgDir, store)
}

// recordNodeBenchmarkSLA folds a benchmark batch into the 30-day rolling Node SLA table.
func recordNodeBenchmarkSLA(cfgDir string, items []NodeBenchmarkItem) {
	if strings.TrimSpace(cfgDir) == "" || len(items) == 0 {
		return
	}
	now := time.Now()
	isPeak := now.Hour() >= 20 && now.Hour() <= 23
	nowStr := now.Format("2006-01-02 15:04:05")

	guardHistoryMu.Lock()
	defer guardHistoryMu.Unlock()

	store := loadGuardHistoryLocked(cfgDir)
	for _, it := range items {
		k := strings.TrimSpace(it.Key)
		if k == "" {
			continue
		}
		rec := store.NodeSLA[k]
		rec.Key = k
		rec.Name = it.Name
		rec.Protocol = it.Protocol
		if it.Flag != "" {
			rec.Flag = it.Flag
		}
		if it.CountryCC != "" {
			rec.CountryCC = it.CountryCC
		}
		rec.Runs++
		if it.Success > 0 && it.AvgMs > 0 {
			rec.OKRuns++
			rec.TotalMs += int64(it.AvgMs)
			rec.RecentMs = append(rec.RecentMs, it.AvgMs)
			if len(rec.RecentMs) > 40 {
				rec.RecentMs = rec.RecentMs[len(rec.RecentMs)-40:]
			}
			if isPeak {
				rec.PeakRuns++
				rec.PeakTotalMs += int64(it.AvgMs)
			}
		}
		rec.TotalJitter += int64(it.JitterMs)
		rec.TotalLoss += int64(it.LossPct)
		rec.TotalAIScore += int64(it.AIScore)
		if it.AIScore > rec.BestAIScore {
			rec.BestAIScore = it.AIScore
		}
		rec.LastAIScore = it.AIScore
		rec.LastDailyScore = it.DailyScore
		if it.LandingIP != "" {
			rec.LastLandingIP = it.LandingIP
			rec.LastPurityScore = it.LandingPurityScore
			rec.LastPurityGrade = it.LandingPurityGrade
		}
		rec.LastSeen = nowStr
		rec.UpdatedUnix = now.Unix()
		store.NodeSLA[k] = rec
	}
	_ = saveGuardHistoryLocked(cfgDir, store)
}

func computeIntP95(vals []int) int {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]int(nil), vals...)
	sort.Ints(cp)
	idx := int(math.Ceil(0.95*float64(len(cp)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

func buildGuardHistoryReport(cfgDir string, days int) map[string]any {
	if days != 7 && days != 30 {
		days = 30
	}
	cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix()

	guardHistoryMu.Lock()
	store := loadGuardHistoryLocked(cfgDir)
	guardHistoryMu.Unlock()

	var snaps []GuardHistorySnapshot
	for _, s := range store.Snapshots {
		if s.Timestamp >= cutoff {
			snaps = append(snaps, s)
		}
	}

	// Daily trend rollup
	type dayAgg struct {
		samples, sumP, minP, sumC, changes int
	}
	byDay := make(map[string]*dayAgg)
	type ipAgg struct {
		item       EgressIPHistoryItem
		sumP, sumC int
	}
	byIP := make(map[string]*ipAgg)

	totalP, totalC, cleanCnt, changeCnt := 0, 0, 0, 0
	for _, s := range snaps {
		totalP += s.PurityScore
		totalC += s.ClaudeScore
		if s.PurityScore >= 70 && s.ClaudeScore >= 70 {
			cleanCnt++
		}
		if s.IPChanged {
			changeCnt++
		}

		da := byDay[s.Date]
		if da == nil {
			da = &dayAgg{minP: 100}
			byDay[s.Date] = da
		}
		da.samples++
		da.sumP += s.PurityScore
		if s.PurityScore < da.minP {
			da.minP = s.PurityScore
		}
		da.sumC += s.ClaudeScore
		if s.IPChanged {
			da.changes++
		}

		if s.EgressIP != "" {
			ia := byIP[s.EgressIP]
			if ia == nil {
				ia = &ipAgg{
					item: EgressIPHistoryItem{
						IP:          s.EgressIP,
						CountryCode: s.CountryCode,
						OriginType:  s.OriginType,
						NetworkType: s.NetworkType,
						FirstSeen:   s.Time,
						LastSeen:    s.Time,
					},
				}
				byIP[s.EgressIP] = ia
			}
			ia.item.Appearances++
			ia.sumP += s.PurityScore
			ia.sumC += s.ClaudeScore
			ia.item.LastSeen = s.Time
			if s.OriginType != "" {
				ia.item.OriginType = s.OriginType
			}
			if s.NetworkType != "" {
				ia.item.NetworkType = s.NetworkType
			}
		}
	}

	daysList := make([]string, 0, len(byDay))
	for d := range byDay {
		daysList = append(daysList, d)
	}
	sort.Strings(daysList)
	dailyTrend := make([]GuardDailyTrendItem, 0, len(daysList))
	for _, d := range daysList {
		a := byDay[d]
		dailyTrend = append(dailyTrend, GuardDailyTrendItem{
			Date:      d,
			Samples:   a.samples,
			AvgPurity: a.sumP / a.samples,
			MinPurity: a.minP,
			AvgClaude: a.sumC / a.samples,
			IPChanges: a.changes,
		})
	}

	egressHistory := make([]EgressIPHistoryItem, 0, len(byIP))
	for _, ia := range byIP {
		ia.item.AvgPurity = ia.sumP / ia.item.Appearances
		ia.item.AvgClaude = ia.sumC / ia.item.Appearances
		egressHistory = append(egressHistory, ia.item)
	}
	sort.Slice(egressHistory, func(i, j int) bool {
		return egressHistory[i].LastSeen > egressHistory[j].LastSeen
	})

	// Build 30-day Node SLA leaderboard
	nodeSLA := make([]NodeSLAView, 0, len(store.NodeSLA))
	for _, rec := range store.NodeSLA {
		if rec.Runs <= 0 || rec.UpdatedUnix < cutoff {
			continue
		}
		uptime := math.Round(float64(rec.OKRuns)/float64(rec.Runs)*1000) / 10
		avgMs := -1
		if rec.OKRuns > 0 {
			avgMs = int(rec.TotalMs / int64(rec.OKRuns))
		}
		peakMs := -1
		if rec.PeakRuns > 0 {
			peakMs = int(rec.PeakTotalMs / int64(rec.PeakRuns))
		}
		nodeSLA = append(nodeSLA, NodeSLAView{
			Key:             rec.Key,
			Name:            rec.Name,
			Protocol:        rec.Protocol,
			Flag:            rec.Flag,
			CountryCC:       rec.CountryCC,
			Runs:            rec.Runs,
			UptimePct:       uptime,
			AvgMs:           avgMs,
			P95Ms:           computeIntP95(rec.RecentMs),
			PeakAvgMs:       peakMs,
			AvgJitterMs:     int(rec.TotalJitter / int64(rec.Runs)),
			AvgLossPct:      int(rec.TotalLoss / int64(rec.Runs)),
			AvgAIScore:      int(rec.TotalAIScore / int64(rec.Runs)),
			BestAIScore:     rec.BestAIScore,
			LastLandingIP:   rec.LastLandingIP,
			LastPurityScore: rec.LastPurityScore,
			LastPurityGrade: rec.LastPurityGrade,
			LastSeen:        rec.LastSeen,
		})
	}
	sort.Slice(nodeSLA, func(i, j int) bool {
		if nodeSLA[i].AvgAIScore != nodeSLA[j].AvgAIScore {
			return nodeSLA[i].AvgAIScore > nodeSLA[j].AvgAIScore
		}
		if nodeSLA[i].UptimePct != nodeSLA[j].UptimePct {
			return nodeSLA[i].UptimePct > nodeSLA[j].UptimePct
		}
		return nodeSLA[i].AvgMs < nodeSLA[j].AvgMs
	})

	avgP, avgC := 0, 0
	cleanPct := 0.0
	if len(snaps) > 0 {
		avgP = totalP / len(snaps)
		avgC = totalC / len(snaps)
		cleanPct = math.Round(float64(cleanCnt)/float64(len(snaps))*1000) / 10
	}

	// Keep most recent 100 raw snapshots for inspection
	recentSnaps := snaps
	if len(recentSnaps) > 100 {
		recentSnaps = recentSnaps[len(recentSnaps)-100:]
	}

	return map[string]any{
		"ok":   true,
		"days": days,
		"summary": map[string]any{
			"totalSnapshots": len(snaps),
			"uniqueIps":      len(egressHistory),
			"ipChanges":      changeCnt,
			"avgPurity":      avgP,
			"avgClaude":      avgC,
			"cleanPct":       cleanPct,
		},
		"dailyTrend":    dailyTrend,
		"egressHistory": egressHistory,
		"nodeSla":       nodeSLA,
		"snapshots":     recentSnaps,
	}
}

func handleGetGuardHistory(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		days := 30
		if d, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("days"))); err == nil && (d == 7 || d == 30) {
			days = d
		}
		rep := buildGuardHistoryReport(filepath.Dir(o.DaeConfig), days)
		writeJSON(w, http.StatusOK, rep)
	}
}

func handleExportGuardHistoryCSV(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		days := 30
		if d, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("days"))); err == nil && (d == 7 || d == 30) {
			days = d
		}
		cutoff := time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix()

		guardHistoryMu.Lock()
		store := loadGuardHistoryLocked(filepath.Dir(o.DaeConfig))
		guardHistoryMu.Unlock()

		var buf bytes.Buffer
		// UTF-8 BOM for clean Excel opening
		buf.WriteString("\xEF\xBB\xBF")
		cw := csv.NewWriter(&buf)
		_ = cw.Write([]string{"Time", "EgressIP", "Country", "OriginType", "NetworkType", "PurityScore", "PurityGrade", "ClaudeScore", "ClaudeGrade", "LeakScore", "IPChanged"})
		for _, s := range store.Snapshots {
			if s.Timestamp < cutoff {
				continue
			}
			_ = cw.Write([]string{
				s.Time,
				s.EgressIP,
				s.CountryCode,
				s.OriginType,
				s.NetworkType,
				strconv.Itoa(s.PurityScore),
				s.PurityGrade,
				strconv.Itoa(s.ClaudeScore),
				s.ClaudeGrade,
				strconv.Itoa(s.LeakScore),
				strconv.FormatBool(s.IPChanged),
			})
		}
		cw.Flush()

		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"daex-guard-history-%dd.csv\"", days))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(buf.Bytes())
	}
}
