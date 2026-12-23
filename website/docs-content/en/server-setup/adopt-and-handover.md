---
title: Adopt Existing Servers and Handover Packs
description: Manage existing local server folders in-place with Adopt Existing Server, or transfer a full server via .mdpack Handover Packs.
order: 40
since: v3.1.0
beta: false
featured: false
tags: ["Adopt Server", "Delete Server", "Remove from List", "Handover Pack", "mdpack", "Export Handover", "Import Handover", "Slim Mode", "Full Mode", "Migrate"]
updated: 2026-12-23
aliases: []
draft: false
---

Bring existing local server folders under MineDeck in-place, or package an entire server into an `.mdpack` handover archive for another PC running MineDeck.

## Adopt an Existing Server {#adopt}

Open **「新建服务器 → 接管已有服务器」** (New Server → Adopt Existing Server; host-only, unavailable from LAN mobile browsers).

1. Select or paste the **server folder** itself (the folder containing the server jar, `run.bat`, or `libraries/`).
2. Click **「识别」** (Detect) for a read-only scan showing detected core, Minecraft version, launch targets, existing `server.properties` port/memory values, and required Java.
3. Verify server name, port, and EULA switch (already accepted `eula.txt` skips the checkbox), then click **「接管这台服务器」** (Adopt This Server).

> [!SHOT]
> Capture: New Server → Adopt Existing Server form after clicking Detect, showing detection notices, core/version/target fields, and the Adopt button
> Recommended size: 1200×800

### Protection and Backup Behavior During Adoption {#adopt-notes}

- **Stays in place**: Files are neither moved nor renamed, and only that single folder is registered (sibling folders remain excluded).
- **Backup of prior launch scripts**: Before writing `instance.json`, existing `run.bat` becomes `run.before-minedeck.bat`, and Forge/NeoForge `user_jvm_args.txt` is backed up first. Common non-memory JVM flags import into server launch settings, while **flags with spaces or extra custom flags in `run.bat` (such as external auth `-javaagent:...`) are skipped**—the summary notifies you so you can re-add them under **「设置 → 启动与内存」** (Settings → Startup & Memory).
- **High-risk path guard & port conflicts**: Adopting drive roots, MineDeck's own program/runtime folders, the global backup folder, or already-registered folders is blocked. Port collisions can be resolved on the confirmation step (updates `server-port` only).
- **Rollback on failure**: If adoption fails partway, newly created files revert cleanly.
- **Removable drives**: Adopted servers on disconnected external drives hide temporarily at startup and return once the drive is reattached and MineDeck restarts.

## Deleting a Server {#remove-vs-delete}

Stop the server, open the **「···」** menu on its card or detail header, click **「删除服务器…」** (Delete Server…), type the server name, and click **「删除服务器和文件夹」** (Delete Server and Folder).

> [!CAUTION]
> **Since `v3.3.0`, deleting a server also deletes its folder together with the world save inside, and this cannot be undone.** For a server adopted in place, the folder deleted is the original one. Existing world backups under `backups\` are not affected.

- **To keep the files**: Copy the whole server folder to another location, or [export a handover pack](#export), before deleting.
- **Remove from List in older versions**: `v3.2.9` and earlier only removed the server from the list by default and kept the folder; the current interface no longer offers this option. A folder removed from the list earlier can still be adopted again, and its name, memory, and schedules are restored automatically.

## Exporting and Importing Handover Packs (`.mdpack`) {#handover}

Package a server's world save, player inventories, mods or plugins, whitelist, and core configs into an `.mdpack` archive (import limit **8 GiB**).

### Export steps {#export}

1. Stop the server completely (packing or importing locks starting and deleting that server).
2. Click **「··· → 导出交接包…」** (Export Handover Pack…) on the server card or header.
3. Choose purpose and mode:
   - **Purpose**: **「交给下一任服主」** (Pass to Next Owner) or **「发给朋友，照着开一台」** (Send to a Friend to Host a Copy) — identical archive contents, adjusted recipient import instructions.
   - **Full Mode**: Leave **「完整模式」** (Full Mode) unchecked by default for a slim archive (recipient re-downloads the server core during import); check **「完整模式」** to bundle the server core and `libraries/` folder.
4. Pick a destination folder (or click **「新建并导出」** / Create Folder & Export if the leaf folder does not exist yet), then click **「导出交接包」** (Export Handover Pack).

> [!SHOT]
> Capture: Export Handover Pack dialog showing the player-data warning, purpose radio options, Full Mode toggle, and destination folder selector
> Recommended size: 680×720

### Import steps (recipient) {#import}

On another PC running MineDeck (`v3.1.0+`), open **「新建服务器 → 导入交接包」** (New Server → Import Handover Pack), pick the `.mdpack` without unpacking it, verify original name, core, version, and world size, set your local name and port, and click **「导入交接包」** (Import Handover Pack). If interrupted or canceled, **「返回修改」** keeps entered form values for re-upload.

### Included vs. Excluded Contents {#handover-rules}

| Included in `.mdpack` | Excluded from `.mdpack` |
| --- | --- |
| World save (including multi-world plugin worlds), accepted `eula.txt` | **Logs & crash reports** (omitted automatically) |
| `server.properties` & core configs (`paper.yml`, `spigot.yml`, etc.) | **Extra JVM flags** (re-enter under **「设置 → 启动与内存」**) |
| `mods/`, `plugins/`, `config/`, `kubejs/`, `scripts/`, server icon | **Schedules & Crash Auto-Restart toggles** |
| Whitelist, OP list, ban list (including banned IPs), proxy forwarding secrets | **RCON is turned off automatically** (re-enable manually if needed) |
| — | **In-Game AI, AI Companions, & Music Sharing toggles** (re-enable on destination PC) |

> [!CAUTION]
> **Two-Way Privacy and Execution Security**
> - **For senders**: Config files (including RCON, database, and bot tokens) and banned IPs are packed verbatim; rotate any passwords reused elsewhere before exporting, and inform players beforehand.
> - **For receivers**: Bundled mods, plugins, and cores (in Full Mode) execute locally when the server launches; only import `.mdpack` files from trusted sources.

If a server exceeds **8 GiB**, stop it, copy the entire server folder via drive or split archive to the target PC, and register it via **「接管已有服务器」** (Adopt Existing Server). See also [Sharing with Friends — Handover Pack vs. Modpack Export](../networking/share-with-friends.md).
