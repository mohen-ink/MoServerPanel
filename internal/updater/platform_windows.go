//go:build windows

package updater

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/mohen-ink/MoServerPanel/internal/platformproc"
	"github.com/mohen-ink/MoServerPanel/internal/service"
)

const DefaultAssetName = "mo-server-panel.exe"

func currentAssetName() string { return DefaultAssetName }

func CanApply() bool { return true }

func verifyExecutable(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [2]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("读取文件头失败: %w", err)
	}
	if magic[0] != 'M' || magic[1] != 'Z' {
		return errors.New("下载的文件不是有效的 Windows 可执行程序（缺少 MZ 头）")
	}
	return nil
}

// CleanupOldBinary removes the leftover "<exe>.old" binary created during a previous self-update.
func CleanupOldBinary() {
	exePath, err := currentExePath()
	if err != nil {
		return
	}
	oldPath := exePath + ".old"
	if _, err := os.Stat(oldPath); err == nil {
		if rmErr := os.Remove(oldPath); rmErr != nil {
			log.Printf("[updater] cleanup %s skipped: %v", oldPath, rmErr)
		} else {
			log.Printf("[updater] cleaned up previous binary %s", oldPath)
		}
	}
}

func replaceBinary(exePath, newPath string) error {
	oldPath := exePath + ".old"
	_ = os.Remove(oldPath)
	if err := os.Rename(exePath, oldPath); err != nil {
		return fmt.Errorf("备份当前可执行文件失败: %w", err)
	}
	if err := os.Rename(newPath, exePath); err != nil {
		// Roll back immediately so the system is never left without the binary
		_ = os.Rename(oldPath, exePath)
		return fmt.Errorf("替换可执行文件失败（已回滚）: %w", err)
	}

	return nil
}

func (m *Manager) triggerRestart(targetVersion string) error {
	if service.IsManagedService() {
		m.setStatus(func(s *Status) {
			s.State = StateRestarting
			s.RestartMode = "service"
			s.Message = fmt.Sprintf("已更新到 v%s，正在重启服务...", targetVersion)
		})
		script := fmt.Sprintf(
			"Start-Sleep -Seconds 2\n"+
				"Stop-Service -Name '%s' -Force -ErrorAction SilentlyContinue\n"+
				"for ($i = 0; $i -lt 40; $i++) {\n"+
				"  $s = Get-Service -Name '%s' -ErrorAction SilentlyContinue\n"+
				"  if (-not $s -or $s.Status -eq 'Stopped') { break }\n"+
				"  Start-Sleep -Milliseconds 500\n"+
				"}\n"+
				"Start-Sleep -Milliseconds 500\n"+
				"for ($j = 0; $j -lt 5; $j++) {\n"+
				"  try { Start-Service -Name '%s' -ErrorAction Stop; break } catch { Start-Sleep -Seconds 1 }\n"+
				"}\n",
			service.ServiceName, service.ServiceName, service.ServiceName,
		)
		if err := spawnDetachedPowerShell(script); err != nil {
			return err
		}
		m.serviceRestartTimeout(targetVersion)
		return nil
	}

	exePath, err := currentExePath()
	if err != nil {
		return err
	}

	m.setStatus(func(s *Status) {
		s.State = StateRestarting
		s.RestartMode = "foreground"
		s.Message = fmt.Sprintf("已更新到 v%s，正在重启面板进程...", targetVersion)
	})

	// Build a detached PowerShell command that waits for current PID to exit, then launches the new exe with the same args.
	pid := os.Getpid()
	var argList []string
	for _, a := range os.Args[1:] {
		argList = append(argList, "'"+strings.ReplaceAll(a, "'", "''")+"'")
	}
	quotedExe := "'" + strings.ReplaceAll(exePath, "'", "''") + "'"
	quotedDir := "'" + strings.ReplaceAll(filepath.Dir(exePath), "'", "''") + "'"
	startExpr := fmt.Sprintf("Start-Process -FilePath %s -WorkingDirectory %s", quotedExe, quotedDir)
	if len(argList) > 0 {
		startExpr += fmt.Sprintf(" -ArgumentList @(%s)", strings.Join(argList, ","))
	}
	script := fmt.Sprintf(
		"Start-Sleep -Seconds 1\nWait-Process -Id %d -Timeout 20 -ErrorAction SilentlyContinue\nStart-Sleep -Milliseconds 500\n%s\n",
		pid, startExpr,
	)
	if err := spawnDetachedPowerShell(script); err != nil {
		return err
	}

	// Give the HTTP polling response a brief window to read "restarting", then gracefully shut down.
	go func() {
		time.Sleep(1500 * time.Millisecond)
		if m.shutdownFn != nil {
			m.shutdownFn()
		} else {
			os.Exit(0)
		}
	}()
	return nil
}

func spawnDetachedPowerShell(script string) error {
	// NOTE: Do NOT combine DETACHED_PROCESS (0x08) with CREATE_NO_WINDOW (0x08000000);
	// on Windows they conflict and cause powershell.exe to exit silently without running the script.
	cmd := exec.Command(
		"powershell.exe",
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-WindowStyle", "Hidden",
		"-EncodedCommand", encodePowerShellCommand(script),
	)
	// CREATE_NO_WINDOW (0x08000000) | CREATE_NEW_PROCESS_GROUP (0x00000200)
	platformproc.ConfigureDetached(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

func encodePowerShellCommand(script string) string {
	u16 := utf16.Encode([]rune(script))
	b := make([]byte, len(u16)*2)
	for i, v := range u16 {
		b[i*2], b[i*2+1] = byte(v), byte(v>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}
