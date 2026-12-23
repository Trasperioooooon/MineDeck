// 「资讯」草图的脚本（12-19 第一稿）。参数和画了什么写在 news.html 开头，方案在 docs/计划/2026-12-19-资讯板块-方案.md。
// 正文用程序现成的受限 Markdown 渲染器（internal/web/ui/next/js/lib/md.js）：先把整段转义成文本再认写法，链接只认 http(s)，不出图片。
// 动效照规范第七节：选中框单独一块滑过去；右边封面、正文、底下一条逐项换；换分类、搜索时列表一批换；只给看得见的做。

import { render as md } from "../../internal/web/ui/next/js/lib/md.js";
import { ITEMS, SERVERS } from "./news-data.js";

await window.KIT_READY;

const QS = new URLSearchParams(location.search);
const pick = (k, list, d) => (list.includes(QS.get(k)) ? QS.get(k) : d);
const S = {
  view: pick("view", ["news", "entry"], "news"),
  entry: pick("entry", ["toolbox", "dock"], "toolbox"),
  host: pick("host", ["win", "linux", "embed"], "win"),
  st: pick("st", ["loading", "stale", "never"], ""),
  kind: pick("kind", ["all", "mod", "plugin", "guide"], "all"),
  q: "",
  sel: "",
  cart: new Map(), // 服务器名 -> Set(条目 id)：草图里的待装清单
  res: new Map(), // 条目 id -> 加入以后那一条上写的结果
  read: new Set(), // 看过的（名字前的小点不再出）
  updated: "12-19 09:30",
};
const esc = s => String(s ?? "").replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const ic = (n, cls = "") => KIT.icon(n, cls);
const byId = id => ITEMS.find(x => x.id === id);
const EASE_IN = "cubic-bezier(.4, 0, 1, 1)", EASE_OUT = "cubic-bezier(.2, .7, .2, 1)";
const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
const servers = () => (S.host === "win" ? SERVERS.win : SERVERS.vps);

// ---------- 类别、加载器、显示用的小函数 ----------
// 类别颜色借核心头像的固定色（同工具箱入口的卡）：专题 Purpur 紫、模组 NeoForge 橙、插件 Waterfall 蓝、两样都有 Fabric 沙色、教程原版绿
const KIND = {
  topic: { label: "专题", kinds: ["topic"], c: "#9b6bc7" },
  mod: { label: "模组", kinds: ["mod"], c: "#d0743a" },
  plugin: { label: "插件", kinds: ["plugin"], c: "#3f7fc7" },
  modplugin: { label: "模组 / 插件", kinds: ["mod", "plugin"], c: "#a08a5a" },
  link: { label: "插件", kinds: ["plugin"], c: "#3f7fc7" },
  guide: { label: "教程", kinds: ["guide"], c: "#5b8c3a" },
};
const LOADER = { fabric: "Fabric", neoforge: "NeoForge", forge: "Forge", quilt: "Quilt", paper: "Paper", purpur: "Purpur", folia: "Folia", spigot: "Spigot", bukkit: "Bukkit",
  velocity: "Velocity", waterfall: "Waterfall", bungeecord: "BungeeCord", sponge: "Sponge" };
const ORDER = Object.keys(LOADER);
const loadersOf = it => (it.mr ? it.mr.loaders : it.loaders || []);
const loaderText = ls => {
  const a = [...ls].sort((x, y) => ORDER.indexOf(x) - ORDER.indexOf(y)).map(l => LOADER[l] || l);
  return a.length > 4 ? a.slice(0, 4).join(" · ") + " 等" : a.join(" · ");
};
// 下载数的写法同程序 mod-cart 的 fmtDownloads
const fmtDl = n => (n >= 1e8 ? `${+(n / 1e8).toFixed(1)} 亿` : n >= 1e4 ? `${Math.round(n / 1e4)} 万` : String(n));
const host = u => { try { return new URL(u).host; } catch { return ""; } };
// 没有图时的首字母瓦片：十种深色之一（同程序 --mod-hue-0 … 9），按名字算
const HUES = ["#804c3d", "#78623a", "#546b3b", "#3b6e4c", "#386b64", "#386070", "#3d5378", "#574478", "#704070", "#783d5b"];
const hueOf = k => { let s = 0; for (const ch of String(k)) s += ch.charCodeAt(0); return HUES[s % 10]; };

function tile(it, size = "") {
  const cls = "tile" + (size ? " " + size : "");
  if (it.kind === "topic") return `<span class="${cls}" style="--h:${HUES[7]}">${ic("list")}</span>`;
  if (it.kind === "guide") return `<span class="${cls}" style="--h:${HUES[3]}">${ic("doc")}</span>`;
  const first = esc((it.title.replace(/^[^A-Za-z]*\s?/, "")[0] || it.title[0] || "?").toUpperCase());
  if (it.mr && it.mr.icon) return `<span class="${cls} img" style="--h:${hueOf(it.id)}">${first}<img src="${esc(it.mr.icon)}" alt="" loading="lazy"></span>`;
  return `<span class="${cls}" style="--h:${hueOf(it.id)}">${first}</span>`;
}
// 图标取不到（离线看草图）时退回首字母瓦片，同程序
function tileFallback(box) {
  for (const img of box.querySelectorAll(".tile img")) {
    if (img._fb) continue; img._fb = true;
    const drop = () => { img.parentNode?.classList.remove("img"); img.remove(); };
    if (img.complete && !img.naturalWidth) drop(); else img.addEventListener("error", drop);
  }
}

