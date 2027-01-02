// 「全部隧道」共用一个滚动区。本机行按本机编号复用，平台行按平台和规范化后的编号复用。
import { h } from "../../core/dom.js";
import { play } from "../../core/motion.js";
import { spinWhile } from "../../kit/busy.js";
import { removeRow } from "../../kit/swap.js";
import { setTip } from "../../kit/tip.js";
import { platformTunnelBlock } from "../../parts/platform-tunnel.js";
import { PLAT, platIn, providers, proxyKey } from "./tunnels-platform.js";

const groupTip = "已在平台上创建，尚未在 MineDeck 中使用。绑定到服务器后即可启动。";
const rowKey = t => t.id ? "t:" + t.id : "o:" + proxyKey(t);

function write(el, value) {
  if (el.textContent !== value) el.textContent = value;
}

export function createTunnelList(ctx, st, platform, actions, list, { localRow, paint, makeIcon }) {
  const visible = p => !st.pf || st.pf === p;
  let localReady = false;
  const shownAccounts = new Map();

  function platformRow(t, row) {
    if (!row) {
      row = h("div", { class: "stn-row", "data-o": proxyKey(t) },
        h("div", { class: "stn-rm" },
          h("div", { class: "stn-r1" },
            h("span", { class: "stn-rn" }), h("span", { class: "stn-tag is-plain" })),
          h("div", { class: "stn-r2" })),
        h("div", { class: "stn-ra" }, h("span", { class: "stn-op" })),
        h("div", { class: "stn-rs" }),
        h("div", { class: "stn-rx" }, actions.makeButton("bind", t), actions.makeButton("del", t)));
    }
    const node = t.nodeName || (t.nodeId ? `节点 #${t.nodeId}` : "");
    row._platform = t;
    const meta = [PLAT[t.provider], node, `隧道 ${t.proxyId}`].filter(Boolean).join(" · ");
    const sub = row.querySelector(".stn-r2");
    const bad = t.banned && platformTunnelBlock(t, true);
    write(row.querySelector(".stn-rn"), t.name || `隧道 ${t.proxyId}`);
    write(row.querySelector(".stn-tag"), String(t.type || "—").toUpperCase());
    write(sub, bad || meta);
    sub.classList.toggle("is-bad", !!bad);
    if (sub.dataset.tip !== (bad || meta)) setTip(sub, bad || meta);
    write(row.querySelector(".stn-op"), `本地端口 ${t.localPort || "—"}`);
    return row;
  }

  function heading(old, count, slow) {
    const head = old || h("div", { class: "stn-gh", "data-tip": groupTip },
      h("span", { class: "stn-gt", text: "平台上的其他隧道" }));
    if (slow) {
      if (!head.querySelector(".k-spin")) head.replaceChildren(head.firstChild, makeIcon("spinner", "k-spin"));
    } else {
      let n = head.querySelector(".stn-tc");
      if (!n) {
        n = h("span", { class: "stn-tc" });
        head.replaceChildren(head.firstChild, n);
      }
      write(n, String(count));
    }
    return head;
  }

  function errorRow(old, p) {
    const row = old || h("div", { class: "stn-ge", "data-ge": p },
      makeIcon("warn"), h("span", { text: `无法读取${platIn(p)}上的隧道` }),
      h("button", {
        type: "button", class: "k-btn k-btn-sm", "data-a": "retry",
        onclick: e => spinWhile(e.currentTarget, () => platform.retry(p)),
      }, makeIcon("refresh"), "重试"));
    setTip(row.querySelector("span"), platform.by[p].error);
    return row;
  }

  function render(filtering) {
    const old = new Map();
    for (const el of list.children) {
      if (!el.hasAttribute("data-leaving")) old.set(el.dataset.t ? "t:" + el.dataset.t : el._listKey, el);
    }
    const rows = [];
    const add = (k, build) => {
      const el = build(old.get(k));
      old.delete(k);
      el._listKey = k;
      rows.push(el);
      return el;
    };
    const shown = providers.filter(visible);
    const local = st.tuns.filter(t => visible(t.provider));
    const other = platform.others().filter(t => visible(t.provider));
    const errors = shown.filter(p => platform.by[p].error);
    const slow = shown.some(p => platform.by[p].slow);
    for (const t of local) {
      const row = add(rowKey(t), el => localRow(t, el));
      actions.update(row, t);
    }
    if (local.length && (other.length || slow)) {
      add("header", el => heading(el, other.length, slow));
    }
    for (const t of other) {
      const row = add(rowKey(t), el => platformRow(t, el));
      actions.update(row, t);
    }
    for (const p of errors) add(p, el => errorRow(el, p));
    // 筛选由整批切换的动效处理。账户已更换或断开时直接收掉原账户的行。
    for (const el of old.values()) {
      const t = el._platform;
      if (!filtering && t && visible(t.provider) && platform.connected(t.provider) &&
          platform.by[t.provider].account === t.account) leave(t);
      else el.remove();
    }
    // 最后一条的退场结束后才显示空态。初次读取很快时不闪过「暂无隧道」。
    if (!rows.length && !list.querySelector("[data-leaving]")) {
      const waiting = st.acctFirst || shown.some(p => platform.connected(p) && !platform.by[p].rows);
      if (slow) {
        add("waiting", el => el || h("div", { class: "stn-empty" }, makeIcon("spinner", "k-spin"), "正在读取平台上的隧道…"));
      } else if (!waiting) {
        const msg = st.pf ? `暂无${platIn(st.pf)}隧道` : "暂无隧道";
        add("empty:" + msg, el => el || h("div", { class: "stn-empty", text: msg }));
      }
    }
    // 跳过正在退场的行，避免插入新行时把原来的菜单锚点或编辑框从文档中取下。
    let at = list.firstElementChild;
    for (const row of rows) {
      while (at?.hasAttribute("data-leaving")) at = at.nextElementSibling;
      if (row !== at) {
        const t = row._platform;
        const entering = !filtering && !row.parentNode &&
          (t ? shownAccounts.get(t.provider) === t.account : row.dataset.t && localReady);
        if (row.parentNode === list && list.moveBefore) list.moveBefore(row, at);
        else {
          const focused = row.contains(document.activeElement) ? document.activeElement : null;
          list.insertBefore(row, at);
          focused?.focus({ preventScroll: true });
        }
        if (entering) play(row, [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
          { dur: "--dur-in", ease: "--ease-out" });
      }
      at = row.nextElementSibling;
    }
    // 本机和两家平台可能先后返回。每份列表首次显示时直接落位，空列表也算已取到。
    localReady = true;
    for (const p of providers) {
      const { rows, account } = platform.by[p];
      if (rows) shownAccounts.set(p, account);
      else shownAccounts.delete(p);
    }
    actions.updateMenu();
  }

  function leave(t) {
    const row = [...list.children].find(el => (t.id ? el.dataset.t === t.id :
      el.dataset.o === proxyKey(t) && el._platform.account === t.account) && !el.hasAttribute("data-leaving"));
    if (!row) return;
    row.setAttribute("data-leaving", "");
    row.inert = true;
    ctx.run(async () => {
      await ctx.wait(removeRow(row));
      paint(false);
    });
  }
  return { render, leave };
}
