---
title: First Launch & Interface Tour
description: Navigate the onboarding dialog, five sidebar tabs (shortcuts 1-5), up to seven server detail tabs, the AI Assistant entry, and themes.
order: 30
since: v3.0.0
beta: false
featured: true
tags: ["interface", "tour", "onboarding", "sidebar", "shortcuts", "themes", "tabs", "AI assistant"]
updated: 2026-12-23
aliases: []
draft: false
---

Place `MineDeck.exe` in a dedicated folder and double-click to launch; after passing SmartScreen once, the main workspace opens.

## First-launch onboarding & disclaimer {#onboarding}

On first launch, an onboarding card displays the User Agreement & Disclaimer alongside default Download Source selection. After accepting, the workspace opens; when no servers exist yet, the home view presents **「从零创建」** (Create from Scratch) alongside links for importing modpacks, creating from an existing map, importing `.mdpack` handover packs, and adopting existing server folders.

![MineDeck servers list overview](../../../../docs/images/01-servers.png)

## Sidebar navigation & keyboard shortcuts {#sidebar}

The left sidebar holds five top-level views. Press number keys `1`–`5` when no text input is focused:

| Key | Sidebar tab (Chinese UI) | Purpose |
| --- | --- | --- |
| `1` | **「服务器」** (Servers) | View server statuses, start/stop servers, copy LAN connect addresses, and monitor background tasks. |
| `2` | **「新建服务器」** (New Server) | Five entry modes: Create from scratch, Import modpack, Create from existing map, Import `.mdpack`, Adopt existing server. |
| `3` | **「内网穿透」** (Tunnels) | Manage custom `frps` tunnels, connect OpenFrp / SakuraFrp accounts, and create or import tunnels. |
| `4` | **「工具箱」** (Toolbox) | Generate offline skin resource packs and export Modrinth `.mrpack` modpacks without modifying existing servers. |
| `5` | **「设置」** (Settings) | Appearance, download sources, storage locations, Java runtimes, phone remote admin, notifications, AI & MCP, startup/tray, and updates. |

The sidebar footer holds controls for Light/Dark toggle, **「退出 MineDeck」** (Quit MineDeck — saves world saves and stops running servers and tunnels before exiting), and the app version.

> [!SHOT]
> Capture: Full v3.2.9 Servers window showing all 5 sidebar tabs (including Toolbox), Quit MineDeck in the footer, and card LAN connect addresses
> Recommended size: 1440×900

## Server detail view (up to 7 tabs) {#instance-tabs}

Selecting any server opens its detail view. The header shows the core, version, status, LAN connect address, **「启动」** (Start), **「停止」** (Stop), **「重启」** (Restart), **「打开文件夹」** (Open Folder), and the **「···」** menu (switch IP, export `.mdpack`, remove from list, or delete). Below the header sits the persistent notice bar for startup failures, missing Java, higher-Java hints, or unresolved modpack files.

Tabs adjust dynamically by server core (maximum **7 tabs**):

1. **「控制台」** (Console): Live SSE console stream with UTF-8 / GBK toggle, filtering, command history, Tab completion, and 13-rule diagnostic error banners.
2. **「玩家」** (Players): Online players, whitelist toggle & list, OPs, kicks, and bans (omitted on proxies).
3. **「世界与备份」** (World & Backups): **「备份」** (Backups: backup now, restore, delete) and **「换地图」** (Replace World: import maps, preview, revert across restore points; omitted on proxies).
4. **「插件」** / **「模组」** / **「插件和模组」** (Plugins / Mods): Top section toggles or deletes installed jars; bottom section searches Modrinth, browses top entries, adds local `.jar` files via **「从电脑添加」** (Add from PC), and resolves required prerequisites in **「待装清单」** (Install List; omitted on Vanilla).
5. **「定时任务」** (Schedules): Daily `HH:MM` restarts, commands, or backups plus crash auto-restart rules.
6. **「设置」** (Server Settings): **「常用」** (78 curated `server.properties` fields across 7 groups), **「启动与内存」** (memory, Java, extra JVM flags), and **「全部配置」** (All Properties). Proxies have no `server.properties`; they show **「启动与内存」** and **「代理配置」** (Proxy Config: main proxy files and one level of plugin text files, backed up before each save).
7. **「扩展」** (Extensions): Shown when core and version qualify, housing **「游戏内 AI」** (In-Game AI), **「AI 伙伴」** (AI Companions), and **「音乐共享」** (Music Sharing).

> [!SHOT]
> Capture: v3.2.9 non-Vanilla server detail view showing header buttons (Start, Stop, Restart, Open Folder, More), LAN connect address, persistent notice bar, and all 7 tabs
> Recommended size: 1440×900

## AI Assistant Entry {#titlebar-ai}

Click **「AI 助手」** (AI Assistant) in the bottom navigation to dock the panel on the right side of the window; drag its left edge to resize it (`320px`–`720px`). When no AI provider is connected yet, opening it on the PC running MineDeck lets you connect one directly. When the assistant or an external AI tool has actions waiting for confirmation, a dot appears next to the button, and clicking it takes you to them. See [AI Assistant](../ai-and-mcp/ai-assistant.md).

## Appearance & custom backgrounds {#appearance}

Customize interface styles under **「设置 → 外观」** (Settings → Appearance). Preferences store locally per browser/device:

- **Theme mode**: System, Light, Dark.
- **7 color schemes**: Block (default), Fluent, GitHub, Graphite, Nord, Catppuccin, Solarized.
- **8 accent colors**: Blue, Indigo, Purple, Cyan, Green, Orange, Rose, Graphite, or Follow Scheme.
- **Custom background image**: Create a `bg` folder next to `MineDeck.exe` and place image files inside to display them as the workspace background.

> [!TIP]
> External links to GitHub, EULA, or Modrinth clicked inside the desktop window open in your default browser so existing browser sessions and password managers apply.
