# MCDR（MCDReforged）接入：首版结论

对应 [GitHub issue #50](https://github.com/Trasperioooooon/MineDeck/issues/50)。这份文件记下看过代码以后的取舍，以及已经落进仓库的第一刀。实现以 `internal/mcdr` 为准。

## 结论

**延后嵌入 MCDR 运行时。** 首版只做只读识别：接管已有服务器、以及已经在列表里的实例，能看出目录是不是 MCDReforged 的布局。认出来以后 MineDeck **仍然直接启动游戏核心**，不安装 Python，不下载 MCDR，不执行 `config.yml` 里的 `start_command`，不改 `permission.yml`。

这样做是因为：

- MineDeck 今天是 Go 进程直接拉起 Java。MCDR 是另一套 Python 进程，由它再去拉起 Java。把两套启停、日志、崩溃重启叠在一起，一次改动盖不住。
- 本机再带一套 Python，要处理体积、升级和杀毒软件误报。现有 Java 运行时是按大版本单独下载的，没有现成的位置放 Python。
- 插件市场会从网络拉插件和 pip 包。没有明确的、由人点下去的安装动作之前，不该往默认目录里放任何东西。

已经在用 MCDR 的服主，先能被认出来、并且被告知「用 MineDeck 启动时 !! 插件不会加载」，比静默绕过 MCDR 有用。从没装过 MCDR、只想要其中一两个功能的人，这一刀帮不上；那些能力和现有的备份、文件范围、操作层权限是另一条路，见下面「不做」。

## 看过的代码

- 接管：`internal/inst/adopt.go`、`adopt_scan.go`。只读扫描文件夹，用户确认后才写 `instance.json` 和 `run.bat`。启动文件认的是 jar 和 Forge / NeoForge 的参数文件，不认 Python。
- 实例列表：`internal/ops/catalog/instances.go` 的 `instance.list`。详情页头的常驻提示吃的就是这一份。
- 插件 / 模组：待装清单和 `plugins` / `mods` 里的 jar，走 Modrinth。和 MCDR 的 `.py` / `.mcdr` / `.pyz` 不是一类文件。
- 操作层：`internal/ops` 的风险等级是 R / W / D / H，写操作要人确认。游戏内 AI 另有一套命令白名单，AI 伙伴是 NeoForge / Forge 模组。两边都不认识 `!!` 指令。

## 五种形态怎么取

| 形态 | 这次 | 理由 |
| --- | --- | --- |
| 1. 一键创建 MCDR 包装 | 不做 | 要准备 Python 和 MCDR，并改启停。等作者定了要不要依赖 Python 再说。 |
| 2. 接管已有 MCDR 目录 | 做了识别，不改启动 | 选中 MCDR 根、而 `working_directory` 指向下一级时，要求改选那个游戏文件夹，避免把根上碰巧留下的 jar 当成要启动的核心。游戏文件夹本身能接管，并标上 MCDR。 |
| 3. 插件安装与更新 | 不做 | 会联网下载。没有单独的确认界面之前不接插件源，也不把文件放进 `plugins`。 |
| 4. 权限与 `!!MCDR` 面板 | 不做 | `permission.yml` 的 owner / admin / helper / user / guest 是游戏里 `!!` 指令的档，和操作层的 R/W/D/H 不是一套。这次只看文件在不在、`default_level` 是不是那五档之一，不读玩家名单，也不提供改档或重载的按钮。 |
| 5. 只借鉴体验、不嵌运行时 | 维持现状 | 备份、崩溃重启、操作确认已经覆盖了一部分 MCDR 插件在做的事。不在这一刀里把某个 MCDR 插件重写成 Go。 |

## 怎么认

只看 MCDR 根上的 `config.yml`（不认 `config.yaml`）。三样都要有，才算认出来：

- `start_command`：非空字符串，或非空列表（MCDR 的 shell / exec 两种写法）
- `plugin_directories`：列表，或一个目录字符串
- `handler`：形如 `vanilla_handler`、`bukkit14_handler` 的名字

`working_directory` 有的话再用来判断布局：

- `.`：这个文件夹自己就是工作目录（`where: self`）
- 仍在这个文件夹里面的相对路径：这是 MCDR 根，游戏在下一级（接管时拦截，让用户改选；已经在列表里的记为 `where: root`）
- 绝对路径、盘符、`~`、带 `..` 的路径：不跟随，也不把这条路径写进结果
- 键本身没有写：只标记（`where: unset`），不拦接管。官方默认配置会写上 `server`，缺这一键的少

上一级目录的 `config.yml` 若把 `working_directory` 指到当前服务器文件夹，记为 `where: parent`。只看上一级，不再往上爬。

插件只数 MCDR 根上 `plugin_directories` 里认得出的文件：`.py`、`.mcdr`、`.pyz`，以及带 `mcdreforged.plugin.json` 的子目录。不数 `.jar`（那是 Bukkit / Paper 的插件），不打开符号链接，不走出 MCDR 根。数到上限就停，结果里 `pluginsAtLeast` 为 true。

`permission.yml` 只贡献一个布尔值 `hasPermission`。RCON 密码、玩家名、`start_command` 的原文都不进 API。

认不全的写法（多行 `|` / `>`、锚点）会漏判。漏判比把 Waterfall 的 `config.yml` 说成 MCDR 安全。

## 界面

- 接管第 1 步：封面条上有「已识别 MCDR」。说明写在识别结果的备注里。上一级才是 MCDR 根时，另有一句：复制到 MineDeck 只复制游戏文件夹，MCDR 的配置和插件留在原处。
- 接管第 2 步：同一句说明再出现一次，避免直接点到确认才看见。
- 已经在列表里的服务器：详情页头的常驻提示写「有 MCDR 配置，直接启动不会加载 !! 插件」。不能关掉，因为用 MineDeck 启动时这件事一直成立。没有「启用 MCDR」按钮。

选中 MCDR 根目录时扫描直接 400，不会进入确认。`POST /api/adopt` 走同一段判断，改请求体也绕不开。

## 和 AI、操作层怎么错开

- `instance.list` 的说明里写明：`mcdr` 是只读识别，不要据此执行 `!!`、安装 Python 或下载插件。助手、游戏内 AI、AI 伙伴、MCP 都读这份说明。
- 没有新的写操作。没有把 `!!MCDR reload` 之类接进 `instance.command`。
- 游戏内 AI 的命令白名单仍然只认游戏和 Bukkit 系命令。MCDR 的 `!!` 不在里面，这次也不加。
- AI 伙伴是服务端模组，和 MCDR 的 Python 插件各走各的。MineDeck 直接启动时伙伴模组仍按原来的方式加载，MCDR 插件不会。
- 操作层的确认卡片继续管 MineDeck 自己的写操作。不读取、不展示、不修改 MCDR 的权限档，避免两套「谁能做什么」出现在同一个面板里。

## 给作者的未决问题

1. 第一批用户是已经在用 MCDR 的服主，还是从没听过、只想要某几个插件功能的人？这次按前者做了识别。若是后者，更合适的是继续用 MineDeck 自己的备份和权限，而不是装 MCDR。
2. 能不能接受再依赖一套 Python？不能的话，形态 1 和 3 都不应做。
3. 若以后真的由 MCDR 拉起 Java：崩溃重启、控制台编码、`run.bat`、日志诊断要认的是 MCDR 的输出，还是游戏的输出？两套同时写日志时，现有的启动失败横幅会误判。
4. 原地接管（`where: parent`）之后，用户若仍用原来的 MCDR 命令启动，会和 MineDeck 各拉起一次 Java。要不要在启动按钮上加一句「请先停掉外面的 MCDR」？这次只在常驻提示里说明，没有检测进程。
5. 插件目录和游戏的 `plugins` 叠在同一个文件夹时（`working_directory: .`），jar 仍归现有的插件页，`.mcdr` 只在识别结果里计数。要不要在插件页分成两截？这次没有改那一页。

## 怎么验证

```powershell
go test ./internal/mcdr/ ./internal/inst/ -count=1 -timeout 180s -run "MCDR|ScanServerDir"
go test ./internal/ops/catalog/ -count=1 -timeout 180s -run TestInstanceListMCDR
```

手工：准备一个 MCDR 根（`config.yml` 里 `working_directory: server`，`plugins` 里放一个 `.mcdr`）和它的 `server` 文件夹（里面有能启动的服务端）。

- 接管时选中根目录：应提示改选 `server`，不会开始接管。
- 改选 `server`：封面出现「已识别 MCDR」，备注说明不会启动 MCDR；选「复制到 MineDeck」时备注写明 MCDR 文件留在原处。
- 原位置接管完成后，该服务器详情页头有一条关不掉的提示。复制接管完成后没有这条（副本旁边没有 MCDR 根）。
- 普通 Paper 服，即使有 `plugins/*.jar`，或根上是 Waterfall 那种 `config.yml`，都不应出现 MCDR 提示。
