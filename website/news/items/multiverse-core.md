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
- Paper 26.1 及以上，带 `level.dat` 的整份存档照上面导入，Paper 会把主世界自动移到 `<主世界文件夹>/dimensions/minecraft/<名称>/` 下；只有 `region`、`data` 的单个世界文件夹要自己放到 `<主世界文件夹>/dimensions/<命名空间>/<名称>/` 下，命令里写 `<命名空间>:<名称>`。放错位置不一定报错，可能载入一个新生成的世界

### 注意
- 每多加载一个世界都会增加内存占用
- 各世界的背包默认相通，需要分开的另装 Multiverse-Inventories
- Paper 26.1 及以上导入整份存档以后，原来的文件夹不再保留，存档里的下界不会一起移过去，导入前先另存一份
