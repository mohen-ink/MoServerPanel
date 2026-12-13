//go:build windows

package firewall

import (
	"context"
	"errors"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
)

func CanManageSystemFirewall() bool { return sysinfo.IsElevated() }

func platformPorts() ([]ListeningPort, error) { return scanPorts() }

const allowIPBlock = false

func (m *Manager) replaceRule(ctx context.Context, old, next *config.FirewallRule) error {
	if old != nil {
		if err := m.removeWinRule(ctx, old.WinRuleName); err != nil {
			return err
		}
	}
	if next == nil {
		return nil
	}
	if err := m.applyWinRule(ctx, *next); err != nil {
		if old != nil {
			return errors.Join(err, m.applyWinRule(context.Background(), *old))
		}
		return err
	}
	return nil
}

func listPlatformSystemRules(ctx context.Context) ([]SystemRule, error) {
	return listWindowsSystemRules(ctx)
}
