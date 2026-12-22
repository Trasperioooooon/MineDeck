// AI 助手的会话数据与动作（第二稿）：状态与会话列表的加载、会话的增删改、换服务器、
// 「实际发送给 AI 的内容」与「让 AI 分析」两个弹窗、引导卡的结果提交。
// 抽屉的开合与 SSE 连接在 shell/assistant.js，视图组装在 views.js；本模块经 ctx 调用它们，不反向引用。

import { api } from "../../core/api.js";
import { servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createCopyButton } from "../../kit/copy.js";
import { openModal } from "../../kit/confirm.js";
import { toastErr } from "../../kit/toast.js";
import { fmtTokens } from "./attachments.js";

/** 打开「实际发给 AI 的内容」只读弹窗（保留脱敏说明文字）。 */
export function openSentModal({ title = "实际发送给 AI 的内容", text = "" }) {
  const pre = h("pre", { class: "as-pre", tabindex: "0", text });
  const copyBtn = createCopyButton({ text, label: "复制发送内容", tip: "复制" });
  copyBtn.classList.add("as-prw-copy");
  const wrap = h("div", { class: "as-prw" }, pre, copyBtn);
  let vs = null;
  const { promise } = openModal({
    title,
    body: "发送前已自动将路径里的用户名、局域网 IP、密钥与密码替换为占位符。",
    width: 560,
    extra: wrap,
    buttons: [{ key: "close", label: "关闭", tone: "primary" }],
    focus: "close",
    backdropClose: true,
    cancelValue: "close",
    onMount: () => { vs = attachVScroll(pre); },
  });
  promise.finally(() => { if (vs) vs.destroy(); });
  return promise;
}

/** 打开「让 AI 分析」发送预览弹窗（可编辑提问 + 展开/查看脱敏排错资料）。 */
export function openPreviewModal({ inst, lead = "", text = "", chars = 0, tokens = 0 }) {
  const ta = h("textarea", { rows: "2", value: lead, "aria-label": "想问 AI 的话" });
  const pre = h("pre", { class: "as-pre", tabindex: "0", text });
  const copyBtn = createCopyButton({ text, label: "复制排错资料", tip: "复制" });
  copyBtn.classList.add("as-prw-copy");
  const prw = h("div", { class: "as-prw" }, pre, copyBtn);

  const extra = [
    h("div", { class: "as-pvq" },
      h("label", { class: "as-pvq-lb", text: "想问 AI 的话" }),
      ta,
    ),
    h("div", { class: "as-pvq" },
      h("span", { class: "as-pvq-lb", text: `将附带的排错资料（约 ${chars.toLocaleString("en-US")} 字 · 约 ${fmtTokens(tokens)} token）` }),
      prw,
    ),
  ];

  let vs = null;
  const { promise } = openModal({
    title: `发送预览 · ${inst}`,
    body: "发送前已自动将路径里的用户名、局域网 IP、密钥与密码替换为占位符，确认无误后再发给 AI。",
    width: 600,
    extra,
    buttons: [
      { key: "cancel", label: "取消" },
      { key: "send", label: "发送并开始分析", tone: "primary" },
    ],
    focus: "send",
    backdropClose: false,
    cancelValue: "cancel",
    onMount: () => { vs = attachVScroll(pre); },
  });
  promise.finally(() => { if (vs) vs.destroy(); });
  return promise.then(key => (key === "send" ? { ok: true, lead: ta.value.trim() } : { ok: false }));
}

