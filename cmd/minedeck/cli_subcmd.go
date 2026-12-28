package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/atomicfile"
	"minedeck/internal/ops/catalog"
	"minedeck/internal/web"
)

const listenRuntimeFilename = "listen.json"

type listenRuntime struct {
	PID       int  `json:"pid"`
	Port      int  `json:"port"`
	LocalPort int  `json:"localPort,omitempty"`
	HTTPS     bool `json:"https,omitempty"`
}

func writeListenRuntime(port, localPort int, isHTTPS bool) {
	if runtime.GOOS != "linux" {
		return
	}
	d, err := app.EnsureDataDir()
	if err != nil {
		return
	}
	b, _ := json.MarshalIndent(listenRuntime{
		PID:       os.Getpid(),
		Port:      port,
		LocalPort: localPort,
		HTTPS:     isHTTPS,
	}, "", "  ")
	_ = atomicfile.Write(filepath.Join(d, listenRuntimeFilename), b, 0o600)
}

func removeListenRuntime() {
	if runtime.GOOS != "linux" || app.Base == "" {
		return
	}
	_ = os.Remove(filepath.Join(app.DataDir(), listenRuntimeFilename))
}

func readListenRuntime(dataDir string) (listenRuntime, bool) {
	b, err := os.ReadFile(filepath.Join(dataDir, "data", listenRuntimeFilename))
	if err != nil {
		return listenRuntime{}, false
	}
	var rt listenRuntime
	if json.Unmarshal(b, &rt) != nil || rt.Port <= 0 {
		return listenRuntime{}, false
	}
	return rt, true
}

// maybeRunSubcommand 识别 setup / passwd / auth-unban / url / token-reset / tls-regen / tls-fingerprint / config 子命令。
func maybeRunSubcommand(args []string) (handled bool, code int) {
	var globalDataDir string
	subIdx := -1
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "-datadir" || a == "--datadir" {
			if i+1 < len(args) {
				globalDataDir = args[i+1]
				i++
			}
			continue
		}
		if strings.HasPrefix(a, "-datadir=") {
			globalDataDir = strings.TrimPrefix(a, "-datadir=")
			continue
		}
		if strings.HasPrefix(a, "--datadir=") {
			globalDataDir = strings.TrimPrefix(a, "--datadir=")
			continue
		}
		if strings.HasPrefix(a, "-") {
			return false, 0
		}
		subIdx = i
		break
	}
	if subIdx < 0 {
		return false, 0
	}
	cmd := args[subIdx]
	rest := args[subIdx+1:]
	switch cmd {
	case "setup":
		return true, exitOnErr(runSetupCmd(globalDataDir, rest))
	case "passwd":
		return true, exitOnErr(runPasswdCmd(globalDataDir, rest))
	case "auth-unban":
		return true, exitOnErr(runAuthUnbanCmd(globalDataDir, rest))
	case "url":
		return true, exitOnErr(runURLCmd(globalDataDir, rest))
	case "token-reset":
		return true, exitOnErr(runTokenResetCmd(globalDataDir, rest))
	case "tls-regen":
		return true, exitOnErr(runTLSRegenCmd(globalDataDir, rest))
	case "tls-fingerprint":
		return true, exitOnErr(runTLSFingerprintCmd(globalDataDir, rest))
	case "config":
		return true, exitOnErr(runConfigCmd(globalDataDir, rest))
	case "tos":
		return true, exitOnErr(runTOSCmd(rest))
	default:
		// 窗口版上把文件拖到程序图标，系统会把它的路径当参数传进来：照常打开，不当成拼错的子命令
		if runtime.GOOS != "linux" {
			return false, 0
		}
		return true, unknownSubcommand(cmd)
	}
}

func unknownSubcommand(cmd string) int {
	fmt.Fprintf(os.Stderr, "未知子命令 %q。可用子命令：setup、passwd、auth-unban、url、token-reset、tls-regen、tls-fingerprint、config、tos。\n", cmd)
	return 2
}

func subcommandUsage(w io.Writer, fs *flag.FlagSet) {
	fmt.Fprintf(w, "用法：minedeck %s", fs.Name())
	if fs.Name() != "tos" {
		fmt.Fprint(w, " [选项]")
	}
	if fs.Name() == "auth-unban" {
		fmt.Fprint(w, " [IP、CIDR 或 all]")
	}
	fmt.Fprintln(w)
	fs.VisitAll(func(f *flag.Flag) {
		kind, usage := flag.UnquoteUsage(f)
		fmt.Fprintf(w, "  --%s", f.Name)
		switch kind {
		case "int":
			fmt.Fprint(w, " <整数>")
			if f.DefValue != "0" {
				usage += "（默认 " + f.DefValue + "）"
			}
		case "string":
			fmt.Fprint(w, " <文本>")
		}
		fmt.Fprintf(w, "\n      %s\n", usage)
	})
}

// parseInterspersedFlags 支持位置参数与旗标混排（例如 `minedeck auth-unban all --datadir /dir`），
// 并在遇到 `--` 时停止旗标解析。
func parseInterspersedFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	// 区分主动查看帮助与解析失败，分别写入标准输出和错误输出。
	fs.Usage = func() {}
	var pos []string
	rest := args
	for len(rest) > 0 {
		if rest[0] == "--" {
			pos = append(pos, rest[1:]...)
			break
		}
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				subcommandUsage(os.Stdout, fs)
			} else {
				subcommandUsage(fs.Output(), fs)
			}
			return nil, err
		}
		rem := fs.Args()
		if len(rem) == 0 {
			break
		}
		consumed := len(rest) - len(rem)
		if consumed > 0 && rest[consumed-1] == "--" {
			pos = append(pos, rem...)
			break
		}
		pos = append(pos, rem[0])
		rest = rem[1:]
	}
	return pos, nil
}

func exitOnErr(err error) int {
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "错误：", err)
		return 1
	}
	return 0
}

func rejectPlainPasswordFlag(args []string) error {
	for _, a := range args {
		if a == "-password" || a == "--password" || strings.HasPrefix(a, "-password=") || strings.HasPrefix(a, "--password=") {
			return errors.New("禁止通过命令行明文参数传递密码，请改用终端无回显交互输入或 --password-stdin")
		}
	}
	return nil
}

