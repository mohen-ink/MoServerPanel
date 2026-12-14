package acme

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-acme/lego/v4/certcrypto"
	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/lego"
	legolog "github.com/go-acme/lego/v4/log"
	"github.com/go-acme/lego/v4/providers/dns/alidns"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/providers/http/webroot"
	"github.com/go-acme/lego/v4/registration"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/netproxy"
	"github.com/mohen-ink/MoServerPanel/internal/nginx"
)

// ProgressFunc receives live ACME stage, percentage (negative to keep current), and log lines.
type ProgressFunc func(stage string, pct float64, line string)

type legoLogAdapter struct {
	emit func(string)
}

func (l legoLogAdapter) emitText(s string) {
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			l.emit(trimmed)
		}
	}
}

func (l legoLogAdapter) Fatal(args ...any)                 { l.emitText(fmt.Sprint(args...)) }
func (l legoLogAdapter) Fatalln(args ...any)               { l.emitText(fmt.Sprintln(args...)) }
func (l legoLogAdapter) Fatalf(format string, args ...any) { l.emitText(fmt.Sprintf(format, args...)) }
func (l legoLogAdapter) Print(args ...any)                 { l.emitText(fmt.Sprint(args...)) }
func (l legoLogAdapter) Println(args ...any)               { l.emitText(fmt.Sprintln(args...)) }
func (l legoLogAdapter) Printf(format string, args ...any) { l.emitText(fmt.Sprintf(format, args...)) }

func emitProgress(progress ProgressFunc, stage string, pct float64, line string) {
	if progress != nil {
		progress(stage, pct, line)
	}
}

func (m *Manager) httpClient(timeout time.Duration) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = netproxy.ProxyFunc(func() config.ProxyConfig {
		return m.store.GetConfig().Proxy
	})
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
	}
}

type IssueRequest struct {
	Name           string            `json:"name"`
	Domains        []string          `json:"domains"`
	Email          string            `json:"email"`
	Challenge      string            `json:"challenge"` // "http01", "cloudflare", "alidns" (auto-derived if dnsAccountId is set)
	DNSAccountID   string            `json:"dnsAccountId"`
	ProviderConfig map[string]string `json:"providerConfig"`
	AutoRenew      bool              `json:"autoRenew"`
	Staging        bool              `json:"staging"`
}

type UpdateCertInput struct {
	Name         *string `json:"name"`
	AutoRenew    *bool   `json:"autoRenew"`
	ACMEEmail    *string `json:"acmeEmail"`
	Challenge    *string `json:"challenge"`
	DNSAccountID *string `json:"dnsAccountId"`
}

type Manager struct {
	mu       sync.Mutex
	store    *config.Store
	nginxMgr *nginx.Manager
}

func NewManager(store *config.Store, nginxMgr *nginx.Manager) *Manager {
	return &Manager{
		store:    store,
		nginxMgr: nginxMgr,
	}
}

type acmeUser struct {
	Email        string                 `json:"email"`
	Registration *registration.Resource `json:"registration"`
	KeyPEM       string                 `json:"keyPem"`
	key          crypto.PrivateKey
}

func (u *acmeUser) GetEmail() string                        { return u.Email }
func (u *acmeUser) GetRegistration() *registration.Resource { return u.Registration }
func (u *acmeUser) GetPrivateKey() crypto.PrivateKey        { return u.key }

var safeFileRe = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

func (m *Manager) loadOrCreateUser(email string, staging bool) (*acmeUser, string, error) {
	suffix := "prod"
	if staging {
		suffix = "staging"
	}
	fileName := safeFileRe.ReplaceAllString(strings.ToLower(email), "_") + "_" + suffix + ".json"
	accPath := filepath.Join(m.store.ACMEAccountsDir(), fileName)

	if raw, err := os.ReadFile(accPath); err == nil {
		var u acmeUser
		if err := json.Unmarshal(raw, &u); err == nil && u.KeyPEM != "" {
			block, _ := pem.Decode([]byte(u.KeyPEM))
			if block != nil {
				if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
					u.key = key
					return &u, accPath, nil
				}
			}
		}
	}

	privKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	der, err := x509.MarshalECPrivateKey(privKey)
	if err != nil {
		return nil, "", err
	}
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}))

	return &acmeUser{
		Email:  email,
		KeyPEM: keyPEM,
		key:    privKey,
	}, accPath, nil
}

