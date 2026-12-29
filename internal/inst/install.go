package inst

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"minedeck/internal/app"
	"minedeck/internal/diskguard"
	"minedeck/internal/dl"
	"minedeck/internal/forgeinstaller"
	"minedeck/internal/java"
	"minedeck/internal/mcsrc"
	"minedeck/internal/msg"
	"minedeck/internal/serverprops"
	"minedeck/internal/tasks"
)

// InstallerStartLog 跑官方安装器前任务日志里的那句。依赖库已由 MineDeck 先下好（见 internal/forgeinstaller/installer_libs.go），不再说从网络下载。
const InstallerStartLog = "运行官方安装器..."

// resolveJava 准备 Java 那一步用的（本机已装的能用就用，不能用就下载）。是变量：测试里直接给测试用的 Java，不跑它的 java -version
// （机器忙时那一下可能超过 java 包的 5 秒期限，就会当它坏了、改去联网下载）。
var resolveJava = java.Resolve

// installCoreSteps 新建流水线的前五步（解析版本信息、准备 Java、下载核心、跑安装器、写 eula.txt 和 server.properties），
// 返回装好的实例设置（还没登记）。prepareDir 在 Java 准备好、开始往 dir 里写之前调：新建服务器建文件夹并写创建记号，
// 工具箱的开服验证只建文件夹（见 InstallCoreInto）。从 runCreateWith 原样搬出来，两边共用这一份。
func installCoreSteps(ctx context.Context, t *tasks.Task, req CreateReq, dir string, prepareDir func() error) (*Instance, error) {
	// ---- 步骤 0：解析版本信息 ----
	t.StartStep(0)
	kind := mcsrc.KindOf(req.Core)
	var meta *mcsrc.VersionMeta
	var javaMajor int
	var javaPath string // 不为空 = 接着用服务器现有的（只有重新安装核心），第 1 步不另外准备
	var err error
	switch {
	case kind == mcsrc.KindProxy && req.CoreOnly:
		if javaMajor, javaPath, err = reinstallProxyJava(ctx, t, req); err != nil {
			return nil, err
		}
	case kind == mcsrc.KindProxy:
		if javaMajor, err = mcsrc.ProxyJava(ctx, req.Core, req.MC, t.Logf); err != nil {
			return nil, err
		}
	default:
		meta, err = mcsrc.GetVersionMeta(ctx, req.MC)
		if err != nil {
			return nil, err
		}
		javaMajor = meta.JavaMajor
		t.LogMessage(msg.Sprintf("install.javaRequired", msg.Args{"version": msg.ID(req.MC), "major": msg.ID(javaMajor)}, "MC %s 需要 Java %d（来自官方元数据）", req.MC, javaMajor))
	}

	// ---- 步骤 1：准备 Java（本机已装 > 便携 > 下载） ----
	t.StartStep(1)
	if javaPath == "" {
		javaPath, err = resolveJava(ctx, javaMajor, t.Logf, t.JavaDownloadProgress(javaMajor), t.NetSwitch)
		if err != nil {
			return nil, err
		}
		t.LogMessage(msg.Sprintf("install.javaReady", msg.Args{"javaPath": msg.ID(javaPath)}, "Java 就绪: %s", javaPath))
	} else if err := refillPortableJava(ctx, t, javaPath); err != nil {
		return nil, err
	}

	if err := prepareDir(); err != nil {
		return nil, err
	}

	// ---- 步骤 2：下载核心（Forge / NeoForge 先放好安装器） ----
	if req.Core == mcsrc.CoreForge || req.Core == mcsrc.CoreNeoForge {
		// 前后的空白去掉，记进 instance.json、找启动方式、下载安装器用的是同一个值
		req.Build = strings.TrimSpace(req.Build)
		if req.Build == "" || strings.EqualFold(req.Build, "latest") {
			// 没指定构建（AI 助手、MCP、直接调接口时常见）：照界面的选法取推荐的，没有推荐就取最新的；不然安装器的文件名拼不出来。
			// 查构建列表算「下载核心」这一步：查不到时报在这一步上，不把已经做完的「准备 Java」标成失败。
			t.StartStep(2)
			b, rec, neoPaths, err := mcsrc.DefaultLoaderBuild(ctx, req.Core, req.MC)
			if err != nil {
				return nil, err
			}
			if rec {
				t.Logf("没有指定构建，用推荐的 %s", b)
			} else {
				t.Logf("没有指定构建，这个版本也没有推荐的，用最新的 %s", b)
			}
			req.Build, req.neoPaths = b, neoPaths
		} else if req.Core == mcsrc.CoreForge && !req.CoreOnly {
			// 整合包清单里的 Forge 版本通常不带分支后缀（1.7.10 的 10.13.4.1614）：记进 instance.json 的用官方的完整写法，
			// 和构建列表里的一致。重新安装核心（CoreOnly）不改记录，照原来记的装；下载地址那边两种写法都认
			t.StartStep(2) // 要查构建列表，同上算「下载核心」这一步
			if full := mcsrc.ForgeFullBuild(ctx, req.MC, req.Build); full != req.Build {
				t.Logf("Forge %s 的完整构建号是 %s", req.Build, full)
				req.Build = full
			}
		}
	}
	installer, err := startCoreDownload(ctx, t, req, dir)
	if err != nil {
		return nil, err
	}
	inst := &Instance{
		Settings: Settings{
			Name: req.Name, Core: req.Core, MC: req.MC, Build: req.Build,
			JavaMajor: javaMajor, JavaPath: javaPath,
			XmxMB: req.XmxMB, XmsMB: min(1024, req.XmxMB),
			CreatedAt:    time.Now(),
			LanBroadcast: cloneBoolPtr(req.LanBroadcast),
		},
		Dir: dir, Console: newConsole(),
	}
	needInstaller := false
	switch req.Core {
	case mcsrc.CoreVanilla:
		if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+req.MC, dir, "server.jar"); err != nil {
			return nil, err
		}
		inst.LaunchTarget = "jar:server.jar"

	case mcsrc.CoreFabric:
		installerV, err := mcsrc.FabricInstallerVersion(ctx)
		if err != nil {
			return nil, err
		}
		loader := req.Build
		if loader == "" || loader == "latest" {
			loaders, err := mcsrc.FabricLoaders(ctx, req.MC)
			if err != nil {
				return nil, err
			}
			loader = loaders[0].ID
			for _, l := range loaders {
				if l.Recommended {
					loader = l.ID
					break
				}
			}
			inst.Build = loader
		}
		art := mcsrc.FabricServerArtifact(req.MC, loader, installerV)
		if err := fetchToInstance(ctx, t, art, "fabric", dir, art.FileName); err != nil {
			return nil, err
		}
		// 预下载原版 server.jar 并指向之，避免 Fabric 首启时从境外源慢速下载
		t.Logf("预下载原版服务端供 Fabric 使用")
		if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+req.MC, dir, "server.jar"); err != nil {
			return nil, err
		}
		if err := writeFileNoHardlink(filepath.Join(dir, "fabric-server-launcher.properties"),
			[]byte("serverJar=server.jar\n"), 0o644); err != nil {
			return nil, err
		}
		inst.LaunchTarget = "jar:" + art.FileName

	case mcsrc.CoreForge:
		// 传统 Forge（<=1.16.5）和现代 Forge（>=1.17）安装器都会直连 Mojang 下载原版服务端，
		// 预放置到其检查路径可让安装器校验哈希后跳过下载。
		if newer117, err := mcsrc.NewerOrEqual(ctx, req.MC, "1.17"); err == nil && !newer117 {
			t.Logf("预放置原版服务端（加速安装器）")
			if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+req.MC,
				dir, "minecraft_server."+req.MC+".jar"); err != nil {
				return nil, err
			}
		} else {
			t.Logf("预放置原版服务端（加速安装器）")
			preDest := forgeinstaller.VanillaRelPath(filepath.Join(dir, installer), req.MC)
			if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+req.MC,
				dir, preDest); err != nil {
				return nil, err
			}
		}
		needInstaller = true

	case mcsrc.CoreNeoForge:
		// 预放置原版服务端到安装器的校验路径，跳过其直连 Mojang 的大文件下载
		t.Logf("预放置原版服务端（加速安装器）")
		preDest := filepath.Join("libraries", "net", "minecraft", "server", req.MC, "server-"+req.MC+".jar")
		if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+req.MC, dir, preDest); err != nil {
			return nil, err
		}
		needInstaller = true

	default:
		// 通用 jar 型核心（Paper/Purpur/Leaves/Folia/Mohist/Banner/Velocity/Waterfall）
		var art mcsrc.Artifact
		if req.proxyArtifact != nil {
			art = *req.proxyArtifact
		} else {
			art, err = mcsrc.GenericArtifact(ctx, req.Core, req.MC, req.Build)
			if err != nil {
				return nil, err
			}
		}
		if art.Build != req.Build {
			// 没指定构建时下的是当时最新的：记下实际是哪个，不记的话以后没法按原样重新安装（见 ReinstallBlock）
			t.Logf("没有指定构建，用最新的 %s", art.Build)
			inst.Build = art.Build
		}
		if err := fetchToInstance(ctx, t, art, string(req.Core), dir, "server.jar"); err != nil {
			return nil, err
		}
		inst.LaunchTarget = "jar:server.jar"
	}

	// ---- 步骤 3：运行安装器（仅 Forge/NeoForge） ----
	t.StartStep(3)
	if needInstaller {
		t.Logf(InstallerStartLog)
		if err := RunInstaller(ctx, t, javaPath, dir, installer); err != nil {
			return nil, err
		}
		target, err := finishInstaller(ctx, t, req, dir, installer)
		if err != nil {
			return nil, err
		}
		inst.LaunchTarget = target
	} else {
		t.LogMessage(msg.New("install.skip", nil, "该核心无需安装步骤，跳过"))
	}
	if req.CoreOnly { // 重新安装核心：服务器原有的配置和 log4j 防护都不动，最后一步由调用方自己标
		return inst, nil
	}

	// ---- 步骤 4：写入配置 ----
	t.StartStep(4)
	if kind == mcsrc.KindProxy {
		t.Logf("代理端无需 EULA 与 server.properties，首次启动后在服务器文件夹里编辑它自带的配置文件")
	} else {
		if err := writeFileNoHardlink(filepath.Join(dir, "eula.txt"),
			[]byte("# 用户已在 MineDeck 中确认同意 Minecraft EULA (https://aka.ms/MinecraftEULA)\neula=true\n"), 0o644); err != nil {
			return nil, err
		}
		props, err := serverprops.LoadProps(filepath.Join(dir, "server.properties"))
		if err != nil {
			return nil, err
		}
		props.Set("server-port", fmt.Sprintf("%d", req.Port))
		props.Set("online-mode", strconv.FormatBool(req.OnlineMode))
		props.Set("allow-flight", strconv.FormatBool(req.AllowFlight))
		// 离线模式下 1.19+ 显式关闭聊天签名校验，规避代理/插件环境「无法验证安全档案」踢人
		if !req.OnlineMode {
			if ge, err := mcsrc.NewerOrEqual(ctx, req.MC, "1.19"); err == nil && ge {
				props.Set("enforce-secure-profile", "false")
			}
		}
		motd := req.MOTD
		if motd == "" {
			motd = "MineDeck 服务器"
		}
		props.Set("motd", motd)
		if req.Difficulty != "" {
			props.Set("difficulty", req.Difficulty)
		}
		if req.Gamemode != "" {
			props.Set("gamemode", req.Gamemode)
		}
		if err := props.Save(filepath.Join(dir, "server.properties")); err != nil {
			return nil, err
		}
		// log4shell 防护（老版本）
		if err := applyLog4jMitigation(ctx, t, inst); err != nil {
			return nil, err
		}
	}

	return inst, nil
}

