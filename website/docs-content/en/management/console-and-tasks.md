---
title: Console, Background Tasks, and Audit Logs
description: Stream live console logs, switch UTF-8/GBK encoding, use Tab command completion, guard online players before stopping, track background tasks, and inspect redacted audit logs.
order: 10
since: v3.0.0
beta: false
featured: false
tags: ["Console", "Logs", "GBK", "UTF-8", "Tab Completion", "Background Tasks", "Audit Log", "logs/ops", "Open Folder"]
updated: 2026-12-23
aliases: []
draft: false
---

Opening a server defaults to the **「控制台」** (Console) tab for start/stop control, live logs, command input, and crash diagnostics.

> [!SHOT]
> Capture: Server details「控制台」tab showing header「连接地址」,「打开文件夹」dropdown, encoding selector, colored log stream, and Tab command completion popup
> Recommended size: 1440×900

## Core Console Features {#console}

- **Live logs and history replay**: Loads recent history on open and streams new lines via SSE (Server-Sent Events); `WARN` and `ERROR` lines are highlighted, with keyword filtering and font-size controls (`A-` / `A+`).
- **Encoding toggle**: Console output defaults to **UTF-8** (toolbar offers `自动` / `UTF-8` / `GBK`, saved per server). Switch to **GBK** if legacy Windows plugins or scripts print garbled characters.
- **Command bar and Tab completion**: Press Up/Down arrows to cycle command history, and press **`Tab`** to autocomplete common Minecraft commands and currently online player names (no leading `/` required).
- **Connect Address**: Shows the LAN **「连接地址」** (Connect Address) in the header with a **「复制」** (Copy) button and **「换一个 IP」** (Switch IP) when multiple network interfaces exist.
- **Folder shortcuts**: Click **「打开文件夹」** (Open Folder, host desktop only) to open the server folder in File Explorer or jump directly to `mods`, `plugins`, `world`, `logs`, or `crash-reports`.
- **Error banner**: When a server fails to launch or crashes, a diagnostic banner appears above the console; if AI is configured, **「让 AI 分析」** (Ask AI to Analyze) is shown. See the [Console Error Banner Index](../troubleshooting/error-banner-index.md). Once the server is fixed, this area offers to share an anonymized crash report; past records are under **「···」→「故障记录…」** (Crash Records). See [Submit a Crash Report or Feedback](../troubleshooting/diagnostics-and-feedback.md#in-app-report).

## Graceful Shutdown, Restart Guard, and Port Checks {#safe-stop}

- **Online player confirmation**: For non-proxy servers, clicking **「停止」** (Stop) or **「重启」** (Restart) while players are connected opens a confirmation dialog showing the online count before saving and stopping.
- **Exit timeout and process cleanup**: Stopping sends `stop` first and waits up to ~`30 seconds` before force-terminating an unresponsive process. Exiting MineDeck stops running servers and linked tunnels first (Java and `frpc` run in the same Windows Job Object to prevent orphan child processes).
- **Pre-launch port probe**: Before starting Java, MineDeck attempts to bind `server-ip` and `server-port` (skipped for proxies and port `0`). Conflicts with another MineDeck server offer **「改成 N 并启动」** (Change to N and Start); external conflicts show **「改端口」** (Change Port), and Windows excluded port ranges are flagged explicitly.

## Tracking Background Tasks {#tasks}

Server creation, Java downloads, modpack imports, and `.mdpack` handover exports/imports run as background tasks:

> [!SHOT]
> Capture: 「后台任务」section on the Servers or Create Server page and a single task detail view showing preserved first 40 log lines and cancel state
> Recommended size: 1280×760

- **Progress and logs**: Page navigation or reloads do not interrupt tasks. View active and recent jobs under **「后台任务」** (Background Tasks) on the **「服务器」** (Servers) and **「新建服务器」** (Create Server) pages. Long creation/import logs preserve the first 40 lines plus recent tail lines and mark omitted lines in between.
- **Slow-download notice (30s)**: After ~30 seconds without progress or log updates, the task view notes slow downloads or active retries, and failure snapshots record the last contacted host.
- **Cancellation and restart cleanup**: Server creation, modpack imports, and handover imports can be canceled during eligible stages while cleaning temporary folders. Restarting MineDeck preserves files on disk, while the in-memory task history from the previous session clears on exit.

## Audit Logs (`logs/ops/`) {#ops-logs}

UI mutations, scheduled tasks, crash auto-restarts, and confirmed **AI Assistant** or **MCP client** write operations are recorded under `logs\ops\` in the MineDeck app folder:

- Read-only page views and log reads are not recorded.
- API Keys, passwords, access tokens, Webhook URLs, and sensitive `server.properties` fields (such as `rcon.password`) are masked as `***` before writing.
