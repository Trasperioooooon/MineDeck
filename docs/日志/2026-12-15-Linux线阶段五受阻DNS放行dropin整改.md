# 2026-12-15 Linux 线阶段五受阻 DNS 放行 drop-in 整改

## 要做什么

落实 PR #42（`linux/stage5-service-update`）在 2026-12-15 第三轮复审评论（`issuecomment-7718880926`）中唯一一条「必须修」意见（原话摘录与概括）：

> **1. 有的云主机上，装成服务以后整个断网。**
> `deploy/linux/minedeck.service` 第 37 行新加的 `IPAddressDeny=169.254.0.0/16 …` 挡的是这几个地址的所有端口，域名解析也在里面。如果机器的 `/etc/resolv.conf` 直接写着 `169.254.169.254`，服务里一个域名都解析不了……
> 建议的改法：`install.sh` 写单元之前读 `/etc/resolv.conf`，里面的 `nameserver` 要是落在封禁的几段里，就在 `/etc/systemd/system/minedeck.service.d/` 下多写一个小文件放行那一个地址（`IPAddressAllow=<地址>/32`），安装结束时说一句；卸载时一起删，重装时重新判断。代价是那种机器上云厂商的凭据地址也放开了，单元文件的注释里写明白。`internal/update/deploy_test.go` 第 27 行钉着单元的原文，跟着改；再补一条用例，给安装脚本一份假的 `resolv.conf`，看它写不写这个文件。

其余边界与约束：严禁改动 `docs/现状.md`、`docs/待办.md`、旧日志及其他 PR 分支；不触碰 `.github/workflows/release.yml` 发 Linux 包默认关闭开关；不覆盖或删除用户通过 `systemctl edit minedeck` 创建的 `/etc/systemd/system/minedeck.service.d/override.conf`。

## 做了什么

在 PR #42 分支 `linux/stage5-service-update`（基线 `9bff6a04`）上提交整改与测试 `61b3e9ff`（另附本日志提交），改动 4 个文件：

1. **`deploy/linux/minedeck.service`（第 36–40 行）**：
   - 保留 `IPAddressDeny=169.254.0.0/16 100.100.100.200/32 fd00:ec2::254/128` 原封禁策略不变，在上方注释写明：当主机 `/etc/resolv.conf` 中的 `nameserver` 落在上述封禁网段内时，`install.sh` 会在 `/etc/systemd/system/minedeck.service.d/` 生成 drop-in 仅放行对应单个地址以避免服务内域名解析断网，并明确指出代价是在这类机器上该地址对应的云厂商实例元数据接口也会一并放开（如需恢复封禁，可切换本地 `systemd-resolved` 或外部 DNS 后重跑 `install.sh`）。

