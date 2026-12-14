package api

import (
	"net/http"
	"runtime"

	"github.com/mohen-ink/MoServerPanel/internal/updater"
)

type features struct {
	Docker              bool `json:"docker"`
	SelfUpdate          bool `json:"selfUpdate"`
	Firewall            bool `json:"firewall"`
	IntrusionProtection bool `json:"intrusionProtection"`
	Fail2Ban            bool `json:"fail2ban"`
	RDP                 bool `json:"rdp"`
	EmbeddedSSH         bool `json:"embeddedSsh"`
	WebTerminal         bool `json:"webTerminal"`
	Nginx               bool `json:"nginx"`
	NginxStatic         bool `json:"nginxStatic"`
	Certificates        bool `json:"certificates"`
	SecurityAudit       bool `json:"securityAudit"`
}

type capabilityInfo struct {
	PanelVersion     string   `json:"panelVersion"`
	OS               string   `json:"os"`
	Arch             string   `json:"arch"`
	Version          string   `json:"version"`
	FirewallBackend  string   `json:"firewallBackend,omitempty"`
	FirewallActive   bool     `json:"firewallActive"`
	IntrusionBackend string   `json:"intrusionBackend,omitempty"`
	Features         features `json:"features"`
}

func (s *Server) handleCapabilities(w http.ResponseWriter, _ *http.Request) {
	info := capabilityInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, Version: "unknown", Features: platformFeatures()}
	info.Features.SelfUpdate = updater.CanApply()
	info.PanelVersion = s.version
	info.FirewallBackend, info.FirewallActive, info.IntrusionBackend = platformCapabilityDetails()
	if system, err := hostPlatform(); err == nil {
		info.Version = system
	}
	writeJSON(w, http.StatusOK, info)
}