func resolveDataDirForCLI(dirFlag string) (string, error) {
	if strings.TrimSpace(dirFlag) != "" {
		app.SetDataDir(dirFlag)
	}
	return app.ResolveDataDir()
}

var (
	callLocalSocketFn   = callLocalSocket
	probeSingleWriterFn = probeSingleWriter
)

// localSocketError 是 local.sock 接口回的 4xx / 5xx。ConfigWritten 对应报错里的 configWritten：
// /_local/config 已经把配置写进 config.json，只是后面的步骤（清空会话文件）失败了。
type localSocketError struct {
	Status        int
	Msg           string
	ConfigWritten bool
}

func (e *localSocketError) Error() string { return fmt.Sprintf("%s (HTTP %d)", e.Msg, e.Status) }

// localSocketHTTPError 把 local.sock 接口的报错响应换成错误；响应体不是带 error 的 JSON 时照原文报。
func localSocketHTTPError(status int, raw []byte) error {
	var body struct {
		Error         string `json:"error"`
		ConfigWritten bool   `json:"configWritten"`
	}
	if json.Unmarshal(raw, &body) == nil && body.Error != "" {
		return &localSocketError{Status: status, Msg: body.Error, ConfigWritten: body.ConfigWritten}
	}
	return fmt.Errorf("HTTP %d: %s", status, string(raw))
}

// isConfigWrittenErr 报错是不是「配置已经写进去了、后面的步骤失败」那种。
func isConfigWrittenErr(err error) bool {
	var le *localSocketError
	return errors.As(err, &le) && le.ConfigWritten
}

// selfSignedCertInUse 这次要写的内置自签证书是不是正在用的那一对：setup 之前的配置已经指着这两个路径
// （重跑 setup、重新生成同一对内置证书）。
func selfSignedCertInUse(prev app.Config, certPath, keyPath string) bool {
	return prev.TLSCertFile == certPath && prev.TLSKeyFile == keyPath
}

func writeSetupSelfSignedCert(dataDir string, certPEM, keyPEM []byte) error {
	if _, _, err := web.WriteSelfSignedCertPEM(dataDir, certPEM, keyPEM); err != nil {
		return fmt.Errorf("写入自签名 HTTPS 证书失败：%w", err)
	}
	return nil
}

// runSingleWriter 执行跨进程「单写者」路由：
// 持有 .minedeck.lock 说明后台主服务未在跑，直接在锁内以 0600 原子写盘；
// 锁被占用则通过 0600 local.sock 调主服务内存锁原子更新。
func runSingleWriter(dataDir string, ifRunning func() error, ifStopped func() error) error {
	if err := ensureDataDirOwnerForRoot(dataDir, "write"); err != nil {
		return err
	}
	rel, acquired, err := probeSingleWriterFn(dataDir)
	if err != nil {
		return fmt.Errorf("检查数据目录锁失败：%w", err)
	}
	if acquired {
		defer rel()
		if err := app.Init(); err != nil {
			return err
		}
		app.SetStorageReady(true)
		if err := app.EnsureDirs(); err != nil {
			return err
		}
		if _, err := app.EnsureDataDir(); err != nil {
			return err
		}
		if runtime.GOOS != "windows" {
			_ = os.MkdirAll(filepath.Join(dataDir, "imports"), 0o750)
			_ = os.Chmod(filepath.Join(dataDir, "imports"), 0o750)
		}
		return ifStopped()
	}
	return ifRunning()
}

func readValidatedPassword(passwordStdin bool) (string, error) {
	var pw string
	if passwordStdin {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return "", err
		}
		pw = strings.TrimRight(string(raw), "\r\n")
	} else {
		p1, err := readPasswordNoEcho("请输入访问密码（至少 12 位）：")
		if err != nil {
			return "", err
		}
		p2, err := readPasswordNoEcho("请再次输入密码确认：")
		if err != nil {
			return "", err
		}
		if p1 != p2 {
			return "", errors.New("两次输入的密码不一致")
		}
		pw = p1
	}
	if err := app.ValidateAccessPassword(pw); err != nil {
		return "", err
	}
	return pw, nil
}

