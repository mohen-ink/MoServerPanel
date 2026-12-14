//go:build windows

package api

import (
	"net/http"

	"github.com/mohen-ink/MoServerPanel/internal/rdp"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/sshserver"
)

type PlatformServices struct {
	sshMgr *sshserver.Manager
	rdpMgr *rdp.Manager
}

func WindowsServices(ssh *sshserver.Manager, desktop *rdp.Manager) PlatformServices {
	return PlatformServices{ssh, desktop}
}
func (s PlatformServices) sshStatus() any { return s.sshMgr.Status() }
func (s PlatformServices) embeddedPort() int {
	if s.sshMgr != nil {
		status := s.sshMgr.Status()
		if status.Running {
			return status.Port
		}
	}
	return 0
}

func (s *Server) securitySummary() any {
	if s.secMgr == nil {
		return nil
	}
	return s.secMgr.DashboardSummary()
}

func defaultListenAddr() string { return "0.0.0.0" }

func platformFeatures() features {
	return features{Docker: false, Firewall: true, IntrusionProtection: true, RDP: true, EmbeddedSSH: true, WebTerminal: true, Nginx: true, NginxStatic: true, Certificates: true, SecurityAudit: true}
}

func platformCapabilityDetails() (string, bool, string) {
	return "windows-defender-firewall", security.NewCOMFirewallBackend().Status().ActiveEnabled, "windows-security-audit"
}

func (s *Server) registerPlatformRoutes(_ func(string, http.HandlerFunc)) {
	s.mux.Handle("GET /api/ssh/status", s.requireAuth(http.HandlerFunc(s.handleSSHStatus)))
	s.mux.Handle("PUT /api/ssh/config", s.requireAuth(http.HandlerFunc(s.handleSSHUpdateConfig)))
	s.mux.Handle("POST /api/ssh/start", s.requireAuth(http.HandlerFunc(s.handleSSHStart)))
	s.mux.Handle("POST /api/ssh/stop", s.requireAuth(http.HandlerFunc(s.handleSSHStop)))
	s.mux.Handle("POST /api/ssh/sessions/{id}/kick", s.requireAuth(http.HandlerFunc(s.handleSSHKickSession)))
	s.mux.Handle("GET /api/rdp/status", s.requireAuth(http.HandlerFunc(s.handleRDPStatus)))
	s.mux.Handle("PUT /api/rdp/port", s.requireAuth(http.HandlerFunc(s.handleRDPChangePort)))
	s.mux.Handle("POST /api/rdp/restart", s.requireAuth(http.HandlerFunc(s.handleRDPRestart)))
	s.mux.Handle("POST /api/rdp/sessions/{id}/disconnect", s.requireAuth(http.HandlerFunc(s.handleRDPDisconnectSession)))
	s.mux.Handle("POST /api/rdp/sessions/{id}/logoff", s.requireAuth(http.HandlerFunc(s.handleRDPLogoffSession)))
	s.mux.Handle("GET /api/rdp/history", s.requireAuth(http.HandlerFunc(s.handleRDPHistory)))
	s.mux.Handle("GET /api/rdp/accounts", s.requireAuth(http.HandlerFunc(s.handleRDPAccounts)))
	s.mux.Handle("PUT /api/rdp/accounts/lockout-policy", s.requireAuth(http.HandlerFunc(s.handleRDPUpdateLockoutPolicy)))
	s.mux.Handle("POST /api/rdp/accounts/unlock", s.requireAuth(http.HandlerFunc(s.handleRDPUnlockAccount)))

	s.mux.Handle("GET /api/security/overview", s.requireAuth(http.HandlerFunc(s.handleSecurityOverview)))
	s.mux.Handle("PUT /api/security/policy", s.requireAuth(http.HandlerFunc(s.handleSecurityUpdatePolicy)))
	s.mux.Handle("POST /api/security/audit/enable", s.requireAuth(http.HandlerFunc(s.handleSecurityEnableAudit)))
	s.mux.Handle("POST /api/security/firewall/sync", s.requireAuth(http.HandlerFunc(s.handleSecuritySyncFirewall)))
	s.mux.Handle("POST /api/security/firewall/enable", s.requireAuth(http.HandlerFunc(s.handleSecurityEnableFirewall)))
	s.mux.Handle("GET /api/security/bans", s.requireAuth(http.HandlerFunc(s.handleListBans)))
	s.mux.Handle("POST /api/security/bans", s.requireAuth(http.HandlerFunc(s.handleCreateBan)))
	s.mux.Handle("POST /api/security/bans/{id}/permanent", s.requireAuth(http.HandlerFunc(s.handleMakeBanPermanent)))
	s.mux.Handle("DELETE /api/security/bans/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteBanByID)))
	s.mux.Handle("DELETE /api/security/bans", s.requireAuth(http.HandlerFunc(s.handleUnban)))
	s.mux.Handle("GET /api/security/whitelist", s.requireAuth(http.HandlerFunc(s.handleListWhitelist)))
	s.mux.Handle("POST /api/security/whitelist", s.requireAuth(http.HandlerFunc(s.handleAddWhitelist)))
	s.mux.Handle("DELETE /api/security/whitelist/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteWhitelist)))
	s.mux.Handle("GET /api/security/events", s.requireAuth(http.HandlerFunc(s.handleListSecurityEvents)))
	s.mux.Handle("DELETE /api/security/events", s.requireAuth(http.HandlerFunc(s.handleClearSecurityEvents)))
}
