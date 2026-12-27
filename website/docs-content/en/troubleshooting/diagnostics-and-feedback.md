---
title: Gathering Full Error Info and Submitting Feedback
description: Copy uncropped error info from the UI, locate log folders, submit anonymized crash reports or feedback from the app, and redact secrets before posting publicly.
order: 40
since: v3.0.0
beta: false
featured: false
tags: ["Error Info", "Details", "Copy Error", "Logs", "crash-reports", "Feedback", "Bug Report", "Redaction", "Crash Report", "Withdraw"]
updated: 2026-12-25
aliases: []
draft: false
---

For failures not covered by console error banners, collect the reproduction steps along with complete raw error details and logs.

## Copy Full Error Details Straight from the UI {#ui-copy}

- **Error toasts and cards**: Click **「详情」** (Details) to inspect the full uncropped message, and use **「复制报错信息」** (Copy Error Info) to copy complete backend error text and stack context rather than a shortened summary.
- **Background task logs**: When server creation, modpack import, or handover import fails, open the task details screen to inspect or copy full installer output and download retry logs (the first 40 lines are preserved on long logs). If **「开服验证」** (Launch Verification) fails while converting a full client, check the log under **「验证结果」** (Verification Results) in [Toolbox](../management/toolbox.md#serverpack). If a crash report is available, click **「复制崩溃报告摘要」** (Copy Crash Report Summary).
- **AI analysis preview**: With an AI provider configured, click **「让 AI 分析」** (Ask AI to Analyze) to assemble redacted config, error, and tail log context. MineDeck opens **「发送预览」** (Send Preview) first and sends only after you confirm.

> [!SHOT]
> Capture: Error Details modal showing the "Copy Error Info" button, or the「打开日志文件夹」and「打开崩溃报告文件夹」buttons in the console toolbar
> Recommended size: 880×560

## Locating Full Log Files on Disk {#log-files}

On the Windows host PC, open the server's **「控制台」** (Console) tab: **「打开日志文件夹」** (Open Logs Folder) and **「打开崩溃报告文件夹」** (Open Crash Reports Folder) in the toolbar open the first two locations below, and **「打开服务器文件夹」** (Open Server Folder) in the header **「···」** menu opens the server folder itself (all host-only):

| Entry / path | Contents | When useful |
| --- | --- | --- |
| **Server folder `logs\latest.log`** | Complete current or last-run server log (uncropped, original encoding) | Startup errors, mod/plugin exceptions, player disconnects |
| **Server folder `crash-reports\`** | Timestamped `.txt` crash reports dumped by Minecraft or mods | Crashes during startup or world load |
| **`<MineDeck folder>\logs\ops\`** | Redacted audit log of UI actions, schedules, AI, and MCP confirmations | Tracing when or what triggered a start, stop, or setting change |

## Submit a Crash Report or Feedback from the App {#in-app-report}

> [!NOTE]
> Starting with `v3.5.0`, you can submit crash reports and feedback from the app. If you use `v3.3.x`, visit the [Feedback page](/feedback/).

Neither needs a GitHub account, and nothing is sent automatically: content leaves the PC only after you review it and click **「提交」** (Submit). Only the MineDeck author can read the original submission.

**Crash reports**: After a server exits unexpectedly and runs normally again, **「已恢复运行」** (Running Again) appears at the top of the console.

1. Click **「查看并分享报告」** (View and Share Report) and review each section to be sent: the failure, cause, solution, changes, environment, key log lines, and mod list.
2. Every section except the failure itself can be turned off. The cause and the solution can be rewritten.
3. Click **「提交」** (Submit), or **「复制报告」** (Copy Report) to send it to someone yourself.

When a failure appears only after a long run, MineDeck cannot tell whether it is fixed and shows **「标记为已解决」** (Mark as Resolved); confirm first, then share. Past records are under **「···」→「故障记录…」** (Crash Records) on the server page, where submitted reports can be withdrawn with **「撤回提交」** (Withdraw).

**Feedback about MineDeck itself**: Open **「设置 → 关于与其他」** (Settings → About & Others), click **「反馈问题」** (Report a Problem), and fill in the problem, the reproduction steps, and the expected result. When the AI Assistant or an external AI tool finds a problem in MineDeck itself, it may leave a draft here for you to review and decide whether to submit.

The author turns crash reports into general solutions and publishes those without the original reports. Confirmed problems may be published on GitHub in the author's own words.

> [!WARNING]
> Before submission, MineDeck hides the player names, server names, world names, addresses, paths, and secrets it recognizes, and shows how many it hid in the top-right corner. **Automatic detection is not guaranteed to find everything**, so read the content yourself before clicking Submit. Deleting a server also deletes its crash records, after which submitted reports can no longer be withdrawn from the app.

## Redacting Secrets Before Posting Publicly {#feedback}

When posting publicly in a community or on GitHub, use the [Feedback](/feedback/) page to format environment details and redacted templates cleanly (you can copy or download the report locally even without a GitHub account; the form uploads nothing on its own). The web form masks usernames in paths, IPv4 addresses and some credential patterns in fields such as the title, description and logs. Check for standalone usernames and IPv6 addresses yourself.

> [!CAUTION]
> **Verify three secret categories are removed before sharing screenshots or logs**:
> 1. **API Keys** (AI provider keys, CurseForge API Keys);
> 2. **Tunnel & Auth Credentials** (OpenFrp/SakuraFrp tokens, custom `frps` tokens, Phone Remote Management password, `rcon.password`);
> 3. **Local host identifiers**: Mask Windows usernames in screenshots if desired, and never share `-nogui` browser launch URLs containing your localhost session `token`.

Include these four items in any bug report:

1. **Steps taken**: Buttons clicked, server core, and Minecraft version.
2. **Expected behavior**: What should have occurred.
3. **Actual result**: Paste **「复制报错信息」** (Copy Error Info) output or attach relevant `latest.log` / `crash-reports` excerpts and screenshots.
4. For **system information**, include the operating system and version, along with the MineDeck version. On Linux, name the distribution.
