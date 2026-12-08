package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type DaeUpdateJobState struct {
	Running   bool     `json:"running"`
	Done      bool     `json:"done"`
	Success   bool     `json:"success"`
	Phase     string   `json:"phase"`
	Percent   int      `json:"percent"`
	Message   string   `json:"message"`
	Logs      []string `json:"logs"`
	UpdatedAt string   `json:"updatedAt"`
}

var (
	daeJobMu    sync.RWMutex
	daeJobState = DaeUpdateJobState{Logs: []string{}}
)

func getDaeUpdateJobState() DaeUpdateJobState {
	daeJobMu.RLock()
	defer daeJobMu.RUnlock()
	cp := daeJobState
	cp.Logs = append([]string{}, daeJobState.Logs...)
	return cp
}

func updateDaeJobProgress(phase string, percent int, logLine string) {
	daeJobMu.Lock()
	defer daeJobMu.Unlock()
	if phase != "" {
		daeJobState.Phase = phase
	}
	if percent >= 0 {
		daeJobState.Percent = percent
	}
	if logLine != "" {
		daeJobState.Logs = append(daeJobState.Logs, logLine)
	}
	daeJobState.UpdatedAt = time.Now().Format("15:04:05")
}

func startAsyncDaeUpdate(daeBin, downloadURL string) (bool, DaeUpdateJobState) {
	daeJobMu.Lock()
	if daeJobState.Running {
		cp := daeJobState
		cp.Logs = append([]string{}, daeJobState.Logs...)
		daeJobMu.Unlock()
		return false, cp
	}
	daeJobState = DaeUpdateJobState{
		Running:   true,
		Done:      false,
		Success:   false,
		Phase:     "正在初始化更新任务...",
		Percent:   5,
		Message:   "",
		Logs:      []string{},
		UpdatedAt: time.Now().Format("15:04:05"),
	}
	cp := daeJobState
	daeJobMu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		res := executeDaeUpdate(ctx, daeBin, downloadURL)
		daeJobMu.Lock()
		daeJobState.Running = false
		daeJobState.Done = true
		daeJobState.Success = res.Success
		daeJobState.Message = res.Message
		daeJobState.Percent = 100
		if res.Success {
			daeJobState.Phase = "升级完成"
		} else {
			daeJobState.Phase = "升级失败"
		}
		if len(res.Logs) > 0 {
			daeJobState.Logs = append([]string{}, res.Logs...)
		}
		daeJobState.UpdatedAt = time.Now().Format("15:04:05")
		daeJobMu.Unlock()
	}()

	return true, cp
}

func getCurrentDaeVersion(daeBin string) string {
	candidates := []string{}
	if strings.TrimSpace(daeBin) != "" {
		candidates = append(candidates, strings.TrimSpace(daeBin))
	}
	candidates = append(candidates, "/usr/local/bin/dae", "/usr/bin/dae", "dae")

	seen := make(map[string]struct{}, len(candidates))
	for _, bin := range candidates {
		if _, dup := seen[bin]; dup {
			continue
		}
		seen[bin] = struct{}{}
		out, err := exec.Command(bin, "--version").Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, "dae version") {
				fields := strings.Fields(line)
				if len(fields) >= 3 {
					return fields[2]
				}
			}
		}
	}
	return "unknown"
}

// isNewerVersion compares semantic version strings (e.g. "v2.1.1" vs "v2.1.2" or date tags like "202611182212").
func isNewerVersion(currVer, latestVer string) bool {
	c := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(currVer)), "v")
	l := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(latestVer)), "v")
	if l == "" || l == c {
		return false
	}
	cParts := strings.Split(strings.Split(c, "-")[0], ".")
	lParts := strings.Split(strings.Split(l, "-")[0], ".")
	maxLen := len(cParts)
	if len(lParts) > maxLen {
		maxLen = len(lParts)
	}
	for i := 0; i < maxLen; i++ {
		var cv, lv int
		var cerr, lerr error
		if i < len(cParts) {
			cv, cerr = strconv.Atoi(cParts[i])
		}
		if i < len(lParts) {
			lv, lerr = strconv.Atoi(lParts[i])
		}
		if cerr != nil || lerr != nil {
			return l != c
		}
		if lv > cv {
			return true
		}
		if lv < cv {
			return false
		}
	}
	return l != c
}