// startCoreDownload 第 2 步「下载服务端核心」的开头：标这一步；Forge / NeoForge 先把官方安装器放进 dir，返回它的文件名（别的核心返回空串）。
// 重新安装核心（req.CoreOnly）时 prepareDir 已经标了这一步、把校验过的安装器放进 dir 了（见 reinstall.go 的 seedInstallerLibraries）：
// 直接用，不再解析下载信息（NeoForge 要再取一次构建列表和官方 .sha1，那句校验说明会再打一遍）、不再下一遍，
// 也不再标这一步（会清掉刚才下载安装器时换线路的提示）。新建服务器、工具箱开服验证的 dir 是新建的，没有这个文件，照常标、照常下。
func startCoreDownload(ctx context.Context, t *tasks.Task, req CreateReq, dir string) (string, error) {
	if req.Core != mcsrc.CoreForge && req.Core != mcsrc.CoreNeoForge {
		t.StartStep(2)
		return "", nil
	}
	if name := installerFile(req); req.CoreOnly && regularFile(filepath.Join(dir, name)) {
		return name, nil
	}
	t.StartStep(2)
	return fetchInstaller(ctx, t, req, dir)
}

// installerFile Forge / NeoForge 安装器的文件名（版本号写法正常时同 mcsrc.ForgeInstallerArtifact、NeoInstallerArtifact 的 FileName）。
func installerFile(req CreateReq) string {
	if req.Core == mcsrc.CoreForge {
		return fmt.Sprintf("forge-%s-%s-installer.jar", req.MC, req.Build)
	}
	return fmt.Sprintf("neoforge-%s-installer.jar", req.Build)
}

