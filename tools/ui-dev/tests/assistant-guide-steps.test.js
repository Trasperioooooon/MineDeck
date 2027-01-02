// AI 助手引导卡上的步骤（issue #283）：核对过的入口由程序给出步骤，并和真的界面对得上；模型自己写的标明没有核实。
// 入口清单是后端用的那一份。这里失败，多半是界面改了、清单没有跟着改。
"use strict";
const entries = require("../../../internal/assistant/guide_entries.json");

const AI_ON = { preset: "claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com", model: "claude-sonnet-4-5", key: "sk-ant-test-key" };
const SNOWING = ctx => ctx.addInitScript(() => { window.__MD_SEASON = "snow"; });
const entry = id => entries.find(e => e.id === id);
const byEntry = id => ({ target: entry(id).page, entry: id, label: entry(id).where, instruction: entry(id).steps });

async function open(t, hash = "#/", o = {}) {
  await t.state({ ai: AI_ON });
  const page = await t.open(hash, { reducedMotion: "reduce", ...o });
  await page.waitForSelector("#assistant-root", { state: "attached" });
  await page.click('[data-dock="ai"]');
  await t.until(() => page.locator(".as-dw:not([hidden])").isVisible(), "抽屉应打开");
  await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话事件流应就绪");
  return page;
}

// 往对话里放一张引导卡
let round = 0;
async function show(t, guide) {
  const s = t.mock.state.asst.sessions[0], id = "gs_" + ++round;
  const session = (await (await fetch(t.url(`/api/assistant/sessions/${s.id}`), { headers: { "X-Token": "mock" } })).json()).data;
  session.waiting = s.waiting = true;
  session.items = s.items = [{ id: "i" + id, kind: "assistant", tools: [{
    id, name: "ui_guide", op: "ui.guide", status: "pending", level: "R", proposal: { id, kind: "guide", guide },
  }] }];
  s.next = Math.max(s.next || 0, 1000);
  for (const stream of s.subs) stream.write(`data: ${JSON.stringify({ type: "session", session })}\n\n`);
  const card = t.page.locator(`[data-pid="${id}"]`);
  await t.until(() => card.isVisible(), "应显示引导卡");
  return card;
}
const buttons = card => card.locator(".as-acts > *").evaluateAll(els => els.filter(e => e.offsetParent).map(e => e.textContent));
const hash = page => page.evaluate(() => decodeURIComponent(location.hash));
const NONE = "当前没有飘雪开关，仅窗口版在适用季节提供。";

module.exports = {
  "模型自己写的步骤标明没有核实，核对过的入口不标；步骤只按文字显示": async t => {
    await open(t);
    const text = "请点设置，隧道里的详情 <b>查看日志</b>。";
    let card = await show(t, { target: "settings.tunnels", label: "设置 → 内网穿透", instruction: text });
    t.ok((await card.innerText()).includes("AI 说明（未核实）：" + text), "模型写的步骤要标明");
    card = await show(t, byEntry("tunnel.log"));
    const shown = await card.innerText();
    t.ok(shown.includes(entry("tunnel.log").steps) && !shown.includes("未核实"), "程序给出的步骤照原样显示：" + shown);
  },

  "飘雪开关：窗口版在适用的日子能照步骤找到并关掉，「设置 → 外观」里没有；日子没到、浏览器里写明没有": async t => {
    const page = await open(t, "#/settings/appearance", { host: true, setup: SNOWING });
    await page.waitForSelector(".tb-snow");
    const pane = await page.locator(".st-page").innerText();
    t.ok(!/飘雪|雪花/.test(pane), "外观页没有飘雪开关，清单里的说明才成立");
    const card = await show(t, byEntry("window.snow"));
    t.ok((await card.innerText()).includes(entry("window.snow").steps), "步骤由程序给出");
    t.eq(await buttons(card), ["跳过", "前往", "已完成"], "可以前往首页");
    await card.getByText("前往", { exact: true }).click();
    await t.until(async () => (await hash(page)) === "#/", "应回到首页");
    // 照步骤做：标题栏右侧的雪花键
    const at = await page.evaluate(() => {
      const bar = document.getElementById("titlebar").getBoundingClientRect(), b = document.querySelector("#titlebar .tb-snow").getBoundingClientRect();
      return (b.left - bar.left) / bar.width;
    });
    t.ok(at > 0.5, "雪花键在标题栏右侧");
    await page.click(".tb-snow");
    t.eq(await page.evaluate(() => [document.querySelector(".tb-snow").dataset.tip, localStorage.getItem("amh_snow")]), ["开启飘雪", "off"], "关掉并记在本机");

    for (const [what, o] of [["日子没到的窗口", { host: true }], ["浏览器", { setup: SNOWING }]]) {
      await open(t, "#/", o);
      const none = await show(t, byEntry("window.snow"));
      const text = await none.innerText();
      t.ok(text.includes(NONE) && !text.includes(entry("window.snow").steps), `${what}：写明没有开关，不给步骤：${text}`);
      t.eq(await buttons(none), ["跳过"], `${what}：不给「前往」和「已完成」`);
    }
  },

  "隧道日志：已绑定和未绑定的隧道在「全部隧道」里都有「日志」，联机页的菜单里也能打开，和清单里的说明一致": async t => {
    const page = await open(t);
    const { steps, limits } = entry("tunnel.log");
    for (const word of ["全部隧道", "日志"]) t.ok(steps.includes(`「${word}」`), `步骤里应写「${word}」`);
    for (const word of ["已绑定和未绑定服务器的隧道都有「日志」按钮", "「联机」页", "「查看日志」"]) t.ok(limits.includes(word), `说明里应写明：${word}`);
    const card = await show(t, byEntry("tunnel.log"));
    await card.getByText("前往", { exact: true }).click();
    await t.until(async () => (await hash(page)) === "#/settings/tunnels" && await page.locator(".stn-row").count() === 2, "应到「设置 → 内网穿透」");
    t.eq(await page.locator(".stn-tt").innerText(), "全部隧道", "这一栏的标题");
    await t.until(() => page.locator(".as-dw").isHidden(), "去设置页时抽屉收起，不盖住行尾的按钮");

    // 照步骤做：找到这条隧道，点这一行的「日志」
    const log = page.locator(".stn-lg");
    for (const [id, what] of [["t2", "未绑定"], ["t1", "已绑定"]]) {
      const btn = page.locator(`.stn-row[data-t="${id}"] [data-a="log"]`);
      t.eq(await btn.getAttribute("data-tip"), "日志", `${what}的有「日志」`);
      await btn.click();
      await t.until(async () => await log.count() === 1 && await log.getAttribute("data-lg") === id, `${what}的应打开自己的日志`);
      await log.locator('[data-a="back"]').click();
      await t.until(async () => await log.count() === 0, "日志应收起");
    }

    // 说明里的另一个入口：联机页隧道卡片的「···」
    await page.evaluate(() => { location.hash = "#/inst/" + encodeURIComponent("生存服 · 朋友") + "/net"; });
    t.eq(await page.locator('.in-tab[data-tab="net"]').innerText(), "联机", "这一页的名称");
    await page.click('.nt-card-acts button[aria-label="更多隧道操作"]');
    await page.click('#menus .k-menu-it:has-text("查看日志")');
    await t.until(async () => await log.count() === 1 && await log.getAttribute("data-lg") === "t1", "菜单应打开同一条隧道的日志");
  },
};
