// 界面的外壳：根地址和旧地址 /next/ 两个入口都打得开、标题栏、和窗口宿主打交道、仿真后端怎么托管 ui 这个文件夹
"use strict";
const http = require("http");

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });
// 长得像本机令牌的值（后端 newRandomHex：64 位十六进制；isValidLocalTokenHex 也认 32 位）
const TOK64 = "0123456789abcdef".repeat(4);
const TOK32 = "fedcba9876543210".repeat(2);
// 界面的两个入口：根地址，和旧地址 /next/（同一套文件的另一个入口，见 internal/web/server.go；minedeck url 打出来的是后一个）
const ENTRANCES = ["/", "/next/"];

// 同一入口、同一宽度下只变查询串的场景共用一个标签页。每次都重新加载文档和模块，
// 用 replace 保持两条历史（about:blank 和本页），仍能检查启动时有没有额外跳转。
// 测令牌和存储的用例需要独立的浏览器状态，仍逐个 t.open。
async function openVariant(t, page, hash, { path, viewport, query }) {
  if (!page) return t.open(hash, { path, viewport, query });
  const url = new URL(t.url(path + query + hash)).href;
  await Promise.all([
    page.waitForURL(u => u.href === url),
    page.evaluate(href => location.replace(href), url),
  ]);
  return page;
}

const hexToRgb = h => {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(h.trim());
  return m ? `rgb(${parseInt(m[1], 16)}, ${parseInt(m[2], 16)}, ${parseInt(m[3], 16)})` : "";
};

