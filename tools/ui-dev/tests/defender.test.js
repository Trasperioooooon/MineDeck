// Windows 安全中心（Defender）排除项（作者 12-05 定；草图 design-system/redesign/settings-storage.js、detail-net.js）：
// 「设置 → 存储位置」那一行（只有窗口版有）、联机页隧道报错里的「加入排除项…」。
// 加入、撤销本身是窗口宿主的事（cmd/minedeck/defender_windows.go）：这里在页面上注入假的 hostDefenderExclusion / hostDefenderTargets
// （helpers.js 的 defenderStub），记下调过什么，结果由用例自己经 window.__mdDefenderDone 交回去，或者经 window.__def.finish
// 让仿真后端照宿主的规矩算（POST /__mock/defender）；宿主做成了会写的配置记录用仿真后端的 defenderExclusion 摆。
"use strict";

const BASE = "D:\\MineDeck";
const TARGETS = [`${BASE}\\runtimes\\frpc`, `${BASE}\\cache\\frpc`, `${BASE}\\MineDeck.exe`];
const BLOCKED = "启动失败：frpc 被杀毒软件拦截（frp 等内网穿透程序常被误报为风险软件）。可将其加入 Windows 安全中心排除项后重新启动隧道；"
  + "如使用其他杀毒软件，请在该软件中将 frpc 所在文件夹设为信任。frpc 位于：D:\\MineDeck\\runtimes\\frpc\\openfrp，下载缓存位于：D:\\MineDeck\\cache\\frpc";
const netUrl = name => `#/inst/${encodeURIComponent(name)}/net`;

// 窗口版：假宿主的 window.__def.calls 记下点过的动作；busy 为 true 时回「上一次还没做完」
const withDefender = { host: true, defender: TARGETS };

const lineOf = page => page.evaluate(() => document.querySelector(".ss-db .ss-ds")?.textContent || "");
const done = (page, r) => page.evaluate(x => window.__mdDefenderDone(x), r);

