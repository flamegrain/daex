package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"daex/internal/webui"
)

var version = "v2.5.0"

const defaultBlankDaeConfig = `# dae 配置文件方案
global {
    lan_interface: eth0
    wan_interface: auto
    auto_config_kernel_parameter: true
}

node {
}

dns {
    ipversion_prefer: 4
    upstream {
        alidns: 'udp://223.5.5.5:53'
        googledns: 'tcp+udp://8.8.8.8:53'
    }
    routing {
        request {
            qname(geosite:cn) -> alidns
            fallback: googledns
        }
    }
}

group {
}

routing {
    pname(NetworkManager, systemd-resolved, dnsmasq, daex) -> must_direct
    dip(geoip:private) -> direct
}
`

type Options struct {
	Listen     string
	DaeBin     string
	DaeConfig  string
	DaeService string
	BackupDir  string
	TLSCert    string
	TLSKey     string
}

type BackupItem struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

type ConfigProfile struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	IsActive   bool      `json:"isActive"`
	IsValid    bool      `json:"isValid"`
	ErrorMsg   string    `json:"errorMsg,omitempty"`
	Note       string    `json:"note"`
	RulesCount int       `json:"rulesCount"`
	NodesCount int       `json:"nodesCount"`
	Size       int64     `json:"size"`
	ModTime    time.Time `json:"modTime"`
}

type NodeItem struct {
	Key          string `json:"key"`
	Protocol     string `json:"protocol"`
	Name         string `json:"name"`
	Address      string `json:"address"`
	Port         string `json:"port"`
	Country      string `json:"country"`
	Flag         string `json:"flag"`
	Active       bool   `json:"active"`
	Latency      int    `json:"latency"` // ms (-1 if unreachable)
	Status       string `json:"status"`  // "ok", "slow", "timeout"
	IsChain      bool   `json:"isChain,omitempty"`
	HopsCount    int    `json:"hopsCount,omitempty"`
	E2EStatus    string `json:"e2eStatus,omitempty"`
	E2EGroup     string `json:"e2eGroup,omitempty"`
	E2EDiagnosis string `json:"e2eDiagnosis,omitempty"`
	URL          string `json:"url,omitempty"`
}

type TrafficStats struct {
	Timestamp   int64   `json:"timestamp"`
	UploadBps   float64 `json:"uploadBps"`
	DownloadBps float64 `json:"downloadBps"`
	TotalRx     uint64  `json:"totalRx"`
	TotalTx     uint64  `json:"totalTx"`
}

func main() {
	var o Options
	var allowSystemConfig bool
	var showVersion bool
	var lowMemMode string
	var memLimitMB int64
	flag.StringVar(&o.Listen, "listen", envOr("DAE_WEBUI_LISTEN", "0.0.0.0:9091"), "HTTP listen address")
	flag.StringVar(&o.DaeBin, "dae-bin", envOr("DAE_BIN", "/usr/local/bin/dae"), "path to dae binary")
	flag.StringVar(&o.DaeConfig, "dae-config", envOr("DAE_CONFIG", ""), "path to dae config (dev/test: config.mock.dae)")
	flag.StringVar(&o.DaeService, "dae-service", envOr("DAE_SERVICE", "dae"), "service unit name of dae (systemd / procd)")
	flag.StringVar(&o.BackupDir, "backup-dir", envOr("DAE_BACKUP_DIR", ""), "directory to store backups (defaults to <config_dir>/backups)")
	flag.StringVar(&o.TLSCert, "tls-cert", envOr("DAE_TLS_CERT", ""), "optional path to TLS certificate PEM for HTTPS")
	flag.StringVar(&o.TLSKey, "tls-key", envOr("DAE_TLS_KEY", ""), "optional path to TLS private key PEM for HTTPS")
	flag.StringVar(&lowMemMode, "low-mem", envOr("DAE_LOW_MEM", "auto"), "low memory mode for 256MB routers: auto | on | off")
	flag.Int64Var(&memLimitMB, "mem-limit", 0, "optional Go soft memory limit in MiB (overrides default)")
	flag.BoolVar(&allowSystemConfig, "allow-system-config", false, "allow using a config under "+systemConfigDir+" (production only)")
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.Parse()

	if showVersion {
		fmt.Printf("daeX %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return
	}
	resolvedConfig, isMock, allowSystem, err := resolveDaeConfig(o.DaeConfig, allowSystemConfig)
	if err != nil {
		log.Fatalf("配置路径解析错误: %v", err)
	}
	o.DaeConfig = resolvedConfig
	allowSystemConfig = allowSystem

	if err := checkConfigPath(o.DaeConfig, allowSystemConfig); err != nil {
		log.Fatalf("refusing to start: %v", err)
	}
	_ = isMock

	if o.BackupDir == "" {
		cfgDir := filepath.Dir(o.DaeConfig)
		o.BackupDir = filepath.Join(cfgDir, "backups")
	}
	_ = os.MkdirAll(o.BackupDir, 0700)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	initLowMemRuntime(ctx, lowMemMode, memLimitMB)
	initTrafficStore(filepath.Dir(o.DaeConfig))
	initLatencyStore(filepath.Dir(o.DaeConfig))
	initGuardDataDir(filepath.Dir(o.DaeConfig))
	startTrafficCollector(ctx)
	startBackgroundSchedulers(ctx, o)
	startHealthMonitor(ctx, o)
	startDevicePolicyExpiryWatcher(ctx, o)
	startRuleProviderScheduler(ctx, o)
	startLatencyHistoryCollector(ctx, o)
	startRoutingScheduleWatcher(ctx, o)
	startAIGuardPatrolWatcher(ctx, o)
	startTailscaleGuardWatcher(ctx, o)
	startMosDNSCollector(ctx, o)
	startMosDNSGeoScheduler(ctx, o)
	applyVaultColdStartGuard(ctx, o)
	startHardwareDaemon(ctx, o)
	if isConntrackAcctEnabled() {
		go func() {
			ctCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			ensureConntrackHook(ctCtx)
		}()
	}

	mux := http.NewServeMux()

	// Authentication & Session management
	mux.HandleFunc("GET /api/auth/me", handleAuthMe(o))
	mux.HandleFunc("POST /api/auth/login", handleAuthLogin(o))
	mux.HandleFunc("POST /api/auth/logout", handleAuthLogout())

	// Domain route groups
	registerDashboardRoutes(mux, o)
	registerConfigRoutes(mux, o)
	registerSettingsAndUpdateRoutes(mux, o)
	registerMosDNSRoutes(mux, o)

	mux.Handle("/", spaHandler())

	srv := &http.Server{
		Addr:              o.Listen,
		Handler:           logRequests(securityHeadersMiddleware(gzipMiddleware(csrfProtectionMiddleware(bodyLimitMiddleware(4<<20, authMiddleware(o, mux)))))),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       120 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	useTLS := strings.TrimSpace(o.TLSCert) != "" && strings.TrimSpace(o.TLSKey) != ""
	if useTLS {
		srv.TLSConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
		}
	}
	go func() {
		scheme := "http"
		if useTLS {
			scheme = "https"
		}
		log.Printf("daeX %s listening on %s://%s (dae=%s config=%s backup=%s)", version, scheme, o.Listen, o.DaeBin, o.DaeConfig, o.BackupDir)
		var serveErr error
		if useTLS {
			serveErr = srv.ListenAndServeTLS(o.TLSCert, o.TLSKey)
		} else {
			serveErr = srv.ListenAndServe()
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			log.Fatal(serveErr)
		}
	}()

	<-ctx.Done()
	flushTrafficStoreOnShutdown()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

func bodyLimitMiddleware(maxBytes int64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil &&
			strings.HasPrefix(r.URL.Path, "/api/") &&
			r.URL.Path != "/api/update/dae/upload" &&
			r.URL.Path != "/api/system/snapshot/import" {
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		}
		next.ServeHTTP(w, r)
	})
}

