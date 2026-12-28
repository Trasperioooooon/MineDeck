# Rust 与 Slint 原生桌面迁移评估方案评审（2026-12-26）

对象是《MineDeck 原生桌面迁移评估方案》评审稿 1.0（2026-12-26，Codex 出稿，标注「未立项」，文件名 `2026-12-26-Rust与Slint原生桌面迁移评估方案.md`）。评审时该稿尚未入库，下文按它的节号引用，每条意见先写明方案的说法。

方案自述依据 PR #96 分支的 `aeaf2904` 核对。该提交相对 `main` 的 `a5f8f94c` 只改了 `tools/ui-dev/`、`.github/workflows/ui.yml`、`AGENTS.md` 和 `docs/` 下三份文档，产品代码一致，所以本次对着 `a5f8f94c` 的代码逐条核对。Slint 一侧的事实取自它仓库的 `v1.19.0`、`v1.19.1` 标签和在线文档，WebView2 一侧取自微软的接口文档，出处列在文末。

本次只读代码和文档：没有改程序，没有在 Windows 上实测任何数字，没有编译 Slint。采纳哪些意见、原型做不做，等作者定。

**结论**：方案对仓库现状的描述准确，生命周期、控制台和云端三处风险识别到位，没有夸大收益。作为立项依据仍有三处不足：

1. 没有现版的实测和用户反馈支撑「需要迁移」这一前提。
2. 没有比较「优化现有 WebView2 宿主」这一成本低得多的选项。
3. 通过线只能说明收益测得到，不能说明收益抵得上成本。

建议暂不批准方案第 09 节的 20 人日原型，先完成本文第 4 节的第一、二步，再决定原型的去留和范围。意见共 12 条：主要 6 条（F1 至 F6），次要 6 条（M1 至 M6）。

## 1. 核对属实的内容

| 方案的说法 | 结果 | 依据 |
|---|---|---|
| 第 02 节：界面有 136 个 JS、40 个 CSS，合计 86,824 行；`pages` 下 55 个 JS，首页 6 个、服务器详情 18 个 | 属实 | 对 `internal/web/ui/` 计数，JS 62,495 行、CSS 24,329 行 |
| 第 02 节：8 条主路由 | 属实 | [main.js](../../internal/web/ui/js/main.js) |
| 第 04 节：窗口循环返回后执行 `stopAll()` | 属实 | [main.go](../../cmd/minedeck/main.go)，`openWebView` 返回后调用 |
| 第 05 节：调用方判定区分界面与本机 API | 属实 | [server.go](../../internal/web/server.go) 的 `callerOf` 按 `Sec-Fetch-Site: same-origin` 区分 `SrcUI` 与 `SrcAPI` |
| 第 05 节：表中列出的接口 | 属实 | 同上，路由登记处 |
| 第 06 节：控制台上限 50,000 行、32 MiB；SSE 只传文本，没有事件编号和回放结束标记 | 属实 | [procutil.go](../../internal/procutil/procutil.go)、[console.go](../../internal/web/console.go) |
| 第 06 节：现有测试用 5 万行、30 秒、过滤命中 11 行 | 属实 | [inst-console.test.js](../../tools/ui-dev/tests/inst-console.test.js) |
| 第 07 节：云端外壳创建跨源 iframe，签发入口前检查 `frameOK` | 属实 | [cloud.js](../../internal/web/ui/js/shell/cloud.js)、[manager.go](../../internal/cloudconn/manager.go) 的 `Entry` |
| 第 08 节：外观偏好存在 `localStorage` | 属实 | [MASTER.md](../../design-system/MASTER.md) 第 2.1 节 |
| 第 13 节：发布工作流保留 Linux 双架构并禁用 cgo | 属实 | [release.yml](../../.github/workflows/release.yml) |
| 第 02 节：全量测试由 943.0 秒减至 835.8 秒，原有 864 条用例 | 与 PR #96 的描述一致 | 本次没有重跑 |
| 第 14 节：Slint `v1.19.0` 声明 Rust 1.95 | 属实 | 该标签 `Cargo.toml` 的 `rust-version = "1.95"`。1.19.0 于 2026-11-16 发布，当前最新是 2026-11-24 的 1.19.1 |
| 第 14 节：三种许可及免版税许可的署名条件 | 属实 | 该标签的 `LICENSE.md` 和免版税许可全文 |
| 第 12 节：无窗口测试后端是内部 crate，补丁版本可能有破坏性变更 | 属实 | 该标签的 `internal/backends/testing/README.md`。「不绘制像素、文字按固定尺寸测量」一句本次没有核对 |
| 第 09、11 节：原型 3+5+6+6 为 20 人日，各阶段合计 175 至 275 人日 | 算术无误 | |

