// 路由和页面的生命周期（前端结构第四节）。地址是 # 后面的路径；页面在 js/pages/ 下，进到哪一页才 import() 哪一页。
// 要动界面的地方（离开前问「有未保存的修改」）只调 main.js 经 start 交进来的回调。
//
// 页面入口导出 mount(ctx)，可以再导出 styles（样式表清单，路径相对 styles/，如 ["pages/home.css"]）。
// mount 返回（或者 Promise 出）一个对象，里面可以有：
//   update(params, { again })：同一页只是地址里的参数变了时调，页面自己换里面那一块；没给的，参数变了整页重装。
//                              点了指向当前地址的入口也调它，again 为 true，页面把那一块换回起点。
//   unmount()：离开时调。轮询、定时器、事件、订阅都经 ctx 挂，路由会收，unmount 只管它们以外的事。
// ctx 的成员见 makeCtx。

import { bindApi, isLeft, PageLeft, streamURL } from "./api.js";
import { delegate } from "./dom.js";
import { inWindow } from "./env.js";
import { play } from "./motion.js";

// ---------- 页面自己的样式表 ----------
// 第一次进这一页时插进 <head>，等加载完再装页面；之后留着不撤。加载失败的不留，下次进来再试。

const STYLE_BASE = new URL("../../styles/", import.meta.url);
const sheets = new Map(); // 名字 → 加载完的 Promise

/** 加载样式表（名字相对 styles/）。页面里另外按需 import 的部件（详情页的各个标签）也用它。 */
export function loadStyles(list = []) {
  return Promise.all(list.map(name => {
    let p = sheets.get(name);
    if (!p) {
      p = new Promise((ok, fail) => {
        const link = document.createElement("link");
        link.rel = "stylesheet";
        link.href = new URL(name, STYLE_BASE).href;
        link.onload = () => ok();
        link.onerror = () => { sheets.delete(name); link.remove(); fail(new Error("样式表没加载上：" + name)); };
        document.head.append(link);
      });
      sheets.set(name, p);
    }
    return p;
  }));
}

// ---------- 生命周期 ----------
// 一页一个 life；ctx.child() 在它下面再开小的。end() 以后：没回来的请求和等待抛「已离开」，轮询、日志流、定时器、事件、订阅全部收掉，
// 登记的离开前拦也一起拿掉。结束一个 life 先结束它下面的。

function newLife(parent) {
  const ac = new AbortController();
  const life = {
    dead: false,
    signal: ac.signal,
    left: null, // 结束时 reject 成 PageLeft 的 Promise，ctx.wait 拿它赛跑
    cleanups: new Set(),
    guards: new Set(),
    kids: new Set(),
    end() {
      if (life.dead) return;
      life.dead = true;
      for (const k of [...life.kids]) k.end();
      ac.abort();
      for (const fn of life.cleanups) {
        try { fn(); } catch (e) { reportError(e); }
      }
      life.cleanups.clear();
      life.guards.clear();
      if (parent) parent.kids.delete(life);
    },
  };
  life.left = new Promise((_, reject) => ac.signal.addEventListener("abort", () => reject(new PageLeft()), { once: true }));
  life.left.catch(() => {});
  if (parent) parent.kids.add(life);
  return life;
}

/**
 * 交给页面的 ctx。页面里所有会「晚到」的事情都经它办，页面不自己留 setInterval 和全局监听：
 *   el              这一页（或这一块）的容器
 *   params          地址里拆出来的参数（update 以后是新的）
 *   shell           页面能对外壳做的几件事（main.js 交进来，底部胶囊那一批补上）
 *   api             get(path, opts) / post(path, body, opts) / put(path, body, opts) / del(path, opts) / upload(path, FormData, opts)，
 *                   同 core/api.js；离开以后没回来的在调用的地方抛 PageLeft。读的请求连网络一起断，写的不断、只是结果不要了
 *   run(fn)         页面里的异步过程都包在里面跑：吞掉 PageLeft，别的错误照常往外报。已经离开了就不跑
 *   wait(promise)   等的不是请求（等确认框、等动效）时包一下，离开了同样抛 PageLeft
 *   poll(fn, ms)    马上跑一轮，每一轮跑完隔 ms 再跑下一轮（不叠着跑）；fn 包在 run 里，出错报出来、下一轮照常
 *   stream(path, onData, { onError })  日志流（SSE），每条按 JSON 解开交给 onData(数据, 原事件)；EventSource 自己会重连
 *   timer(fn, ms)   隔 ms 跑一次 fn（包在 run 里）
 *   on(target, type, fn, opts)  挂在页面外面的事件（window、document、别的元素）
 *   sub(store, fn)  订阅 core/data.js 的共用数据
 *   guard({ dirty, save, discard })  登记没保存的修改：dirty() 返回没存的项数（0 是干净的）；save() 存下，返回 false 表示没存成、留在这页；
 *                   discard() 丢掉草稿。一页可以登记好几处，问的时候项数加在一起
 *   child(el)       给页里换来换去的一块（详情页的标签、向导的步）单开一个小的生命周期，返回同样一套成员，另加 end()；el 不给就沿用外面的
 * poll、stream、timer、on、sub、guard 都返回提前收掉它的函数。
 */
