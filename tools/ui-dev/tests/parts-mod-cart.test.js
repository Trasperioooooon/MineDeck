// C8 跨页部件测试：parts/mod-cart.js（浏览/分类/搜索/无限滚动/外链、待装清单与自动前置/清空、实例模式已安装/本地上传、工具箱仅客户端模组）
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>mod-cart 夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"><section class="pg" id="root" style="padding:20px;height:560px;max-width:1040px;display:flex;flex-direction:column"></section></main>
<div id="dialogs"></div><div id="menus"></div><div id="toasts" aria-live="polite"></div><div id="tips"></div>
<script type="module">
import { loadStyles } from "./js/core/router.js";
import { installHold } from "./js/kit/hold.js";
import { installTip } from "./js/kit/tip.js";
import { createModCart, styles } from "./js/parts/mod-cart.js";
installTip();
installHold();
await loadStyles(styles);

const qs = new URLSearchParams(location.search);
const mode = qs.get("mode") || "draft";
const core = qs.get("core") || (mode === "instance" ? "paper" : "fabric");
const mc = qs.get("mc") || "1.21.4";
const inst = qs.get("inst") || "";
const installedIds = (qs.get("installed") || "").split(",").filter(Boolean);

window.__installedClicks = 0;
const cart = createModCart({
  mode,
  core,
  coreLabel: core === "paper" ? "Paper" : "Fabric",
  mc,
  inst,
  installedIds,
  onInstall: mode === "instance" ? () => { window.__installedClicks++; } : undefined,
});
document.getElementById("root").appendChild(cart.el);
window.MC = { cart };
</script></body></html>`;

async function openHarness(t, { theme = "dark", host = true, query = "" } = {}) {
  const page = await t.open("#/", {
    theme,
    host,
    path: "/parts-mod-cart.html",
    query,
    setup: async ctx => {
      await ctx.route("**/parts-mod-cart.html*", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
    },
  });
  await page.waitForFunction(() => !!window.MC);
  return page;
}

module.exports = {
  "浏览与待装清单独立滚动，接近底部翻页，筛选和清空后隐藏细条": async t => {
    const draft = Array.from({ length: 16 }, (_, i) => ({
      projectId: "plug" + (10 + i), title: "Plugin " + (10 + i), kind: "plugin",
    }));
    await t.state({ modCart: { draft } });
    const page = await openHarness(t, { query: "?core=paper" });
    await page.waitForSelector('.mc-card[data-pid="plug20"]');
    await page.waitForSelector('.mc-crow[data-rk="mr:plug25"]');
    const browse = ".mc-browse > .k-scroll";
    const cart = ".mc-cart > .k-scroll";
    const body = " > .mc-lwrap.k-scroll-body";
    for (const wrap of [browse, cart]) {
      const thumb = await page.waitForSelector(wrap + ".can-down:not(.can-up) > .k-thumb");
      t.ok(await thumb.evaluate(el => el.offsetHeight > 0), wrap + " 细条有高度");
      t.ok(await page.$eval(wrap + body, el => el.clientHeight > 0 && el.clientHeight === el.parentElement.clientHeight),
        wrap + " 列表占满外层的可用高度");
    }

    const offsets = () => t.mock.state.modcart.searches.map(s => Number(s.offset));
    t.eq(offsets(), [0], "未滚动时只请求第一页");
    await page.$eval(browse + body, el => { el.scrollTop = el.scrollHeight - el.clientHeight - 100; });
    await page.waitForSelector('.mc-card[data-pid="plug30"]');
    t.eq(offsets(), [0, 20], "离底 100 像素时请求下一页");
    await page.waitForSelector(browse + ".can-up.can-down");
    await page.waitForSelector(cart + ".can-down:not(.can-up)");
    for (const wrap of [browse, cart]) {
      await page.$eval(wrap + body, el => { el.scrollTop = el.scrollHeight; });
      await page.waitForSelector(wrap + ".can-up:not(.can-down) > .k-thumb");
    }

    await page.click('.mc-chip[data-cat="economy"]');
    await page.waitForSelector(browse + ".is-fits .mc-gend");
    t.ok(await page.isHidden(browse + " > .k-thumb"), "短分类隐藏细条");
    await page.click('.mc-chip[data-cat=""]');
    await page.waitForSelector(browse + ".can-down:not(.can-up) .mc-card[data-pid='plug20']");
    await page.fill(".mc-findin input", "luckperms");
    await page.waitForSelector(browse + ".is-fits .mc-card[data-pid='luckperms']");
    await page.click(".mc-clr");
    await page.waitForSelector(cart + ".is-fits .mc-cempty");
    t.ok(await page.isHidden(cart + " > .k-thumb"), "清空后隐藏待装清单细条");
  },

  "草稿模式：分类筛选、外链不误选、加清单与自动前置、需客户端提示与清空": async t => {
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });

    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280x800 下不应出现竖向滚动条");

    // 等待热门模组卡片加载完成
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card:not(.is-skel)").length >= 10), "应加载热门模组卡片");

    // 「全部」里仅属于前置库的 cloth-config 隐藏，切到「前置库」后出现
    const hasLibInAll = await page.evaluate(() => !!document.querySelector('.mc-card[data-pid="cloth-config"]'));
    t.eq(hasLibInAll, false, "全部视图应隐藏纯前置库");
    await page.click('.mc-chip[data-cat="library"]');
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-card[data-pid="cloth-config"]')), "切到前置库分类后应显示 Cloth Config");

    // 切回全部，点 Create 的外链图标只调宿主打开网址，不把 Create 加进清单
    await page.click('.mc-chip[data-cat=""]');
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-card[data-pid="create"]')), "切回全部应显示 Create");
    await page.click('.mc-card[data-pid="create"] .mc-ext');
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("modrinth.com/mod/create"))), "点击外链图标应打开 Modrinth 项目页");
    t.eq(await page.evaluate(() => window.MC.cart.getSummary().count), 0, "点外链不应把卡片加进清单");

    // 点 Create 卡片：加入清单、自动拉前置、显示「其中 1 项需客户端同步安装」
    await page.click('.mc-card[data-pid="create"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll('.mc-crow[data-rk="mr:create"]').length === 1), "点击卡片应加入待装清单");
    await t.until(() => page.evaluate(() => document.querySelector(".mc-cnote").textContent.includes("需客户端同步安装")), "应提示需客户端同步安装数量");

    // 搜索关键词并验证过滤
    await page.fill(".mc-findin input", "jei");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card[data-pid]").length === 1 && !!document.querySelector('.mc-card[data-pid="jei"]')), "搜索 jei 应只剩 JEI");
    t.ok(await page.evaluate(() => document.querySelector('.mc-card[data-pid="jei"] .mc-meta').textContent.includes("仅服务端")), "optional 的模组应标「仅服务端」");

    // 点「清空」
    await page.click(".mc-clr");
    await t.until(() => page.evaluate(() => window.MC.cart.getSummary().count === 0 && document.querySelectorAll(".mc-crow:not(.is-out)").length === 0), "点清空后清单应归零");
  },

  "实例模式与工具箱模式：已安装标记、需客户端插件、全部安装、工具箱仅客户端模组及出错重试（浅色主题）": async t => {
    const instQ = encodeURIComponent("生存服 · 朋友");
    const page = await openHarness(t, { theme: "light", query: `?mode=instance&core=paper&mc=1.21.4&inst=${instQ}&installed=essentialsx` });
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-card[data-pid="essentialsx"]')), "实例模式应加载插件列表");

    // EssentialsX 已安装，应显示「已安装」且点击不加入清单
    t.ok(await page.evaluate(() => document.querySelector('.mc-card[data-pid="essentialsx"]').classList.contains("is-done")), "已安装的插件应标为 is-done");
    t.ok(await page.evaluate(() => document.querySelector('.mc-card[data-pid="plug05"] .mc-meta').textContent.includes("需客户端")), "client_side=required 的插件应标「需客户端」");

    // 清单空时「全部安装」置为 aria-disabled，加入 LuckPerms 后可点击
    t.eq(await page.getAttribute(".mc-install-btn", "aria-disabled"), "true", "空清单时全部安装应处于拦停态");
    await page.click('.mc-card[data-pid="luckperms"]');
    await t.until(() => page.evaluate(() => document.querySelector(".mc-install-btn").textContent.includes("1")), "加入一项后按钮应显示全部安装 · 1");
    await page.click(".mc-install-btn");
    t.eq(await page.evaluate(() => window.__installedClicks), 1, "点击全部安装应触发 onInstall");

    // 工具箱模式（cart=toolbox）：能看到仅客户端的 Sodium 且标注「仅客户端」
    const tbPage = await openHarness(t, { theme: "dark", query: "?mode=toolbox&core=fabric&mc=1.21.4" });
    await t.until(() => tbPage.evaluate(() => !!document.querySelector('.mc-card[data-pid="sodium"]')), "工具箱模式应包含仅客户端模组 Sodium");
    t.ok(await tbPage.evaluate(() => document.querySelector('.mc-card[data-pid="sodium"] .mc-meta').textContent.includes("仅客户端")), "Sodium 应标注「仅客户端」");

    // 搜索出错态与重试恢复（刻意模拟 502，确认只产生预期的 502 资源控制台日志，无其他脚本异常）
    t.allowErrors = true;
    await t.state({ modCart: { searchFail: "模拟 Modrinth 超时" } });
    await tbPage.fill(".mc-findin input", "failtest");
    await t.until(() => tbPage.evaluate(() => !!document.querySelector(".k-state")), "搜索失败时应展示错误三态");
    await t.state({ modCart: { searchFail: "" } });
    await tbPage.click(".k-state .k-btn");
    // 重试以后 failtest 照样搜不到：报错（带「重试」的那一种）没了，换成后端说明「搜不到」的空状态
    await t.until(() => tbPage.evaluate(() => !document.querySelector(".k-state .k-btn") && (document.querySelector(".mc-grid-msg .k-state-t1")?.textContent || "").includes("搜不到")), "点击重试后应恢复正常");
    t.ok(t.errors.every(e => e.includes("502")), "不应出现 502 以外的页面报错：" + t.errors.join("; "));
  },

  "复审回归：过滤后分页按页步进、连点防重与副标题不回退许可证/Modrinth": async t => {
    const offsets = [];
    let addCalls = 0;
    const page = await t.open("#/", {
      path: "/parts-mod-cart.html",
      query: "?mode=draft&core=fabric&mc=1.21.4",
      setup: async ctx => {
        await ctx.route("**/parts-mod-cart.html*", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
        await ctx.route("**/api/modcart/search*", async route => {
          const url = new URL(route.request().url());
          const off = Number(url.searchParams.get("offset") || 0);
          offsets.push(off);
          // 模拟服务端滤掉客户端模组后首页只剩 16 条，但 total=40
          const count = off === 0 ? 16 : 4;
          const hits = Array.from({ length: count }, (_, idx) => ({
            project_id: `mod-${off + idx}`,
            slug: `mod-${off + idx}`,
            title: `Mod ${off + idx}`,
            description: "Test description",
            downloads: 1000 - idx,
            categories: ["utility"],
            project_type: "mod",
            client_side: "optional",
            server_side: "required",
            license: "MIT",
          }));
          return route.fulfill({
            status: 200,
            contentType: "application/json; charset=utf-8",
            body: JSON.stringify({ ok: true, data: { hits, total: 40, offset: off, more: off + 20 < 40 } }),
          });
        });
        await ctx.route("**/api/modcart", async route => {
          if (route.request().method() !== "POST" || new URL(route.request().url()).pathname !== "/api/modcart") return route.continue();
          addCalls++;
          await new Promise(r => setTimeout(r, 120));
          return route.fulfill({
            status: 200,
            contentType: "application/json; charset=utf-8",
            body: JSON.stringify({
              ok: true,
              data: {
                count: 1,
                total: 1,
                items: [{
                  projectId: "mod-0",
                  name: "Mod 0",
                  license: "MIT",
                  clientSide: "optional",
                  serverSide: "required",
                }],
                local: [],
              },
            }),
          });
        });
      },
    });
    await page.waitForFunction(() => !!window.MC);
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card[data-pid]").length >= 16), "首页应渲染 16 张过滤后的卡片");

    // 1. 滚到底部加载下一页：即使首页不足 20 条，下一页 offset 也应推进到 20（而非 16）
    // 首屏的卡片还在淡进来时算「正在加载」，这一下滚到底不会取；滚回去一截再滚下来，直到取到
    await t.until(async () => {
      if (offsets.includes(20)) return true;
      await page.evaluate(async () => {
        const sc = document.querySelector(".mc-lwrap");
        sc.scrollTop = 0;
        await new Promise(r => setTimeout(r, 60));
        sc.scrollTop = sc.scrollHeight;
        await new Promise(r => setTimeout(r, 60));
      });
      return offsets.includes(20);
    }, () => "过滤后下一页应按页大小请求 offset=20，实际：" + JSON.stringify(offsets));

    // 2. 连点两次同一卡片只发一次 POST /api/modcart/items，且清单行副标题不显示 MIT 或 Modrinth
    await page.evaluate(() => {
      const el = document.querySelector('.mc-card[data-pid="mod-0"]');
      el.click();
      el.click();
    });
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-crow[data-rk="mr:mod-0"]')), "应加入待装清单");
    t.eq(addCalls, 1, "连续双击卡片应防重只发 1 次加入请求");
    const whyText = (await page.textContent('.mc-crow[data-rk="mr:mod-0"] .mc-crow-why')).trim();
    t.ok(!whyText.includes("MIT") && !whyText.includes("Modrinth"), "副标题不应回退为许可证名或 Modrinth，实际：" + whyText);
  },

  "二次复审补强：删行报错回滚、无 hitMeta 重挂不回退许可证名与删除/清空并发防重": async t => {
    t.allowErrors = true;

    // 1. 无 hitMeta 缓存重挂（预置草稿清单项未出现在搜索命中中）不应回退显示许可证名或 Modrinth
    await t.state({
      modCart: {
        draft: [{ projectId: "preseeded-only", slug: "preseeded-only", title: "Preseeded Only", kind: "mod", license: "GPL-3.0" }],
      },
    });
    const rePage = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await rePage.waitForSelector('.mc-crow[data-rk="mr:preseeded-only"]');
    const preWhy = (await rePage.textContent('.mc-crow[data-rk="mr:preseeded-only"] .mc-crow-why')).trim();
    t.ok(!preWhy.includes("GPL-3.0") && !preWhy.includes("Modrinth"), "无 hitMeta 缓存重挂时副标题不应回退为许可证名或 Modrinth，实际：" + preWhy);

    // 2. 删行报错回滚：removeProject 与 removeLocal 失败时恢复右侧列表行、计数与左侧 .is-in
    await t.state({ modCart: { reset: true } });
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await page.waitForSelector('.mc-card[data-pid="jei"]');
    await page.click('.mc-card[data-pid="jei"]');
    await page.waitForSelector('.mc-crow[data-rk="mr:jei"]');
    await page.setInputFiles('.mc-cart input[type="file"]', {
      name: "demo-fabric.jar",
      mimeType: "application/java-archive",
      buffer: Buffer.from("PK\x03\x04demo"),
    });
    await page.waitForSelector('.mc-crow[data-rk^="loc:"]');

    const failRemoveRoute = route => route.fulfill({
      status: 500,
      contentType: "application/json; charset=utf-8",
      body: JSON.stringify({ ok: false, error: "模拟移除项目失败" }),
    });
    await page.route("**/api/modcart/remove", failRemoveRoute);
    await page.click('.mc-crow[data-rk="mr:jei"] .mc-unpick');
    await page.waitForSelector(".k-toast.is-err");
    await page.waitForSelector('.mc-crow[data-rk="mr:jei"]:not(.is-out)');
    t.eq(await page.evaluate(() => window.MC.cart.getSummary().count), 1, "移除项目接口报错后应回滚保留草稿项计数");
    t.ok(await page.$eval('.mc-card[data-pid="jei"]', el => el.classList.contains("is-in")), "移除项目报错回滚后左侧卡片应保持 .is-in");
    await page.unroute("**/api/modcart/remove", failRemoveRoute);

    const failLocalRemoveRoute = route => route.fulfill({
      status: 500,
      contentType: "application/json; charset=utf-8",
      body: JSON.stringify({ ok: false, error: "模拟移除本地文件失败" }),
    });
    await page.route("**/api/modcart/local/remove", failLocalRemoveRoute);
    await page.click('.mc-crow[data-rk^="loc:"] .mc-unpick');
    await page.waitForSelector('.mc-crow[data-rk^="loc:"]:not(.is-out)');
    t.eq(await page.evaluate(() => window.MC.cart.getSummary().localCount), 1, "移除本地文件接口报错后应回滚保留本地文件项");
    await page.unroute("**/api/modcart/local/remove", failLocalRemoveRoute);

    // 3. 删除与清空并发防重
    let removeCalls = 0;
    let releaseRemove = null;
    const holdRemove = async route => {
      removeCalls++;
      await new Promise(r => { releaseRemove = r; });
      await route.continue();
    };
    await page.route("**/api/modcart/remove", holdRemove);
    await page.evaluate(() => {
      const btn = document.querySelector('.mc-crow[data-rk="mr:jei"] .mc-unpick');
      btn.click();
      btn.click();
    });
    await t.until(() => !!releaseRemove, "应发出一次移除请求");
    releaseRemove();
    await page.waitForFunction(() => !document.querySelector('.mc-crow[data-rk="mr:jei"]'));
    t.eq(removeCalls, 1, "同一行连续双击移除应防重只发 1 次请求");
    await page.unroute("**/api/modcart/remove", holdRemove);

    let clearCalls = 0;
    let addDuringClear = 0;
    let releaseClear = null;
    const holdClear = async route => {
      clearCalls++;
      await new Promise(r => { releaseClear = r; });
      await route.continue();
    };
    const watchAdd = async route => {
      if (route.request().method() === "POST" && new URL(route.request().url()).pathname === "/api/modcart") {
        addDuringClear++;
      }
      await route.continue();
    };
    await page.route("**/api/modcart/clear", holdClear);
    await page.route("**/api/modcart", watchAdd);
    await page.evaluate(() => {
      const clr = document.querySelector(".mc-clr");
      clr.click();
      clr.click();
      document.querySelector('.mc-card[data-pid="jei"]')?.click();
    });
    await t.until(() => !!releaseClear, "应发出一次清空请求");
    releaseClear();
    await page.waitForFunction(() => window.MC.cart.getSummary().total === 0);
    t.eq(clearCalls, 1, "连续双击清空应防重只发 1 次清空请求");
    t.eq(addDuringClear, 0, "清空在途期间点击卡片不得并发发出加入请求");

    const unexpected = t.errors.filter(e => !String(e).includes("500 (Internal Server Error)"));
    t.eq(unexpected, [], "除预期的 500 响应日志外不应有其他页面报错");
  },

  "换分类、换关键词：过了 150 毫秒没回来，旧列表变淡、点不了，换上新的那一下不闪亮；回来得快的不变淡": async t => {
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card:not(.is-skel)").length >= 10), "应加载热门模组卡片");
    await page.waitForTimeout(700); // 第一次的淡入先过去
    let ms = 1000, adds = 0;
    await page.route("**/api/modcart/search*", async r => { await new Promise(ok => setTimeout(ok, ms)); await r.continue().catch(() => { /* 页面已经走开 */ }); });
    page.on("request", r => { if (r.method() === "POST") adds++; });
    // 从点下去起逐帧记：换没换成新的、最前面那张卡看上去有多不透明（自己和外面各层相乘）、外层有没有变淡
    const watch = cat => page.evaluate(c => new Promise(done => {
      const first = () => document.querySelector(".mc-grid > *"), was = first(), seen = [], t0 = performance.now();
      document.querySelector(`.mc-chip[data-cat="${c}"]`).click();
      const look = () => {
        let op = 1;
        for (let el = first(); el && el !== document.body; el = el.parentElement) op *= Number(getComputedStyle(el).opacity);
        seen.push({ at: Math.round(performance.now() - t0), old: first() === was, op: Math.round(op * 100) / 100, stale: !!document.querySelector(".mc-lwrap.is-stale") });
        const swapped = seen.find(x => !x.old);
        if (swapped && seen.at(-1).at > swapped.at + 500) done(seen); else requestAnimationFrame(look);
      };
      look();
    }), cat);

    // 换关键词
    await page.fill(".mc-findin input", "hot");
    await page.waitForSelector(".mc-lwrap.is-stale");
    await page.waitForSelector(".mc-lwrap:not(.is-stale) .mc-card[data-pid]");
    await page.fill(".mc-findin input", "");
    await page.waitForSelector(".mc-lwrap.is-stale");
    await page.waitForSelector(".mc-lwrap:not(.is-stale) .mc-card[data-pid]");
    await page.waitForTimeout(500);

    // 换分类
    const run = watch("optimization");
    await page.waitForTimeout(600);
    t.eq(await page.evaluate(() => document.querySelector(".mc-grid").inert), true, "变淡以后点不了");
    const plus = await page.locator(".mc-card[data-pid]:not(.is-done) .mc-add").first().boundingBox();
    await page.mouse.click(plus.x + plus.width / 2, plus.y + plus.height / 2);
    const slow = await run;
    t.ok(slow.filter(x => x.at < 140).every(x => x.op === 1 && !x.stale), "刚点下去不变");
    const waiting = slow.filter(x => x.old && x.at > 450);
    t.ok(waiting.length > 5 && waiting.some(x => x.op === 0.45), "没回来时变淡");
    t.ok(waiting.every(x => x.op <= 0.46), "一直淡到换走为止，中途不闪亮：最亮 " + Math.max(...waiting.map(x => x.op)));
    t.eq([slow.at(-1).op, slow.at(-1).stale, await page.evaluate(() => document.querySelector(".mc-grid").inert)], [1, false, false], "新的换上以后照常");
    t.eq(adds, 0, "变淡的时候点加号不算数");

    // 回来得快的一帧都不变淡。机器忙时这一次可能赶不上，换个分类再量
    ms = 0;
    let quick = 0;
    for (const cat of ["utility", "management", "worldgen", "technology", "magic"]) {
      const seen = await watch(cat);
      const took = await page.evaluate(() => performance.getEntriesByType("resource").filter(e => e.name.includes("/api/modcart/search")).at(-1).duration);
      if (took > 100) continue;
      quick++;
      t.ok(!seen.some(x => x.stale), `${cat}：${Math.round(took)} 毫秒就回来了，不该变淡`);
      break;
    }
    t.eq(quick, 1, "量到了一次回来得快的");
  },

  "连着换分类：变淡一直留到最后一次的换上；上一次的正在换上时又点了别的，照样会变淡": async t => {
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card:not(.is-skel)").length >= 10), "应加载热门模组卡片");
    const wait = { optimization: 700, utility: 900, management: 200, worldgen: 900 }, got = {};
    await page.route("**/api/modcart/search*", async r => {
      const cat = new URL(r.request().url()).searchParams.get("category") || "";
      await new Promise(ok => setTimeout(ok, wait[cat] || 0));
      const res = await r.fetch();
      got[cat] = (await res.json()).data.hits.map(x => x.project_id);
      await r.fulfill({ response: res }).catch(() => { /* 页面已经走开 */ });
    });
    const chip = c => page.click(`.mc-chip[data-cat="${c}"]`), stale = () => page.locator(".mc-lwrap.is-stale").count();
    const shows = c => page.evaluate(ids => { const now = [...document.querySelectorAll(".mc-card[data-pid]")].map(e => e.dataset.pid); return now.length > 0 && now.every(x => ids.includes(x)); }, got[c]);

    await chip("optimization");
    await page.waitForSelector(".mc-lwrap.is-stale");
    await chip("utility");
    for (let i = 0; i < 6; i++) { t.eq(await stale(), 1, "前一次的回来了也不变回去"); await page.waitForTimeout(120); }
    await page.waitForSelector(".mc-lwrap:not(.is-stale) .mc-card[data-pid]");
    t.ok(await shows("utility"), "换上的是最后点的那一类");

    // 「管理」的正在换上（旧的在淡出）时点「世界生成」
    await page.waitForTimeout(500);
    await page.evaluate(() => new Promise(done => {
      document.querySelector('.mc-chip[data-cat="management"]').click();
      const look = () => {
        if (Number(getComputedStyle(document.querySelector(".mc-grid")).opacity) === 1) return requestAnimationFrame(look);
        document.querySelector('.mc-chip[data-cat="worldgen"]').click();
        done();
      };
      look();
    }));
    await page.waitForTimeout(450);
    t.eq([await stale(), await shows("management")], [1, true], "换上「管理」以后，等「世界生成」时照样变淡");
    await page.waitForSelector(".mc-lwrap:not(.is-stale) .mc-card[data-pid]");
    t.ok(await shows("worldgen"), "最后换成「世界生成」的");
  },

  "换分类没取到：报错是清楚的、点得了；重试先出骨架": async t => {
    t.allowErrors = true;
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card:not(.is-skel)").length >= 10), "应加载热门模组卡片");
    Object.assign(t.mock.state.modcart, { searchFail: "Modrinth 这边挂了", searchDelay: 500 });
    await page.click('.mc-chip[data-cat="optimization"]');
    await page.waitForSelector(".mc-lwrap.is-stale");
    await page.waitForSelector(".mc-grid-msg .k-state");
    t.eq(await page.evaluate(() => [document.querySelectorAll(".mc-lwrap.is-stale").length, document.querySelector(".mc-grid").inert]), [0, false], "报错不变淡、点得了");
    t.mock.state.modcart.searchFail = "";
    await page.click(".mc-grid-msg .k-state-acts > :first-child");
    await page.waitForSelector(".mc-card.is-skel");
    t.eq(await page.locator(".mc-lwrap.is-stale").count(), 0, "骨架不变淡");
    await page.waitForSelector(".mc-card[data-pid]");
  },

  "搜索认模组 ID，只在客户端用、搜不到、缺前置没有同名的都说明原因（#46）": async t => {
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card:not(.is-skel)").length >= 10), "应加载热门模组卡片");
    const firstCard = () => page.evaluate(() => document.querySelector(".mc-grid .mc-card[data-pid]")?.dataset.pid || "");

    // 模组 ID 带下划线：对上的 Cloth Config API 排第一个，不多说一句
    await page.fill(".mc-findin input", "cloth_config");
    await t.until(async () => (await firstCard()) === "cloth-config", "搜 cloth_config 应把 Cloth Config API 排第一个");
    t.eq(await page.evaluate(() => !!document.querySelector(".mc-gnote")), false, "能装的不出说明");
    // 连写的模组 ID（architectury → architectury-api）
    await page.fill(".mc-findin input", "architectury");
    await t.until(async () => (await firstCard()) === "architectury", "搜 architectury 应把 Architectury API 排第一个");

    // 只在客户端用的 Sodium：服务器上不列，空状态里说为什么，「在 Modrinth 查看」打开项目页
    await page.fill(".mc-findin input", "sodium");
    await t.until(() => page.evaluate(() => (document.querySelector(".mc-grid-msg .k-state-t1")?.textContent || "") === "「Sodium」只在客户端用，服务器上不用装。"), "搜 sodium 应说明只在客户端用");
    t.ok((await page.textContent(".mc-grid-msg .k-state-t2")).includes("停用那个模组"), "给下一步");
    await page.click(".mc-grid-msg .k-link");
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("modrinth.com/mod/sodium"))), "「在 Modrinth 查看」打开项目页");

    // Modrinth 上没有的：说搜不到，下一步去别的网站下载、拖进待装清单
    await page.fill(".mc-findin input", "ProtocolLib");
    await t.until(() => page.evaluate(() => (document.querySelector(".mc-grid-msg .k-state-t1")?.textContent || "") === "Modrinth 上搜不到「ProtocolLib」。"), "搜不到时说明");
    t.ok((await page.textContent(".mc-grid-msg .k-state-t2")).includes("拖进待装清单"), "给下一步");
    t.eq(await page.evaluate(() => !!document.querySelector(".mc-grid-msg .k-link")), false, "没认出项目时不给项目页");

    // 从「缺前置」点过来（dep）：搜到的都不同名，结果上面一行说明 Modrinth 上没有它，结果照常列
    await page.evaluate(() => window.MC.cart.searchFor("Hot", { dep: true }));
    await t.until(() => page.evaluate(() => (document.querySelector(".mc-grid .mc-gnote")?.textContent || "").includes("Modrinth 上没有叫「Hot」的模组。")), "缺前置没有同名的要说明");
    t.ok(await page.evaluate(() => document.querySelector(".mc-grid > :first-child").classList.contains("mc-gnote") && document.querySelectorAll(".mc-grid .mc-card[data-pid]").length > 0), "说明在最上面，结果照常列");
    t.eq(t.mock.state.modcart.searches.at(-1).dep, true, "请求带上 dep");
    // 自己改搜索词以后不算缺前置了
    await page.fill(".mc-findin input", "Hot");
    await t.until(() => page.evaluate(() => !document.querySelector(".mc-gnote") && document.querySelectorAll(".mc-card[data-pid]").length > 0), "自己搜的不再说明");
    t.ok(!t.mock.state.modcart.searches.at(-1).dep, "自己搜的不带 dep");
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280x800 下不应出现竖向滚动条");
  },

  "待装清单的上限写在标题的悬停里，数字用后端给的（#44）": async t => {
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await t.until(() => page.evaluate(() => (document.querySelector(".mc-cart .mc-title")?.dataset.tip || "") !== ""), "清单读回来以后标题带悬停");
    t.eq(await page.evaluate(() => document.querySelector(".mc-cart .mc-title").dataset.tip), "最多 200 项（Modrinth 上挑的和从电脑添加的合计）", "悬停写明上限和算法");
    await page.hover(".mc-cart .mc-title");
    await t.until(() => page.evaluate(() => (document.querySelector("#tips")?.textContent || "").includes("最多 200 项")), "悬停能看到");
  },

  "待装清单只剩一个位置：一次加入两项提示位置不足，最后一项仍能加入": async t => {
    const draft = Array.from({ length: 199 }, (_, i) => ({ projectId: `item${i}` }));
    await t.state({ modCart: { reset: true, draft } });
    const add = ids => fetch(t.url("/api/modcart"), {
      method: "POST", headers: { "Content-Type": "application/json", "X-Token": "mock" },
      body: JSON.stringify({ projectIds: ids }),
    }).then(r => r.json());
    const over = await add(["jei", "create"]);
    t.eq(over.ok, false, "两项一起加不下");
    t.ok(over.hint.includes("待装清单剩余位置不足"), "不能误报已满");
    t.eq(t.mock.state.modcart.draft.length, 199, "不部分加入");
    t.ok((await add(["jei"])).ok, "最后一个位置仍可用");
    t.ok((await add(["create"])).hint.includes("待装清单已满"), "真正满了照旧说明");
  },

  "所选版本没有文件的项目只占一行、写明原因并能移除，和缺前置分开计数；重新核对后能装的恢复原样（#278）": async t => {
    const mod = (projectId, title) => ({ projectId, slug: projectId, title, kind: "mod", pickedCore: "fabric", pickedMc: "1.20.4" });
    await t.state({ modCart: { reset: true, draft: [mod("jei", "JEI"), mod("create", "Create")], mcOnly: { create: ["1.20.4"], architectury: ["1.20.4"] } } });
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    const look = () => page.evaluate(() => ({
      rows: [...document.querySelectorAll(".mc-crow:not(.is-out)")].map(r => [r.dataset.rk, r.querySelector(".mc-ftag")?.textContent || ""]),
      count: document.querySelector(".mc-cnt").textContent,
      note: document.querySelector(".mc-cnote").textContent,
    }));
    const why = '.mc-crow[data-rk="mr:create"] .mc-crow-why';
    await page.waitForSelector('.mc-crow[data-rk="unr:architectury"]');
    t.eq(await look(), {
      rows: [["mr:jei", ""], ["mr:create", "无可用版本"], ["unr:architectury", "未找到"]],
      count: " · 2",
      note: "可安装 1 项，1 项无可用版本；1 项前置未找到，安装时将跳过",
    }, "手选的在原行标出，不另列一行，也不算进前置");
    t.eq(await page.$eval(why, el => [el.textContent, el.dataset.tip, el.classList.contains("is-warn")]),
      ["没有 fabric 1.21.4 能用的版本", "没有 fabric 1.21.4 能用的版本", true], "原行写明原因，悬停看得到全文");

    // 有了合适的文件以后重新核对：同一行去掉标记和原因
    await t.state({ modCart: { mcOnly: {} } });
    await page.evaluate(() => window.MC.cart.reload());
    await page.waitForSelector('.mc-crow[data-rk="dep:architectury"]');
    t.eq((await look()).rows, [["mr:jei", ""], ["mr:create", ""], ["dep:architectury", "前置"]], "标记去掉，前置补上");
    t.eq(await page.$eval(why, el => [el.textContent.includes("能用的版本"), el.dataset.tip || "", el.classList.contains("is-warn")]), [false, "", false], "原因和悬停一起去掉");

    // 没有合适文件的照样能移除
    await t.state({ modCart: { mcOnly: { create: ["1.20.4"], architectury: ["1.20.4"] } } });
    await page.evaluate(() => window.MC.cart.reload());
    await page.waitForSelector('.mc-crow[data-rk="mr:create"] .mc-ftag-warn');
    await t.state({ modCart: { depsDelay: 800 } }); // 移除以后还没重新核对时，也不能把它改说成缺前置
    const left = { rows: [["mr:jei", ""], ["unr:architectury", "未找到"]], count: " · 1", note: "1 项前置未找到，安装时将跳过" };
    const checks = t.mock.state.modcart.depsQueries;
    await page.hover('.mc-crow[data-rk="mr:create"]');
    await page.click('.mc-crow[data-rk="mr:create"] .mc-unpick');
    await t.until(async () => (await look()).count === " · 1", "清单里移除了");
    t.eq(await look(), left, "移除以后只剩缺前置的说明");
    await t.until(() => t.mock.state.modcart.depsQueries > checks, "移除以后重新核对");
    await page.waitForTimeout(1000);
    t.eq(await look(), left, "重新核对以后不变");
  },

  "没有可用版本的项目：「全部安装」只计能装的，工具箱的说明都写导出时跳过、不说安装（#278）": async t => {
    const SURV = "生存服 · 朋友";
    const item = (projectId, title, kind) => ({ projectId, slug: projectId, title, kind });
    await t.state({ modCart: { reset: true, mcOnly: { vault: ["1.20.4"], create: ["1.20.4"], architectury: ["1.20.4"] }, insts: {
      [SURV]: [item("luckperms", "LuckPerms", "plugin"), item("vault", "Vault", "plugin")],
      "<toolbox>": [item("create", "Create", "mod")],
    } } });
    const page = await openHarness(t, { query: `?mode=instance&core=paper&mc=1.21.4&inst=${encodeURIComponent(SURV)}` });
    const text = (p, sel) => p.textContent(sel);
    await page.waitForSelector('.mc-crow[data-rk="mr:vault"] .mc-ftag-warn');
    t.eq([await text(page, ".mc-install-btn"), await text(page, ".mc-cnote")], ["全部安装 · 1", "可安装 1 项，1 项无可用版本"], "按钮和说明的数字一致");
    t.eq(await page.evaluate(() => [window.MC.cart.getSummary().total, window.MC.cart.getSummary().installable]), [2, 1], "摘要里两个数分开给");

    const box = await openHarness(t, { query: "?mode=toolbox&core=fabric&mc=1.21.4" });
    await box.waitForSelector('.mc-crow[data-rk="mr:create"] .mc-ftag-warn');
    t.eq(await text(box, ".mc-cnote"), "1 项无可用版本，导出时将跳过", "工具箱是导出，不说安装");
    for (const [what, list, want] of [
      ["两样都有", [item("create", "Create", "mod"), item("jei", "JEI", "mod")], "1 项无可用版本、1 项前置未找到，导出时将跳过"],
      ["只缺前置", [item("jei", "JEI", "mod")], "1 项前置未找到，导出时将跳过"],
    ]) {
      await t.state({ modCart: { insts: { "<toolbox>": list } } });
      await box.evaluate(() => window.MC.cart.reload());
      await t.until(async () => (await text(box, ".mc-cnote")) === want, async () => `${what}：应写「${want}」，现在是「${await text(box, ".mc-cnote")}」`);
    }
  },

  "从电脑一次拖进很多个、清单满了：剩下的不再上传，只出一条说明（#45）": async t => {
    const at = new Date().toISOString();
    const draft = Array.from({ length: 199 }, (_, i) => ({ projectId: `full${i}`, slug: `full-${i}`, title: `Full ${i}`, icon: "", kind: "mod", license: "MIT", addedAt: at }));
    await t.state({ modCart: { reset: true, draft } });
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await t.until(() => page.evaluate(() => document.querySelector(".mc-cart .mc-cnt").textContent.includes("199")), "清单里先有 199 项");
    const jar = name => ({ name, mimeType: "application/java-archive", buffer: Buffer.from("PK" + name) });
    await page.locator(".mc-cart input[type=file]").setInputFiles([jar("a-1.0.jar"), jar("b-1.0.jar"), jar("c-1.0.jar")]);
    await t.until(() => page.evaluate(() => (document.querySelector("#toasts")?.textContent || "").includes("待装清单已满，还有 2 个文件没有添加")), "满了以后合成一条说明");
    t.ok((await page.textContent("#toasts")).includes("最多放 200 项"), "说明里写上限");
    t.ok((await page.textContent("#toasts")).includes("先安装这一批，装完清单会空出来"), "说明里给下一步");
    t.eq(t.mock.state.modcart.localDraft.map(x => x.fileName), ["a-1.0.jar"], "只传了放得下的那一个");
    t.ok(!(await page.textContent("#toasts")).includes("添加本地文件「b-1.0.jar」失败"), "不一个个报失败");
  },

  "键盘：焦点在卡片的外链上按回车只打开介绍，不加进清单；清单空着时「清空」不能聚焦": async t => {
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-card[data-pid="create"] .mc-ext')), "应显示 Create 卡片和它的外链");

    // 清单空着：「清空」是透明的，Tab 也不该停上去
    t.eq(await page.evaluate(() => { const b = document.querySelector(".mc-clr"); b.focus(); return [b.inert, document.activeElement === b]; }), [true, false],
      "清单空着时「清空」不该能聚焦");

    await page.focus('.mc-card[data-pid="create"] .mc-ext');
    await page.keyboard.press("Enter");
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("modrinth.com/mod/create"))), "外链上按回车应打开 Modrinth 项目页");
    await page.evaluate(() => window.MC.cart.settled()); // 要是误加进了清单，等那次请求落定再看，免得读到还没变的旧数
    t.eq(await page.evaluate(() => [window.MC.cart.getSummary().count, document.querySelector('.mc-card[data-pid="create"]').classList.contains("is-in")]), [0, false],
      "外链上按回车不该把卡片加进清单");

    // 焦点在卡片自己身上，回车照常加进清单；有东西以后「清空」能聚焦
    await page.focus('.mc-card[data-pid="create"]');
    await page.keyboard.press("Enter");
    await t.until(() => page.evaluate(() => document.querySelectorAll('.mc-crow[data-rk="mr:create"]').length === 1), "卡片上按回车应加进待装清单");
    t.eq(await page.evaluate(() => { const b = document.querySelector(".mc-clr"); b.focus(); return [b.inert, document.activeElement === b]; }), [false, true],
      "清单有东西以后「清空」能聚焦");
  },
};
