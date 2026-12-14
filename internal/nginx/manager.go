package nginx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/shirou/gopsutil/v4/process"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/platformproc"
)

type Status struct {
	Installed  bool   `json:"installed"`
	Running    bool   `json:"running"`
	PID        int32  `json:"pid"`
	Version    string `json:"version"`
	NginxDir   string `json:"nginxDir"`
	AutoStart  bool   `json:"autoStart"`
	SiteCount  int    `json:"siteCount"`
	ActiveSite int    `json:"activeSite"`
}

type SiteInput struct {
	Name              string   `json:"name"`
	Enabled           bool     `json:"enabled"`
	Domains           []string `json:"domains"`
	ListenPort        int      `json:"listenPort"`
	Upstream          string   `json:"upstream"`
	Type              string   `json:"type,omitempty"`
	RootDir           string   `json:"rootDir,omitempty"`
	IndexFiles        []string `json:"indexFiles,omitempty"`
	SPAFallback       bool     `json:"spaFallback,omitempty"`
	SSL               bool     `json:"ssl"`
	CertID            string   `json:"certId"`
	ForceHTTPS        bool     `json:"forceHttps"`
	WebSocket         bool     `json:"webSocket"`
	RealIPHeaders     bool     `json:"realIpHeaders"`
	ClientMaxBodySize string   `json:"clientMaxBodySize"`
	CustomConfig      string   `json:"customConfig"`
	AutoAllowFirewall bool     `json:"autoAllowFirewall,omitempty"`
}

type FirewallPortManager interface {
	HasPublicAllowRule(proto string, port int) bool
	EnsureTCPPortAllowed(ctx context.Context, port int, ruleName, remark string) (bool, error)
}

type SiteFirewallResult struct {
	RequiredPorts []int  `json:"requiredPorts"`
	AllowedPorts  []int  `json:"allowedPorts"`
	SkippedPorts  []int  `json:"skippedPorts"`
	MissingPorts  []int  `json:"missingPorts"`
	Error         string `json:"error,omitempty"`
}

type SiteListItem struct {
	config.ProxySite
	FirewallPorts   []int `json:"firewallPorts"`
	FirewallMissing []int `json:"firewallMissing"`
	FirewallAllowed bool  `json:"firewallAllowed"`
}

type Manager struct {
	versionMu      sync.Mutex
	version        string
	versionExe     string
	versionChecked time.Time
	mu             sync.Mutex
	store          *config.Store
	fwMgr          FirewallPortManager
}

func NewManager(store *config.Store) *Manager {
	return &Manager{store: store}
}

func (m *Manager) SetFirewallManager(fw FirewallPortManager) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fwMgr = fw
}

func effectiveSiteType(t string) string {
	if t == "" {
		return "proxy"
	}
	return t
}

func (in SiteInput) applyTo(site *config.ProxySite) {
	site.Type = in.Type
	site.RootDir = in.RootDir
	site.IndexFiles = in.IndexFiles
	site.SPAFallback = in.SPAFallback
	site.Name = in.Name
	site.Enabled = in.Enabled
	site.Domains = in.Domains
	site.ListenPort = in.ListenPort
	site.Upstream = in.Upstream
	site.SSL = in.SSL
	site.CertID = in.CertID
	site.ForceHTTPS = in.ForceHTTPS
	site.WebSocket = in.WebSocket
	site.RealIPHeaders = in.RealIPHeaders
	site.ClientMaxBodySize = in.ClientMaxBodySize
	site.CustomConfig = in.CustomConfig
}

func effectiveListenPort(site config.ProxySite) int {
	if site.ListenPort > 0 {
		return site.ListenPort
	}
	if site.SSL {
		return 443
	}
	return 80
}

// siteUsesPort80Redirect reports whether the site generates a dedicated
// plain-HTTP port 80 redirect server block (only for standard 443 HTTPS sites).
// Non-443 HTTPS sites use same-port Nginx error_page 497 redirection instead,
// avoiding unnecessary port 80 binding and firewall rules.
func siteUsesPort80Redirect(site config.ProxySite) bool {
	return site.SSL && site.ForceHTTPS && effectiveListenPort(site) == 443
}

