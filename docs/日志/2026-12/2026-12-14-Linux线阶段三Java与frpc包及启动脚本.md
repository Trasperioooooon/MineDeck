# 2026-12-14 Linux 线阶段三（便携 Java 与 frpc 包、`unix_args.txt`、`run.sh`）

## 要做什么

按作者 2026-12-13 开场指令第 4 步、2026-12-13 放开阶段三指令以及 `docs/归档/计划/2026-12-07-Linux无界面版-摸底.md` 第五节阶段三路线图，在 `linux/stage2-secret` 之上新开分支与 PR，补齐 Linux 便携 Java `.tar.gz` 自动下载与安全解压、Linux `frpc` 自动下载放开、Forge / NeoForge `unix_args.txt` 识别与跨系统兼容切换，以及 Linux `run.sh` 启动脚本生成。作者原话摘录如下：

> **阶段三**（Java 和 frpc 的 Linux 包、`unix_args.txt`、`run.sh`）：现在放开，照计划书做，开新分支、新 PR，叠在阶段二上。
>
> 阶段三放开
>
> 继续推进第三步好了，最后一起看

## 做了什么

基于已合入 `main` 的最新 `linux/stage2-secret`（`a8d4c6b0`）新建分支 `linux/stage3-runtime`（未变基、未强推），共推进六笔功能与修复提交（`638d43c8`、`24085cb1`、合流 `cd10dae3`、验证修复 `687fb6bc`、`7bea642b`、`dd16d9c2`）：

1. **放开 Linux `amd64` / `arm64` 便携 Java `.tar.gz` 自动下载与三源适配（`internal/java/scan_linux.go`、`java.go`、`check.go`）**：
   - `scan_linux.go` 将 `autoInstallOK` 对 `amd64` 与 `arm64` 默认放开，其余架构保持关闭并继续给出 `apt`、`dnf`、`pacman` 包管理器安装与重新扫描提示。
   - `java.go` 引入 `javaPlatform`（与 `internal/tunnel` 的 `frpcPlatform` 同路数），保持 Windows 下载 `.zip` 行为与现有 Windows mock 单测一字不变，同时为 `linux/amd64`（Adoptium / 清华 TUNA `os=linux, architecture=x64`）和 `linux/arm64`（`os=linux, architecture=aarch64`）接入 `.tar.gz` 包名校验、版本号排序（剥离 `.tar.gz`/`.tgz`/`.zip` 后按版本段与构建号比较）及 Adoptium 官方 API SHA-256 校验。
   - Mojang 官方运行时源（`mojangRuntimeAll`）按线上真实清单键映射：`windows/amd64` 仍取 `"windows-x64"`，`linux/amd64` 取 `"linux"`（含 Java 8/16/17/21/25），`linux/arm64` 因上游无此架构条目直接返回明确中文错误、绝不回退误下 x86_64 二进制；逐文件下载支持 `"directory"`、`"file"`（含 `"executable": true` 及 `bin/java`、`jspawnhelper` 补 `0755` 权限）与 `"link"` 三类条目，在触碰目标目录前校验规范路径唯一性、非目录父路径冲突与相对符号链接图安全，落盘前先清空上次残留目录并注册失败整目录回滚。
   - `check.go` 将 Linux 下的缓存键 `checkKey` 改为区分大小写（对齐 `seenKey`），为 `missingFileRe` 补齐 `libjvm.so`、`libjava.so`、`jspawnhelper` 等 Linux 核心文件缺失识别，并将 `extractMissingRel` 改为按 ASCII 小写定位 `/bin/`、`/lib/` 锚点后保留原始路径分隔符切片、无锚点时按 `path.Base` 取文件名，保证 Windows、Linux、macOS 三端提示一致。

