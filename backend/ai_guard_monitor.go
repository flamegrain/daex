package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const aiKillSwitchComment = "daex:killswitch"

// AIGuardMonitorConfig controls scheduled AI/IP egress patrolling & Strict Kill-Switch behavior.
type AIGuardMonitorConfig struct {
	Enabled              bool     `json:"enabled"`
	IntervalMin          int      `json:"intervalMin"`          // 5..1440, default 15
	TargetGroup          string   `json:"targetGroup"`          // optional AI group name
	MinPurityScore       int      `json:"minPurityScore"`       // 0..100, default 50
	RequireClaudeOK      bool     `json:"requireClaudeOk"`      // trip/alert when Claude audit is high/critical
	AlertOnIPChange      bool     `json:"alertOnIpChange"`      // send alert when egress IP/country changes
	KillSwitchMode       string   `json:"killSwitchMode"`       // "alert_only" | "strict_block"
	BlockAIDomainsOnTrip bool     `json:"blockAiDomainsOnTrip"` // insert daex:killswitch AI block rule when tripped
	ProtectedDeviceKeys  []string `json:"protectedDeviceKeys"`  // normalized MAC/IP keys to fail-close on trip
	UpdatedAt            string   `json:"updatedAt,omitempty"`
}

// AIGuardEvent records a patrol check, IP change, alert, kill-switch trip, or restore event.
type AIGuardEvent struct {
	Time        string `json:"time"`
	Kind        string `json:"kind"`     // patrol | ip_change | alert | killswitch_trip | killswitch_restore
	Severity    string `json:"severity"` // ok | info | warn | danger
	EgressIP    string `json:"egressIp,omitempty"`
	CountryCode string `json:"countryCode,omitempty"`
	PurityScore int    `json:"purityScore,omitempty"`
	ClaudeScore int    `json:"claudeScore,omitempty"`
	Message     string `json:"message"`
}

// AIGuardMonitorStatus holds runtime & persisted kill-switch state + restore snapshots.
type AIGuardMonitorStatus struct {
	LastCheckAt           string                        `json:"lastCheckAt,omitempty"`
	LastEgressIP          string                        `json:"lastEgressIp,omitempty"`
	LastCountryCode       string                        `json:"lastCountryCode,omitempty"`
	LastPurityScore       int                           `json:"lastPurityScore"`
	LastPurityGrade       string                        `json:"lastPurityGrade,omitempty"`
	LastClaudeScore       int                           `json:"lastClaudeScore"`
	LastClaudeGrade       string                        `json:"lastClaudeGrade,omitempty"`
	KillSwitchTripped     bool                          `json:"killSwitchTripped"`
	TrippedReason         string                        `json:"trippedReason,omitempty"`
	TrippedAt             string                        `json:"trippedAt,omitempty"`
	SavedDevicePolicies   map[string]DevicePolicyRecord `json:"savedDevicePolicies,omitempty"`
	SavedBlockedKeys      []string                      `json:"savedBlockedKeys,omitempty"`
	SavedAIDomainsBlocked bool                          `json:"savedAiDomainsBlocked,omitempty"`
}

// AIGuardMonitorState is persisted atomically in data/ai_guard_monitor.json.
type AIGuardMonitorState struct {
	Config AIGuardMonitorConfig `json:"config"`
	Status AIGuardMonitorStatus `json:"status"`
	Events []AIGuardEvent       `json:"events"`
}

var aiGuardMonitorMu sync.Mutex

func defaultAIGuardMonitorState() AIGuardMonitorState {
	return AIGuardMonitorState{
		Config: AIGuardMonitorConfig{
			Enabled:              false,
			IntervalMin:          15,
			MinPurityScore:       50,
			RequireClaudeOK:      true,
			AlertOnIPChange:      true,
			KillSwitchMode:       "alert_only",
			BlockAIDomainsOnTrip: true,
			ProtectedDeviceKeys:  []string{},
		},
		Status: AIGuardMonitorStatus{},
		Events: []AIGuardEvent{},
	}
}

func getAIGuardMonitorPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "ai_guard_monitor.json")
}

func normalizeAIGuardConfig(cfg *AIGuardMonitorConfig) {
	if cfg.IntervalMin < 5 {
		cfg.IntervalMin = 15
	}
	if cfg.IntervalMin > 1440 {
		cfg.IntervalMin = 1440
	}
	if cfg.MinPurityScore < 0 {
		cfg.MinPurityScore = 0
	}
	if cfg.MinPurityScore > 100 {
		cfg.MinPurityScore = 100
	}
	if cfg.KillSwitchMode != "strict_block" {
		cfg.KillSwitchMode = "alert_only"
	}
	seen := make(map[string]bool)
	cleaned := make([]string, 0, len(cfg.ProtectedDeviceKeys))
	for _, raw := range cfg.ProtectedDeviceKeys {
		if nk, _, ok := isValidDeviceKey(raw); ok && !seen[nk] {
			seen[nk] = true
			cleaned = append(cleaned, nk)
		}
	}
	cfg.ProtectedDeviceKeys = cleaned
}

func loadAIGuardMonitorState(cfgDir string) AIGuardMonitorState {
	aiGuardMonitorMu.Lock()
	defer aiGuardMonitorMu.Unlock()
	return loadAIGuardMonitorStateLocked(cfgDir)
}

func loadAIGuardMonitorStateLocked(cfgDir string) AIGuardMonitorState {
	st := defaultAIGuardMonitorState()
	b, err := os.ReadFile(getAIGuardMonitorPath(cfgDir))
	if err != nil || len(b) == 0 {
		return st
	}
	if json.Unmarshal(b, &st) != nil {
		return defaultAIGuardMonitorState()
	}
	normalizeAIGuardConfig(&st.Config)
	if st.Events == nil {
		st.Events = []AIGuardEvent{}
	}
	return st
}

func saveAIGuardMonitorStateLocked(cfgDir string, st AIGuardMonitorState) error {
	normalizeAIGuardConfig(&st.Config)
	if len(st.Events) > 50 {
		st.Events = st.Events[:50]
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getAIGuardMonitorPath(cfgDir), b, 0600)
}

func prependAIGuardEvent(st *AIGuardMonitorState, ev AIGuardEvent) {
	if ev.Time == "" {
		ev.Time = time.Now().Format("2006-01-02 15:04:05")
	}
	st.Events = append([]AIGuardEvent{ev}, st.Events...)
	if len(st.Events) > 50 {
		st.Events = st.Events[:50]
	}
}

func setDeviceKillSwitchProtection(cfgDir, normKey string, protected bool) error {
	aiGuardMonitorMu.Lock()
	defer aiGuardMonitorMu.Unlock()
	st := loadAIGuardMonitorStateLocked(cfgDir)
	exists := false
	next := make([]string, 0, len(st.Config.ProtectedDeviceKeys)+1)
	for _, k := range st.Config.ProtectedDeviceKeys {
		if k == normKey {
			exists = true
			if protected {
				next = append(next, k)
			}
			continue
		}
		next = append(next, k)
	}
	if protected && !exists {
		next = append(next, normKey)
	}
	st.Config.ProtectedDeviceKeys = next
	st.Config.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	return saveAIGuardMonitorStateLocked(cfgDir, st)
}

// patrolDecision summarizes pure deterministic risk evaluation for one patrol audit snapshot.
type patrolDecision struct {
	IPChanged      bool
	IPChangeReason string
	RiskTriggered  bool
	TriggerReason  string
	ShouldTripKS   bool
}