同意方案第 03 节推荐的架构。`internal/procutil` 的 Job Object 设了 `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`，Java 和 frpc 进程在 Go 进程结束时一并结束（[proc.go](../../internal/inst/proc.go)、[tunnel.go](../../internal/tunnel/tunnel.go)）。核心因此必须留在 Go 进程里，窗口崩溃不能波及它。方案第 04 节（把「窗口消失」和「退出」拆成两个事件）和第 06 节（控制台数据流与断线恢复）是全文质量最高的两节。

## 2. 主要意见

### F1 缺少问题陈述和现版基线

方案第 01 节以「资源紧张的电脑上的表现」作为投入理由，第 10 节说明所有阈值「尚无实测」。

- 仓库里没有现版 Windows 窗口的内存或启动耗时记录。`PRODUCT.md` 的「Evidence on Hand」写明没有性能对比数据。
- 截至评审时仓库共有 10 个 issue（#44 至 #50、#53、#61、#97），没有一条反映 MineDeck 自身占用内存多或启动慢。
- 现版基线被安排在原型的 A 阶段（3 人日），也就是原型获批之后才知道现状是多少。

建议：把基线测量从原型里拿出来先做。它不需要 Rust，结果直接决定原型值不值得做。

### F2 备选方案缺少「优化现有 WebView2 宿主」

方案第 03 节比较了四个选项，保留 WebView2 的只有「维持」一项，即不做任何改动。

- 方案的目标场景是「和游戏一起运行」。这时窗口通常已经收进托盘。
- 现版收进托盘只调用 `ShowWindow(SW_HIDE)`（[tray_windows.go](../../cmd/minedeck/tray_windows.go) 的 `hideToTray`、`hideTrayWindow` 和关窗处理）。宿主代码没有调用 WebView2 的任何降内存接口。
- WebView2 提供两组接口，微软文档说明它们用于应用不可见时降低内存，二者选一、不混用：
  - `ICoreWebView2_3::TrySuspend` 与 `Resume`：挂起后脚本和定时器停止。
  - `ICoreWebView2_19::MemoryUsageTargetLevel` 设为 Low：脚本和网络连接保持。
- 宿主已经在按 vtable 调用 `ICoreWebView2_3`（[webviewdownload_windows.go](../../cmd/minedeck/webviewdownload_windows.go)），接入手段是现成的。
- 更进一步是托盘状态下销毁 WebView2、恢复时重建。这要求先把「窗口消失」和「退出」拆开，正是方案第 04 节要做的事。
- 控制台现在把 5 万行全部建成 DOM 节点（[console.js](../../internal/web/ui/js/pages/inst/console.js) 的 `MAX_LINES`，测试断言节点数为 50000）。按可见行绘制同样可以在网页里做，取舍与原生版相同，见 F5 的跨行选中。

以上各项的效果都没有实测。建议在 F1 的基线之后做一次托盘状态的降内存试验，把结果作为第 03 节的第五个选项参与比较。

### F3 通过线不能回答「值不值」

方案第 10 节规定两项主收益满足其一即可继续：低配机常驻内存降 25% 且不少于 50 MiB，或日常重开快 20% 且不少于 300 毫秒。

- **内存一项单独达标即可放行。** 自绘窗口的进程占用低于 WebView2 的多进程结构，在原型之前就大致可以预期（评审方的估计，没有实测）。这条线检验的是能否测到差异。原型在收益上能提供的新信息有限，真正不确定的是可行性和成本。
- **没有把收益放回使用场景衡量。** 与 MineDeck 同时运行的是 Minecraft 客户端和服务端两个 Java 进程。建议通过线改用相对整机可用内存的口径，并由作者事先给出「省多少才值得维护两套界面」的数。
- **内存口径是窗口可见时的首页静置。** 目标场景下的托盘状态没有列为主口径。
- **启动口径没有说明启动画面怎么算。** 现版冷启动播放封顶 1 秒的启动画面（[splash.js](../../internal/web/ui/js/shell/splash.js) 的 `CAP_MS = 1000`，MASTER 第 5 节），方案第 08 节又要求原型保持相同动效。两版都保留启动画面时，300 毫秒的差异用户感知不到。
- **退化检查用 20 次重开的 P95。** 20 个样本的 P95 实际是第二大的读数，一次抖动就可能越过 10% 的退化线。建议这一组只比中位数和最大值，并逐次列出读数。

