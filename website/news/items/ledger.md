---
kind: mod
title: Ledger
summary: Fabric 服务器的方块记录与回滚
updated: 2026-12-25
order: 22
modrinth: LVN9ygNV
links: ["项目说明（英文） https://github.com/QuiltServerTools/Ledger"]
---

记录方块、容器和生物等方面的改动，可以按玩家、时间和范围查询，并回滚被破坏的地方。用途与插件服务器上的 CoreProtect 相同，只装在服务端。

### 用法
- `/ledger inspect` 开启查看模式，点击方块显示它的记录
- `/ledger rollback <条件>` 按条件回滚，条件必须写，例如 `/ledger rollback source:Steve after:2h range:20` 回滚 Steve 最近 2 小时在周围 20 格内的改动

### 注意
- 没有 Forge、NeoForge 版
- 只能追查安装之后的改动
