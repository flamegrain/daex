package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DNSUpstreamProbeResult represents a live latency/availability test of one configured dns.upstream entry.
type DNSUpstreamProbeResult struct {
	Name       string   `json:"name"`
	Address    string   `json:"address"`
	Protocol   string   `json:"protocol"` // udp | tcp | tls | https | h3 | quic
	Status     string   `json:"status"`   // ok | error
	LatencyMs  int      `json:"latencyMs"`
	Answers    []string `json:"answers,omitempty"`
	Error      string   `json:"error,omitempty"`
	TestDomain string   `json:"testDomain"`
}

// DNSLeakCheckResponse reports direct vs proxy egress IP and observed DNS resolver details.
type DNSLeakCheckResponse struct {
	Verdict        string `json:"verdict"` // no_leak | possible_leak | split_dns_ok | error
	Summary        string `json:"summary"`
	DirectEgressIP string `json:"directEgressIp,omitempty"`
	DirectCountry  string `json:"directCountry,omitempty"`
	ProxyEgressIP  string `json:"proxyEgressIp,omitempty"`
	ProxyCountry   string `json:"proxyCountry,omitempty"`
	ResolverIP     string `json:"resolverIp,omitempty"`
	ResolverISP    string `json:"resolverIsp,omitempty"`
	ResolverGeo    string `json:"resolverGeo,omitempty"`
	DomesticTestIP string `json:"domesticTestIp,omitempty"`
	ForeignTestIP  string `json:"foreignTestIp,omitempty"`
	CheckedAt      string `json:"checkedAt"`
}

// RouteSimulateRequest tests multi-dimensional dae routing & DNS routing rules.
type RouteSimulateRequest struct {
	Domain  string `json:"domain"`
	DIP     string `json:"dip"`
	DPort   string `json:"dport"`
	L4Proto string `json:"l4proto"` // tcp | udp
	MAC     string `json:"mac"`
	SIP     string `json:"sip"`
	Process string `json:"process"`
}

type RouteSimulateResponse struct {
	Matched         bool   `json:"matched"`
	Outbound        string `json:"outbound"`
	MatchedRule     string `json:"matchedRule"`
	MatchedLine     int    `json:"matchedLine"`
	Reason          string `json:"reason"`
	DNSUpstream     string `json:"dnsUpstream"`
	DNSMatchedRule  string `json:"dnsMatchedRule"`
	ResolvedIP      string `json:"resolvedIp,omitempty"`
	InputNormalized struct {
		Domain  string `json:"domain"`
		DIP     string `json:"dip"`
		DPort   string `json:"dport"`
		L4Proto string `json:"l4proto"`
		MAC     string `json:"mac"`
		SIP     string `json:"sip"`
		Process string `json:"process"`
	} `json:"inputNormalized"`
}

// buildDNSQueryPacket constructs a minimal RFC 1035 standard A-record query packet.
func buildDNSQueryPacket(domain string) ([]byte, uint16) {
	var idBytes [2]byte
	_, _ = rand.Read(idBytes[:])
	txID := binary.BigEndian.Uint16(idBytes[:])

	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, txID)
	_ = binary.Write(&buf, binary.BigEndian, uint16(0x0100)) // standard query, recursion desired
	_ = binary.Write(&buf, binary.BigEndian, uint16(1))      // QDCOUNT=1
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))      // ANCOUNT=0
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))      // NSCOUNT=0
	_ = binary.Write(&buf, binary.BigEndian, uint16(0))      // ARCOUNT=0

	for _, label := range strings.Split(strings.TrimSuffix(strings.TrimSpace(domain), "."), ".") {
		if label == "" || len(label) > 63 {
			continue
		}
		buf.WriteByte(byte(len(label)))
		buf.WriteString(label)
	}
	buf.WriteByte(0)
	_ = binary.Write(&buf, binary.BigEndian, uint16(1)) // QTYPE=A
	_ = binary.Write(&buf, binary.BigEndian, uint16(1)) // QCLASS=IN
	return buf.Bytes(), txID
}

