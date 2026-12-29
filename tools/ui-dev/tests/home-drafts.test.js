"use strict";

const { scenes, visit } = require("../scenes");
const { checkDraft } = require("./drafts");

module.exports = {
  "长名称最多两行，控制台与启停操作放不下时状态独占一行": async t => {
    const [scene] = scenes("^home/long$");
    await visit(t.browser, scene, { width: 320 }, async page => {
      const names = await page.locator(".hm-rc-nm.is-long,.hm-lc-nm.is-long").evaluateAll(els =>
        els.map(el => el.dataset.tip === el.textContent && el.clientHeight <= parseFloat(getComputedStyle(el).lineHeight) * 2 + 1));
      t.eq(names, [true, true], "大卡和小块均保留全文");
      const { issues, changed } = await checkDraft(page, scene, "ja");
      t.ok(changed >= 10, "确实试排了首页初稿");
      t.eq(issues, [], "日文操作完整可见");
      t.ok(await page.locator(".hm-acts.is-wrap").count() > 0, "按内容触发折行");
    });
    await visit(t.browser, scene, { width: 1280 }, async page => {
      const heights = await page.locator(".hm-lc").evaluateAll(els => els.map(e => e.offsetHeight));
      t.ok(new Set(heights).size === 1 && heights[0] > 188, "桌面大卡同排等高");
    });
  },

  "基准窗口排满两排长名称的小块：名称一行，全文在悬停提示，启动键不被底部胶囊盖住": async t => {
    const names = ["和同学们一起玩的生存服务器第二季", "模组", "快照", "小游戏服务器大厅", "机械动力 1.20.1 整合包", "Better MC Fabric 1.21", "空岛生存第二季服务器", "测试"];
    await t.state({ tunnels: [], instances: names.map((name, i) => ({
      name, core: "paper", kind: "game", mc: "1.21.4", port: 25565 + i, status: "stopped", onlineCount: 0, maxPlayers: 20,
      uptimeSec: 0, createdAt: "2026-05-01", lastStartedAt: new Date(Date.UTC(2026, 4, 9, 0, 60 - i)).toISOString(),
    })) });
    const page = await t.open("#/", { viewport: { width: 1280, height: 800 }, reducedMotion: "reduce" });
    await page.waitForSelector(".hm-rc");
    await page.evaluate(() => document.fonts.ready);
    await page.waitForTimeout(100);
    const r = await page.evaluate(() => {
      const dock = document.querySelector("#dock").getBoundingClientRect();
      return [...document.querySelectorAll(".hm-rc")].map(el => {
        const act = el.querySelector(".hm-rc-act"), box = act.getBoundingClientRect(), name = el.querySelector(".hm-rc-nm");
        const hit = document.elementFromPoint(box.x + box.width / 2, box.bottom - 2);
        return { name: name.textContent, height: el.offsetHeight, covered: Math.round(el.getBoundingClientRect().bottom - dock.top) > 0, act: act.contains(hit),
          tip: name.scrollWidth > name.clientWidth + 1 ? name.dataset.tip === name.textContent : !name.dataset.tip };
      });
    });
    t.eq(r.length, 5, "「其他」里排成两排");
    t.eq(r.filter(x => x.height !== 54 || x.covered || !x.act || !x.tip), [], "小块不加高、不压到胶囊");
    t.ok(await page.locator("a.hm-rc-nm[data-tip]").count() > 0, "确有放不下的名称");
  },
};
