---
title: CLI Flags & Headless Operation
description: Control MineDeck launch behavior using -nogui, -minimized, -port, and -mcp flags, and run standalone per-server run.bat scripts.
order: 50
since: v3.0.0
beta: false
featured: false
tags: ["CLI", "flags", "nogui", "minimized", "port", "mcp", "run.bat", "headless"]
updated: 2026-12-24
aliases: []
draft: false
---

For standard desktop use, double-click `MineDeck.exe`. Pass command-line flags when running headless, starting minimized to the system tray, pinning the web port, or bridging stdio MCP clients.

## Supported flags {#flags}

| Flag | Behavior | Use case |
| --- | --- | --- |
| `-nogui` | Starts backend services and web panel without a WebView2 window | Headless background hosting and LAN mobile access |
| `-minimized` | Launches minimized into the Windows system tray without taking focus | Added by **「开机自动启动 MineDeck」** (Launch MineDeck at Sign-in) |
| `-port <n>` | Sets preferred local web UI port (default `27333`; picks a random port if busy) | Keeping the local panel port predictable |
| `-mcp` | Starts a stdio JSON-RPC bridge without opening a window or initializing servers | Launched by an external AI tool, for example Claude Desktop, Cursor, or Claude Code |

## Using `-nogui` headless mode {#nogui}

Because release builds of `MineDeck.exe` use the Windows GUI subsystem, standard output is not printed directly in interactive PowerShell or CMD prompts. Redirect stderr to a log file to read the per-boot access `token` and listening port:

```powershell
.\MineDeck.exe -nogui 2> minedeck-out.log
```

Wait a few seconds and open `minedeck-out.log` to find `MineDeck 已启动: http://127.0.0.1:27333/?token=...`.

> [!WARNING]
> The localhost `token` is valid only for the current process lifetime and identifies local host requests. Other devices on your LAN must use the password configured under **「设置 → 手机远程管理」** (Settings → Phone Remote Management); do not share the localhost URL with `token`.

## System tray auto-start (`-minimized`) {#minimized}

Enabling **「开机自动启动 MineDeck」** (Launch MineDeck at Sign-in) under **「设置 → 关于与其他」** (Settings → About & Others) writes the following `HKCU\...\Run` entry:

```text
"<MineDeck-folder>\MineDeck.exe" -minimized
```

After entering the Windows desktop, MineDeck runs quietly in the tray; right-click the tray icon for **「打开 MineDeck」** (Open MineDeck) or **「全部停止并退出」** (Stop All & Quit).

## Using `-mcp` as a stdio bridge {#mcp-bridge}

External AI tools supporting stdio MCP spawn `MineDeck.exe -mcp` as a subprocess:

- The main `MineDeck.exe` in the **same folder** must already be running with **「允许外部 AI 工具连接」** (Allow External AI Tools to Connect) turned on under **「设置 → AI（可选）→ 外部 AI 工具」** (Settings → AI (Optional) → External AI Tools).
- The bridge reads `data\mcp\runtime.json` beside `MineDeck.exe`, verifies the matching host process, and forwards requests to the live local HTTP port.
- Resetting the MCP token or switching local web ports later does not break the stdio configuration.

See [Connect External AI Tools (MCP)](../ai-and-mcp/mcp-setup.md) for setup instructions.

## Per-server `run.bat` scripts {#run-bat}

On Windows, MineDeck maintains a `run.bat` script in each created, imported, or adopted server folder. Its parameters match **「设置 → 启动与内存」** (Settings → Startup & Memory). Linux uses `run.sh`.

- Double-clicking `run.bat` launches that single server outside MineDeck with identical Java and JVM flags.
- While running a server externally via `run.bat`, do not trigger **「换地图」** (Replace World) or backup restores on that server inside MineDeck to avoid world save file lock conflicts.
