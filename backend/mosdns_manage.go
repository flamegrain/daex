package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MosDNSConfig holds all configurable options for the daeX MosDNS v5 manager.
type MosDNSConfig struct {
	// Basic Options
	Enabled            bool     `json:"enabled"`
	ConfigMode         string   `json:"configMode"`         // "preset" | "custom"
	ListenAddr         string   `json:"listenAddr"`         // e.g. "0.0.0.0" or "127.0.0.1"
	ListenPort         int      `json:"listenPort"`         // e.g. 5335 or 53
	LogLevel           string   `json:"logLevel"`           // "debug" | "info" | "warn" | "error"
	LogFile            string   `json:"logFile"`            // e.g. "/var/log/mosdns.log"
	LogMaxSizeMB       int      `json:"logMaxSizeMb"`       // e.g. 1
	DaeIntegrationMode string   `json:"daeIntegrationMode"` // "dae_upstream" | "dae_frontend" | "standalone"
	DNSForward         bool     `json:"dnsForward"`         // Sync forwarding to dae / dnsmasq
	DNSRedirect        bool     `json:"dnsRedirect"`        // Redirect local DNS traffic to MosDNS
	LocalPreferIPv4    bool     `json:"localPreferIpv4"`
	RemotePreferIPv4   bool     `json:"remotePreferIpv4"`
	CustomLocalDNS     bool     `json:"customLocalDns"`
	AppleOptimization  bool     `json:"appleOptimization"`
	LocalDNS           []string `json:"localDns"`
	RemoteDNS          []string `json:"remoteDns"`
	BootstrapDNS       string   `json:"bootstrapDns"`

	// Advanced Options
	Concurrent     int      `json:"concurrent"`     // 1-4
	CacheSize      int      `json:"cacheSize"`      // e.g. 8192
	LazyCacheTTL   int      `json:"lazyCacheTtl"`   // seconds, e.g. 86400
	DumpCache      bool     `json:"dumpCache"`      // persist cache to disk
	DumpInterval   int      `json:"dumpInterval"`   // seconds, e.g. 3600
	MinimalTTL     int      `json:"minimalTtl"`     // seconds, 0 = disabled
	MaximumTTL     int      `json:"maximumTtl"`     // seconds, 0 = disabled
	RejectQType65  bool     `json:"rejectQtype65"`  // block HTTPS/SVCB
	RejectAAAA     bool     `json:"rejectAaaa"`     // globally reject AAAA
	BlockDoHCanary bool     `json:"blockDohCanary"` // block browser DoH canary domains
	EnableAdblock  bool     `json:"enableAdblock"`  // use geosite_category-ads-all.txt
	EnableECS      bool     `json:"enableEcs"`
	ECSIP          string   `json:"ecsIp"`
	StreamMediaDNS []string `json:"streamMediaDns"`
	FallbackDNS    []string `json:"fallbackDns"`

	// Cloudflare Options
	CloudflareEnabled bool     `json:"cloudflareEnabled"`
	CloudflareIPs     []string `json:"cloudflareIps"`
	CloudflareCIDRs   string   `json:"cloudflareCidrs"`

	// API Options
	APIEnabled     bool   `json:"apiEnabled"`
	APIAddress     string `json:"apiAddress"` // default "127.0.0.1:8338" (avoids daeX :9091)
	EnableQueryLog bool   `json:"enableQueryLog"`

	// Custom Mode raw YAML
	CustomYAML string `json:"customYaml,omitempty"`

	UpdatedAt string `json:"updatedAt,omitempty"`
}

// MosDNSPaths holds resolved host paths for MosDNS binary, config, rules, geodata, and service.
type MosDNSPaths struct {
	BinPath     string
	ServiceName string
	ConfigPath  string
	ConfigDir   string
	WorkDir     string
	RulesDir    string
	DataDir     string
	StatePath   string
	GeoState    string
}

// MosDNSStatus summarizes live runtime status & dae integration state.
type MosDNSStatus struct {
	Installed           bool   `json:"installed"`
	Version             string `json:"version"`
	BinPath             string `json:"binPath"`
	ConfigPath          string `json:"configPath"`
	WorkDir             string `json:"workDir"`
	ServiceName         string `json:"serviceName"`
	InitSystem          string `json:"initSystem"`
	ActiveState         string `json:"activeState"`
	SubState            string `json:"subState"`
	UnitFileState       string `json:"unitFileState"`
	MainPID             int    `json:"mainPid"`
	Uptime              string `json:"uptime"`
	MemoryFormatted     string `json:"memoryFormatted"`
	ListenAddr          string `json:"listenAddr"`
	ListenPort          int    `json:"listenPort"`
	APIEnabled          bool   `json:"apiEnabled"`
	APIAddress          string `json:"apiAddress"`
	APIReachable        bool   `json:"apiReachable"`
	DaeIntegrationMode  string `json:"daeIntegrationMode"`
	DaeLinked           bool   `json:"daeLinked"`
	DaeLinkDetail       string `json:"daeLinkDetail"`
	DaeActive           bool   `json:"daeActive"`
	ConfigMode          string `json:"configMode"`
	LogFile             string `json:"logFile"`
}

// MosDNSRuleMeta describes one of the 8 custom rule list tabs.
type MosDNSRuleMeta struct {
	Key         string `json:"key"`
	FileName    string `json:"fileName"`
	Path        string `json:"path"`
	Content     string `json:"content"`
	LineCount   int    `json:"lineCount"`
	EntryCount  int    `json:"entryCount"`
	SizeBytes   int64  `json:"sizeBytes"`
	UpdatedAt   string `json:"updatedAt"`
}

type MosDNSIntegrationCheck struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Status    string `json:"status"` // "pass" | "warn" | "fail"
	LatencyMs int64  `json:"latencyMs,omitempty"`
	Detail    string `json:"detail"`
}

type MosDNSIntegrationTestResponse struct {
	OK        bool                     `json:"ok"`
	Mode      string                   `json:"mode"`
	CheckedAt string                   `json:"checkedAt"`
	Checks    []MosDNSIntegrationCheck `json:"checks"`
}

var (
	mosdnsCfgMu sync.Mutex

	mosdnsRuleDefs = []struct {
		Key      string
		FileName string
		Header   string
	}{
		{"whitelist", "whitelist.txt", "# MosDNS Rules - Whitelist (always resolve via local/domestic DNS)\n"},
		{"blocklist", "blocklist.txt", "# MosDNS Rules - Blocklist (return 0.0.0.0)\n"},
		{"greylist", "greylist.txt", "# MosDNS Rules - Greylist (always resolve via remote DNS)\n"},
		{"ddnslist", "ddnslist.txt", "# MosDNS Rules - DDNS Domains (local DNS, bypass cache)\n"},
		{"hosts", "hosts.txt", "# MosDNS Rules - Custom Hosts (format: domain ip)\n"},
		{"redirect", "redirect.txt", "# MosDNS Rules - Domain Redirect (format: src.example.com dst.example.com)\n"},
		{"ptrlist", "ptrlist.txt", "# MosDNS Rules - PTR Blocklist\n"},
		{"streaming", "streaming.txt", "# MosDNS Rules - Streaming Unlock Domains\n"},
	}

	defaultCloudflareCIDRs = strings.Join([]string{
		"173.245.48.0/20",
		"103.21.244.0/22",
		"103.22.200.0/22",
		"103.31.4.0/22",
		"141.101.64.0/18",
		"108.162.192.0/18",
		"190.93.240.0/20",
		"188.114.96.0/20",
		"197.234.240.0/22",
		"198.41.128.0/17",
		"162.158.0.0/15",
		"104.16.0.0/13",
		"104.24.0.0/14",
		"172.64.0.0/13",
		"131.0.72.0/22",
	}, "\n")
)

