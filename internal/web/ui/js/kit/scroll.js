// 滚动（MASTER 第 6 节「滚动」、前端结构第五节）：全站不出现系统滚动条。
// 提供三种滚动控制器：
//   1. attachVScroll：竖向列表、代码块、多行文本框（细滚动条 + 两头 28px 淡出 + 离底 160px 取下一批）
//   2. attachRail：横着滑的长排（伸进页边 40px 渐隐 + 圆形左右箭头 + 拖动超过 4px 才算拖 + 甩动无极惯性滑行）
//   3. attachStrip：小的横排框（两头 28px 淡出 + 滚轮横滚 + 可选两头 44px 鼠标悬边自动滑）
// 拖拽差值与悬边坐标全部除以 zoomK() 换算为设计像素。
//
// 三种控制器的 destroy() 都只解绑（监听、ResizeObserver、定时器和排着的帧），不拆自己建的东西：包出来的外层、管限高和裁剪的类名、
// 细滚动条和左右箭头留在原处，跟着所在的容器一起被拿掉（长排正在滑的时候会停下来、去掉 is-dragging，别的不动）。
// 页面的 unmount()、弹窗和菜单关闭时的收尾跑完以后，容器都还要在屏幕上留一小段退场动画（前端结构第四节），
// 收尾时拆掉这些东西，列表就在还看得见的时候失去限高和裁剪，伸出面板。

import { h, viewH, zoomK } from "../core/dom.js";
import { env } from "../core/env.js";
import { reduced } from "../core/motion.js";
import { icon } from "../lib/icons.js";

/**
 * 竖向细滚动条（兼容普通列表容器、代码块与 <textarea>）。
 * target：滚动元素（或 { wrap, list }）。若传入单个元素且未套 .k-scroll，会自动包一层 .k-scroll 并在右侧盖细条。
 * opts：
 *   onMore     离底不超过 threshold 时调用（支持返回 Promise，进行中防重入）。窄屏里列表不限高、跟着整页滚的，
 *              改看列表的底边离屏幕底边多远（外面那一页滚动时也算），页面不用管是谁在滚
 *   threshold  触发 onMore 的离底距离，默认 160（MASTER 第 6 节）
 *   fade       是否启用两头 28px 淡出，默认 true
 * 返回的 destroy() 不把外层拆回原样（见文件开头）。同一个元素要接着用的，再 attachVScroll 一次：认得出已有的外层和细滚动条，不多包一层。
 */
