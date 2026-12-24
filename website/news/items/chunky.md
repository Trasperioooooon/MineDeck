---
kind: modplugin
title: Chunky
summary: 开放之前预先生成地图
updated: 2026-12-25
order: 15
modrinth: fALzjamp
links: ["指令说明（英文） https://github.com/pop4959/Chunky/wiki/Commands"]
---

在开放给玩家之前预先生成指定范围的地图，减少跑图时的卡顿。模组版和插件版都有。

### 用法
1. 在控制台执行 `chunky center 0 0` 设定中心，`chunky radius 5000` 设定半径，单位是方块；在游戏里执行时前面加 `/`
2. `chunky start` 开始生成，`chunky pause` 暂停，`chunky continue` 继续

### 注意
- 生成期间 CPU 和硬盘占用较高，应在没有玩家时进行
- 半径加倍，面积和存档体积约为四倍
