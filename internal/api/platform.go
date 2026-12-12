package api

import (
	"net/http"
	"runtime"
)

type features struct {
	Firewall      bool `json:"firewall"`
	RDP           bool `json:"rdp"`
	EmbeddedSSH   bool `json:"embeddedSsh"`
	WebTerminal   bool `json:"webTerminal"`
	Nginx         bool `json:"nginx"`
	Certificates  bool `json:"certificates"`
	SecurityAudit bool `json:"securityAudit"`
}

type capabilityInfo struct {
	OS       string   `json:"os"`
	Arch     string   `json:"arch"`
	Version  string   `json:"version"`
	Features features `json:"features"`
}

func (s *Server) handleCapabilities(w http.ResponseWriter, _ *http.Request) {
	info := capabilityInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, Version: "unknown", Features: platformFeatures()}
	if system, err := hostPlatform(); err == nil {
		info.Version = system
	}
	writeJSON(w, http.StatusOK, info)
}
