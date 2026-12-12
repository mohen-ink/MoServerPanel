//go:build linux

package nginx

import (
	"os/exec"
	"testing"

	"win-server-panel/internal/config"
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
}
