---
title: Java 管理、内存与启动参数
description: 了解 MineDeck 按版本匹配与下载便携 Java 的规则、全局与单服换 Java 入口、内存分配及安全 JVM 参数机制。
order: 50
since: v3.0.0
beta: false
featured: false
tags: ["Java", "JVM", "内存", "启动参数", "runtimes", "Java 8", "Java 17", "Java 21", "Java 25", "log4shell", "JAVA_HOME"]
updated: 2026-12-23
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

1. 每次启动时，MineDeck 在后台扫描系统注册表、`JAVA_HOME`、`PATH` 与常见安装文件夹中已有的 `java.exe`。
2. 本机已有匹配版本时直接复用，不重复下载。
3. 本机缺少对应版本时，下载便携 Java 至程序文件夹下的 `runtimes/java-<大版本>/`，不修改系统环境变量：
   - 下载源为 **「自动（推荐）」** 时，按顺序尝试 **清华大学 TUNA Adoptium 镜像（核对 Adoptium 官方 SHA-256）→ Adoptium 官方接口 → Mojang 官方运行时（经 BMCLAPI 镜像）**。每次向 Adoptium 官方接口请求最多等待 10 秒，连不上时会跳过清华与 Adoptium 官方源直接使用 Mojang 运行时。
   - 下载源为 **「仅官方源」** 时，跳过清华大学镜像，直接连接 Adoptium 官方接口与 Mojang 官方运行时。

### 管理全局 Java 列表 {#global-java}

在主机端进入 **「设置 → Java 运行时」**（添加路径、卸载与清理残留仅接受主机本机请求），可查看已识别的全部本机 Java 与便携 Java、触发重新扫描、手动添加 `java.exe` 完整路径，或卸载不再需要的便携 Java 及其半截残留文件夹。

## 为单台服务器切换 Java 与调整内存 {#per-server}

在服务器详情页进入 **「设置 → 启动与内存」**：

- **选择 Java**：切换本机已有、便携下载或现下载其他大版本 Java；整合包中模组声明更高 Java 要求时，页头提示会直接提供换 Java 入口。
- **分配内存**：通过滑块或数字框调整最大堆内存（`-Xmx`），并对照本机可用物理内存（详情页下限 `1024 MB`，新建向导下限 `512 MB`）。
- **额外 JVM 参数**：按行填写高级参数（如 Aikar's Flags、G1GC 参数或外置验证 `-javaagent`），下方 **「实际启动参数预览」** 会同步显示保存后真正生效的完整参数。

> [!SHOT]
> 要拍什么：服务器详情页「设置 → 启动与内存」界面（展示 Java 下拉框、内存滑块、额外 JVM 参数框及「实际启动参数预览」）
> 建议尺寸：1200×760

### 环境变量隔离与 Log4Shell 防护

- **环境变量剥离**：启动 Java 与 `frpc` 进程时，MineDeck 会从子进程环境中移除外部系统的 `JAVA_HOME`、`JAVA_OPTS`、`JAVA_TOOL_OPTIONS`、`_JAVA_OPTIONS`、`JDK_JAVA_OPTIONS` 与 `CLASSPATH`，避免全局参数干扰。
- **Log4Shell 防护参数**：对于 `1.18.1` 以下的非代理端游戏服，MineDeck 会保留 `-Dlog4j2.formatMsgNoLookups=true`（误删会在保存时补回）。`1.7～1.16.5` 且服务端内置 Log4j 尚未修补时，另外下载并引用 Mojang 的日志配置：`log4j2_112-116.xml`（`1.12～1.16.5`）或 `log4j2_17-111.xml`（接管 `1.7～1.11.2` 老服时适用）。文件夹中已有同名但内容不同的文件时，不覆盖也不引用，并在控制台说明；自带 Log4j 已修补的构建会自动摘除多余的配置引用。
- **Spigot 与旧版 Paper 的日志配置**：Spigot 与 `1.11.2` 及以前的 Paper 套用 Mojang 的配置后控制台没有输出，MineDeck 对这类服务端改用自带的 `log4j2_112-116_craftbukkit.xml` 或 `log4j2_17-111_craftbukkit.xml`，防护效果相同，控制台输出正常，无需下载。此前引用 Mojang 配置或没有配置防护的服务器，会在开服前自动换上，当次启动即生效（自 `v3.3.1` 起，见 [v3.3.1 发布说明](/releases/v3.3.1/)）。

遇到 `UnsupportedClassVersionError` 或 `Unrecognized VM option` 时，见 [启动失败与 Java 版本不匹配](../troubleshooting/startup-and-java.md)。
