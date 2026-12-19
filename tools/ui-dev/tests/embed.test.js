// 嵌入模式（远端 MineDeck 装进本机窗口 1280×760 的框里，地址带 ?embed=cloud，见 docs/计划/2026-12-15-云服务器连接-草图说明.md 第四节）：
// 判断「是窗口」还得是顶层页面；embed=cloud 且不是顶层才进嵌入模式——不画自己的标题栏、整页按 1280×760 排、
// 外链经 postMessage 交给外层页面开。顶层页面（含窗口版）带 ?embed=cloud 不进嵌入模式，行为照旧。
// 「不是顶层」用仿真后端 /__test/frame 套一层 iframe 模拟（server.js 里只在测试里用的路由）。
"use strict";

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });

// 开一页「外层页面套 iframe」：外层是 /__test/frame，框里是 src 指定的地址（默认正好 1280×760）。
// 返回 { page, frame }：page 是外层页面（收 postMessage、改框大小都在这边），frame 是框里的页面。
async function openFramed(t, src, o = {}) {
  const page = await t.open("", { path: "/__test/frame", query: "?src=" + encodeURIComponent(src), ...o });
  let frame = null;
  await t.until(() => {
    frame = page.frames().find(f => f !== page.mainFrame() && f.url().includes("/next/"));
    return !!frame;
  }, "框里的 /next/ 页面出现");
  return { page, frame };
}

// 框里读运行环境（和页面同一个模块实例）
const envOf = frame => frame.evaluate(async () => {
  const { env } = await import("./js/core/env.js");
  return { isWindow: env.isWindow, isEmbed: env.isEmbed };
});

