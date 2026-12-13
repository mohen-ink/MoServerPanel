package native

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

// The socket accepts fixed installation actions, never package names or flags.
func Install(ctx context.Context, req Request) (any, error) {
	var packages []string
	switch req.Action {
	case "install-nginx":
		if _, err := exec.LookPath("nginx"); err == nil {
			return nil, nil
		}
		packages = []string{"nginx"}
	case "install-fail2ban":
		if _, err := exec.LookPath("fail2ban-client"); err != nil {
			packages = []string{"fail2ban", "python3-systemd"}
		} else if Command(ctx, "/usr/bin/python3", "-c", "import systemd.journal").Run() != nil {
			packages = []string{"python3-systemd"}
		}
	default:
		return nil, errors.New("未知安装操作")
	}
	lock, err := os.OpenFile("/run/mo-server-panel-install.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	defer lock.Close()
	if unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return nil, errors.New("已有安装任务正在运行")
	}

	if len(packages) > 0 {
		if _, err := exec.LookPath("apt-get"); err != nil {
			return nil, errors.New("当前系统缺少 apt-get")
		}
		if err := installCommand(ctx, "apt-get", "-q", "update"); err != nil {
			return nil, err
		}
		// On a new Debian installation sshd may default to a missing auth.log.
		if req.Action == "install-fail2ban" {
			if _, err := os.Stat("/etc/fail2ban"); errors.Is(err, os.ErrNotExist) {
				if err := os.MkdirAll("/etc/fail2ban/jail.d", 0755); err != nil {
					return nil, err
				}
				if err := os.WriteFile("/etc/fail2ban/jail.d/mo-server-panel-journal.local", []byte("[sshd]\nbackend = systemd\nbantime = -1\n"), 0644); err != nil {
					return nil, err
				}
			}
		}
		freshService := false
		if req.Action == "install-nginx" {
			state, err := Command(ctx, "systemctl", "show", "--property=LoadState", "--value", "nginx.service").Output()
			if err != nil && len(state) == 0 {
				return nil, fmt.Errorf("读取 Nginx 服务状态失败: %w", err)
			}
			freshService = strings.TrimSpace(string(state)) == "not-found"
		}
		args := append([]string{"-q", "-y", "--no-install-recommends", "-o", "DPkg::Lock::Timeout=30", "install"}, packages...)
		if err := installCommand(ctx, "apt-get", args...); err != nil {
			return nil, err
		}
		// Only undo the distribution service created by this installation.
		if freshService {
			if err := installCommand(ctx, "systemctl", "disable", "--now", "nginx.service"); err != nil {
				return nil, err
			}
		}
	}
	if req.Action == "install-nginx" {
		return nil, installCommand(ctx, "nginx", "-v")
	}
	if err := installCommand(ctx, "systemctl", "enable", "--now", "fail2ban.service"); err != nil {
		return nil, err
	}
	if err := installCommand(ctx, "fail2ban-client", "-t"); err != nil {
		return nil, err
	}
	for n := 0; n < 20; n++ {
		if Command(ctx, "fail2ban-client", "status").Run() == nil {
			return nil, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return nil, errors.New("fail2ban 未启动")
}

func installCommand(ctx context.Context, name string, args ...string) error {
	cmd := Command(ctx, name, args...)
	cmd.Env = append(cmd.Env, "DEBIAN_FRONTEND=noninteractive", "NEEDRESTART_MODE=l")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	message := strings.TrimSpace(string(out))
	if len(message) > 600 {
		message = message[len(message)-600:]
	}
	if message == "" {
		message = err.Error()
	}
	return fmt.Errorf("%s: %s", name, message)
}
