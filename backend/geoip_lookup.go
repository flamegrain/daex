package main

import (
	"context"
	"encoding/binary"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
)

type geoCacheEntry struct {
	cc        string
	expiresAt time.Time
}

var (
	geoCacheMu sync.RWMutex
	geoCache   = make(map[string]geoCacheEntry)
)

var geoIPSearchPaths = []string{
	"/usr/local/share/dae/geoip.dat",
	"/etc/dae/geoip.dat",
	"/usr/share/dae/geoip.dat",
}

type ipLookupTarget struct {
	key      string
	isV4     bool
	v4       uint32
	v6       [16]byte
	bestMask uint32
	bestCC   string
}

func makeIPLookupTarget(ip net.IP) (ipLookupTarget, bool) {
	if ip == nil || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return ipLookupTarget{}, false
	}
	if v4 := ip.To4(); v4 != nil {
		return ipLookupTarget{
			key:  ip.String(),
			isV4: true,
			v4:   binary.BigEndian.Uint32(v4),
		}, true
	}
	if v6 := ip.To16(); v6 != nil {
		var arr [16]byte
		copy(arr[:], v6)
		return ipLookupTarget{
			key:  ip.String(),
			isV4: false,
			v6:   arr,
		}, true
	}
	return ipLookupTarget{}, false
}

func matchIPv6Prefix(ip [16]byte, netBytes []byte, prefix uint32) bool {
	if len(netBytes) != 16 || prefix > 128 {
		return false
	}
	fullBytes := int(prefix / 8)
	remBits := prefix % 8
	for i := 0; i < fullBytes; i++ {
		if ip[i] != netBytes[i] {
			return false
		}
	}
	if remBits > 0 {
		mask := byte(0xFF) << (8 - remBits)
		if (ip[fullBytes] & mask) != (netBytes[fullBytes] & mask) {
			return false
		}
	}
	return true
}

// lookupIPsInGeoIPBytes performs a single zero-retention streaming pass over V2Ray geoip.dat bytes
// to resolve country codes for all requested IPs without keeping a large in-memory index.
func lookupIPsInGeoIPBytes(data []byte, ips []net.IP) map[string]string {
	targets := make([]ipLookupTarget, 0, len(ips))
	seen := make(map[string]struct{}, len(ips))
	for _, ip := range ips {
		t, ok := makeIPLookupTarget(ip)
		if !ok {
			continue
		}
		if _, dup := seen[t.key]; dup {
			continue
		}
		seen[t.key] = struct{}{}
		targets = append(targets, t)
	}
	res := make(map[string]string, len(targets))
	if len(targets) == 0 || len(data) == 0 {
		return res
	}

	pos := 0
	for pos < len(data) {
		tag, n := binary.Uvarint(data[pos:])
		if n <= 0 {
			break
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7

		switch wireType {
		case 2:
			l, m := binary.Uvarint(data[pos:])
			if m <= 0 || pos+m+int(l) > len(data) {
				goto done
			}
			pos += m
			payload := data[pos : pos+int(l)]
			pos += int(l)
			if fieldNum == 1 {
				scanGeoIPEntryForTargets(payload, targets)
			}
		case 0:
			_, m := binary.Uvarint(data[pos:])
			if m <= 0 {
				goto done
			}
			pos += m
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			goto done
		}
	}

done:
	for _, t := range targets {
		if t.bestCC != "" {
			res[t.key] = t.bestCC
		}
	}
	return res
}

func scanGeoIPEntryForTargets(buf []byte, targets []ipLookupTarget) {
	// Pass 1: find country_code (field 1) first so we can skip non-ISO entries immediately
	var cc string
	pos := 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 2:
			l, m := binary.Uvarint(buf[pos:])
			if m <= 0 || pos+m+int(l) > len(buf) {
				return
			}
			pos += m
			if fieldNum == 1 {
				cc = strings.ToUpper(strings.TrimSpace(string(buf[pos : pos+int(l)])))
			}
			pos += int(l)
		case 0:
			_, m := binary.Uvarint(buf[pos:])
			if m <= 0 {
				return
			}
			pos += m
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			return
		}
	}

	// Only accept 2-letter ISO-3166 country codes (skip PRIVATE, CLOUDFLARE, GOOGLE, etc.)
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return
	}

	// Pass 2: scan CIDRs (field 2) directly against target IPs with zero heap allocations
	pos = 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 2:
			l, m := binary.Uvarint(buf[pos:])
			if m <= 0 || pos+m+int(l) > len(buf) {
				return
			}
			pos += m
			sub := buf[pos : pos+int(l)]
			pos += int(l)
			if fieldNum == 2 {
				ipBytes, prefix, ok := parseGeoIPCIDR(sub)
				if !ok {
					continue
				}
				if len(ipBytes) == 4 && prefix <= 32 {
					ipVal := binary.BigEndian.Uint32(ipBytes)
					var mask uint32
					if prefix > 0 {
						mask = ^uint32(0) << (32 - prefix)
					}
					netVal := ipVal & mask
					for i := range targets {
						if !targets[i].isV4 {
							continue
						}
						if (targets[i].v4&mask) == netVal && (targets[i].bestCC == "" || prefix > targets[i].bestMask) {
							targets[i].bestMask = prefix
							targets[i].bestCC = cc
						}
					}
				} else if len(ipBytes) == 16 && prefix <= 128 {
					for i := range targets {
						if targets[i].isV4 {
							continue
						}
						if matchIPv6Prefix(targets[i].v6, ipBytes, prefix) && (targets[i].bestCC == "" || prefix > targets[i].bestMask) {
							targets[i].bestMask = prefix
							targets[i].bestCC = cc
						}
					}
				}
			}
		case 0:
			_, m := binary.Uvarint(buf[pos:])
			if m <= 0 {
				return
			}
			pos += m
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			return
		}
	}
}

