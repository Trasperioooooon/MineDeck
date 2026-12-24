---
title: Sharing with Friends — Handover Pack vs. Modpack Export
description: Compare .mdpack Handover Packs, Toolbox .mrpack Modrinth exports, and direct folder copies so worlds and client mods transfer accurately.
order: 40
since: v3.1.0
beta: false
featured: false
tags: ["Handover Pack", "mdpack", "mrpack", "Share with Friends", "Migration", "Adopt"]
updated: 2026-12-24
aliases: []
draft: false
---

MineDeck provides three ways to transfer a server or sync matching mods with friends. Choose the method that matches your goal.

## Comparison of Sharing Methods {#comparison}

| Goal | Tool & entry | How the recipient uses it | Contents & size limit |
| --- | --- | --- | --- |
| **Transfer the full server (world save, builds, player inventories, configs) for takeover or hosting a copy** | **「··· → 导出交接包…」** in the server detail header (`.mdpack`) | Import via **「新建服务器 → 导入交接包」** in MineDeck (`v3.1.0+`). | Includes world save, configs, mods/plugins, and player lists; slim by default or Full Mode with core; import cap **8 GiB**. |
| **Share matching client mods via launcher or create a blank server with the same mod list** | **「工具箱 → 导出 Modrinth 整合包」** in the bottom navigation (`.mrpack`) | Drop `.mrpack` into a Modrinth-compatible client launcher or import into another server. | Download index plus optional `config/` (strips voicebridge & detected secrets); **excludes world saves**. |
| **Migrate servers over 8 GiB or preserve all custom scripts and extra folders verbatim** | Stop the server and archive or copy the **entire server folder**. | Extract locally and click **「新建服务器 → 接管本地服」** (Adopt Local Server). | Everything in the original folder; **no size limit**. Choosing **「在原位置接管」** (Adopt in Place) avoids copying it again (copy adoption skips what links point to). |

> [!TIP]
> When keeping your server running and only syncing client mods for friends, export `.mrpack` via **「工具箱 → 导出 Modrinth 整合包」** (Toolbox → Export Modrinth Modpack). To include extra client-only mods such as minimaps or performance tweaks, build the list with **「自选模组」** (Pick Mods Yourself) in Toolbox before exporting.

## Related Guides {#links}

- Full `.mdpack` export/import steps and security notices: [Adopt Existing Servers and Handover Packs](../server-setup/adopt-and-handover.md#handover)
- Toolbox `.mrpack` export, secret filtering, and offline skin packs: [Toolbox — Offline Skin Packs, Modpack Export, and Server Pack Conversion](../management/toolbox.md)
- Resolving skipped modpack files: [Import Modpacks and Ready-Made Server Packs](../server-setup/modpack-and-serverpack.md#pending)
