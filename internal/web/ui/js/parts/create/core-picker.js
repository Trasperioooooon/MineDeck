// 核心与版本选择部件（新建向导第一步、导入地图第二步与接管本地服「识别有误？更改」共用）。
// - 玩法四卡 + 三列面板模式（createCorePicker）：不包含 `other`（按原样启动），支持地图导入版本筛选（B3-12）。
// - 紧凑核心片 + 版本下拉组合框模式（createCompactCoreEditor）：支持 includeOther=true（B3-16 / B3-17）。

import { isLeft } from "../../core/api.js";
import { h, tr } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { curve, ms, reduced } from "../../core/motion.js";
import { icon } from "../../lib/icons.js";
import { CORES as PIXEL_CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { atLeast } from "../../kit/busy.js";
import { keepPlaced, placeBox } from "../../kit/place.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { createSlider } from "../../kit/slide.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { setTip, showTip } from "../../kit/tip.js";
import { MOD_CORES, isProxyCore, nounOfCore } from "../../parts/inst-util.js";

export { isProxyCore, nounOfCore };

export const PLAY_GROUPS = [
  {
    id: "vanilla",
    get title() { return tr("create.core.vanilla", "原版"); },
    get sub() { return tr("create.core.vanillaTip", "官方原版核心，无插件与模组"); },
    ico: "vanilla", cores: ["vanilla"], rec: "vanilla",
  },
  {
    id: "plugin",
    get title() { return tr("create.core.plugins", "插件"); },
    get sub() { return tr("create.core.pluginsTip", "插件与优化，原版直连"); },
    ico: "paper", cores: ["paper", "purpur", "leaves", "folia"], rec: "paper",
  },
  {
    id: "mod",
    get title() { return tr("create.core.mods", "模组"); },
    get sub() { return tr("create.core.modsTip", "模组扩展，各类整合包"); },
    ico: "neoforge", cores: ["neoforge", "fabric", "forge"], rec: "neoforge",
  },
  {
    id: "other",
    get title() { return tr("create.core.other", "其他"); },
    get sub() { return tr("create.core.otherTip", "混合核心、群组代理"); },
    ico: "velocity", cores: ["mohist", "banner", "velocity", "waterfall"], rec: "",
  },
];

export const CORE_META = {
  vanilla: {
    get name() { return tr("create.core.vanillaName", "原版"); },
    get sub() { return tr("create.core.vanillaSummary", "Mojang 官方服务端"); },
    get desc() { return tr("create.core.vanillaDescription", "由 Mojang 官方发布，完整保留原版游戏机制与红石特性，新版本与快照上线后可第一时间开服。未包含第三方性能优化，更适合小规模联机。"); },
    get scene() { return tr("create.core.vanillaUse", "小规模纯净生存、抢先体验新版本快照"); },
    get ext() { return tr("create.core.vanillaExt", "仅数据包"); },
    get join() { return tr("create.core.vanillaClient", "原版客户端直连"); },
  },
  paper: {
    get name() { return tr("create.core.paperName", "Paper"); },
    get sub() { return tr("create.core.paperSummary", "主流高性能插件端"); },
    get desc() { return tr("create.core.paperDescription", "在 Spigot 基础上大幅优化性能并修复多项漏洞，全面兼容 Bukkit 与 Spigot 插件生态，稳定且社区支持最为成熟。"); },
    get scene() { return tr("create.core.paperUse", "常规生存、小游戏、中大型多人服"); },
    get ext() { return tr("create.core.paperExt", "插件、数据包"); },
    get join() { return tr("create.core.paperClient", "原版客户端直连"); },
  },
  purpur: {
    get name() { return tr("create.core.purpurName", "Purpur"); },
    get sub() { return tr("create.core.purpurSummary", "高度可定制的 Paper 分支"); },
    get desc() { return tr("create.core.purpurDescription", "基于 Paper 构建，额外内置大量游戏机制与玩法配置项，可自由调整生物骑乘、刷怪规则等细节，完整兼容 Paper 插件。"); },
    get scene() { return tr("create.core.purpurUse", "偏好细调玩法规则的生存服"); },
    get ext() { return tr("create.core.purpurExt", "插件、数据包"); },
    get join() { return tr("create.core.purpurClient", "原版客户端直连"); },
  },
  leaves: {
    get name() { return tr("create.core.leavesName", "Leaves"); },
    get sub() { return tr("create.core.leavesSummary", "保留生电特性的 Paper 分支"); },
    get desc() { return tr("create.core.leavesDescription", "基于 Paper 开发，还原了被上游修复的常见红石与生电特性，在兼顾性能与插件的同时，保障刷物品机及各类生电机器正常运行。"); },
    get scene() { return tr("create.core.leavesUse", "红石玩家、生电生存服"); },
    get ext() { return tr("create.core.leavesExt", "插件、数据包"); },
    get join() { return tr("create.core.leavesClient", "原版客户端直连"); },
  },
  folia: {
    get name() { return tr("create.core.foliaName", "Folia"); },
    get sub() { return tr("create.core.foliaSummary", "多核区域并发服务端"); },
    get desc() { return tr("create.core.foliaDescription", "将世界按独立区域分配至不同 CPU 核心并行运算，专为高并发场景设计。因底层多线程架构变更，常规插件无法直接运行。"); },
    get scene() { return tr("create.core.foliaUse", "百人级高并发大型多人服"); },
    get ext() { return tr("create.core.foliaExt", "Folia 专用插件、数据包"); },
    get join() { return tr("create.core.foliaClient", "原版客户端直连"); },
  },
  neoforge: {
    name: "NeoForge", sub: "新一代主流模组加载器",
    desc: "自 Forge 分支独立发展，已成为 1.20.2 及以上版本的主流模组平台，新版本大型整合包与热门模组多已转向该生态。",
    scene: "1.20.2+ 模组服、新版本整合包", ext: "NeoForge 模组、数据包", join: "客户端需同步对应模组",
  },
  fabric: {
    name: "Fabric", sub: "轻量级模组加载器",
    desc: "架构精简、启动迅速，跟进官方新版本与快照速度极快。社区拥有大量性能优化、原版增强与生电辅助类模组。",
    scene: "轻量模组服、原版增强、新版本开服", ext: "Fabric 模组、数据包", join: "需同步对应模组（纯服务端除外）",
  },
  forge: {
    name: "Forge", sub: "经典老牌模组加载器",
    desc: "历史最悠久的模组平台，老版本生态积累最为齐全。1.20.1 及之前的经典科技、魔法类大型整合包大多基于此构建。",
    scene: "1.20.1 及更早版本的模组与整合包", ext: "Forge 模组、数据包", join: "客户端需同步对应模组",
  },
  mohist: {
    name: "Mohist", sub: "Forge + 插件混合服务端",
    desc: "支持同时加载 Forge 模组与 Bukkit/Spigot 插件。因双端同时修改底层逻辑，部分组合易产生冲突，正式开服前建议充分测试。",
    scene: "需配合插件管理的 Forge 模组服", ext: "Forge 模组、插件、数据包", join: "客户端需同步对应模组",
  },
  banner: {
    name: "Taiyitist", sub: "Fabric + 插件混合服务端",
    desc: "原名 Banner，支持同时加载 Fabric 模组与 Bukkit/Spigot 插件。混合架构存在一定的兼容性风险，正式启用前建议先行测试。",
    scene: "需配合插件管理的 Fabric 模组服", ext: "Fabric 模组、插件、数据包", join: "客户端需同步对应模组",
  },
  velocity: {
    name: "Velocity", sub: "现代高性能群组代理",
    desc: "本身不运行游戏世界，仅作为统一入口串联多台后端服务器，供玩家跨服切换。性能、扩展性与安全性均优于传统代理。",
    scene: "大厅服、多子服跨服群组", ext: "Velocity 代理插件", join: "取决于后端子服配置",
  },
  waterfall: {
    name: "Waterfall", sub: "传统 BungeeCord 分支代理",
    desc: "基于 BungeeCord 优化的传统群组代理，现已停止更新，仅用于维护依赖旧插件的老群组服。新建群组建议直接使用 Velocity。",
    scene: "维护旧版群组、兼容老代理插件", ext: "BungeeCord 代理插件", join: "取决于后端子服配置",
  },
  other: {
    name: "其他（按原样启动）", sub: "通用外部服务端",
    desc: "MineDeck 只管理启停、内存与 Java，按原启动文件运行；插件和模组页不提供推荐与安装。",
    scene: "Arclight、CatServer、Youer 等其他核心", ext: "手动放入服务器文件夹", join: "取决于该核心自身配置",
  },
};

const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

export function coreLabel(id) {
  const k = String(id || "").toLowerCase();
  return CORE_META[k]?.name || id || "未知核心";
}

export function playIndexOfCore(coreId) {
  const k = String(coreId || "").toLowerCase();
  const idx = PLAY_GROUPS.findIndex(p => p.cores.includes(k));
  return idx >= 0 ? idx : 1;
}

const versionsCache = new Map();

export async function fetchVersions(api, core, { snapshots = true } = {}) {
  const k = String(core || "vanilla").toLowerCase();
  const queryCore = k === "other" ? "vanilla" : k;
  const allowSnap = snapshots && queryCore === "vanilla";
  const ckey = `${queryCore}|${allowSnap ? 1 : 0}`;
  if (versionsCache.has(ckey)) return versionsCache.get(ckey);
  const qs = new URLSearchParams({ core: queryCore });
  if (allowSnap) qs.set("snapshots", "1");
  const list = await api.get(`/api/mcversions?${qs}`);
  const norm = Array.isArray(list)
    ? list.map((v, i) => (typeof v === "string"
        ? { id: v, type: v.includes("snapshot") ? "snapshot" : "release", latest: i === 0, order: i + 1 }
        : {
            id: String(v.id || ""),
            type: v.type || (String(v.id || "").includes("snapshot") ? "snapshot" : "release"),
            latest: !!v.latest,
            order: Number(v.order) || (i + 1),
          })).filter(v => v.id)
    : [];
  // 按 order 升序（数值越小越新，照 Mojang 清单顺序）
  norm.sort((a, b) => a.order - b.order);
  versionsCache.set(ckey, norm);
  return norm;
}

export async function fetchLatestBuild(api, core, mc) {
  const k = String(core || "").toLowerCase();
  if (!k || k === "vanilla" || k === "other") return "";
  try {
    const list = await api.get(`/api/builds?core=${encodeURIComponent(k)}&mc=${encodeURIComponent(mc)}`);
    if (!Array.isArray(list) || !list.length) return "";
    const rec = list.find(x => x.recommended) || list[0];
    return String(rec.id ?? rec.build ?? "");
  } catch (e) {
    if (isLeft(e)) throw e;
    return "";
  }
}

/**
 * 4 张玩法大卡 + 3 列面板选择器（新建向导第一步 & 导入地图第二步）。
 * opts: {
 *   api, core?, mc?,
 *   mapFilter?: { mcVersion?: string, versionOrder?: number } | null,
 *   onChange?(state),
 *   onPickNext?(state),
 * }
 */
export function createCorePicker(opts = {}) {
  const api = opts.api;
  const mapFilter = opts.mapFilter || null;
  let core = opts.core || "paper";
  if (mapFilter && isProxyCore(core)) core = "paper";
  let playIdx = playIndexOfCore(core);
  let mc = opts.mc || "";
  let verQuery = "";
  let versions = [];
  let verLoading = false;
  let verError = null;
  let verReqTok = 0;
  let pendingPickNext = 0;
  let destroyed = false;

  const isMapMode = !!mapFilter;
  const mapOrder = Number(mapFilter?.versionOrder) || 0;
  const mapMc = String(mapFilter?.mcVersion || "").trim();

  function isCoreDisabled(k) {
    if (!isMapMode) return "";
    if (isProxyCore(k)) return "代理端不运行游戏世界，无法导入地图存档";
    return "";
  }

  function isPlayDisabled(p) {
    if (!isMapMode) return "";
    if (p.cores.every(c => !!isCoreDisabled(c))) return "此分类下的核心不支持地图存档";
    return "";
  }

  function effectiveMapOrder() {
    if (mapMc) {
      const hit = versions.find(x => x.id === mapMc);
      if (hit && hit.order > 0) return hit.order;
    }
    return mapOrder;
  }

  function isVerDisabled(v) {
    const refOrder = effectiveMapOrder();
    if (!isMapMode || !(refOrder > 0) || !(v.order > 0)) return "";
    // order 数值越小版本越新；v.order > refOrder 说明该服务端版本比地图旧
    if (v.order > refOrder) return `地图由更新的版本（${mapMc || "更高版本"}）保存，此服务端版本无法加载`;
    return "";
  }

  function pickDefaultVersion(list) {
    if (!list.length) return "";
    if (mc && list.some(v => v.id === mc && !isVerDisabled(v))) return mc;
    if (isMapMode) {
      // 优先精确匹配地图版本
      if (mapMc) {
        const exact = list.find(v => v.id === mapMc && !isVerDisabled(v));
        if (exact) return exact.id;
      }
      // 否则选比地图更新的正式版中最旧的那个（离地图版本最近），再退回所有可用中最旧的
      const eligible = list.filter(v => !isVerDisabled(v));
      if (eligible.length) {
        const rels = eligible.filter(v => v.type !== "snapshot");
        const pool = rels.length ? rels : eligible;
        return pool[pool.length - 1].id;
      }
      return "";
    }
    if (MOD_CORES.has(core)) { // 模组核心默认选「常用」：最新的 MC 版本往往还没几个模组跟上
      const common = list.find(v => v.type !== "snapshot" && COMMON_VERSIONS[core]?.has(v.id));
      if (common) return common.id;
    }
    const firstRel = list.find(v => v.type !== "snapshot");
    return (firstRel || list[0]).id;
  }

  function getState() {
    const curVer = versions.find(v => v.id === mc) || null;
    const refOrder = effectiveMapOrder();
    const needsUpgrade = !!(isMapMode && curVer && (
      (mapMc && curVer.id !== mapMc) ||
      curVer.type === "snapshot" ||
      (refOrder > 0 && curVer.order > 0 && curVer.order < refOrder)
    ));
    return {
      play: PLAY_GROUPS[playIdx].id,
      core,
      mc,
      coreLabel: coreLabel(core),
      isProxy: isProxyCore(core),
      noun: nounOfCore(core),
      loading: verLoading,
      needsUpgrade,
      selectedOrder: curVer ? curVer.order : 0,
      mapOrder: refOrder,
      versions,
    };
  }

  function emit() {
    if (!destroyed && typeof opts.onChange === "function") opts.onChange(getState());
  }

  // ---- DOM ----
  const pframeEl = h("i", { class: "s3-pframe", "aria-hidden": "true" });
  const playCards = PLAY_GROUPS.map((p, idx) => {
    const disWhy = isPlayDisabled(p);
    const card = h("button", {
      type: "button",
      class: "s3-play" + (idx === playIdx ? " is-on" : "") + (disWhy ? " is-dis" : ""),
      "data-play": p.id,
      "aria-pressed": String(idx === playIdx),
      "aria-disabled": disWhy ? "true" : undefined,
      "data-tip": disWhy || undefined,
      onclick: () => {
        if (disWhy) {
          showTip(card, disWhy);
          return;
        }
        selectPlay(idx);
      },
    },
      h("div", { class: "s3-pcov", "data-core": pxKey(p.ico), html: pixelSvg(pxKey(p.ico), 48) }),
      h("div", { class: "s3-pt", text: p.title }),
      h("div", { class: "s3-ps", text: p.sub }),
    );
    return card;
  });

  const playsEl = h("div", { class: "s3-plays", role: "group", "aria-label": tr("create.core.category", "选择玩法分类") }, ...playCards, pframeEl);
  const playSlider = createSlider(playsEl, { indicator: pframeEl, itemSelector: ".s3-play.is-on", axis: "x" });

  // 三列面板：介绍、核心、游戏版本
  const introEl = h("div", { class: "s3-col s3-intro" });

  const coreHl = h("i", { class: "s3-hl", "aria-hidden": "true" });
  const coreListEl = h("div", { class: "s3-list" }, coreHl);
  const coreWrapEl = h("div", { class: "s3-lwrap" }, coreListEl);
  const coreScroll = attachVScroll({ wrap: coreWrapEl, list: coreListEl });
  const coreSlider = createSlider(coreListEl, { indicator: coreHl, itemSelector: ".s3-row.is-on", axis: "y" });
  const coreColEl = h("div", { class: "s3-col s3-corecol" },
    h("h3", { class: "s3-col-h", text: tr("create.core.core", "核心") }),
    coreWrapEl,
  );

  const verTitleEl = h("span", { text: tr("create.core.version", "游戏版本") });
  const verSearchInp = h("input", {
    type: "text",
    class: "s3-vfind-in",
    placeholder: tr("create.core.search", "搜索"),
    "aria-label": tr("create.core.searchTip", "搜索游戏版本"),
    autocomplete: "off",
    spellcheck: "false",
    oninput: () => {
      verQuery = verSearchInp.value.trim().toLowerCase();
      paintVersions(false);
    },
  });
  const verFindEl = h("label", { class: "s3-vfind" }, h("span", { html: icon("search") }), verSearchInp);
  const verHl = h("i", { class: "s3-hl", "aria-hidden": "true" });
  const verListEl = h("div", { class: "s3-list" }, verHl);
  const verWrapEl = h("div", { class: "s3-lwrap" }, verListEl);
  const verScroll = attachVScroll({ wrap: verWrapEl, list: verListEl });
  const verSlider = createSlider(verListEl, { indicator: verHl, itemSelector: ".s3-row.is-on", axis: "y" });
  const verColEl = h("div", { class: "s3-col s3-vercol" },
    h("h3", { class: "s3-col-h" }, verTitleEl, h("span", { class: "k-sp" }), verFindEl),
    verWrapEl,
  );

  const pickEl = h("div", { class: "s3-pick" + (PLAY_GROUPS[playIdx].cores.length <= 1 ? " is-two" : "") },
    introEl, coreColEl, verColEl,
  );

  const root = h("div", { class: "s3-cpicker" }, playsEl, pickEl);

  function paintIntro(animate = false) {
    const p = PLAY_GROUPS[playIdx];
    const m = CORE_META[core] || CORE_META.paper;
    const body = h("div", { class: "s3-intro-body" },
      h("div", { class: "s3-intro-head" },
        h("div", { class: "s3-pcov is-sm", "data-core": pxKey(core), html: pixelSvg(pxKey(core), 32) }),
        h("div", { class: "s3-intro-titles" },
          h("div", { class: "s3-intro-nm" },
            h("span", { text: m.name }),
            core === p.rec && p.cores.length > 1 ? h("span", { class: "s3-rec", text: tr("create.core.recommended", "推荐") }) : null,
          ),
          h("div", { class: "s3-intro-sub", text: m.sub }),
        ),
      ),
      h("p", { class: "s3-intro-p", text: m.desc }),
      h("dl", { class: "s3-intro-dl" },
        h("dt", { text: tr("create.core.use", "适用场景") }), h("dd", { text: m.scene }),
        h("dt", { text: tr("create.core.extensions", "支持扩展") }), h("dd", { text: m.ext }),
        h("dt", { text: tr("create.core.requirements", "联机要求") }), h("dd", { text: m.join }),
      ),
    );
    introEl.replaceChildren(body);
    if (animate && !reduced() && typeof body.animate === "function") {
      body.animate(
        [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }],
        { duration: ms("--dur-in") || 220, easing: curve("--ease-out") },
      );
    }
  }

  function paintCores(animate = false) {
    const p = PLAY_GROUPS[playIdx];
    const multi = p.cores.length > 1;
    pickEl.classList.toggle("is-two", !multi);
    const ordered = p.rec ? [p.rec, ...p.cores.filter(k => k !== p.rec)] : p.cores.slice();
    const nodes = [coreHl];
    if (multi) {
      for (const k of ordered) {
        const disWhy = isCoreDisabled(k);
        const on = k === core;
        const row = h("button", {
          type: "button",
          class: "s3-row" + (on ? " is-on" : "") + (disWhy ? " is-dis" : ""),
          "data-core-pick": k,
          "aria-pressed": String(on),
          "aria-disabled": disWhy ? "true" : undefined,
          "data-tip": disWhy || undefined,
          onclick: () => {
            if (disWhy) { showTip(row, disWhy); return; }
            selectCore(k);
          },
          ondblclick: () => {
            if (disWhy) return;
            if (k !== core) selectCore(k);
            if (!verLoading && mc && typeof opts.onPickNext === "function") {
              opts.onPickNext(getState());
            } else if (verLoading) {
              pendingPickNext = verReqTok;
            }
          },
        },
          h("span", { class: "s3-row-ic", html: pixelSvg(pxKey(k), 32) }),
          h("span", { text: coreLabel(k) }),
          h("span", { class: "k-sp" }),
          k === p.rec ? h("span", { class: "s3-tag", text: tr("create.core.badge", "推荐") }) : null,
        );
        nodes.push(row);
      }
    }
    coreHl.style.transform = "";
    coreListEl.replaceChildren(...nodes);
    coreScroll.paint();
    requestAnimationFrame(() => { if (!destroyed) coreSlider.place(animate); });
  }

  // 标「常用」的版本，按各核心上插件、模组最多的版本定；模组核心新建时默认选其中最新的一个（pickDefaultVersion）
  const COMMON_VERSIONS = {
    vanilla: new Set(["1.21.4", "1.20.1"]),
    paper: new Set(["1.21.4", "1.20.1"]),
    purpur: new Set(["1.21.4", "1.20.1"]),
    leaves: new Set(["1.21.4", "1.20.1"]),
    folia: new Set(["1.21.4", "1.20.1"]),
    neoforge: new Set(["1.21.1"]),
    fabric: new Set(["1.21.1", "1.20.1"]),
    forge: new Set(["1.20.1"]),
    mohist: new Set(["1.20.1"]),
    banner: new Set(["1.20.1"]),
  };

  function versionTag(v, list) {
    if (isMapMode && mapMc && v.id === mapMc) return "地图";
    if (v.type === "snapshot") return tr("create.core.snapshot", "快照");
    const firstRel = list.find(x => x.type !== "snapshot");
    if (firstRel && v.id === firstRel.id) return tr("create.core.latest", "最新");
    if (COMMON_VERSIONS[core]?.has(v.id)) return tr("create.core.common", "常用");
    return "";
  }

  function paintVersions(animate = false) {
    verTitleEl.textContent = isProxyCore(core) ? "版本" : tr("create.core.gameVersion", "游戏版本");
    // 筛选或更换核心后，旧选中框即使透明也会按原来的偏移撑大 scrollHeight。
    verHl.style.transform = "";
    if (verLoading) {
      verListEl.replaceChildren(verHl, skeletonRows({ count: 5 }));
      verHl.style.opacity = "0";
      verScroll.paint();
      return;
    }
    if (verError) {
      verHl.style.opacity = "0";
      const errNode = errorState(tr("create.core.failed", "加载版本列表失败"), verError, { onRetry: () => loadVersionsForCore(core, true) });
      verListEl.replaceChildren(...(errNode ? [verHl, errNode] : [verHl]));
      verScroll.paint();
      return;
    }
    const filtered = verQuery
      ? versions.filter(v => v.id.toLowerCase().includes(verQuery))
      : versions;
    if (!filtered.length) {
      verHl.style.opacity = "0";
      verListEl.replaceChildren(verHl, h("div", { class: "s3-vempty", text: verQuery ? tr("create.core.noMatch", "没有匹配的版本") : tr("create.core.empty", "暂无可用版本") }));
      verScroll.paint();
      return;
    }
    const nodes = [verHl];
    for (const v of filtered) {
      const disWhy = isVerDisabled(v);
      const on = v.id === mc && !disWhy;
      const tag = versionTag(v, versions);
      const row = h("button", {
        type: "button",
        class: "s3-row s3-vrow" + (on ? " is-on" : "") + (v.type === "snapshot" ? " is-snap" : "") + (disWhy ? " is-dis" : ""),
        "data-ver": v.id,
        "aria-pressed": String(on),
        "aria-disabled": disWhy ? "true" : undefined,
        "data-tip": disWhy || undefined,
        onclick: () => {
          if (disWhy) { showTip(row, disWhy); return; }
          selectVersion(v.id);
        },
        ondblclick: () => {
          if (disWhy) return;
          selectVersion(v.id);
          if (typeof opts.onPickNext === "function") opts.onPickNext(getState());
        },
      },
        h("span", { text: v.id }),
        h("span", { class: "k-sp" }),
        tag ? h("span", { class: "s3-tag", text: tag }) : null,
      );
      nodes.push(row);
    }
    verListEl.replaceChildren(...nodes);
    verScroll.paint();
    requestAnimationFrame(() => { if (!destroyed) verSlider.place(animate); });
  }

  // retry 是点了重试：骨架至少露面 --dur-refresh，又马上失败的才看得出点过
  async function loadVersionsForCore(k, retry = false) {
    const tok = ++verReqTok;
    verLoading = true;
    verError = null;
    paintVersions(false);
    emit();
    try {
      const job = fetchVersions(api, k, { snapshots: k === "vanilla" });
      const list = await (retry ? atLeast(job) : job);
      if (destroyed || tok !== verReqTok) return;
      versions = list;
      verLoading = false;
      mc = pickDefaultVersion(list);
      paintVersions(false);
      // 选中的不一定是最新的（返回修改、照地图的版本选），滚到看得见
      const picked = verListEl.querySelector(".s3-vrow.is-on");
      if (picked) verListEl.scrollTop = picked.offsetTop - (verListEl.clientHeight - picked.offsetHeight) / 2;
      emit();
      if (pendingPickNext === tok) {
        pendingPickNext = 0;
        if (mc && typeof opts.onPickNext === "function") opts.onPickNext(getState());
      }
    } catch (e) {
      if (isLeft(e) || destroyed || tok !== verReqTok) return;
      if (pendingPickNext === tok) pendingPickNext = 0;
      verLoading = false;
      verError = e;
      versions = [];
      mc = "";
      paintVersions(false);
      emit();
    }
  }

  function selectPlay(idx) {
    if (idx === playIdx) return;
    playIdx = idx;
    playCards.forEach((c, i) => {
      const on = i === playIdx;
      c.classList.toggle("is-on", on);
      c.setAttribute("aria-pressed", String(on));
    });
    playSlider.place(true);
    const p = PLAY_GROUPS[playIdx];
    const nextCore = (p.rec && !isCoreDisabled(p.rec))
      ? p.rec
      : (p.cores.find(c => !isCoreDisabled(c)) || p.cores[0]);
    core = nextCore;
    mc = "";
    versions = [];
    pendingPickNext = 0;
    verQuery = "";
    verSearchInp.value = "";
    paintIntro(true);
    paintCores(false);
    loadVersionsForCore(core);
  }

  function selectCore(k) {
    if (k === core) return;
    core = k;
    mc = "";
    versions = [];
    pendingPickNext = 0;
    coreListEl.querySelectorAll("[data-core-pick]").forEach(el => {
      const on = el.dataset.corePick === core;
      el.classList.toggle("is-on", on);
      el.setAttribute("aria-pressed", String(on));
    });
    coreSlider.place(true);
    verQuery = "";
    verSearchInp.value = "";
    paintIntro(true);
    loadVersionsForCore(core);
  }

  function selectVersion(v) {
    pendingPickNext = 0;
    if (v === mc) return;
    mc = v;
    verListEl.querySelectorAll("[data-ver]").forEach(el => {
      const on = el.dataset.ver === mc;
      el.classList.toggle("is-on", on);
      el.setAttribute("aria-pressed", String(on));
    });
    verSlider.place(true);
    emit();
  }

  paintIntro(false);
  paintCores(false);
  requestAnimationFrame(() => { if (!destroyed) playSlider.place(false); });
  loadVersionsForCore(core);

  return {
    el: root,
    getState,
    setSelection(nextCore, nextMc) {
      pendingPickNext = 0;
      if (nextCore) {
        core = nextCore;
        playIdx = playIndexOfCore(core);
        playCards.forEach((c, i) => {
          c.classList.toggle("is-on", i === playIdx);
          c.setAttribute("aria-pressed", String(i === playIdx));
        });
        playSlider.place(false);
      }
      if (nextMc !== undefined) mc = nextMc;
      paintIntro(false);
      paintCores(false);
      loadVersionsForCore(core);
    },
    destroy() {
      destroyed = true;
      playSlider.destroy();
      coreSlider.destroy();
      verSlider.destroy();
      coreScroll.destroy();
      verScroll.destroy();
    },
  };
}

