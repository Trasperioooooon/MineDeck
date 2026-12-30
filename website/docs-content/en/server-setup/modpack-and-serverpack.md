---
title: Import Modpacks and Ready-Made Server Packs
description: Import Modrinth or CurseForge modpacks, full PCL or HMCL clients, and ready-made server archives. Resolve missing files under Files Not Installed.
order: 30
since: v3.1.0
beta: false
featured: false
tags: ["Modpack", "mrpack", "CurseForge", "Full Client", "PCL", "HMCL", "MCBBS", "MultiMC", "Prism", "Server Pack", "ServerPackCreator", "Pre-built Server", "Pending Mods", "Files Not Installed", "CurseForge Key", "trustedHosts"]
updated: 2026-12-25
aliases: []
draft: false
---

Open **「新建服务器」** (New Server) in the bottom navigation and choose **「导入整合包」** (Import Modpack) on the first step. You can import Modrinth packs (`.mrpack`), CurseForge packs, full clients, and ready-made server packs (`.zip`). The upload limit is **4 GiB** per file. On Windows, import packs on the PC running MineDeck. The headless Linux build also allows remote administrators to import them.

- **Modrinth modpacks (`.mrpack`)** are detected automatically. MineDeck identifies the loader and Minecraft version, downloads the server files, and lists any files it skipped because the manifest marks them as client-only.
- **CurseForge Modpacks (`.zip`)**: Detects `manifest.json` at the root or nested up to three single-folder levels deep (e.g., `PackName/manifest.json`), routing items into `mods/`, `resourcepacks/`, `shaderpacks/`, and `datapacks/`.
- **Full PCL and HMCL clients (`.zip`)** can be converted directly into servers from `v3.5.0` onward. Zip the entire `.minecraft` folder, a game folder with shared `mods`, or a single version folder. Include the enabled mods. If you installed a modpack in HMCL, you can zip its version folder as it is. Conversion does not support custom clients that require a matching custom server build.
- **Other launcher formats** include MCBBS packs, legacy HMCL packs and HMCL update packs with local files, and MultiMC / Prism game folders with `mmc-pack.json` and local mods. If a pack contains only a remote update manifest, download the files in the launcher first. Then select the game folder or upload it as a ZIP. A launcher bundle can contain a single `modpack.zip` or `modpack.mrpack` at the root or one folder down.
- **Ready-made server packs (`.zip`)** can include an installed server core or just launch scripts with a declared loader and version. See [Ready-Made Server Pack Boundaries](#serverpack). MineDeck supports outer wrapper folders and ignores system files such as `__MACOSX`.

> [!WARNING]
> **Client-only mods** in CurseForge packs can include minimaps and shader menus. A direct import leaves them enabled. For Forge, NeoForge, or Fabric packs, click **「检查客户端模组」** (Check Client Mods) in **「整合包概览」** (Modpack Overview) to review the classifications first. If startup fails, use the [error banner](../troubleshooting/error-banner-index.md#client-only) to identify the file, stop the server, and try another version of that mod first. Click **「停用」** (Disable) on the **「模组」** (Mods) tab only after confirming it is client-only. For large packs, use the author’s **Server Pack** if available.

## Import Flow and CurseForge API Key {#import-flow}

1. Under **「新建服务器 → 导入整合包」** (New Server → Import Modpack), drop in or select a `.mrpack` or `.zip` file. Extract RAR or 7z archives first. On the Windows host, **「选择游戏文件夹」** (Choose Game Folder) and **「从启动器中查找」** (Find in Launchers) open the client folder read-only. If several versions appear under **「客户端版本」** (Client Version), choose one and click **「分析此版本」** (Analyze This Version). If HMCL leaves the game folder unspecified and both the version folder and `.minecraft` contain mods, the same version appears twice. Pick the entry whose suffix matches the folder you use, **「（版本文件夹）」** (version folder) or **「（.minecraft 文件夹）」** (`.minecraft` folder).
2. **Full clients** open in the [server pack converter](../management/toolbox.md#serverpack) automatically. While reviewing the mods, keep **「新建世界」** (New World) or select one singleplayer save under **「服务器世界」** (Server World). Run **「开服验证」** (Launch Verification) or click **「跳过验证」** (Skip Verification). Once the pack is ready, MineDeck returns to **「配置服务器参数」** (Configure Server) without another upload. **For direct imports**, check **「整合包概览」** (Modpack Overview) for file counts by download status, or **「压缩包内容」** (Archive Contents) for files in a ready-made server pack. If some downloads require manual action, **「本地来源文件夹（选填）」** (Local Source Folder, optional) on the Windows host lets MineDeck check the `mods` folder of a client with the same version first. Click **「下一步」** (Next) to continue.
3. Under **「配置服务器参数」** (Configure Server), enter the name, memory, storage path, and port. Accept the Minecraft EULA if the pack has no prior acceptance. Difficulty and game mode keep the server defaults. If you selected a singleplayer save from a full client, you can still change **「服务器简介」** (Server Description) and **「允许飞行」** (Allow Flight) here and **「正版验证」** (Online Mode) in the next step. All three settings take effect when you create the server.
4. Click **「下一步」** (Next). Under **「配置联机与访问」** (Connectivity & Access), choose the connection method, online mode, and whitelist. Click **「导入并创建」** (Import & Create) and follow progress on the task page. If a ready-made server pack includes the author’s `server.properties`, online mode and flight settings come from that file. Your whitelist choice overwrites `white-list`. Proxies (Velocity / Waterfall) have no port, EULA, online mode, or whitelist fields.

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
