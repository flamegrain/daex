package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
)

type GitHubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	PublishedAt time.Time     `json:"published_at"`
	Assets      []GitHubAsset `json:"assets"`
}

type GitHubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type DaeProgramInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseName    string `json:"releaseName"`
	PublishedAt    string `json:"publishedAt"`
	Changelog      string `json:"changelog"`
	DownloadURL    string `json:"downloadUrl"`
	Arch           string `json:"arch"`
	Source         string `json:"source,omitempty"`
	CheckError     string `json:"checkError,omitempty"`
}

type RuleFileInfo struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Size        string `json:"size"`
	SizeBytes   int64  `json:"sizeBytes"`
	ModTime     string `json:"modTime"`
	LatestTag   string `json:"latestTag"`
	PublishedAt string `json:"publishedAt"`
	DownloadURL string `json:"downloadUrl"`
	HasUpdate   bool   `json:"hasUpdate"`
}

type DaexSelfInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseName    string `json:"releaseName"`
	PublishedAt    string `json:"publishedAt"`
	Changelog      string `json:"changelog"`
	DownloadURL    string `json:"downloadUrl"`
	Arch           string `json:"arch"`
	Source         string `json:"source,omitempty"`
	CheckError     string `json:"checkError,omitempty"`
}

type UpdateOverviewResponse struct {
	Dae       DaeProgramInfo          `json:"dae"`
	Daex      DaexSelfInfo            `json:"daex"`
	Rules     map[string]RuleFileInfo `json:"rules"`
	Templates *RoutingTemplateConfig  `json:"templates,omitempty"`
	CheckedAt string                  `json:"checkedAt"`
}

type UpdateExecutionResult struct {
	Success bool     `json:"success"`
	Message string   `json:"message"`
	Logs    []string `json:"logs"`
}

var (
	updateMu      sync.Mutex
	cachedUpdate  *UpdateOverviewResponse
	lastCheckTime time.Time
)

