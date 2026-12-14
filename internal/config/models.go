package config

import "time"

type PanelConfig struct {
	Fleet      FleetConfig    `json:"fleet,omitempty"`
	ListenAddr string         `json:"listenAddr"`
	Port       int            `json:"port"`
	Auth       AuthConfig     `json:"auth"`
	Nginx      NginxSettings  `json:"nginx"`
	SSH        SSHConfig      `json:"ssh"`
	Proxy      ProxyConfig    `json:"proxy"`
	Security   SecurityConfig `json:"security"`
}

type JailPolicy struct {
	Enabled            bool   `json:"enabled"`
	FindTimeSeconds    int    `json:"findTimeSeconds"`    // sliding window in seconds
	MaxRetry           int    `json:"maxRetry"`           // failures within window to trigger ban
	BanDurationSeconds int    `json:"banDurationSeconds"` // 0 means permanent
	BlockScope         string `json:"blockScope"`         // "all" or "port"
	FirewallSync       bool   `json:"firewallSync"`       // enforce via Windows Firewall
}

type SecurityConfig struct {
	Initialized      bool       `json:"initialized"`
	IgnorePrivateIPs bool       `json:"ignorePrivateIps"`
	RDP              JailPolicy `json:"rdp"`
	SSH              JailPolicy `json:"ssh"`
	Panel            JailPolicy `json:"panel"`
}

type SecurityBan struct {
	ID         string     `json:"id"`
	Target     string     `json:"target"`               // normalized IP or CIDR
	Namespace  string     `json:"namespace"`            // "rdp", "ssh", "panel", "manual"
	Source     string     `json:"source"`               // "auto" or "manual"
	BlockScope string     `json:"blockScope"`           // "all" or "port"
	TargetPort int        `json:"targetPort,omitempty"` // >0 when BlockScope == "port"
	FailCount  int        `json:"failCount"`
	Username   string     `json:"username,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	Permanent  bool       `json:"permanent"`
	FirewallOn bool       `json:"firewallOn"`
	BannedAt   time.Time  `json:"bannedAt"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
}

type WhitelistEntry struct {
	ID        string    `json:"id"`
	Target    string    `json:"target"` // normalized IP or CIDR
	Remark    string    `json:"remark,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}

type SecurityEvent struct {
	ID        string    `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Namespace string    `json:"namespace"` // "rdp", "ssh", "panel", "manual"
	Action    string    `json:"action"`    // "auth_fail", "ban", "unban", "manual_ban"
	IP        string    `json:"ip"`
	Username  string    `json:"username,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Source    string    `json:"source,omitempty"` // "evtx:4625", "evtx:140", "ssh", "panel", "manual"
}

func DefaultSecurityConfig() SecurityConfig {
	return SecurityConfig{
		Initialized:      true,
		IgnorePrivateIPs: true,
		RDP: JailPolicy{
			Enabled:            true,
			FindTimeSeconds:    600,
			MaxRetry:           5,
			BanDurationSeconds: 0,
			BlockScope:         "all",
			FirewallSync:       true,
		},
		SSH: JailPolicy{
			Enabled:            true,
			FindTimeSeconds:    300,
			MaxRetry:           5,
			BanDurationSeconds: 0,
			BlockScope:         "all",
			FirewallSync:       true,
		},
		Panel: JailPolicy{
			Enabled:            true,
			FindTimeSeconds:    300,
			MaxRetry:           5,
			BanDurationSeconds: 0,
			BlockScope:         "all",
			FirewallSync:       syncPanelBans,
		},
	}
}

type ProxyConfig struct {
	Mode string `json:"mode"` // "auto", "custom", "direct"
	URL  string `json:"url"`  // e.g. "http://127.0.0.1:7897" or "socks5://127.0.0.1:7897"
}

type AuthConfig struct {
	Initialized   bool   `json:"initialized"`
	Username      string `json:"username"`
	PasswordHash  string `json:"passwordHash"`
	JWTSecret     string `json:"jwtSecret"`
	TokenTTLHours int    `json:"tokenTtlHours"`
}

type NginxSettings struct {
	AutoStart  bool   `json:"autoStart"`
	CustomPath string `json:"customPath"` // optional override; empty uses embedded nginx
}

type SSHConfig struct {
	Enabled      bool   `json:"enabled"`
	AutoStart    bool   `json:"autoStart"`
	ListenAddr   string `json:"listenAddr"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	PasswordHash string `json:"passwordHash"`
	DefaultShell string `json:"defaultShell"` // "powershell" or "cmd"
	WorkDir      string `json:"workDir"`      // default working directory for SSH/SFTP/Web Terminal
	EnableSFTP   bool   `json:"enableSftp"`
}

