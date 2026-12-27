---
title: Java 管理、内存与启动参数
description: 了解 MineDeck 按版本匹配与下载便携 Java 的规则、全局与单服换 Java 入口、内存分配及安全 JVM 参数机制。
order: 50
since: v3.0.0
beta: false
featured: false
tags: ["Java", "JVM", "内存", "启动参数", "runtimes", "Java 8", "Java 17", "Java 21", "Java 25", "log4shell", "JAVA_HOME"]
updated: 2026-12-24
aliases: []
draft: false
---

MineDeck 会按 Minecraft 版本自动对齐所需 Java 大版本，并在缺少本机匹配环境时下载独立便携运行时，无需手动配置系统 `JAVA_HOME`。

## Minecraft 与 Java 大版本对照表 {#version-map}

版本清单元数据中声明了 `javaVersion` 时优先按元数据执行；缺失该字段时按以下兜底对照表选取：

| 核心 / Minecraft 版本范围 | 自动选用的 Java 版本 |
| --- | --- |
| `1.16.5` 及更早（含 `1.12.2`） | **Java 8** |
| `1.17.x` | **Java 16** |
| `1.18` ～ `1.20.4` | **Java 17** |
| `1.20.5` ～ `1.21.x` | **Java 21** |
| `26.1` 及更新年份版本 | **Java 25** |
| **Velocity**（群组代理） | 至少 **Java 21**，4.0 起为 **Java 25** |
| **Waterfall**（群组代理） | 固定 **Java 17** |

## 自动扫描与便携 Java 运行时 {#portable-java}

1. 每次启动时，MineDeck 在后台扫描 `JAVA_HOME`、`PATH` 与常见安装文件夹中的 Java。Windows 版还会扫描注册表。
2. 本机已有匹配版本时直接复用，不重复下载。
3. 本机缺少对应版本时，下载便携 Java 至数据文件夹下的 `runtimes/java-<大版本>/`，不修改系统环境变量：
   - 便携 Java 取自 Adoptium（Eclipse Temurin）。MineDeck 先向 Adoptium 官方接口取得文件名与 SHA-256；不论从哪个地址下载，文件都必须与 Adoptium 公布的 SHA-256 一致，镜像站自带的校验文件不采用。
   - **`v3.5.0` 起**：下载线路为 **「自动（推荐）」** 时，在清华大学、南京大学、兰州大学、河南省教育科研网四家镜像站与 Adoptium 官方地址之间测速，优先使用较快的一个，下载中速度持续过慢时自动切换；为 **「仅国内镜像」** 时只使用这四家镜像站，全部失败后才使用官方地址；为 **「仅官方源」** 时不使用镜像站。使用镜像站的两种线路下，Adoptium 官方接口连不上时改从 GitHub 上的 Adoptium 官方发布取得校验值，镜像站仍可使用。
   - **`v3.3.x`** 使用的 Adoptium 镜像只有清华大学镜像，下载失败时改用官方源。选 **「仅官方源」** 时跳过镜像。若连不上 Adoptium 官方接口，则直接改用 Mojang 官方运行时。
   - 各版本在 Adoptium 一路没有成功时，都改用 Mojang 官方运行时（下载线路为「仅官方源」时从官方地址下载，否则可经 BMCLAPI 镜像）。

### 管理全局 Java 列表 {#global-java}

在主机端进入 **「设置 → Java 运行时」**（下载、添加路径、卸载与清理残留仅接受主机本机请求）。页面分为 **「MineDeck 下载的」** 与 **「本机装的」** 两栏：前者可点击 **「下载 Java」** 预先下载其他大版本，对无法启动的运行时重新下载，或卸载不再需要的便携 Java 并清理半截残留的文件夹；后者可重新扫描本机 Java，或在路径框中填写 `java.exe` 的完整路径后点击 **「添加」**。

## 为单台服务器切换 Java 与调整内存 {#per-server}

在服务器详情页进入 **「设置 → 启动与内存」**：

- **「服务器 Java 版本」**：切换本机已有、MineDeck 已下载或尚未下载的其他大版本 Java，本地没有的版本在保存时自动下载；已装模组要求更高的 Java 时，**「模组」** 标签会提示并提供 **「前往更换」** 入口。
- **「内存分配」**：调整最大堆内存（`-Xmx`），加减按钮每次调整 `0.5 GB`，也可直接输入数值；下限为 `0.5 GB`，上限取当前可用内存。
- **「构建」**：停服后可更换为同一游戏版本的其他构建（原版、群组代理与「其他」核心没有这一项）。
- **「JVM 参数」**：每行一项高级参数（如 G1GC 参数或外置验证 `-javaagent`），`-Xmx`、`-Xms` 由内存分配自动生成，无需填写；可一键套用 Aikar's Flags。点击 **「查看实际启动参数」** 可查看并复制保存后真正生效的完整参数。

> [!SHOT]
> 要拍什么：服务器详情页「设置 → 启动与内存」界面（展示「内存分配」、「服务器 Java 版本」下拉框、「JVM 参数」列表及「查看实际启动参数」入口）
> 建议尺寸：1200×760

### 环境变量隔离与 Log4Shell 防护 {#environment-isolation-and-log4shell-flags}

- **环境变量剥离**：启动 Java 与 `frpc` 进程时，MineDeck 会从子进程环境中移除外部系统的 `JAVA_HOME`、`JAVA_OPTS`、`JAVA_TOOL_OPTIONS`、`_JAVA_OPTIONS`、`JDK_JAVA_OPTIONS` 与 `CLASSPATH`，避免全局参数干扰。
- **Log4Shell 防护参数**：对于 `1.18.1` 以下的非代理端游戏服，MineDeck 会保留 `-Dlog4j2.formatMsgNoLookups=true`（误删会在保存时补回）。`1.7～1.16.5` 且服务端内置 Log4j 尚未修补时，另外下载并引用 Mojang 的日志配置：`log4j2_112-116.xml`（`1.12～1.16.5`）或 `log4j2_17-111.xml`（接管 `1.7～1.11.2` 老服时适用）。文件夹中已有同名但内容不同的文件时，不覆盖也不引用，并在控制台说明；自带 Log4j 已修补的构建会自动摘除多余的配置引用。
- **Spigot 与旧版 Paper 的日志配置**：Spigot 与 `1.11.2` 及以前的 Paper 套用 Mojang 的配置后控制台没有输出，MineDeck 对这类服务端改用自带的 `log4j2_112-116_craftbukkit.xml` 或 `log4j2_17-111_craftbukkit.xml`，防护效果相同，控制台输出正常，无需下载。此前引用 Mojang 配置或没有配置防护的服务器，会在开服前自动换上，当次启动即生效（自 `v3.3.1` 起，见 [v3.3.1 发布说明](/releases/v3.3.1/)）。

遇到 `UnsupportedClassVersionError` 或 `Unrecognized VM option` 时，见 [启动失败与 Java 版本不匹配](../troubleshooting/startup-and-java.md)。
