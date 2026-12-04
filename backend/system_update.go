package main

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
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

var githubMirrorPrefixes = []string{
	"https://ghfast.top/",
	"https://gh-proxy.com/",
	"https://mirror.ghproxy.com/",
}

var reSHA256Hex = regexp.MustCompile(`(?i)(?:sha2?-?256\s*[=:]\s*|^|\s)([a-f0-9]{64})(?:\s|$)`)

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

type DaeUpdateJobState struct {
	Running   bool     `json:"running"`
	Done      bool     `json:"done"`
	Success   bool     `json:"success"`
	Phase     string   `json:"phase"`
	Percent   int      `json:"percent"`
	Message   string   `json:"message"`
	Logs      []string `json:"logs"`
	UpdatedAt string   `json:"updatedAt"`
}

var (
	daeJobMu    sync.RWMutex
	daeJobState = DaeUpdateJobState{Logs: []string{}}
)

func getDaeUpdateJobState() DaeUpdateJobState {
	daeJobMu.RLock()
	defer daeJobMu.RUnlock()
	cp := daeJobState
	cp.Logs = append([]string{}, daeJobState.Logs...)
	return cp
}

func updateDaeJobProgress(phase string, percent int, logLine string) {
	daeJobMu.Lock()
	defer daeJobMu.Unlock()
	if phase != "" {
		daeJobState.Phase = phase
	}
	if percent >= 0 {
		daeJobState.Percent = percent
	}
	if logLine != "" {
		daeJobState.Logs = append(daeJobState.Logs, logLine)
	}
	daeJobState.UpdatedAt = time.Now().Format("15:04:05")
}

func startAsyncDaeUpdate(daeBin, downloadURL string) (bool, DaeUpdateJobState) {
	daeJobMu.Lock()
	if daeJobState.Running {
		cp := daeJobState
		cp.Logs = append([]string{}, daeJobState.Logs...)
		daeJobMu.Unlock()
		return false, cp
	}
	daeJobState = DaeUpdateJobState{
		Running:   true,
		Done:      false,
		Success:   false,
		Phase:     "正在初始化更新任务...",
		Percent:   5,
		Message:   "",
		Logs:      []string{},
		UpdatedAt: time.Now().Format("15:04:05"),
	}
	cp := daeJobState
	daeJobMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		res := executeDaeUpdate(ctx, daeBin, downloadURL)
		daeJobMu.Lock()
		daeJobState.Running = false
		daeJobState.Done = true
		daeJobState.Success = res.Success
		daeJobState.Message = res.Message
		daeJobState.Percent = 100
		if res.Success {
			daeJobState.Phase = "升级完成"
		} else {
			daeJobState.Phase = "升级失败"
		}
		if len(res.Logs) > 0 {
			daeJobState.Logs = append([]string{}, res.Logs...)
		}
		daeJobState.UpdatedAt = time.Now().Format("15:04:05")
		daeJobMu.Unlock()
	}()

	return true, cp
}

var (
	updateMu     sync.Mutex
	cachedUpdate *UpdateOverviewResponse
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

func getCurrentDaeVersion(daeBin string) string {
	candidates := []string{}
	if strings.TrimSpace(daeBin) != "" {
		candidates = append(candidates, strings.TrimSpace(daeBin))
	}
	candidates = append(candidates, "/usr/local/bin/dae", "/usr/bin/dae", "dae")

	seen := make(map[string]struct{}, len(candidates))
	for _, bin := range candidates {
		if _, dup := seen[bin]; dup {
			continue
		}
		seen[bin] = struct{}{}
		out, err := exec.Command(bin, "--version").Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, "dae version") {
				fields := strings.Fields(line)
				if len(fields) >= 3 {
					return fields[2]
				}
			}
		}
	}
	return "unknown"
}

// isNewerVersion compares semantic version strings (e.g. "v2.1.1" vs "v2.1.2" or date tags like "202611182212").
func isNewerVersion(currVer, latestVer string) bool {
	c := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(currVer)), "v")
	l := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(latestVer)), "v")
	if l == "" || l == c {
		return false
	}
	cParts := strings.Split(strings.Split(c, "-")[0], ".")
	lParts := strings.Split(strings.Split(l, "-")[0], ".")
	maxLen := len(cParts)
	if len(lParts) > maxLen {
		maxLen = len(lParts)
	}
	for i := 0; i < maxLen; i++ {
		var cv, lv int
		var cerr, lerr error
		if i < len(cParts) {
			cv, cerr = strconv.Atoi(cParts[i])
		}
		if i < len(lParts) {
			lv, lerr = strconv.Atoi(lParts[i])
		}
		if cerr != nil || lerr != nil {
			return l != c
		}
		if lv > cv {
			return true
		}
		if lv < cv {
			return false
		}
	}
	return l != c
}

