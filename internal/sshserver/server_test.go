//go:build windows

package sshserver

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func getFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestEmbeddedSSHAndSFTP(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := config.NewStore(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	limiter := auth.NewRateLimiter(5, 5*time.Minute, 10*time.Minute)
	mgr := NewManager(store, limiter)

	workDir := filepath.Join(tmpDir, "ssh-work")
	port := getFreePort(t)
	if err := mgr.UpdateConfig(UpdateConfigInput{
		ListenAddr:   "127.0.0.1",
		Port:         port,
		Username:     "testuser",
		Password:     "TestSshPass99",
		DefaultShell: "cmd",
		WorkDir:      workDir,
		EnableSFTP:   true,
	}); err != nil {
		t.Fatalf("UpdateConfig: %v", err)
	}
	if st := mgr.Status(); st.WorkDir != workDir {
		t.Fatalf("Status().WorkDir = %q, want %q", st.WorkDir, workDir)
	}
	if err := mgr.UpdateConfig(UpdateConfigInput{
		ListenAddr:   "127.0.0.1",
		Port:         port,
		Username:     "testuser",
		DefaultShell: "cmd",
		WorkDir:      "relative/path",
		EnableSFTP:   true,
	}); err == nil {
		t.Fatal("expected error for relative WorkDir")
	}

	if err := mgr.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer mgr.Shutdown()

	addr := fmt.Sprintf("127.0.0.1:%d", port)

	// 1. Bad password must fail
	badCfg := &ssh.ClientConfig{
		User:            "testuser",
		Auth:            []ssh.AuthMethod{ssh.Password("WrongPassword")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         3 * time.Second,
	}
	if c, err := ssh.Dial("tcp", addr, badCfg); err == nil {
		c.Close()
		t.Fatal("expected wrong password to fail")
	}

	// 2. Valid password succeeds
	goodCfg := &ssh.ClientConfig{
		User:            "testuser",
		Auth:            []ssh.AuthMethod{ssh.Password("TestSshPass99")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	}
	client, err := ssh.Dial("tcp", addr, goodCfg)
	if err != nil {
		t.Fatalf("ssh.Dial failed: %v", err)
	}
	defer client.Close()

	// 3. Exec command works and runs inside configured WorkDir
	sess, err := client.NewSession()
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	out, err := sess.CombinedOutput("cd && echo hello-wsp-ssh")
	sess.Close()
	if err != nil {
		t.Fatalf("exec failed: %v (out=%s)", err, string(out))
	}
	if !strings.Contains(string(out), "hello-wsp-ssh") {
		t.Fatalf("unexpected exec output: %q", string(out))
	}
	if !strings.Contains(strings.ToLower(string(out)), strings.ToLower(filepath.Base(workDir))) {
		t.Fatalf("expected exec cwd inside %q, got output: %q", workDir, string(out))
	}

	// 4. SFTP file write & read works (relative path lands inside configured WorkDir)
	sc, err := sftp.NewClient(client)
	if err != nil {
		t.Fatalf("sftp.NewClient: %v", err)
	}
	f, err := sc.Create("sftp_check.txt")
	if err != nil {
		t.Fatalf("sftp Create: %v", err)
	}
	_, _ = f.Write([]byte("sftp-ok"))
	_ = f.Close()

	rf, err := sc.Open("sftp_check.txt")
	if err != nil {
		t.Fatalf("sftp Open: %v", err)
	}
	readBytes, _ := io.ReadAll(rf)
	_ = rf.Close()
	_ = sc.Close()
	if string(readBytes) != "sftp-ok" {
		t.Fatalf("unexpected SFTP read content: %q", string(readBytes))
	}
	if _, err := os.Stat(filepath.Join(workDir, "sftp_check.txt")); err != nil {
		t.Fatalf("expected SFTP relative file inside %q: %v", workDir, err)
	}

	// 5. Session tracking & Kick works
	sessions := mgr.ListSessions()
	if len(sessions) == 0 {
		t.Fatal("expected at least 1 active SSH session")
	}
	if err := mgr.KickSession(sessions[0].ID); err != nil {
		t.Fatalf("KickSession: %v", err)
	}
}

func TestSSHExecDoesNotDeadlockWhenClientKeepsStdinOpen(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := config.NewStore(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	limiter := auth.NewRateLimiter(5, 5*time.Minute, 10*time.Minute)
	mgr := NewManager(store, limiter)

	port := getFreePort(t)
	if err := mgr.UpdateConfig(UpdateConfigInput{
		ListenAddr:   "127.0.0.1",
		Port:         port,
		Username:     "ops",
		Password:     "OpsPass123",
		DefaultShell: "powershell",
		WorkDir:      filepath.Join(tmpDir, "ops-work"),
		EnableSFTP:   false,
	}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.Start(); err != nil {
		t.Fatal(err)
	}
	defer mgr.Shutdown()

	client, err := ssh.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port), &ssh.ClientConfig{
		User:            "ops",
		Auth:            []ssh.AuthMethod{ssh.Password("OpsPass123")},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         5 * time.Second,
	})
	if err != nil {
		t.Fatalf("ssh.Dial: %v", err)
	}
	defer client.Close()

	// Simulate an SSH client (e.g. Node ssh2 / server management tools) that keeps stdin open
	// without sending SSH_MSG_CHANNEL_EOF while waiting for exec to complete.
	sess, err := client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	sess.Stdin = pr

	done := make(chan struct{})
	var out []byte
	var runErr error
	go func() {
		defer close(done)
		out, runErr = sess.CombinedOutput("Write-Output \"=== CPU ===\"\nWrite-Output 'ok-multiline'")
	}()

	select {
	case <-done:
		sess.Close()
		if runErr != nil {
			t.Fatalf("exec with open stdin failed: %v (out=%s)", runErr, string(out))
		}
		if !strings.Contains(string(out), "ok-multiline") {
			t.Fatalf("unexpected output: %q", string(out))
		}
	case <-time.After(20 * time.Second):
		sess.Close()
		t.Fatal("SSH exec deadlocked waiting for client stdin EOF!")
	}
}
