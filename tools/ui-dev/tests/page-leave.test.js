// 换页时旧页面不变样。
// 路由整页换的时候先调旧页面的 unmount()，再播淡出（--dur-page-out，0.14 秒），播完才把旧页面拿掉（前端结构第四节）。
// unmount() 里动了还看得见的 DOM，就会在淡出的这一小段里露出来：2026-12-25 在 v3.5.0 上，资讯页切走时左边的列表伸出面板，
// 是 kit/scroll.js 的 destroy() 把包出来的滚动外层拆掉了，列表失去限高和裁剪。
//
// 量法：页面画好、排稳以后把动效放慢（淡出拖成几秒），在页面里记下旧页面每个看得见的元素的位置、大小和 overflow，同一次调用里紧接着换页；
// 等旧页面标上 inert（unmount() 已经跑完，淡出刚开始、还几乎不透明）再量一遍。被拿掉的、挪了的、变了大小的、overflow 变了的，逐条报出来。
"use strict";
const { settle } = require("./narrow");

const SLOW = 0.02; // 动效放慢到 1/50：0.14 秒的淡出拖成 7 秒，再量的时候旧页面一定还在
const INST = "生存服 · 朋友";
const I = sub => `#/inst/${encodeURIComponent(INST)}/${sub}`;
const ALL_FOUR = ["生存服 · 朋友", "机械动力整合包", "原版快照测试", "群组代理"]; // 仿真后端的四台：全收藏，首页的长排才要滑
// 结束了、没做成的任务：任务页有日志框，首页有「1 项待处理」的胶囊
const TASK_FAIL = { look: { id: "look", title: "创建服务器 失败服（paper 1.21.4）", kind: "", steps: [{ name: "下载服务端核心", status: "error" }], ended: true, error: "下载 paper.jar 失败（超时）", errHint: "请检查网络或代理后重试", canRetry: true, log: ["❌ 下载 paper.jar 失败（超时）"] } };

// 在页面里跑：记下旧页面的样子，紧接着换页（同一次调用里做完，中间页面没有机会自己变）。
// only 给了就只记这几样（选择器），不给就记页面里的全部（图标里面的线条不记）。返回记下了几样看得见的。
function snapAndGo({ to, only }) {
  const pg = document.querySelector("#pages > .pg:not([inert])");
  const els = only ? [...pg.querySelectorAll(only)] : [pg, ...pg.querySelectorAll("*")].filter(el => !el.closest("svg") || el.tagName.toLowerCase() === "svg");
  const snap = [];
  for (const el of els) {
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2 || !el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) continue;
    snap.push({ el, x: r.x, y: r.y, w: r.width, h: r.height, ov: getComputedStyle(el).overflowY });
  }
  window.__leave = { pg, snap };
  location.hash = to;
  return snap.length;
}

// 在页面里跑：旧页面进入淡出以后再量一遍，和记下的比。返回 { gone: 旧页面已经被拿掉, opacity, bad: [变了的，一条一句] }
function compareOld() {
  const { pg, snap } = window.__leave;
  if (!pg.isConnected) return { gone: true, opacity: 0, bad: [] };
  const name = el => el.tagName.toLowerCase() + (typeof el.className === "string" && el.className.trim() ? "." + el.className.trim().split(/\s+/).join(".") : "");
  const box = a => "[" + a.map(Math.round).join(",") + "]";
  const bad = [], changed = new Set(), noted = new Set(snap.map(s => s.el));
  for (const s of snap) {
    const was = box([s.x, s.y, s.w, s.h]);
    if (!s.el.isConnected) {
      // 一整块被拿掉时只报记下的里面最外面那个：外面那一层也记着的，由它去报。
      // 不能只看有没有父元素：细滚动条随拆掉的外层一起离开页面时，它的父元素还在，只是没被记下
      if (!noted.has(s.el.parentElement)) bad.push(`拿掉了 ${name(s.el)}，原 ${was}`);
      continue;
    }
    const r = s.el.getBoundingClientRect(), ov = getComputedStyle(s.el).overflowY;
    const d = Math.max(Math.abs(r.x - s.x), Math.abs(r.y - s.y), Math.abs(r.width - s.w), Math.abs(r.height - s.h));
    if (d <= 1 && ov === s.ov) continue;
    let p = s.el.parentElement;
    while (p && !changed.has(p)) p = p.parentElement;
    changed.add(s.el);
    if (p) continue; // 外面那一层已经报过了，里面的跟着动是当然的
    bad.push(`${d > 1 ? "挪了或变了大小" : "overflow 变了"} ${name(s.el)}，原 ${was} 现 ${box([r.x, r.y, r.width, r.height])}${ov === s.ov ? "" : `，overflow ${s.ov}→${ov}`}`);
  }
  return { gone: false, opacity: Number(getComputedStyle(pg).opacity), bad };
}

