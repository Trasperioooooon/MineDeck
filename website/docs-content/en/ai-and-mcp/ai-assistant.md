---
title: AI Assistant
description: Open the AI Assistant from the bottom navigation or an error banner, and review read-only queries, the confirmation box, attachment and model options, and the LAN access toggle.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["AI Assistant", "Ask AI to Analyze", "Confirmation Cards", "Proposals", "Read-Only", "Redaction", "LAN AI Access"]
updated: 2026-12-23
aliases: []
draft: false
---

Open the assistant from **「AI 助手」** (AI Assistant) in the bottom navigation. The panel docks on the right side of the window (drag its left edge from `320px` to `720px` wide). On first use, click **「连接服务商」** (Connect Provider) in the panel to finish setup; see [Configure AI Providers](./ai-providers.md). The assistant reads local console logs and server configurations directly, and runs edits only after your confirmation.

![AI Assistant reading server.properties and proposing a change with a confirmation card (interface of v3.5.0-beta.5 and earlier; confirmations now appear elsewhere)](../../../../docs/images/03-assistant.png)

> [!NOTE]
> This page describes the `v3.5.0` interface. In `v3.3.x`, confirmation cards for the AI Assistant appear in the conversation and those for external AI tools appear at the top of the panel. To change models in `v3.3.x`, go to **「设置 → AI（可选）」** (Settings → AI (Optional)).

## Common Workflows {#capabilities}

1. **Analyze from an error banner**: When the console banner flags an issue or logs show a failure outside built-in rules, click **「让 AI 分析」** (Ask AI to Analyze). MineDeck first opens **「发送预览」** (Send Preview), which lists the diagnostic data to be attached. Rule-based redaction replaces known secrets, app folders, user folders, and fixed patterns, while player names are kept; it cannot guarantee masking every sensitive detail, so inspect before sending. Once sent, click the attachment or diagnostic data in the conversation to view **「实际发送给 AI 的内容」** (What was actually sent to AI). Typing directly into the assistant and clicking **「发送」** (Send) skips the pre-send preview. See [Console Error Banner Index](../troubleshooting/error-banner-index.md).
2. **Inspect server status and configs**: Ask which servers are running, how much RAM each server uses, what recent errors appeared in a server log, or search Modrinth for a version-matched mod to add to the install queue.
3. **Prepare configuration and maintenance proposals**: Request `server.properties` edits, Java updates, or mod disables. The assistant reads the current files and logs, then shows a confirmation box and waits for your decision.
4. **Record failures and problems**: After helping to fix a server, the assistant writes the cause and solution into the crash record. When it finds a problem in MineDeck itself, it writes a feedback draft. Both stay on this PC, and an entry at the end of the conversation lets you review the content and decide whether to submit it; see [Submit a Crash Report or Feedback](../troubleshooting/diagnostics-and-feedback.md#in-app-report). The assistant in `v3.3.x` cannot update crash records or draft feedback.

> [!SHOT]
> Capture: Send Preview dialog listing the diagnostic data to be attached, and the confirmation box in place of the input box with Reject and Confirm buttons
> Recommended size: 1280×800

## Options Below the Input Box {#composer}

- **Server**: Choose which server the current conversation is about, or none. Changing the server in a conversation that already has messages starts a new one.
- **Model**: Change the model or switch to another connected provider. After switching providers or changing the Claude model, a conversation that already has messages cannot continue; a new one starts once you confirm, and the old one stays in the history. LAN devices cannot change the model.
- **Reasoning depth**: Available when using the Claude protocol.
- **Attachments**: Images (up to 10 MB each, if the model supports them), logs, config files, and `.log.gz` (up to 5 MB). Files can also be dragged or pasted in.

The ring in the panel header shows usage. Hover over it to see this conversation's tokens and estimated cost, plus the tokens used today.

## Safety Model: Three Action Tiers and Manual Confirmation {#safety}

MineDeck classifies all operations into three tiers:

- **Read-only actions (executed immediately)**: Listing servers, reading logs and config files, checking world replacement status, and searching Modrinth return answers directly without confirmation. Consecutive queries fold into one line that expands to show what each step returned. On the Windows host, reading files outside the MineDeck folder requires confirmation by default (**「每次询问」**). You can change this to always allow or never allow under **「设置 → AI（可选）→ 用量与权限」** (Usage & Permissions). On Linux, the AI Assistant cannot read other files on the host.
- **Write and state-changing actions (require confirmation)**: Editing `server.properties`, changing Java or memory settings, disabling or enabling mods, installing queued **「待装清单」** (Install Queue) files, and starting, stopping, or restarting servers. The assistant only shows a **confirmation box** in place of the input box, listing the target server and the changes. Nothing executes until you click **「确认执行」** (Confirm); ignoring it or clicking **「拒绝」** (Reject) makes no changes. Dangerous actions also require turning on a confirmation switch first, and several pending actions are handled one at a time. Adding or removing items in the install queue, writing a cause and solution into a crash record, and saving a feedback draft do not change the server or send anything, so they need no confirmation.
- **Human-only operations (hidden from AI execution)**: Choosing local folders, adding local `.jar` files from your PC to the queue, deleting mods, backups, or servers, replacing worlds, deleting restore points, exporting modpacks from Toolbox, changing global storage folders, editing AI settings, and starting Music Sharing broadcasts are excluded from AI tools and can only be triggered manually in the UI.

## LAN Management and the AI Assistant Toggle {#lan-access}

- By default, devices accessing the web console over [Phone & LAN Remote Management](../networking/remote-and-friends.md) can also use the host PC's **AI Assistant** (spending the host's configured quota).
- To allow LAN devices only to inspect logs or restart servers without spending AI quota, open **「设置 → AI（可选）→ 用量与权限」** (Settings → AI (Optional) → Usage & Permissions) on the host PC and turn off **「局域网可用 AI 助手」** (Allow AI Assistant over LAN). The **AI Assistant** entry then disappears on other devices.
- When external tools are enabled, the changes they propose also appear in the assistant's confirmation box, labeled with the tool that proposed them and queued together with the assistant's own actions. This works even when no provider is connected. **Proposals from external tools can only be confirmed or rejected on the host PC—LAN devices cannot confirm them**; see [Connect External AI Tools (MCP)](./mcp-setup.md).
