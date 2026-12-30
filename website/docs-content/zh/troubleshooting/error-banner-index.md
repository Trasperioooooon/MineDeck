---
title: 控制台报错横幅索引（按报错原文搜）
description: 对照控制台报错横幅的 14 种常见故障匹配、英文日志关键词，以及横幅、页头提示与 AI 分析的用法。
order: 10
since: v3.0.0
beta: false
featured: true
tags: ["报错横幅", "控制台", "MissingDeps", "DEDICATED_SERVER", "BindException", "UnsupportedClassVersionError", "OutOfMemoryError", "MixinApplyError", "ParsingException", "EULA", "端口被占", "缺少前置模组", "Java 版本不对", "JVM 参数不被支持"]
updated: 2026-12-30
aliases: []
draft: false
---

服务器未正常启动、崩溃退出或好友因模组不匹配被断开时，**「控制台」** 顶部会自动匹配 14 种常见故障并显示中文报错横幅（无需配置 AI）。可直接使用日志中的英文关键词在本页检索。

![控制台顶部的报错横幅与处理提示](../../../../docs/images/02-console-banner.png)

> [!NOTE]
> 配置全局 AI 服务商后，横幅右侧显示 **「让 AI 分析」**。点击后会打包压缩后的排错资料（控制台尾部约 120 行，按体积截断），先打开 **「发送预览」** 列出将附带的排错资料，发送后可在对话中查看 **「实际发送给 AI 的内容」**。
>
> **「复制报错信息」** 位于页头启动失败提示区与通用错误详情弹窗中（不在横幅内），需要发送完整原文时使用该按钮或前往 [反馈页](/feedback/)。

## 总览速查表 {#overview}

| 横幅标题 | 日志常见英文关键词 | 处理入口 |
| --- | --- | --- |
| 缺少前置模组 | `MISSING` / `Missing or unsupported mandatory dependencies` | 详情页 **「模组」** 的 **「添加」** 按模组 ID 搜索，加入 **「待装清单」** |
| 模组在服务端用到了客户端的类 | `Attempted to load class ... for invalid dist DEDICATED_SERVER` / `invalid side SERVER` | 先更新该模组或退回之前可用的版本；确认只用于客户端时，在 **「模组」** 中 **「停用」** |
| 装错加载器 | `is a Fabric mod` / `Bukkit` / `Could not load '.jar'` / `plugin.yml` | 更换为对应加载器与游戏版本的文件 |
| 重复模组 | `Found duplicate mods` / `present in multiple files` | 保留最新版，旧版 **「停用」** 或 **「删除」** |
| 模组之间声明不兼容 | `Incompatibilities between mods` / `is incompatible with` | 二选一停用其中一个 |
| Mixin 冲突 | `MixinApplyError` / `InvalidMixinException` / `MixinTransformerError` | 更新模组与加载器，或逐一停用新装同类模组 |
| Java 版本不对 | `UnsupportedClassVersionError` / `class file version` / `URLClassLoader` | **「设置 → 启动与内存」** 更换 Java |
| JVM 参数不被支持 | `Unrecognized VM option` / `Could not create the Java Virtual Machine` | **「设置 → 启动与内存」** 删除无效参数 |
| 端口被占 | `FAILED TO BIND TO PORT` / `Address already in use` / `BindException` | 页头 **「改端口」** 或关闭占用端口的程序 |
| 内存不够 | `OutOfMemoryError` / `Could not reserve enough space for object heap` | **「设置 → 启动与内存」** 调整堆内存 |
| 卡死被看门狗关掉 | `A single server tick took ... seconds` / `server will forcibly shutdown` | 检查 `Server thread` 堆栈，更新卡顿模组或调小视距 |
| 没同意 EULA | `You need to agree to the EULA in order to run the server` | 阅读协议后手动修改 `eula.txt` |
| 好友进不来（模组对不上） | `Mod rejections` / `mismatched mod channel list` / `incompatible voice chat version` | 让好友客户端与服务端保持版本一致 |
| 配置文件被改坏 | `Failed loading config file` / `nightconfig.core.io.ParsingException` / `Invalid TOML` | 备份后删除或修复损坏的配置文件 |

---

## 1. 缺少前置模组 {#missing-deps}

