package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func parseNodesFromConfig(configContent string) []NodeItem {
	var nodes []NodeItem
	inNodeSection := false
	untaggedIdx := 1

	lines := strings.Split(configContent, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "node {") || strings.HasPrefix(line, "node{") || line == "node" {
			inNodeSection = true
			continue
		}
		if inNodeSection && strings.HasPrefix(line, "}") {
			inNodeSection = false
			break
		}
		if inNodeSection && strings.Contains(line, "://") {
			line = stripInlineComment(line)
			schemeIdx := strings.Index(line, "://")
			beforeScheme := line[:schemeIdx]
			if colonIdx := strings.Index(beforeScheme, ":"); colonIdx != -1 {
				k := strings.TrimSpace(beforeScheme[:colonIdx])
				v := strings.Trim(strings.TrimSpace(line[colonIdx+1:]), "',\"")
				if strings.Contains(v, "://") {
					nodes = append(nodes, parseNodeURL(k, v))
				}
			} else {
				v := strings.Trim(line, "',\"")
				k := fmt.Sprintf("node_%d", untaggedIdx)
				untaggedIdx++
				nodes = append(nodes, parseNodeURL(k, v))
			}
		}
	}

	enrichNodesCountry(nodes)
	return nodes
}

func base64DecodeString(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.RawURLEncoding.DecodeString(s)
}

func parseNodeURL(key, rawURL string) NodeItem {
	item := NodeItem{
		Key:     key,
		Name:    key,
		Address: "-",
		Port:    "-",
		Country: "未知",
		Flag:    "🌐",
		Active:  false,
		Latency: -1,
		Status:  "timeout",
		URL:     rawURL,
	}

	// If chain node, parse first hop target and record hop count
	firstHop := strings.TrimSpace(rawURL)
	if strings.Contains(firstHop, "->") {
		hops := strings.Split(firstHop, "->")
		item.IsChain = true
		item.HopsCount = len(hops)
		firstHop = strings.Trim(strings.TrimSpace(hops[0]), "'\"")
	}

	proto, rest, hasScheme := strings.Cut(firstHop, "://")
	if hasScheme {
		item.Protocol = strings.ToUpper(strings.TrimSpace(proto))
	}

	if item.Protocol == "VMESS" {
		b64 := strings.TrimSpace(rest)
		if idx := strings.Index(b64, "#"); idx != -1 {
			if frag, err := url.QueryUnescape(b64[idx+1:]); err == nil && frag != "" {
				item.Name = frag
			}
			b64 = b64[:idx]
		}
		decoded, decErr := base64DecodeString(b64)
		var parsedVmess bool
		if decErr == nil && len(decoded) > 0 && strings.HasPrefix(strings.TrimSpace(string(decoded)), "{") {
			var vm struct {
				Ps   string      `json:"ps"`
				Add  string      `json:"add"`
				Port interface{} `json:"port"`
			}
			if json.Unmarshal(decoded, &vm) == nil && vm.Add != "" {
				parsedVmess = true
				if vm.Ps != "" {
					item.Name = vm.Ps
				}
				item.Address = vm.Add
				switch p := vm.Port.(type) {
				case string:
					if p != "" {
						item.Port = p
					}
				case float64:
					item.Port = strconv.Itoa(int(p))
				}
			}
		}
		if !parsedVmess {
			item.Address, item.Port = extractHostAndPortFromRest(rest)
		}
	} else if u, err := url.Parse(firstHop); err == nil && u.Hostname() != "" {
		if u.Fragment != "" {
			if frag, uErr := url.QueryUnescape(u.Fragment); uErr == nil && frag != "" {
				item.Name = frag
			}
		}
		item.Address = u.Hostname()
		if u.Port() != "" {
			item.Port = u.Port()
		}
	} else if hasScheme {
		item.Address, item.Port = extractHostAndPortFromRest(rest)
	}

	if country, flag, ok := detectCountryFromName(item.Name, item.Key); ok {
		item.Country = country
		item.Flag = flag
	} else {
		item.Country = "未知"
		item.Flag = "🌐"
	}
	return item
}

