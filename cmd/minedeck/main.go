// MineDeck — Windows 本地 Minecraft 服务器一键部署工具
// GUI = 内嵌 Web 界面 + WebView2 原生窗口（缺失 WebView2 时自动回退默认浏览器；见 webview_windows.go）。
// Mac 版使用 WKWebView，建窗失败时回退到默认浏览器（见 host_darwin.go）。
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
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/autostart"
	"minedeck/internal/companion"
	"minedeck/internal/inst"
	"minedeck/internal/instfiles"
	"minedeck/internal/java"
	"minedeck/internal/machost"
	"minedeck/internal/musicshare"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/procutil"
	"minedeck/internal/tmpsweep"
	"minedeck/internal/tunnel"
	"minedeck/internal/update"
	"minedeck/internal/web"
	"minedeck/internal/webhook"
)

// minimizedUsage -minimized 的帮助文字。Linux 无界面版没有窗口和托盘，这一项只换掉启动日志里的一句提示（见 host_linux.go）。
func minimizedUsage(goos string) string {
	if goos == "linux" {
		return "静默启动：Linux 无界面版没有窗口和托盘，此项只简化启动日志里的提示"
	}
	return "启动后隐藏窗口到托盘（配合开机自启）"
}

func main() {
	if procutil.WatchdogMode() {
		return
	}
	if handled, code := maybeRunSubcommand(os.Args[1:]); handled {
		os.Exit(code)
	}
	nogui := flag.Bool("nogui", false, "仅启动本地服务，不打开窗口")
	minimized := flag.Bool("minimized", false, minimizedUsage(runtime.GOOS))
	port := flag.Int("port", app.DefaultWebPort, "本地 Web 端口（Windows/macOS 未显式指定且被占用时自动改用随机端口）")
	dataHelp := "数据目录（仅 Linux、macOS，默认使用程序所在目录；也可用环境变量 MINEDECK_DATA_DIR 指定）"
	if runtime.GOOS == "darwin" {
		dataHelp = "数据目录（优先于 MINEDECK_DATA_DIR。应用包默认使用用户资料库的 Application Support/MineDeck，裸程序默认使用程序所在目录）"
	}
	dataDir := flag.String("datadir", "", dataHelp)
	mcpBridge := flag.Bool("mcp", false, "MCP 的 stdio 桥：由 AI 工具当子进程启动，把消息转给同一目录下运行着的 MineDeck（不打开窗口）")
	allowRoot := flag.Bool("allow-root", false, "允许在特殊容器环境下以 root 身份启动远程监听")
	flag.Parse()
	// 服务启动参数不包含位置参数，避免误拼的命令在 -nogui 等选项之后被忽略。
	if flag.NArg() != 0 {
		os.Exit(unknownSubcommand(flag.Arg(0)))
	}
	if macWindowed(runtime.GOOS, *nogui, *minimized, *mcpBridge) {
		macLaunch = machost.NewSplash()
	}
	portExplicit := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			portExplicit = true
		}
	})
	if err := validateDataDir(runtime.GOOS, *dataDir, os.Getenv(app.EnvDataDir)); err != nil {
		if *mcpBridge {
			fmt.Fprintln(os.Stderr, "MineDeck MCP："+err.Error())
			os.Exit(1)
		}
		fatal(err.Error())
	}
	app.SetDataDir(*dataDir)
	if *mcpBridge { // 不建窗口、不初始化数据目录，只做 stdio ↔ 本机 HTTP 的转发（见 mcpbridge.go）
		os.Exit(runMCPBridge())
	}
	if msg := rootWarning(runtime.GOOS, os.Geteuid()); msg != "" {
		log.Println(msg)
	}
	if warn := update.SystemdEnvWarning(); warn != "" {
		log.Println("【服务单元提醒】" + warn)
	}
	setDPIAware() // 高 DPI 屏清晰渲染：必须在任何窗口创建前声明 DPI 感知（解析命令行参数不建窗口，放在后面也一样）

	// 同一个文件夹里只许同时开一份 MineDeck，避免两份进程互相覆盖配置和数据。
	// 放在 -mcp 之后（stdio 桥本来就要和运行中的主程序并存）、app.Init 之前（被拦下的第二份不碰任何数据文件）。
	var releaseInstance func()
	if baseDir, err := app.ResolveDataDir(); err == nil {
		var ok bool
		releaseInstance, ok = ensureSingleInstance(baseDir, *nogui || *minimized)
		if !ok {
			os.Exit(1)
		}
		defer releaseInstance()
	}

	if err := app.Init(); err != nil {
		fatal("初始化数据文件夹失败: " + err.Error())
	}
	if runtime.GOOS == "linux" {
		app.SetStorageReady(true)
		_ = app.EnsureDirs()
		if _, err := app.EnsureDataDir(); err != nil {
			fatal("准备数据目录失败: " + err.Error())
		}
		_ = os.MkdirAll(filepath.Join(app.Base, "imports"), 0o750)
		_ = os.Chmod(filepath.Join(app.Base, "imports"), 0o750)
		if _, err := web.LoadOrCreateLocalToken(); err != nil {
			fatal("初始化本机安全令牌失败: " + err.Error())
		}
	}
	stopWatching := waitForWatchdog(macLaunch, func() func() {
		return procutil.StartWatchdog(app.Base)
	})
	defer stopWatching()
	if macLaunch != nil {
		defer macLaunch.Close()
	}
	procutil.InitJob() // 确保程序退出后不残留 java/frpc 进程
	if err := autostart.RemoveLegacy(); err != nil {
		log.Println("删除旧版（AutoMCHUB）开机自启项失败:", err)
	}

	mgr, err := inst.NewManager()
	if err != nil {
		fatal("加载服务器列表失败: " + err.Error())
	}
	go mgr.MigrateLog4j(context.Background()) // 已经建好的服务器，log4shell 防护整理成现在的做法：换、补、摘、换成自带的（见 inst/log4j_migrate.go）
	go sweepStaleTemps(mgr)                   // 以前被强退、断电时没写完留下的临时文件，后台清一遍
	tun := tunnel.NewManager()
	tun.MigrateGlobalFrps()                        // 老自建 frps 隧道迁移到全局服务端设置（仅首次且存在自建隧道时写盘）
	tun.FollowInstances(func(name string) string { // 开了跟随启动的隧道跟着实例启停
		i, err := mgr.Get(name)
		if err != nil {
			return "stopped"
		}
		return i.Status()
	})
	webhook.Init()
	go java.Scan() // 后台扫描本机已装 Java，创建实例时可直接复用
	// AI 接入层：没配置 AI 时什么也不做、不联网；配置了要花钱的服务商，才在后台检查价格数据（缓存超过 7 天才下载）
	aiSvc := catalog.NewAI()
	aiSvc.Start()

	cfg := app.GetConfig()
	mode := cfg.EffectiveListenMode()
	hasPassword := cfg.AccessPasswordHash != ""
	var tlsReloader *web.CertReloader
	if cfg.HasTLS() {
		if err := checkTLSKeyPerm(cfg.TLSKeyFile); err != nil {
			fatal("HTTPS 私钥安全校验失败: " + err.Error())
		}
		var err error
		tlsReloader, err = web.NewCertReloader(cfg.TLSCertFile, cfg.TLSKeyFile)
		if err != nil {
			fatal("加载 HTTPS 证书或私钥失败: " + err.Error())
		}
		web.SetActiveCertReloader(tlsReloader)
		app.RuntimeTLS = true
	}

	if !hasPassword {
		if mode != app.ListenModeLocal {
			log.Println("警告：未设置访问密码，强制仅绑定 127.0.0.1（本机模式）")
		}
		mode = app.ListenModeLocal
	} else if mode == app.ListenModePublic {
		hasProxyPublic := len(cfg.TrustedProxies) > 0 && hasNonEmptyCLI(cfg.AllowedHosts)
		if tlsReloader == nil && !hasProxyPublic {
			log.Println("错误：public 模式缺少内置 HTTPS 证书或完整的受信任反代（trustedProxies + allowedHosts），自动降级为 lan 私网白名单拦截公网明文连接")
			mode = app.ListenModeLAN
		}
	}

	if currentEUid() == 0 {
		log.Println("安全警告：检测到正以 root (uid=0) 运行 MineDeck，强烈建议改用无登录 shell 的低权限系统用户 minedeck")
		if mode != app.ListenModeLocal && !*allowRoot {
			fatal("拒绝在 root 权限下直接开启远程监听（请改用低权限 minedeck 用户，或仅限特殊容器环境显式传 --allow-root）")
		}
	}

	bindHost := resolveMainBindHost(mode, hasPassword, tlsReloader != nil, cfg.TrustedProxies)

	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", bindHost, *port))
	if err != nil {
		// 仅 Linux 无界面版或命令行显式指定 -port 时端口被占直接报错退出；Windows/macOS 未传 -port 时维持自动改用随机端口
		if shouldFailOnPortBusy(runtime.GOOS, portExplicit) {
			fatal(fmt.Sprintf("无法监听端口 %s:%d（请检查端口是否已被占用）: %v", bindHost, *port, err))
		}
		ln, err = net.Listen("tcp", bindHost+":0")
		if err != nil {
			fatal("无法监听本地端口: " + err.Error())
		}
	}
	addr := ln.Addr().(*net.TCPAddr)
	app.LANListening = bindHost == "0.0.0.0"
	app.RuntimeListenMode = mode

	var localLn net.Listener
	if web.HasLoopbackProxy(cfg.TrustedProxies) {
		lp := cfg.EffectiveLocalPort()
		if lp == addr.Port {
			_ = ln.Close()
			fatal(fmt.Sprintf("回环管理端口 localPort(%d) 与主监听端口冲突，请修改 config.json 的 localPort", lp))
		}
		localLn, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", lp))
		if err != nil {
			_ = ln.Close()
			fatal(fmt.Sprintf("无法监听回环管理端口 127.0.0.1:%d（用于 SSH 端口转发，不可与现有服务冲突）: %v", lp, err))
		}
		app.RuntimeLocalPort = localLn.Addr().(*net.TCPAddr).Port
		app.RuntimeTrustLoopbackProx = true
		app.SetLocalAdminPort(app.RuntimeLocalPort)
	} else {
		app.SetLocalAdminPort(0)
	}

	effectiveLocalPort := addr.Port
	if app.RuntimeLocalPort > 0 {
		effectiveLocalPort = app.RuntimeLocalPort
	}
	if runtime.GOOS == "linux" {
		writeListenRuntime(addr.Port, app.RuntimeLocalPort, app.RuntimeTLS)
		defer removeListenRuntime()
	}

	if runtime.GOOS != "linux" {
		if app.LANListening {
			log.Println("局域网访问已启用（密码保护），手机/其他设备可通过本机 IP 访问")
		}
	} else if mode == app.ListenModeLAN && !app.RuntimeTLS {
		log.Println("局域网访问已启用（未配 HTTPS，仅允许局域网/私网地址接入）")
	} else if mode == app.ListenModeLAN && app.RuntimeTLS {
		log.Println("局域网访问已启用（已启用 HTTPS，仅允许局域网/私网地址接入）")
	} else if mode == app.ListenModePublic {
		log.Println("公网访问已启用（已强制 HTTPS 与 allowedHosts 防护）")
	}

	tok := web.CurrentLocalToken()
	url := uiURL(effectiveLocalPort, tok)
	if app.RuntimeTLS && app.RuntimeLocalPort == 0 {
		url = fmt.Sprintf("https://127.0.0.1:%d/#token=%s", effectiveLocalPort, tok)
	}
	accounts := catalog.NewAccounts(tun, addr.Port)
	// 云服务器框只能开在装好了宿主来源过滤的窗口里；-nogui 不开窗口，也就不许开框
	var cloudFrameOK func() bool
	if !*nogui {
		cloudFrameOK = WebViewMessageGuardEnabled
	}
	newsSvc := catalog.NewNews()
	newsSvc.Start() // 后台取一次资讯，胶囊上的新内容小点靠它；缓存不到 6 小时不取，还没同意协议时也不取
	env := catalog.Env{
		Mgr: mgr, Tun: tun, AI: aiSvc, Port: addr.Port, Token: tok, Accounts: accounts, News: newsSvc,
		CloudFrameOK: cloudFrameOK,
		Shutdown: func() {
			if web.OnShutdown != nil {
				web.OnShutdown()
			}
		},
	}
	env.InitCloud()
	reg := catalog.New(env)
	asst := catalog.NewAssistant(reg, aiSvc, tok)
	mcpSvc := catalog.NewMCP(reg, tok, aiSvc, appLinks())
	handler := web.New(mgr, tun, reg, asst, web.WithMCP(mcpSvc))
	var uploads web.UploadGroup

	go func() {
		srv := &http.Server{
			Handler:           handler,
			BaseContext:       uploads.BaseContext,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
		var ser error
		if tlsReloader != nil {
			srv.TLSConfig = tlsReloader.TLSConfig()
			ser = srv.ServeTLS(ln, "", "")
		} else {
			ser = srv.Serve(ln)
		}
		if ser != nil && !errors.Is(ser, http.ErrServerClosed) {
			log.Println("HTTP 服务退出:", ser)
		}
	}()
	if localLn != nil {
		go func() {
			localSrv := &http.Server{
				Handler:           handler,
				BaseContext:       uploads.BaseContext,
				ReadHeaderTimeout: 10 * time.Second,
				IdleTimeout:       120 * time.Second,
				ConnContext: func(ctx context.Context, _ net.Conn) context.Context {
					return web.WithLocalPort(ctx)
				},
			}
			if ser := localSrv.Serve(localLn); ser != nil && !errors.Is(ser, http.ErrServerClosed) {
				log.Println("回环管理端口服务退出:", ser)
			}
		}()
	}

	sockPath, stopSock, sockErr := startLocalSocketServer(handler)
	if sockErr != nil {
		log.Println("提示：未启用 local.sock:", sockErr)
	} else {
		defer stopSock()
		if sockPath != "" {
			mcpSvc.SetSocketPath(sockPath)
		}
	}

	serveMCPPort, wantedMCPPort := mcpPortArgs(addr.Port, *port, app.RuntimeLocalPort)
	mcpSvc.Start(serveMCPPort, wantedMCPPort) // 打开着 MCP 接口时写运行时文件（端口），stdio 桥据此找到这个 MineDeck
	if runtime.GOOS == "linux" {
		listenScheme := "http"
		if app.RuntimeTLS {
			listenScheme = "https"
		}
		log.Printf("MineDeck 已启动，监听 %s://%s:%d；本机令牌已写入数据目录，可运行 minedeck url 查看管理地址", listenScheme, bindHost, addr.Port)
	} else {
		log.Println("MineDeck 已启动:", url)
	}
	// 随 MineDeck 启动（#47）：每次启动（开机自动启动、手动打开、更新以后重开）都把开了这一项的服务器依次开一遍。
	// 放在这里：换地图的恢复、开服前的回调（catalog.New）都已经接好，网页服务起来了界面看得到状态；不等窗口（托盘里、-nogui 照样开）。
	// 没成的弹一次托盘气泡（见 autostart_notice*.go）
	go mgr.AutoStartAll(inst.AutoStartOptions{Notify: notifyAutoStartFailed})

	// 启动时静默检查更新（可在设置中开关；写渠道与结果日志，查到新版本时记入内存供界面安静提示）
	if cfg := app.GetConfig(); cfg.CheckUpdateOnStart && cfg.UpdateRepo != "" {
		go func(repo string) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			update.RunStartupCheck(ctx, repo, log.Printf)
		}(cfg.UpdateRepo)
	}

	sig := make(chan os.Signal, 1)
	notifyShutdownSignals(sig)
	web.OnShutdown = func() {
		select {
		case sig <- os.Interrupt:
		default:
		}
	}

	// 正在运行（含启动中、停止中）的服务器台数：没开「最小化到托盘」时关窗据此决定要不要先确认（见 tray_windows.go）
	runningServers = func() int {
		n := 0
		for _, i := range mgr.List() {
			if i.Status() != "stopped" {
				n++
			}
		}
		return n
	}

	// 退出前的收尾：正常退出时在下面执行，Windows 关机、重启、注销时由 sessionend_windows.go 先执行。
	// 两边撞上时只做一遍，后到的等先到的做完。
	stopAll := sync.OnceFunc(func() {
		log.Println("正在停止所有运行中的服务器与隧道...")
		// 先删掉 MCP 的运行时文件：stdio 桥马上知道 MineDeck 关了
		mcpSvc.Stop()
		// 先取消上传，给各自的处理函数时间关闭并清理临时文件。磁盘卡住时仍要继续停服。
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := uploads.Shutdown(ctx); err != nil {
			log.Printf("等待上传清理超时: %v", err)
		}
		cancel()
		env.Cloud.Close()
		accounts.Close()
		musicshare.ShutdownAll("MineDeck 已退出") // 音乐共享（第五阶段）：先停广播（给桥接模组发 END、停采集），再关服
		companion.ShutdownAll("MineDeck 已退出")  // AI 伙伴（第七阶段）：给伙伴模组发 END 断开（伙伴和任务留在游戏里）
		tun.StopAll()
		mgr.ShutdownForExit(30 * time.Second)
	})
	startSessionEndGuard(runningServers, stopAll, web.OnShutdown)

	if *nogui {
		<-sig
	} else if !openWebView(url, sig, *minimized) {
		if runtime.GOOS == "darwin" {
			macFallback(url, *minimized)
		} else {
			log.Println("WebView2 不可用，使用默认浏览器打开界面")
			_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
		}
		<-sig
	}

	stopAll()
	if code := update.ExitCode(); code != 0 {
		if releaseInstance != nil {
			releaseInstance()
		}
		os.Exit(code)
	}
}

