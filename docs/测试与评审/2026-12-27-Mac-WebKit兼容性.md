# Mac 界面兼容性检查（M1-2）

2026-12-27，Apple 芯片、macOS 27.3。相对基线 `6d5bc0bb` 只增加引擎选择。进入 `tools/ui-dev`，安装锁定依赖及 Playwright WebKit 后运行 `PW_ENGINE=webkit node tests/run.js`。默认仍用 `node tests/run.js`。两个引擎单测均为 11/11。

Playwright 1.63.0 的 WebKit 26.6（2359）四路测试用时 489.5 秒，931/970 通过。对部分失败场景按名称单路复测，筛选命中 19 条，其中首轮失败的 15 条重跑后有 1 条通过，另 4 条为同前缀的已通过用例。下表保留首轮全部失败记录。默认 Chromium 四路用时 400.8 秒，969/970 通过。「narrow-task-toolbox · 窄屏·引导页：长协议能滚到底看完，同意协议那一步走得通，两种手机上都排得下」在 412×915 检测到两个按钮完全透明但仍可点击，单独复测也失败。启动分支沿用原逻辑，未修改产品或放宽断言。相同代码第二次完整运行默认引擎，422.8 秒，970/970 通过。首次 CI 第三分片有一条云服务器换页失败，与本机首轮失败项不同。

## 失败归类

Chromium 专用指测试依赖 CDP。用例类包括错误名、序列化、计数及单路未复现的时序问题。WebKit 待查类按疑似产品兼容性问题跟踪，复现范围限于本次测试，不能据此认定系统 WKWebView 有相同缺陷。真实窗口须另行验收，修复另立任务。

| 类别 | 用例 | 观察与复验 |
|---|---|---|
| Chromium 专用 | app-moved · 无障碍：弹窗与 AI 助手抽屉里没有读不到名字的控件和重名控件 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | app-moved · 无障碍：设置、工具箱与新建页没有读不到名字的控件，也没有指向不同对象的重名控件（同名链接指向同一处的除外） | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | app-moved · 无障碍：首页大卡上的收藏/更多操作/启动/停止/控制台名字带服务器名，整页没有指向不同对象的重名控件 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | inst-files · 请求体还没发完就取消上传（大文件传到一半）：收完的那个留下，这台服务器照样放开，接着能传 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | narrow-inst-settings · 窄屏·内存条：长按看说明、竖着划过都不改数值；点一下、横着拖才改 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | narrow-shell · 窄屏·说明：长按带说明的键弹出、松手不算点击；点一下说明字也弹；点别处收起；鼠标悬停照旧 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·任务进度：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·工具箱的离线皮肤包：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·设置的 AI：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·设置的 Java 运行时：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·设置的云服务器：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·设置的关于与其他：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·设置的手机远程管理：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·资讯：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·首页：显示着的任务胶囊、鼠标停在长排上现着的箭头，都跟着旧页面一起淡出 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·鼠标停在列表上·详情页的文件（交的是 { wrap, list }）：现着的细滚动条跟着旧页面一起淡出，不提前消失 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| Chromium 专用 | page-leave · 换页·鼠标停在列表上·资讯（交的是裸元素）：现着的细滚动条跟着旧页面一起淡出，不提前消失 | 依赖 newCDPSession。WebKit 不提供 CDP，业务断言未执行完。 |
| WebKit 待查 | cloud-shell · 云服务器外壳：里面有没保存的修改又在上传、本机也有没保存的修改：一次一个框，先里面的修改、再里面的上传、再本机的；最后一个选取消时都还在，再按从头问起 | 切页或登录流程记录 Fetch 访问检查错误，需区分请求被取消与实际请求失败。 |
| WebKit 待查 | cloud-shell · 云服务器外壳：里面正在上传时在外层按刷新键先问：继续上传不刷新，离开才刷新；里面没在传的照常刷新 | 切页或登录流程记录 Fetch 访问检查错误，需区分请求被取消与实际请求失败。 |
| WebKit 待查 | inst-files · 从资源管理器拖进来：整栏出虚线框写传到哪，松手弹单子（窗口版也接得住） | 合成 DataTransfer 拖放已被拦截，上传弹窗超时。单路复现，需用访达复测。 |
| WebKit 待查 | kit-controls · 输入框（普通 / 平时是字 / 搜索 / 多行）与焦点环 | 当前 WebKit 键盘焦点没有按用例预期进入按钮。需同时验证系统键盘导航设置。 |
| WebKit 待查 | kit-overlays · 确认框：尺寸圆角、危险默认聚焦取消、遮罩不盖标题栏、Esc 顶层关闭与焦点还原 | 当前 WebKit 键盘焦点没有按用例预期进入按钮。需同时验证系统键盘导航设置。 |
| WebKit 待查 | narrow-inst-files · 文件页：320 窄屏上列表和选中后的那排键也排得下 | 两次触摸后等待 .fm-seln 超时，单路复现。 |
| WebKit 待查 | narrow-inst-net · 新建向导第四步（net-panel pick 模式）：两种手机上排得下 | 出现 ResizeObserver 未交付通知，单路复现，需排查尺寸反馈。 |
| WebKit 待查 | narrow-shell · 窄屏·往后翻页：列表跟着整页滚也取得到下一批；取失败了停在那里，不会一遍遍重发，再滚一下才重试 | 滚动回来未取到重试数据，单路复现。 |
| WebKit 待查 | narrow-task-toolbox · 窄屏·工具箱·导出整合包：从第 1 步走到第 3 步，每步都排得下 | 出现 ResizeObserver 未交付通知，单路复现，需排查尺寸反馈。 |
| WebKit 待查 | remote-auth · 同一个浏览器、同一个地址先连 Linux、换成 Windows 主机、再换回来：登录框照这一次的 401 说，换成 Windows 以后 Linux 记下的标记清掉（Codex r3 第 4 条） | 记录模块导入失败，需在系统窗口区分导航打断与资源缺失。 |
| WebKit 待查 | remote-auth · 登录框开着时在同一个标签页里粘贴 minedeck url 给的地址：令牌收下、登录框关掉、停在原来那一页；没保存的修改还在；令牌不对的照旧要登录 | 切页或登录流程记录 Fetch 访问检查错误，需区分请求被取消与实际请求失败。 |
| WebKit 待查 | router · 主路由还没起来的时候刷新键也能用（窗口版里浏览器自带的关掉了）：程序信息迟迟不回、引导里的两页都刷得动；从引导进了首页，按一次只刷一次 | 刷新期间报告 Load failed，单路复现，需跟踪请求取消时机。 |
| WebKit 待查 | runner · 首个页面只写一次外观和令牌，刷新和新标签页不会恢复，下一次开页相互隔离 | 记录模块导入失败，需在系统窗口区分导航打断与资源缺失。 |
| WebKit 待查 | save-race · 定时任务：保存途中别处也加了同样的一条，读回来以后不再算这一页的，不会存出两条一样的 | 两次分别在并发保存后读到 4 条而非 5 条，目标项仅一条。需核对写入完成时点。 |
| WebKit 待查 | settings-ai-about · 工具页：停留页面每 5 秒刷新最近调用，切换开关不被旧轮询盖掉，空状态跟着开关变 | 记录模块导入失败，需在系统窗口区分导航打断与资源缺失。 |
| WebKit 待查 | welcome · 不合适位置弹出搬家建议卡（B5-20）：支持更改位置、留在这里与移动并重新打开 | 记录模块导入失败，需在系统窗口区分导航打断与资源缺失。 |
| WebKit 待查 | welcome · 沉下去的键看不见也按不到：Tab 不经过它们；排除项页上「不同意并退出」点了不退出 | 当前 WebKit 键盘焦点没有按用例预期进入按钮。需同时验证系统键盘导航设置。 |
| WebKit 待查 | wizard-moved · 插件页：新建时没装上的草稿把每一项都列出来，本地文件写在前面并注明 | 记录模块导入失败，需在系统窗口区分导航打断与资源缺失。 |
| 用例 | inst-files · 正在上传时选「离开」：请求断掉，传完的留下、没传完的不留，去原本要去的地方；连点两次只走一次 | 取消上传的错误名为 cancelled，断言写死 Chromium 的 net::ERR_ABORTED。 |
| 用例 | inst-moved · 定时任务：两个窗口各自增删、改开关与挪文件夹时只按条发差量，另一边加的或挪走的不受影响 | 并发写入后的列表少一条。单路重跑通过，保留时序排查项。 |
| 用例 | runner · 打开页面时 base.css 没请求成（机器忙时本机网络缓冲一时用光）：重开一次，启动画面照样藏着，第一次的报错不算；两次都没请求成的照样算 | 重试时同一句控制台错误收到了两次，断言计数不符。 |
| 用例 | shell · 深浅两色打开根地址 /：经路由装上首页，没有报错，1280×800 不出竖向滚动条，字体和配色都挂上了 | 计算样式返回字体名未带双引号。 |