func parseGeoIPCIDR(buf []byte) ([]byte, uint32, bool) {
	var ipBytes []byte
	var prefix uint32
	pos := 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return nil, 0, false
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7

		switch wireType {
		case 2:
			l, m := binary.Uvarint(buf[pos:])
			if m <= 0 || pos+m+int(l) > len(buf) {
				return nil, 0, false
			}
			pos += m
			if fieldNum == 1 {
				ipBytes = buf[pos : pos+int(l)]
			}
			pos += int(l)
		case 0:
			v, m := binary.Uvarint(buf[pos:])
			if m <= 0 {
				return nil, 0, false
			}
			pos += m
			if fieldNum == 2 {
				prefix = uint32(v)
			}
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			return nil, 0, false
		}
	}
	if len(ipBytes) != 4 && len(ipBytes) != 16 {
		return nil, 0, false
	}
	return ipBytes, prefix, true
}

func lookupIPsInLocalGeoIPDat(ips []net.IP) map[string]string {
	if len(ips) == 0 {
		return nil
	}
	for _, p := range geoIPSearchPaths {
		data, err := os.ReadFile(p)
		if err != nil || len(data) == 0 {
			continue
		}
		return lookupIPsInGeoIPBytes(data, ips)
	}
	return nil
}

func isoCodeToFlag(cc string) string {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return "🌐"
	}
	return string([]rune{0x1F1E6 + rune(cc[0]-'A'), 0x1F1E6 + rune(cc[1]-'A')})
}

var isoCountryNamesZH = map[string]string{
	"HK": "中国香港",
	"TW": "中国台湾",
	"MO": "中国澳门",
	"CN": "中国大陆",
	"JP": "日本",
	"SG": "新加坡",
	"US": "美国",
	"KR": "韩国",
	"GB": "英国",
	"UK": "英国",
	"DE": "德国",
	"FR": "法国",
	"NL": "荷兰",
	"CA": "加拿大",
	"AU": "澳大利亚",
	"RU": "俄罗斯",
	"IN": "印度",
	"BR": "巴西",
	"IT": "意大利",
	"ES": "西班牙",
	"CH": "瑞士",
	"SE": "瑞典",
	"FI": "芬兰",
	"NO": "挪威",
	"DK": "丹麦",
	"PL": "波兰",
	"TR": "土耳其",
	"MY": "马来西亚",
	"TH": "泰国",
	"VN": "越南",
	"PH": "菲律宾",
	"ID": "印度尼西亚",
	"AE": "阿联酋",
	"IL": "以色列",
	"ZA": "南非",
	"MX": "墨西哥",
	"AR": "阿根廷",
	"CL": "智利",
	"NZ": "新西兰",
	"IE": "爱尔兰",
	"AT": "奥地利",
	"BE": "比利时",
	"CZ": "捷克",
	"LU": "卢森堡",
	"UA": "乌克兰",
	"PT": "葡萄牙",
	"GR": "希腊",
	"RO": "罗马尼亚",
	"HU": "匈牙利",
	"BG": "保加利亚",
	"EE": "爱沙尼亚",
	"LV": "拉脱维亚",
	"LT": "立陶宛",
	"IS": "冰岛",
	"SA": "沙特阿拉伯",
	"KZ": "哈萨克斯坦",
}

