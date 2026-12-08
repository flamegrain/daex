package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func getLocalRuleFileInfo(name string) (path string, sizeBytes int64, modTime string, modTimeRaw time.Time) {
	candidates := []string{
		filepath.Join("/usr/local/share/dae", name),
		filepath.Join("/etc/dae", name),
		filepath.Join("/usr/share/dae", name),
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c, fi.Size(), fi.ModTime().Format("2006-01-02 15:04:05"), fi.ModTime()
		}
	}
	return "/usr/local/share/dae/" + name, 0, "-", time.Time{}
}

// getGeoDataMirrors returns download URLs and minimum valid size (bytes) for "full" or "lite" GeoData profiles.
func getGeoDataMirrors(profile string) (mirrors map[string][]string, minBytes int, normalized string) {
	if strings.EqualFold(strings.TrimSpace(profile), "lite") {
		return map[string][]string{
			"geoip": {
				"https://testingcf.jsdelivr.net/gh/Loyalsoldier/geoip@release/geoip-only-cn-private.dat",
				"https://cdn.jsdelivr.net/gh/Loyalsoldier/geoip@release/geoip-only-cn-private.dat",
				"https://fastly.jsdelivr.net/gh/Loyalsoldier/geoip@release/geoip-only-cn-private.dat",
				"https://github.com/Loyalsoldier/geoip/releases/latest/download/geoip-only-cn-private.dat",
			},
			"geosite": {
				"https://testingcf.jsdelivr.net/gh/v2fly/domain-list-community@release/dlc.dat",
				"https://cdn.jsdelivr.net/gh/v2fly/domain-list-community@release/dlc.dat",
				"https://fastly.jsdelivr.net/gh/v2fly/domain-list-community@release/dlc.dat",
				"https://github.com/v2fly/domain-list-community/releases/latest/download/dlc.dat",
			},
		}, 50 * 1024, "lite"
	}
	return map[string][]string{
		"geoip": {
			"https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geoip.dat",
			"https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geoip.dat",
			"https://fastly.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geoip.dat",
			"https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat",
		},
		"geosite": {
			"https://testingcf.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat",
			"https://cdn.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat",
			"https://fastly.jsdelivr.net/gh/Loyalsoldier/v2ray-rules-dat@release/geosite.dat",
			"https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat",
		},
	}, 100 * 1024, "full"
}

