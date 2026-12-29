"use strict";
const { visit, scenes } = require("../scenes");
const { leaks } = require("./pseudo");

module.exports = {
  "引导六语的协议、强调、外链与固定操作": async t => {
    for (const lang of ["en", "zh-CN", "ja", "ko", "de", "fr"]) {
      const [scene] = scenes("^welcome/first$");
      await visit(t.browser, scene, { lang, width: 320 }, async p => {
        const v = await p.evaluate(() => {
          const nav = document.querySelector(".wl-nav");
          const start = nav.getBoundingClientRect();
          const q = s => document.querySelector(s);
          const box = q(".wl-page");
          const visible = el => {
            const r = el.getBoundingClientRect();
            return r.top >= 0 && r.bottom <= innerHeight && r.x >= 0 && r.right <= innerWidth + 1;
          };
          const buttons = [q('[data-wl="quit"]'), q('[data-wl="next"]')];
          const reachable = buttons.every(visible);
          box.scrollTop = box.scrollHeight;
          return [document.documentElement.lang, reachable, start.y === nav.getBoundingClientRect().y,
            document.querySelectorAll(".wl-tx li").length, document.querySelectorAll(".wl-tx b").length,
            q(".wl-em").textContent.length > 0, q(".wl-tx i").lang, q(".wl-at a").href,
            q(".wl-tx").textContent.includes("NOT AN OFFICIAL MINECRAFT PRODUCT."),
            q(".wl-tx").textContent.includes("GNU AGPL-3.0"), window.__mdLanguageTest.misses];
        });
        t.eq(v, [lang, true, true, 5, 9, true, "en", "https://aka.ms/MinecraftEULA", true, true, []], lang);
      });
    }
  },

  "引导伪语言覆盖协议、搬移和管理员确认": async t => {
    for (const scene of scenes("^welcome/(first|update|required|move-(temp|onedrive)|defender-(initial|cancelled|blocked))$")) {
      await visit(t.browser, scene, { lang: "pseudo" }, async p => {
        t.eq(await leaks(p, scene.root, scene.allow), [], scene.id);
      });
    }
  },

  "更新协议时也可直接拒绝，拒绝不保存设置": async t => {
    const [scene] = scenes("^welcome/update$");
    await visit(t.browser, scene, { lang: "fr", width: 360 }, async (p, c) => {
      t.eq(await p.locator(".wl-page").evaluate(el => el.scrollTop), 0, "仍在协议开头");
      const before = JSON.stringify(c.mock.state.config);
      await p.tap('[data-wl="quit"]');
      await p.waitForSelector(".k-page-state");
      t.eq(JSON.stringify(c.mock.state.config), before, "未保存设置");
    });
  },
};
