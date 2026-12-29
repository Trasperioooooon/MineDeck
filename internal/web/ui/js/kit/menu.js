// 菜单与自绘下拉（MASTER 第 6、12 节、前端结构第五节）。
// 挂在 #menus（--z-menu: 50，高于弹窗 --z-mask: 40），弹窗里也能安全打开下拉。
// 暂时不能点的项灰着、原因进悬停（弹在菜单旁边）；键盘上下选、回车点、Esc 收（不误关下层弹窗）。
// 锚点下面放不下就往上开，左右不出窗口；整页缩放下经 zoomK() 精确对齐。

import { h, viewH, viewW, zoomK } from "../core/dom.js";
import { ms, reduced } from "../core/motion.js";
import { icon } from "../lib/icons.js";
import { attachVScroll } from "./scroll.js";
import { hideTip, setTip, showTip } from "./tip.js";

const GAP = 4;
const PAD = 8;

let active = null;

/** 收起当前打开的菜单。 */
export function closeMenu({ restoreFocus = false, instant = false } = {}) {
  if (!active) return;
  const cur = active;
  active = null;
  cur.cleanup();
  hideTip();
  if (cur.anchor) {
    cur.anchor.classList.remove("is-open");
    if (cur.anchor.hasAttribute("aria-expanded")) cur.anchor.setAttribute("aria-expanded", "false");
  }
  if (restoreFocus && cur.anchor && cur.anchor.isConnected) cur.anchor.focus({ preventScroll: true });
  if (instant || reduced()) {
    cur.el.remove();
  } else {
    cur.el.classList.remove("is-enter");
    cur.el.classList.add("is-leave");
    setTimeout(() => cur.el.remove(), ms("--dur-out") || 90);
  }
  if (typeof cur.onClose === "function") cur.onClose();
}

// 一项现在能不能点、悬停说什么。pending 的还在核对：点了没反应，不灰
function paintState(btn) {
  const it = btn._item;
  if (it.disabled) btn.setAttribute("aria-disabled", "true");
  else btn.removeAttribute("aria-disabled");
  if (it.pending) btn.setAttribute("aria-busy", "true");
  else btn.removeAttribute("aria-busy");
  setTip(btn, (it.disabled ? it.reason || it.tip : it.tip) || "");
}

/**
 * 在 anchor 旁边打开一个菜单或下拉列表。
 * items：
 *   { sep: true } 分隔线
 *   { header: "分组" } 分组标题
 *   { label, value?, icon?, sub?, mono?, danger?, checked?, disabled?, reason?, tip?, onSelect? }
 *   tall 的菜单另有 lead（左边放的节点，如服务器头像）、trail（右边的字或节点）、pending（还在核对，先不能点）
 * opts：
 *   align     "right"（默认，操作菜单）| "left"（下拉选择框）
 *   minWidth  数字像素或 "anchor"（至少与锚点同宽）
 *   role      "menu"（默认）| "listbox"
 *   tall      true 时每项 44 高、名字太长用省略号（选服务器这类一项里东西多的）
 *   label     读屏名称
 *   onSelect  (item) => void
 *   onClose   () => void
 * 返回 { el, close, setItem(第几项, 要改的) }：开着的时候某一项的结果晚到了用 setItem 改，别的项不动。
 */
