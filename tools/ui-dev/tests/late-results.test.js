// 晚到的结果：先发后到、刷新键还转着的时候又做了别的、页面重画过以后，旧结果都不能盖住新的，也不能落到别处。
// 键至少转 0.6 秒（kit/busy.js），数据其实早就回来了：这一小段里页面上看到的和真正会用的必须是同一份。
"use strict";

const S = "生存服 · 朋友", PACK = "机械动力整合包";
const inst = (name, sub) => `#/inst/${encodeURIComponent(name)}/${sub}`;
const CONNECTED = { accounts: { openfrp: { state: "connected" }, natfrp: { state: "connected" } } };

// 扣住匹配的请求，要用的时候再放。held 里按先后放着 { req, go(改一改返回的 data), drop() }；open 设成 true 以后直接放行。
// 读的在发出那一刻就向后端取好，放的时候给的是当时的旧数据；写的放的时候才真的做
function holdOf(re, method = "GET") {
  const h = { held: [], open: false, seen: 0 };
  h.setup = ctx => ctx.route(u => re.test(decodeURIComponent(u.pathname + u.search)), async r => {
    if (r.request().method() !== method) return r.continue();
    h.seen++;
    if (h.open) return r.continue();
    const early = method === "GET" ? await r.fetch() : null;
    h.held.push({
      req: r.request(),
      go: async change => {
        const res = early || await r.fetch(), body = await res.json();
        if (change) change(body.data);
        await r.fulfill({ response: res, json: body }).catch(() => { /* 页面已经走开 */ });
      },
      drop: () => r.abort().catch(() => { /* 页面已经走开 */ }),
    });
  });
  return h;
}

// 在页面里点 first，等 url 的回应一到（键还转着）马上点 then。返回点 then 那一刻 read 选中的元素的 data-*
const clickOnArrival = (page, first, url, then, read = "") => page.evaluate(([a, u, b, r]) => new Promise((done, fail) => {
  const count = () => performance.getEntriesByType("resource").filter(e => e.name.includes(u)).length, had = count(), t0 = performance.now();
  document.querySelector(a).click();
  const look = () => {
    if (performance.now() - t0 > 5000) return fail(new Error("5 秒没等到 " + u));
    if (count() === had) return requestAnimationFrame(look);
    setTimeout(() => { // 让页面先处理完这次回应
      const data = r ? { ...document.querySelector(r).dataset } : null, busy = !!document.querySelector(a)?.hasAttribute("aria-busy");
      document.querySelector(b).click();
      done({ data, busy });
    }, 60);
  };
  look();
}), [first, url, then, read]);

// 删除平台隧道的时候正在刷新概览，删完又取一次：两次重叠，按 order 的先后回来，最后写的都该是删完以后的那一份。
// 条数以平台隧道列表为准，看不出用的是哪一份概览，所以用剩余流量来区分
const overviewRace = order => async t => {
  await t.state(CONNECTED);
  await t.state({ tunnel: { id: "t1", proxyId: "203117", boundInstance: "", running: false, autoStart: false } });
  const hold = holdOf(/\/openfrp\/overview\?refresh=1/);
  const page = await t.open("#/settings/tunnels", { host: true, setup: hold.setup });
  const left = async () => (await page.textContent('[data-acc="openfrp"]')).match(/剩余\s*([\d.]+)/)?.[1];
  await t.until(left, "概览先画出来");
  await page.click('[aria-label="刷新 OpenFrp 账户和隧道"]');
  await t.until(() => hold.held.length === 1, "在刷新概览");
  await page.click('.stn-row[data-t="t1"] [data-a="del"]');
  await page.click('#dialogs [data-key="ok"]');
  await t.until(() => hold.held.length === 2, "删完又取一次概览");
  for (const k of order) { await hold.held[k].go(d => { d.trafficLeftMiB = (k ? 3 : 4) * 1024; }); await page.waitForTimeout(700); } // 删之前剩 4 GiB，删完剩 3 GiB
  t.eq(Number(await left()), 3, "写的是删完以后的概览");
};

