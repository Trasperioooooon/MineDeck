// 步进（MASTER 第 6 节「数字」、前端结构第五节）。
// 40 高圆角 10，左右 28 见方圆角 4 按钮到头灰掉；值不在档位上时点加减往该方向落到最近一档。
// 中间的数平时是字、悬停出淡底，点进去就地打字：回车和点别处确定，Esc 不改；
// 填错整个步进框描危险色并弹出「请输入 X～Y 之间的整数 / 数值」，回车不退、直接点别处照原样放回。

import { h } from "../core/dom.js";
import { icon } from "../lib/icons.js";
import { shake } from "./shake.js";
import { hideTip, setTip, showTip } from "./tip.js";

/**
 * 建一个步进控件。
 * opts：
 *   value     初始数值
 *   min / max 允许范围（传 steps 时默认取 steps 两端）
 *   step      等距步长，默认 1（未传 steps 时生效）
 *   steps     可选离散档位数组（升序，如 [1, 2, 4, 8, 16]）
 *   int       是否只收整数，默认 true
 *   format    (v) => string，平时展示的字（如 v => v + " 区块"）
 *   editText  (v) => string，点进去打字时框里的初始字，默认 String(v)
 *   parse     (raw) => number，自定义解析（认不出返回 NaN）
 *   hint      填错时的提示语，默认「请输入 min～max 之间的整数 / 数值」
 *   label     读屏名称
 *   minusTip / plusTip  左右按钮的悬停与读屏名
 *   warn / warnTip      警告态（如内存超 16 GB 变黄）
 *   disabled  整体禁用
 *   onChange  (newVal, prevVal) => void
 */
