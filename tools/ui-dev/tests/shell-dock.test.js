// 底部导航胶囊（js/shell/dock.js）与向导底栏（ctx.shell）：
// 尺寸与位置、随地址高亮与回到起点、悬停提示、AI 助手显隐与回调、进向导胶囊沉浮、整像素变宽、灰着仍可点、离开自动复原、向导之间切换时胶囊一直沉着。
"use strict";

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });

// 托管多页夹具（照 router.test.js 的做法）：直接引真的 dock.js / router.js / shell.css，不在产品代码里加测试分支
const DOCK_HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>胶囊与向导夹具</title>
<link rel="stylesheet" href="../fonts/fonts.css">
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"></main>
<nav class="dock" id="dock" aria-label="主导航" hidden></nav>
<div class="wnav wnav-hidden" id="wnav" aria-label="向导操作" hidden></div>
<script type="module">
import { appInfo } from "./js/core/data.js";
import * as router from "./js/core/router.js";
import { mountDock } from "./js/shell/dock.js";
import { mountTitlebar } from "./js/shell/titlebar.js";

const pages = document.getElementById("pages");
mountTitlebar(document.getElementById("titlebar"));
const shell = mountDock({ dock: document.getElementById("dock"), wnav: document.getElementById("wnav"), pages });
window.T = {
  shell,
  go: router.go,
  current: router.current,
  appInfo,
  homeMounts: 0,
  toolboxUpdates: [],
  settingsUpdates: [],
  wizardEvents: [],
  wizardCtx: null,
};
router.start({
  el: pages,
  routes: [
    { path: "/", page: () => import("./dock-fx/home.js") },
    { path: "/inst/:name/:tab", page: () => import("./dock-fx/inst.js") },
    { path: "/toolbox/:tool?", page: () => import("./dock-fx/toolbox.js") },
    { path: "/settings/:cat?", page: () => import("./dock-fx/settings.js") },
    { path: "/new", page: () => import("./dock-fx/wizard.js") },
    { path: "/import/:kind", page: () => import("./dock-fx/import.js") },
  ],
  aliases: [],
  fallback: "/",
  shell,
  ask: async () => "save",
});
</script></body></html>`;

const FX_HOME = `export function mount(ctx) {
  window.T.homeMounts++;
  ctx.el.textContent = "首页#" + window.T.homeMounts;
}`;
const FX_INST = `export function mount(ctx) {
  ctx.el.textContent = "详情:" + ctx.params.name + "/" + ctx.params.tab;
}`;
const FX_TOOLBOX = `export function mount(ctx) {
  ctx.el.textContent = "工具箱:" + (ctx.params.tool || "home");
  return {
    update(p, o) {
      window.T.toolboxUpdates.push((p.tool || "home") + (o.again ? "!" : ""));
      ctx.el.textContent = "工具箱:" + (p.tool || "home");
    },
  };
}`;
const FX_SETTINGS = `export function mount(ctx) {
  ctx.el.textContent = "设置:" + (ctx.params.cat || "tunnels");
  return {
    update(p, o) {
      window.T.settingsUpdates.push((p.cat || "tunnels") + (o.again ? "!" : ""));
      ctx.el.textContent = "设置:" + (p.cat || "tunnels");
    },
  };
}`;
// 向导夹具页：进入时调 ctx.shell.setWizard，故意不在 unmount 里复原，验外壳自动复原
const FX_WIZARD = `export function mount(ctx) {
  window.T.wizardCtx = ctx;
  ctx.el.textContent = "向导页";
  ctx.shell.setWizard({
    back: { label: "上一步", onClick: info => window.T.wizardEvents.push(["back", info]) },
    next: { label: "下一步", icon: true, onClick: info => window.T.wizardEvents.push(["next", info]) },
    steps: { total: 4, current: 0, onSelect: i => window.T.wizardEvents.push(["step", i]) },
  });
}`;

async function dockHarness(t, hash = "#/", o = {}) {
  const page = await t.open(hash, {
    ...o,
    path: "/dock-harness.html",
    setup: async ctx => {
      await ctx.route("**/dock-harness.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: DOCK_HARNESS }));
      const mods = { "home.js": FX_HOME, "inst.js": FX_INST, "toolbox.js": FX_TOOLBOX, "settings.js": FX_SETTINGS, "wizard.js": FX_WIZARD };
      await ctx.route("**/dock-fx/*.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: mods[r.request().url().split("/").pop()] || "" }));
      if (o.setup) await o.setup(ctx);
    },
  });
  await page.waitForFunction(() => window.T && window.T.current());
  return page;
}

// 记下胶囊每一次露出来：没有 dock-sunk 就看得见、点得到，没有 inert 就聚焦得到。
// 监听属性变化，不逐帧采样：换页途中只露出一两帧的，机器忙的时候也不会漏。
const watchDock = page => page.evaluate(() => {
  const dock = document.getElementById("dock");
  window.__risen = [];
  const look = () => {
    const now = { sunk: dock.classList.contains("dock-sunk"), inert: dock.inert };
    if (!now.sunk || !now.inert) window.__risen.push(now);
  };
  new MutationObserver(look).observe(dock, { attributes: true, attributeFilter: ["class", "inert"] });
  look();
});
const risen = page => page.evaluate(() => window.__risen.splice(0));

const dockBack = page => page.evaluate(() => {
  const dock = document.getElementById("dock"), wnav = document.getElementById("wnav");
  return !dock.classList.contains("dock-sunk") && !dock.inert && wnav.inert &&
    dock.querySelector('[data-dock="home"]').classList.contains("on");
});

// 用真的新建页和导入页，从选核心页进出四个导入入口，最后退出向导
async function wizardRoundTrips(t, reducedMotion) {
  const page = await t.open("#/new", { reducedMotion });
  // 地址在新页装上时才写，向导底栏由新页调出来：两样都到了才算换完
  const arrived = hash => page.waitForFunction(want => {
    const wnav = document.getElementById("wnav");
    return location.hash === want && !!document.querySelector("#pages > .pg:not([inert])") &&
      !wnav.inert && !wnav.classList.contains("wnav-hidden");
  }, hash);
  await arrived("#/new");
  await watchDock(page);
  t.eq(await risen(page), [], "选核心页上胶囊应沉着");
  for (const kind of ["modpack", "map", "transfer", "adopt"]) {
    const hash = "#/import/" + kind;
    await page.click(`.s3-alt-link[href="${hash}"]`);
    await arrived(hash);
    t.eq(await risen(page), [], "选核心页 → " + hash + " 途中胶囊不应露出来");
    await page.click("#wnav .wbtn-back");
    await arrived("#/new");
    t.eq(await risen(page), [], hash + " → 选核心页途中胶囊不应露出来");
  }
  await page.click("#wnav .wbtn-back");
  await page.waitForFunction(() => location.hash === "#/");
  await t.until(() => dockBack(page), "退出向导回到首页后胶囊应浮回来");
}

module.exports = {
  "向导底栏：按点击区分行，六语和六档宽度下保留左右按钮与完整文字": async t => {
    const page = await dockHarness(t, "#/new", { reducedMotion: "reduce" });
    await page.waitForFunction(() => !!window.T.wizardCtx);
    const spec = require("node:fs").readFileSync(require("node:path").join(__dirname, "../../../design-system/redesign/i18n.js"), "utf8");
    const sample = key => JSON.parse(spec.match(new RegExp("^  " + key + ": (\\[.*\\]),", "m"))[1]);
    const drafts = ["previous", "create", "creating", "import", "importing"].map(sample);
    for (const width of [320, 360, 390, 768, 1024, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      const problems = await page.evaluate(async ({ drafts, width }) => {
        const root = document.documentElement;
        root.toggleAttribute("data-narrow", width < 1024);
        await document.fonts.ready;
        const bar = document.querySelector(".wnav-in");
        const back = bar.querySelector(".wbtn-back"), next = bar.querySelector(".wbtn-next");
        const dots = bar.querySelector(".wnav-dots");
        const issues = [];
        for (const [i, lang] of ["zh-CN", "en", "ja", "ko", "de", "fr"].entries()) {
          root.lang = lang;
          if (i) {
            const labels = (await import("./js/locales/" + lang + "/create.js")).default;
            drafts[0][i] = labels["create.back"];
            drafts[1][i] = labels["create.submit"];
            drafts[2][i] = labels["create.submitting"];
          }
          for (const total of [3, 4]) {
            for (const [j, labels] of drafts.slice(1).entries()) {
              for (const disabled of [false, true]) {
                window.T.wizardCtx.shell.setWizard({
                  steps: { total, current: total - 1, onSelect() {} },
                  back: { label: drafts[0][i], icon: true },
                  next: { label: labels[i], icon: false, disabled },
                });
                const a = back.getBoundingClientRect(), b = next.getBoundingClientRect(), box = bar.getBoundingClientRect();
                const hit = el => {
                  const r = el.getBoundingClientRect(), s = getComputedStyle(el, "::before");
                  return { left: r.left + (parseFloat(s.left) || 0), right: r.right - (parseFloat(s.right) || 0), bottom: r.bottom - (parseFloat(s.bottom) || 0) };
                };
                const left = hit(dots.firstChild), right = hit(dots.lastChild);
                const split = bar.classList.contains("wnav-wrap");
                const overlap = split ? left.bottom > Math.min(a.top, b.top) : left.left < a.right || right.right > b.left;
                const moved = Math.abs(a.left - box.left) > 1 || Math.abs(b.right - box.right) > 1;
                const clipped = [back, next].some(el => el.scrollWidth > el.clientWidth + 1 || el.scrollHeight > el.clientHeight + 1);
                if (overlap || moved || clipped || a.right > b.left || (width >= 768 && split) ||
                    (lang === "zh-CN" && total === 4 && j === 0 && split !== (width === 320))) {
                  issues.push({ lang, total, j, disabled, split, moved, overlap, clipped });
                }
              }
            }
          }
        }
        return issues;
      }, { drafts, width });
      t.eq(problems, [], width + " px");
    }
    // 只改窗口宽度，未再次调用 setWizard 时也要重新判断。
    await page.setViewportSize({ width: 320, height: 800 });
    await page.evaluate(() => {
      document.documentElement.setAttribute("data-narrow", "");
      window.T.wizardCtx.shell.setWizard({ next: { label: "创建服务器", icon: false } });
    });
    await page.waitForSelector(".wnav-wrap");
    await page.setViewportSize({ width: 768, height: 800 });
    await page.waitForSelector(".wnav-wrap", { state: "detached" });
  },

  "向导底栏：主键换成更宽的字时，宽度补间途中不闪成两行": async t => {
    for (const width of [360, 1280]) {
      const page = await dockHarness(t, "#/new", { viewport: { width, height: 800 } });
      await page.waitForFunction(() => !!window.T.wizardCtx);
      await page.waitForTimeout(400); // 等向导底栏升起来
      const r = await page.evaluate(async () => {
        document.documentElement.toggleAttribute("data-narrow", innerWidth < 1024);
        const bar = document.querySelector(".wnav-in"), next = bar.querySelector(".wbtn-next");
        const seen = { wrapped: 0, widths: new Set() };
        window.T.wizardCtx.shell.setWizard({ next: { label: "创建服务器", icon: false } });
        for (const end = performance.now() + 700; performance.now() < end;) {
          await new Promise(requestAnimationFrame);
          seen.widths.add(next.offsetWidth);
          if (bar.classList.contains("wnav-wrap")) seen.wrapped++;
        }
        return { wrapped: seen.wrapped, tweened: seen.widths.size > 2, label: next.textContent };
      });
      t.eq(r, { wrapped: 0, tweened: true, label: "创建服务器" }, width + " px");
      await page.close();
    }
  },

  "底部胶囊：尺寸位置（52 高、离底 18、内边距 5、40 的圆、间距 4、新建在最右）、悬停提示和页面底边 86 留白": async t => {
    const page = await t.open("#/", { theme: "dark" });
    await ready(page);
    const m = await page.evaluate(() => {
      const dock = document.getElementById("dock");
      const pg = document.querySelector("#pages > .pg");
      const dr = dock.getBoundingClientRect();
      const dcs = getComputedStyle(dock);
      const items = [...dock.querySelectorAll(".dock-item")];
      const rects = items.map(el => el.getBoundingClientRect());
      const gaps = [];
      for (let i = 1; i < rects.length; i++) gaps.push(Math.round(rects[i].left - rects[i - 1].right));
      const newBg = getComputedStyle(items[items.length - 1]).backgroundColor;
      const accentSolid = getComputedStyle(document.documentElement).getPropertyValue("--accent-solid").trim();
      const logo = dock.querySelector(".dock-home img");
      return {
        h: Math.round(dr.height),
        bottomGap: Math.round(window.innerHeight - dr.bottom),
        centerX: Math.round((dr.left + dr.right) / 2),
        pad: [dcs.paddingTop, dcs.paddingRight, dcs.paddingBottom, dcs.paddingLeft],
        blur: dcs.backdropFilter,
        order: items.map(el => el.dataset.dock),
        sizes: rects.map(r => [Math.round(r.width), Math.round(r.height)]),
        gaps,
        hasDataTip: items.some(el => el.hasAttribute("data-tip")),
        labels: items.map(el => el.getAttribute("aria-label")),
        tips: items.map(el => el.querySelector(".dock-tip")?.textContent),
        logoOk: !!(logo && logo.complete && logo.naturalWidth > 0 && Math.round(logo.getBoundingClientRect().width) === 20),
        newBg,
        accentSolid,
        solidCount: items.filter(el => getComputedStyle(el).backgroundColor === newBg).length,
        pgPadBottom: getComputedStyle(pg).paddingBottom,
        pgContentBottom: Math.round(pg.getBoundingClientRect().bottom - parseFloat(getComputedStyle(pg).paddingBottom)),
        dockTop: Math.round(dr.top),
      };
    });
    t.eq(m.h, 52, "胶囊高度应为 52");
    t.eq(m.bottomGap, 18, "胶囊离底应为 18");
    t.ok(Math.abs(m.centerX - 640) <= 1, "胶囊应水平居中：" + m.centerX);
    t.eq(m.pad, ["5px", "5px", "5px", "5px"], "半透明外壳内边距应为 5px");
    t.ok(m.blur.includes("blur("), "胶囊应带背景模糊以适配壁纸：" + m.blur);
    t.eq(m.order, ["home", "toolbox", "news", "settings", "ai", "new"], "胶囊六项顺序");
    t.eq(m.sizes, [[40, 40], [40, 40], [40, 40], [40, 40], [40, 40], [40, 40]], "每项应为 40×40 的圆");
    t.eq(m.gaps, [4, 4, 4, 4, 4], "相邻两项间距应为 4");
    t.eq(m.hasDataTip, false, "胶囊按钮不能写 data-tip，避免撞全局悬停提示");
    t.eq(m.tips, ["服务器", "工具箱", "资讯", "设置", "AI 助手", "新建服务器"], "悬停提示文案");
    t.eq(m.logoOk, true, "主页按钮应显示 20×20 应用图标");
    t.eq(m.solidCount, 1, "最右的「新建」应是唯一实心强调色项");
    t.eq(m.pgPadBottom, "86px", "页面容器底边至少留 86");
    t.ok(m.pgContentBottom <= m.dockTop - 16, `页面内容底边 ${m.pgContentBottom} 应在胶囊顶边 ${m.dockTop} 之上至少 16`);

    // 悬停胶囊按钮：提示在按钮正上方出现且水平居中对齐
    await page.hover('#dock [data-dock="settings"]');
    await t.until(() => page.$eval('#dock [data-dock="settings"] .dock-tip', el => parseFloat(getComputedStyle(el).opacity) > 0.9), "悬停提示应显现");
    const tipPos = await page.evaluate(() => {
      const btn = document.querySelector('#dock [data-dock="settings"]');
      const tip = btn.querySelector(".dock-tip");
      const br = btn.getBoundingClientRect();
      const tr = tip.getBoundingClientRect();
      return {
        dx: Math.abs((tr.left + tr.right) / 2 - (br.left + br.right) / 2),
        gap: Math.round(br.top - tr.bottom),
      };
    });
    t.ok(tipPos.dx <= 1.5, "悬停提示应相对按钮水平居中，偏差：" + tipPos.dx);
    t.ok(tipPos.gap >= 8 && tipPos.gap <= 12, "悬停提示应在按钮上方约 10px，实际：" + tipPos.gap);
  },

  "底部胶囊：随地址高亮、点亮着的那颗回到起点、AI 助手回调与停用时隐藏": async t => {
    const page = await dockHarness(t, "#/");
    const active = () => page.$$eval("#dock .dock-item.on", els => els.map(el => el.dataset.dock));
    t.eq(await active(), ["home"], "首页时亮主页");

    // 进服务器详情页：主页依然亮；点主页回到首页起点
    await page.evaluate(() => window.T.go("/inst/survival/console"));
    await page.waitForFunction(() => location.hash === "#/inst/survival/console");
    t.eq(await active(), ["home"], "服务器详情页时主页保持亮起");
    await page.click('#dock [data-dock="home"]');
    await page.waitForFunction(() => location.hash === "#/");
    t.eq(await page.evaluate(() => window.T.homeMounts), 2, "点主页回到首页起点");

    // 点工具箱：亮工具箱；再点亮着的工具箱触发 again 回到起点且不多留历史
    await page.click('#dock [data-dock="toolbox"]');
    await page.waitForFunction(() => location.hash === "#/toolbox");
    t.eq(await active(), ["toolbox"], "工具箱页亮工具箱");
    const histLen = await page.evaluate(() => history.length);
    await page.click('#dock [data-dock="toolbox"]');
    await t.until(() => page.evaluate(() => window.T.toolboxUpdates.includes("home!")), "再点亮着的工具箱应以 again:true 回到起点");
    t.eq(await page.evaluate(() => history.length), histLen, "再点当前地址不新增历史");

    // 点设置：跳 #/settings/tunnels 且亮设置；切分类后仍亮设置；再点设置回到起点 tunnels
    await page.click('#dock [data-dock="settings"]');
    await page.waitForFunction(() => location.hash === "#/settings/tunnels");
    t.eq(await active(), ["settings"], "设置页亮设置");
    await page.evaluate(() => window.T.go("/settings/ai"));
    await page.waitForFunction(() => location.hash === "#/settings/ai");
    t.eq(await active(), ["settings"], "切换设置分类时设置仍亮起");
    await page.click('#dock [data-dock="settings"]');
    await page.waitForFunction(() => location.hash === "#/settings/tunnels");
    t.eq(await active(), ["settings"], "点设置回到设置起点");

    // AI 助手：未登记回调时点击什么都不做；登记后触发；setAIVisible 与 config 可选字段控制显隐
    const beforeHash = await page.evaluate(() => location.hash);
    await page.click('#dock [data-dock="ai"]');
    t.eq(await page.evaluate(() => location.hash), beforeHash, "未登记回调时点 AI 助手不改地址");
    await page.evaluate(() => {
      window.__aiClicks = 0;
      window.T.shell.onAI(() => { window.__aiClicks++; window.T.shell.setAIActive(true); });
    });
    await page.click('#dock [data-dock="ai"]');
    t.eq(await page.evaluate(() => [window.__aiClicks, document.querySelector('#dock [data-dock="ai"]').getAttribute("aria-expanded")]),
      [1, "true"], "登记回调后点击 AI 助手应触发并支持高亮展开态");

    // 停用 AI 时隐藏 AI 助手（口子：setAIVisible 和 appInfo.config.aiDisabled）
    await page.evaluate(() => window.T.shell.setAIVisible(false));
    t.eq(await page.$eval('#dock [data-dock="ai"]', el => el.hidden), true, "setAIVisible(false) 应隐藏 AI 助手");
    await page.evaluate(() => window.T.shell.setAIVisible(true));
    t.eq(await page.$eval('#dock [data-dock="ai"]', el => el.hidden), false, "setAIVisible(true) 应恢复 AI 助手");
    await page.evaluate(() => window.T.appInfo.set({ config: { aiDisabled: true } }));
    t.eq(await page.$eval('#dock [data-dock="ai"]', el => el.hidden), true, "config.aiDisabled=true 时自动隐藏 AI 助手");
  },

  "ctx.shell：进向导胶囊沉下去、按钮与步骤点浮上来对齐版心、换字按整像素变宽、灰着仍可点、离开自动复原": async t => {
    const page = await dockHarness(t, "#/");
    // 点最右的「新建」进向导夹具页
    await page.click('#dock [data-dock="new"]');
    await page.waitForFunction(() => location.hash === "#/new" && !document.getElementById("wnav").hidden);
    await t.until(() => page.evaluate(() => {
      const dock = document.getElementById("dock");
      const wnav = document.getElementById("wnav");
      const next = wnav.querySelector(".wbtn-next");
      const cs = getComputedStyle(next);
      return dock.classList.contains("dock-sunk") && !wnav.classList.contains("wnav-hidden") &&
        parseFloat(cs.opacity) === 1 && cs.transform === "none";
    }), "胶囊沉下去、向导按钮浮上来并停稳");

    // 量几何：胶囊已沉出、上一步/下一步 44 高、中线离底 44、左右对齐 1080 版心（100..1180）、步骤点居中
    const geo = await page.evaluate(() => {
      const dock = document.getElementById("dock");
      const wnav = document.getElementById("wnav");
      const back = wnav.querySelector(".wbtn-back").getBoundingClientRect();
      const next = wnav.querySelector(".wbtn-next").getBoundingClientRect();
      const dots = wnav.querySelector(".wnav-dots").getBoundingClientRect();
      const dotWs = [...wnav.querySelectorAll(".wnav-dot")].map(d => Math.round(d.getBoundingClientRect().width));
      return {
        dockInert: dock.inert,
        dockSunk: dock.classList.contains("dock-sunk"),
        backH: Math.round(back.height),
        nextH: Math.round(next.height),
        backMidFromBottom: Math.round(window.innerHeight - (back.top + back.bottom) / 2),
        nextMidFromBottom: Math.round(window.innerHeight - (next.top + next.bottom) / 2),
        backLeft: Math.round(back.left),
        nextRight: Math.round(next.right),
        dotsCenterX: Math.round((dots.left + dots.right) / 2),
        dotWs,
      };
    });
    t.eq([geo.dockInert, geo.dockSunk], [true, true], "胶囊应沉下去并设为 inert");
    t.eq([geo.backH, geo.nextH], [44, 44], "上一步和下一步应为 44 高");
    t.eq([geo.backMidFromBottom, geo.nextMidFromBottom], [44, 44], "两颗按钮中线离底 44");
    t.eq([geo.backLeft, geo.nextRight], [100, 1180], "左右与 1080 版心对齐（1280 窗口下 100..1180）");
    t.ok(Math.abs(geo.dotsCenterX - 640) <= 1, "步骤小点钉在窗口正中：" + geo.dotsCenterX);
    t.eq(geo.dotWs, [22, 8, 8, 8], "第 1 步亮起为 22 宽，其余 8 宽");

    // 换字「下一步」->「创建服务器」（去图标）+ 换步到最后一步：采样多帧，按钮宽度和小点宽度均为整数像素
    const anim = await page.evaluate(() => new Promise(resolve => {
      const next = document.querySelector("#wnav .wbtn-next");
      const wBefore = next.offsetWidth;
      const samples = [];
      let frames = 0;
      window.T.wizardCtx.shell.setWizard({
        next: { label: "创建服务器", icon: false },
        steps: { total: 4, current: 3, onSelect: i => window.T.wizardEvents.push(["step", i]) },
      });
      const step = () => {
        frames++;
        const sw = next.style.width;
        const ow = next.offsetWidth;
        const dotStyles = [...document.querySelectorAll("#wnav .wnav-dot")].map(d => d.style.width).filter(Boolean);
        samples.push({ sw, ow, dotStyles });
        if (frames < 38) requestAnimationFrame(step);
        else resolve({ wBefore, wAfter: next.offsetWidth, finalStyleW: next.style.width, hasIcon: !!next.querySelector(".ico"), samples,
          dotsCenterX: Math.round((document.querySelector("#wnav .wnav-dots").getBoundingClientRect().left + document.querySelector("#wnav .wnav-dots").getBoundingClientRect().right) / 2) });
      };
      requestAnimationFrame(step);
    }));
    t.ok(anim.wAfter > anim.wBefore, `换字「创建服务器」应比「下一步」宽：${anim.wBefore} -> ${anim.wAfter}`);
    t.eq(anim.hasIcon, false, "最后一步「创建服务器」不带箭头图标");
    const widthFrames = anim.samples.map(s => s.sw).filter(Boolean);
    t.ok(widthFrames.length >= 2, "换字变宽过程应采样到多帧过渡宽度：" + JSON.stringify(widthFrames));
    t.ok(widthFrames.every(w => /^\d+px$/.test(w)), "变宽每一帧的 width 必须是整像素：" + JSON.stringify(widthFrames));
    const dotWidthFrames = anim.samples.flatMap(s => s.dotStyles);
    t.ok(dotWidthFrames.every(w => /^\d+px$/.test(w)), "步骤小点每一帧的 width 必须是整像素：" + JSON.stringify(dotWidthFrames));
    t.ok(Math.abs(anim.dotsCenterX - 640) <= 1, "右按钮变宽后步骤点依然钉在窗口正中：" + anim.dotsCenterX);

    // 条件没满足时灰着（中性灰），但仍可点、点了交回页面
    await page.evaluate(() => {
      window.T.wizardCtx.shell.setWizard({
        next: { disabled: true, why: "请先选择节点" },
      });
    });
    const disStyle = await page.evaluate(() => {
      const next = document.querySelector("#wnav .wbtn-next");
      const root = getComputedStyle(document.documentElement);
      const cs = getComputedStyle(next);
      return {
        ariaDisabled: next.getAttribute("aria-disabled"),
        tip: next.dataset.tip,
        bg: cs.backgroundColor,
        control: root.getPropertyValue("--control").trim(),
      };
    });
    t.eq(disStyle.ariaDisabled, "true", "条件没满足时应标 aria-disabled");
    t.eq(disStyle.tip, "请先选择节点", "灰着时带上原因");
    // Playwright 的 click 会把 aria-disabled="true" 拦在可操作检查里，这里用真鼠标坐标点按钮正中，验证仍可点击
    const nextBox = await page.locator("#wnav .wbtn-next").boundingBox();
    await page.mouse.click(nextBox.x + nextBox.width / 2, nextBox.y + nextBox.height / 2);
    await page.click("#wnav .wbtn-back");
    t.eq(await page.evaluate(() => window.T.wizardEvents), [["next", { disabled: true }], ["back", { disabled: false }]], "灰着的主键仍可点并交回页面，上一步回调正常");

    // 步骤总数 4 -> 3 缩减后仍钉在窗口正中
    await page.evaluate(() => {
      window.T.wizardCtx.shell.setWizard({ steps: { total: 3, current: 1 } });
    });
    await t.until(() => page.$$eval("#wnav .wnav-dot", ds => ds.length === 3), "步骤小点应缩减到 3 颗");
    const dots3Center = await page.$eval("#wnav .wnav-dots", el => {
      const r = el.getBoundingClientRect();
      return Math.round((r.left + r.right) / 2);
    });
    t.ok(Math.abs(dots3Center - 640) <= 1, "步数变为 3 后小点依然钉在窗口正中：" + dots3Center);

    // 离开向导页（页面没调 clearWizard）：外壳自动复原，胶囊浮回来，向导底栏收起
    await page.evaluate(() => window.T.go("/"));
    await page.waitForFunction(() => location.hash === "#/");
    await t.until(() => page.evaluate(() => {
      const dock = document.getElementById("dock");
      const wnav = document.getElementById("wnav");
      return !dock.classList.contains("dock-sunk") && !dock.inert && wnav.classList.contains("wnav-hidden") && wnav.inert;
    }), "离开向导页后外壳应自动复原");
    await t.until(() => page.$eval("#wnav", el => el.hidden), "向导底栏收起后隐藏");
  },

  "新建向导和四个导入入口来回切换：换页途中胶囊一直沉着，退出向导才浮回来（默认动效）": t => wizardRoundTrips(t, "no-preference"),

  "新建向导和四个导入入口来回切换：换页途中胶囊一直沉着，退出向导才浮回来（减少动态）": t => wizardRoundTrips(t, "reduce"),

  "识别客户端文件夹的请求还没回来就离开导入页：迟到的收尾不能再让胶囊沉下去，首页的导航要能点": async t => {
    const hold = t.hold();
    for (const reducedMotion of ["no-preference", "reduce"]) {
      const page = await t.open("#/", { reducedMotion });
      await page.route("**/api/pickdir", r => r.fulfill({ json: { ok: true, data: { path: "D:\\Games\\.minecraft\\versions\\Pack" } } }));
      await page.route("**/api/toolbox/serverpack/analyze", async r => { await hold.wait; await r.abort().catch(() => {}); });
      await ready(page);
      await page.evaluate(() => { location.hash = "#/import/modpack"; });
      const sent = page.waitForRequest("**/api/toolbox/serverpack/analyze");
      await page.click('#pages button:has-text("选择游戏文件夹")');
      await sent;
      await page.evaluate(() => { location.hash = "#/"; });
      await t.until(() => dockBack(page), `${reducedMotion}：回到首页后胶囊应浮回来，向导底栏应收起`);
      await page.click('[data-dock="toolbox"]');
      await page.waitForFunction(() => location.hash === "#/toolbox");
    }
    hold.open();
  },

  "离开向导后新页还在加载：胶囊先沉着，半路改去首页时随首页浮回来": async t => {
    const hold = t.hold();
    const page = await dockHarness(t, "#/new", {
      setup: ctx => ctx.route("**/dock-fx/import.js", async r => {
        await hold.wait;
        await r.fulfill({ contentType: "text/javascript; charset=utf-8", body: FX_WIZARD });
      }),
    });
    await watchDock(page);
    await page.evaluate(() => window.T.go("/import/modpack"));
    await page.waitForFunction(() => !document.querySelector("#pages > .pg")); // 旧页淡出完拿掉了，新页的脚本还扣着
    t.eq(await risen(page), [], "新页加载期间胶囊不应露出来");
    t.eq(await page.$eval("#wnav", el => el.inert), true, "旧页的向导底栏应马上收起");
    await page.evaluate(() => window.T.go("/"));
    await t.until(() => dockBack(page), "改去首页后胶囊应浮回来");
    hold.open();
  },
};
