// 窄屏（手机）下全局设置后四类的排法：AI（可选）、手机远程管理、外观、关于与其他。
// 每页一条「两种手机上排得下」（PHONES 两种都量，checkPage 连滚到底一起量），再加这一页要紧的一两件事走得通。
// 样式规则在 internal/web/ui/next/styles/pages/settings.css 末尾「窄屏」一段。
"use strict";
const { PHONES, LANDSCAPE, openNarrow, audit, checkPage, fakeKeyboard } = require("./narrow");

// 合法的 1×1 PNG 像素字节（通过后端魔数校验），外观页上传背景图用
const PNG_1X1 = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+X2dIAAAAASUVORK5CYII=",
  "base64",
);

// 菜单和弹窗打开有淡入动画（kit.css 的 k-dm-in、k-dlg-in，从 opacity 0 开始），换出来的键也有淡入（swap.js）：
// 等整条祖先链的透明度都到 1 再量，不然会把动画中间态算成「藏着」。
// 注意只在「应该完全显示」的时候调；保存条干净时「放弃修改」本来就是透明隐藏的，不能拿它等
const settled = (t, page, sel) => t.until(() => page.evaluate(s => {
  const el = document.querySelector(s);
  if (!el) return false;
  let op = 1;
  for (let p = el; p && p !== document.body; p = p.parentElement) op *= parseFloat(getComputedStyle(p).opacity);
  return op >= 0.99;
}, sel), `${sel} 淡入完成`);

// AI 页右栏四块都展开的样子：配好服务商、有额度与自填单价、MCP 开着且连过客户端
const AI_FULL = {
  ai: {
    preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash",
    key: "sk-test-1234567890", quota: { assistant: 120000 },
    prices: [{ model: "deepseek-v4-flash", currency: "CNY", input: 1.5, output: 3 }],
  },
  mcp: { reset: true, enabled: true, clients: [{ name: "Claude Desktop", transport: "stdio", protocol: "2025-06-18", calls: 5, last: new Date(Date.now() - 180 * 1000).toISOString() }] },
};

// 远程管理开着（重启生效后）：二维码清晰、下面是地址行
const REMOTE_ON = { listenLan: true, lanActive: true, lanSet: true };

// Linux 无界面版：命令行接入卡、局域网明文横幅、当前密码框
const REMOTE_LINUX = { platform: "linux", headless: true, base: "/var/lib/minedeck", listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, https: false };

