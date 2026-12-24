English | [简体中文](README_ZH.md) | [日本語](README_JA.md) | [한국어](README_KO.md) | [Deutsch](README_DE.md) | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck logo">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">Set up your Minecraft: Java Edition server, manage it, and get your friends connected, all in one app for Windows and Linux</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/Trasperioooooon/MineDeck"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/releases"><img alt="GitHub Releases downloads" src="https://img.shields.io/github/downloads/Trasperioooooon/MineDeck/total"></a>
  <a href="https://github.com/Trasperioooooon/MineDeck/stargazers"><img alt="GitHub Stars" src="https://img.shields.io/github/stars/Trasperioooooon/MineDeck"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/github/license/Trasperioooooon/MineDeck"></a>
</p>

<p align="center">
  <a href="https://github.com/Trasperioooooon/MineDeck/releases/latest">Download</a> ·
  <a href="https://minedeck.cn/en/">Website</a> ·
  <a href="https://minedeck.cn/en/docs/">Documentation</a>
</p>

MineDeck lets you create or import a server, help friends connect, make backups, and troubleshoot problems in one app. With v3.5.0, you can host Minecraft: Java Edition servers locally on Windows and Linux. The Windows version is distributed as a single portable executable (`MineDeck.exe`). The headless Linux version is managed from a browser. MineDeck automatically sets up the Java runtime and server core. It supports NAT traversal tunnels, modpack and world imports, offline startup diagnostics, and optional AI assistance with your own API key. The Windows version also supports host audio streaming.

> **UI Language Note**: The application interface is currently available in **Simplified Chinese only**. Key labels below include the Chinese text for reference.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck server list overview"></p>

## Why MineDeck

- **Single portable executable, zero prerequisites**: No installer and no pre-installed Java required. Drop `MineDeck.exe` into an empty folder and run; instances, portable runtimes, backups, and settings stay self-contained without altering system environment variables. On Debian or Ubuntu, you can install the Linux version as a systemd service and manage it from a browser without pre-installing Java.
- **Automated Java and server core provisioning**: Uses suitable local Java installations or downloads isolated runtimes (Java 8 / 11 / 16 / 17 / 21 / 25), covering 12 server cores from Minecraft 1.12.2 to the latest official release (including 26.x) with checksum verification.
- **Built-in NAT traversal**: Use OpenFrp, SakuraFrp, or your own `frps` server so friends can join even when they're on a different network.
- **Modpack import, map setup, and `.mdpack` handover**: Import Modrinth, CurseForge, and prebuilt server packs, convert full PCL or HMCL client packs into servers, launch servers from existing worlds, adopt local server folders, or package an instance into a `.mdpack` archive for another PC.
- **Offline startup diagnostics before AI**: Built-in console analysis identifies 13 common startup failure categories with actionable fixes without internet access or AI configuration. The optional AI assistant can use your own API key or a local Ollama instance.

## Features

### Server Cores and Runtimes

Automated setup for mainstream server software and isolated Java runtimes.

- **12 server cores**: Vanilla, Paper, Purpur, Leaves, Folia, Fabric, NeoForge, Forge, Mohist, Taiyitist (formerly Banner), Velocity, and Waterfall, covering Minecraft 1.12.2 to the latest official release (including 26.x), plus an as-is mode for adopting custom servers.
- **Isolated Java management**: Detects compatible local Java or downloads portable Java 8 / 11 / 16 / 17 / 21 / 25 without modifying system environment variables.
- **Adaptive multi-source downloads**: Choose download sources separately for cores and Java, for mods and plugins, and for app updates. In automatic mode, MineDeck tests the speed of available mirrors and official sources before downloading and switches if a transfer fails or stays slow. It supports resumable transfers, checksum verification, and an official-only mode.
- **Core repair**: One-click core reinstallation when server files are missing or damaged, leaving worlds and settings intact.

### Modpacks, Worlds, and Migration

Bring in modpacks, maps, or existing servers and transfer instances across machines.