func resolveMosDNSPaths(o Options) MosDNSPaths {
	cfgDir := filepath.Dir(o.DaeConfig)
	dataRoot := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataRoot, 0700)

	binPath := "/usr/local/bin/mosdns"
	for _, cand := range []string{"/usr/local/bin/mosdns", "/usr/bin/mosdns"} {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			binPath = cand
			break
		}
	}
	if _, err := os.Stat(binPath); err != nil {
		if lp, err2 := exec.LookPath("mosdns"); err2 == nil && lp != "" {
			binPath = lp
		}
	}

	// Detect existing config path from systemd unit or well-known directories.
	configPath := ""
	workDir := "/var/lib/mosdns"
	if unitBytes, err := os.ReadFile("/etc/systemd/system/mosdns.service"); err == nil {
		reCfg := regexp.MustCompile(`(?:-c|--config)[= ]+(\S+)`)
		if m := reCfg.FindStringSubmatch(string(unitBytes)); len(m) == 2 {
			configPath = m[1]
		}
		reDir := regexp.MustCompile(`(?:-d|--dir)[= ]+(\S+)`)
		if m := reDir.FindStringSubmatch(string(unitBytes)); len(m) == 2 {
			workDir = m[1]
		}
	}
	if configPath == "" {
		for _, cand := range []string{
			"/usr/local/etc/mosdns/config.yaml",
			"/etc/mosdns/config.yaml",
		} {
			if _, err := os.Stat(cand); err == nil {
				configPath = cand
				break
			}
		}
	}
	if configPath == "" {
		if detectInitSystem() == InitProcd {
			configPath = "/etc/mosdns/config.yaml"
		} else {
			configPath = "/usr/local/etc/mosdns/config.yaml"
		}
	}

	// In mock/test mode (non-system config), isolate MosDNS files inside a subfolder
	// unless a real system mosdns config already exists and allowSystem is active.
	isMock := strings.Contains(strings.ToLower(filepath.Base(o.DaeConfig)), "mock")
	if isMock {
		mockBase := filepath.Join(cfgDir, "mosdns_mock")
		configPath = filepath.Join(mockBase, "config.yaml")
		workDir = filepath.Join(mockBase, "work")
	}

	mosDir := filepath.Dir(configPath)
	return MosDNSPaths{
		BinPath:     binPath,
		ServiceName: "mosdns",
		ConfigPath:  configPath,
		ConfigDir:   mosDir,
		WorkDir:     workDir,
		RulesDir:    filepath.Join(mosDir, "rules"),
		DataDir:     filepath.Join(mosDir, "data"),
		StatePath:   filepath.Join(dataRoot, "mosdns_config.json"),
		GeoState:    filepath.Join(dataRoot, "mosdns_geodata.json"),
	}
}

func defaultMosDNSConfig() MosDNSConfig {
	return MosDNSConfig{
		Enabled:            true,
		ConfigMode:         "preset",
		ListenAddr:         "0.0.0.0",
		ListenPort:         5335,
		LogLevel:           "error",
		LogFile:            "/var/log/mosdns.log",
		LogMaxSizeMB:       1,
		DaeIntegrationMode: "dae_upstream",
		DNSForward:         true,
		DNSRedirect:        false,
		LocalPreferIPv4:    false,
		RemotePreferIPv4:   true,
		CustomLocalDNS:     true,
		AppleOptimization:  true,
		LocalDNS: []string{
			"https://223.5.5.5/dns-query",
			"https://1.12.12.12/dns-query",
		},
		RemoteDNS: []string{
			"https://1.1.1.1/dns-query",
			"https://8.8.8.8/dns-query",
		},
		BootstrapDNS:      "223.5.5.5",
		Concurrent:        2,
		CacheSize:         8192,
		LazyCacheTTL:      86400,
		DumpCache:         true,
		DumpInterval:      3600,
		MinimalTTL:        0,
		MaximumTTL:        0,
		RejectQType65:     true,
		RejectAAAA:        false,
		BlockDoHCanary:    true,
		EnableAdblock:     true,
		EnableECS:         false,
		ECSIP:             "",
		StreamMediaDNS:    []string{},
		FallbackDNS:       []string{},
		CloudflareEnabled: false,
		CloudflareIPs:     []string{},
		CloudflareCIDRs:   defaultCloudflareCIDRs,
		APIEnabled:        true,
		APIAddress:        "127.0.0.1:8338",
		EnableQueryLog:    true,
	}
}

func normalizeMosDNSConfig(cfg *MosDNSConfig) {
	if cfg.ConfigMode != "preset" && cfg.ConfigMode != "custom" {
		cfg.ConfigMode = "preset"
	}
	if strings.TrimSpace(cfg.ListenAddr) == "" {
		cfg.ListenAddr = "0.0.0.0"
	}
	if cfg.ListenPort <= 0 || cfg.ListenPort > 65535 {
		cfg.ListenPort = 5335
	}
	switch strings.ToLower(strings.TrimSpace(cfg.LogLevel)) {
	case "debug", "info", "warn", "error":
		cfg.LogLevel = strings.ToLower(strings.TrimSpace(cfg.LogLevel))
	default:
		cfg.LogLevel = "error"
	}
	if strings.TrimSpace(cfg.LogFile) == "" {
		cfg.LogFile = "/var/log/mosdns.log"
	}
	if cfg.LogMaxSizeMB < 1 {
		cfg.LogMaxSizeMB = 1
	}
	if cfg.LogMaxSizeMB > 50 {
		cfg.LogMaxSizeMB = 50
	}
	switch cfg.DaeIntegrationMode {
	case "dae_upstream", "dae_frontend", "standalone":
	default:
		cfg.DaeIntegrationMode = "dae_upstream"
	}
	if cfg.Concurrent < 1 {
		cfg.Concurrent = 2
	}
	if cfg.Concurrent > 4 {
		cfg.Concurrent = 4
	}
	if cfg.CacheSize < 0 {
		cfg.CacheSize = 8192
	}
	if cfg.LazyCacheTTL < 0 {
		cfg.LazyCacheTTL = 0
	}
	if cfg.DumpInterval < 60 {
		cfg.DumpInterval = 3600
	}
	if strings.TrimSpace(cfg.BootstrapDNS) == "" {
		cfg.BootstrapDNS = "223.5.5.5"
	}
	if strings.TrimSpace(cfg.APIAddress) == "" {
		cfg.APIAddress = "127.0.0.1:8338"
	}
	if cfg.LocalDNS == nil {
		cfg.LocalDNS = []string{"https://223.5.5.5/dns-query", "https://1.12.12.12/dns-query"}
	}
	if cfg.RemoteDNS == nil {
		cfg.RemoteDNS = []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}
	}
	if cfg.StreamMediaDNS == nil {
		cfg.StreamMediaDNS = []string{}
	}
	if cfg.FallbackDNS == nil {
		cfg.FallbackDNS = []string{}
	}
	if cfg.CloudflareIPs == nil {
		cfg.CloudflareIPs = []string{}
	}
	if strings.TrimSpace(cfg.CloudflareCIDRs) == "" {
		cfg.CloudflareCIDRs = defaultCloudflareCIDRs
	}
}

// inferMosDNSConfigFromExistingYAML seeds initial daeX MosDNS state from an existing config.yaml
// so upgrading/attaching to a host that already runs MosDNS preserves its live port & mode.
func inferMosDNSConfigFromExistingYAML(paths MosDNSPaths, cfg *MosDNSConfig) {
	raw, err := os.ReadFile(paths.ConfigPath)
	if err != nil || len(raw) == 0 {
		return
	}
	text := string(raw)
	cfg.CustomYAML = text

	reListen := regexp.MustCompile(`listen:\s*["']?([^"'\s#]+)["']?`)
	if m := reListen.FindStringSubmatch(text); len(m) == 2 {
		host, portStr, splitErr := net.SplitHostPort(m[1])
		if splitErr == nil {
			if p, pErr := strconv.Atoi(portStr); pErr == nil && p > 0 {
				cfg.ListenPort = p
			}
			if host != "" {
				cfg.ListenAddr = host
			} else {
				cfg.ListenAddr = "0.0.0.0"
			}
		}
	}
	if strings.Contains(text, "forward_dae") || cfg.ListenPort == 53 {
		cfg.DaeIntegrationMode = "dae_frontend"
	}
	reCache := regexp.MustCompile(`(?m)^\s*size:\s*(\d+)`)
	if m := reCache.FindStringSubmatch(text); len(m) == 2 {
		if n, err2 := strconv.Atoi(m[1]); err2 == nil && n > 0 {
			cfg.CacheSize = n
		}
	}
	reLazy := regexp.MustCompile(`(?m)^\s*lazy_cache_ttl:\s*(\d+)`)
	if m := reLazy.FindStringSubmatch(text); len(m) == 2 {
		if n, err2 := strconv.Atoi(m[1]); err2 == nil && n >= 0 {
			cfg.LazyCacheTTL = n
		}
	}
	reAPI := regexp.MustCompile(`(?m)^\s*http:\s*["']?([^"'\s#]+)["']?`)
	if m := reAPI.FindStringSubmatch(text); len(m) == 2 {
		cfg.APIEnabled = true
		cfg.APIAddress = m[1]
	}
	reLogFile := regexp.MustCompile(`(?m)^\s*file:\s*["']?([^"'\s#]+)["']?`)
	if m := reLogFile.FindStringSubmatch(text); len(m) == 2 {
		cfg.LogFile = m[1]
	}
	if strings.Contains(text, "qtype 28") {
		cfg.RejectAAAA = true
	}
}

