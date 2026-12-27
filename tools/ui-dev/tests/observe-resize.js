"use strict";

// 记录观察器还在观察的节点，包括已经从页面移走的。只看当前页面的 DOM 会漏掉未销毁的控制器。
const trackResize = ctx => ctx.addInitScript(() => {
  const targets = new Map();
  window.ResizeObserver = class extends ResizeObserver {
    observe(el, opts) {
      super.observe(el, opts);
      if (!targets.has(this)) targets.set(this, new Set());
      targets.get(this).add(el);
    }
    unobserve(el) {
      super.unobserve(el);
      targets.get(this)?.delete(el);
    }
    disconnect() {
      super.disconnect();
      targets.delete(this);
    }
  };
  window.__observed = sel => [...targets.values()].filter(nodes => [...nodes].some(el => el.matches(sel))).length;
});

const observed = (page, sel) => page.evaluate(s => window.__observed(s), sel);
module.exports = { trackResize, observed };