func countryInfoFromISO(cc string) (name, flag string, ok bool) {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if cc == "UK" {
		cc = "GB"
	}
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return "", "", false
	}
	name, exists := isoCountryNamesZH[cc]
	if !exists {
		name = cc
	}
	return name, isoCodeToFlag(cc), true
}

func extractFlagISOFromText(text string) string {
	runes := []rune(text)
	for i := 0; i+1 < len(runes); i++ {
		r1, r2 := runes[i], runes[i+1]
		if r1 >= 0x1F1E6 && r1 <= 0x1F1FF && r2 >= 0x1F1E6 && r2 <= 0x1F1FF {
			return string([]byte{byte('A' + (r1 - 0x1F1E6)), byte('A' + (r2 - 0x1F1E6))})
		}
	}
	return ""
}

var tokenToISO = map[string]string{
	"HK": "HK", "HKG": "HK", "HONGKONG": "HK",
	"TW": "TW", "TPE": "TW", "TAIWAN": "TW", "TAIPEI": "TW",
	"MO": "MO", "MFM": "MO", "MACAU": "MO", "MACAO": "MO",
	"JP": "JP", "JPN": "JP", "JAPAN": "JP", "NRT": "JP", "HND": "JP", "TYO": "JP", "TOKYO": "JP", "OSA": "JP", "KIX": "JP", "OSAKA": "JP",
	"SG": "SG", "SGP": "SG", "SIN": "SG", "SINGAPORE": "SG",
	"US": "US", "USA": "US", "AMERICA": "US", "SV": "US", "SJC": "US", "LAX": "US", "SFO": "US", "SEA": "US", "NYC": "US", "EWR": "US", "IAD": "US", "DFW": "US", "ORD": "US", "MIA": "US", "ATL": "US", "DEN": "US", "PHX": "US", "LAS": "US", "SILICONVALLEY": "US",
	"KR": "KR", "KOR": "KR", "KOREA": "KR", "ICN": "KR", "SEL": "KR", "SEOUL": "KR",
	"GB": "GB", "UK": "GB", "BRITAIN": "GB", "ENGLAND": "GB", "LON": "GB", "LHR": "GB", "LONDON": "GB",
	"DE": "DE", "GER": "DE", "GERMANY": "DE", "FRA": "DE", "FRANKFURT": "DE", "BERLIN": "DE",
	"FR": "FR", "FRANCE": "FR", "CDG": "FR", "PAR": "FR", "PARIS": "FR",
	"NL": "NL", "NLD": "NL", "NETHERLANDS": "NL", "AMS": "NL", "AMSTERDAM": "NL",
	"CA": "CA", "CAN": "CA", "CANADA": "CA", "YVR": "CA", "YYZ": "CA", "TOR": "CA", "TORONTO": "CA", "VANCOUVER": "CA",
	"AU": "AU", "AUS": "AU", "AUSTRALIA": "AU", "SYD": "AU", "MEL": "AU", "SYDNEY": "AU",
	"RU": "RU", "RUS": "RU", "RUSSIA": "RU", "MOW": "RU", "MOSCOW": "RU",
	"IN": "IN", "IND": "IN", "INDIA": "IN", "BOM": "IN", "MUMBAI": "IN",
	"BR": "BR", "BRA": "BR", "BRAZIL": "BR", "GRU": "BR",
	"TR": "TR", "TUR": "TR", "TURKEY": "TR", "IST": "TR",
	"CH": "CH", "CHE": "CH", "SWITZERLAND": "CH", "ZRH": "CH", "ZURICH": "CH",
	"SE": "SE", "SWE": "SE", "SWEDEN": "SE", "ARN": "SE",
	"FI": "FI", "FIN": "FI", "FINLAND": "FI", "HEL": "FI",
	"PL": "PL", "POL": "PL", "POLAND": "PL", "WAW": "PL",
	"IT": "IT", "ITA": "IT", "ITALY": "IT", "MIL": "IT", "MXP": "IT",
	"ES": "ES", "ESP": "ES", "SPAIN": "ES", "MAD": "ES",
	"MY": "MY", "MYS": "MY", "MALAYSIA": "MY", "KUL": "MY",
	"TH": "TH", "THA": "TH", "THAILAND": "TH", "BKK": "TH",
	"VN": "VN", "VNM": "VN", "VIETNAM": "VN", "SGN": "VN", "HAN": "VN",
	"PH": "PH", "PHL": "PH", "PHILIPPINES": "PH", "MNL": "PH",
	"ID": "ID", "IDN": "ID", "INDONESIA": "ID", "CGK": "ID",
	"AE": "AE", "UAE": "AE", "DXB": "AE", "DUBAI": "AE",
	"IE": "IE", "IRL": "IE", "IRELAND": "IE", "DUB": "IE",
	"LU": "LU", "LUX": "LU", "LUXEMBOURG": "LU",
}

