package main

import (
	"context"
	"log"

	"github.com/mohen-ink/MoServerPanel/internal/api"
	"github.com/mohen-ink/MoServerPanel/internal/rdp"
	"github.com/mohen-ink/MoServerPanel/internal/sshserver"
)

var rdpPort = rdp.ReadPort

const linuxPanel = false

func platformServices(ctx context.Context, services panelServices) api.PlatformServices {
	desktop := rdp.NewManager(services.store, services.firewall)
	desktop.SetPortChangedHook(func(port int) { services.security.OnPortChanged("rdp", port) })
	ssh := sshserver.NewManager(services.store, services.limiter)
	cfg := services.store.GetConfig().SSH
	if cfg.AutoStart && cfg.PasswordHash != "" {
		if err := ssh.Start(); err != nil {
			log.Printf("[ssh] auto-start failed: %v", err)
		} else {
			log.Printf("[ssh] auto-started on %s:%d", cfg.ListenAddr, cfg.Port)
		}
	}
	context.AfterFunc(ctx, ssh.Shutdown)
	return api.WindowsServices(ssh, desktop)
}