- **Modpack and server pack import**: Direct import for Modrinth, CurseForge, and prebuilt server archives, including script-only packs that declare loader metadata. Import a PCL or HMCL client ZIP to start a new world or use a single-player save. By default, MineDeck disables mods it identifies as client-only. On Windows, you can also select a local game folder without changing the original files.
- **World import and swapping**: Use an existing world save to start a new server or replace the world on an existing server. MineDeck stops a running server before replacing its world and keeps the previous world as a restore point.
- **Adopt existing servers**: Import local server folders by copying them or managing them in place. MineDeck recognizes MCDReforged directory layouts. Password-based access on Linux allows only copying from the `imports` folder.
- **Cross-machine handover**: Export and import `.mdpack` handover archives to move stopped servers between MineDeck installations.

### Daily Operations and Safeguards

Manage server files, configuration, backups, and unattended recovery from the same interface.

- **Console and configuration**: Live color-coded console with filtering, Tab completion, and log export; visual `server.properties` editor and direct proxy config editing for Velocity and Waterfall.
- **Server file management**: Use the Files (`文件`) tab to edit text, upload and download files and folders, work with ZIP archives, and restore recently deleted items.
- **Players, mods, and plugins**: Online player controls, whitelist/OP/ban management, and a Modrinth staging list with automatic dependency checks and local `.jar` upload.
- **News**: Use the News (`资讯`) page to search for server-side mods, plugins, themed collections, and hosting guides. Check compatibility with each server before adding projects to its staging list.
- **Backups and schedules**: Online world backups plus daily or interval scheduled tasks organized in folders with independent scheduled backup retention.
- **Unattended operation**: Servers can start with MineDeck and restart after a crash with increasing delays. The Windows app can run in the system tray and stops servers before system shutdown, restart, or sign-out.

### Tunnels and Remote Management

Connect friends across LAN or the internet and manage instances remotely.

- **Built-in NAT traversal**: Integrated OpenFrp, SakuraFrp, and custom `frps` management with automatic `frpc` setup and updates, provider account binding, and server-linked start and stop.
- **One-click remote voice**: Installs Simple Voice Chat and configures a linked UDP voice tunnel for supported mod and plugin servers.
- **LAN discovery and web access**: Broadcast servers on the LAN and manage them through a password-protected web interface. Phones and tablets use a single-column layout on narrow screens.
- **Cloud Servers**: In the Windows desktop app, open **Settings → Cloud Servers** (`设置 → 云服务器`) and choose **URL and access password** (`网址与访问密码`) or **SSH tunnel** (`SSH 通道`) to manage MineDeck on a remote Linux server.
- **Automation interfaces**: Local HTTP API and event webhooks for external tools and scripts.

### Local Diagnostics and Optional BYOK AI

Startup diagnostics work offline. MineDeck connects to AI services only after configuration.

- **Offline startup diagnostics**: Identifies 13 common startup failure categories directly in the console with remediation steps, requiring neither internet access nor AI.
- **Fault reports**: After a server recovers, review the anonymized report in the console. MineDeck sends it only when you select **Submit** (`提交`).
- **AI settings**: **Settings → AI (optional)** (`设置 → AI（可选）`) includes Providers (`服务商`), External AI Tools (`外部 AI 工具`), and Usage and Permissions (`用量与权限`). Save multiple providers and switch without re-entering keys. The assistant, in-game AI, and companions share the active provider.
- **Protocols and presets**: MineDeck supports the OpenAI-compatible and Claude protocols, custom endpoints, and eight presets (DeepSeek, Qwen, Kimi, Zhipu, Xiaomi MiMo, OpenAI, Claude, and local Ollama).
- **AI assistant and in-game tools**: The assistant supports file and image attachments and can check results after background tasks finish. Select a server and model below the input box. In-game options include `@AI` chat and AI companions (NeoForge 1.21.1 / Forge 1.20.1).
- **External AI tools**: External tools connect through the local MCP server and use their own models. On Windows, the External AI Tools (`外部 AI 工具`) page supports one-click setup for installed copies of Grok Build (formerly Cursor), VS Code, Trae, and Cherry Studio. Other tools can use a command or a configuration snippet.
- **Privacy and confirmation**: MineDeck redacts recognized paths and credentials before sending text. Server changes proposed by the assistant or external tools require confirmation in MineDeck.

