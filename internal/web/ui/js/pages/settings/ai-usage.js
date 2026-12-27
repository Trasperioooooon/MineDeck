// 设置 → AI → 用量与权限（#/settings/ai/usage）。
// 左栏：今日/本月花费、三项功能的每日上限（点数字就地改、改完即存，离开页面时正在改的那一个照样存上）、
// 「单价」键打开弹窗（公开价格的更新日期与刷新、自填单价的列表与删除、添加沿用原来的表单）；
// 右栏：AI 助手的局域网开关、读取本机其他文件三档（仅本机可改）、会话记录清空。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { atLeast } from "../../kit/busy.js";
import { confirm, openModal } from "../../kit/confirm.js";
import { formDialog } from "../../kit/form-dialog.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { icon } from "../../lib/icons.js";
import {
  ASST_HEAD_TIP, FEATS, LOCAL_ONLY, PRICE_HEAD_TIP, QUOTA_HEAD_TIP, READ_ALWAYS_BODY, READ_OPTS, readTip,
  canManageOf, fmtCost, fmtTokens, isHeadless, makeIcon, onPlatformChange, priceLineText, quotaErr, sumCost,
} from "./ai-shared.js";

export function mount(ctx) {
  let alive = true;
  let view = null;
  let canManage = true;
  let local = true;
  let sessionCount = 0;
  let priceBusy = false;
  let paintPriceDialog = () => {}; // 眼下开着的单价弹窗怎么重画
  // 正在就地改的上限：{ id, input, initVal }，改完即存；同一项的保存共用同一个进行中的 Promise
  let editing = null;
  const savingQuota = new Map();

  // 编辑用精确值（最多四位小数，去掉末尾多余的 0），免得原样失焦把 12345 改成 12000 或把小于 500 改成不限
  const formatEditLimit = limit => (limit ? (limit / 10000).toFixed(4).replace(/\.?0+$/, "") : "");

  // ---- 骨架 ----
  const costToday = h("b");
  const costMonth = h("span");
  const costLine = h("div", { class: "sau-cost" }, h("span", { text: "今日约" }), costToday, costMonth);
  const quotaRows = new Map(); // id → { row, useSpan, limSpan, bar, barFill }
  const quotaBox = h("div", { class: "sau-qs" });
  const priceVal = h("span", { class: "sau-v" });
  const priceBtn = h("button", {
    type: "button", class: "k-btn-ico", "aria-label": "单价", "data-tip": "公开价格与自填单价", html: icon("pencil"),
  });
  const priceRow = h("div", { class: "sau-kv" },
    h("span", { class: "sau-k", "data-tip": PRICE_HEAD_TIP, text: "单价" }), h("span", { class: "sau-sp" }), priceVal, priceBtn);
  const leftCol = h("section", { class: "sau-col sau-m", "aria-label": "用量" },
    h("div", { class: "sau-sh" }, h("span", { "data-tip": QUOTA_HEAD_TIP, text: "用量" })),
    costLine,
    quotaBox,
    priceRow,
  );

  const lanSw = createSwitch({
    label: "局域网可用 AI 助手",
    tip: "允许局域网登录的设备（如手机）使用 AI 助手，与本机共用每日额度；确认卡片由对应设备用户自行确认。关闭后，局域网界面不显示 AI 助手入口。",
    onChange: next => ctx.run(() => saveLan(next)),
  });
  const readSeg = createSeg({
    options: READ_OPTS.map(o => [o.value, o.label]),
    value: "ask",
    label: "读取本机其他文件",
    onChange: (next, prev) => ctx.run(() => saveReadFiles(next, prev)),
  });
  const readField = h("div", { class: "sau-f sau-rd" },
    h("div", { class: "sau-lb" }, h("span", { class: "sau-lt", "data-tip": readTip(), text: "读取本机其他文件" })),
    readSeg.el,
  );
  const sessVal = h("span", { class: "sau-v" });
  const sessBtn = h("button", { type: "button", class: "k-btn k-btn-chip k-btn-sdg", text: "清空" });
  const sessRow = h("div", { class: "sau-kv" },
    h("span", { class: "sau-k", "data-tip": "本机保留最近 20 个会话记录；清空后无法恢复。", text: "会话记录" }),
    h("span", { class: "sau-sp" }),
    sessVal,
    sessBtn,
  );
  const rightCol = h("section", { class: "sau-col sau-r", "aria-label": "AI 助手" },
    h("div", { class: "sau-sh" }, h("span", { "data-tip": ASST_HEAD_TIP, text: "AI 助手" })),
    h("div", { class: "sau-sw" }, lanSw.el),
    readField,
    sessRow,
  );

  const root = h("div", { class: "sau" }, leftCol, rightCol);
  ctx.el.replaceChildren(root);
  quotaBox.replaceChildren(skeletonRows({ count: 3 }));

  priceBtn.addEventListener("click", () => { if (canManage && view) ctx.run(openPriceDialog); });
  sessBtn.addEventListener("click", () => ctx.run(clearSessions));

  // ---- 数据 ----
  function absorb(v) {
    if (!v || typeof v !== "object") return;
    view = v;
    canManage = canManageOf(v);
    local = v.local !== false && (appInfo.value ? appInfo.value.local !== false : local);
    paintAll();
  }

  const quotaOf = id => {
    const q = (view && view.quota) || {};
    const n = Number(q[id]) || 0;
    return n > 0 ? n : 0;
  };

  function paintAll() {
    paintCost();
    paintQuota();
    paintPrice();
    paintAssistant();
  }

  function paintCost() {
    const today = (view && view.today) || {};
    const month = (view && view.month) || {};
    const t = fmtCost(sumCost(today));
    const m = fmtCost(sumCost(month));
    costToday.textContent = t || "—";
    setTip(costToday, t ? "按单价估算，以服务商账单为准" : "");
    costMonth.textContent = m ? `本月约 ${m}` : "";
  }

  // ---- 每日上限：点数字就地改，改完即存 ----
  function paintQuota() {
    if (!view) return;
    if (!quotaRows.size) {
      for (const f of FEATS) quotaRows.set(f.id, buildQuotaRow(f));
      quotaBox.replaceChildren(...[...quotaRows.values()].map(r => r.row));
    }
    for (const f of FEATS) paintQuotaRow(f.id);
  }

  function buildQuotaRow(f) {
    const useSpan = h("span", { class: "sau-use" });
    const limSpan = h("span", { class: "sau-lim", role: "button", tabindex: "0", "data-tip": "每日上限，点击修改" });
    const barFill = h("i");
    const bar = h("div", { class: "sau-bar" }, barFill);
    const row = h("div", { class: "sau-q", "data-q": f.id },
      h("div", { class: "sau-ln" },
        h("span", { class: "sau-name", "data-tip": f.tip, text: f.name }),
        useSpan,
        h("span", { class: "sau-of", text: "/" }),
        limSpan,
      ),
      bar,
    );
    const startEdit = () => {
      if (!canManage || editing) return;
      beginEdit(f.id);
    };
    limSpan.addEventListener("click", startEdit);
    limSpan.addEventListener("keydown", e => {
      if (e.key === "Enter" || e.key === " ") { e.preventDefault(); startEdit(); }
    });
    return { row, useSpan, limSpan, bar, barFill };
  }

  function paintQuotaRow(id) {
    const r = quotaRows.get(id);
    if (!r || !view) return;
    const tObj = (view.today && view.today[id]) || {};
    const mObj = (view.month && view.month[id]) || {};
    const limit = quotaOf(id);
    const used = Number(tObj.tokens) || 0;
    const tTok = fmtTokens(used);
    const mTok = fmtTokens(mObj.tokens);
    const tCost = fmtCost(tObj.cost);
    const mCost = fmtCost(mObj.cost);
    r.useSpan.textContent = tTok;
    setTip(r.useSpan, `今日已用 ${tTok} token${tCost ? `（${tCost}）` : ""} · 本月 ${mTok} token${mCost ? `（${mCost}）` : ""}`);
    if (editing && editing.id === id) return; // 正在改，不动它
    r.limSpan.textContent = limit ? `${Math.round(limit / 1000) / 10} 万` : "不限";
    r.limSpan.classList.toggle("is-off", !canManage);
    if (!canManage) setTip(r.limSpan, LOCAL_ONLY());
    else setTip(r.limSpan, "每日上限，点击修改");
    const frac = limit ? Math.min(1, used / limit) : 0;
    r.barFill.style.transform = `scaleX(${frac})`;
    r.bar.classList.toggle("full", frac >= 1);
    r.bar.style.visibility = limit ? "" : "hidden";
  }

  function beginEdit(id) {
    const r = quotaRows.get(id);
    if (!r) return;
    const limit = quotaOf(id);
    const initVal = formatEditLimit(limit);
    const input = h("input", {
      type: "text",
      class: "sau-lim-input",
      value: initVal,
      placeholder: "不限",
      inputmode: "decimal",
      autocomplete: "off",
      "aria-label": "每日上限（万 token，留空为不限）",
    });
    editing = { id, input, initVal };
    r.limSpan.replaceChildren(input);
    r.limSpan.classList.add("is-editing");
    input.focus();
    input.select();
    let done = false;
    const finish = async (commit, opts) => {
      if (done) return;
      if (!commit) {
        if (savingQuota.has(id)) return;
        done = true;
        cancelEdit();
        return;
      }
      const ended = await commitEdit(opts);
      if (ended !== false) done = true; // 校验没通过返回 false：留在编辑态，还能改了再试
    };
    input.addEventListener("keydown", e => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Enter") { e.preventDefault(); finish(true); }
      else if (e.key === "Escape") { e.preventDefault(); finish(false); }
    });
    input.addEventListener("blur", () => { finish(true, { refocus: false }); });
    input.addEventListener("input", () => {
      const err = quotaErr(input.value);
      input.classList.toggle("is-bad", !!err);
      setTip(input, err ? err[1] : "");
    });
  }

  function endEdit() {
    if (!editing) return;
    const r = quotaRows.get(editing.id);
    const id = editing.id;
    editing = null;
    if (r) {
      r.limSpan.classList.remove("is-editing");
      r.limSpan.replaceChildren();
    }
    paintQuotaRow(id);
  }

  function cancelEdit() {
    endEdit();
  }

  // 改完即存；返回 true 表示存上了（或没什么可存）。同一项的保存共用同一个进行中的 Promise
  function commitEdit({ refocus = true } = {}) {
    if (!editing) return Promise.resolve(true);
    const { id, input, initVal } = editing;
    if (savingQuota.has(id)) return savingQuota.get(id);
    const raw = input.value.trim();
    const err = quotaErr(raw);
    if (err) {
      input.classList.add("is-bad");
      setTip(input, err[1]);
      shake(input);
      if (refocus) input.focus();
      return Promise.resolve(false);
    }
    const limit = quotaOf(id);
    if (raw === initVal) { endEdit(); return Promise.resolve(true); }
    const tokens = raw === "" ? 0 : Math.round(Number(raw) * 10000);
    if (tokens === limit || !canManage) { endEdit(); return Promise.resolve(true); }
    input.readOnly = true;
    const p = (async () => {
      try {
        const v = await ctx.api.put("/api/ai/quota", { [id]: tokens });
        if (!alive) return true;
        if (editing && editing.id === id) endEdit();
        absorb(v);
        return true;
      } catch (e) {
        if (alive && editing && editing.id === id) input.readOnly = false;
        if (!isLeft(e)) toastErr("保存每日额度失败", e);
        return false;
      } finally {
        if (savingQuota.get(id) === p) savingQuota.delete(id);
      }
    })();
    savingQuota.set(id, p);
    return p;
  }

  // 离开前拦：正在改或正在存的上限算一项没保存；选「保存」就共用同一个保存流程
  ctx.guard({
    dirty: () => (editing && (savingQuota.has(editing.id) || editing.input.value.trim() !== editing.initVal) ? 1 : 0),
    save: () => commitEdit(),
    discard: () => { cancelEdit(); },
  });

  // ---- 单价弹窗 ----
  function paintPrice() {
    if (!view) return;
    const p = (view.profiles || []).find(x => x.id === view.active) || null;
    const model = p ? p.model : "";
    const mp = view.modelPrice;
    let text = "";
    if (model && mp) {
      if (mp.local) text = "本机模型，不计费";
      else if (mp.found) text = priceLineText(mp);
      else text = "公开价格未收录，可自填";
    } else if (model) {
      text = "公开价格未下载";
    }
    const custom = (view.customPrices || []).find(c => c.model === model);
    if (custom) text = priceLineText(custom) + "（自填）";
    priceVal.textContent = text;
    priceVal.classList.toggle("is-off", !canManage);
    if (!canManage) { setIdle(priceBtn, false); setHold(priceBtn, LOCAL_ONLY()); }
    else { setHold(priceBtn, ""); setIdle(priceBtn, false); setTip(priceBtn, "公开价格与自填单价"); }
  }

  async function openPriceDialog() {
    const { api: dlg } = openModal({
      title: "单价",
      width: 520,
      extra: h("div"), // 占位：extra 空着会被 openModal 从 DOM 拿掉，内容要留着重画
      buttons: [{ key: "close", label: "关闭" }],
      cancelValue: "close",
    });
    const render = () => {
      if (!view || dlg.closed) return;
      const p = (view.profiles || []).find(x => x.id === view.active) || null;
      const model = p ? p.model : "";
      const need = !!view.priceNeeded;
      const meta = view.prices || {};
      const srcText = !need
        ? (p && presetLocal(p) ? "本机模型不计费，不下载公开价格" : "配置付费服务商后自动下载公开价格")
        : priceBusy
          ? "正在下载公开价格…"
          : meta.updated
            ? `公开价格 · ${meta.updated} 更新 · ${(meta.count || 0).toLocaleString("en-US")} 个模型`
            : "公开价格尚未下载";
      const refreshBtn = h("button", {
        type: "button", class: "k-btn-ico", "aria-label": "刷新价格数据", "data-tip": "刷新价格数据", html: icon("refresh", priceBusy ? "k-spin" : ""),
        "aria-busy": priceBusy ? "true" : undefined,
      });
      refreshBtn.addEventListener("click", () => ctx.run(refreshPrices));
      if (!canManage || !need || priceBusy) setHold(refreshBtn, !canManage ? LOCAL_ONLY() : priceBusy ? "正在刷新…" : "当前无需下载公开价格");
      const mp = view.modelPrice;
      let mpText = "";
      if (model && mp && !(view.customPrices || []).some(c => c.model === model)) {
        if (mp.local) mpText = "当前模型：本机模型，不计费";
        else if (mp.found) mpText = `当前模型公开价：${priceLineText(mp)}`;
        else mpText = `未找到 ${model} 的公开价格，仅统计 token 用量，可在下方自填单价`;
      }
      const list = (view.customPrices || []).map(c => {
        const delBtn = h("button", {
          type: "button", class: "k-btn-ico", "aria-label": `删除 ${c.model} 的自填单价`, "data-tip": "删除", html: icon("x"),
        });
        delBtn.addEventListener("click", () => ctx.run(() => deletePrice(c.model)));
        if (!canManage) setHold(delBtn, LOCAL_ONLY());
        return h("div", { class: "sau-pr" + (c.model === model ? " is-cur" : "") },
          h("span", { class: "sau-pm", text: c.model }),
          c.model === model ? h("span", { class: "sau-ptag", text: "当前" }) : null,
          h("span", { class: "sau-pp", text: priceLineText(c) }),
          delBtn,
        );
      });
      const addBtn = h("button", { type: "button", class: "k-btn k-btn-chip" }, makeIcon("plus"), h("span", { text: "自填单价" }));
      addBtn.addEventListener("click", () => ctx.run(() => openAddPrice(() => render())));
      if (!canManage) setHold(addBtn, LOCAL_ONLY());
      dlg.extra.replaceChildren(...[
        h("div", { class: "sau-pd-src" },
          h("span", { class: "sau-pd-srct", "data-tip": need ? "按公开价格估算，每 7 天自动刷新一次" : "", text: srcText }),
          refreshBtn,
        ),
        mpText ? h("div", { class: "sau-pd-mp", text: mpText }) : null,
        list.length ? h("div", { class: "sau-pd-list" }, list) : null,
        h("div", { class: "sau-pd-acts" }, addBtn),
      ].filter(Boolean));
    };
    const presetLocal = p => {
      const preset = (view.presets || []).find(x => x.id === (p && p.preset));
      return !!(preset && preset.local);
    };
    const refreshPrices = async () => {
      if (!canManage || priceBusy || !view.priceNeeded) return;
      priceBusy = true;
      render();
      try {
        // 数据一到就生效，只是键多转一会儿。等转够了才用的话，这中间删掉的单价会被这份旧的盖回来
        await ctx.wait(atLeast(ctx.api.post("/api/ai/prices/refresh", {}).then(v => { if (alive) absorb(v); })));
      } catch (e) {
        if (!isLeft(e)) toastErr("刷新价格数据失败", e);
      } finally {
        priceBusy = false;
        if (alive) paintPriceDialog();
      }
    };
    const deletePrice = async model => {
      if (!canManage) return;
      try {
        const v = await ctx.api.put("/api/ai/prices", { removePrices: [model] });
        if (!alive) return;
        absorb(v);
        render();
      } catch (e) {
        if (!isLeft(e)) toastErr("删除自填单价失败", e);
      }
    };
    paintPriceDialog = render;
    render();
  }

  // 添加自填单价：沿用原来的表单与按条增加的接口
  async function openAddPrice(after) {
    if (!canManage || !view) return;
    const p = (view.profiles || []).find(x => x.id === view.active) || null;
    const curModel = p ? p.model || "" : "";
    const mIn = h("input", { type: "text", value: curModel, placeholder: "模型名", autocomplete: "off", spellcheck: "false", "aria-label": "模型名" });
    const mMsg = h("span", { class: "sau-msg" });
    const mBox = h("label", { class: "sau-in sau-mono", "data-pf": "model" }, mIn, mMsg);
    const curSeg = createSeg({ options: [["CNY", "人民币（¥）"], ["USD", "美元（$）"]], value: "CNY", label: "币种" });
    const mkNumBox = (k, ph, aria) => {
      const inp = h("input", { type: "text", placeholder: ph, inputmode: "decimal", autocomplete: "off", spellcheck: "false", "aria-label": aria });
      const msg = h("span", { class: "sau-msg" });
      return { inp, msg, box: h("label", { class: "sau-in", "data-pf": k }, inp, msg) };
    };
    const inF = mkNumBox("in", "每百万 token", "输入单价");
    const outF = mkNumBox("out", "每百万 token", "输出单价");
    const cacheF = mkNumBox("cache", "选填", "缓存命中单价");
    const fields = [
      { name: "模型名", inp: mIn, msg: mMsg, box: mBox, req: true, num: false },
      { name: "输入单价", inp: inF.inp, msg: inF.msg, box: inF.box, req: true, num: true },
      { name: "输出单价", inp: outF.inp, msg: outF.msg, box: outF.box, req: true, num: true },
      { name: "缓存命中单价", inp: cacheF.inp, msg: cacheF.msg, box: cacheF.box, req: false, num: true },
    ];
    const checkOne = f => {
      const v = f.inp.value.trim();
      if (!f.num) return v ? null : { s: "必填", t: "请填写模型名" };
      if (v === "") return f.req ? { s: "必填", t: "请填写不小于 0 的" + f.name } : null;
      return Number(v) >= 0 ? null : { s: "无效", t: f.name + "需为不小于 0 的数值", fmt: true };
    };
    const content = h("div", { class: "sau-pform" },
      h("div", { class: "sau-f" }, h("div", { class: "sau-lb" }, h("span", { text: "模型名" })), mBox),
      h("div", { class: "sau-f" }, h("div", { class: "sau-lb" }, h("span", { "data-tip": "不做汇率换算，人民币与美元分别合计", text: "币种" })), curSeg.el),
      h("div", { class: "sau-p3" },
        h("div", { class: "sau-f" }, h("div", { class: "sau-lb" }, h("span", { "data-tip": "每百万 token", text: "输入" })), inF.box),
        h("div", { class: "sau-f" }, h("div", { class: "sau-lb" }, h("span", { "data-tip": "每百万 token", text: "输出" })), outF.box),
        h("div", { class: "sau-f" }, h("div", { class: "sau-lb" }, h("span", { "data-tip": "每百万 token；选填", text: "缓存命中" })), cacheF.box),
      ),
    );
    let saved = null;
    await formDialog({
      title: "自填单价",
      okText: "添加",
      cancelText: "取消",
      width: 460,
      content,
      focusEl: () => (curModel ? inF.inp : mIn),
      onMount: api => {
        const syncHold = () => {
          const firstErr = fields.map(checkOne).find(Boolean);
          api.setSubmitHold(firstErr ? firstErr.t : "");
        };
        for (const f of fields) {
          f.inp.addEventListener("input", () => {
            const e = checkOne(f);
            const show = !!(e && e.fmt);
            f.box.classList.toggle("is-bad", show);
            f.msg.textContent = show ? e.s : "";
            setTip(f.msg, show ? e.t : "");
            syncHold();
          });
        }
        syncHold();
      },
      validate: () => {
        for (const f of fields) {
          const e = checkOne(f);
          if (e) {
            f.box.classList.add("is-bad");
            f.msg.textContent = e.s;
            setTip(f.msg, e.t);
            shake(f.box);
            f.inp.focus();
            return false;
          }
        }
        return true;
      },
      onSubmit: async () => {
        const item = {
          model: mIn.value.trim(),
          currency: curSeg.value,
          input: Number(inF.inp.value.trim()),
          output: Number(outF.inp.value.trim()),
        };
        if (cacheF.inp.value.trim() !== "") item.cacheRead = Number(cacheF.inp.value.trim());
        const v = await ctx.api.put("/api/ai/prices", { addPrices: [item] });
        if (alive) { saved = v; absorb(v); }
        return true;
      },
    });
    curSeg.destroy();
    if (saved && typeof after === "function") after();
  }

  // ---- 右栏：AI 助手 ----
  function paintAssistant() {
    if (!view) return;
    lanSw.setChecked(!!view.lanAssistant, { silent: true });
    lanSw.setDisabled(!canManage, canManage ? "" : LOCAL_ONLY());
    const headless = isHeadless();
    readField.hidden = headless;
    readSeg.setValue(view.readFiles || "ask", { silent: true, animate: false });
    // 仅本机可改：局域网设备上灰掉并说明
    readSeg.setDisabled(!local);
    setTip(readSeg.el, local ? "" : "仅本机可改：局域网设备和外部 AI 工具不能读取本机其他文件");
    sessVal.textContent = sessionCount > 0 ? `${sessionCount} 个会话` : "暂无会话";
    if (!canManage) { setIdle(sessBtn, false); setHold(sessBtn, LOCAL_ONLY()); }
    else if (sessionCount <= 0) { setHold(sessBtn, ""); setIdle(sessBtn, true, "暂无会话记录"); }
    else { setHold(sessBtn, ""); setIdle(sessBtn, false); setTip(sessBtn, `清空全部 ${sessionCount} 个会话记录`); }
  }

  async function saveLan(next) {
    if (!canManage) { lanSw.setChecked(!!(view && view.lanAssistant), { silent: true }); return; }
    try {
      const v = await ctx.api.put("/api/ai/assistant", { lan: next });
      if (!alive) return;
      absorb(v);
    } catch (e) {
      lanSw.setChecked(!!(view && view.lanAssistant), { silent: true });
      if (!isLeft(e)) toastErr("保存局域网 AI 助手开关失败", e);
    }
  }

  async function saveReadFiles(next, prev) {
    if (!local || !view || next === view.readFiles) return;
    if (next === "always") {
      readSeg.setValue(prev, { silent: true, animate: false });
      const ans = await confirm({
        icon: "lock",
        danger: true,
        title: "总是允许 AI 读取本机文件？",
        body: READ_ALWAYS_BODY,
        okText: "总是允许",
      });
      if (ans !== "ok" || !alive) return;
      readSeg.setValue("always", { silent: true, animate: true });
    }
    try {
      const v = await ctx.api.put("/api/ai/read-files", { mode: next });
      if (!alive) return;
      absorb(v);
    } catch (e) {
      readSeg.setValue(view ? view.readFiles || "ask" : "ask", { silent: true, animate: true });
      if (!isLeft(e)) toastErr("保存读取本机文件权限失败", e);
    }
  }

  async function clearSessions() {
    if (!canManage || sessionCount <= 0) return;
    const ans = await confirm({
      icon: "trash",
      danger: true,
      title: "清空全部会话？",
      body: "将删除本机保存的全部 AI 助手会话记录（含局域网设备创建的会话），删除后无法恢复。",
      okText: "清空",
    });
    if (ans !== "ok" || !alive) return;
    try {
      await ctx.api.del("/api/assistant/sessions");
      if (!alive) return;
      sessionCount = 0;
      paintAssistant();
    } catch (e) {
      if (!isLeft(e)) toastErr("清空会话记录失败", e);
    }
  }

  onPlatformChange(ctx, () => {
    setTip(readField.querySelector(".sau-lt"), readTip());
    readField.hidden = isHeadless();
    if (view && !canManage) paintAll();
  });

  // ---- 首次载入 ----
  ctx.run(async () => {
    await appInfo.load().catch(() => {});
    canManage = canManageOf(null);
    local = appInfo.value ? appInfo.value.local !== false : local;
    try {
      const all = await Promise.all([
        ctx.api.get("/api/ai/settings"),
        ctx.api.get("/api/assistant/sessions").catch(() => null),
      ]);
      if (!alive) return;
      if (Array.isArray(all[1])) sessionCount = all[1].length;
      absorb(all[0]);
    } catch (e) {
      if (!alive || isLeft(e)) return;
      quotaBox.replaceChildren(errorState("读取 AI 设置失败", e, { onRetry: () => ctx.run(reload) }));
    }
  });

  async function reload() {
    quotaBox.replaceChildren(skeletonRows({ count: 3 }));
    try {
      const v = await ctx.api.get("/api/ai/settings");
      if (!alive) return;
      absorb(v);
    } catch (e) {
      if (!alive || isLeft(e)) return;
      quotaBox.replaceChildren(errorState("读取 AI 设置失败", e, { onRetry: () => ctx.run(reload) }));
    }
  }

  return {
    unmount() {
      // 离开页面时正在改且尚未开始保存的那一项补发一次；已经在途的共用原 Promise，不重复发
      if (editing && !savingQuota.has(editing.id)) {
        void commitEdit({ refocus: false });
      }
      alive = false;
      editing = null;
      readSeg.destroy();
    },
  };
}
