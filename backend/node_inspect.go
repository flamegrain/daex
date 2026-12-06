package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// NodeInspectResult contains deep transport, TLS, server IP ASN/purity, and optional E2E checks for a single node.
type NodeInspectResult struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	Protocol      string `json:"protocol"`
	Host          string `json:"host"`
	Port          string `json:"port"`
	ResolvedIP    string `json:"resolvedIp,omitempty"`
	TCPMs         int    `json:"tcpMs"`
	TLSMs         int    `json:"tlsMs"`
	TLSVersion    string `json:"tlsVersion,omitempty"`
	TLSALPN       string `json:"tlsAlpn,omitempty"`
	TLSCertCN     string `json:"tlsCertCn,omitempty"`
	TLSCertExpiry string `json:"tlsCertExpiry,omitempty"`
	Country       string `json:"country,omitempty"`
	CountryCode   string `json:"countryCode,omitempty"`
	City          string `json:"city,omitempty"`
	ISP           string `json:"isp,omitempty"`
	Org           string `json:"org,omitempty"`
	ASN           string `json:"asn,omitempty"`
	IPType        string `json:"ipType,omitempty"` // residential | datacenter | mobile | unknown
	IsHosting     bool   `json:"isHosting"`
	IsProxy       bool   `json:"isProxy"`
	IsMobile      bool   `json:"isMobile"`
	E2ESupported  bool   `json:"e2eSupported"`
	E2EEgressIP   string `json:"e2eEgressIp,omitempty"`
	E2ETTFBMs     int    `json:"e2eTtfbMs"`
	Status        string `json:"status"` // ok | degraded | unreachable
	Error         string `json:"error,omitempty"`
	CheckedAt     string `json:"checkedAt"`
}

func tlsVersionName(v uint16) string {
	switch v {
	case tls.VersionTLS13:
		return "TLS 1.3"
	case tls.VersionTLS12:
		return "TLS 1.2"
	case tls.VersionTLS11:
		return "TLS 1.1"
	default:
		return ""
	}
}

