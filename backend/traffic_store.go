package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxHistory24hPoints = 1440 // 24h @ 1-minute resolution

type TrafficConfig struct {
	Interface string `json:"interface"` // "auto" or explicit NIC name e.g. "eth0", "ens18"
}

var (
	trafficCfgDir   string
	trafficSelected = "auto"
	history24h      []TrafficStats

	minuteAccDown  float64
	minuteAccUp    float64
	minuteAccCount int
	lastMinuteSlot int64
	lastFlush24h   time.Time
)

func isVirtualInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || lower == "lo" {
		return true
	}
	prefixes := []string{
		"veth", "docker", "br-", "virbr", "cni", "flannel", "kube",
		"tailscale", "wg", "tun", "tap", "dae", "sit", "ip6tnl", "dummy", "bond0.", "cali",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

func listPhysicalInterfaces() []string {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil
	}
	defer f.Close()

	var list []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.Contains(line, ":") {
			continue
		}
		iface := strings.TrimSpace(strings.SplitN(line, ":", 2)[0])
		if iface == "" || isVirtualInterface(iface) {
			continue
		}
		list = append(list, iface)
	}
	sort.Strings(list)
	return list
}

func readNetBytesForInterface(selected string) (uint64, uint64, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()

	selected = strings.TrimSpace(selected)
	isAuto := selected == "" || selected == "auto"

	var physRx, physTx uint64
	var physMatched bool
	var fallbackRx, fallbackTx uint64

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		iface := strings.TrimSpace(parts[0])
		if iface == "" || iface == "lo" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) < 9 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)

		if !isAuto {
			if iface == selected {
				return rx, tx, nil
			}
			continue
		}

		fallbackRx += rx
		fallbackTx += tx
		if !isVirtualInterface(iface) {
			physRx += rx
			physTx += tx
			physMatched = true
		}
	}

	if !isAuto {
		return 0, 0, nil
	}
	if physMatched {
		return physRx, physTx, nil
	}
	return fallbackRx, fallbackTx, nil
}

func getTrafficConfigPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "traffic_config.json")
}

func getTraffic24hPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "traffic_24h.json")
}

func initTrafficStore(cfgDir string) {
	trafficMu.Lock()
	defer trafficMu.Unlock()

	trafficCfgDir = cfgDir
	if b, err := os.ReadFile(getTrafficConfigPath(cfgDir)); err == nil && len(b) > 0 {
		var tc TrafficConfig
		if json.Unmarshal(b, &tc) == nil && strings.TrimSpace(tc.Interface) != "" {
			trafficSelected = strings.TrimSpace(tc.Interface)
		}
	}

	if b, err := os.ReadFile(getTraffic24hPath(cfgDir)); err == nil && len(b) > 0 {
		var saved []TrafficStats
		if json.Unmarshal(b, &saved) == nil {
			cutoff := time.Now().Add(-24 * time.Hour).Unix()
			filtered := make([]TrafficStats, 0, len(saved))
			for _, pt := range saved {
				if pt.Timestamp >= cutoff {
					filtered = append(filtered, pt)
				}
			}
			if len(filtered) > maxHistory24hPoints {
				filtered = filtered[len(filtered)-maxHistory24hPoints:]
			}
			history24h = filtered
		}
	}
	if rx, tx, err := readNetBytesForInterface(trafficSelected); err == nil {
		lastRx = rx
		lastTx = tx
		lastTime = time.Now()
	}
	lastFlush24h = time.Now()
}

func recordTrafficMinuteSampleLocked(stat TrafficStats) {
	slot := stat.Timestamp / 60
	if lastMinuteSlot == 0 {
		lastMinuteSlot = slot
	}
	if slot != lastMinuteSlot && minuteAccCount > 0 {
		pt := TrafficStats{
			Timestamp:   lastMinuteSlot * 60,
			DownloadBps: minuteAccDown / float64(minuteAccCount),
			UploadBps:   minuteAccUp / float64(minuteAccCount),
			TotalRx:     stat.TotalRx,
			TotalTx:     stat.TotalTx,
		}
		history24h = append(history24h, pt)
		if len(history24h) > maxHistory24hPoints {
			history24h = history24h[len(history24h)-maxHistory24hPoints:]
		}
		minuteAccDown = 0
		minuteAccUp = 0
		minuteAccCount = 0
		lastMinuteSlot = slot

		if trafficCfgDir != "" && time.Since(lastFlush24h) >= 5*time.Minute {
			snapshot := append([]TrafficStats(nil), history24h...)
			dir := trafficCfgDir
			lastFlush24h = time.Now()
			go persistTraffic24h(dir, snapshot)
		}
	}
	minuteAccDown += stat.DownloadBps
	minuteAccUp += stat.UploadBps
	minuteAccCount++
}

func persistTraffic24h(cfgDir string, pts []TrafficStats) {
	if cfgDir == "" || len(pts) == 0 {
		return
	}
	if b, err := json.Marshal(pts); err == nil {
		_ = atomicWriteFile(getTraffic24hPath(cfgDir), b, 0600)
	}
}

func flushTrafficStoreOnShutdown() {
	trafficMu.RLock()
	dir := trafficCfgDir
	snapshot := append([]TrafficStats(nil), history24h...)
	trafficMu.RUnlock()
	persistTraffic24h(dir, snapshot)
}

func handleGetTrafficConfig(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		trafficMu.RLock()
		sel := trafficSelected
		trafficMu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"interface":  sel,
			"interfaces": listPhysicalInterfaces(),
		})
	}
}

func handleSaveTrafficConfig(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req TrafficConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的网卡配置参数"})
			return
		}
		iface := strings.TrimSpace(req.Interface)
		if iface == "" {
			iface = "auto"
		}
		if iface != "auto" {
			found := false
			for _, candidate := range listPhysicalInterfaces() {
				if candidate == iface {
					found = true
					break
				}
			}
			if !found {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "未找到指定的物理网卡: " + iface})
				return
			}
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		b, _ := json.MarshalIndent(TrafficConfig{Interface: iface}, "", "  ")
		if err := atomicWriteFile(getTrafficConfigPath(cfgDir), b, 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存网卡配置失败: " + err.Error()})
			return
		}

		trafficMu.Lock()
		trafficSelected = iface
		if rx, tx, err := readNetBytesForInterface(iface); err == nil {
			lastRx = rx
			lastTx = tx
			lastTime = time.Now()
		}
		trafficMu.Unlock()

		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "traffic.interface", "Set monitored NIC to "+iface, "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"interface": iface,
		})
	}
}