export function attachVScroll(target, { onMore = null, threshold = 160, fade = true } = {}) {
  let wrap, list;
  if (target && target.wrap && target.list) {
    wrap = target.wrap;
    list = target.list;
  } else if (target instanceof Element) {
    if (target.classList.contains("k-scroll")) {
      wrap = target;
      list = target.querySelector(":scope > .k-scroll-body") || target.firstElementChild;
    } else if (target.parentElement && target.parentElement.classList.contains("k-scroll")) {
      wrap = target.parentElement;
      list = target;
    } else {
      wrap = document.createElement("div");
      wrap.className = "k-scroll";
      if (target.parentNode) target.parentNode.insertBefore(wrap, target);
      wrap.appendChild(target);
      list = target;
    }
  }
  if (!wrap || !list) return { wrap: null, list: null, paint() {}, scrollTo() {}, destroy() {} };

  wrap.classList.add("k-scroll");
  list.classList.add("k-scroll-body");

  let thumb = wrap.querySelector(":scope > .k-thumb");
  if (!thumb) {
    thumb = document.createElement("i");
    thumb.className = "k-thumb";
    thumb.setAttribute("aria-hidden", "true");
    wrap.appendChild(thumb);
  }

  let idleTimer = 0;
  let loadingMore = false;
  let lastMoreSh = 0;
  let destroyed = false;
  let rafPage = 0;
  // 窄屏里带着这个列表滚的那一页。只有要 onMore 的才问
  const pageScroller = () => (onMore && env.isNarrow ? list.closest(".pg") : null);

  const paint = () => {
    if (destroyed) return;
    const ch = list.clientHeight;
    const sh = list.scrollHeight;
    const st = list.scrollTop;
    // 窄屏下跟随整页滚动的列表，行入场时的位移也会增加 scrollHeight。
    const scrollable = sh > ch + 1 && (!env.isNarrow || getComputedStyle(list).overflowY !== "visible");
    // 细条的显示条件与淡出的 2px 容差一致。翻页仍按原来的 1px 容差判断。
    const fits = !scrollable || sh <= ch + 2;
    wrap.classList.toggle("is-fits", fits);
    wrap.classList.toggle("can-up", fade && !fits && st > 2);
    wrap.classList.toggle("can-down", fade && !fits && st + ch < sh - 2);
    if (!fits && ch > 0) {
      const topOff = list.offsetTop;
      const th = Math.max(28, Math.round(ch * ch / sh));
      const travel = Math.max(1, ch - th);
      const pos = topOff + Math.round((st / (sh - ch)) * travel);
      thumb.style.height = th + "px";
      thumb.style.top = pos + "px";
    }
    const byPage = !scrollable && !!pageScroller(); // 列表自己不滚、跟着整页滚（只在窄屏里有）
    const nearEnd = byPage
      ? ch > 0 && list.getBoundingClientRect().bottom <= viewH() + threshold
      : scrollable && st + ch >= sh - threshold;
    if (!nearEnd) {
      // 正在取下一批时不清：占位的骨架把列表撑长、暂时离开了底边，取失败骨架拿掉又回到底边，清了就会一遍遍地重发
      if (!loadingMore) lastMoreSh = 0;
    } else if (onMore && !loadingMore && sh !== lastMoreSh) {
      // 记住本次触发时的内容高度：没新增数据时不重复触发，避免无更多数据时死循环
      lastMoreSh = sh;
      loadingMore = true;
      Promise.resolve().then(() => onMore()).catch(reportError).finally(() => {
        loadingMore = false;
        if (!destroyed && list.scrollHeight !== sh) paint();
      });
    }
  };

  const onScroll = () => {
    paint();
    wrap.classList.add("is-scrolling");
    clearTimeout(idleTimer);
    idleTimer = setTimeout(() => wrap.classList.remove("is-scrolling"), 700);
  };

  const onInput = () => paint();

  const onPageScroll = e => {
    if (rafPage || e.target !== pageScroller()) return;
    rafPage = requestAnimationFrame(() => { rafPage = 0; paint(); });
  };

  const onThumbDown = e => {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    try { thumb.setPointerCapture(e.pointerId); } catch { /* 指针不可捕获 */ }
    thumb.classList.add("is-drag");
    const y0 = e.clientY;
    const s0 = list.scrollTop;
    const k = zoomK();
    const denom = Math.max(1, list.clientHeight - thumb.offsetHeight);
    const ratio = (list.scrollHeight - list.clientHeight) / denom;
    const move = ev => {
      list.scrollTop = s0 + ((ev.clientY - y0) / k) * ratio;
    };
    const up = () => {
      thumb.classList.remove("is-drag");
      thumb.removeEventListener("pointermove", move);
      thumb.removeEventListener("pointerup", up);
      thumb.removeEventListener("pointercancel", up);
    };
    thumb.addEventListener("pointermove", move);
    thumb.addEventListener("pointerup", up);
    thumb.addEventListener("pointercancel", up);
  };

  list.addEventListener("scroll", onScroll, { passive: true });
  if (list.tagName === "TEXTAREA") list.addEventListener("input", onInput);
  thumb.addEventListener("pointerdown", onThumbDown);

  let ro = null;
  if (typeof ResizeObserver === "function") {
    ro = new ResizeObserver(paint);
    ro.observe(list);
    if (list.firstElementChild) ro.observe(list.firstElementChild);
  }
  const onWinResize = () => paint();
  addEventListener("resize", onWinResize);
  if (onMore) document.addEventListener("scroll", onPageScroll, { capture: true, passive: true });
  paint();

  return {
    wrap,
    list,
    thumb,
    paint,
    scrollTo(top, smooth = false) {
      list.scrollTo({ top, behavior: smooth && !reduced() ? "smooth" : "instant" });
      paint();
    },
    destroy() {
      destroyed = true;
      clearTimeout(idleTimer);
      list.removeEventListener("scroll", onScroll);
      if (list.tagName === "TEXTAREA") list.removeEventListener("input", onInput);
      thumb.removeEventListener("pointerdown", onThumbDown);
      removeEventListener("resize", onWinResize);
      document.removeEventListener("scroll", onPageScroll, true);
      cancelAnimationFrame(rafPage);
      if (ro) ro.disconnect();
    },
  };
}

