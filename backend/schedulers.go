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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SubscriptionMeta stores parsed Subscription-Userinfo traffic & expiry stats plus last sync status.
type SubscriptionMeta struct {
	Tag          string `json:"tag"`
	URL          string `json:"url"`
	Upload       int64  `json:"upload"`       // bytes
	Download     int64  `json:"download"`     // bytes
	Total        int64  `json:"total"`        // bytes
	Expire       int64  `json:"expire"`       // unix timestamp
	NodeCount    int    `json:"nodeCount"`
	LastSyncAt   string `json:"lastSyncAt"`
	LastSyncErr  string `json:"lastSyncErr,omitempty"`
	AutoRefresh  bool   `json:"autoRefresh"`
	RefreshHours int    `json:"refreshHours"`
}

var (
	subMetaMu sync.RWMutex
	subMetas  = make(map[string]SubscriptionMeta)
)

func getSubMetaPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "subscription_meta.json")
}

func loadSubMetas(cfgDir string) map[string]SubscriptionMeta {
	subMetaMu.Lock()
	defer subMetaMu.Unlock()

	p := getSubMetaPath(cfgDir)
	if b, err := os.ReadFile(p); err == nil {
		var m map[string]SubscriptionMeta
		if json.Unmarshal(b, &m) == nil && m != nil {
			subMetas = m
		}
	}
	res := make(map[string]SubscriptionMeta, len(subMetas))
	for k, v := range subMetas {
		res[k] = v
	}
	return res
}

func saveSubMetas(cfgDir string) {
	subMetaMu.RLock()
	b, err := json.MarshalIndent(subMetas, "", "  ")
	subMetaMu.RUnlock()
	if err == nil {
		_ = atomicWriteFile(getSubMetaPath(cfgDir), b, 0600)
	}
}

// parseSubscriptionUserinfo parses standard "upload=123; download=456; total=789; expire=1799999999" header.
func parseSubscriptionUserinfo(header string) (upload, download, total, expire int64) {
	for _, part := range strings.Split(header, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			continue
		}
		switch k {
		case "upload":
			upload = n
		case "download":
			download = n
		case "total":
			total = n
		case "expire":
			expire = n
		}
	}
	return
}

func refreshSingleSubscription(ctx context.Context, cfgDir, activeConfigFile, tag, subURL string) SubscriptionMeta {
	meta := SubscriptionMeta{
		Tag:        tag,
		URL:        subURL,
		LastSyncAt: time.Now().Format("2006-01-02 15:04:05"),
	}

	subURL = strings.TrimSpace(subURL)
	if !strings.HasPrefix(subURL, "http://") && !strings.HasPrefix(subURL, "https://") {
		nodes, err := fetchSubscriptionNodes(ctx, tag, subURL, activeConfigFile)
		if err != nil {
			meta.LastSyncErr = err.Error()
		} else {
			meta.NodeCount = len(nodes)
		}
		subMetaMu.Lock()
		subMetas[tag] = meta
		subMetaMu.Unlock()
		saveSubMetas(cfgDir)
		return meta
	}

	if strings.Contains(subURL, "example.invalid") || strings.Contains(subURL, "example.com") {
		meta.LastSyncErr = "示例占位订阅地址，请替换为真实订阅链接"
		subMetaMu.Lock()
		subMetas[tag] = meta
		subMetaMu.Unlock()
		saveSubMetas(cfgDir)
		return meta
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if err != nil {
		meta.LastSyncErr = err.Error()
	} else {
		req.Header.Set("User-Agent", "clash-meta/v1.18.0 dae/2.1.2")
		client := &http.Client{Timeout: 10 * time.Second}
		resp, doErr := client.Do(req)
		if doErr != nil {
			meta.LastSyncErr = "连接失败: " + doErr.Error()
		} else {
			bodyBytes, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				meta.LastSyncErr = fmt.Sprintf("HTTP %d", resp.StatusCode)
			} else {
				if ui := resp.Header.Get("Subscription-Userinfo"); ui != "" {
					meta.Upload, meta.Download, meta.Total, meta.Expire = parseSubscriptionUserinfo(ui)
				}
				rawStr := string(bodyBytes)
				if dec, decErr := base64DecodeString(rawStr); decErr == nil && len(dec) > 0 {
					rawStr = string(dec)
				}
				cnt := 0
				for _, l := range strings.Split(rawStr, "\n") {
					l = strings.TrimSpace(l)
					if l != "" && !strings.HasPrefix(l, "#") && strings.Contains(l, "://") {
						cnt++
					}
				}
				meta.NodeCount = cnt
			}
		}
	}

	subMetaMu.Lock()
	subMetas[tag] = meta
	subMetaMu.Unlock()
	saveSubMetas(cfgDir)
	return meta
}

