package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/fleet"
)

func fleetCmd(args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) == 0 || (args[0] != "join" && args[0] != "leave" && args[0] != "status") {
		return errors.New("用法: mo-server-panel fleet <join|leave|status> [--data-dir path]，子命令加 --help 查看选项")
	}
	action := args[0]
	fs := flag.NewFlagSet("fleet "+action, flag.ContinueOnError)
	dataDir := fs.String("data-dir", "", "数据目录")
	var hub, token, name string
	var managedOnly, tokenStdin bool
	if action == "join" {
		fs.StringVar(&hub, "hub", "", "主控 HTTP(S) 地址")
		fs.StringVar(&token, "token", "", "一次性接入码")
		fs.BoolVar(&tokenStdin, "token-stdin", false, "从标准输入读取一行接入码")
		fs.StringVar(&name, "name", "", "节点名称")
		fs.BoolVar(&managedOnly, "managed-only", false, "不启动本机面板监听")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("存在多余参数，请使用 --help 查看选项")
	}
	if action == "join" {
		hub = strings.TrimRight(strings.TrimSpace(hub), "/")
		if err := fleet.ValidateURL(hub); err != nil {
			return err
		}
		if tokenStdin && token != "" {
			return errors.New("--token 与 --token-stdin 只能选一个")
		}
		if tokenStdin {
			scanner := bufio.NewScanner(stdin)
			if scanner.Scan() {
				token = scanner.Text()
			}
			if err := scanner.Err(); err != nil {
				return err
			}
		}
		token = strings.TrimSpace(token)
		if token == "" {
			return errors.New("请使用 --token 或 --token-stdin 提供接入码")
		}
	}
	store, err := config.NewStore(resolveDataDir(*dataDir))
	if err != nil {
		return err
	}
	cfg := store.GetConfig()
	switch action {
	case "status":
		var id fleet.Identity
		if cfg.Fleet.Mode == "agent" {
			id, err = store.LoadFleetIdentity()
			if err != nil {
				return err
			}
		}
		fmt.Fprintf(stdout, "Mode: %s\nInstanceID: %s\nHubURL: %s\nNodeID: %s\nManagedOnly: %t\n", cfg.Fleet.Mode, cfg.Fleet.InstanceID, cfg.Fleet.HubURL, id.NodeID, cfg.Fleet.ManagedOnly)
	case "leave":
		if err := store.UpdateConfig(func(c *config.PanelConfig) error {
			c.Fleet = config.FleetConfig{Mode: "standalone", InstanceID: c.Fleet.InstanceID}
			return nil
		}); err != nil {
			return err
		}
		if err := store.ClearFleetIdentity(); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "已恢复 standalone 模式，请重启面板生效。")
	case "join":
		old, loadErr := store.LoadFleetIdentity()
		if loadErr != nil && !errors.Is(loadErr, os.ErrNotExist) {
			return loadErr
		}
		result, err := fleet.Enroll(context.Background(), hub, token, name, managedOnly, func() config.ProxyConfig { return cfg.Proxy })
		if err != nil {
			return err
		}
		if result.HubID == cfg.Fleet.InstanceID {
			return errors.New("不能加入本机主控")
		}
		if err := store.SaveFleetIdentity(result.Identity); err != nil {
			return err
		}
		err = store.UpdateConfig(func(c *config.PanelConfig) error {
			c.Fleet = config.FleetConfig{Mode: "agent", InstanceID: c.Fleet.InstanceID, HubURL: hub, ManagedOnly: result.ManagedOnly}
			// A fresh agent must never expose the initial setup page on the network.
			if result.ManagedOnly || !c.Auth.Initialized {
				c.ListenAddr = "127.0.0.1"
			}
			return nil
		})
		if err != nil {
			if loadErr == nil {
				return errors.Join(err, store.SaveFleetIdentity(old))
			}
			return errors.Join(err, store.ClearFleetIdentity())
		}
		fmt.Fprintf(stdout, "已加入 Fleet，NodeID: %s，ManagedOnly: %t。请启动或重启面板生效。\n", result.NodeID, result.ManagedOnly)
	}
	return nil
}
