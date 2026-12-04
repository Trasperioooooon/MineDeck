---
title: Create Server — From Scratch
description: Compare all five ways to add a server in MineDeck and follow the From Scratch wizard step by step.
order: 10
since: v3.0.0
beta: false
featured: true
tags: ["Create Server", "From Scratch", "Core", "Vanilla", "Paper", "Fabric", "NeoForge", "Forge", "Whitelist", "EULA", "Install List"]
updated: 2026-11-18
aliases: []
draft: false
---

Click **「新建服务器」** (New Server) in the sidebar to choose from five creation workflows. When no servers exist yet, the home screen shows **「从零创建」** (Create from Scratch) as the primary button alongside text links for the other four modes.

| Mode | Intended use |
| --- | --- |
| **「从零创建」** (Create from Scratch) | Choose a core and Minecraft version; MineDeck downloads Java and the server core automatically. |
| **「导入整合包」** (Import Modpack) | Import Modrinth `.mrpack`, CurseForge `.zip`, or pre-built Server Pack archives. |
| **「用已有地图开服」** (Create from Existing Map) | Build a new server around a downloaded map or singleplayer save. |
| **「导入交接包」** (Import Handover Pack) | Import an `.mdpack` handover archive exported by another MineDeck PC (`v3.1.0+`). |
| **「接管已有服务器」** (Adopt Existing Server) | Register an existing local server folder in-place without moving files (`v3.1.0+`). |

> [!SHOT]
> Capture: New Server overview screen showing the "New" group (3 cards) and "Move Over" group (2 cards)
> Recommended size: 1280×800

**「从零创建」** (Create from Scratch) proceeds through: Choose Core → Choose Version → Choose Build → Choose Mods/Plugins (non-Vanilla optional) → Basic Settings.

## Step 1: Choose a Server Core {#core}

The wizard organizes 12 cores into five groups covering Minecraft `1.12.2` up to current `26.x` releases:

- **Vanilla**: `Vanilla 原版` — official Mojang jar (no server mods or plugins).
- **Plugin servers**: `Paper`, `Purpur`, `Leaves`, `Folia` — Bukkit / Spigot / Paper plugin ecosystems (`Folia` uses regionized multithreading and requires Folia-compatible plugins).
- **Modded servers**: `Fabric`, `NeoForge` (`1.20.2+`), `Forge` (including `1.20.1` and `1.12.2`).
- **Hybrid servers**: `Mohist` (Forge + Plugins), `Taiyitist` (formerly Banner, Fabric + Plugins) — both require **ASCII-only server folder paths with no Chinese or non-English characters**.
- **Proxies**: `Velocity` (fixed Java 21), `Waterfall` (fixed Java 17) — link backend servers without holding a world save of their own.

## Step 2: Pick Minecraft Version and Build {#version}

1. Select the **Minecraft Version** fetched from the core metadata.
2. Recommended loader builds are selected automatically; expand **「高级：换一个构建」** (Advanced: Switch Build) to pick a specific build.
3. **Java**: MineDeck selects a matching installed Java automatically, or downloads an isolated portable Java into `runtimes/` without altering system environment variables.

## Step 3: Basic Settings and EULA {#settings}

- **Name & Location**: Enter a server name and optionally browse for a storage folder.
- **Max Memory (`-Xmx`)**: Minimum `512 MB` in the creation wizard (`2048–4096 MB` suits vanilla or light plugin servers; `6144–8192 MB` suits heavy modpacks).
- **Port**: Automatically skips ports used by other MineDeck servers or active listening sockets (starting from `25565`).

> [!NOTE]
> Windows Hyper-V, WSL2, and Docker reserve system TCP port ranges that cannot be detected during form entry. If first launch reports a port conflict, click **「改端口」** (Change Port) in the header notice bar to pick another port.

- **Online Mode**: Off by default. When off, offline accounts can join without official Mojang UUIDs or skins.
- **Whitelist**: Controlled by **「只允许白名单里的玩家进入」** (Allow whitelisted players only), off by default. Available on Create from Scratch, Import Modpack, and Create from Existing Map, and explicitly written into `server.properties` (including `26.3+` servers that default whitelist to on upstream). Manage entries later under **「玩家」** (Players).
- **Accept Minecraft EULA**: Required for all non-proxy servers before creation starts.

## Step 4: Choose Mods or Plugins (Optional) {#modcart}

Non-Vanilla cores include an optional **「选模组」** (Choose Mods) / **「选插件」** (Choose Plugins) step before Basic Settings (`v3.1.0+`):

- Browse top Modrinth projects, filter categories, search by keyword, or add local `.jar` files via **「从电脑添加」** (Add from PC).
- Items added to **「待装清单」** (Install List) automatically resolve required prerequisites and install right after server creation (client-only mods are excluded).
- Click **「跳过这一步」** (Skip This Step) to skip; add items anytime afterward from the server's **「模组」** / **「插件」** / **「插件和模组」** tab.

> [!SHOT]
> Capture: Step 4 "Choose Mods" dual-pane view inside Create from Scratch showing Modrinth results on the left, Install List on the right, and Skip/Next buttons at the bottom
> Recommended size: 1280×800

## Launch and Connection Test {#launch}

1. Click **「开始创建」** (Start Creating) and follow progress on the background task screen.
2. Open the server details and click **「启动」** (Start).
3. Switch to **「控制台」** (Console) and wait for the ready line:

```text
Done (2.418s)! For help, type "help"
```

4. Friends on the same LAN join using the copyable **「连接地址」** (Connect Address, `LAN_IP:Port`) in the header; for Internet play, configure [Tunnels and Platform Accounts](../networking/tunnels-and-accounts.md).

![MineDeck servers list overview (captured in v2.9.0-beta.1; v3.2.9 adds Toolbox in the sidebar and card-level LAN address copy)](../../../../docs/images/01-servers.png)

> [!SHOT]
> Capture: Server detail view showing `Done (...)!` in Console, green Running badge in the header, and copyable LAN Connect Address
> Recommended size: 1280×760

> [!TIP]
> If startup stops with a diagnostic banner, look up the error keywords in the [Console Error Banner Index](../troubleshooting/error-banner-index.md).