- **横幅说明**：缺少必装前置模组，或已装前置版本不满足要求范围。
- **处理方法**：
  1. 查看横幅中列出的缺失模组 ID 及需要它的模组。
  2. 打开服务器详情页 **「模组」** 标签并切换到 **「添加」**，按横幅中的模组 ID 搜索该前置，加入 **「待装清单」** 后安装；也可以点击「已安装」列表中的 **「缺前置 …」** 标签，程序会切换到「添加」并完成搜索。模组 ID 与 Modrinth 上的名称常不一致（如 `fabric_api` 对应 Fabric API、`kotlinforforge` 对应 Kotlin for Forge），程序内的搜索能够识别；在 Modrinth 网站上直接搜索 ID 多半没有结果。
  3. 搜索不到时页面会写明原因：仅客户端使用（服务器无需安装，提示缺少它的模组多半也仅客户端使用）、没有当前服务器对应的加载器或 Minecraft 版本，或 Modrinth 上没有收录（到 CurseForge、SpigotMC 等网站下载 `.jar` 后拖入待装清单）。版本不符时更换为满足要求范围的版本。
  4. 服务端新增模组与前置后，好友客户端通常也需要同步补装。

## 2. 模组在服务端用到了客户端的类 {#client-only}

- **原文线索**：`Attempted to load class ... for invalid dist DEDICATED_SERVER`，旧版 Forge（如 `1.12.2`）也会报 `Attempted to load class ... for invalid side SERVER`。Fabric 模组在入口加载客户端类而导致启动失败时，也归入此类。能定位到对应的 `.jar` 时，横幅会列出文件名。v3.5.2 及更早版本的横幅标题为「客户端模组放进了服务端」。
- **原因**：模组加载了只有客户端才有的类。可能是两端都需要的模组在当前版本存在缺陷或版本不匹配，也可能是 `mods` 文件夹中混入了仅客户端运行的模组（如小地图、界面美化或光影菜单）。仅凭这条报错无法区分两者（AI 伙伴所需前置 `PlayerEngine` 的无害探测提示会被 MineDeck 自动放行）。若旧版 Forge 需要加载的模组主类标有 `@SideOnly(CLIENT)`，MineDeck 在转换客户端整包时会默认禁用该模组。
- **处理方法**：
  1. 停服后，将该模组更换为能在服务端运行的版本：更新到适合当前核心与游戏版本的新版，或退回之前可用的版本。
  2. 在模组的发布页确认它只用于客户端以后，再进入 **「模组」** 标签点击 **「停用」**（或在 `mods` 文件夹改名为 `.jar.disabled`）；玩家客户端保留该模组。
  3. 带方块、物品或作为其他模组前置的模组不要直接停用，否则世界中对应的内容会丢失。停用前先备份。

## 3. 装错加载器 {#wrong-loader}

- **原文线索**：`File ... is a Fabric mod` / `for Minecraft Forge or an older version of NeoForge` / `plugin.yml not found` / `is a Bukkit or Bukkit-implementor`
- **原因**：在 NeoForge 服务器中放入 Fabric 或 Forge 模组，或将模组放入 Paper 的 `plugins` 文件夹。
- **处理方法**：在详情页停用或删除放错的文件，下载匹配当前核心与游戏版本的正确版本。

## 4. 重复模组 {#duplicate-mods}

- **原文线索**：`Found duplicate mods`、`Mod ... is present in multiple files`
- **原因**：更新模组后未删除旧版 `.jar`，`mods` 文件夹同时存在同一模组的多个版本。
- **处理方法**：停服后保留较新版本，对旧版点击 **「停用」** 或 **「删除」**。

## 5. 模组之间声明不兼容 {#incompatible-mods}

- **原文线索**：`Incompatibilities between mods`、`Found incompatible mods`、`Mod A is incompatible with B`
- **处理方法**：冲突模组不可同时运行，在详情页保留其一并停用另一项。

## 6. Mixin 冲突 {#mixin}

- **原文线索**：`MixinApplyError`、`InvalidInjectionException`、`InvalidMixinException`、`MixinTransformerError`、`FAILED during APPLY`
- **原因**：模组注入修改游戏代码时发生冲突或目标缺失，常见于核心构建过旧或两个同类功能模组修改同一处逻辑。
- **处理方法**：将相关模组与加载器更新至当前游戏版本的最新构建；若仍崩溃，逐一停用最近添加的同类模组排查。

## 7. Java 版本不对 {#java-version}

- **原文线索**：`UnsupportedClassVersionError: ... class file version ... only recognizes class file versions up to ...`、`ClassLoaders$AppClassLoader cannot be cast to class java.net.URLClassLoader`、`Mod ... is missing a feature it requires to run`
- **常见对应**：`1.16.5` 及更早版本通常使用 **Java 8**，`1.18–1.20.4` 使用 **Java 17**，`1.20.5–1.21.x` 使用 **Java 21**，`26.1+` 使用 **Java 25**（部分模组会显式要求更高版本的 Java）。
- **处理方法**：打开 **「设置 → 启动与内存」** 切换或下载横幅建议的 Java 版本并保存。若 `runtimes` 文件夹内对应便携 Java 损坏，删除该版本文件夹后重新下载。

## 8. JVM 参数不被支持 {#jvm-option}

