---
kind: plugin
title: CoreProtect
summary: 记录方块和容器的改动，可以回滚
updated: 2026-12-23
order: 21
modrinth: Lu3KuzdV
links: ["指令说明（英文） https://docs.coreprotect.net/commands/"]
---

记录方块的放置、破坏和容器存取，可以按玩家、时间和范围查询，并回滚被破坏的地方。装好即开始记录，不需要配置。

### 用法
- `/co inspect` 开启查看模式，点击方块显示它的记录，再输入一次关闭
- `/co rollback u:<玩家> t:<时间> r:<半径>` 回滚，例如 `/co rollback u:Steve t:2h r:20`
- `/co restore` 撤回一次回滚，参数相同

### 注意
- 只能追查安装之后的改动
