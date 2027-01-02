// 新界面首页（internal/web/ui/js/pages/home/）与 16×16 核心像素头像（js/lib/pixel16.js）界面测试。
// 覆盖：三态、深浅两色与 1280×800 不出滚动条、几何尺寸同心圆角、概览与实时搜索、三种模式与横向滑动、
// 启停与在线玩家确认、复制地址（公网/局域网/偏好/无可用）、打开文件夹（本机/备份未建/局域网）、方案 1 删除服务器、
// B2-15 未装文件/缺 Java/上次启动失败警告、B2-03 爱心与赞赏浮层、B2-07 提示胶囊三栏与损坏配置小块、zoom=0.8 坐标、轮询不重绘 DOM。
"use strict";

const waitReady = page => page.waitForSelector(".hm-hd");

// 首页在上一轮请求结束后才开始计时。推进 3 秒，等本机轮询的最后一项返回。
// 即使数据没变、没有 DOM 更新，也要证明确实跑了一轮再检查节点和焦点。
async function nextHomePoll(page) {
  const [last] = await Promise.all([
    page.waitForResponse("**/api/creating-leftovers"),
    page.clock.fastForward(3000),
  ]);
  if (!last.ok()) throw new Error(`首页轮询失败：HTTP ${last.status()}`);
  await last.finished();
  await page.evaluate(() => new Promise(requestAnimationFrame));
}

