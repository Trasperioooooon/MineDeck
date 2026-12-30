// 全局悬停提示（MASTER 第 5 节「悬停提示」、前端结构第五节）。
// 全局装一次（installTip），元素上写 data-tip 就有，不用浏览器的 title。
// 鼠标停 400ms 出来；刚看过一个、300ms 内移到下一个马上出；菜单里的项弹在菜单旁边。
// 坐标除以 zoomK() 换算回逻辑设计像素，整页等比缩放（document.documentElement.style.zoom）下位置仍准确。
// 窄屏（env.isNarrow）里手指没有悬停，换两个办法看同一份说明，各页不用另做：
//   - 长按 0.45 秒：任何带 data-tip 的东西都弹，松手以后这一下不算点击；
//   - 点一下：点了本来就没有动作的（名字旁的说明字、灰着的键和菜单项）直接弹。写成按键、其实点了什么也不做的，加 data-tip-tap。
// 能打字的地方不管：长按留给系统的选字和粘贴。
// 弹出来的停在那里，再碰别处、滚动时收起。灰着的键里「条件没满足」那种由 kit/hold.js 弹，这里不重复。

import { viewH, viewW, zoomK } from "../core/dom.js";
import { env } from "../core/env.js";
import { reduced } from "../core/motion.js";

const DELAY_MS = 400;
const WARM_MS = 300;
const GAP = 8;
const PAD = 8;
export const PRESS_MS = 450; // 长按多久弹
export const PRESS_MOVE = 10; // 手指挪出这么多就不算按着（在滚动）
const EAT_MS = 400; // 长按弹过说明以后，松手跟着来的点击在这么久以内都不算

const ACTIONABLE = 'button, a[href], input, textarea, select, summary, label, [role="button"], [role="switch"], [role="tab"], [role="radio"], [role="checkbox"], [role="menuitem"], [role="option"], [role="slider"], [contenteditable="true"]';

const EDITABLE = 'input:not([type="checkbox"]):not([type="radio"]):not([type="range"]), textarea, [contenteditable="true"]';

let tipNode = null;
let curEl = null;
let described = null;
let keyboardInput = false;
let focusWatch = null;
let timer = 0;
let raf = 0;
let lastHide = -Infinity;
let installed = false;
let uninstallFn = null;