func spaHandler() http.Handler {
	dist, _ := fs.Sub(webui.Dist, "dist")
	fileServer := http.FileServer(http.FS(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := fs.Stat(dist, "index.html"); err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("daeX backend is running. Frontend not embedded (dev mode: open Vite on :5173).\n"))
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if _, err := fs.Stat(dist, p); err != nil {
				r.URL.Path = "/"
				p = ""
			}
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if p == "" || p == "index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
		}
	})
}

const systemConfigDir = "/usr/local/etc/dae"

func resolveDaeConfig(inputPath string, allowSystem bool) (string, bool, bool, error) {
	if inputPath != "" && inputPath != "auto" {
		abs, err := filepath.Abs(inputPath)
		if err != nil {
			return "", false, allowSystem, err
		}
		isMock := strings.Contains(strings.ToLower(filepath.Base(abs)), "mock")
		if !isMock && !allowSystem && (abs == systemConfigDir || strings.HasPrefix(abs, systemConfigDir+"/")) {
			allowSystem = true
		}
		return abs, isMock, allowSystem, nil
	}

	realCandidates := []string{
		"/usr/local/etc/dae/config.dae",
		"/etc/dae/config.dae",
		"/etc/daex/config.dae",
	}
	for _, c := range realCandidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() && fi.Size() > 0 {
			log.Printf("自动探测并挂载系统生产真实配置文件: %s", c)
			return c, false, true, nil
		}
	}

	mockCandidates := []string{
		"config.mock.dae",
		"../config.mock.dae",
		"/opt/daex/config.mock.dae",
	}
	for _, mc := range mockCandidates {
		if fi, err := os.Stat(mc); err == nil && !fi.IsDir() {
			abs, _ := filepath.Abs(mc)
			log.Printf("未探测到系统生产配置文件，回退挂载测试沙箱配置 (Mock): %s", abs)
			return abs, true, allowSystem, nil
		}
	}

	defaultCfg := "/etc/daex/config.dae"
	_ = os.MkdirAll("/etc/daex", 0755)
	_ = os.WriteFile(defaultCfg, []byte(defaultBlankDaeConfig), 0600)
	log.Printf("未检测到真实或 Mock 配置文件，已初始化默认配置: %s", defaultCfg)
	return defaultCfg, false, true, nil
}

func checkConfigPath(p string, allowSystem bool) error {
	if p == "" {
		return errors.New("dae 配置文件路径未指定")
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	isMock := strings.Contains(strings.ToLower(filepath.Base(abs)), "mock")
	if !isMock && !allowSystem && (abs == systemConfigDir || strings.HasPrefix(abs, systemConfigDir+"/")) {
		return fmt.Errorf("%s 为系统生产配置文件，请确认配置", abs)
	}
	return nil
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
