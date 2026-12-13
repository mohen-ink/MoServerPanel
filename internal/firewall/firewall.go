package firewall

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

const (
	RuleGroup  = "MoServerPanel"
	RulePrefix = "MSP-"
)

var (
	ErrElevationRequired = errors.New("修改防火墙需要管理员权限或 Linux root 权限")
	portPartRegex        = regexp.MustCompile(`^\d+(-\d+)?$`)
)

type SystemRule struct {
	EditID        string `json:"editId,omitempty"`
	Family        string `json:"family,omitempty"`
	Remark        string `json:"remark,omitempty"`
	Name          string `json:"name"`
	DisplayName   string `json:"displayName"`
	Enabled       bool   `json:"enabled"`
	Action        string `json:"action"`
	Profile       string `json:"profile"`
	Group         string `json:"group"`
	Protocol      string `json:"protocol"`
	LocalPort     string `json:"localPort"`
	RemoteAddress string `json:"remoteAddress"`
	Managed       bool   `json:"managed"`
}

type RuleInput struct {
	Name          string `json:"name"`
	Protocol      string `json:"protocol"`
	Port          string `json:"port"`
	Action        string `json:"action"`
	RemoteAddress string `json:"remoteAddress"`
	Enabled       bool   `json:"enabled"`
	Remark        string `json:"remark"`
}

type Manager struct {
	mu    sync.Mutex
	store *config.Store
}

func NewManager(store *config.Store) *Manager {
	return &Manager{store: store}
}

func ValidatePortSpec(port string) (string, error) {
	port = strings.TrimSpace(port)
	if port == "" {
		return "", errors.New("端口不能为空")
	}
	parts := strings.Split(port, ",")
	cleaned := make([]string, 0, len(parts))
	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if !portPartRegex.MatchString(p) {
			return "", fmt.Errorf("无效的端口格式: %s（示例: 80、443、8000-8010 或 80,443）", p)
		}
		if strings.Contains(p, "-") {
			bounds := strings.SplitN(p, "-", 2)
			a, err1 := strconv.Atoi(bounds[0])
			b, err2 := strconv.Atoi(bounds[1])
			if err1 != nil || err2 != nil || a < 1 || a > 65535 || b < 1 || b > 65535 || a > b {
				return "", fmt.Errorf("无效的端口范围: %s（范围须在 1-65535 且起始不大于结束）", p)
			}
			cleaned = append(cleaned, fmt.Sprintf("%d-%d", a, b))
		} else {
			n, err := strconv.Atoi(p)
			if err != nil || n < 1 || n > 65535 {
				return "", fmt.Errorf("端口号超出范围: %s（须在 1-65535）", p)
			}
			cleaned = append(cleaned, strconv.Itoa(n))
		}
	}
	return strings.Join(cleaned, ","), nil
}

func ValidateProtocol(proto string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(proto)) {
	case "TCP":
		return "TCP", nil
	case "UDP":
		return "UDP", nil
	case "ANY", "BOTH", "TCP/UDP":
		return "Any", nil
	default:
		return "", fmt.Errorf("不支持的协议: %s（仅支持 TCP、UDP 或 Any）", proto)
	}
}

func ValidateAction(action string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "allow", "":
		return "Allow", nil
	case "block":
		return "Block", nil
	default:
		return "", fmt.Errorf("不支持的动作: %s（仅支持 Allow 或 Block）", action)
	}
}

func ValidateRemoteAddress(addr string) (string, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.EqualFold(addr, "any") || addr == "*" {
		return "Any", nil
	}
	parts := strings.Split(addr, ",")
	cleaned := make([]string, 0, len(parts))
	for _, raw := range parts {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if strings.Contains(p, "/") {
			prefix, err := netip.ParsePrefix(p)
			if err != nil {
				return "", fmt.Errorf("无效的网段 CIDR: %s", p)
			}
			cleaned = append(cleaned, prefix.String())
		} else {
			ip, err := netip.ParseAddr(p)
			if err != nil {
				return "", fmt.Errorf("无效的 IP 地址: %s", p)
			}
			cleaned = append(cleaned, ip.String())
		}
	}
	if len(cleaned) == 0 {
		return "Any", nil
	}
	return strings.Join(cleaned, ","), nil
}

