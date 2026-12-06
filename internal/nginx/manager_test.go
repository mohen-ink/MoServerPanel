package nginx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"win-server-panel/internal/config"
)

func getFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestEmbeddedNginxReverseProxyAndRollback(t *testing.T) {
	// Start a local target backend HTTP server
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Backend", "ok")
		_, _ = fmt.Fprintf(w, "proxied:%s", r.URL.Path)
	}))
	defer backend.Close()

	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(store)

	if err := mgr.EnsureReady(); err != nil {
		t.Fatalf("EnsureReady (extract embedded nginx) failed: %v", err)
	}

	proxyPort := getFreePort(t)
	site, err := mgr.CreateSite(SiteInput{
		Name:          "Test Proxy",
		Enabled:       true,
		Domains:       []string{"localhost", "127.0.0.1"},
		ListenPort:    proxyPort,
		Upstream:      backend.URL,
		WebSocket:     true,
		RealIPHeaders: true,
	})
	if err != nil {
		t.Fatalf("CreateSite failed: %v", err)
	}

	if err := mgr.Start(); err != nil {
		t.Fatalf("Nginx Start failed: %v", err)
	}
	defer func() {
		_ = mgr.Stop()
	}()

	st := mgr.Status()
	if !st.Running || st.PID <= 0 {
		t.Fatalf("expected Nginx running, got status: %+v", st)
	}

	// Verify live HTTP reverse proxy forwarding (retry briefly while Nginx worker binds the socket under CI load)
	client := &http.Client{Timeout: 5 * time.Second}
	var resp *http.Response
	deadline := time.Now().Add(8 * time.Second)
	for {
		resp, err = client.Get(fmt.Sprintf("http://127.0.0.1:%d/hello-wsp", proxyPort))
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("proxy GET failed: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "proxied:/hello-wsp" {
		t.Fatalf("unexpected proxied response: status=%d body=%q", resp.StatusCode, string(body))
	}

	// Submit invalid Nginx custom config -> must fail validation & rollback without breaking proxy!
	_, err = mgr.UpdateSite(site.ID, SiteInput{
		Name:         "Test Proxy",
		Enabled:      true,
		Domains:      []string{"localhost", "127.0.0.1"},
		ListenPort:   proxyPort,
		Upstream:     backend.URL,
		CustomConfig: "invalid_nginx_directive_xyz 123;",
	})
	if err == nil || !strings.Contains(err.Error(), "回滚") {
		t.Fatalf("expected rollback error on invalid directive, got: %v", err)
	}

	// Confirm original reverse proxy still works after rollback!
	resp2, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/after-rollback", proxyPort))
	if err != nil {
		t.Fatalf("proxy GET after rollback failed: %v", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != 200 || string(body2) != "proxied:/after-rollback" {
		t.Fatalf("unexpected response after rollback: status=%d body=%q", resp2.StatusCode, string(body2))
	}

	if err := mgr.Stop(); err != nil {
		t.Fatalf("Nginx Stop failed: %v", err)
	}
	if mgr.Status().Running {
		t.Fatal("expected Nginx to be stopped")
	}
}

func TestEmbeddedNginxStartWithoutSites(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(store)

	if err := mgr.EnsureReady(); err != nil {
		t.Fatalf("EnsureReady failed: %v", err)
	}
	if err := mgr.Start(); err != nil {
		t.Fatalf("Nginx Start without sites failed: %v", err)
	}
	defer func() {
		_ = mgr.Stop()
	}()

	st := mgr.Status()
	if !st.Running || st.PID <= 0 {
		t.Fatalf("expected Nginx running without sites, got status: %+v", st)
	}
	if st.SiteCount != 0 || !st.AutoStart {
		t.Fatalf("expected SiteCount=0 and AutoStart=true, got: %+v", st)
	}
}

func TestUpdateSettingsPreservesCustomPathWhenOmitted(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(store)

	custom := `C:\custom\nginx`
	if err := mgr.UpdateSettings(true, &custom); err != nil {
		t.Fatalf("UpdateSettings with customPath failed: %v", err)
	}
	if got := store.GetConfig().Nginx.CustomPath; got != custom {
		t.Fatalf("expected CustomPath=%q, got %q", custom, got)
	}

	if err := mgr.UpdateSettings(false, nil); err != nil {
		t.Fatalf("UpdateSettings without customPath failed: %v", err)
	}
	cfg := store.GetConfig().Nginx
	if cfg.AutoStart {
		t.Fatalf("expected AutoStart=false")
	}
	if cfg.CustomPath != custom {
		t.Fatalf("expected CustomPath=%q to be preserved, got %q", custom, cfg.CustomPath)
	}
}

type mockFirewallPortManager struct {
	allowed     map[int]bool
	created     []int
	failForPort map[int]error
}

func newMockFirewallPortManager(initial ...int) *mockFirewallPortManager {
	m := &mockFirewallPortManager{
		allowed:     make(map[int]bool),
		failForPort: make(map[int]error),
	}
	for _, p := range initial {
		m.allowed[p] = true
	}
	return m
}

func (m *mockFirewallPortManager) HasPublicAllowRule(proto string, port int) bool {
	return strings.EqualFold(proto, "TCP") && m.allowed[port]
}

func (m *mockFirewallPortManager) EnsureTCPPortAllowed(_ context.Context, port int, _, _ string) (bool, error) {
	if m.allowed[port] {
		return false, nil
	}
	if err, ok := m.failForPort[port]; ok {
		return false, err
	}
	m.allowed[port] = true
	m.created = append(m.created, port)
	return true, nil
}

func TestSiteRequiredPorts(t *testing.T) {
	cases := []struct {
		name string
		site config.ProxySite
		want []int
	}{
		{"http default", config.ProxySite{ListenPort: 80}, []int{80}},
		{"http custom", config.ProxySite{ListenPort: 8080}, []int{8080}},
		{"https only", config.ProxySite{ListenPort: 443, SSL: true}, []int{443}},
		{"https force redirect", config.ProxySite{ListenPort: 443, SSL: true, ForceHTTPS: true}, []int{443, 80}},
		{"https custom port force redirect", config.ProxySite{ListenPort: 8443, SSL: true, ForceHTTPS: true}, []int{8443, 80}},
		{"https on 80 dedup", config.ProxySite{ListenPort: 80, SSL: true, ForceHTTPS: true}, []int{80}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SiteRequiredPorts(tc.site)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SiteRequiredPorts() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSiteFirewallLinkageAndDedup(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(store)
	fw := newMockFirewallPortManager(80) // port 80 already allowed
	mgr.SetFirewallManager(fw)

	if err := mgr.EnsureReady(); err != nil {
		t.Fatalf("EnsureReady failed: %v", err)
	}

	// Create dummy cert files (disabled site skips nginx -t cert parsing, or write minimal config)
	certDir := t.TempDir()
	certPath := filepath.Join(certDir, "fullchain.pem")
	keyPath := filepath.Join(certDir, "privkey.pem")
	_ = os.WriteFile(certPath, []byte("dummy"), 0o644)
	_ = os.WriteFile(keyPath, []byte("dummy"), 0o600)
	if err := store.SaveCerts(func(_ []config.Certificate) ([]config.Certificate, error) {
		return []config.Certificate{{
			ID:       "cert-1",
			Name:     "example.com",
			Domains:  []string{"example.com", "*.example.com"},
			CertPath: certPath,
			KeyPath:  keyPath,
		}}, nil
	}); err != nil {
		t.Fatal(err)
	}

	// Create disabled HTTPS + ForceHTTPS site so nginx -t doesn't require real PEM while testing firewall linkage
	site, fwRes, err := mgr.CreateSiteWithResult(context.Background(), SiteInput{
		Name:              "SSL App",
		Enabled:           false,
		Domains:           []string{"app.example.com"},
		ListenPort:        8443,
		Upstream:          "http://127.0.0.1:3000",
		SSL:               true,
		CertID:            "cert-1",
		ForceHTTPS:        true,
		AutoAllowFirewall: true,
	})
	if err != nil {
		t.Fatalf("CreateSiteWithResult failed: %v", err)
	}
	if fwRes == nil {
		t.Fatal("expected non-nil SiteFirewallResult")
	}
	if !reflect.DeepEqual(fwRes.RequiredPorts, []int{8443, 80}) {
		t.Fatalf("RequiredPorts = %v, want [8443 80]", fwRes.RequiredPorts)
	}
	if !reflect.DeepEqual(fwRes.AllowedPorts, []int{8443}) {
		t.Fatalf("AllowedPorts = %v, want [8443]", fwRes.AllowedPorts)
	}
	if !reflect.DeepEqual(fwRes.SkippedPorts, []int{80}) {
		t.Fatalf("SkippedPorts = %v, want [80]", fwRes.SkippedPorts)
	}
	if len(fwRes.MissingPorts) != 0 || fwRes.Error != "" {
		t.Fatalf("expected no missing ports or error, got missing=%v err=%q", fwRes.MissingPorts, fwRes.Error)
	}

	// ListSitesWithFirewall should report FirewallAllowed = true
	items := mgr.ListSitesWithFirewall()
	if len(items) != 1 || !items[0].FirewallAllowed || len(items[0].FirewallMissing) != 0 {
		t.Fatalf("unexpected ListSitesWithFirewall: %+v", items)
	}

	// Update to a new port where firewall fails -> site still updates, firewall error reported cleanly
	fw.failForPort[9443] = errors.New("需要管理员权限")
	_, fwRes2, err := mgr.UpdateSiteWithResult(context.Background(), site.ID, SiteInput{
		Name:              "SSL App",
		Enabled:           false,
		Domains:           []string{"app.example.com"},
		ListenPort:        9443,
		Upstream:          "http://127.0.0.1:3000",
		SSL:               true,
		CertID:            "cert-1",
		ForceHTTPS:        true,
		AutoAllowFirewall: true,
	})
	if err != nil {
		t.Fatalf("UpdateSiteWithResult should not fail when only firewall fails: %v", err)
	}
	if fwRes2 == nil || !reflect.DeepEqual(fwRes2.MissingPorts, []int{9443}) || !strings.Contains(fwRes2.Error, "管理员权限") {
		t.Fatalf("unexpected firewall result on failure: %+v", fwRes2)
	}

	items2 := mgr.ListSitesWithFirewall()
	if items2[0].FirewallAllowed || !reflect.DeepEqual(items2[0].FirewallMissing, []int{9443}) {
		t.Fatalf("expected missing port 9443 in site list, got: %+v", items2[0])
	}

	// Clear error and run AllowSiteFirewall -> allows 9443 and skips 80
	delete(fw.failForPort, 9443)
	res3, err := mgr.AllowSiteFirewall(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("AllowSiteFirewall failed: %v", err)
	}
	if !reflect.DeepEqual(res3.AllowedPorts, []int{9443}) || !reflect.DeepEqual(res3.SkippedPorts, []int{80}) {
		t.Fatalf("unexpected AllowSiteFirewall result: %+v", res3)
	}
}
