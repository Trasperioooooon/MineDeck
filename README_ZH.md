[English](README.md) | 简体中文 | [日本語](README_JA.md) | [한국어](README_KO.md) | [Deutsch](README_DE.md) | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck 图标">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">从建服到朋友进来都包了：Minecraft: Java Edition 开服与管理工具，支持 Windows 与 Linux</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="最新正式版" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="GitHub Releases 累计下载" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="许可证" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest">下载正式版</a> ·
  <a href="https://minedeck.cn">官方网站</a> ·
  <a href="https://minedeck.cn/docs/">文档中心</a>
</p>

MineDeck 把开服和管服放进一个程序：新建、导入、联机、备份、排错都在这里做完，不用再找别的工具。v3.5.0 支持在 Windows 与 Linux 上本地运行 Minecraft: Java Edition 服务器。Windows 版主程序为单个免安装可执行文件 `MineDeck.exe`，Linux 无界面版通过浏览器管理。程序自动准备 Java 运行时与服务端核心，支持内网穿透、整合包与地图导入、本地启动故障诊断，并提供可选的自备密钥 AI 辅助。Windows 版还支持主机音乐共享。

> 程序界面目前仅提供**简体中文**。

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck 服务器列表界面"></p>

## 为什么选择 MineDeck

- **单文件免安装，零前置依赖**：无需安装器，也无需预先安装 Java。将 `MineDeck.exe` 放入独立空目录即可运行，服务端、便携运行时、备份与配置自包含于程序目录，不修改系统环境变量。Linux 版在 Debian 或 Ubuntu 上安装为 systemd 服务，用浏览器管理，同样无需预装 Java。
- **自动准备 Java 与多核心**：自动识别本机可用 Java 或按需下载独立运行时（Java 8 / 11 / 16 / 17 / 21 / 25），覆盖 12 种服务端核心与 Minecraft 1.12.2 至最新正式版（含 26.x），全程校验文件完整性。
- **内置内网穿透**：支持 OpenFrp、樱花穿透和自建 `frps`，即使不在同一个网络，朋友也能连进来。
- **整合包、地图与 `.mdpack` 跨机迁移**：支持 Modrinth、CurseForge 与现成服务端包导入、将 PCL 或 HMCL 客户端整包转为服务器、以既有地图开服、接管本地服务端目录，以及通过 `.mdpack` 交接包跨设备迁移实例。
- **不依赖 AI 的本地排错**：控制台内置 13 类常见启动报错识别规则，无需联网或配置 AI 即可定位原因并给出修复步骤。可选的 AI 助手支持自备 API Key 或使用本机 Ollama。

## 核心功能

### 核心与运行时

覆盖主流服务端核心与便携 Java 运行时，开服无需手动配环境。

- **12 种服务端核心**：支持 Vanilla、Paper、Purpur、Leaves、Folia、Fabric、NeoForge、Forge、Mohist、Taiyitist（原 Banner）、Velocity、Waterfall，覆盖 Minecraft 1.12.2 至最新正式版（含 26.x），另支持按原样接管自定义服务端。
- **便携 Java 管理**：自动识别本机可用 Java，或按版本下载独立 Java 8 / 11 / 16 / 17 / 21 / 25，不改动系统环境变量。
- **下载线路**：服务端核心与 Java、模组与插件、软件更新三类下载线路可分别配置。自动模式下，下载前对可用镜像与官方源测速，下载持续过慢或失败时自动切换。支持断点续传、完整性校验与仅使用官方源。
- **核心修复**：服务端核心文件缺失或损坏时支持一键重新安装核心，不影响已有世界与配置。

### 整合包、世界与迁移

支持多种外部整合包、地图与已有服务器导入，以及跨机迁移。

- **整合包与服务端包导入**：直接导入 Modrinth、CurseForge 与现成服务端压缩包，兼容仅带启动脚本但声明了加载器信息的服务端包。导入 PCL 或 HMCL 客户端 ZIP 时，可新建世界或选用单机存档。程序默认禁用识别出的客户端专用模组。Windows 本机还可直接选择游戏文件夹，原文件不会改动。
- **地图开服与换图**：以既有世界存档新建服务器，或替换现有服务器的世界（正在运行的服务器会先停止）。被替换的旧世界自动保留为恢复点。
- **接管本地服务器**：支持复制或原地接管已有服务端目录，并可识别 MCDReforged 目录结构。Linux 版使用访问密码登录时，只能从 `imports` 文件夹复制接管。
- **跨机交接迁移**：通过 `.mdpack` 交接包导出与导入已停止的服务器实例，方便在不同设备间续服。

