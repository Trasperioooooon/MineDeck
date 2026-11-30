// 共用件测试：滚动（scroll）、保存条（savebar + ctx.guard）、三态与整页状态（states）、逐项换/一批换（swap）、深浅两色与减少动态
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>滚动保存条状态与换内容夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar">
  <span class="tb-sp"></span>
  <div class="tb-win"><button type="button" class="tb-wc tb-close" id="tb-close">×</button></div>
</header>
<main class="pages" id="pages"></main>
<div id="dialogs"></div>
<div id="menus"></div>
<div id="toasts" aria-live="polite"></div>
<div id="tips"></div>
<script type="module">
import { ApiError, PageLeft } from "./js/core/api.js";
import { h } from "./js/core/dom.js";
import * as router from "./js/core/router.js";
import { installHold } from "./js/kit/hold.js";
import { createSavebar } from "./js/kit/savebar.js";
import { attachRail, attachStrip, attachVScroll } from "./js/kit/scroll.js";
import { emptyState, errorState, pageState, showPageState, skeletonCard, skeletonRows } from "./js/kit/states.js";
import { removeRow, swapBatch, swapEl, swapItems } from "./js/kit/swap.js";
import { installTip } from "./js/kit/tip.js";
installTip();
installHold();

window.K = {
  ApiError, PageLeft, h, router, createSavebar, attachRail, attachStrip, attachVScroll,
  emptyState, errorState, pageState, showPageState, skeletonCard, skeletonRows, removeRow, swapBatch, swapEl, swapItems,
};
window.__asks = [];
window.__answer = "cancel";

