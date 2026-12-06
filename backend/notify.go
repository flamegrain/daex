package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type NotifyEventsConfig struct {
	OnServiceDown bool `json:"onServiceDown"`
	OnRollback    bool `json:"onRollback"`
	OnSubExpiring bool `json:"onSubExpiring"`
	OnUpdateFail  bool `json:"onUpdateFail"`
}

type NotifyConfig struct {
	Enabled              bool               `json:"enabled"`
	Channel              string             `json:"channel"` // "webhook", "telegram", "bark", "feishu"
	WebhookURL           string             `json:"webhookUrl"`
	TelegramBotToken     string             `json:"telegramBotToken,omitempty"`
	TelegramChatID       string             `json:"telegramChatId,omitempty"`
	Events               NotifyEventsConfig `json:"events"`
	SubLowTrafficPercent int                `json:"subLowTrafficPercent"` // default 10
	SubExpireDays        int                `json:"subExpireDays"`        // default 3
	CooldownMinutes      int                `json:"cooldownMinutes"`      // default 15
	UpdatedAt            string             `json:"updatedAt,omitempty"`
}

var (
	notifyMu           sync.Mutex
	notifyLastSent     = make(map[string]time.Time)
	lastDaeActiveState = ""
)

func defaultNotifyConfig() NotifyConfig {
	return NotifyConfig{
		Enabled: false,
		Channel: "webhook",
		Events: NotifyEventsConfig{
			OnServiceDown: true,
			OnRollback:    true,
			OnSubExpiring: true,
			OnUpdateFail:  true,
		},
		SubLowTrafficPercent: 10,
		SubExpireDays:        3,
		CooldownMinutes:      15,
	}
}

func getNotifyConfigPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "notify_config.json")
}

func loadNotifyConfig(cfgDir string) NotifyConfig {
	cfg := defaultNotifyConfig()
	b, err := os.ReadFile(getNotifyConfigPath(cfgDir))
	if err != nil || len(b) == 0 {
		return cfg
	}
	if json.Unmarshal(b, &cfg) != nil {
		return defaultNotifyConfig()
	}
	if cfg.Channel == "" {
		cfg.Channel = "webhook"
	}
	if cfg.SubLowTrafficPercent <= 0 {
		cfg.SubLowTrafficPercent = 10
	}
	if cfg.SubExpireDays <= 0 {
		cfg.SubExpireDays = 3
	}
	if cfg.CooldownMinutes <= 0 {
		cfg.CooldownMinutes = 15
	}
	return cfg
}

func saveNotifyConfig(cfgDir string, cfg NotifyConfig) error {
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getNotifyConfigPath(cfgDir), b, 0600)
}

func validateNotifyURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("通知目标 URL 不能为空")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("通知目标 URL 必须为合法的 http:// 或 https:// 地址")
	}
	return nil
}

func sendNotification(ctx context.Context, cfg NotifyConfig, title, body string) error {
	client := &http.Client{Timeout: 8 * time.Second}
	var targetURL string
	var payload any

	switch strings.ToLower(strings.TrimSpace(cfg.Channel)) {
	case "telegram":
		token := strings.TrimSpace(cfg.TelegramBotToken)
		chatID := strings.TrimSpace(cfg.TelegramChatID)
		if token == "" || chatID == "" {
			return fmt.Errorf("Telegram Bot Token 与 Chat ID 不能为空")
		}
		targetURL = fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
		payload = map[string]any{
			"chat_id": chatID,
			"text":    fmt.Sprintf("[daeX] %s\n\n%s", title, body),
		}
	case "bark":
		if err := validateNotifyURL(cfg.WebhookURL); err != nil {
			return err
		}
		targetURL = strings.TrimSpace(cfg.WebhookURL)
		payload = map[string]any{
			"title": "[daeX] " + title,
			"body":  body,
			"group": "daeX",
		}
	case "feishu":
		if err := validateNotifyURL(cfg.WebhookURL); err != nil {
			return err
		}
		targetURL = strings.TrimSpace(cfg.WebhookURL)
		payload = map[string]any{
			"msg_type": "text",
			"content": map[string]any{
				"text": fmt.Sprintf("[daeX] %s\n%s", title, body),
			},
		}
	default: // generic webhook
		if err := validateNotifyURL(cfg.WebhookURL); err != nil {
			return err
		}
		targetURL = strings.TrimSpace(cfg.WebhookURL)
		payload = map[string]any{
			"source":    "daeX",
			"version":   version,
			"title":     title,
			"message":   body,
			"timestamp": time.Now().Format(time.RFC3339),
		}
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(rawBody))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "daeX/"+version)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("通知接口返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	return nil
}

func emitAlert(cfgDir, eventType, dedupKey, title, body string) {
	cfg := loadNotifyConfig(cfgDir)
	if !cfg.Enabled {
		return
	}
	switch eventType {
	case "service_down":
		if !cfg.Events.OnServiceDown {
			return
		}
	case "rollback":
		if !cfg.Events.OnRollback {
			return
		}
	case "sub_expiring":
		if !cfg.Events.OnSubExpiring {
			return
		}
	case "update_fail":
		if !cfg.Events.OnUpdateFail {
			return
		}
	}

	cooldown := time.Duration(cfg.CooldownMinutes) * time.Minute
	notifyMu.Lock()
	if last, ok := notifyLastSent[dedupKey]; ok && time.Since(last) < cooldown {
		notifyMu.Unlock()
		return
	}
	notifyLastSent[dedupKey] = time.Now()
	notifyMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := sendNotification(ctx, cfg, title, body); err != nil {
			log.Printf("[Notify] failed to send alert (%s): %v", eventType, err)
		} else {
			log.Printf("[Notify] alert dispatched (%s via %s): %s", eventType, cfg.Channel, title)
		}
	}()
}

