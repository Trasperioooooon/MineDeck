package inst

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"minedeck/internal/dl"
	"minedeck/internal/mcsrc"
	"minedeck/internal/modpack"
	"minedeck/internal/tasks"
)

// 给工具箱「整合包转服务端包」用的几样：开服验证要在缓存里装一份临时的核心、照控制台的判断认「启动完成」，
// 转换前要像导入整合包那样下载清单里的文件。都是现成流水线的一段，不另写一套。

// CoreSpec 要装的核心。
type CoreSpec struct {
	Core  mcsrc.Core
	MC    string
	Build string // 加载器版本；Fabric 可以空着（用推荐版本）
	Port  int    // 写进 server.properties 的端口
	XmxMB int    // 最大内存（MB），启动参数用
}

// CoreInstall 装好的结果：用哪个 Java、按 MineDeck 开服的写法要传哪些参数（含 -Xmx、编码、nogui）。
type CoreInstall struct {
	JavaPath   string
	JavaMajor  int
	Build      string // 实际装的加载器版本（Fabric 没写版本时是推荐版本）
	LaunchArgs []string
}

// CoreStepNames InstallCoreInto 会依次标记的前几步（任务的步骤表里这几步要排在最前面，下标从 0 起）。
func CoreStepNames() []string { return append([]string(nil), createSteps[:5]...) }

// InstallCoreInto 按新建服务器那条流水线（官方元数据、镜像、哈希校验、Forge / NeoForge 跑官方安装器、Java 由 MineDeck 挑）
// 把核心装进 dir：不登记实例、不写创建记号、不发布；dir 已经存在时报错。eula.txt 照新建那样写成同意，
// 所以调用方必须先拿到用户明确的同意，而且 dir 只能是临时文件夹（工具箱开服验证在缓存里用完就删）。
// 任务 t 的前五步要是 CoreStepNames()。
func (m *Manager) InstallCoreInto(ctx context.Context, t *tasks.Task, spec CoreSpec, dir string) (CoreInstall, error) {
	if !mcsrc.ValidCore(spec.Core) || mcsrc.KindOf(spec.Core) == mcsrc.KindProxy || spec.Core == mcsrc.CoreOther {
		return CoreInstall{}, fmt.Errorf("这个核心不能用来开服验证：%s", spec.Core)
	}
	if spec.MC == "" {
		return CoreInstall{}, fmt.Errorf("没有 Minecraft 版本")
	}
	if spec.XmxMB < 512 {
		spec.XmxMB = 2048
	}
	if spec.Port <= 0 || spec.Port > 65535 {
		spec.Port = 25565
	}
	req := CreateReq{Name: filepath.Base(dir), Core: spec.Core, MC: spec.MC, Build: spec.Build, XmxMB: spec.XmxMB, Port: spec.Port, EULA: true}
	i, err := installCoreSteps(ctx, t, req, dir, func() error {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return err
		}
		return os.Mkdir(dir, 0o755)
	})
	if err != nil {
		return CoreInstall{}, err
	}
	return CoreInstall{JavaPath: i.JavaPath, JavaMajor: i.JavaMajor, Build: i.Build, LaunchArgs: launchArgs(i)}, nil
}

// ServerReady 这一行是不是服务端「启动完成」的那一行（控制台认开服用的同一个判断）。
func ServerReady(line string) bool { return serverReady(line) }

// FetchModpackFile 照导入整合包的做法下载清单里的一个文件到 dest：受控客户端（只连公网、跳转只跟 https）、Modrinth CDN 的镜像、
// 有 SHA-1 就校验（对不上是 dl.ErrVerify）。dest 已经是对的文件时直接用。
func FetchModpackFile(ctx context.Context, f modpack.File, dest string) error {
	return dl.Fetch(ctx, dl.Request{URLs: expandModpackURLs(f.URLs), Dest: dest, SHA1: f.SHA1, Client: modpackHTTP()}, nil)
}
