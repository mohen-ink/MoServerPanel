//go:build linux

package security

import (
	"context"

	"github.com/mohen-ink/MoServerPanel/internal/config"
)

// Linux fail2ban consumes the panel log and manages its own bans.
const syncAutoBans = false

type platformState struct{}

func newPlatformState() platformState                    { return platformState{} }
func (m *Manager) startPlatform(context.Context)         {}
func (m *Manager) triggerFirewallSyncAsync()             {}
func (m *Manager) syncFirewallAfterUnban() error         { return nil }
func syncFirewallAfterUnbanCLI(*config.Store, int) error { return nil }
