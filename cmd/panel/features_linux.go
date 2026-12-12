//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/mohen-ink/MoServerPanel/internal/api"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/native"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/updater"
)

func init() {
	platformCommands["init-listener"] = initListener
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

// The installer runs this as the service user, before starting systemd.
// Persist the initial listener only once so later changes in Settings win.
func initListener() error {
	fs := flag.NewFlagSet("init-listener", flag.ContinueOnError)
	dir := fs.String("data-dir", "", "Panel data directory")
	addr := fs.String("addr", "127.0.0.1", "Initial listen address")
	port := fs.Int("port", 8900, "Initial listen port")
	if err := fs.Parse(os.Args[2:]); err != nil {
		return err
	}
	if !filepath.IsAbs(*dir) || (*addr != "127.0.0.1" && *addr != "0.0.0.0") || *port < 1 || *port > 65535 {
		return errors.New("数据目录、监听地址或端口无效")
	}
	// A reinstall must not migrate or rewrite a running instance's data.
	data, err := os.ReadFile(filepath.Join(*dir, "store", "config.json"))
	if err == nil {
		cfg := config.DefaultPanelConfig("")
		if err := json.Unmarshal(data, &cfg); err != nil {
			return err
		}
		fmt.Println(cfg.ListenAddr, cfg.Port)
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	store, err := config.NewStore(*dir)
	if err != nil {
		return err
	}
	if cfg := store.GetConfig(); cfg.ListenAddr != *addr || cfg.Port != *port {
		if err := store.UpdateConfig(func(c *config.PanelConfig) error {
			c.ListenAddr, c.Port = *addr, *port
			return nil
		}); err != nil {
			return err
		}
	}
	cfg := store.GetConfig()
	fmt.Println(cfg.ListenAddr, cfg.Port)
	return nil
}

const linuxPanel = true

func platformServices(ctx context.Context, services panelServices) api.PlatformServices {
	if err := services.firewall.RestoreManagedRules(ctx); err != nil {
		log.Printf("[firewall] restore managed rules warning: %v", err)
	}
	return api.PlatformServices{}
}
func rdpPort() int { return 0 }
