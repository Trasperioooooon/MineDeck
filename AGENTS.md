# MineDeck 工作约定

给在这个仓库里干活的 AI 和人看，Claude、Codex、Gemini 等共用这一份。

MineDeck 是 Minecraft 一键开服工具。Go 单文件程序，内嵌网页界面：Windows 上开自己的窗口，Linux 上是无界面服务、用浏览器管理，Mac 版还在做。

## 开工和收工

- 开工先读 [docs/现状.md](docs/现状.md)，要追来历再翻 `docs/日志/`。
- 收工时写一份日志，再改写现状，写法见 [docs/日志/README.md](docs/日志/README.md)。以后再做的事放 [docs/待办.md](docs/待办.md)。
- 现状只写眼下的情况，一页左右。了结的事拿掉，不堆历史。

## 要作者明说才做

- 打标签、发版、部署官网、强推、删远端分支、改仓库设置。
- 界面怎么改：先出草图，作者点头再写程序。作者定了某一点，不等于可以开工。

commit、push、合并 PR 由主会话自行决定，被派来的 worker 不做。推 `main` 之前先 `git fetch`，不止一台电脑在推。合并 PR 的前提：

- CI 通过，改动对应的测试在本机跑过，包括下文要求的界面全量测试。
  - GitHub 托管的 macOS runner 排不上时（`go-macos` 一直排队或被取消，没有步骤运行），不重试第二遍：主会话写一段自成一体的提示词，由作者拿到自己的 Mac 上，对同一个提交运行该任务的几条命令，结果写进合并说明。只改文档、官网的 PR 不需要。用例真的失败不适用这一条。
- 重要改动经过另一家模型的独立审查，没有未解决的 blocking 意见。
- 作者没有说过暂缓。

## Commit message、文档和注释

