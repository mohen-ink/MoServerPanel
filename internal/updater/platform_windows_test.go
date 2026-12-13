//go:build windows

package updater

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSpawnDetachedPowerShell(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "detached-ok.txt")
	quoted := "'" + strings.ReplaceAll(marker, "'", "''") + "'"
	script := fmt.Sprintf("Set-Content -Path %s -Value 'ok' -NoNewline", quoted)

	if err := spawnDetachedPowerShell(script); err != nil {
		t.Fatalf("spawnDetachedPowerShell failed: %v", err)
	}

	deadline := time.Now().Add(25 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(marker); err == nil && strings.TrimSpace(string(raw)) == "ok" {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("detached PowerShell script did not create marker file %s within timeout", marker)
}
