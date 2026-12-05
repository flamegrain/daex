package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type PendingRollback struct {
	ID           string    `json:"rollbackId"`
	BackupFile   string    `json:"backupFile"`
	TargetConfig string    `json:"targetConfig"`
	Deadline     time.Time `json:"deadline"`
	Timer        *time.Timer `json:"-"`
}

var (
	safeApplyMu     sync.Mutex
	activeRollback  *PendingRollback
)

// startSafeApplyRollback schedules an automatic rollback after 30 seconds unless confirmed by the browser.
func startSafeApplyRollback(o Options, backupFile string) *PendingRollback {
	safeApplyMu.Lock()
	defer safeApplyMu.Unlock()

	if activeRollback != nil && activeRollback.Timer != nil {
		activeRollback.Timer.Stop()
	}

	id := generateRandomHex(8)
	deadline := time.Now().Add(30 * time.Second)
	rb := &PendingRollback{
		ID:           id,
		BackupFile:   backupFile,
		TargetConfig: o.DaeConfig,
		Deadline:     deadline,
	}

	rb.Timer = time.AfterFunc(30*time.Second, func() {
		safeApplyMu.Lock()
		if activeRollback == nil || activeRollback.ID != id {
			safeApplyMu.Unlock()
			return
		}
		bFile := activeRollback.BackupFile
		target := activeRollback.TargetConfig
		activeRollback = nil
		safeApplyMu.Unlock()

		log.Printf("[SafeApply] 30s confirmation expired (id=%s), rolling back %s from %s", id, target, bFile)
		configWriteMu.Lock()
		data, err := os.ReadFile(bFile)
		if err != nil {
			configWriteMu.Unlock()
			log.Printf("[SafeApply] ERROR reading rollback backup %s: %v", bFile, err)
			return
		}
		if wErr := atomicWriteFile(target, data, 0600); wErr != nil {
			configWriteMu.Unlock()
			log.Printf("[SafeApply] ERROR writing rollback config %s: %v", target, wErr)
			return
		}
		configWriteMu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if rErr := reloadOrRestartDae(ctx, o.DaeService); rErr != nil {
			log.Printf("[SafeApply] ERROR reloading/restarting %s after rollback: %v", o.DaeService, rErr)
		} else {
			log.Printf("[SafeApply] rollback applied and %s reloaded successfully", o.DaeService)
		}
		cfgDir := filepath.Dir(target)
		recordAudit(cfgDir, "system", "local", "safe_apply.rollback", fmt.Sprintf("Auto-rolled back %s from %s after 30s timeout", filepath.Base(target), filepath.Base(bFile)), "ok")
		emitAlert(cfgDir, "rollback", "safe_apply_rollback",
			"触发 30 秒防断网自动回滚",
			fmt.Sprintf("配置 %s 在 30 秒内未收到浏览器确认，系统已自动从备份 %s 恢复并重载 %s。", filepath.Base(target), filepath.Base(bFile), o.DaeService))
	})

	activeRollback = rb
	return rb
}

func handleGetRollbackStatus() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		safeApplyMu.Lock()
		defer safeApplyMu.Unlock()

		if activeRollback == nil {
			writeJSON(w, http.StatusOK, map[string]any{"pending": false})
			return
		}
		rem := int(time.Until(activeRollback.Deadline).Seconds())
		if rem < 0 {
			rem = 0
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"pending":          true,
			"rollbackId":       activeRollback.ID,
			"remainingSeconds": rem,
			"deadline":         activeRollback.Deadline.Unix(),
		})
	}
}

func handleConfirmApply() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			RollbackID string `json:"rollbackId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		safeApplyMu.Lock()
		defer safeApplyMu.Unlock()

		if activeRollback == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "配置已确认生效"})
			return
		}
		if req.RollbackID != "" && activeRollback.ID != req.RollbackID {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "rollbackId 不匹配"})
			return
		}
		if activeRollback.Timer != nil {
			activeRollback.Timer.Stop()
		}
		activeRollback = nil
		log.Printf("[SafeApply] configuration confirmed by user, rollback timer cancelled")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "新配置已确认保留，自动回滚倒计时已解除",
		})
	}
}

func handleCancelApplyRollback(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		safeApplyMu.Lock()
		rb := activeRollback
		if rb != nil && rb.Timer != nil {
			rb.Timer.Stop()
		}
		activeRollback = nil
		safeApplyMu.Unlock()

		if rb == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "当前无待回滚的配置"})
			return
		}

		configWriteMu.Lock()
		data, err := os.ReadFile(rb.BackupFile)
		if err != nil {
			configWriteMu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取回滚备份失败: " + err.Error()})
			return
		}
		if err := atomicWriteFile(rb.TargetConfig, data, 0600); err != nil {
			configWriteMu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "写入回滚配置失败: " + err.Error()})
			return
		}
		configWriteMu.Unlock()

		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		if rErr := reloadOrRestartDae(ctx, o.DaeService); rErr != nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"warning": rErr.Error(),
				"message": "已回滚配置文件，但重载 dae 服务失败: " + rErr.Error(),
			})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已立即回滚至修改前的稳定配置并重载 dae 服务",
		})
	}
}

// handleEmergencyDirect switches the active config's routing fallback to direct and ensures daex must_direct,
// preventing fresh-install DNS/network lockouts when no working proxy nodes are configured yet.
func handleEmergencyDirect(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "读取配置文件失败: " + err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))

		hasDaexRule := false
		hasFallback := false
		for i := range model.RoutingRules {
			if strings.Contains(model.RoutingRules[i].Condition, "daex") {
				hasDaexRule = true
			}
			if model.RoutingRules[i].Condition == "fallback" {
				model.RoutingRules[i].Target = "direct"
				hasFallback = true
			}
		}
		if !hasDaexRule {
			model.RoutingRules = append([]ConfigRouteRule{
				{Condition: "pname(NetworkManager, systemd-resolved, dnsmasq, daex)", Target: "must_direct"},
			}, model.RoutingRules...)
		}
		if !hasFallback {
			model.RoutingRules = append(model.RoutingRules, ConfigRouteRule{Condition: "fallback", Target: "direct"})
		}

		// Also ensure DNS fallback uses domestic alidns so host never loses DNS without proxy nodes
		if len(model.Dns.Upstreams) > 0 {
			for _, u := range model.Dns.Upstreams {
				if strings.Contains(strings.ToLower(u.Tag), "ali") || strings.Contains(u.Address, "223.5.5.5") {
					model.Dns.Fallback = u.Tag
					break
				}
			}
		}

		newContent := serializeModelToDae(model)
		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, newContent)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "安全直连配置校验失败", "details": msg})
			return
		}

		configWriteMu.Lock()
		_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "pre-emergency-direct")
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0600); err != nil {
			configWriteMu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "写入配置失败: " + err.Error()})
			return
		}
		configWriteMu.Unlock()

		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		reloadMsg := "dae 服务已重载生效"
		if reloadErr := reloadOrRestartDae(ctx, o.DaeService); reloadErr != nil {
			reloadMsg = fmt.Sprintf("配置已保存，但重载提示: %v", reloadErr)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已切换至「安全直连模式」(DNS 与兜底出口均已放行直连)，" + reloadMsg,
		})
	}
}
