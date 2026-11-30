// 滑动选中框（MASTER 第 5 节、前端结构第五节）：用于分段选、左侧分类/标签、卡片与列表选中指示。
// 用 getBoundingClientRect() 差值除以 zoomK() 换算设计像素，小数等分宽与整页缩放下均准确贴合。

import { reduced } from "../core/motion.js";

const zoomK = () => (document.body && document.body.offsetWidth > 0
  ? document.body.getBoundingClientRect().width / document.body.offsetWidth
  : 1) || 1;

/**
 * 在容器 box 内挂一个滑动选中框。
 * opts：
 *   indicator     选中块元素；不传时自动找 .k-slide-hl，找不到就新建插到最前
 *   itemSelector  当前选中项选择器，默认 ".is-on"
 *   axis          "x" | "y" | "both"，默认 "x"
 */
export function createSlider(box, { indicator = null, itemSelector = ".is-on", axis = "x" } = {}) {
  let hl = indicator || box.querySelector(":scope > .k-slide-hl");
  if (!hl) {
    hl = document.createElement("i");
    hl.className = "k-slide-hl";
    hl.setAttribute("aria-hidden", "true");
    box.prepend(hl);
  }

  let placed = false;

  function place(targetOrAnim, animOpt) {
    let target = null;
    let animate = true;
    if (targetOrAnim instanceof Element) {
      target = targetOrAnim;
      animate = animOpt !== false;
    } else {
      target = box.querySelector(itemSelector);
      animate = targetOrAnim !== false;
    }
    if (!target || !box.offsetWidth) {
      hl.style.opacity = "0";
      return;
    }

    const k = zoomK();
    const bb = box.getBoundingClientRect();
    const ob = target.getBoundingClientRect();
    const x = (ob.left - bb.left) / k + box.scrollLeft - box.clientLeft;
    const y = (ob.top - bb.top) / k + box.scrollTop - box.clientTop;
    const w = ob.width / k;
    const h = ob.height / k;

    const instant = !placed || !animate || reduced();
    if (instant) hl.style.transition = "none";

    hl.style.opacity = "";
    if (axis === "y") {
      hl.style.transform = `translateY(${y}px)`;
      hl.style.height = `${h}px`;
    } else if (axis === "both") {
      hl.style.transform = `translate(${x}px, ${y}px)`;
      hl.style.width = `${w}px`;
      hl.style.height = `${h}px`;
    } else {
      hl.style.transform = `translateX(${x}px)`;
      hl.style.width = `${w}px`;
    }

    if (instant) {
      void hl.offsetWidth;
      hl.style.transition = "";
      placed = true;
    }
  }

  let ro = null;
  if (typeof ResizeObserver === "function") {
    ro = new ResizeObserver(() => place(false));
    ro.observe(box);
  }
  const onResize = () => place(false);
  addEventListener("resize", onResize);

  return {
    el: hl,
    place,
    destroy() {
      if (ro) ro.disconnect();
      removeEventListener("resize", onResize);
    },
  };
}
