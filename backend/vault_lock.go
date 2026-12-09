package main

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	vaultFormatVersion = "daex-vault-v1"
	vaultKDFName       = "pbkdf2-sha256"
	vaultKDFIter       = 210000
	vaultSaltBytes     = 16
	vaultKeyBytes      = 32
	maxCloudPullBytes  = 24 << 20 // 24 MiB cap on encrypted cloud backup
)

// EncryptedVaultEnvelope is a self-describing, authenticated AES-256-GCM container.
type EncryptedVaultEnvelope struct {
	Format    string `json:"format"`
	KDF       string `json:"kdf"`
	Iter      int    `json:"iter"`
	SaltB64   string `json:"salt"`
	NonceB64  string `json:"nonce"`
	CipherB64 string `json:"ciphertext"`
	CreatedAt string `json:"createdAt"`
}

// VaultSealedBundle holds sensitive configs encrypted inside vault_sealed.enc.json.
type VaultSealedBundle struct {
	ConfigDae     string            `json:"configDae"`
	ExtraData     map[string]string `json:"extraData,omitempty"`
	SealedAt      string            `json:"sealedAt"`
	Hostname      string            `json:"hostname,omitempty"`
}

// VaultState tracks whether anti-loss PIN lock is enabled and currently locked.
// Plaintext PIN is NEVER persisted to disk.
type VaultState struct {
	Enabled    bool   `json:"enabled"`
	LockOnBoot bool   `json:"lockOnBoot"`
	Locked     bool   `json:"locked"`
	LockedAt   string `json:"lockedAt,omitempty"`
	UpdatedAt  string `json:"updatedAt,omitempty"`
}

// CloudSyncConfig stores WebDAV endpoint credentials & E2E encryption passphrase locally (0600).
type CloudSyncConfig struct {
	Enabled     bool   `json:"enabled"`
	Provider    string `json:"provider"` // webdav
	EndpointURL string `json:"endpointUrl"`
	RemotePath  string `json:"remotePath"`
	Username    string `json:"username"`
	Password    string `json:"password,omitempty"`
	Passphrase  string `json:"passphrase,omitempty"`
	LastPushAt  string `json:"lastPushAt,omitempty"`
	LastPullAt  string `json:"lastPullAt,omitempty"`
	LastStatus  string `json:"lastStatus,omitempty"`
	UpdatedAt   string `json:"updatedAt,omitempty"`
}

// CloudSyncPublic redacts password & E2E passphrase before sending to the frontend.
type CloudSyncPublic struct {
	Enabled       bool   `json:"enabled"`
	Provider      string `json:"provider"`
	EndpointURL   string `json:"endpointUrl"`
	RemotePath    string `json:"remotePath"`
	Username      string `json:"username"`
	HasPassword   bool   `json:"hasPassword"`
	HasPassphrase bool   `json:"hasPassphrase"`
	LastPushAt    string `json:"lastPushAt,omitempty"`
	LastPullAt    string `json:"lastPullAt,omitempty"`
	LastStatus    string `json:"lastStatus,omitempty"`
}

var vaultMu sync.Mutex

// encryptVaultPayload encrypts arbitrary bytes using PBKDF2-HMAC-SHA256 + AES-256-GCM.
func encryptVaultPayload(plaintext []byte, secret string) ([]byte, error) {
	if len(strings.TrimSpace(secret)) < 4 {
		return nil, errors.New("PIN 或加密口令长度至少需要 4 位")
	}
	salt := make([]byte, vaultSaltBytes)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	key, err := pbkdf2.Key(sha256.New, secret, salt, vaultKDFIter, vaultKeyBytes)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, []byte(vaultFormatVersion))
	env := EncryptedVaultEnvelope{
		Format:    vaultFormatVersion,
		KDF:       vaultKDFName,
		Iter:      vaultKDFIter,
		SaltB64:   base64.StdEncoding.EncodeToString(salt),
		NonceB64:  base64.StdEncoding.EncodeToString(nonce),
		CipherB64: base64.StdEncoding.EncodeToString(ciphertext),
		CreatedAt: time.Now().Format(time.RFC3339),
	}
	return json.MarshalIndent(env, "", "  ")
}

