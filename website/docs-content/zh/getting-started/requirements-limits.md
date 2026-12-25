---
title: 系统要求与已知边界
description: 运行 MineDeck 所需的 Windows 与 Linux 环境要求、核心功能边界、下载源限制及尚待进一步真机验证的事项。
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["系统要求", "已知边界", "Windows", "Linux", "WebView2", "限制", "中文路径", "备份边界", "更新限制"]
updated: 2026-12-24
aliases: []
draft: false
---

MineDeck 正式版提供 Windows 64 位版和 Linux 无界面版。以下功能边界以 Windows 版为准，Linux 版的安装步骤和功能差异见 [在 Linux 服务器上安装](./linux-install.md)。

## 运行环境要求 {#requirements}

| 项目 | 要求与说明 |
| --- | --- |
| **操作系统** | Windows 版支持 **Windows 10 / 11 64 位**。Linux 无界面版支持基于 systemd 的 **Debian** 与 **Ubuntu**（`amd64`、`arm64`）。暂不支持启用 SELinux 的 RHEL 系发行版，不提供 macOS 版本。 |
| **界面语言** | 简体中文。 |
| **管理界面** | Windows 版使用系统内置的 **WebView2** 窗口，缺少 WebView2 时自动改用系统默认浏览器。Linux 版作为 systemd 服务在后台运行，通过浏览器管理。 |
| **Java** | 无需手动预装。程序启动时自动扫描 `JAVA_HOME`、`PATH` 和常见安装位置，Windows 版还会扫描注册表。缺少所需版本时，程序自动下载便携 Java 到数据文件夹下的 `runtimes/`，不改写系统环境变量。 |
| **存放位置** | Windows 版为单文件绿色程序，请放在专门的纯英文文件夹中。Linux 版的安装脚本会创建数据文件夹。两种版本都需为服务端核心、存档与备份预留足够磁盘空间。 |

> [!WARNING]
> **Mohist** 与 **Taiyitist**（原 Banner）混合核心所在文件夹的绝对路径不能包含中文或非 ASCII 字符，MineDeck 在新建和接管阶段会拦截此类路径。程序本体也不宜放置在桌面或含空格、特殊字符的深层文件夹中。

## 功能边界 {#limits}

- **下载源差异**：Mojang 官方服务端与 Fabric 支持经 BMCLAPI 国内镜像下载；**Paper、Purpur、Leaves、Folia、Mohist、Taiyitist（原 Banner）、Velocity 与 Waterfall 没有国内镜像**，默认直连各自官方接口。Forge 与 NeoForge 安装器即使走镜像仍有部分步骤需连官方源。
- **备份范围边界**：世界备份**只包含世界存档文件夹，不包含 `mods`、`plugins`、`server.properties` 等配置**。整台服务器搬迁或交接请使用 [接管已有服务器与交接包](../server-setup/adopt-and-handover.md)。
- **更新时需要停服**：在 **「设置 → 关于与其他」** 应用更新时，所有运行中的服务器都要先停止；程序会先询问，确认后保存存档并停服。
- **端口自动避让范围**：新建服务器与修改端口时会自动跳过同机其他 MineDeck 服务器和正在监听的端口，但无法在表单填写阶段提前识别 Windows Hyper-V、WSL2 或 Docker 划分的系统保留端口段（撞上时会在启动前试绑阶段报错）。
- **Win10 与 Win11 音乐共享差异**：按进程单独采集（排除游戏本身以防回声）仅支持 Windows 11；Windows 10 2004 及以上仅支持整机混音采集（会录进游戏声音与语音，首次使用前需确认）。
- **手机远程管理操作边界**：局域网设备通过访问密码进入管理页后，可以启停服务器、发指令、管理与上传模组及备份还原；修改存储位置、添加本机 Java 路径、接管本地服务器文件夹、改动 AI 与 MCP 设置、保存工具箱产物至本机文件夹等操作仅接受主机本机请求。
- **模组配置文件编辑**：插件或模组页支持启用、停用与删除已装文件，不提供图形化编辑 `.toml` / `.yml` 配置文件的表单。`v3.5.0` 起可在 **「文件」** 标签中直接编辑文本文件，也可打开文件夹手动修改，或确认 AI 助手 / MCP 提出的修改。
- **代理端限制**：**Velocity** 与 **Waterfall** 代理端没有 EULA 与 `server.properties`，详情页不显示 **「玩家」**、**「世界与备份」** 和 **「扩展」**，也不执行启动前游戏端口试绑。

## 尚待进一步真机验证的场景 {#untested-notes}

以下能力已通过自动测试或仿真接口验证，大规模复杂真机环境下仍在持续验证中：

- **OpenFrp / 樱花穿透平台账户**：部分真实线上节点下的账户连接、新建或选用隧道以及 OpenFrp UDP 语音隧道兼容性。
- **多玩家真实客户端长期联调**：**AI 伙伴** 与 **音乐共享** 在多玩家同时连线下的表现；**游戏内 AI** 双账号 `/私` 与较新版本真服实测。
- **第三方客户端与移动端细节**：工具箱导出的离线皮肤包与 `.mrpack` 在不同第三方启动器的兼容性，以及手机远程页在 iPhone Safari 下的界面细节。
- **外部 MCP 客户端**：已实际连接 Codex，并在 Windows 上验证 Cursor 的 **「添加」** 操作。VS Code、Trae 与 Cherry Studio 的 **「添加」** 操作以及 Claude Desktop 的配置仍待实机验证。
- **OneDrive 云同步文件夹与硬链接边界**：OneDrive 按需下载文件夹的兼容逻辑未在真实 OneDrive 环境实测，云同步文件在部分检查中仍可能被视作链接。

使用中遇到异常可通过官网 [反馈页](/feedback/) 提交报告。