// fetchInstaller 解析 Forge / NeoForge 官方安装器的下载信息（NeoForge 先取构建列表，再向官方要 .sha1），经下载缓存放进 dir，返回文件名。
// 新建服务器的第 2 步和重新安装时先下安装器（fetchSeedInstaller）共用这一份。
func fetchInstaller(ctx context.Context, t *tasks.Task, req CreateReq, dir string) (string, error) {
	var art mcsrc.Artifact
	cacheKey := ""
	switch req.Core {
	case mcsrc.CoreForge:
		art, cacheKey = mcsrc.ForgeInstallerArtifact(ctx, req.MC, req.Build), "forge"
	case mcsrc.CoreNeoForge:
		paths := req.neoPaths
		if paths == nil {
			var err error
			if _, paths, err = mcsrc.NeoBuilds(ctx, req.MC); err != nil {
				return "", err
			}
		}
		art, cacheKey = mcsrc.NeoInstallerArtifact(ctx, req.Build, paths[req.Build]), "neoforge"
	default:
		return "", errors.New("这个核心没有安装器")
	}
	if err := fetchToInstance(ctx, t, art, cacheKey, dir, art.FileName); err != nil {
		return "", err
	}
	return art.FileName, nil
}

// fetchToInstance 下载工件到共享缓存，再复制进实例目录。
func fetchToInstance(ctx context.Context, t *tasks.Task, art mcsrc.Artifact, cacheKey, dir, destName string) error {
	cachePath := filepath.Join(app.CacheDir, filepath.FromSlash(cacheKey), art.FileName)
	if art.Note != "" { // 比如 NeoForge 安装器的校验值是从哪来的
		t.Logf("%s", art.Note)
	}
	if err := dl.Fetch(ctx, dl.Request{
		URLs: art.URLs, Dest: cachePath,
		SHA1: art.SHA1, SHA256: art.SHA256, MD5: art.MD5, MinSize: art.MinSize,
		OnRetry: func(host string, err error) {
			t.LogMessage(msg.Sprintf("install.retry", msg.Args{"host": host, "file": art.FileName, "detail": msg.Cause(err)}, "从 %s 下载 %s 没成功（%v），换下一个下载源或稍后重试", host, art.FileName, err))
			t.NetRetryMessage(host, msg.New("install.failed", nil, "下载失败"))
		},
		Probe: app.ProbeCore(), OnSwitch: dl.SwitchLogger(t, art.FileName), // B5-39、B5-40，见 internal/dl
	}, t.FileDownloadProgress(art.FileName)); err != nil {
		return err
	}
	return copyFileContext(ctx, cachePath, filepath.Join(dir, destName))
}

