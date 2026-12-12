package api

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"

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
		"initialized":      initialized,
		"requireSetupCode": requireSetupCode,
		"authenticated":    authenticated,
		"username":         username,
		"version":          s.version,
	})
}

func (s *Server) handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code     string `json:"code"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if !s.validSetup(r, req.Code) {
		writeError(w, 403, "请从本机连接并提供有效初始化码，或检查是否已初始化")
		return
	}
	if err := s.authMgr.Setup(req.Username, req.Password); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if requireSetupCode {
		_ = os.Remove(filepath.Join(s.store.StoreDir(), "setup-code"))
	}
	token, expires, err := s.authMgr.Login(req.Username, req.Password, clientIP(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	auth.SetAuthCookie(w, token, expires)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"username": req.Username,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	ip := clientIP(r)
	local := s.localLimiter != nil && net.ParseIP(ip).IsLoopback()
	if local {
		ip = "127.0.0.1"
		if blocked, _ := s.localLimiter.IsBanned("panel", ip); blocked {
			writeError(w, 429, "本机登录尝试过多，请稍后再试")
			return
		}
	}
	token, expires, err := s.authMgr.Login(req.Username, req.Password, ip)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			if local {
				s.localLimiter.RecordFailure("panel", ip)
			}
			if addr, ip, ok := security.NormalizeIP(clientIP(r)); ok && !security.IsLoopbackOrUnspecified(addr) {
				log.Printf("[auth] panel login failure remote_ip=%s", ip)
			}
		}
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	if local {
		s.localLimiter.RecordSuccess("panel", ip)
	}
	auth.SetAuthCookie(w, token, expires)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"username": req.Username,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	auth.ClearAuthCookie(w)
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