func splitCommaList(s string) []string {
	out := []string{}
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func runSetupCmd(globalDir string, args []string) error {
	if err := rejectPlainPasswordFlag(args); err != nil {
		return err
	}
	fs := flag.NewFlagSet("setup", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	showTOS := fs.Bool("show-tos", false, "显示第 2 版《MineDeck 用户服务协议与免责声明》全文并退出")
	acceptTOS := fs.Bool("accept-tos", false, "确认已阅读并同意第 2 版《MineDeck 用户服务协议与免责声明》（开源按现状提供、非官方声明、遵守 EULA 与运营合规责任）")
	passwordStdin := fs.Bool("password-stdin", false, "从标准输入读取密码")
	modeFlag := fs.String("mode", "", "监听模式：local | lan | public")
	localPortFlag := fs.Int("local-port", app.DefaultLocalPort, "回环反代分口时的本机管理端口")
	httpsFlag := fs.Bool("https", false, "为 lan/public 自动生成本地自签 HTTPS 证书")
	hostFlag := fs.String("host", "", "允许的访问地址或域名（逗号分隔，可含端口如 :8443）")
	certFlag := fs.String("tls-cert", "", "自有 HTTPS 证书文件（PEM）")
	keyFlag := fs.String("tls-key", "", "自有 HTTPS 私钥文件（PEM）")
	proxiesFlag := fs.String("trusted-proxies", "", "受信任反向代理 IP/CIDR（逗号分隔）")
	portFlag := fs.Int("port", app.DefaultWebPort, "主 Web 服务监听端口（用于生成默认 allowedHosts）")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("setup 不接受额外位置参数：%s", strings.Join(pos, " "))
	}
	if *showTOS {
		printFullTOS(os.Stdout)
		return nil
	}
	if *localPortFlag < 1 || *localPortFlag > 65535 {
		return fmt.Errorf("无效 --local-port：%d（有效范围 1-65535）", *localPortFlag)
	}
	if *portFlag < 1 || *portFlag > 65535 {
		return fmt.Errorf("无效 --port：%d（有效范围 1-65535）", *portFlag)
	}

	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}
	if err := ensureDataDirOwnerForRoot(dataDir, "setup"); err != nil {
		return err
	}

	reader := bufio.NewReader(os.Stdin)
	if !*acceptTOS {
		fmt.Println("MineDeck 是开源免费的 Minecraft Java 版服务端部署与管理工具，仅从公开上游渠道获取服务端并遵循 GNU AGPL-3.0 协议按“现状”提供。")
		fmt.Println("继续初始化即表示同意第 2 版《用户服务协议与免责声明》（全文可运行 minedeck tos 或 minedeck setup --show-tos 查看，亦见官网 https://minedeck.cn ）。")
		fmt.Print("是否同意以上协议并继续初始化？[y/N]: ")
		ans, _ := reader.ReadString('\n')
		ans = strings.ToLower(strings.TrimSpace(ans))
		if ans != "y" && ans != "yes" {
			return errors.New("未同意用户协议，已取消初始化")
		}
	}

	mode := app.NormalizeListenMode(*modeFlag)
	if mode == "" {
		if *modeFlag != "" {
			return fmt.Errorf("未知监听模式 %q（可选 local | lan | public）", *modeFlag)
		}
		if *passwordStdin {
			mode = app.ListenModeLocal
		} else {
			fmt.Println("请选择远程监听模式：")
			fmt.Println("  1) local  - 仅本机回环（SSH 隧道或同机反代）[默认]")
			fmt.Println("  2) lan    - 局域网或私有组网直连")
			fmt.Println("  3) public - 公网加密访问（必须启用 HTTPS 或 HTTPS 反代）")
			fmt.Print("请输入选项 [1/2/3]（默认 1）：")
			choice, _ := reader.ReadString('\n')
			switch strings.TrimSpace(choice) {
			case "2", "lan":
				mode = app.ListenModeLAN
			case "3", "public":
				mode = app.ListenModePublic
			default:
				mode = app.ListenModeLocal
			}
		}
	}

	pw, err := readValidatedPassword(*passwordStdin)
	if err != nil {
		return err
	}
	hash, err := app.HashAccessPassword(pw)
	if err != nil {
		return err
	}

	hosts := splitCommaList(*hostFlag)
	if len(hosts) > 0 {
		if err := web.ValidateAllowedHostEntries(hosts); err != nil {
			return err
		}
	}
	proxies := splitCommaList(*proxiesFlag)
	if err := web.ValidateTrustedProxies(proxies); err != nil {
		return err
	}
	certPath := strings.TrimSpace(*certFlag)
	keyPath := strings.TrimSpace(*keyFlag)
	if (certPath == "") != (keyPath == "") {
		return errors.New("--tls-cert 与 --tls-key 必须同时提供")
	}

	wantSelfSigned := *httpsFlag
	var fingerprint string

	switch mode {
	case app.ListenModePublic:
		if certPath != "" {
			if err := checkTLSKeyPerm(keyPath); err != nil {
				return err
			}
			if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
				return fmt.Errorf("证书或私钥无法加载：%w", err)
			}
			if len(hosts) == 0 && !*passwordStdin {
				fmt.Print("请输入公网访问域名或 IP（可含端口，多个以逗号分隔）：")
				line, _ := reader.ReadString('\n')
				hosts = splitCommaList(line)
			}
			if len(hosts) == 0 {
				return errors.New("public 模式必须通过 --host 指定至少一个 allowedHosts 访问地址")
			}
		} else if len(proxies) > 0 {
			if len(hosts) == 0 {
				return errors.New("使用受信任反向代理开启 public 模式时必须同时通过 --host 配置 allowedHosts")
			}
		} else {
			// 作者拍板选项二：无 Nginx 且无外部证书时自动生成本地自签名 HTTPS 证书（公网裸机 IP 开箱即用）
			wantSelfSigned = true
			if len(hosts) == 0 && !*passwordStdin {
				fmt.Print("请输入服务器公网 IP 或域名（将写入证书 SAN 与允许 Host 列表）：")
				line, _ := reader.ReadString('\n')
				hosts = splitCommaList(line)
			}
			if len(hosts) == 0 {
				return errors.New("请至少提供一项公网 IP 或域名（--host）以写入证书 SAN 与 allowedHosts")
			}
		}
	case app.ListenModeLAN:
		if !wantSelfSigned && certPath == "" && !*passwordStdin {
			fmt.Print("局域网模式下是否生成本地自签 HTTPS 证书（适合校园网/公司共享内网）？[y/N]: ")
			ans, _ := reader.ReadString('\n')
			ans = strings.ToLower(strings.TrimSpace(ans))
			if ans == "y" || ans == "yes" {
				wantSelfSigned = true
			}
		}
		if certPath != "" {
			if err := checkTLSKeyPerm(keyPath); err != nil {
				return err
			}
			if _, err := tls.LoadX509KeyPair(certPath, keyPath); err != nil {
				return fmt.Errorf("证书或私钥无法加载：%w", err)
			}
		}
	}

	if len(hosts) > 0 {
		if err := web.ValidateAllowedHostEntries(hosts); err != nil {
			return err
		}
	}
	var selfCertPEM, selfKeyPEM []byte
	if wantSelfSigned && certPath == "" {
		cPEM, kPEM, fp, _, err := web.BuildSelfSignedCert(hosts, mode == app.ListenModeLAN)
		if err != nil {
			return fmt.Errorf("生成自签名 HTTPS 证书失败：%w", err)
		}
		selfCertPEM, selfKeyPEM = cPEM, kPEM
		certPath = filepath.Join(dataDir, "data", app.SelfSignedCertFilename)
		keyPath = filepath.Join(dataDir, "data", app.SelfSignedKeyFilename)
		fingerprint = fp
	}

	// 若用户填的地址未带端口且非反代直连非常规端口，为 allowedHosts 自动补齐当前端口（去重）
	needPortInAllowed := len(proxies) == 0 && ((certPath != "" && *portFlag != 443) || (certPath == "" && *portFlag != 80))
	allowed := web.MergeAllowedHosts(nil, hosts, *portFlag, needPortInAllowed)
	if allowed == nil {
		allowed = []string{}
	}

	tosVersion := app.CurrentTosVersion
	accept := true
	onboarded := true
	var restartRequired bool
	// 自签证书和配置谁先落地，看这对证书这次在不在用（在线、离线一样）：
	//   - 不在用（第一次开自签，或者原来是别的证书、没有证书）：先写证书，写不成就报错退出、什么配置都不提交；
	//     写成了再提交配置。配置提交失败时刚写的证书留在那里没人用，不用删、也不用改回什么。
	//   - 在用（重跑 setup、重新生成同一对）：先提交配置、后写证书，免得配置被拒时已经把正在用的那一对换掉。
	//     写证书失败时原来那一对还在原处、配置本来就指着它们，如实报错就行。
	// 这样无论哪一步失败，配置都不会指向不存在的证书。
	err = runSingleWriter(dataDir, func() error {
		prevCfg, _ := readConfigReadOnly(dataDir) // 运行中的服务存盘的那份
		certFirst := len(selfCertPEM) > 0 && !selfSignedCertInUse(prevCfg, certPath, keyPath)
		if certFirst {
			if err := writeSetupSelfSignedCert(dataDir, selfCertPEM, selfKeyPEM); err != nil {
				return err
			}
		}
		payload := map[string]any{
			"listenMode":     mode,
			"localPort":      *localPortFlag,
			"tlsCertFile":    certPath,
			"tlsKeyFile":     keyPath,
			"trustedProxies": proxies,
			"allowedHosts":   allowed,
			"passwordHash":   hash,
			"tosAccepted":    accept,
			"tosVersion":     tosVersion,
			"onboarded":      onboarded,
		}
		var res struct {
			Data struct {
				RestartRequired bool `json:"restartRequired"`
			} `json:"data"`
		}
		// 旧服务没有返回该字段时仍提示重启。明确返回 false 时以服务端的实际监听状态为准。
		res.Data.RestartRequired = true
		cfgErr := callLocalSocketFn(dataDir, "/_local/config", payload, &res)
		if cfgErr != nil && !isConfigWrittenErr(cfgErr) {
			return cfgErr
		}
		// 在用的那一对：配置已经生效（包括「配置已写入但清空会话文件失败」）以后再换上新的
		if len(selfCertPEM) > 0 && !certFirst {
			if err := writeSetupSelfSignedCert(dataDir, selfCertPEM, selfKeyPEM); err != nil {
				return errors.Join(cfgErr, err)
			}
		}
		if cfgErr != nil {
			return cfgErr
		}
		restartRequired = res.Data.RestartRequired
		return nil
	}, func() error {
		if _, err := web.LoadOrCreateLocalToken(); err != nil {
			return err
		}
		certFirst := len(selfCertPEM) > 0 && !selfSignedCertInUse(app.GetConfig(), certPath, keyPath)
		if certFirst {
			if err := writeSetupSelfSignedCert(dataDir, selfCertPEM, selfKeyPEM); err != nil {
				return err
			}
		}
		if _, err := app.UpdateConfigStrict(func(c *app.Config) error {
			c.ListenMode = mode
			c.ListenLAN = mode != app.ListenModeLocal
			c.LocalPort = *localPortFlag
			c.TLSCertFile = certPath
			c.TLSKeyFile = keyPath
			c.TrustedProxies = append([]string(nil), proxies...)
			c.AllowedHosts = append([]string(nil), allowed...)
			c.AccessPasswordHash = hash
			c.TosAccepted = true
			c.TosVersion = app.CurrentTosVersion
			c.Onboarded = true
			return web.ValidateListenConfig(*c)
		}); err != nil {
			return err
		}
		if len(selfCertPEM) > 0 && !certFirst {
			if err := writeSetupSelfSignedCert(dataDir, selfCertPEM, selfKeyPEM); err != nil {
				// 配置（连同新密码）已经提交：会话文件照样清，两个错误一起报
				return errors.Join(err, clearOfflineSessionsFile())
			}
		}
		return clearOfflineSessionsFile()
	})
	if err != nil {
		return err
	}

	fmt.Printf("初始化完成：监听模式 = %s，数据目录 = %s\n", mode, dataDir)
	if fingerprint != "" {
		fmt.Printf("已生成自签名 HTTPS 证书：%s\n", certPath)
		fmt.Printf("证书 SHA-256 指纹（首次浏览器访问请核对）：\n  %s\n", fingerprint)
	}
	if len(hosts) > 0 {
		scheme := "https"
		if certPath == "" && len(proxies) == 0 && mode == app.ListenModeLAN {
			scheme = "http"
		}
		displayHost := strings.TrimSpace(hosts[0])
		defaultPort := 443
		if scheme == "http" {
			defaultPort = 80
		}
		if len(proxies) == 0 && !hasExplicitPort(displayHost) && *portFlag != defaultPort {
			displayHost = web.FormatHostWithPort(displayHost, *portFlag)
		} else if !hasExplicitPort(displayHost) && strings.Contains(displayHost, ":") && !strings.HasPrefix(displayHost, "[") {
			displayHost = "[" + displayHost + "]"
		}
		fmt.Printf("访问地址：%s://%s\n", scheme, displayHost)
	}
	if restartRequired {
		fmt.Println("注意：运行中的 MineDeck 服务尚未切换监听设置，请重启服务使其生效（restart）：")
		fmt.Println("  sudo systemctl restart minedeck")
	}
	fmt.Println("可运行 `minedeck url` 获取本机管理入口地址。")
	return nil
}