2. **`deploy/linux/install.sh`（第 8–35、357–525、942–955、1086–1138 行）**：
   - **专属 drop-in 路径与测试入口**：使用独立文件名 `${UNIT_PATH}.d/10-dns-allow.conf`（默认 `/etc/systemd/system/minedeck.service.d/10-dns-allow.conf`），绝不占用用户的 `override.conf`；沿用现有 `MINEDECK_TEST_*` 约定支持 `MINEDECK_TEST_RESOLV_CONF`、`MINEDECK_TEST_SYSTEMD_DIR`、`MINEDECK_TEST_DATA_DIR`、`MINEDECK_TEST_PUBLIC_BIN` 以便无 root 自动化测试。
   - **严格解析 `/etc/resolv.conf`（`detect_blocked_dns_allow_entries`）**：在写单元文件前读取 `/etc/resolv.conf`（缺失或不可读时不中断安装），去除 `\r`、行内 `#`/`;` 注释和首尾空白，仅匹配 `nameserver <addr>`，对 IPv4 与 IPv6 做严格格式校验（不依赖 `awk` 的 `{m,n}` 区间量词以同时兼容 `gawk` 与 Debian/Ubuntu `mawk`）：
     - 落在 `169.254.0.0/16` 或 `100.100.100.200/32` 的合法 IPv4 仅输出单主机 `/32`（如 `169.254.169.254/32`、`169.254.169.253/32`、`100.100.100.200/32`），拒绝含前导零、越界八位组、CIDR 后缀、尾随杂字符等畸形条目。
     - 完整归一化 IPv6（含大小写、前导零、`::` 压缩展开及 `%zone` 去后缀），仅当规范地址等于 `fd00:ec2::254` 时输出标准字面量 `fd00:ec2::254/128`。
     - 按出现顺序去重，绝不将 `/etc/resolv.conf` 原文直接拼入 drop-in，杜绝配置注入。
   - **原子落盘、权限、符号链接防护与清理（`sync_dns_allow_dropin`、`remove_dns_allow_dropin`）**：
     - 写入与清理前均强制校验 `DROPIN_DIR` 与 `DNS_DROPIN_PATH` 非符号链接且类型正确（包括悬空符号链接）。
     - 命中受阻 DNS 时：若 `minedeck.service.d` 不存在则按 `0755 root:root` 创建；通过 `mktemp` 写入临时文件（纳入 `cleanup` `EXIT` 清理）并设 `0644 root:root` 后原子 `mv -f` 到 `10-dns-allow.conf`，写入 `[Service]` 与逐行 `IPAddressAllow=<cidr>`，并在 `systemctl daemon-reload` / `restart` 之前落盘；安装结尾输出放行地址、文件路径及同地址元数据接口一并放开的提醒。
     - 未命中受阻 DNS 时（含重装时机器已切回 `127.0.0.53` 或公网 DNS）：自动删除旧的 `10-dns-allow.conf`，仅在目录为空时 `rmdir` 移除空目录（绝不 `rm -rf` 整个 `minedeck.service.d`，完整保留用户自定义的 `override.conf`），并在安装结尾提示已自动清理旧放行配置。
     - `--uninstall` 卸载分支在删除 `$UNIT_PATH` 后、`systemctl daemon-reload` 前调用 `remove_dns_allow_dropin`，同步清理 `10-dns-allow.conf` 并在空目录时移除 `minedeck.service.d`（同样保留用户 `override.conf` 与 `/var/lib/minedeck` 数据目录）。

3. **`internal/update/deploy_test.go`（第 28–30、121–181 行）**：
   - 更新 `TestMinideckServiceCloudMetadataHardening`，保留对 `IPAddressDeny=169.254.0.0/16 100.100.100.200/32 fd00:ec2::254/128` 原文的校验，并新增对 `/etc/resolv.conf`、`/etc/systemd/system/minedeck.service.d/` 与元数据放开代价注释的断言。
   - 新增跨平台契约测试 `TestInstallScriptDnsAllowDropinContract`，校验关键函数、专属文件名、非符号链接检查、禁止 `rm -rf "$DROPIN_DIR"`、安装顺序（读 `resolv.conf` < 写 unit < 同步 drop-in < `daemon-reload`）以及卸载顺序（清理 drop-in < `daemon-reload`）。

4. **`internal/update/deploy_linux_test.go`（第 211–669 行）**：
   - 新增 `TestInstallScriptResolvConfDnsDropin`（7 组子测试），基于真实 `bash`、`awk`、`tar`、`sha256sum` 与临时目录桩完整跑通 `install.sh`：
     1. 含 `169.254.169.254` 与无关公网 DNS 时仅放行 `169.254.169.254/32`，校验 `0755`/`0644` 权限、`chown root:root` 调用、drop-in 在 `daemon-reload` 前落盘以及结束提示；
     2. 默认可自更新模式（非 `--readonly-bin`）同样生成 drop-in；
     3. 常规 DNS（含被 `#`/`;` 注释的 `169.254.169.254`）不生成 drop-in，重装切回常规 DNS 时删除旧 `10-dns-allow.conf`、保留用户 `override.conf`，无其他文件时删除空 `minedeck.service.d`；
     4. `--uninstall` 在 `daemon-reload` 前删除 `10-dns-allow.conf`、保留用户 `override.conf`，无其他文件时移除空目录；
     5. 覆盖全部三段封禁网段（`169.254.0.0/16`、`100.100.100.200/32`、`fd00:ec2::254/128` 多种 IPv6 写法）、去重、CRLF、EOF 无换行，并验证非法 IP/CIDR/注入行均被拒绝；
     6. `minedeck.service.d` 或 `10-dns-allow.conf` 为符号链接时安装与卸载均拒绝且不改写/删除目标文件；
     7. 缺失 `resolv.conf` 时不阻断安装且不写 drop-in。

