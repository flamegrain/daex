package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	trafficMu    sync.RWMutex
	lastRx       uint64
	lastTx       uint64
	lastTime     time.Time
	recentSpeed  TrafficStats
	historySpeed []TrafficStats
)

func init() {
	lastTime = time.Now()
	rx, tx, err := readNetBytes()
	if err == nil {
		lastRx = rx
		lastTx = tx
	}
	now := time.Now().Unix()
	for i := 20; i >= 0; i-- {
		historySpeed = append(historySpeed, TrafficStats{
			Timestamp:   now - int64(i*2),
			DownloadBps: 0,
			UploadBps:   0,
			TotalRx:     lastRx,
			TotalTx:     lastTx,
		})
	}
}

func startTrafficCollector(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			trafficMu.RLock()
			selIface := trafficSelected
			trafficMu.RUnlock()

			rx, tx, err := readNetBytesForInterface(selIface)
			now := time.Now()

			trafficMu.Lock()
			var downBps, upBps float64
			if err == nil && lastRx > 0 && rx >= lastRx && tx >= lastTx {
				dur := now.Sub(lastTime).Seconds()
				if dur > 0 {
					downBps = float64(rx-lastRx) / dur
					upBps = float64(tx-lastTx) / dur
				}
			}

			if err == nil {
				lastRx = rx
				lastTx = tx
			}
			lastTime = now

			stat := TrafficStats{
				Timestamp:   now.Unix(),
				DownloadBps: downBps,
				UploadBps:   upBps,
				TotalRx:     rx,
				TotalTx:     tx,
			}
			recentSpeed = stat
			historySpeed = append(historySpeed, stat)
			if len(historySpeed) > 450 {
				historySpeed = historySpeed[len(historySpeed)-450:]
			}
			recordTrafficMinuteSampleLocked(stat)
			trafficMu.Unlock()
		}
	}()
}

func readNetBytes() (uint64, uint64, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	var totalRx, totalTx uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.Split(line, ":")
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) >= 9 {
			rx, _ := strconv.ParseUint(fields[0], 10, 64)
			tx, _ := strconv.ParseUint(fields[8], 10, 64)
			totalRx += rx
			totalTx += tx
		}
	}
	return totalRx, totalTx, nil
}

func daeStatus(ctx context.Context, o Options) map[string]any {
	return appState.getDaeStatusCached(ctx, o)
}

