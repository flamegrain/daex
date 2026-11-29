package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookieName = "daex_session"
	sessionTTL        = 24 * time.Hour
	hashIterations    = 10000
)

type authSession struct {
	Username  string
	ExpiresAt time.Time
}

var (
	authMu       sync.RWMutex
	authSessions = make(map[string]authSession)
)

func generateRandomHex(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashPasswordWithSalt(password, salt string) string {
	key := []byte(salt)
	sum := []byte(password)
	for i := 0; i < hashIterations; i++ {
		mac := hmac.New(sha256.New, key)
		mac.Write(sum)
		sum = mac.Sum(nil)
	}
	return fmt.Sprintf("sha256$%s$%s", salt, hex.EncodeToString(sum))
}

func hashPassword(password string) string {
	return hashPasswordWithSalt(password, generateRandomHex(16))
}

func verifyPassword(u WebUIUserConfig, candidate string) bool {
	if strings.HasPrefix(u.PasswordHash, "sha256$") {
		parts := strings.Split(u.PasswordHash, "$")
		if len(parts) == 3 {
			expected := hashPasswordWithSalt(candidate, parts[1])
			return subtle.ConstantTimeCompare([]byte(expected), []byte(u.PasswordHash)) == 1
		}
	}
	// Legacy plaintext compatibility
	if u.Password != "" {
		return subtle.ConstantTimeCompare([]byte(u.Password), []byte(candidate)) == 1
	}
	return false
}

func createSession(username string) string {
	token := generateRandomHex(32)
	authMu.Lock()
	authSessions[token] = authSession{
		Username:  username,
		ExpiresAt: time.Now().Add(sessionTTL),
	}
	// Opportunistic cleanup of expired sessions
	now := time.Now()
	for k, s := range authSessions {
		if now.After(s.ExpiresAt) {
			delete(authSessions, k)
		}
	}
	authMu.Unlock()
	return token
}

func getSessionFromRequest(r *http.Request) (authSession, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return authSession{}, false
	}
	authMu.RLock()
	sess, ok := authSessions[c.Value]
	authMu.RUnlock()
	if !ok || time.Now().After(sess.ExpiresAt) {
		if ok {
			authMu.Lock()
			delete(authSessions, c.Value)
			authMu.Unlock()
		}
		return authSession{}, false
	}
	return sess, true
}

func deleteSessionFromRequest(r *http.Request) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return
	}
	authMu.Lock()
	delete(authSessions, c.Value)
	authMu.Unlock()
}

func isPrivateOrLoopbackIP(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func authMiddleware(o Options, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		u := loadWebUIUser(cfgDir)

		// Enforce LAN-only access if enabled
		if u.LanOnly && !isPrivateOrLoopbackIP(r.RemoteAddr) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error": "已开启仅局域网访问限制，拒绝公网来源请求",
				})
				return
			}
			http.Error(w, "403 Forbidden: LAN-only access is enabled", http.StatusForbidden)
			return
		}

		// Public endpoints that do not require an authenticated session
		p := r.URL.Path
		if !strings.HasPrefix(p, "/api/") ||
			p == "/api/health" ||
			p == "/api/auth/login" ||
			p == "/api/auth/logout" ||
			p == "/api/auth/me" {
			next.ServeHTTP(w, r)
			return
		}

		if _, ok := getSessionFromRequest(r); !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":     "请先登录 daeX 控制台",
				"needLogin": true,
			})
			return
		}

		next.ServeHTTP(w, r)
	})
}

func handleAuthMe(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		u := loadWebUIUser(cfgDir)
		sess, ok := getSessionFromRequest(r)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"authenticated": false,
				"lanOnly":       u.LanOnly,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated":     true,
			"username":          sess.Username,
			"isDefaultPassword": verifyPassword(u, "admin123"),
			"lanOnly":           u.LanOnly,
		})
	}
}

func handleAuthLogin(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的登录请求参数"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		u := loadWebUIUser(cfgDir)

		if strings.TrimSpace(req.Username) != u.Username || !verifyPassword(u, req.Password) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "用户名或密码错误"})
			return
		}

		token := createSession(u.Username)
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(sessionTTL.Seconds()),
		})

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                true,
			"username":          u.Username,
			"isDefaultPassword": verifyPassword(u, "admin123"),
			"lanOnly":           u.LanOnly,
		})
	}
}

func handleAuthLogout() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deleteSessionFromRequest(r)
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
