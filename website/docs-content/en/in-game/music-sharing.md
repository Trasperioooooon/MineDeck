---
title: Music Sharing and Simple Voice Chat Bridge
description: Broadcast host PC audio as 48 kHz 16-bit mono PCM to players via Simple Voice Chat and MineDeck's bridge mod, covering Win11/Win10 capture and UDP voice tunnels.
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["Music Sharing", "Simple Voice Chat", "SVC", "voicebridge", "UDP", "Voice Tunnel", "voice_host", "Win11", "Win10"]
updated: 2026-12-24
aliases: []
draft: false
---

**「音乐共享」** (Music Sharing) captures audio from the host PC, encodes it into 48 kHz 16-bit mono PCM (20 ms per frame), sends it locally to the `minedeck-voicebridge` server mod, and broadcasts it through **Simple Voice Chat (SVC)** to connected players with SVC installed. Players can adjust volume or mute the music stream independently in SVC's in-game menu.

![Music Sharing control panel and preflight checklist (captured in v2.9.0-beta.1)](../../../../docs/images/06-music.png)

> [!NOTE]
> **Compatibility and Control Boundaries**
> - **Supported cores & versions**: Music Sharing is available on Windows with **`NeoForge 1.20.5+`**, **`Forge 1.20.1+`**, and **`Mohist 1.20.1+`** only. `Fabric` and `Taiyitist` (formerly Banner) have no bridge mod and hide this tab under **「扩展」** (Extensions).
> - **Network compatibility**: Multi-client playback over OpenFrp UDP voice relays remains under ongoing real-world verification.
> - **Host-only broadcast start**: Only one server may broadcast at a time, and **「开始广播」** (Start Broadcast) is restricted to the host desktop (hidden from AI Assistant and MCP; LAN devices may only stop an active broadcast).

## Step 1: Pass the Page Checklist {#checklist}

Open **「扩展 → 音乐共享」** (Extensions → Music Sharing) and satisfy all items in **「检查清单」** (Checklist) before broadcasting:

1. **Simple Voice Chat (SVC)**: Must be installed on the server. Click **「安装」** (Install) to fetch the matching Modrinth build, then restart the server. Friends who want to listen must also install the same version of SVC on their client (without MineDeck's bridge mod).
2. **Bridge Mod (`minedeck-voicebridge`)**: Bundled at version `0.2.0`. Click **「安装」** (Install) to write and SHA-256 verify it inside the `mods` folder, then restart. If an environment fails annotation discovery, click **「切换为备用加载方式」** (Switch to Alternate Loader) to use the `javafml` variant.
3. **UDP Voice Port and Tunneling**: SVC requires its own UDP port.
   - Over LAN, allow that UDP port through Windows Firewall.
   - Over FRP tunnels, create a voice tunnel on the server's **「联机」** (Connectivity) tab (when no tunnel is configured, the **「远程语音」** / Remote Voice row on this page offers a **「去联机」** / Go to Connectivity shortcut); see [Tunnels and Platform Accounts](../networking/tunnels-and-accounts.md#bind) for the steps. When started, MineDeck writes the tunnel endpoint into SVC's `voice_host` automatically unless a custom value was set via **「更多」→「手动填写 voice_host…」** (More → Enter voice_host Manually…) in the **「远程语音」** row; clear that value and save to cancel the manual setting.

## Step 2: Select Audio Source, Exclude Host Echo, and Broadcast {#broadcast}

> [!SHOT]
> Capture: Updated「扩展 → 音乐共享」audio source list with live level meters and active broadcast status card
> Recommended size: 1280×720

- **Windows 11 (per-app capture)**: Pick a single active audio application (such as a media player or browser) to capture only that process and its child processes; Windows system sounds, MineDeck itself, and Minecraft processes are excluded automatically.
- **Windows 10 (system-wide loopback)**: Captures the entire PC audio mix, including game sound and voice chat. Clicking **「开始广播（整机录音）」** (Start Broadcast — System Audio) prompts for acknowledgment on first use.
- **Prevent hearing yourself twice**: When playing on the same PC hosting music, enter your username or UUID (comma-separated for multiple) under **「我在游戏里的名字」** (My In-Game Name). Within `2 seconds` without restarting, the bridge mod excludes your account from receiving the broadcast.

> [!TIP]
> Silence exceeding `100 ms` between tracks suppresses packet transmission; stopping the server or closing MineDeck halts any active broadcast before shutting down the server.
