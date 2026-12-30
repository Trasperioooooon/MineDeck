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

  "白名单开关：上一次还没存完时再点，这一次不存，开关也不停在没有保存的状态上": async t => {
    const name = "生存服 · 朋友";
    await t.state({ stage4: { active: true }, inst: { name, whitelistOn: false } });
    const page = await t.open(instUrl(name));
    await page.waitForSelector(".pl");
    const sw = '[data-pl-col="wl"] .k-sw';
    const shown = () => page.evaluate(s => [document.querySelector(s).getAttribute("aria-checked") === "true", !document.querySelector('[data-pl-col="wl"]').classList.contains("is-wl-off")], sw);
    const saved = () => [t.mock.state.instances.find(i => i.name === name).whitelistOn, (t.mock.state.commands || []).map(c => c.cmd)];
    const puts = [], hold = t.hold();
    await page.route("**/properties", async route => {
      if (route.request().method() !== "PUT") return route.fallback();
      puts.push(route.request().postDataJSON().pairs);
      await hold.wait;
      return route.continue();
    });
    await page.click(sw);
    await t.until(() => puts.length === 1, "第一次在存");
    await page.click(sw);
    t.eq(await shown(), [true, true], "再点一下：开关和栏体仍是正在保存的状态");
    hold.open();
    await t.until(() => saved()[1].length === 1, "第一次存完，命令也发了");
    await page.waitForTimeout(200); // 等可能多发的请求
    t.eq([await shown(), saved(), puts], [[true, true], [true, ["whitelist on"]], [[{ key: "white-list", value: "true" }]]], "只存了第一次，界面与后端一致");
  },

  "状态变化刷新名单时不冲掉输入框已打内容和焦点，且各列操作互不锁死（二.14）": async t => {
    await t.state({
      stage4: { active: true },
      inst: { name: "生存服 · 朋友", status: "running" },
    });
    const page = await t.open(instUrl("生存服 · 朋友"));
    await page.waitForSelector(".pl");

    // 1) 在「管理员 OP」框打一半名字并保持焦点
    const opInput = page.locator('[data-pl-col="ops"] .pl-add input');
    await opInput.click();
    await opInput.type("HalfNa");

    // 推一次服务器状态变化触发 onInstUpdate -> loadPlayers -> patchGrid
    await t.state({ inst: { name: "生存服 · 朋友", status: "stopped" } });
    await t.until(async () => (await page.textContent(".in-head")).includes("上次启动"), "顶栏收到状态变为已停止", 6000);
    await page.waitForTimeout(300);

    const preserved = await page.evaluate(() => {
      const inp = document.querySelector('[data-pl-col="ops"] .pl-add input');
      return { value: inp ? inp.value : "", focused: document.activeElement === inp };
    });
    t.eq(preserved.value, "HalfNa", "状态变化后管理员输入框文字仍在（二.14）");
    t.ok(preserved.focused, "状态变化后管理员输入框焦点仍在（二.14）");

    // 2) 按操作各自防连点：一个 op 请求在途时，白名单列点「+」仍可立即发请求
    let releaseFirst;
    const firstHeld = new Promise(r => { releaseFirst = r; });
    const seenOps = [];
    await page.route("**/api/instances/*/players", async route => {
      const req = route.request();
      if (req.method() === "POST") {
        const body = JSON.parse(req.postData() || "{}");
        seenOps.push(body.action + ":" + body.player);
        if (body.action === "op" && body.player === "FirstOp") await firstHeld;
      }
      await route.continue();
    });

    await opInput.fill("FirstOp");
    await opInput.press("Enter");
    await t.until(() => seenOps.includes("op:FirstOp"), "首个 op 请求在途");

    const wlInput = page.locator('[data-pl-col="wl"] .pl-add input');
    await wlInput.fill("ParallelWl");
    await page.click('[data-pl-col="wl"] .pl-plus');
    await t.until(() => seenOps.includes("whitelist-add:ParallelWl"), "另一列添加操作不被阻塞（二.14）");
    releaseFirst();
    await t.until(async () => (await page.locator('[data-pl-col="ops"] .pl-row[data-pl-name="FirstOp"]').count()) === 1, "首个 op 完成后落入列表");
  },
};
