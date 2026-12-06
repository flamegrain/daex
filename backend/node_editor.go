package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// NodeStructuredParams exposes editable protocol fields parsed from any standard proxy URI.
type NodeStructuredParams struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	Protocol      string `json:"protocol"` // vless | vmess | trojan | ss | hysteria2 | tuic | socks5 | http
	Host          string `json:"host"`
	Port          int    `json:"port"`
	UUID          string `json:"uuid,omitempty"`
	Password      string `json:"password,omitempty"`
	Method        string `json:"method,omitempty"` // SS cipher
	Security      string `json:"security,omitempty"` // none | tls | reality
	SNI           string `json:"sni,omitempty"`
	Flow          string `json:"flow,omitempty"`
	Fingerprint   string `json:"fingerprint,omitempty"`
	RealityPubKey string `json:"realityPubKey,omitempty"`
	RealitySID    string `json:"realitySid,omitempty"`
	Network       string `json:"network,omitempty"` // tcp | ws | grpc | httpupgrade
	Path          string `json:"path,omitempty"`
	HostHeader    string `json:"hostHeader,omitempty"`
	AllowInsecure bool   `json:"allowInsecure,omitempty"`
	RawURL        string `json:"rawUrl,omitempty"`
}

func parseNodeURIToParams(key, rawURL string) (NodeStructuredParams, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || strings.Contains(rawURL, "->") {
		return NodeStructuredParams{}, fmt.Errorf("chain or empty node URI is not editable in structured form")
	}
	scheme, rest, ok := strings.Cut(rawURL, "://")
	if !ok {
		return NodeStructuredParams{}, fmt.Errorf("invalid URI format")
	}
	proto := strings.ToLower(strings.TrimSpace(scheme))
	if proto == "hy2" {
		proto = "hysteria2"
	}
	p := NodeStructuredParams{
		Key:      key,
		Protocol: proto,
		Network:  "tcp",
		Security: "none",
		RawURL:   rawURL,
	}

	switch proto {
	case "vmess":
		b64 := rest
		if idx := strings.Index(b64, "#"); idx != -1 {
			if frag, err := url.QueryUnescape(b64[idx+1:]); err == nil && frag != "" {
				p.Name = frag
			}
			b64 = b64[:idx]
		}
		dec, err := base64DecodeString(b64)
		if err != nil {
			return p, fmt.Errorf("failed to decode vmess payload: %w", err)
		}
		var vm map[string]any
		if err := json.Unmarshal(dec, &vm); err != nil {
			return p, fmt.Errorf("invalid vmess json: %w", err)
		}
		if s, ok := vm["ps"].(string); ok && s != "" {
			p.Name = s
		}
		if s, ok := vm["add"].(string); ok {
			p.Host = s
		}
		switch pv := vm["port"].(type) {
		case float64:
			p.Port = int(pv)
		case string:
			p.Port, _ = strconv.Atoi(pv)
		}
		if s, ok := vm["id"].(string); ok {
			p.UUID = s
		}
		if s, ok := vm["net"].(string); ok && s != "" {
			p.Network = s
		}
		if s, ok := vm["path"].(string); ok {
			p.Path = s
		}
		if s, ok := vm["host"].(string); ok {
			p.HostHeader = s
		}
		if s, ok := vm["sni"].(string); ok {
			p.SNI = s
		}
		if s, ok := vm["tls"].(string); ok && strings.EqualFold(s, "tls") {
			p.Security = "tls"
		}
		return p, nil

	case "ss":
		u, err := url.Parse(rawURL)
		if err != nil {
			return p, err
		}
		p.Name = u.Fragment
		if u.Hostname() != "" {
			p.Host = u.Hostname()
			p.Port, _ = strconv.Atoi(u.Port())
			if u.User != nil {
				userStr := u.User.Username()
				if pass, hasPass := u.User.Password(); hasPass {
					p.Method = userStr
					p.Password = pass
				} else if dec, decErr := base64DecodeString(userStr); decErr == nil {
					p.Method, p.Password, _ = strings.Cut(string(dec), ":")
				}
			}
		} else {
			// Legacy full-base64 SS URI
			body := rest
			if idx := strings.Index(body, "#"); idx != -1 {
				p.Name, _ = url.QueryUnescape(body[idx+1:])
				body = body[:idx]
			}
			dec, err := base64DecodeString(body)
			if err != nil {
				return p, err
			}
			cred, hostPort, ok2 := strings.Cut(string(dec), "@")
			if !ok2 {
				return p, fmt.Errorf("invalid ss payload")
			}
			p.Method, p.Password, _ = strings.Cut(cred, ":")
			h, pt, _ := strings.Cut(hostPort, ":")
			p.Host = h
			p.Port, _ = strconv.Atoi(pt)
		}
		return p, nil

	case "vless", "trojan", "hysteria2", "tuic", "socks5", "http", "https":
		u, err := url.Parse(rawURL)
		if err != nil {
			return p, err
		}
		p.Name = u.Fragment
		p.Host = u.Hostname()
		p.Port, _ = strconv.Atoi(u.Port())
		if u.User != nil {
			user := u.User.Username()
			pass, hasPass := u.User.Password()
			switch proto {
			case "vless", "tuic":
				p.UUID = user
				p.Password = pass
			case "trojan", "hysteria2":
				p.Password = user
				if hasPass && pass != "" {
					p.Password = user + ":" + pass
				}
			default:
				p.UUID = user
				p.Password = pass
			}
		}
		q := u.Query()
		sec := strings.ToLower(q.Get("security"))
		if sec != "" {
			p.Security = sec
		} else if proto == "trojan" || proto == "hysteria2" || proto == "tuic" || proto == "https" {
			p.Security = "tls"
		}
		p.SNI = firstNonEmpty(q.Get("sni"), q.Get("peer"), q.Get("servername"))
		p.Flow = q.Get("flow")
		p.Fingerprint = q.Get("fp")
		p.RealityPubKey = q.Get("pbk")
		p.RealitySID = q.Get("sid")
		p.Network = firstNonEmpty(q.Get("type"), q.Get("net"), "tcp")
		p.Path = firstNonEmpty(q.Get("path"), q.Get("serviceName"))
		p.HostHeader = q.Get("host")
		p.AllowInsecure = q.Get("allowInsecure") == "1" || q.Get("insecure") == "1" || strings.EqualFold(q.Get("skip-cert-verify"), "true")
		return p, nil
	}

	return p, fmt.Errorf("unsupported protocol %q", proto)
}

