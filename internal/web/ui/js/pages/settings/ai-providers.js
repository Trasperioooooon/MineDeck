// 设置 → AI → 服务商（#/settings/ai）。一家一行：标出「使用中」，别的点「使用」就切过去；
// 右上角「连接服务商」走三步弹窗（kit/ai-connect.js）；更换模型、更换 Key、测试、移除收进 ⋯ 菜单。
// 启用、移除、更换以后只动变了的那一行，不整页重画（MASTER 第 0 节）。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { confirm } from "../../kit/confirm.js";
import { openAiConnect, providerLogo, providerName, hostOf } from "../../kit/ai-connect.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { removeRow } from "../../kit/swap.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { icon } from "../../lib/icons.js";
import {
  LOCAL_ONLY, PRIVACY_TIP, canManageOf, fmtCost, makeIcon, onPlatformChange, sumCost,
} from "./ai-shared.js";

// 测试连接的结论按能力分三种说（同原来页面的口径）
const CAP_TEXT = {
  multi: "支持连续调用工具",
  single: "能调用工具，交回结果后第二轮失败",
  none: "不支持工具调用，只能提供建议",
};
const TEST_HOLD_MS = 3500; // 测试结论在行上停留多久

export function mount(ctx) {
  let alive = true;
  let view = null;          // GET /api/ai/settings 的结果
  let canManage = true;
  let loadErr = null;
  let connectDlg = null;
  let confirmDlg = null;
  const rows = new Map();   // id → { el }，换了只动变了的行
  const testing = new Map(); // id → { text, busy, isErr, rev, model, timer }，正在测试、刚测完的那几行

  // ---- 骨架 ----
  const addBtn = h("button", { type: "button", class: "k-btn k-btn-pri sap-add" }, makeIcon("plus"), h("span", { text: "连接服务商" }));
  const head = h("div", { class: "sap-h" },
    h("span", { class: "sap-t", text: "AI 服务商" }),
    h("span", { class: "sap-hi", "data-tip": PRIVACY_TIP, html: icon("lock") }),
    h("span", { class: "sap-sp" }),
    addBtn,
  );
  const listEl = h("div", { class: "sap-list" });
  const bodyEl = h("div", { class: "sap-body" }, listEl);
  const root = h("div", { class: "sap" },
    h("section", { class: "sap-col", "aria-label": "AI 服务商" }, head, bodyEl),
  );
  ctx.el.replaceChildren(root);
  const vscroll = attachVScroll(listEl, { fade: true });

  addBtn.addEventListener("click", () => {
    if (!canManage || !view) return;
    openConnect();
  });

  function openConnect(id = "", step = "") {
    if (connectDlg) connectDlg.close();
    connectDlg = openAiConnect({
      api: ctx.api,
      settings: view,
      id,
      step,
      onChange: v => { if (alive) absorb(v); },
      onDone: v => ctx.run(async () => {
        absorb(v);
        await appInfo.refresh().catch(() => {});
      }),
    });
  }

  // ---- 数据 ----
  function absorb(v) {
    if (!v || typeof v !== "object") return;
    view = v;
    canManage = canManageOf(v);
    // 这一家的配置已经变了或被移除了：把按旧配置挂着的测试状态收掉
    for (const [tid, t] of [...testing]) {
      const cur = profileOf(tid);
      if (!cur || (cur.rev || "") !== t.rev || (cur.model || "") !== t.model) {
        if (t.timer) clearTimeout(t.timer);
        testing.delete(tid);
      }
    }
    paintHead();
    paintRows();
  }

  function profileOf(id) {
    return (view && Array.isArray(view.profiles) ? view.profiles : []).find(p => p.id === id) || null;
  }
  const presets = () => (view && Array.isArray(view.presets) ? view.presets : []);
  const presetOf = pid => presets().find(p => p.id === pid) || null;

  // ---- 表头 ----
  function paintHead() {
    const empty = !view || !Array.isArray(view.profiles) || view.profiles.length === 0;
    addBtn.hidden = empty;
    if (!canManage) { setIdle(addBtn, false); setHold(addBtn, LOCAL_ONLY()); }
    else { setHold(addBtn, ""); setIdle(addBtn, false); setTip(addBtn, "连接新的 AI 服务商"); }
  }

  // ---- 列表：只动变了的行 ----
  function paintRows() {
    if (loadErr) return;
    const list = view && Array.isArray(view.profiles) ? view.profiles : [];
    if (!view) {
      listEl.replaceChildren(skeletonRows({ count: 3 }));
      return;
    }
    if (!list.length) {
      for (const [id, r] of rows) { r.el.remove(); rows.delete(id); }
      listEl.replaceChildren(emptyEl());
      vscroll.paint();
      return;
    }
    const empty = listEl.querySelector(".sap-empty");
    if (empty) empty.remove();
    // 骨架、错误态这些占位清掉，只留行
    for (const x of [...listEl.children]) {
      if (!x.classList.contains("sap-row")) x.remove();
    }
    const seen = new Set();
    for (const p of list) {
      seen.add(p.id);
      const cur = rows.get(p.id);
      if (cur) updateRow(cur, p);
      else {
        const r = buildRow(p);
        r.el.classList.add("sap-row-in"); // 新加的一行从下面淡进来
        rows.set(p.id, r);
        listEl.append(r.el);
      }
    }
    for (const [id, r] of [...rows]) {
      if (!seen.has(id)) {
        rows.delete(id);
        removeRow(r.el, { gap: 8 });
      }
    }
    // 顺序以视图为准。位置已经对的不挪：重新插入会让进场动画再放一遍
    const live = [...listEl.children].filter(x => rows.has(x.dataset.id) && rows.get(x.dataset.id).el === x);
    if (live.some((x, i) => x.dataset.id !== list[i].id)) for (const p of list) listEl.append(rows.get(p.id).el);
    vscroll.paint();
  }

  function emptyEl() {
    const btn = h("button", { type: "button", class: "k-btn k-btn-pri" }, makeIcon("plus"), h("span", { text: "连接服务商" }));
    btn.addEventListener("click", () => { if (canManage && view) openConnect(); });
    if (!canManage) setHold(btn, LOCAL_ONLY());
    return h("div", { class: "sap-empty" },
      h("span", { class: "sap-empty-ico", html: icon("sparkle") }),
      h("b", { text: "尚未连接服务商" }),
      btn,
    );
  }

  function buildRow(p) {
    const el = h("div", { class: "sap-row", "data-id": p.id });
    const row = { el };
    updateRow(row, p);
    return row;
  }

  function updateRow(r, p) {
    const active = view && view.active === p.id;
    const t = testing.get(p.id);
    r.el.classList.toggle("on", !!active);
    r.el.dataset.id = p.id;

    // 左边：图标 + 名字 + 第二行（自定义接口的模型前面写主机名）
    const logo = providerLogo(p.preset, "l");
    const name = providerName(p, presets());
    let sub2;
    if (p.missing) {
      sub2 = h("span", { class: "sap-miss", text: p.missing });
    } else {
      const modelTxt = p.preset === "custom" && p.baseUrl ? `${hostOf(p.baseUrl)} · ${p.model || ""}` : (p.model || "");
      sub2 = h("span", { class: "sap-model" },
        h("span", { class: "sap-model-tx", text: modelTxt }),
        p.toolCapability === "none" ? h("em", { class: "sap-advice", "data-tip": "该模型不支持工具调用，不能代为操作服务器", text: "只能提供建议" }) : null,
      );
    }
    const tx = h("span", { class: "sap-tx" }, h("b", { text: name }), sub2);

    // 中间：测试的进度和结论，没在测试时写使用中那一家今天的花费（窄屏另起一行）；右边：「使用中」或「使用」键、⋯ 菜单
    const rt = h("span", { class: "sap-rt" });
    let ts = null;
    if (t) {
      ts = h("span", { class: "sap-ts" + (t.isErr ? " is-err" : ""), text: t.text });
    } else if (active) {
      const cost = fmtCost(sumCost(view.today));
      if (cost) ts = h("span", { class: "sap-ts", "data-tip": "按单价估算，以服务商账单为准", text: `今日约 ${cost}` });
    }
    if (active) {
      rt.append(h("span", { class: "sap-us" }, h("i"), h("span", { text: "使用中" })));
    } else if (!p.missing) {
      const useBtn = h("button", { type: "button", class: "k-btn k-btn-chip sap-use", text: "使用" });
      useBtn.addEventListener("click", () => ctx.run(() => useProfile(p.id)));
      if (!canManage) setHold(useBtn, LOCAL_ONLY());
      rt.append(useBtn);
    }
    const moreBtn = h("button", {
      type: "button", class: "k-btn-ico sap-more", "aria-label": "更多", "data-tip": "更多", html: icon("more"),
    });
    moreBtn.addEventListener("click", () => openRowMenu(moreBtn, p));
    if (!canManage) setHold(moreBtn, LOCAL_ONLY());
    rt.append(moreBtn);

    r.el.replaceChildren(...[logo, tx, ts, rt].filter(Boolean));
  }

  // ---- 行菜单 ----
  function openRowMenu(anchor, p) {
    const preset = presetOf(p.preset);
    const noKey = !!(preset && preset.noKey);
    const items = [
      { label: "更换模型", icon: "refresh", onSelect: () => openConnect(p.id, "model") },
      ...(!noKey ? [{ label: "更换 API Key", icon: "key", onSelect: () => openConnect(p.id, "key") }] : []),
      { label: "测试连接", icon: "bolt", onSelect: () => ctx.run(() => testProfile(p.id)) },
      { sep: true },
      { label: "移除", icon: "trash", danger: true, onSelect: () => ctx.run(() => removeProfile(p)) },
    ];
    openMenu(anchor, items, { align: "right", minWidth: 180 });
  }

  // ---- 动作 ----
  async function useProfile(id) {
    if (!canManage) return;
    try {
      const v = await ctx.api.post(`/api/ai/profiles/${encodeURIComponent(id)}/use`, {});
      if (!alive) return;
      absorb(v);
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (!isLeft(e)) toastErr("切换服务商失败", e);
    }
  }

  async function testProfile(id) {
    if (!canManage) return;
    const p = profileOf(id);
    if (!p || (testing.get(id) || {}).busy) return;
    const startRev = p.rev || "";
    const startModel = p.model || "";
    const stillSame = () => {
      const cur = profileOf(id);
      return !!cur && (cur.rev || "") === startRev && (cur.model || "") === startModel;
    };
    setTesting(id, "正在测试…", { busy: true, rev: startRev, model: startModel });
    try {
      const res = await ctx.api.post("/api/ai/test", { id });
      if (!alive || !stillSame()) return;
      // 能力标记以后端存下的为准，测完重读一次设置，不往本地对象上直接写
      const fresh = await ctx.api.get("/api/ai/settings").catch(() => null);
      if (!alive) return;
      if (fresh) absorb(fresh);
      if (!stillSame()) return;
      if (res && res.ok === false) {
        setTesting(id, res.hint || res.error || "连接测试失败", { isErr: true, rev: startRev, model: startModel });
      } else {
        const cap = CAP_TEXT[res && res.toolCapability] || (res && res.tools === "yes" ? "支持工具调用" : res && res.tools === "no" ? "不支持工具调用" : "工具能力未确认");
        const ms = res && res.latencyMs ? ` · 首次响应 ${Number(res.latencyMs).toLocaleString("en-US")} ms` : "";
        setTesting(id, `连接正常 · ${cap}${ms}`, { rev: startRev, model: startModel });
      }
    } catch (e) {
      if (!alive || isLeft(e) || !stillSame()) return;
      setTesting(id, (e && (e.hint || e.message)) || "连接测试失败", { isErr: true, rev: startRev, model: startModel });
    }
  }

  // busy 为真是还没测完，一直留着；测完的结论停留一会儿收掉
  function setTesting(id, text, { busy = false, isErr = false, rev = "", model = "" } = {}) {
    const old = testing.get(id);
    if (old && old.timer) clearTimeout(old.timer);
    const repaint = () => {
      const p = profileOf(id);
      const r = rows.get(id);
      if (p && r) updateRow(r, p);
    };
    const timer = busy ? 0 : setTimeout(() => {
      testing.delete(id);
      if (alive) repaint();
    }, TEST_HOLD_MS);
    testing.set(id, { text, busy, isErr, rev, model, timer });
    repaint();
  }

  async function removeProfile(p) {
    if (!canManage) return;
    const list = view && Array.isArray(view.profiles) ? view.profiles : [];
    const active = view && view.active === p.id;
    const name = providerName(p, presets());
    const body = active && list.length > 1
      ? "将清除该服务商的配置与 API Key，并切换至其他服务商。"
      : active
        ? "将清除该服务商的配置与 API Key，AI 功能随之停用。"
        : "将清除该服务商的配置与 API Key。";
    const dlg = confirm({
      icon: "trash",
      danger: true,
      title: `移除 ${name}？`,
      body,
      okText: "移除",
    });
    confirmDlg = dlg.api;
    const ans = await dlg;
    if (confirmDlg === dlg.api) confirmDlg = null;
    if (ans !== "ok" || !alive) return;
    try {
      const cur = profileOf(p.id) || p;
      const v = await ctx.api.del(`/api/ai/profiles/${encodeURIComponent(p.id)}` + (cur.rev ? `?rev=${encodeURIComponent(cur.rev)}` : ""));
      if (!alive) return;
      testing.delete(p.id);
      absorb(v);
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("移除服务商失败", e);
      if (!e || e.status !== 409) return;
      // 别的窗口刚改过这一家：换成新的再让用户看。重读也失败就留着原样，报错已经给了
      const v = await ctx.api.get("/api/ai/settings").catch(() => null);
      if (alive) absorb(v);
    }
  }

  onPlatformChange(ctx, () => {
    if (view && !canManage) {
      paintHead();
      paintRows();
    }
  });

  // ---- 首次载入 ----
  paintHead();
  paintRows();
  ctx.run(async () => {
    await appInfo.load().catch(() => {});
    try {
      const v = await ctx.api.get("/api/ai/settings");
      if (!alive) return;
      loadErr = null;
      absorb(v);
    } catch (e) {
      if (!alive || isLeft(e)) return;
      loadErr = e;
      listEl.replaceChildren(errorState("读取 AI 设置失败", e, { onRetry: () => ctx.run(reload) }));
    }
  });

  async function reload() {
    loadErr = null;
    listEl.replaceChildren(skeletonRows({ count: 3 }));
    try {
      const v = await ctx.api.get("/api/ai/settings");
      if (!alive) return;
      absorb(v);
    } catch (e) {
      if (!alive || isLeft(e)) return;
      loadErr = e;
      listEl.replaceChildren(errorState("读取 AI 设置失败", e, { onRetry: () => ctx.run(reload) }));
    }
  }

  return {
    unmount() {
      alive = false;
      if (connectDlg) { connectDlg.close(); connectDlg = null; }
      if (confirmDlg) { confirmDlg.close(); confirmDlg = null; }
      for (const t of testing.values()) if (t.timer) clearTimeout(t.timer);
      testing.clear();
      vscroll.destroy();
    },
  };
}
