//go:build linux

package updater

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/service"
)

func TestForegroundUpdateNeedsManualRestart(t *testing.T) {
	t.Setenv("INVOCATION_ID", "")
	m := NewManager("1.0.0", nil)
	if err := m.triggerRestart("1.1.0"); err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.State != StateDone || st.RestartMode != "manual" || st.Message == "" {
		t.Fatalf("unexpected restart status: %+v", st)
	}
}

func TestFailedServiceRestartRestoresOriginalBinary(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "panel")
	t.Setenv("PATH", dir)
	t.Setenv("PANEL", exe)
	// Fail the first restart, then record the retry after the backup is restored.
	for path, contents := range map[string]string{
		exe:          "original",
		exe + ".new": "replacement",
		filepath.Join(dir, "systemctl"): `#!/bin/sh
[ "$*" = "restart mo-server-panel.service" ] || exit 2
[ ! -e "$PANEL.old" ] || exit 1
echo retried > "$PANEL.retry"
`,
	} {
		if err := os.WriteFile(path, []byte(contents), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := replaceBinary(exe, exe+".new"); err != nil {
		t.Fatal(err)
	}
	if err := service.RestartAfterUpgrade(exe); err == nil {
		t.Fatal("expected original restart error")
	}
	if data, err := os.ReadFile(exe); err != nil || string(data) != "original" {
		t.Fatalf("rollback failed: %q, %v", data, err)
	}
	if _, err := os.Stat(exe + ".retry"); err != nil {
		t.Fatal("service was not restarted after rollback", err)
	}
}
