// 启动画面（MASTER 第 5 节）：
// 只在窗口版冷启动时播放（宿主注入 window.__MD_BOOT，经 core/host.js 的 bootId() 读，sessionStorage 记下播过的编号；
// 刷新、从托盘恢复、局域网的浏览器都不播）。
// 应用图标（internal/web/ui/img/logo-16.png 的 16×16 像素画）拆成 64 个 2×2 方块自下而上逐行落下，
// 像素字标随后进场，下面 8 格进度按节奏点亮；路由把第一页挂进 #pages 且方块拼完后淡出，整体封顶约 1 秒；
// 点击或按任意键立即跳过，这时的按键在捕获阶段拦下，不触发别的快捷键。
// 「减少动态」打开时不播动画：直接显示拼好的图标和字标，第一页就绪即收。
// 宿主已经显示过同样的画面时（Mac 重开时等待上次的服务器停止）也不从头播，第一页就绪以后照常淡出。

import { h, tr } from "../core/dom.js";
import { env } from "../core/env.js";
import * as host from "../core/host.js";
import { ms, reduced } from "../core/motion.js";
import { svg as wordmarkSvg } from "../lib/wordmark.js";

const BOOT_KEY = "md_boot";
const ASSEMBLE_MS = 740;
const CAP_MS = 1000;

// 与 internal/web/ui/img/logo-16.png 逐像素一致的 16×16 像素数据，首帧同步画出、不等待图片异步解码
const LOGO_PAL = [
  "#5b7b31", "#6cbf3a", "#282d34", "#1d2127", "#4c9a2c", "#3a7a22",
  "#4a5260", "#363c47", "#1a1e24", "#272c34", "#8dff6a", "#434b58",
];
const LOGO_PX =
  ".......aa......." +
  ".....aabbaa....." +
  "...aabbbbbbaa..." +
  ".aabbbbbbbbbbaa." +
  "cbbbbbbbbbbbbbbd" +
  "ceebbbbbbbbbbffd" +
  "cggeebbbbbbffhhd" +
  "cggggeebbffhhhhd" +
  "ciiggggefhhhhhhd" +
  "cgiiiggghhhhhjjd" +
  "cgggiikglhhjjhhd" +
  "cgggggkilhjhhhhd" +
  ".ccggggglhhhhdd." +
  "...ccggglhhdd..." +
  ".....ccgldd....." +
  ".......cd.......";

function buildBlocks(still) {
  const frag = document.createDocumentFragment();
  for (let by = 0; by < 8; by++) {
    for (let bx = 0; bx < 8; bx++) {
      let rects = "";
      for (let dy = 0; dy < 2; dy++) {
        for (let dx = 0; dx < 2; dx++) {
          const ch = LOGO_PX.charAt((by * 2 + dy) * 16 + (bx * 2 + dx));
          if (ch === ".") continue;
          const color = LOGO_PAL[ch.charCodeAt(0) - 97];
          rects += `<rect x="${dx}" y="${dy}" width="1" height="1" fill="${color}"/>`;
        }
      }
      if (!rects) {
        frag.append(h("span", { class: "splash-blk splash-empty", "aria-hidden": "true" }));
        continue;
      }
      const blk = h("span", {
        class: "splash-blk",
        "data-row": String(by),
        "data-col": String(bx),
        "aria-hidden": "true",
        html: `<svg viewBox="0 0 2 2" width="12" height="12" shape-rendering="crispEdges">${rects}</svg>`,
      });
      if (!still) blk.style.animationDelay = ((7 - by) * 34 + bx * 6) + "ms";
      frag.append(blk);
    }
  }
  return frag;
}

function shouldPlay() {
  if (!env.isWindow) return false;
  const boot = host.bootId();
  if (!boot) return false;
  try {
    if (sessionStorage.getItem(BOOT_KEY) === boot) return false;
    sessionStorage.setItem(BOOT_KEY, boot);
  } catch {
    // 禁用了 sessionStorage 时照常播本次
  }
  return true;
}