router.start({
  el: document.getElementById("pages"),
  routes: [
    { path: "/edit", page: () => import("./fixture-kit/edit.js") },
    { path: "/other", page: () => import("./fixture-kit/other.js") },
  ],
  fallback: "/edit",
  shell: {},
  ask: async ({ count }) => { window.__asks.push(count); return window.__answer; },
});
</script></body></html>`;

const PAGE_EDIT = `
export function mount(ctx) {
  const { h, createSavebar, attachVScroll, attachRail, attachStrip, skeletonCard, skeletonRows, emptyState, errorState, swapEl, swapItems, swapBatch } = window.K;
  const st = window.__edit = { dirty: 0, badWhy: "", checked: 0, saved: 0, discarded: 0, moreHits: 0 };

  // 竖向滚动列表（20 项，高 160）
  const vlist = h("div", { id: "vlist", style: "height:160px;width:240px" },
    ...Array.from({ length: 20 }, (_, i) => h("div", { style: "height:32px;line-height:32px", text: "行 " + (i + 1) })),
  );
  // 横向长排（8 张宽 140 卡片放在宽 320 容器）
  const railTrack = h("div", { id: "rail-track", style: "display:flex;gap:12px" },
    ...Array.from({ length: 8 }, (_, i) => h("div", { class: "rc", style: "flex:none;width:140px;height:60px", text: "卡 " + i })),
  );
  const railWrap = h("div", { id: "rail-wrap", style: "width:320px;margin:0 40px" }, railTrack);
  // 小横排框
  const stripTrack = h("div", { id: "strip-track", style: "display:flex;gap:6px;white-space:nowrap" },
    ...Array.from({ length: 12 }, (_, i) => h("span", { style: "flex:none;padding:0 12px;height:28px;line-height:28px", text: "玩家" + i })),
  );
  const stripWrap = h("div", { id: "strip-wrap", style: "width:220px" }, stripTrack);

  // swap 测试区
  const swapTarget = h("div", { id: "swap-el", text: "初态" });
  const swapList = h("div", { id: "swap-list", style: "width:260px" }, h("div", { text: "旧1" }), h("div", { text: "旧2" }));
  const batchBox = h("div", { id: "batch-box", style: "height:80px;overflow:auto" }, h("div", { text: "甲" }));

  // 三态展示区
  const sk = skeletonRows({ count: 3 });
  const emp = emptyState({ icon: "info", title: "还没有备份", action: { label: "立即备份", onClick: () => { st.empAct = true; } }, secondary: { label: "了解更多", onClick: () => {} } });
  const errEl = errorState("无法读取数据", new window.K.ApiError({ raw: "boom", hint: "文件损坏" }), { onRetry: () => { st.retried = true; } });

  // 保存条（挂 ctx.guard）
  const bar = createSavebar({
    ctx,
    dirty: () => st.dirty,
    why: () => st.badWhy,
    check: () => { st.checked++; return !st.badWhy; },
    save: async () => { st.saved++; st.dirty = 0; return true; },
    discard: () => { st.discarded++; st.dirty = 0; st.badWhy = ""; },
  });
  st.bar = bar;

  ctx.el.append(
    h("div", { style: "padding:16px;display:flex;flex-direction:column;gap:12px" },
      h("div", { style: "display:flex;gap:16px;align-items:flex-start" }, vlist, railWrap, stripWrap),
      h("div", { style: "display:flex;gap:12px" }, swapTarget, swapList, batchBox),
      h("div", { style: "display:grid;grid-template-columns:repeat(3,1fr);gap:12px" }, sk, emp, errEl),
      bar.el,
    ),
  );

  st.vs = attachVScroll(vlist, { onMore: () => { st.moreHits++; } });
  st.rail = attachRail(railWrap, railTrack, { step: 152 });
  st.strip = attachStrip(stripWrap, stripTrack, { edgeScroll: true });

  return {
    unmount() { st.vs.destroy(); st.rail.destroy(); st.strip.destroy(); bar.destroy(); },
  };
}
`;

const PAGE_OTHER = `export function mount(ctx) { ctx.el.textContent = "另一页"; }`;

async function openHarness(t, { theme = "dark", reducedMotion = "no-preference" } = {}) {
  const page = await t.open("#/edit", {
    theme,
    path: "/next/kit-layout.html",
    setup: async ctx => {
      await ctx.route("**/next/kit-layout.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
      await ctx.route("**/next/fixture-kit/edit.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: PAGE_EDIT }));
      await ctx.route("**/next/fixture-kit/other.js", r => r.fulfill({ contentType: "text/javascript; charset=utf-8", body: PAGE_OTHER }));
    },
  });
  await page.emulateMedia({ reducedMotion });
  await page.waitForFunction(() => !!window.__edit);
  return page;
}

module.exports = {
  "滚动：竖向细条/淡出/离底160px加载更多、横向长排拖拽、小横排滚轮": async t => {
    const page = await openHarness(t);

    // 1. 竖向滚动：初始 can-down，滚到底触发 onMore 与 can-up
    const v0 = await page.evaluate(() => {
      const w = window.__edit.vs.wrap;
      return { fits: w.classList.contains("is-fits"), up: w.classList.contains("can-up"), down: w.classList.contains("can-down") };
    });
    t.eq(v0, { fits: false, up: false, down: true }, "竖向列表初始底部淡出");

    await page.evaluate(() => {
      const l = document.getElementById("vlist");
      l.scrollTop = l.scrollHeight - l.clientHeight - 100; // 离底 100 < 160
      l.dispatchEvent(new Event("scroll"));
    });
    await t.until(() => page.evaluate(() => window.__edit.moreHits === 1), "离底 160px 以内自动触发 onMore");
    t.eq(await page.evaluate(() => window.__edit.vs.wrap.classList.contains("can-up")), true, "滚下去后顶部淡出");

    // 2. 横向长排：初始右侧可滑，点右箭头滚动，拖拽超过 4px 才算拖
    t.eq(await page.evaluate(() => [
      document.getElementById("rail-wrap").classList.contains("can-left"),
      document.getElementById("rail-wrap").classList.contains("can-right"),
    ]), [false, true], "横向长排初始仅右侧可滑");
    await page.click("#rail-wrap .k-rail-nav.is-next", { force: true });
    await t.until(() => page.evaluate(() => document.getElementById("rail-track").scrollLeft > 0), "点击右箭头滑动");

    // 3. 小横排框：竖滚轮转为横向滚动
    await page.evaluate(() => {
      document.getElementById("strip-track").dispatchEvent(new WheelEvent("wheel", { deltaY: 120, cancelable: true }));
    });
    t.ok(await page.evaluate(() => document.getElementById("strip-track").scrollLeft > 0), "小横排框竖滚轮应横向滚动");
  },

  "保存条：52 高圆角 18、干净无反应、填错中性灰拦下、与 ctx.guard 联动": async t => {
    const page = await openHarness(t);
    const geo = await page.evaluate(() => {
      const b = document.querySelector(".k-sbar");
      return [Math.round(b.getBoundingClientRect().height), parseFloat(getComputedStyle(b).borderRadius)];
    });
    t.eq(geo, [52, 18], "保存条高 52 圆角 18");

    const clickSave = async () => {
      const b = await page.locator(".k-sbar-save").boundingBox();
      await page.mouse.click(b.x + b.width / 2, b.y + b.height / 2);
    };

    // 干净时保存键灰着、点击无反应
    await clickSave();
    t.eq(await page.evaluate(() => [window.__edit.saved, window.__edit.checked]), [0, 0], "干净时点保存无反应");

    // 有改动 + 有错：显示 2 项未保存，保存键仍中性灰，点一下走 check 拦下
    await page.evaluate(() => {
      window.__edit.dirty = 2;
      window.__edit.badWhy = "端口不对";
      window.__edit.bar.update();
    });
    t.eq(await page.textContent(".k-sbar-count"), "2 项修改未保存", "显示脏项数");
    t.eq(await page.getAttribute(".k-sbar-save", "aria-disabled"), "true", "有错时保存键灰着");
    await clickSave();
    t.eq(await page.evaluate(() => [window.__edit.checked, window.__edit.saved]), [1, 0], "有错时点保存走 check 拦下不提交");

    // 改正确，测试与 router ctx.guard 联动：换页时触发离开前拦
    await page.evaluate(() => {
      window.__edit.badWhy = "";
      window.__edit.bar.update();
      window.__answer = "cancel";
      window.K.router.go("/other");
    });
    await t.until(() => page.evaluate(() => window.__asks.length === 1), "换页触发离开前拦");
    t.eq(await page.evaluate(() => [window.__asks[0], location.hash]), [2, "#/edit"], "选取消留在本页");

    // 选「不保存」调用 discard 并跳转
    await page.evaluate(() => {
      window.__answer = "discard";
      window.K.router.go("/other");
    });
    await t.until(() => page.evaluate(() => location.hash === "#/other"), "选不保存离开本页");
    t.eq(await page.evaluate(() => window.__edit.discarded), 1, "不保存确实调用 discard 清草稿");
  },

  "三态、整页状态、逐项换/一批换：覆盖深浅两色与减少动态": async t => {
    for (const cfg of [{ theme: "dark", reducedMotion: "no-preference" }, { theme: "light", reducedMotion: "reduce" }]) {
      const page = await openHarness(t, cfg);

      // errorState 收到 PageLeft 返回 null
      t.eq(await page.evaluate(() => window.K.errorState("失败", new window.K.PageLeft())), null, "errorState 收到 PageLeft 返回 null");

      // 减少动态下骨架露出「正在加载…」文字提示
      const hintVis = await page.evaluate(() => getComputedStyle(document.querySelector(".k-skel-hint")).display);
      t.eq(hintVis, cfg.reducedMotion === "reduce" ? "block" : "none", `${cfg.reducedMotion} 下骨架静态文字指示`);

      // 整页状态：offline 留标题栏（top=40），quitting 连标题栏一起盖（top=0, z=70）
      const ps = await page.evaluate(() => {
        const a = window.K.showPageState("offline");
        const ar = a.el.getBoundingClientRect();
        a.close();
        const b = window.K.showPageState("quitting");
        const br = b.el.getBoundingClientRect();
        const bz = Number(getComputedStyle(b.el).zIndex);
        b.close();
        return { offTop: Math.round(ar.top), quitTop: Math.round(br.top), quitZ: bz };
      });
      t.eq(ps, { offTop: 40, quitTop: 0, quitZ: 70 }, `${cfg.theme}：offline 留标题栏，quitting 走 --z-block 盖整窗`);

      // swapEl / swapItems（含 lockWidth）/ swapBatch 连点只落最后一次
      const swRes = await page.evaluate(async () => {
        const el = document.getElementById("swap-el");
        window.K.swapEl(el, "中间态");
        await window.K.swapEl(el, "终态");
        const list = document.getElementById("swap-list");
        await window.K.swapItems(list, box => {
          box.replaceChildren(window.K.h("div", { text: "新A" }), window.K.h("div", { text: "新B" }));
        }, { lockWidth: 260 });
        const batch = document.getElementById("batch-box");
        window.K.swapBatch(batch, b => b.replaceChildren(window.K.h("div", { text: "过时" })), { dir: 1 });
        await window.K.swapBatch(batch, b => b.replaceChildren(window.K.h("div", { text: "最新" })), { dir: 1 });
        return {
          elTxt: el.textContent,
          elOp: getComputedStyle(el).opacity,
          listTxt: list.textContent,
          listInlineW: list.style.width,
          batchTxt: batch.textContent,
        };
      });
      t.eq(swRes, { elTxt: "终态", elOp: "1", listTxt: "新A新B", listInlineW: "", batchTxt: "最新" }, `${cfg.theme}/${cfg.reducedMotion}：swap 连点落终点且清理临时宽`);
    }
  },
};
