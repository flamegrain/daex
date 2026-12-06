package main

import (
	"testing"
)

func TestRoutingModeTransitionsRoundTrip(t *testing.T) {
	baseCfg := `global {
    lan_interface: eth0
    wan_interface: auto
}

node {
    hk1: 'http://203.0.113.11:8080#HK1'
}

dns {
    upstream {
        alidns: 'udp://223.5.5.5:53'
    }
    routing {
        request {
            fallback: alidns
        }
    }
}

group {
    proxy {
        policy: min_moving_avg
    }
}

routing {
    dip(geoip:private) -> direct
    domain(geosite:cn) -> direct
    fallback: proxy
}
`
	m := parseDaeConfigToModel(baseCfg)
	origRules := append([]ConfigRouteRule(nil), m.RoutingRules...)

	mode, grp := detectRoutingModeFromModel(m)
	if mode != "rule" || grp != "proxy" {
		t.Fatalf("expected rule/proxy, got %s/%s", mode, grp)
	}

	// Switch to global
	gm, err := applyRoutingModeToModel(m, "global", "proxy", nil)
	if err != nil {
		t.Fatalf("global failed: %v", err)
	}
	gm2 := parseDaeConfigToModel(serializeModelToDae(gm))
	mode, grp = detectRoutingModeFromModel(gm2)
	if mode != "global" || grp != "proxy" {
		t.Fatalf("expected global/proxy after round-trip, got %s/%s", mode, grp)
	}

	// Switch to direct
	dm, err := applyRoutingModeToModel(gm2, "direct", "", nil)
	if err != nil {
		t.Fatalf("direct failed: %v", err)
	}
	dm2 := parseDaeConfigToModel(serializeModelToDae(dm))
	mode, _ = detectRoutingModeFromModel(dm2)
	if mode != "direct" {
		t.Fatalf("expected direct after round-trip, got %s", mode)
	}

	// Restore original rule mode
	rm, err := applyRoutingModeToModel(dm2, "rule", "", origRules)
	if err != nil {
		t.Fatalf("restore rule failed: %v", err)
	}
	rm2 := parseDaeConfigToModel(serializeModelToDae(rm))
	mode, _ = detectRoutingModeFromModel(rm2)
	if mode != "rule" || len(rm2.RoutingRules) != 3 {
		t.Fatalf("expected restored 3 rules in rule mode, got mode=%s rules=%d", mode, len(rm2.RoutingRules))
	}
}
