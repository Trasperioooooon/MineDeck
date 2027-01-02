// 按键的忙碌反馈（js/kit/busy.js，MASTER 第 5 节「反馈」）：各页的刷新键逐个过一遍，要等后端的操作键、区域第一次加载也逐个过。
// 图标在不在转一律量角度（t.turned），不查 class：动画被取消以后 class 还在。
"use strict";

const S = "生存服 · 朋友", PACK = "机械动力整合包";
const inst = (name, sub) => `#/inst/${encodeURIComponent(name)}/${sub}`;
const CONNECTED = { accounts: { openfrp: { state: "connected" }, natfrp: { state: "connected" } } };

// gate.wait 等待用例放行，gate.ms 指定额外延迟。gate.hits 记录请求次数，gate.fail 模拟请求失败。
function gateOf(re) {
  const gate = { ms: 0, hits: 0, fail: false, wait: null };
  gate.setup = ctx => ctx.route(u => re.test(decodeURIComponent(u.pathname + u.search)), async r => {
    gate.hits++;
    if (gate.wait) await gate.wait;
    if (gate.ms) await new Promise(ok => setTimeout(ok, gate.ms));
    await (gate.fail ? r.abort() : r.continue()).catch(() => { /* 页面已经走开 */ });
  });
  return gate;
}