// parseDNSARecords extracts IPv4 A records from a raw RFC 1035 response packet.
func parseDNSARecords(pkt []byte) ([]string, error) {
	if len(pkt) < 12 {
		return nil, fmt.Errorf("DNS response too short")
	}
	rcode := pkt[3] & 0x0F
	if rcode != 0 {
		return nil, fmt.Errorf("DNS rcode=%d", rcode)
	}
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))

	offset := 12
	skipName := func() bool {
		for offset < len(pkt) {
			l := int(pkt[offset])
			if l == 0 {
				offset++
				return true
			}
			if l&0xC0 == 0xC0 {
				if offset+1 >= len(pkt) {
					return false
				}
				offset += 2
				return true
			}
			offset += 1 + l
		}
		return false
	}

	for i := 0; i < qdCount; i++ {
		if !skipName() || offset+4 > len(pkt) {
			return nil, fmt.Errorf("malformed DNS question")
		}
		offset += 4
	}

	var ips []string
	for i := 0; i < anCount && offset < len(pkt); i++ {
		if !skipName() || offset+10 > len(pkt) {
			break
		}
		rtype := binary.BigEndian.Uint16(pkt[offset : offset+2])
		rdLen := int(binary.BigEndian.Uint16(pkt[offset+8 : offset+10]))
		offset += 10
		if offset+rdLen > len(pkt) {
			break
		}
		if rtype == 1 && rdLen == 4 {
			ips = append(ips, net.IP(pkt[offset:offset+4]).String())
		}
		offset += rdLen
	}
	return ips, nil
}

