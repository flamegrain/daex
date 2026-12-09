package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type WebUIUserConfig struct {
	Username       string    `json:"username"`
	Password       string    `json:"password,omitempty"`
	PasswordHash   string    `json:"passwordHash,omitempty"`
	LanOnly        bool      `json:"lanOnly"`
	AllowTailscale bool      `json:"allowTailscale,omitempty"`
	TokenVersion   int       `json:"tokenVersion,omitempty"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func getWebUIUserPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "webui_user.json")
}

func loadWebUIUser(cfgDir string) WebUIUserConfig {
	userPath := getWebUIUserPath(cfgDir)
	if cached, ok := appState.getCachedUser(userPath); ok {
		return cached
	}
	b, err := os.ReadFile(userPath)
	if err == nil {
		var u WebUIUserConfig
		if json.Unmarshal(b, &u) == nil && u.Username != "" {
			if u.PasswordHash == "" && u.Password != "" {
				u.PasswordHash = hashPassword(u.Password)
				u.Password = ""
				_ = saveWebUIUser(cfgDir, u)
			} else {
				appState.putCachedUser(userPath, u)
			}
			return u
		}
	}
	defaultUser := WebUIUserConfig{
		Username:     "admin",
		PasswordHash: hashPassword("admin123"),
		LanOnly:      false,
		UpdatedAt:    time.Now(),
	}
	_ = saveWebUIUser(cfgDir, defaultUser)
	return defaultUser
}

func saveWebUIUser(cfgDir string, u WebUIUserConfig) error {
	userPath := getWebUIUserPath(cfgDir)
	if u.PasswordHash == "" && u.Password != "" {
		u.PasswordHash = hashPassword(u.Password)
	}
	u.Password = ""
	u.UpdatedAt = time.Now()
	b, err := json.MarshalIndent(u, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWriteFile(userPath, b, 0600); err != nil {
		return err
	}
	appState.invalidateUser(userPath)
	appState.putCachedUser(userPath, u)
	return nil
}

type AutoBackupConfig struct {
	Enabled    bool   `json:"enabled"`
	Frequency  string `json:"frequency"` // "daily", "weekly", "monthly"
	Time       string `json:"time"`      // "03:00"
	DayOfWeek  int    `json:"dayOfWeek"` // 1 - 7
	DayOfMonth int    `json:"dayOfMonth"`// 1 - 28
	KeepCount  int    `json:"keepCount"` // 30
	LastRunAt  string `json:"lastRunAt,omitempty"`
	LastStatus string `json:"lastStatus,omitempty"`
	UpdatedAt  string `json:"updatedAt"`
}

func getAutoBackupConfigPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "auto_backup_config.json")
}

func loadAutoBackupConfig(cfgDir string) AutoBackupConfig {
	p := getAutoBackupConfigPath(cfgDir)
	b, err := os.ReadFile(p)
	if err == nil {
		var cfg AutoBackupConfig
		if json.Unmarshal(b, &cfg) == nil && cfg.Frequency != "" {
			return cfg
		}
	}
	defaultCfg := AutoBackupConfig{
		Enabled:    true,
		Frequency:  "daily",
		Time:       "03:00",
		DayOfWeek:  1,
		DayOfMonth: 1,
		KeepCount:  30,
		UpdatedAt:  time.Now().Format("2006-01-02 15:04:05"),
	}
	_ = saveAutoBackupConfig(cfgDir, defaultCfg)
	return defaultCfg
}

func saveAutoBackupConfig(cfgDir string, cfg AutoBackupConfig) error {
	p := getAutoBackupConfigPath(cfgDir)
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0600)
}

func registerSettingsAndUpdateRoutes(mux *http.ServeMux, o Options) {
	// System update checks and actions
	mux.HandleFunc("GET /api/update/check", func(w http.ResponseWriter, r *http.Request) {
		force := r.URL.Query().Get("force") == "1" || r.URL.Query().Get("force") == "true"
		res, err := checkSystemUpdate(r.Context(), o.DaeBin, force)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/update/dae", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DownloadURL string `json:"downloadUrl"`
			Async       bool   `json:"async"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Async || r.URL.Query().Get("async") == "1" {
			started, state := startAsyncDaeUpdate(o.DaeBin, req.DownloadURL)
			writeJSON(w, http.StatusOK, map[string]any{
				"started": started,
				"job":     state,
			})
			return
		}
		res := executeDaeUpdate(r.Context(), o.DaeBin, req.DownloadURL)
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /api/update/dae/progress", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, getDaeUpdateJobState())
	})

	mux.HandleFunc("POST /api/update/daex", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DownloadURL string `json:"downloadUrl"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		res := executeDaexSelfUpdate(r.Context(), req.DownloadURL)
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("POST /api/update/dae/upload", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 120<<20) // up to 120MB
		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, UpdateExecutionResult{
				Success: false,
				Message: "读取上传文件失败: " + err.Error(),
				Logs:    []string{"❌ 读取上传文件失败: " + err.Error()},
			})
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, UpdateExecutionResult{
				Success: false,
				Message: "读取文件内容失败: " + err.Error(),
				Logs:    []string{"❌ 读取文件内容失败: " + err.Error()},
			})
			return
		}
		res := executeDaeUploadUpdate(o.DaeBin, header.Filename, data)
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /api/os/runtime", handleOSRuntimeInfo(o))
	mux.HandleFunc("GET /api/os/capabilities", handleOSCapabilities(o))
	mux.HandleFunc("GET /api/os/network", handleOSNetworkOverview(o))
	mux.HandleFunc("POST /api/os/network/wan", handleOSNetworkWanUpdate(o))
	mux.HandleFunc("POST /api/os/network/lan", handleOSNetworkLanUpdate(o))
	mux.HandleFunc("GET /api/os/wifi/status", handleOSWifiStatus(o))
	mux.HandleFunc("GET /api/os/wifi/scan", handleOSWifiScan(o))
	mux.HandleFunc("POST /api/os/wifi/connect", handleOSWifiConnect(o))
	mux.HandleFunc("POST /api/os/wifi/ap", handleOSWifiAPUpdate(o))
	mux.HandleFunc("POST /api/os/wifi/captive-bypass", handleOSCaptiveBypass(o))
	mux.HandleFunc("DELETE /api/os/wifi/captive-bypass", handleOSCaptiveBypass(o))
	mux.HandleFunc("GET /api/os/hardware", handleOSHardwareStatus(o))
	mux.HandleFunc("POST /api/os/hardware/config", handleOSHardwareConfigUpdate(o))
	mux.HandleFunc("POST /api/os/hardware/led-test", handleOSHardwareLEDTest(o))
	mux.HandleFunc("GET /api/vault/status", handleVaultStatus(o))
	mux.HandleFunc("POST /api/vault/enable", handleVaultEnable(o))
	mux.HandleFunc("POST /api/vault/lock", handleVaultLock(o))
	mux.HandleFunc("POST /api/vault/unlock", handleVaultUnlock(o))
	mux.HandleFunc("POST /api/vault/disable", handleVaultDisable(o))
	mux.HandleFunc("POST /api/vault/cloud/config", handleVaultCloudConfig(o))
	mux.HandleFunc("POST /api/vault/cloud/push", handleVaultCloudPush(o))
	mux.HandleFunc("POST /api/vault/cloud/pull", handleVaultCloudPull(o))
	mux.HandleFunc("GET /api/update/geodata-profile", handleGeoDataProfile(o))
	mux.HandleFunc("POST /api/update/geodata-profile", handleGeoDataProfile(o))

	mux.HandleFunc("POST /api/update/rules", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Types   []string `json:"types"`
			Profile string   `json:"profile"` // optional: "full" | "lite"
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		cfgDir := filepath.Dir(o.DaeConfig)
		profile := strings.ToLower(strings.TrimSpace(req.Profile))
		if profile == "full" || profile == "lite" {
			_ = saveGeoDataProfile(cfgDir, profile)
		} else {
			profile = loadGeoDataProfile(cfgDir)
		}
		res := executeRulesUpdate(r.Context(), req.Types, profile)
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("GET /api/update/rule-lists", handleGetRuleLists(o))
	mux.HandleFunc("POST /api/update/rule-lists", handleUpdateRuleLists(o))

	// Settings & WebUI User
	mux.HandleFunc("GET /api/settings/user", func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		u := loadWebUIUser(cfgDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"username":       u.Username,
			"role":           "WebUI 管理员",
			"lanOnly":        u.LanOnly,
			"allowTailscale": u.AllowTailscale,
			"updatedAt":      u.UpdatedAt,
		})
	})

	mux.HandleFunc("POST /api/settings/security", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			LanOnly        bool  `json:"lanOnly"`
			AllowTailscale *bool `json:"allowTailscale"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的安全设置参数"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		current := loadWebUIUser(cfgDir)
		current.LanOnly = req.LanOnly
		if req.AllowTailscale != nil {
			current.AllowTailscale = *req.AllowTailscale
		}
		if err := saveWebUIUser(cfgDir, current); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存安全设置失败: " + err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "security.lan_only", fmt.Sprintf("lanOnly=%v allowTailscale=%v", current.LanOnly, current.AllowTailscale), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"lanOnly":        current.LanOnly,
			"allowTailscale": current.AllowTailscale,
			"message":        "访问安全策略已更新",
		})
	})

	// Tailscale / Headscale Remote Mesh & Safe dae Coexistence
	mux.HandleFunc("GET /api/tailscale/status", handleTailscaleStatus(o))
	mux.HandleFunc("POST /api/tailscale/up", handleTailscaleUp(o))
	mux.HandleFunc("POST /api/tailscale/down", handleTailscaleDown(o))
	mux.HandleFunc("POST /api/tailscale/dae-guard", handleTailscaleDaeGuard(o))
	mux.HandleFunc("POST /api/tailscale/prefs", handleTailscalePrefs(o))

	mux.HandleFunc("POST /api/settings/user", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			OldPassword string `json:"oldPassword"`
			NewUsername string `json:"newUsername"`
			NewPassword string `json:"newPassword"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的请求参数"})
			return
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		current := loadWebUIUser(cfgDir)

		if !verifyPassword(current, req.OldPassword) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "原登录密码不正确"})
			return
		}

		if strings.TrimSpace(req.NewUsername) != "" {
			current.Username = strings.TrimSpace(req.NewUsername)
		}
		if strings.TrimSpace(req.NewPassword) != "" {
			if len(req.NewPassword) < 6 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "新密码长度至少需要 6 位"})
				return
			}
			current.PasswordHash = hashPassword(req.NewPassword)
			current.Password = ""
		}
		current.TokenVersion++

		if err := saveWebUIUser(cfgDir, current); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存用户信息失败: " + err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "user.update", fmt.Sprintf("Updated credentials for user %s", current.Username), "ok")

		newToken := createSession(cfgDir, current)
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    newToken,
			Path:     "/",
			HttpOnly: true,
			Secure:   isSecureRequest(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(sessionTTL.Seconds()),
		})

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"message":  "WebUI 登录用户信息更新成功（已使用加盐哈希存储）",
			"username": current.Username,
		})
	})

	// Automation, notifications, audit, traffic interface & snapshots
	mux.HandleFunc("GET /api/settings/automation", handleGetAutomationConfig(o))
	mux.HandleFunc("POST /api/settings/automation", handleSaveAutomationConfig(o))
	mux.HandleFunc("GET /api/settings/notify", handleGetNotifyConfig(o))
	mux.HandleFunc("POST /api/settings/notify", handleSaveNotifyConfig(o))
	mux.HandleFunc("POST /api/settings/notify/test", handleTestNotify(o))
	mux.HandleFunc("GET /api/settings/audit", handleGetAuditLogs(o))
	mux.HandleFunc("DELETE /api/settings/audit", handleClearAuditLogs(o))
	mux.HandleFunc("GET /api/settings/traffic", handleGetTrafficConfig(o))
	mux.HandleFunc("POST /api/settings/traffic", handleSaveTrafficConfig(o))
	mux.HandleFunc("GET /api/system/snapshot/export", handleExportSystemSnapshot(o))
	mux.HandleFunc("POST /api/system/snapshot/import", handleImportSystemSnapshot(o))
	mux.HandleFunc("GET /api/settings/export-token", handleGetExportToken(o))
	mux.HandleFunc("POST /api/settings/export-token", handleSaveExportToken(o))
	mux.HandleFunc("GET /api/settings/quick-token", handleGetQuickToken(o))
	mux.HandleFunc("POST /api/settings/quick-token", handleSaveQuickToken(o))
	mux.HandleFunc("GET /api/quick/status", handleQuickStatus(o))
	mux.HandleFunc("POST /api/quick/mode", handleQuickModeSwitch(o))
	mux.HandleFunc("POST /api/quick/sub-refresh", handleQuickSubRefresh(o))
	mux.HandleFunc("GET /api/settings/rbac", handleListRBACUsers(o))
	mux.HandleFunc("POST /api/settings/rbac", handleCreateRBACUser(o))
	mux.HandleFunc("DELETE /api/settings/rbac/{username}", handleDeleteRBACUser(o))

	mux.HandleFunc("GET /api/settings/backup", func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadAutoBackupConfig(cfgDir)
		writeJSON(w, http.StatusOK, cfg)
	})

	mux.HandleFunc("POST /api/settings/backup", func(w http.ResponseWriter, r *http.Request) {
		var req AutoBackupConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的备份设置参数"})
			return
		}
		if req.Time == "" {
			req.Time = "03:00"
		}
		if req.Frequency == "" {
			req.Frequency = "daily"
		}
		if req.KeepCount <= 0 {
			req.KeepCount = 30
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		if err := saveAutoBackupConfig(cfgDir, req); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存自动备份配置失败: " + err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "配置文件自动备份策略已保存",
			"config":  req,
		})
	})
}