// ---------- 能不能装到某台服务器（草图只按 Modrinth 上标的加载器判断；程序里照现有搜索接口的 exact.reason，版本也核对） ----------
const ACCEPT = { fabric: ["fabric"], neoforge: ["neoforge"], forge: ["forge"], paper: ["paper", "spigot", "bukkit"], purpur: ["purpur", "paper", "spigot", "bukkit"],
  leaves: ["paper", "spigot", "bukkit"], folia: ["folia"], velocity: ["velocity"], waterfall: ["waterfall", "bungeecord"] };
const MOD_L = ["fabric", "neoforge", "forge", "quilt"], PLUGIN_L = ["paper", "purpur", "folia", "spigot", "bukkit", "sponge"];
function fit(it, srv) {
  const acc = ACCEPT[srv.core];
  if (!acc) return { ok: false, why: srv.core === "vanilla" ? "原版服务器无法安装模组或插件" : "核心为「其他」时不支持从 Modrinth 安装" };
  const ls = loadersOf(it);
  if (ls.some(l => acc.includes(l))) return { ok: true };
  if (srv.core === "velocity" || srv.core === "waterfall") return { ok: false, why: "代理端只能安装代理端插件" };
  const srvPlugin = ["paper", "purpur", "leaves", "folia"].includes(srv.core);
  if (srvPlugin && !ls.some(l => PLUGIN_L.includes(l))) return { ok: false, why: `这台使用 ${srv.label} 核心，只能安装插件` };
  if (!srvPlugin && !ls.some(l => MOD_L.includes(l))) return { ok: false, why: `这台使用 ${srv.label} 核心，只能安装模组` };
  return { ok: false, why: `没有适用于 ${srv.label} 的版本` };
}
const inCart = (srv, id) => !!S.cart.get(srv.name)?.has(id);

// ---------- 列表 ----------
const visible = () => ITEMS.filter(it => {
  if (S.kind !== "all" && !KIND[it.kind].kinds.includes(S.kind)) return false;
  if (S.q) {
    const q = S.q.toLowerCase();
    if (!it.title.toLowerCase().includes(q) && !it.summary.toLowerCase().includes(q)) return false;
  }
  return true;
});
const rowHTML = it => `<div class="nw-row${it.id === S.sel ? " on" : ""}" data-id="${it.id}" role="option" tabindex="-1" aria-selected="${it.id === S.sel}">${tile(it)}`
  + `<div class="tx"><div class="t">${it.unread && !S.read.has(it.id) ? `<span class="dot-new"></span>` : ""}<span class="nm">${esc(it.title)}</span></div>`
  + `<div class="s">${esc(it.summary)}</div></div><span class="kd">${KIND[it.kind].label}</span></div>`;
const noneHTML = () => `<div class="nw-none">没有符合条件的内容${S.q ? `<a data-act="clear">清除搜索</a>` : ""}</div>`;