func inspectSingleNode(ctx context.Context, node NodeItem) NodeInspectResult {
	res := NodeInspectResult{
		Key:       node.Key,
		Name:      node.Name,
		Protocol:  node.Protocol,
		Host:      node.Address,
		Port:      node.Port,
		TCPMs:     -1,
		TLSMs:     -1,
		E2ETTFBMs: -1,
		IPType:    "unknown",
		Status:    "unreachable",
		CheckedAt: time.Now().Format("15:04:05"),
	}

	host := strings.TrimSpace(node.Address)
	port := strings.TrimSpace(node.Port)
	if host == "" || host == "-" || port == "" || port == "-" {
		res.Error = "节点缺少有效主机或端口"
		return res
	}

	// 1. Resolve host IP
	resolvedIP := host
	if net.ParseIP(host) == nil {
		if ips, err := (&net.Resolver{}).LookupIPAddr(ctx, host); err == nil && len(ips) > 0 {
			for _, ip := range ips {
				if ip.IP.To4() != nil {
					resolvedIP = ip.IP.String()
					break
				}
			}
			if resolvedIP == host {
				resolvedIP = ips[0].IP.String()
			}
		}
	}
	res.ResolvedIP = resolvedIP

	// 2. TCP connect RTT
	addr := net.JoinHostPort(host, port)
	tcpStart := time.Now()
	dialer := net.Dialer{Timeout: 4 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		res.Error = "TCP 连接失败: " + err.Error()
	} else {
		res.TCPMs = int(time.Since(tcpStart).Milliseconds())
		res.Status = "ok"
		_ = conn.Close()
	}

	// 3. TLS handshake probe (when protocol uses TLS or URL indicates security=tls/reality)
	rawLower := strings.ToLower(node.URL)
	wantsTLS := node.Protocol == "TROJAN" || node.Protocol == "HTTPS" ||
		strings.Contains(rawLower, "security=tls") ||
		strings.Contains(rawLower, "tls=1") ||
		strings.Contains(rawLower, "tls=true")
	if wantsTLS && res.TCPMs >= 0 {
		sni := host
		if u, uErr := url.Parse(node.URL); uErr == nil {
			if qSni := strings.TrimSpace(u.Query().Get("sni")); qSni != "" {
				sni = qSni
			} else if qPeer := strings.TrimSpace(u.Query().Get("peer")); qPeer != "" {
				sni = qPeer
			}
		}
		tlsStart := time.Now()
		tlsConn, tlsErr := (&tls.Dialer{
			NetDialer: &net.Dialer{Timeout: 4 * time.Second},
			Config: &tls.Config{
				ServerName:         sni,
				InsecureSkipVerify: true, // inspect cert even if self-signed
				NextProtos:         []string{"h2", "http/1.1"},
				MinVersion:         tls.VersionTLS12,
			},
		}).DialContext(ctx, "tcp", addr)
		if tlsErr == nil {
			res.TLSMs = int(time.Since(tlsStart).Milliseconds())
			if tc, ok := tlsConn.(*tls.Conn); ok {
				st := tc.ConnectionState()
				res.TLSVersion = tlsVersionName(st.Version)
				res.TLSALPN = st.NegotiatedProtocol
				if len(st.PeerCertificates) > 0 {
					cert := st.PeerCertificates[0]
					res.TLSCertCN = cert.Subject.CommonName
					res.TLSCertExpiry = cert.NotAfter.Format("2006-01-02")
				}
			}
			_ = tlsConn.Close()
		}
	}

	// 4. E2E HTTP proxy probe when protocol is HTTP/HTTPS (native Go transport support)
	if (node.Protocol == "HTTP" || node.Protocol == "HTTPS") && res.TCPMs >= 0 {
		if proxyURL, pErr := url.Parse(node.URL); pErr == nil {
			res.E2ESupported = true
			e2eStart := time.Now()
			client := &http.Client{
				Timeout: 6 * time.Second,
				Transport: &http.Transport{
					Proxy: http.ProxyURL(proxyURL),
				},
			}
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.ipify.org", nil)
			if httpResp, hErr := client.Do(req); hErr == nil {
				body, _ := io.ReadAll(io.LimitReader(httpResp.Body, 128))
				_ = httpResp.Body.Close()
				if httpResp.StatusCode == 200 {
					res.E2ETTFBMs = int(time.Since(e2eStart).Milliseconds())
					res.E2EEgressIP = strings.TrimSpace(string(body))
				}
			}
		}
	}

	// 5. Server/Egress IP GeoIP + ASN + Purity lookup (via ip-api.com)
	lookupIP := res.E2EEgressIP
	if lookupIP == "" {
		lookupIP = res.ResolvedIP
	}
	if net.ParseIP(lookupIP) != nil && !isPrivateIP(lookupIP) {
		client := &http.Client{Timeout: 4 * time.Second}
		apiURL := fmt.Sprintf("http://ip-api.com/json/%s?fields=status,country,countryCode,city,isp,org,as,mobile,proxy,hosting", url.PathEscape(lookupIP))
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
		if resp, err := client.Do(req); err == nil {
			defer resp.Body.Close()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
			var geo struct {
				Status      string `json:"status"`
				Country     string `json:"country"`
				CountryCode string `json:"countryCode"`
				City        string `json:"city"`
				ISP         string `json:"isp"`
				Org         string `json:"org"`
				AS          string `json:"as"`
				Mobile      bool   `json:"mobile"`
				Proxy       bool   `json:"proxy"`
				Hosting     bool   `json:"hosting"`
			}
			if json.Unmarshal(body, &geo) == nil && geo.Status == "success" {
				res.Country = geo.Country
				res.CountryCode = geo.CountryCode
				res.City = geo.City
				res.ISP = geo.ISP
				res.Org = geo.Org
				res.ASN = geo.AS
				res.IsHosting = geo.Hosting
				res.IsProxy = geo.Proxy
				res.IsMobile = geo.Mobile
				switch {
				case geo.Mobile:
					res.IPType = "mobile"
				case geo.Hosting || geo.Proxy:
					res.IPType = "datacenter"
				default:
					res.IPType = "residential"
				}
			}
		}
	}

	if res.TCPMs >= 300 && res.Status == "ok" {
		res.Status = "degraded"
	}
	return res
}