// startHealthMonitor runs periodic gateway health & subscription expiry checks to fire alerts.
func startHealthMonitor(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		cfgDir := filepath.Dir(o.DaeConfig)
		svc := o.DaeService
		if svc == "" {
			svc = "dae"
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			cfg := loadNotifyConfig(cfgDir)
			if !cfg.Enabled {
				continue
			}

			// 1. Check dae.service liveness
			if cfg.Events.OnServiceDown {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				out, _ := exec.CommandContext(ctx, "systemctl", "is-active", svc).Output()
				cancel()
				state := strings.TrimSpace(string(out))
				if lastDaeActiveState == "active" && state != "active" && state != "" {
					emitAlert(cfgDir, "service_down", "dae_service_down",
						fmt.Sprintf("核心服务 %s 异常停止", svc),
						fmt.Sprintf("检测到 %s 状态由 active 变为 %s，请尽快登录 daeX 控制台排查。", svc, state))
				}
				if state != "" {
					lastDaeActiveState = state
				}
			}

			// 2. Check subscription expiry / low traffic
			if cfg.Events.OnSubExpiring {
				metas := loadSubMetas(cfgDir)
				now := time.Now()
				for _, m := range metas {
					if m.Expire > 0 {
						remDays := time.Until(time.Unix(m.Expire, 0)).Hours() / 24.0
						if remDays >= 0 && remDays <= float64(cfg.SubExpireDays) {
							emitAlert(cfgDir, "sub_expiring", "sub_exp_"+m.Tag,
								fmt.Sprintf("订阅 [%s] 即将到期", m.Tag),
								fmt.Sprintf("订阅 %s 剩余约 %.1f 天到期 (%s)。", m.Tag, remDays, time.Unix(m.Expire, 0).Format("2006-01-02")))
						}
					}
					if m.Total > 0 {
						used := m.Upload + m.Download
						remPct := float64(m.Total-used) / float64(m.Total) * 100.0
						if remPct <= float64(cfg.SubLowTrafficPercent) {
							emitAlert(cfgDir, "sub_expiring", "sub_quota_"+m.Tag,
								fmt.Sprintf("订阅 [%s] 流量余量不足", m.Tag),
								fmt.Sprintf("订阅 %s 剩余流量比例仅 %.1f%%，请及时关注。", m.Tag, remPct))
						}
					}
					_ = now
				}
			}
		}
	}()
}

func handleGetNotifyConfig(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadNotifyConfig(cfgDir)
		hasToken := strings.TrimSpace(cfg.TelegramBotToken) != ""
		safeCfg := cfg
		if hasToken {
			safeCfg.TelegramBotToken = "••••••••"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":               true,
			"config":           safeCfg,
			"hasTelegramToken": hasToken,
		})
	}
}

func handleSaveNotifyConfig(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req NotifyConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的通知配置参数"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		existing := loadNotifyConfig(cfgDir)

		// Preserve stored Telegram token if masked placeholder submitted
		if req.TelegramBotToken == "••••••••" {
			req.TelegramBotToken = existing.TelegramBotToken
		}
		if req.Channel == "" {
			req.Channel = "webhook"
		}
		switch req.Channel {
		case "webhook", "telegram", "bark", "feishu":
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "不支持的通知渠道: " + req.Channel})
			return
		}
		if req.Enabled {
			if req.Channel == "telegram" {
				if strings.TrimSpace(req.TelegramBotToken) == "" || strings.TrimSpace(req.TelegramChatID) == "" {
					writeJSON(w, http.StatusBadRequest, map[string]any{"error": "启用 Telegram 通知需填写 Bot Token 与 Chat ID"})
					return
				}
			} else if err := validateNotifyURL(req.WebhookURL); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
		}

		if err := saveNotifyConfig(cfgDir, req); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存通知配置失败: " + err.Error()})
			return
		}

		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "notify.update", fmt.Sprintf("channel=%s enabled=%v", req.Channel, req.Enabled), "ok")

		safeCfg := req
		if strings.TrimSpace(safeCfg.TelegramBotToken) != "" {
			safeCfg.TelegramBotToken = "••••••••"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": safeCfg,
		})
	}
}

func handleTestNotify(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadNotifyConfig(cfgDir)
		var override NotifyConfig
		if err := json.NewDecoder(r.Body).Decode(&override); err == nil && override.Channel != "" {
			if override.TelegramBotToken == "••••••••" {
				override.TelegramBotToken = cfg.TelegramBotToken
			}
			cfg = override
		}
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if err := sendNotification(ctx, cfg, "测试告警通知", fmt.Sprintf("这是一条来自 daeX %s 控制台的测试消息，通道 (%s) 工作正常。", version, cfg.Channel)); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "notify.test", fmt.Sprintf("Sent test notification via %s", cfg.Channel), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "测试通知发送成功",
		})
	}
}
