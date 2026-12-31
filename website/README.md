# MineDeck 官网

minedeck.cn 的源码。纯静态站，中英文各一套页面，构建后只有 HTML、CSS、JS、字体、图片和几份 JSON，不需要后端。

浏览器不请求 GitHub。版本、贡献者、Star 数、提交活动都在构建时取好，写进页面和 `data/` 下的 JSON。页面上指向 GitHub 的链接只是备用入口，统一标「↗」。

仓库里现有的 `site/`（GitHub Pages 介绍页，由 `.github/workflows/pages.yml` 发布）与本目录互不相干。

## 页面

| 路径 | 内容 |
| --- | --- |
| `/` | 首页：四个起点（从头开、有整合包、有存档或旧服务器、有云服务器）各走三步，第四步「朋友进来」共用；进服前核对四项（带勾选框）、启动失败的横幅、已经在开服（四张图标卡片）、收尾 |
| `/download/` | Windows 和 Linux 两个面板，上面是文件与首次运行，下面是接着做的四步；另有测试版和伙伴模组。Linux 面板只在展示的版本带 Linux 压缩包时出现 |
| `/features/` | 功能：18 组归进五类，每类一个图标方块和一张界面，每组一行（带各自的图标），点开看要点和细节，个别组里另有示意图（`arts`，展开时播一遍）或界面（`shots`）；测试版功能单独标注 |
| `/releases/` | 更新日志：按大版本分组，可按稳定版 / 测试版筛选（`?channel=beta`），有系列跳转 |
| `/releases/<tag>/` | 单个版本：摘要、文件表、SHA-256、发布说明全文和目录、上一版 / 下一版、版本跳转 |
| `/docs/` | 文档中心首页：静态搜索框、按要做的事找（四组链接）、8 个主题分类的全部文章 |
| `/docs/<分类>/<文章>/` | 文档正文页：三栏布局（左目录树 / 中正文 / 右本页目录）、上下篇翻页、最后更新时间与反馈预填 |
| `/help/` | 快速开始（与下载页的四步同一份文案）、常用入口、常见问题与数据位置的文档入口、已知限制 |
| `/feedback/` | 三种送出方式的说明，以及问题与建议表单：支持 `?version=` / `?kind=` / `?doc=` / `?title=` 预填并生成脱敏报告 |
| `/about/` | 项目简介、贡献者、52 周活动、每月发布数、许可证、致谢、声明 |
| `/404.html` | 中英双语 404 |
| `/feed.xml` | Atom 订阅，最多 20 个最近版本（`feedCount`） |
| `/data/*.json` | `releases.json`、`latest.json`、`stats.json`，以及搜索索引 `docs-index.zh.json` / `docs-index.en.json` |

英文页在 `/en/` 下，结构相同。`/changelog/` 是旧地址，跳转到 `/releases/`。

路由集中在 `src/routes.mjs`：新增页面时在 `ROUTES` 里加一项，并在 `src/pages/` 写对应模块。导航和页脚也从这里读取。

## 目录

