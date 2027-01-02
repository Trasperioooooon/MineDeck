// 路由和页面的生命周期（前端结构第四节）。地址是 # 后面的路径；页面在 js/pages/ 下，进到哪一页才 import() 哪一页。
// 要动界面的地方（离开前问「有未保存的修改」「文件正在上传」）只调 main.js 经 start 交进来的回调。
//
// 页面入口导出 mount(ctx)，可以再导出 styles（样式表清单，路径相对 styles/，如 ["pages/home.css"]）。
// mount 返回（或者 Promise 出）一个对象，里面可以有：
//   update(params, { again })：同一页只是地址里的参数变了时调，页面自己换里面那一块；没给的，参数变了整页重装。
//                              点了指向当前地址的入口也调它，again 为 true，页面把那一块换回起点。
//   unmount()：离开时调。轮询、定时器、事件、订阅都经 ctx 挂，路由会收，unmount 只管它们以外的事。
// mount、update、unmount 都可以是 async 的；抛的错（「已离开」以外）报出来，不卡住路由。ctx 的成员见 makeCtx。

import { bindApi, isLeft, streamURL, untilLeft } from "./api.js";
import { delegate, loadPacks, tr } from "./dom.js";
import { env } from "./env.js";
import { requestWindowRefresh } from "./host.js";
import { play } from "./motion.js";

// 调页面给的函数（同步、异步都行）：「已离开」以外的错报出来
function call(fn) {
  let r;
  try { r = fn(); } catch (e) { if (!isLeft(e)) reportError(e); return; }
  if (r && typeof r.then === "function") r.then(null, e => { if (!isLeft(e)) reportError(e); });
}

// ---------- 页面自己的样式表 ----------
// 第一次进这一页、确定要装它时插进 <head>，等加载完再装页面；之后留着不撤。加载失败的不留，下次进来再试。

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
        link.onerror = () => { sheets.delete(name); link.remove(); fail(new Error(tr("request.styleFailed", "样式表没加载上：{url}", { url: name }))); };
        document.head.append(link);
      });
      sheets.set(name, p);
    }
    return p;
  }));
}

// EventSource 不暴露响应状态。只有普通请求确认需要登录后，才暂停已经关闭的流的重试。
const retrying = new Set();
let pendingLogin = null;

export function pauseStreamRetries(login) {
  if (pendingLogin === login) return;
  pendingLogin = login;
  for (const notify of retrying) notify();
  const resume = () => {
    if (pendingLogin !== login) return;
    pendingLogin = null;
    for (const notify of retrying) notify();
  };
  login.then(resume, resume);
}

// ---------- 生命周期 ----------
// 一页一个 life；ctx.child() 在它下面再开小的。end() 以后：没回来的请求和等待抛「已离开」，轮询、日志流、定时器、事件、订阅全部收掉，
// 登记的离开前拦也一起拿掉。结束一个 life 先结束它下面的。外面已经结束了再开的，一开出来就是结束的。

function newLife(parent) {
  const ac = new AbortController();
  const life = {
    dead: false,
    signal: ac.signal,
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
      runningChanged();
    },
  };
  if (parent && parent.dead) life.end();
  else if (parent) parent.kids.add(life);
  return life;
}

