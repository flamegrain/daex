package main

import "testing"

func TestEvalCondition(t *testing.T) {
	tests := []struct {
		name    string
		cond    string
		domain  string
		ip      string
		port    string
		proto   string
		process string
		want    bool
	}{
		{
			name:   "compound AND udp 443 does not match tcp 443",
			cond:   "l4proto(udp) && dport(443)",
			domain: "www.google.com",
			port:   "443",
			proto:  "tcp",
			want:   false,
		},
		{
			name:   "compound AND udp 443 matches udp 443",
			cond:   "l4proto(udp) && dport(443)",
			domain: "www.google.com",
			port:   "443",
			proto:  "udp",
			want:   true,
		},
		{
			name:   "compound OR matches second branch",
			cond:   "dport(80) || dport(443)",
			port:   "443",
			proto:  "tcp",
			want:   true,
		},
		{
			name:   "negation inverts geosite cn",
			cond:   "!domain(geosite:cn)",
			domain: "www.google.com",
			port:   "443",
			proto:  "tcp",
			want:   true,
		},
		{
			name:   "negation false on cn domain",
			cond:   "!domain(geosite:cn)",
			domain: "www.aliyun.com",
			port:   "443",
			proto:  "tcp",
			want:   false,
		},
		{
			name:   "domain multi-arg full keyword suffix",
			cond:   "domain(full:api.example.com, keyword:openai, suffix:github.com)",
			domain: "api.openai.com",
			port:   "443",
			proto:  "tcp",
			want:   true,
		},
		{
			name:   "domain full does not match subdomain",
			cond:   "domain(full:example.com)",
			domain: "sub.example.com",
			port:   "443",
			proto:  "tcp",
			want:   false,
		},
		{
			name:  "dip CIDR matches multicast",
			cond:  "dip(224.0.0.0/3, 'ff00::/8')",
			ip:    "224.0.0.251",
			port:  "5353",
			proto: "udp",
			want:  true,
		},
		{
			name:  "dip geoip private matches RFC1918",
			cond:  "dip(geoip:private)",
			ip:    "192.168.3.10",
			port:  "9091",
			proto: "tcp",
			want:  true,
		},
		{
			name:  "dport exact avoids substring false positive",
			cond:  "dport(443)",
			port:  "44",
			proto: "tcp",
			want:  false,
		},
		{
			name:  "dport range matches inside bounds",
			cond:  "dport(80-443)",
			port:  "123",
			proto: "udp",
			want:  true,
		},
		{
			name:    "pname matches process name",
			cond:    "pname(NetworkManager, systemd-resolved)",
			process: "NetworkManager",
			port:    "443",
			proto:   "tcp",
			want:    true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := evalCondition(tc.cond, tc.domain, tc.ip, tc.port, tc.proto, tc.process)
			if got != tc.want {
				t.Fatalf("evalCondition(%q) = %v (%s), want %v", tc.cond, got, reason, tc.want)
			}
		})
	}
}

func TestMatchRoutingTargetSkipsDisabled(t *testing.T) {
	cfg := `
routing {
    # [disabled] domain(geosite:google) -> block
    l4proto(udp) && dport(443) -> block
    domain(geosite:cn) -> direct
    domain(geosite:openai) -> ai_proxy
    fallback: main_proxy
}
`
	model := parseDaeConfigToModel(cfg)

	if tgt, _ := matchRoutingTarget(&model, "www.aliyun.com", "", "443", "tcp", ""); tgt != "direct" {
		t.Fatalf("aliyun tcp/443 = %q, want direct", tgt)
	}
	if tgt, _ := matchRoutingTarget(&model, "www.google.com", "", "443", "tcp", ""); tgt != "main_proxy" {
		t.Fatalf("google tcp/443 = %q, want main_proxy (disabled block rule must be skipped)", tgt)
	}
	if tgt, _ := matchRoutingTarget(&model, "www.google.com", "", "443", "udp", ""); tgt != "block" {
		t.Fatalf("google udp/443 = %q, want block", tgt)
	}
	if tgt, _ := matchRoutingTarget(&model, "api.openai.com", "", "443", "tcp", ""); tgt != "ai_proxy" {
		t.Fatalf("openai tcp/443 = %q, want ai_proxy", tgt)
	}
}
