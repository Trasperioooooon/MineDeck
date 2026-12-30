---
title: Console Error Banner Index (Search by Log Text)
description: Look up all 14 console diagnostic banner outcomes, English log keywords, header action alerts, and AI diagnostic preview behavior.
order: 10
since: v3.0.0
beta: false
featured: true
tags: ["Error Banner", "Console", "MissingDeps", "DEDICATED_SERVER", "BindException", "UnsupportedClassVersionError", "OutOfMemoryError", "MixinApplyError", "ParsingException", "EULA", "Port Busy", "Missing Prerequisites", "Wrong Java", "JVM Option"]
updated: 2026-12-30
aliases: []
draft: false
---

When a server fails to launch, crashes, or kicks a player due to mismatched mods, the **「控制台」** (Console) tab matches 14 common failure patterns automatically without AI. Search this page using raw English log keywords.

![Console top error banner and recovery actions](../../../../docs/images/02-console-banner.png)

> [!NOTE]
> With a global AI provider configured, banners show **「让 AI 分析」** (Ask AI to Analyze). Clicking it bundles redacted context (~120 tail console lines trimmed by size) and opens **「发送预览」** (Send Preview), which lists the diagnostic data to be attached; after sending, **「实际发送给 AI 的内容」** (What was actually sent to AI) can be viewed from the conversation.
>
> **「复制报错信息」** (Copy Error Info) appears in header startup-failure alerts and error detail modals rather than on the banner itself; use it or the [Feedback](/feedback/) page when sharing raw error output.

## Quick Reference Table {#overview}

| Banner title | Common English log keywords | Action entry |
| --- | --- | --- |
| 缺少前置模组 (Missing Prerequisite Mods) | `MISSING` / `Missing or unsupported mandatory dependencies` | Search the mod ID under **「添加」** (Add) in the server's **「模组」** (Mods) tab and add it to **「待装清单」** (Install List) |
| 模组在服务端用到了客户端的类 (Mod Uses Client Classes on the Server) | `Attempted to load class ... for invalid dist DEDICATED_SERVER` / `invalid side SERVER` | Update the mod or return to a version that worked. Use **「模组」** → **「停用」** (Disable) only after confirming it is client-only |
| 装错加载器 (Wrong Loader) | `is a Fabric mod` / `Bukkit` / `Could not load '.jar'` / `plugin.yml` | Replace with matching loader and game version |
| 重复模组 (Duplicate Mods) | `Found duplicate mods` / `present in multiple files` | Keep newest version; **「停用」** or **「删除」** older copy |
| 模组之间声明不兼容 (Incompatible Mods) | `Incompatibilities between mods` / `is incompatible with` | Disable one conflicting mod |
| Mixin 冲突 (Mixin Conflict) | `MixinApplyError` / `InvalidMixinException` / `MixinTransformerError` | Update mods and loader, or disable newly added overlapping mod |
| Java 版本不对 (Wrong Java Version) | `UnsupportedClassVersionError` / `class file version` / `URLClassLoader` | **「设置 → 启动与内存」** → switch Java |
| JVM 参数不被支持 (Unsupported JVM Option) | `Unrecognized VM option` / `Could not create the Java Virtual Machine` | **「设置 → 启动与内存」** → remove invalid flag |
| 端口被占 (Port Busy) | `FAILED TO BIND TO PORT` / `Address already in use` / `BindException` | Header **「改端口」** or close conflicting program |
| 内存不够 (Out of Memory) | `OutOfMemoryError` / `Could not reserve enough space for object heap` | **「设置 → 启动与内存」** → adjust heap |
| 卡死被看门狗关掉 (Frozen / Watchdog Kill) | `A single server tick took ... seconds` / `server will forcibly shutdown` | Inspect `Server thread` stack; update lagging mod or lower view distance |
| 没同意 EULA (EULA Not Accepted) | `You need to agree to the EULA in order to run the server` | Read EULA and manually edit `eula.txt` |
| 好友进不来（模组对不上） (Client Mod Mismatch) | `Mod rejections` / `mismatched mod channel list` / `incompatible voice chat version` | Align friend's client loader, mods, and voice chat version |
| 配置文件被改坏 (Broken Config File) | `Failed loading config file` / `nightconfig.core.io.ParsingException` / `Invalid TOML` | Back up and delete or repair malformed config file |

---

## 1. Missing Prerequisite Mods (`缺少前置模组`) {#missing-deps}