function ensureTip() {
  if (tipNode && tipNode.isConnected) return tipNode;
  const host = document.getElementById("tips") || document.body;
  tipNode = document.createElement("div");
  tipNode.id = "md-tip";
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
  const mr = menu && menu.getBoundingClientRect();
  const m = mr && { left: mr.left / k, right: mr.right / k };
  const right = !!m && m.right + GAP + w <= vw - PAD;
  // 手机上菜单两边都放不下：照平常的，弹在这一项的上面或下面
  if (m && (right || !env.isNarrow || m.left - GAP - w >= PAD)) {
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
  if (described) {
    focusWatch.disconnect();
    const ids = (described.getAttribute("aria-describedby") || "").split(/\s+/).filter(id => id && id !== tipNode.id);
    if (ids.length) described.setAttribute("aria-describedby", ids.join(" "));
    else described.removeAttribute("aria-describedby");
    described = null;
  }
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
  // 键盘聚焦和按回车主动查看禁用原因共用同一份关联。
  const target = document.activeElement;
  if (keyboardInput && target && el.contains(target)) {
    const ids = target.getAttribute("aria-describedby") || "";
    target.setAttribute("aria-describedby", (ids + " " + tipNode.id).trim());
    described = target;
    // WebKit 在节点被移除或禁用时可能不派发 focusout。只在键盘提示显示期间监听。
    focusWatch ??= new MutationObserver(() => {
      if (described && (!described.isConnected || described.disabled || described !== document.activeElement)) hideTip();
    });
    focusWatch.observe(document, { childList: true, subtree: true, attributeFilter: ["disabled"] });
  }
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

  // 底部胶囊自管提示，步进数字在编辑时不弹。
  const anchor = target => {
    const el = target instanceof Element ? target.closest("[data-tip]") : null;
    return el && !el.closest("#dock") && !el.querySelector(":scope > .k-step-in") ? el : null;
  };
  const onOver = e => {
    if (e.pointerType === "touch" && env.isNarrow) return; // 手指走下面的长按和点一下
    const el = anchor(e.target);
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
    if (!curEl || (e.pointerType === "touch" && env.isNarrow)) return;
    const next = e.relatedTarget instanceof Element ? e.relatedTarget.closest("[data-tip]") : null;
    if (next !== curEl) hideTip();
  };
  // 只有这些键会把焦点移到别的控件上。打字、Alt、Ctrl 等其余按键不算键盘导航：否则只用鼠标的人切走窗口再回来时，
  // 仍有焦点的控件会弹出提示；在搜索框里打字时提示也一直留着，抢走本该清空搜索框的那一次 Esc。
  const NAV_KEY = /^(Tab|Arrow|Home$|End$|Page)/;
  let navigating = false;
  const onKey = e => {
    if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：选字的方向键不算键盘导航，提示由下面的 onText 收
    // 按键激活控件或打字时收起键盘提示：Enter、空格或 Esc 可能移除控件，或在弹层关闭时把焦点还给触发器。
    keyboardInput = true;
    navigating = NAV_KEY.test(e.key);
    if (e.key === "Escape") {
      // 菜单也在捕获阶段接 Esc。键盘提示可见时先只收提示，保留下层表单。
      // 能打字的地方不拦：搜索框的清空、步进框的还原数值由输入框自己处理，按一次就要生效。
      if (described && !described.matches(EDITABLE) && tipNode.classList.contains("is-on")) {
        e.preventDefault();
        e.stopImmediatePropagation();
      }
      hideTip();
    } else if (!navigating && described) hideTip();
  };
  // 输入法组字时的按键不进 onKey，粘贴、语音输入可能没有按键：这个控件里一有文字输入就收起键盘提示
  const onText = e => { if (e.target === described) hideTip(); };
  const onDown = () => { navigating = keyboardInput = false; hideTip(); };
  const onFocus = e => {
    if (!navigating) return;
    const target = e.target, el = anchor(target);
    hideTip();
    if (!el?.dataset.tip) return;
    // Tab 和菜单方向键可能先把目标滚入视口，等滚动完成再定位。
    raf = requestAnimationFrame(() => {
      raf = 0;
      if (document.activeElement !== target || !el.isConnected || !el.dataset.tip) return;
      showTip(el);
    });
  };
  const onBlur = e => { if (e.target === described) hideTip(); };
  const onScroll = () => { if (curEl) hideTip(); };
  // 窗口失焦后再回来，浏览器会给原来有焦点的控件再派发一次 focusin。那不是键盘导航，不弹提示
  const onWindowBlur = () => { navigating = false; hideTip(); };

  // ---- 窄屏里的手指：长按、点一下 ----
  let press = null; // { el, x, y, shown }：正按着的带说明的东西
  let pressTimer = 0;
  let eatClick = false; // 长按弹过说明，松手时跟着来的那一下点击不算
  const endPress = () => { clearTimeout(pressTimer); pressTimer = 0; press = null; };
  const onTouchDown = e => {
    endPress();
    eatClick = false;
    if (e.pointerType !== "touch" || !e.isPrimary || !env.isNarrow) return;
    const hit = e.target instanceof Element ? e.target : null;
    const el = hit && !hit.closest(EDITABLE) ? hit.closest("[data-tip]") : null;
    if (!el || !el.dataset.tip) return;
    press = { el, x: e.clientX, y: e.clientY, shown: false };
    pressTimer = setTimeout(() => {
      if (!press) return;
      press.shown = eatClick = true;
      showTip(press.el);
    }, PRESS_MS);
  };
  const onTouchMove = e => {
    if (press && !press.shown && Math.hypot(e.clientX - press.x, e.clientY - press.y) > PRESS_MOVE) endPress();
  };
  const onTouchUp = e => {
    const p = press;
    endPress();
    if (eatClick) setTimeout(() => { eatClick = false; }, EAT_MS); // 松手以后的点击马上就来；过后别的点击（键盘、脚本触发的）不拦
    if (!p || p.shown || !p.el.isConnected) return;
    // 点了有动作的不弹：离得最近的那个能点的东西没灰着。灰着的键带 data-hold 的由 hold.js 在 click 里弹
    const act = e.target instanceof Element ? e.target.closest(ACTIONABLE) : null;
    const off = act && (act.disabled || act.getAttribute("aria-disabled") === "true");
    if (act && !p.el.hasAttribute("data-tip-tap") && (!off || act.hasAttribute("data-hold"))) return;
    showTip(p.el);
  };
  const onTouchCancel = () => { endPress(); eatClick = false; }; // 变成了滚动、被系统接走：后面不会有点击了
  const onClickAfterPress = e => {
    if (!eatClick) return;
    eatClick = false;
    e.preventDefault();
    e.stopImmediatePropagation();
  };
  const onContextMenu = e => { if (press || eatClick) e.preventDefault(); }; // 长按链接、图片时浏览器自己的菜单

  root.addEventListener("pointerover", onOver);
  root.addEventListener("pointerout", onOut);
  root.addEventListener("pointerdown", onDown, true);
  root.addEventListener("focusin", onFocus, true);
  root.addEventListener("focusout", onBlur, true);
  root.addEventListener("pointerdown", onTouchDown, true);
  root.addEventListener("pointermove", onTouchMove, true);
  root.addEventListener("pointerup", onTouchUp, true);
  root.addEventListener("pointercancel", onTouchCancel, true);
  root.addEventListener("click", onClickAfterPress, true);
  root.addEventListener("contextmenu", onContextMenu, true);
  root.addEventListener("scroll", onScroll, true);
  root.addEventListener("keydown", onKey, true);
  root.addEventListener("compositionstart", onText, true);
  root.addEventListener("input", onText, true);
  addEventListener("blur", onWindowBlur);

  uninstallFn = () => {
    if (!installed) return;
    installed = keyboardInput = false;
    hideTip();
    root.removeEventListener("pointerover", onOver);
    root.removeEventListener("pointerout", onOut);
    root.removeEventListener("pointerdown", onDown, true);
    root.removeEventListener("focusin", onFocus, true);
    root.removeEventListener("focusout", onBlur, true);
    root.removeEventListener("pointerdown", onTouchDown, true);
    root.removeEventListener("pointermove", onTouchMove, true);
    root.removeEventListener("pointerup", onTouchUp, true);
    root.removeEventListener("pointercancel", onTouchCancel, true);
    root.removeEventListener("click", onClickAfterPress, true);
    root.removeEventListener("contextmenu", onContextMenu, true);
    endPress();
    root.removeEventListener("scroll", onScroll, true);
    root.removeEventListener("keydown", onKey, true);
    root.removeEventListener("compositionstart", onText, true);
    root.removeEventListener("input", onText, true);
    removeEventListener("blur", onWindowBlur);
    if (tipNode) { tipNode.remove(); tipNode = null; }
  };
  return uninstallFn;
}
