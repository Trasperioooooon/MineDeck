# 2026-12-15 Linux 线远程访问安全（PR #43）第三轮复审整改与 Windows 对照回归

## 要做什么

按 PR #43 2026-12-15 第三轮复审评论（`issues/comments/7718881701`）与作者 12-15 对 Windows 行为的拍板结论，在分支 `linux/remote-access-auth`（起点 `0ba3fec58f21a6d5d200ca61922d32669f5d62be`）完成以下全部整改与验证：

- **5 条必须修**：
  1. **M1（Codex M-07）**：Windows 本机改一次「读取本机其他文件」（`ai.readfiles.set`）后返回 `canManage: false` 导致 AI 设置整页变只读，需补填 `CanManage` 并与 `aiops.go` 共用视图构造，同时保持 `ai.readfiles.set` 严格 `LocalOnly`。
  2. **M2（Codex M-08）**：Windows 本机服务器名含连续两点（如 `Survival..2026`）时 `splitRouteSegments` 整串拦截 `..`，导致本机媒体 Cookie 失效回 401，需仅保留反斜杠与逐段 `..` 检查。
  3. **M3**：Windows 手机短密码登录首页多出 12 位弱密码横幅，`/api/app`、`/api/login`、`/api/auth/me` 及仿真后端仅在 Linux 无界面模式下下发 `weakPassword: true`。
  4. **M4（Codex M-09）**：Linux 照界面提示填 `imports/<子文件夹>` 接管回 403 且新界面藏掉选文件夹区后不显示报错原因，需后端支持精确相对写法 `imports/<一级子文件夹>`、新界面在输入框下方显示失败原因、仿真后端同步收紧路径校验。
  5. **M5**：补齐上一轮 `canManage` 漏接三处——新建页底部「导入整合包」捷径（M5a）、控制台排错横幅「重新下载 Java」（M5b）、AI 助手抽屉未配置与局域网开关关闭提示及 `GET /api/assistant` 新增 `canManage`（M5c，保持 `allowed` 与 `allowView` 规矩不变，仿真后端同步收紧）。
- **作者 12-15 定的 4 件 Windows 事项**：
  - **W1**：Windows 会话不落盘 `data/sessions.json`、Cookie 不设 `MaxAge`/`Expires`（重启后重登，与 `main` 一致）。
  - **W2**：AI 提议改 JVM 启动参数仅在 Linux 上限制，Windows 恢复弹确认卡片（与 `main` 一致）。
  - **W3**：Windows 去掉远程管理页「当前为局域网明文访问」黄色横幅，保留在线设备、最近登录记录与封禁提醒。
  - **W4**：Windows 输错密码临时封禁与登录记录保留（不动代码）。
- **7 条建议改（S1–S7）**：本轮一并改完，前四条涉及密码/会话各补单测并做反向验证。
- **8 条小毛病（N1–N8）**：顺手修 N1–N5；N6/N7/N8 按复审说明本轮不改并在日志列明；不碰 `docs/现状.md` 与 `docs/待办.md`。
- **验证要求**：补齐全部单测与界面用例、会话/密码/权限与界面必须修逐项做反向验证、Windows 对照 `main` 实测、Linux 测试机拉取编译跑全量单测与实机验证，并在日志末尾单列「动到登录、会话、改密码的增量清单」供 Codex 复审。

## 做了什么

分支：`linux/remote-access-auth`（PR #43，基线 `0ba3fec58f21a6d5d200ca61922d32669f5d62be`）
本轮提交：
- Go 后端与 CLI 整改：`f1b5e45dd04ae9e33f80603c776d6e41abbca75d`
- 前端新旧界面、仿真后端收紧、界面回归用例与 `API.md`：`f377ced541d77a261a6aa758e3101272f6f5deb0`（合入自 `linux/pr43-r3-ui` 提交 `7bcb277be9c820b9450bc7134e69f5373ca1b752`）
- 本轮统一日志：见本提交

### 一、5 条必须修

