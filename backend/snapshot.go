package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxSnapshotUploadBytes   = 16 << 20 // 16 MiB compressed upload cap
	maxSnapshotUnpackedBytes = 32 << 20 // 32 MiB unpacked tar-bomb guard
)

// Allowlisted data JSON filenames safe for whole-system snapshot export/import
// (explicitly excludes .session_secret, webui_user.json, audit_log.json, traffic_24h.json).
var allowedSnapshotDataFiles = map[string]bool{
	"auto_backup.json":          true,
	"automation_config.json":    true,
	"connectivity_targets.json": true,
	"routing_modes.json":        true,
	"notify_config.json":        true,
	"traffic_config.json":       true,
}

type SnapshotManifest struct {
	Version       string   `json:"version"`
	ExportedAt    string   `json:"exportedAt"`
	ActiveProfile string   `json:"activeProfile"`
	Files         []string `json:"files"`
}

func addBytesToTar(tw *tar.Writer, name string, data []byte) error {
	hdr := &tar.Header{
		Name:    name,
		Mode:    0600,
		Size:    int64(len(data)),
		ModTime: time.Now(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func buildSystemSnapshotArchive(o Options) ([]byte, SnapshotManifest, error) {
	cfgDir := filepath.Dir(o.DaeConfig)
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)

	var files []string

	// 1. Primary active config.dae
	if b, err := os.ReadFile(o.DaeConfig); err == nil {
		if err := addBytesToTar(tw, "config.dae", b); err != nil {
			return nil, SnapshotManifest{}, err
		}
		files = append(files, "config.dae")
	}

	// 2. Secondary profiles in configs/*.dae
	subDir := filepath.Join(cfgDir, "configs")
	if entries, err := os.ReadDir(subDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".dae") {
				continue
			}
			if b, rErr := os.ReadFile(filepath.Join(subDir, e.Name())); rErr == nil {
				rel := "configs/" + e.Name()
				if err := addBytesToTar(tw, rel, b); err != nil {
					return nil, SnapshotManifest{}, err
				}
				files = append(files, rel)
			}
		}
	}

	// 3. Allowlisted app JSON files in data/
	dataDir := filepath.Join(cfgDir, "data")
	for fname := range allowedSnapshotDataFiles {
		full := filepath.Join(dataDir, fname)
		if b, err := os.ReadFile(full); err == nil && len(b) > 0 {
			rel := "data/" + fname
			if err := addBytesToTar(tw, rel, b); err != nil {
				return nil, SnapshotManifest{}, err
			}
			files = append(files, rel)
		}
	}

	manifest := SnapshotManifest{
		Version:       version,
		ExportedAt:    time.Now().Format(time.RFC3339),
		ActiveProfile: filepath.Base(o.DaeConfig),
		Files:         files,
	}
	if mb, err := json.MarshalIndent(manifest, "", "  "); err == nil {
		_ = addBytesToTar(tw, "manifest.json", mb)
	}

	if err := tw.Close(); err != nil {
		return nil, manifest, err
	}
	if err := gw.Close(); err != nil {
		return nil, manifest, err
	}
	return buf.Bytes(), manifest, nil
}

func handleExportSystemSnapshot(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		archiveBytes, manifest, err := buildSystemSnapshotArchive(o)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "导出整机快照失败: " + err.Error()})
			return
		}
		cfgDir := filepath.Dir(o.DaeConfig)
		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "snapshot.export", fmt.Sprintf("Exported %d files (%d bytes)", len(manifest.Files), len(archiveBytes)), "ok")

		filename := fmt.Sprintf("daex-snapshot-%s.tar.gz", time.Now().Format("20060102-150405"))
		w.Header().Set("Content-Type", "application/gzip")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
		_, _ = w.Write(archiveBytes)
	}
}

