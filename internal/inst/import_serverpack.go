package inst

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/tasks"
)

// 只带启动脚本、没装加载器的服务端包（ServerPackCreator 打的最常见）：核心不在包里，原本要用户自己跑一遍包里的
// start 脚本，等它把加载器下载装好。包里写明了要哪个加载器、哪个版本（modpack.DeclaredCore，Pack.InstallCore），
// MineDeck 就照着装：先走新建服务器那条流水线（准备 Java、下载核心、跑安装器、写配置），登记之前再把包里的文件解上去。
//
// 先装核心、后解文件，和交接包的瘦身模式一个顺序。和核心重名的文件以刚装的那份为准（包里夹带的 ServerStarterJar、
// 半份 libraries 盖上去的话，装好的核心就坏了）；server.properties 反过来以包里的为准、只改端口，和现成服务端一样。
// 包里的启动脚本、variables.txt 照样解出来留着，MineDeck 不用它们（启动脚本按装好的核心重新写）。

func (m *Manager) importServerPackAsync(pack *modpack.Pack, req CreateReq) (string, error) {
	if !mcsrc.ValidCore(pack.Core) || pack.Core == mcsrc.CoreOther || pack.MC == "" {
		return "", modpack.ServerUnknownError()
	}
	req.Core, req.MC, req.Build = pack.Core, pack.MC, pack.Loader
	dir, err := m.validateCreate(&req)
	if err != nil {
		return "", err
	}
	t, ctx := m.newServerPackTask(req, pack)
	unpackStep := len(createSteps)
	t.EnableCancel()
	go func() {
		defer m.releaseCreating(req.Name)
		defer m.releaseCreating(dirKey(dir))
		defer os.Remove(pack.ZipPath)
		err := m.runCreateWith(ctx, t, req, dir, func(i *Instance) error {
			return applyServerPack(ctx, t, unpackStep, pack, req, i)
		})
		if err != nil {
			// 失败了就没有这台服务器，关于它的文件、参数的结果不留（同导入现成服务端）
			removeWarnings(t, serverImportWarnings...)
			failCreate(t, err, m.discardFailed(err, req.Name, dir))
			return
		}
		t.Finish(req.Name)
	}()
	return t.ID(), nil
}

// applyServerPack 核心已经装好、实例还没登记时，把包里的文件解进实例目录（runCreateWith 的 beforePublish）。
// step 是任务里「解压服务端文件」那一步的序号。导入页上给的图标、初始白名单玩家不在这里写：
// runCreateWith 在这之后照新建的规矩写（withCreateWhitelistCtx），用户给的图标盖掉包里的，玩家合进包里的 whitelist.json。
func applyServerPack(ctx context.Context, t *tasks.Task, step int, pack *modpack.Pack, req CreateReq, i *Instance) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Minute)
	defer cancel()

	t.StartStep(step)
	dir := i.Dir
	where := "压缩包最外层"
	if pack.Root != "" {
		where = "「" + pack.Root + "」这一层"
	}
	t.Logf("%s %s 已经装好，接着解压压缩包里的世界、模组和配置（文件在%s）", coreNameOf(i.Core), i.MC, where)
	hadProps := false
	res, err := extractServerFilesOnto(ctx, t, pack, dir, func(rel string) ontoAction {
		switch strings.ToLower(rel) {
		case "server.properties":
			// 包里的说了算（正版验证、世界名这些改了，带来的存档就对不上），下面只按导入页改端口和白名单
			hadProps = true
			return ontoWrite
		case "eula.txt":
			return ontoQuiet // 已经按导入页上的同意写好了，包里写的是 false 也不让它盖回去
		}
		// 每个名字只在头一次出现时问到这里（本次解下的文件再出现由 extractServerFilesOnto 自己管），
		// 所以文件夹里已有的只会是刚装好的核心和 MineDeck 自己写的配置：和它们重名的不采用。
		// 导入页上给的图标、白名单玩家这时还没写（见 applyServerPack 的说明），包里的 server-icon.png、whitelist.json 照常解
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil {
			return ontoTaken
		}
		return ontoWrite
	})
	if err != nil {
		return fmt.Errorf("解压服务端失败: %w", err)
	}
	res.report(t)
	if name, ok := CheckLevelName(dir); !ok {
		return fmt.Errorf("服务端的 server.properties 把世界文件夹（level-name）指到了服务器文件夹外面：%s", name)
	}
	if hadProps && mcsrc.KindOf(i.Core) != mcsrc.KindProxy {
		applyServerProps(ctx, t, dir, req, i.MC)
	}
	applyVariablesJVM(t, i, pack)
	// 新建那几步下载的官方日志配置是控制文件，包里的同名文件没有解出来；这里和整合包导入一样再核对一遍
	restoreLog4jXML(ctx, t, i)
	how := fmt.Sprintf("是按包里写明的版本（%s）下载安装的", coreVersionText(i.MC, i.Build))
	if pack.Loader == "" { // 只有 Fabric 可以不写加载器版本（modpack.DeclaredCore），新建那几步选的是推荐版本
		how = fmt.Sprintf("是按包里写明的 Minecraft %s 下载安装的，包里没写加载器版本，用的是推荐版本 %s", i.MC, i.Build)
	}
	t.Logf("服务端文件解压完成 ✔ 世界、模组和配置用的是压缩包里的那份，%s %s", coreNameOf(i.Core), how)
	return nil
}

// coreVersionText 说一台服务器装的是哪个版本：Minecraft 版本，有加载器版本的带上（1.20.1-47.4.29）。
func coreVersionText(mc, build string) string {
	if build == "" {
		return mc
	}
	return mc + "-" + build
}

// coreNameOf 核心给人看的名字（Forge、NeoForge……），不认识的用它的 id。
func coreNameOf(c mcsrc.Core) string {
	for _, ci := range mcsrc.Cores() {
		if ci.ID == c {
			return ci.Name
		}
	}
	return string(c)
}

func (m *Manager) newServerPackTask(req CreateReq, pack *modpack.Pack) (*tasks.Task, context.Context) {
	title := pack.Name
	if title == "" {
		title = req.Name
	}
	// 「解压服务端文件」这一步排在新建的那几步后面
	steps := append(slices.Clone(createSteps), serverImportSteps[0])

	if req.Tunnel != nil {
		steps = append(steps, createTunnelStepName)
	}
	return m.Tasks.NewWithInfo(fmt.Sprintf("导入服务端 %s（%s %s）", title, req.Core, req.MC), steps, tasks.Info{
		StepMessages: createStepMessages,
		Kind:         "server-in", Inst: req.Name, Core: string(req.Core), MC: req.MC, SourceName: title,
		StepIDs: createStepIDs("unpackServer", "setupTunnel"),
	})
}
