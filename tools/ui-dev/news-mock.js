// 仿真后端的「资讯」一段（同 internal/news、ops/catalog/news.go，接口约定见 docs/设计与参考/API.md「资讯」）。server.js 引它。
// 内容是假的：条目照草图 design-system/redesign/news-data.js，正文、说明都是示例；项目 ID、加载器、下载量、更新日期是 2026-12-19 的真数据。
//
// /__mock/state 的 news：{ reset: true 回到初始数据,
//   items: [...] 整份换掉条目（字段同接口；null 还原）, facts: { 项目 ID: {…} } 并进项目信息, icons: true 给真的图标地址（看样子时用，用例里不连外网）,
//   cached: false 本机没有缓存, fetching: true 摆成后台正在取（带 wait 的请求和刷新一直等，直到摆成 false）,
//   fail: "offline" | "bad" 取不到（连不上 / 连上了但内容不能用；空串 = 取得到）, next: [...] 下一次取到时换成这些条目,
//   checkedAt: 上一次取到的时刻, factsFail / fitFail: true 连不上 Modrinth（502） }
// facts 里另有两个只管核对结果的：noVersion: ["1.20.1"] 这几个版本对不上；fit: "client" 直接指定核对出来是哪一种（真后端按项目信息判断的几种，这里没有那些字段）。
// 待装清单读不出来（modCart.loadFail）时核对回 503。真后端刚取过不久再点「刷新」不会真的再取，这里每次都算取了一轮。
// 响应里的 news.calls 是这几个接口被调过的记录（"list"、"list wait"、"refresh"、"projects"、"fit <编号>"）。
"use strict";

const item = (id, kind, title, summary, more) => ({ id, kind, title, summary, updated: "2026-12-19", links: [], loaders: [], members: [], ...more });