func probeSingleDNSUpstream(ctx context.Context, name, rawAddr, testDomain string) DNSUpstreamProbeResult {
	res := DNSUpstreamProbeResult{
		Name:       name,
		Address:    rawAddr,
		TestDomain: testDomain,
		Status:     "error",
		LatencyMs:  -1,
	}
	if testDomain == "" {
		testDomain = "cloudflare.com"
	}
	addr := strings.Trim(strings.TrimSpace(rawAddr), "'\"")
	scheme, rest, hasScheme := strings.Cut(addr, "://")
	if !hasScheme {
		scheme = "udp"
		rest = addr
	}
	scheme = strings.ToLower(strings.TrimSpace(scheme))
	res.Protocol = scheme

	pkt, _ := buildDNSQueryPacket(testDomain)
	start := time.Now()

	switch scheme {
	case "udp", "tcp+udp":
		target := rest
		if _, _, err := net.SplitHostPort(target); err != nil {
			target = net.JoinHostPort(strings.Trim(target, "[]"), "53")
		}
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "udp", target)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := conn.Write(pkt); err != nil {
			res.Error = err.Error()
			return res
		}
		buf := make([]byte, 1500)
		n, err := conn.Read(buf)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		ips, parseErr := parseDNSARecords(buf[:n])
		if parseErr != nil {
			res.Error = parseErr.Error()
			return res
		}
		res.Status = "ok"
		res.LatencyMs = int(time.Since(start).Milliseconds())
		res.Answers = ips
		return res

	case "tcp":
		target := rest
		if _, _, err := net.SplitHostPort(target); err != nil {
			target = net.JoinHostPort(strings.Trim(target, "[]"), "53")
		}
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "tcp", target)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		framed := make([]byte, 2+len(pkt))
		binary.BigEndian.PutUint16(framed[:2], uint16(len(pkt)))
		copy(framed[2:], pkt)
		if _, err := conn.Write(framed); err != nil {
			res.Error = err.Error()
			return res
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			res.Error = err.Error()
			return res
		}
		respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if respLen <= 0 || respLen > 8192 {
			res.Error = "invalid TCP DNS length"
			return res
		}
		respBuf := make([]byte, respLen)
		if _, err := io.ReadFull(conn, respBuf); err != nil {
			res.Error = err.Error()
			return res
		}
		ips, parseErr := parseDNSARecords(respBuf)
		if parseErr != nil {
			res.Error = parseErr.Error()
			return res
		}
		res.Status = "ok"
		res.LatencyMs = int(time.Since(start).Milliseconds())
		res.Answers = ips
		return res

	case "tls":
		target := rest
		host := target
		if h, _, err := net.SplitHostPort(target); err == nil {
			host = h
		} else {
			target = net.JoinHostPort(strings.Trim(target, "[]"), "853")
		}
		dialer := &tls.Dialer{
			NetDialer: &net.Dialer{Timeout: 3500 * time.Millisecond},
			Config:    &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
		}
		conn, err := dialer.DialContext(ctx, "tcp", target)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3500 * time.Millisecond))
		framed := make([]byte, 2+len(pkt))
		binary.BigEndian.PutUint16(framed[:2], uint16(len(pkt)))
		copy(framed[2:], pkt)
		if _, err := conn.Write(framed); err != nil {
			res.Error = err.Error()
			return res
		}
		var lenBuf [2]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			res.Error = err.Error()
			return res
		}
		respLen := int(binary.BigEndian.Uint16(lenBuf[:]))
		if respLen <= 0 || respLen > 8192 {
			res.Error = "invalid DoT DNS length"
			return res
		}
		respBuf := make([]byte, respLen)
		if _, err := io.ReadFull(conn, respBuf); err != nil {
			res.Error = err.Error()
			return res
		}
		ips, parseErr := parseDNSARecords(respBuf)
		if parseErr != nil {
			res.Error = parseErr.Error()
			return res
		}
		res.Status = "ok"
		res.LatencyMs = int(time.Since(start).Milliseconds())
		res.Answers = ips
		return res

	case "https", "h3":
		endpoint := addr
		if scheme == "h3" {
			endpoint = "https://" + rest
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(pkt))
		if err != nil {
			res.Error = err.Error()
			return res
		}
		req.Header.Set("Content-Type", "application/dns-message")
		req.Header.Set("Accept", "application/dns-message")
		client := &http.Client{Timeout: 4 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		if resp.StatusCode != 200 {
			res.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
			return res
		}
		ips, parseErr := parseDNSARecords(body)
		if parseErr != nil {
			res.Error = parseErr.Error()
			return res
		}
		res.Status = "ok"
		res.LatencyMs = int(time.Since(start).Milliseconds())
		res.Answers = ips
		return res

	default:
		// For quic:// or custom schemes, check TCP/UDP reachability on host:port
		u, err := url.Parse(addr)
		if err != nil || u.Host == "" {
			res.Error = "unsupported upstream scheme: " + scheme
			return res
		}
		target := u.Host
		if _, _, err := net.SplitHostPort(target); err != nil {
			target = net.JoinHostPort(target, "853")
		}
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "udp", target)
		if err != nil {
			res.Error = err.Error()
			return res
		}
		_ = conn.Close()
		res.Status = "ok"
		res.LatencyMs = int(time.Since(start).Milliseconds())
		return res
	}
}

