// 离开前拦弹窗（MASTER 第 11.2 节、前端结构第四节）：页面有未保存的修改、文件管理正在上传时统一弹窗确认。

import { h, language, tr, trNodes } from "../core/dom.js";
import { confirm } from "../kit/confirm.js";

/**
 * 弹出「有未保存的修改」确认框，返回 "cancel" | "discard" | "save"。
 * count：未保存的项数（大于 1 时标明具体项数）。
 * where：修改在哪台云服务器的页面里（shell/cloud.js）。那一页不归这边管，替它存不了，没有「保存」键。
 * over：问着的时候修改自己没有了（里面存好了、框没了）时断开的信号，reason 是 "discard"，框照它自己收掉。
 */
export function askLeave({ count, where = "", over, targetLanguage = "", discardOnly = false } = {}) {
  const page = where ? `「${where}」的页面` : "当前页面";
  const target = targetLanguage && h("strong", { lang: targetLanguage, text: language.names[targetLanguage] });
  const changed = target && (count > 1 ? tr("lang.changes", "当前页面有 {count} 项修改尚未保存。", { count }) : tr("lang.changed", "当前页面有修改尚未保存。"));
  // 没有「保存」键时不说保存
  const defer = target && (discardOnly
    ? trNodes("lang.deferDiscard", "放弃修改后切换至 {lang}。", { lang: target })
    : trNodes("lang.defer", "保存或放弃修改后切换至 {lang}。", { lang: target }));
  const p = confirm({
    width: 380,
    title: target ? tr("lang.dirty", "有未保存的修改") : "有未保存的修改",
    body: target ? [changed, h("p", { class: "lang-defer" }, defer)] : count > 1 ? `${page}有 ${count} 项修改尚未保存。` : `${page}有修改尚未保存。`,
    buttons: [
      { key: "cancel", label: target ? tr("lang.cancel", "取消") : "取消" },
      { key: "discard", label: target ? tr("lang.discard", "不保存") : "不保存", tone: "soft-danger" },
      ...(where || discardOnly ? [] : [{ key: "save", label: target ? tr("lang.save", "保存") : "保存", tone: "primary" }]),
    ],
    focus: where || discardOnly ? "cancel" : "save",
    cancelKey: "cancel",
  });
  if (over) over.addEventListener("abort", () => p.api.close(over.reason), { once: true });
  return p;
}

/**
 * 弹出「文件正在上传」确认框，返回 "leave" | "stay"；按 Esc、点遮罩同「继续上传」。
 * over：这次上传自己结束时断开的信号，reason 是 "leave"（传完了，放行）或 "stay"（没传成，留在原处）：
 * 这时选哪个都没有意义了，框照它自己收掉。
 */
export function askLeaveUpload({ over } = {}) {
  const p = confirm({
    width: 380,
    title: "文件正在上传",
    body: "离开此页将取消尚未传完的文件，已传完的文件会保留。",
    buttons: [
      { key: "leave", label: "离开", tone: "soft-danger" },
      { key: "stay", label: "继续上传", tone: "primary" },
    ],
    focus: "stay",
    cancelKey: "stay",
  });
  if (over) over.addEventListener("abort", () => p.api.close(over.reason), { once: true });
  return p;
}
