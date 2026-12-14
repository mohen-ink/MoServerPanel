package api

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"

	"github.com/mohen-ink/MoServerPanel/internal/acme"
	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/fleet"
	"github.com/mohen-ink/MoServerPanel/internal/jobs"
	"github.com/mohen-ink/MoServerPanel/internal/nginx"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
	"github.com/mohen-ink/MoServerPanel/internal/updater"
	"github.com/mohen-ink/MoServerPanel/web"
)

type Server struct {
	baseCtx  context.Context
	cancel   context.CancelFunc
	jobs     *jobs.Manager
	hub      *fleet.Hub
	version  string
	store    *config.Store
	authMgr  *auth.Manager
	sys      *sysinfo.Collector
	fwMgr    *firewall.Manager
	nginxMgr *nginx.Manager
	acmeMgr  *acme.Manager
	PlatformServices
	secMgr  *security.Manager
	updater *updater.Manager
	mux     *http.ServeMux

	terminalMu sync.Mutex
	terminals  map[*http.Request]context.CancelFunc
}

func NewServer(
	version string,
	store *config.Store,
	authMgr *auth.Manager,
	sys *sysinfo.Collector,
	fwMgr *firewall.Manager,
	nginxMgr *nginx.Manager,
	acmeMgr *acme.Manager,
	platform PlatformServices,
	secMgr *security.Manager,
	updaterMgr *updater.Manager,
) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		baseCtx:          ctx,
		cancel:           cancel,
		jobs:             jobs.NewManager(ctx),
		hub:              fleet.NewHub(store),
		version:          version,
		store:            store,
		authMgr:          authMgr,
		sys:              sys,
		fwMgr:            fwMgr,
		nginxMgr:         nginxMgr,
		acmeMgr:          acmeMgr,
		PlatformServices: platform,
		secMgr:           secMgr,
		updater:          updaterMgr,
		mux:              http.NewServeMux(),
		terminals:        make(map[*http.Request]context.CancelFunc),
	}
	s.registerRoutes()
	return s
}

// Shutdown cancels service-owned tasks, including work started via Fleet.
func (s *Server) Shutdown() { s.cancel() }

func (s *Server) Handler() http.Handler {
	// ServeMux redirects literal ".." before matching the proxy route.
	rejectTraversal := s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusForbidden, "该路径不允许通过 Fleet 访问")
	}))
	return s.recoverMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/nodes/") && path.Clean(r.URL.Path) != r.URL.Path && s.store.GetConfig().Fleet.Mode == "hub" {
			rejectTraversal.ServeHTTP(w, r)
			return
		}
		s.mux.ServeHTTP(w, r)
	}))
}