func handleDNSUpstreamsProbe(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			TestDomain string `json:"testDomain"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		testDomain := strings.TrimSpace(req.TestDomain)
		if testDomain == "" {
			testDomain = "cloudflare.com"
		}

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		upstreams := model.Dns.Upstreams

		results := make([]DNSUpstreamProbeResult, len(upstreams))
		var wg sync.WaitGroup
		for i, up := range upstreams {
			wg.Add(1)
			go func(idx int, item DnsUpstreamItem) {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				defer cancel()
				results[idx] = probeSingleDNSUpstream(ctx, item.Tag, item.Address, testDomain)
			}(i, up)
		}
		wg.Wait()

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"testDomain": testDomain,
			"upstreams":  results,
			"checkedAt":  time.Now().Format("15:04:05"),
		})
	}
}

func handleDNSLeakCheck() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()

		resp := DNSLeakCheckResponse{
			Verdict:   "error",
			CheckedAt: time.Now().Format("15:04:05"),
		}

		var wg sync.WaitGroup
		var mu sync.Mutex

		// 1. Check egress IPs (reuses existing dual egress checker)
		wg.Add(1)
		go func() {
			defer wg.Done()
			directInfo := queryEgressSource(ctx, "https://myip.ipip.net/json", "ipip")
			proxyInfo := queryEgressSource(ctx, "http://ip-api.com/json/?fields=status,country,countryCode,query", "ip-api")
			mu.Lock()
			resp.DirectEgressIP = directInfo.IP
			resp.DirectCountry = directInfo.Country
			resp.ProxyEgressIP = proxyInfo.IP
			resp.ProxyCountry = proxyInfo.Country
			mu.Unlock()
		}()

		// 2. Query EDNS / DNS resolver identity endpoint (runs through system/proxy DNS path)
		wg.Add(1)
		go func() {
			defer wg.Done()
			client := &http.Client{Timeout: 6 * time.Second}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://edns.ip-api.com/json", nil)
			if err != nil {
				return
			}
			req.Header.Set("User-Agent", "daex-dns-diag/1.0")
			httpResp, err := client.Do(req)
			if err != nil {
				return
			}
			defer httpResp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(httpResp.Body, 16384))
			var payload struct {
				DNS struct {
					IP  string `json:"ip"`
					Geo string `json:"geo"`
				} `json:"dns"`
			}
			if json.Unmarshal(body, &payload) == nil && payload.DNS.IP != "" {
				mu.Lock()
				resp.ResolverIP = payload.DNS.IP
				resp.ResolverGeo = payload.DNS.Geo
				if parts := strings.SplitN(payload.DNS.Geo, " - ", 2); len(parts) == 2 {
					resp.ResolverISP = strings.TrimSpace(parts[1])
				}
				mu.Unlock()
			}
		}()

		// 3. Test domestic & foreign DNS resolution locally
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := &net.Resolver{}
			if ips, err := res.LookupIPAddr(ctx, "www.baidu.com"); err == nil && len(ips) > 0 {
				mu.Lock()
				resp.DomesticTestIP = ips[0].IP.String()
				mu.Unlock()
			}
			if ips, err := res.LookupIPAddr(ctx, "www.google.com"); err == nil && len(ips) > 0 {
				mu.Lock()
				resp.ForeignTestIP = ips[0].IP.String()
				mu.Unlock()
			}
		}()

		wg.Wait()

		// Evaluate verdict cleanly
		resolverLower := strings.ToLower(resp.ResolverGeo)
		isCNResolver := strings.Contains(resolverLower, "china") && !strings.Contains(resolverLower, "hong kong") && !strings.Contains(resolverLower, "taiwan")
		isCNProxy := strings.Contains(strings.ToLower(resp.ProxyCountry), "中国") && !strings.Contains(resp.ProxyCountry, "香港") && !strings.Contains(resp.ProxyCountry, "台湾")

		switch {
		case resp.ResolverIP == "" && resp.ProxyEgressIP == "":
			resp.Verdict = "error"
			resp.Summary = "无法连接到 DNS 探测服务，请检查当前网络连通性"
		case resp.ResolverIP != "" && isCNResolver && !isCNProxy && resp.ProxyEgressIP != "":
			resp.Verdict = "possible_leak"
			resp.Summary = fmt.Sprintf("检测到海外域名请求落到了国内 DNS 解析器 (%s)，可能存在 DNS 泄漏或境外域名未分流至远程 DNS", resp.ResolverGeo)
		case resp.ResolverIP != "" && !isCNResolver && resp.DomesticTestIP != "":
			resp.Verdict = "no_leak"
			resp.Summary = fmt.Sprintf("海外 DNS 正常走境外解析器 (%s)，未检测到 DNS 泄漏", resp.ResolverGeo)
		default:
			resp.Verdict = "split_dns_ok"
			resp.Summary = "DNS 解析链路正常响应"
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": resp,
		})
	}
}

func queryEgressSource(ctx context.Context, endpoint, kind string) EgressIPInfo {
	info := EgressIPInfo{Source: kind, Latency: -1}
	start := time.Now()
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	req.Header.Set("User-Agent", "curl/8.0 daex")
	resp, err := client.Do(req)
	if err != nil {
		info.Error = err.Error()
		return info
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
	info.Latency = int(time.Since(start).Milliseconds())

	if kind == "ipip" {
		var p struct {
			Data struct {
				IP       string   `json:"ip"`
				Location []string `json:"location"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &p) == nil && p.Data.IP != "" {
			info.IP = p.Data.IP
			info.Country = strings.TrimSpace(strings.Join(p.Data.Location, " "))
		}
		return info
	}

	var p struct {
		Query   string `json:"query"`
		Country string `json:"country"`
	}
	if json.Unmarshal(body, &p) == nil && p.Query != "" {
		info.IP = p.Query
		info.Country = p.Country
	}
	return info
}

