---
title: Schedules, Crash Auto-Restart, and Webhooks
description: Configure daily scheduled restarts, console commands, and backups, enable backoff crash auto-restart, and push server events to external HTTP Webhooks.
order: 60
since: v3.0.0
beta: false
featured: false
tags: ["Schedules", "Auto-Restart", "Crash Recovery", "Auto-Backup", "Notifications & Integrations", "Webhook", "instance.crash", "player.join"]
updated: 2026-12-24
aliases: []
draft: false
---

Configure per-server **「定时任务」** (Schedules), **「崩溃自动重启」** (Crash Auto-Restart), and **「随 MineDeck 启动」** (Start with MineDeck), or set up global Webhooks under **「通知与集成」** (Notifications & Integrations) in **「设置 → 关于与其他」** (Settings → About & Others) to send event notifications.

> [!SHOT]
> Capture: Server details「定时任务」tab showing the「崩溃自动重启」and「随 MineDeck 启动」switches, the task list, and the「添加定时任务」row (task type, run mode, time)
> Recommended size: 1280×820

## Per-Server Schedules {#schedules}

Open a server's **「定时任务」** (Schedules) tab, choose a task type and run mode under **「添加定时任务」** (Add Schedule), click **「添加」** (Add), and save:

- **Run mode**:
  - **「每天」** (Daily): Enter a daily `HH:MM` (24-hour format); single-digit inputs like `4:5` normalize automatically to `04:05`.
  - **「每隔」** (Every): Runs at a fixed interval aligned to `00:00` each day (every 1 hour means on the hour). The shortest interval is 5 minutes for commands, 30 minutes for backups, and 1 hour for restarts; the longest is 12 hours.
- **Three task types**:
  1. **「重启」** (Restart): Broadcasts countdown notices in game chat, stops the server, and relaunches it (waits a few seconds if the port has not released yet).
  2. **「命令」** (Command): Sends a console command while the server is running (such as `say Maintenance notice` or `save-all`).
  3. **「备份」** (Backup): Triggers a world save backup at the configured time. **「每天」** backups run even when the server is stopped; **「每隔」** backups are skipped while the server is stopped and has not run since the last scheduled backup (the save has not changed), with one catch-up backup after it stops. Since `v3.2.0-beta.5`, if the server is starting or stopping when triggered, MineDeck waits briefly for state to settle before running and records the action in the audit log. Scheduled backups are counted separately; see [World Backups, Restore, and Storage Paths](./backups-and-storage.md#storage) for retention.
- **One-click presets**: **「每小时存档」** (Hourly Save: back up the save every hour) and **「每小时扫地」** (Hourly Sweep: clear dropped items every hour; skipped when the server is not running).
- **Folders**: Tasks can be grouped into folders; choose one when adding a task or click **「新建文件夹…」** (New Folder…).

> [!NOTE]
> Schedules and Crash Auto-Restart settings are not included when migrating a server via [Handover Packs (`.mdpack`)](../server-setup/adopt-and-handover.md); configure them again on the destination PC.

## Crash Auto-Restart {#auto-restart}

Toggle **「崩溃自动重启」** (Crash Auto-Restart) on the **「定时任务」** (Schedules) tab (off by default):

- **Backoff schedule**: Relaunches an unexpectedly exited server after **`10s` → `30s` → `60s`**; stops retrying after 3 consecutive failures.
- **Stable runtime reset**: If the server ran continuously for over **10 minutes** before crashing, the failure counter resets to zero first.
- **Port-busy retries**: If the port is still held during auto-restart, MineDeck retries at the same backoff intervals (logging the wait in console) and counts each attempt toward the 3-try cap.
- **Manual stops excluded**: Clicking **「停止」** (Stop) in the UI, typing `stop` in console, running `/stop` in game as OP, or clicking Start/Stop during a backoff wait cancels auto-restart.
- **Linked tunnels**: Any [tunnel set to Follow Server Start](../networking/tunnels-and-accounts.md) comes back up after a crash auto-restart: the tunnel closes when the server has been down for ~5 seconds, and a crash auto-restart waits at least 10 seconds, so the tunnel closes first and returns with the server.

## Start with MineDeck and Stopping at Shutdown {#autostart}

With **「随 MineDeck 启动」** (Start with MineDeck) on in the **「定时任务」** tab, the server starts automatically every time MineDeck starts (including when MineDeck is launched at sign-in); several servers start one after another. A failed start is not retried, and the reason is shown in that server's notice.

- **「开机自动启动 MineDeck」** (Launch MineDeck at Sign-in) is turned on under **「设置 → 关于与其他」** (Settings → About & Others) and takes effect only after you sign in to Windows. If the PC powers on by schedule and stays at the sign-in screen, neither MineDeck nor the servers start.
- **Servers stop first at shutdown, restart, or sign-out** (since `v3.5.0`): When Windows shuts down, restarts, or signs out, MineDeck first stops the running servers and saves their worlds, then exits. With a large world, Windows shows "正在停止服务器" (Stopping servers); wait for it to finish, because choosing "Shut down anyway" may lose recent progress. A scheduled shutdown may force programs to close, so leave time for the servers to stop before it.

## Global Webhook Notifications {#webhook}

Under **「通知与集成」** (Notifications & Integrations) in global **「设置 → 关于与其他」** (Settings → About & Others), enter an external HTTP endpoint in **「Webhook 事件推送（选填）」** (Webhook Event Push, optional) and save it to receive `POST` JSON payloads on key events (retried automatically on failure, up to 3 total attempts):

> [!SHOT]
> Capture: The「通知与集成」section of the global「设置 → 关于与其他」page showing the「Webhook 事件推送（选填）」input and the save button
> Recommended size: 1120×480

### Sample JSON Payload {#sample-json-payload}

```json
{
  "type": "player.join",
  "time": "2026-07-12T03:00:00+08:00",
  "data": { "instance": "My Server", "player": "Steve" }
}
```

### Supported Event Types (9 Total) {#supported-event-types-9-total}

| Event `type` | Trigger |
| --- | --- |
| `instance.start` | A server begins starting |
| `instance.startfail` | A server set to start with MineDeck failed to start automatically |
| `instance.stop` | A server stops |
| `instance.crash` | A server exits abnormally |
| `player.join` | A player joins the server |
| `player.leave` | A player leaves the server |
| `backup.done` | A world backup finishes writing |
| `tunnel.up` | A tunnel comes online |
| `tunnel.down` | A tunnel stops |

> [!NOTE]
> When viewing **「通知与集成」** under **「设置 → 关于与其他」** (Settings → About & Others) through the phone remote management page, the path and query string after the Webhook host are masked as `***` (for example, `https://hook.example/***`). Saving without changes preserves the full URL; changing the Webhook URL from a remote device requires entering the complete URL again.
