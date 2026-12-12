//go:build linux

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
)

func TestLinuxCapabilitiesAndWindowsRoutes(t *testing.T) {
	server := NewServer("test", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	handler := server.Handler()

	capabilitiesResponse := httptest.NewRecorder()
	handler.ServeHTTP(capabilitiesResponse, httptest.NewRequest(http.MethodGet, "/api/system/capabilities", nil))
	if capabilitiesResponse.Code != http.StatusOK {
		t.Fatalf("capability status = %d, want %d", capabilitiesResponse.Code, http.StatusOK)
	}
	var capabilities capabilityInfo
	if err := json.Unmarshal(capabilitiesResponse.Body.Bytes(), &capabilities); err != nil {
		t.Fatal(err)
	}
	if capabilities.OS != runtime.GOOS || capabilities.Arch != runtime.GOARCH {
		t.Fatalf("reported platform %s/%s, want %s/%s", capabilities.OS, capabilities.Arch, runtime.GOOS, runtime.GOARCH)
	}
	if capabilities.Features.Firewall || capabilities.Features.RDP || capabilities.Features.EmbeddedSSH || capabilities.Features.SecurityAudit {
		t.Fatalf("Windows-only features must be disabled on Linux: %+v", capabilities.Features)
	}
	if !capabilities.Features.Nginx || !capabilities.Features.Certificates {
		t.Fatalf("expected Linux Nginx and certificate capabilities: %+v", capabilities.Features)
	}

	for _, route := range []string{"/api/rdp/status", "/api/firewall/rules", "/api/ssh/status", "/api/security/overview"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, route, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want %d", route, response.Code, http.StatusNotFound)
		}
	}
}
