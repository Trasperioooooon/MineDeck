---
title: AI Companions and Installing the Companion Mod
description: Summon in-game AI Companions on NeoForge 1.21.1 or Forge 1.20.1 servers to gather, follow, and fight, and install the matching mod on each player’s client.
order: 10
since: v3.0.0
beta: false
featured: false
tags: ["AI Companions", "Companion Mod", "PlayerEngine", "Architectury", "NeoForge", "Forge", "Protected Zones", "minedeck-companion"]
updated: 2026-12-24
aliases: []
draft: false
---

With **「AI 伙伴」** (AI Companions) enabled, server-side companion entities spawn in the world (without occupying player slots or appearing in the Tab list) and persist in the save. Authorized players enter `@CompanionName <instruction>` in game chat; MineDeck's configured AI model interprets the request and dispatches fixed actions locally without connecting the companion mod to third-party game accounts.

![AI Companions control panel (captured in v2.9.0-beta.1)](../../../../docs/images/05-companion.png)

> [!NOTE]
> **Supported Loaders and UI Notes**
> - Supports **`NeoForge 1.21.1`** (NeoForge `21.1.x`) and **`Forge 1.20.1`** (Forge `47.x`) only, bundled with companion mod version `0.2.1`. Other cores and versions are hidden or marked unsupported.
> - Located under **「扩展 → AI 伙伴」** (Extensions → AI Companions), with two views, **「伙伴」** (Companions) and **「设置」** (Settings), and the master switch **「AI 伙伴」** (AI Companions).
> - Test multi-client sessions in a separate save before adding companions to a long-term world.

## Prerequisites and Server-Side Installation {#install}

> [!SHOT]
> Capture: Updated「扩展 → AI 伙伴」top Install card showing Companion Mod, PlayerEngine, and Architectury API rows with the「安装」button
> Recommended size: 1280×680

1. **Configure Global AI and Player Authorization**:
   - Connect an AI provider under **「设置 → AI（可选）→ 服务商」** (Settings → AI (Optional) → Providers).
   - Open **「扩展 → 游戏内 AI」** (Extensions → In-Game AI) on the server and check player names under **「能执行命令的玩家」** (Players Allowed to Run Commands). Unauthorized players are instructed to request permission from the host.
2. **Install the 3 Required Server Mods**:
   Open **「扩展 → AI 伙伴」** (Extensions → AI Companions) and click **「安装」** (Install) in the top installation card:
   - **Companion Mod** (such as `minedeck-companion-neoforge-1.21.1-0.2.1.jar`): Extracted from MineDeck directly into the `mods` folder.
   - **PlayerEngine** (such as `1.21.1-1.4.0` / `1.20.1-1.4.0`) and **Architectury API**: Downloaded automatically from Modrinth within tested compatible version ranges; restart the server afterward.

## Client Requirements {#client-install}

Everyone who joins, including the host, must install the companion mod `.jar` matching the server loader and mod version. The companion mod only requires PlayerEngine and Architectury API on the server.

1. Download the companion `.jar` matching your server loader (`neoforge-1.21.1` or `forge-1.20.1`) and mod version from the [Download](/download/) page (expand bundled mod files) or the matching GitHub Release (remove any older `0.2.0` file).
2. Place it into `.minecraft\mods\` (or the version folder's `mods\` folder when version isolation is enabled).
3. If the server runs a modpack or extra required mods, each player must also install the matching modpack and mods.

> [!NOTE]
> If a player joins without the companion mod installed, the server rejects the connection and displays the exact required `.jar` filename.

## Managing and Summoning Companions {#manage}

After restarting the server, turn on the **「AI 伙伴」** (AI Companions) switch and wait for the connection status to show **「已连接」** (Connected) before spawning companions. When turned off, status displays **「未开启」** (Not Enabled). Stopping the server or exiting MineDeck preserves companions and inventory in the save for reconnection on next launch.

- **Companion cap**: Defaults to **4** concurrent companions, configurable from **1 to 16**.
- **Spawn, stop, and remove**: Click **「刷出伙伴」** (Spawn Companion) and enter a name (1–16 characters without spaces, `@`, `/`, `、`, or `:`) and owner username; use **「停止」** (Stop), **「全部停止」** (Stop All), or **「移除伙伴」** (Remove Companion) from the companion list (spawning and removing require the web UI or an AI Assistant confirmation card, not game chat).
- **Protected mobs and no-dig zones**:
  - Players, other companions, tamed mobs, named mobs, and leashed mobs are always protected regardless of the list; the default **「禁止攻击的生物」** (Mobs Not to Attack) list includes villagers, wandering traders, iron golems, snow golems, and allays.
  - Define rectangular **「禁挖区域」** (No-Dig Zones) by coordinates per dimension (Overworld, Nether, End, or custom mod dimensions); companions may walk through these zones without breaking blocks, placing blocks, or emptying buckets.

## In-Game Chat Commands and Actions {#commands}

Authorized players type **`@CompanionName <instruction>`** in game chat (for example, `@小方 跟着我`):

- **Follow**: `@小方 跟着我` or follow a named player.
- **Gather**: `@小方 砍 10 个橡木原木` or mine ores and blocks (skips no-dig zones automatically).
- **Navigate**: `@小方 去 120 64 -80`.
- **Combat / Guard**: `@小方 打旁边的僵尸` (respects protected-mob rules).
- **Give items**: `@小方 把身上的原木都给我` (reports actual handed-over quantity privately).
- **Stop / Chat / Status**: Halt current tasks, talk to the companion, or ask for status and coordinates. Idle companions float in water to avoid drowning; task results or stuck alerts are sent privately to the requesting player.

> [!TIP]
> Under **「扩展 → 游戏内 AI」** (Extensions → In-Game AI), the per-player cooldown (default `8s`) and server-wide daily cap (default `300`) are shared with `@AI` questions, while companion calls track a separate `60` calls/day per-player limit.
