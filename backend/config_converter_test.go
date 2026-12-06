package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConvertClashYAMLToDae(t *testing.T) {
	tmp := t.TempDir()
	activeCfg := filepath.Join(tmp, "config.dae")
	_ = os.WriteFile(activeCfg, []byte("global {\n  lan_interface: br0\n  wan_interface: eth1\n}\n"), 0600)

	clashYAML := `mixed-port: 7890
mode: rule
proxy-providers:
  my_airport:
    type: http
    url: 'https://sub.example.invalid/clash'
proxies:
  - name: "🇭🇰 香港 01"
    type: vless
    server: 203.0.113.10
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
    servername: example.com
    network: ws
    ws-opts:
      path: /ws
      headers:
        Host: ws.example.com
  - {name: "🇯🇵 日本 Flow", type: trojan, server: 203.0.113.11, port: 443, password: secret, sni: jp.example.com}
  - {name: "🇺🇸 美国 SS", type: ss, server: 203.0.113.12, port: 8388, cipher: aes-256-gcm, password: pass}
proxy-groups:
  - name: "🚀 节点选择"
    type: select
    proxies:
      - "🇭🇰 香港 01"
      - "🇯🇵 日本 Flow"
  - name: "🤖 OpenAI"
    type: url-test
    proxies:
      - "🇺🇸 美国 SS"
rules:
  - DOMAIN-SUFFIX,openai.com,🤖 OpenAI
  - DOMAIN,example.org,🚀 节点选择
  - GEOSITE,cn,DIRECT
  - GEOIP,CN,DIRECT
  - IP-CIDR,198.51.100.0/24,REJECT
  - MATCH,🚀 节点选择
`

	res, err := ConvertProxyConfig(context.Background(), clashYAML, "my-clash.yaml", "auto", activeCfg, "")
	if err != nil {
		t.Fatalf("ConvertProxyConfig clash failed: %v", err)
	}
	if res.DetectedFormat != "clash" || !res.Converted {
		t.Fatalf("expected clash converted=true, got fmt=%s conv=%v", res.DetectedFormat, res.Converted)
	}
	if res.Stats.Nodes != 3 || res.Stats.Subscriptions != 1 || res.Stats.Groups != 2 {
		t.Fatalf("unexpected stats: %+v", res.Stats)
	}
	// Verify gateway NIC inheritance
	if !strings.Contains(res.Content, "lan_interface: br0") || !strings.Contains(res.Content, "wan_interface: eth1") {
		t.Fatalf("expected inherited br0/eth1 interfaces in:\n%s", res.Content)
	}
	// Verify parsed back cleanly by our dae config parser
	m := parseDaeConfigToModel(res.Content)
	if len(m.Nodes) != 3 || len(m.Subscriptions) != 1 || len(m.Groups) != 2 {
		t.Fatalf("round-trip parsed model mismatch: nodes=%d subs=%d groups=%d", len(m.Nodes), len(m.Subscriptions), len(m.Groups))
	}
	// Verify CJK/emoji group names mapped cleanly to ai_proxy & proxy in routing
	foundAI := false
	foundFallbackProxy := false
	for _, r := range m.RoutingRules {
		if r.Condition == "domain(suffix: openai.com)" && r.Target == "ai_proxy" {
			foundAI = true
		}
		if r.Condition == "fallback" && r.Target == "proxy" {
			foundFallbackProxy = true
		}
	}
	if !foundAI || !foundFallbackProxy {
		t.Fatalf("expected openai->ai_proxy & fallback->proxy, got rules: %+v", m.RoutingRules)
	}
	// If real dae binary is installed on host, validate converted output with real `dae validate`
	if _, statErr := os.Stat("/usr/local/bin/dae"); statErr == nil {
		// Use loopback/auto interface so validation succeeds regardless of container NIC names
		valCfg := strings.ReplaceAll(res.Content, "lan_interface: br0", "lan_interface: lo")
		valCfg = strings.ReplaceAll(valCfg, "wan_interface: eth1", "wan_interface: auto")
		if ok, msg := validateDaeConfig(context.Background(), "/usr/local/bin/dae", valCfg); !ok {
			t.Fatalf("real `dae validate` rejected converted Clash config:\nmsg: %s\nconfig:\n%s", msg, valCfg)
		}
	}
}

