//go:build windows

package main

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/mohen-ink/MoServerPanel/internal/api"
	"github.com/mohen-ink/MoServerPanel/internal/rdp"
	"github.com/mohen-ink/MoServerPanel/internal/sshserver"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
	"github.com/mohen-ink/MoServerPanel/internal/updater"
)

var rdpPort = rdp.ReadPort

const unbanUsage = `用法: mo-server-panel.exe unban <IP|CIDR|all> [--data-dir C:\ProgramData\MoServerPanel]`

func platformServices(ctx context.Context, services panelServices) api.PlatformServices {
	updater.CleanupOldBinary()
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

func printUnbanResult(target string, removed int) {
	if strings.EqualFold(target, "all") {
		fmt.Printf("已清空全部封禁记录（共移除 %d 条），并同步清理 Windows 防火墙封禁规则。\n", removed)
	} else if removed == 0 {
		fmt.Printf("未在持久化记录中找到匹配 %s 的封禁条目，已重新同步 Windows 防火墙规则。\n", target)
	} else {
		fmt.Printf("已成功解封 %s（移除 %d 条封禁记录），并同步更新 Windows 防火墙规则。\n", target, removed)
	}
	if !sysinfo.IsElevated() {
		fmt.Println("提示：当前非管理员权限，仅清理了数据文件；如需立即移除系统防火墙规则，请以管理员身份重新运行此命令。")
	}
}

func printUsage() {
	fmt.Printf(`MoServerPanel v%s - 轻量级跨平台服务器管理面板

用法:
  mo-server-panel.exe [--port 8900] [--addr 0.0.0.0] [--data-dir C:\ProgramData\MoServerPanel]
  mo-server-panel.exe service <install|uninstall|start|stop|restart|status> [--port 8900] [--data-dir C:\ProgramData\MoServerPanel]
  mo-server-panel.exe reset-password --password <newpass> [--username admin] [--data-dir C:\ProgramData\MoServerPanel]
  mo-server-panel.exe unban <IP|CIDR|all> [--data-dir C:\ProgramData\MoServerPanel]
  mo-server-panel.exe update [--check] [--proxy URL] [--data-dir path]
  mo-server-panel.exe fleet join --hub URL (--token TOKEN | --token-stdin) [--name NAME] [--managed-only] [--data-dir path]
  mo-server-panel.exe fleet <leave|status> [--data-dir path]
  mo-server-panel.exe version
`, Version)
}
