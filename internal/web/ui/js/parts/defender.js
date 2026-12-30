// 「Windows 安全中心排除项」几页共用的（作者 12-05 定；草图 design-system/redesign/settings-storage.js、detail-net.js、welcome.js）：
//   · 设置 → 存储位置那一行：加入 / 撤销，等系统确认时转圈，结果写在那一行里，下一次点之前一直在；
//   · 联机页隧道报错里的「加入排除项…」：跳到那一行，那一行闪两下（不在联机页当场提权）；
//   · 首次引导的排除项那一页（作者 12-06 要的）：同意协议以后出一次（needsAsk），开着哪组加哪组（start 带组），没加成的说法同设置那一行（resultView）。
// 等系统确认的这段时间换了页、再回来，照旧是「等待系统确认…」；结果回来时不在那一页也记着，回来看得到。
// 只有窗口版有（core/host.js 的 hasDefender）；宿主那边在 cmd/minedeck/defender_windows.go。

import { interpolate } from "../core/dom.js";
import { appInfo } from "../core/data.js";
import * as host from "../core/host.js";

/** 有没有排除项这一行（窗口版、宿主给了那两个函数）。 */
export const available = host.hasDefender;

// pending：正在等的动作（add / remove，空串 = 没在等）；result：上一次没做成的结果（做成了不留）；
// local：做成了、或者系统里改成了但配置没记下来时，照结果在本地摆的记录（{ paths, at }，撤销了是 { none: true }；
//        加入的结果里 paths 是宿主合起来以后的那一组），做成了的等 /api/app 取回来就不用了，没记下来的（unsaved）这次运行里一直照它显示（同宿主那边的说法）；
// flash：联机页点了入口，存储位置那一行下次画出来时闪两下
const st = { pending: "", result: null, local: null, flash: false };
const subs = new Set();
const emit = () => {
  for (const fn of [...subs]) {
    try { fn(); } catch (e) { reportError(e); }
  }
};

if (available) {
  host.onDefenderDone(r => {
    const changed = r.kind === "ok" || r.kind === "unsaved";
    st.pending = "";
    st.result = r.kind === "ok" ? null : r;
    if (changed) st.local = r.action === "add" ? { paths: Array.isArray(r.paths) ? r.paths : [], at: new Date().toISOString() } : { none: true };
    emit();
    if (r.kind === "ok") {
      appInfo.refresh().then(() => { st.local = null; emit(); }, () => {});
    }
  });
}

// 配置里那一条能不能用：一条路径都没有的（手改坏了）当没加过
const usable = r => !!r && Array.isArray(r.paths) && r.paths.some(p => String(p || "").trim());

/** 配置里记着的（或者本地照结果摆的）那一条：{ paths, at }；没加过（或者手改坏了一条路径都没有）是 null。 */
export function record() {
  if (st.local) return st.local.none ? null : st.local;
  const r = appInfo.value && appInfo.value.config && appInfo.value.config.defenderExclusion;
  return usable(r) ? r : null;
}

/**
 * 首次引导里排除项那一页出不出（启动时、引导页存好配置以后都问它，草图 welcome.html 开头 12-06 那段「程序那边要做的」第一条）：
 * 窗口版能加排除项、配置里记着那一页还没走（defenderAsk 是 pending）、还没加过排除项（没有 defenderExclusion），三条都满足才出。
 * 升级上来的老用户配置里没有 defenderAsk，当走过（作者 12-06 定）。
 */
export function needsAsk(info) {
  const cfg = info && info.config;
  return available && !!cfg && info.local !== false && cfg.defenderAsk === "pending" && !usable(cfg.defenderExclusion);
}

/** 正在等的动作（add / remove），没在等是空串。 */
export const pending = () => st.pending;

/** 上一次没做成的结果（{ action, kind, paths, msg, detail }），没有是 null。 */
export const result = () => st.result;

/** 状态变了（开始等、结果回来、记录取回来）时调 fn；返回退订的函数。 */
export function subscribe(fn) {
  subs.add(fn);
  return () => { subs.delete(fn); };
}

/** 要加的那几处（宿主给：frpc 的两个文件夹在前，程序本身是最后一个，正在跑的 exe）。 */
export const targets = () => host.defenderTargets();

