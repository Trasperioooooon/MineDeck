---
title: Frequently Asked Questions (FAQ)
description: Quick answers on Java management, cross-network play, core support, console diagnostics, AI costs, friend mod setup, and release channels.
order: 10
since: v3.0.0
beta: false
featured: true
tags: ["FAQ", "Java", "tunnels", "OpenFrp", "SakuraFrp", "firewall", "SmartScreen", "whitelist", "backups", "AI", "companion mod", "music sharing"]
updated: 2026-12-25
aliases: []
draft: false
---

Quick answers to the most common questions when starting out or maintaining a server with MineDeck.

## Automatic Java Detection and Portable Runtimes {#java}

Pre-installing Java is not required. On startup, MineDeck scans system Java installations (`JAVA_HOME`, `PATH`, registry, and common install paths). If a matching version exists, it reuses it; otherwise it downloads a portable runtime into `runtimes/java-{major}/` inside the app folder without modifying system environment variables.

> [!CAUTION]
> Do not manually delete the `runtimes` folder inside the app folder. Servers pointing to that runtime fail to start if it is removed; re-select or re-download Java under **「设置 → 启动与内存」** (Settings → Startup & Memory) if deleted or damaged.

## Supported Minecraft Versions and Server Cores {#cores}

When you [create a server](../server-setup/create-server.md), you can import Modrinth (`.mrpack`) or CurseForge (`.zip`) modpacks and ready-made server archives. Since `v3.5.0`, [「导入整合包」 (Import Modpack)](../server-setup/modpack-and-serverpack.md) also converts full PCL and HMCL clients into servers. MineDeck supports Minecraft **1.12.2 through current releases including `26.x`** across **12 server cores**.

- Vanilla, Paper, Purpur, Leaves, Folia
- Fabric, NeoForge, Forge (Quilt is not supported)
- Mohist, Taiyitist (formerly Banner; server folder paths cannot contain non-ASCII characters)
- Velocity and Waterfall proxies

## Whitelist Defaults to Off on New Servers {#whitelist}

Minecraft 26.3+ servers enable the whitelist by default upstream. Since `v3.2.0`, MineDeck's creation wizard, Import Modpack, and Import Map Save flows provide a **「白名单」** (Whitelist) switch defaulting to off so local testing stays unobstructed (handover pack imports keep pack settings, and adopting existing servers keeps their existing state). Before opening a server publicly, enable the whitelist in the **「玩家」** (Players) tab and add allowed usernames.

## Cross-Network and LAN Multiplayer Setup {#remote-play}

- **Same LAN / Wi-Fi**: No tunnel is needed—share the `LAN-IP:port` shown in the server header or card (allow Java through Windows Firewall on first start).
- **Different networks**: On the server's **「联机」** (Connectivity) tab (or in the last step of the creation wizard), choose OpenFrp, SakuraFrp, or self-hosted `frps` to create a tunnel, turn on **「跟随服务器启动」** (Follow Server Start) if needed, and once the tunnel is running share its **「公网联机地址」** (Public Address). See [Tunnels and Platform Accounts](../networking/tunnels-and-accounts.md).

## Troubleshooting Failed LAN Connections {#firewall}

Two common causes prevent friends on the same LAN from joining a new server:

1. **Windows Firewall blocks inbound connections**: Click **Allow access** when Windows Firewall prompts on first server launch. If previously canceled, open Windows Firewall and allow the corresponding `java.exe` through Private and Public networks.
2. **Using the remote management port instead of the game port**: Port `27333` serves MineDeck's web console and **「手机远程管理」** (Phone Remote Management). Players join using the server's own game port (usually `25565`, or the connect address shown in the server header).

## Diagnosing Startup Failures with the Error Banner {#crashes}

Open the **「控制台」** (Console) tab and check the top **error banner** first. MineDeck includes 13 built-in offline diagnostic rules covering 14 common startup and connection failures (wrong Java version and unsupported JVM flags share one rule), detecting missing prerequisites, client-only mods in server `mods/`, wrong loaders, duplicate or incompatible mods, Mixin errors, busy ports, OOM, watchdog hangs, EULA prompts, client mod mismatches, and broken config/TOML files—see [Console Error Banner Index](../troubleshooting/error-banner-index.md). If an AI provider is configured, click **「让 AI 分析」** (Ask AI to Analyze) or open **「AI 助手」** (AI Assistant).

