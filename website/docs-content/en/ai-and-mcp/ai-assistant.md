---
title: AI Assistant
description: Open the AI Assistant from the title bar or error banners, and review read-only queries, confirmation cards, and the LAN access toggle.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["AI Assistant", "Ask AI to Analyze", "Confirmation Cards", "Proposals", "Read-Only", "Redaction", "LAN AI Access"]
updated: 2026-11-18
aliases: []
draft: false
---

The **AI Assistant** sits in the top-right corner of the window title bar. Once an [AI Provider](./ai-providers.md) is configured, the right-hand drawer expands (drag its left edge from `320px` to `720px` wide), reads local console logs and server configurations directly, and runs edits only after your confirmation.

![AI Assistant inspecting mods and generating a disable confirmation card (captured in v2.9.0-beta.1)](../../../../docs/images/03-assistant.png)

## Common Workflows {#capabilities}

1. **Analyze from an error banner**: When the console banner flags an issue or logs show a failure outside built-in rules, click **「让 AI 分析」** (Ask AI to Analyze). MineDeck first opens **「发给 AI 之前，先看一眼」** (Preview before sending to AI), where **「展开查看要发送的排错资料」** (Expand diagnostic bundle) shows the payload. Rule-based redaction replaces known secrets, app folders, user folders, and fixed patterns, though it cannot guarantee masking every sensitive detail—inspect before sending. Once sent, **「实际发给 AI 的内容」** (What was actually sent to AI) becomes viewable in the thread. Typing directly into the assistant and clicking **「发送」** (Send) skips the pre-send preview. See [Console Error Banner Index](../troubleshooting/error-banner-index.md).
2. **Inspect server status and configs**: Ask which servers are running, how much RAM each server uses, what recent errors appeared in a server log, or search Modrinth for a version-matched mod to add to the install queue.
3. **Prepare configuration and maintenance proposals**: Request `server.properties` edits, Java updates, or mod disables. The assistant reads the current files and outputs a pending action card.

> [!SHOT]
> Capture: Preview modal ("Preview before sending to AI") alongside an AI Assistant confirmation card displaying Confirm/Confirm Execution and Reject controls
> Recommended size: 1280×800

## Safety Model: Three Action Tiers and Confirmation Cards {#safety}

MineDeck classifies all operations into three tiers:

- **Read-only actions (executed immediately)**: Listing servers, reading logs and config files, checking world replacement status, and searching Modrinth return answers directly without confirmation cards.
- **Write and state-changing actions (require confirmation)**: Editing `server.properties`, changing Java or memory settings, disabling or deleting mods, installing queued **「待装清单」** (Install Queue) files, adding mods to the Toolbox export draft via search, and starting, stopping, or restarting servers generate a **「等你确认」** (Pending Confirmation) card showing the target server, values, and impact. Nothing executes unless you click **「确认」** (Confirm) (or tick the acknowledgment box and click **「确认执行」** (Confirm Execution) for dangerous actions); ignoring or clicking **「拒绝…」** (Reject…) makes no changes, and malformed parameters fail immediately without leaving blank cards.
- **Human-only operations (hidden from AI execution)**: Choosing local drive folders, adding local `.jar` files from your PC to the queue, replacing worlds, deleting restore points, exporting modpacks from Toolbox, changing global storage folders, editing AI settings, and starting Music Sharing broadcasts are excluded from AI tools and can only be triggered manually in the UI.

## LAN Management and the AI Assistant Toggle {#lan-access}

- By default, devices accessing the web console over [Phone & LAN Remote Management](../networking/remote-and-friends.md) can also use the host PC's **AI Assistant** (spending the host's configured quota).
- To allow LAN devices only to inspect logs or restart servers without spending AI quota, open **「设置 → AI（可选）」** (Settings → AI (Optional)) on the host PC and turn off **「局域网可用 AI 助手」** (Allow AI Assistant over LAN). The **AI Assistant** entry disappears from title bars on other devices.
- When external tools are enabled, write proposals from external clients appear at the top of the **「AI 助手」** (AI Assistant) drawer under **「外部 AI 的请求」** (External AI Requests). **MCP proposals can only be confirmed or rejected from the host PC—LAN devices cannot confirm them**; see [Connect External AI Clients via MCP](./mcp-setup.md).
