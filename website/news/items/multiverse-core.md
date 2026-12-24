---
kind: plugin
title: Multiverse-Core
summary: 在一台服务器里管理多个世界
updated: 2026-12-25
order: 33
modrinth: 3wmN97b8
links: ["入门说明（英文） https://mvplugins.org/core/fundamentals/basic-usage/"]
---

在一台服务器里管理多个世界，例如把生存、创造和活动分开，每个世界可以有自己的游戏模式和规则。

### 用法
- `/mv create <名称> normal` 新建世界，`/mv tp <名称>` 前往
- `/mv import <文件夹名> normal` 载入已经放进服务器文件夹的地图
- Paper 26.1 及以上，地图要放在 `<主世界文件夹>/dimensions/<命名空间>/<名称>/` 下，命令里的文件夹名改写成 `<命名空间>:<名称>`

### 注意
- 每多加载一个世界都会增加内存占用
- 各世界的背包默认相通，需要分开的另装 Multiverse-Inventories