func evaluateGuardPatrolDecision(cfg AIGuardMonitorConfig, prevStatus AIGuardMonitorStatus, audit AIRiskAuditResponse) patrolDecision {
	var d patrolDecision
	curIP := strings.TrimSpace(audit.Purity.IP)
	curCC := strings.ToUpper(strings.TrimSpace(audit.Purity.CountryCode))

	if prevStatus.LastEgressIP != "" && curIP != "" && prevStatus.LastEgressIP != curIP {
		d.IPChanged = true
		d.IPChangeReason = fmt.Sprintf("代理出口 IP 变动：%s (%s) -> %s (%s)", prevStatus.LastEgressIP, prevStatus.LastCountryCode, curIP, curCC)
	}

	var reasons []string
	if audit.Claude.Vetoed {
		reasons = append(reasons, audit.Claude.VetoReason)
	}
	if audit.Purity.DNSBLListed > 0 {
		reasons = append(reasons, fmt.Sprintf("出口 IP (%s) 命中 %d 个 DNSBL 黑名单", curIP, audit.Purity.DNSBLListed))
	}
	if cfg.MinPurityScore > 0 && audit.Purity.Error == "" && audit.Purity.Score < cfg.MinPurityScore {
		reasons = append(reasons, fmt.Sprintf("IP 纯净度降至 %d/100（低于阈值 %d）", audit.Purity.Score, cfg.MinPurityScore))
	}
	if cfg.RequireClaudeOK && !audit.Claude.Vetoed && (audit.Claude.RiskLevel == "critical" || audit.Claude.RiskLevel == "high") {
		reasons = append(reasons, fmt.Sprintf("Claude 风控评级降为 %s（%d/100）", audit.Claude.Grade, audit.Claude.Score))
	}

	if len(reasons) > 0 {
		d.RiskTriggered = true
		d.TriggerReason = strings.Join(reasons, "；")
		if cfg.KillSwitchMode == "strict_block" && !prevStatus.KillSwitchTripped {
			d.ShouldTripKS = true
		}
	}
	return d
}

// applyKillSwitchRulesToModel adds or removes the managed daex:killswitch AI block rule cleanly.
func applyKillSwitchRulesToModel(model *DaeConfigModel, enable bool) {
	// Always remove existing daex:killswitch rules first (idempotent)
	filtered := make([]ConfigRouteRule, 0, len(model.RoutingRules)+1)
	for _, r := range model.RoutingRules {
		if strings.Contains(r.Comment, aiKillSwitchComment) {
			continue
		}
		filtered = append(filtered, r)
	}
	if !enable {
		model.RoutingRules = filtered
		return
	}

	// Insert AI kill-switch block rule right after private/dport(53)/mac rules
	insertIdx := 0
	for i, r := range filtered {
		if r.Disabled {
			continue
		}
		c := strings.ToLower(strings.TrimSpace(r.Condition))
		if strings.Contains(c, "geoip:private") || strings.Contains(c, "dport(53)") || strings.Contains(c, "pname(") || strings.Contains(c, "mac(") || strings.Contains(c, "sip(") {
			insertIdx = i + 1
			continue
		}
		break
	}
	ksRule := ConfigRouteRule{
		Condition: "domain(suffix: claude.ai, suffix: claude.com, suffix: anthropic.com, suffix: platform.claude.com, suffix: openai.com, suffix: chatgpt.com)",
		Target:    "block",
		Comment:   aiKillSwitchComment + " fail-closed AI protection",
	}
	next := make([]ConfigRouteRule, 0, len(filtered)+1)
	next = append(next, filtered[:insertIdx]...)
	next = append(next, ksRule)
	next = append(next, filtered[insertIdx:]...)
	model.RoutingRules = next
}

func kickConntrackForDevices(ctx context.Context, cfgDir string, deviceKeys []string) {
	if len(deviceKeys) == 0 {
		return
	}
	if _, err := exec.LookPath("conntrack"); err != nil {
		return
	}
	// Resolve MAC -> IP via live ARP table so conntrack -D -s <ip> works for MAC-keyed devices
	macToIP := make(map[string]string)
	for ip, entry := range readARPTable("/proc/net/arp") {
		if mk := normalizeDeviceKey(entry[0]); mk != "" && ip != "" {
			macToIP[mk] = ip
		}
	}
	seenIP := make(map[string]bool)
	for _, key := range deviceKeys {
		ip := ""
		if inferDeviceKeyType(key) == "ip" {
			ip = key
		} else {
			ip = macToIP[normalizeDeviceKey(key)]
		}
		if ip == "" || seenIP[ip] {
			continue
		}
		seenIP[ip] = true
		kCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_ = exec.CommandContext(kCtx, "conntrack", "-D", "-s", ip).Run()
		cancel()
	}
}

