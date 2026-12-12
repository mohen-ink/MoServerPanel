//go:build linux

package nginx

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func TestSystemNginxLifecycle(t *testing.T) {
	if _, err := exec.LookPath("nginx"); err != nil {
		t.Skip("system nginx is not installed")
	}
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	manager := NewManager(store)
	if err := manager.EnsureReady(); err != nil {
		t.Fatal(err)
	}
	if output, err := manager.TestConfig(); err != nil {
		t.Fatalf("nginx -t failed: %v (%s)", err, output)
	}
	if err := manager.Start(); err != nil {
		t.Fatal(err)
	}
	defer manager.Stop()
	if status := manager.Status(); !status.Running {
		t.Fatalf("expected system nginx to be running: %+v", status)
	}
	input := SiteInput{Name: "rollback", Enabled: true, ListenPort: 18329, Upstream: "http://127.0.0.1:18330"}
	site, err := manager.CreateSite(input)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(manager.ConfDir(), site.ID+".conf")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	input.CustomConfig = "invalid_msp_directive on;"
	if _, err := manager.UpdateSite(site.ID, input); err == nil {
		t.Fatal("invalid config accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("config rollback failed", err)
	}
	if err := manager.Reload(); err != nil {
		t.Fatal(err)
	}
}