### 日常运维与守护

在同一界面管理服务器文件、配置、备份与无人值守任务。

- **控制台与配置编辑**：提供实时着色控制台（支持过滤、Tab 补全与日志导出）、`server.properties` 可视化编辑，以及 Velocity、Waterfall 代理端配置直接编辑。
- **服务器文件管理**：在服务器详情页的「文件」标签中，可编辑文本、上传和下载文件与文件夹、压缩和解压 ZIP 文件，以及恢复最近删除的项目。
- **玩家、模组与插件管理**：支持在线玩家操作、白名单/OP/封禁管理，以及内置 Modrinth 待装清单（自动核查必装前置，支持本地添加 `.jar`）。
- **资讯页**：可分类搜索服务端模组与插件介绍、专题和开服教程。将项目加入待装清单前可逐台核对兼容性。
- **备份与定时任务**：支持世界在线备份，以及按天或按间隔执行的分组定时任务，定时备份独立计算保留份数。
- **无人值守**：服务器可随 MineDeck 自动启动，也可在崩溃后按递增间隔重启。Windows 版可驻留系统托盘，关机、重启或注销时先停服存盘。

### 联机穿透与远程管理

打通局域网与公网联机，并支持远程管理与自动化集成。

- **内置内网穿透**：集成 OpenFrp、樱花穿透及自定义 `frps` 管理，自动准备并按需更新 `frpc`，支持平台账户绑定与随服启停。
- **一键开启远程语音**：为支持的模组服与插件服自动安装 Simple Voice Chat 并配置联动 UDP 语音隧道。
- **局域网联机与管理**：MineDeck 支持局域网服务器广播和受密码保护的网页管理。手机与平板浏览器在窄屏下采用单栏布局。
- **云服务器管理**：仅 Windows 窗口版提供此功能。在「设置 → 云服务器」中选择「网址与访问密码」或「SSH 通道」，可管理远端 Linux 版 MineDeck。
- **自动化接口**：提供本地 HTTP API 与事件 Webhook，便于接入外部脚本与工具。

### 本地排错与可选 BYOK AI

启动故障诊断可离线使用。仅在配置 AI 后，MineDeck 才会连接 AI 服务。

- **本地启动故障诊断**：无需联网或配置 AI，控制台直接识别 13 类常见启动故障并给出修复建议。
- **故障报告**：服务器恢复运行后，可在控制台查看匿名故障报告。核对内容并点击「提交」后才会发送。
- **AI 设置**：「设置 → AI（可选）」分为「服务商」「外部 AI 工具」「用量与权限」三个子页。在「服务商」中可保存多家服务商，切换时无需重填密钥。AI 助手、游戏内 AI 与 AI 伙伴共用当前服务商。
- **协议与预设**：MineDeck 支持 OpenAI 兼容和 Claude 两种协议，可使用自定义地址。内置 DeepSeek、通义千问、Kimi、智谱、小米 MiMo、OpenAI、Claude、本机 Ollama 共 8 个预设。
- **AI 助手与游戏内扩展**：AI 助手支持文件与图片附件，并可在后台任务完成后核对结果。可在输入框下方选择服务器与模型。游戏内提供 `@AI` 问答与 AI 伙伴（NeoForge 1.21.1 / Forge 1.20.1）。
- **外部 AI 工具**：外部工具通过本机 MCP 接口连接，使用各自的模型。Windows 上已安装的 Grok Build（原 Cursor）、VS Code、Trae 和 Cherry Studio 支持一键添加，其他工具可复制命令或配置。
- **隐私与操作确认**：AI 助手或外部工具提出的服务器变更须在 MineDeck 中确认后才会执行。发送文本前，MineDeck 会对识别出的路径与凭据脱敏。

### 音乐共享与工具箱