// tripAIKillSwitch enforces fail-closed protection atomically on protected devices & AI domains,
// saving an exact restore snapshot so restoreAIKillSwitch can revert cleanly.
func tripAIKillSwitch(ctx context.Context, o Options, reason string) error {
	cfgDir := filepath.Dir(o.DaeConfig)

	configWriteMu.Lock()
	defer configWriteMu.Unlock()

	aiGuardMonitorMu.Lock()
	st := loadAIGuardMonitorStateLocked(cfgDir)
	aiGuardMonitorMu.Unlock()

	if st.Status.KillSwitchTripped {
		return nil
	}

	raw, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		return fmt.Errorf("read config failed: %w", err)
	}
	model := parseDaeConfigToModel(string(raw))

	// 1. Snapshot & block protected LAN devices
	policies := loadDevicePolicies(cfgDir)
	savedPolicies := make(map[string]DevicePolicyRecord)
	blockedKeys := make([]string, 0, len(st.Config.ProtectedDeviceKeys))
	for _, k := range st.Config.ProtectedDeviceKeys {
		nk, kt, ok := isValidDeviceKey(k)
		if !ok {
			continue
		}
		if existing, exists := policies[nk]; exists {
			savedPolicies[nk] = existing
		}
		policies[nk] = DevicePolicyRecord{
			Key:       nk,
			KeyType:   kt,
			Policy:    "block",
			Alias:     savedPolicies[nk].Alias,
			UpdatedAt: time.Now().Format("2006-01-02 15:04:05"),
		}
		blockedKeys = append(blockedKeys, nk)
	}

	// Sync device policy rules into model
	managedRules := make([]ConfigRouteRule, 0, len(policies))
	for _, rec := range policies {
		if rec.Policy == "" || rec.Policy == "default" {
			continue
		}
		cond := ""
		if rec.KeyType == "mac" {
			cond = fmt.Sprintf("mac('%s')", rec.Key)
		} else {
			cond = fmt.Sprintf("sip(%s)", rec.Key)
		}
		managedRules = append(managedRules, ConfigRouteRule{
			Condition: cond,
			Target:    rec.Policy,
			Comment:   devicePolicyCommentPrefix + rec.Key,
		})
	}
	// Replace existing daex-dev rules in model
	nonDev := make([]ConfigRouteRule, 0, len(model.RoutingRules))
	for _, r := range model.RoutingRules {
		if strings.Contains(r.Comment, devicePolicyCommentPrefix) {
			continue
		}
		nonDev = append(nonDev, r)
	}
	insertIdx := 0
	for i, r := range nonDev {
		c := strings.ToLower(strings.TrimSpace(r.Condition))
		if strings.Contains(c, "geoip:private") || strings.Contains(c, "dport(53)") || strings.Contains(c, "pname(") {
			insertIdx = i + 1
			continue
		}
		break
	}
	merged := make([]ConfigRouteRule, 0, len(nonDev)+len(managedRules))
	merged = append(merged, nonDev[:insertIdx]...)
	merged = append(merged, managedRules...)
	merged = append(merged, nonDev[insertIdx:]...)
	model.RoutingRules = merged

	// 2. Optionally block AI domains globally until restored
	if st.Config.BlockAIDomainsOnTrip {
		applyKillSwitchRulesToModel(&model, true)
	}

	newContent := serializeModelToDae(model)
	if _, statErr := os.Stat(o.DaeBin); statErr == nil {
		if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
			return fmt.Errorf("dae validate failed: %s", msg)
		}
	}

	_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "ai-killswitch")
	if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
		return err
	}
	_ = saveDevicePolicies(cfgDir, policies)
	_ = reloadOrRestartDae(ctx, o.DaeService)
	kickConntrackForDevices(ctx, cfgDir, blockedKeys)

	aiGuardMonitorMu.Lock()
	st = loadAIGuardMonitorStateLocked(cfgDir)
	st.Status.KillSwitchTripped = true
	st.Status.TrippedReason = reason
	st.Status.TrippedAt = time.Now().Format("2006-01-02 15:04:05")
	st.Status.SavedDevicePolicies = savedPolicies
	st.Status.SavedBlockedKeys = blockedKeys
	st.Status.SavedAIDomainsBlocked = st.Config.BlockAIDomainsOnTrip
	prependAIGuardEvent(&st, AIGuardEvent{
		Kind:        "killswitch_trip",
		Severity:    "danger",
		EgressIP:    st.Status.LastEgressIP,
		CountryCode: st.Status.LastCountryCode,
		PurityScore: st.Status.LastPurityScore,
		ClaudeScore: st.Status.LastClaudeScore,
		Message:     fmt.Sprintf("严格防封熔断已触发（阻断 %d 台受保护设备%s）：%s", len(blockedKeys), func() string { if st.Config.BlockAIDomainsOnTrip { return " + AI 核心域名" }; return "" }(), reason),
	})
	_ = saveAIGuardMonitorStateLocked(cfgDir, st)
	aiGuardMonitorMu.Unlock()

	recordAudit(cfgDir, "system", "127.0.0.1", "ai_guard.killswitch_trip", reason, "ok")
	return nil
}

