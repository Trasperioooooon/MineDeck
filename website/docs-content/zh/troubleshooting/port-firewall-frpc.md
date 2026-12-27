---
title: 端口占用、局域网连不上与 frpc 被拦
description: 解决 FAILED TO BIND TO PORT 端口被占（含 Windows 系统保留段）、局域网无法连入以及 OpenFrp/樱花穿透 frpc 被拦截问题。
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["端口被占", "FAILED TO BIND TO PORT", "保留端口", "Hyper-V", "局域网连不上", "防火墙", "frpc", "杀毒软件", "HTTP 567", "OpenFrp", "樱花穿透"]
updated: 2026-12-24
aliases: []
draft: false
---

联机时遇到端口打不开、同一路由器好友超时或隧道 `frpc` 无法启动，按以下三类情况排查。

## 开服提示端口被占 / `FAILED TO BIND TO PORT` {#port-busy}

- **同机另一台 MineDeck 服务器占用**：点击页头启动失败提示区中的 **「改为 N 并启动」**（存在可用建议端口时）或 **「改端口」**，将 `server-port` 改为空闲端口（如 `25566`）后保存并启动。
- **进程残留或其他软件占用**：检查任务管理器是否存在残留的旧 `java.exe`，确认非其他运行中服务器后结束进程；若开启了 Query 或 RCON，确认 `query.port` 与 `rcon.port` 未与游戏端口冲突。
- **Windows 系统保留端口冲突**：开启 Hyper-V、WSL2、Docker Desktop 或安卓模拟器后，Windows 会划分多段系统保留 TCP 端口（可能覆盖 `25565` 周边端口），新建向导无法提前探测。可在 PowerShell 运行以下命令查看当前保留区间，再挑选区间之外的端口（如 `35565`）填入 **「设置 → 常用 → 服务器端口」**：

```powershell
netsh interface ipv4 show excludedportrange protocol=tcp
```

## 服务器运行中但局域网好友连不上 {#lan-blocked}

本机 `127.0.0.1` 可正常进入，同一路由器好友一直超时，按顺序检查以下四项：

1. **检查 Windows 防火墙放行**：若首次启动时取消了防火墙确认弹窗，打开「Windows 安全中心 → 防火墙和网络保护 → 允许应用通过防火墙」，找到 **`OpenJDK Platform binary`**（或实际使用的 `java.exe`），勾选对应的「专用 / 公用」网络权限并保存。
2. **核对网卡 IP**：在服务器详情页的 **「联机」** 标签查看 **「局域网联机地址」**，应为路由器分配的局域网 IP（通常为 `192.168.x.x`）；不要发送 `127.0.0.1` 或 VMware/VirtualBox 虚拟网卡地址（如 `192.168.56.x`）。显示的不是所需地址时，在主机的命令提示符中运行 `ipconfig` 查看对应网卡的 IPv4 地址。
3. **核对 `server-ip` 留空**：在 **「设置 → 常用」** 确认 `server-ip` 为空白；误填其他内网或公网 IP 会导致无法监听或连入失败。
4. **确认路由器未开 AP 隔离**：校园网或开启「客人 Wi-Fi / AP 隔离」的路由器禁止局域网设备互访，此时须改用 [内网穿透与平台账户](../networking/tunnels-and-accounts.md) 提供的公网地址。

## 内网穿透 `frpc` 无法下载或被安全软件拦截 {#frpc-blocked}

> [!SHOT]
> 要拍什么：服务器详情页「联机」中隧道启动失败、提示「frpc 被杀毒软件拦截」的报错条，右侧为「加入排除项…」按钮
> 建议尺寸：960×420

- **安全软件拦截或移除 `frpc`**：隧道启动失败并提示「frpc 被杀毒软件拦截」或「frpc 文件已消失，可能已被杀毒软件删除」时，表示 `frpc` 在下载、解压或运行时被安全软件拦下。frp 类内网穿透程序常被误报为风险软件；MineDeck 使用的是 OpenFrp、樱花穿透与 frp 官方发布的版本，樱花穿透与自定义 `frps` 所用的 `frpc` 会核对官方校验值。使用 Windows 安全中心时，按以下步骤处理（自 `v3.3.1` 起）；使用其他杀毒软件时，在该软件中将 `runtimes\frpc` 与 `cache\frpc` 两个文件夹设为信任，再重新启动隧道：
  1. 点击报错旁的 **「加入排除项…」**（仅窗口版显示），程序跳转到 **「设置 → 存储位置」** 的 **「Windows 安全中心排除项」**；也可以直接打开该设置。
  2. 点击 **「加入…」**，在 Windows 弹出的确认窗口中同意，将 `runtimes\frpc`、下载缓存 `cache\frpc` 与 `MineDeck.exe` 加入排除项。服务器、核心、模组与整合包仍照常扫描，之后可在同一处点击 **「撤销…」**。
  3. 重新启动隧道，MineDeck 会重新下载 `frpc`，无需到「保护历史记录」中还原。
- **OpenFrp 下载遇到 HTTP 567 拦截**：`v3.1.2` 起 MineDeck 对 OpenFrp 下载使用 TLS 1.3 线路（仅在握手失败时回退一次兼容连接）。若服务商策略变动仍导致下载失败，下次启动隧道时会自动重试；持续失败时，隧道报错说明中写明当前电脑应下载的确切文件（Windows 上为 `frpc_windows_amd64.zip`）与目标文件夹（`runtimes\frpc\openfrp\`）。下载后先解压，将其中的可执行文件（Windows 上为 `frpc_windows_amd64.exe`）放入该文件夹，不要直接放入压缩包。
- **OpenFrp 日志提示「版本不受支持」，随后提示「未能获取到任何可用配置」**：多半是客户端版本过旧，OpenFrp 不再下发隧道配置。「版本不受支持」只说明当前不是最新版，不一定就是被拒绝的原因；更换新版后仍然如此时，再核对用户密钥与隧道 ID。MineDeck 每次启动 OpenFrp 隧道前都会核对 OpenFrp 公布的当前版本，不一致时自动下载新版并替换 `runtimes\frpc\openfrp\` 中的客户端；下载或替换失败时继续使用原有版本，原因写入隧道日志，下次启动再试。仍在使用旧版 MineDeck 时，先完全退出 MineDeck，删除该文件夹中的 `frpc.exe` 与 `frpc_windows_amd64.exe`，再启动隧道，程序会重新下载当前版本。
- **樱花穿透的 `frpc` 下载失败**：樱花穿透的 `frpc` 由 MineDeck 按当前电脑的系统从樱花官方自动下载，并核对官方给出的校验值，无需手动下载；樱花发布新版本后，下次启动隧道时也会自动更换。下载失败时卡片说明失败的步骤，下次启动隧道会自动重试。持续失败时，按隧道报错说明中的确切文件名（Windows 上为 `frpc_windows_amd64.exe`），从樱花管理面板的「软件下载」下载后放入 `runtimes\frpc\natfrp\`。此前手动放置过的 `frpc` 无需删除：与樱花当前版本一致的继续使用，旧版本会自动更换为官方当前版本。
- **换电脑或切换 Windows 用户后提示凭据解不开**：Windows 版 `tunnels.json` 中的加密凭据基于当前电脑及当前 Windows 用户的 DPAPI 加密；迁移后按界面提示重新填写访问密钥或重新授权连接平台账户。
