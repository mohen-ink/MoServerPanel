package docker

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestCreateContainerLifecycle(t *testing.T) {
	var rollback atomic.Int32
	m := testEngine(t, t.Context(), func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.RequestURI {
		case "GET /v1.46/networks":
			fmt.Fprint(w, `[{"Id":"42","Name":"bridge","Driver":"bridge","Scope":"local"}]`)
		case "POST /v1.46/containers/create?name=web":
			var body struct{ Image string }
			if r.Header.Get("Content-Type") != "application/json" || json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("missing JSON")
				return
			}
			fmt.Fprintf(w, `{"Id":%q}`, body.Image)
		case "POST /v1.46/containers/create":
			w.WriteHeader(404)
		case "POST /v1.46/containers/ok/start":
			w.WriteHeader(204)
		case "POST /v1.46/containers/broken/start":
			w.WriteHeader(500)
			fmt.Fprint(w, `{"message":"bind failed"}`)
		case "DELETE /v1.46/containers/broken?force=false":
			rollback.Add(1)
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected %s", r.RequestURI)
			w.WriteHeader(500)
		}
	})
	items, err := m.ListNetworks(t.Context())
	if err != nil || len(items) != 1 || items[0].ID != "42" || items[0].Scope != "local" {
		t.Fatal(items, err)
	}
	id, err := m.CreateContainer(t.Context(), CreateContainerRequest{Name: "web", Image: "ok"})
	if err != nil || id != "ok" {
		t.Fatal(id, err)
	}
	_, err = m.CreateContainer(t.Context(), CreateContainerRequest{Name: "web", Image: "broken"})
	if err == nil || !strings.Contains(err.Error(), "bind failed") || rollback.Load() != 1 {
		t.Fatal(err)
	}
	_, err = m.CreateContainer(t.Context(), CreateContainerRequest{Image: "missing"})
	if err == nil || !strings.Contains(err.Error(), "镜像管理") {
		t.Fatal(err)
	}
}

func TestExecUsesInspectedID(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "docker")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	full := strings.Repeat("a", 64)
	m := testEngine(t, t.Context(), func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.46/containers/web/json":
			fmt.Fprintf(w, `{"Id":%q,"State":{"Running":true}}`, full)
		case "/v1.46/containers/off/json":
			fmt.Fprintf(w, `{"Id":%q,"State":{"Running":false}}`, full)
		case "/v1.46/containers/bad/json":
			fmt.Fprint(w, `{"Id":"short","State":{"Running":true}}`)
		default:
			w.WriteHeader(404)
		}
	})
	for _, shell := range []string{"", "/bin/sh", "/bin/bash"} {
		cmd, err := m.ExecCommand(t.Context(), "web", shell)
		if shell == "" {
			shell = "/bin/sh"
		}
		if err != nil || !slices.Equal(cmd.Args, []string{bin, "exec", "-it", full, shell}) {
			t.Fatal(cmd, err)
		}
	}
	for _, id := range []string{"off", "bad", "missing", "../web"} {
		if _, err := m.ExecCommand(t.Context(), id, ""); err == nil {
			t.Errorf("accepted %s", id)
		}
	}
	if _, err := m.ExecCommand(t.Context(), "web", "bash"); err == nil {
		t.Fatal("accepted shell")
	}
}
