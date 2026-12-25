---
title: Tunnels and Platform Accounts
description: Get a public address through OpenFrp, SakuraFrp, or a self-hosted frps server by connecting a platform account and creating or selecting a tunnel in the setup wizard or on the server's Connectivity tab.
order: 20
since: v3.0.0
beta: false
featured: true
tags: ["Tunneling", "OpenFrp", "SakuraFrp", "frps", "frpc", "Self-hosted frps", "Connectivity", "New Tunnel", "Existing Tunnel", "Change Node", "Public Recruiting", "Follow Server Start", "Platform Account", "Browser OAuth", "Access Key", "Antivirus"]
updated: 2026-12-24
aliases: []
draft: false
---

When friends play over the Internet and the host PC lacks a public IP, tunneling provides a public address. MineDeck supports **OpenFrp**, **SakuraFrp** (樱花穿透), and a **self-hosted `frps`** server.

> [!NOTE]
> Friends on the same router or LAN subnet join directly with the LAN address shown on the server's **「联机」** (Connectivity) tab, without tunneling.

## Where to Configure {#ways}

- **Create a tunnel for a server**: Use the last step **「配置联机与访问」** (Connectivity & Access) of the New Server or Import Modpack wizard, or the **「联机」** (Connectivity) tab on the server detail page. Both offer **「局域网 / 自建 frps」** (LAN / Self-hosted frps), **「OpenFrp」**, and **「樱花穿透」** (SakuraFrp) under **「联机方式」** (Connection Method).
- **Accounts, self-hosted frps server, and tunnel overview**: **「设置 → 内网穿透」** (Settings → Tunnels) contains **「平台账户」** (Platform Accounts), **「自建 frps」** (Self-hosted frps), and **「全部隧道」** (All Tunnels). **「全部隧道」** is an overview of every server's tunnels: clicking a tunnel bound to a server opens that server's **「联机」** tab, where it is managed; a tunnel not bound yet can be started or stopped here, shows a **「日志」** (Log) button, and can be bound with **「绑定到…」** (Bind To…) or deleted.

Each server can bind at most one game tunnel and one voice tunnel. For proxies (Velocity, Waterfall) the port is only known after the first start generates the config file, so enable tunneling on the **「联机」** tab after starting the proxy.

> [!SHOT]
> Capture: Settings → 内网穿透 page showing the OpenFrp and SakuraFrp cards under Platform Accounts at the top, with Self-hosted frps and the All Tunnels list below
> Recommended size: 1440×900

### Connect a Platform Account (`v3.2.0+`) {#account}

Connect under **「设置 → 内网穿透 → 平台账户」** (Settings → Tunnels → Platform Accounts), or in place while choosing the connection method:

- **OpenFrp**: Click **「浏览器授权」** (Browser Authorize; labeled **「前往 OpenFrp 授权连接」** in the wizard and on the **「联机」** tab) and complete authorization in your default browser; MineDeck neither receives nor stores passwords.
- **SakuraFrp**: Click **「去官网复制」** (Copy from Website) to open your SakuraFrp user profile page, copy the Access Key, paste it, and click **「连接」** (Connect). The Access Key is stored encrypted on this PC; when connecting in the wizard or on the **「联机」** tab you can turn off **「记住密钥」** (Remember Key); the key is then not written to the account credential on this PC: you can keep creating tunnels during the current run, and must paste it again after reopening MineDeck or disconnecting the account; tunnels already created are unaffected (their credential is saved with the tunnel).

After connecting, the **「平台账户」** card shows traffic and tunnel count, plus check-in status when the platform provides it. **「签到」** (Check In) and **「购买」** (Purchase) only open the provider's website, and MineDeck never checks in or places orders on your behalf. **「断开」** (Disconnect) clears the account credential stored on this PC; tunnels already created are not deleted, and the credentials saved with each tunnel remain. To remove a SakuraFrp access key completely, also delete the tunnels that use it and, if necessary, reset the key on the SakuraFrp website.

> [!WARNING]
> On Windows, the following actions write credentials and are allowed only on the PC running MineDeck: connecting or disconnecting platform accounts, creating or selecting platform tunnels, changing nodes, and editing the self-hosted frps server under **「设置 → 内网穿透」**. On the management page of LAN devices, the platform accounts area only shows the connection status. Beyond that, a signed-in LAN device can start and stop existing tunnels, toggle **「跟随服务器启动」**, and remove the tunnel record from MineDeck (the tunnel on the platform is not deleted); when the self-hosted frps server is already configured, it can also turn self-hosted frps on or off for a server on that server's **「联机」** tab. Give the access password only to people who may co-manage this PC.

### Create or Select a Platform Tunnel {#create}

After choosing **「OpenFrp」** or **「樱花穿透」** under **「联机方式」** and connecting the account, pick one option under **「隧道方式」** (Tunnel Mode):

- **「新建隧道」** (New Tunnel): Select a node from the list; MineDeck creates a TCP tunnel on the platform and binds it to this server. The local port is the server port, the public port is assigned by the platform, and everything else keeps the platform defaults.
- **「已有隧道」** (Existing Tunnel): Select one of the tunnels already created on the platform. In the creation wizard, selecting it is enough and it is bound when the server is created; on the **「联机」** tab, select it and click **「使用此隧道」** (Use This Tunnel; when the server is already bound to a tunnel on the other platform, the button reads **「切换至 OpenFrp」** or **「切换至樱花穿透」**). Only TCP tunnels can be selected, and the tunnel's local port must equal the server port; if it differs, change the local port on the platform first.

