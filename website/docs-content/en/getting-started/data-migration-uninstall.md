---
title: Data Locations, Migration & Uninstall
description: Understand MineDeck's portable folder layout, Windows DPAPI credential scoping, changing storage locations, and clean uninstall.
order: 40
since: v3.0.0
beta: false
featured: false
tags: ["folders", "data location", "migration", "uninstall", "secrets.json", "DPAPI", "AppData", "runtimes"]
updated: 2026-12-24
aliases: []
draft: false
---

On Windows, MineDeck keeps core data portable inside the folder holding `MineDeck.exe`. It does not alter system `JAVA_HOME` or scatter application settings across system folders. For the Linux data folder and uninstall steps, see [Install on a Linux Server](./linux-install.md#update-uninstall).

## Default portable folder layout {#folders}

When `MineDeck.exe` is placed in `D:\Games\MineDeck\`, these folders and files are stored alongside it:

| Path | Contents | Migration / deletion notes |
| --- | --- | --- |
| `servers\` | Created Minecraft server folders | Can be relocated for new servers via **「设置 → 存储位置」** (Settings → Storage). |
| `backups\` | World save backups (`.zip`) | Stored outside `servers\` so backups remain intact after deleting a server. |
| `runtimes\` | Portable Java builds and `frpc` tunnel binaries | Do not delete manually; servers using portable Java fail to launch without it. |
| `cache\` | Downloaded core installers and temporary Toolbox outputs (`cache\toolbox\`) | Safe to clear when no background tasks are active. |
| `logs\` | Runtime logs and redacted operation logs (`logs\ops\`) | Useful for diagnostics and tracing past actions. |
| `data\` | Staged local mod additions and MCP runtime state | Keep inside the main MineDeck folder. |
| `config.json` | Global settings, release channel, extra storage roots, adopted server entries, trusted modpack hosts | Carry along when migrating. |
| `secrets.json` | CurseForge API Key, OpenFrp/SakuraFrp tokens, AI API Keys, MCP token | Encrypted via Windows DPAPI for the current PC and Windows account. |
| `tunnels.json` | Saved tunnel configs and encrypted custom/provider credentials | Encrypted credentials also tie to the current PC and Windows account. |

Only two locations outside the MineDeck folder are used:

- `%LocalAppData%\MineDeck`: WebView2 browser cache and local device appearance preferences.
- `HKCU\...\Run` startup entry: Created only when **「开机自动启动 MineDeck」** (Launch MineDeck at Sign-in) under **「设置 → 关于与其他」** (Settings → About & Others) is enabled; requires no admin rights.

## Changing default storage locations {#change-roots}

To store future servers or backups on a different drive:

1. On the host PC, open **「设置 → 存储位置」** (Settings → Storage; host-only, blocked on LAN browsers).
2. Click the path box of **「服务器存放文件夹」** (Server Storage Folder) or **「备份存放文件夹」** (Backup Storage Folder) and choose the new location; the button to the right of the box restores the default folder.

> [!SHOT]
> Capture: Settings → Storage screen showing Server Storage Folder, Backup Storage Folder, App Data Folder, Open/Change buttons, and backup retention settings
> Recommended size: 1200×760

> [!NOTE]
> Changes apply immediately to **new servers and future backups only**. Existing servers and old backup `.zip` files remain in their original locations, and MineDeck continues scanning prior roots automatically.

## Migrating to another drive or PC {#migration}

1. Stop all running servers and click **「退出 MineDeck」** (Quit MineDeck).
2. Copy the entire folder containing `MineDeck.exe` (`servers\`, `backups\`, `runtimes\`, `config.json`, etc.) to the target location; to move a single server, export `.mdpack` via [Adopt Existing Servers and Handover Packs](../server-setup/adopt-and-handover.md).
3. **Re-select Java if the folder path changed**: Servers configured to use MineDeck portable Java store absolute paths. If the drive or folder path moved, open **「设置 → 启动与内存」** (Settings → Startup & Memory) on each affected server (or click the header notice button) to re-select Java.
4. **Re-enter secrets on a new PC or Windows user**: Because `secrets.json` and `tunnels.json` use Windows DPAPI keys tied to the original PC and Windows user, copying them onto another machine or account makes stored secrets unreadable. Re-enter your OpenFrp/SakuraFrp credentials, custom tunnel secrets, CurseForge API Key, AI provider API Key, and click **「重置令牌」** (Reset Token) under **「设置 → AI（可选）→ 外部 AI 工具」** (Settings → AI (Optional) → External AI Tools).

## Uninstalling completely {#uninstall}

1. If start-with-Windows was enabled, disable **「开机自动启动 MineDeck」** under **「设置 → 关于与其他」** (Settings → About & Others) to remove the `HKCU\...\Run` entry.
2. Stop all servers and click **「退出 MineDeck」** (Quit MineDeck).
3. Delete the folder containing `MineDeck.exe`.
4. Delete `%LocalAppData%\MineDeck` if present.
5. Delete any custom server, backup, or adopted server folders placed on other drives if no longer needed.
