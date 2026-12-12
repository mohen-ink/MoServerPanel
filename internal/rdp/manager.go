//go:build windows

package rdp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	gnet "github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

const (
	regTerminalServerPath = `SYSTEM\CurrentControlSet\Control\Terminal Server`
	regRDPTcpPath         = `SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp`
	termServiceName       = "TermService"
	defaultRDPPort        = 3389
)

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

type Manager struct {
	store         *config.Store
	fwMgr         *firewall.Manager
	onPortChanged func(newPort int)
}

func NewManager(store *config.Store, fwMgr *firewall.Manager) *Manager {
	return &Manager{
		store: store,
		fwMgr: fwMgr,
	}
}

func (m *Manager) SetPortChangedHook(fn func(newPort int)) {
	m.onPortChanged = fn
}

// ReadPort reads the configured RDP PortNumber from Windows Registry (defaults to 3389).
func ReadPort() int {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, regRDPTcpPath, registry.QUERY_VALUE)
	if err != nil {
		return defaultRDPPort
	}
	defer k.Close()

	val, _, err := k.GetIntegerValue("PortNumber")
	if err != nil || val < 1 || val > 65535 {
		return defaultRDPPort
	}
	return int(val)
}

// ReadEnabled reports whether Remote Desktop connections are enabled (fDenyTSConnections == 0).
func ReadEnabled() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, regTerminalServerPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()

	val, _, err := k.GetIntegerValue("fDenyTSConnections")
	if err != nil {
		return false
	}
	return val == 0
}

func (m *Manager) RDPPort() int {
	return ReadPort()
}

func (m *Manager) Status() Status {
	port := ReadPort()
	enabled := ReadEnabled()
	svcStatus, pid := queryTermService()
	listening := findListeningPortsForPID(pid)
	sessions, err := ListSessions()
	if err != nil {
		sessions = []SessionInfo{}
	}

	pendingRestart := false
	if enabled && svcStatus == "running" && len(listening) > 0 {
		found := false
		for _, lp := range listening {
			if lp == port {
				found = true
				break
			}
		}
		pendingRestart = !found
	}

	activeCount := 0
	for _, s := range sessions {
		if s.State == "active" || s.State == "connected" {
			activeCount++
		}
	}

	f2bEnabled := false
	if m.store != nil {
		f2bEnabled = m.store.GetConfig().Security.RDP.Enabled
	}

	return Status{
		Enabled:            enabled,
		Port:               port,
		ListeningPorts:     listening,
		PortPendingRestart: pendingRestart,
		ServiceStatus:      svcStatus,
		IsAdmin:            sysinfo.IsElevated(),
		ActiveSessionCount: activeCount,
		Sessions:           sessions,
		Fail2BanEnabled:    f2bEnabled,
	}
}

func (m *Manager) ChangePort(ctx context.Context, in ChangePortInput) (ChangePortResult, error) {
	if !sysinfo.IsElevated() {
		return ChangePortResult{}, errors.New("修改 RDP 端口需要管理员权限，请以管理员身份运行或安装为 Windows 服务")
	}
	if in.Port < 1 || in.Port > 65535 {
		return ChangePortResult{}, errors.New("RDP 端口必须在 1-65535 之间")
	}
	if m.store != nil {
		cfg := m.store.GetConfig()
		if in.Port == cfg.Port {
			return ChangePortResult{}, fmt.Errorf("端口 %d 与面板监听端口冲突，请选择其他端口", in.Port)
		}
		if cfg.SSH.Enabled && in.Port == cfg.SSH.Port {
			return ChangePortResult{}, fmt.Errorf("端口 %d 与面板内置 SSH 端口冲突，请选择其他端口", in.Port)
		}
	}

	oldPort := ReadPort()
	if oldPort == in.Port {
		return ChangePortResult{
			OldPort: oldPort,
			NewPort: in.Port,
			Message: fmt.Sprintf("当前 RDP 端口已是 %d，无需修改", in.Port),
		}, nil
	}

	// Step 1: Add Windows Firewall Allow rule for the new port BEFORE switching registry/service
	// so the administrator is never locked out.
	fwCreated := false
	if in.AllowFirewall && m.fwMgr != nil {
		if !m.hasAllowRuleForPort(in.Port) {
			if _, err := m.fwMgr.CreateRule(ctx, firewall.RuleInput{
				Name:          fmt.Sprintf("RDP-%d", in.Port),
				Protocol:      "Any",
				Port:          strconv.Itoa(in.Port),
				Action:        "Allow",
				RemoteAddress: "Any",
				Enabled:       true,
				Remark:        fmt.Sprintf("放行自定义远程桌面 RDP 端口 (原端口 %d)", oldPort),
			}); err != nil {
				return ChangePortResult{}, fmt.Errorf("为新端口 %d 创建防火墙放行规则失败，已中止端口修改以防锁死: %w", in.Port, err)
			}
			fwCreated = true
		}
	}

	// Step 2: Update Registry PortNumber (REG_DWORD)
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, regRDPTcpPath, registry.SET_VALUE)
	if err != nil {
		return ChangePortResult{}, fmt.Errorf("打开 RDP 注册表项失败: %w", err)
	}
	writeErr := k.SetDWordValue("PortNumber", uint32(in.Port))
	_ = k.Close()
	if writeErr != nil {
		return ChangePortResult{}, fmt.Errorf("写入 RDP 端口注册表失败: %w", writeErr)
	}

	// Step 3: Notify Fail2Ban so any port-scoped RDP ban rules follow the new port.
	if m.onPortChanged != nil {
		m.onPortChanged(in.Port)
	}

	// Step 4: Optionally restart TermService immediately.
	restarted := false
	if in.RestartService {
		if err := m.RestartTermService(ctx); err != nil {
			return ChangePortResult{
				OldPort:             oldPort,
				NewPort:             in.Port,
				FirewallRuleCreated: fwCreated,
				ServiceRestarted:    false,
				PendingRestart:      true,
				Message:             fmt.Sprintf("端口已修改为 %d，但自动重启远程桌面服务失败（%v），请手动重启服务或服务器后生效", in.Port, err),
			}, nil
		}
		restarted = true
	}

	msg := fmt.Sprintf("RDP 端口已从 %d 修改为 %d", oldPort, in.Port)
	if fwCreated {
		msg += "，并已自动放行新端口防火墙规则"
	}
	if restarted {
		msg += "，远程桌面服务已重启并生效"
	} else {
		msg += "，请重启远程桌面服务（TermService）后生效"
	}

	return ChangePortResult{
		OldPort:             oldPort,
		NewPort:             in.Port,
		FirewallRuleCreated: fwCreated,
		ServiceRestarted:    restarted,
		PendingRestart:      !restarted,
		Message:             msg,
	}, nil
}