module.exports = {
  "存储位置：浏览器里没有排除项那一行；窗口版加入、等确认、几种没做成、做成了、撤销没记下来": async t => {
    // 浏览器里打开（不是窗口版）：没有这一行，程序数据文件夹那一格照旧
    let page = await t.open("#/settings/storage");
    await page.waitForSelector(".ss");
    t.eq(await page.locator(".ss-db").count(), 0, "浏览器里不该有排除项那一行");

    page = await t.open("#/settings/storage", withDefender);
    await page.waitForSelector(".ss-db");
    t.eq(await lineOf(page), "未加入", "没加过时写「未加入」");
    t.eq((await page.textContent(".ss-def-btn")).trim(), "加入…", "没加过时键是「加入…」");
    await t.until(async () => {
      const tip = await page.getAttribute(".ss-def .ss-lb span", "data-tip") || "";
      return TARGETS.every(p => tip.includes(p)) && tip.includes("MineDeck 程序本身") && tip.includes("服务器、核心、模组与整合包仍照常扫描");
    }, "名字的悬停写出要加的三处（宿主给的）");

    // 点「加入…」：交给宿主，等系统确认时转圈、灰着，再点不会再交一次
    await page.click(".ss-def-btn");
    await t.until(async () => (await lineOf(page)) === "等待系统确认…", "点了以后写「等待系统确认…」");
    t.eq(await page.getAttribute(".ss-def-btn", "aria-disabled"), "true", "等确认时键灰着");
    await page.click(".ss-def-btn", { force: true });
    t.eq(await page.evaluate(() => window.__def.calls), ["add"], "等确认时再点不该再交给宿主");

    // 管理员确认未通过，不能推断用户的选择
    await done(page, { action: "add", kind: "cancelled", paths: TARGETS, msg: "未通过系统的管理员确认（选择了「否」，或确认已被取消）", detail: "x" });
    await t.until(async () => (await lineOf(page)) === "未加入：未通过管理员确认", () => lineOf(page));
    t.eq(await page.evaluate(() => document.querySelector(".ss-ds").classList.contains("is-warn")), false, "未通过确认时不标黄");
    t.eq(await page.getAttribute(".ss-def-btn", "aria-disabled"), null, "结果回来以后键又能点");

    // 加完核对没生效（单位的策略）：框里一句，原因、手动做的路径和原文在悬停
    await page.click(".ss-def-btn");
    await done(page, { action: "add", kind: "unapplied", paths: TARGETS, msg: "加入后核对，排除项中没有这些位置，可能受单位的策略管理",
      detail: "加入 Windows 安全中心的排除项：…\nPowerShell 退出码：24" });
    await t.until(async () => (await lineOf(page)) === "加入失败：未生效，可能受单位策略管理", () => lineOf(page));
    const tip = await page.getAttribute(".ss-ds", "data-tip") || "";
    t.ok(tip.includes("可能受单位的策略管理") && tip.includes("病毒和威胁防护 → 管理设置 → 排除项") && tip.includes("PowerShell 退出码：24"), "没生效的悬停：" + tip);
    t.eq(await page.evaluate(() => document.querySelector(".ss-ds").classList.contains("is-warn")), true, "没做成的标黄");

    // 做成了：宿主先写配置再交结果；写「已加入 · 时间」，键换成「撤销…」
    await page.click(".ss-def-btn");
    await t.state({ defenderExclusion: { paths: TARGETS, at: "2026-12-05T10:20:00Z" } });
    await done(page, { action: "add", kind: "ok", paths: TARGETS });
    await t.until(async () => /^已加入 · \d{4}-\d{2}-\d{2} \d{2}:\d{2}$/.test(await lineOf(page)), () => lineOf(page));
    await t.until(async () => (await page.textContent(".ss-def-btn")).trim() === "撤销…", "加入以后键是「撤销…」");

    // 撤销：系统里撤掉了、配置没记下来：照实写，这次运行里照撤掉以后的样子（键回到「加入…」）
    await page.click(".ss-def-btn");
    await t.until(async () => (await lineOf(page)) === "等待系统确认…", "撤销也先等系统确认");
    await done(page, { action: "remove", kind: "unsaved", paths: TARGETS, msg: "已从 Windows 安全中心撤销，但 MineDeck 未能记录：配置文件无法写入",
      detail: "已从 Windows 安全中心撤销，但 MineDeck 未能记录：配置文件无法写入\n原因：磁盘满了" });
    await t.until(async () => (await lineOf(page)) === "已撤销，但 MineDeck 未能记录", () => lineOf(page));
    t.eq((await page.textContent(".ss-def-btn")).trim(), "加入…", "撤销以后键回到「加入…」");
    t.eq(await page.evaluate(() => window.__def.calls), ["add", "add", "add", "remove"], "交给宿主的动作");
  },

  "存储位置：记着的是以前的位置只给撤销；宿主说上一次还没做完时接着等": async t => {
    await t.state({ defenderExclusion: { paths: ["C:\\Games\\MineDeck\\runtimes\\frpc", "C:\\Games\\MineDeck\\cache\\frpc", "C:\\Games\\MineDeck\\MineDeck.exe"], at: "2026-11-02T12:47:00Z" } });
    const page = await t.open("#/settings/storage", withDefender);
    await page.waitForSelector(".ss-db");
    await t.until(async () => (await lineOf(page)) === "当前排除项为旧位置", () => lineOf(page));
    t.eq((await page.textContent(".ss-def-btn")).trim(), "撤销…", "旧位置只给「撤销…」");
    t.ok((await page.getAttribute(".ss-ds", "data-tip") || "").includes("C:\\Games\\MineDeck\\cache\\frpc"), "悬停列出以前加的位置");

    const original = await page.getAttribute(".ss-ds", "data-tip");
    await page.click(".ss-def-btn");
    await done(page, { action: "remove", kind: "cancelled" });
    await t.until(async () => (await lineOf(page)).includes("未通过管理员确认"), "取消撤销旧位置");
    t.eq(await page.getAttribute(".ss-ds", "data-tip"), original, "旧位置路径仍可查看");
    await page.evaluate(() => { window.__def.busy = true; });
    await page.click(".ss-def-btn");
    await t.until(async () => (await lineOf(page)) === "等待系统确认…", "宿主回 busy 也接着等");
    await t.state({ defenderExclusion: null });
    await done(page, { action: "remove", kind: "ok", paths: [] });
    await t.until(async () => (await lineOf(page)) === "未加入", () => lineOf(page));
  },

  "存储位置：补加排除项失败或取消后仍能查看已加入和未加入的路径": async t => {
    await t.state({ defenderExclusion: { paths: [TARGETS[2]], at: "2026-12-06T01:20:00Z" } });
    const page = await t.open("#/settings/storage", withDefender);
    await t.until(async () => (await lineOf(page)) === "已加入 MineDeck.exe", "初始部分记录");
    const status = page.locator(".ss-ds");
    const original = await status.getAttribute("data-tip");
    for (const action of ["add", "remove"]) for (const kind of ["unapplied", "cancelled"]) {
      await page.click(action === "add" ? ".ss-def-btn" : ".ss-def-del");
      await t.until(async () => (await lineOf(page)) === "等待系统确认…", "等待系统确认");
      await done(page, { action, kind, paths: TARGETS, msg: "未生效", detail: "操作原文" });
      const failed = action === "add" ? "加入失败" : "撤销失败";
      await t.until(async () => (await lineOf(page)).includes(kind === "unapplied" ? failed : "未通过管理员确认"), "本次操作结论");
      if (kind === "cancelled") {
        const text = action === "add" ? "未补齐：未通过管理员确认" : "未撤销：未通过管理员确认";
        t.eq(await lineOf(page), text, "补加取消不表示此前的排除项未加入");
      }
      const tip = await status.getAttribute("data-tip");
      t.ok(tip?.includes(original), "保留原有的记录时间和分组路径");
      t.eq(tip.includes("操作原文"), kind === "unapplied", "仅在有失败详情时附上");
      t.ok(await page.isVisible(".ss-def-del") && await page.isVisible(".ss-def-btn"), "仍可补加或撤销");
      await page.focus(".ss-def-btn");
      await page.keyboard.press(process.platform === "darwin" && process.env.PW_ENGINE === "webkit" ? "Alt+Shift+Tab" : "Shift+Tab");
      t.ok(await status.evaluate(el => document.activeElement === el), "键盘可聚焦路径说明");
    }
    await page.click(".ss-def-btn");
    await page.evaluate(() => window.__def.finish());
    await t.until(async () => (await lineOf(page)).startsWith("已加入 · "), "补加成功");
    t.ok(!await status.getAttribute("data-tip"), "成功后清除旧记录和失败详情");
  },

  "存储位置：只加了一部分时照实写加了哪些，「加入…」补上没加的、「撤销…」撤掉记着的全部；联机页跳过来光标落在「加入…」上；有一处是旧位置照旧只给撤销": async t => {
    // 那一行眼下的样子：状态那一句、它的悬停，主键和「撤销…」那颗（藏着是 null）的字、灰没灰、转没转、悬停
    const look = page => page.evaluate(() => {
      const b = s => { const e = document.querySelector(s); return e && !e.hidden ? { t: e.textContent.trim(), off: e.getAttribute("aria-disabled") === "true", spin: !!e.querySelector(".k-spin"), tip: e.dataset.tip || "" } : null; };
      const ln = document.querySelector(".ss-ds");
      return { line: ln.textContent, tip: ln.dataset.tip || "", btn: b(".ss-def-btn"), del: b(".ss-def-del") };
    });
    const FILL = "以管理员身份补上未加入的位置（将弹出系统确认窗口）", DEL = "从排除项中移除（将弹出系统确认窗口）";

    // 只加了 MineDeck.exe（引导页上只开了第一条）
    await t.state({ defenderExclusion: { paths: [TARGETS[2]], at: "2026-12-06T01:20:00Z" } });
    let page = await t.open("#/settings/storage", withDefender);
    await page.waitForSelector(".ss-db");
    await t.until(async () => (await lineOf(page)) === "已加入 MineDeck.exe", () => lineOf(page));
    let v = await look(page);
    t.eq([v.btn, v.del], [{ t: "加入…", off: false, spin: false, tip: FILL }, { t: "撤销…", off: false, spin: false, tip: DEL }], "只加了一部分时两颗键");
    t.ok(/^已加入（\d{4}-\d{2}-\d{2} \d{2}:\d{2}）：\nD:\\MineDeck\\MineDeck\.exe（MineDeck 程序本身）\n未加入：\nD:\\MineDeck\\runtimes\\frpc（frpc 程序）\nD:\\MineDeck\\cache\\frpc（frpc 下载缓存）$/.test(v.tip),
      "悬停分已加入、未加入列出完整路径，时间在第一行：" + v.tip);
    const fit = await page.evaluate(() => { const e = document.querySelector(".ss-ds"); return e.scrollWidth <= e.clientWidth; });
    t.ok(fit, "框里那一句放得下（两颗键）");

    // 「加入…」：不分组交给宿主（宿主在记着的上面补齐），等系统确认时这一颗转圈、两颗都灰着
    await page.click(".ss-def-btn");
    await t.until(async () => (await lineOf(page)) === "等待系统确认…", () => lineOf(page));
    v = await look(page);
    t.eq([v.btn.spin, v.btn.off, v.del.spin, v.del.off], [true, true, false, true], "点的那颗转圈，两颗都灰着");
    t.eq(await page.evaluate(() => window.__def.calls), ["add"], "补加不分组");
    await page.evaluate(() => window.__def.finish());
    await t.until(async () => /^已加入 · \d{4}-\d{2}-\d{2} \d{2}:\d{2}$/.test(await lineOf(page)), () => lineOf(page));
    await t.until(async () => (await look(page)).del === null, "补齐以后只剩「撤销…」");
    t.eq((await look(page)).btn, { t: "撤销…", off: false, spin: false, tip: DEL }, "补齐以后主键是「撤销…」");
    t.eq(t.mock.state.config.defenderExclusion.paths, TARGETS, "记录合起来是三处");

    // 只加了 frpc 的两个文件夹（引导页上只开了第二条）：「撤销…」撤掉记着的全部
    await t.state({ defenderExclusion: { paths: TARGETS.slice(0, 2), at: "2026-12-06T01:20:00Z" } });
    page = await t.open("#/settings/storage", withDefender);
    await page.waitForSelector(".ss-db");
    await t.until(async () => (await lineOf(page)) === "已加入 frpc 文件夹", () => lineOf(page));
    await page.click(".ss-def-del");
    await t.until(async () => (await lineOf(page)) === "等待系统确认…", () => lineOf(page));
    v = await look(page);
    t.eq([v.btn.spin, v.btn.off, v.del.spin, v.del.off], [false, true, true, true], "点的是「撤销…」：它转圈");
    t.eq(await page.evaluate(() => window.__def.calls), ["remove"], "撤销交给宿主");
    t.eq((await page.evaluate(() => window.__def.finish())).paths, TARGETS.slice(0, 2), "撤的是记着的那两处");
    await t.until(async () => (await lineOf(page)) === "未加入", () => lineOf(page));
    v = await look(page);
    t.eq([v.btn && v.btn.t, v.del], ["加入…", null], "撤销以后只剩「加入…」");

    // 联机页 frpc 被拦下时跳过来：光标落在「加入…」上（补上 frpc 那组）
    await t.state({ defenderExclusion: { paths: [TARGETS[2]], at: "2026-12-06T01:20:00Z" }, accounts: { openfrp: { state: "connected" } }, tunnel: { id: "t1", running: false, lastError: BLOCKED } });
    page = await t.open(netUrl("生存服 · 朋友"), withDefender);
    await page.waitForSelector(".nt-bound .nt-card .nt-err-bar:not([hidden]) .nt-av-btn:not([hidden])");
    await page.click(".nt-card .nt-av-btn");
    await page.waitForSelector(".ss-db.is-flash");
    await t.until(() => page.evaluate(() => document.activeElement?.classList.contains("ss-def-btn") && document.activeElement.textContent.trim() === "加入…"),
      "光标落到「加入…」上");

    // 记着的有一处不在现在三处里（程序挪过地方）：照旧是旧位置，只给「撤销…」
    await t.state({ defenderExclusion: { paths: [TARGETS[0], "C:\\Games\\MineDeck\\MineDeck.exe"], at: "2026-11-02T12:47:00Z" } });
    page = await t.open("#/settings/storage", withDefender);
    await page.waitForSelector(".ss-db");
    await t.until(async () => (await lineOf(page)) === "当前排除项为旧位置", () => lineOf(page));
    v = await look(page);
    t.eq([v.btn && v.btn.t, v.del], ["撤销…", null], "旧位置只给「撤销…」");
  },

  "联机：frpc 被杀毒软件拦下时报错条给「加入排除项…」，点了跳到存储位置那一行闪两下；别的报错和浏览器里没有这颗键": async t => {
    // 原因放得下时不截、不重复进悬停；太长的截成三行，全文进悬停。要看整宽的游戏隧道那块：#48 起装得了 Simple Voice Chat 的核心
    // 语音卡一直在（游戏隧道那块只剩半宽），这里把这台换成装不了的原版
    const LONG = BLOCKED.replace("openfrp", "openfrp" + "\\很长很长的文件夹名字".repeat(16));
    await t.state({ accounts: { openfrp: { state: "connected" } }, tunnel: { id: "t1", running: false, lastError: LONG }, inst: { name: "生存服 · 朋友", core: "vanilla" } });
    let page = await t.open(netUrl("生存服 · 朋友"), withDefender);
    await page.waitForSelector(".nt-bound .nt-card .nt-err-bar:not([hidden])");
    await t.until(async () => (await page.getAttribute(".nt-card .nt-err-txt", "data-tip")) === LONG, "截掉的全文进悬停");
    const lines = await page.evaluate(() => { const e = document.querySelector(".nt-card .nt-err-txt"); return Math.round(e.clientHeight / parseFloat(getComputedStyle(e).lineHeight)); });
    t.eq(lines, 3, "原因最多三行");

    await t.state({ tunnel: { id: "t1", lastError: BLOCKED } });
    page = await t.open(netUrl("生存服 · 朋友"), withDefender);
    await page.waitForSelector(".nt-bound .nt-card .nt-err-bar:not([hidden])");
    t.eq(await page.locator(".nt-card .nt-av-btn:visible").count(), 1, "frpc 被拦下时给「加入排除项…」");
    t.eq(await page.getAttribute(".nt-card .nt-err-txt", "data-tip"), null, "放得下的原因不重复进悬停");

    await page.click(".nt-card .nt-av-btn");
    await t.until(() => page.evaluate(() => location.hash === "#/settings/storage"), "点了跳到「设置 → 存储位置」");
    await page.waitForSelector(".ss-db.is-flash");
    await t.until(() => page.evaluate(() => document.activeElement?.classList.contains("ss-def-btn")), "光标落到「加入…」上");
    t.eq(await page.evaluate(() => window.__def.calls), [], "跳过去不替用户点「加入…」");

    // 别的报错：没有这颗键
    await t.state({ tunnel: { id: "t1", lastError: "frpc 报错：proxy name [x] is already in use" } });
    page = await t.open(netUrl("生存服 · 朋友"), withDefender);
    await page.waitForSelector(".nt-bound .nt-card .nt-err-bar:not([hidden])");
    t.eq(await page.locator(".nt-card .nt-av-btn:visible").count(), 0, "别的报错不给入口");

    // 浏览器里（不是窗口版）：报错照旧，没有这颗键
    await t.state({ tunnel: { id: "t1", lastError: BLOCKED } });
    page = await t.open(netUrl("生存服 · 朋友"));
    await page.waitForSelector(".nt-bound .nt-card .nt-err-bar:not([hidden])");
    t.eq(await page.locator(".nt-av-btn").count(), 0, "浏览器里没有入口");
  },

  "联机：自建 frps 开关关着时报错条照样看得清、悬停看全文，「加入排除项…」跳到存储位置、不拨开开关；打开以后才失败的也补上报错条": async t => {
    // 自建 frps 第一次「保存并连接」就被拦下：隧道留着、没跟随启动，再进这一页时开关是关着的（整块变暗、点哪儿都是拨开开关），报错条照样在
    const LONG = BLOCKED.replace("openfrp", "custom" + "\\很长很长的文件夹名字".repeat(16));
    const custom = { id: "tun-frps", provider: "custom", name: "机械动力整合包-frps", remotePort: 25566, localPort: 25566,
      boundInstance: "机械动力整合包", purpose: "game", proto: "tcp", running: false, autoStart: false };
    await t.state({ stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } }, tunnels: [{ ...custom, lastError: LONG }] });
    let page = await t.open(netUrl("机械动力整合包"), withDefender);
    await page.waitForSelector(".np-frpp .nt-err-bar:not([hidden]) .nt-av-btn:not([hidden])");
    t.eq(await page.locator(".np-frpp .k-sw").getAttribute("aria-checked"), "false", "没跟随启动、没在跑：开关关着");
    // 看到的浓淡：从这一样往上乘到自建 frps 那一块
    const seen = sel => page.evaluate(s => {
      let k = 1;
      for (let e = document.querySelector(s); e; e = e.parentElement) {
        k *= +getComputedStyle(e).opacity;
        if (e.classList.contains("np-frpp")) break;
      }
      return k;
    }, sel);
    await t.until(async () => (await seen(".np-frpp .nt-err-bar")) === 1, async () => "报错条不该跟着变暗：" + await seen(".np-frpp .nt-err-bar"));
    t.ok((await seen(".np-frpp .nt-frps-meta")) < 1, "状态那一行照旧跟着开关变暗");

    // 截掉的全文：鼠标停在原因上，悬停里是全文（不是整块的「点击开启」）
    const txt = await page.locator(".np-frpp .nt-err-txt").boundingBox();
    await page.mouse.move(txt.x + txt.width / 2, txt.y + txt.height / 2);
    await page.waitForSelector(".k-tip.is-on");
    await t.until(async () => (await page.textContent(".k-tip")) === LONG, async () => "悬停应是报错全文：" + await page.textContent(".k-tip"));

    // 点「加入排除项…」：跳到存储位置那一行闪两下，开关一直没拨开（点在键上，不穿到外面那一块）
    await page.evaluate(() => {
      const p = document.querySelector(".np-frpp");
      window.__frpsOn = false;
      new MutationObserver(() => { if (p.classList.contains("is-on")) window.__frpsOn = true; }).observe(p, { attributes: true, attributeFilter: ["class"] });
    });
    const av = await page.locator(".np-frpp .nt-av-btn").boundingBox();
    await page.mouse.click(av.x + av.width / 2, av.y + av.height / 2);
    await t.until(() => page.evaluate(() => location.hash === "#/settings/storage"), async () => "点了应跳到「设置 → 存储位置」，现在是 "
      + await page.evaluate(() => location.hash + (window.__frpsOn ? "，开关被拨开了" : "")));
    t.eq(await page.evaluate(() => window.__frpsOn), false, "点键不拨开开关");
    await page.waitForSelector(".ss-db.is-flash");

    // 打开时没在跑、也没报错（没有状态行和报错条），之后在别处启动失败：3 秒一次的刷新就地补上，报错清掉以后再拿掉
    await t.state({ tunnels: [{ ...custom }] });
    page = await t.open(netUrl("机械动力整合包"), withDefender);
    await page.waitForSelector(".np-frpp .np-frps-foot");
    t.eq(await page.locator(".np-frpp .nt-frps-extra").count(), 0, "打开时没有状态行和报错条");
    await t.state({ tunnel: { id: "tun-frps", lastError: BLOCKED.replace("openfrp", "custom") } });
    await t.until(async () => (await page.locator(".np-frpp .nt-err-bar:not([hidden]) .nt-av-btn:not([hidden])").count()) === 1, "之后才有的报错要补上报错条和入口", 9000);
    t.eq((await page.textContent(".np-frpp .nt-frps-meta")).replace(/\s+/g, ""), "连接失败·未跟随服务器启动", "状态行一起补上");
    await t.state({ tunnel: { id: "tun-frps", lastError: "" } });
    await t.until(async () => (await page.locator(".np-frpp .nt-frps-extra").count()) === 0, "报错清掉、没在跑：状态行和报错条一起拿掉（同重新打开）", 9000);
  },
};