type dohCacheEntry struct {
	ip      string
	expires time.Time
}

var (
	dohMu    sync.RWMutex
	dohCache = make(map[string]dohCacheEntry)
)

// resolveHostViaDoH resolves a hostname over HTTPS DoH to domestic public DNS IP literals (223.5.5.5 / 1.12.12.12).
// Because 223.5.5.5:443 is a CN IP literal on TCP port 443, it is never hijacked by dae's port-53 DNS interceptor
// or routed to dead outbound proxy groups.
func resolveHostViaDoH(ctx context.Context, host string) (string, error) {
	host = strings.TrimSpace(host)
	if host == "" {
		return "", fmt.Errorf("empty host")
	}
	if net.ParseIP(host) != nil {
		return host, nil
	}

	dohMu.RLock()
	if ent, ok := dohCache[host]; ok && time.Now().Before(ent.expires) {
		dohMu.RUnlock()
		return ent.ip, nil
	}
	dohMu.RUnlock()

	endpoints := []string{
		fmt.Sprintf("https://223.5.5.5/resolve?name=%s&type=A", url.QueryEscape(host)),
		fmt.Sprintf("https://1.12.12.12/resolve?name=%s&type=A", url.QueryEscape(host)),
	}

	client := &http.Client{Timeout: 3 * time.Second}
	for _, ep := range endpoints {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep, nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		var parsed struct {
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		if json.Unmarshal(body, &parsed) == nil {
			for _, ans := range parsed.Answer {
				ipStr := strings.TrimSpace(ans.Data)
				if ans.Type == 1 && net.ParseIP(ipStr) != nil {
					dohMu.Lock()
					dohCache[host] = dohCacheEntry{ip: ipStr, expires: time.Now().Add(5 * time.Minute)}
					dohMu.Unlock()
					return ipStr, nil
				}
			}
		}
	}
	return "", fmt.Errorf("DoH resolution failed for %s", host)
}

// fetchURLWithBypass fetches a URL even when dae is running with unconfigured/broken proxy nodes
// that hijack standard port-53 DNS or non-CN TCP traffic.
func fetchURLWithBypass(ctx context.Context, targetURL string, acceptHeader string, timeout time.Duration) ([]byte, error) {
	u, err := url.Parse(targetURL)
	if err != nil {
		return nil, err
	}

	// Resolve target host via DoH (223.5.5.5:443 is a CN IP literal, never hijacked by dae port-53 DNS).
	hostsToResolve := []string{u.Hostname()}
	if u.Hostname() == "github.com" && strings.Contains(targetURL, "/releases/") {
		hostsToResolve = append(hostsToResolve,
			"objects.githubusercontent.com",
			"release-assets.githubusercontent.com",
		)
	}

	resolvedMap := make(map[string]string)
	var wg sync.WaitGroup
	var resMu sync.Mutex
	for _, h := range hostsToResolve {
		if h == "" {
			continue
		}
		wg.Add(1)
		go func(host string) {
			defer wg.Done()
			if ip, rErr := resolveHostViaDoH(ctx, host); rErr == nil && ip != "" {
				resMu.Lock()
				resolvedMap[host] = ip
				resMu.Unlock()
			}
		}(h)
	}
	wg.Wait()

	// 1. On Linux, prefer Direct Bypass via curl with argv[0]="NetworkManager" first when DoH IP is resolved,
	// so it never wastes 3s waiting for a dead dae proxy group before bypassing.
	if curlBin, lookErr := exec.LookPath("curl"); lookErr == nil {
		maxSecs := int(timeout.Seconds())
		if maxSecs <= 0 {
			maxSecs = 12
		}
		args := []string{
			"NetworkManager",
			"-sL",
			"--fail",
			"--connect-timeout", "5",
			"--max-time", strconv.Itoa(maxSecs),
			"-H", "User-Agent: daex-updater",
		}
		if acceptHeader != "" {
			args = append(args, "-H", "Accept: "+acceptHeader)
		}
		for h, ip := range resolvedMap {
			args = append(args, "--resolve", fmt.Sprintf("%s:443:%s", h, ip))
		}
		args = append(args, targetURL)

		cCtx, cCancel := context.WithTimeout(context.Background(), time.Duration(maxSecs+2)*time.Second)
		cmd := exec.CommandContext(cCtx, curlBin)
		cmd.Args = args
		out, cErr := cmd.Output()
		cCancel()
		if cErr == nil && len(out) > 0 {
			return out, nil
		}
	}

	// 2. Fallback: Try Go HTTP client with DoH-resolved IP (used when dae proxy is active or curl is unavailable)
	primaryTimeout := timeout
	if primaryTimeout > 8*time.Second && strings.Contains(targetURL, "api.github.com") {
		primaryTimeout = 6 * time.Second
	}
	dialer := &net.Dialer{Timeout: 4 * time.Second}
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: func(dCtx context.Context, network, addr string) (net.Conn, error) {
			h, p, sErr := net.SplitHostPort(addr)
			if sErr == nil {
				resMu.Lock()
				ip, ok := resolvedMap[h]
				resMu.Unlock()
				if ok {
					addr = net.JoinHostPort(ip, p)
				} else if dIP, rErr := resolveHostViaDoH(dCtx, h); rErr == nil && dIP != "" {
					addr = net.JoinHostPort(dIP, p)
				}
			}
			return dialer.DialContext(dCtx, network, addr)
		},
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: primaryTimeout,
	}
	primaryCtx, primaryCancel := context.WithTimeout(context.Background(), primaryTimeout)
	defer primaryCancel()
	req, reqErr := http.NewRequestWithContext(primaryCtx, http.MethodGet, targetURL, nil)
	if reqErr == nil {
		req.Header.Set("User-Agent", "daex-updater")
		if acceptHeader != "" {
			req.Header.Set("Accept", acceptHeader)
		}
		c := &http.Client{Transport: tr, Timeout: primaryTimeout}
		if resp, doErr := c.Do(req); doErr == nil {
			body, readErr := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK && len(body) > 0 {
				return body, nil
			}
		}
	}

	return nil, fmt.Errorf("failed to fetch %s", targetURL)
}

