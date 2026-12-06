[简体中文](README.md) | English

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck icon">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">A local server deployment and management tool for Minecraft: Java Edition on Windows</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="Latest stable release" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="GitHub Releases downloads" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

MineDeck is a local server deployment and management utility for Minecraft: Java Edition on Windows. Distributed as a single portable executable, `MineDeck.exe` (current stable release v3.3.1, approximately 23 MB), it automatically provisions Java runtimes and server software, imports modpacks and existing worlds, manages NAT traversal tunnels, and provides optional bring-your-own-key AI assistance and host audio streaming. The application interface is currently in Simplified Chinese only; key on-screen labels are given in parentheses below.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck server list interface"></p>

## Key Features

- **Server Cores and Versions**: Supports 12 server types—Vanilla, Paper, Purpur, Leaves, Folia, Fabric, Forge, NeoForge, Mohist, Taiyitist (formerly Banner), Velocity, and Waterfall—covering Minecraft 1.12.2 up to the latest official release (including 26.x).
- **Runtime and Download Management**: Detects compatible local Java installations or downloads isolated runtimes (Java 8 / 16 / 17 / 21 / 25) per game version without modifying system environment variables; prioritizes mainland China mirrors (BMCLAPI, Tsinghua TUNA) with automatic fallback to official sources and checksum verification.
- **Modpack Import and Server Migration**: Imports Modrinth (`.mrpack`), CurseForge (`.zip`), and prebuilt server archives directly; supports creating servers from or replacing worlds with existing map saves, adopting existing local server directories, and transferring instances across machines via `.mdpack` handover archives.
- **Routine Operations and Safeguards**: Provides a real-time color-coded console (with filtering, Tab completion, and UTF-8 / GBK encoding toggle), structured `server.properties` visual editing, player and whitelist management, a mod/plugin staging list with automatic dependency resolution, online world backups, scheduled tasks, crash backoff restarts, and system tray operation.
- **Tunnels and Remote Management**: Integrates OpenFrp, SakuraFrp (樱花穿透), and custom `frps` tunnel management (automatically downloading and updating `frpc`, with provider account integration and server-linked startup), alongside LAN broadcast, password-protected LAN web access, a local HTTP API, and event webhooks.
- **Local Startup Diagnostics**: Identifies 13 common startup failure categories directly in the console (such as missing dependencies, client-only mods on the server, port conflicts, and Java version mismatches) with remediation guidance, requiring neither network access nor AI configuration.
- **Optional AI Extensions (Bring Your Own Key)**: Makes no outbound connections to AI services unless configured. Supports OpenAI-compatible and Claude protocols (with presets for DeepSeek, Qwen, Kimi, Zhipu, Xiaomi MiMo, OpenAI, Claude, and local Ollama) for log-aware troubleshooting, in-game `@AI` Q&A, AI companions (NeoForge 1.21.1 / Forge 1.20.1), and a local MCP endpoint. Sensitive paths and credentials are redacted prior to transmission, and all write actions require manual confirmation.
- **Music Sharing and Toolbox**: Streams host audio to players via Simple Voice Chat (NeoForge 1.20.5+, Forge / Mohist 1.20.1+); includes utilities for generating offline-mode skin resource packs and exporting Modrinth `.mrpack` modpacks.

| Local Console Diagnostic Banner | Optional AI Assistant and Confirmation Card |
|---|---|
| <img src="docs/images/02-console-banner.png" alt="Local diagnostic banner at the top of the console"> | <img src="docs/images/03-assistant.png" alt="AI assistant identifying a client-only mod and presenting a confirmation card"> |

## Download and Installation

