// 离开前拦弹窗（MASTER 第 11.2 节、前端结构第四节）：页面有未保存的修改时统一弹窗确认。

import { confirm } from "../kit/confirm.js";

/**
 * 弹出「有未保存的修改」确认框，返回 "cancel" | "discard" | "save"。
 * count：未保存的项数（大于 1 时标明具体项数）。
 */
export function askLeave({ count } = {}) {
  return confirm({
    width: 380,
    title: "有未保存的修改",
    body: count > 1 ? `当前页面有 ${count} 项修改尚未保存。` : "当前页面有修改尚未保存。",
    buttons: [
      { key: "cancel", label: "取消" },
      { key: "discard", label: "不保存", tone: "soft-danger" },
      { key: "save", label: "保存", tone: "primary" },
    ],
    focus: "save",
    cancelKey: "cancel",
  });
}
