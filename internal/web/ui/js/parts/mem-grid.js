// 内存分配网格与步进部件（C8 / B3-03）。
// 向导第三步、导入第三步、详情页「启动与内存」共用同一套渲染、拖拽、步进与硬上限规则：
// - 硬上限 = 当前可用内存按 512 MB 向下取整，最少 512 MB（运行中的服务器由后端加回自身占用）；
// - <= 32 GB 画格子（动态挑 0.5 / 1 / 2 / 4 GB 档使格数 <= 40，单格支持按比例分涂）；> 32 GB 画两块圆角矩形；
// - 既有非 512 MB 整数倍或超上限的值原样显示，不动不算改动；一动则按方向落到 512 MB 档位或落回上限以内。

import { h, tr, trNodes } from "../core/dom.js";
import { env } from "../core/env.js";
import { icon } from "../lib/icons.js";
import { createStepper } from "../kit/stepper.js";
import { PRESS_MS, PRESS_MOVE, hideTip, setTip } from "../kit/tip.js";
import { MOD_CORES } from "./inst-util.js";

export const styles = ["parts/mem-grid.css"];

const DEFAULT_PRESETS = [2048, 4096, 8192, 16384];
const PROXY_PRESETS = [512, 1024, 2048];
const HIGH_MEM_MB = 16384;

export function fmtGB(mb) {
  const g = Math.round((mb / 1024) * 10) / 10;
  return tr("create.memory.gb", "{value} GB", { value: g });
}

export function fmtMem(mb, editing = false) {
  // 编辑框不加千位分隔符，避免把 3,000 MB 当成 3 MB。
  if (mb % 512) return tr("create.memory.mb", "{value} MB", { value: editing ? String(mb) : mb });
  return fmtGB(mb);
}

/**
 * 解析内存输入：支持 4、4.5、.5、0,5、4g、4gb、4 Go、3000m、3000mb、512 Mo（不区分大小写，无单位按 GB）。
 * 落成整数 MB（不强行圆整到 512 MB），限制在 [512, capMb] 内；非法或越界返回 NaN。
 */
export function parseMemInput(raw, capMb) {
  const s = String(raw ?? "").trim().replace(/\s+/g, "");
  const m = s.match(/^(\d*[.,]?\d+)([gm][bo]?)?$/i);
  if (!m) return NaN;
  const num = Number(m[1].replace(",", "."));
  if (!Number.isFinite(num) || num <= 0) return NaN;
  const unit = (m[2] || "g").toLowerCase();
  const mb = Math.round(unit.startsWith("m") ? num : num * 1024);
  if (mb < 512 || (Number.isFinite(capMb) && capMb >= 512 && mb > capMb)) return NaN;
  return mb;
}

function calcLayout(info) {
  const rawRam = Number(info?.ramMb);
  const unloaded = !(rawRam > 0);
  const loadFailed = !!info?.loadFailed;
  const total = unloaded ? 0 : Math.max(512, Math.floor(rawRam));
  const availUnknown = unloaded || !!info?.availUnknown || !(Number(info?.availMb) > 0);
  const avail = unloaded
    ? 0
    : availUnknown
      ? Math.max(512, total - 2048)
      : Math.min(total, Math.max(0, Math.floor(Number(info.availMb))));
  const used = Math.max(0, total - avail);
  const cap = Number(info?.capMb) >= 512
    ? Math.floor(Number(info.capMb))
    : unloaded
      ? 0
      : Math.max(512, Math.floor(avail / 512) * 512);
  const blocks = total > 32768;
  const cell = [512, 1024, 2048, 4096].find(c => total / c <= 40) || 4096;
  const cells = unloaded ? 0 : Math.ceil(total / cell);
  return { total, avail, used, cap, blocks, cell, cells, availUnknown, unloaded, loadFailed };
}

/**
 * 创建内存分配部件。
 * opts: { value, ramMb, availMb, capMb, availUnknown?, proxy?, kind?, wantMb?, recTip?, presets?, label?, settings?, showDot?, onChange?(mb, prev) }
 */
