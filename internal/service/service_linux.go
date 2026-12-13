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
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/native"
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
	login := os.Getenv("SUDO_USER")
	if login == "" {
		login = "root"
	}
	account, err := user.Lookup(login)
	if err != nil {
		return fmt.Errorf("找不到安装账号 %q: %w", login, err)
	}
	// Use the resolved numeric UID for both units. systemd uses its primary
	// group, which need not have the same name as the login.
	uid, err := strconv.ParseUint(account.Uid, 10, 32)
	if err != nil {
		return fmt.Errorf("无效的用户 ID: %w", err)
	}
	identity := strconv.FormatUint(uid, 10)
	if exe != "/usr/local/bin/mo-server-panel" {
		return errors.New("请使用安装脚本将程序安装到 /usr/local/bin/mo-server-panel")
	}
	for _, path := range []string{"/usr/local", "/usr/local/bin", exe} {
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return fmt.Errorf("服务程序与目录须归 root 所有且禁止其他用户写入: %s", path)
		}
	}
	if !filepath.IsAbs(dataDir) || strings.ContainsAny(dataDir, "\r\n$") {
		return errors.New("数据目录必须为绝对路径")
	}
	bounds := "CAP_NET_BIND_SERVICE"
	if uid == 0 {
		// A root Nginx master has to hand its temp directories to the worker,
		// drop the worker's privileges and signal it on reload.
		bounds += " CAP_CHOWN CAP_SETGID CAP_SETUID CAP_KILL"
	}
	unit := "[Unit]\nDescription=" + Description + "\nAfter=network-online.target\nWants=network-online.target\n\n" +
		"After=mo-server-panel-control.socket nftables.service ufw.service firewalld.service\nWants=mo-server-panel-control.socket\n" +
		"[Service]\nType=simple\nUser=" + identity + "\nEnvironment=MSP_USE_CONTROL_SOCKET=1\nExecStart=" + command + "\nRestart=on-failure\nRestartSec=5s\n" +
		"NoNewPrivileges=true\nProtectSystem=strict\nProtectHome=true\nPrivateTmp=true\nReadWritePaths=" + systemdQuote(dataDir) + "\n" +
		"AmbientCapabilities=CAP_NET_BIND_SERVICE\nCapabilityBoundingSet=" + bounds + "\nUMask=0077\n\n[Install]\nWantedBy=multi-user.target\n"
	socket := "[Unit]\nDescription=MoServerPanel control socket\n[Socket]\nListenStream=" + native.Socket + "\nSocketUser=" + identity + "\nSocketMode=0600\nAccept=yes\nRemoveOnStop=yes\nMaxConnections=8\n[Install]\nWantedBy=sockets.target\n"
	helper := "[Unit]\nDescription=MoServerPanel system control\n[Service]\nExecStart=" + systemdQuote(exe) + " system-control\nStandardInput=socket\nStandardOutput=socket\nStandardError=journal\nRuntimeMaxSec=13min\nNoNewPrivileges=yes\nPrivateTmp=yes\nProtectHome=yes\nUMask=0077\n"
	for path, contents := range map[string]string{unitPath: unit, controlSocket: socket, controlService: helper} {
		if err := writeUnit(path, contents); err != nil {
			return err
		}
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	if err := systemctl("enable", "mo-server-panel-control.socket"); err != nil {
		return err
	}
	// Recreate the socket so a previous installer's UID cannot retain access.
	if err := systemctl("restart", "mo-server-panel-control.socket"); err != nil {
		return err
	}
	if err := systemctl("enable", "mo-server-panel.service"); err != nil {
		return err
	}
	return Restart()
}

const controlSocket = "/etc/systemd/system/mo-server-panel-control.socket"
const controlService = "/etc/systemd/system/mo-server-panel-control@.service"

func writeUnit(path, contents string) error {
	if old, err := os.ReadFile(path); err == nil && !strings.HasPrefix(string(old), "# MoServerPanel\n") && !(path == unitPath && strings.HasPrefix(string(old), "[Unit]\nDescription="+Description+"\n")) {
		return fmt.Errorf("拒绝覆盖非面板单元 %s", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".msp-unit-*")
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
	return os.Rename(tmp.Name(), path)
}

func Uninstall() error {
	if os.Geteuid() != 0 {
		return errors.New("卸载 systemd 服务需要 root 权限")
	}
	for _, path := range []string{unitPath, controlSocket, controlService} {
		data, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !strings.HasPrefix(string(data), "# MoServerPanel\n") && !(path == unitPath && strings.HasPrefix(string(data), "[Unit]\nDescription="+Description+"\n")) {
			return fmt.Errorf("拒绝删除非面板单元 %s", path)
		}
		if path != controlService {
			if err := systemctl("disable", "--now", filepath.Base(path)); err != nil {
				return err
			}
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return systemctl("daemon-reload")
}

func Restart() error { return systemctl("restart", "mo-server-panel.service") }

func RestartAfterUpgrade() error {
	const path = "/usr/local/bin/mo-server-panel"
	running, err := os.Stat("/proc/self/exe")
	if err != nil {
		return err
	}
	backup, err := os.Stat(path + ".old")
	if err != nil || !os.SameFile(running, backup) {
		return errors.New("非系统安装路径，未重启现有服务")
	}
	err = Restart()
	if err == nil {
		time.Sleep(3 * time.Second)
		state, statusErr := Status()
		if statusErr == nil && state == "running" {
			return nil
		}
		err = fmt.Errorf("新服务状态 %s: %v", state, statusErr)
	}
	if restore := os.Rename(path+".old", path); restore != nil {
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
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", "", "%", "%%").Replace(value) + "\""
}
