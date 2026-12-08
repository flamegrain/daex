package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookieName  = "daex_session"
	sessionTTL         = 24 * time.Hour
	hashIterations     = 10000
	loginMaxFailures   = 10
	loginFailureWindow = 5 * time.Minute
)

type authSession struct {
	Username  string
	Role      string // "admin" | "operator" | "viewer"
	ExpiresAt time.Time
}

type loginAttemptRecord struct {
	Failures    int
	WindowStart time.Time
	BlockedUntil time.Time
}

var (
	authMu         sync.RWMutex
	revokedTokens  = make(map[string]time.Time)
	sessionSecrets = make(map[string][]byte)

	loginRateMu   sync.Mutex
	loginAttempts = make(map[string]*loginAttemptRecord)
)

func loadOrCreateSessionSecret(cfgDir string) []byte {
	authMu.RLock()
	if s, ok := sessionSecrets[cfgDir]; ok && len(s) >= 32 {
		authMu.RUnlock()
		return s
	}
	authMu.RUnlock()

	authMu.Lock()
	defer authMu.Unlock()
	if s, ok := sessionSecrets[cfgDir]; ok && len(s) >= 32 {
		return s
	}

	secretPath := filepath.Join(cfgDir, "data", ".session_secret")
	if raw, err := os.ReadFile(secretPath); err == nil {
		trimmed := strings.TrimSpace(string(raw))
		if b, decErr := hex.DecodeString(trimmed); decErr == nil && len(b) >= 32 {
			sessionSecrets[cfgDir] = b
			return b
		}
	}

	newKey := make([]byte, 32)
	_, _ = rand.Read(newKey)
	_ = atomicWriteFile(secretPath, []byte(hex.EncodeToString(newKey)), 0600)
	sessionSecrets[cfgDir] = newKey
	return newKey
}

func signSessionToken(cfgDir, username string, tokenVersion int, expiresAt time.Time) string {
	secret := loadOrCreateSessionSecret(cfgDir)
	nonce := generateRandomHex(8)
	payload := fmt.Sprintf("%s|%d|%d|%s", username, tokenVersion, expiresAt.Unix(), nonce)
	encoded := base64.RawURLEncoding.EncodeToString([]byte(payload))
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(encoded))
	sig := hex.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig
}

func verifySessionToken(cfgDir, token string, u WebUIUserConfig) (authSession, bool) {
	encoded, sigHex, ok := strings.Cut(strings.TrimSpace(token), ".")
	if !ok || encoded == "" || sigHex == "" {
		return authSession{}, false
	}

	authMu.RLock()
	if exp, revoked := revokedTokens[token]; revoked && time.Now().Before(exp) {
		authMu.RUnlock()
		return authSession{}, false
	}
	authMu.RUnlock()

	secret := loadOrCreateSessionSecret(cfgDir)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(encoded))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sigHex), []byte(expectedSig)) != 1 {
		return authSession{}, false
	}

	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return authSession{}, false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) < 3 {
		return authSession{}, false
	}
	username := parts[0]
	ver, err1 := strconv.Atoi(parts[1])
	expUnix, err2 := strconv.ParseInt(parts[2], 10, 64)
	if err1 != nil || err2 != nil {
		return authSession{}, false
	}
	expiresAt := time.Unix(expUnix, 0)
	if time.Now().After(expiresAt) {
		return authSession{}, false
	}
	if username == u.Username && ver == u.TokenVersion {
		return authSession{Username: username, Role: "admin", ExpiresAt: expiresAt}, true
	}
	if sub, found := findRBACUser(cfgDir, username); found && ver == sub.TokenVersion {
		return authSession{Username: sub.Username, Role: sub.Role, ExpiresAt: expiresAt}, true
	}
	return authSession{}, false
}

func clientIPKey(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}

func checkLoginRateLimit(ip string) (blocked bool, retryAfterSec int) {
	loginRateMu.Lock()
	defer loginRateMu.Unlock()
	rec, ok := loginAttempts[ip]
	if !ok {
		return false, 0
	}
	now := time.Now()
	if !rec.BlockedUntil.IsZero() && now.Before(rec.BlockedUntil) {
		sec := int(time.Until(rec.BlockedUntil).Seconds())
		if sec < 1 {
			sec = 1
		}
		return true, sec
	}
	if now.Sub(rec.WindowStart) > loginFailureWindow {
		delete(loginAttempts, ip)
	}
	return false, 0
}

func pruneExpiredLoginAttemptsLocked(now time.Time) {
	for k, r := range loginAttempts {
		blockActive := !r.BlockedUntil.IsZero() && now.Before(r.BlockedUntil)
		if !blockActive && now.Sub(r.WindowStart) > loginFailureWindow {
			delete(loginAttempts, k)
		}
	}
}

func isSecureRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func recordLoginFailure(ip string) {
	loginRateMu.Lock()
	defer loginRateMu.Unlock()
	now := time.Now()
	if len(loginAttempts) > 64 {
		pruneExpiredLoginAttemptsLocked(now)
	}
	rec, ok := loginAttempts[ip]
	if !ok || now.Sub(rec.WindowStart) > loginFailureWindow {
		loginAttempts[ip] = &loginAttemptRecord{Failures: 1, WindowStart: now}
		return
	}
	rec.Failures++
	if rec.Failures >= loginMaxFailures {
		rec.BlockedUntil = now.Add(loginFailureWindow)
	}
}

func clearLoginFailures(ip string) {
	loginRateMu.Lock()
	delete(loginAttempts, ip)
	loginRateMu.Unlock()
}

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

func createSession(cfgDir string, u WebUIUserConfig) string {
	return signSessionToken(cfgDir, u.Username, u.TokenVersion, time.Now().Add(sessionTTL))
}

func getSessionFromRequest(r *http.Request, cfgDir string, u WebUIUserConfig) (authSession, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return authSession{}, false
	}
	return verifySessionToken(cfgDir, c.Value, u)
}

func deleteSessionFromRequest(r *http.Request) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return
	}
	now := time.Now()
	authMu.Lock()
	revokedTokens[c.Value] = now.Add(sessionTTL)
	if len(revokedTokens) > 64 {
		for k, exp := range revokedTokens {
			if now.After(exp) {
				delete(revokedTokens, k)
			}
		}
	}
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

		// Enforce LAN-only access if enabled (optionally permitting Tailscale 100.64.0.0/10 & fd7a:115c:a1e0::/48)
		allowed := isPrivateOrLoopbackIP(r.RemoteAddr) || (u.AllowTailscale && isTailscaleIP(r.RemoteAddr))
		if u.LanOnly && !allowed {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusForbidden, map[string]any{
					"error": "已开启仅局域网访问限制，拒绝公网来源请求",
				})
				return
			}
			http.Error(w, "403 Forbidden: LAN-only access is enabled", http.StatusForbidden)
			return
		}

		// Public or independently token-authenticated endpoints
		p := r.URL.Path
		if !strings.HasPrefix(p, "/api/") ||
			p == "/api/health" ||
			p == "/api/auth/login" ||
			p == "/api/auth/logout" ||
			p == "/api/auth/me" ||
			p == "/api/sub/export" ||
			strings.HasPrefix(p, "/api/quick/") {
			next.ServeHTTP(w, r)
			return
		}

		sess, ok := getSessionFromRequest(r, cfgDir, u)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error":     "请先登录 daeX 控制台",
				"needLogin": true,
			})
			return
		}
		if !isRolePermitted(sess.Role, r.Method, p) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"error": fmt.Sprintf("当前账号角色 (%s) 无权执行此操作", sess.Role),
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
		sess, ok := getSessionFromRequest(r, cfgDir, u)
		if !ok {
			writeJSON(w, http.StatusOK, map[string]any{
				"authenticated":  false,
				"lanOnly":        u.LanOnly,
				"allowTailscale": u.AllowTailscale,
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"authenticated":     true,
			"username":          sess.Username,
			"role":              sess.Role,
			"isDefaultPassword": sess.Role == "admin" && verifyPassword(u, "admin123"),
			"lanOnly":           u.LanOnly,
			"allowTailscale":    u.AllowTailscale,
		})
	}
}

func handleAuthLogin(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := clientIPKey(r.RemoteAddr)
		if blocked, retrySec := checkLoginRateLimit(ip); blocked {
			writeJSON(w, http.StatusTooManyRequests, map[string]any{
				"error": fmt.Sprintf("登录失败次数过多，请 %d 秒后再试", retrySec),
			})
			return
		}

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

		uname := strings.TrimSpace(req.Username)
		authedRole := ""
		tokenVer := 0
		isDefPwd := false
		if uname == u.Username && verifyPassword(u, req.Password) {
			authedRole = "admin"
			tokenVer = u.TokenVersion
			isDefPwd = verifyPassword(u, "admin123")
		} else if sub, found := findRBACUser(cfgDir, uname); found && verifyRBACPassword(sub, req.Password) {
			authedRole = sub.Role
			tokenVer = sub.TokenVersion
		}
		if authedRole == "" {
			recordLoginFailure(ip)
			recordAudit(cfgDir, uname, ip, "auth.login", "Invalid username or password", "error")
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "用户名或密码错误"})
			return
		}

		clearLoginFailures(ip)
		recordAudit(cfgDir, uname, ip, "auth.login", "Authenticated ("+authedRole+")", "ok")
		token := signSessionToken(cfgDir, uname, tokenVer, time.Now().Add(sessionTTL))
		http.SetCookie(w, &http.Cookie{
			Name:     sessionCookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			Secure:   isSecureRequest(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(sessionTTL.Seconds()),
		})

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":                true,
			"username":          uname,
			"role":              authedRole,
			"isDefaultPassword": isDefPwd,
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
			Secure:   isSecureRequest(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
