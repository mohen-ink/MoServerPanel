//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	ServiceName = "MoServerPanel"
	DisplayName = "MoServerPanel Lightweight Management Panel"
	Description = "Lightweight server management panel"
	unitPath    = "/etc/systemd/system/mo-server-panel.service"
)

type RunnerFunc func(context.Context) error

func IsWindowsService() bool {
	return os.Getenv("INVOCATION_ID") != "" || os.Getenv("JOURNAL_STREAM") != ""
}

func RunAsService(run RunnerFunc) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx)
}

func Install(port int, dataDir string) error {
	if os.Geteuid() != 0 {
		return errors.New("安装 systemd 服务需要 root 权限")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	args := []string{}
	if port > 0 {
		args = append(args, "--port", strconv.Itoa(port))
	}
	if dataDir != "" {
		args = append(args, "--data-dir", dataDir)
	}
	command := systemdQuote(exe)
	for _, arg := range args {
		command += " " + systemdQuote(arg)
	}
	serviceUser := ""
	if _, err := user.Lookup("mo-server-panel"); err == nil {
		serviceUser = "User=mo-server-panel\nGroup=mo-server-panel\n"
	}
	writePaths := "/var/lib/mo-server-panel /var/log/mo-server-panel"
	if dataDir != "" {
		absData, err := filepath.Abs(dataDir)
		if err != nil {
			return err
		}
		writePaths += " " + systemdEscapePath(absData)
	}
	unit := "[Unit]\nDescription=" + Description + "\nAfter=network-online.target\nWants=network-online.target\n\n" +
		"[Service]\nType=simple\n" + serviceUser + "ExecStart=" + command + "\nRestart=on-failure\nRestartSec=5s\n" +
		"NoNewPrivileges=true\nProtectSystem=full\nProtectHome=true\nPrivateTmp=true\nReadWritePaths=" + writePaths + "\n" +
		"AmbientCapabilities=CAP_NET_BIND_SERVICE\nCapabilityBoundingSet=CAP_NET_BIND_SERVICE\nUMask=0077\n\n[Install]\nWantedBy=multi-user.target\n"
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
		return fmt.Errorf("写入 systemd unit 失败: %w", err)
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	if err := systemctl("enable", "--now", "mo-server-panel.service"); err != nil {
		return err
	}
	return nil
}

func Uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("卸载 systemd 服务需要 root 权限")
	}
	_ = systemctl("disable", "--now", "mo-server-panel.service")
	if err := os.Remove(unitPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return systemctl("daemon-reload")
}

func Start() error { return systemctl("start", "mo-server-panel.service") }
func Stop() error  { return systemctl("stop", "mo-server-panel.service") }

func Status() (string, error) {
	out, err := exec.Command("systemctl", "is-active", "mo-server-panel.service").CombinedOutput()
	switch strings.TrimSpace(string(out)) {
	case "active":
		return "running", nil
	case "inactive":
		return "stopped", nil
	case "activating":
		return "starting", nil
	case "deactivating":
		return "stopping", nil
	}
	if _, statErr := os.Stat(unitPath); errors.Is(statErr, os.ErrNotExist) {
		return "not_installed", nil
	}
	if err != nil {
		return "unknown", fmt.Errorf("systemctl is-active: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func systemctl(args ...string) error {
	out, err := exec.Command("systemctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl %s 失败: %s: %w", strings.Join(args, " "), strings.TrimSpace(string(out)), err)
	}
	return nil
}

func systemdQuote(value string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "", "%", "%%").Replace(value) + "\""
}

func systemdEscapePath(value string) string { return strings.ReplaceAll(value, " ", "\\x20") }
