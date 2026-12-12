//go:build linux

package nginx

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"win-server-panel/internal/config"
)

func hasEmbeddedNginx() bool                               { return false }
func resolveNginxDir(store *config.Store, _ string) string { return store.NginxDir() }
func validateNginxCustomPath(customPath *string) error {
	if customPath != nil && strings.TrimSpace(*customPath) != "" {
		return errors.New("Linux 使用系统 Nginx 和面板隔离配置，不支持自定义 Nginx 配置目录")
	}
	return nil
}

func mimeTypesPath() string {
	if _, err := os.Stat("/etc/nginx/mime.types"); err == nil {
		return "/etc/nginx/mime.types"
	}
	return "/etc/mime.types"
}

func nginxExecutablePath(dir string) string {
	local := filepath.Join(dir, "nginx")
	if info, err := os.Stat(local); err == nil && !info.IsDir() {
		return local
	}
	if exe, err := exec.LookPath("nginx"); err == nil {
		return exe
	}
	return local
}

func writeManagedConfig(path string, data []byte, mode os.FileMode) error {
	if previous, err := os.ReadFile(path); err == nil {
		backup := fmt.Sprintf("%s.bak.%s", path, time.Now().UTC().Format("20060102T150405.000000000"))
		if err := os.WriteFile(backup, previous, 0o600); err != nil {
			return fmt.Errorf("备份现有 Nginx 配置失败: %w", err)
		}
		if backups, globErr := filepath.Glob(path + ".bak.*"); globErr == nil && len(backups) > 5 {
			sort.Strings(backups)
			for _, old := range backups[:len(backups)-5] {
				_ = os.Remove(old)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".msp-nginx-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func EnsureExtracted(string) error {
	return errors.New("Linux 使用系统 Nginx，不支持内嵌 Windows Nginx")
}
