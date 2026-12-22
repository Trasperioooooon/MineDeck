// AI 助手右侧悬浮抽屉外壳（阶段 6：B6-01、B6-02、B6-03、B6-06 + MCP 外部 AI 待确认条 + 让 AI 分析入口）。
// 非模态、跨路由常驻（切换页面不关闭、不中断流式输出）；默认宽 440（左边可拖 320-720，记在 localStorage）。
// 仅保留抽屉形态；AI 能力与隐私保证留在悬停提示里，不常驻展开（作者 11-30 定）。

import { api, streamURL } from "../core/api.js";
import { appInfo, servers } from "../core/data.js";
import { h, zoomK } from "../core/dom.js";
import { env, localOnly } from "../core/env.js";
import { ms, reduced } from "../core/motion.js";
import * as router from "../core/router.js";
import { confirm } from "../kit/confirm.js";
import { setHold } from "../kit/hold.js";
import { openMenu } from "../kit/menu.js";
import { attachVScroll } from "../kit/scroll.js";
import { toast, toastErr } from "../kit/toast.js";
import { icon } from "../lib/icons.js";
import {
  estimateSendTokens,
  MAX_FILES,
  prepareAttachment,
} from "./assistant/attachments.js";
import {
  fmtExpires,
  fmtTokens,
  openPreviewModal,
  openSentModal,
  renderFileCard,
  renderNoticeItem,
  renderProposalCard,
  renderUserItem,
  syncAsstItem,
} from "./assistant/render.js";

const WIDTH_KEY = "amh_as_w";
const MIN_W = 320;
const MAX_W = 720;
const DEF_W = 440;

const AI_GUARANTEE_TIP = "待装项目的增减直接暂存并记录。清空清单、安装和其他写操作须由你确认，危险操作还需额外确认。\n发给 AI 前会自动替换路径用户名、局域网 IP、密钥与密码。";

const PRESET_LABEL = {
  claude: "Claude",
  anthropic: "Claude",
  openai: "OpenAI",
  deepseek: "DeepSeek",
  qwen: "通义千问",
  kimi: "Kimi",
  zhipu: "智谱",
  mimo: "小米 MiMo",
  ollama: "Ollama",
  custom: "自定义",
};

const IDEAS = [
  "看看服务器现在的状态和配置",
  "为什么朋友连不上这台服务器？",
  "帮我检查最近的报错日志",
];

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

function relTime(iso) {
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return "";
  const sec = Math.max(0, Math.floor((Date.now() - t) / 1000));
  if (sec < 60) return "刚刚";
  if (sec < 3600) return `${Math.floor(sec / 60)} 分钟前`;
  if (sec < 86400) return `${Math.floor(sec / 3600)} 小时前`;
  const d = new Date(t);
  return `${d.getMonth() + 1}/${d.getDate()}`;
}

