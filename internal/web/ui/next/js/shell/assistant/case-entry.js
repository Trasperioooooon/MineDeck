// 对话末尾的两行入口（design-system/redesign/assistant2.html?st=case、st=bug）：
//   · 「服务器已恢复运行 · 查看并分享报告」：这个会话关联的那台服务器、这个会话开始以后修好的故障。
//     别的时候修好的，在控制台横幅和「故障记录」里。
//   · 「记录了 MineDeck 的一处问题 · 查看并提交」：这个会话里 AI 写的草稿。

import { api } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { CASES_CHANGED, openCaseShare } from "../../parts/case-share.js";
import { openDraft } from "../../parts/feedback.js";

const POLL_MS = 15000;
const POLL_MAX = 20; // 最多等五分钟：启动完成以后一分钟就能定，撑得久的要人确认

export function createCaseEntry(ctx) {
  const { state } = ctx;
  const lines = new Map(); // "case"、"bug" → { id, el }
  let timer = 0;
  let left = 0;
  let seq = 0;
  let opening = false;

  function drop(key) {
    const x = lines.get(key);
    if (x) x.el.remove();
    lines.delete(key);
  }

  /** 换会话、关抽屉：停下来，等着的结果作废。 */
  function stop() {
    seq++;
    clearTimeout(timer);
    timer = 0;
    for (const k of [...lines.keys()]) drop(k);
  }

  /** 会话空下来时看一次：AI 刚修完，多半还要等一分钟。 */
  function check(fresh = true) {
    const s = state.cur;
    clearTimeout(timer);
    if (!s || s.busy || !state.open) return;
    if (fresh) left = POLL_MAX;
    const my = ++seq;
    const mine = fn => list => { if (my === seq && state.cur && state.cur.id === s.id) fn(Array.isArray(list) ? list : []); };
    const quiet = () => { /* 只是多一行入口，取不到就不出 */ };
    if (s.inst) api.get(`/api/instances/${encodeURIComponent(s.inst)}/cases`).then(mine(list => onCases(list, s))).catch(quiet);
    if (fresh) {
      api.get("/api/feedback").then(mine(list => {
        const b = list.find(x => x.session === s.id && !x.submitted);
        if (b) show("bug", b.id, { ic: "info", text: "记录了 MineDeck 的一处问题", btn: "查看并提交", cls: " is-plain", open: () => openDraft({ id: b.id }) });
        else drop("bug");
      })).catch(quiet);
    }
  }

  function onCases(list, s) {
    const since = new Date(s.created).getTime();
    const c = list.find(x => x.state === "fixed" && !x.hidden && !x.submitted && new Date(x.fixedAt).getTime() >= since);
    if (c) {
      show("case", c.id, { ic: "check", text: "服务器已恢复运行", btn: "查看并分享报告", cls: "", open: () => openCaseShare({ inst: s.inst, id: c.id }) });
      return;
    }
    drop("case");
    // 改过了、还没定下来的才接着等
    if (list.some(x => x.state === "open" && x.change && !x.confirm) && left-- > 0) timer = setTimeout(() => check(false), POLL_MS);
  }

  function show(key, id, { ic, text, btn, cls, open }) {
    const old = lines.get(key);
    if (old && old.id === id) { keepLast(); return; }
    drop(key);
    const el = h("div", { class: "csr-as" + cls, role: "status" },
      h("span", { html: icon(ic) }).firstElementChild,
      h("span", { text }),
      h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        text: btn,
        onclick: async () => {
          if (opening) return;
          opening = true;
          try {
            if (await open() === "sent") drop(key); // AI 正忙时 check 不看，这里直接收起
          } catch (e) {
            toastErr("无法打开报告", e);
          } finally {
            opening = false;
          }
        },
      }));
    lines.set(key, { id, el });
    keepLast(true);
  }

  /** 新消息加进来以后仍排在最后。 */
  function keepLast(scroll = false) {
    const box = ctx.ui.messagesEl && ctx.ui.messagesEl();
    if (!box || !lines.size) return;
    const els = [...lines.values()].map(x => x.el);
    const tail = [...box.children].slice(-els.length);
    if (els.some((el, i) => tail[i] !== el)) box.append(...els);
    if (scroll) ctx.ui.scrollBottom(false);
  }

  window.addEventListener(CASES_CHANGED, () => check()); // 在这里或别处提交、删除过；助手一直都在，不用摘

  return { check, stop, keepLast };
}
