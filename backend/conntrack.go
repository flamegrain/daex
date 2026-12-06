package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ConntrackEntry represents a live Linux netfilter connection tracking entry.
type ConntrackEntry struct {
	Proto       string `json:"proto"` // tcp | udp
	State       string `json:"state"` // ESTABLISHED, TIME_WAIT, ASSURED, etc.
	TTL         int    `json:"ttl"`
	SrcIP       string `json:"srcIp"`
	SrcPort     int    `json:"srcPort"`
	DstIP       string `json:"dstIp"`
	DstPort     int    `json:"dstPort"`
	Domain      string `json:"domain,omitempty"`
	DeviceAlias string `json:"deviceAlias,omitempty"`
	MAC         string `json:"mac,omitempty"`
	TxBytes     uint64 `json:"txBytes"`
	RxBytes     uint64 `json:"rxBytes"`
	TotalBytes  uint64 `json:"totalBytes"`
}

// DeviceTrafficRank aggregates live conntrack byte counts & active sessions per LAN device.
type DeviceTrafficRank struct {
	IP          string `json:"ip"`
	MAC         string `json:"mac,omitempty"`
	Alias       string `json:"alias,omitempty"`
	ActiveConns int    `json:"activeConns"`
	TxBytes     uint64 `json:"txBytes"`
	RxBytes     uint64 `json:"rxBytes"`
	TotalBytes  uint64 `json:"totalBytes"`
	TopDomains  []string `json:"topDomains,omitempty"`
}

// parseConntrackLine parses one line from /proc/net/nf_conntrack or `conntrack -L`.
func parseConntrackLine(line string) (ConntrackEntry, bool) {
	fields := strings.Fields(line)
	if len(fields) < 6 {
		return ConntrackEntry{}, false
	}
	var e ConntrackEntry
	i := 0
	// /proc/net/nf_conntrack starts with: ipv4 2 tcp 6 431998 ESTABLISHED ...
	// `conntrack -L` starts with:         tcp      6 431998 ESTABLISHED ...
	if fields[0] == "ipv4" || fields[0] == "ipv6" {
		if len(fields) < 7 {
			return ConntrackEntry{}, false
		}
		e.Proto = strings.ToLower(fields[2])
		if ttl, err := strconv.Atoi(fields[4]); err == nil {
			e.TTL = ttl
		}
		i = 5
	} else {
		e.Proto = strings.ToLower(fields[0])
		if ttl, err := strconv.Atoi(fields[2]); err == nil {
			e.TTL = ttl
		}
		i = 3
	}
	if e.Proto != "tcp" && e.Proto != "udp" {
		return ConntrackEntry{}, false
	}

	// Optional state token (e.g. ESTABLISHED, SYN_SENT, TIME_WAIT) before first key=val
	if i < len(fields) && !strings.Contains(fields[i], "=") && !strings.HasPrefix(fields[i], "[") {
		e.State = fields[i]
		i++
	}
	if e.State == "" && e.Proto == "udp" {
		e.State = "ACTIVE"
	}

	// Parse first tuple (original direction: src/dst/sport/dport/bytes) and reply direction (bytes)
	seenOrigBytes := false
	seenOrigTuple := false
	for ; i < len(fields); i++ {
		tok := fields[i]
		if strings.HasPrefix(tok, "[") && strings.HasSuffix(tok, "]") {
			if tok == "[ASSURED]" && e.State == "ACTIVE" {
				e.State = "ASSURED"
			}
			continue
		}
		k, v, ok := strings.Cut(tok, "=")
		if !ok {
			continue
		}
		switch k {
		case "src":
			if !seenOrigTuple && e.SrcIP == "" {
				e.SrcIP = v
			} else if e.SrcIP != "" && e.DstIP != "" {
				seenOrigTuple = true
			}
		case "dst":
			if !seenOrigTuple && e.DstIP == "" {
				e.DstIP = v
			}
		case "sport":
			if !seenOrigTuple && e.SrcPort == 0 {
				if p, err := strconv.Atoi(v); err == nil {
					e.SrcPort = p
				}
			}
		case "dport":
			if !seenOrigTuple && e.DstPort == 0 {
				if p, err := strconv.Atoi(v); err == nil {
					e.DstPort = p
				}
			}
		case "bytes":
			if b, err := strconv.ParseUint(v, 10, 64); err == nil {
				if !seenOrigBytes {
					e.TxBytes = b
					seenOrigBytes = true
				} else if e.RxBytes == 0 {
					e.RxBytes = b
				}
			}
		}
	}

	if e.SrcIP == "" || e.DstIP == "" {
		return ConntrackEntry{}, false
	}
	// Skip loopback chatter
	if strings.HasPrefix(e.SrcIP, "127.") && strings.HasPrefix(e.DstIP, "127.") {
		return ConntrackEntry{}, false
	}
	e.TotalBytes = e.TxBytes + e.RxBytes
	return e, true
}

