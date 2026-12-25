---
title: First Launch & Interface Tour
description: Navigate first-launch onboarding, the bottom navigation, the server detail tabs, the AI Assistant entry, and themes.
order: 30
since: v3.0.0
beta: false
featured: true
tags: ["interface", "tour", "onboarding", "bottom navigation", "sidebar", "shortcuts", "themes", "tabs", "connectivity", "background image", "AI assistant"]
updated: 2026-12-25
aliases: []
draft: false
---

Place `MineDeck.exe` in a dedicated folder and double-click to launch; after passing SmartScreen once, the main workspace opens.

## First-launch onboarding & disclaimer {#onboarding}

The first launch shows **「欢迎使用 MineDeck」** (Welcome to MineDeck): read the User Service Agreement & Disclaimer, choose a **「下载源」** (Download Source; adjustable per category later under **「设置 → 下载与网络」**), check the **「服务器存放文件夹」** (Server Storage Folder), tick the agreement and Minecraft EULA box, and click **「同意并开始使用」** (Agree & Start). Depending on the situation, two more pages may follow:

- **Suggested relocation**: When the program sits on the Desktop, in Downloads or Documents, in a drive root, inside a OneDrive-synced folder, or is running straight from an archive, onboarding suggests moving MineDeck to a dedicated folder and proposes a destination (click **「更改位置…」** / Change Location… to pick another). Clicking **「移动并重新打开」** (Move & Reopen) copies the program to the new location, creates a desktop shortcut, and reopens it from there; you can also click **「留在这里」** (Stay Here).
- **Windows Security exclusions**: Onboarding suggests adding `MineDeck.exe` to the Windows Security exclusions; if you use OpenFrp or SakuraFrp, the two folders that hold `frpc` can be added as well. **「加入排除项」** (Add Exclusions) requires administrator rights and brings up a system confirmation window; you can also click **「跳过」** (Skip) and add or remove the exclusions later under **「设置 → 存储位置」** (Settings → Storage Locations).

When no servers exist yet, the home view prompts you to click **「新建服务器」** (New Server) in the bottom navigation.

![MineDeck servers list overview](../../../../docs/images/01-servers.png)

## Bottom navigation {#sidebar}

The main navigation sits at the bottom of the window; there are no number-key shortcuts:

