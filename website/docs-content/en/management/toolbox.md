---
title: Toolbox — Offline Skin Packs, Modpack Export, and Server Pack Conversion
description: Build offline skin packs, export .mrpack files, or convert modpacks and full PCL or HMCL clients into server packs without modifying existing servers.
order: 70
since: v3.2.0
beta: false
featured: false
tags: ["Toolbox", "Offline Skin Pack", "Skins", "Resource Pack", "mrpack", "Modpack Export", "Server Pack", "Full Client", "PCL", "HMCL", "Client-only Mods", "OfflinePlayer", "Secret Filter"]
updated: 2026-12-25
aliases: []
draft: false
---

**「工具箱」** (Toolbox) in the bottom navigation (introduced in `v3.2.0`) provides three tools: **「离线皮肤包生成」** (Offline Skin Pack Generator), **「导出 Modrinth 整合包」** (Export Modrinth Modpack), and **「整合包转服务端包」** (Convert Modpack to Server Pack, since `v3.3.1`). The first two build client packages for players; the third turns a client modpack into a server pack.

> [!NOTE]
> **Non-destructive & human-only**
> Toolbox leaves existing server files unchanged. The `cache\toolbox\` folder holds up to 24 recent skin pack and `.mrpack` exports. Server packs are cached separately for each conversion. You can download the files in your browser or save them directly to a folder on the Windows host. Toolbox export actions are hidden from AI Assistant and MCP (though AI can help add mods to the export draft queue). Test exported packs locally with a game client before distributing across third-party launchers.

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

**「整合包转服务端包」** (Convert Modpack to Server Pack) has been available since `v3.3.1`. Since `v3.5.0`, it also accepts full clients from launchers such as PCL and HMCL. It supports Forge, NeoForge, and Fabric. LAN devices can upload, convert, and download packs. Users on the Windows host and remote administrators of the headless Linux build can also import the result directly as a server.

1. Under **「选择要转换的整合包」** (Choose the Modpack to Convert), select or drop in a full client ZIP or a Modrinth, CurseForge, MCBBS, legacy HMCL, or HMCL update pack (upload limit **4 GiB**). MultiMC / Prism game folders also work. See [supported formats](../server-setup/modpack-and-serverpack.md). On the Windows host, use **「选择客户端游戏文件夹」** (Choose Client Game Folder) or **「从启动器中查找」** (Find in Launchers) to open `.minecraft` or a version folder read-only. **「本机文件路径」** (Local File Path) reads a `.zip` or `.mrpack` directly. If several versions are listed, select one and click **「分析此版本」** (Analyze This Version). If any version details are missing, choose from the available options.
2. Under **「确认服务端使用的模组」** (Confirm Server Mods), review **「服务端也要的」** (Needed on the Server), **「只给客户端的」** (Client-only), and **「拿不准的」** (Uncertain). MineDeck disables client-only mods by default and keeps them as `.jar.disabled` files in the server pack. On older Forge versions such as `1.12.2`, this also applies if Forge tries to load a mod’s main class marked `@SideOnly(CLIENT)`. MineDeck rechecks dependencies whenever you toggle a mod. If a missing download has a filename and SHA-1 checksum, click **「本地补齐」** (Fill from Local Files) on the Windows host and select the `mods` folder of a client with the same version. Only `.jar` files matching both are accepted. Review the classifications again after analysis. You can remove resource-only packs and shaders. For a full client, keep **「新建世界」** (New World) or choose one singleplayer save under **「服务器世界」** (Server World). The pack excludes that save’s `playerdata`, `stats`, and `advancements` folders.
3. **「开服验证」** (Launch Verification, optional): Requires accepting the Minecraft EULA first. Installs the server core in a temporary folder inside the cache and starts it once, listening on a local port only, then deletes the temporary folder; you can also click **「跳过验证」** (Skip Verification).
4. Click **「生成服务端包」** (Build Server Pack), then choose **「下载服务端包」** (Download Server Pack) or **「直接导入为服务器」** (Import Directly as a Server). The Windows host also offers **「存入本机文件夹」** (Save to Local Folder). If you selected a singleplayer save from a full client, you can still change **「正版验证」** (Online Mode), **「允许飞行」** (Allow Flight), and **「服务器简介」** (Server Description) during import. The settings take effect when you create the server.

To choose between `.mrpack` modpacks and `.mdpack` handover packs, see [Sharing with Friends — Handover Pack vs. Modpack Export](../networking/share-with-friends.md).
