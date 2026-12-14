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
	if shell == "sh" || shell == "/bin/sh" {
		return "/bin/sh"
	}
	if _, err := os.Stat("/bin/bash"); err != nil {
		return "/bin/sh"
	}
	return "/bin/bash"
}

func DefaultWorkDir() string { return ResolveWorkDir("") }

func ResolveWorkDir(configured string) string {
	if filepath.IsAbs(configured) {
		if err := os.MkdirAll(configured, 0700); err == nil {
			return filepath.Clean(configured)
		}
	}
	if current, err := user.Current(); err == nil {
		if info, err := os.Stat(current.HomeDir); err == nil && info.IsDir() {
			return current.HomeDir
		}
	}
	if info, err := os.Stat(DefaultWorkDirPath); err == nil && info.IsDir() {
		return DefaultWorkDirPath
	}
	return "/"
}

func interactiveShell(shell, workDir string) *exec.Cmd {
	path := ShellCommand(shell)
	flag := "-i"
	if path == "/bin/bash" {
		flag = "-l"
	}
	cmd := exec.Command(path, flag)
	cmd.Dir = workDir
	cmd.Env = append(cmd.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor", "SHELL="+path)
	if current, err := user.Current(); err == nil {
		cmd.Env = append(cmd.Env, "HOME="+current.HomeDir, "USER="+current.Username)
	}
	if _, ok := os.LookupEnv("PATH"); !ok {
		cmd.Env = append(cmd.Env, "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	}
	if _, ok := os.LookupEnv("LANG"); !ok {
		cmd.Env = append(cmd.Env, "LANG=C.UTF-8")
	}
	return cmd
}

type linuxTerminal struct {
	master   *os.File
	cmd      *exec.Cmd
	waitDone chan struct{}
	waitErr  error
	close    sync.Once
}

func Start(shell string, cols, rows int, workDir string) (Terminal, error) {
	if workDir == "" {
		workDir = DefaultWorkDir()
	}
	return StartCommand(interactiveShell(shell, workDir), cols, rows)
}

func StartCommand(cmd *exec.Cmd, cols, rows int) (Terminal, error) {
	if cols <= 0 {
		cols = 120
	}
	if rows <= 0 {
		rows = 32
	}
	masterFD, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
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
	slaveFD, err := unix.Open(fmt.Sprintf("/dev/pts/%d", ptyNumber), unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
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
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		slave.Close()
		unix.Close(masterFD)
		return nil, fmt.Errorf("start command: %w", err)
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
	raw, err := t.master.SyscallConn()
	if err != nil {
		return err
	}
	var resizeErr error
	if err := raw.Control(func(fd uintptr) {
		resizeErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: uint16(cols), Row: uint16(rows)})
	}); err != nil {
		return err
	}
	return resizeErr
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
				<-t.waitDone
			}
		}
	})
	return closeErr
}
