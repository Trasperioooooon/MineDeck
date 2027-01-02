// Modrinth 搜索浏览与待装清单部件（C8 / B3-01）。
// 向导第二步（mode: "draft"）、详情页「插件 / 模组」（mode: "instance"）与工具箱导出 .mrpack（mode: "toolbox"）共用。

import { api as rawApi, isLeft } from "../core/api.js";
import { h } from "../core/dom.js";
import { openLink, openURL } from "../core/host.js";
import { curve, ms, reduced } from "../core/motion.js";
import { icon } from "../lib/icons.js";
import { atLeast, busyWhile } from "../kit/busy.js";
import { setHold } from "../kit/hold.js";
import { attachStrip, attachVScroll } from "../kit/scroll.js";
import { createSlider } from "../kit/slide.js";
import { emptyState, errorState } from "../kit/states.js";
import { removeRow, swapBatch } from "../kit/swap.js";
import { setTip } from "../kit/tip.js";
import { toastErr } from "../kit/toast.js";
import { nounOfCore } from "./inst-util.js";

export const styles = ["parts/mod-cart.css"];

const PAGE_SIZE = 20;
const CAP = 100;
// 核对前置的结果。后端的 unresolved 有两种：清单里挑了、所选核心和版本却没有文件的，放 unavailable；找不到的前置，放 unresolved
const emptyDeps = () => ({ files: [], missing: [], optional: [], conflicts: [], unavailable: [], unresolved: [] });
const sharedHitMeta = new Map(); // projectId -> { client_side, server_side, description, icon_url }

const MOD_CATS = [
  ["", "全部"],
  ["optimization", "优化"],
  ["utility", "实用"],
  ["management", "管理"],
  ["worldgen", "世界生成"],
  ["adventure", "冒险"],
  ["technology", "科技"],
  ["magic", "魔法"],
  ["mobs", "生物"],
  ["equipment", "装备"],
  ["storage", "存储"],
  ["library", "前置库"],
];

const PLUGIN_CATS = [
  ["", "全部"],
  ["management", "管理"],
  ["utility", "实用"],
  ["optimization", "优化"],
  ["economy", "经济"],
  ["social", "聊天社交"],
  ["minigame", "小游戏"],
  ["game-mechanics", "游戏机制"],
  ["worldgen", "世界生成"],
  ["library", "前置库"],
];

/** 下载量：152925564 →「1.5 亿」。 */
export function fmtDownloads(n) {
  const v = Number(n) || 0;
  if (v >= 1e8) return `${+(v / 1e8).toFixed(1)} 亿`;
  if (v >= 1e4) return `${Math.round(v / 1e4)} 万`;
  return String(v);
}

function hueOf(key) {
  let sum = 0;
  for (const ch of String(key || "")) sum += ch.charCodeAt(0);
  return sum % 10;
}

/** 项目的图标瓦片：没有图、图取不到时用首字母加十种深色之一（按 key 定）。资讯页也用。 */
export function makeTile(title, key, iconUrl) {
  const clean = String(title || "?");
  const first = (clean.replace(/^[^A-Za-z]*\s?/, "")[0] || clean[0] || "?").toUpperCase();
  const tile = h("span", {
    class: "mc-tile" + (iconUrl ? " is-img" : ""),
    "data-hue": String(hueOf(key || clean)),
    text: first,
  });
  if (iconUrl) {
    const img = h("img", { src: iconUrl, alt: "", loading: "lazy" });
    img.addEventListener("error", () => {
      tile.classList.remove("is-img");
      img.remove();
    });
    tile.appendChild(img);
  }
  return tile;
}

function makeSkeletonCards(n = 4) {
  const frag = document.createDocumentFragment();
  for (let i = 0; i < n; i++) {
    frag.appendChild(h("div", { class: "mc-card is-skel", "aria-hidden": "true" },
      h("span", { class: "mc-tile" }),
      h("div", { class: "mc-skel-lines" }, h("i"), h("i"), h("i")),
    ));
  }
  return frag;
}

function sideTagOf(hit, noun, isToolbox) {
  if (isToolbox && hit.server_side === "unsupported") return "仅客户端";
  if (noun === "插件") return hit.client_side === "required" ? "需客户端" : "";
  return hit.client_side && hit.client_side !== "required" ? "仅服务端" : "";
}

// 后端给的项目页地址（Modrinth 官网的六种项目页）才给「在 Modrinth 查看」
function modrinthPage(url) {
  return typeof url === "string" && /^https:\/\/modrinth\.com\/(mod|plugin|datapack|shader|resourcepack|modpack)\/[A-Za-z0-9._-]+$/.test(url) ? url : "";
}

function safeModrinthURL(hit) {
  if (hit.project_url && /^https:\/\/modrinth\.com\/(mod|plugin)\/[A-Za-z0-9._-]+$/.test(hit.project_url)) {
    return hit.project_url;
  }
  const t = hit.project_type || (hit.kind === "plugin" ? "plugin" : "mod");
  const slug = hit.slug || hit.project_id || "";
  if (/^(mod|plugin)$/.test(t) && /^[A-Za-z0-9._-]+$/.test(slug) && slug !== "." && slug !== "..") {
    return `https://modrinth.com/${t}/${slug}`;
  }
  return "";
}

/**
 * 创建 Modrinth 搜索与待装清单部件。
 * opts: {
 *   ctx?, mode?: "draft"|"instance"|"toolbox",
 *   core: string, mc: string, coreLabel?: string, inst?: string,
 *   installedIds?: Iterable<string>,
 *   cartTitle?: string, emptyTitle?: string, emptySub?: string,
 *   allowLocal?: boolean,
 *   browseHeadLeft?: Node|null, cartHeadExtra?: Node|null,
 *   onInstall?: () => void,
 *   onChange?: (summary) => void,
 * }
 */
