---
title: Java Management, Memory, and JVM Arguments
description: Learn how MineDeck selects or downloads portable Java runtimes per Minecraft version, switches Java per server, tunes memory, and applies JVM safety flags.
order: 50
since: v3.0.0
beta: false
featured: false
tags: ["Java", "JVM", "Memory", "JVM Arguments", "runtimes", "Java 8", "Java 17", "Java 21", "Java 25", "log4shell", "JAVA_HOME"]
updated: 2026-12-24
aliases: []
draft: false
---

MineDeck matches each Minecraft version to its required Java major release and downloads isolated portable runtimes when missing, without requiring manual `JAVA_HOME` setup.

## Minecraft-to-Java Version Map {#version-map}

When a version manifest declares `javaVersion`, MineDeck follows it; otherwise it uses this fallback mapping:

| Core / Minecraft version range | Selected Java version |
| --- | --- |
| `1.16.5` and older (including `1.12.2`) | **Java 8** |
| `1.17.x` | **Java 16** |
| `1.18` – `1.20.4` | **Java 17** |
| `1.20.5` – `1.21.x` | **Java 21** |
| `26.1` and newer year-based releases | **Java 25** |
| **Velocity** (proxy) | **Java 21** or later; **Java 25** from version 4.0 |
| **Waterfall** (proxy) | Fixed **Java 17** |

## Auto-Detection and Portable Java Runtimes {#portable-java}

1. On startup, MineDeck scans `JAVA_HOME`, `PATH`, and common install folders for Java. On Windows it also checks the Registry.
2. Matching local installations are reused directly without duplicate downloads.
3. When no local match exists, MineDeck downloads a portable runtime into `runtimes/java-<major>/` inside the data folder without altering system environment variables:
   - Portable Java comes from Adoptium (Eclipse Temurin). MineDeck first asks the official Adoptium API for the file name and SHA-256; whichever address the file is downloaded from, it must match the SHA-256 Adoptium publishes, and checksum files offered by mirrors are not used.
   - **From `v3.5.0` onward**: With the download route set to **「自动（推荐）」** (Auto), MineDeck speed-tests four mirrors (Tsinghua University, Nanjing University, Lanzhou University, and the Henan Education and Research Network) together with the official Adoptium address, prefers the faster one, and switches automatically when the download stays too slow. With **「仅国内镜像」** (China Mirrors Only), only those four mirrors are used, and the official address is tried only after all of them fail; with **「仅官方源」** (Official Only), no mirror is used. On the two routes that use mirrors, if the official Adoptium API is unreachable, the checksum is taken from Adoptium's official release on GitHub and the mirrors remain usable.
   - **`v3.3.x`** uses only the Tsinghua mirror for Adoptium and falls back to the official source if the mirror fails. **「仅官方源」** (Official Only) skips the mirror. If the Adoptium API is unreachable, MineDeck goes straight to the Mojang runtime.
   - In every version, if the Adoptium path does not succeed, MineDeck falls back to the Mojang runtime (from the official address when the route is 「仅官方源」, otherwise possibly via the BMCLAPI mirror).

### Managing the Global Java List {#global-java}

On the host PC, open **「设置 → Java 运行时」** (Settings → Java Runtimes; downloading, adding paths, uninstalling portable Java, and cleaning incomplete folders require host access). The page has two columns, **「MineDeck 下载的」** (Downloaded by MineDeck) and **「本机装的」** (Installed on This PC): in the first, click **「下载 Java」** (Download Java) to fetch another major version in advance, re-download a runtime that fails to start, or uninstall unused portable runtimes and clean up incomplete folders; in the second, rescan local Java, or type a `java.exe` full path into the path box and click **「添加」** (Add).

## Switching Java and Tuning Memory Per Server {#per-server}

Open a server's **「设置 → 启动与内存」** (Settings → Startup & Memory) tab:

- **「服务器 Java 版本」** (Server Java Version): Switch among local runtimes, runtimes MineDeck has downloaded, or another major version not downloaded yet (it is downloaded automatically on save); when installed mods require a higher Java version, the **「模组」** (Mods) tab shows a notice with a **「前往更换」** (Go Change) shortcut.
- **「内存分配」** (Memory Allocation, `-Xmx`): Adjust max heap with the plus and minus buttons, `0.5 GB` at a time, or type a value; the minimum is `0.5 GB` and the maximum is the memory currently available.
- **「构建」** (Build): With the server stopped, switch to another build of the same game version (Vanilla, proxies, and the "Other" core have no such item).
- **「JVM 参数」** (JVM Arguments): One advanced flag per line (such as G1GC flags or `-javaagent`); `-Xmx` and `-Xms` are generated from the memory allocation and need not be entered. Aikar's Flags can be applied in one click. Click **「查看实际启动参数」** (View Actual Launch Arguments) to view and copy the full effective command line, including automatically added protection flags.

> [!SHOT]
> Capture: Server Settings → 启动与内存 screen showing Memory Allocation, the Server Java Version dropdown, the JVM Arguments list, and the View Actual Launch Arguments entry
> Recommended size: 1200×760

### Environment Isolation and Log4Shell Flags {#environment-isolation-and-log4shell-flags}

- **Stripped OS variables**: When spawning Java and `frpc`, MineDeck strips `JAVA_HOME`, `JAVA_OPTS`, `JAVA_TOOL_OPTIONS`, `_JAVA_OPTIONS`, `JDK_JAVA_OPTIONS`, and `CLASSPATH` from subprocess environments.
- **Log4Shell protection**: For non-proxy servers below `1.18.1`, MineDeck preserves `-Dlog4j2.formatMsgNoLookups=true` (re-adding it if deleted on save). For `1.7–1.16.5` servers whose bundled Log4j is unpatched, it also downloads and references Mojang's logging config: `log4j2_112-116.xml` (`1.12–1.16.5`) or `log4j2_17-111.xml` (applicable when adopting legacy `1.7–1.11.2` servers). If the folder already holds a file with the same name and different contents, MineDeck neither overwrites nor references it and says so in the console; redundant config references are removed when the jar's Log4j is already patched.
- **Logging config for Spigot and older Paper**: Spigot and Paper `1.11.2` or earlier produce no console output with Mojang's config, so MineDeck uses its own `log4j2_112-116_craftbukkit.xml` or `log4j2_17-111_craftbukkit.xml` for them, with the same protection, normal console output, and no download. Servers that still reference Mojang's config or have no config are switched automatically before launch, effective for that same launch (since `v3.3.1`; see the [v3.3.1 release notes](/releases/v3.3.1/)).

For `UnsupportedClassVersionError` or `Unrecognized VM option`, see [Startup Failures and Java Version Mismatches](../troubleshooting/startup-and-java.md).
