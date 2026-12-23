// 「故障记录」弹窗（design-system/redesign/case-share.js）：详情页「···」里打开。一台服务器的故障，新的在前；
// 能分享、撤回、标记为已解决、删除。每一行同时只做一件事，做完只动那一行。
// 「反馈问题」的草稿（parts/feedback.js）用同一个列表，经 openRecords 换掉标题、地址和说法。

import { isLeft } from "../core/api.js";
import { h } from "../core/dom.js";
import { ms, reduced } from "../core/motion.js";
import { confirm, openModal } from "../kit/confirm.js";
import { attachVScroll } from "../kit/scroll.js";
import { errorState, skeletonRows } from "../kit/states.js";
import { toastErr } from "../kit/toast.js";
import { icon } from "../lib/icons.js";
import { openCaseShare } from "./case-share.js";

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
  if (c.state === "fixed") return [how || "已解决", c.submitted ? "已提交" : ""].filter(Boolean).join(" · ");
  if (c.confirm) return `${how}，等待确认`;
  return how ? `${how}，尚未解决` : "尚未解决";
}

export function openCaseList({ api, inst }) {
  return openRecords({
    api,
    title: "故障记录",
    url: `/api/instances/${encodeURIComponent(inst)}/cases`,
    empty: "暂无故障记录",
    share: "查看并分享报告",
    delTitle: "删除这条故障记录？",
    summary: caseSummary,
    open: c => openCaseShare({ api, inst, id: c.id }),
  });
}

/** 通用的一列。o.add 是标题右边多放的一颗键：{ label, run }。 */
export function openRecords({ api, title, url, empty, share, delTitle, summary, open, add = null }) {
  const listEl = h("div", { class: "csr-list" });
  let ctl = null;
  let vs = null;
  let changed = false;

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
    // 一行里的几颗键共用一把锁：请求没回来以前再点哪颗都不算
    const once = fn => async () => {
      if (row.inert) return;
      row.inert = true;
      try { await fn(); } catch (e) { if (!isLeft(e)) throw e; } finally { row.inert = false; }
    };
    const act = (what, req) => once(async () => {
      try {
        await req();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr(what, e);
        return;
      }
      changed = true;
      await reload();
    });
    const main = c.submitted
      ? btn("archiveRestore", "撤回提交", act("无法撤回，请稍后重试", () => api.post(`${item(c)}/withdraw`)))
      : fixed
        ? btn("share", share, once(async () => {
            if (await open(c) === "sent") changed = true;
            await reload();
          }))
        : btn("check", "标记为已解决", act("无法标记为已解决", () => api.post(`${item(c)}/resolve`)));
    const del = btn("trash", "删除", once(async () => {
      if (c.submitted && await confirm({ title: delTitle, body: "内容已提交。删除记录后，无法再从这里撤回。", icon: "trash", danger: true, okText: "删除记录" }) !== "ok") return;
      try {
        await api.del(item(c));
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("无法删除记录", e);
        return;
      }
      changed = true;
      if (!reduced() && row.isConnected) {
        row.classList.add("is-gone");
        await new Promise(r => setTimeout(r, ms("--dur-remove") || 160));
      }
      row.remove();
      if (!listEl.childElementCount) paint([]);
      if (vs) vs.paint();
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
    try {
      const list = await api.get(url);
      if (ctl.closed) return;
      paint(Array.isArray(list) ? list : []);
      if (vs) vs.paint();
    } catch (e) {
      if (isLeft(e)) { ctl.close(); return; }
      if (!ctl.closed) listEl.replaceChildren(errorState(`无法读取${title}`, e, { onRetry: reload }));
    }
  }

  const { promise } = openModal({
    title,
    width: 520,
    headAction: [add ? h("button", { type: "button", class: "k-btn k-btn-sm", text: add.label, onclick: async () => {
      if (await add.run() === "sent") changed = true;
      if (!ctl.closed) reload();
    } }) : null, h("button", { type: "button", class: "k-btn-ico", "aria-label": "关闭", html: icon("x"), onclick: () => ctl.close() })].filter(Boolean),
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
  return promise.then(() => {
    if (vs) vs.destroy();
    return changed;
  });
}
