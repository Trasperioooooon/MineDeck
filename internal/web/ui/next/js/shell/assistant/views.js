// AI 助手抽屉的视图组装（第二稿）：对话视图、会话列表视图、门页，以及消息的增量更新、
// 底部区「确认框顶替输入框」的切换。抽屉外壳与 SSE 连接在 shell/assistant.js，会话数据与动作在 session.js。

import { h } from "../../core/dom.js";
import { localOnly } from "../../core/env.js";
import * as router from "../../core/router.js";
import { attachVScroll } from "../../kit/scroll.js";
import { icon } from "../../lib/icons.js";
import { AI_GUARANTEE_TIP } from "./header.js";
import { renderItemNode, syncAsstItem } from "./render.js";

const IDEAS = [
  "看看服务器现在的状态和配置",
  "为什么朋友连不上这台服务器？",
  "帮我检查最近的报错日志",
];

export function createViews(ctx) {
  const { state, act } = ctx;
  const { mainEl, footEl } = ctx.els;

  let msgsEl = null;
  let vsChat = null;
  let stickBottom = true;
  let lastDockSig = "";

  function itemHandlers() {
    return {
      session: state.cur,
      onSent: (itemId, toolId) => act.openSentPreview(itemId, toolId),
      onReuse: it => ctx.composer.recycle(it),
      onDecideGuide: (sessionId, id, decision) => act.decideGuide(sessionId, id, decision),
    };
  }

  function patchItemDom(it) {
    if (!msgsEl) return;
    // 移除空会话引导块
    msgsEl.querySelector(".as-gt")?.remove();
    const existing = msgsEl.querySelector(`:scope > [data-item="${CSS.escape(it.id)}"]`);
    if (existing && it.kind === "assistant") {
      syncAsstItem(existing, it, itemHandlers());
    } else if (existing) {
      existing.replaceWith(renderItemNode(it, itemHandlers()));
    } else {
      msgsEl.appendChild(renderItemNode(it, itemHandlers()));
    }
    ctx.caseEntry.keepLast();
    scrollChatBottom(false);
  }

  function removeItemDom(id) {
    if (!msgsEl) return;
    const node = msgsEl.querySelector(`:scope > [data-item="${CSS.escape(id)}"]`);
    if (node) node.remove();
  }

  function scrollChatBottom(force = false) {
    if (!msgsEl) return;
    if (force || stickBottom) {
      msgsEl.scrollTop = msgsEl.scrollHeight;
      if (vsChat) vsChat.paint();
    }
  }

  // ---- 底部区：确认框顶替输入框 ----
  // 队列没变就不重画确认框（正在填拒绝理由时来了条流式更新不能把输入框换掉）
  function syncFoot() {
    const q = ctx.dock.queue();
    const sig = q.map(x => `${x.key}:${x.tool ? x.tool.status : "mcp"}`).join("|");
    const show = q.length > 0;
    ctx.dock.el.hidden = !show;
    if (ctx.composer.el.isConnected) ctx.composer.el.hidden = show;
    if (msgsEl) msgsEl.querySelectorAll(".as-ideas button").forEach(b => { b.disabled = show; });
    if (show) {
      if (sig !== lastDockSig) {
        lastDockSig = sig;
        ctx.dock.update(q);
      }
    } else if (lastDockSig) {
      lastDockSig = "";
      ctx.dock.update([]);
    }
  }

  // ---- 门页渲染 ----
  function renderGate() {
    if (vsChat) { vsChat.destroy(); vsChat = null; }
    msgsEl = null;
    mainEl.replaceChildren();
    footEl.replaceChildren(ctx.dock.el);

    let ic = "sparkle";
    let muted = false;
    let t1 = "";
    let t2 = "";
    let actBtn = null;
    let sec = null;

    if (state.statusErr) {
      ic = "warn";
      muted = true;
      t1 = "连不上 AI 助手";
      t2 = "请稍后重试，或检查 MineDeck 服务状态";
      actBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-pri",
        text: "重试",
        onclick: () => act.loadStatusAndSessions(),
      });
    } else if (!state.status) {
      t1 = "正在加载…";
    } else if (!state.status.enabled) {
      // AI 没配时先说没配（同旧界面），配好以后才轮到「局域网可用 AI 助手」开关关着那一支
      muted = true;
      const canManage = Boolean(state.status.canManage ?? state.status.local);
      if (canManage) {
        t1 = "还没有配置 AI 服务商";
        t2 = state.status.missing ? `还差一步：${state.status.missing}` : "配置服务商和模型后即可用 AI 帮你排查报错和改配置";
        // 直接在这里连接，连好以后马上能用，不跳到设置页
        actBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-pri",
          text: "连接服务商",
          onclick: () => ctx.models.openConnect(),
        });
      } else {
        t1 = "主机尚未配置 AI 服务商";
        t2 = localOnly("请在运行 MineDeck 的电脑上前往「设置 → AI」完成配置");
      }
      if (state.sessions.length) {
        sec = h("button", {
          type: "button",
          class: "k-link",
          text: `查看或清空历史对话（${state.sessions.length}）`,
          onclick: () => { state.view = "list"; renderBody(); },
        });
      }
    } else if (!state.status.local && !state.status.lan) {
      ic = "lock";
      muted = true;
      const canManage = Boolean(state.status.canManage ?? state.status.local);
      if (canManage) {
        // 直接写设置页上那个开关的名字，照着能找到
        t1 = "已关闭「局域网可用 AI 助手」";
        t2 = "已在「设置 → AI → 用量与权限」里关闭了「局域网可用 AI 助手」，打开后即可使用";
        actBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-pri",
          text: "前往设置 AI",
          onclick: () => { act.close(); router.go("/settings/ai/usage"); },
        });
      } else {
        t1 = "局域网 AI 助手未开启";
        t2 = "主机在「设置 → AI」里关闭了局域网设备使用 AI 助手";
      }
    }

    mainEl.appendChild(h("div", { class: "as-gt" },
      h("span", { class: "as-gi" + (muted ? " is-muted" : ""), html: icon(ic) }),
      h("div", { class: "as-g1", text: t1 }),
      t2 ? h("div", { class: "as-g2", text: t2 }) : null,
      actBtn,
      sec,
    ));
    syncFoot();
  }

  // ---- 对话态整体渲染 ----
  function renderChatView() {
    if (vsChat) { vsChat.destroy(); vsChat = null; }
    mainEl.replaceChildren();
    ctx.header.render();

    const s = state.cur;
    msgsEl = h("div", { class: "as-msgs" });
    if (!s || !s.items.length) {
      const ideas = h("div", { class: "as-ideas" }, ...IDEAS.map(q => h("button", {
        type: "button",
        class: "k-btn k-btn-chip",
        text: q,
        onclick: () => {
          if (!ctx.dock.el.hidden) return;
          ctx.composer.setDraft(q);
          ctx.composer.doSend();
        },
      })));
      msgsEl.appendChild(h("div", { class: "as-gt" },
        h("span", { class: "as-gi", html: icon("sparkle") }),
        h("div", { class: "as-g1", text: s && s.inst ? `聊聊「${s.inst}」的问题` : "有什么需要帮忙？", "data-tip": AI_GUARANTEE_TIP }),
        h("div", { class: "as-g2", text: "可以粘贴报错截图，或把日志、配置文件直接拖进这里" }),
        ideas,
      ));
    } else {
      for (const it of s.items) msgsEl.appendChild(renderItemNode(it, itemHandlers()));
    }

    msgsEl.addEventListener("scroll", () => {
      stickBottom = msgsEl.scrollHeight - msgsEl.scrollTop - msgsEl.clientHeight < 48;
    }, { passive: true });

    mainEl.appendChild(msgsEl);
    vsChat = attachVScroll(msgsEl);
    ctx.composer.build();
    // 已经在的不重新插：重新插入会让输入框失去焦点
    if (footEl.firstChild !== ctx.composer.el || footEl.lastChild !== ctx.dock.el) footEl.replaceChildren(ctx.composer.el, ctx.dock.el);
    syncFoot();
    ctx.caseEntry.keepLast();
    requestAnimationFrame(() => scrollChatBottom(true));
  }

  function renderListView() {
    if (vsChat) { vsChat.destroy(); vsChat = null; }
    msgsEl = null;
    mainEl.replaceChildren(ctx.list.el);
    footEl.replaceChildren(ctx.dock.el);
    ctx.header.render();
    ctx.list.render();
    syncFoot();
  }

  function renderBody() {
    if (state.view === "list") {
      renderListView();
      return;
    }
    const st = state.status;
    if (state.statusErr || !st || !st.allowed) {
      ctx.header.render();
      renderGate();
      return;
    }
    renderChatView();
  }

  return { renderBody, patchItemDom, removeItemDom, syncFoot, scrollChatBottom, messagesEl: () => msgsEl };
}
