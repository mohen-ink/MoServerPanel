package api

import (
	"context"
	"net/http"
	"path"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/fleet"
)

type fleetPrincipalKey struct{}
type fleetPrincipal struct{ HubID, NodeID string }

func fleetAllowed(p string) bool {
	if path.Clean(p) != p || strings.Contains(p, "\\") {
		return false
	}
	switch p {
	case "/api/dashboard", "/api/system/capabilities", "/api/terminal/ws", "/api/settings", "/api/settings/proxy":
		return true
	}
	for _, base := range []string{"/api/system/fail2ban", "/api/firewall", "/api/security", "/api/nginx", "/api/certs", "/api/dns-accounts", "/api/rdp", "/api/ssh", "/api/update", "/api/docker", "/api/jobs"} {
		if p == base || strings.HasPrefix(p, base+"/") {
			return true
		}
	}
	return false
}

// FleetHandler is only installed on the authenticated yamux listener.
func (s *Server) FleetHandler(id fleet.Identity) http.Handler {
	principal := fleetPrincipal{id.HubID, id.NodeID}
	next := s.recoverMiddleware(s.mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if principal.HubID == "" || principal.NodeID == "" || !fleetAllowed(r.URL.Path) {
			writeError(w, http.StatusForbidden, "该路径不允许通过 Fleet 访问")
			return
		}
		ctx := context.WithValue(r.Context(), fleetPrincipalKey{}, principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
