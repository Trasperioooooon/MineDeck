---
title: Import Modpacks and Ready-Made Server Packs
description: Import Modrinth (.mrpack), CurseForge (.zip), or pre-built Server Pack archives, and handle unresolved items under Files Not Installed.
order: 30
since: v3.1.0
beta: false
featured: false
tags: ["Modpack", "mrpack", "CurseForge", "Server Pack", "ServerPackCreator", "Pre-built Server", "Pending Mods", "Files Not Installed", "CurseForge Key", "trustedHosts"]
updated: 2026-12-24
aliases: []
draft: false
---

Open **「新建服务器」** (New Server) in the bottom navigation and choose **「导入整合包」** (Import Modpack) on the first step to import Modrinth (`.mrpack`), CurseForge (`.zip`), or pre-built Server Pack (`.zip`) archives up to **4 GiB**. On Windows, import modpacks on the PC running MineDeck. The headless Linux build also allows remote administrators to import them.

- **Modrinth Modpacks (`.mrpack`)**: Detects loader and Minecraft version automatically, downloads server files, and skips client-only mods while listing them in the import summary.
- **CurseForge Modpacks (`.zip`)**: Detects `manifest.json` at the root or nested up to three single-folder levels deep (e.g., `PackName/manifest.json`), routing items into `mods/`, `resourcepacks/`, `shaderpacks/`, and `datapacks/`.
- **Ready-Made Server Packs (`.zip`)**: Archives without a modpack manifest that contain `mods/`, `plugins/`, `server.properties`, or a server jar (nested wrapper folders supported; macOS `__MACOSX` artifacts ignored). Server packs that ship only launch scripts without an installed loader can also be imported directly when the pack declares its loader and version; see [below](#serverpack).

> [!WARNING]
> **Client Modpacks vs. Server Packs**: Many CurseForge `.zip` packs are built for clients and contain minimap, HUD, or shader menu mods. MineDeck does not pre-strip these during import; if startup crashes, the console [Error Banner](../troubleshooting/error-banner-index.md#client-only) identifies the offending files so you can stop the server and click **「停用」** (Disable) on **「模组」** (Mods). Use the pack author's dedicated **Server Pack** whenever available.

## Import Flow and CurseForge API Key {#import-flow}

1. Open **「新建服务器 → 导入整合包」** (New Server → Import Modpack) and drop in or pick your local `.mrpack` or `.zip` file. After the upload, MineDeck detects the core and version: for a modpack, **「整合包概览」** (Modpack Overview) lists how many files will be downloaded, how many client-only files are skipped automatically, and how many need manual handling; for a ready-made server pack, **「压缩包内容」** (Archive Contents) lists the files in the archive.
2. When the result shows the notice "N 个文件无法自动下载，导入完成后可逐项处理" (N files cannot be downloaded automatically), you can click **「本地来源文件夹（选填）」** (Local Source Folder, optional) and point to an existing client `mods` folder of the same version to match files from it first.
3. Click **「下一步」** (Next). Under **「配置服务器参数」** (Configure Server), fill in the name, memory, storage path, and port, and accept Minecraft's EULA (not asked again when a ready-made server pack has already accepted it). Difficulty and default game mode keep the server defaults; when a ready-made server pack ships its own `server.properties`, allow-flight follows the packed setting.
4. Click **「下一步」** (Next) again. Under **「配置联机与访问」** (Connectivity & Access), choose the connection method, online-mode verification, and whitelist, then click **「导入并创建」** (Import & Create) and follow downloads and extraction on the task page. When a ready-made server pack ships its own `server.properties`, online mode follows the packed setting and cannot be changed here, whereas the whitelist switch always follows the choice made in this step and overwrites the packed `white-list` value. When the ready-made server pack is a proxy (Velocity / Waterfall), there are no port, EULA, online mode, or whitelist items.

### CurseForge API Key Notes {#cf-key}

CurseForge's official API requires an API Key for automated downloads:

- If you import CurseForge packs often, apply for an API Key and enter it under **「设置 → 下载与网络 → CurseForge API Key（选填）」** (Settings → Downloads & Network; encrypted locally, using DPAPI on Windows).
- **Imports proceed without a Key**: The detection result states how many files cannot be downloaded automatically and offers a **「去设置」** (Go to Settings) shortcut. These entries do not fail the import; they move to **「没装上的文件」** (Files Not Installed) and are listed in `未解析模组清单.txt` inside the server folder.
- Modrinth `.mrpack` imports require no API Key.

## Ready-Made Server Pack Boundaries {#serverpack}

Importing a pre-built Server Pack (`.zip`) follows these rules:

- **No core re-download for packs with an installed core**: Extracts directly as a new server and updates `server-port` and required `log4shell` flags; packed `online-mode` and `allow-flight` settings are preserved, and the whitelist switch is written as chosen during import.
- **Packs with an installed core**: When the archive already contains the installed core and libraries (a server jar for Fabric/Paper/Vanilla, or an installed `libraries/` folder for Forge/NeoForge), the detection result is labeled **「现成服务端」** (Ready-Made Server).
- **Script-only server packs**: When the archive has no installed core but its `variables.txt`, or the `manifest.json` generated by ServerPackCreator, declares the Minecraft version, loader, and loader version, the result is labeled **「服务端包（加载器导入时安装）」** (Server Pack, loader installed at import). During import MineDeck first downloads and installs Forge, NeoForge, or Fabric at the declared version (network required) and then extracts the packed files, so you do not need to run the pack's launch script first. For Fabric a missing loader version means the recommended version is installed; Forge and NeoForge must declare a version.
- **Packs that cannot be imported directly**: Archives with neither an installed core nor a declared loader; packs declaring Quilt; and packs declaring NeoForge of the Minecraft `1.20.1` generation (MineDeck installs NeoForge from `1.20.2` onward). In the first two cases, unpack the archive, run its script until the loader is installed, and then use [Adopt Existing Servers and Handover Packs](./adopt-and-handover.md).
- **Safe JVM flag filtering**: Safe JVM performance flags (such as garbage-collection and thread-stack tuning) and mod or server `-D` properties from packed launch scripts or `user_jvm_args.txt` are imported automatically, while memory uses the import form value. Flags that load external code, execute commands, write outside the server folder, or alter proxies are excluded, and the import summary lists kept and excluded flags; add any remaining flags under **「设置 → 启动与内存」** (Settings → Startup & Memory).

## Handling "Files Not Installed" Item by Item {#pending}

Entries blocked by missing CurseForge Key, untrusted download domains, missing hashes, non-HTTPS links, or hash mismatches are persisted in `.minedeck/import-pending.json` (plus `导入待决清单.txt`) inside the server folder across restarts.

While entries remain uninstalled or skipped, a persistent notice stays in the server header. Resolve them from **Tasks**, or click **「处理」** (Handle) in the notice in the **server header** or on the **「模组」「插件」** (Mods / Plugins) tab:

1. **Skip**: Dismiss for now; skipped entries can be reopened from the same place later and installed from a local file.
2. **Local file**: Click **「本地文件」** (Local File), enter the path of a manually downloaded file or a local folder, and click **「应用」** (Apply) for a filename-matched copy (copied files are marked unverified in task warnings); **「从文件夹批量匹配」** (Batch Match from Folder) at the top matches several files at once.
3. **Trust host & download**: For `https` URLs with checksums, click **「信任下载」** (Trust Download), read the notice, and click **「确认信任并下载」** (Trust and Download). The site is added to **「设置 → 下载与网络 → 信任的下载站点」** (Settings → Downloads & Network → Trusted Download Sites), where it can be removed.

> [!SHOT]
> Capture: Files Not Installed window showing the Local File, Trust Download, and Skip actions on each row, plus Batch Match from Folder and Skip All at the top
> Recommended size: 1200×720

Additional boundaries:

- **Target protection**: Pending items cannot overwrite world saves or `server.properties`.
- **Retries & registration**: Network errors during download preserve cached files for retries; the server enters your server list only after setup completes.
- **Datapacks**: Datapacks written into `datapacks/` do not alter enable states inside existing world saves.
- **Windows filename rules**: Reserved device names (`CON`, `COM1`, etc.), trailing dots/spaces, and case-collision duplicates are filtered or resolved and logged in task output.
