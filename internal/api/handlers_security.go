package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"win-server-panel/internal/config"
	"win-server-panel/internal/firewall"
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

func (s *Server) handleSecurityEnableFirewall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Profiles                []string `json:"profiles"`
		AutoAllowEssentialPorts *bool    `json:"autoAllowEssentialPorts"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}

	autoAllow := true
	if req.AutoAllowEssentialPorts != nil {
		autoAllow = *req.AutoAllowEssentialPorts
	}

	createdRules := make([]string, 0)
	if autoAllow && s.fwMgr != nil {
		ensurePortAllowed := func(name, proto string, port int, remark string) error {
			if port < 1 || port > 65535 {
				return nil
			}
			portStr := strconv.Itoa(port)
			for _, existing := range s.fwMgr.ListManagedRules() {
				if !existing.Enabled || !strings.EqualFold(existing.Action, "Allow") {
					continue
				}
				if !strings.EqualFold(existing.RemoteAddress, "Any") {
					continue
				}
				if strings.TrimSpace(existing.Port) != portStr {
					continue
				}
				if strings.EqualFold(existing.Protocol, "Any") || strings.EqualFold(existing.Protocol, proto) {
					return nil
				}
			}
			if _, err := s.fwMgr.CreateRule(r.Context(), firewall.RuleInput{
				Name:          name,
				Protocol:      proto,
				Port:          portStr,
				Action:        "Allow",
				RemoteAddress: "Any",
				Enabled:       true,
				Remark:        remark,
			}); err != nil {
				return err
			}
			createdRules = append(createdRules, fmt.Sprintf("%s (%s %d)", name, proto, port))
			return nil
		}

		panelPort := s.secMgr.PanelPort()
		if err := ensurePortAllowed(
			fmt.Sprintf("MoServerPanel-%d", panelPort),
			"TCP",
			panelPort,
			"开启防火墙前自动放行 MoServerPanel 管理面板端口",
		); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("自动放行面板端口 %d 失败，已中止开启防火墙以防锁死: %v", panelPort, err))
			return
		}

		rdpPort := s.secMgr.RDPPort()
		if err := ensurePortAllowed(
			fmt.Sprintf("RDP-%d", rdpPort),
			"Any",
			rdpPort,
			"开启防火墙前自动放行 Windows 远程桌面 (RDP) 端口",
		); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("自动放行 RDP 端口 %d 失败，已中止开启防火墙以防锁死: %v", rdpPort, err))
			return
		}

		if s.sshMgr != nil {
			sshSt := s.sshMgr.Status()
			if sshSt.Running && sshSt.Port > 0 {
				if err := ensurePortAllowed(
					fmt.Sprintf("MoServerPanel-SSH-%d", sshSt.Port),
					"TCP",
					sshSt.Port,
					"开启防火墙前自动放行面板内置 SSH/SFTP 端口",
				); err != nil {
					writeError(w, http.StatusBadRequest, fmt.Sprintf("自动放行 SSH 端口 %d 失败，已中止开启防火墙: %v", sshSt.Port, err))
					return
				}
			}
		}
	}

	enabledProfiles, fwStatus, err := s.secMgr.EnableFirewallProfiles(req.Profiles)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	msg := fmt.Sprintf("已成功开启 Windows 防火墙（配置集: %s）并同步入侵防护规则", strings.Join(enabledProfiles, ", "))
	if len(createdRules) > 0 {
		msg += fmt.Sprintf("；已自动放行 %s", strings.Join(createdRules, "、"))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":              true,
		"enabledProfiles": enabledProfiles,
		"createdRules":    createdRules,
		"firewallStatus":  fwStatus,
		"message":         msg,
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
