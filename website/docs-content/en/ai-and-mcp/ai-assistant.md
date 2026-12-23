---
title: What the In-App AI Assistant Can Do
description: Open the AI Assistant from the bottom navigation or an error banner, and learn how read-only queries, confirmation before edits, and the LAN access toggle work.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["AI Assistant", "Ask AI to Analyze", "Confirmation Cards", "Proposals", "Read-Only", "Redaction", "LAN AI Access"]
updated: 2026-12-23
aliases: []
draft: false
---

Open the **AI Assistant** from **「AI 助手」** in the bottom navigation. It docks on the right side of the window, and you can drag its left edge between `320px` and `720px`. On first use, click **「连接服务商」** (Connect Provider) inside it to set it up; see [Configure AI Providers](./ai-providers.md). Unlike a generic chatbot that guesses without context, it connects directly to MineDeck's local console and configuration layer to inspect running servers, diagnose crashes, and prepare concrete edits.

![AI Assistant reading server.properties and proposing a change with a confirmation card (older interface; confirmations now appear elsewhere)](../../../../docs/images/03-assistant.png)

> [!NOTE]
> This page describes the v3.5.0 interface. In v3.5.0-beta.5 and earlier, confirmation cards appear inside the conversation or at the top of the panel, and the model is changed under **「设置 → AI（可选）」** (Settings → AI (Optional)).

## Common Workflows {#capabilities}

1. **Follow up from an error banner (**「让 AI 分析」** / Ask AI to Analyze)**:
   When the console's top error banner highlights a problem—or when a log failure isn't covered by built-in rules—click **「让 AI 分析」** (Ask AI to Analyze). MineDeck first opens **「发送预览」** (Send Preview), which shows the diagnostic data to be attached. The data is scrubbed using rule-based redaction that replaces known secrets, program paths, user directories, and several fixed patterns; it is not guaranteed to catch every sensitive detail, so review it before sending. Once sent, **「实际发送给 AI 的内容」** (What was actually sent to AI) can be viewed from the conversation. Typing directly into the assistant and clicking **「发送」** (Send) skips this pre-send preview. See the [Console Error Banner Index](../troubleshooting/error-banner-index.md) for a full reference.
2. **Inspect status and configs in plain language**:
   Ask questions such as "Which servers are running right now?", "How much RAM is allocated to each server?", "Check recent errors in Tech World", or "Find a 1.21.1 Fabric performance optimization mod and add it to the install queue."
3. **Prepare configuration, Java, or mod changes**:
   Ask it to "Change max players to 12", "Switch my test server to Java 21", or "Disable that crashing client-only mod." After inspecting the state, the assistant shows a confirmation box and waits for your decision.
4. **Record failures and problems**:
   After helping you fix a server, the assistant writes the cause and the solution into the crash record. When it finds a problem in MineDeck itself, it writes a feedback draft. Both stay on this PC. An entry appears at the end of the conversation so you can review the content and decide whether to submit it. See [Submit a Crash Report or Feedback](../troubleshooting/diagnostics-and-feedback.md#in-app-report). Not available in v3.5.0-beta.6 or earlier.

## Options Below the Input Box {#composer}

- **Server**: choose which server this conversation is about, or none. Changing the server in a conversation that already has messages starts a new one.
- **Model**: change the model or switch to another connected provider. Switching providers, or changing the Claude model, starts a new conversation after you confirm; the old one stays in the history. LAN devices cannot change the model.
- **Reasoning depth**: available when using the Claude protocol.
- **Attachments**: add images (up to 10 MB each, if the model supports them), logs, config files, or `.log.gz` (up to 5 MB). You can also drag or paste them in.

The small ring in the panel header shows usage. Hover over it to see the tokens and approximate cost for this conversation and the tokens used today.

## Core Safety Model: Three Action Tiers and Confirmation Cards {#safety}

To enforce a strict boundary—**AI never modifies your server behind your back**—every MineDeck action is classified into three tiers:

- **Read-only actions (executed directly)**: Listing servers, reading logs, inspecting config files, and searching Modrinth. These need no confirmation; the assistant checks and replies. Consecutive queries are folded into one line that you can expand to see what each step returned. Reading files outside the MineDeck folder is the exception: it asks every time by default (**「每次询问」**), and you can change this to always allow or never allow under **「设置 → AI（可选）→ 用量与权限」** (Usage & Permissions).
- **Write / risky actions (require your explicit click)**: Editing `server.properties`, changing Java or memory settings, disabling or deleting mods, installing queued mods/plugins, or starting/stopping/restarting a server. The assistant can only show a **confirmation box** in place of the input box, stating which server changes and what values are edited. **Nothing runs until you click 「确认执行」 (Confirm)**; ignoring it or clicking **「拒绝」** (Reject) leaves everything untouched. Risky actions also require turning on a confirmation switch first. When several actions are waiting, they are handled one at a time. Writing a cause and solution into a crash record or saving a feedback draft changes nothing on the server and sends nothing, so it needs no confirmation.
- **Human-only high-risk actions (completely inaccessible to AI)**: Selecting local drive folders, adding local `.jar` files from your PC to the queue, **replacing worlds and deleting restore points**, **Toolbox exports**, changing global storage folders, editing AI provider settings, or **starting a local Music Sharing broadcast** are hidden from both the AI Assistant and MCP tools and can only be triggered manually.

## LAN Management and the AI Assistant Toggle {#lan-access}

- By default, anyone signing in to the web console over [Phone & LAN Remote Management](../networking/remote-and-friends.md) **can also use the host's AI Assistant** (spending the host PC's configured quota and API balance).
- If you want LAN devices only to check logs or restart a server without spending your AI quota, open **「设置 → AI（可选）→ 用量与权限」** (Settings → AI (Optional) → Usage & Permissions) and turn off **「局域网可用 AI 助手」** (Allow AI Assistant over LAN). The **AI Assistant** entry then disappears on other devices.
- Changes proposed by external AI tools also appear in the assistant's confirmation box, labeled with the tool that proposed them and queued together with the assistant's own actions. This works even when no provider is connected. See [Connect External AI Tools (MCP)](./mcp-setup.md).
