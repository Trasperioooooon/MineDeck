// 首页赞赏浮层与收款码原图 FLIP 放大（B2-03，design-system/redesign/home.html）。
// - 上行 136×136 支付宝（2:3）、微信（1:1）；下行按金额数值从小到大排 9.9、33、99、299、520（2:3）。
// - FLIP 坐标换算除以 zoomK() 以适配局域网整页缩放；读不到图片时显示同尺寸文件名占位。
// - Esc 逐层关闭（大图 -> 赞赏浮层），若上层 #dialogs / #menus 有弹层则先让它们处理；离开页面自动清理。
// - 键盘：打开浮层焦点落到第一颗收款码键、Tab 关在最上面那一层里转；大图打开聚焦它的 ×，关掉还给原来那颗键。

import { h } from "../../core/dom.js";
import { curve, ms, reduced } from "../../core/motion.js";
import { icon } from "../../lib/icons.js";
import { viewH, viewW, zoomK } from "./util.js";

const QR_DIR = new URL("../../../img/donate/", import.meta.url).href;
const QR_MAIN = [
  { f: "alipay.jpg", t: "支付宝", ic: "alipay", cls: "hm-ic-ali", ar: 2 / 3 },
  { f: "wechatpay.png", t: "微信", ic: "wechat", cls: "hm-ic-wx", ar: 1 },
];
const QR_AMT = ["520", "33", "9.9", "299", "99"]
  .sort((a, b) => Number(a) - Number(b))
  .map(n => ({ f: `${n}.jpg`, t: n, ar: 2 / 3 }));

function hasHigherOverlay() {
  const dialogs = document.getElementById("dialogs");
  const menus = document.getElementById("menus");
  if (menus && menus.querySelector(".k-menu:not(.is-leave)")) return true;
  if (dialogs && dialogs.querySelector(".k-mask:not(.is-leave)")) return true;
  return false;
}