func sanitizeText(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	runes := []rune(s)
	if len(runes) > maxLen {
		return string(runes[:maxLen])
	}
	return s
}

func (m *Manager) validateInput(in RuleInput) (RuleInput, error) {
	if allowIPBlock && in.Protocol == "IP" {
		if err := validateIPBlock(in.RemoteAddress, in.Action, in.Port); err != nil {
			return in, err
		}
		in.Name = sanitizeText(in.Name, 64)
		if in.Name == "" {
			in.Name = "手动封禁 " + in.RemoteAddress
		}
		in.Remark = sanitizeText(in.Remark, 200)
		return in, nil
	}
	port, err := ValidatePortSpec(in.Port)
	if err != nil {
		return in, err
	}
	proto, err := ValidateProtocol(in.Protocol)
	if err != nil {
		return in, err
	}
	action, err := ValidateAction(in.Action)
	if err != nil {
		return in, err
	}
	remote, err := ValidateRemoteAddress(in.RemoteAddress)
	if err != nil {
		return in, err
	}
	name := sanitizeText(in.Name, 64)
	if name == "" {
		name = fmt.Sprintf("%s %s (%s)", action, port, proto)
	}
	remark := sanitizeText(in.Remark, 200)
	return RuleInput{
		Name:          name,
		Protocol:      proto,
		Port:          port,
		Action:        action,
		RemoteAddress: remote,
		Enabled:       in.Enabled,
		Remark:        remark,
	}, nil
}

func validateIPBlock(source, action, port string) error {
	if action != "Block" || port != "*" {
		return errors.New("IP 规则仅支持全端口封禁")
	}
	prefix, err := netip.ParsePrefix(source)
	if err != nil {
		addr, err := netip.ParseAddr(source)
		if err != nil || addr.Zone() != "" {
			return errors.New("请填写单个 IP 或 CIDR")
		}
		prefix = netip.PrefixFrom(addr, addr.BitLen())
	}
	if prefix.Bits() == 0 || prefix.Masked() != prefix || prefix.Addr().IsUnspecified() || prefix.Addr().Is4In6() || prefix.Addr().IsLoopback() || prefix.Contains(netip.MustParseAddr("127.0.0.1")) || prefix.Contains(netip.IPv6Loopback()) {
		return errors.New("拒绝封禁全网、本机、映射地址或未对齐网段")
	}
	return nil
}

func (m *Manager) ListManagedRules() []config.FirewallRule {
	return m.store.ListFirewallRules()
}

// EnsureTCPPortAllowed ensures an enabled public TCP Allow rule exists for port.
// Returns (false, nil) when the port is already covered by an existing managed rule.
func (m *Manager) EnsureTCPPortAllowed(ctx context.Context, port int, ruleName, remark string) (bool, error) {
	if port < 1 || port > 65535 {
		return false, fmt.Errorf("端口号超出范围: %d（须在 1-65535）", port)
	}
	if m.HasPublicAllowRule("TCP", port) {
		return false, nil
	}
	if strings.TrimSpace(ruleName) == "" {
		ruleName = fmt.Sprintf("Allow-TCP-%d", port)
	}
	if _, err := m.CreateRule(ctx, RuleInput{
		Name:          ruleName,
		Protocol:      "TCP",
		Port:          strconv.Itoa(port),
		Action:        "Allow",
		RemoteAddress: "Any",
		Enabled:       true,
		Remark:        remark,
	}); err != nil {
		return false, err
	}
	return true, nil
}