func isAllowedSnapshotEntry(cleanName string) bool {
	if cleanName == "config.dae" {
		return true
	}
	if strings.HasPrefix(cleanName, "configs/") {
		base := strings.TrimPrefix(cleanName, "configs/")
		return base != "" && !strings.Contains(base, "/") && strings.HasSuffix(base, ".dae") && base != ".dae"
	}
	if strings.HasPrefix(cleanName, "data/") {
		base := strings.TrimPrefix(cleanName, "data/")
		return allowedSnapshotDataFiles[base]
	}
	return false
}

func handleImportSystemSnapshot(o Options) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxSnapshotUploadBytes)
		if err := r.ParseMultipartForm(maxSnapshotUploadBytes); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "快照文件解析失败或超过 16MB 限制: " + err.Error()})
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请上传 .tar.gz 快照文件"})
			return
		}
		defer file.Close()

		gz, err := gzip.NewReader(file)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "无效的 gzip 压缩包: " + err.Error()})
			return
		}
		defer gz.Close()

		tr := tar.NewReader(io.LimitReader(gz, maxSnapshotUnpackedBytes+1))
		extracted := make(map[string][]byte)
		var totalUnpacked int64

		for {
			hdr, nextErr := tr.Next()
			if nextErr == io.EOF {
				break
			}
			if nextErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "tar 归档读取失败: " + nextErr.Error()})
				return
			}
			if hdr.Typeflag != tar.TypeReg {
				continue
			}
			clean := filepath.ToSlash(filepath.Clean(hdr.Name))
			if strings.HasPrefix(clean, "/") || strings.HasPrefix(clean, "../") || strings.Contains(clean, "/../") {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "检测到非法归档路径: " + hdr.Name})
				return
			}
			if !isAllowedSnapshotEntry(clean) {
				continue
			}
			data, rErr := io.ReadAll(io.LimitReader(tr, 8<<20))
			if rErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取快照条目失败: " + rErr.Error()})
				return
			}
			totalUnpacked += int64(len(data))
			if totalUnpacked > maxSnapshotUnpackedBytes {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "快照解压总大小超过 32MB 安全上限"})
				return
			}
			extracted[clean] = data
		}

		if len(extracted) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "快照中未包含可恢复的合法配置文件"})
			return
		}

		// Validate primary config.dae before touching live files
		if primaryBytes, ok := extracted["config.dae"]; ok {
			valid, msg := validateDaeConfig(r.Context(), o.DaeBin, string(primaryBytes))
			if !valid {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"error":   "快照中的主配置未能通过 dae validate 语法校验，已中止恢复",
					"details": msg,
				})
				return
			}
		}

		cfgDir := filepath.Dir(o.DaeConfig)
		configWriteMu.Lock()
		_, _ = createBackupFile(o.DaeConfig, o.BackupDir, "pre-snapshot-import")

		var restored []string
		for rel, data := range extracted {
			var target string
			switch {
			case rel == "config.dae":
				target = o.DaeConfig
			case strings.HasPrefix(rel, "configs/"):
				subDir := filepath.Join(cfgDir, "configs")
				_ = os.MkdirAll(subDir, 0700)
				target = filepath.Join(subDir, strings.TrimPrefix(rel, "configs/"))
			case strings.HasPrefix(rel, "data/"):
				dataDir := filepath.Join(cfgDir, "data")
				_ = os.MkdirAll(dataDir, 0700)
				target = filepath.Join(dataDir, strings.TrimPrefix(rel, "data/"))
			default:
				continue
			}
			if wErr := atomicWriteFile(target, data, 0600); wErr != nil {
				configWriteMu.Unlock()
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "恢复文件失败 (" + rel + "): " + wErr.Error()})
				return
			}
			restored = append(restored, rel)
		}
		configWriteMu.Unlock()

		actor, ip := auditActorFromRequest(r, cfgDir)
		recordAudit(cfgDir, actor, ip, "snapshot.import", fmt.Sprintf("Restored %d files from snapshot", len(restored)), "ok")

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":       true,
			"restored": restored,
			"message":  fmt.Sprintf("已成功恢复 %d 个配置文件，并自动保留恢复前备份", len(restored)),
		})
	}
}
