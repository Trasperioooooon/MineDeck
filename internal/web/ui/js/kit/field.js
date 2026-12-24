// 输入框与就地报错（MASTER 第 6 节「输入框」、第 11 节第 3 条、前端结构第五节）。
// 三种用法：
//   - variant="box"（默认）：40 高圆角 10 框，支持单行与多行（多行自动挂 scroll.js 细滚动条）
//   - variant="inline"：平时是字、悬停出底色、点进去才出框（名称、介绍、全部配置）
//   - variant="search"：32 高胶囊搜索框，边打边筛（可配防抖），带清空图标
// 行内校验：离开字段时检查，出错后随输入即时复核；validate() 供提交时全量检查。

import { h } from "../core/dom.js";
import { icon } from "../lib/icons.js";
import { attachVScroll } from "./scroll.js";
import { shake } from "./shake.js";

let fieldSeq = 0;

/**
 * 建一个输入框字段控制器（可直接传入 formDialog 的 fields）。
 */
export function createField(opts = {}) {
  const {
    label = "",
    ariaLabel = "",
    value = "",
    placeholder = "",
    type = "text",
    variant = "box",
    multiline = false,
    rows = 3,
    mono = false,
    unit = "",
    tip = "",
    note = "",
    errorPos = label ? "label" : "below",
    maxlength,
    inputmode,
    autocomplete = "off",
    spellcheck = false,
    disabled = false,
    suffix = null,
    validate = null,
    debounce = 180,
    onInput = null,
    onChange = null,
    onEnter = null,
    onClear = null,
  } = opts;

  const fid = `k-f-${++fieldSeq}`;
  let errMsg = "";
  let isDisabled = !!disabled;
  let debTimer = 0;
  let vscroll = null;

  const isSearch = variant === "search";
  const isInline = variant === "inline";

  const root = h("div", {
    class: "k-field" + (isInline ? " k-field-inline" : "") + (isSearch ? " k-field-search" : "") + (isDisabled ? " is-disabled" : ""),
  });

  // 标签行（含改过小点与右侧报错位置）
  let labelMsg = null;
  let labelEl = null;
  if (label) {
    labelMsg = h("span", { class: "k-field-lmsg", role: "alert" });
    labelEl = h("label", { class: "k-field-lb", for: fid, "data-tip": tip || undefined },
      h("span", { text: label }),
      h("i", { class: "k-field-dot", "aria-hidden": "true" }),
      errorPos === "label" ? labelMsg : null,
    );
    root.appendChild(labelEl);
  }

  // 输入元素（单行或多行）
  const input = multiline
    ? h("textarea", {
        id: fid,
        class: "k-field-ta" + (mono ? " is-mono" : ""),
        rows,
        placeholder: placeholder || undefined,
        maxlength: maxlength ?? undefined,
        autocomplete,
        spellcheck: String(!!spellcheck),
        disabled: isDisabled || undefined,
        "aria-label": !label ? (ariaLabel || placeholder || undefined) : undefined,
        value,
      })
    : h("input", {
        id: fid,
        type: isSearch ? "text" : type,
        class: "k-field-in" + (mono ? " is-mono" : ""),
        placeholder: placeholder || undefined,
        maxlength: maxlength ?? undefined,
        inputmode: inputmode || undefined,
        autocomplete,
        spellcheck: String(!!spellcheck),
        disabled: isDisabled || undefined,
        "aria-label": !label ? (ariaLabel || placeholder || undefined) : undefined,
        value,
      });

  const unitEl = unit ? h("span", { class: "k-field-unit", text: unit }) : null;
  const insideMsg = errorPos === "inside" ? h("span", { class: "k-field-imsg", role: "alert" }) : null;
  let clearBtn = null;
  if (isSearch) {
    clearBtn = h("button", {
      type: "button",
      class: "k-search-clear",
      "aria-label": "清空搜索",
      "data-tip": "清空",
      html: icon("x"),
      onclick: () => {
        input.value = "";
        syncHasVal();
        clearTimeout(debTimer);
        if (typeof onInput === "function") onInput("");
        if (typeof onClear === "function") onClear();
        input.focus({ preventScroll: true });
      },
    });
  }

  const box = h("div", {
    class: "k-field-box" + (multiline ? " is-multi" : "") + (suffix ? " has-suffix" : "") + (errorPos === "inside" ? " has-imsg" : ""),
    "data-tip": !label && tip ? tip : undefined,
  });

  if (isSearch) box.appendChild(h("span", { class: "k-search-ico", html: icon("search") }));
  box.appendChild(input);
  if (unitEl) box.appendChild(unitEl);
  if (insideMsg) box.appendChild(insideMsg);
  if (suffix) box.appendChild(suffix);
  if (clearBtn) box.appendChild(clearBtn);
  root.appendChild(box);

  // 多行文本框自动挂细滚动条，彻底替代系统滚动条（MASTER 第 6 节）
  if (multiline) {
    vscroll = attachVScroll(input);
  }

  // 底部说明/错误行
  const noteEl = h("div", { class: "k-field-note", text: note });
  root.appendChild(noteEl);

  const syncHasVal = () => {
    if (isSearch) root.classList.toggle("has-val", input.value.length > 0);
  };
  syncHasVal();

  // 点击框内空白处把光标放进输入框
  box.addEventListener("mousedown", e => {
    if (isDisabled) return;
    if (e.target === box || e.target === unitEl) {
      e.preventDefault();
      input.focus();
    }
  });

  function setError(msg = "") {
    errMsg = msg ? String(msg) : "";
    const bad = !!errMsg;
    root.classList.toggle("is-bad", bad);
    input.setAttribute("aria-invalid", bad ? "true" : "false");
    if (errorPos === "label" && labelMsg) {
      labelMsg.textContent = errMsg;
    } else if (errorPos === "inside" && insideMsg) {
      insideMsg.textContent = errMsg;
    } else {
      noteEl.classList.toggle("is-bad", bad);
      noteEl.textContent = bad ? errMsg : note;
    }
  }

  function runValidate({ doShake = false, doFocus = false } = {}) {
    if (typeof validate !== "function") return !errMsg;
    const msg = validate(input.value) || "";
    setError(msg);
    if (msg) {
      if (doFocus) input.focus({ preventScroll: true });
      if (doShake) shake(box);
      return false;
    }
    return true;
  }

  input.addEventListener("input", () => {
    syncHasVal();
    // 出错后随输入即时复核（MASTER 第 11 节第 3 条）
    if (errMsg && typeof validate === "function") {
      setError(validate(input.value) || "");
    } else if (errMsg) {
      setError("");
    }
    if (typeof onInput === "function") {
      if (isSearch && debounce > 0) {
        clearTimeout(debTimer);
        debTimer = setTimeout(() => onInput(input.value), debounce);
      } else {
        onInput(input.value);
      }
    }
  });

  input.addEventListener("blur", () => {
    // 离开字段时检查（MASTER 第 11 节第 3 条）
    if (typeof validate === "function") runValidate();
  });

  input.addEventListener("change", () => {
    if (typeof onChange === "function") onChange(input.value);
  });

  if (typeof onEnter === "function" && !multiline) {
    input.addEventListener("keydown", e => {
      // 输入法正在组字时的回车是选字（中文服务器名就是这么输的），不算提交
      if (e.key === "Enter" && !e.isComposing && e.keyCode !== 229) {
        e.preventDefault();
        onEnter(input.value, e);
      }
    });
  }

  return {
    el: root,
    box,
    input,
    get value() { return input.value; },
    setValue(v) {
      input.value = String(v ?? "");
      syncHasVal();
      if (vscroll) vscroll.paint();
    },
    get error() { return errMsg; },
    setError,
    clearError() { setError(""); },
    validate: runValidate,
    focus() { input.focus({ preventScroll: true }); },
    shake() { return shake(box); },
    setDisabled(on) {
      isDisabled = !!on;
      input.disabled = isDisabled;
      root.classList.toggle("is-disabled", isDisabled);
    },
    setModified(on) { root.classList.toggle("is-mod", !!on); },
    setNote(text) {
      if (!errMsg) {
        noteEl.classList.remove("is-bad");
        noteEl.textContent = text || "";
      }
    },
    destroy() {
      clearTimeout(debTimer);
      if (vscroll) vscroll.destroy();
    },
  };
}
