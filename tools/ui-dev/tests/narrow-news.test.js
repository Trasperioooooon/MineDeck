// 资讯页的窄屏排法：列表在上、正文在下，都不限高，整页滚。桌面上的样子和行为在 news.test.js。
"use strict";
const { PHONES, SMALL, LANDSCAPE, TABLET, openNarrow, checkPage } = require("./narrow");

const open = async (t, o) => { const page = await openNarrow(t, "#/news", o); await page.waitForSelector(".nw-row.is-on"); return page; };
const wait = page => page.waitForTimeout(700);
const box = (page, sel) => page.$eval(sel, el => { const r = el.getBoundingClientRect(); return { l: r.left, t: r.top, r: r.right, b: r.bottom }; });

module.exports = {
  "窄屏·资讯：几种手机和竖着的平板上排得下，列表和正文都不限高": async t => {
    for (const viewport of [...PHONES, SMALL, LANDSCAPE, TABLET]) {
      const page = await open(t, { viewport });
      await wait(page);
      await checkPage(t, page, `资讯 ${viewport.width}×${viewport.height}`);
      const m = await page.evaluate(() => {
        const free = s => { const e = document.querySelector(s); return e.scrollHeight <= e.clientHeight + 1; };
        return [free(".nw-scroll"), free(".nw-text"), document.querySelector(".nw-cover").getBoundingClientRect().top > document.querySelector(".nw-left").getBoundingClientRect().bottom];
      });
      t.eq(m, [true, true, true], `${viewport.width} 宽：列表、正文都不在自己里面滚，正文在列表下面`);
    }
  },

  "窄屏·资讯：点一条滚到它的正文，几种条目都排得下；加入待装清单的菜单整块在屏幕里，结果另起一行": async t => {
    const page = await open(t);
    for (const [id, title] of [["luckperms", "LuckPerms"], ["vault", "Vault"], ["guide-aikar", "Paper 推荐的 JVM 启动参数"], ["chunky", "Chunky"]]) {
      await page.tap(`.nw-row[data-id="${id}"]`);
      await t.until(async () => (await page.textContent(".nw-title")) === title, "换成 " + title);
      // 正文长的封面到顶上，短的整块露出来（底下没东西了，滚不到顶）
      await t.until(async () => { const c = await box(page, ".nw-cover"), s = await box(page, ".nw-strip"), d = await box(page, "#dock"); return c.t >= 0 && (c.t <= 12 || s.b <= d.t); },
        async () => `滚到「${title}」的正文：封面在 ${(await box(page, ".nw-cover")).t}，底下一条到 ${(await box(page, ".nw-strip")).b}`);
      await wait(page);
      await checkPage(t, page, "资讯 " + title);
    }
    await page.tap(".nw-main");
    await t.until(() => page.$$eval(".k-menu-it", els => els.length > 0 && els.every(e => !e.hasAttribute("aria-busy"))), "核对完");
    const m = await box(page, ".k-menu");
    t.ok(m.l >= 0 && m.r <= 375 && m.t >= 0 && m.b <= 812, "菜单在屏幕里：" + JSON.stringify(m));
    await page.tap('.k-menu-it:has-text("生存服 · 朋友")');
    await page.waitForSelector(".nw-res");
    await wait(page);
    await checkPage(t, page, "资讯 已加入");
    t.ok((await box(page, ".nw-res")).t >= (await box(page, ".nw-main")).b, "结果在主键下面一行");
    await page.fill(".nw-left input", "没有这种东西");
    await page.waitForSelector(".nw-none");
    await wait(page);
    await checkPage(t, page, "资讯 搜不到");
    await page.fill(".nw-left input", "");
    await page.waitForSelector(".nw-row");
    await page.evaluate(() => { document.querySelector("#pages > .pg").scrollTop = 900; });
    await page.tap('#dock [data-dock="news"]');
    await t.until(() => page.evaluate(() => document.querySelector("#pages > .pg").scrollTop === 0), "再点亮着的「资讯」回到页顶");
  },

  "窄屏·资讯：第一次取、取不到时也排得下": async t => {
    const loading = await openNarrow(t, "#/news", { state: { news: { cached: false, fetching: true } } });
    await loading.waitForSelector(".nw-row.k-skel");
    await checkPage(t, loading, "资讯 正在获取");
    await t.state({ news: { fetching: false } });
    const failed = await openNarrow(t, "#/news", { state: { news: { cached: false, fail: "offline" } } });
    await failed.waitForSelector(".nw-panel.is-failed:not([hidden])");
    await checkPage(t, failed, "资讯 取不到");
  },
};
