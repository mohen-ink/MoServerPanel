package api

import (
	"net/http"
	"strconv"

	"github.com/mohen-ink/MoServerPanel/internal/rdp"
)

func (s *Server) handleRDPStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.rdpMgr.Status())
}

func (s *Server) handleRDPChangePort(w http.ResponseWriter, r *http.Request) {
	var req rdp.ChangePortInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	res, err := s.rdpMgr.ChangePort(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleRDPRestart(w http.ResponseWriter, r *http.Request) {
	if err := s.rdpMgr.RestartTermService(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"status":  s.rdpMgr.Status(),
		"message": "远程桌面服务（TermService）已重启完成",
	})
}

func (s *Server) handleRDPDisconnectSession(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的会话 ID")
		return
	}
	if err := s.rdpMgr.DisconnectSession(uint32(id)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRDPLogoffSession(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.PathValue("id"), 10, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的会话 ID")
		return
	}
	if err := s.rdpMgr.LogoffSession(uint32(id)); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRDPHistory(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	items := s.rdpMgr.LoginHistory(limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (s *Server) handleRDPAccounts(w http.ResponseWriter, r *http.Request) {
	ov, err := s.rdpMgr.AccountsOverview()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ov)
}

func (s *Server) handleRDPUpdateLockoutPolicy(w http.ResponseWriter, r *http.Request) {
	var req rdp.LockoutPolicy
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	updated, err := s.rdpMgr.UpdateLockoutPolicy(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	msg := "Windows 账户锁定策略已更新并立即生效"
	if !updated.Enabled {
		msg = "已关闭 Windows 账户锁定策略（不再因密码错误锁定本地账户）"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"policy":  updated,
		"message": msg,
	})
}

func (s *Server) handleRDPUnlockAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if err := s.rdpMgr.UnlockLocalUser(req.Username); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已成功解锁本地账户 " + req.Username,
	})
}
