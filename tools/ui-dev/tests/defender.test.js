// Windows 安全中心（Defender）排除项（作者 12-05 定；草图 design-system/redesign/settings-storage.js、detail-net.js）：
// 「设置 → 存储位置」那一行（只有窗口版有）、联机页隧道报错里的「加入排除项…」。
// 加入、撤销本身是窗口宿主的事（cmd/minedeck/defender_windows.go）：这里在页面上注入假的 hostDefenderExclusion / hostDefenderTargets，
// 记下调过什么，结果由用例自己经 window.__mdDefenderDone 交回去；宿主做成了会写的配置记录用仿真后端的 defenderExclusion 摆。
"use strict";

const BASE = "D:\\MineDeck";
const TARGETS = [`${BASE}\\runtimes\\frpc`, `${BASE}\\cache\\frpc`, `${BASE}\\MineDeck.exe`];
const BLOCKED = "启动失败：frpc 被杀毒软件拦截（frp 等内网穿透程序常被误报为风险软件）。可将其加入 Windows 安全中心排除项后重新启动隧道；"
  + "如使用其他杀毒软件，请在该软件中将 frpc 所在文件夹设为信任。frpc 位于：D:\\MineDeck\\runtimes\\frpc\\openfrp";
const netUrl = name => `#/inst/${encodeURIComponent(name)}/net`;

// 假宿主：window.__def.calls 记下点过的动作；busy 为 true 时回「上一次还没做完」
function defenderStub(targets) {
  window.__def = { calls: [], busy: false };
  window.hostDefenderTargets = async () => targets;
  window.hostDefenderExclusion = async action => {
    if (action !== "add" && action !== "remove") throw new Error("不认识的动作");
    window.__def.calls.push(action);
    return window.__def.busy ? "busy" : "started";
  };
}
const withDefender = { host: true, setup: ctx => ctx.addInitScript(defenderStub, TARGETS) };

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

    // 在确认窗口里选了「否」：照实写，不标黄
    await done(page, { action: "add", kind: "cancelled", paths: TARGETS, msg: "未通过系统的管理员确认（选择了「否」，或确认已被取消）", detail: "x" });
    await t.until(async () => (await lineOf(page)) === "未加入：在系统确认窗口中选择了「否」", () => lineOf(page));
    t.eq(await page.evaluate(() => document.querySelector(".ss-ds").classList.contains("is-warn")), false, "选了「否」不标黄");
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

    await page.evaluate(() => { window.__def.busy = true; });
    await page.click(".ss-def-btn");
    await t.until(async () => (await lineOf(page)) === "等待系统确认…", "宿主回 busy 也接着等");
    await t.state({ defenderExclusion: null });
    await done(page, { action: "remove", kind: "ok", paths: [] });
    await t.until(async () => (await lineOf(page)) === "未加入", () => lineOf(page));
  },

  "联机：frpc 被杀毒软件拦下时报错条给「加入排除项…」，点了跳到存储位置那一行闪两下；别的报错和浏览器里没有这颗键": async t => {
    // 原因放得下时不截、不重复进悬停；太长的截成三行，全文进悬停（这台没有语音隧道，游戏隧道那块是整宽的）
    const LONG = BLOCKED.replace("openfrp", "openfrp" + "\\很长很长的文件夹名字".repeat(16));
    await t.state({ accounts: { openfrp: { state: "connected" } }, tunnel: { id: "t1", running: false, lastError: LONG } });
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
};