## AI Feature Billing and Confirmation Safeguards {#ai-cost}

- **No requests without setup**: Until you configure an AI provider and API Key, MineDeck sends zero AI requests and downloads no pricing data; all core server management functions work offline.
- **Billing and daily caps**: Paid API usage bills to your configured provider account (local **Ollama** runs free on your PC), with per-feature daily token caps and cost estimates inside MineDeck.
- **Manual confirmation for writes**: Read actions execute immediately, while config edits, Java changes, restarts, and installing, enabling, or disabling mods always generate an approval card in **「AI 助手」** (AI Assistant) requiring your click first. Deleting mods, backups, or servers is not available to AI. `In-Game AI` responds only to authorized players with high-risk commands such as `op` and `execute` disabled, and `eula.txt` always requires human agreement.

## Client Requirements for AI Companions and Music Sharing {#friends-mods}

- **AI Companions** (NeoForge `1.21.1` and Forge `1.20.1`): Hosts deploy server components via **「安装」** (Install) under **「扩展 → AI 伙伴」** (Extensions → AI Companions); **joining friends only need the matching `minedeck-companion-*.jar` inside their client `mods` folder** from the [Download](/download/) page (they do **not** need `PlayerEngine` or `Architectury API` unless another mod requires them; modpack servers still require matching pack mods).
- **Music Sharing** (NeoForge `1.20.5+`, Forge `1.20.1+`, and Mohist `1.20.1+`): Both server and joining players need matching versions of **Simple Voice Chat**; MineDeck installs the bridge mod on the server side only. Windows 10 captures system-wide audio mix (Windows 11 supports single-app capture), and cross-network players also need a UDP voice tunnel linked to the server.

## Backup Scope vs. Server Package Export {#backups}

World backups do not include mods, plugins, or config files. Hot backups and restores under **「世界与备份 → 备份」** (Worlds & Backups → Backups) archive only the active world save folder. To migrate or hand over a complete server (world save, `mods`, `plugins`, and configs), use **「···」→「导出交接包…」** (Export Handover Pack…) in the server detail header.

## UI Label and Entry Changes {#terms}

The interface was redesigned in `v3.3.0`, and the following entries and labels changed:

- The main navigation moved from the left sidebar to the bottom of the window: **「服务器」** (Servers), **「工具箱」** (Toolbox), **「设置」** (Settings), **「AI 助手」** (AI Assistant), and **「新建服务器」** (New Server); number-key shortcuts are gone.
- The former sidebar **「内网穿透」** (Tunnels) view was split in two: platform accounts, self-hosted frps, and all tunnels are under **「设置 → 内网穿透」** (Settings → Tunnels), while a tunnel for a specific server is created on that server's **「联机」** (Connectivity) tab or in the last step of the creation wizard.
- The former "从零创建" (Create from Scratch) became the **「新建服务器」** wizard itself; "用已有地图开服" was renamed **「导入地图存档」** (Import Map Save), and "接管已有服务器" was renamed **「接管本地服」** (Adopt Local Server).
- The former "设置 → 更新与关于", "设置 → 启动与托盘", and "设置 → 通知与集成" merged into **「设置 → 关于与其他」** (Settings → About & Others).
- Deleting a server no longer offers "Remove from List"; see [Deleting a Server](../server-setup/adopt-and-handover.md#remove-vs-delete).

The following interface labels were renamed starting in `v3.2.0-beta.3`:

- The former "Mod Cart" became **「待装清单」** (Install Queue), and separate resource/cart pages merged into the **「插件」** (Plugins), **「模组」** (Mods), and **「插件和模组」** (Plugins & Mods) tabs.
- Former "Pending Files" entries were renamed **「没装上的文件」** (Uninstalled Files), persisting in the server header across restarts until resolved.
- The former "Allow LAN Access" settings section became **「设置 → 手机远程管理」** (Settings → Phone Remote Management).

## Stable vs. Beta Release Channels {#channels}

Use **Stable** for long-term worlds. Test **Beta** builds in a separate clean folder with backed-up world saves. Switch channels with **「更新渠道」** (Update Channel) under **「设置 → 关于与其他」** (Settings → About & Others); applying an update requires stopping all running servers, and check [Download & Install (Including SmartScreen)](../getting-started/download-install.md) for channel and SmartScreen details.
