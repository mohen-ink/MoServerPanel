package api

import "net/http"

func (s *Server) writeBans(w http.ResponseWriter, ns string) {
	items := s.secMgr.ListBans(ns)
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (s *Server) handleDeleteBanByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.secMgr.UnbanByID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