// staleTempAge 临时文件多久没动过才清：正在写的一直在变，写完等着改名的那一下只有几毫秒，一小时绰绰有余。
const staleTempAge = time.Hour

// sweepStaleTemps 清掉 MineDeck 自己留下、很久没动过的临时文件（见 internal/tmpsweep）。只在程序启动后做一遍。
func sweepStaleTemps(mgr *inst.Manager) {
	list := mgr.List()
	insts := make([]tmpsweep.Instance, len(list))
	for k, i := range list {
		insts[k] = tmpsweep.Instance{Dir: i.Dir, Name: i.Name}
	}
	if r := tmpsweep.Startup(app.Base, app.CacheDir, app.RuntimesDir, app.AllBackupRoots(), insts, staleTempAge); r.Files > 0 {
		log.Printf("清掉了 %d 个以前没写完留下的临时文件，共 %.1f MB", r.Files, float64(r.Bytes)/(1<<20))
	}
	// 详情页「文件」上传、解压、复制、压缩用的临时文件夹（.minedeck/文件管理临时）：tmpsweep 只认固定名字的单个文件，这一处另清
	n := 0
	for _, i := range list {
		n += instfiles.SweepStaging(i.Dir, staleTempAge)
	}
	if n > 0 {
		log.Printf("清掉了 %d 项文件管理以前没传完、没解压完留下的临时文件", n)
	}
}