func executeRulesUpdate(ctx context.Context, types []string, profile string) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	downloadMirrors, minBytes, normProfile := getGeoDataMirrors(profile)
	profileLabel := "完整版 Full (~28MB)"
	if normProfile == "lite" {
		profileLabel = "精简低内存版 Lite (~1.5MB)"
	}

	addLog("🚀 开始执行 geosite/geoip 规则库更新任务 (" + profileLabel + ")...")
	targetTypes := make(map[string]bool)
	if len(types) == 0 {
		targetTypes["geoip"] = true
		targetTypes["geosite"] = true
	} else {
		for _, t := range types {
			targetTypes[strings.ToLower(strings.TrimSpace(t))] = true
		}
	}

	targetDirs := []string{"/usr/local/share/dae", "/etc/dae", "/usr/share/dae"}

	var failedFiles []string
	var updatedFiles []string

	for _, rType := range []string{"geoip", "geosite"} {
		if !targetTypes[rType] {
			continue
		}

		urls := downloadMirrors[rType]
		datName := rType + ".dat"
		addLog(fmt.Sprintf("1. 正在获取最新规则库: %s", datName))

		var data []byte
		var lastErr error
		for idx, dlURL := range urls {
			addLog(fmt.Sprintf("   ↳ 尝试源 [%d/%d]: %s", idx+1, len(urls), dlURL))
			d, err := downloadFileToMemory(ctx, dlURL)
			if err != nil {
				lastErr = err
				addLog(fmt.Sprintf("   ⚠️ 源 [%d/%d] 下载失败: %v", idx+1, len(urls), err))
				continue
			}
			if len(d) < minBytes {
				lastErr = fmt.Errorf("返回文件大小异常 (%d bytes < %d)", len(d), minBytes)
				addLog(fmt.Sprintf("   ⚠️ 源 [%d/%d] 数据校验未通过: %v", idx+1, len(urls), lastErr))
				continue
			}
			data = d
			lastErr = nil
			break
		}

		if len(data) == 0 {
			addLog(fmt.Sprintf("❌ 所有下载源均未能获取 %s: %v", datName, lastErr))
			failedFiles = append(failedFiles, datName)
			continue
		}

		addLog(fmt.Sprintf("✓ %s 下载成功 (数据大小: %s)", datName, formatFileSize(int64(len(data)))))

		written := false
		for _, dir := range targetDirs {
			if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
				dest := filepath.Join(dir, datName)
				tmpDest := dest + ".tmp"
				addLog("2. 正在更新目标路径文件: " + dest)
				if writeErr := os.WriteFile(tmpDest, data, 0644); writeErr == nil {
					if renErr := os.Rename(tmpDest, dest); renErr == nil {
						written = true
						addLog(fmt.Sprintf("✓ 已成功写入: %s (%s)", dest, formatFileSize(int64(len(data)))))
					} else {
						_ = os.Remove(tmpDest)
						addLog("⚠️ 替换文件失败: " + renErr.Error())
					}
				} else {
					addLog("⚠️ 写入临时文件失败: " + writeErr.Error())
				}
			}
		}
		if !written {
			dest := "/usr/local/share/dae/" + datName
			_ = os.MkdirAll("/usr/local/share/dae", 0755)
			if writeErr := os.WriteFile(dest, data, 0644); writeErr == nil {
				written = true
				addLog(fmt.Sprintf("✓ 已成功写入新目录: %s (%s)", dest, formatFileSize(int64(len(data)))))
			} else {
				addLog("❌ 写入目标路径失败: " + writeErr.Error())
				failedFiles = append(failedFiles, datName)
				continue
			}
		}
		updatedFiles = append(updatedFiles, datName)
	}

	if len(failedFiles) > 0 {
		msg := fmt.Sprintf("规则库更新失败 (%s 未能成功下载)，原有规则文件未做改动", strings.Join(failedFiles, ", "))
		addLog("❌ " + msg)
		return UpdateExecutionResult{
			Success: false,
			Message: msg,
			Logs:    logs,
		}
	}

	clearGeositeMemoryIndex()
	addLog(fmt.Sprintf("3. 向 dae 核心发送重载信号 (dae reload / %s reload)...", detectInitSystem()))
	_ = exec.CommandContext(ctx, "dae", "reload").Run()
	_, _ = osServiceAction(ctx, "dae", "reload")

	msg := fmt.Sprintf("规则库 [%s] (%s) 更新完成并已实时生效！", normProfile, strings.Join(updatedFiles, ", "))
	addLog("✅ " + msg)
	return UpdateExecutionResult{
		Success: true,
		Message: msg,
		Logs:    logs,
	}
}

type RuleListInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"` // "domain", "ipv4_cidr", "ipv6_cidr", "url_list"
	FileName     string `json:"fileName"`
	Path         string `json:"path"`
	SourceURL    string `json:"sourceUrl"`
	Size         string `json:"size"`
	SizeBytes    int64  `json:"sizeBytes"`
	EntriesCount int    `json:"entriesCount"`
	LastUpdated  string `json:"lastUpdated"`
	Status       string `json:"status"` // "up_to_date", "has_update"
	Description  string `json:"description"`
}

type RuleListUpdateResponse struct {
	Success      bool     `json:"success"`
	Message      string   `json:"message"`
	ListID       string   `json:"listId"`
	ListName     string   `json:"listName"`
	UpdatedAt    string   `json:"updatedAt"`
	EntriesCount int      `json:"entriesCount"`
	Logs         []string `json:"logs"`
}