// restoreAIKillSwitch disarms an active kill-switch and restores prior device & AI routing policies.
func restoreAIKillSwitch(ctx context.Context, o Options, actor, clientIP string) error {
	cfgDir := filepath.Dir(o.DaeConfig)

	configWriteMu.Lock()
	defer configWriteMu.Unlock()

	aiGuardMonitorMu.Lock()
	st := loadAIGuardMonitorStateLocked(cfgDir)
	aiGuardMonitorMu.Unlock()

	raw, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		return fmt.Errorf("read config failed: %w", err)
	}
	model := parseDaeConfigToModel(string(raw))

	// 1. Remove AI kill-switch block rule
	applyKillSwitchRulesToModel(&model, false)

	// 2. Restore protected devices to their exact pre-trip policies
	policies := loadDevicePolicies(cfgDir)
	for _, k := range st.Status.SavedBlockedKeys {
		if prev, hadPrev := st.Status.SavedDevicePolicies[k]; hadPrev {
			policies[k] = prev
		} else {
			delete(policies, k)
		}
	}

	// Rebuild daex-dev rules in model cleanly
	nonDev := make([]ConfigRouteRule, 0, len(model.RoutingRules))
	for _, r := range model.RoutingRules {
		if strings.Contains(r.Comment, devicePolicyCommentPrefix) {
			continue
		}
		nonDev = append(nonDev, r)
	}
	managedRules := make([]ConfigRouteRule, 0, len(policies))
	for _, rec := range policies {
		if rec.Policy == "" || rec.Policy == "default" {
			continue
		}
		cond := fmt.Sprintf("sip(%s)", rec.Key)
		if rec.KeyType == "mac" {
			cond = fmt.Sprintf("mac('%s')", rec.Key)
		}
		managedRules = append(managedRules, ConfigRouteRule{
			Condition: cond,
			Target:    rec.Policy,
			Comment:   devicePolicyCommentPrefix + rec.Key,
		})
	}
	insertIdx := 0
	for i, r := range nonDev {
		c := strings.ToLower(strings.TrimSpace(r.Condition))
		if strings.Contains(c, "geoip:private") || strings.Contains(c, "dport(53)") || strings.Contains(c, "pname(") {
			insertIdx = i + 1
			continue
		}
		break
	}
	merged := make([]ConfigRouteRule, 0, len(nonDev)+len(managedRules))
	merged = append(merged, nonDev[:insertIdx]...)
	merged = append(merged, managedRules...)
	merged = append(merged, nonDev[insertIdx:]...)
	model.RoutingRules = merged

	newContent := serializeModelToDae(model)
	if _, statErr := os.Stat(o.DaeBin); statErr == nil {
		if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
			return fmt.Errorf("dae validate failed: %s", msg)
		}
	}
	if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
		return err
	}
	_ = saveDevicePolicies(cfgDir, policies)
	_ = reloadOrRestartDae(ctx, o.DaeService)

	aiGuardMonitorMu.Lock()
	st = loadAIGuardMonitorStateLocked(cfgDir)
	st.Status.KillSwitchTripped = false
	st.Status.TrippedReason = ""
	st.Status.TrippedAt = ""
	st.Status.SavedDevicePolicies = nil
	st.Status.SavedBlockedKeys = nil
	st.Status.SavedAIDomainsBlocked = false
	prependAIGuardEvent(&st, AIGuardEvent{
		Kind:        "killswitch_restore",
		Severity:    "ok",
		EgressIP:    st.Status.LastEgressIP,
		CountryCode: st.Status.LastCountryCode,
		PurityScore: st.Status.LastPurityScore,
		ClaudeScore: st.Status.LastClaudeScore,
		Message:     "已解除严格防封熔断，受保护设备与 AI 路由规则已无损恢复",
	})
	_ = saveAIGuardMonitorStateLocked(cfgDir, st)
	aiGuardMonitorMu.Unlock()

	recordAudit(cfgDir, actor, clientIP, "ai_guard.killswitch_restore", "restored", "ok")
	return nil
}