module.exports = {
  "删除平台隧道时正在刷新概览：删之前取的先回来，最后写的是删完以后的": overviewRace([0, 1]),
  "删除平台隧道时正在刷新概览：删之前取的后回来，不盖掉删完以后的": overviewRace([1, 0]),

  "音乐共享：刷新时原来选中的程序已经关掉，画面还亮着它就点「开始广播」，播的不会是别的程序": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
    const page = await t.open(inst(PACK, "ext/music"), { host: true });
    await page.click('.ex-src[data-pid="5120"]');
    await page.waitForSelector('.ex-src.is-on[data-pid="5120"]');
    const starts = [];
    page.on("request", r => { if (r.method() === "POST" && r.url().endsWith("/music/start")) starts.push(r.postDataJSON()); });
    await page.route("**/api/music/sources", async r => {
      const res = await r.fetch(), body = await res.json();
      body.data.sources = body.data.sources.filter(s => s.pid !== 5120);
      await r.fulfill({ response: res, json: body });
    });
    const at = await clickOnArrival(page, '[aria-label="刷新音源列表"]', "/api/music/sources", '[data-act="start-cast"]', ".ex-src.is-on");
    await t.until(() => starts.length === 1, "发出开始广播");
    t.eq([at.busy, at.data.pid], [true, "5120"], "点的时候键还转着，画面上亮着的还是原来那个");
    t.eq(String(starts[0].pid), at.data.pid, "提交的就是画面上亮着的那个");
  },

  "公开价格：刷新键还转着的时候删掉的自填单价，不会又冒出来": async t => {
    await t.state({ ai: { profiles: [{ id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-deepseek-1" }], active: "a" } });
    const page = await t.open("#/settings/ai/usage", { host: true });
    await page.click('button[aria-label="单价"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("自填单价")');
    await page.fill('.k-mask:not(.is-leave) [data-pf="in"] input', "1.5");
    await page.fill('.k-mask:not(.is-leave) [data-pf="out"] input', "3");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector(".sau-pr.is-cur");
    await page.waitForFunction(() => document.querySelectorAll("#dialogs .k-dlg").length === 1);
    const key = '[aria-label="刷新价格数据"]';
    const at = await clickOnArrival(page, key, "/api/ai/prices/refresh", ".sau-pr.is-cur .k-btn-ico");
    t.eq(at.busy, true, "删的时候刷新键还转着");
    await t.until(async () => (await page.locator(".sau-pr").count()) === 0, "删掉了");
    await page.waitForSelector(`${key}:not([aria-busy])`);
    await page.waitForTimeout(200);
    t.eq(await page.locator(".sau-pr").count(), 0, "刷新收尾以后也没有冒出来");
  },

  "公开价格：刷新着的时候关掉弹窗又打开，刷新完键照样停下来": async t => {
    await t.state({ ai: { profiles: [{ id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-deepseek-1" }], active: "a" } });
    const hold = holdOf(/\/api\/ai\/prices\/refresh$/, "POST");
    const page = await t.open("#/settings/ai/usage", { host: true, setup: hold.setup });
    const key = '.k-mask:not(.is-leave) [aria-label="刷新价格数据"]';
    await page.click('button[aria-label="单价"]');
    await page.click(key);
    await t.until(() => hold.held.length === 1, "发出刷新");
    await page.keyboard.press("Escape");
    await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });
    await page.click('button[aria-label="单价"]');
    await page.waitForSelector(key + '[aria-busy="true"]');
    await hold.held[0].go();
    await page.waitForSelector(key + ":not([aria-busy])");
  },

  "检查更新：查着的时候换了渠道，查到的是原来那个渠道的，不写在新渠道下面": async t => {
    await t.state({ version: "3.2.9", releases: [{ tag: "v3.2.9" }, { tag: "v3.3.0", notes: "全新界面" }], stage5: { updateStatus: { phase: "idle" } } });
    const page = await t.open("#/settings/about", { host: true });
    const chan = '.sab-grp[aria-label="版本与更新"] .k-seg [data-value="latest"]', check = '[data-sab="check"]';
    await page.waitForSelector(chan);
    await clickOnArrival(page, check, "/api/update/check", chan);
    await t.until(async () => (await t.state()).config.updateChannel === "latest", "渠道存上了");
    await page.waitForSelector(`${check}:not([aria-busy]):not([disabled])`);
    await page.waitForTimeout(300);
    t.eq([(await page.textContent(".sab-s")).includes("发现新版本"), await page.locator('[data-sab="dl"]').count()], [false, 0], "不说发现新版本，也没有下载键");
    // 没换渠道的照常说
    await page.click(check);
    await page.waitForSelector('[data-sab="dl"]');
  },

  "换地图：核对的时候改选了别的地图，先前那张的计划晚到也不算，导入的是眼下这张": async t => {
    await t.state({ world: { reset: true, quick: false } });
    // 导入只看发出去的是哪一份计划，扣住不答：下面只改了交给页面的那份，仿真后端自己那份仍是拦下的，放过去会回 400
    const hold = holdOf(/\/api\/world\/plan$/, "POST"), sent = holdOf(/\/api\/world\/import$/, "POST");
    const page = await t.open(inst(PACK, "world/map"), { host: true, setup: async ctx => { await hold.setup(ctx); await sent.setup(ctx); } });
    await page.fill(".wd-prow input", "D:\\Maps\\multi-pack.zip");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    const cand = id => page.click(`.wd-cand[data-cand-id="${id}"]`), next = () => page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await page.waitForSelector(".wd-cand");
    const plans = {};
    await cand("c2");
    await next();
    await t.until(() => hold.held.length === 1, "核对第一张");
    await cand("c1");
    await next();
    await t.until(() => hold.held.length === 2, "改选以后又核对");
    t.eq(hold.held.map(x => x.req.postDataJSON().candidate), ["c2", "c1"], "两次核对的地图");
    const clean = (d, k) => { plans[k] = d.id; Object.assign(d, { blocked: false, needConfirm: false, mustStop: false }); }; // 拦不拦不归这一条管
    await hold.held[1].go(d => clean(d, "c1"));
    await page.waitForSelector('.wd-foot .k-btn-pri:has-text("开始导入")');
    await page.click('.wd-foot .k-btn-pri:has-text("开始导入")');
    await page.waitForSelector("#dialogs .k-dlg");
    await hold.held[0].go(d => clean(d, "c2"));
    await page.waitForTimeout(300);
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => sent.held.length === 1, "发出导入");
    t.ok(plans.c1 && plans.c2 && plans.c1 !== plans.c2, "两张地图各有各的计划");
    t.eq(sent.held[0].req.postDataJSON().planId, plans.c1, "导入的是确认框里问的那一张");
  },

  "换地图：核对的时候只改选、没再点下一步，晚到的计划不会把人带走": async t => {
    await t.state({ world: { reset: true, quick: false } });
    const hold = holdOf(/\/api\/world\/plan$/, "POST");
    const page = await t.open(inst(PACK, "world/map"), { host: true, setup: hold.setup });
    await page.fill(".wd-prow input", "D:\\Maps\\multi-pack.zip");
    await page.click('.wd-prow button[aria-label="检测地图路径"]');
    await page.click('.wd-cand[data-cand-id="c2"]');
    await page.click('.wd-foot .k-btn-pri:has-text("下一步")');
    await t.until(() => hold.held.length === 1, "核对第一张");
    await page.click('.wd-cand[data-cand-id="c1"]');
    await hold.held[0].go();
    await page.waitForTimeout(400);
    t.eq([await page.locator('.wd-cand.is-on[data-cand-id="c1"]').count(), await page.locator(".wd-rel").count()], [1, 0], "还在选地图，选着的是后点的那张");
  },

  "云服务器里正在存的设置也算没保存：没存成的留着，外层一直知道要先问": async t => {
    t.allowErrors = true;
    const hold = holdOf(/\/api\/config$/, "PUT");
    const page = await t.open("", { path: "/__test/frame", query: "?src=" + encodeURIComponent("/?embed=cloud#/settings/tunnels"), setup: hold.setup });
    let frame = null;
    await t.until(() => { frame = page.frames().find(f => f !== page.mainFrame() && /^https?:/.test(f.url())); return !!frame; }, "框里的页面出现");
    await frame.waitForSelector('[data-acc="frps"] input[aria-label="frps 地址"]');
    const said = () => page.evaluate(() => window.__unsavedMsgs.map(m => m.count));
    await frame.fill('[data-acc="frps"] input[aria-label="frps 地址"]', "frp.example.com");
    await t.until(async () => (await said()).at(-1) > 0, "改了：说有没保存的");
    await frame.fill('[data-acc="frps"] input[aria-label="frps 端口"]', "7000");
    await frame.click('[data-acc="frps"] [data-a="fsave"]');
    await t.until(() => hold.held.length === 1, "发出保存");
    await page.waitForTimeout(2300); // 框里每秒看一次，够它看两遍
    t.ok((await said()).at(-1) > 0, "还没回来：照样算没保存，" + await said());
    await hold.held[0].drop();
    await page.waitForTimeout(1300);
    t.ok((await said()).at(-1) > 0, "没存成：还是没保存，" + await said());
    hold.open = true;
    await frame.click('[data-acc="frps"] [data-a="fsave"]');
    await t.until(async () => (await said()).at(-1) === 0, "存成了：说没有了");
  },

  "删除隧道：平台没回话时筛一下再回来，垃圾桶的位置接着转，再点不出确认框、不重复删": async t => {
    await t.state(CONNECTED);
    await t.state({ tunnel: { id: "t1", proxyId: "203117", boundInstance: "", running: false, autoStart: false } });
    const hold = holdOf(/\/with-platform$/, "DELETE");
    const page = await t.open("#/settings/tunnels", { host: true, setup: hold.setup });
    const del = '.stn-row[data-t="t1"] [data-a="del"]', chip = '.stn-f[data-pf="openfrp"]';
    await page.click(del);
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => hold.held.length === 1, "发出删除");
    await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });
    for (let i = 0; i < 2; i++) { await page.click(chip); await page.waitForTimeout(400); }
    t.ok(await t.turned(page, `${del} .ico`) > 10, "重画出来的那颗接着转");
    await page.click(del);
    await page.waitForTimeout(200);
    t.eq([hold.seen, await page.locator("#dialogs .k-dlg").count()], [1, 0], "再点不出确认框、不重复发");
    await hold.held[0].go();
    await page.waitForSelector('.stn-row[data-t="t1"]', { state: "detached" });
  },

  "删除隧道：停止时轮询先看到停了、请求后回来，只换了那几颗键，照样删得了；没删成的键恢复原样": async t => {
    t.allowErrors = true;
    const now = (running, online) => t.state({ tunnel: { id: "t1", boundInstance: "", running, online, autoStart: false } });
    await now(true, true);
    const stop = holdOf(/\/api\/tunnels\/t1\/stop$/, "POST"), del = holdOf(/\/api\/tunnels\/t1(\/with-platform)?$/, "DELETE");
    const page = await t.open("#/settings/tunnels", { host: true, setup: async ctx => { await stop.setup(ctx); await del.setup(ctx); } });
    const row = '.stn-row[data-t="t1"]', btn = `${row} [data-a="del"]`;
    await page.click(`${row} [data-a="run"]`);
    await t.until(() => stop.held.length === 1, "发出停止");
    await now(false, false);
    const poll = await page.waitForResponse(r => r.request().method() === "GET" && r.url().endsWith("/api/tunnels"), { timeout: 8000 });
    await poll.finished();
    await page.waitForTimeout(200);
    await stop.held[0].drop();
    await page.waitForSelector(`${row} [data-a="run"]:not([aria-busy])`);
    await page.click(btn);
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => del.held.length === 1, "发出删除");
    await del.held[0].drop();
    await page.waitForSelector(`${btn}:not([aria-busy])`);
    t.eq([await page.locator(row).count(), await page.locator(`${row} .k-spin`).count()], [1, 0], "没删成：行还在，不转了");
  },

  "樱花穿透：刷新概览的时候断开、换了账户，原来那个账户的概览晚到也不写进来": async t => {
    await t.state(CONNECTED);
    const hold = holdOf(/\/natfrp\/overview\?refresh=1/);
    const page = await t.open("#/settings/tunnels", { host: true, setup: hold.setup });
    const card = '[data-acc="natfrp"]';
    await page.click('[aria-label="刷新樱花穿透账户和隧道"]');
    await t.until(() => hold.held.length === 1, "发出刷新");
    await page.click(`${card} [data-a="disc"]`);
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(`${card} .stn-kin`);
    await hold.held[0].go(d => { for (const k of Object.keys(d)) if (typeof d[k] === "string") d[k] = "旧账户"; });
    await page.waitForTimeout(900);
    await page.fill(`${card} .stn-kin`, "mock-sakura-key-123456");
    await page.click(`${card} [data-a="skconnect"]`);
    await t.until(async () => (await page.textContent(card)).includes("已用"), "连上新账户，概览取回来了");
    t.ok(!(await page.textContent(card)).includes("旧账户"), "不是原来那个账户的");
  },

  "手机远程管理：刷新还没回来就把设备踢下线，先前那次晚到也不会把它带回来": async t => {
    const hold = holdOf(/\/api\/auth\/audit$/);
    hold.open = true;
    const page = await t.open("#/settings/remote", { host: true, setup: hold.setup });
    const kick = '.sr-item button:has-text("踢下线")';
    await page.waitForSelector(kick);
    const had = await page.locator(kick).count();
    hold.open = false;
    await page.click('[aria-label="刷新在线设备"]');
    await t.until(() => hold.held.length === 1, "设备已经回来，登录记录还没有");
    await page.waitForTimeout(200);
    hold.open = true;
    await page.locator(kick).first().click();
    await t.until(async () => (await page.locator(kick).count()) === had - 1, "踢掉一台");
    await hold.held[0].go();
    await page.waitForTimeout(900);
    t.eq(await page.locator(kick).count(), had - 1, "没有带回来");
  },

  "联机：刷新节点和自动取的重叠，哪一个先回来，最后画的都是刷新要来的": async t => {
    for (const first of ["自动取的", "刷新"]) {
      await t.state(CONNECTED);
      const auto = holdOf(/\/api\/accounts\/openfrp\/nodes$/), mine = holdOf(/\/api\/accounts\/openfrp\/nodes\?refresh=1/);
      const page = await t.open(inst(PACK, "net"), { host: true, setup: async ctx => { await auto.setup(ctx); await mine.setup(ctx); } });
      const nodes = () => page.locator(".np-nd").count(), one = d => { d.nodes = d.nodes.slice(0, 1); };
      await page.click('[data-via="openfrp"]');
      await t.until(() => auto.held.length >= 1, "自动取的还没回来");
      await page.click('[aria-label="刷新节点列表"]');
      await t.until(() => mine.held.length === 1, "又点了刷新");
      if (first === "自动取的") {
        for (const x of auto.held) await x.go(one);
        await page.waitForTimeout(400);
        t.eq(await nodes(), 0, "刷新在路上：自动取到的先不画");
        await mine.held[0].go();
        await t.until(async () => (await nodes()) > 1, "刷新回来了");
      } else {
        await mine.held[0].go();
        await t.until(async () => (await nodes()) > 1, "刷新先回来");
        const n = await nodes();
        for (const x of auto.held) await x.go(one);
        await page.waitForTimeout(400);
        t.eq(await nodes(), n, "晚到的旧节点没有盖上去");
      }
      t.eq(await page.locator(".np-pane .k-sk, .np-root .k-sk").locator("visible=true").count(), 0, `${first}先回来：没有停在骨架`);
    }
  },

  "樱花穿透：不断开、直接换成另一个账户的密钥，概览跟着换": async t => {
    await t.state(CONNECTED);
    let asked = 0;
    const page = await t.open("#/settings/tunnels", { host: true, setup: ctx => ctx.route(/\/natfrp\/overview/, r => { asked++; return r.continue(); }) });
    const card = '[data-acc="natfrp"]';
    await t.until(async () => (await page.textContent(card)).includes("已用"), "原来那个账户的概览");
    const before = asked;
    await page.click('[aria-label="更换樱花穿透访问密钥"]');
    await page.fill(`${card} .stn-kin`, "mock-sakura-key-654321");
    await page.click(`${card} [data-a="skconnect"]`);
    await t.until(() => asked > before, "换完重新取概览");
    await t.until(async () => (await page.textContent(card)).includes("已用"), "画出来了");
  },

  "音乐共享：刷新键还转着的时候自动取过一次，更新的那份不会被盖回去": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
    const page = await t.open(inst(PACK, "ext/music"), { host: true });
    await page.waitForSelector('.ex-src[data-pid="5120"]');
    let n = 0;
    await page.route("**/api/music/sources", async r => {
      const res = await r.fetch(), body = await res.json();
      if (++n > 1) body.data.sources = body.data.sources.filter(s => s.pid !== 5120); // 第二次（自动取的）QQ 音乐已经关了
      await r.fulfill({ response: res, json: body });
    });
    await page.fill('[aria-label="我在游戏里的名字"]', "Steve_01");
    await clickOnArrival(page, '[aria-label="刷新音源列表"]', "/api/music/sources", '[data-act="save-exclude"]');
    await t.until(() => n === 2, "保存以后自动取了一次");
    await page.waitForTimeout(1200);
    t.eq(await page.locator('.ex-src[data-pid="5120"]').count(), 0, "关掉的程序没有又列出来");
  },

  "音乐共享：上次用的是整机录音，这次改选单程序采集，保存排除名单以后还是单程序，开始广播交出去的也是": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, systemConfirmed: true, inst: { [PACK]: { bridge: "main", mode: "system" } } } });
    const hold = holdOf(/\/api\/music\/sources$/);
    hold.open = true;
    const page = await t.open(inst(PACK, "ext/music"), { host: true, setup: hold.setup });
    const seg = v => `.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="${v}"]`, on = v => page.locator(seg(v) + ".is-on").count(), starts = [];
    page.on("request", r => { if (r.method() === "POST" && r.url().endsWith("/music/start")) starts.push(r.postDataJSON()); });
    await page.waitForSelector(seg("system") + ".is-on");
    await page.click(seg("process"));
    await page.click('.ex-src[data-pid="5120"]');
    await page.fill('[aria-label="我在游戏里的名字"]', "Steve_01");
    hold.open = false;
    await page.click('[data-act="save-exclude"]');
    await t.until(() => hold.held.length === 1, "名单存好了，在自动取音源");
    t.eq(await on("process"), 1, "画面上还是单程序采集");
    hold.open = true;
    await page.click('[data-act="start-cast"]');
    await t.until(() => starts.length === 1, "发出开始广播");
    t.eq([starts[0].mode, starts[0].pid], ["process", 5120], "交出去的就是画面上选的");
  },

  "音乐共享：保存以后的刷新还没取齐就开始了广播，那次晚到（取到或没取到）都不会变回没在广播": async t => {
    t.allowErrors = true;
    for (const end of ["go", "drop"]) {
      await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
      const hold = holdOf(/\/api\/music\/sources$/);
      hold.open = true;
      const page = await t.open(inst(PACK, "ext/music"), { host: true, setup: hold.setup });
      await page.click('.ex-src[data-pid="5120"]');
      await page.fill('[aria-label="我在游戏里的名字"]', "Steve_01");
      hold.open = false;
      await page.click('[data-act="save-exclude"]');
      await t.until(() => hold.held.length === 1, "名单存好了，在自动取音源");
      hold.open = true;
      await page.click('[data-act="start-cast"]');
      await page.waitForSelector('[data-act="stop-cast"]:not([disabled])');
      let polls = 0;
      page.on("request", r => { if (r.method() === "GET" && r.url().endsWith("/music")) polls++; });
      await hold.held[0][end]();
      await page.waitForTimeout(500);
      t.eq([await page.locator('[data-act="stop-cast"]').count(), await page.locator(".ex-live").count()], [1, 1], `${end}：还写着正在广播，停得了`);
      await t.until(() => polls > 0, `${end}：广播时的轮询还在`);
    }
  },

  "音乐共享：开始广播以后的状态已经取到，紧接着的另一次刷新失败，照样写着正在广播": async t => {
    t.allowErrors = true;
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
    const src = holdOf(/\/api\/music\/sources$/), all = holdOf(/\/api\/instances\/[^/]+\/music$/);
    src.open = all.open = true;
    const page = await t.open(inst(PACK, "ext/music"), { host: true, setup: async ctx => { await src.setup(ctx); await all.setup(ctx); } });
    await page.click('.ex-src[data-pid="5120"]');
    await page.fill('[aria-label="我在游戏里的名字"]', "Steve_01");
    src.open = false;
    await page.click('[data-act="start-cast"]');
    await t.until(() => src.held.length === 1, "已经取到正在广播，在取音源");
    all.open = false;
    await page.click('[data-act="save-exclude"]');
    await t.until(() => all.held.length === 1, "保存以后又取一次状态");
    await all.held[0].drop();
    all.open = src.open = true;
    await src.held[0].go();
    await page.waitForSelector('[data-act="stop-cast"]:not([disabled])');
    t.eq(await page.locator(".ex-live").count(), 1, "写着正在广播");
  },

  "音乐共享：广播时保存 voice_host，途中赶上一次轮询，检查清单照样换成新地址": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
    const hold = holdOf(/\/api\/instances\/[^/]+\/music$/);
    hold.open = true;
    const page = await t.open(inst(PACK, "ext/music"), { host: true, setup: hold.setup });
    await page.click('.ex-src[data-pid="5120"]');
    await page.click('[data-act="start-cast"]');
    await page.waitForSelector('[data-act="stop-cast"]:not([disabled])');
    await page.click('[data-act="vh-menu"]');
    await page.click('#menus .k-menu-it:has-text("手动填写 voice_host")');
    const box = page.locator(".ex-pop input");
    await box.fill("frp.example.com:24454");
    const saved = page.waitForResponse(r => r.request().method() === "PUT" && r.url().endsWith("/voicehost"));
    hold.open = false;
    await box.press("Enter");
    await saved;
    await t.until(() => hold.held.length === 1, "保存以后取状态，还没回来");
    hold.open = true;
    const from = hold.seen;
    await t.until(() => hold.seen > from, "赶上一次轮询", 5000);
    await page.waitForTimeout(200);
    await hold.held[0].go();
    await t.until(async () => (await page.textContent('.ex-ck2[data-ck="remote"] .ex-ckv')).includes("frp.example.com:24454"), "检查清单写着新地址");
  },

  "音乐共享：两次刷新重叠、前一次的状态晚到，新的音源照样列出来": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
    const src = holdOf(/\/api\/music\/sources$/), all = holdOf(/\/api\/instances\/[^/]+\/music$/), gone = d => { d.sources = d.sources.filter(x => x.pid !== 5120); };
    src.open = all.open = true;
    const page = await t.open(inst(PACK, "ext/music"), { host: true, setup: async ctx => { await src.setup(ctx); await all.setup(ctx); } });
    await page.waitForSelector('.ex-src[data-pid="5120"]');
    const save = async name => { await page.fill('[aria-label="我在游戏里的名字"]', name); await page.click('[data-act="save-exclude"]'); };
    src.open = all.open = false;
    await save("Steve_01");
    await t.until(() => all.held.length === 1, "第一次取状态，还没回来");
    all.open = true;
    await save("Steve_02");
    await t.until(() => src.held.length === 1, "第二次已经在取音源");
    await all.held[0].go();
    await page.waitForTimeout(200);
    for (const x of src.held) await x.go(gone); // QQ 音乐已经关了
    src.open = true;
    await page.waitForTimeout(400);
    t.eq(await page.locator('.ex-src[data-pid="5120"]').count(), 0, "关掉的程序不再列着");
  },

  "音乐共享：停止以前发出的轮询晚到，不会又变回正在广播": async t => {
    await t.state({ inst: { name: PACK, status: "running" }, music: { reset: true, inst: { [PACK]: { bridge: "main" } } } });
    const hold = holdOf(/\/api\/instances\/[^/]+\/music$/);
    hold.open = true;
    const page = await t.open(inst(PACK, "ext/music"), { host: true, setup: hold.setup });
    await page.click('.ex-src[data-pid="5120"]');
    await page.click('[data-act="start-cast"]');
    await page.waitForSelector('[data-act="stop-cast"]:not([disabled])');
    hold.open = false;
    await t.until(() => hold.held.length === 1, "一次轮询在路上");
    hold.open = true;
    await page.click('[data-act="stop-cast"]');
    await page.waitForSelector('[data-act="start-cast"]:not([disabled])');
    await hold.held[0].go();
    await page.waitForTimeout(300);
    await page.click('.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="system"]'); // 整页照眼下的状态重画一次
    await page.waitForTimeout(300);
    t.eq([await page.locator('[data-act="start-cast"]').count(), await page.locator(".ex-live").count()], [1, 0], "还是没在广播");
  },

  "检查更新：换完渠道，原来那次检查才回来，同样不写在新渠道下面": async t => {
    await t.state({ version: "3.2.9", releases: [{ tag: "v3.2.9" }, { tag: "v3.3.0", notes: "全新界面" }], stage5: { updateStatus: { phase: "idle" } } });
    const hold = holdOf(/\/api\/update\/check$/, "POST");
    const page = await t.open("#/settings/about", { host: true, setup: hold.setup });
    await page.click('[data-sab="check"]');
    await t.until(() => hold.held.length === 1, "在检查");
    await page.click('.sab-grp[aria-label="版本与更新"] .k-seg [data-value="latest"]');
    await t.until(async () => (await t.state()).config.updateChannel === "latest", "渠道存上了");
    await hold.held[0].go();
    await page.waitForSelector('[data-sab="check"]:not([aria-busy]):not([disabled])');
    await page.waitForTimeout(300);
    t.eq([(await page.textContent(".sab-s")).includes("发现新版本"), await page.locator('[data-sab="dl"]').count()], [false, 0], "不说发现新版本，也没有下载键");
  },

  "重启：等它停下来的时候页头重画过，新画出来的键接着转、不重复发；切到别的服务器看不到它转": async t => {
    const hold = holdOf(/\/restart$/, "POST");
    const page = await t.open(inst(S, "tasks"), { host: true, setup: hold.setup });
    const btn = '.in-acts .k-btn:has-text("重启")', mark = () => page.locator(btn).evaluate(e => e.setAttribute("data-old", ""));
    await page.waitForSelector(btn);
    await mark();
    await page.click(btn);
    await t.until(() => hold.held.length === 1, "发出重启");
    await page.click('.in-tools .in-rb >> nth=0'); // 收藏：页头整块重画
    await page.waitForSelector(`${btn}:not([data-old])`);
    t.ok(await page.locator(btn).evaluate(async e => { const a = getComputedStyle(e.querySelector(".ico")).transform; await new Promise(r => setTimeout(r, 200)); return a !== getComputedStyle(e.querySelector(".ico")).transform; }), "新画出来的接着转");
    await page.click(btn);
    await page.waitForTimeout(150);
    t.eq(hold.seen, 1, "再点不重复发");
    await page.evaluate(h => { location.hash = h; }, inst(PACK, "tasks"));
    await t.until(async () => (await page.textContent(".in-head")).includes(PACK), "切到另一台");
    t.eq(await page.locator(".in-acts .k-spin").count(), 0, "另一台的键没在转");
    await page.evaluate(h => { location.hash = h; }, inst(S, "tasks"));
    await page.waitForSelector(`${btn}[aria-busy="true"]`);
    await hold.held[0].go();
    await t.until(async () => (await page.locator(".in-acts .k-spin").count()) === 0, "重启完收掉");
  },

  "改端口并启动：途中切到别的服务器，启动的还是原来那台": async t => {
    await t.state({ inst: { name: PACK, lastStartError: "端口 25565 被占用", startPortBusy: { port: 25565, owner: S, suggest: 25568 } } });
    const hold = holdOf(/\/properties$/, "PUT"), starts = [];
    const page = await t.open(inst(PACK, "tasks"), { host: true, setup: hold.setup });
    page.on("request", r => { if (r.method() === "POST" && r.url().endsWith("/start")) starts.push(decodeURIComponent(new URL(r.url()).pathname)); });
    await page.click('.in-ntc .k-btn:has-text("改为 25568 并启动")');
    await t.until(() => hold.held.length === 1, "在改端口");
    await page.evaluate(h => { location.hash = h; }, inst(S, "tasks"));
    await t.until(async () => (await page.textContent(".in-head")).includes(S), "切到另一台");
    await hold.held[0].go();
    await t.until(() => starts.length === 1, "发出启动");
    t.eq(starts, [`/api/instances/${PACK}/start`], "启动的是改了端口的那台");
  },

  "往名单里接连加两个人：先查完的那个回来以后，加号还转着，到最后一个查完才停": async t => {
    const hold = holdOf(/\/players$/, "POST");
    const page = await t.open(inst(PACK, "players"), { host: true, setup: hold.setup });
    const box = '[data-pl-col="wl"] .pl-add', busy = () => page.locator(`${box} .pl-plus[aria-busy]`).count();
    for (const n of ["First_1", "Second_2"]) { await page.fill(`${box} input`, n); await page.press(`${box} input`, "Enter"); }
    await t.until(() => hold.held.length === 2, "两个都发出去了");
    await hold.held[0].go();
    await page.waitForSelector('[data-pl-col="wl"] .pl-row[data-pl-name="First_1"]');
    await page.waitForTimeout(200);
    t.eq(await busy(), 1, "第二个还没查完：接着转");
    await hold.held[1].go();
    await t.until(async () => (await busy()) === 0, "都查完了才停");
  },

  "添加模组：上一次的结果正在换上时又搜、又马上失败，报错不会被旧结果盖掉": async t => {
    t.allowErrors = true;
    const page = await t.open(inst(PACK, "addons"), { host: true, setup: ctx => ctx.route("**/api/modcart/search*", r => (new URL(r.request().url()).searchParams.get("category") === "utility" ? r.abort() : r.continue())) });
    await page.click('.k-seg-opt:has-text("添加")');
    await page.waitForSelector(".mc-card[data-pid]");
    await page.waitForTimeout(700);
    await page.evaluate(() => new Promise((done, fail) => {
      const t0 = performance.now();
      document.querySelector('.mc-chip[data-cat="optimization"]').click();
      const look = () => {
        if (performance.now() - t0 > 5000) return fail(new Error("5 秒没等到旧列表淡出"));
        if (Number(getComputedStyle(document.querySelector(".mc-grid")).opacity) === 1) return requestAnimationFrame(look);
        document.querySelector('.mc-chip[data-cat="utility"]').click(); // 旧列表正在淡出
        done();
      };
      look();
    }));
    await page.waitForSelector(".mc-grid-msg .k-state");
    await page.waitForTimeout(700);
    t.eq([await page.locator(".mc-grid-msg .k-state-acts").count(), await page.locator(".mc-card[data-pid]").count()], [1, 0], "报错和重试还在");
  },

  "导入地图：重新扫描的时候添加了启动器文件夹，扫描的旧结果晚到也不会把它弄丢": async t => {
    const hold = holdOf(/\/api\/world\/launchers$/);
    hold.open = true;
    const page = await t.open("#/import/map", { host: true, setup: hold.setup });
    await page.click('button:has-text("从启动器中查找")');
    const again = '[aria-label="重新扫描启动器存档"]';
    await page.waitForSelector(`${again}:not([aria-busy])`);
    hold.open = false;
    await page.click(again);
    await t.until(() => hold.held.length === 1, "在重新扫描");
    const added = page.waitForResponse(r => r.request().method() === "POST" && r.url().endsWith("/api/world/launchers"));
    await page.click("#imp-launcher-add");
    await (await added).finished();
    await page.waitForTimeout(150);
    await hold.held[0].go();
    await page.waitForSelector(`${again}:not([aria-busy])`);
    t.eq(await page.locator('#imp-launcher-list:has-text("PCL 冒险档")').count(), 1, "刚添加的还在");
  },
};