func loadMosDNSConfig(o Options) MosDNSConfig {
	mosdnsCfgMu.Lock()
	defer mosdnsCfgMu.Unlock()

	paths := resolveMosDNSPaths(o)
	if b, err := os.ReadFile(paths.StatePath); err == nil {
		var cfg MosDNSConfig
		if json.Unmarshal(b, &cfg) == nil {
			normalizeMosDNSConfig(&cfg)
			if cfg.CustomYAML == "" {
				if raw, rErr := os.ReadFile(paths.ConfigPath); rErr == nil {
					cfg.CustomYAML = string(raw)
				}
			}
			return cfg
		}
	}

	cfg := defaultMosDNSConfig()
	inferMosDNSConfigFromExistingYAML(paths, &cfg)
	normalizeMosDNSConfig(&cfg)
	return cfg
}

func saveMosDNSConfigState(o Options, cfg MosDNSConfig) error {
	mosdnsCfgMu.Lock()
	defer mosdnsCfgMu.Unlock()

	paths := resolveMosDNSPaths(o)
	normalizeMosDNSConfig(&cfg)
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(paths.StatePath, b, 0600)
}

func ensureMosDNSRuleFiles(paths MosDNSPaths) {
	_ = os.MkdirAll(paths.RulesDir, 0755)
	_ = os.MkdirAll(paths.DataDir, 0755)
	_ = os.MkdirAll(paths.WorkDir, 0755)
	for _, def := range mosdnsRuleDefs {
		p := filepath.Join(paths.RulesDir, def.FileName)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			_ = os.WriteFile(p, []byte(def.Header), 0644)
		}
	}
}

func fileHasActiveRules(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			return true
		}
	}
	return false
}

func formatMosDNSUpstreamAddr(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		return s
	}
	if _, _, err := net.SplitHostPort(s); err == nil {
		return "udp://" + s
	}
	return "udp://" + s + ":53"
}

