---
kind: modplugin
title: BlueMap
summary: 在浏览器中查看的三维世界地图
updated: 2026-12-23
order: 60
modrinth: swbUV1cr
links: ["安装说明（英文） https://bluemap.bluecolored.de/wiki/getting-started/Installation.html"]
---

把世界渲染成可以在浏览器中查看的三维地图，并显示玩家的位置。渲染不占用服务器的主线程，模组版和插件版都有。

### 用法
1. 启动一次服务器，在生成的 `core.conf` 中把 `accept-download` 改为 `true`，允许它从 Mojang 下载贴图
2. 重新启动后开始渲染，浏览器访问服务器地址的 8100 端口

### 注意
- 首次渲染时间较长，并占用较多硬盘空间
- 打开网页的人都能看到地图和玩家位置，向公网开放前先确认是否合适
