// 后台任务进度页（#/task/:id，按 API.md 与草图 task.html / task.js 独立重写）。
// 支持全部任务类型（建服、整合包、现成服务端、换地图、交接包导入/导出、接管复制/原位、更换 Java、待装清单、补装文件），
// 含 30 格像素经验条、B3-19 括号归一化步骤名、B3-18 慢提示黄条、A1 日志折行、完成后才展开的待决/提示/日志分段、
// C2 原请求重试、返回修改草稿恢复、B3-20 建服后自动衔接待装清单安装，以及按任务来源联动底部胶囊高亮。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { openURL } from "../../core/host.js";
import { go } from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { CORES as PIXEL_CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { confirm } from "../../kit/confirm.js";
import { createCopyButton } from "../../kit/copy.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { errorState } from "../../kit/states.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { coreLabel } from "../stage3-shared/core-picker.js";
import {
  activateFormDraft,
  carryHandoff,
  consumeModCartHandoff,
  getTaskMeta,
  hasFormDraft,
  saveTaskMeta,
} from "../stage3-shared/handoff.js";

export const styles = ["pages/task.css"];

const CELLS = 30;
const POLL_MS = 600;
const DEFAULT_SLOW_MS = 30000;
const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

const LEFTOVER_HINT = "文件夹未能自动清理：会列在首页上方「未建完的文件夹」中，可前往处理。";
const PEND_TIP = "这些文件无法自动下载，需逐项选择处理方式：用本地文件代替、跳过，或在确认第三方站点可信后下载。已跳过的文件后续仍可在服务器详情页处理。";
const SLOW_TIP_DL = "下载较慢或正在重试。可检查网络或代理；网络恢复后将自动继续下载，无需重新开始。";
const SLOW_TIP_BY_KIND = {
  "transfer-out": "要打包的文件较多或体积较大时，打包耗时较长，请耐心等待。",
  world: "地图文件较多或体积较大时，复制至暂存区耗时较长，请耐心等待。",
  adopt: "服务器文件夹中的文件较多时，检查与登记耗时较长，请耐心等待。",
  adoptCopy: "服务器文件较多或体积较大时，复制耗时较长，请耐心等待。",
  "transfer-in": "交接包中的文件较多或体积较大时，解包耗时较长，请耐心等待。",
  "": "当前步骤耗时较长，请耐心等待。",
};

const ACT_LABELS = {
  skip: "跳过",
  local: "用本地文件代替",
  trust: "信任站点并下载",
};

const KIND_SPECS = {
  "": {
    from: "new",
    title: "正在创建服务器",
    sub: "正在下载 Java 和服务端。",
    done: "服务器已建好",
    doneSub: "Java、服务端与配置均已就绪",
    fail: "服务器创建失败",
    cx: "已取消创建",
    cxBtn: "取消创建",
    cxSub: "未留下未完成文件",
    failHint: "已下载的文件有缓存，重试速度较快。",
    go: "完成，进入控制台",
    askTitle: n => `取消创建「${n}」？`,
    askBody: "将删除未建完的文件夹，已下载的文件会保留在缓存中。",
    askKeep: "继续创建",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
  modpack: {
    from: "new",
    title: "正在导入整合包",
    sub: "正在准备 Java、安装服务端，并下载整合包中的模组与配置。",
    done: "整合包已导入",
    doneSub: hasPend => (hasPend ? "其余文件均已安装；未装上的文件可在下方逐项处理" : "服务端、模组与配置均已就绪，可以启动"),
    fail: "整合包导入失败",
    cx: "已取消导入",
    cxBtn: "取消导入",
    cxSub: "未留下未完成文件",
    failHint: "已下载的文件有缓存，重试速度较快。",
    go: "完成，进入控制台", // A5 定稿：保持「完成，进入控制台」
    askTitle: n => `取消导入「${n}」？`,
    askBody: "将删除未完成导入的服务器文件夹，已下载的文件会保留在缓存中。",
    askKeep: "继续导入",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
  "server-in": {
    from: "new",
    title: "正在导入服务端",
    sub: "正在解压服务端文件并准备 Java，沿用压缩包中的存档、模组、插件和配置。",
    done: "服务端已导入",
    doneSub: "已沿用压缩包中的存档、模组、插件和配置，可以直接启动",
    fail: "服务端导入失败",
    cx: "已取消导入",
    cxBtn: "取消导入",
    cxSub: "未留下未完成文件",
    failHint: "已清理未完成的文件夹，可重试。",
    go: "完成，进入控制台",
    askTitle: n => `取消导入「${n}」？`,
    askBody: "将删除未解压完的文件夹。",
    askKeep: "继续导入",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
  adopt: {
    from: "new",
    title: "正在接管服务器",
    sub: "正在检查文件夹并准备 Java。不会改动现有存档与配置。",
    done: "服务器已接管",
    doneSub: "已添加至 MineDeck，可直接启动和管理",
    fail: "服务器接管失败",
    cx: "已取消接管",
    cxBtn: "取消接管",
    cxSub: "已删除复制的部分，原文件夹保持不变",
    failHint: "原文件夹未被改动，可重试。",
    go: "完成，进入控制台",
    askTitle: n => `取消接管「${n}」？`,
    askBody: "将删除已复制的部分，原文件夹不受影响。",
    askKeep: "继续接管",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
  "transfer-in": {
    from: "new",
    title: "正在导入交接包",
    sub: "正在准备 Java、下载核心并解包。存档、配置、模组和插件均会保留。",
    done: "交接包已导入",
    doneSub: "未随包导入的项目见下方日志",
    showDoneSub: true,
    fail: "交接包导入失败",
    cx: "已取消导入",
    cxBtn: "",
    failHint: "已清理未完成的文件夹，可重试。",
    go: "完成，进入控制台",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
  "transfer-out": {
    from: "inst",
    title: "正在导出交接包",
    sub: "正在将存档、配置、模组和插件打包为单个文件，不会改动原服务器。",
    done: "交接包已导出",
    doneSub: "交接包已生成，文件路径见下方日志",
    fail: "交接包导出失败",
    cx: "已取消导出",
    cxBtn: "",
    failHint: "未保留不完整的交接包，可重试。",
    go: "完成",
    dest: () => "/",
  },
  world: {
    from: "inst",
    title: "正在更换地图",
    sub: "导入地图或换回导入前的地图，出错时将自动退回原有存档。",
    done: "地图更换完成",
    doneSub: "可在「世界与备份 → 换地图」中查看",
    fail: "地图更换失败",
    cx: "已取消更换地图",
    cxBtn: "取消更换",
    cxSub: "未替换任何文件，原有存档保持不变",
    failHint: "原有文件均未丢失，可返回查看当前使用的存档。",
    go: "完成，返回服务器",
    askTitle: n => `取消更换「${n}」的地图？`,
    askBody: "将中止导入并清理暂存文件，原有存档保持不变。",
    askKeep: "继续更换",
    dest: inst => `/inst/${encodeURIComponent(inst)}/world`,
  },
  java: {
    from: "inst",
    title: "正在更换 Java",
    sub: "正在准备便携版 Java 运行时（不影响系统 Java 环境）。",
    done: "Java 已更换",
    doneSub: "下次启动该服务器时生效",
    showDoneSub: true,
    fail: "Java 更换失败",
    cx: "已取消更换",
    cxBtn: "",
    failHint: "服务器仍使用原有 Java，可返回重试。",
    go: "完成，返回服务器",
    dest: inst => (inst ? `/inst/${encodeURIComponent(inst)}/settings` : "/settings/java"),
  },
  mods: {
    from: "inst",
    title: "正在安装待装清单",
    sub: "正在下载待装清单中的模组或插件及其前置。",
    done: "待装清单已安装",
    doneSub: "新安装的内容需重启服务器后生效",
    showDoneSub: true,
    fail: "待装清单安装失败",
    cx: "已取消安装",
    cxBtn: "",
    failHint: "已下载的文件有缓存，可重试。",
    go: "完成，进入控制台",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
  pending: {
    from: "inst",
    title: "正在补装文件",
    sub: "正在处理未装上的文件。",
    done: "补装完成",
    doneSub: "所选文件已处理完毕",
    fail: "补装失败",
    cx: "已取消补装",
    cxBtn: "",
    failHint: "可返回重试。",
    go: "完成，进入控制台",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
};

function fmtBytes(n) {
  let v = Number(n) || 0;
  if (v <= 0) return "";
  const units = ["B", "KB", "MB", "GB"];
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return v.toFixed(i ? 1 : 0) + " " + units[i];
}

// B3-19：步骤名去掉括号里的补充细节，保持左侧步骤条简洁对齐
function cleanStepName(name) {
  return String(name || "").replace(/（[^）]*）|\([^)]*\)/g, "").trim() || String(name || "");
}

function getSlowThresholdMs() {
  const fromSearch = new URLSearchParams(location.search).get("slowMs");
  const hashQ = location.hash.includes("?") ? location.hash.split("?")[1] : "";
  const fromHash = hashQ ? new URLSearchParams(hashQ).get("slowMs") : null;
  const raw = fromHash ?? fromSearch;
  if (raw != null && raw !== "") {
    const n = Number(raw);
    if (Number.isFinite(n) && n >= 0) return n;
  }
  return DEFAULT_SLOW_MS;
}

function parseMetaFromTitle(title) {
  const s = String(title || "");
  // 例：「创建服务器 测试服（paper 1.21.4）」「导入整合包 极致优化（fabric 1.21.4）」
  const m = /^(?:创建服务器|导入整合包|导入服务端|导入交接包|接管服务器|更换地图|安装待装清单|导出交接包)\s+(.+?)(?:（([A-Za-z0-9_-]+)\s+([^）]+)）)?$/.exec(s);
  if (m) return { name: m[1].trim(), core: (m[2] || "").toLowerCase(), mc: m[3] || "" };
  return { name: s, core: "", mc: "" };
}

function isAdoptCopy(task, meta) {
  if (meta?.place === "copy") return true;
  return Array.isArray(task?.steps) && task.steps.some(s => String(s.name || "").includes("复制服务器文件"));
}

function shownProgLabel(task, label) {
  if (!label) return "";
  const cur = (task.steps || []).find(s => s.status === "running" || s.status === "error" || s.status === "cancelled");
  const sn = cur ? cleanStepName(cur.name) : "";
  if (sn && sn.includes(label)) return "";
  if (sn && label.startsWith(sn)) return label.slice(sn.length).replace(/^（|）$/g, "").trim();
  return label;
}

function progKeyOf(label) {
  return String(label || "").replace(/（[^）]*）$/, "");
}

function logLineClass(line) {
  if (/^\u274c/.test(line)) return "tk-log-line is-err";
  if (/^\s*\u26a0/.test(line)) return "tk-log-line is-warn";
  if (/^……（已省略/.test(line)) return "tk-log-line is-cut";
  return "tk-log-line";
}

export function mount(ctx) {
  let taskId = String(ctx.params?.id || "").trim();
  let slowThresholdMs = getSlowThresholdMs();
  let task = null;
  let lastProgress = null;
  let pollLost = false;
  let pollLostErr = "";
  let isLocal = appInfo.value?.local !== false;
  let stopPoll = null;
  let slowTickId = 0;
  let lastActivityAt = Date.now();
  let lastSig = "";
  let pendingLoadedFor = "";
  let pendingData = { pending: [], skipped: [] }; // 规范化后的待决文件列表
  let pendingState = new Map(); // id -> { act, path, ack, err }
  let skippedOpen = false;
  let applyingPending = false;
  let modCartChaining = false;
  let activeView = "log";
  let builtForId = "";

  // DOM 引用
  let qEl = null;
  let qsEl = null;
  let covEl = null;
  let cavaEl = null;
  let cnEl = null;
  let csEl = null;
  let stepsEl = null;
  let progEl = null;
  let lblEl = null;
  let bytesEl = null;
  let pctEl = null;
  let xpEl = null;
  let noteFold = null;
  let noteInner = null;
  let tabsFold = null;
  let tabsInner = null;
  let viewsEl = null;
  let logWrap = null;
  let logList = null;
  let logScroll = null;
  let warnScroll = null;
  let pendScroll = null;
  let tabsSeg = null;
  let pillsRoot = null;
  let leftSlot = null;
  let rightSlot = null;

  let litCount = 0;
  let prevProgKey = "";
  let xpFlashed = false;
  let renderedLogCount = 0;
  let renderedNoteSig = "";
  let renderedTabsSig = "";
  let renderedPillsSig = "";
  let seenPendTab = false;

  ctx.sub(appInfo, info => {
    if (info && typeof info.local === "boolean") isLocal = info.local;
  });

  function specOf(t) {
    const k = String(t?.kind || "");
    return KIND_SPECS[k] || KIND_SPECS[""];
  }

  function resolveInstName(t) {
    if (!t) return "";
    if (t.inst) return String(t.inst);
    const k = String(t.kind || "");
    if (k === "java") {
      if (t.inst === "") return "";
      const r = String(t.result || "");
      if (r && !/^java-\d+$/i.test(r) && !/[\\/]/.test(r)) return r;
      return getTaskMeta(taskId)?.inst || "";
    }
    if (k !== "transfer-out" && k !== "world" && t.result && !/[\\/]/.test(String(t.result))) {
      return String(t.result);
    }
    const meta = getTaskMeta(taskId);
    if (meta?.name) return meta.name;
    const parsed = parseMetaFromTitle(t.title);
    return parsed.name || "";
  }

  function syncDock(t, gone = false) {
    if (!ctx.shell?.setDockActive) return;
    if (gone || !t) {
      ctx.shell.setDockActive("");
      return;
    }
    const k = String(t.kind || "");
    const sp = specOf(t);
    if (k === "java") {
      const hasInst = !!(t.inst || getTaskMeta(taskId)?.inst);
      ctx.shell.setDockActive(hasInst ? "home" : "settings");
      return;
    }
    ctx.shell.setDockActive(sp.from === "inst" ? "home" : "");
  }

  function clearSubHelpers() {
    if (logScroll) { logScroll.destroy(); logScroll = null; }
    if (warnScroll) { warnScroll.destroy(); warnScroll = null; }
    if (pendScroll) { pendScroll.destroy(); pendScroll = null; }
    if (tabsSeg) { tabsSeg.destroy(); tabsSeg = null; }
  }

  function stopPolling() {
    if (stopPoll) { stopPoll(); stopPoll = null; }
    if (slowTickId) { clearInterval(slowTickId); slowTickId = 0; }
  }

  function renderGone() {
    clearSubHelpers();
    stopPolling();
    syncDock(null, true);
    builtForId = "";
    const ico = h("span", {
      class: "tk-gone-ico",
      "data-tip": "后台任务记录仅在本次运行期间保留，重启 MineDeck 后将清空",
      html: icon("clock"),
    });
    const el = h("div", { class: "tk-gone" },
      ico,
      h("div", { class: "tk-gone-t1", text: "任务不存在" }),
    );
    ctx.el.replaceChildren(el);
    pillsRoot = leftSlot = rightSlot = null;
  }

  function buildSkeleton(t) {
    clearSubHelpers();
    builtForId = taskId;
    litCount = 0;
    prevProgKey = "";
    xpFlashed = false;
    renderedLogCount = 0;
    renderedNoteSig = "";
    renderedTabsSig = "";
    renderedPillsSig = "";
    seenPendTab = false;
    activeView = "log";

    qEl = h("h1", { class: "tk-q", id: "t-title" });
    qsEl = h("div", { class: "tk-qs", id: "t-sub" });

    cavaEl = h("span", { class: "tk-cava", "data-core": "unknown" });
    cnEl = h("div", { class: "tk-cn" });
    csEl = h("div", { class: "tk-cs" });
    covEl = h("div", { class: "tk-cov", "data-core": "unknown" },
      cavaEl,
      h("div", { class: "tk-ct" }, cnEl, csEl),
    );

    stepsEl = h("div", { class: "tk-steps", id: "t-steps" });

    lblEl = h("span", { class: "tk-lbl" });
    bytesEl = h("span", { class: "tk-bytes" });
    pctEl = h("span", { class: "tk-pct" });
    xpEl = h("div", { class: "tk-xp", role: "progressbar", "aria-valuemin": "0", "aria-valuemax": "100", "aria-valuenow": "0" },
      ...Array.from({ length: CELLS }, () => h("i")),
    );
    progEl = h("div", { class: "tk-prog", id: "t-prog" },
      h("div", { class: "tk-ph" }, lblEl, h("span", { class: "k-sp" }), bytesEl, pctEl),
      xpEl,
    );

    noteInner = h("div");
    noteFold = h("div", { class: "tk-fold", id: "t-note" }, noteInner);
    tabsInner = h("div");
    tabsFold = h("div", { class: "tk-fold", id: "t-tabs" }, tabsInner);

    logList = h("div", { class: "tk-log-list", id: "t-log" });
    logWrap = h("div", { class: "tk-log-wrap" }, logList);
    const logView = h("div", { class: "tk-view", "data-view": "log" }, logWrap);
    viewsEl = h("div", { class: "tk-views" }, logView);

    const bodyEl = h("div", { class: "tk-body" }, noteFold, tabsFold, viewsEl);
    const mainEl = h("div", { class: "tk-main" }, progEl, bodyEl);
    const colEl = h("div", { class: "tk-col" }, stepsEl, mainEl);
    const panelEl = h("section", { class: "tk-panel" }, covEl, colEl);

    leftSlot = h("div", { class: "tk-slot tk-slot-l" });
    rightSlot = h("div", { class: "tk-slot tk-slot-r" });
    pillsRoot = h("div", { class: "tk-pills" },
      h("div", { class: "tk-pills-in" }, leftSlot, rightSlot),
    );

    const pageEl = h("div", { class: "tk-page" }, qEl, qsEl, panelEl, pillsRoot);
    ctx.el.replaceChildren(pageEl);
    logScroll = attachVScroll(logWrap);
    paintCover(t);
  }

  function paintCover(t) {
    const meta = getTaskMeta(taskId) || {};
    const parsed = parseMetaFromTitle(t.title);
    const instName = resolveInstName(t) || meta.name || parsed.name || "后台任务";
    const srv = (servers.value || []).find(s => s.name === instName);
    const core = (meta.core || srv?.core || parsed.core || "unknown").toLowerCase();
    const mc = meta.mc || srv?.mc || parsed.mc || "";
    const key = pxKey(core);

    covEl.dataset.core = key;
    cavaEl.dataset.core = key;
    if (meta.icon) {
      cavaEl.classList.add("is-img");
      cavaEl.replaceChildren(h("img", { src: meta.icon, alt: "" }));
    } else {
      cavaEl.classList.remove("is-img");
      cavaEl.innerHTML = pixelSvg(key, 32);
    }

    cnEl.textContent = instName;
    const parts = [];
    if (core && core !== "unknown") parts.push(coreLabel(core));
    if (mc) parts.push(mc);
    if (meta.file) parts.push(meta.file);
    else if (meta.dir) parts.push(meta.dir);
    else if (t.kind === "modpack") parts.push("导入整合包");
    else if (t.kind === "server-in") parts.push("导入服务端");
    else if (t.kind === "java" && !parts.length) parts.push("Java 运行时");
    csEl.textContent = parts.join(" · ") || t.title || "";
  }

  function hasPendingOrSkipped() {
    return pendingData.pending.length > 0 || pendingData.skipped.length > 0;
  }

  function shownWarnings(t) {
    const list = Array.isArray(t?.warnings) ? t.warnings : [];
    const hasPendTab = hasPendingOrSkipped();
    return list.filter(w => {
      if (!w) return false;
      if (hasPendTab && (w.kind === "import-pending" || w.kind === "cf-unresolved")) return false;
      return true;
    });
  }

  function paintHead(t) {
    const sp = specOf(t);
    const tt = !t.ended
      ? sp.title
      : t.cancelled
        ? (sp.cx || "已取消")
        : t.error
          ? sp.fail
          : sp.done;
    const doneSub = typeof sp.doneSub === "function" ? sp.doneSub(hasPendingOrSkipped()) : sp.doneSub;
    const tip = !t.ended ? sp.sub : (!t.error && !t.cancelled && !sp.showDoneSub ? doneSub : "");
    const span = h("span", { text: tt });
    if (tip) setTip(span, tip);
    qEl.replaceChildren(span);

    // 副标题行
    if (pollLost) {
      qsEl.replaceChildren(
        h("span", { class: "tk-warn", "data-tip": pollLostErr || "无法连接 MineDeck" },
          h("span", { html: icon("warn") }),
          "无法刷新任务进度，正在自动重试",
        ),
        createCopyButton({ text: pollLostErr || "无法连接 MineDeck", label: "复制报错信息", tip: "复制报错信息" }),
      );
      return;
    }
    if (!t.ended) {
      qsEl.textContent = t.cancelling ? "正在取消并清理未完成文件，请勿关闭程序" : "请勿关闭程序";
      return;
    }
    if (t.cancelled) {
      qsEl.textContent = sp.cxSub || "未留下未完成文件";
      return;
    }
    if (t.error) {
      qsEl.textContent = "";
      return;
    }
    if (t.kind === "transfer-out" && t.result) {
      const openBtn = isLocal
        ? h("button", {
            type: "button",
            class: "k-btn-ico",
            "aria-label": "打开所在文件夹",
            "data-tip": "打开所在文件夹",
            html: icon("folder"),
            onclick: () => ctx.run(() => ctx.api.post("/api/openpath", { path: String(t.result) })),
          })
        : null;
      qsEl.replaceChildren(
        h("span", { class: "tk-mono", text: String(t.result), "data-tip": String(t.result) }),
        createCopyButton({ text: String(t.result), label: "复制路径", tip: "复制路径" }),
        openBtn,
      );
      return;
    }
    if (t.kind === "world" && t.result) {
      qsEl.textContent = String(t.result);
      return;
    }
    if (t.kind === "adopt" && isAdoptCopy(t, getTaskMeta(taskId))) {
      const note = h("span", {
        text: "原文件夹仍保留，与接管后的服务器互不相干",
        "data-tip": "原文件夹未做任何改动。原来的开服工具若继续运行它，两边是两台互不相干的服务器：存档、配置与玩家数据各自独立，互不同步。",
      });
      qsEl.replaceChildren(note);
      return;
    }
    if (sp.showDoneSub && doneSub) {
      qsEl.textContent = doneSub;
      return;
    }
    qsEl.textContent = "";
  }

  function stepIconHtml(status) {
    if (status === "done") return icon("check");
    if (status === "running") return icon("spinner", "k-spin");
    if (status === "error") return icon("x");
    if (status === "cancelled") return '<i class="tk-dash" aria-hidden="true"></i>';
    return '<i class="tk-px" aria-hidden="true"></i>';
  }

  function paintSteps(t) {
    const list = Array.isArray(t.steps) ? t.steps : [];
    const nodes = list.map(s => {
      const st = s.status || "pending";
      const label = cleanStepName(s.name);
      return h("div", { class: `tk-step is-${st}`, "data-step-status": st },
        h("span", { class: "tk-si", html: stepIconHtml(st) }),
        h("span", { text: label, "data-tip": label !== s.name ? s.name : undefined }),
      );
    });
    stepsEl.replaceChildren(...nodes);
  }

  function paintProg(t) {
    if (t.label) {
      lastProgress = { label: t.label, done: Number(t.done) || 0, total: Number(t.total) || 0 };
    }
    const cells = [...xpEl.children];
    let key = "";
    let lbl = "";
    let bytes = "";
    let pctText = "";
    let pctNum = 0;
    let lit = 0;
    let idle = false;
    let finishedOk = false;

    if (t.ended && !t.error && !t.cancelled) {
      key = "__done__";
      pctText = "100%";
      pctNum = 100;
      lit = CELLS;
      idle = false;
      finishedOk = true;
    } else {
      const src = t.label ? t : lastProgress;
      if (!src) {
        idle = true;
      } else {
        const done = Number(src.done) || 0;
        const total = Number(src.total) || 0;
        pctNum = total > 0 ? Math.min(100, (done / total) * 100) : 0;
        key = progKeyOf(src.label);
        lbl = t.label ? shownProgLabel(t, src.label) : "";
        bytes = done > 0 || total > 0
          ? `${fmtBytes(done) || "0 B"}${total > 0 ? " / " + fmtBytes(total) : ""}`
          : "";
        pctText = total > 0 ? `${Math.floor(pctNum)}%` : "";
        lit = total > 0 ? Math.floor((pctNum / 100) * CELLS + 1e-6) : 0;
        idle = !t.label || !!t.ended;
      }
    }

    progEl.classList.toggle("is-idle", idle);
    lblEl.textContent = lbl;
    bytesEl.textContent = bytes;
    pctEl.textContent = pctText;
    xpEl.setAttribute("aria-valuenow", String(Math.round(pctNum)));

    if (key !== prevProgKey) {
      if (prevProgKey && !finishedOk && litCount > 0) {
        for (const c of cells) c.className = "";
        litCount = 0;
      }
      prevProgKey = key;
    }
    if (lit > litCount) {
      for (let i = litCount; i < lit; i++) {
        cells[i].className = "is-on is-lit";
      }
      litCount = lit;
    } else if (lit < litCount) {
      for (let i = lit; i < litCount; i++) {
        cells[i].className = "";
      }
      litCount = lit;
    }
    if (finishedOk && !xpFlashed) {
      xpFlashed = true;
      xpEl.classList.remove("is-flash");
      void xpEl.offsetWidth;
      xpEl.classList.add("is-flash");
    }
  }

  function slowTooltipOf(t) {
    if (t.netRetry || /^下载/.test(String(t.label || ""))) return SLOW_TIP_DL;
    if (t.kind === "adopt" && (/^复制/.test(String(t.label || "")) || isAdoptCopy(t, getTaskMeta(taskId)))) {
      return SLOW_TIP_BY_KIND.adoptCopy;
    }
    return SLOW_TIP_BY_KIND[t.kind || ""] || SLOW_TIP_BY_KIND[""];
  }

  function formatIdleText(sec) {
    if (sec < 10) return `已 ${sec} 秒无新进度`;
    if (sec < 60) return `已超过 ${Math.floor(sec / 10) * 10} 秒无新进度`;
    return `已超过 ${Math.floor(sec / 60)} 分钟无新进度`;
  }

  function paintNote(t) {
    if (!t) return;
    if (t.ended && t.error && !t.cancelled) {
      const sig = `fail|${t.error}|${t.errorHint || ""}|${t.cleanupFailed ? 1 : 0}`;
      if (renderedNoteSig === sig) return;
      renderedNoteSig = sig;
      const box = h("div", { class: "tk-fail", role: "alert" },
        h("div", { class: "tk-fr" }, h("span", { html: icon("warn") }), h("span", { text: String(t.error) })),
        t.errorHint ? h("div", { class: "tk-fh", text: String(t.errorHint) }) : null,
        t.cleanupFailed
          ? h("div", { class: "tk-flo" }, h("span", { html: icon("folder") }), h("span", { text: LEFTOVER_HINT }))
          : null,
        createCopyButton({ text: String(t.error), label: "复制报错信息", tip: "复制报错信息" }),
      );
      noteInner.replaceChildren(box);
      noteFold.classList.add("is-open");
      return;
    }

    const idleMs = Date.now() - lastActivityAt;
    const isSlow = !t.ended && !t.cancelling && !pollLost && (!!t.netRetry || idleMs >= slowThresholdMs);
    if (isSlow) {
      const txt = t.netRetry
        ? `${t.netRetry.host ? t.netRetry.host + " " : ""}${t.netRetry.what || "下载失败"}，已重试 ${t.netRetry.count || 1} 次`
        : formatIdleText(Math.max(1, Math.floor(idleMs / 1000)));
      const tip = slowTooltipOf(t);
      const sig = `slow|${txt}|${tip}`;
      if (renderedNoteSig === sig) return;
      renderedNoteSig = sig;
      const bar = h("div", { class: "tk-slow", role: "status", "data-tip": tip },
        h("span", { html: icon("clock") }),
        h("span", { class: "tk-slow-txt", text: txt }),
      );
      noteInner.replaceChildren(bar);
      noteFold.classList.add("is-open");
      return;
    }

    if (renderedNoteSig) {
      renderedNoteSig = "";
      noteFold.classList.remove("is-open");
    }
  }

  function paintLog(t) {
    const lines = Array.isArray(t.log) ? t.log : [];
    if (lines.length < renderedLogCount) {
      logList.replaceChildren();
      renderedLogCount = 0;
    }
    if (lines.length === renderedLogCount) return;
    const atBottom = logList.scrollTop + logList.clientHeight >= logList.scrollHeight - 8;
    const frag = document.createDocumentFragment();
    for (let i = renderedLogCount; i < lines.length; i++) {
      frag.appendChild(h("div", { class: logLineClass(lines[i]), text: String(lines[i]) }));
    }
    logList.appendChild(frag);
    renderedLogCount = lines.length;
    if (atBottom) logList.scrollTop = logList.scrollHeight;
    if (logScroll) logScroll.paint();
  }

  // ---- 完成后分段（没装上的文件 / 提示 / 日志） ----
  function normalizePendingItem(raw) {
    const id = String(raw.id || raw.path || "");
    const opts = Array.isArray(raw.options) && raw.options.length
      ? raw.options.slice()
      : ["skip", "local", ...(raw.host || raw.allowTrust ? ["trust"] : [])];
    return {
      id,
      path: String(raw.path || raw.p || id),
      why: String(raw.why || raw.reason || "无法自动下载"),
      note: String(raw.note || raw.detail || ""),
      host: String(raw.host || ""),
      url: String(raw.url || ""),
      options: opts,
    };
  }

  function stateOfPending(id) {
    let st = pendingState.get(id);
    if (!st) {
      st = { act: "", path: "", ack: false, err: "" };
      pendingState.set(id, st);
    }
    return st;
  }

  async function maybeFetchPending(t) {
    if (!t || !t.ended || t.error || t.cancelled) return;
    const inst = resolveInstName(t);
    if (!inst) return;
    const shouldFetch = t.kind === "modpack" || t.kind === "pending" ||
      (Array.isArray(t.pending) && t.pending.length > 0) ||
      (Array.isArray(t.warnings) && t.warnings.some(w => w.kind === "import-pending" || w.kind === "cf-unresolved"));
    if (!shouldFetch) return;
    const key = `${taskId}|${inst}`;
    if (pendingLoadedFor === key) return;
    pendingLoadedFor = key;
    try {
      const res = await ctx.api.get(`/api/instances/${encodeURIComponent(inst)}/import-pending`);
      pendingData = {
        pending: Array.isArray(res?.pending) ? res.pending.map(normalizePendingItem) : [],
        skipped: Array.isArray(res?.skipped) ? res.skipped.map(normalizePendingItem) : [],
      };
    } catch (e) {
      if (isLeft(e)) throw e;
      // 后端若无待决端点数据则退回任务快照里的 pending
      pendingData = {
        pending: Array.isArray(t.pending) ? t.pending.map(normalizePendingItem) : [],
        skipped: [],
      };
    }
    paintHead(task);
    paintTabs(task);
  }

  function switchView(id) {
    activeView = id;
    for (const child of viewsEl.children) {
      child.hidden = child.dataset.view !== id;
    }
    if (id === "log") {
      if (logList) logList.scrollTop = logList.scrollHeight;
      if (logScroll) logScroll.paint();
    } else if (id === "warn") {
      renderWarningsView();
    } else if (id === "pend") {
      renderPendingView();
    }
  }

  function renderWarningsView() {
    let view = viewsEl.querySelector('[data-view="warn"]');
    if (!view) {
      view = h("div", { class: "tk-view", "data-view": "warn" });
      viewsEl.appendChild(view);
    }
    if (warnScroll) { warnScroll.destroy(); warnScroll = null; }

    const inst = resolveInstName(task);
    const list = shownWarnings(task);
    const listEl = h("div", { class: "tk-warn-list" });
    for (const w of list) {
      const items = Array.isArray(w.items) ? w.items : [];
      const acts = [];
      if (w.kind === "tunnel-create" && inst) {
        acts.push(h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "前往网络与联机",
          onclick: () => go(`/inst/${encodeURIComponent(inst)}/net`),
        }));
      } else if (w.kind === "java-req" && inst) {
        acts.push(h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "更换 Java",
          onclick: () => go(`/inst/${encodeURIComponent(inst)}/settings`),
        }));
      } else if (w.kind === "download-failed" && task?.canRetry) {
        acts.push(h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: "重试",
          onclick: () => doRetry(),
        }));
      }

      listEl.appendChild(h("div", { class: "tk-wb", "data-warn-kind": w.kind || "" },
        h("div", { class: "tk-wt", "data-tip": w.note || undefined },
          h("span", { html: icon("warn") }),
          h("span", { text: w.title || "提示" }),
        ),
        w.note ? h("div", { class: "tk-wnote", text: w.note }) : null,
        items.length
          ? h("ul", { class: "tk-wi" },
              ...items.map(it => {
                const name = typeof it === "string" ? it : (it.name || it.path || "");
                const url = typeof it === "object" && it.url ? it.url : "";
                if (url) {
                  return h("li", null,
                    h("a", {
                      class: "k-link",
                      href: url,
                      onclick: e => { e.preventDefault(); openURL(url); },
                    }, name, h("span", { html: icon("share") })),
                  );
                }
                return h("li", { class: it.mono ? "tk-mono" : "", text: name });
              }),
            )
          : null,
        acts.length ? h("div", { class: "tk-wa" }, ...acts) : null,
      ));
    }

    const wrap = h("div", { class: "tk-log-wrap" }, listEl);
    view.replaceChildren(wrap);
    warnScroll = attachVScroll(wrap);
  }

  function renderPendingView() {
    let view = viewsEl.querySelector('[data-view="pend"]');
    if (!view) {
      view = h("div", { class: "tk-view", "data-view": "pend" });
      viewsEl.appendChild(view);
    }
    if (pendScroll) { pendScroll.destroy(); pendScroll = null; }

    const inst = resolveInstName(task);
    const allItems = [...pendingData.pending, ...pendingData.skipped];
    const anyTrust = allItems.some(x => x.options.includes("trust"));
    const pmsgEl = h("span", { class: "tk-pmsg" });

    function showPMsg(msg, soft = false) {
      pmsgEl.textContent = msg;
      pmsgEl.classList.toggle("is-soft", soft);
    }

    const pbar = h("div", { class: "tk-pbar" },
      anyTrust
        ? h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            text: "全选可下载项",
            onclick: () => {
              let n = 0;
              for (const x of pendingData.pending) {
                const st = stateOfPending(x.id);
                if (!st.act && x.options.includes("trust")) {
                  st.act = "trust";
                  st.err = "";
                  n++;
                }
              }
              if (!n) showPMsg("没有可从外部站点下载的项", true);
              else renderPendingView();
            },
          })
        : null,
      anyTrust
        ? h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            text: "确认这些站点的风险",
            onclick: () => {
              let n = 0;
              for (const x of allItems) {
                const st = stateOfPending(x.id);
                if (st.act === "trust" && !st.ack) {
                  st.ack = true;
                  st.err = "";
                  n++;
                }
              }
              if (!n) showPMsg("请先选择「信任站点并下载」，再确认风险", true);
              else renderPendingView();
            },
          })
        : null,
      h("span", { class: "k-sp" }),
      isLocal && inst
        ? h("button", {
            type: "button",
            class: "k-btn-ico",
            "aria-label": "打开服务器文件夹",
            "data-tip": "打开服务器文件夹",
            html: icon("folder"),
            onclick: () => ctx.run(() => ctx.api.post(`/api/instances/${encodeURIComponent(inst)}/opendir`)),
          })
        : null,
    );

    const listEl = h("div", { class: "tk-plist" });

    if (!pendingData.pending.length) {
      if (pendingData.skipped.length) {
        listEl.appendChild(h("div", { class: "tk-pdone is-info" },
          h("span", { html: icon("info") }),
          `已跳过 ${pendingData.skipped.length} 个文件，未安装`,
        ));
      } else {
        listEl.appendChild(h("div", { class: "tk-pdone" },
          h("span", { html: icon("check") }),
          "没装上的文件已全部处理完成",
        ));
      }
    }

    function makePendingRow(item, skipped) {
      const st = stateOfPending(item.id);
      const moreEl = h("div", { class: "tk-pmore" });
      const errEl = st.err
        ? h("div", { class: "tk-perr" }, h("span", { html: icon("warn") }), h("span", { text: st.err }))
        : null;

      function paintMore() {
        if (st.act === "local") {
          const inp = h("input", {
            type: "text",
            class: "tk-pinp",
            placeholder: "本地文件或文件夹的完整路径",
            value: st.path,
            "aria-label": `${item.path} 本地路径`,
            oninput: () => {
              st.path = inp.value;
              inp.classList.remove("is-bad");
              syncApplyBtn();
            },
          });
          moreEl.replaceChildren(inp);
        } else if (st.act === "trust") {
          const ck = h("button", {
            type: "button",
            role: "checkbox",
            "aria-checked": String(st.ack),
            class: "tk-ck" + (st.ack ? " is-on" : ""),
            onclick: () => {
              st.ack = !st.ack;
              ck.classList.toggle("is-on", st.ack);
              ck.classList.remove("is-bad");
              ck.setAttribute("aria-checked", String(st.ack));
              syncApplyBtn();
            },
          },
            h("span", { class: "tk-ck-bx", html: icon("check") }),
            h("span", null, "信任 ", h("span", { class: "tk-mono", text: item.host || "该站点" }), " 的下载"),
          );
          moreEl.replaceChildren(ck);
        } else {
          moreEl.replaceChildren();
        }
      }

      const seg = createSeg({
        options: item.options.map(o => ({ value: o, label: ACT_LABELS[o] || o })),
        value: st.act,
        size: "field",
        label: `${item.path} 处理方式`,
        onChange: v => {
          st.act = v;
          st.err = "";
          paintMore();
          syncApplyBtn();
          if (pendScroll) pendScroll.paint();
        },
      });
      seg.el.classList.add("tk-pnd-seg");
      paintMore();

      return h("div", { class: "tk-pnd" + (skipped ? " is-skipped" : "") + (applyingPending ? " is-busy" : ""), "data-pid": item.id },
        h("div", { class: "tk-pr1" },
          h("span", { class: "tk-pp", text: item.path, "data-tip": item.path }),
          skipped ? h("span", { class: "tk-ptag", text: "已跳过" }) : null,
          item.url
            ? h("button", {
                type: "button",
                class: "k-btn-ico",
                "aria-label": "在浏览器中打开下载地址",
                "data-tip": "在浏览器中打开下载地址",
                html: icon("share"),
                onclick: () => openURL(item.url),
              })
            : null,
        ),
        h("div", { class: "tk-pwhy", "data-tip": item.note || undefined },
          item.why,
          item.host ? h("span", { class: "tk-host", text: ` · ${item.host}` }) : null,
        ),
        seg.el,
        moreEl,
        errEl,
      );
    }

    for (const item of pendingData.pending) listEl.appendChild(makePendingRow(item, false));

    if (pendingData.skipped.length) {
      const foldBtn = h("button", {
        type: "button",
        class: "tk-pfold" + (skippedOpen ? " is-open" : ""),
        onclick: () => {
          skippedOpen = !skippedOpen;
          renderPendingView();
        },
      }, h("span", { text: `已跳过 ${pendingData.skipped.length} 个` }), h("span", { html: icon("chevronDown") }));
      listEl.appendChild(foldBtn);
      if (skippedOpen) {
        for (const item of pendingData.skipped) listEl.appendChild(makePendingRow(item, true));
      }
    }

    const applyBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-pri",
      text: applyingPending ? "正在处理…" : "应用所选的处理",
      onclick: () => applyPendingActions(view, showPMsg),
    });

    function computeApplyWhy() {
      const visibleItems = skippedOpen ? allItems : pendingData.pending;
      const chosen = visibleItems.filter(x => !!stateOfPending(x.id).act);
      if (chosen.some(x => stateOfPending(x.id).act === "local" && !stateOfPending(x.id).path.trim())) {
        return "请填写本地文件或文件夹的完整路径";
      }
      if (chosen.some(x => stateOfPending(x.id).act === "trust" && !stateOfPending(x.id).ack)) {
        return "请先确认信任该站点的下载";
      }
      if (!chosen.length) return "请至少为一个文件选择处理方式";
      return "";
    }

    function syncApplyBtn() {
      if (applyingPending) {
        applyBtn.setAttribute("aria-disabled", "true");
        return;
      }
      const why = computeApplyWhy();
      if (why) {
        applyBtn.setAttribute("aria-disabled", "true");
        setTip(applyBtn, why);
      } else {
        applyBtn.removeAttribute("aria-disabled");
        setTip(applyBtn, "");
      }
    }
    syncApplyBtn();

    const foot = h("div", { class: "tk-pfoot", hidden: !pendingData.pending.length && !skippedOpen },
      pmsgEl,
      h("span", { class: "k-sp" }),
      applyBtn,
    );

    const wrap = h("div", { class: "tk-log-wrap" }, listEl);
    view.replaceChildren(h("div", { class: "tk-pv" }, pbar, wrap, foot));
    pendScroll = attachVScroll(wrap);
  }

  async function applyPendingActions(view, showPMsg) {
    if (applyingPending) return;
    const inst = resolveInstName(task);
    if (!inst) return;
    const pool = skippedOpen ? [...pendingData.pending, ...pendingData.skipped] : pendingData.pending;
    const items = [];
    for (const x of pool) {
      const st = stateOfPending(x.id);
      if (!st.act) continue;
      const row = view.querySelector(`[data-pid="${CSS.escape(x.id)}"]`);
      if (st.act === "local" && !st.path.trim()) {
        const inp = row?.querySelector(".tk-pinp");
        if (inp) { inp.classList.add("is-bad"); shake(inp); inp.focus(); }
        showPMsg("请填写本地文件或文件夹的完整路径");
        return;
      }
      if (st.act === "trust" && !st.ack) {
        const ck = row?.querySelector(".tk-ck");
        if (ck) { ck.classList.add("is-bad"); shake(ck); }
        showPMsg("请先确认信任该站点的下载");
        return;
      }
      items.push({
        id: x.id,
        act: st.act,
        ...(st.act === "local" ? { path: st.path.trim() } : {}),
        ...(st.act === "trust" ? { ack: true } : {}),
      });
    }
    if (!items.length) {
      showPMsg("请至少为一个文件选择处理方式");
      return;
    }
    applyingPending = true;
    renderPendingView();
    try {
      const res = await ctx.api.post(`/api/instances/${encodeURIComponent(inst)}/import-pending`, { items });
      const resolved = Array.isArray(res?.resolved) ? res.resolved : [];
      for (const r of resolved) {
        const st = stateOfPending(r.id);
        if (r.ok) {
          st.act = "";
          st.path = "";
          st.ack = false;
          st.err = "";
          if (task && Array.isArray(task.log)) {
            task.log = [...task.log, `已处理：${r.path || r.id}（${ACT_LABELS[r.act] || r.act}）`];
          }
        } else {
          st.err = r.note || "处理失败";
        }
      }
      if (Array.isArray(res?.pending)) pendingData.pending = res.pending.map(normalizePendingItem);
      if (Array.isArray(res?.skipped)) pendingData.skipped = res.skipped.map(normalizePendingItem);
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("应用待决处理失败", e);
    } finally {
      applyingPending = false;
      if (task) {
        paintHead(task);
        paintLog(task);
        paintTabs(task);
        if (activeView === "pend") renderPendingView();
      }
    }
  }

  function paintTabs(t) {
    // 进行中 / 失败 / 取消时只显示日志，不展开分段
    if (!t || !t.ended || t.error || t.cancelled) {
      if (renderedTabsSig) {
        renderedTabsSig = "";
        tabsFold.classList.remove("is-open");
        switchView("log");
      }
      return;
    }
    const opts = [];
    if (hasPendingOrSkipped()) {
      const n = pendingData.pending.length;
      opts.push({ value: "pend", label: n ? `没装上的文件 ${n}` : "没装上的文件", tip: PEND_TIP });
    }
    const warns = shownWarnings(t);
    if (warns.length) {
      opts.push({ value: "warn", label: `提示 ${warns.length}` });
    }
    if (opts.length) {
      opts.push({ value: "log", label: "日志" });
    }
    if (!opts.length) {
      if (renderedTabsSig) {
        renderedTabsSig = "";
        tabsFold.classList.remove("is-open");
        switchView("log");
      }
      return;
    }
    const sig = opts.map(o => `${o.value}:${o.label}`).join("|");
    if (sig === renderedTabsSig) return;
    const firstAppear = !renderedTabsSig;
    const pendJustArrived = !seenPendTab && opts[0].value === "pend";
    if (opts.some(o => o.value === "pend")) seenPendTab = true;
    renderedTabsSig = sig;
    if (firstAppear || pendJustArrived || !opts.some(o => o.value === activeView)) {
      activeView = opts[0].value;
    }
    if (tabsSeg) { tabsSeg.destroy(); tabsSeg = null; }
    tabsSeg = createSeg({
      options: opts,
      value: activeView,
      size: "pill",
      label: "查看任务详情",
      onChange: v => switchView(v),
    });
    tabsInner.replaceChildren(h("div", { class: "tk-tabs-row" }, tabsSeg.el));
    tabsFold.classList.add("is-open");
    switchView(activeView);
  }

  // ---- 动作：取消 / 重试 / 返回修改 / B3-20 自动接续待装清单 ----
  async function doCancel() {
    if (!task || task.ended || task.cancelling || !task.canCancel) return;
    const sp = specOf(task);
    const name = resolveInstName(task) || "此任务";
    const choice = await ctx.wait(confirm({
      danger: true,
      icon: "stop",
      title: sp.askTitle ? sp.askTitle(name) : `取消「${name}」？`,
      body: sp.askBody || "将中止当前后台任务并清理未完成文件。",
      cancelText: sp.askKeep || "继续",
      okText: sp.cxBtn || "取消任务",
    }));
    if (choice !== "ok") return;
    try {
      if (task.kind === "world") {
        await ctx.api.post("/api/world/cancel", { taskId });
      } else {
        await ctx.api.post(`/api/tasks/${encodeURIComponent(taskId)}/cancel`);
      }
      if (task && !task.ended) {
        task.cancelling = true;
        paintHead(task);
        paintPills(task);
      }
      await pollOnce();
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("取消任务失败", e);
    }
  }

  async function doRetry() {
    if (!task || !task.canRetry) return;
    try {
      const res = await ctx.api.post(`/api/tasks/${encodeURIComponent(taskId)}/retry`);
      const nextId = res && res.taskId;
      if (!nextId) throw new Error("未返回新任务编号");
      carryHandoff(taskId, nextId);
      go(`/task/${encodeURIComponent(nextId)}`, { replace: true });
    } catch (e) {
      if (isLeft(e)) return;
      toastErr("重试任务失败", e);
    }
  }

  function doBackEdit() {
    const dest = activateFormDraft(taskId);
    if (dest) go(dest);
  }

  async function maybeChainModCart(t) {
    if (modCartChaining || !t || !t.ended || t.error || t.cancelled || !t.result) return false;
    const mc = consumeModCartHandoff(taskId);
    if (!mc) return false;
    modCartChaining = true;
    const inst = mc.inst || resolveInstName(t);
    try {
      const res = await ctx.api.post(`/api/instances/${encodeURIComponent(inst)}/modcart/install`, {
        withDeps: true,
        includeDraft: true,
        expect: mc.expect,
        expectLocal: mc.expectLocal,
      });
      if (res && res.taskId) {
        const oldMeta = getTaskMeta(taskId) || {};
        saveTaskMeta(res.taskId, { name: inst, inst, core: oldMeta.core, mc: oldMeta.mc });
        go(`/task/${encodeURIComponent(res.taskId)}`, { replace: true });
        return true;
      }
    } catch (e) {
      if (isLeft(e)) return true;
      toastErr("自动安装待装清单失败", e);
    } finally {
      modCartChaining = false;
    }
    return false;
  }

  function paintPills(t) {
    if (!leftSlot || !rightSlot) return;
    const sp = specOf(t);
    const inst = resolveInstName(t);
    const hasDraft = hasFormDraft(taskId);

    let leftSpec = null;
    let rightSpec = null;

    if (!t.ended) {
      if (!t.cancelling && t.canCancel && !pollLost) {
        leftSpec = { id: "t-cancel", label: sp.cxBtn || "取消任务", onClick: doCancel };
      }
    } else if (t.cancelled) {
      if (hasDraft) {
        leftSpec = {
          id: "t-back-edit",
          label: "返回修改",
          back: true,
          tip: "已填写的配置会保留，点击「返回修改」可返回表单继续调整。",
          onClick: doBackEdit,
        };
      }
      if (t.kind === "world" && inst) {
        rightSpec = { id: "t-go", label: "返回服务器", pri: true, onClick: () => go(sp.dest(inst)) };
      }
    } else if (t.error) {
      if (hasDraft) {
        leftSpec = {
          id: "t-back-edit",
          label: "返回修改",
          back: true,
          tip: "已填写的配置会保留，点击「返回修改」可返回表单继续调整。",
          onClick: doBackEdit,
        };
      }
      if (t.kind === "world" && inst) {
        rightSpec = { id: "t-go", label: "返回服务器", pri: true, tip: sp.failHint, onClick: () => go(sp.dest(inst)) };
      } else if (t.canRetry) {
        rightSpec = {
          id: "t-retry",
          label: "重试",
          ic: "refresh",
          pri: true,
          tip: t.cleanupFailed ? "" : sp.failHint,
          onClick: doRetry,
        };
      }
    } else {
      const goLabel = t.kind === "java" && !inst ? "完成" : sp.go;
      rightSpec = {
        id: "t-go",
        label: goLabel,
        ic: "check",
        pri: true,
        onClick: () => {
          servers.refresh().catch(() => {});
          go(sp.dest(inst));
        },
      };
    }

    const sig = JSON.stringify([
      leftSpec ? [leftSpec.id, leftSpec.label] : null,
      rightSpec ? [rightSpec.id, rightSpec.label] : null,
    ]);
    if (sig === renderedPillsSig) return;
    renderedPillsSig = sig;

    function makePill(s) {
      if (!s) return null;
      return h("button", {
        type: "button",
        id: s.id,
        class: "tk-pill" + (s.pri ? " is-pri" : "") + (s.back ? " is-back" : ""),
        "data-tip": s.tip || undefined,
        onclick: s.onClick,
      },
        s.back ? h("span", { html: icon("chevronRight") }) : s.ic ? h("span", { html: icon(s.ic) }) : null,
        h("span", { text: s.label }),
      );
    }

    leftSlot.replaceChildren(...(leftSpec ? [makePill(leftSpec)] : []));
    rightSlot.replaceChildren(...(rightSpec ? [makePill(rightSpec)] : []));
  }

  function applySnapshot(t) {
    const progressSig = JSON.stringify({
      steps: (t.steps || []).map(s => s.status),
      label: t.label || "",
      done: t.done || 0,
      total: t.total || 0,
      logLen: (t.log || []).length,
      ended: !!t.ended,
    });
    if (progressSig !== lastSig) {
      lastSig = progressSig;
      lastActivityAt = Date.now();
    }

    task = t;
    pollLost = false;
    pollLostErr = "";
    syncDock(t, false);

    if (builtForId !== taskId) buildSkeleton(t);
    else paintCover(t);

    paintHead(t);
    paintSteps(t);
    paintProg(t);
    paintNote(t);
    paintLog(t);
    paintTabs(t);
    paintPills(t);

    if (t.ended) {
      stopPolling();
      servers.refresh().catch(() => {});
      ctx.run(async () => {
        const chained = await maybeChainModCart(t);
        if (!chained) await maybeFetchPending(t);
      });
    }
  }

  async function pollOnce() {
    if (!taskId) {
      renderGone();
      return;
    }
    try {
      const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(taskId)}`);
      applySnapshot(snap);
    } catch (e) {
      if (isLeft(e)) throw e;
      if (e.status === 404) {
        renderGone();
        return;
      }
      if (!task) {
        stopPolling();
        const errNode = errorState("无法读取任务进度", e, { onRetry: () => startTask(taskId) });
        if (errNode) ctx.el.replaceChildren(h("div", { class: "tk-gone" }, errNode));
        return;
      }
      pollLost = true;
      pollLostErr = e.raw || e.message || "无法连接 MineDeck";
      paintHead(task);
      paintNote(task);
      paintPills(task);
    }
  }

  function startTask(nextId) {
    stopPolling();
    taskId = String(nextId || "").trim();
    slowThresholdMs = getSlowThresholdMs();
    task = null;
    lastProgress = null;
    pollLost = false;
    pollLostErr = "";
    lastSig = "";
    lastActivityAt = Date.now();
    pendingLoadedFor = "";
    pendingData = { pending: [], skipped: [] };
    pendingState.clear();
    skippedOpen = false;
    builtForId = "";
    if (!taskId) {
      renderGone();
      return;
    }
    stopPoll = ctx.poll(() => pollOnce(), POLL_MS);
    slowTickId = setInterval(() => {
      if (task && !task.ended && !pollLost) paintNote(task);
    }, 1000);
  }

  startTask(taskId);

  return {
    update(params) {
      const nextId = String(params?.id || "").trim();
      if (nextId !== taskId) startTask(nextId);
    },
    unmount() {
      stopPolling();
      clearSubHelpers();
    },
  };
}
