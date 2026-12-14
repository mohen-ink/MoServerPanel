//go:build linux

package api

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/docker"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/native"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

type PlatformServices struct {
	dockerMgr *docker.Manager
}

func (PlatformServices) sshStatus() any    { return nil }
func (PlatformServices) embeddedPort() int { return 0 }

func defaultListenAddr() string { return "127.0.0.1" }
func platformFeatures() features {
	return features{
		Docker:              true,
		Firewall:            firewall.CanManageSystemFirewall(),
		IntrusionProtection: true,
		Fail2Ban:            fail2banInstalled(),
		WebTerminal:         sysinfo.IsElevated(),
		Nginx:               true,
		NginxStatic:         true,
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
			jailProbe.managed = security.HasPanelJail(ctx)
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

func (s *Server) registerPlatformRoutes(registerFirewall func(string, http.HandlerFunc)) {
	s.dockerMgr = docker.NewManager(s.baseCtx)
	s.registerDockerRoutes()
	registerFirewall("PUT /api/firewall/system-rules/{id}", s.handleSystemRule)
	registerFirewall("DELETE /api/firewall/system-rules/{id}", s.handleSystemRule)
	s.mux.Handle("POST /api/nginx/install", s.requireAuth(http.HandlerFunc(s.handleInstallNginx)))
	s.mux.Handle("POST /api/system/fail2ban/install", s.requireAuth(http.HandlerFunc(s.handleInstallFail2Ban)))
	s.mux.Handle("GET /api/system/fail2ban", s.requireAuth(http.HandlerFunc(s.handleFail2BanStatus)))
	s.mux.Handle("GET /api/system/fail2ban/bans", s.requireAuth(http.HandlerFunc(s.handleFail2BanBans)))
	s.mux.Handle("GET /api/system/fail2ban/events", s.requireAuth(http.HandlerFunc(s.handleFail2BanEvents)))
	s.mux.Handle("POST /api/system/fail2ban/ban", s.requireAuth(http.HandlerFunc(s.handleFail2BanBan)))
	s.mux.Handle("POST /api/system/fail2ban/unban", s.requireAuth(http.HandlerFunc(s.handleFail2BanUnban)))
	s.mux.Handle("POST /api/system/fail2ban/unban-all", s.requireAuth(http.HandlerFunc(s.handleFail2BanUnbanAll)))
	s.mux.Handle("POST /api/system/fail2ban/whitelist", s.requireAuth(http.HandlerFunc(s.handleFail2BanWhitelist)))
	s.mux.Handle("DELETE /api/system/fail2ban/whitelist", s.requireAuth(http.HandlerFunc(s.handleFail2BanWhitelist)))
	s.mux.Handle("PUT /api/system/fail2ban/policy", s.requireAuth(http.HandlerFunc(s.handleJailPolicy)))
	s.mux.Handle("GET /api/security/bans", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.writeBans(w, "panel")
	})))
	s.mux.Handle("DELETE /api/security/bans/{id}", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, ban := range s.secMgr.ListBans("panel") {
			if ban.ID == r.PathValue("id") {
				s.handleDeleteBanByID(w, r)
				return
			}
		}
		writeError(w, http.StatusNotFound, "面板限流记录不存在")
	})))
}

func (s *Server) securitySummary() any { return nil }