func mosdnsYamlQuote(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// generateMosDNSPresetYAML builds a complete, valid MosDNS v5 config.yaml from MosDNSConfig.
func generateMosDNSPresetYAML(cfg MosDNSConfig, paths MosDNSPaths) string {
	normalizeMosDNSConfig(&cfg)
	ensureMosDNSRuleFiles(paths)

	var sb strings.Builder
	sb.WriteString("# ==============================================================================\n")
	sb.WriteString("# Generated by daeX MosDNS Manager (Preset Mode)\n")
	sb.WriteString(fmt.Sprintf("# Mode: %s | Listen: %s:%d | Generated: %s\n",
		cfg.DaeIntegrationMode, cfg.ListenAddr, cfg.ListenPort, time.Now().Format("2006-01-02 15:04:05")))
	sb.WriteString("# ==============================================================================\n\n")

	// Effective log level: query_summary requires info level when real-time stats logging is enabled.
	effLogLevel := cfg.LogLevel
	if cfg.EnableQueryLog && (effLogLevel == "warn" || effLogLevel == "error") {
		effLogLevel = "info"
	}

	sb.WriteString("log:\n")
	sb.WriteString(fmt.Sprintf("  level: %s\n", effLogLevel))
	if strings.TrimSpace(cfg.LogFile) != "" {
		sb.WriteString(fmt.Sprintf("  file: %s\n", mosdnsYamlQuote(cfg.LogFile)))
	}
	sb.WriteString("\n")

	if cfg.APIEnabled && strings.TrimSpace(cfg.APIAddress) != "" {
		sb.WriteString("api:\n")
		sb.WriteString(fmt.Sprintf("  http: %s\n\n", mosdnsYamlQuote(cfg.APIAddress)))
	}

	// Write Cloudflare CIDR file if enabled
	cfCIDRPath := filepath.Join(paths.DataDir, "cloudflare_cidr.txt")
	if cfg.CloudflareEnabled {
		cidrs := strings.TrimSpace(cfg.CloudflareCIDRs)
		if cidrs == "" {
			cidrs = defaultCloudflareCIDRs
		}
		_ = atomicWriteFile(cfCIDRPath, []byte(cidrs+"\n"), 0644)
	}

	hasWhitelist := fileHasActiveRules(filepath.Join(paths.RulesDir, "whitelist.txt"))
	hasBlocklist := fileHasActiveRules(filepath.Join(paths.RulesDir, "blocklist.txt"))
	hasGreylist := fileHasActiveRules(filepath.Join(paths.RulesDir, "greylist.txt"))
	hasDDNS := fileHasActiveRules(filepath.Join(paths.RulesDir, "ddnslist.txt"))
	hasHosts := fileHasActiveRules(filepath.Join(paths.RulesDir, "hosts.txt"))
	hasRedirect := fileHasActiveRules(filepath.Join(paths.RulesDir, "redirect.txt"))
	hasPTR := fileHasActiveRules(filepath.Join(paths.RulesDir, "ptrlist.txt"))
	hasStreaming := fileHasActiveRules(filepath.Join(paths.RulesDir, "streaming.txt"))

	geositeCNPath := filepath.Join(paths.DataDir, "geosite_cn.txt")
	geositeNoCNPath := filepath.Join(paths.DataDir, "geosite_geolocation-!cn.txt")
	geositeApplePath := filepath.Join(paths.DataDir, "geosite_apple_cn.txt")
	geositeAdsPath := filepath.Join(paths.DataDir, "geosite_category-ads-all.txt")
	geoipCNPath := filepath.Join(paths.DataDir, "geoip_cn.txt")

	hasGeositeCN := fileHasActiveRules(geositeCNPath)
	hasGeositeNoCN := fileHasActiveRules(geositeNoCNPath)
	hasGeositeApple := fileHasActiveRules(geositeApplePath)
	hasGeositeAds := cfg.EnableAdblock && fileHasActiveRules(geositeAdsPath)
	hasGeoipCN := fileHasActiveRules(geoipCNPath)
	hasCFOptimize := cfg.CloudflareEnabled && len(cfg.CloudflareIPs) > 0 && fileHasActiveRules(cfCIDRPath)

	sb.WriteString("plugins:\n")

	// 1. Custom rule data providers
	if hasWhitelist {
		sb.WriteString(fmt.Sprintf("  - tag: whitelist\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "whitelist.txt"))))
	}
	if hasBlocklist {
		sb.WriteString(fmt.Sprintf("  - tag: blocklist\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "blocklist.txt"))))
	}
	if hasGreylist {
		sb.WriteString(fmt.Sprintf("  - tag: greylist\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "greylist.txt"))))
	}
	if hasDDNS {
		sb.WriteString(fmt.Sprintf("  - tag: ddnslist\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "ddnslist.txt"))))
	}
	if hasPTR {
		sb.WriteString(fmt.Sprintf("  - tag: ptrlist\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "ptrlist.txt"))))
	}
	if hasStreaming {
		sb.WriteString(fmt.Sprintf("  - tag: streaming_list\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "streaming.txt"))))
	}
	if hasHosts {
		sb.WriteString(fmt.Sprintf("  - tag: custom_hosts\n    type: hosts\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "hosts.txt"))))
	}
	if hasRedirect {
		sb.WriteString(fmt.Sprintf("  - tag: custom_redirect\n    type: redirect\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(filepath.Join(paths.RulesDir, "redirect.txt"))))
	}

	// 2. GeoData providers (loaded only when populated so startup never fails)
	if hasGeositeCN {
		sb.WriteString(fmt.Sprintf("  - tag: geosite_cn\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(geositeCNPath)))
	}
	if hasGeositeNoCN {
		sb.WriteString(fmt.Sprintf("  - tag: geosite_no_cn\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(geositeNoCNPath)))
	}
	if hasGeositeApple && cfg.AppleOptimization {
		sb.WriteString(fmt.Sprintf("  - tag: geosite_apple_cn\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(geositeApplePath)))
	}
	if hasGeositeAds {
		sb.WriteString(fmt.Sprintf("  - tag: geosite_ads\n    type: domain_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(geositeAdsPath)))
	}
	if hasGeoipCN {
		sb.WriteString(fmt.Sprintf("  - tag: geoip_cn\n    type: ip_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(geoipCNPath)))
	}
	if hasCFOptimize {
		sb.WriteString(fmt.Sprintf("  - tag: cloudflare_cidr\n    type: ip_set\n    args:\n      files:\n        - %s\n\n", mosdnsYamlQuote(cfCIDRPath)))
	}

	// 3. Cache plugin
	if cfg.CacheSize > 0 {
		sb.WriteString("  - tag: lazy_cache\n")
		sb.WriteString("    type: cache\n")
		sb.WriteString("    args:\n")
		sb.WriteString(fmt.Sprintf("      size: %d\n", cfg.CacheSize))
		if cfg.LazyCacheTTL > 0 {
			sb.WriteString(fmt.Sprintf("      lazy_cache_ttl: %d\n", cfg.LazyCacheTTL))
		}
		if cfg.DumpCache {
			dumpPath := filepath.Join(paths.WorkDir, "cache.dump")
			sb.WriteString(fmt.Sprintf("      dump_file: %s\n", mosdnsYamlQuote(dumpPath)))
			sb.WriteString(fmt.Sprintf("      dump_interval: %d\n", cfg.DumpInterval))
		}
		sb.WriteString("\n")
	}

	// 4. Forwarder plugins
	localList := cfg.LocalDNS
	if !cfg.CustomLocalDNS || len(localList) == 0 {
		localList = []string{"udp://223.5.5.5:53", "udp://119.29.29.29:53"}
	}
	sb.WriteString("  - tag: forward_local\n")
	sb.WriteString("    type: forward\n")
	sb.WriteString("    args:\n")
	sb.WriteString(fmt.Sprintf("      concurrent: %d\n", cfg.Concurrent))
	sb.WriteString("      upstreams:\n")
	for _, u := range localList {
		addr := formatMosDNSUpstreamAddr(u)
		if addr == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf("        - addr: %s\n", mosdnsYamlQuote(addr)))
		if strings.HasPrefix(addr, "https://") || strings.HasPrefix(addr, "tls://") {
			if cfg.BootstrapDNS != "" && !isIPHostInURL(addr) {
				sb.WriteString(fmt.Sprintf("          bootstrap: %s\n", mosdnsYamlQuote(cfg.BootstrapDNS)))
			}
		}
	}
	sb.WriteString("\n")

	remoteList := cfg.RemoteDNS
	if len(remoteList) == 0 {
		remoteList = []string{"https://1.1.1.1/dns-query", "https://8.8.8.8/dns-query"}
	}
	sb.WriteString("  - tag: forward_remote\n")
	sb.WriteString("    type: forward\n")
	sb.WriteString("    args:\n")
	sb.WriteString(fmt.Sprintf("      concurrent: %d\n", cfg.Concurrent))
	sb.WriteString("      upstreams:\n")
	for _, u := range remoteList {
		addr := formatMosDNSUpstreamAddr(u)
		if addr == "" {
			continue
		}
		sb.WriteString(fmt.Sprintf("        - addr: %s\n", mosdnsYamlQuote(addr)))
		if strings.HasPrefix(addr, "https://") || strings.HasPrefix(addr, "tls://") {
			if cfg.BootstrapDNS != "" && !isIPHostInURL(addr) {
				sb.WriteString(fmt.Sprintf("          bootstrap: %s\n", mosdnsYamlQuote(cfg.BootstrapDNS)))
			}
		}
	}
	sb.WriteString("\n")

	if len(cfg.StreamMediaDNS) > 0 {
		sb.WriteString("  - tag: forward_streaming\n")
		sb.WriteString("    type: forward\n")
		sb.WriteString("    args:\n")
		sb.WriteString(fmt.Sprintf("      concurrent: %d\n", cfg.Concurrent))
		sb.WriteString("      upstreams:\n")
		for _, u := range cfg.StreamMediaDNS {
			addr := formatMosDNSUpstreamAddr(u)
			if addr != "" {
				sb.WriteString(fmt.Sprintf("        - addr: %s\n", mosdnsYamlQuote(addr)))
			}
		}
		sb.WriteString("\n")
	}

	if cfg.DaeIntegrationMode == "dae_frontend" {
		sb.WriteString("  - tag: forward_dae\n")
		sb.WriteString("    type: forward\n")
		sb.WriteString("    args:\n")
		sb.WriteString(fmt.Sprintf("      concurrent: %d\n", cfg.Concurrent))
		sb.WriteString("      upstreams:\n")
		sb.WriteString("        - addr: \"udp://223.5.5.5:53\"\n")
		sb.WriteString("        - addr: \"udp://119.29.29.29:53\"\n\n")
	}

	// 5. Local / Remote execution sequences
	ttlArg := ""
	if cfg.MinimalTTL > 0 || cfg.MaximumTTL > 0 {
		minV := cfg.MinimalTTL
		maxV := cfg.MaximumTTL
		if maxV > 0 && minV > maxV {
			minV = maxV
		}
		ttlArg = fmt.Sprintf("%d-%d", minV, maxV)
	}

	sb.WriteString("  - tag: local_sequence\n")
	sb.WriteString("    type: sequence\n")
	sb.WriteString("    args:\n")
	if cfg.LocalPreferIPv4 {
		sb.WriteString("      - exec: prefer_ipv4\n")
	}
	sb.WriteString("      - exec: $forward_local\n")
	if ttlArg != "" {
		sb.WriteString(fmt.Sprintf("      - exec: ttl %s\n", ttlArg))
	}
	sb.WriteString("\n")

	sb.WriteString("  - tag: remote_sequence\n")
	sb.WriteString("    type: sequence\n")
	sb.WriteString("    args:\n")
	if cfg.EnableECS && strings.TrimSpace(cfg.ECSIP) != "" {
		sb.WriteString(fmt.Sprintf("      - exec: ecs %s\n", strings.TrimSpace(cfg.ECSIP)))
	}
	if cfg.RemotePreferIPv4 {
		sb.WriteString("      - exec: prefer_ipv4\n")
	}
	sb.WriteString("      - exec: $forward_remote\n")
	if hasCFOptimize {
		cleanIPs := make([]string, 0, len(cfg.CloudflareIPs))
		for _, ip := range cfg.CloudflareIPs {
			ip = strings.TrimSpace(ip)
			if ip != "" {
				cleanIPs = append(cleanIPs, ip)
			}
		}
		if len(cleanIPs) > 0 {
			sb.WriteString("      - matches: resp_ip $cloudflare_cidr\n")
			sb.WriteString(fmt.Sprintf("        exec: black_hole %s\n", strings.Join(cleanIPs, " ")))
		}
	}
	if ttlArg != "" {
		sb.WriteString(fmt.Sprintf("      - exec: ttl %s\n", ttlArg))
	}
	sb.WriteString("\n")

	// Single shared blocked telemetry helper (avoids duplicate Prometheus metrics_collector registration)
	sb.WriteString("  - tag: mark_blocked\n")
	sb.WriteString("    type: sequence\n")
	sb.WriteString("    args:\n")
	if cfg.APIEnabled {
		sb.WriteString("      - exec: metrics_collector blocked\n")
	}
	if cfg.EnableQueryLog {
		sb.WriteString("      - exec: query_summary blocked\n")
	}
	if !cfg.APIEnabled && !cfg.EnableQueryLog {
		sb.WriteString("      - exec: return\n")
	}
	sb.WriteString("\n")

	// Helper sequences for blocked queries (metrics + query_summary + black_hole/reject)
	sb.WriteString("  - tag: reject_zero\n")
	sb.WriteString("    type: sequence\n")
	sb.WriteString("    args:\n")
	sb.WriteString("      - exec: $mark_blocked\n")
	sb.WriteString("      - exec: reject 0\n\n")

	sb.WriteString("  - tag: reject_nxdomain\n")
	sb.WriteString("    type: sequence\n")
	sb.WriteString("    args:\n")
	sb.WriteString("      - exec: $mark_blocked\n")
	sb.WriteString("      - exec: reject 3\n\n")

	sb.WriteString("  - tag: block_blackhole\n")
	sb.WriteString("    type: sequence\n")
	sb.WriteString("    args:\n")
	sb.WriteString("      - exec: $mark_blocked\n")
	sb.WriteString("      - exec: black_hole 0.0.0.0\n")
	sb.WriteString("      - exec: accept\n\n")

	// 6. Main sequence
	sb.WriteString("  - tag: main_sequence\n")
	sb.WriteString("    type: sequence\n")
	sb.WriteString("    args:\n")
	if cfg.APIEnabled {
		sb.WriteString("      - exec: metrics_collector all\n")
	}
	if hasHosts {
		sb.WriteString("      - exec: $custom_hosts\n")
		sb.WriteString("      - matches: has_resp\n")
		if cfg.EnableQueryLog {
			sb.WriteString("        exec: query_summary hosts\n")
			sb.WriteString("      - matches: has_resp\n")
		}
		sb.WriteString("        exec: accept\n")
	}
	if hasRedirect {
		sb.WriteString("      - exec: $custom_redirect\n")
	}
	if cfg.RejectQType65 {
		sb.WriteString("      - matches: qtype 65\n")
		sb.WriteString("        exec: goto reject_zero\n")
	}
	if cfg.RejectAAAA {
		sb.WriteString("      - matches: qtype 28\n")
		sb.WriteString("        exec: goto reject_zero\n")
	}
	if cfg.BlockDoHCanary {
		sb.WriteString("      - matches: qname domain:use-application-dns.net domain:_dns.resolver.arpa\n")
		sb.WriteString("        exec: goto reject_nxdomain\n")
	}
	if hasPTR {
		sb.WriteString("      - matches:\n")
		sb.WriteString("          - qtype 12\n")
		sb.WriteString("          - qname $ptrlist\n")
		sb.WriteString("        exec: goto reject_nxdomain\n")
	}
	if hasBlocklist {
		sb.WriteString("      - matches: qname $blocklist\n")
		sb.WriteString("        exec: goto block_blackhole\n")
	}
	if hasGeositeAds {
		sb.WriteString("      - matches: qname $geosite_ads\n")
		sb.WriteString("        exec: goto block_blackhole\n")
	}
	if hasDDNS {
		sb.WriteString("      - matches: qname $ddnslist\n")
		sb.WriteString("        exec: $local_sequence\n")
		sb.WriteString("      - matches: has_resp\n")
		if cfg.EnableQueryLog {
			sb.WriteString("        exec: query_summary local\n")
			sb.WriteString("      - matches: has_resp\n")
		}
		sb.WriteString("        exec: accept\n")
	}
	if cfg.CacheSize > 0 {
		sb.WriteString("      - exec: $lazy_cache\n")
		sb.WriteString("      - matches: has_resp\n")
		if cfg.EnableQueryLog {
			sb.WriteString("        exec: query_summary cached\n")
			sb.WriteString("      - matches: has_resp\n")
		}
		sb.WriteString("        exec: accept\n")
	}
	if hasWhitelist {
		sb.WriteString("      - matches: qname $whitelist\n")
		sb.WriteString("        exec: $local_sequence\n")
		sb.WriteString("      - matches: has_resp\n")
		if cfg.EnableQueryLog {
			sb.WriteString("        exec: query_summary local\n")
			sb.WriteString("      - matches: has_resp\n")
		}
		sb.WriteString("        exec: accept\n")
	}
	if hasGreylist {
		sb.WriteString("      - matches: qname $greylist\n")
		sb.WriteString("        exec: $remote_sequence\n")
		sb.WriteString("      - matches: has_resp\n")
		if cfg.EnableQueryLog {
			sb.WriteString("        exec: query_summary remote\n")
			sb.WriteString("      - matches: has_resp\n")
		}
		sb.WriteString("        exec: accept\n")
	}
	if hasStreaming {
		sb.WriteString("      - matches: qname $streaming_list\n")
		if len(cfg.StreamMediaDNS) > 0 {
			sb.WriteString("        exec: $forward_streaming\n")
		} else {
			sb.WriteString("        exec: $remote_sequence\n")
		}
		sb.WriteString("      - matches: has_resp\n")
		if cfg.EnableQueryLog {
			sb.WriteString("        exec: query_summary remote\n")
			sb.WriteString("      - matches: has_resp\n")
		}
		sb.WriteString("        exec: accept\n")
	}

	if cfg.DaeIntegrationMode == "dae_frontend" {
		// Cache misses pass UDP/53 to dae eBPF transparent DNS hijacker
		sb.WriteString("      - exec: $forward_dae\n")
		if cfg.EnableQueryLog {
			sb.WriteString("      - exec: query_summary dae\n")
		}
		sb.WriteString("      - exec: accept\n\n")
	} else {
		// Full MosDNS split-DNS pipeline (dae_upstream or standalone)
		if hasGeositeApple && cfg.AppleOptimization {
			sb.WriteString("      - matches: qname $geosite_apple_cn\n")
			sb.WriteString("        exec: $local_sequence\n")
			sb.WriteString("      - matches: has_resp\n")
			if cfg.EnableQueryLog {
				sb.WriteString("        exec: query_summary local\n")
				sb.WriteString("      - matches: has_resp\n")
			}
			sb.WriteString("        exec: accept\n")
		}
		if hasGeositeCN {
			sb.WriteString("      - matches: qname $geosite_cn\n")
			sb.WriteString("        exec: $local_sequence\n")
			sb.WriteString("      - matches: has_resp\n")
			if cfg.EnableQueryLog {
				sb.WriteString("        exec: query_summary local\n")
				sb.WriteString("      - matches: has_resp\n")
			}
			sb.WriteString("        exec: accept\n")
		}
		if hasGeositeNoCN {
			sb.WriteString("      - matches: qname $geosite_no_cn\n")
			sb.WriteString("        exec: $remote_sequence\n")
			sb.WriteString("      - matches: has_resp\n")
			if cfg.EnableQueryLog {
				sb.WriteString("        exec: query_summary remote\n")
				sb.WriteString("      - matches: has_resp\n")
			}
			sb.WriteString("        exec: accept\n")
		}
		if hasGeoipCN {
			sb.WriteString("      - exec: $local_sequence\n")
			sb.WriteString("      - matches: resp_ip $geoip_cn\n")
			if cfg.EnableQueryLog {
				sb.WriteString("        exec: query_summary local\n")
				sb.WriteString("      - matches: resp_ip $geoip_cn\n")
			}
			sb.WriteString("        exec: accept\n")
			sb.WriteString("      - exec: drop_resp\n")
		}
		sb.WriteString("      - exec: $remote_sequence\n")
		if cfg.EnableQueryLog {
			sb.WriteString("      - exec: query_summary remote\n")
		}
		sb.WriteString("      - exec: accept\n\n")
	}

	listenSpec := fmt.Sprintf(":%d", cfg.ListenPort)
	if cfg.ListenAddr != "" && cfg.ListenAddr != "0.0.0.0" && cfg.ListenAddr != "::" {
		listenSpec = net.JoinHostPort(cfg.ListenAddr, strconv.Itoa(cfg.ListenPort))
	}

	sb.WriteString("  - tag: udp_server\n")
	sb.WriteString("    type: udp_server\n")
	sb.WriteString("    args:\n")
	sb.WriteString("      entry: main_sequence\n")
	sb.WriteString(fmt.Sprintf("      listen: %s\n\n", mosdnsYamlQuote(listenSpec)))

	sb.WriteString("  - tag: tcp_server\n")
	sb.WriteString("    type: tcp_server\n")
	sb.WriteString("    args:\n")
	sb.WriteString("      entry: main_sequence\n")
	sb.WriteString(fmt.Sprintf("      listen: %s\n", mosdnsYamlQuote(listenSpec)))

	return sb.String()
}

func isIPHostInURL(raw string) bool {
	s := raw
	if idx := strings.Index(s, "://"); idx >= 0 {
		s = s[idx+3:]
	}
	if idx := strings.Index(s, "/"); idx >= 0 {
		s = s[:idx]
	}
	host := s
	if h, _, err := net.SplitHostPort(s); err == nil {
		host = h
	}
	return net.ParseIP(host) != nil
}

// inspectDaeMosDNSLink checks whether config.dae is currently linked with MosDNS.
func inspectDaeMosDNSLink(o Options, cfg MosDNSConfig) (linked bool, detail string) {
	model, _, err := appState.getParsedConfigCached(o.DaeConfig)
	if err != nil {
		return false, "未读取到 dae 配置文件"
	}

	portStr := strconv.Itoa(cfg.ListenPort)
	hasMosDNSUpstream := false
	mosdnsUpstreamAddr := ""
	for _, u := range model.Dns.Upstreams {
		if strings.EqualFold(u.Tag, "mosdns") ||
			strings.Contains(u.Address, "127.0.0.1:"+portStr) ||
			strings.Contains(u.Address, "localhost:"+portStr) {
			hasMosDNSUpstream = true
			mosdnsUpstreamAddr = u.Address
			break
		}
	}

	hasLoopGuard := false
	for _, r := range model.RoutingRules {
		if r.Disabled {
			continue
		}
		if strings.Contains(r.Condition, "mosdns") && (r.Target == "must_direct" || r.Target == "direct") {
			hasLoopGuard = true
			break
		}
	}

	if hasMosDNSUpstream {
		if hasLoopGuard {
			return true, fmt.Sprintf("dae DNS 上游已指向 MosDNS (%s)，已配置防回环直连规则", mosdnsUpstreamAddr)
		}
		return true, fmt.Sprintf("dae DNS 上游已指向 MosDNS (%s)", mosdnsUpstreamAddr)
	}

	if cfg.DaeIntegrationMode == "dae_frontend" {
		return true, fmt.Sprintf("本地前端模式：MosDNS 监听 :%d，缓存未命中交由 dae 内核透明分流", cfg.ListenPort)
	}

	return false, "未联动（dae 当前使用独立 DNS 上游）"
}

// syncMosDNSWithDae safely synchronizes config.dae with MosDNS integration settings.
func syncMosDNSWithDae(ctx context.Context, o Options, cfg MosDNSConfig) (bool, string, error) {
	if !cfg.DNSForward || cfg.DaeIntegrationMode == "standalone" {
		return false, "", nil
	}

	raw, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		return false, "", fmt.Errorf("读取 dae 配置失败: %w", err)
	}
	model := parseDaeConfigToModel(string(raw))
	changed := false

	targetAddr := fmt.Sprintf("udp://127.0.0.1:%d", cfg.ListenPort)

	if cfg.DaeIntegrationMode == "dae_upstream" && cfg.Enabled {
		// 1. Point dae DNS upstream & fallback to MosDNS
		desiredUpstreams := []DnsUpstreamItem{
			{Tag: "mosdns", Address: targetAddr},
		}
		// Keep a domestic fallback tag in case user edits later, or keep mosdns clean
		if len(model.Dns.Upstreams) != 1 || model.Dns.Upstreams[0].Tag != "mosdns" || model.Dns.Upstreams[0].Address != targetAddr || model.Dns.Fallback != "mosdns" || len(model.Dns.RequestRules) > 0 {
			model.Dns.Upstreams = desiredUpstreams
			model.Dns.RequestRules = []DnsRequestRule{}
			model.Dns.Fallback = "mosdns"
			changed = true
		}

		// 2. Add anti-loop rule for mosdns UDP/53 (so mosdns domestic UDP/53 never loops back into dae DNS,
		//    while mosdns remote DoH/DoT TCP 443/853 continues to traverse dae proxy groups cleanly!)
		loopCond := "pname(mosdns) && l4proto(udp) && dport(53)"
		hasLoopRule := false
		for i := range model.RoutingRules {
			if strings.Contains(model.RoutingRules[i].Condition, "pname(mosdns)") {
				hasLoopRule = true
				if model.RoutingRules[i].Disabled {
					model.RoutingRules[i].Disabled = false
					changed = true
				}
			}
		}
		if !hasLoopRule {
			model.RoutingRules = append([]ConfigRouteRule{
				{
					Condition: loopCond,
					Target:    "must_direct",
					Comment:   "MosDNS UDP/53 anti-loop guard (auto-managed by daeX)",
				},
			}, model.RoutingRules...)
			changed = true
		}

		// 3. Ensure common domestic DoH/DNS IPs go direct so MosDNS local_sequence never loops via proxy
		domesticDNSIPs := "223.5.5.5, 223.6.6.6, 119.29.29.29, 1.12.12.12, 120.53.53.53"
		hasDomesticIPDirect := false
		for _, r := range model.RoutingRules {
			if !r.Disabled && strings.Contains(r.Condition, "223.5.5.5") && (r.Target == "direct" || r.Target == "must_direct") {
				hasDomesticIPDirect = true
				break
			}
		}
		if !hasDomesticIPDirect {
			insertIdx := 1
			if insertIdx > len(model.RoutingRules) {
				insertIdx = len(model.RoutingRules)
			}
			rule := ConfigRouteRule{
				Condition: fmt.Sprintf("dip(%s)", domesticDNSIPs),
				Target:    "direct",
				Comment:   "Domestic DNS direct for MosDNS",
			}
			model.RoutingRules = append(model.RoutingRules[:insertIdx], append([]ConfigRouteRule{rule}, model.RoutingRules[insertIdx:]...)...)
			changed = true
		}
	} else {
		// dae_frontend or MosDNS disabled: remove mosdns upstream if present to prevent outage/loop
		hasMosUpstream := false
		for _, u := range model.Dns.Upstreams {
			if strings.EqualFold(u.Tag, "mosdns") {
				hasMosUpstream = true
				break
			}
		}
		if hasMosUpstream {
			model.Dns.Upstreams = []DnsUpstreamItem{
				{Tag: "alidns", Address: "udp://223.5.5.5:53"},
				{Tag: "googledns", Address: "https://1.1.1.1:443/dns-query"},
			}
			model.Dns.RequestRules = []DnsRequestRule{
				{Condition: "qname(geosite:cn)", Target: "alidns"},
			}
			model.Dns.Fallback = "googledns"
			changed = true
		}
		// Remove auto-managed mosdns anti-loop rule in dae_frontend mode so dae can hijack mosdns UDP/53
		if cfg.DaeIntegrationMode == "dae_frontend" {
			filtered := make([]ConfigRouteRule, 0, len(model.RoutingRules))
			for _, r := range model.RoutingRules {
				if strings.Contains(r.Comment, "auto-managed by daeX") && strings.Contains(r.Condition, "pname(mosdns)") {
					changed = true
					continue
				}
				filtered = append(filtered, r)
			}
			model.RoutingRules = filtered
		}
	}

	if !changed {
		return false, "dae 配置已与当前 MosDNS 联动模式一致", nil
	}

	newContent := serializeModelToDae(model)
	if _, err := os.Stat(o.DaeBin); err == nil {
		valid, msg := validateDaeConfig(ctx, o.DaeBin, newContent)
		if !valid {
			return false, "", fmt.Errorf("联动后的 dae 配置校验失败: %s", msg)
		}
	}

	configWriteMu.Lock()
	_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "pre-mosdns-sync")
	wErr := atomicWriteFile(o.DaeConfig, []byte(newContent), 0600)
	configWriteMu.Unlock()
	if wErr != nil {
		return false, "", fmt.Errorf("写入 dae 配置失败: %w", wErr)
	}

	rCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if rErr := reloadOrRestartDae(rCtx, o.DaeService); rErr != nil {
		return true, "dae 配置已更新，但重载 dae 服务失败: " + rErr.Error(), nil
	}
	appState.invalidateStatusCache()
	return true, "dae 配置已同步联动并重载生效", nil
}

// ensureMosDNSServiceUnit creates a systemd unit or OpenWrt procd script for MosDNS if missing.
func ensureMosDNSServiceUnit(paths MosDNSPaths) error {
	_ = os.MkdirAll(paths.ConfigDir, 0755)
	_ = os.MkdirAll(paths.WorkDir, 0755)

	switch detectInitSystem() {
	case InitSystemd:
		unitPath := "/etc/systemd/system/mosdns.service"
		if _, err := os.Stat(unitPath); err == nil {
			return nil
		}
		unit := fmt.Sprintf(`[Unit]
Description=MosDNS v5 Plug-in DNS Forwarder & Splitter (managed by daeX)
After=network-online.target dae.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s start -c %s -d %s
Restart=on-failure
RestartSec=3
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
`, paths.BinPath, paths.ConfigPath, paths.WorkDir)
		if err := atomicWriteFile(unitPath, []byte(unit), 0644); err != nil {
			return err
		}
		_ = exec.Command("systemctl", "daemon-reload").Run()
		return nil

	case InitProcd:
		initPath := "/etc/init.d/mosdns"
		if _, err := os.Stat(initPath); err == nil {
			return nil
		}
		script := fmt.Sprintf(`#!/bin/sh /etc/rc.common
START=95
STOP=15
USE_PROCD=1

start_service() {
	mkdir -p %s %s
	procd_open_instance mosdns
	procd_set_param command %s start -c %s -d %s
	procd_set_param respawn 3600 5 5
	procd_set_param stdout 1
	procd_set_param stderr 1
	procd_set_param limits nofile="65536 65536"
	procd_close_instance
}

reload_service() {
	stop
	start
}
`, paths.ConfigDir, paths.WorkDir, paths.BinPath, paths.ConfigPath, paths.WorkDir)
		return atomicWriteFile(initPath, []byte(script), 0755)
	}
	return nil
}

func getMosDNSVersion(ctx context.Context, binPath string) string {
	if _, err := os.Stat(binPath); err != nil {
		return ""
	}
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, binPath, "version").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

func checkMosDNSAPIReachable(ctx context.Context, apiAddr string) bool {
	if strings.TrimSpace(apiAddr) == "" {
		return false
	}
	u := apiAddr
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		if strings.HasPrefix(u, ":") {
			u = "http://127.0.0.1" + u
		} else {
			u = "http://" + u
		}
	}
	c, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(c, http.MethodGet, strings.TrimRight(u, "/")+"/metrics", nil)
	if err != nil {
		return false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func getMosDNSStatus(ctx context.Context, o Options) MosDNSStatus {
	paths := resolveMosDNSPaths(o)
	cfg := loadMosDNSConfig(o)

	_, binErr := os.Stat(paths.BinPath)
	installed := binErr == nil
	ver := ""
	if installed {
		ver = getMosDNSVersion(ctx, paths.BinPath)
	}

	props := osServiceProps(ctx, paths.ServiceName)
	activeState := props["ActiveState"]
	if activeState == "" {
		activeState = "inactive"
	}
	subState := props["SubState"]
	if subState == "" {
		subState = "dead"
	}
	unitState := props["UnitFileState"]
	if unitState == "" {
		unitState = "disabled"
	}
	pid, _ := strconv.Atoi(props["MainPID"])
	mem, _ := strconv.ParseUint(props["MemoryCurrent"], 10, 64)
	uptimeStr, _ := parseUptime(props["ActiveEnterTimestamp"])

	apiReach := false
	if activeState == "active" && cfg.APIEnabled {
		apiReach = checkMosDNSAPIReachable(ctx, cfg.APIAddress)
	}

	linked, linkDetail := inspectDaeMosDNSLink(o, cfg)
	daeActive := osServiceIsActive(ctx, o.DaeService)

	return MosDNSStatus{
		Installed:          installed,
		Version:            ver,
		BinPath:            paths.BinPath,
		ConfigPath:         paths.ConfigPath,
		WorkDir:            paths.WorkDir,
		ServiceName:        paths.ServiceName,
		InitSystem:         string(detectInitSystem()),
		ActiveState:        activeState,
		SubState:           subState,
		UnitFileState:      unitState,
		MainPID:            pid,
		Uptime:             uptimeStr,
		MemoryFormatted:    formatBytesSize(mem),
		ListenAddr:         cfg.ListenAddr,
		ListenPort:         cfg.ListenPort,
		APIEnabled:         cfg.APIEnabled,
		APIAddress:         cfg.APIAddress,
		APIReachable:       apiReach,
		DaeIntegrationMode: cfg.DaeIntegrationMode,
		DaeLinked:          linked,
		DaeLinkDetail:      linkDetail,
		DaeActive:          daeActive,
		ConfigMode:         cfg.ConfigMode,
		LogFile:            cfg.LogFile,
	}
}

// applyMosDNSConfig writes config.yaml, validates/restarts MosDNS with automatic rollback on failure,
// and optionally syncs dae integration.
func applyMosDNSConfig(ctx context.Context, o Options, cfg MosDNSConfig, saveOnly bool) (map[string]any, error) {
	paths := resolveMosDNSPaths(o)
	normalizeMosDNSConfig(&cfg)
	ensureMosDNSRuleFiles(paths)

	var yamlText string
	if cfg.ConfigMode == "custom" {
		if strings.TrimSpace(cfg.CustomYAML) == "" {
			return nil, fmt.Errorf("自定义配置内容不能为空")
		}
		yamlText = cfg.CustomYAML
	} else {
		yamlText = generateMosDNSPresetYAML(cfg, paths)
	}

	if err := saveMosDNSConfigState(o, cfg); err != nil {
		return nil, fmt.Errorf("保存 MosDNS 配置状态失败: %w", err)
	}

	// Backup existing config.yaml before replacing
	var prevYAML []byte
	hadPrev := false
	if b, err := os.ReadFile(paths.ConfigPath); err == nil {
		prevYAML = b
		hadPrev = true
		_ = atomicWriteFile(paths.ConfigPath+".bak", b, 0644)
	}

	_ = os.MkdirAll(paths.ConfigDir, 0755)
	if err := atomicWriteFile(paths.ConfigPath, []byte(yamlText), 0644); err != nil {
		return nil, fmt.Errorf("写入 %s 失败: %w", paths.ConfigPath, err)
	}

	if saveOnly {
		return map[string]any{
			"ok":            true,
			"applied":       false,
			"message":       "MosDNS 配置已保存（尚未重启服务）",
			"generatedYaml": yamlText,
		}, nil
	}

	// Ensure log directory exists
	if cfg.LogFile != "" {
		_ = os.MkdirAll(filepath.Dir(cfg.LogFile), 0755)
	}

	if _, err := os.Stat(paths.BinPath); err != nil {
		return map[string]any{
			"ok":            true,
			"applied":       false,
			"warning":       "未检测到 mosdns 二进制文件，配置已写入，请先安装 MosDNS 服务",
			"message":       "配置已写入磁盘，等待安装 MosDNS 服务后生效",
			"generatedYaml": yamlText,
		}, nil
	}

	_ = ensureMosDNSServiceUnit(paths)

	if !cfg.Enabled {
		_, _ = osServiceAction(ctx, paths.ServiceName, "stop")
		_, _ = osServiceAction(ctx, paths.ServiceName, "disable")
		_, daeMsg, _ := syncMosDNSWithDae(ctx, o, cfg)
		return map[string]any{
			"ok":         true,
			"applied":    true,
			"message":    "MosDNS 已停用并停止服务",
			"daeMessage": daeMsg,
		}, nil
	}

	_, _ = osServiceAction(ctx, paths.ServiceName, "enable")
	out, restartErr := osServiceAction(ctx, paths.ServiceName, "restart")

	// Wait briefly and verify MosDNS stays active (catches fatal YAML / plugin errors)
	healthy := false
	if restartErr == nil {
		for i := 0; i < 6; i++ {
			time.Sleep(350 * time.Millisecond)
			if osServiceIsActive(ctx, paths.ServiceName) {
				healthy = true
				if i >= 2 {
					break
				}
			} else {
				healthy = false
			}
		}
	}

	if !healthy {
		// Rollback to previous working config.yaml automatically!
		errTail := readRecentMosDNSFailureLog(ctx, cfg.LogFile, paths.ServiceName)
		if hadPrev {
			_ = atomicWriteFile(paths.ConfigPath, prevYAML, 0644)
			_, _ = osServiceAction(ctx, paths.ServiceName, "restart")
			log.Printf("[MosDNS] startup verification failed, auto-rolled back %s", paths.ConfigPath)
		}
		detail := strings.TrimSpace(out)
		if errTail != "" {
			detail = errTail
		}
		if detail == "" && restartErr != nil {
			detail = restartErr.Error()
		}
		return nil, fmt.Errorf("MosDNS 启动校验失败，已自动回滚至上一可用配置: %s", detail)
	}

	// Sync with dae service AFTER MosDNS is confirmed healthy and listening!
	daeSynced, daeMsg, daeErr := syncMosDNSWithDae(ctx, o, cfg)
	if daeErr != nil {
		return map[string]any{
			"ok":            true,
			"applied":       true,
			"warning":       daeErr.Error(),
			"message":       "MosDNS 已启动生效，但联动 dae 失败: " + daeErr.Error(),
			"daeSynced":     false,
			"generatedYaml": yamlText,
		}, nil
	}

	msg := "MosDNS 配置已应用并运行正常"
	if daeSynced && daeMsg != "" {
		msg += "；" + daeMsg
	}
	return map[string]any{
		"ok":            true,
		"applied":       true,
		"message":       msg,
		"daeSynced":     daeSynced,
		"daeMessage":    daeMsg,
		"generatedYaml": yamlText,
	}, nil
}

func readRecentMosDNSFailureLog(ctx context.Context, logFile, svcName string) string {
	if detectInitSystem() == InitSystemd {
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(c, "journalctl", "-u", svcName, "-n", "8", "--no-pager", "-o", "cat").Output(); err == nil {
			s := strings.TrimSpace(string(out))
			if s != "" {
				return s
			}
		}
	}
	if logFile != "" {
		if b, err := os.ReadFile(logFile); err == nil {
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			if len(lines) > 6 {
				lines = lines[len(lines)-6:]
			}
			return strings.Join(lines, " | ")
		}
	}
	return ""
}

// installMosDNSOnline downloads and installs the latest official MosDNS v5 binary & service unit.
func installMosDNSOnline(ctx context.Context, o Options, githubProxy string) (map[string]any, error) {
	paths := resolveMosDNSPaths(o)
	var archSuffix string
	switch runtime.GOARCH {
	case "amd64":
		archSuffix = "amd64"
	case "arm64":
		archSuffix = "arm64"
	case "arm":
		archSuffix = "arm-7"
	default:
		return nil, fmt.Errorf("暂不支持的架构: %s", runtime.GOARCH)
	}

	zipName := fmt.Sprintf("mosdns-linux-%s.zip", archSuffix)
	baseURL := "https://github.com/IrineSistiana/mosdns/releases/latest/download/" + zipName
	urls := make([]string, 0, 3)
	proxy := strings.TrimRight(strings.TrimSpace(githubProxy), "/")
	if proxy != "" {
		urls = append(urls, proxy+"/"+baseURL)
	}
	urls = append(urls, baseURL, "https://ghfast.top/"+baseURL)

	var zipData []byte
	var lastErr error
	for _, u := range urls {
		d, err := downloadFileToMemory(ctx, u)
		if err == nil && len(d) > 1024*1024 {
			zipData = d
			lastErr = nil
			break
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("文件大小异常 (%d bytes)", len(d))
		}
	}
	if len(zipData) == 0 {
		return nil, fmt.Errorf("下载 MosDNS 失败: %v", lastErr)
	}

	tmpDir, err := os.MkdirTemp("", "daex-mosdns-install-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	zipPath := filepath.Join(tmpDir, zipName)
	if err := os.WriteFile(zipPath, zipData, 0600); err != nil {
		return nil, err
	}

	// Extract mosdns binary using Go stdlib archive/zip (no external unzip dependency!)
	binBytes, err := extractBinaryFromZip(zipPath, "mosdns")
	if err != nil {
		return nil, fmt.Errorf("解压 MosDNS 安装包失败: %w", err)
	}

	targetBin := "/usr/local/bin/mosdns"
	_ = os.MkdirAll(filepath.Dir(targetBin), 0755)
	// Stop running service briefly to replace binary cleanly
	wasActive := osServiceIsActive(ctx, paths.ServiceName)
	if wasActive {
		_, _ = osServiceAction(ctx, paths.ServiceName, "stop")
	}
	if err := atomicWriteFile(targetBin, binBytes, 0755); err != nil {
		return nil, fmt.Errorf("安装 %s 失败: %w", targetBin, err)
	}

	paths.BinPath = targetBin
	ensureMosDNSRuleFiles(paths)
	if _, err := os.Stat(paths.ConfigPath); os.IsNotExist(err) {
		cfg := loadMosDNSConfig(o)
		yamlText := generateMosDNSPresetYAML(cfg, paths)
		_ = atomicWriteFile(paths.ConfigPath, []byte(yamlText), 0644)
	}
	if err := ensureMosDNSServiceUnit(paths); err != nil {
		return nil, fmt.Errorf("创建 MosDNS 服务失败: %w", err)
	}
	if wasActive {
		_, _ = osServiceAction(ctx, paths.ServiceName, "restart")
	}
	ver := getMosDNSVersion(ctx, targetBin)
	return map[string]any{
		"ok":      true,
		"version": ver,
		"binPath": targetBin,
		"message": fmt.Sprintf("MosDNS %s 已成功安装至 %s", ver, targetBin),
	}, nil
}

// runMosDNSIntegrationTest executes end-to-end DNS + dae integration checks.
func runMosDNSIntegrationTest(ctx context.Context, o Options) MosDNSIntegrationTestResponse {
	paths := resolveMosDNSPaths(o)
	cfg := loadMosDNSConfig(o)
	checks := make([]MosDNSIntegrationCheck, 0, 6)
	allOK := true

	// 1. MosDNS service & port
	mosActive := osServiceIsActive(ctx, paths.ServiceName)
	if mosActive {
		checks = append(checks, MosDNSIntegrationCheck{
			ID:     "mosdns_service",
			Name:   "MosDNS 服务状态",
			Status: "pass",
			Detail: fmt.Sprintf("运行中 (%s:%d)", cfg.ListenAddr, cfg.ListenPort),
		})
	} else {
		allOK = false
		checks = append(checks, MosDNSIntegrationCheck{
			ID:     "mosdns_service",
			Name:   "MosDNS 服务状态",
			Status: "fail",
			Detail: "MosDNS 服务未运行",
		})
	}

	// 2. dae service & link state
	daeActive := osServiceIsActive(ctx, o.DaeService)
	linked, linkDetail := inspectDaeMosDNSLink(o, cfg)
	if daeActive && linked {
		checks = append(checks, MosDNSIntegrationCheck{
			ID:     "dae_link",
			Name:   "dae 服务与联动状态",
			Status: "pass",
			Detail: linkDetail,
		})
	} else if daeActive {
		checks = append(checks, MosDNSIntegrationCheck{
			ID:     "dae_link",
			Name:   "dae 服务与联动状态",
			Status: "warn",
			Detail: "dae 运行中，但 " + linkDetail,
		})
	} else {
		allOK = false
		checks = append(checks, MosDNSIntegrationCheck{
			ID:     "dae_link",
			Name:   "dae 服务与联动状态",
			Status: "fail",
			Detail: "dae 服务未运行",
		})
	}

	// 3. Domestic domain resolution via MosDNS
	targetServer := fmt.Sprintf("127.0.0.1:%d", cfg.ListenPort)
	t0 := time.Now()
	cnIPs, cnErr := queryDNSServerA(ctx, targetServer, "baidu.com")
	cnMs := time.Since(t0).Milliseconds()
	if cnErr == nil && len(cnIPs) > 0 {
		checks = append(checks, MosDNSIntegrationCheck{
			ID:        "dns_domestic",
			Name:      "国内域名解析 (baidu.com)",
			Status:    "pass",
			LatencyMs: cnMs,
			Detail:    strings.Join(cnIPs, ", "),
		})
	} else {
		allOK = false
		checks = append(checks, MosDNSIntegrationCheck{
			ID:        "dns_domestic",
			Name:      "国内域名解析 (baidu.com)",
			Status:    "fail",
			LatencyMs: cnMs,
			Detail:    fmt.Sprintf("解析失败: %v", cnErr),
		})
	}

	// 4. Cache hit acceleration check (repeat baidu.com query)
	t1 := time.Now()
	_, cacheErr := queryDNSServerA(ctx, targetServer, "baidu.com")
	cacheMs := time.Since(t1).Milliseconds()
	if cacheErr == nil && cacheMs <= 15 {
		checks = append(checks, MosDNSIntegrationCheck{
			ID:        "dns_cache",
			Name:      "乐观缓存命中测试",
			Status:    "pass",
			LatencyMs: cacheMs,
			Detail:    fmt.Sprintf("二次查询耗时 %d ms（缓存生效）", cacheMs),
		})
	} else if cacheErr == nil {
		checks = append(checks, MosDNSIntegrationCheck{
			ID:        "dns_cache",
			Name:      "乐观缓存命中测试",
			Status:    "warn",
			LatencyMs: cacheMs,
			Detail:    fmt.Sprintf("查询成功但耗时 %d ms", cacheMs),
		})
	}

	// 5. Foreign domain resolution via MosDNS (verifies remote DoH / dae tunnel)
	t2 := time.Now()
	intlIPs, intlErr := queryDNSServerA(ctx, targetServer, "github.com")
	intlMs := time.Since(t2).Milliseconds()
	if intlErr == nil && len(intlIPs) > 0 {
		checks = append(checks, MosDNSIntegrationCheck{
			ID:        "dns_foreign",
			Name:      "海外域名解析 (github.com)",
			Status:    "pass",
			LatencyMs: intlMs,
			Detail:    strings.Join(intlIPs, ", "),
		})
	} else {
		allOK = false
		checks = append(checks, MosDNSIntegrationCheck{
			ID:        "dns_foreign",
			Name:      "海外域名解析 (github.com)",
			Status:    "fail",
			LatencyMs: intlMs,
			Detail:    fmt.Sprintf("解析失败: %v", intlErr),
		})
	}

	// 6. API & Prometheus metrics check
	if cfg.APIEnabled {
		if checkMosDNSAPIReachable(ctx, cfg.APIAddress) {
			checks = append(checks, MosDNSIntegrationCheck{
				ID:     "mosdns_api",
				Name:   "HTTP API & 指标采集",
				Status: "pass",
				Detail: fmt.Sprintf("%s/metrics 响应正常", cfg.APIAddress),
			})
		} else {
			checks = append(checks, MosDNSIntegrationCheck{
				ID:     "mosdns_api",
				Name:   "HTTP API & 指标采集",
				Status: "warn",
				Detail: fmt.Sprintf("无法连接 %s/metrics", cfg.APIAddress),
			})
		}
	}

	return MosDNSIntegrationTestResponse{
		OK:        allOK,
		Mode:      cfg.DaeIntegrationMode,
		CheckedAt: time.Now().Format("2006-01-02 15:04:05"),
		Checks:    checks,
	}
}

func queryDNSServerA(ctx context.Context, serverAddr, domain string) ([]string, error) {
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	r := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			d := net.Dialer{Timeout: 3 * time.Second}
			return d.DialContext(ctx, "udp", serverAddr)
		},
	}
	ips, err := r.LookupIP(c, "ip4", domain)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(ips))
	for _, ip := range ips {
		out = append(out, ip.String())
		if len(out) >= 3 {
			break
		}
	}
	return out, nil
}
