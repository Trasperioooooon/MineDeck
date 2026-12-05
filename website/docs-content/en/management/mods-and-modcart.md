---
title: Mods, Plugins, and the Install Queue
description: Enable, disable, and remove installed mods or plugins, search Modrinth or add local .jar files, and resolve required prerequisites via the Install Queue.
order: 40
since: v3.0.0
beta: false
featured: false
tags: ["Mods", "Plugins", "Install Queue", "Cart", "Modrinth", "Disable", "Enable", "Prerequisites", "Add from PC", "mods", "plugins"]
updated: 2026-11-18
aliases: []
draft: false
---

On every non-Vanilla server (including proxies), starting in `v3.2.0-beta.3` the former Resources and Queue ("Cart") views share a single tab labeled by server core:

- **Paper / Purpur / Leaves / Folia / Velocity / Waterfall**: **「插件」** (Plugins).
- **Fabric / NeoForge / Forge**: **「模组」** (Mods).
- **Mohist / Taiyitist (formerly Banner)**: **「插件和模组」** (Plugins & Mods; manages files in `mods/`, while plugins in `plugins/` are accessed via **「打开文件夹」** (Open Folder)).

## Upper Section: Manage Installed Mods or Plugins {#installed}

The top section lists files inside `mods` or `plugins` (the server must be stopped before modifying files):

> [!SHOT]
> Capture: Upper section of the「模组 / 插件」tab showing installed items with Enable/Disable/Delete controls and the stop-required notice when running
> Recommended size: 1280×720

- **Disable / Enable**: Toggles `.jar.disabled` vs. `.jar` while keeping existing config files intact.
- **Delete**: Moves removed `.jar` files into `.minedeck\已删除\` inside that server folder rather than the Recycle Bin.
- **Editing mod config files**: MineDeck does not provide form editors for `.toml` / `.yml` / `.json` mod configs. Use **「打开文件夹」** (Open Folder) in the header to edit manually, or ask [AI Assistant](../ai-and-mcp/ai-assistant.md) / [MCP](../ai-and-mcp/mcp-setup.md) to generate a confirmation card (AI skips `config/` if it points outside via symlink or directory junction).

### "Files Not Installed from Modpack" Panel {#pending}

For modpack servers with skipped, untrusted, or unresolved entries, the **「整合包里没装上的」** (Files Not Installed from Modpack) panel appears here and via the header notice (network download failures are not queued here; retry the import instead). See [Import Modpacks and Existing Server Packs](../server-setup/modpack-and-serverpack.md#pending).

## Lower Section: Browse, Search, and Install Queue {#modcart}

The lower section provides Modrinth browsing, local file additions, and the **「待装清单」** (Install Queue; the Create Server wizard offers the same optional **「选模组」** / **「选插件」** step for non-Vanilla servers):

> [!SHOT]
> Capture: Lower two-column section of「模组 / 插件」with Modrinth popular/search results on the left and sticky「待装清单」on the right showing「从电脑添加…」「检查前置」「全部安装」
> Recommended size: 1440×900

1. **Popular list & keyword search**: Queries **Modrinth** filtered by the server's core (modded servers also filter by Minecraft version; plugins do not restrict minor versions). Popular lists load 20 items per page (up to top 100), support category filters, and filter out client-side-only mods.
2. **Add local files**:
   - Click **「从电脑添加…」** (Add from PC…) or drag `.jar` files into the queue (supported on host desktop and mobile remote browsers; unavailable to AI Assistant and MCP).
   - Queue limit is **50 items** combined (online + local), max **256 MB** per local file, staged under `data\modcart\local\` in the app folder.
   - If a `.jar` with the same filename and different contents already exists in `mods/` or `plugins/`, MineDeck keeps the existing file and notes it in the task log.
3. **Prerequisite check & completion**:
   - Click **「检查前置」** (Check Prerequisites) to preview required libraries, or click **「全部安装」** (Install All) to run prerequisite resolution automatically and confirm before downloading.
   - For local `.jar` files, MineDeck hashes the file to look up Modrinth prerequisites automatically; unrecognized builds parse jar metadata and list missing mod IDs to supply manually. Loader mismatches show a warning without blocking addition.
4. **Verified writes**: Every Modrinth download is verified against its official hash before writing to the target folder.

> [!NOTE]
> **Wizard Draft Queue and Pre-Install Check**
> - Mods selected in the **「新建服务器」** (Create Server) wizard live in a wizard draft separate from the draft queue in **「工具箱 → 导出 Modrinth 整合包」** (Toolbox → Export Modrinth Modpack). If changing core or version makes picks incompatible, re-pick them later in the server's **「模组」** / **「插件」** / **「插件和模组」** tab.
> - If you leave the wizard before installing or if the AI Assistant modifies the install queue, MineDeck re-verifies the live queue snapshot before allowing confirmation so unexpected files are never installed.
