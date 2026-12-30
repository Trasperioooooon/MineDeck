// 窗口版关窗、从托盘退出的确认（commons.html M_closeask、前端结构第八节）。
// 收到宿主 __mdCloseAsk 后依次过离开前拦（未保存的修改、正在上传的文件）与关窗确认，不叠第二个弹窗；框真弹出来了才回 host.closeAck()
// （后端改动清单 B2-14：宿主据此知道页面活着，3 秒等不到回音，下一次关窗直接退出，不把窗口困住）。

import { api } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h } from "../core/dom.js";
import * as host from "../core/host.js";
import { showPageState } from "../kit/states.js";
import { confirm } from "../kit/confirm.js";
import { createSwitch } from "../kit/switch.js";
import { toastErr } from "../kit/toast.js";

let active = null; // 已经打开的关窗确认：{ promise, focusSafe, cancel }
let flow = null; // 正在走的这一次关窗（离开前拦、关窗确认）：宿主给的 { tray, running, quit }，和问离开的框 box

/** 把推迟的框（看着云服务器时本机弹的，见 shell/cloud.js 的 deferDialog）放出来，焦点落到它默认的那颗键上：它弹出来时是 inert，当时聚焦没成。 */
export function showDeferred(mask) {
  mask.classList.remove("cs-deferred");
  mask.inert = false;
  const f = mask.querySelector(".k-fk") || mask.querySelector(".k-dlg-acts .k-btn:last-child") || mask.querySelector("button");
  if (f) f.focus({ preventScroll: true });
}

/**
 * 关窗引出来的框（kit/confirm.js 的 confirm 返回的那个）记成窗口本身的事：正看着云服务器时也照常显示在最上面，不被推迟
 * （见 shell/cloud.js）。标题栏的 × 自己先问离开前拦，也用它：不记的话框藏在下面，点了 × 像没反应。
 * 本机在这以前自己先问出来、已经推迟了的（比如看着云服务器时后退），放出来。
 */
export function markWindowDialog(p) {
  const mask = p && p.api && p.api.mask;
  if (!mask) return;
  mask.classList.add("is-window");
  if (mask.classList.contains("cs-deferred")) showDeferred(mask);
}

const shown = p => !p.api.closed && p.api.mask.getClientRects().length > 0; // 框真的显示着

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

  const hasTray = !host.macFrame && tray !== false;
  const count = Number(running) || 0;
  const title = count > 0 ? `有 ${count} 台服务器正在运行` : "有服务器正在运行";
  const line1 = `退出 MineDeck 会先停止${count > 1 ? "它们" : "它"}并保存世界。`;
  const body = host.macFrame || hasTray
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
    width: host.macFrame ? 400 : 460,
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

  active = { promise, focusSafe, cancel: () => dlg.api.close() };
  return promise;
}

/**
 * 挂接宿主关窗确认入口（window.__mdCloseAsk）。
 * confirmLeave：关窗前先过离开前拦的回调（main.js 的 confirmLeave，onAsk 同 router.confirmLeave），返回 Promise<boolean>（false 表示留在当前页）。
 * onStay：这一次走完了、没有退出（选了留下、取消、最小化到托盘）时调。
 */
export function installCloseAsk({ confirmLeave, onStay } = {}) {
  // 回执只表示「框显示出来了、页面活着」：问离开的框（「有未保存的修改」「文件正在上传」，都有时一个接一个）看得见才回，
  // 换页、标题栏的 × 先问出来的也算，答的是同一件事。页面上别的框（删除确认这类）不算；没有框（正在保存）、框没显示出来的也不回，宿主的 3 秒兜底照样起作用
  host.onMacQuitting(() => {
    if (!document.querySelector(".k-page-state.is-block")) showPageState("quitting");
  });
  host.onCloseAsk(async (opts = {}) => {
    const now = { tray: opts.tray !== false, running: Number(opts.running) || 0, quit: opts.quit === true };
    if (active && !now.quit) {
      active.focusSafe();
      host.closeAck();
      return;
    }
    if (flow) {
      // 上一次还没走完：不另起一次，照这一次给的情形接着办（从托盘选过退出的一直算）；问离开的框还开着就再回一声。
      // 正问着服务器停不停时从托盘选了退出的，不用再问了：收掉那个框，由上一次接着退出
      Object.assign(flow, now, { quit: flow.quit || now.quit });
      if (active) active.cancel();
      else if (flow.box && shown(flow.box)) host.closeAck();
      return;
    }
    flow = now;
    const onAsk = p => {
      markWindowDialog(p);
      now.box = p;
      if (shown(p)) host.closeAck();
    };
    try {
      if (typeof confirmLeave === "function" && !(await confirmLeave({ onAsk }))) return;
      // 从托盘选了「全部停止并退出」的已经拿过主意，不再问服务器停不停；没有服务器在运行的也没什么要问
      if (!flow.quit && flow.running > 0) {
        const answered = openCloseAsk(flow);
        if (active) host.closeAck();
        await answered; // 点了「停止服务器并退出」的，在里面已经退了
        if (!flow.quit) return;
      }
      host.winQuit();
    } finally {
      flow = null;
      if (onStay) onStay();
    }
  });
  // 询问是否停服时，云端上传还在继续。此时不能刷新，上传失败仍要留在当前窗口。
  return { asking: () => !!flow, cancel: () => active?.cancel() };
}
