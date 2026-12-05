package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxAuditEntries = 200

type AuditEntry struct {
	Timestamp string `json:"timestamp"`
	Actor     string `json:"actor"`
	ClientIP  string `json:"clientIp"`
	Action    string `json:"action"`
	Detail    string `json:"detail"`
	Result    string `json:"result"` // "ok" or "error"
}

var auditMu sync.Mutex

func getAuditLogPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "audit_log.json")
}

func loadAuditEntriesLocked(cfgDir string) []AuditEntry {
	p := getAuditLogPath(cfgDir)
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		return []AuditEntry{}
	}
	var list []AuditEntry
	if json.Unmarshal(b, &list) != nil || list == nil {
		return []AuditEntry{}
	}
	return list
}

func recordAudit(cfgDir, actor, clientIP, action, detail, result string) {
	if strings.TrimSpace(cfgDir) == "" {
		return
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	if strings.TrimSpace(result) == "" {
		result = "ok"
	}
	entry := AuditEntry{
		Timestamp: time.Now().Format("2006-01-02 15:04:05"),
		Actor:     actor,
		ClientIP:  clientIP,
		Action:    action,
		Detail:    detail,
		Result:    result,
	}

	auditMu.Lock()
	defer auditMu.Unlock()
	list := loadAuditEntriesLocked(cfgDir)
	// Prepend newest first
	list = append([]AuditEntry{entry}, list...)
	if len(list) > maxAuditEntries {
		list = list[:maxAuditEntries]
	}
	if b, err := json.MarshalIndent(list, "", "  "); err == nil {
		_ = atomicWriteFile(getAuditLogPath(cfgDir), b, 0600)
	}
}

func auditActorFromRequest(r *http.Request, cfgDir string) (actor string, ip string) {
	ip = ""
	if r != nil {
		ip = clientIPKey(r.RemoteAddr)
		u := loadWebUIUser(cfgDir)
		if sess, ok := getSessionFromRequest(r, cfgDir, u); ok && sess.Username != "" {
			return sess.Username, ip
		}
		return u.Username, ip
	}
	return "system", ip
}

func handleGetAuditLogs(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := 100
		if q := r.URL.Query().Get("limit"); q != "" {
			if n, err := strconv.Atoi(q); err == nil && n > 0 && n <= maxAuditEntries {
				limit = n
			}
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		auditMu.Lock()
		list := loadAuditEntriesLocked(cfgDir)
		auditMu.Unlock()

		if len(list) > limit {
			list = list[:limit]
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"total":   len(list),
			"entries": list,
		})
	}
}

func handleClearAuditLogs(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		auditMu.Lock()
		_ = atomicWriteFile(getAuditLogPath(cfgDir), []byte("[]"), 0600)
		auditMu.Unlock()

		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "audit.clear", "Cleared admin audit log history", "ok")
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