function makeCtx(life, base) {
  const ctx = {
    el: base.el,
    params: base.params,
    shell: base.shell,
    api: bindApi(life.signal),
    run(fn) {
      if (life.dead) return Promise.resolve();
      return (async () => fn())().catch(e => { if (!isLeft(e)) throw e; });
    },
    wait(p) {
      if (life.dead) return Promise.reject(new PageLeft());
      return Promise.race([Promise.resolve(p), life.left]);
    },
    poll(fn, ms) {
      let t = 0, stopped = false;
      const stop = () => { stopped = true; clearTimeout(t); life.cleanups.delete(stop); };
      const round = async () => {
        if (stopped || life.dead) return;
        try { await ctx.run(fn); } catch (e) { reportError(e); }
        if (!stopped && !life.dead) t = setTimeout(round, ms);
      };
      if (life.dead) return () => {};
      life.cleanups.add(stop);
      round();
      return stop;
    },
    stream(path, onData, { onError } = {}) {
      if (life.dead) return () => {};
      const es = new EventSource(streamURL(path));
      es.onmessage = e => {
        if (life.dead) return;
        let d;
        try { d = JSON.parse(e.data); } catch { d = e.data; }
        try { onData(d, e); } catch (x) { reportError(x); }
      };
      if (onError) es.onerror = e => { if (!life.dead) onError(e, es); };
      const stop = () => { es.close(); life.cleanups.delete(stop); };
      life.cleanups.add(stop);
      return stop;
    },
    timer(fn, ms) {
      if (life.dead) return () => {};
      const stop = () => { clearTimeout(id); life.cleanups.delete(stop); };
      const id = setTimeout(() => { stop(); ctx.run(fn).catch(reportError); }, ms);
      life.cleanups.add(stop);
      return stop;
    },
    on(target, type, fn, opts) {
      if (life.dead) return () => {};
      const f = e => { if (!life.dead) fn(e); };
      target.addEventListener(type, f, opts);
      const stop = () => { target.removeEventListener(type, f, opts); life.cleanups.delete(stop); };
      life.cleanups.add(stop);
      return stop;
    },
    sub(store, fn) {
      if (life.dead) return () => {};
      const off = store.subscribe(v => { if (!life.dead) fn(v); });
      const stop = () => { off(); life.cleanups.delete(stop); };
      life.cleanups.add(stop);
      return stop;
    },
    guard(g) {
      if (life.dead) return () => {};
      life.guards.add(g);
      return () => { life.guards.delete(g); };
    },
    child(el) {
      const kid = newLife(life);
      const c = makeCtx(kid, { el: el || ctx.el, params: ctx.params, shell: ctx.shell });
      c.end = () => kid.end();
      return c;
    },
  };
  return ctx;
}

// ---------- 离开前拦 ----------

const dirtyOf = life => {
  const out = [];
  const walk = l => {
    for (const g of l.guards) {
      let n = 0;
      try { n = Number(g.dirty && g.dirty()) || 0; } catch (e) { reportError(e); }
      if (n > 0) out.push([g, n]);
    }
    for (const k of l.kids) walk(k);
  };
  walk(life);
  return out;
};

let opts = null; // start 交进来的：el、routes、aliases、fallback、shell、ask
let cur = null; // 现在这一页：{ route, path, params, life, ctx, el, inst }
let bypass = false; // 问过了、要刷新时不让 beforeunload 再问一遍

// 有没保存的修改时问 main.js 交进来的 ask({ count })，它回 "cancel" | "discard" | "save"。返回能不能走
async function mayLeave(life) {
  const dirty = dirtyOf(life);
  if (!dirty.length) return true;
  const count = dirty.reduce((s, [, n]) => s + n, 0);
  let choice;
  try { choice = await opts.ask({ count }); } catch (e) { reportError(e); return false; }
  if (choice === "discard") {
    for (const [g] of dirty) {
      try { await (g.discard && g.discard()); } catch (e) { reportError(e); }
    }
    return true;
  }
  if (choice === "save") {
    for (const [g] of dirty) {
      let ok;
      try { ok = await (g.save && g.save()); } catch (e) { reportError(e); ok = false; }
      if (ok === false) return false;
    }
    return true;
  }
  return false;
}