```
website/
├── build.mjs              构建入口（只用 Node 自带模块）
├── serve.mjs              本地静态服务器，行为接近 OSS 静态托管
├── site.config.json       仓库、站点地址、镜像模板、备案号、贡献者排除名单、反馈通道
├── lib/
│   ├── fetch.mjs          从 GitHub 拉数据写进 data/
│   ├── data.mjs           把 data/ 整理成页面用的模型（分组、上下版本、活动等）
│   ├── markdown.mjs       Release 说明 + 文档中心 Markdown 解析与安全白名单
│   ├── docs.mjs           文档扫描、_meta 目录树、git log 更新时间、搜索索引生成
│   ├── doc-checks.mjs     文档中心强校验（字段/order/断链/锚点/缺图/隐私泄露扫描）
│   └── checks.mjs         全站产物检查
├── data/                  构建输入（随仓库提交，可离线构建）
│   ├── releases.cache.json
│   ├── repo.json          Star 等仓库信息快照
│   ├── contributors.json
│   ├── activity.json      每日提交数
│   └── avatars/           贡献者头像（96px）
├── docs-content/          文档中心 Markdown 源文件（新增文档只需添 .md）
│   ├── _meta.json         8 个分类的顺序、图标、中英文标题简介
│   ├── _template.md       文章模板
│   ├── CONTRIBUTING.md    文档撰写规范与安全红线说明
│   ├── zh/                中文文档，按分类/slug 存放
│   └── en/                英文文档（缺篇时自动生成英文回退页）
├── scripts/
│   ├── check-docs-release.mjs  发版前检查 beta 标记、since 版本与缺译清单
│   └── shoot.mjs          在仿真后端上拍程序界面的局部，输出到 shots/
├── shots/                 界面局部的截图，两倍清晰度，由 shoot.mjs 生成
├── content/               文案：ui / features / help，各有 .zh.json 和 .en.json
├── src/
│   ├── tokens.json        设计 token（颜色、字号、间距、圆角、阴影、尺寸、动效、断点）
│   ├── routes.mjs         路由表、导航、页脚分组
│   ├── partials/          layout、nav、footer、ui 组件、starts（首页的起点和步骤）、pixel（草皮线、像素小物和两个小人）、doc-tree、doc-search 等
│   ├── pages/             每个页面一个模块（含 docs-home / doc-article / doc-alias）
│   ├── css/               base / components / pages / motion，构建时按 @layer 合并
│   ├── js/                core.js（全站）、releases.js、docs.js（原生搜索）、feedback/*.js
│   └── svg/               图标集、404 的方块和三张示意图（demo-*，用在功能页）
├── fonts/                 Fusion Pixel 原始字体与许可证
└── ci/build-website.example.yml
```

构建还会读取仓库里的这些文件，不另存副本：`docs/images/*.png`（整窗截图，文档正文和 README 用）、`internal/web/ui/img/logo-144.png`、`internal/web/ui/fonts/`（Geist、Geist Mono、Noto Sans SC 及许可证）、`assets/icon.ico`、`assets/social-preview.png`、仓库根目录的 `LICENSE`。

## 构建

需要 Node 18 或更高。可选：fonttools（`pip install fonttools brotli`）用于字体子集，Pillow 用于压缩头像和把截图转成 WebP。没有时也能构建，只是文件更大。

```bash
cd website
node build.mjs fetch            # 只拉数据，更新 data/
node build.mjs build            # 只用 data/ 构建，输出 dist/（不联网）
node build.mjs                  # 先 fetch 再 build
node build.mjs build --preview  # 可双击打开的本地预览，输出 dist-preview/
node serve.mjs dist 8080        # 本地看 dist/，含 404 行为
```

- `fetch` 调用 GitHub API：releases、仓库信息、贡献者及头像。设置 `GITHUB_TOKEN` 或 `GH_TOKEN` 可避免匿名限流。某一项失败时打印警告，继续用 `data/` 里已有的文件。
- 每日提交数优先用本地 `git log --no-merges origin/<默认分支>`，需要完整历史（CI 里 `fetch-depth: 0`）。拿不到时改用 API 的 `stats/commit_activity`。
- 国内网络拉不到 GitHub 时，直接 `build`。`data/` 随仓库提交；发版后在能访问 GitHub 的地方跑一次 `fetch` 并提交即可。
- `--preview` 只用于本地查看：站内链接写成 `xxx/index.html`，去掉字体 preload。上线用不带 `--preview` 的构建。
- `SOURCE_DATE_EPOCH` 固定构建时间，影响热力图截止日、「数据更新于」和 `generated_at`。

### 构建检查

构建失败的情况：