var zhKeywordToISO = []struct {
	kw  string
	iso string
}{
	{"香港", "HK"},
	{"台湾", "TW"},
	{"台北", "TW"},
	{"澳门", "MO"},
	{"日本", "JP"},
	{"东京", "JP"},
	{"大阪", "JP"},
	{"新加坡", "SG"},
	{"狮城", "SG"},
	{"美国", "US"},
	{"洛杉矶", "US"},
	{"圣何塞", "US"},
	{"硅谷", "US"},
	{"西雅图", "US"},
	{"纽约", "US"},
	{"韩国", "KR"},
	{"首尔", "KR"},
	{"英国", "GB"},
	{"伦敦", "GB"},
	{"德国", "DE"},
	{"法兰克福", "DE"},
	{"法国", "FR"},
	{"巴黎", "FR"},
	{"荷兰", "NL"},
	{"阿姆斯特丹", "NL"},
	{"加拿大", "CA"},
	{"澳大利亚", "AU"},
	{"澳洲", "AU"},
	{"悉尼", "AU"},
	{"俄罗斯", "RU"},
	{"印度", "IN"},
	{"土耳其", "TR"},
	{"巴西", "BR"},
	{"瑞士", "CH"},
	{"瑞典", "SE"},
	{"芬兰", "FI"},
	{"波兰", "PL"},
	{"意大利", "IT"},
	{"西班牙", "ES"},
	{"马来西亚", "MY"},
	{"泰国", "TH"},
	{"越南", "VN"},
	{"菲律宾", "PH"},
	{"印尼", "ID"},
	{"阿联酋", "AE"},
	{"迪拜", "AE"},
	{"爱尔兰", "IE"},
	{"卢森堡", "LU"},
}

func detectCountryFromName(name, key string) (country, flag string, ok bool) {
	combined := name + " " + key
	if cc := extractFlagISOFromText(combined); cc != "" {
		return countryInfoFromISO(cc)
	}
	for _, entry := range zhKeywordToISO {
		if strings.Contains(combined, entry.kw) {
			return countryInfoFromISO(entry.iso)
		}
	}
	tokens := strings.FieldsFunc(strings.ToUpper(combined), func(r rune) bool {
		return !unicode.IsLetter(r)
	})
	for _, tok := range tokens {
		if iso, exists := tokenToISO[tok]; exists {
			return countryInfoFromISO(iso)
		}
	}
	return "", "", false
}