// evalMultiDimCondition extends evalCondition with mac() and sip() device-level matchers.
func evalMultiDimCondition(cond, domain, dip, dport, l4proto, process, mac, sip string) (bool, string) {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return false, "空条件"
	}
	if strings.Contains(cond, "||") {
		for _, branch := range strings.Split(cond, "||") {
			if hit, reason := evalMultiDimCondition(branch, domain, dip, dport, l4proto, process, mac, sip); hit {
				return true, reason
			}
		}
		return false, "所有 || 分支均未命中"
	}
	if strings.Contains(cond, "&&") {
		var reasons []string
		for _, clause := range strings.Split(cond, "&&") {
			hit, reason := evalMultiDimCondition(clause, domain, dip, dport, l4proto, process, mac, sip)
			if !hit {
				return false, reason
			}
			reasons = append(reasons, reason)
		}
		return true, strings.Join(reasons, " && ")
	}
	if strings.HasPrefix(cond, "!") {
		hit, reason := evalMultiDimCondition(strings.TrimSpace(cond[1:]), domain, dip, dport, l4proto, process, mac, sip)
		return !hit, "取反(" + reason + ")"
	}

	lower := strings.ToLower(cond)
	if strings.HasPrefix(lower, "mac(") && strings.HasSuffix(lower, ")") {
		inner := cond[4 : len(cond)-1]
		normMac := normalizeDeviceKey(mac)
		for _, item := range strings.Split(inner, ",") {
			m := normalizeDeviceKey(strings.Trim(strings.TrimSpace(item), "'\""))
			if normMac != "" && m != "" && normMac == m {
				return true, "来源设备 MAC 匹配 " + m
			}
		}
		return false, "MAC 未匹配"
	}
	if strings.HasPrefix(lower, "sip(") && strings.HasSuffix(lower, ")") {
		inner := cond[4 : len(cond)-1]
		parsedSIP := net.ParseIP(strings.TrimSpace(sip))
		for _, item := range strings.Split(inner, ",") {
			v := strings.Trim(strings.TrimSpace(item), "'\"")
			if v == "" || parsedSIP == nil {
				continue
			}
			if strings.Contains(v, "/") {
				if _, ipNet, err := net.ParseCIDR(v); err == nil && ipNet.Contains(parsedSIP) {
					return true, "来源 IP 命中网段 " + v
				}
			} else if targetIP := net.ParseIP(v); targetIP != nil && targetIP.Equal(parsedSIP) {
				return true, "来源 IP 匹配 " + v
			}
		}
		return false, "来源 IP 未匹配"
	}
	if strings.HasPrefix(lower, "qname(") && strings.HasSuffix(lower, ")") {
		rewritten := "domain(" + cond[6:]
		return evalCondition(rewritten, domain, dip, dport, l4proto, process)
	}
	return evalCondition(cond, domain, dip, dport, l4proto, process)
}

