---
title: Players, Whitelist, and Bans
description: View online players, toggle and edit the whitelist, operators (OPs), and ban list, and understand default-off whitelisting and offline UUID calculation.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["Players", "Whitelist", "OP", "Operators", "Ban", "Kick", "UUID", "Online Mode"]
updated: 2026-12-24
aliases: []
draft: false
---

Open a server's **「玩家」** (Players) tab (excluded on Velocity and Waterfall proxies) to view connected players and edit access lists.

> [!SHOT]
> Capture: 「玩家」tab overview showing the make-operator, ban, and kick buttons in the online players section, the「白名单」switch, and the Whitelist, OP, and Ban List sections
> Recommended size: 1440×900

## Main Sections {#features}

Whitelist, OP, and Ban changes work whether the server is running or stopped: MineDeck sends live console commands when running, or edits the JSON list files inside the server folder when stopped.

1. **Online Players**: View connected players; each has three buttons, **「设为管理员」** (Make Operator; **「取消管理员」** / Remove Operator when already an operator), **「封禁玩家」** (Ban Player), and **「踢出玩家」** (Kick Player, available only while the server is running).
2. **「白名单」** (Whitelist):
   - Includes the **「白名单」** (Whitelist) master switch; when on, only listed players (and operators) can join, and when off, anyone who knows the address can join.
   - Add or remove players by username.
3. **「管理员 OP」** (Operators (OP)): Grant or revoke operator status by username.
4. **「封禁名单」** (Ban List): Ban or pardon players by username.

## Default-Off Whitelist on New Servers {#default-whitelist}

Starting with Minecraft 26.3, servers enable whitelisting by default when generating configs. Since `v3.2.0`, MineDeck defaults the **「白名单」** (Whitelist) switch to off across the creation wizard, Import Modpack, and Import Map Save so initial local or friend testing is not blocked.

Before sharing a public tunnel address broadly or enabling [In-Game AI](../in-game/in-game-ai.md), turn on the **「白名单」** (Whitelist) switch under **「玩家」** (Players) and add trusted usernames (alongside `online-mode` or an auth plugin).

## Online vs. Offline UUID Rules {#uuid}

- When `online-mode=false`, MineDeck computes deterministic offline UUIDs (`OfflinePlayer:<name>`) when editing whitelist or ops JSON files.
- Because offline mode authenticates by username only, authorizing players in [In-Game AI Command Permissions](../in-game/in-game-ai.md#permissions) without an auth plugin allows anyone joining under an authorized username to trigger those commands.

To change the `online-mode` toggle, see [Server Properties (Common & All Settings)](../server-setup/server-properties.md).