- **Clue**: A required prerequisite mod is missing, or the installed version falls outside the required range.
- **Fix**:
  1. Check the missing mod IDs and the mods requesting them in the banner.
  2. Open the server's **「模组」** (Mods) tab, switch to **「添加」** (Add), search the mod ID shown in the banner, add the result to **「待装清单」** (Install List), and install it. Clicking a **「缺前置 …」** (Missing Prerequisite) tag in the installed list switches to Add and runs the same search. Mod IDs often differ from Modrinth names (`fabric_api` is Fabric API, `kotlinforforge` is Kotlin for Forge); the in-app search recognizes them, while searching the raw ID on the Modrinth website usually finds nothing.
  3. When nothing suitable is found, the page states the reason: the mod is client-only (not needed on the server, and the mod asking for it is usually client-only too), it has no build for this loader or Minecraft version, or it is not on Modrinth (download the `.jar` from CurseForge, SpigotMC, or similar and drag it into the install list). Replace mismatched versions with builds in the required range.
  4. Share newly installed server mods and prerequisites with joining friends too.

## 2. Mod Uses Client Classes on the Server (`模组在服务端用到了客户端的类`) {#client-only}

- **Clue**: `Attempted to load class ... for invalid dist DEDICATED_SERVER` or, on older Forge versions such as `1.12.2`, `Attempted to load class ... for invalid side SERVER`. Fabric mods whose entrypoints load client classes and stop startup are reported here too. The banner shows the `.jar` filename when MineDeck can identify it. In v3.5.2 and earlier, the banner title is `客户端模组放进了服务端` (Client-Only Mod on Server).
- **Cause**: A mod loaded a class that exists only on the client. It may be a mod needed on both sides whose current version is faulty or mismatched, or a client-only mod (minimap, HUD, shader menu) dropped into server `mods/`. The error alone cannot tell the two apart (MineDeck automatically ignores the harmless `PlayerEngine` server probe notice used by AI Companions). When converting a full client, MineDeck disables mods by default if older Forge must load a main class marked `@SideOnly(CLIENT)`.
- **Fix**:
  1. Stop the server and switch to a version of the mod that runs on servers: update it to a build for your core and Minecraft version, or return to one that worked.
  2. Once the mod’s download page confirms it is client-only, open **「模组」** (Mods) and click **「停用」** (Disable, renames to `.jar.disabled`). Players keep the mod on their clients.
  3. Do not simply disable mods that add blocks or items, or that other mods depend on: the matching content in your world will be lost. Back up before disabling.

## 3. Wrong Loader (`装错加载器`) {#wrong-loader}

- **Clue**: `File ... is a Fabric mod` / `for Minecraft Forge or an older version of NeoForge` / `plugin.yml not found` / `is a Bukkit or Bukkit-implementor`
- **Cause**: Mixing Fabric/Forge/NeoForge jars or putting mods into a Paper `plugins/` folder.
- **Fix**: Disable or delete the mismatched file and install the build matching your core and Minecraft version.

## 4. Duplicate Mods (`重复模组`) {#duplicate-mods}

- **Clue**: `Found duplicate mods`, `Mod ... is present in multiple files`
- **Cause**: Two copies or versions of the same mod ID remain in `mods/`.
- **Fix**: Stop the server, keep the newer version, and click **「停用」** (Disable) or **「删除」** (Delete) on the older jar.

## 5. Declared Incompatible Mods (`模组之间声明不兼容`) {#incompatible-mods}

- **Clue**: `Incompatibilities between mods`, `Found incompatible mods`, `Mod A is incompatible with B`
- **Fix**: Keep one mod and disable the other on the **「模组」** (Mods) tab.

## 6. Mixin Conflict (`Mixin 冲突`) {#mixin}

- **Clue**: `MixinApplyError`, `InvalidInjectionException`, `InvalidMixinException`, `MixinTransformerError`, `FAILED during APPLY`
- **Cause**: Two overlapping mods patch the same target class, or an outdated loader build misses a target.
- **Fix**: Update affected mods and the loader to recent builds for your Minecraft version; if unresolved, disable recently added overlapping mods one by one.

## 7. Wrong Java Version (`Java 版本不对`) {#java-version}

- **Clue**: `UnsupportedClassVersionError: ... class file version ... only recognizes class file versions up to ...`, `ClassLoaders$AppClassLoader cannot be cast to class java.net.URLClassLoader`, `Mod ... is missing a feature it requires to run`
- **Typical mapping**: `1.16.5` and older use **Java 8**; `1.18–1.20.4` use **Java 17**; `1.20.5–1.21.x` use **Java 21**; `26.1+` use **Java 25** (some mods explicitly require newer Java than vanilla).
- **Fix**: Open **「设置 → 启动与内存」** (Settings → Launch & Memory) and switch to or download the suggested Java version. If a portable runtime folder in `runtimes/` got corrupted, delete that version folder and re-download.