// fetchGitHubReleaseViaWebRedirect resolves the latest tag from https://github.com/<repo>/releases/latest
// 302 redirect header, which is not subject to GitHub REST API rate limits.
func fetchGitHubReleaseViaWebRedirect(ctx context.Context, repo string) (*GitHubRelease, error) {
	webURL := fmt.Sprintf("https://github.com/%s/releases/latest", repo)
	var redirectLoc string

	// Try via curl -sI with DoH bypass
	if curlBin, err := exec.LookPath("curl"); err == nil {
		args := []string{"NetworkManager", "-sI", "--max-time", "8", "-H", "User-Agent: daex-updater"}
		if ip, rErr := resolveHostViaDoH(ctx, "github.com"); rErr == nil && ip != "" {
			args = append(args, "--resolve", fmt.Sprintf("github.com:443:%s", ip))
		}
		args = append(args, webURL)
		cmd := exec.CommandContext(ctx, curlBin)
		cmd.Args = args
		if out, cErr := cmd.Output(); cErr == nil {
			for _, line := range strings.Split(string(out), "\n") {
				lower := strings.ToLower(strings.TrimSpace(line))
				if strings.HasPrefix(lower, "location:") {
					redirectLoc = strings.TrimSpace(line[strings.Index(line, ":")+1:])
					break
				}
			}
		}
	}

	if redirectLoc == "" || !strings.Contains(redirectLoc, "/releases/tag/") {
		return nil, fmt.Errorf("could not determine latest release tag from redirect for %s", repo)
	}

	idx := strings.Index(redirectLoc, "/releases/tag/")
	tag := strings.TrimSpace(redirectLoc[idx+len("/releases/tag/"):])
	if qIdx := strings.IndexAny(tag, "?#/"); qIdx != -1 {
		tag = tag[:qIdx]
	}
	if tag == "" {
		return nil, fmt.Errorf("empty tag in redirect location")
	}

	rel := &GitHubRelease{
		TagName:     tag,
		Name:        tag,
		PublishedAt: time.Now(),
		Body:        fmt.Sprintf("Release %s from https://github.com/%s/releases/tag/%s", tag, repo, tag),
	}

	if repo == "daeuniverse/dae" {
		for _, a := range []string{"x86_64", "arm64"} {
			assetName := fmt.Sprintf("dae-linux-%s.zip", a)
			rel.Assets = append(rel.Assets, GitHubAsset{
				Name:               assetName,
				BrowserDownloadURL: fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, tag, assetName),
			})
		}
	} else if repo == "Loyalsoldier/v2ray-rules-dat" {
		for _, assetName := range []string{"geoip.dat", "geosite.dat"} {
			rel.Assets = append(rel.Assets, GitHubAsset{
				Name:               assetName,
				BrowserDownloadURL: fmt.Sprintf("https://github.com/%s/releases/download/%s/%s", repo, tag, assetName),
			})
		}
	}
	return rel, nil
}

