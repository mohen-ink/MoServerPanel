//go:build linux

package updater

import (
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/mohen-ink/MoServerPanel/internal/native"
	"github.com/mohen-ink/MoServerPanel/internal/service"
	"golang.org/x/sys/unix"
	"os"
	"runtime"
)

const delegateToService = true

func CanApply() bool {
	exe, err := os.Executable()
	if err != nil || exe != "/usr/local/bin/mo-server-panel" || !service.IsWindowsService() || os.Geteuid() == 0 {
		return false
	}
	socket, err := os.Stat(native.Socket)
	return err == nil && socket.Mode()&os.ModeSocket != 0
}

func delegateUpgrade(ctx context.Context, version string) error {
	if !CanApply() {
		return errors.New("未安装 systemd 控制服务，需使用本机 CLI 更新")
	}
	return native.Call(ctx, "upgrade", version, nil, nil)
}

func ApplyServiceUpgrade(ctx context.Context, current string, req native.Request) error {
	var target string
	if json.Unmarshal(req.Payload, &target) != nil || target == "" {
		return errors.New("未指定升级版本")
	}
	lock, err := os.OpenFile("/run/mo-server-panel-update.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return errors.New("升级任务已在运行")
	}
	mgr := NewManager(current, nil)
	release, err := mgr.Check(ctx)
	if err != nil {
		return err
	}
	if !release.HasUpdate || release.LatestVersion != target {
		return errors.New("发布版本发生变化，请重新检查")
	}
	if err := mgr.ApplyCLI(ctx, release, nil); err != nil {
		return err
	}
	return service.RestartAfterUpgrade()
}

func verifyExecutable(path string) error {
	f, err := elf.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	expected := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[runtime.GOARCH]
	if f.Machine != expected || f.Class != elf.ELFCLASS64 || f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN {
		return fmt.Errorf("ELF 不匹配当前 Linux %s 平台", runtime.GOARCH)
	}
	return nil
}