// decryptVaultPayload verifies and decrypts an EncryptedVaultEnvelope JSON payload.
func decryptVaultPayload(envelopeBytes []byte, secret string) ([]byte, error) {
	var env EncryptedVaultEnvelope
	if err := json.Unmarshal(envelopeBytes, &env); err != nil {
		return nil, errors.New("加密数据格式无效")
	}
	if env.Format != vaultFormatVersion || env.KDF != vaultKDFName || env.Iter < 10000 {
		return nil, errors.New("不支持的加密容器版本")
	}
	salt, err := base64.StdEncoding.DecodeString(env.SaltB64)
	if err != nil || len(salt) < 8 {
		return nil, errors.New("加密盐值损坏")
	}
	nonce, err := base64.StdEncoding.DecodeString(env.NonceB64)
	if err != nil {
		return nil, errors.New("加密随机数损坏")
	}
	ct, err := base64.StdEncoding.DecodeString(env.CipherB64)
	if err != nil {
		return nil, errors.New("密文数据损坏")
	}
	key, err := pbkdf2.Key(sha256.New, secret, salt, env.Iter, vaultKeyBytes)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(nonce) != gcm.NonceSize() {
		return nil, errors.New("加密随机数长度不匹配")
	}
	plain, err := gcm.Open(nil, nonce, ct, []byte(vaultFormatVersion))
	if err != nil {
		return nil, errors.New("PIN 码或加密口令错误，解密校验未通过")
	}
	return plain, nil
}

func getVaultDataDir(cfgDir string) string {
	d := filepath.Join(cfgDir, "data")
	_ = os.MkdirAll(d, 0700)
	return d
}

func getVaultStatePath(cfgDir string) string {
	return filepath.Join(getVaultDataDir(cfgDir), "vault_state.json")
}

func getVaultSealedPath(cfgDir string) string {
	return filepath.Join(getVaultDataDir(cfgDir), "vault_sealed.enc.json")
}

func getCloudSyncPath(cfgDir string) string {
	return filepath.Join(getVaultDataDir(cfgDir), "cloud_sync.json")
}

