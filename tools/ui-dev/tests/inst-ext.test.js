// 服务器详情页 · 扩展标签三子页测试（阶段 4 第 11 步，B4-23）。
// 覆盖：游戏内 AI（总开关暗色蒙层 inert、草稿保存与拦截、未保存草稿识别测试、问答记录）、
// AI 伙伴（安装模组、设置草稿保存、运行态刷出与移除伙伴）、
// 音乐共享（安装桥接模组、单程序与整机录音广播、排除玩家名与手动 voice_host）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;

module.exports = {
  "游戏内 AI：关态蒙层 inert、草稿编辑与未保存拦截、未保存草稿识别测试、问答记录": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("生存服 · 朋友", "ext/gameai"));
    await page.waitForSelector(".ex-gai .ex-pane");

    // 1) 默认总开关关闭 -> 设置区蒙暗色并 inert
    t.ok(await page.locator(".ex-gai .ex-pane").evaluate(el => el.classList.contains("is-off")), "总开关关闭时设置面板呈暗色蒙层");
    t.ok(await page.locator('[data-ex-in="prefix"] input').evaluate(el => el.inert), "总开关关闭时内部输入为 inert");

    // 2) 开启总开关（即时生效，不进草稿）
    await page.locator(".ex-gai .ex-top .k-sw").click();
    await t.until(async () => !(await page.locator(".ex-gai .ex-pane").evaluate(el => el.classList.contains("is-off"))), "开启总开关解除蒙层");
    t.ok(!(await page.locator(".ex-gai .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "切换总开关不进草稿保存条");

    // 3) 修改前缀、授权 Steve、启用 gamemode 模板 -> 草稿计数 3
    await page.locator('[data-ex-in="prefix"] input').fill("@小矿");
    await page.locator('.ex-pr[data-name="Steve"] .k-sw').click();
    await page.locator('.ex-tr[data-tpl="gamemode"] .k-sw').click();
    await t.until(async () => (await page.locator(".ex-gai .k-sbar-count").textContent()).includes("3 项修改未保存"), "保存条显示 3 项未保存");

    // 4) 切到「识别测试」：使用未保存草稿前缀 @小矿 与放宽名字规则测试 Mr-X（B4-23）
    await page.locator('.ex-gai .ex-top .k-seg-opt[data-value="test"]').click();
    await page.waitForSelector('[data-ex-in="line"] input');
    await page.locator('.ex-advrow [data-dk="looseNames"] .k-sw').click();
    await page.locator('[data-ex-in="line"] input').fill("[20:15:31] [Server thread/INFO]: <Mr-X> @小矿 你好");
    await page.locator('[data-act="run-test"]').click();
    await t.until(async () => (await page.locator(".ex-verdict").textContent()).includes("Mr-X 提问"), "识别测试命中未保存草稿前缀与放宽名字规则");

    // 5) 离开前未保存拦截 -> 取消 -> 点击保存持久化
    await page.locator('.in-tab[data-tab="players"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.locator('#dialogs .k-dlg .k-btn:has-text("取消")').click();
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消离开关闭确认框");

    await page.locator(".ex-gai .k-sbar-save").click();
    await t.until(async () => !(await page.locator(".ex-gai .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存成功恢复干净");

    // 6) 问答记录渲染且不含子集外符号 ✓ / ✗
    await page.locator('.ex-gai .ex-top .k-seg-opt[data-value="log"]').click();
    await page.waitForSelector(".ex-rec");
    const logText = await page.locator(".ex-gai .ex-pane").textContent();
    t.ok(!/[✓✗]/.test(logText), "问答记录不使用 ✓/✗ 字符");
  },

  "AI 伙伴：缺模组默认落安装、一键安装、设置草稿保存、运行态刷出与移除伙伴": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("机械动力整合包", "ext/companion"));
    await page.waitForSelector(".ex-cpn .ex-pane");

    // 1) 缺模组时默认在「安装」分段，点击安装
    t.ok((await page.locator('[data-act="cp-install"]').count()) === 1, "缺模组时默认打开安装分段");
    await page.locator('[data-act="cp-install"]').click();
    await t.until(async () => (await page.locator(".ex-strip").textContent()).includes("所需模组均已安装"), "模组安装完成");

    // 2) 开启总开关并切到「设置」：改伙伴上限 + 添加禁挖区域 -> 草稿保存
    await page.locator(".ex-cpn .ex-top .k-sw").click();
    await page.locator('.ex-cpn .ex-top .k-seg-opt[data-value="set"]').click();
    await page.waitForSelector('[data-act="zone-add"]');
    await page.locator('.ex-lim[data-dk="max"] .k-step .k-btn-ico').last().click();
    await page.locator('[data-act="zone-add"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.locator('#dialogs .k-dlg input[aria-label="区域名称"]').fill("base");
    await page.locator('#dialogs .k-dlg input[aria-label="角 1 x"]').fill("-10");
    await page.locator('#dialogs .k-dlg input[aria-label="角 1 y"]').fill("-64");
    await page.locator('#dialogs .k-dlg input[aria-label="角 1 z"]').fill("-10");
    await page.locator('#dialogs .k-dlg input[aria-label="角 2 x"]').fill("10");
    await page.locator('#dialogs .k-dlg input[aria-label="角 2 y"]').fill("320");
    await page.locator('#dialogs .k-dlg input[aria-label="角 2 z"]').fill("10");
    await page.locator('#dialogs .k-dlg .k-btn-pri:has-text("添加")').click();
    await t.until(async () => (await page.locator('.ex-zr[data-zone="base"]').count()) === 1, "草稿列表新增禁挖区域 base");

    await page.locator(".ex-cpn .k-sbar-save").click();
    await t.until(async () => !(await page.locator(".ex-cpn .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存 AI 伙伴设置成功");

    // 3) 服务器切为 running 重新打开 -> 刷出伙伴并移除
    await t.state({ inst: { name: "机械动力整合包", status: "running" } });
    const page2 = await t.open(instUrl("机械动力整合包", "ext/companion"));
    await page2.waitForSelector('[data-act="spawn"]');
    await t.until(async () => (await page2.locator(".ex-cpn .ex-top .ex-pill").textContent()).includes("已连接"), "运行态已连接伙伴模组");

    await page2.locator('[data-act="spawn"]').click();
    await page2.waitForSelector("#dialogs .k-dlg");
    await page2.locator('#dialogs .k-dlg input[aria-label="名字"]').fill("小方");
    await page2.locator('#dialogs .k-dlg .k-btn-pri:has-text("刷出")').click();
    await t.until(async () => (await page2.locator(".ex-cr").count()) === 1, "刷出伙伴小方成功");

    await page2.locator('.ex-cr button[aria-label="移除伙伴 小方"]').click();
    await page2.waitForSelector("#dialogs .k-dlg");
    await page2.locator('#dialogs .k-dlg .k-btn-dgr:has-text("移除伙伴")').click();
    await t.until(async () => (await page2.locator(".ex-cr").count()) === 0, "移除伙伴成功");
  },

  "音乐共享：安装桥接模组、单程序与整机录音广播、排除玩家名与手动 voice_host": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("机械动力整合包", "ext/music"));
    await page.waitForSelector(".ex-mus");

    // 1) 停服时安装桥接模组
    await page.locator('[data-act="install-bridge"]').click();
    await t.until(async () => (await page.locator('.ex-ck2[data-ck="bridge"] .ex-ckv').textContent()).includes("0.2.0"), "桥接模组安装成功");

    // 2) 切为运行中，单程序采集开始并停止广播
    await t.state({ inst: { name: "机械动力整合包", status: "running" } });
    const page2 = await t.open(instUrl("机械动力整合包", "ext/music"));
    await page2.waitForSelector(".ex-mus .ex-src");
    await page2.locator('[data-act="start-cast"]').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 1, "单程序采集开始广播");
    await page2.locator('[data-act="stop-cast"]').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 0, "停止广播恢复音源列表");

    // 3) 整机录音首次触发确认弹窗 -> 确认后开始广播再停止
    await page2.locator('.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="system"]').click();
    await page2.locator('[data-act="start-cast"]').click();
    await page2.waitForSelector("#dialogs .k-dlg");
    await page2.locator('#dialogs .k-dlg .k-btn-dgr:has-text("继续广播")').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 1, "确认整机录音后开始广播");
    await page2.locator('[data-act="stop-cast"]').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 0, "停止整机录音广播");

    // 4) 保存排除玩家名与手动 voice_host
    await page2.locator('input[aria-label="我在游戏里的名字"]').fill("Steve");
    await page2.locator('[data-act="save-exclude"]').click();
    await t.until(async () => (await page2.locator(".ex-lis").textContent()).includes("不再发给"), "保存排除玩家名后听众列表出现不再发给");

    await page2.locator('[data-act="vh-menu"]').click();
    await page2.locator('#menus .k-menu-it:has-text("手动填写 voice_host")').click();
    await page2.waitForSelector("#menus .ex-pop input");
    await page2.locator("#menus .ex-pop input").fill("frp.example.com:24454");
    await page2.locator("#menus .ex-pop .k-btn-ico").click();
    await t.until(async () => (await page2.locator('.ex-ck2[data-ck="remote"] .ex-ckv').textContent()).includes("frp.example.com:24454"), "手动保存 voice_host 显示在检查清单");
  },
};
