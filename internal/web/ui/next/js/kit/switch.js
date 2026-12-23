// 开关（MASTER 第 6 节「开关」、前端结构第五节）：36 × 20，一律在字的左边，字只写名字，说明进悬停。
// 只有开关本身能点，点旁边的名字不切换；键盘聚焦到开关上按空格切换。

import { h } from "../core/dom.js";
import { setHold, setIdle } from "./hold.js";
import { setTip } from "./tip.js";

let swSeq = 0;

/**
 * 建一个开关。
 * opts：
 *   label     名称（放开关右边；为空时只画开关本身，此时可用 ariaLabel 给读屏名称）
 *   ariaLabel 读屏名称（无 label 时建议传）
 *   checked   初始开/关，默认 false
 *   tip       说明文案（进悬停，同时挂在开关与名字上）
 *   disabled  是否禁用
 *   reason    禁用原因（非空时点了弹出原因；空则静默不可点）
 *   onChange  (checked) => void
 */
export function createSwitch({ label = "", ariaLabel = "", checked = false, tip = "", disabled = false, reason = "", onChange } = {}) {
  let state = !!checked;
  let isDisabled = !!disabled;
  let holdReason = reason || "";
  const lid = label ? `k-sw-lbl-${++swSeq}` : "";

  const btn = h("button", {
    type: "button",
    class: "k-sw",
    role: "switch",
    "aria-checked": String(state),
    "aria-labelledby": lid || undefined,
    "aria-label": !lid && ariaLabel ? ariaLabel : undefined,
    "data-tip": tip || undefined,
  });

  const lbl = label
    ? h("span", { class: "k-sw-lbl", id: lid, "data-tip": tip || undefined, text: label })
    : null;

  const row = h("div", { class: "k-sw-row" + (isDisabled ? " is-disabled" : "") }, btn, lbl);

  function syncDisabled() {
    row.classList.toggle("is-disabled", isDisabled);
    if (isDisabled) {
      if (holdReason) setHold(btn, holdReason);
      else setIdle(btn, true, tip);
    } else {
      setHold(btn, "");
      setIdle(btn, false, null);
      if (tip) setTip(btn, tip);
    }
  }
  syncDisabled();

  function setChecked(on, { silent = false } = {}) {
    const next = !!on;
    if (next === state) return;
    state = next;
    btn.setAttribute("aria-checked", String(state));
    if (!silent && typeof onChange === "function") onChange(state);
  }

  btn.addEventListener("click", () => {
    if (isDisabled) return;
    setChecked(!state);
  });

  // 聚焦在开关上按空格切换（明确只认空格与点击，按 Enter 不误触周围表单）
  btn.addEventListener("keydown", e => {
    if (e.key === " ") {
      e.preventDefault();
      btn.click();
    }
  });

  return {
    el: row,
    btn,
    get checked() { return state; },
    setChecked,
    setDisabled(on, why = "") {
      isDisabled = !!on;
      holdReason = why || "";
      syncDisabled();
    },
    setTip(text) {
      tip = text || "";
      if (!isDisabled || !holdReason) setTip(btn, tip);
      if (lbl) setTip(lbl, tip);
    },
  };
}
