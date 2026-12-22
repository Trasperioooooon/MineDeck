// 从旧界面 tests.js 挪过来的回归用例（第二批：工具箱、全局设置、AI 助手抽屉、外链与无障碍）。
// 重点盯会丢改动、跨窗口互相覆盖、越权操作、发错请求体、看不到报错的行为；
// 挪的时候查出新界面自己的一些毛病，修好以后用例也并在这里（2026-12-21）。
"use strict";

const MR = "#/toolbox/mrpack";
const DRAFT = "**/api/toolbox/mrpack/draft";

// 开第二个页面（同上下文、同仿真后端，照旧界面 twoWin 的摆法）
async function openSecondPage(t, hash) {
  const p = await t.ctx.newPage();
  p.setDefaultTimeout(5000);
  p.on("pageerror", e => t.errors.push(String(e.stack || e.message)));
  p.on("console", m => { if (m.type() === "error") t.errors.push("控制台：" + m.text()); });
  await p.goto(t.url("/next/" + hash));
  return p;
}

// 记下页面发过的所有 PUT /api/toolbox/mrpack/draft 请求体（含序号头）
function watchDraftPuts(page) {
  const list = [];
  page.on("request", req => {
    if (req.method() !== "PUT" || !req.url().includes("/api/toolbox/mrpack/draft")) return;
    let body = null;
    try { body = JSON.parse(req.postData() || "{}"); } catch { body = req.postData(); }
    list.push({ body, seq: req.headers()["x-draft-seq"], client: req.headers()["x-draft-client"] });
  });
  return list;
}

const draftOf = t => t.mock.state.toolbox.draft;

