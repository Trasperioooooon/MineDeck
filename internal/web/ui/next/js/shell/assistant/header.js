// AI 助手抽屉顶上一行（第二稿）：会话记录、标题（点了一下就地改名）、用量圆环、新会话、关闭。
// 标题下面不再写服务器和模型。圆环：今日额度有上限时弧长是已用的比例、到上限变警告色，
// 没有上限时只画底圈；悬停看本次会话的用量与费用、今日已用和上限（不写上下文长度，程序没有这个数）。
// 没有会话时不显示圆环。

import { h } from "../../core/dom.js";
import { icon } from "../../lib/icons.js";
import { fmtTokens } from "./attachments.js";

const AI_GUARANTEE_TIP = "待装项目的增减直接暂存并记录。清空清单、安装和其他写操作须由你确认，危险操作还需额外确认。\n发给 AI 前会自动替换路径用户名、局域网 IP、密钥与密码。";

const RING_C = 2 * Math.PI * 6; // 圆环半径 6，周长

function fmtMoney(amount, currency) {
  const sym = currency === "USD" ? "$" : "¥";
  if (amount < 0.01) return `${sym}${amount.toFixed(4)}`;
  return `${sym}${amount.toFixed(2)}`;
}

/** 本次会话的用量与费用：把各条回复的 usage、cost 加起来，几种货币分开写 */
function sessionUsage(cur) {
  let tokens = 0;
  let estimated = false;
  const cost = {};
  let priced = false;
  for (const it of (cur && cur.items) || []) {
    if (it.kind !== "assistant") continue;
    const u = it.usage;
    if (u) {
      tokens += (u.input || 0) + (u.output || 0) + (u.cacheRead || 0) + (u.cacheWrite || 0);
      if (u.estimated) estimated = true;
    }
    const c = it.cost;
    if (c && c.amount > 0 && c.source !== "local") {
      cost[c.currency || "USD"] = (cost[c.currency || "USD"] || 0) + c.amount;
      priced = true;
    }
  }
  return { tokens, estimated, cost, priced };
}

/** 圆环的悬停文字：本次会话用了多少、约多少钱；今日已用和上限。查不到价格时不写钱 */
function ringTip(state) {
  const cur = state.cur;
  const q = (cur && cur.quota) || (state.status && state.status.quota) || { used: 0, limit: 0 };
  const lines = [];
  const u = sessionUsage(cur);
  let first = `本次会话 ${fmtTokens(u.tokens)} token`;
  if (u.priced) {
    const money = Object.keys(u.cost).sort().map(c => fmtMoney(u.cost[c], c)).join(" + ");
    first += ` · 约 ${money}`;
  }
  if (u.estimated) first += "（按字数估算）";
  lines.push(u.tokens || u.priced ? first : "本次会话还没有用量");
  lines.push(q.limit > 0
    ? `今日已用 ${fmtTokens(q.used)} / ${fmtTokens(q.limit)} token`
    : `今日已用 ${fmtTokens(q.used)} token`);
  return lines.join("\n");
}

/** 用量小圆环：有上限画已用比例的弧，到上限变警告色；没有上限只画底圈 */
function renderRing(state) {
  const cur = state.cur;
  const q = (cur && cur.quota) || (state.status && state.status.quota) || { used: 0, limit: 0 };
  const full = q.limit > 0 && q.used >= q.limit;
  const frac = q.limit > 0 ? Math.min(1, q.used / q.limit) : 0;
  const tip = ringTip(state);
  // svg 命名空间，用 innerHTML 拼（内容只有数字，没有外来字）
  return h("span", {
    class: "as-rib",
    "data-tip": tip,
    role: "img",
    "aria-label": "用量：" + tip.replace(/\n/g, "；"),
    html: `<svg class="as-ring${full ? " is-full" : ""}" viewBox="0 0 16 16" aria-hidden="true">`
      + `<circle cx="8" cy="8" r="6"/>`
      + (q.limit > 0 ? `<circle class="as-ring-arc" cx="8" cy="8" r="6" stroke-dasharray="${(frac * RING_C).toFixed(2)} ${RING_C.toFixed(2)}"/>` : "")
      + `</svg>`,
  });
}

