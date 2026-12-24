---
title: LAN Play, Windows Firewall, and Port Rules
description: Join directly over a router or virtual LAN without tunneling, allow Java through Windows Firewall, and avoid port conflicts.
order: 10
since: v3.0.0
beta: false
featured: false
tags: ["LAN", "Connect Address", "Firewall", "Allow Access", "Ports", "25565", "Multiple NICs"]
updated: 2026-12-24
aliases: []
draft: false
---

When host and friends share the same router, Wi-Fi, or virtual LAN tool, connect directly via `LAN_IP:Port` without configuring FRP tunneling.

## Finding and Sharing Your LAN Address {#lan-address}

1. Click **「启动」** (Start) on **「服务器」** (Servers) or the server detail screen and wait for `Done (...)!` in the console.
2. On the host PC itself, join using `127.0.0.1` (or `127.0.0.1:<port>` if changed from `25565`).
3. Friends on the same LAN join with the connect address displayed on the server card or detail header (`LAN_IP:Port` when there is no public tunnel; copyable); the **「局域网」** (LAN) section of the **「联机」** (Connectivity) tab also shows **「局域网联机地址」** (LAN Connect Address) and the address on each virtual LAN.

> [!SHOT]
> Capture: The「局域网」section of a server's「联机」tab showing「局域网联机地址」, the「在局域网列表中显示」switch, and the addresses under「虚拟局域网」
> Recommended size: 960×420

On PCs with Ethernet, Wi-Fi, or virtual adapters (VMware, Hyper-V, WSL), MineDeck prioritizes private subnets (`192.168.x.x` / `10.x.x.x`) and uses the first one as the LAN connect address; addresses on virtual LANs such as Radmin VPN and ZeroTier are listed separately under **「虚拟局域网」** (Virtual LAN) and can be copied individually. If the address shown is not on the network your friends are on, run `ipconfig` in Command Prompt on the host, find the IPv4 address of the right adapter, and enter it as `IP:Port`.

The **「在局域网列表中显示」** (Show in LAN List) switch is on by default: while the server is running it announces itself on the LAN (like singleplayer "Open to LAN"), so players on the same LAN or the same virtual LAN see it under LAN worlds in Multiplayer without typing an address. The announcement never leaves the LAN, and whether a player can join is still decided by the whitelist and online-mode settings.

## Windows Defender Firewall Prompt on First Launch {#firewall}

When starting a server for the first time, Windows Defender Firewall asks whether Java (`OpenJDK Platform binary` / `javaw.exe`) may access the network:

1. Check the active network profile(s).
2. Click **Allow access**.

If canceled or allowed on the wrong profile only, LAN players stall until timeout; see [Port Busy, LAN Connection Blocked, and frpc Alerts](../troubleshooting/port-firewall-frpc.md) to fix it afterward.

## Port Assignment and Same-Host Avoidance {#ports}

- **Automatic avoidance on create**: When choosing a port (default `25565`) during server creation, MineDeck skips ports used by other MineDeck servers and currently active listening sockets.
- **Pre-start bind probe**: Before launching Java, MineDeck probes the server's configured address and port; if occupied, startup stops and the header notice bar offers **「改为 N 并启动」** (Switch to N and Start, when claimed by another MineDeck server) or **「改端口」** (Change Port, omitted on proxies and port `0`).
- **Windows excluded port ranges**: Hyper-V, WSL2, and Docker Desktop reserve TCP port ranges at the OS level that cannot be detected in the creation wizard. If startup reports `Permission denied` or `Address already in use`, pick another port range (such as `25575`–`25699`).
- **Cross-network play**: When friends are on different networks and the host has no public IP, use [Tunnels and Platform Accounts](./tunnels-and-accounts.md).