// 等页面排稳：进场动效放完以后，隔一会儿量两遍，每样东西的位置和大小都没变才算（数据晚到的还在往里填）
async function quiet(t, page) {
  await settle(page);
  let last = "";
  await t.until(async () => {
    const now = await page.evaluate(() => [...document.querySelectorAll("#pages > .pg:not([inert]) *")]
      .map(el => { const r = el.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].map(Math.round).join(","); }).join(";"));
    const same = !!now && now === last;
    last = now;
    if (!same) await page.waitForTimeout(150);
    return same;
  }, "页面一直没有排稳", 6000);
}

// 按窗口版开一页（作者是在窗口里看到的），等 ready 这个选择器出现、页面排稳。state 是要先摆的仿真状态。
// moving 为 true 的页面上有一直在动的东西（首页「启动中」那张卡片的进度条），排不稳：只等进场动效放完，这种页面只能挑着量
async function open(t, hash, { ready, state = null, setup = null, moving = false }) {
  if (state) await t.state(state);
  const page = await t.open(hash, { host: true, ...(setup ? { setup } : {}) });
  await page.waitForSelector(`#pages > .pg:not([inert]) ${ready}`, { state: "attached" });
  if (moving) await settle(page);
  else await quiet(t, page);
  return page;
}

// 把动效放慢、记下样子、换页，等旧页面进入淡出再比。返回 { seen: 记下了几样, bad: [变了的] }
async function leave(t, page, to, only = "") {
  const cdp = await t.ctx.newCDPSession(page);
  await cdp.send("Animation.enable");
  await cdp.send("Animation.setPlaybackRate", { playbackRate: SLOW });
  const seen = await page.evaluate(snapAndGo, { to, only });
  await t.until(() => page.evaluate(() => window.__leave.pg.inert), `旧页面没有进入淡出：换到 ${to} 不是整页换，或者被离开前的询问拦下了`);
  const res = await page.evaluate(compareOld);
  // 量晚了（动效没有放慢、旧页面已经淡没了）不能算没变
  t.ok(!res.gone && res.opacity > 0.5, `量晚了：旧页面${res.gone ? "已经被拿掉" : "快淡没了（不透明度 " + res.opacity + "）"}`);
  // 放回原速，换页照常做完：容器里只剩新的那一页
  await cdp.send("Animation.setPlaybackRate", { playbackRate: 1 });
  await page.waitForFunction(() => { const all = document.querySelectorAll("#pages > .pg"); return all.length === 1 && !all[0].inert; });
  await cdp.detach();
  return { seen, bad: res.bad };
}

const list = bad => bad.slice(0, 12).map(x => "\n      " + x).join("") + (bad.length > 12 ? `\n      …还有 ${bad.length - 12} 处` : "");

