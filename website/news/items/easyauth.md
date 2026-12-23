---
kind: mod
title: EasyAuth
summary: 离线模式服务器的登录模组
updated: 2026-12-23
order: 41
modrinth: aZj58GfX
links: ["说明文档（英文） https://github.com/NikitaCartes/EasyAuth/wiki"]
---

离线模式服务器的注册与登录模组。未登录的玩家不能移动、建造或使用物品，防止他人冒用名字进服。只装在服务端。

### 用法
- 第一次进入时使用 `/register <密码> <再输一次>`，以后使用 `/login <密码>`
- `online-mode` 为 `true` 时，正版玩家自动登录，其余玩家仍按上面的方式登录

### 注意
- 没有 Forge 版
- 更改 `online-mode` 会改变玩家的 UUID，已有存档的服务器先备份
