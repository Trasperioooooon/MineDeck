// 任务页读取新快照和旧版失败记录。只有缺少对应字段时才按原来的简中格式推断。
function parseMetaFromTitle(title) {
  const s = String(title || "");
  // 例：「创建服务器 测试服（paper 1.21.4）」「导入整合包 极致优化（fabric 1.21.4）」
  const m = /^(?:创建服务器|导入整合包|导入服务端|导入交接包|接管服务器|更换地图|安装待装清单|导出交接包|更换服务端构建|重新安装核心|更新|迁移隧道|迁移)\s+(.+?)(?:（([A-Za-z0-9_-]+)\s+([^）]+)）)?$/.exec(s);
  if (m) return { name: m[1].trim(), core: (m[2] || "").toLowerCase(), mc: m[3] || "" };
  return { name: s, core: "", mc: "" };
}

const textField = value => typeof value === "string" ? value : "";

export function taskMeta(t) {
  const core = textField(t?.core);
  const mc = textField(t?.mc);
  const sourceName = textField(t?.sourceName);
  if (core || mc || sourceName) {
    return { name: sourceName || textField(t.inst), core, mc, sourceName };
  }
  return parseMetaFromTitle(t?.title);
}

function hasStep(task, id, legacyName) {
  return Array.isArray(task?.steps) && task.steps.some(s =>
    s.stepId ? s.stepId === id : String(s.name || "").includes(legacyName));
}

export function isAdoptCopy(task, meta) {
  const steps = task?.steps;
  if (Array.isArray(steps) && steps.some(s => s.stepId)) return steps.some(s => s.stepId === "copyServer");
  return meta?.place === "copy" || hasStep(task, "copyServer", "复制服务器文件");
}

export function isServerPackInstall(task) {
  return hasStep(task, "downloadCore", "下载服务端核心");
}

export function progressKind(t) {
  const kind = t.progress?.kind;
  if (kind === "download" || kind === "copy" || kind === "other") return kind;
  if (/^下载/.test(t.label || "")) return "download";
  if (/^复制/.test(t.label || "")) return "copy";
  return "";
}

export function copyingServer(t) {
  return Array.isArray(t.steps) && t.steps.some(s => s.status === "running" &&
    (s.stepId ? s.stepId === "copyServer" : String(s.name || "").startsWith("复制")));
}

// B3-19：步骤名去掉括号里的补充细节，保持左侧步骤条简洁对齐
function cleanStepName(name) {
  return String(name || "").replace(/（[^）]*）|\([^)]*\)/g, "").trim() || String(name || "");
}

export function stepLabel(step) {
  return step.stepId ? String(step.name || "") : cleanStepName(step.name);
}

export function shownProgLabel(task) {
  const { label, progress } = task;
  if (!label) return "";
  if (textField(progress?.itemId)) {
    if (progress.hideLabel === true) return "";
    return typeof progress.detail === "string" && progress.detail ? progress.detail : label;
  }
  const cur = (task.steps || []).find(s => s.status === "running" || s.status === "error" || s.status === "cancelled");
  const sn = cur ? cleanStepName(cur.name) : "";
  if (sn && sn.includes(label)) return "";
  if (sn && label.startsWith(sn)) return label.slice(sn.length).replace(/^（|）$/g, "").trim();
  return label;
}

export function progKeyOf(src) {
  return textField(src.progress?.itemId) || String(src.label || "").replace(/（[^）]*）$/, "");
}

export function logCut(t, size) {
  if (!Array.isArray(t.logMeta)) return null;
  return t.logMeta.find(m => m?.kind === "cut" && Number.isInteger(m.index) && m.index >= 0 && m.index < size &&
    Number.isSafeInteger(m.omittedCount) && m.omittedCount > 0) || null;
}

export function logLineClass(line, index, cut, legacy) {
  if (cut?.index === index) return "tk-log-line is-cut";
  if (/^\u274c/.test(line)) return "tk-log-line is-err";
  if (/^\s*\u26a0/.test(line)) return "tk-log-line is-warn";
  if (legacy && /^……（(?:中间的\s*\d+\s*行|已省略)/.test(line)) return "tk-log-line is-cut";
  return "tk-log-line";
}
