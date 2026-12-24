// 阶段 3 跨页交接存储：
// 1. 失败或取消任务时「返回修改」恢复表单草稿（一次性消费，重试时自动顺延到新 taskId）；
// 2. B3-20 向导建服完成自动衔接待装清单安装（POST /api/instances/{name}/modcart/install）；
// 3. 任务封面元信息（名称、核心、版本、来源路径/文件名、接管放置方式）。

const KEY = "md_s3_handoff";

const mem = {
  drafts: Object.create(null),   // taskId -> { route, flow, state, ts }
  pending: null,                 // { route, flow, state }（点「返回修改」后的一次性恢复槽）
  modcart: Object.create(null),  // taskId -> { inst, expect, expectLocal }
  meta: Object.create(null),     // taskId -> { name, core, mc, dir, file, place, from }
};

function readStore() {
  try {
    const raw = sessionStorage.getItem(KEY);
    if (!raw) return;
    const d = JSON.parse(raw);
    if (d && typeof d === "object") {
      if (d.drafts && typeof d.drafts === "object") Object.assign(mem.drafts, d.drafts);
      if (d.pending && typeof d.pending === "object" && !mem.pending) mem.pending = d.pending;
      if (d.modcart && typeof d.modcart === "object") Object.assign(mem.modcart, d.modcart);
      if (d.meta && typeof d.meta === "object") Object.assign(mem.meta, d.meta);
    }
  } catch { /* 隐私模式等不可写 sessionStorage 时退回内存 */ }
}

function flushStore() {
  try {
    sessionStorage.setItem(KEY, JSON.stringify({
      drafts: mem.drafts,
      pending: mem.pending,
      modcart: mem.modcart,
      meta: mem.meta,
    }));
  } catch { /* 忽略存储配额错误 */ }
}

readStore();

/** 记录发起某个后台任务时的表单草稿，供失败/取消后「返回修改」恢复。 */
export function saveFormDraft(taskId, draft) {
  if (!taskId || !draft) return;
  mem.drafts[taskId] = { ...draft, ts: Date.now() };
  flushStore();
}

export function hasFormDraft(taskId) {
  readStore();
  return !!(taskId && mem.drafts[taskId]);
}

export function getFormDraft(taskId) {
  readStore();
  return (taskId && mem.drafts[taskId]) || null;
}

/** 激活某任务的草稿并返回应跳转的路由（如 "/new" 或 "/import/modpack"）。 */
export function activateFormDraft(taskId) {
  readStore();
  const d = taskId ? mem.drafts[taskId] : null;
  if (!d) return "";
  mem.pending = { route: d.route || "/new", flow: d.flow || "", state: d.state || {} };
  flushStore();
  return d.route || (d.flow ? `/import/${d.flow}` : "/new");
}

/** 直接放一份待恢复的表单状态（不经任务草稿）：工具箱生成服务端包后「直接导入成服务器」带着扫描结果进导入页。 */
export function setPendingDraft(route, flow, state) {
  if (!route) return;
  mem.pending = { route, flow: flow || "", state: state || {} };
  flushStore();
}

/** 表单页挂载时一次性消费待恢复草稿；路由与流程都匹配才返回并清空。 */
export function consumePendingDraft(route, flow = "") {
  readStore();
  const p = mem.pending;
  if (!p) return null;
  if (p.route !== route || (flow && p.flow && p.flow !== flow)) return null;
  mem.pending = null;
  flushStore();
  return p.state || null;
}

/** 记录建服任务完成后的待装清单衔接信息（B3-20）。 */
export function saveModCartHandoff(taskId, info) {
  if (!taskId || !info || !info.inst) return;
  mem.modcart[taskId] = {
    inst: String(info.inst),
    expect: Array.isArray(info.expect) ? info.expect.slice() : [],
    expectLocal: Array.isArray(info.expectLocal) ? info.expectLocal.slice() : [],
  };
  flushStore();
}

/** 只读查看建服任务的待装清单衔接信息（不立即消费）。 */
export function peekModCartHandoff(taskId) {
  readStore();
  return (taskId && mem.modcart[taskId]) || null;
}

/** 读取并立即消费建服任务的待装清单衔接信息，避免重复触发。 */
export function consumeModCartHandoff(taskId) {
  readStore();
  const hit = taskId ? mem.modcart[taskId] : null;
  if (!hit) return null;
  delete mem.modcart[taskId];
  flushStore();
  return hit;
}

/** 记录任务封面显示所需的附加元信息。 */
export function saveTaskMeta(taskId, meta) {
  if (!taskId || !meta) return;
  mem.meta[taskId] = { ...(mem.meta[taskId] || {}), ...meta };
  flushStore();
}

export function getTaskMeta(taskId) {
  readStore();
  return (taskId && mem.meta[taskId]) || null;
}

/** 任务重试生成新 taskId 时，顺延草稿、待装清单衔接与元信息。 */
export function carryHandoff(oldTaskId, newTaskId) {
  readStore();
  if (!oldTaskId || !newTaskId || oldTaskId === newTaskId) return;
  if (mem.drafts[oldTaskId]) mem.drafts[newTaskId] = mem.drafts[oldTaskId];
  if (mem.modcart[oldTaskId]) mem.modcart[newTaskId] = mem.modcart[oldTaskId];
  if (mem.meta[oldTaskId]) mem.meta[newTaskId] = mem.meta[oldTaskId];
  flushStore();
}

/** 清空全部内存与 sessionStorage 交接状态（供测试隔离使用）。 */
export function clearHandoff() {
  for (const k of Object.keys(mem.drafts)) delete mem.drafts[k];
  for (const k of Object.keys(mem.modcart)) delete mem.modcart[k];
  for (const k of Object.keys(mem.meta)) delete mem.meta[k];
  mem.pending = null;
  try { sessionStorage.removeItem(KEY); } catch { /* 忽略 */ }
}
