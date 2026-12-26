# 前端开发工具（tools/ui-dev）

改 `internal/web/ui/` 下的前端时用：不需要 Windows，也不需要 Go 后端，在浏览器里就能看界面、跑界面测试、把各页放到手机宽度下看。

| 文件 | 作用 |
|---|---|
| `server.js` | 仿真后端：直接托管 `internal/web/ui/`，`/api/*` 返回内存里的假数据（4 台服务器、2 条隧道等） |
| `news-mock.js` | 仿真后端里「资讯」的一段，`server.js` 引它 |
| `tests/run.js` | 界面测试的运行器，用例在 `tests/<页面>.test.js` |
| `narrow-look.js` | 把各页放到手机（或任意）宽度下量一遍排没排下，顺手截图 |
| `browser.js` | 起浏览器：Playwright 自带的，没有就用本机的 Google Chrome |

## 准备（只需一次）

需要 Node.js 22.7 或更高版本。CI 使用 Node.js 24。在本目录下安装锁文件指定的版本。

```powershell
npm ci
npx playwright install chromium
```

找不到 Playwright 自带的 Chromium 时会自动使用本机安装的 Google Chrome，此时可省略第二步。要指定浏览器，设环境变量 `CHROME=<chrome.exe 的完整路径>` 或 `PW_CHANNEL=msedge`。

## 看界面

```powershell
npm run mock      # 启动仿真后端，然后用浏览器打开 http://127.0.0.1:27390/
```

默认用 27390 端口，避开 MineDeck 自己的 27333；要换端口就运行 `node server.js <端口>`。界面在根地址 `/`，旧地址 `/next/` 是同一套界面的另一个入口。要看手机上的样子，把浏览器窗口拖窄到 1024 以下，或者用开发者工具的设备模式。

## 界面测试

```powershell
npm test                                    # 单元测试和全部浏览器用例
npm test -- --jobs=2 --report=timings.json  # 低配置机器限制并行数，保存各用例耗时
node tests/run.js router --jobs=1           # 串行复现，「文件名 · 用例名」匹配正则
npm run test:changed -- --list              # 只预览当前改动会选中哪些组
npm run test:changed -- --base=origin/main  # 按基准提交至工作区的差异运行
```

**日常开发**可用 `npm run test:changed`。默认比较当前工作区和 `HEAD`，包括已暂存、未暂存和未跟踪的界面文件。脚本按页面、窄屏和跨页用例组筛选。改动公共模块、仿真后端、运行器或无法判断范围时，自动运行全量。无相关改动时以退出码 2 提示检查基准。筛选结果只用于开发自测。

**合并前**，凡涉及 `internal/web/ui/` 或 `tools/ui-dev/` 的改动都要在本机运行全量。**发版前**在最终代码上再跑一次全量。Go 全量和界面全量分开运行。机器负载较高时建议先用 `--jobs=2`，诊断单个用例可用 `--jobs=1`。

运行器先执行 `tests/unit/*.test.cjs`，再执行浏览器用例。默认并行数为可用处理器数量的一半，向下取整，最少 1 路，最多 4 路。每路有独立进程和浏览器，完成一条后领取下一条。单元测试跳过、用例为空、子进程提前退出、结果缺失或断言失败都会使测试返回非零退出码。运行结束时列出耗时最长的五条用例。可选的 `--report` 记录总耗时、各条用例耗时（毫秒）、创建上下文次数和首次加载失败后的重开次数。

**CI** 在涉及上述两个目录或 `.github/workflows/ui.yml` 的 PR 和 `main` 推送上运行，也支持手动触发。CI 通过 `PW_CHANNEL=chromium` 使用完整 Chromium 的无头模式，三个 Ubuntu 任务分别运行 `--part=1/3`、`--part=2/3`、`--part=3/3`，每个任务两路并行。所有任务都运行单元测试，浏览器用例按固定顺序轮流分配，每条只归一个任务。任一任务失败不取消其他任务。各分片的耗时报告保留 7 天。CI 不使用本地改动筛选。