2. **两遍流式 `.tar.gz` 安全解压器 `extractTarGzCtx`（`internal/java/extract_tar.go`）**：
   - 对齐 `extractZipCtx` 的 `diskguard` 磁盘写入租约、排队提示、取消响应与中途失败整目录 `os.RemoveAll` 回滚（绝不留下半截 `bin/java`）。
   - 第一遍流式预检条目数上限（5 万）、单文件上限（1 GiB）、总解压上限（2 GiB）及 gzip 流上限防解压炸弹；仅放行普通目录、普通文件、符号链接与硬链接四类条目，直接拒绝字符设备、块设备、FIFO 等特殊条目，拒绝空路径、控制字符、反斜杠、绝对路径、`..` 路径段以及非目录重复路径，并自动识别和剥离统一顶层目录（兼容 `./` 前缀）。
   - 第二遍先创建经逐级 `Lstat` 校验的真实目录与普通文件（按 tar 头执行位及 `bin/java`、`jspawnhelper` 显式 `Chmod(0o755)` 绕过进程 `umask`，其余 `0o644`），最后创建内部相对软链与指向普通文件的硬链。
   - 针对多跳软链串联逃逸与 `RedownloadPortable` 临时目录改名折返逃逸，与 `fromMojangTo` 共用按 POSIX VFS 逐分量模拟的符号链接图校验 `validateSymlinkGraph`（深度栈一旦为空遇到 `..` 立即拒绝，逐跳展开目标并限 40 跳防循环，禁止软链充当父目录，悬空软链各前缀分量同样不得出界），并在软链落盘后执行磁盘侧 `verifyExtractedSymlinksOnDisk`（`WalkDir` + `Readlink` + `validateSymlinkGraph` + `EvalSymlinks`）兜底复核。

3. **放开 Linux `frpc` 自动下载并核准 OpenFrp 包内文件名（`internal/tunnel/frpcplat.go`、`providers.go`、`internal/web/routes_test.go`）**：
   - `frpcplat.go` 将 `frpcDownloadable` 放开为 `runtime.GOOS == "windows" || runtime.GOOS == "linux"`（macOS 仍保持关闭），更新 `errFrpcNotWindows` 说明；`routes_test.go` 在 Linux 上将樱花隧道离线启动预期收紧回 `"没能向樱花穿透查到 frpc 的版本和下载地址"`，同时保留 macOS 门禁预期。
   - 经核对 OpenFrp 线上真实 Linux 双架构包（`frpc_linux_amd64.tar.gz` 内为 `frpc_linux_amd64`，`frpc_linux_arm64.tar.gz` 内为 `frpc_linux_arm64`），更新 `providers.go` 的 `openfrpManual` 在 `linux/amd64` 与 `linux/arm64` 下直接提示 `frpcPlat.installName()`，并补齐双架构 ELF 校验与三家渠道下载解压单测。

4. **Forge / NeoForge `unix_args.txt` 识别、同版本去重与跨系统兼容切换（`internal/inst/`、`internal/modpack/format.go`）**：
   - 新建与重装定位（`locateLaunchTargetForOS`）、接管扫描（`scanArgsTargetsForOS`）以及现成服务端压缩包识别（`modpack/format.go` 的 `reArgsFile` 与 `serverCandsForOS`）统一同时识别 `unix_args.txt` 与 `win_args.txt`：同一 `libraries/net/<loader>/<ver>` 目录下两份并存时去重为单条候选，非 Windows 首选 `unix_args.txt`、Windows 首选 `win_args.txt`，仅单文件存在时自动兜底回退（兼容既有合成单测与单系统打包目录），消除摸底报告中 Forge 1.20.1 在 Linux 上误传 `win_args.txt`（`;` 分隔符）导致开不了服的头号硬伤。
   - 新增 `resolveArgsRelForOS` 与 `sameLaunchTarget`：从 Windows 交接包或目录迁到 Linux（或反向迁回 Windows）时，开服参数构造 `launchArgs`、启动目标文件检查 `launchFileInDir`、接管旧记录匹配、重装核心比对（含 `reinstall.go` 中 `argsLibRe` 补排除 `:` 分隔符）及服务端包导入均能自动识别姊妹参数文件并切换到当前系统存在的那一份。
   - 接管脚本扫描 `scanScriptsForOS` 与服务端压缩包脚本 JVM 参数提取 `importScriptsForOS` / `packScriptJVMForOS` 同步对齐：Windows 优先 `.bat`（无有效 Java 启动行回退 `.sh`），非 Windows 优先 `.sh`（无有效 Java 启动行回退 `.bat`），且跳过 MineDeck 自产的 `run.bat` 与 `run.sh`。

