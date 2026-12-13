//go:build windows

package security

import (
	"encoding/xml"
	"strings"
	"time"
)

// ParsedLoginEvent represents a normalized Windows RDP/Security login event
// extracted from Security (4625), RdpCoreTS (140), or LocalSessionManager (21/25).
type ParsedLoginEvent struct {
	EventID   int
	RecordID  uint64
	Timestamp time.Time
	Success   bool
	IP        string
	Username  string
	LogonType string
	Detail    string
	Source    string // "evtx:4625", "evtx:140", "evtx:lsm-21", "evtx:lsm-25"
}

type winEventXML struct {
	System struct {
		EventID     int    `xml:"EventID"`
		RecordID    uint64 `xml:"EventRecordID"`
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	} `xml:"System"`
	EventData struct {
		Data []struct {
			Name  string `xml:"Name,attr"`
			Value string `xml:",chardata"`
		} `xml:"Data"`
	} `xml:"EventData"`
	UserData struct {
		EventXML struct {
			User      string `xml:"User"`
			SessionID string `xml:"SessionID"`
			Address   string `xml:"Address"`
		} `xml:"EventXML"`
	} `xml:"UserData"`
}

func parseEventTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Now()
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	if t, err := time.Parse("2006-01-02T15:04:05.9999999Z", s); err == nil {
		return t
	}
	return time.Now()
}

func eventDataMap(ev *winEventXML) map[string]string {
	m := make(map[string]string, len(ev.EventData.Data))
	for _, d := range ev.EventData.Data {
		m[d.Name] = strings.TrimSpace(d.Value)
	}
	return m
}

// ParseSecurity4625XML parses a Windows Security Event ID 4625 (Logon Failure) XML.
// Returns ok=false if the event is not a remote network/RDP failure (LogonType 3 or 10)
// or lacks a valid remote IP address.
func ParseSecurity4625XML(rawXML string) (ParsedLoginEvent, bool) {
	var ev winEventXML
	if err := xml.Unmarshal([]byte(rawXML), &ev); err != nil {
		return ParsedLoginEvent{}, false
	}
	if ev.System.EventID != 4625 {
		return ParsedLoginEvent{}, false
	}
	data := eventDataMap(&ev)
	logonType := data["LogonType"]
	// LogonType 3 = Network (NLA RDP auth failure), 10 = RemoteInteractive (non-NLA RDP)
	if logonType != "3" && logonType != "10" {
		return ParsedLoginEvent{}, false
	}

	_, ip, ok := NormalizeIP(data["IpAddress"])
	if !ok {
		return ParsedLoginEvent{}, false
	}

	user := data["TargetUserName"]
	if user == "-" {
		user = ""
	}
	detail := FormatLogonFailureReason(data["Status"], data["SubStatus"])

	return ParsedLoginEvent{
		EventID:   4625,
		RecordID:  ev.System.RecordID,
		Timestamp: parseEventTime(ev.System.TimeCreated.SystemTime),
		Success:   false,
		IP:        ip,
		Username:  user,
		LogonType: logonType,
		Detail:    detail,
		Source:    "evtx:4625",
	}, true
}

// ParseRdpCoreTS140XML parses a Windows RdpCoreTS/Operational Event ID 140 XML
// (failed RDP connection due to bad credentials; works even when 4625 auditing is disabled).
func ParseRdpCoreTS140XML(rawXML string) (ParsedLoginEvent, bool) {
	var ev winEventXML
	if err := xml.Unmarshal([]byte(rawXML), &ev); err != nil {
		return ParsedLoginEvent{}, false
	}
	if ev.System.EventID != 140 {
		return ParsedLoginEvent{}, false
	}
	data := eventDataMap(&ev)
	rawIP := data["IPString"]
	if rawIP == "" {
		rawIP = data["ClientIP"]
	}
	if rawIP == "" && len(ev.EventData.Data) > 0 {
		rawIP = strings.TrimSpace(ev.EventData.Data[0].Value)
	}
	_, ip, ok := NormalizeIP(rawIP)
	if !ok {
		return ParsedLoginEvent{}, false
	}

	return ParsedLoginEvent{
		EventID:   140,
		RecordID:  ev.System.RecordID,
		Timestamp: parseEventTime(ev.System.TimeCreated.SystemTime),
		Success:   false,
		IP:        ip,
		Detail:    "RDP 身份验证失败 (RdpCoreTS 140)",
		Source:    "evtx:140",
	}, true
}

// ParseLocalSessionManagerXML parses TerminalServices-LocalSessionManager/Operational
// Event ID 21 (logon succeeded) or 25 (reconnection succeeded).
func ParseLocalSessionManagerXML(rawXML string) (ParsedLoginEvent, bool) {
	var ev winEventXML
	if err := xml.Unmarshal([]byte(rawXML), &ev); err != nil {
		return ParsedLoginEvent{}, false
	}
	if ev.System.EventID != 21 && ev.System.EventID != 25 {
		return ParsedLoginEvent{}, false
	}

	rawAddr := strings.TrimSpace(ev.UserData.EventXML.Address)
	// Local console sessions log Address="LOCAL" — skip non-remote sessions.
	_, ip, ok := NormalizeIP(rawAddr)
	if !ok {
		return ParsedLoginEvent{}, false
	}

	user := strings.TrimSpace(ev.UserData.EventXML.User)
	detail := "RDP 登录成功"
	src := "evtx:lsm-21"
	if ev.System.EventID == 25 {
		detail = "RDP 会话重连成功"
		src = "evtx:lsm-25"
	}

	return ParsedLoginEvent{
		EventID:   ev.System.EventID,
		RecordID:  ev.System.RecordID,
		Timestamp: parseEventTime(ev.System.TimeCreated.SystemTime),
		Success:   true,
		IP:        ip,
		Username:  user,
		Detail:    detail,
		Source:    src,
	}, true
}

// FormatLogonFailureReason translates common Windows NTSTATUS logon failure codes to readable Chinese.
func FormatLogonFailureReason(status, subStatus string) string {
	code := strings.ToLower(strings.TrimSpace(subStatus))
	if code == "" || code == "0x0" {
		code = strings.ToLower(strings.TrimSpace(status))
	}
	switch code {
	case "0xc000006a":
		return "密码错误 (0xc000006a)"
	case "0xc0000064":
		return "用户名不存在 (0xc0000064)"
	case "0xc000006d":
		return "用户名或密码无效 (0xc000006d)"
	case "0xc0000072":
		return "账户已被禁用 (0xc0000072)"
	case "0xc0000234":
		return "账户已被系统锁定 (0xc0000234)"
	case "0xc000006e", "0xc0000070":
		return "账户登录受限 (0xc000006e)"
	case "0xc0000071":
		return "密码已过期 (0xc0000071)"
	case "0xc0000193":
		return "账户已过期 (0xc0000193)"
	default:
		if code != "" {
			return "认证失败 (" + code + ")"
		}
		return "RDP 认证失败"
	}
}