## Safari 桌面版接口起点

按计划 4.2 的能力清单逐项查阅 MDN Browser Compatibility Data，链接指向各项支持数据。本次 WebKit 26.6 早于 Safari 27.3，不覆盖新版 corner-shape 效果。版本仅表示接口开始可用，部分实现、样式回退和系统窗口宿主能力仍需分别验证。

| CSS 或脚本接口 | Safari |
|---|---|
| [corner-shape](https://github.com/mdn/browser-compat-data/blob/main/css/properties/corner-shape.json) | 27.3 |
| [backdrop-filter](https://github.com/mdn/browser-compat-data/blob/main/css/properties/backdrop-filter.json) | 18（无前缀） |
| [color-mix()](https://github.com/mdn/browser-compat-data/blob/main/css/types/color.json) | 16.2 |
| [:has()](https://github.com/mdn/browser-compat-data/blob/main/css/selectors/has.json) | 15.4 |
| [scrollbar-width](https://github.com/mdn/browser-compat-data/blob/main/css/properties/scrollbar-width.json) | 18.2 |
| [zoom](https://github.com/mdn/browser-compat-data/blob/main/css/properties/zoom.json) | 3.1 |
| [CompressionStream](https://github.com/mdn/browser-compat-data/blob/main/api/CompressionStream.json) | 16.4 |
| [transferControlToOffscreen](https://github.com/mdn/browser-compat-data/blob/main/api/HTMLCanvasElement.json) | 16.4 |
| [checkVisibility](https://github.com/mdn/browser-compat-data/blob/main/api/Element.json) | 17.4 |
| [inert](https://github.com/mdn/browser-compat-data/blob/main/api/HTMLElement.json) | 15.5 |
| [webkitdirectory](https://github.com/mdn/browser-compat-data/blob/main/api/HTMLInputElement.json) | 11.1 |

系统 WKWebView 上的实测以计划 4.11 和真窗口验收为准。拖动使用原生事件，不依赖 `-webkit-app-region`。D7 自用范围仍为 Apple 芯片和 macOS 27.3，公开分发的最低系统版本留到 M5-5 决定。
