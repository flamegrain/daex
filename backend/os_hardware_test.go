package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClassifyLEDColorAndTrigger(t *testing.T) {
	if got := classifyLEDColor("green:status"); got != "green" {
		t.Fatalf("got %q, want green", got)
	}
	if got := classifyLEDColor("amber:wan"); got != "amber" {
		t.Fatalf("got %q, want amber", got)
	}
	if got := classifyLEDColor("red:system"); got != "red" {
		t.Fatalf("got %q, want red", got)
	}
	if got := parseSysfsActiveTrigger("none kbd-scrolllock [timer] default-on"); got != "timer" {
		t.Fatalf("parseSysfsActiveTrigger = %q, want timer", got)
	}
}

func TestDiscoverAndApplySysfsLEDs(t *testing.T) {
	tmp := t.TempDir()
	// Create simulated router LEDs + a desktop keyboard LED that must be filtered out
	for name, br := range map[string]string{
		"green:status":     "0",
		"amber:wan":        "0",
		"red:alert":        "0",
		"input3::capslock": "0",
	} {
		dir := filepath.Join(tmp, name)
		_ = os.MkdirAll(dir, 0755)
		_ = os.WriteFile(filepath.Join(dir, "brightness"), []byte(br), 0644)
		_ = os.WriteFile(filepath.Join(dir, "max_brightness"), []byte("255"), 0644)
		_ = os.WriteFile(filepath.Join(dir, "trigger"), []byte("[none] timer"), 0644)
	}

	leds := discoverSysfsLEDs(tmp)
	if len(leds) != 3 {
		t.Fatalf("expected 3 router LEDs (keyboard capslock skipped), got %d: %+v", len(leds), leds)
	}

	cfg := HardwareConfig{SwitchAction: "ai_guard", LEDEnabled: true}

	// green_ok -> green LED solid 255, red/amber 0
	applyLEDStatus(tmp, cfg, "green_ok")
	if b, _ := os.ReadFile(filepath.Join(tmp, "green:status", "brightness")); string(b) != "255" {
		t.Fatalf("expected green:status brightness 255, got %q", string(b))
	}

	// red_alert -> red LED timer fast blink (160ms), green LED off (0)
	applyLEDStatus(tmp, cfg, "red_alert")
	if b, _ := os.ReadFile(filepath.Join(tmp, "red:alert", "trigger")); string(b) != "timer" {
		t.Fatalf("expected red:alert trigger=timer, got %q", string(b))
	}
	if b, _ := os.ReadFile(filepath.Join(tmp, "red:alert", "delay_on")); string(b) != "160" {
		t.Fatalf("expected red:alert delay_on=160, got %q", string(b))
	}
	if b, _ := os.ReadFile(filepath.Join(tmp, "green:status", "brightness")); string(b) != "0" {
		t.Fatalf("expected green:status turned off during red_alert, got %q", string(b))
	}

	// Non-existent LED base dir silently no-ops
	applyLEDStatus(filepath.Join(tmp, "does-not-exist"), cfg, "yellow_warn")
}
