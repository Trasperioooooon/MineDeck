// 服务器详情页 · 世界与备份测试（阶段 4 第 8 步，B4-08 / B4-09 / B4-10、决策 A1 & A4）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;

module.exports = {
  "备份子页：平台晚到后更新文件夹入口、下载和份数，保留标签与焦点": async t => {
    const name = "生存服 · 朋友";
    await t.state({ inst: { name, backups: [{ file: "world.zip", label: "旧备份", elsewhere: true }] } });
    const page = await t.open(instUrl(name, "world/backups"));
    const input = page.locator(".wd-mk input");
    await input.fill("更新前");
    t.eq(await page.locator(".wd-fd, button.wd-tag").count(), 2, "起初按有窗口的平台画");
    await page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      appInfo.set({ ...appInfo.value, platform: "linux", headless: true, scheduledBackupKeep: 42, config: { ...appInfo.value.config, backupKeep: 13 } });
    });
    t.eq(await page.locator(".wd-fd, .wd-hd.has-fd, button.wd-tag").count(), 0, "Linux 不再有打开文件夹的键和占位");
    t.eq(await page.textContent(".wd-tags .wd-tag"), "位于原文件夹", "保留原位置说明");
    t.eq(await page.getAttribute('.wd-row [data-act="dl"]', "data-tip"), "下载此备份（.zip）", "下载提示不再写另存为");
    t.eq(await page.textContent(".wd-hd .wd-n"), "手动 1 / 13", "手动保留份数更新");
    t.ok((await page.getAttribute(".wd-n", "data-tip")).includes("保留最近 42 份"), "定时份数也更新");
    t.eq(await input.inputValue(), "更新前", "没有清空标签");
    t.ok(await input.evaluate(el => el === document.activeElement), "填写标签的焦点还在");
  },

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
    //    二.10：无标签备份行绝不出现 "null"
    const firstRow = page.locator(".wd-row").first();
    const firstRowText = await firstRow.textContent();
    t.ok(!firstRowText.includes("null"), "无标签备份行不应出现 null");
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

    // 5) B4-08 & 三.7：本机窗口版点下载走 POST .../backups/save-as，成功不弹 toast、按钮转圈变勾
    await page.evaluate(() => { const box = document.getElementById("toasts"); if (box) box.replaceChildren(); });
    await firstRow.hover();
    await firstRow.locator('[data-act="dl"]').click();
    await t.until(() => !!t.mock.state.stage4.lastSaveAs, "本机调用 save-as 接口");
    await t.until(async () => await firstRow.evaluate(el => el.classList.contains("is-done")), "另存为成功后行显示完成勾态");
    t.eq(await page.locator("#toasts .k-toast").count(), 0, "另存为成功不弹 toast（B4-08 / 三.7）");

    // 6) B4-09：删除备份确认后走 DELETE .../backups?file=...
    const beforeCount = await page.locator(".wd-row").count();
    await firstRow.hover();
    await firstRow.locator('[data-act="del"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.locator(".wd-row").count()) === beforeCount - 1, "删除后列表减少一行");
  },

  "备份子页：「另存为」还开着时再点下载，说的是「另存为」窗口，那一行能再点": async t => {
    t.allowStatus(409); // 故意撞一次
    await t.state({ stage4: { active: true, saveAsPath: "busy" } });
    const page = await t.open(instUrl("生存服 · 朋友", "world/backups"));
    await page.waitForSelector(".wd-bk .wd-row");
    const dl = page.locator(".wd-row").first().locator('[data-act="dl"]');
    await page.locator(".wd-row").first().hover();
    await dl.click();
    await page.waitForSelector("#toasts .k-toast.is-err");
    t.eq(await page.textContent("#toasts .k-toast.is-err .k-toast-msg"), "无法另存为备份：「另存为」窗口已经开着了，先在那个窗口里选好，或者把它关掉", "说的是「另存为」窗口");
    await t.state({ stage4: { saveAsPath: null } });
    t.mock.state.stage4.lastSaveAs = null;
    await page.locator(".wd-row").first().hover();
    await dl.click();
    await t.until(() => !!t.mock.state.stage4.lastSaveAs, "再点一次照常另存");
  },

  "备份子页：Linux 本机（经 SSH 转发打开的管理页）点下载，后端回 fallback，改走浏览器下载，不报错；悬停不说另存为": async t => {
    await t.state({ platform: "linux", headless: true, stage4: { active: true, hasWindow: true, saveAsPath: "/tmp/should-not-be-used.zip" } });
    const page = await t.open(instUrl("生存服 · 朋友", "world/backups"));
    await page.waitForSelector(".wd-bk .wd-row");
    const firstRow = page.locator(".wd-row").first();
    const dl = firstRow.locator('[data-act="dl"]');
    await t.until(async () => (await dl.getAttribute("data-tip")) === "下载此备份（.zip）", async () => "悬停说明：" + await dl.getAttribute("data-tip"));
    await firstRow.hover();
    const download = page.waitForEvent("download");
    await dl.click();
    await t.until(() => !!t.mock.state.stage4.lastSaveAs, "本机照样先问 save-as 接口");
    const d = await download;
    t.ok(new URL(d.url()).pathname.endsWith("/backups/download"), "收到 fallback 后改走浏览器下载：" + d.url());
    await t.until(async () => await firstRow.evaluate(el => el.classList.contains("is-done")), "下载后行显示完成勾态");
    t.eq(await page.locator("#toasts .k-toast").count(), 0, "不报「无法另存为备份」");
  },

  "备份子页：还原进行中状态变化不冲掉转圈和禁用（二.4）": async t => {
    await t.state({
      stage4: { active: true },
      inst: { name: "生存服 · 朋友", status: "running" },
    });
    const page = await t.open(instUrl("生存服 · 朋友", "world/backups"));
    await page.waitForSelector(".wd-bk .wd-row");

    let releaseRestore;
    const restoreHeld = new Promise(r => { releaseRestore = r; });
    let hitRestore = false;
    await page.route("**/api/instances/*/backups/restore", async route => {
      hitRestore = true;
      await restoreHeld;
      await route.continue();
    });

    const firstRow = page.locator(".wd-row").first();
    await firstRow.hover();
    await firstRow.locator('[data-act="restore"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => hitRestore, "restore 请求已发出并在途");
    await t.until(async () => await firstRow.evaluate(el => el.classList.contains("is-busy")), "还原行进入 is-busy");

    // 中途推一次服务器状态变化（running -> stopped），触发 onInstUpdate 重画
    await t.state({ inst: { name: "生存服 · 朋友", status: "stopped" } });
    await t.until(async () => (await page.textContent(".in-head")).includes("上次启动"), "顶栏收到状态变为已停止", 6000);

    // 还原中的那一行仍保持转圈且还原键禁用
    const stillBusy = await page.evaluate(() => {
      const r = document.querySelector(".wd-bk .wd-row");
      const btn = r && r.querySelector('[data-act="restore"]');
      return !!(r && r.classList.contains("is-busy") && btn && btn.disabled && btn.textContent.includes("正在还原"));
    });
    t.ok(stillBusy, "状态变化后还原中的行仍保持转圈与禁用（二.4）");

    releaseRestore();
    await t.until(async () => await page.evaluate(() => !document.querySelector(".wd-bk .wd-row.is-busy")), "还原请求返回后恢复正常", 6000);
  },

  "换地图子页：决策 A4 level-name 标记、本机扫描导入四步（B4-10）与成功文案（二.2 d）": async t => {
    await t.state({
      stage4: { active: true },
      world: { reset: true, quick: false },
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
    const discardsBeforeOk = (t.mock.state.world.discards || []).length;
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

    // 二.2：给底栏按钮打节点引用标记，确认轮询多轮后仍是同一个 DOM 节点
    await page.evaluate(() => {
      const c = document.querySelector('.wd-foot [data-wd-act="cancel"]');
      const d = document.querySelector('.wd-foot [data-wd-act="done"]');
      if (c) c.__sameFootRef = "cancel";
      if (d) d.__sameFootRef = "done";
    });
    await t.until(async () => (await page.locator('.wd-foot [data-wd-act="done"]:not([hidden])').count()) === 1, "导入完成后出现完成按钮", 6000);
    await t.until(() => (t.mock.state.world.discards || []).length > discardsBeforeOk, "换地图成功完成后自动触发 /api/world/discard 释放暂存（建议-5）");
    const sameDoneNode = await page.evaluate(() => {
      const d = document.querySelector('.wd-foot [data-wd-act="done"]');
      return !!(d && d.__sameFootRef === "done");
    });
    t.ok(sameDoneNode, "轮询多轮后底栏按钮仍是同一个 DOM 节点（二.2）");

    // 二.2 (d)：成功时显示草图的「地图已替换完成。」，不吐后端原话
    const okMsg = (await page.textContent(".wd-msg.is-ok")).trim();
    t.eq(okMsg, "地图已替换完成。", "成功文案对齐草图（二.2 d）");

    await page.click('.wd-foot [data-wd-act="done"]');
    await page.waitForSelector(".wd-home");
  },

  "换地图任务页：不可取消置灰写原因（二.2 a）、用户取消中性态（二.2 b）与放弃扫描清理（三.7）": async t => {
    // 1) (a) 别的设备发起的任务（canCancel: false），取消键灰着并带 cancelWhy 原因
    await t.state({
      stage4: { active: true },
      world: { reset: true, quick: false, foreignTask: { inst: "机械动力整合包", kind: "import" } },
    });
    const page = await t.open(instUrl("机械动力整合包", "world/map"));
    await page.waitForSelector('.wd-foot [data-wd-act="cancel"]');
    await t.until(async () => await page.evaluate(() => {
      const btn = document.querySelector('.wd-foot [data-wd-act="cancel"]');
      return !!(btn && btn.getAttribute("aria-disabled") === "true" && (btn.getAttribute("data-tip") || "").includes("发起这次导入的那台设备"));
    }), "canCancel 为假时取消键灰着并写出原因（二.2 a）");

    // 2) (b) 用户取消：中性已取消态（.is-cx、非红），底栏给「重新核对地图」与「返回换地图」
    await t.state({
      stage4: { active: true },
      world: { reset: true, quick: false, holdCopy: true },
    });
    await page.evaluate(h => { location.hash = h; }, instUrl("机械动力整合包", "world/backups"));
    await page.waitForSelector(".wd-bk");
    await page.evaluate(h => { location.hash = h; }, instUrl("机械动力整合包", "world/map"));
    await page.waitForSelector(".wd-home");

    await page.fill(".wd-prow input", "D:\\Maps\\plain");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    await page.click('.wd-foot .k-btn-pri:has-text("开始导入")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');

    await page.waitForSelector('.wd-foot [data-wd-act="cancel"]');
    await page.click('.wd-foot [data-wd-act="cancel"]');
    await page.waitForSelector('#dialogs [data-key="ok"]:has-text("取消换地图")');
    // 确认时已经过第二次轮询，复现原来收下取消后在第三次轮询跳到停服的时序。
    const [id] = Object.keys(t.mock.state.world.tasks);
    await t.until(() => t.mock.state.world.tasks[id]?.q >= 2, "确认取消前已查询两次进度");
    await page.click('#dialogs [data-key="ok"]:has-text("取消换地图")');
    await t.until(() => t.mock.state.world.tasks[id]?.cancelled, "仿真后端已接受取消");
    t.eq(t.mock.state.world.cancels, [id], "只取消当前任务一次");
    await t.until(async () => (await page.locator(".wd-msg.is-cx").count()) === 1, "取消后进入中性已取消态（二.2 b）", 6000);
    t.eq(await page.locator(".wd-msg.is-err").count(), 0, "取消不应显示红色失败");
    t.ok((await page.textContent(".wd-msg.is-cx")).includes("已取消换地图"), "中性提示写明已取消");
    t.eq(await page.locator('.wd-foot [data-wd-act="again"]:not([hidden])').count(), 1, "取消后显示「重新核对地图」");
    t.ok((await page.textContent('.wd-foot [data-wd-act="done"]')).includes("返回换地图"), "取消后主键写「返回换地图」");

    // 3) 三.7：点「返回换地图」放弃未完成的扫描时应调用 /api/world/discard
    const discardsBefore = (t.mock.state.world.discards || []).length;
    await page.click('.wd-foot [data-wd-act="done"]');
    await page.waitForSelector(".wd-home");
    await t.until(() => (t.mock.state.world.discards || []).length > discardsBefore, "放弃扫描时调用 /api/world/discard（三.7）");

    // 4) (c) 导入失败时显示「导入未完成，已退回导入前的存档。」、复制报错按钮及「重新核对地图」「返回换地图」
    await t.state({
      stage4: { active: true },
      world: { reset: true, quick: true, taskFail: "rename world: Access is denied." },
    });
    await page.fill(".wd-prow input", "D:\\Maps\\plain");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.waitForSelector(".wd-cand");
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-rel");
    await page.click('.wd-foot .k-btn-pri:has-text("开始导入")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.locator(".wd-msg.is-err").count()) === 1, "导入失败显示错误提示（二.2 c）", 6000);
    t.ok((await page.textContent(".wd-msg.is-err")).includes("导入未完成，已退回导入前的存档。"), "失败文案对齐草图");
    t.eq(await page.locator('.wd-msg.is-err button[aria-label="复制报错信息"]').count(), 1, "失败态带复制报错信息按钮");
    t.eq(await page.locator('.wd-foot [data-wd-act="again"]:not([hidden])').count(), 1, "失败后显示「重新核对地图」");
  },
};