// RestartTermService cleanly restarts TermService along with any running dependent services
// (such as UmRdpService) so registry port changes take effect immediately.
func (m *Manager) RestartTermService(ctx context.Context) error {
	if !sysinfo.IsElevated() {
		return errors.New("重启远程桌面服务需要管理员权限")
	}

	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接 Windows 服务管理器失败: %w", err)
	}
	defer scm.Disconnect()

	termSvc, err := scm.OpenService(termServiceName)
	if err != nil {
		return fmt.Errorf("打开远程桌面服务 (%s) 失败: %w", termServiceName, err)
	}
	defer termSvc.Close()

	// Stop active dependent services first (e.g. UmRdpService) to avoid ERROR_DEPENDENT_SERVICES_RUNNING.
	deps, _ := termSvc.ListDependentServices(svc.Active)
	stoppedDeps := make([]string, 0, len(deps))
	for _, depName := range deps {
		ds, openErr := scm.OpenService(depName)
		if openErr != nil {
			continue
		}
		if _, ctrlErr := ds.Control(svc.Stop); ctrlErr == nil {
			waitServiceState(ctx, ds, svc.Stopped, 12*time.Second)
			stoppedDeps = append(stoppedDeps, depName)
		}
		ds.Close()
	}

	// Stop TermService if running
	if st, qErr := termSvc.Query(); qErr == nil && st.State != svc.Stopped {
		if _, err := termSvc.Control(svc.Stop); err != nil {
			return fmt.Errorf("停止 TermService 失败: %w", err)
		}
		if err := waitServiceState(ctx, termSvc, svc.Stopped, 15*time.Second); err != nil {
			return fmt.Errorf("等待 TermService 停止超时: %w", err)
		}
	}

	// Start TermService
	if err := termSvc.Start(); err != nil {
		return fmt.Errorf("启动 TermService 失败: %w", err)
	}
	if err := waitServiceState(ctx, termSvc, svc.Running, 15*time.Second); err != nil {
		return fmt.Errorf("等待 TermService 启动超时: %w", err)
	}

	// Restart previously active dependent services (best effort)
	for _, depName := range stoppedDeps {
		if ds, openErr := scm.OpenService(depName); openErr == nil {
			_ = ds.Start()
			ds.Close()
		}
	}

	return nil
}

func (m *Manager) DisconnectSession(sessionID uint32) error {
	if !sysinfo.IsElevated() {
		return errors.New("断开 RDP 会话需要管理员权限")
	}
	return DisconnectSession(sessionID)
}

func (m *Manager) LogoffSession(sessionID uint32) error {
	if !sysinfo.IsElevated() {
		return errors.New("注销 RDP 会话需要管理员权限")
	}
	return LogoffSession(sessionID)
}