func handleGetSubscriptionsMeta(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		metas := loadSubMetas(cfgDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"metas": metas,
		})
	}
}

func handleRefreshSubscriptions(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tag string `json:"tag"` // empty means refresh all
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		cfgDir := filepath.Dir(o.DaeConfig)

		var results []SubscriptionMeta
		var wg sync.WaitGroup
		var mu sync.Mutex
		for _, s := range model.Subscriptions {
			if req.Tag != "" && s.Tag != req.Tag {
				continue
			}
			wg.Add(1)
			go func(sub ConfigSubItem) {
				defer wg.Done()
				m := refreshSingleSubscription(r.Context(), cfgDir, o.DaeConfig, sub.Tag, sub.URL)
				mu.Lock()
				results = append(results, m)
				mu.Unlock()
			}(s)
		}
		wg.Wait()

		// Trigger dae reload if any subscription refreshed without error
		anyOK := false
		for _, m := range results {
			if m.LastSyncErr == "" && m.NodeCount > 0 {
				anyOK = true
				break
			}
		}
		if anyOK {
			ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			_ = exec.CommandContext(ctx, "systemctl", "reload", o.DaeService).Run()
			cancel()
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"results": results,
			"metas":   loadSubMetas(cfgDir),
		})
	}
}

// startBackgroundSchedulers runs the real Auto-Backup scheduler and prunes backups to KeepCount.
func startBackgroundSchedulers(o Options) {
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()

		var lastBackupDate string
		for now := range ticker.C {
			cfgDir := filepath.Dir(o.DaeConfig)
			cfg := loadAutoBackupConfig(cfgDir)
			if !cfg.Enabled {
				continue
			}

			hhmm := now.Format("15:04")
			todayKey := now.Format("2006-01-02")
			if hhmm != cfg.Time || lastBackupDate == todayKey {
				continue
			}

			shouldRun := false
			switch cfg.Frequency {
			case "daily":
				shouldRun = true
			case "weekly":
				wd := int(now.Weekday())
				if wd == 0 {
					wd = 7 // Sunday = 7
				}
				if wd == cfg.DayOfWeek {
					shouldRun = true
				}
			case "monthly":
				if now.Day() == cfg.DayOfMonth {
					shouldRun = true
				}
			}

			if !shouldRun {
				continue
			}

			lastBackupDate = todayKey
			dst, err := createBackupFile(o.DaeConfig, o.BackupDir, "scheduled")
			if err != nil {
				log.Printf("[AutoBackup] failed: %v", err)
				cfg.LastRunAt = now.Format("2006-01-02 15:04:05")
				cfg.LastStatus = "失败: " + err.Error()
				_ = saveAutoBackupConfig(cfgDir, cfg)
				continue
			}

			pruneOldBackups(o.BackupDir, cfg.KeepCount)
			cfg.LastRunAt = now.Format("2006-01-02 15:04:05")
			cfg.LastStatus = "成功 (" + filepath.Base(dst) + ")"
			_ = saveAutoBackupConfig(cfgDir, cfg)
			log.Printf("[AutoBackup] created %s (keep=%d)", dst, cfg.KeepCount)
		}
	}()
}

func pruneOldBackups(backupDir string, keepCount int) {
	if keepCount <= 0 {
		return
	}
	items, err := listBackups(backupDir)
	if err != nil || len(items) <= keepCount {
		return
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].ModTime.After(items[j].ModTime)
	})
	for _, old := range items[keepCount:] {
		_ = os.Remove(filepath.Join(backupDir, old.Name))
	}
}
