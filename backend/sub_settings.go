package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// SubscriptionFetchSettings controls how daeX fetches remote subscriptions and runs safe auto-refresh.
type SubscriptionFetchSettings struct {
	FetchMode             string `json:"fetchMode"` // "auto" | "direct" | "proxy"
	ProxyURL              string `json:"proxyUrl"`
	UserAgent             string `json:"userAgent"`
	TimeoutSeconds        int    `json:"timeoutSeconds"`
	AutoRefreshEnabled    bool   `json:"autoRefreshEnabled"`
	RefreshIntervalHours  int    `json:"refreshIntervalHours"`
	LastAutoRefreshAt     string `json:"lastAutoRefreshAt,omitempty"`
	LastAutoRefreshStatus string `json:"lastAutoRefreshStatus,omitempty"`
	LastAutoRefreshError  string `json:"lastAutoRefreshError,omitempty"`
	UpdatedAt             string `json:"updatedAt,omitempty"`
}

// SafeSubRefreshReport summarizes one guarded subscription refresh + validate + reload run.
type SafeSubRefreshReport struct {
	OK           bool               `json:"ok"`
	Reloaded     bool               `json:"reloaded"`
	Aborted      bool               `json:"aborted"`
	AbortReason  string             `json:"abortReason,omitempty"`
	TotalSubs    int                `json:"totalSubs"`
	SuccessSubs  int                `json:"successSubs"`
	FailedSubs   int                `json:"failedSubs"`
	TotalNodes   int                `json:"totalNodes"`
	Trigger      string             `json:"trigger"`
	FinishedAt   string             `json:"finishedAt"`
	Results      []SubscriptionMeta `json:"results"`
}

var subFetchSettingsMu sync.RWMutex

func defaultSubFetchSettings() SubscriptionFetchSettings {
	return SubscriptionFetchSettings{
		FetchMode:            "auto",
		ProxyURL:             "",
		UserAgent:            "clash-meta/v1.18.0 daex/" + version,
		TimeoutSeconds:       12,
		AutoRefreshEnabled:   false,
		RefreshIntervalHours: 12,
	}
}

func getSubFetchSettingsPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "subscription_fetch_settings.json")
}

func normalizeSubFetchSettings(cfg SubscriptionFetchSettings) SubscriptionFetchSettings {
	cfg.FetchMode = strings.ToLower(strings.TrimSpace(cfg.FetchMode))
	switch cfg.FetchMode {
	case "direct", "proxy":
	default:
		cfg.FetchMode = "auto"
	}
	cfg.ProxyURL = strings.TrimSpace(cfg.ProxyURL)
	cfg.UserAgent = strings.TrimSpace(cfg.UserAgent)
	if cfg.UserAgent == "" {
		cfg.UserAgent = "clash-meta/v1.18.0 daex/" + version
	}
	if cfg.TimeoutSeconds < 5 {
		cfg.TimeoutSeconds = 12
	}
	if cfg.TimeoutSeconds > 60 {
		cfg.TimeoutSeconds = 60
	}
	if cfg.RefreshIntervalHours < 1 {
		cfg.RefreshIntervalHours = 12
	}
	if cfg.RefreshIntervalHours > 168 {
		cfg.RefreshIntervalHours = 168
	}
	return cfg
}

func validateSubFetchSettings(cfg SubscriptionFetchSettings) error {
	if cfg.FetchMode == "proxy" {
		if cfg.ProxyURL == "" {
			return fmt.Errorf("代理拉取模式下必须填写代理地址（支持 http://、https://、socks5://）")
		}
		u, err := url.Parse(cfg.ProxyURL)
		if err != nil || u.Host == "" {
			return fmt.Errorf("无效的代理地址格式: %s", cfg.ProxyURL)
		}
		switch strings.ToLower(u.Scheme) {
		case "http", "https", "socks5", "socks5h":
		default:
			return fmt.Errorf("不支持的代理协议 %q（仅支持 http/https/socks5）", u.Scheme)
		}
	}
	return nil
}

