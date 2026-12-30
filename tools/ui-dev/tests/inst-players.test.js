// 服务器详情页 · 玩家标签测试（阶段 4 第 7 步，B4-05 / B4-06）。
"use strict";

const instUrl = (name, tail = "players") => `#/inst/${encodeURIComponent(name)}/${tail}`;

// 白名单开关。界面：开没开、栏里的名单淡没淡；后端：开关的值、服务器依次收到的命令
const RUN = "生存服 · 朋友";
const WL = '[data-pl-col="wl"] .k-sw';
const ON = [true, false], OFF = [false, true];
const wlShown = page => page.evaluate(s => [document.querySelector(s).getAttribute("aria-checked") === "true", document.querySelector('[data-pl-col="wl"]').classList.contains("is-wl-off")], WL);
const wlInst = t => t.mock.state.instances.find(i => i.name === RUN);
// 开启时后端在 whitelist on 前面先发一条 whitelist reload，这里不列：它是后端的做法，在 Go 的用例里查
const wlBack = t => [wlInst(t).whitelistOn, t.mock.state.commands.map(c => c.cmd).filter(c => c !== "whitelist reload")];
const errToasts = page => page.locator("#toasts .k-toast.is-err .k-toast-msg").allTextContents();
const holdSave = (page, wait) => page.route("**/whitelist", async route => { await wait(); return route.continue(); });
const goTab = async (page, tab, seen) => { await page.click(`.in-snav .in-tab[data-tab="${tab}"]`); await page.waitForSelector(seen); };
// 打开玩家页，白名单关着。页面为白名单开关发的请求按先后记下：asked 是发出去的，done 是回答已经回来的。
// 「set true」是新接口；「file」「command …」是原来分两次发的写文件和发命令，现在不该再出现
async function openWhitelist(t, status = "running") {
  await t.state({ stage4: { active: true }, inst: { name: RUN, status, whitelistOn: false }, commands: [], whitelistPuts: [] });
  const page = await t.open(instUrl(RUN));
  await page.waitForSelector(WL);
  const asked = [], done = [];
  const note = (r, list) => {
    const path = new URL(r.url()).pathname;
    if (r.method() === "PUT" && path.endsWith("/whitelist")) list.push("set " + r.postDataJSON().on);
    if (r.method() === "PUT" && path.endsWith("/properties")) list.push("file");
    if (r.method() === "POST" && path.endsWith("/command")) list.push("command " + r.postDataJSON().cmd);
  };
  page.on("request", r => note(r, asked));
  page.on("response", r => note(r.request(), done));
  return { page, asked, done };
}
// 做一件事，等它引出的那个回答回来、页面处理完
async function answered(page, tail, act) {
  const [r] = await Promise.all([page.waitForResponse(x => new URL(x.url()).pathname.endsWith(tail)), act()]);
  await r.finished();
  await page.evaluate(() => new Promise(ok => requestAnimationFrame(() => requestAnimationFrame(ok))));
}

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

  "白名单开关：只发一个请求，写文件和通知服务器由后端完成；启动中的同样发命令，停着的不发；离线服可编辑名单": async t => {
    for (const [status, cmds] of [["running", ["whitelist reload", "whitelist on"]], ["starting", ["whitelist reload", "whitelist on"]], ["stopped", []]]) {
      const { page, asked } = await openWhitelist(t, status);
      t.eq(await wlShown(page), OFF, `${status}：初始关闭，栏体变淡`);
      await answered(page, "/players", () => page.click(WL));
      t.eq([asked, t.mock.state.whitelistPuts, [wlInst(t).whitelistOn, t.mock.state.commands.map(c => c.cmd)], await wlShown(page)], [["set true"], [{ inst: RUN, on: true }], [true, cmds], ON],
        `${status}：页面只发新接口这一个请求，不再自己写文件、发命令`);
    }

    // 停服（机械动力整合包）：在线栏显示「暂无玩家在线」，仍可直接添加白名单与封禁确认（B4-05/06）
    const page = await t.open(instUrl("机械动力整合包"));
    await t.until(async () => (await page.textContent(".in-nm")) === "机械动力整合包", "打开停服实例");
    await page.waitForSelector(".pl");
    t.ok(await page.evaluate(() => document.querySelector('[data-pl-lw="online"]').classList.contains("is-none")), "停服时无在线玩家");
    await page.fill('[data-pl-col="wl"] .pl-add input', "OfflineHero");
    await page.press('[data-pl-col="wl"] .pl-add input', "Enter");
    await t.until(async () => (await page.locator('[data-pl-col="wl"] .pl-row[data-pl-name="OfflineHero"]').count()) === 1, "停服时可直接写白名单");
  },

  "白名单开关：保存途中再点，立即显示、按先后存完；排着的还没发就换标签，照样发出去": async t => {
    const { page, asked, done } = await openWhitelist(t);
    let hold = t.hold();
    await holdSave(page, () => hold.wait);
    await page.click(WL);
    await t.until(() => asked.length === 1, "第一次保存发出去了");
    await page.click(WL);
    t.eq([await wlShown(page), asked], [OFF, ["set true"]], "再点的立即显示，等上一次存完再发");
    hold.open();
    await t.until(() => done.length === 2, () => `两次都存完：${done}`);
    t.eq([done, wlBack(t), await wlShown(page)], [["set true", "set false"], [false, ["whitelist on", "whitelist off"]], OFF], "按先后存完，界面与后端一致");

    // 再来一次：第一次在存、第二次排着时离开这一页
    hold = t.hold();
    await page.click(WL);
    await t.until(() => asked.length === 3, "打开在存");
    await page.click(WL);
    await goTab(page, "console", ".in-out");
    hold.open();
    await t.until(() => done.length === 4, () => `离开以后存完：${done}`);
    t.eq([done.slice(2), wlBack(t)], [["set true", "set false"], [false, ["whitelist on", "whitelist off", "whitelist on", "whitelist off"]]], "排着的那次离开以后也发出去了");
  },

  "白名单开关：保存途中重读名单、保存以前发出的读取存完才回来，都不把开关改回旧值": async t => {
    const { page, asked } = await openWhitelist(t);
    const hold = t.hold();
    await holdSave(page, () => hold.wait);
    await page.click(WL);
    await t.until(() => asked.length === 1, "保存发出去了");
    await answered(page, "/players", () => page.click(".pl-rf"));
    t.eq([await wlShown(page), wlBack(t)], [ON, [false, []]], "保存途中重读：读到的是旧值，开关不动");
    await answered(page, "/players", hold.open);
    t.eq([await wlShown(page), wlBack(t)], [ON, [true, ["whitelist on"]]], "存完、自己重读以后一致");

    // 每次读取都先向后端取到结果再扣着，由用例决定哪一次先交给页面
    await page.waitForSelector(".pl-rf:not([aria-busy])");
    const reads = [];
    await page.route("**/players", async route => {
      const gate = t.hold(), read = { got: false, open: gate.open };
      reads.push(read);
      const response = await route.fetch();
      read.got = true;
      await gate.wait;
      return route.fulfill({ response });
    });
    await page.click(".pl-rf");
    await t.until(() => reads.length === 1 && reads[0].got, "保存以前发出的读取已经取到旧值，先扣着");
    await page.click(WL);
    await t.until(() => reads.length === 2 && reads[1].got, "关掉存完了，存完以后的那次重读也扣着");
    t.eq([await wlShown(page), wlBack(t)[0]], [OFF, false], "这期间关掉了");
    await answered(page, "/players", reads[0].open);
    t.eq(await wlShown(page), OFF, "保存以前发出的读取先回来：读到的是旧值，开关不动");
    await answered(page, "/players", reads[1].open);
    t.eq(await wlShown(page), OFF, "存完以后的重读回来，仍是关");
  },

  "白名单开关：保存途中换走标签又换回来，显示的仍是正在保存的值；这时再点，接在先前排着的后面存": async t => {
    const { page, asked, done } = await openWhitelist(t);
    const hold = t.hold();
    await holdSave(page, () => hold.wait);
    await page.click(WL);
    await t.until(() => asked.length === 1, "保存发出去了");
    await page.click(WL);
    await goTab(page, "console", ".in-out");
    await goTab(page, "players", WL);
    t.eq([await wlShown(page), wlBack(t)[0]], [OFF, false], "后端读到的还是保存以前的值；页面按先前点的两次显示，是关");
    await page.click(WL);
    t.eq([await wlShown(page), asked], [ON, ["set true"]], "回来以后再点的立即显示，不抢在先前排着的前面发");
    hold.open();
    await t.until(() => done.length === 3, () => `三次都存完：${done}`);
    t.eq([done, wlBack(t)], [["set true", "set false", "set true"], [true, ["whitelist on", "whitelist off", "whitelist on"]]], "按点的先后存完，最后生效的是最后点的");
    await answered(page, "/players", () => page.click(".pl-rf"));
    t.eq(await wlShown(page), ON, "界面与后端一致");
  },

  "白名单开关：没存成的拨回去并报错；回答丢了、后端其实已经改了的，重读以后按后端显示": async t => {
    t.allowStatus(500, 502);
    const { page, asked } = await openWhitelist(t);
    const refuse = route => route.fulfill({ status: 500, json: { ok: false, error: "写入失败" } });
    await page.route("**/whitelist", refuse);
    await answered(page, "/players", () => page.click(WL));
    t.eq([await wlShown(page), wlBack(t), await errToasts(page)], [OFF, [false, []], ["无法切换白名单开关：写入失败"]], "没存成：拨回去、报错，后端没有变");

    await page.unroute("**/whitelist", refuse);
    await page.route("**/whitelist", async route => { await route.fetch(); return route.fulfill({ status: 502, body: "Bad Gateway" }); });
    await answered(page, "/players", () => page.click(WL));
    t.eq([asked, await wlShown(page), wlBack(t)], [["set true", "set true"], ON, [true, ["whitelist on"]]], "后端已经改了：重读以后按后端显示，不停在拨回的样子，也不补发撤销");
    const toasts = await errToasts(page);
    t.ok(toasts.length === 2 && toasts.every(x => x.startsWith("无法切换白名单开关")), `回答丢了的这一次照样报错：${toasts}`);
  },

  "白名单开关：登录失效时只弹登录框，不另外报错，开关拨回": async t => {
    t.allowStatus(401);
    const { page, asked } = await openWhitelist(t);
    await page.route("**/whitelist", route => route.fulfill({ status: 401, json: { ok: false, error: "需要登录" } }));
    await page.click(WL);
    await page.waitForSelector("#dialogs .k-mask:not(.is-leave) .lg-brand");
    await t.until(async () => !(await wlShown(page))[0], "开关拨回");
    t.eq([asked, await wlShown(page), wlBack(t), await page.locator("#toasts .k-toast").count()], [["set true"], OFF, [false, []], 0], "只发了一个请求，后端没有变，没有报错提示");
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
