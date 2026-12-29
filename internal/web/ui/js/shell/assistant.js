// AI 助手右侧悬浮抽屉外壳（第二稿：design-system/redesign/assistant2.html）。
// 本文件只管：抽屉的开合与拖宽、会话的 SSE 连接、外部 AI（MCP）事件、各块的装配。
// 视图组装见 assistant/views.js，会话数据与动作见 assistant/session.js，
// 顶栏见 header.js，输入区见 composer.js，确认框见 dock.js，选模型/服务器/思考深度见 models.js，
// 会话记录见 list.js，消息渲染见 render.js。
// 非模态、跨路由常驻（切换页面不关闭、不中断流式输出）；默认宽 440（左边可拖 320-720，记在 localStorage）。

import { streamURL } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h, tr, zoomK } from "../core/dom.js";
import { env } from "../core/env.js";
import { ms, reduced } from "../core/motion.js";
import * as router from "../core/router.js";
import { toast } from "../kit/toast.js";
import { icon } from "../lib/icons.js";
import { styles as caseStyles } from "../parts/case-share.js";
import { createCaseEntry } from "./assistant/case-entry.js";
import { createComposer } from "./assistant/composer.js";
import { createDock } from "./assistant/dock.js";
import { createHeader } from "./assistant/header.js";
import { createList } from "./assistant/list.js";
import { createModels } from "./assistant/models.js";
import { createSession } from "./assistant/session.js";
import { createViews } from "./assistant/views.js";

const WIDTH_KEY = "amh_as_w";
const MIN_W = 320;
const MAX_W = 720;
const DEF_W = 440;

let ctrl = null;

function readWidth() {
  try {
    const v = parseInt(localStorage.getItem(WIDTH_KEY) || "", 10);
    if (v >= MIN_W && v <= MAX_W) return v;
  } catch { /* 忽略存储异常 */ }
  return DEF_W;
}

function saveWidth(w) {
  try { localStorage.setItem(WIDTH_KEY, String(Math.round(w))); } catch { /* 忽略 */ }
}

