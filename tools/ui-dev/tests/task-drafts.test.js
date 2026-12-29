"use strict";

const { scenes, visit } = require("../scenes");
const { checkDraft } = require("./drafts");

module.exports = {
  "任务步骤与长名称完整可读，收起名称时保留悬停全文": async t => {
    const [download] = scenes("^task/download$");
    await visit(t.browser, download, { width: 1280 }, async page => {
      const { changed, issues } = await checkDraft(page, download, "ja");
      t.ok(changed >= 6, "替换了安装步骤");
      t.eq(issues, [], "日文下载步骤");
      const step = page.locator(".tk-step.is-running");
      t.ok(await step.evaluate(el => el.offsetHeight > parseFloat(getComputedStyle(el).minHeight)), "下载步骤增高");
      t.eq(await page.locator(".tk-steps").evaluate(el => el.offsetWidth), 220, "步骤栏保留原宽度");
    });
    const [long] = scenes("^task/long$");
    await visit(t.browser, long, { width: 320 }, async page => {
      t.ok(await page.locator(".tk-cn").evaluate(el => el.clientHeight === parseFloat(getComputedStyle(el).lineHeight) * 2 &&
        el.dataset.tip === el.textContent), "最多两行，提示保留完整名称");
    });
  },
};