func SiteRequiredPorts(site config.ProxySite) []int {
	listenPort := effectiveListenPort(site)
	ports := []int{listenPort}
	if siteUsesPort80Redirect(site) {
		ports = append(ports, 80)
	}
	return ports
}

func (m *Manager) NginxDir() string {
	cfg := m.store.GetConfig()
	return resolveNginxDir(m.store, cfg.Nginx.CustomPath)
}

func (m *Manager) Available() bool {
	if hasEmbeddedNginx() {
		return true
	}
	_, err := os.Stat(nginxExecutablePath(m.NginxDir()))
	return err == nil
}

func (m *Manager) ExePath() string {
	return nginxExecutablePath(m.NginxDir())
}

func (m *Manager) ConfDir() string {
	return filepath.Join(m.NginxDir(), "conf", "conf.d")
}

func (m *Manager) EnsureReady() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ensureReadyLocked()
}

func (m *Manager) ensureReadyLocked() error {
	dir := m.NginxDir()
	cfg := m.store.GetConfig()
	if strings.TrimSpace(cfg.Nginx.CustomPath) == "" && hasEmbeddedNginx() {
		if err := EnsureExtracted(dir); err != nil {
			return err
		}
	} else {
		if _, err := os.Stat(nginxExecutablePath(dir)); err != nil {
			return fmt.Errorf("Nginx 可执行文件不可用: %w", err)
		}
		for _, sub := range []string{"conf", filepath.Join("conf", "conf.d"), "logs", "temp"} {
			if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
				return err
			}
		}
	}

	masterPath := filepath.Join(dir, "conf", "nginx.conf")
	if err := writeManagedConfig(masterPath, []byte(RenderMasterConfig()), 0o644); err != nil {
		return fmt.Errorf("写入主配置 nginx.conf 失败: %w", err)
	}
	return m.syncAllSitesLocked()
}

func (m *Manager) syncAllSitesLocked() error {
	confDir := m.ConfDir()
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		return err
	}

	sites := m.store.ListProxies()
	validFiles := make(map[string]bool)

	for _, site := range sites {
		if !site.Enabled {
			continue
		}
		fname := site.ID + ".conf"
		validFiles[fname] = true
		rendered, err := m.renderSite(site)
		if err != nil {
			log.Printf("站点 %s 渲染失败，保留原配置: %v", site.ID, err)
			continue
		}
		if err := writeManagedConfig(filepath.Join(confDir, fname), []byte(rendered), 0o644); err != nil {
			return err
		}
	}

	entries, err := os.ReadDir(confDir)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") {
				continue
			}
			if e.Name() == "_acme_temp.conf" {
				continue
			}
			if !validFiles[e.Name()] {
				path := filepath.Join(confDir, e.Name())
				if raw, err := os.ReadFile(path); err == nil && bytes.HasPrefix(raw, []byte("# Site: ")) && bytes.Contains(raw, []byte("(ID: "+strings.TrimSuffix(e.Name(), ".conf")+")")) {
					if err := os.Remove(path); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func (m *Manager) Status() Status {
	dir := m.NginxDir()
	exe := nginxExecutablePath(dir)
	_, statErr := os.Stat(exe)
	installed := statErr == nil

	pid, running := m.detectRunningPID()
	sites := m.store.ListProxies()
	active := 0
	for _, s := range sites {
		if s.Enabled {
			active++
		}
	}

	version := ""
	if installed {
		version = m.readVersion(dir, exe)
	}

	return Status{
		Installed:  installed,
		Running:    running,
		PID:        pid,
		Version:    version,
		NginxDir:   dir,
		AutoStart:  m.store.GetConfig().Nginx.AutoStart,
		SiteCount:  len(sites),
		ActiveSite: active,
	}
}

func (m *Manager) detectRunningPID() (int32, bool) {
	pidPath := filepath.Join(m.NginxDir(), "logs", "nginx.pid")
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return 0, false
	}
	pidVal, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pidVal <= 0 {
		return 0, false
	}
	pid := int32(pidVal)
	exists, err := process.PidExists(pid)
	if err != nil || !exists {
		return 0, false
	}
	if p, err := process.NewProcess(pid); err == nil {
		if name, err := p.Name(); err == nil && !strings.Contains(strings.ToLower(name), "nginx") {
			return 0, false
		}
	}
	if !managedProcess(pid, m.NginxDir()) {
		return 0, false
	}
	return pid, true
}

func (m *Manager) readVersion(dir, exe string) string {
	m.versionMu.Lock()
	defer m.versionMu.Unlock()
	if m.versionExe == exe && time.Since(m.versionChecked) < time.Minute {
		return m.version
	}
	cmd := exec.Command(exe, "-v")
	cmd.Dir = dir
	platformproc.Configure(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(out))
	if idx := strings.Index(s, "nginx/"); idx >= 0 {
		m.version, m.versionExe, m.versionChecked = strings.TrimSpace(s[idx:]), exe, time.Now()
		return m.version
	}
	return s
}

func (m *Manager) TestConfig() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.testConfigLocked()
}

