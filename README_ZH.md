[English](README.md) | 简体中文 | [日本語](README_JA.md) | [한국어](README_KO.md) | [Deutsch](README_DE.md) | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck 图标">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">单文件免安装、零前置依赖的 Minecraft: Java Edition 开服与管理工具</p>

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

MineDeck 是面向 Windows 的 Minecraft: Java Edition 本地开服与服务端管理工具。主程序为单个免安装可执行文件 `MineDeck.exe`，自动准备 Java 运行时与服务端核心，支持整合包与地图导入、内网穿透、本地启动故障诊断，并提供可选的自备密钥 AI 辅助与主机音乐共享功能。

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck 服务器列表界面"></p>

## 为什么选择 MineDeck

- **单文件免安装，零前置依赖**：无需安装器，也无需预先安装 Java。将 `MineDeck.exe` 放入独立空目录即可运行，服务端、便携运行时、备份与配置自包含于程序目录，不修改系统环境变量。
- **自动准备 Java 与多核心**：自动识别本机可用 Java 或按需下载独立运行时（Java 8 / 11 / 16 / 17 / 21 / 25），覆盖 12 种服务端核心与 Minecraft 1.12.2 至最新正式版（含 26.x），全程校验文件完整性。
- **整合包、地图与 `.mdpack` 跨机迁移**：支持 Modrinth、CurseForge 与现成服务端包导入、以既有地图开服、接管本地服务端目录，以及通过 `.mdpack` 交接包跨设备迁移实例。
- **不依赖 AI 的本地排错**：控制台内置 13 类常见启动报错识别规则，无需联网或配置 AI 即可定位原因并给出修复步骤；AI 能力完全可选且自备 API Key。

## 核心功能

### 核心与运行时

覆盖主流服务端核心与便携 Java 运行时，开服无需手动配环境。

- **12 种服务端核心**：支持 Vanilla、Paper、Purpur、Leaves、Folia、Fabric、NeoForge、Forge、Mohist、Taiyitist（原 Banner）、Velocity、Waterfall，覆盖 Minecraft 1.12.2 至最新正式版（含 26.x），另支持按原样接管自定义服务端。
- **便携 Java 管理**：自动识别本机可用 Java，或按版本下载独立 Java 8 / 11 / 16 / 17 / 21 / 25，不改动系统环境变量。
- **多线路测速与切换**：核心与 Java、模组与插件、软件更新三条线路独立配置；自动模式下下载核心、模组与更新前会测试国内镜像与官方源速度并择优下载，下载持续过慢或失败时自动切换，支持断点续传与完整性校验，亦可切换为仅官方源。
- **核心修复**：服务端核心文件缺失或损坏时支持一键重新安装核心，不影响已有世界与配置。

### 整合包、世界与迁移

支持多种外部整合包、地图与已有服务器导入，以及跨机迁移。

- **整合包与服务端包导入**：直接导入 Modrinth、CurseForge 与现成服务端压缩包，兼容仅带启动脚本但声明了加载器信息的服务端包。
- **地图开服与换图**：以既有世界存档新建服务器或替换运行中的世界，被替换的旧世界自动保留为恢复点。
- **接管本地服务器**：支持复制或原地接管已有服务端目录，并可识别 MCDReforged 目录结构。
- **跨机交接迁移**：通过 `.mdpack` 交接包导出与导入已停止的服务器实例，方便在不同设备间续服。

### 日常运维与守护

集控制台、配置编辑、模组管理、备份与守护于一体。

- **控制台与配置编辑**：提供实时着色控制台（支持过滤、Tab 补全与日志导出）、`server.properties` 可视化编辑，以及 Velocity、Waterfall 代理端配置直接编辑。
- **玩家、模组与插件管理**：支持在线玩家操作、白名单/OP/封禁管理，以及内置 Modrinth 待装清单（自动核查必装前置，支持本地添加 `.jar`）。
- **备份与定时任务**：支持世界在线备份，以及按天或按间隔执行的分组定时任务，定时备份独立计算保留份数。
- **无人值守守护**：支持崩溃退避重启、随 MineDeck 自动启动与系统托盘驻留。

### 联机穿透与远程管理

打通局域网与公网联机，并支持远程管理与自动化集成。

- **内置内网穿透**：集成 OpenFrp、樱花穿透及自定义 `frps` 管理，自动准备并按需更新 `frpc`，支持平台账户绑定与随服启停。
- **一键开启远程语音**：为支持的模组服与插件服自动安装 Simple Voice Chat 并配置联动 UDP 语音隧道。
- **局域网发现与远程面板**：支持局域网服务器广播，以及密码保护的局域网网页管理。
- **自动化接口**：提供本地 HTTP API 与事件 Webhook，便于接入外部脚本与工具。

### 本地排错与可选 BYOK AI

内置离线启动故障诊断，AI 能力完全可选且自备密钥。

- **本地启动故障诊断**：无需联网或配置 AI，控制台直接识别 13 类常见启动故障并给出修复建议。
- **默认零连接与多协议支持**：未配置时不发起任何对外 AI 连接；支持 OpenAI 兼容与 Claude 协议，内置 DeepSeek、通义千问、Kimi、智谱、小米 MiMo、OpenAI、Claude、本机 Ollama 共 8 个预设，并支持自定义地址。
- **AI 助手与游戏内扩展**：提供支持文件与图片附件的右侧 AI 助手抽屉、游戏内 `@AI` 问答、AI 伙伴（NeoForge 1.21.1 / Forge 1.20.1）与本机 MCP 接口。
- **隐私与安全约束**：发送前自动脱敏本机路径与凭据，所有写操作均须人工确认后执行。

### 音乐共享与工具箱

提供主机音频广播与三项常用打包工具。

