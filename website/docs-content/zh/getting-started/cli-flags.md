---
title: 启动参数与无窗口运行
description: 使用 -nogui、-minimized、-port 和 -mcp 命令行参数控制 MineDeck 启动行为，以及独立使用 run.bat 的规则。
order: 50
since: v3.0.0
beta: false
featured: false
tags: ["命令行", "CLI", "nogui", "minimized", "port", "mcp", "后台运行", "run.bat", "token"]
updated: 2026-12-24
aliases: []
draft: false
---

日常使用直接双击 `MineDeck.exe` 即可。需要后台挂服、指定网页面板端口或作为外部 MCP 工具子进程运行时，可传入以下命令行参数。

## 支持的命令行参数 {#flags}

| 参数 | 作用说明 | 适用场景 |
| --- | --- | --- |
| `-nogui` | 只启动本地后台与 Web 服务，不打开桌面窗口 | 长期挂服、配合手机远程管理或仅通过浏览器访问面板 |
| `-minimized` | 启动后直接缩进系统托盘，不激活前台窗口 | 开启开机自启时自动携带，或静默启动至托盘 |
| `-port <端口>` | 指定本地面板监听端口（默认 `27333`） | 固定默认端口；若指定端口被占则自动改用随机端口 |
| `-mcp` | 不开窗口、不初始化服务器列表，作为外部 AI 工具的 stdio 桥接子进程运行 | 由外部 AI 工具启动，例如 Claude Desktop、Cursor、Claude Code |

## 使用 `-nogui` 无窗口模式 {#nogui}

发布版 `MineDeck.exe` 编译为 Windows 窗口程序，直接在命令行运行 `-nogui` 不会在当前控制台输出文字。启动时需将标准错误输出重定向到文件，以获取本次生成的一次性本机访问 `token` 与监听端口：

```powershell
.\MineDeck.exe -nogui 2> minedeck-out.log
```

等待几秒后查看 `minedeck-out.log`，其中会记录类似 `MineDeck 已启动: http://127.0.0.1:27333/?token=...` 的本机完整访问地址。

> [!WARNING]
> 该 URL 中的 `token` **仅在当前这次运行内有效**，用于标识主机本机控制台会话。局域网内其他设备通过 **「设置 → 手机远程管理」** 设定的访问密码访问面板，不要将本机含 `token` 的地址转发给他人。

## 开机自启与 `-minimized` {#minimized}

在 **「设置 → 关于与其他」** 打开 **「开机自动启动 MineDeck」** 后，MineDeck 会在当前用户的 Windows 启动项写入：

```text
"<程序文件夹>\MineDeck.exe" -minimized
```

进入 Windows 桌面后程序会自动收在系统托盘，不会弹出主窗口；右键托盘图标可执行 **「打开 MineDeck」** 或 **「全部停止并退出」**。

## 使用 `-mcp` 接入外部工具 {#mcp-bridge}

支持标准输入输出（stdio）的外部 AI 客户端会直接拉起 `MineDeck.exe -mcp` 作为子进程：

- 同一文件夹下的 `MineDeck.exe` 主程序必须已经运行，且在 **「设置 → AI（可选）→ 外部 AI 工具」** 打开了 **「允许外部 AI 工具连接」**。
- 桥接进程会读取程序文件夹下 `data\mcp\runtime.json`，核对进程与路径匹配后将请求转发给正在运行的本机端口。
- 即使之后重置 MCP 令牌或重启更换了本地端口，stdio 客户端也无需修改本地启动配置。

完整配置步骤见 [接入外部 AI 工具（MCP）](../ai-and-mcp/mcp-setup.md)。

## 服务器文件夹里的 `run.bat` {#run-bat}

Windows 版在每台创建、接管或导入完成的服务器文件夹内维护启动脚本 `run.bat`，参数与 **「设置 → 启动与内存」** 同步。Linux 版使用 `run.sh`。

- 脱离 MineDeck 单独启动该服务器时，双击对应文件夹下的 `run.bat` 即可沿用相同 Java 与 JVM 参数启动。
- 在 MineDeck 外部手动运行该服务器期间，不要同时回到 MineDeck 对它触发 **「换地图」** 或 **「备份还原」**，以免世界存档发生文件锁冲突。