- `src/css/*.css` 里出现颜色字面量（`#fff`、`rgb()` 等）、硬阴影字面量、硬编码 `@media` 宽度断点或硬编码 `z-index`。这些值只能改用 `tokens.json` 的变量或 `{{bp:...}}` 占位。
- CSS 花括号不配平。
- 产物 HTML/CSS/JS 中：会自动加载的资源（`<script src>`、样式表/图标/预加载 `<link href>`、`<img>`/`<source>` 等的 `src`/`srcset`、`poster`/`data-src`/`data-index-*`、CSS `url()`/`@import`、JS `fetch()`）只允许同源相对地址或 `lib/checks.mjs` 里写明的允许名单；仍禁止引用国外 CDN（Google Fonts、jsDelivr、unpkg、cdnjs）；指向 GitHub 的 `<a>` 没有经过 `extLink()`（缺 `data-ext`）。
- 页面文本里出现 `[object Object]`、`undefined`、`NaN`。
- **文档中心强校验失败**（精确报告 `文件路径:行号`）：`front-matter` 缺少 `title`/`description`/`order` 或类型错误、同分类 `order` 重复、别名冲突、相对 `.md` / `#锚点` / 图片断链、或正文中混入本机绝对路径、密钥前缀及仓库内部过程目录路径（`docs/日志/` 等）。

## 文档中心维护

日常只需在 `website/docs-content/zh/<分类>/<slug>.md` 新增或修改 Markdown，**不需要改路由、模板或 JS**。详见 [docs-content/CONTRIBUTING.md](./docs-content/CONTRIBUTING.md)。发版前可跑一次核对脚本：

```bash
node scripts/check-docs-release.mjs
```

## 设计 token

`src/tokens.json` 是唯一的取值来源，构建时通过 `tokensCss()` 生成 `@layer tokens` 里的浅色默认与深色主题覆写 CSS 变量：

- `palette`：原始色板（含浅色暖沙与深色暖板岩色阶），如 `--palette-grass-500`。
- `color`：浅色语义色，写成 `{palette.grass-500}` 引用，如 `--color-accent`、`--color-accent-btn`、`--color-accent-text`、`--color-beta`、`--color-heat-0..4`。
- `dark.color`：深色主题语义覆写，同时输出至 `@media (prefers-color-scheme: dark)` 与 `:root[data-theme="dark"]`（默认跟随系统，顶栏提供浅色 / 深色 / 跟随系统切换按钮；无 JS 时自动跟随系统）。
- 其余：`font`、`fs`、`lh`、`fw`（与内嵌可变字体原生字重轴 `400–600` 对齐）、`space`、`radius`、`border`、`shadow`（绑定 `--color-shadow` / `--color-shadow-soft`，深色自动联动）、`size`（门户版心 `1240px`、文档三栏容器 `1360px`、阅读正文独立行宽 `36em`（中文一行约 36 个字）、吸顶顶栏 `60px`、粘性侧栏 `top: 80px`、锚点唯一偏移 `scroll-padding-top: 84px`）、`motion`、`z`、`breakpoint`。

CSS 按 `@layer tokens, base, components, pages, motion` 排列。断点统一定义在 `tokens.json` 的 `breakpoint`，构建时通过 `{{bp:...}}` 注入 CSS 的 `@media` 与 `docs.js`：1260px（`doc-lg`）将文档正文页从三栏收为两栏（1261px 及以上宽屏始终保留左目录 `220px` 与右本页目录 `180px`，正文净宽恒 `>= 720px`；1260px 及以下隐藏右侧粘性目录、改在正文上方显示折叠目录）；1100px（`lg`）收紧顶栏间距与导航内边距；1000px（`nav`）在 901px–1000px 之间隐藏顶栏 GitHub 文字只留图标并进一步收窄导航内边距；900px（`md`）把顶栏收进折叠菜单、网格与两栏布局折行、标题降一级字号、功能页的目录收成折叠，同时把文档页收为单栏、左侧目录改为顶部可折叠抽屉（`docs.js` 共用同一断点在窄屏自动折叠、放宽到桌面时恢复展开）；560px（`sm`）收窄容器边距、网格折成单栏、顶栏下载按钮移入菜单，并隐藏文档搜索快捷键提示。手机上「复制下载页地址」代替下载按钮的那一段另外加了 `pointer:coarse`，只在窄屏的触屏设备上出现，电脑上把窗口拖窄不受影响。

像素字体按 12 像素的网格画，只用 `fs.px-1` 到 `px-4`（24、36、48、60）和 12，其他字号会发虚。

