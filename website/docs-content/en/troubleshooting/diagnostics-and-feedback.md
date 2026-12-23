---
title: Gathering Full Error Info and Submitting Feedback
description: Copy raw error stacks from the UI, locate log folders, submit anonymized crash reports or feedback from the app, and redact secrets before posting publicly.
order: 40
since: v3.0.0
beta: false
featured: false
tags: ["Error Info", "Details", "Copy Error", "Logs", "crash-reports", "Feedback", "Bug Report", "Redaction", "Crash Report", "Withdraw"]
updated: 2026-12-23
aliases: []
draft: false
---

When you hit a crash or error not immediately solved by built-in banners, sharing "what you clicked + the complete uncropped log or error stack" lets friends, AI, or maintainers pinpoint the root cause fast.

## 1. Copy Full Error Details Straight from the UI {#ui-copy}

- **Toast & error modal actions**: When an error toast pops up, click **「详情」** (Details) to read the uncropped message and use **「复制报错信息」** (Copy Error Info)—this copies full backend diagnostics and context rather than a truncated summary.
- **Background task logs**: When creating a server or importing a modpack/handover pack fails, open the task details to view installer output and download retry history (MineDeck keeps the crucial first 40 lines even on long logs).
- **Send to AI**: With an AI provider configured, click **「让 AI 分析」** (Ask AI to Analyze) beside the error to bundle context cleanly.

## 2. Locating Full Log Files on Disk {#log-files}

Click **「打开目录」** (Open Folder) in a server's header (desktop only) to jump straight to key folders:

| Entry / Path | Contents | When Useful |
| --- | --- | --- |
| **Server `<root>\logs\latest.log`** | Complete current/last run server log (uncropped, original encoding intact) | Boot failures, plugin/mod exceptions, player disconnects |
| **Server `<root>\crash-reports\`** | Timestamped `.txt` crash reports dumped by Minecraft / mods | Sudden crash during startup or world load |
| **`<MineDeck>\logs\ops\`** | Redacted audit log of UI edits, schedules, AI, and MCP confirmations | Tracing when or who triggered a start, stop, or config edit |

## 3. Submit a Crash Report or Feedback from the App {#in-app-report}

> [!NOTE]
> Not available in v3.5.0-beta.6 or earlier.

Neither needs a GitHub account. Nothing is sent automatically: content leaves your PC only after you review it and click **「提交」** (Submit). Only the MineDeck author can read the original submission.

**Crash reports**: After a server exits unexpectedly and is fixed, **「已恢复运行」** (Running again) appears at the top of the console.

1. Click **「查看并分享报告」** (View and Share Report) and review each section: the failure, cause, solution, changes, environment, key log lines, and mod list.
2. Every section except the failure itself can be turned off. You can rewrite the cause and the solution.
3. Click **「提交」** (Submit), or **「复制报告」** (Copy Report) to send it to someone yourself.

If the failure only happened after a long run, MineDeck cannot tell whether it is fixed and shows **「标记为已解决」** (Mark as Resolved) for you to confirm first. Past records are under **「···」→「故障记录…」** (Crash Records) on the server page, where submitted ones can be withdrawn with **「撤回提交」** (Withdraw).

**Feedback about MineDeck itself**: Open **「设置 → 关于与其他」** (Settings → About & Others), click **「反馈问题」** (Report a Problem), and fill in the problem, the steps to reproduce it, and what you expected. When the AI Assistant or an external AI tool finds a problem in MineDeck itself, it may leave a draft here for you to review and decide whether to submit.

The author turns crash reports into general solutions and publishes those without the original reports. Confirmed problems may be published on GitHub in the author's own words.

> [!WARNING]
> Before submission, MineDeck hides the player names, server names, world names, addresses, paths, and secrets it recognizes, and shows how many it hid. **It is not guaranteed to find everything**, so read the content yourself before submitting. Deleting a server also deletes its crash records, after which submitted reports can no longer be withdrawn from the app.

## 4. Redact Secrets Before Posting Publicly {#feedback}

When posting publicly in a community or on GitHub, use the website [Feedback](/feedback/) page to format environment details and sanitized templates cleanly (you can copy or download a structured report even without a GitHub account).

> [!CAUTION]
> **Double-check 3 secret categories before sharing screenshots or logs publicly**:
> 1. **API Keys** (AI provider Keys, CurseForge API Keys);
> 2. **Tunnel & Auth Credentials** (OpenFrp/SakuraFrp tokens, custom `frps` tokens, Phone Remote Admin password, `rcon.password`);
> 3. Blur desktop usernames in paths if desired, and never paste `-nogui` browser launch links containing your local session `token`.

Include these 4 essentials in every report:
1. **Steps taken** (buttons clicked, loader, and Minecraft version)
2. **Expected behavior**
3. **Actual result** (paste "Copy Error Info" text or relevant `latest.log` / `crash-reports` excerpt)
4. **System info** (e.g. Windows 11 and MineDeck version)
