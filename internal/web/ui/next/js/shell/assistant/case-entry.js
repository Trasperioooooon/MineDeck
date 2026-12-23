// 对话末尾的「服务器已恢复运行 · 查看并分享报告」（design-system/redesign/assistant2.html?st=case）。
// 只看这个会话关联的那台服务器、这个会话开始以后修好的故障：别的时候修好的，在控制台横幅和「故障记录」里。

import { api } from "../../core/api.js";
import { h } from "../../core/dom.js";
import { icon } from "../../lib/icons.js";
import { openCaseShare } from "../../parts/case-share.js";

const POLL_MS = 15000;
const POLL_MAX = 20; // 最多等五分钟：启动完成以后一分钟就能定，撑得久的要人确认

export function createCaseEntry(ctx) {
  const { state } = ctx;
  let el = null;
  let shownId = "";
  let timer = 0;
  let left = 0;
  let seq = 0;
  let opening = false;

  function clear() {
    if (el) el.remove();
    el = null;
    shownId = "";
  }

  /** 换会话、关抽屉：停下来，等着的结果作废。 */
  function stop() {
    seq++;
    clearTimeout(timer);
    timer = 0;
    clear();
  }

  /** 会话空下来时看一次：AI 刚修完，多半还要等一分钟。 */
  function check(fresh = true) {
    const s = state.cur;
    clearTimeout(timer);
    if (!s || !s.inst || s.busy || !state.open) return;
    if (fresh) left = POLL_MAX;
    const my = ++seq;
    api.get(`/api/instances/${encodeURIComponent(s.inst)}/cases`).then(list => {
      if (my !== seq || !state.cur || state.cur.id !== s.id) return;
      const since = new Date(s.created).getTime();
      const mine = (Array.isArray(list) ? list : []).filter(c => new Date(c.fixedAt || c.opened).getTime() >= since || c.state === "open");
      const c = mine.find(x => x.state === "fixed" && !x.hidden && !x.submitted);
      if (c) show(c, s.inst);
      else {
        clear();
        // 改过了、还没定下来的才接着等
        if (mine.some(x => x.state === "open" && x.change && !x.confirm) && left-- > 0) timer = setTimeout(() => check(false), POLL_MS);
      }
    }).catch(() => { /* 只是多一行入口，取不到就不出 */ });
  }

  function show(c, inst) {
    if (shownId === c.id && el) { keepLast(); return; }
    clear();
    shownId = c.id;
    el = h("div", { class: "csr-as", role: "status" },
      h("span", { html: icon("check") }).firstElementChild,
      h("span", { text: "服务器已恢复运行" }),
      h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        text: "查看并分享报告",
        onclick: async () => {
          if (opening) return;
          opening = true;
          try {
            if (await openCaseShare({ api, inst, id: c.id }) === "sent") clear();
          } finally {
            opening = false;
          }
        },
      }));
    keepLast(true);
  }

  /** 新消息加进来以后仍排在最后。 */
  function keepLast(scroll = false) {
    const box = ctx.ui.messagesEl();
    if (!el || !box) return;
    if (box.lastElementChild !== el) box.appendChild(el);
    if (scroll) ctx.ui.scrollBottom(false);
  }

  return { check, stop, keepLast };
}
