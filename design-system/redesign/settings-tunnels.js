// 全局设置 →「内网穿透」（11-27 夜里第一稿，子代理照临时规范画的；计划书把全局设置各分类归在「主会话照规范先做出大概、作者整体扫一眼」）。
// 样式在 settings-tunnels.css，选择器都带 stn 前缀（挂在 body 上的菜单、确认框、提示也是：.stn-dm、.stn-mask、#stn-toasts）。
//
// 来历：程序里「内网穿透」原来是单独一页（internal/web/ui/app.js renderTunnels，约 4818 行）：上面手填的「添加隧道」表单，中间「我的隧道」列表
// （启动 / 停止、日志、编辑、清除凭据、删除，公网地址带复制、「上次」），最下面「平台账户」（OpenFrp 浏览器授权、樱花粘访问密钥；连上以后
// 概览、签到、购买、断开，概览里能把平台上的隧道导入、在平台上创建并导入）。11-26 作者定：胶囊里的「内网穿透」去掉，隧道跟着服务器走
// （新建向导第四步、详情页「联机」），设置里只放平台账户和「全部隧道」总览（作者：「放到设置里面连接账户其实就可以了，到最后也就是简单的管理隧道、账户列表这些」）。
// 第一稿是 tunnels.html 的 ③；说法、状态、平台名照 detail-net.js（联机）和 wizard.html 第四步。
// 11-29 作者答了待审文档里这一页的四问，照着改了（子代理改，做法写在下面各处）：「全部隧道」能按平台筛（点一家只看那一家，再点同一家回到全部）；
// 没绑定服务器的隧道在这里能开停、看日志、改名；平台账户没连时删除隧道不出「同时删除平台上的这条」，换成一句说明；樱花的用量从隧道列表里数（「已用 N / 2 条」）。
//
// 这里（内容面板 868 × 658，里面 852 × 642）上下两栏，栏之间 8：
//   · 上面一栏「平台账户」（圆角 18、内边距 8）：三块并排（OpenFrp、樱花穿透、自建 frps），各 273 宽、216 高、圆角 10（18 − 8，同心），块里内边距 14 / 16。
//     每块：第一行名字（13.5 号 600）和状态胶囊（24 高）；下面跟着状态换：
//       已连接：账户名（15 号 600）和用户组标签，下面几行「流量 / 隧道 / 签到」（22 高），最下面一排 36 高胶囊：签到（外链，只打开官网）、购买（菜单，列官网入口）、断开（浅危险底，确认框）。
//               樱花账户名那一行右边一颗图标按钮「更换访问密钥」（计划书：设置里放樱花访问密钥的换、删；删就是断开）。
//       OpenFrp 没连：一块虚线框，中间一颗「浏览器授权」；点了框里换成「正在等待你在浏览器里完成授权…」和「取消等待」，草图里等 2.6 秒就算授权好了。
//       樱花没连：「樱花访问密钥」「去官网复制」、40 高的框加「连接」（同向导第四步）；空着点「连接」框标红、晃一下、光标落过去，名字后面一句红字。
//               最下面一行淡字「第一次用樱花：先把 frpc 放好」，几步做法进悬停（程序原话，只是不再用 <details> 折叠）。
//       自建 frps：服务器地址、端口（同一行，端口 88 宽）、认证令牌（选填），都是 40 高、圆角 10，最下面「保存」（改了才亮；11-29 晚起地址空着、端口不对时
//               灰着、悬停说原因，点了那一格标红、晃一下、光标落过去，见 fGate）。存过令牌以后框里占位字是
//               「已设置（留空不修改）」，框里右边一颗清除（垃圾桶，危险确认框），同「下载与网络」的 API Key。
//   · 下面一栏「全部隧道」（圆角 18、内边距 14 / 20）：标题和条数；同一行右边三颗平台筛选片（OpenFrp、樱花穿透、自建 frps，后面带条数，28 高胶囊，
//     样子同联机页节点面板的筛选片）。作者 11-29 定：点一家只显示那一家，再点同一家回到全部（没有「全部」那一颗）；选中块滑过去，取消时淡掉；
//     列表照规范第七节「换筛选」一批换（旧的往反方向挪 5 像素淡掉，新的一行一行淡进来；没选到选中算往右，取消算往左）。某一家一条都没有时
//     那一颗照样能点，列表里一行淡字「暂无 X 隧道」（同 &tun=none 的「暂无隧道」）；一条隧道都没有、或列表读不出来时三颗都不出。
//     下面一行一条，44 高、圆角 10，在栏里自己滚（细滚动条）。每行从左到右：
//       两行字（上：服务器名和「游戏 / 语音」标签；没绑定的是隧道名和「没绑定服务器」；下：平台 · 节点 · 隧道名或隧道 ID）、
//       公网地址（等宽，停着的标「上次」，带复制）、状态胶囊（运行中 / 连接中 / 已停止 / 连接失败 / 凭据解不开）、最右边：
//       绑定了服务器的是日志（图标按钮，同下面那颗）和一个「›」，整行点了跳到那台服务器的「联机」（detail.html?kind=…&tab=net），不加下面别的几样。
//         日志是作者 2027-01-01 定的（issue #281）：没连上的原因只看卡片上一句不够；联机页「···」里的「查看日志」也跳到这里、打开同一份。
//       没绑定的（作者 11-29 定：这里要还能启动、看日志、改名）依次是：
//         启动 / 停止（28 见方图标按钮）：状态胶囊跟着换，连接中 → 运行中（同联机页的 connectTun，1.5 秒）；old_server 每次都连不上
//           （frpc 报 proxy name already in use），停在「连接失败」，悬停是报错原文，演示失败的样子。凭据解不开的灰着。
//         日志（图标按钮）：整栏换成这条隧道的 frpc 日志——左上角返回、隧道名和状态，右上角「启动隧道 / 停止隧道」，下面一块恒深色的终端（同控制台的
//           --term-* 配色、细滚动条），开着时启动，新的行一行一行从下面浮进来。列表只是盖在下面、不重画，回来时滚动位置不变；Esc 也是返回。
//           日志是照 internal/tunnel 测试里那几种 frpc 输出的格式编的（frp 原版的英文行；OpenFrp、樱花各自那行带公网地址的中文照它们的原样），
//           不是真日志，没有凭据。程序原来是行下面展开一个 150 高的框（app.js tunRow 的 task-log），还没跑过时写一句「还没有日志」，这里照着写了一句。
//         「绑定到…」：菜单列四台服务器，已经有同一种隧道的那台灰着，悬停说原因。
//         删除：确认框，同联机页那个：「同时删除 X 上的这条隧道」默认开；作者 11-29 定：那家账户没连上时（没连、授权中、凭据读不出来）不出这个开关，
//           换成一句「X 账户未连接，此次删除仅移除本地的隧道记录；平台上的这条隧道需登录官网自行删除。」（作者原话是「账户未登录」，
//           平台账户照规范第十节叫「连接」，「登录」只留给官网）。自建 frps 的隧道开关和这句都没有。
//       改名：点没绑定那行的名字（悬停出底色、提示「单击以修改隧道名称」，键盘回车也行）就地出框，最长 30 个字（同程序编辑框）；回车存、Esc 不改、
//         点别处也算存（同规范第九节步进打字）；空着或和别的隧道重名（不分大小写）时框标红、晃一下、下面那行换成一句红字，点别处就照原样放回去。
//         重名程序后端现在不查（internal/tunnel 里没找到），要补。
//       运行中、连接中的隧道不能改名、绑定、删除（程序后端就拦：edit.go「请先停止隧道再修改」「请先停止隧道再删除」），这三样灰着、悬停说原因。
//       绑定以后只换那一行（名字、下面那行字、最右边），右上角一条提示带「撤销」；删除是那一行往右划 32 像素淡掉再收起。开停只换变了的那几样
//       （状态胶囊、「上次」那颗、开停的图标、灰不灰），不整格重画。
//   2027-01-02 加的三处（作者指出：点刷新看不到平台上的隧道；官网删掉以后这里没有反应；设置页里找不到删除。作者当天看过草图，定了照这个做）：
//     一、平台上有、MineDeck 里还没用的隧道，列在下面单独一组（小标题带条数）。一行：名字和 TCP / UDP 标签、平台 · 节点 · 隧道 ID、本地端口，
//         最右边「绑定到…」和删除。绑定以后这一行收起，在上面那组里出现，和别的隧道一样；不提「导入」这一步。本地端口对不上的服务器灰着，悬停说原因
//         （同联机页「已有隧道」的规矩）。删除是从平台上删，确认框里写明。条数、筛选片都算上它们，和账户卡上的「已用 N 条」就对得上了。
//         什么时候取：进这一页、账户刚连上、切回窗口（在官网改完回来）自动取；账户名那一行右边的刷新键马上取，连同流量、条数。
//         自己点的刷新没取到，右上角报「无法刷新 X 上的隧道」，列表留着上次的；自动取的没取到不说。
//         取了超过 0.6 秒还没回来才出小标题和转圈；一条隧道都没有时在空白处写一句。某一家读不出来时只多一行，带「重试」，不影响别的。
//     二、平台上查不到的：状态胶囊换成提醒色，第二行写最可能的原因，悬停说全；公网地址不再给。只标出来，不自动删：换过账户的，
//         原来那个账户的隧道在新账户下同样查不到，却还能用。正在运行、连接中的不标。账户没连着、平台没读出来时不知道，也不标。
//     三、绑定了服务器的行，「›」左边加删除。确认框同联机页：绑着游戏隧道、同一平台上还有语音隧道的，两条一起删（只剩语音隧道的话联机页不显示它）；
//         运行中的灰着，悬停说原因（同这一页没绑定的行）。平台上查不到的只删本机记录，不出「同时删除」的开关。
//     关掉「同时删除」只删本机记录时，那一行挪到下面一组，看得出平台上还留着。
// 数据都是假的：Paper 那台（生存服 · 朋友）有一条 OpenFrp 的游戏隧道（mc_survival，#2 香港-2，frp-hk.openfrp.net:31234，同详情页页头）；
// 语音隧道还没建（和联机页对齐：那页演示的就是「新建语音隧道」，主会话 11-27 改）；另有两条没绑定的老隧道：樱花的「我的隧道」（隧道 778899，同第一稿）、
// OpenFrp 的 old_server（联机页「已有隧道」里那条，#29 香港-4，上次出了错）。账户照向导和联机页：OpenFrp 已连接（steve · VIP），樱花没连。
// 令牌、密钥一律不显示真值（框是密码框，存过的只写「已设置」），不读本机配置里的任何东西。
// 离开前拦（作者 11-28 定，外壳统一拦，这里只登记 dirty / save / discard）：这一页只有自建 frps 那三个框是先改、点「保存」才生效的（地址、端口、令牌各算一项）；
// 连接、断开、绑定、删除、开停、改名都是点了就做，不在里面；樱花粘了没点「连接」的访问密钥也不算（那是「连接」要用的，不是一项设置）。点一行跳去服务器的「联机」走 ctx.go，有没存的先问。
// 草图专用（地址参数，定了就删）：
//   &acc=none    两家都没连；&acc=both 樱花也连上了（steve · 普通用户）；&acc=lost OpenFrp 存的凭据在这台电脑上读不出来（按没连算，状态写「读不出来」）
//   &ro=1        在局域网里打开（手机远程管理）：账户只看状态（程序在局域网里不拉概览，账户和数换成一句「在局域网里打开时只能看连接状态」），
//                按钮、粘贴框、自建 frps 的框照样摆着、灰着，悬停说原因（程序是把按钮和框藏掉）；下面的隧道列表照常能筛选、开停、看日志、改名、绑定、删除
//   &frps=set    自建 frps 已经存过（frp.example.com、7000、令牌已设置）
//   &tun=none    一条隧道都没有；&tun=many 多塞十二条没绑定的（OpenFrp 6、自建 frps 5、樱花 1，两家都不超上限），看栏里滚；
//                &tun=lost「我的隧道」的凭据解不开；&tun=err tunnels.json 读不出来（「重试」一下就读出来了）
//   樱花的用量只在账户连着时看得到：&acc=both
//   2027-01-02 加的：&sync=load 平台上的还在读；&sync=err 樱花读不出来（点「重试」读出来）；&sync=types 多几条用不了的（HTTP、被封禁）和一条 UDP；
//     &sync=none 平台上没有别的；&tun=voice 生存服停着、带一条语音隧道（看两条一起删的确认框）；&tun=none 本机一条都没有（刚连上账户就是这样）。
//     第一次点 OpenFrp 的刷新会多出一条，演示刚在官网建好。顶上的切换条里都有
(() => {
  window.SETTINGS_SECS = window.SETTINGS_SECS || {};
  const EASE_IN = "cubic-bezier(.4, 0, 1, 1)", EASE_OUT = "cubic-bezier(.2, .7, .2, 1)", SLIDE = "cubic-bezier(.3, .7, .2, 1)";
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  // kit.js 把 title 挪进 data-tip（悬停时才挪），改悬停要两处一起看（同存储位置那页）
  const setTip = (el, text) => {
    if ((el.getAttribute("title") ?? el.dataset.tip ?? "") === (text || "")) return;
    if (text) el.title = text; else el.removeAttribute("title"); delete el.dataset.tip;
  };
  const setAttr = (el, k, v) => { if (el.getAttribute(k) !== String(v)) el.setAttribute(k, v); };

  const PLAT = { openfrp: "OpenFrp", sakura: "樱花穿透", custom: "自建 frps" };
  const PFS = ["openfrp", "sakura", "custom"]; // 筛选片的先后，同上面三块
  // 平台名拼进句子里：英文开头、结尾的那一头和旁边的汉字之间带空格（OpenFrp 两头、自建 frps 后头），中文的不带；挨着标点的那一边传 ""
  const platIn = (k, l = " ", r = " ") => (/^[A-Za-z0-9]/.test(PLAT[k]) ? l : "") + PLAT[k] + (/[A-Za-z0-9]$/.test(PLAT[k]) ? r : "");
  // ---- 收进悬停的说明 ----
  // openfrp 这段 12-03 作者定：程序里常驻在 OpenFrp 账户卡上、不只放悬停（OpenFrp 条款要求放在明显可见的位置），草图没跟着重画
  const TIP = {
    openfrp: "OpenFrp 部分基于 OpenFrp OPENAPI（github.com/ZGIT-Network/OPENFRP-APIDOC）。此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持，"
      + "MineDeck 本身的问题请到 GitHub Issues 反馈。\n签到与购买仅打开官方网页，MineDeck 不代签、不代下单。",
    sakura: "连接后，可在新建向导与各服务器的「联机」页中直接创建或选用平台已有隧道。访问密钥通过 Windows 加密保存在本机。\n签到与购买仅打开官方网页，MineDeck 不代签、不代下单。",
    frps: "仅在已有自建 frps 服务端时使用。配置后，在各服务器「联机」页开启「自建 frps」即可连接该服务端，每台服务器只需再指定一个公网端口。",
    auth: "通过 OpenFrp 远程授权连接。MineDeck 不会接收或保存账号密码。",
    signOF: "OpenFrp 签到需在官方控制台完成人机验证，MineDeck 不代签。\n点击将在浏览器中打开 console.openfrp.net。",
    signSK: "樱花穿透（SakuraFrp）签到需在官网登录后完成，访问密钥无法用于签到。\n点击将在浏览器中打开 www.natfrp.com/user/。",
    buy: "仅打开官方网页，MineDeck 不代下单、不代收款。",
    getKey: "在浏览器中打开樱花穿透官网的用户信息页，复制「访问密钥」",
    lost: "已保存的凭据在本机无法解密（可能已更换电脑或 Windows 用户），请重新连接账号。",
    ro: "局域网访问时仅可查看连接状态；连接、签到、购买和自建 frps 的设置请在运行 MineDeck 的电脑上操作。",
    last: "隧道当前已停止，此处显示上次运行时获取的地址。樱花穿透与 OpenFrp 的地址通常保持不变，再次启动后将自动刷新。",
    broken: "凭据无法解密，请删除此隧道后在服务器「联机」页中重新配置。\n凭据加密绑定本机与当前 Windows 用户，更换电脑或用户后无法解密。",
    list: "列出 MineDeck 中的隧道，以及已连接平台上的其他隧道。点击已绑定的隧道可前往对应服务器的「联机」页。",
    // 运行中、连接中被拦下的三样（程序后端的原话是「请先停止隧道再修改」「请先停止隧道再删除」）。
    // 11-29 作者定：条件没满足的键灰着也能点，点了拦一下（规范第九节）：这三样标 data-hold，点了弹出原因（kit.js 第 9 条，没有能当场改的）
    busyRen: "请先停止隧道，再修改名称", busyBind: "请先停止隧道，再绑定到服务器", busyDel: "请先停止隧道，再删除",
    // 11-29：没粘密钥时「连接」灰着（同拦下来时那句），点了照旧由 act("skconnect") 拦下（框标红、晃一下、光标落过去、一句红字），不标 data-hold
    needKey: "请粘贴访问密钥",
    noRun: "凭据无法解密，无法启动此隧道",
    loadErr: "原有隧道与凭据仍保留在配置文件中，未被修改。在成功读取前无法添加、修改或删除隧道，以免覆盖原数据；处理后此处会自动刷新，也可点击「重试」。",
    // 程序 natfrpFrpcSteps 的几步（「回到这里点启动」改成了到联机里启动）；路径用存储位置那页的程序数据文件夹
    frpc: "1. 登录樱花穿透（SakuraFrp）管理面板，进入「软件下载」。\n2. 下载 Windows amd64 版 frpc，获取 .exe 文件（如为压缩包请先解压）。\n"
      + "3. 将该文件放入 D:\\MineDeck\\runtimes\\frpc\\natfrp，命名为 frpc.exe 或 frpc_windows_amd64.exe。\n"
      + "4. 返回服务器「联机」页启动隧道。若文件无故消失，多为杀毒软件误删，可在 Windows 安全中心的「保护历史记录」中恢复。\n"
      + "OpenFrp 与自建 frps 所需的 frpc 由 MineDeck 自动下载，无需手动配置。",
  };
  // 2027-01-02 新加的字（Gemini Neon 写，主会话核对过）
  const W = {
    g2: "平台上的其他隧道",
    g2Tip: "已在平台上创建，尚未在 MineDeck 中使用。绑定到服务器后即可启动。",
    load: "正在读取平台上的隧道…",
    err: k => `无法读取${platIn(k)}上的隧道`,
    gone: "平台上未找到",
    goneLine: "可能已在官网删除，或已更换账户",
    goneTip: k => `当前连接的${platIn(k)}账户下没有这条隧道，可能已在官网删除。如更换过账户，原账户的隧道仍可启动。`,
    refresh: "刷新账户和隧道",
    port: (sp, tp) => `服务器端口为 ${sp}，与隧道的本地端口 ${tp} 不一致；请先在平台将本地端口改为 ${sp}`,
    delOut: (k, n) => `删除${platIn(k)}上的隧道「${n}」？`,
    delOutBody: "此隧道将从平台删除，且无法恢复。如有其他设备或官方客户端正在使用，连接将会断开。",
    delGone: k => `当前连接的${platIn(k)}账户下没有这条隧道，此次删除仅移除本地记录。`,
    keepTip: k => `关闭时仅移除本地记录，${platIn(k, "")}上的隧道将保留，并列入「平台上的其他隧道」。`,
  };
  // 购买：两家都只给官网页面
  const BUY = {
    openfrp: [["增值服务 / 会员与加量", "console.openfrp.net/premium"], ["账户中心", "account.naids.com/dashboard"]],
    sakura: [["SakuraFrp 商店", "www.natfrp.com/shop"], ["隧道套餐", "www.natfrp.com/tunnel/shop"], ["用户中心", "www.natfrp.com/user/"],
      ["获取访问密钥", "www.natfrp.com/user/profile"], ["付款说明", "doc.natfrp.com/faq/payment.html"]],
  };
  // 账户概览（假的）：OpenFrp 后端给「剩余 N MiB」、已用 / 上限，不给签到状态（这里把 MiB 换算成 GiB 显示）；
  // 樱花给今日已用、剩余两个裸数（单位没核实，这里假设能换算成 GiB）、签到、连续天数和上限，不给已用几条。
  // 已用几条（作者 11-29 定「要后端从隧道列表里数」）：两家都按「全部隧道」里那一家的条数算，写「已用 N / 上限 条」，删掉、加上跟着变。
  // 这个数要后端从隧道列表里数（OpenFrp 接口自己给的已用数这里不再用，两家一个算法、一个写法）。拿不准的一处：作者说的「隧道列表」也可能是
  // 平台上的隧道列表（概览里导入用的那份）；那样的话没导入 MineDeck 的也算，只删本地记录时数不变，请作者定。
  const ACC = {
    openfrp: { name: "steve", group: "VIP", tier: "vip", traffic: "剩余 18.4 GiB", limit: 10 },
    sakura: { name: "steve", group: "普通用户", tier: "", traffic: "今日已用 0.3 GiB · 剩余 4.7 GiB", limit: 2, sign: "今日未签 · 连续 12 天" },
  };

  // ---- frpc 日志（假的）：格式照 internal/tunnel 测试里的几种（addr_test.go、tunnel_test.go，那些也是合成的）——frp 原版的英文行，
  //      OpenFrp 那行「TCP 类型隧道启动成功 使用 [地址] 来连接到你的隧道」、樱花那行「[隧道名] 使用 >>地址<< 连接你的隧道」照它们的原样（中文）；
  //      时间 OpenFrp、自建 frps 带毫秒，樱花是斜杠日期。自建 frps 的代理名是 minedeck-<隧道 ID>（同 providers.go 写的配置）。没有凭据 ----
  const pad = (n, w = 2) => String(n).padStart(w, "0");
  const ts = (plat, d) => plat === "sakura"
    ? `${d.getFullYear()}/${pad(d.getMonth() + 1)}/${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
    : `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}.${pad(d.getMilliseconds(), 3)}`;
  const runId = () => [...crypto.getRandomValues(new Uint8Array(8))].map(b => b.toString(16).padStart(2, "0")).join("");
  // 启动一次 frpc 打出来的几行：[第几毫秒, 级别, 内容]；fail 是 old_server 那种连不上的
  function runLines(t, fail) {
    // 代理名：平台上的那个名字（在这里改名只改 MineDeck 里的记录，平台上的不变）；自建 frps 是 minedeck-<隧道 ID>
    const id = runId(), px = t.plat === "custom" ? "minedeck-" + t.id : t.pname || t.name;
    const L = [[0, "I", "[client/service.go:295] try to connect to server..."],
      [520, "I", `[client/service.go:287] [${id}] login to server success, get run id [${id}]`],
      [540, "I", `[proxy/proxy_manager.go:173] [${id}] proxy added: [${px}]`]];
    if (fail) L.push([1400, "W", `[client/control.go:168] [${id}] [${px}] start error: proxy name [${px}] is already in use`]);
    else {
      L.push([1400, "I", `[client/control.go:168] [${id}] [${px}] start proxy success`]);
      if (t.plat === "openfrp") L.push([1410, "I", `[client/control_ext.go:37] ${t.kind === "voice" ? "UDP" : "TCP"} 类型隧道启动成功 使用 [${t.addr}] 来连接到你的隧道`]);
      if (t.plat === "sakura") L.push([1410, "I", `[${px}] 使用 >>${t.addr}<< 连接你的隧道`]);
    }
    return L;
  }
  const logLine = (t, at, [, lv, msg]) => `${ts(t.plat, at)} [${lv}] ${msg}`;
  const FAILS = new Set(["t4"]); // 每次都连不上的（old_server：该隧道已在其他电脑上连接）

  let C = null, D = null;
  const srv = id => (C.servers || []).find(s => s.id === id);
  function data() {
    if (D) return D;
    const q = C.QS, acc = q.get("acc") || "", tun = q.get("tun") || "", paper = srv("paper");
    const live = !!(paper && paper.running);
    const tuns = [
      { id: "t1", name: "mc_survival", plat: "openfrp", node: "#2 香港-2", kind: "game", server: "paper", addr: (paper && paper.tunnel) || "frp-hk.openfrp.net:31234", on: live },
      { id: "t6", name: "mc_25566_r8wq", plat: "openfrp", pid: "203042", node: "#29 香港-4", kind: "game", server: "forge", addr: "frp-hk.openfrp.net:30877", last: true, on: false, gone: true, lp: 25566 },
      { id: "t3", name: "我的隧道", plat: "sakura", pid: "778899", kind: "game", server: "", addr: "sk-7.natfrp.cloud:41522", last: true, on: false, broken: tun === "lost", lp: 25567 },
      { id: "t4", name: "old_server", plat: "openfrp", pid: "204518", node: "#29 香港-4", kind: "game", server: "", addr: "frp-hk.openfrp.net:30512", last: true, on: false, lp: 25567,
        err: "frpc 报错：proxy name [old_server] is already in use（该隧道已在其他电脑上连接）" },
    ];
    if (tun === "many") { // OpenFrp 6、自建 frps 5、樱花 1：加上前面那三条，OpenFrp 8 / 10、樱花 2 / 2，都不超上限
      const P = ["openfrp", "custom", "openfrp", "custom", "sakura", "openfrp", "custom", "openfrp", "custom", "openfrp", "custom", "openfrp"];
      for (let i = 1; i <= 12; i++) {
        const p = P[i - 1], n = String(i).padStart(2, "0");
        tuns.push({ id: "m" + i, name: p === "custom" ? `home_frps_${n}` : `test_${n}`, plat: p, pid: p === "custom" ? "" : String(310000 + i * 137), lp: p === "custom" ? 25570 + i : 0, kind: i % 4 ? "game" : "voice",
          server: "", addr: p === "custom" ? `frp.example.com:${25570 + i}` : p === "sakura" ? `sk-${i}.natfrp.cloud:${40100 + i * 7}` : `frp-hk.openfrp.net:${30600 + i * 11}`,
          last: p !== "custom", on: false });
      }
    }
    if (tun === "voice") { // 生存服停着，游戏、语音各一条
      Object.assign(tuns[0], { on: false, last: true });
      tuns.splice(1, 0, { id: "t2", name: "mc_voice_24454", plat: "openfrp", node: "#2 香港-2", kind: "voice", server: "paper", addr: "frp-hk.openfrp.net:31240", last: true, on: false });
    }
    tuns.forEach(t => { if (t.plat !== "custom") t.pname = t.name; }); // 平台上的名字（frpc 日志里打的是它）
    // 2027-01-02：平台上有、MineDeck 里还没用的（假的）；sync 是两家各自读到哪一步
    const sy = q.get("sync") || "", outs = sy === "none" ? [] : [
      { id: "p1", name: "mc_25567_k3fd", plat: "openfrp", pid: "203117", node: "#2 香港-2", proto: "tcp", lp: 25567 },
      { id: "p2", name: "lobby_old", plat: "sakura", pid: "700135", node: "浙江移动PLUS1", proto: "tcp", lp: 25577 },
    ].filter(o => o.plat !== "sakura" || (tun !== "many" && sy !== "types")); // 樱花上限 2 条，演示的数别超
    if (sy === "types") outs.push(
      { id: "p5", name: "voice_24454", plat: "openfrp", pid: "203150", node: "#2 香港-2", proto: "udp", lp: 24454 },
      { id: "p6", name: "my_blog", plat: "openfrp", pid: "198806", node: "#12 宿迁电信", proto: "http", lp: 8080 },
      { id: "p7", name: "old_test", plat: "sakura", pid: "700002", node: "江苏多线", proto: "tcp", lp: 25566, ban: "违反服务条款" });
    D = {
      ro: q.get("ro") === "1",
      openfrp: { st: acc === "none" || acc === "lost" ? "off" : "on", lost: acc === "lost", t: 0 },
      sakura: { st: acc === "both" ? "on" : "off", key: "", busy: false, bad: false, replacing: false, t: 0 },
      frps: q.get("frps") === "set" ? { host: "frp.example.com", port: "7000", tokenSet: true } : { host: "", port: "7000", tokenSet: false },
      tuns: tun === "none" ? [] : tuns,
      loadErr: tun === "err", retrying: false,
      pf: "",   // 筛的哪一家（"" 是全部）
      lg: "",   // 正在看哪条隧道的日志
      logs: {}, // 每条隧道攒下的 frpc 输出（这次打开 MineDeck 以来的，同程序）
      outs,     // 平台上有、这里还没用的
      sync: { openfrp: sy === "load" ? "load" : "ok", sakura: sy === "load" ? "load" : sy === "err" ? "err" : "ok" }, // ok 读到了 | load 在读 | err 没读出来
      spin: {}, // 正在刷新的那几家
      fresh: false, // 演示「刚在官网建好」的那条出过没有
    };
    Object.assign(D.frps, { h: D.frps.host, p: D.frps.port, tk: "", saving: false, msg: "", bad: "" });
    // old_server 上午跑过一次、连不上（和它「连接失败」的报错对得上）；别的这次还没跑过，日志是空的
    const t4 = tuns.find(t => t.id === "t4"), at = Date.now() - 3 * 3600e3 - 17 * 60e3 - 2400;
    if (D.tuns.includes(t4)) D.logs.t4 = runLines(t4, true).map(l => logLine(t4, new Date(at + l[0]), l));
    return D;
  }
  const SYNC = ["openfrp", "sakura"];
  const canSync = k => SYNC.includes(k) && accOn(k) && !data().ro; // 局域网里打开时读不到平台上的，列表同原来
  const synced = k => canSync(k) && data().sync[k] === "ok";
  const isGone = t => !!t.gone && synced(t.plat) && !busy(t); // 平台上查不到的
  const outsOf = k => (synced(k) ? data().outs.filter(o => o.plat === k) : []);
  const cnt = k => data().tuns.filter(t => t.plat === k).length + outsOf(k).length;
  const onPlatform = k => data().tuns.filter(t => t.plat === k && !t.gone).length + data().outs.filter(o => o.plat === k).length; // 账户卡上的「已用 N 条」
  const total = () => data().tuns.length + SYNC.reduce((n, k) => n + outsOf(k).length, 0);
  const vis = () => data().tuns.filter(t => !data().pf || t.plat === data().pf); // 筛过以后看得见的
  const busy = t => !!(t.on || t.wait);
  // 平台账户连着没有（删除隧道时要看）：没连、授权中、凭据读不出来都算没连
  const accOn = k => (k === "openfrp" ? data().openfrp.st : data().sakura.st) === "on";
  const root = () => document.querySelector(".cp > .stn:not(.fade-out)");
  const block = k => root()?.querySelector(`.stn-ab[data-acc="${k}"]`);

  // =====================================================================================================
  // 平台账户
  // =====================================================================================================
  const tagCls = { vip: "vip", svip: "svip" };
  function pillOf(k) {
    const d = data();
    if (k === "openfrp") {
      const a = d.openfrp;
      if (a.st === "on") return ["ok", "已连接", ""];
      if (a.st === "wait") return ["warm", "授权中", ""];
      if (a.lost) return ["warn", "凭据无法解密", TIP.lost];
      return ["off", "未连接", ""];
    }
    return d.sakura.st === "on" ? ["ok", "已连接", ""] : ["off", "未连接", ""];
  }
  const pillHTML = ([c, t, tip]) => `<span class="stn-pill ${c}" data-pill${tip ? ` title="${esc(tip)}"` : ""}><i></i>${esc(t)}</span>`;
  const tunTxt = k => `已用 ${onPlatform(k)} / ${ACC[k].limit} 条`;
  const roAttr = () => (data().ro ? ` aria-disabled="true" title="${esc(TIP.ro)}"` : "");
  function accHead(k) {
    const name = { openfrp: "OpenFrp", sakura: "樱花穿透", frps: "自建 frps" }[k];
    return `<span class="stn-an" title="${esc(TIP[k])}">${name}</span><span class="stn-sp"></span>`
      + (k === "frps" ? `<span class="stn-fmsg" data-fmsg></span>` : pillHTML(pillOf(k)));
  }
  // 已连接：账户、几行数、底下一排按钮。在局域网里打开时程序不拉概览：账户和数换成一句，按钮照样摆着、灰着（规范第九节：灰掉、不藏）
  const ROLINE = `<div class="stn-ph"><span class="stn-phs" title="${esc(TIP.ro)}">局域网访问时仅可查看连接状态</span></div>`;
  function actsHTML(k) {
    const ro = data().ro;
    return `<div class="stn-acts">`
      + `<button type="button" class="stn-b" data-a="sign"${ro ? roAttr() : ` title="${esc(k === "openfrp" ? TIP.signOF : TIP.signSK)}"`}>签到<i data-ic="share" class="tr"></i></button>`
      + `<button type="button" class="stn-b" data-a="buy"${ro ? roAttr() : ` title="${esc(TIP.buy)}"`} aria-haspopup="menu">购买<i data-ic="chevronDown" class="tr"></i></button>`
      + `<span class="stn-sp"></span><button type="button" class="stn-b sdg" data-a="disc"${roAttr()}>断开</button></div>`;
  }
  function onBody(k) {
    const d = data(), a = ACC[k];
    if (d.ro) return ROLINE + actsHTML(k);
    const kv = (key, v, attr = "") => `<div class="stn-kv"><span class="k">${key}</span><span class="v"${attr}>${esc(v)}</span></div>`;
    const who = `<div class="stn-who"><b>${esc(a.name)}</b><span class="stn-tag ${tagCls[a.tier] || "plain"}">${esc(a.group)}</span><span class="stn-sp"></span>`
      + `<button type="button" class="stn-ib${d.spin[k] ? " busy" : ""}" data-a="ovr" title="${esc(W.refresh)}" aria-label="${esc(`刷新${platIn(k)}账户和隧道`)}"><i data-ic="refresh"></i></button>`
      + (k === "sakura" ? `<button type="button" class="stn-ib" data-a="replace" title="更换访问密钥" aria-label="更换樱花穿透访问密钥"><i data-ic="key"></i></button>` : "") + `</div>`;
    const rows = kv("流量", a.traffic) + kv("隧道", tunTxt(k), ` data-kv="tun"`) + (k === "sakura" ? kv("签到", a.sign) : "");
    return who + `<div class="stn-kvs">${rows}</div>` + actsHTML(k);
  }
  // OpenFrp 没连：虚线框里一颗「浏览器授权」；等授权时换成一句和「取消等待」
  function ofPh() {
    const d = data();
    if (d.ro) return `<button type="button" class="stn-b pri" data-a="auth"${roAttr()}><i data-ic="link"></i>浏览器授权</button>`;
    if (d.openfrp.st === "wait") return `<span class="stn-phs"><i data-ic="spinner" class="stn-spin"></i>等待在浏览器中完成授权…</span>`
      + `<button type="button" class="stn-b" data-a="cancelauth">取消等待</button>`;
    return `<button type="button" class="stn-b pri" data-a="auth" title="${esc(TIP.auth)}"><i data-ic="link"></i>浏览器授权</button>`;
  }
  // 樱花没连（或者在换密钥）：同向导第四步的粘贴框；在局域网里打开时框和「连接」灰着
  function skForm() {
    const d = data(), s = d.sakura, rep = s.replacing, ro = d.ro;
    return `<div class="stn-lbr"><span class="stn-lb">访问密钥</span><span class="stn-bad" data-kmsg>${s.bad ? "请粘贴访问密钥" : ""}</span><span class="stn-sp"></span>`
      + `<a class="stn-lk" data-a="getkey" title="${esc(TIP.getKey)}">去官网复制</a>`
      + (rep ? `<button type="button" class="stn-ib sm" data-a="unreplace" title="取消更换" aria-label="取消更换访问密钥"><i data-ic="x"></i></button>` : "") + `</div>`
      + `<div class="stn-kr"><div class="stn-iw${s.bad ? " bad" : ""}"><input class="stn-kin" type="password" placeholder="${rep ? "粘贴新的访问密钥" : "粘贴访问密钥"}" value="${esc(s.key)}"`
      + ` autocomplete="off" spellcheck="false" aria-label="樱花穿透访问密钥"${s.busy || ro ? " disabled" : ""}></div>`
      + `<button type="button" class="stn-kb" data-a="skconnect"${ro ? roAttr() : s.busy ? ` aria-disabled="true"` : s.key.trim() ? "" : ` aria-disabled="true" title="${esc(TIP.needKey)}"`}>${s.busy ? `<i data-ic="spinner" class="stn-spin"></i>连接中` : "连接"}</button></div>`
      + (rep ? "" : `<div class="stn-frpc" title="${esc(TIP.frpc)}"><i data-ic="info"></i><span>首次使用需手动放置 frpc</span></div>`);
  }
  // 自建 frps：地址、端口、令牌，底下「保存」
  const fDirtyN = f => (f.h.trim() !== f.host) + (f.p.trim() !== f.port) + (f.tk !== ""); // 改了几项（离开前拦要报数）
  const fDirty = f => fDirtyN(f) > 0;
  // 地址、端口填得对不对：返回 [哪一格, 那句红字]，没问题返回 null。只看状态、不动页面，saveFrps 拦不拦、「保存」灰不灰都用它（令牌是选填，不查）
  const fBad = f => {
    const host = f.h.trim(), port = f.p.trim();
    if (!host) return ["host", "请填写 frps 地址"];
    if (!/^\d+$/.test(port) || +port < 1 || +port > 65535) return ["port", "端口需在 1～65535 之间"];
    return null;
  };
  // 11-29 晚作者定：表单里填错的也照规范第九节「条件没满足的键」——改过了、但地址空着或端口不对时「保存」看着灰（不亮强调色）、悬停说第一条原因，
  // 点了照旧由 saveFrps 就地拦下（那一格标红、晃一下、光标落过去、标题右边一句红字），不标 data-hold（标了 kit.js 会截走这一下）。
  // 没改动时照旧灰着、点了没反应；局域网里打开、正在存时也一样。fGate：灰着但点了要拦一下的那一种
  const fGate = () => { const d = data(); return !d.ro && !d.frps.saving && fDirty(d.frps) && !!fBad(d.frps); };
  function frpsBody() {
    const d = data(), f = d.frps, ro = d.ro, dis = ro ? " readonly tabindex=\"-1\"" : "";
    const dirty = fDirty(f) && !ro, why = dirty && fBad(f);
    return `<div class="stn-fr"><div class="stn-iw${f.bad === "host" ? " bad" : ""}"><input class="stn-fin" data-f="h" placeholder="frps 地址" value="${esc(f.h)}" autocomplete="off" spellcheck="false" aria-label="frps 地址"${dis}></div>`
      + `<div class="stn-iw port${f.bad === "port" ? " bad" : ""}"><input class="stn-fin" data-f="p" placeholder="端口" value="${esc(f.p)}" inputmode="numeric" autocomplete="off" aria-label="frps 端口"${dis}></div></div>`
      + `<div class="stn-iw"><input class="stn-fin" data-f="tk" type="password" placeholder="${f.tokenSet ? "已设置（留空不修改）" : "认证令牌（选填）"}" value="${esc(f.tk)}" autocomplete="off" spellcheck="false" aria-label="frps 认证令牌"${dis}>`
      + `<button type="button" class="stn-ib" data-a="tclear"${ro ? roAttr() : ` title="清除已保存的认证令牌"`} aria-label="清除已保存的认证令牌"${f.tokenSet ? "" : " hidden"}><i data-ic="trash"></i></button></div>`
      + `<div class="stn-acts"><span class="stn-sp"></span><button type="button" class="stn-b sv${dirty && !why ? " on" : ""}" data-a="fsave" aria-disabled="${!dirty || f.saving || !!why}"`
      + `${ro ? ` title="${esc(TIP.ro)}"` : !dirty ? ` title="暂无未保存的修改"` : why ? ` title="${esc(why[1])}"` : ""}>${f.saving ? `<i data-ic="spinner" class="stn-spin"></i>` : ""}保存</button></div>`;
  }
  function accBody(k) {
    const d = data();
    if (k === "frps") return frpsBody();
    if (k === "openfrp") return d.openfrp.st === "on" ? onBody(k) : `<div class="stn-ph">${ofPh()}</div>`;
    return d.sakura.st === "on" && !d.sakura.replacing ? onBody(k) : skForm();
  }
  const accBlock = k => `<div class="stn-ab${k === "frps" ? " frps" : ""}" data-acc="${k}"><div class="stn-ah">${accHead(k)}</div><div class="stn-abd">${accBody(k)}</div></div>`;

  // =====================================================================================================
  // 全部隧道
  // =====================================================================================================
  function tunState(t) {
    if (t.broken) return ["warn", "凭据无法解密", TIP.broken];
    if (t.on) return ["ok", "运行中", ""];
    if (t.wait) return ["warm", "连接中", ""];
    if (isGone(t)) return ["warn", W.gone, W.goneTip(t.plat)];
    if (t.err) return ["bad", "连接失败", t.err];
    return ["off", "已停止", ""];
  }
  const detailHref = s => {
    const q = new URLSearchParams({ kind: s.id, tab: "net" });
    if (document.documentElement.dataset.theme === "light") q.set("theme", "light");
    return `detail.html?${q}`;
  };
  // 没绑定的那几样，开停、名字两处 paintRun 要就地改，写法单独拿出来
  const runTip = t => (t.broken ? TIP.noRun : busy(t) ? "停止隧道" : "启动隧道");
  const runIb = t => `<button type="button" class="stn-ib" data-a="run" data-run="${busy(t) ? "stop" : "play"}" title="${esc(runTip(t))}"${t.broken ? ` aria-disabled="true"` : ""}`
    + ` aria-label="${esc(`${busy(t) ? "停止" : "启动"}隧道 ${t.name}`)}"><i data-ic="${busy(t) ? "stop" : "play"}"></i></button>`;
  const nameAttrs = t => (busy(t) ? ` aria-disabled="true" data-hold="${esc(TIP.busyRen)}" title="${esc(TIP.busyRen)}"` : ` data-a="ren" role="button" tabindex="0" title="单击以修改隧道名称"`);
  // 删游戏隧道时一起删的：同一台服务器、同一平台上的语音隧道（同联机页）
  const mate = t => (t.server && t.kind === "game" && t.plat !== "custom" && data().tuns.find(x => x !== t && x.server === t.server && x.plat === t.plat && x.kind === "voice")) || null;
  // 一行分四格：字、地址、状态、最右边；只换变了的那几格
  function cells(t) {
    const s = t.server && srv(t.server), [c, st, tip] = tunState(t), b = busy(t), gone = isGone(t);
    const meta = [PLAT[t.plat], t.node, s ? t.name : t.pid ? "隧道 " + t.pid : t.lp ? "本地端口 " + t.lp : ""].filter(Boolean).join(" · ");
    const m = `<div class="stn-r1">` + (s ? `<span class="stn-rn">${esc(s.name)}</span>` : `<span class="stn-rn"${nameAttrs(t)}>${esc(t.name)}</span>`)
      + `<span class="stn-tag plain">${t.kind === "voice" ? "语音" : "游戏"}</span>`
      + (s ? "" : `<span class="stn-nb">未绑定服务器</span>`) + `</div>`
      + (gone ? `<div class="stn-r2 warn" title="${esc(`${meta}\n${W.goneTip(t.plat)}`)}">${W.goneLine}</div>` : `<div class="stn-r2">${esc(meta)}</div>`);
    const a = t.broken || gone || !t.addr ? `<span class="stn-na">—</span>`
      : `<span class="stn-ad"${t.last && !t.on ? ` title="${esc(TIP.last)}"` : ""}>${esc(t.addr)}</span>` + (t.last && !t.on ? `<span class="stn-tag plain" title="${esc(TIP.last)}">上次</span>` : "")
        + `<button type="button" class="stn-ib" data-a="copy" data-copy="${esc(t.addr)}" title="复制" aria-label="复制 ${esc(t.addr)}"><i data-ic="copy"></i></button>`;
    const p = pillHTML([c, st, tip]);
    const lg = `<button type="button" class="stn-ib" data-a="log" title="日志" aria-label="${esc(`查看隧道 ${t.name} 的日志`)}"><i data-ic="doc"></i></button>`;
    const nodel = b || !!(mate(t) && busy(mate(t))); // 一起删的语音隧道在运行时也先停
    const del = `<button type="button" class="stn-ib" data-a="del" title="${esc(nodel ? TIP.busyDel : "删除")}"${nodel ? ` aria-disabled="true" data-hold="${esc(TIP.busyDel)}"` : ""} aria-label="${esc(`删除隧道 ${t.name}`)}"><i data-ic="trash"></i></button>`;
    const x = s ? lg + del + `<i data-ic="chevronRight" class="stn-go"></i>`
      : runIb(t) + lg
        + `<button type="button" class="stn-bb" data-a="bind" aria-haspopup="menu"${b ? ` aria-disabled="true" data-hold="${esc(TIP.busyBind)}" title="${esc(TIP.busyBind)}"` : ""}>绑定到…</button>`
        + del;
    return { m, a, p, x };
  }
  function rowAttrs(t) {
    const s = t.server && srv(t.server);
    return s ? { cls: "stn-row go", role: "link", tab: "0", href: detailHref(s), tip: `前往「${s.name}」的联机页` } : { cls: "stn-row", role: "", tab: "", href: "", tip: "" };
  }
  function rowHTML(t) {
    const c = cells(t), r = rowAttrs(t);
    return `<div class="${r.cls}" data-t="${t.id}"${r.role ? ` role="link" tabindex="0" data-href="${esc(r.href)}" title="${esc(r.tip)}"` : ""}>`
      + `<div class="stn-rm">${c.m}</div><div class="stn-ra">${c.a}</div><div class="stn-rs">${c.p}</div><div class="stn-rx">${c.x}</div></div>`;
  }
  function listHTML() {
    const d = data();
    if (d.loadErr) return `<div class="stn-err"><span class="stn-ei"><i data-ic="warn"></i></span><span class="stn-et" title="${esc(TIP.loadErr)}">无法读取隧道列表</span>`
      + `<button type="button" class="stn-bb" data-a="retry"${d.retrying ? ` aria-disabled="true"` : ""}><i data-ic="${d.retrying ? "spinner" : "refresh"}"${d.retrying ? ` class="stn-spin"` : ""}></i>重试</button></div>`;
    const v = vis(), g = g2HTML();
    return v.map(rowHTML).join("") + (v.length || g ? "" : emptyHTML()) + (g ? `<div class="stn-g2">${g}</div>` : "");
  }
  // 看得见的一条都没有：还在读平台上的，就写在读；筛着的那一家一条都没有，写那一家
  const emptyHTML = () => `<div class="stn-empty">${waiting().length ? `<i data-ic="spinner" class="stn-spin"></i>${W.load}` : data().pf && total() ? `暂无${platIn(data().pf)}隧道` : "暂无隧道"}</div>`;

  // =====================================================================================================
  // 平台上的其他隧道（2027-01-02）：列表下半部分单独一组
  // =====================================================================================================
  const seen = k => !data().pf || data().pf === k; // 筛着别的一家时不出
  const visOuts = () => data().outs.filter(o => synced(o.plat) && seen(o.plat));
  const waiting = () => SYNC.filter(k => canSync(k) && data().sync[k] === "load" && seen(k));
  const failed = () => SYNC.filter(k => canSync(k) && data().sync[k] === "err" && seen(k));
  // 用不了的：被平台封禁、不是 TCP 也不是 UDP（说法同联机页「已有隧道」）。「绑定到…」灰着，还能删
  const outBad = o => (o.ban ? `这条隧道已被平台封禁：${o.ban}` : o.proto !== "tcp" && o.proto !== "udp" ? `此为 ${o.proto.toUpperCase()} 隧道，游戏联机需使用 TCP 隧道` : "");
  function outHTML(o) {
    const bad = outBad(o), meta = [PLAT[o.plat], o.node, "隧道 " + o.pid].filter(Boolean).join(" · ");
    return `<div class="stn-row" data-k="o:${o.id}" data-o="${o.id}"><div class="stn-rm"><div class="stn-r1"><span class="stn-rn" title="${esc(W.g2Tip)}">${esc(o.name)}</span><span class="stn-tag plain">${o.proto.toUpperCase()}</span></div>`
      + (o.ban ? `<div class="stn-r2 bad" title="${esc(`${meta}\n${bad}`)}">${esc(bad)}</div>` : `<div class="stn-r2">${esc(meta)}</div>`) + `</div>`
      + `<div class="stn-ra"><span class="stn-op">本地端口 ${o.lp}</span></div><div class="stn-rs"></div><div class="stn-rx">`
      + `<button type="button" class="stn-bb" data-a="obind" aria-haspopup="menu"${bad ? ` aria-disabled="true" data-hold="${esc(bad)}" title="${esc(bad)}"` : ""}>绑定到…</button>`
      + `<button type="button" class="stn-ib" data-a="odel" title="删除" aria-label="${esc(`删除${platIn(o.plat)}上的隧道 ${o.name}`)}"><i data-ic="trash"></i></button></div></div>`;
  }
  // 小标题：还在读时后面是转圈，读完是条数
  const g2Head = () => `<span class="stn-gt" title="${esc(W.g2Tip)}">${W.g2}</span>` + (waiting().length ? `<i data-ic="spinner" class="stn-spin"></i>` : `<span class="stn-tc">${visOuts().length}</span>`);
  const errHTML = k => `<div class="stn-ge" data-k="e:${k}"><i data-ic="warn"></i><span title="${esc(`连不上${platIn(k, " ", "")}，请检查网络后重试`)}">${esc(W.err(k))}</span>`
    + `<button type="button" class="stn-bb" data-a="oretry" data-p="${k}"${data().spin[k] ? ` aria-disabled="true"` : ""}><i data-ic="refresh"${data().spin[k] ? ` class="stn-spin"` : ""}></i>重试</button></div>`;
  function g2HTML() {
    const o = visOuts(), w = waiting(), f = failed(), head = vis().length && (o.length || w.length); // 上面一条都没有时不出小标题：「其他」无从说起，条数也和「全部隧道」重复
    return (head ? `<div class="stn-gh" data-k="h">${g2Head()}</div>` : "") + o.map(outHTML).join("") + f.map(errHTML).join("");
  }
  const FROM = { opacity: 0, transform: "translateY(5px)" }, TO = { opacity: 1, transform: "none" };
  const rise = (els, d = 0) => els.forEach((x, i) => x.animate([FROM, TO], { duration: 220, delay: d + i * 22, easing: EASE_OUT, fill: "backwards" }));
  const slideOff = (el, done) => { // 往右划 32 像素淡掉，再收起（同 dropRow）
    el.style.pointerEvents = "none"; el.dataset.k = ""; el.removeAttribute("data-o"); el.removeAttribute("data-t");
    el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(32px)" }], { duration: 180, easing: EASE_IN, fill: "forwards" }).onfinish = () => {
      const h = el.offsetHeight, mt = parseFloat(getComputedStyle(el).marginTop) || 0;
      el.style.overflow = "hidden";
      el.animate([{ height: h + "px", marginTop: mt + "px" }, { height: "0px", marginTop: "0px" }], { duration: 180, easing: SLIDE, fill: "forwards" }).onfinish = () => { el.remove(); done && done(); repaintBar(); };
    };
  };
  // 下面那组照数据对一遍：没有了的划掉，新来的从下面淡进来，小标题的条数跟着换；上面的行不动
  function paintOuts() {
    const l = root()?.querySelector(".stn-list"); if (!l || data().loadErr) return;
    const box = document.createElement("div"); box.innerHTML = g2HTML(); C.KIT.hydrate(box);
    let g = l.querySelector(".stn-g2");
    if (!g && box.children.length) { g = Object.assign(document.createElement("div"), { className: "stn-g2" }); l.appendChild(g); }
    const fresh = [], tidy = () => { if (!g.children.length) g.remove(); }; // 空了连分隔线一起收掉
    if (g) {
      const want = [...box.children], have = new Map([...g.children].filter(x => x.dataset.k).map(x => [x.dataset.k, x])), keep = new Set(want.map(x => x.dataset.k));
      for (const [k, el] of have) if (!keep.has(k)) { if (k === "h") el.remove(); else slideOff(el, tidy); }
      let at = null; // 从后往前放，位置对得上的不搬
      for (const w of want.reverse()) {
        const cur = have.get(w.dataset.k);
        if (cur) { if (w.dataset.k[0] !== "o" && cur.innerHTML !== w.innerHTML) cur.innerHTML = w.innerHTML; at = cur; }
        else { g.insertBefore(w, at || null); at = w; fresh.unshift(w); }
      }
      tidy();
    }
    paintEmpty(); rise(fresh); repaintBar();
  }
  // 「暂无隧道」那句出不出
  function paintEmpty() {
    const l = root()?.querySelector(".stn-list"); if (!l || data().loadErr) return;
    const need = !vis().length && !g2HTML(), cur = l.querySelector(".stn-empty"), html = need ? emptyHTML() : "";
    if (cur && cur._h === html) return;
    cur?.remove(); if (!need) return;
    l.insertAdjacentHTML("afterbegin", html); const el = l.firstElementChild; C.KIT.hydrate(el); el._h = html; rise([el]);
  }
  // 平台上的那一批变了（读到了、刷新了、账户连上或断开）：下面一组、上面各行标没标「查不到」、条数、筛选片、账户卡一起对一遍
  function syncPaint() {
    paintOuts(); data().tuns.forEach(t => { if (t.gone) paintRow(t); });
    paintCount(); paintChips(); SYNC.forEach(paintKvTun);
  }
  // 向平台取一次：点刷新、重试、账户刚连上都走这里。草图里等 0.9 秒
  function pull(k) {
    const d = data(); if (!canSync(k) || d.spin[k]) return;
    d.spin[k] = true; paintSpin(k); paintOuts();
    setTimeout(() => {
      d.spin[k] = false; d.sync[k] = "ok";
      if (k === "openfrp" && !d.fresh && d.outs.length) { // 演示：刚在官网建好的一条
        d.fresh = true; d.outs.splice(1, 0, { id: "p4", name: "mc_25567_new", plat: "openfrp", pid: "203206", node: "#29 香港-4", proto: "tcp", lp: 25567 });
      }
      paintSpin(k); syncPaint();
    }, 900);
  }
  // 刷新键转着：停的时候把那一圈转完（规范第五节）
  function paintSpin(k) {
    const b = block(k)?.querySelector('[data-a="ovr"]'); if (!b) return;
    if (data().spin[k]) { b.classList.add("busy"); return; }
    const ic = b.querySelector(".ico"); if (!ic) return;
    ic.addEventListener("animationiteration", () => { if (!data().spin[k]) b.classList.remove("busy"); }, { once: true });
  }
  const countTxt = () => (data().loadErr || !total() ? "" : String(total()));
  // 平台筛选片：点一家只看那一家，再点同一家回到全部（作者 11-29 定）；一条都没有、读不出来时不出
  const chipsHidden = () => data().loadErr || !total();
  const pfTip = k => (data().pf === k ? "再次点击以显示全部隧道" : `仅显示${platIn(k)}隧道`);
  const chipsHTML = () => `<div class="stn-fs" role="group" aria-label="按平台筛选"${chipsHidden() ? " hidden" : ""}><i class="stn-fhl"></i>`
    + PFS.map(k => `<button type="button" class="stn-f${data().pf === k ? " on" : ""}" data-a="pf" data-pf="${k}" aria-pressed="${data().pf === k}" title="${esc(pfTip(k))}">`
      + `${esc(PLAT[k])}<span class="stn-fn">${cnt(k)}</span></button>`).join("") + `</div>`;

  function html(ctx) {
    C = ctx; data().lg = ""; // 换回这一类时日志收起，停在列表
    return `<div class="stn"><section class="stn-acc" aria-label="平台账号">${["openfrp", "sakura", "frps"].map(accBlock).join("")}</section>`
      + `<section class="stn-tl" aria-label="全部隧道"><div class="stn-th"><span class="stn-tt" title="${esc(TIP.list)}">全部隧道</span><span class="stn-tc" data-count>${countTxt()}</span>`
      + `<span class="stn-sp"></span>${chipsHTML()}</div>`
      + `<div class="stn-lw"><div class="list stn-list">${listHTML()}</div><span class="thumb"></span></div></section></div>`;
  }

  // =====================================================================================================
  // 只换动了的那一处
  // =====================================================================================================
  // 一块里的几样逐项换：旧的往上 5 像素淡掉（0.09 秒，错开 22 毫秒），新的从下面 5 像素一样一样淡进来（0.22 秒）
  function swapKids(box, html, after) {
    if (!box) return;
    const tok = box._tok = (box._tok || 0) + 1, olds = [...box.children];
    olds.forEach((x, i) => {
      x.getAnimations().forEach(a => a.cancel());
      x.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, delay: i * 22, easing: EASE_IN, fill: "forwards" });
    });
    setTimeout(() => {
      if (box._tok !== tok || !box.isConnected) return;
      box.innerHTML = html; C.KIT.hydrate(box); after && after();
      [...box.children].forEach((x, i) => x.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" }));
    }, olds.length ? 90 + (olds.length - 1) * 22 : 0);
  }
  // 一格换掉（字不同才换）
  function swapCell(el, html) {
    if (!el || el._h === html) return;
    el._h = html;
    const tok = el._tok = (el._tok || 0) + 1;
    el.getAnimations().forEach(a => a.cancel());
    el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: EASE_IN, fill: "forwards" }).onfinish = () => {
      if (el._tok !== tok) return;
      el.innerHTML = html; C.KIT.hydrate(el); el.getAnimations().forEach(a => a.cancel());
      el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
    };
  }
  function paintPill(k) {
    const b = block(k); if (!b) return;
    const old = b.querySelector("[data-pill]"), want = pillOf(k);
    if (old.textContent === want[1]) { setTip(old, want[2]); return; }
    const wrap = document.createElement("span"); wrap.innerHTML = pillHTML(want); const nw = wrap.firstChild;
    old.replaceWith(nw);
    nw.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
  }
  const paintBody = k => { const b = block(k); if (b) swapKids(b.querySelector(".stn-abd"), accBody(k)); };
  const paintAcc = k => { paintPill(k); paintBody(k); };
  // OpenFrp 没连时只换虚线框里面
  function paintPh() {
    const b = block("openfrp"), ph = b?.querySelector(".stn-ph");
    if (!ph) { paintBody("openfrp"); return; }
    swapKids(ph, ofPh());
  }
  // 账户块里的「已用 N / 上限 条」：隧道少了、多了跟着换；那一块没在显示账户（没连、在局域网里打开）时什么都不做
  function paintKvTun(k) {
    const el = block(k)?.querySelector('[data-kv="tun"]'); if (!el) return;
    const t = tunTxt(k); if (el.textContent === t) return;
    el.textContent = t; el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
  }
  // 樱花的粘贴框：连接中、空着点了这几样只改属性和那一句，框不重画（光标、输入法不断）
  function paintSkForm() {
    const b = block("sakura"); if (!b) return; const s = data().sakura;
    const iw = b.querySelector(".stn-iw"), inp = b.querySelector(".stn-kin"), kb = b.querySelector(".stn-kb"), msg = b.querySelector("[data-kmsg]");
    if (!iw || !kb) return;
    iw.classList.toggle("bad", s.bad); inp.disabled = s.busy;
    const m = s.bad ? "请粘贴访问密钥" : ""; if (msg.textContent !== m) msg.textContent = m;
    const want = s.busy ? `${C.KIT.icon("spinner", "stn-spin")}连接中` : "连接";
    if (kb._h !== want) { kb._h = want; kb.innerHTML = want; }
    if (data().ro) return; // 局域网里打开：照旧灰着（roAttr），不在这里动
    const nokey = !s.busy && !s.key.trim();
    setAttr(kb, "aria-disabled", s.busy || nokey); setTip(kb, nokey ? TIP.needKey : "");
  }
  function paintFrps() {
    const b = block("frps"); if (!b) return; const d = data(), f = d.frps;
    const [ih, ip] = b.querySelectorAll(".stn-fr .stn-iw"), tk = b.querySelector('[data-f="tk"]'), cl = b.querySelector('[data-a="tclear"]'), sv = b.querySelector('[data-a="fsave"]');
    ih.classList.toggle("bad", f.bad === "host"); ip.classList.toggle("bad", f.bad === "port");
    const ph = f.tokenSet ? "已设置（留空不修改）" : "认证令牌（选填）"; if (tk.placeholder !== ph) tk.placeholder = ph;
    if (tk.value !== f.tk) tk.value = f.tk;
    b.querySelectorAll('[data-f="h"], [data-f="p"]').forEach(i => { const v = f[i.dataset.f]; if (i.value !== v) i.value = v; });
    cl.hidden = !f.tokenSet;
    const dirty = fDirty(f) && !d.ro, why = dirty && fBad(f); // 填错了：灰着、悬停说原因（见 fGate）
    sv.classList.toggle("on", dirty && !why); setAttr(sv, "aria-disabled", !dirty || f.saving || !!why); setTip(sv, d.ro ? TIP.ro : !dirty ? "暂无未保存的修改" : why ? why[1] : "");
    const want = `${f.saving ? C.KIT.icon("spinner", "stn-spin") : ""}保存`; if (sv._h !== want) { sv._h = want; sv.innerHTML = want; }
    const m = b.querySelector("[data-fmsg]"); if (m.textContent !== f.msg) m.textContent = f.msg;
  }
  function paintCount() {
    const el = root()?.querySelector("[data-count]"); if (!el) return;
    const t = countTxt(); if (el.textContent === t) return;
    el.textContent = t; el.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
  }
  function paintRow(t) {
    const el = root()?.querySelector(`.stn-row[data-t="${t.id}"]`); if (!el) return;
    const c = cells(t), r = rowAttrs(t);
    el.className = r.cls + (el._edit ? " ed" : "");
    if (r.role) { el.setAttribute("role", "link"); el.tabIndex = 0; el.dataset.href = r.href; setTip(el, r.tip); }
    else { el.removeAttribute("role"); el.removeAttribute("tabindex"); delete el.dataset.href; setTip(el, ""); }
    if (!el._edit) swapCell(el.querySelector(".stn-rm"), c.m); // 正在改名的那格不动（框还开着）
    swapCell(el.querySelector(".stn-ra"), c.a); swapCell(el.querySelector(".stn-rs"), c.p); swapCell(el.querySelector(".stn-rx"), c.x);
  }
  // 开停：只换变了的那几样——状态胶囊、「上次」那颗、名字能不能点、开停的图标、绑定和删除灰不灰；日志开着的话那边的状态和按钮也换
  function paintRun(t) {
    const el = root()?.querySelector(`.stn-row[data-t="${t.id}"]`);
    if (el) {
      const c = cells(t), ra = el.querySelector(".stn-ra"), rm = el.querySelector(".stn-rm"), rx = el.querySelector(".stn-rx");
      swapCell(el.querySelector(".stn-rs"), c.p);
      if (!morphAddr(ra, t)) swapCell(ra, c.a);
      if (!el._edit) { morphName(rm.querySelector(".stn-rn"), t); rm._h = c.m; }
      if (!morphActs(rx, t)) swapCell(rx, c.x);
    }
    paintLogHead(t);
  }
  // 地址那格：地址不变，只把「上次」那颗淡出或淡进来
  function morphAddr(cell, t) {
    const ad = cell?.querySelector(".stn-ad"); if (!ad) return false;
    const want = !!(t.last && !t.on), tag = [...cell.querySelectorAll(".stn-tag")].find(x => !x._going);
    setTip(ad, want ? TIP.last : "");
    if (want && !tag) {
      ad.insertAdjacentHTML("afterend", `<span class="stn-tag plain" title="${esc(TIP.last)}">上次</span>`);
      ad.nextElementSibling.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
    } else if (!want && tag) {
      tag._going = true;
      tag.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: EASE_IN, fill: "forwards" }).onfinish = () => tag.remove();
    }
    cell._h = cells(t).a; return true;
  }
  // 名字：运行中不能点（改名要先停），停了又能点
  function morphName(sp, t) {
    if (!sp || t.server) return;
    if (busy(t)) { delete sp.dataset.a; sp.removeAttribute("role"); sp.removeAttribute("tabindex"); sp.setAttribute("aria-disabled", "true"); sp.dataset.hold = TIP.busyRen; setTip(sp, TIP.busyRen); }
    else { sp.dataset.a = "ren"; sp.setAttribute("role", "button"); sp.tabIndex = 0; sp.removeAttribute("aria-disabled"); delete sp.dataset.hold; setTip(sp, "单击以修改隧道名称"); }
  }
  // 最右边：开停那颗换图标（旧的淡掉、新的淡进来），绑定和删除跟着灰不灰（透明度自己过渡）
  function morphActs(cell, t) {
    const run = cell?.querySelector('[data-a="run"]'); if (!run) return false;
    const b = busy(t), want = b ? "stop" : "play";
    if (run.dataset.run !== want) {
      run.dataset.run = want;
      const tok = run._tok = (run._tok || 0) + 1, old = run.firstElementChild;
      const put = () => {
        if (run._tok !== tok) return;
        run.innerHTML = C.KIT.icon(want);
        run.firstElementChild.animate([{ opacity: 0, transform: "scale(.6)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
      };
      if (old) old.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "scale(.6)" }], { duration: 90, easing: EASE_IN, fill: "forwards" }).onfinish = put; else put();
    }
    setTip(run, runTip(t)); setAttr(run, "aria-label", `${b ? "停止" : "启动"}隧道 ${t.name}`);
    const bind = cell.querySelector('[data-a="bind"]'), del = cell.querySelector('[data-a="del"]');
    if (bind) { setAttr(bind, "aria-disabled", b); if (b) bind.dataset.hold = TIP.busyBind; else delete bind.dataset.hold; setTip(bind, b ? TIP.busyBind : ""); }
    if (del) { setAttr(del, "aria-disabled", b); if (b) del.dataset.hold = TIP.busyDel; else delete del.dataset.hold; setTip(del, b ? TIP.busyDel : "删除"); }
    cell._h = cells(t).x; return true;
  }
  // 画出来的每一格记下它的源码（换了图标以后 innerHTML 和源码对不上），paintRow 只换源码变了的那几格
  function stamp(scope) {
    scope?.querySelectorAll(".stn-row[data-t]").forEach(el => {
      const t = data().tuns.find(x => x.id === el.dataset.t); if (!t) return; const c = cells(t);
      el.querySelector(".stn-rm")._h = c.m; el.querySelector(".stn-ra")._h = c.a; el.querySelector(".stn-rs")._h = c.p; el.querySelector(".stn-rx")._h = c.x;
    });
  }
  const repaintBar = () => root()?.querySelector(".stn-lw")?._paint?.();
  // 拿掉一行：往右划 32 像素淡掉（0.18 秒），再收起
  function dropRow(t) {
    const d = data(), i = d.tuns.indexOf(t); if (i < 0) return;
    d.tuns.splice(i, 1); (t._tm || []).forEach(clearTimeout); delete d.logs[t.id];
    if (!total()) d.pf = ""; // 一条都不剩：筛选片收起，回到全部
    const el = root()?.querySelector(`.stn-row[data-t="${t.id}"]`);
    paintCount(); paintChips(); paintKvTun("openfrp"); paintKvTun("sakura");
    if (!el) return;
    el.style.pointerEvents = "none";
    el.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(32px)" }], { duration: 180, easing: EASE_IN, fill: "forwards" }).onfinish = () => {
      const h = el.offsetHeight, mt = parseFloat(getComputedStyle(el).marginTop) || 0;
      el.style.overflow = "hidden";
      el.animate([{ height: h + "px", marginTop: mt + "px" }, { height: "0px", marginTop: "0px" }], { duration: 180, easing: SLIDE, fill: "forwards" }).onfinish = () => {
        el.remove(); paintEmpty(); // 看得见的一条都不剩：「暂无隧道」或筛着的那家「暂无 X 隧道」
        repaintBar();
      };
    };
  }

  // =====================================================================================================
  // 平台筛选（作者 11-29 定）：选中块滑过去（0.32 秒，同联机页节点面板的筛选片）；没选到选中是选中块原地淡进来，取消是原地淡掉
  // =====================================================================================================
  function placeHl(animate) {
    const g = root()?.querySelector(".stn-fs"); if (!g || g.hidden) return;
    const hl = g.querySelector(".stn-fhl"), on = g.querySelector(".stn-f.on");
    if (!on) { g.classList.remove("has"); return; }
    const slide = animate && g.classList.contains("has");
    if (!slide) hl.style.transition = animate ? "opacity .2s" : "none";
    hl.style.transform = `translateX(${on.offsetLeft}px)`; hl.style.width = on.offsetWidth + "px";
    if (!slide) void hl.offsetWidth;
    g.classList.add("has");
    if (!slide) requestAnimationFrame(() => { hl.style.transition = ""; });
  }
  // 条数变了、一条都不剩、读出来了：筛选片跟着换（只换变了的数）
  function paintChips() {
    const g = root()?.querySelector(".stn-fs"); if (!g) return; const d = data();
    g.querySelectorAll(".stn-f").forEach(b => {
      const k = b.dataset.pf, on = d.pf === k, n = b.querySelector(".stn-fn"), v = String(cnt(k));
      b.classList.toggle("on", on); b.setAttribute("aria-pressed", on); setTip(b, pfTip(k));
      if (n.textContent !== v) { n.textContent = v; if (!g.hidden) n.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT }); }
    });
    const hide = chipsHidden();
    if (g.hidden !== hide) {
      g.hidden = hide;
      if (!hide) { placeHl(false); g.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT }); }
      return;
    }
    placeHl(true);
  }
  function pickPf(k) {
    const d = data(), old = d.pf, nw = old === k ? "" : k, order = ["", ...PFS];
    d.pf = nw; closeMenu(true);
    paintChips(); regrid(order.indexOf(nw) > order.indexOf(old) ? 1 : -1);
  }
  // 换筛选：规范第七节「卡片、行一批换」——旧的整块往反方向挪 5 像素淡掉（0.09 秒），新的从点的那一侧挪 5 像素、一行一行淡进来（0.22 秒、错开 22 毫秒，只做看得见的）。
  // 主会话任务单写的是「清单加减」那种（拿掉的往右划、新加的从下面浮），规范把换筛选归在一批换、联机页节点面板也是一批换（regridNodes），照规范做；
  // 要换成清单加减只改这一个函数
  function regrid(dir) {
    const l = root()?.querySelector(".stn-list"); if (!l) return;
    l.getAnimations({ subtree: true }).forEach(a => a.cancel());
    const tok = l._tok = (l._tok || 0) + 1;
    const a = l.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: `translateX(${-5 * dir}px)` }], { duration: 90, easing: EASE_IN, fill: "forwards" });
    a.onfinish = () => {
      if (l._tok !== tok || !l.isConnected) return;
      l.scrollTop = 0; l.innerHTML = listHTML(); C.KIT.hydrate(l); stamp(l); a.cancel();
      const lb = l.getBoundingClientRect();
      [...l.querySelectorAll(":scope > :not(.stn-g2), .stn-g2 > *")].filter(c => c.getBoundingClientRect().top < lb.bottom).forEach((c, i) =>
        c.animate([{ opacity: 0, transform: `translateX(${5 * dir}px)` }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" }));
      repaintBar();
    };
  }

  // =====================================================================================================
  // 开停（同联机页的 connectTun：连接中 1.5 秒以后运行中；old_server 每次都连不上，停在「连接失败」）。开着日志的话 frpc 的输出一行一行进来
  // =====================================================================================================
  function runTun(t) {
    (t._tm || []).forEach(clearTimeout); t._tm = [];
    if (busy(t)) { t.on = false; t.wait = false; paintRun(t); return; } // 停：连接中点了也是停（同联机页）
    if (t.broken) return;
    const fail = FAILS.has(t.id);
    t.wait = true; paintRun(t);
    t._tm = runLines(t, fail).map(l => setTimeout(() => pushLog(t, logLine(t, new Date(), l)), l[0]));
    t._tm.push(setTimeout(() => {
      t.wait = false;
      if (fail) t.err = `frpc 报错：proxy name [${t.pname || t.name}] is already in use（该隧道已在其他电脑上连接）`; else { t.on = true; t.err = ""; }
      paintRun(t);
    }, 1500));
  }

  // =====================================================================================================
  // 日志：整栏换成这条隧道的 frpc 输出（左上角返回、右上角开停），列表盖在下面不动；Esc 也是返回
  // =====================================================================================================
  const lineHTML = s => `<div${/^\S+ \S+ \[W\]/.test(s) ? ` class="w"` : /^\S+ \S+ \[E\]/.test(s) ? ` class="e"` : ""}>${esc(s)}</div>`;
  const logRun = t => (busy(t) ? `<button type="button" class="stn-bb" data-a="run"><i data-ic="stop"></i>停止隧道</button>`
    : `<button type="button" class="stn-bb" data-a="run"${t.broken ? ` aria-disabled="true" title="${esc(TIP.noRun)}"` : ""}><i data-ic="play"></i>启动隧道</button>`);
  function logHTML(t) {
    const ls = data().logs[t.id] || [];
    return `<div class="stn-lh"><button type="button" class="stn-ib" data-a="back" title="返回全部隧道" aria-label="返回全部隧道"><i data-ic="arrowLeft"></i></button>`
      + `<span class="stn-lt">${esc(t.name)}</span><span class="stn-tag plain">${t.kind === "voice" ? "语音" : "游戏"}</span>`
      + `<span class="stn-lp" data-lpill>${pillHTML(tunState(t))}</span><span class="stn-sp"></span><span class="stn-lr" data-lrun>${logRun(t)}</span></div>`
      + `<div class="stn-lw lg"><div class="list stn-log" tabindex="0" aria-label="${esc(`隧道 ${t.name} 的 frpc 日志`)}">${ls.map(lineHTML).join("")}</div><span class="thumb"></span>`
      + `<div class="stn-le"${ls.length ? " hidden" : ""}>暂无日志。启动隧道后，此处将显示 frpc 的输出。</div></div>`;
  }
  const secEl = () => root()?.querySelector(".stn-tl");
  function openLog(t) {
    const sec = secEl(), d = data(); if (!sec || d.lg) return;
    closeMenu(true); d.lg = t.id;
    const olds = [sec.querySelector(".stn-th"), sec.querySelector(".stn-lw:not(.lg)")], tok = sec._tok = (sec._tok || 0) + 1;
    olds.forEach((x, i) => { x.getAnimations().forEach(a => a.cancel()); x.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(-5px)" }], { duration: 90, delay: i * 22, easing: EASE_IN, fill: "forwards" }); });
    setTimeout(() => {
      if (sec._tok !== tok || !sec.isConnected) return;
      sec.querySelectorAll(".stn-lg").forEach(x => x.remove());
      sec.classList.add("lg"); olds.forEach(x => { x.inert = true; });
      const lg = Object.assign(document.createElement("div"), { className: "stn-lg" }); lg.dataset.lg = t.id;
      lg.innerHTML = logHTML(t); C.KIT.hydrate(lg); sec.appendChild(lg);
      lg.querySelector("[data-lpill]")._h = pillHTML(tunState(t)); lg.querySelector("[data-lrun]")._h = logRun(t);
      const w = lg.querySelector(".stn-lw"), l = w.querySelector(".list"); C.thinBar(w); l.scrollTop = l.scrollHeight; w._paint();
      [...lg.children].forEach((x, i) => x.animate([{ opacity: 0, transform: "translateX(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" }));
      lg.querySelector('[data-a="back"]').focus({ preventScroll: true, focusVisible: false });
    }, 90 + 22);
  }
  function closeLog() {
    const sec = secEl(), d = data(), lg = sec?.querySelector(".stn-lg"), id = d.lg; d.lg = "";
    if (!sec) return;
    const tok = sec._tok = (sec._tok || 0) + 1;
    if (!lg) { // 刚点开、日志还没换上来就按了返回：上面那次作废，列表原样淡回来
      sec.classList.remove("lg");
      [sec.querySelector(".stn-th"), sec.querySelector(".stn-lw")].forEach(x => { x.inert = false; x.getAnimations().forEach(a => a.cancel()); });
      return;
    }
    [...lg.children].forEach((x, i) => x.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(5px)" }], { duration: 90, delay: i * 22, easing: EASE_IN, fill: "forwards" }));
    setTimeout(() => {
      if (sec._tok !== tok || !sec.isConnected) return;
      lg.remove(); sec.classList.remove("lg");
      [sec.querySelector(".stn-th"), sec.querySelector(".stn-lw")].forEach((x, i) => {
        x.inert = false; x.getAnimations().forEach(a => a.cancel());
        x.animate([{ opacity: 0, transform: "translateX(-5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" });
      });
      repaintBar(); placeHl(false);
      sec.querySelector(`.stn-row[data-t="${id}"] [data-a="log"]`)?.focus({ preventScroll: true, focusVisible: false }); // 焦点回到点开日志的那颗
    }, 90 + 22);
  }
  // 新的一行：从下面浮上来（清单加减），原来停在最底下的话跟着滚到底
  function pushLog(t, s) {
    (data().logs[t.id] ||= []).push(s);
    const lg = secEl()?.querySelector(`.stn-lg[data-lg="${t.id}"]`); if (!lg) return;
    const l = lg.querySelector(".stn-log"), w = l.parentElement, end = l.scrollTop + l.clientHeight >= l.scrollHeight - 4, em = lg.querySelector(".stn-le");
    if (em && !em.hidden) em.hidden = true;
    l.insertAdjacentHTML("beforeend", lineHTML(s));
    l.lastElementChild.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
    if (end) l.scrollTop = l.scrollHeight;
    w._paint?.();
  }
  function paintLogHead(t) {
    const lg = secEl()?.querySelector(`.stn-lg[data-lg="${t.id}"]`); if (!lg) return;
    swapCell(lg.querySelector("[data-lpill]"), pillHTML(tunState(t))); swapCell(lg.querySelector("[data-lrun]"), logRun(t));
  }

  // =====================================================================================================
  // 改名：点名字就地出框（同向导封面上的名字：平时是字、悬停出底色、点进去才出框）。回车存、Esc 不改、点别处也算存（同规范第九节步进打字）；
  // 空着、重名时框标红、晃一下、下面那行换成一句红字，回车不走；这时点别处就照原样放回去
  // =====================================================================================================
  function startRename(t, sp) {
    const row = sp.closest(".stn-row"); if (!row || row._edit || busy(t) || t.server) return;
    const r2 = row.querySelector(".stn-r2"), meta = r2.textContent;
    const inp = Object.assign(document.createElement("input"), { className: "stn-ri", value: t.name, maxLength: 30, spellcheck: false, autocomplete: "off" });
    inp.setAttribute("aria-label", "隧道名称");
    row._edit = true; row.classList.add("ed"); sp.replaceWith(inp); inp.focus(); inp.select();
    let over = false;
    const clear = () => { row.classList.remove("bad"); r2.classList.remove("bad"); if (r2.textContent !== meta) r2.textContent = meta; };
    const close = () => {
      over = true; row._edit = false; row.classList.remove("ed"); clear();
      if (!row.isConnected) return;
      const c = cells(t), m = row.querySelector(".stn-rm"), x = row.querySelector(".stn-rx");
      m.innerHTML = c.m; m._h = c.m; C.KIT.hydrate(m);
      // 右边几颗只是读屏名称里的隧道名变了：就地改，不换按钮（点别处时失焦在按下那一刻，换掉的话这一下点不到那颗按钮上）
      const al = (a, v) => x.querySelector(`[data-a="${a}"]`)?.setAttribute("aria-label", v);
      al("run", `${busy(t) ? "停止" : "启动"}隧道 ${t.name}`); al("log", `查看隧道 ${t.name} 的日志`); al("del", `删除隧道 ${t.name}`); x._h = c.x;
    };
    const why = v => !v ? "请填写隧道名称" : data().tuns.some(x => x !== t && x.name.trim().toLowerCase() === v.toLowerCase()) ? "已存在同名隧道" : "";
    const commit = quiet => {
      const v = inp.value.trim(), w = why(v);
      if (w) { if (!quiet) { row.classList.add("bad"); r2.classList.add("bad"); r2.textContent = w; shake(inp); inp.focus(); } return false; }
      t.name = v; close(); return true;
    };
    const refocus = () => row.querySelector('.stn-rn[data-a="ren"]')?.focus({ preventScroll: true, focusVisible: false });
    inp.addEventListener("keydown", e => {
      if (e.isComposing) return;
      if (e.key === "Enter") { e.preventDefault(); e.stopPropagation(); if (commit(false)) refocus(); }
      else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); refocus(); }
    });
    inp.addEventListener("input", () => { if (row.classList.contains("bad")) clear(); });
    inp.addEventListener("blur", () => { if (!over && !commit(true)) close(); });
  }

  // =====================================================================================================
  // 菜单（同共用件页那张：外圆角 16、细边 1 加内边距 5，项 36 高、圆角 10），挂在 body 上
  // =====================================================================================================
  let menu = null;
  function openMenu(anchor, inner, onPick) {
    if (menu && menu._a === anchor) { closeMenu(); return; }
    closeMenu(true);
    const m = Object.assign(document.createElement("div"), { className: "stn-dm enter" }); m.setAttribute("role", "menu");
    m.innerHTML = inner; C.KIT.hydrate(m); document.body.appendChild(m);
    const r = anchor.getBoundingClientRect(), w = m.offsetWidth, h = m.offsetHeight, up = r.bottom + 4 + h > innerHeight - 8;
    m.classList.toggle("up", up);
    m.style.left = Math.round(Math.min(Math.max(8, r.right - w), innerWidth - w - 8)) + "px";
    m.style.top = Math.round(up ? r.top - 4 - h : r.bottom + 4) + "px";
    anchor.classList.add("open"); anchor.setAttribute("aria-expanded", "true");
    m._a = anchor; menu = m;
    m.addEventListener("click", e => {
      const it = e.target.closest(".stn-it"); if (!it || it.getAttribute("aria-disabled") === "true") return;
      closeMenu(); onPick && onPick(it);
    });
  }
  function closeMenu(now) {
    if (!menu) return; const m = menu; menu = null;
    m._a.classList.remove("open"); m._a.setAttribute("aria-expanded", "false");
    if (now) { m.remove(); return; }
    m.classList.remove("enter"); m.classList.add("leave"); setTimeout(() => m.remove(), 90);
  }
  function bindMenu(t) {
    const items = (C.servers || []).map(s => {
      const taken = data().tuns.find(x => x !== t && x.server === s.id && x.kind === t.kind);
      const why = taken ? `该服务器已绑定${t.kind === "voice" ? "语音" : "游戏"}隧道（每台服务器最多绑定游戏、语音隧道各一条）`
        : t.kind === "voice" && !s.voice ? "该服务器未安装 Simple Voice Chat"
        : t.kind === "game" && t.lp && t.plat !== "custom" && s.port !== t.lp ? W.port(s.port, t.lp) : ""; // 2027-01-02：本地端口从平台的列表里知道了，对不上的先拦下
      return `<div class="stn-it" role="menuitem" data-sid="${esc(s.id)}"${why ? ` aria-disabled="true" title="${esc(why)}"` : ""}>`
        + `<span class="stn-in">${esc(s.name)}</span><span class="stn-ip">${s.port}</span></div>`;
    }).join("");
    return `<div class="stn-mhd">绑定到</div>${items}`;
  }
  const buyMenu = k => BUY[k].map(([t, u]) => `<div class="stn-it" role="menuitem" title="${esc(u)}"><i data-ic="share"></i><span class="stn-in">${esc(t)}</span></div>`).join("");

  // =====================================================================================================
  // 确认框：同共用件页（照 detail-world.css 的 .wd-mask / 联机页的删除确认）；危险的默认落在「取消」，别的落在主键
  // =====================================================================================================
  let mask = null;
  const tglHTML = (t, on, tip) => `<button type="button" class="stn-tg${on ? " on" : ""}" role="switch" aria-checked="${on}"${tip ? ` title="${esc(tip)}"` : ""}><span class="stn-sw"></span>${esc(t)}</button>`;
  function ask({ title, body = "", ok, danger = true, icon = "trash", toggle = null, onOk }) {
    closeAsk(true); closeMenu(true);
    const st = { on: toggle ? toggle.on : false };
    const mk = mask = Object.assign(document.createElement("div"), { className: "stn-mask enter" });
    mk.innerHTML = `<div class="stn-md" role="dialog" aria-modal="true" aria-label="${esc(title)}"><div class="stn-mc">`
      + `<div class="stn-mh${danger ? " wi" : ""}">${danger ? `<span class="stn-mi"><i data-ic="${icon}"></i></span>` : ""}<h3>${esc(title)}</h3></div>`
      + (body ? `<div class="stn-mb">${body}</div>` : "") + (toggle ? `<div>${tglHTML(toggle.text, st.on, toggle.tip)}</div>` : "")
      + `</div><div class="stn-ma"><button type="button" class="stn-mbt${danger ? " fk" : ""}" data-x="no">取消</button>`
      + `<button type="button" class="stn-mbt ${danger ? "dgr" : "pri fk"}" data-x="ok">${esc(ok)}</button></div></div>`;
    C.KIT.hydrate(mk); document.body.appendChild(mk);
    const fk = mk.querySelector(".fk"); fk.focus({ focusVisible: false });
    // 默认落在的那颗画一圈细框（鼠标点开时浏览器不画），一动别的就收（同共用件页）
    mk.addEventListener("pointerdown", e => { if (!e.target.closest(".fk")) fk.classList.remove("fk"); });
    mk.addEventListener("keydown", e => { if (e.key === "Tab") fk.classList.remove("fk"); });
    mk.addEventListener("click", e => {
      if (mask !== mk) return;
      const tg = e.target.closest(".stn-tg");
      if (tg) { st.on = !st.on; tg.classList.toggle("on", st.on); tg.setAttribute("aria-checked", st.on); return; }
      if (e.target.closest("[data-x=ok]")) { closeAsk(); onOk(st.on); return; }
      if (e.target.closest("[data-x=no]") || e.target === mk) closeAsk();
    });
  }
  function closeAsk(now) {
    if (!mask) return; const mk = mask; mask = null;
    if (now) { mk.remove(); return; }
    mk.classList.remove("enter"); mk.classList.add("leave"); setTimeout(() => mk.remove(), 140);
  }

  // =====================================================================================================
  // 右上角的提示（同共用件页、存储位置那页）：带「撤销」的停 20 秒，鼠标停在上面不走
  // =====================================================================================================
  let tbox = null;
  function toast(msg, act) {
    if (!tbox || !tbox.isConnected) { tbox = Object.assign(document.createElement("div"), { id: "stn-toasts" }); tbox.setAttribute("aria-live", "polite"); document.body.appendChild(tbox); }
    const d = document.createElement("div"); d.className = "stn-tst enter";
    d.innerHTML = `<span class="stn-ti"><i data-ic="check"></i></span><span class="stn-tm">${esc(msg)}</span><button type="button" class="stn-tx" data-tx aria-label="关闭提示"><i data-ic="x"></i></button>`
      + `<span class="stn-ta"><button type="button" class="stn-tb" data-ta aria-label="${esc(act.aria)}">${esc(act.label)}</button></span>`;
    C.KIT.hydrate(d); tbox.appendChild(d);
    let left = 20000, timer = 0, since = 0, gone = false;
    const kill = () => { if (gone) return; gone = true; clearTimeout(timer); leaveToast(d); };
    const run = () => { if (gone) return; since = Date.now(); timer = setTimeout(kill, left); };
    d.addEventListener("mouseenter", () => { clearTimeout(timer); left = Math.max(0, left - (Date.now() - since)); });
    d.addEventListener("mouseleave", () => { left = Math.max(left, 4000); run(); });
    d.addEventListener("click", e => {
      if (e.target.closest("[data-tx]")) { kill(); return; }
      if (e.target.closest("[data-ta]")) { act.run(); kill(); }
    });
    run();
    return kill;
  }
  function leaveToast(d) {
    d.classList.remove("enter"); d.classList.add("leave");
    setTimeout(() => {
      const sibs = [...tbox.children].filter(x => x !== d), before = new Map(sibs.map(x => [x, x.getBoundingClientRect().top]));
      d.remove();
      sibs.forEach(x => { const dy = before.get(x) - x.getBoundingClientRect().top; if (Math.abs(dy) > .5) x.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: 320, easing: SLIDE }); });
    }, 140);
  }

  // =====================================================================================================
  // 拦下一步：框标红、晃一下（0.36 秒，−6、5、−3 像素）、光标落过去
  // =====================================================================================================
  function shake(el) {
    if (!el) return;
    el.animate([{ transform: "none" }, { transform: "translateX(-6px)" }, { transform: "translateX(5px)" }, { transform: "translateX(-3px)" }, { transform: "none" }],
      { duration: 360, easing: "ease-out" });
  }

  // =====================================================================================================
  // 动作
  // =====================================================================================================
  // 存自建 frps（那颗「保存」和外壳的「离开前拦」共用）：填错的就地拦下，返回 false；草图里装作等了一下请求，返回 Promise，存好了是 true
  let frpsP = null;
  function saveFrps() {
    const f = data().frps, bk = block("frps"); if (f.saving) return frpsP;
    const host = f.h.trim(), port = f.p.trim(), bad = fBad(f);
    if (bad) { [f.bad, f.msg] = bad; paintFrps(); const w = bk.querySelectorAll(".stn-fr .stn-iw")[bad[0] === "host" ? 0 : 1]; shake(w); w.querySelector("input").focus(); return false; }
    f.bad = ""; f.msg = ""; f.saving = true; paintFrps();
    return frpsP = new Promise(ok => setTimeout(() => {
      f.saving = false; f.host = host; f.port = port; f.h = host; f.p = port; if (f.tk) { f.tokenSet = true; f.tk = ""; } paintFrps(); ok(true);
    }, 450));
  }
  // 放弃自建 frps 没存的改动：三个框换回存过的样子，拦下时标的红和那句话一起收掉
  function discardFrps() {
    if (!D) return; const f = D.frps;
    f.h = f.host; f.p = f.port; f.tk = ""; f.bad = ""; f.msg = ""; paintFrps();
  }
  // 按钮属于哪条隧道：列表里的一行，或者日志那一栏
  const tunOf = b => { const id = b.closest(".stn-row")?.dataset.t || b.closest(".stn-lg")?.dataset.lg; return data().tuns.find(x => x.id === id); };
  function act(a, b) {
    const d = data(), k = b.closest(".stn-ab")?.dataset.acc;
    switch (a) {
      case "auth": { // 草图：不真打开浏览器，等 2.6 秒算授权好了
        const o = d.openfrp; o.st = "wait"; paintPill("openfrp"); paintPh();
        clearTimeout(o.t);
        o.t = setTimeout(() => { if (o.st !== "wait") return; o.st = "on"; o.lost = false; d.sync.openfrp = "load"; paintAcc("openfrp"); pull("openfrp"); }, 2600);
        break;
      }
      case "cancelauth": { const o = d.openfrp; clearTimeout(o.t); o.st = "off"; paintPill("openfrp"); paintPh(); break; }
      case "sign": case "getkey": break; // 草图里不打开外部网页
      case "buy": openMenu(b, buyMenu(k), () => {}); break; // 点了哪一项都只是收起（草图里不打开网页）
      case "disc": {
        const sk = k === "sakura";
        ask({ title: `断开${platIn(k, " ", "")}？`, ok: "断开", icon: "warn",
          body: sk ? "将清除本机保存的樱花穿透访问密钥。已导入 MineDeck 的樱花穿透隧道中仍保存有该密钥，如需彻底清除请删除对应隧道，必要时可前往樱花穿透官网重置访问密钥。"
            : "将清除本机保存的平台凭据，已导入 MineDeck 的隧道不会被删除。",
          onOk: () => { d[k].st = "off"; if (sk) { d.sakura.replacing = false; d.sakura.key = ""; d.sakura.bad = false; } paintAcc(k); syncPaint(); } });
        break;
      }
      case "replace": d.sakura.replacing = true; d.sakura.key = ""; d.sakura.bad = false; paintBody("sakura"); break;
      case "unreplace": d.sakura.replacing = false; d.sakura.key = ""; d.sakura.bad = false; paintBody("sakura"); break;
      case "skconnect": {
        const s = d.sakura; if (s.busy) return;
        if (!s.key.trim()) { s.bad = true; paintSkForm(); const bk = block("sakura"); shake(bk?.querySelector(".stn-iw")); bk?.querySelector(".stn-kin")?.focus(); return; }
        s.busy = true; s.bad = false; paintSkForm();
        clearTimeout(s.t);
        s.t = setTimeout(() => { s.busy = false; s.st = "on"; s.replacing = false; s.key = ""; d.sync.sakura = "load"; paintAcc("sakura"); pull("sakura"); }, 1200);
        break;
      }
      case "fsave": saveFrps(); break;
      case "tclear":
        ask({ title: "清除已保存的认证令牌？", ok: "清除令牌",
          body: "清除后连接自建 frps 将不再携带认证令牌。若 frps 启用了令牌验证，将无法连接，届时可重新填写。",
          onOk: () => { d.frps.tokenSet = false; d.frps.tk = ""; paintFrps(); } });
        break;
      case "copy": {
        if (b.classList.contains("done")) return;
        b.classList.add("done"); b.innerHTML = C.KIT.icon("check");
        setTimeout(() => { b.classList.remove("done"); b.innerHTML = C.KIT.icon("copy"); }, 1200);
        break;
      }
      case "bind": {
        const t = d.tuns.find(x => x.id === b.closest(".stn-row").dataset.t); if (!t) return;
        openMenu(b, bindMenu(t), it => {
          const s = srv(it.dataset.sid); if (!s || !d.tuns.includes(t)) return;
          t.server = s.id; t.on = false; paintRow(t);
          toast(`已绑定到「${s.name}」`, { label: "撤销", aria: `撤销将「${t.name}」绑定到「${s.name}」`, run: () => { if (!d.tuns.includes(t)) return; t.server = ""; t.on = false; paintRow(t); } });
        });
        break;
      }
      case "del": {
        const t = d.tuns.find(x => x.id === b.closest(".stn-row").dataset.t); if (!t || busy(t)) return;
        const v = mate(t), gone = isGone(t); // 一起删的语音隧道；平台上查不到的只删本机记录
        // 平台上那条：自建 frps 没有；那家账户连着才出「同时删除」的开关（默认开），没连上（没连、授权中、凭据读不出来）换成一句说明（作者 11-29 定）
        const onPlat = t.plat !== "custom", conn = onPlat && accOn(t.plat);
        ask({ title: `删除${t.kind === "voice" ? "语音" : "游戏"}隧道「${t.name}」？`, ok: "删除隧道",
          body: [v ? esc(`关联的语音隧道「${v.name}」也将一并删除。`) : "", gone ? esc(W.delGone(t.plat))
            : onPlat && !conn ? esc(`${platIn(t.plat, "", " ")}账户未连接，此次删除仅移除本地的隧道记录；平台上的这条隧道需登录官网自行删除。`) : ""].filter(Boolean).join("<br>"),
          toggle: conn && !gone ? { text: `同时删除${platIn(t.plat)}上的这${v ? "两" : ""}条隧道`, on: true, tip: W.keepTip(t.plat) } : null,
          onOk: both => { // 开关关着：只删本机记录，平台上的留着，挪到下面一组
            const gos = v ? [t, v] : [t], keep = conn && !gone && !both;
            gos.forEach(dropRow);
            if (keep) gos.forEach(x => d.outs.push({ id: "k" + x.id, name: x.pname || x.name, plat: x.plat, pid: x.pid || "203001", node: x.node || "", proto: x.kind === "voice" ? "udp" : "tcp", lp: x.lp || (x.kind === "voice" ? 24454 : srv(x.server)?.port || 25565) }));
            syncPaint();
          } });
        break;
      }
      // 2027-01-02：刷新、重试，平台上的其他隧道的绑定和删除
      case "ovr": pull(k); break;
      case "oretry": if (!d.spin[b.dataset.p]) pull(b.dataset.p); break;
      case "obind": {
        const o = d.outs.find(x => x.id === b.closest(".stn-row").dataset.o); if (!o) return;
        const t = { id: "n" + o.id, name: o.name, pname: o.name, plat: o.plat, pid: o.pid, node: o.node, kind: o.proto === "udp" ? "voice" : "game", server: "", lp: o.lp, on: false,
          addr: o.plat === "sakura" ? "frp-way.natfrp.cloud:41808" : "frp-hk.openfrp.net:30960", last: true };
        openMenu(b, bindMenu(t), it => {
          const s = srv(it.dataset.sid); if (!s || !d.outs.includes(o)) return;
          const at = d.outs.indexOf(o);
          d.outs.splice(at, 1); t.server = s.id; d.tuns.push(t); syncPaint();
          const l = root()?.querySelector(".stn-list"); // 上面那组的最后多出这一行
          if (l && seen(t.plat)) { const w = document.createElement("div"); w.innerHTML = rowHTML(t); C.KIT.hydrate(w); const el = w.firstElementChild; l.insertBefore(el, l.querySelector(".stn-g2")); stamp(l); rise([el], 120); repaintBar(); }
          toast(`已绑定到「${s.name}」`, { label: "撤销", aria: `撤销将「${t.name}」绑定到「${s.name}」`, run: () => { if (!d.tuns.includes(t)) return; d.outs.splice(Math.min(at, d.outs.length), 0, o); dropRow(t); syncPaint(); } });
        });
        break;
      }
      case "odel": {
        const o = d.outs.find(x => x.id === b.closest(".stn-row").dataset.o); if (!o) return;
        ask({ title: W.delOut(o.plat, o.name), body: esc(W.delOutBody), ok: "删除隧道", onOk: () => { d.outs = d.outs.filter(x => x !== o); if (!total()) d.pf = ""; syncPaint(); } });
        break;
      }
      case "run": { const t = tunOf(b); if (t) runTun(t); break; }
      case "log": { const t = tunOf(b); if (t) openLog(t); break; }
      case "back": closeLog(); break;
      case "ren": { const t = tunOf(b); if (t) startRename(t, b); break; }
      case "pf": pickPf(b.dataset.pf); break;
      case "retry": {
        if (d.retrying) return;
        d.retrying = true; const r = root(), list = r?.querySelector(".stn-list"); if (list) { list.innerHTML = listHTML(); C.KIT.hydrate(list); }
        setTimeout(() => {
          d.retrying = false; d.loadErr = false;
          const l = root()?.querySelector(".stn-list"); if (!l) return;
          l.innerHTML = listHTML(); C.KIT.hydrate(l); stamp(l); paintCount(); paintChips(); // 读出来了：筛选片淡进来
          const lb = l.getBoundingClientRect();
          [...l.children].filter(c => c.getBoundingClientRect().top < lb.bottom).forEach((c, i) =>
            c.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" }));
          repaintBar();
        }, 700);
        break;
      }
    }
  }

  // =====================================================================================================
  // 事件（绑在这一页的根上；菜单、确认框、提示挂在 body 上，各自带事件）
  // =====================================================================================================
  function onClick(e) {
    const b = e.target.closest("[data-a]");
    // 灰着的一律不动；只有没粘密钥时的「连接」、自建 frps 填错时的「保存」点了要拦一下（act 里框标红、晃一下），局域网里打开、正在连接或保存时照旧不动
    const keyGate = b && b.dataset.a === "skconnect" && !data().ro && !data().sakura.busy;
    const gate = keyGate || (b && b.dataset.a === "fsave" && fGate());
    if (b) { if (b.getAttribute("aria-disabled") === "true" && !gate) return; act(b.dataset.a, b); return; }
    const iw = e.target.closest(".stn-iw"); if (iw && e.target === iw) { iw.querySelector("input")?.focus(); return; }
    const row = e.target.closest(".stn-row.go"); if (row && row.dataset.href) C.go(row.dataset.href); // 跳到别的页走外壳的 go：有没存的改动先问
  }
  function onInput(e) {
    const d = data(), t = e.target;
    if (t.classList.contains("stn-kin")) { d.sakura.key = t.value; d.sakura.bad = false; paintSkForm(); return; } // 一改红字就收，「连接」跟着灰不灰（11-29）
    const f = t.dataset.f; if (!f) return;
    d.frps[f] = t.value; if (d.frps.bad && (f === "h" && d.frps.bad === "host" || f === "p" && d.frps.bad === "port")) { d.frps.bad = ""; d.frps.msg = ""; }
    paintFrps();
  }
  function onKey(e) {
    if ((e.key === "Enter" || e.key === " ") && e.target.dataset?.a === "ren") { e.preventDefault(); act("ren", e.target); return; } // 名字：键盘也能改
    if (e.key !== "Enter" || e.isComposing) return;
    if (e.target.classList?.contains("stn-kin")) { e.preventDefault(); block("sakura")?.querySelector('[data-a="skconnect"]')?.click(); return; }
    if (e.target.dataset?.f) { e.preventDefault(); const sv = block("frps")?.querySelector('[data-a="fsave"]'); if (sv && (sv.getAttribute("aria-disabled") !== "true" || fGate())) sv.click(); return; } // 回车同点「保存」：填错的照样拦一下
    if (e.target.matches?.(".stn-row.go")) { e.preventDefault(); C.go(e.target.dataset.href); }
  }
  // 点到菜单和它的按钮以外就收起；Esc 收菜单、确认框，都没有时日志开着就返回列表；滚动、改窗口大小也收菜单（菜单是固定在窗口上的）
  document.addEventListener("pointerdown", e => { if (menu && !e.target.closest(".stn-dm") && !menu._a.contains(e.target)) closeMenu(); }, true);
  document.addEventListener("keydown", e => { if (e.key === "Escape") { if (menu) closeMenu(); else if (mask) closeAsk(); else if (D?.lg) closeLog(); } });
  addEventListener("resize", () => closeMenu(true));

  function mount(ctx) {
    C = ctx; const r = root(); if (!r) return;
    r.addEventListener("click", onClick);
    r.addEventListener("input", onInput);
    r.addEventListener("keydown", onKey);
    const w = r.querySelector(".stn-lw");
    stamp(w); C.thinBar(w); placeHl(false);
    w.querySelector(".stn-list").addEventListener("scroll", () => closeMenu(), { passive: true });
  }

  // 离开前拦（kit.js 第 6 条）：只有自建 frps 是要点「保存」的；在局域网里打开时改不了、正在存的那一下，都不算没存
  window.SETTINGS_SECS.tunnels = { html, mount, dirty: () => (D && !D.ro && !D.frps.saving ? fDirtyN(D.frps) : 0), save: saveFrps, discard: discardFrps };
})();