export function createHeader(ctx) {
  const { state, act } = ctx;
  const el = h("header", { class: "as-hd" });

  function closeBtn() {
    return h("button", {
      type: "button",
      class: "as-rb",
      "aria-label": "关闭 AI 助手",
      "data-tip": "关闭（Esc）",
      html: icon("x"),
      onclick: () => act.close(),
    });
  }

  function listBtn() {
    return h("button", {
      type: "button",
      class: "as-rb",
      "aria-label": "会话记录",
      "data-tip": "会话记录",
      html: icon("clock"),
      onclick: () => { state.view = "list"; state.editingTitle = false; act.renderBody(); },
    });
  }

  function newBtn() {
    return h("button", {
      type: "button",
      class: "as-rb",
      "aria-label": "新会话",
      "data-tip": "新会话",
      html: icon("plus"),
      onclick: e => act.openNewSessionMenu(e.currentTarget),
    });
  }

  /** 标题：平时是字、点一下就地改名（和现在一样） */
  function titleBox() {
    const cur = state.cur;
    const box = h("div", {
      class: "as-tt" + (cur ? " is-ed" : "") + (state.editingTitle ? " is-editing" : ""),
      "data-tip": cur && !state.editingTitle ? `${cur.title}（点击改名）\n${AI_GUARANTEE_TIP}` : AI_GUARANTEE_TIP,
    });

    if (cur && state.editingTitle) {
      const input = h("input", {
        type: "text",
        value: cur.title || "",
        maxlength: "60",
        "aria-label": "修改会话名称",
      });
      let done = false;
      const finish = async save => {
        if (done) return;
        done = true;
        const val = input.value.trim();
        state.editingTitle = false;
        if (save && val && val !== cur.title) {
          await act.renameSession(cur.id, val);
        }
        render();
      };
      input.addEventListener("keydown", e => {
        if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：回车是选字、Esc 是取消候选字
        if (e.key === "Enter") { e.preventDefault(); finish(true); }
        else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(false); }
      });
      input.addEventListener("blur", () => finish(true));
      box.appendChild(input);
      requestAnimationFrame(() => { input.focus({ preventScroll: true }); input.select(); });
    } else {
      box.appendChild(h("div", { class: "as-tn", text: (cur && cur.title) || "AI 助手" }));
      if (cur) {
        box.addEventListener("click", () => {
          state.editingTitle = true;
          render();
        });
      }
    }
    return box;
  }

  function render() {
    el.replaceChildren();
    const st = state.status;
    const isGate = !!state.statusErr || !st || (!st.allowed && state.view !== "list");

    if (state.view === "list") {
      const backBtn = h("button", {
        type: "button",
        class: "as-rb",
        "aria-label": "返回对话",
        "data-tip": "返回对话",
        html: icon("arrowLeft"),
        onclick: () => { state.view = "chat"; state.editingListId = ""; state.confirmDelId = ""; act.renderBody(); },
      });
      const title = h("div", { class: "as-tt" },
        h("div", { class: "as-tn", text: "历史对话" }),
        h("div", { class: "as-ts", text: `${state.sessions.length} / 20` }),
      );
      const nb = st && st.allowed ? h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        onclick: e => act.openNewSessionMenu(e.currentTarget),
      }, h("span", { class: "k-btn-lbl", html: icon("plus") }, "新对话")) : null;
      el.append(...[backBtn, title, nb, closeBtn()].filter(Boolean));
      return;
    }

    if (isGate) {
      const title = h("div", { class: "as-tt", "data-tip": AI_GUARANTEE_TIP },
        h("div", { class: "as-tn", text: "AI 助手" }),
      );
      const lb = state.sessions.length ? listBtn() : null;
      el.append(...[title, lb, closeBtn()].filter(Boolean));
      return;
    }

    // 对话态：会话记录 + 标题 + 圆环 + 新会话 + 关闭
    const kids = [listBtn(), titleBox()];
    if (state.cur) kids.push(renderRing(state));
    kids.push(newBtn(), closeBtn());
    el.append(...kids);
  }

  /** 正在顶栏改名时不重画（重画会换掉输入框，敲了一半的字、光标、焦点、输入法组字都没了） */
  function isRenaming() {
    return state.editingTitle && !!el.querySelector(".as-tt.is-editing input");
  }

  return { el, render, isRenaming };
}
