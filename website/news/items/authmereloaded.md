---
kind: plugin
title: AuthMeReloaded
summary: 离线模式服务器的注册与登录
updated: 2026-12-23
order: 40
modrinth: 9js4IEHC
links: ["说明文档（英文） https://github.com/AuthMe/AuthMeReloaded/wiki"]
---

离线模式服务器的注册与登录插件。未登录的玩家不能移动、建造或使用指令，防止他人冒用名字进服。

### 用法
- 第一次进入时使用 `/register <密码> <再输一次>`，以后使用 `/login <密码>`
- 玩家忘记密码时，管理员执行 `/authme password <玩家> <新密码>`

### 注意
- 提醒玩家不要使用与其它网站相同的密码
- 有代理端的群组服，代理端要另装对应的版本