export function createStepper(opts = {}) {
  let steps = Array.isArray(opts.steps) && opts.steps.length ? [...opts.steps].sort((a, b) => a - b) : null;
  let min = opts.min ?? (steps ? steps[0] : -Infinity);
  let max = opts.max ?? (steps ? steps[steps.length - 1] : Infinity);
  let step = opts.step ?? 1;
  const intOnly = opts.int !== false;
  const format = opts.format || (v => String(v));
  const editText = opts.editText || (v => String(v));
  const label = opts.label || "数值";
  let cur = Number(opts.value ?? (Number.isFinite(min) ? min : 0));
  let isDisabled = !!opts.disabled;
  let isWarn = !!opts.warn;
  let warnTip = opts.warnTip || "";
  let editing = false;

  const minusBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": opts.minusTip || `减少${label}`,
    "data-tip": opts.minusTip || "减少",
    html: icon("minus"),
  });
  const plusBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": opts.plusTip || `增加${label}`,
    "data-tip": opts.plusTip || "增加",
    html: icon("plus"),
  });
  const valEl = h("span", {
    class: "k-step-val",
    role: "button",
    tabindex: isDisabled ? "-1" : "0",
    "aria-label": `${label}，点击输入数值`,
  });

  const box = h("div", {
    class: "k-step" + (isWarn ? " is-warn" : "") + (isDisabled ? " is-disabled" : ""),
    role: "group",
    "aria-label": label,
  }, minusBtn, valEl, plusBtn);

  function defaultHint() {
    if (opts.hint) return typeof opts.hint === "function" ? opts.hint({ min, max }) : opts.hint;
    const kind = intOnly ? "整数" : "数值";
    if (Number.isFinite(min) && Number.isFinite(max)) return `请输入 ${min}～${max} 之间的${kind}`;
    if (Number.isFinite(min)) return `请输入不小于 ${min} 的${kind}`;
    if (Number.isFinite(max)) return `请输入不大于 ${max} 的${kind}`;
    return `请输入有效的${kind}`;
  }

  function stepBy(dir) {
    if (steps) {
      if (dir < 0) {
        for (let i = steps.length - 1; i >= 0; i--) {
          if (steps[i] < cur) return steps[i];
        }
        return steps[0];
      }
      for (let i = 0; i < steps.length; i++) {
        if (steps[i] > cur) return steps[i];
      }
      return steps[steps.length - 1];
    }
    const base = Number.isFinite(min) ? min : 0;
    const raw = (cur - base) / step;
    const eps = 1e-9;
    let next;
    if (dir < 0) {
      const k = Math.ceil(raw - eps) - 1;
      next = base + k * step;
    } else {
      const k = Math.floor(raw + eps) + 1;
      next = base + k * step;
    }
    next = Math.round(next * 1e6) / 1e6;
    if (Number.isFinite(min)) next = Math.max(min, next);
    if (Number.isFinite(max)) next = Math.min(max, next);
    return next;
  }

  function paint() {
    if (!editing) valEl.textContent = format(cur);
    minusBtn.disabled = isDisabled || cur <= min;
    plusBtn.disabled = isDisabled || cur >= max;
    valEl.tabIndex = isDisabled ? -1 : 0;
    box.classList.toggle("is-disabled", isDisabled);
    box.classList.toggle("is-warn", isWarn);
    const tipText = (isWarn && warnTip ? warnTip + "\n" : "") + "点击输入数值";
    setTip(valEl, isDisabled ? "" : tipText);
  }

  function setValue(v, { silent = false } = {}) {
    const next = Number(v);
    if (!Number.isFinite(next)) return;
    const prev = cur;
    cur = next;
    paint();
    if (!silent && cur !== prev && typeof opts.onChange === "function") opts.onChange(cur, prev);
  }

  function parseInput(raw) {
    const s = raw.trim();
    if (s === editText(cur)) return cur; // 原值未改动，即使原本超出范围也不算填错
    if (opts.parse) return opts.parse(s);
    const compact = s.replace(/\s+/g, "");
    if (!/^-?\d+(?:\.\d+)?$/.test(compact)) return NaN;
    return Number(compact);
  }

  function openEdit() {
    if (isDisabled || editing) return;
    editing = true;
    hideTip();
    const initial = editText(cur);
    const inp = h("input", {
      type: "text",
      class: "k-step-in",
      value: initial,
      spellcheck: "false",
      autocomplete: "off",
      inputmode: intOnly ? "numeric" : "decimal",
      "aria-label": label,
    });
    valEl.replaceChildren(inp);
    box.classList.add("is-editing");
    inp.focus();
    inp.select();

    let closed = false;
    const finish = restoreFocus => {
      if (closed) return;
      closed = true;
      editing = false;
      box.classList.remove("is-editing", "is-bad");
      valEl.textContent = format(cur);
      hideTip();
      if (restoreFocus) valEl.focus({ preventScroll: true });
    };

    const commit = fromBlur => {
      const raw = inp.value;
      const unchanged = raw.trim() === initial;
      const n = parseInput(raw);
      const valid = unchanged || (
        Number.isFinite(n) &&
        n >= min &&
        n <= max &&
        (!intOnly || Number.isInteger(n))
      );
      if (!valid) {
        if (fromBlur) {
          // 点别处时填错照原样放回（MASTER 第 6 节）
          finish(false);
          return false;
        }
        box.classList.add("is-bad");
        shake(box);
        showTip(inp, defaultHint());
        return false;
      }
      finish(!fromBlur);
      if (n !== cur) setValue(n, { silent: false });
      return true;
    };

    inp.addEventListener("keydown", e => {
      if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：回车、Esc 都是给输入法的
      if (e.key === "Enter") {
        e.preventDefault();
        commit(false);
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        finish(true);
      }
    });
    inp.addEventListener("input", () => {
      if (box.classList.contains("is-bad")) {
        box.classList.remove("is-bad");
        hideTip();
      }
    });
    inp.addEventListener("blur", () => {
      if (!closed) commit(true);
    });
  }

  minusBtn.addEventListener("click", () => {
    if (isDisabled || cur <= min) return;
    setValue(stepBy(-1));
  });
  plusBtn.addEventListener("click", () => {
    if (isDisabled || cur >= max) return;
    setValue(stepBy(1));
  });
  valEl.addEventListener("click", () => openEdit());
  valEl.addEventListener("keydown", e => {
    // 就地输入框是这个节点的子节点：在框里打字时的按键会冒泡上来，那些不归这里管，
    // 不然左右方向键移不动光标，还会把值加减一档
    if (e.target !== valEl) return;
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      openEdit();
    } else if (e.key === "ArrowDown" || e.key === "ArrowLeft") {
      if (!isDisabled && cur > min) { e.preventDefault(); setValue(stepBy(-1)); }
    } else if (e.key === "ArrowUp" || e.key === "ArrowRight") {
      if (!isDisabled && cur < max) { e.preventDefault(); setValue(stepBy(1)); }
    }
  });

  paint();

  return {
    el: box,
    get value() { return cur; },
    setValue,
    setDisabled(on) { isDisabled = !!on; paint(); },
    setWarn(on, tip = "") { isWarn = !!on; warnTip = tip || ""; paint(); },
    setRange(r = {}) {
      if (r.steps !== undefined) steps = Array.isArray(r.steps) && r.steps.length ? [...r.steps].sort((a, b) => a - b) : null;
      if (r.min !== undefined) min = r.min;
      else if (steps) min = steps[0];
      if (r.max !== undefined) max = r.max;
      else if (steps) max = steps[steps.length - 1];
      if (r.step !== undefined) step = r.step;
      paint();
    },
  };
}