/** 挂载 AI 助手悬浮抽屉并绑定底部胶囊与 MCP SSE（幂等）。 */
export function mountAssistant(shell) {
  if (ctrl) return ctrl;

  router.loadStyles(["pages/assistant.css", ...caseStyles]).catch(reportError);

  const state = {
    open: false,
    view: "chat", // "chat" | "list"
    status: null, // GET /api/assistant
    statusErr: null,
    settings: null, // GET /api/ai/settings（profiles / presets / active），选模型用
    sessions: [],
    cur: null, // 当前会话 View 对象
    curId: "",
    mcpPending: [],
    mcpKnown: new Set(),
    mcpReady: false,
    pendingFiles: [],
    lastSentFiles: new Map(), // "sessionId:itemId" -> File[]（撤回时「放回输入框」一并恢复）
    editingTitle: false,
    editingListId: "",
    confirmDelId: "",
    dragDepth: 0,
    sending: false,
    width: readWidth(),
  };

  let esSess = null;
  let esSessId = "";
  let esMcp = null;
  let mcpReconnectTimer = 0;
  let closeTimer = 0;

  // ---- DOM 骨架 ----
  const root = h("div", { id: "assistant-root" });
  const resizeHandle = h("div", {
    class: "as-rz",
    role: "separator",
    "aria-orientation": "vertical",
    "aria-label": "拖动调整 AI 助手面板宽度",
    tabindex: "0",
  });
  const mainEl = h("div", { class: "as-mn" });
  const footEl = h("div", { class: "as-ftwrap" });
  const dropEl = h("div", { class: "as-drop", hidden: true },
    h("div", { class: "as-dropb" },
      h("span", { class: "as-gi", html: icon("upload") }),
      h("div", { class: "as-dropt", text: "松开以添加附件" }),
    ),
  );

  const drawer = h("aside", {
    class: "as-dw",
    role: "complementary",
    "aria-label": "AI 助手",
    hidden: true,
  }, resizeHandle, mainEl, footEl, dropEl);
  drawer.style.width = `${state.width}px`;
  root.appendChild(drawer);
  // 抽屉里链到设置页的链接：跳过去的同时收起抽屉，不然会盖住设置页右栏。窄屏抽屉铺满整屏，跳到哪一页都收
  drawer.addEventListener("click", e => {
    const link = e.target instanceof Element && e.target.closest('a[href^="#/"]');
    if (link && (env.isNarrow || link.getAttribute("href").startsWith("#/settings"))) closeAssistant();
  });
  document.body.appendChild(root);

  // ---- 各块装配：块与块之间不互相 import，经 ctx 调用 ----
  const ctx = { state, act: {}, ui: {}, els: { drawer, mainEl, footEl, dropEl } };
  const header = createHeader(ctx);
  const models = createModels(ctx);
  const composer = createComposer(ctx);
  const dock = createDock(ctx);
  const list = createList(ctx);
  const session = createSession(ctx);
  const caseEntry = createCaseEntry(ctx);
  ctx.caseEntry = caseEntry;
  const views = createViews(ctx);
  ctx.header = header;
  ctx.models = models;
  ctx.composer = composer;
  ctx.dock = dock;
  ctx.list = list;
  drawer.insertBefore(header.el, mainEl);

  // 底部胶囊 AI 按钮上的未读待确认小方点
  const dockAiBtn = document.querySelector('[data-dock="ai"]');
  let dockDot = null;
  if (dockAiBtn) {
    dockDot = h("span", { class: "as-dock-dot", hidden: true, "aria-hidden": "true" });
    dockAiBtn.appendChild(dockDot);
  }

  // ---- 同步底部胶囊未读红点与提示 ----
  function syncDockBadge() {
    const mcpN = state.mcpPending.length;
    const sessN = state.sessions.filter(s => s.waiting).length + (state.cur && state.cur.waiting && !state.sessions.some(s => s.id === state.cur.id && s.waiting) ? 1 : 0);
    const total = mcpN + sessN;
    shell.setAIPending(mcpN > 0);
    if (dockDot) dockDot.hidden = state.open || total === 0;
    if (dockAiBtn) {
      const tipEl = dockAiBtn.querySelector(".dock-tip");
      let tip = tr("nav.assistantHover", "AI 助手");
      if (!state.open && mcpN > 0) tip = tr("nav.pendingExternal", "AI 助手（外部 AI 有 {mcpN} 个操作待确认）", { mcpN });
      else if (!state.open && sessN > 0) tip = tr("nav.pendingSession", "AI 助手（有 {sessN} 个操作待确认）", { sessN });
      // 窄屏里 .dock-tip 就是图标下面看得见的字：只写「AI 助手」，待确认的数量留在 aria-label 和小方点上，
      // 免得长字和旁边几颗叠在一起
      if (tipEl) tipEl.textContent = env.isNarrow ? tr("nav.assistantMobile", "AI 助手") : tip;
      dockAiBtn.setAttribute("aria-label", tip);
    }
  }

  // ---- 外部 MCP 待确认：进底部确认框的队列 ----
  function applyMcpPending(items) {
    const arr = Array.isArray(items) ? items : [];
    const newly = [];
    for (const p of arr) {
      if (state.mcpReady && !state.mcpKnown.has(p.id)) newly.push(p);
      state.mcpKnown.add(p.id);
    }
    state.mcpPending = arr;
    state.mcpReady = true;
    ctx.ui.syncFoot();
    syncDockBadge();
    if (!state.open && newly.length) {
      const first = newly[0];
      const msg = newly.length === 1
        ? `外部 AI「${first.actor || "MCP"}」请求确认：${first.title || first.op}`
        : `外部 AI 有 ${newly.length} 个新操作待确认`;
      toast(msg, {
        duration: 3500,
        actions: [{ label: "去查看", close: true, onClick: () => openAssistant() }],
      });
    }
  }

  function connectMcpEvents() {
    if (esMcp || !env.isLocal) return;
    try {
      const es = new EventSource(streamURL("/api/mcp/events"));
      esMcp = es;
      es.onmessage = e => {
        try {
          const d = JSON.parse(e.data);
          if (d && d.type === "pending") applyMcpPending(d.items);
        } catch { /* 忽略畸形事件 */ }
      };
      es.onerror = () => {
        if (esMcp === es) {
          es.close();
          esMcp = null;
          clearTimeout(mcpReconnectTimer);
          mcpReconnectTimer = setTimeout(() => {
            if (env.isLocal) connectMcpEvents();
          }, 5000);
        }
      };
    } catch { /* 非浏览器环境忽略 */ }
  }

  // ---- 会话 SSE 连接 ----
  function disconnectSession() {
    if (esSess) {
      esSess.onmessage = esSess.onerror = null;
      esSess.close();
      esSess = null;
    }
    esSessId = "";
  }

  function connectSession(id) {
    disconnectSession();
    if (!id) return;
    state.curId = id;
    esSessId = id;
    const es = new EventSource(streamURL(`/api/assistant/sessions/${encodeURIComponent(id)}/events`));
    esSess = es;
    es.onmessage = e => {
      if (state.curId !== id) return;
      let d;
      try { d = JSON.parse(e.data); } catch { return; }
      handleSessionEvent(d);
    };
  }

  function handleSessionEvent(d) {
    if (!d || typeof d !== "object") return;
    if (d.type === "session" && d.session) {
      state.cur = d.session;
      if (state.status && typeof d.session.vision === "boolean") state.status.vision = d.session.vision;
      if (state.status && d.session.quota) state.status.quota = d.session.quota;
      if (state.view === "chat") ctx.ui.renderBody();
      syncDockBadge();
      ctx.ui.syncFoot();
      caseEntry.stop(); // 换了会话，或者整份重发（重连）：上一份的那一行不留
      caseEntry.check();
      session.renewStaleEmpty();
      return;
    }
    if (!state.cur) return;
    const s = state.cur;
    if (d.type === "item" && d.item) {
      const idx = s.items.findIndex(x => x.id === d.item.id);
      if (idx >= 0) {
        s.items[idx] = d.item;
      } else {
        s.items.push(d.item);
      }
      if (state.view === "chat") {
        ctx.ui.patchItemDom(d.item);
        // 工具行和会话状态分别推送，确认框收起时发送键与提示应当已经反映当前操作。
        if (d.item.tools?.length) composer.sync();
      }
      ctx.ui.syncFoot();
      return;
    }
    if (d.type === "remove" && d.id) {
      s.items = s.items.filter(x => x.id !== d.id);
      if (state.view === "chat") {
        ctx.ui.removeItemDom(d.id);
        composer.sync();
      }
      ctx.ui.syncFoot();
      return;
    }
    if (d.type === "delta" && d.id) {
      const it = s.items.find(x => x.id === d.id);
      if (it) {
        it._tool = "";
        it._thinking = false;
        it.text = (it.text || "") + (d.text || "");
        if (state.view === "chat") ctx.ui.patchItemDom(it);
      }
      return;
    }
    if (d.type === "thinking" && d.id) {
      const it = s.items.find(x => x.id === d.id);
      if (it) {
        it._thinking = true;
        it.think = (it.think || "") + (d.text || "");
        if (state.view === "chat") ctx.ui.patchItemDom(it);
      }
      return;
    }
    if (d.type === "tool_start" && d.id) {
      const it = s.items.find(x => x.id === d.id);
      if (it) {
        it._tool = d.name || "工具";
        if (state.view === "chat") ctx.ui.patchItemDom(it);
      }
      return;
    }
    if (d.type === "retry") {
      if (state.view === "chat") composer.paintStatusLines(`服务商暂时出错，正在第 ${d.attempt || 1} 次重试…`);
      return;
    }
    if (d.type === "state") {
      s.busy = !!d.busy;
      s.waiting = !!d.waiting;
      s.needReply = !!d.needReply;
      s.stale = d.stale || "";
      s.long = !!d.long;
      s.attach = d.attach || 0;
      s.attachTokens = d.attachTokens || 0;
      s.images = d.images || 0;
      if (d.title) s.title = d.title;
      if (typeof d.vision === "boolean") {
        s.vision = d.vision;
        if (state.status) state.status.vision = d.vision;
      }
      if (d.quota) {
        s.quota = d.quota;
        if (state.status) state.status.quota = d.quota;
      }
      const sum = state.sessions.find(x => x.id === s.id);
      if (sum) {
        sum.title = s.title;
        sum.busy = s.busy;
        sum.waiting = s.waiting;
      }
      // 正在改名（顶栏标题或列表里某一行）时不重画那一块：重画会换掉输入框，敲了一半的字、光标、焦点、输入法组字都没了
      if (state.view === "chat") {
        if (!header.isRenaming()) header.render();
        if (s.items.length) ctx.ui.patchItemDom(s.items[s.items.length - 1]);
        composer.sync();
      } else if (!list.isRenaming()) {
        list.render();
      }
      syncDockBadge();
      ctx.ui.syncFoot();
      if (!s.busy) caseEntry.check();
    }
  }

  // ---- 打开 / 关闭 / 切换 ----
  async function openAssistant({ view = "chat" } = {}) {
    clearTimeout(closeTimer);
    state.view = view;
    if (!state.open) {
      state.open = true;
      drawer.hidden = false;
      drawer.classList.remove("is-leave");
      if (!reduced()) drawer.classList.add("is-enter");
      shell.setAIActive(true);
      dock.startTimer();
    }
    syncDockBadge();
    await session.loadStatusAndSessions({ autoOpenSession: true });
    caseEntry.check();
    if (state.open && state.view === "chat") {
      requestAnimationFrame(() => composer.focus());
    }
  }

  function closeAssistant() {
    if (!state.open) return;
    state.open = false;
    state.editingTitle = false;
    state.editingListId = "";
    state.confirmDelId = "";
    dock.stopTimer();
    caseEntry.stop();
    models.closePop();
    shell.setAIActive(false);
    syncDockBadge();
    if (reduced()) {
      drawer.hidden = true;
      drawer.classList.remove("is-enter", "is-leave");
    } else {
      drawer.classList.remove("is-enter");
      drawer.classList.add("is-leave");
      closeTimer = setTimeout(() => {
        if (!state.open) {
          drawer.hidden = true;
          drawer.classList.remove("is-leave");
        }
      }, ms("--dur-page-out") || 140);
    }
  }

  function toggleAssistant() {
    if (state.open) closeAssistant();
    else openAssistant();
  }

  // ---- 面板拖放附件 ----
  const isFileDrag = e => {
    const types = e.dataTransfer && e.dataTransfer.types ? [...e.dataTransfer.types] : [];
    return types.includes("Files");
  };
  drawer.addEventListener("dragenter", e => {
    if (!isFileDrag(e) || state.view !== "chat" || !state.status || !state.status.allowed) return;
    e.preventDefault();
    state.dragDepth++;
    dropEl.hidden = false;
  });
  drawer.addEventListener("dragover", e => {
    if (!isFileDrag(e) || state.view !== "chat" || !state.status || !state.status.allowed) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "copy";
  });
  drawer.addEventListener("dragleave", e => {
    if (!isFileDrag(e)) return;
    state.dragDepth = Math.max(0, state.dragDepth - 1);
    if (state.dragDepth === 0) dropEl.hidden = true;
  });
  drawer.addEventListener("drop", e => {
    if (!isFileDrag(e)) return;
    e.preventDefault();
    state.dragDepth = 0;
    dropEl.hidden = true;
    if (state.view === "chat" && state.status && state.status.allowed && e.dataTransfer && e.dataTransfer.files) {
      composer.addFiles(e.dataTransfer.files);
    }
  });

  // ---- 左边拖宽（320-720 像素，适配 zoomK）----
  resizeHandle.addEventListener("pointerdown", e => {
    if (e.button !== 0) return;
    e.preventDefault();
    try { resizeHandle.setPointerCapture(e.pointerId); } catch { /* 忽略 */ }
    resizeHandle.classList.add("is-drag");
    const x0 = e.clientX;
    const w0 = state.width;
    const k = zoomK();
    const move = ev => {
      const dx = (x0 - ev.clientX) / k;
      state.width = Math.max(MIN_W, Math.min(MAX_W, Math.round(w0 + dx)));
      drawer.style.width = `${state.width}px`;
    };
    const up = () => {
      resizeHandle.classList.remove("is-drag");
      resizeHandle.removeEventListener("pointermove", move);
      resizeHandle.removeEventListener("pointerup", up);
      resizeHandle.removeEventListener("pointercancel", up);
      saveWidth(state.width);
    };
    resizeHandle.addEventListener("pointermove", move);
    resizeHandle.addEventListener("pointerup", up);
    resizeHandle.addEventListener("pointercancel", up);
  });
  resizeHandle.addEventListener("keydown", e => {
    if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
    e.preventDefault();
    const step = e.key === "ArrowLeft" ? 24 : -24;
    state.width = Math.max(MIN_W, Math.min(MAX_W, state.width + step));
    drawer.style.width = `${state.width}px`;
    saveWidth(state.width);
  });

  // ---- 全局 Esc 收起抽屉（位于菜单和弹窗之下）----
  document.addEventListener("keydown", e => {
    if (!state.open || e.key !== "Escape" || e.defaultPrevented) return;
    if (e.isComposing || e.keyCode === 229) return;
    if (document.querySelector("#menus .k-menu:not(.is-leave), #menus .as-pop, #dialogs .k-mask:not(.is-leave)")) return;
    e.preventDefault();
    closeAssistant();
  });

  // ---- ctx 装配：各块经这里调用外壳与彼此的动作 ----
  // 连着的是不是当前这个会话，且连接还没永久断开（readyState === 2 时下次打开抽屉要能重连）
  ctx.isConnected = () => !!esSess && esSess.readyState !== 2 && esSessId === state.curId;
  ctx.connectSession = connectSession;
  ctx.disconnectSession = disconnectSession;
  ctx.ui = {
    renderBody: views.renderBody,
    patchItemDom: views.patchItemDom,
    removeItemDom: views.removeItemDom,
    syncFoot: views.syncFoot,
    scrollBottom: views.scrollChatBottom,
    messagesEl: views.messagesEl,
    renderHeader: () => header.render(),
    syncDockBadge,
  };
  // 注意必须原地合并、不能整块替换：各块创建时解构了 ctx.act 的引用
  Object.assign(ctx.act, session, {
    close: closeAssistant,
    openAssistant,
    renderBody: views.renderBody,
    renderHeader: () => header.render(),
    syncFoot: views.syncFoot,
    scrollBottom: views.scrollChatBottom,
    syncDockBadge,
  });

  // ---- 绑定外壳与启动后台 MCP 监听 ----
  shell.onAI(toggleAssistant);
  shell.openAssistant = openAssistant;
  shell.closeAssistant = closeAssistant;
  shell.analyze = session.analyze;

  appInfo.subscribe(() => {
    if (env.isLocal) connectMcpEvents();
    if (state.open && state.cur) session.refreshCurState();
  });
  if (env.isLocal) connectMcpEvents();

  ctrl = {
    open: openAssistant,
    close: closeAssistant,
    toggle: toggleAssistant,
    analyze: session.analyze,
    refresh: () => session.loadStatusAndSessions({ autoOpenSession: false }),
  };
  return ctrl;
}

export function openAssistant(opts) { return ctrl ? ctrl.open(opts) : Promise.resolve(); }
export function closeAssistant() { if (ctrl) ctrl.close(); }
export function toggleAssistant() { if (ctrl) ctrl.toggle(); }
export function analyze(instName) { return ctrl ? ctrl.analyze(instName) : Promise.resolve(false); }
