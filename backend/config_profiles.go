package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func validateDaeConfig(ctx context.Context, daeBin, content string) (bool, string) {
	tmp, err := os.CreateTemp("", "dae-val-*.dae")
	if err != nil {
		return false, "failed to create temporary file: " + err.Error()
	}
	defer os.Remove(tmp.Name())
	_ = os.Chmod(tmp.Name(), 0600)

	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return false, "failed to write temp file: " + err.Error()
	}
	_ = tmp.Close()

	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(c, daeBin, "validate", "-c", tmp.Name())
	out, err := cmd.CombinedOutput()
	outputStr := strings.TrimSpace(string(out))
	if err != nil {
		return false, outputStr
	}
	return true, outputStr
}

func createBackupFile(srcConfig, backupDir, label string) (string, error) {
	b, err := os.ReadFile(srcConfig)
	if err != nil {
		return "", err
	}
	_ = os.MkdirAll(backupDir, 0700)
	ts := time.Now().Format("20060102-150405")
	tag := ""
	if label != "" {
		tag = "-" + strings.ReplaceAll(label, " ", "_")
	}
	fname := fmt.Sprintf("config-%s%s.dae", ts, tag)
	dst := filepath.Join(backupDir, fname)
	if err := atomicWriteFile(dst, b, 0600); err != nil {
		return "", err
	}
	return dst, nil
}

func listBackups(backupDir string) ([]BackupItem, error) {
	_ = os.MkdirAll(backupDir, 0700)
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return nil, err
	}
	var res []BackupItem
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".dae") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		res = append(res, BackupItem{
			Name:    e.Name(),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		})
	}
	sort.Slice(res, func(i, j int) bool {
		return res[i].ModTime.After(res[j].ModTime)
	})
	return res, nil
}

func getActiveProfileFile(activeConfig string) string {
	cfgDir := filepath.Dir(activeConfig)
	return filepath.Join(cfgDir, ".active_profile")
}

func getActiveProfile(activeConfig string) string {
	recordFile := getActiveProfileFile(activeConfig)
	if data, err := os.ReadFile(recordFile); err == nil {
		name := strings.TrimSpace(string(data))
		if name != "" {
			p := resolveProfilePath(activeConfig, name)
			if _, err := os.Stat(p); err == nil {
				return name
			}
		}
	}
	return filepath.Base(activeConfig)
}

func setActiveProfile(activeConfig, name string) error {
	recordFile := getActiveProfileFile(activeConfig)
	return atomicWriteFile(recordFile, []byte(strings.TrimSpace(name)), 0600)
}

func resolveProfilePath(activeConfig, name string) string {
	if abs, err := filepath.Abs(activeConfig); err == nil {
		activeConfig = abs
	}
	name = filepath.Base(name)
	if name == filepath.Base(activeConfig) {
		return activeConfig
	}
	cfgDir := filepath.Dir(activeConfig)
	subConfigsDir := filepath.Join(cfgDir, "configs")
	_ = os.MkdirAll(subConfigsDir, 0700)

	subPath := filepath.Join(subConfigsDir, name)
	if _, err := os.Stat(subPath); err == nil {
		return subPath
	}
	return subPath
}

func parseProfileMeta(filePath string) (note string, rulesCount int, nodesCount int) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", 0, 0
	}
	lines := strings.Split(string(data), "\n")
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		if strings.HasPrefix(trimmed, "#") {
			lower := strings.ToLower(trimmed)
			if strings.HasPrefix(lower, "# note:") {
				note = strings.TrimSpace(trimmed[7:])
				break
			}
			if strings.HasPrefix(lower, "# 备注:") {
				note = strings.TrimSpace(trimmed[strings.Index(trimmed, ":")+1:])
				break
			}
			if strings.HasPrefix(lower, "# description:") {
				note = strings.TrimSpace(trimmed[14:])
				break
			}
		} else if trimmed != "" {
			break
		}
	}
	m := parseDaeConfigToModel(string(data))
	rulesCount = len(m.RoutingRules)
	nodesCount = len(m.Nodes) + len(m.Subscriptions)
	return note, rulesCount, nodesCount
}