export function createModCart(opts = {}) {
  const api = opts.ctx?.api || rawApi;
  const mode = opts.mode === "instance" || opts.mode === "toolbox" ? opts.mode : "draft";
  const allowLocal = opts.allowLocal !== false;
  let destroyed = false;

  const st = {
    core: opts.core || "paper",
    coreLabel: opts.coreLabel || opts.core || "Paper",
    mc: opts.mc || "1.21.4",
    inst: opts.inst || "",
    installedIds: new Set(opts.installedIds || []),
    cat: "",
    q: "",
    dep: false, // 这次搜的是报缺的前置（从「缺前置」点过来）：第一页没有同名的也要后端说明
    note: null, // 这次搜索后端给的说明（{ note, exact }），重画卡片时带上
    hits: [],
    offset: 0,
    total: 0,
    more: false,
    loading: false,
    loadingMore: false,
    searchErr: null,
    searchSeq: 0,
    depsSeq: 0,
    cart: { count: 0, total: 0, items: [], local: [], draftInst: "" },
    deps: emptyDeps(),
    hitMeta: sharedHitMeta, // projectId -> { client_side, server_side, description, icon_url }
  };

  let searchTimer = 0;
  const pendingProjects = new Set();
  const pendingLocals = new Set();
  const adding = new Set(); // 正在加入清单的项目：后端要先问 Modrinth 才回话，卡片上的图标转着
  let clearing = false;

  // 点了「加入」「移除」「清空」、选了本地文件，清单还没跟着变的有几下；settled() 等它们都落定（失败也算）。
  // 正在读清单不算在内：等它读完就走，会把人没看过的也当成看过的带去装
  let changing = 0;
  let cartGen = 0; // 清单改成过几次
  let loadSeq = 0; // 读过几次清单
  const whenSettled = [];
  function beginChange() {
    changing++;
    let open = true;
    return () => {
      if (!open) return;
      open = false;
      if (--changing === 0) for (const f of whenSettled.splice(0)) f();
    };
  }
  const settled = () => (changing ? new Promise(r => { whenSettled.push(r); }) : Promise.resolve());

  function queryParams(extra = {}) {
    const p = new URLSearchParams();
    if (mode === "instance" && st.inst) p.set("inst", st.inst);
    else if (mode === "toolbox") {
      p.set("cart", "toolbox");
      if (st.core) p.set("core", st.core);
      if (st.mc) p.set("mc", st.mc);
    } else {
      if (st.core) p.set("core", st.core);
      if (st.mc) p.set("mc", st.mc);
    }
    for (const [k, v] of Object.entries(extra)) {
      if (v !== undefined && v !== null && v !== "") p.set(k, String(v));
    }
    return p.toString();
  }

  function bodyTarget(extra = {}) {
    const out = { ...extra };
    if (mode === "instance" && st.inst) out.inst = st.inst;
    else if (mode === "toolbox") {
      out.cart = "toolbox";
      if (st.core) out.core = st.core;
      if (st.mc) out.mc = st.mc;
    } else {
      if (st.core) out.core = st.core;
      if (st.mc) out.mc = st.mc;
    }
    return out;
  }

  function noun() {
    return mode === "toolbox" ? "模组" : nounOfCore(st.core);
  }

  function catsOf() {
    return noun() === "插件" ? PLUGIN_CATS : MOD_CATS;
  }

  function emitChange() {
    if (typeof opts.onChange === "function") opts.onChange(getSummary());
  }

  const pickedIds = () => new Set((st.cart.items || []).map(x => x.projectId));

  // 清单里现有的项目中没有可用版本的：项目 ID → 后端给的原因
  function unavailableItems() {
    const picked = pickedIds();
    return new Map(st.deps.unavailable.filter(u => picked.has(u.projectId)).map(u => [u.projectId, u.reason || "未找到可用版本"]));
  }

  // 找不到的前置。刚把其中一项加进清单、还没重新核对时，它已经有自己的一行
  function missingDeps() {
    const picked = pickedIds();
    return st.deps.unresolved.filter(u => !picked.has(u.projectId));
  }

  function getSummary() {
    const depsCount = (st.deps.files || []).filter(f => f.fromDep).length;
    return {
      count: st.cart.count || 0,
      localCount: (st.cart.local || []).length,
      total: st.cart.total || 0,
      installable: (st.cart.items || []).length + (st.cart.local || []).length - unavailableItems().size, // 不含自动补的前置
      depsCount,
      items: (st.cart.items || []).slice(),
      local: (st.cart.local || []).slice(),
      deps: st.deps,
    };
  }

  // ---- DOM 骨架 ----
  const titleEl = h("h3", { class: "mc-title" });
  const searchInp = h("input", {
    type: "text",
    placeholder: `搜索${noun()}（建议英文名）`,
    autocomplete: "off",
    spellcheck: "false",
    "aria-label": `搜索${noun()}`,
  });
  const searchWrap = h("label", { class: "mc-findin" }, h("span", { html: icon("search") }), searchInp);

  const browseHead = h("div", { class: "mc-head" },
    opts.browseHeadLeft || titleEl,
    h("span", { class: "mc-sp" }),
    searchWrap,
  );

  const chlEl = h("i", { class: "mc-chl", "aria-hidden": "true" });
  const chipsTrack = h("div", { class: "mc-chips" }, chlEl);
  const chipsWrap = h("div", { class: "mc-chips-wrap" }, chipsTrack);
  const chipsStrip = attachStrip(chipsWrap, chipsTrack);
  const chipsSlider = createSlider(chipsTrack, { indicator: chlEl, itemSelector: ".mc-chip.is-on", axis: "x" });

  const gridEl = h("div", { class: "mc-grid" });
  const gridWrap = h("div", { class: "mc-lwrap" }, gridEl);
  const gridScroll = attachVScroll(gridWrap, {
    threshold: 160,
    onMore: () => loadMore(),
  });
  gridScroll.wrap.classList.add("mc-scroll");

  const browseCol = h("div", { class: "mc-col mc-browse" }, browseHead, chipsWrap, gridScroll.wrap);

  // 右栏：待装清单
  const cntEl = h("span", { class: "mc-cnt" });
  const clrBtn = h("button", { type: "button", class: "mc-clr", text: "清空" });
  clrBtn.inert = true; // 清单画出来以前先当空的，见 paintCart 里 is-has 那一行
  const cartTitleEl = h("h3", { class: "mc-title" }, opts.cartTitle || "待装清单", cntEl);
  const cartHead = h("div", { class: "mc-head" },
    cartTitleEl,
    h("span", { class: "mc-sp" }),
    clrBtn,
    opts.cartHeadExtra || null,
  );

  const emptyEl = h("div", { class: "mc-cempty" });
  const cartListEl = h("div", { class: "mc-clist" }, emptyEl);
  const cartWrap = h("div", { class: "mc-lwrap" }, cartListEl);
  const cartScroll = attachVScroll(cartWrap);
  cartScroll.wrap.classList.add("mc-scroll");

  const noteEl = h("div", { class: "mc-cnote" });

  const fileInput = h("input", { type: "file", accept: ".jar", multiple: true, hidden: true });
  const dropEl = allowLocal
    ? h("button", { type: "button", class: "mc-drop" },
      h("span", { html: icon("folder") }),
      h("span", { text: "拖入 .jar 文件，或点击选择本地文件" }),
    )
    : null;

  const installBtn = mode === "instance" && typeof opts.onInstall === "function"
    ? h("button", { type: "button", class: "k-btn k-btn-pri mc-install-btn", text: "全部安装" })
    : null;

  const cartCol = h("div", { class: "mc-col mc-cart" },
    cartHead,
    cartScroll.wrap,
    noteEl,
    dropEl,
    fileInput,
    installBtn,
  );

  const rootEl = h("div", { class: "mc-root" }, browseCol, cartCol);

  // ---- 标题与分类片 ----
  function paintTitle() {
    if (opts.browseHeadLeft) return;
    const n = noun();
    const catPair = catsOf().find(([k]) => k === st.cat);
    const main = st.q.trim()
      ? `搜索「${st.q.trim()}」`
      : catPair && st.cat
        ? (st.cat === "library" ? catPair[1] : `${catPair[1]}类${n}`)
        : `热门${n}`;
    titleEl.replaceChildren(
      main,
      h("span", { class: "mc-sub", text: `适配 ${st.coreLabel} ${st.mc} · Modrinth` }),
    );
  }

  function paintEmptyHint() {
    const n = noun();
    const t = opts.emptyTitle || `暂未选择任何${n}`;
    if (mode === "instance") {
      emptyEl.replaceChildren(h("b", { text: t }));
      return;
    }
    const sub = opts.emptySub || `点击左侧 + 添加，前置依赖将自动补全。\n可跳过，建服后随时管理。`;
    emptyEl.replaceChildren(
      h("b", { text: t }),
      ...sub.split("\n").flatMap((line, i) => (i > 0 ? [h("br"), line] : [line])),
    );
  }

  function rebuildChips() {
    const cats = catsOf();
    const nodes = [chlEl];
    cats.forEach(([key, label]) => {
      const btn = h("button", {
        type: "button",
        class: "mc-chip" + (st.cat === key ? " is-on" : ""),
        text: label,
        "data-cat": key,
      });
      btn.addEventListener("click", () => {
        if (st.cat === key) return;
        const prevIdx = cats.findIndex(([k]) => k === st.cat);
        const nextIdx = cats.findIndex(([k]) => k === key);
        st.cat = key;
        st.dep = false;
        chipsTrack.querySelectorAll(".mc-chip").forEach(c => c.classList.toggle("is-on", c.dataset.cat === key));
        chipsSlider.place(true);
        paintTitle();
        runSearch(nextIdx > prevIdx ? 1 : -1);
      });
      nodes.push(btn);
    });
    chipsTrack.replaceChildren(...nodes);
    requestAnimationFrame(() => {
      chipsStrip.paint();
      chipsSlider.place(false);
    });
  }

  // ---- 浏览卡片渲染 ----
  function cartIdSet() {
    const s = new Set();
    for (const it of st.cart.items || []) s.add(it.projectId);
    for (const f of st.deps.files || []) if (f.fromDep) s.add(f.projectId);
    return s;
  }

  function makeCardEl(hit) {
    const pickedSet = cartIdSet();
    const id = hit.project_id;
    const isDone = mode === "instance" && st.installedIds.has(id);
    const isIn = !isDone && pickedSet.has(id);
    const n = noun();
    const side = sideTagOf(hit, n, mode === "toolbox");
    const url = safeModrinthURL(hit);

    let extEl = null;
    if (url) {
      extEl = h("a", {
        class: "mc-ext",
        href: url,
        target: "_blank",
        rel: "noopener noreferrer",
        "aria-label": `在 Modrinth 查看 ${hit.title} 的介绍`,
        html: icon("share"),
      });
      setTip(extEl, "在 Modrinth 查看介绍");
      extEl.addEventListener("click", e => {
        e.stopPropagation(); // 点外链不算点卡片
        openLink(e, url);
      });
    }

    const descEl = h("div", { class: "mc-desc", text: hit.description || "" });
    if (hit.description) setTip(descEl, hit.description);

    const card = h("div", {
      class: "mc-card" + (isIn ? " is-in" : "") + (isDone ? " is-done" : ""),
      role: "button",
      tabindex: isDone ? "-1" : "0",
      "data-pid": id,
    },
      makeTile(hit.title, hit.slug || id, hit.icon_url),
      h("div", { class: "mc-info" },
        h("div", { class: "mc-name-row" },
          h("span", { class: "mc-name", text: hit.title }),
          extEl,
        ),
        descEl,
        h("div", { class: "mc-meta" },
          h("span", { html: icon("download") }),
          h("span", { text: fmtDownloads(hit.downloads) }),
          side ? h("span", { text: `· ${side}` }) : null,
        ),
      ),
      isDone
        ? h("span", { class: "mc-done-lbl", text: "已安装" })
        : h("span", { class: "mc-add" }),
    );

    if (!isDone) {
      paintAdd(card.querySelector(".mc-add"), id, isIn);
      const toggle = () => toggleProject(hit);
      card.addEventListener("click", toggle);
      card.addEventListener("keydown", e => {
        if (e.target !== card) return; // 卡片里的外链按回车是打开介绍，不是加进清单
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          toggle();
        }
      });
    }
    return card;
  }

  // 后端给的说明（关键词对上的项目没列出来、搜不到）：结果是空的时用空状态，有结果时在最上面占一行
  function noteLink(res) {
    const url = modrinthPage(res?.exact?.project_url);
    return url ? { label: "在 Modrinth 查看", onClick: () => openURL(url) } : null;
  }

  function makeNoteEl(res) {
    const note = res.note;
    const link = noteLink(res);
    return h("div", { class: "mc-gnote", role: "note" },
      h("span", { html: icon("info") }),
      h("span", { class: "mc-gnote-t", text: [note.why, note.next].filter(Boolean).join("") }),
      link ? h("button", { type: "button", class: "k-link", text: link.label, onclick: link.onClick }) : null,
    );
  }

  function makeEmptyEl(res) {
    if (res?.note?.why) {
      return h("div", { class: "mc-grid-msg" }, emptyState({
        icon: "search",
        title: res.note.why,
        subtitle: res.note.next || "",
        secondary: noteLink(res),
      }));
    }
    return h("div", { class: "mc-grid-msg", text: `未找到匹配的${noun()}，请更换关键词或分类` });
  }

  function makeEndEl() {
    const shown = st.hits.length;
    const text = !st.cat && !st.q.trim() && st.total > CAP
      ? `仅展示热门前 ${CAP} 项，更多内容可通过搜索或分类查找`
      : `已显示全部 ${shown} 项`;
    return h("div", { class: "mc-gend", text });
  }

  function filterVisibleHits(hits) {
    // 「全部」里如果返回带了 categories，藏掉仅属于前置库的项目（与草图一致）
    if (st.cat || st.q.trim()) return hits;
    return hits.filter(x => !(Array.isArray(x.categories) && x.categories.length === 1 && x.categories[0] === "library"));
  }

  function paintCardStates() {
    const pickedSet = cartIdSet();
    gridEl.querySelectorAll(".mc-card[data-pid]").forEach(el => {
      if (el.classList.contains("is-done")) return;
      const on = pickedSet.has(el.dataset.pid);
      el.classList.toggle("is-in", on);
      paintAdd(el.querySelector(".mc-add"), el.dataset.pid, on);
    });
  }
  function paintAdd(el, id, isIn) {
    const look = isIn ? "check" : adding.has(id) ? "spinner" : "plus";
    if (!el || el._look === look) return;
    el._look = look;
    el.innerHTML = icon(look, look === "spinner" ? "k-spin" : "");
  }

  // ---- 搜索与翻页 ----
  // 换分类、换关键词时旧列表先留着：过了 150 毫秒新结果还没回来，旧的变淡、点不了，回来得快的看不出来。
  // 变淡加在外面这层：换内容时淡出的是 gridEl 自己，而且从不透明开始，加在它身上换的那一下会先闪亮
  let staleTimer = 0; // 只归最近一次搜索管：上一次的结果正在换上时又点了别的分类，换完不能把这一次的计时清掉
  const setStale = on => {
    gridWrap.classList.toggle("is-stale", on);
    gridEl.inert = on;
  };
  // retry 是点了重试：骨架至少露面 --dur-refresh，又马上失败的才看得出点过
  async function runSearch(dir = 0, retry = false) {
    const seq = ++st.searchSeq;
    st.loading = true;
    st.loadingMore = false;
    st.searchErr = null;
    st.offset = 0;

    clearTimeout(staleTimer);
    if (st.hits.length) {
      staleTimer = setTimeout(setStale, 150, true);
    } else {
      setStale(false);
      gridEl.replaceChildren(makeSkeletonCards(6));
      gridScroll.paint();
    }

    try {
      const qs = queryParams({ q: st.q.trim(), category: st.cat, offset: 0, dep: st.dep && st.q.trim() ? "1" : "" });
      const job = api.get(`/api/modcart/search?${qs}`);
      const res = await (retry ? atLeast(job) : job);
      if (destroyed || seq !== st.searchSeq) return;
      const rawHits = Array.isArray(res?.hits) ? res.hits : [];
      for (const hit of rawHits) st.hitMeta.set(hit.project_id, hit);
      st.hits = filterVisibleHits(rawHits);
      st.note = res?.note?.why ? { note: res.note, exact: res.exact || null } : null;
      st.total = Number(res?.total) || st.hits.length;
      st.offset = (Number(res?.offset) || 0) + PAGE_SIZE;
      st.more = !!res?.more && st.offset < CAP;

      clearTimeout(staleTimer);
      await swapBatch(gridEl, el => {
        if (seq !== st.searchSeq && (st.searchErr || !st.hits.length)) return; // 淡出的时候又搜了别的，那一次已经报错或放了骨架：不盖上去
        // 旧列表或占位卡淡出时，滚动控制器量到的仍是旧高度。换上本次结果后才能判断是否需要翻页。
        if (seq === st.searchSeq) st.loading = false;
        setStale(false); // 这时旧的已经淡出
        if (!st.hits.length) {
          el.replaceChildren(makeEmptyEl(res));
          return;
        }
        const frag = document.createDocumentFragment();
        if (res?.note?.why) frag.appendChild(makeNoteEl(res));
        for (const hit of st.hits) frag.appendChild(makeCardEl(hit));
        if (!st.more) frag.appendChild(makeEndEl());
        el.replaceChildren(frag);
      }, { dir, scrollContainer: gridScroll.list });
      gridScroll.paint();
      if ((st.cart.items || []).length > 0) paintCart(false);
    } catch (e) {
      if (isLeft(e) || destroyed || seq !== st.searchSeq) return;
      st.loading = false;
      st.searchErr = e;
      st.hits = []; // 旧列表换成了报错：重试时出骨架，也不再接着加载它的下一页
      st.more = false;
      clearTimeout(staleTimer);
      setStale(false);
      gridEl.replaceChildren(h("div", { class: "mc-grid-msg" },
        errorState(`加载 Modrinth ${noun()}列表失败`, e, { onRetry: () => runSearch(0, true) }),
      ));
      gridScroll.paint();
    }
  }

  async function loadMore() {
    if (destroyed || st.loading || st.loadingMore || !st.more || st.offset >= CAP) return;
    const seq = st.searchSeq;
    st.loadingMore = true;
    const skelFrag = makeSkeletonCards(4);
    gridEl.appendChild(skelFrag);
    gridScroll.paint();

    try {
      const nextOffset = Math.min(80, st.offset);
      const qs = queryParams({ q: st.q.trim(), category: st.cat, offset: nextOffset });
      const res = await api.get(`/api/modcart/search?${qs}`);
      if (destroyed || seq !== st.searchSeq) return;
      gridEl.querySelectorAll(".mc-card.is-skel").forEach(el => el.remove());
      const rawHits = Array.isArray(res?.hits) ? res.hits : [];
      for (const hit of rawHits) st.hitMeta.set(hit.project_id, hit);
      const existing = new Set(st.hits.map(x => x.project_id));
      const added = filterVisibleHits(rawHits).filter(x => !existing.has(x.project_id));
      st.hits.push(...added);
      st.offset = (Number(res?.offset) || nextOffset) + PAGE_SIZE;
      st.more = !!res?.more && st.offset < CAP;

      const frag = document.createDocumentFragment();
      const newEls = [];
      for (const hit of added) {
        const card = makeCardEl(hit);
        newEls.push(card);
        frag.appendChild(card);
      }
      if (!st.more) frag.appendChild(makeEndEl());
      gridEl.appendChild(frag);
      if ((st.cart.items || []).length > 0) paintCart(false);

      if (!reduced() && newEls.length) {
        const dur = ms("--dur-in") || 220;
        const gap = ms("--stagger") || 22;
        const easeOut = curve("--ease-out");
        newEls.forEach((el, idx) => {
          el.animate(
            [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
            { duration: dur, delay: Math.min(idx, 9) * gap, easing: easeOut, fill: "backwards" },
          );
        });
      }
      st.loadingMore = false;
      gridScroll.paint();
    } catch (e) {
      if (isLeft(e) || destroyed || seq !== st.searchSeq) return;
      gridEl.querySelectorAll(".mc-card.is-skel").forEach(el => el.remove());
      st.loadingMore = false;
      toastErr(`加载更多${noun()}失败`, e);
      gridScroll.paint();
    }
  }

  // ---- 待装清单与前置依赖 ----
  // 行里的标记和说明。核对前置以后同一行会变（没有可用版本、又能装了），新画的行和已有的行都走这里
  function paintRowState(row, entry) {
    const nameEl = row.querySelector(".mc-crow-name"), whyEl = row.querySelector(".mc-crow-why");
    let tagEl = nameEl.querySelector(".mc-ftag");
    if (!entry.badge) tagEl?.remove();
    else {
      if (!tagEl) nameEl.appendChild(tagEl = h("span"));
      tagEl.className = "mc-ftag" + (entry.warn ? " mc-ftag-warn" : "");
      tagEl.textContent = entry.badge;
    }
    whyEl.classList.toggle("is-warn", !!entry.warn);
    whyEl.textContent = entry.why || "";
    if ((whyEl.dataset.tip || "") !== (entry.whyTip || "")) setTip(whyEl, entry.whyTip);
  }

  function makeCartRow(entry) {
    const row = h("div", { class: "mc-crow", "data-rk": entry.key },
      makeTile(entry.title, entry.tileKey, entry.icon),
      h("div", { class: "mc-info" },
        h("div", { class: "mc-crow-name" }, h("span", { text: entry.title })),
        h("div", { class: "mc-crow-why" }),
      ),
    );
    paintRowState(row, entry);
    if (entry.onRemove) {
      const rmBtn = h("button", {
        type: "button",
        class: "mc-unpick",
        "aria-label": `从清单移除 ${entry.title}`,
        html: icon("x"),
      });
      setTip(rmBtn, "移除");
      rmBtn.addEventListener("click", e => {
        e.stopPropagation();
        entry.onRemove(row);
      });
      row.appendChild(rmBtn);
    } else if (entry.onAdd) {
      const addBtn = h("button", {
        type: "button",
        class: "mc-unpick",
        "aria-label": `将 ${entry.title} 加入清单`,
        html: icon("plus"),
      });
      setTip(addBtn, "加入待装清单");
      addBtn.addEventListener("click", e => {
        e.stopPropagation();
        busyWhile(addBtn, entry.onAdd);
      });
      row.appendChild(addBtn);
    }
    return row;
  }

  function buildDesiredRows() {
    const n = noun();
    const rows = [];
    const directIds = pickedIds();
    const unavailable = unavailableItems();

    for (const it of st.cart.items || []) {
      const lost = unavailable.get(it.projectId);
      const meta = st.hitMeta.get(it.projectId);
      const cs = meta?.client_side || it.clientSide || "";
      const ss = meta?.server_side || it.serverSide || "";
      let why = meta?.description || "";
      if (mode === "toolbox" && ss === "unsupported") why = "仅客户端，服务端无需安装";
      else if (n === "插件" && cs === "required") why = "需客户端同步安装";
      else if (n === "模组" && cs && cs !== "required") why = "仅服务端，客户端无需安装";
      rows.push({
        key: "mr:" + it.projectId,
        title: it.title || it.slug || it.projectId,
        tileKey: it.slug || it.projectId,
        icon: it.icon || meta?.icon_url || "",
        ...(lost ? { badge: "无可用版本", warn: true, why: lost, whyTip: lost } : { why }),
        onRemove: rowEl => removeProject(it.projectId, rowEl),
      });
    }

    for (const f of st.deps.files || []) {
      if (!f.fromDep || directIds.has(f.projectId)) continue;
      rows.push({
        key: "dep:" + f.projectId,
        title: f.title || f.slug || f.projectId,
        tileKey: f.slug || f.projectId,
        icon: "",
        badge: "前置",
        why: f.dependencyOf ? `${f.dependencyOf} 的前置依赖` : "自动补全的必需前置",
      });
    }

    for (const loc of st.cart.local || []) {
      rows.push({
        key: "loc:" + loc.sha1,
        title: loc.title || loc.fileName,
        tileKey: loc.fileName || loc.sha1,
        icon: "",
        badge: loc.warn ? "注意" : "本地",
        warn: !!loc.warn,
        why: loc.warn || loc.fileName,
        whyTip: loc.warn || loc.fileName,
        onRemove: rowEl => removeLocal(loc.sha1, rowEl),
      });
    }

    for (const u of missingDeps()) {
      rows.push({
        key: "unr:" + u.projectId,
        title: u.title || u.projectId,
        tileKey: u.projectId,
        icon: "",
        badge: "未找到",
        warn: true,
        why: u.reason || "未找到可用版本",
        whyTip: u.reason || "未找到可用版本",
      });
    }

    return rows;
  }

  function paintCart(animateClear = false) {
    const desired = buildDesiredRows();
    const desiredKeys = new Set(desired.map(r => r.key));
    const existingRows = [...cartListEl.querySelectorAll(".mc-crow:not(.is-out)")];
    const gone = existingRows.filter(r => !desiredKeys.has(r.dataset.rk));

    if (animateClear && gone.length && !reduced()) {
      let delay = 0;
      let gap = 90;
      const easeIn = curve("--ease-in");
      gone.forEach((r, idx) => {
        r.classList.add("is-out");
        const anim = r.animate(
          [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(40px)" }],
          { duration: 220, delay, easing: easeIn, fill: "forwards" },
        );
        delay += gap;
        gap = Math.max(16, Math.round(gap * 0.75));
        if (idx === gone.length - 1) {
          anim.onfinish = () => {
            gone.forEach(x => x.remove());
            cartScroll.paint();
          };
        }
      });
    } else {
      gone.forEach((r, idx) => {
        r.classList.add("is-out");
        removeRow(r, { slide: 32, gap: 4, delay: idx * 40 }).then(() => cartScroll.paint());
      });
    }

    // 清除旧的可选前置分组
    cartListEl.querySelectorAll(".mc-opt-el").forEach(x => x.remove());

    for (const entry of desired) {
      const prev = cartListEl.querySelector(`.mc-crow[data-rk="${CSS.escape(entry.key)}"]:not(.is-out)`);
      if (prev) {
        paintRowState(prev, entry);
        continue;
      }
      const row = makeCartRow(entry);
      cartListEl.appendChild(row);
      if (!reduced()) {
        row.animate(
          [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
          { duration: ms("--dur-in") || 220, easing: curve("--ease-out"), fill: "backwards" },
        );
      }
    }

    // 详情页模式展示可选前置
    if (mode === "instance" && Array.isArray(st.deps.optional) && st.deps.optional.length) {
      const directSet = cartIdSet();
      const optsList = st.deps.optional.filter(o => o.project && !directSet.has(o.project.projectId) && !st.installedIds.has(o.project.projectId));
      if (optsList.length) {
        cartListEl.appendChild(h("div", { class: "mc-sec-h mc-opt-el", text: "可选前置" }));
        for (const o of optsList) {
          const prj = o.project;
          const row = makeCartRow({
            key: "opt:" + prj.projectId,
            title: prj.title || prj.slug || prj.projectId,
            tileKey: prj.slug || prj.projectId,
            icon: prj.icon || "",
            why: o.dependencyOf ? `${o.dependencyOf} 推荐搭配` : "可选前置",
            onAdd: () => addProjectById(prj.projectId),
          });
          row.classList.add("mc-opt-el");
          cartListEl.appendChild(row);
        }
      }
    }

    // 计数、清空按钮与底部说明
    const totalCount = (st.cart.items || []).length + (st.cart.local || []).length
      + (st.deps.files || []).filter(f => f.fromDep && !(st.cart.items || []).some(i => i.projectId === f.projectId)).length;
    cntEl.textContent = totalCount ? ` · ${totalCount}` : "";
    cartCol.classList.toggle("is-has", totalCount > 0);
    clrBtn.inert = totalCount === 0; // 清单空着时「清空」是透明的（mod-cart.css），Tab 也不该停上去
    // 上限写在标题的悬停里，数字用后端给的（modcart.MaxItems），不另抄一份
    const max = Number(st.cart.max) || 0;
    const limitTip = `最多 ${max} 项（Modrinth 上挑的和从电脑添加的合计）`;
    if (max > 0 && cartTitleEl.dataset.tip !== limitTip) setTip(cartTitleEl, limitTip);

    const conflicts = (st.deps.conflicts || []).length;
    const unavailable = unavailableItems().size;
    const missing = missingDeps().length;
    let clientNeed = 0;
    for (const it of st.cart.items || []) {
      const m = st.hitMeta.get(it.projectId);
      const cs = m?.client_side || it.clientSide || "";
      if (cs === "required") clientNeed++;
    }

    noteEl.classList.remove("is-warn");
    if (conflicts > 0) {
      noteEl.classList.add("is-warn");
      noteEl.innerHTML = `${icon("warn")}<span>存在 ${conflicts} 处冲突，安装前请确认</span>`;
    } else if (unavailable > 0 || missing > 0) {
      const lost = `${unavailable} 项无可用版本`, lack = `${missing} 项前置未找到`;
      const parts = mode === "toolbox" // 工具箱只导出，没有安装这一步
        ? [[unavailable && lost, missing && lack].filter(Boolean).join("、") + "，导出时将跳过"]
        : [unavailable && `可安装 ${totalCount - unavailable} 项，${lost}`, missing && `${lack}，安装时将跳过`].filter(Boolean);
      noteEl.classList.add("is-warn");
      noteEl.innerHTML = `${icon("warn")}<span>${parts.join("；")}</span>`;
    } else if (clientNeed > 0) {
      noteEl.innerHTML = `${icon("info")}<span>其中 ${clientNeed} 项需客户端同步安装</span>`;
    } else {
      noteEl.replaceChildren();
    }

    if (installBtn) {
      const { installable, items, local } = getSummary();
      installBtn.textContent = installable ? `全部安装 · ${installable}` : "全部安装";
      setHold(installBtn, items.length + local.length ? "" : `待装清单为空，请先添加${noun()}`, { passive: false });
    }

    paintCardStates();
    cartScroll.paint();
    emitChange();
  }

  async function refreshDeps() {
    const seq = ++st.depsSeq;
    const hasAny = (st.cart.items || []).length > 0 || (st.cart.local || []).length > 0;
    if (!hasAny) {
      st.deps = emptyDeps();
      paintCart(false);
      return;
    }
    try {
      const qs = queryParams();
      const res = await api.get(`/api/modcart/deps?${qs}`);
      if (destroyed || seq !== st.depsSeq) return;
      const picked = pickedIds();
      const unresolved = Array.isArray(res?.unresolved) ? res.unresolved : [];
      st.deps = {
        files: Array.isArray(res?.files) ? res.files : [],
        missing: Array.isArray(res?.missing) ? res.missing : [],
        optional: Array.isArray(res?.optional) ? res.optional : [],
        conflicts: Array.isArray(res?.conflicts) ? res.conflicts : [],
        unavailable: unresolved.filter(u => picked.has(u.projectId)),
        unresolved: unresolved.filter(u => !picked.has(u.projectId)),
      };
      paintCart(false);
    } catch (e) {
      if (!isLeft(e) && !destroyed && seq === st.depsSeq) {
        // 依赖接口偶发失败不阻断清单显示
        paintCart(false);
      }
    }
  }

  async function awaitPendingClear() {
    if (typeof opts.waitForClear === "function") {
      await opts.waitForClear();
    }
  }

  async function loadCart() {
    const my = ++loadSeq;
    try {
      await awaitPendingClear();
      if (destroyed) return;
      let res, at;
      do {
        at = cartGen;
        res = await api.get(`/api/modcart?${queryParams()}`);
        if (destroyed || my !== loadSeq) return;
      } while (at !== cartGen); // 读的途中清单改成过：读回来的可能是改之前的，再读一遍
      st.cart = res || { count: 0, total: 0, items: [], local: [] };
      paintCart(false);
      await refreshDeps();
    } catch (e) {
      if (!isLeft(e) && !destroyed) toastErr("读取待装清单失败", e);
    }
  }

  // 改清单的接口回的是改完以后的整份
  function cartChanged(res) {
    cartGen++;
    st.cart = res || st.cart;
  }

  async function addProjectById(projectId) {
    if (pendingProjects.has(projectId) || clearing) return;
    pendingProjects.add(projectId);
    adding.add(projectId);
    paintCardStates();
    const done = beginChange();
    try {
      await awaitPendingClear();
      if (destroyed) return;
      const res = await api.post("/api/modcart", bodyTarget({ projectIds: [projectId] }));
      if (destroyed) return;
      adding.delete(projectId);
      cartChanged(res);
      paintCart(false);
      done(); // 后面算前置要连 Modrinth，不用等
      await refreshDeps();
    } catch (e) {
      if (!isLeft(e) && !destroyed) toastErr(`加入待装清单失败`, e);
    } finally {
      done();
      pendingProjects.delete(projectId);
      if (adding.delete(projectId) && !destroyed) paintCardStates(); // 没加成
    }
  }

  async function removeEntry(pendingSet, key, rowEl, endpoint, payload, errMsg) {
    if (pendingSet.has(key) || clearing) return;
    pendingSet.add(key);
    const done = beginChange();
    try {
      if (rowEl && !rowEl.classList.contains("is-out")) {
        rowEl.classList.add("is-out");
        removeRow(rowEl, { slide: 32, gap: 4 }).then(() => cartScroll.paint());
      }
      const res = await api.post(endpoint, bodyTarget(payload));
      if (destroyed) return;
      cartChanged(res);
      paintCart(false);
      done();
      await refreshDeps();
    } catch (e) {
      if (!isLeft(e) && !destroyed) {
        toastErr(errMsg, e);
        if (rowEl) rowEl.remove();
        paintCart(false);
      }
    } finally {
      done();
      pendingSet.delete(key);
    }
  }

  function removeProject(projectId, rowEl) {
    return removeEntry(pendingProjects, projectId, rowEl, "/api/modcart/remove", { projectId }, "从清单移除失败");
  }

  function removeLocal(sha1, rowEl) {
    return removeEntry(pendingLocals, sha1, rowEl, "/api/modcart/local/remove", { sha1 }, "移除本地文件失败");
  }

  async function toggleProject(hit) {
    const id = hit.project_id;
    if (pendingProjects.has(id) || clearing) return;
    st.hitMeta.set(id, hit);
    const inDirect = (st.cart.items || []).some(x => x.projectId === id);
    if (inDirect) {
      await removeProject(id, null);
    } else {
      await addProjectById(id);
    }
  }

  async function clearCart() {
    if (clearing) return;
    clearing = true;
    const done = beginChange();
    try {
      await awaitPendingClear();
      if (destroyed) return;
      const res = await api.post("/api/modcart/clear", bodyTarget());
      if (destroyed) return;
      cartChanged(res || { count: 0, total: 0, items: [], local: [] });
      st.deps = emptyDeps();
      paintCart(true);
    } catch (e) {
      if (!isLeft(e) && !destroyed) toastErr("清空待装清单失败", e);
    } finally {
      done();
      clearing = false;
    }
  }

  // 待装清单满了：剩下的 jar 不再一个个传上去、一个个被拒（一次拖进几十个时会弹几十条一样的报错），合成一条说明
  function reportFull(rest) {
    const max = Number(st.cart.max) || 0;
    const left = rest.filter(f => f.name.toLowerCase().endsWith(".jar")).length;
    toastErr(`待装清单已满，还有 ${left} 个文件没有添加`, `${max ? `待装清单最多放 ${max} 项（Modrinth 上挑的和从电脑添加的合计）。` : ""}先安装这一批，装完清单会空出来`);
  }

  async function uploadLocalFiles(files) {
    const done = beginChange();
    try { await uploadEach(Array.from(files || [])); } finally { done(); }
    if (!destroyed) await refreshDeps();
  }

  async function uploadEach(list) {
    await awaitPendingClear();
    if (destroyed) return;
    for (let i = 0; i < list.length; i++) {
      const file = list[i];
      if (!file.name.toLowerCase().endsWith(".jar")) {
        toastErr(`「${file.name}」不是 .jar 文件`, "请拖入或选择 .jar 格式的插件或模组文件");
        continue;
      }
      const max = Number(st.cart.max) || 0;
      if (max > 0 && (Number(st.cart.total) || 0) >= max) {
        reportFull(list.slice(i));
        break;
      }
      const fd = new FormData();
      fd.append("file", file);
      const tgt = bodyTarget();
      for (const [k, v] of Object.entries(tgt)) {
        if (v !== undefined && v !== null && v !== "") fd.append(k, String(v));
      }
      try {
        const res = await api.upload("/api/modcart/local", fd);
        if (destroyed) return;
        cartChanged(res);
        paintCart(false);
      } catch (e) {
        if (isLeft(e) || destroyed) return;
        // 清单在别处被加满了（这边的计数还没跟上）：同上，剩下的不再传
        if (e?.status === 400 && String(e.raw || e.message || "").includes("待装清单最多放")) {
          reportFull(list.slice(i));
          break;
        }
        toastErr(`添加本地文件「${file.name}」失败`, e);
      }
    }
  }

  // ---- 事件绑定 ----
  searchInp.addEventListener("input", () => {
    st.q = searchInp.value;
    st.dep = false;
    paintTitle();
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      if (!destroyed) runSearch(0);
    }, 180);
  });

  clrBtn.addEventListener("click", () => {
    if (cartCol.classList.contains("is-has")) clearCart();
  });

  if (dropEl) {
    dropEl.addEventListener("click", () => {
      fileInput.value = "";
      fileInput.click();
    });
    fileInput.addEventListener("change", () => {
      if (fileInput.files?.length) uploadLocalFiles(fileInput.files);
    });
    dropEl.addEventListener("dragover", e => {
      e.preventDefault();
      dropEl.classList.add("is-over");
    });
    dropEl.addEventListener("dragleave", () => dropEl.classList.remove("is-over"));
    dropEl.addEventListener("drop", e => {
      e.preventDefault();
      dropEl.classList.remove("is-over");
      if (e.dataTransfer?.files?.length) uploadLocalFiles(e.dataTransfer.files);
    });
  }

  if (installBtn) {
    installBtn.addEventListener("click", () => {
      if (installBtn.getAttribute("aria-disabled") === "true") return;
      opts.onInstall();
    });
  }

  // ---- 初始化 ----
  paintTitle();
  paintEmptyHint();
  rebuildChips();
  loadCart();
  let offCtx = null;
  function destroy() {
    if (destroyed) return;
    destroyed = true;
    const off = offCtx;
    offCtx = null;
    if (off) off();
    clearTimeout(searchTimer);
    clearTimeout(staleTimer);
    chipsStrip.destroy();
    chipsSlider.destroy();
    gridScroll.destroy();
    cartScroll.destroy();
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

  if (!destroyed) {
    runSearch(0);
  }

  return {
    el: rootEl,
    getSummary,
    settled,
    reload: loadCart, // 只重取清单，不动搜索结果
    setTarget({ core, mc, coreLabel, inst } = {}) {
      if (destroyed) return;
      const prevNoun = noun();
      if (core !== undefined) st.core = core;
      if (mc !== undefined) st.mc = mc;
      if (coreLabel !== undefined) st.coreLabel = coreLabel;
      if (inst !== undefined) st.inst = inst;
      const nextNoun = noun();
      if (prevNoun !== nextNoun) {
        st.cat = "";
        searchInp.placeholder = `搜索${nextNoun}（建议英文名）`;
        searchInp.setAttribute("aria-label", `搜索${nextNoun}`);
        rebuildChips();
        paintEmptyHint();
      }
      paintTitle();
      loadCart();
      runSearch(0);
    },
    setInstalledIds(ids) {
      if (destroyed) return;
      st.installedIds = new Set(ids || []);
      // 更新现有卡片的「已安装」状态
      if (st.hits.length) {
        const frag = document.createDocumentFragment();
        if (st.note) frag.appendChild(makeNoteEl(st.note));
        for (const hit of st.hits) frag.appendChild(makeCardEl(hit));
        if (!st.more) frag.appendChild(makeEndEl());
        gridEl.replaceChildren(frag);
      }
    },
    // opts.dep：搜的是报缺的前置（「缺前置」标记点过来的）。改搜索词、换类别以后就不算了
    searchFor(query, { dep = false } = {}) {
      if (destroyed) return;
      st.q = String(query || "");
      st.dep = !!dep;
      st.cat = "";
      searchInp.value = st.q;
      chipsTrack.querySelectorAll(".mc-chip").forEach(c => c.classList.toggle("is-on", c.dataset.cat === ""));
      chipsSlider.place(true);
      paintTitle();
      runSearch(0);
    },
    refresh() {
      if (destroyed) return;
      loadCart();
      runSearch(0);
    },
    clear: clearCart,
    destroy,
  };
}