/** 挂载 AI 助手悬浮抽屉并绑定底部胶囊与 MCP SSE（幂等）。 */
export function mountAssistant(shell) {
  if (ctrl) return ctrl;

  router.loadStyles(["pages/assistant.css"]).catch(reportError);

  const state = {
    open: false,
    view: "chat", // "chat" | "list"
    status: null, // GET /api/assistant
    statusErr: null,
    sessions: [],
    cur: null, // 当前会话 View 对象
    curId: "",
    mcpPending: [],
    mcpKnown: new Set(),
    mcpReady: false,
    pendingFiles: [],
    lastSentFiles: new Map(), // itemId -> File[]（撤回时「放回输入框」一并恢复）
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
  let expTimer = 0;
  let vsChat = null;
  let vsList = null;
  let vsMcp = null;
  let closeTimer = 0;
  let stickBottom = true;

  // ---- DOM 骨架 ----
  const root = h("div", { id: "assistant-root" });
  const resizeHandle = h("div", {
    class: "as-rz",
    role: "separator",
    "aria-orientation": "vertical",
    "aria-label": "拖动调整 AI 助手面板宽度",
    tabindex: "0",
  });
  const headEl = h("header", { class: "as-hd" });
  const extEl = h("section", { class: "as-ext", "aria-label": "外部 AI 待确认操作", hidden: true });
  const mainEl = h("div", { class: "as-mn" });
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
  }, resizeHandle, headEl, extEl, mainEl);
  drawer.style.width = `${state.width}px`;
  root.appendChild(drawer);
  // 抽屉里链到设置页的链接：跳过去的同时收起抽屉，不然会盖住设置页右栏。窄屏抽屉铺满整屏，跳到哪一页都收
  drawer.addEventListener("click", e => {
    const link = e.target instanceof Element && e.target.closest('a[href^="#/"]');
    if (link && (env.isNarrow || link.getAttribute("href").startsWith("#/settings"))) closeAssistant();
  });
  document.body.appendChild(root);

  // 底部胶囊 AI 按钮上的未读待确认小方点
  const dockAiBtn = document.querySelector('[data-dock="ai"]');
  let dockDot = null;
  if (dockAiBtn) {
    dockDot = h("span", { class: "as-dock-dot", hidden: true, "aria-hidden": "true" });
    dockAiBtn.appendChild(dockDot);
  }

  // 隐藏文件选择器
  const imgPicker = h("input", {
    type: "file",
    accept: ".png,.jpg,.jpeg,.webp,.gif,image/png,image/jpeg,image/webp,image/gif",
    multiple: true,
    hidden: true,
  });
  const filePicker = h("input", {
    type: "file",
    accept: ".txt,.log,.gz,.json,.json5,.toml,.yml,.yaml,.properties,.cfg,.conf,.ini,.md,.csv,.xml",
    multiple: true,
    hidden: true,
  });
  root.append(imgPicker, filePicker);

  // ---- 同步底部胶囊未读红点与提示 ----
  function syncDockBadge() {
    const mcpN = state.mcpPending.length;
    const sessN = state.sessions.filter(s => s.waiting).length + (state.cur && state.cur.waiting && !state.sessions.some(s => s.id === state.cur.id && s.waiting) ? 1 : 0);
    const total = mcpN + sessN;
    if (dockDot) dockDot.hidden = state.open || total === 0;
    if (dockAiBtn) {
      const tipEl = dockAiBtn.querySelector(".dock-tip");
      let tip = "AI 助手";
      if (!state.open && mcpN > 0) tip = `AI 助手（外部 AI 有 ${mcpN} 个操作待确认）`;
      else if (!state.open && sessN > 0) tip = `AI 助手（有 ${sessN} 个操作待确认）`;
      if (tipEl) tipEl.textContent = tip;
      dockAiBtn.setAttribute("aria-label", tip);
    }
  }

  // ---- 外部 MCP 待确认栏 ----
  function renderMcpBar() {
    if (vsMcp) { vsMcp.destroy(); vsMcp = null; }
    if (!env.isLocal || !state.mcpPending.length) {
      extEl.hidden = true;
      extEl.replaceChildren();
      syncDockBadge();
      return;
    }
    extEl.hidden = false;
    const hdr = h("div", { class: "as-exh" },
      h("span", { html: icon("plug") }).firstElementChild,
      h("span", { text: "外部 AI 请求确认" }),
      h("span", { class: "as-cnt", text: String(state.mcpPending.length) }),
    );
    const list = h("div", { class: "as-xl" });
    for (const p of state.mcpPending) {
      const item = h("div", { class: "as-xi" },
        h("div", { class: "as-from" },
          h("span", { html: icon("plug") }).firstElementChild,
          h("span", { text: p.actor || "外部 AI" }),
        ),
        renderProposalCard(p, "pending", {
          onConfirm: confirmProposal,
          onReject: rejectProposal,
        }),
      );
      list.appendChild(item);
    }
    extEl.replaceChildren(hdr, list);
    vsMcp = attachVScroll(list);
    syncDockBadge();
  }

  function applyMcpPending(items) {
    const arr = Array.isArray(items) ? items : [];
    const newly = [];
    for (const p of arr) {
      if (state.mcpReady && !state.mcpKnown.has(p.id)) newly.push(p);
      state.mcpKnown.add(p.id);
    }
    state.mcpPending = arr;
    state.mcpReady = true;
    renderMcpBar();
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

  // ---- 提案确认 / 拒绝 ----
  async function confirmProposal(pid, { ack, consent }) {
    try {
      await api.post(`/api/ops/proposals/${encodeURIComponent(pid)}/confirm`, { ack: !!ack, consent: !!consent });
    } catch (e) {
      toastErr("确认执行失败", e);
    }
  }

  async function rejectProposal(pid, reason) {
    try {
      await api.post(`/api/ops/proposals/${encodeURIComponent(pid)}/reject`, { reason: reason || "" });
    } catch (e) {
      toastErr("拒绝操作失败", e);
    }
  }

  async function decideGuide(sessionId, id, decision) {
    if (state.curId !== sessionId) return;
    try {
      await api.post(`/api/assistant/sessions/${encodeURIComponent(sessionId)}/guide`, { id, decision });
    } catch (e) {
      toastErr("提交手动操作结果失败", e);
    }
  }

  async function decideFileRead(readId, decision) {
    if (!state.curId) return false;
    if (decision === "always") {
      const ans = await confirm({
        title: "总是允许 AI 读取本机文件？",
        body: "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外）。可在「设置 → AI」改回「每次询问」。",
        danger: true,
        okText: "总是允许读取",
        cancelText: "取消",
      });
      if (ans !== "ok") return false;
    }
    try {
      await api.post(`/api/assistant/sessions/${encodeURIComponent(state.curId)}/fileread`, {
        id: readId,
        decision,
      });
      return true;
    } catch (e) {
      toastErr("处理读取请求失败", e);
      return false;
    }
  }

  // ---- 倒计时刷新 ----
  function startExpTimer() {
    clearInterval(expTimer);
    expTimer = setInterval(() => {
      if (!state.open) return;
      drawer.querySelectorAll("[data-exp]").forEach(el => {
        const f = fmtExpires(el.dataset.exp);
        el.textContent = f.text;
        el.classList.toggle("is-soon", f.soon);
      });
    }, 1000);
  }

  // ---- 会话 SSE 流 ----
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
      if (state.view === "chat") renderDrawerBody();
      syncDockBadge();
      return;
    }
    if (!state.cur) return;
    const s = state.cur;
    if (d.type === "item" && d.item) {
      const idx = s.items.findIndex(x => x.id === d.item.id);
      if (idx >= 0) {
        // 保留流式临时标志
        s.items[idx] = d.item;
      } else {
        s.items.push(d.item);
      }
      if (state.view === "chat") patchItemDom(d.item);
      return;
    }
    if (d.type === "remove" && d.id) {
      s.items = s.items.filter(x => x.id !== d.id);
      if (state.view === "chat") {
        const node = mainEl.querySelector(`.as-msgs > [data-item="${CSS.escape(d.id)}"]`);
        if (node) node.remove();
      }
      return;
    }
    if (d.type === "delta" && d.id) {
      const it = s.items.find(x => x.id === d.id);
      if (it) {
        it._tool = "";
        it._thinking = false;
        it.text = (it.text || "") + (d.text || "");
        if (state.view === "chat") patchItemDom(it);
      }
      return;
    }
    if (d.type === "thinking" && d.id) {
      const it = s.items.find(x => x.id === d.id);
      if (it) {
        it._thinking = true;
        it.think = (it.think || "") + (d.text || "");
        if (state.view === "chat") patchItemDom(it);
      }
      return;
    }
    if (d.type === "tool_start" && d.id) {
      const it = s.items.find(x => x.id === d.id);
      if (it) {
        it._tool = d.name || "工具";
        if (state.view === "chat") patchItemDom(it);
      }
      return;
    }
    if (d.type === "retry") {
      if (state.view === "chat") paintStatusLines(`服务商暂时出错，正在第 ${d.attempt || 1} 次重试…`);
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
      // 正在改名（顶栏标题或列表里某一行）时不重画那一块：重画会换掉输入框，敲了一半的字、光标、焦点、输入法组字都没了，
      // 旧输入框被拿掉时还会失焦、把敲了一半的名字存上。改完 finish 会重画一次，这期间漏掉的更新那时补上
      if (state.view === "chat") {
        if (!renamingTitle()) renderHeader();
        if (s.items.length) patchItemDom(s.items[s.items.length - 1]);
        syncCompose();
      } else if (!renamingRow()) {
        renderListView();
      }
      syncDockBadge();
    }
  }

  function renamingTitle() {
    return state.editingTitle && !!headEl.querySelector(".as-tt.is-editing input");
  }

  function renamingRow() {
    return !!state.editingListId && !!mainEl.querySelector(".as-sr.is-editing input");
  }

  // ---- 数据加载 ----
  // preset 是会话开的时候那家服务商（同后端的会话视图），不拿全局的盖
  function applyStatusToCur(st) {
    if (typeof st.vision === "boolean") state.cur.vision = st.vision;
    if (st.quota) state.cur.quota = st.quota;
    if (st.model) state.cur.model = st.model;
  }

  // 改 AI 设置（换模型、服务商，换成不支持图片的模型而对话里有图）不会给已开着的会话推 state：照会话列表里的 stale 补上
  function syncCurStale() {
    if (!state.cur) return;
    const sum = state.sessions.find(x => x.id === state.cur.id);
    if (sum) state.cur.stale = sum.stale || "";
  }

  // 「设置 → AI」存完会刷新程序信息：抽屉开着时借这个时机补一次会话能不能接着用、支不支持图片、额度。
  // 只换受影响的几块，不整块重画（正在改名的顶栏、列表行不动）
  async function refreshCurState() {
    try {
      const st = await api.get("/api/assistant");
      state.status = st;
      if (st.local || st.lan) state.sessions = await api.get("/api/assistant/sessions") || [];
      if (!state.cur) return;
      applyStatusToCur(st);
      syncCurStale();
      if (!state.open) return;
      if (state.view === "chat") {
        if (!renamingTitle()) renderHeader();
        syncCompose();
      } else if (!renamingRow()) {
        renderListView();
      }
    } catch { /* 拿不到就等下次打开抽屉时再补 */ }
  }

  async function loadStatusAndSessions({ autoOpenSession = true } = {}) {
    state.statusErr = null;
    try {
      const st = await api.get("/api/assistant");
      state.status = st;
      if (state.cur) applyStatusToCur(st);
      if (st.local || st.lan) {
        try {
          state.sessions = await api.get("/api/assistant/sessions") || [];
        } catch { state.sessions = []; }
      } else {
        state.sessions = [];
      }
      syncCurStale();
      if (autoOpenSession && st.allowed) {
        if (state.curId && state.sessions.some(x => x.id === state.curId)) {
          if (!esSess || esSessId !== state.curId) connectSession(state.curId);
        } else if (state.sessions.length) {
          connectSession(state.sessions[0].id);
        } else {
          const created = await api.post("/api/assistant/sessions", { inst: "" });
          state.cur = created;
          state.curId = created.id;
          state.sessions = [{ id: created.id, title: created.title, inst: created.inst, updated: created.updated, origin: created.origin, actor: created.actor }];
          connectSession(created.id);
        }
      }
    } catch (e) {
      state.statusErr = e;
    }
    if (state.open) renderDrawerBody();
    syncDockBadge();
  }

  async function createNewSession(inst = "") {
    try {
      const created = await api.post("/api/assistant/sessions", { inst });
      state.cur = created;
      state.curId = created.id;
      state.view = "chat";
      state.pendingFiles = [];
      state.sessions = [
        { id: created.id, title: created.title, inst: created.inst, updated: created.updated, origin: created.origin, actor: created.actor },
        ...state.sessions.filter(x => x.id !== created.id),
      ];
      connectSession(created.id);
      renderDrawerBody();
      syncDockBadge();
      requestAnimationFrame(() => mainEl.querySelector(".as-ta")?.focus({ preventScroll: true }));
    } catch (e) {
      toastErr("新建会话失败", e);
    }
  }

  async function openNewSessionMenu(anchor) {
    let list = [];
    try { list = (await servers.load()) || []; } catch { list = []; }
    if (!list.length) {
      await createNewSession("");
      return;
    }
    const items = [
      { label: "通用问答", sub: "不关联服务器", icon: "sparkle", onSelect: () => createNewSession("") },
      { sep: true },
      { header: "关联服务器" },
      ...list.map(i => ({
        label: i.name,
        sub: `${i.core || ""} ${i.mc || ""}`.trim(),
        icon: "server",
        onSelect: () => createNewSession(i.name),
      })),
    ];
    openMenu(anchor, items, { align: "right", minWidth: 220 });
  }

  async function renameSession(id, newTitle) {
    const clean = String(newTitle || "").trim().replace(/\s+/g, " ");
    if (!clean) return false;
    try {
      const updated = await api.put(`/api/assistant/sessions/${encodeURIComponent(id)}`, { title: clean });
      if (state.cur && state.cur.id === id) state.cur.title = updated.title || clean;
      const sum = state.sessions.find(x => x.id === id);
      if (sum) sum.title = updated.title || clean;
      return true;
    } catch (e) {
      toastErr("改名失败", e);
      return false;
    }
  }

  async function deleteSession(id) {
    try {
      await api.del(`/api/assistant/sessions/${encodeURIComponent(id)}`);
      state.sessions = state.sessions.filter(x => x.id !== id);
      if (state.curId === id) {
        disconnectSession();
        state.cur = null;
        state.curId = "";
        if (state.sessions.length) connectSession(state.sessions[0].id);
      }
      syncDockBadge();
      return true;
    } catch (e) {
      toastErr("删除会话失败", e);
      return false;
    }
  }

  async function clearAllSessions() {
    const ans = await confirm({
      title: "清空全部对话？",
      body: "将删除所有历史会话记录，正在回复中的对话会停止，待确认的操作也会一并作废。",
      danger: true,
      okText: "清空全部",
    });
    if (ans !== "ok") return;
    try {
      const rows = [...mainEl.querySelectorAll(".as-sr")];
      if (!reduced() && rows.length) {
        rows.forEach((r, i) => setTimeout(() => r.classList.add("is-out"), i * 22));
        await new Promise(r => setTimeout(r, Math.min(260, rows.length * 22 + 120)));
      }
      await api.del("/api/assistant/sessions");
      disconnectSession();
      state.sessions = [];
      state.cur = null;
      state.curId = "";
      renderDrawerBody();
      syncDockBadge();
    } catch (e) {
      toastErr("清空失败", e);
    }
  }

  async function openSentPreview(itemId, toolId) {
    if (!state.curId) return;
    try {
      const q = new URLSearchParams({ item: itemId });
      if (toolId) q.set("tool", toolId);
      const res = await api.get(`/api/assistant/sessions/${encodeURIComponent(state.curId)}/sent?${q}`);
      await openSentModal({
        title: toolId ? "工具返回给 AI 的内容" : "实际发送给 AI 的内容",
        text: (res && res.text) || "",
      });
    } catch (e) {
      toastErr("读取发送内容失败", e);
    }
  }

  function reuseWithdrawn(it) {
    const ta = mainEl.querySelector(".as-ta");
    if (ta && it.text) {
      ta.value = it.text;
      autoGrowTa(ta);
      ta.focus({ preventScroll: true });
    }
    const saved = state.lastSentFiles.get(it.id);
    if (saved && saved.length) {
      addFiles(saved);
    }
    syncCompose();
  }

  // ---- 顶栏渲染（含标题就地改名 B6-06） ----
  function renderHeader() {
    headEl.replaceChildren();
    const st = state.status;
    const isGate = !!state.statusErr || !st || (!st.allowed && state.view !== "list");

    const closeBtn = h("button", {
      type: "button",
      class: "as-rb",
      "aria-label": "关闭 AI 助手",
      "data-tip": "关闭（Esc）",
      html: icon("x"),
      onclick: () => closeAssistant(),
    });

    if (state.view === "list") {
      const backBtn = h("button", {
        type: "button",
        class: "as-rb",
        "aria-label": "返回对话",
        "data-tip": "返回对话",
        html: icon("arrowLeft"),
        onclick: () => { state.view = "chat"; state.editingListId = ""; state.confirmDelId = ""; renderDrawerBody(); },
      });
      const titleBox = h("div", { class: "as-tt" },
        h("div", { class: "as-tn", text: "历史对话" }),
        h("div", { class: "as-ts", text: `${state.sessions.length} / 20` }),
      );
      const newBtn = st && st.allowed
        ? h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            onclick: e => openNewSessionMenu(e.currentTarget),
          }, h("span", { class: "k-btn-lbl", html: icon("plus") }, "新对话"))
        : null;
      // 用不了助手时没有「新对话」键（newBtn 为 null）：append 会把 null 当成文字写出来，先去掉空位
      headEl.append(...[backBtn, titleBox, newBtn, closeBtn].filter(Boolean));
      return;
    }

    if (isGate) {
      const titleBox = h("div", { class: "as-tt", "data-tip": AI_GUARANTEE_TIP },
        h("div", { class: "as-tn", text: "AI 助手" }),
      );
      const listBtn = state.sessions.length
        ? h("button", {
            type: "button",
            class: "as-rb",
            "aria-label": "历史对话",
            "data-tip": "历史对话",
            html: icon("list"),
            onclick: () => { state.view = "list"; renderDrawerBody(); },
          })
        : null;
      headEl.append(...[titleBox, listBtn, closeBtn].filter(Boolean)); // 没有历史会话时 listBtn 为 null，同上
      return;
    }

    // 对话态顶栏：历史列表键 + 可点击改名的标题 + 新对话键 + 关闭键
    const listBtn = h("button", {
      type: "button",
      class: "as-rb",
      "aria-label": "历史对话",
      "data-tip": "历史对话",
      html: icon("list"),
      onclick: () => { state.view = "list"; state.editingTitle = false; renderDrawerBody(); },
    });

    const cur = state.cur;
    const titleBox = h("div", {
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
          await renameSession(cur.id, val);
        }
        renderHeader();
      };
      input.addEventListener("keydown", e => {
        if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：回车是选字、Esc 是取消候选字，都不是提交或取消改名
        if (e.key === "Enter") { e.preventDefault(); finish(true); }
        else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(false); }
      });
      input.addEventListener("blur", () => finish(true));
      titleBox.appendChild(input);
      requestAnimationFrame(() => { input.focus({ preventScroll: true }); input.select(); });
    } else {
      const subParts = [];
      if (cur && cur.inst) subParts.push(cur.inst);
      if (st && st.model) subParts.push(st.model);
      titleBox.append(
        h("div", { class: "as-tn", text: (cur && cur.title) || "AI 助手" }),
        h("div", { class: "as-ts", text: subParts.join(" · ") }),
      );
      if (cur) {
        titleBox.addEventListener("click", () => {
          state.editingTitle = true;
          renderHeader();
        });
      }
    }

    const newBtn = h("button", {
      type: "button",
      class: "as-rb",
      "aria-label": "新建对话",
      "data-tip": "新建对话",
      html: icon("plus"),
      onclick: e => openNewSessionMenu(e.currentTarget),
    });

    headEl.append(listBtn, titleBox, newBtn, closeBtn);
  }

  // ---- 门页渲染 ----
  function renderGate() {
    if (vsChat) { vsChat.destroy(); vsChat = null; }
    if (vsList) { vsList.destroy(); vsList = null; }
    mainEl.replaceChildren();

    let ic = "sparkle";
    let muted = false;
    let t1 = "";
    let t2 = "";
    let act = null;
    let sec = null;

    if (state.statusErr) {
      ic = "warn";
      muted = true;
      t1 = "连不上 AI 助手";
      t2 = "请稍后重试，或检查 MineDeck 服务状态";
      act = h("button", {
        type: "button",
        class: "k-btn k-btn-pri",
        text: "重试",
        onclick: () => loadStatusAndSessions(),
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
        act = h("button", {
          type: "button",
          class: "k-btn k-btn-pri",
          text: "前往设置 AI",
          onclick: () => { closeAssistant(); router.go("/settings/ai"); },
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
          onclick: () => { state.view = "list"; renderDrawerBody(); },
        });
      }
    } else if (!state.status.local && !state.status.lan) {
      ic = "lock";
      muted = true;
      const canManage = Boolean(state.status.canManage ?? state.status.local);
      if (canManage) {
        // 直接写设置页上那个开关的名字，照着能找到
        t1 = "已关闭「局域网可用 AI 助手」";
        t2 = "已在「设置 → AI」里关闭了「局域网可用 AI 助手」，打开后即可使用";
        act = h("button", {
          type: "button",
          class: "k-btn k-btn-pri",
          text: "前往设置 AI",
          onclick: () => { closeAssistant(); router.go("/settings/ai"); },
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
      act,
      sec,
    ));
  }

  // ---- 历史对话列表渲染 ----
  function renderListView() {
    if (vsChat) { vsChat.destroy(); vsChat = null; }
    if (vsList) { vsList.destroy(); vsList = null; }
    mainEl.replaceChildren();
    renderHeader();

    if (!state.sessions.length) {
      mainEl.appendChild(h("div", { class: "as-gt" },
        h("span", { class: "as-gi is-muted", html: icon("list") }),
        h("div", { class: "as-g1", text: "还没有历史对话" }),
        state.status && state.status.allowed
          ? h("button", { type: "button", class: "k-btn k-btn-pri", text: "开始新对话", onclick: () => createNewSession("") })
          : null,
      ));
      return;
    }

    const list = h("div", { class: "as-ss", role: "list" });
    for (const s of state.sessions) {
      const isCur = s.id === state.curId;
      const isEdit = state.editingListId === s.id;
      const isDel = state.confirmDelId === s.id;
      const row = h("div", {
        class: "as-sr" + (isCur ? " is-cur" : "") + (isEdit ? " is-editing" : ""),
        role: "listitem",
        "data-sid": s.id,
      });

      if (isEdit) {
        const input = h("input", {
          type: "text",
          value: s.title || "",
          maxlength: "60",
          "aria-label": "修改会话名称",
        });
        let done = false;
        const finish = async save => {
          if (done) return;
          done = true;
          const val = input.value.trim();
          state.editingListId = "";
          if (save && val && val !== s.title) await renameSession(s.id, val);
          // 改名请求在路上时用户可能已经点回了对话、或者点开了别的会话：按眼下的视图重画，别把对话界面换成列表
          if (state.view === "list") renderListView();
          else renderHeader();
        };
        input.addEventListener("keydown", e => {
          if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：回车、Esc 都留给输入法
          if (e.key === "Enter") { e.preventDefault(); finish(true); }
          else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); finish(false); }
        });
        input.addEventListener("blur", () => finish(true));
        row.appendChild(input);
        requestAnimationFrame(() => { input.focus({ preventScroll: true }); input.select(); });
      } else {
        const meta = [];
        if (s.inst) meta.push(s.inst);
        if (s.updated) meta.push(relTime(s.updated));
        const info = h("div", { class: "as-srx" },
          h("div", { class: "as-srt", text: s.title || "新会话" }),
          h("div", { class: "as-srm" },
            h("span", { text: meta.join(" · ") || "通用问答" }),
            s.waiting ? h("span", { class: "as-tag", text: "待确认" }) : null,
            s.busy ? h("span", { class: "as-tag is-neu", text: "回复中" }) : null,
          ),
        );
        row.appendChild(info);

        if (isDel) {
          row.appendChild(h("div", { class: "as-sr-del" },
            h("button", {
              type: "button",
              class: "k-btn k-btn-sm",
              text: "取消",
              onclick: e => { e.stopPropagation(); state.confirmDelId = ""; renderListView(); },
            }),
            h("button", {
              type: "button",
              class: "k-btn k-btn-sm k-btn-dgr",
              text: "删除",
              onclick: async e => {
                e.stopPropagation();
                state.confirmDelId = "";
                await deleteSession(s.id);
                renderListView();
              },
            }),
          ));
        } else {
          const moreBtn = h("button", {
            type: "button",
            class: "k-btn-ico as-sr-more",
            "aria-label": `更多操作：${s.title}`,
            "data-tip": "更多",
            html: icon("more"),
            onclick: e => {
              e.stopPropagation();
              openMenu(moreBtn, [
                { label: "改名", icon: "pencil", onSelect: () => { state.editingListId = s.id; state.confirmDelId = ""; renderListView(); } },
                { label: "删除会话", icon: "trash", danger: true, onSelect: () => { state.confirmDelId = s.id; state.editingListId = ""; renderListView(); } },
              ], { align: "right" });
            },
          });
          row.appendChild(moreBtn);
          row.addEventListener("click", () => {
            state.view = "chat";
            state.pendingFiles = [];
            state.confirmDelId = "";
            state.editingListId = "";
            if (state.curId !== s.id || !esSess) connectSession(s.id);
            else renderDrawerBody();
          });
        }
      }
      list.appendChild(row);
    }

    const foot = h("div", { class: "as-lf" },
      h("span", { class: "as-sp" }),
      h("button", {
        type: "button",
        class: "k-btn k-btn-sm k-btn-ghost k-btn-dgr-txt",
        text: "清空全部",
        onclick: () => clearAllSessions(),
      }),
    );

    mainEl.append(list, foot);
    vsList = attachVScroll(list);
  }

  // ---- 对话区元素引用（局部更新不重画整个面板） ----
  let msgsEl = null;
  let statusLinesEl = null;
  let attachChipWrap = null;
  let filesRowEl = null;
  let taEl = null;
  let clipBtn = null;
  let sendBtn = null;
  let metaEl = null;

  function autoGrowTa(ta) {
    if (!ta) return;
    ta.style.height = "auto";
    ta.style.height = `${Math.max(28, Math.min(148, ta.scrollHeight))}px`;
  }

  function scrollChatBottom(force = false) {
    if (!msgsEl) return;
    if (force || stickBottom) {
      msgsEl.scrollTop = msgsEl.scrollHeight;
      if (vsChat) vsChat.paint();
    }
  }

  function itemHandlers() {
    return { session: state.cur, onSent: openSentPreview, onConfirm: confirmProposal, onReject: rejectProposal,
      onDecideRead: decideFileRead, onDecideGuide: decideGuide };
  }

  function renderItemNode(it) {
    if (it.kind === "user") {
      return renderUserItem(it, { onSent: openSentPreview, onReuse: reuseWithdrawn });
    }
    if (it.kind === "notice") return renderNoticeItem(it);
    const el = h("div", { class: "as-a", "data-item": it.id });
    syncAsstItem(el, it, itemHandlers());
    return el;
  }

  function patchItemDom(it) {
    if (!msgsEl) return;
    // 移除空会话引导块
    msgsEl.querySelector(".as-gt")?.remove();
    const existing = msgsEl.querySelector(`:scope > [data-item="${CSS.escape(it.id)}"]`);
    if (existing && it.kind === "assistant") {
      syncAsstItem(existing, it, itemHandlers());
    } else if (existing) {
      existing.replaceWith(renderItemNode(it));
    } else {
      msgsEl.appendChild(renderItemNode(it));
    }
    scrollChatBottom(false);
  }

  // ---- 附件管理 ----
  async function addFiles(fileList) {
    const incoming = [...(fileList || [])];
    if (!incoming.length) return;
    const vision = currentVision();
    for (const f of incoming) {
      if (state.pendingFiles.length >= MAX_FILES) {
        toast(`一条消息最多附带 ${MAX_FILES} 个附件`);
        break;
      }
      const prep = await prepareAttachment(f, { vision });
      state.pendingFiles.push(prep);
    }
    renderPendingFiles();
    syncCompose();
  }

  function renderPendingFiles() {
    if (!filesRowEl) return;
    filesRowEl.replaceChildren();
    for (const f of state.pendingFiles) {
      filesRowEl.appendChild(renderFileCard(f, {
        sent: false,
        onRemove: target => {
          state.pendingFiles = state.pendingFiles.filter(x => x.id !== target.id);
          renderPendingFiles();
          syncCompose();
        },
      }));
    }
  }

  function currentVision() {
    if (state.cur && typeof state.cur.vision === "boolean") return state.cur.vision;
    if (state.status && typeof state.status.vision === "boolean") return state.status.vision;
    return true;
  }

  function currentQuota() {
    if (state.cur && state.cur.quota) return state.cur.quota;
    if (state.status && state.status.quota) return state.status.quota;
    return { used: 0, limit: 0 };
  }

  // 这次发送的估算（同后端）：发出去的是去掉首尾空白的文字；排错资料只在这次会附上时算；
  // 对话历史里的图片（会话的 images）每一轮都会照发，也算进去
  function estimateThisSend(s) {
    return estimateSendTokens({
      text: taEl ? taEl.value.trim() : "",
      attachTokens: s.attach > 0 ? s.attachTokens || 0 : 0,
      files: state.pendingFiles,
      images: s.images || 0,
    });
  }

  // 超额提示里点明历史图片：每轮都重发的图往往是撑爆额度的大头，删附件也省不下来
  function imagesNote(s) {
    return s.images > 0 ? `（含对话里每轮都会重发的 ${s.images.toLocaleString("en-US")} 张图片）` : "";
  }

  function paintStatusLines(retryText = "") {
    if (!statusLinesEl) return;
    statusLinesEl.replaceChildren();
    const s = state.cur;
    if (!s) return;

    const addLine = (ic, text, { warn = false, action = null } = {}) => {
      const row = h("div", { class: "as-sl" + (warn ? " is-warn" : "") },
        h("span", { html: icon(ic) }).firstElementChild,
        h("span", { text }),
        action,
      );
      statusLinesEl.appendChild(row);
    };

    if (retryText) addLine("spinner", retryText, { warn: true });

    if (s.adviceOnly && !s.stale) {
      addLine("info", "当前模型只能提供建议，可在「设置 → AI」更换模型。");
    }

    if (s.stale) {
      addLine("warn", s.stale, {
        warn: true,
        action: h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "开启新对话",
          onclick: () => createNewSession(s.inst || ""),
        }),
      });
    }

    if (s.waiting) {
      const hasGuide = (s.items || []).some(it =>
        (it.tools || []).some(t => t.status === "pending" && t.proposal?.kind === "guide"));
      const hasReadPending = (s.items || []).some(it =>
        (it.tools || []).some(t => t.status === "pending" && t.proposal && t.proposal.kind === "read"));
      addLine("clock", hasGuide
        ? "手动操作后请回到此处反馈；发送新消息将取消未处理的卡片"
        : hasReadPending
        ? "有读取文件或操作请求待确认；直接发新消息会让未处理的卡片作废"
        : "有操作卡片待确认；直接发新消息会让未确认的卡片作废", { warn: true });
    }

    if (s.needReply && !s.busy && !s.stale) {
      addLine("info", "上次回复未完成", {
        action: h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "继续回复",
          onclick: async () => {
            try { await api.post(`/api/assistant/sessions/${encodeURIComponent(s.id)}/continue`); }
            catch (e) { toastErr("继续回复失败", e); }
          },
        }),
      });
    }

    if (s.long) {
      addLine("info", "当前对话较长，建议开启新对话以节省 token", {
        action: h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "新对话",
          onclick: () => createNewSession(s.inst || ""),
        }),
      });
    }

    // 额度判断（B6-02）
    const q = currentQuota();
    if (q.limit > 0 && q.used >= q.limit) {
      addLine("warn", "今日 AI 助手额度已用完，请在「设置 → AI」调整上限或明日再用", { warn: true });
    } else if (q.limit > 0 && taEl) {
      const est = estimateThisSend(s);
      const rem = Math.max(0, q.limit - q.used);
      if (est > rem && (taEl.value.trim() || state.pendingFiles.some(f => !f.bad) || s.attach)) {
        addLine("warn", `本次约 ${est.toLocaleString("en-US")} token${imagesNote(s)}，超出今日剩余的 ${rem.toLocaleString("en-US")}`, { warn: true });
      }
    }
  }

  function syncCompose() {
    const s = state.cur;
    if (!s || !taEl || !sendBtn || !clipBtn) return;

    paintStatusLines();

    // 排错资料 chip
    if (attachChipWrap) {
      attachChipWrap.replaceChildren();
      if (s.attach > 0) {
        attachChipWrap.appendChild(h("div", { class: "as-att" },
          h("span", { html: icon("doc") }).firstElementChild,
          `已附排错资料（${s.attach.toLocaleString("en-US")} 字）`,
        ));
      }
    }

    const q = currentQuota();
    const quotaFull = q.limit > 0 && q.used >= q.limit;
    const locked = !!s.stale || quotaFull;
    taEl.disabled = locked;
    taEl.closest(".as-cb")?.classList.toggle("is-off", locked);

    // 回形针状态
    if (locked) {
      setHold(clipBtn, s.stale || "今日额度已用完，暂时无法添加附件");
    } else if (state.pendingFiles.length >= MAX_FILES) {
      setHold(clipBtn, `一条消息最多附带 ${MAX_FILES} 个附件`);
    } else {
      setHold(clipBtn, "");
    }

    // 发送 / 停止按钮状态
    if (s.busy) {
      sendBtn.className = "as-snd is-stop";
      sendBtn.innerHTML = icon("stop");
      sendBtn.setAttribute("aria-label", "停止回复");
      setHold(sendBtn, "");
      sendBtn.dataset.tip = "停止回复";
    } else {
      sendBtn.className = "as-snd" + (s.waiting ? " is-plain" : "");
      sendBtn.innerHTML = icon("arrowUp");
      sendBtn.setAttribute("aria-label", "发送消息");

      const textVal = taEl.value.trim();
      const badFile = state.pendingFiles.find(f => f.bad);
      const goodFiles = state.pendingFiles.filter(f => !f.bad);
      const est = estimateThisSend(s);
      const overQuota = q.limit > 0 && q.used < q.limit && est > (q.limit - q.used) && (textVal || goodFiles.length || s.attach);

      if (s.stale) {
        setHold(sendBtn, s.stale);
      } else if (quotaFull) {
        setHold(sendBtn, "今日 AI 助手额度已用完");
      } else if (badFile) {
        const badEl = filesRowEl?.querySelector(".as-fc.is-bad");
        setHold(sendBtn, `请先移除无法发送的附件：${badFile.name}（${badFile.bad}）`, { target: badEl || filesRowEl });
      } else if (overQuota) {
        const why = s.images > 0
          ? `本次约 ${est.toLocaleString("en-US")} token${imagesNote(s)}，超出今日剩余额度，可以开新会话或调高上限`
          : `本次约 ${est.toLocaleString("en-US")} token，超出今日剩余额度，请删减附件或调高上限`;
        setHold(sendBtn, why, { target: goodFiles.length ? filesRowEl : taEl });
      } else if (!textVal && !goodFiles.length && !s.attach) {
        setHold(sendBtn, "请输入内容或添加附件", { target: taEl });
      } else {
        setHold(sendBtn, "");
        sendBtn.dataset.tip = s.waiting ? "发送（未处理的确认卡片将作废）" : "发送（Enter）";
      }
    }

    // 底部元数据行（今日用量与服务商提示）
    if (metaEl) {
      metaEl.replaceChildren();
      const presetName = PRESET_LABEL[s.preset || (state.status && state.status.preset)] || (s.preset || "AI");
      const qTxt = q.limit > 0
        ? `今日已用 ${fmtTokens(q.used)} / ${fmtTokens(q.limit)}`
        : (q.used > 0 ? `今日已用 ${fmtTokens(q.used)} token` : "今日未消耗");
      metaEl.append(
        h("span", {
          text: `${presetName} · Enter 发送`,
          "data-tip": AI_GUARANTEE_TIP,
        }),
        h("span", { class: "as-sp" }),
        h("span", { class: quotaFull ? "is-warn" : undefined, text: qTxt }),
      );
    }
  }

  async function doSend() {
    const s = state.cur;
    if (!s || state.sending) return;
    if (s.busy) {
      try { await api.post(`/api/assistant/sessions/${encodeURIComponent(s.id)}/stop`); }
      catch (e) { toastErr("停止失败", e); }
      return;
    }
    const text = (taEl ? taEl.value : "").trim();
    const goodFiles = state.pendingFiles.filter(f => !f.bad);
    const attach = s.attach > 0;
    if (!text && !goodFiles.length && !attach) return;

    state.sending = true;
    const savedRawFiles = goodFiles.map(f => f.file).filter(Boolean);
    const prevCount = s.items.length;
    try {
      if (goodFiles.length > 0) {
        const form = new FormData();
        form.append("text", text);
        if (attach) form.append("attach", "true");
        const thumbs = {};
        goodFiles.forEach((f, i) => {
          form.append(`file_${i}`, f.uploadFile || f.file, (f.uploadFile && f.uploadFile.name) || f.name);
          if (f.thumb) thumbs[String(i)] = f.thumb;
        });
        if (Object.keys(thumbs).length) form.append("thumbs", JSON.stringify(thumbs));
        await api.post(`/api/assistant/sessions/${encodeURIComponent(s.id)}/messages`, form);
      } else {
        await api.post(`/api/assistant/sessions/${encodeURIComponent(s.id)}/messages`, { text, attach });
      }
      if (taEl) { taEl.value = ""; autoGrowTa(taEl); }
      state.pendingFiles = [];
      renderPendingFiles();
      syncCompose();
      stickBottom = true;
      scrollChatBottom(true);
      // 记下这次发出去的原始 File 句柄：如果第一轮撤回，点「放回输入框」可以一并恢复
      if (savedRawFiles.length) {
        setTimeout(() => {
          const curItems = state.cur && state.cur.items ? state.cur.items : [];
          const added = curItems.slice(prevCount).find(x => x.kind === "user");
          if (added) state.lastSentFiles.set(added.id, savedRawFiles);
        }, 200);
      }
    } catch (e) {
      toastErr("发送失败", e);
    } finally {
      state.sending = false;
    }
  }

  function openClipMenu(anchor) {
    const vision = currentVision();
    openMenu(anchor, [
      {
        label: "上传图片",
        sub: "PNG / JPG / WebP / GIF · ≤ 10 MB",
        icon: "image",
        disabled: !vision,
        reason: !vision ? "当前模型不支持图片输入" : "",
        onSelect: () => { imgPicker.value = ""; imgPicker.click(); },
      },
      {
        label: "上传文件",
        sub: "日志 / 配置 / .log.gz · ≤ 5 MB",
        icon: "doc",
        onSelect: () => { filePicker.value = ""; filePicker.click(); },
      },
    ], { align: "left", minWidth: 240 });
  }

  // ---- 对话态整体渲染 ----
  function renderChatView() {
    if (vsChat) { vsChat.destroy(); vsChat = null; }
    if (vsList) { vsList.destroy(); vsList = null; }
    mainEl.replaceChildren();
    renderHeader();

    const s = state.cur;
    msgsEl = h("div", { class: "as-msgs" });
    if (!s || !s.items.length) {
      const ideas = h("div", { class: "as-ideas" }, ...IDEAS.map(q => h("button", {
        type: "button",
        class: "k-btn k-btn-chip",
        text: q,
        onclick: () => {
          if (taEl) { taEl.value = q; autoGrowTa(taEl); syncCompose(); doSend(); }
        },
      })));
      msgsEl.appendChild(h("div", { class: "as-gt" },
        h("span", { class: "as-gi", html: icon("sparkle") }),
        h("div", { class: "as-g1", text: s && s.inst ? `聊聊「${s.inst}」的问题` : "有什么需要帮忙？", "data-tip": AI_GUARANTEE_TIP }),
        h("div", { class: "as-g2", text: "可以粘贴报错截图，或把日志、配置文件直接拖进这里" }),
        ideas,
      ));
    } else {
      for (const it of s.items) msgsEl.appendChild(renderItemNode(it));
    }

    msgsEl.addEventListener("scroll", () => {
      stickBottom = msgsEl.scrollHeight - msgsEl.scrollTop - msgsEl.clientHeight < 48;
    }, { passive: true });

    statusLinesEl = h("div", { class: "as-stl" });
    attachChipWrap = h("div");
    filesRowEl = h("div", { class: "as-fl", role: "list", "aria-label": "待发送附件" });

    clipBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": "添加附件",
      "data-tip": "添加图片或文件",
      html: icon("clip"),
      onclick: () => openClipMenu(clipBtn),
    });

    taEl = h("textarea", {
      class: "as-ta",
      rows: "1",
      placeholder: "输入问题，或拖入截图与日志…",
      "aria-label": "发送给 AI 助手的消息",
    });
    taEl.addEventListener("input", () => { autoGrowTa(taEl); syncCompose(); });
    taEl.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing && e.keyCode !== 229) {
        e.preventDefault();
        if (state.cur && state.cur.busy) return;
        if (sendBtn && sendBtn.getAttribute("aria-disabled") === "true") {
          sendBtn.click();
          return;
        }
        doSend();
      }
    });
    taEl.addEventListener("paste", e => {
      const files = [...(e.clipboardData && e.clipboardData.files ? e.clipboardData.files : [])];
      if (!files.length) return;
      e.preventDefault();
      addFiles(files);
    });

    sendBtn = h("button", {
      type: "button",
      class: "as-snd",
      "aria-label": "发送消息",
      html: icon("arrowUp"),
      onclick: () => doSend(),
    });

    metaEl = h("div", { class: "as-meta" });
    const ft = h("div", { class: "as-ft" },
      statusLinesEl,
      attachChipWrap,
      filesRowEl,
      h("div", { class: "as-cb" }, clipBtn, taEl, sendBtn),
      metaEl,
    );

    mainEl.append(msgsEl, ft, dropEl);
    vsChat = attachVScroll(msgsEl);
    renderPendingFiles();
    syncCompose();
    requestAnimationFrame(() => scrollChatBottom(true));
  }

  function renderDrawerBody() {
    renderMcpBar();
    const st = state.status;
    if (state.view === "list") {
      renderListView();
      return;
    }
    if (state.statusErr || !st || !st.allowed) {
      renderHeader();
      renderGate();
      return;
    }
    renderChatView();
  }

  // ---- 文件选择与面板拖放 ----
  imgPicker.addEventListener("change", () => { if (imgPicker.files && imgPicker.files.length) addFiles(imgPicker.files); });
  filePicker.addEventListener("change", () => { if (filePicker.files && filePicker.files.length) addFiles(filePicker.files); });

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
      addFiles(e.dataTransfer.files);
    }
  });

  // ---- 左边拖宽（320-720 像素，适配 zoomK） ----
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

  // ---- 全局 Esc 收起抽屉（位于菜单和弹窗之下） ----
  document.addEventListener("keydown", e => {
    if (!state.open || e.key !== "Escape" || e.defaultPrevented) return;
    if (e.isComposing || e.keyCode === 229) return;
    if (document.querySelector("#menus .k-menu:not(.is-leave), #dialogs .k-mask:not(.is-leave)")) return;
    e.preventDefault();
    closeAssistant();
  });

  // ---- 打开 / 关闭 / 切换 / 让 AI 分析 ----
  async function openAssistant({ view = "chat" } = {}) {
    clearTimeout(closeTimer);
    state.view = view;
    if (!state.open) {
      state.open = true;
      drawer.hidden = false;
      drawer.classList.remove("is-leave");
      if (!reduced()) drawer.classList.add("is-enter");
      shell.setAIActive(true);
      startExpTimer();
    }
    syncDockBadge();
    await loadStatusAndSessions({ autoOpenSession: true });
    if (state.open && state.view === "chat") {
      requestAnimationFrame(() => mainEl.querySelector(".as-ta")?.focus({ preventScroll: true }));
    }
  }

  function closeAssistant() {
    if (!state.open) return;
    state.open = false;
    state.editingTitle = false;
    state.editingListId = "";
    state.confirmDelId = "";
    clearInterval(expTimer);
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

  /** 供详情页「让 AI 分析」调用：建会话 -> 打包排错资料 -> 打开预览确认 -> 确认后打开抽屉并发送。 */
  async function analyze(instName) {
    try {
      const created = await api.post("/api/assistant/sessions", { inst: instName || "" });
      const pv = await api.post(`/api/assistant/sessions/${encodeURIComponent(created.id)}/context`);
      const res = await openPreviewModal({
        inst: instName || "服务器",
        lead: pv.lead || "请帮我分析这台服务器的问题。",
        text: pv.text || "",
        chars: pv.chars || 0,
        tokens: pv.tokens || 0,
      });
      if (!res.ok) return false;
      state.cur = created;
      state.curId = created.id;
      state.view = "chat";
      state.pendingFiles = [];
      await openAssistant({ view: "chat" });
      if (!esSess || esSessId !== created.id) connectSession(created.id);
      await api.post(`/api/assistant/sessions/${encodeURIComponent(created.id)}/messages`, {
        text: res.lead || pv.lead || "请帮我分析这台服务器的问题。",
        attach: true,
      });
      return true;
    } catch (e) {
      toastErr("准备 AI 分析失败", e);
      return false;
    }
  }

  // ---- 绑定外壳与启动后台 MCP 监听 ----
  shell.onAI(toggleAssistant);
  shell.openAssistant = openAssistant;
  shell.closeAssistant = closeAssistant;
  shell.analyze = analyze;

  appInfo.subscribe(() => {
    if (env.isLocal) connectMcpEvents();
    if (state.open && state.cur) refreshCurState();
  });
  if (env.isLocal) connectMcpEvents();

  ctrl = {
    open: openAssistant,
    close: closeAssistant,
    toggle: toggleAssistant,
    analyze,
    refresh: () => loadStatusAndSessions({ autoOpenSession: false }),
  };
  return ctrl;
}

export function openAssistant(opts) { return ctrl ? ctrl.open(opts) : Promise.resolve(); }
export function closeAssistant() { if (ctrl) ctrl.close(); }
export function toggleAssistant() { if (ctrl) ctrl.toggle(); }
export function analyze(instName) { return ctrl ? ctrl.analyze(instName) : Promise.resolve(false); }
