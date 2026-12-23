---
title: Import Modpacks and Ready-Made Server Packs
description: Import Modrinth (.mrpack), CurseForge (.zip), or pre-built Server Pack archives, and handle unresolved items under Files Not Installed.
order: 30
since: v3.1.0
beta: false
featured: false
tags: ["Modpack", "mrpack", "CurseForge", "Server Pack", "Pre-built Server", "Pending Mods", "Files Not Installed", "CurseForge Key", "trustedHosts"]
updated: 2026-12-23
aliases: []
draft: false
---

Open **「新建服务器 → 导入整合包」** (New Server → Import Modpack) to import Modrinth (`.mrpack`), CurseForge (`.zip`), or pre-built Server Pack (`.zip`) archives up to **4 GiB**.

- **Modrinth Modpacks (`.mrpack`)**: Detects loader and Minecraft version automatically, downloads server files, and skips client-only mods while listing them in the import summary.
- **CurseForge Modpacks (`.zip`)**: Detects `manifest.json` at the root or nested up to three single-folder levels deep (e.g., `PackName/manifest.json`), routing items into `mods/`, `resourcepacks/`, `shaderpacks/`, and `datapacks/`.
- **Ready-Made Server Packs (`.zip`)**: Archives without a modpack manifest that contain `mods/`, `plugins/`, `server.properties`, or a server jar (nested wrapper folders supported; macOS `__MACOSX` artifacts ignored).

> [!WARNING]
> **Client Modpacks vs. Server Packs**: Many CurseForge `.zip` packs are built for clients and contain minimap, HUD, or shader menu mods. MineDeck does not pre-strip these during import; if startup crashes, the console [Error Banner](../troubleshooting/error-banner-index.md#client-only) identifies the offending files so you can stop the server and click **「停用」** (Disable) on **「模组」** (Mods). Use the pack author's dedicated **Server Pack** whenever available.

## Import Flow and CurseForge API Key {#import-flow}

1. Open **「新建服务器 → 导入整合包」** (New Server → Import Modpack) and select your local `.mrpack` or `.zip` file.
2. Fill **「名称」** (Name), **「端口」** (Port), **「最大内存」** (Max Memory), and **「存放位置」** (Location); optionally set **「本地来源文件夹（可选）」** (Local Source Folder) to match pre-downloaded local files first.
3. Confirm switches, accept Minecraft's EULA, and click **「导入并创建」** (Import & Create) to monitor downloads and extraction in Tasks.

### CurseForge API Key Notes {#cf-key}

CurseForge's official API requires an API Key for automated downloads:

- If you import CurseForge packs often, apply for an API Key and enter it under **「设置 → 下载与网络 → CurseForge API Key（选填）」** (Settings → Downloads & Network; encrypted locally with Windows DPAPI).
- **Imports proceed without a Key**: Unresolved entries do not fail the import; they move to **「没装上的文件」** (Files Not Installed) and are listed in `未解析模组清单.txt` inside the server folder.
- Modrinth `.mrpack` imports require no API Key.

## Ready-Made Server Pack Boundaries {#serverpack}

Importing a pre-built Server Pack (`.zip`) follows these rules:

- **No core re-download**: Extracts directly as a new server, updates `server-port` and required `log4shell` flags, and preserves packed `online-mode` and `allow-flight` settings.
- **Required contents**: The archive must already contain the server jar and installed libraries (`mods`/`plugins` plus core jar for Fabric/Paper/Vanilla, or installed `libraries/` for Forge/NeoForge).
- Archives containing only a loader installer or first-run script (`start.bat` / `run.sh`) cannot be imported directly; unpack elsewhere, run the setup script until the server boots, and then use [Adopt Existing Servers and Handover Packs](./adopt-and-handover.md).
- **Safe JVM flag filtering**: Safe JVM performance flags (such as garbage-collection and thread-stack tuning) and mod or server `-D` properties from packed launch scripts or `user_jvm_args.txt` are imported automatically, while memory uses the import form value. Flags that load external code, execute commands, write outside the server folder, or alter proxies are excluded, and the import summary lists kept and excluded flags; add any remaining flags under **「设置 → 启动与内存」** (Settings → Startup & Memory).

## Handling "Files Not Installed" Item by Item {#pending}

Entries blocked by missing CurseForge Key, untrusted download domains, missing hashes, non-HTTPS links, or hash mismatches are persisted in `.minedeck/import-pending.json` (plus `导入待决清单.txt`) inside the server folder across restarts.

While unresolved items remain, a persistent alert stays in the server header so you can resolve each entry from **Tasks**, the **header notice**, or **「模组 / 插件 → 整合包里没装上的」** (Mods / Plugins → Files Not Installed):

1. **Skip**: Dismiss for now; skipped entries remain re-openable via local files inside Mods / Plugins (**note**: `Vanilla 原版` lacks a Mods/Plugins tab, so skipped entries on Vanilla cannot be re-opened in-UI).
2. **Local file**: Supply a manually downloaded file or select a folder for filename-matched copy (copied files are marked unverified in task warnings).
3. **Trust host & download**: For `https` URLs with checksums, review the risk notice and confirm download (`config.json` saves the domain under `trustedHosts`; **there is no UI revoke button**, so stop MineDeck and edit `config.json` to remove a trusted host).

> [!SHOT]
> Capture: Files Not Installed window showing the Local File, Trust Download, and Skip actions on each row, plus Batch Match from Folder and Skip All at the top
> Recommended size: 1200×720

Additional boundaries:

- **Target protection**: Pending items cannot overwrite world saves or `server.properties`.
- **Retries & registration**: Network errors during download preserve cached files for retries; the server enters your server list only after setup completes.
- **Datapacks**: Datapacks written into `datapacks/` do not alter enable states inside existing world saves.
- **Windows filename rules**: Reserved device names (`CON`, `COM1`, etc.), trailing dots/spaces, and case-collision duplicates are filtered or resolved and logged in task output.