func extractHostFromNodeRaw(rawURL string, preferExit bool) string {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return ""
	}
	hop := s
	if strings.Contains(s, "->") {
		hops := strings.Split(s, "->")
		if preferExit {
			hop = strings.Trim(strings.TrimSpace(hops[len(hops)-1]), "'\"")
		} else {
			hop = strings.Trim(strings.TrimSpace(hops[0]), "'\"")
		}
	} else {
		hop = strings.Trim(s, "'\"")
	}
	if u, err := url.Parse(hop); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	if _, rest, ok := strings.Cut(hop, "://"); ok {
		host, _ := extractHostAndPortFromRest(rest)
		if host != "-" {
			return host
		}
	}
	return ""
}

// enrichNodesCountry resolves missing country/flag fields using cached results first,
// and batches any uncached IPs into a single zero-retention pass over local geoip.dat.
func enrichNodesCountry(nodes []NodeItem) {
	now := time.Now()
	type pendingNode struct {
		idx        int
		candidates []string
	}
	var pending []pendingNode
	hostSet := make(map[string]struct{})

	for i := range nodes {
		if nodes[i].Country != "" && nodes[i].Country != "未知" && nodes[i].Country != "未知/示例" {
			continue
		}
		var candidates []string
		if nodes[i].IsChain && nodes[i].URL != "" {
			if exitHost := extractHostFromNodeRaw(nodes[i].URL, true); exitHost != "" {
				candidates = append(candidates, exitHost)
			}
		}
		if nodes[i].Address != "" && nodes[i].Address != "-" {
			candidates = append(candidates, nodes[i].Address)
		}
		if len(candidates) == 0 {
			continue
		}

		// Fast path: check in-memory cache
		resolved := false
		var uncached []string
		geoCacheMu.RLock()
		for _, h := range candidates {
			h = strings.Trim(strings.TrimSpace(h), "[]")
			if entry, ok := geoCache[h]; ok && now.Before(entry.expiresAt) {
				if entry.cc != "" {
					if name, flag, ok2 := countryInfoFromISO(entry.cc); ok2 {
						nodes[i].Country = name
						nodes[i].Flag = flag
						resolved = true
						break
					}
				}
			} else {
				uncached = append(uncached, h)
			}
		}
		geoCacheMu.RUnlock()

		if !resolved && len(uncached) > 0 {
			pending = append(pending, pendingNode{idx: i, candidates: uncached})
			for _, h := range uncached {
				hostSet[h] = struct{}{}
			}
		}
	}

	if len(pending) == 0 {
		return
	}

	// Resolve unique uncached hostnames to IPs concurrently
	hostToIPs := make(map[string][]net.IP, len(hostSet))
	var resolveMu sync.Mutex
	var wg sync.WaitGroup
	for host := range hostSet {
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			var ips []net.IP
			if ip := net.ParseIP(h); ip != nil {
				ips = []net.IP{ip}
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
				found, err := net.DefaultResolver.LookupIP(ctx, "ip", h)
				cancel()
				if err == nil {
					ips = found
				}
			}
			resolveMu.Lock()
			hostToIPs[h] = ips
			resolveMu.Unlock()
		}(host)
	}
	wg.Wait()

	var allIPs []net.IP
	for _, ips := range hostToIPs {
		allIPs = append(allIPs, ips...)
	}
	ipToCC := lookupIPsInLocalGeoIPDat(allIPs)

	// Populate cache and apply to pending nodes
	geoCacheMu.Lock()
	for host, ips := range hostToIPs {
		cc := ""
		for _, ip := range ips {
			if found := ipToCC[ip.String()]; found != "" {
				cc = found
				break
			}
		}
		ttl := 10 * time.Minute
		if net.ParseIP(host) != nil {
			ttl = 24 * time.Hour
		} else if cc == "" {
			ttl = 2 * time.Minute
		}
		geoCache[host] = geoCacheEntry{cc: cc, expiresAt: now.Add(ttl)}
	}
	for _, p := range pending {
		for _, h := range p.candidates {
			if entry, ok := geoCache[h]; ok && entry.cc != "" {
				if name, flag, ok2 := countryInfoFromISO(entry.cc); ok2 {
					nodes[p.idx].Country = name
					nodes[p.idx].Flag = flag
					break
				}
			}
		}
	}
	geoCacheMu.Unlock()
}
