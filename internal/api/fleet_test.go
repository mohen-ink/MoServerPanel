package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/fleet"
	"github.com/mohen-ink/MoServerPanel/internal/nginx"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

func fleetServer(t *testing.T, version string) *Server {
	t.Helper()
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	limiter := auth.NewRateLimiter(5, time.Minute, time.Minute)
	s := NewServer(version, store, auth.NewManager(store, limiter), sysinfo.NewCollector(), firewall.NewManager(store), nginx.NewManager(store), nil, fleetTestPlatform(store, limiter), nil, nil)
	t.Cleanup(s.Hub().CloseAll)
	return s
}

func TestFleetAuthBoundary(t *testing.T) {
	s := fleetServer(t, "agent")
	if err := s.store.UpdateConfig(func(c *config.PanelConfig) error {
		c.Fleet.Mode, c.Fleet.ManagedOnly = "agent", true
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	for _, path := range []string{"/api/auth/setup", "/api/auth/login"} {
		resp, err := ts.Client().Post(ts.URL+path, "application/json", strings.NewReader(`{"username":"user","password":"local-test-only"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 403 || s.authMgr.IsInitialized() {
			t.Fatalf("%s got %d", path, resp.StatusCode)
		}
	}
	tunnel := s.FleetHandler(fleet.Identity{HubID: "hub", NodeID: "agent"})
	for _, path := range []string{"/api/auth/login", "/api/auth/status", "/api/fleet/overview", "/api/nodes/x", "/", "/assets/main.js", "/api/settings/other", "/api/nginxx/sites", "/api/nginx/%2e%2e/auth/status", "/api/terminal/ws/x"} {
		rec := httptest.NewRecorder()
		tunnel.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != 403 {
			t.Errorf("tunnel allowed %s: %d", path, rec.Code)
		}
	}
	if err := s.authMgr.Setup("user", "local-test-only"); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("GET", ts.URL+"/api/dashboard", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Fleet-Hub-ID", "hub")
	req.Header.Set("X-Fleet-Node-ID", "node")
	req.Header.Set("X-Forwarded-For", "127.0.0.1")
	req.Header.Set("Authorization", "Bearer forged")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("loopback bypassed JWT, got %d", resp.StatusCode)
	}
}

func TestFleetLoopbackAndRuntimeConfig(t *testing.T) {
	hub := fleetServer(t, "hub-version")
	ts := httptest.NewServer(hub.Handler())
	defer ts.Close()
	var cookie *http.Cookie
	request := func(method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if path == "/api/auth/setup" {
			req.Header.Set("X-Forwarded-Proto", "HTTPS")
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d (%v)", method, path, resp.StatusCode, want, err)
		}
		if path == "/api/auth/setup" {
			cookie = resp.Cookies()[0]
			if !cookie.Secure {
				t.Fatal("forwarded HTTPS setup cookie missing Secure")
			}
		}
		return string(data)
	}
	request("GET", "/api/fleet/nodes", "", 404)
	request("POST", "/api/auth/setup", `{"username":"admin","password":"local-test-only"}`, 200)
	request("PUT", "/api/fleet/config", `{"mode":"hub","publicUrl":"https://panel.example.com"}`, 200)
	if !strings.Contains(request("GET", "/api/fleet/config", "", 200), "panel.example.com") {
		t.Fatal("public URL not saved")
	}
	var inv fleet.Invitation
	if err := json.Unmarshal([]byte(request("POST", "/api/fleet/enrollments", `{"name":"edge","managedOnly":true}`, 201)), &inv); err != nil {
		t.Fatal(err)
	}
	result, err := fleet.Enroll(t.Context(), ts.URL, inv.Token, "", false, func() config.ProxyConfig { return config.ProxyConfig{Mode: "direct"} })
	if err != nil || !result.ManagedOnly || result.NodeID != inv.NodeID {
		t.Fatal("enroll", err)
	}
	agent := fleetServer(t, "edge-version")
	if err := agent.store.SaveFleetIdentity(result.Identity); err != nil {
		t.Fatal(err)
	}
	if err := agent.store.UpdateConfig(func(c *config.PanelConfig) error {
		c.Fleet.Mode, c.Fleet.ManagedOnly, c.Fleet.HubURL = "agent", true, ts.URL
		c.Proxy.Mode = "direct"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	a, err := fleet.StartAgent(t.Context(), agent.store, agent.version, agent.sys, agent.FleetHandler)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Stop()
	waitOnline := func() {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for hub.Hub().Nodes()[0].Status != "online" {
			if time.Now().After(deadline) {
				t.Fatal("agent did not send snapshot")
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitOnline()
	p, ok := hub.Hub().GetPeer(result.NodeID)
	if !ok {
		t.Fatal("missing peer")
	}
	client := &http.Client{Transport: p.Transport, Timeout: 5 * time.Second}
	for _, path := range []string{"/api/dashboard", "/api/system/capabilities", "/api/settings", "/api/fleet/overview"} {
		resp, err := client.Get("http://node" + path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if path == "/api/fleet/overview" {
			if resp.StatusCode != 403 {
				t.Fatal("cross-hub access allowed")
			}
			continue
		}
		if resp.StatusCode != 200 || !strings.Contains(string(data), "edge-version") {
			t.Fatalf("%s: invalid response %d", path, resp.StatusCode)
		}
		if path == "/api/system/capabilities" {
			var caps capabilityInfo
			if err := json.Unmarshal(data, &caps); err != nil || caps.Version == "" || caps.PanelVersion != "edge-version" {
				t.Fatal("capability versions missing")
			}
			if !caps.Features.NginxStatic {
				t.Fatal("agent did not advertise static Nginx sites")
			}
		}
		if strings.Contains(string(data), result.NodeSecret) || strings.Contains(string(data), agent.store.GetConfig().Auth.JWTSecret) {
			t.Fatal("settings leaked credentials")
		}
	}
	nodePath := "/api/fleet/nodes/" + result.NodeID
	request("PATCH", nodePath, `{"name":"renamed","remark":"updated"}`, 200)
	for _, path := range []string{"/api/fleet/nodes", "/api/fleet/overview"} {
		data := request("GET", path, "", 200)
		for _, s := range []string{"secretHash", "nodeSecret", "tokenHash", inv.Token, result.NodeSecret, hub.store.FleetNodes()[0].SecretHash} {
			if strings.Contains(data, s) {
				t.Fatalf("%s leaked a credential", path)
			}
		}
		var ov fleet.Overview
		if err := json.Unmarshal([]byte(data), &ov); err != nil || len(ov.Nodes) != 1 {
			t.Fatal("invalid node list", err)
		}
		n := ov.Nodes[0]
		if n.Name != "renamed" || n.Remark != "updated" || n.Status != "online" || n.Snapshot == nil || n.Snapshot.PanelVersion != "edge-version" || n.Snapshot.CollectedAt.IsZero() || !n.Snapshot.ManagedOnly {
			t.Fatal("bad snapshot or node metadata")
		}
		if path == "/api/fleet/overview" && (ov.HubID != result.HubID || ov.Local.PanelVersion != "hub-version") {
			t.Fatal("missing local hub")
		}
	}
	request("PUT", "/api/fleet/config", `{"mode":"standalone"}`, 200)
	if !p.Session.IsClosed() {
		t.Fatal("disabling hub left active tunnel")
	}
	request("GET", "/api/fleet/overview", "", 404)
	request("PUT", "/api/fleet/config", `{"mode":"hub"}`, 200)
	waitOnline()
	reconnected, ok := hub.Hub().GetPeer(result.NodeID)
	if !ok || reconnected.Generation <= p.Generation {
		t.Fatal("tunnel did not recover when hub was enabled")
	}
	request("POST", nodePath+"/revoke", "", 200)
	if !reconnected.Session.IsClosed() {
		t.Fatal("revoke left tunnel open")
	}
	request("DELETE", nodePath, "", 200)
	if len(hub.Hub().Nodes()) != 0 {
		t.Fatal("delete failed")
	}
}

func TestAuthCookieTransport(t *testing.T) {
	s := fleetServer(t, "test")
	for _, tc := range []struct {
		url, proto string
		secure     bool
	}{
		{"http://localhost", "", false}, {"https://localhost", "", true}, {"http://localhost", "hTtPs", true},
	} {
		r := httptest.NewRequest("POST", tc.url+"/api/auth/logout", nil)
		r.Header.Set("X-Forwarded-Proto", tc.proto)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if cookie := w.Result().Cookies()[0]; cookie.Secure != tc.secure || cookie.MaxAge >= 0 {
			t.Errorf("unexpected cookie: %v", cookie)
		}
	}
}