// ---------- 右边三块 ----------
function coverHTML(it) {
  const k = KIND[it.kind];
  const meta = it.kind === "topic" ? `专题 · 适用于 ${esc(it.fit)}` : it.kind === "guide" ? `教程 · ${esc(it.lang)}` : `${k.label} · ${esc(loaderText(loadersOf(it)))}`;
  const kvs = it.mr ? `<div class="kvs"><div class="kv"><b>${fmtDl(it.mr.dl)}</b><span>累计下载</span></div><div class="kv"><b>${it.mr.upd.slice(5)}</b><span>最近更新</span></div></div>` : "";
  return `${tile(it, "big")}<div class="ctx"><div class="ct">${esc(it.title)}</div><div class="cm">${meta}</div></div>${kvs}`;
}
function bodyHTML(it) {
  const demo = `<span class="demo">${it.kind === "guide" ? "示例说明" : it.kind === "topic" ? "示例专题" : "示例短评"}</span>`;
  const mems = it.kind !== "topic" ? "" : `<div class="mems">${it.members.map(id => {
    const m = byId(id);
    return m ? `<div class="mem" data-go="${m.id}">${tile(m, "sm")}<div class="tx"><div class="t">${esc(m.title)}</div><div class="s">${esc(m.summary)}</div></div>${ic("chevronRight", "go")}</div>` : "";
  }).join("")}</div>`;
  return `<div class="bdy">${demo}<div class="md">${md(it.body)}</div>${mems}</div>`;
}
// 外链只放图标、悬停说去哪个站（规范第十节）：Modrinth 项目页用程序里「在 Modrinth 查看」那个图标，文档类用文档图标，免得两颗一样的并排
const extBtn = (url, tip, icn = "share") => `<a class="ib" href="${esc(url)}" target="_blank" rel="noopener noreferrer" data-tip="${esc(tip)}" aria-label="${esc(tip.split("\n")[0])}">${ic(icn)}</a>`;
function stripHTML(it) {
  const main = (it.links || []).find(l => l.main);
  let left = main ? `<span class="dom">${esc(host(main.url))}</span>` : "";
  if (it.mr) left += extBtn(`https://modrinth.com/project/${it.mr.slug}`, "在 Modrinth 查看介绍");
  for (const l of (it.links || []).filter(l => !l.main)) left += extBtn(l.url, `${l.label}\n${host(l.url)}`, "doc");
  const r = S.res.get(it.id);
  const res = !r ? "" : `<span class="res"${r.skipped ? ` data-tip="${esc(r.skipped)}"` : ""}>${ic("check")}<span class="nmq">${esc(r.text)}</span>`
    + `<a data-goto="${esc(r.core)}">前往安装</a></span>`;
  const btn = it.kind === "guide" || it.kind === "link"
    ? `<a class="pbtn" href="${esc(main.url)}" target="_blank" rel="noopener noreferrer">${ic("share")}${it.kind === "guide" ? "打开教程" : "打开项目页"}</a>`
    : `<button type="button" class="pbtn" data-act="add" aria-haspopup="menu">${ic("plus")}${it.kind === "topic" ? "全部加入待装清单…" : "加入待装清单…"}</button>`;
  return `${left}<span class="sp"></span>${res}${btn}`;
}

// ---------- 整页 ----------
function newsHTML() {
  if (S.st === "never") {
    return `<h1 class="q">资讯</h1><div class="nw-panel state"><div class="nw-state"><span class="ic">${ic("globe")}</span>`
      + `<h3 data-tip="minedeck.cn 和 GitHub 都连不上，本机也还没有缓存">暂时无法获取资讯</h3>`
      + `<button type="button" class="pbtn btn2" data-act="retry">${ic("refresh")}重试</button></div></div>`;
  }
  const loading = S.st === "loading";
  const it = byId(S.sel);
  const segs = [["all", "全部"], ["mod", "模组"], ["plugin", "插件"], ["guide", "教程"]];
  const rows = loading
    ? Array.from({ length: 6 }, () => `<div class="nw-row skel"><span class="tile"></span><div class="tx"><div class="sk-bar" style="width:46%;height:12px"></div><div class="sk-bar" style="width:78%;height:10px;margin-top:7px"></div></div></div>`).join("")
    : (visible().map(rowHTML).join("") || noneHTML());
  const foot = loading
    ? `<div class="nw-foot"><span class="upd">正在获取</span><span class="sp"></span><span class="ib" aria-hidden="true">${ic("spinner", "busy")}</span></div>`
    : `<div class="nw-foot${S.st === "stale" ? " stale" : ""}"><span class="upd"${S.st === "stale" ? ` data-tip="这次没有取到最新内容（连不上 minedeck.cn 和 GitHub），显示的是本机缓存"` : ""}><span class="wd"></span>更新于 ${S.updated}</span>`
      + `<span class="sp"></span><button type="button" class="ib" data-act="refresh" data-tip="刷新" aria-label="刷新">${ic("refresh")}</button></div>`;
  const right = loading
    ? `<div class="nw-col nw-cover cover" style="--c:#7a8aa0"><span class="tile big skel-t"></span><div class="ctx"><div class="sk-bar" style="width:180px;height:18px"></div><div class="sk-bar" style="width:240px;height:11px;margin-top:9px"></div></div></div>`
      + `<div class="nw-col nw-body"><div class="lwrap" id="bw"><div class="list" id="bl"><div class="sk-bar" style="width:62%;height:11px;margin-top:6px"></div><div class="sk-bar" style="width:88%;height:11px;margin-top:12px"></div><div class="sk-bar" style="width:74%;height:11px;margin-top:12px"></div></div><div class="thumb"></div></div></div>`
      + `<div class="nw-col nw-strip"></div>`
    : `<div class="nw-col nw-cover cover" id="cv" style="--c:${KIND[it.kind].c}">${coverHTML(it)}</div>`
      + `<div class="nw-col nw-body"><div class="lwrap" id="bw"><div class="list" id="bl">${bodyHTML(it)}</div><div class="thumb"></div></div></div>`
      + `<div class="nw-col nw-strip" id="st">${stripHTML(it)}</div>`;
  return `<h1 class="q">资讯</h1><div class="nw-panel">`
    + `<div class="nw-col nw-left">`
    + `<div class="pseg" id="seg" role="tablist">${segs.map(([k, l]) => `<span data-k="${k}" role="tab" class="${S.kind === k ? "on" : ""}">${l}</span>`).join("")}<i class="sgl"></i></div>`
    + `<label class="srch" id="srch">${ic("search")}<input id="q" placeholder="搜索" autocomplete="off" spellcheck="false" aria-label="搜索资讯"${loading ? " disabled" : ""}>`
    + `<button type="button" class="clr" data-act="clear" aria-label="清除搜索">${ic("x")}</button></label>`
    + `<div class="lwrap" id="lw"><div class="list" id="ll" role="listbox" aria-label="资讯"><div class="nw-rows" id="rows"><i class="nw-sel"></i>${rows}</div></div><div class="thumb"></div></div>`
    + foot + `</div>` + right + `</div>`;
}

