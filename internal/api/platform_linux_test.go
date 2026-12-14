//go:build linux

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

func fleetTestPlatform(*config.Store, *auth.RateLimiter) PlatformServices {
	return PlatformServices{}
}

func TestSetupAndSecurityRoutes(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sec := security.NewManager(store, nil)
	limiter := auth.NewRateLimiter(5, 0, 0)
	limiter.SetBackend(sec)
	manager := auth.NewManager(store, limiter)
	handler := NewServer("test", store, manager, nil, nil, nil, nil, PlatformServices{}, sec, nil).Handler()
	var cookies []*http.Cookie
	for _, want := range []int{http.StatusOK, http.StatusForbidden} {
		body, _ := json.Marshal(map[string]string{"username": "admin", "password": "local-test-only"})
		req := httptest.NewRequest("POST", "/api/auth/setup", bytes.NewReader(body))
		req.RemoteAddr = "192.0.2.1:99"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("setup: %d expected %d", rec.Code, want)
		}
		if want == http.StatusOK {
			cookies = rec.Result().Cookies()
		}
	}
	terminalStatus := http.StatusNotFound
	if sysinfo.IsElevated() {
		terminalStatus = http.StatusUnauthorized
	}
	terminal := httptest.NewRecorder()
	handler.ServeHTTP(terminal, httptest.NewRequest("GET", "/api/terminal/ws", nil))
	if terminal.Code != terminalStatus {
		t.Fatalf("unauthenticated terminal status = %d, want %d", terminal.Code, terminalStatus)
	}
	for _, route := range []string{"/api/system/fail2ban", "/api/security/bans"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("GET", route, nil))
		if rec.Code != 401 {
			t.Fatalf("unprotected route: %s (%d)", route, rec.Code)
		}
	}
	for i := 0; i < 6; i++ {
		req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBufferString(`{"username":"wrong","password":"bad"}`))
		req.RemoteAddr = "127.0.0.1:99"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("loopback login attempt %d: %d", i+1, rec.Code)
		}
	}

	if err := store.SaveSecurityBans(func([]config.SecurityBan) ([]config.SecurityBan, error) {
		return []config.SecurityBan{
			{ID: "local", Namespace: "panel", Target: "192.0.2.10", Permanent: true},
			{ID: "other", Namespace: "ssh", Target: "192.0.2.11", Permanent: true},
		}, nil
	}); err != nil {
		t.Fatal(err)
	}
	authed := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	rec := authed("GET", "/api/security/bans?namespace=ssh")
	var result struct{ Items []security.BanListItem }
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Items) != 1 || result.Items[0].ID != "local" {
		t.Fatalf("expected only panel bans: %s", rec.Body)
	}
	if rec := authed("DELETE", "/api/security/bans/other"); rec.Code != http.StatusNotFound {
		t.Fatalf("unexpected status for non-panel ban: %d", rec.Code)
	}
	if rec := authed("DELETE", "/api/security/bans/local"); rec.Code != http.StatusOK || len(sec.ListBans("panel")) != 0 {
		t.Fatalf("deleting panel ban: %d %s", rec.Code, rec.Body)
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
	if got, want := capabilities.Features.WebTerminal, sysinfo.IsElevated(); got != want {
		t.Fatalf("WebTerminal = %t, want %t", got, want)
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

	for _, route := range []struct{ method, path string }{
		{"GET", "/api/rdp/status"}, {"GET", "/api/ssh/status"},
		{"GET", "/api/security/overview"}, {"POST", "/api/security/audit/enable"},
		{"PUT", "/api/security/policy"}, {"POST", "/api/security/firewall/sync"},
		{"POST", "/api/security/bans"}, {"DELETE", "/api/security/bans"},
		{"GET", "/api/security/whitelist"}, {"GET", "/api/security/events"},
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
		if response.Code != http.StatusNotFound {
			t.Errorf("%s %s status = %d, want %d", route.method, route.path, response.Code, http.StatusNotFound)
		}
	}
}
