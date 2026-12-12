//go:build windows

package security

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

const (
	// Locale-independent GUID for Windows "Audit Logon" subcategory (Event ID 4624 / 4625).
	auditLogonSubcategoryGUIDStr = "{0CCE9215-69AE-11D9-BED3-505054503030}"

	policyAuditEventSuccess uint32 = 0x00000001
	policyAuditEventFailure uint32 = 0x00000002
)

var (
	modAdvapi32              = windows.NewLazySystemDLL("advapi32.dll")
	procAuditQuerySystemPol  = modAdvapi32.NewProc("AuditQuerySystemPolicy")
	procAuditFree            = modAdvapi32.NewProc("AuditFree")
	auditLogonSubcategoryUID = windows.GUID{
		Data1: 0x0CCE9215,
		Data2: 0x69AE,
		Data3: 0x11D9,
		Data4: [8]byte{0xBE, 0xD3, 0x50, 0x50, 0x54, 0x50, 0x30, 0x30},
	}
)

type auditPolicyInformation struct {
	AuditSubCategoryGuid windows.GUID
	AuditingInformation  uint32
	AuditCategoryGuid    windows.GUID
}

type AuditPolicyStatus struct {
	Checked                  bool   `json:"checked"`
	LogonFailureAuditEnabled bool   `json:"logonFailureAuditEnabled"`
	LogonSuccessAuditEnabled bool   `json:"logonSuccessAuditEnabled"`
	Error                    string `json:"error,omitempty"`
}

// CheckLogonAuditPolicy queries Windows system audit policy for "Audit Logon" (4624/4625)
// directly via advapi32 AuditQuerySystemPolicy (locale-independent, zero subprocesses).
func CheckLogonAuditPolicy() AuditPolicyStatus {
	if !sysinfo.IsElevated() {
		return AuditPolicyStatus{
			Checked: false,
			Error:   "需要管理员权限检测 Windows 登录审核策略",
		}
	}

	// Ensure SE_SECURITY_NAME is enabled in our process token if available.
	_ = enableProcessPrivilege("SeSecurityPrivilege")

	guid := auditLogonSubcategoryUID
	var outPtr *auditPolicyInformation
	r1, _, callErr := procAuditQuerySystemPol.Call(
		uintptr(unsafe.Pointer(&guid)),
		1,
		uintptr(unsafe.Pointer(&outPtr)),
	)
	if r1 == 0 || outPtr == nil {
		errText := "查询审核策略失败"
		if callErr != nil && callErr != syscall.Errno(0) {
			errText = fmt.Sprintf("查询审核策略失败: %v", callErr)
		}
		return AuditPolicyStatus{
			Checked: false,
			Error:   errText,
		}
	}
	defer procAuditFree.Call(uintptr(unsafe.Pointer(outPtr)))

	flags := outPtr.AuditingInformation
	return AuditPolicyStatus{
		Checked:                  true,
		LogonSuccessAuditEnabled: flags&policyAuditEventSuccess != 0,
		LogonFailureAuditEnabled: flags&policyAuditEventFailure != 0,
	}
}

// EnableLogonFailureAudit enables Windows "Audit Logon" failure auditing (Event ID 4625)
// using the universal subcategory GUID so it works identically on Chinese and English Windows.
func EnableLogonFailureAudit(ctx context.Context) error {
	if !sysinfo.IsElevated() {
		return fmt.Errorf("开启 Windows 登录失败审核需要管理员权限")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, "auditpol.exe",
		"/set",
		"/subcategory:"+auditLogonSubcategoryGUIDStr,
		"/failure:enable",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000} // CREATE_NO_WINDOW

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return fmt.Errorf("开启登录失败审核策略失败: %s", msg)
		}
		return fmt.Errorf("开启登录失败审核策略失败: %w", err)
	}
	return nil
}

func enableProcessPrivilege(privName string) error {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()

	var luid windows.LUID
	namePtr, err := windows.UTF16PtrFromString(privName)
	if err != nil {
		return err
	}
	if err := windows.LookupPrivilegeValue(nil, namePtr, &luid); err != nil {
		return err
	}

	tp := windows.Tokenprivileges{
		PrivilegeCount: 1,
		Privileges: [1]windows.LUIDAndAttributes{
			{
				Luid:       luid,
				Attributes: windows.SE_PRIVILEGE_ENABLED,
			},
		},
	}
	return windows.AdjustTokenPrivileges(token, false, &tp, 0, nil, nil)
}
