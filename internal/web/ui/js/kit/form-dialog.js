// 带表单的弹窗（MASTER 第 6、11 节、commons.html、前端结构第五节）。
// 共用 confirm.js 的底层模态栈（不盖标题栏遮罩、Esc 只关顶层、焦点陷阱与还原、36 高等宽胶囊按钮）。
// 提交时全部检查，光标落到第一个错误上，错误就地显示在字段旁，不用提示条；
// 条件没满足时主键可设中性灰但仍可点，点了照常触发校验并拦下晃动。

import { isLeft } from "../core/api.js";
import { esc, h } from "../core/dom.js";
import { icon } from "../lib/icons.js";
import { openModal } from "./confirm.js";
import { setHold } from "./hold.js";
import { attachVScroll } from "./scroll.js";
import { shake } from "./shake.js";

/**
 * 自绘勾选框（供表单弹窗里的风险确认等使用；同意协议仍用开关 createSwitch，MASTER 第 11 节第 11 条）。
 */
export function createCheck({ label = "", checked = false, tip = "", onChange = null } = {}) {
  let state = !!checked;
  const el = h("button", {
    type: "button",
    class: "k-check",
    role: "checkbox",
    "aria-checked": String(state),
    "data-tip": tip || undefined,
  },
    h("span", { class: "k-check-box", html: icon("check") }),
    h("span", { text: label }),
  );
  const setChecked = (on, { silent = false } = {}) => {
    const next = !!on;
    if (next === state) return;
    state = next;
    el.setAttribute("aria-checked", String(state));
    if (!silent && typeof onChange === "function") onChange(state);
  };
  el.addEventListener("click", () => setChecked(!state));
  return { el, get checked() { return state; }, setChecked };
}

/**
 * 打开一个带表单的弹窗。
 * opts：
 *   title / body / icon / danger / tone / width（默认 460）
 *   content         Node | Node[] | (api) => Node | Node[]（表单内容）
 *   fields          字段控制器数组（createField 实例或 { el, validate(), focus(), shake() }）
 *   okText / okIcon / okTone（默认 danger ? "danger" : "primary"）/ cancelText（默认 "取消"，传 "" 或 null 隐藏取消键）
 *   busyText        提交期间主键上的字（默认 "提交中…"）
 *   backdropClose   点遮罩是否关闭（默认 false）
 *   escClose        按 Esc 是否关闭（默认有取消键时关，没有取消键时不关）
 *   extraButtons    额外按钮（排在取消与主键之间）
 *   scrollable      内容超长时启用细滚动条（传最大高度数字像素，如 320）
 *   validate        (api) => boolean | string（可选整表附加校验，返回字符串时在栏底显示错误）
 *   onSubmit        (api) => any | Promise<any>（返回 false 保持弹窗打开；其余值关闭并 resolve 该值）
 *   onErrorDetail   (raw) => void（可选，点栏底错误块「详情」时调用）
 *   onMount         (api) => void
 * 返回 Promise：提交成功 resolve onSubmit 的返回值（undefined 时为 true）；取消 / Esc 永远 resolve null。
 * onSubmit 跑着的时候弹窗「忙」着（Esc、点遮罩、取消键都不关），一次只跑一个提交。
 */
