//go:build windows

package security

import "context"

func startPlatformMonitors(ctx context.Context, manager *Manager) { manager.startEVTXMonitors(ctx) }
