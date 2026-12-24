---
title: System Requirements & Known Limits
description: Windows and Linux runtime requirements, functional boundaries, download mirror limits, and areas undergoing wider real-world testing.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["requirements", "limits", "Windows", "Linux", "WebView2", "mirrors", "backups", "updates", "DPAPI"]
updated: 2026-12-24
aliases: []
draft: false
---

Stable releases of MineDeck include a 64-bit Windows app and a headless Linux build. The functional limits below describe the Windows app. For Linux setup and differences, see [Install on a Linux Server](./linux-install.md).

## Environment requirements {#requirements}

| Item | Requirement & behavior |
| --- | --- |
| **Operating system** | The Windows app requires **64-bit Windows 10 or 11**. The headless Linux build supports **Debian** and **Ubuntu** with systemd (`amd64`, `arm64`). RHEL-family distributions with SELinux are unsupported. No macOS build is available. |
| **Interface language** | Simplified Chinese. |
| **Management interface** | The Windows app uses the built-in **WebView2** runtime and falls back to the default browser if it is missing. The Linux build runs in the background as a systemd service and is managed in a browser. |
| **Java runtime** | No manual installation is needed. At startup, MineDeck scans `JAVA_HOME`, `PATH`, and common install folders. On Windows it also checks the Registry. Missing runtimes are downloaded into `runtimes/` in the data folder without changing system environment variables. |
| **Folder placement** | Keep the portable Windows executable in a dedicated folder with an ASCII-only path. The Linux installer creates the data folder. On both systems, allow enough disk space for server software, world saves, and backups. |

> [!WARNING]
> **Mohist** and **Taiyitist** (formerly Banner) hybrid cores reject server folders whose absolute path contains Chinese or other non-ASCII characters during creation and adoption. Avoid placing `MineDeck.exe` on Desktop or inside nested folders with spaces or special characters.

## Functional limits {#limits}

- **Download mirror differences**: Mojang vanilla servers and Fabric support the China mirror (`BMCLAPI`). **Paper, Purpur, Leaves, Folia, Mohist, Taiyitist (formerly Banner), Velocity, and Waterfall have no domestic mirror** and connect directly to upstream APIs; Forge and NeoForge installers still require upstream checks even when mirrors are active.
- **Backups exclude mods, plugins, and configs**: World backups archive the world save folder only. To package mods, plugins, configs, and saves together, use [Adopt Existing Servers and Handover Packs](../server-setup/adopt-and-handover.md).
- **Servers stop for updates**: Applying an in-app update under **「设置 → 关于与其他」** (Settings → About & Others) requires all running servers to stop first; MineDeck asks before saving the worlds and stopping them.
- **Port avoidance scope**: Server creation and port edits skip ports claimed by other MineDeck servers and currently listening sockets, but cannot detect TCP port ranges reserved by Windows Hyper-V, WSL2, or Docker Desktop during form entry (those fail during the pre-launch bind probe).
- **Windows 10 vs. Windows 11 music sharing**: Per-process audio capture (excluding the game itself to prevent echo) requires Windows 11; Windows 10 2004 or newer supports system-wide loopback only and captures game audio alongside other playback (prompts for confirmation before first use).
- **Phone remote admin boundaries**: LAN clients accessing the panel with the access password can start/stop servers, run console commands, manage or upload mods, and create/restore backups. Changing storage folders, adding local `java.exe` paths, adopting local server folders, changing AI or MCP settings, and saving Toolbox outputs locally remain restricted to host requests.
- **Mod configuration editing**: The Mods / Plugins tab handles enable, disable, and delete actions, without a visual form editor for `.toml` or `.yml` config files. Starting with `v3.5.0`, you can edit text files directly on the **「文件」** (Files) tab. You can also open the folder to edit them manually or review and confirm changes proposed by the AI Assistant or MCP tools.
- **Proxy core omissions**: **Velocity** and **Waterfall** have no `eula.txt` or `server.properties`, omit **「玩家」** (Players), **「世界与备份」** (World & Backups), and **「扩展」** (Extensions), and skip the pre-launch game port bind check.

## Scenarios awaiting wider real-world testing {#untested-notes}

These capabilities pass automated or simulated testing while broader real-world validation continues:

- **OpenFrp / SakuraFrp platform accounts**: Live account connection, tunnel creation/import, and OpenFrp UDP voice tunnel compatibility across live provider nodes.
- **Multi-player live sessions**: Long-session **AI Companions** and **Music Sharing** with multiple players connected, plus **In-Game AI** dual-account `/私` privacy and newer server builds.
- **Third-party launchers & mobile browsers**: Toolbox offline skin packs and `.mrpack` exports across varied launchers, and Phone & LAN Remote edge cases on iPhone Safari.
- **External MCP clients**: Testing has covered connecting Codex and using **「添加」** (Add) with Cursor on Windows. The Add action in VS Code, Trae, and Cherry Studio still needs testing, as does the Claude Desktop configuration.
- **OneDrive cloud-synced folders & hard links**: Compatibility logic for OneDrive Files On-Demand folders has not been verified on a live OneDrive drive, and cloud-synced files may still be flagged as links in select checks.

Report issues encountered during use on the [Feedback](/feedback/) page.