func hasExplicitPort(h string) bool {
	return web.HasExplicitPort(h)
}

// clearOfflineSessionsFile 离线 CLI 清空持久化会话文件：
// Linux 无界面版始终原子覆写空会话表并上抛写盘错误；
// 别的平台（Windows、macOS）不读也不写 sessions.json（会话只在内存里），直接返回，不探测、不覆写残留文件。
func clearOfflineSessionsFile() error {
	if !app.IsLinuxHeadless() {
		return nil
	}
	p := filepath.Join(app.DataDir(), "sessions.json")
	return atomicfile.Write(p, []byte("{\"version\":1,\"sessions\":[]}\n"), 0o600)
}

func runPasswdCmd(globalDir string, args []string) error {
	if err := rejectPlainPasswordFlag(args); err != nil {
		return err
	}
	fs := flag.NewFlagSet("passwd", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	passwordStdin := fs.Bool("password-stdin", false, "从标准输入读取新密码")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("passwd 不接受额外位置参数：%s", strings.Join(pos, " "))
	}
	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}
	if err := ensureDataDirOwnerForRoot(dataDir, "passwd"); err != nil {
		return err
	}
	pw, err := readValidatedPassword(*passwordStdin)
	if err != nil {
		return err
	}
	hash, err := app.HashAccessPassword(pw)
	if err != nil {
		return err
	}

	err = runSingleWriter(dataDir, func() error {
		return callLocalSocket(dataDir, "/_local/passwd", map[string]string{"passwordHash": hash}, nil)
	}, func() error {
		if _, err := app.UpdateConfigStrict(func(c *app.Config) error {
			c.AccessPasswordHash = hash
			return nil
		}); err != nil {
			return err
		}
		return clearOfflineSessionsFile()
	})
	if err != nil {
		return err
	}
	fmt.Println("访问密码已更新，所有远程会话均已失效，登录封禁记录已清零。")
	return nil
}