/**
 * 交给页面的 ctx。页面里所有会「晚到」的事情都经它办，页面不自己留 setInterval 和全局监听：
 *   el              这一页（或这一块）的容器
 *   params          地址里拆出来的参数（update 以后读到的是新的，子块里也一样）
 *   shell           页面能对外壳做的几件事（main.js 交进来，底部胶囊那一批补上）。离开以后是 undefined，用的时候写 ctx.shell?.
 *   api             get(path, opts) / post(path, body, opts) / put(path, body, opts) / del(path, opts) / upload(path, FormData, opts)，
 *                   同 core/api.js 的 bindApi：离开以后没回来的在调用的地方抛 PageLeft；读和上传连网络一起断，写的不断、只是结果不要了
 *   run(fn)         页面里的异步过程都包在里面跑：吞掉 PageLeft，别的错误照常往外报。已经离开了就不跑
 *   wait(promise)   等的不是请求（等确认框、等动效）时包一下，离开了同样抛 PageLeft
 *   poll(fn, ms)    马上跑一轮，每一轮跑完隔 ms 再跑下一轮（不叠着跑）；fn 包在 run 里，出错报出来、下一轮照常
 *   stream(path, onData, { onOpen, onError, events })  日志流（SSE），默认消息交给 onData，命名事件按 events 分发。
 *                   普通断线由浏览器重连，关闭后由路由重试。
 *                   每次连上（在第一条到以前）调一次 onOpen
 *   timer(fn, ms)   隔 ms 跑一次 fn（包在 run 里）
 *   on(target, type, fn, opts)  挂在页面外面的事件（window、document、别的元素）
 *   sub(store, fn)  订阅 core/data.js 的共用数据
 *   guard({ dirty, save, discard })  登记没保存的修改：dirty() 返回没存的项数（0 是干净的）；save() 存下，返回 false 表示没存成、留在这页；
 *                   discard() 丢掉草稿。一页可以登记好几处，问的时候项数加在一起。存的时候 dirty() 就报 0 的（存着时可以离开，
 *                   没存成另外提示），再给 saving()：正在存时返回真，嵌入模式里外层才知道要先问（见 unsaved）
 *   guard({ keepOnReload, onReload })  重新登录时保留向导草稿，调用 onReload() 补取数据。正常离开时不询问。
 *   guard({ stop })  登记一件离开就会中断的事（文件页正在上传）：登记着就算正在做，stop() 真的停下它，用户选了「离开」才调。
 *                   做完了调返回的函数注销；没做成的注销时带 { stay: true }：这时正开着问它的框的，留在原处，不带着人走
 *   child(el)       给页里换来换去的一块（详情页的标签、向导的步）单开一个小的生命周期，返回同样一套成员，另加 end()；el 不给就沿用外面的
 * poll、stream、timer、on、sub、guard 都返回提前收掉它的函数；收掉以后已经排着的回调也不再进来。
 */