/**
 * 加入（"add"）或撤销（"remove"）：交给宿主，马上进「等待系统确认」，结果回来时经 subscribe 通知。
 * 加入时 groups 是要加的那几组（"exe"、"frpc"；空 = 全部，记着的是其中一部分时宿主在上面补）。
 * 宿主说上一次还没做完（busy，等确认时刷新了页面又点一次）就接着等上一次的结果。动作不对时抛错（页面弹报错提示）。
 */
export async function start(action, groups = []) {
  if (!available || st.pending) return;
  st.result = null;
  st.pending = action;
  emit();
  try {
    await host.defenderStart(action, groups);
  } catch (e) {
    st.pending = "";
    emit();
    throw e;
  }
}

/** 联机页点了「加入排除项…」：存储位置那一行下次画出来时闪两下。 */
export function requestFlash() { st.flash = true; }

/** 存储位置那一行画出来时问一次：要闪就闪，问过就清。 */
export function takeFlash() {
  const f = st.flash;
  st.flash = false;
  return f;
}

// ---- 结果的说法（照草图 settings-storage.js 的 RESULT；Go 那边给的一句 msg 和原文 detail 接进悬停）。设置那一行和引导页那一页共用 ----

// 设置页仍显示原文。仅在引导页显式传入取词函数，避免先前载入的词包改变设置页。
const sourceText = (_, source, args) => interpolate(source, args).join("");

function instructions(add, msg, tr) {
  if (!add) return `${msg}。\n可在 Windows 安全中心手动删除：病毒和威胁防护 → 管理设置 → 排除项`;
  const manual = tr("welcome.exclusion.manual", "可在 Windows 安全中心手动添加：病毒和威胁防护 → 管理设置 → 排除项");
  return tr("welcome.exclusion.instructions", "{msg}。\n{manual}", { msg, manual });
}

/** 没做成的几种：框里那句（短）、要不要标黄、悬停（Go 给的那句，后面接手动做的路径和原文）。未通过管理员确认时不推断原因，不标黄。 */
export function resultView(r, tr = sourceText) {
  const add = r.action !== "remove", msg = String(r.msg || ""), detail = String(r.detail || "");
  const withDetail = s => [s, detail].filter(Boolean).join("\n\n");
  switch (r.kind) {
    case "cancelled":
      return { warn: false, line: add ? tr("welcome.exclusion.dismissed", "未加入：未通过管理员确认") : tr("welcome.exclusion.removeDismissed", "未撤销：未通过管理员确认"), tip: "" };
    case "blocked":
      return { warn: true, line: add ? tr("welcome.exclusion.policy", "加入失败：组策略禁止运行 PowerShell") : "撤销失败：组策略禁止运行 PowerShell", tip: withDetail(instructions(add, msg, tr)) };
    case "unavailable":
      return { warn: true, line: add ? tr("welcome.exclusion.unavailable", "加入失败：Windows 安全中心未在进行实时防护") : "撤销失败：Windows 安全中心未运行",
        tip: withDetail(add ? tr("welcome.exclusion.otherAv", "{msg}。使用其他杀毒软件时，可在该软件中将上述位置设为信任。", { msg }) : `${msg}。`) };
    case "unapplied":
      return { warn: true, line: add ? tr("welcome.exclusion.ineffective", "加入失败：未生效，可能受单位策略管理") : "撤销失败：仍在排除项中，可能受单位策略管理",
        tip: withDetail(instructions(add, msg, tr)) };
    case "unsaved":
      return { warn: true, line: add ? tr("welcome.exclusion.savedLocal", "已加入，但 MineDeck 未能记录") : "已撤销，但 MineDeck 未能记录", tip: detail || msg };
    default: // failed、refused：框里只写结论
      return { warn: true, line: add ? tr("welcome.exclusion.unknown", "加入失败") : "撤销失败", tip: withDetail(msg) };
  }
}

const P2 = n => String(n).padStart(2, "0");
/** 记录里的时间（ISO）写成「年-月-日 时:分」，读不懂是空串。 */
export function fmtAt(iso) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : `${d.getFullYear()}-${P2(d.getMonth() + 1)}-${P2(d.getDate())} ${P2(d.getHours())}:${P2(d.getMinutes())}`;
}