/** 创建首页赞赏控制器。onToggle(open) 用于同步页头外挂标签的隐藏状态。 */
export function createSponsor(ctx, { onToggle = null } = {}) {
  let spm = null;
  let spz = null;
  let closeTimer = 0;
  let prevFocus = null;
  let zoomFrom = null; // 打开大图的那颗收款码键，大图关掉以后焦点还给它

  const isOpen = () => !!(spm && !spm.hidden && !spm.classList.contains("is-leave"));
  const isZoomOpen = () => !!(spz && !spz.classList.contains("is-leave")); // 正在退场的大图不算开着

  function notify() {
    if (typeof onToggle === "function") onToggle(isOpen() || !!spz);
  }

  function closeZoom() {
    const z = spz;
    if (!z || z.classList.contains("is-leave")) return;
    z.classList.add("is-leave");
    const done = () => {
      z.remove();
      if (spz === z) {
        spz = null;
        if (zoomFrom && zoomFrom.isConnected && isOpen()) zoomFrom.focus({ preventScroll: true });
        zoomFrom = null;
      }
      notify();
    };
    if (reduced() || typeof z.animate !== "function") {
      done();
      return;
    }
    const big = z.querySelector(".hm-zimg");
    const xBtn = z.querySelector(".hm-spz-x");
    const ease = curve("--ease-inout");
    const dur = ms("--dur-in") || 220;
    const tipDur = ms("--dur-tip") || 120;
    z.animate(
      [{ backgroundColor: getComputedStyle(z).backgroundColor }, { backgroundColor: "transparent" }],
      { duration: dur, easing: ease, fill: "forwards" },
    );
    if (xBtn) xBtn.animate([{ opacity: 1 }, { opacity: 0 }], { duration: tipDur, fill: "forwards" });
    if (big) {
      big.animate([{ opacity: 1 }, { opacity: 0 }], { duration: tipDur, delay: Math.max(0, dur - tipDur), fill: "forwards" });
      const anim = big.animate([{ transform: "none" }, { transform: z._at() }], { duration: dur, easing: ease, fill: "forwards" });
      anim.finished.then(done, done);
    } else {
      done();
    }
  }

  function zoomQR(btn) {
    if (spz) return;
    const ar = Number(btn.dataset.ar) || 1;
    const file = btn.dataset.qr || "";
    const src = QR_DIR + file;

    const vw = viewW();
    const vh = viewH();
    let height = Math.min(680, vh - 40 - 48);
    let width = height * ar;
    if (width > vw - 96) {
      width = vw - 96;
      height = width / ar;
    }
    const wPx = `${Math.round(width)}px`;
    const hPx = `${Math.round(height)}px`;

    const img = h("img", {
      class: "hm-zimg",
      src,
      alt: `赞赏收款码 ${file}`,
      draggable: "false",
    });
    img.style.width = wPx;
    img.style.height = hPx;
    img.onerror = () => {
      const ph = h("div", { class: "hm-qph hm-zimg", text: file });
      ph.style.width = wPx;
      ph.style.height = hPx;
      img.replaceWith(ph);
    };

    const closeBtn = h("button", {
      type: "button",
      class: "hm-spz-x",
      "aria-label": "关闭大图",
      "data-tip": "关闭",
      html: icon("x"),
    });

    spz = h("div", { class: "hm-spz", role: "dialog", "aria-modal": "true", "aria-label": "收款码大图" }, img, closeBtn);
    document.body.appendChild(spz);

    const bigEl = () => spz && spz.querySelector(".hm-zimg");
    const b0 = img.getBoundingClientRect();
    const k0 = zoomK();
    const bW = b0.width / k0 || width;
    const bH = b0.height / k0 || height;
    const bL = b0.left / k0;
    const bT = b0.top / k0;

    // 起点对齐按钮中心并按等比缩放进按钮尺寸，所有坐标折算为设计像素
    spz._at = () => {
      const k = zoomK();
      const r = btn.getBoundingClientRect();
      const rL = r.left / k;
      const rT = r.top / k;
      const rW = r.width / k;
      const rH = r.height / k;
      const scale = Math.min(rW / bW, rH / bH);
      const dx = rL + rW / 2 - (scale * bW) / 2 - bL;
      const dy = rT + rH / 2 - (scale * bH) / 2 - bT;
      return `translate(${dx.toFixed(1)}px, ${dy.toFixed(1)}px) scale(${scale.toFixed(4)})`;
    };

    if (!reduced() && typeof spz.animate === "function") {
      const bg = getComputedStyle(spz).backgroundColor;
      spz.animate([{ backgroundColor: "transparent" }, { backgroundColor: bg }], {
        duration: ms("--dur-in") || 220,
        easing: curve("--ease-out"),
      });
      const el = bigEl();
      if (el) {
        el.animate([{ transform: spz._at() }, { transform: "none" }], {
          duration: ms("--dur-slide") || 320,
          easing: curve("--ease-slide"),
        });
        el.animate([{ opacity: 0 }, { opacity: 1 }], {
          duration: ms("--dur-page-out") || 140,
          easing: "linear",
        });
      }
    }

    spz.addEventListener("click", () => closeZoom());
    zoomFrom = btn;
    closeBtn.focus({ preventScroll: true });
    notify();
  }

  function closeSponsor() {
    if (!spm || spm.hidden || spm.classList.contains("is-leave")) return;
    if (spz) closeZoom();
    clearTimeout(closeTimer);
    if (reduced()) {
      spm.hidden = true;
      spm.classList.remove("is-enter", "is-leave");
    } else {
      spm.classList.remove("is-enter");
      spm.classList.add("is-leave");
      closeTimer = setTimeout(() => {
        if (spm) {
          spm.hidden = true;
          spm.classList.remove("is-leave");
        }
      }, ms("--dur-page-out") || 140);
    }
    if (prevFocus && prevFocus.isConnected) prevFocus.focus({ preventScroll: true });
    prevFocus = null;
    notify();
  }

  function ensureModal() {
    if (spm) return spm;
    const closeBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": "关闭赞赏",
      "data-tip": "关闭",
      html: icon("x"),
      onclick: () => closeSponsor(),
    });
    const row1 = h("div", { class: "hm-row1" },
      ...QR_MAIN.map(q => h("button", {
        type: "button",
        class: "hm-qb",
        "data-qr": q.f,
        "data-ar": String(q.ar),
        "data-tip": "显示收款码",
      }, h("span", { html: icon(q.ic, q.cls) }).firstElementChild, h("span", { text: q.t }))),
    );
    const row2 = h("div", { class: "hm-sprow" },
      ...QR_AMT.map(q => h("button", {
        type: "button",
        class: "hm-qa",
        "data-qr": q.f,
        "data-ar": String(q.ar),
        "data-tip": "显示收款码",
      }, h("span", { html: icon("alipay", "hm-ic-ali") }).firstElementChild, h("span", { text: q.t }))),
    );
    const panel = h("div", { class: "hm-spp", role: "dialog", "aria-modal": "true", "aria-label": "赞赏" },
      h("div", { class: "hm-spc" },
        h("div", { class: "hm-sph" }, h("h3", { text: "赞赏" }), closeBtn),
        row1,
      ),
      h("div", { class: "hm-spc" }, row2),
    );
    spm = h("div", { class: "hm-spm", hidden: true }, panel);
    spm.addEventListener("click", e => {
      if (e.target === spm) {
        closeSponsor();
        return;
      }
      const btn = e.target instanceof Element ? e.target.closest("[data-qr]") : null;
      if (!btn || !spm.contains(btn)) return;
      if (e.detail > 0) btn.blur();
      zoomQR(btn);
    });
    document.body.appendChild(spm);
    return spm;
  }

  function open() {
    const el = ensureModal();
    if (!el.hidden && !el.classList.contains("is-leave")) return;
    prevFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    clearTimeout(closeTimer);
    el.classList.remove("is-leave", "is-enter");
    el.hidden = false;
    if (!reduced()) {
      void el.offsetWidth;
      el.classList.add("is-enter");
    }
    const first = el.querySelector(".hm-qb");
    if (first) first.focus({ preventScroll: true });
    notify();
  }

  // Tab 关在最上面那一层（大图或浮层）里转，不走到遮罩后面的页面上
  function trapTab(e) {
    const layer = isZoomOpen() ? spz : (isOpen() ? spm : null);
    if (!layer) return;
    const list = [...layer.querySelectorAll("button:not([disabled])")].filter(b => b.offsetWidth || b.offsetHeight);
    if (!list.length) return;
    const first = list[0];
    const last = list[list.length - 1];
    const curEl = document.activeElement;
    // 焦点不在这一层的键上（落在遮罩后面、落在层本身或空白处）时也收回来
    if (e.shiftKey ? (curEl === first || !list.includes(curEl)) : (curEl === last || !list.includes(curEl))) {
      e.preventDefault();
      (e.shiftKey ? last : first).focus({ preventScroll: true });
    }
  }

  ctx.on(document, "keydown", e => {
    if (e.key === "Tab") {
      if (!e.ctrlKey && !e.altKey && !e.metaKey && !hasHigherOverlay()) trapTab(e);
      return;
    }
    if (e.key !== "Escape") return;
    if (hasHigherOverlay()) return;
    if (isZoomOpen()) {
      e.preventDefault();
      e.stopPropagation();
      closeZoom();
    } else if (isOpen()) {
      e.preventDefault();
      e.stopPropagation();
      closeSponsor();
    }
  });

  function destroy() {
    clearTimeout(closeTimer);
    if (spz) { spz.remove(); spz = null; }
    if (spm) { spm.remove(); spm = null; }
    prevFocus = null;
  }

  return { open, close: closeSponsor, closeZoom, isOpen, destroy };
}
