// 新界面测试的辅助：每条用例起一份全新的仿真后端、开页面、摆仿真状态、断言、收集页面报错。用法见 run.js 开头。
"use strict";
const util = require("node:util");
const { start } = require("../server");

const VIEWPORT = { width: 1280, height: 800 }; // 基准窗口（MASTER 第 4.1 节），也是最小窗口

// 宿主注入的窗口函数（测试里模拟，同 tests.js）：调过哪个按顺序记在 window.__host；window.__max 是窗口现在是不是最大化。
// 另外数一下 requestAnimationFrame 套了几层：hostReady 被调时记下当时在第几层回调里（window.__readyDepth）
function hostStub(dbl) {
  window.__host = [];
  const rec = name => () => { window.__host.push(name); };
  for (const n of ["hostWinMin", "hostWinMaxToggle", "hostWinClose", "hostWinDrag", "hostCloseAck", "hostWinHide", "hostWinQuit"]) window[n] = rec(n);
  window.hostWinIsMax = async () => !!window.__max;
  window.hostDblClickTime = async () => dbl;
  window.hostOpenURL = async url => { window.__host.push("hostOpenURL " + url); };
  let depth = 0;
  const raf = window.requestAnimationFrame.bind(window);
  window.requestAnimationFrame = cb => {
    const d = depth;
    return raf(t => { const prev = depth; depth = d + 1; try { cb(t); } finally { depth = prev; } });
  };
  window.hostReady = () => { window.__host.push("hostReady"); window.__readyDepth = depth; };
}

class Case {
  constructor(browser) {
    this.browser = browser;
    this.mock = null; // { url, port, state, close }：state 就是仿真后端的内存数据，可以直接读
    this.ctx = null;
    this.page = null;
    this.errors = []; // 页面报错（没接住的异常和 Promise）和控制台的 error
    this.allowErrors = false; // 用例本来就要看报错时设 true，跑完不再统一查
  }

  /** 起这条用例自己的仿真后端（open、state 会自动起）。 */
  async startMock() {
    if (!this.mock) this.mock = await start();
    return this.mock;
  }

  /**
   * 开一页。hash 是 # 后面的地址（"#/"）。o：
   *   theme   开之前记下的外观偏好（amh_theme），默认 dark；null 不写
   *   token   开之前记下的令牌（amh_token），默认 "mock"；null 不写（测不带令牌的情况）
   *   host    true 时模拟窗口版（注入宿主函数，见 hostStub）；dbl 是宿主给的双击间隔（毫秒），默认 500
   *   boot    可选，注入 window.__MD_BOOT（窗口版冷启动编号）
   *   reducedMotion  可选，"reduce" | "no-preference"（模拟系统「减少动态」）
   *   path    默认 "/next/"；query 是查询串（"?theme=light"）
   *   setup   async (浏览器上下文) => {}：开页以前再做的事（比如用 route 托管夹具页）
   * 每次开都换一个全新的浏览器上下文。令牌和外观只在开之前写一次（页面里改了、清了再刷新，不会被刷回去）。
   */
  async open(hash = "#/", o = {}) {
    const { theme = "dark", token = "mock", host = false, dbl = 500, boot = "", reducedMotion = undefined, path = "/next/", query = "", setup = null, viewport = VIEWPORT } = o;
    await this.startMock();
    if (this.ctx) await this.ctx.close();
    const origin = new URL(this.mock.url).origin;
    const localStorage = [];
    if (token != null) localStorage.push({ name: "amh_token", value: token });
    if (theme != null) localStorage.push({ name: "amh_theme", value: theme });
    this.ctx = await this.browser.newContext({
      viewport,
      locale: "zh-CN",
      ...(reducedMotion ? { reducedMotion } : {}),
      storageState: { cookies: [], origins: [{ origin, localStorage }] },
    });
    if (host) await this.ctx.addInitScript(hostStub, dbl);
    if (boot) await this.ctx.addInitScript(b => { window.__MD_BOOT = b; }, boot);
    if (setup) await setup(this.ctx);
    const page = this.page = await this.ctx.newPage();
    page.setDefaultTimeout(5000);
    // 报错带上出错的位置，偶发的不用复现也能定位
    page.on("pageerror", e => this.errors.push(String(e.stack || e.message)));
    page.on("console", m => { if (m.type() === "error") this.errors.push("控制台：" + m.text()); });
    await page.goto(this.url(path + query + hash));
    return page;
  }

  /** 仿真后端上的完整地址（p 以 / 开头）。 */
  url(p) { return this.mock.url.replace(/\/$/, "") + p; }

  /** 摆仿真状态：POST /__mock/state（字段见 server.js 里那一段的说明），返回摆完以后的整份状态。回的不是 2xx 就报错。 */
  async state(body = {}) {
    await this.startMock();
    const r = await fetch(this.url("/__mock/state"), { method: "POST", body: JSON.stringify(body) });
    const text = await r.text();
    if (!r.ok) throw new Error(`摆仿真状态失败：HTTP ${r.status} ${text.slice(0, 200)}`);
    return JSON.parse(text).data;
  }

  /** 等到 fn() 为真（在 Node 这边轮询，fn 可以是 async）。超时报 msg（可以是函数，超时的时候才求值，好带上当时的样子）。 */
  async until(fn, msg, timeout = 3000) {
    const t0 = Date.now();
    for (;;) {
      if (await fn()) return;
      if (Date.now() - t0 > timeout) throw new Error("等不到：" + (typeof msg === "function" ? await msg() : msg));
      await new Promise(r => setTimeout(r, 25));
    }
  }

  ok(cond, msg) { if (!cond) throw new Error(msg); }
  eq(got, want, msg) {
    if (!util.isDeepStrictEqual(got, want)) throw new Error(`${msg}：是 ${util.inspect(got, { depth: 5 })}，应为 ${util.inspect(want, { depth: 5 })}`);
  }
  noErrors() {
    if (!this.allowErrors && this.errors.length) throw new Error("页面报错：\n" + this.errors.join("\n"));
  }

  async close() {
    if (this.ctx) await this.ctx.close().catch(() => {});
    if (this.mock) await this.mock.close().catch(() => {});
  }
}

module.exports = { Case, VIEWPORT };
