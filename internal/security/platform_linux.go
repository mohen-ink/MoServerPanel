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
type journalBackend struct{}

const nativeSync = false

func platformFirewall() FirewallBackend { return journalBackend{} }
func (journalBackend) SyncRules([]FirewallRuleSpec) error {
	return errors.New("fail2ban 通过日志独立管理封禁，不接受 Windows 同步规则")
}
func (journalBackend) EnableProfiles([]string) ([]string, error) {
	return nil, errors.New("Linux 不支持切换全局防火墙策略；请通过系统防火墙管理端配置")
}
func (journalBackend) Status() FirewallStatus {
	status := LinuxFail2BanStatus(context.Background())
	state := "not_installed"
	if status.Installed {
		state = "unavailable"
	}
	if status.Active {
		state = "running"
	}
	return FirewallStatus{ServiceStatus: state, ServiceRunning: status.Active, ActiveEnabled: status.Managed, ActiveProfiles: status.Jails, LastSyncError: status.Error}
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
func SubscribeEventsXML(context.Context, string, string, func(string)) error {
	return errors.New("Windows Event Log 仅适用于 Windows")
}
func CanSyncSecurityFirewall() bool { return false }
