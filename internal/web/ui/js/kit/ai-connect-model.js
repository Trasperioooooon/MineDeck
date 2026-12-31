// 连接 AI 服务商弹窗的「选模型」一步（从 kit/ai-connect.js 拆出，保持主文件简短）。

import { h } from "../core/dom.js";
import { icon } from "../lib/icons.js";
import { createField } from "./field.js";

/** 把 /api/ai/models 返回的条目统一成带 id 的对象列表。 */
export function normalizeModels(list) {
  return (Array.isArray(list) ? list : [])
    .map(x => (typeof x === "string" ? { id: x } : x))
    .filter(m => m && m.id);
}

/** 模型的能力一行：能调用工具（可管理服务器）、只能提供建议、能力未知，外加能不能看图。model 是 /api/ai/models 里的一条。 */
export function modelAbility(model) {
  const m = model || {};
  const ab = h("span", { class: "aic-ab" });
  if (m.tools === true) ab.append(h("span", { class: "aic-ab-ico", "data-tip": "可管理服务器", html: icon("server") }));
  else if (m.tools === false) ab.append(h("em", { class: "w", text: "只能提供建议" }));
  else ab.append(h("em", { text: "能力未知" }));
  if (m.vision === true) ab.append(h("span", { class: "aic-ab-ico", "data-tip": "可查看图片", html: icon("image") }));
  return ab;
}

function priceText(m, preset) {
  const pr = m.price;
  if (pr && (pr.input != null || pr.output != null)) {
    const sym = pr.currency === "CNY" ? "¥" : "$";
    const fmt = x => String(Math.round((Number(x) || 0) * 10000) / 10000);
    return `${sym}${fmt(pr.input)} / ${sym}${fmt(pr.output)}`;
  }
  return preset && preset.local ? "本机" : "单价未知";
}

/**
 * 构建选模型一步的内容区。
 *   models   规范化后的模型列表
 *   source   "live" | "preset"；preset 时即使模型很少也显示搜索框，方便直接填写模型名
 *   curModel 当前已选模型名
 *   preset   当前服务商预设（可能只有 { id, name }）
 *   msg      后端给出的 warning 说明，有列表时才显示
 *   errNode  错误块节点（可为空）
 *   onPick(modelId)     点选模型或回车确认手填模型时调用
 *   onManualEnter()     空列表手填输入框回车时调用
 *   onPaint()           列表重画后同步滚动条
 * 返回 { contentEl, searchField, manualField, markTesting(modelId) }。
 * markTesting 在点选以后调：选中底移到那一行，单价换成转圈的「正在测试…」。测试结束时这一步整个重画或弹窗关闭，不用再撤掉。
 */
export function buildModelStep({
  models = [],
  source = "live",
  curModel = "",
  preset = null,
  msg = "",
  errNode = null,
  onPick,
  onManualEnter,
  onPaint,
} = {}) {
  const nodes = [];
  let searchField = null;
  let manualField = null;

  if (models.length) {
    const list = h("div", { class: "aic-list" });
    const rowOf = new Map(); // 模型名 → 眼下列表里的那一行
    const typed = () => (searchField ? searchField.value.trim() : "");
    const matches = () => models.filter(m => String(m.id).toLowerCase().includes(typed().toLowerCase()));
    const paint = () => {
      const raw = typed();
      const shown = matches();
      const rows = shown
        .map(m => h("button", {
          type: "button",
          class: "aic-r aic-r-mono" + (m.id === curModel ? " on" : ""),
          onclick: () => onPick(m.id),
        },
          h("span", { class: "nm", text: m.id }),
          modelAbility(m),
          h("span", { class: "pr", "data-tip": "每百万 token，输入 / 输出", text: priceText(m, preset) }),
        ));
      // 搜索框里的字和列表里哪个模型都不完全一样时，末尾给一行直接用它
      if (raw && !models.some(m => m.id === raw)) {
        rows.push(h("button", {
          type: "button",
          class: "aic-r aic-r-mono aic-r-custom",
          onclick: () => onPick(raw),
        }, h("span", { class: "nm", text: `使用 ${raw}` })));
      }
      list.replaceChildren(...rows);
      rowOf.clear();
      rows.forEach((r, i) => rowOf.set(i < shown.length ? shown[i].id : raw, r));
      if (typeof onPaint === "function") onPaint();
    };

    const isPreset = source === "preset";
    if (isPreset || models.length > 8) {
      const ph = isPreset ? "搜索或填写模型名" : "搜索模型";
      searchField = createField({
        variant: "search",
        placeholder: ph,
        ariaLabel: ph,
        debounce: 0,
        onInput: () => paint(),
        // 只打了一半就回车：选筛出来的第一个，不把半个名字存成模型。一个都对不上才用打的字
        onEnter: () => {
          const raw = typed();
          if (!raw) return;
          const hits = matches();
          onPick((hits.find(m => m.id === raw) || hits[0] || { id: raw }).id);
        },
      });
      nodes.push(searchField.el);
    }
    nodes.push(list);
    if (msg) nodes.push(h("div", { class: "aic-note", text: msg }));
    if (errNode) nodes.push(errNode);
    const contentEl = h("div", { class: "aic-form" }, nodes);
    paint();
    const markTesting = id => {
      const row = rowOf.get(id);
      if (!row) return;
      for (const r of rowOf.values()) r.classList.toggle("on", r === row);
      row.querySelector(".pr")?.remove();
      row.append(h("span", { class: "nt" }, h("span", { html: icon("spinner", "k-spin") }).firstElementChild, h("span", { text: "正在测试…" })));
      row.scrollIntoView({ block: "nearest" }); // 在搜索框里回车选中的那一行可能在看不见的地方
    };
    return { contentEl, searchField, manualField, markTesting };
  }

  // 服务商没有返回模型列表：一个输入框手填
  manualField = createField({
    label: "未获取到模型列表，请填写模型名",
    value: curModel,
    placeholder: "模型名",
    mono: true,
    ariaLabel: "模型名",
    onEnter: () => { if (typeof onManualEnter === "function") onManualEnter(); },
  });
  manualField.input.setAttribute("aria-label", "模型名");
  nodes.push(manualField.el); // 标签已经说明没有列表，后端的 msg 说的是同一件事，不再写
  if (errNode) nodes.push(errNode);
  return { contentEl: h("div", { class: "aic-form" }, nodes), searchField, manualField, markTesting: () => {} }; // 没有列表：「完成」键上写着进度
}
