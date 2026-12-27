---
title: 下载与安装
description: 选择稳定版或测试版，核对 SHA-256 校验和，通过 Windows SmartScreen 启动并完成版本更新。
order: 10
since: v3.0.0
beta: false
featured: true
tags: ["下载", "安装", "SmartScreen", "Windows 已保护你的电脑", "SHA-256", "升级", "更新渠道", "AutoMCHUB"]
updated: 2026-12-24
aliases: []
draft: false
---

本页介绍 MineDeck 的 **Windows 64 位** 版本。该版本为单文件绿色程序，不需要安装器。界面语言为简体中文，优先通过系统内置 WebView2 窗口运行（缺少 WebView2 时自动改用默认浏览器打开）。自 `v3.5.0` 起，正式版也提供 Linux 无界面版，见 [在 Linux 服务器上安装](./linux-install.md)。

## 版本渠道 {#channel}

| 渠道 | 适用场景 | 获取与更新方式 |
| --- | --- | --- |
| **稳定版** | 日常开服与长期联机 | 在官网 [下载页](/download/) 选择稳定版，优先从国内镜像下载。 |
| **测试版** | 提前试用未进稳定版的新功能 | 下载页在有新测试版时单独列出；放进空文件夹运行，用旧服务器测试前先备份。 |

> [!TIP]
> 自 `v3.2.0` 起，可在 **「设置 → 关于与其他」** 的 **「更新渠道」** 中切换：**「跟随当前版本」**（默认）、**「稳定版」** 或 **「最新版」**（含测试版）。使用 `v3.2.0-beta.2` 或更早测试版时，需手动下载新版本覆盖原文件。

## 下载与放置位置 {#download-and-folder-placement}

1. 前往官网 [下载页](/download/) 下载 `MineDeck.exe`（国内镜像文件与 GitHub Release 一致；镜像缺少文件时，请手动选择 GitHub 下载链接）。
2. 新建专门的空文件夹（例如 `D:\Games\MineDeck\`），将 `MineDeck.exe` 放入其中。

> [!NOTE]
> 默认情况下，`servers`（服务器文件）、`backups`（世界存档备份）、`runtimes`（便携 Java 与隧道客户端）、`cache`、`logs` 与配置文件会生成在 `MineDeck.exe` 所在文件夹下。不要放在桌面或系统「下载」文件夹直接运行。

## 核对 SHA-256 校验和 {#verify}

在 `MineDeck.exe` 所在文件夹打开 PowerShell，运行以下命令并与下载页或版本详情页列出的 SHA-256 对比：

```powershell
Get-FileHash .\MineDeck.exe -Algorithm SHA256
```

输出的 `Hash` 字符串（不区分大小写）应与官方页面列出的数值一致。

## 通过 Windows SmartScreen {#smartscreen}

因 `MineDeck.exe` 未附带商业代码签名，首次双击运行时 Windows Defender SmartScreen 可能弹出「Windows 已保护你的电脑」。确认文件来自官方渠道且 SHA-256 一致后按以下步骤打开：

1. 点击弹窗左侧 **「更多信息」**。
2. 点击下方出现的 **「仍要运行」**。

> [!SHOT]
> 要拍什么：Windows Defender SmartScreen 拦截弹窗点击「更多信息」后展开「仍要运行」按钮的状态
> 建议尺寸：640×460

> [!WARNING]
> 首次启动具体某台 Minecraft 服务器时，Windows 防火墙会弹出联网确认框。勾选对应网络类型并点击 **「允许访问」**，否则局域网好友无法连入。

## 从旧版 AutoMCHUB（v2.6.1 及更早）升级 {#upgrading-from-automchub-v2-6-1-or-earlier}

MineDeck 原名 AutoMCHUB，自 `v3.0.0` 起更名为 `MineDeck.exe`。旧版内置自动更新无法识别新文件名，升级方法如下：

1. 停止所有正在运行的服务器并退出旧版程序。
2. 下载最新 `MineDeck.exe`，放入原 `AutoMCHUB.exe` 所在文件夹后双击启动。原有的服务器列表、便携 Java 与配置均会保留。
3. 确认运行正常后删除旧的 `AutoMCHUB.exe`。
4. 原先开启过开机自启的旧启动项会被清理，需要时在 **「设置 → 关于与其他」** 重新开启 **「开机自动启动 MineDeck」**。

## 日常更新 {#updating-inside-minedeck}

应用更新时需要停止所有正在运行的服务器。

1. 进入 **「设置 → 关于与其他」**，点击 **「检查更新」**。
2. 检测到新版本后点击 **「下载更新」**，程序核对官方 `SHA256SUMS` 校验值；下载完成后点击 **「重启并更新」** 完成替换与重启。有服务器正在运行时会先询问，确认 **「停止服务器并更新」** 后保存存档、停止服务器再更新。

相关文档：[新建服务器](../server-setup/create-server.md)、[常见问题](../faq/general-faq.md)。
