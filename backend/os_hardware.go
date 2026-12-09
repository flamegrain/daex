package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// HardwareLEDNode represents a discoverable Linux sysfs LED under /sys/class/leds.
type HardwareLEDNode struct {
	Name          string `json:"name"`
	Path          string `json:"path"`
	Color         string `json:"color"` // green | amber | red | blue | white | unknown
	Brightness    int    `json:"brightness"`
	MaxBrightness int    `json:"maxBrightness"`
	Trigger       string `json:"trigger"`
}

// HardwareSwitchInfo describes a detected physical GPIO / input slider switch (e.g. Cudy TR3000 side switch).
type HardwareSwitchInfo struct {
	Available  bool   `json:"available"`
	DevicePath string `json:"devicePath,omitempty"`
	Label      string `json:"label,omitempty"`
	State      string `json:"state"` // on | off | unknown
}

// HardwareConfig stores user preferences for physical switch actions and LED status mapping.
type HardwareConfig struct {
	SwitchAction string `json:"switchAction"` // ai_guard | tailscale | disabled
	LEDEnabled   bool   `json:"ledEnabled"`
	LEDGreenName string `json:"ledGreenName,omitempty"`
	LEDWarnName  string `json:"ledWarnName,omitempty"`
	LEDRedName   string `json:"ledRedName,omitempty"`
	UpdatedAt    string `json:"updatedAt,omitempty"`
}

type HardwareStatusResponse struct {
	Available       bool               `json:"available"`
	Switch          HardwareSwitchInfo `json:"switch"`
	LEDs            []HardwareLEDNode  `json:"leds"`
	Config          HardwareConfig     `json:"config"`
	CurrentLEDState string             `json:"currentLedState"` // green_ok | yellow_warn | red_alert | off
	LastSwitchEvent string             `json:"lastSwitchEvent,omitempty"`
}

var (
	hwMu              sync.RWMutex
	hwCurrentLEDState = "off"
	hwLastSwitchEvent = ""
)

func classifyLEDColor(name string) string {
	low := strings.ToLower(name)
	switch {
	case strings.Contains(low, "green") || strings.Contains(low, "ok"):
		return "green"
	case strings.Contains(low, "amber") || strings.Contains(low, "yellow") || strings.Contains(low, "orange"):
		return "amber"
	case strings.Contains(low, "red") || strings.Contains(low, "err") || strings.Contains(low, "alert"):
		return "red"
	case strings.Contains(low, "blue") || strings.Contains(low, "wifi") || strings.Contains(low, "wlan"):
		return "blue"
	case strings.Contains(low, "white") || strings.Contains(low, "power") || strings.Contains(low, "sys"):
		return "white"
	default:
		return "unknown"
	}
}

func parseSysfsActiveTrigger(raw string) string {
	for _, tok := range strings.Fields(raw) {
		if strings.HasPrefix(tok, "[") && strings.HasSuffix(tok, "]") {
			return strings.TrimSuffix(strings.TrimPrefix(tok, "["), "]")
		}
	}
	return strings.TrimSpace(raw)
}

