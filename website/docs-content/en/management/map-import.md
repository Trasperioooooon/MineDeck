---
title: Create from an Existing World and Replace Maps
description: Launch a new server from an existing Java Edition map or safely swap an existing server's active world save with step-by-step restore points.
order: 50
since: v3.2.0
beta: false
featured: false
tags: ["Replace World", "Existing World", "World Import", "World & Backups", "Restore Points", "Revert World", "Retry Recovery", "level.dat", "Singleplayer Save"]
updated: 2026-12-25
aliases: []
draft: false
---

Import a downloaded map, a singleplayer save (a specific folder under `.minecraft\saves\`), or an older server world using two entry points:

- **Create a new server**: Open **「新建服务器 → 导入地图存档」** (New Server → Import Map Save). MineDeck scans the map first and pre-selects the version the map was saved in: the same version when the chosen core offers it, otherwise the closest newer version, rather than jumping to the latest release. The core defaults to Paper and can be changed. On the PC running MineDeck you can also click **「从启动器中查找」** (Find in Launchers) to list singleplayer saves from the official launcher, HMCL, PCL, and similar launchers and pick one directly.
- **Replace an existing server's world save**: Open **「世界与备份 → 换地图」** (World & Backups → Replace World) and, under **「替换当前存档」** (Replace Current Save), drop in a map archive, or type the path of a map folder or ZIP and click **「检测」** (Detect).

> [!NOTE]
> **Selection and access rules**: On the host PC, you can pick an uncompressed world folder or a `.zip` archive; over Phone & LAN Remote Management, only `.zip` uploads (up to **8 GB**) are accepted. Map replacement, rollback, and restore-point deletion are human-only actions; AI Assistant and MCP can inspect status only.

## Supported vs. Blocked Formats {#formats}

MineDeck detects `level.dat` and standard Java world layouts regardless of folder names or nested wrapper folders inside an archive (if a `.zip` contains multiple maps, MineDeck lists them for selection):

| Input Type | Status | Handling |
| --- | --- | --- |
| Complete Java Edition world folder or `.zip` (with `level.dat`, pre/post-26.1 vanilla or Bukkit/Paper 3-folder layout) | **Supported** | Scanned, previewed, and imported |
| `.mcworld` or mobile / console / Bedrock saves | Not supported | Incompatible format; renaming extensions does not convert Bedrock saves |
| `.schem` / `.schematic` / `.litematic` schematics | Not supported | Paste schematics in-game using WorldEdit or Litematica |
| `.rar`, `.7z`, encrypted, or split archives | Unpack first | Extract to a regular folder or unencrypted `.zip` first |
| Resource packs, datapacks, modpacks, or `.mdpack` handover packs | Wrong entry | Use the corresponding New Server entry for modpacks and handover packs. To bring both mods and a singleplayer save from a full PCL or HMCL client to a new server, select the save in [「导入整合包」 (Import Modpack)](../server-setup/modpack-and-serverpack.md#import-flow). Place datapacks in the save’s `datapacks/` folder. |
| Only `region/` without `level.dat`, or a parent folder containing >256 saves (such as `.minecraft\saves`) | Not supported | Select the inner folder containing the single target `level.dat` |

## Pre-Import Scan and Version Checks {#preview}

After choosing a map, MineDeck displays a preview listing **last saved Minecraft version, dimensions, datapack/resource-pack clues, and player progress**. After confirming the map, click **「下一步：核对计划」** (Next: Review Plan) and review **the folders to replace and the required space**, plus **「可同时调整的设置」** (Settings You Can Adjust Together: difficulty, gamemode, etc., unchecked by default).

> [!SHOT]
> Capture: 「世界与备份 → 换地图」plan review showing detected version, dimensions, datapack clues, required space, the two switches「我已了解上述版本或存档提示」and「先停止服务器再替换地图」, and the「停服并导入」button
> Recommended size: 1280×860

Version comparison follows these rules:

- **Map is newer than the server** (for example, importing a `26.3` map into a `1.21.11` server): Blocked in red. Create a matching server with **「导入地图存档」** (Import Map Save).
- **Map is older / snapshot / loader mismatch**: Yellow warning requiring the **「我已了解上述版本或存档提示」** (I Understand the Version or Save Notices Above) switch. Starting the server upgrades older chunks permanently so older clients can no longer load them, and missing mods remove modded blocks and dimensions.
- **Drives without free-space telemetry**: An extra confirmation checkbox verifies sufficient disk space.

## Swap Flow, Singleplayer Saves, and Restore Points {#replace-flow}

### Swap Flow and Interruption Safeguards {#swap-flow-and-interruption-safeguards}

- When the server is running, turn on **「先停止服务器再替换地图」** (Stop the Server Before Replacing), click **「停服并导入」** (Stop Server and Import), and click **「停服并替换」** (Stop Server and Replace) in the confirmation dialog to begin (for a stopped server the two buttons read **「开始导入」** / Start Import and **「开始替换」** / Start Replacing). Copying and verification run in a staging folder inside the server folder while the server stays online, and the device that started the import can click **「取消换地图」** (Cancel Map Replacement).
- During replacement, MineDeck sends save and stop commands; if the server does not stop within 2 minutes, the swap aborts and preserves the original world save without force-terminating the process.
- After replacement, the server remains stopped pending first launch verification. The server core, Java, memory, port, `uid.dat`, whitelist, operators, mods/plugins, and extra worlds created by multi-world plugins stay unchanged.

### Moving a Singleplayer Save {#moving-a-singleplayer-save}

- World terrain, builds, and containers carry over intact. Original player inventories and XP depend on UUID matching: with `online-mode=true` and the same official account, data maps automatically; on offline-mode servers (`online-mode=false`), join once briefly to create the offline UUID file, stop the server, and rename the old `playerdata` file following the filename shown in the preview (keep a backup first).
- Bundled `resources.zip` files are not served automatically to players; enable command blocks or other map requirements manually per the map instructions.

### Rolling Back with Restore Points {#restore-points}

> [!SHOT]
> Capture: The「恢复点」(Restore Points) list at the bottom of「换地图」showing「换回导入前的存档」and「删除恢复点」on the latest entry
> Recommended size: 1280×560

- Every completed replacement moves the previous world save (including Nether and End) into a Restore Point, which does not count toward backup retention caps and remains until you click **「删除恢复点」** (Delete Restore Point).
- **Step-by-step rollback** (switching back and deleting restore points both require the server to be stopped): After multiple replacements, only the most recent restore point offers **「换回导入前的存档」** (Switch Back to the Pre-import Save; **「换回原存档」** in the confirmation dialog), which also reverts settings applied by that import; older restore points become available after rolling back the latest one. The swapped-out active save remains alongside until deleted manually.
- Servers created via **「导入地图存档」** (Import Map Save) have no previous save to revert to and provide **「删除恢复点」** (Delete Restore Point) only.

### Power Loss or Forced Close Mid-Swap {#crash-recovery}

Every swap step writes a persistent recovery journal. If power drops or MineDeck closes during the folder move, MineDeck rolls back automatically to the pre-import save on next launch. If another program locks the folder mid-rollback, startup stays locked until you close the locking program and click **「重试恢复」** (Retry Recovery) on **「换地图」** (Replace World); other restore points remain locked until recovery finishes.
