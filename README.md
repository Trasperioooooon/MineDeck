简体中文 | [English](README_EN.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck 图标">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">面向 Windows 的 Minecraft: Java Edition（我的世界 Java 版）服务端部署与管理工具</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="最新稳定版" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="GitHub Releases 累计下载" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="许可证" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

MineDeck 是运行于 Windows 平台的 Minecraft: Java Edition 本地开服与服务端管理工具。主程序为单个免安装可执行文件 `MineDeck.exe`（当前正式版 v3.3.1，体积约 23 MB），支持自动准备 Java 运行时与服务端核心、导入整合包与既有世界存档、管理内网穿透隧道，并提供可选的自带密钥 AI 辅助与主机音乐共享功能。

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck 服务器列表界面"></p>

## 主要功能

- **多核心与版本覆盖**：支持 Vanilla、Paper、Purpur、Leaves、Folia、Fabric、Forge、NeoForge、Mohist、Taiyitist（原 Banner）、Velocity、Waterfall 共 12 种核心，覆盖 Minecraft 1.12.2 至最新正式版（含 26.x）。
- **运行时与下载管理**：自动检测本机可用 Java，缺失时按游戏版本下载独立运行时（Java 8 / 16 / 17 / 21 / 25），不修改系统环境变量；下载默认优先使用国内镜像（BMCLAPI、清华 TUNA），失败自动切换官方源并校验文件完整性。
- **整合包导入与实例迁移**：支持导入 Modrinth（`.mrpack`）、CurseForge（`.zip`）整合包及现成服务端压缩包；支持以既有地图新建服务器或替换世界、接管本地服务端目录，以及通过 `.mdpack` 交接包跨设备迁移实例。
- **日常运维与守护**：提供实时着色控制台（支持过滤、Tab 补全与 UTF-8 / GBK 编码切换）、`server.properties` 分组可视化编辑、玩家与白名单管理、模组与插件待装清单（自动补齐必装前置）、世界在线备份、定时任务、崩溃退避重启及系统托盘驻留。
- **内网穿透与远程管理**：内置 OpenFrp、樱花穿透及自定义 `frps` 隧道管理（自动下载并按需更新 `frpc`，支持绑定平台账户与随服启停），提供局域网广播、密码保护的局域网远程管理、本地 HTTP API 与事件 Webhook。
- **本地启动故障诊断**：控制台内置 13 类常见启动报错识别规则（如缺失前置、客户端模组误入服务端、端口占用、Java 版本不匹配），无需联网或配置 AI 即可定位原因并给出修复提示。
- **可选 AI 扩展（自备 API Key）**：未配置时不连接任何 AI 服务；接入 OpenAI 兼容或 Claude 协议（内置 DeepSeek、通义千问、Kimi、智谱、小米 MiMo、OpenAI、Claude、本机 Ollama 预设）后，可使用排错助手、游戏内 `@AI` 问答、AI 伙伴（NeoForge 1.21.1 / Forge 1.20.1）与本机 MCP 接口。文本发送前自动脱敏路径与凭据，所有写操作均须人工确认。
- **音乐共享与实用工具**：支持经 Simple Voice Chat 将主机音频广播至服务器（支持 NeoForge 1.20.5+、Forge / Mohist 1.20.1+）；工具箱提供离线模式皮肤资源包生成与 Modrinth 整合包导出。

| 控制台本地故障诊断横幅 | 可选 AI 助手与写操作确认卡片 |
|---|---|
| <img src="docs/images/02-console-banner.png" alt="控制台顶部的本地故障诊断横幅"> | <img src="docs/images/03-assistant.png" alt="AI 助手定位客户端模组并给出写操作确认卡片"> |

## 下载和安装

可前往 [官方网站](https://minedeck.cn) 或 [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) 获取 `MineDeck.exe`（标记为 `Latest` 的为正式稳定版，当前为 v3.3.1；标记为 `Pre-release` 的为测试版）。

1. 将 `MineDeck.exe` 放入单独的空目录。服务端实例、下载的运行时、备份及配置默认均保存在该目录下，仅界面偏好存放于 `%LocalAppData%\MineDeck`。
2. 双击运行 `MineDeck.exe`。可执行文件未附带商业代码签名，若触发 Windows SmartScreen 拦截提示，可选择「更多信息 → 仍要运行」，或从公开源码自行编译。
3. 如需在服务器中启用 AI 伙伴功能，客户端需从同一发布页下载对应加载器版本（NeoForge 1.21.1 或 Forge 1.20.1）的伙伴模组 `.jar` 并放入客户端 `mods` 目录。

版本升级可在程序内「设置 → 关于与其他」（v3.2.x 及更早版本为「设置 → 更新与关于」）中检查并执行，更新前请先停止所有运行中的服务器；从 v2.6.1 及更早版本（原名 `AutoMCHUB.exe`）升级需手动将新版 `MineDeck.exe` 放入原目录。卸载时请先在设置中关闭开机自启，随后删除程序所在目录与 `%LocalAppData%\MineDeck`。

## 系统要求

- **操作系统**：Windows 10 / 11（64 位）。当前仅正式发布 Windows 版本，界面语言为简体中文；音乐共享按进程独立采集音频需 Windows 11，Windows 10 仅支持录制整机声音。
- **运行环境**：无需预装 Java；桌面窗口基于 Microsoft Edge WebView2，系统未安装 WebView2 时将自动回退至默认浏览器打开管理页面。
- **网络与外部凭据（按需）**：下载服务端与运行时需联网；自动下载 CurseForge 整合包内模组需自备 CurseForge API Key；启用 AI 功能需自备对应服务商 API Key 或本机 Ollama。

## 快速开始

1. 启动程序，点击「新建服务器」。
2. 选择服务端核心、Minecraft 版本与构建号，阅读并勾选同意 Minecraft EULA，提交创建。
3. 等待 Java 运行时与服务端核心自动部署完毕后点击「启动」，控制台输出 `Done (...)!` 即表示服务器已就绪。
4. 局域网玩家可直接通过 `主机局域网 IP:端口` 连接；跨网络联机可在创建向导末步或服务器详情页「联机」标签中配置穿透隧道，开启「跟随服务器启动」后将公网地址提供给玩家。

每台服务器目录下均会生成等效的 `run.bat` 启动脚本；如需无窗口后台运行，可执行 `MineDeck.exe -nogui` 并将标准错误输出重定向至文件，以获取监听地址（默认端口 `27333`）与访问令牌。

## 文档与反馈

- **已知限制与注意事项**：常规备份仅包含世界存档，不含模组、插件与配置文件；请勿删除存放下载版 Java 与穿透客户端的 `runtimes` 目录；首次开服若弹出 Windows 防火墙提示，请允许访问以保障局域网连接。
- **文档入口**：常见问题、数据迁移与进阶说明请参阅 [官网文档中心](https://minedeck.cn/docs/)；仓库内文档包括 [功能清单](docs/功能清单.md)、[地图导入说明](docs/使用指南/地图导入-使用说明.md)、[交接包接收指南](docs/使用指南/接收者上手指南.md)、[本地 HTTP API](docs/设计与参考/API.md) 及 [各版本发布说明](docs/releases/)。
- **问题反馈与声明**：缺陷报告与功能建议请提交至 [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues)，请勿在公开内容中粘贴 API Key、MCP 令牌、穿透凭据或 CurseForge Key。OpenFrp 相关能力基于 [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC) 实现；此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持。

## 参与和构建

在 Windows 上从源码构建需 Go 1.25 或更高版本（界面字体子集与图标资源已随仓库提供，无需额外构建工具）。因程序默认以可执行文件所在目录作为数据目录，请勿在源码目录内直接运行或执行 `go run`，应在仓库根目录编译至外部目录后运行：

```powershell
$env:GOPROXY = 'https://goproxy.cn,direct'
go build -trimpath -ldflags="-s -w -H windowsgui" -o ..\MineDeck-build\MineDeck.exe ./cmd/minedeck
```

本地调试可运行 [tools/dev/编译并启动.bat](tools/dev/编译并启动.bat)，将带控制台日志的开发版本输出至并排的 `MineDeck-dev` 目录并启动。修改界面文案或图标资源时，请分别参考 [tools/fonts/README.md](tools/fonts/README.md) 与 [design-system/MASTER.md](design-system/MASTER.md)。

## 许可证

主程序自 v3.2.5 起以 [GNU AGPL-3.0](LICENSE)（仅限第 3 版，`AGPL-3.0-only`）授权：允许自由使用、修改与再分发；分发修改版本或通过网络向他人提供修改版本服务时，须按相同许可证公开完整源码。v3.2.4 及以前发布的版本仍适用 MIT 许可证，原文保留于 [docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt)。

伙伴模组（`companion/`，第三方说明见 [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)）与语音桥接模组（`bridge/voicechat/`）目前仍采用 MIT 许可证。

界面内嵌的 Geist、Geist Mono、Noto Sans SC 字体子集遵循 [SIL Open Font License 1.1](https://openfontlicense.org/)，许可原文见 [`internal/web/ui/fonts/`](internal/web/ui/fonts/)，子集生成方式见 [tools/fonts/README.md](tools/fonts/README.md)。