module.exports = {
  // ===== 工具箱整合包草稿的自动保存（旧 L8108 / L8130 / L8155 / L8173 / L8204，中高）=====

  "工具箱整合包草稿：第一次自动保存在途时把名称改回原样，回来以后补发改回的值，存着的和表单上的一样": async t => {
    const page = await t.open(MR);
    await page.waitForSelector("#mp-name");
    const orig = await page.inputValue("#mp-name");
    const puts = watchDraftPuts(page);
    // 只扣住第一次 PUT（不送达后端），放行以前它不回来
    let release, n = 0;
    const gate = new Promise(r => { release = r; });
    await page.route(DRAFT, async route => {
      if (route.request().method() === "PUT" && n++ === 0) await gate;
      return route.continue();
    });
    await page.fill("#mp-name", "改了又改回去");
    await t.until(() => puts.length === 1, "第一次自动保存应发出");
    t.eq(puts[0].body, { name: "改了又改回去" }, "第一次只发改过的名称");
    await page.fill("#mp-name", orig); // 第二次防抖到了，第一次还没回来
    await t.until(() => puts.length === 2, "改回原样后应补发");
    t.eq(puts[1].body, { name: orig }, "补发的是改回去的名称");
    release();
    await t.until(async () => draftOf(t).name === orig, "后端存着的应是改回去的名称");
    t.eq(await page.inputValue("#mp-name"), orig, "表单上的名称没被在途的旧响应改回");
    t.eq(draftOf(t).name, orig, "晚到的旧序号请求不能把新值改回");
  },

  "工具箱整合包草稿：第一次保存已落盘但响应还在途时又改简介并马上整页刷新，排着的简介靠 pagehide 兜底存上": async t => {
    const page = await t.open(MR);
    await page.waitForSelector("#mp-name");
    // 第一次 PUT：先送到后端存下，回给页面的响应扣住（客户端还以为在途）
    let release, n = 0, firstStored = false;
    const gate = new Promise(r => { release = r; });
    await page.route(DRAFT, async route => {
      if (route.request().method() === "PUT" && n++ === 0) {
        const resp = await route.fetch();
        firstStored = true;
        await gate;
        try { await route.fulfill({ response: resp }); } catch { /* 页面已经刷新了 */ }
        return;
      }
      return route.continue();
    });
    await page.fill("#mp-name", "刷新前改的名字");
    await t.until(async () => firstStored && draftOf(t).name === "刷新前改的名字", "第一次应已落盘、响应还扣着");
    await page.fill("#mp-sum", "刷新前写的简介");
    await page.reload(); // 不等防抖结束立刻刷新：pagehide 用 keepalive 把简介送出
    await page.waitForSelector("#mp-name");
    await t.until(async () => draftOf(t).summary === "刷新前写的简介", "刷新以前写的简介应存上");
    const d = draftOf(t);
    t.ok(d.name === "刷新前改的名字" && d.summary === "刷新前写的简介", "刷新以前改的两样都应存上：" + JSON.stringify(d));
    release();
  },

  "工具箱整合包草稿：先发出的旧序号请求被卡住、刷新时新值先落盘，放行旧请求也不把新值改回": async t => {
    // 仿真后端按 body 扣住「较早发出的旧名」那次 PUT（flushHeaders 让请求确实抵达后端）
    await t.state({ holdReq: { method: "PUT", path: "/api/toolbox/mrpack/draft", body: { name: "较早发出的旧名" }, flushHeaders: true } });
    const page = await t.open(MR);
    await page.waitForSelector("#mp-name");
    await page.fill("#mp-name", "较早发出的旧名");
    await t.until(async () => (t.mock.state.heldReqs || []).length >= 1, "先发出的请求应已抵达仿真后端并被扣住");
    await page.fill("#mp-name", "后来改的新名"); // 还在防抖，立刻刷新由 pagehide 送出新名（先落盘）
    await page.reload();
    await page.waitForSelector("#mp-name");
    await t.until(async () => draftOf(t).name === "后来改的新名", "刷新时送出的新名应先落盘");
    await t.state({ releaseHold: true });
    await page.waitForTimeout(300); // 旧请求放行后有机会落盘
    t.eq(draftOf(t).name, "后来改的新名", "乱序到达的旧请求不能把新值改回：" + JSON.stringify(draftOf(t)));
    await t.state({ holdReq: null });
  },


  "工具箱整合包草稿：上一次保存刚回来、防抖期内又改了简介就整页刷新，新简介仍能送出存上": async t => {
    const page = await t.open(MR);
    await page.waitForSelector("#mp-name");
    const firstDone = page.waitForResponse(r => r.url().includes("/api/toolbox/mrpack/draft") && r.request().method() === "PUT");
    await page.fill("#mp-name", "先存好的名称");
    await firstDone; // 确认第一次已完成且已无在途请求
    await t.until(async () => draftOf(t).name === "先存好的名称", "第一次应已落盘");
    await page.fill("#mp-sum", "防抖期里刷新前的简介");
    await page.reload(); // 不等 400ms 防抖结束立刻刷新
    await page.waitForSelector("#mp-name");
    await t.until(async () => draftOf(t).summary === "防抖期里刷新前的简介", "防抖期里刷新也应触发 pagehide 送出新改动");
    const d = draftOf(t);
    t.ok(d.name === "先存好的名称" && d.summary === "防抖期里刷新前的简介", "两样都应存上：" + JSON.stringify(d));
  },

  // ===== 隧道行的报错与凭据（旧 L775；另补部分覆盖 L2474 的差口）=====

  "隧道行：凭据解不开时显示原因、不拿上次的公网地址充数且启动键拦下；停着报过错的隧道显示本次错误与上次地址；别的隧道不受影响": async t => {
    // t1 解绑服务器、停着，好让行尾的启停键出来；credBroken 让它的凭据解不开
    await t.state({ credBroken: "t1", tunnel: { id: "t1", running: false, boundInstance: "" } });
    let page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-row[data-t]");
    const rowText = id => page.locator(`.stn-row[data-t="${id}"]`).textContent();
    const t1 = await rowText("t1");
    t.ok(t1.includes("凭据无法解密"), "解不开的隧道应显示原因：" + t1);
    t.ok(!t1.includes("openfrp.top"), "解不开的隧道不应显示上次的公网地址：" + t1);
    t.eq(await page.locator('.stn-row[data-t="t1"] [data-a="run"]').getAttribute("aria-disabled"), "true", "凭据解不开时启动键应被拦下");
    const t2 = await rowText("t2");
    t.ok(!t2.includes("凭据无法解密"), "别的隧道不受影响：" + t2);

    // 停着、报过错、又有上次公网地址的平台隧道：错误与「上次」地址都要显示（部分覆盖 L2474 的差口）
    await t.state({ credBroken: "", tunnel: { id: "t1", lastError: "login to the server failed: dial tcp: i/o timeout" } });
    page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-row[data-t]");
    const r1 = await rowText("t1");
    t.ok(r1.includes("连接失败"), "停着报过错的隧道应显示连接失败胶囊：" + r1);
    const pillTip = await page.locator('.stn-row[data-t="t1"] .stn-pill').getAttribute("data-tip");
    t.ok((pillTip || "").includes("i/o timeout"), "胶囊悬停应带本次错误的原文：" + pillTip);
    t.ok(r1.includes("cn-sz-bgp-1.openfrp.top:23456") && r1.includes("上次"), "停着时仍显示上次的公网地址并标「上次」：" + r1);
    t.ok(await page.locator('.stn-row[data-t="t1"] [data-a="copy"]').isVisible(), "上次地址应可复制");
  },

  // ===== 外观（旧 L492）=====

  "外观：存储了无效的配色方案名时回退到默认「方块」": async t => {
    const page = await t.open("#/", {
      setup: async ctx => { await ctx.addInitScript(() => { try { localStorage.setItem("amh_scheme", "bogus"); } catch {} }); },
    });
    await page.waitForSelector(".hm-hd");
    t.eq(await page.evaluate(() => document.documentElement.dataset.scheme), "craft", "无效方案名应回退到 craft");
    // 合法值照常用
    const page2 = await t.open("#/", {
      setup: async ctx => { await ctx.addInitScript(() => { try { localStorage.setItem("amh_scheme", "nord"); } catch {} }); },
    });
    await page2.waitForSelector(".hm-hd");
    t.eq(await page2.evaluate(() => document.documentElement.dataset.scheme), "nord", "合法方案名不应被改掉");
  },

  // ===== 设置 → AI（旧 L2319 高；另补部分覆盖 L1150 的差口：局域网整页只读）=====

  "设置→AI：局域网打开时只能看——MCP 开关禁用、重置令牌与复制配置拦下并提示仅本机修改，整页不发写请求，也不连 /api/mcp/events 事件流": async t => {
    const now = new Date().toISOString();
    await t.state({
      local: false,
      ai: { reset: true, local: false, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-lan" },
      mcp: { reset: true, enabled: true, clients: [{ name: "claude-ai", title: "Claude", version: "0.14.2", transport: "stdio", protocol: "2025-06-18", first: now, last: now, calls: 3 }] },
      asst: { reset: true },
    });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    const writes = [];
    page.on("request", r => { if (r.method() !== "GET") writes.push(r.method() + " " + new URL(r.url()).pathname); });
    await t.until(() => page.locator(".sai-mcp").isVisible(), "MCP 详情应展开（已开启）");

    // MCP 区：开关禁用、重置令牌与复制配置被 hold 并说仅本机修改
    const mcpSw = page.locator('.sai-sec:has-text("MCP 接口") [role="switch"]');
    t.eq(await mcpSw.getAttribute("aria-disabled"), "true", "局域网时 MCP 开关应禁用");
    t.eq(await page.locator('[data-sai="token"]').getAttribute("aria-disabled"), "true", "重置令牌应被拦下");
    t.eq(await page.locator('[data-sai="snips"]').getAttribute("aria-disabled"), "true", "复制配置应被拦下");
    await mcpSw.click({ force: true });
    await page.locator('[data-sai="token"]').click({ force: true });
    await page.locator('[data-sai="snips"]').click({ force: true });
    await page.waitForTimeout(150);
    t.eq(await page.locator(".k-dlg").count(), 0, "点被拦下的键不应弹出确认框");

    // 整页只读（部分覆盖 L1150 的差口）：服务商/Key/模型/额度/单价/停用/读文件档都不可改
    t.ok(await page.locator('input[data-in="key"]').isDisabled(), "Key 框应禁用");
    t.ok(await page.locator('input[data-in="baseUrl"]').isDisabled(), "地址框应禁用");
    t.ok(await page.locator('input[data-in="model"]').isDisabled(), "模型框应禁用");
    t.eq(await page.locator('[data-sai="off"]').getAttribute("aria-disabled"), "true", "停用 AI 应被拦下");
    t.eq(await page.locator('[data-sai="addprice"]').getAttribute("aria-disabled"), "true", "添加自填单价应被拦下");
    t.eq(await page.locator('[data-sai="clearkey"]').getAttribute("aria-disabled"), "true", "清除 Key 应被拦下");
    t.ok(await page.locator(".sai-mcp").textContent().then(s => (s || "").includes("claude-ai")), "连过的 AI 工具照常只读显示");

    // 外部 AI 来了提案：不连事件流、不提示
    await t.state({ mcp: { propose: { op: "instance.props.set", title: "修改 server.properties", actor: "Claude Desktop" } } });
    await page.waitForTimeout(400);
    t.ok(!writes.some(w => w.includes("/api/mcp/events")), "局域网不该连 /api/mcp/events 事件流：" + writes.join(", "));
    t.ok(!(await page.locator(".toast").allTextContents()).some(x => x.includes("外部 AI")), "局域网不提示外部 AI 的请求");
    t.eq(writes, [], "局域网打开设置页、全程不该发任何写请求：" + writes.join(", "));
  },

  // ===== 设置 → AI 自填单价（旧 L7995，中高）=====

  "设置→AI：两个窗口各自增删自填单价只按条发，一边加的条目不被另一边删掉": async t => {
    await t.state({
      ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-two-win",
        prices: [{ model: "old-model", currency: "CNY", input: 1, output: 2 }] },
    });
    const pa = await t.open("#/settings/ai");
    await pa.waitForSelector(".sai");
    const pb = await openSecondPage(t, "#/settings/ai");
    await pb.waitForSelector(".sai");
    const puts = { a: [], b: [] };
    for (const [p, k] of [[pa, "a"], [pb, "b"]]) {
      p.on("request", r => {
        if (r.method() === "PUT" && r.url().includes("/api/ai/prices")) puts[k].push(JSON.parse(r.postData() || "{}"));
      });
    }
    // A 加一条
    await pa.click('[data-sai="addprice"]');
    await pa.waitForSelector('.k-mask:not(.is-leave) [data-pf="model"] input');
    await pa.fill('.k-mask:not(.is-leave) [data-pf="model"] input', "new-model");
    await pa.fill('.k-mask:not(.is-leave) [data-pf="in"] input', "3");
    await pa.fill('.k-mask:not(.is-leave) [data-pf="out"] input', "4");
    await pa.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => puts.a.length === 1, "A 应发出添加请求");
    t.eq(puts.a[0], { addPrices: [{ model: "new-model", currency: "CNY", input: 3, output: 4 }] }, "A 只发加的那条");
    // B（表还是旧的）删掉另一条
    await pb.click('.sai-pr[data-m="old-model"] .sai-px');
    await t.until(() => puts.b.length === 1, "B 应发出删除请求");
    t.eq(puts.b[0], { removePrices: ["old-model"] }, "B 只发删的那条");
    // 两边改的都在：A 加的还在，old-model 被删
    await t.until(async () => {
      const ps = t.mock.state.ai.prices.map(c => c.model);
      return ps.length === 1 && ps[0] === "new-model";
    }, "A 加的条目应还在、old-model 应被删掉：" + JSON.stringify(t.mock.state.ai.prices));
    await t.until(async () => (await pb.locator(".sai-pr[data-m=\"new-model\"]").count()) === 1, "B 按回来的整份设置重画，看得到 A 加的");
  },

  // ===== 设置 → AI 请求守卫（部分覆盖 L837 / L889 的差口）=====

  "设置→AI：同网站只改路径保存不弹确认、请求不带 Key 且旧 Key 保留；换到别的网站保存要先确认（取消不存）；有未保存修改时点测试连接不发请求": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-keep-me" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    const puts = [], tests = [];
    page.on("request", r => {
      const u = new URL(r.url()).pathname;
      if (r.method() === "PUT" && u === "/api/ai/provider") puts.push(JSON.parse(r.postData() || "{}"));
      if (r.method() === "POST" && u === "/api/ai/test") tests.push(1);
    });
    const urlIn = page.locator('input[data-in="baseUrl"]');
    // 等保存条不再忙（保存 promise 含刷新程序信息的请求，慢网络下会比请求本身晚一点结束）
    const saveDone = () => t.until(async () => (await page.locator(".k-sbar-save").getAttribute("aria-busy")) === null, "保存应完成", 8000);

    // 1. 同网站只改路径：不弹确认，请求不带 key，旧 Key 保留
    await urlIn.fill("https://api.deepseek.com/v1");
    await page.click(".k-sbar-save");
    await t.until(() => puts.length === 1, "同网站改路径应直接保存");
    await saveDone();
    t.eq(await page.locator(".k-dlg").count(), 0, "同网站改路径不应弹清 Key 确认框");
    t.ok(!("key" in puts[0]), "请求不该带 Key：" + JSON.stringify(puts[0]));
    t.eq(t.mock.state.ai.key, "sk-keep-me", "同网站改路径旧 Key 应保留");

    // 2. 换到别的网站：保存条提示会清 Key，点保存先确认；取消不存
    await urlIn.fill("https://api.example.com/v1");
    await t.until(async () => ((await page.locator(".k-sbar").textContent()) || "").includes("保存将清除旧 API Key"), "换域名时保存条应提示将清除旧 Key");
    await page.click(".k-sbar-save");
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    t.ok(((await page.locator(".k-mask:not(.is-leave) .k-dlg").textContent()) || "").includes("清除旧 API Key"), "应弹清除旧 Key 的确认框");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="cancel"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await saveDone();
    t.eq(puts.length, 1, "取消确认不应发保存请求");
    t.eq(t.mock.state.ai.key, "sk-keep-me", "取消后旧 Key 不动");
    // 确认：发保存，后端按换域名清掉旧 Key
    await page.click(".k-sbar-save");
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => puts.length === 2, "确认后应发保存请求");
    await saveDone();
    await t.until(async () => t.mock.state.ai.key === "", "确认后旧 Key 应被清掉");

    // 3. 有未保存修改时点测试连接：按钮 hold 住，强制点也不发 /api/ai/test
    await page.fill('input[data-in="model"]', "deepseek-v4-pro");
    await t.until(async () => (await page.locator('[data-sai="test"]').getAttribute("aria-disabled")) === "true", "有未保存修改时测试连接应被 hold");
    await page.locator('[data-sai="test"]').click({ force: true });
    await page.waitForTimeout(200);
    t.eq(tests.length, 0, "有未保存修改时不应发 /api/ai/test");
  },

  "设置→AI：存着的 Key 读不出来（钥匙串锁着）时换到别的网站，保存也要先问；解锁后不刷新这一页再点保存也一样": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-locked", keyBroken: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    const puts = [];
    page.on("request", r => { if (r.method() === "PUT" && new URL(r.url()).pathname === "/api/ai/provider") puts.push(1); });
    const dlg = ".k-mask:not(.is-leave) .k-dlg";

    await page.fill('input[data-in="baseUrl"]', "https://api.example.com/v1");
    await t.until(async () => ((await page.locator(".k-sbar").textContent()) || "").includes("保存将清除旧 API Key"), "保存条应提示将清除旧 Key");
    t.mock.state.ai.keyBroken = false; // 用户这时解了锁：Key 其实是好的，页面还不知道
    await page.click(".k-sbar-save");
    await page.waitForSelector(dlg);
    t.ok(((await page.locator(dlg).textContent()) || "").includes("清除旧 API Key"), "应弹清除旧 Key 的确认框");
    await page.click(dlg + ' [data-key="cancel"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    t.eq([puts.length, t.mock.state.ai.key], [0, "sk-locked"], "取消以后不发保存请求，旧 Key 不动");

    await page.click(".k-sbar-save");
    await page.waitForSelector(dlg);
    await page.click(dlg + ' [data-key="ok"]');
    await t.until(() => puts.length === 1 && t.mock.state.ai.key === "", "确认以后才保存，旧 Key 清掉");
  },

  "设置→AI：换到不用 Key 的 Ollama，保存也要先问再清旧 Key，说的是换回来要重填、不劝人填新 Key；旧 Key 读不出来时也一样": async t => {
    const dlg = ".k-mask:not(.is-leave) .k-dlg";
    for (const keyBroken of [false, true]) {
      const at = keyBroken ? "旧 Key 读不出来：" : "旧 Key 好的：";
      await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-before-ollama", keyBroken } });
      const page = await t.open("#/settings/ai");
      await page.waitForSelector(".sai");
      const puts = [];
      page.on("request", r => { if (r.method() === "PUT" && new URL(r.url()).pathname === "/api/ai/provider") puts.push(1); });

      const pick = async name => { await page.click('.sai-f[data-k="preset"] .k-select'); await page.click(`.k-menu .k-menu-it:has-text("${name}")`); };
      const tip = () => page.evaluate(() => [...document.querySelectorAll(".k-sbar [data-tip]")].find(e => e.textContent === "保存将清除旧 API Key")?.dataset.tip || "");
      await pick("通义千问");
      await t.until(async () => (await tip()).includes("填入新 API Key"), at + "先选别家：保存条提示将清除旧 Key，可以先填新的");
      await pick("Ollama");
      await page.fill('input[data-in="model"]', "qwen3:8b");
      await t.until(async () => (await tip()).includes("换回原服务商"), async () => at + "改选 Ollama：保存条的提示要跟着换，实际：" + await tip());
      t.mock.state.ai.keyBroken = false; // 读不出来的那一轮：用户这时解了锁，页面还不知道
      await page.click(".k-sbar-save");
      await page.waitForSelector(dlg);
      const text = (await page.locator(dlg).textContent()) || "";
      t.ok(text.includes("Ollama") && text.includes("无需 API Key") && text.includes("重新填写") && !text.includes("输入新 API Key"), at + "确认框的说法：" + text);
      await page.click(dlg + ' [data-key="cancel"]');
      await page.waitForSelector(".k-mask", { state: "detached" });
      t.eq([puts.length, t.mock.state.ai.preset, t.mock.state.ai.key], [0, "deepseek", "sk-before-ollama"], at + "取消以后什么都不动");

      await page.click(".k-sbar-save");
      await page.waitForSelector(dlg);
      await page.click(dlg + ' [data-key="ok"]');
      await t.until(() => puts.length === 1 && t.mock.state.ai.preset === "ollama" && t.mock.state.ai.key === "", at + "确认以后才换过去、清掉旧 Key");
    }
  },

  // ===== 设置 → AI 局域网助手开关（部分覆盖 L1502 的差口）=====

  "设置→AI：拨动「局域网可用 AI 助手」开关即时发 PUT /api/ai/assistant，关掉传 lan: false、打开传 lan: true": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-lan-sw" }, asst: { reset: true, lan: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    const puts = [];
    page.on("request", r => {
      if (r.method() === "PUT" && new URL(r.url()).pathname === "/api/ai/assistant") puts.push(JSON.parse(r.postData() || "{}"));
    });
    const sw = page.locator('.sai-sw-wrap:has-text("局域网可用 AI 助手") [role="switch"]');
    await t.until(() => sw.isVisible(), "应找到局域网助手开关");
    t.eq(await sw.getAttribute("aria-checked"), "true", "初始应是开着的（asst.lan=true）");
    await sw.click();
    await t.until(() => puts.length === 1, "关掉应即时发请求");
    t.eq(puts[0], { lan: false }, "关掉传 lan: false");
    t.eq(t.mock.state.asst.lan, false, "后端应记成关着");
    await sw.click();
    await t.until(() => puts.length === 2, "打开应即时发请求");
    t.eq(puts[1], { lan: true }, "打开传 lan: true");
    t.eq(t.mock.state.asst.lan, true, "后端应记成开着");
  },

  // ===== 设置 → AI 的 MCP 令牌（部分覆盖 L2226 的差口）=====

  "设置→AI：MCP 重置令牌要先确认，取消不发请求，确认后发 POST /api/mcp/token 换成新令牌": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-mcp" }, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    await t.until(() => page.locator(".sai-mcp").isVisible(), "MCP 详情应展开");
    const posts = [];
    page.on("request", r => { if (r.method() === "POST" && new URL(r.url()).pathname === "/api/mcp/token") posts.push(1); });
    const tokBefore = t.mock.state.mcp.token;
    t.ok(tokBefore, "开启时应已生成令牌");
    await page.click('[data-sai="token"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    t.ok(((await page.locator(".k-mask:not(.is-leave) .k-dlg").textContent()) || "").includes("旧令牌"), "重置前要说明旧令牌失效");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="cancel"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.waitForTimeout(150);
    t.eq(posts.length, 0, "取消不应发重置请求");
    t.eq(t.mock.state.mcp.token, tokBefore, "取消后令牌不变");
    await page.click('[data-sai="token"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => posts.length === 1, "确认后应发 POST /api/mcp/token");
    await t.until(async () => t.mock.state.mcp.token !== tokBefore, "令牌应更换");
  },

  // ===== 关于页 Webhook（部分覆盖 L2914 的差口）=====

  "关于页：局域网打开时 Webhook 只显示遮罩，原样传回不覆盖真地址，改一半带 *** 被就地拦下，填完整新地址照常存": async t => {
    await t.state({ local: false, webhookUrl: "https://hooks.example.com/secret-token-path" });
    const page = await t.open("#/settings/about");
    await page.waitForSelector(".sab");
    const puts = [];
    page.on("request", r => { if (r.method() === "PUT" && new URL(r.url()).pathname === "/api/config") puts.push(JSON.parse(r.postData() || "{}")); });
    const hookIn = page.locator('input[aria-label="Webhook 地址"]');
    await t.until(async () => (await hookIn.inputValue()).includes("***"), "局域网应只显示遮罩过的地址");
    const shown = await hookIn.inputValue();
    t.ok(!shown.includes("secret-token-path"), "遮罩不应露出真实路径：" + shown);

    // 原样传回遮罩串（没改）：不该发请求、更不该把 *** 存进后端
    await hookIn.press("Enter");
    await page.waitForTimeout(250);
    t.eq(puts.length, 0, "没改动时不应发保存请求");
    t.eq(t.mock.state.config.webhookUrl, "https://hooks.example.com/secret-token-path", "后端真实地址不应被遮罩串覆盖");

    // 改了一半还带着 ***：保存键被 hold 住并说明原因，强制点也不发请求
    await hookIn.fill("https://hooks.example.com/***extra");
    await t.until(async () => (await page.locator('[data-sab="hook"]').getAttribute("aria-disabled")) === "true", "带 *** 改一半时保存键应被 hold");
    t.ok(((await page.locator('[data-sab="hook"]').getAttribute("data-tip")) || "").includes("***"), "hold 的原因应说清 *** 是隐藏部分");
    await page.locator('[data-sab="hook"]').click({ force: true });
    await page.waitForTimeout(200);
    t.eq(puts.length, 0, "带 *** 的半截地址不应发请求");
    t.eq(t.mock.state.config.webhookUrl, "https://hooks.example.com/secret-token-path", "后端地址仍不动");

    // 填完整的新地址：保存键解锁，照常保存
    await hookIn.fill("https://hooks.example.com/new-full-path");
    await t.until(async () => (await page.locator('[data-sab="hook"]').getAttribute("aria-disabled")) === null, "填完整新地址后保存键应解锁");
    await page.click('[data-sab="hook"]');
    await t.until(() => puts.length === 1, "填完整新地址应发保存请求");
    t.eq(puts[0].webhookUrl, "https://hooks.example.com/new-full-path", "请求体应带完整新地址");
    await t.until(async () => t.mock.state.config.webhookUrl === "https://hooks.example.com/new-full-path", "后端应存上新地址");
  },

  // ===== 关于页退出确认（部分覆盖 L4647 的差口）=====

  "关于页：点「退出 MineDeck」先弹确认，取消不发 /api/shutdown": async t => {
    const page = await t.open("#/settings/about");
    await page.waitForSelector(".sab");
    const posts = [];
    page.on("request", r => { if (r.method() === "POST" && new URL(r.url()).pathname === "/api/shutdown") posts.push(JSON.parse(r.postData() || "{}")); });
    await page.click('[data-sab="quit"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    t.ok(((await page.locator(".k-mask:not(.is-leave) .k-dlg").textContent()) || "").includes("退出 MineDeck"), "应先弹退出确认框");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="cancel"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.waitForTimeout(200);
    t.eq(posts.length, 0, "取消退出不应发 /api/shutdown");
    t.ok(await page.locator(".sab").isVisible(), "取消后仍留在设置页");
  },

  // ===== 外链（旧 L4853，中高）=====

  "外部链接：局域网浏览器里（没有 hostOpenURL）外链照浏览器自己的规矩开，window.open 不动": async t => {
    // 外链地址一律离线托管，不访问网络
    const offline = async ctx => {
      await ctx.route("https://aka.ms/**", r => r.fulfill({ contentType: "text/html", body: "<title>off</title>ok" }));
      await ctx.route("https://www.openfrp.net/**", r => r.fulfill({ contentType: "text/html", body: "<title>off</title>ok" }));
    };
    // 首启引导页里有裸外链 <a href="https://aka.ms/MinecraftEULA" target="_blank">（页面自己不接点击）
    await t.state({ onboarded: false });
    const page = await t.open("#/", { setup: offline });
    await page.waitForSelector(".wl-page a[href=\"https://aka.ms/MinecraftEULA\"]");
    await page.evaluate(() => {
      window.__linkEv = [];
      for (const ty of ["click", "auxclick"]) {
        addEventListener(ty, e => { if (e.target instanceof Element && e.target.closest("a")) window.__linkEv.push(ty + (e.defaultPrevented ? "（被拦）" : "")); });
      }
    });
    const link = page.locator('.wl-page a[href="https://aka.ms/MinecraftEULA"]');
    for (const opts of [{}, { button: "middle" }]) {
      const [pop] = await Promise.all([page.context().waitForEvent("page"), link.click(opts)]);
      if (!opts.button) {
        await pop.waitForLoadState();
        t.eq(pop.url(), "https://aka.ms/MinecraftEULA", "左键应由浏览器自己开新标签页：" + pop.url());
      }
      await pop.close();
    }
    t.eq(await page.evaluate(() => window.__linkEv), ["click", "auxclick"], "局域网浏览器里点外链不该被页面拦下：" + JSON.stringify(await page.evaluate(() => window.__linkEv)));
    t.ok(page.url().includes("#/"), "主窗口不应被带到别的网站：" + page.url());
    const st = await page.evaluate(() => ({ native: /\[native code\]/.test(Function.prototype.toString.call(window.open)), hook: typeof window.__mdOpenURLFailed }));
    t.ok(st.native && st.hook === "undefined", "局域网浏览器里不该改 window.open、不该注入 __mdOpenURLFailed：" + JSON.stringify(st));

    // 关于页的外链按钮走 host.openURL：浏览器里应退回原生 window.open 开新标签页
    await t.state({ onboarded: true });
    const page2 = await t.open("#/settings/about", { setup: offline });
    await page2.waitForSelector('.sab [aria-label="打开 https://www.openfrp.net"]');
    const [pop2] = await Promise.all([page2.context().waitForEvent("page"), page2.click('.sab [aria-label="打开 https://www.openfrp.net"]')]);
    await pop2.waitForLoadState();
    t.eq(pop2.url(), "https://www.openfrp.net/", "openURL 在浏览器里应退回浏览器自己开：" + pop2.url());
    await pop2.close();
    t.ok(page2.url().includes("#/settings/about"), "主窗口不应跳走：" + page2.url());
  },
};

const AI_ON = { preset: "claude", protocol: "anthropic", baseUrl: "https://api.anthropic.com", model: "claude-sonnet-4-5", key: "sk-ant-test-key" };

async function openDrawer(t) {
  const page = t.page;
  await page.click('[data-dock="ai"]');
  await t.until(() => page.locator(".as-dw:not([hidden])").isVisible(), "AI 助手抽屉应打开");
  await t.until(() => page.locator(".as-ta").isVisible(), "输入框应就绪");
  return page;
}

async function sendMsg(page, text) {
  await page.fill(".as-ta", text);
  await page.keyboard.press("Enter");
}

// 抽屉里助手消息的快照（只取 .as-a，用户消息与提示行另用选择器断言）：思考块（标题/是否展开/字数）、正文、工具行、中断标记
const snapMsgs = page => page.evaluate(() => [...document.querySelectorAll(".as-msgs > .as-a")].map(el => ({
  cls: el.className,
  think: el.querySelector(":scope > .as-thk") ? {
    open: el.querySelector(":scope > .as-thk").classList.contains("is-open"),
    head: (el.querySelector(".as-thh > span") || {}).textContent || "",
    len: (el.querySelector(".as-thb") || {}).textContent?.length || 0,
  } : null,
  md: !!el.querySelector(":scope > .as-md"),
  mdText: (el.querySelector(":scope > .as-md") || {}).textContent || "",
  tools: el.querySelectorAll(":scope > .as-tls > *").length,
  partial: !!el.querySelector(":scope > .as-pt"),
  typing: (el.querySelector(":scope > .as-ty") || {}).textContent || "",
})));
const busy = page => page.locator(".as-snd.is-stop").isVisible();
const contBtn = page => page.locator(".as-stl button:has-text(\"继续回复\")");

Object.assign(module.exports, {
  // ===== AI 助手抽屉（旧 L1593 / L1627 / L1662 / L1681 / L1698 / L1721 / L1734 / L1761；另补 L1643 差口）=====

  "AI 助手：思考默认折叠，进行中摘要写「思考中…」，开始调工具或有了正文就写「思考」；下一轮开始后上一条不停在「思考中…」；展开的思考在流式更新后保持展开": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true, slow: 150 } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "服务器有点卡");
    // 第一轮只有思考：默认折叠，摘要「思考中…」
    await t.until(async () => {
      const m = await snapMsgs(page);
      return m.length === 1 && m[0].think && m[0].think.head === "思考中…";
    }, "第一条应开始思考");
    let m = await snapMsgs(page);
    t.ok(!m[0].think.open && !m[0].md && await busy(page), "思考进行中、还没正文：默认折叠，摘要写「思考中…」：" + JSON.stringify(m));
    const len0 = m[0].think.len;
    // 展开思考并打上标记，流式更新时应保持展开、元素不换
    await page.click(".as-msgs > .as-a .as-thh");
    await page.evaluate(() => { document.querySelector(".as-msgs > .as-a .as-thk").dataset.mark = "1"; });
    await t.until(async () => (await snapMsgs(page))[0].think.len > len0, "思考的文字接着增加");
    const mid = await page.evaluate(() => {
      const thk = document.querySelector(".as-msgs > .as-a .as-thk");
      return { open: thk.classList.contains("is-open"), mark: thk.dataset.mark || "" };
    });
    t.ok(mid.open && mid.mark === "1", "流式更新时展开的思考应保持展开（元素没换）：" + JSON.stringify(mid));
    // 开始调工具：摘要切成「思考」
    await t.until(async () => {
      const s = await snapMsgs(page);
      return s[0].typing.includes("正在调用") || s[0].tools > 0;
    }, "应开始调用工具");
    m = await snapMsgs(page);
    t.eq(m[0].think.head, "思考", "开始调工具后摘要不该还是「思考中…」：" + JSON.stringify(m[0].think));
    t.ok(m[0].think.open, "展开的思考在工具执行期间应保持展开");
    // 第二轮开始：上一条不再停在「思考中…」，新一条默认折叠、摘要「思考中…」
    await t.until(async () => (await snapMsgs(page)).length === 2, "第二条应开始");
    m = await snapMsgs(page);
    t.eq(m[0].think.head, "思考", "下一轮开始后，上一条的摘要不该停在「思考中…」：" + JSON.stringify(m[0].think));
    t.ok(m[0].think.open, "上一条展开的思考应保持展开");
    t.ok(m[1].think && m[1].think.head === "思考中…" && !m[1].think.open && !m[1].md, "第二条思考进行中：默认折叠、摘要「思考中…」：" + JSON.stringify(m[1]));
    // 第二条有了正文：摘要切成「思考」
    await t.until(async () => (await snapMsgs(page))[1].md, "第二条应开始出正文");
    m = await snapMsgs(page);
    t.eq(m[1].think.head, "思考", "有了正文之后摘要应是「思考」：" + JSON.stringify(m[1].think));
    // 回复结束：都不再是「思考中…」，第一条仍展开、第二条仍折叠
    await t.state({ asst: { slow: 0 } });
    await t.until(() => page.locator(".as-cd.is-pending").isVisible(), "应停在确认卡片上", 8000);
    await t.until(async () => !(await busy(page)), "回复应结束");
    m = await snapMsgs(page);
    t.ok(m.every(x => !x.think || x.think.head === "思考"), "结束后不应还留着「思考中…」：" + JSON.stringify(m.map(x => x.think)));
    t.ok(m[0].think.open && !m[1].think.open, "结束时第一条的思考仍展开、第二条仍折叠：" + JSON.stringify(m.map(x => x.think && x.think.open)));
  },

  "AI 助手：思考到一半点停止，只有思考的这一条撤掉、提问撤回可放回输入框，不留下停在「思考中…」的消息": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true, slow: 150 } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "服务器有点卡");
    await t.until(async () => {
      const m = await snapMsgs(page);
      return m.length === 1 && m[0].think && m[0].think.head === "思考中…" && !m[0].md;
    }, "应开始思考（还没有正文）");
    await page.click(".as-snd");
    await t.until(async () => !(await busy(page)), "停止后应不再忙");
    const m = await snapMsgs(page);
    t.eq(m.length, 0, "只有思考的那一条助手消息应撤掉：" + JSON.stringify(m.map(x => x.cls)));
    const body = await page.locator(".as-msgs").textContent();
    t.ok(!body.includes("思考中…"), "不应留下停在「思考中…」的消息：" + body.slice(0, 200));
    t.ok(body.includes("已停止"), "应提示已停止：" + body.slice(0, 200));
    t.ok(await page.locator(".as-u.is-wd").isVisible(), "提问应撤回");
    t.ok(await page.locator('.as-u.is-wd button:has-text("放回输入框")').isVisible(), "撤回的提问应可放回输入框");
    t.eq(await contBtn(page).count(), 0, "第一次请求停下、提问已撤回，不应给「继续回复」");
  },

  "AI 助手：正文说到一半点停止（工具结果交回后的那次请求），这一条标成没说完、摘要是「思考」，提问不撤回、给「继续回复」": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true, slow: 100 } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "服务器有点卡");
    // 等到第二轮（工具结果交回后）的正文开始流式输出
    await t.until(async () => {
      const m = await snapMsgs(page);
      return m.length >= 2 && m[m.length - 1].md && m[m.length - 1].mdText.length > 0;
    }, "第二轮正文应开始输出", 8000);
    await page.click(".as-snd");
    await t.until(async () => !(await busy(page)), "停止后应不再忙");
    const m = await snapMsgs(page);
    const last = m[m.length - 1];
    t.ok(last.md && last.partial, "说了一半的消息应留着并标「回复已中断」：" + JSON.stringify(last));
    t.eq(last.think && last.think.head, "思考", "摘要应是「思考」不是「思考中…」：" + JSON.stringify(last.think));
    t.ok(m.every(x => !x.think || x.think.head !== "思考中…"), "不应还留着「思考中…」的摘要：" + JSON.stringify(m.map(x => x.think)));
    t.eq(await page.locator(".as-u.is-wd").count(), 0, "第二次请求停下不应撤回提问");
    t.ok(await contBtn(page).isVisible(), "应给「继续回复」");
    t.ok((await page.locator(".as-msgs").textContent()).includes("已停止"), "应提示已停止");
  },

  "AI 助手：第一次请求说了一半就停，这一条留着标成没说完，提问照样撤回（可放回输入框），没有「继续回复」": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true, slow: 400 } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "把人数改成 10");
    // 人数脚本第一轮就出正文：等正文开始流式输出
    await t.until(async () => {
      const m = await snapMsgs(page);
      return m.length === 1 && m[0].md && m[0].mdText.length > 0;
    }, "第一轮正文应开始输出");
    await page.click(".as-snd");
    await t.until(async () => !(await busy(page)), "停止后应不再忙");
    const m = await snapMsgs(page);
    const last = m[m.length - 1];
    t.ok(last.md && last.partial, "说了一半的消息应留着并标「回复已中断」：" + JSON.stringify(last));
    t.ok(await page.locator(".as-u.is-wd").isVisible(), "第一次请求停下应撤回提问");
    t.ok(await page.locator('.as-u.is-wd button:has-text("放回输入框")').isVisible(), "撤回的提问应可放回输入框");
    t.eq(await contBtn(page).count(), 0, "提问已撤回，不应给「继续回复」");
    t.ok((await page.locator(".as-msgs").textContent()).includes("已停止"), "应提示已停止");
  },

  "AI 助手：流式重画时，原文没变、渲染结果变了的块也重画（宽表格后面的字多了，同一张表从纯文字变回表格）": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true, slow: 200 } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "宽表格");
    const lastMd = () => page.evaluate(() => {
      const ms = document.querySelectorAll(".as-msgs .as-a .as-md");
      const el = ms[ms.length - 1];
      if (!el) return null;
      const first = el.querySelector(":scope > .as-mdb");
      return { says: (el.textContent.match(/说/g) || []).length, table: !!(first && first.querySelector("table")), text: el.textContent.slice(0, 40) };
    });
    // 第一段正好是整张表：输出放大太多，按纯文字显示
    await t.until(async () => {
      const v = await lastMd();
      return v && v.text.includes("|h|");
    }, "表格原文应先到", 8000);
    let v = await lastMd();
    t.ok(!v.table, "表格刚写完时应按纯文字显示：" + JSON.stringify(v));
    t.ok(await busy(page), "此时还在流式输出中");
    // 后面的字够多、还在输出：同一张表（原文没变）应已经重画成表格
    await t.until(async () => {
      const x = await lastMd();
      return x && x.table;
    }, "后面的字多了以后、回复还没结束，表格应该已经画出来", 9000);
    v = await lastMd();
    t.ok(v.table, "表格应已重画出来：" + JSON.stringify(v));
    t.ok(await busy(page), "表格重画时回复应还在输出中（还没结束）");
    await t.until(async () => !(await busy(page)), "回复应结束", 8000);
  },

  "AI 助手：确认卡片没处理就发了新消息、这句第一次请求就失败，撤回以后仍给「继续回复」（对话停在作废的工具结果上）": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "重启");
    await t.until(() => page.locator(".as-cd.is-pending").isVisible(), "应出现待确认卡片", 8000);
    await sendMsg(page, "模拟报错");
    await t.until(() => page.locator(".as-nt.error").isVisible(), "新消息应报错", 8000);
    await t.until(async () => !(await busy(page)), "应结束");
    t.ok(await page.locator(".as-u.is-wd").isVisible(), "失败的新消息应撤回");
    t.ok(await contBtn(page).isVisible(), "撤回以后仍应给「继续回复」（对话停在作废的工具结果上）");
  },

  "AI 助手：工具结果交回去以后那次请求失败，提问不撤回、给「继续回复」；停在工具结果上再发一句、第一次请求就停下，撤回这句以后仍给「继续回复」": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    // 1. 查完控制台、把结果交回去以后的那次请求失败
    await sendMsg(page, "查完再报错");
    await t.until(() => page.locator(".as-nt.error").isVisible(), "应报错", 8000);
    await t.until(async () => !(await busy(page)), "应结束");
    t.eq(await page.locator(".as-u.is-wd").count(), 0, "工具结果之后失败：提问不应撤回");
    t.ok(await contBtn(page).isVisible(), "工具结果之后失败：应给「继续回复」");
    // 2. 换新对话：第二次请求说到一半停 → 给继续回复；再发一句、第一次请求就停 → 撤回这句后仍给继续回复
    await page.click('button[aria-label="新建对话"]');
    await page.click('.k-menu .k-menu-it:has-text("通用问答")');
    await t.until(async () => (await snapMsgs(page)).length === 0, "新对话应是空的");
    await t.state({ asst: { slow: 120 } });
    await sendMsg(page, "服务器有点卡");
    await t.until(async () => {
      const m = await snapMsgs(page);
      return m.length >= 2 && m[m.length - 1].md && m[m.length - 1].mdText.length > 0;
    }, "第二轮正文应开始输出", 8000);
    await page.click(".as-snd");
    await t.until(async () => !(await busy(page)), "停止后应不再忙");
    t.ok(await contBtn(page).isVisible(), "第二次请求停下：应给「继续回复」");
    await t.state({ asst: { slow: 200 } });
    await sendMsg(page, "把人数改成 10");
    await t.until(async () => {
      const m = await snapMsgs(page);
      const last = m[m.length - 1];
      return m.length >= 2 && last.cls.includes("as-a") && last.md && last.mdText.length > 0;
    }, "新消息第一轮正文应开始输出", 8000);
    await page.click(".as-snd");
    await t.until(async () => !(await busy(page)), "停止后应不再忙");
    t.ok(await page.locator(".as-u.is-wd").isVisible(), "新消息第一次请求就停：应撤回这句");
    t.ok(await contBtn(page).isVisible(), "撤回这句以后，对话回到工具结果上，仍应给「继续回复」");
  },

  "AI 助手：确认卡片处理后正文里代码块的横向滚动位置和展开的思考都留着": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "服务器有点卡");
    await t.until(() => page.locator(".as-cd.is-pending").isVisible(), "应出现待确认卡片", 8000);
    await t.until(async () => !(await busy(page)), "应停在卡片上等确认");
    // 展开带卡片的那条消息的思考，记下代码块横向滚动位置
    const item = page.locator(".as-msgs > .as-a:has(.as-cd.is-pending)").last();
    const handle = await item.elementHandle();
    await item.locator(":scope > .as-thk .as-thh").click();
    const before = await handle.evaluate(el => {
      const pre = el.querySelector(".md-pre");
      if (!pre) return null;
      const room = pre.scrollWidth - pre.clientWidth;
      pre.scrollLeft = Math.min(90, room);
      return { left: pre.scrollLeft, room, open: el.querySelector(":scope > .as-thk").classList.contains("is-open") };
    });
    t.ok(before && before.room > 0 && before.left > 0 && before.open, "那行长代码应该能横向滚动、思考已展开：" + JSON.stringify(before));
    // 处理确认卡片
    await item.locator('.as-cd.is-pending button:has-text("确认执行")').click();
    await t.until(() => page.locator(".as-out.confirmed").isVisible(), "确认后卡片应显示已确认", 8000);
    const after = await handle.evaluate(el => {
      const pre = el.querySelector(".md-pre");
      return { connected: el.isConnected, left: pre ? pre.scrollLeft : -1, open: el.querySelector(":scope > .as-thk") ? el.querySelector(":scope > .as-thk").classList.contains("is-open") : false };
    });
    t.eq(after.left, before.left, "重画后代码块的横向滚动位置应留着：" + JSON.stringify(after));
    t.eq(after.open, true, "重画后展开的思考应留着：" + JSON.stringify(after));
  },

  "AI 助手：请求失败的提示正文只写结论，带状态码和英文原话的原文用「复制原文」拿（按钮名字带着这条提示）": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "模拟报错");
    await t.until(() => page.locator(".as-nt.error").isVisible(), "应出现报错提示", 8000);
    const note = page.locator(".as-nt.error").last();
    const text = await note.textContent();
    t.ok(text.includes("请求 AI 失败：Key 不对或已失效"), "正文应写中文结论：" + text);
    t.ok(!text.includes("HTTP") && !text.includes("invalid"), "正文不该铺英文原文：" + text);
    const copyBtn = note.locator("button");
    t.eq(await copyBtn.getAttribute("aria-label"), "复制报错原文：请求 AI 失败：Key 不对或已失效", "复制键的名字应带着这条提示");
    await page.evaluate(() => { window.__copied = []; Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async t2 => { window.__copied.push(t2); } } }); });
    await copyBtn.click();
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "点复制应写入剪贴板");
    const copied = await page.evaluate(() => window.__copied[0]);
    t.ok(copied.includes("HTTP 401") && copied.includes("invalid x-api-key"), "复制的应是带状态码的原文：" + copied);
  },

  // ===== 无障碍（旧 L3064 / L3093，中高）：读 Chromium 自己算出的无障碍树（WebView2 交给 UI Automation 的就是这一份）=====

  "无障碍：设置、工具箱与新建页没有读不到名字的控件，也没有指向不同对象的重名控件（同名链接指向同一处的除外）": async t => {
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    const cdp = await t.ctx.newCDPSession(page);
    const AX_CTRL = new Set(["button", "link", "textbox", "searchbox", "combobox", "spinbutton", "checkbox", "switch", "slider"]);
    const axProblems = async () => {
      const { nodes } = await cdp.send("Accessibility.getFullAXTree");
      const seen = new Map(), out = [];
      for (const n of nodes) {
        if (n.ignored || !n.role) continue;
        const role = n.role.value;
        if (!AX_CTRL.has(role)) continue;
        const name = ((n.name && n.name.value) || "").trim();
        const prop = (n.properties || []).find(p => p.name === "url");
        const url = prop && prop.value ? prop.value.value || "" : "";
        if (!name) { out.push("没有名字的 " + role); continue; }
        const k = role + "「" + name + "」";
        const urls = seen.get(k) || [];
        urls.push(url);
        seen.set(k, urls);
      }
      for (const [k, urls] of seen) if (urls.length > 1 && !(k.startsWith("link") && urls.every(u => u && u === urls[0]))) out.push(k + "×" + urls.length);
      return out;
    };
    const bad = [];
    const pages = [
      ["#/settings/ai", ".sai"], ["#/settings/tunnels", ".stn-row"], ["#/settings/appearance", ".sa"], ["#/settings/about", ".sab"],
      ["#/toolbox", ".tb-card"], ["#/toolbox/mrpack", ".tb-mp1"], ["#/toolbox/skin", ".tb-skp"], ["#/new", "#nw-q"],
    ];
    for (const [hash, ready] of pages) {
      await page.evaluate(h => { location.hash = h; }, hash);
      await page.waitForSelector(ready);
      await page.waitForTimeout(120);
      const p = await axProblems();
      if (p.length) bad.push(hash + "：" + p.join("、"));
    }
    await cdp.detach();
    t.eq(bad, [], "这些页面不应有无名或重名控件：" + bad.join(" | "));
  },

  "无障碍：弹窗与 AI 助手抽屉里没有读不到名字的控件和重名控件": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-ax" }, asst: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    const cdp = await t.ctx.newCDPSession(page);
    const AX_CTRL = new Set(["button", "link", "textbox", "searchbox", "combobox", "spinbutton", "checkbox", "switch", "slider"]);
    const axProblems = async () => {
      const { nodes } = await cdp.send("Accessibility.getFullAXTree");
      const seen = new Map(), out = [];
      for (const n of nodes) {
        if (n.ignored || !n.role) continue;
        const role = n.role.value;
        if (!AX_CTRL.has(role)) continue;
        const name = ((n.name && n.name.value) || "").trim();
        const prop = (n.properties || []).find(p => p.name === "url");
        const url = prop && prop.value ? prop.value.value || "" : "";
        if (!name) { out.push("没有名字的 " + role); continue; }
        const k = role + "「" + name + "」";
        const urls = seen.get(k) || [];
        urls.push(url);
        seen.set(k, urls);
      }
      for (const [k, urls] of seen) if (urls.length > 1 && !(k.startsWith("link") && urls.every(u => u && u === urls[0]))) out.push(k + "×" + urls.length);
      return out;
    };
    const bad = [];
    // 确认弹窗（清除 API Key）
    await page.click('[data-sai="clearkey"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    let p = await axProblems();
    if (p.length) bad.push("清除Key确认框：" + p.join("、"));
    await page.keyboard.press("Escape");
    await page.waitForSelector(".k-mask", { state: "detached" });
    // AI 助手抽屉：空对话 + 发一条报错消息后的样子
    await page.click('[data-dock="ai"]');
    await t.until(() => page.locator(".as-ta").isVisible(), "抽屉应打开");
    p = await axProblems();
    if (p.length) bad.push("助手抽屉（空对话）：" + p.join("、"));
    await sendMsg(page, "模拟报错");
    await t.until(() => page.locator(".as-nt.error").isVisible(), "应出现报错提示", 8000);
    p = await axProblems();
    if (p.length) bad.push("助手抽屉（有消息）：" + p.join("、"));
    await cdp.detach();
    t.eq(bad, [], "弹窗与抽屉不应有无名或重名控件：" + bad.join(" | "));
  },

  "无障碍：待装清单的加入/移除按钮名字带模组名，首页小卡的启动/停止键带服务器名": async t => {
    const SURV = "生存服 · 朋友";
    const page = await t.open("#/inst/" + encodeURIComponent(SURV) + "/addons");
    await page.waitForSelector(".mc-browse .k-seg button");
    await page.click(".mc-browse .k-seg button:nth-of-type(2)"); // 切到「添加」浏览 tabs
    await page.waitForSelector(".mc-card:not(.is-done):not(.is-in)");
    // 点一张热门卡片加入清单 -> 清单行里的移除键名字带模组名
    const firstCard = page.locator(".mc-card:not(.is-done):not(.is-in)").first();
    const title = (await firstCard.locator(".mc-name").textContent() || "").trim();
    await firstCard.click();
    const rmBtn = page.locator(".mc-crow .mc-unpick").first();
    await t.until(() => rmBtn.isVisible(), "加入后清单行应出现移除键");
    t.eq(await rmBtn.getAttribute("aria-label"), `从清单移除 ${title}`, "移除键的名字应带模组名");
    // 清单里「加入」按钮（依赖行）也带名字
    const addBtns = await page.$$eval(".mc-crow .mc-unpick", bs => bs.map(b => b.getAttribute("aria-label")));
    t.ok(addBtns.every(a => a && /^(将 .+ 加入清单|从清单移除 .+)$/.test(a)), "清单行按钮都应带模组名：" + JSON.stringify(addBtns));
    t.eq(new Set(addBtns).size, addBtns.length, "清单行按钮名字不应重名：" + JSON.stringify(addBtns));
    // 首页小卡（默认数据 4 台，前 3 台是大卡、剩下的是小卡）：启动/停止键带服务器名
    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".hm-rc");
    const tiles = await page.$$eval(".hm-rc", els => els.map(el => ({
      name: el.querySelector(".hm-rc-nm") ? el.querySelector(".hm-rc-nm").textContent : "",
      act: (el.querySelector(".hm-rc-act") || {}).getAttribute ? el.querySelector(".hm-rc-act").getAttribute("aria-label") : null,
    })));
    t.ok(tiles.length > 0, "默认数据应有小卡");
    for (const tl of tiles) t.ok(tl.act && tl.act.includes(tl.name), `小卡「${tl.name}」的启停键名字应带服务器名：${tl.act}`);
  },

  "工具箱整合包草稿：一个窗口有请求在途时改别的字段并离开，只补发改过的字段，不拿旧名称盖掉另一窗口刚存的": async t => {
    const pa = await t.open(MR);
    await pa.waitForSelector("#mp-name");
    const pb = await openSecondPage(t, MR);
    await pb.waitForSelector("#mp-name");
    // A 的第一次 PUT：先送到后端存下，回给页面的响应扣住（模拟慢网络，客户端还以为在途）
    let release, held = false;
    const gate = new Promise(r => { release = r; });
    await pa.route(DRAFT, async route => {
      if (route.request().method() === "PUT" && !held) {
        held = true;
        const resp = await route.fetch();
        await gate;
        try { await route.fulfill({ response: resp }); } catch { /* 页面已经刷新了 */ }
        return;
      }
      return route.continue();
    });
    await pa.fill("#mp-name", "A 的名称");
    await t.until(async () => held && draftOf(t).name === "A 的名称", "A 的第一次应已存上、响应还扣着");
    await pb.fill("#mp-name", "B 覆盖的名称");
    await t.until(async () => draftOf(t).name === "B 覆盖的名称", "B 应已保存成功", 8000);
    await pa.fill("#mp-sum", "A 补改的简介"); // A 在途，仅改简介
    await pa.reload(); // 不等防抖立刻离开：pagehide 只应补发简介
    await pa.waitForSelector("#mp-name");
    await t.until(async () => draftOf(t).summary === "A 补改的简介", "A 离开页面补发的简介应已落盘");
    await pa.waitForTimeout(300);
    const d = draftOf(t);
    t.ok(d.name === "B 覆盖的名称" && d.summary === "A 补改的简介", "A 补发简介时不能重发没变的名称盖掉 B：" + JSON.stringify(d));
    release();
  },

  "工具箱整合包草稿：自动保存失败以后马上离开这一页，改的内容补发一次，不会悄悄丢掉": async t => {
    t.allowErrors = true; // 故意断掉一次
    const page = await t.open(MR);
    await page.waitForSelector("#mp-name");
    let failed = false;
    await page.route(DRAFT, route => {
      if (route.request().method() !== "PUT" || failed) return route.continue();
      failed = true;
      return route.abort();
    });
    await page.fill("#mp-name", "断过一次的名称");
    await t.until(() => failed, "头一次保存断掉了");
    await page.click('#dock [data-dock="settings"]');
    await t.until(() => draftOf(t).name === "断过一次的名称", () => "离开时补发：" + JSON.stringify(draftOf(t)));
  },

  "设置→AI：MCP 配置预览里令牌是占位，点复制才拿到完整令牌": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-mcp2" }, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    await t.until(() => page.locator(".sai-mcp").isVisible(), "MCP 详情应展开");
    const tok = t.mock.state.mcp.token;
    t.ok(tok, "开启时应已生成令牌");
    await page.evaluate(() => { window.__copied = []; Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async t2 => { window.__copied.push(t2); } } }); });
    await page.click('[data-sai="snips"]');
    await page.waitForSelector('.k-menu .k-menu-it:has-text("Cherry Studio")');
    await page.click('.k-menu .k-menu-it:has-text("Cherry Studio")');
    await page.waitForSelector(".k-mask:not(.is-leave) .sai-pre");
    const pre = await page.locator(".k-mask:not(.is-leave) .sai-pre").textContent();
    t.ok(!pre.includes(tok), "预览里不应露出真实令牌：" + pre.slice(0, 200));
    t.ok(pre.includes("streamableHttp"), "预览应展示配置结构：" + pre.slice(0, 120));
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("复制配置")');
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "点复制应写入剪贴板");
    const copied = await page.evaluate(() => window.__copied[0]);
    t.ok(copied.includes("Bearer " + tok), "复制出来的才应带完整令牌");
  },

  "设置→AI：模型列表的请求乱序回来时只认最后一次，晚到的旧结果不盖页面也不盖缓存": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-x" } });
    let n = 0;
    const fake = async route => {
      const k = ++n; // 第一次慢、第二次快：第二次先回来
      await new Promise(x => setTimeout(x, k === 1 ? 600 : 50));
      await route.fulfill({ contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: k === 1 ? "old-model" : "new-model" }], source: "live" } }) });
    };
    const page = await t.open("#/settings/ai", { setup: async ctx => { await ctx.route("**/api/ai/models", fake); } });
    await page.waitForSelector(".sai");
    const ids = () => page.$$eval(".sai-pop .sai-mo", os => os.map(o => o.textContent.trim()).join());
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await page.click('.sai-pop button[aria-label="重新获取模型列表"]'); // 第二次拉取（快）
    await t.until(async () => (await ids()) === "new-model", "第二次先回来，应显示第二次的");
    await page.waitForTimeout(700); // 第一次（旧的）这时才回来
    t.eq(await ids(), "new-model", "晚到的旧结果不该显示：" + await ids());
    await page.keyboard.press("Escape");
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    t.eq(await ids(), "new-model", "再展开用缓存，缓存不该被旧结果盖掉：" + await ids());
    t.eq(n, 2, "再展开应走缓存不发请求（请求 " + n + " 次）");
  },

  "设置→AI：拉模型列表时改了接口地址或换了服务商，弹层应收起、箭头能点，在途的旧结果与旧报错不显示": async t => {
    t.allowErrors = true; // 第 2 段故意回 502
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-x" } });
    let mode = "slow-ok";
    const fake = async route => {
      await new Promise(x => setTimeout(x, 600));
      if (mode === "slow-err") return route.fulfill({ status: 502, contentType: "application/json", body: JSON.stringify({ ok: false, error: "服务商出错（旧地址）" }) }).catch(() => {});
      return route.fulfill({ contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: "old-model" }], source: "live" } }) }).catch(() => {});
    };
    const page = await t.open("#/settings/ai", { setup: async ctx => { await ctx.route("**/api/ai/models", fake); } });
    await page.waitForSelector(".sai");
    // 1. 拉的时候改了地址：弹层收起、箭头能点；旧地址的结果回来后不该再弹出来
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await page.fill('input[data-in="baseUrl"]', "https://api.deepseek.com/v1");
    await t.until(async () => (await page.locator(".sai-pop").count()) === 0, "改了地址弹层应收起");
    t.eq(await page.locator('[data-sai="models"]').getAttribute("aria-disabled"), null, "改了地址后箭头应能点");
    await page.waitForTimeout(700);
    t.eq(await page.locator(".sai-pop").count(), 0, "旧地址的结果回来后不该再弹出来");
    // 2. 拉的时候换服务商：弹层收起；旧服务商的报错回来也不显示
    await page.fill('input[data-in="baseUrl"]', "https://api.deepseek.com");
    mode = "slow-err";
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await page.click('.sai-f[data-k="preset"] .k-select');
    await page.click('.k-menu .k-menu-it:has-text("Kimi")');
    await t.until(async () => (await page.locator(".sai-pop").count()) === 0, "换了服务商弹层应收起");
    t.eq(await page.locator('[data-sai="models"]').getAttribute("aria-disabled"), null, "换了服务商后箭头应能点");
    await page.waitForTimeout(700);
    t.eq(await page.locator(".sai-pop").count(), 0, "旧服务商的报错回来后不该再弹出来");
    t.eq(await page.locator(".sai-mmsg").count(), 0, "旧服务商的报错不该留在页面上");
  },

  "设置→AI：模型列表拉的时候在搜索框打字不翻旧列表，回来以后按打的字筛": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-x" } });
    let mode = "fast";
    const fake = async route => {
      if (mode === "fast") return route.fulfill({ contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: "old-a" }, { id: "old-b" }], source: "live" } }) });
      await new Promise(x => setTimeout(x, 600));
      return route.fulfill({ contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: "new-a" }, { id: "new-old" }, { id: "new-b" }], source: "live" } }) }).catch(() => {});
    };
    const page = await t.open("#/settings/ai", { setup: async ctx => { await ctx.route("**/api/ai/models", fake); } });
    await page.waitForSelector(".sai");
    const ids = () => page.$$eval(".sai-pop .sai-mo", os => os.map(o => o.textContent.trim()).join());
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await t.until(async () => (await ids()) === "old-a,old-b", "先拉到一次：" + await ids());
    // 刷新（慢）：拉的时候在搜索框里打字，不拿旧列表搜；回来以后按打的字筛
    mode = "slow";
    await page.click('.sai-pop button[aria-label="重新获取模型列表"]');
    await page.fill('.sai-pop input[aria-label="搜索模型"]', "old");
    await page.waitForTimeout(150);
    t.eq(await ids(), "", "拉的时候不该翻出旧列表：" + await ids());
    await t.until(async () => (await ids()) === "new-old", "回来以后按打的字筛：" + await ids(), 5000);
  },

  "设置→AI：清除 Key 后模型列表缓存失效，再展开要重新拉": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-x" } });
    let n = 0;
    const fake = async route => {
      n++;
      await route.fulfill({ contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: "old-a" }, { id: "old-b" }], source: "live" } }) });
    };
    const page = await t.open("#/settings/ai", { setup: async ctx => { await ctx.route("**/api/ai/models", fake); } });
    await page.waitForSelector(".sai");
    const ids = () => page.$$eval(".sai-pop .sai-mo", os => os.map(o => o.textContent.trim()).join());
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await t.until(async () => (await ids()) === "old-a,old-b", "先拉到一次");
    await page.keyboard.press("Escape");
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    t.eq(n, 1, "没清 Key 前再展开走缓存（请求 " + n + " 次）");
    await page.keyboard.press("Escape");
    // 清除 Key -> 缓存应作废
    await page.click('[data-sai="clearkey"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await page.waitForTimeout(300);
    t.eq(n, 2, "清除 Key 后再展开应重新拉（请求 " + n + " 次）");
  },

  "设置→AI：框里临时填的 Key 拉到的模型列表不进缓存，「放弃修改」以后再展开按已存的 Key 重新拉；用已存的 Key 拉到的照常缓存": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-saved" } });
    let n = 0;
    const fake = async route => {
      n++;
      const temp = !!(JSON.parse(route.request().postData() || "{}").key || "").trim();
      await route.fulfill({ contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: temp ? "temp-key-model" : "saved-key-model" }], source: "live" } }) });
    };
    const page = await t.open("#/settings/ai", { setup: async ctx => { await ctx.route("**/api/ai/models", fake); } });
    await page.waitForSelector(".sai");
    const ids = () => page.$$eval(".sai-pop .sai-mo", os => os.map(o => o.textContent.trim()).join());
    await page.fill('input[data-in="key"]', "sk-temp-0123456789");
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await t.until(async () => (await ids()) === "temp-key-model", "临时 Key 拉到的：" + await ids());
    t.eq(n, 1, "临时 Key 拉了一次");
    await page.keyboard.press("Escape");
    await page.click(".k-sbar-discard");
    await t.until(async () => (await page.locator('input[data-in="key"]').inputValue()) === "", "放弃修改后 Key 框应清空");
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await t.until(async () => (await ids()) === "saved-key-model", "放弃修改后应按已存的 Key 重新拉：" + await ids(), 5000);
    t.eq(n, 2, "放弃修改后应重新拉一次（请求 " + n + " 次）");
    await page.keyboard.press("Escape");
    await page.click('[data-sai="models"]');
    await page.waitForSelector(".sai-pop");
    await page.waitForTimeout(200);
    t.eq(await ids(), "saved-key-model", "已存 Key 的列表照常缓存：" + await ids());
    t.eq(n, 2, "再展开走缓存不发请求（请求 " + n + " 次）");
  },

  "隧道：新一次运行还没连上就报错，卡片显示这次的错误、不拿上次的公网地址充数；没报错时是「连接中」；连上以后照常显示地址": async t => {
    await t.state({ tunnelsReset: true, tunnel: { id: "t1", boundInstance: "", running: true, online: false, lastError: "login to the server failed: dial tcp: i/o timeout" } });
    let page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-row[data-t]");
    const rowText = id => page.locator(`.stn-row[data-t="${id}"]`).textContent();
    let r = await rowText("t1");
    t.ok(r.includes("i/o timeout"), "没连上就报错时应显示这次的错误：" + r);
    t.ok(!r.includes("openfrp.top"), "没连上时报错时不应拿上次的公网地址充数：" + r);
    t.eq(await page.locator('.stn-row[data-t="t1"] [data-a="copy"]').count(), 0, "没连上时不给复制上次的地址");
    // 没报错：连接中，同样不拿上次地址充数
    await t.state({ tunnel: { id: "t1", lastError: "" } });
    page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-row[data-t]");
    r = await rowText("t1");
    t.ok(r.includes("连接中"), "没连上、也没报错：应显示连接中：" + r);
    t.ok(!r.includes("openfrp.top"), "连接中也不应拿上次的公网地址充数：" + r);
    // 连上以后照常显示地址
    await t.state({ tunnel: { id: "t1", online: true } });
    page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-row[data-t]");
    r = await rowText("t1");
    t.ok(r.includes("cn-sz-bgp-1.openfrp.top:23456") && !r.includes("连接中"), "连上以后应照常显示地址：" + r);
  },

  "无障碍：首页大卡上的收藏/更多操作/启动/停止/控制台名字带服务器名，整页没有指向不同对象的重名控件": async t => {
    const page = await t.open("#/");
    await page.waitForSelector(".hm-lc");
    const cdp = await t.ctx.newCDPSession(page);
    // 1. 整页 AX 巡检：没有无名控件、没有指向不同对象的重名控件
    const { nodes } = await cdp.send("Accessibility.getFullAXTree");
    await cdp.detach();
    const AX_CTRL = new Set(["button", "link", "textbox", "searchbox", "combobox", "spinbutton", "checkbox", "switch", "slider"]);
    const seen = new Map(), out = [];
    for (const n of nodes) {
      if (n.ignored || !n.role) continue;
      const role = n.role.value;
      if (!AX_CTRL.has(role)) continue;
      const name = ((n.name && n.name.value) || "").trim();
      const prop = (n.properties || []).find(p => p.name === "url");
      const url = prop && prop.value ? prop.value.value || "" : "";
      if (!name) { out.push("没有名字的 " + role); continue; }
      const k = role + "「" + name + "」";
      const urls = seen.get(k) || [];
      urls.push(url);
      seen.set(k, urls);
    }
    for (const [k, urls] of seen) if (urls.length > 1 && !(k.startsWith("link") && urls.every(u => u && u === urls[0]))) out.push(k + "×" + urls.length);
    t.eq(out, [], "首页不应有无名或重名控件：" + out.join("、"));
    // 2. 每张大卡的按钮名字都带服务器名
    const cards = await page.$$eval(".hm-lc", els => els.map(el => el.dataset.inst));
    t.ok(cards.length >= 2, "默认数据应有多张大卡：" + JSON.stringify(cards));
    for (const name of cards) {
      const card = page.locator(`.hm-lc[data-inst="${name}"]`);
      const labels = await card.locator("button, a").evaluateAll(bs => bs.map(b => b.getAttribute("aria-label") || b.textContent.trim()));
      for (const lb of labels) {
        if (["收藏", "取消收藏", "更多操作", "启动", "停止", "控制台"].includes(lb)) {
          t.ok(false, `大卡「${name}」上有不带服务器名的按钮「${lb}」：${JSON.stringify(labels)}`);
        }
      }
    }
  },
});