export function formDialog(opts = {}) {
  const {
    title = "",
    body = "",
    icon: ic = "",
    danger = false,
    tone = danger ? "danger" : "accent",
    width = 460,
    content = null,
    fields = [],
    okText = "确定",
    okIcon = "",
    okTone = danger ? "danger" : "primary",
    cancelText = "取消",
    busyText = "提交中…",
    backdropClose = false,
    escClose = !!cancelText,
    extraButtons = [],
    scrollable = 0,
    validate = null,
    onSubmit = null,
    onErrorDetail = null,
    onMount = null,
    focus = "",
    focusEl = null,
  } = opts;

  let submitting = false;
  let errBox = null;
  let vscroll = null;
  let modalApi = null;
  const formBody = h("div", { class: "k-dlg-extra" });
  const form = h("form", { novalidate: true }, formBody);

  // 拦底错误块：提交失败时在栏底显现，可带「详情」
  function setError(msg = "", raw = "") {
    if (!msg) {
      if (errBox) { errBox.remove(); errBox = null; }
      return;
    }
    if (!errBox) {
      errBox = h("div", { class: "k-dlg-err", role: "alert" });
      form.appendChild(errBox);
    }
    errBox.replaceChildren(
      h("span", { html: icon("warn") }).firstElementChild,
      h("span", { text: msg }),
    );
    if (raw && typeof onErrorDetail === "function") {
      errBox.appendChild(h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        text: "详情",
        onclick: () => onErrorDetail(raw),
      }));
    }
  }

  async function runSubmit() {
    // 已经关了（取消、提交成功以后的退场动画里）：再回车也不提交
    if (submitting || !modalApi || modalApi.closed) return false;
    // 一进来就占住：整表校验是异步的时候，校验期间再回车、再点也不会发第二次
    submitting = true;
    let okBtn = null;
    let prevLabel = okText;
    let busyShown = false;
    try {
      setError("");

      // 提交时全部检查，光标落到第一个错误上，错误就地显示在字段旁（MASTER 第 11 节第 3 条）
      let firstBad = null;
      for (const f of fields) {
        if (!f || typeof f.validate !== "function") continue;
        const ok = f.validate({ doShake: false, doFocus: false });
        if (!ok && !firstBad) firstBad = f;
      }
      if (firstBad) {
        if (firstBad.el && typeof firstBad.el.scrollIntoView === "function") {
          firstBad.el.scrollIntoView({ block: "nearest" });
        }
        if (typeof firstBad.focus === "function") firstBad.focus();
        if (typeof firstBad.shake === "function") firstBad.shake();
        else if (firstBad.el) shake(firstBad.el);
        return false;
      }

      if (typeof validate === "function") {
        const res = await validate(formApi);
        if (modalApi.closed) return false; // 校验的时候用户把框关了：不提交
        if (res === false) return false;
        if (typeof res === "string" && res) {
          setError(res);
          shake(errBox);
          return false;
        }
      }

      if (typeof onSubmit !== "function") {
        modalApi.close(true);
        return true;
      }

      // 请求发出去以后弹窗「忙」着：Esc、点遮罩、取消键都不关，结果和报错回来时弹窗还在
      okBtn = modalApi.button("ok");
      prevLabel = okBtn ? okBtn.querySelector(".k-btn-lbl")?.textContent : okText;
      if (okBtn) {
        okBtn.setAttribute("aria-busy", "true");
        okBtn.disabled = true;
        const lbl = okBtn.querySelector(".k-btn-lbl");
        if (lbl) lbl.innerHTML = `${icon("spinner", "k-spin")}${esc(busyText)}`;
      }
      modalApi.setBusy(true);
      busyShown = true;

      const out = await onSubmit(formApi);
      if (out === false) return false;
      modalApi.setBusy(false);
      busyShown = false;
      modalApi.close(out === undefined ? true : out);
      return true;
    } catch (e) {
      if (!isLeft(e)) {
        const msg = (e && (e.hint || e.message)) || "提交失败";
        setError(msg, e && (e.raw || e.message) ? String(e.raw || e.message) : "");
        if (errBox) shake(errBox);
      }
      return false;
    } finally {
      submitting = false;
      if (busyShown) modalApi.setBusy(false);
      if (okBtn && okBtn.isConnected && !modalApi.closed) { // 关了的在退场：主键别闪回原来的字
        okBtn.removeAttribute("aria-busy");
        okBtn.disabled = false;
        const lbl = okBtn.querySelector(".k-btn-lbl");
        if (lbl) {
          lbl.replaceChildren();
          if (okIcon) lbl.insertAdjacentHTML("beforeend", icon(okIcon));
          lbl.append(document.createTextNode(prevLabel || okText));
        }
      }
    }
  }

  form.addEventListener("submit", e => {
    e.preventDefault();
    runSubmit();
  });

  // 单行输入框按回车直接提交表单（多行 textarea 回车照常换行）；输入法正在组字时的回车是选字，不算
  form.addEventListener("keydown", e => {
    // 框里的件自己接了回车的（步进确认数字、字段的 onEnter）不再当成提交
    if (e.key === "Enter" && !e.defaultPrevented && !e.isComposing && e.keyCode !== 229 && e.target instanceof HTMLInputElement && e.target.type !== "button") {
      e.preventDefault();
      runSubmit();
    }
  });

  const formApi = {
    get mask() { return modalApi && modalApi.mask; },
    get dlg() { return modalApi && modalApi.dlg; },
    form,
    body: formBody,
    setTitle: (t, a) => modalApi.setTitle(t, a),
    setBody: (b, a) => modalApi.setBody(b, a),
    setButton: (k, p, a) => modalApi.setButton(k, p, a),
    button: k => modalApi.button(k),
    setError,
    // 主键条件没满足时灰着但照常能点，点击走完整校验拦下（MASTER 第 6 节）
    setSubmitHold(why) {
      const okBtn = modalApi && modalApi.button("ok");
      if (okBtn) setHold(okBtn, why, { passive: true });
    },
    submit: runSubmit,
    close: val => modalApi && modalApi.close(val),
  };

  const buttons = [
    ...(cancelText ? [{ key: "cancel", label: cancelText }] : []),
    ...extraButtons,
    {
      key: "ok",
      label: okText,
      icon: okIcon,
      tone: okTone,
      onClick: async () => {
        await runSubmit();
        return false; // 由 runSubmit 决定是否关闭
      },
    },
  ];

  const { promise, api } = openModal({
    title,
    body,
    icon: ic,
    danger,
    tone,
    width,
    buttons,
    focus,
    focusEl,
    backdropClose,
    escClose,
    cancelValue: null,
    extra: mApi => {
      modalApi = mApi;
      const nodes = typeof content === "function" ? content(formApi) : content;
      if (nodes instanceof Node) formBody.appendChild(nodes);
      else if (Array.isArray(nodes)) formBody.append(...nodes.filter(Boolean));
      if (scrollable > 0) {
        formBody.style.maxHeight = `${scrollable}px`;
        vscroll = attachVScroll(formBody);
      }
      return form;
    },
    onMount: () => {
      if (typeof onMount === "function") onMount(formApi);
      if (vscroll) vscroll.paint();
    },
  });

  promise.finally(() => { if (vscroll) vscroll.destroy(); });
  promise.api = formApi;
  return promise;
}