func runAuthUnbanCmd(globalDir string, args []string) error {
	fs := flag.NewFlagSet("auth-unban", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("auth-unban 最多接受 1 个目标参数（IP、CIDR 或 all），收到多余参数：%s", strings.Join(pos[1:], " "))
	}
	target := "all"
	if len(pos) == 1 {
		target = pos[0]
	}
	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}
	if err := ensureDataDirOwnerForRoot(dataDir, "auth-unban"); err != nil {
		return err
	}

	var removed int
	err = runSingleWriter(dataDir, func() error {
		var res struct {
			Data struct {
				Removed int `json:"removed"`
			} `json:"data"`
		}
		if err := callLocalSocket(dataDir, "/_local/auth-unban", map[string]string{"target": target}, &res); err != nil {
			return err
		}
		removed = res.Data.Removed
		return nil
	}, func() error {
		fmt.Println("主服务当前未在运行，内存中没有活跃封禁记录。")
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("已清除登录限制记录（target=%s, removed=%d）。\n", target, removed)
	return nil
}

func readConfigReadOnly(dataDir string) (app.Config, bool) {
	b, err := os.ReadFile(filepath.Join(dataDir, "config.json"))
	if err != nil {
		return app.Config{}, false
	}
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var cfg app.Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return app.Config{}, false
	}
	return cfg, true
}

func runURLCmd(globalDir string, args []string) error {
	fs := flag.NewFlagSet("url", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	portFlag := fs.Int("port", 0, "覆盖显示端口")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("url 不接受额外位置参数：%s", strings.Join(pos, " "))
	}
	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}
	tok, err := web.ReadLocalTokenForCLI(dataDir)
	if err != nil {
		return fmt.Errorf("未能读取本机访问令牌（%w）；若服务未曾初始化，请先启动一次服务或运行 minedeck setup", err)
	}

	port := app.DefaultWebPort
	scheme := "http"
	if rt, ok := readListenRuntime(dataDir); ok {
		if rt.LocalPort > 0 {
			port = rt.LocalPort
			scheme = "http"
		} else {
			port = rt.Port
			if rt.HTTPS {
				scheme = "https"
			}
		}
	} else if cfg, ok := readConfigReadOnly(dataDir); ok {
		// 离线时只读解析 config.json 推导默认端口与协议，绝不调用 app.Init() 触发建目录或密钥迁移写盘
		if web.HasLoopbackProxy(cfg.TrustedProxies) {
			port = cfg.EffectiveLocalPort()
			scheme = "http"
		} else if cfg.HasTLS() {
			scheme = "https"
		}
	}
	if *portFlag > 0 {
		port = *portFlag
	}
	fmt.Printf("%s://127.0.0.1:%d/next/#token=%s\n", scheme, port, tok)
	return nil
}

func runTokenResetCmd(globalDir string, args []string) error {
	fs := flag.NewFlagSet("token-reset", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("token-reset 不接受额外位置参数：%s", strings.Join(pos, " "))
	}
	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}
	if err := ensureDataDirOwnerForRoot(dataDir, "token-reset"); err != nil {
		return err
	}
	err = runSingleWriter(dataDir, func() error {
		return callLocalSocket(dataDir, "/_local/token-reset", nil, nil)
	}, func() error {
		_, err := web.ResetLocalToken()
		return err
	})
	if err != nil {
		return err
	}
	fmt.Println("本机访问令牌已重置，旧本机连接已断开；请运行 `minedeck url` 查看新的管理地址。")
	return nil
}

