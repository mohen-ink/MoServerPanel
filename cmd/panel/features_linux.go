//go:build linux

package main

import (
	"context"
	"errors"
	"log"

	"github.com/mohen-ink/MoServerPanel/internal/api"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/native"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/updater"
)

func init() {
	platformCommands["system-control"] = func() error {
		return native.Serve(func(ctx context.Context, req native.Request) (any, error) {
			switch req.Action {
			case "upgrade":
				return nil, updater.ApplyServiceUpgrade(ctx, Version, req)
			case "firewall-info", "firewall-list", "firewall-change":
				return firewall.Control(ctx, req)
			case "jails", "jail-unban", "jail-policy":
				return security.Control(ctx, req)
			}
			return nil, errors.New("不支持的系统操作")
		})
	}
}

const linuxPanel = true

func platformServices(ctx context.Context, services panelServices) api.PlatformServices {
	if err := services.firewall.RestoreManagedRules(ctx); err != nil {
		log.Printf("[firewall] restore managed rules warning: %v", err)
	}
	return api.PlatformServices{}
}
func rdpPort() int { return 0 }