## 谁做的

全程在 Google Antigravity 的 `/swarm` 模式下协作（内部会话未向子代理暴露底层模型内部版本号，各成员的运行模型标识依据 `swarm status` 登记与系统配额提示核对）：

- **Coordinator（协调者，统筹任务派发与规矩把关）**：请求模型 `gemini-4-carbon-high`（Gemini 4 Carbon (High)），`swarm status` 登记一致，底层版本号未确认。
- **执行者 `fixer-42`（负责 PR #42 第三轮复审整改、契约与行为测试、Windows 侧与 Linux 预检验证及本日志撰写，提交 `61b3e9ff`）**：请求模型 `gemini-4-neon-xhigh`（Gemini 4 Neon (XHigh)），`swarm status` 登记与系统 `[quota]` 提示均为 `gemini-4-neon-xhigh`；会话 `<identity>` 仅显示 `Antigravity`，底层版本号未确认。
- **验证者 `verifier`（负责第一阶段全量只读摸底、跨 PR 防踩坑核查及后续独立复核与 Linux 实机验证）**：请求模型 `gemini-4-carbon-high`（Gemini 4 Carbon (High)），`swarm status` 登记与系统配额提示一致，底层版本号未确认。
- **监控者 `monitor`**：初始默认落到 `claude-sonnet-5-5-medium`（未发言），Coordinator 发觉后立即切换为 `gemini-4-carbon-high`。

## 验证了什么

1. **格式、语法与静态检查**：
   - `gofmt -l .` 输出为空（0 个未格式化文件）；`verifier` 独立复跑 `gofmt -l` 与 `go vet ./internal/update/... ./tools/pack-linux-release/...` 均零错误。
   - 四平台 `go vet ./...`（`windows/amd64`、`linux/amd64`、`linux/arm64`、`darwin/amd64`）及 Linux 测试机全仓 `go vet ./...` 全部通过；`GOOS=linux GOARCH=amd64 go test -c ./internal/update` 交叉编译测试包通过。
   - Linux 测试机对提交 `61b3e9ff` 的 `deploy/linux/install.sh` 执行 `bash -n` 通过；`shellcheck -s bash` 零新增告警（仅保留既有 `run_as_service_user` 单引号传参的 2 条 SC2016 info 提示）。

2. **Windows 本机双端（`fixer-42` + `verifier` 独立）单测与契约反向验证**：
   - `fixer-42`：`go test -count=1 ./internal/update` 通过（`27.378s`）；`go test -v -count=1 ./tools/pack-linux-release` 通过（`1.000s`，2/2）。
   - `verifier` 独立复跑：`go test -v -count=1 ./internal/update -run "TestMinideckServiceCloudMetadataHardening|TestInstallScriptHintsAndArchiveStagingContract|TestInstallScriptDnsAllowDropinContract"` 通过（`1.207s`）；`go test -v -count=1 ./tools/pack-linux-release` 通过（`0.669s`，2/2）。
   - **契约反向验证**：将 `deploy/linux/minedeck.service` 与 `deploy/linux/install.sh` 退回修改前提交 `9bff6a04`，`TestMinideckServiceCloudMetadataHardening` 与 `TestInstallScriptDnsAllowDropinContract` 在 Windows 与 Linux 双端均在预期断言处失败（退出码 `1`）；恢复后均通过。