1. **M1（`ai.readfiles.set` 漏填 `canManage`）**
   - `internal/ops/catalog/aiops.go`（`aiView`、`decorateAIView`）与 `internal/ops/catalog/stage5.go:292`：抽取 `*cat` 共享辅助方法统一填充 `v.Local = caller.Local` 与 `v.CanManage = caller.Local || caller.RemoteAdmin`；`ai.readfiles.set` 严格保持 `LocalOnly: true`（无 `AllowRemoteAdmin`）。
   - 单测：`internal/ops/catalog/pr43_r3_test.go`（`TestPR43R3_M1_AIViewCanManageOnAllOps`）。
2. **M2（含 `..` 实例名本机媒体 Cookie 被拒）**
   - `internal/web/auth.go:181-196`：`splitRouteSegments` 移除整串 `strings.Contains(path, "..")`，保留反斜杠检查与逐段 `s == "" || s == "." || s == ".."` 穿越拦截。
   - 单测：`internal/web/pr43_r3_test.go`（`TestPR43R3_M2_DoubleDotInstanceNameLocalMediaCookie`）。
3. **M3（Windows 短密码不报 12 位弱密码横幅）**
   - `internal/web/auth.go:298, 419`、`internal/web/appcfg.go:40-47, 70-74`：仅在 `app.IsLinuxHeadless()` 为真时计算/下发 `weakPassword: true`，Windows 恒为 `false`。
   - `tools/ui-dev/server.js:4214, 4244, 4305`：`/api/login`、`/api/auth/me`、`/api/app` 同步改为 `Boolean(state.headless && state.weakPassword)`。
   - 单测与界面用例：`internal/web/pr43_r3_test.go`（`TestPR43R3_M3_WeakPasswordOnlyOnLinuxHeadless`）、`tools/ui-dev/tests/remote-auth.test.js`。
4. **M4（Linux `imports/<一级子目录>` 相对写法接管与报错展示）**
   - `internal/ops/catalog/remote_guard.go:602-635`：`validateRemoteAdoptDir` 对非绝对路径仅接受精确写法 `imports/<一级子文件夹>`（拒绝前导斜杠、盘符相对路径、`./`、`..`、`.` 与多级目录），拼入 `filepath.Join(app.Base, "imports")` 后走原有完整 `Lstat`/`RealPathStrict`/`WalkDir` 符号链接与真实路径检查。
   - `internal/web/ui/next/js/pages/import/adopt.js:215-221, 531-551`：远程管理员模式隐藏 `imp-zone` 时，在 `.imp-srow` 下方独立渲染 `#imp-adopt-err`（`role="alert"`）展示 `st.scanErr`。
   - `tools/ui-dev/server.js:65-89, 4020, 5827, 5859`：收紧 `isValidRemoteAdoptDirMock` 对齐真后端，拒绝 `/tmp/imports/foo`、`a/b/imports/foo` 等任意前缀路径。
   - 单测与界面用例：`internal/ops/catalog/pr43_r3_test.go`（`TestPR43R3_M4_RemoteAdoptRelativeImportsDir`）、`tools/ui-dev/tests/import.test.js`。
5. **M5（三处 `canManage` 漏接）**
   - **M5a**：`internal/web/ui/next/js/pages/new/index.js:477-479` `syncAltHold()` 改看 `canManage`，为真时调用 `setHold(link, "")` 主动解除灰态；补 `tools/ui-dev/tests/new.test.js`。
   - **M5b**：`internal/web/ui/next/js/pages/inst/console.js:88-89, 404-410, 459-460, 493-501, 864-874` 接入 `shell.canManage()` 与 `onInstUpdate` 第三参数，`syncJbBtn()` 控制「重新下载 Java」可用态；补 `tools/ui-dev/tests/inst-console.test.js`。
   - **M5c**：`internal/assistant/assistant.go:241-278` `Status` 新增 `CanManage bool`（`json:"canManage"`，值为 `who.Local || who.RemoteAdmin`），`Allowed` 与 `allowView` 权限规矩不变；`internal/web/ui/next/js/shell/assistant.js:812-844` 与旧界面 `internal/web/ui/assistant.js:10, 265-279` 对齐未配置与局域网开关关闭的提示和跳转设置入口；`tools/ui-dev/server.js:1127, 1304, 7451` 同步补 `canManage` 并将 `allowed` 与接口层检查收紧为 `!st.local && !S.lan`；同步 `docs/设计与参考/API.md:35, 59, 61, 117, 356`。补 `internal/assistant/pr43_r3_test.go` 与 `tools/ui-dev/tests/assistant.test.js`。

