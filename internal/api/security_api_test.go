//go:build windows

package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/acme"
	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/nginx"
	"github.com/mohen-ink/MoServerPanel/internal/rdp"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/sshserver"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
	"github.com/mohen-ink/MoServerPanel/internal/updater"
)

func fleetTestPlatform(store *config.Store, limiter *auth.RateLimiter) PlatformServices {
	return WindowsServices(sshserver.NewManager(store, limiter), nil)
}

type noopFirewallBackend struct {
	syncs int
}

func (n *noopFirewallBackend) SyncRules(_ []security.FirewallRuleSpec) error {
	n.syncs++
	return nil
}

func (n *noopFirewallBackend) EnableProfiles(profiles []string) ([]string, error) {
	if len(profiles) == 0 {
		return []string{"Public"}, nil
	}
	return profiles, nil
}

func (n *noopFirewallBackend) Status() security.FirewallStatus {
	return security.FirewallStatus{
		ServiceRunning: true,
		ServiceStatus:  "running",
		ActiveEnabled:  true,
		ActiveProfiles: []string{"Public"},
	}
}

type testPortResolver struct{}

func (testPortResolver) RDPPort() int   { return 3389 }
func (testPortResolver) SSHPort() int   { return 2222 }
func (testPortResolver) PanelPort() int { return 8900 }

func TestSecurityAndRDPAPIFlow(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	limiter := auth.NewRateLimiter(5, 5*time.Minute, 15*time.Minute)
	authMgr := auth.NewManager(store, limiter)
	sysCollector := sysinfo.NewCollector()
	fwMgr := firewall.NewManager(store)
	nginxMgr := nginx.NewManager(store)
	acmeMgr := acme.NewManager(store, nginxMgr)
	sshMgr := sshserver.NewManager(store, limiter)
	rdpMgr := rdp.NewManager(store, fwMgr)
	fwMock := &noopFirewallBackend{}
	secMgr := security.NewManagerWithFirewall(store, fwMock, testPortResolver{})
	limiter.SetBackend(secMgr)
	updMgr := updater.NewManager("test", nil)

	srv := NewServer("test", store, authMgr, sysCollector, fwMgr, nginxMgr, acmeMgr, WindowsServices(sshMgr, rdpMgr), secMgr, updMgr)
	h := srv.Handler()

	// 1. Setup admin account and capture auth cookie
	setupBody := `{"username":"admin","password":"StrongPassword123!"}`
	req := httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(setupBody))
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected auth cookie from setup")
	}

	authedReq := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.RemoteAddr = "203.0.113.2:50001"
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// 2. Trigger panel brute-force ban from external attacker IP (5 failures)
	for i := 0; i < 5; i++ {
		r := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"root","password":"bad"}`))
		r.RemoteAddr = "198.51.100.66:44444"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 on bad login %d, got %d", i+1, w.Code)
		}
	}

	// Verify 6th login with RIGHT password from attacker IP is still blocked
	{
		r := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"StrongPassword123!"}`))
		r.RemoteAddr = "198.51.100.66:44445"
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected banned attacker to be rejected, got status=%d", w.Code)
		}
	}

	// 3. Check GET /api/security/overview reflects ban & events
	ovRec := authedReq(http.MethodGet, "/api/security/overview", "")
	if ovRec.Code != http.StatusOK {
		t.Fatalf("overview failed: %d %s", ovRec.Code, ovRec.Body.String())
	}
	var ov security.Overview
	if err := json.Unmarshal(ovRec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if ov.Stats.ActiveBans != 1 || ov.ClientIP != "203.0.113.2" {
		t.Fatalf("unexpected overview: activeBans=%d clientIP=%q", ov.Stats.ActiveBans, ov.ClientIP)
	}

	// 4. Manual ban + make permanent + unban via API
	banRec := authedReq(http.MethodPost, "/api/security/bans", `{"target":"198.51.100.90","durationSeconds":3600,"blockScope":"all","reason":"api test"}`)
	if banRec.Code != http.StatusCreated {
		t.Fatalf("create ban failed: %d %s", banRec.Code, banRec.Body.String())
	}
	var createdBan config.SecurityBan
	if err := json.Unmarshal(banRec.Body.Bytes(), &createdBan); err != nil {
		t.Fatal(err)
	}

	permRec := authedReq(http.MethodPost, "/api/security/bans/"+createdBan.ID+"/permanent", "")
	if permRec.Code != http.StatusOK {
		t.Fatalf("make permanent failed: %d %s", permRec.Code, permRec.Body.String())
	}

	// 5. Add whitelist covering 198.51.100.0/24 -> should auto-unban both 198.51.100.66 and .90!
	wlRec := authedReq(http.MethodPost, "/api/security/whitelist", `{"target":"198.51.100.0/24","remark":"Test CIDR"}`)
	if wlRec.Code != http.StatusCreated {
		t.Fatalf("add whitelist failed: %d %s", wlRec.Code, wlRec.Body.String())
	}
	var wlResp struct {
		Entry    config.WhitelistEntry `json:"entry"`
		Unbanned int                   `json:"unbanned"`
	}
	if err := json.Unmarshal(wlRec.Body.Bytes(), &wlResp); err != nil {
		t.Fatal(err)
	}
	if wlResp.Unbanned != 2 {
		t.Fatalf("expected 2 overlapping bans auto-unbanned, got %d", wlResp.Unbanned)
	}

	// 6. Verify RDP status, RDP local accounts, and Dashboard security summary endpoints
	rdpRec := authedReq(http.MethodGet, "/api/rdp/status", "")
	if rdpRec.Code != http.StatusOK {
		t.Fatalf("rdp status failed: %d %s", rdpRec.Code, rdpRec.Body.String())
	}
	acctRec := authedReq(http.MethodGet, "/api/rdp/accounts", "")
	if acctRec.Code != http.StatusOK {
		t.Fatalf("rdp accounts failed: %d %s", acctRec.Code, acctRec.Body.String())
	}
	dashRec := authedReq(http.MethodGet, "/api/dashboard", "")
	if dashRec.Code != http.StatusOK {
		t.Fatalf("dashboard failed: %d %s", dashRec.Code, dashRec.Body.String())
	}
	var dash map[string]any
	if err := json.Unmarshal(dashRec.Body.Bytes(), &dash); err != nil {
		t.Fatal(err)
	}
	if dash["security"] == nil {
		t.Fatal("expected security summary in /api/dashboard response")
	}

	// 7. Verify POST /api/security/firewall/enable works cleanly (with autoAllowEssentialPorts=false in mock)
	enFwRec := authedReq(http.MethodPost, "/api/security/firewall/enable", `{"profiles":["Public"],"autoAllowEssentialPorts":false}`)
	if enFwRec.Code != http.StatusOK {
		t.Fatalf("enable firewall failed: %d %s", enFwRec.Code, enFwRec.Body.String())
	}
}