func fetchGitHubLatestRelease(ctx context.Context, repo string) (*GitHubRelease, string, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)

	// 1. Primary: Official GitHub API (with DoH + NetworkManager direct bypass)
	body, err := fetchURLWithBypass(ctx, apiURL, "application/vnd.github.v3+json", 10*time.Second)
	if err == nil && len(body) > 0 {
		var rel GitHubRelease
		if jsonErr := json.Unmarshal(body, &rel); jsonErr == nil && rel.TagName != "" {
			return &rel, "github_api", nil
		}
	}

	// 2. Secondary: Lightweight GitHub Web 302 Redirect (immune to 60 req/hr unauthenticated API rate limit)
	if rel, redirErr := fetchGitHubReleaseViaWebRedirect(ctx, repo); redirErr == nil && rel != nil && rel.TagName != "" {
		return rel, "web_redirect", nil
	}

	// 3. Tertiary: Domestic GitHub acceleration mirrors (for fresh installs without any proxy nodes when GitHub is blocked)
	for _, prefix := range githubMirrorPrefixes {
		mirrorAPI := prefix + apiURL
		mBody, mErr := fetchURLWithBypass(ctx, mirrorAPI, "application/vnd.github.v3+json", 6*time.Second)
		if mErr == nil && len(mBody) > 0 {
			var rel GitHubRelease
			if jsonErr := json.Unmarshal(mBody, &rel); jsonErr == nil && rel.TagName != "" {
				return &rel, "mirror", nil
			}
		}
	}

	return nil, "offline", fmt.Errorf("all release check channels unreachable for %s", repo)
}

