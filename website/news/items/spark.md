---
kind: mod
title: spark
summary: 找出卡顿来源的性能分析工具
updated: 2026-12-23
order: 16
modrinth: l6YH9Als
links: ["使用文档（英文） https://spark.lucko.me/docs"]
---

记录一段时间内服务器各部分的耗时，生成网页报告，用来确定卡顿来自哪个模组或机制。

### 用法
1. `/spark profiler start` 开始记录，在卡顿出现时保持一两分钟
2. `/spark profiler stop` 停止，得到报告的链接
3. `/spark health` 查看 TPS、CPU、内存和磁盘的概况

### 注意
- 报告会上传到 spark 的网站，持有链接的人都能查看
- Paper 从 1.21 起自带 spark，不需要另外安装
