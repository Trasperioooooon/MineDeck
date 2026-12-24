---
title: System Requirements & Known Limits
description: Windows runtime requirements, functional boundaries, download mirror limits, and areas undergoing wider real-world testing.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["requirements", "limits", "Windows", "WebView2", "mirrors", "backups", "updates", "DPAPI"]
updated: 2026-12-24
aliases: []
draft: false
---

Stable MineDeck releases run on 64-bit Windows with a Simplified Chinese interface. Below are the environment requirements and functional limits of the Windows version; for the headless Linux build in beta releases, see [Install on a Linux Server](./linux-install.md).

## Environment requirements {#requirements}

| Item | Requirement & behavior |
| --- | --- |
| **Operating system** | **Windows 10 / 11 64-bit**. The headless Linux build currently ships with beta releases only; macOS builds are not provided. |
| **Desktop UI language** | Simplified Chinese. |
| **Desktop window** | Uses built-in **WebView2**; falls back to the system default browser if WebView2 is missing. |
| **Java runtime** | No manual pre-install needed. MineDeck scans the Windows Registry, `JAVA_HOME`, `PATH`, and common install folders at launch, and downloads isolated portable Java into `runtimes/` when needed without altering system environment variables. |
| **Folder placement** | Portable single `.exe`; store inside a dedicated ASCII folder with sufficient space for cores, world saves, and backups. |

> [!WARNING]
> **Mohist** and **Taiyitist** (formerly Banner) hybrid cores reject server folders whose absolute path contains Chinese or other non-ASCII characters during creation and adoption. Avoid placing `MineDeck.exe` on Desktop or inside nested folders with spaces or special characters.

## Functional limits {#limits}

- **Download mirror differences**: Mojang vanilla servers and Fabric support the China mirror (`BMCLAPI`). **Paper, Purpur, Leaves, Folia, Mohist, Taiyitist (formerly Banner), Velocity, and Waterfall have no domestic mirror** and connect directly to upstream APIs; Forge and NeoForge installers still require upstream checks even when mirrors are active.
- **Backups exclude mods, plugins, and configs**: World backups archive the world save folder only. To package mods, plugins, configs, and saves together, use [Adopt Existing Servers and Handover Packs](../server-setup/adopt-and-handover.md).
- **Servers stop for updates**: Applying an in-app update under **「设置 → 关于与其他」** (Settings → About & Others) requires all running servers to stop first; MineDeck asks before saving the worlds and stopping them.
- **Port avoidance scope**: Server creation and port edits skip ports claimed by other MineDeck servers and currently listening sockets, but cannot detect TCP port ranges reserved by Windows Hyper-V, WSL2, or Docker Desktop during form entry (those fail during the pre-launch bind probe).
- **Windows 10 vs. Windows 11 music sharing**: Per-process audio capture (excluding the game itself to prevent echo) requires Windows 11; Windows 10 2004 or newer supports system-wide loopback only and captures game audio alongside other playback (prompts for confirmation before first use).
- **Phone remote admin boundaries**: LAN clients accessing the panel with the access password can start/stop servers, run console commands, manage or upload mods, and create/restore backups. Changing storage folders, adding local `java.exe` paths, adopting local server folders, changing AI or MCP settings, and saving Toolbox outputs locally remain restricted to host requests.
- **Mod configuration editing**: The Mods / Plugins tab handles enable, disable, and delete actions, without a visual form editor for `.toml` or `.yml` config files. Open the folder to edit manually (the `v3.5.0` beta can edit text files directly on the **「文件」** / Files tab), or review and confirm proposals made by the AI Assistant or MCP tools.
- **Proxy core omissions**: **Velocity** and **Waterfall** have no `eula.txt` or `server.properties`, omit **「玩家」** (Players), **「世界与备份」** (World & Backups), and **「扩展」** (Extensions), and skip the pre-launch game port bind check.

## Scenarios awaiting wider real-world testing {#untested-notes}

These capabilities pass automated or simulated testing while broader real-world validation continues:

- **OpenFrp / SakuraFrp platform accounts**: Live account connection, tunnel creation/import, and OpenFrp UDP voice tunnel compatibility across live provider nodes.
- **Multi-player live sessions**: Long-session **AI Companions** and **Music Sharing** with multiple players connected, plus **In-Game AI** dual-account `/私` privacy and newer server builds.
- **Third-party launchers & mobile browsers**: Toolbox offline skin packs and `.mrpack` exports across varied launchers, and Phone & LAN Remote edge cases on iPhone Safari.
- **External MCP clients**: Primarily verified with Codex; configs for Claude Desktop, Cherry Studio, Cursor, and VS Code follow official schemas and await full desktop verification per client.
- **OneDrive cloud-synced folders & hard links**: Compatibility logic for OneDrive Files On-Demand folders has not been verified on a live OneDrive drive, and cloud-synced files may still be flagged as links in select checks.

Report issues encountered during use on the [Feedback](/feedback/) page.