// 刷新类的键。sel 是键，re 是它发的请求；one 是点一次发几个；before 是点得到以前要做的事；bad 是请求一直失败（成了的话键就没了）
const KEYS = {
  "手机远程管理 · 在线设备": { hash: "#/settings/remote", sel: '[aria-label="刷新在线设备"]', re: /\/api\/auth\/(sessions|audit)$/, one: 2 },
  "手机远程管理 · 登录记录": { hash: "#/settings/remote", sel: '[aria-label="刷新登录记录"]', re: /\/api\/auth\/(sessions|audit)$/, one: 2 },
  "玩家": { hash: inst(S, "players"), sel: '[aria-label="刷新玩家列表"]', re: /\/players$/ },
  "插件": { hash: inst(S, "addons"), sel: '[aria-label="刷新已安装列表"]', re: /\/addons\?.*fresh=1/ },
  "文件": { hash: inst(S, "files"), sel: '[aria-label="刷新"]', re: /\/files\?path=/ },
  "联机 · 虚拟局域网": { hash: inst(PACK, "net"), sel: '[aria-label="重新检测"]', re: /\/api\/net\/interfaces$/ },
  "联机 · 节点列表": {
    hash: inst(PACK, "net"), state: CONNECTED, sel: '[aria-label="刷新节点列表"]', re: /\/api\/accounts\/openfrp\/nodes\?refresh=1/,
    before: page => page.click('[data-via="openfrp"]'),
  },
  "音乐共享 · 音源": { hash: inst(PACK, "ext/music"), sel: '[aria-label="刷新音源列表"]', re: /\/api\/music\/sources$/ },
  "导入地图 · 启动器存档": {
    hash: "#/import/map", sel: '[aria-label="重新扫描启动器存档"]', re: /\/api\/world\/launchers$/,
    before: page => page.click('button:has-text("从启动器中查找")'),
  },
  "内网穿透 · OpenFrp 概览": { hash: "#/settings/tunnels", state: CONNECTED, sel: '[aria-label="刷新 OpenFrp 账户和隧道"]', re: /\/openfrp\/overview\?refresh=1/ },
  "内网穿透 · 樱花穿透概览": { hash: "#/settings/tunnels", state: CONNECTED, sel: '[aria-label="刷新樱花穿透账户和隧道"]', re: /\/natfrp\/overview\?refresh=1/ },
  "Java · 重新检查": { hash: "#/settings/java", sel: '[data-sj-act="check"]', re: /\/api\/javas\/check$/, one: 4 },
  "Java · 重新扫描": { hash: "#/settings/java", sel: '[data-sj-act="scan"]', re: /\/api\/javas\/scan$/ },
  "用量与权限 · 公开价格": {
    hash: "#/settings/ai/usage", sel: '[aria-label="刷新价格数据"]', re: /\/api\/ai\/prices\/refresh$/,
    state: { ai: { profiles: [{ id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-deepseek-1" }], active: "a" } },
    before: page => page.click('button[aria-label="单价"]'),
  },
  "导出整合包 · 重新读取草稿": { hash: "#/toolbox/mrpack", state: { stage6: { draftFail: "草稿文件被占用" } }, sel: '[data-act="retry-draft"]', re: /\/mrpack\/draft$/, bad: true },
  "换地图 · 重试恢复": {
    hash: inst(PACK, "world/map"), sel: ".wd-dz.is-hold .k-btn", re: /\/world\/retry$/, bad: true,
    state: { world: { reset: true, inst: { [PACK]: { busy: "上次换地图没能自动恢复，服务器已暂停启动", retryFail: true, points: [{ id: "w9aa10001", state: "stuck", created: "2026-11-12T20:10:00+08:00", source: "SkyCity.zip", candidate: "天空之城", levelName: "world", hasOld: true, oldBytes: 5e8, keptBytes: 0, canReturn: false, error: "rename world: Access is denied." }] } } } },
  },
  "资讯": { hash: "#/news", sel: '.nw-foot [aria-label="刷新"]', re: /\/api\/news\/refresh$/ },
};

async function openKey(t, k, gate, o = {}) {
  if (k.state) await t.state(k.state);
  const page = await t.open(k.hash, { host: true, setup: gate.setup, ...o });
  if (k.before) {
    await page.waitForSelector("#pages .pg > *");
    await k.before(page);
  }
  await page.waitForSelector(k.sel + ":not([aria-busy])");
  await page.waitForTimeout(300); // 进页面自己取的那几次先过去
  await page.waitForSelector(k.sel + ":not([aria-busy])");
  gate.hits = 0;
  return page;
}

// 点一下，量它忙了多久（毫秒）：从点到 aria-busy 没了；一直没忙过返回 0。键中途换成新的也接着看新的
const busyFor = (page, sel) => page.evaluate(s => new Promise(done => {
  const t0 = performance.now();
  let seen = false;
  document.querySelector(s).click();
  const look = () => {
    const past = performance.now() - t0;
    if (document.querySelector(s)?.hasAttribute("aria-busy")) seen = true;
    else if (seen || past > 400) return done(seen ? Math.round(past) : 0);
    requestAnimationFrame(look);
  };
  look();
}), sel);

const cases = {};

for (const [name, k] of Object.entries(KEYS)) {
  const one = k.one || 1;
  cases[`刷新键 · ${name}：没回来就一直转、再点不重复发，回来以后停下；回来得快也转满 0.6 秒`] = async t => {
    t.allowErrors = !!k.bad;
    const gate = gateOf(k.re);
    const page = await openKey(t, k, gate);
    // 慢的
    const hold = t.hold();
    gate.wait = hold.wait;
    await page.click(k.sel);
    t.ok(await t.turned(page, `${k.sel} .ico`) > 10, "点了马上转");
    const n = gate.hits;
    t.eq(n, one, "发出去的请求数");
    await page.click(k.sel, { force: true });
    await page.waitForTimeout(700); // 过了 0.6 秒，请求还没回来
    t.ok(await t.turned(page, `${k.sel} .ico`) > 10, "没回来就一直转");
    t.eq(gate.hits, n, "转着的时候再点不重复发");
    hold.open();
    await page.waitForSelector(k.sel + ":not([aria-busy])");
    await t.until(async () => await t.turned(page, `${k.sel} .ico`) === 0, "回来以后停下");
    t.eq(await page.$eval(k.sel, e => [e.classList.contains("is-busy"), getComputedStyle(e.querySelector(".ico")).transform]), [false, "none"], "停在正着的位置，标记收干净");
    // 快的
    const ms = await busyFor(page, k.sel);
    t.ok(ms >= 580 && ms < 1500, `回来得快也转满 0.6 秒：转了 ${ms} 毫秒`);
  };
}

module.exports = {
  ...cases,

  "刷新键 · 在线设备和登录记录取的是同一份：一颗转着时点另一颗，跟着转、不另发": async t => {
    const gate = gateOf(/\/api\/auth\/(sessions|audit)$/);
    const k = KEYS["手机远程管理 · 在线设备"], other = KEYS["手机远程管理 · 登录记录"].sel;
    const page = await openKey(t, k, gate);
    gate.ms = 900;
    await page.click(k.sel);
    t.eq(await t.turned(page, `${other} .ico`), 0, "另一颗没有跟着转");
    await page.click(other);
    t.ok(await t.turned(page, `${other} .ico`) > 10, "点了也转");
    t.eq(gate.hits, 2, "没有另发");
    await page.waitForSelector(`${k.sel}:not([aria-busy])`);
    await page.waitForSelector(`${other}:not([aria-busy])`);
  },

  "导入地图 · 从启动器中查找：扫着的时候返回、又点进来，接着看那一次，不另发；回来以后照样列出": async t => {
    const gate = gateOf(/\/api\/world\/launchers$/), find = 'button:has-text("从启动器中查找")', again = '[aria-label="重新扫描启动器存档"]';
    const page = await t.open("#/import/map", { host: true, setup: gate.setup });
    await page.waitForSelector(find);
    gate.ms = 1200;
    await page.click(find);
    await page.waitForSelector(`${again}[aria-busy]`);
    await page.click('.imp-sv-bar button:has-text("返回")');
    await page.click(find);
    t.ok(await t.turned(page, `${again} .ico`) > 10, "又点进来：还在扫，键转着");
    await page.waitForSelector(`${again}:not([aria-busy])`);
    t.eq([gate.hits, await page.locator("#imp-launcher-list").textContent().then(s => s.includes("正在扫描"))], [1, false], "只扫了一次，列出来了");
  },

  "刷新键 · 转着的时候离开这一页：不报错，回来以后是停着的": async t => {
    const gate = gateOf(KEYS["玩家"].re);
    const page = await openKey(t, KEYS["玩家"], gate);
    gate.ms = 500;
    await page.click(KEYS["玩家"].sel);
    await page.evaluate(h => { location.hash = h; }, inst(S, "tasks"));
    await page.waitForTimeout(900);
    gate.ms = 0;
    await page.evaluate(h => { location.hash = h; }, inst(S, "players"));
    await page.waitForSelector(KEYS["玩家"].sel);
    t.eq([await page.$eval(KEYS["玩家"].sel, e => e.hasAttribute("aria-busy")), await t.turned(page, `${KEYS["玩家"].sel} .ico`)], [false, 0], "停着");
  },

  "刷新键 · 停在半圈时把这一圈转完，不跳回去；转完以前再点从头转": async t => {
    const gate = gateOf(KEYS["玩家"].re), { sel } = KEYS["玩家"];
    const page = await openKey(t, KEYS["玩家"], gate);
    // 每一帧记一次角度（0~360），一圈里只许往前走
    const run = await page.evaluate(s => new Promise(done => {
      const btn = document.querySelector(s), ico = btn.querySelector(".ico"), seen = [];
      const deg = () => { const m = new DOMMatrixReadOnly(getComputedStyle(ico).transform); return (Math.atan2(m.b, m.a) * 180 / Math.PI + 360) % 360; };
      const t0 = performance.now();
      btn.click();
      const look = () => { seen.push([Math.round(deg()), btn.hasAttribute("aria-busy")]); if (performance.now() - t0 < 1300) requestAnimationFrame(look); else done(seen); };
      look();
    }), sel);
    const stop = run.findIndex(([, busy], i) => i > 0 && !busy);
    t.ok(run[stop - 1][0] > 180 && run[stop - 1][0] < 300, `忙完时在半圈上：${run[stop - 1][0]} 度`);
    const after = run.slice(stop).map(x => x[0]);
    const end = after.indexOf(0);
    t.ok(end > 3 && after.slice(0, end).every((d, i) => i === 0 || d >= after[i - 1]), "接着往前转到一圈：" + after.slice(0, end + 1).join(" "));
    t.ok(after.slice(end).every(d => d === 0), "到头以后停着");
  },

  "刷新键 · 「减少动态」开着：不转，底色和图标换成强调色，回来得快也留 0.6 秒": async t => {
    const gate = gateOf(KEYS["手机远程管理 · 在线设备"].re), { sel } = KEYS["手机远程管理 · 在线设备"];
    const page = await openKey(t, KEYS["手机远程管理 · 在线设备"], gate, { reducedMotion: "reduce" });
    const look = () => page.$eval(sel, e => [getComputedStyle(e).backgroundColor, getComputedStyle(e.querySelector(".ico")).color]);
    await page.mouse.move(5, 300);
    const idle = await look();
    gate.ms = 900;
    await page.$eval(sel, e => e.click());
    t.eq(await t.turned(page, `${sel} .ico`), 0, "不转");
    const busy = await look();
    t.ok(busy[0] !== idle[0] && busy[1] !== idle[1], `底色和图标的颜色变了：${idle} → ${busy}`);
    await page.waitForSelector(`${sel}:not([aria-busy])`);
    t.eq(await look(), idle, "完了变回来");
    gate.ms = 0;
    const ms = await busyFor(page, sel);
    t.ok(ms >= 580, `留了 ${ms} 毫秒`);
  },

  "刷新失败：自己点的说一声，留着上次的内容；进页面、切回窗口时自动取的不说": async t => {
    t.allowErrors = true;
    await t.state({ stage3: { vlans: [{ name: "Radmin VPN", ip: "26.1.2.3" }] } });
    for (const [name, say, rows] of [
      ["音乐共享 · 音源", "无法刷新音源列表", ".ex-src"],
      ["手机远程管理 · 在线设备", "无法刷新在线设备和登录记录", ".sr-item"],
      ["手机远程管理 · 登录记录", "无法刷新在线设备和登录记录", ".sr-item"],
      ["联机 · 虚拟局域网", "无法检测虚拟局域网", ".np-netrow"],
    ]) {
      const k = KEYS[name], gate = gateOf(k.re);
      const page = await openKey(t, k, gate);
      const had = await page.locator(rows).count();
      t.ok(had > 0, `${name}：先取到了 ${had} 行`);
      gate.fail = true;
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await page.waitForTimeout(300);
      t.eq(await page.textContent("#toasts"), "", `${name}：切回窗口时自动取的不出声`);
      await page.click(k.sel);
      await t.until(async () => (await page.textContent("#toasts")).includes(say), `${name}：「${say}」`);
      await page.waitForSelector(k.sel + ":not([aria-busy])");
      t.eq([(await page.textContent("#toasts")).split(say).length - 1, await page.locator(rows).count()], [1, had], `${name}：只说一次，上次的内容还在`);
      await page.reload();
      await page.waitForSelector(k.sel);
      await page.waitForTimeout(500);
      t.eq(await page.textContent("#toasts"), "", `${name}：进页面时没取到不出声`);
    }
  },

  "刷新失败：登录过期时已经弹了登录框，不另报": async t => {
    t.allowErrors = true;
    const k = KEYS["联机 · 虚拟局域网"];
    let expired = false;
    const page = await t.open(k.hash, { setup: ctx => ctx.route(u => k.re.test(u.pathname), r => (expired
      ? r.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ ok: false, error: "需要登录" }) }) : r.continue())) });
    await page.waitForSelector(k.sel + ":not([aria-busy])");
    await page.waitForTimeout(300);
    expired = true;
    await page.click(k.sel);
    await page.waitForSelector('input[type="password"]');
    await page.waitForTimeout(700);
    t.eq(await page.textContent("#toasts"), "", "不出提示");
  },

  "重启：点下去键就转着，不再等到停完才弹「正在重启服务器…」；没重启成照样说": async t => {
    t.allowErrors = true;
    const gate = gateOf(/\/restart$/), btn = '.in-acts .k-btn:has-text("重启")';
    gate.fail = true;
    const page = await t.open(inst(S, "tasks"), { host: true, setup: gate.setup });
    await page.waitForSelector(btn);
    await page.click(btn);
    await t.until(async () => (await page.textContent("#toasts")).includes("无法重启服务器"), "没重启成");
    gate.fail = false;
    // 从点下去起一直记着：提示里出没出过这句
    await page.evaluate(() => { window.__said = []; new MutationObserver(() => window.__said.push(document.getElementById("toasts").textContent)).observe(document.getElementById("toasts"), { childList: true, subtree: true, characterData: true }); });
    // 请求返回时页头会重画。量完角度再放行，避免在新按钮上读到静止的图标。
    let release;
    gate.wait = new Promise(r => { release = r; });
    try {
      await page.click(btn);
      await t.until(() => gate.hits === 2, "第二次点击已发出重启请求");
      await page.locator(btn).evaluate(e => { e.setAttribute("data-test-btn", ""); });
      t.ok(await t.turned(page, "[data-test-btn] .ico") > 10, "键转着");
    } finally { release(); }
    await t.until(() => (t.mock.state.lifecycle || []).some(x => x.inst === S && x.act === "restart"), "重启了");
    await page.waitForSelector(btn + ":not([aria-busy])");
    t.eq(await page.evaluate(() => window.__said.filter(x => x.includes("正在重启"))), [], "没有弹过「正在重启服务器…」");
  },

  "重试：读不出来时的「重试」没回来就一直转，不重复发": async t => {
    t.allowErrors = true;
    const gate = gateOf(/\/players$/);
    gate.fail = true;
    const page = await t.open(inst(S, "players"), { host: true, setup: gate.setup });
    const btn = ".k-state-acts > :first-child";
    await page.waitForSelector(btn);
    gate.fail = false;
    gate.ms = 1200;
    gate.hits = 0;
    await page.click(btn);
    await page.waitForTimeout(700);
    t.ok(await t.turned(page, `${btn} .ico`) > 10, "过了 0.6 秒还在转");
    await page.click(btn, { force: true });
    t.eq(gate.hits, 1, "不重复发");
    await page.waitForSelector(".pl-row");
  },

  "重试：取不到版本、模组和节点时点「重试」，又马上失败也看得出点过（骨架至少露面 0.6 秒）": async t => {
    t.allowErrors = true;
    const skel = '.k-skel-wrap, .mc-card.is-skel';
    for (const [what, hash, re, state, before] of [
      ["版本列表", "#/new", /\/api\/mcversions/],
      ["模组列表", inst(PACK, "addons"), /\/api\/modcart\/search/, null, page => page.click('.k-seg-opt:has-text("添加")')],
      ["节点列表", inst(PACK, "net"), /\/api\/accounts\/openfrp\/nodes/, CONNECTED, page => page.click('[data-via="openfrp"]')],
    ]) {
      const gate = gateOf(re);
      gate.fail = true;
      if (state) await t.state(state);
      const page = await t.open(hash, { host: true, setup: gate.setup });
      if (before) { await page.waitForSelector("#pages .pg > *"); await before(page); }
      const btn = ".k-state-acts > :first-child";
      await page.waitForSelector(btn);
      const ms = await page.evaluate(([b, s]) => new Promise(done => {
        const t0 = performance.now();
        let seen = false;
        document.querySelector(b).click();
        const look = () => {
          const past = performance.now() - t0;
          if ([...document.querySelectorAll(s)].some(e => e.offsetParent)) seen = true;
          else if (seen && document.querySelector(b)) return done(Math.round(past));
          if (past > 3000) return done(-1);
          requestAnimationFrame(look);
        };
        look();
      }), [btn, skel]);
      t.ok(ms >= 580 && ms < 1500, `${what}：过了 ${ms} 毫秒才又说失败`);
    }
  },

  "重试：隧道列表又没读到时，图标转满 0.6 秒以后停下，不一直转到下一轮": async t => {
    t.allowErrors = true;
    await t.state({ tunnelsLoadFail: "locked" });
    const page = await t.open("#/settings/tunnels", { host: true });
    const btn = '[data-a="retry"]';
    await page.waitForSelector(btn);
    const ms = await busyFor(page, btn);
    t.ok(ms >= 580 && ms < 1500, `转了 ${ms} 毫秒`);
    t.eq(await t.turned(page, `${btn} .ico`), 0, "停了");
  },

  "要等后端的操作：图标换成转圈的、在转，再点不重复发，做完换回来": async t => {
    for (const [what, hash, sel, re, opt = {}] of [
      ["首页大卡 · 启动", "#/", `[aria-label="启动 ${PACK}"]`, /\/start$/],
      ["首页小块 · 启动", "#/", '[aria-label="启动 群组代理"]', /\/start$/],
      ["详情页头 · 启动", inst(PACK, "tasks"), '.in-acts .k-btn:has-text("启动")', /\/start$/],
      ["详情页头 · 重启", inst(S, "tasks"), '.in-acts .k-btn:has-text("重启")', /\/restart$/],
      ["添加模组 · 加入清单", inst(PACK, "addons"), ".mc-card:not(.is-in):not(.is-done) .mc-add", /\/api\/modcart$/, { before: page => page.click('.k-seg-opt:has-text("添加")'), post: true }],
      ["导入整合包 · 从启动器中查找", "#/import/modpack", 'button:has-text("从启动器中查找")', /\/api\/world\/launchers$/],
    ]) {
      const hits = [], hold = t.hold();
      const page = await t.open(hash, {
        host: true,
        setup: ctx => ctx.route(u => re.test(decodeURIComponent(u.pathname)), async r => {
          if (opt.post && r.request().method() !== "POST") return r.continue();
          hits.push(r.request().url());
          await hold.wait;
          await r.continue().catch(() => {});
        }),
      });
      if (opt.before) { await page.waitForSelector("#pages .pg > *"); await opt.before(page); }
      await page.waitForSelector(sel);
      await page.waitForTimeout(300); // 进页面自己的那几次重画先过去
      // 认住点的这一颗：做完以后按选择器找到的可能是另一颗
      await page.$eval(sel, e => { window.__btn = e; e.setAttribute("data-test-btn", ""); });
      const icon = () => page.evaluate(() => window.__btn.querySelector(".ico")?.innerHTML || "");
      const was = await icon();
      const box = await page.locator("[data-test-btn]").boundingBox();
      await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
      await t.until(() => hits.length === 1, `${what}：发出请求`);
      t.ok(await t.turned(page, "[data-test-btn] .ico") > 10, `${what}：在转`);
      t.ok(await icon() !== was, `${what}：换成转圈的图标`);
      await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
      await page.waitForTimeout(100);
      t.eq(hits.length, 1, `${what}：再点不重复发`);
      hold.open();
      await t.until(() => page.evaluate(() => !window.__btn.isConnected || !window.__btn.querySelector(".k-spin")), `${what}：做完收掉`);
    }
  },

  "停止：确认以后、后端回话以前那颗键转着；再点不出确认框、不重复发": async t => {
    for (const [what, hash, sel] of [
      ["首页大卡", "#/", `.hm-lc[data-inst="${S}"] button:has-text("停止")`],
      ["详情页头", inst(S, "tasks"), '.in-acts .k-btn:has-text("停止")'],
    ]) {
      const gate = gateOf(/\/stop$/);
      gate.ms = 900;
      gate.fail = true; // 不让仿真后端真的停下来，两处用同一个服务器
      t.allowErrors = true;
      const page = await t.open(hash, { host: true, setup: gate.setup });
      await page.waitForSelector(sel);
      await page.waitForTimeout(300); // 进页面自己的那几次重画先过去
      await page.locator(sel).evaluate(e => { e.setAttribute("data-test-btn", ""); });
      await page.click("[data-test-btn]");
      await page.click('#dialogs [data-key="ok"]');
      await t.until(() => gate.hits === 1, `${what}：发出请求`);
      t.ok(await t.turned(page, "[data-test-btn] .ico") > 10, `${what}：在转`);
      await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });
      await page.click("[data-test-btn]");
      await page.waitForTimeout(150);
      t.eq([gate.hits, await page.locator("#dialogs .k-dlg").count()], [1, 0], `${what}：再点不出确认框、不重复发`);
      await t.until(async () => (await page.locator(sel).locator(".k-spin").count()) === 0, `${what}：回来以后收掉`);
    }
  },

  "选文件夹以后还要等后端的：添加启动器文件夹、本地补齐，等的时候键上转着、不重复发": async t => {
    await t.state({ toolbox: { spVerifiable: true } });
    for (const [what, hash, sel, re, before] of [
      ["添加启动器文件夹", "#/import/map", "#imp-launcher-add", /\/api\/world\/launchers$/, page => page.click('button:has-text("从启动器中查找")')],
      ["本地补齐", "#/toolbox/serverpack", '.tb-sp2 .tb-tbtn:has-text("本地补齐")', /\/supplement$/,
        page => page.locator('.tb-sp1 input[type="file"]').setInputFiles({ name: "补齐.zip", mimeType: "application/zip", buffer: Buffer.from("PK") })],
    ]) {
      let hits = 0;
      const hold = t.hold();
      const page = await t.open(hash, {
        host: true,
        setup: ctx => ctx.route(u => re.test(u.pathname), async r => {
          if (r.request().method() === "POST") { hits++; await hold.wait; }
          await r.continue().catch(() => {});
        }),
      });
      await page.waitForSelector("#pages .pg > *");
      await before(page);
      await page.waitForSelector(sel, { timeout: 15000 });
      await page.waitForTimeout(300);
      await page.locator(sel).evaluate(e => { e.setAttribute("data-test-btn", ""); });
      await page.click("[data-test-btn]");
      await t.until(() => hits === 1, `${what}：发出请求`);
      t.ok(await t.turned(page, "[data-test-btn] .ico") > 10, `${what}：在转`);
      await page.click("[data-test-btn]");
      await page.waitForTimeout(100);
      t.eq(hits, 1, `${what}：再点不重复发`);
      hold.open();
      await t.until(async () => (await page.locator(sel).locator(".k-spin").count()) === 0, `${what}：回来以后收掉`);
    }
  },

  "删除隧道：连平台上的一起删时垃圾桶的位置转着，删完那一行划掉；删着的时候再点不出确认框": async t => {
    await t.state(CONNECTED);
    await t.state({ tunnel: { id: "t1", proxyId: "203117", boundInstance: "", running: false, autoStart: false } });
    let hits = 0;
    const hold = t.hold();
    const page = await t.open("#/settings/tunnels", {
      host: true,
      setup: ctx => ctx.route("**/with-platform", async r => { hits++; await hold.wait; await r.continue(); }),
    });
    const del = '.stn-row[data-t="t1"] [data-a="del"]';
    await page.click(del);
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => hits === 1, "发出删除请求");
    t.ok(await t.turned(page, `${del} .ico`) > 10, "在转");
    await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });
    await page.click(del);
    await page.waitForTimeout(150);
    t.eq([hits, await page.locator("#dialogs .k-dlg").count()], [1, 0], "再点不出确认框、不重复发");
    hold.open();
    await page.waitForSelector('.stn-row[data-t="t1"]', { state: "detached" });
  },

  "提示里的「改为 N 并启动」：点的那颗随提示收起，页头的「启动」转着": async t => {
    await t.state({ inst: { name: PACK, lastStartError: "端口 25565 被占用", startPortBusy: { port: 25565, owner: S, suggest: 25568 } } });
    const hold = t.hold();
    const page = await t.open(inst(PACK, "tasks"), {
      host: true,
      setup: ctx => ctx.route("**/start", async r => { await hold.wait; await r.continue().catch(() => {}); }),
    });
    await page.click('.in-ntc .k-btn:has-text("改为 25568 并启动")');
    await page.waitForSelector(".in-btn-go[aria-busy]");
    t.ok(await t.turned(page, ".in-btn-go .ico") > 10, "在转");
    hold.open();
    await t.until(async () => (await page.textContent("#toasts")).includes("端口已改为 25568"), "做完了");
    await t.until(async () => (await page.locator(".in-acts .k-spin").count()) === 0, "收掉");
  },

  "换地图：核对计划要连网认版本，等的时候键上转着、不重复发": async t => {
    const plans = [], hold = t.hold();
    const page = await t.open(inst(PACK, "world/map"), {
      host: true,
      setup: ctx => ctx.route("**/api/world/plan", async r => { plans.push(r); await hold.wait; await r.continue().catch(() => {}); }),
    });
    await page.click('button[aria-label="选择本机地图文件夹"]');
    const next = '.k-btn:has-text("下一步：核对计划")';
    await page.click(next);
    await t.until(() => plans.length === 1, "发出请求");
    t.ok(await t.turned(page, ".k-btn-pri[aria-busy] .ico") > 10, "在转");
    await page.click(next);
    await page.waitForTimeout(100);
    t.eq(plans.length, 1, "不重复发");
    hold.open();
    await page.waitForSelector(next, { state: "detached" });
  },

  "没装上的文件：点「信任下载」以后，下载完以前那颗键转着、不重复发": async t => {
    let hits = 0;
    const hold = t.hold();
    await t.state({ instPending: { [PACK]: { pending: ["a", "b"].map(id => ({ id, path: `mods/${id}.jar`, reason: "host", host: "example.com", urls: [`https://example.com/${id}.jar`], sha1: id.repeat(40) })), skipped: [] } } });
    const page = await t.open(inst(PACK, "console"), {
      host: true,
      setup: ctx => ctx.route("**/import-pending", async r => {
        if (r.request().method() === "POST") { hits++; await hold.wait; }
        await r.continue();
      }),
    });
    await page.click('.in-ntc .k-btn:has-text("处理")');
    const btn = '.in-pend-acts .k-btn:has-text("信任下载")';
    await page.waitForSelector(btn);
    await page.locator(btn).first().evaluate(e => { e.setAttribute("data-test-btn", ""); });
    await page.click("[data-test-btn]");
    await page.click('#dialogs .k-mask:last-child [data-key="ok"]');
    await t.until(() => hits === 1, "开始下载");
    t.ok(await t.turned(page, "[data-test-btn] .ico") > 10, "在转");
    t.eq(await page.locator("#dialogs .k-spin").count(), 1, "只有点的那一颗转");
    hold.open();
    await t.until(async () => (await page.locator("#dialogs .k-spin").count()) === 0, "做完收掉");
    t.eq(hits, 1, "只发了一次");
  },

  "资讯 · 加入待装清单：选了服务器以后，加进去以前键上转着": async t => {
    const hold = t.hold();
    const page = await t.open("#/news", {
      host: true,
      setup: ctx => ctx.route("**/api/modcart", async r => { await hold.wait; await r.continue(); }),
    });
    await page.click('.nw-row[data-id="chunky"]');
    await page.waitForSelector('.nw-ct:has-text("Chunky")');
    await page.click(".nw-main");
    await page.click(`.k-menu-it:not([aria-busy]):has-text("${S}")`);
    await page.waitForSelector(".nw-main[aria-busy]");
    t.ok(await t.turned(page, ".nw-main .ico") > 10, "在转");
    hold.open();
    await page.waitForSelector(".nw-main:not([aria-busy])");
    t.eq(await page.locator(".nw-main .k-spin").count(), 0, "换回加号");
  },

  "往名单里加人：后端要查 UUID 时加号转着；没查完接着加下一个，照样发出去": async t => {
    const sent = [], hold = t.hold();
    const page = await t.open(inst(PACK, "players"), {
      host: true,
      setup: ctx => ctx.route("**/players", async r => {
        if (r.request().method() !== "POST") return r.continue();
        sent.push(r.request().postDataJSON().player);
        await hold.wait;
        await r.continue().catch(() => {});
      }),
    });
    const box = '[data-pl-col="wl"] .pl-add', names = () => page.$$eval('[data-pl-col="wl"] .pl-row', els => els.map(e => e.dataset.plName));
    await page.fill(`${box} input`, "First_1");
    await page.press(`${box} input`, "Enter");
    t.ok(await t.turned(page, `${box} .pl-plus .ico`) > 10, "加号的位置在转");
    await page.fill(`${box} input`, "Second_2");
    await page.press(`${box} input`, "Enter");
    await t.until(() => sent.length === 2, "第二个也发出去了");
    t.eq(sent, ["First_1", "Second_2"], "发出去的名字");
    hold.open();
    await t.until(async () => { const l = await names(); return l.includes("First_1") && l.includes("Second_2"); }, "两个都进了名单");
    t.eq(await page.locator(`${box} .k-spin`).count(), 0, "换回加号");
  },

  "第一次加载：数据没回来以前放骨架或转圈，不先说成空的、没连接的": async t => {
    await t.state(CONNECTED);
    await t.state({ stage3: { tasks: { look: { id: "look", title: "创建服务器 测试服（paper 1.21.4）", kind: "", steps: [{ name: "下载服务端核心", status: "running" }], log: ["开始"] } } } });
    for (const [what, hash, re, wait, never, ready] of [
      ["云服务器", "#/settings/cloud", /\/api\/cloud\/servers$/, ".sc-list .k-skel-wrap", ".sc-empty", ".sc-row"],
      ["Java", "#/settings/java", /\/api\/javas$/, ".sj-list .k-skel-wrap", ".sj-none", ".sj-row"],
      ["手机远程管理", "#/settings/remote", /\/api\/auth\/(sessions|audit)$/, ".sr-list .k-skel-wrap", ".sr-empty", ".sr-item"],
      ["内网穿透", "#/settings/tunnels", /\/api\/accounts$/, ".stn-ph .k-spin", ".stn-pill.is-off", ".stn-ab .stn-pill.is-ok"],
      ["联机", inst(PACK, "net"), /\/voice$/, ".nt-page > .k-skel-wrap", ".np-root", ".np-root"],
      ["文件", inst(S, "files"), /\/files\?path=/, ".fm-col .k-skel-wrap", ".fm-row", ".fm-row"],
      ["任务进度", "#/task/look", /\/api\/tasks\/look$/, ".tk-panel .k-skel-wrap", ".tk-col", ".tk-col"],
      ["导出整合包", "#/toolbox/mrpack", /\/mrpack\/draft$/, ".tb-panel .k-skel-wrap", ".tb-mp1", ".tb-mp1"],
    ]) {
      const gate = gateOf(re);
      gate.ms = 500;
      const page = await t.open(hash, { host: true, setup: gate.setup });
      await page.waitForSelector(wait);
      const width = await page.$eval(wait, e => (e.closest("[class*=skel]") ? e.querySelector(".k-sk").getBoundingClientRect().width : 99));
      t.ok(width > 60, `${what}：骨架看得见（第一条宽 ${Math.round(width)}）`);
      t.eq(await page.locator(never).locator("visible=true").count(), 0, `${what}：没有先画成别的样子`);
      await page.waitForSelector(ready);
      t.eq(await page.locator(wait).count(), 0, `${what}：回来以后收掉`);
    }
  },
};
