package main

import (
	"encoding/binary"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

type geositeCacheEntry struct {
	matched   bool
	expiresAt time.Time
}

var (
	geositeCacheMu sync.RWMutex
	geositeCache   = make(map[string]geositeCacheEntry)
	geositeModTime time.Time
)

var geositeSearchPaths = []string{
	"/usr/local/share/dae/geosite.dat",
	"/etc/dae/geosite.dat",
	"/usr/share/dae/geosite.dat",
}

// matchGeositeInBytes performs a zero-retention streaming pass over V2Ray geosite.dat bytes
// for a single (site, domain) query. Returns (datHadSite, matched).
func matchGeositeInBytes(data []byte, siteSpec, domain string) (bool, bool) {
	siteCode, wantAttr, hasAttr := strings.Cut(strings.ToLower(strings.TrimSpace(siteSpec)), "@")
	wantCode := strings.ToUpper(strings.TrimSpace(siteCode))
	wantAttr = strings.ToLower(strings.TrimSpace(wantAttr))
	d := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if wantCode == "" || d == "" || len(data) == 0 {
		return false, false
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
				return false, false
			}
			pos += m
			payload := data[pos : pos+int(l)]
			pos += int(l)
			if fieldNum == 1 {
				if isSite, hit := scanGeoSiteEntry(payload, wantCode, wantAttr, hasAttr, d); isSite {
					return true, hit
				}
			}
		case 0:
			_, m := binary.Uvarint(data[pos:])
			if m <= 0 {
				return false, false
			}
			pos += m
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			return false, false
		}
	}
	return false, false
}

func scanGeoSiteEntry(buf []byte, wantCode, wantAttr string, hasAttr bool, domain string) (isSite bool, matched bool) {
	// Pass 1: check country_code (field 1) first to skip non-matching lists immediately
	var code string
	pos := 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return false, false
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 2:
			l, m := binary.Uvarint(buf[pos:])
			if m <= 0 || pos+m+int(l) > len(buf) {
				return false, false
			}
			pos += m
			if fieldNum == 1 {
				code = strings.ToUpper(strings.TrimSpace(string(buf[pos : pos+int(l)])))
			}
			pos += int(l)
		case 0:
			_, m := binary.Uvarint(buf[pos:])
			if m <= 0 {
				return false, false
			}
			pos += m
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			return false, false
		}
	}
	if code != wantCode {
		return false, false
	}

	// Pass 2: scan Domain entries (field 2)
	pos = 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return true, false
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 2:
			l, m := binary.Uvarint(buf[pos:])
			if m <= 0 || pos+m+int(l) > len(buf) {
				return true, false
			}
			pos += m
			sub := buf[pos : pos+int(l)]
			pos += int(l)
			if fieldNum == 2 {
				if matchGeoSiteDomainMsg(sub, wantAttr, hasAttr, domain) {
					return true, true
				}
			}
		case 0:
			_, m := binary.Uvarint(buf[pos:])
			if m <= 0 {
				return true, false
			}
			pos += m
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			return true, false
		}
	}
	return true, false
}

func matchGeoSiteDomainMsg(buf []byte, wantAttr string, hasAttr bool, domain string) bool {
	var domType uint64
	var value string
	attrMatched := !hasAttr

	pos := 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return false
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		switch wireType {
		case 0:
			v, m := binary.Uvarint(buf[pos:])
			if m <= 0 {
				return false
			}
			pos += m
			if fieldNum == 1 {
				domType = v
			}
		case 2:
			l, m := binary.Uvarint(buf[pos:])
			if m <= 0 || pos+m+int(l) > len(buf) {
				return false
			}
			pos += m
			sub := buf[pos : pos+int(l)]
			pos += int(l)
			if fieldNum == 2 {
				value = strings.ToLower(strings.TrimSpace(string(sub)))
			} else if fieldNum == 3 && hasAttr && !attrMatched {
				if parseGeoSiteAttrKey(sub) == wantAttr {
					attrMatched = true
				}
			}
		case 1:
			pos += 8
		case 5:
			pos += 4
		default:
			return false
		}
	}

	if value == "" || !attrMatched {
		return false
	}
	switch domType {
	case 0: // Plain (substring)
		return strings.Contains(domain, value)
	case 1: // Regex
		ok, err := regexp.MatchString(value, domain)
		return err == nil && ok
	case 2: // Domain (suffix)
		return domain == value || strings.HasSuffix(domain, "."+value)
	case 3: // Full
		return domain == value
	default:
		return false
	}
}

func parseGeoSiteAttrKey(buf []byte) string {
	pos := 0
	for pos < len(buf) {
		tag, n := binary.Uvarint(buf[pos:])
		if n <= 0 {
			return ""
		}
		pos += n
		fieldNum := tag >> 3
		wireType := tag & 0x7
		if wireType == 2 {
			l, m := binary.Uvarint(buf[pos:])
			if m <= 0 || pos+m+int(l) > len(buf) {
				return ""
			}
			pos += m
			if fieldNum == 1 {
				return strings.ToLower(strings.TrimSpace(string(buf[pos : pos+int(l)])))
			}
			pos += int(l)
		} else if wireType == 0 {
			_, m := binary.Uvarint(buf[pos:])
			if m <= 0 {
				return ""
			}
			pos += m
		} else {
			return ""
		}
	}
	return ""
}

// matchGeositeLocal queries local geosite.dat with caching; returns (available, matched).
func matchGeositeLocal(site, domain string) (bool, bool) {
	var datPath string
	var modTime time.Time
	for _, p := range geositeSearchPaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Size() > 0 {
			datPath = p
			modTime = fi.ModTime()
			break
		}
	}
	if datPath == "" {
		return false, false
	}

	cacheKey := strings.ToLower(strings.TrimSpace(site)) + "|" + strings.ToLower(strings.TrimSpace(domain))
	now := time.Now()

	geositeCacheMu.RLock()
	if modTime.Equal(geositeModTime) {
		if entry, ok := geositeCache[cacheKey]; ok && now.Before(entry.expiresAt) {
			geositeCacheMu.RUnlock()
			return true, entry.matched
		}
	}
	geositeCacheMu.RUnlock()

	data, err := os.ReadFile(datPath)
	if err != nil || len(data) == 0 {
		return false, false
	}
	found, matched := matchGeositeInBytes(data, site, domain)
	if !found {
		return false, false
	}

	geositeCacheMu.Lock()
	if !modTime.Equal(geositeModTime) {
		geositeCache = make(map[string]geositeCacheEntry)
		geositeModTime = modTime
	}
	if len(geositeCache) > 2048 {
		geositeCache = make(map[string]geositeCacheEntry)
	}
	geositeCache[cacheKey] = geositeCacheEntry{matched: matched, expiresAt: now.Add(10 * time.Minute)}
	geositeCacheMu.Unlock()
	return true, matched
}
