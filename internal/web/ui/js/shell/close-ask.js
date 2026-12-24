// 窗口版关窗确认（commons.html M_closeask、前端结构第八节）。
// 收到宿主 __mdCloseAsk 后依次过离开前拦（未保存的修改、正在上传的文件）与关窗确认，不叠第二个弹窗；框真弹出来了才回 host.closeAck()
// （后端改动清单 B2-14：宿主据此知道页面活着，3 秒等不到回音，下一次关窗直接退出，不把窗口困住）。

import { api } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h } from "../core/dom.js";
import * as host from "../core/host.js";
import { confirm } from "../kit/confirm.js";
import { createSwitch } from "../kit/switch.js";
import { toastErr } from "../kit/toast.js";

let active = null; // 已经打开的关窗确认：{ promise, focusSafe }
let asking = false; // 正在走离开前拦或弹窗流程

/**
 * 关窗引出来的框（kit/confirm.js 的 confirm 返回的那个）记成窗口本身的事：正看着云服务器时也照常显示在最上面，不被推迟
 * （见 shell/cloud.js）。标题栏的 × 自己先问离开前拦，也用它：不记的话框藏在下面，点了 × 像没反应。
 */
export function markWindowDialog(p) {
  if (p && p.api && p.api.mask) p.api.mask.classList.add("is-window");
}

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
  markWindowDialog(dlg);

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
 * confirmLeave：关窗前先过离开前拦的回调（router.confirmLeave），返回 Promise<boolean>（false 表示留在当前页）。
 */
export function installCloseAsk({ confirmLeave } = {}) {
  let leaveMask = null; // 这一次关窗弹出来、正在问离开的那个框（「有未保存的修改」「文件正在上传」，都有时一个接一个）
  const leaveUp = () => !!(leaveMask && leaveMask.isConnected && !leaveMask.classList.contains("is-leave"));
  host.onCloseAsk(async (opts = {}) => {
    // 回执只表示「框弹出来了、页面活着」：屏幕上真有这次的框才回，别的情况不回，宿主的 3 秒兜底照样起作用
    if (active) {
      active.focusSafe();
      host.closeAck();
      return;
    }
    if (asking) { // 上一次还没走完：只有问离开的那个框正开着时才回
      if (leaveUp()) host.closeAck();
      return;
    }
    asking = true;
    try {
      if (typeof confirmLeave === "function") {
        // 只认这一次问离开弹出来的框，页面上原来开着的别的框不算
        const ok = await confirmLeave({
          onAsk: p => {
            markWindowDialog(p);
            leaveMask = p.api.mask;
            host.closeAck();
          },
        });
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
