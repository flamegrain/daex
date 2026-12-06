package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func registerConfigRoutes(mux *http.ServeMux, o Options) {
	// 3. Config files list and profiles management
	mux.HandleFunc("GET /api/configs", func(w http.ResponseWriter, r *http.Request) {
		profiles, err := listConfigProfiles(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"configs":       profiles,
			"currentActive": getActiveProfile(o.DaeConfig),
		})
	})

	mux.HandleFunc("POST /api/subscription/nodes", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tag string `json:"tag"`
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.URL == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "url is required"})
			return
		}

		nodes, err := fetchSubscriptionNodes(r.Context(), req.Tag, req.URL, o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"tag":   req.Tag,
			"url":   req.URL,
			"nodes": nodes,
		})
	})

	mux.HandleFunc("GET /api/subscriptions/meta", handleGetSubscriptionsMeta(o))
	mux.HandleFunc("POST /api/subscriptions/refresh", handleRefreshSubscriptions(o))
	mux.HandleFunc("GET /api/settings/subscriptions", handleGetSubFetchSettings(o))
	mux.HandleFunc("POST /api/settings/subscriptions", handleSaveSubFetchSettings(o))
	mux.HandleFunc("POST /api/subscriptions/auto-refresh-now", handleSafeSubAutoRefreshNow(o))

	mux.HandleFunc("GET /api/routing/mode", handleGetRoutingMode(o))
	mux.HandleFunc("POST /api/routing/mode", handleSwitchRoutingMode(o))

	mux.HandleFunc("GET /api/devices/aliases", handleGetLANDeviceAliases(o))
	mux.HandleFunc("POST /api/devices/aliases", handleSaveLANDeviceAlias(o))
	mux.HandleFunc("GET /api/devices/policies", handleGetDevicePolicies(o))
	mux.HandleFunc("POST /api/devices/policies", handleSaveDevicePolicy(o))
	mux.HandleFunc("DELETE /api/devices/{key}", handleDeleteDevice(o))

	mux.HandleFunc("POST /api/config/export-format", handleExportConfigFormat(o))
	mux.HandleFunc("GET /api/sub/export", handlePublicSubExport(o))

	mux.HandleFunc("POST /api/routing/lint", handleLintRoutingRules(o))
	mux.HandleFunc("POST /api/routing/lint/fix", handleLintFixRoutingRules(o))
	mux.HandleFunc("GET /api/routing/providers", handleGetRuleProviders(o))
	mux.HandleFunc("POST /api/routing/providers", handleSaveRuleProvider(o))
	mux.HandleFunc("DELETE /api/routing/providers/{id}", handleDeleteRuleProvider(o))
	mux.HandleFunc("POST /api/routing/providers/sync", handleSyncRuleProviders(o))

	mux.HandleFunc("GET /api/routing/schedules", handleGetRoutingSchedules(o))
	mux.HandleFunc("POST /api/routing/schedules", handleSaveRoutingSchedule(o))
	mux.HandleFunc("DELETE /api/routing/schedules/{id}", handleDeleteRoutingSchedule(o))
	mux.HandleFunc("GET /api/config/mixin", handleGetGlobalMixin(o))
	mux.HandleFunc("POST /api/config/mixin", handleSaveGlobalMixin(o))
	mux.HandleFunc("POST /api/config/mixin/apply", handleApplyGlobalMixin(o))

	mux.HandleFunc("GET /api/conntrack", handleGetConntrack(o))
	mux.HandleFunc("POST /api/conntrack/kill", handleKillConntrack(o))
	mux.HandleFunc("POST /api/nodes/parse-uri", handleParseNodeURI())
	mux.HandleFunc("POST /api/nodes/update-uri", handleUpdateNodeParams(o))
	mux.HandleFunc("POST /api/groups/board", handleSaveGroupBoard(o))

	mux.HandleFunc("GET /api/config/rollback-status", handleGetRollbackStatus())
	mux.HandleFunc("POST /api/config/confirm-apply", handleConfirmApply())
	mux.HandleFunc("POST /api/config/cancel-apply", handleCancelApplyRollback(o))
	mux.HandleFunc("POST /api/config/emergency-direct", handleEmergencyDirect(o))

	mux.HandleFunc("GET /api/connections/recent", handleGetConnectionsAudit(o))
	mux.HandleFunc("GET /api/connections/stream", handleStreamConnectionsAudit(o))
	mux.HandleFunc("GET /api/connections/devices", handleGetLANDevices(o))
	mux.HandleFunc("POST /api/connections/quick-rule", handleQuickAddRoutingRule(o))

	mux.HandleFunc("POST /api/configs/activate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name      string `json:"name"`
			SafeApply bool   `json:"safeApply"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "name is required"})
			return
		}
		req.Name = filepath.Base(strings.TrimSpace(req.Name))
		targetPath := resolveProfilePath(o.DaeConfig, req.Name)
		if _, err := os.Stat(targetPath); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "config file not found: " + req.Name})
			return
		}

		b, err := os.ReadFile(targetPath)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "cannot read target config: " + err.Error()})
			return
		}
		if mixin := loadGlobalMixin(filepath.Dir(o.DaeConfig)); mixin.Enabled && mixin.AutoApplyOnActivate {
			m := parseDaeConfigToModel(string(b))
			b = []byte(serializeModelToDae(applyGlobalMixinToModel(m, mixin)))
		}
		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, string(b))
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "target config failed dae validation", "details": msg})
			return
		}

		configWriteMu.Lock()
		oldActive := getActiveProfile(o.DaeConfig)
		if oldActive != "" && oldActive != req.Name {
			oldPath := resolveProfilePath(o.DaeConfig, oldActive)
			if currContent, err := os.ReadFile(o.DaeConfig); err == nil {
				_ = atomicWriteFile(oldPath, currContent, 0600)
			}
		}

		backupPath, _ := createBackupFile(o.DaeConfig, o.BackupDir, "pre-switch")

		if err := atomicWriteFile(o.DaeConfig, b, 0600); err != nil {
			configWriteMu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to overwrite active config: " + err.Error()})
			return
		}

		if err := setActiveProfile(o.DaeConfig, req.Name); err != nil {
			log.Printf("failed to set active profile: %v", err)
		}
		configWriteMu.Unlock()

		reloaded := false
		var reloadMsg string
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "systemctl", "reload", o.DaeService).CombinedOutput()
		if err != nil {
			reloadMsg = fmt.Sprintf("reload failed: %s", strings.TrimSpace(string(out)))
		} else {
			reloaded = true
		}

		var rollbackResp map[string]any
		if req.SafeApply && backupPath != "" {
			rb := startSafeApplyRollback(o, backupPath)
			rollbackResp = map[string]any{
				"active":       true,
				"rollbackId":   rb.ID,
				"remainingSec": 30,
				"backupFile":   rb.BackupFile,
			}
		}

		freshProfiles, _ := listConfigProfiles(o.DaeConfig)

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"currentActive": req.Name,
			"configs":       freshProfiles,
			"message":       fmt.Sprintf("已成功切换并生效配置 [%s]", req.Name),
			"reloaded":      reloaded,
			"reloadMsg":     reloadMsg,
			"rollback":      rollbackResp,
		})
	})

	mux.HandleFunc("POST /api/configs/create", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name    string `json:"name"`
			Note    string `json:"note"`
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "name is required"})
			return
		}
		name := strings.TrimSpace(req.Name)
		if !strings.HasSuffix(name, ".dae") {
			name += ".dae"
		}
		targetPath := resolveProfilePath(o.DaeConfig, name)

		content := req.Content
		if strings.TrimSpace(content) == "" {
			noteLine := ""
			if strings.TrimSpace(req.Note) != "" {
				noteLine = fmt.Sprintf("# note: %s\n", strings.TrimSpace(req.Note))
			}
			content = noteLine + defaultBlankDaeConfig
		} else if strings.TrimSpace(req.Note) != "" && !strings.Contains(content, "# note:") {
			content = fmt.Sprintf("# note: %s\n%s", strings.TrimSpace(req.Note), content)
		}

		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, content)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "initial content failed dae validation", "details": msg})
			return
		}

		if err := os.WriteFile(targetPath, []byte(content), 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to create config file: " + err.Error()})
			return
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"name": filepath.Base(targetPath),
		})
	})

	mux.HandleFunc("DELETE /api/configs/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.PathValue("name"))
		if name == filepath.Base(o.DaeConfig) || name == getActiveProfile(o.DaeConfig) {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "禁止删除当前生效中的配置文件"})
			return
		}
		targetPath := resolveProfilePath(o.DaeConfig, name)
		if err := os.Remove(targetPath); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		_ = os.Remove(getProfileErrorFile(o.DaeConfig, name))
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	// 4. Config reading, saving, and validation
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		targetFile := o.DaeConfig
		targetName := getActiveProfile(o.DaeConfig)
		if qName := r.URL.Query().Get("name"); qName != "" {
			targetFile = resolveProfilePath(o.DaeConfig, qName)
			targetName = filepath.Base(qName)
		}

		b, err := os.ReadFile(targetFile)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		fi, _ := os.Stat(targetFile)
		modTime := time.Time{}
		if fi != nil {
			modTime = fi.ModTime()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"path":     targetFile,
			"name":     targetName,
			"isActive": targetName == getActiveProfile(o.DaeConfig),
			"content":  string(b),
			"modTime":  modTime,
		})
	})

	mux.HandleFunc("GET /api/config/model", func(w http.ResponseWriter, r *http.Request) {
		targetFile := o.DaeConfig
		if qName := r.URL.Query().Get("name"); qName != "" {
			targetFile = resolveProfilePath(o.DaeConfig, qName)
		}
		b, err := os.ReadFile(targetFile)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		writeJSON(w, http.StatusOK, model)
	})

	mux.HandleFunc("POST /api/config/serialize", func(w http.ResponseWriter, r *http.Request) {
		var model DaeConfigModel
		if err := json.NewDecoder(r.Body).Decode(&model); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid model JSON: " + err.Error()})
			return
		}
		raw := serializeModelToDae(model)
		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, raw)
		writeJSON(w, http.StatusOK, map[string]any{
			"raw":     raw,
			"valid":   valid,
			"message": msg,
		})
	})

	mux.HandleFunc("POST /api/config/validate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Content string `json:"content"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
			return
		}
		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, req.Content)
		writeJSON(w, http.StatusOK, map[string]any{
			"valid":   valid,
			"message": msg,
		})
	})

	mux.HandleFunc("POST /api/config", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name         string `json:"name"`
			Content      string `json:"content"`
			AutoBackup   bool   `json:"autoBackup"`
			ReloadConfig bool   `json:"reloadConfig"`
			SafeApply    bool   `json:"safeApply"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
			return
		}

		targetFile := o.DaeConfig
		if req.Name != "" {
			targetFile = resolveProfilePath(o.DaeConfig, req.Name)
		} else if qName := r.URL.Query().Get("name"); qName != "" {
			targetFile = resolveProfilePath(o.DaeConfig, qName)
		}

		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, req.Content)
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":   "configuration validation failed",
				"details": msg,
			})
			return
		}

		var backupPath string
		if req.AutoBackup || req.SafeApply {
			bp, err := createBackupFile(targetFile, o.BackupDir, "auto")
			if err != nil {
				log.Printf("failed to create auto backup: %v", err)
			} else {
				backupPath = bp
			}
		}

		configWriteMu.Lock()
		if err := atomicWriteFile(targetFile, []byte(req.Content), 0600); err != nil {
			configWriteMu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to replace config: " + err.Error()})
			return
		}

		targetBase := filepath.Base(targetFile)
		activeName := getActiveProfile(o.DaeConfig)
		isActive := (targetBase == activeName || targetFile == o.DaeConfig)
		if isActive && targetFile != o.DaeConfig {
			_ = atomicWriteFile(o.DaeConfig, []byte(req.Content), 0600)
		}
		if targetFile == o.DaeConfig && activeName != "" {
			subPath := resolveProfilePath(o.DaeConfig, activeName)
			if subPath != o.DaeConfig {
				_ = atomicWriteFile(subPath, []byte(req.Content), 0600)
			}
		}
		configWriteMu.Unlock()

		reloaded := false
		var reloadMsg string
		if req.ReloadConfig && isActive {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, "systemctl", "reload", o.DaeService).CombinedOutput()
			if err != nil {
				reloadMsg = fmt.Sprintf("reload failed: %s", strings.TrimSpace(string(out)))
			} else {
				reloaded = true
			}
		}

		var rollbackResp map[string]any
		if req.SafeApply && isActive && backupPath != "" {
			rb := startSafeApplyRollback(o, backupPath)
			rollbackResp = map[string]any{
				"active":       true,
				"rollbackId":   rb.ID,
				"remainingSec": 30,
				"backupFile":   rb.BackupFile,
			}
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"message":   "saved successfully",
			"reloaded":  reloaded,
			"reloadMsg": reloadMsg,
			"rollback":  rollbackResp,
		})
	})

	// 4. Export / Download config
	mux.HandleFunc("GET /api/config/export", func(w http.ResponseWriter, r *http.Request) {
		targetFile := o.DaeConfig
		filename := filepath.Base(o.DaeConfig)
		if qName := r.URL.Query().Get("name"); qName != "" {
			targetFile = resolveProfilePath(o.DaeConfig, qName)
			filename = filepath.Base(qName)
		}
		b, err := os.ReadFile(targetFile)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(b)
	})

	mux.HandleFunc("GET /api/configs/{name}/download", func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Base(r.PathValue("name"))
		targetPath := resolveProfilePath(o.DaeConfig, name)
		b, err := os.ReadFile(targetPath)
		if err != nil {
			http.Error(w, "File not found: "+err.Error(), http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(b)
	})

	// 5. Import config (editor buffer)
	mux.HandleFunc("POST /api/config/import", func(w http.ResponseWriter, r *http.Request) {
		var content []byte
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			file, _, err := r.FormFile("file")
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read uploaded file: " + err.Error()})
				return
			}
			defer file.Close()
			content, err = io.ReadAll(file)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read file content: " + err.Error()})
				return
			}
		} else {
			var err error
			content, err = io.ReadAll(r.Body)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read body"})
				return
			}
		}

		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, string(content))
		writeJSON(w, http.StatusOK, map[string]any{
			"valid":   valid,
			"message": msg,
			"content": string(content),
		})
	})

	// 5.1 Import profile file into configs/
	mux.HandleFunc("POST /api/configs/import", func(w http.ResponseWriter, r *http.Request) {
		var filename string
		var content []byte

		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			file, header, err := r.FormFile("file")
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read uploaded file: " + err.Error()})
				return
			}
			defer file.Close()
			filename = header.Filename
			content, err = io.ReadAll(file)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "failed to read file content: " + err.Error()})
				return
			}
		} else {
			var req struct {
				Name    string `json:"name"`
				Content string `json:"content"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json: " + err.Error()})
				return
			}
			filename = req.Name
			content = []byte(req.Content)
		}

		origName := filepath.Base(strings.TrimSpace(filename))
		detectedFmt := DetectProxyConfigFormat(string(content), origName)
		convertedFrom := ""
		if detectedFmt != "dae" && detectedFmt != "unknown" {
			if conv, convErr := ConvertProxyConfig(r.Context(), string(content), origName, detectedFmt, o.DaeConfig, o.DaeBin); convErr == nil && conv.OK {
				content = []byte(conv.Content)
				convertedFrom = conv.FormatLabel
				if origName == "" || origName == "." {
					origName = conv.SuggestedName
				} else {
					origName = strings.TrimSuffix(origName, filepath.Ext(origName)) + ".dae"
				}
			}
		}

		filename = origName
		if filename == "" || filename == "." {
			filename = fmt.Sprintf("import-%s.dae", time.Now().Format("20060102-150405"))
		}
		if !strings.HasSuffix(filename, ".dae") {
			filename += ".dae"
		}

		targetPath := resolveProfilePath(o.DaeConfig, filename)
		if err := atomicWriteFile(targetPath, content, 0600); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to save imported file: " + err.Error()})
			return
		}

		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, string(content))
		setProfileValidationStatus(o.DaeConfig, filename, valid, msg)

		freshProfiles, _ := listConfigProfiles(o.DaeConfig)

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"name":          filename,
			"valid":         valid,
			"errorMsg":      msg,
			"convertedFrom": convertedFrom,
			"configs":       freshProfiles,
			"message": func() string {
				if valid {
					return fmt.Sprintf("配置文件 [%s] 导入成功并通过语法校验", filename)
				}
				return fmt.Sprintf("配置文件 [%s] 导入完成，但未能通过语法校验", filename)
			}(),
		})
	})

	// 5.2 Universal Proxy Config Auto-Converter (Preview & Save)
	mux.HandleFunc("POST /api/configs/import/convert", handleConvertProxyConfig(o))
	mux.HandleFunc("POST /api/configs/import/save", handleSaveConvertedConfig(o))

	// 6. Backups management
	mux.HandleFunc("GET /api/backups", func(w http.ResponseWriter, r *http.Request) {
		items, err := listBackups(o.BackupDir)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"backups": items, "dir": o.BackupDir})
	})

	mux.HandleFunc("POST /api/backups", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Label string `json:"label"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		backupFile, err := createBackupFile(o.DaeConfig, o.BackupDir, req.Label)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"file": filepath.Base(backupFile),
		})
	})

	mux.HandleFunc("POST /api/backups/restore", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "name is required"})
			return
		}
		name := filepath.Base(req.Name)
		if name == "" || name == "." || name == "/" || name != req.Name || !strings.HasSuffix(name, ".dae") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid backup file name"})
			return
		}
		target := filepath.Join(o.BackupDir, name)
		b, err := os.ReadFile(target)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "backup file not found"})
			return
		}

		valid, msg := validateDaeConfig(r.Context(), o.DaeBin, string(b))
		if !valid {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "backup file failed dae validation", "details": msg})
			return
		}

		configWriteMu.Lock()
		_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "pre-restore")

		if err := atomicWriteFile(o.DaeConfig, b, 0600); err != nil {
			configWriteMu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "failed to restore config: " + err.Error()})
			return
		}
		configWriteMu.Unlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "backup restored successfully",
		})
	})

	mux.HandleFunc("DELETE /api/backups/{name}", func(w http.ResponseWriter, r *http.Request) {
		rawName := r.PathValue("name")
		name := filepath.Base(rawName)
		if name == "" || name == "." || name == "/" || name != rawName || !strings.HasSuffix(name, ".dae") {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid backup file name"})
			return
		}
		target := filepath.Join(o.BackupDir, name)
		if err := os.Remove(target); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /api/backups/{name}/content", handleGetBackupContent(o))
	mux.HandleFunc("GET /api/backups/{name}/download", func(w http.ResponseWriter, r *http.Request) {
		rawName := r.PathValue("name")
		name := filepath.Base(rawName)
		if name == "" || name == "." || name == "/" || name != rawName || !strings.HasSuffix(name, ".dae") {
			http.Error(w, "invalid backup file name", http.StatusBadRequest)
			return
		}
		target := filepath.Join(o.BackupDir, name)
		b, err := os.ReadFile(target)
		if err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(b)
	})

	// 6.1 Logs management
	mux.HandleFunc("GET /api/logs", handleGetLogs(o))
	mux.HandleFunc("GET /api/logs/stream", handleStreamLogs(o))
	mux.HandleFunc("GET /api/logs/download", handleDownloadLogs(o))
	mux.HandleFunc("POST /api/logs/backup", handleCreateLogBackup(o))
	mux.HandleFunc("GET /api/logs/backups", handleListLogBackups(o))
	mux.HandleFunc("GET /api/logs/backups/{name}/download", handleDownloadLogBackup(o))
	mux.HandleFunc("DELETE /api/logs/backups/{name}", handleDeleteLogBackup(o))
}
