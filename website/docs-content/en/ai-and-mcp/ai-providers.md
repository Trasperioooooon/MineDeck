---
title: Configure AI Providers and Daily Quotas
description: Connect one or more AI providers in Settings, store API Keys encrypted, set daily token caps, estimate costs, and review privacy controls and how to turn AI off.
order: 10
since: v3.0.0
beta: false
featured: false
tags: ["AI Providers", "API Key", "DeepSeek", "Qwen", "Kimi", "Zhipu", "Xiaomi MiMo", "Ollama", "Claude", "Daily Quota", "DPAPI", "Cost Estimate"]
updated: 2026-12-23
aliases: []
draft: false
---

AI features in MineDeck are optional. Until you configure a provider, MineDeck sends zero AI requests and does not download the public pricing table. Once configured and enabled, **AI Assistant**, **In-Game AI**, and **AI Companions** share whichever provider is marked **「使用中」** (In Use), while tracking separate daily token usage and caps.

> [!NOTE]
> This page describes the `v3.5.0` interface. In `v3.3.x`, you can save only one provider. The provider settings, daily quotas, and cost estimates share one page under **「设置 → AI（可选）」** (Settings → AI (Optional)). Enter the provider details, click **「保存」** (Save), then **「测试连接」** (Test Connection).

> [!SHOT]
> Capture: Settings → AI (Optional) → Providers page with several providers connected and one marked In Use
> Recommended size: 1280×800

## Built-In Presets and Custom / Relay Endpoints {#presets}

Open **「设置 → AI（可选）→ 服务商」** (Settings → AI (Optional) → Providers), click **「连接服务商」** (Connect Provider), and pick a provider from the table. On Windows, only the host PC can change these settings. LAN devices have read-only access. On Linux, remote administrators can also change them.

| Preset | Default Protocol | Configuration Notes |
| --- | --- | --- |
| **DeepSeek** | OpenAI Compatible | Supports reasoning mode; during multi-turn tool calls MineDeck passes back reasoning content automatically to avoid upstream rejection (verify empty-reasoning compatibility with your real Key if needed) |
| **Qwen / Alibaba Cloud Model Studio (**通义千问**)** | OpenAI Compatible | The access point defaults to Beijing and can be switched to Singapore; Keys are bound to their region |
| **Kimi (Moonshot AI)** | OpenAI Compatible | Separate access points for mainland China (`moonshot.cn`) and international (`moonshot.ai`); Keys are not interchangeable |
| **Zhipu (**智谱**)** | OpenAI Compatible | Preserves the default trailing slash URL; automatically passes back reasoning fields when reasoning or Coding Plan endpoints are used |
| **Xiaomi MiMo (**小米 MiMo**)** | OpenAI / switchable to Claude | **Pay-as-you-go Keys (`sk-` prefix) work only with `api.xiaomimimo.com`; Token Plan Keys (`tp-` / `ttp-` prefix) work only with `token-plan-*` endpoints**—mixing them fails. After you paste a Key, MineDeck selects the matching access point from its prefix; Token Plan has no model list endpoint, so type the model name manually |
| **OpenAI** | OpenAI Compatible | Follows the system `HTTPS_PROXY` environment variable when a proxy is needed |
| **Ollama (Local)** | OpenAI Compatible | Defaults to `http://localhost:11434/v1/` with **no API Key required**. Prompts and logs stay on the local machine and cost calculation is disabled. The Linux build blocks local AI addresses and hides this preset by default. See [Differences from the Windows Version](../getting-started/linux-install.md#differences). |
| **Claude** | Claude Messages | Reasoning depth is selected below the AI Assistant's input box; requires direct or proxied network reachability |
| **Custom (**自定义**)** | OpenAI / Claude | Connects to any compatible self-hosted server or relay endpoint, with the auth method and reasoning pass-back mode under **「高级选项」** (Advanced Options) (**relay operators can inspect all prompt contents and your API Key**) |

## Connect a Provider {#setup}

1. Under **「设置 → AI（可选）→ 服务商」**, click **「连接服务商」** (Connect Provider) and choose one.
2. Paste your **API Key** (not required for Ollama). When the provider offers several **access points** (**接入点**), check that the selected one matches where the Key was issued. Without a Key, click **「获取 API Key」** (Get API Key) to open the provider's application page.
3. Click **「连接」** (Connect) and pick a model from the list. If no model list is available, type the model name and click **「完成」** (Done).
4. MineDeck then runs one test. If it passes, the provider becomes **「使用中」** (In Use); if it fails, the reason is shown and the provider is not activated.

Models marked **「只能提供建议」** (Advice Only) do not support tool calls: they can answer questions but cannot operate servers.

If no provider is connected yet, you can also click **「连接服务商」** directly inside the [AI Assistant](./ai-assistant.md).

## Save Several Providers and Switch {#switch}

Several providers can be saved at once, each with its own encrypted Key. Each built-in provider is saved once; custom endpoints can be saved multiple times.

- **Switch**: Click **「使用」** (Use) on a row. No Key re-entry is needed, and AI Assistant, In-Game AI, and AI Companions switch together.
- **Edit**: The **「⋯」** menu on a row changes the model or API Key, tests the connection, or removes the provider.
- **After switching**: An assistant conversation that already has messages cannot continue with another provider. Start a new one; the old conversation stays in the history.

> [!NOTE]
> **Key Storage and Leak Prevention**
> - MineDeck encrypts keys in `secrets.json` in the data folder. It never returns them to the web interface or writes them to operation logs. Windows uses DPAPI, so you must re-enter keys when changing PCs or Windows accounts. Linux uses a master key in the data folder. For migration instructions, see [Differences from the Windows Version](../getting-started/linux-install.md#differences).
> - Changing only the path or protocol under **the same website** preserves the stored Key. Changing the endpoint to **a different website** requires a new Key, and the old Key is never sent to the new address.

## Daily Quotas and Cost Estimates {#quota-cost}

- **Per-feature daily caps**: Under **「设置 → AI（可选）→ 用量与权限」** (Settings → AI (Optional) → Usage & Permissions), click a number to set daily caps in units of `10,000 tokens` (`万 token`) separately for **「AI 助手」** (AI Assistant), **「游戏内 AI」** (In-Game AI), and **「AI 伙伴」** (AI Companions). Daily quotas count **input and output tokens only (reasoning tokens count as output); prompt caching is excluded** (since `v3.2.8`). Enter `0` or leave blank for unlimited; once reached, that feature pauses until `0:00` the next day.
- **Cost estimates**: When a paid provider is configured, MineDeck updates unit prices every 7 days from the public pricing table (via mirror) and tracks estimates separately in CNY (`¥`) and USD (`$`) without currency conversion. For models missing from the public table, open **「单价」** (Unit Price) and add a **「自填单价」** (Custom Unit Price), which takes precedence. No pricing data is downloaded when no paid provider is configured or when only Ollama is used.

## Configuration Privacy and Disabling {#privacy}

- **Key storage and routing**: Keys are encrypted locally, and requests go only to the provider currently in use.
- **Log redaction and send preview**: Rule-based redaction details and when **「发送预览」** (Send Preview) appears are covered in [AI Assistant](./ai-assistant.md#capabilities).
- **Disabling AI**: To stop using AI features, remove every connected provider on the **「服务商」** (Providers) page. Removing a provider clears only its configuration and Key while preserving usage history and custom unit prices.
