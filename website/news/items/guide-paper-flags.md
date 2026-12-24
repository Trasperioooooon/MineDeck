---
kind: guide
title: Paper 推荐的 JVM 启动参数
summary: Paper 官方文档 · 英文
updated: 2026-12-23
order: 21
url: https://docs.papermc.io/paper/aikars-flags
lang: en
---

Paper 官方文档推荐的一组 JVM 启动参数，针对 G1 垃圾回收器调整，用来减少回收内存造成的停顿，并解释了每一项的作用。

在 MineDeck 中不需要手动填写：在服务器「设置 → 启动与内存」的「JVM 参数」处点「Aikar's Flags」，即按当前的内存大小套用这一组参数。
