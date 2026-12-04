---
title: Toolbox — Offline Skin Packs and Modrinth Modpack Export
description: Build offline-mode skin resource packs or export .mrpack client modpacks in Toolbox without modifying any live server files.
order: 70
since: v3.2.0
beta: false
featured: false
tags: ["Toolbox", "Offline Skin Pack", "Skins", "Resource Pack", "mrpack", "Modpack Export", "OfflinePlayer", "Secret Filter"]
updated: 2026-11-18
aliases: []
draft: false
---

The sidebar **「工具箱」** (Toolbox) view (introduced in `v3.2.0`) provides **「离线皮肤包生成」** (Offline Skin Pack Generator) and **「导出 Modrinth 整合包」** (Export Modrinth Modpack) to build client packages for players.

> [!NOTE]
> **Non-destructive & human-only**
> Toolbox operations never modify existing server files. Outputs are cached under `cache\toolbox\` (up to the 24 most recent builds) for browser download or direct local disk saving (host desktop only). Toolbox export actions are hidden from AI Assistant and MCP (though AI can help add mods to the export draft queue). Test exported packs locally with a game client before distributing across third-party launchers.

## Offline Skin Pack Generator {#skin-pack}

Build client skin resource packs for offline-mode servers (`online-mode=false`) so players see custom skins after placing the pack into `.minecraft\resourcepacks\`:

> [!SHOT]
> Capture: 「工具箱 → 离线皮肤包生成」page showing username inputs, 64×64/64×32 skin previews, and slot collision alerts
> Recommended size: 1440×900

- **Two slot assignment modes**:
  - **「按玩家名算默认槽位」** (By Player Name): Computes each player's `OfflinePlayer:<name>` default skin slot across 18 default skins (`1.19.3+`) or 2 default skins (`1.19.2` and earlier).
  - **「按顺序替换」** (Sequential Replacement): Replaces default skin textures sequentially without binding specific usernames.
- **Collision alerts and skin formats**:
  - When two usernames map to the same default skin slot, the UI alerts you to keep one or switch to **「按顺序替换」** (Sequential Replacement).
  - Accepts `64×64` and legacy `64×32` PNG files, automatically expanding `64×32` to `64×64` and clearing solid legacy hat layers.
  - Upload limits: max **2 MB** per PNG, up to **18 skins** per build; versions earlier than Minecraft **1.8** are not supported.
- **Output format**: Generates a `.zip` with matching `pack.mcmeta`, standard folder structure, and SHA-1 checksum.

## Export Modrinth Modpack (`.mrpack`) {#mrpack-export}

Package a client `.mrpack` modpack without bundling server world saves:

> [!SHOT]
> Capture: 「工具箱 → 导出 Modrinth 整合包」page showing the「自己挑模组 / 从已有服务器导出」toggle and secret-scrubbing config preview list
> Recommended size: 1440×900

1. **Two mod sources**:
   - **「从已有服务器导出」** (Export from Existing Server): Select an existing Fabric, Forge, NeoForge, Mohist, or Taiyitist (formerly Banner) server to read its `mods` folder (blocked if `mods` is a symlink or directory junction; MineDeck's built-in voice bridge jar is excluded automatically).
   - **「自己挑模组」** (Select Mods Manually): Use the Toolbox draft queue (independent from the **「新建服务器」** (Create Server) wizard draft), allowing client-only optimization, shader, or minimap mods with automatic resolution of required prerequisites.
2. **Manifest split**:
   - Files matching official Modrinth hashes from allowed origins are written into `modrinth.index.json` (with SHA-1/SHA-512 hashes and client/server `env` flags) for direct launcher downloads.
   - Unmatched custom `.jar` files (keeping original filenames) and selected config folders go into `overrides/`.
3. **Optional `config/` inclusion & secret filtering**:
   - **「一并打包 config/ 配置」** (Include `config/`) is off by default. When enabled, MineDeck scans filenames, extensions, and common secret keys to exclude likely passwords, API Keys, bot tokens, database configs, and backups, listing both excluded and included files in the export preview for review before building.

To choose between `.mrpack` modpacks and `.mdpack` handover packs, see [Sharing with Friends — Handover Pack vs. Modpack Export](../networking/share-with-friends.md).
