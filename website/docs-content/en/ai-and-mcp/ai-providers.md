---
title: Configure AI Providers and Daily Quotas
description: Connect 8 built-in presets or custom AI endpoints in global settings, encrypt API keys with DPAPI, set daily token caps and cost estimates, and review privacy controls.
order: 10
since: v3.0.0
beta: false
featured: false
tags: ["AI Providers", "API Key", "DeepSeek", "Qwen", "Kimi", "Zhipu", "Xiaomi MiMo", "Ollama", "Claude", "Daily Quota", "DPAPI", "Cost Estimate"]
updated: 2026-11-18
aliases: []
draft: false
---

AI features in MineDeck are optional. Until you configure a provider and API Key, MineDeck sends zero AI requests and does not download the public pricing table. Once configured and enabled, **AI Assistant**, **In-Game AI**, and **AI Companions** share that provider and Key while tracking separate daily token usage and caps.

![AI provider and daily quota configuration in Settings (captured in v2.9.0-beta.1)](../../../../docs/images/07-settings-ai.png)

## Built-In Presets and Custom / Relay Endpoints {#presets}

Open **「设置 → AI（可选）」** (Settings → AI (Optional)) from the left sidebar (editing requires local desktop access; LAN views inspect configuration read-only without changing the Key):

| Preset | Default Protocol | Configuration Notes |
| --- | --- | --- |
| **DeepSeek** | OpenAI Compatible | Supports reasoning mode; during multi-turn tool calls MineDeck passes back reasoning content automatically to avoid upstream rejection (verify empty-reasoning compatibility with your real Key if needed) |
| **Qwen / Alibaba Cloud Model Studio (**通义千问**)** | OpenAI Compatible | Defaults to Beijing region, with a quick toggle for Singapore; Keys are bound to their region |
| **Kimi (Moonshot AI)** | OpenAI Compatible | Mainland China (`moonshot.cn`) and international (`moonshot.ai`) Keys are not interchangeable |
| **Zhipu (**智谱**)** | OpenAI Compatible | Preserves the default trailing slash URL; automatically passes back reasoning fields when reasoning or Coding Plan endpoints are used |
| **Xiaomi MiMo (**小米 MiMo**)** | OpenAI / switchable to Claude | **Pay-as-you-go Keys (`sk-` prefix) work only with `api.xiaomimimo.com`; Token Plan Keys (`tp-` / `ttp-` prefix) work only with `token-plan-*` endpoints**—mixing them fails; Token Plan has no `/models` endpoint, so type a model ID manually or pick from preset suggestions |
| **OpenAI** | OpenAI Compatible | Follows the system `HTTPS_PROXY` environment variable when a proxy is needed |
| **Ollama (Local)** | OpenAI Compatible | Defaults to `http://localhost:11434/v1/` with **no API Key required**; prompts and logs stay on the local PC and cost calculation is disabled |
| **Claude** | Claude Messages | Supports optional reasoning depth; requires direct or proxied network reachability |
| **Custom (**自定义**)** | OpenAI / Claude | Connects to any compatible self-hosted server or relay endpoint with optional auth header and reasoning pass-back mode (**relay operators can inspect all prompt contents and your API Key**) |

## Setup Steps and Domain-Switch Protection {#setup}

1. Select a **Provider** (**服务商**) and verify the **Endpoint URL** (**接口地址**) (region toggles such as **「换成新加坡」** (Switch to Singapore) or **「换成国际站」** (Switch to International) appear on supported presets).
2. Enter your **API Key** (not required for Ollama).
3. Expand the model selector or click **「刷新」** (Refresh) to fetch available models, or type an exact model ID manually.
4. Click **「保存」** (Save), then click **「测试连接」** (Test Connection) to verify the response.

> [!NOTE]
> **Key Encryption and Automatic Clear on Domain Change**
> - Keys are encrypted with Windows DPAPI and stored in `secrets.json` inside the app folder; they are never returned to the web UI or written to operation logs. Moving to another PC or Windows user account requires re-entering the Key.
> - **Leak prevention**: Switching paths or protocols under **the same website domain** preserves the stored Key. Switching to **a different provider or domain** displays a notice on save and **clears the previously stored Key** so one provider's Key is not sent to another endpoint.

## Daily Quotas and Cost Estimates {#quota-cost}

- **Per-feature daily caps**: Under **「每日额度」** (Daily Quotas), set daily caps in units of `10,000 tokens` (`万 token`) separately for **「AI 助手」** (AI Assistant), **「游戏内 AI」** (In-Game AI), and **「AI 伙伴」** (AI Companions). Since `v3.2.8`, daily quotas count **input and output tokens only (reasoning tokens count as output); prompt cache hits and cache writes are excluded from daily quota caps**. Enter `0` or leave blank for unlimited; once reached, that feature pauses until `0:00` the next day.
- **Cost estimates**: When a paid provider is configured, MineDeck updates unit prices every 7 days from the public pricing table (via mirror) and tracks estimates separately in CNY (`¥`) and USD (`$`) across reported token items without automatic currency conversion. For unlisted models, click **「添加」** (Add) under **「自填单价」** (Custom Unit Price) to override the public table.

## Configuration Privacy and Disabling {#privacy}

- **Key storage and routing**: Keys stay encrypted with Windows DPAPI, and requests go only to your configured provider endpoint.
- **Log redaction and pre-send preview**: Rule-based redaction details and the **「发给 AI 之前，先看一眼」** (Preview before sending to AI) dialog are covered in [AI Assistant](./ai-assistant.md#capabilities).
- **Disabling AI**: To stop using AI features, click **「停用」** (Disable) at the bottom of the page. Disabling clears only the provider and Key while preserving usage history and custom unit prices.
