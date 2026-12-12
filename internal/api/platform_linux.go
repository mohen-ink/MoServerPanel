//go:build linux

package api

import (
	"context"
	"crypto/subtle"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/security"
)

type PlatformServices struct{}

func (PlatformServices) sshStatus() any    { return nil }
func (PlatformServices) embeddedPort() int { return 0 }

func defaultListenAddr() string { return "127.0.0.1" }
func platformFeatures() features {
	backend := firewall.DetectLinuxBackend()
	return features{
		Firewall:            backend.Writable,
		IntrusionProtection: true,
		Fail2Ban:            fail2banInstalled(),
		Nginx:               true,
		Certificates:        true,
	}
}

var jailProbe struct {
	sync.Mutex
	checked time.Time
	managed bool
}

func platformCapabilityDetails() (string, bool, string) {
	backend := firewall.DetectLinuxBackend()
	intrusionBackend := "MoServerPanel"
	if fail2banInstalled() {
		jailProbe.Lock()
		defer jailProbe.Unlock()
		if time.Since(jailProbe.checked) > time.Minute {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			jailProbe.managed = security.LinuxFail2BanStatus(ctx).Managed
			jailProbe.checked = time.Now()
		}
		if jailProbe.managed {
			intrusionBackend = "fail2ban"
		}
	}
	return backend.Name, backend.Active, intrusionBackend
}

func fail2banInstalled() bool {
	_, err := exec.LookPath("fail2ban-client")
	return err == nil
}

func (s *Server) registerPlatformRoutes() {
	s.mux.Handle("GET /api/system/fail2ban", s.requireAuth(http.HandlerFunc(s.handleFail2BanStatus)))
	s.mux.Handle("POST /api/system/fail2ban/unban", s.requireAuth(http.HandlerFunc(s.handleFail2BanUnban)))
	s.mux.Handle("PUT /api/system/fail2ban/policy", s.requireAuth(http.HandlerFunc(s.handleJailPolicy)))
	s.mux.Handle("GET /api/security/bans", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"items": s.secMgr.ListBans("panel")})
	})))
	s.mux.Handle("DELETE /api/security/bans/{id}", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, ban := range s.secMgr.ListBans("panel") {
			if ban.ID == r.PathValue("id") && ban.Namespace == "panel" {
				s.handleDeleteBanByID(w, r)
				return
			}
		}
		writeError(w, http.StatusNotFound, "面板限流记录不存在")
	})))
}

const requireSetupCode = true
const requireFirewallConfirmation = true

func (s *Server) validSetup(r *http.Request, code string) bool {
	if !net.ParseIP(clientIP(r)).IsLoopback() {
		return false
	}
	expected, err := os.ReadFile(filepath.Join(s.store.StoreDir(), "setup-code"))
	return err == nil && len(expected) >= 32 && subtle.ConstantTimeCompare([]byte(strings.TrimSpace(string(expected))), []byte(strings.TrimSpace(code))) == 1
}

func (s *Server) handleJailPolicy(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Policy  security.JailPolicy `json:"policy"`
		Confirm bool                `json:"confirm"`
	}
	if decodeJSON(r, &request) != nil || !request.Confirm {
		writeError(w, 400, "请明确确认面板 jail 策略变更")
		return
	}
	request.Policy.Port = s.secMgr.PanelPort()
	if err := security.ConfigureJail(r.Context(), request.Policy); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	jailProbe.Lock()
	jailProbe.checked = time.Time{}
	jailProbe.Unlock()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleFail2BanStatus(w http.ResponseWriter, r *http.Request) {
	status := security.LinuxFail2BanStatus(r.Context())
	if status.Policy.Port == 0 {
		status.Policy = security.JailPolicy{Port: s.secMgr.PanelPort(), Find: 300, Retry: 5, Ban: 3600}
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleFail2BanUnban(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Jail    string `json:"jail"`
		IP      string `json:"ip"`
		Confirm bool   `json:"confirm"`
	}
	if err := decodeJSON(r, &request); err != nil || !request.Confirm || request.Jail != "mo-server-panel" {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if err := security.UnbanLinuxFail2BanIP(r.Context(), request.IP); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func hostPlatform() (string, error) {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			return strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), "\""), nil
		}
	}
	return "Linux", nil
}
