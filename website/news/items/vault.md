---
kind: plugin
title: Vault
summary: 经济、权限类插件共用的接口
updated: 2026-12-23
order: 24
url: https://dev.bukkit.org/projects/vault
loaders: [paper, spigot, bukkit]
links: ["源码（英文） https://github.com/MilkBowl/Vault"]
---

经济、权限、聊天类插件共用的接口，本身没有可见的功能，许多商店、领地和前缀插件要求先安装它。

Modrinth 没有收录，需要从项目页下载，再放进服务器的 `plugins` 文件夹。

### 注意
- 只提供接口，还要有提供经济系统的插件（例如 EssentialsX）和权限插件（例如 LuckPerms）才会起作用
