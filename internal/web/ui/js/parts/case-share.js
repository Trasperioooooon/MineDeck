// 「分享故障报告」弹窗（design-system/redesign/case-share.js）：控制台横幅、「故障记录」和 AI 助手共用。
// 「反馈问题」（parts/feedback.js，反馈 MineDeck 自己的问题）也用它，只是段不一样，见 KINDS。
// 报告一段一行，除「故障」外都能去掉，展开看要发出去的原文；原因和解决办法能改。点「提交」才发到官网，没有自动发送。
//
// 要守住的一条：屏幕上的就是发出去的。所以提交、复制之前都先 settle：把改过的字存下（后端会再隐去里面的个人信息）、
// 取一份最新的，和屏幕上的对不上就停下来让人再看一眼；提交时带上这一份的摘要，后端对不上也不发。
//
// 请求不绑在页面上（用 core/api.js 的 api）：换页时弹窗跟着关，但写过的字还要存，点了提交的也要做完。

import { api } from "../core/api.js";
import { h } from "../core/dom.js";
import { openModal } from "../kit/confirm.js";
import { copyText } from "../kit/copy.js";
import { attachVScroll } from "../kit/scroll.js";
import { shake } from "../kit/shake.js";
import { errorState, skeletonRows } from "../kit/states.js";
import { createSwitch } from "../kit/switch.js";
import { setTip } from "../kit/tip.js";
import { toastErr } from "../kit/toast.js";
import { icon } from "../lib/icons.js";

export const styles = ["parts/case.css"];

const NOTE = "提交后仅 MineDeck 作者可见";
const KINDS = {
  fault: {
    title: "分享故障报告",
    noteTip: "作者会从中整理出通用的解决办法并公开，不含原始报告",
    sent: ["报告已提交", "可在「故障记录」中撤回"],
    saveURL: id => `/api/cases/${encodeURIComponent(id)}/note`,
  },
  app: {
    title: "反馈问题",
    noteTip: "作者核实后，可能以自己的话公开到 GitHub",
    sent: ["反馈已提交", "作者核实后处理"],
    saveURL: id => `/api/feedback/${encodeURIComponent(id)}`,
  },
};

/** 记录变了（提交、撤回、删除……）：控制台横幅和助手末尾那一行听这个，各自重新取。 */
export const CASES_CHANGED = "minedeck:cases";
export const notifyCases = () => window.dispatchEvent(new Event(CASES_CHANGED));

/** 离开打开它的那一页时关掉弹窗。wait 是 ctx.wait，不属于哪一页的（助手抽屉）不给。 */
export function closeOnLeave(wait, promise, ctl) {
  if (wait) wait(promise).catch(() => ctl.close());
}

/** 和后端 tidy 一样整理：去掉两头空白和空行。比较「存进去的和写的是不是一样」用。 */
const tidy = s => String(s || "").split("\n").map(x => x.trim()).filter(Boolean).join("\n");

/**
 * 不碰界面的那一半：报告、去掉了哪几段、改了还没存的字。
 * 请求按先后编号，晚回来的旧结果不要。
 */
export function createCaseDraft({ inst = "", id, kind = "fault" }) {
  const base = `/api/cases/${encodeURIComponent(id)}`;
  const omit = new Set();
  const edits = {}; // 能改的几段：只放改过还没存的
  let report = null;
  let seq = 0;

  const omitted = () => [...omit].sort();
  const sections = () => (report && Array.isArray(report.sections) ? report.sections : []);
  const textOf = s => (s.edit && edits[s.id] !== undefined ? tidy(edits[s.id]) : s.text || "");

  async function refresh() {
    const my = ++seq;
    const q = omitted();
    const r = await api.get(`${base}/report${q.length ? `?omit=${encodeURIComponent(q.join(","))}` : ""}`);
    if (my !== seq) return false;
    report = r;
    return true;
  }

  async function save() {
    const sent = { ...edits };
    if (!Object.keys(sent).length) return;
    await api.put(KINDS[kind].saveURL(id), kind === "app" ? sent : { inst, ...sent });
    for (const k of Object.keys(sent)) if (edits[k] === sent[k]) delete edits[k];
    notifyCases();
  }

  /** 存下改动、取最新的报告；和屏幕上的一样时返回 true。 */
  async function settle() {
    const shown = new Map(sections().filter(s => !omit.has(s.id)).map(s => [s.id, textOf(s)]));
    await save();
    if (!(await refresh())) return false;
    const now = sections().filter(s => !omit.has(s.id));
    return now.length === shown.size && now.every(s => shown.get(s.id) === textOf(s));
  }

  return {
    refresh,
    save,
    settle,
    sections,
    textOf,
    omit,
    get masked() { return (report && report.masked) || []; },
    get text() { return (report && report.text) || ""; },
    edit(key, value) {
      const s = sections().find(x => x.id === key);
      if (s && tidy(value) === (s.text || "")) delete edits[key];
      else edits[key] = value;
    },
    submit: () => api.post(`${base}/submit`, { omit: omitted(), digest: (report && report.digest) || "" }),
  };
}

