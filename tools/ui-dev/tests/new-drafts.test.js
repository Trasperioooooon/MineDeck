"use strict";

const { scenes, visit, settle } = require("../scenes");
const { checkDraft } = require("./drafts");

module.exports = {
  "导入入口按内容增高，游戏模式纵排后键盘和选中框跟随选项": async t => {
    for (const scene of scenes("^new/(core|config)$")) {
      await visit(t.browser, scene, { width: 320 }, async page => {
        const { changed, issues } = await checkDraft(page, scene, "fr");
        t.ok(changed > 10, "试排新建页初稿");
        t.eq(issues, [], scene.name);
        if (scene.name === "core") {
          t.ok(await page.locator(".s3-alt-link").evaluateAll(els => els.some(el =>
            el.offsetHeight > parseFloat(getComputedStyle(el).minHeight))), "导入入口能显示多行");
          return;
        }
        const mode = page.locator('.k-seg:has([data-value="survival"])');
        await mode.locator(".is-on").focus();
        await page.keyboard.press("ArrowDown");
        await settle(page);
        const matches = await mode.evaluate(el => {
          const selected = el.querySelector(".is-on");
          const r = selected.getBoundingClientRect();
          const b = el.querySelector(".k-slide-hl").getBoundingClientRect();
          return el.classList.contains("is-vertical") && selected.dataset.value === "creative" &&
            ["left", "top", "height", "width"].every(k => Math.abs(r[k] - b[k]) <= 1);
        });
        t.ok(matches, "纵排选项和选中框对齐");
        await page.setViewportSize({ width: 768, height: 1024 });
        await settle(page);
        t.ok(!await mode.evaluate(el => el.classList.contains("is-vertical")), "放得下时恢复横排");
      });
    }
  },
};
