package api

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/security"
)

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	initialized := s.authMgr.IsInitialized()
	authenticated := false
	username := ""
	if initialized {
		if claims, err := s.authMgr.VerifyRequest(r); err == nil {
			authenticated = true
			username = claims.Username
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"initialized":   initialized,
		"authenticated": authenticated,
		"username":      username,
		"version":       s.version,
	})
}

func isHTTPSRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if s.store.GetConfig().Fleet.IsManagedOnly() {
		writeError(w, http.StatusForbidden, "纯受管节点不允许本地初始化")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if s.authMgr.IsInitialized() {
		writeError(w, http.StatusForbidden, auth.ErrAlreadyInitialized.Error())
		return
	}
	if err := s.authMgr.Setup(req.Username, req.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	token, expires, err := s.authMgr.Login(req.Username, req.Password, clientIP(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	auth.SetAuthCookie(w, token, expires, isHTTPSRequest(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"username": req.Username,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if s.store.GetConfig().Fleet.IsManagedOnly() {
		writeError(w, http.StatusForbidden, "纯受管节点不允许本地登录")
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	ip := clientIP(r)
	token, expires, err := s.authMgr.Login(req.Username, req.Password, ip)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			if addr, normalized, ok := security.NormalizeIP(ip); ok && !security.IsLoopbackOrUnspecified(addr) {
				log.Printf("[auth] panel login failure remote_ip=%s", normalized)
			}
		}
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	auth.SetAuthCookie(w, token, expires, isHTTPSRequest(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"username": req.Username,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authMgr.VerifyRequest(r); err == nil {
		s.terminalMu.Lock()
		for _, cancel := range s.terminals {
			cancel()
		}
		s.terminalMu.Unlock()
	}
	auth.ClearAuthCookie(w, isHTTPSRequest(r))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if err := s.authMgr.ChangePassword(req.OldPassword, req.NewPassword); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