func saveACMEUser(path string, u *acmeUser) error {
	raw, err := json.MarshalIndent(u, "", "  ")
	if err != nil {
		return err
	}
	return config.WritePrivate(path, raw)
}

type resolvedIssue struct {
	domains           []string
	email             string
	challenge         string
	dnsAccountID      string
	providerCfg       map[string]string
	storedProviderCfg map[string]string
}

func (m *Manager) ValidateIssueRequest(req IssueRequest) ([]string, error) {
	resolved, err := m.resolveIssueRequest(req)
	if err != nil {
		return nil, err
	}
	return resolved.domains, nil
}

func (m *Manager) resolveIssueRequest(req IssueRequest) (resolvedIssue, error) {
	domains := cleanDomains(req.Domains)
	if len(domains) == 0 {
		return resolvedIssue{}, errors.New("请至少填写一个有效域名")
	}
	email := strings.TrimSpace(req.Email)
	if email == "" || !strings.Contains(email, "@") {
		return resolvedIssue{}, errors.New("请填写有效的邮箱地址（用于 Let's Encrypt 账户注册）")
	}
	challenge := strings.ToLower(strings.TrimSpace(req.Challenge))
	dnsAccountID := strings.TrimSpace(req.DNSAccountID)
	providerCfg := req.ProviderConfig
	var storedProviderCfg map[string]string

	if dnsAccountID != "" {
		acc, ok := m.store.GetDNSAccount(dnsAccountID)
		if !ok {
			return resolvedIssue{}, errors.New("所选 DNS 账号不存在")
		}
		challenge = acc.Provider
		providerCfg = acc.Config
	} else {
		if challenge == "" {
			challenge = "http01"
		}
		if challenge == "dns" {
			return resolvedIssue{}, errors.New("请选择一个已保存的 DNS 账号")
		}
		storedProviderCfg = req.ProviderConfig
	}
	return resolvedIssue{
		domains:           domains,
		email:             email,
		challenge:         challenge,
		dnsAccountID:      dnsAccountID,
		providerCfg:       providerCfg,
		storedProviderCfg: storedProviderCfg,
	}, nil
}

func (m *Manager) PrepareRenew(id string) (config.Certificate, error) {
	existing, ok := m.store.GetCert(id)
	if !ok {
		return config.Certificate{}, errors.New("证书不存在")
	}
	if existing.Source != "acme" {
		return config.Certificate{}, errors.New("仅 Let's Encrypt ACME 证书支持自动续期")
	}
	if _, _, err := m.resolveCertChallenge(existing); err != nil {
		return config.Certificate{}, err
	}
	return existing, nil
}

func (m *Manager) IssueACME(req IssueRequest) (config.Certificate, error) {
	return m.IssueACMEWithProgress(req, nil)
}

func (m *Manager) IssueACMEWithProgress(req IssueRequest, progress ProgressFunc) (config.Certificate, error) {
	emitProgress(progress, "等待 ACME 队列", 5, "正在获取证书签发锁...")
	m.mu.Lock()
	defer m.mu.Unlock()

	resolved, err := m.resolveIssueRequest(req)
	if err != nil {
		return config.Certificate{}, err
	}
	domains := resolved.domains
	email := resolved.email
	challenge := resolved.challenge
	dnsAccountID := resolved.dnsAccountID
	providerCfg := resolved.providerCfg
	storedProviderCfg := resolved.storedProviderCfg

	res, err := m.obtainCertResource(domains, email, challenge, providerCfg, req.Staging, progress)
	if err != nil {
		return config.Certificate{}, err
	}

	emitProgress(progress, "校验并保存证书", 85, "已获取签发结果，正在校验 PEM 证书与私钥...")
	info, err := ParseAndValidatePEM(res.Certificate, res.PrivateKey)
	if err != nil {
		return config.Certificate{}, err
	}

	id := config.GenerateID()
	certDir := filepath.Join(m.store.CertsDir(), id)
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		return config.Certificate{}, err
	}
	certPath := filepath.Join(certDir, "fullchain.pem")
	keyPath := filepath.Join(certDir, "privkey.pem")

	if err := os.WriteFile(certPath, res.Certificate, 0o644); err != nil {
		return config.Certificate{}, err
	}
	if err := os.WriteFile(keyPath, res.PrivateKey, 0o600); err != nil {
		_ = os.RemoveAll(certDir)
		return config.Certificate{}, err
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = domains[0]
	}

	now := time.Now()
	cert := config.Certificate{
		ID:                 id,
		Name:               name,
		Source:             "acme",
		Domains:            info.Domains,
		Issuer:             info.Issuer,
		NotBefore:          info.NotBefore,
		NotAfter:           info.NotAfter,
		CertPath:           certPath,
		KeyPath:            keyPath,
		ACMEEmail:          email,
		ACMEChallenge:      challenge,
		DNSAccountID:       dnsAccountID,
		ACMEStaging:        req.Staging,
		ACMEProviderConfig: storedProviderCfg,
		AutoRenew:          req.AutoRenew,
		LastRenewAt:        &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	if err := m.store.SaveCerts(func(list []config.Certificate) ([]config.Certificate, error) {
		return append(list, cert), nil
	}); err != nil {
		_ = os.RemoveAll(certDir)
		return config.Certificate{}, err
	}

	emitProgress(progress, "签发完成", 100, fmt.Sprintf("证书「%s」签发成功，到期时间 %s", name, info.NotAfter.Format("2006-01-02 15:04:05")))
	return m.sanitizeCert(cert), nil
}

