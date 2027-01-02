// 设置 → AI 三个子页与连接弹窗（2026-12-22 第二稿），与 关于与其他（B5-07、B5-15、B5-16）。
// AI 部分按 docs/计划/2026-12-22-AI设置和助手-施工计划.md 的接口约定写：多家服务商、连接三步弹窗、
// 外部 AI 工具、用量与权限。旧单页用例的去向见本文件各用例开头的注释。
"use strict";

const DEEPSEEK = { id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-flash", key: "sk-deepseek-1" };
const QWEN = { id: "b", preset: "qwen", protocol: "openai", baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1", model: "qwen-plus", key: "sk-qwen-1" };

// 打开连接弹窗并走到填 Key 那一步（点「连接服务商」→ 选服务商）
async function openConnect(t, page, presetName) {
  const emptyBtn = page.locator(".sap-empty .k-btn-pri");
  if (await emptyBtn.count()) await emptyBtn.click();
  else await page.click(".sap-add");
  await page.waitForSelector(".aic-dlg .aic-r");
  await page.click(`.aic-dlg .aic-r:has-text("${presetName}")`);
  await page.waitForSelector('.aic-dlg input[aria-label="API Key"], .aic-dlg input[aria-label="接口地址"]');
}

// 填 Key 点「连接」，等模型列表出现
async function submitKey(t, page, key) {
  if (key != null) await page.fill('.aic-dlg input[aria-label="API Key"]', key);
  await page.click(".aic-go");
  await page.waitForSelector(".aic-dlg .aic-r-mono, .aic-dlg input[aria-label=\"模型名\"]");
}

// 点选第一个模型，等弹窗关闭（存→测→启用走完）
async function pickModel(t, page, modelId) {
  await page.click(`.aic-dlg .aic-r-mono:has-text("${modelId}")`);
  await page.waitForSelector(".aic-dlg", { state: "detached" });
}

// 测试途中点返回，等浏览器真的断开那次请求
async function cancelTest(page) {
  await Promise.all([
    page.waitForEvent("requestfailed", r => r.url().endsWith("/api/ai/test")),
    page.click(".aic-dlg .aic-back"),
  ]);
}

// 仿真后端里现在的 AI 状态（含 Key，只在用例里看）
async function aiState(t) {
  const r = await fetch(t.url("/__mock/state"), { method: "POST", body: "{}" });
  return (await r.json()).data.ai;
}

module.exports = {
  "仿真 AI 预设、建议模型、可选列表与模拟单价使用同一组模型名": async t => {
    await t.state({ ai: { reset: true } });
    const headers = { "X-Token": "mock", "Content-Type": "application/json" };
    const settings = (await (await fetch(t.url("/api/ai/settings"), { headers })).json()).data;
    for (const [preset, expected] of [
      ["deepseek", ["deepseek-flash", "deepseek-v4-pro"]],
      ["qwen", ["qwen-plus", "qwen3.7-plus", "qwen3.8-flash", "qwen4-max"]],
      ["claude", ["claude-opus-5-6"]],
    ]) {
      const p = settings.presets.find(x => x.id === preset);
      t.eq([p.model, ...(p.models || [])], expected, preset + " 默认和建议模型");
      for (const mode of ["preset", "live"]) {
        await t.state({ ai: { modelsMode: mode } });
        const r = await fetch(t.url("/api/ai/models"), { method: "POST", headers, body: JSON.stringify({ preset, key: "mock" }) });
        const { data } = await r.json();
        t.eq(data.source, mode, "模型来源");
        t.eq(data.models.slice(0, expected.length).map(x => x.id), expected, preset + " 模型列表");
        t.ok(data.models[0].price?.input > 0 && data.models[0].price?.output > 0, "默认模型带有模拟价格");
      }
    }
  },

  "AI 设置：平台晚到后服务商和外部工具按 Linux 说明本机操作": async t => {
    for (const [route, ready, control] of [
      ["ai", ".sap-row", ".sap-more"],
      ["ai/tools", ".sat-tools .sat-em", '.sat-sw [role="switch"]'],
    ]) {
      await t.state({ platform: "windows", headless: false, local: false, ai: { local: false, profiles: [DEEPSEEK], active: "a" } });
      const page = await t.open("#/settings/" + route);
      await page.waitForSelector(ready);
      await t.state({ platform: "linux", headless: true });
      await page.evaluate(() => import("./js/core/data.js").then(m => m.appInfo.refresh(true)));
      const btn = page.locator(control);
      t.eq(await btn.getAttribute("aria-disabled"), "true", "仍为只读");
      t.ok((await btn.getAttribute("data-hold") || "").includes("经 SSH 转发"), route + " 的操作提示更新");
      if (route === "ai/tools") t.ok((await page.getAttribute(".sat-hi", "data-tip")).includes("同一台服务器"), "MCP 提示改用 Linux 的说法");
    }
  },

  "AI 设置：平台晚到后用量页更新文件读取权限的说明，不中断编辑": async t => {
    const page = await t.open("#/settings/ai/usage");
    await page.click(".sau-q .sau-lim");
    await page.fill(".sau-lim-input", "3.21");
    for (const platform of ["darwin", "linux"]) {
      await t.state({ platform, headless: platform === "linux" });
      await page.evaluate(() => import("./js/core/data.js").then(m => m.appInfo.refresh(true)));
      t.eq(await page.inputValue(".sau-lim-input"), "3.21", "额度草稿保留");
      t.ok(await page.locator(".sau-lim-input").evaluate(e => document.activeElement === e), "焦点保留");
      t.eq(await page.isHidden(".sau-rd"), platform === "linux", "无界面版不显示读取本机文件");
      if (platform === "darwin") t.ok((await page.getAttribute(".sau-rd .sau-lt", "data-tip")).includes("替换用户名"), "Mac 不再写 Windows 用户名");
    }
  },

  // 旧「连接测试区分连续调用、第二轮失败和只提供建议」迁移：能力现在看连接弹窗的模型行与列表行的测试结论
  "连接弹窗的模型行与列表行的测试结论区分三种工具能力": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai", { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".sap-row");

    // 列表行：行菜单里「测试连接」，结论按真实后端行为区分 multi / single（ok: false + hint）/ none
    const cases = [
      { res: { ok: true, toolCapability: "multi", tools: "yes", latencyMs: 820 }, expected: "支持连续调用工具", isErr: false },
      { res: { ok: false, toolCapability: "single", tools: "yes", rounds: 2, hint: "工具结果交回之后被拒：多半是思考内容没有原样传回", error: "工具结果交回后的第二轮失败：HTTP 400" }, expected: "工具结果交回之后被拒", isErr: true },
      { res: { ok: true, toolCapability: "none", tools: "no", latencyMs: 820 }, expected: "只能提供建议", isErr: false },
    ];
    await page.route("**/api/ai/test", route => route.fulfill({ json: { ok: true, data: cases[0].res } }));
    for (const c of [...cases]) {
      await page.click('.sap-row[data-id="a"] .sap-more');
      await page.click('.k-menu .k-menu-it:has-text("测试连接")');
      await t.until(async () => (await page.locator('.sap-row[data-id="a"] .sap-ts').innerText()).includes(c.expected), `行上应显示${c.expected}`);
      t.eq(await page.locator('.sap-row[data-id="a"] .sap-ts').evaluate(el => el.classList.contains("is-err")), c.isErr, `${c.expected} 的错误样式`);
      cases.shift();
      await page.clock.fastForward(3500);
      t.ok(!(await page.textContent(".sap-row")).includes(c.expected), "3.5 秒后清掉上一次的结论");
    }
    await page.unroute("**/api/ai/test");

    // 连接弹窗的模型行：Ollama 的模型一条只能提供建议、一条可管理服务器
    await openConnect(t, page, "Ollama");
    await page.click(".aic-go"); // Ollama 不用 Key，直接连
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    const rows = await page.$$eval(".aic-dlg .aic-r-mono", els => els.map(el => ({
      id: el.querySelector(".nm").textContent,
      advice: !!el.querySelector(".aic-ab em.w"),
      server: !!el.querySelector('.aic-ab [data-tip="可管理服务器"]'),
    })));
    const qwen3 = rows.find(r => r.id === "qwen3:8b");
    const llama = rows.find(r => r.id === "llama3.1");
    t.ok(qwen3 && qwen3.advice && !qwen3.server, "qwen3:8b 应显示「只能提供建议」：" + JSON.stringify(rows));
    t.ok(llama && llama.server && !llama.advice, "llama3.1 应显示可管理服务器图标：" + JSON.stringify(rows));
    await page.keyboard.press("Escape");
  },

  // 旧「测试途中换模型并保存，迟到的旧结论不能显示」迁移：弹窗里请求在途时关掉重开，旧结果一律作废
  "连接途中关掉弹窗重开，迟到的旧结果不显示也不覆盖": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    let heldTest = null;
    await page.route("**/api/ai/test", route => {
      if (!heldTest) { heldTest = route; return; } // 第一次扣着不回
      return route.continue();                     // 之后的照常走仿真后端
    });
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-late-1");
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")'); // 存好了，测试在途
    await t.until(() => !!heldTest, "第一次测试已经发出");
    await page.click('.aic-dlg .k-dlg-head-act button[aria-label="关闭"]'); // busy 也能关（叉键不由 openModal 拦）
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    // PUT 成功即通知外层更新列表，不用等测试通过
    await t.until(async () => (await page.locator(".sap-row").count()) === 1, "中途关掉弹窗后已存的第一家应立刻出现在列表中");

    // 重新点连接，走完另一家（第一次尝试已经存下一份、没启用，所以连完是两行）
    await openConnect(t, page, "通义千问");
    await submitKey(t, page, "sk-late-2");
    await pickModel(t, page, "qwen-plus");
    await t.until(async () => (await page.locator(".sap-row").count()) === 2, "第二家连上了（第一家保留在列表中）");
    // 旧的那次测试这时才回来：不该在任何地方显示报错，也不该把状态改回旧的
    await heldTest.fulfill({ json: { ok: true, data: { ok: false, hint: "Key 不对或已失效", error: "invalid x-api-key" } } });
    await page.waitForTimeout(300);
    t.eq(await page.locator(".aic-err").count(), 0, "迟到的旧报错不该显示");
    t.eq(await page.locator(".sap-row").count(), 2, "迟到的结果不该改列表");
    const s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.profiles.length, 2, "迟到的结果不该多建一家：" + JSON.stringify(s.data.profiles.map(p => p.preset)));
    t.eq(s.data.active, s.data.profiles.find(p => p.preset === "qwen").id, "使用中的仍是第二家");
  },

  // 旧「Linux：AI Key 的说法…」迁移：说法移到锁形图标的悬停，keyBroken 看占位
  "Key 的说法分平台（锁形图标悬停），keyBroken 的占位是「旧 Key 无法解密，请重新填写」": async t => {
    const keyTip = page => page.getAttribute(".aic-dlg .aic-lb-act", "data-tip");
    await t.state({ ai: { reset: true } });
    let page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "DeepSeek");
    await t.until(async () => (await keyTip(page)) === "加密存储于本机，更换电脑或 Windows 用户后需重新填写",
      async () => "Windows 的说法：" + await keyTip(page));
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });

    await t.state({ platform: "linux", headless: true });
    page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "DeepSeek");
    await t.until(async () => (await keyTip(page)) === "加密保存，换机器或 secret.key 丢失后需要重填",
      async () => "Linux 的说法：" + await keyTip(page));
    t.ok(!(await keyTip(page)).includes("Windows"), "Linux 上不出现 Windows");
    await page.keyboard.press("Escape");

    // keyBroken 的那一家：更换 Key 时占位写「旧 Key 无法解密，请重新填写」
    await t.state({ platform: "windows", headless: false, ai: { profiles: [{ ...DEEPSEEK, keyBroken: true }], active: "a" } });
    page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换 API Key")');
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    t.eq(await page.getAttribute('.aic-dlg input[aria-label="API Key"]', "placeholder"), "旧 Key 无法解密，请重新填写", "keyBroken 的占位");
  },

  // 旧大用例拆出的「连接保存 + 停用联动胶囊」，加上新增的「三步走完并启用」「移除最后一家回到空状态」
  "连接三步走完并启用、胶囊里的 AI 助手跟着显示；移除最后一家回到空状态并隐藏": async t => {
    await t.state({ ai: { reset: true }, mcp: { reset: true } });
    const page = await t.open("#/settings/ai", { host: true });
    await page.waitForSelector(".sap-empty");
    t.eq(await page.evaluate(() => document.querySelector('[data-dock="ai"]')?.hidden), false, "没配置时胶囊 AI 键照常在（点开是引导门页）");

    // 三步：选服务商 → 填 Key → 选模型，走完自动启用
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-deepseek-test-12345");
    await pickModel(t, page, "deepseek-flash");
    await t.until(async () => (await page.locator('.sap-row[data-id]').count()) === 1, async () => "连上后列表出现一行；dlg=" + await page.locator(".aic-dlg").count()
      + " err=" + (await page.locator(".aic-err").count() ? await page.locator(".aic-err").innerText() : "-")
      + " sap=" + (await page.evaluate(() => document.querySelector(".sap")?.innerText.slice(0, 200) || "(none)"))
      + " errors=" + JSON.stringify(t.errors));
    await t.until(async () => (await page.locator(".sap-row .sap-us").innerText()).includes("使用中"), "新连的那家自动成为使用中");
    const s1 = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s1.data.active, s1.data.profiles[0].id, "后端记下使用中");
    t.eq(s1.data.profiles[0].keySet, true, "Key 存上了");

    // 移除使用中的（也是最后一家）→ 空状态，胶囊 AI 键隐藏
    await page.click(".sap-row .sap-more");
    await page.click('.k-menu .k-menu-it:has-text("移除")');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => page.locator(".sap-empty").isVisible(), "移除最后一家后回到空状态");
    await t.until(() => page.evaluate(() => document.querySelector('[data-dock="ai"]')?.hidden === true), "AI 停用后胶囊 AI 键隐藏");

    // 重新连一家 → 胶囊 AI 键恢复
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-deepseek-test-67890");
    await pickModel(t, page, "deepseek-flash");
    await t.until(() => page.evaluate(() => document.querySelector('[data-dock="ai"]')?.hidden === false), "重新连接后胶囊 AI 键恢复");
  },

  // 新增：Key 无效就地报错，改了再试不会多建一份
  "Key 无效就地报错，改了 Key 再试带上刚建好的 id 不会多建一份": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    const puts = [];
    let failTest = true;
    await page.route("**/api/ai/profiles", route => {
      if (route.request().method() === "PUT") puts.push(JSON.parse(route.request().postData() || "{}"));
      return route.continue();
    });
    await page.route("**/api/ai/test", route => (failTest
      ? route.fulfill({ json: { ok: true, data: { ok: false, hint: "Key 不对或已失效", error: "HTTP 401 invalid x-api-key" } } })
      : route.continue()));
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-bad-1");
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    // 测试没通过：留在弹窗里就地报错，回到填 Key 那一步
    await t.until(() => page.locator(".aic-err .aic-err-tx").innerText().then(x => x.includes("Key 不对或已失效")), "应就地显示后端的 hint");
    t.eq(await page.locator('.aic-dlg input[aria-label="API Key"]').count(), 1, "回到填 Key 那一步，能改了再试");
    let s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.profiles.length, 1, "第一次存了一份，测试失败不启用但保留在列表中");
    t.eq(s.data.active, "", "测试没通过不启用");

    // 改 Key 再试：带上刚建好的 id，不又建一份
    failTest = false;
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-good-2");
    await page.click(".aic-go");
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await pickModel(t, page, "deepseek-flash");
    await t.until(async () => (await page.locator(".sap-row").count()) === 1, "重试成功后列表有一行");
    t.eq(puts.length, 2, "一共存了两次（新建一次、更新一次）");
    t.ok(puts[0].preset === "deepseek" && !puts[0].id, "第一次是新建：" + JSON.stringify(puts[0]));
    t.ok(puts[1].id && !puts[1].preset, "第二次带 id 更新，不又建一份：" + JSON.stringify(puts[1]));
    s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.profiles.length, 1, "最终只有一家");
    t.eq(s.data.active, s.data.profiles[0].id, "重试成功后启用");
  },

  // 新增：测试没过时，原来使用中的那家不变；存过即同步外层列表，再连同一家不撞 409
  "测试没过时原来使用中的那家不变，新连的那家保留在列表中但不启用": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    let failTest = true;
    await page.route("**/api/ai/test", route => (failTest
      ? route.fulfill({ json: { ok: true, data: { ok: false, hint: "Key 不对或已失效", error: "401" } } })
      : route.continue()));
    await openConnect(t, page, "通义千问");
    await submitKey(t, page, "sk-qwen-bad");
    await page.click('.aic-dlg .aic-r-mono:has-text("qwen-plus")');
    await t.until(async () => (await page.locator(".aic-err").count()) === 1, "新连接测试失败就地报错");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    // 未刷新页面时外层列表应立刻反映刚保存的那家，再从「连接服务商」点进去标「已连接」且不撞 409
    await t.until(async () => (await page.locator(".sap-row").count()) === 2, "测试失败关掉弹窗后外层列表应立即更新为两行");
    const s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.active, "a", "使用中的仍是原来那家");
    t.eq(s.data.profiles.length, 2, "新连的那家保留在列表中");
    t.eq(s.data.profiles.find(p => p.preset === "qwen").id === s.data.active, false, "新连的没有被启用");

    failTest = false;
    await page.click(".sap-add");
    await page.waitForSelector(".aic-dlg .aic-r");
    t.ok((await page.locator('.aic-dlg .aic-r:has-text("通义千问")').innerText()).includes("已连接"), "再打开列表时通义千问已标「已连接」");
    await page.click('.aic-dlg .aic-r:has-text("通义千问")');
    await submitKey(t, page, "sk-qwen-ok");
    await pickModel(t, page, "qwen-plus");
    await t.until(async () => (await page.locator('.sap-row .sap-us').count()) === 1 && (await page.locator(".sap-row").count()) === 2, "再连同一家应平滑更新并启用，不撞 409");
  },

  // 新增：MiMo 粘贴 tp- 开头的 Key 自动换接入点
  "MiMo 粘贴 tp- 开头的 Key 自动换到 Token Plan 接入点": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "小米 MiMo");
    await page.click(".aic-adv"); // 地址收在高级选项里
    const urlIn = page.locator('.aic-dlg input[aria-label="接口地址"]');
    t.eq(await urlIn.inputValue(), "https://api.xiaomimimo.com/v1", "默认是按量付费地址");
    await page.fill('.aic-dlg input[aria-label="API Key"]', "tp-abcdef123456");
    await t.until(async () => (await urlIn.inputValue()) === "https://token-plan-cn.xiaomimimo.com/v1", "tp- 开头自动换到 Token Plan 中国站");
    const onChip = await page.$eval(".aic-ep button.on", el => el.textContent);
    t.eq(onChip, "Token Plan · 中国", "接入点胶囊跟着选中");
    // 选「Claude」协议：地址换成同一接入点对应的 Claude 地址
    await page.click('.aic-dlg .k-seg [data-value="anthropic"]');
    await t.until(async () => (await urlIn.inputValue()) === "https://token-plan-cn.xiaomimimo.com/anthropic", "Claude 协议换成同一接入点的 anthropic 地址");
  },

  // 旧 app-moved「换服务商前先问再清旧 Key」两条删除后改写的新用例：切换不清 Key，切回去能直接用
  "两家来回切换，原来那家的 Key 还在，切回去能直接用": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK, QWEN], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    // 切到另一家
    await page.click('.sap-row[data-id="b"] .sap-use');
    await t.until(async () => (await (await fetch(t.url("/api/ai/settings"))).json()).data.active === "b", "切到 qwen");
    await t.until(async () => (await page.locator('.sap-row[data-id="b"] .sap-us').count()) === 1, "行上显示使用中");
    // 切回去
    await page.click('.sap-row[data-id="a"] .sap-use');
    await t.until(async () => (await (await fetch(t.url("/api/ai/settings"))).json()).data.active === "a", "切回 deepseek");
    const s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.profiles.find(p => p.id === "a").keySet, true, "deepseek 的 Key 还在");
    t.eq(s.data.profiles.find(p => p.id === "b").keySet, true, "qwen 的 Key 也还在");
    // 切回去能直接用：更换 Key 时占位是「已设置（留空不修改）」，留空直接连
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换 API Key")');
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    t.eq(await page.getAttribute('.aic-dlg input[aria-label="API Key"]', "placeholder"), "已设置（留空不修改）", "已连过的占位");
    await page.click(".aic-go"); // 留空直接连，用存着的 Key
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await pickModel(t, page, "deepseek-flash");
    const s2 = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s2.data.profiles.find(p => p.id === "a").keySet, true, "留空保存后 Key 还在");
  },

  // 新增：移除使用中的那家后改用下一家
  "移除使用中的那家后改用列表里的下一家": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK, QWEN], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("移除")');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    t.ok((await page.textContent(".k-mask:not(.is-leave) .k-dlg-body")).includes("切换至其他服务商"), "确认框说明会切到其他服务商");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(async () => (await page.locator('.sap-row[data-id="a"]').count()) === 0, "那一行移除了");
    const s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.active, "b", "改用下一家");
    t.eq(s.data.profiles.length, 1, "只剩一家");
    await t.until(async () => (await page.locator('.sap-row[data-id="b"] .sap-us').count()) === 1, "下一家显示使用中");
  },

  // 旧大用例拆出的「每日额度校验」迁移到用量页：就地改、改完即存，负数拦下；精确值不悄悄改写；悬停含本月用量
  "用量页：每日上限点数字就地改、改完即存，负数就地拦下": async t => {
    await t.state({
      ai: {
        reset: true,
        profiles: [DEEPSEEK],
        active: "a",
        quota: { assistant: 12345, gamechat: 300 },
        today: {
          assistant: { requests: 12, tokens: 123456, cost: { USD: 0.0312 } },
          gamechat: { requests: 3, tokens: 5600, cost: { USD: 0.002 } },
          companion: { requests: 2, tokens: 2400 },
        },
        month: {
          assistant: { requests: 80, tokens: 1234567, cost: { USD: 0.42, CNY: 1.3 } },
          gamechat: { requests: 20, tokens: 45000, cost: { USD: 0.01 } },
          companion: { requests: 9, tokens: 10800 },
        },
      },
      stage5: { readFiles: "never" },
    });
    const page = await t.open("#/settings/ai/usage");
    await page.waitForSelector('.sau-q[data-q="assistant"] .sau-lim');

    // 每个功能的用量悬停显示今日 + 本月（无费用不写括号）
    t.eq(
      await page.getAttribute('.sau-q[data-q="assistant"] .sau-use', "data-tip"),
      "今日已用 12.3 万 token（$0.03） · 本月 123.5 万 token（$0.42 + ¥1.30）",
      "有费用时悬停应含今日和本月 token 与费用",
    );
    t.eq(
      await page.getAttribute('.sau-q[data-q="companion"] .sau-use', "data-tip"),
      "今日已用 2,400 token · 本月 1.1 万 token",
      "无费用时悬停不写括号",
    );

    // 点进 12345 和 300 不改就失焦：编辑用精确值，且不发请求、不悄悄改掉原值
    const quotaPuts = [];
    page.on("request", r => { if (r.method() === "PUT" && new URL(r.url()).pathname === "/api/ai/quota") quotaPuts.push(JSON.parse(r.postData() || "{}")); });
    await page.click('.sau-q[data-q="assistant"] .sau-lim');
    await page.waitForSelector(".sau-lim-input");
    t.eq(await page.inputValue(".sau-lim-input"), "1.2345", "12345 编辑初值应为精确值 1.2345");
    await page.click(".sau-cost");
    await page.waitForSelector(".sau-lim-input", { state: "detached" });

    await page.click('.sau-q[data-q="gamechat"] .sau-lim');
    await page.waitForSelector(".sau-lim-input");
    t.eq(await page.inputValue(".sau-lim-input"), "0.03", "300 编辑初值应为精确值 0.03");
    await page.click(".sau-cost");
    await page.waitForSelector(".sau-lim-input", { state: "detached" });
    await page.waitForTimeout(150);
    t.eq(quotaPuts, [], "没改过值不应发 PUT /api/ai/quota");
    const st0 = await aiState(t);
    t.eq([st0.quota.assistant, st0.quota.gamechat], [12345, 300], "原值 12345 和 300 不应被悄悄改动");

    // 负数拦下、改完即存，且改额度后 readFiles 不会被响应重置回默认
    await page.click('.sau-q[data-q="assistant"] .sau-lim');
    await page.waitForSelector(".sau-lim-input");
    await page.fill(".sau-lim-input", "-5");
    await page.press(".sau-lim-input", "Enter");
    await t.until(() => page.evaluate(() => document.querySelector(".sau-lim-input")?.classList.contains("is-bad")), "负数应就地标红且不存");
    t.eq(await page.locator(".sau-lim-input").count(), 1, "填错不退出编辑");
    await page.fill(".sau-lim-input", "12");
    await page.press(".sau-lim-input", "Enter");
    await t.until(async () => (await aiState(t)).quota.assistant === 120000, "12 万 token 应写成 120000");
    await t.until(async () => (await page.locator(".sau-lim-input").count()) === 0, "存完退出编辑");
    t.ok((await page.locator('.sau-q[data-q="assistant"] .sau-lim').innerText()).includes("12"), "行上显示新的上限");
    t.eq(await page.getAttribute('.sau-rd .k-seg [data-value="never"]', "aria-checked"), "true", "保存额度后 readFiles 不应变回默认");
  },

  // 旧大用例拆出的「自填单价」迁移到用量页的单价弹窗
  "用量页：单价弹窗里自填单价添加、标当前、删除": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai/usage");
    await page.waitForSelector('.sau-q[data-q="assistant"]');
    const puts = [];
    await page.route("**/api/ai/prices", route => {
      if (route.request().method() === "PUT") puts.push(JSON.parse(route.request().postData() || "{}"));
      return route.continue();
    });
    await page.click('button[aria-label="单价"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    // 尚无自填单价时（列表分支为 null）弹窗正文不应显示出字面「null」
    t.ok(!(await page.locator(".k-mask:not(.is-leave) .k-dlg-extra").innerText()).includes("null"), "无自填单价时单价弹窗不应出现字面 null");
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("自填单价")');
    await page.waitForSelector('.k-mask:not(.is-leave) [data-pf="in"] input');
    await page.fill('.k-mask:not(.is-leave) [data-pf="in"] input', "1.5");
    await page.fill('.k-mask:not(.is-leave) [data-pf="out"] input', "3");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => puts.length === 1 && !!puts[0].addPrices, "应发按条增加的请求");
    t.eq(puts[0].addPrices[0], { model: "deepseek-flash", currency: "CNY", input: 1.5, output: 3 }, "只发添加的那条");
    await t.until(async () => (await page.locator(".sau-pr.is-cur").count()) === 1, "列表出现并标「当前」");
    // 已有当前模型自填单价时（mpText 分支为 null）同样不应显示出「null」
    t.ok(!(await page.locator(".k-mask:not(.is-leave) .k-dlg-extra").innerText()).includes("null"), "有自填单价时单价弹窗不应出现字面 null");
    await page.click(".sau-pr.is-cur .k-btn-ico");
    await t.until(() => puts.length === 2 && !!puts[1].removePrices, "删除应发按条删除的请求");
    t.eq(puts[1].removePrices, ["deepseek-flash"], "只发删的那条");
    await t.until(async () => (await page.locator(".sau-pr").count()) === 0, "删除后列表清空");
  },

  // 旧大用例拆出的「读取本机文件三档」迁移到用量页
  "用量页：读取本机其他文件三档，总是允许先确认": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" }, stage5: { readFiles: "ask" } });
    const page = await t.open("#/settings/ai/usage");
    await page.waitForSelector(".sau-rd .k-seg");
    await page.click('.sau-rd .k-seg [data-value="always"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    t.ok((await page.textContent(".k-mask:not(.is-leave) .k-dlg-body")).includes("密钥与密码"), "确认框应注明密钥与密码例外");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(async () => (await (await fetch(t.url("/__mock/state"), { method: "POST", body: "{}" })).json()).data.stage5.readFiles === "always", "确认后写成 always");
    await page.click('.sau-rd .k-seg [data-value="never"]');
    await t.until(async () => (await (await fetch(t.url("/__mock/state"), { method: "POST", body: "{}" })).json()).data.stage5.readFiles === "never", "切不允许直接写成 never");
  },

  // 旧大用例拆出的「MCP 配置预览」+ 新增 kind 三种键，迁移到工具页
  "工具页：kind 三种键（link 调 open、command 直接复制、config 打开预览且令牌占位）": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" }, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/settings/ai/tools");
    await page.waitForSelector(".sat-tr");
    await page.evaluate(() => { window.__copied = []; Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async x => { window.__copied.push(x); } } }); });
    const tok = await page.evaluate(() => fetch("/api/mcp").then(r => r.json()).then(j => j.data.tokenSet));
    t.eq(tok, true, "开启时应已生成令牌");

    // link：Cherry Studio 的「添加」调 POST /api/mcp/open
    await page.click('.sat-tr:has-text("Cherry Studio") button:has-text("添加")');
    await t.until(async () => (await (await fetch(t.url("/__mock/state"), { method: "POST", body: "{}" })).json()).data.mcp.opened.includes("cherry"), "link 键应调 POST /api/mcp/open");

    // command：Claude Code 的「复制命令」直接复制命令文本
    await page.click('.sat-tr:has-text("Claude Code") button:has-text("复制命令")');
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "command 键应直接复制");
    t.ok((await page.evaluate(() => window.__copied[0])).includes("claude mcp add --scope user minedeck"), "复制的是命令：" + await page.evaluate(() => window.__copied[0]));

    // config：Claude Desktop 的「复制配置」打开预览弹窗（结构可见）；「其他工具」的预览里令牌是占位，点复制才拿到全文
    await page.click('.sat-tr:has-text("Claude Desktop") button:has-text("复制配置")');
    await page.waitForSelector(".k-mask:not(.is-leave) .sat-pre");
    t.ok((await page.locator(".k-mask:not(.is-leave) .sat-pre").innerText()).includes("mcpServers"), "预览应展示配置结构");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="close"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    const realTok = await page.evaluate(() => fetch("/__mock/state", { method: "POST", body: "{}" }).then(r => r.json()).then(j => j.data.mcp.token));
    await page.click('.sat-tr:has-text("其他工具") button:has-text("复制配置")');
    await page.waitForSelector(".k-mask:not(.is-leave) .sat-pre");
    const pre = await page.locator(".k-mask:not(.is-leave) .sat-pre").innerText();
    t.ok(!pre.includes(realTok), "预览里不应露出真实令牌");
    t.ok(pre.includes("<令牌，复制时自动带上>"), "预览里令牌应是占位：" + pre.slice(0, 120));
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("复制配置")');
    await t.until(() => page.evaluate(() => window.__copied.length === 2), "点复制应写入剪贴板");
    t.ok((await page.evaluate(() => window.__copied[1])).includes(realTok), "复制出来的才带完整令牌");
  },

  "连接弹窗：点过已连接的一家再返回连另一家，原来那家不变": async t => {
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    await openConnect(t, page, "DeepSeek");
    await page.waitForSelector(".aic-form");
    await page.click(".aic-back");
    await page.click('.aic-dlg .aic-r:has-text("通义千问")');
    await submitKey(t, page, "sk-qwen-new");
    await page.click('.aic-dlg .aic-r-mono:has-text("qwen-plus")');
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    const ai = await aiState(t);
    t.eq(ai.profiles.length, 2, "应新增一家");
    const [a, b] = ai.profiles;
    t.eq([a.preset, a.baseUrl, a.key, a.model].join(), [DEEPSEEK.preset, DEEPSEEK.baseUrl, DEEPSEEK.key, DEEPSEEK.model].join(), "原来那家不该被改");
    t.eq([b.preset, b.key, b.model].join(), "qwen,sk-qwen-new,qwen-plus", "新的一家存自己的");
  },

  "服务商页：给没在用的一家更换模型，不替换正在用的那一家": async t => {
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK, QWEN], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.click('.sap-row[data-id="b"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换模型")');
    await page.click('.aic-dlg .aic-r-mono:has-text("qwen4-max")');
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    const ai = await aiState(t);
    t.eq(ai.active, "a", "正在用的那一家不变");
    t.eq(ai.profiles.find(x => x.id === "b").model, "qwen4-max", "模型已更换");
    await t.until(() => page.locator('.sap-row[data-id="b"]').innerText().then(x => x.includes("qwen4-max") && x.includes("使用")), "行上显示新模型");
  },

  "服务商页：测试没结束时「正在测试」一直留着；移除时发现别的窗口改过，不删并换成新的": async t => {
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai", { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".sap-row");
    let release;
    await page.route("**/api/ai/test", async route => { await new Promise(r => { release = r; }); await route.continue(); });
    await page.click(".sap-more");
    await page.click('.k-menu .k-menu-it:has-text("测试连接")');
    await t.until(() => !!release, "应发出测试请求");
    await page.clock.fastForward(3900); // 比结论的停留时间（3.5 秒）长
    t.ok((await page.textContent(".sap-row")).includes("正在测试"), "还没测完，字不该收掉");
    release();
    await t.until(() => page.textContent(".sap-row").then(x => x.includes("连接正常")), "测完显示结论");
    await page.clock.fastForward(3500);
    await t.until(() => page.textContent(".sap-row").then(x => !x.includes("连接正常")), "结论停留一会儿收掉", 6000);

    t.allowErrors = true; // 故意碰一次 409
    await t.state({ ai: { profiles: [{ ...DEEPSEEK, model: "deepseek-v4-pro" }], active: "a" } });
    await page.click(".sap-more");
    await page.click('.k-menu .k-menu-it:has-text("移除")');
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("移除")');
    await page.waitForSelector(".k-toast.is-err");
    await t.until(() => page.textContent(".sap-row").then(x => x.includes("deepseek-v4-pro")), "换成别的窗口存的那一份");
    t.eq((await aiState(t)).profiles.length, 1, "不该删掉");
  },

  "工具页：重置令牌以后复制到的是新令牌；打不开的工具改给配置": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" }, mcp: { reset: true, enabled: true } });
    const page = await t.open("#/settings/ai/tools");
    await page.waitForSelector(".sat-tr");
    await page.evaluate(() => { window.__copied = []; Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async x => { window.__copied.push(x); } } }); });
    const token = () => page.evaluate(() => fetch("/__mock/state", { method: "POST", body: "{}" }).then(r => r.json()).then(j => j.data.mcp.token));
    const old = await token();
    // 重置后先不让新配置回来，这时点复制也不能拿到旧的
    let release;
    await page.route("**/api/mcp/config", async route => { if (!release) await new Promise(r => { release = r; }); await route.continue(); });
    await page.click('.sat-kv button:has-text("重置令牌")');
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("重置")');
    await t.until(() => !!release, "重置后应重新读取配置");
    const fresh = await token();
    t.ok(fresh && fresh !== old, "令牌应已更换");
    release();
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.click('.sat-tr[data-tool="other"] button');
    const pre = await page.locator(".k-mask:not(.is-leave) .sat-pre").innerText();
    t.ok(!pre.includes(old) && !pre.includes(fresh), "预览里新旧令牌都不露出");
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("复制配置")');
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "应写入剪贴板");
    const text = await page.evaluate(() => window.__copied[0]);
    t.ok(text.includes(fresh) && !text.includes(old), "复制的应是新令牌");
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 别的窗口刚重置过令牌：点「复制配置」前应重新拉一次 /api/mcp/config，复制到最新的令牌
    await page.unroute("**/api/mcp/config");
    let configReqs = 0;
    page.on("request", r => { if (r.method() === "GET" && new URL(r.url()).pathname === "/api/mcp/config") configReqs++; });
    await fetch(t.url("/api/mcp/token"), { method: "POST" });
    const newer = await token();
    t.ok(newer && newer !== fresh, "另一窗口重置后令牌应再次更换");
    const reqBefore = configReqs;
    await page.click('.sat-tr[data-tool="other"] button');
    await page.waitForSelector(".k-mask:not(.is-leave) .sat-pre");
    t.ok(configReqs > reqBefore, "点 config 键前应重新请求 GET /api/mcp/config");
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("复制配置")');
    await t.until(() => page.evaluate(() => window.__copied.length === 2), "应再次写入剪贴板");
    const text2 = await page.evaluate(() => window.__copied[1]);
    t.ok(text2.includes(newer) && !text2.includes(fresh), "复制的应是另一窗口刚重置的新令牌");
    await page.waitForSelector(".k-mask", { state: "detached" });

    t.allowErrors = true; // 故意打不开与令牌损坏
    await t.state({ mcp: { openFail: true } });
    await page.click('.sat-tr[data-tool="vscode"] button:has-text("添加")');
    await page.waitForSelector(".k-toast.is-err");
    await page.waitForSelector(".k-mask:not(.is-leave) .sat-pre");
    t.ok((await page.locator(".k-mask:not(.is-leave) .sat-pre").innerText()).includes("servers"), "应改给这一家的配置");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="close"]');
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 令牌解不开时 GET /api/mcp/config 返回 400：报错且不弹旧配置预览
    await t.state({ mcp: { tokenBroken: true } });
    await page.click('.sat-tr[data-tool="other"] button');
    await t.until(() => page.locator(".k-toast.is-err").count().then(c => c > 0), "令牌解不开时应报读取配置失败");
    t.eq(await page.locator(".k-mask:not(.is-leave) .sat-pre").count(), 0, "令牌解不开时不应打开旧预览");
  },

  "工具页：按客户端自己报的名字对到行上，认不出的归到其他工具": async t => {
    const last = new Date(Date.now() - 180 * 1000).toISOString();
    const names = { "claude-ai": "claude", "claude-code": "claude-code", "codex-mcp-client": "codex", "cursor-vscode": "cursor", "Visual Studio Code": "vscode", Zed: "other" };
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" }, mcp: { reset: true, enabled: true, clients: Object.keys(names).map(name => ({ name, transport: "stdio", calls: 1, last })) } });
    const page = await t.open("#/settings/ai/tools");
    await page.waitForSelector('.sat-tr[data-tool="codex"]');
    const rows = await page.$$eval(".sat-tr", els => Object.fromEntries(els.map(x => [x.dataset.tool, x.querySelector(".sat-st").innerText.trim()])));
    for (const id of Object.values(names)) t.ok(rows[id].includes("3 分钟前"), id + " 应显示最近调用：" + rows[id]);
    t.eq([rows.cherry, rows.trae].join(""), "", "没连过的不显示");
    t.ok(rows.other.includes("Zed"), "认不出的写明名字：" + rows.other);
    t.eq(Object.keys(rows).length, 8, "HTTP 和 stdio 合成「其他工具」一行");
  },

  "用量页：上限填错时点别处不抢回焦点，改对了照样存；保存途中只读且不重复发": async t => {
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a", quota: { assistant: 500000 } } });
    const page = await t.open("#/settings/ai/usage", { host: true });
    await page.click('.sau-q[data-q="assistant"] .sau-lim');
    await page.fill(".sau-lim-input", "abc");
    await page.click(".sau-cost");
    await t.until(() => page.locator(".sau-lim-input").evaluate(x => x.classList.contains("is-bad") && document.activeElement !== x), "标红、不抢焦点");

    // 保存途中设为只读，回车 + 失焦 + 离开前保存共用同一个 Promise，只发一次 PUT
    let releasePut = null;
    const puts = [];
    await page.route("**/api/ai/quota", async route => {
      if (route.request().method() !== "PUT") return route.continue();
      puts.push(JSON.parse(route.request().postData() || "{}"));
      await new Promise(r => { releasePut = r; });
      return route.continue();
    });
    await page.fill(".sau-lim-input", "80");
    await page.keyboard.press("Enter");
    await t.until(() => !!releasePut, "应发出一次 PUT /api/ai/quota");
    t.eq(await page.locator(".sau-lim-input").evaluate(el => el.readOnly), true, "保存途中输入框应为只读");
    // 途中再触发失焦并点胶囊离开（若弹离开前拦点「保存」），都应共用在途 Promise
    await page.click(".sau-cost");
    await page.click('#dock [data-dock="home"]');
    const saveBtn = page.locator('.k-mask:not(.is-leave) .k-dlg [data-key="save"]');
    if (await saveBtn.count()) await saveBtn.click();
    await page.waitForTimeout(150);
    t.eq(puts.length, 1, "回车、失焦与离开前保存只应发出一次 PUT");
    releasePut();
    await t.until(() => page.evaluate(() => location.hash === "#/"), "存完离开");
    t.eq(puts.length, 1, "卸载后也不应重复发 PUT");
    t.eq((await aiState(t)).quota.assistant, 800000, "应存上 800000");
  },

  // 新增：待确认数量与最近操作
  "工具页：待确认列表、最近操作（不列 propose）、侧栏待确认数量": async t => {
    const threeMinAgo = new Date(Date.now() - 180 * 1000).toISOString();
    await t.state({
      ai: { profiles: [DEEPSEEK], active: "a" },
      mcp: { reset: true, enabled: true, clients: [{ name: "Claude Desktop", transport: "stdio", protocol: "2025-06-18", calls: 5, last: threeMinAgo }],
        propose: [{ op: "instance.props.set", title: "修改 server.properties", actor: "claude-ai" }, { op: "instance.backup.create", title: "创建备份", actor: "Cherry Studio" }] },
    });
    const page = await t.open("#/settings/ai/tools");
    await page.waitForSelector(".sat-pend button");
    t.eq(await page.locator(".sat-pend button").count(), 2, "两条待确认");
    t.ok((await page.locator(".sat-pend").innerText()).includes("修改 server.properties"), "待确认显示标题");
    // 照真后端 ops.Proposal 形状：无顶层 actor，读 caller.actor 与 args.inst
    const propResp = await (await fetch(t.url("/api/ops/proposals"))).json();
    t.eq("actor" in propResp.data[0], false, "/api/ops/proposals 不应带多余顶层 actor");
    t.eq([propResp.data[0].caller.actor, propResp.data[0].args.inst], ["claude-ai", "生存服 · 朋友"], "caller.actor 与 args.inst 应照真后端下发");
    const subText = await page.locator(".sat-pend button small").first().innerText();
    t.ok(subText.includes("claude-ai") && subText.includes("生存服 · 朋友"), "待确认副标题应显示提出者与服务器名：" + subText);
    // 最近操作：有 title，相对时间，不列 event 为 propose 的那条
    await page.waitForSelector(".sat-lr");
    const logText = await page.locator(".sat-loglist").innerText();
    t.ok(logText.includes("启动服务器"), "最近操作显示 title：" + logText.slice(0, 80));
    t.ok(!logText.includes("T10:"), "时间用相对说法不露 RFC3339");
    const logCount = await page.locator(".sat-lr").count();
    const rawCount = await page.evaluate(() => fetch("/api/ops/log?src=mcp&limit=30").then(r => r.json()).then(j => j.data.length));
    t.eq(logCount, rawCount - 1, "event 为 propose 的那条不列");
    // 连过的工具按 clients[].name 对到行上，相对时间
    await t.until(() => page.locator('.sat-tr:has-text("Claude Desktop") .sat-st').innerText().then(x => x.includes("分钟前")), "连过的工具显示相对时间");
    // 侧栏「外部 AI 工具」后面的待确认数量
    await t.until(() => page.locator('.st-sub[data-sub="tools"] .st-cnt').innerText().then(x => x === "2"), "侧栏应显示待确认数量 2");
    // 点待确认的一行打开 AI 助手抽屉
    await page.click(".sat-pend button");
    await t.until(() => page.evaluate(() => !document.querySelector(".as-dw")?.hidden), "应打开 AI 助手抽屉");
  },

  // 旧「复审整改（AI 页）」迁移：自定义选 Claude 拉模型带 protocol/auth/echo、地址就地校验、409 以后重读
  "连接弹窗：自定义选 Claude 拉模型带 protocol/auth/echo，地址就地校验，409 以后重读再试": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "自定义接口");
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://relay.example.com/anthropic");
    await page.click('.aic-dlg .k-seg [data-value="anthropic"]');
    await page.click(".aic-adv");
    // 鉴权与思考回传在高级选项里
    await page.waitForSelector('.aic-av .k-seg [data-value="both"]');
    let modelsReq = null;
    await page.route("**/api/ai/models", route => {
      modelsReq = JSON.parse(route.request().postData() || "{}");
      return route.fulfill({ json: { ok: true, data: { models: [{ id: "claude-opus-5-5", tools: true, vision: true, price: { input: 4, output: 20, currency: "USD" } }], source: "live" } } });
    });
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-ant-test-123");
    await page.click(".aic-go");
    await t.until(() => !!modelsReq, "应发 POST /api/ai/models");
    t.eq(modelsReq.protocol, "anthropic", "自定义选 Claude 协议应带 protocol");
    t.eq(modelsReq.auth, "", "鉴权默认应显式传空串");
    t.eq(modelsReq.echo, "auto", "应带上 echo");
    await page.unroute("**/api/ai/models");
    await page.waitForSelector(".aic-dlg .aic-r-mono");

    // 地址就地校验：填错不弹右上角提示
    await page.click('.aic-dlg .aic-back, .aic-dlg button[aria-label="返回"]').catch(() => {});
    // 没有返回键（从列表直接进来的新建没有 back），直接改地址框重新校验：关掉重开
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    await openConnect(t, page, "自定义接口");
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "ftp://bad.example.com");
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-x");
    await page.click(".aic-go");
    await t.until(() => page.evaluate(() => {
      const f = document.querySelector('.aic-dlg input[aria-label="接口地址"]')?.closest(".k-field");
      return !!f && f.classList.contains("is-bad");
    }), "非法地址应就地标红");
    t.eq(await page.locator(".k-toast.is-err").count(), 0, "表单校验不应弹右上角报错提示");

    // 409 以后重读：第一次 PUT 返回 409，弹窗报错并重读设置，再试成功
    t.allowErrors = true; // 故意回一次 409：控制台的资源加载报错不算，脚本自己的错照样查
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-409-test");
    let putCount = 0;
    let settingsReloads = 0;
    await page.route("**/api/ai/profiles", route => {
      if (route.request().method() === "PUT" && ++putCount === 1) {
        return route.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ ok: false, error: "AI 设置刚在别的窗口改过，这一页显示的还是旧的。重新读取以后再改" }) });
      }
      return route.continue();
    });
    await page.route("**/api/ai/settings", route => { settingsReloads++; return route.continue(); });
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    await t.until(async () => (await page.locator(".aic-err").count()) === 1, "409 应就地报错");
    await t.until(() => settingsReloads > 0, "409 后应重读设置");
    await page.unroute("**/api/ai/profiles");
    await page.unroute("**/api/ai/settings");
    // 重试：回模型步再选一次
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")').catch(async () => {
      await page.click(".aic-go");
      await page.waitForSelector(".aic-dlg .aic-r-mono");
      await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    });
    await t.until(async () => (await page.locator(".sap-row").count()) === 1, "重试成功");
  },

  // 旧 app-moved「同网站只改路径…换到别的网站…」迁移到连接弹窗的更换 Key 流程
  "更换 Key：同网站只改路径留空即可直接存，换到别的网站必须填新 Key": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    const puts = [];
    let modelsCount = 0;
    await page.route("**/api/ai/profiles", route => {
      if (route.request().method() === "PUT") puts.push(JSON.parse(route.request().postData() || "{}"));
      return route.continue();
    });
    await page.route("**/api/ai/models", route => { modelsCount++; return route.continue(); });

    const openKeyStep = async () => {
      await page.click('.sap-row[data-id="a"] .sap-more');
      await page.click('.k-menu .k-menu-it:has-text("更换 API Key")');
      await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
      await page.click(".aic-adv");
    };
    // 1. 同网站只改路径：Key 留空，直接连，请求不带 Key，旧 Key 保留
    await openKeyStep();
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://api.deepseek.com/v1");
    await page.click(".aic-go");
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await pickModel(t, page, "deepseek-flash");
    await t.until(() => puts.length === 1, "应发保存请求");
    t.ok(!("key" in puts[0]), "请求不该带 Key：" + JSON.stringify(puts[0]));
    t.eq(puts[0].id, "a", "带 id 更新") ;
    let s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.profiles.find(p => p.id === "a").keySet, true, "同网站改路径旧 Key 保留");

    // 2. 换到别的网站又留空 Key：拦下、标红 Key 框，不发请求
    const before = modelsCount;
    await openKeyStep();
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://api.example.com/v1");
    await page.click(".aic-go");
    await t.until(() => page.evaluate(() => {
      const f = document.querySelector('.aic-dlg input[aria-label="API Key"]')?.closest(".k-field");
      return !!f && f.classList.contains("is-bad") && (f.textContent || "").includes("接口地址已更换，请填写新的 API Key");
    }), "换网站没填 Key 应拦下并标红 Key 框");
    await page.waitForTimeout(200);
    t.eq(modelsCount, before, "被拦下时不应发取模型请求");
    t.eq(puts.length, 1, "被拦下时不应发保存请求");
    // 填上新 Key 就能继续
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-new-site");
    await page.click(".aic-go");
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await pickModel(t, page, "deepseek-flash");
    await t.until(() => puts.length === 2, "填上新 Key 后应能存");
    t.eq(puts[1].key, "sk-new-site", "换网站带上新 Key");
  },

  // 旧 app-moved 模型列表四条（乱序、改地址换服务商、清 Key 缓存、临时 Key 缓存）迁移到连接弹窗：
  // 弹窗每次点「连接」都重新拉，不拿旧结果充数；迟到的旧结果不显示
  "连接弹窗：每次点连接都重新拉模型列表，迟到的旧结果不显示": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    const reply = (route, id) => route.fulfill({ json: { ok: true, data: { models: [{ id }], source: "live" } } });
    let n = 0, first;
    await page.route("**/api/ai/models", route => {
      if (++n === 1) { first = route; return; }
      return reply(route, "new-model");
    });
    await page.waitForSelector(".sap-empty");
    // 第一次：慢请求在途时关掉弹窗
    await openConnect(t, page, "DeepSeek");
    // submitKey 会等列表出现，在这里必须先关弹窗，不能等第一次的结果。
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-x");
    await page.click(".aic-go");
    await t.until(() => !!first, "第一次请求已经发出");
    await page.click('.aic-dlg .k-dlg-head-act button[aria-label="关闭"]'); // 请求在途时 Esc 不关
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    // 第二次：快请求先回来
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-x");
    await t.until(async () => (await page.locator(".aic-dlg .aic-r-mono").count()) === 1, "第二次的结果应显示");
    t.eq(await page.locator(".aic-dlg .aic-r-mono .nm").innerText(), "new-model", "显示第二次拉到的");
    const [old] = await Promise.all([page.waitForResponse("**/api/ai/models"), reply(first, "old-model")]);
    await old.finished();
    await page.evaluate(() => new Promise(requestAnimationFrame));
    t.eq(await page.locator(".aic-dlg .aic-r-mono .nm").innerText(), "new-model", "迟到的旧结果不该覆盖");
    t.eq(n, 2, "每次点连接都重新拉，不拿缓存充数（请求 " + n + " 次）");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
  },

  // 旧 app-moved「模型列表拉的时候在搜索框打字」迁移：模型多于 8 个或 source=preset 时显示搜索框，支持手填模型名
  "连接弹窗：模型多于 8 个时列表上面有搜索框，边打边筛；preset 与 live 均支持手填模型名": async t => {
    // 1. source=live（模型多于 8 个）：占位「搜索模型」，完全匹配时不加「使用」行，不匹配时末尾加一行回车即用
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "OpenAI");
    await submitKey(t, page, "sk-openai-1");
    const liveSearch = page.locator('.aic-dlg input[aria-label="搜索模型"]');
    await liveSearch.waitFor();
    t.eq(await liveSearch.getAttribute("placeholder"), "搜索模型", "live 时占位为「搜索模型」");
    t.eq(await page.locator(".aic-dlg .aic-r-mono").count(), 10, "OpenAI 预设返回 10 个模型");
    await liveSearch.fill("gpt-5.5");
    await t.until(async () => (await page.locator(".aic-dlg .aic-r-mono").count()) === 1, "完全匹配时只显示匹配项，不额外加手填行");
    t.eq(await page.locator(".aic-dlg .aic-r-mono .nm").innerText(), "gpt-5.5", "筛出来的是匹配的那条");
    await liveSearch.fill("gpt-5-custom");
    await t.until(async () => (await page.locator(".aic-dlg .aic-r-mono .nm").last().innerText()) === "使用 gpt-5-custom", "不完全匹配时末尾应加「使用 <输入的字>」行");
    await liveSearch.press("Enter");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    t.eq((await aiState(t)).profiles[0].model, "gpt-5-custom", "live 列表里回车手填的模型名应存上");

    // 2. source=preset（列表少于 8 个也显示搜索框，占位「搜索或填写模型名」）：点「使用 <输入的字>」即用
    await t.state({ ai: { reset: true, modelsMode: "preset" } });
    await page.reload();
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-ds-preset");
    const presetSearch = page.locator('.aic-dlg input[aria-label="搜索或填写模型名"]');
    await presetSearch.waitFor();
    t.eq(await presetSearch.getAttribute("placeholder"), "搜索或填写模型名", "preset 时占位为「搜索或填写模型名」");
    t.ok((await page.locator(".aic-dlg .aic-note").innerText()).includes("建议"), "preset 时应显示后端提示");
    await presetSearch.fill("deepseek-custom-r2");
    const useRow = page.locator('.aic-dlg .aic-r-mono:has-text("使用 deepseek-custom-r2")');
    await useRow.waitFor();
    await useRow.click();
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    t.eq((await aiState(t)).profiles[0].model, "deepseek-custom-r2", "preset 列表里点「使用 <输入的字>」应存上");

    // 3. 只打了半个名字就回车：选筛出来的第一个，不把半个名字当模型存下
    await page.click(".sap-more");
    await page.click('.k-menu .k-menu-it:has-text("更换模型")');
    await presetSearch.waitFor();
    await presetSearch.fill("seek-fl");
    await presetSearch.press("Enter");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    t.eq((await aiState(t)).profiles[0].model, "deepseek-flash", "半个名字回车应选列表里对得上的第一个");
  },

  "连接弹窗：请求期间锁住内容区与返回键，连点自定义模型只存一次，不填 Key 也可新建": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "自定义接口");
    // 自定义接口新建允许不填 Key，占位「选填」
    t.eq(await page.getAttribute('.aic-dlg input[aria-label="API Key"]', "placeholder"), "选填", "自定义接口新建 Key 占位应为「选填」");
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://local-relay.example.com/v1");

    // 取模型期间内容区设为 inert、返回键禁用、关闭键照常可用；结束后恢复并还原焦点
    let releaseModels = null;
    await page.route("**/api/ai/models", async route => {
      await new Promise(r => { releaseModels = r; });
      return route.continue();
    });
    await page.click(".aic-go");
    await t.until(() => !!releaseModels, "留空 Key 的自定义接口应直接发取模型请求");
    const duringBusy = await page.evaluate(() => ({
      inert: !!document.querySelector(".aic-dlg .k-dlg-extra")?.inert,
      backDis: !!document.querySelector(".aic-dlg .aic-back")?.disabled,
      closeDis: !!document.querySelector('.aic-dlg .k-dlg-head-act button[aria-label="关闭"]')?.disabled,
    }));
    t.eq(duringBusy, { inert: true, backDis: true, closeDis: false }, "取模型期间应锁住内容区与返回键，关闭键照常可用");
    releaseModels();
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await page.unroute("**/api/ai/models");
    await t.until(() => page.evaluate(() => {
      const extra = document.querySelector(".aic-dlg .k-dlg-extra");
      return !!extra && !extra.inert && extra.contains(document.activeElement);
    }), "请求结束后应解除 inert 并把焦点放回内容区");

    // 从选模型返回填 Key，再返回应能回到选服务商
    await page.click(".aic-dlg .aic-back");
    await page.waitForSelector('.aic-dlg input[aria-label="接口地址"]');
    await page.click(".aic-dlg .aic-back");
    await page.waitForSelector('.aic-dlg .aic-r:has-text("自定义接口")');

    // 重新进入自定义接口并连点模型行：防重，只存一次，不建出两份
    await page.click('.aic-dlg .aic-r:has-text("自定义接口")');
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://local-relay.example.com/v1");
    await page.click(".aic-go");
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    let releasePut = null;
    let putCount = 0;
    await page.route("**/api/ai/profiles", async route => {
      if (route.request().method() !== "PUT") return route.continue();
      putCount++;
      await new Promise(r => { releasePut = r; });
      return route.continue();
    });
    await page.click('.aic-dlg .aic-r-mono:has-text("my-model")');
    await t.until(() => !!releasePut, "第一次点击模型应发出 PUT");
    await page.evaluate(() => { document.querySelector(".aic-dlg .aic-r-mono")?.click(); });
    releasePut();
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    await page.unroute("**/api/ai/profiles");
    t.eq(putCount, 1, "连点模型只应发出一次 PUT");
    const st1 = await aiState(t);
    t.eq(st1.profiles.length, 1, "自定义接口不该多建一份");
    t.eq(st1.profiles[0].key, "", "自定义接口可无 Key 保存");

    // 改已有的自定义接口且原来有 Key（keySet 或 keyBroken），换网站留空仍应拦下
    for (const flag of [{ key: "sk-has-1", keyBroken: false }, { key: "sk-broken-1", keyBroken: true }]) {
      await t.state({ ai: { reset: true, profiles: [{ id: "c1", preset: "custom", protocol: "openai", baseUrl: "https://a.example.com/v1", model: "my-model", ...flag }], active: "c1" } });
      await page.reload();
      await page.waitForSelector('.sap-row[data-id="c1"]');
      await page.click('.sap-row[data-id="c1"] .sap-more');
      await page.click('.k-menu .k-menu-it:has-text("更换 API Key")');
      await page.waitForSelector('.aic-dlg input[aria-label="接口地址"]');
      await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://b.example.com/v1");
      await page.click(".aic-go");
      await t.until(() => page.evaluate(() => {
        const f = document.querySelector('.aic-dlg input[aria-label="API Key"]')?.closest(".k-field");
        return !!f && f.classList.contains("is-bad") && (f.textContent || "").includes("接口地址已更换");
      }), `自定义接口换网站且原来有 Key（keyBroken=${flag.keyBroken}）时留空应拦下`);
      await page.keyboard.press("Escape");
      await page.waitForSelector(".aic-dlg", { state: "detached" });
    }
  },

  "连接弹窗：点选模型后那一行写着正在测试，返回键能取消，再试还是同一份": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await page.route("**/api/ai/models", route => route.fulfill({
      json: { ok: true, data: { models: Array.from({ length: 30 }, (_, i) => ({ id: "relay-" + (i + 1) })), source: "live" } },
    }));
    const row = id => page.locator(".aic-dlg .aic-r-mono", { has: page.getByText(id, { exact: true }) });
    const look = () => page.evaluate(() => {
      const rows = [...document.querySelectorAll(".aic-dlg .aic-r-mono")];
      const names = list => list.map(r => r.querySelector(".nm").textContent);
      return {
        testing: names(rows.filter(r => r.textContent.includes("正在测试"))),
        on: names(rows.filter(r => r.classList.contains("on"))),
        spin: rows.filter(r => r.querySelector(".k-spin")).length,
        back: !document.querySelector(".aic-dlg .aic-back").disabled,
        close: !document.querySelector('.aic-dlg .k-dlg-head-act button[aria-label="关闭"]').disabled,
      };
    });
    await openConnect(t, page, "自定义接口");
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://relay.example.com/v1");
    await submitKey(t, page, "sk-relay-1");

    // 保存和测试各扣一次：保存途中不能取消（还不知道新建出来的 id），测试途中可以
    let heldPut = null, heldTest = null;
    await page.route("**/api/ai/profiles", route => {
      if (heldPut || route.request().method() !== "PUT") return route.continue();
      heldPut = route;
    });
    await page.route("**/api/ai/test", route => {
      if (heldTest) return route.continue();
      heldTest = route;
    });
    // 在搜索框里打全名回车：选中的那一行也写着正在测试
    await page.fill('.aic-dlg input[aria-label="搜索模型"]', "relay-2");
    await page.keyboard.press("Enter");
    await t.until(() => !!heldPut, "应先保存");
    t.eq(await look(), { testing: ["relay-2"], on: ["relay-2"], spin: 1, back: false, close: true }, "点选以后马上写出正在测试哪一个，保存途中返回键锁着");
    await heldPut.continue();
    await t.until(() => !!heldTest, "保存以后开始测试");
    await t.until(async () => (await look()).back, "测试途中返回键可用");
    t.eq((await look()).testing, ["relay-2"], "测试途中一直写着");
    t.ok(await row("relay-2").evaluate(el => {
      const r = el.getBoundingClientRect(), box = el.closest(".k-scroll").getBoundingClientRect();
      return r.height > 0 && r.top >= box.top - 1 && r.bottom <= box.bottom + 1;
    }), "写着进度的那一行看得见");

    // 返回：取消测试，回到填 Key 那一步，不报错、不启用，填过的还在
    await cancelTest(page);
    await page.waitForSelector('.aic-dlg input[aria-label="接口地址"]');
    t.eq(await page.inputValue('.aic-dlg input[aria-label="接口地址"]'), "https://relay.example.com/v1", "地址还在");
    t.eq(await page.locator(".aic-err").count(), 0, "自己取消的不报错");
    t.eq(await page.locator(".aic-go").innerText(), "连接", "主键的字复原");
    t.ok(await page.locator(".aic-go").isEnabled(), "主键可点");
    t.eq((await aiState(t)).active, "", "取消以后不启用");

    // 再试：更新刚才那一份，不多建
    await submitKey(t, page);
    t.eq((await look()).testing, [], "重新选模型时没有残留");
    await row("relay-1").click();
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    const s = await aiState(t);
    t.eq(s.profiles.map(p => p.model), ["relay-1"], "取消以后再试不该多建一份");
    t.eq(s.active, s.profiles[0].id, "这一次通过了就启用");
  },

  "连接弹窗：测试没有通过时写明配置存没存、用没用，重试不用重选模型，途中能取消，改的还是同一份": async t => {
    t.allowStatus(500);
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    let lists = 0, puts = 0, held = null, mode = "timeout";
    await page.route("**/api/ai/models", route => {
      lists++;
      return route.fulfill({ json: { ok: true, data: { models: [{ id: "slow-model" }, { id: "fast-model" }], source: "live" } } });
    });
    await page.route("**/api/ai/profiles", route => {
      if (route.request().method() === "PUT") puts++;
      return route.continue();
    });
    await page.route("**/api/ai/test", route => {
      if (mode === "timeout") return route.fulfill({ json: { ok: true, data: { ok: false, hint: "等待响应超时", error: "context deadline exceeded" } } });
      if (mode === "hold") { held = route; return; }
      if (mode === "500") return route.fulfill({ status: 500, json: { ok: false, error: "写盘失败" } });
      return route.continue();
    });
    // 报错块里的几样：结论、存没存用没用的一行、两颗键
    const look = () => page.evaluate(() => {
      const q = s => document.querySelector(".aic-dlg " + s);
      return {
        err: q(".aic-err-tx")?.firstChild.textContent ?? null,
        st: q(".aic-err-st")?.textContent ?? null,
        acts: [...document.querySelectorAll(".aic-dlg .aic-err button")].map(b => b.textContent),
        go: q(".aic-go").textContent,
        spin: !!q(".aic-go .k-spin"),
        back: q(".aic-back") ? !q(".aic-back").disabled : null,
      };
    });
    const failed = (err, st, back) => ({ err, st, acts: ["重试", "复制报错信息"], go: "连接", spin: false, back });
    const retrying = async model => {
      held = null;
      mode = "hold";
      await page.click(".aic-err-retry");
      await t.until(() => !!held, "重试应再测一次");
      await t.until(async () => (await look()).back === true, "重试途中返回键可用");
      t.eq(await look(), { err: null, st: null, acts: [], go: `正在测试 ${model}…`, spin: true, back: true }, "重试途中收起报错，主键上写着正在测试哪一个");
    };

    // 1. 新建的一家超时：存下了，没有启用
    await openConnect(t, page, "自定义接口");
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://relay.example.com/v1");
    await submitKey(t, page, "sk-relay-1");
    await page.click('.aic-dlg .aic-r-mono:has-text("slow-model")');
    await page.waitForSelector(".aic-err");
    t.eq(await look(), failed("等待响应超时", "配置已保存，尚未启用", true), "超时以后写明存没存、用没用，给重试");
    let s = await aiState(t);
    t.eq([s.profiles.length, s.active], [1, ""], "说的和实际一致：存了一份，没有启用");

    // 表单填得不对就地标出来，不发请求
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "relay.example.com");
    await page.click(".aic-err-retry");
    t.ok((await page.locator(".aic-dlg .k-field.is-bad").innerText()).includes("http://"), "重试也先检查表单");
    t.eq(puts, 1, "没通过检查不保存");
    await page.fill('.aic-dlg input[aria-label="接口地址"]', "https://relay.example.com/v1");

    // 重试途中取消：停在填 Key 一步，不退回选服务商，填过的还在
    await retrying("slow-model");
    await cancelTest(page);
    await t.until(async () => (await look()).go === "连接", "取消以后主键的字复原");
    t.eq(await page.inputValue('.aic-dlg input[aria-label="接口地址"]'), "https://relay.example.com/v1", "取消以后停在填 Key 一步");
    t.eq((await look()).err, null, "自己取消的不报错");
    t.eq(lists, 1, "重试不重新取模型列表");

    // 测试的请求本身没有成功，也停在这里；改了 Key 再重试，带上新填的，通过以后启用
    mode = "500";
    await submitKey(t, page);
    await page.click('.aic-dlg .aic-r-mono:has-text("fast-model")');
    await page.waitForSelector(".aic-err");
    t.eq((await look()).st, "配置已保存，尚未启用", "请求出错时同样写明");
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-relay-2");
    mode = "pass";
    await page.click(".aic-err-retry");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    s = await aiState(t);
    t.eq(s.profiles.map(p => [p.model, p.key]), [["fast-model", "sk-relay-2"]], "重试几次都是同一份，改过的 Key 一起存下");
    t.eq(s.active, s.profiles[0].id, "重试通过以后启用");

    // 2. 改的是使用中的那一家：已经存下，也还在用，不能写成尚未启用
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    await page.reload();
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换 API Key")');
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    mode = "timeout";
    await submitKey(t, page, "sk-deepseek-2");
    await page.click('.aic-dlg .aic-r-mono:has-text("slow-model")');
    await page.waitForSelector(".aic-err");
    t.eq(await look(), failed("等待响应超时", "配置已保存，仍在使用中", null), "改使用中的那一家");
    t.eq((await aiState(t)).active, "a", "说的和实际一致：还在用");
    await retrying("slow-model"); // 这一步平时没有返回键，重试途中给出来用来取消
    await cancelTest(page);
    await t.until(async () => (await look()).back === null, "取消以后返回键收起");
  },

  "连接弹窗：更换模型测试失败留在选模型并改回原模型，自定义协议与高级选项不丢失": async t => {
    const CUSTOM_CLAUDE = {
      id: "c1", preset: "custom", protocol: "anthropic", auth: "api-key", echo: "on",
      baseUrl: "https://relay.example.com/anthropic", model: "claude-opus-5-5", key: "sk-ant-1",
    };
    await t.state({ ai: { reset: true, profiles: [CUSTOM_CLAUDE], active: "c1" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector('.sap-row[data-id="c1"]');
    await page.route("**/api/ai/models", route => route.fulfill({
      json: { ok: true, data: { models: [{ id: "claude-opus-5-5" }, { id: "claude-bad" }, { id: "claude-sonnet-5-5" }], source: "live" } },
    }));
    let failTest = true;
    await page.route("**/api/ai/test", route => (failTest
      ? route.fulfill({ json: { ok: true, data: { ok: false, hint: "模型不存在", error: "404 model not found" } } })
      : route.continue()));

    await page.click('.sap-row[data-id="c1"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换模型")');
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    // 选坏模型：测试失败应留在选模型一步就地报错，并把后端模型改回原来的 claude-opus-5-5
    await page.click('.aic-dlg .aic-r-mono:has-text("claude-bad")');
    await t.until(() => page.locator(".aic-err .aic-err-tx").innerText().then(x => x.includes("模型不存在")), "应就地显示测试失败提示");
    t.eq(await page.locator('.aic-dlg input[aria-label="API Key"]').count(), 0, "更换模型失败应留在选模型一步，不跳到填 Key");
    t.eq(await page.locator(".aic-dlg .aic-r-mono").count(), 3, "模型列表仍留着可重选");
    t.eq(await page.locator(".aic-err-st, .aic-err-retry").count(), 0, "模型已经改回，不说配置已保存");
    let st = await aiState(t);
    t.eq([st.active, st.profiles[0].model], ["c1", "claude-opus-5-5"], "测试失败后模型应已改回原值，正在用的服务商不停摆");

    // 改回也失败时不再另外报错，仍显示原来的测试失败提示
    t.allowStatus(500);
    let putSeq = 0;
    await page.route("**/api/ai/profiles", route => {
      if (route.request().method() === "PUT" && ++putSeq === 2) {
        return route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "回滚写盘失败" }) });
      }
      return route.continue();
    });
    // 这两轮的提示文字相同，等原来的提示被换下，避免读到上一轮的结果。
    const previousError = await page.waitForSelector(".aic-err .aic-err-tx");
    await page.click('.aic-dlg .aic-r-mono:has-text("claude-bad")');
    await previousError.waitForElementState("hidden");
    await t.until(() => putSeq === 2, "第二次选择模型也应发出保存和回滚两次请求");
    await t.until(() => page.locator(".aic-err .aic-err-tx").innerText().then(x => x.includes("模型不存在")), "回滚失败时仍应显示测试失败提示");
    t.ok(!(await page.locator(".aic-err").innerText()).includes("回滚写盘失败"), "回滚失败不应覆盖原报错");
    t.eq(await page.locator(".k-toast.is-err").count(), 0, "回滚失败不应另弹 toast");
    await page.unroute("**/api/ai/profiles");

    // 换选能通过的模型重试：应保存成功，且 Claude 协议、鉴权、思考回传原样保留
    failTest = false;
    // 把后端先同步回当前 rev（上一步故意让回滚 500 了，后端此刻停在 claude-bad，这里点 claude-sonnet-5-5 走完）
    await page.click('.aic-dlg .aic-r-mono:has-text("claude-sonnet-5-5")');
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    st = await aiState(t);
    const p = st.profiles[0];
    t.eq([p.model, p.protocol, p.auth, p.echo], ["claude-sonnet-5-5", "anthropic", "api-key", "on"], "更换模型重试后协议、鉴权、思考回传应保持原值");
  },

  "连接弹窗：409 按最新配置重填（改已有、内置已连过、更换模型、已被移除）": async t => {
    t.allowErrors = true; // 本用例刻意触发 409

    // 1. 改已有的一家撞 409：重读后用最新配置重走填 Key（草稿含 Key 全部重置）并报错
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector('.sap-row[data-id="a"]');
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换 API Key")');
    await submitKey(t, page, "sk-stale-draft");
    // 另一窗口改了这家地址与模型
    await t.state({ ai: { profiles: [{ ...DEEPSEEK, baseUrl: "https://api.deepseek.com/v2", model: "deepseek-v4-pro" }], active: "a" } });
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    await t.until(() => page.locator(".aic-err").count().then(c => c === 1), "409 后应回到填 Key 并显示报错");
    t.eq(await page.inputValue('.aic-dlg input[aria-label="API Key"]'), "", "409 后 Key 草稿应清空");
    await page.click(".aic-adv");
    t.eq(await page.inputValue('.aic-dlg input[aria-label="接口地址"]'), "https://api.deepseek.com/v2", "409 后接口地址应重置为最新配置");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });

    // 2. 新建内置服务商时另一窗口已连过撞 409：重读后按最新配置走填 Key 并重置草稿
    await t.state({ ai: { reset: true } });
    await page.reload();
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-new-draft");
    await t.state({ ai: { profiles: [{ ...DEEPSEEK, id: "otherwin", baseUrl: "https://api.deepseek.com/v3" }], active: "otherwin" } });
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    await t.until(() => page.locator(".aic-err").count().then(c => c === 1), "内置已连过撞 409 应回到填 Key 并报错");
    t.eq(await page.inputValue('.aic-dlg input[aria-label="API Key"]'), "", "草稿 Key 应清空");
    t.eq(await page.getAttribute('.aic-dlg input[aria-label="API Key"]', "placeholder"), "已设置（留空不修改）", "应切换为已有配置占位");
    await page.click(".aic-adv");
    t.eq(await page.inputValue('.aic-dlg input[aria-label="接口地址"]'), "https://api.deepseek.com/v3", "地址应换为另一窗口已存的最新地址");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });

    // 3. 从「更换模型」进来撞 409：留在选模型一步、高亮最新模型，再点一次按新 rev 成功
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    await page.reload();
    await page.waitForSelector('.sap-row[data-id="a"]');
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换模型")');
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await t.state({ ai: { profiles: [{ ...DEEPSEEK, model: "deepseek-v4-pro" }], active: "a" } });
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    await t.until(() => page.locator(".aic-err").count().then(c => c === 1), "更换模型撞 409 应就地报错");
    t.eq(await page.locator('.aic-dlg input[aria-label="API Key"]').count(), 0, "更换模型撞 409 应留在选模型一步");
    t.eq(await page.locator(".aic-dlg .aic-r-mono.on .nm").innerText(), "deepseek-v4-pro", "应高亮最新的当前模型");
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    t.eq((await aiState(t)).profiles[0].model, "deepseek-flash", "按新 rev 重选应保存成功");

    // 4. 那一家已被移除再撞 409：回到选服务商并显示报错
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    await page.reload();
    await page.waitForSelector('.sap-row[data-id="a"]');
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换模型")');
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await t.state({ ai: { reset: true } });
    await page.route("**/api/ai/profiles", route => (route.request().method() === "PUT"
      ? route.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ ok: false, error: "AI 设置刚在别的窗口改过" }) })
      : route.continue()));
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    await t.until(() => page.locator(".aic-title-tx").innerText().then(x => x === "连接服务商"), "已被移除后应回到选服务商一步");
    t.eq(await page.locator(".aic-err").count(), 1, "回到选服务商一步应保留报错提示");
    await page.unroute("**/api/ai/profiles");
  },

  "服务商页：测试途中改配置丢掉旧结论，测完重读设置同步能力标记，离开页面关弹窗": async t => {
    // 1. 测完重读 GET /api/ai/settings：能力标记以后端返回为准，不直接往本地对象上写
    const OLLAMA = { id: "o1", preset: "ollama", protocol: "openai", baseUrl: "http://localhost:11434/v1/", model: "qwen3:8b", key: "" };
    await t.state({ ai: { reset: true, profiles: [OLLAMA], active: "o1" } });
    const page = await t.open("#/settings/ai", { host: true });
    await page.waitForSelector('.sap-row[data-id="o1"]');
    t.eq(await page.locator('.sap-row[data-id="o1"] .sap-advice').count(), 0, "未测前没有只能提供建议徽标");
    let settingsGets = 0;
    page.on("request", r => { if (r.method() === "GET" && new URL(r.url()).pathname === "/api/ai/settings") settingsGets++; });
    const beforeGets = settingsGets;
    await page.click('.sap-row[data-id="o1"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("测试连接")');
    await t.until(() => page.locator('.sap-row[data-id="o1"] .sap-advice').count().then(c => c === 1), "测完重读设置后应显示后端记下的「只能提供建议」徽标");
    t.ok(settingsGets > beforeGets, "测完应重读一次 GET /api/ai/settings");

    // 1b. 若后端设置里仍无能力标记，前端不应自行往本地对象上写
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    await page.reload();
    await page.waitForSelector('.sap-row[data-id="a"]');
    await page.route("**/api/ai/test", route => route.fulfill({ json: { ok: true, data: { ok: true, toolCapability: "none", tools: "no", latencyMs: 500 } } }));
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("测试连接")');
    await t.until(() => page.locator('.sap-row[data-id="a"] .sap-ts').innerText().then(x => x.includes("只能提供建议")), "测试结论先按本次返回值显示");
    t.eq(await page.locator('.sap-row[data-id="a"] .sap-advice').count(), 0, "后端设置未记下时行上不应自行写上「只能提供建议」徽标");
    await page.unroute("**/api/ai/test");

    // 2. 测试途中更换模型（rev 和 model 变了）：迟到的旧测试结论应被丢掉
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    await page.reload();
    await page.waitForSelector('.sap-row[data-id="a"]');
    let heldTest = null;
    await page.route("**/api/ai/test", route => {
      if (!heldTest) { heldTest = route; return; }
      return route.continue();
    });
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("测试连接")');
    await t.until(() => !!heldTest, "旧测试请求应已发出");
    // 途中通过「更换模型」改成 deepseek-v4-pro（rev 和 model 变化）
    await page.click('.sap-row[data-id="a"] .sap-more');
    await page.click('.k-menu .k-menu-it:has-text("更换模型")');
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    await pickModel(t, page, "deepseek-v4-pro");
    await t.until(() => page.locator('.sap-row[data-id="a"]').innerText().then(x => x.includes("deepseek-v4-pro")), "行上已换为新模型");
    // 放行旧测试返回报错：结论应被丢掉，行上不显示旧报错
    await heldTest.fulfill({ json: { ok: true, data: { ok: false, hint: "旧模型的测试报错", error: "old error" } } });
    await page.waitForTimeout(250);
    t.ok(!(await page.locator('.sap-row[data-id="a"]').innerText()).includes("旧模型的测试报错"), "配置已变时旧测试结论应丢掉");
    await page.unroute("**/api/ai/test");

    // 3. 离开页面时自动关掉打开着的连接弹窗
    await page.click(".sap-add");
    await page.waitForSelector(".aic-dlg");
    await page.evaluate(() => { location.hash = "#/settings/ai/usage"; });
    await page.waitForSelector(".sau-q");
    await t.until(() => page.locator(".aic-dlg").count().then(c => c === 0), "离开服务商页时连接弹窗应自动关闭");
  },

  "工具页：停留页面每 5 秒刷新最近调用，切换开关不被旧轮询盖掉，空状态跟着开关变": async t => {
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" }, mcp: { reset: true, enabled: false } });
    const page = await t.open("#/settings/ai/tools");
    await page.route("**/api/ops/log*", route => route.fulfill({ json: { ok: true, data: [] } }));
    await page.reload();
    await page.waitForSelector(".sat-m");

    // 1. 空状态「未开启 / 尚无外部 AI 工具连接」跟着开关变
    await t.until(() => page.locator(".sat-logwrap .sat-em").innerText().then(x => x.trim() === "未开启"), "MCP 关闭时日志空状态应写「未开启」");
    await page.click('.sat-sw [role="switch"]');
    await t.until(() => page.locator(".sat-logwrap .sat-em").innerText().then(x => x.trim() === "尚无外部 AI 工具连接"), "开启 MCP 后空状态应变为「尚无外部 AI 工具连接」");
    await page.waitForSelector('.sat-tr[data-tool="claude"]');
    t.eq(await page.locator('.sat-tr[data-tool="claude"] .sat-st').innerText(), "", "初始无最近调用");

    // 2. 停留在页面时，5 秒那一轮一起取 GET /api/mcp 并更新最近调用
    const twoMinAgo = new Date(Date.now() - 120 * 1000).toISOString();
    await t.state({ mcp: { clients: [{ name: "Claude Desktop", transport: "stdio", calls: 2, last: twoMinAgo }] } });
    await t.until(
      () => page.locator('.sat-tr[data-tool="claude"] .sat-st').innerText().then(x => x.includes("2 分钟前")),
      "停留页面 5 秒后应自动刷新最近调用",
      8000,
    );

    // 3. 开关切换途中，较早发出的旧 GET /api/mcp 回来不盖掉新开关状态
    let heldMcpGet = null;
    await page.route("**/api/mcp", route => {
      if (route.request().method() === "GET" && !heldMcpGet) { heldMcpGet = route; return; }
      return route.continue();
    });
    await t.until(() => !!heldMcpGet, "应等到下一轮轮询发出 GET /api/mcp", 7000);
    // 轮询在途时把开关关掉
    await page.click('.sat-sw [role="switch"]');
    await t.until(() => page.locator('.sat-sw [role="switch"]').getAttribute("aria-checked").then(x => x === "false"), "开关已关掉");
    await t.until(() => page.locator(".sat-logwrap .sat-em").innerText().then(x => x.trim() === "未开启"), "关掉后空状态变回「未开启」");
    // 旧轮询这时带着 enabled: true 回来：不应把开关改回开启
    await heldMcpGet.fulfill({ json: { ok: true, data: { enabled: true, local: true, url: "http://127.0.0.1:27333/mcp", clients: [] } } });
    await page.waitForTimeout(250);
    t.eq(await page.locator('.sat-sw [role="switch"]').getAttribute("aria-checked"), "false", "旧轮询结果不应盖掉刚切换的开关状态");
    await page.unroute("**/api/mcp");
  },

  // 旧 app-moved「局域网打开时只能看」迁移：三页都只能看，键灰掉、点了说明原因，不发写请求
  "局域网打开时三页都只能看：键灰掉点了说明原因，全程不发写请求": async t => {
    const now = new Date().toISOString();
    await t.state({
      local: false,
      ai: { local: false, profiles: [DEEPSEEK, QWEN], active: "a" },
      mcp: { reset: true, enabled: true, clients: [{ name: "Claude Desktop", transport: "stdio", protocol: "2025-06-18", first: now, last: now, calls: 3 }] },
    });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    const writes = [];
    page.on("request", r => { if (r.method() !== "GET") writes.push(r.method() + " " + new URL(r.url()).pathname); });

    // 服务商页：连接、使用、⋯ 都拦下
    t.eq(await page.locator(".sap-add").getAttribute("aria-disabled"), "true", "连接服务商应被拦下");
    t.eq(await page.locator('.sap-row[data-id="b"] .sap-use').getAttribute("aria-disabled"), "true", "使用应被拦下");
    t.eq(await page.locator('.sap-row[data-id="a"] .sap-more').getAttribute("aria-disabled"), "true", "更多应被拦下");
    await page.click(".sap-add", { force: true });
    await page.waitForTimeout(150);
    t.eq(await page.locator(".aic-dlg").count(), 0, "点被拦下的键不应弹连接弹窗");

    // 工具页：开关禁用、重置令牌拦下，连过的工具照常只读显示
    await page.click('.st-sub[data-sub="tools"]');
    await page.waitForSelector(".sat-tr");
    t.eq(await page.locator(".sat-m [role=\"switch\"]").getAttribute("aria-disabled"), "true", "MCP 开关应禁用");
    t.eq(await page.locator(".sat-kv button:has-text(\"重置令牌\")").getAttribute("aria-disabled"), "true", "重置令牌应被拦下");
    t.ok((await page.locator(".sat-tools").innerText()).includes("Claude Desktop"), "连过的 AI 工具照常只读显示");

    // 用量页：上限点不了、单价键拦下、读取文件分段禁用
    await page.click('.st-sub[data-sub="usage"]');
    await page.waitForSelector(".sau-q .sau-lim");
    await page.click(".sau-q .sau-lim");
    await page.waitForTimeout(150);
    t.eq(await page.locator(".sau-lim-input").count(), 0, "局域网上限点不了编辑");
    t.eq(await page.locator('button[aria-label="单价"]').getAttribute("aria-disabled"), "true", "单价键应被拦下");
    t.eq(await page.locator(".sau-rd .k-seg").getAttribute("aria-disabled"), "true", "读取文件分段应禁用");
    t.ok((await page.locator(".sau-rd .k-seg").getAttribute("data-tip") || "").includes("仅本机可改"), "读取文件分段灰掉原因应写在 data-tip 上");

    await page.waitForTimeout(300);
    t.eq(writes, [], "局域网打开三页、全程不该发任何写请求：" + writes.join(", "));
  },

  // 基准窗口验收（MASTER 第 4.1 节、交付清单第 1 条）：1280×800 下不出横向滚动条，页面本身不滚
  "1280×800 下三个子页与连接弹窗不出横向滚动条、页面本身不滚": async t => {
    await t.state({
      ai: { profiles: [DEEPSEEK, QWEN], active: "a", quota: { assistant: 120000 }, prices: [{ model: "deepseek-flash", currency: "CNY", input: 1.5, output: 3 }] },
      mcp: { reset: true, enabled: true, clients: [{ name: "Claude Desktop", transport: "stdio", calls: 5, last: new Date().toISOString() }], propose: { op: "instance.props.set", title: "修改 server.properties", actor: "Claude Desktop" } },
    });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    const check = async what => {
      const r = await page.evaluate(() => ({
        docWide: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        pgScroll: (() => { const pg = document.querySelector(".pg"); return pg ? pg.scrollHeight - pg.clientHeight : -1; })(),
        bodyScroll: document.scrollingElement.scrollHeight - window.innerHeight,
      }));
      t.ok(r.docWide <= 1, `${what}不应出横向滚动条：${JSON.stringify(r)}`);
      t.ok(r.pgScroll <= 1 && r.bodyScroll <= 1, `${what}页面本身不应滚动：${JSON.stringify(r)}`);
    };
    await check("服务商页");
    await page.click('.st-sub[data-sub="tools"]');
    await page.waitForSelector(".sat-tr");
    await check("工具页");
    await page.click('.st-sub[data-sub="usage"]');
    await page.waitForSelector(".sau-q");
    await check("用量页");
    await page.click('.st-sub[data-sub=""]');
    await page.waitForSelector(".sap-row");
    await page.click(".sap-add");
    await page.waitForSelector(".aic-dlg .aic-r");
    const d = await page.evaluate(() => {
      const dlg = document.querySelector(".aic-dlg");
      return { wide: dlg.scrollWidth - dlg.clientWidth, docWide: document.documentElement.scrollWidth - document.documentElement.clientWidth };
    });
    t.ok(d.wide <= 1 && d.docWide <= 1, "连接弹窗不出横向滚动条：" + JSON.stringify(d));
    await page.keyboard.press("Escape");
  },

  "检查更新：没回来时键上的和「正在检查…」前的两个图标都在转、键点不了；回来得快也看得出查过": async t => {
    let hits = 0;
    const hold = t.hold();
    const page = await t.open("#/settings/about", {
      host: true,
      setup: ctx => ctx.route("**/api/update/check", async r => { hits++; await hold.wait; await r.continue(); }),
    });
    const btn = '[data-sab="check"]', word = () => page.textContent(".sab-s");
    await page.click(btn);
    await page.waitForSelector(`${btn}[aria-busy]`);
    await t.until(async () => (await word()).includes("正在检查…"), "写着正在检查");
    for (const when of ["刚换上", "过了 0.6 秒，请求还没回来"]) {
      t.ok(await t.turned(page, `${btn} .ico`) > 10, `${when}：键上的图标在转`);
      t.ok(await t.turned(page, ".sab-s .ico") > 10, `${when}：字前面的图标在转`);
      if (when === "刚换上") await page.waitForTimeout(500);
    }
    await page.click(btn, { force: true });
    t.eq([hits, await page.$eval(btn, e => e.disabled)], [1, true], "查着的时候点不了");
    hold.open();
    await page.waitForSelector(`${btn}:not([aria-busy])`);
    await t.until(async () => (await word()).includes("已是最新"), "说已是最新");
    t.eq(await t.turned(page, `${btn} .ico`), 0, "停下了");

    // 马上回来：「正在检查…」和转着的图标至少露面 0.6 秒
    const took = await page.evaluate(b => new Promise(done => {
      const t0 = performance.now();
      let seen = false;
      document.querySelector(b).click();
      const look = () => {
        const past = performance.now() - t0;
        if (document.querySelector(b)?.hasAttribute("aria-busy")) seen = true;
        else if (seen || past > 3000) return done(seen ? Math.round(past) : 0);
        requestAnimationFrame(look);
      };
      look();
    }), btn);
    t.ok(took >= 580 && took < 1500, `回来得快也转满 0.6 秒：${took} 毫秒`);
    t.eq(hits, 2, "查了两次");
  },

  "关于与其他：程序信息晚到时，刚显示的 Webhook 校验错误还在，改了输入才收起": async t => {
    const page = await t.open("#/settings/about", { host: true });
    await page.waitForSelector(".sab");
    const bad = () => page.evaluate(() => document.querySelector(".sab-in").classList.contains("is-bad") && !!document.querySelector(".sab-ie").textContent);

    // 切换渠道会刷新程序信息：扣住这一次，先让校验错误显示出来
    let release;
    const held = new Promise(r => { release = r; });
    await page.route("**/api/app", async route => { await held; await route.continue(); });
    await page.click('.sab-grp[aria-label="版本与更新"] .k-seg [data-value="latest"]');
    await page.fill(".sab-in input", "ftp://bad-hook");
    await page.click('[data-sab="hook"]', { force: true });
    await t.until(bad, "无效地址应就地标红");

    const done = page.waitForResponse("**/api/app");
    release();
    await done;
    await page.waitForTimeout(100);
    t.ok(await bad(), "程序信息回来以后错误应还在");
    t.eq(await page.inputValue(".sab-in input"), "ftp://bad-hook", "填的内容不变");

    await page.fill(".sab-in input", "https://example.com/hook");
    t.ok(!(await bad()), "改了输入以后错误收起");
  },

  "关于与其他：无更新仓库框、两步更新与停服确认、渠道切换、自启失败回弹、Webhook 校验/局域网遮罩/离开前拦、退出遮罩（B5-07/15/16）": async t => {
    await t.state({
      version: "3.2.9",
      releases: [{ tag: "v3.2.9" }, { tag: "v3.3.0", notes: "全新界面" }],
      startupUpdate: null,
      webhookUrl: "",
      local: true,
      stage5: { updateStatus: { phase: "idle" }, updateInstant: false, autoStartFail: true, shutdownCalled: false },
    });
    const page = await t.open("#/settings/about", { host: true, theme: "dark" });
    await page.waitForSelector(".sab");

    // 1. B5-07 不含更新仓库输入框
    const text = await page.textContent(".sab");
    t.ok(!text.includes("更新仓库"), "关于与其他页不应包含更新仓库输入框");

    // 2. B5-15 / B5-16 两步更新：检查更新 -> 发现新版本 + 下载更新 -> 下载中进度 -> 就绪 -> 重启并更新（先弹停服确认 -> 更新中整页状态）
    await page.click('[data-sab="check"]');
    await t.until(() => page.evaluate(() => !!document.querySelector('[data-sab="dl"]') && document.querySelector(".sab-s")?.textContent.includes("v3.3.0")), "检查更新应发现 v3.3.0 并给出下载更新按钮");
    t.eq(await page.evaluate(() => document.querySelector(".st-nav-dot")?.hidden), false, "查到新版本后左侧关于导航应显示小红点");

    await page.click('[data-sab="dl"]');
    await t.until(() => page.evaluate(() => !!document.querySelector('[data-sab="restart"]') && document.querySelector(".sab-s")?.textContent.includes("已下载")), "下载完成后应进入待重启就绪态并展示「重启并更新」");

    // 3. 开机自启写入失败：回弹开关并展示行尾「开启失败」
    t.allowStatus(500);
    await page.click('[data-sab-sw="autoStart"] [role="switch"]');
    await t.until(() => page.evaluate(() => {
      const row = document.querySelector('[data-sab-sw="autoStart"]');
      return !!row?.classList.contains("is-bad")
        && row?.querySelector(".sab-sm")?.textContent.includes("开启失败")
        && row?.querySelector('[role="switch"]')?.getAttribute("aria-checked") === "false";
    }), "开机自启写入失败时开关应回弹并显示「开启失败」");

    // 4. 更新渠道切换
    await page.click('.sab-grp[aria-label="版本与更新"] .k-seg [data-value="latest"]');
    await t.until(async () => (await t.state()).config.updateChannel === "latest", "切换更新渠道应即时写入 latest");

    // 5. Webhook：无效地址就地拦下；合规地址保存；未保存修改切页触发离开前拦
    await page.fill(".sab-in input", "ftp://bad-hook");
    await page.click('[data-sab="hook"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector(".sab-in")?.classList.contains("is-bad") && document.querySelector(".sab-ie")?.textContent.includes("http(s)://")), "非法 Webhook 地址应就地标红报错");

    await page.fill(".sab-in input", "https://example.com/hook");
    await page.click('[data-sab="hook"]');
    await page.waitForSelector(".sab-in:not(.is-dirty)");
    await t.until(async () => (await t.state()).config.webhookUrl === "https://example.com/hook", "保存合法 Webhook 应写入配置");

    await page.fill(".sab-in input", "https://example.com/unsaved");
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="discard"]');
    await page.waitForSelector(".sa");

    // 6. 局域网打开时 Webhook 显示遮罩 ***，点保存未改完整地址被拦下
    await t.state({ local: false });
    await page.click('.st-nav-item[data-sec="about"]');
    await page.waitForSelector(".sab");
    await page.reload();
    await page.waitForSelector(".sab");
    await t.until(() => page.evaluate(() => document.querySelector(".sab-in input")?.value === "https://example.com/***"), "局域网打开时 Webhook 应展示遮罩前缀");
    await page.fill(".sab-in input", "https://example.com/***-edit");
    await page.click('[data-sab="hook"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector(".sab-ie")?.textContent.includes("完整地址")), "局域网带着 *** 修改应被拦下");
    await page.fill(".sab-in input", "https://example.com/***");

    // 7. 重启并更新（有运行中服务器时先弹停服确认 -> POST /api/update/apply { stopRunning: true } -> 整页更新中状态）
    await t.state({
      local: true,
      stage5: { updateStatus: { phase: "ready", tag: "v3.3.0", done: 12582912, total: 12582912, source: "site" } },
    });
    await page.reload();
    await page.waitForSelector('[data-sab="restart"]');
    await page.click('[data-sab="restart"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    t.ok((await page.textContent(".k-mask:not(.is-leave) .k-dlg-body")).includes("生存服 · 朋友"), "停服确认框应列出正在运行的服务器");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => !!document.querySelector(".k-page-state") && document.querySelector(".k-page-t1")?.textContent.includes("正在更新")), "确认后应展示「正在更新」整页状态");
    // 停服确认后先盖遮罩，再发送请求，看到遮罩时仿真后端未必已经收到。
    await t.until(() => t.mock.state.lastUpdateApply?.stopRunning === true, "有运行中服务器确认更新应发送 stopRunning=true");

    // 8. 退出 MineDeck -> 确认 -> POST /api/shutdown -> 阻塞式整页退出状态
    await page.reload();
    await page.waitForSelector('[data-sab="quit"]');
    await page.click('[data-sab="quit"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => !!document.querySelector(".k-page-state.is-block") && document.querySelector(".k-page-t1")?.textContent.includes("退出")), "确认退出后应展示覆盖标题栏的阻塞退出态");
    t.eq((await t.state()).stage5.shutdownCalled, true, "确认退出应调用 POST /api/shutdown");
    t.eq(t.errors.filter(e => !e.includes("500")).length, 0, "除预期的开机自启 500 模拟错误外不应有其他控制台错误");
  },

  "关于页（Linux 无界面版）：更新后等新进程应答再重新加载，旧进程还在应答、连不上时都不动；会话失效也重新加载": async t => {
    t.allowErrors = true; // 重启那几秒的请求连不上，会话失效的回 401
    for (const how of ["新版本应答", "会话失效"]) {
      await t.state({
        platform: "linux", headless: true, base: "/var/lib/minedeck", version: "3.2.9", instances: [],
        stage5: { updateStatus: { phase: "ready", tag: "v3.3.0", done: 12582912, total: 12582912, source: "site" } },
      });
      const page = await t.open("#/settings/about", { setup: ctx => ctx.clock.install() });
      await page.waitForSelector('[data-sab="restart"]');
      let phase = "旧进程", asked = 0;
      await page.route("**/api/app", r => {
        asked++;
        if (phase === "重启中") return r.abort("connectionrefused");
        if (phase === "会话失效") return r.fulfill({ status: 401, contentType: "application/json", body: '{"ok":false,"error":"需要登录","headless":true}' });
        return r.continue();
      });
      const more = async n => {
        const from = asked;
        await t.until(async () => {
          await page.clock.fastForward(1000);
          return asked >= from + n;
        }, `${phase}时应一直在问`, 8000);
      };
      const stayed = () => page.evaluate(() => window.__stay === 1 && document.querySelector(".k-page-t1")?.textContent.trim() === "正在更新");
      await page.evaluate(() => { window.__stay = 1; });
      await page.click('[data-sab="restart"]');
      await page.waitForSelector(".k-page-state");

      await more(2);
      t.ok(await stayed(), `${how}：旧进程还在应答，不能当成已经重启好`);
      phase = "重启中";
      await more(2);
      t.ok(await stayed(), `${how}：还连不上时应继续等`);

      if (how === "新版本应答") await t.state({ version: "3.3.0", stage5: { updateStatus: { phase: "idle" } } });
      phase = how;
      await t.until(() => page.evaluate(() => window.__stay === undefined).catch(() => false), `${how}以后应重新加载页面`, 5000);
      if (how === "新版本应答") {
        await t.until(() => page.evaluate(() => document.querySelector(".sab-v")?.textContent.trim() === "v3.3.0" && !document.querySelector(".k-page-state")).catch(() => false), "重新加载后应显示新版本，遮罩不在了", 5000);
      }
    }
  },

  "关于页（Linux 无界面版）：停服还没做完就按后退离开了这一页，遮罩还在，重启好了照样重新加载": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux", headless: true, base: "/var/lib/minedeck", version: "3.2.9",
      stage5: { updateStatus: { phase: "ready", tag: "v3.3.0", done: 12582912, total: 12582912, source: "site" } },
    });
    const page = await t.open("#/settings/appearance");
    await page.click('.st-nav-item[data-sec="about"]');
    await page.waitForSelector('[data-sab="restart"]');
    let finish = null;
    await page.route("**/api/update/apply", async r => { await new Promise(done => { finish = done; }); return r.continue(); });
    await page.evaluate(() => { window.__stay = 1; });
    await page.click('[data-sab="restart"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector(".k-page-state");
    await t.until(() => !!finish, "应已发出更新请求");

    await page.evaluate(() => history.back());
    await page.waitForSelector(".sa", { state: "attached" });
    await page.waitForTimeout(300);
    t.eq(await page.evaluate(() => document.querySelector(".k-page-t1")?.textContent.trim()), "正在更新", "离开关于页后遮罩应还在");
    finish();
    await t.until(async () => !!(await t.state()).lastUpdateApply, "更新请求应照常做完");
    await t.state({ version: "3.3.0" });
    await t.until(() => page.evaluate(() => window.__stay === undefined).catch(() => false), "重启好以后应重新加载页面", 6000);
  },

  "关于页（Linux 无界面版）：更新后一直等不到新进程，撤掉遮罩并报错，可以重试": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux", headless: true, base: "/var/lib/minedeck", version: "3.2.9", instances: [],
      stage5: { updateStatus: { phase: "ready", tag: "v3.3.0", done: 12582912, total: 12582912, source: "site" } },
    });
    const page = await t.open("#/settings/about", { setup: ctx => ctx.clock.install() });
    await t.until(async () => { await page.clock.runFor(200); return (await page.locator('[data-sab="restart"]').count()) === 1; }, "应出现重启并更新");
    await page.route("**/api/app", r => r.abort("connectionrefused"));
    await page.evaluate(() => { window.__stay = 1; });
    await page.click('[data-sab="restart"]');
    await t.until(async () => { await page.clock.runFor(200); return (await page.locator(".k-page-state").count()) === 1; }, "应盖上正在更新");
    await page.clock.runFor(60000);
    t.eq(await page.locator(".k-page-state").count(), 1, "停服最多要 90 秒，一分钟时还应继续等");
    await t.until(async () => { await page.clock.runFor(5000); return (await page.locator(".k-page-state").count()) === 0; }, "等不到时应撤掉遮罩", 15000);
    await t.until(async () => { await page.clock.runFor(200); return (await page.locator("body").innerText()).includes("应用更新失败：连不上 MineDeck"); }, "应报应用更新失败");
    t.eq(await page.evaluate(() => window.__stay), 1, "等不到时不应重新加载");
    t.eq(await page.getAttribute('[data-sab="restart"]', "aria-busy"), null, "重启并更新应能再点");
  },

  "关于页（Windows）：更新后窗口跟着程序一起重开，页面不等、不问、也不重新加载": async t => {
    for (const host of [true, false]) {
      await t.state({
        version: "3.2.9", instances: [],
        stage5: { updateStatus: { phase: "ready", tag: "v3.3.0", done: 12582912, total: 12582912, source: "site" } },
      });
      const page = await t.open("#/settings/about", { host, setup: ctx => ctx.clock.install() });
      await page.waitForSelector('[data-sab="restart"]');
      await page.evaluate(() => { window.__stay = 1; });
      await page.click('[data-sab="restart"]');
      await page.waitForSelector(".k-page-state");
      await t.state({ version: "3.3.0" });
      let asked = 0;
      page.on("request", r => { if (new URL(r.url()).pathname === "/api/app") asked++; });
      await page.clock.runFor(3200);
      t.eq(asked, 0, `${host ? "窗口版" : "浏览器打开的"}：更新后不应去问程序信息`);
      t.eq(await page.evaluate(() => [window.__stay, document.querySelector(".k-page-t1")?.textContent.trim()]), [1, "正在更新"], `${host ? "窗口版" : "浏览器打开的"}：应照旧停在正在更新`);
    }
  },

  "复审整改（关于页）：默认两开关关闭、无版本号显示「—」、字体许可带 ©、下载失败用 errHint、重启更新防连点且确认即盖「正在更新」": async t => {
    await t.state({
      version: "",
      stage5: {
        updateStatus: {
          phase: "error",
          error: "Get https://dl.minedeck.cn/v3.3.0.exe: context deadline exceeded (Client.Timeout exceeded while awaiting headers)",
          errHint: "下载超时，请检查网络后重试",
        },
      },
    });
    const page = await t.open("#/settings/about", { host: true, theme: "dark" });
    await page.waitForSelector(".sab");

    // 1) 未下发 checkUpdateOnStart / minimizeToTray 时两开关均为关；无版本号显示「—」；字体许可带 ©；错误块用 errHint
    await t.until(() => page.evaluate(() => document.querySelector(".sab-s")?.textContent.includes("下载超时")), "版本块应展示后端 errHint 而非长原文");
    const snap = await page.evaluate(() => ({
      ver: document.querySelector(".sab-v")?.textContent.trim(),
      silent: document.querySelector('[data-sab-sw="checkUpdateOnStart"] [role="switch"]')?.getAttribute("aria-checked"),
      tray: document.querySelector('[data-sab-sw="minimizeToTray"] [role="switch"]')?.getAttribute("aria-checked"),
      errText: document.querySelector(".sab-s")?.textContent.trim(),
      aboutText: document.querySelector(".sab-ab")?.textContent || "",
    }));
    t.eq(snap.ver, "—", "拿不到版本号时应显示「—」");
    t.eq([snap.silent, snap.tray], ["false", "false"], "两项配置未下发时两个开关都应默认关闭");
    t.ok(!snap.errText.includes("Client.Timeout"), "版本块不应铺满后端英文原文：" + snap.errText);
    t.ok(snap.aboutText.includes("© The Geist Project Authors") && snap.aboutText.includes("© Adobe"), "字体许可应保留两个 ©");

    // 2) 重启并更新防连点 + 有运行服确认后立即盖上「正在更新」
    await t.state({
      version: "3.2.9",
      stage5: { updateStatus: { phase: "ready", tag: "v3.3.0", done: 12582912, total: 12582912, source: "site" } },
    });
    await page.reload();
    await page.waitForSelector('[data-sab="restart"]');

    let instCalls = 0, firstInstances;
    await page.route("**/api/instances", r => {
      instCalls++;
      if (instCalls === 1) { firstInstances = r; return; }
      return r.continue();
    });
    let applyCalls = 0, firstApply;
    await page.route("**/api/update/apply", r => {
      applyCalls++;
      if (applyCalls === 1) { firstApply = r; return; }
      return r.continue();
    });

    await page.click('[data-sab="restart"]');
    // 点下即置忙，在停服确认框弹出前连点第二下应被忽略
    t.eq(await page.getAttribute('[data-sab="restart"]', "aria-busy"), "true", "点下重启并更新后按钮应立即置忙");
    await t.until(() => !!firstInstances, "应先请求服务器列表");
    await page.click('[data-sab="restart"]', { force: true });
    await firstInstances.continue();
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    // 在 /api/update/apply 尚未返回前，页面上应已立即盖上「正在更新」
    await t.until(() => !!firstApply, "应已发出 /api/update/apply 请求");
    t.eq(await page.locator(".k-page-t1").allTextContents(), ["正在更新"], "确认后未等 apply 返回就应立即盖上「正在更新」");
    await Promise.all([page.waitForResponse("**/api/update/apply"), firstApply.continue()]);
    t.eq(instCalls, 1, "连点两下只应触发 1 次重启更新流程");
    t.eq(applyCalls, 1, "重启并更新防连点：只应发送 1 次 apply 请求");
  },
};
