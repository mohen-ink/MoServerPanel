//go:build windows

package nginx

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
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

func TestStaticSiteValidation(t *testing.T) {
	m := &Manager{}
	root := t.TempDir()
	input := SiteInput{Name: "example", Type: "static", RootDir: root + `\assets\..`, Upstream: "ignored"}
	got, err := m.validateSiteInput(input)
	if err != nil || got.RootDir != root || got.Upstream != "" || !reflect.DeepEqual(got.IndexFiles, []string{"index.html", "index.htm"}) {
		t.Fatalf("static defaults: %+v, %v", got, err)
	}
	for _, bad := range []SiteInput{
		{Name: "example", Type: "unknown", Upstream: "http://localhost"},
		{Name: "example\n", Upstream: "http://localhost"},
		{Name: "a\rb", Type: "static", RootDir: root},
		{Name: "example", Type: "static"},
		{Name: "example", Type: "static", RootDir: "relative"},
		{Name: "example", RootDir: root},
	} {
		if _, err := m.validateSiteInput(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	for _, char := range "\r\n\t\x00\x7f;{}'\"$" {
		bad := input
		bad.RootDir = root + string(char)
		if _, err := m.validateSiteInput(bad); err == nil {
			t.Errorf("accepted root %q", bad.RootDir)
		}
	}
	for _, bad := range []string{"", ".", "..", "a..b", "a/b", `a\b`, "x y", "a\t", "x\n", "x\x00", "x;return", "{", "}", "'", `"`, "$uri", "#comment"} {
		input.IndexFiles = []string{"index.html", bad}
		if _, err := m.validateSiteInput(input); err == nil {
			t.Errorf("accepted index %q", bad)
		}
	}
}

func TestEmbeddedNginxStaticSite(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(store)
	root := filepath.Join(t.TempDir(), "public files")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"home.html": "app", "asset.txt": "asset", ".env": "private"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "backend")
	}))
	defer backend.Close()
	input := SiteInput{Name: "app", Enabled: true, Type: "static", RootDir: root, ListenPort: getFreePort(t),
		IndexFiles: []string{"home.html"}, SPAFallback: true, CustomConfig: "location /api/ { proxy_pass " + backend.URL + "; }"}
	site, err := m.CreateSite(input)
	if err != nil {
		t.Fatal(err)
	}
	legacy := SiteInput{Name: "renamed", ListenPort: site.ListenPort, Enabled: true, Upstream: backend.URL, CustomConfig: input.CustomConfig}
	updated, err := m.UpdateSite(site.ID, legacy)
	if err != nil || updated.Type != "static" || updated.RootDir != root || updated.Upstream != "" || !updated.SPAFallback || !reflect.DeepEqual(updated.IndexFiles, input.IndexFiles) {
		t.Fatalf("legacy update lost static settings: %+v, %v", updated, err)
	}
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	client := &http.Client{Timeout: 5 * time.Second}
	check := func(path string, status int, want string) {
		t.Helper()
		resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d%s", site.ListenPort, path))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status || (want != "" && string(body) != want) {
			t.Fatalf("%s: %d %q, %v", path, resp.StatusCode, body, err)
		}
	}
	check("/", 200, "app")
	check("/asset.txt", 200, "asset")
	check("/profile/edit", 200, "app")
	check("/.env", 404, "")
	check("/api/status", 200, "backend")
	if err := os.Remove(filepath.Join(root, "home.html")); err != nil {
		t.Fatal(err)
	}
	check("/missing", 404, "")
	legacy.Type = "proxy"
	updated, err = m.UpdateSite(site.ID, legacy)
	if err != nil || updated.Type != "proxy" || updated.RootDir != "" || updated.IndexFiles != nil || updated.SPAFallback {
		t.Fatalf("switch to proxy: %+v, %v", updated, err)
	}
}

