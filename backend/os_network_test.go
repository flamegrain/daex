package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseDefaultRouteLine(t *testing.T) {
	sample := "default via 192.168.3.1 dev ens18 proto dhcp src 192.168.3.10 metric 100\n"
	iface, gw := parseDefaultRouteLine(sample)
	if iface != "ens18" || gw != "192.168.3.1" {
		t.Fatalf("got iface=%q gw=%q, want ens18 / 192.168.3.1", iface, gw)
	}
	if i, g := parseDefaultRouteLine(""); i != "" || g != "" {
		t.Fatalf("expected empty for blank output, got %q %q", i, g)
	}
}

func TestBuildWifiQRPayload(t *testing.T) {
	got := buildWifiQRPayload(`Hotel;Guest:1`, `p@ss\word,9`, "psk2", false)
	want := `WIFI:T:WPA;S:Hotel\;Guest\:1;P:p@ss\\word\,9;;`
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	openQR := buildWifiQRPayload("FreeCafe", "", "none", true)
	if openQR != "WIFI:T:nopass;S:FreeCafe;H:true;;" {
		t.Fatalf("unexpected open QR: %q", openQR)
	}
}

func TestParseNmcliWifiScan(t *testing.T) {
	raw := `*:Marriott_Guest:AA\:BB\:CC\:DD\:EE\:01:84:WPA2:5180 MHz:36
 :Marriott_Guest:AA\:BB\:CC\:DD\:EE\:02:55:WPA2:5180 MHz:36
 :Starbucks_Free:11\:22\:33\:44\:55\:66:68:--:2437 MHz:6
 :Office_5G:22\:33\:44\:55\:66\:77:91:WPA2 WPA3:5745 MHz:149
`
	nets := parseNmcliWifiScan(raw)
	if len(nets) != 3 {
		t.Fatalf("expected 3 deduplicated SSIDs, got %d: %+v", len(nets), nets)
	}
	if !nets[0].Connected || nets[0].SSID != "Marriott_Guest" || nets[0].Band != "5G" || nets[0].Signal != 84 {
		t.Fatalf("expected connected Marriott_Guest first, got %+v", nets[0])
	}
	if nets[1].SSID != "Office_5G" || nets[1].Security != "WPA2/WPA3" {
		t.Fatalf("expected Office_5G second with WPA2/WPA3, got %+v", nets[1])
	}
	if nets[2].SSID != "Starbucks_Free" || nets[2].Security != "Open" || nets[2].Band != "2.4G" {
		t.Fatalf("expected Starbucks_Free third Open 2.4G, got %+v", nets[2])
	}
}

func TestParseIwinfoScanOutput(t *testing.T) {
	raw := `Cell 01 - Address: AA:11:22:33:44:55
          ESSID: "Hilton_Honors"
          Mode: Master  Channel: 44
          Signal: -58 dBm  Quality: 52/70
          Encryption: WPA2 PSK (CCMP)

Cell 02 - Address: BB:11:22:33:44:66
          ESSID: "Lobby_Open"
          Mode: Master  Channel: 6
          Signal: -72 dBm  Quality: 38/70
          Encryption: none
`
	nets := parseIwinfoScanOutput(raw)
	if len(nets) != 2 {
		t.Fatalf("expected 2 networks, got %d", len(nets))
	}
	if nets[0].SSID != "Hilton_Honors" || nets[0].Band != "5G" || nets[0].Signal != 84 || nets[0].Security != "WPA2" {
		t.Fatalf("unexpected first network: %+v", nets[0])
	}
	if nets[1].SSID != "Lobby_Open" || nets[1].Band != "2.4G" || nets[1].Security != "Open" {
		t.Fatalf("unexpected second network: %+v", nets[1])
	}
}

func TestIsPrivateIPv4(t *testing.T) {
	if !isPrivateIPv4("192.168.8.1") || !isPrivateIPv4("10.0.0.1") || !isPrivateIPv4("172.16.5.1") {
		t.Fatalf("expected valid RFC1918 private IPs to pass")
	}
	if isPrivateIPv4("8.8.8.8") || isPrivateIPv4("not-an-ip") || isPrivateIPv4("172.32.0.1") {
		t.Fatalf("expected public/invalid IPs to be rejected")
	}
}

func TestCaptivePortalBypassRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	cfgPath := filepath.Join(tmpDir, "config.dae")
	orig := "global {\n  lan_interface: eth0\n}\nrouting {\n  dip(geoip:cn) -> direct\n  fallback: proxy\n}\n"
	if err := os.WriteFile(cfgPath, []byte(orig), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	opts := Options{DaeConfig: cfgPath, DaeService: "nonexistent-test-dae"}

	st, err := startCaptivePortalBypass(context.Background(), opts, 120)
	if err != nil {
		t.Fatalf("startCaptivePortalBypass failed: %v", err)
	}
	if !st.Active || st.DurationSec != 120 {
		t.Fatalf("unexpected bypass state: %+v", st)
	}

	duringBytes, _ := os.ReadFile(cfgPath)
	if string(duringBytes) == orig {
		t.Fatalf("expected config to temporarily switch to direct bypass")
	}

	if err := stopCaptivePortalBypass(context.Background(), opts, "test_done"); err != nil {
		t.Fatalf("stopCaptivePortalBypass failed: %v", err)
	}
	if after := getCaptiveBypassSnapshot(); after.Active {
		t.Fatalf("expected captive bypass inactive after stop")
	}

	restoredBytes, _ := os.ReadFile(cfgPath)
	if string(restoredBytes) != orig {
		t.Fatalf("expected exact original config to be restored.\ngot:\n%s\nwant:\n%s", string(restoredBytes), orig)
	}
}