func readConntrackRaw(ctx context.Context) ([]string, string) {
	// Fast path: direct procfs read (zero subprocess)
	if f, err := os.Open("/proc/net/nf_conntrack"); err == nil {
		defer f.Close()
		lines := make([]string, 0, 256)
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 512*1024)
		for sc.Scan() {
			lines = append(lines, sc.Text())
			if len(lines) >= 2000 {
				break
			}
		}
		return lines, "procfs"
	}
	// Fallback: conntrack CLI if installed
	if bin, err := exec.LookPath("conntrack"); err == nil {
		cmd := exec.CommandContext(ctx, bin, "-L")
		if out, err := cmd.Output(); err == nil {
			rawLines := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(rawLines) > 2000 {
				rawLines = rawLines[:2000]
			}
			return rawLines, "conntrack-cli"
		}
	}
	return nil, "unavailable"
}

func isConntrackAcctEnabled() bool {
	b, err := os.ReadFile("/proc/sys/net/netfilter/nf_conntrack_acct")
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(b)) == "1"
}

func buildRecentIPDomainMap(serviceName string) map[string]string {
	m := make(map[string]string)
	events := parseConnectionEventsFromLogs(serviceName, 400)
	for _, ev := range events {
		if ev.Domain == "" || ev.Destination == "" {
			continue
		}
		host := ev.Destination
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if net.ParseIP(host) != nil {
			m[host] = ev.Domain
		}
	}
	return m
}

