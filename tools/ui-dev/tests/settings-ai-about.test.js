// 设置 → AI 三个子页与连接弹窗（2026-12-22 第二稿），与 关于与其他（B5-07、B5-15、B5-16）。
// AI 部分按 docs/计划/2026-12-22-AI设置和助手-施工计划.md 的接口约定写：多家服务商、连接三步弹窗、
// 外部 AI 工具、用量与权限。旧单页用例的去向见本文件各用例开头的注释。
"use strict";

const DEEPSEEK = { id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-deepseek-1" };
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

// 仿真后端里现在的 AI 状态（含 Key，只在用例里看）
async function aiState(t) {
  const r = await fetch(t.url("/__mock/state"), { method: "POST", body: "{}" });
  return (await r.json()).data.ai;
}

module.exports = {
  // 旧「连接测试区分连续调用、第二轮失败和只提供建议」迁移：能力现在看连接弹窗的模型行与列表行的测试结论
  "连接弹窗的模型行与列表行的测试结论区分三种工具能力": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");

    // 列表行：行菜单里「测试连接」，结论按 toolCapability 分三种说
    const results = [
      { ok: true, toolCapability: "multi", tools: "yes", latencyMs: 820 },
      { ok: true, toolCapability: "single", tools: "yes", latencyMs: 820 },
      { ok: true, toolCapability: "none", tools: "no", latencyMs: 820 },
    ];
    await page.route("**/api/ai/test", route => route.fulfill({ json: { ok: true, data: results.shift() } }));
    for (const expected of ["支持连续调用工具", "第二轮失败", "只能提供建议"]) {
      await page.click('.sap-row[data-id="a"] .sap-more');
      await page.click('.k-menu .k-menu-it:has-text("测试连接")');
      await t.until(async () => (await page.locator('.sap-row[data-id="a"] .sap-ts').innerText()).includes(expected), `行上应显示${expected}`);
      await page.waitForTimeout(3600); // 结论停留 3.5 秒后清掉，等下一轮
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
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-v4-flash")'); // 存好了，测试在途
    await t.until(() => !!heldTest, "第一次测试已经发出");
    await page.click('.aic-dlg .k-dlg-head-act button[aria-label="关闭"]'); // busy 也能关（叉键不由 openModal 拦）
    await page.waitForSelector(".aic-dlg", { state: "detached" });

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
    await pickModel(t, page, "deepseek-v4-flash");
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
    await pickModel(t, page, "deepseek-v4-flash");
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
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-v4-flash")');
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
    await pickModel(t, page, "deepseek-v4-flash");
    await t.until(async () => (await page.locator(".sap-row").count()) === 1, "重试成功后列表有一行");
    t.eq(puts.length, 2, "一共存了两次（新建一次、更新一次）");
    t.ok(puts[0].preset === "deepseek" && !puts[0].id, "第一次是新建：" + JSON.stringify(puts[0]));
    t.ok(puts[1].id && !puts[1].preset, "第二次带 id 更新，不又建一份：" + JSON.stringify(puts[1]));
    s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.profiles.length, 1, "最终只有一家");
    t.eq(s.data.active, s.data.profiles[0].id, "重试成功后启用");
  },

  // 新增：测试没过时，原来使用中的那家不变
  "测试没过时原来使用中的那家不变，新连的那家保留在列表中但不启用": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    await page.route("**/api/ai/test", route => route.fulfill({ json: { ok: true, data: { ok: false, hint: "Key 不对或已失效", error: "401" } } }));
    await openConnect(t, page, "通义千问");
    await submitKey(t, page, "sk-qwen-bad");
    await page.click('.aic-dlg .aic-r-mono:has-text("qwen-plus")');
    await t.until(async () => (await page.locator(".aic-err").count()) === 1, "新连接测试失败就地报错");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    const s = await (await fetch(t.url("/api/ai/settings"))).json();
    t.eq(s.data.active, "a", "使用中的仍是原来那家");
    t.eq(s.data.profiles.length, 2, "新连的那家保留在列表中");
    t.eq(s.data.profiles.find(p => p.preset === "qwen").id === s.data.active, false, "新连的没有被启用");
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
    await pickModel(t, page, "deepseek-v4-flash");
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

  // 旧大用例拆出的「每日额度校验」迁移到用量页：就地改、改完即存，负数拦下
  "用量页：每日上限点数字就地改、改完即存，负数就地拦下": async t => {
    await t.state({ ai: { profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai/usage");
    await page.waitForSelector('.sau-q[data-q="assistant"] .sau-lim');
    await page.click('.sau-q[data-q="assistant"] .sau-lim');
    await page.waitForSelector(".sau-lim-input");
    await page.fill(".sau-lim-input", "-5");
    await page.press(".sau-lim-input", "Enter");
    await t.until(() => page.evaluate(() => document.querySelector(".sau-lim-input")?.classList.contains("is-bad")), "负数应就地标红且不存");
    t.eq(await page.locator(".sau-lim-input").count(), 1, "填错不退出编辑");
    await page.fill(".sau-lim-input", "12");
    await page.press(".sau-lim-input", "Enter");
    await t.until(async () => (await (await fetch(t.url("/__mock/state"), { method: "POST", body: "{}" })).json()).data.ai.quota.assistant === 120000, "12 万 token 应写成 120000");
    await t.until(async () => (await page.locator(".sau-lim-input").count()) === 0, "存完退出编辑");
    t.ok((await page.locator('.sau-q[data-q="assistant"] .sau-lim').innerText()).includes("12"), "行上显示新的上限");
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
    await page.click('.k-mask:not(.is-leave) .k-dlg button:has-text("自填单价")');
    await page.waitForSelector('.k-mask:not(.is-leave) [data-pf="in"] input');
    await page.fill('.k-mask:not(.is-leave) [data-pf="in"] input', "1.5");
    await page.fill('.k-mask:not(.is-leave) [data-pf="out"] input', "3");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => puts.length === 1 && !!puts[0].addPrices, "应发按条增加的请求");
    t.eq(puts[0].addPrices[0], { model: "deepseek-v4-flash", currency: "CNY", input: 1.5, output: 3 }, "只发添加的那条");
    await t.until(async () => (await page.locator(".sau-pr.is-cur").count()) === 1, "列表出现并标「当前」");
    await page.click(".sau-pr.is-cur .k-btn-ico");
    await t.until(() => puts.length === 2 && !!puts[1].removePrices, "删除应发按条删除的请求");
    t.eq(puts[1].removePrices, ["deepseek-v4-flash"], "只发删的那条");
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
    await page.click('.aic-dlg .aic-r-mono:has-text("qwen3-max")');
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    const ai = await aiState(t);
    t.eq(ai.active, "a", "正在用的那一家不变");
    t.eq(ai.profiles.find(x => x.id === "b").model, "qwen3-max", "模型已更换");
    await t.until(() => page.locator('.sap-row[data-id="b"]').innerText().then(x => x.includes("qwen3-max") && x.includes("使用")), "行上显示新模型");
  },

  "服务商页：测试没结束时「正在测试」一直留着；移除时发现别的窗口改过，不删并换成新的": async t => {
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a" } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-row");
    let release;
    await page.route("**/api/ai/test", async route => { await new Promise(r => { release = r; }); await route.continue(); });
    await page.click(".sap-more");
    await page.click('.k-menu .k-menu-it:has-text("测试连接")');
    await t.until(() => !!release, "应发出测试请求");
    await page.waitForTimeout(3900); // 比结论的停留时间（3.5 秒）长
    t.ok((await page.textContent(".sap-row")).includes("正在测试"), "还没测完，字不该收掉");
    release();
    await t.until(() => page.textContent(".sap-row").then(x => x.includes("连接正常")), "测完显示结论");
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

    t.allowErrors = true; // 故意打不开
    await t.state({ mcp: { openFail: true } });
    await page.click('.sat-tr[data-tool="vscode"] button:has-text("添加")');
    await page.waitForSelector(".k-toast.is-err");
    await page.waitForSelector(".k-mask:not(.is-leave) .sat-pre");
    t.ok((await page.locator(".k-mask:not(.is-leave) .sat-pre").innerText()).includes("servers"), "应改给这一家的配置");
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

  "用量页：上限填错时点别处不抢回焦点，改对了照样存": async t => {
    await t.state({ ai: { reset: true, profiles: [DEEPSEEK], active: "a", quota: { assistant: 500000 } } });
    const page = await t.open("#/settings/ai/usage");
    await page.click('.sau-q[data-q="assistant"] .sau-lim');
    await page.fill(".sau-lim-input", "abc");
    await page.click(".sau-cost");
    await t.until(() => page.locator(".sau-lim-input").evaluate(x => x.classList.contains("is-bad") && document.activeElement !== x), "标红、不抢焦点");
    await page.fill(".sau-lim-input", "80");
    await page.keyboard.press("Enter");
    await page.waitForSelector(".sau-lim-input", { state: "detached" });
    t.eq((await aiState(t)).quota.assistant, 800000, "应存上");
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
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-v4-flash")');
    await t.until(async () => (await page.locator(".aic-err").count()) === 1, "409 应就地报错");
    await t.until(() => settingsReloads > 0, "409 后应重读设置");
    await page.unroute("**/api/ai/profiles");
    await page.unroute("**/api/ai/settings");
    // 重试：回模型步再选一次
    await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-v4-flash")').catch(async () => {
      await page.click(".aic-go");
      await page.waitForSelector(".aic-dlg .aic-r-mono");
      await page.click('.aic-dlg .aic-r-mono:has-text("deepseek-v4-flash")');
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
    await pickModel(t, page, "deepseek-v4-flash");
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
    await pickModel(t, page, "deepseek-v4-flash");
    await t.until(() => puts.length === 2, "填上新 Key 后应能存");
    t.eq(puts[1].key, "sk-new-site", "换网站带上新 Key");
  },

  // 旧 app-moved 模型列表四条（乱序、改地址换服务商、清 Key 缓存、临时 Key 缓存）迁移到连接弹窗：
  // 弹窗每次点「连接」都重新拉，不拿旧结果充数；迟到的旧结果不显示
  "连接弹窗：每次点连接都重新拉模型列表，迟到的旧结果不显示": async t => {
    await t.state({ ai: { reset: true } });
    let n = 0;
    await t.open("#/settings/ai", { setup: async ctx => {
      await ctx.route("**/api/ai/models", async route => {
        const k = ++n;
        await new Promise(x => setTimeout(x, k === 1 ? 600 : 50)); // 第一次慢、第二次快
        await route.fulfill({ contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: k === 1 ? "old-model" : "new-model" }], source: "live" } }) });
      });
    } });
    const page = await t.page;
    await page.waitForSelector(".sap-empty");
    // 第一次：慢请求在途时关掉弹窗
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-x");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".aic-dlg", { state: "detached" });
    // 第二次：快请求先回来
    await openConnect(t, page, "DeepSeek");
    await submitKey(t, page, "sk-x");
    await t.until(async () => (await page.locator(".aic-dlg .aic-r-mono").count()) === 1, "第二次的结果应显示");
    t.eq(await page.locator(".aic-dlg .aic-r-mono .nm").innerText(), "new-model", "显示第二次拉到的");
    await page.waitForTimeout(700); // 第一次（旧的）这时才回来
    t.eq(await page.locator(".aic-dlg .aic-r-mono .nm").innerText(), "new-model", "迟到的旧结果不该覆盖");
    t.eq(n, 2, "每次点连接都重新拉，不拿缓存充数（请求 " + n + " 次）");
  },

  // 旧 app-moved「模型列表拉的时候在搜索框打字」迁移：模型多于 8 个时列表上面加搜索框
  "连接弹窗：模型多于 8 个时列表上面有搜索框，边打边筛": async t => {
    await t.state({ ai: { reset: true } });
    const page = await t.open("#/settings/ai");
    await page.waitForSelector(".sap-empty");
    await openConnect(t, page, "OpenAI");
    await submitKey(t, page, "sk-openai-1");
    await page.waitForSelector('.aic-dlg input[aria-label="搜索模型"]');
    t.eq(await page.locator(".aic-dlg .aic-r-mono").count(), 10, "OpenAI 预设返回 10 个模型");
    await page.fill('.aic-dlg input[aria-label="搜索模型"]', "gpt-5.5");
    await t.until(async () => (await page.locator(".aic-dlg .aic-r-mono").count()) === 1, "打字应筛到一条");
    t.eq(await page.locator(".aic-dlg .aic-r-mono .nm").innerText(), "gpt-5.5", "筛出来的是匹配的那条");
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

    await page.waitForTimeout(300);
    t.eq(writes, [], "局域网打开三页、全程不该发任何写请求：" + writes.join(", "));
  },

  // 基准窗口验收（MASTER 第 4.1 节、交付清单第 1 条）：1280×800 下不出横向滚动条，页面本身不滚
  "1280×800 下三个子页与连接弹窗不出横向滚动条、页面本身不滚": async t => {
    await t.state({
      ai: { profiles: [DEEPSEEK, QWEN], active: "a", quota: { assistant: 120000 }, prices: [{ model: "deepseek-v4-flash", currency: "CNY", input: 1.5, output: 3 }] },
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
    t.allowErrors = true;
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
    t.eq((await t.state()).lastUpdateApply?.stopRunning, true, "有运行中服务器确认更新应发送 stopRunning=true");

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

    let instCalls = 0;
    await page.route("**/api/instances", async r => {
      instCalls++;
      await new Promise(s => setTimeout(s, 250));
      return r.continue();
    });
    let applyCalls = 0;
    let resolveApply = null;
    await page.route("**/api/update/apply", async r => {
      applyCalls++;
      await new Promise(res => { resolveApply = res; });
      return r.continue();
    });

    await page.click('[data-sab="restart"]');
    // 点下即置忙，在停服确认框弹出前连点第二下应被忽略
    t.eq(await page.getAttribute('[data-sab="restart"]', "aria-busy"), "true", "点下重启并更新后按钮应立即置忙");
    await page.click('[data-sab="restart"]', { force: true });
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    // 在 /api/update/apply 尚未返回前，页面上应已立即盖上「正在更新」
    await t.until(() => page.evaluate(() => document.querySelector(".k-page-t1")?.textContent.trim() === "正在更新"), "确认后未等 apply 返回就应立即盖上「正在更新」", 400);
    await t.until(() => typeof resolveApply === "function", "应已发出 /api/update/apply 请求");
    resolveApply();
    await page.waitForTimeout(200);
    t.eq(instCalls, 1, "连点两下只应触发 1 次重启更新流程");
    t.eq(applyCalls, 1, "重启并更新防连点：只应发送 1 次 apply 请求");
  },
};