func stripInlineComment(line string) string {
	inQuote := byte(0)
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			inQuote = ch
			continue
		}
		if ch == '#' && (i == 0 || line[i-1] == ' ' || line[i-1] == '\t') {
			return strings.TrimSpace(line[:i])
		}
	}
	return strings.TrimSpace(line)
}

func extractHostAndPortFromRest(rest string) (string, string) {
	s := strings.TrimSpace(rest)
	if idx := strings.IndexAny(s, "/?#"); idx != -1 {
		s = s[:idx]
	}
	if atIdx := strings.LastIndex(s, "@"); atIdx != -1 {
		s = s[atIdx+1:]
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "-", "-"
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return h, p
	}
	if strings.Contains(s, ":") && !strings.HasPrefix(s, "[") {
		h, p, _ := strings.Cut(s, ":")
		return strings.TrimSpace(h), strings.TrimSpace(p)
	}
	return s, "-"
}

func fetchSubscriptionNodes(ctx context.Context, tag, subURL, activeConfigFile string) ([]NodeItem, error) {
	var nodes []NodeItem
	subURL = strings.TrimSpace(subURL)
	if subURL == "" {
		return nil, fmt.Errorf("订阅地址为空")
	}

	var rawStr string
	if strings.HasPrefix(subURL, "http://") || strings.HasPrefix(subURL, "https://") {
		if strings.Contains(subURL, "example.invalid") || strings.Contains(subURL, "example.com") {
			return nil, fmt.Errorf("示例占位订阅地址 (%s) 无法连接，请替换为真实有效的订阅 URL", subURL)
		}
		req, err := http.NewRequestWithContext(ctx, "GET", subURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "clash-meta/v1.18.0 daex/"+version)
		client := &http.Client{Timeout: 8 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连接订阅源失败: %v", err)
		}
		const maxSubBytes = 8 << 20 // 8 MiB max subscription payload
		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxSubBytes+1))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("读取订阅源失败: %v", readErr)
		}
		if len(bodyBytes) > maxSubBytes {
			return nil, fmt.Errorf("订阅内容超过 8MB 安全上限")
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("订阅源返回 HTTP %d", resp.StatusCode)
		}
		rawStr = string(bodyBytes)
	} else {
		relPath := strings.TrimSpace(strings.TrimPrefix(subURL, "file://"))
		cleanRel := filepath.Clean(relPath)
		if cleanRel == "" || cleanRel == "." || filepath.IsAbs(cleanRel) || strings.HasPrefix(cleanRel, "..") || strings.Contains(cleanRel, string(filepath.Separator)+"..") {
			return nil, fmt.Errorf("非法的本地订阅路径: %s", subURL)
		}
		baseDirs := []string{
			filepath.Dir(activeConfigFile),
			"/usr/local/etc/dae",
			"/etc/dae",
		}
		const maxLocalSubBytes = 8 << 20
		for _, baseDir := range baseDirs {
			absBase, err1 := filepath.Abs(baseDir)
			if err1 != nil {
				continue
			}
			candidate := filepath.Join(absBase, cleanRel)
			absCand, err2 := filepath.Abs(candidate)
			if err2 != nil || !strings.HasPrefix(absCand, absBase+string(filepath.Separator)) {
				continue
			}
			fi, statErr := os.Stat(absCand)
			if statErr != nil || fi.IsDir() || fi.Size() > maxLocalSubBytes {
				continue
			}
			if b, err := os.ReadFile(absCand); err == nil && len(b) > 0 {
				rawStr = string(b)
				break
			}
		}
		if rawStr == "" {
			return nil, fmt.Errorf("本地订阅文件不存在或为空: %s", subURL)
		}
	}

	if dec, decErr := base64DecodeString(rawStr); decErr == nil && len(dec) > 0 {
		rawStr = string(dec)
	}

	lines := strings.Split(rawStr, "\n")
	idx := 1
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if strings.Contains(l, "://") {
			k := fmt.Sprintf("%s_node_%02d", tag, idx)
			idx++
			nodes = append(nodes, parseNodeURL(k, l))
		}
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("未从订阅源解析出任何有效代理节点")
	}

	enrichNodesCountry(nodes)
	return nodes, nil
}
