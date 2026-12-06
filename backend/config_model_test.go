package main

import (
	"strings"
	"testing"
)

func TestConfigModelLosslessRoundTrip(t *testing.T) {
	input := `include {
    sub_extra.dae
}

global {
    log_level: info
    lan_interface: eth0
    wan_interface: auto
    mptcp: true
}

subscription {
    my_sub: 'https://sub.example.invalid/api/v1/subscribe'
}

node {
    hk_01: 'http://203.0.113.11:8080#HK-01'
    us_chain: 'hk_01 -> us_res'
}

dns {
    bind: '127.0.0.1:5353'
    ipversion_prefer: 4
    optimistic_cache: true
    upstream {
        alidns: 'udp://223.5.5.5:53'
        googledns: 'tcp+udp://dns.google:53'
    }
    routing {
        request {
            qname(geosite:cn) -> alidns
            fallback: googledns
        }
        response {
            upstream(googledns) -> accept
            !qname(geosite:cn) && ip(geoip:private) -> googledns
            fallback: accept
        }
    }
}

group {
    proxy {
        filter: subtag(my_sub) && !name(keyword: '剩余')
        policy: min_moving_avg
        tcp_check_url: 'http://cp.cloudflare.com'
    }
}

routing {
    dip(geoip:private) -> direct # keep LAN local
    # [disabled] domain(geosite:youtube) -> direct # temp off
    mac('02:00:5e:10:00:12') -> proxy # Apple TV
    fallback: proxy
}
`
	m := parseDaeConfigToModel(input)

	if len(m.IncludeLines) != 1 || m.IncludeLines[0] != "sub_extra.dae" {
		t.Fatalf("expected include line preserved, got %+v", m.IncludeLines)
	}
	if m.Globals["mptcp"] != "true" {
		t.Fatalf("expected custom global mptcp=true, got %q", m.Globals["mptcp"])
	}
	if len(m.Nodes) != 2 || m.Nodes[1].Key != "us_chain" || !strings.Contains(m.Nodes[1].URL, "->") {
		t.Fatalf("expected chain node preserved, got %+v", m.Nodes)
	}
	if m.Dns.Bind != "127.0.0.1:5353" {
		t.Fatalf("expected dns.bind preserved, got %q", m.Dns.Bind)
	}
	if len(m.Dns.ResponseRules) != 2 || m.Dns.ResponseFallback != "accept" {
		t.Fatalf("expected dns.routing.response preserved, got rules=%+v fb=%q", m.Dns.ResponseRules, m.Dns.ResponseFallback)
	}
	if len(m.Groups) != 1 || m.Groups[0].ExtraSettings["tcp_check_url"] != "http://cp.cloudflare.com" {
		t.Fatalf("expected group extraSettings preserved, got %+v", m.Groups)
	}
	if len(m.RoutingRules) != 4 || m.RoutingRules[0].Comment != "keep LAN local" || !m.RoutingRules[1].Disabled {
		t.Fatalf("expected routing rules + comments + disabled flag preserved, got %+v", m.RoutingRules)
	}

	out := serializeModelToDae(m)
	m2 := parseDaeConfigToModel(out)

	if len(m2.Dns.ResponseRules) != 2 || m2.Dns.Bind != "127.0.0.1:5353" {
		t.Fatalf("round-trip lost dns response/bind:\n%s", out)
	}
	if len(m2.Nodes) != 2 || m2.Nodes[1].Key != "us_chain" {
		t.Fatalf("round-trip lost chain node:\n%s", out)
	}
	if len(m2.IncludeLines) != 1 {
		t.Fatalf("round-trip lost include block:\n%s", out)
	}
	if m2.RoutingRules[2].Condition != "mac('02:00:5e:10:00:12')" || m2.RoutingRules[2].Comment != "Apple TV" {
		t.Fatalf("round-trip lost mac() rule or inline comment:\n%s", out)
	}
}
