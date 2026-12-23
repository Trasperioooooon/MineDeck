---
title: Schedules, Crash Auto-Restart, and Webhooks
description: Configure daily scheduled restarts, console commands, and backups, enable backoff crash auto-restart, and push server events to external HTTP Webhooks.
order: 60
since: v3.0.0
beta: false
featured: false
tags: ["Schedules", "Auto-Restart", "Crash Recovery", "Auto-Backup", "Notifications & Integrations", "Webhook", "instance.crash", "player.join"]
updated: 2026-11-18
aliases: []
draft: false
---

Configure per-server **「定时任务」** (Schedules) and **「崩溃自动重启」** (Crash Auto-Restart), or set up global **「设置 → 通知与集成」** (Settings → Notifications & Integrations) Webhooks to send event notifications.

> [!SHOT]
> Capture: Server details「定时任务」tab showing the「崩溃自动重启」toggle, daily schedule list, and time/action inputs
> Recommended size: 1280×820

## Per-Server Daily Schedules {#schedules}

Open a server's **「定时任务」** (Schedules) tab to configure daily tasks at a fixed `HH:MM` time:

- **Execution time**: Enter daily `HH:MM` (24-hour format); single-digit inputs like `4:5` normalize automatically to `04:05`.
- **Three supported action types**:
  1. **Scheduled Restart (**「定时重启」**)**: Broadcasts countdown notices in game chat, stops the server, and relaunches it (waits a few seconds if the port has not released yet).
  2. **Scheduled Command (**「定时命令」**)**: Sends a console command while the server is running (such as `say Maintenance notice` or `save-all`).
  3. **Scheduled Backup (**「定时备份」**)**: Triggers a world save backup at the configured time. Since `v3.2.0-beta.5`, if the server is starting or stopping when triggered, MineDeck waits briefly for state to settle before running and records the action in the audit log.

> [!NOTE]
> Schedules and Crash Auto-Restart settings are not included when migrating a server via [Handover Packs (`.mdpack`)](../server-setup/adopt-and-handover.md); configure them again on the destination PC.

## Crash Auto-Restart {#auto-restart}

Toggle **「崩溃自动重启」** (Crash Auto-Restart) on the **「定时任务」** (Schedules) tab (off by default):

- **Backoff schedule**: Relaunches an unexpectedly exited server after **`10s` → `30s` → `60s`**; stops retrying after 3 consecutive failures.
- **Stable runtime reset**: If the server ran continuously for over **10 minutes** before crashing, the failure counter resets to zero first.
- **Port-busy retries**: If the port is still held during auto-restart, MineDeck retries at the same backoff intervals (logging the wait in console) and counts each attempt toward the 3-try cap.
- **Manual stops excluded**: Clicking **「停止」** (Stop) in the UI, typing `stop` in console, running `/stop` in game as OP, or clicking Start/Stop during a backoff wait cancels auto-restart.
- **Linked tunnels**: Any [tunnel set to Follow Server Start](../networking/tunnels-and-accounts.md) stays active across crash restarts (tunnels stop only if the server stays down for ~5 seconds).

## Global Webhook Notifications {#webhook}

Under global **「设置 → 通知与集成」** (Settings → Notifications & Integrations), enter an external HTTP endpoint to receive `POST` JSON payloads on key events (retried automatically on failure, up to 3 total attempts):

> [!SHOT]
> Capture: Global「设置 → 通知与集成」page showing the Webhook URL input and save bar
> Recommended size: 1120×480

### Sample JSON Payload

```json
{
  "type": "player.join",
  "time": "2026-07-12T03:00:00+08:00",
  "data": { "instance": "My Server", "player": "Steve" }
}
```

### Supported Event Types (8 Total)

| Event `type` | Trigger |
| --- | --- |
| `instance.start` | A server finishes starting up |
| `instance.stop` | A server stops |
| `instance.crash` | A server exits abnormally |
| `player.join` | A player joins the server |
| `player.leave` | A player leaves the server |
| `backup.done` | A world backup finishes writing |
| `tunnel.up` | A tunnel comes online |
| `tunnel.down` | A tunnel stops |

> [!NOTE]
> When viewing **「设置 → 通知与集成」** (Settings → Notifications & Integrations) over **「手机远程管理」** (Phone & LAN Remote Management), the path and query string after the Webhook host are masked as `***` (for example, `https://hook.example/***`). Saving without changes preserves the full URL; changing the Webhook URL from a remote device requires entering the complete URL again.
