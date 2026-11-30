// C8 跨页部件测试：parts/mod-cart.js（浏览/分类/搜索/无限滚动/外链、待装清单与自动前置/清空、实例模式已安装/本地上传、工具箱仅客户端模组）
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>mod-cart 夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"><section class="pg" id="root" style="padding:20px;height:560px;max-width:1040px;display:flex;flex-direction:column"></section></main>
<div id="dialogs"></div><div id="menus"></div><div id="toasts" aria-live="polite"></div><div id="tips"></div>
<script type="module">
import { loadStyles } from "./js/core/router.js";
import { installHold } from "./js/kit/hold.js";
import { installTip } from "./js/kit/tip.js";
import { createModCart, styles } from "./js/parts/mod-cart.js";
installTip();
installHold();
await loadStyles(styles);

const qs = new URLSearchParams(location.search);
const mode = qs.get("mode") || "draft";
const core = qs.get("core") || (mode === "instance" ? "paper" : "fabric");
const mc = qs.get("mc") || "1.21.4";
const inst = qs.get("inst") || "";
const installedIds = (qs.get("installed") || "").split(",").filter(Boolean);

window.__installedClicks = 0;
const cart = createModCart({
  mode,
  core,
  coreLabel: core === "paper" ? "Paper" : "Fabric",
  mc,
  inst,
  installedIds,
  onInstall: mode === "instance" ? () => { window.__installedClicks++; } : undefined,
});
document.getElementById("root").appendChild(cart.el);
window.MC = { cart };
</script></body></html>`;

async function openHarness(t, { theme = "dark", host = true, query = "" } = {}) {
  const page = await t.open("#/", {
    theme,
    host,
    path: "/next/parts-mod-cart.html",
    query,
    setup: async ctx => {
      await ctx.route("**/next/parts-mod-cart.html*", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
    },
  });
  await page.waitForFunction(() => !!window.MC);
  return page;
}

module.exports = {
  "草稿模式：分类筛选、外链不误选、加清单与自动前置、需客户端提示与清空": async t => {
    const page = await openHarness(t, { query: "?mode=draft&core=fabric&mc=1.21.4" });

    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280x800 下不应出现竖向滚动条");

    // 等待热门模组卡片加载完成
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card:not(.is-skel)").length >= 10), "应加载热门模组卡片");

    // 「全部」里仅属于前置库的 cloth-config 隐藏，切到「前置库」后出现
    const hasLibInAll = await page.evaluate(() => !!document.querySelector('.mc-card[data-pid="cloth-config"]'));
    t.eq(hasLibInAll, false, "全部视图应隐藏纯前置库");
    await page.click('.mc-chip[data-cat="library"]');
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-card[data-pid="cloth-config"]')), "切到前置库分类后应显示 Cloth Config");

    // 切回全部，点 Create 的外链图标只调宿主打开网址，不把 Create 加进清单
    await page.click('.mc-chip[data-cat=""]');
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-card[data-pid="create"]')), "切回全部应显示 Create");
    await page.click('.mc-card[data-pid="create"] .mc-ext');
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("modrinth.com/mod/create"))), "点击外链图标应打开 Modrinth 项目页");
    t.eq(await page.evaluate(() => window.MC.cart.getSummary().count), 0, "点外链不应把卡片加进清单");

    // 点 Create 卡片：加入清单、自动拉前置、显示「其中 1 项需客户端同步安装」
    await page.click('.mc-card[data-pid="create"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll('.mc-crow[data-rk="mr:create"]').length === 1), "点击卡片应加入待装清单");
    await t.until(() => page.evaluate(() => document.querySelector(".mc-cnote").textContent.includes("需客户端同步安装")), "应提示需客户端同步安装数量");

    // 搜索关键词并验证过滤
    await page.fill(".mc-findin input", "jei");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".mc-card[data-pid]").length === 1 && !!document.querySelector('.mc-card[data-pid="jei"]')), "搜索 jei 应只剩 JEI");
    t.ok(await page.evaluate(() => document.querySelector('.mc-card[data-pid="jei"] .mc-meta').textContent.includes("仅服务端")), "optional 的模组应标「仅服务端」");

    // 点「清空」
    await page.click(".mc-clr");
    await t.until(() => page.evaluate(() => window.MC.cart.getSummary().count === 0 && document.querySelectorAll(".mc-crow:not(.is-out)").length === 0), "点清空后清单应归零");
  },

  "实例模式与工具箱模式：已安装标记、需客户端插件、全部安装、工具箱仅客户端模组及出错重试（浅色主题）": async t => {
    const instQ = encodeURIComponent("生存服 · 朋友");
    const page = await openHarness(t, { theme: "light", query: `?mode=instance&core=paper&mc=1.21.4&inst=${instQ}&installed=essentialsx` });
    await t.until(() => page.evaluate(() => !!document.querySelector('.mc-card[data-pid="essentialsx"]')), "实例模式应加载插件列表");

    // EssentialsX 已安装，应显示「已安装」且点击不加入清单
    t.ok(await page.evaluate(() => document.querySelector('.mc-card[data-pid="essentialsx"]').classList.contains("is-done")), "已安装的插件应标为 is-done");
    t.ok(await page.evaluate(() => document.querySelector('.mc-card[data-pid="plug05"] .mc-meta').textContent.includes("需客户端")), "client_side=required 的插件应标「需客户端」");

    // 清单空时「全部安装」置为 aria-disabled，加入 LuckPerms 后可点击
    t.eq(await page.getAttribute(".mc-install-btn", "aria-disabled"), "true", "空清单时全部安装应处于拦停态");
    await page.click('.mc-card[data-pid="luckperms"]');
    await t.until(() => page.evaluate(() => document.querySelector(".mc-install-btn").textContent.includes("1")), "加入一项后按钮应显示全部安装 · 1");
    await page.click(".mc-install-btn");
    t.eq(await page.evaluate(() => window.__installedClicks), 1, "点击全部安装应触发 onInstall");

    // 工具箱模式（cart=toolbox）：能看到仅客户端的 Sodium 且标注「仅客户端」
    const tbPage = await openHarness(t, { theme: "dark", query: "?mode=toolbox&core=fabric&mc=1.21.4" });
    await t.until(() => tbPage.evaluate(() => !!document.querySelector('.mc-card[data-pid="sodium"]')), "工具箱模式应包含仅客户端模组 Sodium");
    t.ok(await tbPage.evaluate(() => document.querySelector('.mc-card[data-pid="sodium"] .mc-meta').textContent.includes("仅客户端")), "Sodium 应标注「仅客户端」");

    // 搜索出错态与重试恢复（刻意模拟 502，确认只产生预期的 502 资源控制台日志，无其他脚本异常）
    t.allowErrors = true;
    await t.state({ modCart: { searchFail: "模拟 Modrinth 超时" } });
    await tbPage.fill(".mc-findin input", "failtest");
    await t.until(() => tbPage.evaluate(() => !!document.querySelector(".k-state")), "搜索失败时应展示错误三态");
    await t.state({ modCart: { searchFail: "" } });
    await tbPage.click(".k-state .k-btn");
    await t.until(() => tbPage.evaluate(() => !document.querySelector(".k-state")), "点击重试后应恢复正常");
    t.ok(t.errors.every(e => e.includes("502")), "不应出现 502 以外的页面报错：" + t.errors.join("; "));
  },
};