## 8. Unsupported JVM Option (`JVM 参数不被支持`) {#jvm-option}

- **Clue**: `Unrecognized VM option '...'` / `Unrecognized option:` + `Could not create the Java Virtual Machine`
- **Cause**: Incompatible legacy GC flags or typos in **「JVM 参数」** (JVM Arguments).
- **Fix**: Open **「设置 → 启动与内存」** (Settings → Launch & Memory) and remove the flagged JVM argument, or switch Java versions.

## 9. Port Busy (`端口被占`) {#port-in-use}

- **Clue**: `**** FAILED TO BIND TO PORT`, `Address already in use`, `java.net.BindException`, `Unable to initialize query/rcon`
- **Cause**: Leftover processes, two servers using the same port simultaneously, or another program / OS reserved range holding the port. If logs specify `Unable to initialize query` or `Unable to initialize rcon` / `RCON`, the Query or RCON port is busy rather than the player game port.
- **Fix**: Port-fix buttons sit in the **header startup-failure notice bar** rather than the banner:
  - When another MineDeck server claims the port and an available port suggestion exists, the header shows **「改为 N 并启动」** (Switch to N and Start), saving `server-port` and booting (friends must use the updated port).
  - Otherwise, click **「改端口」** (Change Port) to jump to `server-port` in **「设置 → 常用」** (or close the conflicting program).
  - For Query/RCON conflicts, update `query.port` or `rcon.port` under **「设置 → 常用」** so the player join address stays unchanged.

## 10. Out of Memory (`内存不够`) {#out-of-memory}

- **Clue**:
  - Launch failure: `Could not reserve enough space for ... object heap`, `There is insufficient memory for the Java Runtime Environment to continue`, `Invalid maximum heap size`
  - Runtime crash: `OutOfMemoryError: Java heap space` / `GC overhead limit exceeded` / `Metaspace`
- **Fix**:
  - Launch heap allocation failure: Lower Max Memory under **「设置 → 启动与内存」** (leave `1–2 GB` headroom below available RAM) or close memory-heavy programs.
  - Runtime `Java heap space`: Increase Max Memory (heavy modpacks typically need `6144–8192 MB`).
  - `Metaspace`: Remove restrictive `-XX:MaxMetaspaceSize` flags from **「JVM 参数」** (JVM Arguments) and raise total memory slightly.

## 11. Frozen / Watchdog Shutdown (`卡死被看门狗关掉`) {#watchdog}

- **Clue**: `A single server tick took ... seconds (should be max 0.05)`, `Considering it to be crashed, server will forcibly shutdown`; on Paper and Spigot, `The server has stopped responding!`
- **Cause**: A single server tick exceeded the watchdog timeout (default `60000` ms).
- **Fix**:
  - Inspect the `Server thread` stack trace in `crash-reports/` to locate the lagging mod and update or disable it.
  - Lower `view-distance` and `simulation-distance` under **「设置 → 常用」** (Settings → Common).
  - Only when needed for troubleshooting, set `max-tick-time` to `-1` to disable watchdog kills (hung servers will no longer forcibly shut down or trigger crash auto-restart).

## 12. EULA Not Accepted (`没同意 EULA`) {#eula}

- **Clue**: `You need to agree to the EULA in order to run the server`
- **Fix**: Read the official Mojang EULA (`https://aka.ms/MinecraftEULA`), then manually edit `eula.txt` inside the server folder from `eula=false` to `eula=true` and restart. The AI Assistant and MCP never accept the EULA on your behalf.

## 13. Client Mod Mismatch (`好友进不来（模组对不上）`) {#client-mismatch}

- **Severity**: Warning (yellow; server continues running while mismatched clients disconnect on join).
- **Clue**: `Channel of mod ... failed to connect`, `You are trying to connect to a server that is running Forge/NeoForge, but you are not`, `has incompatible voice chat version`, `Mod rejections`, `mismatched mod channel list`
- **Fix**:
  - Ensure friends launch the matching loader and identical mod versions as the server.
  - For `Simple Voice Chat` (`voicechat`), align protocol versions between client and server; if AI Companions are enabled, all players, including the host, need the matching Companion Mod jar on their clients.

## 14. Broken Config File (`配置文件被改坏`) {#broken-config}

- **Clue**: `Failed loading config file ...`, `nightconfig.core.io.ParsingException`, `Invalid TOML`
- **Cause**: Syntax mistakes (missing quote, bracket, or `=`) in `.toml` / `.json` files inside `config/` or `serverconfig/`.
- **Fix**: Stop the server, back up the broken file, delete it so defaults regenerate on boot, or fix the syntax error line indicated in the log.