- **原文线索**：`Unrecognized VM option '...'` / `Unrecognized option:` + `Could not create the Java Virtual Machine`
- **原因**：JVM 参数中包含了当前 Java 版本不支持的 GC 开关或拼写错误的选项。
- **处理方法**：打开 **「设置 → 启动与内存」**，删除日志中指出的无效 JVM 参数，或更换支持该参数的 Java 版本。

## 9. 端口被占 {#port-in-use}

- **原文线索**：`**** FAILED TO BIND TO PORT`、`Address already in use`、`java.net.BindException`、`Unable to initialize query/rcon`
- **原因**：上次进程未退出、多台服务器共用同一端口且同时启动，或被本机其他软件/系统保留区间占用。日志中若出现 `Unable to initialize query` 或 `Unable to initialize rcon` / `RCON`，被占用的是查询端口或 RCON 端口，而非游戏连接端口。
- **处理方法**：改端口按钮位于页头的启动失败提示区，不在横幅中：
  - 被 MineDeck 内其他服务器占用且计算出了空闲端口时，页头显示 **「改为 N 并启动」**，点击后会修改 `server-port`（界面称「服务器端口」）并启动，好友须使用新的联机地址。
  - 被外部程序占用或无建议端口时，页头显示 **「改端口」**，点击后跳转 **「设置 → 常用」** 修改端口（或先关闭占用端口的程序）。
  - 查询端口或 RCON 端口冲突时，在 **「设置 → 常用」** 中修改 `query.port` 或 `rcon.port`，游戏的联机地址保持不变。

## 10. 内存不够 {#out-of-memory}

- **原文线索**：
  - 启动失败：`Could not reserve enough space for ... object heap`、`There is insufficient memory for the Java Runtime Environment to continue`、`Invalid maximum heap size`
  - 运行崩溃：`OutOfMemoryError: Java heap space` / `GC overhead limit exceeded` / `Metaspace`
- **处理方法**：
  - 无法分配堆内存导致无法启动：在 **「设置 → 启动与内存」** 调小最大内存（低于本机当前可用物理内存 `1–2 GB`），或关闭其他占用内存的程序。
  - 运行中出现 `Java heap space`：适当提高最大内存（大型模组服通常需 `6144–8192 MB`）。
  - 出现 `Metaspace`：在 JVM 参数中移除 `-XX:MaxMetaspaceSize` 类上限参数并适当增大总内存。

## 11. 卡死被看门狗关掉 {#watchdog}

- **原文线索**：`A single server tick took ... seconds (should be max 0.05)`、`Considering it to be crashed, server will forcibly shutdown`；Paper、Spigot 为 `The server has stopped responding!`
- **原因**：服务端主线程单刻耗时超过看门狗上限（默认 `60000` 毫秒）。
- **处理方法**：
  - 查看 `crash-reports/` 中 `Server thread` 堆栈，定位导致卡顿的模组后更新或停用。
  - 若加载新区块压力过高，在 **「设置 → 常用」** 减小 **视距**（`view-distance`）与 **模拟距离**（`simulation-distance`）。
  - 仅在排查确认需要时将 `max-tick-time` 设为 `-1` 关闭看门狗（关闭后服务端假死将不再自动强制关闭与触发崩溃重启）。

## 12. 没同意 EULA {#eula}

- **原文线索**：`You need to agree to the EULA in order to run the server`
- **处理方法**：阅读官方 EULA（`https://aka.ms/MinecraftEULA`），确认同意后手动打开该服务器文件夹下的 `eula.txt`，将 `eula=false` 改为 `eula=true` 并保存重启。AI 助手与 MCP 不会代为同意该协议。

## 13. 好友进不来（模组对不上） {#client-mismatch}

- **横幅等级**：提示级（黄色；服务器继续运行，但客户端在加入时被断开）。
- **原文线索**：`Channel of mod ... failed to connect`、`You are trying to connect to a server that is running Forge/NeoForge, but you are not`、`has incompatible voice chat version`、`Mod rejections`、`mismatched mod channel list`
- **处理方法**：
  - 确保好友使用与服务端一致的加载器与完全匹配的模组版本。
  - 报错涉及 `Simple Voice Chat`（`voicechat`）时，确保客户端与服务端安装兼容协议号的版本；启用 AI 伙伴时，所有进服者（包括房主本人）的客户端均须加装对应版本伙伴模组。

## 14. 配置文件被改坏 {#broken-config}

- **原文线索**：`Failed loading config file ...`、`nightconfig.core.io.ParsingException`、`Invalid TOML`
- **原因**：`config/` 或 `serverconfig/` 下的 `.toml` / `.json` 文件存在语法错误（如缺少引号、括号或等号）。
- **处理方法**：停服后先备份该配置文件，将其删除使模组在下次开服时重新生成默认配置，或对照日志行号修复语法错漏后重启。
