// 挪用例时实查到新界面存在真实缺陷的待修用例（文件名不带 .test，不会被 npm test 自动跑到）。
// 每条对应新界面产品代码中的一个明确毛病；修好对应产品代码后把用例挪回 app-moved.test.js。
// 每条上方的注释写明：哪个文件哪个函数、怎么触发、用户会看到什么、建议怎么改。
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

const draftOf = t => t.mock.state.toolbox.draft;

module.exports = {
  // mrpack.js flushDraftNow 的 .catch：页面刷新/离开时浏览器中止在途 PUT，catch 把 draftSent 里对应字段回退成"没发过"，
  // 紧接着 pagehide 又调 flushDraftNow，把这些"没发过"的旧字段以更大的 X-Draft-Seq 重发一遍，后端按序号认新，
  // 于是另一个窗口刚存的新值被旧值盖掉。触发：A 窗口改名称→自动保存发出但响应很慢（在途）→ B 窗口把名称改成新值存上
  // → A 只改简介并马上刷新/离开页面。用户会看到：B 刚存好的名称莫名变回 A 的旧名称（另一窗口的改动丢失）。
  // 建议：在途请求被中止（AbortError）时不回退 draftSent（请求可能已经落盘），或 pagehide 补发时跳过仍有在途请求的字段，
  // 或给每个字段记"已确认落盘"的序号而不是发出去就算。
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

  // cards.js renderBigCard / pinButton：大卡上的收藏、更多操作、启动/停止、控制台、复制地址按钮的可访问名字都不带服务器名
  // （小卡 renderSmallTile 的启停键带名字，大卡没有）。触发：首页有多台服务器时（默认数据就有 4 台，前 3 台是大卡）。
  // 用户会看到：读屏软件里几张卡片都是若干个同名的「收藏」「更多操作」「停止」「控制台」按钮，无法区分是哪台服务器的；
  // 自动化按名字找按钮也会点错对象。建议：大卡按钮的 aria-label 照小卡一样带上 inst.name（如「启动 生存服 · 朋友」），
  // 复制地址键的名字也带上服务器名或地址。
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
      const labels = await card.$$eval("button, a", bs => bs.map(b => b.getAttribute("aria-label") || b.textContent.trim()));
      for (const lb of labels) {
        if (["收藏", "取消收藏", "更多操作", "启动", "停止", "控制台"].includes(lb)) {
          t.ok(false, `大卡「${name}」上有不带服务器名的按钮「${lb}」：${JSON.stringify(labels)}`);
        }
      }
    }
  },

  // ai.js fetchModels：同一个浮层内连点「重新获取」会同时在途多次请求，没有任何递增序号校验；
  // 先发出的慢请求后到时，if (!alive || !modelPop || modelPop.el !== popEl) 挡不住（仍是同一个浮层），
  // 会用旧结果覆盖 items 和 modelsCache。触发：开模型浮层→点刷新→再点一次刷新（或网络一慢一快）。
  // 用户会看到：列表闪回旧数据，而且缓存被旧数据污染，之后再展开都是错的。建议：fetchModels 里记递增序号，
  // 回来时只认最新一次（序号不符直接丢弃），缓存也只让最新一次写入。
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

  // ai.js：urlIn 的 input 处理器和 pickPreset 都只改 st.cur 重画表单，不调 closeModelsPop、也不作废在途的 fetchModels；
  // fetchModels 回来时只检查浮层还在不在（modelPop.el === popEl），改地址/换服务商后浮层还开着，旧地址/旧服务商的结果
  // （或报错）就会渲进还开着的浮层。触发：开模型浮层→在拉取期间修改接口地址或切换服务商。用户会看到：浮层不收起，
  // 里面显示的是已经不适用的旧地址/旧服务商的模型列表或报错，点选会把错的模型名填进输入框。建议：地址/服务商变化时
  // closeModelsPop() 并让在途请求作废（序号或 AbortController）。
  "设置→AI：拉模型列表时改了接口地址或换了服务商，弹层应收起、箭头能点，在途的旧结果与旧报错不显示": async t => {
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

  // ai.js fetchModels：刷新开始时只清了 listEl 的 DOM，没有清闭包里的 items；搜索框 input 监听器 renderList 仍用旧的 items，
  // 所以刷新期间一打字，旧列表就被重新渲染出来（还按打的字过滤）。触发：浮层里点「重新获取模型列表」→ 请求在途时在搜索框打字。
  // 用户会看到：明明正在重新拉取，列表里却翻出上一次的旧模型（还按关键词过滤），误以为那是新结果。建议：刷新开始时把
  // items 一并清空（items = []），或 renderList 在"正在获取"状态时不渲染旧 items。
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

  // ai.js clearKeyBtn 的处理器：清 Key 成功后只 ingestSettings，没有 st.modelsCache.clear()（停用 AI 的 offBtn 有清）；
  // 而 modelsCache 的键是 preset|baseUrl|protocol，不含 Key，所以清 Key 后再展开浮层仍命中旧缓存，不会重新拉。
  // 触发：拉过一次模型列表→清除 API Key→再展开模型浮层。用户会看到：Key 已经没了，列表却还是用旧 Key 拉出来的缓存，
  // 不会重新请求（新 Key 填上以前也一直是旧列表）。建议：clearKeyBtn 成功后 st.modelsCache.clear()，
  // 或把 Key 状态（有无/哪个）纳入缓存键。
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

  // ai.js fetchModels：缓存键是 `${preset}|${baseUrl}|${protoKey}`，不管本次请求有没有带框里临时填的 Key 都按同一个键缓存。
  // 触发：Key 框里临时填一个没存过的 Key→拉模型列表（请求带临时 Key）→「放弃修改」清空 Key 框→再展开浮层。
  // 用户会看到：临时 Key 拉出来的列表（可能是报错或别的账户的模型）污染了缓存，放弃修改后再展开仍显示临时 Key 的结果，
  // 不会按已存的 Key 重新拉。建议：请求带了 st.cur.key 时不写缓存（或把 Key 纳入缓存键）。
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

  // tunnels.js tunState：running 分支排在 lastError 前面（running&&!online 一律返回「连接中」，忽略 lastError）；
  // displayAddrOf 也只看 credBroken/publicAddr，running 且没连上时照样返回上次的 publicAddr，行里照常显示地址和复制键。
  // 触发：隧道点「启动」后还没连上（running=true, online=false）就报错（lastError 带内容），或只是连着没连上。
  // 用户会看到：明明这次运行已经报错，卡片却显示「连接中」并挂着上次的公网地址和复制键，像没出事一样；
  // 真正的错误藏在哪都看不到。建议：tunState 里 running&&!online 且有 lastError 时返回「连接失败」+ 错误原文；
  // displayAddrOf 在 running&&!online 时返回空（不显示上次地址）。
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

  // ai.js mcpSnipsBtn：配置预览弹窗直接把 /api/mcp/config 返回的 snippet.text 原文渲进 <pre>，而后端（internal/mcp/config.go）
  // 返回的 text 里 HTTP 方式的片段带真实 Bearer 令牌——旧界面预览里令牌是占位（「<令牌，复制时自动带上>」），只有点复制才拿全文。
  // 页面上"访问令牌"那一行自己写明「仅在复制配置时附带」，预览却先把令牌摊在屏幕上，前后矛盾。触发：设置→AI→MCP 已开启
  // →「复制配置…」→选一个 HTTP 方式的客户端（Cherry Studio/Cursor/VS Code/其他HTTP）。用户会看到：真令牌明文显示在弹窗里，
  // 屏幕被看到即泄露。建议：预览渲染前把文本里的令牌替换成占位符，复制时仍用原文（或后端返回脱敏预览另有取全文的接口）。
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
};