func discoverSysfsLEDs(baseDir string) []HardwareLEDNode {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return []HardwareLEDNode{}
	}
	var out []HardwareLEDNode
	for _, e := range entries {
		name := e.Name()
		// Skip virtual keyboard/input LEDs on desktop/VM hosts
		low := strings.ToLower(name)
		if strings.HasPrefix(low, "input") && (strings.Contains(low, "capslock") || strings.Contains(low, "numlock") || strings.Contains(low, "scrolllock")) {
			continue
		}
		dir := filepath.Join(baseDir, name)
		br := 0
		maxBr := 255
		trig := "none"
		if b, rErr := os.ReadFile(filepath.Join(dir, "brightness")); rErr == nil {
			br, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		}
		if b, rErr := os.ReadFile(filepath.Join(dir, "max_brightness")); rErr == nil {
			if v, cErr := strconv.Atoi(strings.TrimSpace(string(b))); cErr == nil && v > 0 {
				maxBr = v
			}
		}
		if b, rErr := os.ReadFile(filepath.Join(dir, "trigger")); rErr == nil {
			trig = parseSysfsActiveTrigger(string(b))
		}
		out = append(out, HardwareLEDNode{
			Name:          name,
			Path:          dir,
			Color:         classifyLEDColor(name),
			Brightness:    br,
			MaxBrightness: maxBr,
			Trigger:       trig,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func detectPhysicalSwitch() HardwareSwitchInfo {
	entries, err := os.ReadDir("/sys/class/input")
	if err != nil {
		return HardwareSwitchInfo{Available: false, State: "unknown"}
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "event") {
			continue
		}
		nameBytes, rErr := os.ReadFile(filepath.Join("/sys/class/input", e.Name(), "device", "name"))
		if rErr != nil {
			continue
		}
		label := strings.TrimSpace(string(nameBytes))
		low := strings.ToLower(label)
		if strings.Contains(low, "gpio") || strings.Contains(low, "switch") || strings.Contains(low, "slider") || strings.Contains(low, "mode") {
			return HardwareSwitchInfo{
				Available:  true,
				DevicePath: filepath.Join("/dev/input", e.Name()),
				Label:      label,
				State:      "unknown",
			}
		}
	}
	return HardwareSwitchInfo{Available: false, State: "unknown"}
}

func getHardwareConfigPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "hardware_config.json")
}

func loadHardwareConfig(cfgDir string) HardwareConfig {
	cfg := HardwareConfig{
		SwitchAction: "ai_guard",
		LEDEnabled:   detectInitSystem() == InitProcd,
	}
	if b, err := os.ReadFile(getHardwareConfigPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	switch cfg.SwitchAction {
	case "ai_guard", "tailscale", "disabled":
	default:
		cfg.SwitchAction = "ai_guard"
	}
	return cfg
}

func saveHardwareConfig(cfgDir string, cfg HardwareConfig) error {
	switch cfg.SwitchAction {
	case "ai_guard", "tailscale", "disabled":
	default:
		cfg.SwitchAction = "ai_guard"
	}
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getHardwareConfigPath(cfgDir), b, 0600)
}

func pickLEDNameByColor(leds []HardwareLEDNode, configured, wantColor string) string {
	if configured != "" {
		for _, l := range leds {
			if l.Name == configured {
				return l.Name
			}
		}
	}
	for _, l := range leds {
		if l.Color == wantColor {
			return l.Name
		}
	}
	return ""
}

func writeLEDHardware(baseDir, ledName, trigger string, brightness int, delayOnMs, delayOffMs int) {
	if ledName == "" {
		return
	}
	// Guard against path traversal
	clean := filepath.Base(ledName)
	dir := filepath.Join(baseDir, clean)
	if _, err := os.Stat(dir); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "trigger"), []byte(trigger), 0644)
	if trigger == "timer" && delayOnMs > 0 && delayOffMs > 0 {
		_ = os.WriteFile(filepath.Join(dir, "delay_on"), []byte(strconv.Itoa(delayOnMs)), 0644)
		_ = os.WriteFile(filepath.Join(dir, "delay_off"), []byte(strconv.Itoa(delayOffMs)), 0644)
	} else {
		_ = os.WriteFile(filepath.Join(dir, "brightness"), []byte(strconv.Itoa(brightness)), 0644)
	}
}

// applyLEDStatus maps logical daeX health ("green_ok" | "yellow_warn" | "red_alert" | "off")
// to physical router LEDs under baseDir (normally "/sys/class/leds"). Silently no-ops if no LEDs exist.
func applyLEDStatus(baseDir string, cfg HardwareConfig, state string) {
	hwMu.Lock()
	hwCurrentLEDState = state
	hwMu.Unlock()

	leds := discoverSysfsLEDs(baseDir)
	if len(leds) == 0 {
		return
	}
	greenName := pickLEDNameByColor(leds, cfg.LEDGreenName, "green")
	if greenName == "" {
		greenName = pickLEDNameByColor(leds, "", "white")
	}
	if greenName == "" {
		greenName = leds[0].Name
	}
	warnName := pickLEDNameByColor(leds, cfg.LEDWarnName, "amber")
	redName := pickLEDNameByColor(leds, cfg.LEDRedName, "red")

	// Reset managed LEDs first
	for _, name := range []string{greenName, warnName, redName} {
		if name != "" {
			writeLEDHardware(baseDir, name, "none", 0, 0, 0)
		}
	}

	switch state {
	case "green_ok":
		writeLEDHardware(baseDir, greenName, "none", 255, 0, 0)
	case "yellow_warn":
		if warnName != "" {
			writeLEDHardware(baseDir, warnName, "timer", 255, 650, 650)
		} else {
			writeLEDHardware(baseDir, greenName, "timer", 255, 650, 650)
		}
	case "red_alert":
		if redName != "" {
			writeLEDHardware(baseDir, redName, "timer", 255, 160, 160)
		} else if warnName != "" {
			writeLEDHardware(baseDir, warnName, "timer", 255, 160, 160)
		} else {
			writeLEDHardware(baseDir, greenName, "timer", 255, 160, 160)
		}
	}
}