func registerDashboardRoutes(mux *http.ServeMux, o Options) {
	// 1. Health & status
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		host, _ := os.Hostname()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version, "hostname": host, "time": time.Now()})
	})
	mux.HandleFunc("GET /api/dae/status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, daeStatus(r.Context(), o))
	})

	// 1.1 Service Management endpoints (dae & webui)
	mux.HandleFunc("GET /api/service/status", handleGetServicesOverview(o))
	mux.HandleFunc("POST /api/service/action", handleServiceAction(o))
	mux.HandleFunc("GET /api/service/logs", handleGetServiceLogs(o))
	mux.HandleFunc("GET /api/system/doctor", handleGetSystemDoctor(o))

	// 2. Dashboard metrics (Traffic, Nodes, Groups)
	mux.HandleFunc("GET /api/dashboard/history24h", func(w http.ResponseWriter, r *http.Request) {
		trafficMu.RLock()
		hist24 := make([]TrafficStats, len(history24h))
		copy(hist24, history24h)
		trafficMu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"history24h": hist24,
		})
	})

	mux.HandleFunc("GET /api/dashboard", func(w http.ResponseWriter, r *http.Request) {
		include24h := r.URL.Query().Get("include24h") != "0"

		trafficMu.RLock()
		current := recentSpeed
		hist := make([]TrafficStats, len(historySpeed))
		copy(hist, historySpeed)
		var hist24 []TrafficStats
		if include24h {
			hist24 = make([]TrafficStats, len(history24h))
			copy(hist24, history24h)
		}
		selIface := trafficSelected
		trafficMu.RUnlock()

		ovw, _ := getNodesOverview(o.DaeConfig)
		nodes := ovw.Nodes

		countryMap := make(map[string]int)
		countryFlags := make(map[string]string)
		for _, n := range nodes {
			countryMap[n.Country]++
			if n.Flag != "" && countryFlags[n.Country] == "" {
				countryFlags[n.Country] = n.Flag
			}
		}
		type CountryCount struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
			Flag  string `json:"flag"`
		}
		var countryList []CountryCount
		for c, cnt := range countryMap {
			f := countryFlags[c]
			if f == "" {
				f = "🌐"
			}
			countryList = append(countryList, CountryCount{
				Name:  c,
				Count: cnt,
				Flag:  f,
			})
		}
		sort.Slice(countryList, func(i, j int) bool {
			return countryList[i].Count > countryList[j].Count
		})

		isMock := strings.Contains(strings.ToLower(filepath.Base(o.DaeConfig)), "mock")
		resp := map[string]any{
			"dae":                daeStatus(r.Context(), o),
			"isMock":             isMock,
			"current":            current,
			"history":            hist,
			"trafficInterface":   selIface,
			"physicalInterfaces": listPhysicalInterfaces(),
			"nodes":              nodes,
			"activeNodes":        ovw.ActiveNodes,
			"countries":          countryList,
		}
		if include24h {
			resp["history24h"] = hist24
		}
		writeJSON(w, http.StatusOK, resp)
	})

	// 2.1 Nodes and Policies overview based on active config
	mux.HandleFunc("GET /api/nodes/overview", func(w http.ResponseWriter, r *http.Request) {
		overview, err := getNodesOverview(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, overview)
	})

	// 2.2 Node ping latency test & quick group policy selection
	mux.HandleFunc("POST /api/nodes/ping", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Keys []string `json:"keys"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		results, ts, err := pingNodes(req.Keys, o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           true,
			"results":      results,
			"lastTestedAt": ts,
		})
	})
	mux.HandleFunc("POST /api/nodes/group/select", handleSelectGroupPolicy(o))

	// 2.3 Routing simulation, trace & preset templates
	mux.HandleFunc("POST /api/routing/trace", func(w http.ResponseWriter, r *http.Request) {
		var req RouteTraceRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid trace request"})
			return
		}
		traceResult, err := traceRouting(req, o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, traceResult)
	})
	mux.HandleFunc("GET /api/routing/templates", handleGetRoutingTemplates(o))
	mux.HandleFunc("POST /api/routing/templates/update", handleUpdateRoutingTemplates(o))

	// 2.3.2 Quick Connectivity diagnostics
	mux.HandleFunc("GET /api/diagnostics/connectivity", handleGetConnectivity(o.DaeConfig))
	mux.HandleFunc("POST /api/diagnostics/connectivity", handleTestConnectivity(o.DaeConfig))
	mux.HandleFunc("POST /api/diagnostics/connectivity/targets", handleAddConnectivityTarget(o.DaeConfig))
	mux.HandleFunc("DELETE /api/diagnostics/connectivity/targets/{id}", handleDeleteConnectivityTarget(o.DaeConfig))
	mux.HandleFunc("GET /api/diagnostics/egress", handleCheckEgressIP())
	mux.HandleFunc("POST /api/diagnostics/domain-check", handleDomainDiagnostics(o))
	mux.HandleFunc("POST /api/diagnostics/unlock-check", handleUnlockCheck())
	mux.HandleFunc("GET /api/diagnostics/ip-purity", handleIPPurityCheck())
	mux.HandleFunc("POST /api/diagnostics/ip-purity", handleIPPurityCheck())
	mux.HandleFunc("GET /api/diagnostics/ai-risk-audit", handleAIRiskAudit(o))
	mux.HandleFunc("POST /api/diagnostics/ai-risk-audit", handleAIRiskAudit(o))
	mux.HandleFunc("POST /api/diagnostics/ai-risk-fix", handleAIRiskFix(o))
	mux.HandleFunc("GET /api/guard/monitor", handleGetAIGuardMonitor(o))
	mux.HandleFunc("POST /api/guard/monitor", handleSaveAIGuardMonitor(o))
	mux.HandleFunc("POST /api/guard/monitor/run", handleRunAIGuardPatrolNow(o))
	mux.HandleFunc("POST /api/guard/monitor/trip", handleTripAIGuardKillSwitch(o))
	mux.HandleFunc("POST /api/guard/monitor/restore", handleRestoreAIGuardKillSwitch(o))
	mux.HandleFunc("GET /api/guard/intel", handleGetIntelProviders(o))
	mux.HandleFunc("POST /api/guard/intel", handleSaveIntelProviders(o))
	mux.HandleFunc("POST /api/guard/intel/test", handleTestIntelProvider(o))
	mux.HandleFunc("GET /api/guard/history", handleGetGuardHistory(o))
	mux.HandleFunc("GET /api/guard/history/export", handleExportGuardHistoryCSV(o))
	mux.HandleFunc("POST /api/diagnostics/dns-leak", handleDNSLeakCheck(o))
	mux.HandleFunc("POST /api/diagnostics/dns-upstreams", handleDNSUpstreamsProbe(o))
	mux.HandleFunc("POST /api/diagnostics/route-simulate", handleRouteSimulate(o))
	mux.HandleFunc("GET /api/diagnostics/latency-history", handleGetLatencyHistory(o))
	mux.HandleFunc("POST /api/nodes/inspect", handleInspectNode(o))
	mux.HandleFunc("GET /api/nodes/benchmark", handleGetNodesBenchmark())
	mux.HandleFunc("POST /api/nodes/benchmark", handleRunNodesBenchmark(o))
	mux.HandleFunc("POST /api/nodes/benchmark/deep", handleRunDeepNodesBenchmark(o))
	mux.HandleFunc("POST /api/nodes/benchmark/lock", handleLockBenchmarkNode(o))
	mux.HandleFunc("POST /api/nodes/benchmark/build-ai-group", handleBuildCleanAIGroup(o))
	mux.HandleFunc("GET /api/nodes/kernel-metrics", handleGetKernelNodeMetrics(o))
	mux.HandleFunc("GET /api/groups/wizard/preview", handleGroupWizardPreview(o))
	mux.HandleFunc("POST /api/groups/wizard/apply", handleGroupWizardApply(o))
	mux.HandleFunc("GET /api/system/kernel-doctor", handleSystemDoctor(o))
	mux.HandleFunc("POST /api/system/kernel-doctor/fix", handleSystemDoctorFix(o))

	// 2.3.3 System network interfaces for wizard and config
	mux.HandleFunc("GET /api/system/interfaces", func(w http.ResponseWriter, r *http.Request) {
		ifaces, err := net.Interfaces()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		type IfaceInfo struct {
			Name      string   `json:"name"`
			IPs       []string `json:"ips"`
			IsUp      bool     `json:"isUp"`
			IsLoop    bool     `json:"isLoop"`
			IsDefault bool     `json:"isDefault"`
		}
		var list []IfaceInfo
		for _, iface := range ifaces {
			info := IfaceInfo{
				Name:   iface.Name,
				IsUp:   iface.Flags&net.FlagUp != 0,
				IsLoop: iface.Flags&net.FlagLoopback != 0,
			}
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				info.IPs = append(info.IPs, a.String())
			}
			if !info.IsLoop && info.IsUp && (strings.HasPrefix(iface.Name, "eth") || strings.HasPrefix(iface.Name, "en") || strings.HasPrefix(iface.Name, "wl") || strings.HasPrefix(iface.Name, "br")) {
				info.IsDefault = true
			}
			list = append(list, info)
		}
		writeJSON(w, http.StatusOK, list)
	})

	// 2.5 Routing Modes management
	mux.HandleFunc("GET /api/config/modes", handleGetRoutingModes(o))
	mux.HandleFunc("POST /api/config/modes/apply", handleApplyRoutingMode(o))
	mux.HandleFunc("POST /api/config/modes/create", handleCreateCustomMode(o))
	mux.HandleFunc("DELETE /api/config/modes/{id}", handleDeleteCustomMode(o))
	mux.HandleFunc("POST /api/config/modes/test", handleTestRoutingMode(o))
}