export function createMemGrid(opts = {}) {
  let proxy = !!opts.proxy;
  let kind = opts.kind || "";
  let customWantMb = Number(opts.wantMb) > 0 ? Math.floor(Number(opts.wantMb)) : 0;
  let customRecTip = opts.recTip || "";
  let customPresets = Array.isArray(opts.presets) ? opts.presets.slice() : null;
  let mem = calcLayout(opts);
  let cur = Math.max(512, Math.round(Number(opts.value) || (mem.cap >= 512 ? Math.min(2048, mem.cap) : 2048)));
  let destroyed = false;

  const effectiveCap = () => (mem.cap >= 512 ? mem.cap : Math.max(cur, 65536));
  const wantMbOf = () => customWantMb || (proxy ? 1024 : 4096);

  const legUsedVal = h("b");
  const legFreeVal = h("b");
  const legEl = h("span", { class: "mg-leg" },
    h("span", { class: "mg-leg-item" }, h("i", { class: "mg-swatch mg-swatch-used" }), trNodes("create.memory.used", "系统已占 {used}", { used: legUsedVal })),
    h("span", { class: "mg-leg-item" }, h("i", { class: "mg-swatch mg-swatch-alloc" }), tr("create.memory.allocated", "分配")),
    h("span", { class: "mg-leg-item" }, h("i", { class: "mg-swatch mg-swatch-free" }), trNodes("create.memory.remaining", "剩余 {remaining}", { remaining: legFreeVal })),
  );

  const headEl = h("div", { class: "mg-head" },
    h("span", { class: "mg-title" },
      h("span", { text: opts.label || tr("create.memory.label", "内存分配") }),
      opts.showDot ? h("i", { class: "mg-dot", "aria-hidden": "true" }) : null,
    ),
    legEl,
  );

  const cellsWrap = h("div", { class: "mg-cells" });
  const barEl = h("div", {
    class: "mg-bar",
    tabindex: "0",
    role: "slider",
    "aria-label": opts.label || tr("create.memory.aria", "内存分配"),
    "aria-valuemin": "512",
  }, cellsWrap);

  const label = opts.label || tr("create.memory.input", "内存分配");
  const stepper = createStepper({
    value: cur,
    min: 512,
    max: effectiveCap(),
    step: 512,
    int: true,
    label,
    minusTip: tr("create.memory.decrease", "减少 0.5 GB"),
    plusTip: tr("create.memory.increase", "增加 0.5 GB"),
    format: v => fmtMem(v),
    editText: v => fmtMem(v, true),
    parse: raw => parseMemInput(raw, mem.cap >= 512 ? mem.cap : Infinity),
    // 上限按 MB 写时传字符串，不加千位分隔符：照着提示原样输入要能被解析。
    hint: () => (mem.cap >= 512
      ? tr("create.memory.range", "请输入 0.5～{cap}（或 512～{capMb} MB）之间的数值", { cap: fmtGB(mem.cap), capMb: String(mem.cap) })
      : tr("create.memory.minimum", "请输入不小于 0.5 GB（或 512 MB）的数值")),
    onChange: next => {
      const prev = cur;
      cur = next;
      paintValue();
      if (cur !== prev && typeof opts.onChange === "function") opts.onChange(cur, prev);
    },
  });

  // 通用步进器会在每次更新警告时重置数值键的提示。内存分配在同一处补上本页的操作说明。
  const valueBtn = stepper.el.querySelector('[role="button"]');
  valueBtn.setAttribute("aria-label", tr("create.memory.editLabel", "{label}，点击输入数值", { label }));
  function setMemoryWarning(warning) {
    stepper.setWarn(!!warning, warning);
    setTip(valueBtn, [warning, tr("create.memory.editTip", "点击输入数值")].filter(Boolean).join("\n"));
  }

  const stepWrap = h("div", { class: "mg-step-wrap" }, stepper.el);
  const rowEl = h("div", { class: "mg-row" }, barEl, stepWrap);
  const lowEl = h("span", { class: "mg-low" });
  const preEl = h("div", { class: "mg-pre" });
  const rootEl = h("div", { class: "mg-root" }, headEl, rowEl, preEl);

  let cellEls = [];
  let knobEl = null;
  let baEl = null;
  let baFillEl = null;
  let buEl = null;
  let presetBtns = [];

  function presetList() {
    if (customPresets) return customPresets;
    return proxy ? PROXY_PRESETS : DEFAULT_PRESETS;
  }

  function stepDir(dir) {
    const cap = effectiveCap();
    if (dir < 0) {
      if (cur > cap) return cap;
      const down = cur % 512 ? Math.floor(cur / 512) * 512 : cur - 512;
      return Math.max(512, down);
    }
    if (cur >= cap) return cur;
    const up = cur % 512 ? Math.ceil(cur / 512) * 512 : cur + 512;
    return Math.min(cap, up);
  }

  function applyValue(next, { silent = false } = {}) {
    const val = Math.max(512, Math.round(Number(next) || 512));
    if (val === cur) {
      paintValue();
      return;
    }
    const prev = cur;
    cur = val;
    stepper.setValue(cur, { silent: true });
    paintValue();
    if (!silent && typeof opts.onChange === "function") opts.onChange(cur, prev);
  }

  function barTip() {
    const rec = customRecTip
      || (proxy
        ? "建议 1 GB；代理端仅负责转发，内存占用低"
        : (kind === "mod" || MOD_CORES.has(kind))
          ? "建议 4 GB 及以上"
          : tr("create.memory.recommend", "小型服务器建议 2～4 GB"));
    if (mem.unloaded) {
      const state = mem.loadFailed ? tr("create.memory.unavailable", "未能读取系统内存信息") : tr("create.memory.loading", "正在读取系统内存信息…");
      return [state, rec].join("\n");
    }
    const total = fmtGB(mem.total), cap = fmtGB(mem.cap);
    const head = mem.blocks
      ? tr("create.memory.total", "本机 {total} · 最多可分配 {cap}（当前可用内存）", { total, cap })
      : tr("create.memory.totalGrid", "本机 {total} · 1 格 = {cell} · 最多可分配 {cap}（当前可用内存）", { total, cell: fmtGB(mem.cell), cap });
    const note = mem.availUnknown ? tr("create.memory.unknown", "未能读取系统可用内存，上限按总内存预留 2 GB 估算") : "";
    return [head, note, rec].filter(Boolean).join("\n");
  }

  function rebuildTrack() {
    cellsWrap.classList.toggle("is-blk", mem.blocks);
    cellEls = [];
    baEl = null;
    baFillEl = null;
    buEl = null;
    knobEl = null;

    if (mem.unloaded) {
      cellsWrap.replaceChildren();
    } else if (mem.blocks) {
      knobEl = h("span", { class: "mg-knob" });
      buEl = h("i", { class: "mg-bu" });
      baFillEl = h("b", { class: "mg-ba-fill" });
      baEl = h("i", { class: "mg-ba" }, h("span", { class: "mg-ba-clip" }, baFillEl), knobEl);
      buEl.style.flexGrow = String(Math.max(1, mem.used));
      baEl.style.flexGrow = String(Math.max(1, mem.avail));
      cellsWrap.replaceChildren(buEl, baEl);
    } else {
      knobEl = h("span", { class: "mg-knob" });
      const frag = document.createDocumentFragment();
      for (let idx = 0; idx < mem.cells; idx++) {
        const u = h("b", { class: "mg-u" });
        const a = h("b", { class: "mg-a" });
        const cell = h("i", { class: "mg-cell" }, u, a);
        cellEls.push({ cell, u, a });
        frag.appendChild(cell);
      }
      frag.appendChild(knobEl);
      cellsWrap.replaceChildren(frag);
    }
    barEl.setAttribute("aria-valuemax", String(effectiveCap()));
    setTip(barEl, barTip());
  }

  function rebuildPresets() {
    presetBtns = [];
    const cap = mem.cap >= 512 ? mem.cap : Infinity;
    const frag = document.createDocumentFragment();
    for (const v of presetList()) {
      const btn = h("button", {
        type: "button",
        class: "mg-mp",
        text: fmtGB(v),
        disabled: v > cap,
        "data-val": String(v),
      });
      if (v > cap) setTip(btn, tr("create.memory.exceeds", "超过当前可用上限 {cap}", { cap: fmtGB(mem.cap) }));
      btn.addEventListener("click", () => {
        if (!btn.disabled) applyValue(v);
      });
      presetBtns.push({ v, btn });
      frag.appendChild(btn);
    }
    frag.appendChild(lowEl);
    preEl.replaceChildren(frag);
  }

  function paintValue() {
    const cap = mem.cap >= 512 ? mem.cap : Infinity;
    if (mem.unloaded) {
      legUsedVal.textContent = "—";
      legFreeVal.textContent = "—";
    } else {
      const remain = Math.max(0, mem.avail - cur);
      legUsedVal.textContent = fmtGB(mem.used);
      legFreeVal.textContent = fmtGB(remain);
    }
    barEl.setAttribute("aria-valuenow", String(cur));
    barEl.setAttribute("aria-valuetext", fmtMem(cur));

    if (!mem.unloaded) {
      const shownAlloc = Math.min(cur, mem.avail);
      if (mem.blocks) {
        const pct = mem.avail > 0 ? Math.min(100, Math.max(0, (shownAlloc / mem.avail) * 100)) : 0;
        const pctStr = pct.toFixed(2) + "%";
        if (baFillEl) baFillEl.style.width = pctStr;
        if (knobEl) knobEl.style.left = pctStr;
      } else {
        const spanMb = mem.cells * mem.cell;
        const allocEnd = Math.min(spanMb, mem.used + shownAlloc);
        for (let i = 0; i < cellEls.length; i++) {
          const cStart = i * mem.cell;
          const cEnd = cStart + mem.cell;
          const uLen = Math.max(0, Math.min(mem.used, cEnd) - cStart);
          const aStart = Math.max(mem.used, cStart);
          const aLen = Math.max(0, Math.min(allocEnd, cEnd) - aStart);
          const uPct = (uLen / mem.cell) * 100;
          const aPct = (aLen / mem.cell) * 100;
          const item = cellEls[i];
          item.u.style.width = uPct > 0 ? uPct.toFixed(2) + "%" : "0";
          item.a.style.left = uPct > 0 ? uPct.toFixed(2) + "%" : "0";
          item.a.style.width = aPct > 0 ? aPct.toFixed(2) + "%" : "0";
        }
        const knobPct = spanMb > 0 ? Math.min(100, Math.max(0, (allocEnd / spanMb) * 100)) : 0;
        if (knobEl) knobEl.style.left = knobPct.toFixed(2) + "%";
      }
    }

    for (const { v, btn } of presetBtns) {
      btn.classList.toggle("is-on", cur === v);
      btn.disabled = v > cap;
    }

    const overCap = mem.cap >= 512 && cur > mem.cap;
    const highMem = !overCap && cur > HIGH_MEM_MB;
    const lowCap = !mem.unloaded && mem.cap >= 512 && mem.cap < wantMbOf();
    if (overCap) {
      const current = fmtMem(cur), limit = fmtGB(mem.cap);
      setMemoryWarning(tr("create.memory.aboveLimit", "当前分配 {current} 超过可用上限 {cap}，点减号可回落到上限", { current, cap: limit }));
      showWarning(tr("create.memory.aboveWarning", "超过可用内存"),
        tr("create.memory.aboveHelp", "当前分配 {current} 超过当前可用上限 {cap}（可用内存按 0.5 GB 向下取整）", { current, cap: limit }));
      return;
    }
    setMemoryWarning(highMem ? tr("create.memory.high", "分配超过 16 GB 可能导致 Java 垃圾回收停顿变长，除非大型整合包或大量玩家，一般不需要分这么多") : "");
    if (lowCap) {
      const available = fmtGB(mem.avail), limit = fmtGB(mem.cap), recommended = fmtGB(wantMbOf());
      showWarning(tr("create.memory.lowWarning", "可用内存不足"), opts.settings
        ? tr("create.memory.lowSettings", "当前可用内存 {available}，可分配上限 {cap}，低于建议的 {recommended}。\n关闭其他程序或服务器后重新打开此页，可重新读取可用内存。", { available, cap: limit, recommended })
        : tr("create.memory.lowHelp", "当前可用内存 {available}，可分配上限 {cap}，低于建议的 {recommended}。\n关闭其他程序或服务器后重新打开向导，可分配更多内存。", { available, cap: limit, recommended }));
    } else {
      lowEl.replaceChildren();
      setTip(lowEl, "");
    }
  }

  function showWarning(text, tip) {
    lowEl.innerHTML = icon("warn");
    lowEl.append(h("span", { text }));
    setTip(lowEl, tip);
  }

  function pointerToMb(clientX) {
    if (mem.unloaded) return cur;
    if (mem.blocks && baEl) {
      const r = baEl.getBoundingClientRect();
      if (!(r.width > 0)) return cur;
      const frac = Math.min(1, Math.max(0, (clientX - r.left) / r.width));
      const want = frac * mem.avail;
      const snapped = Math.round(want / 512) * 512;
      return Math.max(512, Math.min(mem.cap, snapped));
    }
    const r = cellsWrap.getBoundingClientRect();
    if (!(r.width > 0)) return cur;
    const frac = Math.min(1, Math.max(0, (clientX - r.left) / r.width));
    const spanMb = mem.cells * mem.cell;
    const want = frac * spanMb - mem.used;
    const snapped = Math.round(want / 512) * 512;
    return Math.max(512, Math.min(mem.cap, snapped));
  }

  let dragId = null;
  // 窄屏里的手指：按下时还不知道是点、是拖、是长按看说明，还是想滚页面，先不改数值。
  // 挪开了才算拖；没挪、很快松手的按点到的地方改；按着不动的只弹说明（见 kit/tip.js）
  let press = null; // { x, at }
  function onPointerDown(e) {
    if (e.button !== 0) return;
    e.preventDefault();
    dragId = e.pointerId;
    try { barEl.setPointerCapture(dragId); } catch { /* 忽略 */ }
    barEl.focus({ preventScroll: true });
    if (e.pointerType === "touch" && env.isNarrow) {
      press = { x: e.clientX, at: performance.now() };
      return;
    }
    barEl.classList.add("is-drag");
    applyValue(pointerToMb(e.clientX));
  }
  function onPointerMove(e) {
    if (dragId === null || e.pointerId !== dragId) return;
    if (press) {
      if (Math.abs(e.clientX - press.x) <= PRESS_MOVE) return;
      press = null;
      hideTip();
      barEl.classList.add("is-drag");
    }
    applyValue(pointerToMb(e.clientX));
  }
  function onPointerUp(e) {
    if (dragId === null || e.pointerId !== dragId) return;
    if (press && e.type === "pointerup" && performance.now() - press.at < PRESS_MS) applyValue(pointerToMb(press.x));
    press = null;
    barEl.classList.remove("is-drag");
    try { barEl.releasePointerCapture(dragId); } catch { /* 忽略 */ }
    dragId = null;
  }
  function onKeyDown(e) {
    if (e.key === "ArrowRight" || e.key === "ArrowUp") {
      e.preventDefault();
      applyValue(stepDir(1));
    } else if (e.key === "ArrowLeft" || e.key === "ArrowDown") {
      e.preventDefault();
      applyValue(stepDir(-1));
    } else if (e.key === "Home") {
      e.preventDefault();
      applyValue(512);
    } else if (e.key === "End") {
      e.preventDefault();
      if (mem.cap >= 512) applyValue(mem.cap);
    }
  }

  barEl.addEventListener("pointerdown", onPointerDown);
  barEl.addEventListener("pointermove", onPointerMove);
  barEl.addEventListener("pointerup", onPointerUp);
  barEl.addEventListener("pointercancel", onPointerUp);
  barEl.addEventListener("keydown", onKeyDown);

  rebuildTrack();
  rebuildPresets();
  paintValue();

  let offCtx = null;
  function destroy() {
    if (destroyed) return;
    destroyed = true;
    const off = offCtx;
    offCtx = null;
    if (off) off();
    barEl.removeEventListener("pointerdown", onPointerDown);
    barEl.removeEventListener("pointermove", onPointerMove);
    barEl.removeEventListener("pointerup", onPointerUp);
    barEl.removeEventListener("pointercancel", onPointerUp);
    barEl.removeEventListener("keydown", onKeyDown);
  }
  if (opts.ctx?.sub) {
    let ctxAlive = false;
    offCtx = opts.ctx.sub({
      subscribe: () => {
        ctxAlive = true;
        return () => {
          offCtx = null;
          destroy();
        };
      },
    }, () => {});
    if (!ctxAlive) destroy();
  }

  return {
    el: rootEl,
    get value() { return cur; },
    get capMb() { return mem.cap; },
    setValue(mb, { silent = false } = {}) {
      if (destroyed) return;
      applyValue(mb, { silent });
    },
    setMemInfo(nextInfo = {}) {
      if (destroyed) return;
      mem = calcLayout(nextInfo);
      stepper.setRange({ min: 512, max: effectiveCap(), step: 512 });
      rebuildTrack();
      rebuildPresets();
      paintValue();
    },
    setProxy(isProxy, nextKind, nextOpts) {
      if (destroyed) return;
      proxy = !!isProxy;
      if (nextKind !== undefined) kind = nextKind;
      if (nextOpts && typeof nextOpts === "object") {
        if (nextOpts.wantMb !== undefined) customWantMb = Number(nextOpts.wantMb) > 0 ? Math.floor(Number(nextOpts.wantMb)) : 0;
        if (nextOpts.recTip !== undefined) customRecTip = nextOpts.recTip || "";
      }
      setTip(barEl, barTip());
      rebuildPresets();
      paintValue();
    },
    setModified(on) {
      rootEl.classList.toggle("is-modified", !!on);
    },
    destroy,
  };
}
