---
title: MCP 接口接入外部 AI 客户端
description: 开启本机 MCP 接口，用 Claude Desktop、Cherry Studio、Cursor、VS Code 或 Codex 管理 MineDeck，写操作保留本机确认锁。
order: 30
since: v3.0.0
beta: false
featured: false
tags: ["MCP", "Claude Desktop", "Cherry Studio", "Cursor", "VS Code", "Codex", "stdio", "Streamable HTTP", "-mcp"]
updated: 2026-11-18
aliases: []
draft: false
---

在电脑本机启用 **「设置 → AI（可选）→ MCP 接口」** 后，**Codex、Claude Desktop、Cherry Studio、Cursor、VS Code** 等桌面 AI 工具可以直接连接同一台电脑运行中的 MineDeck，用于查看服务器、读取日志与提出修改建议。调用过程使用外部客户端自身的模型与额度，无需在 MineDeck 内配置 API Key。

> [!NOTE]
> **默认关闭与客户端验证说明**
> - MCP 接口默认关闭，且只接收来自本机（`127.0.0.1` / `localhost` / `[::1]`）的请求，拒绝局域网与外网访问。
> - 当前已基于 **Codex** 完成端到端实机验证；**Claude Desktop、Cherry Studio、Cursor 与 VS Code** 严格按各客户端官方 MCP 配置格式生成复制片段，未在桌面端逐一完成全流程实测。

## 两种连接方式选择 {#transports}

| 方式 | 原理 | 特点与注意事项 |
| --- | --- | --- |
| **stdio 方式**（推荐用于桌面客户端） | 客户端将 `MineDeck.exe -mcp` 作为本地子进程运行转发 | 无需填写端口或 HTTP 令牌；日后 MineDeck 变更本地端口或重置令牌时，外部工具配置不用改动（前提：主程序 `MineDeck.exe` 保持运行） |
| **Streamable HTTP 方式** | 外部客户端直连 `http://127.0.0.1:<端口>/mcp` 并携带 `Bearer` 令牌 | 无需客户端拉起子进程；若主程序因默认端口被占用而切换端口（界面会提示），或点击过 **「重置令牌」**，HTTP 客户端需重新复制配置 |

## 启用并复制配置 {#setup}

1. 在电脑本机打开 **「设置 → AI（可选）→ MCP 接口」**，打开 **「开启 MCP 接口」** 开关（局域网设备不能查看令牌，也不能修改此开关）。
2. 点击 **「复制配置…」**，从菜单选择目标客户端查看粘贴位置并复制 JSON 配置：
   - **Claude Desktop**（stdio）：粘贴进 `claude_desktop_config.json`（通常位于 Claude 的「设置 → 开发者 → 编辑配置」），保存后完全退出并重开 Claude Desktop。
   - **Cherry Studio**（HTTP）：打开「设置 → MCP 服务器 → 添加 → 从 JSON 导入」粘贴导入。
   - **Cursor**（HTTP）：打开 Cursor 的 `mcp.json`，将 `minedeck` 合并进 `mcpServers`。
   - **VS Code**（HTTP）：在命令面板运行 `MCP: Open User Configuration`，将 `minedeck` 合并进 `servers`。
   - **通用 HTTP / stdio**：使用 Codex 或其他兼容客户端时，按菜单展示的地址、请求头或 `-mcp` 启动参数填入对应配置。
3. 在外部工具中查询当前服务器列表后，页面下方 **「连过的 AI 工具（本次启动以来）」** 每 3 秒刷新一次，显示已连接客户端名称、协议与调用工具次数。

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

> [!SHOT]
> 要拍什么：「设置 → AI（可选）→ MCP 接口」配置区，展示开启开关、「重置令牌」、「复制配置…」下拉菜单及「连过的 AI 工具（本次启动以来）」列表
> 建议尺寸：1280×680

## 外部 AI 的安全边界：所有改写必须回到 MineDeck 点确认 {#safety}

1. **读操作直接返回，写操作只生成提案卡片**：外部客户端读取服务器列表、日志与配置时，返回文本经过规则脱敏（替换已知密钥、程序文件夹、用户文件夹与固定格式特征，无法保证覆盖全部敏感字符，发送前需自行核对）。修改配置、启停服务器、增删模组仅生成待确认提案（同时最多保留 10 条未处理提案），集中显示在 **「AI 助手」** 面板顶部的 **「外部 AI 的请求」** 区块，需在窗口内点击确认后才执行。
2. **局域网设备不可确认 MCP 提案**：即使启用手机远程管理，外部 MCP 客户端提交的写操作也仅限在电脑本机确认或拒绝；每次执行都会连同客户端名称记入 `logs\ops\` 审计文件。
3. **「仅人工」能力完全隔离**：导出整合包、换地图、接管已有服务器、添加本地 `.jar` 以及修改全局存储、Java 或 AI 路径等高风险操作不向 MCP 工具清单暴露。
4. **令牌管理**：怀疑 HTTP 令牌泄露，或在更换电脑、Windows 用户账号后出现令牌无法解密提示时，点击 **「重置令牌」** 立即作废旧令牌；关闭 **「开启 MCP 接口」** 开关会立即停止服务并作废所有未确认提案。

> [!SHOT]
> 要拍什么：「AI 助手」右侧抽屉顶部展开的「外部 AI 的请求」区块与待确认提案卡片（显示外部客户端名与确认、拒绝按钮）
> 建议尺寸：960×640
