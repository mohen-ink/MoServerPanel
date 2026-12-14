package api

import (
	"context"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/fleet"
	"github.com/mohen-ink/MoServerPanel/internal/jobs"
)

func TestFleetDockerAndJobs(t *testing.T) {
	for _, path := range []string{"/api/docker", "/api/jobs", "/api/docker/images/pull", "/api/jobs/x/cancel"} {
		if !fleetAllowed(path) {
			t.Errorf("blocked %s", path)
		}
	}
	for _, path := range []string{"/api/dockerx", "/api/jobsevil", "/api/docker/../auth", "/api/jobs//x"} {
		if fleetAllowed(path) {
			t.Errorf("allowed %s", path)
		}
	}
	if platformFeatures().Docker != (runtime.GOOS == "linux") {
		t.Fatal("docker capability")
	}
	s := fleetServer(t, "test")
	defer s.Shutdown()
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/jobs", nil))
	if rec.Code != 403 {
		t.Fatal("unprotected jobs", rec.Code)
	}
	tunnel := s.FleetHandler(fleet.Identity{HubID: "hub", NodeID: "node"})
	request := func(method, path string, code int, want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		tunnel.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
		if rec.Code != code || !strings.Contains(rec.Body.String(), want) {
			t.Fatal(path, rec.Code, rec.Body)
		}
	}
	ready, done := make(chan struct{}), make(chan struct{})
	job, err := s.jobs.Start("test", "", "", func(ctx context.Context, r *jobs.Recorder) error {
		r.Log("first")
		r.Log("second")
		close(ready)
		<-ctx.Done()
		close(done)
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	<-ready
	request("GET", "/api/jobs?active=true", 200, job.ID)
	request("GET", "/api/jobs/"+job.ID+"?after=1", 200, `"logs":[{"seq":2`)
	request("GET", "/api/jobs/missing", 404, "error")
	request("POST", "/api/jobs/"+job.ID+"/cancel", 200, `"ok":true`)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("cancel did not reach job")
	}
	shutdown := make(chan struct{})
	_, err = s.jobs.Start("test", "image:nginx:latest", "", func(ctx context.Context, r *jobs.Recorder) error {
		<-ctx.Done()
		close(shutdown)
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" {
		for ref, want := range map[string]int{"nginx": 409, "../invalid": 400} {
			body := strings.NewReader("{\"ref\":\"" + ref + "\"}")
			rec := httptest.NewRecorder()
			tunnel.ServeHTTP(rec, httptest.NewRequest("POST", "/api/docker/images/pull", body))
			if rec.Code != want {
				t.Errorf("pull %q: got %d, want %d", ref, rec.Code, want)
			}
		}
	} else {
		request("GET", "/api/docker/status", 404, "error")
	}
	s.Shutdown()
	select {
	case <-shutdown:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not reach job")
	}
}