const COMPACT_CORES = [
  "vanilla", "paper", "purpur", "leaves", "folia",
  "neoforge", "fabric", "forge", "mohist", "banner",
  "velocity", "waterfall",
];

/**
 * 紧凑核心片 + 版本下拉组合框（接管本地服第一步「识别有误？更改」与未识别展开态，B3-16 / B3-17）。
 * opts: { api, core?, mc?, includeOther?: boolean, onChange?({ core, mc }) }
 */
export function createCompactCoreEditor(opts = {}) {
  const api = opts.api;
  const list = opts.includeOther ? [...COMPACT_CORES, "other"] : COMPACT_CORES.slice();
  let core = opts.core || "";
  let mc = opts.mc || "";
  let menuEl = null;
  let menuScroll = null;
  let offPlace = () => {}; // 窄屏里跟着键盘、转屏重新摆版本列表的监听
  let destroyed = false;

  const chipsEl = h("div", { class: "s3-cchips", role: "radiogroup", "aria-label": "选择服务端核心" });
  const chipBtns = list.map(k => {
    const on = k === core;
    const tip = k === "other" ? CORE_META.other.desc : CORE_META[k]?.sub || "";
    const btn = h("button", {
      type: "button",
      class: "s3-cchip" + (on ? " is-on" : ""),
      role: "radio",
      "aria-checked": String(on),
      "data-core": k,
      "data-tip": tip || undefined,
      text: coreLabel(k),
      onclick: () => pickCore(k),
    });
    chipsEl.appendChild(btn);
    return btn;
  });

  const verLabelEl = h("span", { class: "s3-vcb-lb" });
  const verInp = h("input", {
    type: "text",
    class: "s3-vcb-in",
    value: mc,
    placeholder: "如 1.21.4",
    "aria-label": "游戏版本",
    autocomplete: "off",
    spellcheck: "false",
    oninput: () => {
      mc = verInp.value.trim();
      vcbBox.classList.remove("is-bad");
      emit();
    },
    onkeydown: e => {
      if (e.key === "ArrowDown") {
        e.preventDefault();
        toggleMenu(true);
      } else if (e.key === "Escape" && menuEl) {
        closeMenu();
      }
    },
  });

  const dropBtn = h("button", {
    type: "button",
    class: "k-btn-ico s3-vcb-btn",
    "aria-label": "展开版本列表",
    html: icon("chevronDown"),
    onclick: () => {
      if (!core) {
        chipsEl.classList.add("is-bad");
        shake(chipsEl);
        showTip(dropBtn, "请先选择核心");
        return;
      }
      toggleMenu(!menuEl);
    },
  });

  const vcbBox = h("div", { class: "s3-vcb" }, verInp, dropBtn);
  const root = h("div", { class: "s3-cedit" },
    chipsEl,
    h("div", { class: "s3-vcb-row" }, verLabelEl, vcbBox),
  );

  function syncVerLabel() {
    verLabelEl.textContent = core === "other" ? "游戏版本（用于选择 Java）" : isProxyCore(core) ? "版本" : "游戏版本";
    if (!core) {
      dropBtn.setAttribute("aria-disabled", "true");
      setTip(dropBtn, "请先选择核心");
    } else {
      dropBtn.removeAttribute("aria-disabled");
      setTip(dropBtn, "选择版本");
    }
  }

  function emit() {
    if (!destroyed && typeof opts.onChange === "function") opts.onChange({ core, mc });
  }

  function pickCore(k) {
    core = k;
    chipsEl.classList.remove("is-bad");
    chipBtns.forEach(b => {
      const on = b.dataset.core === core;
      b.classList.toggle("is-on", on);
      b.setAttribute("aria-checked", String(on));
    });
    syncVerLabel();
    closeMenu();
    emit();
  }

  function closeMenu() {
    offPlace();
    offPlace = () => {};
    if (menuScroll) { menuScroll.destroy(); menuScroll = null; }
    if (menuEl) { menuEl.remove(); menuEl = null; }
    dropBtn.classList.remove("is-open");
    document.removeEventListener("pointerdown", onDocDown, true);
  }

  function onDocDown(e) {
    if (!menuEl) return;
    if (menuEl.contains(e.target) || vcbBox.contains(e.target)) return;
    closeMenu();
  }

  async function toggleMenu(open) {
    if (!open) { closeMenu(); return; }
    if (!core) return;
    closeMenu();
    dropBtn.classList.add("is-open");
    let vers = [];
    try {
      vers = await fetchVersions(api, core, { snapshots: core === "vanilla" || core === "other" });
    } catch {
      vers = [];
    }
    if (destroyed) return;
    const host = document.getElementById("menus") || document.body;
    const listEl = h("div", { class: "s3-vdm-list" });
    if (!vers.length) {
      listEl.appendChild(h("div", { class: "s3-vempty", text: "未能加载版本列表，可直接手动输入" }));
    } else {
      for (const v of vers) {
        const on = v.id === mc;
        listEl.appendChild(h("button", {
          type: "button",
          class: "s3-vit" + (on ? " is-on" : ""),
          onclick: () => {
            mc = v.id;
            verInp.value = mc;
            vcbBox.classList.remove("is-bad");
            closeMenu();
            emit();
          },
        },
          h("span", { text: v.id }),
          v.type === "snapshot" ? h("span", { class: "s3-tag", text: "快照" }) : null,
          on ? h("span", { class: "s3-vck", html: icon("check") }) : null,
        ));
      }
    }
    const wrapEl = h("div", { class: "s3-lwrap" }, listEl);
    menuEl = h("div", { class: "s3-vdm", role: "listbox" }, wrapEl);
    host.appendChild(menuEl);
    const alignX = () => {
      const r = vcbBox.getBoundingClientRect();
      menuEl.style.left = `${Math.round(r.left)}px`;
      menuEl.style.width = `${Math.round(r.width)}px`;
      return r;
    };
    const r = alignX();
    const spaceBelow = window.innerHeight - r.bottom - 16;
    if (env.isNarrow) {
      const place = () => { alignX(); placeBox(menuEl, vcbBox, listEl, 6); if (menuScroll) menuScroll.paint(); };
      place();
      offPlace = keepPlaced(place);
    } else if (spaceBelow < 220 && r.top > 240) {
      menuEl.style.bottom = `${Math.round(window.innerHeight - r.top + 6)}px`;
    } else {
      menuEl.style.top = `${Math.round(r.bottom + 6)}px`;
    }
    menuScroll = attachVScroll({ wrap: wrapEl, list: listEl });
    document.addEventListener("pointerdown", onDocDown, true);
  }

  syncVerLabel();

  return {
    el: root,
    getValue: () => ({ core, mc }),
    setValue(nextCore, nextMc) {
      core = nextCore || "";
      mc = nextMc || "";
      verInp.value = mc;
      chipBtns.forEach(b => {
        const on = b.dataset.core === core;
        b.classList.toggle("is-on", on);
        b.setAttribute("aria-checked", String(on));
      });
      syncVerLabel();
    },
    validate() {
      if (!core) {
        chipsEl.classList.add("is-bad");
        shake(chipsEl);
        return { ok: false, why: "请先选择服务端核心" };
      }
      if (!mc.trim()) {
        vcbBox.classList.add("is-bad");
        shake(vcbBox);
        verInp.focus({ preventScroll: true });
        return { ok: false, why: "请填写游戏版本" };
      }
      return { ok: true, why: "" };
    },
    destroy() {
      destroyed = true;
      closeMenu();
    },
  };
}