const TOOLS = [
  { id: "skin", title: "离线皮肤包生成", tag: "客户端资源包", ico: "player", c: "#5b8c3a", href: "toolbox.html?tool=skin",
    desc: "将离线服务器玩家的皮肤 PNG 打包为客户端资源包，支持按玩家名离线 UUID 映射默认皮肤，或按顺序替换。" },
  { id: "mrpack", title: "导出 Modrinth 整合包", tag: ".mrpack 分享包", ico: "package", c: "#d0743a", href: "toolbox.html?tool=mrpack",
    desc: "将模组与配置打包为标准 .mrpack 整合包；支持从已有模组服务器直接导出，或自选模组并由 MineDeck 自动补全前置。" },
  { id: "serverpack", title: "整合包转服务端包", tag: "自动识别客户端模组", ico: "server", c: "#4f6a8f", href: "",
    desc: "将客户端整合包转换为服务端包：识别只在客户端使用的模组并默认禁用，去除光影、纯资源包等客户端文件；可先开服验证，再下载或直接导入为服务器。" },
  { id: "news", title: "资讯", tag: "模组、插件与开服教程", ico: "news", c: "#9b6bc7", href: "",
    desc: "MineDeck 整理的模组、插件介绍和开服教程，内容随官网更新；模组和插件可以直接加入服务器的待装清单。" },
];
function entryHTML() {
  const list = S.entry === "dock" ? TOOLS.slice(0, 3) : TOOLS;
  const n = ITEMS.filter(x => x.unread && !S.read.has(x.id)).length;
  return `<h1 class="q">工具箱</h1><div class="tools${list.length === 3 ? " n3" : ""}">${list.map(t =>
    `<a class="tool" href="${t.href || "#"}" data-tool="${t.id}" style="--c:${t.c}" data-tip="${esc(t.desc)}"><div class="cover">${ic(t.ico)}</div>`
    + `<div class="t">${esc(t.title)}${t.id === "news" && n ? `<span class="dot-new" data-tip="${n} 条新内容"></span>` : ""}</div><div class="s">${esc(t.tag)}</div></a>`).join("")}</div>`;
}

function dockHTML() {
  const keep = new URLSearchParams([...QS].filter(([k]) => ["theme", "scheme", "accent"].includes(k))).toString();
  const href = p => p + (keep ? "?" + keep : "");
  const on = S.view === "news" && S.entry === "dock" ? "news" : "toolbox";
  const unread = ITEMS.some(x => x.unread && !S.read.has(x.id));
  return `<a class="home" href="${href("home.html")}" aria-label="服务器（主页）" data-cap="服务器"><img src="../../internal/web/ui/img/logo-20.png" alt=""></a>`
    + `<a class="${on === "toolbox" ? "on" : ""}" href="#" data-nav="toolbox" aria-label="工具箱" data-cap="工具箱">${ic("toolbox")}</a>`
    + (S.entry === "dock" ? `<a class="${on === "news" ? "on" : ""}" href="#" data-nav="news" aria-label="资讯" data-cap="资讯">${ic("news")}${unread ? `<span class="cdot"></span>` : ""}</a>` : "")
    + `<a href="${href("settings.html")}" aria-label="设置" data-cap="设置">${ic("gear")}</a>`
    + `<a class="ai" href="${href("assistant.html")}" aria-label="AI 助手" data-cap="AI 助手">${ic("sparkle")}</a>`
    + `<a class="new" href="${href("wizard.html")}" aria-label="新建服务器" data-cap="新建服务器">${ic("plus")}</a>`;
}

// 草图切换条：点了换地址参数、整页重开（草图专用，定了就删）
function simHref(k, v, dflt) {
  const q = new URLSearchParams(location.search);
  if (v === dflt) q.delete(k); else q.set(k, v);
  if (k !== "st") { q.delete("menu"); }
  const s = q.toString();
  return s ? "?" + s : location.pathname;
}
function simHTML() {
  const a = (k, v, dflt, cur, label) => `<a href="${simHref(k, v, dflt)}" class="${cur === v ? "on" : ""}">${label}</a>`;
  document.getElementById("sk").innerHTML = `<b>页面</b>${a("view", "news", "news", S.view, "资讯")}${a("view", "entry", "news", S.view, "工具箱入口")}<i></i>`
    + `<b>入口</b>${a("entry", "toolbox", "toolbox", S.entry, "放工具箱")}${a("entry", "dock", "toolbox", S.entry, "放胶囊")}<i></i>`
    + `<b>环境</b>${a("host", "win", "win", S.host, "Windows")}${a("host", "linux", "win", S.host, "Linux 浏览器")}${a("host", "embed", "win", S.host, "云服务器框")}`;
  document.getElementById("sk2").innerHTML = `<b>状态</b>${a("st", "", "", S.st, "正常")}${a("st", "loading", "", S.st, "首次加载")}${a("st", "stale", "", S.st, "离线有缓存")}${a("st", "never", "", S.st, "离线无缓存")}`
    + `<i></i><span class="note">文字均为示例</span>`;
}

// ---------- 画 ----------
function render() {
  const page = document.getElementById("page");
  page.className = "page v-" + S.view;
  page.innerHTML = S.view === "entry" ? entryHTML() : newsHTML();
  document.getElementById("cap").innerHTML = dockHTML();
  tileFallback(page);
  if (S.view === "news" && S.st !== "never") after(false);
}
function after(animate) {
  placeSeg(animate);
  placeSel(false);
  scrollbar(document.getElementById("lw"));
  scrollbar(document.getElementById("bw"));
  const q = document.getElementById("q"); if (q) q.value = S.q;
}

// 分段的选中块挪到选中的那一格
function placeSeg(animate) {
  const el = document.getElementById("seg"); if (!el) return;
  const hl = el.querySelector(".sgl"), on = el.querySelector("span.on"); if (!hl || !on) return;
  if (!animate) hl.style.transition = "none";
  hl.style.transform = `translateX(${on.offsetLeft - 3}px)`; hl.style.width = on.offsetWidth + "px";
  if (!animate) { void hl.offsetWidth; hl.style.transition = ""; }
}
// 列表的选中框：单独一块，滑到选中的那一行；选中的不在列表里时淡掉
function placeSel(animate) {
  const box = document.getElementById("rows"); if (!box) return;
  const sel = box.querySelector(".nw-sel"), row = box.querySelector(`.nw-row[data-id="${CSS.escape(S.sel)}"]`);
  sel.classList.toggle("gone", !row);
  if (!row) return;
  if (!animate || reduced()) sel.style.transition = "none";
  sel.style.transform = `translateY(${row.offsetTop}px)`;
  if (!animate || reduced()) { void sel.offsetWidth; sel.style.transition = ""; }
}

// 细滚动条（照 toolbox.html 的 scrollbar）：跟着内容算长短和位置，能拖；上下有没露出来的就渐隐
function scrollbar(w) {
  if (!w) return;
  const l = w.querySelector(".list"), t = w.querySelector(".thumb");
  const paint = () => {
    const ch = l.clientHeight, sh = l.scrollHeight, st = l.scrollTop;
    w.classList.toggle("fits", sh <= ch + 1);
    w.classList.toggle("can-up", st > 2);
    w.classList.toggle("can-down", st + ch < sh - 2);
    const h = Math.max(28, ch * ch / sh);
    t.style.height = h + "px";
    t.style.top = (sh > ch ? st / (sh - ch) * (ch - h) : 0) + "px";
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
  new ResizeObserver(paint).observe(l);
  paint();
}

// 逐项换（照 toolbox.html 的 swapItems）：旧的几样一样一样淡出（0.09 秒，反着挪 5），新的一样一样淡进来（0.22 秒，从方向那侧挪 5），错开 22 毫秒
function swapItems(box, html, dir, after2) {
  if (!box) return;
  const d = 5 * dir, tf = v => `translateY(${v}px)`;
  const tok = box._tok = (box._tok || 0) + 1, olds = [...box.children];
  const put = () => { box.innerHTML = html; tileFallback(box); after2?.(); };
  if (reduced()) { put(); return; }
  olds.forEach((x, i) => x.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: tf(-d) }], { duration: 90, delay: i * 22, easing: EASE_IN, fill: "forwards" }));
  setTimeout(() => {
    if (box._tok !== tok) return;
    put();
    [...box.children].forEach((x, i) => x.animate([{ opacity: 0, transform: tf(d) }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" }));
  }, 90 + Math.max(0, olds.length - 1) * 22);
}

// 选中一条：选中框滑过去，右边三块逐项换（往下点从上往下换）
function select(id) {
  if (!id || id === S.sel) return;
  const list = visible(), from = list.findIndex(x => x.id === S.sel), to = list.findIndex(x => x.id === id);
  const dir = from < 0 || to < 0 ? 1 : Math.sign(to - from) || 1;
  S.sel = id; S.read.add(id);
  closeMenu();
  for (const r of document.querySelectorAll("#rows .nw-row")) {
    const on = r.dataset.id === id;
    r.classList.toggle("on", on); r.setAttribute("aria-selected", String(on));
    if (on) r.querySelector(".dot-new")?.remove();
  }
  placeSel(true);
  const row = document.querySelector(`#rows .nw-row[data-id="${CSS.escape(id)}"]`);
  if (row) { const l = document.getElementById("ll"); if (row.offsetTop < l.scrollTop || row.offsetTop + row.offsetHeight > l.scrollTop + l.clientHeight) l.scrollTo({ top: row.offsetTop - 8, behavior: reduced() ? "auto" : "smooth" }); }
  const it = byId(id), cv = document.getElementById("cv");
  cv.style.setProperty("--c", KIND[it.kind].c);
  swapItems(cv, coverHTML(it), dir);
  const bl = document.getElementById("bl");
  swapItems(bl, bodyHTML(it), dir, () => { bl.scrollTop = 0; scrollbar(document.getElementById("bw")); });
  swapItems(document.getElementById("st"), stripHTML(it), dir);
  paintDockDot();
}
// 胶囊版里「资讯」那颗上的小点：只改这一个点，胶囊别的不动
function paintDockDot() {
  const a = document.querySelector('.cap [data-nav="news"]'); if (!a) return;
  const want = ITEMS.some(x => x.unread && !S.read.has(x.id)), dot = a.querySelector(".cdot");
  if (want && !dot) a.insertAdjacentHTML("beforeend", `<span class="cdot"></span>`); else if (!want && dot) dot.remove();
}

