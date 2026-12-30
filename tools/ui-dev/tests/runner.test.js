// 辅助自己的用例（见 helpers.js 的 Case）：allowStatus 只放过指定状态码的那条控制台报错；打开页面时样式表没请求成会重开一次；
// 浏览器只连得到 127.0.0.1（见 browser.js）。
"use strict";
const { Case } = require("./helpers");

const CONSOLE_409 = "控制台：Failed to load resource: the server responded with a status of 409 (Conflict)";
const CONSOLE_400 = "控制台：Failed to load resource: the server responded with a status of 400 (Bad Request)";
const CONSOLE_OTHER = "控制台：脚本自己打的 console.error";
const PAGE_ERROR = "Error: 没接住的异常\n    at somewhere (page.js:1:1)";

module.exports = {
  "首个页面只写一次外观和令牌，刷新和新标签页不会恢复，下一次开页相互隔离": async t => {
    const read = page => page.evaluate(() => [localStorage.getItem("amh_theme"), localStorage.getItem("amh_token")]);
    const page = await t.open("#/", { theme: "light" });
    t.eq(await read(page), ["light", "mock"], "首个页面的初值");
    t.eq(await page.getAttribute("html", "data-theme"), "light", "应用读取到了外观");
    await page.evaluate(() => {
      localStorage.setItem("amh_theme", "dark");
      localStorage.removeItem("amh_token");
    });
    await page.reload();
    t.eq(await read(page), ["dark", null], "刷新不会写回初值");
    const other = await t.ctx.newPage();
    await other.goto(t.url("/next/"));
    t.eq(await read(other), ["dark", null], "新标签页保持最新状态");
    const fresh = await t.open("#/", { theme: null, token: null });
    t.eq(await read(fresh), [null, null], "新上下文不沿用上次的外观");
  },

  "用例的浏览器只连得到 127.0.0.1，由 route 托管的外部地址照常可用": async t => {
    const other = await t.startAnother();
    const hosted = "https://hosted.example.invalid/";
    const page = await t.open("#/", { setup: ctx => ctx.route(hosted, route => route.fulfill({ body: "ok" })) });
    t.allowErrors = true; // 连接失败会在控制台留下报错
    const reach = url => page.evaluate(u => fetch(u, { mode: "no-cors" }).then(() => true, () => false), url);
    t.ok(await reach(other.url), "127.0.0.1 上的另一个后端");
    // 同一个后端换成别的主机名就不再直连，等同于外部地址。这样检查不依赖外网。
    t.ok(!await reach(other.url.replace("127.0.0.1", "localhost")), "其他主机名应连接失败");
    t.ok(await reach(hosted), "route 托管的地址");
  },

  "allowStatus 只放过指定状态码的控制台报错，别的状态码、没接住的异常、别的控制台报错都让 noErrors 抛错": async t => {
    const expectThrow = (c, why) => {
      let threw = false;
      try { c.noErrors(); } catch { threw = true; }
      t.ok(threw, why);
    };

    // 登记 409：只有 409 那条被放过，400、别的控制台报错、没接住的异常都还在
    const c1 = new Case(null);
    c1.allowStatus(409);
    c1.errors.push(CONSOLE_409, CONSOLE_400, CONSOLE_OTHER, PAGE_ERROR);
    expectThrow(c1, "还有 400、别的控制台报错和没接住的异常时 noErrors 应抛错");
    t.eq(c1.unallowedErrors(), [CONSOLE_400, CONSOLE_OTHER, PAGE_ERROR], "只放过 409 那一条");

    // 只有一条登记的报错时不抛错
    const c2 = new Case(null);
    c2.allowStatus(409);
    c2.errors.push(CONSOLE_409);
    c2.noErrors();

    // 多个状态码可以一起登记
    const c3 = new Case(null);
    c3.allowStatus(400, 409);
    c3.errors.push(CONSOLE_409, CONSOLE_400);
    c3.noErrors();

    // 没登记的状态码不放过；允许的写法只认「Failed to load resource: … status of N」这一种原文
    const c4 = new Case(null);
    c4.allowStatus(409);
    c4.errors.push("控制台：Failed to load resource: net::ERR_FAILED");
    expectThrow(c4, "不是状态码那条原文的控制台报错不放过");
    const c5 = new Case(null);
    c5.errors.push(CONSOLE_409);
    expectThrow(c5, "没调用 allowStatus 时 409 也不放过");

    // allowErrors 照旧：放过全部控制台报错，不动没接住的异常
    const c6 = new Case(null);
    c6.allowErrors = true;
    c6.errors.push(CONSOLE_409, CONSOLE_OTHER);
    c6.noErrors();
    c6.errors.push(PAGE_ERROR);
    expectThrow(c6, "allowErrors 不放过没接住的异常");
  },

  "打开页面时 base.css 没请求成（机器忙时本机网络缓冲一时用光）：重开一次，启动画面照样藏着，第一次的报错不算；两次都没请求成的照样算": async t => {
    let n = 0;
    let page = await t.open("#/", { setup: ctx => ctx.route("**/styles/base.css", r => (n++ ? r.continue() : r.abort())) });
    t.eq(n, 2, "缺了样式表，重开一次");
    t.eq(await page.evaluate(() => getComputedStyle(document.getElementById("splash")).display), "none", "启动画面藏着，没有盖住整页");
    t.eq(t.errors, [], "第一次的加载失败不算页面报错");

    // 第一次打开时别的报错不跟着丢
    n = 0;
    page = await t.open("#/", { setup: async ctx => {
      await ctx.route("**/styles/base.css", r => (n++ ? r.continue() : r.abort()));
      await ctx.route("**/img/not-there.png", r => r.abort());
      if (!n) await ctx.addInitScript(() => { console.error("第一次打开时脚本自己的报错"); new Image().src = "/img/not-there.png"; });
    } });
    t.eq([n, [...t.errors].sort()], [2, ["控制台：Failed to load resource: net::ERR_FAILED（/img/not-there.png）", "控制台：第一次打开时脚本自己的报错"]],
      "只丢缺样式表造成的，脚本自己的报错、别的文件没请求成的都留着");
    t.errors.length = 0; // 这一条是故意摆的

    n = 0;
    page = await t.open("#/", { setup: ctx => ctx.route("**/styles/base.css", r => { n++; return r.abort(); }) });
    t.eq(n, 2, "只重开一次");
    await t.until(() => t.errors.length > 0, "第二次还没请求成：报错留着");
    t.ok(t.errors.every(e => e.includes("net::ERR_FAILED")), "留着的就是那条加载失败：" + t.errors.join("; "));
    t.errors.length = 0; // 这一条是故意摆的
  },
};