function makeCtx(life, { el, params, shell }) {
  const own = stop => { life.cleanups.add(stop); return stop; };
  const ctx = {
    el,
    get params() { return params(); },
    // 离开以后取不到。请求收尾的代码这时还会跑（finally 里刷新向导按钮这一类），再让胶囊沉下去，就没有人让它浮回来了
    get shell() { return life.dead ? undefined : shell; },
    api: bindApi(life.signal),
    run(fn) {
      if (life.dead) return Promise.resolve();
      return (async () => fn())().catch(e => { if (!isLeft(e)) throw e; });
    },
    wait(p) {
      return untilLeft(life.signal, p);
    },
    poll(fn, ms) {
      if (life.dead) return () => {};
      let t = 0, stopped = false;
      const stop = own(() => { stopped = true; clearTimeout(t); life.cleanups.delete(stop); });
      const round = async () => {
        if (stopped || life.dead) return;
        try { await ctx.run(fn); } catch (e) { reportError(e); }
        if (!stopped && !life.dead) t = setTimeout(round, ms);
      };
      round();
      return stop;
    },
    stream(path, onData, { onOpen, onError, events } = {}) {
      if (life.dead) return () => {};
      let es, retry = 0, delay = 1000, notice = null;
      const receive = handler => e => {
        let data;
        try { data = JSON.parse(e.data); } catch { data = e.data; }
        call(() => handler(data, e));
      };
      // 一页可能重建多次连接。监听随各自的连接移除，不能等到退出页面才清理。
      const named = Object.entries(events || {}).map(([name, handler]) => [name, receive(handler)]);
      function clearNotice() {
        notice?.dismiss();
        notice = null;
      }
      function loginChanged() {
        clearTimeout(retry);
        clearNotice();
        if (!pendingLogin) {
          delay = 1000;
          connect();
        }
      }
      function connect() {
        retrying.delete(loginChanged);
        es = new EventSource(streamURL(path));
        es.onmessage = receive(onData);
        for (const [name, handler] of named) es.addEventListener(name, handler);
        es.onopen = e => {
          delay = 1000;
          clearNotice();
          if (onOpen) call(() => onOpen(e));
        };
        es.onerror = e => {
          // 普通断线由浏览器重连。代理返回 502 等响应时流会彻底关闭，需另建连接。
          if (es.readyState === EventSource.CLOSED) {
            closeStream();
            retrying.add(loginChanged);
            if (!pendingLogin) {
              retry = setTimeout(connect, delay);
              delay = Math.min(delay * 2, 30000);
              notice ??= opts.onStreamRetry?.();
            }
          }
          if (onError) call(() => onError(e, es));
        };
      }
      function closeStream() {
        for (const [name, handler] of named) es.removeEventListener(name, handler);
        es.onopen = es.onmessage = es.onerror = null;
        es.close();
      }
      connect();
      const stop = own(() => {
        retrying.delete(loginChanged);
        clearTimeout(retry);
        closeStream();
        clearNotice();
        life.cleanups.delete(stop);
      });
      return stop;
    },
    timer(fn, ms) {
      if (life.dead) return () => {};
      let id = 0;
      const stop = own(() => { clearTimeout(id); life.cleanups.delete(stop); });
      id = setTimeout(() => { stop(); ctx.run(fn).catch(reportError); }, ms);
      return stop;
    },
    on(target, type, fn, opts) {
      if (life.dead) return () => {};
      const f = e => { if (!life.dead) fn(e); };
      target.addEventListener(type, f, opts);
      const stop = own(() => { target.removeEventListener(type, f, opts); life.cleanups.delete(stop); });
      return stop;
    },
    sub(store, fn) {
      if (life.dead) return () => {};
      let stopped = false, off = () => {};
      const stop = own(() => { stopped = true; off(); life.cleanups.delete(stop); });
      off = store.subscribe(v => { if (!stopped && !life.dead) fn(v); });
      if (stopped) off(); // 头一下的回调里就收掉了
      return stop;
    },
    guard(g) {
      if (life.dead) return () => {};
      life.guards.add(g);
      if (g.stop) runningChanged();
      return ({ stay = false } = {}) => { if (life.guards.delete(g)) runningChanged(stay); };
    },
    child(childEl) {
      const kid = newLife(life);
      const c = makeCtx(kid, { el: childEl || el, params: () => ctx.params, shell });
      c.end = () => kid.end();
      return c;
    },
  };
  return ctx;
}

// ---------- 离开前拦 ----------

const dirtyNow = g => {
  try { return Number(g.dirty && g.dirty()) || 0; } catch (e) { reportError(e); return 0; }
};
const guardsOf = life => {
  const out = [];
  const walk = l => {
    for (const g of l.guards) out.push([g, l]);
    for (const k of l.kids) walk(k);
  };
  walk(life);
  return out;
};
const dirtyOf = life => guardsOf(life).map(([g, l]) => [g, dirtyNow(g), l]).filter(([, n]) => n > 0);
const runningOf = life => guardsOf(life).filter(([g]) => g.stop); // 离开就会中断的事
const heldUp = life => dirtyOf(life).length > 0 || runningOf(life).length > 0; // 离开以前有没有要问的
function keepOnReload(life) {
  let keep = heldUp(life);
  for (const [g] of guardsOf(life)) {
    if (!g.keepOnReload?.()) continue;
    keep = true;
    g.onReload?.();
  }
  return keep;
}

let opts = null; // start 交进来的：el、routes、aliases、fallback、shell、ask、askStop、onRunning、elsewhere
let cur = null; // 现在这一页：{ route, path, params, idx, life, ctx, el, inst }
let bypass = false; // 问过了、要刷新时不让 beforeunload 再问一遍
let leaving = null; // 正在问（或者正在存、正在丢）的那一次：{ p, within, box: 现在开着的框, watch: 要知道框开了的 onAsk }
let stopAsk = null; // 正开着问「离开就会中断」的框：{ life, over }
let running = false; // 现在这一页有没有离开就会中断的事（最近一次报给 onRunning 的）

