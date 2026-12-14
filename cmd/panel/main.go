package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mohen-ink/MoServerPanel/internal/acme"
	"github.com/mohen-ink/MoServerPanel/internal/api"
	"github.com/mohen-ink/MoServerPanel/internal/auth"
	"github.com/mohen-ink/MoServerPanel/internal/config"
	"github.com/mohen-ink/MoServerPanel/internal/firewall"
	"github.com/mohen-ink/MoServerPanel/internal/fleet"
	"github.com/mohen-ink/MoServerPanel/internal/netproxy"
	"github.com/mohen-ink/MoServerPanel/internal/nginx"
	"github.com/mohen-ink/MoServerPanel/internal/security"
	"github.com/mohen-ink/MoServerPanel/internal/service"
	"github.com/mohen-ink/MoServerPanel/internal/sysinfo"
	"github.com/mohen-ink/MoServerPanel/internal/updater"
)

var Version = "0.1.0-dev"
var platformCommands = map[string]func() error{}

func main() {
	if len(os.Args) > 1 {
		if run, ok := platformCommands[os.Args[1]]; ok {
			if err := run(); err != nil {
				log.Fatal(err)
			}
			return
		}
		switch os.Args[1] {
		case "fleet":
			if err := fleetCmd(os.Args[2:], os.Stdin, os.Stdout); err != nil && !errors.Is(err, flag.ErrHelp) {
				log.Fatal(err)
			}
			return
		case "version", "-v", "--version":
			fmt.Printf("MoServerPanel v%s\n", Version)
			return
		case "service":
			handleServiceCmd(os.Args[2:])
			return
		case "reset-password":
			handleResetPasswordCmd(os.Args[2:])
			return
		case "unban":
			handleUnbanCmd(os.Args[2:])
			return
		case "update":
			handleUpdateCmd(os.Args[2:])
			return
		case "help", "-h", "--help":
			printUsage()
			return
		}
	}

	fs := flag.NewFlagSet("run", flag.ExitOnError)
	portFlag := fs.Int("port", 0, "Override panel listen port")
	addrFlag := fs.String("addr", "", "Override panel listen address")
	dataDirFlag := fs.String("data-dir", "", "Data directory path (default: "+defaultDataDir()+")")
	_ = fs.Parse(os.Args[1:])

	dataDir := resolveDataDir(*dataDirFlag)

	runFn := func(ctx context.Context) error {
		return runPanel(ctx, dataDir, *addrFlag, *portFlag)
	}

	if service.IsManagedService() {
		if err := service.RunAsService(runFn); err != nil {
			log.Fatalf("service run failed: %v", err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runFn(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Fatalf("panel exited with error: %v", err)
	}
}

type panelServices struct {
	store    *config.Store
	firewall *firewall.Manager
	security *security.Manager
	limiter  *auth.RateLimiter
}

func runPanel(ctx context.Context, dataDir, addrOverride string, portOverride int) error {
	runCtx, cancelRun := context.WithCancel(ctx)
	defer cancelRun()

	store, err := config.NewStore(dataDir)
	if err != nil {
		return fmt.Errorf("init store: %w", err)
	}

	limiter := auth.NewRateLimiter(5, 5*time.Minute, 15*time.Minute)
	authMgr := auth.NewManager(store, limiter)
	sysCollector := sysinfo.NewCollector()
	fwMgr := firewall.NewManager(store)
	nginxMgr := nginx.NewManager(store)
	nginxMgr.SetFirewallManager(fwMgr)
	acmeMgr := acme.NewManager(store, nginxMgr)
	secMgr := security.NewManager(store, &panelPortResolver{
		store:        store,
		portOverride: portOverride,
	})
	limiter.SetBackend(secMgr)
	updaterMgr := updater.NewManager(Version, cancelRun)
	updaterMgr.SetProxyProvider(func() config.ProxyConfig {
		return store.GetConfig().Proxy
	})

	cfg := store.GetConfig()

	// Start Fail2Ban / Intrusion Protection background engine
	secMgr.Start(runCtx)

	// Auto-start managed services if configured
	if cfg.Nginx.AutoStart && nginxMgr.Available() {
		autoStartNginx(runCtx, store, nginxMgr)
	} else if err := nginxMgr.EnsureReady(); err != nil {
		log.Printf("[nginx] %v", err)
	}

	platform := platformServices(runCtx, panelServices{store, fwMgr, secMgr, limiter})

	acmeMgr.StartRenewalLoop(runCtx)

	listenAddr := cfg.ListenAddr
	if addrOverride != "" {
		listenAddr = addrOverride
	}
	port := cfg.Port
	if portOverride > 0 {
		port = portOverride
	}

	srv := api.NewServer(Version, store, authMgr, sysCollector, fwMgr, nginxMgr, acmeMgr, platform, secMgr, updaterMgr)
	context.AfterFunc(runCtx, srv.Shutdown)
	defer srv.Shutdown()
	defer srv.Hub().CloseAll()
	if cfg.Fleet.Mode == "agent" {
		agent, err := fleet.StartAgent(runCtx, store, Version, sysCollector, srv.FleetHandler)
		if err != nil {
			return fmt.Errorf("start fleet agent: %w", err)
		}
		defer agent.Stop()
		if cfg.Fleet.IsManagedOnly() {
			log.Print("[fleet] 纯受管模式，已禁用本机面板监听")
			<-runCtx.Done()
			_ = nginxMgr.Stop()
			return context.Canceled
		}
	}
	httpSrv := &http.Server{
		Addr:              net.JoinHostPort(strings.Trim(listenAddr, "[]"), fmt.Sprint(port)),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("[panel] MoServerPanel v%s listening on http://%s (dataDir=%s, admin=%v)",
			Version, httpSrv.Addr, dataDir, sysinfo.IsElevated())
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-runCtx.Done():
		log.Printf("[panel] shutting down gracefully...")
		_ = nginxMgr.Stop()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
		return context.Canceled
	}
}

func autoStartNginx(ctx context.Context, store *config.Store, nginxMgr *nginx.Manager) {
	if err := nginxMgr.Start(); err == nil {
		log.Printf("[nginx] auto-started successfully")
		return
	} else {
		log.Printf("[nginx] auto-start failed (will retry in background): %v", err)
	}

	go func() {
		backoff := []time.Duration{3 * time.Second, 6 * time.Second, 12 * time.Second}
		for i, delay := range backoff {
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			if !store.GetConfig().Nginx.AutoStart {
				return
			}
			if nginxMgr.Status().Running {
				return
			}
			if err := nginxMgr.Start(); err == nil {
				log.Printf("[nginx] auto-started successfully on retry %d", i+1)
				return
			} else {
				log.Printf("[nginx] auto-start retry %d failed: %v", i+1, err)
			}
		}
	}()
}

func handleServiceCmd(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: mo-server-panel service <install|uninstall|start|stop|restart|status> [--port 8900] [--data-dir path]")
		os.Exit(1)
	}
	action := args[0]
	fs := flag.NewFlagSet("service", flag.ExitOnError)
	port := fs.Int("port", 0, "Panel listen port")
	dataDir := fs.String("data-dir", "", "Data directory path")
	_ = fs.Parse(args[1:])

	var err error
	switch action {
	case "install":
		err = service.Install(*port, resolveDataDir(*dataDir))
		if err == nil {
			fmt.Println("MoServerPanel 服务安装并启动成功！")
		}
	case "uninstall":
		err = service.Uninstall()
		if err == nil {
			fmt.Println("MoServerPanel 服务已卸载。")
		}
	case "start":
		err = service.Start()
		if err == nil {
			fmt.Println("MoServerPanel 服务已启动。")
		}
	case "stop":
		err = service.Stop()
		if err == nil {
			fmt.Println("MoServerPanel 服务已停止。")
		}
	case "restart":
		err = service.Restart()
	case "status":
		st, stErr := service.Status()
		if stErr != nil {
			err = stErr
		} else {
			fmt.Printf("MoServerPanel 服务状态: %s\n", st)
		}
	default:
		fmt.Printf("未知 service 子命令: %s\n", action)
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func handleResetPasswordCmd(args []string) {
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	username := fs.String("username", "", "Optional new username (keeps current if empty)")
	password := fs.String("password", "", "New admin password (min 8 chars)")
	dataDir := fs.String("data-dir", "", "Data directory path")
	_ = fs.Parse(args)

	if *password == "" {
		fmt.Fprintln(os.Stderr, "错误: 请通过 --password 指定新密码（至少 8 位）")
		os.Exit(1)
	}
	store, err := config.NewStore(resolveDataDir(*dataDir))
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
	authMgr := auth.NewManager(store, auth.NewRateLimiter(5, 5*time.Minute, 15*time.Minute))
	if err := authMgr.ResetPassword(*username, *password); err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("管理员密码已重置成功！")
}

type panelPortResolver struct {
	store        *config.Store
	portOverride int
}

func (p *panelPortResolver) RDPPort() int {
	return rdpPort()
}

func (p *panelPortResolver) SSHPort() int {
	return p.store.GetConfig().SSH.Port
}

func (p *panelPortResolver) PanelPort() int {
	if p.portOverride > 0 {
		return p.portOverride
	}
	return p.store.GetConfig().Port
}

func handleUnbanCmd(args []string) {
	var dataDir string
	var target string

	for i := 0; i < len(args); i++ {
		arg := strings.TrimSpace(args[i])
		switch {
		case arg == "--data-dir" && i+1 < len(args):
			i++
			dataDir = args[i]
		case strings.HasPrefix(arg, "--data-dir="):
			dataDir = strings.TrimPrefix(arg, "--data-dir=")
		case !strings.HasPrefix(arg, "-") && target == "":
			target = arg
		}
	}

	if target == "" {
		fmt.Fprintln(os.Stderr, unbanUsage)
		os.Exit(1)
	}

	store, err := config.NewStore(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: 初始化数据目录失败: %v\n", err)
		os.Exit(1)
	}

	removed, err := security.UnbanCLI(store, target, rdpPort())
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
	printUnbanResult(target, removed)
}

func handleUpdateCmd(args []string) {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	checkOnly := fs.Bool("check", false, "Only check for updates without downloading")
	proxyFlag := fs.String("proxy", "", "Optional proxy URL (e.g. http://127.0.0.1:7897 or socks5://127.0.0.1:7897)")
	dataDirFlag := fs.String("data-dir", "", "Data directory path")
	_ = fs.Parse(args)

	mgr := updater.NewManager(Version, nil)
	if *proxyFlag != "" {
		validated, err := netproxy.Validate(config.ProxyConfig{Mode: "custom", URL: *proxyFlag})
		if err != nil {
			fmt.Fprintf(os.Stderr, "代理参数错误: %v\n", err)
			os.Exit(1)
		}
		mgr.SetProxyProvider(func() config.ProxyConfig { return validated })
	} else if st, err := config.NewStore(resolveDataDir(*dataDirFlag)); err == nil {
		proxyCfg := st.GetConfig().Proxy
		mgr.SetProxyProvider(func() config.ProxyConfig { return proxyCfg })
	}
	ctx := context.Background()

	fmt.Printf("当前版本: v%s，正在检查 GitHub 最新版本...\n", Version)
	rel, err := mgr.Check(ctx)
	if err != nil {
		fmt.Fprintf(os.Stderr, "检查更新失败: %v\n", err)
		os.Exit(1)
	}

	if !rel.HasUpdate {
		fmt.Printf("当前已是最新版本 (v%s)。\n", rel.CurrentVersion)
		return
	}

	fmt.Printf("发现新版本: v%s -> v%s\n发布页面: %s\n", rel.CurrentVersion, rel.LatestVersion, rel.ReleaseURL)
	if *checkOnly {
		return
	}

	// Linux may report the backup path via /proc/self/exe after the swap.
	exePath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "定位当前程序路径失败: %v\n", err)
		os.Exit(1)
	}
	lastPct := -1
	err = mgr.ApplyCLI(ctx, rel, func(downloaded, total int64) {
		if total > 0 {
			pct := int((downloaded * 100) / total)
			if pct >= lastPct+10 || pct == 100 {
				lastPct = pct
				fmt.Printf("\r正在下载 %s ... %d%% (%.2f / %.2f MB)",
					rel.AssetName, pct, float64(downloaded)/(1024*1024), float64(total)/(1024*1024))
			}
		}
	})
	fmt.Println()
	if err != nil {
		fmt.Fprintf(os.Stderr, "更新失败: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("已成功更新至 v%s（SHA256 校验通过）！\n", rel.LatestVersion)
	if st, stErr := service.Status(); stErr == nil && st == "running" {
		fmt.Println("检测到 MoServerPanel 服务正在运行，正在重启服务...")
		if err := service.RestartAfterUpgrade(exePath); err != nil {
			fmt.Fprintf(os.Stderr, "升级后服务启动失败: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("MoServerPanel 服务已重启并运行新版本！")
	} else {
		fmt.Println("重新运行面板即可生效。")
	}
}

func resolveDataDir(flagVal string) string {
	if flagVal != "" {
		return flagVal
	}
	if env := os.Getenv("MSP_DATA_DIR"); env != "" {
		return env
	}
	return defaultDataDir()
}
