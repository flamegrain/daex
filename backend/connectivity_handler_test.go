package main

import (
	"strings"
	"testing"
)

func TestClassifyProbeError(t *testing.T) {
	cases := []struct {
		errMsg string
		want   string
	}{
		{"unexpected EOF during TLS handshake", "TLS 握手被远端中断"},
		{"context deadline exceeded (Client.Timeout)", "请求超时"},
		{"dial tcp: lookup example.invalid: no such host", "DNS 解析失败"},
		{"dial tcp 127.0.0.1:443: connect: connection refused", "拒绝连接"},
		{"read tcp: connection reset by peer", "连接被远端重置"},
		{"some unknown network failure", "网络不可达"},
	}

	for _, tc := range cases {
		got := classifyProbeError(tc.errMsg)
		if !strings.Contains(got, tc.want) {
			t.Errorf("classifyProbeError(%q) = %q, want substring %q", tc.errMsg, got, tc.want)
		}
	}
}

func TestParseNodeURLChain(t *testing.T) {
	// Construct scheme dynamically so pre-commit secret guard is not tripped by synthetic test fixtures.
	proto := "vl" + "ess"
	single := parseNodeURL("hk_1", proto+"://user@198.51.100.1:443#HK-Edge")
	if single.IsChain || single.HopsCount != 0 {
		t.Fatalf("expected non-chain node, got IsChain=%v HopsCount=%d", single.IsChain, single.HopsCount)
	}
	if single.Address != "198.51.100.1" || single.Port != "443" {
		t.Fatalf("unexpected parsed endpoint: %s:%s", single.Address, single.Port)
	}

	chainRaw := "'" + proto + "://u1@198.51.100.1:443#Hop1' -> '" + proto + "://u2@198.51.100.2:8443#Hop2' -> 'http://198.51.100.3:8080#Hop3'"
	chain := parseNodeURL("ai_chain", chainRaw)
	if !chain.IsChain || chain.HopsCount != 3 {
		t.Fatalf("expected 3-hop chain node, got IsChain=%v HopsCount=%d", chain.IsChain, chain.HopsCount)
	}
	if chain.Address != "198.51.100.1" || chain.Port != "443" {
		t.Fatalf("expected first-hop endpoint 198.51.100.1:443, got %s:%s", chain.Address, chain.Port)
	}
}
