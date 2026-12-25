---
title: Create a Server
description: Compare all five ways to add a server in MineDeck and follow the creation wizard step by step.
order: 10
since: v3.0.0
beta: false
featured: true
tags: ["Create Server", "From Scratch", "Creation Wizard", "Connectivity & Access", "Core", "Vanilla", "Paper", "Fabric", "NeoForge", "Forge", "Whitelist", "EULA", "Install List"]
updated: 2026-12-25
aliases: []
draft: false
---

Click **「新建服务器」** (New Server) in the bottom navigation to open the creation wizard. Below the wizard's first step are four more entries for the other ways to add a server:

| Mode | Intended use |
| --- | --- |
| **Creation wizard** (this page) | Choose a core and Minecraft version; MineDeck downloads Java and the server core automatically. |
| **「导入整合包」** (Import Modpack) | Import Modrinth `.mrpack`, CurseForge `.zip`, or ready-made server archives. You can also turn a full PCL or HMCL client into a server and optionally use one singleplayer save. See [Import Modpacks and Ready-Made Server Packs](./modpack-and-serverpack.md). |
| **「导入地图存档」** (Import Map Save) | Build a new server around a downloaded map or singleplayer save; see [Create from an Existing World and Replace Maps](../management/map-import.md). |
| **「导入交接包」** (Import Handover Pack) | Import an `.mdpack` handover archive exported by another MineDeck PC (`v3.1.0+`). |
| **「接管本地服」** (Adopt Local Server) | Adopt an existing local server folder into MineDeck (`v3.1.0+`); see [Adopt Existing Servers and Handover Packs](./adopt-and-handover.md). |

> [!SHOT]
> Capture: First step of the New Server wizard showing the play-style categories, core cards, the game version list, and the four entries below (Import Modpack, Import Map Save, Import Handover Pack, Adopt Local Server)
> Recommended size: 1280×800

The wizard proceeds through: Core & Version → Pre-install Mods or Plugins (non-Vanilla) → Server Settings → Connectivity & Access. Use **「上一步」** (Back) and **「下一步」** (Next) at the bottom to move between steps; on the last step the button reads **「创建服务器」** (Create Server).

## Step 1: Choose a Core and Game Version {#core}

Pick a play-style category first, then a core. The wizard offers 12 cores covering Minecraft `1.12.2` up to current `26.x` releases:

- **「原版」** (Vanilla): `Vanilla 原版` — official Mojang jar (no server mods or plugins).
- **「插件」** (Plugins): `Paper`, `Purpur`, `Leaves`, `Folia` — Bukkit / Spigot / Paper plugin ecosystems (`Folia` uses regionized multithreading and requires Folia-compatible plugins).
- **「模组」** (Mods): `NeoForge` (`1.20.2+`), `Fabric`, `Forge` (including `1.20.1` and `1.12.2`).
- **「其他」** (Other): the hybrid cores `Mohist` (Forge + Plugins) and `Taiyitist` (formerly Banner, Fabric + Plugins), both requiring **ASCII-only server folder paths with no Chinese or non-English characters**; and the proxies `Velocity` (Java 21 or later; Java 25 from version 4.0) and `Waterfall` (fixed Java 17), which link backend servers without holding a world save of their own.

Each core card lists its typical use, supported extensions, and client requirements.

> [!NOTE]
> The wizard differs for proxies (Velocity / Waterfall): the version list shows the proxy software's own version numbers, and the later steps have no server description, port, game rules, EULA, online mode, or whitelist. Set the listening port and forwarding rules under the server's **「设置 → 代理配置」** (Settings → Proxy Config) after the first start generates the config file.

### Game Version, Build, and Java {#version}