5. **Linux `run.sh` 启动脚本生成、防注入、接管备份与控制文件闭环（`internal/inst/`、`internal/transfer/export.go`、`internal/ops/catalog/`）**：
   - 保留 `writeRunBat`、`batQuoteArg`、`batEscapeTitle` 在 Windows 与 macOS 上一字不变；新增 `writeRunScript` 在 `runtime.GOOS == "linux"` 时调用 `writeRunSh` 经 `atomicfile.WriteProtected` 原子写出纯 LF、`0o755` 权限的 POSIX `sh` 脚本（`#!/usr/bin/env sh`、`# MineDeck 生成 — <去控制字符实例名>`、`cd "$(dirname "$0")" || exit 1`、`exec '...'`），`args:` 目标同步维护 `user_jvm_args.txt`。实例名经 `batNoControl` 清洗防止换行跳出 `#` 注释行，所有执行路径与 JVM 参数经 `shQuoteArg` 单引号安全包裹转义。
   - `internal/inst/control.go` 的 `controlRoot`、`listinfo.go` 的 `MineDeckFiles`、`adopt.go` 的 `backupAdoptedScripts`（Linux 接管时将非自产 `run.sh` 备份为 `run.before-minedeck.sh`，不动原有的 `run.bat`）以及 `internal/transfer/export.go` 的 `regenerable` 全部纳入 `run.sh` 与 `run.before-minedeck.sh`，并同步适配 `internal/inst`、`internal/transfer`、`internal/ops/catalog` 的跨平台脚本文件名单测断言。

6. **留给作者另找别家模型复审的敏感改动清单**：
   - `internal/java/extract_tar.go` 与 `internal/java/java.go`（`fromMojangTo`）：`.tar.gz` 与 Mojang 清单的路径校验、多跳与父目录折返符号链接图校验（`validateSymlinkGraph` / `verifyExtractedSymlinksOnDisk`）、硬链接目标校验、解压大小上限、可执行位 `0o755` 设置及失败整目录回滚。
   - `internal/inst/install.go`（`writeRunSh`、`shQuoteArg`、`resolveArgsRelForOS`）：POSIX `sh` 注释换行防护、单引号参数转义与跨系统参数文件切换。
   - `internal/inst/control.go`、`internal/inst/adopt.go`、`internal/transfer/export.go`：`run.sh` 与 `run.before-minedeck.sh` 控制文件拦截与接管脚本备份恢复。

## 谁做的

全程在 Google Antigravity 的 `/swarm` 模式下完成：

- **Coordinator（协调者，创建隔离工作树、合流两路分支、亲自通读解压与脚本转义代码、跑双平台全量 Go 测试、执行 Linux 测试机便携 Java 17 + Forge 1.20.1 + `run.sh` + `frpc` 真机端到端实测并编写本日志）**：请求模型 Gemini 4 Carbon (High)，实际运行模型 Gemini 4 Carbon (High)。
- **Worker `s3-java-frpc`（首轮实现 `internal/java` 便携 Java `.tar.gz` 三源下载解压、`internal/tunnel` Linux `frpc` 放开与 `routes_test.go` 收紧，提交 `638d43c8`）**：请求模型 Gemini 4 Hydrogen (XHigh)，实际运行模型 Gemini 4 Hydrogen (XHigh)。
- **Worker `s3-inst-args`（首轮实现 `unix_args.txt` 识别切换、`writeRunSh` / `shQuoteArg`、控制文件与接管备份及单测，提交 `24085cb1`）**：请求模型 Gemini 4 Hydrogen (XHigh)，实际运行模型 Gemini 4 Hydrogen (XHigh)。
- **Verifier `s3-verifier`（三轮只读逐行审查、Linux 真机对抗复现与 9 项 Go `-overlay` 反向突变验证，抓出多跳软链逃逸与 `.java-N-redownload` 父目录折返逃逸、Mojang 清单重复键与旧残留、tar 同名乱序覆盖、`extractMissingRel` 跨平台分隔符及 `import_server_jvm.go` Linux 脚本优先级共 6 项问题）**：请求模型 Gemini 4 Carbon (High)，实际运行模型 Gemini 4 Carbon (High)。
- **Fixer `s3-fixer`（按验证证据实现 `validateSymlinkGraph` / `verifyExtractedSymlinksOnDisk`、Mojang 清理与唯一键、tar 重复路径拦截、`extractMissingRel` 原始分隔符切片及 `importScriptsForOS` 对齐，提交 `687fb6bc`、`7bea642b`）**：请求模型 Gemini 4 Neon (XHigh)，实际运行模型 Gemini 4 Neon (XHigh)。
- **Fixer `s3-catalog-fixer`（对齐 `internal/ops/catalog` 两处跨平台测试在 Linux 下的 `run.sh` / `run.before-minedeck.sh` 断言，提交 `dd16d9c2`）**：请求模型 Gemini 4 Neon (XHigh)，实际运行模型 Gemini 4 Neon (XHigh)。

