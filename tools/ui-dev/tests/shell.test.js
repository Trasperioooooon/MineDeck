// 新界面的外壳：/next/ 打得开、标题栏、和窗口宿主打交道、仿真后端怎么托管 next/ 这个文件夹
"use strict";
const http = require("http");

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });
// 长得像本机令牌的值（后端 newRandomHex：64 位十六进制；isValidLocalTokenHex 也认 32 位）
const TOK64 = "0123456789abcdef".repeat(4);
const TOK32 = "fedcba9876543210".repeat(2);
const hexToRgb = h => {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(h.trim());
  return m ? `rgb(${parseInt(m[1], 16)}, ${parseInt(m[2], 16)}, ${parseInt(m[3], 16)})` : "";
};

module.exports = {
  "深浅两色打开 /next/：经路由装上首页，没有报错，1280×800 不出竖向滚动条，字体和配色都挂上了": async t => {
    const bgs = {};
    for (const theme of ["dark", "light"]) {
      const page = await t.open("#/", { theme });
      await ready(page);
      const r = await page.evaluate(async () => {
        const se = document.scrollingElement, pg = document.querySelectorAll("#pages > .pg");
        const fams = ["MD Geist", "MD Geist Mono", "MD Noto Sans SC"];
        const loaded = {};
        for (const f of fams) loaded[f] = (await document.fonts.load(`14px "${f}"`, f === "MD Noto Sans SC" ? "服务器" : "Ab")).length > 0;
        const cs = getComputedStyle(document.body);
        return {
          theme: document.documentElement.dataset.theme, pages: pg.length, kids: pg[0].childElementCount, hash: location.hash,
          sh: se.scrollHeight, ch: se.clientHeight, sw: se.scrollWidth, cw: se.clientWidth,
          font: cs.fontFamily.split(",")[0].trim(), bg: cs.backgroundColor, token: getComputedStyle(document.documentElement).getPropertyValue("--bg").trim(),
          loaded,
        };
      });
      t.eq(r.theme, theme, theme + "：<html> 的 data-theme");
      t.ok(r.pages === 1 && r.kids > 0 && r.hash === "#/", `${theme}：页面容器里应装上首页（pages=${r.pages}, kids=${r.kids}, hash=${r.hash}）`);
      t.ok(r.sh <= r.ch && r.sw <= r.cw, `${theme}：出了滚动条（${r.sw}×${r.sh} 放在 ${r.cw}×${r.ch} 里）`);
      t.eq(r.font, '"MD Geist"', theme + "：正文字体");
      t.ok(Object.values(r.loaded).every(Boolean), theme + "：内嵌字体没挂上：" + JSON.stringify(r.loaded));
      t.eq(r.bg, hexToRgb(r.token), `${theme}：body 底色应等于 --bg（${r.token}）`);
      bgs[theme] = r.bg;
    }
    t.ok(bgs.dark !== bgs.light, `深浅两色的底色应不同：dark=${bgs.dark} light=${bgs.light}`);
  },

  "标题栏：40 高、和页面同一张底、左边只有小图标；局域网的浏览器里没有窗口三键、按下也不拖": async t => {
    const page = await t.open("#/");
    await ready(page);
    const r = await page.evaluate(() => {
      const tb = document.getElementById("titlebar"), logo = tb.querySelector(".tb-logo"), b = tb.getBoundingClientRect(), l = logo.getBoundingClientRect();
      return {
        h: b.height, top: b.top, w: b.width, bg: getComputedStyle(tb).backgroundColor,
        logo: [Math.round(l.left), Math.round(l.width), Math.round(l.height), logo.complete && logo.naturalWidth > 0, getComputedStyle(logo).imageRendering, logo.getAttribute("draggable")],
        keys: tb.querySelectorAll("button").length, text: tb.textContent.trim(),
      };
    });
    t.eq([r.h, r.top, r.w], [40, 0, 1280], "标题栏的高、位置、宽");
    t.eq(r.bg, "rgba(0, 0, 0, 0)", "标题栏不该自己画底色（和页面同一张底）");
    t.eq(r.logo, [16, 16, 16, true, "pixelated", "false"], "左边的小图标（离左边 16、16 见方、图片取到了、最近邻放大、不可拖）");
    t.eq([r.keys, r.text], [0, ""], "局域网的浏览器里不画窗口三键，也没有字");
    const box = await page.locator("#titlebar").boundingBox();
    await page.mouse.click(box.x + 600, box.y + 20);
    await page.mouse.click(box.x + 600, box.y + 20);
    t.eq(await page.evaluate(() => window.__host === undefined && location.hash), "#/", "浏览器里在标题栏上点两下什么都不该发生");
  },

  "窗口版：三键（不进 Tab）、空白处按下拖动、双击最大化，画出两帧后叫 hostReady，窗口底色报的是 --bg": async t => {
    const page = await t.open("#/", { host: true, theme: "dark", dbl: 800 });
    await ready(page);
    await t.until(() => page.evaluate(() => window.__host.includes("hostReady")), "hostReady");
    t.eq(await page.evaluate(() => window.__readyDepth), 2, "hostReady 应在画出两帧 requestAnimationFrame 以后调用");
    const keys = await page.$$eval("#titlebar .tb-wc", bs => bs.map(b => [
      b.getAttribute("aria-label"), b.getAttribute("tabindex"), Math.round(b.getBoundingClientRect().width), Math.round(b.getBoundingClientRect().height),
      b.querySelector("svg") ? b.querySelector("svg").getAttribute("viewBox") : "",
    ]));
    t.eq(keys, [
      ["最小化", "-1", 46, 40, "0 0 16 16"],
      ["最大化", "-1", 46, 40, "0 0 16 16"],
      ["关闭", "-1", 46, 40, "0 0 16 16"],
    ], "窗口三键（不进 Tab 顺序）");
    const right = await page.$eval("#titlebar .tb-close", b => Math.round(b.getBoundingClientRect().right));
    t.eq(right, 1280, "关闭键贴着窗口右边");

    await page.evaluate(() => { window.__host.length = 0; });
    await page.click("#titlebar .tb-min");
    await page.click("#titlebar .tb-max");
    await page.click("#titlebar .tb-close");
    t.eq(await page.evaluate(() => window.__host), ["hostWinMin", "hostWinMaxToggle", "hostWinClose"], "点三键");

    // 空白处按下：拖动；马上在同一处再按一下：最大化（第二下不再拖）；在键上按下：不拖
    await page.evaluate(() => { window.__host.length = 0; });
    const box = await page.locator("#titlebar").boundingBox();
    await page.mouse.move(box.x + 600, box.y + 20);
    await page.mouse.down(); await page.mouse.up();
    await page.mouse.down(); await page.mouse.up();
    await page.hover("#titlebar .tb-min");
    await page.mouse.down(); await page.mouse.up();
    t.eq(await page.evaluate(() => window.__host), ["hostWinDrag", "hostWinMaxToggle", "hostWinMin"], "按下拖动、双击最大化、键上按下不拖");

    // 窗口最大化以后（宿主改了大小）最大化键换成还原
    await page.evaluate(() => { window.__max = true; dispatchEvent(new Event("resize")); });
    await t.until(() => page.$eval("#titlebar .tb-max", b => b.getAttribute("aria-label") === "还原"), "最大化键换成「还原」");

    // 读到配置以后把 --bg 报给后端（旧界面报的是 --chrome）
    const bg = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--bg").trim().toLowerCase());
    await t.until(() => t.mock.state.config.chromeColor === bg, () => `上报的窗口底色应为 ${bg}，实际是 ${t.mock.state.config.chromeColor}`);
  },

  "标题栏双击间隔：超过间隔再按算新的一下拖动": async t => {
    const page = await t.open("#/", { host: true, theme: "dark", dbl: 80 });
    await ready(page);
    await t.until(() => page.evaluate(() => window.__host.includes("hostReady")), "hostReady");
    await page.evaluate(() => { window.__host.length = 0; });
    const box = await page.locator("#titlebar").boundingBox();
    await page.mouse.move(box.x + 600, box.y + 20);
    await page.mouse.down(); await page.mouse.up();
    await page.waitForTimeout(140); // 超过 80ms 双击间隔
    await page.mouse.down(); await page.mouse.up();
    t.eq(await page.evaluate(() => window.__host), ["hostWinDrag", "hostWinDrag"], "超过双击间隔再按应算新的一次拖动，不最大化");
  },

  "局域网的浏览器里不报窗口底色": async t => {
    const page = await t.open("#/");
    await ready(page);
    await page.waitForTimeout(700); // 上报有 400 毫秒的合并
    t.eq(t.mock.state.config.chromeColor, "", "不该上报");
  },

  "旧地址 #/instances 转到 #/，不留历史": async t => {
    const page = await t.open("#/instances", {
      setup: async ctx => { await ctx.addInitScript(() => { window.__hist0 = history.length; }); },
    });
    await ready(page);
    t.eq(await page.evaluate(() => [location.hash, location.pathname, history.length === window.__hist0]), ["#/", "/next/", true], "一开始就打开旧地址：转到 #/ 且不新增历史");
    // 打开以后改地址到旧地址：改地址那一下多一条历史，转过去的那一下不再多
    const len = await page.evaluate(() => history.length);
    await page.evaluate(() => { location.hash = "#/instances"; });
    await page.waitForFunction(() => location.hash === "#/");
    t.eq(await page.evaluate(() => history.length), len + 1, "转旧地址不该多留一条历史");
  },

  "地址里的 ?token= 记下来以后从地址里拿掉，不留历史、别的参数留着、只有一个参数时不留孤零零的 ?": async t => {
    // 令牌的值用本机令牌的样子（64、32 位十六进制）：格式不对的不存，见下一条
    const recHist = async ctx => { await ctx.addInitScript(() => { window.__hist0 = history.length; }); };
    const page = await t.open("#/", { query: `?token=${TOK64}&theme=light`, theme: null, token: null, setup: recHist });
    await ready(page);
    t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), location.pathname + location.search + location.hash, document.documentElement.dataset.theme, history.length === window.__hist0]),
      [TOK64, "/next/?theme=light#/", "light", true], "带别的参数时：令牌、地址、外观、不新增历史");

    const page2 = await t.open("#/", { query: `?token=${TOK32}`, token: null, setup: recHist });
    await ready(page2);
    t.eq(await page2.evaluate(() => [localStorage.getItem("amh_token"), location.search, location.href.includes("?"), location.pathname + location.hash, history.length === window.__hist0]),
      [TOK32, "", false, "/next/#/", true], "只有一个参数时不留孤零零的 ? 且不新增历史");
  },

  "地址里 ?token= 的值不像本机令牌（不是 32 或 64 位十六进制）：不存，照样从地址里拿掉；已有令牌时不覆盖": async t => {
    for (const bad of ["abc", "only1", TOK64 + "0", "g".repeat(64)]) {
      const page = await t.open("#/", { query: `?token=${encodeURIComponent(bad)}&theme=light`, theme: null, token: null });
      await ready(page);
      t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), location.pathname + location.search + location.hash]),
        [null, "/next/?theme=light#/"], `${bad}：不存、地址里拿掉`);
    }
    const page = await t.open("#/", { query: `?token=${TOK64}` });
    await ready(page);
    t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), location.search]), ["mock", ""], "已有令牌：不覆盖，地址里照样拿掉");
  },

  "根地址收 ?token=：第一次收下、已有的不覆盖、格式不对的不存；1023 宽留在旧界面（旧界面也照这个规矩收、拿掉），1024 宽去新界面；?classic=0 取消": async t => {
    const toNext = page => page.waitForURL(u => new URL(u).pathname === "/next/");
    const stored = page => page.evaluate(() => localStorage.getItem("amh_token"));

    let page = await t.open("#/settings/about", { path: "/", query: `?token=${TOK64}`, token: null });
    await toNext(page);
    t.eq([await stored(page), new URL(page.url()).search], [TOK64, ""], "第一次收下，地址里不带令牌");

    page = await t.open("#/", { path: "/", query: `?token=${TOK32}` });
    await toNext(page);
    t.eq(await stored(page), "mock", "已有令牌：不覆盖");

    page = await t.open("#/", { path: "/", query: "?token=abc", token: null });
    await toNext(page);
    t.eq([await stored(page), new URL(page.url()).search], [null, ""], "格式不对：不存、也不带过去");

    // 1023 宽：留在旧界面，令牌由旧界面收下、从地址里拿掉
    page = await t.open("#/instances", { path: "/", query: `?token=${TOK64}&x=1`, token: null, viewport: { width: 1023, height: 800 } });
    await page.waitForSelector('script[src="app.js"]', { state: "attached" });
    await t.until(() => page.evaluate(() => !location.search.includes("token")), "旧界面把令牌从地址里拿掉");
    t.eq([await stored(page), new URL(page.url()).pathname, new URL(page.url()).search], [TOK64, "/", "?x=1"], "1023 宽：旧界面收下令牌，别的参数留着");
    t.ok(!(await page.$('script[src="js/main.js"]')), "1023 宽不去新界面");

    page = await t.open("#/instances", { path: "/", query: "?token=abc", token: null, viewport: { width: 1023, height: 800 } });
    await page.waitForSelector('script[src="app.js"]', { state: "attached" });
    await t.until(() => page.evaluate(() => location.search === ""), "旧界面把格式不对的令牌也从地址里拿掉");
    t.eq(await stored(page), null, "旧界面也不存格式不对的令牌");

    page = await t.open("#/", { path: "/", viewport: { width: 1024, height: 800 } });
    await toNext(page);

    // ?classic=1 记在这个标签页里，?classic=0 取消
    page = await t.open("", { path: "/", query: "?classic=1" });
    await page.waitForSelector('script[src="app.js"]', { state: "attached" });
    await page.goto(t.url("/?classic=0#/"));
    await toNext(page);
    t.eq(await page.evaluate(() => sessionStorage.getItem("amh_classic")), null, "?classic=0 清掉偏好");
  },

  "浏览器不让用 localStorage / sessionStorage：根地址照样按宽度分流，令牌放在 # 后面带去新界面（去 /next/ 的请求里没有）、记在这一页里，地址里拿掉": async t => {
    const xTokens = [], navs = [];
    const page = await t.open("#/settings/about", {
      path: "/", query: `?token=${TOK64}`, token: null, theme: null,
      setup: async ctx => {
        await ctx.addInitScript(() => {
          const deny = () => { throw new DOMException("denied", "SecurityError"); };
          Object.defineProperty(window, "localStorage", { configurable: true, get: deny });
          Object.defineProperty(window, "sessionStorage", { configurable: true, get: deny });
        });
        ctx.on("request", r => {
          if (r.isNavigationRequest()) navs.push(r.url());
          if (new URL(r.url()).pathname.startsWith("/api/")) xTokens.push(r.headers()["x-token"] || "");
        });
      },
    });
    await page.waitForURL(u => new URL(u).pathname === "/next/" && !new URL(u).hash.includes("token"));
    await t.until(() => xTokens.length > 0, "新界面发出了请求");
    t.eq(xTokens[0], TOK64, "令牌记在这一页里，请求照样带上");
    const toNextNavs = navs.filter(u => new URL(u).pathname === "/next/");
    t.ok(toNextNavs.length > 0 && toNextNavs.every(u => !u.includes(TOK64)), "去 /next/ 的请求不带令牌（Codex r3 第 3 条）：" + navs.join(" | "));
    t.eq(new URL(page.url()).search, "", "地址里不留令牌");
    t.eq(new URL(page.url()).hash, "#/settings/about", "原来要去的页面照样去");

    // 窄屏留在旧界面：旧界面收令牌时存不下也不中断，照样从地址里拿掉，请求带上
    const oldTokens = [];
    const phone = await t.open("#/instances", {
      path: "/", query: `?token=${TOK64}`, token: null, theme: null, viewport: { width: 390, height: 844 },
      setup: async ctx => {
        await ctx.addInitScript(() => {
          const deny = () => { throw new DOMException("denied", "SecurityError"); };
          Object.defineProperty(window, "localStorage", { configurable: true, get: deny });
          Object.defineProperty(window, "sessionStorage", { configurable: true, get: deny });
        });
        ctx.on("request", r => { if (new URL(r.url()).pathname.startsWith("/api/")) oldTokens.push(r.headers()["x-token"] || ""); });
      },
    });
    await phone.waitForSelector('script[src="app.js"]', { state: "attached" });
    await t.until(() => phone.evaluate(() => location.search === ""), "旧界面把令牌从地址里拿掉");
    await t.until(() => oldTokens.length > 0, "旧界面发出了请求");
    t.eq(oldTokens[0], TOK64, "旧界面：令牌记在这一页里，请求照样带上");
  },

  "根地址 / 按屏幕宽度分流（作者 12-16 定）：宽屏去新界面 /next/、只带 # 后面的地址；窄屏和 ?classic=1 留在旧界面": async t => {
    const page = await t.open("#/settings/about", { path: "/", query: "?theme=light" });
    await page.waitForURL(u => new URL(u).pathname === "/next/");
    await page.waitForSelector('script[src="js/main.js"]', { state: "attached" });
    t.eq(new URL(page.url()).search, "", "去新界面时不带查询参数");
    t.ok(new URL(page.url()).hash.startsWith("#/settings"), "带上 # 后面的地址：" + page.url());

    const classic = await t.open("", { path: "/", query: "?classic=1" });
    await classic.waitForSelector("#sidebar");
    t.ok(await classic.$('script[src="app.js"]'), "?classic=1 留在旧界面（加载 app.js）");
    await classic.goto(t.url("/#/instances")); // 这个标签页里一直有效
    await classic.waitForSelector("#sidebar");
    t.eq(new URL(classic.url()).pathname, "/", "同一标签页再打开 / 仍是旧界面");

    const phone = await t.open("", { path: "/", viewport: { width: 390, height: 844 } });
    await phone.waitForSelector('script[src="app.js"]', { state: "attached" });
    await phone.waitForTimeout(300); // 要跳的话这时已经跳了
    t.ok(await phone.$('script[src="app.js"]') && !(await phone.$('script[src="js/main.js"]')), "窄屏留在旧界面");
  },

  "仿真后端：文件夹回 index.html，重定向和 Go 的 http.FileServer 一样，类型同 staticTypes": async t => {
    await t.startMock();
    const get = async p => {
      const r = await fetch(t.url(p), { redirect: "manual" });
      return { s: r.status, loc: r.headers.get("location"), type: r.headers.get("content-type"), cc: r.headers.get("cache-control"), body: await r.text() };
    };
    for (const [p, loc] of [["/next", "next/"], ["/next?theme=dark", "next/?theme=dark"], ["/next/index.html", "./"], ["/index.html", "./"], ["/next/js", "js/"], ["/app.js/", "../app.js"]]) {
      const r = await get(p);
      t.eq([r.s, r.loc, r.cc], [301, loc, "no-store"], p + " 的重定向");
    }
    const idx = await get("/next/");
    t.eq([idx.s, idx.type], [200, "text/html; charset=utf-8"], "/next/ 的状态和类型");
    t.ok(idx.body.includes('<script type="module" src="js/main.js">'), "/next/ 回的应是 next/index.html");
    for (const [p, type] of [["/next/js/main.js", "text/javascript; charset=utf-8"], ["/next/styles/tokens.css", "text/css; charset=utf-8"], ["/img/logo-16.png", "image/png"], ["/fonts/Geist-latin.woff2", "font/woff2"]]) {
      const r = await get(p);
      t.eq([r.s, r.type], [200, type], p + " 的类型");
    }
    const list = await get("/next/js/");
    t.ok(list.s === 200 && list.body.includes('<a href="core/">core/</a>') && list.body.includes('<a href="main.js">main.js</a>'), "没有 index.html 的文件夹列出里面的文件：" + list.body.slice(0, 120));
    t.eq((await get("/next/nope.js")).s, 404, "不存在的文件");
    // 不许越出 ui：编码过的反斜杠在 Windows 上是路径分隔符，浏览器和 fetch 都会把它规整掉，这里直接发原始请求
    const raw = await new Promise((ok, fail) => http.get({ host: "127.0.0.1", port: t.mock.port, path: "/..%5C..%5C..%5Ctools%5Cui-dev%5Cserver.js" }, r => { r.resume(); ok(r.statusCode); }).on("error", fail));
    t.eq(raw, 404, "越出 ui 的路径");
  },
};
