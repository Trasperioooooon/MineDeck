---
title: Adopt Existing Servers and Handover Packs
description: Adopt an existing local server folder into MineDeck (copied by default, or adopted in place), or transfer a full server via .mdpack Handover Packs.
order: 40
since: v3.1.0
beta: false
featured: false
tags: ["Adopt Server", "Adopt Local Server", "Adopt in Place", "Delete Server", "Remove from List", "Handover Pack", "mdpack", "Export Handover", "Import Handover", "Slim Mode", "Full Mode", "Migrate"]
updated: 2026-12-24
aliases: []
draft: false
---

Adopt an existing local server folder into MineDeck: by default a copy is made in MineDeck's servers folder and the original folder stays untouched, or you can adopt it in place. You can also package an entire server into an `.mdpack` handover archive for another PC running MineDeck.

## Adopt an Existing Server {#adopt}

Open **「新建服务器」** (New Server) in the bottom navigation and choose **「接管本地服」** (Adopt Local Server) on the first step. The steps below cover Windows, where you must use the PC running MineDeck. If you sign in with an access password on Linux, you can only adopt servers under `imports`, and MineDeck copies them first. See [Install on a Linux Server](../getting-started/linux-install.md#differences).

1. Click **「选择服务器文件夹」** (Select Server Folder) and pick the **server folder** itself (the folder containing the server jar, `run.bat`, or `libraries/`), or type its full path below and click **「识别」** (Detect).
2. A read-only scan lists **「启动文件」** (Launch Target) and **「识别结果」** (Detection Result): core and Minecraft version (click **「识别有误？更改」** / Wrong? Change if they are incorrect), the world save, and the current EULA and whitelist state.
3. In the **「放在」** (Place) bar at the bottom, choose **「复制到 MineDeck 的服务器文件夹（原文件夹保持不变）」** (Copy into MineDeck's servers folder, original untouched; the default) or **「在原位置接管」** (Adopt in Place). If the target drive lacks room for a full copy (about 512 MB of headroom is also required), only in-place adoption is available.
4. Click **「下一步」** (Next). Under **「配置服务器参数」** (Configure Server), verify the name, memory, port, and Java runtime, and accept the EULA (not asked again when `eula.txt` is already accepted; proxies have neither a port nor an EULA item). When copying, click **「存储路径」** (Storage Path) to change the destination folder. Finally click **「接管服务器」** (Adopt Server).

> [!SHOT]
> Capture: New Server → 接管本地服 after detection, showing the Launch Target and Detection Result columns and the two placement options in the bottom Place bar
> Recommended size: 1200×800

### Protection and Backup Behavior During Adoption {#adopt-notes}

- **Copy adoption**: The files in the folder are copied into MineDeck's servers folder and then registered; the original folder is neither moved nor modified. The copy is a separate, independent server, and later changes or deletion affect only that copy. Symbolic links and directory junctions are skipped (what they point to does not enter the copy), as is `session.lock`; if mods or worlds are linked into the folder, adopt in place instead, or confirm the copy is complete before doing anything with the original folder.
- **Adopt in place**: Files stay in the original folder, and only that single folder is registered (sibling folders remain excluded).
- **Backup of prior launch scripts**: Before writing `instance.json`, the existing `run.bat` in the adopted folder is saved as `run.before-minedeck.bat` (on Linux, an existing external `run.sh` is saved as `run.before-minedeck.sh`), and Forge/NeoForge `user_jvm_args.txt` is backed up first. Common non-memory JVM flags import into server launch settings, while **flags with spaces or extra custom flags in `run.bat` (such as external auth `-javaagent:...`) are skipped**—the detection result notifies you so you can re-add them under the server's **「设置 → 启动与内存」** (Settings → Startup & Memory).
- **High-risk path guard & port conflicts**: Adopting drive roots, MineDeck's own program/runtime folders, the global backup folder, or already-registered folders is blocked. When the original port is already used by another listed server, MineDeck switches to a free port and says so in the port field; you can also change it manually (only this server's `server-port` is updated).
- **Rollback on failure**: If in-place adoption fails partway, the files written by it are restored; copy adoption never modifies the original folder.
- **Removable drives**: Adopted servers on disconnected external drives hide temporarily at startup and return once the drive is reattached and MineDeck restarts.

## Deleting a Server {#remove-vs-delete}

Stop the server, open the **「···」** menu on its card or detail header, click **「删除服务器…」** (Delete Server…), type the server name, and click **「删除服务器和文件夹」** (Delete Server and Folder).

> [!CAUTION]
> **Since `v3.3.0`, deleting a server also deletes its folder together with the world save inside, and this cannot be undone.** For a server adopted in place, the folder deleted is the original one; for a server adopted by copying, only the copy is deleted and the original folder is unaffected. Existing world backups under `backups\` are not affected.

- **To keep the files**: Copy the whole server folder to another location, or [export a handover pack](#export), before deleting.
- **Remove from List in older versions**: `v3.2.9` and earlier only removed the server from the list by default and kept the folder; the current interface no longer offers this option. A folder removed from the list earlier can still be adopted again, and its name, memory, and schedules are restored automatically.

## Exporting and Importing Handover Packs (`.mdpack`) {#handover}

Package a server's world save, player inventories, mods or plugins, whitelist, and core configs into an `.mdpack` archive (import limit **8 GiB**).

### Export steps {#export}

1. Stop the server completely (packing or importing locks starting and deleting that server).
2. Click **「··· → 导出交接包…」** (Export Handover Pack…) in the server detail header.
3. Choose purpose and mode:
   - **Purpose (「导出用途」)**: **「交给下一任服主」** (Pass to Next Owner) or **「分享给朋友开服」** (Share with a Friend to Host) — identical archive contents, adjusted recipient import instructions.
   - **Full Mode**: Off by default for a slim archive (the recipient re-downloads the server core during import); turn on **「完整模式（一并打包服务端核心）」** (Full Mode, bundle the server core) to include the server core and `libraries/` folder.
4. Under **「导出位置」** (Export Location), type a folder or click **「浏览…」** (Browse…). Left empty, the pack is saved to MineDeck's cache directory; if the last folder level does not exist yet, you are asked whether to **「新建并导出」** (Create Folder & Export). Then click **「开始导出」** (Start Export).

> [!SHOT]
> Capture: Export Handover Pack dialog showing the 「导出用途」 options (Pass to Next Owner / Share with a Friend to Host), the Full Mode switch, the Export Location field, and the password/token warning at the bottom
> Recommended size: 680×720

### Import steps (recipient) {#import}

On another PC running MineDeck (`v3.1.0+`), open **「新建服务器 → 导入交接包」** (New Server → Import Handover Pack), drop in or pick the `.mdpack` without unpacking it, verify the pack purpose, core, version, and world size, click **「下一步」** (Next), set your local name, memory, and port (proxies have no port item), and click **「导入交接包」** (Import Handover Pack). If the import fails or is canceled, click **「返回修改」** (Back to Edit) on the task page; entered values are kept.

### Included vs. Excluded Contents {#handover-rules}

| Included in `.mdpack` | Excluded from `.mdpack` |
| --- | --- |
| World save (including multi-world plugin worlds), accepted `eula.txt` | **Logs & crash reports** (omitted automatically) |
| `server.properties` & core configs (`paper.yml`, `spigot.yml`, etc.) | **JVM flags** (the original flags are listed in the import log; re-enter them under the server's **「设置 → 启动与内存」**) |
| `mods/`, `plugins/`, `config/`, `kubejs/`, `scripts/`, server icon | **Schedules & Crash Auto-Restart toggles** |
| Whitelist, OP list, ban list (including banned IPs), proxy forwarding secrets | **RCON is turned off automatically** (re-enable manually if needed) |
| — | **In-Game AI, AI Companions, & Music Sharing toggles** (re-enable on destination PC) |

> [!CAUTION]
> **Two-Way Privacy and Execution Security**
> - **For senders**: Config files (including RCON, database, and bot tokens) and banned IPs are packed verbatim; rotate any passwords reused elsewhere before exporting, and inform players beforehand.
> - **For receivers**: Bundled mods, plugins, and cores (in Full Mode) execute locally when the server launches; only import `.mdpack` files from trusted sources.

If a server exceeds **8 GiB**, stop it, copy the entire server folder via drive or split archive to the target PC, and adopt it via **「接管本地服」** (Adopt Local Server). See also [Sharing with Friends — Handover Pack vs. Modpack Export](../networking/share-with-friends.md).
