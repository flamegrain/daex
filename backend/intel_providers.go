package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// IntelProvidersConfig stores optional BYOK commercial IP threat intelligence API credentials.
type IntelProvidersConfig struct {
	AbuseIPDBEnabled bool   `json:"abuseipdbEnabled"`
	AbuseIPDBKey     string `json:"abuseipdbKey,omitempty"`
	IPInfoEnabled    bool   `json:"ipinfoEnabled"`
	IPInfoToken      string `json:"ipinfoToken,omitempty"`
	IPQSEnabled      bool   `json:"ipqsEnabled"`
	IPQSKey          string `json:"ipqsKey,omitempty"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
}

// IntelProvidersPublic is the secret-safe view returned to the UI.
type IntelProvidersPublic struct {
	AbuseIPDBEnabled bool   `json:"abuseipdbEnabled"`
	AbuseIPDBHasKey  bool   `json:"abuseipdbHasKey"`
	AbuseIPDBMasked  string `json:"abuseipdbMasked,omitempty"`
	IPInfoEnabled    bool   `json:"ipinfoEnabled"`
	IPInfoHasKey     bool   `json:"ipinfoHasKey"`
	IPInfoMasked     string `json:"ipinfoMasked,omitempty"`
	IPQSEnabled      bool   `json:"ipqsEnabled"`
	IPQSHasKey       bool   `json:"ipqsHasKey"`
	IPQSMasked       string `json:"ipqsMasked,omitempty"`
	ActiveCount      int    `json:"activeCount"`
	UpdatedAt        string `json:"updatedAt,omitempty"`
}

// IntelProviderSignal records one commercial provider's verdict on an IP address.
type IntelProviderSignal struct {
	Provider   string `json:"provider"` // abuseipdb | ipinfo | ipqs
	Label      string `json:"label"`
	Status     string `json:"status"` // ok | warn | danger | error
	FraudScore int    `json:"fraudScore"`
	Reports    int    `json:"reports,omitempty"`
	UsageType  string `json:"usageType,omitempty"`
	IsVPN      bool   `json:"isVpn,omitempty"`
	IsProxy    bool   `json:"isProxy,omitempty"`
	IsTor      bool   `json:"isTor,omitempty"`
	IsHosting  bool   `json:"isHosting,omitempty"`
	LatencyMs  int    `json:"latencyMs"`
	Detail     string `json:"detail"`
}

var (
	intelCfgMu        sync.RWMutex
	activeGuardCfgDir string
)

func initGuardDataDir(cfgDir string) {
	intelCfgMu.Lock()
	activeGuardCfgDir = cfgDir
	intelCfgMu.Unlock()
}

func getActiveGuardCfgDir() string {
	intelCfgMu.RLock()
	d := activeGuardCfgDir
	intelCfgMu.RUnlock()
	return d
}

func maskIntelSecret(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "••••" + s[len(s)-2:]
	}
	return s[:4] + "••••" + s[len(s)-4:]
}

func getIntelProvidersPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "intel_providers.json")
}

func loadIntelProvidersConfig(cfgDir string) IntelProvidersConfig {
	if strings.TrimSpace(cfgDir) == "" {
		return IntelProvidersConfig{}
	}
	intelCfgMu.RLock()
	defer intelCfgMu.RUnlock()
	var cfg IntelProvidersConfig
	b, err := os.ReadFile(getIntelProvidersPath(cfgDir))
	if err != nil || len(b) == 0 {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	return cfg
}

func saveIntelProvidersConfig(cfgDir string, cfg IntelProvidersConfig) error {
	intelCfgMu.Lock()
	defer intelCfgMu.Unlock()
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getIntelProvidersPath(cfgDir), b, 0600)
}

func toIntelProvidersPublic(cfg IntelProvidersConfig) IntelProvidersPublic {
	pub := IntelProvidersPublic{
		AbuseIPDBEnabled: cfg.AbuseIPDBEnabled,
		AbuseIPDBHasKey:  strings.TrimSpace(cfg.AbuseIPDBKey) != "",
		AbuseIPDBMasked:  maskIntelSecret(cfg.AbuseIPDBKey),
		IPInfoEnabled:    cfg.IPInfoEnabled,
		IPInfoHasKey:     strings.TrimSpace(cfg.IPInfoToken) != "",
		IPInfoMasked:     maskIntelSecret(cfg.IPInfoToken),
		IPQSEnabled:      cfg.IPQSEnabled,
		IPQSHasKey:       strings.TrimSpace(cfg.IPQSKey) != "",
		IPQSMasked:       maskIntelSecret(cfg.IPQSKey),
		UpdatedAt:        cfg.UpdatedAt,
	}
	if pub.AbuseIPDBEnabled && pub.AbuseIPDBHasKey {
		pub.ActiveCount++
	}
	if pub.IPInfoEnabled && pub.IPInfoHasKey {
		pub.ActiveCount++
	}
	if pub.IPQSEnabled && pub.IPQSHasKey {
		pub.ActiveCount++
	}
	return pub
}

func queryAbuseIPDB(ctx context.Context, client *http.Client, apiKey, ipStr string) IntelProviderSignal {
	sig := IntelProviderSignal{
		Provider:   "abuseipdb",
		Label:      "AbuseIPDB",
		Status:     "error",
		FraudScore: -1,
	}
	start := time.Now()
	u := fmt.Sprintf("https://api.abuseipdb.com/api/v2/check?ipAddress=%s&maxAgeInDays=90", url.QueryEscape(ipStr))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		sig.Detail = err.Error()
		return sig
	}
	req.Header.Set("Key", strings.TrimSpace(apiKey))
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	sig.LatencyMs = int(time.Since(start).Milliseconds())
	if err != nil {
		sig.Detail = err.Error()
		return sig
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if resp.StatusCode != http.StatusOK {
		sig.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return sig
	}
	var payload struct {
		Data struct {
			AbuseConfidenceScore int    `json:"abuseConfidenceScore"`
			TotalReports         int    `json:"totalReports"`
			UsageType            string `json:"usageType"`
			IsTor                bool   `json:"isTor"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &payload) != nil {
		sig.Detail = "parse error"
		return sig
	}
	sig.FraudScore = payload.Data.AbuseConfidenceScore
	sig.Reports = payload.Data.TotalReports
	sig.UsageType = payload.Data.UsageType
	sig.IsTor = payload.Data.IsTor
	switch {
	case sig.FraudScore >= 50 || sig.IsTor:
		sig.Status = "danger"
	case sig.FraudScore >= 15 || sig.Reports >= 3:
		sig.Status = "warn"
	default:
		sig.Status = "ok"
	}
	sig.Detail = fmt.Sprintf("滥用置信分 %d%% · 近90天举报 %d 次%s", sig.FraudScore, sig.Reports, func() string {
		if sig.UsageType != "" {
			return " · " + sig.UsageType
		}
		return ""
	}())
	return sig
}

