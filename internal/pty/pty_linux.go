//go:build linux

package pty

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const DefaultWorkDirPath = "/tmp"

type Terminal interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	Wait(ctx context.Context) (uint32, error)
}

func ShellCommand(shell string) string {
	if shell == "bash" || shell == "/bin/bash" {
		return "/bin/bash"
	}
	return "/bin/sh"
}

func DefaultWorkDir() string { return ResolveWorkDir("") }

func ResolveWorkDir(configured string) string {
	if filepath.IsAbs(configured) {
		if err := os.MkdirAll(configured, 0700); err == nil {
			return filepath.Clean(configured)
		}
	}
	candidates := []string{strings.TrimSpace(configured)}
	if current, err := user.Current(); err == nil && current.HomeDir != "" {
		candidates = append(candidates, current.HomeDir)
	}
	candidates = append(candidates, "/tmp")
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		clean := filepath.Clean(candidate)
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			return clean
		}
	}
	return "/"
}

type linuxTerminal struct {
	master   *os.File
	cmd      *exec.Cmd
	waitDone chan struct{}
	waitErr  error
	close    sync.Once
}

func Start(shell string, cols, rows int, workDir string) (Terminal, error) {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}
	if workDir == "" {
		workDir = DefaultWorkDir()
	}
	masterFD, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open PTY: %w", err)
	}
	unlock := 0
	if err := unix.IoctlSetPointerInt(masterFD, unix.TIOCSPTLCK, unlock); err != nil {
		unix.Close(masterFD)
		return nil, fmt.Errorf("unlock PTY: %w", err)
	}
	ptyNumber, err := unix.IoctlGetInt(masterFD, unix.TIOCGPTN)
	if err != nil {
		unix.Close(masterFD)
		return nil, fmt.Errorf("get PTY number: %w", err)
	}
	slaveFD, err := unix.Open(fmt.Sprintf("/dev/pts/%d", ptyNumber), unix.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		unix.Close(masterFD)
		return nil, fmt.Errorf("open PTY slave: %w", err)
	}
	window := &unix.Winsize{Col: uint16(cols), Row: uint16(rows)}
	if err := unix.IoctlSetWinsize(masterFD, unix.TIOCSWINSZ, window); err != nil {
		unix.Close(slaveFD)
		unix.Close(masterFD)
		return nil, fmt.Errorf("set PTY size: %w", err)
	}
	slave := os.NewFile(uintptr(slaveFD), "pty-slave")
	cmd := exec.Command(ShellCommand(shell), "-i")
	cmd.Dir = workDir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		slave.Close()
		unix.Close(masterFD)
		return nil, fmt.Errorf("start shell: %w", err)
	}
	_ = slave.Close()
	term := &linuxTerminal{master: os.NewFile(uintptr(masterFD), "pty-master"), cmd: cmd, waitDone: make(chan struct{})}
	go func() {
		term.waitErr = cmd.Wait()
		close(term.waitDone)
	}()
	return term, nil
}

func (t *linuxTerminal) Read(p []byte) (int, error)  { return t.master.Read(p) }
func (t *linuxTerminal) Write(p []byte) (int, error) { return t.master.Write(p) }

func (t *linuxTerminal) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	return unix.IoctlSetWinsize(int(t.master.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
}

func (t *linuxTerminal) Wait(ctx context.Context) (uint32, error) {
	select {
	case <-t.waitDone:
		if t.waitErr == nil {
			return 0, nil
		}
		if exit, ok := t.waitErr.(*exec.ExitError); ok {
			if status, ok := exit.Sys().(syscall.WaitStatus); ok {
				return uint32(status.ExitStatus()), nil
			}
		}
		return 1, t.waitErr
	case <-ctx.Done():
		return 1, ctx.Err()
	}
}

func (t *linuxTerminal) Close() error {
	var closeErr error
	t.close.Do(func() {
		closeErr = t.master.Close()
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Signal(syscall.SIGHUP)
			select {
			case <-t.waitDone:
			case <-time.After(2 * time.Second):
				_ = t.cmd.Process.Kill()
			}
		}
	})
	return closeErr
}
