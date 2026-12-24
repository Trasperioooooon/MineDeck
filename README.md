English | [简体中文](README_ZH.md) | [日本語](README_JA.md) | [한국어](README_KO.md) | [Deutsch](README_DE.md) | [Français](README_FR.md)

<p align="center">
  <img src="internal/web/ui/img/logo-144.png" width="96" alt="MineDeck logo">
</p>

<h1 align="center">MineDeck</h1>

<p align="center">A portable, single-file Minecraft: Java Edition server deployment and management tool with zero prerequisites</p>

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

MineDeck is a local server deployment and management tool for Minecraft: Java Edition on Windows. Distributed as a single portable executable (`MineDeck.exe`), it handles Java runtime provisioning, server core installation, modpack and world imports, NAT traversal tunnels, offline startup diagnostics, optional bring-your-own-key AI assistance, and host audio streaming.

> **UI Language Note**: The application interface is currently available in **Simplified Chinese only**. Key on-screen labels below include the original Chinese text in parentheses for reference.

<p align="center"><img src="docs/images/01-servers.png" width="860" alt="MineDeck server list overview"></p>

## Why MineDeck

- **Single portable executable, zero prerequisites**: No installer and no pre-installed Java required. Drop `MineDeck.exe` into an empty folder and run; instances, portable runtimes, backups, and settings stay self-contained without altering system environment variables.
- **Automated Java and server core provisioning**: Uses suitable local Java installations or downloads isolated runtimes (Java 8 / 11 / 16 / 17 / 21 / 25), covering 12 server cores from Minecraft 1.12.2 to the latest official release (including 26.x) with checksum verification.
- **Modpack import, map setup, and `.mdpack` handover**: Import Modrinth, CurseForge, and prebuilt server packs, launch servers from existing worlds, adopt local server folders, or package an instance into a `.mdpack` archive for another PC.
- **Offline startup diagnostics before AI**: Built-in console analysis identifies 13 common startup failure categories with actionable fixes without internet access or AI configuration. AI features are strictly optional and bring-your-own-key.

## Features

### Server Cores and Runtimes

Automated setup for mainstream server software and isolated Java runtimes.

- **12 server cores**: Vanilla, Paper, Purpur, Leaves, Folia, Fabric, NeoForge, Forge, Mohist, Taiyitist (formerly Banner), Velocity, and Waterfall, covering Minecraft 1.12.2 to the latest official release (including 26.x), plus an as-is mode for adopting custom servers.
- **Isolated Java management**: Detects compatible local Java or downloads portable Java 8 / 11 / 16 / 17 / 21 / 25 without modifying system environment variables.
- **Adaptive multi-source downloads**: Separate routes for cores/Java, mods/plugins, and app updates; auto mode benchmarks candidate sources—including mainland China mirrors and official endpoints—before downloading cores, mods, and updates, switches automatically when a route stalls or fails, and supports resumable checksum-verified transfers as well as an official-only mode.
- **Core repair**: One-click core reinstallation when server files are missing or damaged, leaving worlds and settings intact.

### Modpacks, Worlds, and Migration

Bring in modpacks, maps, or existing servers and transfer instances across machines.

- **Modpack and server pack import**: Direct import for Modrinth, CurseForge, and prebuilt server archives, including script-only packs that declare loader metadata.
- **World import and swapping**: Start a new server from an existing world save or swap an active world while keeping the previous world as a restore point.
- **Adopt existing servers**: Import local server folders by copy or in-place, with automatic detection of MCDReforged directory layouts.
- **Cross-machine handover**: Export and import `.mdpack` handover archives to move stopped servers between MineDeck installations.

### Daily Operations and Safeguards

Day-to-day server administration, backups, and unattended recovery in one window.

- **Console and configuration**: Live color-coded console with filtering, Tab completion, and log export; visual `server.properties` editor and direct proxy config editing for Velocity and Waterfall.
- **Players, mods, and plugins**: Online player controls, whitelist/OP/ban management, and a Modrinth staging list with automatic dependency checks and local `.jar` upload.
- **Backups and schedules**: Online world backups plus daily or interval scheduled tasks organized in folders with independent scheduled backup retention.
- **Unattended safeguards**: Crash backoff restarts, auto-start with MineDeck, and system tray operation.

### Tunnels and Remote Management

Connect friends across LAN or the internet and manage instances remotely.

- **Built-in NAT traversal**: Integrated OpenFrp, SakuraFrp, and custom `frps` management with automatic `frpc` setup, provider account binding, and server-linked auto-start.
- **One-click remote voice**: Installs Simple Voice Chat and configures a linked UDP voice tunnel for supported mod and plugin servers.
- **LAN discovery and web access**: Automatic LAN server broadcast alongside password-protected LAN web management.
- **Automation interfaces**: Local HTTP API and event webhooks for external tools and scripts.

### Local Diagnostics and Optional BYOK AI

Offline startup failure detection out of the box, with strictly optional bring-your-own-key AI.

- **Offline startup diagnostics**: Identifies 13 common startup failure categories directly in the console with remediation steps, requiring neither internet access nor AI.
- **Zero-connection default**: Makes no outbound AI connections unless configured; supports OpenAI-compatible and Claude protocols with 8 built-in presets (DeepSeek, Qwen, Kimi, Zhipu, Xiaomi MiMo, OpenAI, Claude, and local Ollama) plus custom endpoints.
- **AI assistant and in-game tools**: Log-aware assistant drawer with file and image attachments, in-game `@AI` Q&A, AI companions (NeoForge 1.21.1 / Forge 1.20.1), and a local MCP server.
- **Safety guardrails**: Redacts local paths and credentials before sending, and requires manual confirmation for every write action.