### F4 云端的结构性代价没有计入估算

方案第 07 节已经指出：原生窗口必须自己理解远端接口，远端的版本差异会成为桌面客户端的问题。这一判断正确，但没有进入第 11 节的估算。

- 现在界面与服务端编在同一个程序里，云服务器的界面由远端自己提供，界面和接口之间不存在版本差。
- `internal/web` 当前登记了 278 条路由，属于内部约定，没有兼容性承诺。
- 原生化之后只有两种结局：
  - 这些接口成为跨版本长期兼容的契约，每个页面的数据层都要带上「连接」和「远端版本」两个维度。
  - 云端继续使用内嵌网页，WebView2 不能退役，云端用户同时加载两套运行时，旧宿主长期维护。
- 因此云端不是 P4 的一项功能，而是 P1 至 P3 每个页面的设计前提。第 11 节把「完整云服务器管理」与 AI、MCP、游戏内伙伴、音乐和语音合计为 30 至 50 人日，原型 D 阶段只验证两条只读路径，不足以支撑这一估算。

建议：原型之前由作者决定云端的终态。若接受云端长期保留内嵌网页，方案第 13 节的「退役旧宿主」和第 10 节的收益都要按「WebView2 仍在」重写。

### F5 现有设计里有 Slint 目前不具备或刚具备的能力，方案没有点名

方案第 08 节只写了「验证模糊、阴影、遮挡和减少动态」「达不到的效果列出对照图」，第 14 节首批只试 FemtoVG 和软件渲染，Skia「必要时另测」。下面几项可以在原型之前确定。

| 现有设计 | Slint 的现状 | 后果 |
|---|---|---|
| 底部胶囊和向导按钮半透明加背景模糊（MASTER 第 9 节第 6 条，样式里 11 处 `backdrop-filter`） | `Rectangle` 的 `backdrop-blur` 在 1.19.0 新增。更新日志写「Skia and FemtoVG only」，在线文档写只有 Skia 支持、其余渲染器不绘制模糊 | 软件渲染器不满足这条硬约束。渲染器要先按保真度定下来，再做第 10 节的测量，否则数据要重测 |
| 全部连续曲率圆角（MASTER 第 4.4 节，样式里 43 处 `corner-shape`） | 只有圆弧圆角。文档和 1.13 至 1.19.1 的更新日志里没有超椭圆 | 外观降级为普通圆角，或逐个自绘。需要作者确认 |
| 控制台日志的选中和复制（方案第 06 节的验收含跨屏复制） | `Text` 没有选中能力。`StyledText` 的 `selectable` 在 1.19.0 新增，接口以单个元素为单位，文档没有跨元素选中。只读 `TextInput` 可以选中，但只有一种文字颜色 | 「按可见行绘制」与「跨行选中」相冲突，是可行性上最大的不确定项。方案把它列为停止条件，却排在 C 阶段 |
| AI 助手的 Markdown（[md.js](../../internal/web/ui/js/lib/md.js) 渲染表格、引用块、代码块） | `StyledText` 的文档列出不支持标题、图片、表格、引用块 | 要自行组合元素实现 |
| 从资源管理器拖入文件（导入页、文件页、待装清单等 8 个脚本） | `DropArea` 在 1.17.0 新增，`DataTransfer` 携带文件路径在 1.18.0 新增。文档只说「在支持的平台上」接受其他程序的拖放，没有列出平台 | Windows 上能否接收要实测 |

方案依赖的能力大多发布不足八个月：

- 1.16.0（2026-04）：`StyledText`。
- 1.17.0（2026-06）：`DragArea` 和 `DropArea`、`SystemTrayIcon`、`Tooltip`、只读输入框可选中。
- 1.18.0（2026-09）：`WindowMoveArea`（无边框窗口拖动）、`DataTransfer` 携带文件路径。
- 1.19.0（2026-11）：`backdrop-blur`、`StyledText` 的选中。

方案只记录了版本号，没有评估成熟度。建议把上表列入方案第 08 节，前三项作为原型最先验证的内容。

### F6 估算和验证安排不符合本仓库的实际约束

