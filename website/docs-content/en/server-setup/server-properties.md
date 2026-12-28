---
title: Server Configuration (Common & All Properties)
description: Manage 78 curated server.properties options across 7 categories, search every key in All Properties, preview colored MOTDs, and toggle MC 1.21.9+ gamerules live.
order: 60
since: v3.0.0
beta: false
featured: false
tags: ["server.properties", "Common", "All Properties", "MOTD", "Gamerules", "online-mode", "server-port", "Difficulty"]
updated: 2026-11-18
aliases: []
draft: false
---

Each server's **「设置」** (Settings) tab contains **「常用」** (Common), **「启动与内存」** (Launch & Memory), and **「全部配置」** (All Properties). `Velocity` and `Waterfall` proxies have no `server.properties`; their sub-pages are **「启动与内存」** and **「代理配置」** (Proxy Config). Edit `velocity.toml`, `forwarding.secret`, or `config.yml` under **「设置 → 代理配置」** (Settings → Proxy Config).

## 「设置 → 常用」 (Settings → Common): 7 Categories {#common}

MineDeck organizes **78 common `server.properties` options** with Chinese labels and descriptions across 7 groups:

1. **Basics & Gameplay**: World name, gamemode, difficulty, hardcore, max players, and MOTD (with color preview and proper encoding for Chinese text and Emoji).
2. **World Generation**: Seed, generate structures, level type, view distance, and simulation distance.
3. **Players & Permissions**: Online mode (`online-mode`), whitelist toggle, default OP level, PvP, and allow-flight.
4. **Performance**: Entity broadcast range, compression threshold, and sync chunk writes.
5. **Networking & Remote Admin**: Server port (`server-port`), `server-ip`, Query, and RCON toggles/password.
6. **Resource Pack**: Forced resource pack URL, SHA-1 hash, and prompt text.
7. **Security & Misc**: Spawn protection radius and broadcast console to OPs.

> [!SHOT]
> Capture: Server Settings → Common view showing grouped fields, MOTD color preview, Restart-Required tags, and live MC 1.21.9+ gamerule switches
> Recommended size: 1200×800

Dynamic rules in **「常用」** (Common):

- **Auto-hidden unsupported fields**: Fields not supported by the server's Minecraft version stay hidden.
- **Restart reminder**: When you edit properties while the server is running, the save bar at the bottom shows **「保存后需重启生效」** (Restart after saving to apply changes).
- **Live MC `1.21.9+` gamerule toggles**: Options converted to gamerules in `1.21.9+` (such as PvP, Enable Command Blocks, and Spawn Monsters) appear as live switches that dispatch `/gamerule` immediately while Running (disabled when stopped; initial states of PvP, Allow Nether, Command Blocks, and Spawn Monsters read from the world save and fall back to `server.properties` if unreadable).
- **MC `26.1+` difficulty sync**: When editing config alone does not update an existing `26.1+` world's difficulty, MineDeck dispatches a matching `difficulty` command automatically on boot.

## 「设置 → 全部配置」 (Settings → All Properties): Full Key Search {#raw}

Use **「设置 → 全部配置」** (Settings → All Properties) for plugin-specific keys or properties not listed under Common:

- Lists every key-value pair currently present in `server.properties`.
- Known keys display Chinese labels, and the search box filters by English key name or Chinese label.

## Troubleshooting and Safety Notes {#notes}

- **Header 「改端口」 (Change Port) jump**: Clicking **「改端口」** on a port conflict alert opens **「设置 → 常用」** and scrolls directly to `server-port`.
- **Read-only or locked files**: If `server.properties` is locked by another editor or marked Read-Only, saves fail with the exact file-lock or read-only reason without bypassing Windows file protection.
- **Leave `server-ip` blank**: Keep `server-ip` empty unless restricting a multi-homed host to one local NIC; entering a public IP (especially with tunnels) causes listening on the port to fail on launch.