func loadSubFetchSettings(cfgDir string) SubscriptionFetchSettings {
	subFetchSettingsMu.RLock()
	p := getSubFetchSettingsPath(cfgDir)
	b, err := os.ReadFile(p)
	subFetchSettingsMu.RUnlock()

	cfg := defaultSubFetchSettings()
	if err == nil && len(b) > 0 {
		_ = json.Unmarshal(b, &cfg)
	}
	// Sync auto-refresh toggle/interval from AutomationConfig if user edited Automation tab.
	autoCfg := loadAutomationConfig(cfgDir)
	if err != nil {
		cfg.AutoRefreshEnabled = autoCfg.SubAutoRefresh
		cfg.RefreshIntervalHours = autoCfg.SubIntervalHours
		cfg.LastAutoRefreshAt = autoCfg.SubLastRunAt
		cfg.LastAutoRefreshStatus = autoCfg.SubLastStatus
	}
	return normalizeSubFetchSettings(cfg)
}

func saveSubFetchSettings(cfgDir string, cfg SubscriptionFetchSettings) error {
	cfg = normalizeSubFetchSettings(cfg)
	if err := validateSubFetchSettings(cfg); err != nil {
		return err
	}
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")

	subFetchSettingsMu.Lock()
	defer subFetchSettingsMu.Unlock()

	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWriteFile(getSubFetchSettingsPath(cfgDir), b, 0600); err != nil {
		return err
	}

	// Keep legacy AutomationConfig in sync so both views show identical schedule state.
	autoCfg := loadAutomationConfig(cfgDir)
	autoCfg.SubAutoRefresh = cfg.AutoRefreshEnabled
	autoCfg.SubIntervalHours = cfg.RefreshIntervalHours
	if cfg.LastAutoRefreshAt != "" {
		autoCfg.SubLastRunAt = cfg.LastAutoRefreshAt
	}
	if cfg.LastAutoRefreshStatus != "" {
		autoCfg.SubLastStatus = cfg.LastAutoRefreshStatus
	}
	_ = saveAutomationConfig(cfgDir, autoCfg)
	return nil
}

// buildSubHTTPClient constructs an *http.Client honoring custom proxy/direct mode, timeout, and User-Agent.
func buildSubHTTPClient(cfgDir string) (*http.Client, string) {
	cfg := loadSubFetchSettings(cfgDir)
	baseTr, ok := http.DefaultTransport.(*http.Transport)
	var tr *http.Transport
	if ok && baseTr != nil {
		tr = baseTr.Clone()
	} else {
		tr = &http.Transport{}
	}

	switch cfg.FetchMode {
	case "direct":
		tr.Proxy = nil
	case "proxy":
		if u, err := url.Parse(cfg.ProxyURL); err == nil && u.Host != "" {
			tr.Proxy = http.ProxyURL(u)
		}
	default:
		tr.Proxy = http.ProxyFromEnvironment
	}

	return &http.Client{
		Timeout:   time.Duration(cfg.TimeoutSeconds) * time.Second,
		Transport: tr,
	}, cfg.UserAgent
}