func runTLSRegenCmd(globalDir string, args []string) error {
	fs := flag.NewFlagSet("tls-regen", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	hostFlag := fs.String("host", "", "附加写入 SAN 与 allowedHosts 的 IP/域名（逗号分隔）")
	lanFlag := fs.Bool("lan", false, "自动将本机当前非回环局域网/私网网卡 IP 写入证书 SAN")
	portFlag := fs.Int("port", app.DefaultWebPort, "未写端口的 allowedHosts 补齐端口")
	forceFlag := fs.Bool("force", false, "强制覆盖自定义证书或未启用内置 TLS 时启用自签证书")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("tls-regen 不接受额外位置参数：%s", strings.Join(pos, " "))
	}
	portExplicit := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			portExplicit = true
		}
	})
	if portExplicit && (*portFlag < 1 || *portFlag > 65535) {
		return fmt.Errorf("无效 --port：%d（有效范围 1-65535）", *portFlag)
	}
	hosts := splitCommaList(*hostFlag)
	if len(hosts) > 0 {
		if err := web.ValidateAllowedHostEntries(hosts); err != nil {
			return err
		}
	}
	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}
	if err := ensureDataDirOwnerForRoot(dataDir, "tls-regen"); err != nil {
		return err
	}
	port := *portFlag
	if !portExplicit {
		if rt, ok := readListenRuntime(dataDir); ok && rt.Port >= 1 && rt.Port <= 65535 {
			port = rt.Port
		}
	}
	if port < 1 || port > 65535 {
		return fmt.Errorf("无效 --port：%d（有效范围 1-65535）", port)
	}

	var result web.RegenerateSelfSignedResult
	err = runSingleWriter(dataDir, func() error {
		payload := map[string]any{
			"hosts": hosts,
			"lan":   *lanFlag,
			"port":  port,
			"force": *forceFlag,
		}
		var res struct {
			Data web.RegenerateSelfSignedResult `json:"data"`
		}
		if err := callLocalSocketFn(dataDir, "/_local/tls-regen", payload, &res); err != nil {
			return err
		}
		result = res.Data
		return nil
	}, func() error {
		r, err := web.RegenerateSelfSignedTLS(dataDir, hosts, *lanFlag, port, *forceFlag)
		if err != nil {
			return err
		}
		result = r
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("已重新生成自签名证书：%s\n", result.CertFile)
	fmt.Printf("新证书 SHA-256 指纹：\n  %s\n", result.Fingerprint)
	if result.HotReloaded {
		fmt.Println("运行中的主服务已立即热加载新证书，无需重启。")
	} else if result.RestartRequired {
		if _, running := readListenRuntime(dataDir); running {
			fmt.Println("注意：运行中的 MineDeck 服务尚未切换证书，请重启服务使其生效：")
			fmt.Println("  sudo systemctl restart minedeck")
		}
	}
	return nil
}

// runTLSFingerprintCmd 只读打印当前 HTTPS 证书的 SHA-256 指纹：不调 app.Init()，不建目录，不写任何文件，
// 配置照 url 的离线分支用 readConfigReadOnly 直接读 config.json。指纹算法与 tls-regen / setup 打出的一致
// （都走 web.CertFingerprint）。
func runTLSFingerprintCmd(globalDir string, args []string) error {
	fs := flag.NewFlagSet("tls-fingerprint", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("tls-fingerprint 不接受额外位置参数：%s", strings.Join(pos, " "))
	}
	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}

	// 用哪张证书：只认服务正在用的那一张，也就是配置里的 TLSCertFile（setup --tls-cert 的自有证书和内置自签证书都写在这里）。
	// 不退到数据目录里去找自签证书：换过证书、改成反向代理以后那里可能还留着旧的，打出来就是错的指纹（Codex 12-19 复审）。
	// config.json 不存在或没开内置 HTTPS 时说没有启用；读不了（多半是没用 sudo，数据目录只有 minedeck 用户进得去）提示 sudo；
	// 读得到但解析不了直接报错，不猜。
	b, err := os.ReadFile(filepath.Join(dataDir, "config.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return errors.New("当前未启用内置 HTTPS，无法查询证书指纹")
	case errors.Is(err, os.ErrPermission):
		return fmt.Errorf("无权限读取配置文件，请运行 sudo -u minedeck minedeck tls-fingerprint（%v）", err)
	case err != nil:
		return fmt.Errorf("读取配置文件失败：%v", err)
	}
	var cfg app.Config
	if err := json.Unmarshal(bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF}), &cfg); err != nil {
		return fmt.Errorf("配置文件 config.json 解析失败，无法确定当前使用的证书：%v", err)
	}
	if !cfg.HasTLS() {
		return errors.New("当前未启用内置 HTTPS，无法查询证书指纹")
	}
	certPath := strings.TrimSpace(cfg.TLSCertFile)
	if !filepath.IsAbs(certPath) {
		// setup --tls-cert 收相对路径时原样存下；服务（minedeck.service 的 WorkingDirectory）在数据目录里运行，
		// 按数据目录解析，和服务读到的是同一张，不按运行这条命令时所在的目录。
		certPath = filepath.Join(dataDir, certPath)
	}
	raw, err := os.ReadFile(certPath)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("无权限读取证书文件 %s，请运行 sudo -u minedeck minedeck tls-fingerprint（%v）", certPath, err)
		}
		return fmt.Errorf("读取证书文件 %s 失败：%v", certPath, err)
	}

	// 取 PEM 里第一张 CERTIFICATE 块（叶证书）
	var der []byte
	for rest := raw; len(rest) > 0; {
		block, r := pem.Decode(rest)
		if block == nil {
			break
		}
		rest = r
		if block.Type == "CERTIFICATE" {
			der = block.Bytes
			break
		}
	}
	if der == nil {
		return fmt.Errorf("证书文件中未找到证书：%s", certPath)
	}
	fmt.Printf("证书 SHA-256 指纹：\n  %s\n证书文件：%s\n", web.CertFingerprint(der), certPath)
	return nil
}