文档中心 Markdown 除支持 `> [!NOTE]` / `[!TIP]` / `[!IMPORTANT]`（说明）、`> [!WARNING]`（注意）、`> [!CAUTION]`（危险）三档语义提示框外，还支持 `> [!SHOT]` 统一虚线「截图待补」占位块（输出 `.doc-placeholder`，与门户 `shotPlaceholder()` 完全同构）。占位块写的是拍什么、多大尺寸，只在 `--preview` 构建中显示，正式构建不输出。

## 数据与内容

- **Releases**：去掉 draft，按时间倒序。`prerelease` 为测试版。测试版比最新稳定版新时，首页和下载页才显示测试版。2.x 中 exe 名为 `AutoMCHUB.exe` 的版本归入「AutoMCHUB 时期」。
- **Release 说明**：`lib/markdown.mjs` 渲染，原文 HTML 一律转义，输出过标签白名单。指向本仓库 Release 的链接改成站内 `/releases/<tag>/`，其他 GitHub 链接标为外部链接。小标题生成目录（多于 3 个时显示）。
- **贡献者**：`contributors.exclude` 中的账号不显示（默认排除 `claude`），`type` 为 Bot 的账号总是排除。`showHiddenNote` 控制是否注明「已隐藏 AI 编码工具和机器人账号」。
- **统计**：`stats.showStars` 现在是 false，Star 数还小的时候先不显示；改成 true 就显示构建时的快照并注明日期。`stats.showDownloads` 默认关闭。
- **时间**：按 `timezoneOffsetHours`（默认 8，北京时间）显示。
- **镜像链接**：按 `mirror.template` 生成，`{tag}`、`{file}` 会被替换。`https://dl.minedeck.cn/releases/{tag}/{file}` 已经上线，和官网在同一台服务器上。把 `mirror.enabled` 设为 false，下载按钮都改指 GitHub。下载按钮、文件表和 Linux 命令先用哪个来源由 `download.primary` 按语言决定，现在中文站先镜像，英文站先 GitHub。
- **文案**：`content/*.json`。功能页的每一组有 `lead`（一句大白话）、`points`（直接显示的要点）和 `details`（折叠起来的细节）；带 `"channel": "beta"` 的条目和整组显示测试版标记，v3.1.0 正式发布后去掉这个字段即可。功能页和帮助页里的事实以仓库的 `docs/功能清单.md` 为准，程序改了行为时两边一起改。
- **首页的四条路**：文案在 `content/ui.*.json` 的 `home.start`。`get` 是前三条路共用的第一步，云服务器那条用自己的 `first`；每条路的 `steps` 是第二、三步，`join` 是第四步按起点切换的那句说明。起点名里的 `|` 是允许断行的位置。
- **界面截图**：`node scripts/shoot.mjs [名字的正则]` 在 `tools/ui-dev` 的仿真后端上拍程序真正的界面，只点击和截图，不改页面内容。界面改版后重跑，并把 `content/ui.*.json` 的 `shots.uiVersion` 改成对应的正式版号：稳定版低于它时，图注会注明界面取自哪一版。
- **行内标记**：下载页等处的文案可以写 `` `代码` `` 和 `[文字](键)`，由 `ui.mjs` 的 `rich()` 渲染，键对应的地址在页面模板里给。
- **`/data/latest.json`**：程序内检查更新和 Linux 安装脚本读取，`stable` 与 `beta` 各一项，字段含 tag、时间、SHA-256、大小、镜像地址、GitHub 地址、发布说明原文（`notes`）和摘要。附带 Linux 压缩包的版本另有 `linux`，按架构（`amd64`、`arm64`）给出校验值、大小和两个下载地址；`deploy/linux/install.sh` 连不上 GitHub 时靠它核对安装包。键名由 `install.sh` 和 `internal/update/site.go` 决定，这里不能单独改名。

## 反馈页

表单在浏览器里生成报告，本身不上传任何东西。

