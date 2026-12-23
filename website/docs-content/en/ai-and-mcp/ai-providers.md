---
title: Configure AI Providers and Daily Quotas
description: Connect one or more AI providers in Settings, store API keys encrypted, set daily token quotas, estimate costs, and review redaction rules.
order: 10
since: v3.0.0
beta: false
featured: false
tags: ["AI Providers", "API Key", "DeepSeek", "Qwen", "Kimi", "Zhipu", "Xiaomi MiMo", "Ollama", "Claude", "Daily Quota", "DPAPI", "Cost Estimate"]
updated: 2026-12-23
aliases: []
draft: false
---

AI features in MineDeck are strictly optional: **until you configure a provider and API Key, MineDeck sends zero AI requests and does not even download the public pricing table**. Once configured and enabled, the **AI Assistant**, **In-Game AI**, and **AI Companions** share whichever provider is marked **「使用中」** (In use), while tracking separate daily token usage and limits.

> [!NOTE]
> This page describes the v3.5.0 interface. In v3.5.0-beta.5 and earlier (including the stable v3.3.x releases) only one provider can be saved, and the provider, daily quotas, and cost estimates all sit on a single **「设置 → AI（可选）」** (Settings → AI (Optional)) page, where you fill in the form, click **「保存」** (Save), then **「测试连接」** (Test Connection).

## Built-In Presets and Custom / Relay Endpoints {#presets}

Open **「设置 → AI（可选）→ 服务商」** (Settings → AI (Optional) → Providers), click **「连接服务商」** (Connect Provider), and pick one of the following (changes can only be made on the PC running MineDeck; LAN devices have read-only access):

| Preset | Default Protocol | Configuration Notes |
| --- | --- | --- |
| **DeepSeek** | OpenAI Compatible | Supports reasoning mode; during multi-turn tool calls MineDeck passes back reasoning content automatically to avoid upstream rejection (verify empty-reasoning compatibility with your real Key if needed) |
| **Qwen / Alibaba Cloud Model Studio (**通义千问**)** | OpenAI Compatible | The access point defaults to Beijing and can be switched to Singapore; Keys are bound to their respective region |
| **Kimi (Moonshot AI)** | OpenAI Compatible | Separate access points for mainland China (`moonshot.cn`) and international (`moonshot.ai`); Keys are not interchangeable |
| **Zhipu (**智谱**)** | OpenAI Compatible | Keeps the default trailing slash URL; automatically passes back reasoning fields when reasoning or Coding Plan endpoints are active |
| **Xiaomi MiMo (**小米 MiMo**)** | OpenAI / switchable to Claude | **Pay-as-you-go Keys (`sk-` prefix) only work with `api.xiaomimimo.com`; Token Plan Keys (`tp-` / `ttp-` prefix) only work with `token-plan-*` endpoints**—mixing them causes provider rejection. After you paste a Key, MineDeck selects the matching access point from its prefix; Token Plan has no model list endpoint, so type the model name manually |
| **OpenAI** | OpenAI Compatible | Follows the system `HTTPS_PROXY` environment variable if a proxy is required |
| **Ollama (Local)** | OpenAI Compatible | Defaults to `http://localhost:11434/v1/` with **no API Key required**; prompts and logs stay on your PC and cost calculation is disabled |
| **Claude** | Claude Messages | Reasoning depth is selected below the AI Assistant's input box; requires direct or proxied connectivity |
| **Custom (**自定义**)** | OpenAI / Claude | Connects to any compatible self-hosted server or relay endpoint with the auth method and reasoning pass-back mode under **「高级选项」** (Advanced Options) (**note that relay operators can see all prompt contents and your API Key**) |

## Connect a Provider {#setup}

1. Under **「设置 → AI（可选）→ 服务商」**, click **「连接服务商」** (Connect Provider) and choose one.
2. Paste your **API Key** (not needed for Ollama). If the provider has several **access points** (**接入点**), check that the selected one matches where your Key was issued. If you have no Key yet, **「获取 API Key」** (Get API Key) opens the provider's page.
3. Click **「连接」** (Connect) and pick a model from the list. If no model list is available, type the model name and click **「完成」** (Done).
4. MineDeck then runs one test. If it passes, the provider becomes **「使用中」** (In use); if it fails, the reason is shown and the provider is not activated.

Models marked **「只能提供建议」** (Advice only) do not support tool calls: they can answer questions but cannot operate servers for you.

If no provider is connected yet, you can also click **「连接服务商」** directly inside the [AI Assistant](./ai-assistant.md).

## Save Several Providers and Switch {#switch}

You can keep several providers at once, each with its own encrypted Key. Each built-in provider is saved once; custom endpoints can be saved multiple times.

- **Switch**: click **「使用」** (Use) on a row. No Key re-entry is needed, and the AI Assistant, In-Game AI, and AI Companions all switch together.
- **Edit**: the **「⋯」** menu on a row changes the model or API Key, tests the connection, or removes the provider.
- **After switching**: an assistant conversation that already has messages cannot continue with another provider. Start a new one; the old conversation stays in the history.

> [!NOTE]
> **Key Storage and Leak Prevention**
> - Keys are encrypted via Windows DPAPI and stored in `secrets.json` inside the app folder; they are never sent back to the browser UI or written to operation logs. Moving to another PC or Windows user account requires re-entering the Key.
> - Changing the path or protocol under **the same website** keeps the stored Key. Changing the endpoint to **a different website** requires a new Key, and the old Key is never sent to the new address.

## Daily Quotas and Cost Estimates {#quota-cost}

- **Per-feature daily caps**: Under **「设置 → AI（可选）→ 用量与权限」** (Usage & Permissions), click a number to set separate daily caps in units of `10,000 tokens` (`万 token`; only input and output count, prompt caching does not) for **「AI 助手」** (AI Assistant), **「游戏内 AI」** (In-Game AI), and **「AI 伙伴」** (AI Companions). Enter `0` or leave blank for unlimited; once exhausted, that feature pauses until `0:00` the next day.
- **Cost estimates**: Whenever a paid provider is configured, MineDeck refreshes unit prices every 7 days from the public pricing list (via mirror) and tracks estimates separately in CNY (`¥`) and USD (`$`) without automatic currency conversion. For models missing from the public list, open **「单价」** (Unit Price) and add a **「自填单价」** (Custom Unit Price), which takes precedence. Nothing is downloaded when no paid provider is configured or when only Ollama is used.

## Privacy and Pre-Send Redaction Preview {#privacy}

When the AI Assistant reads server logs or configuration files, outgoing text passes through rule-based redaction that masks known secrets, app directories, user directories, and several fixed patterns—it does not guarantee masking every sensitive detail, so inspect it yourself before sending. Player usernames are kept intact so diagnostics can still identify who failed to join.

Typing in the assistant chat box and clicking **「发送」** (Send) submits immediately with no preview step. Clicking **「让 AI 分析」** (Ask AI to Analyze) on an error banner opens **「发送预览」** (Send Preview), which shows the diagnostic data to be attached. After sending, click the attachment in the chat to review **「实际发送给 AI 的内容」** (What was actually sent to AI).

To turn AI off completely, remove every connected provider on the **「服务商」** page. Removing a provider clears only its configuration and Key; usage counters and custom unit prices are kept.