// 换分类、搜索：列表一批换。旧的整块往反方向挪 5 淡掉，新的从点的那一侧挪 5、一张一张淡进来（只给看得见的做）
function rebuildList(axis, dir) {
  const box = document.getElementById("rows"); if (!box) return;
  const l = document.getElementById("ll"), tf = v => axis === "X" ? `translateX(${v}px)` : `translateY(${v}px)`, d = 5 * dir;
  const tok = box._tok = (box._tok || 0) + 1;
  const olds = [...box.querySelectorAll(".nw-row, .nw-none")];
  if (!reduced()) olds.forEach(x => x.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: tf(-d) }], { duration: 90, easing: EASE_IN, fill: "forwards" }));
  box.querySelector(".nw-sel").classList.add("gone");
  setTimeout(() => {
    if (box._tok !== tok) return;
    const items = visible();
    const keep = items.some(x => x.id === S.sel);
    olds.forEach(x => x.remove());
    box.insertAdjacentHTML("beforeend", items.length ? items.map(rowHTML).join("") : noneHTML());
    tileFallback(box);
    // 选中的那一条还在列表里，就让它露在视野里（第二行的位置）；不在了从头看
    const on = keep && box.querySelector(`.nw-row[data-id="${CSS.escape(S.sel)}"]`);
    l.scrollTop = on && on.offsetTop + on.offsetHeight > l.clientHeight ? on.offsetTop - 62 : 0;
    placeSel(false);
    if (!reduced()) {
      const vis = [...box.querySelectorAll(".nw-row, .nw-none")].filter(x => x.offsetTop < l.clientHeight);
      vis.forEach((x, i) => x.animate([{ opacity: 0, transform: tf(d) }, { opacity: 1, transform: "none" }], { duration: 220, delay: i * 22, easing: EASE_OUT, fill: "backwards" }));
    }
    scrollbar(document.getElementById("lw"));
    if (items.length && !keep) select(items[0].id);
  }, reduced() ? 0 : 90);
}

