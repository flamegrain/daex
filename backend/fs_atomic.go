package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// configWriteMu serializes all writes/rollbacks touching active config.dae and profile files.
var configWriteMu sync.Mutex

// atomicWriteFile writes data to a temporary file in the same directory, fsyncs, sets permissions,
// and atomically renames it into place so partial writes or ETXTBSY never corrupt live files.
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".daex-atomic-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// reloadOrRestartDae attempts systemctl reload first and falls back to restart if reload fails.
func reloadOrRestartDae(ctx context.Context, serviceName string) error {
	defer appState.invalidateStatusCache()
	defer invalidateEgressCache()
	svc := strings.TrimSpace(serviceName)
	if svc == "" {
		svc = "dae"
	}
	out, err := exec.CommandContext(ctx, "systemctl", "reload", svc).CombinedOutput()
	if err == nil {
		return nil
	}
	out2, err2 := exec.CommandContext(ctx, "systemctl", "restart", svc).CombinedOutput()
	if err2 == nil {
		return nil
	}
	return fmt.Errorf("reload failed (%v: %s); restart failed (%v: %s)",
		err, strings.TrimSpace(string(out)), err2, strings.TrimSpace(string(out2)))
}
