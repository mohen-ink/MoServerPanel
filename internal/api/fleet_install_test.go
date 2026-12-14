package api

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

func TestFleetInstallScripts(t *testing.T) {
	s := fleetServer(t, "test")
	handler := s.Handler()
	for _, mode := range []string{"standalone", "hub", "standalone"} {
		if err := s.Hub().Configure(mode, ""); err != nil {
			t.Fatal(err)
		}
		for path, required := range map[string][]string{
			"/fleet/install.sh":  {"--hub", "--token", "--name", "--managed-only", "--gh-proxy", "--data-dir", "--reinstall", "sha256sum -c", "linux-$arch", "is-active"},
			"/fleet/install.ps1": {"function Install-MoAgent", "$Hub", "$Token", "$Name", "$ManagedOnly", "$GhProxy", "$DataDir", "$InstallDir", "Get-FileHash -Algorithm SHA256", "$LASTEXITCODE"},
		} {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if mode != "hub" {
				if rec.Code != http.StatusNotFound {
					t.Errorf("%s: got %d outside hub mode", path, rec.Code)
				}
				continue
			}
			if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%s: %d %v", path, rec.Code, rec.Header())
			}
			post := httptest.NewRecorder()
			handler.ServeHTTP(post, httptest.NewRequest(http.MethodPost, path, nil))
			if post.Code < 400 {
				t.Errorf("POST %s: got %d", path, post.Code)
			}
			body := rec.Body.String()
			if strings.HasPrefix(body, "\ufeff") {
				t.Errorf("%s must not start with UTF-8 BOM", path)
			}
			for _, want := range append(required, "--help", "SHA256SUMS.txt", "service install", "service restart") {
				if !strings.Contains(body, want) {
					t.Errorf("%s missing %q", path, want)
				}
			}
			join := strings.Index(body, " fleet join ")
			if join < 0 || join < strings.Index(body, "SHA256SUMS.txt") || strings.Contains(body[:join], " service ") {
				t.Errorf("%s must join after verification and before starting the service", path)
			}
			if bash, err := exec.LookPath("bash"); err == nil && strings.HasSuffix(path, ".sh") {
				cmd := exec.Command(bash, "-n")
				cmd.Stdin = strings.NewReader(body)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Errorf("bash -n: %v: %s", err, out)
				}
			}
			if ps, err := exec.LookPath("powershell"); err == nil && strings.HasSuffix(path, ".ps1") {
				cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command",
					`[Console]::InputEncoding = [Text.Encoding]::UTF8; $ErrorActionPreference = 'Stop'; $code = [Console]::In.ReadToEnd(); Invoke-Expression $code; if (-not (Get-Command Install-MoAgent -CommandType Function -ErrorAction SilentlyContinue)) { throw 'Install-MoAgent not defined' }`)
				cmd.Stdin = strings.NewReader(body)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Errorf("PowerShell iex: %v: %s", err, out)
				}
			}
		}
	}
}