With **「新建隧道」** on SakuraFrp, a server that recruits players publicly (forums, server lists, large QQ groups, or video platforms) must turn on **「公开招人」** (Public Recruiting) above the node list. When it is on, only public-game nodes can be selected; running a public server on other nodes gets the account banned by the platform. Leave it off for private play with friends. **「已有隧道」** has no such switch, so for a publicly recruiting server check yourself that the tunnel sits on a public-game node.

> [!SHOT]
> Capture: Node list on a server's 联机 tab with SakuraFrp selected, showing the New Tunnel / Existing Tunnel options under Tunnel Mode and only public-game nodes selectable with Public Recruiting on
> Recommended size: 1200×800

Once a tunnel is bound, the **「联机」** tab shows a **「游戏隧道」** (Game Tunnel) card:

- **「公网联机地址」** (Public Address): Shown after the tunnel starts; click **「复制」** (Copy) and send it to friends.
- **「更换节点」** (Change Node): Creates a tunnel on the new node and connects it, then deletes the original tunnel on the platform; the public address changes.
- **「···」** menu: Open the tunnel in the platform console, or **「删除隧道…」** (Delete Tunnel…). Deleting a game tunnel also deletes its associated voice tunnel. When the account is connected, the tunnels on the platform are deleted too by default; turn off the switch in the confirmation dialog to remove only the records in MineDeck. A game tunnel kept on the platform can be bound again later from **「已有隧道」**; a voice tunnel is a UDP tunnel and cannot be picked from **「已有隧道」**, so create a new one when needed.

If a server already has a tunnel on one platform, creating or selecting a tunnel on the other platform switches over: the original tunnel is stopped and unbound, and it is kept on its platform.

### Self-hosted frps {#manual}

Use this only when you already run your own frps server:

1. Under **「设置 → 内网穿透 → 自建 frps」** (Settings → Tunnels → Self-hosted frps), fill in **「frps 地址」** (frps Address), **「端口」** (Port), and **「认证令牌（选填）」** (Auth Token, optional), then click **「保存」** (Save).
2. On the server's **「联机」** tab, under **「局域网 / 自建 frps」**, turn on **「自建 frps」**, fill in **「公网端口」** (Public Port; left empty, it equals the local port), and click **「保存并连接」** (Save & Connect). The tunnel connects right after saving, and Follow Server Start is turned on automatically.

### The frpc Client {#frpc}

MineDeck downloads the `frpc` binary required by all three methods automatically; you do not need to prepare it. When starting a SakuraFrp tunnel, MineDeck downloads SakuraFrp's official `frpc` for this PC's system and checks it against the hash SakuraFrp publishes.

## Follow Server Start {#bind}

The game tunnel and voice tunnel cards of a platform each have a **「跟随服务器启动」** (Follow Server Start) switch. It is off by default for the game tunnel, so start the tunnel manually or turn the switch on when needed; a new voice tunnel takes over the game tunnel's setting at that moment. For self-hosted frps it is turned on automatically when you save and connect, and its voice tunnel starts and stops with it. When it is on:

- Starting the bound server starts the tunnel automatically.
- Linked tunnels shut down ~5 seconds after the server stops if it has not started again: a normal **「重启」** (Restart) usually keeps the tunnel connected, while a crash auto-restart waits at least 10 seconds, so the tunnel closes first and comes back up with the server.
- Once the tunnel is running, the public address appears on the **「联机」** tab and in the server header; click to copy.

> [!TIP]
> The UDP voice tunnel used by **Music Sharing** is created on the **「联机」** tab: for platform tunnels, click **「新建语音隧道」** (New Voice Tunnel; **「安装并新建语音隧道」** / Install & New Voice Tunnel when Simple Voice Chat is not installed yet) under **「语音隧道」** (Voice Tunnel); for self-hosted frps, click **「开启」** (Enable) in the **「语音」** (Voice) row. MineDeck creates a UDP tunnel on the game tunnel's node and writes `voice_host` automatically. If the node does not support UDP, change the game tunnel to a node that does first. OpenFrp UDP voice relay setups remain under ongoing real-world verification; after setup, check the preflight checklist under **「扩展 → 音乐共享」** (Extensions → Music Sharing) and test connectivity live.

## Troubleshooting `frpc` Alerts and Log Masking {#troubleshoot}

- **Short secrets hidden**: Self-hosted `frps` auth tokens shorter than 6 bytes hide matching log lines in tunnel output so keys are not leaked; use longer tokens.
- **`frpc` blocked by security software or missing**: When a tunnel fails because `frpc` was blocked or has disappeared, click **「加入排除项…」** (Add to Exclusions…) next to the error, or click **「加入…」** (Add…) under **「Windows 安全中心排除项」** (Windows Security Exclusions) in **「设置 → 存储位置」** (Settings → Storage Locations), then start the tunnel again. For the full steps and other antivirus software, see [frpc blocked by security software](../troubleshooting/port-firewall-frpc.md#frpc-blocked).
- **Public address errors**: Check the specific error on the tunnel card on the server's **「联机」** tab. The **「日志」** (Log) button under **「设置 → 内网穿透 → 全部隧道」** appears only on tunnels not bound to a server yet.

For further diagnostics, see [Port Busy, LAN Connection Blocked, and frpc Alerts](../troubleshooting/port-firewall-frpc.md) or [FAQ](../faq/general-faq.md).