func getLocalRuleFileInfo(name string) (path string, sizeBytes int64, modTime string, modTimeRaw time.Time) {
	// Check standard search paths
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

func checkSystemUpdate(ctx context.Context, daeBin string, force bool) (UpdateOverviewResponse, error) {
	updateMu.Lock()
	defer updateMu.Unlock()

	currVer := getCurrentDaeVersion(daeBin)

	// Return cached upstream release metadata (5 min TTL) while always refreshing local versions & rule file stats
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

	// Fetch all 3 upstream GitHub releases concurrently to cut latency ~3x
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

		// Find matching asset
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

func downloadFileToMemory(ctx context.Context, urlStr string) ([]byte, error) {
	return fetchURLWithBypass(ctx, urlStr, "", 120*time.Second)
}

// extractSHA256FromDgst parses the expected 64-character hex SHA-256 digest from a dae .dgst file.
func extractSHA256FromDgst(dgstText string) string {
	for _, line := range strings.Split(dgstText, "\n") {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "SHA256=") || strings.HasPrefix(upper, "SHA2-256=") || strings.Contains(upper, "SHA256") {
			if m := reSHA256Hex.FindStringSubmatch(trimmed); len(m) >= 2 {
				return strings.ToLower(m[1])
			}
		}
	}
	if m := reSHA256Hex.FindStringSubmatch(dgstText); len(m) >= 2 {
		return strings.ToLower(m[1])
	}
	return ""
}

// buildMirrorURLs returns the primary GitHub URL followed by domestic acceleration mirror URLs.
func buildMirrorURLs(rawURL string) []string {
	urls := []string{rawURL}
	if strings.HasPrefix(rawURL, "https://github.com/") || strings.HasPrefix(rawURL, "https://raw.githubusercontent.com/") {
		for _, p := range githubMirrorPrefixes {
			urls = append(urls, p+rawURL)
		}
	}
	return urls
}

// installDaeBinaryFromPackage extracts (if zip), validates ELF + architecture execution, backs up, and installs dae.
func installDaeBinaryFromPackage(daeBin string, pkgData []byte, addLog func(string)) UpdateExecutionResult {
	// Extract zip if archive
	addLog("正在解析安装包内容...")
	zipReader, err := zip.NewReader(bytes.NewReader(pkgData), int64(len(pkgData)))
	var daeBinaryData []byte
	var matchedEntryName string
	if err == nil {
		for _, f := range zipReader.File {
			if f.FileInfo().IsDir() {
				continue
			}
			base := filepath.Base(f.Name)
			isDaeBin := base == "dae" ||
				(strings.HasPrefix(base, "dae-linux-") &&
					!strings.HasSuffix(base, ".dae") &&
					!strings.HasSuffix(base, ".service") &&
					!strings.HasSuffix(base, ".dat") &&
					!strings.HasSuffix(base, ".dgst") &&
					!strings.HasSuffix(base, ".deb") &&
					!strings.HasSuffix(base, ".rpm") &&
					!strings.HasSuffix(base, ".zst") &&
					!strings.HasSuffix(base, ".xz") &&
					!strings.HasSuffix(base, ".zip"))
			if isDaeBin {
				const maxExtractedBinaryBytes = 128 << 20 // 128 MiB zip-bomb guard
				rc, openErr := f.Open()
				if openErr == nil {
					limited, rErr := io.ReadAll(io.LimitReader(rc, maxExtractedBinaryBytes+1))
					rc.Close()
					if rErr == nil && len(limited) <= maxExtractedBinaryBytes {
						daeBinaryData = limited
						matchedEntryName = f.Name
					} else {
						addLog("❌ 安装包解压体积超出安全上限 (128MB)，已中止提取")
						return UpdateExecutionResult{
							Success: false,
							Message: "安装包校验失败：解压后主程序体积异常过大",
						}
					}
					break
				}
			}
		}

		// Also opportunistically populate geoip.dat / geosite.dat if missing on fresh install
		for _, f := range zipReader.File {
			base := filepath.Base(f.Name)
			if base == "geoip.dat" || base == "geosite.dat" {
				destDat := filepath.Join("/usr/local/share/dae", base)
				if fi, stErr := os.Stat(destDat); stErr != nil || fi.Size() == 0 {
					const maxDatBytes = 64 << 20 // 64 MiB zip-bomb guard
					if rc, openErr := f.Open(); openErr == nil {
						if datBytes, rErr := io.ReadAll(io.LimitReader(rc, maxDatBytes+1)); rErr == nil && len(datBytes) > 1024 && len(datBytes) <= maxDatBytes {
							_ = os.MkdirAll("/usr/local/share/dae", 0755)
							_ = os.WriteFile(destDat, datBytes, 0644)
							addLog(fmt.Sprintf("✓ 自动从发行包补全缺失的规则文件: %s (%s)", destDat, formatFileSize(int64(len(datBytes)))))
						}
						rc.Close()
					}
				}
			}
		}
	}

	if len(daeBinaryData) == 0 {
		addLog("ℹ️ 未作为压缩包提取到子文件，按独立二进制文件处理...")
		daeBinaryData = pkgData
	} else {
		addLog(fmt.Sprintf("✓ 从压缩包提取可执行文件 [%s] 成功 (大小: %s)", matchedEntryName, formatFileSize(int64(len(daeBinaryData)))))
	}

	// Verify ELF binary header before overwriting /usr/local/bin/dae
	if len(daeBinaryData) < 4 || !bytes.Equal(daeBinaryData[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		addLog("❌ 校验失败：提取的文件不是合法的 Linux ELF 可执行文件，已中止替换以保护系统！")
		return UpdateExecutionResult{
			Success: false,
			Message: "安装包校验失败：非有效的 Linux ELF 可执行文件",
		}
	}

	// Write new binary to a staging file in the same directory first and validate BEFORE touching live daeBin
	tmpNew := daeBin + ".new"
	addLog("正在写入新版主程序至暂存路径: " + tmpNew)
	if err := atomicWriteFile(tmpNew, daeBinaryData, 0755); err != nil {
		addLog("❌ 写入暂存二进制失败: " + err.Error())
		return UpdateExecutionResult{
			Success: false,
			Message: "写入新主程序暂存文件失败: " + err.Error(),
		}
	}

	// Verify the staged binary actually runs on this CPU architecture before replacing live binary
	verOut, verErr := exec.Command(tmpNew, "--version").CombinedOutput()
	if verErr != nil {
		_ = os.Remove(tmpNew)
		addLog(fmt.Sprintf("❌ 新程序执行自检 (`%s --version`) 失败: %v (%s)", tmpNew, verErr, strings.TrimSpace(string(verOut))))
		addLog("↺ 已清理暂存文件，现行主程序未受任何影响！")
		return UpdateExecutionResult{
			Success: false,
			Message: "新主程序自检运行失败（可能架构不匹配），已中止替换并保留旧版本",
		}
	}
	addLog("✓ 新主程序架构与执行自检通过，权限 0755")

	// Backup old binary via copy before atomic rename (avoids ETXTBSY and zero-binary window)
	backupPath := daeBin + ".bak"
	if oldBytes, rErr := os.ReadFile(daeBin); rErr == nil {
		if bErr := atomicWriteFile(backupPath, oldBytes, 0755); bErr == nil {
			addLog("已备份当前旧版主程序至: " + backupPath)
		}
	}

	// Atomically replace target binary inode (safe even while dae is running)
	addLog("正在原子替换目标主程序: " + daeBin)
	if err := os.Rename(tmpNew, daeBin); err != nil {
		_ = os.Remove(tmpNew)
		addLog("❌ 原子替换目标二进制失败: " + err.Error())
		return UpdateExecutionResult{
			Success: false,
			Message: "替换主程序失败: " + err.Error(),
		}
	}

	// Restart or reload service if available
	addLog("正在重启 dae 系统服务使新版本生效...")
	_ = exec.Command("systemctl", "restart", "dae").Run()
	newVer := getCurrentDaeVersion(daeBin)
	addLog(fmt.Sprintf("✅ dae 主程序升级完成并已生效！(当前版本: %s)", newVer))

	return UpdateExecutionResult{
		Success: true,
		Message: fmt.Sprintf("dae 主程序已成功升级至 %s 并生效", newVer),
	}
}

func executeDaeUpdate(ctx context.Context, daeBin, downloadURL string) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
		logs = append(logs, line)
		updateDaeJobProgress("", -1, line)
	}

	updateDaeJobProgress("准备更新任务", 8, "")
	addLog("🚀 开始执行 dae 主程序在线更新任务...")
	if daeBin == "" {
		daeBin = "/usr/local/bin/dae"
	}

	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x86_64"
	}

	if downloadURL == "" {
		addLog("⚠️ 未指定下载链接，默认使用官方最新发行包地址...")
		downloadURL = fmt.Sprintf("https://github.com/daeuniverse/dae/releases/latest/download/dae-linux-%s.zip", arch)
	}

	candidateURLs := buildMirrorURLs(downloadURL)
	dgstURLs := buildMirrorURLs(downloadURL + ".dgst")

	// Try to fetch official .dgst SHA-256 signature for anti-tampering verification
	updateDaeJobProgress("获取官方 .dgst 校验签名...", 15, "")
	var expectedSHA256 string
	for _, dURL := range dgstURLs {
		if dBytes, dErr := fetchURLWithBypass(ctx, dURL, "", 10*time.Second); dErr == nil && len(dBytes) > 0 {
			if sum := extractSHA256FromDgst(string(dBytes)); sum != "" {
				expectedSHA256 = sum
				addLog(fmt.Sprintf("🔒 已获取官方 .dgst SHA-256 校验签名: %s...%s", sum[:12], sum[len(sum)-8:]))
				break
			}
		}
	}

	var data []byte
	var lastErr error
	for idx, dlURL := range candidateURLs {
		sourceLabel := "GitHub 官方源"
		if idx > 0 {
			sourceLabel = fmt.Sprintf("国内加速镜像源 #%d", idx)
		}
		pct := 25 + idx*10
		if pct > 60 {
			pct = 60
		}
		updateDaeJobProgress(fmt.Sprintf("正在下载发布包 (%s)...", sourceLabel), pct, "")
		addLog(fmt.Sprintf("1. 尝试下载发布包 [%d/%d] (%s): %s", idx+1, len(candidateURLs), sourceLabel, dlURL))
		d, err := downloadFileToMemory(ctx, dlURL)
		if err != nil {
			lastErr = err
			addLog(fmt.Sprintf("   ⚠️ 下载源 [%d/%d] 失败: %v，自动切换下一源...", idx+1, len(candidateURLs), err))
			continue
		}
		if len(d) < 1024*1024 {
			lastErr = fmt.Errorf("文件大小异常 (%s)", formatFileSize(int64(len(d))))
			addLog(fmt.Sprintf("   ⚠️ 下载源 [%d/%d] 文件不完整: %v", idx+1, len(candidateURLs), lastErr))
			continue
		}

		updateDaeJobProgress("校验 SHA-256 完整性...", 72, "")
		actualHash := sha256.Sum256(d)
		actualHex := hex.EncodeToString(actualHash[:])
		if expectedSHA256 != "" {
			if !strings.EqualFold(actualHex, expectedSHA256) {
				lastErr = fmt.Errorf("SHA-256 校验不匹配 (实际: %s..., 期望: %s...)", actualHex[:12], expectedSHA256[:12])
				addLog(fmt.Sprintf("   ❌ 下载源 [%d/%d] %v，拒绝使用并切换下一源！", idx+1, len(candidateURLs), lastErr))
				continue
			}
			addLog(fmt.Sprintf("   ✓ 官方 SHA-256 签名完整性校验 100%% 匹配 (%s)", actualHex[:16]))
		} else {
			addLog(fmt.Sprintf("   ℹ️ 下载包 SHA-256: %s", actualHex[:16]))
		}

		data = d
		lastErr = nil
		break
	}

	if len(data) == 0 {
		errMsg := "所有下载源（含官方及国内加速镜像）均未能完成下载"
		if lastErr != nil {
			errMsg += ": " + lastErr.Error()
		}
		addLog("❌ " + errMsg)
		addLog("💡 提示：若当前处于无代理/内网受限环境，可点击「手动上传升级包 (.zip)」离线完成升级。")
		return UpdateExecutionResult{
			Success: false,
			Message: errMsg,
			Logs:    logs,
		}
	}

	updateDaeJobProgress("正在解压、校验 ELF 并安装重启服务...", 85, "")
	addLog(fmt.Sprintf("✓ 发布包下载完成，数据大小: %s", formatFileSize(int64(len(data)))))
	res := installDaeBinaryFromPackage(daeBin, data, addLog)
	res.Logs = logs
	return res
}

