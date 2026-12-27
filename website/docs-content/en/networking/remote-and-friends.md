---
title: Phone & LAN Remote Admin vs. Friends Joining
description: Manage MineDeck from a phone or tablet browser over LAN while keeping host-only actions isolated, plus a pre-join checklist for friends.
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["Remote Admin", "QR Code", "Access Password", "LAN Management", "Friend Checklist", "Joining", "Security Boundary"]
updated: 2026-12-24
aliases: []
draft: false
---

**「设置 → 手机远程管理」** (Settings → Phone Remote Management) opens the MineDeck web dashboard on a phone or secondary computer over LAN; it is not the server address players enter in Minecraft. Send friends your [LAN Connect Address](./lan-and-ports.md) or [Tunnel Public Address](./tunnels-and-accounts.md) to join the game.

## Enabling Phone & LAN Remote Management {#remote-admin}

These steps apply to Windows. For the headless Linux build, see [First-Time Setup](../getting-started/linux-install.md#setup). On the host PC, open **「设置 → 手机远程管理」** (Settings → Phone Remote Management).

1. Set and save an access password (stored locally as a `bcrypt` hash, never plaintext).
2. Enable **「开启手机远程管理」** (Enable Phone Remote Management) and **restart MineDeck once** (listening on `0.0.0.0` takes effect after restart; disabling takes effect immediately and invalidates active LAN sessions).
3. Reopen this settings page after restarting to scan the QR code or open the LAN URL from a phone on the same router or Wi-Fi.

> [!SHOT]
> Capture: Settings → Phone Remote Management after enabling and restarting, showing the enabled toggle, password row, QR code, and LAN dashboard URL
> Recommended size: 1100×720

### Host-Only vs. Remote Browser Actions {#remote-bounds}

On Windows, even with a valid access password, actions touching host filesystem paths or sensitive credentials remain restricted to the host PC (read-only or hidden in remote browsers):

- **Host-only (blocked over LAN)**: Changing **「存储位置」** (Storage) paths, registering local Java paths, **「接管本地服」** (Adopt Local Server), resolving local-path pending items, saving Toolbox exports straight to host folders, picking host folders in **「换地图」** (Replace World; `.zip` uploads remain available), modifying AI provider settings and keys, toggling/resetting MCP tokens, and connecting/disconnecting OpenFrp or SakuraFrp platform accounts or creating/importing platform tunnels. Webhook secret paths are masked as `***`.
- **Allowed over LAN**: Viewing servers, starting/stopping/restarting, sending console commands, editing Common/All Properties, switching existing Java and memory, toggling/deleting/uploading `.jar` mods, creating/restoring backups, checking configured tunnel statuses, uploading, converting and downloading packs in the Toolbox, and using the AI Assistant (when **「局域网可用 AI 助手」** is enabled).

- **File permissions for LAN devices** (since `v3.5.0`): Whether LAN devices can use the **「文件」** (Files) tab on a server's detail page is decided by two switches under **「局域网设备的文件权限」** (File Permissions for LAN Devices) on this page, **「浏览和下载文件」** (Browse & Download Files) and **「上传、修改和删除文件」** (Upload, Modify & Delete Files). Both are off by default. Only local users and, on Linux, remote administrators can change them. Uploading a plugin or mod lets it run when the server starts, so enable this only on a trusted network.

> [!CAUTION]
> LAN dashboard access lets remote users start/stop servers, add plugins, and edit JVM flags (which executes programs on the host PC). Share the access password only with trusted co-admins.

Starting with `v3.5.0`, phones and tablets use the same interface as computers. The layout switches to a single column when the browser is narrower than 1024 pixels. After an upgrade from `v3.3.x`, previously signed-in LAN devices must sign in again with the access password. The layout supports landscape mode and bottom safe areas in Android browsers. Report any overlapping elements in iPhone Safari on the [Feedback page](/feedback/).

## Pre-Join Checklist for Friends {#friends-checklist}

Share these four details with friends before they join:

1. **Minecraft version & loader**: e.g., Java Edition `1.21.1` with `NeoForge` (Vanilla clients join Vanilla and pure plugin servers directly).
2. **Required client mods**:
   - **Modded servers**: Clients need matching mods (export via [Toolbox `.mrpack`](../management/toolbox.md); compare methods in [Sharing with Friends](./share-with-friends.md)).
   - **AI Companions enabled**: Everyone who joins, including the host, must install the matching Companion Mod `.jar` on their clients (see [AI Companions](../in-game/companion-mod.md)).
   - **Music Sharing enabled**: Friends need matching `Simple Voice Chat` (not the bridge mod) to hear shared audio (see [Music Sharing](../in-game/music-sharing.md)).
3. **Connect address**: Send `LAN_IP:Port` on the same LAN, or the tunnel's public address over the Internet.
4. **Whitelist username**: If whitelist is enabled under **「玩家」** (Players), add exact Minecraft usernames beforehand (case-sensitive in offline mode).
