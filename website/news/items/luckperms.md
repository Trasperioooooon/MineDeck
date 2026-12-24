---
kind: modplugin
title: LuckPerms
summary: 按权限组管理玩家能用的指令和功能
updated: 2026-12-23
order: 20
modrinth: Vebnzrzj
links: ["官方文档（英文） https://luckperms.net/wiki/Home"]
---

按权限组管理玩家能使用的指令和功能，是多数插件配套使用的权限系统。模组版和插件版都有。

### 用法
1. 在控制台执行 `lp user <玩家名> permission set luckperms.* true`，指定管理权限的人
2. 执行 `lp editor`，在网页中建组、设置权限，保存后按提示应用到服务器

### 注意
- 所有玩家默认在 `default` 组，开放给普通玩家的指令加在这一组
- 有代理端的群组服，各台服务器连接同一个数据库才能共用权限