// 离开就会中断的事开始了、注销了，或者它那一块换走了：有没有变了就报出去；正为它开着的框没有意义了，照 over 的 reason 收掉——
// 做完了、换走了的放行，没做成的（stay）留在原处，让人看得见报错
function runningChanged(stay) {
  const on = !!cur && runningOf(cur.life).length > 0;
  if (on !== running) {
    running = on;
    if (opts.onRunning) call(() => opts.onRunning(on, stay));
  }
  if (stay && leaving?.whole) leaving.failed.abort("cancel");
  if (stopAsk && !runningOf(stopAsk.life).length) stopAsk.over.abort(stay ? "stay" : "leave");
}

// 弹出一个框、等它答：开着的时候记在这一次询问上，告诉等着知道的每一个（见 confirmLeave 的 onAsk）
async function ansOf(turn, q) {
  turn.box = q;
  for (const f of turn.watch) f(q);
  try { return await q; } finally { turn.box = null; }
}

// 有离开就会中断的事时问 main.js 交进来的 askStop({ over })，它回 "leave" | "stay"。返回能不能走，不在这里停它
async function askStop(life, turn) {
  if (!runningOf(life).length) return true;
  const over = new AbortController();
  stopAsk = { life, over };
  try {
    return (await ansOf(turn, opts.askStop({ over: over.signal }))) === "leave";
  } catch (e) { reportError(e); return false; } finally { stopAsk = null; }
}

// 离开以前要问的都在这里问，返回能不能走。有没保存的修改时问 main.js 交进来的 ask({ count })，它回 "cancel" | "discard" | "save"。
// 两样都有时一个框一个框来：先问没保存的修改（丢了找不回来），再问离开就会中断的事（要上传的文件还在原处，能再传一次）；
// 都答完了才动手存、丢、停：先选了「不保存」、又在后一个框选了留下的，人没有走，改动不能已经丢了。
// turn 是这一次询问（见 leaving）：turn.within 同 confirmLeave 的 within。
// 选完以后再核对一遍：问的时候那一块可能已经换走了、注销了，或者已经存过了，这些跳过
async function ask(life, turn) {
  const { within } = turn;
  const dirty = dirtyOf(life);
  let choice = "";
  if (dirty.length) {
    const count = dirty.reduce((s, [, n]) => s + n, 0);
    // 只收起编辑区时上传会继续。整页离开时，上传失败也要撤销尚未答复的修改确认。
    try {
      choice = await ansOf(turn, opts.ask({ count, targetLanguage: turn.targetLanguage, over: turn.failed.signal }));
    } catch (e) { reportError(e); return false; }
    if (turn.failed.signal.aborted) return false;
    if (choice !== "discard" && choice !== "save") return false;
  }
  if (!within && !(await askStop(life, turn))) return false;
  if (turn.failed.signal.aborted) return false;
  for (const [g, , l] of dirty) {
    if (l.dead || !l.guards.has(g) || dirtyNow(g) <= 0) continue;
    if (choice === "discard") {
      try { await (g.discard && g.discard()); } catch (e) { reportError(e); }
    } else {
      // 选「保存」时这一块可能正在存：点了保存、请求还没回来又改了一处，马上离开。等到的是上一次的结果，
      // 后改的那处还没存，接着再存；存了几遍还有剩的就留在这页，不带着没存的走
      for (let n = 0; ; n++) {
        let ok;
        try { ok = await (g.save && g.save()); } catch (e) { reportError(e); ok = false; }
        if (ok === false || turn.failed.signal.aborted) return false;
        if (l.dead || !l.guards.has(g) || dirtyNow(g) <= 0) break;
        if (n >= 2) return false;
      }
    }
  }
  if (!within) {
    for (const [g, l] of runningOf(life)) {
      l.guards.delete(g); // 页面那边要等请求真断了才注销：这里先拿掉，紧接着再问一次离开时（关窗口会问两次）不算它还在做
      try { g.stop(); } catch (e) { reportError(e); }
    }
    runningChanged();
  }
  return true;
}

