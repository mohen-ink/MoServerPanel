package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/acme"
	"github.com/mohen-ink/MoServerPanel/internal/jobs"
)

func (s *Server) handleListCerts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"items": s.acmeMgr.ListCertsSanitized(),
	})
}

func (s *Server) handleUploadManualCert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name    string `json:"name"`
		CertPEM string `json:"certPem"`
		KeyPEM  string `json:"keyPem"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	cert, err := s.acmeMgr.UploadManual(req.Name, req.CertPEM, req.KeyPEM)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, cert)
}

func certJobProgress(rec *jobs.Recorder) acme.ProgressFunc {
	return func(stage string, pct float64, line string) {
		if stage != "" {
			rec.SetStage(stage)
		}
		if pct >= 0 {
			rec.SetProgress(pct)
		}
		if line != "" {
			rec.Log(line)
		}
	}
}

func (s *Server) handleIssueACMECertAsync(w http.ResponseWriter, r *http.Request) {
	var req acme.IssueRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	domains, err := s.acmeMgr.ValidateIssueRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	label := strings.TrimSpace(req.Name)
	if label == "" {
		label = domains[0]
	}
	resource := "cert:issue:" + domains[0]
	job, err := s.jobs.Start("cert.issue", resource, "准备申请证书", func(_ context.Context, rec *jobs.Recorder) error {
		rec.SetMessage(label)
		_, err := s.acmeMgr.IssueACMEWithProgress(req, certJobProgress(rec))
		return err
	})
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, jobs.ErrConflict) {
			code = http.StatusConflict
		}
		writeError(w, code, err.Error())
		return
	}
	job.Message = label
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) handleRenewCertAsync(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.acmeMgr.PrepareRenew(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resource := "cert:renew:" + id
	job, err := s.jobs.Start("cert.renew", resource, "准备续期证书", func(_ context.Context, rec *jobs.Recorder) error {
		rec.SetMessage(existing.Name)
		_, err := s.acmeMgr.RenewCertWithProgress(id, certJobProgress(rec))
		return err
	})
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, jobs.ErrConflict) {
			code = http.StatusConflict
		}
		writeError(w, code, err.Error())
		return
	}
	job.Message = existing.Name
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

func (s *Server) handleIssueACMECert(w http.ResponseWriter, r *http.Request) {
	var req acme.IssueRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	cert, err := s.acmeMgr.IssueACME(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, cert)
}

func (s *Server) handleUpdateCert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req acme.UpdateCertInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	cert, err := s.acmeMgr.UpdateCert(id, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cert)
}

func (s *Server) handleRenewCert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cert, err := s.acmeMgr.RenewCert(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cert)
}

func (s *Server) handleDeleteCert(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.acmeMgr.DeleteCert(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListDNSAccounts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"items": s.acmeMgr.ListDNSAccounts(),
	})
}

func (s *Server) handleCreateDNSAccount(w http.ResponseWriter, r *http.Request) {
	var req acme.DNSAccountInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	acc, err := s.acmeMgr.CreateDNSAccount(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, acc)
}

func (s *Server) handleUpdateDNSAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req acme.DNSAccountInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	acc, err := s.acmeMgr.UpdateDNSAccount(id, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, acc)
}

func (s *Server) handleDeleteDNSAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.acmeMgr.DeleteDNSAccount(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