func handleGetConntrack(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()

		cfgDir := filepath.Dir(o.DaeConfig)
		aliases := loadLANDeviceAliases(cfgDir)
		arp := readARPTable("/proc/net/arp")
		ipDomain := buildRecentIPDomainMap(o.DaeService)

		rawLines, source := readConntrackRaw(ctx)
		entries := make([]ConntrackEntry, 0, len(rawLines))

		type devAcc struct {
			rank    DeviceTrafficRank
			domCnt  map[string]int
		}
		devMap := make(map[string]*devAcc)

		for _, line := range rawLines {
			e, ok := parseConntrackLine(line)
			if !ok {
				continue
			}
			if dom, ok := ipDomain[e.DstIP]; ok {
				e.Domain = dom
			}
			mac := normalizeDeviceKey(arp[e.SrcIP][0])
			e.MAC = mac
			if mac != "" {
				if al, ok := aliases[mac]; ok {
					e.DeviceAlias = al.Alias
				}
			}
			if e.DeviceAlias == "" {
				if al, ok := aliases[normalizeDeviceKey(e.SrcIP)]; ok {
					e.DeviceAlias = al.Alias
				}
			}
			entries = append(entries, e)

			// Aggregate per-LAN-device traffic
			if isPrivateIP(e.SrcIP) {
				acc, exists := devMap[e.SrcIP]
				if !exists {
					acc = &devAcc{
						rank: DeviceTrafficRank{
							IP:    e.SrcIP,
							MAC:   e.MAC,
							Alias: e.DeviceAlias,
						},
						domCnt: make(map[string]int),
					}
					devMap[e.SrcIP] = acc
				}
				acc.rank.ActiveConns++
				acc.rank.TxBytes += e.TxBytes
				acc.rank.RxBytes += e.RxBytes
				acc.rank.TotalBytes += e.TotalBytes
				if e.Domain != "" {
					acc.domCnt[e.Domain]++
				}
			}
		}

		// Sort connections by TotalBytes desc, then ESTABLISHED first
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].TotalBytes != entries[j].TotalBytes {
				return entries[i].TotalBytes > entries[j].TotalBytes
			}
			if (entries[i].State == "ESTABLISHED") != (entries[j].State == "ESTABLISHED") {
				return entries[i].State == "ESTABLISHED"
			}
			return entries[i].TTL > entries[j].TTL
		})
		if len(entries) > 300 {
			entries = entries[:300]
		}

		devices := make([]DeviceTrafficRank, 0, len(devMap))
		for _, acc := range devMap {
			// Pick top 3 domains for this device
			type kv struct {
				d string
				c int
			}
			var dl []kv
			for d, c := range acc.domCnt {
				dl = append(dl, kv{d, c})
			}
			sort.Slice(dl, func(i, j int) bool { return dl[i].c > dl[j].c })
			for idx := 0; idx < len(dl) && idx < 3; idx++ {
				acc.rank.TopDomains = append(acc.rank.TopDomains, dl[idx].d)
			}
			devices = append(devices, acc.rank)
		}
		sort.Slice(devices, func(i, j int) bool {
			if devices[i].TotalBytes != devices[j].TotalBytes {
				return devices[i].TotalBytes > devices[j].TotalBytes
			}
			return devices[i].ActiveConns > devices[j].ActiveConns
		})

		_, hasKillTool := exec.LookPath("conntrack")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":          true,
			"source":      source,
			"acctEnabled": isConntrackAcctEnabled(),
			"canKill":     hasKillTool == nil,
			"totalActive": len(entries),
			"connections": entries,
			"devices":     devices,
		})
	}
}

func handleKillConntrack(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Proto   string `json:"proto"` // tcp | udp
			SrcIP   string `json:"srcIp"`
			SrcPort int    `json:"srcPort"`
			DstIP   string `json:"dstIp"`
			DstPort int    `json:"dstPort"`
			AllForSrc bool `json:"allForSrc"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		bin, err := exec.LookPath("conntrack")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "conntrack CLI 未安装（可执行 apt install conntrack）"})
			return
		}
		srcIP := net.ParseIP(strings.TrimSpace(req.SrcIP))
		if srcIP == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid srcIp"})
			return
		}

		var args []string
		if req.AllForSrc {
			args = []string{"-D", "-s", srcIP.String()}
		} else {
			proto := strings.ToLower(strings.TrimSpace(req.Proto))
			if proto != "tcp" && proto != "udp" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "proto must be tcp or udp"})
				return
			}
			dstIP := net.ParseIP(strings.TrimSpace(req.DstIP))
			if dstIP == nil || req.SrcPort < 1 || req.SrcPort > 65535 || req.DstPort < 1 || req.DstPort > 65535 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid 5-tuple parameters"})
				return
			}
			args = []string{
				"-D", "-p", proto,
				"-s", srcIP.String(),
				"--sport", strconv.Itoa(req.SrcPort),
				"-d", dstIP.String(),
				"--dport", strconv.Itoa(req.DstPort),
			}
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		out, runErr := exec.CommandContext(ctx, bin, args...).CombinedOutput()
		if runErr != nil {
			msg := strings.TrimSpace(string(out))
			if strings.Contains(strings.ToLower(msg), "0 flow entries") {
				writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "connection already closed"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("conntrack kill failed: %s", msg)})
			return
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "conntrack.kill", strings.Join(args, " "), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": strings.TrimSpace(string(out)),
		})
	}
}
