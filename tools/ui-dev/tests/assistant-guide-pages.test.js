// AI 助手的引导卡只在目标页存在时给「前往」（issue #284）。
// 各核心有哪些页面的对照表在 guide-pages.json，后端的 internal/assistant/guide_access_test.go 也照它核对。
"use strict";
const { missing } = require("./guide-pages.json");

const AI_ON = { preset: "claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com", model: "claude-sonnet-4-5", key: "sk-ant-test-key" };
const PAGES = ["console", "players", "net", "world.backups", "world.map", "addons", "tasks", "files", "settings.common", "settings.jvm", "settings.raw",
  "settings.proxy", "ext.gameai", "ext.companion", "ext.music"].map(x => "instance." + x);
const VANILLA = "原版快照测试", FORGE = "机械动力整合包", PROXY = "群组代理";

async function open(t, hash = "#/", o = {}) {
  await t.state({ ai: AI_ON });
  const page = await t.open(hash, { reducedMotion: "reduce", ...o });
  await page.waitForSelector("#assistant-root", { state: "attached" });
  await page.click('[data-dock="ai"]');
  await t.until(() => page.locator(".as-dw:not([hidden])").isVisible(), "抽屉应打开");
  await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话事件流应就绪");
  return page;
}

// 往对话里放几张引导卡：[目标编号, 服务器]，卡片编号按次序是 g0、g1……
let round = 0;
async function show(t, guides) {
  const s = t.mock.state.asst.sessions[0], prefix = `r${++round}_`;
  const session = (await (await fetch(t.url(`/api/assistant/sessions/${s.id}`), { headers: { "X-Token": "mock" } })).json()).data;
  session.waiting = s.waiting = true;
  session.items = s.items = [{
    id: "i" + round, kind: "assistant",
    tools: guides.map(([target, inst], i) => ({
      id: prefix + i, name: "ui_guide", op: "ui.guide", status: "pending", level: "R",
      proposal: { id: prefix + i, kind: "guide", guide: { target, inst, label: "页面 " + target, instruction: "请核对设置。" } },
    })),
  }];
  s.next = Math.max(s.next || 0, 1000);
  for (const stream of s.subs) stream.write(`data: ${JSON.stringify({ type: "session", session })}\n\n`);
  const cards = guides.map((_, i) => t.page.locator(`[data-pid="${prefix}${i}"]`));
  await t.until(() => cards.at(-1).isVisible(), "应显示引导卡");
  return cards;
}
const link = card => card.locator('a:has-text("前往")');
const hash = page => page.evaluate(() => decodeURIComponent(location.hash));

// 打不开：没有「前往」和「已完成」，写明原因，仍能跳过
async function blocked(t, card, why, what) {
  await t.until(async () => (await card.innerText()).includes(why), `${what}：应写明「${why}」`);
  t.eq([await link(card).isVisible(), await card.getByText("已完成", { exact: true }).isVisible(), await card.getByText("跳过", { exact: true }).isVisible()],
    [false, false, true], `${what}：不给「前往」和「已完成」，能跳过`);
}
// 打得开：点了以后落在那一页，没有被转到别处
async function lands(t, card, want, nav, what) {
  await t.until(() => link(card).isVisible(), `${what}：应能前往`);
  await link(card).click();
  await t.until(async () => (await hash(t.page)) === want && await t.page.locator(nav).count() === 1, `${what}：应停在 ${want}`);
}

