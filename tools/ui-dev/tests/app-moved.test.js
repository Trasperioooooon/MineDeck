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
  await p.goto(t.url("/" + hash));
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
    // 后端存着的名称此前一直是原样，单看名称分不出补发的有没有存上，因此同时核对后端记下的序号。
    // 补发的存上以后再放行第一次，它才是晚到的旧请求；等它的响应回来、页面处理完，再核对结果
    await t.until(() => t.mock.state.toolbox.draftSeq[puts[1].client]?.name === +puts[1].seq && draftOf(t).name === orig, "后端存着的应是改回去的名称");
    const [late] = await Promise.all([
      page.waitForResponse(r => r.request().headers()["x-draft-seq"] === puts[0].seq),
      release(),
    ]);
    t.ok(late.ok(), "放行的第一次应送达后端");
    await late.finished();
    await page.evaluate(() => new Promise(requestAnimationFrame));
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

  // ===== 设置 → AI 自填单价（旧 L7995，中高；迁移到「用量与权限」子页的单价弹窗）=====

  "设置→AI：两个窗口各自增删自填单价只按条发，一边加的条目不被另一边删掉": async t => {
    await t.state({
      ai: { profiles: [{ id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-two-win" }],
        active: "a", prices: [{ model: "old-model", currency: "CNY", input: 1, output: 2 }] },
    });
    const pa = await t.open("#/settings/ai/usage");
    await pa.waitForSelector('.sau-q[data-q="assistant"]');
    const pb = await openSecondPage(t, "#/settings/ai/usage");
    await pb.waitForSelector('.sau-q[data-q="assistant"]');
    const puts = { a: [], b: [] };
    for (const [p, k] of [[pa, "a"], [pb, "b"]]) {
      p.on("request", r => {
        if (r.method() === "PUT" && r.url().includes("/api/ai/prices")) puts[k].push(JSON.parse(r.postData() || "{}"));
      });
    }
    // 打开单价弹窗 → 自填单价表单 → 填完提交（表单弹窗叠在单价弹窗上，提交后只关表单那层）
    const addPrice = async (p, model, inn, out) => {
      await p.click('button[aria-label="单价"]');
      await p.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
      await p.click('.k-mask:not(.is-leave) .k-dlg button:has-text("自填单价")');
      await p.waitForSelector('.k-mask:not(.is-leave) [data-pf="model"] input');
      await p.fill('.k-mask:not(.is-leave) [data-pf="model"] input', model);
      await p.fill('.k-mask:not(.is-leave) [data-pf="in"] input', inn);
      await p.fill('.k-mask:not(.is-leave) [data-pf="out"] input', out);
      await p.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
      await t.until(async () => (await p.locator(".k-mask").count()) === 1, "表单弹窗关掉，只剩单价弹窗");
    };
    // A 加一条
    await addPrice(pa, "new-model", "3", "4");
    await t.until(() => puts.a.length === 1, "A 应发出添加请求");
    t.eq(puts.a[0], { addPrices: [{ model: "new-model", currency: "CNY", input: 3, output: 4 }] }, "A 只发加的那条");
    // B（列表还是旧的）打开自己的单价弹窗，删掉另一条
    await pb.click('button[aria-label="单价"]');
    await pb.waitForSelector(".k-mask:not(.is-leave) .sau-pr");
    await pb.click(".k-mask:not(.is-leave) .sau-pr .k-btn-ico");
    await t.until(() => puts.b.length === 1, "B 应发出删除请求");
    t.eq(puts.b[0], { removePrices: ["old-model"] }, "B 只发删的那条");
    // 两边改的都在：A 加的还在，old-model 被删
    await t.until(async () => {
      const ps = (await t.state()).ai.prices.map(c => c.model);
      return ps.length === 1 && ps[0] === "new-model";
    }, "A 加的条目应还在、old-model 应被删掉：" + JSON.stringify((await t.state()).ai.prices));
    await t.until(async () => (await pb.locator(".k-mask:not(.is-leave) .k-dlg").innerText()).includes("new-model"), "B 按回来的整份设置重画，看得到 A 加的");
  },

  // ===== 设置 → AI 局域网助手开关（部分覆盖 L1502 的差口；迁移到「用量与权限」子页）=====

  "设置→AI：拨动「局域网可用 AI 助手」开关即时发 PUT /api/ai/assistant，关掉传 lan: false、打开传 lan: true": async t => {
    await t.state({ ai: { profiles: [{ id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-lan-sw" }], active: "a" }, asst: { reset: true, lan: true } });
    const page = await t.open("#/settings/ai/usage");
    const puts = [];
    page.on("request", r => {
      if (r.method() === "PUT" && new URL(r.url()).pathname === "/api/ai/assistant") puts.push(JSON.parse(r.postData() || "{}"));
    });
    const sw = page.locator('.sau-sw [role="switch"]');
    await t.until(() => sw.isVisible(), "应找到局域网助手开关");
    // 开关先画出来、设置后读回，读回之前是关着的样子
    await t.until(async () => (await sw.getAttribute("aria-checked")) === "true", "初始应是开着的（asst.lan=true）");
    // puts 在浏览器发出请求时就记录，后端随后才处理：等后端状态变过来再继续，不能紧接着读取
    await sw.click();
    await t.until(() => puts.length === 1, "关掉应即时发请求");
    t.eq(puts[0], { lan: false }, "关掉传 lan: false");
    await t.until(() => t.mock.state.asst.lan === false, "后端应记成关着");
    await sw.click();
    await t.until(() => puts.length === 2, "打开应即时发请求");
    t.eq(puts[1], { lan: true }, "打开传 lan: true");
    await t.until(() => t.mock.state.asst.lan === true, "后端应记成开着");
  },

  // ===== 设置 → AI 的 MCP 令牌（部分覆盖 L2226 的差口；迁移到「外部 AI 工具」子页）=====

  "设置→AI：MCP 重置令牌要先确认，取消不发请求，确认后发 POST /api/mcp/token 换成新令牌": async t => {
    await t.state({ ai: { profiles: [{ id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-mcp" }], active: "a" }, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/settings/ai/tools");
    await page.waitForSelector('.sat-kv button:has-text("重置令牌")');
    const posts = [];
    page.on("request", r => { if (r.method() === "POST" && new URL(r.url()).pathname === "/api/mcp/token") posts.push(1); });
    const tokBefore = t.mock.state.mcp.token;
    t.ok(tokBefore, "开启时应已生成令牌");
    await page.click('.sat-kv button:has-text("重置令牌")');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    t.ok(((await page.locator(".k-mask:not(.is-leave) .k-dlg").textContent()) || "").includes("旧令牌"), "重置前要说明旧令牌失效");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="cancel"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.waitForTimeout(150);
    t.eq(posts.length, 0, "取消不应发重置请求");
    t.eq(t.mock.state.mcp.token, tokBefore, "取消后令牌不变");
    await page.click('.sat-kv button:has-text("重置令牌")');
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
  await page.waitForSelector("#assistant-root", { state: "attached" }); // 助手装好以前点了没有反应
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
// 回复中：发送键变成停止键。确认框顶替输入框时输入区隐藏、但键还在 DOM 里，所以按个数判断而不是按可见
const busy = page => page.locator(".as-snd.is-stop").count().then(n => n > 0);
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
    await t.until(() => page.locator(".as-dock:not([hidden]) .as-dk").isVisible(), "应停在底部确认框上", 8000);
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
    // 断言用等到的那一次读数：再读一次时，机器忙的话后面的字已经到了
    let v = null;
    await t.until(async () => {
      v = await lastMd();
      return v && v.text.includes("|h|");
    }, "表格原文应先到", 8000);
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

  "AI 助手：确认没处理就发了新消息、这句第一次请求就失败，撤回以后仍给「继续回复」（对话停在作废的工具结果上）": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "重启");
    await t.until(() => page.locator(".as-dock:not([hidden]) .as-dk").isVisible(), "应出现底部确认框", 8000);
    // 第二稿确认框整块顶替输入框，等确认时输不进新消息；新消息改经界面发消息时用的同一个接口发，
    // 后端「没处理就发新消息→未处理的确认作废」的行为不变
    const sid = t.mock.state.asst.sessions[0].id;
    await page.evaluate(async sid2 => {
      await fetch(`/api/assistant/sessions/${encodeURIComponent(sid2)}/messages`, {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ text: "模拟报错" }),
      });
    }, sid);
    await t.until(() => page.locator(".as-nt.error").isVisible(), "新消息应报错", 8000);
    await t.until(() => page.locator(".as-oc.canceled").isVisible(), "没处理的确认应作废并在对话里留结局行", 8000);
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
    await page.click('button[aria-label="新会话"]');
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

  "AI 助手：确认处理后正文里代码块的横向滚动位置和展开的思考都留着": async t => {
    await t.state({ ai: AI_ON, asst: { reset: true } });
    const page = await t.open("#/");
    await openDrawer(t);
    await sendMsg(page, "服务器有点卡");
    await t.until(() => page.locator(".as-dock:not([hidden]) .as-dk").isVisible(), "应出现底部确认框", 8000);
    await t.until(async () => !(await busy(page)), "应停在确认框上等确认");
    // 展开那条消息的思考，记下代码块横向滚动位置（确认框在底部，不在消息里面）
    const item = page.locator(".as-msgs > .as-a").last();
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
    // 在底部确认框里处理
    await page.locator('.as-dock:not([hidden]) .as-dk button:has-text("确认执行")').click();
    await t.until(() => page.locator(".as-oc.confirmed").isVisible(), "确认后对话里应出现已允许的结局行", 8000);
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
    await page.waitForSelector(".sap");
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
      ["#/settings/ai", ".sap"], ["#/settings/tunnels", ".stn-row"], ["#/settings/appearance", ".sa"], ["#/settings/about", ".sab"],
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
    await page.waitForSelector(".sap");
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
    // 连接弹窗（选服务商那一步）
    await page.click(".sap-add");
    await page.waitForSelector(".aic-dlg .aic-r");
    let p = await axProblems();
    if (p.length) bad.push("连接弹窗：" + p.join("、"));
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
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