### 二、作者 12-15 定的 4 件 Windows 事项

- **W1**：`internal/web/sessions.go:99-105, 770-788`：`sessionsFilePath()` 在 `!app.IsLinuxHeadless()` 时返回 `""`（不读不写 `data/sessions.json`）；`writeSessionCookie` 在 `!app.IsLinuxHeadless()` 时不设 `MaxAge`/`Expires`（发会话期 Cookie，重启重登，同 `main`）；保留 `app.SetLinuxHeadlessForTest` 测试桩覆盖 Linux 持久化用例（同步补齐 `internal/web/pr43_sessions_test.go:22`、`internal/web/security_hardening_test.go:477` 显式 Linux 桩）。
- **W2**：`internal/ops/catalog/instances.go:729, 775, 822`：三处 `restrictJVM` 改为 `isLinuxHeadless() && (!caller.Local || caller.Source.AI())`，恢复 Windows 本机 AI 提议 JVM 参数弹确认卡片，同步更新 `internal/web/attack_remote_test.go:190-241` 并补 `TestPR43R3_W2_AIJVMProposalDesktopVsLinux`。
- **W3**：`internal/web/ui/next/js/pages/settings/remote.js:429-435` 与 `internal/web/ui/app.js:5807-5815`：仅 `headless` 为真时显示局域网明文黄色横幅，Windows 隐藏该横幅并保留在线设备、最近登录记录与封禁提醒；补 `tools/ui-dev/tests/remote-auth.test.js`。
- **W4**：保留 Windows 输错密码临时封禁与 `/api/auth/audit` 登录记录（未改逻辑，仅在 Windows 对照实测确认有效）。

### 三、7 条建议改（S1–S7）

- **S1（Codex H-02）**：`internal/web/appcfg.go:114-123`：`RotateAfterPasswordChange` 返回 `ok=false` 时走 `else` 调用 `sessions.ClearAll` 清掉其余旧会话并清除当前 Cookie。
- **S2（Codex H-01）**：`internal/web/sessions.go:258-274` 新增 `CreateIfPasswordHashMatches` 在持会话锁期间复核 `remoteAccessEnabled(curCfg)` 且 `curCfg.AccessPasswordHash == expectedHash`；`internal/web/auth.go:390-430` 接入并在并发改密/关远程访问时拒绝建会话回 401「密码已更改，请重新登录」，同时修复旧版 SHA-256 升级分支仅在真正升级成功时才记录本地哈希变更。
- **S3（Codex M-02）**：`internal/web/sessions.go:770-788`：Linux 下按 `rec.ExpiresAt.Sub(sessions.now())` 动态下发 Cookie `Max-Age`（30 天绝对上限），7 天滑动闲置仅由服务端 `LastActiveAt` 判定。
- **S4（Codex M-01-2）**：`cmd/minedeck/cli_subcmd.go:540-551, 1009-1015` + `internal/web/sessions.go:730-733`（导出 `RemoteAccessEnabled`）：停服务离线 `config --listen-mode local` 或清完 `trustedProxies` 导致 `!web.RemoteAccessEnabled(updated)` 时调用 `clearOfflineSessionsFile()` 清空 `sessions.json`；Windows 下若 `sessions.json` 本不存在则不凭空新建。
- **S5（Codex H-05）**：`internal/ops/catalog/tunnels.go:100-165`：`tunnel.update` 接收 `ctx`，合并更新后状态 `merged`，非本机且 `merged.AutoStart` 为真时调用 `c.checkNonLocalTunnelRunTarget(ctx, caller, merged)` 实时复验平台隧道目标端口与账户。
- **S6（Codex M-05）**：`internal/web/tls_selfsigned.go:106-123`：`ValidateListenConfig` 在 `public` 模式下无论是否有 TLS 证书一律要求 `allowedHosts` 非空；`internal/web/sessions.go:740-749`：`useHostCookieOnly` 仅看实际生效运行模式 `info.Mode == app.ListenModePublic`，消除降级 `lan` 后明文 HTTP 登录死循环。
- **S7（Codex H-03）**：`internal/app/app.go:443-563` 新增 `ErrConfigWrite` 与 `UpdateConfigStrict`（落盘失败不改内存配置并返回错误，保留原 `UpdateConfig` 签名兼容 Windows）；`internal/web/sessions.go:220-247, 396-423` 使 `persistLocked()` 返回错误并新增 `ClearAllStrict`；`internal/web/auth.go:577-598, 675-762`、`internal/web/tls_selfsigned.go:400`、`cmd/minedeck/cli_subcmd.go:470-496, 586-594, 972-1015` 接入严格落盘报错。

