package docker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const DefaultNoProxy = "localhost,127.0.0.1"

type DaemonConfigView struct {
	RegistryMirrors []string `json:"registryMirrors"`
	HTTPProxy       string   `json:"httpProxy"`
	HTTPSProxy      string   `json:"httpsProxy"`
	NoProxy         string   `json:"noProxy"`
}

type DaemonConfigState struct {
	DaemonConfigView
	ConfigFile          string   `json:"configFile"`
	Exists              bool     `json:"exists"`
	SupportsJSONProxy   bool     `json:"supportsJsonProxy"`
	CustomConfigFile    bool     `json:"customConfigFile"`
	HasMirrorFlag       bool     `json:"hasMirrorFlag"`
	SystemdProxyFiles   []string `json:"systemdProxyFiles"`
	RunningContainers   int      `json:"runningContainers"`
	PanelProxyURL       string   `json:"panelProxyUrl,omitempty"`
	PanelProxyAvailable bool     `json:"panelProxyAvailable"`
	RawError            string   `json:"rawError,omitempty"`
}

type DaemonConfigUpdate struct {
	RegistryMirrors []string `json:"registryMirrors"`
	ProxyMode       string   `json:"proxyMode"` // "off" | "panel" | "custom"
	HTTPProxy       string   `json:"httpProxy"`
	HTTPSProxy      string   `json:"httpsProxy"`
	NoProxy         string   `json:"noProxy"`
	Restart         bool     `json:"restart"`
}

type InstallDockerRequest struct {
	Mirror               string   `json:"mirror"`               // "official" | "aliyun" | "tuna"
	ProxyMode            string   `json:"proxyMode"`            // "direct" | "panel" | "custom"
	ProxyURL             string   `json:"proxyUrl"`             // used when proxyMode == "custom"
	RegistryMirrors      []string `json:"registryMirrors"`      // optional post-install daemon mirrors
	ConfigureDaemonProxy bool     `json:"configureDaemonProxy"` // optional write proxy to daemon.json
	NoProxy              string   `json:"noProxy"`              // optional no-proxy for daemon.json
}

var installMirrorBases = map[string]string{
	"official": "https://download.docker.com/linux",
	"aliyun":   "https://mirrors.aliyun.com/docker-ce/linux",
	"tuna":     "https://mirrors.tuna.tsinghua.edu.cn/docker-ce/linux",
}

func InstallMirrorBase(mirror string) (string, error) {
	m := strings.ToLower(strings.TrimSpace(mirror))
	if m == "" {
		m = "official"
	}
	base, ok := installMirrorBases[m]
	if !ok {
		return "", fmt.Errorf("%w: 不支持的 Docker 安装源 %q", ErrInvalidInput, mirror)
	}
	return base, nil
}

func ParseDockerMajorVersion(version string) int {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	major, _, _ := strings.Cut(v, ".")
	n, err := strconv.Atoi(major)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func ValidateRegistryMirrors(mirrors []string) ([]string, error) {
	out := make([]string, 0, len(mirrors))
	seen := make(map[string]bool, len(mirrors))
	for _, raw := range mirrors {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if hasControlOrSpace(item) {
			return nil, fmt.Errorf("%w: 镜像源地址不能包含空白或控制字符", ErrInvalidInput)
		}
		u, err := url.Parse(item)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("%w: 无效的镜像源地址 %q（需为 http:// 或 https://）", ErrInvalidInput, item)
		}
		norm := strings.TrimRight(u.String(), "/")
		if !seen[norm] {
			seen[norm] = true
			out = append(out, norm)
		}
	}
	return out, nil
}

func ValidateProxyURL(raw string) (string, error) {
	item := strings.TrimSpace(raw)
	if item == "" {
		return "", nil
	}
	if hasControlOrSpace(item) {
		return "", fmt.Errorf("%w: 代理地址不能包含空白或控制字符", ErrInvalidInput)
	}
	if !strings.Contains(item, "://") {
		item = "http://" + item
	}
	u, err := url.Parse(item)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("%w: 无效的代理地址 %q", ErrInvalidInput, RedactProxyURL(raw))
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", fmt.Errorf("%w: 不支持的代理协议 %q（仅支持 http/https/socks5/socks5h）", ErrInvalidInput, u.Scheme)
	}
	return u.String(), nil
}

