// 窄屏（手机）下全局设置后四类的排法：AI（可选）、手机远程管理、外观、关于与其他。
// 每页一条「两种手机上排得下」（PHONES 两种都量，checkPage 连滚到底一起量），再加这一页要紧的一两件事走得通。
// 样式规则在 internal/web/ui/styles/pages/settings.css（外壳）和各分类的 settings-*.css 末尾「窄屏」一段。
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

// AI 三个子页都展开的样子：连了两家服务商、有额度与自填单价、MCP 开着且连过客户端
const AI_FULL = {
  ai: { profiles: [
    { id: "a", preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-flash", key: "sk-test-1234567890" },
    { id: "b", preset: "custom", protocol: "openai", baseUrl: "https://relay.example.com/v1", model: "my-model", key: "sk-custom-1" },
  ], active: "a", quota: { assistant: 120000 }, prices: [{ model: "deepseek-flash", currency: "CNY", input: 1.5, output: 3 }] },
  mcp: { reset: true, enabled: true, clients: [{ name: "Claude Desktop", transport: "stdio", protocol: "2025-06-18", calls: 5, last: new Date(Date.now() - 180 * 1000).toISOString() }] },
};

// 远程管理开着（重启生效后）：二维码清晰、下面是地址行
const REMOTE_ON = { listenLan: true, lanActive: true, lanSet: true };

// Linux 无界面版：命令行接入卡、局域网明文横幅、当前密码框
const REMOTE_LINUX = { platform: "linux", headless: true, base: "/var/lib/minedeck", listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, https: false };

module.exports = {
  "窄屏·AI 三个子页：两种手机上排得下（服务商两行、工具页清单与记录、用量页额度与单价）": async t => {
    for (const v of PHONES) {
      const p1 = await openNarrow(t, "#/settings/ai", { viewport: v, local: true, state: AI_FULL });
      await p1.waitForSelector(".sap-row");
      await checkPage(t, p1, "AI·服务商");
      const p2 = await openNarrow(t, "#/settings/ai/tools", { viewport: v, local: true, state: AI_FULL });
      await p2.waitForSelector(".sat-tr");
      await checkPage(t, p2, "AI·外部 AI 工具");
      const p3 = await openNarrow(t, "#/settings/ai/usage", { viewport: v, local: true, state: AI_FULL });
      await p3.waitForSelector(".sau-q");
      await checkPage(t, p3, "AI·用量与权限");
    }
  },

  "窄屏·连接弹窗：选服务商、填 Key、选模型都点得到（320 宽）": async t => {
    // 交互放在最紧的 320 宽上走一遍
    const page = await openNarrow(t, "#/settings/ai", { viewport: { width: 320, height: 640 }, local: true, state: { ai: { reset: true } } });
    await page.waitForSelector(".sap-empty");

    await page.tap(".sap-empty .k-btn-pri");
    await page.waitForSelector(".aic-dlg .aic-r");
    await settled(t, page, ".aic-dlg");
    t.eq(await audit(page, { root: ".aic-dlg" }), [], "选服务商一步");

    await page.tap('.aic-dlg .aic-r:has-text("DeepSeek")');
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-test-1234567890");
    t.eq(await audit(page, { root: ".aic-dlg" }), [], "填 Key 一步");

    await page.tap(".aic-go");
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    t.eq(await audit(page, { root: ".aic-dlg" }), [], "选模型一步");

    // 第一次测试扣住，量完放回一个超时；点「重试」再扣住一次，量完放行
    let release = null;
    const held = async route => { await new Promise(ok => { release = ok; }); release = null; return route; };
    const unlock = () => page.evaluate(() => { document.querySelector(".aic-dlg .k-dlg-extra").inert = false; }); // 锁着的内容 audit 不量，放开再量
    await page.route("**/api/ai/test", async route => (await held(route)).fulfill({ json: { ok: true, data: { ok: false, hint: "等待响应超时", error: "context deadline exceeded" } } }), { times: 1 });
    await page.tap('.aic-dlg .aic-r-mono:has-text("deepseek-flash")');
    await t.until(() => !!release, "开始测试");
    t.ok((await page.locator(".aic-dlg .aic-r-mono.on").innerText()).includes("正在测试"), "点选的那一行写着正在测试");
    await unlock();
    t.eq(await audit(page, { root: ".aic-dlg" }), [], "测试途中");
    release();

    await page.waitForSelector(".aic-err-retry");
    t.eq(await audit(page, { root: ".aic-dlg" }), [], "测试没有通过，写着配置存没存、用没用");
    const box = await page.locator(".aic-err-retry").boundingBox();
    t.ok(box && box.y >= 0 && box.y + box.height <= 640, "「重试」不用滚就看得见：" + JSON.stringify(box));
    await page.route("**/api/ai/test", async route => (await held(route)).continue(), { times: 1 });
    await page.tap(".aic-err-retry");
    await t.until(() => !!release, "重试再测一次");
    t.eq(await page.locator(".aic-go").innerText(), "正在测试 deepseek-flash…", "主键上写着正在测试哪一个");
    await unlock();
    t.eq(await audit(page, { root: ".aic-dlg" }), [], "重试途中");
    release();
    await page.waitForSelector(".aic-dlg", { state: "detached" }); // 保存以后外层列表就有这一行，弹窗要等测试通过才关
    await t.until(async () => (await page.locator(".sap-row").count()) === 1, "窄屏上也能走完连接");
    t.eq(await audit(page, { root: ".sap" }), [], "连完以后整页");
  },

  "窄屏·连接弹窗：软键盘弹出时「连接」键还在键盘上面、点得到": async t => {
    const page = await openNarrow(t, "#/settings/ai", { viewport: { width: 375, height: 812 }, local: true, state: { ai: { reset: true } }, setup: fakeKeyboard });
    await page.waitForSelector(".sap-empty");
    await page.tap(".sap-empty .k-btn-pri");
    await page.waitForSelector(".aic-dlg .aic-r");
    await page.tap('.aic-dlg .aic-r:has-text("DeepSeek")');
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-test-1234567890");
    // 聚焦在输入框里，把可视区域压矮 320 模拟软键盘弹出（scale.js 认「焦点在能打字的地方＋可视区域变矮」才算键盘）
    await page.tap('.aic-dlg input[aria-label="API Key"]');
    await page.evaluate(() => window.__setKb(320));
    await t.until(() => page.evaluate(() => document.documentElement.hasAttribute("data-kb")), "data-kb 置上");

    const r = await page.evaluate(() => {
      const go = document.querySelector(".aic-go").getBoundingClientRect();
      const kb = parseFloat(getComputedStyle(document.documentElement).getPropertyValue("--kb")) || 0;
      const hit = document.elementFromPoint(go.left + go.width / 2, go.top + go.height / 2);
      return { kb, kbTop: Math.round(window.innerHeight - kb), goBottom: Math.round(go.bottom), hitGo: !!(hit && hit.closest(".aic-go")) };
    });
    t.ok(r.kb >= 300, "键盘高度记下来：" + JSON.stringify(r));
    t.ok(r.goBottom <= r.kbTop + 1, `「连接」键在键盘上面：键底 ${r.goBottom}，键盘顶 ${r.kbTop}（${JSON.stringify(r)}）`);
    t.ok(r.hitGo, "「连接」键正中间点得到：" + JSON.stringify(r));

    // 键盘开着真连一次
    await page.tap(".aic-go");
    await page.waitForSelector(".aic-dlg .aic-r-mono");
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

  "窄屏·连接弹窗的模型列表：手机横过来、弹着键盘时整块都在看得见的地方": async t => {
    const page = await openNarrow(t, "#/settings/ai", { viewport: LANDSCAPE, local: true, state: { ai: { reset: true } }, setup: fakeKeyboard });
    await page.waitForSelector(".sap-empty");
    await page.tap(".sap-empty .k-btn-pri");
    await page.waitForSelector(".aic-dlg .aic-r");
    await page.tap('.aic-dlg .aic-r:has-text("OpenAI")'); // 10 个模型，列表要滚
    await page.waitForSelector('.aic-dlg input[aria-label="API Key"]');
    await page.fill('.aic-dlg input[aria-label="API Key"]', "sk-test-1234567890");
    await page.tap(".aic-go");
    await page.waitForSelector(".aic-dlg .aic-r-mono");
    const where = () => page.$eval(".aic-dlg", el => { const b = el.getBoundingClientRect(); return [Math.round(b.top), Math.round(b.bottom)]; });
    let r = await where();
    t.ok(r[0] >= 0 && r[1] <= LANDSCAPE.height, `横屏时弹窗整块在屏幕里：${r}`);
    // 弹着键盘：弹窗让开键盘，列表在自己里面滚
    await page.tap('.aic-dlg input[aria-label="搜索模型"]');
    await page.evaluate(() => window.__setKb(170));
    await page.waitForTimeout(80);
    r = await where();
    t.ok(r[0] >= 0 && r[1] <= LANDSCAPE.height - 170, `弹着键盘时弹窗在键盘上面：${r}`);
    t.eq(await page.locator(".aic-dlg .aic-r-mono").count(), 10, "列表还在，滚动看剩下的");
  },
};
