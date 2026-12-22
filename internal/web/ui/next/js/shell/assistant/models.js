// AI 助手输入框下面一排的三个选择器（第二稿）：选模型、选服务器、思考深度，以及「连接服务商」弹窗的接入。
// 模型浮层：GET /api/ai/settings 的 profiles 按服务商分组，每家的模型用 POST /api/ai/models {id} 取，
// 打开时才取；取回来的在这次打开页面期间留着（按 id 缓存），这一家的 rev 或 keySet 变了就作废重取。
// 取不到时至少列出这一家现在用的模型，并在这一组下面写一句报错。能搜索；搜索框右边的 + 打开连接弹窗。
// 迟到的结果不能覆盖新的（每次打开递增 seq），打字搜索时列表回来不重建搜索框、已打的字不丢。
//
// 选模型：PUT /api/ai/profiles {id, model, activate: true}。
//   空会话直接切换；会话有内容、换了以后仍能接着用（同一家、Claude 未换模型、仅建议会话未换模型、有图时目标支持看图）直接切换；
//   否则先确认「切换服务商并新建会话」，确认后切换并用同一台服务器新建会话。
//   能不能接着用以后端返回的会话 stale 为准，这里的判断只决定要不要先问，判断错了也不能丢会话。

import { api } from "../../core/api.js";
import { servers } from "../../core/data.js";
import { h, viewH, viewW, zoomK } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { hostOf, openAiConnect, providerLogo, providerName } from "../../kit/ai-connect.js";
import { openMenu } from "../../kit/menu.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

// Thinking depth 的六档，叫法和设置里一致（芯片上用短的）
export const EFFORTS = [["", "默认"], ["low", "低"], ["medium", "中"], ["high", "高"], ["xhigh", "很高"], ["max", "最高"]];
export const effortLabel = v => (EFFORTS.find(x => x[0] === (v || "")) || EFFORTS[0])[1];

const LAN_MODEL_TIP = "局域网设备不可更换模型，请在主机上修改";
const BUSY_TIP = "AI 正在回复，请先停止或等待完成";

// 模型列表缓存：profile id → { rev, keySet, models, error }。整页期间留着；rev 或 keySet 变了作废
const modelCache = new Map();
const cacheFor = prof => {
  const c = modelCache.get(prof.id);
  return c && c.rev === prof.rev && c.keySet === !!prof.keySet ? c : null;
};
// 取失败的不算：下次打开再试一次
const isFresh = prof => {
  const c = cacheFor(prof);
  return !!c && !c.error;
};
let popSeq = 0; // 每次打开浮层递增：关掉、重开以后，前一次请求回来的一律作废

// ---- 浮层（挂 #menus，定位照 menu.js：zoomK 换算、下方放不下往上开、左右不出窗口）----
let pop = null;

function closePop() {
  if (!pop) return;
  const cur = pop;
  pop = null;
  cur.cleanup();
  cur.el.remove();
  if (cur.anchor) {
    cur.anchor.classList.remove("is-open");
    if (cur.anchor.hasAttribute("aria-expanded")) cur.anchor.setAttribute("aria-expanded", "false");
  }
  if (typeof cur.onClose === "function") cur.onClose();
}

function openPop(anchor, content, { label = "", width = 320, onClose = null } = {}) {
  if (pop && pop.anchor === anchor) { closePop(); return null; }
  closePop();
  const host = document.getElementById("menus") || document.body;
  const el = h("div", { class: "as-pop", role: "dialog", "aria-label": label, tabindex: "-1" }, content);
  el.style.width = width + "px";
  host.appendChild(el);

  // 定位：内容会变（模型列表取回来才撑开），所以做成可重算的 place()，每次重绘后再摆一次
  const place = () => {
    const k = zoomK();
    const rect = anchor.getBoundingClientRect();
    const r = { left: rect.left / k, right: rect.right / k, top: rect.top / k, bottom: rect.bottom / k };
    const PAD = 8, GAP = 4;
    const w = el.offsetWidth, hgt = el.offsetHeight;
    const vw = viewW(), vh = viewH();
    const spaceBelow = vh - PAD - (r.bottom + GAP);
    const spaceAbove = r.top - GAP - PAD;
    const up = spaceBelow < hgt && spaceAbove > spaceBelow;
    el.classList.toggle("is-up", up);
    const left = Math.min(Math.max(PAD, r.left), Math.max(PAD, vw - w - PAD));
    const top = up
      ? Math.max(PAD, r.top - GAP - hgt)
      : Math.min(r.bottom + GAP, Math.max(PAD, vh - hgt - PAD));
    el.style.left = Math.round(left) + "px";
    el.style.top = Math.round(top) + "px";
  };
  place();

  anchor.classList.add("is-open");
  if (anchor.hasAttribute("aria-expanded")) anchor.setAttribute("aria-expanded", "true");

  const onKeyDown = e => {
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closePop(); anchor.focus({ preventScroll: true }); }
  };
  const onDocDown = e => {
    if (e.target instanceof Node && (el.contains(e.target) || anchor.contains(e.target))) return;
    closePop();
  };
  const onOuterScroll = e => {
    // 滚的那一块里没有触发按钮，位置就没变（对话在滚，按钮在输入框里），不关
    if (e.target instanceof Node && !e.target.contains(anchor)) return;
    closePop();
  };
  const onWinResize = () => closePop();
  document.addEventListener("keydown", onKeyDown, true);
  document.addEventListener("pointerdown", onDocDown, true);
  document.addEventListener("scroll", onOuterScroll, true);
  addEventListener("resize", onWinResize);

  pop = {
    el, anchor, onClose, place,
    cleanup: () => {
      document.removeEventListener("keydown", onKeyDown, true);
      document.removeEventListener("pointerdown", onDocDown, true);
      document.removeEventListener("scroll", onOuterScroll, true);
      removeEventListener("resize", onWinResize);
    },
  };
  return pop;
}