func (m *Manager) testConfigLocked() (string, error) {
	dir := m.NginxDir()
	exe := nginxExecutablePath(dir)
	prefix := dir + string(os.PathSeparator)

	cmd := exec.Command(exe, "-t", "-p", prefix, "-c", "conf/nginx.conf")
	cmd.Dir = dir
	platformproc.Configure(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func (m *Manager) Start() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startLocked()
}

func (m *Manager) startLocked() error {
	if _, running := m.detectRunningPID(); running {
		return nil
	}
	if err := m.ensureReadyLocked(); err != nil {
		return err
	}
	if out, err := m.testConfigLocked(); err != nil {
		return fmt.Errorf("Nginx 配置校验失败: %s", out)
	}

	dir := m.NginxDir()
	exe := nginxExecutablePath(dir)
	prefix := dir + string(os.PathSeparator)

	cmd := exec.Command(exe, "-p", prefix, "-c", "conf/nginx.conf")
	cmd.Dir = dir
	platformproc.Configure(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 Nginx 失败: %w", err)
	}
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if _, running := m.detectRunningPID(); running {
			return nil
		}
		select {
		case err := <-waitCh:
			if err == nil {
				waitCh = nil
				continue
			}
			if _, running := m.detectRunningPID(); running {
				return nil
			}
			errLog := m.readTailLog(filepath.Join(dir, "logs", "error.log"), 10)
			if errLog != "" {
				return fmt.Errorf("Nginx 启动异常退出，错误日志:\n%s", errLog)
			}
			return errors.New("Nginx 启动异常退出，请检查端口占用或错误日志")
		case <-time.After(150 * time.Millisecond):
		}
	}

	errLog := m.readTailLog(filepath.Join(dir, "logs", "error.log"), 10)
	if errLog != "" {
		return fmt.Errorf("Nginx 启动超时或异常退出，错误日志:\n%s", errLog)
	}
	return errors.New("Nginx 启动超时，请检查端口占用或错误日志")
}

func (m *Manager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stopLocked()
}

func (m *Manager) stopLocked() error {
	pid, running := m.detectRunningPID()
	if !running {
		return nil
	}
	dir := m.NginxDir()
	exe := nginxExecutablePath(dir)
	prefix := dir + string(os.PathSeparator)

	cmd := exec.Command(exe, "-p", prefix, "-c", "conf/nginx.conf", "-s", "quit")
	cmd.Dir = dir
	platformproc.Configure(cmd)
	_ = cmd.Run()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, still := m.detectRunningPID(); !still {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}

	// Fallback: force stop
	stopCmd := exec.Command(exe, "-p", prefix, "-c", "conf/nginx.conf", "-s", "stop")
	stopCmd.Dir = dir
	platformproc.Configure(stopCmd)
	_ = stopCmd.Run()

	time.Sleep(300 * time.Millisecond)
	if _, still := m.detectRunningPID(); still {
		if p, err := process.NewProcess(pid); err == nil {
			if children, err := p.Children(); err == nil {
				for _, ch := range children {
					_ = ch.Kill()
				}
			}
			_ = p.Kill()
		}
	}
	_ = os.Remove(filepath.Join(dir, "logs", "nginx.pid"))
	return nil
}

func (m *Manager) Reload() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.reloadLocked()
}

func (m *Manager) reloadLocked() error {
	if out, err := m.testConfigLocked(); err != nil {
		return fmt.Errorf("Nginx 配置校验失败: %s", out)
	}
	if _, running := m.detectRunningPID(); !running {
		return nil
	}
	dir := m.NginxDir()
	exe := nginxExecutablePath(dir)
	prefix := dir + string(os.PathSeparator)

	cmd := exec.Command(exe, "-p", prefix, "-c", "conf/nginx.conf", "-s", "reload")
	cmd.Dir = dir
	platformproc.Configure(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Nginx 重载失败: %s", strings.TrimSpace(out.String()))
	}
	return nil
}