func (m *Manager) CreateRule(ctx context.Context, raw RuleInput) (config.FirewallRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !CanManageSystemFirewall() {
		return config.FirewallRule{}, ErrElevationRequired
	}
	in, err := m.validateInput(raw)
	if err != nil {
		return config.FirewallRule{}, err
	}

	id := config.GenerateID()
	now := time.Now()
	rule := config.FirewallRule{
		ID:            id,
		WinRuleName:   RulePrefix + id,
		Name:          in.Name,
		Protocol:      in.Protocol,
		Port:          in.Port,
		Action:        in.Action,
		RemoteAddress: in.RemoteAddress,
		Enabled:       in.Enabled,
		Remark:        in.Remark,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if err := m.replaceRule(ctx, nil, &rule); err != nil {
		return config.FirewallRule{}, err
	}

	if err := m.store.SaveFirewallRules(func(rules []config.FirewallRule) ([]config.FirewallRule, error) {
		return append(rules, rule), nil
	}); err != nil {
		return config.FirewallRule{}, errors.Join(err, m.replaceRule(context.Background(), &rule, nil))
	}
	return rule, nil
}

func (m *Manager) UpdateRule(ctx context.Context, id string, raw RuleInput) (config.FirewallRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updateRule(ctx, id, raw)
}

func (m *Manager) updateRule(ctx context.Context, id string, raw RuleInput) (config.FirewallRule, error) {
	if !CanManageSystemFirewall() {
		return config.FirewallRule{}, ErrElevationRequired
	}
	existing, ok := m.store.GetFirewallRule(id)
	if !ok {
		return config.FirewallRule{}, errors.New("规则不存在")
	}
	in, err := m.validateInput(raw)
	if err != nil {
		return config.FirewallRule{}, err
	}

	updated := existing
	updated.Name = in.Name
	updated.Protocol = in.Protocol
	updated.Port = in.Port
	updated.Action = in.Action
	updated.RemoteAddress = in.RemoteAddress
	updated.Enabled = in.Enabled
	updated.Remark = in.Remark
	updated.UpdatedAt = time.Now()

	if err := m.replaceRule(ctx, &existing, &updated); err != nil {
		return config.FirewallRule{}, err
	}

	if err := m.store.SaveFirewallRules(func(rules []config.FirewallRule) ([]config.FirewallRule, error) {
		for i := range rules {
			if rules[i].ID == id {
				rules[i] = updated
				return rules, nil
			}
		}
		return rules, errors.New("规则不存在")
	}); err != nil {
		return config.FirewallRule{}, errors.Join(err, m.replaceRule(context.Background(), &updated, &existing))
	}

	return updated, nil
}

func (m *Manager) ToggleRule(ctx context.Context, id string, enabled bool) (config.FirewallRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.store.GetFirewallRule(id)
	if !ok {
		return config.FirewallRule{}, errors.New("规则不存在")
	}
	return m.updateRule(ctx, id, RuleInput{
		Name:          existing.Name,
		Protocol:      existing.Protocol,
		Port:          existing.Port,
		Action:        existing.Action,
		RemoteAddress: existing.RemoteAddress,
		Enabled:       enabled,
		Remark:        existing.Remark,
	})
}

func (m *Manager) DeleteRule(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !CanManageSystemFirewall() {
		return ErrElevationRequired
	}
	existing, ok := m.store.GetFirewallRule(id)
	if !ok {
		return errors.New("规则不存在")
	}
	if err := m.replaceRule(ctx, &existing, nil); err != nil {
		return err
	}
	err := m.store.SaveFirewallRules(func(rules []config.FirewallRule) ([]config.FirewallRule, error) {
		out := make([]config.FirewallRule, 0, len(rules))
		for _, r := range rules {
			if r.ID != id {
				out = append(out, r)
			}
		}
		return out, nil
	})
	if err != nil {
		return errors.Join(err, m.replaceRule(context.Background(), nil, &existing))
	}
	return nil
}

func (m *Manager) ListSystemInboundRules(ctx context.Context) ([]SystemRule, error) {
	return listPlatformSystemRules(ctx)
}