func TestConvertSingBoxJSONToDae(t *testing.T) {
	singbox := `{
  "outbounds": [
    { "type": "direct", "tag": "direct" },
    { "type": "block", "tag": "block" },
    { "type": "selector", "tag": "proxy", "outbounds": ["hk-reality", "jp-hy2"] },
    {
      "type": "vless",
      "tag": "hk-reality",
      "server": "203.0.113.20",
      "server_port": 443,
      "uuid": "11111111-2222-3333-4444-555555555555",
      "flow": "xtls-rprx-vision",
      "tls": {
        "enabled": true,
        "server_name": "www.microsoft.com",
        "utls": { "fingerprint": "chrome" },
        "reality": { "enabled": true, "public_key": "PUBKEY123", "short_id": "abcd" }
      }
    },
    {
      "type": "hysteria2",
      "tag": "jp-hy2",
      "server": "203.0.113.21",
      "server_port": 8443,
      "password": "hy2-password",
      "tls": { "enabled": true, "server_name": "hy2.example.com", "insecure": false }
    }
  ],
  "route": {
    "rules": [
      { "geosite": ["cn"], "outbound": "direct" },
      { "geoip": ["cn"], "outbound": "direct" },
      { "domain_suffix": ["github.com"], "outbound": "proxy" }
    ],
    "final": "proxy"
  }
}`
	res, err := ConvertProxyConfig(context.Background(), singbox, "singbox.json", "auto", "", "")
	if err != nil {
		t.Fatalf("singbox convert failed: %v", err)
	}
	if res.DetectedFormat != "singbox" || res.Stats.Nodes != 2 || res.Stats.Groups != 1 {
		t.Fatalf("unexpected singbox result: fmt=%s stats=%+v", res.DetectedFormat, res.Stats)
	}
	if !strings.Contains(res.Content, "security=reality") || !strings.Contains(res.Content, "pbk=PUBKEY123") {
		t.Fatalf("expected reality params in generated vless URI:\n%s", res.Content)
	}
}

func TestConvertV2RayAndSurgeAndQXAndURIList(t *testing.T) {
	// 1. V2Ray/Xray JSON
	v2ray := `{
  "outbounds": [
    {
      "tag": "xray_node",
      "protocol": "trojan",
      "settings": { "servers": [{ "address": "203.0.113.30", "port": 443, "password": "pwd" }] },
      "streamSettings": { "network": "tcp", "security": "tls", "tlsSettings": { "serverName": "tr.example.com" } }
    },
    { "tag": "direct", "protocol": "freedom" }
  ],
  "routing": {
    "rules": [
      { "domain": ["geosite:cn"], "outboundTag": "direct" },
      { "ip": ["geoip:cn"], "outboundTag": "direct" }
    ]
  }
}`
	r1, err := ConvertProxyConfig(context.Background(), v2ray, "v2ray.json", "auto", "", "")
	if err != nil || r1.DetectedFormat != "v2ray" || r1.Stats.Nodes != 1 {
		t.Fatalf("v2ray convert failed: err=%v fmt=%s stats=%+v", err, r1.DetectedFormat, r1.Stats)
	}

	// 2. Surge INI
	surge := `[General]
loglevel = notify

[Proxy]
HK-1 = ss, 203.0.113.40, 8388, encrypt-method=aes-256-gcm, password=pass
JP-1 = trojan, 203.0.113.41, 443, password=pwd, sni=jp.example.com

[Proxy Group]
Proxy = select, HK-1, JP-1

[Rule]
DOMAIN-SUFFIX,google.com,Proxy
GEOIP,CN,DIRECT
FINAL,Proxy
`
	r2, err := ConvertProxyConfig(context.Background(), surge, "surge.conf", "auto", "", "")
	if err != nil || r2.DetectedFormat != "surge" || r2.Stats.Nodes != 2 || r2.Stats.Groups != 1 {
		t.Fatalf("surge convert failed: err=%v fmt=%s stats=%+v", err, r2.DetectedFormat, r2.Stats)
	}

	// 3. Quantumult X
	qx := `[server_remote]
https://sub.example.invalid/qx, tag=MyQX

[server_local]
trojan=203.0.113.50:443, password=pwd, over-tls=true, tls-host=qx.example.com, tag=QX-TR

[filter_local]
HOST-SUFFIX,claude.ai,proxy
GEOIP,CN,direct
FINAL,proxy
`
	r3, err := ConvertProxyConfig(context.Background(), qx, "qx.conf", "auto", "", "")
	if err != nil || r3.DetectedFormat != "quantumultx" || r3.Stats.Nodes != 1 || r3.Stats.Subscriptions != 1 {
		t.Fatalf("qx convert failed: err=%v fmt=%s stats=%+v", err, r3.DetectedFormat, r3.Stats)
	}

	// 4. Plain URI list
	uriList := "http://203.0.113.60:8080#TestHTTP1\nhttp://203.0.113.61:8080#TestHTTP2\n"
	r4, err := ConvertProxyConfig(context.Background(), uriList, "nodes.txt", "auto", "", "")
	if err != nil || r4.DetectedFormat != "uri_list" || r4.Stats.Nodes != 2 {
		t.Fatalf("uri_list convert failed: err=%v fmt=%s stats=%+v", err, r4.DetectedFormat, r4.Stats)
	}

	// 5. Native dae config pass-through
	native := "global {\n  lan_interface: eth0\n}\nrouting {\n  fallback: direct\n}\n"
	r5, err := ConvertProxyConfig(context.Background(), native, "native.dae", "auto", "", "")
	if err != nil || r5.DetectedFormat != "dae" || r5.Converted {
		t.Fatalf("native dae pass-through failed: err=%v fmt=%s conv=%v", err, r5.DetectedFormat, r5.Converted)
	}
}
