---
title: World Backups, Restore, and Storage Paths
description: Create manual or live hot backups of world saves, restore safely with automatic pre-restore snapshots, and configure global backup folders and retention limits.
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["Backups", "Restore", "Hot Backup", "backups", "Storage Paths", "Retention", "World & Backups", "level-name"]
updated: 2026-12-24
aliases: []
draft: false
---

Open a server's **「世界与备份 → 备份」** (World & Backups → Backups) tab (excluded on proxies) to create save backups, restore, download, or delete existing ones, and turn on automatic backup.

> [!IMPORTANT]
> **Scope boundary**: World backups archive only the world folder and exclude `mods`, `plugins`, and `server.properties`. To preserve mods and configs before major upgrades or migrations, export a [Handover Pack (`.mdpack`)](../server-setup/adopt-and-handover.md).

> [!SHOT]
> Capture: Server details「世界与备份 → 备份」tab showing the current save origin bar, label input,「立即备份存档」button, the「自动备份」switch, and backup list with the「还原前自动」and「定时」tags
> Recommended size: 1440×900

## Instant and Live Hot Backups {#backup}

Click **「立即备份存档」** (Back Up Save Now) whether the server is stopped or running (optional backup label supported) to create a `.zip` archive.

- **Live hot backup**: Pauses automatic world saving, compresses the world save, and resumes saving once finished. If the server restarts or stops mid-backup, the in-flight archive is discarded so inconsistent chunk data is never written.
- **Per-volume queuing**: World backups, map-import copies, and archive extractions on the same disk volume queue sequentially; tasks on separate volumes run in parallel.
- **Automatic backup**: With **「自动备份」** (Automatic Backup) on, the save is backed up once a day at `04:00`; change the time on the **「定时任务」** (Schedules) tab. Turning it off removes all of this server's scheduled backup tasks (including backup tasks you added yourself and Hourly Save) and leaves existing backups untouched. Backups created by schedules carry the **「定时」** (Scheduled) tag.
- **Download a backup**: Click **「下载备份」** (Download Backup) on a backup entry to save a `.zip` copy elsewhere.
- **Atomic writes**: Archives write to `.minedeck-backup-<id>.tmp` first and rename on completion, preventing partial files or name collisions.

## Restoring a World Safely {#restore}

To roll back a world save, select an entry in the backup list and click **「还原」** (Restore):

1. If the server is running, the confirmation dialog shows **「停止并还原」** (Stop and Restore; **「还原存档」** / Restore Save when it is already stopped). MineDeck sends save and stop commands and performs the restore after exit. The server remains stopped afterward until you click **「启动」** (Start).
2. **Automatic pre-restore backup**: Before overwriting the active save, MineDeck automatically creates one extra snapshot labeled **「还原前自动」** (Auto Before Restore).
3. **Restore path guard (v3.2.9+)**: Before deleting the old save, MineDeck checks target paths and aborts if a directory junction, symlink, external path, archive symlink, or hardlink conflict is detected (the pre-restore snapshot remains preserved). **Versions after `v3.5.0-beta.7`** run the checks before the pre-restore snapshot is created and add a few more: absolute paths, `..`, paths with a colon or ending in a dot or space inside the archive, password-protected archives, and a regular file or link sitting where the world folder should be. When a restore is aborted, no pre-restore snapshot is created and the current save is left untouched.
4. **World-only restore (versions after `v3.5.0-beta.7`)**: When you restore an archive of a whole server folder that you placed in the backup folder yourself, MineDeck takes only the world out of it and puts it under the current world name. The archive's `server.properties`, player lists, mods, and configs do not overwrite existing files; the console reports how many files were skipped. If `level-name` was changed after the backup, the world goes under the current name. Archives with several worlds, or none that can be identified, are not restored.
5. **Default world folder scope**: Even if `level-name` in `server.properties` points outside the server folder, backup and restore operate only on the default `world` folder and do not touch external folders.

## Global Retention Limits and Custom Storage Paths {#storage}

Manage both settings under **「设置 → 存储位置」** (Settings → Storage Locations) (host desktop only; LAN devices cannot change local paths):

> [!SHOT]
> Capture: Global「设置 → 存储位置」page showing「服务器存放文件夹」,「备份存放文件夹」,「程序数据文件夹」, and the two retention rows below,「每台服务器手动备份保留份数」and「每台服务器定时备份保留份数」
> Recommended size: 1280×800

- **Retention**: Manual and scheduled backups are counted separately and never crowd each other out; both limits are configurable from **1 to 1000** and apply globally across all servers.
  - **「每台服务器手动备份保留份数」** (Manual backups kept per server): Defaults to **10**. Covers **「立即备份存档」**, backups created by the AI Assistant, and automatic pre-restore backups; when exceeded, a new backup prunes the oldest manual one.
  - **「每台服务器定时备份保留份数」** (Scheduled backups kept per server): Defaults to **24** (about one day at one backup per hour). After upgrading from an older version in which the backup limit was above 24, the earlier number is kept; from then on the two limits are independent, and raising the manual limit does not raise the scheduled one. Covers backups created by schedules; when exceeded, the oldest scheduled backup is pruned.
  - [Restore points](./map-import.md#restore-points) created when replacing worlds count toward neither limit and must be deleted manually.
- **Custom 「备份存放文件夹」 (Backup Folder) and 「服务器存放文件夹」 (Servers Folder)**:
  - Changes take effect immediately for newly created servers and newly generated backups.
  - Existing server folders and `.zip` archives in old folders are not moved; MineDeck remembers previous root paths (`roots` / `backupRoots`) so existing servers and backups remain listed, startable, and restorable.