func (s *Server) registerRoutes() {
	s.registerFleetRoutes()
	s.mux.Handle("GET /api/jobs", s.requireAuth(http.HandlerFunc(s.listJobs)))
	s.mux.Handle("GET /api/jobs/{id}", s.requireAuth(http.HandlerFunc(s.getJob)))
	s.mux.Handle("POST /api/jobs/{id}/cancel", s.requireAuth(http.HandlerFunc(s.cancelJob)))
	s.mux.HandleFunc("GET /api/system/capabilities", s.handleCapabilities)
	// Auth (public)
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/auth/setup", s.handleAuthSetup)
	s.mux.HandleFunc("POST /api/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("POST /api/auth/logout", s.handleAuthLogout)

	// Auth & Security (protected)
	s.mux.Handle("POST /api/auth/change-password", s.requireAuth(http.HandlerFunc(s.handleChangePassword)))

	// Dashboard & Settings
	s.mux.Handle("GET /api/dashboard", s.requireAuth(http.HandlerFunc(s.handleDashboard)))
	s.mux.Handle("GET /api/settings", s.requireAuth(http.HandlerFunc(s.handleGetSettings)))
	s.mux.Handle("PUT /api/settings", s.requireAuth(http.HandlerFunc(s.handleUpdateSettings)))
	s.mux.Handle("PUT /api/settings/proxy", s.requireAuth(http.HandlerFunc(s.handleUpdateProxySettings)))

	// Self-update (GitHub Releases)
	s.mux.Handle("GET /api/update/check", s.requireAuth(http.HandlerFunc(s.handleUpdateCheck)))
	s.mux.Handle("GET /api/update/status", s.requireAuth(http.HandlerFunc(s.handleUpdateStatus)))
	if updater.CanApply() {
		s.mux.Handle("POST /api/update/apply", s.requireAuth(http.HandlerFunc(s.handleUpdateApply)))
	}

	// Firewall
	registerFirewall := func(pattern string, handler http.HandlerFunc) {
		s.mux.Handle(pattern, s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !platformFeatures().Firewall {
				writeError(w, 404, "当前系统没有可管理的防火墙")
				return
			}
			handler(w, r)
		})))
	}
	s.registerPlatformRoutes(registerFirewall)
	registerFirewall("POST /api/nginx/sites/{id}/allow-firewall", s.handleAllowNginxSiteFirewall)
	registerFirewall("GET /api/firewall/rules", s.handleListFirewallRules)
	registerFirewall("POST /api/firewall/rules", s.handleCreateFirewallRule)
	registerFirewall("PUT /api/firewall/rules/{id}", s.handleUpdateFirewallRule)
	registerFirewall("POST /api/firewall/rules/{id}/toggle", s.handleToggleFirewallRule)
	registerFirewall("DELETE /api/firewall/rules/{id}", s.handleDeleteFirewallRule)
	registerFirewall("GET /api/firewall/ports", s.handleListListeningPorts)
	registerFirewall("GET /api/firewall/system-rules", s.handleListSystemFirewallRules)

	// Nginx
	s.mux.Handle("GET /api/nginx/status", s.requireAuth(http.HandlerFunc(s.handleNginxStatus)))
	s.mux.Handle("POST /api/nginx/start", s.requireAuth(http.HandlerFunc(s.handleNginxStart)))
	s.mux.Handle("POST /api/nginx/stop", s.requireAuth(http.HandlerFunc(s.handleNginxStop)))
	s.mux.Handle("POST /api/nginx/restart", s.requireAuth(http.HandlerFunc(s.handleNginxRestart)))
	s.mux.Handle("POST /api/nginx/reload", s.requireAuth(http.HandlerFunc(s.handleNginxReload)))
	s.mux.Handle("POST /api/nginx/test", s.requireAuth(http.HandlerFunc(s.handleNginxTest)))
	s.mux.Handle("PUT /api/nginx/settings", s.requireAuth(http.HandlerFunc(s.handleNginxSettings)))
	s.mux.Handle("GET /api/nginx/logs", s.requireAuth(http.HandlerFunc(s.handleNginxLogs)))
	s.mux.Handle("GET /api/nginx/sites", s.requireAuth(http.HandlerFunc(s.handleListNginxSites)))
	s.mux.Handle("POST /api/nginx/sites", s.requireAuth(http.HandlerFunc(s.handleCreateNginxSite)))
	s.mux.Handle("PUT /api/nginx/sites/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateNginxSite)))
	s.mux.Handle("DELETE /api/nginx/sites/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteNginxSite)))
	s.mux.Handle("GET /api/nginx/sites/{id}/preview", s.requireAuth(http.HandlerFunc(s.handlePreviewNginxSite)))

	// Certificates & ACME & DNS Accounts
	s.mux.Handle("GET /api/certs", s.requireAuth(http.HandlerFunc(s.handleListCerts)))
	s.mux.Handle("POST /api/certs/manual", s.requireAuth(http.HandlerFunc(s.handleUploadManualCert)))
	s.mux.Handle("POST /api/certs/acme", s.requireAuth(http.HandlerFunc(s.handleIssueACMECert)))
	s.mux.Handle("POST /api/certs/acme/async", s.requireAuth(http.HandlerFunc(s.handleIssueACMECertAsync)))
	s.mux.Handle("PUT /api/certs/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateCert)))
	s.mux.Handle("POST /api/certs/{id}/renew", s.requireAuth(http.HandlerFunc(s.handleRenewCert)))
	s.mux.Handle("POST /api/certs/{id}/renew/async", s.requireAuth(http.HandlerFunc(s.handleRenewCertAsync)))
	s.mux.Handle("DELETE /api/certs/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteCert)))
	s.mux.Handle("GET /api/dns-accounts", s.requireAuth(http.HandlerFunc(s.handleListDNSAccounts)))
	s.mux.Handle("POST /api/dns-accounts", s.requireAuth(http.HandlerFunc(s.handleCreateDNSAccount)))
	s.mux.Handle("PUT /api/dns-accounts/{id}", s.requireAuth(http.HandlerFunc(s.handleUpdateDNSAccount)))
	s.mux.Handle("DELETE /api/dns-accounts/{id}", s.requireAuth(http.HandlerFunc(s.handleDeleteDNSAccount)))

	// Web Terminal
	if platformFeatures().WebTerminal {
		s.mux.Handle("GET /api/terminal/ws", s.requireAuth(http.HandlerFunc(s.handleTerminalWS)))
	}

	// Embedded SPA static files
	s.mux.Handle("/", s.spaHandler())
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := r.Context().Value(fleetPrincipalKey{}).(fleetPrincipal); ok && p.HubID != "" && p.NodeID != "" {
			next.ServeHTTP(w, r)
			return
		}
		if !s.authMgr.IsInitialized() {
			writeError(w, http.StatusForbidden, "面板尚未初始化")
			return
		}
		if _, err := s.authMgr.VerifyRequest(r); err != nil {
			writeError(w, http.StatusUnauthorized, "未登录或登录已过期")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				log.Printf("[http] panic on %s %s: %v", r.Method, r.URL.Path, rec)
				writeError(w, http.StatusInternalServerError, "服务器内部错误")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) spaHandler() http.Handler {
	dist, err := web.DistFS()
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "Frontend assets not embedded", http.StatusNotFound)
		})
	}
	fileServer := http.FileServer(http.FS(dist))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never return the SPA for a missing installer or an unsupported method.
		if strings.HasPrefix(r.URL.Path, "/fleet/") {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, http.StatusNotFound, "API 路径不存在")
			return
		}
		cleanPath := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if cleanPath == "" || cleanPath == "." {
			cleanPath = "index.html"
		}
		if f, err := dist.Open(cleanPath); err == nil {
			_ = f.Close()
			fileServer.ServeHTTP(w, r)
			return
		}
		// SPA fallback to index.html
		indexBytes, err := fs.ReadFile(dist, "index.html")
		if err != nil {
			http.Error(w, "Frontend not built yet. Run scripts/build.ps1.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexBytes)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)) // 4MB max JSON body
	if err != nil {
		return err
	}
	return json.Unmarshal(body, dst)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
