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

// DNSResolverProbeItem records one independent DNS resolver identity probe.
type DNSResolverProbeItem struct {
	Probe       string `json:"probe"` // edns-ip-api | google-txt | akamai-a
	ResolverIP  string `json:"resolverIp,omitempty"`
	Country     string `json:"country,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	ISP         string `json:"isp,omitempty"`
	ECSSubnet   string `json:"ecsSubnet,omitempty"`
	Status      string `json:"status"` // ok | error
	Detail      string `json:"detail,omitempty"`
}

// AIDomainDNSAudit verifies both config DNS/routing rule and live IP resolution for an AI domain.
type AIDomainDNSAudit struct {
	Domain         string `json:"domain"`
	Platform       string `json:"platform"` // claude | openai | gemini
	DNSUpstream    string `json:"dnsUpstream"`
	DNSMatchedRule string `json:"dnsMatchedRule,omitempty"`
	RouteTarget    string `json:"routeTarget"`
	ResolvedIP     string `json:"resolvedIp,omitempty"`
	ResolvedCC     string `json:"resolvedCc,omitempty"`
	Status         string `json:"status"` // ok | warn | leak | error
	Detail         string `json:"detail,omitempty"`
}

// DNSLeakCheckResponse reports direct vs proxy egress IP, multi-probe DNS resolvers, IPv6 leak & AI DNS audit.
type DNSLeakCheckResponse struct {
	Verdict          string                 `json:"verdict"` // no_leak | possible_leak | split_dns_ok | error
	Score            int                    `json:"score"`   // 0..100 leak safety score
	Summary          string                 `json:"summary"`
	DirectEgressIP   string                 `json:"directEgressIp,omitempty"`
	DirectCountry    string                 `json:"directCountry,omitempty"`
	ProxyEgressIP    string                 `json:"proxyEgressIp,omitempty"`
	ProxyCountry     string                 `json:"proxyCountry,omitempty"`
	ProxyCountryCode string                 `json:"proxyCountryCode,omitempty"`
	ResolverIP       string                 `json:"resolverIp,omitempty"`
	ResolverISP      string                 `json:"resolverIsp,omitempty"`
	ResolverGeo      string                 `json:"resolverGeo,omitempty"`
	Resolvers        []DNSResolverProbeItem `json:"resolvers,omitempty"`
	ECSExposed       bool                   `json:"ecsExposed"`
	ECSSubnet        string                 `json:"ecsSubnet,omitempty"`
	IPv6LeakStatus   string                 `json:"ipv6LeakStatus"` // ipv6_disabled | consistent | leak_direct | mismatch | unknown
	ProxyIPv6        string                 `json:"proxyIpv6,omitempty"`
	ProxyIPv6Country string                 `json:"proxyIpv6Country,omitempty"`
	IPv6Summary      string                 `json:"ipv6Summary,omitempty"`
	AIDomainChecks   []AIDomainDNSAudit     `json:"aiDomainChecks,omitempty"`
	LeakIssues       []string               `json:"leakIssues,omitempty"`
	DomesticTestIP   string                 `json:"domesticTestIp,omitempty"`
	ForeignTestIP    string                 `json:"foreignTestIp,omitempty"`
	CheckedAt        string                 `json:"checkedAt"`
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

func isDomesticDNSUpstreamName(name string) bool {
	l := strings.ToLower(strings.TrimSpace(name))
	if l == "" {
		return false
	}
	for _, kw := range []string{"alidns", "ali", "dnspod", "114", "cn", "local", "domestic", "china", "baidu", "223.5", "119.29"} {
		if strings.Contains(l, kw) {
			return true
		}
	}
	return false
}

func runDNSLeakCheck(ctx context.Context, daeConfigPath string) DNSLeakCheckResponse {
	resp := DNSLeakCheckResponse{
		Verdict:        "error",
		Score:          100,
		IPv6LeakStatus: "unknown",
		Resolvers:      []DNSResolverProbeItem{},
		AIDomainChecks: []AIDomainDNSAudit{},
		LeakIssues:     []string{},
		CheckedAt:      time.Now().Format("15:04:05"),
	}

	var wg sync.WaitGroup
	var mu sync.Mutex

	// 1. Check IPv4 direct & proxy egress IPs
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
		if proxyInfo.IP != "" {
			if ip := net.ParseIP(proxyInfo.IP); ip != nil {
				if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{ip}); ccMap != nil {
					resp.ProxyCountryCode = strings.ToUpper(ccMap[ip.String()])
				}
			}
		}
		mu.Unlock()
	}()

	// 2. Multi-probe DNS resolver detection:
	// 2a. edns.ip-api.com/json
	wg.Add(1)
	go func() {
		defer wg.Done()
		item := DNSResolverProbeItem{Probe: "edns-ip-api", Status: "error"}
		client := &http.Client{Timeout: 5500 * time.Millisecond}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://edns.ip-api.com/json", nil)
		if err != nil {
			item.Detail = err.Error()
			mu.Lock()
			resp.Resolvers = append(resp.Resolvers, item)
			mu.Unlock()
			return
		}
		req.Header.Set("User-Agent", "daex-dns-diag/2.1")
		httpResp, err := client.Do(req)
		if err != nil {
			item.Detail = err.Error()
			mu.Lock()
			resp.Resolvers = append(resp.Resolvers, item)
			mu.Unlock()
			return
		}
		defer httpResp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(httpResp.Body, 16384))
		var payload struct {
			DNS struct {
				IP  string `json:"ip"`
				Geo string `json:"geo"`
			} `json:"dns"`
			EDNS struct {
				IP  string `json:"ip"`
				Geo string `json:"geo"`
			} `json:"edns"`
		}
		if json.Unmarshal(body, &payload) == nil && payload.DNS.IP != "" {
			item.Status = "ok"
			item.ResolverIP = payload.DNS.IP
			item.Country = payload.DNS.Geo
			if parts := strings.SplitN(payload.DNS.Geo, " - ", 2); len(parts) == 2 {
				item.Country = strings.TrimSpace(parts[0])
				item.ISP = strings.TrimSpace(parts[1])
			}
			if ip := net.ParseIP(payload.DNS.IP); ip != nil {
				if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{ip}); ccMap != nil {
					item.CountryCode = strings.ToUpper(ccMap[ip.String()])
				}
			}
			if payload.EDNS.IP != "" && payload.EDNS.IP != payload.DNS.IP {
				item.ECSSubnet = payload.EDNS.IP
			}
			mu.Lock()
			resp.ResolverIP = payload.DNS.IP
			resp.ResolverGeo = payload.DNS.Geo
			resp.ResolverISP = item.ISP
			if item.ECSSubnet != "" {
				resp.ECSExposed = true
				resp.ECSSubnet = item.ECSSubnet
			}
			resp.Resolvers = append(resp.Resolvers, item)
			mu.Unlock()
			return
		}
		item.Detail = "empty response"
		mu.Lock()
		resp.Resolvers = append(resp.Resolvers, item)
		mu.Unlock()
	}()

	// 2b. Google TXT resolver + EDNS0-Client-Subnet (ECS) leak probe (o-o.myaddr.l.google.com)
	wg.Add(1)
	go func() {
		defer wg.Done()
		qCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
		defer cancel()
		item := DNSResolverProbeItem{Probe: "google-txt", Status: "error"}
		txts, err := (&net.Resolver{}).LookupTXT(qCtx, "o-o.myaddr.l.google.com")
		if err != nil || len(txts) == 0 {
			if err != nil {
				item.Detail = err.Error()
			}
			mu.Lock()
			resp.Resolvers = append(resp.Resolvers, item)
			mu.Unlock()
			return
		}
		for _, txt := range txts {
			t := strings.TrimSpace(txt)
			if strings.HasPrefix(strings.ToLower(t), "edns0-client-subnet") {
				parts := strings.Fields(t)
				if len(parts) >= 2 {
					item.ECSSubnet = parts[1]
				}
			} else if ip := net.ParseIP(t); ip != nil && item.ResolverIP == "" {
				item.ResolverIP = ip.String()
			}
		}
		if item.ResolverIP != "" {
			item.Status = "ok"
			if ip := net.ParseIP(item.ResolverIP); ip != nil {
				if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{ip}); ccMap != nil {
					item.CountryCode = strings.ToUpper(ccMap[ip.String()])
					if cnName, _, ok := countryInfoFromISO(item.CountryCode); ok {
						item.Country = cnName
					}
				}
			}
		}
		mu.Lock()
		if item.ECSSubnet != "" {
			resp.ECSExposed = true
			if resp.ECSSubnet == "" {
				resp.ECSSubnet = item.ECSSubnet
			}
		}
		if resp.ResolverIP == "" && item.ResolverIP != "" {
			resp.ResolverIP = item.ResolverIP
			resp.ResolverGeo = item.Country
		}
		resp.Resolvers = append(resp.Resolvers, item)
		mu.Unlock()
	}()

	// 2c. Akamai resolver identity probe (whoami.akamai.net)
	wg.Add(1)
	go func() {
		defer wg.Done()
		qCtx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
		defer cancel()
		item := DNSResolverProbeItem{Probe: "akamai-a", Status: "error"}
		ips, err := (&net.Resolver{}).LookupIP(qCtx, "ip4", "whoami.akamai.net")
		if err != nil || len(ips) == 0 {
			if err != nil {
				item.Detail = err.Error()
			}
			mu.Lock()
			resp.Resolvers = append(resp.Resolvers, item)
			mu.Unlock()
			return
		}
		item.Status = "ok"
		item.ResolverIP = ips[0].String()
		if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{ips[0]}); ccMap != nil {
			item.CountryCode = strings.ToUpper(ccMap[ips[0].String()])
			if cnName, _, ok := countryInfoFromISO(item.CountryCode); ok {
				item.Country = cnName
			}
		}
		mu.Lock()
		resp.Resolvers = append(resp.Resolvers, item)
		mu.Unlock()
	}()

	// 3. IPv6 egress leak check (detects IPv4-proxied + IPv6-leaked-direct split)
	wg.Add(1)
	go func() {
		defer wg.Done()
		v6Ctx, cancel := context.WithTimeout(ctx, 3500*time.Millisecond)
		defer cancel()
		v6Client := &http.Client{
			Timeout: 3200 * time.Millisecond,
			Transport: &http.Transport{
				DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
					return (&net.Dialer{Timeout: 2500 * time.Millisecond}).DialContext(dCtx, "tcp6", addr)
				},
				DisableKeepAlives: true,
			},
		}
		var v6IP string
		for _, ep := range []string{"https://api6.ipify.org", "https://6.ipw.cn"} {
			req, err := http.NewRequestWithContext(v6Ctx, http.MethodGet, ep, nil)
			if err != nil {
				continue
			}
			req.Header.Set("User-Agent", "daex-v6-check/2.1")
			r, err := v6Client.Do(req)
			if err != nil {
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(r.Body, 128))
			_ = r.Body.Close()
			if ip := net.ParseIP(strings.TrimSpace(string(body))); ip != nil && ip.To4() == nil {
				v6IP = ip.String()
				break
			}
		}
		mu.Lock()
		if v6IP == "" {
			resp.IPv6LeakStatus = "ipv6_disabled"
			resp.IPv6Summary = "当前链路无公网 IPv6 出站，不存在 IPv6 直连泄漏风险"
		} else {
			resp.ProxyIPv6 = v6IP
			if parsed := net.ParseIP(v6IP); parsed != nil {
				if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{parsed}); ccMap != nil {
					resp.ProxyIPv6Country = strings.ToUpper(ccMap[v6IP])
				}
			}
		}
		mu.Unlock()
	}()

	// 4. Test domestic, foreign & key AI domain DNS resolution + dae rule alignment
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

		model := loadConfigModelForRouting(daeConfigPath)
		aiSpecs := []struct {
			domain   string
			platform string
		}{
			{"claude.ai", "claude"},
			{"api.anthropic.com", "claude"},
			{"platform.claude.com", "claude"},
			{"chatgpt.com", "openai"},
			{"api.openai.com", "openai"},
			{"generativelanguage.googleapis.com", "gemini"},
		}
		checks := make([]AIDomainDNSAudit, len(aiSpecs))
		var aiWG sync.WaitGroup
		for i, sp := range aiSpecs {
			aiWG.Add(1)
			go func(idx int, dom, plat string) {
				defer aiWG.Done()
				audit := AIDomainDNSAudit{
					Domain:   dom,
					Platform: plat,
					Status:   "ok",
				}
				if model != nil {
					sim := simulateRoute(model, RouteSimulateRequest{Domain: dom, DPort: "443", L4Proto: "tcp"})
					audit.DNSUpstream = sim.DNSUpstream
					audit.DNSMatchedRule = sim.DNSMatchedRule
					audit.RouteTarget = sim.Outbound
				}
				qCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
				defer cancel()
				ips, err := res.LookupIP(qCtx, "ip4", dom)
				if err != nil || len(ips) == 0 {
					audit.Status = "error"
					if err != nil {
						audit.Detail = "DNS 解析失败: " + err.Error()
					}
				} else {
					audit.ResolvedIP = ips[0].String()
					if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{ips[0]}); ccMap != nil {
						audit.ResolvedCC = strings.ToUpper(ccMap[ips[0].String()])
					}
					switch {
					case audit.RouteTarget == "direct" || audit.RouteTarget == "must_direct":
						audit.Status = "leak"
						audit.Detail = "该 AI 域名命中直连规则，极易触发地区封控或 OAuth 出口分叉"
					case audit.ResolvedCC == "CN" || isPrivateIP(audit.ResolvedIP):
						audit.Status = "leak"
						audit.Detail = fmt.Sprintf("解析到中国大陆或私网 IP (%s)，疑似 DNS 污染或走国内 DNS", audit.ResolvedIP)
					case isDomesticDNSUpstreamName(audit.DNSUpstream):
						audit.Status = "warn"
						audit.Detail = fmt.Sprintf("DNS 上游命中 %s（疑似国内 DNS），建议改走境外加密 DNS", audit.DNSUpstream)
					default:
						audit.Status = "ok"
						audit.Detail = "DNS 与代理分流链路正常"
					}
				}
				checks[idx] = audit
			}(i, sp.domain, sp.platform)
		}
		aiWG.Wait()
		mu.Lock()
		resp.AIDomainChecks = checks
		mu.Unlock()
	}()

	wg.Wait()

	// Evaluate IPv6 leak verdict now that both IPv4 & IPv6 checks completed
	if resp.ProxyIPv6 != "" {
		v4CC := strings.ToUpper(resp.ProxyCountryCode)
		v6CC := strings.ToUpper(resp.ProxyIPv6Country)
		switch {
		case v6CC == "CN" && v4CC != "" && v4CC != "CN":
			resp.IPv6LeakStatus = "leak_direct"
			resp.IPv6Summary = fmt.Sprintf("高危泄漏：IPv4 出口在 %s，但 IPv6 (%s) 直连落在中国大陆", v4CC, resp.ProxyIPv6)
			resp.Score -= 30
			resp.LeakIssues = append(resp.LeakIssues, resp.IPv6Summary)
		case v6CC != "" && v4CC != "" && v6CC != v4CC:
			resp.IPv6LeakStatus = "mismatch"
			resp.IPv6Summary = fmt.Sprintf("双栈地区不一致：IPv4 在 %s，IPv6 在 %s，可能触发 AI 跨区风控", v4CC, v6CC)
			resp.Score -= 15
			resp.LeakIssues = append(resp.LeakIssues, resp.IPv6Summary)
		default:
			resp.IPv6LeakStatus = "consistent"
			resp.IPv6Summary = fmt.Sprintf("IPv6 出站 (%s) 与 IPv4 出口地区一致", resp.ProxyIPv6)
		}
	}

	// Evaluate DNS resolver leak verdict across overseas probes (avoiding split-DNS false positives)
	cnResolverDetected := false
	cnResolverLabel := ""
	resolverLower := strings.ToLower(resp.ResolverGeo)
	if strings.Contains(resolverLower, "china") && !strings.Contains(resolverLower, "hong kong") && !strings.Contains(resolverLower, "taiwan") {
		cnResolverDetected = true
		cnResolverLabel = resp.ResolverGeo
	}
	overseasProbesOK := 0
	for _, rp := range resp.Resolvers {
		if rp.Status != "ok" {
			continue
		}
		if rp.Probe == "edns-ip-api" || rp.Probe == "google-txt" {
			if rp.CountryCode == "CN" {
				cnResolverDetected = true
				cnResolverLabel = fmt.Sprintf("%s (%s)", rp.ResolverIP, rp.Country)
			} else if rp.CountryCode != "" {
				overseasProbesOK++
			}
		}
	}
	isCNProxy := resp.ProxyCountryCode == "CN" || (strings.Contains(strings.ToLower(resp.ProxyCountry), "中国") && !strings.Contains(resp.ProxyCountry, "香港") && !strings.Contains(resp.ProxyCountry, "台湾"))

	if resp.ECSExposed {
		// Check if ECS subnet falls inside China
		ecsIP := strings.Split(resp.ECSSubnet, "/")[0]
		if parsed := net.ParseIP(ecsIP); parsed != nil {
			if ccMap := lookupIPsInLocalGeoIPDat([]net.IP{parsed}); ccMap != nil && strings.ToUpper(ccMap[parsed.String()]) == "CN" {
				resp.Score -= 20
				resp.LeakIssues = append(resp.LeakIssues, fmt.Sprintf("EDNS Client Subnet (ECS) 透传了中国大陆子网 (%s)，可能暴露真实位置", resp.ECSSubnet))
			} else {
				resp.Score -= 5
			}
		}
	}

	aiLeakCount := 0
	for _, ac := range resp.AIDomainChecks {
		if ac.Status == "leak" {
			aiLeakCount++
			resp.LeakIssues = append(resp.LeakIssues, fmt.Sprintf("%s: %s", ac.Domain, ac.Detail))
		} else if ac.Status == "warn" {
			resp.Score -= 5
		}
	}
	if aiLeakCount > 0 {
		pen := aiLeakCount * 15
		if pen > 35 {
			pen = 35
		}
		resp.Score -= pen
	}

	switch {
	case resp.ResolverIP == "" && resp.ProxyEgressIP == "":
		resp.Verdict = "error"
		resp.Score = 0
		resp.Summary = "无法连接到 DNS 探测服务，请检查当前网络连通性"
	case cnResolverDetected && !isCNProxy && resp.ProxyEgressIP != "":
		resp.Verdict = "possible_leak"
		resp.Score -= 35
		if cnResolverLabel == "" {
			cnResolverLabel = resp.ResolverGeo
		}
		resp.Summary = fmt.Sprintf("检测到海外域名请求落到了国内 DNS 解析器 (%s)，存在 DNS 泄漏风险", cnResolverLabel)
		resp.LeakIssues = append(resp.LeakIssues, resp.Summary)
	case resp.IPv6LeakStatus == "leak_direct" || aiLeakCount > 0:
		resp.Verdict = "possible_leak"
		resp.Summary = fmt.Sprintf("发现 %d 项高危泄漏/分流异常，请查看下方明细并一键加固", len(resp.LeakIssues))
	case (resp.ResolverIP != "" || overseasProbesOK > 0) && !cnResolverDetected && resp.DomesticTestIP != "":
		resp.Verdict = "no_leak"
		resp.Summary = fmt.Sprintf("海外 DNS 正常走境外解析器 (%s)，IPv4/IPv6 与 AI 域名均未检测到泄漏", resp.ResolverGeo)
	default:
		resp.Verdict = "split_dns_ok"
		resp.Summary = "DNS 解析链路正常响应"
	}

	if resp.Score < 0 {
		resp.Score = 0
	}
	if resp.Score > 100 {
		resp.Score = 100
	}
	return resp
}

func handleDNSLeakCheck(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		resp := runDNSLeakCheck(ctx, o.DaeConfig)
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