export function openMenu(anchor, items = [], opts = {}) {
  if (!anchor) return null;
  // 再点同一个锚点即收起
  if (active && active.anchor === anchor) {
    closeMenu({ restoreFocus: false });
    return null;
  }
  closeMenu({ instant: true });

  const { align = "right", minWidth = 0, role = "menu", tall = false, label = "", onSelect = null, onClose = null } = opts;
  const itemRole = role === "listbox" ? "option" : "menuitem";
  const host = document.getElementById("menus") || document.body;
  // 清掉还在离场动画里的旧菜单，不留残影
  host.querySelectorAll(".k-menu.is-leave").forEach(el => el.remove());

  const list = h("div", { class: "k-menu-list" });
  const rows = [];

  for (const it of items) {
    if (it.sep) {
      list.appendChild(h("div", { class: "k-menu-sep", role: "separator" }));
      continue;
    }
    if (it.header) {
      list.appendChild(h("div", { class: "k-menu-hd", text: it.header }));
      continue;
    }
    const btn = h("button", {
      type: "button",
      class: "k-menu-it" + (it.danger ? " is-danger" : ""),
      role: itemRole,
      tabindex: "-1",
      "aria-selected": role === "listbox" ? String(!!it.checked) : undefined,
    },
      it.icon ? h("span", { html: icon(it.icon) }) : null,
      it.lead || null,
      h("span", { class: "k-menu-lbl" + (it.mono ? " k-mono" : ""), lang: it.lang, text: it.label }),
      it.sub ? h("span", { class: "k-menu-sub" + (it.mono ? " k-mono" : ""), text: it.sub }) : null,
      tall ? h("span", { class: "k-menu-trail" }, it.trail || null) : null,
      it.checked ? h("span", { class: "k-menu-ck", html: icon("check") }) : null,
    );
    // 图标直挂在 .k-menu-it 下方便对齐样式
    if (it.icon && btn.firstElementChild) btn.firstElementChild.replaceWith(btn.firstElementChild.firstElementChild);
    btn._item = it;
    paintState(btn);
    list.appendChild(btn);
    rows.push(btn);
  }

  const menu = h("div", {
    class: "k-menu" + (tall ? " k-menu-tall" : "") + (reduced() ? "" : " is-enter"),
    role,
    "aria-label": label || undefined,
    tabindex: "-1",
  }, list);
  host.appendChild(menu);

  const vscroll = attachVScroll(list);

  // 定位（逻辑设计像素，适配 CSS zoom）
  const k = zoomK();
  const rect = anchor.getBoundingClientRect();
  const r = {
    left: rect.left / k,
    right: rect.right / k,
    top: rect.top / k,
    bottom: rect.bottom / k,
    width: rect.width / k,
  };
  if (minWidth === "anchor") menu.style.minWidth = Math.round(r.width) + "px";
  else if (typeof minWidth === "number" && minWidth > 0) menu.style.minWidth = Math.round(minWidth) + "px";

  const w = menu.offsetWidth;
  const hgt = menu.offsetHeight;
  const vw = viewW();
  const vh = viewH();

  const spaceBelow = vh - PAD - (r.bottom + GAP);
  const spaceAbove = r.top - GAP - PAD;
  const up = spaceBelow < hgt && spaceAbove > spaceBelow;
  menu.classList.toggle("is-up", up);

  const rawLeft = align === "left" ? r.left : r.right - w;
  const left = Math.min(Math.max(PAD, rawLeft), Math.max(PAD, vw - w - PAD));
  const top = up
    ? Math.max(PAD, r.top - GAP - hgt)
    : Math.min(r.bottom + GAP, Math.max(PAD, vh - hgt - PAD));

  menu.style.left = Math.round(left) + "px";
  menu.style.top = Math.round(top) + "px";
  vscroll.paint();

  anchor.classList.add("is-open");
  if (anchor.hasAttribute("aria-expanded")) anchor.setAttribute("aria-expanded", "true");

  let focusIdx = -1;
  const setFocus = idx => {
    if (!rows.length) return;
    focusIdx = ((idx % rows.length) + rows.length) % rows.length;
    rows.forEach((b, i) => b.classList.toggle("is-active", i === focusIdx));
    const curBtn = rows[focusIdx];
    curBtn.focus({ preventScroll: true });
    curBtn.scrollIntoView({ block: "nearest" });
  };

  const activate = btn => {
    const it = btn._item;
    if (it.pending) return;
    if (it.disabled) {
      const why = it.reason || it.tip || "";
      if (why) showTip(btn, why);
      return;
    }
    closeMenu({ restoreFocus: true });
    if (typeof it.onSelect === "function") it.onSelect(it);
    if (typeof onSelect === "function") onSelect(it);
  };

  menu.addEventListener("click", e => {
    const btn = e.target instanceof Element ? e.target.closest(".k-menu-it") : null;
    if (!btn || !menu.contains(btn)) return;
    e.stopPropagation();
    activate(btn);
  });

  menu.addEventListener("pointermove", e => {
    const btn = e.target instanceof Element ? e.target.closest(".k-menu-it") : null;
    if (!btn) return;
    const idx = rows.indexOf(btn);
    if (idx >= 0 && idx !== focusIdx) {
      focusIdx = idx;
      rows.forEach((b, i) => b.classList.toggle("is-active", i === focusIdx));
    }
  });

  const onKeyDown = e => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeMenu({ restoreFocus: true });
      return;
    }
    if (e.key === "Tab") {
      closeMenu({ restoreFocus: false });
      return;
    }
    if (e.key === "ArrowDown") {
      e.preventDefault();
      e.stopPropagation();
      setFocus(focusIdx < 0 ? 0 : focusIdx + 1);
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      e.stopPropagation();
      setFocus(focusIdx < 0 ? rows.length - 1 : focusIdx - 1);
    } else if (e.key === "Home") {
      e.preventDefault();
      e.stopPropagation();
      setFocus(0);
    } else if (e.key === "End") {
      e.preventDefault();
      e.stopPropagation();
      setFocus(rows.length - 1);
    } else if (e.key === "Enter" || e.key === " ") {
      if (focusIdx >= 0 && rows[focusIdx]) {
        e.preventDefault();
        e.stopPropagation();
        activate(rows[focusIdx]);
      }
    }
  };

  const onDocDown = e => {
    if (e.target instanceof Node && (menu.contains(e.target) || anchor.contains(e.target))) return;
    closeMenu({ restoreFocus: false });
  };
  const onWinResize = () => closeMenu({ restoreFocus: false });
  const onOuterScroll = e => {
    if (e.target instanceof Node && menu.contains(e.target)) return;
    // 聚焦按钮引发的滚动事件可能在菜单打开后才送达。锚点未移动时定位仍然有效。
    if (opts.keepAtAnchor) {
      const now = anchor.getBoundingClientRect();
      if (now.x === rect.x && now.y === rect.y) return;
    }
    closeMenu({ restoreFocus: false });
  };

  document.addEventListener("keydown", onKeyDown, true);
  document.addEventListener("pointerdown", onDocDown, true);
  document.addEventListener("scroll", onOuterScroll, true);
  addEventListener("resize", onWinResize);

  const cleanup = () => {
    document.removeEventListener("keydown", onKeyDown, true);
    document.removeEventListener("pointerdown", onDocDown, true);
    document.removeEventListener("scroll", onOuterScroll, true);
    removeEventListener("resize", onWinResize);
    vscroll.destroy();
  };

  active = { anchor, el: menu, cleanup, onClose };

  // 打开后聚焦菜单容器，不给鼠标点开的菜单项硬画键盘焦点环；按方向键时再落到具体项
  const checkedIdx = rows.findIndex(b => b._item.checked && !b._item.disabled);
  if (checkedIdx >= 0) {
    focusIdx = checkedIdx;
    // 项目多时选着的可能在下面：滚到中间，一打开就看得见
    const on = rows[checkedIdx];
    list.scrollTop = on.offsetTop - (list.clientHeight - on.offsetHeight) / 2;
  }
  menu.focus({ preventScroll: true });

  return {
    el: menu,
    close: closeOpts => { if (active && active.el === menu) closeMenu(closeOpts); },
    setItem(i, patch) {
      const btn = rows[i];
      if (!btn) return;
      Object.assign(btn._item, patch);
      if ("trail" in patch) btn.querySelector(".k-menu-trail")?.replaceChildren(...[patch.trail].flat().filter(Boolean));
      paintState(btn);
    },
  };
}

