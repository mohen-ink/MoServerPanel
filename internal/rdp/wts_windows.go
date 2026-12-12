//go:build windows

package rdp

import (
	"fmt"
	"net/netip"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wtsCurrentServerHandle = 0

	wtsInfoUserName           = 5
	wtsInfoDomainName         = 7
	wtsInfoClientName         = 10
	wtsInfoClientAddress      = 14
	wtsInfoClientProtocolType = 16

	wtsStateActive       = 0
	wtsStateConnected    = 1
	wtsStateConnectQuery = 2
	wtsStateShadow       = 3
	wtsStateDisconnected = 4
	wtsStateIdle         = 5
	wtsStateListen       = 6

	afInet  = 2
	afInet6 = 23
)

var (
	modWtsapi32               = windows.NewLazySystemDLL("wtsapi32.dll")
	procWTSEnumerateSessionsW = modWtsapi32.NewProc("WTSEnumerateSessionsW")
	procWTSQuerySessionInfoW  = modWtsapi32.NewProc("WTSQuerySessionInformationW")
	procWTSFreeMemory         = modWtsapi32.NewProc("WTSFreeMemory")
	procWTSDisconnectSession  = modWtsapi32.NewProc("WTSDisconnectSession")
	procWTSLogoffSession      = modWtsapi32.NewProc("WTSLogoffSession")
)

type wtsSessionInfoW struct {
	SessionID      uint32
	WinStationName *uint16
	State          uint32
}

type wtsClientAddress struct {
	AddressFamily uint32
	Address       [20]byte
}

type SessionInfo struct {
	SessionID   uint32 `json:"sessionId"`
	Username    string `json:"username"`
	Domain      string `json:"domain,omitempty"`
	StationName string `json:"stationName"`
	State       string `json:"state"`
	StateLabel  string `json:"stateLabel"`
	ClientName  string `json:"clientName,omitempty"`
	ClientIP    string `json:"clientIp,omitempty"`
	Protocol    string `json:"protocol"` // "RDP", "Console", "Other"
}

// ListSessions enumerates active and disconnected interactive/RDP sessions via WTS API.
func ListSessions() ([]SessionInfo, error) {
	var ptr *wtsSessionInfoW
	var count uint32

	r1, _, callErr := procWTSEnumerateSessionsW.Call(
		wtsCurrentServerHandle,
		0,
		1,
		uintptr(unsafe.Pointer(&ptr)),
		uintptr(unsafe.Pointer(&count)),
	)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return nil, fmt.Errorf("枚举 RDP 会话失败: %w", callErr)
		}
		return nil, fmt.Errorf("枚举 RDP 会话失败")
	}
	if ptr != nil {
		defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(ptr)))
	}
	if count == 0 || ptr == nil {
		return []SessionInfo{}, nil
	}

	rawSessions := unsafe.Slice(ptr, int(count))
	result := make([]SessionInfo, 0, len(rawSessions))

	for _, s := range rawSessions {
		// Skip internal Services session (ID 0) and passive listener pseudo-sessions.
		if s.SessionID == 0 || s.State == wtsStateListen {
			continue
		}

		station := ""
		if s.WinStationName != nil {
			station = windows.UTF16PtrToString(s.WinStationName)
		}
		user := wtsQueryString(s.SessionID, wtsInfoUserName)
		domain := wtsQueryString(s.SessionID, wtsInfoDomainName)
		clientName := wtsQueryString(s.SessionID, wtsInfoClientName)
		clientIP := wtsQueryClientIP(s.SessionID)
		proto := wtsQueryProtocol(s.SessionID, station)

		// Skip empty non-RDP system placeholder sessions without a logged-in user.
		if user == "" && clientIP == "" && !strings.HasPrefix(strings.ToUpper(station), "RDP-") {
			continue
		}

		stateKey, stateLabel := formatWTSState(s.State)
		result = append(result, SessionInfo{
			SessionID:   s.SessionID,
			Username:    user,
			Domain:      domain,
			StationName: station,
			State:       stateKey,
			StateLabel:  stateLabel,
			ClientName:  clientName,
			ClientIP:    clientIP,
			Protocol:    proto,
		})
	}

	return result, nil
}