### Music Sharing and Toolbox

The toolbox includes three packaging utilities. Music sharing is available on Windows.

- **Host music sharing**: Streams host audio to players via Simple Voice Chat on supported servers (NeoForge 1.20.5+, Forge / Mohist 1.20.1+).
- **Modpack-to-server-pack converter**: Converts client modpacks into server packs by disabling client-only mods, with optional test-launch verification.
- **Resource and modpack utilities**: Generates offline-mode skin resource packs and exports Modrinth `.mrpack` modpacks.

| Local Console Diagnostic Banner | Optional AI Assistant and Confirmation Card |
|---|---|
| <img src="docs/images/02-console-banner.png" alt="Local diagnostic banner at the top of the console"> | <img src="docs/images/03-assistant.png" alt="AI assistant reading server.properties and presenting a write confirmation card"> |

For the complete feature breakdown and details, see the [Feature Specification](docs/功能清单.md) (in Chinese) and the [Documentation Center](https://minedeck.cn/en/docs/).

## Quick Start and Installation

Download the stable **v3.5.0** release for your platform from the [official website](https://minedeck.cn/en/) or [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases/latest).

### Windows

1. **Place in a dedicated folder**: Put `MineDeck.exe` in an empty directory. Server instances, portable Java runtimes, backups, and configs are stored there by default; only WebView2 UI preferences are stored under `%LocalAppData%\MineDeck`.
2. **Launch `MineDeck.exe`**: Because the binary is not commercially code-signed, Windows SmartScreen may show a warning; choose **More info → Run anyway** or build from source. During first-run setup (or later in **Settings → Storage** (`设置 → 存储位置`)), you can also add `MineDeck.exe` and the `frpc` folders to Windows Defender exclusions to reduce false positives.

### Linux

1. **Download and installation**: Download `minedeck-linux-amd64.tar.gz` or `minedeck-linux-arm64.tar.gz` for your architecture. Verify its SHA-256 checksum, extract it to a dedicated folder, and run `sudo bash install.sh` there.
2. **Initial setup and access**: Run `sudo minedeck setup` to choose an access mode and set a password, then run `sudo systemctl restart minedeck`. For remote access in the default local-only mode, forward the management port over SSH and open the address from `sudo minedeck url` in your browser. See the [Linux installation guide](https://minedeck.cn/docs/getting-started/linux-install/) (in Chinese).

### Create a Server and Connect Players

1. **Server creation and startup**: Click **New Server** (`新建服务器`), select a core, Minecraft version, and build, accept the Minecraft EULA, and click **Create Server** (`创建服务器`). Once Java and the server core are ready, click **Start** (`启动`). The console displays `Done (...)!` when the server is ready.
2. **Player connections**: LAN players can join via `host-LAN-IP:port`. On a Linux cloud server with a public address, open the game port and share the **Direct** (`直连`) address under **Online** (`联机`). For a tunnel, configure it in the final wizard step or under **Online**, enable **Start with server** (`跟随服务器启动`), and share its public address.

- **AI companion client mod**: If you enable AI companions on a server, players must download the matching companion mod `.jar` (NeoForge 1.21.1 or Forge 1.20.1) from the same GitHub Release and place it in their client `mods` folder.
- **Standalone scripts**: Each server folder contains a launch script (`run.bat` on Windows, `run.sh` on Linux). To run the Windows app without a window, use `MineDeck.exe -nogui` and redirect stderr to a file for the listening URL (default port `27333`) and access token.

### Updates and Removal

- **Windows**: Stop all servers, then check for updates in **Settings → About and More** (`设置 → 关于与其他`, called `设置 → 更新与关于` in v3.2.x and earlier). To upgrade from v2.6.1 or earlier (`AutoMCHUB.exe`), manually place `MineDeck.exe` in the existing folder. To uninstall, disable launch at startup if enabled, then delete the program folder and `%LocalAppData%\MineDeck`.
- **Linux**: Update under **Settings → About and More** (`设置 → 关于与其他`) in the web interface or rerun `sudo bash install.sh` from the new archive. For read-only installations, always use `sudo bash install.sh --readonly-bin`. Running `sudo bash install.sh --uninstall` removes MineDeck and keeps servers, backups, and settings.

## System Requirements and Notes

- **Operating system**: MineDeck supports Windows 10 / 11 (64-bit) and Debian / Ubuntu with systemd (`amd64` / `arm64`). Music sharing requires Windows. Windows 11 supports per-process audio capture and Windows 10 captures system audio only.
- **Runtime and Window**: No pre-installed Java is required. The Windows desktop app uses Microsoft Edge WebView2 and automatically falls back to your default browser if WebView2 is not installed.
- **Interface Language**: Simplified Chinese only.
- **Network and credentials**: Internet access is needed to download server files and Java. Automatic CurseForge mod downloads require a CurseForge API key. Built-in AI features use your provider key or local Ollama. Linux blocks local AI endpoints by default.
- **Backups and runtimes**: Standard backups contain only world data. Restoring even a full server archive replaces only the world, preserving settings, player lists, mods, and plugins. Keep the `runtimes` folder containing portable Java and `frpc`. On Windows, allow firewall access when prompted so LAN players can connect.

## Documentation and Support

- **Documentation**: Visit the [Documentation Center](https://minedeck.cn/en/docs/) for setup guides, troubleshooting, and FAQs. In-repository references (in Chinese) include the [Feature Specification](docs/功能清单.md), [Map Import Guide](docs/使用指南/地图导入-使用说明.md), [Handover Receiver Guide](docs/使用指南/接收者上手指南.md), [Local HTTP API Reference](docs/设计与参考/API.md), and [Release Notes](docs/releases/).
- **Feedback**: Review and submit issues in **Settings → About and More → Report an issue** (`设置 → 关于与其他 → 反馈问题`). In-app reports and feedback require no GitHub account. You can also file bugs and feature requests on [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues). Never post API keys, MCP tokens, tunnel credentials, or CurseForge keys in public issues.
- **OpenFrp Attribution**: OpenFrp integration is built on [OpenFrp OPENAPI](https://github.com/ZGIT-Network/OPENFRP-APIDOC). This is a community-developed project; OpenFrp does not provide official technical support beyond node issues (`此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持`).

### Building from Source

Building on Windows requires Go 1.25 or later (subsetted fonts and icon assets are committed to the repository). Because MineDeck uses the executable's directory as its data root, do not run the binary or execute `go run` inside the source tree; build into an external directory from the repository root:

```powershell
go build -trimpath -ldflags="-s -w -H windowsgui" -o ..\MineDeck-build\MineDeck.exe ./cmd/minedeck
```

For local debugging with console logs, run [tools/dev/编译并启动.bat](tools/dev/编译并启动.bat) to build and launch into a sibling `MineDeck-dev` directory. When modifying UI strings or icon assets, refer to [tools/fonts/README.md](tools/fonts/README.md) and [design-system/MASTER.md](design-system/MASTER.md) (in Chinese).

## License

Starting with v3.2.5, the main application is licensed under [GNU AGPL-3.0](LICENSE) (`AGPL-3.0-only`): you may freely use, modify, and redistribute it, provided that any distributed modified version—or modified version made available to others over a network—offers its complete source code under the same license. Releases up to and including v3.2.4 remain under the MIT License; see [docs/许可/MIT-v3.2.4及以前.txt](docs/许可/MIT-v3.2.4及以前.txt).

The companion mod (`companion/`, third-party notices in [companion/LICENSE-NOTICE.md](companion/LICENSE-NOTICE.md)) and the voice-chat bridge mod (`bridge/voicechat/`) remain under the MIT License.

The embedded Geist, Geist Mono, and Noto Sans SC font subsets are licensed under the [SIL Open Font License 1.1](https://openfontlicense.org/), with license texts in [`internal/web/ui/fonts/`](internal/web/ui/fonts/) and build details in [tools/fonts/README.md](tools/fonts/README.md).
