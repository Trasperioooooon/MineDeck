# 2026-12-13 Linux 线阶段二（PR #41）合入新阶段一与 main

## 要做什么

作者在 2026-12-13 交接推进指令中要求（以下为关键原话摘录，涉及本机工作树目录的绝对路径已按公开仓库规矩替换为泛指说明）：

> 然后把 `origin/main` 合进 `linux/stage1-boot`，再把新的阶段一合进 `linux/stage2-secret`（12-13 试合过，都没有冲突）。用合并，不要变基、不要强推。每合一步在本机和 Linux 测试机上跑相关的测试，推上去等检查过。
>
> #40、#41 的头已经不是你上次推的那个：Codex 照评审改了几条小的，Claude 复审后推的，两个 PR 的检查全过。这两个你不用再改代码，除非下面第三节第 1 步合 main 时出了问题。

## 做了什么

在阶段一（`linux/stage1-boot`）完成合入 `origin/main` 并补上合并日志（`8ed56360`）后，将其合入阶段二分支 `linux/stage2-secret`（原头 `fa24db87`），生成合并提交 `e03fc60b`。Git 自动合并了 `docs/设计与参考/API.md`、`internal/assistant/fileread.go`、`internal/assistant/fileread_test.go`、`internal/assistant/prompt.go`、`internal/ops/catalog/catalog_test.go`、`internal/tunnel/tunnel.go` 与 `internal/tunnel/tunnel_test.go`，没有报文本冲突；人工逐处复读了 `fileread.go`（主密钥黑名单与主线新增的 `forwarding.secret` 前缀并存，没有重复键）、`prompt.go`（`fileReadPlatformAllowed()` 判断完好）与 `tunnel.go`。

随后在 Linux 测试机和云端 `go-linux` 检查上发现一处主线与阶段二的语义交叉问题：主线 PR #54 新增的 `internal/assistant/fileread_test.go` 用例 `TestFileReadForwardingSecret` 写的时候 Linux 上还没有关掉 `file_read` 工具，期望四次 `file_read` 调用分别返回 `secret` 或 `done`；而阶段二已在 `fa24db87` 中提前关掉了 Linux 上的 `file_read` 工具（调用一律直接拒绝并返回「Linux 服务端模式已禁用读取主机其它文件的 file_read 工具。」），同文件原有的其余用例均已按 `runtime.GOOS == "linux"` 分开期望，只有主线后加的这一条没带这个分支。为此追加提交 `5ea5cb91`，在 `TestFileReadForwardingSecret` 中先在全平台核对请求体不泄露三段转发密钥原文，再在 Linux 上调用现有的 `checkLinuxFileReadDisabled` 并确认 `velocity.toml` 内容同样未发给模型，Windows 与 macOS 上的断言保持一字不改。`TestFileReadPathExpansionAndSecretDenylist` 中对 `forwarding.secret` 各变体的 `isSecretPath` 名单断言仍在全平台照常运行。

`docs/现状.md` 与 `docs/待办.md` 随新阶段一带入主线 12-13 的版本，未在本分支追加阶段二专属改写。

## 谁做的

全部核查、合并、测试适配、双平台全量验证与本日志编写均由 Antigravity 主会话（Coordinator 兼 Verifier）独立完成；请求的模型为 Gemini 4 Carbon（High），实际运行的模型为 Gemini 4 Carbon（High）。本步未委派子代理或编码工作节点。

## 验证了什么

