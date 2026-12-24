---
title: 启动失败与 Java 版本不匹配
description: 排查服务器启动报错、Java 版本不兼容或便携运行时损坏、老版本 Forge 安装失败以及 Mohist/Taiyitist 路径限制。
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["启动失败", "Java 版本不对", "去换 Java", "更换 Java", "上次启动失败", "UnsupportedClassVersionError", "runtimes", "Forge", "NeoForge", "Mohist", "Taiyitist", "Banner", "中文路径"]
updated: 2026-12-24
aliases: []
draft: false
---

服务器未正常启动并退出时，首先查看详情页头常驻提示区与 **「控制台」** 顶部报错横幅，MineDeck 会给出具体原因及对应修复入口。

## 页头提示「更换 Java」或报错 `UnsupportedClassVersionError` {#java-mismatch}

**常见日志线索**：

- `java.lang.UnsupportedClassVersionError: ... compiled by a more recent version of the Java Runtime (class file version 65.0)`
- `java.lang.ClassCastException: class jdk.internal.loader.ClassLoaders$AppClassLoader cannot be cast to class java.net.URLClassLoader`（常见于老版 Forge `1.12.2` / `1.16.5` 错用了 Java 17 或 21）
- `Mod ... requires java 21 or above`

> [!SHOT]
> 要拍什么：服务器详情页头「上次启动失败」常驻提示条（含「复制报错信息」按钮），以及找不到所配置的 Java 时带「更换 Java」按钮的提示条
> 建议尺寸：1200×360

**处理步骤**：

1. 打开该服务器的 **「设置 → 启动与内存」**（找不到该服务器配置的 Java 时，页头提示区会出现 **「更换 Java」**，点击即可进入）。
2. 对照 [Java 对应表](../server-setup/java-and-jvm.md#version-map) 切回匹配大版本（`1.16.5` 及更早选 **Java 8**，`1.18–1.20.4` 选 **Java 17**，`1.20.5–1.21.x` 选 **Java 21**，`26.1+` 选 **Java 25**）；本机缺少对应版本时直接在该页点选下载便携版。
3. **便携 Java 文件夹损坏或缺失**：若页头提示找不到指定的 Java（例如删过 `runtimes\java-N\`），在 **「设置 → 启动与内存」** 重选其他可用 Java 或重新触发下载，也可到全局 **「设置 → Java 运行时」** 重新扫描本机环境。

## JVM 启动参数不被支持（`Unrecognized VM option`） {#bad-jvm-args}

在更高版本 Java（如 Java 17 / Java 21）下填入旧版 GC 开关（例如 Java 8 的 `-XX:+UseConcMarkSweepGC`）或拼写错误的参数时，JVM 会在启动前直接退出。

**处理步骤**：打开该服务器的 **「设置 → 启动与内存」**，从 **「JVM 参数」** 中删除日志指出的无效选项，保存后重新点击 **「启动」**。

## 创建阶段或老版本 Forge / NeoForge 安装失败 {#installer-fail}

- **官方源连通超时**：Mojang 原版与 Fabric 支持通过 BMCLAPI 国内镜像下载；**Paper、Purpur、Leaves、Folia、Mohist、Taiyitist（原 Banner）、Velocity 与 Waterfall 没有国内镜像**；Forge / NeoForge 安装器即使开启镜像仍需访问官方校验源。若创建任务在拉取清单或下载阶段超时失败，到 **「设置 → 下载与网络」** 切换下载源（**「自动（推荐）」**、**「仅国内镜像」** 或 **「仅官方源」**）后重新创建。
- **老版本 Forge 半截安装识别**：部分旧版 Forge 安装器在联网拉取失败时仍返回退出码 `0`。MineDeck 会识别这种不完整安装并自动重试，安装器最多运行 3 次；仍失败时在任务页查看日志（保留开头前 40 行）或点击 **「复制报错信息」**，查看具体失败的库文件。

## Mohist / Taiyitist 提示路径不合法 {#ascii-path}

因 **Mohist** 与 **Taiyitist**（原 Banner）混合核心的底层路径解析限制，MineDeck 在新建、导入整合包和接管阶段会拦截绝对路径含中文、日文或其他非 ASCII 字符的服务器文件夹（例如 `D:\我的世界\MineDeck\servers\...`）。

将 `MineDeck.exe` 放入纯英文路径（例如 `D:\Games\MineDeck\`），或在 **「设置 → 存储位置」** 将 **「服务器存放文件夹」** 更改为纯英文路径后重试。

模组前置缺失、Mixin、配置文件损坏或内存溢出排查见 [控制台报错横幅索引](./error-banner-index.md)。