/**
 * 横向长排滚动（首页的收藏、「其他」）：伸进页边 40px 渐隐，悬停两边出圆形箭头，按住拖超过 4px 才算拖，甩手惯性滑行。
 * 普通滚轮不拿来横滑，免得截住翻页。
 * step：() => number | number，点左右箭头每次移动的像素。
 */
export function attachRail(wrap, track, { step = 365, prevLabel = "向左滑动", nextLabel = "向右滑动" } = {}) {
  wrap.classList.add("k-rail");
  track.classList.add("k-rail-track");

  let prevBtn = wrap.querySelector(":scope > .k-rail-nav.is-prev");
  let nextBtn = wrap.querySelector(":scope > .k-rail-nav.is-next");
  if (!prevBtn) {
    prevBtn = h("button", { type: "button", class: "k-rail-nav is-prev", "aria-label": prevLabel, html: icon("chevronLeft") });
    wrap.appendChild(prevBtn);
  }
  if (!nextBtn) {
    nextBtn = h("button", { type: "button", class: "k-rail-nav is-next", "aria-label": nextLabel, html: icon("chevronRight") });
    wrap.appendChild(nextBtn);
  }

  let drag = null;
  let glide = 0;
  let justDragged = false;
  let rafEdge = 0;

  const paint = () => {
    const canLeft = track.scrollLeft > 4;
    const canRight = track.scrollLeft + track.clientWidth < track.scrollWidth - 4;
    wrap.classList.toggle("can-left", canLeft);
    wrap.classList.toggle("can-right", canRight);
  };
  const stopGlide = () => {
    cancelAnimationFrame(glide);
    glide = 0;
    track.classList.remove("is-dragging");
  };
  const stepPx = () => (typeof step === "function" ? step() : step) || 320;
  const nudge = dir => {
    stopGlide();
    track.scrollBy({ left: dir * stepPx(), behavior: reduced() ? "instant" : "smooth" });
    requestAnimationFrame(paint);
  };

  const onPrev = () => nudge(-1);
  const onNext = () => nudge(1);
  const onScroll = () => {
    cancelAnimationFrame(rafEdge);
    rafEdge = requestAnimationFrame(paint);
  };
  const onDown = e => {
    stopGlide();
    if (e.pointerType === "touch" && env.isNarrow) return; // 手机上交给浏览器自己滑，不和它抢
    if (e.button !== 0 || (e.target instanceof Element && e.target.closest("button, a, input, select, textarea"))) return;
    drag = { x: e.clientX, left: track.scrollLeft, moved: false, id: e.pointerId, lastX: e.clientX, lastT: e.timeStamp, v: 0 };
  };
  const onMove = e => {
    if (!drag) return;
    const k = zoomK();
    const dx = (e.clientX - drag.x) / k;
    if (!drag.moved && Math.abs(dx) > 4) {
      drag.moved = true;
      track.classList.add("is-dragging");
      try { track.setPointerCapture(drag.id); } catch { /* 指针不在了 */ }
    }
    if (!drag.moved) return;
    track.scrollLeft = drag.left - dx;
    const dt = e.timeStamp - drag.lastT;
    if (dt > 0) drag.v = 0.8 * (((e.clientX - drag.lastX) / k) / dt) + 0.2 * drag.v;
    drag.lastX = e.clientX;
    drag.lastT = e.timeStamp;
    paint();
  };
  const onUp = e => {
    if (!drag) return;
    const { moved, lastT } = drag;
    let v = e.type === "pointerup" && e.timeStamp - lastT < 80 ? drag.v : 0;
    drag = null;
    if (!moved) return;
    justDragged = true;
    setTimeout(() => { justDragged = false; }, 0);
    if (reduced() || Math.abs(v) < 0.05) {
      track.classList.remove("is-dragging");
      return;
    }
    let t0 = performance.now();
    const frame = now => {
      const dt = Math.min(32, now - t0);
      t0 = now;
      const before = track.scrollLeft;
      track.scrollLeft -= v * dt;
      v *= Math.pow(0.94, dt / 16);
      paint();
      if (Math.abs(v) < 0.02 || track.scrollLeft === before) return stopGlide();
      glide = requestAnimationFrame(frame);
    };
    glide = requestAnimationFrame(frame);
  };
  const onClickCapture = e => {
    if (justDragged) {
      e.stopPropagation();
      e.preventDefault();
      justDragged = false;
    }
  };

  prevBtn.addEventListener("click", onPrev);
  nextBtn.addEventListener("click", onNext);
  track.addEventListener("scroll", onScroll, { passive: true });
  track.addEventListener("pointerdown", onDown);
  track.addEventListener("pointermove", onMove);
  track.addEventListener("pointerup", onUp);
  track.addEventListener("pointercancel", onUp);
  track.addEventListener("click", onClickCapture, true);
  track.addEventListener("wheel", stopGlide, { passive: true });

  let ro = null;
  if (typeof ResizeObserver === "function") {
    ro = new ResizeObserver(paint);
    ro.observe(track);
  }
  addEventListener("resize", paint);
  paint();

  return {
    paint,
    reset() {
      stopGlide();
      track.scrollTo({ left: 0, behavior: "instant" });
      paint();
    },
    destroy() {
      stopGlide();
      cancelAnimationFrame(rafEdge);
      prevBtn.removeEventListener("click", onPrev);
      nextBtn.removeEventListener("click", onNext);
      track.removeEventListener("scroll", onScroll);
      track.removeEventListener("pointerdown", onDown);
      track.removeEventListener("pointermove", onMove);
      track.removeEventListener("pointerup", onUp);
      track.removeEventListener("pointercancel", onUp);
      track.removeEventListener("click", onClickCapture, true);
      track.removeEventListener("wheel", stopGlide);
      removeEventListener("resize", paint);
      if (ro) ro.disconnect();
    },
  };
}

