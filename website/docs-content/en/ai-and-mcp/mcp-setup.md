---
title: Connect External AI Tools (MCP)
description: Let Cursor, VS Code, Claude Code, Codex, Claude Desktop, and other tools connect to MineDeck over MCP, with every write still confirmed locally.
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["MCP", "Claude Desktop", "Claude Code", "Cherry Studio", "Cursor", "VS Code", "Trae", "Codex", "stdio", "Streamable HTTP", "-mcp"]
updated: 2026-12-23
aliases: []
draft: false
---

Turning on the switch under **「设置 → AI（可选）→ 外部 AI 工具」** (Settings → AI (Optional) → External AI Tools) lets desktop AI tools such as **Cursor, VS Code, Claude Code, Codex, Claude Desktop, Cherry Studio, and Trae** connect directly to the running MineDeck app on the same PC to inspect servers, read logs, and propose config edits. Calls run on the external tool's own model and quota without configuring an API Key inside MineDeck.

> [!NOTE]
> **Off by Default, and What Has Been Tested**
> - It is off by default and accepts requests **only from localhost** (`127.0.0.1` / `localhost` / `[::1]`), rejecting all LAN and Internet connections.
> - **Codex** has been connected end-to-end, and **Cursor**'s Add button has been tried in practice. Install links, commands, and configs for the other tools follow each tool's documentation or source code and **have not been individually tested on a real desktop**.
> - This page describes the Windows desktop app in `v3.5.0`. In `v3.3.x`, turn on **「开启 MCP 接口」** (Enable MCP Interface) near the bottom of **「设置 → AI（可选）」** (Settings → AI (Optional)). Click **「复制配置…」** (Copy Config…) and paste the configuration into each tool manually.

## Choosing Between the Two Transports {#transports}

| Transport | How It Works | Notes |
| --- | --- | --- |
| **stdio** (recommended; used by both Add and Copy Command) | The client spawns `MineDeck.exe -mcp` as a local subprocess bridge | Requires **no port and no HTTP Bearer token**; later port switches or token resets inside MineDeck require no config changes in the external tool (the main `MineDeck.exe` app must be running) |
| **Streamable HTTP** | External clients connect directly to `http://127.0.0.1:<port>/mcp` with a `Bearer` token | Needs no client-spawned subprocess; if MineDeck binds an alternate port due to conflict (shown in the UI) or you click **「重置令牌」** (Reset Token), update your HTTP client config |

## Turn It On and Add Your Tool {#setup}

1. On the PC running MineDeck, open **「设置 → AI（可选）→ 外部 AI 工具」** and turn on **「允许外部 AI 工具连接」** (Allow External AI Tools to Connect). LAN devices can neither use this switch nor view the token.
2. Find your tool in the **「添加到」** (Add To) list and click the button on its right:
   - **「添加」** (Add): Cursor (listed as Grok Build), VS Code, Trae, Cherry Studio. MineDeck opens the tool, and you confirm there. If the tool is not found on this PC, the button is **「复制配置」** (Copy Config) instead.
   - **「复制命令」** (Copy Command): Claude Code, Codex. Paste the command into a terminal and run it once.
   - **「复制配置」** (Copy Config): Claude Desktop and other tools. The dialog explains where to paste it. For Claude Desktop, paste into `claude_desktop_config.json` (opened from Claude's Settings → Developer → Edit Config), save, then fully quit and reopen Claude Desktop.
3. Run a test query such as listing servers in the external tool. Once connected, its row shows when it was last used (**「最近调用」**). Actions proposed by external tools are listed on the same page under **「待确认」** (Pending) and **「最近操作」** (Recent Actions).

### Sample Config Structure {#sample-config-structure}

```json
{
  "mcpServers": {
    "minedeck": {
      "command": "D:\\Games\\MineDeck\\MineDeck.exe",
      "args": ["-mcp"]
    }
  }
}
```

> [!SHOT]
> Capture: Settings → AI (Optional) → External AI Tools page showing the connection switch, the Add To list (Add, Copy Command, Copy Config), Reset Token, and the Pending and Recent Actions sections
> Recommended size: 1280×800

## Security Boundary: Every Write Must Be Confirmed Inside MineDeck {#safety}

1. **Read-only calls return immediately; writes only create proposals**: Server lists, logs, and config files returned to external tools pass through rule-based redaction (replacing known secrets, app folders, user folders, and fixed patterns; inspect output because not every sensitive string is guaranteed to match). Editing configs, starting or stopping servers, and installing or disabling mods only queue a pending proposal (up to 10 at once), which executes only after you click **「确认执行」** (Confirm) in MineDeck's **「AI 助手」** (AI Assistant); the confirmation box names the tool that proposed it. Adding or removing install-queue items, writing a cause and solution into a crash record, and saving a feedback draft do not change the server, so they need no confirmation. Crash records and feedback drafts stay on this PC, and you decide whether to submit them; see [Submit a Crash Report or Feedback](../troubleshooting/diagnostics-and-feedback.md#in-app-report).
2. **LAN devices cannot confirm MCP proposals**: Even when Phone & LAN Remote Management is enabled, writes raised by external tools can **only be confirmed or rejected on the host PC**, and each executed action logs the client name into `logs\ops\` audit logs.
3. **Human-only operations remain excluded**: Exporting modpacks, replacing worlds, adopting existing servers, adding local `.jar` files, deleting mods, backups, or servers, and changing storage, Java, or AI paths are excluded from the MCP tool list.
4. **Token management**: If you suspect the HTTP token leaked—or see a token-decryption error after changing PCs or Windows user accounts—click **「重置令牌」** (Reset Token) to invalidate the old token immediately. Turning off **「允许外部 AI 工具连接」** (Allow External AI Tools to Connect) stops the service right away and cancels all pending proposals.

> [!SHOT]
> Capture: Confirmation box in the AI Assistant for an action proposed by an external tool, showing the tool name with Reject and Confirm buttons
> Recommended size: 960×640
