// 全局设置 →「存储位置」（11-27 夜里第一稿，子代理照临时规范画的；计划书把全局设置各分类归在「主会话照规范先做出大概、作者整体扫一眼」）。
// 样式在 settings-storage.css，选择器都带 ss 前缀。
//
// 程序现在的样子（internal/web/ui/app.js setStorage，约 5965 行）：标题「存储位置」加一句长说明（改了马上生效，只对之后新建的服务器和新做的备份起作用，已经有的不会搬过去）；
// 一组三行：服务器存放文件夹、备份存放文件夹、程序数据文件夹，每行图标瓦片、名字、一句说明、等宽的路径，右边「打开」，前两行还有「更改…」和「恢复默认」（刷新图标）；
// 改了马上生效，右上角弹「已更改……，马上生效」带「撤销」（撤销换回改之前配置里的值，原来是默认就换回默认）。服务器和备份设成同一个文件夹时下面一块黄色提醒；
// 一句「更改存放文件夹只能在这台电脑上操作；用手机远程管理时，需要到主机上更改」。再一组「备份保留份数」：数字框（1~1000）、「份」、「保存」，存好弹一条提示。
// 「Windows 安全中心排除项」那一行（11-27 夜里的 PR #35 加的，11-29 定这一版不做；12-05 作者用 v3.3.0 实测 frpc 总被 Defender 杀掉或隔离，重新做）：
// 状态（未加入 / 等待系统确认… / 已加入 · 时间 / 当前排除项为旧位置 / 没做成的几种）和「加入…」或「撤销…」，点了由宿主以管理员身份跑 PowerShell
// （弹 Windows 的确认窗口），后端在 cmd/minedeck/defender_windows.go。只有窗口版有这一行（手机远程、浏览器打开、Mac 版都没有）。
// 12-05 作者定加进排除项的是三处：frpc 的两个文件夹（runtimes\frpc 解压、运行，cache\frpc 下载缓存）和 MineDeck 程序本身（只是那一个 exe 文件）；
// 不再排除整个程序数据文件夹（11-29 定的整个加，12-05 改了）。所以原来的「其他位置的服务器不在排除项内」那句、程序数据文件夹在磁盘根目录或「下载」里时
// 事先把「加入…」灰掉（11-29 定的）都用不上了，删了：要加的三处都在程序数据文件夹里面，放在哪都能加（宿主照旧查一遍，联接指到系统文件夹这种碰不上的情形点了才拒）。
//
// 这里（内容面板 868 × 658，里面 852 × 642）：一栏占满面板（圆角 18 = 26 − 8，内边距 16 / 20），表单两列（各 398 宽、列距 16），照向导第三步「字 18 + 6 + 控件 40」，行距 24：
//   · 第一行：服务器存放文件夹 ｜ 备份存放文件夹。第二行：程序数据文件夹 ｜ Windows 安全中心排除项。一道细线。
//     下面两行（各占满两栏宽，一行一项）：手动备份保留几份、定时备份保留几份（作者 11-29 定定时备份单独算份数，见下面「保留份数」）。
//   · 路径框照向导「存储路径」：40 高、圆角 10，文件夹图标加等宽路径（放不下先省上级目录，文件夹名留着），整个框点了就是「更改…」（草图里不弹选文件夹的窗口，
//     假装选了一个）；框里右边两颗图标按钮（28 见方、离框边 6、圆角 4）：打开（外链图标，在资源管理器里打开）、恢复默认（刷新图标，已经是默认的时候灰着）。
//     程序数据文件夹不能改，框不能点，只有「打开」。各行的说明、「只能在这台电脑上操作」那句进悬停。
//   · 改了马上生效（同程序），右上角一条提示带「撤销」（同共用件页 commons.html 的那条：标题栏下面 12、离右边 16、360 宽，带按钮的停 20 秒，鼠标停在上面不走），
//     撤销换回改之前的值（原来是默认就换回默认），提示收掉，路径框换回去，不再弹第二条。
//   · 服务器和备份是同一个文件夹时，「备份存放文件夹」那一行右边一句黄字「服务器和备份放在了同一个文件夹」（会改变结果，留在页上；程序那段建议进悬停）。
//   · 排除项：一个和路径框一样的框（锁图标、状态、框里右边一颗 28 高的胶囊「加入…」或「撤销…」）。名字的悬停说为什么要加、加的是哪三处（路径由宿主给，
//     程序本身用正在跑的那个 exe 的路径）。点了以后框里换成「等待系统确认…」、按钮转圈灰着，草图里等一秒多就成了。
//     结果写进框里的状态（作者 11-29 定，不弹提示）：短的一句在框里，原因全文、手动做的路径、宿主给的原文进悬停；下一次点之前一直在，不会一闪就没。
//     没做成的几种：在确认窗口里选了「否」；组策略禁止运行 PowerShell；Windows 安全中心未运行（装了别的杀毒软件、实时防护关着）；
//     加完核对排除项里没有（命令没报错、系统没照做，电脑归单位管时多半是这种）；别的失败（框里只写「加入失败」，原因和原文在悬停）；
//     系统里改成了、MineDeck 没能记下来（配置文件写不进去）。篡改防护打开时加不加得进去要真机看，看到什么照实写（12-05 真机验证）。
//   · 从联机页隧道报错里的「加入排除项…」跳过来时（作者 12-05 定，见 detail-net.js），这一行的框亮一圈强调色、闪两下，不自动点「加入…」。
//   · 只加了其中一部分（12-06 加：第一次打开的引导页上能只加 MineDeck.exe、或者只加 frpc 的两个文件夹，见 welcome.html 开头 12-06 那段）：
//     记着的是现在三处里的一部分时，框里照实写加了哪些（「已加入 MineDeck.exe」「已加入 frpc 文件夹」；时间放不下，进悬停第一行），悬停分「已加入」「未加入」列出完整路径；
//     框里右边两颗：「加入…」补上没加的那几处（宿主在已有的记录上补，记录合起来，加好以后就是「已加入 · 时间」），「撤销…」照旧撤掉记着的全部。
//     从联机页跳过来时光标落在「加入…」上，开始用 OpenFrp、樱花以后在这里补上 frpc 那组。记着的里有不在这三处里的（程序挪过地方）照旧是「当前排除项为旧位置」。
//   · 保留份数（作者 11-29 定：定时任务做的备份单独算一个上限，默认 24，不和手动备份、还原前自动备份挤在一起；程序那边在另一个分支上已经改了，
//     说法参照它的 app.js 改成书面口吻）。两行，样子一样、各管各的：
//       「每台服务器手动备份保留份数」（默认 10）：手动备份是「立即备份存档」、AI 助手做的、还原前自动留的那份；
//       「每台服务器定时备份保留份数」（默认 24；没设过时按 24 和手动份数里大的算，同程序 app.ScheduledBackupKeepOf；草图只在打开时算一次，不跟着上一行变）。
//     「两类分开计数、互不挤占」那句总说明不上页面，放在两行名字的悬停开头（规范第一节：说明进悬停）。
//     每行：步进（132 宽，一下一档，到头那边灰掉；档位 1~10 一档一个，再往上 12、15、20、24、30、48、72、100、168、200、300、500、1000，
//     现有值不在档位上时照原样写、一动落到相邻的档，同详情页「常用」），右边一排快捷预设（作者 11-29 定要加；样子同向导第三步内存下面那排，点了只改草稿；
//     手动「5 份 / 10 份 / 24 份 / 48 份」，定时「24 份 / 48 份 / 72 份 / 168 份」，168 份按每小时一份是一周；几个数是主会话、子代理定的，可否决），
//     后面一颗「保存」（同保存条那颗：没改时灰着，改了亮起来）；改了没存时名字后面一个强调色小点。存好不弹提示（数字就在那儿）。
//     定时那一行的悬停按当前份数现算：每隔 1 小时备份一次时，保留 N 份约覆盖最近多久（24 份是 1 天）。
//     步进中间的数点进去就地打字（作者 11-28 定凡是步进都这样，共用 kit.js 的 KIT.numEdit）：1～1000 的整数，不在档位上的也收，之后点加减往那个方向落到最近一档。
//   · 离开前拦（作者 11-28 定，外壳统一拦，这里只登记 dirty / save / discard）：这一页只有两行保留份数是先改、点「保存」才生效的
//     （两行各算一项，「保存」两行都存，「不保存」两行都丢）；存放文件夹、排除项都是点了就生效，不在里面。
// 换分类回来：改过的都还在（数据在这个文件里）；正在等的「加入…」、挂着的「撤销」提示回来照样有效。
// 草图专用（左上角的切换条加不进，用地址参数）：
//   &def=added   已加入 · 2026-11-27 03:10，能「撤销…」
//   &def=moved   程序数据文件夹搬过（或者 exe 改过名）：记着的是以前的位置（C:\Games\MineDeck 下的三处），只给「撤销…」，撤的是旧位置
//   &def=part    只加了 MineDeck.exe（引导页上只开了第一条，2026-12-06 10:20 加的）：「已加入 MineDeck.exe」，「加入…」补上 frpc 的两个文件夹，「撤销…」撤掉 exe
//   &def=partfrp 只加了 frpc 的两个文件夹（引导页上只开了第二条）：「已加入 frpc 文件夹」
//   &def=denied  刚在 Windows 的确认窗口里点了「否」；&def=policy 组策略不让运行 PowerShell；&def=off Windows 安全中心没在工作；
//   &def=fail    加完核对排除项里没有（单位的策略）；&def=err 别的失败（演示等了两分钟没做完）；&def=unsaved 系统里加进去了、配置文件写不进去
//                （这几种一打开就是「刚试过一次」的样子，再点还是同样的结果。unsaved 系统里改成了，照改过以后的样子显示（同程序 parts/defender.js）：
//                键是「撤销…」，点了是「已撤销，但 MineDeck 未能记录」、键回到「加入…」，再点又是加进去了没记下来）
//   &flash=def   从联机页隧道报错里的「加入排除项…」跳过来：这一行闪两下
//   &same=1      备份存放文件夹设成了和服务器同一个文件夹
//   &keep=13     手动备份保留份数一开始是 13（不在档位上）；&skeep=50 定时备份保留份数一开始是 50（不写时是 24 和 keep 里大的那个）
(() => {
  window.SETTINGS_SECS = window.SETTINGS_SECS || {};
  const EASE_IN = "cubic-bezier(.4, 0, 1, 1)", SLIDE = "cubic-bezier(.3, .7, .2, 1)";
  const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
  const setTip = (el, text) => {
    if ((el.getAttribute("title") ?? el.dataset.tip ?? "") === (text || "")) return;
    if (text) el.title = text; else el.removeAttribute("title"); delete el.dataset.tip;
  };
  const setText = (el, t) => { if (el.textContent !== t) el.textContent = t; };
  const setAttr = (el, k, v) => { if (el.getAttribute(k) !== String(v)) el.setAttribute(k, v); };

  const NAME = { servers: "服务器存放文件夹", backups: "备份存放文件夹" };
  const SUB = { servers: "servers", backups: "backups" };
  // 程序原话（setStorage 的各行说明、页头那句、手机远程那句）
  const DESC = {
    servers: "新建的服务器将保存在此文件夹中，每台对应一个子文件夹（中文名称不会直接用作文件夹名）。\n更改后立即生效，仅影响之后新建的服务器，已有服务器不会移动且可正常使用。",
    backups: "全部备份（含运行中、已停止及手动、定时备份）均保存在此文件夹中，每台服务器对应一个子文件夹。\n更改后立即生效，仅影响之后创建的备份，已有备份不会移动且可正常使用。",
    base: "存放程序本体、已下载的 Java 及缓存文件，可整个文件夹直接复制迁移。",
  };
  const REMOTE = "仅限本机操作；通过手机远程管理时需在主机上更改";
  const SAME_TIP = "可以设为同一位置，但备份会与服务器文件混在一起不易区分；磁盘损坏时两者会同时丢失。建议为备份另选独立文件夹，最好位于其他磁盘。";
  // 草图里「选文件夹」假装选到的（不弹系统的窗口）
  const PICKS = { servers: ["E:\\MC-Servers", "F:\\游戏\\开服"], backups: ["E:\\MineDeck-备份", "F:\\备份\\MineDeck"] };
  // 保留份数的档位（草图定的，见开头）
  const LAD = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 15, 20, 24, 30, 48, 72, 100, 168, 200, 300, 500, 1000];
  // 份数 × 间隔大约是多久（同 detail-world.js、detail-tasks.js）：整天的写天，两天以内写小时（最多一位小数），再长四舍五入到天
  const span = m => m % 1440 === 0 ? `${m / 1440} 天` : m < 2880 ? `${+(m / 60).toFixed(1)} 小时` : `${Math.round(m / 1440)} 天`;
  // 保留份数的两行（作者 11-29 定手动、定时分开计数）：m 手动备份，s 定时备份。presets 是快捷预设（11-29 作者定要加）：步进右边一排小胶囊，
  // 同向导第三步内存下面那排；点了只改草稿，照旧点「保存」才生效。正好等于某一档时那一颗亮着。说法参照程序 app.js（另一个分支）改成书面口吻；总说明那句放在两行悬停的开头
  const SPLIT = "手动备份与定时备份分开计数，各自保留，互不挤占。";
  const KROWS = {
    m: { name: "每台服务器手动备份保留份数", presets: [5, 10, 24, 48],
      tip: () => SPLIT + "此项适用于手动备份：「立即备份存档」、AI 助手创建的备份，以及还原前自动创建的备份。\n"
        + "创建新备份时，超出上限的最旧手动备份将自动删除（「还原前自动」备份计入此上限，定时备份不计入）。此上限对所有服务器生效，修改后于下次备份时起效。" },
    s: { name: "每台服务器定时备份保留份数", presets: [24, 48, 72, 168],
      tip: n => SPLIT + "此项适用于定时备份：定时任务创建的备份（标签「定时」），包括「每小时存档」。\n"
        + "创建新的定时备份时，超出上限的最旧定时备份将自动删除。此上限对所有服务器生效，修改后于下次备份时起效。\n"
        + `若每隔 1 小时备份一次，保留 ${n} 份约覆盖最近 ${span(n * 60)}。` },
  };
  const KIDS = Object.keys(KROWS);

  // 排除项的几句话（程序里的说法跟着这里：框里那句、悬停，Go 那边给的一句 msg 照 cmd/minedeck/defender_windows.go 的 classifyDefender）。
  // 加的三处由宿主给（程序本身是正在跑的 exe），草图里照 D:\MineDeck 写
  const defTargets = base => [`${base}\\runtimes\\frpc`, `${base}\\cache\\frpc`, `${base}\\MineDeck.exe`];
  const DEF_NAMES = ["frpc 程序", "frpc 下载缓存", "MineDeck 程序本身"]; // 三处依次的叫法（名字的悬停、只加了一部分时的悬停）
  const DEF_TIP = base => "frp 等内网穿透程序常被误报为风险软件，frpc 在下载、解压或运行时可能被 Windows 安全中心隔离。加入后，Windows 安全中心将不再扫描以下三处：\n"
    + defTargets(base).map((p, i) => `${p}（${DEF_NAMES[i]}）`).join("\n")
    + "\n服务器、核心、模组与整合包仍照常扫描。此操作需要管理员权限，会弹出 Windows PowerShell 确认窗口。如果安装了其他杀毒软件，需在该软件中单独设置。"
    + "MineDeck 仅记录自身是否添加过排除项，如果在 Windows 安全中心手动移除，此处无法检测到。";
  const manual = verb => `可在 Windows 安全中心手动${verb}：病毒和威胁防护 → 管理设置 → 排除项`;
  const RESULT = { // 点了以后没做成的几种：框里那句（短）、悬停（Go 给的那句 msg，有原文的接在后面）
    cancelled: { warn: false, line: add => `${add ? "未加入" : "未撤销"}：在系统确认窗口中选择了「否」`, tip: () => "" },
    blocked: { warn: true, line: add => `${add ? "加入失败" : "撤销失败"}：组策略禁止运行 PowerShell`, tip: add => `本机策略禁止运行 PowerShell，请在 Windows 安全中心手动${add ? "添加" : "删除"}。\n${manual(add ? "添加" : "删除")}` },
    unavailable: { warn: true, line: add => `${add ? "加入失败" : "撤销失败"}：Windows 安全中心未运行`,
      tip: add => add ? "Windows 安全中心未在进行实时防护（可能安装了其他杀毒软件，或已被关闭），加入后不会生效。使用其他杀毒软件时，可在该软件中将上述位置设为信任。"
        : "Windows 安全中心当前未运行（可能安装了其他杀毒软件，或已被关闭），无法撤销。" },
    // 加完（撤完）核对排除项对不上：命令没报错，系统却没照做。电脑归单位管、单位的策略不认本机加的排除项时多半是这种
    unapplied: { warn: true, line: add => add ? "加入失败：未生效，可能受单位策略管理" : "撤销失败：仍在排除项中，可能受单位策略管理",
      tip: add => `${add ? "加入后核对，排除项中没有这些位置" : "撤销后核对，排除项中仍有这些位置"}，可能受单位的策略管理。\n${manual(add ? "添加" : "删除")}`
        + "\n\nPowerShell 退出码：24\nPowerShell 的原话：verify: D:\\MineDeck\\runtimes\\frpc | D:\\MineDeck\\cache\\frpc | D:\\MineDeck\\MineDeck.exe not in ExclusionPath after Add-MpPreference" },
    // 别的失败（failed、refused）：框里只写结论，Go 给的那句和原文在悬停。草图演示的是等了两分钟还没做完
    failed: { warn: true, line: add => add ? "加入失败" : "撤销失败",
      tip: () => "等待两分钟仍未完成，PowerShell 可能仍在运行，请稍后再试\n\n没拿到结果：等了两分钟，提权的 PowerShell 还没结束（没有结束它，可能还在跑）" },
    unsaved: { warn: true, line: add => add ? "已加入，但 MineDeck 未能记录" : "已撤销，但 MineDeck 未能记录",
      tip: add => `${add ? "已加入 Windows 安全中心排除项" : "已从 Windows 安全中心撤销"}，但 MineDeck 未能记录：配置文件无法写入。\n这次运行中按改过后的样子显示；下次打开 MineDeck 时可能显示不对，届时再点一次「${add ? "加入" : "撤销"}」即可对上。` },
  };
  const P2 = n => String(n).padStart(2, "0");
  const fmtAt = d => `${d.getFullYear()}-${P2(d.getMonth() + 1)}-${P2(d.getDate())} ${P2(d.getHours())}:${P2(d.getMinutes())}`;

  let C = null, S = null;
  const norm = p => String(p || "").replace(/\//g, "\\").replace(/\\+$/, "").toLowerCase();
  const sameDir = (a, b) => !!a && !!b && norm(a) === norm(b);
  // 记着的那一组和现在要加的是不是同一组（不管先后，大小写、末尾反斜杠不算；同宿主的 samePath 逐条比）
  const samePaths = (a, b) => a.every(p => b.some(x => sameDir(p, x))) && b.every(p => a.some(x => sameDir(p, x)));
  // 12-15「云服务器」草图：&host=vps 是从 cloud.html 用访问密码连到云服务器（Linux 无界面版）时看到的这一页，身份是「远程管理员」。
  // Linux 线设计稿定了：远程管理员不能在网页上改存放文件夹（要在服务器上用命令行），无界面版上「打开文件夹」「选择文件夹」「Windows 安全中心排除项」都没有。
  // 这里照 MASTER「暂时不能用的：灰掉、悬停说原因，不藏」：两个存放文件夹的框灰着（0.45）、不能点，悬停给出服务器上要运行的命令；没有「打开」「恢复默认」两颗键；
  // 排除项那一格整格不画（Linux 上根本没有这回事）。设计稿原文是「直接隐藏」，和 MASTER 的「不藏」冲突，要作者定（说明文档第六节）。保留份数照常能改。
  // 路径是 Linux 版的默认位置（数据文件夹 /var/lib/minedeck，下面 servers、backups，照分支上 internal/app 的默认值）。用 SSH 通道连进去的是「本机」，能改，但没有选文件夹的窗口，
  // 框要换成能打字的路径框——这一种没画，写在说明文档里。
  const VPS = () => C?.QS.get("host") === "vps";
  const VPS_CMD = { servers: "sudo -u minedeck minedeck config --servers-dir <文件夹>", backups: "sudo -u minedeck minedeck config --backups-dir <文件夹>" };
  const join = (base, sub) => base.startsWith("/") ? base.replace(/\/$/, "") + "/" + sub : (base.endsWith("\\") ? base : base + "\\") + sub;
  // 草图参数 &def= 演示的没做成的几种（见开头）
  const DEF_RES = { denied: "cancelled", policy: "blocked", off: "unavailable", fail: "unapplied", err: "failed", unsaved: "unsaved" };
  function data() {
    if (S) return S;
    const q = C.QS, def = q.get("def") || "", base = VPS() ? "/var/lib/minedeck" : "D:\\MineDeck";
    const qn = k => { const n = parseInt(q.get(k), 10); return n >= 1 && n <= 1000 ? n : 0; };
    const keep = qn("keep") || 10, skeep = qn("skeep") || Math.max(24, keep); // 定时备份没设过时按 24 和手动份数里大的算（同程序）
    const res = DEF_RES[def];
    // k：保留份数两行各自的草稿（v）、存过的值（base）、正在存的那个 Promise（saving，平时是 null）
    S = { base, servers: "", backups: q.get("same") === "1" ? join(base, "servers") : "",
      k: { m: { v: keep, base: keep, saving: null }, s: { v: skeep, base: skeep, saving: null } },
      rec: def === "added" ? { paths: defTargets(base), at: "2026-11-27 03:10" } : def === "moved" ? { paths: defTargets("C:\\Games\\MineDeck"), at: "2026-11-02 21:47" }
        : def === "unsaved" ? { paths: defTargets(base), at: fmtAt(new Date()) } // unsaved：系统里刚加进去，照加进去以后的样子
        : def === "part" ? { paths: defTargets(base).slice(2), at: "2026-12-06 10:20" } : def === "partfrp" ? { paths: defTargets(base).slice(0, 2), at: "2026-12-06 10:20" } : null,
      pending: "", result: res ? { kind: res, action: "add" } : null, pt: 0, flashed: false };
    return S;
  }
  const rootOf = (s, w) => s[w] || join(s.base, SUB[w]);
  const root = () => document.querySelector(".cp > .ss:not(.fade-out)");

  // ---- 路径框 ----
  function pathParts(p) { // 放不下时先省上级目录：前面是上级（淡），后面是文件夹名
    const i = Math.max(p.replace(/[\\/]$/, "").lastIndexOf("\\"), p.replace(/[\\/]$/, "").lastIndexOf("/"));
    return i <= 0 ? ["", p] : [p.slice(0, i), p.slice(i)];
  }
  const pathInner = p => { const [hd, tl] = pathParts(p); return `<span class="hd">${esc(hd)}</span><span class="tl">${esc(tl)}</span>`; };
  const pathTip = (s, w) => w === "base" ? s.base : `${rootOf(s, w)}\n点击更改文件夹（${REMOTE}）`;
  const resetTip = (s, w) => (s[w] ? `恢复默认文件夹（${join(s.base, SUB[w])}）` : "当前已是默认文件夹");
  function pathBox(s, w) {
    if (VPS()) { // 云服务器、远程管理员：灰着、不能点，悬停说在服务器上怎么改（见 VPS 那段）
      const p = w === "base" ? s.base : rootOf(s, w);
      const tip = w === "base" ? p : `${p}\n通过访问密码登录时无法修改；需在服务器上运行：\n${VPS_CMD[w]}`;
      return `<div class="ss-pb${w === "base" ? "" : " vps-off"}" data-w="${w}" title="${esc(tip)}"><i data-ic="folder"></i><b class="ss-pt">${pathInner(p)}</b></div>`;
    }
    const pick = w !== "base", p = w === "base" ? s.base : rootOf(s, w);
    return `<div class="ss-pb${pick ? " pick" : ""}" data-w="${w}"${pick ? ` role="button" tabindex="0" data-ss="pick" aria-label="更改${NAME[w]}…"` : ""} title="${esc(pathTip(s, w))}">`
      + `<i data-ic="folder"></i><b class="ss-pt">${pathInner(p)}</b>`
      + `<button type="button" class="ss-ib" data-ss="open" data-w="${w}" title="打开文件夹" aria-label="打开${w === "base" ? "程序数据文件夹" : NAME[w]}"><i data-ic="share"></i></button>`
      + (pick ? `<button type="button" class="ss-ib" data-ss="reset" data-w="${w}" aria-disabled="${!s[w]}" title="${esc(resetTip(s, w))}" aria-label="恢复默认${NAME[w]}"><i data-ic="refresh"></i></button>` : "")
      + `</div>`;
  }

  // ---- 排除项 ----
  // 只加了一部分时（12-06 加）：框里那句写加了哪些——frpc 的两个文件夹都在叫「frpc 文件夹」，只有一个时照名字悬停里的叫法；程序本身写 exe 的文件名。
  // 时间不进框里那句（框里右边有两颗键，398 宽的框放不下「已加入 MineDeck.exe · 2026-12-06 10:20」，量过差 30 像素），写在悬停第一行；
  // 悬停分「已加入」「未加入」列出完整路径（叫法同名字的悬停）。has：这一处记着没有
  const partName = (T, has) => [has(T[2]) ? T[2].slice(T[2].lastIndexOf("\\") + 1) : "",
    ...(has(T[0]) && has(T[1]) ? ["frpc 文件夹"] : [0, 1].filter(i => has(T[i])).map(i => DEF_NAMES[i]))].filter(Boolean).join("、");
  const partTip = (T, has, at) => {
    const rows = on => [0, 1, 2].filter(i => has(T[i]) === on).map(i => `${T[i]}（${DEF_NAMES[i]}）`).join("\n");
    return `已加入（${at}）：\n${rows(true)}\n未加入：\n${rows(false)}`;
  };
  const DEF_ADD = { act: "add", btn: "加入…", btip: "以管理员身份加入（将弹出系统确认窗口）" };
  const DEF_DEL = { act: "remove", btn: "撤销…", btip: "从排除项中移除（将弹出系统确认窗口）" };
  function defView(s) {
    const T = defTargets(s.base), has = p => !!s.rec && s.rec.paths.some(x => sameDir(p, x));
    const here = s.rec && samePaths(s.rec.paths, T);
    // 只加了一部分：记着的都在现在这三处里、又不是全部（记着的里有别处的，照旧是旧位置）
    const part = s.rec && !here && s.rec.paths.every(p => T.some(x => sameDir(p, x)));
    // btns：框里右边的键（只加了一部分时两颗：「加入…」补上没加的，「撤销…」撤掉记着的全部）
    const v = { line: "未加入", warn: false, tip: "", btns: part ? [{ ...DEF_ADD, btip: "以管理员身份补上未加入的位置（将弹出系统确认窗口）" }, DEF_DEL] : [s.rec ? DEF_DEL : DEF_ADD] };
    // 等系统确认时：点的那颗转圈，几颗都灰着、点了没反应（正在进行中的那颗，规范第九节），不带悬停
    if (s.pending) {
      const bs = v.btns.some(b => b.act === s.pending) ? v.btns : [s.pending === "add" ? DEF_ADD : DEF_DEL];
      return { ...v, line: "等待系统确认…", btns: bs.map(b => ({ ...b, btip: "", busy: b.act === s.pending, off: true })) };
    }
    if (here) v.line = `已加入 · ${s.rec.at}`;
    else if (part) { v.line = `已加入 ${partName(T, has)}`; v.tip = partTip(T, has, s.rec.at); }
    else if (s.rec) { v.line = "当前排除项为旧位置"; v.tip = `此前加入的是以下位置，撤销将移除它们：\n${s.rec.paths.join("\n")}`; }
    if (s.result) { const R = RESULT[s.result.kind], add = s.result.action === "add"; v.line = R.line(add); v.warn = R.warn; v.tip = R.tip(add); }
    return v;
  }
  const defBtnsHTML = v => v.btns.map(b => `<button type="button" class="ss-btn" data-ss="def" data-act="${b.act}" aria-disabled="${!!b.off}"${b.btip ? ` title="${esc(b.btip)}"` : ""}>`
    + `${b.busy ? `<i data-ic="spinner" class="ss-spin"></i>` : ""}<span>${b.btn}</span></button>`).join("");
  function defBox(s) {
    const v = defView(s);
    return `<div class="ss-db"><i data-ic="lock"></i><span class="ss-ds${v.warn ? " warn" : ""}"${v.tip ? ` title="${esc(v.tip)}"` : ""}>${esc(v.line)}</span>${defBtnsHTML(v)}</div>`;
  }
  // 从联机页隧道报错里的「加入排除项…」跳过来（&flash=def）：框亮一圈强调色、闪两下，光标落到「加入…」上；只闪一次，换分类回来不再闪
  function flashDef() {
    const s = data(), box = root()?.querySelector(".ss-db"); if (!box || s.flashed) return;
    s.flashed = true;
    box.classList.remove("flash"); void box.offsetWidth; box.classList.add("flash");
    box.querySelector(".ss-btn")?.focus({ preventScroll: true });
  }

  // ---- 保留份数（两行：KROWS 的 m 手动、s 定时；每一处都按行找，不拿整页第一个） ----
  const kTxt = n => `${n} 份`;
  const stepTo = (v, d) => (d > 0 ? LAD.find(x => x > v) : [...LAD].reverse().find(x => x < v));
  const kRow = id => root()?.querySelector(`.ss-keep[data-k="${id}"]`);
  const kDirty = K => !K.saving && K.v !== K.base; // 正在存的那一下不算没存
  function keepHTML(s, id) {
    const R = KROWS[id], K = s.k[id], dn = stepTo(K.v, -1) !== undefined, up = stepTo(K.v, 1) !== undefined, dirty = K.v !== K.base;
    return `<div class="ss-f ss-keep${dirty ? " mod" : ""}" data-k="${id}"><div class="ss-lb"><span title="${esc(R.tip(K.v))}">${R.name}</span><i class="ss-dot"></i></div><div class="ss-kr">`
      + `<div class="ss-stp"><button type="button" data-ss="dec" aria-label="减少" aria-disabled="${!dn}" title="${dn ? "减少" : "最少 1 份"}"><i data-ic="minus"></i></button>`
      + `<b class="ss-sv" aria-live="polite">${kTxt(K.v)}</b><button type="button" data-ss="inc" aria-label="增加" aria-disabled="${!up}" title="${up ? "增加" : "最多 1000 份"}"><i data-ic="plus"></i></button></div>`
      + `<div class="ss-pre" role="group" aria-label="快捷预设">${R.presets.map(n => `<button type="button" class="ss-mp${K.v === n ? " on" : ""}" data-kp="${n}">${kTxt(n)}</button>`).join("")}</div>`
      + `<button type="button" class="ss-save${dirty ? " on" : ""}" data-ss="ksave" aria-disabled="${!dirty}"${dirty ? "" : ' title="暂无未保存的修改"'}>保存</button></div></div>`;
  }

  function html(ctx) {
    C = ctx; const s = data(), same = sameDir(rootOf(s, "servers"), rootOf(s, "backups"));
    return `<div class="ss"><section class="ss-col" aria-label="存储位置"><div class="ss-grid">`
      + `<div class="ss-f"><div class="ss-lb"><span title="${esc(DESC.servers)}">服务器存放文件夹</span></div>${pathBox(s, "servers")}</div>`
      + `<div class="ss-f"><div class="ss-lb"><span title="${esc(DESC.backups)}">备份存放文件夹</span><span class="ss-sp"></span>`
      + `<span class="ss-same"${same ? "" : " hidden"} title="${esc(SAME_TIP)}"><i data-ic="warn"></i>服务器与备份共用同一文件夹</span></div>${pathBox(s, "backups")}</div>`
      + `<div class="ss-f"><div class="ss-lb"><span title="${esc(DESC.base)}">程序数据文件夹</span></div>${pathBox(s, "base")}</div>`
      + (VPS() ? `<div class="ss-f"></div>` : `<div class="ss-f ss-def"><div class="ss-lb"><span title="${esc(DEF_TIP(s.base))}">Windows 安全中心排除项</span></div>${defBox(s)}</div>`)
      + `<i class="ss-hr"></i>${KIDS.map(id => keepHTML(s, id)).join("")}</div></section></div>`;
  }

  // =====================================================================================================
  // 只换动了的那一处
  // =====================================================================================================
  function paintPath(w) {
    const r = root(); if (!r) return; const s = data(), box = r.querySelector(`.ss-pb[data-w="${w}"]`); if (!box) return;
    const b = box.querySelector(".ss-pt"), html = pathInner(rootOf(s, w));
    if (b.innerHTML !== html) { // 路径逐项换：旧的往上 5 像素淡掉，新的从下面淡进来
      const tok = b._tok = (b._tok || 0) + 1;
      b.getAnimations().forEach(a => a.cancel());
      b.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { duration: 90, easing: EASE_IN, fill: "forwards" }).onfinish = () => {
        if (b._tok !== tok) return;
        b.innerHTML = html; b.getAnimations().forEach(a => a.cancel());
        b.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: "cubic-bezier(.2, .7, .2, 1)" });
      };
    }
    setTip(box, pathTip(s, w));
    const rs = box.querySelector('[data-ss="reset"]'); if (rs) { setAttr(rs, "aria-disabled", !s[w]); setTip(rs, resetTip(s, w)); }
  }
  function paintSame() {
    const r = root(); if (!r) return; const s = data();
    r.querySelector(".ss-same").hidden = !sameDir(rootOf(s, "servers"), rootOf(s, "backups"));
  }
  function paintDef() {
    const r = root(); if (!r) return; const s = data(), v = defView(s), box = r.querySelector(".ss-db");
    const ln = box.querySelector(".ss-ds");
    if (ln.textContent !== v.line) { // 状态那句逐项换
      ln.getAnimations().forEach(a => a.cancel());
      ln.textContent = v.line; ln.animate([{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: "cubic-bezier(.2, .7, .2, 1)" });
    }
    ln.classList.toggle("warn", v.warn); setTip(ln, v.tip);
    // 框里右边的键（一颗或两颗）：变了才换（键上的悬停由 kit.js 从 title 收走，所以比的是画出来的样子，不比 DOM）
    const want = defBtnsHTML(v);
    if (box._b !== want) { box._b = want; box.querySelectorAll(".ss-btn").forEach(b => b.remove()); box.insertAdjacentHTML("beforeend", want); C.KIT.hydrate(box); }
  }
  function paintKeep(id) {
    const f = kRow(id); if (!f) return; const R = KROWS[id], K = data().k[id];
    const [mi, pl] = f.querySelectorAll(".ss-stp button"), dn = stepTo(K.v, -1) !== undefined, up = stepTo(K.v, 1) !== undefined, dirty = K.v !== K.base;
    const num = f.querySelector(".ss-sv"); if (!num.querySelector(".kit-num")) setText(num, kTxt(K.v)); // 正在框里打字时不动它（打完由 numEdit 放回去，再重画）
    setAttr(mi, "aria-disabled", !dn); setTip(mi, dn ? "减少" : "最少 1 份");
    setAttr(pl, "aria-disabled", !up); setTip(pl, up ? "增加" : "最多 1000 份");
    f.classList.toggle("mod", dirty);
    f.querySelectorAll("[data-kp]").forEach(b => b.classList.toggle("on", +b.dataset.kp === K.v));
    setTip(f.querySelector(".ss-lb > span"), R.tip(K.v));
    const sv = f.querySelector(".ss-save");
    if (!K.saving) { sv.classList.toggle("on", dirty); setAttr(sv, "aria-disabled", !dirty); setTip(sv, dirty ? "" : "暂无未保存的修改"); }
  }

  // 步进中间的数点进去就地打字（kit.js 第 7 条）：1～1000 的整数；不在档位上的也收，之后点加减由 stepTo 往那个方向落到最近一档
  const keepEdit = id => C.KIT.numEdit(kRow(id).querySelector(".ss-sv"),
    { get: () => data().k[id].v, set: n => { data().k[id].v = n; paintKeep(id); }, min: 1, max: 1000, int: true, label: KROWS[id].name });
  // 存一行：草图里装作等了一下请求；存好不弹提示（同详情页「常用」的保存）。返回 Promise：外壳「离开前拦」选了保存时等它落定再走；正在存时再调给同一个
  function saveKeep(id) {
    const K = data().k[id];
    if (K.saving) return K.saving;
    if (K.v === K.base) return Promise.resolve(true);
    const sv = kRow(id)?.querySelector(".ss-save"); if (sv) sv.innerHTML = `${C.KIT.icon("spinner", "ss-spin")}保存`;
    return K.saving = new Promise(ok => setTimeout(() => {
      K.saving = null; K.base = K.v; const b = kRow(id)?.querySelector(".ss-save"); if (b) b.textContent = "保存"; paintKeep(id); ok(true);
    }, 450));
  }
  // 外壳「离开前拦」：选「保存」两行都存（没改的那行直接算成），选「不保存」两行都回到存过的那个数
  const saveAll = () => Promise.all(KIDS.map(saveKeep)).then(r => r.every(Boolean));
  function discardKeep() { if (!S) return; KIDS.forEach(id => { const K = S.k[id]; if (K.saving) return; K.v = K.base; paintKeep(id); }); }

  // =====================================================================================================
  // 改存放文件夹：马上生效，右上角一条带「撤销」的提示（同共用件页那条）
  // =====================================================================================================
  function change(w, value, msg) {
    const s = data(), prev = s[w];
    s[w] = value; paintPath(w); paintSame();
    toast(msg, { label: "撤销", aria: `撤销更改，恢复原${NAME[w]}`, run: () => { s[w] = prev; paintPath(w); paintSame(); } });
  }
  let tbox = null;
  function toast(msg, act) {
    if (!tbox || !tbox.isConnected) { tbox = Object.assign(document.createElement("div"), { id: "ss-toasts" }); tbox.setAttribute("aria-live", "polite"); document.body.appendChild(tbox); }
    const d = document.createElement("div"); d.className = "ss-tst enter";
    d.innerHTML = `<span class="ss-ti"><i data-ic="check"></i></span><span class="ss-tm">${esc(msg)}</span><button type="button" class="ss-tx" data-tx aria-label="关闭提示"><i data-ic="x"></i></button>`
      + `<span class="ss-ta"><button type="button" class="ss-tb" data-ta aria-label="${esc(act.aria)}">${esc(act.label)}</button></span>`;
    C.KIT.hydrate(d); tbox.appendChild(d);
    // 带按钮的停 20 秒（同程序 TOAST_LINGER_MS）；鼠标停在上面时不走，移开以后至少再留 4 秒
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
  }
  // 走的时候往右 16 像素淡掉（0.14 秒），下面的几条补上去（0.32 秒，同共用件页）
  function leaveToast(d) {
    d.classList.remove("enter"); d.classList.add("leave");
    setTimeout(() => {
      const sibs = [...tbox.children].filter(x => x !== d), before = new Map(sibs.map(x => [x, x.getBoundingClientRect().top]));
      d.remove();
      sibs.forEach(x => { const dy = before.get(x) - x.getBoundingClientRect().top; if (Math.abs(dy) > .5) x.animate([{ transform: `translateY(${dy}px)` }, { transform: "none" }], { duration: 320, easing: SLIDE }); });
    }, 140);
  }

  // ---- 排除项：草图里装作等系统确认了一会儿 ----
  function runDef(act) {
    const s = data(); if (s.pending) return;
    s.pending = act; paintDef();
    clearTimeout(s.pt);
    s.pt = setTimeout(() => {
      const kind = DEF_RES[C.QS.get("def") || ""] || "";
      s.pending = "";
      s.result = kind ? { kind, action: act } : null; // 草图参数说的那种没做成：每次都一样
      // 做成了，或者系统里改成了、配置没记下来（unsaved）：照改过以后的样子摆（同程序 parts/defender.js），键跟着换
      if (!kind || kind === "unsaved") s.rec = act === "add" ? { paths: defTargets(s.base), at: fmtAt(new Date()) } : null;
      paintDef();
    }, 1300);
  }

  // =====================================================================================================
  // 事件（绑在这一页的根上）
  // =====================================================================================================
  function onClick(e) {
    const r = root(), s = data(); if (!r) return;
    const kp = e.target.closest("[data-kp]"); if (kp) { const id = kp.closest(".ss-keep").dataset.k; s.k[id].v = +kp.dataset.kp; paintKeep(id); return; } // 快捷预设：只改草稿
    const b = e.target.closest("[data-ss]"); if (!b) return;
    if (b.getAttribute("aria-disabled") === "true") return;
    const w = b.dataset.w;
    switch (b.dataset.ss) {
      case "open": break; // 草图里不打开资源管理器
      case "reset": change(w, "", `已恢复默认${NAME[w]}`); break;
      case "pick": { // 草图里不弹选文件夹的窗口：假装选了下一个
        const cur = rootOf(s, w), next = PICKS[w].find(p => !sameDir(p, cur)) || PICKS[w][0];
        change(w, next, `已更改${NAME[w]}，立即生效`); break;
      }
      case "def": runDef(b.dataset.act); break;
      case "dec": case "inc": {
        const id = b.closest(".ss-keep").dataset.k, K = s.k[id], v = stepTo(K.v, b.dataset.ss === "inc" ? 1 : -1);
        if (v !== undefined) { K.v = v; paintKeep(id); } break;
      }
      case "ksave": saveKeep(b.closest(".ss-keep").dataset.k); break;
    }
  }
  function onKey(e) {
    if ((e.key === "Enter" || e.key === " ") && e.target.matches?.(".ss-pb.pick")) { e.preventDefault(); e.target.click(); }
  }
  // 框里的按钮点了不算点了框（不触发「更改…」）：上面 closest 先找到的是按钮本身，已经分开了

  function mount(ctx) {
    C = ctx; const r = root(); if (!r) return;
    r.addEventListener("click", onClick);
    r.addEventListener("keydown", onKey);
    const s = data();
    KIDS.forEach(id => {
      if (s.k[id].saving) { const sv = kRow(id).querySelector(".ss-save"); sv.innerHTML = `${C.KIT.icon("spinner", "ss-spin")}保存`; } // 换回来时还在存
      keepEdit(id);
    });
    const db = r.querySelector(".ss-db"); if (db) db._b = defBtnsHTML(defView(s)); // 排除项那一行的键是 html() 画的：记下样子，没变就不重画
    alignPre(); document.fonts?.ready.then(() => r.isConnected && alignPre());
    if (C.QS.get("flash") === "def") setTimeout(flashDef, 260); // 等这一页淡进来再闪
  }
  // 两行的「保存」竖着对齐：快捷预设那一排按两行里宽的那个留宽（定时那一行有「168 份」，比手动那一行宽十几像素）
  function alignPre() {
    const ps = [...(root()?.querySelectorAll(".ss-pre") || [])]; ps.forEach(p => { p.style.minWidth = ""; });
    const w = Math.ceil(Math.max(0, ...ps.map(p => p.getBoundingClientRect().width))); ps.forEach(p => { p.style.minWidth = w + "px"; });
  }

  // 离开前拦（kit.js 第 6 条）：只有两行保留份数是要点「保存」的，改了几行算几项；正在存的那一下不算没存（还没画过这一页时 S 是空的，算 0）
  window.SETTINGS_SECS.storage = { html, mount, dirty: () => (S ? KIDS.filter(id => kDirty(S.k[id])).length : 0), save: saveAll, discard: discardKeep };
})();
