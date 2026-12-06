// 「Windows 安全中心排除项」两页共用的（作者 12-05 定；草图 design-system/redesign/settings-storage.js、detail-net.js）：
//   · 设置 → 存储位置那一行：加入 / 撤销，等系统确认时转圈，结果写在那一行里，下一次点之前一直在；
//   · 联机页隧道报错里的「加入排除项…」：跳到那一行，那一行闪两下（不在联机页当场提权）。
// 等系统确认的这段时间换了页、再回来，照旧是「等待系统确认…」；结果回来时不在那一页也记着，回来看得到。
// 只有窗口版有（core/host.js 的 hasDefender）；宿主那边在 cmd/minedeck/defender_windows.go。

import { appInfo } from "../core/data.js";
import * as host from "../core/host.js";

/** 有没有排除项这一行（窗口版、宿主给了那两个函数）。 */
export const available = host.hasDefender;

// pending：正在等的动作（add / remove，空串 = 没在等）；result：上一次没做成的结果（做成了不留）；
// local：做成了、或者系统里改成了但配置没记下来时，照结果在本地摆的记录（{ paths, at }，撤销了是 { none: true }），
//        做成了的等 /api/app 取回来就不用了，没记下来的（unsaved）这次运行里一直照它显示（同宿主那边的说法）；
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

/** 配置里记着的（或者本地照结果摆的）那一条：{ paths, at }；没加过（或者手改坏了一条路径都没有）是 null。 */
export function record() {
  if (st.local) return st.local.none ? null : st.local;
  const r = appInfo.value && appInfo.value.config && appInfo.value.config.defenderExclusion;
  return r && Array.isArray(r.paths) && r.paths.some(p => String(p || "").trim()) ? r : null;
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

/** 要加的那几处（宿主给，程序本身是正在跑的 exe）。 */
export const targets = () => host.defenderTargets();

/**
 * 加入（"add"）或撤销（"remove"）：交给宿主，马上进「等待系统确认」，结果回来时经 subscribe 通知。
 * 宿主说上一次还没做完（busy，等确认时刷新了页面又点一次）就接着等上一次的结果。动作不对时抛错（页面弹报错提示）。
 */
export async function start(action) {
  if (!available || st.pending) return;
  st.result = null;
  st.pending = action;
  emit();
  try {
    await host.defenderStart(action);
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
