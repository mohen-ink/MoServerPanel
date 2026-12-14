package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/jobs"
)

func TestLocalProjectBoundary(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "web")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(config, []byte("services: {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(base, "alias")); err != nil {
		t.Fatal(err)
	}
	items, err := localProjects(base)
	if err != nil || len(items) != 1 || !items[0].Managed || items[0].Status != "down" {
		t.Fatal(items, err)
	}
	p := items[0]
	outside := filepath.Join(base, "other.yaml")
	if err = os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"override.yaml", ".env"} {
		if err = os.Symlink(outside, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, files := range [][]string{{config, outside}, {config, filepath.Join(dir, "override.yaml")}, {config}} {
		p.ConfigFiles = files
		if _, err := openProject(p); !errors.Is(err, ErrComposeAccess) {
			t.Fatalf("accepted %v: %v", files, err)
		}
	}
}

func TestExternalCompose(t *testing.T) {
	dir := t.TempDir()
	write := func(name, data string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("compose.yml", "old", 0644)
	write(".env", "OLD=1", 0600)
	// Simulate ls, config, and an action without touching the daemon.
	write("docker", `#!/bin/sh
if [ "$2" = ls ]; then
  printf '[{"Name":"test-project","Status":"running(1)","ConfigFiles":"%s/compose.yml"}]' "$PROJECT"
  exit 0
fi
[ "$3" = test-project ] && [ "$4" = -f ] || exit 2
if [ "$6" = --env-file ]; then
  [ "$8" = config ] && [ "$9" = --quiet ] && [ "$5" != "$PROJECT/compose.yml" ] || exit 3
  read line < "$5"
  read env < "$7"
  [ "$line" = valid ] && [ "$env" = NEW=1 ] && exit 0
  echo 'password=private' >&2
  exit 1
fi
echo "$6 $7"
echo 'password=private' >&2
`, 0700)
	t.Setenv("PROJECT", dir)
	t.Setenv("PATH", dir)
	m := NewManager(t.Context())
	const name = "test-project"
	if err := m.DeleteManagedCompose(t.Context(), name); !errors.Is(err, ErrComposeAccess) {
		t.Fatal(err)
	}
	if err := m.SaveCompose(t.Context(), name, "valid", "NEW=1", false); !errors.Is(err, ErrComposeAccess) {
		t.Fatal(err)
	}
	if err := m.SaveCompose(t.Context(), name, "bad", "NEW=1", true); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	files, err := m.ReadCompose(t.Context(), name)
	if err != nil || files.ComposeYaml != "old" || files.EnvText != "OLD=1" {
		t.Fatal(files, err)
	}
	if _, err = os.Stat(filepath.Join(dir, "compose.yml.bak")); !os.IsNotExist(err) {
		t.Fatal("premature backup")
	}
	if err = m.SaveCompose(t.Context(), name, "valid", "NEW=1", true); err != nil {
		t.Fatal(err)
	}
	if p, err := m.findProject(t.Context(), name); err != nil || !p.Adopted || p.Managed {
		t.Fatal(p, err)
	}
	if err := m.SaveCompose(t.Context(), name, "valid", "NEW=1", false); !errors.Is(err, ErrComposeAccess) {
		t.Fatal("adoption bypassed consent", err)
	}
	for file, want := range map[string]string{"compose.yml.bak": "old", ".env.bak": "OLD=1", ".env": "NEW=1", "compose.yml": "valid"} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || string(data) != want {
			t.Fatal(file, string(data), err)
		}
	}
	if fi, err := os.Stat(filepath.Join(dir, ".env")); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatal(fi, err)
	}
	tasks := jobs.NewManager(t.Context())
	job, err := tasks.Start("docker_compose", "compose:"+name, "", func(ctx context.Context, rec *jobs.Recorder) error {
		return m.RunComposeAction(ctx, name, "pull_up", rec)
	})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		j, lines, _, _ := tasks.Get(job.ID, 0)
		if j.State == "running" {
			continue
		}
		if j.State != "succeeded" || len(lines) != 4 || strings.TrimSpace(lines[0].Text) != "pull" || lines[2].Text != "up -d" {
			t.Fatal(j, lines)
		}
		for _, line := range lines {
			if strings.Contains(line.Text, "private") {
				t.Fatal("leaked secret")
			}
		}
		return
	}
	t.Fatal("job did not finish")
}