### 四、小毛病处置（改 N1–N5，明确不改 N6–N8）

- **已修 N1**：`internal/web/ui/next/js/pages/settings/remote.js:172`、`internal/web/ui/app.js:5814` 主密钥提示路径 `data/secret.key` 修正为 `secret.key`。
- **已修 N2**：`internal/web/server.go:256-286, 360-367` `writeForbiddenHost` 按 `mode == app.ListenModePublic` 分开文案，公网模式不再提示改用局域网 IP。
- **已修 N3（Codex M-06）**：`internal/web/auth_limiter.go:584-650` `Unban` 网段前缀分支按包含/交集（`Contains`/`Overlaps`）遍历清理 `sources` 与 `strictBuckets`（支持 `/32`、`/24`、IPv6 `/128` 及 IPv4-mapped 前缀）。
- **已修 N4（Codex M-03）**：`internal/web/tls_selfsigned.go:219-352` 拆分纯内存 `BuildSelfSignedCert` 与 `WriteSelfSignedCertPEM`；`cmd/minedeck/cli_subcmd.go:414-496` 在 `runSingleWriter` 校验并写入配置成功后再落盘证书（离线分支写证书失败回滚配置），锁/校验/写配置失败均不覆盖既有证书。
- **已修 N5（Codex M-04）**：`internal/tunnel/tunnel.go:1118-1138` 新增只改 `AutoStart` 的 `SetAutoStart`；`internal/ops/catalog/stage4_tunnel_move.go:725` 改调 `SetAutoStart`，避免联网核验后旧 `st.Bound` 覆盖并发绑定。
- **本轮明确不改**：
  - **N6（Codex H-04）**：`internal/transfer/export.go` 与 `zip.go` 单独收文件跟随符号链接——复审已明示「`main` 就是这样，不急」，改动会直接影响 Windows 导出行为，本轮不碰。
  - **N7**：Linux 其余页面隐藏「打开文件夹」灰键并改指向 `minedeck config --servers-dir`——复审已明示留到计划书文案阶段，本轮不碰。
  - **N8**：服务器本机 `curl` 经自身反代回 400——复审确认程序无错，后续安装说明提一句即可。
- **未动文档**：按复审要求未修改 `docs/现状.md` 与 `docs/待办.md`。

## 谁做的

- **Coordinator（主会话调度）**：Antigravity，请求并登记为 `gemini-4-carbon-high`（`Gemini 4 Carbon (High)`），底层内部版本号未暴露。
- **`fixer-43-go`（Go 后端、CLI、Windows 对照实测、合流、统一日志与 Linux 测试机验证）**：Antigravity，`swarm status` 与系统 `[quota]` 提示均为 `gemini-4-neon-xhigh`（`Gemini 4 Neon (XHigh)`）；`<identity>` 仅显示 `Antigravity`，底层内部版本号未确认。
- **`fixer-43-ui`（新旧前端界面、仿真后端收紧、界面回归用例与 `API.md`）**：Antigravity，`swarm status` 与系统 `[quota]` 提示均为 `gemini-4-neon-xhigh`（`Gemini 4 Neon (XHigh)`）；`<identity>` 仅显示 `Antigravity`，底层内部版本号未确认。
- **`verifier`（前期行号校准与红线核查，及后续独立复核）**：Antigravity，`gemini-4-carbon-high`（`Gemini 4 Carbon (High)`）；底层内部版本号未确认。
- **`monitor`（守望者）**：初始默认 `claude-sonnet-5-5-medium`，未发言即切换为 `gemini-4-carbon-high`。

## 验证了什么

### 1. 格式、静态检查与跨平台编译（Windows 本机）