- 报告格式和 GitHub Issue 模板一致（【类型】【标题】【版本】……）。生成前脱敏：Windows / macOS / Linux 用户目录里的用户名、`sk-` 和 GitHub / Slack / AWS 令牌、CurseForge API Key、Bearer、`key=`/`token=` 形式、长十六进制和 Base64 串、IPv4（保留 127.0.0.1，局域网保留前两段）。输入框里的原文不改。
- 日志可拖入 `.log` / `.txt`，过长时保留开头和结尾。草稿存在 `localStorage`（`md.feedback.draft`）。
- 支持 `?version=v3.1.0-beta.2`、`?kind=beta|bug|suggestion` 预填，版本页的「反馈这个版本的问题」会带上这些参数。
- 通道在 `site.config.json` 的 `feedback.channels` 里按顺序配置：
  - `github`：表单末尾的主按钮。打开预填的 `issues/new`，`labels` 为标签。URL 超过 `maxUrl` 时去掉日志，并把日志复制到剪贴板。
  - `endpoint`：表单末尾的「直接提交」。默认关闭；`enabled` 设为 true 并填上 `url` 以后，按 `minedeck.feedback/v1` 以 JSON POST 过去，超时 `timeoutMs`。服务端返回 `{ ok, id?, issueUrl?, message? }`。协议见 ARCH.md 第 6.5 节。这个通道没开时，页面开头指向程序里的「反馈问题」；构建时也会打一行提醒。
  - `copy`、`download`：复制报告、下载为 `.md`，供人自己留一份。
  - `email`、`community`（如 QQ 群）：默认关闭，地址留空时不显示。
- 关掉 JavaScript 时表单不显示，改为提示和 GitHub Issues 链接。

## 动效

分四类，另加 404 页的一处，都写在 `css/motion.css`，文件开头有同样的说明。预算是按代码算出来的，改时长时两边一起改。

| 类 | 有哪些 | 预算 |
| --- | --- | --- |
| 首页首屏的开场 | 起点落到草皮上，四步依次出现，控制台日志一行一行打出；Steve、Alex 进来的两行出现时，控制台上沿各探出一个像素小人 | 打开页面播一次，前后约 2.3 秒。电脑上日志和两个小人要等日志那张图到了才开始，最多多等 `motion.wait`（3 秒），那时前后约 5.3 秒。标题和导语不参与 |
| 滚到才播一次 | 进服清单依次打勾、报错横幅落下、「已经在开服」四张卡片依次出现；关于页的热力图和每月发布数 | 各播一次，不超过 0.8 秒（清单 0.72、热力图 53 周时 0.78、卡片 0.52、柱子最多 0.64、横幅 0.2） |
| 换一项时的过渡 | 换起点、换网络、换系统和架构、展开折叠、更新日志筛选；功能页的示意图在所在的折叠展开时播一遍，可以点「重播」 | 不超过 `motion.hop`（0.32 秒），示意图约 1.7 秒。只在动过一次以后才有，第一次打开页面不播 |
| 悬停和点按 | 起点的小物跳一下、图标的部件动一下、文字链接的箭头挪一格、复制成功画勾、下载箭头跳两格 | 不超过 `motion.slow`（0.6 秒），不循环 |
| 404 页 | 缺块处的碎片上下浮动两次 | 打开页面播一次，共 3.2 秒 |

规矩：

- 默认画面就是最终画面。动画一律从起始帧过渡到默认画面（`backwards`），没有脚本、脚本没加载、动画没播时内容完整。
- 画法是「放方块」：出现的东西第一帧就是实的，只有位置分三四格挪到位（`steps()`）。不做分格的透明度渐变，那样看上去只是掉帧。要等一会儿才出现的，等的时候用 `md-fade` 配 `steps(1,end)` 藏着，到点一下子出现。
- 选中状态的底色、字色直接换，不过渡。原来的内容直接撤走，没有退场动画。
- 三张示意图不是像素画，里面的东西用平滑的曲线。
- 没有一直循环的动画。位移和出现只动 `transform`、`opacity`、`clip-path` 和 `stroke-dashoffset`；图标上的灯另外换一下 `fill`。
- 图标是 16 格画在 24 像素里，一格 1.5 像素。图标部件的明灭用 `visibility`，不用 `opacity`（透明度动画会让部件单独分层，在一倍屏上差半个像素）；位移取偶数格。时钟的指针是画好的四根轮流显示，不旋转。
- 对着一张图播的动画要等图时，等的时间写进动画自己的 `delay`，等待时的画面就是它的起始帧。脚本只负责在图到了以后把动画提前，不负责结束等待：脚本没加载、图一直不来，到点照样播完。
- 还没滚到、先藏着的起始状态都写在 `@media screen and (prefers-reduced-motion:no-preference)` 里：打印和另存为 PDF 时内容直接是最终画面。
- 系统设置了「减少动态效果」时全部关闭，画面直接是最终画面，「重播」不显示。
- 加新动效时先归到上面某一类，守它的预算；要加新的一类，先改这张表。

