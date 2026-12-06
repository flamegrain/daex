package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var reValidGroupPolicy = regexp.MustCompile(`^(min_moving_avg|min_avg10|min|random|fixed\(\d+\))$`)

// handleSelectGroupPolicy switches a policy group's selection strategy (e.g. fixed(N) or min_moving_avg),
// validates with dae, backs up, writes atomically, and reloads dae.
func handleSelectGroupPolicy(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Group  string `json:"group"`
			Policy string `json:"policy"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效请求参数"})
			return
		}
		groupName := strings.TrimSpace(req.Group)
		policy := strings.TrimSpace(req.Policy)
		if groupName == "" || !reValidGroupPolicy.MatchString(policy) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的策略组名称或调度策略"})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取配置失败: " + err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		found := false
		for i := range model.Groups {
			if strings.TrimSpace(model.Groups[i].Name) == groupName {
				model.Groups[i].Policy = policy
				found = true
				break
			}
		}
		if !found {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": fmt.Sprintf("未找到策略组 [%s]", groupName)})
			return
		}

		newContent := serializeModelToDae(model)
		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, newContent)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "配置语法校验未通过", "details": msg})
			return
		}

		_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "group-policy")
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "写入配置失败: " + err.Error()})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		reloaded := true
		reloadErr := ""
		if err := reloadOrRestartDae(ctx, o.DaeService); err != nil {
			reloaded = false
			reloadErr = err.Error()
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"group":     groupName,
			"policy":    policy,
			"reloaded":  reloaded,
			"reloadErr": reloadErr,
			"message":   fmt.Sprintf("策略组 [%s] 已切换为 %s", groupName, policy),
		})
	}
}

type ResolvedIPItem struct {
	IP      string `json:"ip"`
	Version string `json:"version"` // "IPv4" | "IPv6"
	Country string `json:"country"`
	Flag    string `json:"flag"`
}

type DomainDNSDiagnostic struct {
	Host      string           `json:"host"`
	LatencyMs int              `json:"latencyMs"`
	IPs       []ResolvedIPItem `json:"ips"`
	Error     string           `json:"error,omitempty"`
}

type DomainHTTPDiagnostic struct {
	URL       string `json:"url"`
	Status    string `json:"status"` // "ok" | "error"
	HttpCode  int    `json:"httpCode"`
	LatencyMs int    `json:"latencyMs"`
	Diagnosis string `json:"diagnosis,omitempty"`
	Message   string `json:"message"`
}

type DomainDiagnosticResponse struct {
	Input     string               `json:"input"`
	Host      string               `json:"host"`
	Port      string               `json:"port"`
	CheckedAt string               `json:"checkedAt"`
	Route     RouteTraceResult     `json:"route"`
	DNS       DomainDNSDiagnostic  `json:"dns"`
	HTTP      DomainHTTPDiagnostic `json:"http"`
}

func parseDiagnosticInput(raw string) (host, ipStr, port, probeURL string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", "", "", fmt.Errorf("请输入域名、IP 或完整 URL")
	}
	if !strings.Contains(s, "://") {
		probeURL = "https://" + s
	} else {
		probeURL = s
	}
	u, pErr := url.Parse(probeURL)
	if pErr != nil || u.Hostname() == "" {
		return "", "", "", "", fmt.Errorf("无效的目标格式: %s", raw)
	}
	host = u.Hostname()
	port = u.Port()
	if port == "" {
		if u.Scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	}
	if parsedIP := net.ParseIP(host); parsedIP != nil {
		ipStr = parsedIP.String()
	}
	return host, ipStr, port, probeURL, nil
}

// handleDomainDiagnostics runs routing trace, live DNS resolution + GeoIP lookup, and real HTTP/TLS probe in parallel.
func handleDomainDiagnostics(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效请求参数"})
			return
		}
		host, ipStr, port, probeURL, err := parseDiagnosticInput(req.Target)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 7*time.Second)
		defer cancel()

		var (
			routeRes RouteTraceResult
			dnsRes   DomainDNSDiagnostic
			httpRes  DomainHTTPDiagnostic
			wg       sync.WaitGroup
		)

		wg.Add(3)
		go func() {
			defer wg.Done()
			tr, tErr := traceRouting(RouteTraceRequest{
				Domain:   host,
				IP:       ipStr,
				Port:     port,
				Protocol: "tcp",
			}, o.DaeConfig)
			if tErr == nil {
				routeRes = tr
			}
		}()

		go func() {
			defer wg.Done()
			dnsRes.Host = host
			start := time.Now()
			if ipStr != "" {
				ip := net.ParseIP(ipStr)
				ver := "IPv4"
				if ip.To4() == nil {
					ver = "IPv6"
				}
				country, flag := "未知", "🌐"
				if ip.IsPrivate() || ip.IsLoopback() {
					country, flag = "局域网私网", "🏠"
				} else if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{ip}); ccMap != nil {
					if name, fl, ok := countryInfoFromISO(ccMap[ip.String()]); ok {
						country, flag = name, fl
					}
				}
				dnsRes.IPs = []ResolvedIPItem{{IP: ip.String(), Version: ver, Country: country, Flag: flag}}
				dnsRes.LatencyMs = 1
				return
			}

			dCtx, dCancel := context.WithTimeout(ctx, 4*time.Second)
			defer dCancel()
			addrs, lErr := net.DefaultResolver.LookupIPAddr(dCtx, host)
			lat := int(time.Since(start).Milliseconds())
			if lat <= 0 {
				lat = 1
			}
			dnsRes.LatencyMs = lat
			if lErr != nil {
				dnsRes.Error = lErr.Error()
				return
			}
			netIPs := make([]net.IP, 0, len(addrs))
			seen := make(map[string]bool)
			for _, a := range addrs {
				if a.IP == nil || seen[a.IP.String()] {
					continue
				}
				seen[a.IP.String()] = true
				netIPs = append(netIPs, a.IP)
				if len(netIPs) >= 8 {
					break
				}
			}
			ccMap := lookupIPsInLocalGeoIPDat(netIPs)
			for _, ip := range netIPs {
				ver := "IPv4"
				if ip.To4() == nil {
					ver = "IPv6"
				}
				country, flag := "未知", "🌐"
				if ip.IsPrivate() || ip.IsLoopback() {
					country, flag = "局域网私网", "🏠"
				} else if ccMap != nil {
					if name, fl, ok := countryInfoFromISO(ccMap[ip.String()]); ok {
						country, flag = name, fl
					}
				}
				dnsRes.IPs = append(dnsRes.IPs, ResolvedIPItem{
					IP:      ip.String(),
					Version: ver,
					Country: country,
					Flag:    flag,
				})
			}
		}()

		go func() {
			defer wg.Done()
			probe := testSingleTarget(ConnectivityTarget{
				ID:   "diag",
				Name: host,
				Url:  probeURL,
			}, o.DaeConfig)
			httpRes = DomainHTTPDiagnostic{
				URL:       probeURL,
				Status:    probe.Status,
				HttpCode:  probe.HttpCode,
				LatencyMs: probe.Latency,
				Diagnosis: probe.Diagnosis,
				Message:   probe.Message,
			}
		}()
		wg.Wait()

		writeJSON(w, http.StatusOK, DomainDiagnosticResponse{
			Input:     strings.TrimSpace(req.Target),
			Host:      host,
			Port:      port,
			CheckedAt: time.Now().Format("15:04:05"),
			Route:     routeRes,
			DNS:       dnsRes,
			HTTP:      httpRes,
		})
	}
}

// handleGetBackupContent returns both the target backup content and the currently active config content for Diff preview.
func handleGetBackupContent(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.PathValue("name"))
		if name == "" || name == "." || name == "/" || !strings.HasSuffix(name, ".dae") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的备份文件名"})
			return
		}
		target := filepath.Join(o.BackupDir, name)
		backupBytes, err := os.ReadFile(target)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "未找到备份文件"})
			return
		}
		currBytes, _ := os.ReadFile(o.DaeConfig)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"name":           name,
			"backupContent":  string(backupBytes),
			"currentContent": string(currBytes),
		})
	}
}

type LANDeviceItem struct {
	IP            string         `json:"ip"`
	MAC           string         `json:"mac,omitempty"`
	Interface     string         `json:"iface,omitempty"`
	Alias         string         `json:"alias,omitempty"`
	Icon          string         `json:"icon,omitempty"`
	BoundAction   string         `json:"boundAction,omitempty"`
	BoundBy       string         `json:"boundBy,omitempty"` // "mac" | "sip"
	ConnCount     int            `json:"connCount"`
	Outbounds     map[string]int `json:"outbounds"`
	RecentDomains []string       `json:"recentDomains"`
	LastSeen      string         `json:"lastSeen"`
}

func readARPTable(path string) map[string][2]string {
	res := make(map[string][2]string)
	f, err := os.Open(path)
	if err != nil {
		return res
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) >= 6 {
			ip := fields[0]
			mac := fields[3]
			iface := fields[5]
			if mac != "" && mac != "00:00:00:00:00:00" {
				res[ip] = [2]string{mac, iface}
			}
		}
	}
	return res
}

func aggregateLANDevices(events []ConnectionAuditItem, arp map[string][2]string) []LANDeviceItem {
	type acc struct {
		item       LANDeviceItem
		domainSeen map[string]bool
	}
	byIP := make(map[string]*acc)

	for _, ev := range events {
		rawSrc := strings.TrimSpace(ev.SrcIP)
		if rawSrc == "" {
			continue
		}
		srcIP := rawSrc
		if h, _, err := net.SplitHostPort(rawSrc); err == nil && h != "" {
			srcIP = h
		}
		parsed := net.ParseIP(srcIP)
		if parsed == nil || parsed.IsLoopback() {
			continue
		}

		a, exists := byIP[srcIP]
		if !exists {
			a = &acc{
				item: LANDeviceItem{
					IP:        srcIP,
					Outbounds: make(map[string]int),
					LastSeen:  ev.Timestamp,
				},
				domainSeen: make(map[string]bool),
			}
			if info, ok := arp[srcIP]; ok {
				a.item.MAC = info[0]
				a.item.Interface = info[1]
			}
			byIP[srcIP] = a
		}
		a.item.ConnCount++
		if ev.Timestamp > a.item.LastSeen {
			a.item.LastSeen = ev.Timestamp
		}
		out := strings.TrimSpace(ev.Outbound)
		if out == "" {
			out = "unknown"
		}
		a.item.Outbounds[out]++

		dom := strings.TrimSpace(ev.Domain)
		if dom == "" {
			dom = strings.TrimSpace(ev.Destination)
		}
		if dom != "" && !a.domainSeen[dom] && len(a.item.RecentDomains) < 8 {
			a.domainSeen[dom] = true
			a.item.RecentDomains = append(a.item.RecentDomains, dom)
		}
	}

	out := make([]LANDeviceItem, 0, len(byIP))
	for _, a := range byIP {
		out = append(out, a.item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConnCount != out[j].ConnCount {
			return out[i].ConnCount > out[j].ConnCount
		}
		return out[i].IP < out[j].IP
	})
	return out
}

// handleGetLANDevices aggregates recent dae connection audit events by LAN client source IP.
func handleGetLANDevices(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		svc := o.DaeService
		if svc == "" {
			svc = "dae"
		}
		events := parseConnectionEventsFromLogs(svc, 1500)
		arp := readARPTable("/proc/net/arp")
		devices := aggregateLANDevices(events, arp)
		devices, groups := enrichLANDevices(devices, o.DaeConfig)

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"total":           len(devices),
			"devices":         devices,
			"availableGroups": groups,
			"updatedAt":       time.Now().Format("2006-01-02 15:04:05"),
		})
	}
}