export function createModels(ctx) {
  const { state, act } = ctx;

  const settings = () => state.settings || {};
  const profiles = () => (Array.isArray(settings().profiles) ? settings().profiles : []);
  const presets = () => (Array.isArray(settings().presets) ? settings().presets : []);
  const activeProfile = () => profiles().find(p => p.id === settings().active) || null;

  /** 芯片上要显示的：当前模型、服务商、协议、思考深度、是不是只能提供建议、能不能改 */
  function chipInfo() {
    const st = state.status || {};
    const cur = state.cur || {};
    const ap = activeProfile();
    const adviceOnly = !!cur.adviceOnly || (ap && ap.toolCapability === "none");
    return {
      model: cur.model || st.model || (ap && ap.model) || "",
      preset: cur.preset || st.preset || (ap && ap.preset) || "",
      protocol: (ap && ap.protocol) || "",
      effort: (ap && ap.effort) || "",
      adviceOnly,
      canManage: st.canManage !== false,
      busy: !!cur.busy,
      hasSession: !!state.cur,
    };
  }

  // ---- 连接服务商弹窗（设置页共用 kit/ai-connect.js，不写第二份）----
  async function openConnect(id = "", step = "") {
    let s = settings();
    try {
      s = await api.get("/api/ai/settings");
      state.settings = s;
    } catch { /* 拿不到就用缓存的，弹窗里自己会重读 */ }
    openAiConnect({
      api,
      settings: s,
      id,
      step,
      // 只换 API Key 时 rev 和 keySet 都不变，保存成功就清空整个模型缓存
      onChange: view => { modelCache.clear(); state.settings = view; },
      onDone: view => {
        if (view) state.settings = view;
        act.afterConnect();
      },
    });
  }

  // ---- 模型浮层 ----
  function openModelPicker(anchor) {
    const info = chipInfo();
    if (!info.canManage) return; // 局域网设备只读：芯片上悬停已经说明，点 不开
    if (info.busy) return; // 忙着时芯片是 hold 态，点由 hold 弹原因，这里不开
    const mySeq = ++popSeq;
    const loading = new Map(); // profile id → `${rev}:${keySet}`，正在拉取的版本
    const attempted = new Map(); // 这次打开已尝试拉取过的版本：快失败时不被同一次打开的 settings 回包重复发，配置变了仍会重拉
    const profSig = prof => `${prof.rev || ""}:${!!prof.keySet}`;

    const input = h("input", {
      type: "text",
      placeholder: "搜索模型",
      "aria-label": "搜索模型",
      oninput: () => paintList(),
    });
    const plusBtn = h("button", {
      type: "button",
      class: "as-pop-plus",
      "aria-label": "连接服务商",
      "data-tip": "连接服务商",
      html: icon("plus"),
      onclick: () => { closePop(); openConnect(); },
    });
    const listEl = h("div", { class: "as-pop-ls" });
    const content = h("div", { class: "as-pop-body" },
      h("div", { class: "as-pop-sr" },
        h("span", { class: "as-pop-sric", html: icon("search") }),
        input,
        plusBtn,
      ),
      listEl,
    );
    const p = openPop(anchor, content, { label: "选择模型", width: 340, onClose: () => { if (popSeq === mySeq) popSeq++; } });
    if (!p) return;

    // 打开时才取每家的模型列表；缓存命中（rev 和 keySet 都没变）就直接用
    for (const prof of profiles()) if (!isFresh(prof) && !prof.missing) fetchModels(prof, mySeq);
    // 设置本身也重读一次（别处可能刚改过），回来只重画列表，不碰搜索框
    api.get("/api/ai/settings").then(fresh => {
      if (mySeq !== popSeq || !pop) return;
      state.settings = fresh;
      const curProfs = profiles();
      const validIds = new Set(curProfs.filter(x => !x.missing).map(x => x.id));
      for (const id of [...loading.keys()]) if (!validIds.has(id)) loading.delete(id);
      for (const prof of curProfs) {
        if (!isFresh(prof) && !prof.missing && attempted.get(prof.id) !== profSig(prof)) fetchModels(prof, mySeq);
      }
      paintList();
    }).catch(() => {});

    paintList();
    requestAnimationFrame(() => input.focus({ preventScroll: true }));

    async function fetchModels(prof, seq) {
      const sig = profSig(prof);
      attempted.set(prof.id, sig);
      loading.set(prof.id, sig);
      try {
        const res = await api.post("/api/ai/models", { id: prof.id });
        if (seq !== popSeq || !pop || loading.get(prof.id) !== sig) return; // 迟到或已被新配置顶替的结果作废
        modelCache.set(prof.id, { rev: prof.rev, keySet: !!prof.keySet, models: Array.isArray(res && res.models) ? res.models : [], error: "" });
      } catch (e) {
        if (seq !== popSeq || !pop || loading.get(prof.id) !== sig) return;
        modelCache.set(prof.id, { rev: prof.rev, keySet: !!prof.keySet, models: null, error: (e && (e.hint || e.message)) || "请求失败" });
      }
      loading.delete(prof.id);
      if (seq === popSeq && pop) paintList();
    }

    function groupLabel(prof) {
      const base = providerName(prof, presets()) || prof.preset;
      const host = prof.preset === "custom" ? hostOf(prof.baseUrl) : "";
      return host ? `${base} · ${host}` : base;
    }

    function paintList() {
      if (!pop) return;
      const q = input.value.trim().toLowerCase();
      const activeId = settings().active || "";
      const rows = [];
      for (const prof of profiles()) {
        // 没配置完整的服务商不列模型、不能选；点一行直接打开连接弹窗补全
        if (prof.missing) {
          if (q) continue;
          rows.push(h("div", { class: "as-pop-gp" },
            providerLogo(prof.preset, "s"),
            h("span", { text: groupLabel(prof) }),
          ));
          rows.push(h("button", {
            type: "button",
            class: "as-pop-miss",
            text: prof.missing,
            onclick: () => { closePop(); openConnect(prof.id, "key"); },
          }));
          continue;
        }
        const cached = cacheFor(prof);
        const isLoading = loading.get(prof.id) === profSig(prof);
        let models = cached && cached.models ? cached.models.slice() : null;
        // 当前用的模型不在列表里也要能看见、能点（比如列表里没有的旧模型名）
        if (models && prof.model && !models.some(m => m.id === prof.model)) {
          models.unshift({ id: prof.model, tools: null, vision: null });
        }
        const shown = (models || (prof.model ? [{ id: prof.model, tools: null, vision: null }] : []))
          .filter(m => !q || String(m.id).toLowerCase().includes(q));
        const failed = cached && cached.error;
        if (!shown.length && !failed && !isLoading) continue;
        rows.push(h("div", { class: "as-pop-gp" },
          providerLogo(prof.preset, "s"),
          // 自定义接口可以有几份，名字都一样：带上主机名才分得清
          h("span", { text: groupLabel(prof) }),
        ));
        for (const m of shown) {
          const on = prof.id === activeId && m.id === prof.model;
          rows.push(h("button", {
            type: "button",
            class: "as-pop-it" + (on ? " is-on" : ""),
            onclick: () => { closePop(); pickModel(prof.id, m); },
          },
            h("span", { class: "as-pop-nm", text: m.id }),
            m.tools === false ? h("small", { class: "is-warn", text: "只能提供建议" })
              : m.tools === null || m.tools === undefined ? h("small", { text: "能力未知" }) : null,
            on ? h("span", { class: "as-pop-ck", html: icon("check") }) : null,
          ));
        }
        if (isLoading) rows.push(h("div", { class: "as-pop-gp", text: "正在获取模型列表…" }));
        if (failed) {
          rows.push(h("div", { class: "as-pop-err", text: `模型列表获取失败：${cached.error}` }));
        }
      }
      if (!rows.length) rows.push(h("div", { class: "as-pop-gp", text: q ? "没有匹配的模型" : "还没有连接服务商" }));
      listEl.replaceChildren(...rows);
      if (pop && pop.place) pop.place(); // 列表撑开/变矮以后重新摆位置，别伸出屏幕
    }
  }

  /** 换模型：按后端 staleFor 判断要不要先问，最终以 stale 为准 */
  async function pickModel(profileId, model) {
    const prof = profiles().find(p => p.id === profileId);
    if (!prof || prof.missing) return;
    const cur = state.cur;
    if (cur && cur.busy) return; // 芯片 hold 着，这里再兜一道
    const empty = !cur || !(cur.items || []).length;
    // 认会话开的时候那一份配置的编号：自定义接口可以有几份，服务商种类一样不等于同一家；
    // 目标模型 tools===false 不先问（后端以实际测试为准），而仅建议会话换了模型会清空已测能力、需开新会话
    const sameHome = !!cur && prof.id === cur.profile;
    const targetModel = model ? model.id : prof.model;
    const changedModel = !!cur && !!targetModel && targetModel !== cur.sessionModel;
    const claude = prof.protocol === "anthropic" && changedModel;
    const adviceChanged = !!cur?.adviceOnly && changedModel;
    const visionOk = !(cur && cur.images > 0) || !model || model.vision !== false;
    const direct = empty || (sameHome && !claude && !adviceChanged && visionOk);

    if (!direct) {
      const ans = await confirm({
        title: "切换服务商并新建会话",
        body: "将切换至所选服务商并新建会话，当前会话保留在会话记录中。",
        okText: "切换并新建",
        cancelText: "取消",
      });
      if (ans !== "ok") return;
    }
    try {
      const body = { id: prof.id, model: model ? model.id : prof.model, activate: true };
      if (prof.rev) body.rev = prof.rev;
      const view = await api.put("/api/ai/profiles", body);
      if (view) state.settings = view;
      if (!direct) {
        // 确认过的：切换并用同一台服务器新建会话
        await act.createNewSession((cur && cur.inst) || "", { keepDraft: true });
      } else {
        await act.refreshCurState();
      }
    } catch (e) {
      toastErr("切换模型失败", e);
    }
  }

  // ---- 服务器浮层 ----
  async function openServerPicker(anchor) {
    const cur = state.cur;
    if (!cur) return;
    let list = [];
    try { list = (await servers.load()) || []; } catch { list = []; }
    const curInst = cur.inst || "";
    const items = [
      { label: "不指定服务器", checked: !curInst, onSelect: () => pickServer("") },
      ...(list.length ? [{ sep: true }, { header: "关联服务器" }] : []),
      ...list.map(i => ({
        label: i.name,
        sub: `${i.core || ""} ${i.mc || ""}`.trim(),
        checked: i.name === curInst,
        onSelect: () => pickServer(i.name),
      })),
    ];
    openMenu(anchor, items, { align: "left", minWidth: 220 });
  }

  async function pickServer(inst) {
    const cur = state.cur;
    if (!cur || (cur.inst || "") === inst) return;
    const empty = !(cur.items || []).length;
    if (!empty) {
      const ans = await confirm({
        title: "切换服务器并新建会话",
        body: `将关联至${inst ? `「${inst}」` : "不指定服务器"}并新建会话，当前会话保留在会话记录中。`,
        okText: "切换并新建",
        cancelText: "取消",
      });
      if (ans !== "ok") return;
      await act.createNewSession(inst, { keepDraft: true });
      return;
    }
    // 空会话直接换：用新服务器重建这个空会话，再删掉旧的，不留下多余的空会话
    await act.replaceEmptySession(inst);
  }

  // ---- 思考深度浮层（只有走 Claude 协议的那一家才有）----
  function openEffortPicker(anchor) {
    const info = chipInfo();
    if (!info.canManage) return;
    const ap = activeProfile();
    if (!ap) return;
    const cur = info.effort || "";
    openMenu(anchor, EFFORTS.map(([v, label]) => ({
      label,
      checked: v === cur,
      onSelect: () => pickEffort(v),
    })), { align: "left", minWidth: 160 });
  }

  async function pickEffort(effort) {
    const ap = activeProfile();
    if (!ap || (ap.effort || "") === effort) return;
    try {
      const body = { id: ap.id, effort };
      if (ap.rev) body.rev = ap.rev;
      const view = await api.put("/api/ai/profiles", body);
      if (view) state.settings = view;
      await act.refreshCurState();
    } catch (e) {
      toastErr("修改思考深度失败", e);
    }
  }

  return { chipInfo, openModelPicker, openServerPicker, openEffortPicker, openConnect, closePop };
}
