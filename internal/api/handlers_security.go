package api

import (
	"net/http"
	"strconv"
	"strings"

	"win-server-panel/internal/config"
	"win-server-panel/internal/security"
)

func (s *Server) handleSecurityOverview(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.secMgr.Overview(clientIP(r)))
}

func (s *Server) handleSecurityUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	var req config.SecurityConfig
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	updated, err := s.secMgr.UpdatePolicy(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"policy": updated,
	})
}

func (s *Server) handleSecurityEnableAudit(w http.ResponseWriter, r *http.Request) {
	if err := security.EnableLogonFailureAudit(r.Context()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"auditStatus": security.CheckLogonAuditPolicy(),
		"message":     "已成功开启 Windows 登录失败审核策略（Event ID 4625）",
	})
}

func (s *Server) handleSecuritySyncFirewall(w http.ResponseWriter, r *http.Request) {
	if err := s.secMgr.SyncFirewallNow(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"message": "已将全部生效封禁规则同步至 Windows 防火墙",
	})
}

func (s *Server) handleListBans(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	items := s.secMgr.ListBans(ns)
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (s *Server) handleCreateBan(w http.ResponseWriter, r *http.Request) {
	var req security.ManualBanInput
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	ban, err := s.secMgr.ManualBan(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, ban)
}

func (s *Server) handleMakeBanPermanent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ban, err := s.secMgr.MakePermanent(id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ban)
}

func (s *Server) handleDeleteBanByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.secMgr.UnbanByID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleUnban(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace string `json:"namespace"`
		IP        string `json:"ip"`
		All       bool   `json:"all"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if req.All {
		n, err := s.secMgr.UnbanAll()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": n})
		return
	}
	if err := s.secMgr.UnbanTarget(req.Namespace, req.IP); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListWhitelist(w http.ResponseWriter, r *http.Request) {
	_, normClient, ok := security.NormalizeIP(clientIP(r))
	if !ok {
		normClient = clientIP(r)
	}
	cfg := s.store.GetConfig().Security
	writeJSON(w, http.StatusOK, map[string]any{
		"items":            s.secMgr.ListWhitelist(),
		"ignorePrivateIps": cfg.IgnorePrivateIPs,
		"clientIp":         normClient,
	})
}

func (s *Server) handleAddWhitelist(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Target string `json:"target"`
		Remark string `json:"remark"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	entry, unbanned, err := s.secMgr.AddWhitelist(req.Target, req.Remark)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"entry":    entry,
		"unbanned": unbanned,
	})
}

func (s *Server) handleDeleteWhitelist(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.secMgr.DeleteWhitelist(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListSecurityEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 200
	if raw := q.Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}
	items := s.secMgr.ListEvents(q.Get("namespace"), q.Get("action"), q.Get("search"), limit)
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": len(items),
	})
}

func (s *Server) handleClearSecurityEvents(w http.ResponseWriter, r *http.Request) {
	if err := s.secMgr.ClearEvents(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
