package catalog

import (
	"context"
	"path/filepath"
	"strings"

	"minedeck/internal/app"
	"minedeck/internal/ops"
	"minedeck/internal/serverpack"
	"minedeck/internal/toolbox"
)

// 工具箱「整合包转服务端包」的操作，全部仅人工（AI 助手和 MCP 调不到）。
// 读本机任意路径（选本机的整合包文件、游戏文件夹）、写本机文件夹、直接导入成服务器只限本机；局域网打开时只能上传整合包、下载产物。
// 网页层收上传整合包的暂存文件夹见 toolbox.DefaultServerPackUploadDir。

const spLocalOnly = "选本机的文件、文件夹或直接导入，仅支持在运行 MineDeck 的电脑上操作（局域网打开时请上传整合包文件，生成后下载）"

var spSessionParam = ops.String("转换编号（分析时返回的 session）").Len(24, 24)

func spLocal(caller ops.Caller) bool { return caller.Local && !caller.Source.AI() }

// described 给参数说明补一句描述（对象参数没有带描述的构造函数）。
func described(s *ops.Schema, desc string) *ops.Schema {
	s.Description = desc
	return s
}

func (c *cat) toolboxServerPackOps() {
	planParams := func(extra map[string]*ops.Schema) *ops.Schema {
		p := map[string]*ops.Schema{
			"session": spSessionParam,
			"choices": described(ops.Object(nil), "模组的处置：文件名 → 是否禁用（true 禁用、false 留着）；没给的按分类默认"),
			"options": described(ops.Object(map[string]*ops.Schema{
				"stripResourcePacks": ops.Boolean("去掉纯资源包（带 data/ 的留着）"),
				"stripShaders":       ops.Boolean("去掉光影包"),
				"world":              ops.String("选择的存档文件夹名").Len(0, 255),
				"promoteWorld":       ops.Boolean("把 saves 里的存档提成服务端的世界"),
			}), "净化选项；不给时三项都开"),
		}
		for k, v := range extra {
			p[k] = v
		}
		return ops.Object(p, "session")
	}

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.analyze", Title: "分析要转换的整合包", Level: ops.HumanOnly,
		Desc: "开始把客户端整合包转成服务端包：读整合包、下载里面的文件、给模组分类（服务端也要的、只给客户端的、拿不准的）、看哪些客户端的东西要去掉。" +
			"走后台任务，返回 {session, taskId}。source：upload 是网页上传到暂存文件夹的文件（file）；file 是本机的整合包文件、folder 是本机的客户端游戏文件夹（path，都只限本机）。" +
			"原版、Quilt、1.20.1 那一代 NeoForge、没写加载器版本的 Forge / NeoForge 和已经是服务端包的压缩包会被拒绝。",
		Params: ops.Object(map[string]*ops.Schema{
			"source":   ops.String("来源").OneOf("upload", "file", "folder"),
			"file":     ops.String("source=upload 时：网页层收下的暂存文件").Len(0, 600),
			"path":     ops.String("source=file / folder 时：本机路径（仅本机）").Len(0, 600),
			"fileName": ops.String("显示用的原文件名").Len(0, 260),
		}, "source"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			req, err := bind[toolbox.SPAnalyzeReq](a)
			if err != nil {
				return nil, err
			}
			if req.Source != "upload" && !spLocal(caller) {
				return nil, ops.Errorf(403, "%s", spLocalOnly)
			}
			res, err := c.Toolbox.AnalyzeServerPack(req)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return res, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.select", Title: "选择客户端游戏版本", Level: ops.HumanOnly,
		Params: ops.Object(map[string]*ops.Schema{
			"session": spSessionParam, "candidate": ops.String("候选编号").Len(1, 16),
			"core": ops.String("加载器").Len(0, 20), "mc": ops.String("游戏版本").Len(0, 48), "loader": ops.String("加载器版本").Len(0, 64),
		}, "session", "candidate"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			req, err := bind[toolbox.SPSelection](a)
			if err != nil {
				return nil, err
			}
			res, err := c.Toolbox.SelectServerPack(ctx, req, spLocal(caller))
			if err != nil {
				return nil, toolboxErr(err)
			}
			return res, nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.get", Title: "读取整合包转换的状态", Level: ops.HumanOnly, NoLog: true,
		Desc: "返回一次转换的状态：整合包信息、三栏模组清单（每个带默认处置和中文理由）、要去掉的东西、没下载到的文件、" +
			"最近一次开服验证和生成的结果、按默认处置算的产物大小、开服验证大约要占的磁盘和缓存盘的余量。",
		Params: ops.Object(map[string]*ops.Schema{"session": spSessionParam}, "session"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Session string `json:"session"`
			}](a)
			if err != nil {
				return nil, err
			}
			v, err := c.Toolbox.GetServerPack(p.Session)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return v, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.check", Title: "核对转换后的模组依赖", Level: ops.HumanOnly, NoLog: true,
		Params: planParams(nil),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			req, err := bind[toolbox.SPPlanReq](a)
			if err != nil {
				return nil, err
			}
			checks, err := c.Toolbox.CheckServerPack(req)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return checks, nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.verify", Title: "开服验证转换后的服务端包", Level: ops.HumanOnly,
		Desc: "在缓存里的临时文件夹用新建服务器的流水线装好核心、放上转换后的文件，只在本机的空闲端口起一次服，看到「启动完成」就停服，" +
			"然后删掉临时文件夹。必须带 eula=true（用户在界面上明确同意了 Minecraft EULA），否则拒绝。走后台任务，返回 {session, taskId}。",
		Params: planParams(map[string]*ops.Schema{
			"eula":       ops.Boolean("用户已明确同意 Minecraft EULA（https://aka.ms/MinecraftEULA）"),
			"xmxMb":      ops.Integer("验证时的最大内存（MB），默认 4096").Range(0, 32768),
			"timeoutMin": ops.Integer("最多等几分钟，默认 10").Range(0, 60),
		}),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			req, err := bind[toolbox.SPVerifyReq](a)
			if err != nil {
				return nil, err
			}
			if !req.EULA {
				return nil, ops.Errorf(400, "%s", serverpack.ErrNoEULA.Error())
			}
			res, err := c.Toolbox.VerifyServerPack(req)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return res, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.build", Title: "生成服务端包", Level: ops.HumanOnly,
		Desc:   "按处置和选项写出服务端包压缩包：客户端模组改名成 .jar.disabled，带 variables.txt（四项）和中文说明，不带启动脚本。走后台任务，返回 {session, taskId}。",
		Params: planParams(nil),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			req, err := bind[toolbox.SPPlanReq](a)
			if err != nil {
				return nil, err
			}
			res, err := c.Toolbox.BuildServerPack(req)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return res, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.save", Title: "把服务端包存进本机文件夹", Level: ops.HumanOnly, LocalOnly: true,
		LocalMsg: ops.LocalOnlyMsg("保存到本机文件夹仅支持在本机操作（远程管理时请直接下载）", "保存到本机文件夹仅支持在经 SSH 转发打开的管理页里操作（远程管理时请直接下载）"),
		Desc:     "把生成好的服务端包复制进本机的文件夹（form=zip，默认），或者解开成一个文件夹放进去（form=folder）；目标里已有同名的不覆盖。仅本机。",
		Params: ops.Object(map[string]*ops.Schema{
			"session": spSessionParam,
			"destDir": ops.String("本机文件夹（完整路径）").Len(1, 400),
			"form":    ops.String("保存形式").OneOf("", "zip", "folder"),
		}, "session", "destDir"),
		Run: func(ctx context.Context, _ ops.Caller, a ops.Args) (any, error) {
			req, err := bind[toolbox.SPSaveReq](a)
			if err != nil {
				return nil, err
			}
			path, err := c.Toolbox.SaveServerPack(ctx, req)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return map[string]string{"path": path}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.import", Title: "把服务端包直接导入成服务器", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true, NoLog: true,
		LocalMsg: ops.LocalOnlyMsg("导入整合包仅支持在本机操作", "导入整合包仅支持在经 SSH 转发打开的管理页里操作"),
		Desc: "「直接导入成服务器」的第一步：把生成好的服务端包复制一份进导入的上传文件夹，再走 instance.import.scan，返回扫描结果（同那个操作），" +
			"由导入页接着走（导入页另有 EULA 开关，这里不替用户同意）。复制一份是因为导入完成后导入那边会删掉它收到的文件。",
		Params: ops.Object(map[string]*ops.Schema{"session": spSessionParam}, "session"),
		Run: func(ctx context.Context, caller ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Session string `json:"session"`
			}](a)
			if err != nil {
				return nil, err
			}
			file, name, err := c.Toolbox.ImportCopy(ctx, p.Session, filepath.Join(app.CacheDir, "import"))
			if err != nil {
				return nil, toolboxErr(err)
			}
			return c.reg.Do(ctx, caller, "instance.import.scan", ops.ArgsOf(map[string]any{"file": file, "fileName": name}))
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.supplement", Title: "从本机补齐整合包模组", Level: ops.HumanOnly, LocalOnly: true, NoLog: true,
		Params: ops.Object(map[string]*ops.Schema{"session": spSessionParam, "dir": ops.String("本机模组文件夹").Len(1, 600)}, "session", "dir"),
		Run: func(_ context.Context, caller ops.Caller, a ops.Args) (any, error) {
			if !spLocal(caller) {
				return nil, ops.Errorf(403, "%s", spLocalOnly)
			}
			req, err := bind[struct {
				Session string `json:"session"`
				Dir     string `json:"dir"`
			}](a)
			if err != nil {
				return nil, err
			}
			r, err := c.Toolbox.SupplementServerPack(req.Session, req.Dir)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return r, nil
		},
	})
	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.trust", Title: "信任整合包里的下载站点并重新分析", Level: ops.HumanOnly, LocalOnly: true, AllowRemoteAdmin: true,
		LocalMsg: ops.LocalOnlyMsg("信任下载站点仅支持在本机操作", "信任下载站点仅支持在经 SSH 转发打开的管理页里操作"),
		Desc: "整合包里有的文件下载地址不在内置名单里（比如 CurseForge 的 CDN），分析时没有下载。信任这些站点（站点要在这次没下载的文件里出现过、" +
			"而且是公网地址）以后重新下载、重新分析，做完以后之前的处置和验证、生成的结果作废；没做完（下载出错、取消）时退回上一次的分析结果。" +
			"真的下好了文件的站点，分析做完记进全局的信任站点" +
			"（和导入整合包共用一张表，设置里可以移除）。下载照旧过 SHA-1 校验。走后台任务，返回 {session, taskId}。",
		Params: ops.Object(map[string]*ops.Schema{
			"session": spSessionParam,
			"hosts":   ops.Array("要信任的站点（get 返回的 pendingHosts 里的）", ops.String("站点").Len(1, 253)).MaxLen(20),
		}, "session", "hosts"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Session string   `json:"session"`
				Hosts   []string `json:"hosts"`
			}](a)
			if err != nil {
				return nil, err
			}
			res, err := c.Toolbox.TrustServerPackHosts(p.Session, p.Hosts)
			if err != nil {
				return nil, toolboxErr(err)
			}
			return res, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.discard", Title: "放弃一次整合包转换", Level: ops.HumanOnly, NoLog: true,
		Desc:   "删掉这次转换的工作区、生成的服务端包和验证日志。正在进行的要先取消任务。",
		Params: ops.Object(map[string]*ops.Schema{"session": spSessionParam}, "session"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Session string `json:"session"`
			}](a)
			if err != nil {
				return nil, err
			}
			if err := c.Toolbox.DiscardServerPack(p.Session); err != nil {
				return nil, toolboxErr(err)
			}
			return map[string]bool{"discarded": true}, nil
		},
	})

	c.reg.Register(&ops.Op{
		Name: "toolbox.serverpack.download", Title: "取回生成的服务端包", Level: ops.HumanOnly, NoLog: true,
		Desc:   "按转换编号取出生成好的服务端包压缩包的路径和文件名（网页层据此边读边发）。",
		Params: ops.Object(map[string]*ops.Schema{"session": spSessionParam}, "session"),
		Run: func(_ context.Context, _ ops.Caller, a ops.Args) (any, error) {
			p, err := bind[struct {
				Session string `json:"session"`
			}](a)
			if err != nil {
				return nil, err
			}
			path, name, at, err := c.Toolbox.ServerPackDownload(strings.TrimSpace(p.Session))
			if err != nil {
				return nil, toolboxErr(err)
			}
			return toolbox.ServerPackFile{Path: path, FileName: name, At: at}, nil
		},
	})
}
