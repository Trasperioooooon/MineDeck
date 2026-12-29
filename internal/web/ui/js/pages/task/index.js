// 后台任务进度页（#/task/:id，按 API.md 与草图 task.html / task.js 独立重写）。
// 支持全部任务类型（建服、整合包、现成服务端、换地图、交接包导入/导出、接管复制/原位、更换 Java、待装清单、补装文件），
// 含 30 格像素经验条、B3-19 括号归一化步骤名、B3-18 慢提示黄条、A1 日志折行、完成后才展开的待决/提示/日志分段、
// C2 原请求重试、返回修改草稿恢复、B3-20 建服后自动衔接待装清单安装，以及按任务来源联动底部胶囊高亮。

import { isLeft, streamURL } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h, language, msgText, tr } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { openLink, openURL } from "../../core/host.js";
import { go } from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { CORES as PIXEL_CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { confirm } from "../../kit/confirm.js";
import { createCopyButton } from "../../kit/copy.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { coreLabel } from "../../parts/create/core-picker.js";
import { copyLogSelection, rememberLogPosition, serverCoreLabel, setLogText } from "../../parts/inst-util.js";
import {
  activateFormDraft,
  carryHandoff,
  consumeModCartHandoff,
  getTaskMeta,
  hasFormDraft,
  peekModCartHandoff,
  saveTaskMeta,
} from "../../parts/create/handoff.js";
import {
  copyingServer, isAdoptCopy, isServerPackInstall, logCut, logLineClass,
  progressKind, progKeyOf, shownProgLabel, stepLabel, taskMeta,
} from "./snapshot.js";

export const packs = ["progress", "install", "home", "detail", "network", "create"];
export const styles = ["pages/task.css"];

const CELLS = 30;
const POLL_MS = 600;
const DEFAULT_SLOW_MS = 30000;
const PENDING_BATCH_LIMIT = 500;
const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

const TUNNEL_CLEANUP_HINT = "未能自动清理新建的临时隧道，请前往「设置 → 内网穿透」或服务商后台检查清理。";
const PEND_TIP = "这些文件无法自动下载，需逐项选择处理方式：用本地文件代替、跳过，或在确认第三方站点可信后下载。已跳过的文件后续仍可在服务器详情页处理。";
const SLOW_TIP_BY_KIND = {
  "transfer-out": "要打包的文件较多或体积较大时，打包耗时较长，请耐心等待。",
  world: "地图文件较多或体积较大时，复制至暂存区耗时较长，请耐心等待。",
  adopt: "服务器文件夹中的文件较多时，检查与登记耗时较长，请耐心等待。",
  adoptCopy: "服务器文件较多或体积较大时，复制耗时较长，请耐心等待。",
  "transfer-in": "交接包中的文件较多或体积较大时，解包耗时较长，请耐心等待。",
  "tunnel-move": "正在等待新节点建立连接并上线，请耐心等待。",
};

const ACT_LABELS = {
  skip: "跳过",
  local: "用本地文件代替",
  trust: "信任站点并下载",
};

const PENDING_REASON_LABELS = {
  cf: "未配置 CurseForge API Key",
  host: "站点不在允许列表中",
  nohash: "整合包未提供校验值",
  badurl: "下载地址不合法",
  hash: "文件校验不符",
};

function createSpec() {
  return {
    from: "new",
    title: tr("progress.creating", "正在创建服务器"),
    sub: tr("progress.downloading", "正在下载创建服务器所需的文件。"),
    done: tr("progress.success", "服务器已建好"),
    doneSub: tr("progress.complete", "Java、服务端与配置均已就绪"),
    fail: tr("progress.failed", "服务器创建失败"),
    cx: tr("progress.cancelled", "已取消创建"),
    cxBtn: tr("progress.cancel", "取消创建"),
    cxSub: tr("progress.cleaned", "未留下未完成文件"),
    failHint: tr("progress.retryHint", "已下载的文件有缓存，重试速度较快。"),
    go: tr("progress.openConsole", "完成，进入控制台"),
    askTitle: name => tr("progress.confirm", "取消创建「{name}」？", { name }),
    askBody: tr("progress.consequence", "将删除未建完的文件夹，已下载的文件会保留在缓存中。"),
    askKeep: tr("progress.continue", "继续创建"),
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  };
}

const KIND_SPECS = {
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
    sub: "正在检查文件夹并准备 Java。不会改动现有存档与配置（更改端口时仅更新端口项）。",
    done: "服务器已接管",
    doneSub: "已添加至 MineDeck，可直接启动和管理",
    fail: "服务器接管失败",
    cx: "已取消接管",
    cxBtn: "取消接管",
    cxSub: "已删除复制的部分，原文件夹保持不变。",
    failHint: "服务器文件夹中的原有文件未被删除或修改，可重试。",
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
    failHint: "未保留不完整的交接包，可重试（详情见任务日志）。",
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
    cxSub: "未替换任何文件，原有存档保持不变。",
    failHint: "原有文件均未丢失，可在「世界与备份 → 换地图」查看当前使用的存档。",
    go: "完成，返回服务器",
    askTitle: n => `取消更换「${n}」的地图？`,
    askBody: "将中止导入并清理暂存文件，原有存档保持不变。",
    askKeep: "继续更换",
    dest: inst => `/inst/${encodeURIComponent(inst)}/world/map`,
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
    dest: inst => (inst ? `/inst/${encodeURIComponent(inst)}/settings/jvm` : "/settings/java"),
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
  build: {
    from: "inst",
    title: "正在更换服务端构建",
    sub: "正在下载目标构建并更新启动配置，原有存档与配置保持不变。",
    done: "服务端构建已更换",
    doneSub: "下次启动该服务器时生效",
    showDoneSub: true,
    fail: "更换构建失败",
    cx: "已取消更换构建",
    cxBtn: "",
    failHint: "原有构建保持不变，可返回重试。",
    go: "完成，返回服务器",
    dest: inst => `/inst/${encodeURIComponent(inst)}/settings/jvm`,
  },
  // 重新安装核心（B5-34）：从详情页「···」或控制台横幅进来；失败、取消都不改服务器文件夹，标题下面写「原有核心保持不变」（failSub），失败照样能重试
  core: {
    from: "inst",
    title: "正在重新安装核心",
    sub: "只重新下载核心、重新运行安装器，存档、模组与配置保持不变。",
    done: "核心已重新安装",
    doneSub: "下次启动该服务器时生效",
    showDoneSub: true,
    fail: "重新安装核心失败",
    failSub: "原有核心保持不变",
    cx: "已取消重新安装",
    cxBtn: "取消安装",
    cxSub: "原有核心保持不变",
    failHint: "已下载的文件有缓存，重试速度较快。",
    go: "完成，返回服务器",
    askTitle: n => `取消重新安装「${n}」的核心？`,
    askBody: "将停止安装并清理临时文件，原有核心保持不变。",
    askKeep: "继续安装",
    dest: inst => `/inst/${encodeURIComponent(inst)}/console`,
  },
  "mods-update": {
    from: "inst",
    title: "正在更新插件或模组",
    sub: "正在下载新版本文件并归档旧版本，失败时原有文件保持不变。",
    done: "插件或模组已更新",
    doneSub: "旧版本已归档至 .minedeck/已删除，新版本将在下次启动时生效",
    showDoneSub: true,
    fail: "更新失败",
    cx: "已取消更新",
    cxBtn: "",
    failHint: "原有文件保持不变，可返回重试。",
    go: "完成，返回服务器",
    dest: inst => `/inst/${encodeURIComponent(inst)}/addons`,
  },
  // 工具箱「整合包转服务端包」的分析、开服验证、生成（结果在工具箱那一页看）
  serverpack: {
    from: "toolbox",
    title: "正在处理整合包",
    sub: "正在下载整合包中的文件、分析模组，或进行开服验证。",
    done: "已完成",
    doneSub: "可回到工具箱查看分类、验证结果或下载服务端包",
    showDoneSub: true,
    fail: "未能完成",
    cx: "已取消",
    cxBtn: "取消",
    cxSub: "临时文件已清理",
    failHint: "可回到工具箱查看原因，调整后重试。",
    go: "返回工具箱",
    askTitle: () => "取消整合包转换任务？",
    askBody: "将停止当前步骤并清理临时文件。",
    askKeep: "继续",
    dest: () => "/toolbox/serverpack",
  },
  "tunnel-move": {
    from: "inst",
    title: "正在迁移隧道",
    sub: "正在新节点建立隧道并验证连接，就绪前原隧道保持在线。",
    done: "隧道迁移完成",
    doneSub: "已切换到新隧道并清理原隧道",
    showDoneSub: true,
    fail: "隧道迁移失败",
    cx: "已取消迁移",
    cxBtn: "取消迁移",
    cxSub: "已清理新隧道，原隧道保持不变",
    failHint: "原隧道保持不变，可返回重试。",
    askTitle: n => `取消迁移「${n}」的隧道？`,
    askBody: "将停止并清理新建的隧道，原隧道保持不变。",
    askKeep: "继续迁移",
    go: "完成，返回联机",
    dest: inst => (inst ? `/inst/${encodeURIComponent(inst)}/net` : "/settings/tunnels"),
  },
  // 开启远程语音（#48，草图 task.js 的 voice）：首页、详情页点「启动」时问的对话框、联机页语音卡自己画进度；人走开了（换页、刷新）
  // 从任务列表点进来看到的是这一页。三步（勾了「同时安装音乐共享组件」时四步），再做一遍时做完的那几步跳过；不能取消
  voice: {
    from: "inst",
    title: "正在开启远程语音",
    sub: "正在安装 Simple Voice Chat、新建语音隧道并写入语音地址，不改动其他配置。",
    done: "远程语音已开启",
    doneSub: "好友安装同版本的 Simple Voice Chat 后，即可在游戏内语音",
    showDoneSub: true,
    fail: "远程语音未能开启",
    failHint: "已完成的步骤会保留，下次开启时从未完成的那一步继续。",
    go: "完成，返回服务器",
    dest: inst => (inst ? `/inst/${encodeURIComponent(inst)}/net` : "/"),
  },
};

function fmtBytes(n) {
  let v = Number(n) || 0;
  // 中文原有的 GB 读数保留一位小数。
  if (language && language.lang !== "zh-CN") return language.formatBytes(v);
  if (v <= 0) return "";
  const units = ["B", "KB", "MB", "GB"];
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return v.toFixed(i ? 1 : 0) + " " + units[i];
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

function parentDirOf(filePath) {
  const raw = String(filePath || "").trim().replace(/[\\/]+$/, "");
  const idx = Math.max(raw.lastIndexOf("\\"), raw.lastIndexOf("/"));
  if (idx < 0) return raw;
  if (idx === 0) return raw[0];
  const dir = raw.slice(0, idx);
  if (/^[A-Za-z]:$/.test(dir)) return dir + "\\";
  return dir;
}

function activeLineSwitch(t) {
  const sw = t?.netSwitch;
  if (!sw || typeof sw !== "object" || !sw.host) return null;
  return sw;
}

function activeNetRetry(t) {
  const net = t?.net;
  if (!net || typeof net !== "object") return null;
  if (net.ago != null && Number(net.ago) > 60) return null;
  return net;
}

function isSafeHttpsUrl(raw) {
  return typeof raw === "string" && /^https:\/\//i.test(raw.trim());
}

export function mount(ctx) {
  const creating = createSpec();
  let taskId = String(ctx.params?.id || "").trim();
  let taskSeq = 0;
  let slowThresholdMs = getSlowThresholdMs();
  let task = null;
  let lastProgress = null;
  let pollLost = false;
  let pollLostErr = null;
  let isLocal = appInfo.value?.local !== false;
  let canManage = Boolean(appInfo.value?.canManage ?? isLocal);
  let isRemoteAdmin = Boolean(appInfo.value?.remoteAdmin);
  let stopPoll = null;
  let cancelSlowTimer = null;
  let lastActivityAt = Date.now();
  let lastSig = "";
  let pendingLoadedFor = "";
  let pendingSettledFor = "";
  let pendingData = { pending: [], skipped: [] }; // 规范化后的待决文件列表
  let pendingState = new Map(); // id -> { act, path, ack, err }
  let skippedOpen = false;
  let applyingPending = false;
  let retrying = false;
  let modCartChaining = false;
  let activeView = "log";
  let builtForId = "";

  // DOM 引用
  let qEl = null;
  let qSpanEl = null;
  let qsEl = null;
  let covEl = null;
  let cavaEl = null;
  const nameSize = new ResizeObserver(entries => {
    for (const { target } of entries) {
      target.classList.toggle("is-long", target.clientHeight > parseFloat(getComputedStyle(target).lineHeight) + 1);
      setTip(target, target.scrollHeight > target.clientHeight + 1 ? target.textContent : "");
    }
  });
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
  let slowBarEl = null;
  let slowTxtEl = null;
  let lostWarnEl = null;
  let lostCopyBtn = null;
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
  let renderedLog = null;
  let renderedCoverSig = "";
  let renderedQText = "";
  let renderedQTip = "";
  let renderedQsSig = "";
  let renderedNoteSig = "";
  let renderedNoteKind = "";
  let renderedTabsSig = "";
  let renderedPillsSig = "";
  let seenPendTab = false;

  ctx.sub(appInfo, info => {
    if (!info) return;
    const nextLocal = typeof info.local === "boolean" ? info.local : isLocal;
    const nextManage = Boolean(info.canManage ?? nextLocal);
    const nextRemoteAdmin = Boolean(info.remoteAdmin);
    if (nextLocal !== isLocal || nextManage !== canManage || nextRemoteAdmin !== isRemoteAdmin) {
      isLocal = nextLocal;
      canManage = nextManage;
      isRemoteAdmin = nextRemoteAdmin;
      if (task && builtForId === taskId) {
        paintHead(task);
        paintPills(task);
        if (activeView === "pend") renderPendingView();
      }
    }
  });

  function resolveInstCore(t) {
    const meta = getTaskMeta(taskId);
    if (meta?.core) return String(meta.core);
    const inst = resolveInstName(t);
    const list = servers.value || [];
    const found = inst ? list.find(x => x.name === inst) : null;
    if (found?.core) return String(found.core);
    return taskMeta(t).core || "";
  }

  function specOf(t) {
    const k = String(t?.kind || "");
    const base = KIND_SPECS[k] || creating;
    if (base === creating && (t.cancelling || progressKind(t) !== "download")) return { ...base, sub: "" };
    if (k === "adopt" && isAdoptCopy(t, getTaskMeta(taskId))) {
      return {
        ...base,
        sub: "正在复制服务器文件并准备 Java，原文件夹保持不变。",
        doneSub: "已复制至服务器存放文件夹并添加至 MineDeck，可直接启动和管理",
        failHint: "已清理复制的文件，原文件夹未被改动，可重试。",
      };
    }
    if (k === "server-in" && isServerPackInstall(t)) {
      // 先下载、安装核心再解压（作者 12-05 定，草图 task.html 的 core=install）；取消确认框同新建
      return {
        ...base,
        sub: "正在准备 Java、按包内声明的版本安装服务端，再解压压缩包中的存档、模组、插件和配置。",
        askBody: "将删除未建完的文件夹，已下载的文件会保留在缓存中。",
      };
    }
    if (k === "mods") {
      const core = resolveInstCore(t);
      const isHybrid = /^(mohist|banner|arclight|taiyitist)$/i.test(core);
      const isMod = /^(fabric|forge|neoforge|quilt)$/i.test(core);
      const sub = isHybrid
        ? "正在下载清单中的插件与模组及其前置，将放入服务器的 plugins / mods 文件夹。"
        : isMod
          ? "正在下载清单中的模组及其前置，将放入服务器的 mods 文件夹。"
          : "正在下载清单中的插件及其前置，将放入服务器的 plugins 文件夹。";
      const tab = isHybrid ? "插件和模组" : isMod ? "模组" : "插件";
      return {
        ...base,
        sub,
        failHint: `可返回服务器的「${tab}」页在待装清单中重新安装。已下载的文件有缓存，重试速度较快。`,
      };
    }
    return base;
  }

  function resolveInstName(t) {
    if (!t) return "";
    if (t.inst) return String(t.inst);
    const k = String(t.kind || "");
    if (k === "serverpack") return ""; // 结果是转换编号，不是服务器名
    if (k === "build" || k === "mods-update" || k === "tunnel-move") {
      return String(getTaskMeta(taskId)?.inst || "");
    }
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
    const parsed = taskMeta(t);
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
    if (k === "java" || k === "tunnel-move") {
      const hasInst = !!(t.inst || getTaskMeta(taskId)?.inst);
      ctx.shell.setDockActive(hasInst ? "home" : "settings");
      return;
    }
    ctx.shell.setDockActive(sp.from === "inst" ? "home" : sp.from === "toolbox" ? "toolbox" : "");
  }

  function clearSubHelpers() {
    nameSize.disconnect();
    if (logScroll) { logScroll.destroy(); logScroll = null; }
    if (warnScroll) { warnScroll.destroy(); warnScroll = null; }
    if (pendScroll) { pendScroll.destroy(); pendScroll = null; }
    if (tabsSeg) { tabsSeg.destroy(); tabsSeg = null; }
  }

  function stopPolling() {
    if (stopPoll) { stopPoll(); stopPoll = null; }
    if (cancelSlowTimer) { cancelSlowTimer(); cancelSlowTimer = null; }
  }

  function renderGone() {
    clearSubHelpers();
    stopPolling();
    syncDock(null, true);
    builtForId = "";
    const ico = h("span", {
      class: "tk-gone-ico",
      "data-tip": tr("progress.state.expired", "找不到这条任务记录"),
      html: icon("clock"),
    });
    const el = h("div", { class: "tk-gone" },
      ico,
      h("div", { class: "tk-gone-t1", text: tr("progress.state.missing", "任务不存在") }),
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
    renderedLog = null;
    renderedCoverSig = "";
    renderedQText = "";
    renderedQTip = "";
    renderedQsSig = "";
    renderedNoteSig = "";
    renderedNoteKind = "";
    slowBarEl = null;
    slowTxtEl = null;
    lostWarnEl = null;
    lostCopyBtn = null;
    renderedTabsSig = "";
    renderedPillsSig = "";
    seenPendTab = false;
    activeView = "log";

    qSpanEl = h("span");
    qEl = h("h1", { class: "tk-q", id: "t-title" }, qSpanEl);
    qsEl = h("div", { class: "tk-qs", id: "t-sub" });

    cavaEl = h("span", { class: "tk-cava", "data-core": "unknown" });
    cnEl = h("div", { class: "tk-cn" });
    nameSize.observe(cnEl);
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

    // 中文界面的日志就是原文，复制不用接管。
    logList = h("div", { class: "tk-log-list", id: "t-log", oncopy: language && language.lang !== "zh-CN" ? copyLogSelection : null });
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

  // 从任务列表重开时，导入完成前仍显示来源包名。跳转和待决文件只用实际服务器名。
  function displayName(t, meta, parsed) {
    if (parsed.sourceName && (!t.ended || t.error)) return meta?.name || parsed.sourceName;
    return resolveInstName(t);
  }

  function paintCover(t) {
    const meta = getTaskMeta(taskId) || {};
    const parsed = taskMeta(t);
    const title = msgText(t.titleMsg, t.title);
    const name = displayName(t, meta, parsed) || meta.name || parsed.name;
    const instName = (!t.inst && name === t.title ? title : name) || title || tr("progress.state.task", "后台任务");
    const srv = (servers.value || []).find(s => s.name === (name || t.title));
    const core = (meta.core || srv?.core || parsed.core || "unknown").toLowerCase();
    const mc = meta.mc || srv?.mc || parsed.mc || "";
    const key = pxKey(core);

    const parts = [];
    if (core && core !== "unknown") parts.push(core === "vanilla" ? serverCoreLabel(core) : coreLabel(core));
    if (mc) parts.push(mc);
    if (meta.file) parts.push(meta.file);
    else if (meta.dir) parts.push(meta.dir);
    else if (t.kind === "modpack") parts.push("导入整合包");
    else if (t.kind === "server-in") parts.push("导入服务端");
    else if (t.kind === "java" && !parts.length) parts.push("Java 运行时");
    const subText = parts.join(" · ") || title || "";
    const iconUrl = meta.icon || "";
    const sig = `${key}|${iconUrl}|${instName}|${subText}`;
    if (sig === renderedCoverSig) return;
    renderedCoverSig = sig;

    covEl.dataset.core = key;
    cavaEl.dataset.core = key;
    if (iconUrl) {
      cavaEl.classList.add("is-img");
      cavaEl.replaceChildren(h("img", { src: iconUrl, alt: "" }));
    } else {
      cavaEl.classList.remove("is-img");
      cavaEl.innerHTML = pixelSvg(key, 32);
    }

    cnEl.textContent = instName;
    csEl.textContent = subText;
  }

  function hasPendingOrSkipped() {
    return pendingData.pending.length > 0 || pendingData.skipped.length > 0;
  }

  function hasPendingTab() {
    return hasPendingOrSkipped() || seenPendTab;
  }

  function shownWarnings(t) {
    const list = Array.isArray(t?.warnings) ? t.warnings : [];
    const hideMerged = hasPendingTab();
    return list.filter(w => {
      if (!w) return false;
      if (hideMerged && (w.kind === "import-pending" || w.kind === "cf-unresolved")) return false;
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
    if (tt !== renderedQText) {
      renderedQText = tt;
      qSpanEl.textContent = tt;
    }
    if (tip !== renderedQTip) {
      renderedQTip = tip;
      setTip(qSpanEl, tip || "");
    }

    // 副标题行（按签名差量更新，避免轮询重建节点或冲掉复制勾）
    if (pollLost) {
      const errMsg = msgText(pollLostErr?.errorMsg, pollLostErr?.raw || pollLostErr?.message)
        || tr("progress.state.disconnected", "无法连接 MineDeck");
      if (renderedQsSig !== "pollLost") {
        renderedQsSig = "pollLost";
        lostWarnEl = h("span", { class: "tk-warn", "data-tip": errMsg },
          h("span", { html: icon("warn") }),
          tr("progress.state.pollingFailed", "无法刷新任务进度，正在自动重试"),
        );
        lostCopyBtn = createCopyButton({
          text: () => pollLostErr?.raw || pollLostErr?.message || tr("progress.state.connection", "无法连接 MineDeck"),
          label: tr("progress.state.copyError", "复制报错信息"),
          tip: tr("progress.state.copyErrorTip", "复制报错信息"),
        });
        qsEl.replaceChildren(lostWarnEl, lostCopyBtn);
      } else if (lostWarnEl) {
        setTip(lostWarnEl, errMsg);
      }
      return;
    }
    if (!t.ended) {
      const txt = t.cancelling ? tr("progress.state.cancelling", "正在取消并清理未完成文件，请勿关闭程序") : tr("progress.state.keepOpen", "请勿关闭程序");
      const sig = `txt|${txt}`;
      if (renderedQsSig !== sig) {
        renderedQsSig = sig;
        qsEl.textContent = txt;
      }
      return;
    }
    if (t.cancelled) {
      const txt = sp.cxSub || "未留下未完成文件";
      const sig = `txt|${txt}`;
      if (renderedQsSig !== sig) {
        renderedQsSig = sig;
        qsEl.textContent = txt;
      }
      return;
    }
    if (t.error) {
      // failSub（可选）：失败以后服务器照旧能用时写在标题下面（重新安装核心「原有核心保持不变」）
      const txt = sp.failSub || "";
      if (renderedQsSig !== `txt|${txt}`) {
        renderedQsSig = `txt|${txt}`;
        qsEl.textContent = txt;
      }
      return;
    }
    if (t.kind === "transfer-out" && t.result) {
      const resStr = String(t.result);
      const showCacheNote = !isLocal && isRemoteAdmin;
      const sig = `export|${resStr}|${isLocal ? 1 : 0}|${showCacheNote ? 1 : 0}`;
      if (renderedQsSig === sig) return;
      renderedQsSig = sig;
      const openBtn = isLocal && !env.isLinux // Linux 上打不开服务器上的文件夹：不出这一颗（作者 12-16 定）
        ? h("button", {
            type: "button",
            class: "k-btn-ico",
            "aria-label": "打开所在文件夹",
            "data-tip": "打开所在文件夹",
            html: icon("folder"),
            onclick: () => ctx.run(async () => {
              try {
                await ctx.api.post("/api/openpath", { path: parentDirOf(resStr) });
              } catch (e) {
                if (!isLeft(e)) toastErr("无法打开交接包所在的文件夹", e);
              }
            }),
          })
        : null;
      qsEl.replaceChildren(
        h("span", { class: "tk-mono", text: resStr, "data-tip": resStr }),
        createCopyButton({ text: resStr, label: "复制路径", tip: "复制路径" }),
        ...(openBtn ? [openBtn] : []),
        ...(showCacheNote ? [h("span", { text: " · 远程下载缓存保留 24 小时" })] : []),
      );
      return;
    }
    if (t.kind === "world" && t.result) {
      const txt = String(t.result);
      const sig = `txt|${txt}`;
      if (renderedQsSig !== sig) {
        renderedQsSig = sig;
        qsEl.textContent = txt;
      }
      return;
    }
    if (t.kind === "adopt" && isAdoptCopy(t, getTaskMeta(taskId))) {
      const sig = "adopt-copy";
      if (renderedQsSig !== sig) {
        renderedQsSig = sig;
        const note = h("span", {
          text: "原文件夹仍保留，与接管后的服务器互不相干",
          "data-tip": "原文件夹未做任何改动。原来的开服工具若继续运行它，两边是两台互不相干的服务器：存档、配置与玩家数据各自独立，互不同步。",
        });
        qsEl.replaceChildren(note);
      }
      return;
    }
    if (sp.showDoneSub && doneSub) {
      const sig = `txt|${doneSub}`;
      if (renderedQsSig !== sig) {
        renderedQsSig = sig;
        qsEl.textContent = doneSub;
      }
      return;
    }
    if (renderedQsSig !== "txt|") {
      renderedQsSig = "txt|";
      qsEl.textContent = "";
    }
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
    while (stepsEl.children.length > list.length) {
      stepsEl.lastElementChild.remove();
    }
    for (let i = 0; i < list.length; i++) {
      const s = list[i] || {};
      const st = s.status || "pending";
      const rawName = String(s.name || "");
      const original = stepLabel(s);
      const label = msgText(s.nameMsg, original);
      const tip = original !== rawName ? msgText(s.nameMsg, rawName) : "";
      let row = stepsEl.children[i];
      if (!row) {
        row = h("div", { class: `tk-step is-${st}`, "data-step-status": st, "data-step-raw": rawName },
          h("span", { class: "tk-si", html: stepIconHtml(st) }),
          h("span", { text: label, "data-tip": tip || undefined }),
        );
        stepsEl.appendChild(row);
        continue;
      }
      if (row.dataset.stepStatus !== st) {
        row.className = `tk-step is-${st}`;
        row.dataset.stepStatus = st;
        if (row.firstElementChild) row.firstElementChild.innerHTML = stepIconHtml(st);
      }
      const lblSpan = row.lastElementChild;
      if (lblSpan) {
        if (lblSpan.textContent !== label) lblSpan.textContent = label;
        if (row.dataset.stepRaw !== rawName) row.dataset.stepRaw = rawName;
        if ((lblSpan.dataset.tip || "") !== tip) setTip(lblSpan, tip);
      }
    }
  }

  function paintProg(t) {
    if (t.label) {
      lastProgress = { progress: t.progress, label: t.label, done: Number(t.done) || 0, total: Number(t.total) || 0 };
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
      pctText = tr("progress.donePercent", "100%");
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
        key = progKeyOf(src);
        const original = t.label ? shownProgLabel(t) : "";
        // 隐藏和补充说明由快照决定。只有展示原标签时才使用它的消息。
        lbl = original && original === t.label ? msgText(t.labelMsg, original) : original;
        if (total > 0 || done > 0) {
          const amount = fmtBytes(done) || "0 B";
          bytes = total > 0 ? tr("progress.bytes", "{done} / {total}", { done: amount, total: fmtBytes(total) }) : amount;
        }
        pctText = total > 0 ? tr("progress.percent", "{pctNum}%", { pctNum: Math.floor(pctNum) }) : "";
        lit = total > 0 ? Math.floor((pctNum / 100) * CELLS + 1e-6) : 0;
        idle = !t.label || !!t.ended;
      }
    }

    progEl.classList.toggle("is-idle", idle);
    if (lblEl.textContent !== lbl) lblEl.textContent = lbl;
    if (bytesEl.textContent !== bytes) bytesEl.textContent = bytes;
    if (pctEl.textContent !== pctText) pctEl.textContent = pctText;
    const pctVal = String(Math.floor(pctNum));
    if (xpEl.getAttribute("aria-valuenow") !== pctVal) xpEl.setAttribute("aria-valuenow", pctVal);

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
    const kind = progressKind(t);
    if (activeNetRetry(t) || kind === "download") return tr("progress.slowDownload", "下载较慢或正在重试。可检查网络或代理；网络恢复后将自动继续下载，无需重新开始。");
    if (t.kind === "adopt" && (kind === "copy" || copyingServer(t))) {
      return SLOW_TIP_BY_KIND.adoptCopy;
    }
    return SLOW_TIP_BY_KIND[t.kind || ""] || tr("progress.slow", "当前步骤耗时较长，请耐心等待。");
  }

  function formatIdleText(sec) {
    if (sec < 10) return tr("progress.state.idleSeconds", "已 {seconds} 秒无新进度", { seconds: sec });
    if (sec < 60) return tr("progress.state.idleLong", "已超过 {seconds} 秒无新进度", { seconds: Math.floor(sec / 10) * 10 });
    return tr("progress.state.idleMinutes", "已超过 {minutes} 分钟无新进度", { minutes: Math.floor(sec / 60) });
  }

  function retryText(net) {
    const reason = msgText(net.whatMsg, net.what) || tr("progress.state.downloadFailed", "下载失败");
    const count = Number(net.count) || 1;
    return net.host
      ? tr("progress.state.retrying", "{host} {reason}，已重试 {count} 次", { host: net.host, reason, count })
      : tr("progress.state.retryingNoHost", "{reason}，已重试 {count} 次", { reason, count });
  }

  function paintNote(t) {
    if (!t) return;
    if (t.ended && t.error && !t.cancelled) {
      const error = msgText(t.errorMsg, String(t.error));
      const hint = msgText(t.errHintMsg, String(t.errHint || t.errorHint || ""));
      const leftover = t.kind === "tunnel-move" ? TUNNEL_CLEANUP_HINT : tr("progress.cleanup", "文件夹未能自动清理，可能仍有残留文件。请先在首页「未建完的文件夹」中查看；如未列出，再检查服务器存放位置。");
      const sig = JSON.stringify(["fail", t.error, error, hint, t.cleanupFailed && leftover]);
      if (renderedNoteSig === sig) return;
      renderedNoteSig = sig;
      renderedNoteKind = "fail";
      slowBarEl = null;
      slowTxtEl = null;
      const box = h("div", { class: "tk-fail", role: "alert" },
        h("div", { class: "tk-fr" }, h("span", { html: icon("warn") }), h("span", { text: error })),
        hint ? h("div", { class: "tk-fh", text: hint }) : null,
        t.cleanupFailed
          ? h("div", { class: "tk-flo" }, h("span", { html: icon(t.kind === "tunnel-move" ? "warn" : "folder") }), h("span", { text: leftover }))
          : null,
        createCopyButton({ text: String(t.error), label: tr("progress.state.copy", "复制报错信息"), tip: tr("progress.state.copyTip", "复制报错信息") }),
      );
      noteInner.replaceChildren(box);
      noteFold.classList.add("is-open");
      return;
    }

    const net = activeNetRetry(t);
    const sw = activeLineSwitch(t);
    // 换线路和重试同时有时，说更近的那一件（ago 小的）
    const showSw = !!sw && (!net || (Number(sw.ago) || 0) <= (Number(net.ago) || 0));
    const idleMs = Date.now() - lastActivityAt;
    const isSlow = !t.ended && !t.cancelling && !pollLost && (showSw || !!net || idleMs >= slowThresholdMs);
    if (isSlow) {
      const txt = showSw
        ? tr("progress.state.switched", "已切换至 {host}（原线路速度过慢）", { host: sw.host })
        : net
          ? retryText(net)
          : formatIdleText(Math.max(1, Math.floor(idleMs / 1000)));
      const tip = showSw ? tr("progress.switchedTip", "原线路下载速度持续过慢，已自动切换至测速更快的线路继续下载。") : slowTooltipOf(t);
      const sig = `slow|${txt}|${tip}`;
      if (renderedNoteSig === sig) return;
      renderedNoteSig = sig;
      if (renderedNoteKind === "slow" && slowBarEl && slowTxtEl) {
        if (slowTxtEl.textContent !== txt) slowTxtEl.textContent = txt;
        setTip(slowBarEl, tip);
      } else {
        renderedNoteKind = "slow";
        slowTxtEl = h("span", { class: "tk-slow-txt", text: txt });
        slowBarEl = h("div", { class: "tk-slow", role: "status", "data-tip": tip },
          h("span", { html: icon("clock") }),
          slowTxtEl,
        );
        noteInner.replaceChildren(slowBarEl);
      }
      noteFold.classList.add("is-open");
      return;
    }

    if (renderedNoteSig) {
      renderedNoteSig = "";
      renderedNoteKind = "";
      slowBarEl = null;
      slowTxtEl = null;
      noteFold.classList.remove("is-open");
    }
  }

  function paintLog(t) {
    const lines = Array.isArray(t.log) ? t.log : [];
    const cut = logCut(t, lines.length);
    const legacy = !Array.isArray(t.logMeta) && !t.steps?.some(s => s.stepId);
    const display = lines.slice();
    if (Array.isArray(t.logMeta)) {
      for (const meta of t.logMeta) {
        const i = meta?.index;
        if (Number.isInteger(i) && i >= 0 && i < lines.length && meta.msg) {
          display[i] = msgText(meta.msg, lines[i]);
        }
      }
    }

    const prev = renderedLog;
    const old = prev?.lines || [];
    const changed = !prev || prev.cut?.index !== cut?.index || prev.cut?.omittedCount !== cut?.omittedCount ||
      prev.legacy !== legacy || old.length !== lines.length || lines.some((line, i) => line !== old[i]);
    // 消息晚于原文到达时只更新译文，不把翻译算作任务本身有新进展。
    if (!changed && display.every((text, i) => text === prev.display[i])) return false;

    const atBottom = logList.scrollTop + logList.clientHeight >= logList.scrollHeight - 8;
    // 首次截断时，第一条被淘汰的记录所在节点改为省略提示。后续只移除新增的
    // 淘汰行，保留还在阅读的节点和选区。index 是本次快照下标，不是累计行号。
    let slide = 0;
    const evicted = [];
    if (cut && old.length > cut.index && (!prev.cut || prev.cut.index === cut.index)) {
      const skipped = cut.omittedCount - (prev.cut?.omittedCount ?? 1);
      slide = Math.min(Math.max(0, skipped), old.length - cut.index - 1);
      // 改为省略提示的那一条节点留着，记录已经没了，同样不能作阅读位置的基准。
      for (let i = prev.cut ? 1 : 0; i <= slide; i++) evicted.push(logList.children[cut.index + i]);
    }
    const restore = atBottom ? null : rememberLogPosition(logList, evicted);
    for (const row of evicted.slice(evicted.length - slide)) row.remove();

    const frag = document.createDocumentFragment();
    for (let i = 0; i < lines.length; i++) {
      const j = slide && i > cut.index ? i + slide : i;
      if (j < old.length && lines[i] === old[j] && display[i] === prev.display[j] && prev.legacy === legacy &&
          (cut?.index === i) === (prev.cut?.index === j)) continue;
      const cls = logLineClass(lines[i], i, cut, legacy);
      const row = j < old.length ? logList.children[i] : h("div");
      if (row.className !== cls) row.className = cls;
      setLogText(row, String(lines[i]), String(display[i]));
      if (j >= old.length) frag.appendChild(row);
    }
    while (logList.childElementCount > lines.length) logList.lastElementChild.remove();
    logList.appendChild(frag);
    renderedLog = { lines, display, cut, legacy };
    if (atBottom) logList.scrollTop = logList.scrollHeight;
    else restore?.();
    if (logScroll) logScroll.paint();
    return changed;
  }

  // ---- 完成后分段（没装上的文件 / 提示 / 日志） ----
  function stripTrailingCnParen(str) {
    const s = String(str || "").trim();
    if (!s.endsWith("）")) return s;
    let depth = 0;
    for (let i = s.length - 1; i >= 0; i--) {
      const ch = s[i];
      if (ch === "）") depth++;
      else if (ch === "（") {
        depth--;
        if (depth === 0) return s.slice(0, i).trim();
      }
    }
    return s.replace(/（[^）]*）$/, "").trim();
  }

  function collectCfWarningUrls(t) {
    const out = new Map();
    const bases = [];
    const list = Array.isArray(t?.warnings) ? t.warnings : [];
    for (const w of list) {
      if (!w || w.kind !== "cf-unresolved" || !Array.isArray(w.items)) continue;
      for (const it of w.items) {
        if (!it || typeof it !== "object" || !isSafeHttpsUrl(it.url)) continue;
        const url = it.url.trim();
        const raw = String(it.path || it.name || "").trim();
        if (!raw) continue;
        const rawNorm = raw.replace(/\\/g, "/").toLowerCase();
        const cleanNorm = stripTrailingCnParen(raw).replace(/\\/g, "/").toLowerCase();
        if (rawNorm) out.set(rawNorm, url);
        if (cleanNorm) {
          out.set(cleanNorm, url);
          const base = cleanNorm.split("/").pop();
          if (base) bases.push([base, url]);
        }
      }
    }
    for (const [base, url] of bases) {
      if (!out.has(base)) out.set(base, url);
    }
    return out;
  }

  function normalizePendingItem(raw, cfUrls = null) {
    const id = String(raw.id || raw.path || "");
    const path = String(raw.path || raw.p || id);
    const reason = String(raw.reason || "");
    const urls = Array.isArray(raw.urls)
      ? raw.urls.filter(isSafeHttpsUrl).map(u => u.trim())
      : (isSafeHttpsUrl(raw.url) ? [raw.url.trim()] : []);
    if (!urls.length && reason === "cf" && cfUrls && cfUrls.size) {
      const normPath = path.trim().replace(/\\/g, "/").toLowerCase();
      const base = normPath.split("/").pop();
      const matched = cfUrls.get(normPath) || (base ? cfUrls.get(base) : "");
      if (matched) urls.push(matched);
    }
    const sha1 = String(raw.sha1 || "").trim();
    const host = String(raw.host || (() => {
      if (!urls[0]) return "";
      try { return new URL(urls[0]).host; } catch { return ""; }
    })());
    const allowTrustByData = urls.length > 0 && (reason ? (reason === "host" && !!sha1) : (!!host || !!raw.allowTrust) && !!sha1);
    let opts;
    if (Array.isArray(raw.options) && raw.options.length) {
      opts = raw.options.filter(o => o !== "trust" || (urls.length > 0 && !!sha1));
    } else {
      opts = ["skip", "local", ...(allowTrustByData ? ["trust"] : [])];
    }
    return {
      id,
      path,
      reason,
      why: PENDING_REASON_LABELS[reason] || String(raw.why || reason || "无法自动下载"),
      note: String(raw.note || raw.detail || ""),
      host,
      sha1,
      urls,
      url: urls[0] || "",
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

  function shouldFetchPending(t) {
    if (!t || !t.ended || t.error || t.cancelled) return false;
    if (!resolveInstName(t)) return false;
    return t.kind === "modpack" ||
      (Array.isArray(t.pending) && t.pending.length > 0) ||
      (Array.isArray(t.warnings) && t.warnings.some(w => w.kind === "import-pending" || w.kind === "cf-unresolved"));
  }

  function pendingFetchKey(t) {
    const inst = resolveInstName(t);
    return inst ? `${taskId}|${inst}` : "";
  }

  async function maybeFetchPending(t) {
    const seq = taskSeq;
    if (!shouldFetchPending(t)) return;
    const inst = resolveInstName(t);
    const key = pendingFetchKey(t);
    if (!inst || !key || pendingLoadedFor === key) return;
    pendingLoadedFor = key;
    const cfUrls = collectCfWarningUrls(t);
    try {
      const res = await ctx.api.get(`/api/instances/${encodeURIComponent(inst)}/import-pending`);
      if (seq !== taskSeq) return;
      pendingData = {
        pending: Array.isArray(res?.pending) ? res.pending.map(x => normalizePendingItem(x, cfUrls)) : [],
        skipped: Array.isArray(res?.skipped) ? res.skipped.map(x => normalizePendingItem(x, cfUrls)) : [],
      };
    } catch (e) {
      if (isLeft(e)) throw e;
      if (seq !== taskSeq) return;
      // 后端若无待决端点数据则退回任务快照里的 pending
      pendingData = {
        pending: Array.isArray(t.pending) ? t.pending.map(x => normalizePendingItem(x, cfUrls)) : [],
        skipped: [],
      };
    }
    pendingSettledFor = key;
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
          text: tr("progress.state.network", "前往联机"),
          onclick: () => go(`/inst/${encodeURIComponent(inst)}/net`),
        }));
      } else if (w.kind === "java-req" && inst) {
        acts.push(h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: tr("detail.changeJava", "更换 Java"),
          onclick: () => go(`/inst/${encodeURIComponent(inst)}/settings/jvm`),
        }));
      } else if (w.kind === "download-failed" && task?.canRetry) {
        acts.push(h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: tr("progress.state.retry", "重试"),
          onclick: () => doRetry(),
        }));
      }

      listEl.appendChild(h("div", { class: "tk-wb", "data-warn-kind": w.kind || "" },
        h("div", { class: "tk-wt", "data-tip": msgText(w.noteMsg, w.note) || undefined },
          h("span", { html: icon("warn") }),
          h("span", { text: msgText(w.titleMsg, w.title) || tr("progress.state.warning", "提示") }),
        ),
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
                      onclick: e => openLink(e, url),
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

    const pbar = canManage
      ? h("div", { class: "tk-pbar" },
          anyTrust
            ? h("button", {
                type: "button",
                class: "k-btn k-btn-sm",
                text: "全选可下载项",
                onclick: () => {
                  let n = 0;
                  for (const x of pendingData.pending) {
                    const st = stateOfPending(x.id);
                    if (!st.act && x.options.includes("trust") && !!x.sha1 && x.urls?.length) {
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
          inst && isLocal && !env.isLinux // Linux 上打不开服务器上的文件夹：不出这一颗
            ? h("button", {
                type: "button",
                class: "k-btn-ico",
                "aria-label": "打开服务器文件夹",
                "data-tip": "打开服务器文件夹",
                html: icon("folder"),
                onclick: () => ctx.run(async () => {
                  try {
                    await ctx.api.post(`/api/instances/${encodeURIComponent(inst)}/opendir`);
                  } catch (e) {
                    if (!isLeft(e)) toastErr("无法打开服务器文件夹", e);
                  }
                }),
              })
            : null,
        )
      : h("div", { class: "tk-pro", role: "note" },
          h("span", { html: icon("info") }),
          h("span", { text: "远程管理仅可查看清单；处理文件请在运行 MineDeck 的本机操作" }),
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
      const extUrl = item.urls?.[0] || "";
      const headRow = h("div", { class: "tk-pr1" },
        h("span", { class: "tk-pp", text: item.path, "data-tip": item.path }),
        skipped ? h("span", { class: "tk-ptag", text: "已跳过" }) : null,
        extUrl
          ? h("button", {
              type: "button",
              class: "k-btn-ico",
              "aria-label": "在浏览器中打开下载地址",
              "data-tip": "在浏览器中打开下载地址",
              html: icon("share"),
              onclick: () => openURL(extUrl),
            })
          : null,
      );
      const whyRow = h("div", { class: "tk-pwhy", "data-tip": item.note || undefined },
        item.why,
        item.host ? h("span", { class: "tk-host", text: ` · ${item.host}` }) : null,
      );

      if (!canManage) {
        return h("div", { class: "tk-pnd" + (skipped ? " is-skipped" : ""), "data-pid": item.id },
          headRow,
          whyRow,
        );
      }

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

      const rowOpts = item.options.filter(o => o !== "local" || isLocal);
      const seg = createSeg({
        options: rowOpts.map(o => ({ value: o, label: ACT_LABELS[o] || o })),
        value: rowOpts.includes(st.act) ? st.act : "",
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
        headRow,
        whyRow,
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

    const foot = h("div", { class: "tk-pfoot", hidden: !canManage || (!pendingData.pending.length && !skippedOpen) },
      pmsgEl,
      h("span", { class: "k-sp" }),
      applyBtn,
    );

    const wrap = h("div", { class: "tk-log-wrap" }, listEl);
    view.replaceChildren(h("div", { class: "tk-pv" }, pbar, wrap, foot));
    pendScroll = attachVScroll(wrap);
  }

  function applyPendingCommitResult(allResolved, lastRes, cfUrls) {
    for (const r of allResolved) {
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
    if (Array.isArray(lastRes?.pending)) {
      pendingData.pending = lastRes.pending.map(x => normalizePendingItem(x, cfUrls));
      if (task) task.pending = lastRes.pending;
    }
    if (Array.isArray(lastRes?.skipped)) {
      pendingData.skipped = lastRes.skipped.map(x => normalizePendingItem(x, cfUrls));
    }
  }

  async function applyPendingActions(view, showPMsg) {
    if (applyingPending || !canManage) return;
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
      if (st.act === "trust") {
        if (!st.ack) {
          const ck = row?.querySelector(".tk-ck");
          if (ck) { ck.classList.add("is-bad"); shake(ck); }
          showPMsg("请先确认信任该站点的下载");
          return;
        }
        if (!x.urls?.[0] || !x.sha1) {
          showPMsg(x.sha1 ? "该文件没有可用的候选下载地址" : "该文件缺少校验值，不能自动下载");
          return;
        }
      }
      items.push({
        id: x.id,
        act: st.act,
        ...(st.act === "local" ? { path: st.path.trim() } : {}),
        ...(st.act === "trust" ? { url: x.urls[0], ack: true } : {}),
      });
    }
    if (!items.length) {
      showPMsg("请至少为一个文件选择处理方式");
      return;
    }
    applyingPending = true;
    renderPendingView();
    const seq = taskSeq;
    const cfUrls = collectCfWarningUrls(task);
    let lastRes = null;
    const allResolved = [];
    try {
      for (let i = 0; i < items.length; i += PENDING_BATCH_LIMIT) {
        const chunk = items.slice(i, i + PENDING_BATCH_LIMIT);
        const res = await ctx.api.post(`/api/instances/${encodeURIComponent(inst)}/import-pending`, { items: chunk });
        if (seq !== taskSeq) return;
        if (res) lastRes = res;
        if (Array.isArray(res?.resolved)) allResolved.push(...res.resolved);
      }
      applyPendingCommitResult(allResolved, lastRes, cfUrls);
    } catch (e) {
      if (isLeft(e)) return;
      if (seq !== taskSeq) return;
      if (allResolved.length || lastRes) {
        applyPendingCommitResult(allResolved, lastRes, cfUrls);
        if (!Array.isArray(lastRes?.pending) || !Array.isArray(lastRes?.skipped)) {
          try {
            const fresh = await ctx.api.get(`/api/instances/${encodeURIComponent(inst)}/import-pending`);
            if (seq !== taskSeq) return;
            if (Array.isArray(fresh?.pending)) {
              pendingData.pending = fresh.pending.map(x => normalizePendingItem(x, cfUrls));
              if (task) task.pending = fresh.pending;
            }
            if (Array.isArray(fresh?.skipped)) {
              pendingData.skipped = fresh.skipped.map(x => normalizePendingItem(x, cfUrls));
            }
          } catch (re) {
            if (isLeft(re)) return;
          }
        }
      }
      toastErr("应用待决处理失败", e);
    } finally {
      if (seq !== taskSeq) return;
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
    if (shouldFetchPending(t) && pendingSettledFor !== pendingFetchKey(t)) {
      return;
    }
    const hadSeenPend = seenPendTab;
    const opts = [];
    if (hasPendingTab()) {
      seenPendTab = true;
      const n = pendingData.pending.length;
      opts.push({ value: "pend", label: n ? `没装上的文件 ${n}` : "没装上的文件", tip: PEND_TIP });
    }
    const warns = shownWarnings(t);
    if (warns.length) {
      opts.push({ value: "warn", label: tr("progress.state.warnings", "提示 {count}", { count: warns.length }) });
    }
    if (opts.length) {
      opts.push({ value: "log", label: tr("progress.state.logs", "日志") });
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
    const pendJustArrived = !hadSeenPend && opts[0].value === "pend";
    renderedTabsSig = sig;
    if (firstAppear || pendJustArrived || !opts.some(o => o.value === activeView)) {
      activeView = opts[0].value;
    }
    if (tabsSeg) { tabsSeg.destroy(); tabsSeg = null; }
    tabsSeg = createSeg({
      options: opts,
      value: activeView,
      size: "pill",
      label: tr("progress.state.details", "查看任务详情"),
      onChange: v => switchView(v),
    });
    tabsInner.replaceChildren(h("div", { class: "tk-tabs-row" }, tabsSeg.el));
    tabsFold.classList.add("is-open");
    switchView(activeView);
  }

  // ---- 动作：取消 / 重试 / 返回修改 / B3-20 自动接续待装清单 ----
  async function doCancel() {
    if (!task || task.ended || task.cancelling || !task.canCancel) return;
    const seq = taskSeq;
    const curId = taskId;
    const sp = specOf(task);
    const name = displayName(task, getTaskMeta(taskId), taskMeta(task)) || tr("progress.state.fallback", "此任务");
    const choice = await ctx.wait(confirm({
      danger: true,
      icon: "stop",
      title: sp.askTitle ? sp.askTitle(name) : `取消「${name}」？`,
      body: sp.askBody || "将中止当前后台任务并清理未完成文件。",
      cancelText: sp.askKeep || "继续",
      okText: sp.cxBtn || "取消任务",
    }));
    if (choice !== "ok" || seq !== taskSeq) return;
    try {
      if (task?.kind === "world") {
        await ctx.api.post("/api/world/cancel", { taskId: curId });
      } else {
        await ctx.api.post(`/api/tasks/${encodeURIComponent(curId)}/cancel`);
      }
      if (seq !== taskSeq) return;
      if (task && !task.ended) {
        task.cancelling = true;
        paintHead(task);
        paintPills(task);
      }
      await pollOnce();
    } catch (e) {
      if (isLeft(e) || seq !== taskSeq) return;
      toastErr(tr("progress.state.cancelFailed", "取消任务失败"), e);
    }
  }

  async function doRetry() {
    if (retrying || !task || !task.canRetry) return;
    const seq = taskSeq;
    const curId = taskId;
    retrying = true;
    try {
      const res = await ctx.api.post(`/api/tasks/${encodeURIComponent(curId)}/retry`);
      if (seq !== taskSeq) return;
      const nextId = res && res.taskId;
      if (!nextId) throw Object.assign(new Error(tr("progress.state.noId", "未返回新任务编号")), { safeSummary: true });
      carryHandoff(curId, nextId);
      go(`/task/${encodeURIComponent(nextId)}`, { replace: true });
    } catch (e) {
      if (isLeft(e) || seq !== taskSeq) return;
      toastErr(tr("progress.state.retryFailed", "重试任务失败"), e);
    } finally {
      if (seq === taskSeq) retrying = false;
    }
  }

  function doBackEdit() {
    const dest = activateFormDraft(taskId);
    if (dest) go(dest);
  }

  async function runModCartHandoff(t) {
    if (modCartChaining || !t || !t.ended || t.error || t.cancelled || !t.result) return false;
    const seq = taskSeq;
    const curId = taskId;
    const mc = peekModCartHandoff(curId);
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
      if (seq !== taskSeq) return true;
      if (res && res.taskId) {
        consumeModCartHandoff(curId);
        const oldMeta = getTaskMeta(curId) || {};
        saveTaskMeta(res.taskId, { name: inst, inst, core: oldMeta.core, mc: oldMeta.mc });
        go(`/task/${encodeURIComponent(res.taskId)}`, { replace: true });
        return true;
      }
    } catch (e) {
      if (isLeft(e) || seq !== taskSeq) return true;
      if (e?.status === 400 || e?.status === 409) {
        consumeModCartHandoff(curId);
        if (task) paintPills(task);
      }
      toastErr("自动安装待装清单失败", e);
    } finally {
      if (seq === taskSeq) modCartChaining = false;
    }
    return false;
  }

  async function maybeChainModCart(t) {
    if (modCartChaining || !t || !t.ended || t.error || t.cancelled || !t.result) return false;
    const mc = peekModCartHandoff(taskId);
    if (!mc) return false;
    const hasAlerts = shownWarnings(t).length > 0 || (Array.isArray(t.pending) && t.pending.length > 0);
    if (hasAlerts) {
      paintPills(t);
      return false;
    }
    return runModCartHandoff(t);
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
          label: tr("progress.state.editCancelled", "返回修改"),
          back: true,
          tip: tr("progress.state.editCancelledTip", "已填写的配置会保留，点击「返回修改」可返回表单继续调整。"),
          onClick: doBackEdit,
        };
      }
      // 换地图、重新安装核心都是从详情页发起、没有表单草稿的，取消以后右边给「返回服务器」（重装核心这条 12-06 作者定的）
      if ((t.kind === "world" || t.kind === "core") && inst) {
        rightSpec = { id: "t-go", label: "返回服务器", pri: true, onClick: () => go(sp.dest(inst)) };
      }
    } else if (t.error) {
      if (hasDraft) {
        leftSpec = {
          id: "t-back-edit",
          label: tr("progress.state.editFailed", "返回修改"),
          back: true,
          tip: tr("progress.state.editFailedTip", "已填写的配置会保留，点击「返回修改」可返回表单继续调整。"),
          onClick: doBackEdit,
        };
      }
      // 换地图、开启远程语音失败：没有「重试」（后端不留重提的请求），回服务器那边再开（语音从未完成的那一步接着做）
      if ((t.kind === "world" || t.kind === "voice") && inst) {
        rightSpec = { id: "t-go", label: "返回服务器", pri: true, tip: sp.failHint, onClick: () => go(sp.dest(inst)) };
      } else if (t.canRetry) {
        rightSpec = {
          id: "t-retry",
          label: tr("progress.state.retry", "重试"),
          ic: "refresh",
          pri: true,
          tip: t.cleanupFailed ? "" : sp.failHint,
          onClick: doRetry,
        };
      }
    } else if (peekModCartHandoff(taskId)) {
      const mc = peekModCartHandoff(taskId);
      const targetInst = inst || mc?.inst || "";
      leftSpec = {
        id: "t-go",
        label: "进入控制台",
        tip: "先进入服务器控制台，待装清单可在服务器的插件或模组页继续安装",
        onClick: () => {
          consumeModCartHandoff(taskId);
          servers.refresh().catch(() => {});
          go(sp.dest(targetInst));
        },
      };
      rightSpec = {
        id: "t-chain-cart",
        label: "继续安装待装清单",
        ic: "chevronRight",
        pri: true,
        onClick: () => runModCartHandoff(t),
      };
    } else {
      if (t.kind === "transfer-out" && t.ended && !t.error && !t.cancelled && t.result && !isLocal && isRemoteAdmin) {
        leftSpec = {
          id: "t-dl-transfer",
          label: "下载交接包",
          ic: "download",
          tip: "将已导出的 .mdpack 交接包下载到当前设备",
          onClick: () => {
            const url = streamURL(`/api/transfer/download/${encodeURIComponent(taskId)}`);
            const a = document.createElement("a");
            a.href = url;
            a.download = "";
            a.hidden = true;
            document.body.appendChild(a);
            a.click();
            a.remove();
          },
        };
      }
      const goLabel = (t.kind === "java" || t.kind === "tunnel-move") && !inst ? "完成" : sp.go;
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
      leftSpec ? [leftSpec.id, leftSpec.label, !!leftSpec.pri] : null,
      rightSpec ? [rightSpec.id, rightSpec.label, !!rightSpec.pri] : null,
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
      ended: !!t.ended,
    });
    if (progressSig !== lastSig) {
      lastSig = progressSig;
      lastActivityAt = Date.now();
    }

    task = t;
    pollLost = false;
    pollLostErr = null;
    syncDock(t, false);

    if (builtForId !== taskId) buildSkeleton(t);
    else paintCover(t);

    paintHead(t);
    paintSteps(t);
    paintProg(t);
    if (paintLog(t)) lastActivityAt = Date.now();
    paintNote(t);
    paintTabs(t);
    paintPills(t);

    if (t.ended) {
      stopPolling();
      servers.refresh().catch(() => {});
      const seq = taskSeq;
      ctx.run(async () => {
        const chained = await maybeChainModCart(t);
        if (seq !== taskSeq) return;
        if (!chained) await maybeFetchPending(t);
      });
    }
  }

  async function pollOnce() {
    const seq = taskSeq;
    if (!taskId) {
      renderGone();
      return;
    }
    try {
      const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(taskId)}`);
      if (seq !== taskSeq) return;
      applySnapshot(snap);
    } catch (e) {
      if (isLeft(e)) throw e;
      if (seq !== taskSeq) return;
      if (e.status === 404) {
        renderGone();
        return;
      }
      if (!task) {
        stopPolling();
        const errNode = errorState(tr("progress.state.readFailed", "无法读取任务进度"), e, { onRetry: () => startTask(taskId) });
        if (errNode) ctx.el.replaceChildren(h("div", { class: "tk-gone" }, errNode));
        return;
      }
      pollLost = true;
      pollLostErr = e.raw || e.message ? e : new Error(tr("progress.state.offline", "无法连接 MineDeck"));
      paintHead(task);
      paintNote(task);
      paintPills(task);
    }
  }

  function startTask(nextId) {
    stopPolling();
    taskSeq++;
    const seq = taskSeq;
    taskId = String(nextId || "").trim();
    slowThresholdMs = getSlowThresholdMs();
    task = null;
    lastProgress = null;
    pollLost = false;
    pollLostErr = null;
    lastSig = "";
    lastActivityAt = Date.now();
    pendingLoadedFor = "";
    pendingSettledFor = "";
    pendingData = { pending: [], skipped: [] };
    pendingState.clear();
    skippedOpen = false;
    applyingPending = false;
    retrying = false;
    modCartChaining = false;
    seenPendTab = false;
    activeView = "log";
    builtForId = "";
    if (!taskId) {
      renderGone();
      return;
    }
    if (!pillsRoot?.isConnected) {
      ctx.el.replaceChildren(h("div", { class: "tk-page" }, h("h1", { class: "tk-q" }), h("section", { class: "tk-panel" }, skeletonRows({ count: 6 }))));
    }
    stopPoll = ctx.poll(() => pollOnce(), POLL_MS);
    const armSlowTick = () => {
      cancelSlowTimer = ctx.timer(() => {
        cancelSlowTimer = null;
        if (seq !== taskSeq || !task || task.ended) return;
        if (!pollLost) paintNote(task);
        armSlowTick();
      }, 1000);
    };
    armSlowTick();
  }

  startTask(taskId);

  return {
    update(params) {
      const nextId = String(params?.id || "").trim();
      if (nextId !== taskId) startTask(nextId);
    },
    unmount() {
      taskSeq++;
      stopPolling();
      clearSubHelpers();
    },
  };
}