1. Select the target Minecraft version in the **「游戏版本」** (Game Version) list (fetched from the core's metadata; searchable).
2. The wizard has no separate build step: cores with a recommended build (such as Forge) use it, and the others use the latest build for that version. To switch to another build, stop the server after creation and change **「构建」** (Build) under the server's **「设置 → 启动与内存」** (Settings → Startup & Memory); Vanilla and proxies have no such item.
3. **Java**: MineDeck selects a matching installed Java automatically, or downloads an isolated portable Java into `runtimes/` without altering system environment variables.

## Step 2: Pre-install Mods or Plugins (non-Vanilla) {#modcart}

Non-Vanilla cores add a **「选择预装模组」** (Choose Mods to Pre-install) step, shown as **「选择预装插件」** (Choose Plugins to Pre-install) for plugin servers and proxies (`v3.1.0+`):

- Browse popular Modrinth projects on the left, filter by category, or search keywords; drop local `.jar` files onto **「待装清单」** (Install List) on the right, or click its picker area to add them.
- Items added to **「待装清单」** automatically resolve required prerequisites and install right after server creation (client-only mods are not installed on the server).
- To skip pre-installing, just click **「下一步」** (Next); add items anytime afterward from the server's **「模组」** / **「插件」** / **「插件和模组」** tab.

> [!SHOT]
> Capture: The wizard's "Choose Mods to Pre-install" dual-pane view showing Modrinth popular and search results on the left, Install List on the right, and the Back/Next buttons at the bottom
> Recommended size: 1280×800

## Step 3: Server Settings and EULA {#settings}

- **Name, description & icon**: Click the card to edit the server name and the description shown in the multiplayer list, or replace the server icon.
- **Memory**: The plus and minus buttons adjust it by `0.5 GB` at a time, or you can type a value; the minimum is `0.5 GB` and the maximum is the memory currently available (`2–4 GB` suits vanilla or light plugin servers; `6–8 GB` suits heavy modpacks).
- **Storage path**: By default a subfolder is created under MineDeck's servers folder; click to change it. The folder name is built from the English letters, digits, hyphens, and underscores in the server name (spaces and dots become hyphens), or from the creation time when none remain.
- **Port**: Automatically skips ports used by other MineDeck servers or active listening sockets (starting from `25565`).

> [!NOTE]
> Windows Hyper-V, WSL2, and Docker reserve system TCP port ranges that cannot be detected during form entry. If first launch reports a port conflict, click **「改端口」** (Change Port) in the header notice bar to pick another port.

- **Game rules**: Difficulty (Easy by default), default game mode (Survival by default), and allow-flight (on by default). Proxies only forward connections and have no such section.
- **Accept Minecraft EULA**: Required for all non-proxy servers before creation starts.

## Step 4: Connectivity & Access {#net}

- **「联机方式」** (Connection Method): **「局域网 / 自建 frps」** (LAN / Self-hosted frps), **「OpenFrp」**, or **「樱花穿透」** (SakuraFrp). Keep the default for LAN-only play; if you need a public address, you can connect a platform account and pick a node in this step, and the tunnel is created together with the server. See [Tunnels and Platform Accounts](../networking/tunnels-and-accounts.md). You can also configure it later on the server's **「联机」** (Connectivity) tab.
- **「正版验证」** (Online Mode): Off by default. When off, offline accounts can join without official Mojang UUIDs or skins.
- **「白名单」** (Whitelist): Off by default; when turned on, player names can be entered right away. The switch is available in the creation wizard, Import Modpack, and Import Map Save, and is explicitly written into `server.properties` (including `26.3+` servers that default whitelist to on); adjust the list and switch later on the **「玩家」** (Players) tab.

## Launch and Connection Test {#launch}

1. Click **「创建服务器」** (Create Server) and follow the core download and installation on the task page; after leaving it, return through the background-task notice at the top of the home view.
2. Open the server details and click **「启动」** (Start).
3. Switch to **「控制台」** (Console) and wait for the ready line:

```text
Done (2.418s)! For help, type "help"
```

4. Friends on the same LAN join using the copyable connect address in the header (`LAN_IP:Port` when there is no public tunnel); the other addresses are on the **「联机」** tab; for Internet play, configure [Tunnels and Platform Accounts](../networking/tunnels-and-accounts.md).

![MineDeck servers list overview](../../../../docs/images/01-servers.png)

> [!SHOT]
> Capture: Server detail view showing `Done (...)!` in Console, green Running badge in the header, and the copyable connect address
> Recommended size: 1280×760

> [!TIP]
> If startup stops with a diagnostic banner, look up the error keywords in the [Console Error Banner Index](../troubleshooting/error-banner-index.md).