module.exports = {
  "嵌入·顶层页面带 ?embed=cloud 不进嵌入模式：标题栏照常画，整页仍按 1280×800 的基准缩": async t => {
    let page = await t.open("#/", { query: "?embed=cloud" });
    await ready(page);
    let r = await page.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      const tb = document.getElementById("titlebar");
      return {
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        tb: !!tb, logo: !!tb && !!tb.querySelector(".tb-logo"),
        h: tb ? Math.round(tb.getBoundingClientRect().height) : 0,
        hVar: getComputedStyle(document.documentElement).getPropertyValue("--h-titlebar").trim(),
        keys: document.querySelectorAll(".tb-wc").length,
        zoom: document.documentElement.style.zoom,
      };
    });
    t.eq([r.isWindow, r.isEmbed], [false, false], "顶层页面带 ?embed=cloud 不进嵌入模式，也不是窗口版");
    t.eq([r.tb, r.logo, r.h, r.hVar], [true, true, 40, "40px"], "标题栏照常画（40 高，左边小图标）");
    t.eq(r.keys, 0, "浏览器里照旧不画窗口三键");
    t.eq(r.zoom, "", "1280×800 不缩放");

    // 压到 1280×760：顶层仍按 800 的基准缩（760/800 = 0.95），不是嵌入模式的 760 基准
    page = await t.open("#/", { query: "?embed=cloud", viewport: { width: 1280, height: 760 } });
    await ready(page);
    await t.until(() => page.evaluate(() => document.documentElement.style.zoom === "0.95"), "顶层页面按 800 的基准缩到 0.95");
  },

  "嵌入·iframe 里带 ?embed=cloud 进嵌入模式：不画标题栏，1280×760 下比例为 1，压小按 760 的基准缩": async t => {
    const { page, frame } = await openFramed(t, "/next/?embed=cloud#/");
    await ready(frame);
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === ""), "框正好 1280×760 时不缩放");
    const r = await frame.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      const { currentScale } = await import("./js/shell/scale.js");
      return {
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        w: window.innerWidth, h: window.innerHeight,
        tb: !!document.getElementById("titlebar"),
        hVar: getComputedStyle(document.documentElement).getPropertyValue("--h-titlebar").trim(),
        keys: document.querySelectorAll(".tb-wc").length,
        zoom: document.documentElement.style.zoom,
        scale: document.documentElement.dataset.scale,
        current: currentScale(),
      };
    });
    t.eq([r.isWindow, r.isEmbed], [false, true], "框里进嵌入模式，不算窗口版");
    t.eq([r.w, r.h], [1280, 760], "框正好 1280×760");
    t.eq([r.tb, r.hVar, r.keys], [false, "0px", 0], "不画标题栏，它占的高度也让掉，没有窗口三键");
    t.eq([r.zoom, r.scale, r.current], ["", undefined, 1], "1280×760 下缩放比例为 1");

    // 把框压到 1024×608：按 min(1024/1280, 608/760) = 0.8 缩；拉回 1280×760 清空
    await page.evaluate(() => { const f = document.getElementById("f"); f.style.width = "1024px"; f.style.height = "608px"; });
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === "0.8"), "框压小后按 760 的基准缩到 0.8");
    t.eq(await frame.evaluate(() => document.documentElement.dataset.scale), "0.8", "data-scale 记下比例");
    await page.evaluate(() => { const f = document.getElementById("f"); f.style.width = "1280px"; f.style.height = "760px"; });
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === ""), "拉回 1280×760 清空缩放");
  },

  "嵌入·iframe 里注入宿主函数（模拟 WebView2 把包装注入进框）仍不算窗口版：isWindow 为 false，不画三键、照常缩放、不报窗口底色": async t => {
    const { page, frame } = await openFramed(t, "/next/?embed=cloud#/", { host: true });
    await ready(frame);
    const r = await frame.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return {
        hostFn: typeof window.hostWinClose === "function",
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        tb: !!document.getElementById("titlebar"),
        keys: document.querySelectorAll(".tb-wc").length,
        splashHidden: document.getElementById("splash").hidden,
      };
    });
    t.eq(r.hostFn, true, "宿主函数确实注入进了框里");
    t.eq([r.isWindow, r.isEmbed], [false, true], "框里不算窗口版，进嵌入模式");
    t.eq([r.tb, r.keys], [false, 0], "不画标题栏和窗口三键（不画第二套窗口按钮）");
    t.eq(r.splashHidden, true, "不播窗口版冷启动画面");

    // 缩放照做（不会再以为自己是窗口而跳过整页缩放）：压小框按 760 的基准缩
    await page.evaluate(() => { const f = document.getElementById("f"); f.style.width = "1024px"; f.style.height = "608px"; });
    await t.until(() => frame.evaluate(() => document.documentElement.style.zoom === "0.8"), "注入了宿主函数也照常整页缩放");

    // 不上报窗口底色（remote 的页面没有自己的窗口）
    await frame.waitForTimeout(700); // 上报有 400 毫秒的合并
    t.eq(t.mock.state.config.chromeColor, "", "嵌入模式不上报窗口底色");
  },

  "嵌入·框里点外部链接：外层页面收到 minedeck:open-url 且不开新窗口，非 http/https 的地址不发": async t => {
    const { page, frame } = await openFramed(t, "/next/?embed=cloud#/");
    await ready(frame);
    const popups = [];
    t.ctx.on("page", p => popups.push(p.url()));
    // 框里摆一个外链（固定定位，真鼠标点得到）
    await frame.evaluate(() => {
      const a = document.createElement("a");
      a.id = "lnk-ext";
      a.href = "https://example.com/path?q=1";
      a.textContent = "外链";
      a.style.cssText = "position:fixed;left:20px;top:20px;z-index:99;";
      document.body.append(a);
    });
    const before = frame.url();
    await frame.click("#lnk-ext");
    await t.until(() => page.evaluate(() => window.__msgs.length === 1), "外层页面收到一条消息");
    t.eq(await page.evaluate(() => window.__msgs), [{ type: "minedeck:open-url", url: "https://example.com/path?q=1" }], "外层收到外链消息");
    t.eq(frame.url(), before, "框里的页面没有被带到别的网站去");
    t.eq(popups, [], "没有开新窗口");

    // openURL 和 window.open 走同样的规矩：只有 http/https 的外站地址发出去
    const r = await frame.evaluate(async () => {
      const host = await import("./js/core/host.js");
      host.openURL("ftp://example.com/x");          // 别的协议：不发
      host.openURL("mailto:a@example.com");         // 别的协议：不发
      host.openURL("/next/?embed=cloud#/settings"); // 同源：不发
      host.openURL("https://example.com/two");      // 发
      const w = window.open("https://example.com/three"); // 发，且没有窗口对象可给
      return { winOpenNull: w === null };
    });
    t.eq(r.winOpenNull, true, "window.open 被拦下，不返回窗口对象");
    await t.until(() => page.evaluate(() => window.__msgs.length === 3), "外层再收到两条消息");
    t.eq(await page.evaluate(() => window.__msgs.slice(1)), [
      { type: "minedeck:open-url", url: "https://example.com/two" },
      { type: "minedeck:open-url", url: "https://example.com/three" },
    ], "只有 http/https 的外站地址发出去");
    t.eq(popups, [], "仍然没有开新窗口");
  },

  "嵌入·根地址 /?embed=cloud 宽屏下跳到 /next/?embed=cloud 并保留 # 部分，不带 embed 时照旧不带查询串": async t => {
    let page = await t.open("#/settings/about", { path: "/", query: "?embed=cloud" });
    await page.waitForURL(u => new URL(u).pathname === "/next/");
    await ready(page);
    let u = new URL(page.url());
    t.eq([u.pathname, u.search, u.hash], ["/next/", "?embed=cloud", "#/settings/about"], "带 embed=cloud 去 /next/，# 后面的地址保留");

    // 还带别的参数时：只有 embed=cloud 被带过去
    page = await t.open("#/settings/about", { path: "/", query: "?embed=cloud&theme=light" });
    await page.waitForURL(u => new URL(u).pathname === "/next/");
    u = new URL(page.url());
    t.eq([u.search, u.hash], ["?embed=cloud", "#/settings/about"], "别的查询参数仍然不带");

    // 不带 embed：和现在一样，查询串丢掉、只带 # 后面的地址
    page = await t.open("#/settings/about", { path: "/", query: "?theme=light" });
    await page.waitForURL(u => new URL(u).pathname === "/next/");
    u = new URL(page.url());
    t.eq([u.search, u.hash], ["", "#/settings/about"], "不带 embed 时跳转和现在一样");
  },

  "嵌入·框里换页只改 #，?embed=cloud 一直留在地址上，刷新以后仍是嵌入模式": async t => {
    const { frame } = await openFramed(t, "/next/?embed=cloud#/");
    await ready(frame);
    // 经底部胶囊换页（路由只改 # 后面的）
    await frame.click('#dock [data-dock="settings"]');
    await frame.waitForFunction(() => location.hash === "#/settings/tunnels");
    let u = new URL(frame.url());
    t.eq([u.pathname, u.search, u.hash], ["/next/", "?embed=cloud", "#/settings/tunnels"], "换页只改 #，查询串留着");

    // 刷新框里的页面：参数还在，仍是嵌入模式
    await frame.goto(frame.url());
    await ready(frame);
    const r = await frame.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return { isEmbed: env.isEmbed, search: location.search, tb: !!document.getElementById("titlebar") };
    });
    t.eq([r.isEmbed, r.search, r.tb], [true, "?embed=cloud", false], "刷新以后仍是嵌入模式，地址上的参数没丢");
  },

  "嵌入·顶层窗口版行为不变：host: true 标题栏和三键照旧，带 ?embed=cloud 也仍是窗口版": async t => {
    let page = await t.open("#/", { host: true });
    await ready(page);
    await t.until(() => page.evaluate(() => window.__host.includes("hostReady")), "hostReady");
    let r = await page.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return {
        isWindow: env.isWindow, isEmbed: env.isEmbed,
        keys: [...document.querySelectorAll("#titlebar .tb-wc")].map(b => b.getAttribute("aria-label")),
        hVar: getComputedStyle(document.documentElement).getPropertyValue("--h-titlebar").trim(),
      };
    });
    t.eq([r.isWindow, r.isEmbed], [true, false], "顶层窗口版照常是窗口版，不进嵌入模式");
    t.eq(r.keys, ["最小化", "最大化", "关闭"], "窗口三键照旧");
    t.eq(r.hVar, "40px", "标题栏高度照旧");

    // 顶层窗口版地址带 ?embed=cloud：参数只管版面，顶层不进嵌入模式，仍是窗口版
    page = await t.open("#/", { host: true, query: "?embed=cloud" });
    await ready(page);
    r = await page.evaluate(async () => {
      const { env } = await import("./js/core/env.js");
      return { isWindow: env.isWindow, isEmbed: env.isEmbed, keys: document.querySelectorAll("#titlebar .tb-wc").length };
    });
    t.eq([r.isWindow, r.isEmbed, r.keys], [true, false, 3], "顶层带 ?embed=cloud 仍是窗口版，三键照旧");
  },
};