- `gofmt -l`（`internal/app`、`internal/assistant`、`internal/tunnel`、`internal/ops/catalog`、`internal/web`、`cmd/minedeck`）：零输出。
- `go vet ./...`（Windows）：通过（退出码 0）。
- `GOOS=linux GOARCH=amd64` `go vet ./...` 与 `go build ./...`：通过（退出码 0）。
- `GOOS=darwin GOARCH=arm64` `go vet ./...` 与 `go build ./...`：通过（退出码 0）。

### 2. Go 单元测试（Windows 本机 & Linux 测试机）

- **Windows 本机** `go test -count=1` 全部受影响包通过：
  - `minedeck/internal/app`（`2.570s`）
  - `minedeck/internal/assistant`（`14.862s`）
  - `minedeck/internal/tunnel`（`39.848s`）
  - `minedeck/internal/ops/catalog`（`31.068s`）
  - `minedeck/internal/web`（`116.504s`；合流 UI 后复测 `TestPR43R3_|TestNextStyles` 通过 `1.352s`）
  - `minedeck/cmd/minedeck`（`38.974s`）
- **Linux 测试机**（独立临时目录拉取远端 `origin/linux/remote-access-auth` `@ f377ced5`）：
  - `go build ./cmd/minedeck`：通过（`28s`）。
  - 全仓 `go test -count=1 ./...`：**全部 45 个含测试包 100% 通过**（`3m49s`，退出码 0，覆盖全部 Linux/Unix 符号链接、文件权限与 `local.sock` 用例）。

### 3. Go 10 项会话/密码/权限逐项反向验证（Windows 本机）

逐项临时退回对应产品代码后跑新测试，均在预期断言处失败，恢复后全部通过：
- **M1**：`TestPR43R3_M1_AIViewCanManageOnAllOps` -> 失败于 `ai.readfiles.set local call must return local=true and canManage=true, got local=true canManage=false`
- **M2**：`TestPR43R3_M2_DoubleDotInstanceNameLocalMediaCookie` -> 4 条含 `..` 路径均返回 `401 ({"error":"需要登录","ok":false})`
- **M3**：`TestPR43R3_M3_WeakPasswordOnlyOnLinuxHeadless` -> 失败于 `headless=false /api/login weakPassword=true want false`
- **M4**：`TestPR43R3_M4_RemoteAdoptRelativeImportsDir` -> 失败于 `validateRemoteAdoptDir("imports/realsrv") expected nil, got 只允许扫描和接管 imports 文件夹下的一级子文件夹`
- **W1**：`TestPR43R3_W1_And_S3_SessionCookiePolicyByPlatform` -> 失败于 `W1: desktop cookie must not set Max-Age or Expires, got "... Max-Age=2592000 ..."`
- **W2**：`TestPR43R3_W2_AIJVMProposalDesktopVsLinux` -> 失败于 `desktop AI proposing "-javaagent:authlib-injector.jar=https://example.com/yggdrasil" failed: 当前访问权限不允许添加该 JVM 参数...`
- **S1**：`TestPR43R3_S1_WebPasswordChangeKickedSelfClearsOtherSessions` -> 失败于 `S1: other session B survived after kicked caller changed password`
- **S2**：`TestPR43R3_S2_LoginRejectsIfPasswordChangedDuringBcrypt`（`bcrypt` 与 `legacy-sha256`）-> 均失败于 `expected 401 with 密码已更改, got 200`
- **S3**：单独退回 `MaxAge` 为 7 天上限后跑 `TestPR43R3_W1_And_S3_SessionCookiePolicyByPlatform` -> 失败于 `S3: linux cookie MaxAge=604800, want 30d (2592000)`
- **S4**：`TestPR43R3_S4_OfflineConfigLocalClearsSessions/LinuxHeadlessClearsSessions` -> 失败于 `S4: offline config --listen-mode local must clear sessions.json, got {"version":1,"passwordHashDigest":"abc","sessions":[{"id":"old-sess-s4"}]}`

### 4. Windows 真程序对照 `origin/main`（`e8f4b66a`）实测

