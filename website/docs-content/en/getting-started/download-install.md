---
title: Download & Install
description: Choose stable or beta builds, verify SHA-256 checksums, pass Windows SmartScreen, and apply updates.
order: 10
since: v3.0.0
beta: false
featured: true
tags: ["download", "install", "SmartScreen", "SHA-256", "upgrade", "AutoMCHUB", "release channel"]
updated: 2026-12-24
aliases: []
draft: false
---

This page covers the **64-bit Windows** version of MineDeck, a single portable executable with no installer. The interface is in Simplified Chinese and runs inside Windows WebView2 (falling back to your default browser if WebView2 is absent). Starting with `v3.5.0`, stable releases also include a headless Linux build. See [Install on a Linux Server](./linux-install.md).

## Release channels {#channel}

| Channel | Intended use | Download & update behavior |
| --- | --- | --- |
| **Stable** | Everyday hosting and long-running worlds | Select the stable build on the [Download](/download/) page (choose the China mirror or the GitHub link). |
| **Beta** | Early testing of upcoming changes | Listed separately on the Download page when newer than stable. Run betas in a separate empty folder and back up existing servers first. |

> [!TIP]
> Starting in `v3.2.0`, switch channels with **「更新渠道」** (Update Channel) under **「设置 → 关于与其他」** (Settings → About & Others): **「跟随当前版本」** (Follow current version, the default), **「稳定版」** (Stable), or **「最新版」** (Latest, including betas). Builds at or before `v3.2.0-beta.2` must be replaced manually.

## Download and folder placement {#download-and-folder-placement}

1. Download `MineDeck.exe` from the [Download](/download/) page (the mirror binary matches GitHub Releases). If the mirror lacks the file, select the GitHub link manually.
2. Create a dedicated empty folder (such as `D:\Games\MineDeck\`) and move `MineDeck.exe` into it.

> [!NOTE]
> By default, `servers`, `backups`, `runtimes` (portable Java and tunnel clients), `cache`, `logs`, and configuration JSON files are created beside `MineDeck.exe`. Do not run it directly from Desktop or Downloads.

## Verify the SHA-256 checksum {#verify}

Open PowerShell inside the folder holding `MineDeck.exe`, run the command below, and match the output against the Download page or release page:

```powershell
Get-FileHash .\MineDeck.exe -Algorithm SHA256
```

The `Hash` value (case-insensitive) must match the published SHA-256 checksum.

## Passing Windows SmartScreen {#smartscreen}

Because `MineDeck.exe` has no commercial code signature, Windows Defender SmartScreen may display "Windows protected your PC" on first launch. After confirming the source and SHA-256 hash:

1. Click **More info** on the SmartScreen prompt.
2. Click **Run anyway** to open MineDeck.

> [!SHOT]
> Capture: Windows Defender SmartScreen dialog after clicking "More info" with the "Run anyway" button visible
> Recommended size: 640×460

> [!WARNING]
> When starting a Minecraft server for the first time, Windows Firewall may ask for network access. Select the appropriate network profile and click **Allow access**, or LAN friends cannot connect.

## Upgrading from AutoMCHUB (v2.6.1 or earlier) {#upgrading-from-automchub-v2-6-1-or-earlier}

MineDeck was named AutoMCHUB prior to `v3.0.0`. Because the executable filename changed, the legacy updater cannot locate `MineDeck.exe`:

1. Stop all running servers and exit the old program.
2. Place the new `MineDeck.exe` into the folder holding `AutoMCHUB.exe` and double-click to launch. Existing servers, portable Java runtimes, and settings remain intact.
3. Confirm normal startup, then delete `AutoMCHUB.exe`.
4. Previous startup entries are removed automatically; re-enable **「开机自动启动 MineDeck」** (Launch MineDeck at Sign-in) under **「设置 → 关于与其他」** (Settings → About & Others) if needed.

## Updating inside MineDeck {#updating-inside-minedeck}

Applying an update requires stopping all running servers.

1. Open **「设置 → 关于与其他」** (Settings → About & Others) and click **「检查更新」** (Check for Updates).
2. When a new version is found, click **「下载更新」** (Download Update); MineDeck verifies the download against official `SHA256SUMS`. Then click **「重启并更新」** (Restart & Update) to replace the executable and restart. If servers are running you are asked first; confirming **「停止服务器并更新」** (Stop Servers & Update) saves the worlds, stops the servers, and then updates.

Next: [Create a Server](../server-setup/create-server.md) and [FAQ](../faq/general-faq.md).
