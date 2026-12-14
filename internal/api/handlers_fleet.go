package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/fleet"
)

func (s *Server) Hub() *fleet.Hub { return s.hub }

func (s *Server) registerFleetRoutes() {
	s.mux.Handle("GET /api/fleet/config", s.requireAuth(http.HandlerFunc(s.fleetConfig)))
	s.mux.Handle("PUT /api/fleet/config", s.requireAuth(http.HandlerFunc(s.fleetConfig)))
	hubOnly := func(pattern string, handler http.Handler) {
		s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if s.store.GetConfig().Fleet.Mode != "hub" {
				http.NotFound(w, r)
				return
			}
			handler.ServeHTTP(w, r)
		})
	}
	admin := func(pattern string, fn http.HandlerFunc) { hubOnly(pattern, s.requireAuth(fn)) }
	hubOnly("GET /fleet/install.sh", installScript(installLinux))
	hubOnly("GET /fleet/install.ps1", installScript(installWindows))
	hubOnly("POST /api/fleet/enroll", http.HandlerFunc(s.fleetEnroll))
	hubOnly("GET /api/fleet/connect", http.HandlerFunc(s.hub.Connect))
	admin("GET /api/fleet/overview", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, s.hub.Overview(s.sys.Collect(), s.version))
	})
	admin("GET /api/fleet/nodes", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"nodes": s.hub.Nodes()})
	})
	admin("POST /api/fleet/enrollments", s.createEnrollment)
	admin("PATCH /api/fleet/nodes/{id}", s.changeFleetNode)
	admin("POST /api/fleet/nodes/{id}/revoke", s.changeFleetNode)
	admin("DELETE /api/fleet/nodes/{id}", s.changeFleetNode)
	admin("/api/nodes/{id}/proxy/{rest...}", s.fleetProxy)
}

func isFleetTerminalWS(path string) bool {
	if path == "/api/terminal/ws" {
		return true
	}
	rest, ok := strings.CutPrefix(path, "/api/docker/containers/")
	id, suffix, _ := strings.Cut(rest, "/")
	return ok && id != "" && suffix == "exec/ws"
}

func (s *Server) fleetProxy(w http.ResponseWriter, r *http.Request) {
	targetPath := "/api/" + r.PathValue("rest")
	if !fleetAllowed(targetPath) {
		writeError(w, http.StatusForbidden, "该路径不允许通过 Fleet 访问")
		return
	}
	peer, ok := s.hub.GetPeer(r.PathValue("id"))
	if !ok {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{
			"code": "NODE_OFFLINE", "error": "节点当前离线，请稍后重试",
		})
		return
	}
	if isFleetTerminalWS(targetPath) {
		ctx, cancel := context.WithCancel(r.Context())
		r = r.WithContext(ctx)
		s.terminalMu.Lock()
		s.terminals[r] = cancel
		s.terminalMu.Unlock()
		defer func() {
			cancel()
			s.terminalMu.Lock()
			delete(s.terminals, r)
			s.terminalMu.Unlock()
		}()
	}
	peer.Proxy(w, r, targetPath)
}

func (s *Server) fleetConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPut {
		var req struct {
			Mode      string  `json:"mode"`
			PublicURL *string `json:"publicUrl"`
		}
		if decodeJSON(r, &req) != nil {
			writeError(w, 400, "请求参数格式错误")
			return
		}
		cfg := s.store.GetConfig().Fleet
		if req.Mode == "" {
			req.Mode = cfg.Mode
		}
		publicURL := cfg.PublicURL
		if req.PublicURL != nil {
			publicURL = strings.TrimSpace(*req.PublicURL)
		}
		if err := s.hub.Configure(req.Mode, publicURL); err != nil {
			writeError(w, 400, err.Error())
			return
		}
	}
	writeJSON(w, 200, s.store.GetConfig().Fleet)
}

func (s *Server) createEnrollment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string `json:"name"`
		ManagedOnly bool   `json:"managedOnly"`
	}
	if decodeJSON(r, &req) != nil {
		writeError(w, 400, "请求参数格式错误")
		return
	}
	inv, err := s.hub.CreateEnrollment(req.Name, req.ManagedOnly)
	if err != nil {
		writeError(w, 500, "创建接入码失败")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 201, inv)
}

func (s *Server) fleetEnroll(w http.ResponseWriter, r *http.Request) {
	var req fleet.EnrollmentRequest
	if decodeJSON(r, &req) != nil || req.Token == "" {
		writeError(w, 400, "请提供接入码")
		return
	}
	result, err := s.hub.Redeem(req)
	if errors.Is(err, fleet.ErrInvalidToken) {
		writeError(w, 401, err.Error())
		return
	}
	if err != nil {
		writeError(w, 500, "兑换接入码失败")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, result)
}

func (s *Server) changeFleetNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var err error
	switch r.Method {
	case http.MethodPatch:
		var req struct {
			Name   *string `json:"name"`
			Remark *string `json:"remark"`
		}
		if decodeJSON(r, &req) != nil || (req.Name != nil && strings.TrimSpace(*req.Name) == "") || (req.Name == nil && req.Remark == nil) {
			writeError(w, 400, "请提供有效的节点名称或备注")
			return
		}
		err = s.hub.PatchNode(id, req.Name, req.Remark)
	case http.MethodPost:
		err = s.hub.RevokeNode(id)
	case http.MethodDelete:
		err = s.hub.DeleteNode(id)
	}
	if errors.Is(err, fleet.ErrNotFound) {
		writeError(w, 404, err.Error())
		return
	}
	if err != nil {
		writeError(w, 500, "保存节点失败")
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
