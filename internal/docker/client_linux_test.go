package docker

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/jobs"
)

// Route the real transport to an isolated Engine stub, never the host daemon.
func testEngine(t *testing.T, ctx context.Context, handler http.HandlerFunc) *Manager {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_ping" {
			w.Header().Set("API-Version", "1.46")
			fmt.Fprint(w, "OK")
			return
		}
		handler(w, r)
	}))
	t.Cleanup(ts.Close)
	m := NewManager(ctx)
	transport := m.short.Transport.(*http.Transport)
	if transport.Proxy != nil || m.stream.Timeout != 0 || m.short.Timeout != 15*time.Second {
		t.Fatal("transport settings")
	}
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", ts.Listener.Addr().String())
	}
	return m
}

func TestEngineListsAndStats(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started, ended := make(chan struct{}), make(chan struct{})
	m := testEngine(t, ctx, func(w http.ResponseWriter, r *http.Request) {
		switch r.RequestURI {
		case "/v1.46/containers/json?all=1":
			fmt.Fprint(w, `[{"Id":"a","Names":["/alpine"],"State":"exited","ImageID":"sha256:abc"},{"Id":"b","Names":["/web"],"State":"running"}]`)
		case "/v1.46/containers/b/stats?stream=false&one-shot=true":
			close(started)
			<-r.Context().Done()
			close(ended)
		case "/v1.46/images/json":
			fmt.Fprint(w, `[{"Id":"sha256:abc","RepoTags":["app:latest"]},{"Id":"sha256:def"}]`)
		default:
			t.Errorf("unexpected %s", r.RequestURI)
			http.NotFound(w, r)
		}
	})
	items, err := m.ListContainers(ctx, true)
	if err != nil || len(items) != 2 || items[0].Name != "web" || items[0].ContainerStats != nil {
		t.Fatal(items, err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("sampler did not start")
	}
	select {
	case <-ended:
		t.Fatal("list waited for stats")
	default:
	}
	images, err := m.ListImages(ctx)
	if err != nil || len(images) != 2 || !images[0].InUse || images[1].InUse {
		t.Fatal(images, err)
	}
	cancel()
	select {
	case <-ended:
	case <-time.After(time.Second):
		t.Fatal("sampler ignored shutdown")
	}
}

func TestEngineOperations(t *testing.T) {
	ctx := t.Context()
	m := testEngine(t, ctx, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.RequestURI {
		case "POST /v1.46/containers/web/stop?t=10":
			w.WriteHeader(204)
		case "GET /v1.46/containers/web/logs?stdout=1&stderr=1&tail=2000&timestamps=true":
			fmt.Fprint(w, "\x01\x00\x00\x00\x00\x00\x00\x03out")
		case "DELETE /v1.46/images/sha256:abc?force=false":
			w.WriteHeader(409)
			fmt.Fprint(w, `{"message":"in use"}`)
		case "POST /v1.46/images/prune":
			fmt.Fprint(w, `{"ImagesDeleted":[{"Untagged":"a"},{"Deleted":"b"}],"SpaceReclaimed":123}`)
		case "POST /v1.46/images/create?fromImage=host%3A5000%2Fapp%3Alatest":
			fmt.Fprintln(w, `{"status":"Downloading","id":"ab"}`)
			fmt.Fprintln(w, `{"errorDetail":{"message":"denied"}}`)
		default:
			t.Errorf("unexpected %s", r.RequestURI)
			http.NotFound(w, r)
		}
	})
	if err := m.ContainerAction(ctx, "web", "stop"); err != nil {
		t.Fatal(err)
	}
	if out, err := m.ContainerLogs(ctx, "web", 3000, true); err != nil || out != "out" {
		t.Fatal(out, err)
	}
	if err := m.RemoveImage(ctx, "sha256:abc", false); err == nil || err.Error() != "in use" {
		t.Fatal(err)
	}
	if p, err := m.PruneImages(ctx); err != nil || p.Deleted != 1 || p.SpaceReclaimed != 123 {
		t.Fatal(p, err)
	}
	tasks := jobs.NewManager(ctx)
	job, err := tasks.Start("docker_pull", "", "", func(ctx context.Context, r *jobs.Recorder) error { return m.PullImage(ctx, "host:5000/app", r) })
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		j, lines, _, _ := tasks.Get(job.ID, 0)
		if j.State != "running" {
			if j.State != "failed" || j.Error != "denied" || j.Stage != "Downloading" || len(lines) != 2 {
				t.Fatal(j, lines)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("pull timed out")
}
