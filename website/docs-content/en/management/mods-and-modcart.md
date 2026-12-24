---
title: Mods, Plugins, and the Install Queue
description: Enable, disable, and remove installed mods or plugins, search Modrinth or add local .jar files, and resolve required prerequisites via the Install Queue.
order: 40
since: v3.0.0
beta: false
featured: false
tags: ["Mods", "Plugins", "Install Queue", "Cart", "Modrinth", "Disable", "Enable", "Prerequisites", "Add from PC", "mods", "plugins"]
updated: 2026-12-25
aliases: []
draft: false
---

On every non-Vanilla server (including proxies), starting in `v3.2.0-beta.3` the former Resources and Queue ("Cart") views share a single tab labeled by server core, with **「已安装」** (Installed) and **「添加」** (Add) views (servers adopted with the "其他（按原样启动）" core only have the installed list, with no online install or update):

- **Paper / Purpur / Leaves / Folia / Velocity / Waterfall**: **「插件」** (Plugins).
- **Fabric / NeoForge / Forge**: **「模组」** (Mods).
- **Mohist / Taiyitist (formerly Banner)**: **「插件和模组」** (Plugins & Mods; manages files in `mods/`, while plugins in `plugins/` are reached via **「插件」** under **「···」→「打开文件夹」** (Open Folder) on the server card on the home view).

## The 「已安装」 View: Manage Installed Mods or Plugins {#installed}

The **「已安装」** (Installed) view lists files inside `mods` or `plugins` (the server must be stopped before enabling, disabling, updating, or deleting):

> [!SHOT]
> Capture: The「已安装」view of the「模组」or「插件」tab showing the enable/disable switch, the「更新」button and the delete button on each row, plus the filter box and「全部更新」at the top
> Recommended size: 1280×720

- **Disable / Enable**: Toggles `.jar.disabled` vs. `.jar` while keeping existing config files intact.
- **Update**: When Modrinth has a newer version, the row shows the available version and an **「更新」** (Update) button; **「全部更新」** (Update All) updates everything at once. The old file moves into `.minedeck\已删除\`.
- **Delete**: Moves removed `.jar` files into `.minedeck\已删除\` inside that server folder rather than the Recycle Bin; they can be moved back manually. Only the files from the 5 most recent operations are kept; manual deletions and updates share this quota (`mods` and `plugins` are counted separately), so repeated updates also clear files deleted earlier.
- **Missing prerequisites**: When an installed file lacks a prerequisite, its row is marked "缺前置" (missing prerequisite); click it to search for that prerequisite in the **「添加」** (Add) view.
- **Editing mod config files**: MineDeck does not provide form editors for `.toml` / `.yml` / `.json` mod configs. Starting with `v3.5.0`, you can edit the text directly on the **「文件」** (Files) tab. On the Windows host, you can open the folder from this page and edit the files manually. You can also ask [AI Assistant](../ai-and-mcp/ai-assistant.md) or [MCP](../ai-and-mcp/mcp-setup.md) to propose changes for your confirmation (AI skips `config/` if it points outside via symlink or directory junction).

### Files Not Installed from a Modpack {#pending}

For modpack servers with skipped, untrusted, or unresolved entries, this page and the server header both show how many modpack files were not installed; click **「处理」** (Handle) to open the **「没装上的文件」** (Files Not Installed) window (network download failures are not queued here; retry the import instead). See [Import Modpacks and Existing Server Packs](../server-setup/modpack-and-serverpack.md#pending). Client-only mods disabled during [full client conversion](./toolbox.md#serverpack) are kept as `.jar.disabled` files. You do not need to reinstall them here.

### Install Queue vs. Files Not Installed {#cart-vs-pending}

Both are lists of files that are not on the server yet, with different sources and limits:

| | Install Queue (「待装清单」) | Files Not Installed (「没装上的文件」) |
| --- | --- | --- |
| Contents | Mods or plugins you picked and have not installed yet (from Modrinth, plus `.jar` files added from your PC) | Files a modpack import could not download automatically, handled one by one |
| Location | Right side of the **「添加」** (Add) view on this page; the preinstall step in the Create Server wizard | The "modpack files not installed" notice on this page and in the server header, and the import task page |
| Limit | Up to **200 items** per queue (Modrinth projects and local files combined), **256 MB** per local file | No limit on the count; up to **500 items** per submission, larger batches are split automatically |

## The 「添加」 View: Browse, Search, and Install Queue {#modcart}

The **「添加」** (Add) view provides Modrinth browsing, local file additions, and the **「待装清单」** (Install Queue; the Create Server wizard offers the same optional **「选择预装模组」** / **「选择预装插件」** step for non-Vanilla servers):

> [!SHOT]
> Capture: Two-column「添加」view of the「模组」or「插件」tab with Modrinth popular/search results on the left and「待装清单」on the right showing the local-file picker area, auto-added「前置」entries, and「全部安装」
> Recommended size: 1440×900

1. **Popular list & keyword search**: Queries **Modrinth** filtered by the server's core (modded servers also filter by Minecraft version; plugins do not restrict minor versions). Popular lists load 20 items per page (up to top 100), support category filters, and filter out client-side-only mods. Mod IDs (such as `fabric_api` or `kotlinforforge`) and jar file names also work as keywords: the project whose name matches goes first, and when it cannot go on this server (client-only, or no build for the loader or Minecraft version) or nothing is found on Modrinth, the results area states the reason and the next step.
2. **Add local files**:
   - Drag local `.jar` files into the queue, or click the picker area inside it to choose files (supported on host desktop and mobile remote browsers; unavailable to AI Assistant and MCP).
   - Queue limit is **200 items** combined (online + local), max **256 MB** per local file, staged under `data\modcart\local\` in the app folder. With a full queue, the first prerequisite resolution and the install can take an extra minute or two: Modrinth allows 300 requests per minute, and MineDeck waits its turn and continues instead of failing.
   - If a `.jar` with the same filename and different contents already exists in `mods/` or `plugins/`, MineDeck keeps the existing file and notes it in the task log.
3. **Automatic prerequisite completion**:
   - Once an item is added to the queue, its required prerequisites are added automatically and tagged **「前置」** (Prerequisite), with no separate check; the bottom of the queue warns about conflicts, prerequisites that could not be found (skipped on install), and items that must also be installed on clients. After reviewing, click **「全部安装」** (Install All).
   - For local `.jar` files, MineDeck hashes the file to look up Modrinth prerequisites automatically; unrecognized builds parse jar metadata and list missing mod IDs to supply manually. Loader mismatches show a warning without blocking addition.
4. **Verified writes**: Every Modrinth download is verified against its official hash before writing to the target folder.

> [!NOTE]
> **Wizard Draft Queue and Pre-Install Check**
> - Mods selected in the **「新建服务器」** (Create Server) wizard live in a wizard draft separate from the draft queue in **「工具箱 → 导出 Modrinth 整合包」** (Toolbox → Export Modrinth Modpack). If changing core or version makes picks incompatible, re-pick them later in the server's **「模组」** / **「插件」** / **「插件和模组」** tab.
> - If you leave the wizard before installing or if the AI Assistant modifies the install queue, MineDeck re-verifies the live queue snapshot before allowing confirmation so unexpected files are never installed.