func buildNodeURIFromParams(p NodeStructuredParams) (string, error) {
	proto := strings.ToLower(strings.TrimSpace(p.Protocol))
	host := strings.TrimSpace(p.Host)
	if host == "" || p.Port < 1 || p.Port > 65535 {
		return "", fmt.Errorf("valid host and port (1-65535) are required")
	}
	name := strings.TrimSpace(p.Name)
	frag := ""
	if name != "" {
		frag = "#" + url.PathEscape(name)
	}

	switch proto {
	case "vmess":
		if strings.TrimSpace(p.UUID) == "" {
			return "", fmt.Errorf("uuid is required for vmess")
		}
		doc := map[string]any{
			"v":    "2",
			"ps":   name,
			"add":  host,
			"port": strconv.Itoa(p.Port),
			"id":   strings.TrimSpace(p.UUID),
			"aid":  "0",
			"net":  firstNonEmpty(p.Network, "tcp"),
			"type": "none",
			"host": strings.TrimSpace(p.HostHeader),
			"path": strings.TrimSpace(p.Path),
			"tls":  "",
			"sni":  strings.TrimSpace(p.SNI),
		}
		if p.Security == "tls" {
			doc["tls"] = "tls"
		}
		b, _ := json.Marshal(doc)
		return proto + "://" + base64.StdEncoding.EncodeToString(b), nil

	case "ss":
		if strings.TrimSpace(p.Method) == "" || strings.TrimSpace(p.Password) == "" {
			return "", fmt.Errorf("method and password are required for ss")
		}
		cred := base64.RawURLEncoding.EncodeToString([]byte(p.Method + ":" + p.Password))
		return fmt.Sprintf("%s://%s@%s:%d%s", proto, cred, host, p.Port, frag), nil

	case "vless", "trojan", "hysteria2", "tuic", "socks5", "http", "https":
		u := &url.URL{
			Scheme:   proto,
			Host:     fmt.Sprintf("%s:%d", host, p.Port),
			Fragment: name,
		}
		switch proto {
		case "vless":
			if strings.TrimSpace(p.UUID) == "" {
				return "", fmt.Errorf("uuid is required for vless")
			}
			u.User = url.User(strings.TrimSpace(p.UUID))
		case "trojan", "hysteria2":
			if strings.TrimSpace(p.Password) == "" {
				return "", fmt.Errorf("password is required for %s", proto)
			}
			u.User = url.User(strings.TrimSpace(p.Password))
		case "tuic":
			if strings.TrimSpace(p.UUID) == "" {
				return "", fmt.Errorf("uuid is required for tuic")
			}
			u.User = url.UserPassword(strings.TrimSpace(p.UUID), strings.TrimSpace(p.Password))
		default:
			if strings.TrimSpace(p.UUID) != "" {
				u.User = url.UserPassword(strings.TrimSpace(p.UUID), strings.TrimSpace(p.Password))
			}
		}

		q := url.Values{}
		if proto == "vless" {
			q.Set("encryption", "none")
		}
		if p.Security != "" && p.Security != "none" {
			if proto == "vless" {
				q.Set("security", p.Security)
			}
		}
		if strings.TrimSpace(p.SNI) != "" {
			q.Set("sni", strings.TrimSpace(p.SNI))
		}
		if strings.TrimSpace(p.Flow) != "" {
			q.Set("flow", strings.TrimSpace(p.Flow))
		}
		if strings.TrimSpace(p.Fingerprint) != "" {
			q.Set("fp", strings.TrimSpace(p.Fingerprint))
		}
		if p.Security == "reality" && strings.TrimSpace(p.RealityPubKey) != "" {
			q.Set("pbk", strings.TrimSpace(p.RealityPubKey))
			if strings.TrimSpace(p.RealitySID) != "" {
				q.Set("sid", strings.TrimSpace(p.RealitySID))
			}
		}
		if strings.TrimSpace(p.Network) != "" && p.Network != "tcp" {
			q.Set("type", strings.TrimSpace(p.Network))
		}
		if strings.TrimSpace(p.Path) != "" {
			if p.Network == "grpc" {
				q.Set("serviceName", strings.TrimSpace(p.Path))
			} else {
				q.Set("path", strings.TrimSpace(p.Path))
			}
		}
		if strings.TrimSpace(p.HostHeader) != "" {
			q.Set("host", strings.TrimSpace(p.HostHeader))
		}
		if p.AllowInsecure {
			q.Set("allowInsecure", "1")
		}
		u.RawQuery = q.Encode()
		return u.String(), nil
	}

	return "", fmt.Errorf("unsupported protocol %q", proto)
}