方案第 11 节以人日和人月估算，第 14 节把处置责任分给「Go 核心负责人」「云端负责人」「发布负责人」「界面负责人」「测试负责人」。

- `AGENTS.md` 约定的角色只有作者、主会话和被派出的 worker，上述角色并不存在。
- 本仓库的瓶颈在两处：
  - 界面改动须先出草图并经作者确认（`AGENTS.md`「要作者明说才做」）。
  - Windows 真窗口的验证只能在真机上做（自 [2026-10-28 的日志](../日志/2026-10/2026-10-28-只能在用户的Windows电脑上做的验证.md)起一直如此）。
- 原生化之后，文字渲染、输入法和缩放从宿主薄层的问题变成整套界面的问题，真机验证面随之扩大。
- 方案第 10 节的对照要求两台指定配置的机器，每版每机 28 次计时启动，共 112 次，其中 20 次要重启系统，另加重负载一组。方案没有说明由谁、用什么工具完成。
- 第 11 节没有单列测试迁移。`tools/ui-dev/tests/` 现有 864 条用例、35,258 行，相当于界面脚本行数的一半以上。方案第 12 节要求原生端另建用例并保留全部网页用例。
- 网页界面因手机、局域网和 Linux 无界面版必须长期保留（`PRODUCT.md`「Operating Context」），原生界面是纯增量。方案在第 11 节「长期负担」提到这一点，没有量化。

建议：估算改用本仓库的约束来表达，即需要作者确认的草图和对照图数量、需要真机完成的验证轮次，并补上测试迁移和双端维护两项。

## 3. 次要意见

### M1 六种语言不是现有约束

方案第 02 节把「六种语言」与单文件、七套主题并列为「均需保留」。程序界面目前只有简体中文，没有多语言机制。六语是作者 2026-12-25 定下、尚无方案的事项（[现状](../现状.md)「作者定了、还没动手」，`PRODUCT.md`「语言」）。

- 方案第 08 节的「首批即覆盖」六语和「两端共享参数定义」，以一个尚不存在的机制为前提。
- 多语言和原生迁移改的是同一批文案，二者的先后需要先定。
- Slint 自带 `@tr`（gettext 或内嵌译文）。它与网页端将采用的机制如何共用一份文案，要在多语言方案里一并考虑。

### M2 Mac 的路线要一并决定

[待办](../待办.md)里 Mac 后续阶段计划做 WKWebView 窗口和菜单栏图标，即「薄宿主加共用网页界面」。Windows 改用 Slint 之后，要么 Mac 也改用 Slint（估算和收益都要重算），要么桌面两端采用不同的界面技术。方案只写「Mac 桌面版另行评估」。

### M3 分发风险的验证排得太晚

`PRODUCT.md` 写明程序没有商业代码签名，程序和 frpc 已有被误报的情况，仓库为此有 [defender_windows.go](../../cmd/minedeck/defender_windows.go)。没有签名的程序向磁盘释放并启动另一个没有签名的可执行文件，可能加重拦截。

这项验证只需要一个最小的 Slint 程序和一段释放代码，却排在 D 阶段的「打包与回退演练」。建议提到 A 阶段。结果不可接受时，「单文件下载」这一卖点（`PRODUCT.md`「Positioning」）与双进程方案直接冲突，后面的工作不必做。

### M4 许可路线可以收窄

主程序是 AGPL-3.0-only。Slint 走 GPL-3.0-only 一路时，GPLv3 第 13 条和 AGPLv3 第 13 条允许二者组合，方案建议优先复核这条路线是对的。

免版税许可附带署名、不得单独分发、不得暴露其 API 等条件。按评审方的理解，这些条件与 AGPL 第 10 条「不得附加进一步限制」相抵，不适合叠加在 AGPL 作品上。GPL 路线可用，建议从方案里去掉「若选免版税许可」一句。以上不是法律意见。

### M5 原型范围与 20 人日的上限不匹配

四个阶段包含父子进程协议、版本握手、只读首页、启停、崩溃恢复、嵌入释放、可检索的控制台、5 万行回放、选中复制、两套主题、六语样本、跨屏缩放、富文本、两种云端连法、同名目标切换、两机对照、打包和回退演练。

- 云端只读路径要先在 Go 一侧新增按连接转发的接口（方案第 07 节「拟新增」），属于安全敏感的新代码。
- 方案第 09 节规定来不及的项目「标记未验证」，第 15 节的放行依据又要求四类证据齐备。两处合起来，较可能的结果是「限定补测」。