// 同时只问一次：正在问、正在存的时候又要问（又按了刷新、宿主又来问关窗），拿到的是同一次的结果；框正开着的，当场交给后来的 onAsk。
// 正在问的那一次只是收起页里的一块（within）、这次是真要离开的，等它答完接着问：它没有问过离开就会中断的事
function mayLeave(life, { within = false, onAsk = null, targetLanguage = "" } = {}) {
  if (leaving) {
    const turn = leaving;
    if (!within) turn.whole = true;
    if (onAsk) {
      turn.watch.add(onAsk);
      if (turn.box) onAsk(turn.box);
    }
    return turn.within && !within ? turn.p.then(ok => ok && mayLeave(life, { within, onAsk })) : turn.p;
  }
  // within 记录首次请求的范围。后来的整页离开也要受本次上传结果约束，包括等待保存期间。
  const turn = leaving = { p: null, within, whole: !within, targetLanguage, box: null,
    failed: new AbortController(), watch: new Set(onAsk ? [onAsk] : []) };
  turn.p = ask(life, turn).then(ok => ok && !turn.failed.signal.aborted).finally(() => { leaving = null; });
  return turn.p;
}

// ---------- 地址 ----------
// 路径一律整理成：以 / 开头、不带末尾的 /、每一段按 encodeURIComponent 编码（# 后面的中文浏览器会编码，这样比得上）。

const encodeSeg = s => { try { return encodeURIComponent(decodeURIComponent(s)); } catch { return encodeURIComponent(s); } };
const decodeSeg = s => { try { return decodeURIComponent(s); } catch { return s; } };