### 编写与排查

一页一个文件：`tests/<页面>.test.js` 导出 `{ "用例名": async t => { … } }`。每条用例都起一份自己的仿真后端、开一个全新的浏览器上下文（1280×800），跑完统一查页面报错。`t` 是 `tests/helpers.js` 里的 `Case`：`t.open(hash, { theme, host, mobile, query, setup })` 开页（`host: true` 模拟窗口版，宿主函数调过哪个记在 `window.__host`；`mobile: true` 照手机开，触屏、没有悬停），`t.state({...})` 摆仿真状态（同 `/__mock/state`），`t.mock.state` 直接读仿真后端的数据，`t.until`、`t.ok`、`t.eq` 等着和断言。用例故意摆出 400、500 这类响应时写 `t.allowStatus(400)`：只放过浏览器为这几个状态码记的那一条，别的报错照样算失败。`t.allowErrors = true` 放过控制台里的全部报错（页面脚本自己抛的错仍算），只在预期的报错不是状态码时用。`router.test.js` 用 Playwright 的 `route` 托管一张夹具页和几个夹具页面，直接引真的 `js/core/router.js` 测生命周期，夹具不落进 `internal/web/ui`。

对轮询、倒计时和防抖，可以在 `setup` 安装 Playwright 时钟并推进到指定时刻。对并发响应，先拦住请求，等另一次操作完成后再放行，核对最终状态。需要真实动画时长的断言应使用页面内事件计时。

运行器不重跑失败用例。首次打开页面时，若同源样式表连接失败，或同源脚本、字体和图片发生 `net::ERR_NO_BUFFER_SPACE`，且仿真后端没有收到写请求，才换浏览器上下文重开一次。控制台记录文件路径和错误码。HTTP 失败、业务请求失败、其他页面错误和持续的加载故障仍按原有断言处理。排查时先看报告和报错中的文件路径，再串行复现。

## 手机上的样子（窄屏）

浏览器宽度小于 1024 时界面换成窄屏排法（做法见 `docs/计划/2026-12-21-手机窄屏版-做法.md`）。改了哪一页，就把它放到手机宽度下看一遍：

```powershell
node narrow-look.js                                  # 每一页都量，报出排不下的地方
node narrow-look.js "inst-" --out=shots              # 只看详情页的几页，顺手截图
node narrow-look.js home --size=412x915 --theme=light --out=shots --full
```

它报的是眼睛看得到的毛病：伸出屏幕、被切掉、字挤成竖条、两处字叠在一起、按不到、被别的东西压住。只看刚打开的样子，别的状态写进 `tests/narrow-<页面>.test.js`，用 `tests/narrow.js` 的 `openNarrow` 和 `checkPage`。

## 注意

- 仿真后端的数据是假的，只用来看界面、测交互。后端逻辑用 `go test` 测：`internal/themes` 在任何平台都能跑，其余包需要 Windows。
- 浏览器里没有 WebView2 宿主。用例里传 `host: true` 时会模拟宿主注入的窗口函数，标题栏才有最小化、最大化、关闭三键；用 `npm run mock` 手动打开时没有。启动画面只在有宿主函数、且注入了本次启动的 ID（`window.__MD_BOOT`）时播放。
- 改了界面文字、选择器或交互，同步改对应的用例；新加交互时顺手补一条。
- 要模拟某种场景（服务器列表为空、首启引导、部署失败、开启远程访问、老版本实例），看 `server.js` 里 `/__mock/state` 的说明。
- 地图导入的仿真数据是按来源的名字装样子的：路径或上传的文件名里带 `bedrock`、`multi`、`newer`、`xss` 等字样，就得到对应的那种检测结果，清单在 `server.js`「地图导入」那一节的开头。