func formatFileSize(bytes int64) string {
	if bytes <= 0 {
		return "0 B"
	}
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

func checkSystemUpdate(ctx context.Context, daeBin string, force bool) (UpdateOverviewResponse, error) {
	updateMu.Lock()
	defer updateMu.Unlock()

	currVer := getCurrentDaeVersion(daeBin)

	if !force && cachedUpdate != nil && time.Since(lastCheckTime) < 5*time.Minute {
		res := *cachedUpdate
		res.Dae.CurrentVersion = currVer
		if res.Dae.LatestVersion != "" {
			res.Dae.HasUpdate = isNewerVersion(currVer, res.Dae.LatestVersion)
		}
		res.Daex.CurrentVersion = version
		if version != "dev" && res.Daex.LatestVersion != "" {
			res.Daex.HasUpdate = isNewerVersion(version, res.Daex.LatestVersion)
		}
		freshRules := make(map[string]RuleFileInfo, len(res.Rules))
		for k, info := range res.Rules {
			p, sz, mod, _ := getLocalRuleFileInfo(info.Name)
			info.Path = p
			info.Size = formatFileSize(sz)
			info.SizeBytes = sz
			info.ModTime = mod
			freshRules[k] = info
		}
		res.Rules = freshRules
		return res, nil
	}

	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x86_64"
	}

	var (
		daeRel     *GitHubRelease
		daeSource  string
		daeErr     error
		rulesRel   *GitHubRelease
		rulesErr   error
		daexRel    *GitHubRelease
		daexSource string
		daexErr    error
	)
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		daeRel, daeSource, daeErr = fetchGitHubLatestRelease(ctx, "daeuniverse/dae")
	}()
	go func() {
		defer wg.Done()
		rulesRel, _, rulesErr = fetchGitHubLatestRelease(ctx, "Loyalsoldier/v2ray-rules-dat")
	}()
	go func() {
		defer wg.Done()
		daexRel, daexSource, daexErr = fetchGitHubLatestRelease(ctx, "flamegrain/daex")
	}()
	wg.Wait()

	// 1. Build dae release info
	daeInfo := DaeProgramInfo{
		CurrentVersion: currVer,
		LatestVersion:  currVer,
		HasUpdate:      false,
		Arch:           runtime.GOARCH,
	}

	if daeErr == nil && daeRel != nil {
		daeInfo.LatestVersion = daeRel.TagName
		daeInfo.ReleaseName = daeRel.Name
		daeInfo.PublishedAt = daeRel.PublishedAt.Local().Format("2006-01-02 15:04:05")
		daeInfo.Changelog = daeRel.Body
		daeInfo.Source = daeSource
		daeInfo.CheckError = ""
		if isNewerVersion(currVer, daeRel.TagName) {
			daeInfo.HasUpdate = true
		}

		targetZip := fmt.Sprintf("dae-linux-%s.zip", arch)
		for _, asset := range daeRel.Assets {
			if asset.Name == targetZip {
				daeInfo.DownloadURL = asset.BrowserDownloadURL
				break
			}
		}
		if daeInfo.DownloadURL == "" && len(daeRel.Assets) > 0 {
			for _, asset := range daeRel.Assets {
				if strings.Contains(asset.Name, "linux") && strings.Contains(asset.Name, arch) && strings.HasSuffix(asset.Name, ".zip") {
					daeInfo.DownloadURL = asset.BrowserDownloadURL
					break
				}
			}
		}
		if daeInfo.DownloadURL == "" && daeRel.TagName != "" {
			daeInfo.DownloadURL = fmt.Sprintf("https://github.com/daeuniverse/dae/releases/download/%s/dae-linux-%s.zip", daeRel.TagName, arch)
		}
	} else if cachedUpdate != nil && cachedUpdate.Dae.LatestVersion != "" {
		daeInfo = cachedUpdate.Dae
		daeInfo.CurrentVersion = currVer
		daeInfo.HasUpdate = isNewerVersion(currVer, daeInfo.LatestVersion)
		daeInfo.Source = "offline_cache"
		daeInfo.CheckError = "无法连接 GitHub 及镜像源（已展示最近缓存版本信息，可使用镜像重试或手动上传升级包）"
	} else {
		daeInfo.LatestVersion = currVer
		daeInfo.ReleaseName = currVer
		daeInfo.HasUpdate = false
		daeInfo.Source = "offline"
		daeInfo.CheckError = "当前无法连接 GitHub 检测 dae 最新版本（请检查网络或使用手动上传 .zip 离线升级）"
	}

	// 2. Build rules release info (Loyalsoldier/v2ray-rules-dat)
	rulesMap := make(map[string]RuleFileInfo)

	geoipPath, geoipSize, geoipMod, geoipModRaw := getLocalRuleFileInfo("geoip.dat")
	rulesMap["geoip"] = RuleFileInfo{
		Name:      "geoip.dat",
		Path:      geoipPath,
		Size:      formatFileSize(geoipSize),
		SizeBytes: geoipSize,
		ModTime:   geoipMod,
	}

	geositePath, geositeSize, geositeMod, geositeModRaw := getLocalRuleFileInfo("geosite.dat")
	rulesMap["geosite"] = RuleFileInfo{
		Name:      "geosite.dat",
		Path:      geositePath,
		Size:      formatFileSize(geositeSize),
		SizeBytes: geositeSize,
		ModTime:   geositeMod,
	}

	if rulesErr == nil && rulesRel != nil {
		for _, asset := range rulesRel.Assets {
			if asset.Name == "geoip.dat" {
				info := rulesMap["geoip"]
				info.LatestTag = rulesRel.TagName
				info.PublishedAt = rulesRel.PublishedAt.Local().Format("2006-01-02 15:04:05")
				info.DownloadURL = asset.BrowserDownloadURL
				isUpToDate := info.SizeBytes > 0 && ((asset.Size > 0 && info.SizeBytes == asset.Size) || (!geoipModRaw.IsZero() && !geoipModRaw.Before(rulesRel.PublishedAt)))
				info.HasUpdate = !isUpToDate
				rulesMap["geoip"] = info
			} else if asset.Name == "geosite.dat" {
				info := rulesMap["geosite"]
				info.LatestTag = rulesRel.TagName
				info.PublishedAt = rulesRel.PublishedAt.Local().Format("2006-01-02 15:04:05")
				info.DownloadURL = asset.BrowserDownloadURL
				isUpToDate := info.SizeBytes > 0 && ((asset.Size > 0 && info.SizeBytes == asset.Size) || (!geositeModRaw.IsZero() && !geositeModRaw.Before(rulesRel.PublishedAt)))
				info.HasUpdate = !isUpToDate
				rulesMap["geosite"] = info
			}
		}
	}

	// 3. Build daeX self-update info (flamegrain/daex)
	daexArch := runtime.GOARCH
	daexInfo := DaexSelfInfo{
		CurrentVersion: version,
		LatestVersion:  version,
		HasUpdate:      false,
		Arch:           daexArch,
	}
	if daexErr == nil && daexRel != nil {
		daexInfo.LatestVersion = daexRel.TagName
		daexInfo.ReleaseName = daexRel.Name
		daexInfo.PublishedAt = daexRel.PublishedAt.Local().Format("2006-01-02 15:04:05")
		daexInfo.Changelog = daexRel.Body
		daexInfo.Source = daexSource
		if version != "dev" && isNewerVersion(version, daexRel.TagName) {
			daexInfo.HasUpdate = true
		}
		targetTar := fmt.Sprintf("daex-linux-%s.tar.gz", daexArch)
		for _, asset := range daexRel.Assets {
			if asset.Name == targetTar || (strings.Contains(asset.Name, "linux") && strings.Contains(asset.Name, daexArch) && strings.HasSuffix(asset.Name, ".tar.gz")) {
				daexInfo.DownloadURL = asset.BrowserDownloadURL
				break
			}
		}
		if daexInfo.DownloadURL == "" && daexRel.TagName != "" {
			daexInfo.DownloadURL = fmt.Sprintf("https://github.com/flamegrain/daex/releases/download/%s/%s", daexRel.TagName, targetTar)
		}
	} else {
		daexInfo.Source = "offline"
		daexInfo.CheckError = "无法连接 GitHub 检测 daeX 最新版本"
	}

	res := UpdateOverviewResponse{
		Dae:       daeInfo,
		Daex:      daexInfo,
		Rules:     rulesMap,
		Templates: cachedTemplateCfg,
		CheckedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	if daeInfo.CheckError == "" {
		cachedUpdate = &res
		lastCheckTime = time.Now()
	}
	return res, nil
}