func ValidateNoProxy(raw string) (string, error) {
	item := strings.TrimSpace(raw)
	if item == "" {
		return "", nil
	}
	for _, r := range item {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' {
			return "", fmt.Errorf("%w: NO_PROXY 包含非法字符", ErrInvalidInput)
		}
	}
	return item, nil
}

func RedactProxyURL(raw string) string {
	item := strings.TrimSpace(raw)
	if item == "" {
		return ""
	}
	parseTarget := item
	if !strings.Contains(parseTarget, "://") {
		parseTarget = "http://" + parseTarget
	}
	u, err := url.Parse(parseTarget)
	if err != nil {
		if idx := strings.LastIndex(item, "@"); idx >= 0 {
			return "***@" + item[idx+1:]
		}
		return item
	}
	if u.User != nil {
		u.User = url.UserPassword("***", "***")
	}
	return u.String()
}

func APTProxyConfig(proxyURL string) (string, bool, error) {
	norm, err := ValidateProxyURL(proxyURL)
	if err != nil {
		return "", false, err
	}
	if norm == "" {
		return "", false, nil
	}
	u, err := url.Parse(norm)
	if err != nil {
		return "", false, fmt.Errorf("%w: 无效的代理地址", ErrInvalidInput)
	}
	converted := false
	if strings.EqualFold(u.Scheme, "socks5") {
		u.Scheme = "socks5h"
		converted = true
	}
	val := u.String()
	if strings.ContainsAny(val, "\"\\\r\n") {
		return "", false, fmt.Errorf("%w: 代理地址包含非法字符", ErrInvalidInput)
	}
	conf := fmt.Sprintf("Acquire::http::Proxy \"%s\";\nAcquire::https::Proxy \"%s\";\n", val, val)
	return conf, converted, nil
}

func ParseOSRelease(content string) (id, codename string) {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		switch k {
		case "ID":
			id = strings.ToLower(v)
		case "VERSION_CODENAME":
			codename = strings.ToLower(v)
		}
	}
	return id, codename
}

func ValidateInstallRequest(req InstallDockerRequest) (InstallDockerRequest, error) {
	if _, err := InstallMirrorBase(req.Mirror); err != nil {
		return InstallDockerRequest{}, err
	}
	if strings.TrimSpace(req.Mirror) == "" {
		req.Mirror = "official"
	} else {
		req.Mirror = strings.ToLower(strings.TrimSpace(req.Mirror))
	}

	mode := strings.ToLower(strings.TrimSpace(req.ProxyMode))
	if mode == "" {
		mode = "direct"
	}
	switch mode {
	case "direct":
		req.ProxyURL = ""
	case "panel":
		req.ProxyURL = ""
	case "custom":
		norm, err := ValidateProxyURL(req.ProxyURL)
		if err != nil {
			return InstallDockerRequest{}, err
		}
		if norm == "" {
			return InstallDockerRequest{}, fmt.Errorf("%w: 选择自定义代理时必须填写代理地址", ErrInvalidInput)
		}
		req.ProxyURL = norm
	default:
		return InstallDockerRequest{}, fmt.Errorf("%w: 不支持的代理模式 %q", ErrInvalidInput, req.ProxyMode)
	}
	req.ProxyMode = mode

	mirrors, err := ValidateRegistryMirrors(req.RegistryMirrors)
	if err != nil {
		return InstallDockerRequest{}, err
	}
	req.RegistryMirrors = mirrors

	noProxy, err := ValidateNoProxy(req.NoProxy)
	if err != nil {
		return InstallDockerRequest{}, err
	}
	req.NoProxy = noProxy
	return req, nil
}