// ---------- 「加入待装清单…」的服务器菜单 ----------
let menuEl = null;
function closeMenu() {
  if (!menuEl) return;
  const m = menuEl; menuEl = null;
  document.querySelector('.pbtn[data-act="add"]')?.classList.remove("open");
  m.classList.remove("on"); setTimeout(() => m.remove(), 120);
}
function menuRows(it, checking) {
  return servers().map(srv => {
    const av = `<span class="av" style="--c:${MDPixel16.CORE_COLORS[srv.core] || "#7a8aa0"}">${MDPixel16.svg(srv.core, 16)}</span>`;
    const ver = `${esc(srv.label)} ${esc(srv.mc)}`;
    if (checking) return `<div class="mi" role="menuitem">${av}<span class="nm">${esc(srv.name)}</span><span class="rt">${ver}${ic("spinner", "spin")}</span></div>`;
    let off = false, tip = "", rt = ver;
    if (it.kind === "topic") {
      const ms = it.members.map(byId), ok = ms.filter(m => fit(m, srv).ok && !inCart(srv, m.id));
      if (!ok.length) { off = true; tip = ms.every(m => inCart(srv, m.id) || !fit(m, srv).ok) && ms.some(m => inCart(srv, m.id)) ? "能装的都已在这台的待装清单中" : `专题里的${it.fit === "Fabric" ? "模组" : "插件"}都装不上这台：${fit(ms[0], srv).why}`; }
      else rt = `<span class="cnt">${ok.length} 项可装</span>`;
    } else if (inCart(srv, it.id)) { off = true; tip = "已在这台服务器的待装清单中"; rt = `<span class="ok">${ic("check")}</span>${ver}`; }
    else { const f = fit(it, srv); if (!f.ok) { off = true; tip = f.why; } }
    return `<div class="mi${off ? " off" : ""}" role="menuitem" data-srv="${esc(srv.name)}"${off ? ` aria-disabled="true" data-tip="${esc(tip)}"` : ""}>${av}<span class="nm">${esc(srv.name)}</span><span class="rt">${rt}</span></div>`;
  }).join("");
}
function openMenu(btn, instant) {
  if (menuEl) { closeMenu(); return; }
  const it = byId(S.sel);
  const m = document.createElement("div");
  m.className = "nw-menu"; m.setAttribute("role", "menu"); m.setAttribute("aria-label", "加入哪台服务器的待装清单");
  m.innerHTML = `<div class="lwrap" id="mw"><div class="list" id="ml">${menuRows(it, !instant)}</div><div class="thumb"></div></div>`;
  document.body.appendChild(m); menuEl = m; btn.classList.add("open");
  const r = btn.getBoundingClientRect();
  m.style.left = Math.round(Math.min(innerWidth - m.offsetWidth - 8, r.right - m.offsetWidth)) + "px";
  m.style.top = Math.round(Math.max(48, r.top - 8 - m.offsetHeight)) + "px";
  scrollbar(m.querySelector("#mw"));
  requestAnimationFrame(() => m.classList.add("on"));
  // 打开时逐台向 Modrinth 核对装不装得上（程序里每台一个请求，结果记 5 分钟）；草图里等一下就出结果
  if (!instant) setTimeout(() => { if (menuEl === m) { m.querySelector("#ml").innerHTML = menuRows(it, false); m.querySelector("#mw")._paint?.(); } }, reduced() ? 0 : 480);
  m.addEventListener("click", e => {
    const row = e.target.closest(".mi[data-srv]"); if (!row || row.classList.contains("off")) return;
    addTo(it, servers().find(s => s.name === row.dataset.srv));
  });
}
function addTo(it, srv) {
  const set = S.cart.get(srv.name) || new Set(); S.cart.set(srv.name, set);
  if (it.kind === "topic") {
    const ok = [], skip = [];
    for (const m of it.members.map(byId)) { if (set.has(m.id)) continue; (fit(m, srv).ok ? ok : skip).push(m); }
    ok.forEach(m => set.add(m.id));
    S.res.set(it.id, { core: srv.core, text: `已将 ${ok.length} 项加入「${srv.name}」的待装清单`, skipped: skip.map(m => `${m.title}：${fit(m, srv).why}，未加入`).join("\n") });
  } else {
    set.add(it.id);
    S.res.set(it.id, { core: srv.core, text: `已加入「${srv.name}」的待装清单` });
  }
  closeMenu();
  // 做完不弹提示：底下那一条自己变（MASTER 第 11 节第 5 条）。只换结果那一小段，外链和主键不动；新出来的结果从右边挪 5 淡进来
  const st = document.getElementById("st"), tmp = document.createElement("div");
  tmp.innerHTML = stripHTML(it);
  const fresh = tmp.querySelector(".res"), old = st.querySelector(".res");
  if (old) old.replaceWith(fresh); else st.querySelector(".pbtn").before(fresh);
  if (!reduced()) fresh.animate([{ opacity: 0, transform: "translateX(5px)" }, { opacity: 1, transform: "none" }], { duration: 220, easing: EASE_OUT });
}

