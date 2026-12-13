//go:build linux

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	ServiceName = "MoServerPanel"
	DisplayName = "MoServerPanel Lightweight Management Panel"
	Description = "Lightweight server management panel"
	unitPath    = "/etc/systemd/system/mo-server-panel.service"
)

type RunnerFunc func(context.Context) error

func IsManagedService() bool {
	return os.Getenv("INVOCATION_ID") != ""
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
	command := systemdQuote(exe)
	if port > 0 {
		command += " --port " + strconv.Itoa(port)
	}
	if dataDir != "" {
		dataDir, err = filepath.Abs(dataDir)
		if err != nil {
			return err
		}
		command += " --data-dir " + systemdQuote(dataDir)
	}
	unit := `[Unit]
Description=` + Description + `
After=network-online.target nftables.service ufw.service firewalld.service
Wants=network-online.target

[Service]
Type=simple
User=root
ExecStart=` + command + `
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
`
	if err := writeUnit(unit); err != nil {
		return err
	}
	if err := removeLegacyUnits(); err != nil {
		return err
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	if err := systemctl("enable", "mo-server-panel.service"); err != nil {
		return err
	}
	return Restart()
}

func removeLegacyUnits() error {
	for _, name := range []string{"mo-server-panel-control.socket", "mo-server-panel-control@.service"} {
		path := filepath.Join(filepath.Dir(unitPath), name)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		// The template has no install section or running instance of its own.
		if err := systemctl("disable", "--now", name); err != nil && strings.HasSuffix(name, ".socket") {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}

func panelUnit(data []byte) bool {
	return strings.HasPrefix(string(data), "# MoServerPanel\n") || strings.HasPrefix(string(data), "[Unit]\nDescription="+Description+"\n")
}

func writeUnit(contents string) error {
	if old, err := os.ReadFile(unitPath); err == nil && !panelUnit(old) {
		return fmt.Errorf("拒绝覆盖非面板单元 %s", unitPath)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(unitPath), ".msp-unit-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString("# MoServerPanel\n" + contents)
	if err == nil {
		err = tmp.Chmod(0644)
	}
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), unitPath)
}

func Uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("卸载 systemd 服务需要 root 权限")
	}
	data, err := os.ReadFile(unitPath)
	if err == nil {
		if !panelUnit(data) {
			return fmt.Errorf("拒绝删除非面板单元 %s", unitPath)
		}
		if err := systemctl("disable", "--now", "mo-server-panel.service"); err != nil {
			return err
		}
		if err := os.Remove(unitPath); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := removeLegacyUnits(); err != nil {
		return err
	}
	return systemctl("daemon-reload")
}

func Restart() error { return systemctl("restart", "mo-server-panel.service") }

func RestartAfterUpgrade(binaryPath string) error {
	err := Restart()
	if err == nil {
		time.Sleep(3 * time.Second)
		state, statusErr := Status()
		if statusErr == nil && state == "running" {
			return nil
		}
		err = errors.Join(fmt.Errorf("新服务状态 %s", state), statusErr)
	}
	if restore := os.Rename(binaryPath+".old", binaryPath); errors.Is(restore, os.ErrNotExist) {
		return err
	} else if restore != nil {
		return errors.Join(err, restore)
	}
	return errors.Join(fmt.Errorf("程序已回滚: %w", err), Restart())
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
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "\\n", "\r", "\\r", "%", "%%", "$", "$$").Replace(value) + "\""
}