3. **Linux 测试机拉取远端 `61b3e9ff` 独立编译、双 `awk` 引擎测试与精准行为变异反向验证**：
   - `verifier` 在 Linux 测试机直接拉取远端 `origin/linux/stage5-service-update`（核对 `git rev-parse HEAD` 为 `61b3e9ff78d9477b6f71bd558795ceac0966d29f`）后独立执行：
     - 默认 `gawk`：`go test -v -count=1 ./internal/update ./tools/pack-linux-release` 全量通过（`internal/update` `13.566s`，含 `TestInstallScriptResolvConfDnsDropin` 7 子测试、`TestInstallScriptArchiveCopyPreventsTOCTOU` 3 子测试；`tools/pack-linux-release` `0.009s`）。
     - 切换 `/usr/bin/mawk`：`TestInstallScriptResolvConfDnsDropin` 7 组子测试全过（`6.702s`；`fixer-42` 预检亦在 `gawk 5.3.2` 与 `/usr/bin/mawk` 下全过并清理临时目录）。
     - 真实编译与打包：`go build ./cmd/minedeck` + `go run ./tools/pack-linux-release` 生成 `minedeck-linux-amd64.tar.gz`（SHA-256 `d8f8c14a679de9ce09940e9b605b1c00042d84613bf38d4d2d361faf891dbf1b`）。
   - **Linux 行为测试精准变异反向验证（`verifier` 独立执行）**：
     - 核查发现若直接把 `install.sh` 整文件退回 `9bff6a04` 跑 `TestInstallScriptResolvConfDnsDropin`，虽会失败但报错停在旧版尚无 `MINEDECK_TEST_DATA_DIR` 导致的 `mkdir: Permission denied`，不足以证明行为断言盯住 drop-in 生成。
     - 为此在 `61b3e9ff` 上保留全部 `MINEDECK_TEST_*` 入口，仅移除 `deploy/linux/install.sh:1117` 的 `sync_dns_allow_dropin "$DNS_ALLOW_ENTRIES"` 调用，实跑 `TestInstallScriptResolvConfDnsDropin/blocked_dns_169_254_169_254_writes_dropin_and_prints_notice` 在 `deploy_linux_test.go:365` 精准失败（`应创建 drop-in 目录 .../systemd-units/minedeck.service.d: stat ...: no such file or directory`，退出码 `1`）；恢复 `61b3e9ff` 后全绿。

## 没做完或没验证的

- Linux 测试机 `sudo` 真装 `install.sh --archive` 写入真实 `/etc/systemd/system/minedeck.service` 与 `10-dns-allow.conf`、`systemd-analyze verify`、`systemd-run` 挂载 `BindReadOnlyPaths` 的内核 cgroup eBPF 放行/封禁实测以及 `--uninstall` 清理，`fixer-42` 与 `verifier` 在调用远端执行命令时均触发 60 秒人工审批超时而中止（按安全准则均未绕过重试）。测试机真实 `/etc/systemd/system/minedeck*`、`/var/lib/minedeck`、`/etc/resolv.conf` 均未被改动，仅 Linux 测试机 `/tmp` 留有待人工批准后清理的临时验证目录。
- 未在真实的 Oracle Cloud、Oracle Linux、Rocky Linux 或老版本 Debian 云镜像上实装，也未在 `arm64` 真机运行（沿用第三轮复审以 `BindReadOnlyPaths` / 假 `resolv.conf` 模拟的方式）。
- 按规矩未改动 `docs/现状.md`、`docs/待办.md`、`.github/workflows/release.yml` 及 PR #59/#43/#40/#41。

## 留给下一位的

- 待用户批准后：补跑 Linux 测试机真机 `sudo` 安装/重装/卸载及 `systemd-run` eBPF 放行探针，并清理 Linux 测试机 `/tmp` 临时验证目录。
- PR #42 与 PR #59 的 4 处已知合并冲突（`docs/设计与参考/API.md`、`internal/inst/adopt.go`、`internal/inst/inst.go`、`internal/web/routes_test.go`）及 `docs/现状.md`、`docs/待办.md` 同步仍按 12-15 意见留待最终顺序合并（`#40 -> #41 -> #43 -> #59 -> #42`）时统一处理。
