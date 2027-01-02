// 新界面测试的辅助：每条用例起一份全新的仿真后端、开页面、摆仿真状态、断言、收集页面报错。用法见 run.js 开头。
"use strict";
const util = require("node:util");
const { start } = require("../server");
const { lostAsset, causedByAsset } = require("./startup-assets");

const VIEWPORT = { width: 1280, height: 800 }; // 基准窗口（MASTER 第 4.1 节），也是最小窗口

// 宿主注入的窗口函数（测试里模拟）：调过哪个按顺序记在 window.__host；window.__max 是窗口现在是不是最大化；
// 页面报的「有没有离开就会中断的事」另记在 window.__held（最后一个是宿主现在记着的，cmd/minedeck/tray_windows.go 的 pageHeld）。
// 另外数一下 requestAnimationFrame 套了几层：hostReady 被调时记下当时在第几层回调里（window.__readyDepth）
function hostStub(dbl) {
  window.__host = [];
  const rec = name => () => { window.__host.push(name); };
  for (const n of ["hostWinMin", "hostWinMaxToggle", "hostWinClose", "hostWinDrag", "hostCloseAck", "hostWinHide", "hostWinQuit"]) window[n] = rec(n);
  window.__held = [];
  window.hostPageHeld = async on => { window.__held.push(on); };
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

// 窗口宿主的 Windows 安全中心排除项那两个函数（cmd/minedeck/defender_windows.go，测试里模拟）：hostDefenderTargets 回 targets；
// hostDefenderExclusion(action, ...groups) 照宿主查参数（动作只认 add / remove，组只认 exe、frpc，撤销不分组，不对就抛错），
// 记进 window.__def.calls（"add"、"add exe,frpc"、"remove"），busy 为 true 时回「上一次还没做完」。
// 结果由用例交回去：直接调 window.__mdDefenderDone(结果)，或者 window.__def.finish(kind) 让仿真后端照宿主的规矩算出结果、改记录
// （POST /__mock/defender，kind 不给是做成了）
function defenderStub(targets) {
  window.__def = { calls: [], busy: false, last: null };
  window.hostDefenderTargets = async () => targets;
  window.hostDefenderExclusion = async (action, ...groups) => {
    if (action !== "add" && action !== "remove") throw new Error("不认识的动作");
    if (groups.some(g => g !== "exe" && g !== "frpc") || (action === "remove" && groups.length)) throw new Error("组不对：" + groups.join(","));
    window.__def.calls.push(groups.length ? `${action} ${groups.join(",")}` : action);
    window.__def.last = { action, groups };
    return window.__def.busy ? "busy" : "started";
  };
  window.__def.finish = async kind => {
    const r = await fetch("/__mock/defender", { method: "POST", body: JSON.stringify({ ...window.__def.last, kind }) }).then(x => x.json());
    window.__mdDefenderDone(r.data);
    return r.data;
  };
}

// 控制台的一条报错。连接出错的浏览器只说「net::ERR_…」，不说是哪个文件：补上路径（不带查询串）
function consoleError(m) {
  const text = m.text(), path = text.includes("net::") ? (m.location().url || "").replace(/^\w+:\/\/[^/]+/, "").replace(/[?#].*$/, "") : "";
  return "控制台：" + text + (path ? `（${path}）` : "");
}

class Case {
  constructor(browser) {
    this.browser = browser;
    this.mock = null; // { url, port, state, close }：state 就是仿真后端的内存数据，可以直接读
    this.others = []; // startAnother 另起的后端
    this.ctx = null;
    this.page = null;
    this.opens = 0;
    this.reopens = 0;
    this.failedResources = [];
    this.errors = []; // 页面报错（没接住的异常和 Promise）和控制台的 error
    this.allowErrors = false; // 用例故意摆出 400、500 这类响应时设 true：控制台里的那几条不算；脚本自己抛出来的错照样查
    this.allowedStatus = new Set(); // allowStatus 登记的 HTTP 状态码：只放过浏览器为这几个状态码记的那条控制台报错
  }

  /**
   * 只放过浏览器为这几个 HTTP 状态码记的那条控制台报错（Chromium 原文形如
   * 「Failed to load resource: the server responded with a status of 409 (Conflict)」）：
   * 别的状态码、别的控制台报错、没接住的异常照样算失败。allowErrors 原样保留，别的用例还在用。
   */
  allowStatus(...codes) {
    for (const c of codes) this.allowedStatus.add(c);
  }

  /** 这条报错是不是被放过了的：allowErrors 放过全部控制台报错；allowStatus 只放过登记状态码的「Failed to load resource」那一条。 */
  isAllowedError(e) {
    const s = String(e);
    if (this.allowErrors && s.startsWith("控制台：")) return true;
    const m = /^控制台：Failed to load resource: the server responded with a status of (\d+)\b/.exec(s);
    return !!m && this.allowedStatus.has(+m[1]);
  }

  /** 没被放过的报错（noErrors 和运行器失败时打印都用它）。 */
  unallowedErrors() {
    return this.errors.filter(e => !this.isAllowedError(e));
  }

  /** 起这条用例自己的仿真后端（open、state 会自动起）。 */
  async startMock() {
    if (!this.mock) this.mock = await start();
    return this.mock;
  }

  /** 另起一个仿真后端，当作远端的机器。由 close 收尾：先关页面再关它，否则页面上还连着的请求会断开，记成一条控制台报错。 */
  async startAnother() {
    const m = await start();
    this.others.push(m);
    return m;
  }

  /**
   * 开一页。hash 是 # 后面的地址（"#/"）。o：
   *   lang    开启语言试验并设定语言，pseudo 仅在用例中可用
   *   theme   开之前记下的外观偏好（amh_theme），默认 dark；null 不写
   *   token   开之前记下的令牌（amh_token），默认 "mock"；null 不写（测不带令牌的情况）
   *   host    true 时模拟窗口版（注入宿主函数，见 hostStub）；dbl 是宿主给的双击间隔（毫秒），默认 500
   *   defender  要加进排除项的几处（数组）：再注入排除项那两个宿主函数（见 defenderStub），要和 host 一起给才算窗口版
   *   boot    可选，注入 window.__MD_BOOT（窗口版冷启动编号）
   *   reducedMotion  可选，"reduce" | "no-preference"（模拟系统「减少动态」）
   *   timezone  可选，系统时区（IANA 名字，"Australia/Sydney"），不给就用本机的
   *   mobile  true 时照手机开：触屏、没有鼠标悬停、认 viewport 那行（窄屏用例用，见 narrow.js）
   *   path    默认 "/"；query 是查询串（"?theme=light"）
   *   setup   async (浏览器上下文) => {}：开页以前再做的事（比如用 route 托管夹具页）
   * 每次开都换一个全新的浏览器上下文。令牌和外观只在开之前写一次（页面里改了、清了再刷新，不会被刷回去）。
   *
   * 首次开页遇到本机样式表连接失败或静态资源网络缓冲耗尽时，可在没有写请求的前提下重开一次。
   * 只剔除实际失败资源对应的报错，其余保留。测试中途的操作不重放。
   */
  async open(hash = "#/", o = {}) {
    const writes = (await this.startMock()).writes;
    const before = this.errors.length;
    const lost = [];
    const page = await this.openOnce(hash, o, lost);
    if (!lost.length) return page;
    const describe = files => files.map(f => f.path + " " + f.why).join("，");
    await this.ctx.close();
    this.ctx = null;
    if (this.mock.writes !== writes) throw new Error("开页已发出写请求，不能重开：" + describe(lost));
    console.log("静态文件没请求成，重开一次：" + describe(lost));
    this.reopens++;
    this.errors.push(...this.errors.splice(before).filter(e => !causedByAsset(e, lost)));
    const again = [];
    const reopened = await this.openOnce(hash, o, again);
    if (again.length) this.errors.push("重开后静态文件仍未取到：" + describe(again));
    return reopened;
  }

  /** open 的一次，记录首航时符合恢复条件的资源故障。 */
  async openOnce(hash, o, lost) {
    const { theme = "dark", token = "mock", host = false, dbl = 500, defender = null, boot = "", reducedMotion = undefined, timezone = "", path = "/", query = "", setup = null, viewport = VIEWPORT, mobile = false } = o;
    if (this.ctx) await this.ctx.close();
    this.opens++;
    const origin = new URL(this.mock.url).origin;
    const localStorage = [];
    if (o.lang) {
      localStorage.push({ name: "amh_i18n", value: "1" }, { name: "amh_lang", value: o.lang === "pseudo" ? "en" : o.lang });
    }
    if (token != null) localStorage.push({ name: "amh_token", value: token });
    if (theme != null) localStorage.push({ name: "amh_theme", value: theme });
    this.ctx = await this.browser.newContext({
      viewport,
      locale: "zh-CN",
      ...(reducedMotion ? { reducedMotion } : {}),
      ...(timezone ? { timezoneId: timezone } : {}),
      ...(mobile ? { isMobile: true, hasTouch: true } : {}),
      // setup 可能提前访问或禁用 Web Storage，保留 Playwright 原有的初始化顺序。
      ...(setup && localStorage.length ? { storageState: { cookies: [], origins: [{ origin, localStorage }] } } : {}),
    });
    if (o.lang) await this.ctx.addInitScript(pseudo => {
      window.__mdLanguageTest = { misses: [], failed: [] };
      if (pseudo) window.__mdLanguageTest.pseudo = source => {
        const length = Array.from(source.replace(/\{[\w.]+\}/g, "")).length;
        return "⟦" + source + "～".repeat(Math.ceil(length * 0.4)) + "⟧";
      };
    }, o.lang === "pseudo");
    if (host) await this.ctx.addInitScript(hostStub, dbl);
    if (host === "mac") await this.ctx.addInitScript(() => {
      window.__MD_HOST = { platform: "darwin", titleHeight: 40, trafficWidth: 72, fullscreen: false };
    });
    if (defender) await this.ctx.addInitScript(defenderStub, defender);
    if (boot) await this.ctx.addInitScript(b => { window.__MD_BOOT = b; }, boot);
    if (setup) await setup(this.ctx);
    const page = this.page = await this.ctx.newPage();
    // storageState 会先新建并关闭一张临时页。普通用例在首张页面运行应用脚本前写入即可。
    // 限定主框和仿真后端的来源，首航完成即撤销，不能在刷新、弹窗或后续导航时恢复旧值。
    const seed = !setup && localStorage.length ? await page.addInitScript(({ origin, items }) => {
      if (window.top === window && location.origin === origin) {
        for (const { name, value } of items) window.localStorage.setItem(name, value);
      }
    }, { origin, items: localStorage }) : null;
    page.setDefaultTimeout(5000);
    // 报错带上出错的位置，偶发的不用复现也能定位
    page.on("pageerror", e => this.errors.push(String(e.stack || e.message)));
    page.on("console", m => { if (m.type() === "error") this.errors.push(consoleError(m)); });
    page.on("requestfailed", r => {
      const why = r.failure()?.errorText || "";
      if (why !== "net::ERR_ABORTED" && this.failedResources.length < 8) {
        this.failedResources.push(`${r.method()} ${new URL(r.url()).pathname} ${why}`);
      }
      const resource = lostAsset(r, origin);
      if (resource) lost.push(resource);
    });
    try {
      await page.goto(this.url(path + query + hash));
    } finally {
      await seed?.dispose();
    }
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

  /**
   * 拦住请求的闸：路由处理函数里 await hold.wait，用例看完等待时的样子再 hold.open()。
   * 不要用固定的毫秒数延迟：机器忙的时候还没看，请求已经回来了。
   */
  hold() {
    let open;
    const wait = new Promise(ok => { open = ok; });
    return { wait, open };
  }

  /**
   * 选中的图标（svg）转没转：动画的时间走过 100 毫秒以后再取一次旋转角度，返回差了几度。停着是 0，页面上没有返回 null。
   * 转圈的样子要用它查：动画被取消以后 class 还在，查 class 看不出来。
   * 按帧等，不按钟点等：机器忙的时候 100 毫秒里可能一帧都没出，两次取到的是同一个角度。
   */
  turned(page, sel) {
    return page.evaluate(async s => {
      const el = document.querySelector(s);
      if (!el) return null;
      const deg = () => { const m = new DOMMatrixReadOnly(getComputedStyle(el).transform); return Math.atan2(m.b, m.a) * 180 / Math.PI; };
      const frame = () => new Promise(requestAnimationFrame);
      await frame();
      // 动画刚加上时还在排队，机器忙起来可能排上百毫秒，这段时间量到的都是 0：等它真正开始再量。停着的没有动画，不用等
      await Promise.all(el.getAnimations().map(x => x.ready.catch(() => {})));
      const a = deg(), from = document.timeline.currentTime;
      do await frame(); while (document.timeline.currentTime - from < 100);
      return Math.round(Math.abs(((deg() - a + 540) % 360) - 180));
    }, sel);
  }

  ok(cond, msg) { if (!cond) throw new Error(msg); }
  eq(got, want, msg) {
    if (!util.isDeepStrictEqual(got, want)) throw new Error(`${msg}：是 ${util.inspect(got, { depth: 5 })}，应为 ${util.inspect(want, { depth: 5 })}`);
  }
  noErrors() {
    const errs = this.unallowedErrors();
    if (errs.length) throw new Error("页面报错：\n" + errs.join("\n"));
  }

  async close() {
    if (this.ctx) {
      // 用例结束时可能还有请求停在它的拦截函数里，页面一关，读响应就报「已释放」。先解除拦截，此后的报错与用例无关
      await Promise.all([this.ctx, ...this.ctx.pages()].map(x => x.unrouteAll({ behavior: "ignoreErrors" }).catch(() => {})));
      await this.ctx.close().catch(() => {});
    }
    for (const m of [this.mock, ...this.others]) if (m) await m.close().catch(() => {});
  }
}

module.exports = { Case, VIEWPORT };