func (m *Manager) UpdateCert(id string, in UpdateCertInput) (config.Certificate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.store.GetCert(id)
	if !ok {
		return config.Certificate{}, errors.New("证书不存在")
	}

	updated := existing
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return config.Certificate{}, errors.New("证书名称不能为空")
		}
		updated.Name = name
	}

	if existing.Source == "acme" {
		if in.AutoRenew != nil {
			updated.AutoRenew = *in.AutoRenew
		}
		if in.ACMEEmail != nil {
			email := strings.TrimSpace(*in.ACMEEmail)
			if email == "" || !strings.Contains(email, "@") {
				return config.Certificate{}, errors.New("请填写有效的联系邮箱")
			}
			updated.ACMEEmail = email
		}
		if in.Challenge != nil && strings.EqualFold(strings.TrimSpace(*in.Challenge), "http01") {
			updated.ACMEChallenge = "http01"
			updated.DNSAccountID = ""
			updated.ACMEProviderConfig = nil
		} else if in.DNSAccountID != nil {
			accID := strings.TrimSpace(*in.DNSAccountID)
			if accID != "" {
				acc, ok := m.store.GetDNSAccount(accID)
				if !ok {
					return config.Certificate{}, errors.New("所选 DNS 账号不存在")
				}
				updated.DNSAccountID = acc.ID
				updated.ACMEChallenge = acc.Provider
				updated.ACMEProviderConfig = nil
			}
		}
	}

	updated.DNSAccountName = ""
	updated.UpdatedAt = time.Now()

	if err := m.store.SaveCerts(func(list []config.Certificate) ([]config.Certificate, error) {
		for i := range list {
			if list[i].ID == id {
				list[i] = updated
				return list, nil
			}
		}
		return list, errors.New("证书不存在")
	}); err != nil {
		return config.Certificate{}, err
	}

	return m.sanitizeCert(updated), nil
}

func (m *Manager) resolveCertChallenge(cert config.Certificate) (string, map[string]string, error) {
	if cert.DNSAccountID != "" {
		acc, ok := m.store.GetDNSAccount(cert.DNSAccountID)
		if !ok {
			return "", nil, errors.New("关联的 DNS 账号不存在，请在证书设置中重新选择 DNS 账号")
		}
		return acc.Provider, acc.Config, nil
	}
	return cert.ACMEChallenge, cert.ACMEProviderConfig, nil
}

func (m *Manager) RenewCert(id string) (config.Certificate, error) {
	return m.RenewCertWithProgress(id, nil)
}

