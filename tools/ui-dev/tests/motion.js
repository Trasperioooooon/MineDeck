"use strict";

// 文件列表和菜单先退场再入场。每帧重新看，才能等到退场结束后才创建的那一批动画。
// 长期循环的进度条不影响点击位置；页面一直不稳定时按 Playwright 的超时失败。
const waitForMotion = (page, selector) => page.waitForFunction(sel =>
  [...document.querySelectorAll(sel)].every(el =>
    !el.getAnimations({ subtree: true }).some(a => a.playState === "running" &&
      a.effect && Number.isFinite(a.effect.getComputedTiming().endTime))), selector);

module.exports = { waitForMotion };
