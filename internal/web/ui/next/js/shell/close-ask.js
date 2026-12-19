// 窗口版关窗确认（commons.html M_closeask、前端结构第八节）。
// 收到宿主 __mdCloseAsk 后依次过未保存修改检查与关窗确认，不叠第二个弹窗；框真弹出来了才回 host.closeAck()
// （同旧界面、后端改动清单 B2-14：宿主据此知道页面活着，3 秒等不到回音，下一次关窗直接退出，不把窗口困住）。

import { api } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h } from "../core/dom.js";
import * as host from "../core/host.js";
import { confirm } from "../kit/confirm.js";
import { createSwitch } from "../kit/switch.js";
import { toastErr } from "../kit/toast.js";

let active = null; // 已经打开的关窗确认：{ promise, focusSafe }
let asking = false; // 正在走未保存检查或弹窗流程

/**
 * 打开关窗确认弹窗（已打开时重新聚焦其安全按钮、不叠第二个）。
 * tray：托盘图标是否可用；running：当前正在运行的服务器台数。
 * 返回 Promise<"cancel" | "quit" | "tray">。
 */
export function openCloseAsk({ tray = true, running = 0 } = {}) {
  if (active) {
    active.focusSafe();
    return active.promise;
  }

  const hasTray = tray !== false;
  const count = Number(running) || 0;
  const title = count > 0 ? `有 ${count} 台服务器正在运行` : "有服务器正在运行";
  const line1 = `退出 MineDeck 会先停止${count > 1 ? "它们" : "它"}并保存世界。`;
  const body = hasTray
    ? line1
    : [
        document.createTextNode(line1),
        h("br"),
        document.createTextNode("托盘图标不可用，这次只能停止服务器并退出。"),
      ];

  const sw = hasTray
    ? createSwitch({
        label: "以后关窗都最小化到托盘",
        tip: "可在「设置 → 关于与其他」修改",
      })
    : null;

  const buttons = hasTray
    ? [
        { key: "cancel", label: "取消" },
        { key: "quit", label: "停止服务器并退出", tone: "soft-danger" },
        { key: "tray", label: "最小化到托盘", tone: "primary", tip: "服务器继续运行，点托盘图标恢复窗口" },
      ]
    : [
        { key: "cancel", label: "取消" },
        { key: "quit", label: "停止服务器并退出", tone: "soft-danger" },
      ];

  const dlg = confirm({
    width: 460,
    title,
    body,
    extra: sw ? sw.el : null,
    buttons,
    focus: hasTray ? "tray" : "cancel",
    cancelKey: "cancel",
    backdropClose: true,
  });
  // 关窗确认是窗口本身的事：正看着云服务器时也照常显示在最上面，不被推迟（见 shell/cloud.js）
  if (dlg.api && dlg.api.mask) dlg.api.mask.classList.add("is-window");

  const focusSafe = () => {
    const btn = dlg.api.button(hasTray ? "tray" : "cancel") || dlg.api.button("cancel");
    if (btn && btn.isConnected) btn.focus({ preventScroll: true });
  };

  const promise = dlg.then(async choice => {
    active = null;
    if (choice === "quit") {
      host.winQuit();
    } else if (choice === "tray") {
      if (sw && sw.checked) {
        try {
          const cfg = await api.put("/api/config", { minimizeToTray: true });
          const cur = appInfo.value;
          if (cur) {
            appInfo.set({
              ...cur,
              config: { ...(cur.config || {}), ...(cfg && typeof cfg === "object" ? cfg : {}), minimizeToTray: true },
            });
          }
        } catch (e) {
          toastErr("无法保存设置", e);
        }
      }
      host.winHide();
    }
    return choice;
  });

  active = { promise, focusSafe };
  return promise;
}

/**
 * 挂接宿主关窗确认入口（window.__mdCloseAsk）。
 * confirmLeave：关窗前先核对未保存修改的回调，返回 Promise<boolean>（false 表示留在当前页）。
 */
export function installCloseAsk({ confirmLeave } = {}) {
  const masks = () => [...document.querySelectorAll("#dialogs .k-mask:not(.is-leave)")];
  let leaveMask = null; // 这一次关窗弹出来的「有未保存的修改」那个框
  const leaveUp = () => !!(leaveMask && leaveMask.isConnected && !leaveMask.classList.contains("is-leave"));
  host.onCloseAsk(async (opts = {}) => {
    // 回执只表示「框弹出来了、页面活着」：屏幕上真有这次的框才回，别的情况不回，宿主的 3 秒兜底照样起作用
    if (active) {
      active.focusSafe();
      host.closeAck();
      return;
    }
    if (asking) { // 上一次还没走完：只有「有未保存的修改」那个框正开着时才回
      if (leaveUp()) host.closeAck();
      return;
    }
    asking = true;
    try {
      if (typeof confirmLeave === "function") {
        // 有没存的修改时，confirmLeave 当场把「有未保存的修改」弹出来：认这次新出现的那个遮罩，页面上原来开着的别的框不算
        const before = new Set(masks());
        const leave = confirmLeave();
        leaveMask = masks().find(m => !before.has(m)) || null;
        if (leaveMask) leaveMask.classList.add("is-window"); // 关窗时的「有未保存的修改」同关窗确认，不被推迟
        if (leaveMask) host.closeAck();
        const ok = await leave;
        leaveMask = null;
        if (!ok) return;
      }
      const tray = opts.tray !== false;
      const running = Number(opts.running) || 0;
      if (running <= 0) {
        host.winQuit();
        return;
      }
      const shown = openCloseAsk({ tray, running });
      if (active) host.closeAck();
      await shown;
    } finally {
      asking = false;
      leaveMask = null;
    }
  });
}