module.exports = {
  "深浅两色打开根地址 /：经路由装上首页，没有报错，1280×800 不出竖向滚动条，字体和配色都挂上了": async t => {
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

    // 读到配置以后把 --bg 报给后端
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
    t.eq(await page.evaluate(() => [location.hash, location.pathname, history.length === window.__hist0]), ["#/", "/", true], "一开始就打开旧地址：转到 #/ 且不新增历史");
    // 打开以后改地址到旧地址：改地址那一下多一条历史，转过去的那一下不再多
    const len = await page.evaluate(() => history.length);
    await page.evaluate(() => { location.hash = "#/instances"; });
    await page.waitForFunction(() => location.hash === "#/");
    t.eq(await page.evaluate(() => history.length), len + 1, "转旧地址不该多留一条历史");
  },

  "地址里的 ?token= 记下来以后从地址里拿掉，不留历史、别的参数留着、只有一个参数时不留孤零零的 ?": async t => {
    // 令牌的值用本机令牌的样子（64、32 位十六进制）：格式不对的不存，见下一条
    const recHist = async ctx => { await ctx.addInitScript(() => { window.__hist0 = history.length; }); };
    for (const path of ENTRANCES) {
      const page = await t.open("#/", { path, query: `?token=${TOK64}&theme=light`, theme: null, token: null, setup: recHist });
      await ready(page);
      t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), location.pathname + location.search + location.hash, document.documentElement.dataset.theme, history.length === window.__hist0]),
        [TOK64, path + "?theme=light#/", "light", true], path + " 带别的参数时：令牌、地址、外观、不新增历史");

      const page2 = await t.open("#/", { path, query: `?token=${TOK32}`, token: null, setup: recHist });
      await ready(page2);
      t.eq(await page2.evaluate(() => [localStorage.getItem("amh_token"), location.search, location.href.includes("?"), location.pathname + location.hash, history.length === window.__hist0]),
        [TOK32, "", false, path + "#/", true], path + " 只有一个参数时不留孤零零的 ? 且不新增历史");
    }
  },

  "地址里 ?token= 的值不像本机令牌（不是 32 或 64 位十六进制）或者是空的：不存，照样从地址里拿掉；已有令牌时不覆盖": async t => {
    for (const bad of ["", "abc", "only1", TOK64 + "0", "g".repeat(64)]) {
      const page = await t.open("#/", { query: `?token=${encodeURIComponent(bad)}&theme=light`, theme: null, token: null });
      await ready(page);
      t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), location.pathname + location.search + location.hash]),
        [null, "/?theme=light#/"], `${bad || "（空的）"}：不存、地址里拿掉`);
    }
    const page = await t.open("#/", { query: `?token=${TOK64}` });
    await ready(page);
    t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), location.search]), ["mock", ""], "已有令牌：不覆盖，地址里照样拿掉");
  },

  "两个入口（根地址 / 和旧地址 /next/）收 ?token=：第一次收下、已有的不覆盖、格式不对的不存，别的参数留着；手机和电脑一样": async t => {
    const stored = page => page.evaluate(() => localStorage.getItem("amh_token"));
    const where = page => page.evaluate(() => location.pathname + location.search + location.hash);
    for (const path of ENTRANCES) {
      for (const o of [{}, { viewport: { width: 390, height: 844 }, mobile: true }]) {
        const who = path + (o.mobile ? " 手机" : " 电脑");
        let page = await t.open("#/settings/about", { path, query: `?token=${TOK64}&x=1`, token: null, ...o });
        await ready(page);
        t.eq([await stored(page), await where(page)], [TOK64, path + "?x=1#/settings/about"], who + "：第一次收下，地址里拿掉令牌、别的参数留着，不跳走");

        page = await t.open("#/", { path, query: `?token=${TOK32}`, ...o });
        await ready(page);
        t.eq([await stored(page), await where(page)], ["mock", path + "#/"], who + "：已有令牌，不覆盖");

        page = await t.open("#/", { path, query: "?token=abc", token: null, ...o });
        await page.waitForFunction(() => !location.search);
        t.eq([await stored(page), await where(page)], [null, path + "#/"], who + "：格式不对，不存，地址里照样拿掉");
      }
    }
  },

  "浏览器不让用 localStorage / sessionStorage：两个入口带 ?token= 或 #token=…&to=… 打开，令牌记在这一页里（请求照样带上）、地址里拿掉、原来要去的页面照样去；手机和电脑一样": async t => {
    for (const path of ENTRANCES) {
      for (const o of [{}, { viewport: { width: 390, height: 844 }, mobile: true }]) {
        // 第二种是以前根地址的跳转页存不下令牌时用的写法（令牌和原来要去的地址都放在 # 后面），照旧认
        for (const [query, hash] of [[`?token=${TOK64}`, "#/settings/about"], ["", `#token=${TOK64}&to=${encodeURIComponent("/settings/about")}`]]) {
          const who = path + (o.mobile ? " 手机 " : " 电脑 ") + (query ? "?token=" : "#token=…&to=…");
          const xTokens = [], navs = [];
          const page = await t.open(hash, {
            path, query, token: null, theme: null, ...o,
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
          await page.waitForURL(u => !new URL(u).search && !new URL(u).hash.includes("token"));
          await t.until(() => xTokens.length > 0, "界面发出了请求");
          t.eq(xTokens[0], TOK64, who + "：令牌记在这一页里，请求照样带上");
          t.eq(await page.evaluate(() => location.pathname + location.search + location.hash), path + "#/settings/about", who + "：不跳走，地址里不留令牌，原来要去的页面照样去");
          t.eq(navs.length, 1, who + "：页面只载入一次：" + navs.join(" | "));
        }
      }
    }
  },

  "两个入口多宽都是同一套界面：不跳走，查询串和 # 后面的地址原样留着、地址里的外观参数照样生效，?classic=1 没有用，不多留历史": async t => {
    const look = page => page.evaluate(() => { const d = document.documentElement.dataset; return [d.theme, d.scheme, d.accent]; });
    for (const path of ENTRANCES) {
      for (const viewport of [{ width: 1280, height: 800 }, { width: 1023, height: 800 }, { width: 390, height: 844 }]) {
        // 开页时记下的是深色、默认方案（t.open 的 theme 默认 dark）；地址里给了外观参数的以地址为准
        let page;
        for (const [query, want] of [["", ["dark", "craft", "auto"]], ["?theme=light", ["light", "craft", "auto"]],
          ["?theme=light&scheme=nord&accent=teal", ["light", "nord", "teal"]], ["?classic=1", ["dark", "craft", "auto"]]]) {
          page = await openVariant(t, page, "#/settings/about", { path, query, viewport });
          await page.waitForSelector('script[src="js/main.js"]', { state: "attached" });
          await ready(page);
          const who = `${path} ${viewport.width} 宽 ${query || "不带参数"}`;
          t.eq(await page.evaluate(() => location.pathname + location.search + location.hash), path + query + "#/settings/about", who);
          t.eq(await look(page), want, who + "：外观");
          t.eq(await page.evaluate(() => history.length), 2, "不多留历史（about:blank 和这一页）");
        }
      }
    }
  },

  "旧地址 /next/#token=…（minedeck url 打出来的那一行）：就在 /next/ 下打开界面、不跳走，令牌收下、地址里拿掉，脚本样式字体都从 /next/ 下取到；老书签照样去那一页": async t => {
    const xTokens = [], assets = [];
    const watch = ctx => {
      ctx.on("request", r => { if (new URL(r.url()).pathname.startsWith("/api/")) xTokens.push(r.headers()["x-token"] || ""); });
      ctx.on("response", r => { const u = new URL(r.url()); if (/\.(js|css|woff2|png|svg)$/.test(u.pathname)) assets.push([u.pathname, r.status()]); });
    };
    let page = await t.open("#token=" + TOK64, { path: "/next/", token: null, setup: watch });
    await page.waitForURL(u => !new URL(u).hash.includes("token"));
    await ready(page);
    t.eq(await page.evaluate(() => [localStorage.getItem("amh_token"), location.pathname + location.search + location.hash]), [TOK64, "/next/#/"], "令牌收下，落在首页，还在 /next/ 下");
    await t.until(() => xTokens.length > 0, "界面发出了请求");
    t.eq(xTokens[0], TOK64, "请求带的是地址里给的令牌");
    t.eq(await page.evaluate(() => history.length), 2, "不多留历史（about:blank 和这一页）");
    const off = assets.filter(([p, st]) => !p.startsWith("/next/") || (st !== 200 && st !== 304));
    t.ok(assets.length > 20 && off.length === 0, `脚本、样式表、字体都从 /next/ 下取到（共 ${assets.length} 个）：` + JSON.stringify(off.slice(0, 5)));
    t.ok(assets.some(([p]) => p.startsWith("/next/fonts/")) && assets.some(([p]) => p.startsWith("/next/styles/")), "字体和样式表都在里面");

    // 老书签：旧地址后面是页面的地址
    page = await t.open("#/settings/about", { path: "/next/" });
    await ready(page);
    await page.waitForSelector(".st-page");
    t.eq(await page.evaluate(() => location.pathname + location.search + location.hash), "/next/#/settings/about", "就在 /next/ 下打开原来要去的那一页");
  },

  "两个入口带 embed=cloud 和 addr：不跳走、地址原样留着；顶层页面不进嵌入模式（合不合格由界面自己判），手机宽度下也一样": async t => {
    const queries = [
      "?embed=cloud&addr=203.0.113.9&x=1", "?embed=cloud&addr=[2001:db8::1]", "?embed=cloud&addr=" + encodeURIComponent("a\"><b>"),
      "?embed=cloud&addr=" + "a".repeat(256), "?embed=other&addr=203.0.113.9", "?addr=203.0.113.9",
    ];
    for (const path of ENTRANCES) {
      for (const viewport of [{ width: 1280, height: 760 }, { width: 390, height: 844 }]) {
        let page;
        for (const query of queries) {
          page = await openVariant(t, page, "#/", { path, query, viewport });
          await ready(page);
          const want = new URL("http://x" + path + query);
          t.eq(await page.evaluate(() => [location.pathname, location.search, location.hash]), [path, want.search, "#/"], `${path} ${viewport.width} 宽 ${query.slice(0, 60)}`);
          t.eq(await page.evaluate(async () => (await import("./js/core/env.js")).env.isEmbed), false, "顶层页面不进嵌入模式");
        }
      }
    }
  },

  "旧界面的老地址从两个入口打开，都落到现在对应的页": async t => {
    const I = "/inst/" + encodeURIComponent("生存服 · 朋友"), F = "/inst/" + encodeURIComponent("机械动力整合包"); // 后者是 Forge：伙伴和音乐只有模组端有
    const table = [
      ["#/instances", "/"], ["#/create", "/new"], ["#/create/new", "/new"], ["#/create/import", "/import/modpack"], ["#/create/world", "/import/map"],
      ["#/create/transfer", "/import/transfer"], ["#/create/adopt", "/import/adopt"], ["#/tunnels", "/settings/tunnels"],
      ["#/import", "/import/modpack"], ["#/import/world", "/import/map"], ["#/settings", "/settings/tunnels"],
      ["#/settings/startup", "/settings/about"], ["#/settings/notify", "/settings/about"], ["#/settings/storage", "/settings/storage"],
      ["#/toolbox/skin-pack", "/toolbox/skin"], ["#/toolbox/mrpack-export", "/toolbox/mrpack"],
      [`#${I}`, `${I}/console`], [`#${I}/backups`, `${I}/world/backups`], [`#${I}/res`, `${I}/addons`], [`#${I}/cart`, `${I}/addons`],
      [`#${I}/common`, `${I}/settings/common`], [`#${I}/raw`, `${I}/settings/raw`], [`#${I}/jvm`, `${I}/settings/jvm`],
      [`#${I}/worldmap`, `${I}/world/map`], [`#${I}/map`, `${I}/world/map`], [`#${I}/props`, `${I}/settings/raw`],
      [`#${F}/mods`, `${F}/addons`], [`#${I}/plugins`, `${I}/addons`],
      [`#${I}/gameai`, `${I}/ext/gameai`], [`#${F}/companion`, `${F}/ext/companion`], [`#${F}/music`, `${F}/ext/music`],
    ];
    for (const path of ENTRANCES) {
      // 同一入口共用标签页。后续书签先离开文档，避免浏览器把访问变成只改 hash。
      // 逐个冷启动，核对所有旧地址转换、启动后的路由和历史。
      let page;
      for (const [from, to] of table) {
        if (!page) {
          page = await t.open(from, {
            path, setup: ctx => ctx.addInitScript(() => { window.__hist0 = history.length; }),
          });
          await ready(page);
        } else {
          await page.goto("about:blank");
          await page.goto(t.url(path + from));
        }
        await t.until(() => page.evaluate(async ([at, want]) => {
          const { current } = await import("./js/core/router.js");
          return location.pathname === at && location.hash === "#" + want && current()?.path === want;
        }, [path, to]),
          async () => `${path} ${decodeURIComponent(from)} 应落到 ${decodeURIComponent(to)}，现在是 ${decodeURIComponent(page.url())}`);
        t.ok(await page.evaluate(() => history.length === window.__hist0), path + from + " 转换时不增加历史");
      }
    }
  },

  "仿真后端：文件夹回 index.html，重定向和 Go 的 http.FileServer 一样，类型同 staticTypes": async t => {
    await t.startMock();
    const get = async p => {
      const r = await fetch(t.url(p), { redirect: "manual" });
      return { s: r.status, loc: r.headers.get("location"), type: r.headers.get("content-type"), cc: r.headers.get("cache-control"), body: await r.text() };
    };
    for (const [p, loc] of [["/next", "next/"], ["/next?theme=dark", "next/?theme=dark"], ["/next/index.html", "./"], ["/index.html", "./"], ["/js", "js/"], ["/next/js", "js/"], ["/themes.css/", "../themes.css"], ["/next/themes.css/", "../themes.css"]]) {
      const r = await get(p);
      t.eq([r.s, r.loc, r.cc], [301, loc, "no-store"], p + " 的重定向");
    }
    const idx = await get("/");
    t.eq([idx.s, idx.type], [200, "text/html; charset=utf-8"], "/ 的状态和类型");
    t.ok(idx.body.includes('<script type="module" src="js/main.js">'), "/ 回的应是界面的外壳 index.html");
    const old = await get("/next/");
    t.eq([old.s, old.type, old.body === idx.body], [200, "text/html; charset=utf-8", true], "/next/ 回的是同一个外壳页，不跳走");
    for (const [p, type] of [["/js/main.js", "text/javascript; charset=utf-8"], ["/next/js/main.js", "text/javascript; charset=utf-8"], ["/styles/tokens.css", "text/css; charset=utf-8"],
      ["/next/styles/tokens.css", "text/css; charset=utf-8"], ["/next/img/logo-16.png", "image/png"], ["/next/fonts/Geist-latin.woff2", "font/woff2"], ["/img/logo-16.png", "image/png"], ["/fonts/Geist-latin.woff2", "font/woff2"]]) {
      const r = await get(p);
      t.eq([r.s, r.type], [200, type], p + " 的类型");
    }
    const list = await get("/next/js/");
    t.ok(list.s === 200 && list.body.includes('<a href="core/">core/</a>') && list.body.includes('<a href="main.js">main.js</a>'), "没有 index.html 的文件夹列出里面的文件：" + list.body.slice(0, 120));
    t.eq([(await get("/nope.js")).s, (await get("/next/nope.js")).s], [404, 404], "不存在的文件");
    t.eq((await get("/next/next/")).s, 404, "/next/ 这一层只套一次");
    // 不许越出 ui：编码过的反斜杠在 Windows 上是路径分隔符，浏览器和 fetch 都会把它规整掉，这里直接发原始请求
    const raw = await new Promise((ok, fail) => http.get({ host: "127.0.0.1", port: t.mock.port, path: "/..%5C..%5C..%5Ctools%5Cui-dev%5Cserver.js" }, r => { r.resume(); ok(r.statusCode); }).on("error", fail));
    t.eq(raw, 404, "越出 ui 的路径");
  },
};