func ParseDaemonConfig(raw []byte) (DaemonConfigView, error) {
	view := DaemonConfigView{RegistryMirrors: []string{}}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return view, nil
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &root); err != nil {
		return view, fmt.Errorf("daemon.json 解析失败: %w", err)
	}
	if root == nil {
		return view, nil
	}
	if mirrorsRaw, ok := root["registry-mirrors"]; ok && len(bytes.TrimSpace(mirrorsRaw)) > 0 && string(bytes.TrimSpace(mirrorsRaw)) != "null" {
		var mirrors []string
		if err := json.Unmarshal(mirrorsRaw, &mirrors); err != nil {
			return view, fmt.Errorf("daemon.json 中 registry-mirrors 格式无效: %w", err)
		}
		if mirrors != nil {
			view.RegistryMirrors = mirrors
		}
	}
	if proxiesRaw, ok := root["proxies"]; ok && len(bytes.TrimSpace(proxiesRaw)) > 0 && string(bytes.TrimSpace(proxiesRaw)) != "null" {
		var proxies map[string]json.RawMessage
		if err := json.Unmarshal(proxiesRaw, &proxies); err != nil {
			return view, fmt.Errorf("daemon.json 中 proxies 格式无效: %w", err)
		}
		decodeString := func(key string) (string, error) {
			v, exists := proxies[key]
			if !exists || string(bytes.TrimSpace(v)) == "null" {
				return "", nil
			}
			var s string
			if err := json.Unmarshal(v, &s); err != nil {
				return "", fmt.Errorf("daemon.json 中 proxies.%s 格式无效: %w", key, err)
			}
			return s, nil
		}
		var err error
		if view.HTTPProxy, err = decodeString("http-proxy"); err != nil {
			return view, err
		}
		if view.HTTPSProxy, err = decodeString("https-proxy"); err != nil {
			return view, err
		}
		if view.NoProxy, err = decodeString("no-proxy"); err != nil {
			return view, err
		}
	}
	return view, nil
}

func MergeDaemonConfig(raw []byte, view DaemonConfigView) ([]byte, error) {
	mirrors, err := ValidateRegistryMirrors(view.RegistryMirrors)
	if err != nil {
		return nil, err
	}
	httpProxy, err := ValidateProxyURL(view.HTTPProxy)
	if err != nil {
		return nil, err
	}
	httpsProxy, err := ValidateProxyURL(view.HTTPSProxy)
	if err != nil {
		return nil, err
	}
	noProxy, err := ValidateNoProxy(view.NoProxy)
	if err != nil {
		return nil, err
	}

	root := make(map[string]json.RawMessage)
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 {
		if err := json.Unmarshal(trimmed, &root); err != nil {
			return nil, fmt.Errorf("现有 daemon.json 格式损坏，拒绝覆盖: %w", err)
		}
		if root == nil {
			root = make(map[string]json.RawMessage)
		}
	}

	if len(mirrors) > 0 {
		b, err := json.Marshal(mirrors)
		if err != nil {
			return nil, err
		}
		root["registry-mirrors"] = b
	} else {
		delete(root, "registry-mirrors")
	}

	proxies := make(map[string]json.RawMessage)
	if existing, ok := root["proxies"]; ok && len(bytes.TrimSpace(existing)) > 0 && string(bytes.TrimSpace(existing)) != "null" {
		if err := json.Unmarshal(existing, &proxies); err != nil {
			return nil, fmt.Errorf("现有 daemon.json 中 proxies 字段格式损坏: %w", err)
		}
		if proxies == nil {
			proxies = make(map[string]json.RawMessage)
		}
	}
	setStringKey := func(m map[string]json.RawMessage, key, val string) {
		if val == "" {
			delete(m, key)
			return
		}
		b, _ := json.Marshal(val)
		m[key] = b
	}
	setStringKey(proxies, "http-proxy", httpProxy)
	setStringKey(proxies, "https-proxy", httpsProxy)
	if httpProxy == "" && httpsProxy == "" {
		delete(proxies, "no-proxy")
	} else {
		setStringKey(proxies, "no-proxy", noProxy)
	}
	if len(proxies) > 0 {
		b, err := json.Marshal(proxies)
		if err != nil {
			return nil, err
		}
		root["proxies"] = b
	} else {
		delete(root, "proxies")
	}

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func InspectDockerExecFlags(execStart string) (customConfigFile bool, hasMirrorFlag bool) {
	for _, tok := range strings.Fields(execStart) {
		if tok == "--config-file" || strings.HasPrefix(tok, "--config-file=") {
			customConfigFile = true
		}
		if tok == "--registry-mirror" || strings.HasPrefix(tok, "--registry-mirror=") {
			hasMirrorFlag = true
		}
	}
	return customConfigFile, hasMirrorFlag
}

func hasControlOrSpace(s string) bool {
	for _, r := range s {
		if r <= 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

var ErrDaemonConflict = errors.New("daemon.json 与当前 Docker 启动参数冲突")