func (m *Manager) Restart() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.stopLocked(); err != nil {
		return err
	}
	return m.startLocked()
}

func defaultIndexFiles(files []string) []string {
	if len(files) == 0 {
		return []string{"index.html", "index.htm"}
	}
	return files
}

// 保存和从存储重建配置时共用语法检查，只有保存时才检查实际目录权限。
func validateSiteDirectives(name, siteType, root string, indexes []string) error {
	if strings.ContainsAny(name, "\r\n") {
		return errors.New("站点名称不能包含换行符")
	}
	if siteType == "proxy" {
		return nil
	}
	if siteType != "static" {
		return fmt.Errorf("不支持的站点类型: %q", siteType)
	}
	if !filepath.IsAbs(root) {
		return errors.New("网站根目录必须为绝对路径")
	}
	if strings.IndexFunc(root, unicode.IsControl) >= 0 || strings.ContainsAny(root, "\"';{}$") ||
		(filepath.Separator == '/' && strings.Contains(root, `\`)) {
		return errors.New("网站根目录包含非法字符")
	}
	for _, name := range indexes {
		if name == "" || name == "." || strings.Contains(name, "..") || strings.ContainsAny(name, "/\\;{}'\"$#") ||
			strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.IndexFunc(name, unicode.IsSpace) >= 0 {
			return fmt.Errorf("默认首页文件名无效: %q", name)
		}
	}
	return nil
}

func (m *Manager) validateSiteInput(in SiteInput) (SiteInput, error) {
	in.Type = effectiveSiteType(in.Type)
	if err := validateSiteDirectives(in.Name, in.Type, in.RootDir, in.IndexFiles); err != nil {
		return in, err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return in, errors.New("站点名称不能为空")
	}

	domains := make([]string, 0, len(in.Domains))
	for _, d := range in.Domains {
		d = strings.TrimSpace(d)
		if d != "" {
			if strings.ContainsAny(d, ";{}\r\n") {
				return in, fmt.Errorf("域名包含非法字符: %s", d)
			}
			domains = append(domains, d)
		}
	}
	in.Domains = domains

	if in.ListenPort == 0 {
		if in.SSL {
			in.ListenPort = 443
		} else {
			in.ListenPort = 80
		}
	}
	if in.ListenPort < 1 || in.ListenPort > 65535 {
		return in, errors.New("监听端口必须在 1-65535 之间")
	}

	if in.Type == "proxy" {
		in.RootDir, in.IndexFiles, in.SPAFallback = "", nil, false
		in.Upstream = strings.TrimSpace(in.Upstream)
		if in.Upstream == "" {
			return in, errors.New("反代目标地址 (Upstream) 不能为空")
		}
		u, err := url.Parse(in.Upstream)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return in, errors.New("反代目标地址格式无效，例如 http://127.0.0.1:3000")
		}
		if strings.ContainsAny(in.Upstream, ";{}\r\n ") {
			return in, errors.New("反代目标地址包含非法字符")
		}
	} else {
		in.Upstream = ""
		in.RootDir = filepath.Clean(in.RootDir)
		in.IndexFiles = defaultIndexFiles(in.IndexFiles)
		if err := checkStaticRootReadable(in.RootDir); err != nil {
			return in, err
		}
	}

	if in.SSL {
		if strings.TrimSpace(in.CertID) == "" {
			return in, errors.New("启用 HTTPS 时必须选择 SSL 证书")
		}
		if _, ok := m.store.GetCert(in.CertID); !ok {
			return in, errors.New("所选 SSL 证书不存在")
		}
	} else {
		in.ForceHTTPS = false
	}

	if strings.TrimSpace(in.ClientMaxBodySize) == "" {
		in.ClientMaxBodySize = "50m"
	} else if strings.ContainsAny(in.ClientMaxBodySize, ";{}\r\n ") {
		return in, errors.New("client_max_body_size 格式无效")
	}
	return in, nil
}

func (m *Manager) ListSites() []config.ProxySite {
	return m.store.ListProxies()
}

func (m *Manager) ListSitesWithFirewall() []SiteListItem {
	sites := m.store.ListProxies()
	m.mu.Lock()
	fw := m.fwMgr
	m.mu.Unlock()

	items := make([]SiteListItem, 0, len(sites))
	for _, site := range sites {
		ports := SiteRequiredPorts(site)
		missing := make([]int, 0)
		for _, p := range ports {
			if fw == nil || !fw.HasPublicAllowRule("TCP", p) {
				missing = append(missing, p)
			}
		}
		items = append(items, SiteListItem{
			ProxySite:       site,
			FirewallPorts:   ports,
			FirewallMissing: missing,
			FirewallAllowed: len(missing) == 0,
		})
	}
	return items
}

func (m *Manager) EnsureSiteFirewall(ctx context.Context, site config.ProxySite) SiteFirewallResult {
	required := SiteRequiredPorts(site)
	res := SiteFirewallResult{
		RequiredPorts: required,
		AllowedPorts:  make([]int, 0),
		SkippedPorts:  make([]int, 0),
		MissingPorts:  make([]int, 0),
	}

	m.mu.Lock()
	fw := m.fwMgr
	m.mu.Unlock()

	if fw == nil {
		res.MissingPorts = append(res.MissingPorts, required...)
		res.Error = "防火墙管理器未初始化"
		return res
	}

	errSeen := make(map[string]bool)
	errMsgs := make([]string, 0)
	for _, port := range required {
		ruleName := fmt.Sprintf("Nginx-%s-%d", site.Name, port)
		remark := fmt.Sprintf("为 Nginx 站点「%s」放行监听端口 %d", site.Name, port)
		if port == 80 && siteUsesPort80Redirect(site) {
			ruleName = fmt.Sprintf("Nginx-%s-80-HTTP", site.Name)
			remark = fmt.Sprintf("为 Nginx 站点「%s」放行 80 端口（HTTP 跳转 HTTPS）", site.Name)
		}
		created, err := fw.EnsureTCPPortAllowed(ctx, port, ruleName, remark)
		if err != nil {
			res.MissingPorts = append(res.MissingPorts, port)
			msg := err.Error()
			if !errSeen[msg] {
				errSeen[msg] = true
				errMsgs = append(errMsgs, msg)
			}
			continue
		}
		if created {
			res.AllowedPorts = append(res.AllowedPorts, port)
		} else {
			res.SkippedPorts = append(res.SkippedPorts, port)
		}
	}

	if len(errMsgs) > 0 {
		res.Error = strings.Join(errMsgs, "；")
	}
	return res
}

func (m *Manager) AllowSiteFirewall(ctx context.Context, id string) (SiteFirewallResult, error) {
	site, ok := m.store.GetProxy(id)
	if !ok {
		return SiteFirewallResult{}, errors.New("站点不存在")
	}
	res := m.EnsureSiteFirewall(ctx, site)
	if res.Error != "" && len(res.AllowedPorts) == 0 {
		return res, errors.New(res.Error)
	}
	return res, nil
}

func (m *Manager) CreateSiteWithResult(ctx context.Context, raw SiteInput) (config.ProxySite, *SiteFirewallResult, error) {
	site, err := m.CreateSite(raw)
	if err != nil {
		return config.ProxySite{}, nil, err
	}
	if !raw.AutoAllowFirewall {
		return site, nil, nil
	}
	fwRes := m.EnsureSiteFirewall(ctx, site)
	return site, &fwRes, nil
}

func (m *Manager) UpdateSiteWithResult(ctx context.Context, id string, raw SiteInput) (config.ProxySite, *SiteFirewallResult, error) {
	site, err := m.UpdateSite(id, raw)
	if err != nil {
		return config.ProxySite{}, nil, err
	}
	if !raw.AutoAllowFirewall {
		return site, nil, nil
	}
	fwRes := m.EnsureSiteFirewall(ctx, site)
	return site, &fwRes, nil
}

func (m *Manager) CreateSite(raw SiteInput) (config.ProxySite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.ensureReadyLocked(); err != nil {
		return config.ProxySite{}, err
	}
	in, err := m.validateSiteInput(raw)
	if err != nil {
		return config.ProxySite{}, err
	}

	now := time.Now()
	site := config.ProxySite{ID: config.GenerateID(), CreatedAt: now, UpdatedAt: now}
	in.applyTo(&site)

	if err := m.applySingleSiteWithRollbackLocked(site); err != nil {
		return config.ProxySite{}, err
	}

	if err := m.store.SaveProxies(func(sites []config.ProxySite) ([]config.ProxySite, error) {
		return append(sites, site), nil
	}); err != nil {
		site.Enabled = false
		return config.ProxySite{}, errors.Join(err, m.applySingleSiteWithRollbackLocked(site))
	}
	return site, nil
}

func (m *Manager) UpdateSite(id string, raw SiteInput) (config.ProxySite, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.ensureReadyLocked(); err != nil {
		return config.ProxySite{}, err
	}
	existing, ok := m.store.GetProxy(id)
	if !ok {
		return config.ProxySite{}, errors.New("站点不存在")
	}
	if raw.Type == "" {
		raw.Type = existing.Type
		// 旧客户端不认识静态字段，编辑通用设置时保留原配置。
		if existing.Type == "static" && raw.RootDir == "" && raw.IndexFiles == nil && !raw.SPAFallback {
			raw.RootDir, raw.IndexFiles, raw.SPAFallback = existing.RootDir, existing.IndexFiles, existing.SPAFallback
		}
	}
	in, err := m.validateSiteInput(raw)
	if err != nil {
		return config.ProxySite{}, err
	}

	updated := existing
	in.applyTo(&updated)
	updated.UpdatedAt = time.Now()

	if err := m.applySingleSiteWithRollbackLocked(updated); err != nil {
		return config.ProxySite{}, err
	}

	if err := m.store.SaveProxies(func(sites []config.ProxySite) ([]config.ProxySite, error) {
		for i := range sites {
			if sites[i].ID == id {
				sites[i] = updated
				return sites, nil
			}
		}
		return sites, errors.New("站点不存在")
	}); err != nil {
		return config.ProxySite{}, errors.Join(err, m.applySingleSiteWithRollbackLocked(existing))
	}
	return updated, nil
}

func (m *Manager) DeleteSite(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.store.GetProxy(id); !ok {
		return errors.New("站点不存在")
	}
	confPath := filepath.Join(m.ConfDir(), id+".conf")
	oldBytes, existed := readOptionalFile(confPath)
	if err := os.Remove(confPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	if err := m.reloadLocked(); err != nil {
		if existed {
			_ = os.WriteFile(confPath, oldBytes, 0o644)
		}
		return err
	}

	err := m.store.SaveProxies(func(sites []config.ProxySite) ([]config.ProxySite, error) {
		out := make([]config.ProxySite, 0, len(sites))
		for _, s := range sites {
			if s.ID != id {
				out = append(out, s)
			}
		}
		return out, nil
	})
	if err != nil && existed {
		return errors.Join(err, writeManagedConfig(confPath, oldBytes, 0644), m.reloadLocked())
	}
	return err
}

func (m *Manager) PreviewSiteConfig(id string) (string, error) {
	site, ok := m.store.GetProxy(id)
	if !ok {
		return "", errors.New("站点不存在")
	}
	return m.renderSite(site)
}

func (m *Manager) renderSite(site config.ProxySite) (string, error) {
	var cert *config.Certificate
	if site.SSL {
		if c, ok := m.store.GetCert(site.CertID); ok {
			cert = &c
		}
	}
	return RenderSiteConfig(site, cert, m.store.ACMEWebrootDir())
}

// applySingleSiteWithRollbackLocked writes or removes conf.d/<id>.conf, runs nginx -t,
// automatically rolls back if validation fails, and reloads nginx if running.
func (m *Manager) applySingleSiteWithRollbackLocked(site config.ProxySite) error {
	confPath := filepath.Join(m.ConfDir(), site.ID+".conf")
	oldBytes, existed := readOptionalFile(confPath)

	if site.Enabled {
		rendered, err := m.renderSite(site)
		if err != nil {
			return err
		}
		if err := writeManagedConfig(confPath, []byte(rendered), 0o644); err != nil {
			return fmt.Errorf("写入站点配置失败: %w", err)
		}
	} else {
		if err := os.Remove(confPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	if err := m.reloadLocked(); err != nil {
		if existed {
			if restore := writeManagedConfig(confPath, oldBytes, 0644); restore != nil {
				return errors.Join(err, restore)
			}
		} else {
			if remove := os.Remove(confPath); remove != nil && !errors.Is(remove, os.ErrNotExist) {
				return errors.Join(err, remove)
			}
		}
		return fmt.Errorf("配置已自动回滚: %w", err)
	}
	return nil
}

// WithACMEHTTP01Server temporarily ensures port 80 serves /.well-known/acme-challenge/
// for the target domains while an HTTP-01 challenge executes.
func (m *Manager) WithACMEHTTP01Server(domains []string, fn func() error) error {
	m.mu.Lock()
	if err := m.ensureReadyLocked(); err != nil {
		m.mu.Unlock()
		return err
	}

	// Check if any enabled site already listens on plain HTTP port 80 for these domains
	needsTemp := true
	for _, s := range m.store.ListProxies() {
		if s.Enabled && ((!s.SSL && effectiveListenPort(s) == 80) || siteUsesPort80Redirect(s)) {
			if coversAllDomains(s.Domains, domains) {
				needsTemp = false
				break
			}
		}
	}

	wasRunning := false
	if _, running := m.detectRunningPID(); running {
		wasRunning = true
	}

	tempConf := filepath.Join(m.ConfDir(), "_acme_temp.conf")
	if needsTemp {
		rendered, err := RenderACMETempConfig(domains, m.store.ACMEWebrootDir())
		if err != nil {
			m.mu.Unlock()
			return err
		}
		if err := os.WriteFile(tempConf, []byte(rendered), 0o644); err != nil {
			m.mu.Unlock()
			return err
		}
	}

	var startErr error
	if !wasRunning {
		startErr = m.startLocked()
	} else {
		// 已有 80 端口站点也要加载重建后的 HTTP-01 验证目录。
		startErr = m.reloadLocked()
	}
	m.mu.Unlock()

	if startErr != nil {
		m.mu.Lock()
		if needsTemp {
			_ = os.Remove(tempConf)
			if wasRunning {
				_ = m.reloadLocked()
			}
		}
		m.mu.Unlock()
		return fmt.Errorf("准备 ACME HTTP-01 验证服务失败: %w", startErr)
	}

	// Execute ACME challenge
	runErr := fn()

	// Cleanup
	m.mu.Lock()
	if needsTemp {
		_ = os.Remove(tempConf)
	}
	if !wasRunning {
		_ = m.stopLocked()
	} else if needsTemp {
		_ = m.reloadLocked()
	}
	m.mu.Unlock()

	return runErr
}

func coversAllDomains(siteDomains, targetDomains []string) bool {
	set := make(map[string]bool, len(siteDomains))
	for _, d := range siteDomains {
		set[strings.ToLower(strings.TrimSpace(d))] = true
	}
	for _, t := range targetDomains {
		if !set[strings.ToLower(strings.TrimSpace(t))] {
			return false
		}
	}
	return len(targetDomains) > 0
}

func (m *Manager) ReadLogs(logType string, lines int) (string, error) {
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	filename := "access.log"
	if logType == "error" {
		filename = "error.log"
	}
	logPath := filepath.Join(m.NginxDir(), "logs", filename)
	return m.readTailLog(logPath, lines), nil
}

func (m *Manager) readTailLog(path string, maxLines int) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	if info, err := file.Stat(); err == nil && info.Size() > 1<<20 {
		if _, err = file.Seek(-(1 << 20), io.SeekEnd); err != nil {
			return ""
		}
	}
	raw, err := io.ReadAll(io.LimitReader(file, 1<<20))
	if err != nil {
		return ""
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	all := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(all) <= maxLines {
		return strings.Join(all, "\n")
	}
	return strings.Join(all[len(all)-maxLines:], "\n")
}

func (m *Manager) UpdateSettings(autoStart bool, customPath *string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := validateNginxCustomPath(customPath); err != nil {
		return err
	}
	return m.store.UpdateConfig(func(c *config.PanelConfig) error {
		c.Nginx.AutoStart = autoStart
		if customPath != nil {
			c.Nginx.CustomPath = strings.TrimSpace(*customPath)
		}
		return nil
	})
}

func readOptionalFile(path string) ([]byte, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	return b, true
}