### Music Sharing and Toolbox

Host audio broadcasting alongside standalone packaging utilities.

- **Host music sharing**: Streams host audio to players via Simple Voice Chat on supported servers (NeoForge 1.20.5+, Forge / Mohist 1.20.1+).
- **Modpack-to-server-pack converter**: Converts client modpacks into server packs by disabling client-only mods, with optional test-launch verification.
- **Resource and modpack utilities**: Generates offline-mode skin resource packs and exports Modrinth `.mrpack` modpacks.

| Local Console Diagnostic Banner | Optional AI Assistant and Confirmation Card |
|---|---|
| <img src="docs/images/02-console-banner.png" alt="Local diagnostic banner at the top of the console"> | <img src="docs/images/03-assistant.png" alt="AI assistant reading server.properties and presenting a write confirmation card"> |

For the complete feature breakdown and details, see the [Feature Specification](docs/功能清单.md) (in Chinese) and the [Documentation Center](https://minedeck.cn/en/docs/).

## Beta Preview

Pre-release builds (`v3.5.0-beta.x`) on [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases) preview upcoming capabilities that are not yet part of the stable release: a headless Linux daemon (`amd64` / `arm64` systemd service managed via browser), an in-app server file manager, Windows-side Cloud Servers (`云服务器`) management for connecting to remote Linux MineDeck instances via URL + access password or an SSH tunnel, a narrow-screen layout for phone browsers, a reworked AI foundation (multiple AI providers, redesigned AI settings and AI Assistant, one-click setup for external AI tools), in-app anonymous fault reports and feedback, and a News page with curated introductions to server-side mods and plugins, themed picks, and links to hosting guides. These builds are intended for testing; back up your MineDeck directory before trying them.

## Quick Start and Installation

Download `MineDeck.exe` (marked `Latest` for the stable release) from the [Official Website](https://minedeck.cn/en/) or [GitHub Releases](https://github.com/Trasperioooooon/MineDeck/releases).

1. **Place in a dedicated folder**: Put `MineDeck.exe` in an empty directory. Server instances, portable Java runtimes, backups, and configs are stored there by default; only WebView2 UI preferences are stored under `%LocalAppData%\MineDeck`.
2. **Launch `MineDeck.exe`**: Because the binary is not commercially code-signed, Windows SmartScreen may show a warning; choose **More info → Run anyway** or build from source. During first-run setup (or later in **Settings → Storage** (`设置 → 存储位置`)), you can also add `MineDeck.exe` and `frpc` folders to Windows Defender exclusions to reduce false positives.
3. **Create and start a server**: Click **New Server** (`新建服务器`), choose a server core, Minecraft version, and build, accept the Minecraft EULA, and submit. Once Java and the server core finish deploying, click **Start** (`启动`). When the console prints `Done (...)!`, the server is ready.
4. **Connect players**: Players on the same LAN can join via `host-LAN-IP:port`. For remote players, configure a tunnel in the final wizard step or under the server's **Online** (`联机`) tab, enable **Start with server** (`跟随服务器启动`), and share the public address.

- **AI companion client mod**: If you enable AI companions on a server, players must download the matching companion mod `.jar` (NeoForge 1.21.1 or Forge 1.20.1) from the same GitHub Release and place it in their client `mods` folder.
- **Headless mode and standalone scripts**: Each server directory contains an equivalent `run.bat` script. To run MineDeck without a desktop window, execute `MineDeck.exe -nogui` and redirect stderr to a file to obtain the listening URL (default port `27333`) and access token.
- **Upgrading and uninstalling**: Check for updates in **Settings → About and More** (`设置 → 关于与其他`; `设置 → 更新与关于` in v3.2.x and earlier) and stop all running servers before updating. Upgrading from v2.6.1 or earlier (formerly `AutoMCHUB.exe`) requires manually placing `MineDeck.exe` into the existing directory. To uninstall, disable launch-at-startup in Settings if enabled, then delete the MineDeck directory and `%LocalAppData%\MineDeck`.

## System Requirements and Notes

- **Operating System**: Windows 10 / 11 (64-bit) for stable releases. Per-process audio capture for music sharing requires Windows 11; Windows 10 supports system-wide audio capture only.
- **Runtime and Window**: No pre-installed Java is required. The desktop window uses Microsoft Edge WebView2 and automatically falls back to your default browser if WebView2 is not installed.
- **Interface Language**: Simplified Chinese only.
- **Network and Optional Credentials**: Internet access is needed to download server files and Java runtimes. Automated CurseForge mod downloads require a user-supplied CurseForge API key; AI features require a user-supplied provider API key or a local Ollama instance.
- **Operational Notes**: Standard backups archive world directories only (excluding mods, plugins, and configuration files). Do not delete the `runtimes` directory containing portable Java runtimes and `frpc`. Allow Windows Firewall access when prompted on first launch so LAN players can connect.

## Documentation and Support

- **Documentation**: Visit the [Documentation Center](https://minedeck.cn/en/docs/) for setup guides, troubleshooting, and FAQs. In-repository references (in Chinese) include the [Feature Specification](docs/功能清单.md), [Map Import Guide](docs/使用指南/地图导入-使用说明.md), [Handover Receiver Guide](docs/使用指南/接收者上手指南.md), [Local HTTP API Reference](docs/设计与参考/API.md), and [Release Notes](docs/releases/).
- **Feedback**: Report bugs and feature requests via [GitHub Issues](https://github.com/Trasperioooooon/MineDeck/issues). Never post API keys, MCP tokens, tunnel credentials, or CurseForge keys in public issues.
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
