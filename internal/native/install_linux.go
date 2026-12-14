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

func Command(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	return cmd
}

func Lock(path string, flags int) (*os.File, error) {
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|flags); err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func InstallLock() (*os.File, error) {
	lock, err := Lock("/run/mo-server-panel-install.lock", unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return nil, errors.New("已有安装任务正在运行")
	}
	return lock, err
}

func installLock() (*os.File, error) { return InstallLock() }

func aptInstall(ctx context.Context, packages ...string) error {
	if err := installCommand(ctx, "apt-get", "-q", "update"); err != nil {
		return err
	}
	args := append([]string{"-q", "-y", "--no-install-recommends", "-o", "DPkg::Lock::Timeout=30", "install"}, packages...)
	return installCommand(ctx, "apt-get", args...)
}

func InstallNginx(ctx context.Context) error {
	lock, err := installLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if _, err := exec.LookPath("nginx"); err == nil {
		return nil
	}
	state, err := Command(ctx, "systemctl", "show", "--property=LoadState", "--value", "nginx.service").Output()
	if err != nil && len(state) == 0 {
		return fmt.Errorf("读取 Nginx 服务状态失败: %w", err)
	}
	if err := aptInstall(ctx, "nginx"); err != nil {
		return err
	}
	// Only disable the distribution service created by this installation.
	if strings.TrimSpace(string(state)) == "not-found" {
		if err := installCommand(ctx, "systemctl", "disable", "--now", "nginx.service"); err != nil {
			return err
		}
	}
	return installCommand(ctx, "nginx", "-v")
}

func InstallFail2Ban(ctx context.Context) error {
	lock, err := installLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if _, err := exec.LookPath("fail2ban-client"); err != nil {
		// A fresh Debian system may have no auth.log.
		if _, err := os.Stat("/etc/fail2ban"); errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll("/etc/fail2ban/jail.d", 0755); err != nil {
				return err
			}
			if err := os.WriteFile("/etc/fail2ban/jail.d/mo-server-panel-journal.local", []byte("[sshd]\nbackend = systemd\nbantime = -1\n"), 0644); err != nil {
				return err
			}
		}
		if err := aptInstall(ctx, "fail2ban", "python3-systemd"); err != nil {
			return err
		}
	} else if Command(ctx, "/usr/bin/python3", "-c", "import systemd.journal").Run() != nil {
		if err := aptInstall(ctx, "python3-systemd"); err != nil {
			return err
		}
	}
	if err := installCommand(ctx, "systemctl", "enable", "--now", "fail2ban.service"); err != nil {
		return err
	}
	if err := installCommand(ctx, "fail2ban-client", "-t"); err != nil {
		return err
	}
	for n := 0; n < 20; n++ {
		if Command(ctx, "fail2ban-client", "status").Run() == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return errors.New("fail2ban 未启动")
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