- **主机音乐共享**：经 Simple Voice Chat 将主机音频广播至服务器（支持 NeoForge 1.20.5+、Forge / Mohist 1.20.1+）。
- **整合包转服务端包**：自动禁用仅客户端模组并将客户端整合包转换为服务端包，支持可选开服验证。
- **皮肤包与整合包导出**：提供离线模式皮肤资源包生成与 Modrinth `.mrpack` 整合包导出。

| 控制台本地故障诊断横幅 | 可选 AI 助手与写操作确认卡片 |
|---|---|
| <img src="docs/images/02-console-banner.png" alt="控制台顶部的本地故障诊断横幅"> | <img src="docs/images/03-assistant.png" alt="AI 助手读取 server.properties 后给出写操作确认卡片"> |

完整功能清单与细节说明请参阅 [功能清单](docs/功能清单.md) 与 [官网文档中心](https://minedeck.cn/docs/)。

## 测试版预览

[GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) 上标记为 `Pre-release` 的 v3.5.0 测试版系列正在预览多项尚未进入正式版的新能力，包括可作为 systemd 服务部署在 Debian / Ubuntu（`amd64` / `arm64`）上并经浏览器管理的 Linux 无界面版、服务器详情页的内置文件管理、Windows 窗口版的「云服务器」管理（通过网址加访问密码，或 SSH 通道直接管理远端 Linux 版 MineDeck）、适配手机浏览器的窄屏界面、重做的 AI 功能（支持多家 AI 服务商，新的 AI 设置与 AI 助手，外部 AI 工具一键添加）、程序内的匿名故障报告与问题反馈，以及介绍常用服务端模组、插件、专题和开服教程的「资讯」页。上述能力仅面向测试版试用，试用前请先备份整个 MineDeck 目录。

## 快速开始与安装

前往 [官方网站](https://minedeck.cn) 或 [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) 下载标记为 `Latest` 的正式版 `MineDeck.exe`。

1. **放入独立空目录**：将 `MineDeck.exe` 放入单独的空文件夹。服务端实例、下载的便携运行时、备份与配置默认均存放在该目录下，仅 WebView2 界面偏好存放在 `%LocalAppData%\MineDeck`。
2. **启动程序**：双击运行 `MineDeck.exe`。由于程序未附带商业代码签名，若触发 Windows SmartScreen 提示，可选择「更多信息 → 仍要运行」或从公开源码自行编译；首次引导或「设置 → 存储位置」中亦支持一键将程序与 `frpc` 目录加入 Windows 安全中心排除项以减少误报。
3. **新建并启动服务器**：点击「新建服务器」，选择服务端核心、Minecraft 版本与构建号，阅读并勾选同意 Minecraft EULA 后提交创建。待 Java 与服务端部署完成，点击「启动」，控制台输出 `Done (...)!` 即表示服务器已就绪。
4. **邀请玩家联机**：同一局域网内可通过 `主机局域网 IP:端口` 直连；跨网络联机可在创建向导末步或服务器详情页「联机」标签中配置穿透隧道，开启「跟随服务器启动」后将公网地址发给玩家。

- **AI 伙伴客户端模组**：若服务器启用了 AI 伙伴，玩家需从同一发布页下载对应版本的伙伴模组 `.jar`（NeoForge 1.21.1 或 Forge 1.20.1）并放入客户端 `mods` 目录。
- **无窗口运行与独立启动脚本**：每台服务器目录下均会生成等效的 `run.bat` 启动脚本；如需无窗口后台运行，可执行 `MineDeck.exe -nogui` 并将标准错误输出重定向至文件，以获取监听地址（默认端口 `27333`）与访问令牌。
- **升级与卸载**：在「设置 → 关于与其他」（v3.2.x 及更早版本为「设置 → 更新与关于」）中检查并执行更新，更新前请先停止所有运行中的服务器；从 v2.6.1 及更早版本（原名 `AutoMCHUB.exe`）升级需手动将新版 `MineDeck.exe` 放入原目录。卸载时请先在设置中关闭开机自启，再删除程序所在目录与 `%LocalAppData%\MineDeck`。

## 系统要求与注意事项

- **操作系统**：Windows 10 / 11（64 位）。正式版目前仅发布 Windows 版本；音乐共享按进程独立采集音频需 Windows 11，Windows 10 仅支持采集整机声音。
- **运行环境**：无需预装 Java；桌面窗口基于 Microsoft Edge WebView2，系统未安装 WebView2 时自动回退至默认浏览器打开管理页面。
- **界面语言**：目前仅提供简体中文界面。
- **网络与按需外部凭据**：下载服务端与运行时需联网；自动下载 CurseForge 整合包内模组需自备 CurseForge API Key；启用 AI 功能需自备对应服务商 API Key 或本机 Ollama。
- **注意事项**：常规备份仅包含世界存档，不含模组、插件与配置文件；请勿删除存放下载版 Java 与 `frpc` 的 `runtimes` 目录；首次开服若弹出 Windows 防火墙提示，请允许访问以保障局域网连接。

## 文档与反馈

- **文档入口**：安装引导、排错手册与常见问题请参阅 [官网文档中心](https://minedeck.cn/docs/)；仓库内参考文档包括 [功能清单](docs/功能清单.md)、[地图导入说明](docs/使用指南/地图导入-使用说明.md)、[交接包接收指南](docs/使用指南/接收者上手指南.md)、[本地 HTTP API](docs/设计与参考/API.md) 及 [各版本发布说明](docs/releases/)。
- **问题反馈**：缺陷报告与功能建议请提交至 [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues)。请勿在公开内容中粘贴 API Key、MCP 令牌、穿透凭据或 CurseForge Key。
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