func simulateRoute(model *DaeConfigModel, req RouteSimulateRequest) RouteSimulateResponse {
	var out RouteSimulateResponse
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	if strings.Contains(domain, "://") {
		if u, err := url.Parse(domain); err == nil && u.Hostname() != "" {
			domain = strings.ToLower(u.Hostname())
		}
	}
	dip := strings.TrimSpace(req.DIP)
	dport := strings.TrimSpace(req.DPort)
	if dport == "" {
		dport = "443"
	}
	l4proto := strings.ToLower(strings.TrimSpace(req.L4Proto))
	if l4proto == "" {
		l4proto = "tcp"
	}
	mac := normalizeDeviceKey(req.MAC)
	sip := strings.TrimSpace(req.SIP)
	proc := strings.ToLower(strings.TrimSpace(req.Process))

	out.InputNormalized.Domain = domain
	out.InputNormalized.DIP = dip
	out.InputNormalized.DPort = dport
	out.InputNormalized.L4Proto = l4proto
	out.InputNormalized.MAC = mac
	out.InputNormalized.SIP = sip
	out.InputNormalized.Process = proc

	if model == nil {
		out.Outbound = "direct"
		out.Reason = "未找到有效配置模型"
		return out
	}

	// 1. Evaluate DNS request routing
	out.DNSUpstream = "default"
	dnsMatched := false
	for _, r := range model.Dns.RequestRules {
		c := strings.TrimSpace(r.Condition)
		if c == "fallback" {
			out.DNSUpstream = strings.TrimSpace(r.Target)
			out.DNSMatchedRule = "fallback: " + out.DNSUpstream
			dnsMatched = true
			break
		}
		if hit, _ := evalMultiDimCondition(c, domain, dip, dport, l4proto, proc, mac, sip); hit {
			out.DNSUpstream = strings.TrimSpace(r.Target)
			out.DNSMatchedRule = c + " -> " + out.DNSUpstream
			dnsMatched = true
			break
		}
	}
	if !dnsMatched && strings.TrimSpace(model.Dns.Fallback) != "" {
		out.DNSUpstream = strings.TrimSpace(model.Dns.Fallback)
		out.DNSMatchedRule = "fallback: " + out.DNSUpstream
	}

	// 2. Evaluate main routing rules
	for idx, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		c := strings.TrimSpace(r.Condition)
		tgt := strings.TrimSpace(r.Target)
		if c == "fallback" {
			out.Matched = true
			out.Outbound = tgt
			out.MatchedRule = "fallback: " + tgt
			out.MatchedLine = idx + 1
			out.Reason = "命中兜底策略 (fallback)"
			return out
		}
		if hit, reason := evalMultiDimCondition(c, domain, dip, dport, l4proto, proc, mac, sip); hit {
			out.Matched = true
			out.Outbound = tgt
			out.MatchedRule = c + " -> " + tgt
			out.MatchedLine = idx + 1
			out.Reason = reason
			return out
		}
	}

	out.Outbound = "direct"
	out.Reason = "未命中任何规则，默认直连"
	return out
}

func handleRouteSimulate(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req RouteSimulateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		if strings.TrimSpace(req.Domain) == "" && strings.TrimSpace(req.DIP) == "" && strings.TrimSpace(req.MAC) == "" && strings.TrimSpace(req.SIP) == "" && strings.TrimSpace(req.Process) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "at least one condition (domain, dip, mac, sip, process) is required"})
			return
		}
		if req.DPort != "" {
			if p, err := strconv.Atoi(strings.TrimSpace(req.DPort)); err != nil || p < 1 || p > 65535 {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "dport must be 1-65535"})
				return
			}
		}

		// Auto-resolve domain to DIP if user didn't provide DIP so dip(geoip:...) rules can also be simulated
		resolvedIP := ""
		if strings.TrimSpace(req.DIP) == "" && strings.TrimSpace(req.Domain) != "" {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			host := strings.TrimSpace(req.Domain)
			if strings.Contains(host, "://") {
				if u, err := url.Parse(host); err == nil && u.Hostname() != "" {
					host = u.Hostname()
				}
			}
			if ips, err := (&net.Resolver{}).LookupIPAddr(ctx, host); err == nil && len(ips) > 0 {
				resolvedIP = ips[0].IP.String()
				req.DIP = resolvedIP
			}
		}

		model := loadConfigModelForRouting(o.DaeConfig)
		res := simulateRoute(model, req)
		res.ResolvedIP = resolvedIP

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}
}