工具箱提供三项打包工具。Windows 版支持音乐共享。

- **主机音乐共享**：经 Simple Voice Chat 将主机音频广播至服务器（支持 NeoForge 1.20.5+、Forge / Mohist 1.20.1+）。
- **整合包转服务端包**：自动禁用仅客户端模组并将客户端整合包转换为服务端包，支持可选开服验证。
- **皮肤包与整合包导出**：提供离线模式皮肤资源包生成与 Modrinth `.mrpack` 整合包导出。

| 控制台本地故障诊断横幅 | 可选 AI 助手与写操作确认卡片 |
|---|---|
| <img src="docs/images/02-console-banner.png" alt="控制台顶部的本地故障诊断横幅"> | <img src="docs/images/03-assistant.png" alt="AI 助手读取 server.properties 后给出写操作确认卡片"> |

完整功能清单与细节说明请参阅 [功能清单](docs/功能清单.md) 与 [官网文档中心](https://minedeck.cn/docs/)。

## 快速开始与安装

前往 [官方网站](https://minedeck.cn) 或 [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest) 下载适用于当前平台的 **v3.5.0 正式版**。

### Windows

1. **放入独立空目录**：将 `MineDeck.exe` 放入单独的空文件夹。服务端实例、下载的便携运行时、备份与配置默认均存放在该目录下，仅 WebView2 界面偏好存放在 `%LocalAppData%\MineDeck`。
2. **启动程序**：双击运行 `MineDeck.exe`。由于程序未附带商业代码签名，若触发 Windows SmartScreen 提示，可选择「更多信息 → 仍要运行」或从公开源码自行编译；首次引导或「设置 → 存储位置」中亦支持一键将 `MineDeck.exe` 与 `frpc` 目录加入 Windows 安全中心排除项以减少误报。

### Linux

1. **下载与安装**：按架构下载 `minedeck-linux-amd64.tar.gz` 或 `minedeck-linux-arm64.tar.gz`。核对 SHA-256 后解压到独立文件夹，在该文件夹中运行 `sudo bash install.sh`。
2. **首次设置与访问**：运行 `sudo minedeck setup` 选择访问方式并设置访问密码，再运行 `sudo systemctl restart minedeck`。默认仅限本机访问。远程管理时可先通过 SSH 转发管理端口，再用浏览器打开 `sudo minedeck url` 输出的地址。详见官网文档[《在 Linux 服务器上安装》](https://minedeck.cn/docs/getting-started/linux-install/)。

### 新建服务器与联机

1. **服务器创建与启动**：点击「新建服务器」，选择服务端核心、Minecraft 版本与构建号，阅读并同意 Minecraft EULA 后点击「创建服务器」。待 Java 与服务端部署完成，点击「启动」，控制台输出 `Done (...)!` 即表示服务器已就绪。
2. **玩家联机**：同一局域网内可通过 `主机局域网 IP:端口` 直连。Linux 云服务器有公网地址时，放行游戏端口后可将「联机」页的「直连」地址发给玩家。需要穿透时，在创建向导末步或「联机」页配置隧道，开启「跟随服务器启动」后分享隧道的公网地址。

- **AI 伙伴客户端模组**：若服务器启用了 AI 伙伴，玩家需从同一发布页下载对应版本的伙伴模组 `.jar`（NeoForge 1.21.1 或 Forge 1.20.1）并放入客户端 `mods` 目录。
- **独立启动脚本**：每台服务器的文件夹中均有独立启动脚本，Windows 版为 `run.bat`，Linux 版为 `run.sh`。Windows 版如需无窗口运行，可执行 `MineDeck.exe -nogui` 并将标准错误输出重定向至文件，以获取监听地址（默认端口 `27333`）与访问令牌。

### 升级与卸载

- **Windows 版**：请先停止所有服务器，再到「设置 → 关于与其他」（v3.2.x 及更早版本为「设置 → 更新与关于」）检查更新。从 v2.6.1 及更早版本（原名 `AutoMCHUB.exe`）升级需手动将新版 `MineDeck.exe` 放入原目录。卸载时请先关闭开机自启，再删除程序所在目录与 `%LocalAppData%\MineDeck`。
- **Linux 版**：可在管理页「设置 → 关于与其他」更新，或解压新版压缩包后重新运行 `sudo bash install.sh`。只读安装只能用 `sudo bash install.sh --readonly-bin` 更新。运行 `sudo bash install.sh --uninstall` 卸载时会保留服务器、备份与设置。

## 系统要求与注意事项

- **操作系统**：MineDeck 支持 Windows 10 / 11（64 位）及使用 systemd 的 Debian / Ubuntu（`amd64` / `arm64`）。音乐共享仅限 Windows 版，Windows 11 支持按进程采集音频，Windows 10 仅支持采集整机声音。
- **运行环境**：无需预装 Java；Windows 版窗口基于 Microsoft Edge WebView2，系统未安装 WebView2 时自动回退至默认浏览器打开管理页面。
- **界面语言**：目前仅提供简体中文界面。
- **网络与凭据**：下载服务端与 Java 需联网。自动下载 CurseForge 整合包内模组需自备 CurseForge API Key。内置 AI 功能需自备服务商 API Key 或使用本机 Ollama，Linux 版默认禁止使用本机 AI 服务地址。
- **备份与运行时**：常规备份仅包含世界存档。即使从整服压缩包还原，也只替换世界，保留现有配置、名单、模组和插件。请勿删除存放便携 Java 与 `frpc` 的 `runtimes` 目录。Windows 首次开服若弹出防火墙提示，请允许访问以保障局域网连接。

## 文档与反馈

- **文档入口**：安装引导、排错手册与常见问题请参阅 [官网文档中心](https://minedeck.cn/docs/)；仓库内参考文档包括 [功能清单](docs/功能清单.md)、[地图导入说明](docs/使用指南/地图导入-使用说明.md)、[交接包接收指南](docs/使用指南/接收者上手指南.md)、[本地 HTTP API](docs/设计与参考/API.md) 及 [各版本发布说明](docs/releases/)。
- **问题反馈**：可在「设置 → 关于与其他 → 反馈问题」中核对并提交反馈。程序内提交故障报告与问题反馈均无需 GitHub 账号。也可通过 [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues) 提交缺陷报告与功能建议。请勿在公开内容中粘贴 API Key、MCP 令牌、穿透凭据或 CurseForge Key。
- **OpenFrp 致谢与声明**：OpenFrp 相关能力基于 [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC) 实现；此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持。

### 从源码构建

在 Windows 上从源码构建需 Go 1.25 或更高版本（界面字体子集与图标资源已随仓库提供，无需额外前端构建工具）。因程序默认以可执行文件所在目录作为数据目录，请勿在源码目录内直接运行或执行 `go run`，应在仓库根目录编译至外部目录后运行：

```powershell
$env:GOPROXY = 'https://goproxy.cn,direct'
go build -trimpath -ldflags="-s -w -H windowsgui" -o ..\MineDeck-build\MineDeck.exe ./cmd/minedeck
```

本地调试可运行 [tools/dev/编译并启动.bat](tools/dev/编译并启动.bat)，将带控制台日志的开发版本输出至并排的 `MineDeck-dev` 目录并启动。修改界面文案或图标资源时，请分别参考 [tools/fonts/README.md](tools/fonts/README.md) 与 [design-system/MASTER.md](design-system/MASTER.md)。

## 许可证

主程序自 v3.2.5 起以 [GNU AGPL-3.0](LICENSE)（仅限第 3 版，`AGPL-3.0-only`）授权：允许自由使用、修改与再分发；分发修改版本或通过网络向他人提供修改版本服务时，须按相同许可证公开完整源码。v3.2.4 及以前发布的版本仍适用 MIT 许可证，原文保留于 [docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt)。

伙伴模组（`companion/`，第三方说明见 [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)）与语音桥接模组（`bridge/voicechat/`）目前仍采用 MIT 许可证。

界面内嵌的 Geist、Geist Mono、Noto Sans SC 字体子集遵循 [SIL Open Font License 1.1](https://openfontlicense.org/)，许可原文见 [`internal/web/ui/fonts/`](internal/web/ui/fonts/)，子集生成方式见 [tools/fonts/README.md](tools/fonts/README.md)。
