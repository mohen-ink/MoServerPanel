//go:build windows

package security

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

const (
	f2bRuleNamePrefix = "[MSP] Fail2Ban "

	// Windows INetFwRule / INetFwPolicy2 constants
	netFwRuleDirIn      = 1
	netFwActionBlock    = 0
	netFwProfile2Domain = 1
	netFwProfile2Priv   = 2
	netFwProfile2Public = 4
	netFwProfile2All    = 0x7fffffff
	netFwProtoTCP       = 6
	netFwProtoUDP       = 17
	netFwProtoAny       = 256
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
	Protocol        string // "Any", "TCP", "UDP"
	LocalPort       string // empty when Protocol == "Any"
	RemoteAddresses []string
}

type FirewallBackend interface {
	SyncRules(specs []FirewallRuleSpec) error
	EnableProfiles(profiles []string) ([]string, error)
	Status() FirewallStatus
}

// COMFirewallBackend drives Windows Defender Firewall directly via HNetCfg.FwPolicy2 COM API.
type COMFirewallBackend struct {
	mu            sync.Mutex
	lastSyncAt    *time.Time
	lastSyncError string
}

func NewCOMFirewallBackend() *COMFirewallBackend {
	return &COMFirewallBackend{}
}

// runInCOMThread executes fn on a dedicated OS-locked MTA thread so COM apartment
// initialization never collides with caller threads.
func runInCOMThread(fn func() error) error {
	errCh := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
		if err != nil {
			// S_FALSE (1) means COM was already initialized on this thread with same model.
			var oleErr *ole.OleError
			if !errors.As(err, &oleErr) || oleErr.Code() != 1 {
				errCh <- fmt.Errorf("COM 初始化失败: %w", err)
				return
			}
		}
		defer ole.CoUninitialize()

		errCh <- fn()
	}()
	return <-errCh
}

func queryMpsSvcStatus() (running bool, statusText string) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, "unknown"
	}
	defer windows.CloseServiceHandle(scm)

	namePtr, err := windows.UTF16PtrFromString("MpsSvc")
	if err != nil {
		return false, "unknown"
	}
	s, err := windows.OpenService(scm, namePtr, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		return false, "not_found"
	}
	defer windows.CloseServiceHandle(s)

	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(s, &st); err != nil {
		return false, "unknown"
	}
	switch st.CurrentState {
	case windows.SERVICE_RUNNING:
		return true, "running"
	case windows.SERVICE_STOPPED:
		return false, "stopped"
	case windows.SERVICE_START_PENDING:
		return false, "starting"
	case windows.SERVICE_STOP_PENDING:
		return false, "stopping"
	default:
		return false, "unknown"
	}
}