func (m *Manager) RenewCertWithProgress(id string, progress ProgressFunc) (config.Certificate, error) {
	emitProgress(progress, "等待 ACME 队列", 5, "正在获取证书续期锁...")
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.store.GetCert(id)
	if !ok {
		return config.Certificate{}, errors.New("证书不存在")
	}
	if existing.Source != "acme" {
		return config.Certificate{}, errors.New("仅 Let's Encrypt ACME 证书支持自动续期")
	}

	challenge, providerCfg, err := m.resolveCertChallenge(existing)
	if err != nil {
		m.recordRenewError(id, err)
		return config.Certificate{}, err
	}

	res, err := m.obtainCertResource(existing.Domains, existing.ACMEEmail, challenge, providerCfg, existing.ACMEStaging, progress)
	if err != nil {
		m.recordRenewError(id, err)
		return config.Certificate{}, err
	}

	emitProgress(progress, "校验并替换证书", 85, "已获取新证书，正在校验并原子替换本地证书文件...")
	info, err := ParseAndValidatePEM(res.Certificate, res.PrivateKey)
	if err != nil {
		return config.Certificate{}, err
	}

	previousCert, err := os.ReadFile(existing.CertPath)
	if err != nil {
		return config.Certificate{}, err
	}
	previousKey, err := os.ReadFile(existing.KeyPath)
	if err != nil {
		return config.Certificate{}, err
	}
	deployed := false
	for _, site := range m.store.ListProxies() {
		if site.Enabled && site.SSL && site.CertID == id {
			deployed = true
			break
		}
	}
	rollback := func(cause error) error {
		emitProgress(progress, "回滚原证书", -1, "部署失败，正在回滚至原证书文件...")
		err := errors.Join(cause, config.WritePrivate(existing.CertPath, previousCert), config.WritePrivate(existing.KeyPath, previousKey))
		if deployed {
			err = errors.Join(err, m.nginxMgr.Reload())
		}
		return err
	}
	if err := config.WritePrivate(existing.CertPath, res.Certificate); err != nil {
		return config.Certificate{}, err
	}
	if err := config.WritePrivate(existing.KeyPath, res.PrivateKey); err != nil {
		return config.Certificate{}, rollback(err)
	}
	if deployed {
		emitProgress(progress, "重载 Nginx", 95, "检测到关联站点正在使用该证书，正在重载 Nginx...")
		if err := m.nginxMgr.Reload(); err != nil {
			return config.Certificate{}, rollback(err)
		}
	}

	now := time.Now()
	updated := existing
	updated.Domains = info.Domains
	updated.Issuer = info.Issuer
	updated.NotBefore = info.NotBefore
	updated.NotAfter = info.NotAfter
	updated.ACMEChallenge = challenge
	updated.DNSAccountName = ""
	updated.LastRenewAt = &now
	updated.LastError = ""
	updated.UpdatedAt = now

	if err := m.store.SaveCerts(func(list []config.Certificate) ([]config.Certificate, error) {
		for i := range list {
			if list[i].ID == id {
				list[i] = updated
			}
		}
		return list, nil
	}); err != nil {
		return config.Certificate{}, rollback(err)
	}
	emitProgress(progress, "续期完成", 100, fmt.Sprintf("证书「%s」续期成功，新到期时间 %s", updated.Name, info.NotAfter.Format("2006-01-02 15:04:05")))
	return m.sanitizeCert(updated), nil
}

func (m *Manager) recordRenewError(id string, err error) {
	_ = m.store.SaveCerts(func(list []config.Certificate) ([]config.Certificate, error) {
		for i := range list {
			if list[i].ID == id {
				list[i].LastError = err.Error()
				list[i].UpdatedAt = time.Now()
			}
		}
		return list, nil
	})
}