const ITEMS = [
  item("topic-fabric", "topic", "Fabric 服务端优化组合", "开新 Fabric 服务器时常一起装的五个模组", { fit: "Fabric", members: ["lithium", "ferrite-core", "krypton", "chunky", "spark"],
    body: "这一组都只需要装在服务端，玩家不用跟着装。建议先装前三个，开服以后用 spark 看还卡在哪里，再决定要不要加别的。\n\n地图要预先生成的，开服前用 Chunky 跑一遍。" }),
  item("topic-paper-start", "topic", "Paper 服务器起步插件", "权限、破坏追查、常用指令和地图预生成", { fit: "Paper、Purpur", members: ["luckperms", "coreprotect", "essentialsx", "chunky"],
    body: "分别解决权限管理、破坏追查、常用指令和地图生成，适合刚建好的生存服务器。\n\n先用 LuckPerms 分好权限组，再决定哪些指令开放给普通玩家。CoreProtect 只能追查安装之后的改动，应在开放服务器之前装好。" }),
  item("lithium", "mod", "Lithium", "通用的服务端性能优化，不改变原版机制", { modrinth: "gvQqBUqZ",
    body: "通用的性能优化模组，改进实体、方块、区块等方面的运算，不改变原版的游戏机制。只装在服务端即可，玩家无需安装。\n\n### 适合\n- 大多数 Fabric、NeoForge 服务器\n- 红石和生电玩法较多、对原版机制有要求的服务器\n\n### 注意\n- 和其他修改同一部分逻辑的优化模组一起用时，先看双方的兼容说明\n- 发现和原版不一致的行为，可到项目的问题追踪页反馈" }),
  item("ferrite-core", "mod", "FerriteCore", "降低内存占用，大型整合包效果明显", { modrinth: "uXXizFIs",
    body: "减少游戏运行时的内存占用。模组越多效果越明显，内存紧张的服务器可以优先装。服务端和客户端各装各的，互不依赖。" }),
  item("krypton", "mod", "Krypton", "优化网络部分，减轻玩家多时的开销", { modrinth: "fQEb0iXm",
    body: "优化服务器的网络传输部分，在线人数较多时减轻网络方面的开销。只有 Fabric 版。" }),
  item("chunky", "modplugin", "Chunky", "开服前预生成地图区块", { modrinth: "fALzjamp", links: [{ label: "使用说明（英文）", url: "https://github.com/pop4959/Chunky/wiki" }],
    body: "预先生成指定范围内的地图区块，减少玩家跑图时的卡顿。模组版和插件版都有。\n\n### 用法\n1. 设定中心和半径：`chunky center 0 0`、`chunky radius 5000`\n2. 开始生成：`chunky start`，中途可用 `chunky pause` 暂停\n\n### 注意\n- 生成期间 CPU 和硬盘占用较高，尽量在没人在线时运行\n- 半径越大，存档越大" }),
  item("spark", "mod", "spark", "找出卡顿来源的性能分析工具", { modrinth: "l6YH9Als", body: "记录一段时间内服务器各部分的耗时，生成网页报告，用来找出卡顿的来源。\n\n常用指令：`spark profiler start` 开始记录，过一会儿 `spark profiler stop` 停止并得到报告链接。" }),
  item("luckperms", "modplugin", "LuckPerms", "按权限组管理玩家能用的指令", { modrinth: "Vebnzrzj", links: [{ label: "官方文档", url: "https://luckperms.net/wiki/Home" }],
    body: "按权限组管理玩家能用哪些指令和功能。自带网页编辑器（`lp editor`），不用手改配置文件。模组版和插件版都有。" }),
  item("coreprotect", "plugin", "CoreProtect", "方块记录与回滚", { modrinth: "Lu3KuzdV",
    body: "记录方块的放置、破坏和箱子存取，可以按玩家、时间和范围查询与回滚，被人恶意破坏以后能恢复。\n\n常用指令：`co inspect` 查看某个方块的记录，`co rollback` 回滚。" }),
  item("essentialsx", "plugin", "EssentialsX", "/home、/tpa 等常用指令合集", { modrinth: "hXiIvTyT", body: "提供 `/home`、`/tpa`、`/spawn`、`/msg` 等常用指令和一套简单的经济系统，适用于 Paper、Spigot。" }),
  item("viaversion", "modplugin", "ViaVersion", "让新版本客户端进入旧版本服务器", { modrinth: "P1OZGk5p", body: "让较新版本的客户端连接较旧版本的服务器。反方向（旧客户端连新服务器）还要再装 ViaBackwards。" }),
  item("geyser", "modplugin", "Geyser", "让基岩版玩家加入 Java 版服务器", { modrinth: "wKkoqHrH", links: [{ label: "安装说明（英文）", url: "https://geysermc.org/wiki/geyser/setup/" }],
    body: "让基岩版（手机、主机、Windows 版）玩家加入 Java 版服务器。配合 Floodgate，基岩版玩家不需要 Java 版账号也能进。\n\n### 注意\n- 基岩版走 UDP，联机时要另外放行一个 UDP 端口" }),
  item("skinsrestorer", "modplugin", "SkinsRestorer", "离线服也能显示和更换皮肤", { modrinth: "TsLS8Py5", body: "离线模式下玩家的皮肤会显示成默认皮肤，装上以后玩家可以自己设置皮肤。" }),
  item("authmereloaded", "plugin", "AuthMeReloaded", "离线服的注册与登录", { modrinth: "9js4IEHC", body: "离线模式服务器的注册与登录插件，防止别人冒用玩家名进服。" }),
  item("vault", "plugin", "Vault", "经济、权限类插件依赖的接口", { url: "https://dev.bukkit.org/projects/vault", loaders: ["paper", "spigot", "bukkit"], links: [{ label: "源码", url: "https://github.com/MilkBowl/Vault" }],
    body: "许多经济、权限、聊天类插件都依赖它，本身没有看得见的功能。Modrinth 上没有收录，要从项目页下载，再放进服务器的 `plugins` 文件夹。" }),
  item("guide-aikar", "guide", "Paper 推荐的 JVM 启动参数", "Paper 官方文档 · 英文", { lang: "en", url: "https://docs.papermc.io/paper/aikars-flags",
    body: "Paper 官方文档里推荐的一组 JVM 启动参数（针对 G1 垃圾回收器的调优），用来减少卡顿。\n\n在 MineDeck 里，这些参数填在服务器的「设置 → 启动与内存」的额外参数里，内存大小不用在这里写。" }),
  item("guide-usage", "guide", "Minecraft 使用准则", "开收费服务器之前要读的规定", { lang: "zh", url: "https://www.minecraft.net/zh-hans/usage-guidelines", body: "Mojang 关于服务器收费范围的规定，例如不能出售影响游戏平衡的物品。打算收费或接受赞助之前应先读一遍。" }),
  item("guide-opt", "guide", "服务器优化指南", "社区维护 · 英文", { lang: "en", url: "https://github.com/YouHaveTrouble/minecraft-optimization", body: "社区维护的服务器优化指南，逐项解释 Paper、Purpur 等配置文件里和性能有关的选项，以及推荐的取值。" }),
  item("guide-minedeck", "guide", "MineDeck 文档中心", "开服、联机、备份和常见问题", { lang: "zh", url: "https://minedeck.cn/docs/", body: "MineDeck 自己的使用文档：第一次开服、和朋友联机、备份与还原，以及常见问题。" }),
];