## 验证了什么

1. **9 项 Go `-overlay` 无损反向验证与对抗单测**：
   - 在系统临时目录下对 9 处核心逻辑做突变（关闭 `validateSymlinkGraph` 多跳展开、放行 tar 重复非目录条目覆盖、`linux/arm64` Mojang 回退 `"linux"`、`openfrpManual` 退回旧逻辑、`writeRunSh` 撤掉实例名控制字符清洗、`shQuoteArg` 撤掉单引号转义、关闭 `resolveArgsRelForOS` 跨系统切换、关闭 `serverCandsForOS` 同版本目录去重、关闭 `importScriptsForOS` 非 Windows `.sh` 优先级），9/9 全部按预期被对应单测断言以退出码 `1` 拦截。
   - Linux 测试机实跑 `TestRunShExecutesProbeWithMetachars`：在 `/bin/sh run.sh` 与 `./run.sh` 直接执行两种方式下，实例名含 `\r\ntouch ...` 及 `JavaPath`、`ExtraJVM` 含单双引号、`$()`、反引号、`$PATH`、`${IFS}`、通配符 `*?[]~`、分号、管道、重定向、反斜杠与前导 `-` 等全部参数 100% 字面原样送达探针进程 `os.Args`，零注入文件产生。

2. **四平台交叉编译、界面影响判定与双端全量 Go 测试**：
   - `windows/amd64`、`linux/amd64`、`linux/arm64`、`darwin/arm64` 四目标 `go vet ./...` 与 `go build ./cmd/minedeck` 全部通过；`node tools/ui-dev/suites.js --base=linux/stage2-secret --list` 输出「这批改动没有碰界面和界面测试的文件，三套都不用跑」。
   - Windows 本机全量 `go test -count=1 ./...`（及 `dd16d9c2` 补跑 `./internal/ops/catalog/...`）：52 个含测试的包全部 `ok`（0 失败，耗时 189 秒）。
   - Linux 测试机（Ubuntu 26.04 x86_64，Go 1.27.1）全量 `go test -count=1 ./...`：51 个含测试的包全部 `ok`（0 失败，耗时 82 秒）。

3. **Linux 测试机端到端真机演练（便携 Java 17 `.tar.gz` + 真实 Forge 1.20.1 建服开服 + `./run.sh` 直跑 + `frpc` `.tar.gz` 下载）**：
   - 在测试机临时隔离数据目录启动 `minedeck -nogui`，依次调用真实接口下载便携 Java 17 `.tar.gz`、查询并创建 Forge 1.20.1（`47.4.29`）服务器、切换至刚下载的便携 Java 17 启动服务器并正常关服、从 `/tmp` 直接运行生成的 `run.sh` 开服并输入 `stop` 正常退出、创建指向本机闭口端口的自定义 `frps` 隧道触发 `frp_0.61.1_linux_amd64.tar.gz` 自动下载校验与解压，关键原样输出如下：