// runAIGuardPatrolOnce executes one patrol cycle, updates persisted state, dispatches alerts, and triggers kill-switch if configured.
func runAIGuardPatrolOnce(ctx context.Context, o Options, manual bool) (AIGuardMonitorState, patrolDecision) {
	cfgDir := filepath.Dir(o.DaeConfig)
	audit := runAIRiskAudit(ctx, o.DaeConfig, true)

	aiGuardMonitorMu.Lock()
	st := loadAIGuardMonitorStateLocked(cfgDir)
	prevStatus := st.Status
	dec := evaluateGuardPatrolDecision(st.Config, prevStatus, audit)

	nowStr := time.Now().Format("2006-01-02 15:04:05")
	st.Status.LastCheckAt = nowStr
	if audit.Purity.IP != "" {
		st.Status.LastEgressIP = audit.Purity.IP
		st.Status.LastCountryCode = audit.Purity.CountryCode
		st.Status.LastPurityScore = audit.Purity.Score
		st.Status.LastPurityGrade = audit.Purity.Grade
	}
	st.Status.LastClaudeScore = audit.Claude.Score
	st.Status.LastClaudeGrade = audit.Claude.Grade

	if dec.IPChanged {
		prependAIGuardEvent(&st, AIGuardEvent{
			Time:        nowStr,
			Kind:        "ip_change",
			Severity:    "warn",
			EgressIP:    audit.Purity.IP,
			CountryCode: audit.Purity.CountryCode,
			PurityScore: audit.Purity.Score,
			ClaudeScore: audit.Claude.Score,
			Message:     dec.IPChangeReason,
		})
	}
	if dec.RiskTriggered {
		prependAIGuardEvent(&st, AIGuardEvent{
			Time:        nowStr,
			Kind:        "alert",
			Severity:    "danger",
			EgressIP:    audit.Purity.IP,
			CountryCode: audit.Purity.CountryCode,
			PurityScore: audit.Purity.Score,
			ClaudeScore: audit.Claude.Score,
			Message:     "风控告警：" + dec.TriggerReason,
		})
	} else if manual || prevStatus.LastCheckAt == "" {
		prependAIGuardEvent(&st, AIGuardEvent{
			Time:        nowStr,
			Kind:        "patrol",
			Severity:    "ok",
			EgressIP:    audit.Purity.IP,
			CountryCode: audit.Purity.CountryCode,
			PurityScore: audit.Purity.Score,
			ClaudeScore: audit.Claude.Score,
			Message:     fmt.Sprintf("巡检通过：出口 %s (%s) · 纯净度 %d (%s) · Claude %d (%s)", audit.Purity.IP, audit.Purity.CountryCode, audit.Purity.Score, audit.Purity.Grade, audit.Claude.Score, audit.Claude.Grade),
		})
	}
	_ = saveAIGuardMonitorStateLocked(cfgDir, st)
	cfgCopy := st.Config
	aiGuardMonitorMu.Unlock()

	// Dispatch external alerts (Telegram/Feishu/Bark/Webhook) outside mutex
	if dec.IPChanged && cfgCopy.AlertOnIPChange {
		emitAlert(cfgDir, "ai_guard_ip", "ai_ip_"+audit.Purity.IP, "daeX 出口 IP 变动告警", dec.IPChangeReason)
	}
	if dec.RiskTriggered {
		emitAlert(cfgDir, "ai_guard_risk", "ai_risk_"+audit.Purity.IP, "daeX AI 风控红线告警", dec.TriggerReason)
	}

	// Execute Strict Kill-Switch if triggered
	if dec.ShouldTripKS {
		if err := tripAIKillSwitch(ctx, o, dec.TriggerReason); err != nil {
			log.Printf("[AIGuard] kill-switch trip failed: %v", err)
		}
	}

	return loadAIGuardMonitorState(cfgDir), dec
}

