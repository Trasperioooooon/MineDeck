// 新界面测试的辅助：每条用例起一份全新的仿真后端、开页面、摆仿真状态、断言、收集页面报错。用法见 run.js 开头。
"use strict";
const { start } = require("../server");

const VIEWPORT = { width: 1280, height: 800 }; // 基准窗口（MASTER 第 4.1 节），也是最小窗口

// 宿主注入的窗口函数（测试里模拟，同 tests.js）：调过哪个按顺序记在 window.__host；window.__max 是窗口现在是不是最大化
function hostStub() {
  window.__host = [];
  const rec = name => () => { window.__host.push(name); };
  for (const n of ["hostWinMin", "hostWinMaxToggle", "hostWinClose", "hostWinDrag", "hostReady", "hostCloseAck", "hostWinHide", "hostWinQuit"]) window[n] = rec(n);
  window.hostWinIsMax = async () => !!window.__max;
  window.hostDblClickTime = async () => 500;
  window.hostOpenURL = async url => { window.__host.push("hostOpenURL " + url); };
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

  /** 起这条用例自己的仿真后端（open 会自动起）。 */
  async startMock() {
    if (!this.mock) this.mock = await start();
    return this.mock;
  }

  /**
   * 开一页。hash 是 # 后面的地址（"#/"）。o：
   *   theme   记下的外观偏好（amh_theme），默认 dark；null 不写
   *   host    true 时模拟窗口版（注入宿主函数，见 hostStub）
   *   path    默认 "/next/"；query 是查询串（"?theme=light"）
   *   setup   async (浏览器上下文) => {}：开页以前再做的事（比如用 route 托管夹具页）
   * 每次开都换一个全新的浏览器上下文（localStorage、历史记录都是空的）。
   */
  async open(hash = "#/", o = {}) {
    const { theme = "dark", host = false, path = "/next/", query = "", setup = null, viewport = VIEWPORT } = o;
    await this.startMock();
    if (this.ctx) await this.ctx.close();
    this.ctx = await this.browser.newContext({ viewport, locale: "zh-CN" });
    await this.ctx.addInitScript(th => {
      localStorage.setItem("amh_token", "mock");
      if (th) localStorage.setItem("amh_theme", th);
    }, theme);
    if (host) await this.ctx.addInitScript(hostStub);
    if (setup) await setup(this.ctx);
    const page = this.page = await this.ctx.newPage();
    page.setDefaultTimeout(5000);
    // 报错带上第一处出错的位置（文件:行:列），偶发的不用复现也能定位
    page.on("pageerror", e => this.errors.push(e.message + (((e.stack || "").split("\n").find(l => /^\s*at /.test(l)) || "").replace(/^\s*at\s*/, "  @ ").replace(/https?:\/\/[^/]+\//, ""))));
    page.on("console", m => { if (m.type() === "error") this.errors.push("控制台：" + m.text()); });
    await page.goto(this.url(path + query + hash));
    return page;
  }

  /** 仿真后端上的完整地址（p 以 / 开头）。 */
  url(p) { return this.mock.url.replace(/\/$/, "") + p; }

  /** 摆仿真状态：POST /__mock/state（字段见 server.js 里那一段的说明），返回摆完以后的整份状态。 */
  async state(body = {}) {
    const r = await fetch(this.url("/__mock/state"), { method: "POST", body: JSON.stringify(body) });
    return (await r.json()).data;
  }

  /** 等到 fn() 为真（在 Node 这边轮询，fn 可以是 async），超时报 msg。 */
  async until(fn, msg, timeout = 3000) {
    const t0 = Date.now();
    for (;;) {
      if (await fn()) return;
      if (Date.now() - t0 > timeout) throw new Error("等不到：" + msg);
      await new Promise(r => setTimeout(r, 25));
    }
  }

  ok(cond, msg) { if (!cond) throw new Error(msg); }
  eq(got, want, msg) {
    const g = JSON.stringify(got), w = JSON.stringify(want);
    if (g !== w) throw new Error(`${msg}：是 ${g}，应为 ${w}`);
  }
  noErrors() {
    if (!this.allowErrors && this.errors.length) throw new Error("页面报错：" + this.errors.slice(0, 3).join(" | "));
  }

  async close() {
    if (this.ctx) await this.ctx.close().catch(() => {});
    if (this.mock) await this.mock.close().catch(() => {});
  }
}

module.exports = { Case, VIEWPORT };
