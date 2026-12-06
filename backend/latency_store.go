package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	latencyMaxPoints   = 288 // 24h at 5-minute intervals
	latencySampleEvery = 5 * time.Minute
)

// LatencyPoint stores a single timestamped probe snapshot across core targets.
type LatencyPoint struct {
	Timestamp int64          `json:"ts"`
	Latencies map[string]int `json:"latencies"` // targetID -> ms (-1 = failed/loss)
}

type LatencyTargetSummary struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	AvgMs       int     `json:"avgMs"`
	P95Ms       int     `json:"p95Ms"`
	PeakAvgMs   int     `json:"peakAvgMs"` // 20:00–23:59 local time
	UptimePct   float64 `json:"uptimePct"`
	Samples     int     `json:"samples"`
	LatestMs    int     `json:"latestMs"`
}

var (
	latencyStoreMu   sync.RWMutex
	latencyPoints    []LatencyPoint
	latencyStorePath string
)

func initLatencyStore(cfgDir string) {
	latencyStoreMu.Lock()
	defer latencyStoreMu.Unlock()
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	latencyStorePath = filepath.Join(dataDir, "latency_history.json")
	if b, err := os.ReadFile(latencyStorePath); err == nil {
		var pts []LatencyPoint
		if json.Unmarshal(b, &pts) == nil {
			if len(pts) > latencyMaxPoints {
				pts = pts[len(pts)-latencyMaxPoints:]
			}
			latencyPoints = pts
		}
	}
}

func appendLatencyPoint(pt LatencyPoint) {
	latencyStoreMu.Lock()
	latencyPoints = append(latencyPoints, pt)
	if len(latencyPoints) > latencyMaxPoints {
		latencyPoints = latencyPoints[len(latencyPoints)-latencyMaxPoints:]
	}
	snapshot := make([]LatencyPoint, len(latencyPoints))
	copy(snapshot, latencyPoints)
	path := latencyStorePath
	latencyStoreMu.Unlock()

	if path != "" {
		if b, err := json.Marshal(snapshot); err == nil {
			_ = atomicWriteFile(path, b, 0600)
		}
	}
}

func sampleCoreLatencyOnce(activeConfigFile string) LatencyPoint {
	defs := targetDefinitions // aliyun, google, github, youtube, openai
	model := loadConfigModelForRouting(activeConfigFile)
	resMap := make(map[string]int, len(defs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, d := range defs {
		wg.Add(1)
		go func(def ConnectivityTarget) {
			defer wg.Done()
			r := testSingleTargetWithModel(def, model)
			lat := r.Latency
			if r.Status != "ok" {
				lat = -1
			}
			mu.Lock()
			resMap[def.ID] = lat
			mu.Unlock()
		}(d)
	}
	wg.Wait()
	pt := LatencyPoint{
		Timestamp: time.Now().Unix(),
		Latencies: resMap,
	}
	appendLatencyPoint(pt)
	return pt
}

func startLatencyHistoryCollector(ctx context.Context, o Options) {
	go func() {
		// Initial delayed probe so boot is instantaneous
		initTimer := time.NewTimer(15 * time.Second)
		select {
		case <-ctx.Done():
			initTimer.Stop()
			return
		case <-initTimer.C:
			latencyStoreMu.RLock()
			needInitial := len(latencyPoints) == 0 || time.Since(time.Unix(latencyPoints[len(latencyPoints)-1].Timestamp, 0)) >= latencySampleEvery
			latencyStoreMu.RUnlock()
			if needInitial {
				sampleCoreLatencyOnce(o.DaeConfig)
			}
		}

		ticker := time.NewTicker(latencySampleEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				sampleCoreLatencyOnce(o.DaeConfig)
			}
		}
	}()
}

func summarizeLatencyHistory(points []LatencyPoint) []LatencyTargetSummary {
	out := make([]LatencyTargetSummary, 0, len(targetDefinitions))
	for _, def := range targetDefinitions {
		var okVals []int
		var peakVals []int
		total := 0
		latest := -1

		for _, pt := range points {
			v, exists := pt.Latencies[def.ID]
			if !exists {
				continue
			}
			total++
			latest = v
			if v >= 0 {
				okVals = append(okVals, v)
				hr := time.Unix(pt.Timestamp, 0).Hour()
				if hr >= 20 && hr <= 23 {
					peakVals = append(peakVals, v)
				}
			}
		}

		summary := LatencyTargetSummary{
			ID:       def.ID,
			Name:     def.Name,
			AvgMs:    -1,
			P95Ms:    -1,
			PeakAvgMs: -1,
			Samples:  total,
			LatestMs: latest,
		}
		if total > 0 {
			summary.UptimePct = float64(len(okVals)*1000/total) / 10.0
		}
		if len(okVals) > 0 {
			sum := 0
			for _, v := range okVals {
				sum += v
			}
			summary.AvgMs = sum / len(okVals)
			sorted := make([]int, len(okVals))
			copy(sorted, okVals)
			sort.Ints(sorted)
			p95Idx := int(float64(len(sorted)-1) * 0.95)
			summary.P95Ms = sorted[p95Idx]
		}
		if len(peakVals) > 0 {
			sum := 0
			for _, v := range peakVals {
				sum += v
			}
			summary.PeakAvgMs = sum / len(peakVals)
		}
		out = append(out, summary)
	}
	return out
}

func handleGetLatencyHistory(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		forceSample := r.URL.Query().Get("sample") == "1"
		latencyStoreMu.RLock()
		empty := len(latencyPoints) == 0
		latencyStoreMu.RUnlock()

		if forceSample || empty {
			sampleCoreLatencyOnce(o.DaeConfig)
		}

		latencyStoreMu.RLock()
		pts := make([]LatencyPoint, len(latencyPoints))
		copy(pts, latencyPoints)
		latencyStoreMu.RUnlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"points":    pts,
			"summaries": summarizeLatencyHistory(pts),
		})
	}
}
