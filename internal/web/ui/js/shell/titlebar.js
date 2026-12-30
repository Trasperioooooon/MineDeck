// 标题栏（MASTER 第 4.2 节，草图 home.html 的 .tb）：40 高、和页面同一张底，左边只有小图标，右边窗口三键。
// 空白处按下拖动窗口、双击最大化，这两样和三键必须一直能用（MASTER 第 9 节第 3 条）。
// 局域网的浏览器里没有宿主：只留左边的小图标，不画三键，也不拖。
// 嵌入模式（装进本机窗口的框里）：远端自己的标题栏不画，连它占的高度一起让掉，页面其余部分照常。

import { h, tr } from "../core/dom.js";
import { env, SHARED } from "../core/env.js";
import * as host from "../core/host.js";
import { icon } from "../lib/icons.js";

/** 窗口三键的读屏名称和悬停提示。引导页换语言不刷新整页，换完由 main.js 再调一次。没有三键时什么都不做。 */
export let labelTitlebar = () => {};

export function mountTitlebar(bar, { beforeClose, afterLogo } = {}) {
  if (env.isEmbed) {
    // 连高度一起让掉：--h-titlebar 归零，弹窗遮罩、提示这些「从标题栏下面盖起」的层就从框的顶边盖起
    bar.remove();
    document.documentElement.style.setProperty("--h-titlebar", "0px");
    return;
  }
  if (host.macFrame) {
    const root = document.documentElement;
    root.dataset.macWindow = "";
    const { trafficWidth, titleHeight } = host.macFrame;
    if (trafficWidth > 0) root.style.setProperty("--mac-traffic", trafficWidth + "px");
    if (titleHeight > 0) root.style.setProperty("--h-titlebar", titleHeight + "px");
    bar.append(h("span", { class: "tb-sp" }));
    mountDrag(bar);
    return;
  }
  // 应用图标是逐尺寸画的像素画：按显示缩放取最接近的一张，最近邻放大。不让拖（浏览器里按住会拖出图片的残影）
  const img = name => SHARED + "img/" + name;
  bar.append(h("img", {
    class: "tb-logo", alt: "", width: 16, height: 16, draggable: "false", src: img("logo-16.png"),
    srcset: `${img("logo-16.png")} 1x, ${img("logo-20.png")} 1.25x, ${img("logo-24.png")} 1.5x, ${img("logo-32.png")} 2x, ${img("logo-48.png")} 3x`,
  }));
  // 小图标右边、占位符前面允许挂一颗东西（云服务器的「现在管的是哪台」切换胶囊）：画不画、什么时候画由挂载方决定
  if (typeof afterLogo === "function") afterLogo(bar);
  if (!env.isWindow) return;

  // 三键不进 Tab 的顺序（同 Windows 程序的标题栏；键盘关窗有 Alt+F4），读屏名称照样有
  const key = (cls, ic, onclick) => h("button", { type: "button", class: "tb-wc " + cls, tabindex: "-1", html: icon(ic), onclick });
  const min = key("tb-min", "winMin", () => { host.winMin(); });
  const max = key("tb-max", "winMax", () => { host.winMaxToggle(); });
  const close = key("tb-close", "winClose", () => onClose());
  let maximized = false;
  labelTitlebar = () => {
    const name = (btn, label, tip = label) => { btn.setAttribute("aria-label", label); btn.dataset.tip = tip; };
    name(min, tr("shell.minimize", "最小化"));
    if (maximized) name(max, tr("shell.restore", "还原"));
    else name(max, tr("shell.maximize", "最大化"), tr("shell.maximizeTip", "最大化"));
    name(close, tr("shell.close", "关闭"));
  };
  labelTitlebar();
  const show = on => {
    if (on === maximized) return;
    maximized = on;
    labelTitlebar();
    max.innerHTML = icon(on ? "winRestore" : "winMax");
  };
  // 拖窗口边框时 resize 一秒几十次：同时只问宿主一次，问的期间又变了就问完再补一次，免得晚到的旧结果把图标刷反
  let asking = false, again = false;
  const paintMax = async () => {
    if (asking) { again = true; return; }
    asking = true;
    try {
      do {
        again = false;
        show(await host.winIsMax());
      } while (again);
    } catch (e) { reportError(e); } finally { asking = false; }
  };
  let closing = false;
  const onClose = () => {
    if (closing) return;
    if (typeof beforeClose !== "function") {
      host.winClose();
      return;
    }
    let res;
    try { res = beforeClose(); } catch (e) { reportError(e); return; }
    if (res === false) return;
    if (res && typeof res.then === "function") {
      closing = true;
      res.then(
        ok => { closing = false; if (ok !== false) host.winClose(); },
        e => { closing = false; reportError(e); },
      );
      return;
    }
    host.winClose();
  };
  bar.append(
    h("span", { class: "tb-sp" }),
    h("div", { class: "tb-win" }, min, max, close),
  );
  // 最大化、还原以后（点了键、双击了标题栏、Win+↑ 这类系统操作）窗口大小会变，跟着换图标
  addEventListener("resize", paintMax);
  paintMax();
  mountDrag(bar);
}

function mountDrag(bar) {
  // 空白处按下 → 交给系统拖动；双击 → 最大化或还原。键、链接、输入框上按下的不算。
  // 第一下按下就进了系统的拖动循环，松开被它收走，网页收不到 dblclick，所以双击在 mousedown 里自己认：
  // 离上一下不超过系统的双击间隔、屏幕上几乎没动（拖过窗口的不算），第二下改成最大化或还原，不再拖。
  let dblMs = 500, last = null;
  host.dblClickTime().then(v => { dblMs = v; });
  bar.addEventListener("mousedown", e => {
    if (e.button !== 0 || (e.target instanceof Element && e.target.closest("button, a, input, select, textarea"))) return;
    e.preventDefault();
    const d = { t: e.timeStamp, x: e.screenX, y: e.screenY };
    if (last && d.t - last.t <= dblMs && Math.abs(d.x - last.x) <= 4 && Math.abs(d.y - last.y) <= 4) {
      last = null; // 第三下重新算起
      host.winMaxToggle();
      return;
    }
    last = d;
    host.winDrag();
  });
}
