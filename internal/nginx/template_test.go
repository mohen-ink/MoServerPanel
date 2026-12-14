package nginx

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func TestRenderStaticSite(t *testing.T) {
	root := filepath.Join(t.TempDir(), "public files")
	site := config.ProxySite{Name: "frontend", Type: "static", RootDir: root, ClientMaxBodySize: "8m"}
	render := func(want ...string) string {
		t.Helper()
		out, err := RenderSiteConfig(site, &config.Certificate{CertPath: "cert.pem", KeyPath: "key.pem"}, "/challenge")
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range want {
			if !strings.Contains(out, part) {
				t.Errorf("missing %q in:\n%s", part, out)
			}
		}
		return out
	}
	out := render(
		`root "`+filepath.ToSlash(root)+`";`, "index index.html index.htm;",
		"client_max_body_size 8m;", "try_files $uri $uri/ =404;",
		"location ~ /\\.(?!well-known).* {\n        return 404;",
		"location ^~ /.well-known/acme-challenge/", `root "/challenge";`,
	)
	if strings.Contains(out, "proxy_") {
		t.Fatalf("unexpected proxy directives:\n%s", out)
	}

	site.SPAFallback, site.SSL, site.ForceHTTPS = true, true, true
	site.IndexFiles = []string{"home.html", "index.html"}
	site.CustomConfig = "location /api/ { proxy_pass http://127.0.0.1:3000; }"
	render("listen 80;", "listen 443 ssl;", "return 301 https://$host$request_uri;",
		"location ^~ /.well-known/acme-challenge/", "index home.html index.html;",
		"try_files $uri $uri/ /home.html =404;\n    }\n\n    # Custom directives\n    "+site.CustomConfig)
	site.ListenPort = 8443
	out = render("error_page 497 =301 https://$host:8443$request_uri;")
	if strings.Contains(out, "listen 80;") {
		t.Fatal("non-standard HTTPS port should not bind 80")
	}
}

func TestLegacyProxyRendersIdentically(t *testing.T) {
	site := config.ProxySite{Name: "legacy", Upstream: "http://localhost:3000", WebSocket: true, RealIPHeaders: true}
	legacy, err := RenderSiteConfig(site, nil, "/challenge")
	if err != nil {
		t.Fatal(err)
	}
	site.Type = "proxy"
	explicit, err := RenderSiteConfig(site, nil, "/challenge")
	if err != nil || legacy != explicit || !strings.Contains(legacy, "proxy_pass "+site.Upstream+";") || strings.Contains(legacy, "try_files") {
		t.Fatalf("legacy proxy changed: %v\n%s\n%s", err, legacy, explicit)
	}
}

func TestRenderSiteConfig(t *testing.T) {
	site := config.ProxySite{
		ID:                "abc123",
		Name:              "My App",
		Enabled:           true,
		Domains:           []string{"app.example.com", "www.example.com"},
		ListenPort:        443,
		Upstream:          "http://127.0.0.1:3000",
		SSL:               true,
		CertID:            "cert1",
		ForceHTTPS:        true,
		WebSocket:         true,
		RealIPHeaders:     true,
		ClientMaxBodySize: "100m",
		CustomConfig:      "add_header X-Test 1;",
	}
	cert := &config.Certificate{
		ID:       "cert1",
		CertPath: `C:\panel\data\certs\cert1\fullchain.pem`,
		KeyPath:  `C:\panel\data\certs\cert1\privkey.pem`,
	}

	out, err := RenderSiteConfig(site, cert, `C:\panel\data\acme-webroot`)
	if err != nil {
		t.Fatalf("RenderSiteConfig failed: %v", err)
	}

	expects := []string{
		"listen 80;",
		"return 301 https://$host$request_uri;",
		"listen 443 ssl;",
		"error_page 497 =301 https://$host$request_uri;",
		"server_name app.example.com www.example.com;",
		`ssl_certificate     "C:/panel/data/certs/cert1/fullchain.pem";`,
		`ssl_certificate_key "C:/panel/data/certs/cert1/privkey.pem";`,
		`root "C:/panel/data/acme-webroot";`,
		"proxy_pass http://127.0.0.1:3000;",
		"proxy_set_header Upgrade $http_upgrade;",
		"client_max_body_size 100m;",
		"add_header X-Test 1;",
	}
	for _, exp := range expects {
		if !strings.Contains(out, exp) {
			t.Errorf("rendered config missing %q\n---CONFIG---\n%s", exp, out)
		}
	}
}

func TestRenderSiteConfigCustomPortSamePortRedirect(t *testing.T) {
	cert := &config.Certificate{
		ID:       "cert1",
		CertPath: `C:\panel\data\certs\cert1\fullchain.pem`,
		KeyPath:  `C:\panel\data\certs\cert1\privkey.pem`,
	}

	site := config.ProxySite{
		ID:         "site8444",
		Name:       "MoPanel",
		Enabled:    true,
		Domains:    []string{"panel.example.com"},
		ListenPort: 8444,
		Upstream:   "http://127.0.0.1:8900",
		SSL:        true,
		CertID:     "cert1",
		ForceHTTPS: true,
	}

	out, err := RenderSiteConfig(site, cert, `C:\panel\data\acme-webroot`)
	if err != nil {
		t.Fatalf("RenderSiteConfig failed: %v", err)
	}
	if strings.Contains(out, "listen 80;") {
		t.Errorf("non-443 HTTPS site should not listen on port 80:\n%s", out)
	}
	for _, exp := range []string{
		"listen 8444 ssl;",
		"error_page 497 =301 https://$host:8444$request_uri;",
	} {
		if !strings.Contains(out, exp) {
			t.Errorf("rendered config missing %q\n---CONFIG---\n%s", exp, out)
		}
	}

	// Disabling ForceHTTPS should omit error_page 497 as well
	site.ForceHTTPS = false
	outNoForce, err := RenderSiteConfig(site, cert, `C:\panel\data\acme-webroot`)
	if err != nil {
		t.Fatalf("RenderSiteConfig (ForceHTTPS=false) failed: %v", err)
	}
	if strings.Contains(outNoForce, "error_page 497") || strings.Contains(outNoForce, "listen 80;") {
		t.Errorf("expected no redirect directives when ForceHTTPS=false:\n%s", outNoForce)
	}

	// Custom error_page 497 directive should not be duplicated
	site.ForceHTTPS = true
	site.CustomConfig = "error_page 497 =308 https://$host:$server_port$request_uri;"
	outCustom, err := RenderSiteConfig(site, cert, `C:\panel\data\acme-webroot`)
	if err != nil {
		t.Fatalf("RenderSiteConfig (custom 497) failed: %v", err)
	}
	if strings.Count(outCustom, "error_page 497") != 1 || !strings.Contains(outCustom, "=308") {
		t.Errorf("expected custom error_page 497 to be preserved without duplication:\n%s", outCustom)
	}
}
