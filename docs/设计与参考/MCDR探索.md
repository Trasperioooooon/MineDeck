# MCDR（MCDReforged）接入：结论

对应 GitHub issue #50。这份文件记下看过代码以后的取舍，以及作者 2026-12-09 定下的范围。

## 结论

**不嵌入 MCDR 运行时，MineDeck 不再依赖一套 Python。**（作者 2026-12-09 定）所以形态 1「一键创建 MCDR 包装」和形态 3「插件安装与更新」都不做。

**能做的最多到「认出已有的 MCDR 目录」为止，而且现在还没有做进主线。**PR #51 的分支上写了一版只读识别：接管已有服务器、以及已经在列表里的服务器，看得出目录是不是 MCDReforged 的布局；认出来以后 MineDeck 仍然直接启动游戏核心，不执行 `config.yml` 里的 `start_command`，不改 `permission.yml`。这版代码**没有合进主线**，要留的话先修下面「要留识别的话，先修的几条」。

主线现在不认识 MCDR：选中 MCDR 根目录接管时，按普通服务器文件夹去找能启动的 jar；根上没有 jar 时，报错里会点名下一层像服务器的文件夹（MCDR 默认的 `server`）。

不嵌运行时的理由：

- MineDeck 今天是 Go 进程直接拉起 Java。MCDR 是另一套 Python 进程，由它再去拉起 Java。把两套启停、日志、崩溃重启叠在一起，一次改动盖不住。
- 本机再带一套 Python，要处理体积、升级和杀毒软件误报。现有 Java 运行时是按大版本单独下载的，没有现成的位置放 Python。
- 插件市场会从网络拉插件和 pip 包。没有明确的、由人点下去的安装动作之前，不该往默认目录里放任何东西。

已经在用 MCDR 的服主，能被认出来、并且被告知「用 MineDeck 启动时 !! 插件不会加载」，比静默绕过 MCDR 有用，所以识别值得留着候选。从没装过 MCDR、只想要其中一两个功能的人，识别帮不上；那些能力和现有的备份、文件范围、操作层权限是另一条路，见下面形态 5。

## 看过的代码

- 接管：`internal/inst/adopt.go`、`adopt_scan.go`。只读扫描文件夹，用户确认后才写 `instance.json` 和 `run.bat`。启动文件认的是 jar 和 Forge / NeoForge 的参数文件，不认 Python。
- 实例列表：`internal/ops/catalog/instances.go` 的 `instance.list`。详情页头的常驻提示吃的就是这一份。
- 插件 / 模组：待装清单和 `plugins` / `mods` 里的 jar，走 Modrinth。和 MCDR 的 `.py` / `.mcdr` / `.pyz` 不是一类文件。
- 操作层：`internal/ops` 的风险等级是 R / W / D / H，写操作要人确认。游戏内 AI 另有一套命令白名单，AI 伙伴是 NeoForge / Forge 模组。两边都不认识 `!!` 指令。

## 五种形态怎么取

| 形态 | 结论 | 理由 |
| --- | --- | --- |
| 1. 一键创建 MCDR 包装 | 不做 | 要准备 Python 和 MCDR，并改启停。作者定了不依赖 Python。 |
| 2. 接管已有 MCDR 目录 | 最多做到只读识别，不改启动；代码在 PR #51 的分支上，没有合进主线 | 选中 MCDR 根、而 `working_directory` 指向下一级时，要求改选那个游戏文件夹，避免把根上碰巧留下的 jar 当成要启动的核心。游戏文件夹本身能接管，并标上 MCDR。 |
| 3. 插件安装与更新 | 不做 | 作者定了不依赖 Python；插件源还会联网拉插件和 pip 包。 |
| 4. 权限与 `!!MCDR` 面板 | 不做 | `permission.yml` 的 owner / admin / helper / user / guest 是游戏里 `!!` 指令的档，和操作层的 R/W/D/H 不是一套。不提供改档或重载的按钮。 |
| 5. 只借鉴体验、不嵌运行时 | 维持现状 | 备份、崩溃重启、操作确认已经覆盖了一部分 MCDR 插件在做的事。不把某个 MCDR 插件重写成 Go。 |

## 识别怎么认（PR #51 分支上的做法，未合入）

只看 MCDR 根上的 `config.yml`（不认 `config.yaml`）。三样都要有，才算认出来：

- `start_command`：非空字符串，或非空列表（MCDR 的 shell / exec 两种写法）
- `plugin_directories`：列表，或一个目录字符串
- `handler`：形如 `vanilla_handler`、`bukkit14_handler` 的名字

`working_directory` 有的话再用来判断布局：

- `.`：这个文件夹自己就是工作目录（`where: self`）
- 仍在这个文件夹里面的相对路径：这是 MCDR 根，游戏在下一级（接管时拦截，让用户改选；已经在列表里的记为 `where: root`）
- 绝对路径、盘符、`~`、带 `..` 的路径：不跟随，也不把这条路径写进结果
- 键本身没有写：只标记（`where: unset`），不拦接管

上一级目录的 `config.yml` 若把 `working_directory` 指到当前服务器文件夹，记为 `where: parent`。只看上一级，不再往上爬。

插件只数 MCDR 根上 `plugin_directories` 里认得出的文件：`.py`、`.mcdr`、`.pyz`，以及带 `mcdreforged.plugin.json` 的子目录。不数 `.jar`（那是 Bukkit / Paper 的插件），不打开符号链接，不走出 MCDR 根。数到上限就停，结果里 `pluginsAtLeast` 为 true。

`permission.yml` 只读出 `default_level`，贡献一个布尔值 `hasPermission`；玩家名单不进结果。RCON 密码、玩家名、`start_command` 的原文都不进 API。

## 要留识别的话，先修的几条

