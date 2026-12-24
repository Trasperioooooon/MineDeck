// 条件没满足的键与无事可做的键（MASTER 第 6 节、前端结构第五节）。
// 看着都是灰着的中性灰按钮（aria-disabled="true"），区别只在点了以后：
//   - 条件没满足（setHold / data-hold）：拦截原点击，把要改的那一处标红 1.6 秒、晃一下、落焦点、弹出原因；没有可改的目标就在键上直接弹出原因。
//   - 无事可做（setIdle / data-idle）：拦截原点击，静默无反应。
// hold.js 不认识具体表单，标红目标由调用方以元素、选择器或回调形式告知。

import { shake } from "./shake.js";
import { setTip, showTip } from "./tip.js";

const MARK_MS = 1600;
const FOCUSABLE = 'input:not([disabled]), textarea:not([disabled]), select:not([disabled]), button:not([disabled]), [tabindex]:not([tabindex="-1"])';

const bindings = new WeakMap();
const timers = new WeakMap();
let installed = false;
let uninstallFn = null;

function resolveTarget(target) {
  if (!target) return null;
  if (typeof target === "function") return target() || null;
  if (typeof target === "string") return document.querySelector(target);
  return target instanceof Element ? target : null;
}

function focusInside(el) {
  if (!el || !el.isConnected) return;
  const f = el.matches(FOCUSABLE) ? el : el.querySelector(FOCUSABLE);
  if (f && typeof f.focus === "function") f.focus({ preventScroll: true });
}

/** 给目标元素标红 1.6 秒、晃一下并把光标落过去；why 非空时在 anchor（或目标）上弹出原因。 */
export function triggerHold(anchor, { why = "", target = null, onHold = null } = {}) {
  const el = resolveTarget(target);
  if (el) {
    el.classList.remove("k-held-bad");
    void el.offsetWidth;
    el.classList.add("k-held-bad");
    clearTimeout(timers.get(el));
    timers.set(el, setTimeout(() => {
      el.classList.remove("k-held-bad");
      timers.delete(el);
    }, MARK_MS));
    shake(el);
    focusInside(el);
  }
  if (typeof onHold === "function") onHold({ anchor, target: el, why });
  if (why) showTip(anchor || el, why);
}

/**
 * 给按钮设置或解除「条件没满足」状态。
 * why 非空：置为中性灰（aria-disabled="true"）并记下原因与要标红的目标；点击时拦下并反馈。
 * why 为空：清除灰态与原因，恢复正常可点。
 * opts.passive 为 true 时只设样式与悬停提示，不拦截点击（供表单提交等自带全量校验的回调使用）。
 */
export function setHold(btn, why, { target = null, onHold = null, passive = false } = {}) {
  if (!btn) return;
  installHold();
  delete btn.dataset.idle;
  const msg = why ? String(why) : "";
  if (msg) {
    btn.setAttribute("aria-disabled", "true");
    setTip(btn, msg);
    if (passive) {
      delete btn.dataset.hold;
      bindings.delete(btn);
    } else {
      btn.dataset.hold = msg;
      bindings.set(btn, { why: msg, target, onHold });
    }
  } else {
    btn.removeAttribute("aria-disabled");
    delete btn.dataset.hold;
    delete btn.dataset.holdTarget;
    bindings.delete(btn);
    setTip(btn, "");
  }
}

/**
 * 设置或解除「没东西可做」状态（例如没改动时的「保存」）：外观同条件没满足的键，但点了无反应。
 */
export function setIdle(btn, idle, tip = "") {
  if (!btn) return;
  installHold();
  delete btn.dataset.hold;
  delete btn.dataset.holdTarget;
  bindings.delete(btn);
  if (idle) {
    btn.setAttribute("aria-disabled", "true");
    btn.dataset.idle = "1";
    if (tip) setTip(btn, tip);
  } else {
    btn.removeAttribute("aria-disabled");
    delete btn.dataset.idle;
    if (tip !== null) setTip(btn, "");
  }
}

/** 全局装一次捕获点击拦截（重复调用幂等，返回卸载函数）。 */
export function installHold(root = document) {
  if (installed) return uninstallFn;
  installed = true;

  const onClick = e => {
    const el = e.target instanceof Element ? e.target.closest('[aria-disabled="true"]') : null;
    if (!el) return;
    if (el.dataset.idle === "1") {
      e.preventDefault();
      e.stopPropagation();
      e.stopImmediatePropagation();
      return;
    }
    const cfg = bindings.get(el);
    if (!cfg && !el.hasAttribute("data-hold")) return;
    e.preventDefault();
    e.stopPropagation();
    e.stopImmediatePropagation();
    const why = (cfg && cfg.why) || el.dataset.hold || el.dataset.tip || "";
    const target = (cfg && cfg.target) || el.dataset.holdTarget || null;
    triggerHold(el, { why, target, onHold: cfg && cfg.onHold });
  };

  root.addEventListener("click", onClick, true);
  uninstallFn = () => {
    if (!installed) return;
    installed = false;
    root.removeEventListener("click", onClick, true);
  };
  return uninstallFn;
}
