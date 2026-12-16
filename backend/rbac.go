package main

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// RBACUser represents a secondary sub-account with restricted privileges ("viewer" or "operator").
type RBACUser struct {
	Username     string `json:"username"`
	Role         string `json:"role"` // "viewer" | "operator"
	PasswordHash string `json:"passwordHash,omitempty"`
	Salt         string `json:"salt,omitempty"`
	TokenVersion int    `json:"tokenVersion"`
	CreatedAt    string `json:"createdAt,omitempty"`
}

// RBACUserPublic redacts password hashes/salts for UI listing.
type RBACUserPublic struct {
	Username  string `json:"username"`
	Role      string `json:"role"`
	CreatedAt string `json:"createdAt,omitempty"`
}

var rbacMu sync.RWMutex

func getRBACUsersPath(cfgDir string) string {
	dataDir := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(dataDir, 0700)
	return filepath.Join(dataDir, "rbac_users.json")
}

func loadRBACUsers(cfgDir string) []RBACUser {
	rbacMu.RLock()
	defer rbacMu.RUnlock()
	var list []RBACUser
	if b, err := os.ReadFile(getRBACUsersPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &list)
	}
	if list == nil {
		list = make([]RBACUser, 0)
	}
	return list
}

func saveRBACUsers(cfgDir string, list []RBACUser) error {
	rbacMu.Lock()
	defer rbacMu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].Username < list[j].Username })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getRBACUsersPath(cfgDir), b, 0600)
}

func findRBACUser(cfgDir, username string) (RBACUser, bool) {
	uName := strings.TrimSpace(username)
	for _, u := range loadRBACUsers(cfgDir) {
		if u.Username == uName {
			return u, true
		}
	}
	return RBACUser{}, false
}

func verifyRBACPassword(u RBACUser, plain string) bool {
	if u.PasswordHash == "" || u.Salt == "" {
		return false
	}
	candidate := hashPasswordWithSalt(plain, u.Salt)
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(u.PasswordHash)) == 1
}

// isRolePermitted enforces RBAC permissions for viewer and operator accounts.
// Admin always passes; viewer is strictly GET-only (non-sensitive); operator can run probes, switch mode, refresh subs.
func isRolePermitted(role, method, path string) bool {
	switch role {
	case "", "admin":
		return true
	case "viewer":
		if method != http.MethodGet {
			// Allow pure read-only diagnostic POSTs that don't mutate state
			switch path {
			case "/api/diagnostics/domain-check",
				"/api/diagnostics/unlock-check",
				"/api/diagnostics/ip-purity",
				"/api/diagnostics/ai-risk-audit",
				"/api/diagnostics/dns-leak",
				"/api/diagnostics/dns-upstreams",
				"/api/diagnostics/route-simulate",
				"/api/diagnostics/connectivity",
				"/api/nodes/inspect",
				"/api/nodes/benchmark",
				"/api/routing/trace",
				"/api/routing/lint",
				"/api/mosdns/test-integration":
				return true
			}
			return false
		}
		// Block sensitive secret/token endpoints from viewer
		switch path {
		case "/api/settings/export-token",
			"/api/settings/quick-token",
			"/api/settings/rbac",
			"/api/system/snapshot/export",
			"/api/guard/history/export":
			return false
		}
		return true
	case "operator":
		if method == http.MethodGet {
			switch path {
			case "/api/settings/export-token",
				"/api/settings/quick-token",
				"/api/settings/rbac",
				"/api/system/snapshot/export":
				return false
			}
			return true
		}
		switch path {
		case "/api/routing/mode",
			"/api/nodes/select",
			"/api/nodes/ping",
			"/api/nodes/inspect",
			"/api/nodes/benchmark",
			"/api/nodes/benchmark/deep",
			"/api/subscriptions/refresh",
			"/api/subscriptions/auto-refresh-now",
			"/api/diagnostics/connectivity",
			"/api/diagnostics/domain-check",
			"/api/diagnostics/unlock-check",
			"/api/diagnostics/ip-purity",
			"/api/diagnostics/ai-risk-audit",
			"/api/guard/monitor/run",
			"/api/diagnostics/dns-leak",
			"/api/diagnostics/dns-upstreams",
			"/api/diagnostics/route-simulate",
			"/api/routing/trace",
			"/api/routing/lint",
			"/api/conntrack/kill":
			return true
		}
		return false
	default:
		return false
	}
}

func handleListRBACUsers(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := loadRBACUsers(filepath.Dir(o.DaeConfig))
		pub := make([]RBACUserPublic, 0, len(raw))
		for _, u := range raw {
			pub = append(pub, RBACUserPublic{
				Username:  u.Username,
				Role:      u.Role,
				CreatedAt: u.CreatedAt,
			})
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"users": pub,
		})
	}
}

func handleCreateRBACUser(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Role     string `json:"role"` // "viewer" | "operator"
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		uname := strings.TrimSpace(req.Username)
		role := strings.ToLower(strings.TrimSpace(req.Role))
		if len(uname) < 2 || len(uname) > 32 || strings.ContainsAny(uname, "| \t\r\n") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid username (2-32 chars, no spaces)"})
			return
		}
		if role != "viewer" && role != "operator" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "role must be viewer or operator"})
			return
		}
		if len(req.Password) < 6 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "password must be at least 6 characters"})
			return
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		adminUser := loadWebUIUser(cfgDir)
		if uname == adminUser.Username {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot overwrite primary admin username"})
			return
		}

		salt := generateRandomHex(16)
		hash := hashPasswordWithSalt(req.Password, salt)

		list := loadRBACUsers(cfgDir)
		updated := false
		for i := range list {
			if list[i].Username == uname {
				list[i].Role = role
				list[i].Salt = salt
				list[i].PasswordHash = hash
				list[i].TokenVersion++
				updated = true
				break
			}
		}
		if !updated {
			list = append(list, RBACUser{
				Username:     uname,
				Role:         role,
				Salt:         salt,
				PasswordHash: hash,
				TokenVersion: 1,
				CreatedAt:    time.Now().Format("2006-01-02 15:04:05"),
			})
		}
		if err := saveRBACUsers(cfgDir, list); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "rbac.upsert", fmt.Sprintf("user=%s role=%s", uname, role), "ok")
		handleListRBACUsers(o)(w, r)
	}
}

func handleDeleteRBACUser(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		uname := strings.TrimSpace(r.PathValue("username"))
		cfgDir := filepath.Dir(o.DaeConfig)
		list := loadRBACUsers(cfgDir)
		next := make([]RBACUser, 0, len(list))
		for _, u := range list {
			if u.Username != uname {
				next = append(next, u)
			}
		}
		if err := saveRBACUsers(cfgDir, next); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "rbac.delete", "user="+uname, "ok")
		handleListRBACUsers(o)(w, r)
	}
}