func copyFile(src, dst string) error {
	return copyFileContext(context.Background(), src, dst)
}

func copyFileContext(ctx context.Context, src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	stopClose := context.AfterFunc(ctx, func() { _ = in.Close() })
	defer stopClose()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	st, err := in.Stat()
	if err != nil {
		return err
	}
	lease, err := diskguard.Acquire(ctx, dst, diskguard.Options{Need: st.Size(), AllowUnknown: true})
	if err != nil {
		return err
	}
	defer lease.Close()
	out, err := openInPlaceNoHardlink(dst, 0o644)
	if err != nil {
		return err
	}
	_, cerr := io.Copy(lease.Writer(out), in)
	if werr := out.Close(); cerr == nil {
		cerr = werr
	}
	return cerr
}

// finishInstaller 安装器跑完以后：找到启动方式，核对启动要用的文件都在（缺了就让任务失败，说清缺什么），再删掉安装器。
// 重新安装核心（req.CoreOnly）这里不核对：runReinstall 换进去以前用同一个 verifyStagedLaunch 核对，不核对两遍。
func finishInstaller(ctx context.Context, t *tasks.Task, req CreateReq, dir, installer string) (string, error) {
	target, err := locateLaunchTarget(dir, req.Core, ctx, req.MC, req.Build)
	if err != nil {
		return "", err
	}
	t.Logf("启动目标: %s", target)
	if !req.CoreOnly {
		n, err := VerifyInstalledLaunch(dir, target)
		if err != nil {
			return "", err
		}
		t.Logf("已核对启动要用的 %d 个文件，都在", n)
	}
	os.Remove(filepath.Join(dir, installer))
	return target, nil
}