func handleInspectNode(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Key     string `json:"key"`
			URL     string `json:"url"`
			Name    string `json:"name"`
			Address string `json:"address"`
			Port    string `json:"port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}

		var target NodeItem
		if strings.TrimSpace(req.URL) != "" {
			target = parseNodeURL(req.Key, req.URL)
			if strings.TrimSpace(req.Name) != "" {
				target.Name = strings.TrimSpace(req.Name)
			}
		} else if strings.TrimSpace(req.Key) != "" {
			if b, err := os.ReadFile(o.DaeConfig); err == nil {
				for _, n := range parseNodesFromConfig(string(b)) {
					if n.Key == req.Key || n.Name == req.Key {
						target = n
						break
					}
				}
			}
		}
		if target.Address == "" || target.Address == "-" {
			target.Key = req.Key
			target.Name = req.Name
			target.Address = req.Address
			target.Port = req.Port
		}

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		res := inspectSingleNode(ctx, target)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"result": res,
		})
	}
}

// DefaultJunkNodeRegex matches common airport notice/info pseudo-nodes.
const DefaultJunkNodeRegex = `剩余流量|过期|到期|官网|重置|套餐|续费|邀请|通知|群组|频道|失联|地址|客服|Traffic|Expire|Reset|Website`

// RegionalGroupPreset defines one-click regional auto-group generation metadata.
type RegionalGroupPreset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Label   string `json:"label"`
	Flag    string `json:"flag"`
	Pattern string `json:"pattern"`
	Count   int    `json:"count"`
}

var regionalGroupPresets = []RegionalGroupPreset{
	{ID: "hk", Name: "hk_group", Label: "香港节点", Flag: "🇭🇰", Pattern: `香港|HK|Hong\s*Kong|🇭🇰`},
	{ID: "tw", Name: "tw_group", Label: "台湾节点", Flag: "🇹🇼", Pattern: `台湾|台灣|TW|Taiwan|🇹🇼`},
	{ID: "jp", Name: "jp_group", Label: "日本节点", Flag: "🇯🇵", Pattern: `日本|JP|Japan|Tokyo|Osaka|🇯🇵`},
	{ID: "sg", Name: "sg_group", Label: "新加坡节点", Flag: "🇸🇬", Pattern: `新加坡|狮城|SG|Singapore|🇸🇬`},
	{ID: "us", Name: "us_group", Label: "美国节点", Flag: "🇺🇸", Pattern: `美国|美國|US|United\s*States|USA|Los\s*Angeles|San\s*Jose|🇺🇸`},
	{ID: "kr", Name: "kr_group", Label: "韩国节点", Flag: "🇰🇷", Pattern: `韩国|韓國|KR|Korea|Seoul|🇰🇷`},
	{ID: "uk", Name: "uk_group", Label: "英国节点", Flag: "🇬🇧", Pattern: `英国|英國|UK|GB|United\s*Kingdom|London|🇬🇧`},
	{ID: "de", Name: "de_group", Label: "德国节点", Flag: "🇩🇪", Pattern: `德国|德國|DE|Germany|Frankfurt|🇩🇪`},
}

func handleGroupWizardPreview(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		allNodes := collectAllNodesForWizard(ctx, string(b), o.DaeConfig)
		junkRe := regexp.MustCompile("(?i)" + DefaultJunkNodeRegex)

		junkNodes := make([]string, 0)
		cleanNodes := make([]NodeItem, 0, len(allNodes))
		for _, n := range allNodes {
			if junkRe.MatchString(n.Name) || junkRe.MatchString(n.Key) {
				junkNodes = append(junkNodes, n.Name)
			} else {
				cleanNodes = append(cleanNodes, n)
			}
		}

		regions := make([]RegionalGroupPreset, 0, len(regionalGroupPresets))
		for _, p := range regionalGroupPresets {
			re := regexp.MustCompile("(?i)" + p.Pattern)
			cnt := 0
			for _, n := range cleanNodes {
				if re.MatchString(n.Name) || re.MatchString(n.Key) || re.MatchString(n.Country) {
					cnt++
				}
			}
			item := p
			item.Count = cnt
			regions = append(regions, item)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"totalNodes":     len(allNodes),
			"junkCount":      len(junkNodes),
			"junkSamples":    junkNodes,
			"junkRegex":      DefaultJunkNodeRegex,
			"regionPresets":  regions,
		})
	}
}

func collectAllNodesForWizard(ctx context.Context, cfgContent, cfgPath string) []NodeItem {
	nodes := parseNodesFromConfig(cfgContent)
	model := parseDaeConfigToModel(cfgContent)
	for _, sub := range model.Subscriptions {
		subNodes, err := fetchSubscriptionNodes(ctx, sub.Tag, sub.URL, cfgPath)
		if err == nil {
			nodes = append(nodes, subNodes...)
		}
	}
	return nodes
}

func handleGroupWizardApply(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ApplyJunkFilterToExisting bool     `json:"applyJunkFilterToExisting"`
			JunkRegex                 string   `json:"junkRegex"`
			CreateRegionIDs           []string `json:"createRegionIds"`
			Policy                    string   `json:"policy"` // min_moving_avg | min_avg10 | min | random
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		junkRegex := strings.TrimSpace(req.JunkRegex)
		if junkRegex == "" {
			junkRegex = DefaultJunkNodeRegex
		}
		if _, err := regexp.Compile(junkRegex); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid junk regex: " + err.Error()})
			return
		}
		policy := strings.TrimSpace(req.Policy)
		if policy == "" {
			policy = "min_moving_avg"
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		junkExpr := fmt.Sprintf("!name(regex: '%s')", strings.ReplaceAll(junkRegex, "'", ""))

		updatedGroups := 0
		if req.ApplyJunkFilterToExisting {
			for i := range model.Groups {
				if len(model.Groups[i].Filters) == 0 {
					model.Groups[i].Filters = []string{junkExpr}
					updatedGroups++
					continue
				}
				alreadyHas := false
				for _, f := range model.Groups[i].Filters {
					if strings.Contains(f, "!name(regex:") && strings.Contains(f, "剩余流量") {
						alreadyHas = true
						break
					}
				}
				if !alreadyHas {
					// Append && junkExpr to existing filters
					for j, f := range model.Groups[i].Filters {
						model.Groups[i].Filters[j] = strings.TrimSpace(f) + " && " + junkExpr
					}
					updatedGroups++
				}
			}
		}

		existingNames := make(map[string]bool)
		for _, g := range model.Groups {
			existingNames[g.Name] = true
		}

		presetByID := make(map[string]RegionalGroupPreset)
		for _, p := range regionalGroupPresets {
			presetByID[p.ID] = p
		}

		createdGroups := make([]string, 0)
		for _, id := range req.CreateRegionIDs {
			p, ok := presetByID[strings.ToLower(strings.TrimSpace(id))]
			if !ok || existingNames[p.Name] {
				continue
			}
			filterExpr := fmt.Sprintf("name(regex: '(?i)%s') && %s", p.Pattern, junkExpr)
			model.Groups = append(model.Groups, ConfigGroupItem{
				Name:    p.Name,
				Policy:  policy,
				Filters: []string{filterExpr},
			})
			existingNames[p.Name] = true
			createdGroups = append(createdGroups, p.Name)
		}

		if updatedGroups == 0 && len(createdGroups) == 0 {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":            true,
				"updatedGroups": 0,
				"createdGroups": createdGroups,
				"reloaded":      false,
			})
			return
		}

		newContent := serializeModelToDae(model)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if _, statErr := os.Stat(o.DaeBin); statErr == nil {
			if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "dae validate failed: " + msg})
				return
			}
		}
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		reloaded := false
		reloadErr := ""
		if err := reloadOrRestartDae(ctx, o.DaeService); err == nil {
			reloaded = true
		} else {
			reloadErr = err.Error()
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "group.wizard", fmt.Sprintf("updated=%d created=%v", updatedGroups, createdGroups), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"updatedGroups": updatedGroups,
			"createdGroups": createdGroups,
			"reloaded":      reloaded,
			"reloadErr":     reloadErr,
		})
	}
}
