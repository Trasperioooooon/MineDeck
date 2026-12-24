---
title: Startup Failures and Java Version Mismatches
description: Resolve Java version errors, invalid JVM flags, incomplete legacy Forge installs, and non-ASCII folder rejections on Mohist/Taiyitist.
order: 20
since: v3.0.0
beta: false
featured: false
tags: ["Startup Failed", "Wrong Java", "Switch Java", "UnsupportedClassVersionError", "runtimes", "Forge", "NeoForge", "Mohist", "Taiyitist", "Banner", "Non-ASCII Path"]
updated: 2026-12-24
aliases: []
draft: false
---

When a server exits before launching, check the persistent notice bar in the server header and the error banner at the top of **「控制台」** (Console) for the detected cause and action shortcut.

## Header "更换 Java" (Change Java) or `UnsupportedClassVersionError` {#java-mismatch}

**Common log clues**:

- `java.lang.UnsupportedClassVersionError: ... compiled by a more recent version of the Java Runtime (class file version 65.0)`
- `java.lang.ClassCastException: class jdk.internal.loader.ClassLoaders$AppClassLoader cannot be cast to class java.net.URLClassLoader` (typical when legacy Forge `1.12.2` / `1.16.5` runs on Java 17 or 21)
- `Mod ... requires java 21 or above`

> [!SHOT]
> Capture: Server detail header「上次启动失败」(Last Start Failed) persistent alert bar with the "Copy Error Info" button, plus the alert with the「更换 Java」button shown when the configured Java cannot be found
> Recommended size: 1200×360

**Fix steps**:

1. Open the server's **「设置 → 启动与内存」** (Settings → Launch & Memory). When the Java configured for the server cannot be found, the header alert shows **「更换 Java」** (Change Java), which takes you there.
2. Select the matching major runtime per [Java Version Map](../server-setup/java-and-jvm.md#version-map) (`1.16.5` & earlier → **Java 8**, `1.18–1.20.4` → **Java 17**, `1.20.5–1.21.x` → **Java 21**, `26.1+` → **Java 25**), or download a portable runtime directly on that page.
3. **Damaged or missing portable Java folder**: If the header reports that the configured Java is missing (such as after deleting `runtimes\java-N\`), pick another runtime or trigger a fresh download under **「设置 → 启动与内存」**, or rescan system installs under **「设置 → Java 运行时」** (Settings → Java Runtimes).

## Unsupported JVM Options (`Unrecognized VM option`) {#bad-jvm-args}

Adding legacy GC flags (such as Java 8's `-XX:+UseConcMarkSweepGC`) or typos into **「JVM 参数」** (JVM Arguments) under Java 17 / Java 21 causes the JVM to exit before launching Minecraft.

**Fix steps**: Open **「设置 → 启动与内存」** (Settings → Launch & Memory), remove the unrecognized option named in the log from **「JVM 参数」** (JVM Arguments), save, and click **「启动」** (Start).

## Creation or Legacy Forge / NeoForge Installer Failures {#installer-fail}

- **Upstream timeouts**: Mojang Vanilla and Fabric support the BMCLAPI China mirror, whereas **Paper, Purpur, Leaves, Folia, Mohist, Taiyitist (formerly Banner), Velocity, and Waterfall have no China mirror**; Forge and NeoForge installers still make upstream verification checks even with mirrors enabled. If creation stalls or times out, switch among **「自动（推荐）」**, **「仅国内镜像」**, and **「仅官方源」** under **「设置 → 下载与网络」** (Settings → Downloads & Network) and retry.
- **Incomplete legacy Forge installs**: Some older Forge installers exit `0` even when library downloads fail. MineDeck detects incomplete installations and retries automatically, running the installer at most 3 times; if creation still fails, read the log on the task page (it retains the first 40 lines) or click **「复制报错信息」** (Copy Error Info) to identify the failing library.

## Non-ASCII Path Rejection on Mohist / Taiyitist {#ascii-path}

Because **Mohist** and **Taiyitist** (formerly Banner) fail on non-ASCII path resolution upstream, MineDeck rejects server folders whose absolute paths contain Chinese, Japanese, or other non-ASCII characters during creation, modpack import, and adoption (such as `D:\我的世界\MineDeck\servers\...`).

Move `MineDeck.exe` into an ASCII-only folder (e.g., `D:\Games\MineDeck\`), or change **「服务器存放文件夹」** (Server Storage Folder) under **「设置 → 存储位置」** (Settings → Storage) to an ASCII path and try again.

For Mixin conflicts, missing prerequisites, broken configs, or out-of-memory errors, see [Console Error Banner Index](./error-banner-index.md).
