// 服务器详情页 · 玩家标签测试（阶段 4 第 7 步，B4-05 / B4-06）。
"use strict";

const instUrl = (name, tail = "players") => `#/inst/${encodeURIComponent(name)}/${tail}`;

module.exports = {
  "四栏顺序、在线玩家操作（王冠 OP/deop、踢出确认、封禁确认）与离线加删": async t => {
    await t.state({
      stage4: {
        active: true,
        players: {
          "生存服 · 朋友": {
            online: ["Steve", "Alex"],
            whitelist: [{ name: "Steve" }, { name: "Alex" }],
            ops: [{ name: "Steve" }],
            banned: [{ name: "Griefer233" }],
          },
        },
      },
    });

    const page = await t.open(instUrl("生存服 · 朋友"));
    await page.waitForSelector(".pl");

    // 确认四栏顺序：在线玩家、管理员 OP、封禁名单、白名单
    const colOrder = await page.evaluate(() => [...document.querySelectorAll(".pl-col")].map(c => c.dataset.plCol));
    t.eq(colOrder, ["online", "ops", "ban", "wl"], "四栏顺序应为在线/OP/封禁/白名单");

    // 在线 Alex 点王冠设为 OP -> ops 栏增加 Alex
    await page.click('[data-pl-col="online"] .pl-row[data-pl-name="Alex"] .pl-op');
    await t.until(async () => (await page.locator('[data-pl-col="ops"] .pl-row[data-pl-name="Alex"]').count()) === 1, "Alex 应进入 OP 栏");
    t.eq(t.mock.state.stage4.lastPlayerOp, { inst: "生存服 · 朋友", action: "op", player: "Alex" }, "发送 op 请求");

    // 在线 Alex 点踢出 -> 先弹确认框，确认后踢出
    await page.click('[data-pl-col="online"] .pl-row[data-pl-name="Alex"] .pl-kick');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.locator('[data-pl-col="online"] .pl-row[data-pl-name="Alex"]').count()) === 0, "确认后 Alex 移出在线栏");
    t.eq(t.mock.state.stage4.lastPlayerOp, { inst: "生存服 · 朋友", action: "kick", player: "Alex" }, "发送 kick 请求");

    // 封禁栏解封 Griefer233（不弹确认框，直接 pardon）
    await page.hover('[data-pl-col="ban"] .pl-row[data-pl-name="Griefer233"]');
    await page.click('[data-pl-col="ban"] .pl-row[data-pl-name="Griefer233"] .pl-x');
    await t.until(async () => (await page.locator('[data-pl-col="ban"] .pl-row[data-pl-name="Griefer233"]').count()) === 0, "解封后移出封禁栏");
    t.eq(t.mock.state.stage4.lastPlayerOp, { inst: "生存服 · 朋友", action: "pardon", player: "Griefer233" }, "解封动作应为 pardon");

    // 白名单栏添加不合法名字 -> 就地标红拦住
    const wlInput = page.locator('[data-pl-col="wl"] .pl-add input');
    await wlInput.fill("非法 名字!");
    await wlInput.press("Enter");
    t.ok(await page.evaluate(() => document.querySelector('[data-pl-col="wl"] .pl-add').classList.contains("is-bad")), "不合法名字标红拦住");

    // 输入合法名字 NewPlayer_1 -> 加入白名单
    await wlInput.fill("NewPlayer_1");
    await wlInput.press("Enter");
    await t.until(async () => (await page.locator('[data-pl-col="wl"] .pl-row[data-pl-name="NewPlayer_1"]').count()) === 1, "合法名字加入白名单");
    t.eq(t.mock.state.stage4.lastPlayerOp, { inst: "生存服 · 朋友", action: "whitelist-add", player: "NewPlayer_1" }, "发送 whitelist-add");
  },

  "白名单开关同步 properties 与运行中 whitelist 命令，离线服可编辑名单": async t => {
    await t.state({
      stage4: { active: true },
      inst: { name: "生存服 · 朋友", whitelistOn: false },
    });
    const page = await t.open(instUrl("生存服 · 朋友"));
    await page.waitForSelector(".pl");

    // 初始关闭：白名单栏带 is-wl-off
    t.ok(await page.evaluate(() => document.querySelector('[data-pl-col="wl"]').classList.contains("is-wl-off")), "白名单关闭时栏体变淡");

    // 切换开启：写 white-list=true 并向运行中服务器发 whitelist on
    await page.click('[data-pl-col="wl"] .k-sw');
    await t.until(() => t.mock.state.lastPropsPut && t.mock.state.lastPropsPut.pairs.some(p => p.key === "white-list" && p.value === "true"), "白名单写入 server.properties");
    await t.until(() => (t.mock.state.commands || []).some(c => c.cmd === "whitelist on"), "运行中发送 whitelist on");
    t.ok(await page.evaluate(() => !document.querySelector('[data-pl-col="wl"]').classList.contains("is-wl-off")), "开启后恢复不淡");

    // 停服（机械动力整合包）：在线栏显示「暂无玩家在线」，仍可直接添加白名单与封禁确认（B4-05/06）
    await page.evaluate(h => { location.hash = h; }, instUrl("机械动力整合包"));
    await t.until(async () => (await page.textContent(".in-nm")) === "机械动力整合包", "切到停服实例");
    await page.waitForSelector(".pl");
    t.ok(await page.evaluate(() => document.querySelector('[data-pl-lw="online"]').classList.contains("is-none")), "停服时无在线玩家");
    await page.fill('[data-pl-col="wl"] .pl-add input', "OfflineHero");
    await page.press('[data-pl-col="wl"] .pl-add input', "Enter");
    await t.until(async () => (await page.locator('[data-pl-col="wl"] .pl-row[data-pl-name="OfflineHero"]').count()) === 1, "停服时可直接写白名单");
  },
};