func (b *COMFirewallBackend) Status() FirewallStatus {
	b.mu.Lock()
	lastAt := b.lastSyncAt
	lastErr := b.lastSyncError
	b.mu.Unlock()

	svcRunning, svcText := queryMpsSvcStatus()
	status := FirewallStatus{
		ServiceRunning: svcRunning,
		ServiceStatus:  svcText,
		ActiveProfiles: []string{},
		LastSyncAt:     lastAt,
		LastSyncError:  lastErr,
	}

	_ = runInCOMThread(func() error {
		unk, err := oleutil.CreateObject("HNetCfg.FwPolicy2")
		if err != nil {
			return err
		}
		defer unk.Release()

		policy, err := unk.QueryInterface(ole.IID_IDispatch)
		if err != nil {
			return err
		}
		defer policy.Release()

		getBool := func(profile int) bool {
			v, err := oleutil.GetProperty(policy, "FirewallEnabled", profile)
			if err != nil {
				return false
			}
			defer v.Clear()
			if val, ok := v.Value().(bool); ok {
				return val
			}
			return v.Val != 0
		}

		status.DomainEnabled = getBool(netFwProfile2Domain)
		status.PrivateEnabled = getBool(netFwProfile2Priv)
		status.PublicEnabled = getBool(netFwProfile2Public)

		// If service query returned unknown (e.g. non-admin SCM), COM query succeeding proves MpsSvc is up.
		if status.ServiceStatus == "unknown" {
			status.ServiceRunning = true
			status.ServiceStatus = "running"
		}

		var mask int64
		if curV, err := oleutil.GetProperty(policy, "CurrentProfileTypes"); err == nil {
			mask = curV.Val
			curV.Clear()
		}

		allActiveOn := true
		hasActive := false
		if mask&netFwProfile2Domain != 0 {
			hasActive = true
			status.ActiveProfiles = append(status.ActiveProfiles, "Domain")
			if !status.DomainEnabled {
				allActiveOn = false
			}
		}
		if mask&netFwProfile2Priv != 0 {
			hasActive = true
			status.ActiveProfiles = append(status.ActiveProfiles, "Private")
			if !status.PrivateEnabled {
				allActiveOn = false
			}
		}
		if mask&netFwProfile2Public != 0 {
			hasActive = true
			status.ActiveProfiles = append(status.ActiveProfiles, "Public")
			if !status.PublicEnabled {
				allActiveOn = false
			}
		}
		if hasActive {
			status.ActiveEnabled = status.ServiceRunning && allActiveOn
		} else {
			status.ActiveEnabled = status.ServiceRunning && (status.DomainEnabled || status.PrivateEnabled || status.PublicEnabled)
		}

		// Count managed Fail2Ban rules
		if rulesV, err := oleutil.GetProperty(policy, "Rules"); err == nil {
			rulesDisp := rulesV.ToIDispatch()
			if rulesDisp != nil {
				_ = oleutil.ForEach(rulesDisp, func(item *ole.VARIANT) error {
					defer item.Clear()
					ruleDisp := item.ToIDispatch()
					if ruleDisp == nil {
						return nil
					}
					if isManagedF2BRule(ruleDisp) {
						status.RuleCount++
					}
					return nil
				})
			}
			rulesV.Clear()
		}
		return nil
	})

	return status
}