func loadVaultState(cfgDir string) VaultState {
	var st VaultState
	if b, err := os.ReadFile(getVaultStatePath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveVaultState(cfgDir string, st VaultState) error {
	st.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getVaultStatePath(cfgDir), b, 0600)
}

func loadCloudSyncConfig(cfgDir string) CloudSyncConfig {
	cfg := CloudSyncConfig{
		Provider:   "webdav",
		RemotePath: "daex-backup.enc",
	}
	if b, err := os.ReadFile(getCloudSyncPath(cfgDir)); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	if cfg.Provider == "" {
		cfg.Provider = "webdav"
	}
	if cfg.RemotePath == "" {
		cfg.RemotePath = "daex-backup.enc"
	}
	return cfg
}

func saveCloudSyncConfig(cfgDir string, cfg CloudSyncConfig) error {
	cfg.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(getCloudSyncPath(cfgDir), b, 0600)
}

func toCloudSyncPublic(c CloudSyncConfig) CloudSyncPublic {
	return CloudSyncPublic{
		Enabled:       c.Enabled,
		Provider:      c.Provider,
		EndpointURL:   c.EndpointURL,
		RemotePath:    c.RemotePath,
		Username:      c.Username,
		HasPassword:   c.Password != "",
		HasPassphrase: c.Passphrase != "",
		LastPushAt:    c.LastPushAt,
		LastPullAt:    c.LastPullAt,
		LastStatus:    c.LastStatus,
	}
}

func buildLockedDirectConfig(origContent string) string {
	model := parseDaeConfigToModel(origContent)
	// Strip all subscriptions, nodes, and groups so stolen hardware leaks ZERO secrets!
	model.Subscriptions = nil
	model.Nodes = nil
	model.Groups = nil
	model.RoutingRules = []ConfigRouteRule{
		{Condition: "pname(NetworkManager, systemd-resolved, dnsmasq)", Target: "must_direct"},
		{Condition: "fallback", Target: "direct"},
	}
	return "# daeX Anti-Loss Vault LOCKED — Unlock with PIN in daeX Console\n" + serializeModelToDae(model)
}

func sealSensitiveVaultBundle(cfgDir string, o Options, pin string) error {
	cfgBytes, err := os.ReadFile(o.DaeConfig)
	if err != nil {
		return fmt.Errorf("读取主配置文件失败: %w", err)
	}
	extra := make(map[string]string)
	intelPath := filepath.Join(getVaultDataDir(cfgDir), "guard_intel.json")
	if ib, rErr := os.ReadFile(intelPath); rErr == nil && len(ib) > 0 {
		extra["guard_intel.json"] = string(ib)
	}
	host, _ := os.Hostname()
	bundle := VaultSealedBundle{
		ConfigDae: string(cfgBytes),
		ExtraData: extra,
		SealedAt:  time.Now().Format(time.RFC3339),
		Hostname:  host,
	}
	plain, err := json.Marshal(bundle)
	if err != nil {
		return err
	}
	enc, err := encryptVaultPayload(plain, pin)
	if err != nil {
		return err
	}
	return atomicWriteFile(getVaultSealedPath(cfgDir), enc, 0600)
}

func engageVaultLock(ctx context.Context, cfgDir string, o Options) error {
	vaultMu.Lock()
	defer vaultMu.Unlock()

	st := loadVaultState(cfgDir)
	if !st.Enabled {
		return errors.New("防丢 PIN 锁尚未启用")
	}
	if _, err := os.Stat(getVaultSealedPath(cfgDir)); err != nil {
		return errors.New("未找到加密保险箱文件，无法锁定")
	}
	if st.Locked {
		return nil
	}

	origBytes, _ := os.ReadFile(o.DaeConfig)
	sanitized := buildLockedDirectConfig(string(origBytes))

	configWriteMu.Lock()
	writeErr := atomicWriteFile(o.DaeConfig, []byte(sanitized), 0600)
	configWriteMu.Unlock()
	if writeErr != nil {
		return writeErr
	}
	// Scrub plaintext threat-intel API keys while locked
	_ = os.Remove(filepath.Join(getVaultDataDir(cfgDir), "guard_intel.json"))
	_ = reloadOrRestartDae(ctx, o.DaeService)

	st.Locked = true
	st.LockedAt = time.Now().Format("2006-01-02 15:04:05")
	return saveVaultState(cfgDir, st)
}

func unlockVaultWithPIN(ctx context.Context, cfgDir string, o Options, pin string) error {
	vaultMu.Lock()
	defer vaultMu.Unlock()

	encBytes, err := os.ReadFile(getVaultSealedPath(cfgDir))
	if err != nil {
		return errors.New("未找到加密保险箱文件")
	}
	plain, err := decryptVaultPayload(encBytes, pin)
	if err != nil {
		return err
	}
	var bundle VaultSealedBundle
	if err := json.Unmarshal(plain, &bundle); err != nil || strings.TrimSpace(bundle.ConfigDae) == "" {
		return errors.New("解密后的保险箱内容损坏")
	}

	configWriteMu.Lock()
	writeErr := atomicWriteFile(o.DaeConfig, []byte(bundle.ConfigDae), 0600)
	configWriteMu.Unlock()
	if writeErr != nil {
		return writeErr
	}
	for fname, content := range bundle.ExtraData {
		clean := filepath.Base(fname)
		if clean == "guard_intel.json" {
			_ = atomicWriteFile(filepath.Join(getVaultDataDir(cfgDir), clean), []byte(content), 0600)
		}
	}
	_ = reloadOrRestartDae(ctx, o.DaeService)

	st := loadVaultState(cfgDir)
	st.Locked = false
	st.LockedAt = ""
	return saveVaultState(cfgDir, st)
}

// applyVaultColdStartGuard automatically engages anti-loss locked mode on cold boot
// when the user explicitly enabled Enabled + LockOnBoot.
func applyVaultColdStartGuard(ctx context.Context, o Options) {
	cfgDir := filepath.Dir(o.DaeConfig)
	st := loadVaultState(cfgDir)
	if !st.Enabled || !st.LockOnBoot || st.Locked {
		return
	}
	if err := engageVaultLock(ctx, cfgDir, o); err != nil {
		log.Printf("[vault] cold-start lock failed: %v", err)
	} else {
		log.Printf("[vault] cold-start anti-loss lock engaged; awaiting PIN unlock")
	}
}

func buildCloudObjectURL(endpoint, remotePath string) (string, error) {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return "", errors.New("请先填写 WebDAV 同步地址")
	}
	u, err := url.Parse(ep)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("WebDAV 地址格式无效，需以 https:// 或 http:// 开头")
	}
	rp := strings.TrimLeft(strings.TrimSpace(remotePath), "/")
	if rp == "" {
		rp = "daex-backup.enc"
	}
	base := strings.TrimRight(ep, "/")
	return base + "/" + rp, nil
}

