package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/mohen-ink/MoServerPanel/internal/jobs"
)

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	active, _ := strconv.ParseBool(r.URL.Query().Get("active"))
	writeJSON(w, 200, map[string]any{"items": s.jobs.List(active)})
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.Atoi(r.URL.Query().Get("after"))
	job, logs, next, ok := s.jobs.Get(r.PathValue("id"), after)
	if !ok {
		writeError(w, 404, jobs.ErrNotFound.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"job": job, "logs": logs, "nextSeq": next})
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	if err := s.jobs.Cancel(r.PathValue("id")); err != nil {
		code := http.StatusConflict
		if errors.Is(err, jobs.ErrNotFound) {
			code = http.StatusNotFound
		}
		writeError(w, code, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
