// 第一次打开：引导和用户协议（11-27 夜里第一稿）。页面结构、草图参数、和程序不一样的地方写在 welcome.html 开头的注释里；样式在 welcome.css（.wl- 前缀）。
// 做法：状态都在 S 里；拨开关、换下载源、点灰着的主键只改变了的那一处（开关的类、主键的 aria-disabled 和悬停、选中块的位置），不重写面板；
// 只有「分两步」换步时整页按向导的换步动画换一遍（往走的方向挪 16 像素淡掉 0.14 秒，新的一步从另一边进来 0.26 秒）。
// 11-29 晚加：同意以后 exe 在不合适的地方（&loc=）时，同一种换法换到搬家那张（S.move）；那张上只动变了的（路径那一格、三步的图标、底下两颗键）。
// 12-06 加：搬家那张后面（或者不用搬的存好以后）再换到「排除项那张」（S.df）；那张上只动变了的（两条开关、状态那一句、底下两颗键）。
(() => {
  const QS = new URLSearchParams(location.search);
  const $ = (s, r = document) => r.querySelector(s), $$ = (s, r = document) => [...r.querySelectorAll(s)];
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  // 改悬停提示：kit.js 悬停时把 title 挪进 data-tip，所以两处都要看、都要清
  const setTip = (el, text) => {
    if ((el.getAttribute("title") ?? el.dataset.tip ?? "") === (text || "")) return;
    if (text) el.title = text; else el.removeAttribute("title");
    delete el.dataset.tip;
  };
  const EASE_IN = "cubic-bezier(.4, 0, 1, 1)", EASE_OUT = "cubic-bezier(.2, .7, .2, 1)", SLIDE = "cubic-bezier(.3, .7, .2, 1)";

  // ---- 协议全文：作者 11-29 给的新版（「用户服务协议与免责声明」），逐字照抄，只排版。原文里的加粗照样加粗（<b>），斜体照样斜体（<i>，那句英文声明）；
  //      作者要「注意并适当处理斜体、加粗、醒目色彩文字提示」：开头「您点击同意或实际使用本软件……全部约束」是同意的后果，用醒目色（.wl-em，提醒色），
  //      别的加粗只加粗。程序里的协议（app.js showOnboarding）和官网上的协议改程序时照这一份换。原来的旧版（719 字，五条）不再用。
  const TERMS = `<p>在下载、安装或使用 MineDeck（以下简称“本软件”）前，请仔细阅读本协议。<b class="wl-em">您点击同意或实际使用本软件，即视为您已充分理解并同意接受本协议的全部约束。</b></p>`
    + `<p>本软件为开源、免费的 Minecraft Java 版服务端部署与管理辅助工具，仅从 Mojang、PaperMC 等公开上游渠道获取服务端程序并在本地配置运行环境。<b>本软件不包含、不托管亦不分发任何游戏客户端，不修改游戏程序本体，亦不提供任何绕过或破解正版验证的功能。</b></p>`
    + `<ol>`
    + `<li><b>非官方声明与主体说明</b>：本软件为独立开源项目，由个人作者发起并由开源社区贡献者共同参与开发与维护；随迹（杭州）信息技术有限公司仅为其提供官网托管、合规备案及相关基础设施支持，不改变本软件的社区开源属性。本项目及上述各方与 Mojang Studios、Microsoft 及网易公司（中国大陆地区《我的世界》运营方）均无任何隶属、合作、赞助或授权关系。<i lang="en">NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT.</i> “Minecraft”及相关商标归其各自权利人所有。</li>`
    + `<li><b>第三方协议遵守</b>：使用本软件搭建与运行服务端，您须严格遵守 <b>Minecraft 最终用户许可协议（EULA）</b>、Microsoft 服务协议及上游服务端项目的相关条款。本软件仅适配国际 Java 版服务端架构，与中国版《我的世界》账号体系互不相通；如涉及中国版相关服务，请另行遵守网易用户协议。</li>`
    + `<li><b>正版合规与参数配置</b>：本项目强烈建议您使用正版授权账号并开启正版验证。本软件仅提供对服务端原生配置文件的标准参数管理接口，不对任何规避验证的行为提供支持或引导；是否调整离线模式等配置由您自行决定并独立承担全部法律与安全后果。</li>`
    + `<li><b>第三方服务与对外运营责任</b>：本软件不对其引导下载或接入的第三方服务端核心、运行环境及内网穿透工具的可用性、合法性与安全性作任何担保。当您通过公网映射或内网穿透向他人开放服务器时，您即作为该服务器的实际运营者，须独立遵守所在地法律法规（含网络安全、数据合规及未成年人保护相关规定），并对服务器内容与运营行为承担全部责任。</li>`
    + `<li><b>开源许可与责任限制</b>：本软件源代码遵循 <b>GNU AGPL-3.0</b> 协议按“现状（AS IS）”提供，不附带任何明示或默示担保；本协议不构成对 AGPL-3.0 所赋予源代码权利的额外限制。在法律允许的最大范围内，因使用或无法使用本软件引发的任何数据丢失、账号异常、设备故障或其他直接/间接损失，项目作者、全体社区贡献者及随迹（杭州）信息技术有限公司均不承担赔偿责任。</li>`
    + `</ol>`;
  // 同意那句（原文，链接照程序指向 aka.ms/MinecraftEULA；草图里点了不打开网页）
  const AGREE = `我已阅读并同意上述《用户服务协议与免责声明》及 <a href="https://aka.ms/MinecraftEULA" target="_blank" rel="noopener noreferrer" title="在浏览器里打开 aka.ms/MinecraftEULA">Minecraft EULA</a>`;
  // 下载源（作者 11-29 定）：这里选的一项同时应用到全部下载——「设置 → 下载与网络」的三条线路一起设：服务端核心与 Java、模组与插件取同一项，
  // 软件更新按「自动 → 自动、仅国内镜像 → 仅官网、仅官方源 → 仅 GitHub」对上。之后在设置里可以分开调。三段的字同设置页，说明改成管全部下载的说法
  // 12-05（下载整改第二批）：「自动」真的测速了，说法同「设置 → 下载与网络」三条线路的「自动」，末尾同一句测速说明
  const OPTS = [
    { v: "auto", t: "自动（推荐）", d: "下载服务端核心、模组与软件更新前测试国内镜像与官方源的速度，优先使用较快的线路，下载中速度持续过慢时自动切换；依赖库、版本列表与 Java 优先使用国内镜像。\n测速与下载一样直接连接各下载站，结果仅保存在本机内存中，MineDeck 不收集、不上传任何结果。" },
    { v: "mirror", t: "仅国内镜像", d: "仅使用国内镜像（BMCLAPI、清华镜像、MCIM、MineDeck 官网下载站）；Paper、Purpur、Leaves、Mohist 无国内镜像，仍从官方下载" },
    { v: "official", t: "仅官方源", d: "仅使用官方源（Mojang、Forge、Adoptium、Modrinth、GitHub 等），海外网络适用" },
  ];
  const SRC_TIP = "下载服务端核心、Java、模组与插件以及 MineDeck 更新时使用的线路，此处的选择同时应用于全部下载。\n之后可在「设置 → 下载与网络」中分别调整。";
  // ---- 程序放在不合适的地方时（11-29 晚加，&loc=）：exe 在哪、那里叫什么、为什么建议搬（页面上一句，悬停里长的）。用户名 steve 是编的 ----
  const LOCS = {
    desktop: { dir: "C:\\Users\\steve\\Desktop", why: "桌面上的文件容易在整理时被移走或误删",
      tip: "桌面上会直接多出这几个文件夹，整理桌面时容易被一并移走或删除。" },
    downloads: { dir: "C:\\Users\\steve\\Downloads\\MineDeck-3.3.0", why: "「下载」文件夹常被定期清理",
      tip: "Windows 的存储感知和各类清理软件常会清空「下载」文件夹，服务器与备份可能被一并删除。" },
    documents: { dir: "C:\\Users\\steve\\Documents", why: "「文档」文件夹易与其他文件混放",
      tip: "「文档」文件夹常被同步或整体备份，体积较大的服务器文件会一并占用空间，也容易与其他文件混在一起。" },
    root: { dir: "E:\\", why: "盘根目录下的文件易与其他文件混放",
      tip: "盘根目录下会直接多出这几个文件夹，容易与其他程序的文件混在一起。" },
    temp: { dir: "C:\\Users\\steve\\AppData\\Local\\Temp\\Temp1_MineDeck.zip", why: "正从压缩包中直接运行，关闭后文件可能被删除",
      tip: "从压缩包中直接双击打开时，程序运行在解压软件的临时文件夹中，关闭后该文件夹可能被删除，服务器与备份会一起丢失。" },
    onedrive: { dir: "C:\\Users\\steve\\OneDrive\\文档", why: "此文件夹由 OneDrive 同步，服务器文件会被持续上传",
      tip: "OneDrive 会持续上传服务器存档与备份，占用网络和云空间；服务器运行时文件不断变化，也容易产生同步冲突。" },
  };
  const LOC_TIP = "MineDeck 会在程序所在的文件夹中建立 servers、backups、runtimes、cache 等文件夹，服务器存档、备份与 Java 都保存在其中，体积较大且需要长期保留。";
  // 搬到哪：默认 D 盘的 MineDeck；D 盘没有、不是本机硬盘、空间不够时改成 C 盘，旁边一句为什么（&dd=none|usb|low）。「空间不够」草图按剩余少于 10 GB 算（子代理定的数）
  const DEST_D = "D:\\MineDeck", DEST_C = "C:\\MineDeck";
  const DDS = {
    none: { t: "未找到 D 盘，默认放在 C 盘", tip: "这台电脑没有 D 盘，默认放在 C 盘的 MineDeck 文件夹，可点「更改位置…」选择其他位置。" },
    usb: { t: "D 盘不是本机硬盘，默认放在 C 盘", tip: "D 盘是 U 盘、移动硬盘或网络位置，拔出或断开后服务器将无法使用，因此默认放在 C 盘。" },
    low: { t: "D 盘空间不足，默认放在 C 盘", tip: "D 盘剩余 6.4 GB，少于 10 GB，因此默认放在 C 盘。" }, // 6.4 GB 是编的
  };
  const PICKS = ["E:\\Games\\MineDeck", "C:\\Games\\MineDeck"]; // 草图里「更改位置…」装作选了这两个文件夹（轮着来），选的是 E:\Games，在里面建 MineDeck
  const MV = {
    head: "建议将 MineDeck 移至专门的文件夹",
    from: "当前位置", to: "移动到", pick: "更改位置…",
    pickTip: "选择其他文件夹，将在其中新建 MineDeck 文件夹",
    destTip: d => `MineDeck.exe 将复制到 ${d}（文件夹不存在时自动新建）`,
    steps: [["copy", "复制程序"], ["link", "在桌面创建快捷方式"], ["open", "从新位置重新打开"]],
    stepsTip: "原位置的 MineDeck.exe 将在新位置打开后删除。\n第一次从新位置打开时，Windows 可能再次提示该文件来自网络，这是系统的正常保护，确认运行即可。",
    go: "移动并重新打开", stay: "留在这里",
    stayTip: "MineDeck 保留在当前位置，服务器与备份将建在此文件夹中",
    reopen: "正在从新位置重新打开…",
  };
  const loc = () => LOCS[S.loc] || null;
  // 没给 loc 时当作已经在 C:\MineDeck（位置合适）；12-06：搬完从新位置重新打开以后（&df=reopen）在搬去的地方
  const exeDir = () => (S.dfMode === "reopen" ? dest() : loc() ? loc().dir : "C:\\MineDeck");
  const withSep = d => (/\\$/.test(d) ? d : d + "\\");
  // 路径拆成「上级（淡、放不下先省）+ 最后一级」，同「设置 → 存储位置」的路径框
  const parts = p => { const m = /^(.*\\)([^\\]+)\\?$/.exec(p); return m ? [m[1], m[2]] : ["", p]; };
  const pathHTML = p => { const [hd, tl] = parts(p); return `<span class="hd">${esc(hd)}</span><span class="tl">${esc(tl)}</span>`; };
  // 存放位置：示例路径放在 C 盘（「设置 → 存储位置」草图用的是 D:\MineDeck，可那句说明说「想放到 D 盘……」，放 D 盘读着别扭）；
  // 说明是程序原话，「左下角软件」那个位置已经没有了，改指底部导航。11-29 晚：服务器建在程序旁边，给了 loc 时跟着 exe 所在的文件夹走
  const PATH = () => ({ hd: withSep(exeDir()), tl: "servers" });
  const PATH_TIP = "每台服务器独立占用一个子文件夹。如需存放至 D 盘等大容量分区，可在底部导航「设置 → 存储位置」中更改。";
  // 保存失败时「详情」里的原文：编的（程序里是后端写 config.json 时报的错）；写在 exe 旁边
  const RAW = () => `open ${withSep(exeDir())}config.json: Access is denied.`;
  // ---- config.json 读不出来（12-06 加，&cfgbroken=1|nokeep）：程序照默认设置运行（所以没同意过协议、又出了这一页），原文件另存在旁边。
  //      在「下载源 ｜ 服务器存放文件夹」那两格下面一行说一句（同搬家那张框下那行：警告图标、提醒色、一行），怎么用回原来的设置、备份份数进悬停。
  //      首页提示胶囊浮层里那一条用的是同样的两段字（home.html 的 CFGB）。另存成的文件名是编的（程序里是「config.json.broken-年月日-时分秒」）
  const CFGB = {
    head: `<span class="mono">config.json</span> 无法读取，本次按默认设置运行`,
    kept: { s: `原设置已另存为 <span class="mono">config.json.broken-20261206-153012</span>`,
      tip: "如需用回原设置，请先关闭 MineDeck，将另存的文件修正后重命名为 config.json。在此之前，接管的服务器和其他存放位置中的服务器不会显示。\n"
        + "按默认设置运行期间，备份保留份数为默认值（手动 10 份、定时 24 份），下次备份时将删除超出的旧备份。" },
    nokeep: { s: "原文件未能另存，下次保存设置时将被覆盖",
      tip: "如需保留原设置，请先关闭 MineDeck，自行复制一份 config.json。\n"
        + "按默认设置运行期间，备份保留份数为默认值（手动 10 份、定时 24 份），下次备份时将删除超出的旧备份。" },
  };
  // ---- 排除项那张（12-06 加，作者要的；什么时候出、程序那边要做的写在 welcome.html 开头）。字能照「设置 → 存储位置」排除项那一行（settings-storage.js）的都照抄：
  //      主键的悬停、状态那一句（未加入 / 等待系统确认… / 已加入 · 时间 / 没加成的几种）、说明里的句子。新写的：标题、两条开关的字、「跳过」、「；可稍后在……中加入」
  const DF = {
    head: "建议将 MineDeck 加入 Windows 安全中心排除项",
    exe: "将 MineDeck.exe 加入排除项",
    exeTip: "仅排除 MineDeck.exe 这一个文件；MineDeck 下载的服务端核心、模组与整合包仍照常扫描。",
    frp: "使用 OpenFrp 或樱花穿透开设隧道",
    frpTip: "frp 等内网穿透程序常被误报为风险软件，frpc 在下载、解压或运行时可能被 Windows 安全中心隔离。OpenFrp、樱花穿透与自建 frps 均通过 frpc 连接。\n"
      + "开启后将新建右侧两个空的 frpc 文件夹，并将其加入排除项（含其中的子文件夹与文件）。",
    frpPaths: b => `${b}runtimes\\frpc（frpc 程序）\n${b}cache\\frpc（frpc 下载缓存）`,
    // 状态那条最右的说明图标：设置那一行名字悬停里的句子（「以下三处」改成「选中的位置」，这里加几处不一定），加一句以后去哪里改
    tip: "加入后，Windows 安全中心将不再扫描选中的位置，服务器、核心、模组与整合包仍照常扫描。此操作需要管理员权限，会弹出 Windows PowerShell 确认窗口。"
      + "如果安装了其他杀毒软件，需在该软件中单独设置。\n之后可在「设置 → 存储位置」中加入或撤销。",
    go: "加入排除项", goTip: "以管理员身份加入（将弹出系统确认窗口）",
    start: "开始使用",
    skip: "跳过",
    idle: "未加入", wait: "等待系统确认…", ok: at => `已加入 · ${at}`,
    later: "可稍后在「设置 → 存储位置」中加入",
    // 没加成的几种（同设置那一行 RESULT 的「加入」那一半）：框里那句、是不是提醒色、悬停（Go 给的那句 msg，有原文的接在后面；原文是编的）
    res: {
      cancelled: { line: "未加入：在系统确认窗口中选择了「否」", warn: false, tip: "" },
      unavailable: { line: "加入失败：Windows 安全中心未运行", warn: true,
        tip: "Windows 安全中心未在进行实时防护（可能安装了其他杀毒软件，或已被关闭），加入后不会生效。使用其他杀毒软件时，可在该软件中将上述位置设为信任。" },
      failed: { line: "加入失败", warn: true,
        tip: "等待两分钟仍未完成，PowerShell 可能仍在运行，请稍后再试\n\n没拿到结果：等了两分钟，提权的 PowerShell 还没结束（没有结束它，可能还在跑）" },
    },
  };
  // &dfx= 直接停在排除项那张、一打开就是哪种结尾（no、off、fail 再点「加入排除项」还是同样的结果）
  const DFX = { wait: "wait", ok: "ok", no: "cancelled", off: "unavailable", fail: "failed" };
  const P2 = n => String(n).padStart(2, "0");
  const fmtAt = d => `${d.getFullYear()}-${P2(d.getMonth() + 1)}-${P2(d.getDate())} ${P2(d.getHours())}:${P2(d.getMinutes())}`;

  // ---- 状态 ----
  const S = {
    flow: QS.get("flow") === "steps" ? "steps" : "one",
    old: QS.get("user") === "old",
    agree: QS.get("agree") === "1",
    src: OPTS.some(o => o.v === QS.get("src")) ? QS.get("src") : "auto",
    fail: QS.get("save") === "fail",
    step: 0, saving: false, leaving: false,
    // 11-29 晚加：exe 在不合适的地方（&loc=）时，同意以后多一张「建议将 MineDeck 移至专门的文件夹」（move）；老用户（文件夹里已经有配置）不出
    loc: LOCS[QS.get("loc")] ? QS.get("loc") : "",
    dd: DDS[QS.get("dd")] ? QS.get("dd") : "",
    move: false, moving: false, pick: -1,
    // 12-06 加：config.json 读不出来（kept 另存了，nokeep 没能另存）
    cfg: QS.get("cfgbroken") === "nokeep" ? "nokeep" : QS.get("cfgbroken") ? "kept" : "",
    // 12-06 加：排除项那张（df）。dfMode：none 不出（非窗口版、Mac 版、已经加过）；reopen 搬完从新位置重新打开以后，直接停在这一张。
    // dfOld：老用户也出（要作者定，默认不出，同搬家那张）。exe、frp：两条开关；dfState：空（还没点）、wait、ok，或者没加成的那种（DF.res 的键）
    dfMode: ["none", "reopen"].includes(QS.get("df")) ? QS.get("df") : "",
    dfOld: QS.get("dfold") === "1",
    dfx: DFX[QS.get("dfx")] ? QS.get("dfx") : "",
    df: false, exe: QS.get("exe") !== "0", frp: QS.get("frp") === "1", dfState: "", dfAt: "",
  };
  const wantMove = () => !!S.loc && !S.old;
  const dest = () => (S.pick >= 0 ? PICKS[S.pick] : S.dd ? DEST_C : DEST_D);
  const wantDf = () => S.dfMode !== "none" && (!S.old || S.dfOld);
  // 搬完重新打开的（草图从搬家那张带过来搬到了哪：&pick=）、给了 &dfx= 的，一打开就停在排除项那张
  if (S.dfMode === "reopen" && /^[01]$/.test(QS.get("pick") || "")) S.pick = +QS.get("pick");
  if (S.dfMode === "reopen" || S.dfx) { S.df = true; S.dfState = S.dfx ? DFX[S.dfx] : ""; if (S.dfState === "ok") S.dfAt = fmtAt(new Date()); }
  const dfLocked = () => S.dfState === "wait" || S.dfState === "ok"; // 等系统确认时、加好以后两条开关拨不动
  const dfNone = () => !S.exe && !S.frp; // 两条都关：主键「开始使用」，「跳过」沉下去
  // 有哪几步：老用户只补协议；新用户一页放完（all），或者分两步（协议 terms → 下载源和存放位置 setup）。搬家那张不算一步（不出小点），走完最后一步才出
  const STEPS = () => (S.old ? ["terms"] : S.flow === "steps" ? ["terms", "setup"] : ["all"]);
  if (QS.get("step") === "2" && STEPS().length > 1) { S.step = 1; S.agree = true; }
  // 排除项那张（df）同搬家那张，不算一步、不出小点
  const kind = () => (S.df ? "df" : S.move ? "move" : STEPS()[S.step]);
  const isLast = () => S.step === STEPS().length - 1;
  const needAgree = () => (kind() === "all" || kind() === "terms") && !S.agree;

  // ---- 画 ----
  const headHTML = k => k === "setup" || k === "move" || k === "df"
    ? `<div class="wl-head"><h1 class="wl-q">${k === "move" ? esc(MV.head) : k === "df" ? esc(DF.head) : "确认下载源与存储位置"}</h1></div>`
    : `<div class="wl-head"><img class="wl-logo" src="../../internal/web/ui/img/logo-16.png" alt=""><div class="wl-ht"><h1>欢迎使用 MineDeck</h1><p>Minecraft 开服工具</p></div></div>`;
  // 搬家那张（11-29 晚加）：一栏里「当前位置 → 移动到」左右两格（字 18 + 6 + 框 40，下面一行小字：左边为什么建议搬，黄；右边为什么默认放 C 盘，淡），
  // 下面一条（同同意条，52 高）是移动的三步，平时是淡的预告，点了「移动并重新打开」一步一步亮起来；最右一颗说明图标，悬停说旧文件怎么办、Windows 会不会再提示
  const stepIc = st => `<span class="wl-sti" data-s="${st}">${st === "on" ? KIT.icon("spinner", "wl-spin") : st === "ok" ? KIT.icon("check") : ""}</span>`;
  function moveHTML() {
    const L = loc(), d = dest(), dd = S.pick < 0 && S.dd ? DDS[S.dd] : null;
    return `<div class="wl-col wl-mvc">`
      + `<div class="wl-lb"><span>${MV.from}</span></div><i></i><div class="wl-lb"><span>${MV.to}</span></div>`
      + `<div class="wl-pb" title="${esc(withSep(L.dir) + "MineDeck.exe")}"><i data-ic="folder"></i><span class="wl-pt">${pathHTML(L.dir)}</span></div>`
      + `<span class="wl-arr"><i data-ic="arrowRight"></i></span>`
      + `<div class="wl-pb wl-dst" title="${esc(MV.destTip(d))}"><i data-ic="folder"></i><span class="wl-pt" id="wl-dpt">${pathHTML(d)}</span>`
      + `<button type="button" class="wl-chg" data-a="pick" title="${esc(MV.pickTip)}">${MV.pick}</button></div>`
      + `<div class="wl-nt warn" title="${esc(LOC_TIP + "\n" + L.tip)}"><i data-ic="warn"></i><span>${esc(L.why)}</span></div><i></i>`
      + `<div class="wl-nt" id="wl-dd"${dd ? ` title="${esc(dd.tip)}"` : ""}>${dd ? `${KIT.icon("info")}<span>${esc(dd.t)}</span>` : ""}</div>`
      + `</div>`
      + `<div class="wl-steps" role="list" aria-label="移动步骤" aria-live="polite">`
      + MV.steps.map(([k, t], i) => `${i ? KIT.icon("chevronRight", "wl-sep") : ""}<span class="wl-st" role="listitem" data-k="${k}">${stepIc("")}<span>${t}</span></span>`).join("")
      + `<span class="wl-sp"></span><span class="wl-sinfo" title="${esc(MV.stepsTip)}"><i data-ic="info"></i></span></div>`;
  }
  // 排除项那张（12-06 加）：上面两条开关（同同意那条：52 高、圆角 18、开关在字的左边；类名用 wl-tg，不用 wl-agree，免得被同意的那套点击接走），
  // 右边淡的等宽字是要加的东西（exe 的完整路径；frpc 的两个文件夹，相对程序数据文件夹，完整路径在悬停）；
  // 下面一条是状态（同搬家那张的三步那条），锁图标加一句（同「设置 → 存储位置」排除项那一行的框），最右一颗说明图标
  const dfBase = () => withSep(exeDir());
  const tgHTML = (k, label, tip, right, rtip) => `<div class="wl-tg${S[k] ? " on" : ""}" role="switch" tabindex="0" aria-checked="${S[k]}" aria-disabled="${dfLocked()}" data-df="${k}">`
    + `<span class="wl-sw"></span><span class="wl-at" title="${esc(tip)}">${esc(label)}</span><span class="wl-dp" title="${esc(rtip)}">${right}</span></div>`;
  function dfView() {
    if (S.dfState === "wait") return { line: DF.wait, warn: false, tip: "", later: false };
    if (S.dfState === "ok") return { line: DF.ok(S.dfAt), warn: false, tip: "", later: false };
    const R = DF.res[S.dfState];
    return R ? { ...R, later: true } : { line: DF.idle, warn: false, tip: "", later: false };
  }
  // 没加成时后面接一句以后去哪里加（淡字）；原因、原文在前面那句的悬停
  const dfLineHTML = v => `<span class="wl-dfl${v.warn ? " warn" : ""}"${v.tip ? ` title="${esc(v.tip)}"` : ""}>${esc(v.line)}</span>`
    + (v.later ? `<span class="wl-dfm">；${esc(DF.later)}</span>` : "");
  function dfHTML() {
    const b = dfBase();
    return tgHTML("exe", DF.exe, DF.exeTip, pathHTML(b + "MineDeck.exe"), b + "MineDeck.exe")
      + tgHTML("frp", DF.frp, DF.frpTip, `<span>runtimes\\frpc</span><i>、</i><span>cache\\frpc</span>`, DF.frpPaths(b))
      + `<div class="wl-steps wl-dfs" role="status" aria-live="polite"><i data-ic="lock" class="wl-dfi"></i><span class="wl-dft" data-s="${S.dfState}">${dfLineHTML(dfView())}</span>`
      + `<span class="wl-sp"></span><span class="wl-sinfo" title="${esc(DF.tip)}"><i data-ic="info"></i></span></div>`;
  }
  const termsHTML = () => `<div class="wl-col wl-terms"><h2 class="wl-h">用户服务协议与免责声明</h2>`
    + `<div class="wl-lw"><div class="list wl-tx" tabindex="0" aria-label="用户服务协议与免责声明">${TERMS}</div><i class="thumb"></i></div></div>`;
  const segHTML = () => `<div class="wl-seg" role="radiogroup" aria-label="下载源"><span class="wl-sgl"></span>${OPTS.map(o =>
    `<button type="button" role="radio" data-src="${o.v}" aria-checked="${S.src === o.v}" class="${S.src === o.v ? "on" : ""}" title="${esc(o.d)}">${esc(o.t)}</button>`).join("")}</div>`;
  const fieldsHTML = () => `<div class="wl-col wl-fields">`
    + `<div class="wl-f"><div class="wl-lb"><span title="${esc(SRC_TIP)}">下载源</span></div>${segHTML()}</div>`
    + `<div class="wl-f" title="${esc(PATH_TIP)}"><div class="wl-lb"><span>服务器存放文件夹</span></div>`
    + `<div class="wl-pb"><i data-ic="folder"></i><span class="wl-pt"><span class="hd">${esc(PATH().hd)}</span><span class="tl">${esc(PATH().tl)}</span></span></div></div>`
    + (S.cfg ? `<div class="wl-nt warn wl-cfg" title="${esc(CFGB[S.cfg].tip)}"><i data-ic="warn"></i><span>${CFGB.head}；${CFGB[S.cfg].s}</span></div>` : "")
    + `</div>`;
  const agreeHTML = () => `<div class="wl-agree${S.agree ? " on" : ""}" role="switch" tabindex="0" aria-checked="${S.agree}">`
    + `<span class="wl-sw"></span><span class="wl-at">${AGREE}</span><span class="wl-msg">请先同意上述协议</span></div>`;
  function pageHTML() {
    const k = kind();
    const body = k === "df" ? dfHTML() : k === "move" ? moveHTML() : k === "all" ? termsHTML() + fieldsHTML() + agreeHTML() : k === "terms" ? termsHTML() + agreeHTML() : fieldsHTML();
    const label = k === "df" ? DF.head : k === "move" ? MV.head : k === "setup" ? "下载源与存储位置" : "用户服务协议与免责声明";
    const cls = k === "setup" || k === "move" || k === "df" ? " fit" : "";
    return headHTML(k) + `<section class="wl-pnl${cls}${k === "move" ? " wl-mv" : ""}${k === "df" ? " wl-df" + (dfLocked() ? " lock" : "") : ""}" aria-label="${esc(label)}">${body}</section>`;
  }
  function mountPage() {
    const p = $("#wl-page");
    p.innerHTML = pageHTML(); KIT.hydrate(p);
    p.classList.toggle("mv", kind() === "move" || kind() === "df"); // 内容少的两张（搬家、排除项）整页竖着居中
    placeSeg(false);
    const lw = $(".wl-lw", p); if (lw) thinBar(lw);
  }

  // 分段的选中块：滑到选中的那一段（animate 为 false 时直接放过去）
  function placeSeg(animate) {
    const hl = $(".wl-sgl"), on = $(".wl-seg button.on"); if (!hl || !on) return;
    if (!animate) hl.style.transition = "none";
    hl.style.transform = `translateX(${on.offsetLeft}px)`; hl.style.width = on.offsetWidth + "px";
    if (!animate) { void hl.offsetWidth; hl.style.transition = ""; }
  }

  // 细滚动条（同设置外壳的 thinBar）：系统的藏掉，右边 4 像素的细条，移上去或在滚时才出来、能拖；上下还有没露出来的那一头淡出 28
  function thinBar(w) {
    const l = w.querySelector(".list"), t = w.querySelector(".thumb");
    const paint = () => {
      const ch = l.clientHeight, sh = l.scrollHeight, st = l.scrollTop;
      w.classList.toggle("fits", sh <= ch + 1); w.classList.toggle("can-up", st > 2); w.classList.toggle("can-down", st + ch < sh - 2);
      const h = Math.max(28, ch * ch / sh);
      t.style.height = h + "px"; t.style.top = (sh > ch ? st / (sh - ch) * (ch - h) : 0) + "px";
    };
    if (w._paint) { w._paint(); return; }
    w._paint = paint;
    let idle = 0;
    l.addEventListener("scroll", () => { paint(); w.classList.add("scrolling"); clearTimeout(idle); idle = setTimeout(() => w.classList.remove("scrolling"), 700); }, { passive: true });
    t.addEventListener("pointerdown", e => {
      e.preventDefault(); t.setPointerCapture(e.pointerId); t.classList.add("drag");
      const y0 = e.clientY, s0 = l.scrollTop, ratio = (l.scrollHeight - l.clientHeight) / (l.clientHeight - t.offsetHeight);
      const move = ev => { l.scrollTop = s0 + (ev.clientY - y0) * ratio; };
      const up = () => { t.classList.remove("drag"); t.removeEventListener("pointermove", move); t.removeEventListener("pointerup", up); };
      t.addEventListener("pointermove", move); t.addEventListener("pointerup", up);
    });
    paint();
  }

  // ---- 按整像素走的补间（同向导：小点、主键变宽，收尾不抖） ----
  function bezier(x1, y1, x2, y2) {
    const cx = 3 * x1, bx = 3 * (x2 - x1) - cx, ax = 1 - cx - bx, cy = 3 * y1, by = 3 * (y2 - y1) - cy, ay = 1 - cy - by;
    const X = t => ((ax * t + bx) * t + cx) * t, Y = t => ((ay * t + by) * t + cy) * t, dX = t => (3 * ax * t + 2 * bx) * t + cx;
    return x => { let t = x; for (let i = 0; i < 8; i++) { const d = dX(t); if (Math.abs(d) < 1e-6) break; t -= (X(t) - x) / d; } return Y(Math.min(1, Math.max(0, t))); };
  }
  const E_SLIDE = bezier(.3, .7, .2, 1);
  const tweens = {};
  function tweenPx(key, dur, ease, frame, done) {
    const id = tweens[key] = (tweens[key] || 0) + 1, t0 = performance.now();
    const tick = now => { if (tweens[key] !== id) return; const p = Math.min(1, (now - t0) / dur); frame(ease(p)); if (p < 1) requestAnimationFrame(tick); else done?.(); };
    requestAnimationFrame(tick);
  }

  // ---- 底下的按钮 ----
  // 主键的字：一页放完和老用户「同意并开始使用」（程序原话）；分两步时第一步「下一步」、第二步「开始使用」（同意已经在第一步拨过了）
  // 11-29 晚加：搬家那张上是「移动并重新打开」（同一颗键，宽度跟着字按整像素变）
  // 12-06 加：排除项那张上是「加入排除项」；两条都关、或者已经加好了是「开始使用」（进首页）
  const NEXT = () => S.df ? (S.dfState === "ok" || dfNone() ? { k: "dfgo", html: esc(DF.start) } : { k: "df", html: esc(DF.go) })
    : S.move ? { k: "move", html: esc(MV.go) } : !isLast() ? { k: "next", html: `下一步<i data-ic="chevronRight"></i>`, arrow: true }
    : S.flow === "steps" && !S.old ? { k: "go", html: "开始使用" } : { k: "agree", html: "同意并开始使用" };
  // 字换了时（下一步 ↔ 开始使用）按钮宽度按整像素平滑变，旧字 0.09 秒淡掉、新字淡进来（同向导「下一步」变「创建服务器」）
  let navTok = 0;
  function navLabel() {
    const b = $("#wl-next"), n = NEXT();
    if (b.dataset.label === n.k) return;
    const first = !b.dataset.label, tok = ++navTok;
    b.dataset.label = n.k;
    const swap = () => {
      if (tok !== navTok) return;
      const w0 = b.offsetWidth;
      b.style.width = ""; b.classList.toggle("arrow", !!n.arrow); b.innerHTML = `<span class="lbl">${n.html}</span>`; KIT.hydrate(b);
      if (first) return;
      const w1 = b.offsetWidth;
      b.querySelector(".lbl").animate([{ opacity: 0 }, { opacity: 1 }], { duration: 220, delay: 60, easing: EASE_OUT, fill: "backwards" });
      if (w0 === w1) return;
      b.style.width = w0 + "px";
      tweenPx("nextw", 320, E_SLIDE, e => { b.style.width = Math.round(w0 + (w1 - w0) * e) + "px"; }, () => { if (tok === navTok) b.style.width = ""; });
    };
    const old = b.querySelector(".lbl");
    if (first || !old) return swap();
    old.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 90, easing: EASE_IN, fill: "forwards" }).onfinish = swap;
  }
  // 主键灰不灰、悬停说什么：只改这两样
  function paintNext() {
    const b = $("#wl-next"), off = needAgree();
    if (b.getAttribute("aria-disabled") !== String(off)) b.setAttribute("aria-disabled", off);
    setTip(b, off ? "请先同意《用户服务协议与免责声明》及 Minecraft EULA" : S.df && NEXT().k === "df" && !dfLocked() ? DF.goTip : "");
    navLabel();
  }
  function paintNav() {
    $("#wl-back").classList.toggle("off", S.step === 0 || S.move || S.df); // 「上一步」只在分两步的第二步有，从下面浮上来
    $("#wl-quit").classList.toggle("off", S.step !== 0 || S.move || S.df); // 「不同意并退出」只在要同意的那一步有（同一个位置）
    $("#wl-stay").classList.toggle("off", !S.move || S.moving); // 「留在这里」只在搬家那张有（同一个位置）；开始移动以后沉下去
    // 「跳过」只在排除项那张有（同一个位置）；等系统确认时、加好以后、两条都关时（主键已经是「开始使用」）沉下去
    $("#wl-skip").classList.toggle("off", !S.df || dfLocked() || dfNone());
    $("#wl-dots").classList.toggle("off", S.move || S.df); // 搬家、排除项那张不算一步，小点淡掉（只有分两步才有小点）
    paintNext();
  }
  function initDots() {
    const n = STEPS().length;
    $("#wl-dots").innerHTML = n > 1 ? Array.from({ length: n }, (_, i) => `<i class="${i === S.step ? "on" : ""}"></i>`).join("") : "";
  }
  // 换步时小点：宽的那个 22 → 8、下一个 8 → 22，按整像素走（同向导）
  function stepDots() {
    const live = $$("#wl-dots i"), from = live.find(x => x.classList.contains("on")), to = live[S.step];
    live.forEach((x, i) => x.classList.toggle("on", i === S.step));
    if (!from || !to || from === to) { live.forEach(x => { x.style.width = ""; }); return; }
    const a = parseFloat(from.style.width) || 22, b = parseFloat(to.style.width) || 8;
    tweenPx("dots", 320, E_SLIDE, e => {
      to.style.width = (b + Math.round((22 - b) * e)) + "px"; from.style.width = (a - Math.round((a - 8) * e)) + "px";
    }, () => live.forEach(x => { x.style.width = ""; }));
  }

  // ---- 换步（只有分两步有）：同向导 goStep ----
  let stepping = false;
  function goStep(n) {
    if (stepping || n === S.step || n < 0 || n >= STEPS().length) return;
    const dir = n > S.step ? 1 : -1;
    S.step = n;
    swapPage(dir); stepDots();
  }
  // 整页换一遍（同向导换步）：往走的方向挪 16 像素淡掉（0.14 秒），新的从另一边进来（0.26 秒）；底下的按钮同时换（paintNav）
  function swapPage(dir) {
    stepping = true;
    const p = $("#wl-page");
    paintNav();
    const out = p.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: `translateX(${-16 * dir}px)` }], { duration: 140, easing: EASE_IN, fill: "forwards" });
    out.onfinish = () => {
      mountPage(); out.cancel();
      p.animate([{ opacity: 0, transform: `translateX(${16 * dir}px)` }, { opacity: 1, transform: "none" }], { duration: 260, easing: EASE_OUT }).onfinish = () => { stepping = false; };
    };
  }

  // ---- 搬家（11-29 晚加）：同意以后、exe 在不合适的地方时出这一张；程序那边要做的写在 welcome.html 开头 ----
  // 进来：同换步往前走一步（主键「同意并开始使用」换字成「移动并重新打开」，左下「不同意并退出」沉下去、「留在这里」浮上来）
  function goMove() { if (stepping) return; S.move = true; swapPage(1); }
  // 更改位置…：程序里弹系统的选文件夹窗口；草图里装作选了一个（轮着换），路径那一格逐项换，默认放 C 盘的那句淡掉
  function pickDir() {
    if (S.moving || S.saving) return;
    S.pick = (S.pick + 1) % PICKS.length;
    const pt = $("#wl-dpt"), dd = $("#wl-dd"), box = pt.closest(".wl-dst");
    pt.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: EASE_IN, fill: "forwards" }).onfinish = () => {
      pt.innerHTML = pathHTML(dest()); pt.getAnimations().forEach(a => a.cancel());
      pt.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
    };
    setTip(box, MV.destTip(dest()));
    if (dd.firstChild) { setTip(dd, ""); dd.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 90, easing: EASE_IN, fill: "forwards" }).onfinish = () => { dd.innerHTML = ""; dd.getAnimations().forEach(a => a.cancel()); }; }
  }
  // 移动并重新打开：主键里转着（正在进行中的那颗，点了没反应），「留在这里」沉下去；下面那一条三步一步一步亮（转圈 → 勾），
  // 最后一步时盖一层「正在从新位置重新打开…」，再进首页（同这一页原来完成后的去向）。时长是草图编的
  function setStep(k, st) { const el = $(`.wl-st[data-k="${k}"]`); if (!el) return; el.dataset.s = st; el.querySelector(".wl-sti").outerHTML = stepIc(st); }
  function startMove() {
    if (S.moving) return;
    S.moving = true;
    const b = $("#wl-next"), chg = $(".wl-chg");
    b.style.width = b.offsetWidth + "px"; b.classList.add("busy"); b.setAttribute("aria-busy", "true"); b.innerHTML = KIT.icon("spinner", "wl-spin");
    if (chg) chg.disabled = true;
    paintNav();
    const plan = [["copy", 700], ["link", 450], ["open", 380]];
    let t = 0;
    plan.forEach(([k, ms], i) => {
      setTimeout(() => { setStep(k, "on"); if (i) setStep(plan[i - 1][0], "ok"); }, t);
      t += ms;
    });
    setTimeout(() => {
      const ov = document.createElement("div"); ov.className = "wl-ov wait";
      ov.innerHTML = `<img src="../../internal/web/ui/img/logo-32.png" alt="">${KIT.icon("spinner", "wl-spin wl-ovs")}<div class="wl-o1">${esc(MV.reopen)}</div>`
        + `<div class="wl-o2 mono">${esc(withSep(dest()) + "MineDeck.exe")}</div><div class="wl-o3">草图：稍后进入首页</div>`;
      document.body.appendChild(ov);
      // 12-06：新位置上的程序打开以后先出排除项那张（程序里靠配置里记着「这一张还没走」，见 welcome.html 开头），再进首页
      setTimeout(() => { S.leaving = true; location.href = wantDf() ? dfURL() : homeURL(); }, 1400);
    }, t);
  }

  // ---- 排除项那张（12-06 加；程序那边要做的写在 welcome.html 开头） ----
  // 进来：存好配置以后同换步往前走一步。save() 以前存完就走了，这里要把转着的那颗放回去：主键留着转圈时的宽度，交给 navLabel 按整像素变到新字的宽度；
  // 「留在这里」换回字（它跟着沉下去）
  function toDf(b) {
    S.saving = false;
    b.classList.remove("busy"); b.removeAttribute("aria-busy");
    if (b.id === "wl-next") b.dataset.label = "busy";
    else { b.style.width = ""; b.textContent = MV.stay; }
    S.move = false; S.df = true;
    swapPage(1);
  }
  // 状态那一句：变了才换，新的从下面淡进来（同设置那一行的 paintDef）；两条开关的开关、锁住没有
  function paintDf() {
    const p = $(".wl-df"); if (!p) return;
    const lock = dfLocked();
    p.classList.toggle("lock", lock);
    $$(".wl-tg", p).forEach(t => {
      const on = S[t.dataset.df];
      t.classList.toggle("on", on);
      if (t.getAttribute("aria-checked") !== String(on)) t.setAttribute("aria-checked", on);
      if (t.getAttribute("aria-disabled") !== String(lock)) t.setAttribute("aria-disabled", lock);
    });
    const ln = $(".wl-dft", p);
    if (ln.dataset.s === S.dfState) return;
    ln.dataset.s = S.dfState; ln.innerHTML = dfLineHTML(dfView());
    ln.getAnimations().forEach(a => a.cancel());
    ln.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
  }
  function toggleDf(k) {
    if (dfLocked() || S.leaving) return;
    S[k] = !S[k];
    paintDf(); paintNav();
  }
  // 主键转圈（正在进行中的那颗：点了没反应，规范第九节），转完交给 navLabel 从转圈的宽度变到新字
  function busyNext(on) {
    const b = $("#wl-next");
    if (on) { b.style.width = b.offsetWidth + "px"; b.classList.add("busy"); b.setAttribute("aria-busy", "true"); b.innerHTML = KIT.icon("spinner", "wl-spin"); setTip(b, ""); return; }
    b.classList.remove("busy"); b.removeAttribute("aria-busy"); b.dataset.label = "busy";
  }
  // 加入排除项：程序里交给宿主（一次系统确认，把开着的那几组都加进去），马上进「等待系统确认…」，结果回来再换。
  // 草图里等 1.3 秒：没给 &dfx= 的算加好了，&dfx=no|off|fail 每次都是那一种
  let dfTimer = 0;
  function runDf() {
    if (dfLocked()) return;
    S.dfState = "wait";
    busyNext(true); paintDf(); paintNav();
    clearTimeout(dfTimer);
    dfTimer = setTimeout(() => {
      const r = DF.res[DFX[S.dfx]] ? DFX[S.dfx] : "ok";
      S.dfState = r;
      if (r === "ok") S.dfAt = fmtAt(new Date());
      busyNext(false); paintDf(); paintNav();
    }, 1300);
  }
  // 走：「跳过」、两条都关时的「开始使用」、加好以后的「开始使用」都是进首页（程序里同时记下这一张走过了）
  function leaveDf() {
    if (S.leaving || stepping || S.dfState === "wait") return;
    leavePage(); setTimeout(() => { location.href = homeURL(); }, 320);
  }

  // ---- 同意 ----
  function toggleAgree() {
    const bar = $(".wl-agree"); if (!bar) return;
    S.agree = !S.agree;
    bar.classList.toggle("on", S.agree); bar.setAttribute("aria-checked", S.agree);
    if (S.agree) bar.classList.remove("bad");
    paintNext();
  }
  // 没同意就点了灰着的主键：同意那条描红、晃一下（0.36 秒，−6、5、−3），右边出一句，焦点落过去（同向导第三步 EULA）
  function block() {
    const bar = $(".wl-agree"); if (!bar) return;
    bar.classList.add("bad");
    bar.animate([{ transform: "none" }, { transform: "translateX(-6px)" }, { transform: "translateX(5px)" }, { transform: "translateX(-3px)" }, { transform: "none" }],
      { duration: 360, easing: SLIDE });
    bar.focus({ preventScroll: true });
  }

  // ---- 保存、进首页 ----
  // 落到哪：新用户空首页，老用户有服务器的首页；enter=1 让首页的胶囊从下面浮上来。主题、配色这几个参数跟着带过去
  const homeURL = () => {
    const q = new URLSearchParams();
    ["theme", "scheme", "accent", "corner", "cfgbroken"].forEach(k => { if (QS.get(k)) q.set(k, QS.get(k)); }); // config.json 读不出来的，首页胶囊里接着提示
    if (!S.old) q.set("empty", "1");
    q.set("enter", "1");
    return "home.html?" + q;
  };
  // 搬完从新位置重新打开（12-06）：同一页、直接停在排除项那张；草图带上搬到了哪（D 盘的情况、更改位置选的哪个）和两条开关一开始的样子
  const dfURL = () => {
    const q = new URLSearchParams();
    ["theme", "scheme", "accent", "corner", "cfgbroken", "dd", "exe", "frp"].forEach(k => { if (QS.get(k)) q.set(k, QS.get(k)); });
    if (S.pick >= 0) q.set("pick", S.pick);
    q.set("df", "reopen");
    return "welcome.html?" + q;
  };
  function leavePage() {
    S.leaving = true;
    document.body.classList.add("wl-hide");
    $("#wl-page").animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 140, easing: EASE_IN, fill: "forwards" });
  }
  // 点了以后：主键里转一下（草图装作等了一下请求），写 source、onboarded、tosAccepted
  // 11-29 晚：搬家那张上点「留在这里」也走这里（转圈的是「留在这里」那颗），写在 exe 旁边
  function save(b = $("#wl-next")) {
    S.saving = true;
    b.style.width = b.offsetWidth + "px"; b.classList.add("busy"); b.setAttribute("aria-busy", "true");
    b.innerHTML = KIT.icon("spinner", "wl-spin");
    setTimeout(() => {
      // 12-06：存好以后先出排除项那张（不出的照原来进首页）
      if (!S.fail && wantDf()) { toDf(b); return; }
      if (!S.fail) { leavePage(); setTimeout(() => { location.href = homeURL(); }, 320); return; }
      // 写失败：照程序，弹报错、引导照样收起（下次打开还会再弹）。草图里首页叠一层进来，提示留在它上面
      // 12-06：这时不出排除项那张（下次打开从引导页重新走，那时再出）
      toast();
      leavePage();
      setTimeout(() => {
        const f = Object.assign(document.createElement("iframe"), { className: "wl-home", src: homeURL(), title: "首页" });
        f.addEventListener("load", () => requestAnimationFrame(() => f.classList.add("on")));
        document.body.appendChild(f);
      }, 320);
    }, 450);
  }

  // ---- 右上角的报错提示：同共用件页（报错的停 20 秒，鼠标停在上面、「详情」开着时不走，移开以后至少再留 4 秒；点一下看详情，× 关掉） ----
  function toast() {
    const box = $("#wl-toasts"), d = document.createElement("div");
    d.className = "wl-tst enter"; d.title = "点击查看详情";
    d.innerHTML = `<span class="ti"><i data-ic="warn"></i></span><span class="tm">无法保存首次使用的设置</span>`
      + `<button type="button" class="wl-ib" data-tx aria-label="关闭提示"><i data-ic="x"></i></button>`
      + `<span class="ta"><button type="button" class="wl-sb" data-td>详情</button></span>`;
    KIT.hydrate(d); box.appendChild(d);
    let left = 20000, timer = 0, since = 0, holds = 0, gone = false;
    const kill = () => { if (gone) return; gone = true; clearTimeout(timer); d.classList.remove("enter"); d.classList.add("leave"); setTimeout(() => d.remove(), 140); };
    const run = () => { if (gone || holds) return; since = Date.now(); timer = setTimeout(kill, left); };
    const hold = () => { holds++; if (timer) { clearTimeout(timer); timer = 0; left = Math.max(0, left - (Date.now() - since)); } };
    const release = () => { holds = Math.max(0, holds - 1); if (!holds && !gone) { left = Math.max(left, 4000); run(); } };
    d.addEventListener("click", e => {
      if (e.target.closest("[data-tx]")) { kill(); return; }
      if (mask) return;
      hold(); openErr(release);
    });
    d.addEventListener("mouseenter", hold); d.addEventListener("mouseleave", release);
    run();
  }
  // 报错信息（照 .wd-mask 那一套）：原文、右上一个复制图标（复制后换成勾 1.2 秒），底下「关闭」（默认落在它上面，画一圈细框）
  let mask = null;
  function openErr(onClose) {
    const mk = mask = document.createElement("div");
    mk.className = "wl-mask enter"; mk._done = onClose;
    mk.innerHTML = `<div class="wl-md" role="dialog" aria-modal="true" aria-label="报错信息"><div class="wl-mc">`
      + `<h3><span>报错信息</span><button type="button" class="wl-ib" data-copy title="复制报错信息" aria-label="复制报错信息"><i data-ic="copy"></i></button></h3>`
      + `<div class="wl-raw" tabindex="0">${esc(RAW())}</div></div>`
      + `<div class="wl-ma"><button type="button" class="wl-mb fk" data-close>关闭</button></div></div>`;
    KIT.hydrate(mk); document.body.appendChild(mk);
    const close = mk.querySelector("[data-close]"); close.focus({ focusVisible: false });
    mk.addEventListener("pointerdown", e => { if (!e.target.closest(".fk")) close.classList.remove("fk"); });
    mk.addEventListener("keydown", e => { if (e.key === "Tab") close.classList.remove("fk"); });
    mk.addEventListener("click", e => {
      if (mask !== mk) return;
      const cp = e.target.closest("[data-copy]");
      if (cp) {
        try { navigator.clipboard?.writeText(RAW()).catch(() => {}); } catch {}
        cp.innerHTML = KIT.icon("check"); setTip(cp, "已复制");
        clearTimeout(cp._t); cp._t = setTimeout(() => { cp.innerHTML = KIT.icon("copy"); setTip(cp, "复制报错信息"); }, 1200);
        return;
      }
      if (e.target.closest("[data-close]") || e.target === mk) shut();
    });
  }
  function shut() {
    if (!mask) return;
    const mk = mask; mask = null;
    mk.classList.remove("enter"); mk.classList.add("leave"); setTimeout(() => mk.remove(), 140);
    mk._done?.();
  }
  document.addEventListener("keydown", e => { if (e.key === "Escape" && mask) shut(); });

  // ---- 事件 ----
  const page = $("#wl-page");
  page.addEventListener("click", e => {
    if (S.saving || S.leaving) return;
    const tg = e.target.closest(".wl-tg"); if (tg) { toggleDf(tg.dataset.df); return; } // 只有开关本身点得到（kit.js 第 8 条在前面把别处拦了）
    if (e.target.closest('[data-a="pick"]')) { pickDir(); return; }
    if (e.target.closest(".wl-agree a")) { e.preventDefault(); return; } // 草图里不打开外部网页；点链接也不拨开关（同向导）
    if (e.target.closest(".wl-agree")) { toggleAgree(); return; }
    const s = e.target.closest("[data-src]");
    if (s && s.dataset.src !== S.src) {
      S.src = s.dataset.src; // 草图里记在内存里，点主键时和同意一起写
      $$(".wl-seg [data-src]").forEach(b => { const on = b === s; b.classList.toggle("on", on); b.setAttribute("aria-checked", on); });
      placeSeg(true);
    }
  });
  page.addEventListener("keydown", e => {
    if (e.target.classList?.contains("wl-agree") && (e.key === " " || e.key === "Enter") && !S.saving && !S.leaving) { e.preventDefault(); toggleAgree(); }
    if (e.target.classList?.contains("wl-tg") && (e.key === " " || e.key === "Enter")) { e.preventDefault(); toggleDf(e.target.dataset.df); }
  });
  $("#wl-next").addEventListener("click", () => {
    if (S.saving || S.leaving || stepping || S.moving) return;
    if (S.df) { if (S.dfState !== "wait") { if (NEXT().k === "dfgo") leaveDf(); else runDf(); } return; } // 12-06：排除项那张
    if (S.move) { startMove(); return; }
    if (needAgree()) { block(); return; }
    if (!isLast()) { goStep(S.step + 1); return; }
    if (wantMove()) { goMove(); return; } // 11-29 晚：exe 在不合适的地方时先出搬家那张，还不写配置
    save();
  });
  $("#wl-back").addEventListener("click", () => { if (!S.saving && !S.leaving) goStep(S.step - 1); });
  $("#wl-stay").addEventListener("click", () => { if (S.move && !S.moving && !S.saving && !S.leaving && !stepping) save($("#wl-stay")); });
  $("#wl-skip").addEventListener("click", () => { if (S.df && !dfLocked()) leaveDf(); }); // 12-06：排除项那张的「跳过」：不加，进首页
  // 不同意并退出（作者 11-29 要加）：程序里是直接退出、不写配置，下次打开还是这一页；草图里盖一层说明，点一下回来
  $("#wl-quit").addEventListener("click", () => {
    if (S.saving || S.leaving || document.querySelector(".wl-ov")) return;
    const ov = document.createElement("div"); ov.className = "wl-ov";
    ov.innerHTML = `<img src="../../internal/web/ui/img/logo-32.png" alt=""><div class="wl-o1">MineDeck 已退出</div>`
      + `<div class="wl-o2">未同意协议，未保存任何设置。下次打开时将再次显示本协议。</div><div class="wl-o3">草图：点击任意处返回引导页</div>`;
    document.body.appendChild(ov);
    ov.addEventListener("click", () => { ov.classList.add("leave"); setTimeout(() => ov.remove(), 200); });
  });
  addEventListener("resize", () => { placeSeg(false); $(".wl-lw")?._paint?.(); });

  // ---- 草图切换条 ----
  function skBar() {
    // k 也可以是 { 参数: 值 } 一次改几个（12-06 加，排除项那张两条开关一起设）；值是 null 的删掉
    const link = (k, v, label, on, title = "") => {
      const q = new URLSearchParams(location.search), set = typeof k === "object" ? k : { [k]: v };
      for (const [kk, vv] of Object.entries(set)) { if (vv === null) q.delete(kk); else q.set(kk, vv); }
      if ("flow" in set || "user" in set) q.delete("step");
      const s = q.toString();
      return `<a href="${s ? "?" + s : location.pathname}" class="${on ? "on" : ""}"${title ? ` title="${esc(title)}"` : ""}>${label}</a>`;
    };
    const th = document.documentElement.dataset.theme;
    $("#sk").innerHTML = `<b>草图</b><b>主题</b>${link("theme", null, "深", th === "dark")}${link("theme", "light", "浅", th === "light")}<i></i>`
      + `<b>排法</b>${link("flow", null, "一页", S.flow === "one", "主会话推荐这种：下载源、存放位置都有默认值，没什么要选的，不值得多点一下")}`
      + `${link("flow", "steps", "分两步", S.flow === "steps", "① 协议和同意 → ② 下载源和存放位置。老用户两种一样，只有协议")}<i></i>`
      + `<b>用户</b>${link("user", null, "新用户", !S.old)}${link("user", "old", "老用户", S.old, "已经用过、没同意过协议的老用户：只补协议这一步")}`
      + `${link("dfold", S.dfOld ? null : "1", "也出排除项", S.dfOld, "12-06 加：老用户同意协议以后也出排除项那张；默认不出，同搬家那张（要作者定）")}<i></i>`
      + `<b>保存</b>${link("save", null, "成功", !S.fail)}${link("save", "fail", "失败", S.fail, "写配置失败：照程序，弹报错、照样进首页，下次打开再弹")}`;
    // 11-29 晚加：程序放在哪（不合适的地方同意以后多一张搬家）、D 盘的情况；放在标题栏下面左边第二条，第一条放不下
    const LOCN = [["desktop", "桌面"], ["downloads", "下载"], ["documents", "文档"], ["root", "盘根"], ["temp", "临时"], ["onedrive", "OneDrive"]];
    $("#sk2").innerHTML = `<b title="MineDeck.exe 放在哪；放在不合适的地方时，同意以后多一张「建议将 MineDeck 移至专门的文件夹」（老用户不出）">位置</b>${link("loc", null, "合适", !S.loc)}`
      + LOCN.map(([v, l]) => link("loc", v, l, S.loc === v)).join("") + `<i></i>`
      + `<b title="默认移到 D:\\MineDeck；D 盘没有、不是本机硬盘、空间不够时默认 C:\\MineDeck">D 盘</b>${link("dd", null, "正常", !S.dd)}${link("dd", "none", "没有", S.dd === "none")}`
      + `${link("dd", "usb", "移动盘", S.dd === "usb")}${link("dd", "low", "空间不足", S.dd === "low")}<i></i>`
      + `<b title="config.json 读不出来时程序照默认设置运行（所以又出了这一页），原文件另存在旁边；下载源和存放文件夹下面一行说一句，进首页后胶囊里也有一条">config.json</b>`
      + `${link("cfgbroken", null, "正常", !S.cfg)}${link("cfgbroken", "1", "读不出来", S.cfg === "kept")}${link("cfgbroken", "nokeep", "没能另存", S.cfg === "nokeep")}`;
    // 12-06 加：排除项那张。第三条（第二条下面，不能长过引导页页头的图标）放出不出、搬完重新打开以后、两条开关一开始的样子；
    // 几种结尾和老用户出不出放在第一条（标题栏）后面
    const dx = S.dfx, sel = (e, f) => S.exe === e && S.frp === f;
    $("#sk3").innerHTML = `<b title="Windows 安全中心排除项那张：同意以后（搬家那张后面）出；只在窗口版、Windows、能加排除项时出">排除项</b>`
      + link({ df: null, dfx: null }, null, "出", !S.dfMode && !dx, "同意以后接着出（搬家那张点「留在这里」以后也是）")
      + link({ df: "none", dfx: null }, null, "不出", S.dfMode === "none" && !dx, "非窗口版、Mac 版、手机远程，或者已经在设置里加过：同意以后照原来直接进首页")
      + link({ df: "reopen", dfx: null }, null, "搬完重开", S.dfMode === "reopen" && !dx, "点了「移动并重新打开」、新位置上的程序打开以后：直接停在这一张（路径跟着「D 盘」走）") + `<i></i>`
      + `<b title="排除项那张两条开关一开始的样子">开关</b>${link({ exe: null, frp: null }, null, "只 exe", sel(true, false), "默认：MineDeck.exe 开，OpenFrp 和樱花关")}`
      + `${link({ exe: null, frp: "1" }, null, "两条", sel(true, true))}${link({ exe: "0", frp: "1" }, null, "只 frpc", sel(false, true))}`
      + `${link({ exe: "0", frp: null }, null, "都关", sel(false, false), "两条都关：主键变成「开始使用」，「跳过」沉下去")}`;
    $("#sk").insertAdjacentHTML("beforeend", `<i></i><b title="直接停在排除项那张，一打开就是这种结尾">排除项结尾</b>${link("dfx", null, "未点", !dx)}`
      + `${link("dfx", "wait", "等待", dx === "wait", "等待系统确认（草图里一直等着）")}${link("dfx", "ok", "加好了", dx === "ok")}`
      + `${link("dfx", "no", "选了否", dx === "no", "在系统确认窗口里点了「否」")}${link("dfx", "off", "未运行", dx === "off", "Windows 安全中心未运行（装了别的杀毒软件、或者被关了）")}`
      + `${link("dfx", "fail", "失败", dx === "fail", "别的失败（演示等了两分钟没做完）")}`);
  }

  KIT_READY.then(() => {
    skBar(); mountPage(); initDots(); paintNav();
    if (S.df && S.dfState === "wait") busyNext(true); // &dfx=wait：一打开就在等系统确认
    // 进场：底下的按钮从下面浮上来（同向导）
    requestAnimationFrame(() => requestAnimationFrame(() => document.body.classList.remove("wl-hide")));
    document.fonts?.ready.then(() => { placeSeg(false); $(".wl-lw")?._paint?.(); });
  });
})();