func pushEncryptedCloudSnapshot(ctx context.Context, cfgDir string, o Options, cfg CloudSyncConfig, passphrase string) (int, error) {
	targetURL, err := buildCloudObjectURL(cfg.EndpointURL, cfg.RemotePath)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(passphrase) == "" {
		passphrase = cfg.Passphrase
	}
	if len(strings.TrimSpace(passphrase)) < 6 {
		return 0, errors.New("端到端加密同步口令至少需要 6 位字符")
	}

	archiveBytes, _, err := buildSystemSnapshotArchive(o)
	if err != nil {
		return 0, fmt.Errorf("构建整机快照失败: %w", err)
	}
	encBytes, err := encryptVaultPayload(archiveBytes, passphrase)
	if err != nil {
		return 0, err
	}

	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, http.MethodPut, targetURL, bytes.NewReader(encBytes))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.Username != "" || cfg.Password != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}

	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("连接 WebDAV 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return 0, fmt.Errorf("WebDAV 上传返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	cfg.LastPushAt = time.Now().Format("2006-01-02 15:04:05")
	cfg.LastStatus = fmt.Sprintf("上传成功 (%d 字节密文)", len(encBytes))
	_ = saveCloudSyncConfig(cfgDir, cfg)
	return len(encBytes), nil
}

func pullEncryptedCloudSnapshot(ctx context.Context, cfgDir string, o Options, cfg CloudSyncConfig, passphrase string) ([]string, error) {
	targetURL, err := buildCloudObjectURL(cfg.EndpointURL, cfg.RemotePath)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(passphrase) == "" {
		passphrase = cfg.Passphrase
	}
	if len(strings.TrimSpace(passphrase)) < 4 {
		return nil, errors.New("请提供端到端解密口令")
	}

	c, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	if cfg.Username != "" || cfg.Password != "" {
		req.SetBasicAuth(cfg.Username, cfg.Password)
	}

	client := &http.Client{Timeout: 25 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("拉取云端快照失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("WebDAV 下载返回 HTTP %d", resp.StatusCode)
	}

	encBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxCloudPullBytes))
	if err != nil {
		return nil, err
	}
	archiveBytes, err := decryptVaultPayload(encBytes, passphrase)
	if err != nil {
		return nil, err
	}
	restored, err := extractAndRestoreSnapshotArchive(ctx, o, bytes.NewReader(archiveBytes), "pre-cloud-restore")
	if err != nil {
		return nil, err
	}
	_ = reloadOrRestartDae(ctx, o.DaeService)

	cfg.LastPullAt = time.Now().Format("2006-01-02 15:04:05")
	cfg.LastStatus = fmt.Sprintf("解密恢复成功 (%d 个文件)", len(restored))
	_ = saveCloudSyncConfig(cfgDir, cfg)
	return restored, nil
}

// --- HTTP Handlers ---

func handleVaultStatus(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    true,
			"vault": loadVaultState(cfgDir),
			"cloud": toCloudSyncPublic(loadCloudSyncConfig(cfgDir)),
		})
	}
}