// 供导航跳转与离开页面清理验证用的多页夹具（挂真首页模块，附加目标占位页）
const NAV_HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>首页跳转夹具</title>
<link rel="stylesheet" href="../fonts/fonts.css">
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"></main>
<nav class="dock" id="dock" aria-label="主导航" hidden></nav>
<div class="wnav wnav-hidden" id="wnav" aria-label="向导操作" hidden></div>
<div id="dialogs"></div><div id="menus"></div><div id="toasts" aria-live="polite"></div><div id="tips"></div>
<script type="module">
import { appInfo } from "./js/core/data.js";
import * as router from "./js/core/router.js";
import { installHold } from "./js/kit/hold.js";
import { installTip } from "./js/kit/tip.js";
import { mountDock } from "./js/shell/dock.js";
import { mountTitlebar } from "./js/shell/titlebar.js";
installTip();
installHold();
const pages = document.getElementById("pages");
mountTitlebar(document.getElementById("titlebar"));
const shell = mountDock({ dock: document.getElementById("dock"), wnav: document.getElementById("wnav"), pages });
window.NAV = { go: router.go, current: router.current };
router.start({
  el: pages,
  routes: [
    { path: "/", page: () => import("./js/pages/home/index.js") },
    { path: "/new", page: () => import("./nav-fx/stub.js") },
    { path: "/task/:id", page: () => import("./nav-fx/stub.js") },
    { path: "/inst/:name/:tab", page: () => import("./nav-fx/stub.js") },
  ],
  aliases: [],
  fallback: "/",
  shell,
  ask: async () => "save",
});
appInfo.refresh().catch(() => {});
</script></body></html>`;

const STUB_MOD = `export function mount(ctx) {
  ctx.el.textContent = "STUB:" + location.hash;
}`;

async function openNavHarness(t, hash = "#/", o = {}) {
  const page = await t.open(hash, {
    ...o,
    path: "/home-nav.html",
    setup: async ctx => {
      await ctx.route("**/home-nav.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: NAV_HARNESS }));
      await ctx.route("**/nav-fx/stub.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: STUB_MOD }));
      if (o.setup) await o.setup(ctx);
    },
  });
  return page;
}

function assertOnlyExpectedHttpErrors(t, statusPattern) {
  const unexpected = t.errors.filter(e => !statusPattern.test(e));
  t.eq(unexpected, [], "不应出现非预期的页面报错或控制台报错");
  t.allowErrors = true;
}

function makeServer(idx, overrides = {}) {
  const cores = ["vanilla", "paper", "purpur", "leaves", "folia", "fabric", "forge", "neoforge", "mohist", "banner", "velocity", "waterfall"];
  const core = overrides.core || cores[idx % cores.length];
  const kind = core === "velocity" || core === "waterfall" ? "proxy" : "game";
  return {
    name: `测试服-${idx}`,
    core,
    kind,
    mc: kind === "proxy" ? "3.4.0" : "1.21.4",
    build: "100",
    javaMajor: 21,
    javaSource: "portable",
    javaPath: "D:\\MineDeck\\runtimes\\java-21\\bin\\java.exe",
    adopted: false,
    xmxMb: 4096,
    xmsMb: 0,
    port: 25565 + idx,
    status: "stopped",
    motd: "",
    dir: `D:\\MineDeck\\servers\\srv-${idx}`,
    createdAt: new Date(Date.now() - (idx + 10) * 86400e3).toISOString(),
    consoleEncoding: "auto",
    onlineCount: 0,
    uptimeSec: 0,
    maxPlayers: kind === "proxy" ? 0 : 20,
    extraJvm: [],
    ...overrides,
  };
}

module.exports = {
  "核心信息：大卡和小块均保留 other 的原名，已知核心仍使用显示名称": async t => {
    const servers = ["other", "paper", "vanilla", "other"].map((core, i) =>
      makeServer(i, { name: "示例" + i, core, mc: "1.21.4", lastStartedAt: new Date(Date.now() - (i + 1) * 3600000).toISOString() }));
    await t.state({ instances: servers });
    const page = await t.open("#/");
    await waitReady(page);
    t.eq(await page.locator(".hm-lc .hm-meta").allTextContents(), ["other · 1.21.4", "Paper · 1.21.4", "原版 · 1.21.4"], "大卡");
    t.eq(await page.locator(".hm-rc-meta").allTextContents(), ["other · 1.21.4"], "小块");
  },

  "Linux：大卡「···」不出打开文件夹那一组（开头也不留分隔线），读不出配置的小块没有打开文件夹的键": async t => {
    await t.state({
      platform: "linux",
      headless: true,
      brokenInstances: [{ id: "__broken__:bad", folder: "bad", reason: "缺少 name" }],
    });
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);
    await page.waitForSelector(".hm-rc.is-broken");
    t.eq(await page.locator(".hm-rc.is-broken .hm-rc-act").count(), 0, "读不出配置的小块没有打开文件夹的键");

    await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
    await page.waitForSelector("#menus .k-menu");
    const items = await page.$$eval("#menus .k-menu-hd, #menus .k-menu-sep, #menus .k-menu-it",
      els => els.map(e => (e.classList.contains("k-menu-sep") ? "—" : e.textContent.trim())));
    t.eq(items, ["删除服务器…"], "Linux 上「···」里只剩删除服务器（没有打开文件夹那一组，开头也没有分隔线）");
  },

  "三态（加载骨架 / 空首页含顶部提示胶囊 / 出错重试）与 1280×800 不出竖向滚动条": async t => {
    // 1) 加载骨架态：扣住 /api/instances，确认骨架出现且 1280×800 不出滚动条
    await t.state({ holdReq: [{ method: "GET", path: "/api/instances", once: true }] });
    const page = await openNavHarness(t, "#/", { theme: "dark" });
    await page.waitForSelector(".hm-skel .k-sk-card");
    const skelGeo = await page.evaluate(() => {
      const se = document.scrollingElement;
      return {
        cards: document.querySelectorAll(".hm-skel .k-sk-card").length,
        sh: se.scrollHeight, ch: se.clientHeight,
      };
    });
    t.eq(skelGeo.cards, 3, "首屏加载骨架应画 3 张大卡");
    t.ok(skelGeo.sh <= skelGeo.ch, `加载态不应出竖向滚动条：${skelGeo.sh} / ${skelGeo.ch}`);
    await t.state({ releaseHold: true });
    await waitReady(page);

    // 2) 空首页：0 台服务器且无 broken；像素图标、字标、行内 + 按钮可跳 /new；有任务时顶部提示胶囊仍出现
    await t.state({
      empty: true,
      taskList: [{ id: "t-empty", title: "创建服务器 新服", ended: false, label: "下载核心" }],
    });
    const pageEmpty = await openNavHarness(t, "#/", { theme: "light" });
    await pageEmpty.waitForSelector(".hm-hero");
    const hero = await pageEmpty.evaluate(() => {
      const se = document.scrollingElement;
      const logo = document.querySelector(".hm-hero-logo");
      const tip = document.querySelector(".hm-hero-tip");
      const ntc = document.querySelector(".hm-ntc");
      return {
        sh: se.scrollHeight, ch: se.clientHeight,
        logoW: Math.round(logo.getBoundingClientRect().width),
        logoH: Math.round(logo.getBoundingClientRect().height),
        logoOk: logo.complete && logo.naturalWidth > 0,
        logoPixel: getComputedStyle(logo).imageRendering,
        hasWordmark: !!document.querySelector(".hm-hero-mark svg"),
        text: tip.textContent.trim(),
        links: tip.querySelectorAll("a").length,
        ntcVisible: !!(ntc && !ntc.hidden && ntc.textContent.includes("1 个任务进行中")),
      };
    });
    t.ok(hero.sh <= hero.ch, `空首页不应出竖向滚动条：${hero.sh} / ${hero.ch}`);
    t.eq([hero.logoW, hero.logoH, hero.logoOk, hero.logoPixel, hero.hasWordmark, hero.links, hero.ntcVisible],
      [112, 112, true, "pixelated", true, 0, true], "空首页图标 112×112、有字标、后半句非链接、有任务仍出提示胶囊");
    t.ok(hero.text.includes("开始创建服务器，或者……探索一下本应用？"), "空首页提示文案：" + hero.text);
    await pageEmpty.click(".hm-hero-plus");
    await pageEmpty.waitForFunction(() => location.hash === "#/new");

    // 3) 出错态与重试恢复（先恢复非空）
    await t.state({ empty: false, taskList: [] });
    let failFirst = true;
    const pageErr = await t.open("#/", {
      theme: "dark",
      setup: async ctx => {
        await ctx.route("**/api/instances", r => {
          if (failFirst) {
            failFirst = false;
            return r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "disk io broken" }) });
          }
          return r.continue();
        });
      },
    });
    await pageErr.waitForSelector(".hm-err .k-state");
    const errText = await pageErr.textContent(".hm-err .k-state-t1");
    t.ok(errText.includes("无法加载服务器列表"), "出错态应给中文结论：" + errText);
    await pageErr.click(".hm-err .k-state-acts .k-btn");
    await waitReady(pageErr);
    t.ok((await pageErr.$$(".hm-lc")).length > 0, "点击重试应恢复正常首页");
    assertOnlyExpectedHttpErrors(t, /500 \(Internal Server Error\)/);
  },

  "深浅两色、1280×800 不出滚动条、大卡 188px 同心几何与 16×16 核心像素头像无内联样式": async t => {
    const many = Array.from({ length: 12 }, (_, i) => makeServer(i, {
      status: i === 0 ? "running" : i === 1 ? "starting" : "stopped",
      onlineCount: i === 0 ? 4 : 0,
      uptimeSec: i === 0 ? 7980 : i === 1 ? 12 : 0,
      lastStartedAt: i === 2 ? new Date(Date.now() - 86400e3).toISOString() : undefined,
      totalUptimeSec: i === 2 ? 36 * 3600 : i === 3 ? 1200 : 0,
    }));
    await t.state({
      instances: many,
      taskList: [{ id: "t-run", title: "创建服务器 新服", ended: false, label: "下载核心" }],
    });

    for (const theme of ["dark", "light"]) {
      const page = await t.open("#/", { theme });
      await waitReady(page);
      const geo = await page.evaluate(() => {
        const se = document.scrollingElement;
        const card = document.querySelector(".hm-lc");
        const cover = card.querySelector(".hm-cover");
        const av = cover.querySelector(".px-avatar");
        const stats = card.querySelector(".hm-stats, .hm-boot");
        const rc = document.querySelector(".hm-rc");
        const dock = document.getElementById("dock").getBoundingClientRect();
        const maxRcBottom = Math.max(...[...document.querySelectorAll(".hm-rc")].map(el => Math.round(el.getBoundingClientRect().bottom)));
        const allAvs = [...document.querySelectorAll(".px-avatar")];
        const cardHeights = [...document.querySelectorAll(".hm-lc")].map(el => Math.round(el.getBoundingClientRect().height));
        const cardR = parseFloat(getComputedStyle(card).borderTopLeftRadius);
        const coverR = parseFloat(getComputedStyle(cover).borderTopLeftRadius);
        const avR = parseFloat(getComputedStyle(av).borderTopLeftRadius);
        return {
          sh: se.scrollHeight, ch: se.clientHeight,
          cardHeights,
          coverH: Math.round(cover.getBoundingClientRect().height),
          avW: Math.round(av.getBoundingClientRect().width),
          statsH: Math.round(stats.getBoundingClientRect().height),
          rcH: Math.round(rc.getBoundingClientRect().height),
          maxRcBottom,
          dockTop: Math.round(dock.top),
          radii: [cardR, coverR, avR],
          hasInlineStyle: allAvs.some(el => el.hasAttribute("style")),
          hasDataCore: allAvs.every(el => !!el.dataset.core && !!el.querySelector('svg[viewBox="0 0 16 16"]')),
          noCardInlineStyle: [...document.querySelectorAll(".hm-lc")].every(el => !el.hasAttribute("style")),
        };
      });
      t.ok(geo.sh <= geo.ch, `${theme} 满屏态不应出竖向滚动条：${geo.sh}/${geo.ch}`);
      t.eq(geo.cardHeights, [188, 188, 188], `${theme} 三张大卡高度应统一为 188px`);
      t.eq([geo.coverH, geo.avW, geo.statsH, geo.rcH], [60, 44, 60, 54], `${theme} 封面/头像/统计/小块高度`);
      t.ok(geo.maxRcBottom <= geo.dockTop - 14, `${theme} 「其他」小块底边 ${geo.maxRcBottom} 不应压进底部胶囊 ${geo.dockTop}`);
      t.ok(geo.radii[0] > geo.radii[1] && geo.radii[1] > geo.radii[2], `${theme} 同心圆角应逐层递减：${JSON.stringify(geo.radii)}`);
      t.eq([geo.hasInlineStyle, geo.hasDataCore, geo.noCardInlineStyle], [false, true, true], `${theme} 像素头像与大卡用 data-core，不写内联样式`);
    }
  },

  "概览统计、实时搜索过滤、清空恢复与无匹配提示": async t => {
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);
    const chips = await page.$$eval(".hm-chip", els => els.map(e => e.textContent.trim()));
    t.eq(chips, ["1台运行中", "3人在线", "4台服务器"], "初始 4 台服务器概览统计");

    // 实时搜索过滤大卡与小块
    await page.fill(".hm-find-in", "群组");
    await t.until(async () => (await page.$$(".hm-lc")).length === 1, "搜索「群组」应只剩 1 张大卡");
    t.eq(await page.textContent(".hm-lc-nm"), "群组代理", "匹配到的服务器应进入大卡");
    t.eq(await page.$eval(".hm-rest-car", el => el.hidden), true, "「其他」为空时应隐藏");

    // 无匹配提示
    await page.fill(".hm-find-in", "根本不存在");
    await page.waitForSelector(".hm-no-match:not([hidden])");
    t.eq(await page.textContent(".hm-no-match"), "没有名称包含「根本不存在」的服务器", "无匹配文案");

    // 点清空按钮恢复列表并聚焦搜索框
    await page.click(".hm-find-clear");
    await t.until(async () => (await page.$$(".hm-lc")).length === 3, "清空搜索后恢复 3 张大卡");
    t.eq(await page.evaluate(() => document.activeElement.classList.contains("hm-find-in")), true, "清空后焦点回到搜索框");
  },

  "三种模式排序、时长/上次启动展示、收藏持久化与收藏 > 3 台横向滑动": async t => {
    const now = Date.now();
    const list = [
      makeServer(0, { name: "运行服", core: "paper", status: "running", onlineCount: 2, uptimeSec: 3660, lastStartedAt: new Date(now - 3600e3).toISOString(), totalUptimeSec: 10 * 3600 }),
      makeServer(1, { name: "久玩服", core: "purpur", status: "stopped", lastStartedAt: new Date(now - 5 * 86400e3).toISOString(), totalUptimeSec: 200 * 3600 }),
      makeServer(2, { name: "昨启服", core: "forge", status: "stopped", lastStartedAt: new Date(now - 86400e3).toISOString(), totalUptimeSec: 1800 }),
      makeServer(3, { name: "未启服", core: "fabric", status: "stopped", totalUptimeSec: 0 }),
      makeServer(4, { name: "五号服", core: "leaves", status: "stopped", totalUptimeSec: 50 * 3600 }),
      makeServer(5, { name: "六号服", core: "folia", status: "stopped", totalUptimeSec: 20 * 3600 }),
    ];
    await t.state({ instances: list });
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);

    // 默认「最近启动」：活跃服第一，其次按 lastStartedAt 降序
    t.eq(await page.textContent(".hm-sec h2"), "最近游玩", "默认标题");
    t.eq(await page.$$eval(".hm-lc .hm-lc-nm", els => els.map(e => e.textContent)), ["运行服", "昨启服", "久玩服"], "最近启动排序");
    const stoppedStats = await page.$$eval('.hm-lc[data-inst="昨启服"] .hm-stats-v', els => els.map(e => e.textContent.trim()));
    t.eq(stoppedStats, ["昨天", "< 1 小时"], "停机卡：昨天 + < 1 小时");

    // 切到「游玩时长」：按 totalUptimeSec 降序，并持久化 amh_home_mode
    await page.click('.k-seg-opt[data-value="hours"]');
    await t.until(async () => (await page.textContent(".hm-sec h2")) === "游玩最久", "标题应切为游玩最久");
    t.eq(await page.$$eval(".hm-lc .hm-lc-nm", els => els.map(e => e.textContent)), ["久玩服", "五号服", "六号服"], "游玩时长排序");
    t.eq(await page.evaluate(() => localStorage.getItem("amh_home_mode")), "hours", "模式应持久化");

    // 切到「收藏」：0 收藏时显示提示字；1-2 收藏显示补齐提示字
    await page.click('.k-seg-opt[data-value="pin"]');
    await t.until(async () => (await page.textContent(".hm-sec h2")) === "我的收藏", "标题应切为我的收藏");
    t.eq(await page.textContent(".hm-sec-hint"), "点击卡片星标收藏", "0 收藏提示字");

    await page.click('[data-inst="运行服"] .hm-pin');
    t.eq(await page.textContent(".hm-sec-hint"), "不足 3 台时按最近启动补齐", "不足 3 台收藏提示字");

    // 收藏 4 台 -> 大卡区进入横向滑动模式，未收藏的 2 台进「其他」
    for (const name of ["昨启服", "久玩服", "未启服"]) {
      await page.click(`[data-inst="${name}"] .hm-pin`);
    }
    await t.until(() => page.$eval(".hm-car", el => el.classList.contains("is-scroll")), "收藏 > 3 台应启用横向滑动");
    t.eq(await page.$$eval(".hm-lc", els => els.length), 4, "大卡区应容纳全部 4 台收藏服务器");
    t.eq(await page.$$eval(".hm-rest .hm-rc", els => els.length), 2, "未收藏的 2 台应进入「其他」");
    const neverStats = await page.$$eval('.hm-lc[data-inst="未启服"] .hm-stats-v', els => els.map(e => e.textContent.trim()));
    t.eq(neverStats, ["从未", "0 小时"], "无 lastStartedAt / 0 秒时优雅兜底为「从未」与「0 小时」");

    // 横向滑动可滚动且右箭头可见
    t.eq(await page.$eval(".hm-car", el => el.classList.contains("can-right")), true, "收藏超过 3 台时右侧应可滑动");
    await page.click(".hm-car > .k-rail-nav.is-next");
    await t.until(() => page.$eval(".hm-live", el => el.scrollLeft > 0), "点击右箭头应横向滚动");

    // 刷新页面：收藏和模式保持持久化
    await page.reload();
    await waitReady(page);
    t.eq(await page.textContent(".hm-sec h2"), "我的收藏", "刷新后保留模式");
    t.eq(await page.$$eval(".hm-lc", els => els.length), 4, "刷新后保留 4 台收藏");
  },

  "启停操作（含在线玩家停止确认）与复制联机地址（公网隧道 / 家用私网 / amh_lan_ip / 无地址置灰）": async t => {
    await t.state({ inst: { name: "群组代理", connectPort: 0 } });
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);

    // 1) 启动已停止服务器
    await page.click('.hm-lc[data-inst="机械动力整合包"] button:has-text("启动")');
    await t.until(() => (t.mock.state.starts || []).some(s => s.inst === "机械动力整合包"), "应发送启动请求");

    // 2) 停止有在线玩家的服务器：先弹确认框，取消不发，确认后发 /stop
    await page.click('.hm-lc[data-inst="生存服 · 朋友"] button:has-text("停止")');
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg-body")).includes("3 名玩家在线"), "应提醒当前在线人数");
    await page.click('#dialogs .k-dlg [data-key="cancel"]');
    await t.until(async () => !(await page.$("#dialogs .k-dlg")), "取消应关闭确认框");
    t.eq(t.mock.state.lifecycle || [], [], "取消停止不应发送 /stop");

    await page.click('.hm-lc[data-inst="生存服 · 朋友"] button:has-text("停止")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs .k-dlg [data-key="ok"]');
    await t.until(() => (t.mock.state.lifecycle || []).some(x => x.inst === "生存服 · 朋友" && x.act === "stop"), "确认后应发送 /stop");

    // 3) 复制地址：公网隧道 vs 家用私网 192.168.1.23
    const addrMeta = await page.evaluate(() => ({
      pubTip: document.querySelector('.hm-lc[data-inst="生存服 · 朋友"] .hm-act-copy').dataset.tip,
      lanTip: document.querySelector('.hm-lc[data-inst="机械动力整合包"] .hm-act-copy').dataset.tip,
    }));
    t.eq(addrMeta.pubTip, "复制公网联机地址 cn-sz-bgp-1.openfrp.top:23456", "公网隧道地址提示");
    t.eq(addrMeta.lanTip, "复制局域网联机地址 192.168.1.23:25566", "应优先选择 192.168.* 家用私网 IP");

    await page.evaluate(() => {
      window.__copied = [];
      Object.defineProperty(navigator, "clipboard", {
        configurable: true,
        value: { writeText: async txt => { window.__copied.push(txt); } },
      });
    });
    await page.click('.hm-lc[data-inst="生存服 · 朋友"] .hm-act-copy');
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "应复制公网地址");
    t.eq(await page.evaluate(() => window.__copied[0]), "cn-sz-bgp-1.openfrp.top:23456", "复制的公网地址");
    t.eq(await page.$eval('.hm-lc[data-inst="生存服 · 朋友"] .hm-act-copy', el => el.classList.contains("is-copied")), true, "复制成功图标换勾");

    // 无可用端口（代理端 connectPort: 0）：setIdle 置灰写明原因
    await page.fill(".hm-find-in", "群组代理");
    await page.waitForSelector('.hm-lc[data-inst="群组代理"]');
    const noneBtn = await page.$eval('.hm-lc[data-inst="群组代理"] .hm-act-copy', el => ({
      disabled: el.getAttribute("aria-disabled"),
      idle: el.dataset.idle,
      tip: el.dataset.tip,
    }));
    t.eq(noneBtn, { disabled: "true", idle: "1", tip: "代理端端口启动后才知道" }, "无可用地址时应 setIdle 置灰写明原因");

    // 尊重 amh_lan_ip 偏好
    await page.evaluate(() => localStorage.setItem("amh_lan_ip", "10.0.0.5"));
    await page.reload();
    await waitReady(page);
    t.eq(await page.$eval('.hm-lc[data-inst="机械动力整合包"] .hm-act-copy', el => el.dataset.tip),
      "复制局域网联机地址 10.0.0.5:25566", "应尊重 amh_lan_ip 偏好");
  },

  "隧道连上以前和掉线以后：首页卡片和详情页页头给局域网地址，连上以后随轮询换成公网地址": async t => {
    const NAME = "生存服 · 朋友", PUB = "cn-sz-bgp-1.openfrp.top:23456", LAN = "192.168.1.23:25565";
    const FAIL = { id: "t1", running: true, online: false, lastError: "login to server failed: i/o timeout" }; // 没连上，frpc 还在重试
    const copy = `.hm-lc[data-inst="${NAME}"] .hm-act-copy`;
    await t.state({ tunnel: { id: "t1", running: true, online: false, lastError: "" } });
    let page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await waitReady(page);
    const tip = () => page.getAttribute(copy, "data-tip");
    t.eq(await tip(), `复制局域网联机地址 ${LAN}`, "正在连、还没报错：平台分好的地址这时连不进来");
    await t.state({ tunnel: { id: "t1", online: true } });
    await nextHomePoll(page);
    await t.until(async () => (await tip()) === `复制公网联机地址 ${PUB}`, "连上以后给公网地址", 6000);
    await t.state({ tunnel: FAIL });
    await nextHomePoll(page);
    await t.until(async () => (await tip()) === `复制局域网联机地址 ${LAN}`, async () => "没连上：首页卡片应换成局域网地址，现在是：" + await tip(), 6000);
    await t.state({ tunnel: { id: "t1", online: true, lastError: "" } });
    await nextHomePoll(page);
    await t.until(async () => (await tip()) === `复制公网联机地址 ${PUB}`, "连上以后换回公网地址", 6000);

    await t.state({ tunnel: FAIL });
    page = await t.open(`#/inst/${encodeURIComponent(NAME)}/console`, { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".in-addr .k-btn-ico");
    const head = () => page.evaluate(() => [document.querySelector(".in-addr-v").textContent, document.querySelector(".in-addr .k-btn-ico").getAttribute("aria-label")]);
    t.eq(await head(), [LAN, "复制局域网联机地址"], "没连上：详情页页头也是局域网地址");
    await t.state({ tunnel: { id: "t1", online: true, lastError: "" } });
    await page.clock.fastForward(3000);
    await t.until(async () => (await head())[0] === PUB, "连上以后页头换回公网地址", 6000);
  },

  "公网地址只在隧道连上时给：停着、正在连、没连上时，首页卡片和详情页页头给局域网地址，联机页不显示也不能复制，设置页停着的注明「上次」": async t => {
    const NAME = "生存服 · 朋友", PUB = "cn-sz-bgp-1.openfrp.top:23456", LAN = "192.168.1.23:25565";
    const EXIT = "frpc 意外退出（退出码 1），检查凭据和隧道 ID，或者点「日志」看 frpc 的输出";
    // settings：设置页那一行的地址、「上次」标签和复制键
    for (const [what, tunnel, pub, state, settings] of [
      ["意外退出", { running: false, lastError: EXIT }, false, "连接失败", ["—", false, false]],
      ["没启动起来", { running: false, lastError: "启动失败：没有找到 frpc" }, false, "连接失败", ["—", false, false]],
      ["停着", { running: false, lastError: "" }, false, "已停止", [PUB, true, true]],
      ["正在连", { running: true, online: false, lastError: "" }, false, "连接中", ["—", false, false]],
      ["连上了", { running: true, online: true, lastError: "" }, true, "运行中", [PUB, false, true]],
      ["连着、记过本机没开的错", { running: true, online: true, lastError: "[mc] connect to local service [127.0.0.1:25565] error: refused" }, true, "运行中", [PUB, false, true]],
    ]) {
      await t.state({ tunnel: { id: "t1", ...tunnel } });
      const home = await t.open("#/");
      await waitReady(home);
      t.eq(await home.getAttribute(`.hm-lc[data-inst="${NAME}"] .hm-act-copy`, "data-tip"), pub ? `复制公网联机地址 ${PUB}` : `复制局域网联机地址 ${LAN}`, `${what}：首页卡片`);
      const page = await t.open(`#/inst/${encodeURIComponent(NAME)}/net`);
      await page.waitForSelector(".nt-bound .nt-card");
      t.eq(await page.evaluate(() => [document.querySelector(".in-addr-v").textContent, document.querySelector(".in-addr .k-btn-ico").getAttribute("aria-label")]),
        pub ? [PUB, "复制公网联机地址"] : [LAN, "复制局域网联机地址"], `${what}：详情页页头`);
      t.eq(await page.evaluate(() => {
        const card = document.querySelector(".nt-bound .nt-card"), bar = card.querySelector(".nt-err-bar");
        return [card.querySelector(".nt-addr-val").textContent, !!card.querySelector(".nt-copy-slot .k-btn-ico"), card.querySelector(".nt-st").textContent, bar.hidden ? "" : bar.querySelector(".nt-err-txt").textContent];
      }), [pub ? PUB : "启动后显示公网地址", pub, state, tunnel.lastError], `${what}：联机页的地址、复制键、状态和红条`);
      const list = await t.open("#/settings/tunnels");
      await list.waitForSelector('.stn-row[data-t="t1"] .stn-ra');
      t.eq(await list.evaluate(() => {
        const cell = document.querySelector('.stn-row[data-t="t1"] .stn-ra');
        return [cell.querySelector(".stn-ad, .stn-na").textContent, !!cell.querySelector(".stn-tag"), !!cell.querySelector('[data-a="copy"]')];
      }), settings, `${what}：设置页的地址、「上次」和复制键`);
    }
  },

  "自建 frps 停着、重连或失败时不给旧地址，连上以后才给公网地址": async t => {
    const name = "生存服 · 朋友", pub = "[2001:db8::1]:30001", lan = "192.168.1.23:25565";
    const tun = { id: "self", provider: "custom", boundInstance: name, purpose: "game", localPort: 25565,
      remotePort: 30001, running: false, online: false, autoStart: true, publicAddr: pub };
    await t.state({ tunnels: [tun] });
    const page = await t.open("#/");
    await waitReady(page);
    const copy = page.locator(`.hm-lc[data-inst="${name}"] .hm-act-copy`);
    t.eq(await copy.getAttribute("data-tip"), `复制局域网联机地址 ${lan}`, "停着时不复制上次的公网地址");
    await t.state({ tunnel: { id: tun.id, running: true, online: true } });
    await t.until(async () => (await copy.getAttribute("data-tip")) === `复制公网联机地址 ${pub}`, "连上以后复制公网地址", 6000);
    await t.state({ tunnel: { id: tun.id, running: true, online: false } });
    await t.until(async () => (await copy.getAttribute("data-tip")) === `复制局域网联机地址 ${lan}`, "重连期间不复制上次的公网地址", 6000);
    await t.state({ tunnel: { id: tun.id, running: false, lastError: "start error: port unavailable" } });
    const detail = await t.open(`#/inst/${encodeURIComponent(name)}/net`);
    t.eq(await detail.textContent(".in-addr-v"), lan, "试连失败并停止后，页头不显示上次的地址");
    await t.state({ tunnel: { id: tun.id, running: true, online: true, lastError: "" } });
    await t.until(async () => (await detail.textContent(".in-addr-v")) === pub, "成功后恢复公网地址", 6000);
  },

  "首页备份文件夹：优先按字段提示，兼容旧响应的状态码和原文": async t => {
    t.allowStatus(400, 404, 409, 500);
    let reply;
    const page = await t.open("#/", {
      setup: ctx => ctx.route("**/api/openpath", r => r.fulfill(reply)),
    });
    await waitReady(page);
    for (const [status, error, dirMissing, mild] of [
      [409, "unavailable", true, true],
      [400, "文件夹不存在", false, false],
      [404, "unavailable", undefined, true],
      [500, "no such file", undefined, true],
      [500, "读取失败", undefined, false],
    ]) {
      reply = { status, json: { ok: false, error, dirMissing } };
      await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
      await page.click('#menus .k-menu-it:has-text("备份")');
      await page.waitForSelector("#toasts .k-toast-msg");
      const text = await page.textContent("#toasts .k-toast-msg");
      if (mild) t.eq(text, "还没有创建过备份，备份文件夹尚未生成", "未创建备份");
      else t.ok(text.startsWith("无法打开文件夹"), "其他错误仍进入报错提示：" + text);
      t.eq(await page.locator("#toasts .k-toast.is-err").count(), mild ? 0 : 1, "提示类型");
      await page.evaluate(async () => (await import("./js/kit/toast.js")).clearToasts());
      await page.waitForSelector("#toasts .k-toast", { state: "detached" });
    }
  },

  "大卡更多菜单打开文件夹（本机 / 备份未建提示 / 局域网全置灰）及隧道出错静默降级": async t => {
    // 1) 本机 + 隧道 503 故障：首页不阻断，打开文件夹菜单按核心列子目录并调 /opendir 与 /openpath
    await t.state({ tunnelsLoadFail: "corrupt" });
    let failBackup = false;
    const page = await t.open("#/", {
      theme: "dark",
      setup: async ctx => {
        await ctx.route("**/api/openpath", r => {
          if (failBackup) {
            return r.fulfill({ status: 400, contentType: "application/json", body: JSON.stringify({ ok: false, error: "文件夹不存在" }) });
          }
          return r.continue();
        });
      },
    });
    await waitReady(page);

    await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
    await page.waitForSelector("#menus .k-menu");
    const forgeLabels = await page.$$eval("#menus .k-menu-it .k-menu-lbl", els => els.map(e => e.textContent));
    t.eq(forgeLabels, ["服务器文件夹", "模组", "存档", "日志", "崩溃报告", "备份", "删除服务器…"], "Forge 核心文件夹菜单项与删除项");
    await page.click('#menus .k-menu-it:has-text("模组")');
    await t.until(() => t.mock.state.lastOpenDir && t.mock.state.lastOpenDir.sub === "mods", "点击模组应调 opendir?sub=mods");

    await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
    await page.waitForSelector("#menus .k-menu");
    await page.click('#menus .k-menu-it:has-text("备份")');
    await t.until(() => t.mock.state.lastOpenPath === "D:\\MineDeck\\backups\\机械动力整合包", "点击备份应调 /api/openpath");

    // 备份目录未建时温和提示
    failBackup = true;
    await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
    await page.waitForSelector("#menus .k-menu");
    await page.click('#menus .k-menu-it:has-text("备份")');
    await page.waitForSelector("#toasts .k-toast");
    t.ok((await page.textContent("#toasts .k-toast-msg")).includes("还没有创建过备份"), "备份目录未建时应温和提示");
    t.eq(await page.$eval("#toasts .k-toast", el => el.classList.contains("is-err")), false, "备份未建应为温和提示而非报错红条");

    // 2) 局域网（local: false）：不调 /api/creating-leftovers 免 403，文件夹菜单项全部置灰，损坏小块按钮置灰
    await t.state({
      local: false,
      tunnelsLoadFail: "",
      brokenInstances: [{ id: "__broken__:lan-bad", folder: "lan-bad", reason: "缺少 name" }],
    });
    let leftoverCalls = 0;
    const lanPage = await t.open("#/", {
      theme: "dark",
      setup: async ctx => {
        await ctx.route("**/api/creating-leftovers", r => {
          leftoverCalls++;
          return r.continue();
        });
      },
    });
    await waitReady(lanPage);
    t.eq(leftoverCalls, 0, "局域网模式不应调用 /api/creating-leftovers");
    const brokenLanBtn = await lanPage.$eval(".hm-rc.is-broken .hm-rc-act", el => ({
      dis: el.getAttribute("aria-disabled"),
      tip: el.dataset.tip,
    }));
    t.eq(brokenLanBtn, { dis: "true", tip: "请到运行 MineDeck 的电脑上打开这个文件夹" }, "局域网下损坏小块文件夹按钮应置灰提示到主机");

    await lanPage.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
    await lanPage.waitForSelector("#menus .k-menu");
    const folderDis = await lanPage.$$eval("#menus .k-menu-it:not(.is-danger)", els => els.every(e => e.getAttribute("aria-disabled") === "true" && !!e.dataset.tip));
    t.eq(folderDis, true, "局域网下打开文件夹分组应全置灰并带原因提示");

    assertOnlyExpectedHttpErrors(t, /503 \(Service Unavailable\)|400 \(Bad Request\)/);
  },

  "方案 1 删除服务器弹窗（运行中置灰、无开关、接管服黄字、点击与回车拦停晃动、输对删 ?files=1）": async t => {
    await t.state({ inst: { name: "机械动力整合包", adopted: true } });
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);

    // 1) 运行中服务器：「删除服务器…」置灰并说明原因
    await page.click('.hm-lc[data-inst="生存服 · 朋友"] .hm-more');
    await page.waitForSelector("#menus .k-menu");
    const runDel = await page.$eval('#menus .k-menu-it:has-text("删除服务器…")', el => ({
      dis: el.getAttribute("aria-disabled"),
      tip: el.dataset.tip,
    }));
    t.eq(runDel, { dis: "true", tip: "请先停止服务器再删除" }, "运行中服务器删除项应置灰写明原因");
    await page.keyboard.press("Escape");

    await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-pin');

    // 2) 停机接管服：打开方案 1 删除弹窗
    await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
    await page.waitForSelector("#menus .k-menu");
    await page.click('#menus .k-menu-it:has-text("删除服务器…")');
    await page.waitForSelector("#dialogs .k-dlg");

    const initDlg = await page.evaluate(() => {
      const dlg = document.querySelector("#dialogs .k-dlg");
      const okBtn = dlg.querySelector('[data-key="ok"]');
      return {
        title: dlg.querySelector(".k-dlg-title").textContent,
        body: dlg.querySelector(".k-dlg-body").textContent,
        path: dlg.querySelector(".hm-pathf").textContent.trim(),
        warn: dlg.querySelector(".k-dlg-warn")?.textContent.trim() || "",
        switches: dlg.querySelectorAll('[role="switch"]').length,
        hasRemoveOnlyText: dlg.textContent.includes("移出列表"),
        okLabel: okBtn.textContent.trim(),
        okDis: okBtn.getAttribute("aria-disabled"),
        okTip: okBtn.dataset.tip,
        focusedKey: document.activeElement.dataset.key || "",
      };
    });
    t.eq(initDlg.title, "删除「机械动力整合包」和它的文件夹？", "方案 1 标题");
    t.ok(initDlg.body.includes("文件夹和里面的存档会一起删掉，无法恢复"), "方案 1 正文：" + initDlg.body);
    t.eq(initDlg.path, "D:\\MineDeck\\servers\\create-pack", "展示等宽路径");
    t.eq(initDlg.warn, "这台是接管进来的，删掉的是你原来的那个文件夹", "接管服黄色警告条");
    t.eq([initDlg.switches, initDlg.hasRemoveOnlyText], [0, false], "方案 1 无开关、无移出列表模式");
    t.eq([initDlg.okLabel, initDlg.okDis, initDlg.okTip, initDlg.focusedKey],
      ["删除服务器和文件夹", "true", "输入的服务器名对上了才能删", "cancel"], "主键初始中性灰且默认聚焦取消");

    // 3) 输错名字点击主键与按回车：均拦下、标红提示「服务器名对不上」、聚焦输入框
    await page.fill("#dialogs .k-field-in", "错的名字");
    const okBox = await page.locator('#dialogs [data-key="ok"]').boundingBox();
    await page.mouse.click(okBox.x + okBox.width / 2, okBox.y + okBox.height / 2);
    const badState = await page.evaluate(() => ({
      isBad: document.querySelector("#dialogs .k-field").classList.contains("is-bad"),
      msg: document.querySelector("#dialogs .k-field-lmsg").textContent.trim(),
      focusedIn: document.activeElement.classList.contains("k-field-in"),
      stillOpen: !!document.querySelector("#dialogs .k-dlg"),
    }));
    t.eq(badState, { isBad: true, msg: "服务器名对不上", focusedIn: true, stillOpen: true }, "点击中性灰主键应拦下并标红聚焦");

    await page.fill("#dialogs .k-field-in", "还不对");
    await page.keyboard.press("Enter");
    t.eq(await page.$eval("#dialogs .k-field-lmsg", el => el.textContent.trim()), "服务器名对不上", "按回车也应拦下标红");

    // 4) 输对名字：主键恢复可点（去掉 aria-disabled），回车提交 DELETE ?files=1 并清收藏
    await page.fill("#dialogs .k-field-in", "机械动力整合包");
    t.eq(await page.$eval('#dialogs [data-key="ok"]', el => el.getAttribute("aria-disabled")), null, "输对名字后主键恢复实底红");
    await page.keyboard.press("Enter");
    await t.until(async () => !(await page.$("#dialogs .k-dlg")), "删除成功后关闭弹窗");
    t.eq(t.mock.state.lastDelete, { inst: "机械动力整合包", files: true }, "应始终带 files=1 彻底删除");
    t.eq(await page.$('.hm-lc[data-inst="机械动力整合包"]'), null, "列表刷新后移除该服务器");
    t.eq(await page.evaluate(() => JSON.parse(localStorage.getItem("amh_pins") || "[]")), [], "删除后应清理该服务器收藏");
  },

  "B2-15 未装文件/缺 Java/上次启动失败警告与 B2-03 爱心/外挂标签/赞赏弹窗/zoom 缩放": async t => {
    await t.state({
      inst: { name: "机械动力整合包", javaMissing: true, lastStartError: "端口 25566 被占用" },
    });
    const page = await openNavHarness(t, "#/", { theme: "dark" });
    await waitReady(page);

    // B2-15 + javaMissing + lastStartError 标记
    const badges = await page.evaluate(() => {
      const card = document.querySelector('.hm-lc[data-inst="机械动力整合包"]');
      return {
        pending: card.querySelector(".hm-warn-badge.is-pending")?.textContent.trim(),
        pendingTip: card.querySelector(".hm-warn-badge.is-pending")?.dataset.tip,
        hasJava: !!card.querySelector(".hm-warn-badge.is-java"),
        errTip: card.querySelector(".hm-warn-badge.is-err")?.dataset.tip,
      };
    });
    t.eq(badges, {
      pending: "3",
      pendingTip: "整合包中有 3 个文件未装上，点击进入详情页处理",
      hasJava: true,
      errTip: "上次未能启动：端口 25566 被占用",
    }, "未装文件 / 缺 Java / 上次启动失败警告标记");

    // B2-03：外挂标签和弯曲虚线初始存在；点爱心打开赞赏浮层
    await page.waitForSelector(".hm-tipcall");
    const arrowLen = await page.$eval(".hm-tipline .hm-tl", el => (el.getAttribute("d") || "").length);
    t.ok(arrowLen > 10, "弯曲虚线箭头路径应已计算");

    await page.click(".hm-tipme");
    await page.waitForSelector(".hm-spm:not([hidden])");
    const spInfo = await page.evaluate(() => ({
      mainLabels: [...document.querySelectorAll(".hm-qb")].map(e => [e.textContent.trim(), Math.round(e.getBoundingClientRect().width), Math.round(e.getBoundingClientRect().height)]),
      amtLabels: [...document.querySelectorAll(".hm-qa")].map(e => e.textContent.trim()),
      callHidden: document.querySelector(".hm-hd").classList.contains("is-overlay-open"),
    }));
    t.eq(spInfo.mainLabels, [["支付宝", 136, 136], ["微信", 136, 136]], "赞赏上行两个 136×136 按钮");
    t.eq(spInfo.amtLabels, ["9.9", "33", "99", "299", "520"], "赞赏下行按金额数值从小到大排序");
    t.eq(spInfo.callHidden, true, "赞赏浮层打开时外挂标签淡出隐藏");

    // 点按钮放大原图，再按两次 Esc 逐层关闭（大图 -> 赞赏浮层）
    await page.click('.hm-qa[data-qr="33.jpg"]');
    await page.waitForSelector(".hm-spz .hm-zimg");
    await t.until(() => page.$eval(".hm-spz img.hm-zimg", img => img.complete && img.naturalWidth > 0), "收款码图片应成功加载");
    await page.keyboard.press("Escape");
    await t.until(async () => !(await page.$(".hm-spz")), "第一次 Esc 应只关大图");
    t.eq(await page.$eval(".hm-spm", el => el.hidden), false, "第一次 Esc 后赞赏浮层应仍开着");
    await page.keyboard.press("Escape");
    await t.until(() => page.$eval(".hm-spm", el => el.hidden), "第二次 Esc 应关掉赞赏浮层");

    // 点外挂标签 ×：记住 amh_donate_tip_off=1，刷新不再出现；设 amh_heart_hop=0 爱心不跳
    await page.click(".hm-tipcall-x");
    await t.until(async () => !(await page.$(".hm-tipcall")), "点 × 应移除外挂标签");
    t.eq(await page.evaluate(() => localStorage.getItem("amh_donate_tip_off")), "1", "应持久化 amh_donate_tip_off=1");
    await page.evaluate(() => localStorage.setItem("amh_heart_hop", "0"));
    await page.reload();
    await waitReady(page);
    t.eq(await page.$(".hm-tipcall"), null, "刷新后不再出现外挂标签");
    t.eq(await page.$eval(".hm-tipme", el => el.classList.contains("is-no-hop")), true, "amh_heart_hop=0 时爱心不跳");

    // 点未装文件标记跳详情页，且离开页面时清理弹层
    await page.click(".hm-tipme");
    await page.waitForSelector(".hm-spm:not([hidden])");
    await page.evaluate(() => window.NAV.go("/inst/机械动力整合包/console"));
    await page.waitForFunction(() => location.hash.includes("/console"));
    t.eq(await page.$(".hm-spm"), null, "离开首页时应清理赞赏浮层");

    // zoom=0.8（1024×640）下外挂标签箭头定位与图片丢失占位
    const zPage = await t.open("#/", {
      theme: "dark",
      viewport: { width: 1024, height: 640 },
      setup: async ctx => {
        await ctx.route("**/img/donate/99.jpg", r => r.fulfill({ status: 404, body: "" }));
      },
    });
    await waitReady(zPage);
    await zPage.waitForSelector(".hm-tipcall");
    const zoomArrow = await zPage.evaluate(() => {
      const heart = document.querySelector(".hm-tipme").getBoundingClientRect();
      const call = document.querySelector(".hm-tipcall").getBoundingClientRect();
      const k = document.body.getBoundingClientRect().width / document.body.offsetWidth;
      return {
        k: Math.round(k * 100) / 100,
        gapCss: Math.round((call.left - heart.right) / k),
      };
    });
    t.eq(zoomArrow.k, 0.8, "1024×640 缩放比应为 0.8");
    t.ok(Math.abs(zoomArrow.gapCss - 64) <= 2, `zoom=0.8 下外挂标签应位于爱心右 64 设计像素处，实际 ${zoomArrow.gapCss}`);

    await zPage.click(".hm-tipme");
    await zPage.waitForSelector(".hm-spm:not([hidden])");
    await zPage.click('.hm-qa[data-qr="99.jpg"]');
    await zPage.waitForSelector(".hm-spz .hm-qph");
    t.eq(await zPage.textContent(".hm-spz .hm-qph"), "99.jpg", "图片丢失应退回文件名占位");
    assertOnlyExpectedHttpErrors(t, /404 \(Not Found\)/);
  },

  "B2-07 顶部提示胶囊三栏（后台任务 / 未建完文件夹 / 重名文件夹）与损坏配置只读小块": async t => {
    await t.state({
      taskList: [
        { id: "t-done", title: "创建服务器 旧服", ended: true, error: "" },
        { id: "t-cancel", title: "创建服务器 取消服", ended: true, cancelled: true, error: "已取消，没有创建服务器" },
        { id: "t-warn", title: "接管服务器 提示服", ended: true, error: "", warnings: [{ kind: "java-req", title: "Java 提示" }] },
        { id: "t-fail", title: "创建服务器 失败服", ended: true, error: "下载超时" },
        { id: "t-pend", title: "导入整合包 匠魂", ended: true, error: "", pending: [{ id: "p1", path: "mods/a.jar", reason: "cf", note: "缺 Key", options: ["skip"] }] },
        { id: "t-run", title: "导入整合包 机械动力", ended: false, label: "下载整合包文件" },
      ],
      creatingLeftovers: [
        { id: "1/survival-2", name: "survival-2", root: "D:\\MineDeck\\servers", hasWorld: true },
      ],
      duplicateDirs: [
        { dir: "D:\\MineDeck\\servers\\dup-1", name: "生存服 · 朋友", keptDir: "D:\\MineDeck\\servers\\server-20261020-2130" },
      ],
      brokenInstances: [
        { id: "__broken__:old-bad", folder: "old-bad", reason: "JSON 格式有误" },
      ],
    });

    const page = await openNavHarness(t, "#/", { theme: "dark" });
    await waitReady(page);

    // 1) 损坏配置只读小块排在「其他」最前面，本机点文件夹调 opendir
    const firstRest = await page.$eval(".hm-rest > :first-child", el => ({
      broken: el.classList.contains("is-broken"),
      name: el.querySelector(".hm-rc-nm").textContent,
      meta: el.querySelector(".hm-rc-meta").textContent,
      tip: el.dataset.tip,
    }));
    t.eq([firstRest.broken, firstRest.name, firstRest.meta], [true, "old-bad", "设置文件无法读取"], "损坏小块应排在「其他」首位");
    t.ok(firstRest.tip.includes("JSON 格式有误"), "损坏小块悬停原因");
    t.ok(firstRest.tip.includes("修复设置文件并重启 MineDeck") && firstRest.tip.includes("不能恢复服务器") &&
      firstRest.tip.includes("其余服务器文件仍在原处"), "区分修复与删除设置文件的后果");
    await page.click(".hm-rc.is-broken .hm-rc-act");
    await t.until(() => t.mock.state.lastOpenDir && t.mock.state.lastOpenDir.inst === "__broken__:old-bad", "损坏小块打开文件夹应调 opendir");

    // 2) 顶部提示胶囊文案：1 个任务进行中 + 5 项待处理
    await page.waitForSelector(".hm-ntc:not([hidden])");
    const pillText = await page.textContent(".hm-ntc");
    t.ok(pillText.includes("1 个任务进行中") && pillText.includes("5 项待处理"), "提示胶囊摘要：" + pillText);

    // 点开三栏浮层
    await page.click(".hm-ntc");
    await page.waitForSelector("#menus .hm-npanel");
    const panelInfo = await page.evaluate(() => {
      const p = document.querySelector("#menus .hm-npanel");
      return {
        w: Math.round(p.getBoundingClientRect().width),
        visibleTaskIds: [...p.querySelectorAll(".hm-ncol-tasks .hm-nrow")].map(e => e.dataset.taskId),
        foldText: p.querySelector(".hm-nfold")?.textContent.trim() || "",
        pendGoAccent: !!p.querySelector('[data-task-id="t-pend"] .hm-nbtn.is-go'),
        leftText: p.querySelector(".hm-ncol-left .hm-nrow-s").textContent.trim(),
        dupText: p.querySelector(".hm-ncol-dups .hm-nrow-s").textContent.trim(),
      };
    });
    t.eq(panelInfo.w, 460, "提示浮层宽 460px");
    t.eq(panelInfo.visibleTaskIds, ["t-run", "t-pend", "t-fail", "t-warn"], "任务分组顺序与过滤");
    t.eq(panelInfo.pendGoAccent, true, "有待处理文件的任务「前往处理」应为强调色");
    t.ok(panelInfo.foldText.includes("另外 2 个已结束的任务（1 个已完成，1 个已取消）"), "折叠行文案：" + panelInfo.foldText);
    t.ok(panelInfo.leftText.includes("含存档文件 · D:\\MineDeck\\servers"), "未建完文件夹说明：" + panelInfo.leftText);
    t.ok(panelInfo.dupText.includes("与「生存服 · 朋友」重名"), "重名文件夹说明：" + panelInfo.dupText);

    // 展开再收起折叠任务
    await page.click("#menus .hm-nfold");
    await t.until(async () => (await page.$$("#menus .hm-nrow.is-folded")).length === 2, "展开折叠应显示 2 条已结束任务");
    await page.click("#menus .hm-nfold");
    await t.until(async () => (await page.$$("#menus .hm-nrow.is-folded")).length === 0, "再点应收起折叠任务");

    // 收起一条失败任务进折叠行
    await page.click('#menus [data-hide-task="t-fail"]');
    await t.until(async () => !(await page.$('#menus [data-task-id="t-fail"]')), "点 × 应将失败任务收起");
    await t.until(async () => (await page.textContent("#menus .hm-nfold")).includes("另外 3 个已结束的任务（1 个已完成，1 个已取消，1 个失败）"), "折叠计数与顺序");

    // 删除未建完文件夹：弹确认框、确认调 discard、无成功 toast
    await page.click('#menus [data-leftover-id="1/survival-2"] .hm-ndel');
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg-title")).includes("survival-2"), "未建完确认框点名文件夹");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => (t.mock.state.creatingLeftovers || []).length === 0, "确认删除后后端应移除该未建完文件夹");
    t.eq(await page.$$eval("#toasts .k-toast", els => els.length), 0, "删除未建完文件夹成功不应弹 toast");

    // 点击任务跳转 /task/:id
    await page.click(".hm-ntc");
    await page.waitForSelector("#menus .hm-npanel");
    await page.click('#menus [data-task-id="t-run"] .hm-nbtn');
    await page.waitForFunction(() => location.hash === "#/task/t-run");
  },

  "B2-07 已取消的任务带着告警也不算「已完成，含提示」，和不带告警的一样折进已结束": async t => {
    await t.state({
      taskList: [
        { id: "t-cancel", title: "创建服务器 取消服", ended: true, cancelled: true, error: "已取消，没有创建服务器" },
        {
          id: "t-cancel-warn", title: "导入服务端 取消服（forge 1.20.1）", ended: true, cancelled: true, error: "已取消，没有创建服务器",
          warnings: [{ kind: "whitelist-uuid", title: "1 位白名单玩家未查到正版 UUID" }],
        },
        { id: "t-warn", title: "接管服务器 提示服", ended: true, error: "", warnings: [{ kind: "java-req", title: "Java 提示" }] },
      ],
    });
    const page = await openNavHarness(t, "#/", { theme: "dark" });
    await waitReady(page);
    await page.waitForSelector(".hm-ntc:not([hidden])");
    const pillText = await page.textContent(".hm-ntc");
    t.ok(pillText.includes("1 项待处理"), "只有没取消的那条提示任务算待处理：" + pillText);

    await page.click(".hm-ntc");
    await page.waitForSelector("#menus .hm-npanel");
    t.eq(await page.$$eval("#menus .hm-ncol-tasks .hm-nrow", els => els.map(e => e.dataset.taskId)), ["t-warn"], "已取消的两条都不在待处理里");
    const foldText = await page.textContent("#menus .hm-nfold");
    t.ok(foldText.includes("另外 2 个已取消的任务"), "已取消的两条都折进已结束：" + foldText);
  },

  "3 秒轮询数据不变绝不重绘 DOM（保留卡片节点引用与搜索框焦点）": async t => {
    const page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await waitReady(page);
    await page.focus(".hm-find-in");
    await page.evaluate(() => {
      window.__cardRef = document.querySelector(".hm-lc");
      window.__mutations = 0;
      window.__obs = new MutationObserver(() => { window.__mutations++; });
      window.__obs.observe(document.querySelector(".hm-live"), { childList: true, subtree: true, characterData: true, attributes: true });
    });
    await nextHomePoll(page);
    const res = await page.evaluate(() => {
      window.__obs.disconnect();
      return {
        sameCard: document.querySelector(".hm-lc") === window.__cardRef,
        mutations: window.__mutations,
        stillFocused: document.activeElement.classList.contains("hm-find-in"),
      };
    });
    t.eq(res, { sameCard: true, mutations: 0, stillFocused: true }, "轮询数据未变时绝不应重绘 DOM 或丢焦点");
  },

  // 阶段 2 复审（11-30）：真后端运行中 uptimeSec、totalUptimeSec 每秒在涨，以前整排重建，焦点、开着的菜单、复制键的对勾都会丢
  "运行时间、在线人数在涨：卡片节点复用、只改那几个字，焦点、开着的菜单和复制键的对勾都留着": async t => {
    const page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await waitReady(page);
    const card = '.hm-lc[data-inst="生存服 · 朋友"]';
    const stats = () => page.$$eval(`${card} .hm-stats-v`, els => els.map(e => e.textContent.trim()));
    t.eq(await stats(), ["3/20", "2:13"], "运行中的大卡：在线人数与运行时间");
    await page.evaluate(sel => { window.__card = document.querySelector(sel); }, card);

    // 1) 键盘焦点停在卡片里的「停止」键上时，人数和秒数涨了
    await page.focus(`${card} .hm-act-btn.k-btn-sdg`);
    await t.state({ inst: { name: "生存服 · 朋友", uptimeSec: 7980 + 120, totalUptimeSec: 460800 + 120, onlineCount: 4 } });
    await nextHomePoll(page);
    await t.until(async () => (await stats()).join() === "4/20,2:15", "轮询以后在线人数、运行时间应就地更新");
    t.eq(await page.evaluate(sel => ({
      same: document.querySelector(sel) === window.__card,
      focus: document.activeElement === document.querySelector(sel + " .hm-act-btn.k-btn-sdg"),
    }), card), { same: true, focus: true }, "卡片节点不换、焦点还在「停止」键上");

    // 2) 「···」菜单开着时秒数又涨了：菜单还开着，锚点还是同一颗键
    await page.click(`${card} .hm-more`);
    await page.waitForSelector("#menus .k-menu");
    await t.state({ inst: { name: "生存服 · 朋友", uptimeSec: 7980 + 180, totalUptimeSec: 460800 + 180 } });
    await nextHomePoll(page);
    await t.until(async () => (await stats())[1] === "2:16", "菜单开着时运行时间照样更新");
    t.eq(await page.evaluate(sel => ({
      menu: !!document.querySelector("#menus .k-menu:not(.is-leave)"),
      expanded: document.querySelector(sel + " .hm-more").getAttribute("aria-expanded"),
      same: document.querySelector(sel) === window.__card,
    }), card), { menu: true, expanded: "true", same: true }, "开着的菜单不被轮询打断");
    await page.keyboard.press("Escape");

    // 3) 复制以后秒数又涨：复制键还是同一个节点（对勾的 1.2 秒计时挂在它身上，以前整排重建时新键上没有勾）
    await page.evaluate(sel => {
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async () => {} } });
      window.__copyBtn = document.querySelector(sel + " .hm-act-copy");
    }, card);
    await page.click(`${card} .hm-act-copy`);
    await t.until(() => page.$eval(`${card} .hm-act-copy`, el => el.classList.contains("is-copied")), "复制成功图标换勾");
    await t.state({ inst: { name: "生存服 · 朋友", uptimeSec: 7980 + 240, totalUptimeSec: 460800 + 240 } });
    await nextHomePoll(page);
    await t.until(async () => (await stats())[1] === "2:17", "运行时间又更新了");
    t.eq(await page.evaluate(sel => document.querySelector(sel + " .hm-act-copy") === window.__copyBtn, card), true, "复制键不被轮询换掉");
  },

  // 阶段 2 复审（11-30）：启动中的进度条以前恒为 62%、「加载存档」恒加粗，秒数在真后端上恒为 0；停止中那张卡草图里没有
  "启动中、停止中大卡：不定进度条、步骤照后端（加载存档、代理端两步）、停止中照运行中的卡": async t => {
    await t.state({ inst: { name: "群组代理", status: "starting", uptimeSec: 3 } });
    const page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await waitReady(page);
    const steps = name => page.$eval(`.hm-lc[data-inst="${name}"] .hm-steps`, el => ({
      text: el.textContent.replace(/\s+/g, ""),
      bold: [...el.querySelectorAll(".is-cur")].map(b => b.textContent),
      ck: !!el.querySelector(".hm-steps-done .hm-steps-ck"),
    }));
    t.eq(await steps("原版快照测试"), { text: "准备Java·加载存档·就绪12秒", bold: ["加载存档"], ck: true }, "开始加载存档以后「加载存档」加粗，「准备 Java」打勾");
    t.eq(await steps("群组代理"), { text: "准备Java·就绪3秒", bold: [], ck: true }, "代理端没有存档这一步");
    t.eq(await page.$eval('.hm-lc[data-inst="原版快照测试"] .hm-bar i', el => getComputedStyle(el).animationName), "hm-bar-run", "进度条是来回走的不定进度");

    // 还没开始加载存档、秒数在走
    await t.state({ inst: { name: "原版快照测试", startStep: "", uptimeSec: 20 } });
    await nextHomePoll(page);
    await t.until(async () => (await steps("原版快照测试")).text.endsWith("20秒"), "启动秒数照后端更新", 8000);
    t.eq((await steps("原版快照测试")).bold, [], "还没开始加载存档时不加粗");
    // 走到加载存档：就地标出来，不为它重建卡片
    await page.evaluate(() => { window.__bootCard = document.querySelector('.hm-lc[data-inst="原版快照测试"]'); });
    await t.state({ inst: { name: "原版快照测试", startStep: "world", uptimeSec: 26 } });
    await nextHomePoll(page);
    await t.until(async () => (await steps("原版快照测试")).bold.join() === "加载存档", "开始加载存档以后就地加粗", 8000);
    t.eq(await page.evaluate(() => document.querySelector('.hm-lc[data-inst="原版快照测试"]') === window.__bootCard), true, "走到加载存档不重建卡片");

    // 停止中：照运行中那张卡画，状态写「停止中」，停止键灰着
    const sel = '.hm-lc[data-inst="生存服 · 朋友"]';
    await t.state({ inst: { name: "生存服 · 朋友", status: "stopping" } });
    await nextHomePoll(page);
    await t.until(async () => (await page.$eval(`${sel} .hm-stbr`, el => el.textContent.trim())) === "停止中", "状态胶囊写「停止中」", 8000);
    t.eq(await page.evaluate(s => {
      const c = document.querySelector(s);
      const stop = c.querySelector(".hm-act-btn.k-btn-sdg");
      return {
        keys: [...c.querySelectorAll(".hm-stats-k")].map(e => e.textContent),
        vals: [...c.querySelectorAll(".hm-stats-v")].map(e => e.textContent.trim()),
        boot: !!c.querySelector(".hm-boot"),
        stop: [stop.textContent.trim(), stop.getAttribute("aria-disabled"), stop.dataset.tip],
      };
    }, sel), { keys: ["在线人数", "运行时间"], vals: ["3/20", "2:13"], boot: false, stop: ["停止", "true", "服务器正在停止中"] }, "停止中照运行中的卡画，停止键灰着");
  },

  // 阶段 2 复审（11-30）：cf-unresolved、import-pending 两类告警由界面并掉（后端 tasks.Summary 的约定）；浮层开着时不整栏重画
  "提示浮层：没装上的文件处理完了的任务并进折叠；进行中任务换下载项时只改那一行的字": async t => {
    const done = { id: "t-done-pend", title: "导入整合包 匠魂", ended: true, error: "",
      warnings: [{ kind: "import-pending", title: "3 个文件没装上" }, { kind: "cf-unresolved", title: "CurseForge 上找不到" }] };
    await t.state({ taskList: [done, { id: "t-run", title: "导入整合包 机械动力", ended: false, label: "下载整合包文件" }] });
    const page = await t.open("#/", { setup: ctx => ctx.clock.install() });
    await waitReady(page);
    await page.waitForSelector(".hm-ntc:not([hidden])");
    const pill = await page.textContent(".hm-ntc");
    t.ok(pill.includes("1 个任务进行中") && !pill.includes("待处理"), "处理完的不算待处理：" + pill);
    await page.click(".hm-ntc");
    await page.waitForSelector("#menus .hm-npanel");
    t.eq(await page.evaluate(() => ({
      ids: [...document.querySelectorAll("#menus .hm-ncol-tasks .hm-nrow")].map(e => e.dataset.taskId),
      fold: document.querySelector("#menus .hm-nfold")?.textContent.trim(),
    })), { ids: ["t-run"], fold: "另外 1 个已完成的任务" }, "只剩这两类告警的已完成任务折进折叠行");

    await page.evaluate(() => {
      window.__row = document.querySelector('#menus [data-task-id="t-run"]');
      window.__fold = document.querySelector("#menus .hm-nfold");
    });
    await t.state({ taskList: [done, { id: "t-run", title: "导入整合包 机械动力", ended: false, label: "下载模组 create-0.5.jar" }] });
    await nextHomePoll(page);
    await t.until(() => page.evaluate(() => document.querySelector('#menus [data-task-id="t-run"] .hm-nrow-s')?.textContent === "下载模组 create-0.5.jar"),
      "进行中任务的第二行就地更新");
    t.eq(await page.evaluate(() => [
      document.querySelector('#menus [data-task-id="t-run"]') === window.__row,
      document.querySelector("#menus .hm-nfold") === window.__fold,
    ]), [true, true], "浮层不整栏重画");
  },

  // 阶段 2 复审（11-30）：以前请求发出去以后按 Esc 能关掉弹窗，后台照删，删失败了报错挂在已经拆掉的弹窗上
  "删除服务器：删失败了报错留在框里；请求没回来时 Esc 关不掉弹窗": async t => {
    await t.state({ instDeleteFail: "文件正被占用，删不掉" });
    t.allowStatus(400); // 刻意让第一次删除失败
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);
    const openDel = async () => {
      await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-more');
      await page.waitForSelector("#menus .k-menu");
      await page.click('#menus .k-menu-it:has-text("删除服务器…")');
      await page.waitForSelector("#dialogs .k-dlg");
      await page.fill("#dialogs .k-field-in", "机械动力整合包");
      await page.keyboard.press("Enter");
    };
    const dlgCount = () => page.evaluate(() => document.querySelectorAll("#dialogs .k-mask:not(.is-leave)").length);

    // 1) 删失败：报错就在框里，框还开着；这时不忙了，Esc 能关
    await openDel();
    await page.waitForSelector("#dialogs .k-dlg-err");
    t.ok((await page.textContent("#dialogs .k-dlg-err")).includes("无法删除服务器：文件正被占用，删不掉"), "报错留在框里");
    t.eq(await dlgCount(), 1, "删失败了框还开着");
    await page.keyboard.press("Escape");
    await t.until(async () => (await dlgCount()) === 0, "不忙的时候 Esc 照常关");
    // 退场时旧框的输入框还在，再打开会选中它。
    await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });

    // 2) 请求扣着没回来：Esc 关不掉，主键写「正在删除…」；放行以后删掉、框关掉
    await t.state({ instDeleteFail: "", holdReq: [{ method: "DELETE", path: "/api/instances/机械动力整合包", once: true }] });
    await openDel();
    await t.until(() => (t.mock.state.heldReqs || []).length === 1, "删除请求已经发出、被扣着");
    await page.keyboard.press("Escape");
    await page.evaluate(() => new Promise(requestAnimationFrame));
    t.eq([await dlgCount(), (await page.textContent('#dialogs [data-key="ok"]')).trim()], [1, "正在删除…"], "请求没回来时 Esc 关不掉");
    await t.state({ releaseHold: true });
    await t.until(async () => (await dlgCount()) === 0, "删成以后框关掉");
    t.eq(t.mock.state.lastDelete, { inst: "机械动力整合包", files: true }, "照样删的是 ?files=1");
  },

  "带自定义图标的服务器在首页卡片显示 64×64 PNG 图标（补 4）": async t => {
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);
    await t.until(() => page.evaluate(() => {
      const img = document.querySelector('.hm-lc[data-inst="生存服 · 朋友"] .px-avatar.is-icon img');
      return !!(img && img.complete && img.naturalWidth === 64 && img.naturalHeight === 64);
    }), "首页卡片应成功加载 64×64 自定义图标");
    const src = await page.getAttribute('.hm-lc[data-inst="生存服 · 朋友"] .px-avatar.is-icon img', "src");
    t.ok(src && src.includes("/icon?v=") && !src.includes("token="), "首页图标地址应携带版本参数且不泄漏 token：" + src);
    t.eq(await page.locator('.hm-lc[data-inst="机械动力整合包"] .px-avatar.is-icon img').count(), 0, "无图标的服务器仍用默认像素头像");
  },

  "config.json 读不出来：提示胶囊算一项，浮层最上面一栏「全局设置」（另存了 / 没能另存），× 收起；只剩这一条时连胶囊一起收掉，回到首页又出来": async t => {
    const CFG = { kept: true, keptAs: "config.json.broken-20261206-153012" };
    await t.state({
      configBroken: CFG,
      taskList: [{ id: "t-fail", title: "创建服务器 失败服", ended: true, error: "下载超时" }],
    });
    // 夹具里 /api/app 在首页装上以后才回来：晚到的也要画上
    const page = await openNavHarness(t, "#/", { setup: ctx => ctx.clock.install() });
    await waitReady(page);
    await t.until(async () => ((await page.textContent(".hm-ntc")) || "").includes("2 项待处理"), async () => "提示胶囊应把这一条算进待处理：" + await page.textContent(".hm-ntc"));
    await page.click(".hm-ntc");
    await page.waitForSelector("#menus .hm-npanel");
    const col = await page.evaluate(() => {
      const p = document.querySelector("#menus .hm-npanel");
      const c = p.querySelector(".hm-ncol-cfg");
      const fits = el => el.scrollWidth <= el.clientWidth;
      const tt = c.querySelector(".hm-nrow-t"), ss = c.querySelector(".hm-nrow-s");
      return {
        order: [...p.querySelectorAll(".hm-ncol")].map(e => e.querySelector(".hm-ncol-h").textContent.trim()),
        t: tt.textContent, s: ss.textContent, warn: ss.classList.contains("is-warn"),
        monos: [...c.querySelectorAll(".hm-mono")].map(e => e.textContent),
        tip: c.querySelector(".hm-ncol-info").dataset.tip,
        fits: fits(tt) && fits(ss),
        hide: c.querySelector("[data-hide-cfg]").getAttribute("aria-label"),
      };
    });
    t.eq(col, {
      order: ["全局设置", "后台任务"],
      t: "config.json 无法读取，本次按默认设置运行",
      s: "原设置已另存为 config.json.broken-20261206-153012",
      warn: true,
      monos: ["config.json", "config.json.broken-20261206-153012"],
      tip: "如需用回原设置，请先关闭 MineDeck，将另存的文件修正后重命名为 config.json。在此之前，接管的服务器和其他存放位置中的服务器不会显示。\n"
        + "本次运行期间，不会按保留份数自动删除旧备份；下次启动后恢复清理，默认保留手动 10 份、定时 24 份。",
      fits: true,
      hide: "收起此提示",
    }, "「全局设置」那一栏（460 宽的浮层里两行都放得下）");

    // × 收起：那一栏划掉，别的栏留着，胶囊少算一项，浮层不关
    await page.click("#menus [data-hide-cfg]");
    await t.until(async () => !(await page.$("#menus .hm-ncol-cfg")), "点 × 应收起「全局设置」那一栏");
    t.eq(await page.$$eval("#menus .hm-ncol-h", els => els.map(e => e.textContent.trim())), ["后台任务"], "别的栏留着");
    t.ok((await page.textContent(".hm-ntc")).includes("1 项待处理"), "胶囊少算一项");
    // 3 秒轮询以后也不再出来
    await nextHomePoll(page);
    t.eq(await page.$("#menus .hm-ncol-cfg"), null, "收起以后轮询不再画回来");

    // 离开首页再回来：同收起的任务，只记在这次打开的首页里，又出来了
    await page.evaluate(() => window.NAV.go("/new"));
    await page.waitForFunction(() => location.hash === "#/new");
    await page.evaluate(() => window.NAV.go("/"));
    await waitReady(page);
    await t.until(async () => ((await page.textContent(".hm-ntc")) || "").includes("2 项待处理"), "回到首页又算上这一条");

    // 没能另存：第二行换一句、危险色；只剩这一条时点 × 连浮层带胶囊一起收掉
    await t.state({ configBroken: { kept: false }, taskList: [], empty: true });
    const page2 = await t.open("#/", { theme: "dark" });
    await page2.waitForSelector(".hm-hero");
    await page2.waitForSelector(".hm-ntc:not([hidden])");
    t.eq((await page2.textContent(".hm-ntc")).trim(), "1 项待处理", "空首页的提示胶囊只有这一项");
    await page2.click(".hm-ntc");
    await page2.waitForSelector("#menus .hm-ncol-cfg");
    t.eq(await page2.evaluate(() => {
      const ss = document.querySelector("#menus .hm-ncol-cfg .hm-nrow-s");
      return [ss.textContent, ss.classList.contains("is-bad"), document.querySelector("#menus .hm-ncol-cfg .hm-ncol-info").dataset.tip.split("\n")[0]];
    }), ["原文件未能另存，下次保存设置时将被覆盖", true, "如需保留原设置，请先关闭 MineDeck，自行复制一份 config.json。"], "没能另存时的第二行和悬停");
    await page2.click("#menus [data-hide-cfg]");
    await t.until(async () => !(await page2.$("#menus .hm-npanel")), "只剩这一条时收起以后浮层关掉");
    t.ok(await page2.$eval(".hm-ntc", el => el.hidden), "只剩这一条时收起以后胶囊也收掉");
  },

  "首页·Linux 无界面版设了公网地址：没绑隧道的卡片复制「公网联机地址」，绑了游戏隧道的照旧优先": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck", publicHost: "mc.example.com" });
    const page = await t.open("#/", { theme: "dark" });
    await waitReady(page);

    // 绑了游戏隧道的（生存服 · 朋友）照旧优先用隧道的地址
    t.eq(await page.$eval('.hm-lc[data-inst="生存服 · 朋友"] .hm-act-copy', el => el.dataset.tip),
      "复制公网联机地址 cn-sz-bgp-1.openfrp.top:23456", "绑了隧道的照旧优先用隧道地址");

    // 没绑隧道的（机械动力整合包）用公网地址
    const copy = await page.$eval('.hm-lc[data-inst="机械动力整合包"] .hm-act-copy', el => ({ label: el.getAttribute("aria-label"), tip: el.dataset.tip }));
    t.eq(copy.label, "复制公网联机地址 机械动力整合包", "键名是「复制公网联机地址」，带上是哪台");
    t.eq(copy.tip, "复制公网联机地址 mc.example.com:25566", "悬停带公网地址");

    await page.evaluate(() => {
      window.__copied = [];
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async txt => { window.__copied.push(txt); } } });
    });
    await page.click('.hm-lc[data-inst="机械动力整合包"] .hm-act-copy');
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "应复制公网地址");
    t.eq(await page.evaluate(() => window.__copied[0]), "mc.example.com:25566", "复制的是公网地址");
  },
};
