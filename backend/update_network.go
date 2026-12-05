package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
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

	body, err := fetchURLWithBypass(ctx, apiURL, "application/vnd.github.v3+json", 10*time.Second)
	if err == nil && len(body) > 0 {
		var rel GitHubRelease
		if jsonErr := json.Unmarshal(body, &rel); jsonErr == nil && rel.TagName != "" {
			return &rel, "github_api", nil
		}
	}

	if rel, redirErr := fetchGitHubReleaseViaWebRedirect(ctx, repo); redirErr == nil && rel != nil && rel.TagName != "" {
		return rel, "web_redirect", nil
	}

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