func handleVaultEnable(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PIN        string `json:"pin"`
			LockOnBoot bool   `json:"lockOnBoot"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效请求参数"})
			return
		}
		pin := strings.TrimSpace(req.PIN)
		if len(pin) < 4 || len(pin) > 32 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "PIN 码长度需为 4 至 32 位"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		if loadVaultState(cfgDir).Locked {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请先解锁当前保险箱后再修改 PIN"})
			return
		}
		if err := sealSensitiveVaultBundle(cfgDir, o, pin); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "加密封存配置失败: " + err.Error()})
			return
		}
		st := VaultState{
			Enabled:    true,
			LockOnBoot: req.LockOnBoot,
			Locked:     false,
		}
		if err := saveVaultState(cfgDir, st); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "vault.enable", fmt.Sprintf("lockOnBoot=%v", req.LockOnBoot), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"vault":   st,
			"message": "防丢 PIN 加密保险箱已启用，当前敏感节点与密钥已用 AES-256-GCM 封存",
		})
	}
}

func handleVaultLock(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfgDir := filepath.Dir(o.DaeConfig)
		if err := engageVaultLock(r.Context(), cfgDir, o); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "vault.lock", "manual", "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"vault":   loadVaultState(cfgDir),
			"message": "设备已进入防丢锁定直连态，磁盘明文节点与密钥已安全清除",
		})
	}
}

func handleVaultUnlock(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PIN string `json:"pin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.PIN) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请输入解锁 PIN 码"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		if err := unlockVaultWithPIN(r.Context(), cfgDir, o, strings.TrimSpace(req.PIN)); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "vault.unlock", "ok", "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"vault":   loadVaultState(cfgDir),
			"message": "PIN 校验通过，已恢复完整节点配置并重载 dae 核心",
		})
	}
}

func handleVaultDisable(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PIN string `json:"pin"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		cfgDir := filepath.Dir(o.DaeConfig)
		st := loadVaultState(cfgDir)
		if st.Locked {
			if err := unlockVaultWithPIN(r.Context(), cfgDir, o, strings.TrimSpace(req.PIN)); err != nil {
				writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "设备处于锁定态，关闭前需校验正确 PIN: " + err.Error()})
				return
			}
		}
		_ = os.Remove(getVaultSealedPath(cfgDir))
		next := VaultState{Enabled: false, LockOnBoot: false, Locked: false}
		_ = saveVaultState(cfgDir, next)
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "vault.disable", "ok", "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"vault":   next,
			"message": "已关闭防丢 PIN 安全锁",
		})
	}
}

func handleVaultCloudConfig(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CloudSyncConfig
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的云同步配置"})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		cur := loadCloudSyncConfig(cfgDir)
		cur.Enabled = req.Enabled
		cur.Provider = "webdav"
		cur.EndpointURL = strings.TrimSpace(req.EndpointURL)
		if strings.TrimSpace(req.RemotePath) != "" {
			cur.RemotePath = strings.TrimSpace(req.RemotePath)
		}
		cur.Username = strings.TrimSpace(req.Username)
		if req.Password != "" {
			cur.Password = req.Password
		}
		if req.Passphrase != "" {
			if len(strings.TrimSpace(req.Passphrase)) < 6 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "端到端加密口令至少需要 6 位字符"})
				return
			}
			cur.Passphrase = req.Passphrase
		}
		if err := saveCloudSyncConfig(cfgDir, cur); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "vault.cloud.config", "endpoint="+cur.EndpointURL, "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"cloud":   toCloudSyncPublic(cur),
			"message": "端到端加密云同步配置已保存",
		})
	}
}

func handleVaultCloudPush(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Passphrase string `json:"passphrase"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadCloudSyncConfig(cfgDir)
		size, err := pushEncryptedCloudSnapshot(r.Context(), cfgDir, o, cfg, req.Passphrase)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "vault.cloud.push", fmt.Sprintf("bytes=%d", size), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"bytes":   size,
			"cloud":   toCloudSyncPublic(loadCloudSyncConfig(cfgDir)),
			"message": fmt.Sprintf("整机配置已端到端加密上传（%d 字节密文）", size),
		})
	}
}

func handleVaultCloudPull(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Passphrase string `json:"passphrase"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		cfgDir := filepath.Dir(o.DaeConfig)
		cfg := loadCloudSyncConfig(cfgDir)
		restored, err := pullEncryptedCloudSnapshot(r.Context(), cfgDir, o, cfg, req.Passphrase)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "vault.cloud.pull", fmt.Sprintf("files=%d", len(restored)), "ok")
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"restored": restored,
			"cloud":    toCloudSyncPublic(loadCloudSyncConfig(cfgDir)),
			"message":  fmt.Sprintf("已从云端解密并恢复 %d 个配置文件，dae 核心已重载生效", len(restored)),
		})
	}
}
