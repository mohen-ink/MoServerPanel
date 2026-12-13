//go:build linux

package updater

import (
	"debug/elf"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/service"
	"golang.org/x/sys/unix"
)

const (
	LinuxAMD64AssetName = "mo-server-panel-linux-amd64"
	LinuxARM64AssetName = "mo-server-panel-linux-arm64"
)

func currentAssetName() string {
	if runtime.GOARCH == "arm64" {
		return LinuxARM64AssetName
	}
	return LinuxAMD64AssetName
}

func CanApply() bool {
	if os.Geteuid() != 0 {
		return false
	}
	exe, err := currentExePath()
	return err == nil && unix.Access(exe, unix.X_OK) == nil && unix.Access(filepath.Dir(exe), unix.W_OK) == nil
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

func replaceBinary(exePath, newPath string) error {
	oldPath := exePath + ".old"
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Link(exePath, oldPath); err != nil {
		return fmt.Errorf("创建升级备份失败: %w", err)
	}
	return os.Rename(newPath, exePath)
}

func (m *Manager) triggerRestart(targetVersion string) error {
	if !service.IsManagedService() {
		m.setStatus(func(s *Status) {
			s.State = StateDone
			s.RestartMode = "manual"
			s.Message = fmt.Sprintf("已更新到 v%s，请手动重启面板进程以生效", targetVersion)
		})
		return nil
	}

	m.setStatus(func(s *Status) {
		s.State = StateRestarting
		s.RestartMode = "service"
		s.Message = fmt.Sprintf("已更新到 v%s，正在重启服务...", targetVersion)
	})
	go func() {
		time.Sleep(1500 * time.Millisecond)
		timer := m.serviceRestartTimeout(targetVersion)
		if err := exec.Command("systemctl", "--no-block", "restart", "mo-server-panel.service").Run(); err != nil && timer.Stop() {
			m.mu.Lock()
			m.status.State = StateError
			m.status.Message = "自动重启失败"
			m.status.Error = fmt.Sprintf("新版本已写入，请手动重启面板服务: %v", err)
			m.busy = false
			m.mu.Unlock()
		}
	}()
	return nil
}