module.exports = {
  "窄屏·AI（可选）：两种手机上排得下（右栏四块都展开，含自填单价与 MCP 客户端）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/settings/ai", { viewport: v, local: true, state: AI_FULL });
      await page.waitForSelector(".sai-pr");
      await t.until(() => page.evaluate(() => document.querySelector(".sai-mcp")?.hidden === false), "MCP 详情展开");
      await checkPage(t, page, "AI（可选）");
    }
  },

  "窄屏·AI（可选）：选服务商、填 Key、保存条点得到；MCP、模型浮层、自填单价弹窗都走得通": async t => {
    // 交互放在最紧的 320 宽上走一遍
    const page = await openNarrow(t, "#/settings/ai", { viewport: { width: 320, height: 640 }, local: true });
    await page.waitForSelector(".sai");

    // 选服务商：下拉菜单打得开，菜单里的项点得到
    await page.tap('.sai-f[data-k="preset"] .k-select');
    await page.waitForSelector(".k-menu .k-menu-it");
    await settled(t, page, ".k-menu");
    t.eq(await audit(page, { root: ".k-menu", minTap: 40 }), [], "服务商下拉菜单");
    await page.tap('.k-menu .k-menu-it:has-text("DeepSeek")');
    await t.until(() => page.evaluate(() => document.querySelector('.sai-f[data-k="preset"] .k-select-val')?.textContent.includes("DeepSeek")), "选中 DeepSeek");

    // 填 Key -> 保存条变脏，保存键点得到，存完变「已启用」
    await page.fill('input[data-in="key"]', "sk-test-1234567890");
    await t.until(() => page.evaluate(() => document.querySelector(".k-sbar")?.classList.contains("is-dirty")), "保存条变脏");
    await settled(t, page, ".k-sbar-discard"); // 「放弃修改」淡入结束再量
    t.eq(await audit(page, { root: ".k-sbar" }), [], "保存条");
    await page.tap(".k-sbar-save");
    await t.until(() => page.evaluate(() => !!document.querySelector(".sai-pill-st.is-ok")), "保存后已启用");
    // 存完保存条恢复干净：「放弃修改」淡出到 visibility hidden 才不算「藏着」，等它隐藏再量整页
    await t.until(() => page.evaluate(() => {
      const d = document.querySelector(".k-sbar-discard");
      return !d || getComputedStyle(d).visibility === "hidden";
    }), "保存条恢复干净");
    t.eq(await audit(page, { root: ".sai" }), [], "保存以后整页");

    // MCP：开着 -> 详情展开 -> 复制配置菜单打得开
    await page.tap('.sai-sec:last-child [role="switch"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sai-mcp")?.hidden === false), "MCP 详情展开");
    t.eq(await audit(page, { root: ".sai" }), [], "MCP 展开以后");
    await page.tap('[data-sai="snips"]');
    await page.waitForSelector(".k-menu .k-menu-it");
    await settled(t, page, ".k-menu");
    t.eq(await audit(page, { root: ".k-menu", minTap: 40 }), [], "复制配置菜单");
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector(".k-menu")), "菜单收起");

    // 模型列表浮层：打得开、列表回来、关掉
    await page.tap('[data-sai="models"]');
    await page.waitForSelector(".sai-pop .sai-mo");
    t.eq(await audit(page, { root: ".sai-pop" }), [], "模型列表浮层");
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector(".sai-pop")), "模型浮层收起");

    // 自填单价弹窗：三列输入框窄屏里改成一栏，键点得到
    await page.tap('[data-sai="addprice"]');
    await page.waitForSelector('.k-mask:not(.is-leave) [data-pf="in"] input');
    await settled(t, page, ".k-mask:not(.is-leave) .k-dlg");
    t.eq(await audit(page, { root: ".k-dlg" }), [], "自填单价弹窗");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 接口地址填错：框下就地红字，整页仍然排得下
    await page.fill('input[data-in="baseUrl"]', "ftp://bad.example.com");
    await page.tap('input[data-in="model"]');
    await t.until(() => page.evaluate(() => !document.querySelector(".sai-ferr")?.hidden), "接口地址就地报错");
    t.eq(await audit(page, { root: ".sai" }), [], "地址报错以后");
  },

  "窄屏·AI（可选）：软键盘弹出时保存条还在键盘上面、保存键点得到": async t => {
    const page = await openNarrow(t, "#/settings/ai", { viewport: { width: 375, height: 812 }, local: true, setup: fakeKeyboard });
    await page.waitForSelector(".sai");

    // 选服务商、填 Key，让保存条变脏
    await page.tap('.sai-f[data-k="preset"] .k-select');
    await page.waitForSelector(".k-menu .k-menu-it");
    await settled(t, page, ".k-menu");
    await page.tap('.k-menu .k-menu-it:has-text("DeepSeek")');
    await page.fill('input[data-in="key"]', "sk-test-1234567890");
    await t.until(() => page.evaluate(() => document.querySelector(".k-sbar")?.classList.contains("is-dirty")), "保存条变脏");

    // 聚焦输入框再把可视区域压矮 320，模拟软键盘弹出（scale.js 认「焦点在能打字的地方＋可视区域变矮」才算键盘）
    await page.tap('input[data-in="key"]');
    await page.evaluate(() => window.__setKb(320));
    await t.until(() => page.evaluate(() => document.documentElement.hasAttribute("data-kb")), "data-kb 置上");
    await settled(t, page, ".k-sbar-discard");

    const r = await page.evaluate(() => {
      const bar = document.querySelector(".k-sbar").getBoundingClientRect();
      const save = document.querySelector(".k-sbar-save").getBoundingClientRect();
      const kb = parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--kb")) || 0;
      const hit = document.elementFromPoint(save.left + save.width / 2, save.top + save.height / 2);
      return {
        kb, kbTop: Math.round(window.innerHeight - kb),
        barBottom: Math.round(bar.bottom), saveBottom: Math.round(save.bottom),
        dock: getComputedStyle(document.querySelector("#dock")).display,
        hitInBar: !!(hit && hit.closest(".k-sbar")),
      };
    });
    t.ok(r.kb >= 300, "键盘高度记下来：" + JSON.stringify(r));
    t.eq(r.dock, "none", "键盘开着时底部胶囊收起");
    t.ok(r.barBottom <= r.kbTop + 1, `保存条在键盘上面：条底 ${r.barBottom}，键盘顶 ${r.kbTop}（${JSON.stringify(r)}）`);
    t.ok(r.hitInBar, "保存键正中间点得到：" + JSON.stringify(r));
    t.eq(await audit(page, { root: ".sai" }), [], "键盘开着时整页");

    // 键盘开着真保存一次
    await page.tap(".k-sbar-save");
    await t.until(() => page.evaluate(() => !!document.querySelector(".sai-pill-st.is-ok")), "键盘开着也能保存");
  },

  "窄屏·手机远程管理：关着、开着（二维码与地址行）、无 IP 三种都排得下": async t => {
    for (const v of PHONES) {
      const off = await openNarrow(t, "#/settings/remote", { viewport: v });
      await off.waitForSelector(".sr-qr");
      await checkPage(t, off, "手机远程管理（关着）");
    }
    for (const v of PHONES) {
      const on = await openNarrow(t, "#/settings/remote", { viewport: v, state: REMOTE_ON });
      await on.waitForSelector('.sr-under[data-st="live"]');
      await checkPage(t, on, "手机远程管理（开着）");
    }
    const noip = await openNarrow(t, "#/settings/remote", { viewport: PHONES[0], state: { ...REMOTE_ON, stage5: { ips: [] } } });
    await noip.waitForSelector('.sr-under[data-st="noip"]');
    await checkPage(t, noip, "手机远程管理（无 IP）");
  },

  "窄屏·手机远程管理：Linux 无界面版的样子排得下，密码太短就地报错": async t => {
    const page = await openNarrow(t, "#/settings/remote", { viewport: PHONES[0], state: REMOTE_LINUX });
    await page.waitForSelector("[data-sr-cli]");
    await t.until(() => page.evaluate(() => !document.querySelector("[data-sr-cli]")?.hidden), "命令行接入卡出现");
    await checkPage(t, page, "手机远程管理（Linux 无界面版）");

    // 密码太短（无界面版至少 12 个字符）：框里就地红字，输入框不被挤没
    await page.fill(".sr-in input", "short");
    await page.tap('[data-sr-act="save"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sr-msg")?.textContent.includes("12")), "密码太短就地报错");
    t.eq(await audit(page, { root: ".sr" }), [], "密码报错以后");
  },

  "窄屏·外观：两种手机上排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/settings/appearance", { viewport: v });
      await page.waitForSelector(".sa-schemes .sa-sc");
      await checkPage(t, page, "外观");
    }
  },

  "窄屏·外观：换配色方案、深浅色与强调色点得到；背景图上传与移除键点得到": async t => {
    const page = await openNarrow(t, "#/settings/appearance", { viewport: { width: 320, height: 640 }, local: true });
    await page.waitForSelector(".sa-schemes .sa-sc");

    await page.tap('[data-pick="nord"]');
    await t.until(() => page.evaluate(() => document.documentElement.dataset.scheme === "nord"), "换成 Nord 方案");
    await page.tap('[data-mode="light"]');
    await t.until(() => page.evaluate(() => document.documentElement.dataset.theme === "light"), "换成浅色");
    await page.tap('[data-acc="blue"]');
    await t.until(() => page.evaluate(() => document.documentElement.dataset.accent === "blue"), "强调色换成蓝");
    t.eq(await audit(page, { root: ".sa" }), [], "换完方案、深浅色与强调色以后");

    // 背景图：上传后右上角的移除键一直显示、点得到；卡片透明度分段也亮起来
    await page.setInputFiles('.sa input[type="file"]', { name: "sunset.png", mimeType: "image/png", buffer: PNG_1X1 });
    await t.until(() => page.evaluate(() => document.body.classList.contains("has-bg")), "背景图铺上");
    await page.waitForSelector('[data-sa="bgx"]');
    t.eq(await audit(page, { root: ".sa" }), [], "铺了背景图以后");
    await page.tap('[data-sa="bgx"]');
    await t.until(() => page.evaluate(() => !document.body.classList.contains("has-bg")), "移除背景图");
    t.eq(await audit(page, { root: ".sa" }), [], "移除以后");
  },

  "窄屏·关于与其他：两种手机上排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/settings/about", { viewport: v, state: { version: "3.2.9", releases: [{ tag: "v3.2.9" }, { tag: "v3.3.0", notes: "全新界面" }] } });
      await page.waitForSelector(".sab-up");
      await checkPage(t, page, "关于与其他");
    }
  },

  "窄屏·关于与其他：检查更新与更新渠道走得通": async t => {
    const page = await openNarrow(t, "#/settings/about", { viewport: { width: 320, height: 640 }, state: { version: "3.2.9", releases: [{ tag: "v3.2.9" }, { tag: "v3.3.0" }] } });
    await page.waitForSelector('[data-sab="check"]');

    await page.tap('[data-sab="check"]');
    await t.until(() => page.evaluate(() => !!document.querySelector('[data-sab="dl"]')), "查到新版本，出现下载更新键");
    await settled(t, page, '[data-sab="dl"]'); // 换出来的键有淡入动画，等结束再量
    t.eq(await audit(page, { root: ".sab" }), [], "发现新版本以后");

    await page.tap('.sab-grp[aria-label="版本与更新"] .k-seg [data-value="latest"]');
    await t.until(async () => (await t.state()).config.updateChannel === "latest", "更新渠道写成 latest");
    t.eq(await audit(page, { root: ".sab" }), [], "换渠道以后");
  },

  "窄屏·模型列表：手机横过来、弹着键盘时整块都在看得见的地方；打开不抢焦点（不弹键盘）": async t => {
    const page = await openNarrow(t, "#/settings/ai", { viewport: LANDSCAPE, local: true, state: AI_FULL, setup: fakeKeyboard });
    await page.waitForSelector('[data-sai="models"]');
    const where = () => page.$eval(".sai-pop", el => { const b = el.getBoundingClientRect(); return [Math.round(b.top), Math.round(b.bottom)]; });
    for (const block of ["center", "end"]) {
      await page.$eval('[data-sai="models"]', (el, b) => el.scrollIntoView({ block: b }), block);
      await page.waitForTimeout(100);
      await page.$eval('[data-sai="models"]', el => el.click());
      await page.waitForSelector(".sai-pop .sai-mo");
      const r = await where();
      t.ok(r[0] >= 0 && r[1] <= LANDSCAPE.height, `滚到 ${block} 时整块在屏幕里：${r}`);
      t.eq(await page.evaluate(() => !!document.activeElement.closest(".sai-pop")), false, "没有自动聚焦搜索框");
      await page.tap(".sai-qq input");
      await page.evaluate(() => window.__setKb(170));
      await page.waitForTimeout(80);
      const k = await where();
      t.ok(k[0] >= 0 && k[1] <= LANDSCAPE.height - 170, `弹着键盘时在键盘上面：${k}`);
      await page.evaluate(() => { document.activeElement.blur(); window.__setKb(0); });
      await page.keyboard.press("Escape");
      await page.waitForSelector(".sai-pop", { state: "detached" });
    }
  },
};