分别从只读分离参考工作树 `origin/main`（`e8f4b66a`）与当前 PR #43 分支编译 Windows `minedeck.exe` 并以 `-nogui` 独立启动对照实测：
- **M1**：`PUT /api/ai/read-files`：`main` 回 `HTTP 200 local=true`；PR #43 回 `HTTP 200 local=true canManage=true`。
- **M2**：实例名 `Survival..2026`：`main`（`?token=`）与 PR #43（`amh_local_media_<port>` Cookie，无 `X-Token`）均返回图标 `HTTP 404`、控制台文本 `HTTP 200`（无 401）。
- **W1**：短密码 `123456` 登录：`main` 与 PR #43 的 `Set-Cookie` 均无 `Max-Age`/`Expires`、均未创建 `data/sessions.json`、重启进程后旧 Cookie 调 `/api/app` 均回 `HTTP 401`。
- **M3**：短密码 `123456` 登录：`main`（`/api/login`、`/api/app`）与 PR #43（`/api/login`、`/api/app`、`/api/auth/me`）均无 `weakPassword: true`。
- **W2**：开启本机 MCP 并以 AI 调用 `instance_settings_set` 传入 `-javaagent:authlib-injector.jar=https://example.com` 与 `-Dfile.encoding=UTF-8`：`main` 与 PR #43 均回 `HTTP 200`、`isErr=false` 并生成待确认提案卡片。
- **W4**：PR #43 连续 5 次错误密码登录返回 `[401, 401, 401, 429, 429]`，且 `GET /api/auth/audit` 返回 `HTTP 200` 并保留 `login_success` 等审计记录。

### 5. 前端仿真、界面回归与字库检查（Windows 本机）

- **修前失败 / 修后通过反向验证**（`node tools/ui-dev/tests/run.js "PR #43|secret\\.key"`）：
  - 修前（先收紧 M4/M5c mock，未改前端与 M3 mock）：`0 / 6 通过`，M5b、M4、M5c、M5a、M3、N1 全部在预期断言失败；单独复验 W3 修前：`0 / 1 通过`，失败于 Windows 远程管理页仍显示明文黄色横幅。
  - 修后：`6 / 6 通过`（13s）。
- 字体子集检查 `python tools/fonts/build_fonts.py --check`：**`产物与源文件、界面用字一致。`**（零新增 GB2312 外字符）。
- 合流前前端侧实测：新界面全套 `tools/ui-dev/tests/run.js` `275 / 275 通过`（239s）、原型自检 `tools/ui-dev/proto-check.js` `162 / 162 场景通过`（3m56s）。
- **合流后 `verifier` 独立全量复核（`e80ed877`）**：
  - `gofmt -l` 零输出，`go vet ./...` 退出码 `0`。
  - 6 个改动 Go 包整包回归 `go test -count=1` 全部通过（`internal/app` 3.293s、`internal/assistant` 4.002s、`internal/tunnel` 26.773s、`internal/ops/catalog` 15.159s、`internal/web` 93.078s、`cmd/minedeck` 14.604s）。
  - 全套界面回归 `node tools/ui-dev/suites.js --base=0ba3fec5` 三套全过：
    - 旧界面 `tools/ui-dev/tests.js`：**`295 / 295 passed`**（1146s，退出码 0）。
    - 原型自检 `tools/ui-dev/proto-check.js`：**`162 / 162 个场景走通`**（278s，退出码 0）。
    - 新界面 `tools/ui-dev/tests/run.js`：首轮 4 路并发下 274/275（仅未修改的 `home.test.js:816` 3 秒轮询贴边超时，全部 10 条 `remote-auth` 与 `PR #43` 用例一次全过）；随后以 `node tools/ui-dev/tests/run.js --jobs=2` 整套独立重跑，**`275 / 275 通过`**（410s，退出码 0）。

### 6. Linux 测试机真程序实测（临时验证目录，测完已清理）

