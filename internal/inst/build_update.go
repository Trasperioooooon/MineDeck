package inst

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"minedeck/internal/mcsrc"
	"minedeck/internal/tasks"
)

// switchBuildHold 占位的原因：别的操作被拦时说「这台服务器正在更换服务端构建，请等它完成」。
const switchBuildHold = "更换服务端构建"

// CanSwitchBuild 判断某核心是否支持在「设置 → 启动与内存」指定构建（B4-20 + 决策 A6：不含原版、other 和代理端）。
func CanSwitchBuild(core mcsrc.Core) bool {
	if core == mcsrc.CoreVanilla || core == mcsrc.CoreOther || mcsrc.KindOf(core) == mcsrc.KindProxy {
		return false
	}
	return mcsrc.ValidCore(core)
}

// SwitchBuildAsync 切换同一 Minecraft 版本下的服务端构建（B4-20）。
// 仅支持已停止的非原版/非 other/非代理端服务器；启动前立即持有 BeginWorldChangeInstance 防止并发开服或换地图。
func (m *Manager) SwitchBuildAsync(name, build string) (string, error) {
	i, err := m.Get(name)
	if err != nil {
		return "", err
	}
	build = strings.TrimSpace(build)
	if build == "" || strings.ContainsAny(build, `/\:`) || strings.Contains(build, "..") {
		return "", fmt.Errorf("构建号格式不正确")
	}
	if !CanSwitchBuild(i.Core) {
		return "", fmt.Errorf("当前核心不支持指定构建")
	}
	if i.Status() != "stopped" {
		return "", fmt.Errorf("请先停止服务器再更换构建")
	}
	release, err := m.BeginWorldChangeInstance(i, switchBuildHold)
	if err != nil {
		return "", err
	}

	needInstaller := i.Core == mcsrc.CoreForge || i.Core == mcsrc.CoreNeoForge
	steps := []string{"校验构建信息", "下载服务端构建", "更新启动配置"}
	if needInstaller {
		steps = []string{"校验构建信息", "下载服务端构建", "运行安装器", "更新启动配置"}
	}
	t, ctx := m.Tasks.New(fmt.Sprintf("为「%s」切换构建 %s", i.Name, build), steps)
	t.SetKind("build")
	t.SetInst(i.Name)

	go func() {
		defer release()
		if err := m.runSwitchBuild(ctx, t, i, build, needInstaller); err != nil {
			t.Fail(err)
			return
		}
		t.Finish(build)
	}()
	return t.ID(), nil
}

