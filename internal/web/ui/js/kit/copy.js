// 复制（MASTER 第 5、6 节、前端结构第五节）。
// 点击复制图标后写剪贴板，成功时图标换成勾 1.2 秒（不另弹提示）；
// 剪贴板写不进去时不变成勾，弹出「请手动复制」只读对话框并预选中完整原文。

import { h, tr } from "../core/dom.js";
import { copyKeys } from "../core/env.js";
import { icon } from "../lib/icons.js";
import { openModal } from "./confirm.js";

const CHECK_MS = 1200;
const timers = new WeakMap();

/** 写入剪贴板；安全上下文优先用 Clipboard API，失败再试 execCommand，并还原焦点。返回 Promise<boolean>。 */
export async function writeClipboard(text) {
  const value = String(text ?? "");
  if (window.isSecureContext && navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
    try {
      await navigator.clipboard.writeText(value);
      return true;
    } catch { /* 退回 execCommand */ }
  }
  const back = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  let ta = null;
  try {
    ta = document.createElement("textarea");
    ta.value = value;
    ta.setAttribute("readonly", "");
    ta.className = "k-sr";
    document.body.appendChild(ta);
    ta.focus();
    ta.select();
    try { ta.setSelectionRange(0, value.length); } catch { /* 忽略选区异常 */ }
    return document.execCommand("copy") === true;
  } catch {
    return false;
  } finally {
    if (ta) ta.remove();
    if (back && back !== document.body && back.isConnected) back.focus({ preventScroll: true });
  }
}

/** 剪贴板写不进去时的手动复制对话框：全文已选中，可按快捷键复制；返回关掉时落定的 Promise。 */
export function showCopyFallback(text) {
  const value = String(text ?? "");
  const ta = h("textarea", {
    class: "k-copy-fb",
    readonly: true,
    rows: 5,
    "aria-label": tr("clipboard.fullText", "要复制的完整内容"),
    value,
  });

  const { promise } = openModal({
    title: tr("clipboard.manual", "请手动复制"),
    body: tr("clipboard.instructions", "剪贴板写不进去。下面是完整原文，已经选中：电脑上按 {keys} 复制。", { keys: copyKeys() }),
    width: 440,
    extra: ta,
    buttons: [{ key: "close", label: tr("clipboard.close", "关闭"), tone: "primary" }],
    focusEl: () => ta,
    backdropClose: false,
    cancelValue: "close",
    onMount: () => {
      ta.focus({ preventScroll: true });
      ta.select();
      try { ta.setSelectionRange(0, value.length); } catch { /* 忽略 */ }
    },
  });
  return promise;
}

/** 让复制按钮图标换成勾 1.2 秒后再换回。 */
function flashCopied(btn) {
  if (!btn || !btn.isConnected) return;
  if (!btn._origCopyHtml) btn._origCopyHtml = btn.innerHTML;
  btn.classList.add("is-copied");
  btn.innerHTML = icon("check");
  clearTimeout(timers.get(btn));
  timers.set(btn, setTimeout(() => {
    timers.delete(btn);
    if (!btn.isConnected) return;
    btn.classList.remove("is-copied");
    btn.innerHTML = btn._origCopyHtml;
  }, CHECK_MS));
}

/**
 * 复制文本：成功返回 true（传了 trigger 按钮则把图标换成勾 1.2 秒）；
 * 失败返回 false，不变成勾，并弹手动复制框。
 */
export async function copyText(text, { trigger = null } = {}) {
  const value = String(text ?? "");
  const ok = await writeClipboard(value);
  if (ok) {
    if (trigger) flashCopied(trigger);
    return true;
  }
  showCopyFallback(value);
  return false;
}

/**
 * 建一颗标准复制图标按钮（只放图标、带读屏名与悬停提示，不写「复制」两字，MASTER 第 6 节）。
 * text：字符串或 () => string；round 为 true 时为 36 见方胶囊圆按钮，否则为 28 见方圆角 4。
 */
export function createCopyButton({ text, label = tr("clipboard.copy", "复制"), tip = tr("clipboard.copyTip", "复制"), round = false, onCopy = null } = {}) {
  const btn = h("button", {
    type: "button",
    class: round ? "k-btn k-btn-ico-round" : "k-btn-ico",
    "aria-label": label,
    "data-tip": tip,
    html: icon("copy"),
  });
  btn.addEventListener("click", async e => {
    e.stopPropagation();
    const val = typeof text === "function" ? text() : text;
    const ok = await copyText(val, { trigger: btn });
    if (typeof onCopy === "function") onCopy(ok);
  });
  return btn;
}