func runConfigCmd(globalDir string, args []string) error {
	if err := rejectPlainPasswordFlag(args); err != nil {
		return err
	}
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	dirFlag := fs.String("datadir", globalDir, "数据目录")
	allowLocalAI := fs.Bool("allow-local-ai-url", false, "Linux 服务模式下是否允许 AI 接口访问本机回环与 ollama 预设")
	allowLocalWebhook := fs.Bool("allow-local-webhook-url", false, "Linux 服务模式下是否允许事件推送（Webhook）访问本机回环与内网私网地址（仍拦截云元数据与链路本地地址）")
	allowRemoteJavaAgent := fs.Bool("allow-remote-javaagent", false, "Linux 服务模式下是否允许远程管理员为服务器配置其文件夹内的 -javaagent 代理")
	serversDir := fs.String("servers-dir", "", "自定义服务器实例根目录（空字符串恢复默认）")
	backupsDir := fs.String("backups-dir", "", "自定义备份根目录（空字符串恢复默认）")
	updateRepo := fs.String("update-repo", "", "软件更新 GitHub 仓库（如 owner/repo）")
	listenMode := fs.String("listen-mode", "", "监听模式：local | lan | public")
	localPort := fs.Int("local-port", app.DefaultLocalPort, "回环反代分口时的本机管理端口")
	trustedProxies := fs.String("trusted-proxies", "", "受信任反向代理 IP/CIDR（逗号分隔）")
	allowedHosts := fs.String("allowed-hosts", "", "整份替换允许访问的 Host 列表（逗号分隔）")
	addAllowedHost := fs.String("add-allowed-host", "", "向允许访问的 Host 列表追加一项或多项（逗号分隔，保留既有项）")
	publicHost := fs.String("public-host", "", "玩家直连本服务器时使用的公网地址（域名或 IP，不含端口；仅用于显示；空字符串清除）")

	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("config 不接受额外位置参数：%s（布尔选项请写 --allow-local-ai-url=true、--allow-local-webhook-url=false 或 --allow-remote-javaagent=true 等）", strings.Join(pos, " "))
	}

	visited := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})

	payload := map[string]any{}
	var changed []string
	var normalizedMode string
	var cleanedServersDir, cleanedBackupsDir, cleanedUpdateRepo string
	var cleanedPublicHost string
	var parsedProxies, parsedHosts, addHosts []string

	if visited["allow-local-ai-url"] {
		payload["allowLocalAiUrl"] = *allowLocalAI
		changed = append(changed, fmt.Sprintf("allowLocalAiUrl=%v", *allowLocalAI))
	}
	if visited["allow-local-webhook-url"] {
		payload["allowLocalWebhookUrl"] = *allowLocalWebhook
		changed = append(changed, fmt.Sprintf("allowLocalWebhookUrl=%v", *allowLocalWebhook))
	}
	if visited["allow-remote-javaagent"] {
		payload["allowRemoteJavaAgent"] = *allowRemoteJavaAgent
		changed = append(changed, fmt.Sprintf("allowRemoteJavaAgent=%v", *allowRemoteJavaAgent))
	}
	if visited["servers-dir"] {
		cleanedServersDir = strings.TrimSpace(*serversDir)
		if cleanedServersDir != "" {
			cleanedServersDir = filepath.Clean(cleanedServersDir)
		}
		payload["serversDir"] = cleanedServersDir
		changed = append(changed, fmt.Sprintf("serversDir=%q", cleanedServersDir))
	}
	if visited["backups-dir"] {
		cleanedBackupsDir = strings.TrimSpace(*backupsDir)
		if cleanedBackupsDir != "" {
			cleanedBackupsDir = filepath.Clean(cleanedBackupsDir)
		}
		payload["backupsDir"] = cleanedBackupsDir
		changed = append(changed, fmt.Sprintf("backupsDir=%q", cleanedBackupsDir))
	}
	if visited["update-repo"] {
		cleanedUpdateRepo = strings.TrimSpace(*updateRepo)
		payload["updateRepo"] = cleanedUpdateRepo
		changed = append(changed, fmt.Sprintf("updateRepo=%q", cleanedUpdateRepo))
	}
	if visited["listen-mode"] {
		normalizedMode = app.NormalizeListenMode(*listenMode)
		if normalizedMode == "" {
			return fmt.Errorf("未知监听模式 %q（可选 local | lan | public）", *listenMode)
		}
		payload["listenMode"] = normalizedMode
		changed = append(changed, fmt.Sprintf("listenMode=%s", normalizedMode))
	}
	if visited["local-port"] {
		if *localPort < 1 || *localPort > 65535 {
			return fmt.Errorf("无效 --local-port：%d", *localPort)
		}
		payload["localPort"] = *localPort
		changed = append(changed, fmt.Sprintf("localPort=%d", *localPort))
	}
	if visited["trusted-proxies"] {
		parsedProxies = splitCommaList(*trustedProxies)
		if err := web.ValidateTrustedProxies(parsedProxies); err != nil {
			return err
		}
		payload["trustedProxies"] = parsedProxies
		changed = append(changed, fmt.Sprintf("trustedProxies=%v", parsedProxies))
	}
	if visited["allowed-hosts"] {
		parsedHosts = splitCommaList(*allowedHosts)
		if len(parsedHosts) > 0 {
			if err := web.ValidateAllowedHostEntries(parsedHosts); err != nil {
				return err
			}
		}
		payload["allowedHosts"] = parsedHosts
		changed = append(changed, fmt.Sprintf("allowedHosts=%v", parsedHosts))
	}
	if visited["add-allowed-host"] {
		addHosts = splitCommaList(*addAllowedHost)
		if len(addHosts) == 0 {
			return errors.New("--add-allowed-host 不能为空，请传入要追加的域名、IP 或「域名:端口」")
		}
		if err := web.ValidateAllowedHostEntries(addHosts); err != nil {
			return err
		}
		payload["addAllowedHosts"] = addHosts
		changed = append(changed, fmt.Sprintf("addAllowedHosts=%v", addHosts))
	}
	if visited["public-host"] {
		h, err := catalog.NormPublicHost(*publicHost)
		if err != nil {
			return err
		}
		cleanedPublicHost = h
		payload["publicHost"] = cleanedPublicHost
		changed = append(changed, fmt.Sprintf("publicHost=%q", cleanedPublicHost))
	}

	if len(payload) == 0 {
		return errors.New("请至少指定一项要修改的配置（如 --allow-local-ai-url=true、--allow-local-webhook-url=true、--allow-remote-javaagent=true、--servers-dir、--backups-dir、--update-repo、--public-host）")
	}

	dataDir, err := resolveDataDirForCLI(*dirFlag)
	if err != nil {
		return err
	}
	if err := ensureDataDirOwnerForRoot(dataDir, "config"); err != nil {
		return err
	}

	activePort := app.DefaultWebPort
	rt, running := readListenRuntime(dataDir)
	if running && rt.Port >= 1 && rt.Port <= 65535 {
		activePort = rt.Port
	}
	if visited["add-allowed-host"] {
		payload["port"] = activePort
	}

	var restartRequired bool
	err = runSingleWriter(dataDir, func() error {
		var res struct {
			Data struct {
				RestartRequired bool `json:"restartRequired"`
			} `json:"data"`
		}
		res.Data.RestartRequired = visited["listen-mode"] || visited["local-port"] || visited["trusted-proxies"]
		if err := callLocalSocketFn(dataDir, "/_local/config", payload, &res); err != nil {
			return err
		}
		restartRequired = res.Data.RestartRequired
		return nil
	}, func() error {
		updated, err := app.UpdateConfigStrict(func(c *app.Config) error {
			if visited["allow-local-ai-url"] {
				c.AllowLocalAIURL = *allowLocalAI
			}
			if visited["allow-local-webhook-url"] {
				c.AllowLocalWebhookURL = *allowLocalWebhook
			}
			if visited["allow-remote-javaagent"] {
				c.AllowRemoteJavaAgent = *allowRemoteJavaAgent
			}
			if visited["servers-dir"] {
				c.ServersDir = cleanedServersDir
			}
			if visited["backups-dir"] {
				c.BackupsDir = cleanedBackupsDir
			}
			if visited["update-repo"] {
				c.UpdateRepo = cleanedUpdateRepo
			}
			if visited["listen-mode"] {
				c.ListenMode = normalizedMode
				c.ListenLAN = normalizedMode != app.ListenModeLocal
			}
			if visited["local-port"] {
				c.LocalPort = *localPort
			}
			if visited["trusted-proxies"] {
				c.TrustedProxies = append([]string(nil), parsedProxies...)
			}
			if visited["allowed-hosts"] {
				c.AllowedHosts = append([]string(nil), parsedHosts...)
			}
			if visited["add-allowed-host"] {
				c.AllowedHosts = web.MergeAllowedHosts(c.AllowedHosts, addHosts, activePort, len(c.TrustedProxies) == 0)
			}
			if visited["public-host"] {
				c.PublicHost = cleanedPublicHost
			}
			return web.ValidateListenConfig(*c)
		})
		if err != nil {
			return err
		}
		if (visited["listen-mode"] || visited["trusted-proxies"]) && !web.RemoteAccessEnabled(updated) {
			return clearOfflineSessionsFile()
		}
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("配置已更新：%s\n", strings.Join(changed, ", "))
	if restartRequired {
		fmt.Println("注意：运行中的 MineDeck 服务尚未切换监听设置，请重启服务使其生效（restart）：")
		fmt.Println("  sudo systemctl restart minedeck")
	}
	if runtime.GOOS != "windows" && ((visited["servers-dir"] && cleanedServersDir != "") || (visited["backups-dir"] && cleanedBackupsDir != "")) {
		fmt.Println("提示：若服务运行在 systemd 沙箱中，请将新目录加入 ReadWritePaths drop-in 配置后重启服务。")
	}
	return nil
}

func runTOSCmd(args []string) error {
	fs := flag.NewFlagSet("tos", flag.ContinueOnError)
	pos, err := parseInterspersedFlags(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("tos 不接受额外位置参数：%s", strings.Join(pos, " "))
	}
	printFullTOS(os.Stdout)
	return nil
}

func printFullTOS(w io.Writer) {
	fmt.Fprintln(w, "《MineDeck 用户服务协议与免责声明》（第 2 版）")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "在下载、安装或使用 MineDeck（以下简称“本软件”）前，请仔细阅读本协议。您点击同意或实际使用本软件，即视为您已充分理解并同意接受本协议的全部约束。")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "本软件为开源、免费的 Minecraft Java 版服务端部署与管理辅助工具，仅从 Mojang、PaperMC 等公开上游渠道获取服务端程序并在本地配置运行环境。本软件不包含、不托管亦不分发任何游戏客户端，不修改游戏程序本体，亦不提供任何绕过或破解正版验证的功能。")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "1. 非官方声明与主体说明：本软件为独立开源项目，由个人作者发起并由开源社区贡献者共同参与开发与维护；随迹（杭州）信息技术有限公司仅为其提供官网托管、合规备案及相关基础设施支持，不改变本软件的社区开源属性。本项目及上述各方与 Mojang Studios、Microsoft 及网易公司（中国大陆地区《我的世界》运营方）均无任何隶属、合作、赞助或授权关系。NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT. “Minecraft”及相关商标归其各自权利人所有。")
	fmt.Fprintln(w, "2. 第三方协议遵守：使用本软件搭建与运行服务端，您须严格遵守 Minecraft 最终用户许可协议（EULA）、Microsoft 服务协议及上游服务端项目的相关条款。本软件仅适配国际 Java 版服务端架构，与中国版《我的世界》账号体系互不相通；如涉及中国版相关服务，请另行遵守网易用户协议。")
	fmt.Fprintln(w, "3. 正版合规与参数配置：本项目强烈建议您使用正版授权账号并开启正版验证。本软件仅提供对服务端原生配置文件的标准参数管理接口，不对任何规避验证的行为提供支持或引导；是否调整离线模式等配置由您自行决定并独立承担全部法律与安全后果。")
	fmt.Fprintln(w, "4. 第三方服务与对外运营责任：本软件不对其引导下载或接入的第三方服务端核心、运行环境及内网穿透工具的可用性、合法性与安全性作任何担保。当您通过公网映射或内网穿透向他人开放服务器时，您即作为该服务器的实际运营者，须独立遵守所在地法律法规（含网络安全、数据合规及未成年人保护相关规定），并对服务器内容与运营行为承担全部责任。")
	fmt.Fprintln(w, "5. 开源许可与责任限制：本软件源代码遵循 GNU AGPL-3.0 协议按“现状（AS IS）”提供，不附带任何明示或默示担保；本协议不构成对 AGPL-3.0 所赋予源代码权利的额外限制。在法律允许的最大范围内，因使用或无法使用本软件引发的任何数据丢失、账号异常、设备故障或其他直接/间接损失，项目作者、全体社区贡献者及随迹（杭州）信息技术有限公司均不承担赔偿责任。")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "官网查看：https://minedeck.cn")
}
