---
title: Java Management, Memory, and JVM Arguments
description: Learn how MineDeck selects or downloads portable Java runtimes per Minecraft version, switches Java per server, tunes memory, and applies JVM safety flags.
order: 50
since: v3.0.0
beta: false
featured: false
tags: ["Java", "JVM", "Memory", "JVM Arguments", "runtimes", "Java 8", "Java 17", "Java 21", "Java 25", "log4shell", "JAVA_HOME"]
updated: 2026-12-23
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

1. On startup, MineDeck scans the Windows Registry, `JAVA_HOME`, `PATH`, and common install folders for existing `java.exe` binaries.
2. Matching local installations are reused directly without duplicate downloads.
3. When no local match exists, MineDeck downloads a portable runtime into `runtimes/java-<major>/` inside the MineDeck folder without altering system environment variables:
   - Under **「自动（推荐）」** (Auto), MineDeck tries **Tsinghua TUNA Adoptium Mirror (verified against official Adoptium SHA-256) → Official Adoptium API → Mojang Runtime (via BMCLAPI)**. Requests to the Adoptium API wait at most 10 seconds; if unreachable, MineDeck skips both TUNA and Adoptium and uses the Mojang runtime directly.
   - Under **「仅官方源」** (Official Only), MineDeck skips the Tsinghua TUNA mirror and downloads from official upstream sources directly.

### Managing the Global Java List {#global-java}

On the host PC, open **「设置 → Java 运行时」** (Settings → Java Runtimes; adding paths, uninstalling portable Java, and cleaning incomplete folders require host access) to inspect detected runtimes, rescan system Java, register a custom `java.exe` full path, or remove unused portable runtimes.

## Switching Java and Tuning Memory Per Server {#per-server}

Open a server's **「设置 → 启动与内存」** (Settings → Startup & Memory) tab:

- **Java runtime**: Switch among local runtimes, downloaded portable runtimes, or trigger a fresh portable download (header alerts provide a direct shortcut when mods request a higher Java version).
- **Memory allocation (`-Xmx`)**: Tune max heap via slider or numeric input against detected physical RAM (`1024 MB` minimum on existing servers; `512 MB` in the creation wizard).
- **Extra JVM arguments**: Enter one flag per line (such as Aikar's Flags, G1GC flags, or `-javaagent`). **「实际启动参数预览」** (Actual Launch Command Preview) below displays the full effective command line including automatically added protection flags.

> [!SHOT]
> Capture: Server Settings → Launch & Memory screen showing Java dropdown, RAM slider, Extra JVM Arguments input, and Actual Launch Command Preview
> Recommended size: 1200×760

### Environment Isolation and Log4Shell Flags

- **Stripped OS variables**: When spawning Java and `frpc`, MineDeck strips `JAVA_HOME`, `JAVA_OPTS`, `JAVA_TOOL_OPTIONS`, `_JAVA_OPTIONS`, `JDK_JAVA_OPTIONS`, and `CLASSPATH` from subprocess environments.
- **Log4Shell protection**: For non-proxy servers below `1.18.1`, MineDeck preserves `-Dlog4j2.formatMsgNoLookups=true` (re-adding it if deleted on save). For `1.7–1.16.5` servers whose bundled Log4j is unpatched, it also downloads and references Mojang's logging config: `log4j2_112-116.xml` (`1.12–1.16.5`) or `log4j2_17-111.xml` (applicable when adopting legacy `1.7–1.11.2` servers). If the folder already holds a file with the same name and different contents, MineDeck neither overwrites nor references it and says so in the console; redundant config references are removed when the jar's Log4j is already patched.
- **Logging config for Spigot and older Paper**: Spigot and Paper `1.11.2` or earlier produce no console output with Mojang's config, so MineDeck uses its own `log4j2_112-116_craftbukkit.xml` or `log4j2_17-111_craftbukkit.xml` for them, with the same protection, normal console output, and no download. Servers that still reference Mojang's config or have no config are switched automatically before launch, effective for that same launch (since `v3.3.1`; see the [v3.3.1 release notes](/releases/v3.3.1/)).

For `UnsupportedClassVersionError` or `Unrecognized VM option`, see [Startup Failures and Java Version Mismatches](../troubleshooting/startup-and-java.md).
