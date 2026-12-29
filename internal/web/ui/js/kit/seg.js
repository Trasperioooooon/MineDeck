// 分段选（MASTER 第 4.4、6 节、前端结构第五节）：2 到 4 个选项，选中块滑过去。
// 按用途两种大小：size="field"（40 高圆角 10，选中块圆角 6）和 size="pill"（32 高胶囊，选中块胶囊）。

import { h } from "../core/dom.js";
import { setHold } from "./hold.js";
import { createSlider } from "./slide.js";

const normOpt = o => (Array.isArray(o) ? { value: o[0], label: o[1], tip: o[2] || "" } : o);

/**
 * 建一个分段选。
 * opts：
 *   options   [{ value, label, tip?, disabled?, reason? }] 或 [[value, label, tip?], ...]
 *   value     当前值
 *   size      "field"（默认，40 高圆角 10）| "pill"（32 高胶囊）
 *   label     读屏名称（aria-label）
 *   disabled  整组禁用
 *   onChange  (newVal, prevVal) => void
 */
export function createSeg({ options = [], value = "", size = "field", label = "", disabled = false, onChange } = {}) {
  const list = options.map(normOpt);
  let cur = value;
  let isDisabled = !!disabled;

  const box = h("div", {
    class: "k-seg" + (size === "pill" ? " k-seg-pill" : "") + (isDisabled ? " is-disabled" : ""),
    role: "radiogroup",
    "aria-label": label || undefined,
    "aria-disabled": isDisabled ? "true" : undefined,
  });

  const btns = list.map(opt => {
    const on = opt.value === cur;
    const b = h("button", {
      type: "button",
      class: "k-seg-opt" + (on ? " is-on" : ""),
      role: "radio",
      "aria-checked": String(on),
      tabindex: on ? "0" : "-1",
      "data-value": opt.value,
      "data-tip": opt.tip || undefined,
      text: opt.label,
    });
    if (opt.disabled) {
      if (opt.reason) setHold(b, opt.reason);
      else b.setAttribute("aria-disabled", "true");
    }
    box.appendChild(b);
    return b;
  });

  // 初始值不在选项里时，保证第一颗可用项进 Tab 顺序
  if (!btns.some(b => b.classList.contains("is-on"))) {
    const first = btns.find(b => b.getAttribute("aria-disabled") !== "true");
    if (first) first.tabIndex = 0;
  }

  // 各页分配选项宽度的方式不同，按实际文字和图标判断：占进内边距的照旧横排，左右各剩不到 2 px 才算放不下。
  // 复测前恢复横排，以便窗口变宽、字体加载或选项文字缩短后能切回来。
  let slider = createSlider(box, { itemSelector: ".k-seg-opt.is-on", axis: "x" });
  let vertical = false;
  let destroyed = false;
  let lastWidth = 0;
  let room = null; // 外面那一层。控件按内容收缩时，纵排以后外面变宽，自己的宽度不变
  let lastRoom = 0;
  function fit() {
    if (destroyed || !box.isConnected || !box.clientWidth) return;
    if (room !== box.parentElement) {
      if (room) resize.unobserve(room);
      room = box.parentElement;
      resize.observe(room);
    }
    box.classList.remove("is-vertical");
    const range = document.createRange();
    const stack = box.scrollWidth > box.clientWidth + 1 || btns.some(b => {
      if (!b.clientWidth || !b.textContent) return false;
      range.selectNodeContents(b);
      const scale = b.getBoundingClientRect().width / b.offsetWidth;
      return range.getBoundingClientRect().width > (b.clientWidth - 4) * scale;
    });
    box.classList.toggle("is-vertical", stack);
    if (stack !== vertical) {
      vertical = stack;
      slider.destroy();
      slider.el.remove();
      slider = createSlider(box, { itemSelector: ".k-seg-opt.is-on", axis: stack ? "both" : "x" });
    }
    lastWidth = box.clientWidth;
    lastRoom = room.clientWidth;
    slider.place(false);
  }
  // 纵横切换会改变自身高度，等下一帧再写布局，避免在同一轮尺寸通知中再次触发观察器。
  let frame = 0;
  function scheduleFit() {
    if (frame || destroyed) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      fit();
    });
  }
  const resize = new ResizeObserver(() => {
    if (lastWidth !== box.clientWidth || (room && lastRoom !== room.clientWidth)) scheduleFit();
  });
  resize.observe(box);
  const labels = new MutationObserver(records => {
    if (records.some(r => r.target !== box)) scheduleFit();
  });
  labels.observe(box, { subtree: true, childList: true, characterData: true });
  document.fonts.ready.then(scheduleFit);

  function select(val, { animate = true, silent = false } = {}) {
    if (val === cur && btns.some(b => b.dataset.value === val && b.classList.contains("is-on"))) return;
    const prev = cur;
    cur = val;
    for (const b of btns) {
      const on = b.dataset.value === cur;
      b.classList.toggle("is-on", on);
      b.setAttribute("aria-checked", String(on));
      b.tabIndex = on ? 0 : -1;
    }
    slider.place(animate);
    if (!silent && cur !== prev && typeof onChange === "function") onChange(cur, prev);
  }

  box.addEventListener("click", e => {
    if (isDisabled) return;
    const b = e.target instanceof Element ? e.target.closest(".k-seg-opt") : null;
    if (!b || !box.contains(b) || b.getAttribute("aria-disabled") === "true") return;
    select(b.dataset.value, { animate: true, silent: false });
  });

  box.addEventListener("keydown", e => {
    if (isDisabled) return;
    const avail = btns.filter(b => b.getAttribute("aria-disabled") !== "true");
    if (!avail.length) return;
    const idx = avail.indexOf(document.activeElement);
    let next = -1;
    if (e.key === "ArrowRight" || e.key === "ArrowDown") next = idx < 0 ? 0 : (idx + 1) % avail.length;
    else if (e.key === "ArrowLeft" || e.key === "ArrowUp") next = idx < 0 ? avail.length - 1 : (idx - 1 + avail.length) % avail.length;
    else if (e.key === "Home") next = 0;
    else if (e.key === "End") next = avail.length - 1;
    else if ((e.key === " " || e.key === "Enter") && idx >= 0) {
      e.preventDefault();
      select(avail[idx].dataset.value, { animate: true, silent: false });
      return;
    } else return;
    e.preventDefault();
    const target = avail[next];
    target.focus({ preventScroll: true });
    select(target.dataset.value, { animate: true, silent: false });
  });

  scheduleFit();

  return {
    el: box,
    get value() { return cur; },
    setValue(v, opts = {}) { select(v, opts); },
    setDisabled(on) {
      isDisabled = !!on;
      box.classList.toggle("is-disabled", isDisabled);
      if (isDisabled) box.setAttribute("aria-disabled", "true");
      else box.removeAttribute("aria-disabled");
      for (const b of btns) b.tabIndex = !isDisabled && b.classList.contains("is-on") ? 0 : -1;
    },
    place(animate = false) { slider.place(animate); },
    destroy() {
      destroyed = true;
      cancelAnimationFrame(frame);
      labels.disconnect();
      resize.disconnect();
      slider.destroy();
    },
  };
}