PR #51 复审时提的，合进主线之前先修：

1. 认不出官方文档推荐的多行写法 `start_command: |-` / `>`（文档给 Windows 下带空格的 java 路径举的就是这种）。认不出时选中 MCDR 根照常接管，正好违背上面「不把根上的 jar 当成核心」那一条。
2. 界面上的说明和给 AI 的 `instance.list` 说明写的是「不读取 permission.yml」，代码其实在读（只取 `default_level`），说法要改准。
3. 实例列表每次轮询（首页和详情页 3 秒一次）都去读 `config.yml`、列插件目录、读 `permission.yml`，要按修改时间缓存。
4. `config.yml` 是命名管道时读取会一直卡住（macOS 上同样）；是指到外面的符号链接时照样读。先确认是普通文件再读。
5. 测试的缺口：去掉「必须有 `start_command`」「必须有 `plugin_directories`」两条判断，用例照样全过；界面的三处改动没有用例，仿真后端也没有 `mcdr` 这个字段。

复审还提了几条，改的时候一并看：自定义 handler（`custom_handlers` 里登记、名字由 `get_name()` 定，不一定以 `_handler` 结尾）、键带引号、行内列表跨行这几种写法认不出（漏判比误判安全，写进说明即可）；`working_directory` 没写时 MCDR 的默认值是 `server`，不是当前文件夹；原位置接管会改写游戏文件夹里的 `run.bat`（原有的另存）和 Forge 的 `user_jvm_args.txt`，而 MCDR 的 `start_command` 常常就是去跑这个脚本，接管备注里要说一句；导入现成服务端包（`internal/inst/import_server.go`）也走同一段识别，在那条路上拦截不起作用。

界面上（作者 2026-12-12 定，照复审的建议）：页头那条提示改成能关掉；同一句长说明不要在封面悬停、识别结果和第二步里各出现一次。

## 和 AI、操作层怎么错开

- 没有新的写操作。不把 `!!MCDR reload` 之类接进 `instance.command`。
- 游戏内 AI 的命令白名单仍然只认游戏和 Bukkit 系命令。MCDR 的 `!!` 不在里面，也不加。
- AI 伙伴是服务端模组，和 MCDR 的 Python 插件各走各的。MineDeck 直接启动时伙伴模组仍按原来的方式加载，MCDR 插件不会。
- 操作层的确认卡片继续管 MineDeck 自己的写操作。不展示、不修改 MCDR 的权限档，避免两套「谁能做什么」出现在同一个面板里。
- 识别合进来的话，`instance.list` 的说明要写明：`mcdr` 只是识别结果，不要据此执行 `!!`、安装 Python 或下载插件。助手、游戏内 AI、AI 伙伴、MCP 都读这份说明。

## 要作者定的问题

作者 2026-12-09 定了两件：不依赖 Python（下面第 2 题），以及这次只把这份结论文档放进主线、识别的代码留在 PR #51 的分支上。其余几题，作者 2026-12-12 说凡是复审给了建议的都照建议办，所以下面的「建议」就是定下来的做法。

1. 第一批用户是已经在用 MCDR 的服主，还是从没听过、只想要某几个插件功能的人？
   定了（照建议）：已经在用 MCDR 的服主，只做识别。只想要某几个功能的人，继续用 MineDeck 自己的备份和权限。
2. 能不能接受再依赖一套 Python？
   答：不能（作者 2026-12-09 定）。形态 1 和 3 都不做。
3. 若以后真的由 MCDR 拉起 Java：崩溃重启、控制台编码、`run.bat`、日志诊断要认的是 MCDR 的输出，还是游戏的输出？
   不做形态 1，这一题暂时不用答。真要做时建议认游戏的输出：现有的启动失败横幅和诊断都是照游戏的输出写的。
4. 原地接管（`where: parent`）之后，用户若仍用原来的 MCDR 命令启动，会和 MineDeck 各拉起一次 Java。要不要在启动按钮上检测「外面的 MCDR 还在跑」？
   定了（照建议）：不检测进程。第二次拉起时端口已经被占，现有的「端口被占」提示会拦下；接管备注里说一句即可。
5. 插件目录和游戏的 `plugins` 叠在同一个文件夹时（`working_directory: .`），要不要在插件页分成两截？
   定了（照建议）：不分。jar 仍归现有的插件页，`.mcdr` 只在识别结果里计数。

还开着的：识别什么时候合进主线（等上面「先修的几条」修完，作者再看一次）。

## 怎么验证（PR #51 的分支）

主线上没有这部分代码。在 PR #51 的分支上：

```powershell
go test ./internal/mcdr/ -count=1
go test ./internal/inst/ -count=1 -timeout 180s -run "MCDR|ScanServerDir"
go test ./internal/ops/catalog/ -count=1 -timeout 180s -run TestInstanceListMCDR
```

`internal/mcdr` 的用例名不带 `MCDR`，不能和后两个包共用同一个 `-run`，否则一条也不跑。

手工：准备一个 MCDR 根（`config.yml` 里 `working_directory: server`，`plugins` 里放一个 `.mcdr`）和它的 `server` 文件夹（里面有能启动的服务端）。

- 接管时选中根目录：应提示改选 `server`，不会开始接管。`start_command` 写成多行（`|-`）时也一样。
- 改选 `server`：封面出现「已识别 MCDR」，备注说明不会启动 MCDR；选「复制到 MineDeck」时备注写明 MCDR 文件留在原处。
- 原位置接管完成后，该服务器详情页头有一条提示。复制接管完成后没有这条（副本旁边没有 MCDR 根）。
- 普通 Paper 服，即使有 `plugins/*.jar`，或根上是 Waterfall 那种 `config.yml`，都不应出现 MCDR 提示。