func queryIPInfoIntel(ctx context.Context, client *http.Client, token, ipStr string) IntelProviderSignal {
	sig := IntelProviderSignal{
		Provider:   "ipinfo",
		Label:      "IPInfo",
		Status:     "error",
		FraudScore: -1,
	}
	start := time.Now()
	u := fmt.Sprintf("https://ipinfo.io/%s?token=%s", url.PathEscape(ipStr), url.QueryEscape(strings.TrimSpace(token)))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		sig.Detail = err.Error()
		return sig
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	sig.LatencyMs = int(time.Since(start).Milliseconds())
	if err != nil {
		sig.Detail = err.Error()
		return sig
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if resp.StatusCode != http.StatusOK {
		sig.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return sig
	}
	var payload struct {
		ASN struct {
			ASN  string `json:"asn"`
			Name string `json:"name"`
			Type string `json:"type"` // isp | hosting | business | education
		} `json:"asn"`
		Company struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"company"`
		Privacy struct {
			VPN     bool `json:"vpn"`
			Proxy   bool `json:"proxy"`
			Tor     bool `json:"tor"`
			Relay   bool `json:"relay"`
			Hosting bool `json:"hosting"`
		} `json:"privacy"`
		Org string `json:"org"`
	}
	if json.Unmarshal(body, &payload) != nil {
		sig.Detail = "parse error"
		return sig
	}
	sig.IsVPN = payload.Privacy.VPN
	sig.IsProxy = payload.Privacy.Proxy || payload.Privacy.Relay
	sig.IsTor = payload.Privacy.Tor
	sig.IsHosting = payload.Privacy.Hosting || strings.EqualFold(payload.ASN.Type, "hosting")
	sig.UsageType = payload.ASN.Type
	if sig.UsageType == "" {
		sig.UsageType = payload.Company.Type
	}
	switch {
	case sig.IsVPN || sig.IsProxy || sig.IsTor:
		sig.Status = "danger"
		sig.FraudScore = 75
	case sig.IsHosting:
		sig.Status = "warn"
		sig.FraudScore = 40
	default:
		sig.Status = "ok"
		sig.FraudScore = 5
	}
	var tags []string
	if sig.UsageType != "" {
		tags = append(tags, "ASN:"+sig.UsageType)
	}
	if sig.IsVPN {
		tags = append(tags, "VPN")
	}
	if sig.IsProxy {
		tags = append(tags, "Proxy")
	}
	if sig.IsTor {
		tags = append(tags, "Tor")
	}
	if sig.IsHosting {
		tags = append(tags, "Hosting")
	}
	if len(tags) == 0 {
		tags = append(tags, "Clean ISP")
	}
	sig.Detail = strings.Join(tags, " · ")
	return sig
}

func queryIPQualityScore(ctx context.Context, client *http.Client, apiKey, ipStr string) IntelProviderSignal {
	sig := IntelProviderSignal{
		Provider:   "ipqs",
		Label:      "IPQualityScore",
		Status:     "error",
		FraudScore: -1,
	}
	start := time.Now()
	u := fmt.Sprintf("https://ipqualityscore.com/api/json/ip/%s/%s?strictness=1&allow_public_access_points=true", url.PathEscape(strings.TrimSpace(apiKey)), url.PathEscape(ipStr))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		sig.Detail = err.Error()
		return sig
	}
	resp, err := client.Do(req)
	sig.LatencyMs = int(time.Since(start).Milliseconds())
	if err != nil {
		sig.Detail = err.Error()
		return sig
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if resp.StatusCode != http.StatusOK {
		sig.Detail = fmt.Sprintf("HTTP %d", resp.StatusCode)
		return sig
	}
	var payload struct {
		Success     bool   `json:"success"`
		Message     string `json:"message"`
		FraudScore  int    `json:"fraud_score"`
		Proxy       bool   `json:"proxy"`
		VPN         bool   `json:"vpn"`
		Tor         bool   `json:"tor"`
		RecentAbuse bool   `json:"recent_abuse"`
		BotStatus   bool   `json:"bot_status"`
		ISP         string `json:"ISP"`
	}
	if json.Unmarshal(body, &payload) != nil || !payload.Success {
		if payload.Message != "" {
			sig.Detail = payload.Message
		} else {
			sig.Detail = "query failed"
		}
		return sig
	}
	sig.FraudScore = payload.FraudScore
	sig.IsVPN = payload.VPN
	sig.IsProxy = payload.Proxy
	sig.IsTor = payload.Tor
	switch {
	case sig.FraudScore >= 75 || sig.IsTor || payload.RecentAbuse:
		sig.Status = "danger"
	case sig.FraudScore >= 40 || sig.IsVPN || sig.IsProxy:
		sig.Status = "warn"
	default:
		sig.Status = "ok"
	}
	sig.Detail = fmt.Sprintf("欺诈分 %d/100 · VPN=%v Proxy=%v 近期滥用=%v", sig.FraudScore, sig.IsVPN, sig.IsProxy, payload.RecentAbuse)
	return sig
}

// queryConfiguredIntelProviders runs all enabled BYOK threat intelligence connectors concurrently.
func queryConfiguredIntelProviders(ctx context.Context, cfgDir, ipStr string) []IntelProviderSignal {
	cfg := loadIntelProvidersConfig(cfgDir)
	var signals []IntelProviderSignal
	var mu sync.Mutex
	var wg sync.WaitGroup
	client := &http.Client{Timeout: 4 * time.Second}

	if cfg.AbuseIPDBEnabled && strings.TrimSpace(cfg.AbuseIPDBKey) != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := queryAbuseIPDB(ctx, client, cfg.AbuseIPDBKey, ipStr)
			mu.Lock()
			signals = append(signals, s)
			mu.Unlock()
		}()
	}
	if cfg.IPInfoEnabled && strings.TrimSpace(cfg.IPInfoToken) != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := queryIPInfoIntel(ctx, client, cfg.IPInfoToken, ipStr)
			mu.Lock()
			signals = append(signals, s)
			mu.Unlock()
		}()
	}
	if cfg.IPQSEnabled && strings.TrimSpace(cfg.IPQSKey) != "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := queryIPQualityScore(ctx, client, cfg.IPQSKey, ipStr)
			mu.Lock()
			signals = append(signals, s)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return signals
}

func handleGetIntelProviders(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := loadIntelProvidersConfig(filepath.Dir(o.DaeConfig))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"providers": toIntelProvidersPublic(cfg),
		})
	}
}

func handleSaveIntelProviders(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AbuseIPDBEnabled *bool  `json:"abuseipdbEnabled"`
			AbuseIPDBKey     string `json:"abuseipdbKey"`
			ClearAbuseIPDB   bool   `json:"clearAbuseipdb"`
			IPInfoEnabled    *bool  `json:"ipinfoEnabled"`
			IPInfoToken      string `json:"ipinfoToken"`
			ClearIPInfo      bool   `json:"clearIpinfo"`
			IPQSEnabled      *bool  `json:"ipqsEnabled"`
			IPQSKey          string `json:"ipqsKey"`
			ClearIPQS        bool   `json:"clearIpqs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadIntelProvidersConfig(cfgDir)
		if req.AbuseIPDBEnabled != nil {
			cfg.AbuseIPDBEnabled = *req.AbuseIPDBEnabled
		}
		if req.ClearAbuseIPDB {
			cfg.AbuseIPDBKey = ""
			cfg.AbuseIPDBEnabled = false
		} else if strings.TrimSpace(req.AbuseIPDBKey) != "" {
			cfg.AbuseIPDBKey = strings.TrimSpace(req.AbuseIPDBKey)
		}

		if req.IPInfoEnabled != nil {
			cfg.IPInfoEnabled = *req.IPInfoEnabled
		}
		if req.ClearIPInfo {
			cfg.IPInfoToken = ""
			cfg.IPInfoEnabled = false
		} else if strings.TrimSpace(req.IPInfoToken) != "" {
			cfg.IPInfoToken = strings.TrimSpace(req.IPInfoToken)
		}

		if req.IPQSEnabled != nil {
			cfg.IPQSEnabled = *req.IPQSEnabled
		}
		if req.ClearIPQS {
			cfg.IPQSKey = ""
			cfg.IPQSEnabled = false
		} else if strings.TrimSpace(req.IPQSKey) != "" {
			cfg.IPQSKey = strings.TrimSpace(req.IPQSKey)
		}

		if err := saveIntelProvidersConfig(cfgDir, cfg); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		// Invalidate purity cache so next scan uses updated BYOK sources
		ipPurityCacheMu.Lock()
		ipPurityCache = make(map[string]ipPurityCacheEntry)
		ipPurityCacheMu.Unlock()

		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "ai_guard.intel_save", fmt.Sprintf("active=%d", toIntelProvidersPublic(cfg).ActiveCount), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"providers": toIntelProvidersPublic(cfg),
		})
	}
}