type ProxySite struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Enabled           bool      `json:"enabled"`
	Domains           []string  `json:"domains"`
	ListenPort        int       `json:"listenPort"`
	Upstream          string    `json:"upstream"`
	Type              string    `json:"type,omitempty"` // "" 和 "proxy" 为反向代理，"static" 为静态网站
	RootDir           string    `json:"rootDir,omitempty"`
	IndexFiles        []string  `json:"indexFiles,omitempty"`
	SPAFallback       bool      `json:"spaFallback,omitempty"`
	SSL               bool      `json:"ssl"`
	CertID            string    `json:"certId"`
	ForceHTTPS        bool      `json:"forceHttps"`
	WebSocket         bool      `json:"webSocket"`
	RealIPHeaders     bool      `json:"realIpHeaders"`
	ClientMaxBodySize string    `json:"clientMaxBodySize"`
	CustomConfig      string    `json:"customConfig"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type DNSAccount struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Provider  string            `json:"provider"` // "cloudflare", "alidns"
	Config    map[string]string `json:"config"`   // cloudflare: apiToken; alidns: accessKeyId, accessKeySecret
	Remark    string            `json:"remark,omitempty"`
	CreatedAt time.Time         `json:"createdAt"`
	UpdatedAt time.Time         `json:"updatedAt"`
}

type Certificate struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	Source             string            `json:"source"` // "manual" or "acme"
	Domains            []string          `json:"domains"`
	Issuer             string            `json:"issuer"`
	NotBefore          time.Time         `json:"notBefore"`
	NotAfter           time.Time         `json:"notAfter"`
	CertPath           string            `json:"certPath"`
	KeyPath            string            `json:"keyPath"`
	ACMEEmail          string            `json:"acmeEmail,omitempty"`
	ACMEChallenge      string            `json:"acmeChallenge,omitempty"` // "http01", "cloudflare", "alidns"
	DNSAccountID       string            `json:"dnsAccountId,omitempty"`
	DNSAccountName     string            `json:"dnsAccountName,omitempty"`
	ACMEStaging        bool              `json:"acmeStaging,omitempty"`
	ACMEProviderConfig map[string]string `json:"acmeProviderConfig,omitempty"`
	AutoRenew          bool              `json:"autoRenew"`
	LastRenewAt        *time.Time        `json:"lastRenewAt,omitempty"`
	LastError          string            `json:"lastError,omitempty"`
	CreatedAt          time.Time         `json:"createdAt"`
	UpdatedAt          time.Time         `json:"updatedAt"`
}

type FirewallRule struct {
	Backend       string    `json:"backend,omitempty"`
	ID            string    `json:"id"`
	WinRuleName   string    `json:"winRuleName"`
	Name          string    `json:"name"`
	Protocol      string    `json:"protocol"`      // "TCP", "UDP", "Any"
	Port          string    `json:"port"`          // e.g. "80", "8000-8010"
	Action        string    `json:"action"`        // "Allow", "Block"
	RemoteAddress string    `json:"remoteAddress"` // "Any" or comma-separated IPs/CIDRs
	Enabled       bool      `json:"enabled"`
	Remark        string    `json:"remark"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func DefaultPanelConfig(jwtSecret string) PanelConfig {
	return PanelConfig{
		ListenAddr: defaultListenAddr(),
		Port:       8900,
		Auth: AuthConfig{
			Initialized:   false,
			JWTSecret:     jwtSecret,
			TokenTTLHours: 24,
		},
		Nginx: NginxSettings{
			AutoStart: startNginx,
		},
		SSH: SSHConfig{
			Enabled:      false,
			AutoStart:    false,
			ListenAddr:   defaultListenAddr(),
			Port:         2222,
			Username:     "admin",
			DefaultShell: defaultShell,
			WorkDir:      defaultWorkDir,
			EnableSFTP:   true,
		},
		Proxy: ProxyConfig{
			Mode: "auto",
		},
		Security: DefaultSecurityConfig(),
	}
}
