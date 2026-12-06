package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// App caches and coordinates hot-path state (status, parsed config, webui user, bounded async probing)
// to prevent redundant subprocess forks, disk I/O, and goroutine storms on frequent polling.
type AppCache struct {
	// 1. daeStatus TTL + PID/mtime version cache
	statusMu            sync.Mutex
	statusCachedAt      time.Time
	statusCacheKey      string
	statusCachedVal     map[string]any
	binVerPath          string
	binVerModTime       time.Time
	binVerLine          string
	binVerShort         string
	runVerPID           string
	runVerLine          string
	runVerShort         string

	// 2. Active config.dae mtime+size parse cache
	cfgMu      sync.RWMutex
	cfgPath    string
	cfgModTime time.Time
	cfgSize    int64
	cfgModel   DaeConfigModel
	cfgNodes   []NodeItem

	// 3. WebUI user config mtime+size cache
	userMu    sync.RWMutex
	userCache map[string]cachedWebUIUser

	// 4. Bounded async node probe coordinator
	probeMu       sync.Mutex
	probeInFlight bool
}

type cachedWebUIUser struct {
	modTime time.Time
	size    int64
	user    WebUIUserConfig
}

const (
	daeStatusCacheTTL  = 4 * time.Second
	maxProbeConcurrent = 16
)

var appState = newAppCache()

func newAppCache() *AppCache {
	return &AppCache{
		userCache: make(map[string]cachedWebUIUser),
	}
}

func cloneStringAnyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

// invalidateStatusCache forces the next daeStatus call to query systemctl immediately.
func (a *AppCache) invalidateStatusCache() {
	a.statusMu.Lock()
	a.statusCachedAt = time.Time{}
	a.statusCachedVal = nil
	a.runVerPID = ""
	a.statusMu.Unlock()
}

// getDaeStatusCached caches systemctl status for daeStatusCacheTTL (4s) and caches
// installed/running binary version strings by binary mtime and MainPID to eliminate
// repetitive subprocess forks during 3s Dashboard polling.
func (a *AppCache) getDaeStatusCached(ctx context.Context, o Options) map[string]any {
	cacheKey := o.DaeService + "|" + o.DaeBin + "|" + o.DaeConfig

	a.statusMu.Lock()
	if a.statusCachedVal != nil && a.statusCacheKey == cacheKey && time.Since(a.statusCachedAt) < daeStatusCacheTTL {
		out := cloneStringAnyMap(a.statusCachedVal)
		a.statusMu.Unlock()
		return out
	}
	a.statusMu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	isMock := strings.Contains(strings.ToLower(filepath.Base(o.DaeConfig)), "mock")
	res := map[string]any{
		"service":    o.DaeService,
		"config":     o.DaeConfig,
		"configPath": o.DaeConfig,
		"isMock":     isMock,
	}

	// Installed dae binary version (cached by binary path + mtime)
	installedLine, installedShort, verErr := a.getInstalledDaeVersion(ctx, o.DaeBin)
	if verErr != nil {
		res["versionError"] = verErr.Error()
	} else if installedLine != "" {
		res["version"] = installedLine
		if installedShort != "" {
			res["installedVersion"] = installedShort
		}
	}

	out, _ := exec.CommandContext(ctx, "systemctl", "show", o.DaeService,
		"--property=ActiveState,SubState,MainPID,ActiveEnterTimestamp").Output()
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			res[k] = v
		}
	}

	// Running binary version (cached by MainPID so unchanged PID never forks /proc/<pid>/exe)
	if res["ActiveState"] == "active" {
		if pidStr, ok := res["MainPID"].(string); ok && pidStr != "" && pidStr != "0" {
			runLine, runShort := a.getRunningDaeVersion(ctx, pidStr)
			if runShort != "" {
				res["runningVersion"] = runShort
				res["version"] = runLine
			}
		}
		if res["runningVersion"] == nil && res["installedVersion"] != nil {
			res["runningVersion"] = res["installedVersion"]
		}
	}
	res["daexVersion"] = version

	a.statusMu.Lock()
	a.statusCacheKey = cacheKey
	a.statusCachedAt = time.Now()
	a.statusCachedVal = cloneStringAnyMap(res)
	a.statusMu.Unlock()
	return res
}

func (a *AppCache) getInstalledDaeVersion(ctx context.Context, binPath string) (line, short string, err error) {
	fi, statErr := os.Stat(binPath)
	if statErr == nil {
		a.statusMu.Lock()
		if a.binVerPath == binPath && a.binVerModTime.Equal(fi.ModTime()) && a.binVerLine != "" {
			l, s := a.binVerLine, a.binVerShort
			a.statusMu.Unlock()
			return l, s, nil
		}
		a.statusMu.Unlock()
	}

	out, err := exec.CommandContext(ctx, binPath, "--version").Output()
	if err != nil {
		return "", "", err
	}
	line = strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	fields := strings.Fields(line)
	if len(fields) >= 3 {
		short = fields[2]
	}
	if statErr == nil {
		a.statusMu.Lock()
		a.binVerPath = binPath
		a.binVerModTime = fi.ModTime()
		a.binVerLine = line
		a.binVerShort = short
		a.statusMu.Unlock()
	}
	return line, short, nil
}