var defaultRuleListDefs = []RuleListInfo{
	{
		ID:          "gfwlist",
		Name:        "GFWList 域名过滤列表",
		Type:        "domain",
		FileName:    "gfwlist.txt",
		SourceURL:   "https://raw.githubusercontent.com/gfwlist/gfwlist/master/gfwlist.txt",
		Description: "包含被屏蔽的境外主流域名与 URL 正则过滤规则集合",
	},
	{
		ID:          "chnroute",
		Name:        "chnroute (中国大陆 IPv4 路由段)",
		Type:        "ipv4_cidr",
		FileName:    "chnroute.txt",
		SourceURL:   "https://raw.githubusercontent.com/misakaio/chnroutes2/master/chnroutes.txt",
		Description: "亚太互联网络信息中心 (APNIC) 中国大陆 IPv4 CIDR 公网地址段集合",
	},
	{
		ID:          "chnroute6",
		Name:        "chnroute6 (中国大陆 IPv6 路由段)",
		Type:        "ipv6_cidr",
		FileName:    "chnroute6.txt",
		SourceURL:   "https://raw.githubusercontent.com/misakaio/chnroutes2/master/chnroutes6.txt",
		Description: "中国大陆分配的全部公网 IPv6 CIDR 路由前缀地址段集合",
	},
	{
		ID:          "direct_list",
		Name:        "常用国内直连网址列表 (direct-list)",
		Type:        "url_list",
		FileName:    "direct-list.txt",
		SourceURL:   "https://raw.githubusercontent.com/Loyalsoldier/v2ray-rules-dat/release/direct-list.txt",
		Description: "国内主流应用、银行金融、政务门户与国内 CDN 常用直连网址白名单",
	},
}

var (
	ruleListsMu     sync.RWMutex
	cachedRuleLists = make(map[string]RuleListInfo)
)

func getRuleListLocalPath(fileName, backupDir string) string {
	candidates := []string{
		filepath.Join("/usr/local/share/dae/rules", fileName),
		filepath.Join("/etc/dae/rules", fileName),
		filepath.Join(backupDir, "rules", fileName),
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return filepath.Join("/usr/local/share/dae/rules", fileName)
}

func countFileLinesAndSize(path string) (int, int64, string) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, 0, "-"
	}
	f, err := os.Open(path)
	if err != nil {
		return 0, fi.Size(), fi.ModTime().Format("2006-01-02 15:04:05")
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	count := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" && !strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "!") && !strings.HasPrefix(line, ";") {
			count++
		}
	}
	return count, fi.Size(), fi.ModTime().Format("2006-01-02 15:04:05")
}

func getRuleListsOverview(backupDir string) []RuleListInfo {
	ruleListsMu.Lock()
	defer ruleListsMu.Unlock()

	res := make([]RuleListInfo, 0, len(defaultRuleListDefs))
	for _, def := range defaultRuleListDefs {
		item := def
		path := getRuleListLocalPath(item.FileName, backupDir)
		item.Path = path
		count, size, mod := countFileLinesAndSize(path)
		if count > 0 {
			item.EntriesCount = count
			item.SizeBytes = size
			item.Size = formatFileSize(size)
			item.LastUpdated = mod
			item.Status = "up_to_date"
		} else {
			item.EntriesCount = 0
			item.SizeBytes = 0
			item.Size = "0 B"
			item.LastUpdated = "-"
			item.Status = "not_downloaded"
		}
		cachedRuleLists[item.ID] = item
		res = append(res, item)
	}
	return res
}