// ---------- 换页（工具箱入口 ↔ 资讯）：整页往走的方向挪 16 淡掉，新的从另一边挪进来（同工具箱换页） ----------
let paging = false;
function goView(v) {
  if (paging || v === S.view) return;
  paging = true; closeMenu();
  const page = document.getElementById("page"), dir = v === "news" ? 1 : -1;
  const fin = () => { S.view = v; const q = new URLSearchParams(location.search); if (v === "news") q.delete("view"); else q.set("view", v); history.replaceState(null, "", "?" + q.toString()); render(); simHTML(); };
  if (reduced()) { fin(); paging = false; return; }
  const out = page.animate([{ opacity: 1, transform: "none" }, { opacity: 0, transform: `translateX(${-16 * dir}px)` }], { duration: 140, easing: EASE_IN, fill: "forwards" });
  out.onfinish = () => {
    fin(); out.cancel();
    page.animate([{ opacity: 0, transform: `translateX(${16 * dir}px)` }, { opacity: 1, transform: "none" }], { duration: 260, easing: EASE_OUT }).onfinish = () => { paging = false; };
  };
}

// ---------- 事件 ----------
document.addEventListener("click", e => {
  if (menuEl && !e.target.closest(".nw-menu, .pbtn[data-act='add']")) closeMenu();
  const nav = e.target.closest(".cap [data-nav]");
  // 胶囊：「工具箱」回工具箱入口（点亮着的那颗回这一页的起点，MASTER 第 11 节第 6 条）；胶囊版里「资讯」直接进资讯页
  if (nav) { e.preventDefault(); goView(nav.dataset.nav === "news" ? "news" : "entry"); return; }
  const tool = e.target.closest(".tool[data-tool]");
  if (tool) { if (tool.dataset.tool === "news") { e.preventDefault(); goView("news"); } else if (!tool.getAttribute("href") || tool.getAttribute("href") === "#") e.preventDefault(); return; }
  const row = e.target.closest("#rows .nw-row:not(.skel)"); if (row) { select(row.dataset.id); return; }
  const seg = e.target.closest("#seg span[data-k]");
  if (seg && seg.dataset.k !== S.kind && S.st !== "loading") {
    const keys = ["all", "mod", "plugin", "guide"], dir = Math.sign(keys.indexOf(seg.dataset.k) - keys.indexOf(S.kind));
    S.kind = seg.dataset.k;
    for (const s of document.querySelectorAll("#seg span")) s.classList.toggle("on", s.dataset.k === S.kind);
    placeSeg(true); rebuildList("X", dir); return;
  }
  const mem = e.target.closest(".mem[data-go]");
  if (mem) {
    const id = mem.dataset.go;
    // 成员不在当前列表里（筛着别的类、或者搜着别的字）：分类回「全部」、搜索框清空，再跳过去
    if (!visible().some(x => x.id === id)) {
      S.kind = "all"; S.q = ""; clearTimeout(qTimer);
      document.getElementById("q").value = ""; document.getElementById("srch").classList.remove("has");
      for (const s of document.querySelectorAll("#seg span")) s.classList.toggle("on", s.dataset.k === "all");
      placeSeg(true); rebuildList("X", -1); setTimeout(() => select(id), 200);
    }
    else select(id);
    return;
  }
  const act = e.target.closest("[data-act]")?.dataset.act;
  if (act === "add") { openMenu(e.target.closest(".pbtn"), false); return; }
  if (act === "clear") { const q = document.getElementById("q"); q.value = ""; S.q = ""; document.getElementById("srch").classList.remove("has"); rebuildList("Y", 1); q.focus(); return; }
  if (act === "refresh") {
    const b = e.target.closest(".ib"); b.classList.remove("spin"); void b.offsetWidth; b.classList.add("spin");
    setTimeout(() => { S.updated = "12-19 09:41"; S.st = ""; const f = document.querySelector(".nw-foot"); f.classList.remove("stale"); const u = f.querySelector(".upd"); u.removeAttribute("data-tip"); u.lastChild.textContent = "更新于 " + S.updated; }, 600);
    return;
  }
  if (act === "retry") { S.st = "loading"; render(); setTimeout(() => { S.st = ""; render(); }, 900); return; }
  // 「前往安装」：程序里是 #/inst/<服务器名>/addons。详情页草图只有 paper、forge、vanilla、proxy 四台示例，按核心落到最接近的那台
  const go = e.target.closest("[data-goto]");
  if (go) {
    const c = go.dataset.goto, k = ["fabric", "neoforge", "forge", "quilt"].includes(c) ? "forge" : ["velocity", "waterfall"].includes(c) ? "proxy" : "paper";
    const q = new URLSearchParams([...QS].filter(([x]) => ["theme", "scheme", "accent"].includes(x))); q.set("kind", k); q.set("tab", "addons");
    location.href = "detail.html?" + q.toString();
  }
});
let qTimer = 0;
document.addEventListener("input", e => {
  if (e.target.id !== "q") return;
  document.getElementById("srch").classList.toggle("has", !!e.target.value);
  clearTimeout(qTimer);
  qTimer = setTimeout(() => { S.q = e.target.value.trim(); rebuildList("Y", 1); }, 180); // 停手 0.18 秒再换
});
document.addEventListener("keydown", e => {
  if (e.key === "Escape" && menuEl) { closeMenu(); return; }
  if ((e.key === "ArrowDown" || e.key === "ArrowUp") && e.target.closest?.("#ll, #rows")) {
    e.preventDefault();
    const list = visible(), i = list.findIndex(x => x.id === S.sel), n = list[i + (e.key === "ArrowDown" ? 1 : -1)];
    if (n) { select(n.id); document.querySelector(`#rows .nw-row[data-id="${CSS.escape(n.id)}"]`)?.focus({ preventScroll: true }); }
  }
});
addEventListener("resize", () => { closeMenu(); placeSel(false); placeSeg(false); });

// ---------- 起步 ----------
document.body.classList.toggle("h-linux", S.host === "linux");
document.body.classList.toggle("h-embed", S.host === "embed");
const first = visible();
S.sel = ITEMS.some(x => x.id === QS.get("item")) && first.some(x => x.id === QS.get("item")) ? QS.get("item") : first[0]?.id || ITEMS[0].id;
S.read.add(S.sel);
render();
simHTML();
// 地址里指定了 item 的：列表滚到它（放在第二行的位置，上面还露出一行）
{ const row = document.querySelector(`#rows .nw-row[data-id="${CSS.escape(S.sel)}"]`), l = document.getElementById("ll");
  if (row && l && row.offsetTop + row.offsetHeight > l.clientHeight) { l.scrollTop = row.offsetTop - 62; } }
if (QS.get("menu") === "1" && S.view === "news" && !S.st) { const b = document.querySelector('.pbtn[data-act="add"]'); if (b) openMenu(b, true); }
