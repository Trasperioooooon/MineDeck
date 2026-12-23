// 拦下一步时的晃动反馈（MASTER 第 5 节「反馈」：-6、5、-3 像素，--dur-shake，--ease-slide）。
// 「减少动态」开着时不播动画，直接落定。

import { curve, ms, reduced } from "../core/motion.js";

const running = new WeakMap();

/** 让元素左右晃一下。连着调时先停掉上一次，不叠位移。返回播完的 Promise。 */
export function shake(el) {
  if (!el || typeof el.animate !== "function" || reduced()) return Promise.resolve();
  const prev = running.get(el);
  if (prev) {
    try { prev.cancel(); } catch { /* 已经结束了 */ }
  }
  const anim = el.animate(
    [
      { transform: "none" },
      { transform: "translateX(-6px)" },
      { transform: "translateX(5px)" },
      { transform: "translateX(-3px)" },
      { transform: "none" },
    ],
    { duration: ms("--dur-shake") || 360, easing: curve("--ease-slide") },
  );
  running.set(el, anim);
  return anim.finished.then(
    () => { if (running.get(el) === anim) running.delete(el); },
    () => { if (running.get(el) === anim) running.delete(el); },
  );
}