// runSafeSubscriptionAutoRefresh refreshes all configured subscriptions, enforces non-empty node count
// and `dae validate` before triggering `dae reload`, and fires an alert if anything aborts.
func runSafeSubscriptionAutoRefresh(ctx context.Context, o Options, trigger string) SafeSubRefreshReport {
	cfgDir := filepath.Dir(o.DaeConfig)
	report := SafeSubRefreshReport{
		Trigger:    trigger,
		FinishedAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	b, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		report.Aborted = true
		report.AbortReason = "读取当前配置失败: " + err.Error()
		persistAutoRefreshOutcome(cfgDir, report)
		return report
	}

	model := parseDaeConfigToModel(string(b))
	report.TotalSubs = len(model.Subscriptions)
	if len(model.Subscriptions) == 0 {
		report.OK = true
		report.AbortReason = "当前配置未包含订阅"
		persistAutoRefreshOutcome(cfgDir, report)
		return report
	}

	var results []SubscriptionMeta
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, s := range model.Subscriptions {
		wg.Add(1)
		go func(sub ConfigSubItem) {
			defer wg.Done()
			m := refreshSingleSubscription(ctx, cfgDir, o.DaeConfig, sub.Tag, sub.URL)
			mu.Lock()
			results = append(results, m)
			mu.Unlock()
		}(s)
	}
	wg.Wait()

	report.Results = results
	for _, m := range results {
		if m.LastSyncErr == "" && m.NodeCount > 0 {
			report.SuccessSubs++
			report.TotalNodes += m.NodeCount
		} else {
			report.FailedSubs++
		}
	}

	// Safety Gate 1: refuse reload if zero valid nodes were fetched
	if report.TotalNodes == 0 || report.SuccessSubs == 0 {
		report.Aborted = true
		report.AbortReason = fmt.Sprintf("安全中止重载：所有订阅拉取失败或节点数为 0 (%d/%d 成功)", report.SuccessSubs, report.TotalSubs)
		emitAlert(cfgDir, "update_fail", "sub_auto_refresh_empty",
			"订阅自动刷新已中止（保护现网节点）",
			report.AbortReason+"，已保持现有运行配置不变，请检查订阅链接或拉取代理设置。")
		persistAutoRefreshOutcome(cfgDir, report)
		return report
	}

	// Safety Gate 2: verify current active config passes `dae validate` before reload
	if valid, msg := validateDaeConfig(ctx, o.DaeBin, string(b)); !valid {
		report.Aborted = true
		report.AbortReason = "安全中止重载：配置预检失败 (" + strings.TrimSpace(msg) + ")"
		emitAlert(cfgDir, "update_fail", "sub_auto_refresh_validate_fail",
			"订阅自动刷新预检失败",
			report.AbortReason)
		persistAutoRefreshOutcome(cfgDir, report)
		return report
	}

	// Safe to reload dae
	reloadCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := reloadOrRestartDae(reloadCtx, o.DaeService); err != nil {
		report.Aborted = true
		report.AbortReason = "重载 dae 服务失败: " + err.Error()
		emitAlert(cfgDir, "update_fail", "sub_auto_refresh_reload_fail",
			"订阅刷新后重载服务失败",
			report.AbortReason)
		persistAutoRefreshOutcome(cfgDir, report)
		return report
	}

	report.OK = true
	report.Reloaded = true
	persistAutoRefreshOutcome(cfgDir, report)
	return report
}

func persistAutoRefreshOutcome(cfgDir string, report SafeSubRefreshReport) {
	cfg := loadSubFetchSettings(cfgDir)
	cfg.LastAutoRefreshAt = report.FinishedAt
	if report.OK {
		cfg.LastAutoRefreshStatus = fmt.Sprintf("成功 (%d/%d 订阅 · %d 节点)", report.SuccessSubs, report.TotalSubs, report.TotalNodes)
		cfg.LastAutoRefreshError = ""
	} else if report.Aborted {
		cfg.LastAutoRefreshStatus = "已中止"
		cfg.LastAutoRefreshError = report.AbortReason
	}
	if err := saveSubFetchSettings(cfgDir, cfg); err != nil {
		log.Printf("[SubSettings] persist outcome failed: %v", err)
	}
}

func handleGetSubFetchSettings(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"settings": loadSubFetchSettings(cfgDir),
		})
	}
}

func handleSaveSubFetchSettings(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req SubscriptionFetchSettings
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的订阅拉取设置参数"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		prev := loadSubFetchSettings(cfgDir)
		req.LastAutoRefreshAt = prev.LastAutoRefreshAt
		req.LastAutoRefreshStatus = prev.LastAutoRefreshStatus
		req.LastAutoRefreshError = prev.LastAutoRefreshError

		if err := saveSubFetchSettings(cfgDir, req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "sub_fetch_settings",
			fmt.Sprintf("mode=%s ua=%s auto=%v interval=%dh", req.FetchMode, req.UserAgent, req.AutoRefreshEnabled, req.RefreshIntervalHours), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"settings": loadSubFetchSettings(cfgDir),
		})
	}
}

func handleSafeSubAutoRefreshNow(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		report := runSafeSubscriptionAutoRefresh(ctx, o, "manual")
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, ip := auditActorFromRequest(r, cfgDir)
		resTag := "ok"
		if report.Aborted {
			resTag = "aborted"
		}
		recordAudit(cfgDir, actor, ip, "sub_safe_refresh",
			fmt.Sprintf("subs=%d/%d nodes=%d reloaded=%v", report.SuccessSubs, report.TotalSubs, report.TotalNodes, report.Reloaded), resTag)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       report.OK,
			"report":   report,
			"settings": loadSubFetchSettings(cfgDir),
			"metas":    loadSubMetas(cfgDir),
		})
	}
}
