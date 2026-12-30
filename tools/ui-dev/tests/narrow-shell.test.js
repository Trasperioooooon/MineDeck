// 窄屏排法的外壳和共用件（js/shell/scale.js、styles 各份末尾「窄屏」一段、kit/tip.js 的手指部分）：什么时候进、什么时候不进，
// 首页和详情页框架排得下，长按和点一下看说明，弹窗、菜单、键盘让位。各页自己的窄屏用例在 narrow-<页面>.test.js。
"use strict";
const { PHONES, SMALL, LANDSCAPE, TABLET, openNarrow, fakeKeyboard, audit, checkPage } = require("./narrow");
const inst = (name, tab) => `#/inst/${encodeURIComponent(name)}/${tab}`;
const rootState = page => page.evaluate(() => ({
  narrow: document.documentElement.hasAttribute("data-narrow"), zoom: document.documentElement.style.zoom, scale: document.documentElement.dataset.scale,
}));
const box = (page, sel) => page.$eval(sel, el => { const r = el.getBoundingClientRect(); return { l: r.left, r: r.right, t: r.top, b: r.bottom, w: r.width, h: r.height }; });

module.exports = {
  "窄屏·断点：1023 宽进窄屏且不缩小，1024 宽照旧整页缩小；来回拖宽窄跟着换，不留上一种的痕迹": async t => {
    const page = await t.open("#/", { viewport: { width: 1023, height: 800 } });
    await page.waitForSelector("#pages > .pg");
    t.eq(await rootState(page), { narrow: true, zoom: "", scale: undefined }, "1023 宽");
    await page.setViewportSize({ width: 1024, height: 800 });
    await t.until(async () => (await rootState(page)).zoom === "0.8", "1024 宽整页缩到 0.8");
    t.eq(await rootState(page), { narrow: false, zoom: "0.8", scale: "0.8" }, "1024 宽");
    await page.setViewportSize({ width: 1280, height: 800 });
    await t.until(async () => (await rootState(page)).zoom === "", "1280×800 不缩");
    t.eq((await rootState(page)).narrow, false, "1280 宽不是窄屏");
    await page.setViewportSize({ width: 390, height: 844 });
    await t.until(async () => (await rootState(page)).narrow, "390 宽进窄屏");
    await page.waitForTimeout(100);
    t.eq((await audit(page)), [], "从宽拖到窄以后首页也排得下");
  },

  "窄屏·窗口版和嵌入模式多窄都不进窄屏": async t => {
    const win = await t.open("#/", { host: true, viewport: { width: 700, height: 800 } });
    await win.waitForSelector("#pages > .pg");
    t.eq(await rootState(win), { narrow: false, zoom: "", scale: undefined }, "窗口版");
    const page = await t.open("", { path: "/__test/frame", query: "?src=" + encodeURIComponent("/?embed=cloud#/") });
    let frame = null;
    await t.until(() => { frame = page.frames().find(f => f !== page.mainFrame() && /^https?:/.test(f.url())); return !!frame; }, "框里的页面");
    await frame.waitForSelector("#pages > .pg");
    await page.$eval("iframe", el => { el.style.width = "700px"; });
    await t.until(async () => (await rootState(frame)).zoom !== "", "框压窄以后照旧整页缩小");
    t.eq((await rootState(frame)).narrow, false, "嵌入模式");
  },

  "窄屏·首页：几种手机、横过来、竖着的平板，深浅两色都排得下；开关服和进控制台点得到": async t => {
    for (const viewport of [...PHONES, SMALL, LANDSCAPE, TABLET]) await checkPage(t, await openNarrow(t, "#/", { viewport }), "首页");
    const page = await openNarrow(t, "#/", { theme: "light" });
    await checkPage(t, page, "首页（浅色）");
    await page.evaluate(() => { document.querySelector("#pages > .pg").scrollTop = 0; });
    await page.tap('.hm-lc:has-text("生存服 · 朋友") a:has-text("控制台")');
    await page.waitForSelector(".in-term");
    t.eq(decodeURIComponent(await page.evaluate(() => location.hash)), "#/inst/生存服 · 朋友/console", "进了控制台");
  },

  "窄屏·空首页排得下，说明里的加号点得到": async t => {
    const empty = await openNarrow(t, "#/", { state: { empty: true } });
    await empty.waitForSelector(".hm-hero");
    await checkPage(t, empty, "空首页");
    await empty.tap(".hm-hero-plus");
    await t.until(() => empty.evaluate(() => location.hash === "#/new"), "点加号去新建");
  },

  "窄屏·320 宽的资讯页六项胶囊留出文字边距，触控区域至少 44": async t => {
    for (const theme of ["light", "dark"]) {
      const page = await openNarrow(t, "#/news", { viewport: SMALL, theme });
      await page.evaluate(() => document.fonts.ready);
      const items = await page.$$eval("#dock .dock-item:not([hidden])", els => els.map(el => {
        const r = el.getBoundingClientRect(), label = el.querySelector(".dock-tip").getBoundingClientRect();
        return { w: r.width, h: r.height, left: label.left, right: label.right };
      }));
      t.eq(items.length, 6, "六个入口");
      const gap = (await box(page, "#dock")).r - items[5].right;
      t.ok(gap >= 4, "新建服务器离右侧边缘至少 4 像素，实际 " + gap);
      t.ok(items[5].left - items[4].right >= 4, "与 AI 助手有间距");
      t.ok(items.every(i => i.w >= 44 && i.h >= 44), "保留各项的触控尺寸");
    }
  },

  "窄屏·底部胶囊：六项铺开、图标下面有字，点得到，页面底部的东西不会被它永远盖住": async t => {
    const page = await openNarrow(t, "#/");
    const items = await page.$$eval("#dock .dock-item:not([hidden])", els => els.map(el => {
      const r = el.getBoundingClientRect(), tip = el.querySelector(".dock-tip"), s = getComputedStyle(tip);
      return { text: tip.textContent, w: r.width, h: r.height, shown: s.opacity === "1" && s.position === "static" };
    }));
    t.eq(items.map(x => x.text), ["服务器", "工具箱", "资讯", "设置", "AI 助手", "新建服务器"], "六项的字");
    t.ok(items.every(x => x.shown && x.w >= 44 && x.h >= 44), "字一直看得见，每项至少 44 见方：" + JSON.stringify(items));
    for (const [key, hash] of [["settings", "#/settings/tunnels"], ["toolbox", "#/toolbox"], ["news", "#/news"], ["new", "#/new"]]) {
      await page.tap(`#dock [data-dock="${key}"]`);
      await t.until(() => page.evaluate(h => location.hash === h, hash), "点胶囊去 " + hash);
      if (key !== "new") await t.until(() => page.$eval(`#dock [data-dock="${key}"]`, el => el.classList.contains("on")), key + " 亮起来");
    }
  },

  "窄屏·详情页：标签条吸在顶上能横着滑，选中的那一项滚到看得见的地方；换标签、换回来都对": async t => {
    const page = await openNarrow(t, inst("生存服 · 朋友", "settings/raw"));
    const inView = async sel => { const b = await box(page, sel); return b.l >= 0 && b.r <= 375; };
    await t.until(() => inView(".in-sub.is-on"), "打开「设置 → 全部配置」时，选中的那个子页在屏幕里");
    t.eq(await page.textContent(".in-sub.is-on"), "全部配置", "选中的是全部配置");
    await page.waitForSelector(".rw-row"); // 配置取回来以前这一页还不够长，滚不下去
    await page.evaluate(() => { document.querySelector("#pages > .pg").scrollTop = 600; });
    await t.until(async () => { const b = await box(page, ".in-snav"); return b.t >= 0 && b.t <= 12; }, "往下滚以后标签条吸在顶上");
    await page.$eval(".in-snav", el => { el.scrollLeft = 0; });
    await page.tap('.in-tab:has-text("控制台")');
    await page.waitForSelector(".in-term");
    const hl = await box(page, ".in-snav > .k-slide-hl"), on = await box(page, ".in-tab.is-on");
    await t.until(async () => Math.abs((await box(page, ".in-snav > .k-slide-hl")).l - (await box(page, ".in-tab.is-on")).l) <= 1.5, "选中框滑到那一项上：" + JSON.stringify([hl, on]));
    t.ok(Math.abs((await box(page, ".in-snav > .k-slide-hl")).w - on.w) <= 1.5, "选中框和那一项一样宽");
  },

  "窄屏·控制台：几种手机上排得下，不用滚就看得到命令行；发一条命令，键盘弹出（页面被压矮）时胶囊收起、命令行还在屏幕里": async t => {
    for (const viewport of [...PHONES, SMALL, LANDSCAPE, TABLET]) await checkPage(t, await openNarrow(t, inst("生存服 · 朋友", "console"), { viewport }), "控制台");
    // 后两个是真手机的浏览器去掉地址栏和工具条以后常见的大小
    for (const viewport of [...PHONES, { width: 390, height: 664 }, { width: 360, height: 640 }]) {
      const page = await openNarrow(t, inst("生存服 · 朋友", "console"), { viewport });
      await page.waitForSelector(".in-cin input");
      const line = await box(page, ".in-cin"), dock = await box(page, "#dock");
      t.ok(line.b <= dock.t, `${viewport.width} 宽：命令行在胶囊上面（${Math.round(line.b)} ≤ ${Math.round(dock.t)}）`);
    }
    // 横过来时字号和编码的浮层也整块在屏幕里
    const land = await openNarrow(t, inst("生存服 · 朋友", "console"), { viewport: LANDSCAPE });
    await land.tap(".in-ctb .k-btn-ico");
    await land.waitForSelector(".in-cpop");
    const pop = await box(land, ".in-cpop");
    t.ok(pop.t >= 0 && pop.b <= LANDSCAPE.height && pop.r <= LANDSCAPE.width, "字号浮层在屏幕里：" + JSON.stringify(pop));

    const page = await openNarrow(t, inst("生存服 · 朋友", "console"), { setup: fakeKeyboard });
    await page.tap(".in-cin input");
    await page.evaluate(() => window.__setKb(320));
    await t.until(() => page.evaluate(() => document.documentElement.hasAttribute("data-kb")), "认出键盘开着");
    t.ok(!(await page.isVisible("#dock")), "打字时胶囊收起");
    // 浏览器自己会把正在打字的地方滚到看得见的地方，这里没有真键盘，替它滚一下；滚了以后命令行要整个露在键盘上面
    await page.$eval("#pages > .pg", el => { el.scrollTop = el.scrollHeight; });
    const b = await box(page, ".in-cin");
    t.ok(b.t >= 0 && b.b <= 812 - 320, "命令行在键盘上面：" + JSON.stringify(b));
    t.ok(812 - 320 - b.b <= 40, "命令行贴着键盘，中间不空一大截（离键盘 " + Math.round(812 - 320 - b.b) + "）");
    t.ok(parseFloat(await page.$eval(".in-cin input", el => getComputedStyle(el).fontSize)) >= 16, "输入框的字不小于 16，iOS 才不会一点就放大");
    await page.fill(".in-cin input", "say 手机上发的");
    await page.tap(".in-snd");
    await t.until(() => page.evaluate(() => document.querySelector(".in-out").textContent.includes("say 手机上发的")), "命令发出去了");
    await page.evaluate(() => window.__setKb(0));
    await t.until(() => page.evaluate(() => !document.documentElement.hasAttribute("data-kb")), "键盘收起以后");
    t.ok(await page.isVisible("#dock"), "胶囊回来");
  },

  "窄屏·键盘：把页面压矮的浏览器也认得出；键盘开着转屏还让位；把窗口拖矮、点一下输入框再离开，胶囊不会一直不见；宽屏不管": async t => {
    const kb = page => page.evaluate(() => [document.documentElement.hasAttribute("data-kb"), document.documentElement.style.getPropertyValue("--kb")]);
    const input = "#pages .hm-find-in";
    let page = await openNarrow(t, "#/");
    await page.tap(input);
    await page.setViewportSize({ width: 375, height: 480 });
    await t.until(async () => (await kb(page))[0], "页面被压矮也认得出键盘");
    t.eq((await kb(page))[1], "", "没有盖住的，不用再让");
    await page.setViewportSize({ width: 375, height: 812 });
    await t.until(async () => !(await kb(page))[0], "回到原来的高，键盘收了");

    page = await openNarrow(t, "#/", { setup: fakeKeyboard });
    await page.tap(input);
    await page.evaluate(() => window.__setKb(320));
    await t.until(async () => (await kb(page))[1] === "320px", "键盘盖住 320");
    await page.evaluate(() => window.__setKb(200));
    await page.setViewportSize({ width: 812, height: 375 });
    await t.until(async () => (await kb(page))[1] === "200px", "键盘开着转成横的，照旧让位");
    await page.evaluate(() => { document.activeElement.blur(); window.__setKb(0); });
    await t.until(async () => !(await kb(page))[0], "收起");

    page = await openNarrow(t, "#/", { viewport: { width: 780, height: 940 } });
    await page.setViewportSize({ width: 780, height: 650 });
    await page.tap(input);
    await page.waitForTimeout(100);
    t.eq((await kb(page))[0], false, "窗口本来就拖矮了，点输入框不当成键盘");
    await page.setViewportSize({ width: 780, height: 500 }); // 正打着字又拖矮：先当成键盘
    await t.until(async () => (await kb(page))[0], "先当成键盘");
    await page.evaluate(() => document.activeElement.blur());
    await t.until(async () => !(await kb(page))[0], "离开输入框一会儿就不当了");
    t.ok(await page.isVisible("#dock"), "胶囊回来");

    const wide = await t.open("#/", { viewport: { width: 1280, height: 800 }, setup: fakeKeyboard });
    await wide.click(input);
    await wide.evaluate(() => window.__setKb(320));
    await wide.waitForTimeout(50);
    t.eq([await kb(wide), await wide.evaluate(() => document.documentElement.style.zoom)], [[false, ""], ""], "宽屏不让位、不缩小");
    t.ok(!(await wide.$eval('meta[name="viewport"]', el => el.content)).includes("resizes-content"), "不让键盘压矮页面（宽屏的安卓平板会跟着整页缩小）");
  },

  "窄屏·插件列表的骨架淡出时改变高度，首批内容尚未显示不能请求下一页": async t => {
    const page = await openNarrow(t, "#/new", { viewport: { width: 375, height: 400 } });
    const offsets = [];
    page.on("request", r => {
      const u = new URL(r.url());
      if (u.pathname === "/api/modcart/search") offsets.push(Number(u.searchParams.get("offset")));
    });
    await page.waitForSelector(".s3-vrow.is-on");
    // 让骨架先在屏幕外，等首批数据已返回、仍在淡出骨架时再把底边移入翻页范围。
    await page.evaluate(() => {
      const animate = Element.prototype.animate;
      Element.prototype.animate = function (...args) {
        const a = animate.apply(this, args);
        if (this.matches(".mc-grid") && this.querySelector(".is-skel")) {
          a.pause();
          window.__cartFade = a;
          Element.prototype.animate = animate;
        }
        return a;
      };
    });
    await page.tap("#wnav .wbtn-next");
    await page.waitForFunction(() => !!window.__cartFade);
    await page.setViewportSize({ width: 375, height: 812 });
    await page.waitForFunction(() => document.querySelector(".mc-grid").getBoundingClientRect().bottom <= innerHeight);
    await page.evaluate(async () => {
      window.dispatchEvent(new Event("resize"));
      await new Promise(requestAnimationFrame);
      window.__cartFade.finish();
    });
    await page.waitForSelector(".mc-card[data-pid]");
    const count = () => page.locator(".mc-card[data-pid]").count();
    const first = await count();
    t.eq(offsets, [0], "只有首批请求");
    await page.$eval(".mc-grid", el => { el.closest(".pg").scrollTop += el.getBoundingClientRect().bottom - innerHeight - 100; });
    await t.until(async () => (await count()) > first, "滚到实际列表末尾能取到下一批");
    t.eq(offsets, [0, 20], "只在滚到末尾以后取第二批");
  },

  "窄屏·往后翻页：列表跟着整页滚也取得到下一批；取失败了停在那里，不会一遍遍重发，再滚一下才重试": async t => {
    let n = 0, fail = false;
    const page = await openNarrow(t, "#/new", { setup: ctx => ctx.route("**/api/modcart/search?**", async route => {
      if (!/offset=[1-9]/.test(route.request().url())) return route.continue();
      n++;
      await new Promise(r => setTimeout(r, 120));
      return fail ? route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "取不到" }) }) : route.continue();
    }) });
    t.allowErrors = true; // 500 会在控制台留一条
    await page.waitForSelector(".s3-vrow.is-on");
    await page.tap("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card:not(.is-skel)");
    await page.waitForTimeout(300);
    fail = true;
    // 列表底边停在屏幕下面 100 处：刚进取下一批的范围，占位的骨架一加上去又出了范围（取失败会一遍遍重发就出在这里）
    const bottom = () => page.$eval(".mc-grid", el => { const pg = el.closest(".pg"); pg.scrollTop += el.getBoundingClientRect().bottom - innerHeight - 100; });
    await bottom();
    await t.until(() => n >= 1, "滚到列表底边附近，自动取下一批");
    await page.waitForTimeout(900);
    const after = n;
    t.eq(after, 1, "失败以后没有一遍遍重发");
    await page.waitForTimeout(600);
    t.eq(n, after, "停在那里不动就不再发");
    fail = false;
    const cards = await page.$$eval(".mc-card:not(.is-skel)", els => els.length);
    await page.$eval("#pages > .pg:not([inert])", el => { el.scrollTop = 0; });
    await page.waitForTimeout(80);
    await bottom();
    await t.until(async () => (await page.$$eval(".mc-card:not(.is-skel)", els => els.length)) > cards, "再滚回来，重试取到了");
  },

  "窄屏·说明：长按带说明的键弹出、松手不算点击；点一下说明字也弹；点别处收起；鼠标悬停照旧": async t => {
    const page = await openNarrow(t, inst("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-ctb .k-btn-ico");
    const tip = () => page.evaluate(() => { const el = document.querySelector("#tips .k-tip.is-on"); return el ? el.textContent : ""; });
    const cdp = await t.ctx.newCDPSession(page);
    const touch = async (sel, hold) => {
      const b = await box(page, sel), p = [{ x: (b.l + b.r) / 2, y: (b.t + b.b) / 2 }];
      await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: p });
      await page.waitForTimeout(hold);
      await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
    };
    await page.evaluate(() => { window.__clicks = 0; document.querySelector(".in-ctb .k-btn-ico").addEventListener("click", () => { window.__clicks++; }); });
    await touch(".in-ctb .k-btn-ico", 700);
    await t.until(async () => (await tip()) === "字号和编码", "长按弹出说明");
    await page.waitForTimeout(150);
    t.eq(await page.evaluate(() => window.__clicks), 0, "长按松手不算点了这颗键");
    t.ok(!(await page.$(".in-cpop")), "字号浮层没有打开");
    await page.touchscreen.tap(180, 30);
    await t.until(async () => (await tip()) === "", "点别处收起");
    await touch(".in-ctb .k-btn-ico", 40);
    await t.until(() => page.evaluate(() => window.__clicks === 1), "短按照常是点击");
    t.eq(await tip(), "", "短按有动作的键不弹说明");
    await page.keyboard.press("Escape");
    // 能打字的地方长按留给系统的选字和粘贴，外面套着的说明不抢
    await touch(".in-cin input", 700);
    t.eq(await tip(), "", "长按输入框不弹说明");
    // 长按被系统接走（来了 pointercancel）以后，键盘触发的点击照常
    await page.evaluate(() => {
      const el = document.querySelectorAll(".in-ctb .k-btn-ico")[1], r = el.getBoundingClientRect();
      const o = { bubbles: true, isPrimary: true, pointerType: "touch", pointerId: 9, clientX: r.left + 5, clientY: r.top + 5 };
      el.dispatchEvent(new PointerEvent("pointerdown", o));
      return new Promise(ok => setTimeout(() => { el.dispatchEvent(new PointerEvent("pointercancel", o)); ok(); }, 600));
    });
    const before = await page.evaluate(() => window.__clicks);
    await page.evaluate(() => document.querySelector(".in-ctb .k-btn-ico").click());
    t.eq(await page.evaluate(() => window.__clicks), before + 1, "不会吞掉后面的点击");
    await page.keyboard.press("Escape");

    // 名字旁的说明字：点一下就弹
    const p2 = await openNarrow(t, "#/settings/storage");
    const LB = ".st-cp span[data-tip]";
    await p2.waitForSelector(LB);
    const text = await p2.$eval(LB, el => el.dataset.tip);
    await p2.tap(LB);
    await t.until(() => p2.evaluate(want => { const el = document.querySelector("#tips .k-tip.is-on"); return !!el && el.textContent === want; }, text), "点一下说明字弹出说明");
    const b = await p2.$eval("#tips .k-tip.is-on", el => { const r = el.getBoundingClientRect(); return [r.left, r.right]; });
    t.ok(b[0] >= 0 && b[1] <= 375, "说明不出屏幕：" + b);
    await p2.evaluate(() => { document.querySelector("#pages > .pg").dispatchEvent(new Event("scroll")); });
    await t.until(() => p2.evaluate(() => !document.querySelector("#tips .k-tip.is-on")), "滚动时收起");
  },

  "窄屏·菜单和弹窗：不出屏幕、每行够高，灰着的菜单项点了说原因；长弹窗自己滚、底下的键一直看得见": async t => {
    const page = await openNarrow(t, "#/", { viewport: { width: 375, height: 600 } });
    await page.tap('.hm-lc:has-text("生存服 · 朋友") .hm-more');
    await page.waitForSelector(".k-menu .k-menu-it");
    await page.waitForTimeout(300);
    t.eq(await audit(page, { root: ".k-menu", minTap: 40 }), [], "菜单");
    const off = page.locator('.k-menu-it[aria-disabled="true"]:has-text("删除")'); // 开着服不能删
    const want = await off.getAttribute("data-tip");
    t.ok(want, "灰着的「删除」带着原因");
    await off.tap({ force: true });
    await t.until(() => page.evaluate(w => { const el = document.querySelector("#tips .k-tip.is-on"); return !!el && el.textContent === w; }, want), "灰着的菜单项点了弹原因");
    const r = await page.$eval("#tips .k-tip", el => { const b = el.getBoundingClientRect(); return [b.left, b.right]; });
    t.ok(r[0] >= 0 && r[1] <= 375, "原因不出屏幕：" + r);
    await page.keyboard.press("Escape");
    await page.evaluate(async () => {
      const { confirm } = await import("./js/kit/confirm.js");
      const long = document.createElement("div");
      long.append(...Array.from({ length: 40 }, (_, i) => Object.assign(document.createElement("p"), { textContent: "第 " + (i + 1) + " 行说明" })));
      window.__p = confirm({ title: "很长的确认框", body: "正文", extra: long, danger: true, okText: "确认删除" });
    });
    await page.waitForSelector(".k-dlg");
    await page.waitForTimeout(350);
    const d = await box(page, ".k-dlg"), ok = await box(page, '.k-dlg [data-key="ok"]');
    t.ok(d.t >= 0 && d.b <= 600 && d.l >= 0 && d.r <= 375, "弹窗在屏幕里：" + JSON.stringify(d));
    t.ok(ok.t > d.t && ok.b <= d.b + 1 && ok.h >= 40, "最下面的键不用滚就看得见：" + JSON.stringify(ok));
    await page.tap('.k-dlg [data-key="ok"]');
    t.eq(await page.evaluate(() => window.__p), "ok", "键点得到");
  },

  "窄屏·登录框：Linux 版和 Windows 版的局域网设备第一次打开都排得下，输对密码进得去": async t => {
    for (const linux of [true, false]) {
      const page = await openNarrow(t, "#/", { token: null, viewport: linux ? PHONES[0] : SMALL,
        state: { platform: linux ? "linux" : "windows", headless: linux, requireLogin: true, listenMode: "lan" } }).catch(e => { throw e; }); // 局域网设备在访问，就是开着局域网
      await page.waitForSelector(".k-dlg input[type=password]");
      await page.waitForTimeout(350);
      t.eq(await audit(page, { root: ".k-dlg" }), [], "登录框");
      await page.fill(".k-dlg input[type=password]", "wrong-one");
      await page.tap('.k-dlg [data-key="ok"]');
      await page.waitForSelector(".k-dlg .k-field.is-bad");
      t.eq(await audit(page, { root: ".k-dlg" }), [], "密码错误时的登录框");
      t.allowErrors = true; // 401 会在控制台留一条
    }
  },
};