Download `MineDeck.exe` from the [Official Website](https://minedeck.cn/en/) or [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) (`Latest` denotes the current stable release, v3.3.1; `Pre-release` denotes beta builds).

1. Place `MineDeck.exe` inside a dedicated empty directory. Server instances, downloaded runtimes, backups, and configuration files are stored in this directory by default; only UI preferences are stored under `%LocalAppData%\MineDeck`.
2. Run `MineDeck.exe`. Because the binary is not commercially code-signed, Windows SmartScreen may display a prompt; select "More info → Run anyway", or build the executable from source.
3. If AI companions are enabled on a server, players must download the matching companion mod `.jar` (NeoForge 1.21.1 or Forge 1.20.1) from the same release page and place it into their client `mods` directory.

In-app updates are available under Settings → About and More (`设置 → 关于与其他`, or `设置 → 更新与关于` in v3.2.x and earlier); stop all running servers before updating. Upgrading from v2.6.1 or earlier (formerly `AutoMCHUB.exe`) requires manually placing `MineDeck.exe` into the existing directory. To uninstall, disable startup-with-Windows in Settings if enabled, then delete the application directory and `%LocalAppData%\MineDeck`.

## System Requirements

- **Operating System**: Windows 10 / 11 (64-bit). Only the Windows version is officially released, and the interface is in Simplified Chinese; per-process audio capture for music sharing requires Windows 11, while Windows 10 supports full-system audio capture only.
- **Runtime Environment**: Pre-installed Java is not required. The desktop window uses Microsoft Edge WebView2 and falls back to the system default browser if WebView2 is absent.
- **Network and Optional Credentials**: Internet access is required to download server files and runtimes; automated CurseForge mod downloads require a user-supplied CurseForge API key; AI features require a user-supplied provider API key or local Ollama instance.

## Quick Start

1. Launch the application and click New Server (`新建服务器`).
2. Select the server core, Minecraft version, and build number, accept the Minecraft EULA, and submit the creation task.
3. Once the Java runtime and server files are provisioned, click Start (`启动`). The server is ready when the console outputs `Done (...)!`.
4. Players on the same LAN can connect via `host LAN IP:port`. For external players, configure a tunnel during the final wizard step or under the server's Online (`联机`) tab, enable Start with server (`跟随服务器启动`), and share the public address.

Each server directory also includes an equivalent `run.bat` launch script. For headless execution, run `MineDeck.exe -nogui` and redirect standard error to a file to obtain the listening URL (default port `27333`) and access token.

## Documentation and Support

- **Operational Notes**: Standard backups archive world directories only and exclude mods, plugins, and configuration files; do not delete the `runtimes` directory containing downloaded Java runtimes and tunnel clients; allow access if prompted by Windows Firewall on first launch so LAN connections function properly.
- **Documentation**: For FAQs, data migration, and detailed guides, refer to the [Documentation Center](https://minedeck.cn/en/docs/). Repository references (in Chinese) include the [Feature Specification](docs/功能清单.md), [Map Import Guide](docs/使用指南/地图导入-使用说明.md), [Handover Receiver Guide](docs/使用指南/接收者上手指南.md), [Local HTTP API Reference](docs/设计与参考/API.md), and [Release Notes](docs/releases/).
- **Feedback and Attribution**: Report defects and feature requests via [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues); never include API keys, MCP tokens, tunnel credentials, or CurseForge keys in public issues. OpenFrp integration uses the [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC); this is a community-developed project, and OpenFrp provides official support for node issues only (`此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持`).

## Contributing and Building

Building from source on Windows requires Go 1.25 or later (subsetted fonts and icon resources are committed to the repository, requiring no external asset tools). Because MineDeck uses the executable's directory as its data root, do not run the binary or execute `go run` inside the source tree; build into an external directory from the repository root:

```powershell
$env:GOPROXY = 'https://goproxy.cn,direct'
go build -trimpath -ldflags="-s -w -H windowsgui" -o ..\MineDeck-build\MineDeck.exe ./cmd/minedeck
```

For local development with console logging, run [tools/dev/编译并启动.bat](tools/dev/编译并启动.bat), which builds and launches into a sibling `MineDeck-dev` directory. If modifying UI strings or `assets/icon.ico`, see [tools/fonts/README.md](tools/fonts/README.md) and [design-system/MASTER.md](design-system/MASTER.md) (in Chinese).

## License

Starting with v3.2.5, the main application is licensed under the [GNU AGPL-3.0](LICENSE) (version 3 only, `AGPL-3.0-only`): you may freely use, modify, and redistribute the software, provided that any distributed modified version—or modified version offered to others over a network—makes its complete source code available under the same license. Releases up to and including v3.2.4 remain under the MIT License; see [docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt).

The companion mod (`companion/`, third-party notices in [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)) and the voice-chat bridge mod (`bridge/voicechat/`) currently remain under the MIT License.

The embedded Geist, Geist Mono, and Noto Sans SC font subsets are licensed under the [SIL Open Font License 1.1](https://openfontlicense.org/), with license texts in [`internal/web/ui/fonts/`](internal/web/ui/fonts/) and build details in [tools/fonts/README.md](tools/fonts/README.md).
