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
};
