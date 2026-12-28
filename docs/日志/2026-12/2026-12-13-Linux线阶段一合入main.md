# 2026-12-13 Linux 线阶段一（PR #40）合入 main

## 要做什么

作者在 2026-12-13 交接推进指令中要求（以下为关键原话摘录，其中涉及本机工作树目录的绝对路径已按公开仓库规矩替换为泛指说明）：

> 对齐本地。每棵工作树先 `git fetch origin`、`git status`，确认和 GitHub 上的头一致、没有没提交的东西；有就先停下告诉作者，不要丢弃。然后把 `origin/main` 合进 `linux/stage1-boot`，再把新的阶段一合进 `linux/stage2-secret`（12-13 试合过，都没有冲突）。用合并，不要变基、不要强推。每合一步在本机和 Linux 测试机上跑相关的测试，推上去等检查过。

其余要求概括：Windows 上的行为一处都不能变，每一步在 Windows 上跑过全量 `go test ./...`，碰了界面文件则按 `tools/ui-dev/suites.js` 挑选界面测试；`docs/现状.md` 和 `docs/待办.md` 在分支上先不单独改写，留到合并时统一整理；每完成一步在对应分支新增一份日志。

## 做了什么

先对本地全部工作树执行 `git fetch origin` 与 `git status -sb` 核查，确认各工作树均无未提交改动，阶段一分支 `linux/stage1-boot` 与远端 `fe6d2a8f` 一致，阶段二分支 `linux/stage2-secret` 与远端 `fa24db87` 一致。

随后在 `linux/stage1-boot`（PR #40）上合入最新的 `origin/main`（`a3acb68b`，含 PR #54 合并提交 `f74441f8`、语音隧道收尾 `4e6f23a1` 及 12-13 的现状更新），生成合并提交 `6e9db372`。合并过程中 `cmd/minedeck/main.go`、`docs/设计与参考/API.md`、`internal/inst/proc.go` 自动合并无误（人工逐处通读确认语义不冲突）；`internal/tunnel/tunnel.go` 的 `(*Manager).Stop` 出现一处文本冲突，原因是阶段一把 `rs.cmd.Process.Kill()` 换成了按进程组强杀的 `procutil.KillProcess(rs.cmd.Process)`，而主线 `4e6f23a1` 在 `Kill()` 后面新增了等待 `m.running[id]` 登记撤掉的 `stopWait` 轮询。解决冲突时同时保留 `procutil.KillProcess(rs.cmd.Process)` 与其后的 `stopWait` 轮询等待。`docs/现状.md` 与 `docs/待办.md` 原样带入 `origin/main` 上的最新内容，未在本分支追加阶段一专属改动。

## 谁做的

全部核查、合并冲突处理、双平台测试验证与本日志编写均由 Antigravity 主会话（Coordinator 兼 Verifier）独立完成；请求的模型为 Gemini 4 Carbon（High），实际运行的模型为 Gemini 4 Carbon（High）。本步未委派子代理或编码工作节点。

## 验证了什么

在 Windows 开发机上，先对合并后的 `6e9db372` 运行本机 `go vet ./...`，以及 `GOOS=linux`、`GOOS=darwin` 的交叉 `go vet ./...` 与 `go build -buildvcs=false ./...`，均零告警通过。运行 `node tools/ui-dev/suites.js --base=origin/main --list`，输出为「和 origin/main 比改了 69 个文件」「这批改动没有碰界面和界面测试的文件，三套都不用跑」。接着在有本机回环网络的环境下执行全量 `go test -count=1 ./...`，共 52 个含测试的包全部通过（另有 8 个包无测试文件），其中涉及冲突文件的 `minedeck/internal/tunnel` 耗时 `27.988s` 通过，`minedeck/cmd/minedeck` 耗时 `29.448s` 通过，`minedeck/internal/inst` 耗时 `59.648s` 通过。

将 `6e9db372` 推送至 `origin/linux/stage1-boot` 后，在 Linux 测试机（Ubuntu x86_64，普通用户，Go 1.27.1）上从 GitHub 克隆该分支到临时目录（核对提交号 `6e9db3722037e0db5ea13d1d1e2d5523b86dd001`），依次执行 `go vet ./...`、`go build ./...` 与 `go test -count=1 ./...`：编译与静态检查均无输出通过，全量测试 51 个含测试的包全部 `ok`（Linux 下 `internal/autostart` 无测试文件，共 9 个包标记 `[no test files]`），其中 `minedeck/internal/tunnel` 为 `4.642s`、`minedeck/internal/inst` 为 `22.534s`。另在 Linux 测试机上单独运行 `go test -v -count=1 ./cmd/minedeck`，关键原样输出如下：

```text
=== RUN   TestAutoStartNoticeText
--- PASS: TestAutoStartNoticeText (0.00s)
=== RUN   TestRootWarning
--- PASS: TestRootWarning (0.00s)
=== RUN   TestValidateDataDir
--- PASS: TestValidateDataDir (0.00s)
=== RUN   TestNotifyShutdownSignals
=== RUN   TestNotifyShutdownSignals/SIGTERM
=== RUN   TestNotifyShutdownSignals/SIGHUP
=== RUN   TestNotifyShutdownSignals/SIGINT
=== RUN   TestNotifyShutdownSignals/nohup
--- PASS: TestNotifyShutdownSignals (0.10s)
    --- PASS: TestNotifyShutdownSignals/SIGTERM (0.03s)
    --- PASS: TestNotifyShutdownSignals/SIGHUP (0.02s)
    --- PASS: TestNotifyShutdownSignals/SIGINT (0.02s)
    --- PASS: TestNotifyShutdownSignals/nohup (0.03s)
PASS
ok  	minedeck/cmd/minedeck	0.295s
```

信号相关的四条子用例（含 `nohup`）均实际执行并通过，没有被跳过。GitHub Actions 在 PR #40 上的四项检查（`go`、`go-linux`、`go-macos`、`embedded-jars`）也已在 `6e9db372` 上全部通过。本步仅做主线合并与一处两行冲突整合，未新增功能代码，未另做破坏产品代码的反向验证。

## 没做完或没验证的

本步没有在合并后的树上重新手动拉起真实的 Minecraft 服务端或真实的 `frpc` 进程做端到端人工走查；macOS 仅通过本机交叉编译检查及 GitHub Actions 的 `go-macos` 任务验证，`linux/arm64` 仍无真机运行；`docs/现状.md` 和 `docs/待办.md` 留待 PR 合并时统一改写。

## 留给下一位的

下一步立即把包含本次主线合并与本日志的 `linux/stage1-boot` 合入 `linux/stage2-secret`（PR #41）。注意主线提交 `14037cd9` 新加的 `internal/ops/catalog/voice_test.go` 中，`TestVoiceAskNowFalseWhenVoiceGoesThroughAnotherProvider` 写了 `runtime.GOOS != "windows"` 跳过（评注为钥匙串未做），合入阶段二后如不改代码它在 Linux 上仍会跳过，可在后续收尾时与 `catalog_test.go` 的平台判断对齐。
