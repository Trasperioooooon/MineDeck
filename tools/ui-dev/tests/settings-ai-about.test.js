// 设置 -> AI（可选）（B5-13、B6-05、#19）与 关于与其他（B5-07、B5-15、B5-16）。
"use strict";

module.exports = {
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
};