// switchBuildInstall 换构建里要联网、要跑安装器的几步：核对目标构建、下载，Forge / NeoForge 再在服务器文件夹里原地跑官方安装器
// （needInstaller）。返回新的启动方式；Forge / NeoForge 返回空串，装出来的启动文件由 runSwitchBuild 按构建号去找。
// 是变量：测试里换成不联网的假安装器（同 reinstallInstall）。
var switchBuildInstall = func(ctx context.Context, t *tasks.Task, i *Instance, build string, needInstaller bool, beforeInstaller func() error) (string, error) {
	// 步骤 0：核对目标构建确属当前核心和 MC 版本
	t.StartStep(0)
	builds, err := mcsrc.ListBuilds(ctx, i.Core, i.MC)
	if err != nil {
		return "", fmt.Errorf("获取 %s %s 构建列表失败：%w", i.Core, i.MC, err)
	}
	found := false
	for _, b := range builds {
		if b.ID == build {
			found = true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("%s %s 下没有构建 %s，请刷新构建列表后重试", i.Core, i.MC, build)
	}

	var meta *mcsrc.VersionMeta
	if i.Core == mcsrc.CoreFabric || i.Core == mcsrc.CoreForge || i.Core == mcsrc.CoreNeoForge {
		meta, err = mcsrc.GetVersionMeta(ctx, i.MC)
		if err != nil {
			return "", err
		}
	}
	t.Logf("目标构建已核对：%s %s（构建 %s）", i.Core, i.MC, build)

	// 步骤 1：下载目标构建（及必要的原版基础 jar）
	t.StartStep(1)
	dir := i.Dir
	var newTarget string
	var installerName string

	switch i.Core {
	case mcsrc.CoreFabric:
		installerV, err := mcsrc.FabricInstallerVersion(ctx)
		if err != nil {
			return "", err
		}
		art := mcsrc.FabricServerArtifact(i.MC, build, installerV)
		if err := fetchToInstance(ctx, t, art, "fabric", dir, art.FileName); err != nil {
			return "", err
		}
		if _, err := os.Stat(filepath.Join(dir, "server.jar")); os.IsNotExist(err) {
			t.Logf("补下载原版服务端供 Fabric 使用")
			if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+i.MC, dir, "server.jar"); err != nil {
				return "", err
			}
		}
		if err := writeFileNoHardlink(filepath.Join(dir, "fabric-server-launcher.properties"), []byte("serverJar=server.jar\n"), 0o644); err != nil {
			return "", err
		}
		newTarget = "jar:" + art.FileName

	case mcsrc.CoreForge:
		art := mcsrc.ForgeInstallerArtifact(ctx, i.MC, build)
		if err := fetchToInstance(ctx, t, art, "forge", dir, art.FileName); err != nil {
			return "", err
		}
		installerName = art.FileName
		if newer117, err := mcsrc.NewerOrEqual(ctx, i.MC, "1.17"); err == nil && !newer117 {
			preName := "minecraft_server." + i.MC + ".jar"
			if _, err := os.Stat(filepath.Join(dir, preName)); os.IsNotExist(err) {
				t.Logf("预放置原版服务端（加速安装器）")
				if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+i.MC, dir, preName); err != nil {
					return "", err
				}
			}
		}

	case mcsrc.CoreNeoForge:
		_, paths, err := mcsrc.NeoBuilds(ctx, i.MC)
		if err != nil {
			return "", err
		}
		art := mcsrc.NeoInstallerArtifact(ctx, build, paths[build])
		if err := fetchToInstance(ctx, t, art, "neoforge", dir, art.FileName); err != nil {
			return "", err
		}
		installerName = art.FileName
		preDest := filepath.Join("libraries", "net", "minecraft", "server", i.MC, "server-"+i.MC+".jar")
		if _, err := os.Stat(filepath.Join(dir, preDest)); os.IsNotExist(err) {
			t.Logf("预放置原版服务端（加速安装器）")
			if err := fetchToInstance(ctx, t, mcsrc.VanillaServerArtifact(meta), "vanilla/"+i.MC, dir, preDest); err != nil {
				return "", err
			}
		}

	default:
		art, err := mcsrc.GenericArtifact(ctx, i.Core, i.MC, build)
		if err != nil {
			return "", err
		}
		if err := fetchToInstance(ctx, t, art, string(i.Core), dir, "server.jar"); err != nil {
			return "", err
		}
		newTarget = "jar:server.jar"
	}

	// 可选步骤 2：Forge / NeoForge 运行安装器
	if needInstaller {
		t.StartStep(2)
		javaMajor, javaPath := i.JavaSnapshot()
		progress := t.ProgressWith(fmt.Sprintf("准备 Java %d", javaMajor), tasks.Progress{Kind: "other", ItemID: "prepareJava"})
		if javaPath == "" {
			javaPath, err = resolveJava(ctx, javaMajor, t.Logf, progress, t.NetSwitch)
			if err != nil {
				return "", err
			}
		} else if _, serr := os.Stat(javaPath); serr != nil {
			javaPath, err = resolveJava(ctx, javaMajor, t.Logf, progress, t.NetSwitch)
			if err != nil {
				return "", err
			}
		}
		if err := beforeInstaller(); err != nil {
			return "", err
		}
		t.Logf("运行官方安装器（%s）...", installerName)
		if err := RunInstaller(ctx, t, javaPath, dir, installerName); err != nil {
			return "", err
		}
		_ = os.Remove(filepath.Join(dir, installerName))
	}
	return newTarget, nil
}

