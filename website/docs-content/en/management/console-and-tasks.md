---
title: Console, Background Tasks, and Audit Logs
description: Stream live console logs, switch UTF-8/GBK encoding, use Tab command completion, guard online players before stopping, track background tasks, and inspect redacted audit logs.
order: 10
since: v3.0.0
beta: false
featured: false
tags: ["Console", "Logs", "GBK", "UTF-8", "Tab Completion", "Background Tasks", "Audit Log", "logs/ops", "Open Folder"]
updated: 2026-12-25
aliases: []
draft: false
---

Opening a server defaults to the **「控制台」** (Console) tab for start/stop control, live logs, command input, and crash diagnostics.

> [!SHOT]
> Capture: Server details「控制台」tab showing the connect address and「···」menu in the header, the「字号和编码」control in the toolbar, colored log stream, and Tab command completion popup
> Recommended size: 1440×900

## Core Console Features {#console}

- **Live logs and history replay**: Loads recent history on open and streams new lines via SSE (Server-Sent Events); `WARN` and `ERROR` lines are highlighted, with keyword filtering, **「复制全部」** (Copy All), and **「导出为 TXT」** (Export as TXT).
- **Font size and encoding**: **「字号和编码」** (Font Size & Encoding) in the toolbar adjusts the console font size and switches the encoding. Console output defaults to **UTF-8** (options are `自动` / `UTF-8` / `GBK`, saved per server and applied to subsequent output). Switch to **GBK** if legacy Windows plugins or scripts print garbled characters.
- **Command bar and Tab completion**: Press Up/Down arrows to cycle command history, and press **`Tab`** to autocomplete common Minecraft commands and currently online player names (no leading `/` required).
- **Connect address**: The header shows the connect address (the public address when the server has a public tunnel, otherwise the LAN address) with a copy button; the **「联机」** (Connectivity) tab also lists the LAN connect address and the address on each virtual LAN.
- **Folder shortcuts** (host desktop only): **「打开服务器文件夹」** (Open Server Folder) in the header **「···」** menu opens the server folder in File Explorer; the console toolbar offers **「打开日志文件夹」** (Open Logs Folder) and **「打开崩溃报告文件夹」** (Open Crash Reports Folder); **「···」→「打开文件夹」** (Open Folder) on a server card on the home view jumps directly to the mods, plugins, world, logs, crash-reports, and backups folders.
- **Error banner**: When a server fails to launch or crashes, a diagnostic banner appears above the console; if AI is configured, **「让 AI 分析」** (Ask AI to Analyze) is shown. See the [Console Error Banner Index](../troubleshooting/error-banner-index.md). Once the server is fixed, this area offers to share an anonymized crash report; past records are under **「···」→「故障记录…」** (Crash Records). See [Submit a Crash Report or Feedback](../troubleshooting/diagnostics-and-feedback.md#in-app-report).

## Graceful Shutdown, Restart Guard, and Port Checks {#safe-stop}

- **Online player confirmation**: For non-proxy servers, clicking **「停止」** (Stop) or **「重启」** (Restart) while players are connected opens a confirmation dialog showing the online count before saving and stopping.
- **Exit timeout and process cleanup**: Stopping sends `stop` first and waits up to ~`30 seconds` before force-terminating an unresponsive process. Exiting MineDeck stops running servers and linked tunnels first (Java and `frpc` run in the same Windows Job Object to prevent orphan child processes).
- **Pre-launch port probe**: Before starting Java, MineDeck attempts to bind `server-ip` and `server-port` (skipped for proxies and port `0`). Conflicts with another MineDeck server offer **「改为 N 并启动」** (Change to N and Start); external conflicts show **「改端口」** (Change Port), and Windows excluded port ranges are flagged explicitly.

## Tracking Background Tasks {#tasks}

Server creation, Java downloads, modpack imports, and `.mdpack` handover exports and imports run as background tasks. When converting a full client, MineDeck also analyzes mods, verifies startup if requested, and builds the server pack in the background. Click **「返回工具箱」** (Back to Toolbox) on the task page to see the results.

> [!SHOT]
> Capture: The「后台任务」row in the notice area at the top of the home view and the step log on a task page showing preserved first 40 log lines and cancel state
> Recommended size: 1280×760

- **Progress and logs**: Page navigation or reloads do not interrupt tasks. In the **「后台任务」** (Background Tasks) row of the notice area at the top of the home view, click **「查看进度」** (View Progress) or **「查看结果」** (View Result) to open a task and see its step progress and log. Long creation/import logs preserve the first 40 lines plus recent tail lines and mark omitted lines in between.
- **Slow-download notice (30s)**: After ~30 seconds without progress or log updates, the task view notes slow downloads or active retries, and failure snapshots record the last contacted host.
- **Cancellation and restart cleanup**: Server creation, modpack imports, and handover imports can be canceled during eligible stages while cleaning temporary folders. Restarting MineDeck preserves files on disk; records of finished tasks clear on exit, while failed tasks that support retry (creation except from a map, modpack import, adoption, handover export or import, install list, core reinstall, and Java download or switch) are kept, remain visible after reopening, and can be retried. At most 50 are kept, and records of other failed tasks clear on exit, so copy any error you need first.

## Audit Logs (`logs/ops/`) {#ops-logs}

UI mutations, scheduled tasks, crash auto-restarts, and confirmed **AI Assistant** or **MCP client** write operations are recorded under `logs\ops\` in the MineDeck app folder:

- Read-only page views and log reads are not recorded.
- API Keys, passwords, access tokens, Webhook URLs, and sensitive `server.properties` fields (such as `rcon.password`) are masked as `***` before writing.
