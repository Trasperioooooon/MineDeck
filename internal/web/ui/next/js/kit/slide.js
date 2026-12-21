// 滑动选中框（MASTER 第 5 节、前端结构第五节）：用于分段选、左侧分类/标签、卡片与列表选中指示。
// 用 getBoundingClientRect() 差值除以 zoomK() 换算设计像素，小数等分宽与整页缩放下均准确贴合。

import { zoomK } from "../core/dom.js";
import { env } from "../core/env.js";
import { reduced } from "../core/motion.js";

/**
 * 在容器 box 内挂一个滑动选中框。
 * opts：
 *   indicator     选中块元素；不传时自动找 .k-slide-hl，找不到就新建插到最前
 *   itemSelector  当前选中项选择器，默认 ".is-on"
 *   axis          "x" | "y" | "both"，默认 "x"
 *   narrowAxis    窄屏（env.isNarrow）里改用的方向，不给就同 axis：左边竖着的一栏（.k-side）在窄屏里横过来排时用，
 *                 这时顺带把选中的那一项滚到条的正中，免得它在屏幕外面
 *   narrowFollow  横过来时改跟着哪一项滚（选择器）：选中的标签下面还有选中的子页时，要看得见的是子页。找不到就跟选中的那一项
 */
export function createSlider(box, { indicator = null, itemSelector = ".is-on", axis = "x", narrowAxis = axis, narrowFollow = "" } = {}) {
  let hl = indicator || box.querySelector(":scope > .k-slide-hl");
  if (!hl) {
    hl = document.createElement("i");
    hl.className = "k-slide-hl";
    hl.setAttribute("aria-hidden", "true");
    box.prepend(hl);
  }

  let placed = false;
  let lastAxis = axis;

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
    const ax = env.isNarrow ? narrowAxis : axis;
    if (ax !== lastAxis) { lastAxis = ax; hl.style.width = hl.style.height = ""; } // 换了方向，上一种写死的宽高不留
    if (ax === "y") {
      hl.style.transform = `translateY(${y}px)`;
      hl.style.height = `${h}px`;
    } else if (ax === "both") {
      hl.style.transform = `translate(${x}px, ${y}px)`;
      hl.style.width = `${w}px`;
      hl.style.height = `${h}px`;
    } else {
      hl.style.transform = `translateX(${x}px)`;
      hl.style.width = `${w}px`;
    }

    if (ax !== axis) {
      const sub = narrowFollow && box.querySelector(narrowFollow);
      const fb = sub ? sub.getBoundingClientRect() : ob;
      const mid = fb.left - bb.left + box.scrollLeft - box.clientLeft - (box.clientWidth - fb.width) / 2;
      box.scrollTo({ left: Math.max(0, mid), behavior: instant ? "instant" : "smooth" });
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
