---
title: Port Busy, LAN Connection Blocked, and frpc Alerts
description: Resolve FAILED TO BIND TO PORT (including Windows excluded TCP ranges), unblock Windows Firewall for LAN friends, and verify blocked frpc binaries.
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["Port Busy", "FAILED TO BIND TO PORT", "Excluded Port Range", "Hyper-V", "LAN Blocked", "Firewall", "frpc", "Antivirus", "HTTP 567", "OpenFrp", "SakuraFrp"]
updated: 2026-12-24
aliases: []
draft: false
---

Use these checks for occupied ports, LAN connection timeouts, and tunnel `frpc` startup failures.

## Port Busy / `FAILED TO BIND TO PORT` {#port-busy}

- **Occupied by another MineDeck server on this host**: Click **「改为 N 并启动」** (Switch to N and Start, when an open port suggestion exists) or **「改端口」** (Change Port) in the header startup-failure notice bar to move `server-port` to an open port (e.g., `25566`) and start.
- **Leftover process or third-party app**: Check Task Manager for stray `java.exe` processes and end any leftover server process; also ensure `query.port` and `rcon.port` do not collide with `server-port`.
- **Windows excluded TCP port ranges**: Enabling Hyper-V, WSL2, Docker Desktop, or Android emulators reserves OS-level TCP port blocks (often intersecting `25565`) that cannot be detected in the creation wizard. Inspect active reserved blocks in PowerShell and enter a port outside those ranges (such as `35565`) under **「设置 → 常用 → 服务器端口」** (Settings → Common → Server Port):

```powershell
netsh interface ipv4 show excludedportrange protocol=tcp
```

## Server Is Running, but LAN Friends Time Out {#lan-blocked}

When `127.0.0.1` joins locally while friends on the same router time out, check these four items in order:

1. **Allow Java through Windows Defender Firewall**: If the initial firewall prompt was canceled, open *Windows Security → Firewall & network protection → Allow an app through firewall*, locate **`OpenJDK Platform binary`** (or your active `java.exe`), and allow both **Private** and **Public** networks.
2. **Verify the active NIC IP**: Check **「局域网联机地址」** (LAN Connect Address) on the server's **「联机」** (Connectivity) tab; it should be an address on your router subnet (`192.168.x.x`), not `127.0.0.1` or a virtual adapter (`192.168.56.x`). If it is not the address you need, run `ipconfig` in Command Prompt on the host to find the IPv4 address of the right adapter.
3. **Keep `server-ip` empty**: Confirm `server-ip` under **「设置 → 常用」** (Settings → Common) is blank unless restricting a multi-NIC host to one internal address.
4. **AP isolation or campus Wi-Fi**: Guest Wi-Fi, dorm networks, and routers with AP/client isolation block device-to-device LAN traffic; use [Tunnels and Platform Accounts](../networking/tunnels-and-accounts.md) instead.

## `frpc` Download Failures or Antivirus Interception {#frpc-blocked}

> [!SHOT]
> Capture: Error bar on a server's Online tab reporting that frpc was blocked by antivirus software, with the Add to Exclusions button on its right
> Recommended size: 960×420

- **Antivirus blocking or removing `frpc`**: When a tunnel fails with **「frpc 被杀毒软件拦截」** (frpc was blocked by antivirus software) or **「frpc 文件已消失，可能已被杀毒软件删除」** (the frpc file has disappeared and may have been deleted by antivirus software), security software stopped `frpc` while it was being downloaded, extracted, or run. Tunneling programs such as frp are often flagged as risky; MineDeck uses the builds published by OpenFrp, SakuraFrp, and the frp project, and checks the official hash for SakuraFrp and custom `frps` clients. With other antivirus software, mark the `runtimes\frpc` and `cache\frpc` folders as trusted there and start the tunnel again. With Windows Security, follow these steps (since `v3.3.1`):
  1. Click **「加入排除项…」** (Add to Exclusions…) next to the error (desktop window only). MineDeck opens **「Windows 安全中心排除项」** (Windows Security Exclusions) under **「设置 → 存储位置」** (Settings → Storage Locations); you can also open that setting directly.
  2. Click **「加入…」** (Add…) and approve the Windows confirmation prompt to exclude `runtimes\frpc`, the download cache `cache\frpc`, and `MineDeck.exe`. Servers, cores, mods, and modpacks are still scanned as usual, and **「撤销…」** (Undo…) in the same place reverts the change.
  3. Start the tunnel again. MineDeck downloads `frpc` afresh, so there is no need to restore it from Protection history.
- **OpenFrp HTTP 567 bot block**: Since `v3.1.2`, OpenFrp binary downloads use a TLS 1.3 connection path (with a single compatible retry if TLS negotiation fails). If upstream changes still break the download, MineDeck retries automatically on the next tunnel start; if it keeps failing, the tunnel error names the exact file for this PC (`frpc_windows_amd64.zip` on Windows) and the target folder (`runtimes\frpc\openfrp\`). Extract the archive first and put the executable inside it (`frpc_windows_amd64.exe` on Windows) into that folder, not the archive itself.
- **OpenFrp log shows 「版本不受支持」 (version not supported), then 「未能获取到任何可用配置」 (no usable config received)**: The client is most likely outdated and OpenFrp no longer hands it tunnel configs. "Version not supported" only means the client is not the latest build, not necessarily that it was refused; if the problem remains after the client has been replaced, check your user token and tunnel ID. Before every OpenFrp tunnel start, MineDeck checks OpenFrp's published client version and, if it differs, downloads the current client to replace the copy under `runtimes\frpc\openfrp\`. If the download or replacement fails, it keeps using the existing client, writes the reason to the tunnel log, and tries again on the next start. On an older MineDeck, quit the app completely, delete `frpc.exe` and `frpc_windows_amd64.exe` in that folder, and start the tunnel again so it downloads the current client.
- **SakuraFrp `frpc` download fails**: MineDeck downloads SakuraFrp's official `frpc` for this PC's system automatically and checks it against the hash SakuraFrp publishes, so no manual download is needed; when SakuraFrp releases a new version, the next tunnel start replaces it automatically. If a download fails, the tunnel card says which step failed and the next start retries. If it keeps failing, download the exact file named in the tunnel error (`frpc_windows_amd64.exe` on Windows) from the software download page of your SakuraFrp panel and put it into `runtimes\frpc\natfrp\`. A `frpc` you placed earlier does not need to be deleted: if it matches SakuraFrp's current version it keeps being used, and an older one is replaced with the current official build.
- **"Cannot decrypt credentials" after switching PCs or Windows users**: On Windows, credentials in `tunnels.json` use DPAPI keys bound to the original PC and user profile; re-enter access tokens or reconnect platform accounts as prompted.