// installDaeBinaryFromPackage extracts (if zip), validates ELF + architecture execution, backs up, and installs dae.
func installDaeBinaryFromPackage(daeBin string, pkgData []byte, addLog func(string)) UpdateExecutionResult {
	addLog("正在解析安装包内容...")
	zipReader, err := zip.NewReader(bytes.NewReader(pkgData), int64(len(pkgData)))
	var daeBinaryData []byte
	var matchedEntryName string
	if err == nil {
		for _, f := range zipReader.File {
			if f.FileInfo().IsDir() {
				continue
			}
			base := filepath.Base(f.Name)
			isDaeBin := base == "dae" ||
				(strings.HasPrefix(base, "dae-linux-") &&
					!strings.HasSuffix(base, ".dae") &&
					!strings.HasSuffix(base, ".service") &&
					!strings.HasSuffix(base, ".dat") &&
					!strings.HasSuffix(base, ".dgst") &&
					!strings.HasSuffix(base, ".deb") &&
					!strings.HasSuffix(base, ".rpm") &&
					!strings.HasSuffix(base, ".zst") &&
					!strings.HasSuffix(base, ".xz") &&
					!strings.HasSuffix(base, ".zip"))
			if isDaeBin {
				const maxExtractedBinaryBytes = 128 << 20 // 128 MiB zip-bomb guard
				rc, openErr := f.Open()
				if openErr == nil {
					limited, rErr := io.ReadAll(io.LimitReader(rc, maxExtractedBinaryBytes+1))
					rc.Close()
					if rErr == nil && len(limited) <= maxExtractedBinaryBytes {
						daeBinaryData = limited
						matchedEntryName = f.Name
					} else {
						addLog("❌ 安装包解压体积超出安全上限 (128MB)，已中止提取")
						return UpdateExecutionResult{
							Success: false,
							Message: "安装包校验失败：解压后主程序体积异常过大",
						}
					}
					break
				}
			}
		}

		for _, f := range zipReader.File {
			base := filepath.Base(f.Name)
			if base == "geoip.dat" || base == "geosite.dat" {
				destDat := filepath.Join("/usr/local/share/dae", base)
				if fi, stErr := os.Stat(destDat); stErr != nil || fi.Size() == 0 {
					const maxDatBytes = 64 << 20 // 64 MiB zip-bomb guard
					if rc, openErr := f.Open(); openErr == nil {
						if datBytes, rErr := io.ReadAll(io.LimitReader(rc, maxDatBytes+1)); rErr == nil && len(datBytes) > 1024 && len(datBytes) <= maxDatBytes {
							_ = os.MkdirAll("/usr/local/share/dae", 0755)
							_ = os.WriteFile(destDat, datBytes, 0644)
							addLog(fmt.Sprintf("✓ 自动从发行包补全缺失的规则文件: %s (%s)", destDat, formatFileSize(int64(len(datBytes)))))
						}
						rc.Close()
					}
				}
			}
		}
	}

	if len(daeBinaryData) == 0 {
		addLog("ℹ️ 未作为压缩包提取到子文件，按独立二进制文件处理...")
		daeBinaryData = pkgData
	} else {
		addLog(fmt.Sprintf("✓ 从压缩包提取可执行文件 [%s] 成功 (大小: %s)", matchedEntryName, formatFileSize(int64(len(daeBinaryData)))))
	}

	if len(daeBinaryData) < 4 || !bytes.Equal(daeBinaryData[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		addLog("❌ 校验失败：提取的文件不是合法的 Linux ELF 可执行文件，已中止替换以保护系统！")
		return UpdateExecutionResult{
			Success: false,
			Message: "安装包校验失败：非有效的 Linux ELF 可执行文件",
		}
	}

	tmpNew := daeBin + ".new"
	addLog("正在写入新版主程序至暂存路径: " + tmpNew)
	if err := atomicWriteFile(tmpNew, daeBinaryData, 0755); err != nil {
		addLog("❌ 写入暂存二进制失败: " + err.Error())
		return UpdateExecutionResult{
			Success: false,
			Message: "写入新主程序暂存文件失败: " + err.Error(),
		}
	}

	verOut, verErr := exec.Command(tmpNew, "--version").CombinedOutput()
	if verErr != nil {
		_ = os.Remove(tmpNew)
		addLog(fmt.Sprintf("❌ 新程序执行自检 (`%s --version`) 失败: %v (%s)", tmpNew, verErr, strings.TrimSpace(string(verOut))))
		addLog("↺ 已清理暂存文件，现行主程序未受任何影响！")
		return UpdateExecutionResult{
			Success: false,
			Message: "新主程序自检运行失败（可能架构不匹配），已中止替换并保留旧版本",
		}
	}
	addLog("✓ 新主程序架构与执行自检通过，权限 0755")

	backupPath := daeBin + ".bak"
	if oldBytes, rErr := os.ReadFile(daeBin); rErr == nil {
		if bErr := atomicWriteFile(backupPath, oldBytes, 0755); bErr == nil {
			addLog("已备份当前旧版主程序至: " + backupPath)
		}
	}

	addLog("正在原子替换目标主程序: " + daeBin)
	if err := os.Rename(tmpNew, daeBin); err != nil {
		_ = os.Remove(tmpNew)
		addLog("❌ 原子替换目标二进制失败: " + err.Error())
		return UpdateExecutionResult{
			Success: false,
			Message: "替换主程序失败: " + err.Error(),
		}
	}

	addLog("正在重启 dae 系统服务使新版本生效...")
	bgCtx, bgCancel := context.WithTimeout(context.Background(), 10*time.Second)
	_, _ = osServiceAction(bgCtx, "dae", "restart")
	bgCancel()
	newVer := getCurrentDaeVersion(daeBin)
	addLog(fmt.Sprintf("✅ dae 主程序升级完成并已生效！(当前版本: %s)", newVer))

	return UpdateExecutionResult{
		Success: true,
		Message: fmt.Sprintf("dae 主程序已成功升级至 %s 并生效", newVer),
	}
}

func executeDaeUpdate(ctx context.Context, daeBin, downloadURL string) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		line := fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg)
		logs = append(logs, line)
		updateDaeJobProgress("", -1, line)
	}

	updateDaeJobProgress("准备更新任务", 8, "")
	addLog("🚀 开始执行 dae 主程序在线更新任务...")
	if daeBin == "" {
		daeBin = "/usr/local/bin/dae"
	}

	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x86_64"
	}

	if downloadURL == "" {
		addLog("⚠️ 未指定下载链接，默认使用官方最新发行包地址...")
		downloadURL = fmt.Sprintf("https://github.com/daeuniverse/dae/releases/latest/download/dae-linux-%s.zip", arch)
	}

	candidateURLs := buildMirrorURLs(downloadURL)
	dgstURLs := buildMirrorURLs(downloadURL + ".dgst")

	updateDaeJobProgress("获取官方 .dgst 校验签名...", 15, "")
	var expectedSHA256 string
	for _, dURL := range dgstURLs {
		if dBytes, dErr := fetchURLWithBypass(ctx, dURL, "", 10*time.Second); dErr == nil && len(dBytes) > 0 {
			if sum := extractSHA256FromDgst(string(dBytes)); sum != "" {
				expectedSHA256 = sum
				addLog(fmt.Sprintf("🔒 已获取官方 .dgst SHA-256 校验签名: %s...%s", sum[:12], sum[len(sum)-8:]))
				break
			}
		}
	}

	var data []byte
	var lastErr error
	for idx, dlURL := range candidateURLs {
		sourceLabel := "GitHub 官方源"
		if idx > 0 {
			sourceLabel = fmt.Sprintf("国内加速镜像源 #%d", idx)
		}
		pct := 25 + idx*10
		if pct > 60 {
			pct = 60
		}
		updateDaeJobProgress(fmt.Sprintf("正在下载发布包 (%s)...", sourceLabel), pct, "")
		addLog(fmt.Sprintf("1. 尝试下载发布包 [%d/%d] (%s): %s", idx+1, len(candidateURLs), sourceLabel, dlURL))
		d, err := downloadFileToMemory(ctx, dlURL)
		if err != nil {
			lastErr = err
			addLog(fmt.Sprintf("   ⚠️ 下载源 [%d/%d] 失败: %v，自动切换下一源...", idx+1, len(candidateURLs), err))
			continue
		}
		if len(d) < 1024*1024 {
			lastErr = fmt.Errorf("文件大小异常 (%s)", formatFileSize(int64(len(d))))
			addLog(fmt.Sprintf("   ⚠️ 下载源 [%d/%d] 文件不完整: %v", idx+1, len(candidateURLs), lastErr))
			continue
		}

		updateDaeJobProgress("校验 SHA-256 完整性...", 72, "")
		actualHash := sha256.Sum256(d)
		actualHex := hex.EncodeToString(actualHash[:])
		if expectedSHA256 != "" {
			if !strings.EqualFold(actualHex, expectedSHA256) {
				lastErr = fmt.Errorf("SHA-256 校验不匹配 (实际: %s..., 期望: %s...)", actualHex[:12], expectedSHA256[:12])
				addLog(fmt.Sprintf("   ❌ 下载源 [%d/%d] %v，拒绝使用并切换下一源！", idx+1, len(candidateURLs), lastErr))
				continue
			}
			addLog(fmt.Sprintf("   ✓ 官方 SHA-256 签名完整性校验 100%% 匹配 (%s)", actualHex[:16]))
		} else {
			addLog(fmt.Sprintf("   ℹ️ 下载包 SHA-256: %s", actualHex[:16]))
		}

		data = d
		lastErr = nil
		break
	}

	if len(data) == 0 {
		errMsg := "所有下载源（含官方及国内加速镜像）均未能完成下载"
		if lastErr != nil {
			errMsg += ": " + lastErr.Error()
		}
		addLog("❌ " + errMsg)
		addLog("💡 提示：若当前处于无代理/内网受限环境，可点击「手动上传升级包 (.zip)」离线完成升级。")
		return UpdateExecutionResult{
			Success: false,
			Message: errMsg,
			Logs:    logs,
		}
	}

	updateDaeJobProgress("正在解压、校验 ELF 并安装重启服务...", 85, "")
	addLog(fmt.Sprintf("✓ 发布包下载完成，数据大小: %s", formatFileSize(int64(len(data)))))
	res := installDaeBinaryFromPackage(daeBin, data, addLog)
	res.Logs = logs
	return res
}