func handleTestIntelProvider(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Provider string `json:"provider"` // abuseipdb | ipinfo | ipqs
			IP       string `json:"ip"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		targetIP := strings.TrimSpace(req.IP)
		if targetIP == "" || net.ParseIP(targetIP) == nil {
			targetIP = "8.8.8.8"
		}
		cfg := loadIntelProvidersConfig(filepath.Dir(o.DaeConfig))
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		client := &http.Client{Timeout: 6 * time.Second}

		var sig IntelProviderSignal
		switch strings.ToLower(strings.TrimSpace(req.Provider)) {
		case "abuseipdb":
			if strings.TrimSpace(cfg.AbuseIPDBKey) == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先保存 AbuseIPDB API Key"})
				return
			}
			sig = queryAbuseIPDB(ctx, client, cfg.AbuseIPDBKey, targetIP)
		case "ipinfo":
			if strings.TrimSpace(cfg.IPInfoToken) == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先保存 IPInfo Token"})
				return
			}
			sig = queryIPInfoIntel(ctx, client, cfg.IPInfoToken, targetIP)
		case "ipqs":
			if strings.TrimSpace(cfg.IPQSKey) == "" {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先保存 IPQualityScore API Key"})
				return
			}
			sig = queryIPQualityScore(ctx, client, cfg.IPQSKey, targetIP)
		default:
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported provider"})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     sig.Status != "error",
			"signal": sig,
		})
	}
}