func computeCurrentLogicalLEDState(ctx context.Context, o Options) string {
	cfgDir := filepath.Dir(o.DaeConfig)
	if loadVaultState(cfgDir).Locked {
		return "yellow_warn"
	}
	if getCaptiveBypassSnapshot().Active {
		return "yellow_warn"
	}
	if !osServiceIsActive(ctx, o.DaeService) {
		return "red_alert"
	}
	if loadAIGuardMonitorState(cfgDir).Status.KillSwitchTripped {
		return "red_alert"
	}
	return "green_ok"
}

// startHardwareDaemon periodically synchronizes router LED status when LED hardware is present.
// On VMs / servers without router LEDs it exits immediately with zero overhead.
func startHardwareDaemon(ctx context.Context, o Options) {
	leds := discoverSysfsLEDs("/sys/class/leds")
	if len(leds) == 0 {
		return
	}
	cfgDir := filepath.Dir(o.DaeConfig)
	log.Printf("[os-hardware] detected %d router LEDs; starting LED status sync loop", len(leds))
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		syncOnce := func() {
			cfg := loadHardwareConfig(cfgDir)
			if !cfg.LEDEnabled {
				return
			}
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			state := computeCurrentLogicalLEDState(c, o)
			cancel()
			applyLEDStatus("/sys/class/leds", cfg, state)
		}
		syncOnce()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				syncOnce()
			}
		}
	}()
}

// --- HTTP Handlers ---

func handleOSHardwareStatus(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		leds := discoverSysfsLEDs("/sys/class/leds")
		sw := detectPhysicalSwitch()
		cfg := loadHardwareConfig(cfgDir)

		hwMu.RLock()
		curLED := hwCurrentLEDState
		lastEv := hwLastSwitchEvent
		hwMu.RUnlock()

		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true,
			"hardware": HardwareStatusResponse{
				Available:       sw.Available || len(leds) > 0,
				Switch:          sw,
				LEDs:            leds,
				Config:          cfg,
				CurrentLEDState: curLED,
				LastSwitchEvent: lastEv,
			},
		})
	}
}

func handleOSHardwareConfigUpdate(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req HardwareConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的硬件配置参数"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		if err := saveHardwareConfig(cfgDir, req); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "保存硬件配置失败: " + err.Error()})
			return
		}
		saved := loadHardwareConfig(cfgDir)
		if saved.LEDEnabled {
			applyLEDStatus("/sys/class/leds", saved, computeCurrentLogicalLEDState(r.Context(), o))
		} else {
			applyLEDStatus("/sys/class/leds", saved, "off")
		}

		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "os.hardware.config", fmt.Sprintf("switch=%s led=%v", saved.SwitchAction, saved.LEDEnabled), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"config":  saved,
			"message": "硬件拨钮与 LED 状态灯配置已保存",
		})
	}
}

func handleOSHardwareLEDTest(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			State string `json:"state"` // green_ok | yellow_warn | red_alert | off
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的测试指令"})
			return
		}
		switch req.State {
		case "green_ok", "yellow_warn", "red_alert", "off":
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "不支持的 LED 状态"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadHardwareConfig(cfgDir)
		applyLEDStatus("/sys/class/leds", cfg, req.State)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"state": req.State,
		})
	}
}
