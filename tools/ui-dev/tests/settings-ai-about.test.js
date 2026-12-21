// 设置 -> AI（可选）（B5-13、B6-05、#19）与 关于与其他（B5-07、B5-15、B5-16）。
"use strict";

module.exports = {
  "连接测试区分连续调用、第二轮失败和只提供建议": async t => {
    await t.state({ ai: { preset: "custom", protocol: "openai", baseUrl: "https://example.invalid/v1", model: "示例" } });
    const page = await t.open("#/settings/ai");
    const results = [
      { ok: true, toolCapability: "multi", tools: "yes" },
      { ok: false, toolCapability: "single", tools: "yes", hint: "请检查设置" },
      { ok: true, toolCapability: "none", tools: "no" },
    ];
    await page.route("**/api/ai/test", route => route.fulfill({ json: { ok: true, data: results.shift() } }));
    for (const expected of ["支持连续调用工具", "第二轮失败", "只能提供建议"]) {
      await page.click('[data-sai="test"]');
      await t.until(async () => (await page.locator(".sai-tr").innerText()).includes(expected), `应显示${expected}`);
    }
    await page.click('.sai-f[data-k="preset"] .k-select');
    await page.click('.k-menu .k-menu-it:has-text("DeepSeek")');
    await t.until(() => page.locator(".sai .k-sbar.is-dirty").isVisible(), "新服务商尚未保存");
    t.eq(await page.locator(".sai-tr").innerText(), "", "换服务商后不显示刚才的测试结论");
    await page.click(".sai .k-sbar-discard");
    await t.until(async () => (await page.locator(".sai-tr").innerText()).includes("只能提供建议"), "放弃修改后恢复原结论");
  },

  "测试途中换模型并保存，迟到的旧结论不能显示": async t => {
    await t.state({ ai: { preset: "custom", protocol: "openai", baseUrl: "https://example.invalid/v1", model: "原模型" } });
    const page = await t.open("#/settings/ai");
    let pending;
    await page.route("**/api/ai/test", route => { pending = route; });
    await page.click('[data-sai="test"]');
    await t.until(() => !!pending, "旧模型的测试已经发出");
    await page.fill('input[data-in="model"]', "新模型");
    await page.click(".sai .k-sbar-save");
    await t.until(() => page.locator(".sai .k-sbar:not(.is-dirty)").isVisible(), "新模型已保存");
    // 旧的那次还没回来，新配置就能测
    const old = pending;
    pending = null;
    await t.until(() => page.locator('[data-sai="test"]:not([aria-disabled="true"]):not(:disabled)').isVisible(), "旧测试没回来也能测新模型");
    await page.click('[data-sai="test"]');
    await t.until(() => !!pending, "新模型的测试已经发出");
    await old.fulfill({ json: { ok: true, data: { ok: true, toolCapability: "none" } } });
    await page.waitForTimeout(200);
    t.eq((await page.locator(".sai-tr").innerText()).trim(), "测试中…", "旧结论回来不显示，也不结束新的这次");
    await pending.fulfill({ json: { ok: true, data: { ok: true, toolCapability: "multi", tools: "yes" } } });
    await t.until(async () => (await page.locator(".sai-tr").innerText()).includes("支持连续调用工具"), "显示新模型的结论");
  },

  "Linux：AI Key 的说法写数据目录里的 secret.key，不出现 Windows（Windows 照旧说换 Windows 用户）": async t => {
    const keyTip = p => p.getAttribute('.sai-f[data-k="key"] .sai-lt', "data-tip");
    await t.state({ ai: { preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-test" } });
    let page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    await t.until(async () => (await keyTip(page)) === "加密存储于本机，更换电脑或 Windows 用户后需重新填写",
      async () => "Windows 的说法：" + await keyTip(page));

    await t.state({ platform: "linux", headless: true });
    page = await t.open("#/settings/ai");
    await page.waitForSelector(".sai");
    await t.until(async () => (await keyTip(page)) === "加密保存，换机器或 secret.key 丢失后需要重填",
      async () => "Linux 的说法：" + await keyTip(page));
    t.ok(!(await keyTip(page)).includes("Windows"), "Linux 上不出现 Windows");
  },

  "AI（可选）：服务商配置/保存/测试/停用联动底部导航、每日额度校验、自填单价弹窗、读取本机文件三档与 MCP 配置预览": async t => {
    await t.state({
      ai: { reset: true },
      mcp: { reset: true, enabled: false },
      asst: { reset: true },
      stage5: { readFiles: "ask" },
    });
    const page = await t.open("#/settings/ai", { host: true, theme: "dark" });
    await page.waitForSelector(".sai");

    // 1. 初始未配置：状态为未启用，停用与测试连接均为禁用
    await t.until(() => page.evaluate(() => document.querySelector(".sai-pill-st")?.textContent.includes("未启用")), "初始应显示未启用");
    t.eq(await page.getAttribute('[data-sai="test"]', "aria-disabled"), "true", "未配置时测试连接应禁用");

    // 2. 选择 DeepSeek 预设 + 填 Key -> 保存 -> 已启用 + 测试连接成功
    await page.click('.sai-f[data-k="preset"] .k-select');
    await page.waitForSelector('.k-menu .k-menu-it:has-text("DeepSeek")');
    await page.click('.k-menu .k-menu-it:has-text("DeepSeek")');
    await page.fill('input[data-in="key"]', "sk-deepseek-test-12345");
    await page.click(".k-sbar-save");
    await t.until(() => page.evaluate(() => document.querySelector(".sai-pill-st.is-ok")?.textContent.includes("已启用")), "保存 DeepSeek 配置后应变为已启用");

    await page.click('[data-sai="test"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sai-tok")?.textContent.includes("连接正常")), "测试连接应展示成功结果");

    // 3. B5-13 停用 AI -> 底部导航 AI 助手按钮隐藏；重新配置保存 -> 底部导航 AI 助手按钮恢复
    t.eq(await page.evaluate(() => document.querySelector('[data-dock="ai"]')?.hidden), false, "停用前底部导航 AI 按钮应可见");
    await page.click('[data-sai="off"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await t.until(() => page.evaluate(() => {
      return document.querySelector(".sai-pill-st")?.textContent.includes("未启用")
        && document.querySelector('[data-dock="ai"]')?.hidden === true;
    }), "停用 AI 后应清除服务商并立即隐藏底部导航 AI 助手入口");

    await page.click('.sai-f[data-k="preset"] .k-select');
    await page.waitForSelector('.k-menu .k-menu-it:has-text("DeepSeek")');
    await page.click('.k-menu .k-menu-it:has-text("DeepSeek")');
    await page.fill('input[data-in="key"]', "sk-deepseek-test-67890");
    await page.click(".k-sbar-save");
    await t.until(() => page.evaluate(() => {
      return !!document.querySelector(".sai-pill-st.is-ok")
        && document.querySelector('[data-dock="ai"]')?.hidden === false;
    }), "重新配置 AI 后应恢复显示底部导航 AI 助手入口");

    // 4. 每日额度：负数就地报错拦下，合规数保存写入后端（万 token -> raw tokens）
    await page.fill('input[data-in="q"][data-q="assistant"]', "-5");
    await t.until(() => page.evaluate(() => document.querySelector('.sai-f[data-q="assistant"] .sai-in')?.classList.contains("is-bad")), "负数额度应实时标红");
    await page.fill('input[data-in="q"][data-q="assistant"]', "12");
    await page.click('[data-sai="q"][data-q="assistant"]');
    await t.until(async () => (await t.state()).ai.quota.assistant === 120000, "保存 12 万 token 额度应写入 120000");

    // 5. 自填单价：打开 formDialog 添加 -> 列表出现并标「当前」 -> 点 × 删除
    await page.click('[data-sai="addprice"]');
    await page.waitForSelector('.k-mask:not(.is-leave) [data-pf="in"] input');
    await page.fill('.k-mask:not(.is-leave) [data-pf="in"] input', "1.5");
    await page.fill('.k-mask:not(.is-leave) [data-pf="out"] input', "3");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await t.until(() => page.evaluate(() => !!document.querySelector(".sai-pr.is-cur")), "添加当前模型自填单价后应展示并标记「当前」");
    await page.click(".sai-pr.is-cur .sai-px", { force: true });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".sai-pr").length === 0), "点击删除自填单价后应从列表移除");

    // 6. B6-05 读取本机其他文件：选「总是允许」先确认，确认后写入 always；切「不允许」直接写入 never
    await page.click('[data-read-files] [data-value="always"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    t.ok((await page.textContent(".k-mask:not(.is-leave) .k-dlg-body")).includes("密钥与密码"), "总是允许确认框应注明密钥与密码例外");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
    await t.until(async () => (await t.state()).stage5.readFiles === "always", "确认总是允许后应写入 readFiles=always");

    await page.click('[data-read-files] [data-value="never"]');
    await t.until(async () => (await t.state()).stage5.readFiles === "never", "切换不允许应写入 readFiles=never");

    // 7. MCP 接口：开启 -> 展开详情 -> 复制配置菜单 -> 弹出配置预览弹窗
    await page.click('.sai-sec:last-child [role="switch"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sai-mcp")?.hidden === false), "开启 MCP 后应展开接口地址与配置区");
    await page.click('[data-sai="snips"]');
    await page.waitForSelector('.k-menu .k-menu-it:has-text("Claude Desktop")');
    await page.click('.k-menu .k-menu-it:has-text("Claude Desktop")');
    await page.waitForSelector(".k-mask:not(.is-leave) .sai-pre");
    t.ok((await page.textContent(".k-mask:not(.is-leave) .sai-pre")).includes("mcpServers"), "MCP 配置预览弹窗应包含配置 JSON");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="close"]');
    await page.waitForSelector(".k-mask", { state: "detached" });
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

  "复审整改（AI 页）：自定义选 Claude 拉模型带 protocol/auth/echo、接口地址就地校验、停用/清 Key 409 重读 rev、MCP 相对时间": async t => {
    const threeMinAgo = new Date(Date.now() - 180 * 1000).toISOString();
    await t.state({
      ai: { reset: true },
      mcp: {
        reset: true,
        enabled: true,
        clients: [{ name: "Claude Desktop", transport: "stdio", protocol: "2025-06-18", calls: 5, last: threeMinAgo }],
      },
    });
    const page = await t.open("#/settings/ai", { host: true, theme: "dark" });
    await page.waitForSelector(".sai");

    // MCP 客户端时间应显示相对时间，不直接裸露 RFC3339
    await t.until(() => page.evaluate(() => document.querySelector(".sai-cm")?.textContent.includes("分钟前")), "MCP 客户端应以相对时间显示 last");
    t.ok(!(await page.textContent(".sai-cm")).includes("T"), "MCP 时间不应显示原始 RFC3339 字符串");

    // 选自定义服务商 -> 选 Claude 协议 -> 拉模型列表带上 protocol / auth / echo
    await page.click('.sai-f[data-k="preset"] .k-select');
    await page.waitForSelector('.k-menu .k-menu-it:has-text("自定义")');
    await page.click('.k-menu .k-menu-it:has-text("自定义")');
    await page.fill('input[data-in="baseUrl"]', "https://relay.example.com/anthropic");
    await page.click('.sai-f[data-k="protocol"] [data-value="anthropic"]');

    // 核对协议、鉴权、思考深度标签悬停
    const tips = await page.evaluate(() => ({
      proto: document.querySelector('.sai-f[data-k="protocol"] .sai-lt')?.dataset.tip || "",
      auth: document.querySelector('.sai-f[data-k="auth"] .sai-lt')?.dataset.tip || "",
      effort: document.querySelector('.sai-f[data-k="effort"] .sai-lt')?.dataset.tip || "",
    }));
    t.eq(tips.proto, "自定义接口使用的协议类型", "协议标签应有草图悬停");
    t.ok(tips.auth.includes("x-api-key"), "Claude 协议下鉴权悬停应说明 x-api-key：" + tips.auth);
    t.ok(tips.effort.includes("claude-opus-5-5 默认为「中」"), "思考深度悬停应含默认值说明：" + tips.effort);

    let modelsReq = null;
    await page.route("**/api/ai/models", r => {
      modelsReq = JSON.parse(r.request().postData() || "{}");
      return r.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ ok: true, data: { models: [{ id: "claude-opus-5-5" }], source: "live" } }) });
    });
    await page.click('[data-sai="models"]');
    await t.until(() => !!modelsReq, "点击模型列表应发起 POST /api/ai/models");
    t.eq(modelsReq.protocol, "anthropic", "自定义选 Claude 协议拉模型列表应带 protocol=anthropic");
    t.eq(modelsReq.auth, "", "鉴权选默认时应显式传空串 auth");
    t.eq(modelsReq.echo, "auto", "应带上当前 echo 值");
    await page.keyboard.press("Escape");
    await page.unroute("**/api/ai/models");

    // 接口地址就地校验（不弹右上角 toast）
    await page.fill('input[data-in="baseUrl"]', "ftp://bad.example.com");
    await page.click(".k-sbar-save", { force: true });
    await t.until(() => page.evaluate(() => {
      const err = document.querySelector(".sai-ferr");
      return !!err && !err.hidden && err.textContent.includes("http");
    }), "非法接口地址应在框下就地显示红字");
    t.eq(await page.locator(".k-toast.is-err").count(), 0, "表单校验不应弹右上角报错提示");

    // 保存合法配置后，模拟停用 AI 和清除 Key 各自先遇一次 409：应自动重读新 rev，二次提交成功
    await page.fill('input[data-in="baseUrl"]', "https://relay.example.com/anthropic");
    await page.fill('input[data-in="model"]', "claude-opus-5-5");
    await page.fill('input[data-in="key"]', "sk-ant-test-123");
    await page.click(".k-sbar-save");
    await t.until(() => page.evaluate(() => !!document.querySelector(".sai-pill-st.is-ok")), "自定义配置保存后应启用");

    t.allowErrors = true;
    let clearHit409 = false;
    let settingsReloads = 0;
    await page.route("**/api/ai/settings", r => { settingsReloads++; return r.continue(); });
    await page.route("**/api/ai/provider", r => {
      const b = JSON.parse(r.request().postData() || "{}");
      if (b.key === "" && !clearHit409) {
        clearHit409 = true;
        return r.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ ok: false, error: "AI 设置已在别处修改，请重新读取" }) });
      }
      return r.continue();
    });
    const prevReloads = settingsReloads;
    await page.click('[data-sai="clearkey"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => clearHit409 && settingsReloads > prevReloads, "清除 Key 遇 409 后应重读 /api/ai/settings 刷新 rev");
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.unroute("**/api/ai/provider");

    let offHit409 = false;
    await page.route("**/api/ai/provider", r => {
      const b = JSON.parse(r.request().postData() || "{}");
      if (b.preset === "" && !offHit409) {
        offHit409 = true;
        return r.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ ok: false, error: "AI 设置已在别处修改，请重新读取" }) });
      }
      return r.continue();
    });
    const prevReloads2 = settingsReloads;
    await page.click('[data-sai="off"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => offHit409 && settingsReloads > prevReloads2, "停用 AI 遇 409 后应重读 /api/ai/settings 刷新 rev");
    t.eq(t.errors.filter(e => !e.includes("409")).length, 0, "除预期 409 外不应有其他控制台错误");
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
