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

If you already subscribe to or prefer desktop AI tools (such as **Cursor, VS Code, Claude Code, Codex, Claude Desktop, Cherry Studio, or Trae**), turning on the switch under **「设置 → AI（可选）→ 外部 AI 工具」** (Settings → AI (Optional) → External AI Tools) lets those clients connect directly to MineDeck running on the same PC to inspect servers, read logs, and propose config edits—using **the external client's own model and quota without configuring an API Key inside MineDeck**.

> [!NOTE]
> **Off by Default, and Which Tools Have Been Tried**
> - It is off by default and accepts connections **only from localhost** (`127.0.0.1` / `localhost` / `[::1]`), rejecting all LAN or Internet requests.
> - **Codex** has been connected end-to-end, and **Cursor**'s Add button has been tried in practice. Install links, commands, and configs for the other tools follow each tool's documentation or source code and **have not been individually tested on a real desktop**.
> - This page describes the v3.5.0 interface. In v3.5.0-beta.5 and earlier, the switch is called **「开启 MCP 接口」** (Enable MCP Interface) in the lower part of the **「设置 → AI（可选）」** page, and every tool requires copying a config and pasting it yourself.

## Choosing Between the Two Transports {#transports}

| Transport | How It Works | Pros & Notes |
| --- | --- | --- |
| **stdio** (recommended; used by both Add and Copy Command) | The client spawns `MineDeck.exe -mcp` as a local subprocess bridge | Requires **no port and no HTTP Bearer token**; if MineDeck switches ports or rotates tokens later, external tools **need no config update** (requires the main `MineDeck.exe` app to be running) |
| **Streamable HTTP** | External clients connect directly to `http://127.0.0.1:<port>/mcp` with a `Bearer` token | No client-spawned subprocess needed; if MineDeck binds an alternate port due to conflict (shown in the UI) or you click **「重置令牌」** (Reset Token), update your HTTP client config |

## Turn It On and Add Your Tool {#setup}

1. On the PC running MineDeck, open **「设置 → AI（可选）→ 外部 AI 工具」** and turn on **「允许外部 AI 工具连接」** (Allow External AI Tools to Connect). LAN devices can neither use this switch nor view the token.
2. Find your tool in the **「添加到」** (Add To) list and click the button on its right:
   - **「添加」** (Add): Cursor (listed as Grok Build), VS Code, Trae, Cherry Studio. MineDeck opens the tool, and you confirm there. If the tool is not found on this PC, the button is **「复制配置」** (Copy Config) instead.
   - **「复制命令」** (Copy Command): Claude Code, Codex. Paste the command into a terminal and run it once.
   - **「复制配置」** (Copy Config): Claude Desktop and other tools. The dialog explains where to paste it. For Claude Desktop, paste into `claude_desktop_config.json` (opened from Claude's Settings → Developer → Edit Config), save, then fully quit and reopen Claude Desktop.
3. Ask the tool "Which servers are in MineDeck?" Once connected, its row shows when it was last used (**「最近调用」**). Actions proposed by external tools are listed on the same page under **「待确认」** (Pending) and **「最近操作」** (Recent Actions).

### Sample Config Structure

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

## Security Boundary: Every Write Must Be Confirmed Inside MineDeck {#safety}

1. **Read-only calls return immediately; writes create confirmation cards**. Server lists, logs, and config files returned to external MCP tools pass through rule-based redaction (replacing known secrets, program directories, user directories, and fixed patterns; inspect output yourself because not every sensitive string is guaranteed to be matched). Editing configs, starting/stopping servers, or adding/removing mods only produces a pending proposal (up to 10 pending proposals queued at once), which executes only when you click **「确认执行」** (Confirm) in MineDeck's **「AI 助手」** (AI Assistant). The confirmation box names the tool that proposed it. Only two writes need no confirmation: writing a cause and solution into a crash record, and saving a feedback draft. They stay on this PC, and you decide whether to submit them. See [Submit a Crash Report or Feedback](../troubleshooting/diagnostics-and-feedback.md#in-app-report).
2. **LAN devices cannot confirm MCP proposals**: Even with Phone & LAN Remote Management enabled, write proposals raised by MCP tools can **only be confirmed or rejected while sitting at the host PC**, and every executed change logs the client name into `logs\ops\` audit logs.
3. **Human-only operations remain hidden**: Operations like exporting modpacks, replacing worlds, adopting folders, adding local `.jar` files, or changing storage/Java/AI paths are excluded from the exposed MCP tool list entirely.
4. **Token management**: If you suspect the HTTP token leaked—or see a token-decryption error after switching PCs or Windows accounts—click **「重置令牌」** (Reset Token) to invalidate the old token immediately. Turning off **「允许外部 AI 工具连接」** (Allow External AI Tools to Connect) stops the endpoint right away and cancels all pending proposals.
