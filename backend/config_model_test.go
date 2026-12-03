package main

import (
	"strings"
	"testing"
)

func TestParseAndSerializeMultiLineAndDisabledRules(t *testing.T) {
	raw := `
global {
    log_level: info
    lan_interface: eth0
}

routing {
    # [disabled] domain(geosite:category-ads-all) -> block
    domain(
        geosite:openai,
        suffix:claude.ai
    ) -> ai_proxy
    l4proto(udp) && dport(443) -> block
    domain(geosite:cn) -> direct
    fallback: main_proxy
}
`
	model := parseDaeConfigToModel(raw)
	if len(model.RoutingRules) != 5 {
		t.Fatalf("expected 5 parsed routing rules, got %d: %+v", len(model.RoutingRules), model.RoutingRules)
	}
	if !model.RoutingRules[0].Disabled || model.RoutingRules[0].Target != "block" {
		t.Fatalf("expected first rule to be disabled block rule, got %+v", model.RoutingRules[0])
	}
	if !strings.Contains(model.RoutingRules[1].Condition, "geosite:openai") || !strings.Contains(model.RoutingRules[1].Condition, "suffix:claude.ai") {
		t.Fatalf("expected multi-line rule normalized, got %q", model.RoutingRules[1].Condition)
	}
	if model.RoutingRules[4].Condition != "fallback" || model.RoutingRules[4].Target != "main_proxy" {
		t.Fatalf("expected fallback main_proxy, got %+v", model.RoutingRules[4])
	}

	out := serializeModelToDae(model)
	if !strings.Contains(out, "# [disabled] domain(geosite:category-ads-all) -> block") {
		t.Fatalf("serialized output missing disabled marker:\n%s", out)
	}
	if !strings.Contains(out, "fallback: main_proxy") {
		t.Fatalf("serialized output missing fallback:\n%s", out)
	}
}
