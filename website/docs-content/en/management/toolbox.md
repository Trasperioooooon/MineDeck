---
title: Toolbox — Offline Skin Packs, Modpack Export, and Server Pack Conversion
description: Build offline-mode skin resource packs, export .mrpack client modpacks, or convert a modpack into a server pack in Toolbox without modifying any live server files.
order: 70
since: v3.2.0
beta: false
featured: false
tags: ["Toolbox", "Offline Skin Pack", "Skins", "Resource Pack", "mrpack", "Modpack Export", "Server Pack", "Client-only Mods", "OfflinePlayer", "Secret Filter"]
updated: 2026-12-24
aliases: []
draft: false
---

**「工具箱」** (Toolbox) in the bottom navigation (introduced in `v3.2.0`) provides three tools: **「离线皮肤包生成」** (Offline Skin Pack Generator), **「导出 Modrinth 整合包」** (Export Modrinth Modpack), and **「整合包转服务端包」** (Convert Modpack to Server Pack, since `v3.3.1`). The first two build client packages for players; the third turns a client modpack into a server pack.

> [!NOTE]
> **Non-destructive & human-only**
> Toolbox operations never modify existing server files. Outputs are cached under `cache\toolbox\` (up to the 24 most recent builds) for browser download or direct local disk saving (host desktop only). Toolbox export actions are hidden from AI Assistant and MCP (though AI can help add mods to the export draft queue). Test exported packs locally with a game client before distributing across third-party launchers.

## Offline Skin Pack Generator {#skin-pack}

Build client skin resource packs for offline-mode servers (`online-mode=false`) so players see custom skins after placing the pack into `.minecraft\resourcepacks\`:

> [!SHOT]
> Capture: 「工具箱 → 离线皮肤包生成」page showing username inputs, 64×64/64×32 skin previews, and slot collision alerts
> Recommended size: 1440×900

- **Two slot assignment modes**:
  - **「按玩家名」** (By Player Name, under **「分配方式」** / Assignment): Computes each player's `OfflinePlayer:<name>` default skin slot across 18 default skins (`1.19.3+`) or 2 default skins (`1.19.2` and earlier).
  - **「按顺序」** (In Order): Replaces default skin textures sequentially without binding specific usernames; slots can also be assigned manually.
- **Collision alerts and skin formats**:
  - When two usernames map to the same default skin slot, the UI alerts you to keep one or switch to **「按顺序」** (In Order).
  - Accepts `64×64` and legacy `64×32` PNG files, automatically expanding `64×32` to `64×64` and clearing solid legacy hat layers.
  - Upload limits: max **2 MB** per PNG, up to **18 skins** per build; versions earlier than Minecraft **1.8** are not supported.
- **Output format**: Generates a `.zip` with matching `pack.mcmeta`, standard folder structure, and SHA-1 checksum.

## Export Modrinth Modpack (`.mrpack`) {#mrpack-export}

Package a client `.mrpack` modpack without bundling server world saves:

> [!SHOT]
> Capture: 「工具箱 → 导出 Modrinth 整合包」page showing the「自选模组 / 从已有服务器导出」toggle under「模组来源」and secret-scrubbing config preview list
> Recommended size: 1440×900

1. **Two mod sources**:
   - **「从已有服务器导出」** (Export from Existing Server): Select an existing Fabric, Forge, NeoForge, Mohist, or Taiyitist (formerly Banner) server to read its `mods` folder (blocked if `mods` is a symlink or directory junction; MineDeck's built-in voice bridge jar is excluded automatically).
   - **「自选模组」** (Pick Mods Yourself, under **「模组来源」** / Mod Source): Use the Toolbox draft queue (independent from the **「新建服务器」** (Create Server) wizard draft), allowing client-only optimization, shader, or minimap mods with automatic resolution of required prerequisites.
2. **Manifest split**:
   - Files matching official Modrinth hashes from allowed origins are written into `modrinth.index.json` (with SHA-1/SHA-512 hashes and client/server `env` flags) for direct launcher downloads.
   - Unmatched custom `.jar` files (keeping original filenames) and selected config folders go into `overrides/`.
3. **Optional `config/` inclusion & secret filtering**:
   - **「一并打包 config/」** (Include `config/`) is off by default. When enabled, MineDeck scans filenames, extensions, and common secret keys to exclude likely passwords, API Keys, bot tokens, database configs, and backups, listing both excluded and included files in the export preview for review before building.

## Convert a Modpack into a Server Pack {#serverpack}

Available since `v3.3.1`, this tool turns a client modpack into a server pack that can host a server. Uploading a modpack, converting it, and downloading the result also work from LAN devices; choosing a local game folder, saving the result into a local folder, and importing it directly as a server only work on the PC running MineDeck:

1. **「选择要转换的整合包」** (Choose the Modpack to Convert): Pick or drop in a Modrinth (`.mrpack`) or CurseForge (`.zip`) modpack (up to 4 GB), or click **「选择客户端游戏文件夹」** (Choose Client Game Folder) to read a local `.minecraft` folder or a launcher's version folder (read-only, nothing is modified).
2. **「确认服务端使用的模组」** (Confirm Mods Used on the Server): MineDeck sorts mods into **「服务端也要的」** (Needed on the Server), **「只给客户端的」** (Client-only; disabled by default by renaming to `.jar.disabled`, not deleted), and **「拿不准的」** (Uncertain), each adjustable one by one; you can also remove pure resource packs and shaders, and promote a save bundled in the modpack to the server world.
3. **「开服验证」** (Launch Verification, optional): Requires accepting the Minecraft EULA first. Installs the server core in a temporary folder inside the cache and starts it once, listening on a local port only, then deletes the temporary folder; you can also click **「跳过验证」** (Skip Verification).
4. **「生成服务端包」** (Build Server Pack): The result can be downloaded or saved to a local folder, or imported directly as a server.

To choose between `.mrpack` modpacks and `.mdpack` handover packs, see [Sharing with Friends — Handover Pack vs. Modpack Export](../networking/share-with-friends.md).
