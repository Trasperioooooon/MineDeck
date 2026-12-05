---
title: Gathering Full Error Info and Submitting Feedback
description: Copy uncropped error info from the UI, locate latest.log and crash-reports folders, and redact secrets before sharing reports.
order: 40
since: v3.0.0
beta: false
featured: false
tags: ["Error Info", "Details", "Copy Error", "Logs", "crash-reports", "Feedback", "Bug Report", "Redaction"]
updated: 2026-11-18
aliases: []
draft: false
---

For failures not covered by console error banners, collect the reproduction steps along with complete raw error details and logs.

## Copy Full Error Details Straight from the UI {#ui-copy}

- **Error toasts and cards**: Click **「详情」** (Details) to inspect the full uncropped message, and use **「复制报错信息」** (Copy Error Info) to copy complete backend error text and stack context rather than a shortened summary.
- **Background task logs**: When server creation, modpack import, or handover import fails, open the task details screen to inspect or copy full installer output and download retry logs (the first 40 lines are preserved on long logs).
- **AI analysis preview**: With an AI provider configured, click **「让 AI 分析」** (Ask AI to Analyze) to assemble redacted config, error, and tail log context into the **「发给 AI 之前，先看一眼」** (Preview before sending to AI) confirmation modal before sending.

> [!SHOT]
> Capture: Error Details modal showing the "Copy Error Info" button, or server header "Open Folder" dropdown menu listing logs and crash-reports
> Recommended size: 880×560

## Locating Full Log Files on Disk {#log-files}

On the host PC, click **「打开文件夹」** (Open Folder) in the server header to open key folders directly (host-only):

| Entry / path | Contents | When useful |
| --- | --- | --- |
| **Server folder `logs\latest.log`** | Complete current or last-run server log (uncropped, original encoding) | Startup errors, mod/plugin exceptions, player disconnects |
| **Server folder `crash-reports\`** | Timestamped `.txt` crash reports dumped by Minecraft or mods | Crashes during startup or world load |
| **`<MineDeck folder>\logs\ops\`** | Redacted audit log of UI actions, schedules, AI, and MCP confirmations | Tracing when or what triggered a start, stop, or setting change |

## Redacting Secrets Before Sharing Feedback {#feedback}

Use the [Feedback](/feedback/) page to format environment details and redacted templates cleanly (you can copy or download the report locally even without a GitHub account; the form uploads nothing on its own).

> [!CAUTION]
> **Verify three secret categories are removed before sharing screenshots or logs**:
> 1. **API Keys** (AI provider keys, CurseForge API Keys);
> 2. **Tunnel & Auth Credentials** (OpenFrp/SakuraFrp tokens, custom `frps` tokens, Phone Remote Management password, `rcon.password`);
> 3. **Local host identifiers**: Mask Windows usernames in screenshots if desired, and never share `-nogui` browser launch URLs containing your localhost session `token`.

Include these four items in any bug report:

1. **Steps taken**: Buttons clicked, server core, and Minecraft version.
2. **Expected behavior**: What should have occurred.
3. **Actual result**: Paste **「复制报错信息」** (Copy Error Info) output or attach relevant `latest.log` / `crash-reports` excerpts and screenshots.
4. **System info**: Windows version (e.g., Windows 11) and current MineDeck version.