function normalize(path) {
  const segs = String(path || "").replace(/^#/, "").split("/").filter(Boolean);
  return "/" + segs.map(encodeSeg).join("/");
}

const hashPath = () => normalize(String(location.hash || "").startsWith("#token=") ? "" : location.hash);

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

// ---------- 历史记录 ----------
// 路由写的每一条历史都在 history.state 里记一个序号（同一个标签页里一条比一条大）。后退、前进来的换页被「取消」时，
// 浏览器的游标已经挪到别的那一条上了，用 history.go(差) 挪回原处，那一下引起的 hashchange 认出来不再处理；
// 没有序号的（地址栏里手打的、页面自己写 location.hash 的）不知道是新加的还是替换的，用 replaceState 写回原来那页。

const IDX = "mdIdx";
const at = () => { const s = history.state; return s && Number.isInteger(s[IDX]) ? s[IDX] : null; };
let pos = -1; // 游标所在那一条的序号（我们知道的）
let restoring = null; // history.go 挪回去时要回到的序号

// 确定要落到 target 这一页时才写地址
function land(w, target) {
  const url = "#" + target.path;
  const now = at();
  if (w.how === "push") {
    if (location.hash !== url) {
      pos = (now ?? pos) + 1;
      history.pushState({ [IDX]: pos }, "", url);
      return;
    }
    pos = now ?? pos;
  } else if (w.how === "replace" || w.how === "reload") {
    pos = now ?? pos;
  } else {
    pos = now ?? pos + 1; // 后退、前进、手打来的：游标已经在这一条上了；没序号的当它是新加的一条
  }
  if (now !== pos || location.hash !== url) history.replaceState({ [IDX]: pos }, "", url);
}

// 取消：地址和游标回到现在这一页
function restore() {
  const now = at();
  if (now !== null && now !== cur.idx) {
    restoring = cur.idx;
    history.go(cur.idx - now);
  } else if (now === null || location.hash !== "#" + cur.path) {
    history.replaceState({ [IDX]: cur.idx }, "", "#" + cur.path);
  }
  pos = cur.idx;
}

// ---------- 换页 ----------
// 换页的请求排着一个一个办，最后一个说了算：问离开的时候、新页的脚本或样式表还在加载时、旧页还在淡出时
// 又来了新的，这一次就不落地了（地址也不写），原页留着交给下一轮，直接去最后要去的那一页。问了以后选的是留下，排着的一起作废。

let want = null; // 最近一次要去的 { path, how: "push" | "replace" | "url" | "reload" }
let loginInfo = null; // 登录后刷新程序信息。跨换页请求共用，等待上限由 main.js 决定。
let busy = false;
let wake = null; // 等加载、等淡出时，来了新的就叫醒

function request(path, how) {
  want = { path, how };
  if (wake) { const w = wake; wake = null; w(); }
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

// 等 p，或者等到来了新的换页（先到哪个算哪个）。返回 { ok, v, e }，被新的打断时 ok 为 false、没有 e
function upTo(p) {
  const settled = Promise.resolve(p).then(v => ({ ok: true, v }), e => ({ ok: false, e }));
  if (want) return Promise.resolve({ ok: false });
  return Promise.race([settled, new Promise(r => { wake = () => r({ ok: false }); })]);
}

// 拆掉旧页以后、装上新页以前要记着的：焦点原来在不在旧页里、拆没拆过（要不要淡入）、旧页的淡出播完没有。跨好几轮也留着
const freshCarry = () => ({ focus: false, faded: false, fade: Promise.resolve() });
let carry = freshCarry();

async function visit(w) {
  const target = resolve(normalize(w.path));
  if (cur && w.how === "url" && target.path === cur.path) { land(w, target); cur.idx = pos; return; } // 转过来正好是这一页
  const again = !!cur && target.path === cur.path;
  const reloading = w.how === "reload"; // reload()：不问离开前拦、不走 update()，整页重装
  // 排队等着的时候已经换了页、或者这一页有了离开前要问的：这次重装作废（reload() 进队时查过一次，这里再查一次）
  if (reloading && (!cur || cur.path !== target.path || keepOnReload(cur.life))) return;
  if (cur && !reloading) {
    const ok = await mayLeave(cur.life);
    if (!ok) { want = null; restore(); return; } // 留下：问着的时候又来的那几次（连按后退、又点了别的）也是同一个回答，不再问一遍、更不能趁机走掉
    if (want) return; // 问的时候又来了新的：这一页留给下一轮，直接去最后要去的那一页
  }

  // 同一页，只是参数变了（或者再点一次），页面给了 update：只换里面那一块
  if (!reloading && cur && cur.route === target.route && cur.inst && typeof cur.inst.update === "function") {
    while (loginInfo && !want) await upTo(loginInfo);
    if (want) return;
    land(w, target);
    const c = cur;
    c.path = target.path;
    c.params = target.params;
    c.idx = pos;
    call(() => c.inst.update(target.params, { again }));
    return;
  }

  // 整页换：旧的马上结束（请求作废、轮询停掉），淡出的同时加载新的
  if (cur) {
    const old = cur;
    cur = null;
    carry.focus = carry.focus || old.el.contains(document.activeElement);
    call(() => old.inst && typeof old.inst.unmount === "function" && old.inst.unmount());
    old.life.end();
    old.el.inert = true;
    carry.faded = true;
    const fade = play(old.el, [{ opacity: 1 }, { opacity: 0 }], { dur: "--dur-page-out", ease: "--ease-in", fill: "forwards" }).then(() => old.el.remove());
    carry.fade = Promise.all([carry.fade, fade]);
  }
  const mod = await upTo(load(target.route));
  if (want) return; // 又要去别处了：这一页不装，样式表也不插
  if (!mod.ok) reportError(mod.e);
  else {
    const styles = loadStyles(mod.v.styles || []);
    const packs = loadPacks(["shell", ...mod.v.packs || []]); // 外壳的词包首屏没加载上时，换页时再试
    const st = await upTo(packs ? Promise.all([styles, packs]) : styles);
    if (want) return;
    if (!st.ok) reportError(st.e); // 样式表没加载上：报出来，页面照样装
  }
  await upTo(carry.fade);
  // 淡出或加载脚本期间也可能刚完成登录。
  while (loginInfo && !want) await upTo(loginInfo);
  if (want) return;
  land(w, target);
  mountPage(target, mod.ok ? mod.v : null);
}

function mountPage(target, mod) {
  const life = newLife(null);
  const el = document.createElement("section");
  el.className = "pg";
  el.tabIndex = -1;
  opts.el.append(el);
  const entry = { route: target.route, path: target.path, params: target.params, idx: pos, life, ctx: null, el, inst: null };
  entry.ctx = makeCtx(life, { el, params: () => entry.params, shell: opts.shell });
  cur = entry;
  const { focus, faded } = carry;
  carry = freshCarry();
  if (focus) el.focus({ preventScroll: true }); // 焦点原来在旧页面里：落到新页面上，不掉到 body 上
  if (faded) play(el, [{ opacity: 0 }, { opacity: 1 }], { dur: "--dur-page-in", ease: "--ease-out" });
  if (!mod || typeof mod.mount !== "function") return; // 没加载上（已经报过了）：留一页空的，地址照样算到这一页
  let r;
  try { r = mod.mount(entry.ctx); } catch (e) { if (!isLeft(e)) reportError(e); return; }
  if (r && typeof r.then === "function") {
    r.then(v => {
      if (!life.dead) entry.inst = v || null;
      else if (v && typeof v.unmount === "function") call(() => v.unmount()); // 还没装完就离开了
    }, e => { if (!isLeft(e)) reportError(e); });
  } else entry.inst = r || null;
}

// 页面的脚本；加载失败的不留，下次进来再试
function load(route) {
  if (!route.loading) {
    route.loading = Promise.resolve().then(route.page);
    route.loading.catch(() => { route.loading = null; });
  }
  return route.loading;
}

// ---------- 对外 ----------

let refreshWatched = false;
/**
 * 接刷新键。窗口版里浏览器自带的刷新键关掉了，主路由要等程序信息到了、引导走完才起来，在那以前也得能刷新，
 * 所以 main.js 一开始就调；start 里再调一次不重复接。
 */
export function watchRefresh() {
  if (refreshWatched) return;
  refreshWatched = true;
  // 刷新（F5、Ctrl+R；带 Alt 的不算）以前也问，本页的和本页以外的（elsewhere）都算。按住不放的连发、正在问或正在存、正在换页时再按，只拦下、不再问。
  // 关窗口在窗口版里由宿主先问页面（共用件那一批接，用 confirmLeave），局域网的浏览器里靠 beforeunload 兜底
  addEventListener("keydown", e => {
    if (!(e.key === "F5" || ((e.ctrlKey || e.metaKey) && (e.key === "r" || e.key === "R"))) || e.altKey) return;
    // 浏览器里没有离开确认时仍交给浏览器刷新。嵌入页的按键到不了外层窗口。
    if (!env.isWindow && !env.isEmbed && !refreshBlocked() && !needsConfirm()) return;
    e.preventDefault();
    e.stopPropagation();
    if (e.repeat) return;
    if (env.isEmbed && (!e.isTrusted || requestWindowRefresh(!!refreshBlocked()))) return;
    refresh();
  }, true);
}

const refreshBlocked = () => leaving || busy || opts?.elsewhere?.asking();
const needsConfirm = () => opts?.elsewhere?.held() || (cur && heldUp(cur.life));

/** 外层的按键和当前云服务器框转来的刷新共用确认流程。 */
export function refresh(revealOnly = false) {
  const far = opts?.elsewhere;
  if (revealOnly || refreshBlocked()) {
    // 只显示原先被推迟的离开确认，沿用它原来的目的地，不追加刷新。
    if (leaving?.box && far?.reveal && !far.asking()) {
      leaving.watch.add(far.reveal);
      far.reveal(leaving.box);
    }
    return;
  }
  if (!needsConfirm()) {
    if (env.isWindow || env.isEmbed) location.reload();
    return;
  }
  (far ? far.confirm() : confirmLeave()).then(ok => { if (ok) { bypass = true; location.reload(); } });
}

/**
 * 启动路由，main.js 调一次。o：
 *   el        页面容器（每装一页在里面放一个 .pg）
 *   routes    [{ path: "/inst/:name/:tab", page: () => import("../pages/inst/index.js") }]，参数段写 :名字，可省的写 :名字?
 *   onStreamRetry 日志流关闭后开始重试时显示提示，返回带 dismiss() 的对象，重连或离开时收起。
 *   aliases   旧地址对照表 [{ from: "/instances", to: "/" }]，from 的写法同 routes，to 是地址或 (params) => 地址；转的时候不留历史
 *   fallback  哪条都不认的地址去哪
 *   shell     交给每一页的 ctx.shell
 *   ask       有没保存的修改时问用户：ask({ count }) → Promise<"cancel" | "discard" | "save">
 *   askStop   有离开就会中断的事时问用户：askStop({ over }) → Promise<"leave" | "stay">。over 是信号：问着的时候那件事自己结束了就断开，
 *             reason 是该怎么收场（"leave" | "stay"），框照它自己收掉
 *   onRunning(on, stay) 上传开始或结束时通知宿主，失败结束时 stay 为真。
 *   elsewhere 本页以外、整页刷新也会中断的事（看着云服务器时，框里那一页正在上传）：{ held(), asking(), confirm() }。换页不碰它，只有刷新键看：
 *             held() 有没有，asking() 它的框是不是正开着；confirm() 把那边的和本页的都问一遍，返回 Promise<能不能刷新>，
 *             只有本页有事时也由它问（框要不要显示在云服务器界面上面，只有外壳知道）
 */
export function start(o) {
  opts = {
    ...o,
    routes: o.routes.map(r => ({ ...r, match: compile(r.path) })),
    aliases: (o.aliases || []).map(a => ({ ...a, match: compile(a.from) })),
  };
  pos = at() ?? -1;
  addEventListener("hashchange", () => {
    const back = restoring;
    restoring = null;
    if (back !== null && at() === back && cur && hashPath() === cur.path) return; // 取消以后自己挪回来的那一下
    request(hashPath(), "url");
  });
  // 页面里指向本程序地址的链接（href="#/…"）：在地址变以前先问离开前拦；指向当前地址的，回到这一页的起点
  delegate(document, "click", 'a[href^="#/"]', (e, a) => {
    if (e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || a.target === "_blank") return;
    e.preventDefault();
    request(a.getAttribute("href"), "push");
  });
  watchRefresh();
  if (!env.isWindow) {
    addEventListener("beforeunload", e => {
      if (bypass || !cur || !heldUp(cur.life)) return;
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

// 有些向导只要求重新登录后保留输入，普通换页时没有保存动作。
export function hasWizardDraft() {
  return !!cur && guardsOf(cur.life).some(([g]) => g.keepOnReload?.());
}

/**
 * 离开以前问一次：现在这一页有没保存的修改、有离开就会中断的事就问用户（同换页），返回 Promise<能不能走>。
 * 刷新键用它；窗口版的关窗确认（宿主调 __mdCloseAsk）那一批也用它。同时只问一次，正在问的时候再调拿到的是同一次的结果。o：
 *   within  true 时只是收起页里的一块（文件页关掉编辑区），人还在这一页：只问没保存的修改
 *   onAsk   每弹出一个框时当场调一次，交进去的是 ask / askStop 返回的那个（kit/confirm.js 的带着 api）；
 *           调的时候框已经开着（换页、标题栏的 × 先问出来的），马上拿那一个调一次
 */
export function confirmLeave(o) {
  return cur ? mayLeave(cur.life, o) : Promise.resolve(true);
}

/**
 * 把现在这一页整页重装一遍、数据重取（局域网里重新登录以后用）：不问离开前拦、不走页面的 update()。
 * 正在上传、存在未保存的修改或页面要求保留向导草稿时，不重装。共享数据照常刷新。
 * after：可选的 Promise。旧页照样马上拆掉，新页等它落定（成功、失败都算）再装——登录以后等程序信息刷新完，
 * 新页一装上就照着对的平台、对的本机与否画。
 */
export function reload(after) {
  if (after) {
    const info = loginInfo = Promise.resolve(after).catch(() => {});
    info.then(() => { if (loginInfo === info) loginInfo = null; });
  }
  // 保留草稿、换页途中没有当前页时也要记住等待条件。登录刷新不能覆盖用户已经选好的目标。
  if (!cur || keepOnReload(cur.life) || (after && busy)) return;
  request(cur.path, "reload");
}

/**
 * 现在这一页有几项没保存的修改（0 是干净的）。嵌入模式里据此告诉外层（core/host.js 的 watchUnsaved）。
 * 正在存的至少算一项：外层一走，框连同路上的请求一起没了，存没存成没有人知道。
 */
export const unsaved = () => (cur ? guardsOf(cur.life).reduce((s, [g]) => s + Math.max(dirtyNow(g), g.saving?.() ? 1 : 0), 0) : 0);

/** 现在这一页的地址和参数（还没装上时是 null）。 */
export const current = () => (cur ? { path: cur.path, params: cur.params } : null);