建议缩小范围并调整次序，见第 4 节。

### M6 文档细节

- 方案链接的 `docs/日志/2026-12/2026-12-26-界面全量测试提速与时序修复.md` 只存在于 PR #96 的分支。方案若先于该 PR 合入，链接失效。
- Slint 的可复核样本建议改为 1.19.1，其中有 Windows 上资源管理器重启后恢复托盘图标等修复。
- 方案第 05 节「拟新增」的桌面会话设计合理，但没有说明属于哪一阶段。按现在的代码，`SrcUI` 与 `SrcAPI` 在权限判断上没有区别（都经 [ops.go](../../internal/ops/ops.go) 的 `Human()`），区别只在操作记录的来源。原型阶段可以沿用现有本机令牌，新会话类型留到 P1。

## 4. 建议的做法

1. **先量现版。** 在 Windows 真机上记录三种状态下的内存（窗口可见的首页、控制台载入 5 万行、收进托盘）以及冷启动和重开的耗时。口径沿用方案第 10 节的「计数边界」。
2. **试托盘状态下的降内存。** 给收进托盘接上 F2 所列的 WebView2 接口之一，重量一遍，与第 1 步对比。
3. **生命周期拆分单独立项。** 方案第 04 节的工作是两条路共同的前提，现版也能受益。
4. **先定不需要原型就能定的事。** 云端的终态（F4）、六语与迁移的先后（M1）、Mac 的路线（M2）、连续曲率圆角能否放弃（F5）。
5. **仍要做原型时，调整次序。** 把可能一票否决的三项提到最前面，它们都不需要先接通 Go：
   - Skia 渲染下的无边框窗口：背景模糊、中文输入法候选位置、韩文补字、缩放和跨屏。
   - 5 万行带颜色日志的跨行选中、复制和检索。
   - 启用系统默认防护的干净 Windows 上，释放并启动第二个可执行文件的拦截情况。

## 5. 没有验证的

- 没有在 Windows 上实测现版或任何原型的内存和启动耗时。F3 关于内存差异的预期是估计。
- 没有编译或运行 Slint。F5 的各项来自 Slint 的文档和更新日志，在线文档标注为下一版本的未发布文档，可能与 1.19.1 有出入。
- F2 的 WebView2 接口在本仓库的宿主上能否顺利接入、能降多少，没有试。
- M4 的许可判断没有经过法律复核。
- 方案第 02 节引用的测试耗时没有重跑。

## 6. 出处

- Slint `v1.19.0` 标签：[Cargo.toml](https://github.com/slint-ui/slint/blob/v1.19.0/Cargo.toml)、[api/rs/slint/Cargo.toml](https://github.com/slint-ui/slint/blob/v1.19.0/api/rs/slint/Cargo.toml)、[测试后端说明](https://github.com/slint-ui/slint/blob/v1.19.0/internal/backends/testing/README.md)、[LICENSE.md](https://github.com/slint-ui/slint/blob/v1.19.0/LICENSE.md)、[免版税许可](https://github.com/slint-ui/slint/blob/v1.19.0/LICENSES/LicenseRef-Slint-Royalty-free-2.0.md)。
- Slint `v1.19.1` 标签的[更新日志](https://github.com/slint-ui/slint/blob/v1.19.1/CHANGELOG.md)和[发布页](https://github.com/slint-ui/slint/releases)。
- Slint 在线文档：[Text](https://docs.slint.dev/latest/docs/slint/reference/elements/text/)、[StyledText](https://docs.slint.dev/latest/docs/slint/reference/elements/styledtext/)、[TextInput](https://docs.slint.dev/latest/docs/slint/reference/keyboard-input/textinput/)、[Rectangle](https://docs.slint.dev/latest/docs/slint/reference/elements/rectangle/)、[Window](https://docs.slint.dev/latest/docs/slint/reference/window/window/)、[拖放](https://docs.slint.dev/latest/docs/slint/guide/development/drag-and-drop/)、[翻译](https://docs.slint.dev/latest/docs/slint/guide/development/translations/)。
- WebView2：[ICoreWebView2_3](https://learn.microsoft.com/en-us/microsoft-edge/webview2/reference/win32/icorewebview2_3)（`TrySuspend`）、[ICoreWebView2_19](https://learn.microsoft.com/en-us/microsoft-edge/webview2/reference/win32/icorewebview2_19)（`MemoryUsageTargetLevel`）。
