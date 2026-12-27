---
title: 服务端核心与游戏版本选择
description: 对比 MineDeck 支持的 12 种服务端核心、Minecraft 1.12.2 至 26.x 版本范围、下载线路与路径约束。
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["服务端核心", "Vanilla 原版", "Paper", "Purpur", "Leaves", "Folia", "Fabric", "NeoForge", "Forge", "Mohist", "Taiyitist", "Banner", "Velocity", "Waterfall", "26.x"]
updated: 2026-12-24
aliases: []
draft: false
---

在 **「新建服务器」** 向导的第一步，MineDeck 将 12 种服务端核心放在 **「原版」**、**「插件」**、**「模组」** 与 **「其他」**（混合核心与群组代理）四个分类下；下表按用途分为五组。按联机玩法与插件/模组需求选择对应核心。

## 12 种核心分组对照表 {#core-table}

| 分组 | 核心名称 | 适用场景 | 插件 / 模组 | 下载线路 |
| --- | --- | --- | --- | --- |
| **原版** | `Vanilla 原版` | 纯原版联机 | 无（不显示插件/模组标签） | 镜像优先（BMCLAPI）/ 官方 |
| **插件服** | `Paper`、`Purpur`、`Leaves`、`Folia` | 性能优化、Bukkit/Paper 插件、生电特性或区域多线程 | **插件** | 直连官方接口（无国内镜像） |
| **模组服** | `Fabric`、`NeoForge`、`Forge` | 模组联机、整合包或 AI 伙伴 / 音乐共享 | **模组** | Fabric 走 Meta + BMCLAPI；Forge/NeoForge 安装器可走镜像并辅以官方校验 |
| **混合服** | `Mohist`（Forge + 插件）、`Taiyitist`（原 Banner，Fabric + 插件） | 模组与基础 Bukkit 插件同服 | 标签称 **「插件和模组」**（界面列表管 `mods`） | 直连 MohistMC 官方接口（无国内镜像） |
| **群组代理** | `Velocity`、`Waterfall` | 串接多台子服、跨服转发 | 代理端 **插件** | 直连 PaperMC Fill v3（无国内镜像） |

选型说明：

- 插件服默认首选 `Paper`；注重原版生电红石机制可选 `Leaves`；高实体负载且所有必需插件已适配多线程时才使用 `Folia`。
- 需要使用 [AI 伙伴](../in-game/companion-mod.md) 或 [音乐共享](../in-game/music-sharing.md) 扩展时，对应支持的核心与版本分别为 `NeoForge 1.21.1` / `Forge 1.20.1`（AI 伙伴）与 `NeoForge 1.20.5+` / `Forge 1.20.1+` / `Mohist 1.20.1+`（音乐共享）。
- 当前版本暂不支持 `Quilt` 核心。

## 版本范围与 `26.x` 支持 {#versions}

- **Minecraft 版本范围**：新建向导支持 **`1.12.2` 至最新正式版**（含按年份编号的 **`26.x`** 版本）。
- **版本清单差异**：各核心展示自身已发布构建的版本清单。**`NeoForge` 为例外**：版本列表列出 Mojang `1.20.2` 及之后的全部正式版，其中尚无 NeoForge 构建的版本无法完成创建。
- **群组代理独立版本号**：`Velocity` 与 `Waterfall` 显示代理软件自身版本号（如 Velocity `3.4.0`），而非 Minecraft 游戏版本。
- **指定构建号**：新建向导不单独选择构建，有推荐构建时使用推荐构建，否则使用最新构建；建好后可在服务器的 **「设置 → 启动与内存」** 中停服并更换 **「构建」**，切换到历史构建（原版与群组代理没有这一项）。

## 选核心前的硬性约束 {#constraints}

1. **Mohist 与 Taiyitist（原 Banner）路径禁含中文**：这两种混合端在新建、导入整合包和接管时都会检查绝对路径——**不能包含中文等非 ASCII 字符**（如 `D:\我的世界\MineDeck`），触发后会直接拦下。
2. **代理端功能差异**：`Velocity` 与 `Waterfall` 没有 EULA 和 `server.properties`；详情页包含「控制台」「联机」「插件」「定时任务」「文件」「设置 → 启动与内存」与「设置 → 代理配置」，不显示「玩家」「世界与备份」和「扩展」。代理配置只修改主配置（`velocity.toml` / `forwarding.secret` 或 `config.yml`）与插件文件夹中直接存放的文本文件，保存前自动备份，不是完整的文件管理器。
3. **官方源与国内镜像**：Paper、Purpur、Leaves、Folia、Mohist、Taiyitist、Velocity 与 Waterfall **没有国内镜像**；拉取清单或核心超时时，可在 **「设置 → 下载与网络」** 切换 **「自动（推荐）」**、**「仅国内镜像」** 或 **「仅官方源」**。排查参见 [启动失败与 Java 版本不匹配](../troubleshooting/startup-and-java.md)。

下一步：[新建服务器](./create-server.md)。
