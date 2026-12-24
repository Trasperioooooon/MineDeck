---
title: In-Game AI Q&A and Command Permissions
description: Ask questions with @AI in Minecraft chat, request private replies via /私, authorize players for whitelist command templates, and configure anti-spam limits.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["In-Game AI", "@AI", "/私", "/问", "/额度", "/帮助", "Command Templates", "Whitelisted Commands", "Rate Limit", "Anti-Spam"]
updated: 2026-12-24
aliases: []
draft: false
---

On non-proxy servers (**Velocity and Waterfall exclude this tab because they have no game chat**), once an AI provider is connected under **「设置 → AI（可选）→ 服务商」** (Settings → AI (Optional) → Providers) and **「扩展 → 游戏内 AI」** (Extensions → In-Game AI) is enabled, players can ask questions or trigger controlled commands directly in chat.

![In-Game AI chat logs and rule-guard blocking example (captured in v2.9.0-beta.1)](../../../../docs/images/04-gameai-log.png)

> [!NOTE]
> Once enabled, MineDeck posts a one-time notice in game chat the first time someone asks AI after each server launch, stating which AI provider handles requests. Private `/私` isolation and newer releases such as `MC 1.21.5+` remain under ongoing compatibility verification.

## Chat Prefix and Built-In Options {#usage}

The default prefix is `@AI` (case-insensitive, also matching full-width `＠AI`), configurable under **「触发前缀」** (Trigger Prefix) with extra keywords under **「别名」** (Aliases).

Players type commands in game chat:

| Example | Behavior |
| --- | --- |
| `@AI 今晚怎么打末影龙` | Default reply broadcasts publicly (`[AI→Player]` format; long replies split across up to 3 chat messages) |
| `@AI /私 这把附魔选哪个` | Sends the AI reply privately to the asker via `/tell` (the original prompt line still broadcasts in public chat) |
| `@AI /问 /time set day` | Answers in text only without executing commands (hidden from `/帮助` for unauthorized players) |
| `@AI /额度` | Shows remaining daily calls without calling the model or consuming quota |
| `@AI /帮助` | Lists enabled options and allowed commands on this server without consuming quota |

## Security Boundary: Authorized Players and Command Templates {#permissions}

In-game command execution is gated by two layers:

1. **Player Allowlist (**「能执行命令的玩家」**)**: Only checked usernames can trigger commands or command [AI Companions](./companion-mod.md); unchecked players can ask text questions only. When `online-mode=false`, offline usernames can be spoofed; an **「开启白名单」** (Enable Whitelist) warning card appears when whitelisting is off.
2. **Command Templates (**「命令模板」**)**: Toggle safe command categories individually; generated commands pass strict parameter validation before reaching the console:
   - **Enabled by default**: time, weather, teleport self, self status effects, set own spawnpoint, locate structure/biome, `list`.
   - **Disabled by default**: change own gamemode, give self items, change world difficulty, reveal world seed.
   - **Permanently forbidden**: `op`, `deop`, `ban`, `stop`, `execute`, and similar high-privilege commands have no toggle and are never executed.

## Anti-Spam Cooldowns, Rate Limits, and Daily Token Cap {#rate-limits}

Default limits (`0` disables a limit):

| Dimension | Default | Notes |
| --- | --- | --- |
| **Per-player cooldown** | `8s` | Shared cooldown between `@AI` questions and companion calls |
| **Per-player daily cap** | `60 calls` | Daily Q&A cap per player (`60` companion calls tracked separately) |
| **Server-wide daily cap** | `300 calls` | Combined daily total across all players for Q&A and companions |
| **Server-wide daily tokens** | `500,000 tokens` | Daily input + output token ceiling (prompt cache excluded) |
| **Anti-spam mute** | `> 5 accepted triggers in 1 min → 3-min mute` | Whispers remaining seconds in game; calls blocked by cooldown/quota do not count toward those 5 |
| **Concurrency & queue** | `1 active, up to 3 queued` | Requests beyond the queue cap are rejected |

> [!SHOT]
> Capture: The「识别测试」view of「扩展 → 游戏内 AI」with「高级识别」below it, showing「填入示例」「识别」and parsed output table
> Recommended size: 1280×720

> [!TIP]
> If chat-formatting plugins modify log lines so default matching fails, switch to the **「识别测试」** (Pattern Tester) view at the top of the page, paste a console log line, and click **「识别」** (Recognize) or **「填入示例」** (Fill Sample) to inspect the auto-detected format (`原版 / Fabric / Quilt`, `Paper / Purpur`, `Forge / NeoForge`, or `自定义正则`). To adjust rules, use **「高级识别」** (Advanced Recognition) below in the same view to toggle **「放宽名字规则」** (Relax Name Rules), **「忽略线程名」** (Ignore Thread Name), or set **「自定义正则」** (Custom Regex); testing does not modify saved settings.