/**
 * 窗口版冷启动时挂上启动画面第一帧并开始播放；不满足冷启动条件时保持隐藏，返回 { playing: false }。
 * 必须在 host.ready() 之前调用，确保窗口现身时已是启动画面第一帧（--bg 底色和第一行方块）。
 */
export function mountSplash(el, { pages } = {}) {
  if (!el || !shouldPlay()) {
    if (el) el.hidden = true;
    return { playing: false };
  }

  const root = document.documentElement;
  const resumed = host.splashShown();
  const still = resumed || reduced();
  const logo = h("div", { class: "splash-logo", "aria-hidden": "true" });
  logo.append(buildBlocks(still));
  const word = h("div", { class: "splash-word", html: wordmarkSvg({ cell: 4, tone: "duo", label: "MineDeck" }) });
  const segs = Array.from({ length: 8 }, () => h("i", { class: still ? "on" : "" }));
  const bar = h("div", { class: "splash-bar", "aria-hidden": "true" }, segs);
  if (resumed) bar.style.visibility = "hidden"; // 宿主的画面没有进度条和提示，只留出位置，图标和字标不移动
  const inner = h("div", { class: "splash-inner" }, logo, word, bar);
  const skip = resumed ? "" : h("div", { class: "splash-skip", text: tr("shell.skipSplash", "点击任意处或按任意键跳过") });

  el.classList.add("splash");
  el.classList.remove("splash-leave", "splash-fast");
  el.replaceChildren(inner, skip);
  el.hidden = false;
  root.dataset.splash = still ? "still" : "play";

  const t0 = performance.now();
  let uiReady = false;
  let done = false;
  const timers = [];
  let mo = null;

  function cleanup() {
    el.hidden = true;
    el.classList.remove("splash-leave", "splash-fast");
    el.replaceChildren();
    delete root.dataset.splash;
  }

  function finish(fast) {
    if (done) return;
    done = true;
    for (const id of timers) clearTimeout(id);
    timers.length = 0;
    if (mo) { mo.disconnect(); mo = null; }
    window.removeEventListener("keydown", onKey, true);
    el.removeEventListener("click", onClick);
    if (reduced()) {
      cleanup();
      return;
    }
    el.classList.add("splash-leave");
    if (fast) el.classList.add("splash-fast");
    const dur = ms(fast ? "--dur-tip" : "--dur-state") || (fast ? 120 : 200);
    setTimeout(cleanup, dur);
  }

  function onKey(e) {
    e.preventDefault();
    e.stopPropagation();
    e.stopImmediatePropagation();
    finish(true);
  }

  function onClick(e) {
    e.preventDefault();
    e.stopPropagation();
    finish(true);
  }

  function markReady() {
    if (uiReady || done) return;
    uiReady = true;
    if (mo) { mo.disconnect(); mo = null; }
    if (still || performance.now() - t0 >= ASSEMBLE_MS) finish(still);
  }

  window.addEventListener("keydown", onKey, true);
  el.addEventListener("click", onClick);

  if (!still) {
    segs.forEach((s, n) => {
      timers.push(setTimeout(() => s.classList.add("on"), 80 + n * 75));
    });
    timers.push(setTimeout(() => { if (uiReady) finish(false); }, ASSEMBLE_MS));
  }
  timers.push(setTimeout(() => finish(false), CAP_MS));

  // 界面就绪：路由把第一页的 .pg 挂进 #pages
  if (pages) {
    if (pages.querySelector(":scope > .pg")) {
      queueMicrotask(markReady);
    } else {
      mo = new MutationObserver(() => {
        if (pages.querySelector(":scope > .pg")) markReady();
      });
      mo.observe(pages, { childList: true });
    }
  }

  return { playing: true, skip: () => finish(true) };
}
