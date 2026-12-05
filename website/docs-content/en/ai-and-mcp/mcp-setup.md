---
title: Connect External AI Clients via MCP
description: Enable the local MCP endpoint to manage MineDeck from Claude Desktop, Cherry Studio, Cursor, VS Code, or Codex while keeping local confirmation locks on all writes.
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["MCP", "Claude Desktop", "Cherry Studio", "Cursor", "VS Code", "Codex", "stdio", "Streamable HTTP", "-mcp"]
updated: 2026-11-18
aliases: []
draft: false
---

Enabling **「设置 → AI（可选）→ MCP 接口」** (Settings → AI (Optional) → MCP Interface) on the host PC lets desktop AI clients such as **Codex, Claude Desktop, Cherry Studio, Cursor, and VS Code** connect directly to the running MineDeck app on the same PC to inspect servers, read logs, and propose config edits. Calls run on the external client's own model and quota without configuring an API Key inside MineDeck.

> [!NOTE]
> **Disabled by Default & Client Verification Coverage**
> - The MCP interface is disabled by default and accepts requests **only from localhost** (`127.0.0.1` / `localhost` / `[::1]`), rejecting all LAN and Internet connections.
> - End-to-end integration was verified directly against **Codex**. For **Claude Desktop, Cherry Studio, Cursor, and VS Code**, MineDeck generates copyable snippets matching each client's official MCP configuration schema, though full desktop launches across all four clients have not been individually tested end-to-end.

## Choosing Between the Two Transports {#transports}

| Transport | How It Works | Notes |
| --- | --- | --- |
| **stdio** (recommended for desktop apps) | The client spawns `MineDeck.exe -mcp` as a local subprocess bridge | Requires **no port and no HTTP Bearer token**; later port switches or token resets inside MineDeck require no config changes in the external client (the main `MineDeck.exe` app must be running) |
| **Streamable HTTP** | External clients connect directly to `http://127.0.0.1:<port>/mcp` with a `Bearer` token | Needs no client-spawned subprocess; if MineDeck binds an alternate port due to conflict (shown in the UI) or you click **「重置令牌」** (Reset Token), update your HTTP client config |

## Enable and Copy Ready-to-Use Configs {#setup}

1. On the local desktop UI, open **「设置 → AI（可选）→ MCP 接口」** and enable **「开启 MCP 接口」** (Enable MCP Interface) (LAN devices can neither view the token nor toggle this switch).
2. Click **「复制配置…」** (Copy Config…) on that row and select your client to inspect paste instructions and copy the generated JSON:
   - **Claude Desktop** (stdio): Paste into `claude_desktop_config.json` (accessible via Claude's Settings → Developer → Edit Config), save, and fully restart Claude Desktop.
   - **Cherry Studio** (HTTP): Open Settings → MCP Servers → Add → Import from JSON and paste.
   - **Cursor** (HTTP): Open Cursor's `mcp.json` and merge `minedeck` into `mcpServers`.
   - **VS Code** (HTTP): Run `MCP: Open User Configuration` from the Command Palette and merge `minedeck` into `servers`.
   - **Generic HTTP / stdio**: For Codex or other compatible tools, copy the endpoint URL, authorization header, or `-mcp` command arguments shown in the menu.
3. Run a test query such as listing servers in your external client; below the toggle, **「连过的 AI 工具（本次启动以来）」** (Connected AI Tools (Since Launch)) refreshes every 3 seconds to display client names, transports, and call counts.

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

> [!SHOT]
> Capture: Settings → AI (Optional) → MCP Interface section showing the toggle, Reset Token, Copy Config… menu, and Connected AI Tools (Since Launch) list
> Recommended size: 1280×680

## Security Boundary: Every Write Must Be Confirmed Inside MineDeck {#safety}

1. **Read-only calls return immediately; writes create confirmation cards**: Server lists, logs, and config files returned to external MCP tools pass through rule-based redaction (replacing known secrets, app folders, user folders, and fixed patterns; inspect output because not every sensitive string is guaranteed to match). Editing configs, starting or stopping servers, and adding or removing mods only queue a pending proposal (up to 10 queued proposals at once), shown at the top of **「AI 助手」** (AI Assistant) under **「外部 AI 的请求」** (External AI Requests), requiring your click inside MineDeck to execute.
2. **LAN devices cannot confirm MCP proposals**: Even when Phone & LAN Remote Management is enabled, write proposals raised by MCP tools can **only be confirmed or rejected while sitting at the host PC**, and each executed action logs the client name into `logs\ops\` audit logs.
3. **Human-only operations remain excluded**: Exporting modpacks, replacing worlds, adopting existing servers, adding local `.jar` files, and changing storage, Java, or AI paths are excluded from the MCP tool list.
4. **Token management**: If you suspect the HTTP token leaked—or see a token-decryption error after changing PCs or Windows user accounts—click **「重置令牌」** (Reset Token) to invalidate the old token immediately. Turning off **「开启 MCP 接口」** (Enable MCP Interface) stops the service right away and cancels all pending proposals.

> [!SHOT]
> Capture: Expanded "External AI Requests" section at the top of the AI Assistant drawer displaying a pending MCP proposal card with client name and confirm/reject buttons
> Recommended size: 960×640
