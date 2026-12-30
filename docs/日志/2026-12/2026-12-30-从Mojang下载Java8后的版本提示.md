# 从 Mojang 下载 Java 8 后的版本提示

日期为 2026-12-30（东京时间）。接 `2026-12-30-合入线十二的Java8识别`。

## 要做什么

> Java 8 从 Mojang 的清单装上时，在安装日志里写一行。
>
> 只对 Java 8 提示「较旧」。

其余要求概述如下。由 Gemini Neon 对照源码撰写简体中文和五种外语。检查消息编号、译文与词包，验证不同来源和大版本的日志，并另开 PR 交审。

## 做了什么

- 从包含 #245 的 `main`（`3d0c7a9a`）创建 `l12/java8-notice`。代码提交为 `00a5ccb5`，[#268](https://github.com/Trasperioooooon/MineDeck/pull/268) 已开放，目标分支为 `main`。
- `fetchRuntime` 仅在 Adoptium 未能安装、Mojang 文件下载成功且大版本为 8 时，通过 `logf` 记录一次 `runtime.mojangOldJava8`。原文为「本次下载的 Mojang 官方运行时是较旧的 Java 8 版本，后续不会自动更新」。`runtime.official` 已显示具体版本。重新下载仍可能使用同一来源，提示中没有承诺能换成新版。
- 提示写在 `fetchMojang` 返回成功之后，早于 `Ensure` 的安装收尾或重新下载时的启动检查与替换。来源选择、文件校验和更新逻辑不变。
- 在 `i18n/安装与下载.csv` 增加一行并重新生成五个 `install.js` 词包。未修改现状与待办。

## 谁做的

- Codex 执行会话负责实现、用例和验证。模型为 GPT-6，思考档未确认。
- Codex 子代理只读核对测试方案和改动，未写文件。模型继承执行会话，思考档未确认。
- agy 请求 Gemini Neon xhigh，执行记录为 `gemini-4-neon-xhigh`。依据运行时下载、重新下载、Java 设置页源码和相邻日志撰写六语文案。对照 Go 代码、译文表和各语言词包逐字核对，保留原稿。

## 验证了什么

- 在 macOS arm64、Go 1.27.4 上运行 `TestEnsureJava8Notice`。用模拟平台和离线 HTTP 响应调用 `Ensure`，检查任务快照中的原文、消息编号、顺序和次数。Adoptium 返回 404 后，Mojang 的 Windows x64 和 Linux x64 Java 8 各提示一次。Adoptium Java 8 成功、Mojang Java 17 成功、Mojang Java 8 文件下载失败均不提示。
- 反向验证分两次。未加入提示时，`MojangWindows8` 和 `MojangLinux8` 均报「版本较旧提示 0 条，期望 1 条」。用 Go 的 `-overlay` 参数临时替换源文件，仅移除 `major == 8` 判断时，`Mojang17` 报「版本较旧提示 1 条，期望 0 条」。保留判断时五项全部通过。
- `go test -count=1 -v ./internal/java ./tools/i18n-check`、`go run ./tools/i18n-check`、`go vet ./...`、`go build ./...` 和 `go test ./...` 均通过。词包总计增加 751 B，首屏最大值仍为 23,471 B。Windows 和 Linux amd64 的 Java 包测试程序交叉编译成功。
- 在 Mac 上用仓库外的验证程序，通过 Go `-overlay` 指定目标平台，用本地 HTTP 503 模拟 Adoptium 故障。每次在全新目录调用 `Ensure` 从 Mojang 官方清单下载真实文件，核对安装状态、可执行文件和日志。Windows x64 `8u51-cacert462b08`、Linux x64 `8u202` 各提示一次，Linux x64 `17.0.21.1-1` 不提示。Windows 首次达到验证程序的五分钟时限，未出现提示，延长验证时限后在新目录重试成功。
- 在 `tools/ui-dev` 运行 `node tests/run.js`，脚本单测 16/16，Chromium 界面用例 1,242/1,242。额外在仿真任务页检查六种语言，360 像素深色和 1280 像素浅色共 12 组均与原稿一致，日志没有横向溢出。

## 没做完或没验证的

- macOS 不自动下载 Java 8。未在 Windows 或 Linux 真机上运行 Java 或开服。Windows 目录联接专用用例 `TestRemovePortableRefusesJunctionAndNestedJunction` 在 Mac 上跳过。
- 五种外语未经母语审校。`tools/fonts/build_fonts.py --check` 在基线和分支上都报告 `NotoSansSC-gb2312.woff2` 不一致。两次输出相同，扫描字符集均为 8,169 个码位，差集为空。未修改字体。

## 留给下一位的

- 提示按来源和大版本判断。若 Mojang 更新 Java 8 清单，需复核提示是否仍适用。
- PR 保持开放，交主会话审查。