func (s *Server) handleSystemRule(w http.ResponseWriter, r *http.Request) {
	op := firewall.SystemChange{ID: r.PathValue("id")}
	if r.Method == http.MethodPut {
		var next firewall.RuleInput
		if decodeJSON(r, &next) != nil {
			writeError(w, 400, "规则格式错误")
			return
		}
		op.Next = &next
	}
	if err := firewall.ChangeSystemRule(r.Context(), op); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleInstallNginx(w http.ResponseWriter, r *http.Request) {
	if !s.nginxMgr.Available() {
		if err := native.InstallNginx(r.Context()); err != nil {
			writeError(w, 500, err.Error())
			return
		}
	}
	if err := s.nginxMgr.Start(); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	s.handleNginxStatus(w, r)
}

func (s *Server) handleInstallFail2Ban(w http.ResponseWriter, r *http.Request) {
	if err := native.InstallFail2Ban(r.Context()); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	security.InvalidateLinuxFail2BanCache()
	jailProbe.Lock()
	jailProbe.checked = time.Time{}
	jailProbe.Unlock()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleJailPolicy(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Policy security.JailPolicy `json:"policy"`
	}
	if decodeJSON(r, &request) != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if !request.Policy.SSH {
		request.Policy.Port = s.secMgr.PanelPort()
	}
	if err := security.ConfigureJail(r.Context(), request.Policy); err != nil {
		writeError(w, 400, err.Error())
		return
	}
	if !request.Policy.SSH && request.Policy.Enabled {
		if err := s.store.UpdateConfig(func(c *config.PanelConfig) error {
			c.Security.Panel.BanDurationSeconds = request.Policy.Ban
			return nil
		}); err != nil {
			writeError(w, 500, "fail2ban 已生效，面板登录封禁时长保存失败："+err.Error())
			return
		}
	}
	jailProbe.Lock()
	jailProbe.checked = time.Time{}
	jailProbe.Unlock()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleFail2BanStatus(w http.ResponseWriter, r *http.Request) {
	status := security.LinuxFail2BanStatusCached(r.Context())
	if r.URL.Query().Get("summary") == "1" {
		status = security.Fail2BanStatusSummary(status)
	}
	if addr, ip, ok := security.NormalizeIP(clientIP(r)); ok && !security.IsLoopbackOrUnspecified(addr) {
		status.ClientIP = ip
	}
	if status.Policy.Port == 0 {
		status.Policy = security.JailPolicy{Enabled: status.Managed, Port: s.secMgr.PanelPort(), Find: 300, Retry: 5, Ban: 0}
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleFail2BanBans(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	pageSize, _ := strconv.Atoi(q.Get("pageSize"))
	status := security.LinuxFail2BanStatusCached(r.Context())
	result := security.FilterAndPaginateFail2BanBans(
		status,
		s.secMgr.ListBans("panel"),
		page,
		pageSize,
		q.Get("search"),
		q.Get("module"),
	)
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleFail2BanEvents(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	status := security.LinuxFail2BanStatusCached(r.Context())
	banned := make(map[string]bool)
	totalFailed, active, permanent := 0, 0, 0
	for _, jail := range status.JailItems {
		totalFailed += jail.TotalFailed
		active += jail.CurrentlyBanned
		for _, ban := range jail.Bans {
			banned[ban.IP] = true
			if ban.Permanent {
				permanent++
			}
		}
	}
	for _, ban := range s.secMgr.ListBans("panel") {
		banned[ban.IP] = true
		active++
		if ban.Permanent {
			permanent++
		}
	}
	result := security.LinuxSecurityEvents(r.Context(), limit, banned, totalFailed)
	result.Stats.ActiveBans = active
	result.Stats.PermanentBans = permanent
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleFail2BanBan(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Jail string `json:"jail"`
		IP   string `json:"ip"`
	}
	if decodeJSON(r, &request) != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if err := security.BanLinuxFail2BanIP(r.Context(), request.Jail, request.IP); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFail2BanUnban(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Jail string `json:"jail"`
		IP   string `json:"ip"`
	}
	if decodeJSON(r, &request) != nil || request.Jail == "" {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	if err := security.UnbanLinuxFail2BanIP(r.Context(), request.Jail, request.IP); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleFail2BanUnbanAll(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Jail string `json:"jail"`
	}
	if r.ContentLength != 0 && decodeJSON(r, &request) != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	removed, err := security.UnbanAllLinuxFail2Ban(r.Context(), request.Jail)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if request.Jail == "" {
		for _, ban := range s.secMgr.ListBans("panel") {
			if err := s.secMgr.UnbanTarget("panel", ban.Target); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			removed++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": removed})
}

func (s *Server) handleFail2BanWhitelist(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Target string `json:"target"`
	}
	if decodeJSON(r, &request) != nil {
		writeError(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	add := r.Method == http.MethodPost
	unbanned, err := security.UpdateLinuxFail2BanWhitelist(r.Context(), request.Target, add)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !add {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if target, cidr, err := security.NormalizeTarget(request.Target); err == nil && !cidr {
		for _, ban := range s.secMgr.ListBans("panel") {
			if ban.Target == target {
				if err := s.secMgr.UnbanTarget("panel", target); err != nil {
					writeError(w, http.StatusInternalServerError, err.Error())
					return
				}
				unbanned++
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "unbanned": unbanned})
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