// 列表是把裸元素交给 attachVScroll 包一层的那几页：离开时外层被拆掉，列表按内容全高铺开（修以前）
const PAGES = [
  { name: "资讯", hash: "#/news", ready: ".nw-row[data-id]", to: "#/toolbox" },
  { name: "工具箱的离线皮肤包", hash: "#/toolbox/skin", ready: ".tb-rows", to: "#/" },
  { name: "任务进度", hash: "#/task/look", ready: ".tk-log-wrap", to: "#/", state: { stage3: { tasks: TASK_FAIL } } },
  { name: "设置的 Java 运行时", hash: "#/settings/java", ready: ".sj-list", to: "#/" },
  { name: "设置的 AI", hash: "#/settings/ai", ready: ".sap-list", to: "#/" },
  { name: "设置的手机远程管理", hash: "#/settings/remote", ready: ".sr-body", to: "#/" },
  { name: "设置的云服务器", hash: "#/settings/cloud", ready: ".sc-list", to: "#/" },
  { name: "设置的关于与其他", hash: "#/settings/about", ready: ".sab-ablist", to: "#/" },
];

module.exports = {};

for (const p of PAGES) {
  module.exports[`换页·${p.name}：旧页面淡出时里面的东西不挪、不变大小、照旧裁剪`] = async t => {
    const page = await open(t, p.hash, p);
    const { seen, bad } = await leave(t, page, p.to);
    t.ok(seen > 20, `${p.name}：页面没有画出来，只记下 ${seen} 样`);
    t.ok(!bad.length, `${p.name}：离开的那一刻旧页面有 ${bad.length} 处变了` + list(bad));
  };
}

// 两种挂法各一处：修以前，交 { wrap, list } 的在收尾时删掉细滚动条，交裸元素的连外层带细滚动条一起拆走
const HOVERED = [
  { name: "详情页的文件（交的是 { wrap, list }）", hash: I("files"), wrap: ".fm-lw" },
  { name: "资讯（交的是裸元素）", hash: "#/news", wrap: ".nw-listw > .k-scroll" },
];

for (const c of HOVERED) {
  module.exports[`换页·鼠标停在列表上·${c.name}：现着的细滚动条跟着旧页面一起淡出，不提前消失`] = async t => {
    const thumb = c.wrap + " > .k-thumb";
    const page = await open(t, c.hash, { ready: thumb });
    const b = await page.locator(c.wrap).boundingBox();
    await page.mouse.move(b.x + b.width / 2, b.y + b.height / 2);
    await t.until(() => page.evaluate(s => getComputedStyle(document.querySelector(s)).opacity === "1", thumb), "鼠标停在列表上，细滚动条现身");
    const { seen, bad } = await leave(t, page, "#/settings/about", thumb);
    t.eq(seen, 1, "离开以前细滚动条看得见");
    t.ok(!bad.length, "离开的那一刻细滚动条变了" + list(bad));
  };
}

module.exports["换页·首页：显示着的任务胶囊、鼠标停在长排上现着的箭头，都跟着旧页面一起淡出"] = async t => {
  const page = await open(t, "#/", {
    ready: ".hm-car.is-scroll.can-right",
    moving: true,
    state: { stage3: { tasks: TASK_FAIL } },
    setup: ctx => ctx.addInitScript(names => {
      localStorage.setItem("amh_pins", JSON.stringify(names));
      localStorage.setItem("amh_home_mode", "pin");
    }, ALL_FOUR),
  });
  await page.waitForSelector(".hm-ntc:not([hidden])");
  const b = await page.locator(".hm-car .hm-lc").nth(1).boundingBox();
  await page.mouse.move(b.x + b.width / 2, b.y + 40);
  const next = ".hm-car > .k-rail-nav.is-next";
  await t.until(() => page.evaluate(s => getComputedStyle(document.querySelector(s)).opacity === "1", next), "鼠标停在长排上，右箭头现身");
  const { seen, bad } = await leave(t, page, I("console"), `.hm-ntc, ${next}`);
  t.eq(seen, 2, "离开以前胶囊和右箭头都看得见");
  t.ok(!bad.length, "离开首页的那一刻有东西先没了" + list(bad));
};
