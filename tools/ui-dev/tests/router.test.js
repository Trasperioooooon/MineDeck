// 路由和页面的生命周期（js/core/router.js）。
// 产品代码里不加只有测试才走的分支：测试用 Playwright 的 route 在根地址下托管一张夹具页（router-harness.html）和几个夹具页面，
// 夹具页照 main.js 的写法直接引真的 js/core/router.js 另起一个路由，自己登记路由表、旧地址和「离开前拦」的回调。
// 这些夹具只在浏览器里出现，不落进仓库的 internal/web/ui。
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>路由夹具</title>
<link rel="stylesheet" href="../themes.css"><link rel="stylesheet" href="styles/tokens.css"><link rel="stylesheet" href="styles/base.css"><link rel="stylesheet" href="styles/shell.css">
</head><body>
<main class="pages" id="pages"></main>
<nav><a id="to-a" href="#/a">A</a> <a id="to-b" href="#/b">B</a> <a id="to-old" href="#/old">旧</a> <a id="to-c2" href="#/c/2">C2</a></nav>
<script type="module">
import { configure } from "./js/core/api.js";
import * as router from "./js/core/router.js";
const T = window.T = {
  asks: [], answer: "cancel", askWait: null, failedAfterLeave: [], pages: {}, prevA: null,
  stopAsks: 0, answerStop: null, running: [], other: false, otherOpen: false, otherAsks: 0, answerOther: null, confirms: 0,
  go: router.go, current: router.current, confirmLeave: router.confirmLeave, reload: router.reload,
};
configure({ failedAfterLeave: e => T.failedAfterLeave.push({ name: e.name, status: e.status, raw: e.raw }) });
router.start({
  el: document.getElementById("pages"),
  routes: [
    { path: "/a", page: () => import("./fixture/a.js") },
    { path: "/b", page: () => import("./fixture/b.js") },
    { path: "/c/:x", page: () => import("./fixture/c.js") },
  ],
  aliases: [{ from: "/old", to: "/a" }, { from: "/c-old/:x", to: p => "/c/" + p.x }],
  fallback: "/b",
  shell: { tag: "外壳" },
  ask: async ({ count }) => {
    T.asks.push(count);
    if (T.askWait) await T.askWait;
    return T.answer;
  },
  // 离开就会中断的事：由用例答（answerStop），那件事自己结束了就照 over 的 reason 答（同 shell/guard.js 的框自己收掉）
  askStop: ({ over }) => new Promise(r => {
    T.stopAsks++;
    T.answerStop = r;
    over.addEventListener("abort", () => r(over.reason), { once: true });
  }),
  onRunning: on => { T.running.push(on); },
  // 本页以外、整页刷新会中断的事（云服务器外壳）：要它的用例先设 window.__far。T.other 有没有，问的时候由用例答，答了能走再问本页的（同 main.js）
  elsewhere: window.__far && {
    held: () => T.other,
    asking: () => T.otherOpen,
    confirm: async () => {
      T.confirms++;
      if (T.other) {
        T.otherOpen = true;
        const ok = await new Promise(r => { T.otherAsks++; T.answerOther = r; });
        T.otherOpen = false;
        if (!ok) return false;
      }
      return router.confirmLeave();
    },
  },
});
</script></body></html>`;

// A：请求、等待、轮询、定时器、外面的事件、离开前拦都挂上；样式表经 styles 声明
const PAGE_A = `export const styles = ["fixture/a.css"];
let n = 0;
export function mount(ctx) {
  window.T.prevA = window.T.pages.a || null;
  const s = window.T.pages.a = {
    id: ++n, styled: getComputedStyle(ctx.el).getPropertyValue("--fx-a").trim(), shell: ctx.shell.tag,
    get: [], put: [], waited: "", polls: 0, timer: false, pings: 0,
    dirty: 0, saveOK: true, saveThrow: false, saved: 0, discarded: 0, unmounted: false, stopped: 0, off: null,
    run: () => { s.off = ctx.guard({ stop: () => { s.stopped++; } }); }, // 开始一件离开就会中断的事；做完由用例调 off
    runInKid: () => { const kid = ctx.child(); kid.guard({ stop: () => { s.stopped++; } }); s.endKid = () => kid.end(); }, // 由页里的一块来做；那一块收掉由用例调 endKid
    runThrow: () => ctx.run(() => { throw new Error("普通错误"); }),
    putBad: () => ctx.run(async () => { await ctx.api.put("/api/config", { chromeColor: "not-hex" }); }),
    armTimer: ms => { ctx.timer(() => { s.timer = true; }, ms); },
    loopWaitGet: async count => {
      for (let i = 0; i < count; i++) {
        await ctx.wait(Promise.resolve(i));
        await ctx.api.get("/api/cores");
      }
    },
  };
  ctx.el.textContent = "A" + s.id;
  ctx.run(async () => { try { await ctx.api.get("/api/instances"); s.get.push("ok"); } catch (e) { s.get.push(e.name); throw e; } });
  ctx.run(async () => { try { await ctx.api.put("/api/config", { chromeColor: "#112233" }); s.put.push("ok"); } catch (e) { s.put.push(e.name); throw e; } });
  ctx.run(async () => { try { await ctx.wait(new Promise(r => setTimeout(r, 4000))); s.waited = "ok"; } catch (e) { s.waited = e.name; throw e; } });
  ctx.poll(() => { s.polls++; }, 30);
  ctx.on(window, "fx-ping", () => { s.pings++; });
  ctx.guard({
    dirty: () => s.dirty,
    save: async () => {
      s.saved++;
      if (s.holdSave) await s.holdSave; // 停在「正在存」
      if (s.saveThrow) throw new Error("保存炸了");
      if (s.leftOver) { s.dirty = --s.leftOver; return true; } // 存上了，途中又改出来的还剩着
      if (s.saveOK) s.dirty = 0;
      return s.saveOK;
    },
    discard: () => { s.discarded++; s.dirty = 0; },
  });
  return { unmount() { s.unmounted = true; s.onUnmount?.(); } };
}`;

// B：页里有一个回 A 的链接（测键盘换页），也挂 guard（测后退取消保住历史）
const PAGE_B = `let n = 0;
export function mount(ctx) {
  const s = window.T.pages.b = { id: ++n, dirty: 0, polls: 0, unmounted: false };
  ctx.el.textContent = "B" + s.id;
  ctx.poll(() => { s.polls++; }, 30);
  ctx.guard({ dirty: () => s.dirty, save: () => { s.dirty = 0; return true; }, discard: () => { s.dirty = 0; } });
  const a = document.createElement("a");
  a.id = "b-to-a"; a.href = "#/a"; a.setAttribute("aria-label", "去 A");
  ctx.el.append(a);
  return { unmount() { s.unmounted = true; } };
}`;

// C：参数变了走 update，换掉的那一块用 ctx.child() 单开一个生命周期；子块读取 ctx.params 确认跟着 update 变
const PAGE_C = `let n = 0;
export function mount(ctx) {
  const s = window.T.pages.c = { id: ++n, updates: [], kid: [], kidPolls: {}, kidParams: [], pagePolls: 0, param: ctx.params.x };
  ctx.poll(() => { s.pagePolls++; }, 30);
  let kid = null;
  const show = x => {
    if (kid) kid.end();
    const k = kid = ctx.child();
    s.param = ctx.params.x;
    s.kidParams.push(k.params.x);
    s.kidPolls[x] = 0;
    k.run(async () => { try { await k.api.get("/api/tunnels"); s.kid.push(x + ":ok"); } catch (e) { s.kid.push(x + ":" + e.name); throw e; } });
    k.poll(() => { s.kidPolls[x]++; }, 30);
    ctx.el.textContent = "C" + x;
  };
  show(ctx.params.x);
  return { update(p, o) { s.updates.push(p.x + (o.again ? "!" : "")); show(p.x); if (s.onUpdate) s.onUpdate(ctx); } };
}`;

async function harness(t, hash, extraSetup, o = {}) {
  const page = await t.open(hash, {
    ...o,
    path: "/router-harness.html",
    setup: async ctx => {
      await ctx.route("**/router-harness.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
      const js = { "a.js": PAGE_A, "b.js": PAGE_B, "c.js": PAGE_C };
      await ctx.route("**/fixture/*.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: js[r.request().url().split("/").pop()] || "" }));
      await ctx.route("**/styles/fixture/a.css", r => r.fulfill({ contentType: "text/css; charset=utf-8", body: ".pg { --fx-a: 1; }" }));
      if (extraSetup) await extraSetup(ctx);
    },
  });
  await page.waitForFunction(() => window.T && window.T.current());
  return page;
}

const at = page => page.evaluate(() => [location.hash, document.querySelector("#pages > .pg:last-child").textContent]);
const pageA = page => page.evaluate(() => window.T.pages.a);

module.exports = {
  ...Object.fromEntries(["待换页", "淡出中", "保留草稿"].map(when => [
    "程序信息在" + when + "开始等待，下一页沿用同一等待条件",
    async t => {
      const page = await harness(t, "#/a");
      await page.evaluate(when => {
        const login = () => T.reload(new Promise(r => { T.done = r; }));
        if (when === "待换页") T.go("/c/1");
        if (when === "保留草稿") { T.pages.a.dirty = 1; T.answer = "discard"; }
        if (when === "淡出中") T.pages.a.onUnmount = login;
        else login();
        T.go("/b");
      }, when);
      await page.waitForFunction(() => T.pages.a.unmounted && !document.querySelector(".pg[inert]"));
      await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
      t.eq(await page.evaluate(() => !!T.pages.b), false, "程序信息返回前目标页还未挂载");
      await page.evaluate(() => T.done());
      await page.waitForFunction(() => T.current()?.path === "/b");
      t.eq(await at(page), ["#/b", "B1"], "只装最后一页");
    },
  ])),

  "登录时已经发起换页，不用旧页重装覆盖目标": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => { T.go("/b"); T.reload(Promise.resolve()); });
    await page.waitForFunction(() => T.pages.b || T.pages.a.id === 2);
    t.eq(await at(page), ["#/b", "B1"], "仍去请求的页面");
  },

  "登录后等待程序信息时连续换页，只有最后一页在等待结束后挂载": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => {
      T.reload(new Promise(resolve => { T.ready = resolve; }));
      T.go("/c/1");
      T.go("/b");
    });
    await page.waitForFunction(() => T.pages.a.unmounted && !document.querySelector(".pg[inert]"));
    await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
    t.eq(await page.evaluate(() => [T.current(), !!T.pages.b, !!T.pages.c]), [null, false, false], "程序信息未返回，不提前挂载");
    await page.evaluate(() => T.ready());
    await page.waitForFunction(() => T.current()?.path === "/b");
    t.eq(await at(page), ["#/b", "B1"], "最后要去的页只装一次");
    t.eq(await page.evaluate(() => !!T.pages.c), false, "中间的页面没有挂载");
  },

  "离开以后：读、写、等待抛「已离开」，读断网、写不断网且真的写到后端；离开后失败的写走回调；ctx.run 只吞「已离开」": async t => {
    t.allowErrors = true; // 下面刻意发一个回 400 的 PUT 测 failedAfterLeave，浏览器会在控制台记一条 HTTP 400；末尾仍断言没有别的报错
    await t.startMock();
    await t.state({ holdReq: ["GET /api/instances", { method: "PUT", path: "/api/config", once: false }] });
    const page = await harness(t, "#/a");
    const failed = [], done = [];
    page.on("requestfailed", r => failed.push(r.method() + " " + new URL(r.url()).pathname));
    page.on("requestfinished", r => done.push(r.method() + " " + new URL(r.url()).pathname));
    await t.until(() => t.mock.state.heldReqs.length === 2, () => "两个请求被扣住，实际 " + t.mock.state.heldReqs.length);
    // 再发一个会 400 的写请求（也会被扣住），验证离开后失败走 failedAfterLeave
    await page.evaluate(() => { window.T.pages.a.putBad(); });
    await t.until(() => t.mock.state.heldReqs.length === 3, "第三个请求（bad PUT）被扣住");

    // ctx.run 只吞 PageLeft，普通错误照常往外报（这里显式接住验证，不留未接住的拒绝）
    const caught = await page.evaluate(() => window.T.pages.a.runThrow().then(() => "swallowed", e => e.message));
    t.eq(caught, "普通错误", "ctx.run 不该吞普通错误");

    let a = await pageA(page);
    t.eq([a.styled, a.shell], ["1", "外壳"], "样式表和 ctx.shell");
    await t.until(async () => (await pageA(page)).polls >= 3, "轮询在跑");

    // 等到真实点击的捕获阶段再计时。Playwright 等待链接可点击时，页面还没开始离开。
    // 同时挂一个不受生命周期管理的定时器，作为 120ms 已经过去的对照。
    await page.evaluate(() => {
      document.querySelector("#to-b").addEventListener("click", () => {
        window.T.pages.a.armTimer(120);
        setTimeout(() => { window.T.controlFired = true; }, 120);
      }, { capture: true, once: true });
    });
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b && document.querySelectorAll("#pages > .pg").length === 1);
    a = await pageA(page);
    t.eq([a.get, a.put, a.waited, a.unmounted], [["PageLeft"], ["PageLeft"], "PageLeft", true], "离开以后：读、写、等待抛 PageLeft，unmount 调过");
    t.eq(await at(page), ["#/b", "B1"], "到了 B");
    const polls = a.polls;
    await page.evaluate(() => dispatchEvent(new Event("fx-ping")));
    // 等 B 的轮询跑过几轮（已超过 A 的 120ms 定时器），避免死等
    await t.until(() => page.evaluate(() => window.T.controlFired && window.T.pages.b.polls >= 6), "对照定时器已触发，B 的轮询已跑多轮");
    a = await pageA(page);
    t.eq([a.polls, a.timer, a.pings], [polls, false, 0], "A 的轮询停了、定时器没响、外面的事件没再进来");
    t.ok(failed.includes("GET /api/instances"), "读的请求应连网络一起断掉：" + JSON.stringify(failed));

    await t.state({ holdReq: null }); // 放行扣住的写请求
    await t.until(() => t.mock.state.config.chromeColor === "#112233", () => "放行后写请求应真的写进后端，实际 " + t.mock.state.config.chromeColor);
    await t.until(() => page.evaluate(() => window.T.failedAfterLeave.length === 1), "离开后失败的写请求应交给 failedAfterLeave");
    const fal = await page.evaluate(() => window.T.failedAfterLeave[0]);
    t.eq([fal.name, fal.status], ["ApiError", 400], "failedAfterLeave 收到的报错对象");
    t.ok(t.errors.every(e => e.includes("status of 400")), "不应有 400 以外的页面报错：" + JSON.stringify(t.errors));
  },

  "样式表先加载完再装页面；进出同一页多次 <head> 里只留一份样式表": async t => {
    let releaseCSS, cssSeen;
    const cssReady = new Promise(r => { cssSeen = r; });
    const cssGate = new Promise(r => { releaseCSS = r; });
    const page = await t.open("#/a", {
      path: "/router-harness.html",
      setup: async ctx => {
        await ctx.route("**/router-harness.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
        const js = { "a.js": PAGE_A, "b.js": PAGE_B, "c.js": PAGE_C };
        await ctx.route("**/fixture/*.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: js[r.request().url().split("/").pop()] || "" }));
        await ctx.route("**/styles/fixture/a.css", async r => {
          cssSeen();
          await cssGate;
          await r.fulfill({ contentType: "text/css; charset=utf-8", body: ".pg { --fx-a: 1; }" });
        });
      },
    });
    await cssReady;
    // 给脚本加载足够时间，验证样式表未放行前页面不装
    await page.waitForFunction(() => !!window.T);
    t.eq(await page.evaluate(() => !!window.T.pages.a), false, "a.css 放行以前页面不该装上");
    releaseCSS();
    await page.waitForFunction(() => window.T.pages.a);
    t.eq((await pageA(page)).styled, "1", "a.css 放行以后页面装上且拿到了样式");
    // 进出 A 多次，<head> 里只有一份 a.css
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b);
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 2);
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b.id === 2);
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 3);
    t.eq(await page.evaluate(() => document.head.querySelectorAll('link[href$="fixture/a.css"]').length), 1, "<head> 里只该有一份 a.css");
  },

  "后退取消保住历史、再后退照样能到上一页；点链接和改地址取消也退回原页不重装": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => { window.T.pages.a.dirty = 2; window.T.answer = "cancel"; });
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.asks.length === 1), "点链接问了一次");
    t.eq(await page.evaluate(() => window.T.asks), [2], "问的时候说有 2 项没保存");
    t.eq(await at(page), ["#/a", "A1"], "点链接取消：还在 A");

    await page.evaluate(() => { location.hash = "#/b"; });
    await t.until(() => page.evaluate(() => window.T.asks.length === 2 && location.hash === "#/a"), "改地址取消后地址退回 #/a");
    t.eq(await at(page), ["#/a", "A1"], "改地址取消：还是 A1");

    // 第 1 条：A -> B，B 上有没保存的修改，后退到 A 时选取消，地址回到 B，history.length 不变，再后退一次照样能到 A
    await page.evaluate(() => { window.T.pages.a.dirty = 0; });
    await page.click("#to-b");
    await page.waitForFunction(() => location.hash === "#/b" && window.T.pages.b);
    const lenB = await page.evaluate(() => history.length);
    await page.evaluate(() => { window.T.pages.b.dirty = 1; window.T.answer = "cancel"; });
    await page.evaluate(() => history.back());
    await t.until(() => page.evaluate(() => window.T.asks.length === 3 && location.hash === "#/b"), "后退取消后地址回到 #/b");
    t.eq(await at(page), ["#/b", "B1"], "还在 B1，页面没重装");
    t.eq(await page.evaluate(() => [history.length, window.T.pages.b.unmounted]), [lenB, false], "history.length 不变，B 没卸载");

    await page.evaluate(() => { window.T.pages.b.dirty = 0; });
    await page.evaluate(() => history.back());
    await page.waitForFunction(() => location.hash === "#/a" && window.T.pages.a.id === 2);
    t.eq(await at(page), ["#/a", "A2"], "再后退一次照样能回到 A（上一条历史没被改写）");
  },

  "加载或询问中途又来换页：只落最后那页，中途那页不装、不留历史、容器里只有一页": async t => {
    let releaseB, bRequested;
    const bHit = new Promise(r => { bRequested = r; });
    const bGate = new Promise(r => { releaseB = r; });
    const page = await harness(t, "#/a", async ctx => {
      await ctx.route("**/fixture/b.js", async r => {
        bRequested();
        await bGate;
        await r.fulfill({ contentType: "text/javascript; charset=utf-8", body: PAGE_B });
      });
    });
    const lenA = await page.evaluate(() => history.length);
    await page.click("#to-b");
    await bHit;
    await page.click("#to-c2");
    await page.waitForFunction(() => window.T.pages.c && document.querySelectorAll("#pages > .pg").length === 1);
    releaseB();
    await t.until(() => page.evaluate(() => window.T.pages.c.pagePolls >= 2), "放行 B 后 C 照常运行");
    t.eq(await at(page), ["#/c/2", "C2"], "最终停在 C2");
    t.eq(await page.evaluate(() => [!!window.T.pages.b, history.length, document.querySelectorAll("#pages > .pg").length]),
      [false, lenA + 1, 1], "B 从未装过、历史里没有 B、页面里只有一个 .pg");
    await page.evaluate(() => history.back());
    await page.waitForFunction(() => location.hash === "#/a" && window.T.pages.a.id === 2);
    t.eq(await at(page), ["#/a", "A2"], "从 C 后退直接回到 A，跳过从未装上的 B");

    // 问「有未保存的修改」期间又来了换页：问完直接落到最后点的那一页
    await page.evaluate(() => {
      window.T.pages.a.dirty = 1;
      window.T.answer = "discard";
      window.T.askWait = new Promise(r => { window.__resolveAsk = r; });
    });
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.asks.length === 1), "进入询问");
    await page.click("#to-c2");
    await page.evaluate(() => { window.T.askWait = null; window.__resolveAsk(); });
    await page.waitForFunction(() => location.hash === "#/c/2" && window.T.pages.c.id === 2);
    t.eq(await page.evaluate(() => !!window.T.pages.b), false, "问着时改去 C：B 同样没装过");
  },

  "长驻页面反复 wait 和请求：落定以后 signal 上不再挂着 abort 监听": async t => {
    const page = await harness(t, "#/a", async ctx => {
      await ctx.addInitScript(() => {
        const live = new Set();
        window.__abortListeners = () => live.size;
        const origAdd = AbortSignal.prototype.addEventListener;
        const origRem = AbortSignal.prototype.removeEventListener;
        AbortSignal.prototype.addEventListener = function (type, fn, opts) {
          if (type === "abort") live.add(fn);
          return origAdd.call(this, type, fn, opts);
        };
        AbortSignal.prototype.removeEventListener = function (type, fn, opts) {
          if (type === "abort") live.delete(fn);
          return origRem.call(this, type, fn, opts);
        };
      });
    });
    // 先等 A 挂载时的初始读/写请求落定，避免它们在测量中途结束把基线拉低
    await t.until(async () => { const a = await pageA(page); return a.get.length === 1 && a.put.length === 1; }, "A 初始请求落定");
    const before = await page.evaluate(() => window.__abortListeners());
    await page.evaluate(() => window.T.pages.a.loopWaitGet(20));
    const after = await page.evaluate(() => window.__abortListeners());
    t.eq(after, before, "20 轮 wait + api.get 落定后 abort 监听数应回到基线（不累积）");
  },

  "离开前拦：「不保存」丢草稿、「保存」存成才走，返回 false 留下": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => { const s = window.T.pages.a; s.dirty = 1; s.saveOK = false; window.T.answer = "save"; });
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.pages.a.saved === 1), "调了 save");
    t.eq(await at(page), ["#/a", "A1"], "没存成：留在 A");
    await page.evaluate(() => { window.T.pages.a.saveOK = true; });
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b);
    t.eq(await page.evaluate(() => [window.T.pages.a.saved, window.T.pages.a.unmounted]), [2, true], "存成了：走了");
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 2);
    await page.evaluate(() => { window.T.pages.a.dirty = 3; window.T.answer = "discard"; });
    await page.evaluate(() => window.T.go("/b"));
    await page.waitForFunction(() => window.T.pages.b.id === 2);
    t.eq(await page.evaluate(() => [window.T.pages.a.discarded, window.T.pages.a.saved, window.T.asks]), [1, 0, [1, 1, 3]], "不保存：丢掉了、没存");
  },

  "guard 的 save() 抛错时留在原页，之后改好照常能换页": async t => {
    t.allowErrors = true;
    const page = await harness(t, "#/a");
    await page.evaluate(() => { const s = window.T.pages.a; s.dirty = 1; s.saveThrow = true; window.T.answer = "save"; });
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.pages.a.saved === 1) && t.errors.some(e => e.includes("保存炸了")), "save 抛错被报出");
    t.eq(await at(page), ["#/a", "A1"], "抛错后留在原页");
    await page.evaluate(() => { window.T.pages.a.saveThrow = false; window.T.pages.a.saveOK = true; });
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b);
    t.eq(await at(page), ["#/b", "B1"], "之后照常能换页");
    t.ok(t.errors.every(e => e.includes("保存炸了")), "不应有别的报错：" + JSON.stringify(t.errors));
    t.errors.length = 0; // 这一条就是故意让脚本抛错的，跑完不再查
  },

  "离开时选「保存」：存完还有剩的接着存、存干净了才走；存了三遍还有剩的留在原页": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => { Object.assign(window.T.pages.a, { dirty: 1, leftOver: 9 }); window.T.answer = "save"; });
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.pages.a.saved === 3), "存了三遍");
    await page.waitForTimeout(100);
    t.eq([await page.evaluate(() => window.T.pages.a.saved), ...await at(page)], [3, "#/a", "A1"], "还有剩的，留在原页，不会一直存下去");
    await page.evaluate(() => { Object.assign(window.T.pages.a, { saved: 0, leftOver: 2 }); });
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b);
    t.eq([await page.evaluate(() => window.T.pages.a.saved), await page.evaluate(() => window.T.asks.length), ...await at(page)], [2, 2, "#/b", "B1"], "第二遍存干净，只问一次就走");
  },

  "离开就会中断的事：选留下不停它，选离开停一次再走；问着时自己做完了直接走，没做成的留下；重装和刷新键也拦": async t => {
    const page = await harness(t, "#/a");
    const stopAsked = n => t.until(() => page.evaluate(k => window.T.stopAsks === k, n), async () => `问到第 ${n} 次，现在 ${await page.evaluate(() => window.T.stopAsks)}`);
    const toA = async id => { await page.click("#to-a"); await page.waitForFunction(n => window.T.pages.a.id === n && document.querySelectorAll("#pages > .pg").length === 1, id); };
    const toB = id => page.waitForFunction(n => window.T.pages.b && window.T.pages.b.id === n && document.querySelectorAll("#pages > .pg").length === 1, id);

    // 1. 留下：不停它，还在原页；再走一次选离开：停一次，走了
    await page.evaluate(() => window.T.pages.a.run());
    await page.click("#to-b");
    await stopAsked(1);
    await page.evaluate(() => window.T.answerStop("stay"));
    await page.click("#to-b");
    await stopAsked(2);
    t.eq([...await at(page), await page.evaluate(() => window.T.pages.a.stopped)], ["#/a", "A1", 0], "选留下：还在 A，没停它");
    await page.evaluate(() => window.T.answerStop("leave"));
    await toB(1);
    t.eq(await page.evaluate(() => [window.T.pages.a.stopped, window.T.asks]), [1, []], "选离开：停了一次；没有没存的修改，不问那一样");

    // 2. 问着的时候做完了：不用答，直接走，不再调 stop
    await toA(2);
    await page.evaluate(() => window.T.pages.a.run());
    await page.click("#to-b");
    await stopAsked(3);
    await page.evaluate(() => window.T.pages.a.off());
    await toB(2);
    t.eq(await page.evaluate(() => window.T.pages.a.stopped), 0, "做完了的不用停");

    // 3. 问着的时候没做成：留在原处；它已经不在做了，再走不问
    await toA(3);
    await page.evaluate(() => window.T.pages.a.run());
    await page.click("#to-b");
    await stopAsked(4);
    await page.evaluate(() => window.T.pages.a.off({ stay: true }));
    t.eq(await page.evaluate(() => window.T.confirmLeave()), true, "注销以后没有要问的了");
    t.eq(await at(page), ["#/a", "A3"], "没做成：还在 A");
    await page.click("#to-b");
    await toB(3);
    t.eq(await page.evaluate(() => window.T.stopAsks), 4, "再走时不问");

    // 4. 重新登录以后的重装、刷新键：正在做的时候都不打断
    await toA(4);
    await page.evaluate(() => { window.T.pages.a.run(); window.__stay = true; window.T.reload(); });
    await page.keyboard.press("F5");
    await stopAsked(5);
    await page.evaluate(() => window.T.answerStop("stay"));
    await page.waitForTimeout(100);
    t.eq([await page.evaluate(() => window.__stay), ...await at(page)], [true, "#/a", "A4"], "没重装、没刷新");
    // 正在问的时候再调，拿到的是同一次；onAsk 在弹出来那一下当场调，后来的那个当场拿到已经开着的框
    const r = await page.evaluate(() => {
      const shown = [];
      const p1 = window.T.confirmLeave({ onAsk: q => shown.push(typeof q.then) });
      const now = shown.length, p2 = window.T.confirmLeave({ onAsk: () => shown.push("又一个") });
      window.T.answerStop("stay");
      return Promise.all([p1, p2]).then(v => [now, shown, v]);
    });
    t.eq(r, [1, ["function", "又一个"], [false, false]], "同时只问一次");

    // 5. 选了离开以后紧接着再问一次（关窗口会问两次），页面那边还没来得及注销：不再问，也不再停一次
    const twice = await page.evaluate(async () => {
      const p = window.T.confirmLeave();
      window.T.answerStop("leave");
      const first = await p, late = new Promise(r => setTimeout(r, 1000, "又问了一次"));
      return [first, await Promise.race([window.T.confirmLeave(), late]), window.T.stopAsks, window.T.pages.a.stopped];
    });
    t.eq(twice, [true, true, 7, 1], "紧接着的第二次不再问");
  },

  "没保存的修改和离开就会中断的事都有：先问前一样、再问后一样，都答完了才存、丢、停": async t => {
    const page = await harness(t, "#/a");
    const stopAsked = n => t.until(() => page.evaluate(k => window.T.stopAsks === k, n), `问到第 ${n} 次`);
    const st = () => page.evaluate(() => { const a = window.T.pages.a; return { asks: window.T.asks.length, dirty: a.dirty, saved: a.saved, discarded: a.discarded, stopped: a.stopped }; });

    // 前一个框就取消：后一个不问
    await page.evaluate(() => { const a = window.T.pages.a; a.dirty = 2; a.run(); window.T.answer = "cancel"; });
    await page.click("#to-b");
    await t.until(async () => (await st()).asks === 1, "问了没保存的修改");
    t.eq([await page.evaluate(() => window.T.confirmLeave()), await page.evaluate(() => window.T.stopAsks)], [false, 0], "取消了就不再往下问");

    // 选「不保存」、后一个框选留下：人没走，改动还在
    await page.evaluate(() => { window.T.answer = "discard"; });
    await page.click("#to-b");
    await stopAsked(1);
    t.eq(await st(), { asks: 3, dirty: 2, saved: 0, discarded: 0, stopped: 0 }, "后一个框还没答：什么都没动");
    await page.evaluate(() => window.T.answerStop("stay"));
    await page.waitForTimeout(80);
    t.eq([await st(), ...await at(page)], [{ asks: 3, dirty: 2, saved: 0, discarded: 0, stopped: 0 }, "#/a", "A1"], "留下：改动没丢、没停它");

    // 选「保存」没存成：留下，也不停它
    await page.evaluate(() => { window.T.answer = "save"; window.T.pages.a.saveOK = false; });
    await page.click("#to-b");
    await stopAsked(2);
    await page.evaluate(() => window.T.answerStop("leave"));
    await t.until(async () => (await st()).saved === 1, "存过一次");
    await page.waitForTimeout(80);
    t.eq([await st(), ...await at(page)], [{ asks: 4, dirty: 2, saved: 1, discarded: 0, stopped: 0 }, "#/a", "A1"], "没存成：还在 A，没停它");

    // 都选走：先存上、再停、再走
    await page.evaluate(() => { window.T.pages.a.saveOK = true; });
    await page.click("#to-b");
    await stopAsked(3);
    await page.evaluate(() => window.T.answerStop("leave"));
    await page.waitForFunction(() => window.T.pages.b);
    t.eq(await st(), { asks: 5, dirty: 0, saved: 2, discarded: 0, stopped: 1 }, "存上了、停了、走了");

    // 后一个框开着时那件事做完了：照前一个框选的「不保存」丢掉，走
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 2);
    await page.evaluate(() => { const a = window.T.pages.a; a.dirty = 1; a.run(); window.T.answer = "discard"; });
    await page.click("#to-b");
    await stopAsked(4);
    await page.evaluate(() => window.T.pages.a.off());
    await page.waitForFunction(() => window.T.pages.b.id === 2);
    t.eq(await st(), { asks: 6, dirty: 0, saved: 0, discarded: 1, stopped: 0 }, "丢掉了草稿，不用停");
  },

  "问着的时候又换页：选了留下，后来那几次一并作废、只问一次、回到原来那条历史；选了离开，直接去最后那一页": async t => {
    const page = await harness(t, "#/b");
    await page.click("#to-c2");
    await page.waitForFunction(() => window.T.pages.c);
    await page.click("#to-a"); // 历史：B、C2、A，停在 A
    await page.waitForFunction(() => window.T.pages.a && document.querySelectorAll("#pages > .pg").length === 1);
    const st = () => page.evaluate(() => { const a = window.T.pages.a; return { asks: window.T.asks.length, stopAsks: window.T.stopAsks, dirty: a.dirty, stopped: a.stopped }; });
    const idx = () => page.evaluate(() => history.state.mdIdx);
    const home = await idx();
    const back = hash => page.evaluate(() => history.back()).then(() => t.until(() => page.evaluate(h => location.hash === h, hash), `后退到 ${hash}`));
    const settled = async what => {
      await t.until(async () => (await at(page))[0] === "#/a", `${what}：地址回到 A`);
      await page.waitForTimeout(120); // 等可能冒出来的第二次询问
      t.eq([...await at(page), await idx()], ["#/a", "A1", home], `${what}：还在原来那一页、原来那条历史上`);
    };

    // 没保存的修改：连着后退两次，取消
    await page.evaluate(() => {
      window.T.pages.a.dirty = 1;
      window.T.answer = "cancel";
      window.T.askWait = new Promise(r => { window.__resolveAsk = r; });
    });
    await back("#/c/2");
    await t.until(async () => (await st()).asks === 1, "问了一次");
    await back("#/b");
    await page.evaluate(() => { window.T.askWait = null; window.__resolveAsk(); });
    await settled("取消");
    t.eq(await st(), { asks: 1, stopAsks: 0, dirty: 1, stopped: 0 }, "取消：没有再问第二次，修改还在");

    // 离开就会中断的事：连着后退两次，留下；问着时又点了别的入口，也一样
    await page.evaluate(() => { const a = window.T.pages.a; a.dirty = 0; a.run(); });
    await back("#/c/2");
    await t.until(async () => (await st()).stopAsks === 1, "问了一次");
    await back("#/b");
    await page.evaluate(() => window.T.go("/c/2"));
    await page.evaluate(() => window.T.answerStop("stay"));
    await settled("留下");
    t.eq(await st(), { asks: 1, stopAsks: 1, dirty: 0, stopped: 0 }, "留下：没有再问第二次，没停它");

    // 问着的时候它没做成：框收掉、留在原处，排着的那次也不能把人带走
    await back("#/c/2");
    await t.until(async () => (await st()).stopAsks === 2, "又问了一次");
    await back("#/b");
    await page.evaluate(() => window.T.pages.a.off({ stay: true }));
    await settled("没做成");
    t.eq(await st(), { asks: 1, stopAsks: 2, dirty: 0, stopped: 0 }, "没做成：留在原处");

    // 选离开：只问一次，直接去最后要去的那一页，中途那页不装
    await page.evaluate(() => window.T.pages.a.run());
    await back("#/c/2");
    await t.until(async () => (await st()).stopAsks === 3, "再问一次");
    await page.click("#to-b");
    await page.evaluate(() => window.T.answerStop("leave"));
    await page.waitForFunction(() => window.T.pages.b.id === 2 && document.querySelectorAll("#pages > .pg").length === 1);
    t.eq([await st(), await page.evaluate(() => window.T.pages.c.id)], [{ asks: 1, stopAsks: 3, dirty: 0, stopped: 1 }, 1], "离开：停了一次，没有再问，C 没有再装");
  },

  "后来加入的也认得出正开着的框（onAsk）：框开着当场交给它、下一个框再交一次；没有框、正在存的时候不交": async t => {
    const page = await harness(t, "#/a");
    const seen = () => page.evaluate(() => window.__seen);
    // 两样都有：换页先把「没保存的修改」问出来，这时加入
    await page.evaluate(() => {
      window.__seen = [];
      window.__join = tag => window.T.confirmLeave({ onAsk: q => window.__seen.push(tag + " " + typeof q.then) });
      const a = window.T.pages.a;
      a.dirty = 1;
      a.run();
      window.T.answer = "discard";
      window.T.askWait = new Promise(r => { window.__resolveAsk = r; });
    });
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.asks.length === 1), "第一个框开着");
    await page.evaluate(() => { window.__late = window.__join("后来的"); });
    t.eq(await seen(), ["后来的 function"], "框开着：当场交");
    await page.evaluate(() => { window.T.askWait = null; window.__resolveAsk(); });
    await t.until(() => page.evaluate(() => window.T.stopAsks === 1), "第二个框开着");
    t.eq(await seen(), ["后来的 function", "后来的 function"], "第二个框也交给它");
    await page.evaluate(() => { window.__third = window.__join("再来的"); });
    t.eq((await seen()).slice(2), ["再来的 function"], "第二个框开着时才来的：交现在这个");
    await page.evaluate(() => window.T.answerStop("stay"));
    t.eq(await page.evaluate(() => Promise.all([window.__late, window.__third])), [false, false], "拿到的是同一次的结果");
    t.eq([await page.evaluate(() => [window.T.asks.length, window.T.stopAsks]), await at(page)], [[1, 1], ["#/a", "A1"]], "没有另问一遍");

    // 正在存（框已经收了）：没有框可认，不交
    await page.evaluate(() => {
      const a = window.T.pages.a;
      a.off();
      a.holdSave = new Promise(r => { window.__saved = r; });
      window.__seen = [];
      window.T.answer = "save";
      window.__first = window.T.confirmLeave();
    });
    await t.until(() => page.evaluate(() => window.T.pages.a.saved === 1), "正在存");
    await page.evaluate(() => { window.__late = window.__join("存着时来的"); });
    t.eq(await seen(), [], "没有框：不交");
    await page.evaluate(() => window.__saved());
    t.eq(await page.evaluate(() => Promise.all([window.__first, window.__late])), [true, true], "存完一起放行");

    // 只收起页里的一块时弹出来的框也认：真要离开的接在它后面，这时就该知道有框开着
    await page.evaluate(() => {
      window.T.pages.a.dirty = 1;
      window.T.answer = "cancel";
      window.T.askWait = new Promise(r => { window.__resolveAsk = r; });
      window.__inner = window.T.confirmLeave({ within: true });
      window.__outer = window.__join("真要离开的");
    });
    t.eq(await seen(), ["真要离开的 function"], "收起那一块的框开着：当场交");
    await page.evaluate(() => { window.T.askWait = null; window.__resolveAsk(); });
    t.eq(await page.evaluate(() => Promise.all([window.__inner, window.__outer])), [false, false], "取消：两边都不走");
    t.eq((await seen()).length, 1, "没有接着再问");
  },

  "重新登录以后的重装：问着时来的不顶掉正要去的那一页；排进去以后才有没保存的修改、正在做的事，也不装": async t => {
    const page = await harness(t, "#/a");
    // 问着的时候来的：不排进去，答了离开照样去 B
    await page.evaluate(() => window.T.pages.a.run());
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.stopAsks === 1), "问了");
    await page.evaluate(() => { window.T.reload(); window.T.answerStop("leave"); });
    await page.waitForFunction(() => window.T.pages.b && document.querySelectorAll("#pages > .pg").length === 1);
    t.eq([...await at(page), await page.evaluate(() => window.T.pages.a.id)], ["#/b", "B1", 1], "去了 B，A 没有重装");
    // 排进去的时候还没有要问的，轮到它的时候有了：不装，修改还在
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 2 && document.querySelectorAll("#pages > .pg").length === 1);
    await page.evaluate(() => { window.T.go("/b"); window.T.reload(); window.T.pages.a.dirty = 1; });
    // 排队的重装会在微任务中执行。淡出时旧节点仍在，直接核对路由和生命周期。
    t.eq(await page.evaluate(() => [window.T.current()?.path, window.T.pages.a.id, window.T.pages.a.dirty, window.T.pages.a.unmounted]),
      ["/a", 2, 1, false], "A 没有重装，修改还在");
    t.eq(await at(page), ["#/a", "A2"], "地址和页面仍是 A");
    // 正在做的事也一样。要在排进去以后、轮到它以前开始，中间又不能经过一次询问（问完会把它停掉）：借 C 换参数的那一刻
    await page.evaluate(() => { window.T.pages.a.dirty = 0; });
    await page.click("#to-c2");
    await page.waitForFunction(() => window.T.pages.c && document.querySelectorAll("#pages > .pg").length === 1);
    await page.evaluate(() => {
      const c = window.T.pages.c;
      window.T.running.length = 0;
      c.onUpdate = ctx => { c.onUpdate = null; window.T.reload(); ctx.guard({ stop: () => { c.stopped = true; } }); };
      window.T.go("/c/3");
    });
    await page.waitForFunction(() => window.T.running.length > 0);
    t.eq([...await at(page), await page.evaluate(() => [window.T.current()?.path, window.T.pages.c.id, window.T.pages.c.updates,
      !!window.T.pages.c.stopped, window.T.stopAsks, window.T.running])],
      ["#/c/3", "C3", ["/c/3", 1, ["3"], false, 1, [true]]], "换参后仍是原页面，上传未停止、没有询问或结束通知");
  },

  "有没有离开就会中断的事（onRunning）：从没有变成有、从有变回没有各报一次；做完、没做成、选离开、整块换走都会变回没有": async t => {
    const page = await harness(t, "#/a");
    const told = () => page.evaluate(() => window.T.running.splice(0));
    t.eq(await told(), [], "一开始没有，不报");
    // 两件一起做：只报一次有，都做完才报没有
    await page.evaluate(() => { const a = window.T.pages.a; a.run(); window.__off1 = a.off; a.run(); });
    t.eq(await told(), [true], "两件一起：报一次有");
    await page.evaluate(() => window.__off1());
    t.eq(await told(), [], "还有一件在做");
    await page.evaluate(() => { const a = window.T.pages.a; a.off({ stay: true }); a.off(); window.__off1(); });
    t.eq(await told(), [false], "都完了才报没有；重复注销不再报");
    // 选离开：答完的那一刻已经报过没有了（关窗口紧接着就要用）
    await page.evaluate(() => window.T.pages.a.run());
    t.eq(await told(), [true], "又有了");
    t.eq(await page.evaluate(async () => {
      const p = window.T.confirmLeave().then(ok => [ok, ...window.T.running.splice(0)]);
      window.T.answerStop("leave");
      return p;
    }), [true, false], "选离开：答完就是没有");
    // 做着它的那一块收掉了、没人注销：跟着没有了；正为它问着的，收框放行
    await page.evaluate(() => window.T.pages.a.runInKid());
    t.eq(await told(), [true], "页里的一块在做");
    await page.evaluate(() => window.T.pages.a.endKid());
    t.eq(await told(), [false], "那一块收掉了：跟着没有了");
    await page.evaluate(() => window.T.pages.a.runInKid());
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.stopAsks === 2), "问了");
    await page.evaluate(() => window.T.pages.a.endKid());
    await page.waitForFunction(() => window.T.pages.b);
    t.eq([await told(), await page.evaluate(() => window.T.prevA === null && window.T.pages.a.stopped)], [[true, false], 1], "问着时那一块收掉了：不用再答，照走；没有再去停它");
    // 没保存的修改不算
    await page.evaluate(() => { window.T.pages.b.dirty = 1; });
    t.eq([await page.evaluate(() => { window.T.answer = "cancel"; return window.T.confirmLeave(); }), await told()], [false, []], "没保存的修改不报");
  },

  "等待异步保存时上传失败，保存完成后也不离开": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => {
      const a = T.pages.a;
      a.run();
      a.dirty = 1;
      a.holdSave = new Promise(r => { T.finish = r; });
      T.answer = "save";
      T.result = T.confirmLeave();
    });
    await page.waitForFunction(() => T.stopAsks === 1);
    await page.evaluate(() => T.answerStop("leave"));
    await page.waitForFunction(() => T.pages.a.saved === 1);
    t.eq(await page.evaluate(() => {
      T.pages.a.off({ stay: true });
      T.finish();
      return T.result;
    }), false, "上传失败撤销本次离开");
    t.eq(await page.evaluate(() => T.confirmLeave()), true, "后续离开不受影响");
  },

  "收起编辑区的确认期间又要离开，上传失败不再放行": async t => {
    const page = await harness(t, "#/a");
    const result = await page.evaluate(async () => {
      const a = T.pages.a;
      a.run();
      a.dirty = 1;
      T.answer = "discard";
      T.askWait = new Promise(r => { T.finish = r; });
      const inside = T.confirmLeave({ within: true });
      const outside = T.confirmLeave();
      a.off({ stay: true });
      T.finish();
      return [await inside, await outside, a.dirty, a.discarded];
    });
    t.eq(result, [false, false, 1, 0], "撤销整次询问，保留修改");
  },

  "只收起页里的一块（within）：只问没保存的修改；这时又真要离开的，等它答完接着问离开就会中断的事": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => {
      const a = window.T.pages.a;
      a.run();
      a.dirty = 1;
      window.T.answer = "discard";
    });
    t.eq(await page.evaluate(() => window.T.confirmLeave({ within: true })), true, "收起一块：答完就行");
    t.eq(await page.evaluate(() => [window.T.stopAsks, window.T.pages.a.discarded, window.T.pages.a.stopped]), [0, 1, 0], "没问、也没停正在做的那件事");
    await page.evaluate(() => {
      window.T.pages.a.dirty = 1;
      window.T.askWait = new Promise(r => { window.__resolveAsk = r; });
      window.__inner = window.T.confirmLeave({ within: true });
      window.__outer = window.T.confirmLeave();
      window.__resolveAsk();
    });
    t.eq(await page.evaluate(() => window.__inner), true, "收起那一块的先答完");
    await t.until(() => page.evaluate(() => window.T.stopAsks === 1), "真要离开的接着问");
    await page.evaluate(() => window.T.answerStop("stay"));
    t.eq(await page.evaluate(() => window.__outer), false, "选了留下");
    t.eq(await page.evaluate(() => [window.T.asks, window.T.pages.a.stopped]), [[1, 1], 0], "没保存的修改只问了那一次");
  },

  "刷新键：取消、保存失败、连发和带 Alt 都不刷新；不保存和保存成功真的刷新": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => {
      window.T.pages.a.dirty = 1;
      window.T.answer = "cancel";
      window.__stay = true;
      window.T.askWait = new Promise(r => { window.__resolveAsk = r; });
    });
    // 带 Alt 的不算刷新
    await page.keyboard.press("Alt+F5");
    await page.keyboard.press("Control+Alt+r");
    t.eq(await page.evaluate(() => window.T.asks.length), 0, "带 Alt 的按键不应触发询问");
    // 按 F5 进入询问，期间连发和再按不叠出第二次询问
    await page.keyboard.press("F5");
    await t.until(() => page.evaluate(() => window.T.asks.length === 1), "按 F5 问了一次");
    await page.evaluate(() => {
      dispatchEvent(new KeyboardEvent("keydown", { key: "F5", repeat: true, cancelable: true }));
      dispatchEvent(new KeyboardEvent("keydown", { key: "F5", cancelable: true }));
    });
    await page.evaluate(() => { window.T.askWait = null; window.__resolveAsk(); });
    // 等 leaving 解开再做一次 confirmLeave（确认前一次已落定、没刷新）
    t.eq(await page.evaluate(() => window.T.confirmLeave()), false, "选了取消，未刷新且可再次询问");
    t.eq(await page.evaluate(() => [window.__stay, window.T.asks.length]), [true, 2], "连发没叠问，页面也没刷新");

    // 保存失败不刷新
    await page.evaluate(() => { window.T.pages.a.saveOK = false; window.T.answer = "save"; });
    await page.keyboard.press("F5");
    await t.until(() => page.evaluate(() => window.T.pages.a.saved === 1), "调了 save");
    t.eq(await page.evaluate(() => window.__stay), true, "保存失败不刷新");

    // 选「不保存」真的刷新
    await page.evaluate(() => { window.T.answer = "discard"; });
    await Promise.all([page.waitForNavigation(), page.keyboard.press("F5")]);
    await page.waitForFunction(() => window.T && window.T.pages.a);
    t.eq(await page.evaluate(() => window.__stay === undefined), true, "选「不保存」应真的刷新");

    // 选「保存」且成功真的刷新
    await page.evaluate(() => { window.T.pages.a.dirty = 1; window.T.pages.a.saveOK = true; window.T.answer = "save"; window.__stay2 = true; });
    await Promise.all([page.waitForNavigation(), page.keyboard.press("Control+r")]);
    await page.waitForFunction(() => window.T && window.T.pages.a);
    t.eq(await page.evaluate(() => window.__stay2 === undefined), true, "选「保存」且成功应真的刷新");
  },

  "窗口版里刷新键由页面自己刷新（宿主关掉了浏览器自带的功能键）：没什么要问时拦下按键并刷新，连发只拦下不重复刷，带 Alt 的不管；浏览器里照旧不拦": async t => {
    const press = (page, key) => page.evaluate(k => document.body.dispatchEvent(new KeyboardEvent("keydown", { ...k, bubbles: true, cancelable: true })), key); // 没拦回 true
    let page = await harness(t, "#/a", null, { host: true });
    await page.evaluate(() => { window.__stay = true; });
    t.eq([await press(page, { key: "F5", altKey: true }), await press(page, { key: "r", ctrlKey: true, altKey: true }), await press(page, { key: "F5", repeat: true })], [true, true, false], "带 Alt 的不管；连发拦下");
    await page.waitForTimeout(150);
    t.eq(await page.evaluate(() => window.__stay), true, "连发和带 Alt 的都没有刷新");
    for (const key of ["F5", "Control+r"]) {
      await page.evaluate(() => { window.__stay = true; });
      await Promise.all([page.waitForNavigation(), page.keyboard.press(key)]);
      await page.waitForFunction(() => window.T && window.T.current());
      t.eq(await page.evaluate(() => window.__stay === undefined), true, `${key}：页面刷新了`);
    }
    // 刷新键被拦下（没有交给浏览器）：宿主那一项万一没关成，也不会刷两次
    await page.evaluate(() => { window.__stay = true; });
    const [passed] = await Promise.all([press(page, { key: "F5" }).catch(() => false), page.waitForNavigation()]);
    t.eq(passed, false, "窗口版：按键拦下");
    // 浏览器里（没有宿主）：不拦，由浏览器自己刷新
    page = await harness(t, "#/a");
    await page.evaluate(() => { window.__stay = true; });
    t.eq([await press(page, { key: "F5" }), await press(page, { key: "r", ctrlKey: true })], [true, true], "浏览器里不拦");
    await page.waitForTimeout(150);
    t.eq(await page.evaluate(() => window.__stay), true, "浏览器里页面自己不刷新");
  },

  "主路由还没起来的时候刷新键也能用（窗口版里浏览器自带的关掉了）：程序信息迟迟不回、引导里的两页都刷得动；从引导进了首页，按一次只刷一次": async t => {
    const DF = ["D:\\MineDeck\\runtimes\\frpc", "D:\\MineDeck\\cache\\frpc", "D:\\MineDeck\\MineDeck.exe"];
    const reloads = async (page, key, sel, what) => {
      let loads = 0;
      const on = () => { loads++; };
      page.on("load", on);
      await page.keyboard.press(key);
      await t.until(() => loads > 0, `${what}：${key} 刷新`);
      await page.waitForSelector(sel, { state: "attached" });
      await page.waitForTimeout(500);
      page.off("load", on);
      t.eq(loads, 1, `${what}：${key} 只刷一次`);
    };
    let page = await t.open("#/", { host: true, setup: ctx => ctx.route("**/api/app", () => { /* 一直不回 */ }) });
    await reloads(page, "F5", "#pages", "程序信息没回来");
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    page = await t.open("#/", { host: true, defender: DF });
    await page.waitForSelector(".wl-agree");
    for (const key of ["F5", "Control+r"]) await reloads(page, key, ".wl-agree", "协议那一页");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector('[data-wl="skip"]:not(.is-off)');
    await reloads(page, "F5", '[data-wl="skip"]:not(.is-off)', "排除项那一页");
    await page.click('[data-wl="skip"]');
    await page.waitForSelector("#dock:not([hidden])");
    await page.waitForSelector("#pages > .pg");
    await page.waitForTimeout(500);
    for (const key of ["F5", "Control+r"]) await reloads(page, key, "#pages > .pg", "从引导进了首页");
  },

  "刷新键也看本页以外的（elsewhere）：有就照它问，问着时再按只拦下；答留下不刷新，答离开再问本页的，都过了才刷新；只有本页有事也由它问；换页不看它": async t => {
    const page = await harness(t, "#/a", ctx => ctx.addInitScript(() => { window.__far = true; }));
    const press = key => page.evaluate(k => document.body.dispatchEvent(new KeyboardEvent("keydown", { ...k, bubbles: true, cancelable: true })), key); // 没拦回 true
    const F5 = { key: "F5" }, R = { key: "r", ctrlKey: true };
    const n = () => page.evaluate(() => [window.T.otherAsks, window.T.asks.length, window.__stay === true]);
    await page.evaluate(() => { window.__stay = true; });
    t.eq([await press(F5), await press(R), await n()], [true, true, [0, 0, true]], "哪边都没有：不拦");
    await page.evaluate(() => { window.T.other = true; });
    t.eq([await press(F5), await press(F5), await press(R), await n()], [false, false, false, [1, 0, true]], "有：拦下、问一次，问着时再按只拦下");
    await page.evaluate(() => window.T.answerOther(false));
    await page.waitForTimeout(80);
    t.eq([await press({ key: "F5", repeat: true }), await n()], [false, [1, 0, true]], "留下：没刷新；按住不放的连发只拦下");
    // 本页也有没保存的修改：先问那边、再问本页；本页取消就不刷新
    await page.evaluate(() => { window.T.pages.a.dirty = 1; window.T.answer = "cancel"; });
    await press(R);
    t.eq(await n(), [2, 0, true], "先问那边");
    await page.evaluate(() => window.T.answerOther(true));
    await t.until(async () => (await n())[1] === 1, "再问本页");
    await page.waitForTimeout(80);
    t.eq([await n(), await page.evaluate(() => window.T.pages.a.dirty)], [[2, 1, true], 1], "本页取消：没刷新，修改还在");
    // 只有本页有事：也经它问（外壳要把框标成窗口本身的事）
    await page.evaluate(() => { window.T.other = false; });
    t.eq([await press(F5), await page.evaluate(() => window.T.confirms)], [false, 3], "只有本页有事：也经它问");
    await t.until(async () => (await n())[1] === 2, "问了本页");
    await page.waitForTimeout(80);
    t.eq(await n(), [2, 2, true], "没去问那边，取消了没刷新");
    // 那边的框不是刷新键问出来的，开着时按也只拦下
    await page.evaluate(() => { window.T.pages.a.dirty = 0; window.T.otherOpen = true; });
    t.eq([await press(F5), await n(), await page.evaluate(() => window.T.confirms)], [false, [2, 2, true], 3], "那边正开着框：只拦下、不去问");
    await page.evaluate(() => { window.T.otherOpen = false; window.T.other = true; });
    // 换页不拿掉那边的东西，不看它
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b);
    t.eq((await n())[0], 2, "换页不问那边");
    await press(F5);
    await page.evaluate(() => window.T.answerOther(true));
    await page.waitForFunction(() => window.__stay === undefined && window.T && window.T.current());
  },

  "参数变了走 update（含中文参数）、子块 params 跟着变；整页离开停掉未手收的子块和整页轮询；再点当前地址重装": async t => {
    await t.startMock();
    await t.state({ holdReq: "GET /api/tunnels" });
    const page = await harness(t, "#/c/1");
    await t.until(() => t.mock.state.heldReqs.length === 1, "第一块的请求被扣住");
    await page.click("#to-c2");
    await page.waitForFunction(() => window.T.pages.c.kid.length === 2);
    let c = await page.evaluate(() => window.T.pages.c);
    t.eq([c.id, c.updates, c.kid, c.kidParams], [1, ["2"], ["1:PageLeft", "2:ok"], ["1", "2"]], "走了 update，子块 params 跟着变");
    const len = await page.evaluate(() => history.length);
    const k1 = c.kidPolls["1"], pp = c.pagePolls;
    await t.until(() => page.evaluate(p0 => window.T.pages.c.kidPolls["2"] >= 3 && window.T.pages.c.pagePolls > p0, pp), "第二块和整页轮询在跑");
    c = await page.evaluate(() => window.T.pages.c);
    t.eq(c.kidPolls["1"], k1, "第一块的轮询停了");

    await page.click("#to-c2");
    await page.waitForFunction(() => window.T.pages.c.updates.length === 2);
    t.eq(await page.evaluate(() => [window.T.pages.c.updates, location.hash, history.length]), [["2", "2!"], "#/c/2", len], "再点当前地址：update 带 again，不多一条历史");

    // 中文参数解码正确
    await page.evaluate(() => { location.hash = "#/c/%E7%94%9F%E5%AD%98"; });
    await page.waitForFunction(() => window.T.pages.c.param === "生存");
    c = await page.evaluate(() => window.T.pages.c);
    t.eq([c.param, c.kidParams[c.kidParams.length - 1]], ["生存", "生存"], "中文参数解出来是「生存」");

    // 整页离开 C（不手动 end 子块）：子块和整页的轮询都停掉
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a && document.querySelectorAll("#pages > .pg").length === 1);
    const snap = await page.evaluate(() => ({
      kZh: window.T.pages.c.kidPolls["生存"],
      pp: window.T.pages.c.pagePolls,
      ap: window.T.pages.a.polls,
    }));
    await t.until(() => page.evaluate(a0 => window.T.pages.a.polls >= a0 + 4, snap.ap), "离开后 A 跑了多轮");
    c = await page.evaluate(() => window.T.pages.c);
    t.eq([c.kidPolls["生存"], c.pagePolls], [snap.kZh, snap.pp], "整页离开后没手动 end 的子块和整页轮询都停了");

    // 没有 update 的页面，再点当前地址整页重装：旧实例 unmount、旧 .pg 拿掉、历史没多
    const lenA = await page.evaluate(() => history.length);
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 2 && document.querySelectorAll("#pages > .pg").length === 1);
    t.eq(await at(page), ["#/a", "A2"], "整页重装回到起点");
    t.eq(await page.evaluate(() => [window.T.prevA.unmounted, document.querySelectorAll("#pages > .pg").length, history.length]),
      [true, 1, lenA], "旧实例调了 unmount、旧 .pg 拿掉了、历史没多");
    await t.state({ holdReq: null });
  },

  "旧页真在淡出时又点了同一个入口：不多留一条历史、新页只装一次": async t => {
    const page = await harness(t, "#/b"); // 先装过一次 B，让 b.js 进缓存，这样 A -> B 时 B 不会卡在脚本下载，第二下真的点在 A 淡出途中
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a && document.querySelectorAll("#pages > .pg").length === 1);
    const len = await page.evaluate(() => history.length);
    await page.click("#to-b");
    // 等旧页进入淡出（inert 已经设上、还没移出 DOM）时立刻点第二下
    await page.waitForFunction(() => {
      const pgs = document.querySelectorAll("#pages > .pg");
      return pgs.length === 1 && pgs[0].inert;
    });
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b.id === 2 && document.querySelectorAll("#pages > .pg").length === 1 && !document.querySelector("#pages > .pg").inert);
    t.eq(await page.evaluate(() => [history.length, window.T.pages.b.id, document.querySelectorAll("#pages > .pg").length]),
      [len + 1, 2, 1], "淡出中途再点：历史只多 1、B 只装这一次、容器里只有一页");
  },

  "键盘换页：焦点落到新页上，整页不画焦点环（boxShadow 和 outline 都没有）": async t => {
    const page = await harness(t, "#/b");
    await page.focus("#b-to-a");
    await page.keyboard.press("Enter");
    await page.waitForFunction(() => window.T.pages.a && document.querySelectorAll("#pages > .pg").length === 1);
    const r = await page.evaluate(() => {
      const pg = document.querySelector("#pages > .pg"), cs = getComputedStyle(pg);
      return [document.activeElement === pg, cs.boxShadow, cs.outlineStyle];
    });
    t.eq(r, [true, "none", "none"], "焦点落在新页上且既无 box-shadow 也无 outline");
  },

  "旧地址转过去不留历史，认不出的地址去 fallback": async t => {
    const page = await harness(t, "#/old");
    await page.waitForFunction(() => window.T.pages.a);
    t.eq(await page.evaluate(() => location.hash), "#/a", "打开时就是旧地址：转到 #/a");
    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b);
    const len = await page.evaluate(() => history.length);
    await page.click("#to-old");
    await page.waitForFunction(() => location.hash === "#/a" && window.T.pages.a.id === 2);
    t.eq(await page.evaluate(() => history.length), len + 1, "点旧地址的链接：只多一条历史");
    await page.evaluate(() => history.back());
    await page.waitForFunction(() => location.hash === "#/b" && window.T.pages.b.id === 2);
    await page.evaluate(() => { location.hash = "#/c-old/7"; });
    await page.waitForFunction(() => location.hash === "#/c/7" && window.T.pages.c);
    t.eq(await at(page), ["#/c/7", "C7"], "带参数的旧地址");
    await page.evaluate(() => { location.hash = "#/nope/x"; });
    await page.waitForFunction(() => window.T.pages.b.id === 3);
    t.eq(await at(page), ["#/b", "B3"], "认不出的去 fallback");
  },
};
