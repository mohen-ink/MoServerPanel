//go:build linux

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func TestLocalSetupAndSecurityRoutes(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PrepareSetupCode(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.StoreDir(), "setup-code")
	code, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	manager := auth.NewManager(store, auth.NewRateLimiter(5, 0, 0))
	handler := NewServer("test", store, manager, nil, nil, nil, nil, PlatformServices{}, nil, nil).Handler()
	for _, test := range []struct {
		peer, code string
		want       int
	}{{"192.0.2.1:99", string(code), 403}, {"127.0.0.1:99", "", 403}, {"[::1]:99", string(code), 200}, {"127.0.0.1:99", string(code), 403}} {
		body, _ := json.Marshal(map[string]string{"username": "admin", "password": "local-test-only", "code": test.code})
		req := httptest.NewRequest("POST", "/api/auth/setup", bytes.NewReader(body))
		req.RemoteAddr = test.peer
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != test.want {
			t.Fatalf("setup %s: %d expected %d", test.peer, rec.Code, test.want)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("setup code retained")
	}
	for _, route := range []string{"/api/system/fail2ban", "/api/security/bans"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", route, nil))
		if rec.Code != 401 {
			t.Fatalf("unprotected route: %s (%d)", route, rec.Code)
		}
	}
}

func TestLinuxCapabilitiesAndWindowsRoutes(t *testing.T) {
	server := NewServer("test", nil, nil, nil, nil, nil, nil, PlatformServices{}, nil, nil)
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
	if !capabilities.Features.IntrusionProtection || capabilities.Features.SecurityAudit {
		t.Fatalf("expected Linux intrusion protection without Windows audit: %+v", capabilities.Features)
	}
	if capabilities.Features.RDP || capabilities.Features.EmbeddedSSH || capabilities.Features.SecurityAudit {
		t.Fatalf("Windows-only features must be disabled on Linux: %+v", capabilities.Features)
	}
	if capabilities.FirewallBackend == "" && capabilities.Features.Firewall {
		t.Fatal("firewall feature is enabled without a detected backend")
	}
	if !capabilities.Features.Nginx || !capabilities.Features.Certificates {
		t.Fatalf("expected Linux Nginx and certificate capabilities: %+v", capabilities.Features)
	}

	for _, route := range []string{"/api/rdp/status", "/api/ssh/status", "/api/security/overview", "/api/security/audit/enable"} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, route, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("GET %s status = %d, want %d", route, response.Code, http.StatusNotFound)
		}
	}
}