func ensureMpsSvcRunning() error {
	running, _ := queryMpsSvcStatus()
	if running {
		return nil
	}
	scm, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("连接服务管理器启动 MpsSvc 失败: %w", err)
	}
	defer scm.Disconnect()

	s, err := scm.OpenService("MpsSvc")
	if err != nil {
		return fmt.Errorf("打开 Windows 防火墙服务 (MpsSvc) 失败: %w", err)
	}
	defer s.Close()

	if st, err := s.Query(); err == nil && st.State == svc.Running {
		return nil
	}
	if err := s.Start(); err != nil {
		return fmt.Errorf("启动 Windows 防火墙服务 (MpsSvc) 失败: %w", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if st, err := s.Query(); err == nil && st.State == svc.Running {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return errors.New("等待 Windows 防火墙服务 (MpsSvc) 启动超时")
}

// EnableProfiles enables the requested Windows Firewall profile(s) via HNetCfg.FwPolicy2 COM API.
// Accepted values: empty or ["active"] enables all currently active network profiles;
// ["all"] enables Domain, Private, and Public; or explicit names ["Domain", "Private", "Public"].
func (b *COMFirewallBackend) EnableProfiles(profiles []string) ([]string, error) {
	if !sysinfo.IsElevated() {
		return nil, firewall.ErrElevationRequired
	}
	if err := ensureMpsSvcRunning(); err != nil {
		return nil, err
	}

	var enabledNames []string
	err := runInCOMThread(func() error {
		unk, err := oleutil.CreateObject("HNetCfg.FwPolicy2")
		if err != nil {
			return fmt.Errorf("打开 Windows 防火墙策略失败: %w", err)
		}
		defer unk.Release()

		policy, err := unk.QueryInterface(ole.IID_IDispatch)
		if err != nil {
			return fmt.Errorf("获取防火墙接口失败: %w", err)
		}
		defer policy.Release()

		targetMask := int64(0)
		wantActive := len(profiles) == 0
		for _, p := range profiles {
			switch strings.ToLower(strings.TrimSpace(p)) {
			case "", "active":
				wantActive = true
			case "all":
				targetMask |= netFwProfile2Domain | netFwProfile2Priv | netFwProfile2Public
			case "domain":
				targetMask |= netFwProfile2Domain
			case "private":
				targetMask |= netFwProfile2Priv
			case "public":
				targetMask |= netFwProfile2Public
			default:
				return fmt.Errorf("不支持的防火墙配置集: %s", p)
			}
		}

		if wantActive {
			if curV, err := oleutil.GetProperty(policy, "CurrentProfileTypes"); err == nil {
				targetMask |= curV.Val
				curV.Clear()
			}
		}
		// Fallback to Public if active mask is empty
		if targetMask&(netFwProfile2Domain|netFwProfile2Priv|netFwProfile2Public) == 0 {
			targetMask = netFwProfile2Public
		}

		type profileDef struct {
			bit  int64
			name string
		}
		defs := []profileDef{
			{netFwProfile2Domain, "Domain"},
			{netFwProfile2Priv, "Private"},
			{netFwProfile2Public, "Public"},
		}
		for _, d := range defs {
			if targetMask&d.bit == 0 {
				continue
			}
			v, err := oleutil.PutProperty(policy, "FirewallEnabled", int(d.bit), true)
			if err != nil {
				return fmt.Errorf("开启 %s 配置集防火墙失败: %w", d.name, err)
			}
			if v != nil {
				v.Clear()
			}
			enabledNames = append(enabledNames, d.name)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return enabledNames, nil
}

func (b *COMFirewallBackend) SyncRules(specs []FirewallRuleSpec) error {
	if !sysinfo.IsElevated() {
		err := firewall.ErrElevationRequired
		b.recordSyncResult(err)
		return err
	}

	err := runInCOMThread(func() error {
		unk, err := oleutil.CreateObject("HNetCfg.FwPolicy2")
		if err != nil {
			return fmt.Errorf("打开 Windows 防火墙策略失败: %w", err)
		}
		defer unk.Release()

		policy, err := unk.QueryInterface(ole.IID_IDispatch)
		if err != nil {
			return fmt.Errorf("获取防火墙接口失败: %w", err)
		}
		defer policy.Release()

		rulesV, err := oleutil.GetProperty(policy, "Rules")
		if err != nil {
			return fmt.Errorf("获取防火墙规则集合失败: %w", err)
		}
		defer rulesV.Clear()

		rulesDisp := rulesV.ToIDispatch()
		if rulesDisp == nil {
			return errors.New("防火墙规则集合为空")
		}

		type existingRuleMeta struct {
			name        string
			protocol    int32
			localPorts  string
			remoteAddrs string
			enabled     bool
			description string
		}

		// Phase 1: snapshot all existing [MSP] Fail2Ban rules before mutating collection.
		existing := make(map[string]existingRuleMeta)
		existingNames := make([]string, 0)
		if err := oleutil.ForEach(rulesDisp, func(item *ole.VARIANT) error {
			defer item.Clear()
			rd := item.ToIDispatch()
			if rd == nil || !isManagedF2BRule(rd) {
				return nil
			}
			name := getStrProp(rd, "Name")
			if name == "" {
				return nil
			}
			existingNames = append(existingNames, name)
			existing[name] = existingRuleMeta{
				name:        name,
				protocol:    getInt32Prop(rd, "Protocol"),
				localPorts:  getStrProp(rd, "LocalPorts"),
				remoteAddrs: getStrProp(rd, "RemoteAddresses"),
				enabled:     getBoolProp(rd, "Enabled"),
				description: getStrProp(rd, "Description"),
			}
			return nil
		}); err != nil {
			return fmt.Errorf("枚举现有防火墙规则失败: %w", err)
		}

		desiredMap := make(map[string]FirewallRuleSpec, len(specs))
		for _, sp := range specs {
			desiredMap[sp.Name] = sp
		}

		// Phase 2: remove stale Fail2Ban rules.
		for _, name := range existingNames {
			if _, keep := desiredMap[name]; !keep {
				if remV, err := oleutil.CallMethod(rulesDisp, "Remove", name); err == nil {
					remV.Clear()
				}
			}
		}

		// Phase 3: create or update desired Fail2Ban rules.
		for _, sp := range specs {
			protoNum := protocolToInt(sp.Protocol)
			formattedAddrs := make([]string, 0, len(sp.RemoteAddresses))
			for _, a := range sp.RemoteAddresses {
				formattedAddrs = append(formattedAddrs, FormatWinFirewallAddr(a))
			}
			remoteStr := strings.Join(formattedAddrs, ",")

			if prev, exists := existing[sp.Name]; exists {
				// Skip COM write if rule is already completely identical.
				if prev.protocol == protoNum &&
					strings.EqualFold(prev.localPorts, sp.LocalPort) &&
					strings.EqualFold(prev.remoteAddrs, remoteStr) &&
					prev.enabled &&
					prev.description == sp.Description {
					continue
				}

				// If protocol changed, recreate cleanly to avoid LocalPorts validation errors.
				if prev.protocol != protoNum {
					if remV, err := oleutil.CallMethod(rulesDisp, "Remove", sp.Name); err == nil {
						remV.Clear()
					}
					if err := addCOMRule(rulesDisp, sp, protoNum, remoteStr); err != nil {
						return err
					}
					continue
				}

				// In-place update via Item(name).
				itemV, err := oleutil.CallMethod(rulesDisp, "Item", sp.Name)
				if err != nil {
					// Fallback: remove and recreate
					if remV, rErr := oleutil.CallMethod(rulesDisp, "Remove", sp.Name); rErr == nil {
						remV.Clear()
					}
					if err := addCOMRule(rulesDisp, sp, protoNum, remoteStr); err != nil {
						return err
					}
					continue
				}
				rd := itemV.ToIDispatch()
				updateErr := updateCOMRuleProps(rd, sp, protoNum, remoteStr)
				itemV.Clear()
				if updateErr != nil {
					return updateErr
				}
			} else {
				if err := addCOMRule(rulesDisp, sp, protoNum, remoteStr); err != nil {
					return err
				}
			}
		}

		return nil
	})

	b.recordSyncResult(err)
	return err
}

func (b *COMFirewallBackend) recordSyncResult(err error) {
	now := time.Now()
	b.mu.Lock()
	b.lastSyncAt = &now
	if err != nil {
		b.lastSyncError = err.Error()
	} else {
		b.lastSyncError = ""
	}
	b.mu.Unlock()
}

func addCOMRule(rulesDisp *ole.IDispatch, sp FirewallRuleSpec, protoNum int32, remoteStr string) error {
	ruleUnk, err := oleutil.CreateObject("HNetCfg.FWRule")
	if err != nil {
		return fmt.Errorf("创建防火墙规则对象失败: %w", err)
	}
	defer ruleUnk.Release()

	rd, err := ruleUnk.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return fmt.Errorf("获取防火墙规则接口失败: %w", err)
	}
	defer rd.Release()

	if err := putProp(rd, "Name", sp.Name); err != nil {
		return fmt.Errorf("设置规则名称失败: %w", err)
	}
	if err := putProp(rd, "Grouping", firewall.RuleGroup); err != nil {
		return fmt.Errorf("设置规则分组失败: %w", err)
	}
	if err := putProp(rd, "Direction", netFwRuleDirIn); err != nil {
		return fmt.Errorf("设置规则方向失败: %w", err)
	}
	if err := putProp(rd, "Action", netFwActionBlock); err != nil {
		return fmt.Errorf("设置规则动作失败: %w", err)
	}
	if err := putProp(rd, "Profiles", netFwProfile2All); err != nil {
		return fmt.Errorf("设置规则配置集失败: %w", err)
	}
	if err := putProp(rd, "Protocol", protoNum); err != nil {
		return fmt.Errorf("设置规则协议失败: %w", err)
	}
	if err := updateCOMRuleProps(rd, sp, protoNum, remoteStr); err != nil {
		return err
	}

	addV, err := oleutil.CallMethod(rulesDisp, "Add", rd)
	if err != nil {
		return fmt.Errorf("写入 Windows 防火墙规则 %s 失败: %w", sp.Name, err)
	}
	addV.Clear()
	return nil
}

func updateCOMRuleProps(rd *ole.IDispatch, sp FirewallRuleSpec, protoNum int32, remoteStr string) error {
	if rd == nil {
		return errors.New("防火墙规则对象为空")
	}
	if err := putProp(rd, "Description", sp.Description); err != nil {
		return fmt.Errorf("更新规则描述失败: %w", err)
	}
	if protoNum == netFwProtoTCP || protoNum == netFwProtoUDP {
		if sp.LocalPort != "" {
			if err := putProp(rd, "LocalPorts", sp.LocalPort); err != nil {
				return fmt.Errorf("设置规则本地端口 %s 失败: %w", sp.LocalPort, err)
			}
		}
	}
	if err := putProp(rd, "RemoteAddresses", remoteStr); err != nil {
		return fmt.Errorf("设置规则远端地址失败: %w", err)
	}
	if err := putProp(rd, "Enabled", true); err != nil {
		return fmt.Errorf("启用防火墙规则失败: %w", err)
	}
	return nil
}

func isManagedF2BRule(rd *ole.IDispatch) bool {
	name := getStrProp(rd, "Name")
	if !strings.HasPrefix(name, f2bRuleNamePrefix) {
		return false
	}
	group := getStrProp(rd, "Grouping")
	return group == "" || group == firewall.RuleGroup
}

func protocolToInt(proto string) int32 {
	switch strings.ToUpper(strings.TrimSpace(proto)) {
	case "TCP":
		return netFwProtoTCP
	case "UDP":
		return netFwProtoUDP
	default:
		return netFwProtoAny
	}
}

func putProp(disp *ole.IDispatch, name string, val any) error {
	v, err := oleutil.PutProperty(disp, name, val)
	if err != nil {
		return err
	}
	if v != nil {
		v.Clear()
	}
	return nil
}

func getStrProp(disp *ole.IDispatch, name string) string {
	v, err := oleutil.GetProperty(disp, name)
	if err != nil || v == nil {
		return ""
	}
	defer v.Clear()
	return v.ToString()
}

func getInt32Prop(disp *ole.IDispatch, name string) int32 {
	v, err := oleutil.GetProperty(disp, name)
	if err != nil || v == nil {
		return 0
	}
	defer v.Clear()
	return int32(v.Val)
}

func getBoolProp(disp *ole.IDispatch, name string) bool {
	v, err := oleutil.GetProperty(disp, name)
	if err != nil || v == nil {
		return false
	}
	defer v.Clear()
	if b, ok := v.Value().(bool); ok {
		return b
	}
	return v.Val != 0
}

// FormatWinFirewallAddr formats a canonical IP/CIDR into the dotted-mask form
// Windows INetFwRule.RemoteAddresses returns for IPv4 so comparisons are deterministic.
func FormatWinFirewallAddr(target string) string {
	if strings.Contains(target, "/") {
		p, err := netip.ParsePrefix(target)
		if err != nil {
			return target
		}
		p = p.Masked()
		if p.Addr().Is4() {
			mask := net.CIDRMask(p.Bits(), 32)
			return fmt.Sprintf("%s/%d.%d.%d.%d", p.Addr().String(), mask[0], mask[1], mask[2], mask[3])
		}
		return p.String()
	}
	addr, err := netip.ParseAddr(target)
	if err != nil {
		return target
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String() + "/255.255.255.255"
	}
	return addr.String()
}