/**
 * 打开弹窗；提交成功落定为 "sent"，否则 "closed"。没提交就关掉的，写过的字照样存下。
 * kind："fault" 故障报告，"app" 反馈 MineDeck 的问题；blank：是新的一份，能填的几段都展开。
 */
export function openCaseShare({ wait = null, inst, id, kind = "fault", blank = false }) {
  const K = KINDS[kind];
  const NOTE_TIP = K.noteTip;
  const draft = createCaseDraft({ inst, id, kind });
  const open = new Set();
  const rows = new Map(); // 段编号 → { el, sum, body, sw }
  let listScroll = null;
  let result = "closed";
  let ctl = null;
  let working = false;

  const maskedEl = h("span", { class: "csr-mk" });
  const listEl = h("div", { class: "csr-list" });
  const noteEl = h("p", { class: "csr-note", text: NOTE, "data-tip": NOTE_TIP });

  function setNote(text = NOTE, { bad = false, tip = NOTE_TIP } = {}) {
    noteEl.textContent = text;
    noteEl.classList.toggle("is-bad", bad);
    if (bad) noteEl.setAttribute("role", "alert");
    else noteEl.removeAttribute("role");
    setTip(noteEl, tip);
  }

  function paintMasked() {
    const n = draft.masked.reduce((a, m) => a + (m.count || 0), 0);
    maskedEl.textContent = n ? `已隐去 ${n} 处个人信息` : "";
    setTip(maskedEl, draft.masked.map(m => `${m.kind} ${m.count} 处`).join("\n"));
  }

  const sumText = s => (s.edit ? draft.textOf(s).replace(/\s+/g, " ") || "未填写" : s.summary || "");

  function clearRows() {
    for (const r of rows.values()) r.scroll?.destroy();
    rows.clear();
  }

  function destroyScrolls() {
    clearRows();
    listScroll?.destroy();
    listScroll = null;
  }

  function paintBody(s) {
    const r = rows.get(s.id);
    r.scroll?.destroy();
    r.scroll = null;
    r.body.replaceChildren();
    r.btn.setAttribute("aria-expanded", String(open.has(s.id)));
    if (!open.has(s.id)) return;
    if (s.edit) {
      const ta = h("textarea", { class: "csr-ta", rows: "2", maxlength: s.max ? String(s.max) : undefined, "aria-label": s.title, value: draft.textOf(s) });
      ta.addEventListener("input", () => {
        draft.edit(s.id, ta.value);
        r.shown = ta.value; // 框里现在是什么就记什么：后端隐去名字以后哪怕和最初那一份一样，也要把框换掉
        r.sum.textContent = sumText(s);
        setNote();
      });
      r.body.appendChild(ta);
    } else {
      const pre = h("pre", { class: "csr-pre" + (s.log ? " is-term" : ""), tabindex: "0", text: draft.textOf(s) });
      r.body.appendChild(pre);
      r.scroll = attachVScroll(pre);
    }
  }

  /** 第一次整块画；之后只换变了的那几行，展开着的、正在打字的不动。 */
  function paint() {
    if (ctl.closed) return;
    paintMasked();
    const list = draft.sections();
    const same = rows.size === list.length && list.every(s => rows.has(s.id));
    if (!same) {
      clearRows();
      listEl.replaceChildren();
      for (const s of list) {
        const sw = createSwitch({
          ariaLabel: `包含${s.title}`,
          checked: !draft.omit.has(s.id),
          disabled: !!s.lock,
          reason: s.lock ? "此项必须包含" : "",
          onChange: on => {
            if (on) draft.omit.delete(s.id);
            else draft.omit.add(s.id);
            rows.get(s.id).el.classList.toggle("is-off", !on);
            setNote();
            draft.refresh().then(ok => { if (ok) paintMasked(); }).catch(() => { /* 只为更新「已隐去几处」，提交前还会再取一次 */ });
          },
        });
        const sum = h("span", { class: "csr-sum" });
        const body = h("div", { class: "csr-body" });
        const btn = h("button", {
          type: "button",
          class: "csr-x",
          "aria-expanded": "false",
          onclick: () => {
            if (open.has(s.id)) open.delete(s.id);
            else open.add(s.id);
            paintBody(draft.sections().find(x => x.id === s.id) || s);
          },
        }, h("b", { text: s.title }), sum, h("span", { html: icon("chevronRight") }).firstElementChild);
        const el = h("div", { class: "csr-row" + (draft.omit.has(s.id) ? " is-off" : ""), "data-sec": s.id }, h("div", { class: "csr-rh" }, sw.el, btn), body);
        rows.set(s.id, { el, sum, body, btn, shown: null });
        listEl.appendChild(el);
      }
    }
    if (blank && !same) for (const s of list) if (s.edit) open.add(s.id);
    for (const s of list) {
      const r = rows.get(s.id);
      r.sum.textContent = sumText(s);
      const text = draft.textOf(s);
      if (r.shown !== text) {
        r.shown = text;
        paintBody(s);
      }
    }
  }

  async function load() {
    listEl.replaceChildren(skeletonRows({ count: 6 }));
    clearRows();
    syncButtons(true);
    try {
      await draft.refresh();
      if (ctl.closed) return;
      paint();
      syncButtons(false);
      if (blank) listEl.querySelector("textarea")?.focus({ preventScroll: true });
    } catch (e) {
      if (ctl.closed) return;
      listEl.replaceChildren(errorState("无法读取故障报告", e, { onRetry: load }));
    }
  }

  function syncButtons(off, label = "提交") {
    ctl.setButton("copy", { disabled: off }, false);
    ctl.setButton("send", { disabled: off, label }, false);
  }

  /** 忙着的时候整块锁住：不能再点第二下，也不能边发边改。 */
  async function work(label, fn) {
    if (working || ctl.closed) return;
    working = true;
    listEl.inert = true;
    ctl.setBusy(true);
    syncButtons(true, label);
    setNote();
    try {
      await fn();
    } catch (e) {
      if (ctl.closed) { // 点了提交就换页了：没提交成要说一声
        if (label === "正在提交…") toastErr(`未能提交${kind === "app" ? "反馈" : "故障报告"}`, e);
        return;
      }
      if (e && e.status === 409) await recheck();
      else setNote(label === "正在提交…" ? "提交失败，可稍后重试或复制报告" : "无法整理报告，请稍后重试", { bad: true, tip: (e && (e.hint || e.message)) || "" });
    } finally {
      working = false;
      listEl.inert = false;
      if (!ctl.closed) {
        ctl.setBusy(false);
        if (result !== "sent") syncButtons(false);
      }
    }
  }

  async function recheck() {
    try { await draft.refresh(); } catch { /* 取不到就先留着原来的，提交前还会再取 */ }
    paint();
    setNote("内容已更新，请确认后再次提交", { bad: true, tip: "" });
  }

  /** 不能空着的那一段空着：标红、光标落过去。只有反馈会这样。 */
  function missing() {
    const s = draft.sections().find(x => x.lock && x.edit && !draft.textOf(x));
    if (!s) return false;
    if (!open.has(s.id)) { open.add(s.id); paintBody(s); }
    const ta = rows.get(s.id).body.querySelector("textarea");
    ta.classList.add("is-bad");
    ta.addEventListener("input", () => ta.classList.remove("is-bad"), { once: true });
    shake(ta);
    ta.focus({ preventScroll: true });
    setNote(`请先填写${s.title}`, { bad: true, tip: "" });
    return true;
  }

  const send = () => !missing() && work("正在提交…", async () => {
    if (!(await draft.settle())) {
      paint();
      setNote("内容已更新，请确认后再次提交", { bad: true, tip: "" });
      return;
    }
    paint();
    try { await draft.submit(); } finally { notifyCases(); } // 没成功也可能已经送到，记录会变
    result = "sent";
    if (!ctl.closed) paintSent();
  });

  const copy = () => work("提交", async () => {
    await draft.settle(); // 复制的是隐去以后的，和屏幕上的不一样也照复制，同时把屏幕换成新的
    paint();
    if (await copyText(draft.text)) {
      await ctl.setButton("copy", { label: "已复制", icon: "check" }, false);
      setTimeout(() => { if (!ctl.closed && result !== "sent") ctl.setButton("copy", { label: "复制报告", icon: "copy" }, false); }, 1200);
    }
  });

  function paintSent() {
    destroyScrolls();
    ctl.dlg.classList.add("is-sent");
    maskedEl.textContent = "";
    ctl.extra.replaceChildren(h("div", { class: "csr-ok", role: "status" },
      h("span", { class: "csr-okg", html: icon("check") }),
      h("b", { text: K.sent[0] }),
      h("span", { text: K.sent[1] })));
    const done = h("button", { type: "button", class: "k-btn k-btn-pri", text: "完成", onclick: () => ctl.close("sent") });
    ctl.acts.replaceChildren(done);
    done.focus({ preventScroll: true });
  }

  const { promise, api: modal } = openModal({
    title: K.title,
    width: 600,
    headAction: [
      maskedEl,
      h("button", { type: "button", class: "k-btn-ico", "aria-label": "关闭", html: icon("x"), onclick: () => { if (!working) ctl.close(result); } }),
    ],
    extra: () => listEl,
    buttons: [
      { key: "copy", label: "复制报告", icon: "copy", disabled: true, onClick: () => { copy(); return false; } },
      { key: "send", label: "提交", tone: "primary", disabled: true, onClick: () => { send(); return false; } },
    ],
    // 不落在「提交」上：打开就按回车，还没看过的内容会直接发到官网。这里没有「取消」，落在弹窗自己身上，回车不做事
    focusEl: m => m.dlg,
    backdropClose: false,
    onMount: m => {
      ctl = m;
      m.dlg.classList.add("csr-dlg");
      m.acts.prepend(noteEl);
      listScroll = attachVScroll(listEl);
      load();
    },
  });
  closeOnLeave(wait, promise, modal);
  return promise.then(async () => {
    destroyScrolls();
    if (result !== "sent") await draft.save().catch(e => toastErr("填写的内容未能保存", e));
    return result;
  });
}
