//go:build linux

package rdp

import (
	"context"
	"errors"
	"time"

	"win-server-panel/internal/config"
	"win-server-panel/internal/firewall"
)

var errUnsupported = errors.New("RDP 管理仅支持 Windows")

type Status struct {
	Enabled            bool          `json:"enabled"`
	Port               int           `json:"port"`
	ListeningPorts     []int         `json:"listeningPorts"`
	PortPendingRestart bool          `json:"portPendingRestart"`
	ServiceStatus      string        `json:"serviceStatus"`
	IsAdmin            bool          `json:"isAdmin"`
	ActiveSessionCount int           `json:"activeSessionCount"`
	Sessions           []SessionInfo `json:"sessions"`
	Fail2BanEnabled    bool          `json:"fail2banEnabled"`
}

type ChangePortInput struct {
	Port           int  `json:"port"`
	AllowFirewall  bool `json:"allowFirewall"`
	RestartService bool `json:"restartService"`
}
type ChangePortResult struct {
	OldPort             int    `json:"oldPort"`
	NewPort             int    `json:"newPort"`
	FirewallRuleCreated bool   `json:"firewallRuleCreated"`
	ServiceRestarted    bool   `json:"serviceRestarted"`
	PendingRestart      bool   `json:"pendingRestart"`
	Message             string `json:"message"`
}
type LoginHistoryEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Success   bool      `json:"success"`
	IP        string    `json:"ip"`
	Username  string    `json:"username,omitempty"`
	EventID   int       `json:"eventId"`
	Source    string    `json:"source"`
	Detail    string    `json:"detail"`
}
type SessionInfo struct {
	SessionID     uint32 `json:"sessionId"`
	Username      string `json:"username"`
	Domain        string `json:"domain,omitempty"`
	StationName   string `json:"stationName"`
	State         string `json:"state"`
	StateLabel    string `json:"stateLabel"`
	ClientName    string `json:"clientName,omitempty"`
	ClientAddress string `json:"clientAddress,omitempty"`
	Protocol      string `json:"protocol,omitempty"`
}
type LockoutPolicy struct {
	Enabled                  bool `json:"enabled"`
	Threshold                int  `json:"threshold"`
	DurationMinutes          int  `json:"durationMinutes"`
	ObservationWindowMinutes int  `json:"observationWindowMinutes"`
}
type LocalUserInfo struct {
	Username   string     `json:"username"`
	FullName   string     `json:"fullName,omitempty"`
	Comment    string     `json:"comment,omitempty"`
	IsAdmin    bool       `json:"isAdmin"`
	Enabled    bool       `json:"enabled"`
	Locked     bool       `json:"locked"`
	BadPwCount uint32     `json:"badPwCount"`
	LastLogon  *time.Time `json:"lastLogon,omitempty"`
}
type AccountsOverview struct {
	Policy      LockoutPolicy   `json:"policy"`
	Users       []LocalUserInfo `json:"users"`
	LockedCount int             `json:"lockedCount"`
	IsAdmin     bool            `json:"isAdmin"`
}
type Manager struct{}

func NewManager(_ *config.Store, _ *firewall.Manager) *Manager { return &Manager{} }
func (*Manager) SetPortChangedHook(func(int))                  {}
func ReadPort() int                                            { return 0 }
func ReadEnabled() bool                                        { return false }
func (*Manager) RDPPort() int                                  { return 0 }
func (*Manager) Status() Status {
	return Status{Enabled: false, ServiceStatus: "unsupported", IsAdmin: false, ListeningPorts: []int{}, Sessions: []SessionInfo{}}
}
func (*Manager) ChangePort(context.Context, ChangePortInput) (ChangePortResult, error) {
	return ChangePortResult{}, errUnsupported
}
func (*Manager) RestartTermService(context.Context) error { return errUnsupported }
func (*Manager) DisconnectSession(uint32) error           { return errUnsupported }
func (*Manager) LogoffSession(uint32) error               { return errUnsupported }
func (*Manager) LoginHistory(int) []LoginHistoryEntry     { return []LoginHistoryEntry{} }
func (*Manager) AccountsOverview() (AccountsOverview, error) {
	return AccountsOverview{}, errUnsupported
}
func (*Manager) UpdateLockoutPolicy(LockoutPolicy) (LockoutPolicy, error) {
	return LockoutPolicy{}, errUnsupported
}
func (*Manager) UnlockLocalUser(string) error  { return errUnsupported }
func ListSessions() ([]SessionInfo, error)     { return nil, errUnsupported }
func GetLockoutPolicy() (LockoutPolicy, error) { return LockoutPolicy{}, errUnsupported }
func ListLocalUsers() ([]LocalUserInfo, error) { return nil, errUnsupported }
