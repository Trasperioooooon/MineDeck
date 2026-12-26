// 逐项换、一批换与清单移行（MASTER 第 5 节、前端结构第五节）。
// 连着点时递增序号，上一次没换完的立刻作废、从眼下接着换，停下来与直接画完全一致。
// 「减少动态」开着时全部直接同步替换到终点。

import { curve, ms, reduced } from "../core/motion.js";

const tokens = new WeakMap();
const nextTok = el => {
  const n = (tokens.get(el) || 0) + 1;
  tokens.set(el, n);
  return n;
};
const stale = (el, tok) => tokens.get(el) !== tok;

// 只收脚本起的（element.animate）。样式表里的动画和过渡不能动：CSS 动画被取消以后不会自己再起来，
// 新内容里的转圈图标会就此停住。
const cancelSubtree = el => {
  if (typeof el.getAnimations !== "function") return;
  for (const a of el.getAnimations({ subtree: true })) {
    if (a instanceof CSSTransition || a instanceof CSSAnimation) continue;
    try { a.cancel(); } catch { /* 已结束 */ }
  }
};

function applyRender(el, render) {
  if (typeof render === "function") {
    render(el);
  } else if (render instanceof Node) {
    el.replaceChildren(render);
  } else {
    el.textContent = String(render ?? "");
  }
}

const shiftTf = (axis, px) => (px === 0 ? "none" : axis === "x" ? `translateX(${px}px)` : `translateY(${px}px)`);

/**
 * 单个元素内容换（如确认框开关切换时换标题、说明、按钮文字）。
 * render：字符串 | Node | (el) => void。
 */
export async function swapEl(el, render, { dir = 1, axis = "y", shift = 5 } = {}) {
  if (!el) return;
  const tok = nextTok(el);
  cancelSubtree(el);
  if (reduced() || typeof el.animate !== "function") {
    applyRender(el, render);
    return;
  }
  const d = shift * dir;
  const out = el.animate(
    [{ opacity: 1, transform: "none" }, { opacity: 0, transform: shiftTf(axis, -d) }],
    { duration: ms("--dur-out") || 90, easing: curve("--ease-in"), fill: "forwards" },
  );
  await out.finished.then(() => {}, () => {});
  if (stale(el, tok) || !el.isConnected) return;
  applyRender(el, render);
  cancelSubtree(el);
  const inc = el.animate(
    [{ opacity: 0, transform: shiftTf(axis, d) }, { opacity: 1, transform: "none" }],
    { duration: ms("--dur-in") || 220, easing: curve("--ease-out") },
  );
  await inc.finished.then(() => {}, () => {});
}

/**
 * 逐项换：容器内的子项错开 --stagger 淡出，换上新内容后逐项淡入。
 * lockWidth > 0 时钉住旧子项宽度并按变完后的宽度排好新内容，避免宽度变化时文字重排（MASTER 第 5 节）。
 */
export async function swapItems(container, render, { dir = 1, axis = "y", shift = 5, stagger = true, lockWidth = 0, widthEl = null } = {}) {
  if (!container) return;
  const tok = nextTok(container);
  cancelSubtree(container);
  const wTarget = widthEl || container;

  if (reduced() || typeof container.animate !== "function") {
    wTarget.style.width = "";
    applyRender(container, render);
    return;
  }

  const olds = [...container.children];
  const d = shift * dir;
  const gap = stagger ? (ms("--stagger") || 22) : 0;
  const durOut = ms("--dur-out") || 90;
  const durIn = ms("--dur-in") || 220;
  const easeIn = curve("--ease-in");
  const easeOut = curve("--ease-out");

  if (lockWidth > 0) {
    for (const o of olds) o.style.width = Math.round(o.offsetWidth) + "px";
  }

  if (olds.length) {
    const outAnims = olds.map((o, i) => {
      const order = lockWidth > 0 ? 0 : (axis === "x" || dir >= 0 ? i : olds.length - 1 - i) * gap;
      return o.animate(
        [{ opacity: 1, transform: "none" }, { opacity: 0, transform: shiftTf(axis, -d) }],
        { duration: durOut, delay: order, easing: easeIn, fill: "forwards" },
      ).finished.then(() => {}, () => {});
    });
    await Promise.all(outAnims);
  }
  if (stale(container, tok) || !container.isConnected) return;

  if (lockWidth > 0) wTarget.style.width = Math.round(lockWidth) + "px";
  applyRender(container, render);
  cancelSubtree(container);

  const news = [...container.children];
  if (news.length) {
    const inAnims = news.map((n, i) => {
      const order = (axis === "x" || dir >= 0 ? i : news.length - 1 - i) * gap;
      return n.animate(
        [{ opacity: 0, transform: shiftTf(axis, d) }, { opacity: 1, transform: "none" }],
        { duration: durIn, delay: order, easing: easeOut, fill: "backwards" },
      ).finished.then(() => {}, () => {});
    });
    await Promise.all(inAnims);
  }
  if (!stale(container, tok) && lockWidth > 0) wTarget.style.width = "";
}