| Entry (Chinese UI) | Purpose |
| --- | --- |
| **「服务器」** (Servers) | Home view. See every server's status, start or stop servers, and copy connect addresses; the notice area at the top lists background tasks, unfinished folders, and security reminders. |
| **「工具箱」** (Toolbox) | Build offline skin packs, export client modpacks, or [convert modpacks and full clients into server packs](../management/toolbox.md#serverpack) without modifying existing servers. |
| **「资讯」** (News) | Browse and search mods, plugins, collections, and server tutorials. For mods and plugins listed on Modrinth, check compatibility and add them to the install list. |
| **「设置」** (Settings) | Tunnels, Downloads & Network, Java Runtimes, Storage Locations, AI (optional), Phone Remote Admin, Cloud Servers (Windows desktop app only), Appearance, About & Others. |
| **「AI 助手」** (AI Assistant) | Opens or closes the AI Assistant panel on the right side of the window; see [below](#titlebar-ai). |
| **「新建服务器」** (New Server) | The first step of the wizard also offers Import Modpack, Import Map Save, Import Handover Pack, and Adopt Local Server. Use [「导入整合包」 (Import Modpack)](../server-setup/modpack-and-serverpack.md) for full PCL and HMCL clients too. |

Tunnels are no longer a separate top-level view: platform accounts, self-hosted frps, and the list of all tunnels live under **「设置 → 内网穿透」** (Settings → Tunnels), while a tunnel for a specific server is created on that server's **「联机」** (Connectivity) tab or in the last step of the creation wizard. See [Tunnels and Platform Accounts](../networking/tunnels-and-accounts.md).

Updates, launching at sign-in, minimizing to the tray when the window is closed, and **「退出 MineDeck」** (Quit MineDeck) are all under **「设置 → 关于与其他」** (Settings → About & Others). Quitting saves world saves and stops running servers first.

## Server detail tabs {#instance-tabs}

Selecting any server on the **「服务器」** home view opens its detail view. The header shows the core and version, status, the connect address (copyable; clicking the address opens the **「联机」** tab), **「启动」** (Start), **「停止」** (Stop), **「重启」** (Restart), and the **「···」** menu (open server folder, export handover pack, reinstall core, delete server, and more).

Below the header sits the persistent notice area: when the last start failed, modpack files are still not installed, or the Java configured for the server cannot be found, it keeps showing a plain conclusion with an action button.

Tabs depend on the server core (tabs that do not apply to proxies or Vanilla are hidden):

1. **「控制台」** (Console): Live log (**「字号和编码」** / Font Size & Encoding switches UTF-8 / GBK; filtering, export to TXT, command history, and Tab completion) plus the diagnostic error banner at the top.
2. **「玩家」** (Players): Online players, whitelist toggle & list, OPs, kicks, and bans (omitted on proxies).
3. **「联机」** (Connectivity): LAN and public connect addresses, the **「在局域网列表中显示」** (Show in LAN List) switch, and the game and voice tunnels.
4. **「世界与备份」** (World & Backups): **「备份」** (Backups: back up now, restore, download, delete, and automatic backup) and **「换地图」** (Replace World: import maps, preview, revert across restore points; omitted on proxies).
5. **「插件」** / **「模组」** / **「插件和模组」** (Plugins / Mods; omitted on Vanilla): The **「已安装」** (Installed) view manages installed files (enable, disable, update, delete); the **「添加」** (Add) view searches Modrinth, browses popular entries, and collects picks in **「待装清单」** (Install List) to install together.
6. **「定时任务」** (Schedules): Restarts, commands, or backups at a fixed time each day or at a fixed interval, plus the **「崩溃自动重启」** (Crash Auto-Restart) and **「随 MineDeck 启动」** (Start with MineDeck) switches.
7. **「文件」** (Files, available since `v3.5.0`): Browse, edit, upload, download, compress, extract, copy, and move files in the server folder; deleted files go to **「最近删除」** (Recently Deleted). A world save downloaded while the server is running may be incomplete, so use a backup instead. MineDeck skips `session.lock` when downloading a folder as a ZIP, compressing it, or copying it.
8. **「设置」** (Server Settings): **「常用」** (78 `server.properties` fields in 7 groups), **「启动与内存」** (memory, Java, JVM flags), and **「全部配置」** (All Properties). Proxies have no `server.properties`; they show **「启动与内存」** and **「代理配置」** (Proxy Config: main proxy files and one level of plugin text files, backed up before each save).
9. **「扩展」** (Extensions): Shown when core and version qualify, housing **「游戏内 AI」** (In-Game AI), **「AI 伙伴」** (AI Companions), and **「音乐共享」** (Music Sharing).

> [!SHOT]
> Capture: Full detail view of a non-Vanilla server showing the start and stop controls in the header, the connect address, the persistent notice, and the tabs on the left
> Recommended size: 1440×900

## AI Assistant Entry {#titlebar-ai}

Click **「AI 助手」** (AI Assistant) in the bottom navigation to dock the panel on the right side of the window; drag its left edge to resize it (`320px`–`720px`). When no AI provider is connected yet, opening it on the PC running MineDeck lets you connect one directly. When the assistant or an external AI tool has actions waiting for confirmation, a dot appears next to the button, and clicking it takes you to them. If you do not need this entry, turn off **「底部导航显示 AI 助手」** (Show AI Assistant in Bottom Navigation) under **「设置 → 外观」**. See [AI Assistant](../ai-and-mcp/ai-assistant.md) for details.

## Appearance & custom backgrounds {#appearance}

Customize interface styles under **「设置 → 外观」** (Settings → Appearance). Preferences store locally per browser/device:

- **Theme mode**: System, Light, Dark.
- **7 color schemes**: Block (default), Fluent, GitHub, Graphite, Nord, Catppuccin, Solarized.
- **8 accent colors**: Blue, Indigo, Purple, Cyan, Green, Orange, Rose, Graphite, or Follow Scheme.
- **Background image**: Under **「背景图与界面显示」** (Background & Display), click **「选择背景图…」** (Choose Background…) to pick an image as the workspace background (only on the PC running MineDeck), and use **「卡片透明度」** (Card Transparency) to control how much of the image shows through panels and cards.

> [!TIP]
> External links to GitHub, EULA, or Modrinth clicked inside the desktop window open in your default browser so existing browser sessions and password managers apply.
