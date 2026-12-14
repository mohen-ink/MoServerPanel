//go:build linux

package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/api"
	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
)

func init() {
	platformCommands["init-listener"] = initListener
}

// Persist the initial listener only once so later changes in Settings win.
func initListener() error {
	fs := flag.NewFlagSet("init-listener", flag.ContinueOnError)
	dir := fs.String("data-dir", "", "Panel data directory")
	addr := fs.String("addr", "127.0.0.1", "Initial listen address")
	port := fs.Int("port", 8900, "Initial listen port")
	setup := fs.Bool("password-stdin", false, "Create admin on first install, blank for a random password")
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
		if cfg.Auth.Initialized || !*setup {
			fmt.Println(cfg.ListenAddr, cfg.Port)
			return nil
		}
		*addr, *port = cfg.ListenAddr, cfg.Port
	} else if !errors.Is(err, os.ErrNotExist) {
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
	if *setup && !cfg.Auth.Initialized {
		input, err := io.ReadAll(io.LimitReader(os.Stdin, 75))
		if err != nil {
			return err
		}
		password := strings.TrimSuffix(strings.TrimSuffix(string(input), "\n"), "\r")
		if password == "" {
			password = rand.Text()
		}
		if err := auth.NewManager(store, nil).Setup("admin", password); err != nil {
			return err
		}
		_ = os.Remove(filepath.Join(store.StoreDir(), "setup-code"))
		fmt.Println(password)
	}
	return nil
}

const unbanUsage = "用法: mo-server-panel unban <IP|CIDR|all> [--data-dir path]"

func platformServices(ctx context.Context, services panelServices) api.PlatformServices {
	if err := services.firewall.RestoreManagedRules(ctx); err != nil {
		log.Printf("[firewall] restore managed rules warning: %v", err)
	}
	return api.PlatformServices{}
}
func rdpPort() int { return 0 }

func printUnbanResult(_ string, removed int) {
	fmt.Printf("已移除 %d 条本地封禁，系统 fail2ban 记录独立管理。\n", removed)
}

func printUsage() {
	fmt.Printf(`MoServerPanel v%s · Linux
mo-server-panel [--addr 127.0.0.1] [--port 8900] [--data-dir /var/lib/mo-server-panel]
mo-server-panel init-listener --data-dir path [--addr 127.0.0.1] [--port 8900] [--password-stdin]
mo-server-panel service <install|uninstall|start|stop|restart|status>
mo-server-panel reset-password --password <newpass> [--username admin] [--data-dir path]
mo-server-panel unban <IP|CIDR|all> [--data-dir path]
mo-server-panel update [--check] [--proxy URL] [--data-dir path]
mo-server-panel fleet join --hub URL (--token TOKEN | --token-stdin) [--name NAME] [--managed-only] [--data-dir path]
mo-server-panel fleet <leave|status> [--data-dir path]
journalctl -u mo-server-panel.service -n 100
`, Version)
}
