// 放不下 1280×800 时怎么排（MASTER 第 4.1 节，前端结构第八节）。浏览器的视口分三种，只在这一个文件里判断：
//   够大（≥ 1280×800）  照原样，不缩。
//   宽 ≥ 1024、放不下    页面仍按 1280×800 排，按 min(宽 / 1280, 高 / 800, 1) 经 html { zoom } 等比缩小，<html data-scale> 上记比例。
//   宽 < 1024            窄屏排法（手机、横过来的手机、竖着的平板）：不缩，<html data-narrow>，样式表里 html[data-narrow] 开头的规则接手。
//                        断点取 1024：再窄的话整页缩到八成以下，字就小得没法看了。样式里不另写 @media 按宽度分，脚本要问的读 env.isNarrow。
// 窗口版由宿主经 WebView2 的页面缩放处理，这里什么都不做，绝不缩两次，也永远不进窄屏。
// 嵌入模式（远端页面装进本机窗口 1280×760 的框里，没有自己的标题栏）：基准高度换成框的 760，框正好 1280×760 时比例为 1，
// 比它小时按同样的公式缩；同样永远不进窄屏。
//
// 窄屏时另管软键盘：在 <html> 上设 data-kb（键盘开着）和 --kb（键盘盖住了多高，像素），贴底的东西照它们让开。
// 安卓的 Chrome（108 起）和 iOS 的 Safari 都只缩可视区域、不动页面，--kb 就是盖住的那一截；
// 有的浏览器会把页面压矮，这时没有盖住的，--kb 是 0，只收起胶囊。

import { env } from "../core/env.js";

const BASE_W = 1280;
const BASE_H = 800;
const EMBED_H = 760; // 嵌入模式的基准高度（框的高，见文件头）
const MIN_SCALE = 0.1;
const NARROW_W = 1024;
const KB_MIN = 120; // 可视区域比平时矮出这么多、焦点又在能打字的地方，才算键盘开着（地址栏收放只差几十像素）

let scale = 1;

/** 当前整页缩放比例（窗口版、窄屏和视口够大时为 1）。 */
export const currentScale = () => scale;

function apply() {
  const root = document.documentElement;
  if (env.isWindow) return;
  const baseH = env.isEmbed ? EMBED_H : BASE_H;
  const w = window.innerWidth;
  const h = window.innerHeight;
  const narrow = !env.isEmbed && w > 0 && w < NARROW_W;
  root.toggleAttribute("data-narrow", narrow);
  if (!narrow && w > 0 && h > 0 && (w < BASE_W || h < baseH)) {
    const s = Math.max(MIN_SCALE, Math.min(w / BASE_W, h / baseH, 1));
    scale = s;
    const text = String(s);
    root.style.zoom = text;
    root.dataset.scale = text;
  } else {
    scale = 1;
    root.style.zoom = "";
    delete root.dataset.scale;
  }
  applyKeyboard();
}

// ---------- 软键盘 ----------

let tallest = 0; // 键盘没开时的可视高度：只给会把页面压矮的浏览器用，只缩可视区域的直接拿页面的高来比
let tallestW = 0;
let settleTimer = 0;
const SETTLE_MS = 600; // 输入框失焦以后等键盘收完的时间

const NOT_TEXT = new Set(["button", "checkbox", "radio", "range", "file", "submit", "reset", "color", "image", "hidden"]);
const typing = el => !!el && (el.isContentEditable || el.tagName === "TEXTAREA" ||
  (el.tagName === "INPUT" && !NOT_TEXT.has(el.type))) && !el.readOnly && !el.disabled;

function applyKeyboard() {
  const root = document.documentElement;
  const vv = window.visualViewport;
  if (!env.isNarrow || !vv) {
    clearTimeout(settleTimer);
    root.removeAttribute("data-kb");
    root.style.removeProperty("--kb");
    return;
  }
  const seen = vv.height * vv.scale; // 双指放大时可视区域也会变小，那不是键盘
  const page = Math.max(window.innerHeight, root.clientHeight);
  const was = root.hasAttribute("data-kb");
  const focus = typing(document.activeElement);
  if (tallestW !== window.innerWidth) {
    // 换了方向：键盘开着转过来的，新的高里已经少了键盘那一截，不能当成没开时的样子
    tallestW = window.innerWidth;
    tallest = was && focus ? seen + KB_MIN + 1 : seen;
  } else if (!was && !focus) {
    tallest = seen; // 没在打字、键盘也没开：现在多高就是多高（地址栏收放、把浏览器窗口拖矮、分屏都走这里）
  } else {
    tallest = Math.max(tallest, seen);
  }
  // 打开以后先不看焦点：键盘开着时点「发送」这类键，输入框先失焦、键盘随后才收，这时就把版面换回去的话，
  // 手指底下的键挪走了，这一下点空。等 SETTLE_MS 还没回到输入框，就认定不是键盘，重新记高度
  const open = (page - seen > KB_MIN || tallest - seen > KB_MIN) && (was || focus);
  root.toggleAttribute("data-kb", open);
  clearTimeout(settleTimer);
  if (open && !focus) settleTimer = setTimeout(() => {
    root.removeAttribute("data-kb");
    applyKeyboard();
  }, SETTLE_MS);
  const cover = open ? Math.max(0, Math.round(page - (vv.offsetTop + vv.height) * vv.scale)) : 0;
  if (cover) root.style.setProperty("--kb", cover + "px");
  else root.style.removeProperty("--kb");
}

/** 启动监听（窗口版什么都不做）。返回解除监听的函数。 */
export function mountScale() {
  if (env.isWindow) return () => {};
  apply();
  const vv = window.visualViewport;
  addEventListener("resize", apply);
  if (vv) {
    vv.addEventListener("resize", applyKeyboard);
    vv.addEventListener("scroll", applyKeyboard);
  }
  addEventListener("focusin", applyKeyboard);
  addEventListener("focusout", applyKeyboard);
  return () => {
    removeEventListener("resize", apply);
    if (vv) {
      vv.removeEventListener("resize", applyKeyboard);
      vv.removeEventListener("scroll", applyKeyboard);
    }
    removeEventListener("focusin", applyKeyboard);
    removeEventListener("focusout", applyKeyboard);
    clearTimeout(settleTimer);
    scale = 1;
    const root = document.documentElement;
    root.style.zoom = "";
    delete root.dataset.scale;
    root.removeAttribute("data-narrow");
    root.removeAttribute("data-kb");
    root.style.removeProperty("--kb");
  };
}