func (m *Manager) obtainCertResource(domains []string, email, challenge string, providerCfg map[string]string, staging bool, progress ProgressFunc) (*certificate.Resource, error) {
	if progress != nil {
		prevLogger := legolog.Logger
		legolog.Logger = legoLogAdapter{emit: func(line string) {
			progress("", -1, line)
		}}
		defer func() { legolog.Logger = prevLogger }()
	}

	emitProgress(progress, "准备 ACME 账户", 10, fmt.Sprintf("目标域名: %s（邮箱: %s，模式: %s）", strings.Join(domains, ", "), email, challenge))
	user, accPath, err := m.loadOrCreateUser(email, staging)
	if err != nil {
		return nil, fmt.Errorf("准备 ACME 账户失败: %w", err)
	}

	legoCfg := lego.NewConfig(user)
	legoCfg.HTTPClient = m.httpClient(60 * time.Second)
	if staging {
		legoCfg.CADirURL = lego.LEDirectoryStaging
	} else {
		legoCfg.CADirURL = lego.LEDirectoryProduction
	}
	legoCfg.Certificate.KeyType = certcrypto.RSA2048

	client, err := lego.NewClient(legoCfg)
	if err != nil {
		return nil, fmt.Errorf("初始化 ACME 客户端失败: %w", err)
	}

	if user.Registration == nil {
		emitProgress(progress, "注册 ACME 账户", 20, "正在向 Let's Encrypt 注册新账户...")
		reg, err := client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
		if err != nil {
			return nil, fmt.Errorf("注册 Let's Encrypt 账户失败: %w", err)
		}
		user.Registration = reg
		_ = saveACMEUser(accPath, user)
	}

	var res *certificate.Resource
	obtainFn := func() error {
		emitProgress(progress, "域名验证与签发中", 50, "已向 Let's Encrypt 提交订单，等待验证与签发（DNS-01 可能需要等待 TXT 传播）...")
		var obtainErr error
		res, obtainErr = client.Certificate.Obtain(certificate.ObtainRequest{
			Domains: domains,
			Bundle:  true,
		})
		return obtainErr
	}

	switch challenge {
	case "http01":
		emitProgress(progress, "配置 HTTP-01 验证", 30, "准备 HTTP-01 Webroot 目录与临时验证服务...")
		dir := m.store.ACMEWebrootDir()
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("创建 HTTP-01 验证目录失败: %w", err)
		}
		provider, err := webroot.NewHTTPProvider(dir)
		if err != nil {
			return nil, fmt.Errorf("初始化 HTTP-01 Webroot 失败: %w", err)
		}
		if err := client.Challenge.SetHTTP01Provider(provider); err != nil {
			return nil, err
		}
		if err := m.nginxMgr.WithACMEHTTP01Server(domains, obtainFn); err != nil {
			return nil, fmt.Errorf("申请证书失败 (HTTP-01): %w", err)
		}
	case "cloudflare":
		emitProgress(progress, "配置 Cloudflare DNS-01", 30, "正在初始化 Cloudflare DNS API 客户端...")
		token := strings.TrimSpace(providerCfg["apiToken"])
		if token == "" {
			return nil, errors.New("Cloudflare DNS 验证需要填写 API Token")
		}
		cfCfg := cloudflare.NewDefaultConfig()
		cfCfg.AuthToken = token
		cfCfg.HTTPClient = m.httpClient(30 * time.Second)
		provider, err := cloudflare.NewDNSProviderConfig(cfCfg)
		if err != nil {
			return nil, fmt.Errorf("初始化 Cloudflare DNS 验证失败: %w", err)
		}
		if err := client.Challenge.SetDNS01Provider(provider); err != nil {
			return nil, err
		}
		if err := obtainFn(); err != nil {
			return nil, fmt.Errorf("申请证书失败 (Cloudflare DNS-01): %w", err)
		}
	case "alidns":
		emitProgress(progress, "配置阿里云 DNS-01", 30, "正在初始化阿里云 DNS API 客户端...")
		ak := strings.TrimSpace(providerCfg["accessKeyId"])
		sk := strings.TrimSpace(providerCfg["accessKeySecret"])
		if ak == "" || sk == "" {
			return nil, errors.New("阿里云 DNS 验证需要填写 AccessKey ID 和 AccessKey Secret")
		}
		aliCfg := alidns.NewDefaultConfig()
		aliCfg.APIKey = ak
		aliCfg.SecretKey = sk
		provider, err := alidns.NewDNSProviderConfig(aliCfg)
		if err != nil {
			return nil, fmt.Errorf("初始化阿里云 DNS 验证失败: %w", err)
		}
		if err := client.Challenge.SetDNS01Provider(provider); err != nil {
			return nil, err
		}
		if err := obtainFn(); err != nil {
			return nil, fmt.Errorf("申请证书失败 (Alidns DNS-01): %w", err)
		}
	default:
		return nil, fmt.Errorf("不支持的验证方式: %s", challenge)
	}

	return res, nil
}

func (m *Manager) StartRenewalLoop(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(12 * time.Hour)
		defer ticker.Stop()

		// Initial check after a short startup delay
		select {
		case <-time.After(1 * time.Minute):
			m.checkAndRenewAll()
		case <-ctx.Done():
			return
		}

		for {
			select {
			case <-ticker.C:
				m.checkAndRenewAll()
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (m *Manager) checkAndRenewAll() {
	certs := m.store.ListCerts()
	for _, c := range certs {
		if c.Source != "acme" || !c.AutoRenew {
			continue
		}
		if time.Until(c.NotAfter) < 30*24*time.Hour {
			log.Printf("[acme] auto-renewing certificate %s (%v)...", c.Name, c.Domains)
			if _, err := m.RenewCert(c.ID); err != nil {
				log.Printf("[acme] auto-renew failed for %s: %v", c.Name, err)
			} else {
				log.Printf("[acme] auto-renew succeeded for %s", c.Name)
			}
		}
	}
}

func cleanDomains(raw []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		d = strings.ToLower(strings.TrimSpace(d))
		if d != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}
