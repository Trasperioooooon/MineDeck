// 确认框与底层模态弹窗栈（MASTER 第 6、9、12 节、commons.html、前端结构第五节）。
// 遮罩从标题栏下面盖起（top: var(--h-titlebar)），标题栏拖动与窗口三键始终可用。
// 弹窗支持多层叠放：Esc 只关最上面那一层；焦点关在当前弹窗内循环，关掉以后还回打开前的元素。
// 默认聚焦：危险操作落在「取消」，其余落在主键，默认聚焦的那颗常显一圈细框（.k-fk），动别处就收。
// 任何关法（按钮、Esc、点遮罩、close）都保证 Promise 落定，绝不悬空。

import { h } from "../core/dom.js";
import { ms, reduced } from "../core/motion.js";
import { icon } from "../lib/icons.js";
import { setHold, setIdle } from "./hold.js";
import { swapEl } from "./swap.js";
import { hideTip, setTip } from "./tip.js";

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';
const FIELD_SEL = 'input, textarea, select, [role="radiogroup"], [role="switch"]';

let modalSeq = 0;
const stack = []; // 自底向上存放未离场的弹窗记录

const isVisible = el => !!(el && el.isConnected && !el.hidden && (el.offsetWidth || el.offsetHeight || el.getClientRects().length));
const focusablesOf = root => [...root.querySelectorAll(FOCUSABLE)].filter(isVisible);

function applyContent(el, content) {
  if (content instanceof Node) el.replaceChildren(content);
  else if (Array.isArray(content)) el.replaceChildren(...content.filter(Boolean));
  else el.textContent = String(content ?? "");
}

function btnClass(tone) {
  if (tone === "primary") return "k-btn k-btn-pri";
  if (tone === "danger") return "k-btn k-btn-dgr";
  if (tone === "soft-danger") return "k-btn k-btn-sdg";
  return "k-btn";
}

/**
 * 底层模态弹层原语（供 confirm、formDialog、errDetail、showCopyFallback 共用）。
 * 保证共享同一套层叠栈、遮罩、焦点陷阱、Esc 顶层关闭与焦点还原。
 * escClose 为 false 时 Esc 不关（没有取消键、必须做完的框，比如登录框）；api.setBusy(true) 期间 Esc、点遮罩、点键都不关，
 * 请求发出去以后用它，等结果回来再 setBusy(false)。
 */