module.exports = {
  "原版服务器没有模组和代理配置页，代理端没有玩家和世界页：引导卡写明原因，不给「前往」；有这些页面的服务器能到达": async t => {
    const page = await open(t);
    const [addons, proxyCfg, players] = await show(t, [["instance.addons", VANILLA], ["instance.settings.proxy", VANILLA], ["instance.players", PROXY]]);
    await blocked(t, addons, "原版服务器不能安装模组或插件", "原版的模组页");
    await blocked(t, proxyCfg, "仅代理端提供「代理配置」", "原版的代理配置");
    await blocked(t, players, "代理端没有此页面", "代理端的玩家页");
    t.eq(await hash(page), "#/", "没有换页");

    t.mock.state.instances.find(i => i.name === FORGE).core = "neoforge";
    let [card] = await show(t, [["instance.addons", FORGE]]);
    await lands(t, card, `#/inst/${FORGE}/addons`, '.in-tab.is-on[data-tab="addons"]', "NeoForge 的模组页");
    [card] = await show(t, [["instance.settings.proxy", PROXY]]);
    await lands(t, card, `#/inst/${PROXY}/settings/proxy`, '.in-sub.is-on[data-sub="proxy"]', "代理端的代理配置");
  },

  "云服务器只在本机的 Windows 窗口里能前往：Mac 窗口和本机浏览器写明原因": async t => {
    const why = "云服务器仅在本机的 Windows 窗口中提供";
    await open(t, "#/", { host: true });
    let [card] = await show(t, [["settings.cloud"]]);
    await lands(t, card, "#/settings/cloud", '.st-nav-item.is-on[data-sec="cloud"]', "Windows 窗口");

    await t.state({ platform: "darwin" });
    await open(t, "#/", { host: "mac" });
    [card] = await show(t, [["settings.cloud"]]);
    await blocked(t, card, why, "Mac 窗口");

    await t.state({ platform: "windows" });
    await open(t);
    [card] = await show(t, [["settings.cloud"]]);
    await blocked(t, card, why, "本机浏览器");
  },

  "点「前往」时按最新状态再判断：换了核心、删了服务器的旧卡片留在原处写明原因，服务器刚建好的照常能前往": async t => {
    const page = await open(t);
    const [core, gone] = await show(t, [["instance.addons", FORGE], ["instance.console", PROXY]]);
    await t.until(async () => await link(core).isVisible() && await link(gone).isVisible(), "生成时都能前往");
    // 界面上的列表还是旧的：只改后端，不等它刷新
    await page.route("**/api/instances", async route => {
      const r = await route.fetch(), body = await r.json();
      body.data = body.data.filter(i => i.name !== PROXY).map(i => (i.name === FORGE ? { ...i, core: "vanilla" } : i));
      await route.fulfill({ response: r, json: body });
    });
    await link(core).click();
    await blocked(t, core, "原版服务器不能安装模组或插件", "核心换成原版");
    await link(gone).click();
    await blocked(t, gone, "服务器不存在", "服务器已删除");
    t.eq(await hash(page), "#/", "没有换页");

    await page.unroute("**/api/instances");
    const made = { ...t.mock.state.instances.find(i => i.name === FORGE), name: "刚建好的服", core: "neoforge" };
    t.mock.state.instances.push(made);
    const [fresh] = await show(t, [["instance.addons", made.name]]);
    await lands(t, fresh, `#/inst/${made.name}/addons`, '.in-tab.is-on[data-tab="addons"]', "刚建好的服务器");
  },

  "窄屏上抽屉铺满整屏：点「前往」时目标已经没有了，抽屉不收起、原因看得见；能去的收起抽屉并换页": async t => {
    const page = await open(t, "#/", { viewport: { width: 390, height: 800 } });
    const drawer = page.locator(".as-dw");
    const [gone] = await show(t, [["instance.addons", FORGE]]);
    await t.until(() => link(gone).isVisible(), "生成时能前往");
    const inst = t.mock.state.instances.find(i => i.name === FORGE), core = inst.core;
    inst.core = "vanilla";
    await link(gone).click();
    await blocked(t, gone, "原版服务器不能安装模组或插件", "核心换成原版");
    t.ok(await gone.getByText("原版服务器不能安装模组或插件").isVisible(), "原因留在眼前");
    t.eq([await drawer.isVisible(), await hash(page)], [true, "#/"], "抽屉还开着，没有换页");

    inst.core = core;
    const [card] = await show(t, [["instance.addons", FORGE]]);
    await lands(t, card, `#/inst/${FORGE}/addons`, ".pg:not([inert])", "窄屏的模组页");
    await t.until(() => drawer.isHidden(), "换页以后抽屉收起");
  },

  "引导卡给不给「前往」和服务器页左侧实际有的标签一致：所有核心、所有页面对照 guide-pages.json": async t => {
    const page = await open(t);
    const base = t.mock.state.instances[0], proxies = ["velocity", "waterfall"];
    t.mock.state.instances = Object.keys(missing).map(core => ({ ...base, name: core, core, kind: proxies.includes(core) ? "proxy" : "game" }));
    await page.evaluate(async () => { await (await import("/js/core/data.js")).servers.refresh(true); });
    for (const core of Object.keys(missing)) {
      const want = PAGES.filter(p => !missing[core].includes(p));
      t.eq(await page.evaluate(async name => {
        const { tabsOf } = await import("/js/pages/inst/index.js"), { servers } = await import("/js/core/data.js");
        return tabsOf(servers.value.find(s => s.name === name)).flatMap(x => (x.subs ? x.subs.map(([sub]) => `instance.${x.id}.${sub}`) : ["instance." + x.id]));
      }, core).then(list => PAGES.filter(p => list.includes(p))), want, `${core}：左侧的标签`);
      const cards = await show(t, PAGES.map(p => [p, core]));
      const got = [];
      for (const [i, card] of cards.entries()) if (await link(card).isVisible()) got.push(PAGES[i]);
      t.eq(got, want, `${core}：能前往的页面`);
    }
  },
};