// DisconnectSession disconnects a user session without closing their running programs.
func DisconnectSession(sessionID uint32) error {
	if sessionID == 0 {
		return fmt.Errorf("不能断开系统保留会话 (Session 0)")
	}
	r1, _, callErr := procWTSDisconnectSession.Call(
		wtsCurrentServerHandle,
		uintptr(sessionID),
		0, // bWait = FALSE
	)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("断开会话 #%d 失败: %w", sessionID, callErr)
		}
		return fmt.Errorf("断开会话 #%d 失败", sessionID)
	}
	return nil
}

// LogoffSession forcefully logs off a user session and terminates its processes.
func LogoffSession(sessionID uint32) error {
	if sessionID == 0 {
		return fmt.Errorf("不能注销系统保留会话 (Session 0)")
	}
	r1, _, callErr := procWTSLogoffSession.Call(
		wtsCurrentServerHandle,
		uintptr(sessionID),
		0, // bWait = FALSE
	)
	if r1 == 0 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("注销会话 #%d 失败: %w", sessionID, callErr)
		}
		return fmt.Errorf("注销会话 #%d 失败", sessionID)
	}
	return nil
}

func wtsQueryString(sessionID uint32, infoClass uint32) string {
	var buf *uint16
	var bytesReturned uint32
	r1, _, _ := procWTSQuerySessionInfoW.Call(
		wtsCurrentServerHandle,
		uintptr(sessionID),
		uintptr(infoClass),
		uintptr(unsafe.Pointer(&buf)),
		uintptr(unsafe.Pointer(&bytesReturned)),
	)
	if r1 == 0 || buf == nil {
		return ""
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(buf)))
	return strings.TrimSpace(windows.UTF16PtrToString(buf))
}

func wtsQueryClientIP(sessionID uint32) string {
	var addrPtr *wtsClientAddress
	var bytesReturned uint32
	r1, _, _ := procWTSQuerySessionInfoW.Call(
		wtsCurrentServerHandle,
		uintptr(sessionID),
		wtsInfoClientAddress,
		uintptr(unsafe.Pointer(&addrPtr)),
		uintptr(unsafe.Pointer(&bytesReturned)),
	)
	if r1 == 0 || addrPtr == nil || bytesReturned < uint32(unsafe.Sizeof(wtsClientAddress{})) {
		return ""
	}
	defer procWTSFreeMemory.Call(uintptr(unsafe.Pointer(addrPtr)))

	switch addrPtr.AddressFamily {
	case afInet:
		ip := netip.AddrFrom4([4]byte{
			addrPtr.Address[2],
			addrPtr.Address[3],
			addrPtr.Address[4],
			addrPtr.Address[5],
		})
		if ip.IsUnspecified() {
			return ""
		}
		return ip.String()
	case afInet6:
		var b [16]byte
		copy(b[:], addrPtr.Address[2:18])
		ip := netip.AddrFrom16(b).Unmap()
		if ip.IsUnspecified() {
			return ""
		}
		return ip.String()
	default:
		return ""
	}
}

func wtsQueryProtocol(sessionID uint32, station string) string {
	var protoPtr *uint16
	var bytesReturned uint32
	r1, _, _ := procWTSQuerySessionInfoW.Call(
		wtsCurrentServerHandle,
		uintptr(sessionID),
		wtsInfoClientProtocolType,
		uintptr(unsafe.Pointer(&protoPtr)),
		uintptr(unsafe.Pointer(&bytesReturned)),
	)
	if r1 != 0 && protoPtr != nil {
		val := *protoPtr
		procWTSFreeMemory.Call(uintptr(unsafe.Pointer(protoPtr)))
		switch val {
		case 2:
			return "RDP"
		case 0:
			if strings.HasPrefix(strings.ToUpper(station), "RDP-") {
				return "RDP"
			}
			return "Console"
		default:
			return "Other"
		}
	}
	if strings.HasPrefix(strings.ToUpper(station), "RDP-") {
		return "RDP"
	}
	return "Console"
}

func formatWTSState(st uint32) (key string, label string) {
	switch st {
	case wtsStateActive:
		return "active", "活跃"
	case wtsStateConnected:
		return "connected", "已连接"
	case wtsStateConnectQuery:
		return "connect_query", "连接中"
	case wtsStateShadow:
		return "shadow", "影子会话"
	case wtsStateDisconnected:
		return "disconnected", "已断开"
	case wtsStateIdle:
		return "idle", "空闲"
	default:
		return "other", "其他"
	}
}
