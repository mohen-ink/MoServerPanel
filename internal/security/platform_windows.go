//go:build windows

package security

import (
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

const nativeSync = true

func CanSyncSecurityFirewall() bool { return sysinfo.IsElevated() }

func platformFirewall() FirewallBackend { return NewCOMFirewallBackend() }
