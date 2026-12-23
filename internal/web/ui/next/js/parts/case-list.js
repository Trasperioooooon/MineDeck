// 「故障记录」弹窗（design-system/redesign/case-share.js）：详情页「···」里打开。一台服务器的故障，新的在前；
// 能分享、撤回、标记为已解决、删除。每一行同时只做一件事，做完只动那一行。
// 「反馈问题」的草稿（parts/feedback.js）用同一个列表，经 openRecords 换掉标题、地址和说法。

import { api } from "../core/api.js";
import { h } from "../core/dom.js";
import { ms, reduced } from "../core/motion.js";
import { confirm, openModal } from "../kit/confirm.js";
import { attachVScroll } from "../kit/scroll.js";
import { errorState, skeletonRows } from "../kit/states.js";
import { toastErr } from "../kit/toast.js";
import { icon } from "../lib/icons.js";
import { closeOnLeave, notifyCases, openCaseShare } from "./case-share.js";

/** 「今天 14:06」「昨天 21:40」「12-18」。 */
export function caseTime(iso, now = new Date()) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const p = n => String(n).padStart(2, "0");
  const days = Math.round((new Date(now.getFullYear(), now.getMonth(), now.getDate()) - new Date(d.getFullYear(), d.getMonth(), d.getDate())) / 864e5);
  const hm = `${p(d.getHours())}:${p(d.getMinutes())}`;
  if (days === 0) return `今天 ${hm}`;
  if (days === 1) return `昨天 ${hm}`;
  return `${p(d.getMonth() + 1)}-${p(d.getDate())}`;
}

/** 一行说明：怎么修好的（人或 AI 写的优先，没写用程序比出来的改动），后面跟现在的状态。 */
export function caseSummary(c) {
  const how = c.fix || c.change || "";
  if (c.state === "fixed") return [how || "已解决", sentText(c)].filter(Boolean).join(" · ");
  if (c.confirm) return `${how}，等待确认`;
  return how ? `${how}，尚未解决` : "尚未解决";
}

/** 提交过的写「已提交」；发出去没等到回应的，撤回一次就能确定。 */
export const sentText = c => (c.unsure ? "提交结果未确认" : c.submitted ? "已提交" : "");

export function openCaseList({ wait, inst }) {
  return openRecords({
    wait,
    title: "故障记录",
    url: `/api/instances/${encodeURIComponent(inst)}/cases`,
    empty: "暂无故障记录",
    share: "查看并分享报告",
    delTitle: "删除这条故障记录？",
    summary: caseSummary,
    open: c => openCaseShare({ wait, inst, id: c.id }),
  });
}

/** 通用的一列。o.add 是标题右边多放的一颗键：{ label, run }。 */
export function openRecords({ wait = null, title, url, empty, share, delTitle, summary, open, add = null }) {
  const listEl = h("div", { class: "csr-list" });
  let ctl = null;
  let vs = null;
  let seq = 0;
  const busy = new Set(); // 正在处理的那几行，整列重画以后仍锁着

  const btn = (ic, label, fn, cls = "") => h("button", { type: "button", class: `k-btn-ico ${cls}`.trim(), "aria-label": label, "data-tip": label, html: icon(ic), onclick: fn });
  const item = c => `/api/cases/${encodeURIComponent(c.id)}`;

  function paint(list) {
    if (!list.length) {
      listEl.replaceChildren(h("div", { class: "csr-none", text: empty }));
      return;
    }
    listEl.replaceChildren(...list.map(rowOf));
  }

  function rowOf(c) {
    const fixed = c.state !== "open"; // 反馈没有「修没修好」，都能提交
    const row = h("div", { class: "csr-it", "data-case": c.id });
    row.inert = busy.has(c.id);
    // 一行里的几颗键共用一把锁：请求没回来以前再点哪颗都不算
    const once = fn => async () => {
      if (busy.has(c.id)) return;
      busy.add(c.id);
      row.inert = true;
      try {
        await fn();
      } finally {
        busy.delete(c.id);
        for (const el of listEl.children) if (el.dataset.case === c.id) el.inert = false;
      }
    };
    const act = (what, req) => once(async () => {
      try {
        await req();
      } catch (e) {
        toastErr(what, e);
        return;
      }
      notifyCases();
      await reload();
    });
    const main = c.submitted
      ? btn("archiveRestore", "撤回提交", act("无法撤回，请稍后重试", () => api.post(`${item(c)}/withdraw`)))
      : fixed
        ? btn("share", share, once(async () => {
            await open(c);
            await reload();
          }))
        : btn("check", "标记为已解决", act("无法标记为已解决", () => api.post(`${item(c)}/resolve`)));
    const del = btn("trash", "删除", once(async () => {
      if (c.submitted) {
        const ask = confirm({ title: delTitle, body: "内容已提交。删除记录后，无法再从这里撤回。", icon: "trash", danger: true, okText: "删除记录" });
        closeOnLeave(wait, ask, ask.api);
        if (await ask !== "ok") return;
      }
      try {
        await api.del(item(c));
      } catch (e) {
        toastErr("无法删除记录", e);
        return;
      }
      notifyCases();
      if (!reduced() && row.isConnected) {
        row.classList.add("is-gone");
        await new Promise(r => setTimeout(r, ms("--dur-remove") || 160));
      }
      await reload(); // 等动画的时候整列可能重画过，不能只去掉手里这一行
    }), "is-del");
    row.append(
      statusOf(c),
      h("div", { class: "csr-m" }, h("b", { text: c.title }), h("span", { text: summary(c), "data-tip": summary(c) })),
      h("time", { text: caseTime(c.fixedAt || c.opened) }), main, del);
    return row;
  }

  function statusOf(c) {
    if (c.state === undefined) return h("span", { class: "csr-st is-plain", html: icon(c.submitted ? "check" : "pencil") });
    return h("span", { class: "csr-st" + (c.state === "fixed" ? "" : " is-open"), "data-tip": c.state === "fixed" ? "已解决" : "尚未确认解决", html: icon(c.state === "fixed" ? "check" : "clock") });
  }

  async function reload() {
    const my = ++seq;
    try {
      const list = await api.get(url);
      if (ctl.closed || my !== seq) return;
      paint(Array.isArray(list) ? list : []);
      if (vs) vs.paint();
    } catch (e) {
      if (!ctl.closed && my === seq) listEl.replaceChildren(errorState(`无法读取${title}`, e, { onRetry: reload }));
    }
  }

  let adding = false;
  async function addNew() {
    if (adding) return;
    adding = true;
    try {
      await add.run();
    } catch (e) {
      toastErr(`无法${add.label}`, e); // 换页的它自己会忽略
      return;
    } finally {
      adding = false;
    }
    if (!ctl.closed) reload();
  }

  const { promise, api: modal } = openModal({
    title,
    width: 520,
    headAction: [add ? h("button", { type: "button", class: "k-btn k-btn-sm", text: add.label, onclick: addNew }) : null, h("button", { type: "button", class: "k-btn-ico", "aria-label": "关闭", html: icon("x"), onclick: () => ctl.close() })].filter(Boolean),
    extra: () => listEl,
    buttons: [],
    backdropClose: true,
    onMount: a => {
      ctl = a;
      a.dlg.classList.add("csr-dlg");
      a.acts.remove();
      vs = attachVScroll(listEl);
      listEl.replaceChildren(skeletonRows({ count: 3 }));
      reload();
    },
  });
  closeOnLeave(wait, promise, modal);
  return promise.then(() => { if (vs) vs.destroy(); });
}