使用在 Linux 测试机拉取 `f377ced5` 现编的 `minedeck` 二进制独立起服（用户态临时目录，无 systemd 侵入，不干扰其他任务）：
- **S6**：`public` + 内置自签 TLS 下执行 `config --allowed-hosts=` 退出码 `1`，明确拒绝并提示必须配置 `--allowed-hosts`。
- **S3**：HTTPS 登录回 `HTTP 200`，下发 `__Host-minedeck_session`，`Max-Age=2592000`（30 天）、`HttpOnly; Secure; SameSite=Lax`，`data/sessions.json` 权限 `0600`。
- **M5c**：`GET /api/assistant` 回 `HTTP 200` 且含 `"canManage":true`。
- **M4**：`POST /api/adopt/scan` 传 `imports/realsrv` 回 `HTTP 200`，传 `/tmp/imports/realsrv` 回 `HTTP 403`。
- **N2**：`public` 模式坏 Host 访问 `/` 回 `HTTP 403`，含 `minedeck config --add-allowed-host` 且不含 `局域网 IP`。
- **N3**：3 次错密登录触发限制后执行 `minedeck auth-unban 127.0.0.1/32` 退出码 `0`，输出 `removed=1`。
- **S4**：停服后离线执行 `config --listen-mode local`（退出码 `0`，`sessions.json` 已清空为 `"sessions":[]`），切回 `public` 并重启服务后，旧 Cookie 调 `/api/auth/me` 回 `HTTP 401`。
- 清理核验：已删除 Linux 测试机临时验证目录，确认无残留 `minedeck` 进程。

## 没做完或没验证的

1. **Codex 增量复核**：复审意见要求「动到登录、会话、改密码的那几处，改完请 Codex 再看一遍增量」，文末已整理精确增量清单供直接投喂。
2. **Linux 测试机 systemd 服务态装包联调**：本轮 Linux 测试机全仓 `go test -count=1 ./...` 与用户态真程序关键实测均已走通；未做基于 `install.sh` 的 systemd 服务态装包联调。

## 留给下一位的

- 按复审建议，等 v3.3.2 正式版发完后再推进 Linux 线合并；合并前从 `#40` 起逐层带入最新 `main` 重做试合，按 `#40 -> #41 -> #43 -> #59 -> #42` 顺序用 `--no-ff` 合并，并在合并时统一更新 `docs/现状.md` 与 `docs/待办.md`（并留意 `internal/app/app.go` 版本号行）。
- 若要让 Codex 复核登录、会话、改密码增量，请直接对照下方清单核查提交 `0ba3fec5..f377ced5`。

---

## 动到登录、会话、改密码的增量清单（供 Codex 复审）

以下为本轮（`0ba3fec5..f377ced5`）所有涉及登录、会话管理、Cookie 策略、限流解封与密码修改的 Go 增量改动清单：

1. **`internal/web/auth.go`**
   - **M2（L181-196 `splitRouteSegments`）**：去掉整串 `strings.Contains(path, "..")`，保留 `strings.ContainsRune(path, '\\')` 与逐段 `s == "" || s == "." || s == ".."` 检查，避免合法含 `..` 实例名触发本机媒体 Cookie 401。
   - **M3（L298 `handleAuthMe`、L419 `handleLogin`）**：`weakPassword` 改为仅在 `app.IsLinuxHeadless()` 为真时可为 `true`，Windows 恒为 `false`。
   - **S2（L270 `loginAfterVerifyHook`、L390-430 `handleLogin`）**：
     - 登录校验密码释放 bcrypt 池后，改调 `sessions.CreateIfPasswordHashMatches(expectedHash, rawIP, ua, weakPw)`，在会话锁内复核当前配置仍开启远程访问且 `AccessPasswordHash == expectedHash`，不一致则拒绝建会话并回 401「密码已更改，请重新登录」，且仅在建会话成功后调 `loginLimiter.RecordSuccess`。
     - 旧版 SHA-256 哈希升级分支新增 `upgraded` 标志，仅在 `c.AccessPasswordHash == hash` 实际完成升级时才更新 `expectedHash` 并调用 `sessions.NoteHashChangedLocally`。
   - **S7（L577-598 `handleLocalPasswd`、L675-762 `handleLocalConfigUpdate`）**：改用 `app.UpdateConfigStrict` 与 `sessions.ClearAllStrict`；配置写盘错误（`errors.Is(err, app.ErrConfigWrite)`）或会话表写盘错误均返回 HTTP 500，参数校验错误仍返回 HTTP 400。