func (a *AppCache) getRunningDaeVersion(ctx context.Context, pidStr string) (line, short string) {
	a.statusMu.Lock()
	if a.runVerPID == pidStr && a.runVerShort != "" {
		l, s := a.runVerLine, a.runVerShort
		a.statusMu.Unlock()
		return l, s
	}
	a.statusMu.Unlock()

	procExe := fmt.Sprintf("/proc/%s/exe", pidStr)
	runOut, err := exec.CommandContext(ctx, procExe, "--version").Output()
	if err != nil {
		return "", ""
	}
	line = strings.TrimSpace(strings.SplitN(string(runOut), "\n", 2)[0])
	fields := strings.Fields(line)
	if len(fields) >= 3 {
		short = fields[2]
		a.statusMu.Lock()
		a.runVerPID = pidStr
		a.runVerLine = line
		a.runVerShort = short
		a.statusMu.Unlock()
	}
	return line, short
}

// getParsedConfigCached caches the parsed DaeConfigModel and extracted NodeItems keyed by (path, mtime, size).
func (a *AppCache) getParsedConfigCached(cfgPath string) (DaeConfigModel, []NodeItem, error) {
	fi, err := os.Stat(cfgPath)
	if err != nil {
		return DaeConfigModel{}, nil, err
	}

	a.cfgMu.RLock()
	if a.cfgPath == cfgPath && a.cfgModTime.Equal(fi.ModTime()) && a.cfgSize == fi.Size() {
		modelCopy := a.cfgModel
		nodesCopy := make([]NodeItem, len(a.cfgNodes))
		copy(nodesCopy, a.cfgNodes)
		a.cfgMu.RUnlock()
		return modelCopy, nodesCopy, nil
	}
	a.cfgMu.RUnlock()

	b, err := os.ReadFile(cfgPath)
	if err != nil {
		return DaeConfigModel{}, nil, err
	}
	content := string(b)
	model := parseDaeConfigToModel(content)
	nodes := parseNodesFromConfig(content)
	if nodes == nil {
		nodes = []NodeItem{}
	}

	a.cfgMu.Lock()
	a.cfgPath = cfgPath
	a.cfgModTime = fi.ModTime()
	a.cfgSize = fi.Size()
	a.cfgModel = model
	a.cfgNodes = make([]NodeItem, len(nodes))
	copy(a.cfgNodes, nodes)
	a.cfgMu.Unlock()

	return model, nodes, nil
}

// getCachedUser returns a cached WebUIUserConfig if webui_user.json has not changed on disk.
func (a *AppCache) getCachedUser(userPath string) (WebUIUserConfig, bool) {
	fi, err := os.Stat(userPath)
	if err != nil {
		return WebUIUserConfig{}, false
	}
	a.userMu.RLock()
	entry, ok := a.userCache[userPath]
	a.userMu.RUnlock()
	if ok && entry.modTime.Equal(fi.ModTime()) && entry.size == fi.Size() {
		return entry.user, true
	}
	return WebUIUserConfig{}, false
}

func (a *AppCache) putCachedUser(userPath string, u WebUIUserConfig) {
	fi, err := os.Stat(userPath)
	if err != nil {
		return
	}
	a.userMu.Lock()
	a.userCache[userPath] = cachedWebUIUser{
		modTime: fi.ModTime(),
		size:    fi.Size(),
		user:    u,
	}
	a.userMu.Unlock()
}

func (a *AppCache) invalidateUser(userPath string) {
	a.userMu.Lock()
	delete(a.userCache, userPath)
	a.userMu.Unlock()
}

// probeNodesBounded dials nodes with a concurrency cap (maxProbeConcurrent) so large subscriptions
// cannot spawn unbounded goroutines or exhaust file descriptors.
func probeNodesBounded(nodes []NodeItem, timeout time.Duration) map[string]int {
	results := make(map[string]int, len(nodes))
	if len(nodes) == 0 {
		return results
	}
	sem := make(chan struct{}, maxProbeConcurrent)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, n := range nodes {
		wg.Add(1)
		sem <- struct{}{}
		go func(item NodeItem) {
			defer wg.Done()
			defer func() { <-sem }()
			ms, _, _ := probeNodeTCP(item.Address, item.Port, timeout)
			mu.Lock()
			results[item.Key] = ms
			mu.Unlock()
		}(n)
	}
	wg.Wait()
	return results
}