// 项目 ID → [加载器, 累计下载, 最近更新, 图标文件]
const FACTS = {
  gvQqBUqZ: [["fabric", "neoforge", "quilt"], 152925564, "2026-12-17", "bcc8686c13af0143adf4285d741256af824f70b7_96.webp"],
  uXXizFIs: [["fabric", "forge", "neoforge", "quilt"], 176381108, "2026-03-24", "222a126f26f8f9ae1eb339f3b767677f18bff31f_96.webp"],
  fQEb0iXm: [["fabric"], 47456301, "2026-12-10", "3ea60899d060a9286e03b87bfa9e71d0cbe2dde7_96.webp"],
  fALzjamp: [["bukkit", "fabric", "folia", "forge", "neoforge", "paper", "spigot", "sponge"], 21540972, "2026-12-18", "e1954413665e57b7bae1feef44eda530270c7d47_96.webp"],
  l6YH9Als: [["fabric", "forge", "neoforge", "quilt"], 25601902, "2026-12-10", "61a777dd08a8447ac93e8b6372e6d27d48cd1e1a_96.webp"],
  Vebnzrzj: [["bukkit", "bungeecord", "fabric", "folia", "forge", "neoforge", "paper", "spigot", "velocity", "waterfall"], 3302086, "2026-12-10", "90943902cc650e95b167265b8f2d7c893f82c8f4_96.webp"],
  Lu3KuzdV: [["bukkit", "folia", "paper", "purpur", "spigot"], 648685, "2026-12-09", "b2c4b7b0033ab09cc166f2848003ef3a02c70a83.png"],
  hXiIvTyT: [["bukkit", "paper", "spigot"], 1010354, "2026-05-31", "e621675be1d0421b43b65ab8082507532d937009_96.webp"],
  P1OZGk5p: [["bungeecord", "fabric", "folia", "paper", "sponge", "velocity"], 3793789, "2026-12-17", "ad14260a7308dc9e4c3385f3f6b5bdabfe17f295_96.webp"],
  wKkoqHrH: [["bungeecord", "fabric", "neoforge", "paper", "spigot", "velocity"], 1658652, "2026-12-18", "6e8e781d5669ecef9e19a73b5c2eed060d6f73e7_96.webp"],
  TsLS8Py5: [["bukkit", "bungeecord", "fabric", "folia", "neoforge", "paper", "purpur", "spigot", "velocity", "waterfall"], 1942425, "2026-12-10", "a23c71312561d40d0e182d88585b71be9b5e8d81.webp"],
  "9js4IEHC": [["bukkit", "bungeecord", "folia", "paper", "spigot", "velocity"], 216938, "2026-09-03", "bf0d2fab801281ec57a1a0d80b0e5f4e6cb92af1_96.webp"],
};

const FAIL = {
  offline: "minedeck.cn：dial tcp: lookup minedeck.cn: no such host；raw.githubusercontent.com：context deadline exceeded",
  bad: "minedeck.cn：HTTP 404；raw.githubusercontent.com：内容不是合法的 JSON",
};

function newNewsState() {
  return { items: null, facts: {}, icons: false, cached: true, fetching: false, fail: "", next: null, checkedAt: new Date(Date.now() - 40 * 60e3).toISOString(), factsFail: false, fitFail: false, calls: [] };
}

function newsMockState(state, b) {
  if (b.reset) state.news = newNewsState();
  const { reset, ...rest } = b;
  Object.assign(state.news, rest);
}

const all = n => (n.cached ? n.items || ITEMS : []);
// failed 在正在取的时候不给（同 Service.state）
const view = n => ({ items: all(n), checkedAt: n.cached ? n.checkedAt : "", fetching: !!n.fetching, ...(n.fail && !n.fetching ? { failed: FAIL[n.fail], ...(n.fail === "offline" ? { offline: true } : {}) } : {}) });