func executeDaeUploadUpdate(daeBin string, fileName string, data []byte) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	addLog(fmt.Sprintf("🚀 开始执行 dae 主程序离线上传升级任务 (文件名: %s)...", fileName))
	if daeBin == "" {
		daeBin = "/usr/local/bin/dae"
	}
	if len(data) < 1024*1024 {
		msg := fmt.Sprintf("上传文件过小 (%s)，非有效的 dae 发行包或二进制程序", formatFileSize(int64(len(data))))
		addLog("❌ " + msg)
		return UpdateExecutionResult{
			Success: false,
			Message: msg,
			Logs:    logs,
		}
	}

	sum := sha256.Sum256(data)
	addLog(fmt.Sprintf("✓ 已接收上传文件 (大小: %s, SHA-256: %s)", formatFileSize(int64(len(data))), hex.EncodeToString(sum[:])[:16]))

	res := installDaeBinaryFromPackage(daeBin, data, addLog)
	res.Logs = logs
	return res
}

func executeDaexSelfUpdate(ctx context.Context, downloadURL string) UpdateExecutionResult {
	var logs []string
	addLog := func(msg string) {
		logs = append(logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	if downloadURL == "" {
		arch := runtime.GOARCH
		downloadURL = fmt.Sprintf("https://github.com/flamegrain/daex/releases/latest/download/daex-linux-%s.tar.gz", arch)
	}

	addLog("准备下载 daeX 控制台更新包: " + downloadURL)
	var data []byte
	var dlErr error
	for _, u := range buildMirrorURLs(downloadURL) {
		addLog("正在尝试下载: " + u)
		data, dlErr = downloadFileToMemory(ctx, u)
		if dlErr == nil && len(data) > 100*1024 {
			addLog(fmt.Sprintf("下载成功，文件大小: %s", formatFileSize(int64(len(data)))))
			break
		}
		if dlErr != nil {
			addLog("下载失败，尝试下一个源: " + dlErr.Error())
		}
	}
	if len(data) <= 100*1024 {
		return UpdateExecutionResult{
			Success: false,
			Message: "下载 daeX 更新包失败，请检查网络或稍后重试",
			Logs:    logs,
		}
	}

	gzr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		addLog("❌ 解压 gzip 失败: " + err.Error())
		return UpdateExecutionResult{Success: false, Message: "解压更新包失败", Logs: logs}
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	var binData []byte
	for {
		hdr, tErr := tr.Next()
		if tErr == io.EOF {
			break
		}
		if tErr != nil {
			addLog("❌ 解析 tar 归档失败: " + tErr.Error())
			return UpdateExecutionResult{Success: false, Message: "解析更新包失败", Logs: logs}
		}
		if hdr.Typeflag == tar.TypeReg && (filepath.Base(hdr.Name) == "daex" || strings.HasPrefix(filepath.Base(hdr.Name), "daex-linux-")) {
			const maxDaexBinaryBytes = 128 << 20
			limited, _ := io.ReadAll(io.LimitReader(tr, maxDaexBinaryBytes+1))
			if len(limited) <= maxDaexBinaryBytes {
				binData = limited
				addLog("已提取二进制文件: " + hdr.Name)
			}
			break
		}
	}

	if len(binData) < 100*1024 || len(binData) < 4 || binData[0] != 0x7f || binData[1] != 'E' || binData[2] != 'L' || binData[3] != 'F' {
		addLog("❌ 更新包中未找到有效的 ELF 可执行文件")
		return UpdateExecutionResult{Success: false, Message: "更新包无效：未找到合法的 daeX ELF 二进制", Logs: logs}
	}

	selfPath, err := os.Executable()
	if err != nil || selfPath == "" {
		selfPath = "/usr/local/bin/daex"
	}
	if resolved, rErr := filepath.EvalSymlinks(selfPath); rErr == nil {
		selfPath = resolved
	}

	tmpNew := selfPath + ".new"
	if err := atomicWriteFile(tmpNew, binData, 0755); err != nil {
		addLog("❌ 写入临时二进制失败: " + err.Error())
		return UpdateExecutionResult{Success: false, Message: "写入新版本二进制失败: " + err.Error(), Logs: logs}
	}

	vOut, vErr := exec.Command(tmpNew, "--version").CombinedOutput()
	if vErr != nil {
		_ = os.Remove(tmpNew)
		addLog("❌ 新版本二进制自检失败: " + strings.TrimSpace(string(vOut)))
		return UpdateExecutionResult{Success: false, Message: "新版本二进制与当前系统架构不兼容", Logs: logs}
	}
	addLog("新版本自检通过: " + strings.TrimSpace(string(vOut)))

	bakPath := selfPath + ".bak"
	if oldBytes, rErr := os.ReadFile(selfPath); rErr == nil {
		if bErr := atomicWriteFile(bakPath, oldBytes, 0755); bErr == nil {
			addLog("已备份当前版本至: " + bakPath)
		}
	}

	if err := os.Rename(tmpNew, selfPath); err != nil {
		_ = os.Remove(tmpNew)
		addLog("❌ 替换主程序失败: " + err.Error())
		return UpdateExecutionResult{Success: false, Message: "替换主程序失败: " + err.Error(), Logs: logs}
	}
	addLog("✅ daeX 主程序已替换完成，将在 1.5 秒后自动重启 daex 服务...")

	go func() {
		time.Sleep(1500 * time.Millisecond)
		bgCtx, bgCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer bgCancel()
		_, _ = osServiceAction(bgCtx, "daex", "restart")
	}()

	return UpdateExecutionResult{
		Success: true,
		Message: "daeX 更新成功 (" + strings.TrimSpace(string(vOut)) + ")，服务正在自动重启...",
		Logs:    logs,
	}
}
