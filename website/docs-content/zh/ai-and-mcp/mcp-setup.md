---
title: 接入外部 AI 工具（MCP）
description: 让 Cursor、VS Code、Claude Code、Codex、Claude Desktop 等工具通过 MCP 连接 MineDeck，写操作仍要在本机确认。
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["MCP", "Claude Desktop", "Claude Code", "Cherry Studio", "Cursor", "VS Code", "Trae", "Codex", "stdio", "Streamable HTTP", "-mcp"]
updated: 2026-12-23
aliases: []
draft: false
---

如果你自己订阅了或习惯用桌面上的外部 AI 工具（例如 **Cursor、VS Code、Claude Code、Codex、Claude Desktop、Cherry Studio、Trae**），在 **「设置 → AI（可选）→ 外部 AI 工具」** 打开开关后，这些外部 AI 客户端可以直接连上同一台电脑运行着的 MineDeck 查看服务器、读日志、改配置建议——而且 **完全走外部客户端自己的模型与用量，不需要在 MineDeck 里配 API Key**。

> [!NOTE]
> **默认关闭，以及哪些工具实际试过**
> - 默认关闭；只接受来自本机（`127.0.0.1` / `localhost` / `[::1]`）的请求，拒绝局域网和外网访问。
> - 实际接通过的是 **Codex**，**Cursor** 的「添加」也实际试过。其他工具的安装链接、命令和配置按各家的文档或源码生成，**没有逐一在真机上试过**。
> - 本页按 v3.5.0 的界面编写。v3.5.0-beta.5 及更早的版本里，开关叫 **「开启 MCP 接口」**，在 **「设置 → AI（可选）」** 页面下方，各工具都要复制配置后自己粘贴。

## 两种连接方式怎么选 {#transports}

| 方式 | 原理 | 优点与注意事项 |
| --- | --- | --- |
| **stdio 方式**（推荐；「添加」和「复制命令」用的就是它） | 客户端把 `MineDeck.exe -mcp` 当作本地子进程运行转发 | 界面无需填端口也**不用配 HTTP 令牌**；日后 MineDeck 换了本地端口或重置令牌，外部工具**不用跟着改配置**（前提：主程序 `MineDeck.exe` 须正在运行） |
| **Streamable HTTP 方式** | 外部客户端直连 `http://127.0.0.1:<端口>/mcp` 并带 `Bearer` 令牌 | 无需由客户端拉起子进程；若主程序启动时想用的默认端口被占用而切换过端口（界面会提示），或点击过 **「重置令牌」**，HTTP 客户端的配置需要跟着重新复制 |

## 开启并添加到你的工具 {#setup}

1. 在运行 MineDeck 的电脑上打开 **「设置 → AI（可选）→ 外部 AI 工具」**，打开 **「允许外部 AI 工具连接」**（局域网设备不能操作这个开关，也看不到令牌）。
2. 在 **「添加到」** 列表里找到你的工具，点右边的按钮：
   - **「添加」**：Cursor（列表里写作 Grok Build）、VS Code、Trae、Cherry Studio。MineDeck 会打开这个工具，在那边确认添加即可。电脑上没有找到这个工具时，这里显示的是 **「复制配置」**。
   - **「复制命令」**：Claude Code、Codex。把命令粘贴到终端里运行一次。
   - **「复制配置」**：Claude Desktop 和其他工具。弹窗里写明了粘贴的位置。Claude Desktop 粘贴到 `claude_desktop_config.json`（在 Claude 的「设置 → 开发者 → 编辑配置」里打开），保存后完全退出再重新打开。
3. 在那个工具里问一句「MineDeck 里有哪些服务器」。接通以后，列表里这个工具的旁边会显示 **「最近调用」** 的时间；外部工具提出的操作会列在同一页的 **「待确认」** 和 **「最近操作」** 里。

### 配置结构示意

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

## 外部 AI 的安全边界：所有改写必须回到 MineDeck 点确认 {#safety}

1. 读操作直接返回，写操作只出卡片。外部工具读取服务器列表、日志、配置时，文本按规则脱敏，只替换已知的密钥、程序目录、用户目录和几种固定格式，不保证抹掉所有敏感内容，发送前自己看一眼。修改配置、启停服务器、删除或加装模组，都只会先生成一条待确认提案，同时最多挂 10 条未处理提案。要你在 MineDeck 的 **「AI 助手」** 里点 **「确认执行」** 才会执行，确认框里会写明是哪个工具提出的。只有两种写入不用确认：往故障记录里写原因和解决办法，以及写反馈草稿。它们只存在这台电脑上，要不要提交由你决定，见 [提交故障报告或反馈问题](../troubleshooting/diagnostics-and-feedback.md#in-app-report)。
2. **局域网设备不可代确认 MCP 提案**：即使开了「手机远程管理」，外部 MCP 工具提出来的写操作也**只允许坐在这台电脑前亲自确认或拒绝**，且每步写入都带着客户端名记入 `logs\ops\` 审计文件。
3. **「仅人工」能力完全隔离**：导出整合包、换地图、接管目录、添加本地 `.jar` 或变更存储/Java/AI 路径这类能力，连工具清单都不会暴露给 MCP。
4. **令牌安全**：如怀疑 HTTP 令牌泄露，点击 **「重置令牌」** 立即作废旧令牌；换电脑或换 Windows 用户账号后遇到「令牌解不开」提示同样点重置即可（如不想继续被外部调用，关闭 **「允许外部 AI 工具连接」** 会立即停止服务并作废所有未确认提案）。
