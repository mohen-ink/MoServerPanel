//go:build linux

package nginx

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func TestStaticRootPermissions(t *testing.T) {
	private := filepath.Join(t.TempDir(), "private")
	if err := os.Mkdir(private, 0700); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(private, "www")
	if err := checkStaticRootReadable(root); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing directory: %v", err)
	}
	file := filepath.Join(private, "file")
	if err := os.WriteFile(file, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkStaticRootReadable(file); err == nil {
		t.Fatal("regular file accepted as website root")
	}
	if err := validateSiteDirectives("test", "static", `/var/www\bad`, nil); err == nil {
		t.Fatal("backslash accepted in Linux path")
	}
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() != 0 {
		if err := checkStaticRootReadable(root); err != nil {
			t.Fatalf("non-root worker should access its own directory: %v", err)
		}
		return
	}
	if _, err := user.Lookup("www-data"); err != nil {
		if _, err := user.Lookup("nobody"); err != nil {
			t.Skip("no common Nginx worker account")
		}
	}
	if err := checkStaticRootReadable(root); err == nil || !strings.Contains(err.Error(), private) {
		t.Fatalf("expected diagnostic for private parent: %v", err)
	}
	if info, err := os.Stat(private); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("permission check changed private directory", err)
	}
	if err := checkStaticRootReadable("/"); err != nil {
		t.Fatal(err)
	}
}

func TestLinuxACMEWebroot(t *testing.T) {
	store, err := config.NewStore(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	root := store.ACMEWebrootDir()
	if os.Geteuid() == 0 && root != "/run/mo-server-panel-acme" {
		t.Fatalf("unexpected root worker challenge path %s", root)
	}
	if os.Geteuid() != 0 && root != filepath.Join(store.DataDir(), "acme-webroot") {
		t.Fatalf("unprivileged panel must use its own writable path: %s", root)
	}
	for _, path := range []string{store.DataDir(), store.StoreDir(), store.ACMEAccountsDir()} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatalf("private directory exposed: %s, %v", path, err)
		}
	}
	out, err := RenderACMETempConfig([]string{"example.com"}, root)
	if err != nil || !strings.Contains(out, `root "`+root+`";`) {
		t.Fatalf("unexpected temporary challenge server: %s, %v", out, err)
	}
}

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