func (m *Manager) runSwitchBuild(parent context.Context, t *tasks.Task, i *Instance, build string, needInstaller bool) (err error) {
	ctx, cancel := context.WithTimeout(parent, 60*time.Minute)
	defer cancel()

	dir := i.Dir
	oldTarget := i.LaunchTarget
	if i.Core == mcsrc.CoreForge { // 老版本 Forge 的构建号可能带分支后缀，AI 助手、直接调接口的不一定写全；界面传来的本来就是全的
		build = mcsrc.ForgeFullBuild(ctx, i.MC, build)
	}
	// 构建列表和安装器下载可能耗时很长，等确实要运行安装器时再保存原脚本。
	var scripts []smallFile
	beforeInstaller := func() error {
		var e error
		scripts, e = readSmallFiles(dir, []string{"run.sh", "run.bat", "user_jvm_args.txt"}, statBuildScript)
		return e
	}
	defer func() {
		if err != nil && scripts != nil {
			if restoreErr := restoreBuildScripts(scripts); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("安装器生成的启动脚本可能不适用，请通过 MineDeck 启动服务器：%w", restoreErr))
			}
		}
	}()
	newTarget, err := switchBuildInstall(ctx, t, i, build, needInstaller, beforeInstaller)
	if err != nil {
		return err
	}
	finalStep := 2
	if needInstaller {
		finalStep = 3
		// 安装器是在服务器文件夹里原地跑的，旧构建的启动文件还在旁边：只认这一次装的那个构建。
		// 对不上就算失败，记下的构建、启动方式都不动（安装器正常退出却什么都没装时，文件夹里只剩旧的那一个，不能拿它充数）
		target, err := locateLaunchTarget(dir, i.Core, ctx, i.MC, build)
		if err != nil {
			return fmt.Errorf("%w。构建没有更换，服务器仍按原来的构建启动", err)
		}
		if !launchTargetIsBuild(target, i.MC, build) {
			_, file, _ := strings.Cut(target, ":")
			return fmt.Errorf("安装器运行结束了，却没有装出构建 %s 的启动文件（服务器文件夹里找到的是 %s）。构建没有更换，服务器仍按原来的构建启动", build, file)
		}
		newTarget = target
		t.Logf("启动目标: %s", target)
	}

	// 末尾步骤：更新 instance.json 与 run.bat
	t.StartStep(finalStep)
	i.procMu.Lock()
	oldBuild := i.Build
	i.Build = build
	if newTarget != "" {
		i.LaunchTarget = newTarget
	}
	saveErr := m.saveInstance(i)
	if saveErr != nil {
		i.Build, i.LaunchTarget = oldBuild, oldTarget
	} else {
		saveErr = writeBuildScripts(i, scripts)
	}
	i.procMu.Unlock()
	if saveErr != nil {
		warning := ScriptWarning(saveErr)
		if warning == "" {
			return saveErr
		}
		// instance.json 已生效。旧脚本仍可能指向旧构建，先恢复原文件再提示通过程序启动。
		if e := restoreBuildScripts(scripts); e != nil {
			saveErr = errors.Join(saveErr, e)
		}
		t.AddWarning(tasks.Warning{Kind: "launch-script", Title: warning, Note: saveErr.Error()})
		t.Logf("%s", warning)
	}
	// Fabric 更换了新的 launcher jar 时顺手清理旧的 launcher jar
	if i.Core == mcsrc.CoreFabric && oldTarget != newTarget {
		if oldJar, ok := strings.CutPrefix(oldTarget, "jar:"); ok && strings.HasPrefix(oldJar, "fabric-server-") {
			_ = os.Remove(filepath.Join(dir, oldJar))
		}
	}
	t.Logf("已切换至构建 %s，下次启动生效", build)
	return nil
}