- Commit message 采用 [Conventional Commits](https://www.conventionalcommits.org/)：`type(scope): 摘要`。`type` 取 `feat`、`fix`、`refactor`、`perf`、`test`、`docs`、`build`、`ci`、`chore`，`scope` 取包名或模块名，例如 `fix(tunnel): 修复并发启动时 frpc 替换的 race condition`。
- 正文说明 what、why 和影响范围，有 breaking change 单独写明。动笔前核对实际 diff，不写代码里没有的内容。PR 描述另写验证方式和已知限制。
- 文档、日志、commit message、PR 描述和代码注释使用规范的工程术语，不用口语和自造的说法。术语可以保留英文，不必硬译；同一个概念全仓库用同一个词。
- 简洁，同时让没参与过的人看得懂：先写结论，一句只说一件事；不常见的术语和缩写第一次出现时用半句话说明；不为了简短省掉原因、条件和限制。
- 界面文案不适用本节，见「界面和文案」。

## 仓库是公开的

- 不写本机绝对路径、用户名、服务器地址、密钥和令牌。仓库里的文件用相对路径，仓库外的测试目录只写文件夹名。
- 不写作者私下说的话和内部原因，理由只写能公开的。
- 提交前把要提交的内容搜一遍。

## 代码在哪

每个包的职责见[代码地图](docs/设计与参考/代码地图.md)，各平台的构建、CI 和实测情况见[平台状态](docs/设计与参考/平台状态.md)，文档怎么找见 [docs/README.md](docs/README.md)。新增、删除或拆分包时，同步改下面的分组表和代码地图，再照代码地图第五节核对。

| 位置 | 内容 |
|---|---|
| `cmd/minedeck/` | 程序入口、窗口、托盘 |
| `internal/` | 63 个包，分组见下表；界面在 `internal/web/ui/`，无框架 |
| `mobile/` | Flutter 手机端；它连接 MineDeck 用的 Go 部分在 `internal/mobile/`，编进应用里 |
| `tools/ui-dev/` | 仿真后端和界面测试 |
| `companion/`、`bridge/voicechat/` | 游戏内的配套模组，MIT 许可，和主程序不同 |
| `design-system/` | 界面规范 `MASTER.md` 和草图 |
| `site/`、`website/` | 介绍页和官网 |

| 领域 | `internal/` 下的包 |
|---|---|
| 程序骨架 | `app`（配置和数据目录）、`web`（接口）、`ops`（所有操作的目录和权限，界面、AI、MCP 都走这里）、`tasks`、`events`、`webhook`、`msg`、`errhint` |
| 服务器 | `inst`（创建、启停、备份）、`instfiles`、`serverprops`（`server.properties` 的读写）、`jvmscript`（解析已有的启动脚本）、`launch`（组装启动参数和写出脚本）、`forgeinstaller`（运行 Forge 安装器）、`mclog`、`diag`、`cases`、`casewire`、`mcdr`、`portprobe` |
| 下载、Java 和更新 | `dl`、`java`、`mcsrc`（各核心的版本来源）、`update` |
| 模组、整合包和导入导出 | `modinfo`、`modcart`、`modpack`、`clientpack`、`sidecheck`、`serverpack`、`toolbox`、`transfer`、`worldimport` |
| 联机和远程管理 | `tunnel`、`frpacct`（内网穿透和平台账户）、`cloudconn`、`cloudssh`、`cloudrelay`（管理云服务器）、`mobile` |
| AI | `ai`、`assistant`、`chatai`、`companion`、`mcp` |
| 音乐共享和语音 | `music`、`musicshare`、`bridge` |
| 资讯 | `news` |
| 系统集成 | `machost`、`macpath`、`hostdlg`、`autostart`、`relocate`、`procutil`、`secret`（密钥的加密存储） |
| 文件安全的底层工具 | `atomicfile`、`diskguard`、`linkmode`、`winname`、`zipguard`、`tmpsweep` |
| 只供测试 | `fakeserver`、`themes` |

### 按平台找代码

- 平台相关的实现按文件名后缀分开：`_windows.go`、`_darwin.go`、`_linux.go`、`_unix.go`（非 Windows），其余平台的实现是 `_other.go`。`cmd/minedeck/` 里最多，其余分散在 `internal/` 的二十多个包里，各后缀分布在哪些包见代码地图第三节。
- Mac 原生代码（Objective-C 的 `.m`、`.h` 文件）在 `internal/machost/`（窗口宿主）和 `internal/music/`（声音采集）。
- 手机端：`mobile/` 是 Flutter 工程，`mobile/lib/` 是界面，`mobile/android/`、`mobile/ios/` 是原生工程，`mobile/native/` 是 Go 的 FFI 入口；`internal/mobile/` 是它调用的 Go 部分。

## 构建和运行

程序把自己所在的文件夹当数据目录，所以**要编到仓库外面再运行，不要在仓库里运行程序或 `go run`**：

```powershell
go build -o ..\MineDeck-dev\MineDeck.exe ./cmd/minedeck
```

界面是编进程序的，改完要重新编译才看得到。只看界面不用编译：在 `tools/ui-dev` 里 `npm run mock`。

## 测试

| 改了什么 | 跑什么 |
|---|---|
| Go 代码 | 先跑改过的包，收尾跑 `go vet ./...` 和 `go test ./...` |
| `internal/web/ui/` 或 `tools/ui-dev/` | 在 `tools/ui-dev` 里 `node tests/run.js`，可以加正则只跑一部分 |
| 样式 | 另跑 `go test ./internal/web -run TestNextStylesUseTokens` 和 `go test ./internal/themes` |
| `companion/`、`bridge/voicechat/` | 对应的 `update-embedded.sh --check` |
| `mobile/` | 在 `mobile/` 里 `flutter analyze` 和 `flutter test`。改了文字或外观资源，另跑 `tool/gen_words.py --check` 和 `tool/gen_look.py --check` |

- 界面改动的 PR 和推送至 `main` 的界面改动由 UI 工作流分片跑全量。合并前和发版前仍要在本机跑全量，开发时的 `npm run test:changed` 只作自测。
- 手机端改动的 PR 和推送至 `main` 的手机端改动由 Mobile 工作流运行上表的检查，另跑存档打包的 Java 用例。Android 和 iOS 的编译不在内，改了原生代码或依赖要在本机编译。
- Go 全量和界面全量不要同时跑，会互相拖到超时。
- 测试里不要复制系统自带的程序来运行，例如把 `/usr/bin/false` 改名当替身。macOS 会拒绝启动它，负责检查的 `syspolicyd` 随之崩溃，反复几次以后整台电脑无法启动新进程。替身用测试程序自己，做法见 `internal/tunnel/main_test.go` 的 `useSelfAsFrpc`。
- 跳过的用例不算通过。验收安全相关的包时加 `-v`，看有没有 SKIP。
- 改安装、下载、校验的流程，要用全新文件夹把支持的几代版本真装一遍。读代码和跑用例看不出能不能装上。
- 改并发、权限、路径校验、删文件、数据迁移时，把修复改回去，确认新用例会失败。
- 没跑过的照实写没跑。

## 写代码

- 先找有没有现成的实现，不写第二份。函数太长就拆。
- 高内聚、低耦合：一个包或模块只负责一类事，新功能单独建包，不往 `internal/inst` 这类已经很大的包里加。
- 依赖只朝一个方向：界面 → `internal/web` → `internal/ops` → 功能包 → 底层工具包，下层不引用上层。跨包只用对方公开的接口，不判断对方内部的错误类型和数据格式。
- 改动牵连到和目的无关的模块时，先查清原因，在 PR 描述里说明；不为了拆而拆，总是一起改的代码留在一起。
- 注释写为什么这样做，不引用仓库里查不到的编号。测试文件按功能起名，不按评审轮次。
- 产品代码里不再新增只给测试用的导出函数。
- 修一处毛病时，先在全仓库找同类写法，一起处理。
- 只修正常使用会碰上的问题。罕见的边角情况记下来，不顺手改。

容易踩的：

- Go 的空切片编成 JSON 是 `null`，前端会崩。后端给 `[]T{}`，前端也要兜底。
- 接口的回答都包一层 `{ok, data}`，写假服务器时别漏。
- 前端用 `h()` 建节点，用户和后端给的字走 `text`。非要拼 HTML 时先过 `esc()`。
- 从 `server.properties` 读值做安全判断用 `serverprops.JavaProps`。外来文件落进服务器文件夹前过 `inst.IsControlFile`。
- 检查路径有没有越界用 `inst.RealPathStrict` 和 `inst.InsideReal`。Windows 的目录联接，标准库解不开。
- 服务器文件夹的路径只用英文字符，有的核心不认中文路径。

## 界面和文案

- 以 [design-system/MASTER.md](design-system/MASTER.md) 为准，动手前先读第 0 节，做完按第 10 节检查；前端代码怎么分见 [design-system/前端结构.md](design-system/前端结构.md)。
- 界面上说「服务器」「文件夹」，给 AI 和 MCP 看的说明里说「实例」。
- 文案书面、简短，不加解释性的句子。报错先给一句中文结论，原文收进详情。
