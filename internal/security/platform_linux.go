//go:build linux

package security

import (
	"context"
	"errors"
	"time"
)

const (
	f2bRuleNamePrefix          = "[MSP] Fail2Ban "
	ChannelSecurity            = "Security"
	ChannelRdpCoreTS           = "Microsoft-Windows-RemoteDesktopServices-RdpCoreTS/Operational"
	ChannelLocalSessionManager = "Microsoft-Windows-TerminalServices-LocalSessionManager/Operational"
)

type FirewallStatus struct {
	ServiceRunning bool       `json:"serviceRunning"`
	ServiceStatus  string     `json:"serviceStatus"`
	DomainEnabled  bool       `json:"domainEnabled"`
	PrivateEnabled bool       `json:"privateEnabled"`
	PublicEnabled  bool       `json:"publicEnabled"`
	ActiveProfiles []string   `json:"activeProfiles"`
	ActiveEnabled  bool       `json:"activeEnabled"`
	RuleCount      int        `json:"ruleCount"`
	LastSyncAt     *time.Time `json:"lastSyncAt,omitempty"`
	LastSyncError  string     `json:"lastSyncError,omitempty"`
}

type FirewallRuleSpec struct {
	Name            string
	Description     string
	Protocol        string
	LocalPort       string
	RemoteAddresses []string
}
type FirewallBackend interface {
	SyncRules([]FirewallRuleSpec) error
	EnableProfiles([]string) ([]string, error)
	Status() FirewallStatus
}
type COMFirewallBackend struct{}

func NewCOMFirewallBackend() *COMFirewallBackend { return &COMFirewallBackend{} }
func (*COMFirewallBackend) SyncRules([]FirewallRuleSpec) error {
	return errors.New("Linux 防火墙集成尚未启用；不会修改系统防火墙规则")
}
func (*COMFirewallBackend) EnableProfiles([]string) ([]string, error) {
	return nil, errors.New("Linux 防火墙集成尚未启用；不会修改系统防火墙配置")
}
func (*COMFirewallBackend) Status() FirewallStatus {
	return FirewallStatus{ServiceStatus: "unsupported", ActiveProfiles: []string{}, LastSyncError: "Linux 防火墙集成尚未启用"}
}

type AuditPolicyStatus struct {
	Checked                  bool   `json:"checked"`
	LogonFailureAuditEnabled bool   `json:"logonFailureAuditEnabled"`
	LogonSuccessAuditEnabled bool   `json:"logonSuccessAuditEnabled"`
	Error                    string `json:"error,omitempty"`
}

func CheckLogonAuditPolicy() AuditPolicyStatus {
	return AuditPolicyStatus{Error: "Windows 登录审核策略仅适用于 Windows"}
}
func EnableLogonFailureAudit(context.Context) error {
	return errors.New("Windows 登录审核策略仅适用于 Windows")
}
func QueryEventsXML(string, string, int, bool) ([]string, error) {
	return nil, errors.New("Windows Event Log 仅适用于 Windows")
}
func SubscribeEventsXML(ctx context.Context, _, _ string, _ func(string)) error {
	<-ctx.Done()
	return ctx.Err()
}
func startPlatformMonitors(context.Context, *Manager) {}