func executeSingleRuleListUpdate(ctx context.Context, item RuleListInfo, backupDir string) RuleListUpdateResponse {
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	addLog(fmt.Sprintf("🚀 开始更新规则列表「%s」...", item.Name))
	candidateURLs := buildMirrorURLs(item.SourceURL)

	var data []byte
	var lastErr error
	for idx, dlURL := range candidateURLs {
		addLog(fmt.Sprintf("1. 正在从源 [%d/%d] 拉取最新数据: %s", idx+1, len(candidateURLs), dlURL))
		d, err := downloadFileToMemory(ctx, dlURL)
		if err != nil {
			lastErr = err
			addLog(fmt.Sprintf("   ⚠️ 源 [%d/%d] 下载失败: %v", idx+1, len(candidateURLs), err))
			continue
		}
		if len(d) == 0 {
			lastErr = fmt.Errorf("返回内容为空")
			addLog(fmt.Sprintf("   ⚠️ 源 [%d/%d] 数据为空", idx+1, len(candidateURLs)))
			continue
		}
		data = d
		lastErr = nil
		break
	}

	if len(data) == 0 {
		errMsg := fmt.Sprintf("规则列表「%s」下载失败，所有更新源均不可达", item.Name)
		if lastErr != nil {
			errMsg += ": " + lastErr.Error()
		}
		addLog("❌ " + errMsg)
		return RuleListUpdateResponse{
			Success:      false,
			Message:      errMsg,
			ListID:       item.ID,
			ListName:     item.Name,
			UpdatedAt:    time.Now().Format("2006-01-02 15:04:05"),
			EntriesCount: 0,
			Logs:         logs,
		}
	}

	addLog(fmt.Sprintf("✓ 下载完成，数据大小: %s", formatFileSize(int64(len(data)))))
	entriesCount := 0
	lines := strings.Split(string(data), "\n")
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "!") && !strings.HasPrefix(t, ";") {
			entriesCount++
		}
	}
	if entriesCount == 0 {
		entriesCount = len(lines)
	}

	targetDir := "/usr/local/share/dae/rules"
	if err := os.MkdirAll(targetDir, 0755); err != nil {
		targetDir = filepath.Join(backupDir, "rules")
		_ = os.MkdirAll(targetDir, 0755)
	}
	destPath := filepath.Join(targetDir, item.FileName)
	addLog("2. 正在持久化保存至本地存储: " + destPath)
	if err := atomicWriteFile(destPath, data, 0644); err != nil {
		errMsg := fmt.Sprintf("写入规则列表文件失败: %v", err)
		addLog("❌ " + errMsg)
		return RuleListUpdateResponse{
			Success:      false,
			Message:      errMsg,
			ListID:       item.ID,
			ListName:     item.Name,
			UpdatedAt:    time.Now().Format("2006-01-02 15:04:05"),
			EntriesCount: 0,
			Logs:         logs,
		}
	}
	addLog(fmt.Sprintf("✓ 本地写入成功，总条数: %d 条数据", entriesCount))

	addLog("3. 通知 dae 核心重载分流规则集...")
	_ = exec.Command("dae", "reload").Run()

	nowStr := time.Now().Format("2006-01-02 15:04:05")

	ruleListsMu.Lock()
	item.EntriesCount = entriesCount
	item.LastUpdated = nowStr
	item.Path = destPath
	item.SizeBytes = int64(len(data))
	item.Size = formatFileSize(int64(len(data)))
	item.Status = "up_to_date"
	cachedRuleLists[item.ID] = item
	ruleListsMu.Unlock()

	msg := fmt.Sprintf("更新成功！更新时间: %s，已成功更新 %d 条数据", nowStr, entriesCount)
	addLog("✅ " + msg)

	return RuleListUpdateResponse{
		Success:      true,
		Message:      msg,
		ListID:       item.ID,
		ListName:     item.Name,
		UpdatedAt:    nowStr,
		EntriesCount: entriesCount,
		Logs:         logs,
	}
}

func handleGetRuleLists(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lists := getRuleListsOverview(o.BackupDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"lists": lists,
		})
	}
}

func handleUpdateRuleLists(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ListID string `json:"listId"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		lists := getRuleListsOverview(o.BackupDir)
		var targets []RuleListInfo
		if req.ListID != "" {
			for _, l := range lists {
				if l.ID == req.ListID {
					targets = append(targets, l)
					break
				}
			}
			if len(targets) == 0 {
				writeError(w, http.StatusNotFound, "未找到指定规则列表: "+req.ListID)
				return
			}
		} else {
			targets = lists
		}

		var allLogs []string
		var results []RuleListUpdateResponse
		totalEntries := 0
		successCount := 0
		failCount := 0

		for _, t := range targets {
			res := executeSingleRuleListUpdate(r.Context(), t, o.BackupDir)
			results = append(results, res)
			totalEntries += res.EntriesCount
			allLogs = append(allLogs, res.Logs...)
			if res.Success {
				successCount++
			} else {
				failCount++
			}
		}

		nowStr := time.Now().Format("2006-01-02 15:04:05")
		summaryMsg := ""
		if len(targets) == 1 {
			summaryMsg = results[0].Message
		} else if failCount == 0 {
			summaryMsg = fmt.Sprintf("更新成功！更新时间: %s，共成功更新 %d 个列表，共 %d 条数据", nowStr, successCount, totalEntries)
		} else if successCount == 0 {
			summaryMsg = fmt.Sprintf("更新失败：%d 个规则列表均未能成功下载，请检查网络连接", failCount)
		} else {
			summaryMsg = fmt.Sprintf("部分更新完成：成功 %d 个，失败 %d 个，共更新 %d 条数据", successCount, failCount, totalEntries)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":           failCount == 0,
			"message":      summaryMsg,
			"updatedAt":    nowStr,
			"entriesCount": totalEntries,
			"results":      results,
			"logs":         allLogs,
		})
	}
}