// startAIGuardPatrolWatcher runs the background periodic AI/IP patrol loop.
func startAIGuardPatrolWatcher(ctx context.Context, o Options) {
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		cfgDir := filepath.Dir(o.DaeConfig)
		var lastRun time.Time

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			st := loadAIGuardMonitorState(cfgDir)
			if !st.Config.Enabled {
				continue
			}
			interval := time.Duration(st.Config.IntervalMin) * time.Minute
			if !lastRun.IsZero() && time.Since(lastRun) < interval {
				continue
			}
			lastRun = time.Now()
			pCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
			runAIGuardPatrolOnce(pCtx, o, false)
			cancel()
		}
	}()
}

func handleGetAIGuardMonitor(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		st := loadAIGuardMonitorState(cfgDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": st.Config,
			"status": st.Status,
			"events": st.Events,
		})
	}
}

func handleSaveAIGuardMonitor(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req AIGuardMonitorConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		normalizeAIGuardConfig(&req)
		req.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")

		aiGuardMonitorMu.Lock()
		st := loadAIGuardMonitorStateLocked(cfgDir)
		st.Config = req
		err := saveAIGuardMonitorStateLocked(cfgDir, st)
		aiGuardMonitorMu.Unlock()
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "ai_guard.monitor_save", fmt.Sprintf("enabled=%v mode=%s minPurity=%d devices=%d", req.Enabled, req.KillSwitchMode, req.MinPurityScore, len(req.ProtectedDeviceKeys)), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": st.Config,
			"status": st.Status,
			"events": st.Events,
		})
	}
}

func handleRunAIGuardPatrolNow(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		st, dec := runAIGuardPatrolOnce(ctx, o, true)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":            true,
			"config":        st.Config,
			"status":        st.Status,
			"events":        st.Events,
			"riskTriggered": dec.RiskTriggered,
			"triggerReason": dec.TriggerReason,
		})
	}
}

func handleTripAIGuardKillSwitch(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Reason string `json:"reason"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		reason := strings.TrimSpace(req.Reason)
		if reason == "" {
			reason = "管理员手动触发紧急防封熔断"
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		if err := tripAIKillSwitch(ctx, o, reason); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		st := loadAIGuardMonitorState(filepath.Dir(o.DaeConfig))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": st.Config,
			"status": st.Status,
			"events": st.Events,
		})
	}
}

func handleRestoreAIGuardKillSwitch(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		if err := restoreAIKillSwitch(ctx, o, actor, clientIP); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		st := loadAIGuardMonitorState(cfgDir)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"config": st.Config,
			"status": st.Status,
			"events": st.Events,
		})
	}
}