export function openModal(opts = {}) {
  const {
    title = "",
    body = "",
    icon: ic = "",
    danger = false,
    tone = danger ? "danger" : "accent",
    width = 344,
    headAction = null,
    extra = null,
    buttons = [],
    focus = "",
    focusEl = null,
    backdropClose = null,
    escClose = true,
    cancelValue = "cancel",
    onMount = null,
  } = opts;

  let settled = false;
  let resolvePromise;
  const promise = new Promise(r => { resolvePromise = r; });

  const prevFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  const tid = `k-dlg-t-${++modalSeq}`;
  const host = document.getElementById("dialogs") || document.body;

  // 头部
  const titleEl = h("h3", { class: "k-dlg-title", id: tid });
  applyContent(titleEl, title);
  const icoEl = ic
    ? h("span", { class: "k-dlg-ico" + (tone === "danger" ? " is-danger" : ""), html: icon(ic) })
    : null;
  const headEl = h("div", { class: "k-dlg-head" + (icoEl ? " has-ico" : "") },
    icoEl,
    titleEl,
    headAction ? h("div", { class: "k-dlg-head-act" }, headAction) : null,
  );

  // 正文与扩展区
  let bodyEl = null;
  if (body) {
    bodyEl = h("div", { class: "k-dlg-body" });
    applyContent(bodyEl, body);
  }
  const extraEl = h("div", { class: "k-dlg-extra" });

  const colEl = h("div", { class: "k-dlg-col" }, headEl, bodyEl, extraEl);
  const actsEl = h("div", { class: "k-dlg-acts" });

  const dlg = h("div", {
    class: "k-dlg",
    role: "dialog",
    "aria-modal": "true",
    "aria-labelledby": tid,
    tabindex: "-1",
  }, colEl, actsEl);
  if (width && width !== 344) dlg.style.width = `${width}px`;

  const mask = h("div", { class: "k-mask" + (reduced() ? "" : " is-enter") }, dlg);

  const btnMap = new Map();
  let closing = false;
  // 正在提交（setBusy(true)）：Esc、点遮罩、点任何一颗键都不关、不再触发，免得请求还在跑、弹窗先没了，
  // 结果和报错没处放（删除服务器这类）。调用方自己的 close() 不受影响
  let busy = false;

  const entry = { mask, dlg, close };

  function close(val = cancelValue) {
    if (closing) return;
    closing = true;
    const idx = stack.indexOf(entry);
    if (idx >= 0) stack.splice(idx, 1);
    document.removeEventListener("keydown", onKeyDown);
    hideTip();
    if (reduced()) {
      mask.remove();
    } else {
      mask.classList.remove("is-enter");
      mask.classList.add("is-leave");
      setTimeout(() => mask.remove(), ms("--dur-page-out") || 140);
    }
    if (prevFocus && prevFocus.isConnected) {
      prevFocus.focus({ preventScroll: true });
    }
    if (!settled) {
      settled = true;
      resolvePromise(val);
    }
  }

  function clearDefaultRing() {
    dlg.querySelectorAll(".k-fk").forEach(el => el.classList.remove("k-fk"));
  }

  // 逐项换：不重画整个弹窗，只平滑更新标题、说明或单个按钮
  const api = {
    mask,
    dlg,
    col: colEl,
    extra: extraEl,
    acts: actsEl,
    button(key) { return btnMap.get(key) || null; },
    setBusy(on) {
      busy = !!on;
      if (busy) dlg.setAttribute("aria-busy", "true");
      else dlg.removeAttribute("aria-busy");
    },
    get busy() { return busy; },
    get closed() { return closing; },
    setTitle(next, animate = true) {
      if (!animate) { applyContent(titleEl, next); return Promise.resolve(); }
      return swapEl(titleEl, el => applyContent(el, next));
    },
    setBody(next, animate = true) {
      if (!bodyEl) {
        bodyEl = h("div", { class: "k-dlg-body" });
        colEl.insertBefore(bodyEl, extraEl);
      }
      if (!animate) { applyContent(bodyEl, next); return Promise.resolve(); }
      return swapEl(bodyEl, el => applyContent(el, next));
    },
    setButton(key, patch = {}, animate = true) {
      const b = btnMap.get(key);
      if (!b) return Promise.resolve();
      if (patch.tone !== undefined) {
        const hadFk = b.classList.contains("k-fk");
        b.className = btnClass(patch.tone) + (hadFk ? " k-fk" : "");
      }
      if (patch.disabled !== undefined) {
        if (patch.disabled) setIdle(b, true, patch.tip ?? "");
        else setIdle(b, false, null);
      }
      if (patch.hold !== undefined) {
        setHold(b, patch.hold, { target: patch.holdTarget, passive: !!patch.holdPassive });
      }
      if (patch.tip !== undefined && !patch.hold) setTip(b, patch.tip);
      if (patch.label !== undefined) {
        const lbl = b.querySelector(".k-btn-lbl");
        const render = el => {
          el.replaceChildren();
          if (patch.icon) el.insertAdjacentHTML("beforeend", icon(patch.icon));
          el.append(document.createTextNode(patch.label));
        };
        if (lbl) {
          if (!animate) { render(lbl); return Promise.resolve(); }
          return swapEl(lbl, render);
        }
      }
      return Promise.resolve();
    },
    close,
  };

  // 构建底部等宽 36 高胶囊按钮
  for (const cfg of buttons) {
    const lbl = h("span", { class: "k-btn-lbl" });
    if (cfg.icon) lbl.insertAdjacentHTML("beforeend", icon(cfg.icon));
    lbl.append(document.createTextNode(cfg.label));
    const b = h("button", {
      type: "button",
      class: btnClass(cfg.tone),
      "data-key": cfg.key,
      "data-tip": cfg.tip || undefined,
    }, lbl);
    if (cfg.hold) setHold(b, cfg.hold, { target: cfg.holdTarget, passive: !!cfg.holdPassive });
    else if (cfg.disabled) setIdle(b, true, cfg.tip || "");

    b.addEventListener("click", async () => {
      if (closing || busy) return;
      if (typeof cfg.onClick === "function") {
        const res = await cfg.onClick(api, b);
        if (res === false) return;
      }
      close(cfg.key);
    });
    btnMap.set(cfg.key, b);
    actsEl.appendChild(b);
  }

  // 挂入扩展节点
  const extraContent = typeof extra === "function" ? extra(api) : extra;
  if (extraContent) applyContent(extraEl, extraContent);
  if (!extraEl.childNodes.length) extraEl.remove();

  // Esc 只关最上面这一层；Tab 焦点关在当前顶层弹窗里循环
  const onKeyDown = e => {
    if (closing || stack[stack.length - 1] !== entry) return;
    if (mask.inert) return; // 被推迟的框（看着云服务器时本机弹的，见 shell/cloud.js）不接按键，免得 Tab、Esc 落到它身上
    if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：Esc 是取消候选字，不是关弹窗
    if (e.key === "Escape") {
      // 忙着或者这个框不让 Esc 关（登录框这类没有取消键的）：照样吞掉，不让它落到下面那一层
      e.preventDefault();
      e.stopPropagation();
      if (!busy && escClose) close(cancelValue);
      return;
    }
    if (e.key === "Tab") {
      const list = focusablesOf(dlg);
      if (!list.length) {
        e.preventDefault();
        dlg.focus({ preventScroll: true });
        return;
      }
      const first = list[0];
      const last = list[list.length - 1];
      const cur = document.activeElement;
      if (e.shiftKey) {
        if (cur === first || cur === dlg || !dlg.contains(cur)) { // 焦点在弹窗自己身上时往回走也算到头，不然会跑到弹窗外面
          e.preventDefault();
          last.focus({ preventScroll: true });
        }
      } else if (cur === last || !dlg.contains(cur)) {
        e.preventDefault();
        first.focus({ preventScroll: true });
      }
    }
  };

  // 点遮罩：有表单输入项时默认不关（防误触丢输入），纯确认框允许点遮罩取消
  const allowBackdrop = () => (backdropClose !== null ? !!backdropClose : !dlg.querySelector(FIELD_SEL));
  mask.addEventListener("pointerdown", e => {
    if (e.target === mask && !busy && allowBackdrop()) {
      close(cancelValue);
    }
  });
  dlg.addEventListener("pointerdown", () => clearDefaultRing(), true);
  dlg.addEventListener("focusin", e => {
    if (e.target instanceof Element && !e.target.classList.contains("k-fk")) clearDefaultRing();
  });

  stack.push(entry);
  host.appendChild(mask);
  document.addEventListener("keydown", onKeyDown);

  if (typeof onMount === "function") onMount(api);

  // 默认聚焦：显式 focusEl / focus > 危险框聚焦取消（首颗） > 普通框聚焦主键（末颗）
  let initFocus = typeof focusEl === "function" ? focusEl(api) : focusEl;
  if (!initFocus && focus) initFocus = btnMap.get(focus);
  if (!initFocus && buttons.length) {
    const isDanger = danger || buttons.some(b => b.tone === "danger");
    if (isDanger) {
      initFocus = btnMap.get("cancel") || btnMap.get(buttons[0].key);
    } else {
      const pri = buttons.find(b => b.tone === "primary");
      initFocus = btnMap.get(pri ? pri.key : buttons[buttons.length - 1].key);
    }
  }
  if (initFocus && initFocus.isConnected) {
    if (initFocus.tagName === "BUTTON") initFocus.classList.add("k-fk");
    initFocus.focus({ preventScroll: true });
  } else {
    dlg.focus({ preventScroll: true });
  }

  return { promise, api };
}

/**
 * 共用确认框（返回 Promise，resolve 为所选按钮的 key；Esc / 点遮罩 resolve 为 cancelKey，默认 "cancel"）。
 * 不传 buttons 时自动生成两颗键（cancelText / okText），危险操作默认聚焦「取消」，普通操作默认聚焦主键。
 * 键数不固定：支持三颗键（取消 / 不保存 / 保存）以及带开关（关窗确认、删除服务器）。
 */
export function confirm(opts = {}) {
  const {
    danger = false,
    okText = "确定",
    cancelText = "取消",
    cancelKey = "cancel",
    buttons = null,
    icon: ic = danger ? "warn" : "",
    ...rest
  } = opts;

  const btns = buttons && buttons.length
    ? buttons
    : [
        { key: cancelKey, label: cancelText },
        { key: "ok", label: okText, tone: danger ? "danger" : "primary" },
      ];

  const { promise, api } = openModal({
    ...rest,
    danger,
    icon: ic,
    buttons: btns,
    cancelValue: cancelKey,
  });
  promise.api = api;
  return promise;
}
