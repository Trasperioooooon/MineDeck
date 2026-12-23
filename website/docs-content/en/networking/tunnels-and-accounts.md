---
title: Tunnels and Platform Accounts
description: Expose a local server over the Internet using OpenFrp, SakuraFrp, or a custom frps tunnel, and connect platform accounts inside MineDeck.
order: 20
since: v3.0.0
beta: false
featured: true
tags: ["Tunneling", "OpenFrp", "SakuraFrp", "frps", "frpc", "Follow Server Start", "Platform Account", "Browser OAuth", "Access Key", "Antivirus"]
updated: 2026-12-23
aliases: []
draft: false
---

When friends play over the Internet and the host PC lacks a public IP, open **「内网穿透」** (Tunnels) in the sidebar to create a public address via **OpenFrp**, **SakuraFrp** (樱花穿透), or a **custom `frps`** server.

> [!NOTE]
> Friends on the same router or LAN subnet join directly via the `LAN_IP:Port` displayed in the server header without tunneling.

## Two Ways to Add a Tunnel {#ways}

> [!SHOT]
> Capture: Tunnels screen showing active tunnel cards above and OpenFrp / SakuraFrp Platform Accounts cards below
> Recommended size: 1440×900

### Option A: Connect a Platform Account & Create or Import (`v3.2.0+`) {#account}

Connect your platform account under **「平台账户」** (Platform Accounts) below the list to manage platform tunnels in-app:

- **OpenFrp**: Click **「浏览器授权」** (Browser Authorize) and complete authorization in your default browser; MineDeck neither receives nor stores passwords.
- **SakuraFrp**: Copy your Access Key from your SakuraFrp user profile page, paste it, and click **「连接」** (Connect).

After connecting an account:

- View traffic quotas and open the provider website for check-ins or purchases (MineDeck never checks in or places orders on your behalf).
- Click **「概览」** (Overview) to import existing platform tunnels, or click **「创建隧道并导入」** (Create & Import Tunnel) for TCP or UDP tunnels.
- Inside SakuraFrp's **「在 樱花frp 创建并导入」** dialog, check **「这是公开服务器」** (This is a public server) if sharing the address publicly; only nodes marked for multi-line or public gaming appear (using the wrong node type leads to account bans without refunds). Leave it unchecked for private play with friends. The manual **「添加隧道」** (Add Tunnel) form does not include this switch.

> [!SHOT]
> Capture: "Create & Import on SakuraFrp" dialog showing the "This is a public server" toggle filtering public-game nodes
> Recommended size: 640×680

> [!WARNING]
> Connecting or disconnecting platform accounts and creating or importing tunnels modify credentials and are allowed only on the host PC; Phone & LAN Remote browsers show account sections read-only.

### Option B: Manual Entry via 「添加隧道」 (Add Tunnel) {#manual}

Click **「添加隧道」** (Add Tunnel) above the list and select your provider:

| Provider | Required inputs | Client binary |
| --- | --- | --- |
| **OpenFrp** | Create a TCP tunnel matching your server port in OpenFrp console, then enter **User Token** and **Tunnel ID**. | MineDeck downloads `frpc` automatically. |
| **SakuraFrp** | Create the tunnel on SakuraFrp, then enter **Access Key** and **Tunnel ID** (the public-server toggle exists only in Option A's dialog). | MineDeck downloads SakuraFrp's official `frpc` for this PC's system automatically and checks it against the hash SakuraFrp publishes. |
| **Custom `frps`** | Enter `frps` host, `frps` port, `auth token`, public remote port, and local port (never enter MineDeck's own web port). | MineDeck downloads `frpc` automatically. |

## Bound Server and 「跟随服务器启动」 (Follow Server Start) {#bind}

Select a target server under **「绑定服务器」** (Bound Server) and enable **「跟随服务器启动」** (Follow Server Start, off by default):

- Starting the bound server starts the tunnel automatically; across crash auto-restarts, the tunnel remains up without restarting repeatedly.
- Stopping the server shuts down linked tunnels after ~5 seconds if the server does not restart.
- Once running, the public address (preferring hostnames over raw IPs) appears on both the tunnel card and the server card; click to copy.

> [!TIP]
> For UDP voice tunnels used by **Music Sharing**, OpenFrp UDP voice relay setups remain under ongoing real-world verification. After setup, check the preflight checklist under **「扩展 → 音乐共享」** (Extensions → Music Sharing) and test connectivity live.

## Troubleshooting `frpc` Alerts and Log Masking {#troubleshoot}

- **Short secrets hidden**: Custom `frps` tokens shorter than 6 bytes hide matching log lines in tunnel output so keys are not leaked; use longer tokens.
- **`frpc` blocked by security software or missing**: When a tunnel fails because `frpc` was blocked or has disappeared, click **「加入排除项…」** (Add to Exclusions…) next to the error, or click **「加入…」** (Add…) under **「Windows 安全中心排除项」** (Windows Security Exclusions) in **「设置 → 存储位置」** (Settings → Storage Locations), then start the tunnel again. For the full steps and other antivirus software, see [frpc blocked by security software](../troubleshooting/port-firewall-frpc.md#frpc-blocked).
- **Public address errors**: Inspect the specific error and live logs directly on the tunnel card.

For further diagnostics, see [Port Busy, LAN Connection Blocked, and frpc Alerts](../troubleshooting/port-firewall-frpc.md) or [FAQ](../faq/general-faq.md).