2. **`internal/web/sessions.go`**
   - **W1（L99-105 `sessionsFilePath`、L770-788 `writeSessionCookie`）**：非 `app.IsLinuxHeadless()` 时不落盘/不读取 `sessions.json`，下发 Cookie 不设 `MaxAge`/`Expires`（会话期 Cookie）。
   - **S2（L249-330 `Create` / `CreateIfPasswordHashMatches` / `createLocked`）**：拆分 `createLocked`，`CreateIfPasswordHashMatches` 在持有 `m.mu` 期间二次核验 `remoteAccessEnabled(curCfg)` 与 `curCfg.AccessPasswordHash == expectedHash`。
   - **S3（L770-788 `writeSessionCookie`）**：Linux 下 `MaxAge` 改为按 `expiresAt.Sub(sessions.now())`（30 天绝对上限）动态计算，不再写死 7 天上限；7 天闲置过期仍由服务端 `isExpiredLocked` 判定。
   - **S4（L730-733 `RemoteAccessEnabled`）**：导出 `remoteAccessEnabled` 供 CLI 离线配置切换复用。
   - **S6（L740-749 `useHostCookieOnly`）**：去掉 `|| cfg.EffectiveListenMode() == app.ListenModePublic`，仅依据实际生效运行模式 `info.Mode == app.ListenModePublic && !info.DirectLocal`（及 `info.IsHTTPS`）决定是否只认 `__Host-minedeck_session`。
   - **S7（L220-247 `persistLocked`、L396-423 `ClearAllStrict`）**：`persistLocked` 返回 `EnsureDataDir`/`json.MarshalIndent`/`atomicfile.Write` 错误；`ClearAllStrict` 在清空内存会话与断 SSE 后向上抛 `persistErr`。
3. **`internal/web/appcfg.go`**
   - **M3（L40-47, L70-74 `handleApp`）**：顶层与 `data` 的 `weakPassword` 均以 `app.IsLinuxHeadless() && info.Session.WeakPassword` 下发。
   - **S1（L114-123 `handleSetConfig`）**：网页已登录会话改密后调用 `sessions.RotateAfterPasswordChange` 若返回 `ok=false`（并发期间自身会话恰被踢），补 `else` 分支调用 `sessions.ClearAll` 与 `clearSessionCookies(w)` 清理其余所有旧会话。
4. **`internal/web/tls_selfsigned.go`**
   - **S6（L106-123 `ValidateListenConfig`）**：`public` 模式无论内置 TLS 还是反代均强制要求 `allowedHosts` 非空。
   - **N4 & S7（L219-352 `BuildSelfSignedCert`/`WriteSelfSignedCertPEM`、L400 `RegenerateSelfSignedTLS`）**：拆分内存签发与原子写盘，`RegenerateSelfSignedTLS` 改用 `app.UpdateConfigStrict`。
5. **`internal/web/auth_limiter.go`**
   - **N3（L584-650 `Unban`、`sourceKeyMatchesPrefix`）**：CIDR 前缀解封改为按 `Contains`/`Overlaps` 扫描清理 `sources` 与 `strictBuckets`（修复 `auth-unban <IP>/32` 返回 `removed=0`）。
6. **`internal/app/app.go`**
   - **S7（L443-563 `ErrConfigWrite`、`UpdateConfigStrict`、`applyConfigMutationLocked`、`saveConfigLocked`）**：新增写盘错误透出接口，落盘失败不改内存配置；原 `UpdateConfig` 签名与行为保持兼容。
7. **`cmd/minedeck/cli_subcmd.go`**
   - **N4 & S7（L414-496 `runSetupCmd`、L540-551 `clearOfflineSessionsFile`、L586-594 `runPasswdCmd`）**：`setup` 先内存构建证书，待 `runSingleWriter` 校验并成功写入配置后再原子写证书（离线写证书失败回滚配置）；离线 `setup`/`passwd` 改用 `app.UpdateConfigStrict` 与 `clearOfflineSessionsFile()`。
   - **S4 & S7（L972-1015 `runConfigCmd`）**：离线分支改用 `app.UpdateConfigStrict`，当修改 `listen-mode` 或 `trusted-proxies` 后 `!web.RemoteAccessEnabled(updated)` 时调用 `clearOfflineSessionsFile()` 清空 `sessions.json`（Windows 下不凭空新建该文件）。
