// 「设置 → AI → 外部 AI 工具」（js/pages/settings/ai-tools.js）的版面。连接、令牌、待确认这些流程在 settings-ai-about.test.js。
"use strict";

module.exports = {
  "工具页右栏：有待确认时两段之间一道线；没有待确认时不多一道线，两栏的标题在一条线上": async t => {
    const look = page => page.evaluate(() => {
      const mid = el => { const r = el.getBoundingClientRect(); return r.top + r.height / 2; };
      const log = document.querySelector(".sat-sec-log");
      return { line: getComputedStyle(log).borderTopWidth, off: Math.round(mid(log.querySelector(".sat-sh")) - mid(document.querySelector(".sat-h"))) };
    });
    await t.state({ mcp: { reset: true, enabled: true } });
    let page = await t.open("#/settings/ai/tools");
    await page.waitForSelector(".sat-tr");
    t.eq(await page.locator(".sat-pend button").count(), 0, "没有待确认");
    t.eq(await look(page), { line: "0px", off: 0 }, "「最近操作」上面没有线，和左栏的标题对齐");

    await t.state({ mcp: { reset: true, enabled: true, propose: [{ op: "instance.backup.create", title: "创建备份", actor: "Cherry Studio" }] } });
    page = await t.open("#/settings/ai/tools");
    await page.waitForSelector(".sat-pend button");
    t.eq((await look(page)).line, "1px", "两段之间一道线");
  },
};
