---
title: World Backups, Restore, and Storage Paths
description: Create manual or live hot backups of world saves, restore safely with automatic pre-restore snapshots, and configure global backup folders and retention limits.
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["Backups", "Restore", "Hot Backup", "backups", "Storage Paths", "Retention", "World & Backups", "level-name"]
updated: 2026-11-18
aliases: []
draft: false
---

Open a server's **「世界与备份 → 备份」** (World & Backups → Backups) tab (excluded on proxies) to create save backups, restore previous snapshots, or delete old archives.

> [!IMPORTANT]
> **Scope boundary**: World backups archive only the world folder and exclude `mods`, `plugins`, and `server.properties`. To preserve mods and configs before major upgrades or migrations, export a [Handover Pack (`.mdpack`)](../server-setup/adopt-and-handover.md).

> [!SHOT]
> Capture: Server details「世界与备份 → 备份」tab showing the current save origin bar, label input,「立即备份世界」button, backup folder path, and backup list with the「还原前自动」tag
> Recommended size: 1440×900

## Instant and Live Hot Backups {#backup}

Click **「立即备份世界」** (Backup World Now) whether the server is stopped or running (optional label supported) to create a `.zip` archive.

- **Live hot backup**: Pauses automatic world saving, compresses the world save, and resumes saving once finished. If the server restarts or stops mid-backup, the in-flight archive is discarded so inconsistent chunk data is never written.
- **Per-volume queuing**: World backups, map-import copies, and archive extractions on the same disk volume queue sequentially; tasks on separate volumes run in parallel.
- **Atomic writes**: Archives write to `.minedeck-backup-<id>.tmp` first and rename on completion, preventing partial files or name collisions.

## Restoring a World Safely {#restore}

To roll back a world save, select an entry in the backup list and click **「还原」** (Restore):

1. If the server is running, the confirmation dialog shows **「停止并还原」** (Stop and Restore). MineDeck sends save and stop commands and performs the restore after exit. The server remains stopped afterward until you click **「启动」** (Start).
2. **Automatic pre-restore backup**: Before overwriting the active save, MineDeck automatically creates one extra snapshot labeled **「还原前自动」** (Auto Before Restore).
3. **Restore path guard (v3.2.9+)**: Before deleting the old save, MineDeck checks target paths and aborts if a directory junction, symlink, external path, archive symlink, or hardlink conflict is detected (the pre-restore snapshot remains preserved).
4. **Default world folder scope**: Even if `level-name` in `server.properties` points outside the server folder, backup and restore operate only on the default `world` folder and do not touch external folders.

## Global Retention Limits and Custom Storage Paths {#storage}

Manage both settings under sidebar **「设置 → 存储位置」** (Settings → Storage Locations) (host desktop only; LAN devices cannot change local paths):

> [!SHOT]
> Capture: Global「设置 → 存储位置」page showing「服务器存放文件夹」,「备份存放文件夹」,「程序数据文件夹」, and the global per-server retention limit control
> Recommended size: 1280×800

- **Backups kept per server**: Defaults to **10** (configurable from **1 to 1000**). When exceeded, new backups prune the oldest `.zip`. This setting applies globally across all servers; [restore points](./map-import.md#restore-points) created when replacing worlds do not count toward this cap and must be deleted manually.
- **Custom 「备份存放文件夹」 (Backup Folder) and 「服务器存放文件夹」 (Servers Folder)**:
  - Changes take effect immediately for newly created servers and newly generated backups.
  - Existing server folders and `.zip` archives in old folders are not moved; MineDeck remembers previous root paths (`roots` / `backupRoots`) so existing servers and backups remain listed, startable, and restorable.