// ---------- 地址 ----------
// 路径一律整理成：以 / 开头、不带末尾的 /、每一段按 encodeURIComponent 编码（# 后面的中文浏览器会编码，这样比得上）。

const encodeSeg = s => { try { return encodeURIComponent(decodeURIComponent(s)); } catch { return encodeURIComponent(s); } };
const decodeSeg = s => { try { return decodeURIComponent(s); } catch { return s; } };

function normalize(path) {
  const segs = String(path || "").replace(/^#/, "").split("/").filter(Boolean);
  return "/" + segs.map(encodeSeg).join("/");
}

const hashPath = () => normalize(location.hash);

// "/inst/:name/:tab"、"/toolbox/:tool?" 这样的写法 → 匹配函数（参数解码以后给）
function compile(pattern) {
  const parts = pattern.split("/").filter(Boolean);
  return path => {
    const segs = path.split("/").filter(Boolean);
    const params = {};
    for (let i = 0; i < Math.max(parts.length, segs.length); i++) {
      const p = parts[i];
      if (p === undefined) return null;
      if (p.startsWith(":")) {
        const opt = p.endsWith("?"), key = p.slice(1, opt ? -1 : undefined);
        if (segs[i] === undefined) { if (opt) continue; return null; }
        params[key] = decodeSeg(segs[i]);
      } else if (segs[i] === undefined || decodeSeg(segs[i]) !== p) return null;
    }
    return params;
  };
}

// 路径 → { path（转过旧地址以后的）, route, params }。旧地址最多转几层；哪条都不认的去 fallback
function resolve(path) {
  for (let hop = 0; hop < 8; hop++) {
    const alias = opts.aliases.find(a => a.match(path));
    if (!alias) break;
    const params = alias.match(path);
    path = normalize(typeof alias.to === "function" ? alias.to(params) : alias.to);
  }
  for (const route of opts.routes) {
    const params = route.match(path);
    if (params) return { path, route, params };
  }
  if (path === normalize(opts.fallback)) throw new Error("fallback 不是登记过的地址：" + opts.fallback);
  return resolve(normalize(opts.fallback));
}

// ---------- 换页 ----------
// 换页的请求排着一个一个办：问「有未保存的修改」的时候又来了新的，等问完再办；
// 页面的脚本或样式表还在加载时又要去别处，这一页就不装了，直接去最后要去的那一页。

let want = null; // 最近一次要去的 { path, how: "push" | "replace" | "url" }
let busy = false;

function request(path, how) {
  want = { path, how };
  if (!busy) pump();
}

async function pump() {
  busy = true;
  try {
    while (want) {
      const w = want;
      want = null;
      try { await visit(w); } catch (e) { reportError(e); }
    }
  } finally { busy = false; }
}

// 地址已经是这一页的不再写：旧页淡出那一下里又点了同一个入口（双击胶囊），不多留一条一样的历史
const writeURL = (path, push) => {
  if (location.hash === "#" + path) return;
  if (push) history.pushState(null, "", "#" + path);
  else history.replaceState(null, "", "#" + path);
};

async function visit({ path, how }) {
  const target = resolve(normalize(path));
  const again = !!cur && target.path === cur.path;
  if (again && how === "url") { writeURL(target.path, false); return; } // 地址栏里写的就是这一页（或者转过来正好是这一页）
  if (cur && !(await mayLeave(cur.life))) {
    if (how === "url") writeURL(cur.path, false); // 取消：地址退回原来那一页（后退、改地址栏来的；点链接来的地址还没动）
    return;
  }
  writeURL(target.path, how === "push" && !again);

  // 同一页，只是参数变了（或者再点一次），页面给了 update：只换里面那一块
  if (cur && cur.route === target.route && cur.inst && typeof cur.inst.update === "function") {
    cur.path = target.path;
    cur.params = cur.ctx.params = target.params;
    try { cur.inst.update(target.params, { again }); } catch (e) { reportError(e); }
    return;
  }

  // 整页换：旧的马上结束（请求作废、轮询停掉），淡出的同时加载新的
  const old = cur;
  cur = null;
  const hadFocus = !!old && old.el.contains(document.activeElement);
  let fade = Promise.resolve();
  if (old) {
    try { old.inst && typeof old.inst.unmount === "function" && old.inst.unmount(); } catch (e) { reportError(e); }
    old.life.end();
    old.el.inert = true;
    fade = play(old.el, [{ opacity: 1 }, { opacity: 0 }], { dur: "--dur-page-out", ease: "--ease-in", fill: "forwards" });
  }
  let mod = null;
  const loading = load(target.route).then(m => { mod = m; }, e => { reportError(e); });
  await Promise.all([fade, loading]);
  if (old) old.el.remove();
  if (want) return; // 又要去别处了：这一页不装

  const life = newLife(null);
  const el = document.createElement("section");
  el.className = "pg";
  el.tabIndex = -1;
  opts.el.append(el);
  const ctx = makeCtx(life, { el, params: target.params, shell: opts.shell });
  const entry = { route: target.route, path: target.path, params: target.params, life, ctx, el, inst: null };
  cur = entry;
  if (hadFocus) el.focus({ preventScroll: true }); // 焦点原来在旧页面里：落到新页面上，不掉到 body 上
  if (old) play(el, [{ opacity: 0 }, { opacity: 1 }], { dur: "--dur-page-in", ease: "--ease-out" });
  if (!mod || typeof mod.mount !== "function") return; // 没加载上（已经报过了）：留一页空的，地址照样算到这一页
  let r;
  try { r = mod.mount(ctx); } catch (e) { if (!isLeft(e)) reportError(e); return; }
  if (r && typeof r.then === "function") {
    r.then(v => {
      if (!life.dead) entry.inst = v || null;
      else if (v && typeof v.unmount === "function") v.unmount(); // 还没装完就离开了
    }, e => { if (!isLeft(e)) reportError(e); });
  } else entry.inst = r || null;
}

// 页面的脚本和样式表；加载失败的不留，下次进来再试
function load(route) {
  if (!route.loading) {
    route.loading = Promise.resolve().then(route.page).then(async m => {
      await loadStyles(m.styles || []);
      return m;
    });
    route.loading.catch(() => { route.loading = null; });
  }
  return route.loading;
}

// ---------- 对外 ----------

/**
 * 启动路由，main.js 调一次。o：
 *   el        页面容器（每装一页在里面放一个 .pg）
 *   routes    [{ path: "/inst/:name/:tab", page: () => import("../pages/inst/index.js") }]，参数段写 :名字，可省的写 :名字?
 *   aliases   旧地址对照表 [{ from: "/instances", to: "/" }]，from 的写法同 routes，to 是地址或 (params) => 地址；转的时候不留历史
 *   fallback  哪条都不认的地址去哪
 *   shell     交给每一页的 ctx.shell
 *   ask       有没保存的修改时问用户：ask({ count }) → Promise<"cancel" | "discard" | "save">
 */
export function start(o) {
  opts = {
    ...o,
    routes: o.routes.map(r => ({ ...r, match: compile(r.path) })),
    aliases: (o.aliases || []).map(a => ({ ...a, match: compile(a.from) })),
  };
  addEventListener("hashchange", () => request(hashPath(), "url"));
  // 页面里指向本程序地址的链接（href="#/…"）：在地址变以前先问离开前拦；指向当前地址的，回到这一页的起点
  delegate(document, "click", 'a[href^="#/"]', (e, a) => {
    if (e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || a.target === "_blank") return;
    e.preventDefault();
    request(a.getAttribute("href"), "push");
  });
  // 刷新（F5、Ctrl+R）以前也问；关窗口在窗口版里由宿主先问页面（共用件那一批接），局域网的浏览器里靠 beforeunload 兜底
  addEventListener("keydown", e => {
    const reload = e.key === "F5" || ((e.ctrlKey || e.metaKey) && (e.key === "r" || e.key === "R"));
    if (!reload || !cur || !dirtyOf(cur.life).length) return;
    e.preventDefault();
    e.stopPropagation();
    mayLeave(cur.life).then(ok => { if (ok) { bypass = true; location.reload(); } });
  }, true);
  if (!inWindow) {
    addEventListener("beforeunload", e => {
      if (bypass || !cur || !dirtyOf(cur.life).length) return;
      e.preventDefault();
      e.returnValue = "";
    });
  }
  request(hashPath(), "url");
}

/** 用脚本换页（按钮、胶囊里的入口）：同点链接，先问离开前拦；replace 为 true 时不留历史。指向当前地址的回到这一页的起点。 */
export function go(path, { replace = false } = {}) {
  request(path, replace ? "replace" : "push");
}

/** 现在这一页的地址和参数（还没装上时是 null）。 */
export const current = () => (cur ? { path: cur.path, params: cur.params } : null);