// LoginHistory collects recent successful and failed RDP login records directly from Windows Event Logs.
func (m *Manager) LoginHistory(limit int) []LoginHistoryEntry {
	if limit <= 0 || limit > 300 {
		limit = 100
	}

	fetchEach := min(limit*2, 250)
	entries := make([]LoginHistoryEntry, 0, limit)

	// 1. Successful RDP logins/reconnects (LocalSessionManager Event ID 21 & 25)
	if xmls, err := security.QueryEventsXML(
		security.ChannelLocalSessionManager,
		"*[System[(EventID=21 or EventID=25)]]",
		fetchEach,
		true,
	); err == nil {
		for _, raw := range xmls {
			if ev, ok := security.ParseLocalSessionManagerXML(raw); ok {
				entries = append(entries, LoginHistoryEntry{
					Timestamp: ev.Timestamp,
					Success:   true,
					IP:        ev.IP,
					Username:  ev.Username,
					EventID:   ev.EventID,
					Source:    ev.Source,
					Detail:    ev.Detail,
				})
			}
		}
	}

	// 2. Failed logins from Security 4625 (LogonType 3/10)
	failed4625 := make([]security.ParsedLoginEvent, 0)
	if xmls, err := security.QueryEventsXML(
		security.ChannelSecurity,
		"*[System[(EventID=4625)]]",
		fetchEach,
		true,
	); err == nil {
		for _, raw := range xmls {
			if ev, ok := security.ParseSecurity4625XML(raw); ok {
				failed4625 = append(failed4625, ev)
				entries = append(entries, LoginHistoryEntry{
					Timestamp: ev.Timestamp,
					Success:   false,
					IP:        ev.IP,
					Username:  ev.Username,
					EventID:   ev.EventID,
					Source:    ev.Source,
					Detail:    ev.Detail,
				})
			}
		}
	}

	// 3. Failed logins from RdpCoreTS 140 (deduplicated against 4625 within 2.5s for same IP)
	if xmls, err := security.QueryEventsXML(
		security.ChannelRdpCoreTS,
		"*[System[(EventID=140)]]",
		fetchEach,
		true,
	); err == nil {
		used4625 := make([]bool, len(failed4625))
		for _, raw := range xmls {
			ev, ok := security.ParseRdpCoreTS140XML(raw)
			if !ok {
				continue
			}
			matched := false
			for i, f := range failed4625 {
				if used4625[i] || f.IP != ev.IP {
					continue
				}
				diff := ev.Timestamp.Sub(f.Timestamp)
				if diff < 0 {
					diff = -diff
				}
				if diff <= 2500*time.Millisecond {
					used4625[i] = true
					matched = true
					break
				}
			}
			if matched {
				continue
			}
			entries = append(entries, LoginHistoryEntry{
				Timestamp: ev.Timestamp,
				Success:   false,
				IP:        ev.IP,
				EventID:   ev.EventID,
				Source:    ev.Source,
				Detail:    ev.Detail,
			})
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Timestamp.After(entries[j].Timestamp)
	})
	if len(entries) > limit {
		entries = entries[:limit]
	}
	return entries
}

func (m *Manager) hasAllowRuleForPort(port int) bool {
	if m.fwMgr == nil {
		return false
	}
	portStr := strconv.Itoa(port)
	for _, r := range m.fwMgr.ListManagedRules() {
		if !r.Enabled || !strings.EqualFold(r.Action, "Allow") {
			continue
		}
		if strings.EqualFold(r.RemoteAddress, "Any") && strings.TrimSpace(r.Port) == portStr {
			return true
		}
	}
	return false
}

func queryTermService() (statusText string, pid uint32) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return "unknown", 0
	}
	defer windows.CloseServiceHandle(scm)

	namePtr, err := windows.UTF16PtrFromString(termServiceName)
	if err != nil {
		return "unknown", 0
	}
	s, err := windows.OpenService(scm, namePtr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return "not_installed", 0
	}
	defer windows.CloseServiceHandle(s)

	var ssp windows.SERVICE_STATUS_PROCESS
	var needed uint32
	err = windows.QueryServiceStatusEx(
		s,
		windows.SC_STATUS_PROCESS_INFO,
		(*byte)(unsafe.Pointer(&ssp)),
		uint32(unsafe.Sizeof(ssp)),
		&needed,
	)
	if err != nil {
		return "unknown", 0
	}
	switch ssp.CurrentState {
	case windows.SERVICE_RUNNING:
		return "running", ssp.ProcessId
	case windows.SERVICE_STOPPED:
		return "stopped", 0
	case windows.SERVICE_START_PENDING:
		return "starting", ssp.ProcessId
	case windows.SERVICE_STOP_PENDING:
		return "stopping", ssp.ProcessId
	default:
		return "unknown", ssp.ProcessId
	}
}

func findListeningPortsForPID(pid uint32) []int {
	if pid == 0 {
		return []int{}
	}
	conns, err := gnet.Connections("tcp")
	if err != nil {
		return []int{}
	}
	seen := make(map[int]bool)
	ports := make([]int, 0)
	for _, c := range conns {
		if c.Status == "LISTEN" && c.Pid == int32(pid) && c.Laddr.Port > 0 {
			p := int(c.Laddr.Port)
			if !seen[p] {
				seen[p] = true
				ports = append(ports, p)
			}
		}
	}
	sort.Ints(ports)
	return ports
}

func waitServiceState(ctx context.Context, s *mgr.Service, want svc.State, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		st, err := s.Query()
		if err == nil && st.State == want {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("等待服务状态变更超时")
}
