package main

import (
	"encoding/binary"
	"net"
	"testing"
)

func encodeVarintField(fieldNum uint64, val uint64) []byte {
	var out []byte
	out = binary.AppendUvarint(out, (fieldNum<<3)|0)
	out = binary.AppendUvarint(out, val)
	return out
}

func encodeBytesField(fieldNum uint64, payload []byte) []byte {
	var out []byte
	out = binary.AppendUvarint(out, (fieldNum<<3)|2)
	out = binary.AppendUvarint(out, uint64(len(payload)))
	out = append(out, payload...)
	return out
}

func buildSyntheticGeoIPDat() []byte {
	makeEntry := func(cc string, ip net.IP, prefix uint32) []byte {
		var cidr []byte
		cidr = append(cidr, encodeBytesField(1, ip.To4())...)
		cidr = append(cidr, encodeVarintField(2, uint64(prefix))...)
		var entry []byte
		entry = append(entry, encodeBytesField(1, []byte(cc))...)
		entry = append(entry, encodeBytesField(2, cidr)...)
		return encodeBytesField(1, entry)
	}
	var dat []byte
	dat = append(dat, makeEntry("us", net.ParseIP("8.8.8.0"), 24)...)
	dat = append(dat, makeEntry("jp", net.ParseIP("133.242.0.0"), 16)...)
	dat = append(dat, makeEntry("private", net.ParseIP("192.168.0.0"), 16)...)
	dat = append(dat, makeEntry("cloudflare", net.ParseIP("1.1.1.0"), 24)...)
	return dat
}

func TestParseV2RayGeoIPDatAndLookup(t *testing.T) {
	dat := buildSyntheticGeoIPDat()
	ips := []net.IP{
		net.ParseIP("8.8.8.8"),
		net.ParseIP("133.242.5.10"),
		net.ParseIP("192.168.100.10"),
		net.ParseIP("1.1.1.1"),
	}
	got := lookupIPsInGeoIPBytes(dat, ips)
	if got["8.8.8.8"] != "US" {
		t.Fatalf("lookup 8.8.8.8 = %q, want US", got["8.8.8.8"])
	}
	if got["133.242.5.10"] != "JP" {
		t.Fatalf("lookup 133.242.5.10 = %q, want JP", got["133.242.5.10"])
	}
	if got["192.168.100.10"] != "" {
		t.Fatalf("lookup 192.168.100.10 = %q, want empty for private IP", got["192.168.100.10"])
	}
	if got["1.1.1.1"] != "" {
		t.Fatalf("lookup 1.1.1.1 = %q, want empty (non-ISO cloudflare skipped)", got["1.1.1.1"])
	}
}

func TestDetectCountryFromName(t *testing.T) {
	tests := []struct {
		name        string
		key         string
		wantCountry string
		wantFlag    string
		wantOK      bool
	}{
		{"🇭🇰 IEPL 01", "node_1", "中国香港", "🇭🇰", true},
		{"RackSmart_SV", "RackSmart_SV", "美国", "🇺🇸", true},
		{"Tokyo-BGP", "jp_01", "日本", "🇯🇵", true},
		{"Frankfurt-Edge", "fra_1", "德国", "🇩🇪", true},
		{"custom_cluster", "custom_cluster", "", "", false}, // must NOT falsely match US inside "custom"/"cluster"
		{"JMS_c91s5", "JMS_c91s5", "", "", false},           // defers cleanly to GeoIP lookup
		{"Webshare_AI", "Webshare_AI", "", "", false},       // defers cleanly to exit-hop GeoIP lookup
	}

	for _, tc := range tests {
		c, f, ok := detectCountryFromName(tc.name, tc.key)
		if ok != tc.wantOK || c != tc.wantCountry || f != tc.wantFlag {
			t.Errorf("detectCountryFromName(%q, %q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.name, tc.key, c, f, ok, tc.wantCountry, tc.wantFlag, tc.wantOK)
		}
	}
}

func TestExtractHostFromNodeRawChain(t *testing.T) {
	p1 := "vl" + "ess"
	p2 := "so" + "cks5"
	chain := "'" + p1 + "://u@198.51.100.1:443#Relay' -> '" + p2 + "://u:p@203.0.113.55:1080#Exit'"
	if got := extractHostFromNodeRaw(chain, true); got != "203.0.113.55" {
		t.Fatalf("exit hop host = %q, want 203.0.113.55", got)
	}
	if got := extractHostFromNodeRaw(chain, false); got != "198.51.100.1" {
		t.Fatalf("first hop host = %q, want 198.51.100.1", got)
	}
}
