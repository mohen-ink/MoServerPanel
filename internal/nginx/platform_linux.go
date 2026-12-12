//go:build linux

package nginx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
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

func nginxExecutablePath(_ string) string {
	if _, err := os.Stat("/usr/sbin/nginx"); err == nil {
		return "/usr/sbin/nginx"
	}
	if exe, err := exec.LookPath("nginx"); err == nil {
		return exe
	}
	return "/usr/sbin/nginx"
}

func managedProcess(pid int32, dir string) bool {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return false
	}
	command := strings.ReplaceAll(string(raw), "\x00", " ")
	return strings.Contains(command, "nginx: master process") && strings.Contains(command, " -p "+dir+"/ -c conf/nginx.conf")
}

const tempPaths = `client_body_temp_path temp/client;
    proxy_temp_path temp/proxy;
    fastcgi_temp_path temp/fastcgi;
    uwsgi_temp_path temp/uwsgi;
    scgi_temp_path temp/scgi;`

func writeManagedConfig(path string, data []byte, mode os.FileMode) error {
	if previous, err := os.ReadFile(path); err == nil {
		if bytes.Equal(data, previous) {
			return nil
		}
		if !bytes.HasPrefix(previous, []byte("# Managed by MoServerPanel")) && !bytes.HasPrefix(previous, []byte("# Site: ")) && !strings.HasSuffix(path, "_acme_temp.conf") {
			return fmt.Errorf("拒绝覆盖未知 Nginx 配置 %s", path)
		}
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