```text
=== STEP 1: PORTABLE JAVA 17 .TAR.GZ DOWNLOAD ===
  [java-task] 需要 Java 17，开始下载便携式运行时（不影响系统环境）
  [java-task] 从 Adoptium 官方源下载 OpenJDK17U-jre_x64_linux_hotspot_17.0.21.1_2.tar.gz
  [java-task] 正在检查 Java 17 是否可以正常启动…
  [java-task] Java 17 已就绪：/tmp/md-s3-e2e/data/runtimes/java-17/bin/java
PORTABLE_JAVA_MODE=0o755 HELPER_MODE=0o755
PORTABLE_JAVA_VERSION_LINE1= openjdk version "17.0.21.1" 2026-11-17
API_JAVA_CHECK= {"ok": true, "major": 17}
=== STEP 2: FORGE 1.20.1 SERVER CREATION ===
FORGE_1_20_1_BUILD=47.4.29
  [forge-create-tail] [安装器] The server installed successfully
  [forge-create-tail] 启动目标: args:libraries/net/minecraftforge/forge/1.20.1-47.4.29/unix_args.txt
  [forge-create-tail] 服务器创建完成 ✔
INSTANCE_JSON core=forge mc=1.20.1 build=47.4.29 launchTarget=args:libraries/net/minecraftforge/forge/1.20.1-47.4.29/unix_args.txt javaPath=/tmp/md-s3-e2e/data/runtimes/java-17/bin/java
RUN_SH_MODE=0o755 LINES=4
  [run.sh:1] #!/usr/bin/env sh
  [run.sh:2] # MineDeck 生成 — s3forge1201
  [run.sh:3] cd "$(dirname "$0")" || exit 1
  [run.sh:4] exec '/tmp/md-s3-e2e/data/runtimes/java-17/bin/java' '-Xms1024M' '-Xmx2048M' '-Dfile.encoding=UTF-8' '-Dstdout.encoding=UTF-8' '-Dstderr.encoding=UTF-8' '-XX:-OmitStackTraceInFastThrow' '@libraries/net/minecraftforge/forge/1.20.1-47.4.29/unix_args.txt' 'nogui'
USER_JVM_ARGS= # MineDeck 生成 | -Xms1024M | -Xmx2048M
=== STEP 3: BOOT FORGE 1.20.1 VIA MINEDECK ===
MINEDECK_FORGE_RUNNING after 186s pid_status=running
  [latest.log] [14Dec2026 05:31:07.078] [main/INFO] [cpw.mods.modlauncher.Launcher/MODLAUNCHER]: ModLauncher running: args [--launchTarget, forgeserver, --fml.forgeVersion, 47.4.29, --fml.mcVersion, 1.20.1, --fml.forgeGroup, net.minecraftforge, --fml.mcpVersion, 20230612.114412, nogui]
  [latest.log] [14Dec2026 05:34:06.486] [Server thread/INFO] [net.minecraft.server.dedicated.DedicatedServer/]: Done (149.233s)! For help, type "help"
MINEDECK_FORGE_STOPPED cleanly in 11s
=== STEP 4: DIRECT EXECUTION OF ./run.sh ===
  [direct-run.sh] [05:35:31] [Server thread/INFO] [minecraft/DedicatedServer]: Done (33.358s)! For help, type "help"
DIRECT_RUN_SH saw_done=True exit_code=0
=== STEP 5: LINUX FRPC .TAR.GZ DOWNLOAD ===
FRPC_EXTRACTED rel=runtimes/frpc/custom/frpc mode=0o755 ver=0.61.1
=== STEP 6: SHUTDOWN ===
MINEDECK_EXIT_CODE=0
ALL_STAGE3_LINUX_E2E_CHECKS_PASSED
CLEANUP_VERIFIED left_tmp_dirs=0 left_procs=0
```

## 没做完或没验证的

- Linux 测试机不在中国大陆，无法实测中国大陆网络下清华 TUNA 镜像、BMCLAPI 与 GitHub 国内加速镜像的真实连通率与切换速度（清华 TUNA 与 Mojang 清单的官方哈希核验与回退链路已在本地 `httptest` 单测中完整验证，大陆实网表现记为未验证）。
- 按测试机不放真实账号凭据的规矩，OpenFrp 与樱花穿透在 Linux 上仅通过本地 `httptest` 单测与线上公开包结构核对验证了下载、ELF 校验与启动命令行拼接，需真实账号令牌连通远端节点的流程留给作者实测。
- `linux/arm64` 与 `darwin/arm64` 已完成交叉编译及平台参数表驱动单测，未在物理 ARM64 Linux 与 macOS 机器上实跑二进制。
- `docs/现状.md` 与 `docs/待办.md` 按作者开场规矩不在功能分支修改，留待各阶段 PR 合并时统一整理。

## 留给下一位的

- 本分支 `linux/stage3-runtime` 直接叠在 `linux/stage2-secret`（`a8d4c6b0`）上，与同叠在阶段二上的 PR #42（`linux/stage5-service-update`）和 PR #43（`linux/remote-access-auth`）并行独立；唯一共碰的一处是 `internal/web/routes_test.go` 第 196-203 行（PR #42 收紧 `updateApplyErr`，本分支收紧 Linux 的 `tunnelStartErr`），两处相邻互不排斥，合并时把两条收紧同时保留即可。
- 界面层仍有一些写着 `java.exe`、`run.bat` 或 Windows 路径示例的文案与桌面端入口（如打开文件夹、托盘与安全中心提示等），按路线图属于阶段六（文案和界面整理），本分支未触碰任何前端文件。