怎么触发：

- 开场是纯 CSS 的。标签页在后台打开时，`core.js` 先给 `.home-hero` 加 `is-held` 按住，看到了再从头播。
- 电脑上首屏的日志是对着一张图播的。有脚本时，CSS 给日志和两个小人的 `delay` 多加 `motion.wait`；`core.js` 在图加载完或加载失败时，把这三条动画的 `currentTime` 一起往前拨：日志图和 `core.js` 都到了就播，但不早于原来排在四步后面的时刻。到点了还没到就照常播，之后到了也不重播。后台标签页回到前台、窗口从窄拉宽时动画是新建的，同样拨一次。脚本到之前就换了起点的，不再多等。四步和各步的截图不等。窄屏上日志不在开场里，也不等。
- 滚到才播的：模板里给那一块加 `data-anim`，`core.js` 先加 `will-anim`（这时才藏起来），进入视口时加 `is-in`。窄屏上首页的日志在两屏以外，也走这一条。
- 过渡：换上来的那一块原来是 `display:none`，一显示出来 CSS 动画就从头播。`core.js` 在第一次切换时给所在的块加 `is-live`，样式都写在 `.is-live` 下面。更新日志筛选时，`releases.js` 只给新露出来的行标 `is-new`，本来就在的行不动。
- 滚到才播的触发条件是「上沿进到视口下边往上一成多的地方」，不按露出的比例算：页面放大很多倍时，有的块比视口高好几倍，按比例永远触发不了。
- 示意图：所在的折叠展开时先停在第一帧（`is-cued`），图有六成进了视口、再等 0.2 秒才放开播（`core.js`），免得在屏幕下面白播，也不会先露出结局再倒回去。
- 像素画里要单独动的颜色，列在 `partials/pixel.mjs` 各幅画的 `live` 里。图标里要动的部件，在 `svg/icons.svg` 里起名（`lamp`、`steam`、`lid`、`sheet`、`packet`、`hand`）。

功能页的三张示意图（`src/svg/demo-*.svg`）画的是程序界面以外、拍不到的事，图注写明「示意」。默认画面是最终帧，时间线在 `css/motion.css`。图里的文字从 `content/features.*.json` 的 `arts` 传进去，不直接写在 SVG 里，因为像素字体的子集只按文案里出现过的字来裁。能拍到的界面一律用截图，不画。

首页的起点、下载页的系统和架构、进服清单的网络，都是单选按钮加 CSS 的 `:has()`，没有脚本也能切换；不支持 `:has()` 的浏览器里各项依次排开。

## 中英文

- 中文在 `/`，英文在 `/en/`，同一套模板、两份文案。每页带 `hreflang`（zh-CN、en，x-default 指向中文）。
- 点「中 / EN」时选择记在 `localStorage`（`md-lang`），之后打开另一语言的页面会跳到记住的语言，每个标签页只跳一次。首次访问不自动跳转。
- Release 说明只有中文，英文页显示原文并注明。

## 产物与部署到阿里云 OSS + CDN

构建和部署分开。CI 示例只构建、上传 artifact，不部署。

