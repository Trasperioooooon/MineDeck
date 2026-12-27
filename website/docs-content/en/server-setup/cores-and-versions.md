---
title: Choosing Server Cores and Minecraft Versions
description: Compare all 12 supported server cores in MineDeck, Minecraft 1.12.2 through 26.x coverage, download routes, and path rules.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["Server Cores", "Vanilla", "Paper", "Purpur", "Leaves", "Folia", "Fabric", "NeoForge", "Forge", "Mohist", "Taiyitist", "Banner", "Velocity", "Waterfall", "26.x"]
updated: 2026-12-24
aliases: []
draft: false
---

On the first step of the **「新建服务器」** (New Server) wizard, MineDeck places 12 server cores under four categories: **「原版」** (Vanilla), **「插件」** (Plugins), **「模组」** (Mods), and **「其他」** (Other: hybrid cores and proxies). The table below groups them into five by purpose. Select the core matching your gameplay, plugin, or mod needs.

## Overview of the 12 Server Cores {#core-table}

| Group | Core name | Intended use | Plugins / Mods | Download route |
| --- | --- | --- | --- | --- |
| **Vanilla** | `Vanilla 原版` | Pure vanilla gameplay | None (no Mods/Plugins tab) | China mirror first (BMCLAPI) / Official |
| **Plugin Servers** | `Paper`, `Purpur`, `Leaves`, `Folia` | Performance tuning, Bukkit/Paper plugins, technical redstone, or multithreaded regions | **Plugins** | Direct official API (no China mirror) |
| **Modded Servers** | `Fabric`, `NeoForge`, `Forge` | Modded gameplay, modpacks, AI Companions, or Music Sharing | **Mods** | Fabric via Meta + BMCLAPI; Forge/NeoForge installers support mirrors plus upstream checks |
| **Hybrid Servers** | `Mohist` (Forge + Plugins), `Taiyitist` (formerly Banner, Fabric + Plugins) | Mixing mods with basic Bukkit plugins | Tab labeled **「插件和模组」** (lists `mods/`) | Direct MohistMC API (no China mirror) |
| **Proxies** | `Velocity`, `Waterfall` | Linking backend servers into a network | Proxy **Plugins** | Direct PaperMC Fill v3 (no China mirror) |

Selection guidance:

- **Plugin selection**: Use `Paper` as the standard plugin core, `Leaves` when strict vanilla redstone behavior matters, and `Folia` only when high entity loads require multithreaded regions and all needed plugins explicitly support Folia.
- **Built-in extensions**: [AI Companions](../in-game/companion-mod.md) supports `NeoForge 1.21.1` and `Forge 1.20.1`; [Music Sharing](../in-game/music-sharing.md) supports `NeoForge 1.20.5+`, `Forge 1.20.1+`, and `Mohist 1.20.1+`.
- **Quilt** is not currently supported.

## Version Span and `26.x` Releases {#versions}

- **Minecraft version range**: Creation supports **`1.12.2` through the latest release**, including year-based **`26.x`** versions.
- **Version list differences**: Most cores list only versions with published loader builds. **`NeoForge` is the exception**: its list shows every Mojang release from `1.20.2` onward, and a version that has no NeoForge build yet cannot be created.
- **Independent proxy versions**: `Velocity` and `Waterfall` show their own proxy release versions (e.g., Velocity `3.4.0`), not Minecraft versions.
- **Specific builds**: The wizard has no separate build step and uses the recommended build when one exists, otherwise the latest build; after creation, stop the server and change **「构建」** (Build) under its **「设置 → 启动与内存」** (Settings → Startup & Memory) to switch to an earlier build (Vanilla and proxies have no such item).

## Key Constraints Before Selecting a Core {#constraints}

1. **ASCII-only paths for Mohist & Taiyitist (formerly Banner)**: During Create, Modpack Import, and Adopt Server, MineDeck rejects absolute paths containing Chinese or other non-ASCII characters (such as `D:\我的世界\MineDeck`) and reports the reason directly.
2. **Proxy omissions**: `Velocity` and `Waterfall` have no Minecraft EULA or `server.properties`, and show Console, Connectivity, Plugins, Schedules, Files, Settings → Launch & Memory, and Settings → Proxy Config (omitting Players, World & Backups, and Extensions). Proxy Config edits only the main files (`velocity.toml` / `forwarding.secret` or `config.yml`) and text files sitting directly inside a plugin folder, with a backup before each save; it is not a full file manager.
3. **Official vs. China Mirror routes**: Paper, Purpur, Leaves, Folia, Mohist, Taiyitist, Velocity, and Waterfall **have no China mirror**. When version lists or downloads time out, switch among **「自动（推荐）」**, **「仅国内镜像」**, and **「仅官方源」** under **「设置 → 下载与网络」** (Settings → Downloads & Network). See [Startup Failures and Java Version Mismatches](../troubleshooting/startup-and-java.md).

Next step: [Create a Server](./create-server.md).