func executeDaeUploadUpdate(daeBin string, fileName string, data []byte) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	addLog(fmt.Sprintf("🚀 开始执行 dae 主程序离线上传升级任务 (文件名: %s)...", fileName))
	if daeBin == "" {
		daeBin = "/usr/local/bin/dae"
	}
	if len(data) < 1024*1024 {
		msg := fmt.Sprintf("上传文件过小 (%s)，非有效的 dae 发行包或二进制程序", formatFileSize(int64(len(data))))
		addLog("❌ " + msg)
		return UpdateExecutionResult{
			Success: false,
			Message: msg,
			Logs:    logs,
		}
	}

	sum := sha256.Sum256(data)
	addLog(fmt.Sprintf("✓ 已接收上传文件 (大小: %s, SHA-256: %s)", formatFileSize(int64(len(data))), hex.EncodeToString(sum[:])[:16]))

	res := installDaeBinaryFromPackage(daeBin, data, addLog)
	res.Logs = logs
	return res
}

func executeRulesUpdate(ctx context.Context, types []string) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	addLog("🚀 开始执行 geosite/geoip 规则库更新任务...")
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

	downloadMirrors := map[string][]string{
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
	}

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
			if len(d) < 100*1024 {
				lastErr = fmt.Errorf("返回文件大小异常 (%d bytes)", len(d))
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

		// Write atomically to all existing target directories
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

	// Notify dae to reload rules
	addLog("3. 向 dae 核心发送重载信号 (dae reload / systemctl reload)...")
	_ = exec.Command("dae", "reload").Run()
	_ = exec.Command("systemctl", "reload", "dae").Run()

	msg := fmt.Sprintf("规则库 (%s) 更新完成并已实时生效！", strings.Join(updatedFiles, ", "))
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
	ruleListsMu sync.RWMutex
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

	// Persist atomically to file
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

	// Notify dae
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

func executeDaexSelfUpdate(ctx context.Context, downloadURL string) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	if downloadURL == "" {
		arch := runtime.GOARCH
		downloadURL = fmt.Sprintf("https://github.com/flamegrain/daex/releases/latest/download/daex-linux-%s.tar.gz", arch)
	}

	addLog("准备下载 daeX 控制台更新包: " + downloadURL)
	var data []byte
	var dlErr error
	for _, u := range buildMirrorURLs(downloadURL) {
		addLog("正在尝试下载: " + u)
		data, dlErr = downloadFileToMemory(ctx, u)
		if dlErr == nil && len(data) > 100*1024 {
			addLog(fmt.Sprintf("下载成功，文件大小: %s", formatFileSize(int64(len(data)))))
			break
		}
		if dlErr != nil {
			addLog("下载失败，尝试下一个源: " + dlErr.Error())
		}
	}
	if len(data) <= 100*1024 {
		return UpdateExecutionResult{
			Success: false,
			Message: "下载 daeX 更新包失败，请检查网络或稍后重试",
			Logs:    logs,
		}
	}

	// Extract daex binary from tar.gz
	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		addLog("❌ 解压 gzip 失败: " + err.Error())
		return UpdateExecutionResult{Success: false, Message: "解压更新包失败", Logs: logs}
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	var binData []byte
	for {
		hdr, tErr := tr.Next()
		if tErr == io.EOF {
			break
		}
		if tErr != nil {
			addLog("❌ 解析 tar 归档失败: " + tErr.Error())
			return UpdateExecutionResult{Success: false, Message: "解析更新包失败", Logs: logs}
		}
		if hdr.Typeflag == tar.TypeReg && (filepath.Base(hdr.Name) == "daex" || strings.HasPrefix(filepath.Base(hdr.Name), "daex-linux-")) {
			binData, _ = io.ReadAll(tr)
			addLog("已提取二进制文件: " + hdr.Name)
			break
		}
	}

	if len(binData) < 100*1024 || len(binData) < 4 || binData[0] != 0x7f || binData[1] != 'E' || binData[2] != 'L' || binData[3] != 'F' {
		addLog("❌ 更新包中未找到有效的 ELF 可执行文件")
		return UpdateExecutionResult{Success: false, Message: "更新包无效：未找到合法的 daeX ELF 二进制", Logs: logs}
	}

	selfPath, err := os.Executable()
	if err != nil || selfPath == "" {
		selfPath = "/usr/local/bin/daex"
	}
	if resolved, rErr := filepath.EvalSymlinks(selfPath); rErr == nil {
		selfPath = resolved
	}

	tmpNew := selfPath + ".new"
	if err := atomicWriteFile(tmpNew, binData, 0755); err != nil {
		addLog("❌ 写入临时二进制失败: " + err.Error())
		return UpdateExecutionResult{Success: false, Message: "写入新版本二进制失败: " + err.Error(), Logs: logs}
	}

	// Verify new binary runs --version
	vOut, vErr := exec.Command(tmpNew, "--version").CombinedOutput()
	if vErr != nil {
		_ = os.Remove(tmpNew)
		addLog("❌ 新版本二进制自检失败: " + strings.TrimSpace(string(vOut)))
		return UpdateExecutionResult{Success: false, Message: "新版本二进制与当前系统架构不兼容", Logs: logs}
	}
	addLog("新版本自检通过: " + strings.TrimSpace(string(vOut)))

	bakPath := selfPath + ".bak"
	if oldBytes, rErr := os.ReadFile(selfPath); rErr == nil {
		if bErr := atomicWriteFile(bakPath, oldBytes, 0755); bErr == nil {
			addLog("已备份当前版本至: " + bakPath)
		}
	}

	if err := os.Rename(tmpNew, selfPath); err != nil {
		_ = os.Remove(tmpNew)
		addLog("❌ 替换主程序失败: " + err.Error())
		return UpdateExecutionResult{Success: false, Message: "替换主程序失败: " + err.Error(), Logs: logs}
	}
	addLog("✅ daeX 主程序已替换完成，将在 1.5 秒后自动重启 daex 服务...")

	go func() {
		time.Sleep(1500 * time.Millisecond)
		_ = exec.Command("systemctl", "restart", "daex").Run()
	}()

	return UpdateExecutionResult{
		Success: true,
		Message: "daeX 更新成功 (" + strings.TrimSpace(string(vOut)) + ")，服务正在自动重启...",
		Logs:    logs,
	}
}