```
dist/
├── index.html、en/index.html
├── download/ features/ releases/ releases/<tag>/ docs/ docs/<cat>/<slug>/ help/ feedback/ about/   （每个目录一个 index.html，en/ 下相同）
├── changelog/index.html   跳转到 releases/
├── 404.html               中英双语，资源用根路径引用
├── feed.xml
├── data/releases.json、latest.json、stats.json、docs-index.zh.json、docs-index.en.json
├── assets/                CSS、JS、docs-index.*.js、字体、图片、头像，文件名带内容 hash；licenses/ 为字体许可证
├── favicon.ico、robots.txt、sitemap.xml
```

站内链接都是相对路径，可以放在根目录或子目录。只有 `404.html` 用根路径。

### 静态网站托管

- 默认首页 `index.html`；**开启子目录首页**，否则 `/releases/`、`/en/` 等不会返回各自的 `index.html`；默认 404 页 `404.html`。
- 子目录首页建议选「访问 `/releases` 时 302 跳到 `/releases/`」，避免相对路径错位。
- 必须用自定义域名访问。用 OSS 默认域名打开 HTML 会变成下载。
- 备案实例接入按阿里云当时的要求处理。

### 缓存头

| 路径 | 建议 Cache-Control |
| --- | --- |
| `assets/*`（带 hash） | `public, max-age=31536000, immutable` |
| `*.html`、`data/*.json`、`feed.xml` | `no-cache`，或 `max-age=300` |
| `robots.txt`、`sitemap.xml`、`favicon.ico` | `max-age=86400` |

- 先传 `assets/`，再传 HTML、JSON、`feed.xml`。旧 hash 文件等 CDN 上的 HTML 都更新后再清理。
- 每次发布或更新文档后，除刷新 `/`、`/en/`、`/data/`、`/feed.xml`、`/releases/` 外，一并刷新 `/docs/`、`/en/docs/` 与 `/sitemap.xml`；`/data/docs-index.*.json` 位于 `/data/` 下会随目录刷新一并生效。
- CDN 上为 html、css、js、json、xml、txt 开启 Gzip 或 Brotli。woff2 和 png 不用再压。
- `.woff2` 的 Content-Type 应为 `font/woff2`，`feed.xml` 为 `application/atom+xml` 或 `application/xml`。

### HTTPS

- CDN 配证书（可用阿里云免费证书，注意续签），开启 HTTP 跳 HTTPS，稳定后再考虑 HSTS。
- `siteUrl` 要与最终域名一致。canonical、hreflang、sitemap、分享图、feed 都用它生成。

### 镜像文件同步

- 安卓安装包（`.apk`、`.aab`）是测试版，只在 GitHub 发布页提供。抓取时就从 `releases.cache.json` 里去掉，页面不列，镜像也不同步。
- 页面只生成镜像链接，不同步文件。每次发版把 `MineDeck.exe`、伙伴模组 jar、`SHA256SUMS` 按模板路径放上去，并核对 SHA-256（页面和 `releases.json` 里有）。
- exe 建议 `Content-Disposition: attachment`，同一 tag 的文件可长缓存。
- 下载域名单独走 CDN 时注意流量费用，可开 Referer 防盗链（允许 minedeck.cn 和空 Referer）。
- 现在模板对所有版本都生成镜像链接。只同步较新版本时，需要调整模板或关闭镜像，避免失效链接。

### 备案号

- `beian.icp` 填 ICP 备案号，页脚链接到 https://beian.miit.gov.cn/ 。
- 公安备案拿到后填 `beian.psb` 和纯数字 `beian.psbCode`。公安备案图标没有放进仓库，需要时从官方渠道获取后放进 `src/` 并改 `src/partials/footer.mjs`。
- ICP 号留空时页脚显示「待填写」。公安备案留空时显示「审核中」。填完重新构建并上传 HTML。

## 许可

- 代码随 MineDeck 仓库，AGPL-3.0。
- 字体均为 SIL Open Font License 1.1：Fusion Pixel（上游 Ark Pixel、Cubic 11、Galmuri）、Geist、Geist Mono、Noto Sans SC。构建时裁成子集、自行托管，许可证在 `assets/licenses/`。
- 本站不使用 Mojang 或 Microsoft 的素材、Logo 和字体，页脚有无关联声明。