在 Windows 开发机上，对阶段二合并后的代码执行本机 `go vet ./...` 及 `GOOS=linux`、`GOOS=darwin` 的交叉 `go vet ./...`、`go build ./...`，均无告警通过；运行 `node tools/ui-dev/suites.js --base=origin/main --list`，确认相对 `origin/main` 的 122 个改动文件未碰界面或界面测试，三套界面测试均无需运行。Windows 全量 `go test -count=1 ./...` 第一次运行时 52 个含测试的包中 51 个通过，仅 `internal/inst` 的 `TestImportServerArchiveVersionFromLog` 因当时机器负载较高、假 `java -version` 超过 5 秒触发回退联网而被测试外网守卫拦下（`docs/待办.md` 已记录的已知忙时现象）；紧接着单独重跑 `internal/inst` 耗时 `38.155s` 通过，随后整仓重跑一遍不间断的全量 `go test -count=1 ./...`，52 个含测试的包在 2 分 14 秒内一次全部通过。修改 `fileread_test.go` 后又在 Windows 上重跑 `go vet ./...`、交叉 `GOOS=linux go vet ./internal/assistant` 与 `go test -count=1 ./internal/assistant`，耗时 `3.646s` 通过。

在 Linux 测试机（Ubuntu x86_64，普通用户，Go 1.27.1）上：
1. 在 `e03fc60b` 上运行 `TestWorldUploadPausedClientIsClosed` 连跑 60 遍（`go test -count=60 ./internal/web -run "^TestWorldUploadPausedClientIsClosed$"`），耗时 `171.734s` 全部通过（0 次失败）；`go test -v -count=1 ./internal/secret` 全部主密钥权限、符号链接、FIFO、并发多进程与跨平台密文用例均通过。
2. 推送 `5ea5cb91` 后从 GitHub 拉取最新头（核对提交号 `5ea5cb91c1849b61c166a856a81df743890e12cc`），运行 `go vet ./...`、`go build ./...`、`go test -v -count=1 ./internal/assistant -run "^TestFileReadForwardingSecret$"` 及全量 `go test -count=1 ./...`。关键原样输出如下：

```text
5ea5cb91c1849b61c166a856a81df743890e12cc
=== RUN   TestFileReadForwardingSecret
--- PASS: TestFileReadForwardingSecret (0.02s)
PASS
ok  	minedeck/internal/assistant	0.032s
```

全量测试 51 个含测试的包全部 `ok`（0 失败），其中 `minedeck/internal/assistant` 为 `2.605s`、`minedeck/internal/web` 为 `16.137s`、`minedeck/internal/tunnel` 为 `4.718s`、`minedeck/internal/inst` 为 `18.854s`。验证完毕后已清理测试机 `/tmp` 下的临时克隆目录并确认无残留测试进程。反向验证方面，未加 Linux 期望分支前 `TestFileReadForwardingSecret` 在 Linux 测试机与云端 `go-linux` 上均确定性失败，而 `checkLinuxFileReadDisabled` 本身要求分派层直接拒绝全部 `file_read` 调用，若 Linux 上重新放开该工具会立即失败。

## 没做完或没验证的

本步未重新手动启动 Linux 真程序录入假凭据走查（上一轮 `fa24db87` 已验过，本步未改动 `internal/secret` 产品代码）；macOS 与 `linux/arm64` 仅通过交叉检查与云端 `go-macos` 验证；`docs/现状.md` 和 `docs/待办.md` 留待合并时统一整理。

## 留给下一位的

阶段一（PR #40）与阶段二（PR #41）均已合入最新的 `origin/main`。接下来：
- PR #43（`linux/remote-access-auth`）搬到新的阶段一、阶段二上时，注意本分支（#41）已包含 `fileReadPlatformAllowed` 及其五处调用、`testForceLinuxDisableFileRead` 和 `"secret.key": true` 黑名单项，#43 自己那一份应删掉并以 #41 为准，避免重复键和重复定义。
- PR #42（`linux/stage5-service-update`）在动手照评审整改前，也先把新的 `linux/stage2-secret` 合进去。
- 主线 `14037cd9` 新增的 `internal/ops/catalog/voice_test.go` 中 `TestVoiceAskNowFalseWhenVoiceGoesThroughAnotherProvider` 仍写着 `runtime.GOOS != "windows"` 跳过，未在本步顺手放开，后续收尾时可按 `catalog_test.go` 的写法在 Linux 上一并放开。