export function createSession(ctx) {
  const { state } = ctx;
  const ui = () => ctx.ui; // 视图与外壳的动作，调用时才取（装配顺序无关）

  let switchSeq = 0; // 换会话（新建、顶替、打开、删除当前、清空）共用：迟到的新建结果看到序号变了就丢弃并删掉
  let inFlightCreate = null; // { key, seq }：请求途中再点同样的操作不重复发
  let renewing = false; // 正在重建过期的空会话时不重入
  let staleNewId = ""; // 新建回来的空会话自己就带 stale 时停手，避免反复重建
  const deleting = new Set();

  function bumpSwitch() {
    switchSeq++;
    inFlightCreate = null;
    return switchSeq;
  }

  function dropSentFiles(sessionId) {
    const prefix = `${sessionId}:`;
    for (const k of [...state.lastSentFiles.keys()]) {
      if (k.startsWith(prefix)) state.lastSentFiles.delete(k);
    }
  }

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
  // 只换受影响的几块，不整块重画（正在改名的顶栏、列表行不动，输入框里的草稿也不动）
  async function refreshCurState() {
    try {
      const st = await api.get("/api/assistant");
      state.status = st;
      try { state.settings = await api.get("/api/ai/settings"); } catch { /* 拿不到就留着旧的 */ }
      if (st.local || st.lan) state.sessions = await api.get("/api/assistant/sessions") || [];
      if (!state.cur) return;
      applyStatusToCur(st);
      syncCurStale();
      if (!state.open) return;
      await renewStaleEmpty();
      if (state.view === "chat") {
        if (!ctx.header.isRenaming()) ctx.header.render();
        ctx.composer.sync();
      } else if (!ctx.list.isRenaming()) {
        ctx.list.render();
      }
      ui().syncFoot();
    } catch { /* 拿不到就等下次打开抽屉时再补 */ }
  }

  async function loadStatusAndSessions({ autoOpenSession = true } = {}) {
    const enterSeq = switchSeq;
    state.statusErr = null;
    try {
      const st = await api.get("/api/assistant");
      state.status = st;
      try { state.settings = await api.get("/api/ai/settings"); } catch { /* 选模型时再重读 */ }
      if (state.cur) applyStatusToCur(st);
      if (st.local || st.lan) {
        try {
          state.sessions = await api.get("/api/assistant/sessions") || [];
        } catch { state.sessions = []; }
      } else {
        state.sessions = [];
      }
      syncCurStale();
      // 不刷新页面、在设置页换了服务商再打开抽屉时事件流不会重连，补上 stale 后马上换掉空会话
      if (state.cur && state.cur.stale && state.curId && state.sessions.some(x => x.id === state.curId)) {
        await renewStaleEmpty();
      }
      if (autoOpenSession && st.allowed && switchSeq === enterSeq) {
        if (state.curId && state.sessions.some(x => x.id === state.curId)) {
          if (!ctx.isConnected()) ctx.connectSession(state.curId);
        } else if (state.sessions.length) {
          ctx.connectSession(state.sessions[0].id);
        } else {
          await createNewSession("");
        }
      }
    } catch (e) {
      state.statusErr = e;
    }
    if (state.open) ui().renderBody();
    ui().syncDockBadge();
    ui().syncFoot();
  }

  // keepDraft：换服务器、换模型带来的新会话，把打了一半的字和附件带过去；自己点「新会话」的从空的开始
  async function createNewSession(inst = "", { keepDraft = false } = {}) {
    const key = `new:${inst}`;
    if (inFlightCreate && inFlightCreate.key === key) return null;
    const mySeq = bumpSwitch();
    inFlightCreate = { key, seq: mySeq };
    try {
      const created = await api.post("/api/assistant/sessions", { inst });
      if (mySeq !== switchSeq) {
        api.del(`/api/assistant/sessions/${encodeURIComponent(created.id)}`).catch(() => {});
        return null;
      }
      state.cur = created;
      state.curId = created.id;
      state.view = "chat";
      if (keepDraft) ctx.composer.carryDraft();
      else ctx.composer.clearFiles();
      state.sessions = [
        { id: created.id, title: created.title, inst: created.inst, updated: created.updated, origin: created.origin, actor: created.actor },
        ...state.sessions.filter(x => x.id !== created.id),
      ];
      ctx.connectSession(created.id);
      ui().renderBody();
      ui().syncDockBadge();
      requestAnimationFrame(() => ctx.composer.focus());
      return created;
    } catch (e) {
      if (mySeq === switchSeq) toastErr("新建会话失败", e);
      return null;
    } finally {
      if (inFlightCreate && inFlightCreate.seq === mySeq) inFlightCreate = null;
    }
  }

  /** 会话开的时候就定下用哪一家、关联哪台服务器，之后改不了。空会话换这两样时带上 replace 让后端顶替旧空会话，不另发 DELETE */
  async function replaceEmptySession(inst) {
    const oldId = state.curId;
    const key = `rep:${oldId}:${inst}`;
    if (inFlightCreate && inFlightCreate.key === key) return null;
    const mySeq = bumpSwitch();
    inFlightCreate = { key, seq: mySeq };
    try {
      const created = await api.post("/api/assistant/sessions", oldId ? { inst, replace: oldId } : { inst });
      if (mySeq !== switchSeq) {
        api.del(`/api/assistant/sessions/${encodeURIComponent(created.id)}`).catch(() => {});
        return null;
      }
      state.cur = created;
      state.curId = created.id;
      state.view = "chat";
      ctx.composer.carryDraft();
      state.sessions = [
        { id: created.id, title: created.title, inst: created.inst, updated: created.updated, origin: created.origin, actor: created.actor },
        ...state.sessions.filter(x => x.id !== created.id && x.id !== oldId),
      ];
      ctx.connectSession(created.id);
      ui().renderBody();
      ui().syncDockBadge();
      requestAnimationFrame(() => ctx.composer.focus());
      // 后端可能按 20 个的上限清理过旧会话，重新拉一次列表保持同步
      try {
        const list = await api.get("/api/assistant/sessions");
        if (Array.isArray(list) && mySeq === switchSeq) {
          state.sessions = list;
          ui().syncDockBadge();
          if (state.open && state.view === "list" && !ctx.list.isRenaming()) {
            ctx.header.render();
            ctx.list.render();
          }
        }
      } catch { /* 拉不到列表先保留本地更新 */ }
      return created;
    } catch (e) {
      if (mySeq === switchSeq) toastErr("新建会话失败", e);
      return null;
    } finally {
      if (inFlightCreate && inFlightCreate.seq === mySeq) inFlightCreate = null;
    }
  }

  // 换了服务商以后，空会话按旧的那一家算「不能接着用」。里面什么都没有，直接换一个新的，不用让人去点「开启新对话」。
  // 正在重建时不重入；只有新建回来的会话自己就带 stale 时才停手，连续换服务商空会话都能一直用
  async function renewStaleEmpty() {
    const cur = state.cur;
    if (renewing || !cur || !cur.stale || (cur.items || []).length || cur.attach || cur.id === staleNewId || !(state.status && state.status.allowed)) return;
    renewing = true;
    try {
      const created = await replaceEmptySession(cur.inst || "");
      staleNewId = created && created.stale ? created.id : "";
    } finally {
      renewing = false;
    }
  }

  function openSession(id) {
    bumpSwitch();
    const changed = state.curId !== id;
    state.view = "chat";
    if (changed) ctx.composer.clearFiles();
    state.confirmDelId = "";
    state.editingListId = "";
    if (changed || !ctx.isConnected()) ctx.connectSession(id);
    else ui().renderBody();
  }

  /** 从会话记录回到对话。会话可能刚被清空或删完：没有会话时打字、选服务器都没有着落，照第一次打开那样接上一个或新建 */
  async function backToChat() {
    state.view = "chat";
    state.editingListId = "";
    state.confirmDelId = "";
    if (state.curId) ui().renderBody();
    else await loadStatusAndSessions();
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
    if (deleting.has(id)) return false;
    deleting.add(id);
    try {
      await api.del(`/api/assistant/sessions/${encodeURIComponent(id)}`);
      state.sessions = state.sessions.filter(x => x.id !== id);
      dropSentFiles(id);
      if (state.curId === id) {
        bumpSwitch();
        ctx.disconnectSession();
        state.cur = null;
        state.curId = "";
        ctx.composer.clearFiles();
        if (state.sessions.length) ctx.connectSession(state.sessions[0].id);
      }
      ui().syncDockBadge();
      ui().syncFoot();
      return true;
    } catch (e) {
      toastErr("删除会话失败", e);
      return false;
    } finally {
      deleting.delete(id);
    }
  }

  function afterClearAll() {
    bumpSwitch();
    ctx.disconnectSession();
    state.sessions = [];
    state.cur = null;
    state.curId = "";
    state.lastSentFiles.clear();
    ctx.composer.clearFiles();
    ui().renderBody();
    ui().syncDockBadge();
    ui().syncFoot();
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

  /** 引导卡的结果（卡片留在对话里） */
  async function decideGuide(sessionId, id, decision) {
    if (state.curId !== sessionId) return;
    try {
      await api.post(`/api/assistant/sessions/${encodeURIComponent(sessionId)}/guide`, { id, decision });
    } catch (e) {
      toastErr("提交手动操作结果失败", e);
    }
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
      bumpSwitch();
      state.cur = created;
      state.curId = created.id;
      state.view = "chat";
      ctx.composer.clearFiles();
      await ctx.act.openAssistant({ view: "chat" });
      if (!ctx.isConnected()) ctx.connectSession(created.id);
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

  /** 在助手里连好服务商以后：刷新状态与会话，马上能用；当前会话有内容且不能接着用时直接用同台服务器新建并带过草稿和附件 */
  async function afterConnect() {
    await loadStatusAndSessions({ autoOpenSession: true });
    const cur = state.cur;
    if (cur && cur.stale && state.status && state.status.allowed && ((cur.items || []).length || cur.attach)) {
      await createNewSession(cur.inst || "", { keepDraft: true });
      return;
    }
    if (state.open) ui().renderBody();
  }

  return {
    applyStatusToCur, syncCurStale, refreshCurState, loadStatusAndSessions,
    createNewSession, replaceEmptySession, renewStaleEmpty, openSession, backToChat, openNewSessionMenu,
    renameSession, deleteSession, afterClearAll, openSentPreview, decideGuide, analyze, afterConnect,
  };
}