// 一轮取完：取到了就换上新内容、记时刻
function land(n) {
  if (n.fail) return;
  if (n.next) { n.items = n.next; n.next = null; }
  n.cached = true;
  n.checkedAt = new Date().toISOString();
}

const settled = async (n, res) => { while (n.fetching && !res.destroyed) await new Promise(r => setTimeout(r, 20)); };

function factsOf(n) {
  const out = {};
  for (const it of all(n)) {
    if (!it.modrinth) continue;
    const f = FACTS[it.modrinth], own = n.facts[it.modrinth];
    if (!f && !own) continue;
    out[it.modrinth] = { loaders: f ? f[0] : [], downloads: f ? f[1] : 0, ...(f ? { updated: f[2] } : {}), ...(f && n.icons ? { icon: `https://cdn.modrinth.com/data/${it.modrinth}/${f[3]}` } : {}), ...own };
  }
  return out;
}

const MOD_L = ["fabric", "forge", "neoforge", "quilt"];
const ACCEPT = { fabric: ["fabric"], banner: ["fabric"], forge: ["forge"], mohist: ["forge"], neoforge: ["neoforge"], paper: ["paper", "spigot", "bukkit"], purpur: ["paper", "spigot", "bukkit"],
  leaves: ["paper", "spigot", "bukkit"], folia: ["paper", "spigot", "bukkit"], velocity: ["velocity"], waterfall: ["waterfall", "bungeecord"] };
// 装不装得上（同 catalog.fitOf，只按加载器；版本对不上的用 facts 里的 noVersion: ["1.20.1"] 摆）
function fitOf(f, srv) {
  const acc = ACCEPT[srv.core];
  if (!acc) return srv.core === "vanilla" ? "vanilla" : "other";
  if (!f) return "missing";
  if (f.fit) return f.fit;
  const mods = MOD_L.includes(acc[0]);
  if (f.loaders.some(l => acc.includes(l))) return mods && (f.noVersion || []).includes(srv.mc) ? "version" : "ok";
  if (srv.core === "velocity" || srv.core === "waterfall") return "proxy";
  if (mods) return f.loaders.some(l => MOD_L.includes(l)) ? "loader" : "mod-only";
  return f.loaders.some(l => !MOD_L.includes(l)) ? "loader" : "plugin-only";
}

// { ok, err } 是 server.js 的两个回话函数；cartOf(名字) 给那台服务器待装清单里的项目，cartUnread() 是清单的存档读不出来时的说法
async function newsHandler(state, req, res, p, m, u, { ok, err, cartOf, cartUnread }) {
  const n = state.news, q = u.searchParams;
  if (p === "/api/news" && m === "GET") {
    const wait = q.get("wait") === "1";
    n.calls.push(wait ? "list wait" : "list");
    if (wait && n.fetching) { await settled(n, res); land(n); }
    return ok(res, view(n));
  }
  if (p === "/api/news/refresh" && m === "POST") {
    n.calls.push("refresh");
    await settled(n, res);
    land(n);
    return ok(res, view(n));
  }
  if (p === "/api/news/projects" && m === "GET") {
    n.calls.push("projects");
    if (n.factsFail) return err(res, 502, "连不上 Modrinth：context deadline exceeded");
    return ok(res, { projects: factsOf(n) });
  }
  if (p === "/api/news/fit" && m === "GET") {
    const id = q.get("id") || "", it = all(n).find(x => x.id === id);
    n.calls.push("fit " + id);
    const list = !it ? [] : (it.kind === "topic" ? it.members.map(k => all(n).find(x => x.id === k)) : [it]).filter(x => x && x.modrinth);
    if (!list.length) return err(res, 404, "没有这一条，或者它不能加入待装清单");
    const unread = cartUnread();
    if (unread) return err(res, 503, unread.raw, unread.hint);
    if (n.fitFail) return err(res, 502, "连不上 Modrinth：context deadline exceeded");
    const facts = factsOf(n);
    return ok(res, { servers: state.instances.map(s => ({ name: s.name, core: s.core, mc: s.mc,
      items: list.map(x => ({ id: x.id, fit: cartOf(s.name).some(c => c.projectId === x.modrinth) ? "cart" : fitOf(facts[x.modrinth], s) })) })) });
  }
  return err(res, 404, "没有这个接口：" + p);
}

module.exports = { newNewsState, newsMockState, newsHandler };
