// 全局悬停提示（MASTER 第 5 节「悬停提示」、前端结构第五节）。
// 全局装一次（installTip），元素上写 data-tip 就有，不用浏览器的 title。
// 鼠标停 400ms 出来；刚看过一个、300ms 内移到下一个马上出；菜单里的项弹在菜单旁边。
// 坐标除以 zoomK() 换算回逻辑设计像素，整页等比缩放（document.documentElement.style.zoom）下位置仍准确。

import { reduced } from "../core/motion.js";

const DELAY_MS = 400;
const WARM_MS = 300;
const GAP = 8;
const PAD = 8;

const zoomK = () => (document.body && document.body.offsetWidth > 0
  ? document.body.getBoundingClientRect().width / document.body.offsetWidth
  : 1) || 1;
const viewW = () => document.documentElement.offsetWidth || innerWidth;
const viewH = () => document.documentElement.offsetHeight || innerHeight;

let tipNode = null;
let curEl = null;
let timer = 0;
let raf = 0;
let lastHide = -Infinity;
let installed = false;
let uninstallFn = null;

function ensureTip() {
  if (tipNode && tipNode.isConnected) return tipNode;
  const host = document.getElementById("tips") || document.body;
  tipNode = document.createElement("div");
  tipNode.className = "k-tip";
  tipNode.setAttribute("role", "tooltip");
  host.appendChild(tipNode);
  return tipNode;
}

function place(el, text) {
  const t = ensureTip();
  t.textContent = text;
  t.classList.remove("is-on", "is-below", "is-side-r", "is-side-l");

  const k = zoomK();
  const rect = el.getBoundingClientRect();
  const r = {
    left: rect.left / k,
    right: rect.right / k,
    top: rect.top / k,
    bottom: rect.bottom / k,
    width: rect.width / k,
    height: rect.height / k,
  };
  const w = t.offsetWidth;
  const h = t.offsetHeight;
  const vw = viewW();
  const vh = viewH();

  // 菜单、下拉里的项弹在菜单旁边（右边放不下就左边），竖着居中对齐这一项，不盖相邻行
  const menu = el.closest('[role="menu"], [role="listbox"]');
  if (menu) {
    const mr = menu.getBoundingClientRect();
    const m = { left: mr.left / k, right: mr.right / k };
    const right = m.right + GAP + w <= vw - PAD;
    t.classList.add(right ? "is-side-r" : "is-side-l");
    const left = right ? m.right + GAP : Math.max(PAD, m.left - GAP - w);
    const top = Math.min(Math.max(PAD, r.top + r.height / 2 - h / 2), Math.max(PAD, vh - h - PAD));
    t.style.left = Math.round(left) + "px";
    t.style.top = Math.round(top) + "px";
  } else {
    const below = r.top - GAP - h < PAD;
    t.classList.toggle("is-below", below);
    const left = Math.min(Math.max(PAD, r.left + r.width / 2 - w / 2), Math.max(PAD, vw - w - PAD));
    const top = below
      ? Math.min(r.bottom + GAP, Math.max(PAD, vh - h - PAD))
      : Math.max(PAD, r.top - GAP - h);
    t.style.left = Math.round(left) + "px";
    t.style.top = Math.round(top) + "px";
  }

  cancelAnimationFrame(raf);
  if (reduced()) {
    t.classList.add("is-on");
  } else {
    // 先让起始偏移生效一帧，再过渡到终点
    void t.offsetWidth;
    raf = requestAnimationFrame(() => {
      raf = 0;
      if (curEl === el && el.isConnected) t.classList.add("is-on");
    });
  }
}

/** 收起当前悬停提示，取消尚未弹出的定时器。 */
export function hideTip() {
  clearTimeout(timer);
  timer = 0;
  cancelAnimationFrame(raf);
  raf = 0;
  if (tipNode) tipNode.classList.remove("is-on");
  if (curEl) lastHide = performance.now();
  curEl = null;
}

/** 立刻在 el 上弹出提示（不等 400ms，用于步进输错、条件没满足的键等）。text 省略时读 el.dataset.tip。 */
export function showTip(el, text) {
  if (!el || !el.isConnected) return;
  const msg = text !== undefined ? String(text) : (el.dataset.tip || "");
  if (!msg) return;
  hideTip();
  curEl = el;
  place(el, msg);
}

/** 更新元素的悬停提示文案；传空串清空。当前正好显示着这一条时同步更新或收起。 */
export function setTip(el, text) {
  if (!el) return;
  const msg = text ? String(text) : "";
  if (msg) el.dataset.tip = msg;
  else delete el.dataset.tip;
  if (curEl === el) {
    if (msg) place(el, msg);
    else hideTip();
  }
}

/** 全局装一次悬停提示监听（重复调用返回同一个卸载函数）。 */
export function installTip(root = document) {
  if (installed) return uninstallFn;
  installed = true;

  const onOver = e => {
    const el = e.target instanceof Element ? e.target.closest("[data-tip]") : null;
    // 忽略底部胶囊自管的项、以及正在就地打字的步进数字
    if (el && (el.closest("#dock") || el.querySelector(":scope > .k-step-in"))) {
      hideTip();
      return;
    }
    if (el === curEl) return;
    hideTip();
    if (!el || !el.dataset.tip) return;
    curEl = el;
    const wait = performance.now() - lastHide < WARM_MS ? 0 : DELAY_MS;
    timer = setTimeout(() => {
      timer = 0;
      if (curEl === el && el.isConnected && el.dataset.tip) place(el, el.dataset.tip);
    }, wait);
  };
  const onOut = e => {
    if (!curEl) return;
    const next = e.relatedTarget instanceof Element ? e.relatedTarget.closest("[data-tip]") : null;
    if (next !== curEl) hideTip();
  };
  const onKey = e => { if (e.key === "Escape") hideTip(); };

  root.addEventListener("pointerover", onOver);
  root.addEventListener("pointerout", onOut);
  root.addEventListener("pointerdown", hideTip, true);
  root.addEventListener("scroll", hideTip, true);
  root.addEventListener("keydown", onKey, true);
  addEventListener("blur", hideTip);

  uninstallFn = () => {
    if (!installed) return;
    installed = false;
    hideTip();
    root.removeEventListener("pointerover", onOver);
    root.removeEventListener("pointerout", onOut);
    root.removeEventListener("pointerdown", hideTip, true);
    root.removeEventListener("scroll", hideTip, true);
    root.removeEventListener("keydown", onKey, true);
    removeEventListener("blur", hideTip);
    if (tipNode) { tipNode.remove(); tipNode = null; }
  };
  return uninstallFn;
}