/**
 * 小的横排框（分类片、白名单名单框）：两头 28px 淡出，滚轮可横滚。
 * edgeScroll 为 true 时，鼠标移到左右 44 像素以内自动向那边滑动，越靠边越快（减少动态时关闭自动滑边）。
 */
export function attachStrip(wrap, track, { edgeScroll = false, edgeZone = 44 } = {}) {
  wrap.classList.add("k-strip");
  track.classList.add("k-strip-track");

  let v = 0;
  let raf = 0;

  const paint = () => {
    const max = track.scrollWidth - track.clientWidth;
    wrap.classList.toggle("can-left", track.scrollLeft > 1);
    wrap.classList.toggle("can-right", track.scrollLeft < max - 1);
  };
  const tick = () => {
    if (!v) { raf = 0; return; }
    track.scrollLeft += v;
    paint();
    raf = requestAnimationFrame(tick);
  };
  const onWheel = e => {
    if (track.scrollWidth <= track.clientWidth) return;
    if (Math.abs(e.deltaX) > Math.abs(e.deltaY)) return;
    e.preventDefault();
    track.scrollLeft += Math.round(e.deltaY);
    paint();
  };
  const onMove = e => {
    if (!edgeScroll || reduced()) return;
    const k = zoomK();
    const r = track.getBoundingClientRect();
    const x = (e.clientX - r.left) / k;
    const w = r.width / k;
    const max = track.scrollWidth - track.clientWidth;
    if (x < edgeZone && track.scrollLeft > 0) v = -Math.ceil((edgeZone - x) / 5);
    else if (x > w - edgeZone && track.scrollLeft < max) v = Math.ceil((x - w + edgeZone) / 5);
    else v = 0;
    if (v && !raf) raf = requestAnimationFrame(tick);
  };
  const onLeave = () => { v = 0; };

  track.addEventListener("scroll", paint, { passive: true });
  track.addEventListener("wheel", onWheel, { passive: false });
  if (edgeScroll) {
    track.addEventListener("pointermove", onMove);
    track.addEventListener("pointerleave", onLeave);
  }

  let ro = null;
  if (typeof ResizeObserver === "function") {
    ro = new ResizeObserver(paint);
    ro.observe(track);
  }
  addEventListener("resize", paint);
  paint();

  return {
    paint,
    destroy() {
      v = 0;
      cancelAnimationFrame(raf);
      track.removeEventListener("scroll", paint);
      track.removeEventListener("wheel", onWheel);
      if (edgeScroll) {
        track.removeEventListener("pointermove", onMove);
        track.removeEventListener("pointerleave", onLeave);
      }
      removeEventListener("resize", paint);
      if (ro) ro.disconnect();
    },
  };
}