func handleParseNodeURI() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Key string `json:"key"`
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		params, err := parseNodeURIToParams(req.Key, req.URL)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":     true,
			"params": params,
		})
	}
}

func handleUpdateNodeParams(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			OriginalKey string               `json:"originalKey"`
			Params      NodeStructuredParams `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}
		newURI, err := buildNodeURIFromParams(req.Params)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))
		targetKey := strings.TrimSpace(req.OriginalKey)
		if targetKey == "" {
			targetKey = strings.TrimSpace(req.Params.Key)
		}
		newKey := strings.TrimSpace(req.Params.Key)
		if newKey == "" {
			newKey = targetKey
		}

		updated := false
		for i := range model.Nodes {
			if model.Nodes[i].Key == targetKey {
				model.Nodes[i].Key = newKey
				model.Nodes[i].URL = newURI
				updated = true
				break
			}
		}
		if !updated {
			// Append as new standalone node (useful when cloning/editing a subscription node)
			if newKey == "" {
				newKey = fmt.Sprintf("node_%d", len(model.Nodes)+1)
			}
			model.Nodes = append(model.Nodes, ConfigNodeItem{
				Key: newKey,
				URL: newURI,
			})
		}

		newContent := serializeModelToDae(model)
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if _, statErr := os.Stat(o.DaeBin); statErr == nil {
			if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "dae validate failed: " + msg})
				return
			}
		}
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		reloaded := reloadOrRestartDae(ctx, o.DaeService) == nil
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "node.update_params", fmt.Sprintf("key=%s proto=%s", newKey, req.Params.Protocol), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"key":      newKey,
			"url":      newURI,
			"reloaded": reloaded,
		})
	}
}

// handleSaveGroupBoard updates policy groups' filters from the visual drag-and-drop board.
func handleSaveGroupBoard(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Groups []struct {
				Name    string   `json:"name"`
				Policy  string   `json:"policy"`
				Filters []string `json:"filters"`
			} `json:"groups"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
			return
		}

		configWriteMu.Lock()
		defer configWriteMu.Unlock()

		b, err := os.ReadFile(o.DaeConfig)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		model := parseDaeConfigToModel(string(b))

		existingExtra := make(map[string]map[string]string)
		for _, g := range model.Groups {
			existingExtra[g.Name] = g.ExtraSettings
		}

		nextGroups := make([]ConfigGroupItem, 0, len(req.Groups))
		for _, g := range req.Groups {
			name := strings.TrimSpace(g.Name)
			if name == "" {
				continue
			}
			pol := strings.TrimSpace(g.Policy)
			if pol == "" {
				pol = "min_moving_avg"
			}
			filters := make([]string, 0, len(g.Filters))
			for _, f := range g.Filters {
				if ft := strings.TrimSpace(f); ft != "" {
					filters = append(filters, ft)
				}
			}
			nextGroups = append(nextGroups, ConfigGroupItem{
				Name:          name,
				Policy:        pol,
				Filters:       filters,
				ExtraSettings: existingExtra[name],
			})
		}
		model.Groups = nextGroups
		newContent := serializeModelToDae(model)

		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		if _, statErr := os.Stat(o.DaeBin); statErr == nil {
			if ok, msg := validateDaeConfig(ctx, o.DaeBin, newContent); !ok {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": "dae validate failed: " + msg})
				return
			}
		}
		if err := atomicWriteFile(o.DaeConfig, []byte(newContent), 0640); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		reloaded := reloadOrRestartDae(ctx, o.DaeService) == nil
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, clientIP := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, clientIP, "groups.drag_board", fmt.Sprintf("groups=%d", len(nextGroups)), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"reloaded": reloaded,
		})
	}
}
