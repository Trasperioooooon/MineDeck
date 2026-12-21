// 服务器详情页 →「设置 → 常用」（B4-17 / B4-18，对应 design-system/redesign/detail-settings.js）。
// 包含：分组胶囊滑动定位、归一化实时搜索、顶部「谁能进」双卡、四列表单网格（步进/分段/下拉/校验输入框/开关）、
// 两行 MOTD 编辑器与 16 色/5 样式局部选区调色板、1.21.9+ 游戏规则即时开关、底部保存条与重启提示。

import { isLeft } from "../../core/api.js";
import { esc, h, viewH, viewW, zoomK } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { ms, reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { confirm } from "../../kit/confirm.js";
import { createField } from "../../kit/field.js";
import { closeMenu, createSelect } from "../../kit/menu.js";
import { createSavebar } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { createSlider } from "../../kit/slide.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { createStepper } from "../../kit/stepper.js";
import { createSwitch } from "../../kit/switch.js";
import { hideTip, setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { defOf, gameruleOf, GROUPS, modeOf, optsOf, PROPS_CATALOG, verGte } from "../../lib/props-catalog.js";

export const styles = ["pages/inst-settings.css"];

let pendingFocusKey = "";

// 运行中拨过的游戏规则：服务器名 → { 键: { val 拨成什么, disk 拨的时候存档里是什么 } }。
// 存档几分钟才落一次盘，离开这一页再回来时读到的还是旧值，在它变之前按拨的显示；停服就清掉。
const liveRules = new Map();
/** 供「启动与内存」点击端口跳转后聚焦指定属性（如 server-port）。 */
export function requestPropFocus(key) {
  pendingFocusKey = String(key || "");
}

const WHO = ["online-mode", "white-list"];
const WHO_NAME = { "online-mode": "正版验证", "white-list": "白名单" };
const range = (a, b) => Array.from({ length: b - a + 1 }, (_, i) => a + i);
const secs = v => (v < 60 ? `${v} 秒` : v % 3600 === 0 ? `${v / 3600} 小时` : v % 60 === 0 ? `${v / 60} 分钟` : `${v} 秒`);
const skey = s => String(s || "").toLowerCase().replace(/[\s\-_.]+/g, "");
const parseIntStrict = v => (/^-?\d+$/.test(String(v).trim()) ? Number(String(v).trim()) : NaN);

const STEP = {
  "player-idle-timeout": { lad: [0, 5, 10, 15, 20, 30, 45, 60, 90, 120], unit: "分钟", fmt: v => (v <= 0 ? "不踢出" : `${v} 分钟`) },
  "spawn-protection": { lad: [0, 1, 2, 4, 8, 16, 24, 32, 48, 64], unit: "格", fmt: v => (v <= 0 ? "不保护" : `${v} 格`) },
  "max-players": { lad: [1, 2, 3, 4, 5, 6, 8, 10, 12, 15, 16, 20, 24, 30, 32, 40, 50, 64, 80, 100, 128, 200, 500, 1000], unit: "人", fmt: v => `${v} 人` },
  "view-distance": { lad: range(3, 32), unit: "区块", fmt: v => `${v} 区块` },
  "simulation-distance": { lad: range(3, 32), unit: "区块", fmt: v => `${v} 区块` },
  "entity-broadcast-range-percentage": { lad: [10, 25, 50, 75, 100, 125, 150, 200, 300, 500], unit: "%", fmt: v => `${v}%` },
  "pause-when-empty-seconds": { lad: [0, 10, 30, 60, 120, 300, 600, 1800, 3600], unit: "秒", fmt: v => (v <= 0 ? "不暂停" : secs(v)) },
  "status-heartbeat-interval": { lad: [0, 5, 10, 15, 30, 60, 120, 300, 600], unit: "秒", fmt: v => (v <= 0 ? "不推送" : secs(v)) },
  "chat-spam-threshold-seconds": { lad: [1, 2, 3, 5, 10, 15, 20, 30, 60], unit: "秒", fmt: v => `${v} 秒` },
  "command-spam-threshold-seconds": { lad: [1, 2, 3, 5, 10, 15, 20, 30, 60], unit: "秒", fmt: v => `${v} 秒` },
};

const LEVELS = [["1", "1"], ["2", "2"], ["3", "3"], ["4", "4"]];
const SEGS = {
  "op-permission-level": LEVELS,
  "function-permission-level": LEVELS,
  "text-filtering-version": [["0", "0"], ["1", "1"]],
};

const NUM = {
  "server-port": { port: 1 },
  "query.port": { port: 1 },
  "rcon.port": { port: 1 },
  "management-server-port": { port: 0 },
  "max-world-size": { unit: "格" },
  "max-tick-time": { unit: "毫秒" },
  "network-compression-threshold": { unit: "字节" },
  "max-build-height": { unit: "格" },
  "rate-limit": { unit: "包/秒" },
};

const SANS = new Set(["motd", "resource-pack-prompt"]);

const MCC = {
  0: "#000000", 1: "#0000AA", 2: "#00AA00", 3: "#00AAAA",
  4: "#AA0000", 5: "#AA00AA", 6: "#FFAA00", 7: "#AAAAAA",
  8: "#555555", 9: "#5555FF", a: "#55FF55", b: "#55FFFF",
  c: "#FF5555", d: "#FF55FF", e: "#FFFF55", f: "#FFFFFF",
};
const MCN = {
  0: "黑色", 1: "深蓝", 2: "深绿", 3: "湖蓝",
  4: "深红", 5: "紫色", 6: "金色", 7: "灰色",
  8: "深灰", 9: "蓝色", a: "绿色", b: "天蓝",
  c: "红色", d: "粉红", e: "黄色", f: "白色",
};
const MSTY = [["l", "粗体"], ["o", "斜体"], ["n", "下划线"], ["m", "删除线"], ["r", "重置"]];
const MFMT = new Set(["l", "o", "n", "m"]);

function specOf(p, mc) {
  if (p.mode === "gamerule") return { ctl: "gr" };
  if (p.mode === "bool") return { ctl: "bool" };
  if (p.key === "motd") return { ctl: "motd", span: 4 };
  if (SEGS[p.key]) return { ctl: "seg", span: 1, opts: SEGS[p.key] };
  if (p.mode === "sel") {
    const o = optsOf(p, mc);
    return { ctl: o.length <= 4 ? "seg" : "sel", span: 2, opts: o };
  }
  if (p.mode === "int") {
    return STEP[p.key] ? { ctl: "step", span: 1, ...STEP[p.key] } : { ctl: "num", span: 1, ...(NUM[p.key] || {}) };
  }
  return { ctl: "text", span: 2, mono: !SANS.has(p.key) };
}

function badOf(p, v) {
  if (!p || p.spec.ctl !== "num" || !String(v).trim()) return null;
  const n = parseIntStrict(v);
  if (Number.isNaN(n)) return ["需填整数", "请输入整数，可为负数（如 -1）"];
  if (p.spec.port !== undefined && (n < p.spec.port || n > 65535)) {
    return [`${p.spec.port}～65535`, `端口需为 ${p.spec.port}～65535 的整数`];
  }
  return null;
}

function motdHTML(text) {
  const base = () => ({ c: "#AAAAAA", b: 0, i: 0, u: 0, s: 0 });
  let st = base();
  let out = "";
  let buf = "";
  const flush = () => {
    if (!buf) return;
    const dec = st.u || st.s ? `;text-decoration:${st.u ? "underline " : ""}${st.s ? "line-through" : ""}` : "";
    out += `<span style="color:${st.c}${st.b ? ";font-weight:600" : ""}${st.i ? ";font-style:italic" : ""}${dec}">${esc(buf)}</span>`;
    buf = "";
  };
  const s = String(text || "");
  for (let i = 0; i < s.length; i++) {
    if (s[i] === "§" && i + 1 < s.length) {
      const c = s[++i].toLowerCase();
      flush();
      if (MCC[c]) st = { ...base(), c: MCC[c] };
      else if (c === "l") st.b = 1;
      else if (c === "o") st.i = 1;
      else if (c === "n") st.u = 1;
      else if (c === "m") st.s = 1;
      else if (c === "r") st = base();
      continue;
    }
    buf += s[i];
  }
  flush();
  return out || `<span class="st-mpe">（预览）</span>`;
}

function motdState(text, upto) {
  let c = "";
  let f = [];
  for (let i = 0; i < upto; i++) {
    if (text[i] !== "§" || i + 1 >= upto) continue;
    const k = text[++i].toLowerCase();
    if (MCC[k]) { c = k; f = []; }
    else if (k === "r") { c = ""; f = []; }
    else if (MFMT.has(k) && !f.includes(k)) f.push(k);
  }
  return { c, f };
}

const fmtCodes = f => f.map(k => "§" + k).join("");

/** B4-18：选中一段字时只改这一段并补回原样式；未选中时插在光标处。 */
function motdApply(text, s, e, k) {
  if (s > 0 && text[s - 1] === "§") s--;
  if (e > s && text[e - 1] === "§" && e < text.length) e++;
  if (s === e) return [text.slice(0, s) + "§" + k + text.slice(e), s + 2, s + 2];
  const a = motdState(text, s);
  const b = motdState(text, e);
  const sel = text.slice(s, e);
  let pre;
  let mid;
  if (MCC[k]) {
    pre = "§" + k + fmtCodes(a.f);
    mid = sel.replace(/§[0-9a-fr]/gi, "");
  } else if (k === "r") {
    pre = "§r";
    mid = sel.replace(/§[0-9a-fk-or]/gi, "");
  } else {
    pre = "§" + k;
    mid = sel.replace(/§[0-9a-fr]/gi, m => m + "§" + k);
  }
  const after = text.slice(e);
  const post = !after || /^§[0-9a-fr]/i.test(after) ? "" : "§r" + (b.c ? "§" + b.c : "") + fmtCodes(b.f);
  return [text.slice(0, s) + pre + mid + post + after, s + pre.length, s + pre.length + mid.length];
}

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let loaded = false;
  let noFile = false;
  let pendingRestart = false;
  let restarting = false;
  let items = [];
  let itemMap = new Map();
  let base = {};
  let cur = {};
  let grVals = {};
  let missing = new Set();
  let searchQ = "";
  let activeGroupIdx = 0;
  let spyLock = false;
  let spyTimer = 0;

  // 组件引用
  let root = null;
  let boxEl = null;
  let listEl = null;
  let vscroll = null;
  let chipSlider = null;
  let chipBtns = [];
  let searchField = null;
  let savebar = null;
  let palPop = null;
  const controls = new Map();
  const grControls = new Map();
  let diskRules = {}; // 存档里的游戏规则，世界还没生成时是空的
  const destroyables = [];

  const isRunningOrStarting = () => !!inst && inst.status !== "stopped";
  const isLive = () => !!inst && inst.status === "running";

  function dirtyKeys() {
    if (!loaded) return [];
    return Object.keys(cur).filter(k => cur[k] !== base[k]);
  }

  function firstBadKey() {
    return dirtyKeys().find(k => badOf(itemMap.get(k), cur[k]));
  }

  function whyInvalid() {
    const k = firstBadKey();
    if (!k) return "";
    const p = itemMap.get(k);
    const bad = badOf(p, cur[k]);
    if (!bad) return "";
    const shortLabel = p.label.replace(/^(服务器|游戏)/, "");
    return bad[1].includes(shortLabel) ? bad[1] : `${p.label}：${bad[1]}`;
  }

  function tipOf(p) {
    const mc = (inst && inst.mc) || "";
    const out = [p.desc + (p.key === "motd" ? " 支持中文与 § 色码，最多两行。" : "")];
    if (p.key === "white-list") {
      out.push(`MineDeck 新建服务器时会按向导设置写入此项（默认关闭${verGte(mc, "26.3") ? "；该版本服务端自行生成配置时默认开启" : ""}）。白名单开关与名单也可在「玩家」页管理。`);
    }
    if (p.mode === "gamerule") {
      out.push(isLive() ? "游戏规则：服务器运行时通过 /gamerule 即时生效，无需保存" : "游戏规则：服务器运行后可切换");
    }
    if (missing.has(p.key) && p.mode !== "gamerule") {
      out.push("server.properties 尚未写入此项，当前显示服务端默认值");
    }
    out.push(p.mode === "gamerule" ? `/gamerule ${gameruleOf(p, mc)}` : p.key);
    return out.join("\n");
  }

  function closePalette({ instant = false } = {}) {
    if (!palPop) return;
    const curPop = palPop;
    palPop = null;
    curPop.cleanup();
    if (curPop.anchor) curPop.anchor.classList.remove("is-open");
    if (instant || reduced()) {
      curPop.el.remove();
    } else {
      curPop.el.classList.remove("is-enter");
      curPop.el.classList.add("is-leave");
      setTimeout(() => curPop.el.remove(), ms("--dur-out") || 90);
    }
  }

  function openPalette(anchor, motdWrap, ta, onApply) {
    if (palPop && palPop.anchor === anchor) {
      closePalette();
      return;
    }
    closeMenu({ instant: true });
    closePalette({ instant: true });

    const host = document.getElementById("menus") || document.body;
    const grid = h("div", { class: "st-pal" });
    for (const c of Object.keys(MCC)) {
      const sw = h("button", {
        type: "button",
        class: "st-pc",
        "data-c": c,
        "data-tip": `§${c} ${MCN[c]}`,
        "aria-label": `§${c} ${MCN[c]}`,
      });
      sw.style.backgroundColor = MCC[c];
      grid.appendChild(sw);
    }
    const stylesRow = h("div", { class: "st-pst" });
    for (const [c, lbl] of MSTY) {
      stylesRow.appendChild(h("button", {
        type: "button",
        class: `st-ps st-ps-${c}`,
        "data-c": c,
        "data-tip": `§${c}`,
        text: lbl,
      }));
    }
    const pop = h("div", {
      class: "st-palp" + (reduced() ? "" : " is-enter"),
      role: "dialog",
      "aria-label": "颜色与样式",
    }, grid, stylesRow);
    host.appendChild(pop);

    // 悬停/按下不抢走 textarea 焦点与选区（B4-18）
    pop.addEventListener("pointerdown", e => e.preventDefault());
    pop.addEventListener("click", e => {
      const btn = e.target instanceof Element ? e.target.closest("[data-c]") : null;
      if (!btn) return;
      const code = btn.dataset.c;
      const s = ta.selectionStart ?? ta.value.length;
      const en = ta.selectionEnd ?? s;
      const [next, ns, ne] = motdApply(ta.value, s, en, code);
      ta.value = next;
      ta.focus({ preventScroll: true });
      ta.setSelectionRange(ns, ne);
      onApply(next);
    });

    const k = zoomK();
    const rect = motdWrap.getBoundingClientRect();
    const r = { left: rect.left / k, right: rect.right / k, top: rect.top / k, bottom: rect.bottom / k };
    const w = pop.offsetWidth;
    const hgt = pop.offsetHeight;
    const vw = viewW();
    const vh = viewH();
    const up = (r.bottom + 6 + hgt) > (vh - 8) && (r.top - 6 - hgt) >= 8;
    pop.classList.toggle("is-up", up);
    const left = Math.min(Math.max(8, r.right - w), Math.max(8, vw - w - 8));
    const top = up ? Math.max(8, r.top - 6 - hgt) : Math.min(r.bottom + 6, Math.max(8, vh - hgt - 8));
    pop.style.left = Math.round(left) + "px";
    pop.style.top = Math.round(top) + "px";

    anchor.classList.add("is-open");
    const onDocDown = e => {
      if (e.target instanceof Node && (pop.contains(e.target) || anchor.contains(e.target))) return;
      closePalette();
    };
    const onDocKey = e => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        closePalette();
      }
    };
    const onResize = () => closePalette();
    document.addEventListener("pointerdown", onDocDown, true);
    document.addEventListener("keydown", onDocKey, true);
    addEventListener("resize", onResize);

    palPop = {
      anchor,
      el: pop,
      cleanup() {
        document.removeEventListener("pointerdown", onDocDown, true);
        document.removeEventListener("keydown", onDocKey, true);
        removeEventListener("resize", onResize);
      },
    };
  }

  async function doRestart() {
    if (restarting || !inst) return;
    const online = Math.floor(Number(inst.onlineCount) || 0);
    if (online > 0) {
      const ch = await ctx.wait(confirm({
        icon: "refresh",
        danger: true,
        title: `重启「${inst.name}」？`,
        body: `当前有 ${online} 名玩家在线，重启将断开其连接。`,
        okText: "立即重启",
        cancelText: "取消",
      }));
      if (ch !== "ok") return;
    }
    restarting = true;
    paintSaveNote();
    try {
      await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/restart`);
      pendingRestart = false;
      toast("已发起重启");
      shell.refreshNoWait();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("重启服务器失败", e);
    } finally {
      restarting = false;
      paintSaveNote();
    }
  }

  function paintSaveNote() {
    if (!savebar) return;
    const dirtyN = dirtyKeys().length;
    if (pendingRestart && isLive()) {
      const btn = h("button", {
        type: "button",
        class: "k-btn st-sbar-re",
        disabled: restarting || undefined,
      },
        h("span", { html: icon(restarting ? "spinner" : "refresh", restarting ? "k-spin" : "") }).firstElementChild,
        h("span", { text: restarting ? "正在重启" : "立即重启" }),
      );
      btn.addEventListener("click", () => ctx.run(doRestart));
      savebar.setNote([
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "已保存，重启服务器后生效" }),
        btn,
      ], restarting ? "pending-busy" : "pending");
      return;
    }
    if (isRunningOrStarting() && dirtyN > 0) {
      savebar.setNote("保存后需重启生效", "live");
      return;
    }
    if (noFile) {
      const span = h("span", {
        text: "配置文件尚未生成",
        "data-tip": "服务器尚未首次启动，部分配置项将在首次启动后由服务端生成，当前已修改的配置会保留。",
      });
      savebar.setNote([h("span", { html: icon("warn") }).firstElementChild, span], "nofile");
      return;
    }
    savebar.setNote("", "none");
  }

  function updateModAndBar(key) {
    const rec = controls.get(key);
    if (rec && rec.wrapEl) rec.wrapEl.classList.toggle("is-mod", cur[key] !== base[key]);
    if (savebar) savebar.update();
    paintSaveNote();
  }

  function setPropValue(key, val) {
    cur[key] = String(val);
    updateModAndBar(key);
  }

  function applySearch() {
    if (!listEl || !boxEl) return;
    const k = skey(searchQ);
    const cells = [...listEl.querySelectorAll("[data-search]")];
    let visible = 0;
    for (const el of cells) {
      const hit = !k || skey(el.dataset.search).includes(k);
      el.hidden = !hit;
      if (hit) visible++;
    }
    listEl.querySelectorAll(".st-grid, .st-bgrid, .st-who").forEach(b => {
      b.hidden = !b.querySelector("[data-search]:not([hidden])");
    });
    listEl.querySelectorAll(".st-grh").forEach(hdr => {
      const next = hdr.nextElementSibling;
      hdr.hidden = !next || next.hidden;
    });
    listEl.querySelectorAll(".st-g").forEach(g => {
      g.hidden = !g.querySelector("[data-search]:not([hidden])");
    });
    for (const c of chipBtns) {
      const sec = listEl.querySelector(`.st-g[data-g="${c.dataset.g}"]`);
      const off = !sec || sec.hidden;
      c.classList.toggle("is-off", off);
      c.tabIndex = off ? -1 : 0;
    }
    boxEl.classList.toggle("is-none", visible === 0);
    for (const rec of controls.values()) {
      if (rec.seg) rec.seg.place(false);
    }
    if (vscroll) vscroll.paint();
  }

  function setActiveChip(idx, animate = true) {
    activeGroupIdx = idx;
    for (const c of chipBtns) {
      const on = Number(c.dataset.g) === idx;
      c.classList.toggle("is-on", on);
      c.setAttribute("aria-selected", String(on));
    }
    if (chipSlider) chipSlider.place(animate);
  }

  function syncSpy() {
    if (!listEl || spyLock || env.isNarrow) return; // 窄屏里列表不限高、跟着整页滚，listEl 自己不滚，这里不跟
    const gs = [...listEl.querySelectorAll(".st-g:not([hidden])")];
    if (!gs.length) return;
    let act = gs[0];
    for (const g of gs) {
      if (g.offsetTop <= listEl.scrollTop + 24) act = g;
    }
    if (listEl.scrollTop > 0 && listEl.scrollTop + listEl.clientHeight >= listEl.scrollHeight - 2) {
      act = gs[gs.length - 1];
    }
    const idx = Number(act.dataset.g);
    if (idx !== activeGroupIdx) setActiveChip(idx, true);
  }

  function scrollToGroup(idx) {
    if (!listEl) return;
    const g = listEl.querySelector(`.st-g[data-g="${idx}"]`);
    if (!g || g.hidden) return;
    setActiveChip(idx, true);
    if (env.isNarrow) {
      // 窄屏里列表不限高、整页自己滚：让分组标题滚到吸顶标签条下面（让出的高见样式表 scroll-margin-top）
      g.scrollIntoView({ block: "start", behavior: reduced() ? "auto" : "smooth" });
      return;
    }
    const firstVis = listEl.querySelector(".st-g:not([hidden])");
    const top = firstVis && Number(firstVis.dataset.g) === idx ? 0 : g.offsetTop;
    if (Math.abs(listEl.scrollTop - top) < 2) return;
    spyLock = true;
    clearTimeout(spyTimer);
    spyTimer = setTimeout(() => { spyLock = false; }, 600);
    listEl.scrollTo({ top, behavior: reduced() ? "auto" : "smooth" });
  }

  function focusField(key) {
    const rec = controls.get(key);
    if (!rec || !rec.wrapEl || !listEl) return;
    if (searchQ && rec.wrapEl.hidden) {
      searchQ = "";
      if (searchField) searchField.setValue("", { silent: true });
      applySearch();
    }
    const el = rec.wrapEl;
    if (env.isNarrow) {
      // 窄屏里整页滚：让这一项滚到屏幕中间
      el.scrollIntoView({ block: "center", behavior: reduced() ? "auto" : "smooth" });
    } else {
      const top = Math.max(0, el.offsetTop - listEl.clientHeight / 2 + el.offsetHeight / 2);
      listEl.scrollTop = top;
    }
    syncSpy();
    el.classList.remove("is-flash");
    void el.offsetWidth;
    el.classList.add("is-flash");
    setTimeout(() => el.classList.remove("is-flash"), 1400);
    const focusEl = el.querySelector("input, textarea, button");
    if (focusEl) focusEl.focus({ preventScroll: true });
  }

  function checkBeforeSave() {
    const badKey = firstBadKey();
    if (!badKey) return true;
    const rec = controls.get(badKey);
    if (searchQ && rec && rec.wrapEl && rec.wrapEl.hidden) {
      searchQ = "";
      if (searchField) searchField.setValue("", { silent: true });
      applySearch();
    }
    if (rec && rec.wrapEl && listEl) {
      const f = rec.wrapEl;
      if (env.isNarrow) {
        // 窄屏里整页滚：让填错的那一项滚到屏幕中间
        f.scrollIntoView({ block: "center", behavior: reduced() ? "auto" : "smooth" });
      } else if (f.offsetTop < listEl.scrollTop || f.offsetTop + f.offsetHeight > listEl.scrollTop + listEl.clientHeight) {
        listEl.scrollTo({ top: Math.max(0, f.offsetTop - listEl.clientHeight / 2), behavior: reduced() ? "auto" : "smooth" });
      }
      const iw = f.querySelector(".st-iw");
      if (iw) shake(iw);
      const inp = f.querySelector("input, textarea");
      if (inp) inp.focus({ preventScroll: true });
    }
    return false;
  }

  async function saveProps() {
    const dirty = dirtyKeys();
    if (!dirty.length) return true;
    const pairs = dirty.map(k => ({ key: k, value: cur[k] }));
    try {
      await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/properties`, { pairs });
      for (const { key: k, value } of pairs) {
        base[k] = value; // 存上的是发出去的那个值；途中这一项又改了的，仍算没保存
        missing.delete(k);
        const rec = controls.get(k);
        if (rec && rec.wrapEl) rec.wrapEl.classList.toggle("is-mod", cur[k] !== base[k]);
      }
      noFile = false;
      if (isLive()) pendingRestart = true;
      paintSaveNote();
      toast("已保存配置");
      shell.refreshNoWait();
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("保存配置失败", e);
      return false;
    }
  }

  function discardProps() {
    const dirty = dirtyKeys();
    for (const k of dirty) {
      cur[k] = base[k];
      const rec = controls.get(k);
      if (rec && rec.sync) rec.sync(cur[k]);
      if (rec && rec.wrapEl) rec.wrapEl.classList.remove("is-mod");
    }
    if (savebar) savebar.update();
    paintSaveNote();
  }

  // ---- 单个控件构建 ----
  function makeGameruleControl(p) {
    const mc = (inst && inst.mc) || "";
    const ruleName = gameruleOf(p, mc);
    const sw = createSwitch({
      label: p.label,
      checked: grVals[p.key] === "true",
      tip: tipOf(p),
      disabled: !isLive(),
      reason: "游戏规则：服务器运行后可切换",
      onChange: on => ctx.run(async () => {
        const nextVal = on ? "true" : "false";
        const prevVal = grVals[p.key];
        grVals[p.key] = nextVal;
        try {
          await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/command`, {
            cmd: `gamerule ${ruleName} ${nextVal}`,
          });
          const mine = liveRules.get(inst.name) || {};
          mine[p.key] = { val: nextVal, disk: diskRules[p.key] ?? "" };
          liveRules.set(inst.name, mine);
        } catch (e) {
          grVals[p.key] = prevVal;
          sw.setChecked(prevVal === "true", { silent: true });
          if (isLeft(e)) throw e;
          toastErr(`切换「${p.label}」失败`, e);
        }
      }),
    });
    const wrap = h("div", {
      class: "st-sw-wrap",
      "data-gr": p.key,
      "data-search": `${p.label} ${p.key}`,
    }, sw.el);
    grControls.set(p.key, { p, sw, wrap });
    return wrap;
  }

  function makeBoolControl(p, inWho = false) {
    const labelText = inWho ? WHO_NAME[p.key] : p.label;
    const sw = createSwitch({
      label: labelText,
      checked: cur[p.key] === "true",
      tip: tipOf(p),
      onChange: on => setPropValue(p.key, on ? "true" : "false"),
    });
    const dot = h("i", { class: "st-dot", "data-tip": "未保存" });

    if (inWho) {
      let goBtn = null;
      if (p.key === "white-list") {
        goBtn = h("button", {
          type: "button",
          class: "k-btn-ico st-wb-go",
          "data-tip": "前往「玩家」管理白名单",
          "aria-label": "前往玩家页管理白名单",
          html: icon("arrowRight"),
        });
        goBtn.addEventListener("click", () => {
          closePalette({ instant: true });
          closeMenu({ instant: true });
          router.go(`/inst/${encodeURIComponent(inst.name)}/players`);
        });
      }
      const card = h("div", {
        class: "st-wb" + (cur[p.key] !== base[p.key] ? " is-mod" : ""),
        "data-k": p.key,
        "data-search": `${p.label} ${WHO_NAME[p.key]} ${p.key}`,
      }, sw.el, dot, goBtn);
      controls.set(p.key, {
        wrapEl: card,
        sync: v => sw.setChecked(v === "true", { silent: true }),
      });
      return card;
    }

    const wrap = h("div", {
      class: "st-sw-wrap" + (cur[p.key] !== base[p.key] ? " is-mod" : ""),
      "data-k": p.key,
      "data-search": `${p.label} ${p.key}`,
    }, sw.el, dot);
    controls.set(p.key, {
      wrapEl: wrap,
      sync: v => sw.setChecked(v === "true", { silent: true }),
    });
    return wrap;
  }

  function makeFieldControl(p) {
    const s = p.spec;
    let ctlEl = null;
    let syncFn = () => {};
    let segRef = null;

    if (s.ctl === "motd") {
      const ta = h("textarea", {
        class: "st-in",
        rows: "2",
        wrap: "off",
        placeholder: "服务器简介",
        autocomplete: "off",
        spellcheck: "false",
        "aria-label": p.label,
      });
      ta.value = cur[p.key] || "";
      const preview = h("div", {
        class: "st-mdp",
        "aria-hidden": "true",
        html: motdHTML(ta.value),
      });
      const palBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "data-tip": "颜色与样式：选中文字时仅应用于所选内容，未选中时插入光标处",
        "aria-label": "颜色与样式",
        html: icon("palette"),
      });
      const iw = h("label", { class: "st-iw" }, ta, palBtn);
      const applyVal = v => {
        setPropValue(p.key, v);
        preview.innerHTML = motdHTML(v);
      };
      ta.addEventListener("input", () => {
        if (ta.value.split("\n").length > 2) {
          const pos = ta.selectionStart ?? ta.value.length;
          ta.value = ta.value.split("\n").slice(0, 2).join("\n");
          ta.setSelectionRange(Math.min(pos, ta.value.length), Math.min(pos, ta.value.length));
        }
        applyVal(ta.value);
      });
      ta.addEventListener("keydown", e => {
        if (e.key === "Enter") {
          const rest = ta.value.slice(0, ta.selectionStart) + ta.value.slice(ta.selectionEnd);
          if (rest.includes("\n")) e.preventDefault();
        }
      });
      palBtn.addEventListener("click", e => {
        e.preventDefault();
        e.stopPropagation();
        openPalette(palBtn, iw, ta, applyVal);
      });
      ctlEl = h("div", { class: "st-motd" }, iw, preview);
      syncFn = v => {
        ta.value = v;
        preview.innerHTML = motdHTML(v);
      };
    } else if (s.ctl === "seg") {
      const seg = createSeg({
        label: p.label,
        value: cur[p.key],
        options: s.opts,
        onChange: v => setPropValue(p.key, v),
      });
      segRef = seg;
      destroyables.push(seg);
      ctlEl = seg.el;
      syncFn = v => seg.setValue(v, { animate: true, silent: true });
    } else if (s.ctl === "sel") {
      const sel = createSelect({
        label: p.label,
        value: cur[p.key],
        options: s.opts.map(([v, l]) => ({ value: v, label: l, sub: v.replace(/^minecraft:/, ""), mono: false })),
        onChange: v => setPropValue(p.key, v),
      });
      destroyables.push({ destroy: () => sel.close() });
      ctlEl = sel.el;
      syncFn = v => sel.setValue(v, { silent: true });
    } else if (s.ctl === "step") {
      const lo = s.lad[0];
      const hi = s.lad[s.lad.length - 1];
      const initNum = parseIntStrict(cur[p.key]);
      const stp = createStepper({
        value: Number.isNaN(initNum) ? lo : initNum,
        steps: s.lad,
        min: lo,
        max: hi,
        int: true,
        label: p.label,
        format: v => s.fmt(v),
        editText: v => String(v),
        parse: raw => {
          const cleaned = String(raw).replace(s.unit, "").trim();
          const n = parseIntStrict(cleaned);
          return !Number.isNaN(n) && n >= lo && n <= hi ? n : NaN;
        },
        hint: `请输入 ${lo}～${hi} 之间的整数（单位：${s.unit}）`,
        onChange: v => setPropValue(p.key, String(v)),
      });
      ctlEl = stp.el;
      syncFn = v => {
        const n = parseIntStrict(v);
        if (!Number.isNaN(n)) stp.setValue(n, { silent: true });
      };
    } else {
      const inp = h("input", {
        type: "text",
        class: "st-in",
        value: cur[p.key] ?? "",
        placeholder: "空",
        autocomplete: "off",
        spellcheck: "false",
        inputmode: s.ctl === "num" ? "numeric" : undefined,
        "aria-label": p.label,
      });
      const unitEl = s.unit ? h("span", { class: "st-unit", text: s.unit }) : null;
      const msgEl = h("span", { class: "st-msg" });
      const iw = h("label", { class: "st-iw" + (s.ctl === "num" || s.mono ? " is-mono" : "") }, inp, unitEl, msgEl);
      const paintBad = v => {
        const bad = badOf(p, v);
        iw.classList.toggle("is-bad", !!bad);
        msgEl.textContent = bad ? bad[0] : "";
        setTip(msgEl, bad ? bad[1] : "");
      };
      paintBad(inp.value);
      inp.addEventListener("input", () => {
        setPropValue(p.key, inp.value);
        paintBad(inp.value);
      });
      inp.addEventListener("keydown", e => {
        if (e.key === "Enter") {
          e.preventDefault();
          inp.blur();
        }
      });
      inp.addEventListener("blur", () => {
        if (s.ctl !== "num") return;
        const trimmed = inp.value.trim();
        if (trimmed !== inp.value) {
          inp.value = trimmed;
          setPropValue(p.key, trimmed);
          paintBad(trimmed);
        }
      });
      ctlEl = iw;
      syncFn = v => {
        inp.value = v;
        paintBad(v);
      };
    }

    const wrap = h("div", {
      class: `st-f is-span-${s.span || 1}` + (cur[p.key] !== base[p.key] ? " is-mod" : ""),
      "data-k": p.key,
      "data-search": `${p.label} ${p.key}`,
    },
      h("div", { class: "st-lb" },
        h("span", { class: "st-lt", "data-tip": tipOf(p), text: p.label }),
        h("i", { class: "st-dot", "data-tip": "未保存" }),
      ),
      ctlEl,
    );
    controls.set(p.key, { wrapEl: wrap, sync: syncFn, seg: segRef });
    return wrap;
  }

  function renderPage() {
    controls.clear();
    grControls.clear();
    for (const d of destroyables.splice(0)) {
      if (d && typeof d.destroy === "function") d.destroy();
    }

    const groups = GROUPS.map((name, i) => ({
      name,
      i,
      items: items.filter(p => p.group === name && !WHO.includes(p.key)),
    })).filter(g => g.items.length);

    // 顶栏分组片 + 搜索框
    const chipsBox = h("div", { class: "st-chips", role: "tablist", "aria-label": "分组" });
    chipBtns = groups.map((g, pos) => {
      const on = pos === 0;
      const b = h("button", {
        type: "button",
        role: "tab",
        class: "st-chip" + (on ? " is-on" : ""),
        "data-g": String(g.i),
        "aria-selected": String(on),
        text: g.name,
      });
      b.addEventListener("click", () => {
        if (!b.classList.contains("is-off")) scrollToGroup(g.i);
      });
      chipsBox.appendChild(b);
      return b;
    });
    activeGroupIdx = groups.length ? groups[0].i : 0;

    searchField = createField({
      variant: "search",
      placeholder: "搜索配置项",
      value: searchQ,
      debounce: 150,
      onInput: v => {
        searchQ = v;
        applySearch();
      },
      onClear: () => {
        searchQ = "";
        applySearch();
      },
    });
    searchField.el.classList.add("st-search");
    setTip(searchField.el, "中文名或键名，如 视距、rcon；Esc 清空");
    searchField.input.addEventListener("keydown", e => {
      if (e.key === "Escape" && searchField.value) {
        e.preventDefault();
        e.stopPropagation();
        searchField.setValue("", { silent: true });
        searchQ = "";
        applySearch();
      }
    });

    const tb = h("div", { class: "st-tb" }, chipsBox, h("span", { class: "st-sp" }), searchField.el);

    // 列表
    listEl = h("div", { class: "st-list" });
    const whoItems = WHO.map(k => itemMap.get(k)).filter(Boolean);
    if (whoItems.length) {
      listEl.appendChild(h("div", { class: "st-who" }, ...whoItems.map(p => makeBoolControl(p, true))));
    }

    for (const g of groups) {
      const fItems = g.items.filter(p => p.mode !== "bool" && p.mode !== "gamerule");
      const bItems = g.items.filter(p => p.mode === "bool");
      const rItems = g.items.filter(p => p.mode === "gamerule");

      const sec = h("section", { class: "st-g", "data-g": String(g.i), "aria-label": g.name },
        h("div", { class: "st-gh" },
          h("span", { text: g.name }),
          h("span", { class: "st-gn", text: String(g.items.length) }),
        ),
        fItems.length ? h("div", { class: "st-grid" }, ...fItems.map(makeFieldControl)) : null,
        bItems.length ? h("div", { class: "st-bgrid" }, ...bItems.map(p => makeBoolControl(p, false))) : null,
        rItems.length ? h("div", {
          class: "st-grh",
          "data-tip": "服务器运行时通过 /gamerule 即时生效，无需保存；服务器未运行时不可切换",
        }, h("span", { html: icon("bolt") }).firstElementChild, h("span", { text: "游戏规则" })) : null,
        rItems.length ? h("div", { class: "st-bgrid" }, ...rItems.map(makeGameruleControl)) : null,
      );
      listEl.appendChild(sec);
    }

    const scrollWrap = h("div", { class: "st-scroll" }, listEl);
    boxEl = h("section", { class: "st-box", "aria-label": "常用设置" },
      scrollWrap,
      h("div", { class: "st-none", text: "没有匹配的配置项" }),
    );

    savebar = createSavebar({
      ctx,
      dirty: () => dirtyKeys().length,
      why: whyInvalid,
      check: checkBeforeSave,
      save: saveProps,
      discard: discardProps,
    });

    root = h("div", { class: "st-cm" }, tb, boxEl, savebar.el);
    ctx.el.replaceChildren(root);

    vscroll = attachVScroll({ wrap: scrollWrap, list: listEl });
    listEl.addEventListener("scroll", () => {
      closeMenu();
      closePalette();
      syncSpy();
    }, { passive: true });
    chipSlider = createSlider(chipsBox, { itemSelector: ".st-chip.is-on", axis: "x" });
    requestAnimationFrame(() => {
      if (root && root.isConnected) {
        chipSlider.place(false);
        for (const rec of controls.values()) {
          if (rec.seg) rec.seg.place(false);
        }
        vscroll.paint();
        const fk = pendingFocusKey || (shell && typeof shell.consumeFocus === "function" ? shell.consumeFocus() : "");
        if (fk) {
          pendingFocusKey = "";
          focusField(fk);
        }
      }
    });

    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(() => {
        if (!root || !root.isConnected) return;
        chipSlider.place(false);
        for (const rec of controls.values()) {
          if (rec.seg) rec.seg.place(false);
        }
      });
    }

    paintSaveNote();
    savebar.update();
  }

  function renderLoading() {
    ctx.el.replaceChildren(h("div", { class: "st-state" }, skeletonRows({ count: 6, widths: [68, 54, 72, 60, 46, 62] })));
  }

  function renderError(err) {
    const node = errorState("无法加载常用设置", err, { onRetry: () => ctx.run(load) });
    if (node) ctx.el.replaceChildren(h("div", { class: "st-state" }, node));
  }

  // 一条游戏规则现在是开是关：刚拨过、存档还没落盘的按拨的算；否则看存档；世界还没生成时看 server.properties，建世界时用的就是它
  function ruleNow(key, pairMap, defVal) {
    const mine = liveRules.get(inst.name);
    if (mine && mine[key]) {
      if ((diskRules[key] ?? "") === mine[key].disk) return mine[key].val;
      delete mine[key]; // 存档变了，改认存档的
    }
    return String(diskRules[key] ?? pairMap.get(key) ?? defVal);
  }

  async function load() {
    renderLoading();
    try {
      const data = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/properties`);
      const mc = (inst && inst.mc) || "";
      const pairs = Array.isArray(data.pairs) ? data.pairs : [];
      const pairMap = new Map(pairs.map(kv => [kv.key, kv.value ?? ""]));
      noFile = pairs.length === 0;
      diskRules = data.gamerules || {};
      if (!isLive()) liveRules.delete(inst.name);

      items = [];
      itemMap = new Map();
      base = {};
      cur = {};
      grVals = {};
      missing = new Set();

      for (const raw of PROPS_CATALOG) {
        const mode = modeOf(raw, mc);
        if (!mode) continue;
        const p = { ...raw, mode };
        p.spec = specOf(p, mc);
        items.push(p);
        itemMap.set(p.key, p);
        const defVal = defOf(p, mc);
        if (mode === "gamerule") {
          grVals[p.key] = ruleNow(p.key, pairMap, defVal);
        } else if (pairMap.has(p.key)) {
          base[p.key] = pairMap.get(p.key);
          cur[p.key] = pairMap.get(p.key);
        } else {
          missing.add(p.key);
          base[p.key] = defVal;
          cur[p.key] = defVal;
        }
      }

      loaded = true;
      renderPage();
    } catch (e) {
      if (isLeft(e)) return;
      renderError(e);
    }
  }

  ctx.run(load);

  return {
    onInstUpdate(nextInst) {
      const prevStatus = inst && inst.status;
      inst = nextInst;
      if (!loaded) return;
      if (prevStatus !== (inst && inst.status)) {
        if (!isLive()) pendingRestart = false;
        const liveNow = isLive();
        if (!liveNow) liveRules.delete(inst.name);
        for (const rec of grControls.values()) {
          rec.sw.setDisabled(!liveNow, liveNow ? "" : "游戏规则：服务器运行后可切换");
          rec.sw.setTip(tipOf(rec.p));
        }
        paintSaveNote();
      }
    },
    focusField(key) {
      if (loaded) focusField(key);
      else pendingFocusKey = key;
    },
    destroy() {
      clearTimeout(spyTimer);
      closePalette({ instant: true });
      closeMenu({ instant: true });
      hideTip();
      if (vscroll) { vscroll.destroy(); vscroll = null; }
      if (chipSlider) { chipSlider.destroy(); chipSlider = null; }
      if (savebar) { savebar.destroy(); savebar = null; }
      for (const d of destroyables.splice(0)) {
        if (d && typeof d.destroy === "function") d.destroy();
      }
    },
  };
}
