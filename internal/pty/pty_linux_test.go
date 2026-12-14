//go:build linux

package pty

import (
	"os"
	"os/exec"
	"os/user"
	"slices"
	"testing"
	"time"
)

func TestInteractiveShell(t *testing.T) {
	defaultPath, defaultFlag := "/bin/bash", "-l"
	if _, err := os.Stat(defaultPath); err != nil {
		defaultPath, defaultFlag = "/bin/sh", "-i"
	}
	for _, tc := range []struct{ shell, path, flag string }{
		{"sh", "/bin/sh", "-i"},
		{"/bin/sh", "/bin/sh", "-i"},
		{"bash", defaultPath, defaultFlag},
		{"/bin/bash", defaultPath, defaultFlag},
		{"", defaultPath, defaultFlag},
		{"unknown", defaultPath, defaultFlag},
	} {
		cmd := interactiveShell(tc.shell, "/tmp")
		if !slices.Equal(cmd.Args, []string{tc.path, tc.flag}) || !slices.Contains(cmd.Environ(), "SHELL="+tc.path) {
			t.Errorf("unexpected command or SHELL for %q: %v", tc.shell, cmd.Args)
		}
	}
}

func TestInteractiveShellEnvironment(t *testing.T) {
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERM", "dumb")
	t.Setenv("COLORTERM", "old")
	t.Setenv("PATH", "/custom/bin")
	t.Setenv("LANG", "zh_CN.UTF-8")
	env := interactiveShell("sh", "/tmp").Environ()
	for _, want := range []string{
		"TERM=xterm-256color", "COLORTERM=truecolor", "HOME=" + current.HomeDir,
		"USER=" + current.Username, "PATH=/custom/bin", "LANG=zh_CN.UTF-8",
	} {
		if !slices.Contains(env, want) {
			t.Errorf("missing %q", want)
		}
	}

	os.Unsetenv("PATH")
	os.Unsetenv("LANG")
	env = interactiveShell("sh", "/tmp").Environ()
	for _, want := range []string{"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C.UTF-8"} {
		if !slices.Contains(env, want) {
			t.Errorf("missing default %q", want)
		}
	}
}

func TestResolveWorkDirIgnoresRelativePath(t *testing.T) {
	if got, want := ResolveWorkDir("."), DefaultWorkDir(); got != want {
		t.Fatalf("ResolveWorkDir(.) = %q, want %q", got, want)
	}
}

func TestStartCommandClose(t *testing.T) {
	cmd := exec.Command("/bin/cat")
	term, err := StartCommand(cmd, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer term.Close()
	if err := term.Resize(120, 32); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { defer close(done); _, _ = term.Read(make([]byte, 1)) }()
	if err := term.Close(); err != nil {
		t.Fatal(err)
	}
	if cmd.ProcessState == nil {
		t.Fatal("child not reaped")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("blocked PTY reader")
	}
}