/**
 * 自绘下拉选择框（40 高圆角 10，点开复用 openMenu，层叠次序在弹窗之上）。
 */
export function createSelect({ options = [], value = "", placeholder = "请选择", label = "", disabled = false, align = "left", onChange } = {}) {
  let list = options.map(o => (Array.isArray(o) ? { value: o[0], label: o[1] } : { ...o }));
  let cur = value;
  let isDisabled = !!disabled;

  const valSpan = h("span", { class: "k-select-val" });
  const chev = h("span", { class: "k-select-chev", html: icon("chevronDown") });
  const btn = h("button", {
    type: "button",
    class: "k-select",
    "aria-haspopup": "listbox",
    "aria-expanded": "false",
    "aria-label": label || undefined,
    disabled: isDisabled || undefined,
  }, valSpan, chev);

  function paint() {
    const hit = list.find(o => o.value === cur);
    if (hit) {
      valSpan.textContent = hit.label;
      valSpan.classList.remove("is-ph");
    } else {
      valSpan.textContent = placeholder;
      valSpan.classList.add("is-ph");
    }
  }

  function setValue(v, { silent = false } = {}) {
    const prev = cur;
    cur = v;
    paint();
    if (!silent && cur !== prev && typeof onChange === "function") onChange(cur, prev);
  }

  function open() {
    if (isDisabled) return null;
    return openMenu(btn, list.map(o => ({
      ...o,
      checked: o.value === cur,
    })), {
      align,
      minWidth: "anchor",
      role: "listbox",
      onSelect: it => setValue(it.value),
    });
  }

  btn.addEventListener("click", () => open());
  btn.addEventListener("keydown", e => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      open();
    }
  });

  paint();

  return {
    el: btn,
    get value() { return cur; },
    setValue,
    setOptions(next) {
      list = next.map(o => (Array.isArray(o) ? { value: o[0], label: o[1] } : { ...o }));
      paint();
    },
    setDisabled(on, tip = "") {
      isDisabled = !!on;
      btn.disabled = isDisabled;
      setTip(btn, tip);
    },
    setError(bad) { btn.classList.toggle("is-bad", !!bad); },
    open,
    close() { if (active && active.anchor === btn) closeMenu({ restoreFocus: false }); },
  };
}
