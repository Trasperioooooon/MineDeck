// 路由和页面的生命周期（js/core/router.js）。
// 产品代码里不加只有测试才走的分支：测试用 Playwright 的 route 在 /next/ 下托管一张夹具页（router-harness.html）和几个夹具页面，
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
import * as router from "./js/core/router.js";
const T = window.T = { asks: [], answer: "cancel", pages: {}, go: router.go, current: router.current };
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
  ask: async ({ count }) => { T.asks.push(count); return T.answer; },
});
</script></body></html>`;

// A：请求、等待、轮询、定时器、外面的事件、离开前拦都挂上；样式表经 styles 声明
const PAGE_A = `export const styles = ["fixture/a.css"];
let n = 0;
export function mount(ctx) {
  const s = window.T.pages.a = { id: ++n, styled: getComputedStyle(ctx.el).getPropertyValue("--fx-a").trim(), shell: ctx.shell.tag,
    get: [], put: [], waited: "", polls: 0, timer: false, pings: 0, dirty: 0, saveOK: true, saved: 0, discarded: 0, unmounted: false };
  ctx.el.textContent = "A" + s.id;
  ctx.run(async () => { try { await ctx.api.get("/api/instances"); s.get.push("ok"); } catch (e) { s.get.push(e.name); throw e; } });
  ctx.run(async () => { try { await ctx.api.put("/api/config", {}); s.put.push("ok"); } catch (e) { s.put.push(e.name); throw e; } });
  ctx.run(async () => { try { await ctx.wait(new Promise(r => setTimeout(r, 4000))); s.waited = "ok"; } catch (e) { s.waited = e.name; throw e; } });
  ctx.poll(() => { s.polls++; }, 40);
  ctx.timer(() => { s.timer = true; }, 700);
  ctx.on(window, "fx-ping", () => { s.pings++; });
  ctx.guard({
    dirty: () => s.dirty,
    save: async () => { s.saved++; if (s.saveOK) s.dirty = 0; return s.saveOK; },
    discard: () => { s.discarded++; s.dirty = 0; },
  });
  return { unmount() { s.unmounted = true; } };
}`;
// B：页里有一个回 A 的链接（没有字，不影响 textContent），测键盘换页
const PAGE_B = `let n = 0;
export function mount(ctx) {
  window.T.pages.b = { id: ++n };
  ctx.el.textContent = "B" + n;
  const a = document.createElement("a");
  a.id = "b-to-a"; a.href = "#/a"; a.setAttribute("aria-label", "去 A");
  ctx.el.append(a);
}`;
// C：参数变了走 update，换掉的那一块用 ctx.child() 单开一个生命周期
const PAGE_C = `let n = 0;
export function mount(ctx) {
  const s = window.T.pages.c = { id: ++n, updates: [], kid: [], kidPolls: {}, pagePolls: 0 };
  ctx.poll(() => { s.pagePolls++; }, 40);
  let kid = null;
  const show = x => {
    if (kid) kid.end();
    const k = kid = ctx.child();
    s.kidPolls[x] = 0;
    k.run(async () => { try { await k.api.get("/api/tunnels"); s.kid.push(x + ":ok"); } catch (e) { s.kid.push(x + ":" + e.name); throw e; } });
    k.poll(() => { s.kidPolls[x]++; }, 40);
    ctx.el.textContent = "C" + x;
  };
  show(ctx.params.x);
  return { update(p, o) { s.updates.push(p.x + (o.again ? "!" : "")); show(p.x); } };
}`;

async function harness(t, hash) {
  const page = await t.open(hash, {
    path: "/next/router-harness.html",
    setup: async ctx => {
      await ctx.route("**/next/router-harness.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
      const js = { "a.js": PAGE_A, "b.js": PAGE_B, "c.js": PAGE_C };
      await ctx.route("**/next/fixture/*.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: js[r.request().url().split("/").pop()] || "" }));
      await ctx.route("**/next/styles/fixture/a.css", r => r.fulfill({ contentType: "text/css; charset=utf-8", body: ".pg { --fx-a: 1; }" }));
    },
  });
  await page.waitForFunction(() => window.T && window.T.current());
  return page;
}

const at = page => page.evaluate(() => [location.hash, document.querySelector("#pages > .pg:last-child").textContent]);
const pageA = page => page.evaluate(() => window.T.pages.a);

module.exports = {
  "离开以后：没回来的请求和等待在调用的地方拿到「已离开」，轮询、定时器、外面的事件都收掉；读的请求断网络，写的不断": async t => {
    await t.startMock();
    await t.state({ holdReq: ["GET /api/instances", "PUT /api/config"] });
    const page = await harness(t, "#/a");
    const failed = [], done = [];
    page.on("requestfailed", r => failed.push(r.method() + " " + new URL(r.url()).pathname));
    page.on("requestfinished", r => done.push(r.method() + " " + new URL(r.url()).pathname));
    await t.until(() => t.mock.state.heldReqs.length === 2, "两个请求被仿真后端扣住");
    let a = await pageA(page);
    t.eq([a.styled, a.shell], ["1", "外壳"], "页面的样式表先加载完再装页面、ctx.shell 是 main.js 交进来的");
    await t.until(async () => (await pageA(page)).polls >= 3, "轮询在跑");

    await page.click("#to-b");
    await page.waitForFunction(() => window.T.pages.b);
    a = await pageA(page);
    t.eq([a.get, a.put, a.waited, a.unmounted], [["PageLeft"], ["PageLeft"], "PageLeft", true], "离开以后：读、写、等待都抛「已离开」，unmount 调过");
    t.eq(await at(page), ["#/b", "B1"], "到了 B");
    const polls = a.polls;
    await page.evaluate(() => dispatchEvent(new Event("fx-ping")));
    await page.waitForTimeout(800); // 过了 A 的定时器（700 毫秒）
    a = await pageA(page);
    t.eq([a.polls, a.timer, a.pings], [polls, false, 0], "轮询停了、定时器没响、外面的事件没再进来");
    t.ok(failed.includes("GET /api/instances"), "读的请求应连网络一起断掉：" + JSON.stringify(failed));

    await t.state({ holdReq: null }); // 放行扣住的请求
    await t.until(() => done.includes("PUT /api/config"), "写的请求不断网络，放行以后照常做完");
    await page.waitForTimeout(100);
    a = await pageA(page);
    t.eq([a.get, a.put, a.waited], [["PageLeft"], ["PageLeft"], "PageLeft"], "回来的结果不再交给已经离开的页面");
  },

  "有没保存的修改时离开会问；选「取消」时地址退回、页面不重装、不问第二遍": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => { window.T.pages.a.dirty = 2; window.T.answer = "cancel"; });
    // 点链接来的
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.asks.length === 1), "问了一次");
    await page.waitForTimeout(150);
    t.eq(await page.evaluate(() => window.T.asks), [2], "问的时候说有 2 项没保存");
    t.eq(await at(page), ["#/a", "A1"], "取消：还在 A，地址没动");
    // 改地址来的（同浏览器的前进后退：地址先变了，才轮到路由）
    await page.evaluate(() => { location.hash = "#/b"; });
    await t.until(() => page.evaluate(() => window.T.asks.length === 2), "又问了一次");
    await page.waitForTimeout(150);
    t.eq(await at(page), ["#/a", "A1"], "取消：地址退回 #/a");
    // 真的后退
    await page.evaluate(() => { window.T.pages.a.dirty = 0; });
    await page.click("#to-b");
    await page.waitForFunction(() => location.hash === "#/b" && window.T.pages.b);
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 2);
    await page.evaluate(() => { window.T.pages.a.dirty = 1; });
    await page.evaluate(() => history.back());
    await t.until(() => page.evaluate(() => window.T.asks.length === 3), "后退时问了");
    await page.waitForTimeout(150);
    t.eq(await at(page), ["#/a", "A2"], "后退以后选取消：地址退回 #/a，页面还是原来那一个");
    t.eq(await page.evaluate(() => [window.T.asks.length, window.T.pages.a.unmounted, window.T.pages.a.saved, window.T.pages.a.discarded]), [3, false, 0, 0], "每次只问一遍，没存也没丢");
  },

  "离开前拦：「不保存」丢掉草稿再走，「保存」存成了才走，没存成留下": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => { const s = window.T.pages.a; s.dirty = 1; s.saveOK = false; window.T.answer = "save"; });
    await page.click("#to-b");
    await t.until(() => page.evaluate(() => window.T.pages.a.saved === 1), "调了 save");
    await page.waitForTimeout(150);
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

  "刷新（F5）以前也问；取消就不刷新": async t => {
    const page = await harness(t, "#/a");
    await page.evaluate(() => { window.T.pages.a.dirty = 1; window.T.answer = "cancel"; window.__stay = true; });
    await page.keyboard.press("F5");
    await t.until(() => page.evaluate(() => window.T.asks.length === 1), "按 F5 问了");
    await page.waitForTimeout(300);
    t.ok(await page.evaluate(() => window.__stay === true), "选了取消却刷新了");
  },

  "参数变了走 update、页面不重装，换掉的那一块（ctx.child）请求作废、轮询停掉；再点当前地址回到起点": async t => {
    await t.startMock();
    await t.state({ holdReq: "GET /api/tunnels" });
    const page = await harness(t, "#/c/1");
    await t.until(() => t.mock.state.heldReqs.length === 1, "第一块的请求被扣住");
    await page.click("#to-c2");
    await page.waitForFunction(() => window.T.pages.c.kid.length === 2);
    let c = await page.evaluate(() => window.T.pages.c);
    t.eq([c.id, c.updates, c.kid], [1, ["2"], ["1:PageLeft", "2:ok"]], "走了 update、没重装，第一块的请求拿到「已离开」，第二块的照常回来");
    const len = await page.evaluate(() => history.length);
    const k1 = c.kidPolls["1"], pp = c.pagePolls;
    await page.waitForTimeout(200);
    c = await page.evaluate(() => window.T.pages.c);
    t.ok(c.kidPolls["1"] === k1 && c.kidPolls["2"] > 0 && c.pagePolls > pp, "第一块的轮询停了，第二块和整页的照常：" + JSON.stringify([k1, c.kidPolls, pp, c.pagePolls]));
    await page.click("#to-c2");
    await page.waitForFunction(() => window.T.pages.c.updates.length === 2);
    t.eq(await page.evaluate(() => [window.T.pages.c.updates, location.hash, history.length]), [["2", "2!"], "#/c/2", len], "再点当前地址：update 带 again，不多一条历史");
    // 没有 update 的页面，再点当前地址就整页重装
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a);
    await page.click("#to-a");
    await page.waitForFunction(() => window.T.pages.a.id === 2);
    t.eq(await at(page), ["#/a", "A2"], "整页重装回到起点");
    await t.state({ holdReq: null });
  },

  "旧页淡出时又点了同一个入口：不多留一条历史、新页只装一次": async t => {
    const page = await harness(t, "#/a");
    const len = await page.evaluate(() => history.length);
    await page.evaluate(() => { document.getElementById("to-b").click(); document.getElementById("to-b").click(); });
    await page.waitForFunction(() => window.T.pages.b);
    await page.waitForTimeout(400);
    t.eq(await page.evaluate(() => [history.length, window.T.pages.b.id, document.querySelectorAll("#pages > .pg").length]), [len + 1, 1, 1], "历史条数、B 装了几次、页面容器里几页");
  },

  "键盘换页：焦点落到新页上，整页不画焦点环": async t => {
    const page = await harness(t, "#/b");
    await page.focus("#b-to-a");
    await page.keyboard.press("Enter");
    await page.waitForFunction(() => window.T.pages.a && document.querySelectorAll("#pages > .pg").length === 1);
    const r = await page.evaluate(() => {
      const pg = document.querySelector("#pages > .pg");
      return [document.activeElement === pg, pg.matches(":focus-visible"), getComputedStyle(pg).boxShadow];
    });
    t.eq(r.slice(0, 1), [true], "焦点落在新页上");
    t.eq(r[2], "none", "新页上不该画焦点环（:focus-visible " + r[1] + "）");
  },

  "旧地址转过去不留历史，认不出的地址去 fallback": async t => {
    const page = await harness(t, "#/old");
    await page.waitForFunction(() => window.T.pages.a);
    t.eq(await page.evaluate(() => location.hash), "#/a", "打开时就是旧地址：转到 #/a");
    // 从 B 改地址到旧地址：改地址那一下多一条历史，转过去的那一下不再多；后退回到 B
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