/**
 * 卡片、行一批换：旧的整块往反方向挪 5px 淡出；新的只给可视区内的子项做错开淡入，滚出屏幕外的不浪费动画。
 * dir = 0（搜索、刷新，无左右之分）：旧的纯淡出，新的从下往上浮 5px。
 * dir = 1 / -1（左右切分类）：旧的往 -5*dir 淡出，新的从 +5*dir 滑入。
 */
export async function swapBatch(container, render, { dir = 0, axis = "x", shift = 5, scrollContainer = null, resetScroll = true } = {}) {
  if (!container) return;
  const tok = nextTok(container);
  cancelSubtree(container);
  const scroller = scrollContainer || container;

  if (reduced() || typeof container.animate !== "function") {
    if (resetScroll) scroller.scrollTop = 0;
    applyRender(container, render);
    return;
  }

  const durOut = ms("--dur-out") || 90;
  const durIn = ms("--dur-in") || 220;
  const gap = ms("--stagger") || 22;
  const easeIn = curve("--ease-in");
  const easeOut = curve("--ease-out");

  const outTf = dir ? shiftTf(axis, -shift * dir) : "none";
  const out = container.animate(
    [{ opacity: 1, transform: "none" }, { opacity: 0, transform: outTf }],
    { duration: durOut, easing: easeIn, fill: "forwards" },
  );
  await out.finished.then(() => {}, () => {});
  if (stale(container, tok) || !container.isConnected) return;

  if (resetScroll) scroller.scrollTop = 0;
  applyRender(container, render);
  cancelSubtree(container);

  const top = scroller.scrollTop;
  const bot = top + (scroller.clientHeight || Infinity);
  const visible = [...container.children].filter(el => {
    const h = el.offsetHeight;
    if (!h) return true;
    if (!(el.offsetTop < bot && el.offsetTop + h > top)) return false;
    // 窄屏里列表不限高、跟着整页滚，它自己的高盖住了所有行，还得看是不是真在屏幕上
    const r = el.getBoundingClientRect();
    return r.bottom > 0 && r.top < innerHeight;
  });

  const inTf = dir ? shiftTf(axis, shift * dir) : `translateY(${shift}px)`;
  await Promise.all(visible.map((el, i) =>
    el.animate(
      [{ opacity: 0, transform: inTf }, { opacity: 1, transform: "none" }],
      { duration: durIn, delay: i * gap, easing: easeOut, fill: "backwards" },
    ).finished.then(() => {}, () => {}),
  ));
}

/**
 * 清单拿掉一行（MASTER 第 5 节「清单加减」）：向右划 32 像素淡掉再收起高度，播完移除节点。
 */
export async function removeRow(el, { slide = 32, gap = 0, delay = 0 } = {}) {
  if (!el || !el.isConnected) return;
  if (reduced() || typeof el.animate !== "function") {
    el.remove();
    return;
  }
  el.style.pointerEvents = "none";
  const h = el.offsetHeight + "px";
  const dur = Math.round((ms("--dur-remove") || 180) * 1.75);
  const anim = el.animate(
    [
      { opacity: 1, transform: "none", height: h, marginBottom: "0px", easing: curve("--ease-in") },
      { opacity: 0, transform: `translateX(${slide}px)`, height: h, marginBottom: "0px", offset: 0.55, easing: curve("--ease-out") },
      { opacity: 0, transform: `translateX(${slide}px)`, height: "0px", marginBottom: gap ? `${-gap}px` : "0px", paddingTop: "0px", paddingBottom: "0px" },
    ],
    { duration: dur, delay, fill: "forwards" },
  );
  await anim.finished.then(() => {}, () => {});
  el.remove();
}
