// 服务器详情页 · 世界与备份测试（阶段 4 第 8 步，B4-08 / B4-09 / B4-10、决策 A1 & A4）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;

module.exports = {
  "备份子页：决策 A1 还原文案无「仅替换存档」、手动备份拒「定时」、B4-08 另存为与退回下载、B4-09 删除": async t => {
    await t.state({
      stage4: { active: true, hasWindow: true, saveAsPath: "D:\\Exports\\paper-bk.zip" },
      inst: {
        name: "生存服 · 朋友",
        worldFrom: { backup: "20261114-221500-交接前.zip", backupTime: "2026-11-14 22:15", carried: true },
      },
    });

    const page = await t.open(instUrl("生存服 · 朋友", "world/backups"));
    await page.waitForSelector(".wd-bk .wd-row");

    // 1) carried worldFrom 提示条
    t.ok((await page.textContent(".wd-now")).includes("随交接包带入"), "显示 carried worldFrom 提示");

    // 2) 手动备份输入「定时」应被就地拦下
    await page.fill(".wd-mk .k-field-in", "定时");
    await page.click(".wd-go");
    t.ok(await page.evaluate(() => document.querySelector(".wd-mk .k-field").classList.contains("is-bad")), "标签「定时」被就地拦下");

    // 3) 正常手动备份
    await page.fill(".wd-mk .k-field-in", "更新插件前");
    await page.click(".wd-go");
    await t.until(() => t.mock.state.lastBackup && t.mock.state.lastBackup.label === "更新插件前", "提交手动备份");

    // 4) 决策 A1：还原按钮悬停与确认弹窗都绝不出现「仅替换存档」，只写「还原前会自动备份当前存档，需要时可再次还原。」
    const firstRow = page.locator(".wd-row").first();
    const restoreBtn = firstRow.locator('[data-act="restore"]');
    const tipText = await restoreBtn.getAttribute("data-tip");
    t.ok(!tipText.includes("仅替换存档"), "还原按钮悬停不含「仅替换存档」");
    await firstRow.hover();
    await restoreBtn.click();
    await page.waitForSelector("#dialogs .k-dlg");
    const dlgText = await page.textContent("#dialogs .k-dlg");
    t.ok(dlgText.includes("还原前会自动备份当前存档，需要时可再次还原。"), "还原确认框包含 A1 确认文案");
    t.ok(!dlgText.includes("仅替换存档"), "还原确认框绝不含「仅替换存档」");
    t.ok((await page.textContent('#dialogs [data-key="ok"]')).includes("停止并还原"), "运行中按钮写「停止并还原」");
    await page.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await page.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "关闭还原确认框");

    // 5) B4-08：本机窗口版点下载走 POST .../backups/save-as
    await firstRow.hover();
    await firstRow.locator('[data-act="dl"]').click();
    await t.until(() => !!t.mock.state.stage4.lastSaveAs, "本机调用 save-as 接口");

    // 6) B4-09：删除备份确认后走 DELETE .../backups?file=...
    const beforeCount = await page.locator(".wd-row").count();
    await firstRow.hover();
    await firstRow.locator('[data-act="del"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.locator(".wd-row").count()) === beforeCount - 1, "删除后列表减少一行");
  },

  "换地图子页：决策 A4 level-name 标记、本机扫描导入四步（B4-10）与恢复点换回": async t => {
    await t.state({
      stage4: { active: true },
      world: { quick: true },
    });

    const page = await t.open(instUrl("机械动力整合包", "world/map"));
    await page.waitForSelector(".wd-home");

    // 决策 A4：「替换当前存档」旁带淡淡的 level-name（world）与悬停说明
    const lv = page.locator(".wd-lv");
    t.eq((await lv.textContent()).trim(), "world", "显示 level-name 标记 world");
    t.ok((await lv.getAttribute("data-tip")).includes("level-name"), "level-name 悬停说明存在");

    // 右栏已有初始恢复点
    t.ok((await page.locator(".wd-pt").count()) >= 1, "显示已有恢复点");

    // 输入本机地图路径 -> 扫描 -> 选候选 -> 核对 -> 确认导入 -> 4 步完成
    await page.fill(".wd-prow input", "D:\\Maps\\plain");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    await page.click('.wd-foot .k-btn-pri:has-text("开始导入")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');

    // B4-10：进度页严格 4 步（不含第 5 步「完成」）
    await page.waitForSelector(".wd-task .wd-step");
    const stepNames = await page.evaluate(() => [...document.querySelectorAll(".wd-task .wd-step")].map(el => el.textContent.trim()));
    t.eq(stepNames, ["核对地图和服务器", "复制地图到暂存区", "停服并占用这台服务器", "换上新地图"], "换地图进度严格为 4 步（B4-10）");
    await t.until(async () => (await page.locator('.wd-foot .k-btn-pri:has-text("完成")').count()) === 1, "导入完成后出现完成按钮", 5000);
    await page.click('.wd-foot .k-btn-pri:has-text("完成")');
    await page.waitForSelector(".wd-home");
  },
};
