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

需要 Node.js 22 或更新版本。在本目录下运行：

```powershell
npm install
npx playwright install chromium
```

第二步可以省掉：找不到 Playwright 自带的 Chromium（没装，或者装的是别的版本）时，会自动改用本机装的 Google Chrome。要指定浏览器，设环境变量 `CHROME=<chrome.exe 的完整路径>` 或 `PW_CHANNEL=msedge`。

## 看界面

```powershell
npm run mock      # 启动仿真后端，然后用浏览器打开 http://127.0.0.1:27390/
```

默认用 27390 端口，避开 MineDeck 自己的 27333；要换端口就运行 `node server.js <端口>`。界面在根地址 `/`，旧地址 `/next/` 是同一套界面的另一个入口。要看手机上的样子，把浏览器窗口拖窄到 1024 以下，或者用开发者工具的设备模式。

## 界面测试

```powershell
npm test                            # 跑全部，全部通过时退出码为 0
node tests/run.js router            # 只跑「文件名 · 用例名」匹配的（参数是正则），如 node tests/run.js 标题栏
node tests/run.js --jobs=1          # 一条一条跑（查偶发、要看先后的时候用）
```

默认分几路同时跑（最多 4 路，`--jobs=N` 可以改）：每一路是一个单独的 node 进程，有自己的浏览器，结果谁先跑完谁先打出来。哪一路中途死了、用例没报回结果，算失败。

什么时候跑：`internal/web/ui/` 或 `tools/ui-dev/` 下只要有改动就跑全部；发版前在最终代码上必跑一次。只改了 Go、没碰这两处的不用跑。

一页一个文件：`tests/<页面>.test.js` 导出 `{ "用例名": async t => { … } }`。每条用例都起一份自己的仿真后端、开一个全新的浏览器上下文（1280×800），跑完统一查页面报错。`t` 是 `tests/helpers.js` 里的 `Case`：`t.open(hash, { theme, host, mobile, query, setup })` 开页（`host: true` 模拟窗口版，宿主函数调过哪个记在 `window.__host`；`mobile: true` 照手机开，触屏、没有悬停），`t.state({...})` 摆仿真状态（同 `/__mock/state`），`t.mock.state` 直接读仿真后端的数据，`t.until`、`t.ok`、`t.eq` 等着和断言。用例故意摆出 400、500 这类响应时写 `t.allowStatus(400)`：只放过浏览器为这几个状态码记的那一条，别的报错照样算失败。`t.allowErrors = true` 放过控制台里的全部报错（页面脚本自己抛的错仍算），只在预期的报错不是状态码时用。`router.test.js` 用 Playwright 的 `route` 托管一张夹具页和几个夹具页面，直接引真的 `js/core/router.js` 测生命周期，夹具不落进 `internal/web/ui`。

测试不要和 `go test ./...` 同时跑，也尽量别紧跟着它跑：那种时候偶尔会有一两条用例因为页面报 `net::ERR_NO_BUFFER_SPACE` 没过（2026-12-07 碰上三次，原因没查明，当时本机的连接数并不多）。碰上了单独重跑那一条（`node tests/run.js "<用例名里的几个字>"`），单跑都过。报错后面的括号里是没请求成的文件。正好落在样式表上时，`t.open` 会换一个浏览器上下文重开一次，并打印一行「样式表没请求成，重开一次」。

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