// Windows 上更新、搬家等操作仍要求数据和程序在同一目录。
func validateDataDir(goos, flagDir, envDir string) error {
	if goos == "windows" {
		if flagDir != "" {
			return fmt.Errorf("参数 -datadir 仅在 Linux 和 macOS 上可用")
		}
		if envDir != "" {
			return fmt.Errorf("环境变量 %s 仅在 Linux 和 macOS 上可用", app.EnvDataDir)
		}
	}
	return nil
}

func rootWarning(goos string, euid int) string {
	if goos == "linux" && euid == 0 {
		return "【安全提醒】MineDeck 正在以 root 身份运行，服务器和插件也会以 root 身份运行。建议改用专门的普通用户，或用安装脚本将 MineDeck 安装为服务。"
	}
	return ""
}

func fatal(msg string) {
	reportMacFailure(macLaunch, msg, macFatal)
	log.Println(msg)
	if runtime.GOOS == "windows" {
		// GUI 子系统下没有控制台，弹窗提示
		_ = exec.Command("mshta", "javascript:alert('MineDeck 启动失败：\\n"+msg+"');close()").Run()
	}
	os.Exit(1)
}

func resolveMainBindHost(mode string, hasPassword, hasTLS bool, trustedProxies []string) string {
	if mode == app.ListenModeLocal || !hasPassword {
		return "127.0.0.1"
	}
	// public 模式下若未配内置/外部 TLS 证书且受信任反代全为本机回环地址，主监听只绑 127.0.0.1，避免暴露明文服务给同网段其他主机
	if mode == app.ListenModePublic && !hasTLS && web.AllLoopbackProxies(trustedProxies) {
		return "127.0.0.1"
	}
	return "0.0.0.0"
}

func shouldFailOnPortBusy(goos string, portExplicit bool) bool {
	return goos == "linux" || portExplicit
}

func mcpPortArgs(mainPort, requestedPort, localAdminPort int) (servePort, wantedPort int) {
	if localAdminPort > 0 {
		return localAdminPort, localAdminPort
	}
	return mainPort, requestedPort
}

func hasNonEmptyCLI(list []string) bool {
	for _, s := range list {
		if len(s) > 0 {
			for _, r := range s {
				if r != ' ' && r != '\t' {
					return true
				}
			}
		}
	}
	return false
}