func TestSyncPreservesLastConfigOnRenderError(t *testing.T) {
	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(store)
	if err := os.MkdirAll(m.ConfDir(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveProxies(func([]config.ProxySite) ([]config.ProxySite, error) {
		return []config.ProxySite{{ID: "broken", Enabled: true, SSL: true, CertID: "missing"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.ConfDir(), "broken.conf")
	old := "# Site: previous (ID: broken)\n"
	if err := os.WriteFile(path, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	if err := m.syncAllSitesLocked(); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != old {
		t.Fatalf("lost previous config: %q, %v", data, err)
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
		{"https default port force redirect", config.ProxySite{ListenPort: 0, SSL: true, ForceHTTPS: true}, []int{443, 80}},
		{"https custom port same-port redirect", config.ProxySite{ListenPort: 8444, SSL: true, ForceHTTPS: true}, []int{8444}},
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

	// Create disabled standard 443 HTTPS + ForceHTTPS site so nginx -t doesn't require real PEM while testing port 80 linkage & dedup
	site, fwRes, err := mgr.CreateSiteWithResult(context.Background(), SiteInput{
		Name:              "SSL App",
		Enabled:           false,
		Domains:           []string{"app.example.com"},
		ListenPort:        443,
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
	if !reflect.DeepEqual(fwRes.RequiredPorts, []int{443, 80}) {
		t.Fatalf("RequiredPorts = %v, want [443 80]", fwRes.RequiredPorts)
	}
	if !reflect.DeepEqual(fwRes.AllowedPorts, []int{443}) {
		t.Fatalf("AllowedPorts = %v, want [443]", fwRes.AllowedPorts)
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

	// Update to a non-443 HTTPS port where firewall fails -> site only needs 9443 (no port 80) and firewall error reported cleanly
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
	if fwRes2 == nil || !reflect.DeepEqual(fwRes2.RequiredPorts, []int{9443}) || !reflect.DeepEqual(fwRes2.MissingPorts, []int{9443}) || !strings.Contains(fwRes2.Error, "管理员权限") {
		t.Fatalf("unexpected firewall result on failure: %+v", fwRes2)
	}

	items2 := mgr.ListSitesWithFirewall()
	if items2[0].FirewallAllowed || !reflect.DeepEqual(items2[0].FirewallPorts, []int{9443}) || !reflect.DeepEqual(items2[0].FirewallMissing, []int{9443}) {
		t.Fatalf("expected missing port 9443 in site list, got: %+v", items2[0])
	}

	// Clear error and run AllowSiteFirewall -> allows only 9443 (port 80 not required)
	delete(fw.failForPort, 9443)
	res3, err := mgr.AllowSiteFirewall(context.Background(), site.ID)
	if err != nil {
		t.Fatalf("AllowSiteFirewall failed: %v", err)
	}
	if !reflect.DeepEqual(res3.AllowedPorts, []int{9443}) || len(res3.SkippedPorts) != 0 {
		t.Fatalf("unexpected AllowSiteFirewall result: %+v", res3)
	}
}

func writeSelfSignedCert(t *testing.T, dir string) (string, string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	certPath := filepath.Join(dir, "fullchain.pem")
	keyPath := filepath.Join(dir, "privkey.pem")
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	return certPath, keyPath
}

func TestEmbeddedNginxSamePortHTTPToHTTPSRedirect(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "proxied:%s?%s", r.URL.Path, r.URL.RawQuery)
	}))
	defer backend.Close()

	store, err := config.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	certPath, keyPath := writeSelfSignedCert(t, t.TempDir())
	if err := store.SaveCerts(func(_ []config.Certificate) ([]config.Certificate, error) {
		return []config.Certificate{{
			ID:       "self-cert",
			Name:     "localhost",
			Domains:  []string{"localhost", "127.0.0.1"},
			CertPath: certPath,
			KeyPath:  keyPath,
		}}, nil
	}); err != nil {
		t.Fatal(err)
	}

	mgr := NewManager(store)
	if err := mgr.EnsureReady(); err != nil {
		t.Fatalf("EnsureReady failed: %v", err)
	}

	proxyPort := getFreePort(t)
	if _, err := mgr.CreateSite(SiteInput{
		Name:          "HTTPS Same Port Redirect",
		Enabled:       true,
		Domains:       []string{"127.0.0.1", "localhost"},
		ListenPort:    proxyPort,
		Upstream:      backend.URL,
		SSL:           true,
		CertID:        "self-cert",
		ForceHTTPS:    true,
		WebSocket:     true,
		RealIPHeaders: true,
	}); err != nil {
		t.Fatalf("CreateSite failed: %v", err)
	}

	if err := mgr.Start(); err != nil {
		t.Fatalf("Nginx Start failed: %v", err)
	}
	defer func() {
		_ = mgr.Stop()
	}()

	// 1. Plain HTTP to the HTTPS port should 301-redirect to https:// on the same port
	noRedirectClient := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	httpURL := fmt.Sprintf("http://127.0.0.1:%d/panel/login?next=1", proxyPort)
	var resp *http.Response
	deadline := time.Now().Add(8 * time.Second)
	for {
		resp, err = noRedirectClient.Get(httpURL)
		if err == nil || time.Now().After(deadline) {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("plain HTTP GET to HTTPS port failed: %v", err)
	}
	resp.Body.Close()

	wantLocation := fmt.Sprintf("https://127.0.0.1:%d/panel/login?next=1", proxyPort)
	if resp.StatusCode != http.StatusMovedPermanently {
		t.Fatalf("expected 301 redirect for plain HTTP on HTTPS port, got %d (Location=%q)", resp.StatusCode, resp.Header.Get("Location"))
	}
	if got := resp.Header.Get("Location"); got != wantLocation {
		t.Fatalf("Location = %q, want %q", got, wantLocation)
	}

	// 2. Following to HTTPS on the same port should reach the proxied backend
	tlsClient := &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		},
	}
	resp2, err := tlsClient.Get(wantLocation)
	if err != nil {
		t.Fatalf("HTTPS GET failed: %v", err)
	}
	body2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK || string(body2) != "proxied:/panel/login?next=1" {
		t.Fatalf("unexpected HTTPS proxied response: status=%d body=%q", resp2.StatusCode, string(body2))
	}
}