func getProfileErrorFile(activeConfig, name string) string {
	cfgDir := filepath.Dir(activeConfig)
	subConfigsDir := filepath.Join(cfgDir, "configs")
	return filepath.Join(subConfigsDir, "."+filepath.Base(name)+".err")
}

func getProfileValidationStatus(activeConfig, name string) (bool, string) {
	errFile := getProfileErrorFile(activeConfig, name)
	if data, err := os.ReadFile(errFile); err == nil && len(data) > 0 {
		return false, string(data)
	}
	return true, ""
}

func setProfileValidationStatus(activeConfig, name string, isValid bool, errorMsg string) {
	errFile := getProfileErrorFile(activeConfig, name)
	if isValid {
		_ = os.Remove(errFile)
	} else {
		_ = atomicWriteFile(errFile, []byte(strings.TrimSpace(errorMsg)), 0600)
	}
}

func listConfigProfiles(activeConfig string) ([]ConfigProfile, error) {
	if abs, err := filepath.Abs(activeConfig); err == nil {
		activeConfig = abs
	}
	cfgDir := filepath.Dir(activeConfig)
	subConfigsDir := filepath.Join(cfgDir, "configs")
	_ = os.MkdirAll(subConfigsDir, 0700)

	baseActiveName := filepath.Base(activeConfig)
	subBaseActive := filepath.Join(subConfigsDir, baseActiveName)
	if content, err := os.ReadFile(activeConfig); err == nil {
		_ = atomicWriteFile(subBaseActive, content, 0600)
	}

	activeProfileName := getActiveProfile(activeConfig)

	var list []ConfigProfile
	seen := make(map[string]bool)

	entries, err := os.ReadDir(subConfigsDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".dae") {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			fullPath := filepath.Join(subConfigsDir, e.Name())
			note, rCount, nCount := parseProfileMeta(fullPath)
			isActive := (e.Name() == activeProfileName)
			isValid, errDetail := getProfileValidationStatus(activeConfig, e.Name())
			if note == "" {
				if isActive {
					note = "系统当前主力运行配置"
				} else {
					note = "用户自定义配置文件"
				}
			}
			list = append(list, ConfigProfile{
				Name:       e.Name(),
				Path:       fullPath,
				IsActive:   isActive,
				IsValid:    isValid,
				ErrorMsg:   errDetail,
				Note:       note,
				RulesCount: rCount,
				NodesCount: nCount,
				Size:       fi.Size(),
				ModTime:    fi.ModTime(),
			})
			seen[e.Name()] = true
		}
	}

	if !seen[baseActiveName] {
		if fi, err := os.Stat(activeConfig); err == nil {
			note, rCount, nCount := parseProfileMeta(activeConfig)
			isActive := (baseActiveName == activeProfileName)
			isValid, errDetail := getProfileValidationStatus(activeConfig, baseActiveName)
			if note == "" {
				note = "系统主运行配置文件"
			}
			list = append(list, ConfigProfile{
				Name:       baseActiveName,
				Path:       activeConfig,
				IsActive:   isActive,
				IsValid:    isValid,
				ErrorMsg:   errDetail,
				Note:       note,
				RulesCount: rCount,
				NodesCount: nCount,
				Size:       fi.Size(),
				ModTime:    fi.ModTime(),
			})
			seen[baseActiveName] = true
		}
	}

	hasActive := false
	for _, p := range list {
		if p.IsActive {
			hasActive = true
			break
		}
	}
	if !hasActive && len(list) > 0 {
		for i := range list {
			if list[i].Name == baseActiveName {
				list[i].IsActive = true
				hasActive = true
				_ = setActiveProfile(activeConfig, list[i].Name)
				break
			}
		}
		if !hasActive {
			list[0].IsActive = true
			_ = setActiveProfile(activeConfig, list[0].Name)
		}
	}

	sort.Slice(list, func(i, j int) bool {
		if list[i].IsActive != list[j].IsActive {
			return list[i].IsActive
		}
		return list[i].Name < list[j].Name
	})

	return list, nil
}
