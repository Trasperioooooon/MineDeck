// 全局设置 ->「外观」（B5-17，草图 settings-appearance.js）。
// 所有选项点完立即生效并按设备存 localStorage；配色方案列表与默认值受 internal/themes/contrast_test.go 校验。

import { appInfo } from "../../core/data.js";
import { h, languagePicker, tr, zoomK } from "../../core/dom.js";
import { localOnly } from "../../core/env.js";
import * as host from "../../core/host.js";
import { instant, play, reduced } from "../../core/motion.js";
import { setHold } from "../../kit/hold.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import {
  clearWallpaper,
  getWallpaperState,
  setCardAlpha,
  setWallpaper,
  subscribeWallpaper,
  wallpaperUrl,
} from "../../shell/wallpaper.js";

// 方案列表顺序与 ID 必须与 internal/web/ui/themes.css 完全同步（TestSchemeListsInSync）
const SCHEMES = [
  { id: "craft", name: "方块", desc: "暖沙纸底 + 草绿（默认）" },
  { id: "fluent", name: "Fluent", desc: "Windows 11 风格" },
  { id: "github", name: "GitHub", desc: "Primer 设计系统" },
  { id: "graphite", name: "石墨", desc: "中性灰阶" },
  { id: "nord", name: "Nord", desc: "北极冷色调" },
  { id: "catppuccin", name: "Catppuccin", desc: "柔和粉彩" },
  { id: "solarized", name: "Solarized", desc: "经典护眼配色" },
];

const ACCENTS = [
  { id: "blue", name: "蓝" },
  { id: "indigo", name: "靛蓝" },
  { id: "violet", name: "紫" },
  { id: "teal", name: "青" },
  { id: "green", name: "绿" },
  { id: "orange", name: "橙" },
  { id: "rose", name: "玫红" },
  { id: "graphite", name: "石墨" },
];

const MODES = [
  { v: "auto", t: "跟随系统", ic: "monitor", tip: "随系统的浅色 / 深色设置自动切换" },
  { v: "light", t: "浅色", ic: "sun" },
  { v: "dark", t: "深色", ic: "moon" },
];

const CARDS = [
  { v: 0, t: "不透明" },
  { v: 15, t: "15%" },
  { v: 30, t: "30%" },
  { v: 45, t: "45%" },
];

const CARD_TIP = "铺着背景图时，面板与卡片的底色按此比例变透明，背景图可从卡片后面隐约透出；文字不透明，弹窗、提示与下拉菜单保持不透明。\n比例越高，图越明显，文字与底色的对比也越低。";
const CARD_OFF = "选择背景图后可调整";

const TOGGLES = [
  {
    k: "heart",
    t: "首页爱心跳动",
    tip: "首页字标右侧像素爱心每 4.2 秒跳动一次（悬停时暂停）；关闭后保持静止，不会隐藏",
    read: () => { try { return localStorage.getItem("amh_heart_hop") !== "0"; } catch { return true; } },
    write: on => { try { if (on) localStorage.removeItem("amh_heart_hop"); else localStorage.setItem("amh_heart_hop", "0"); } catch {} },
  },
  {
    k: "label",
    t: "首页显示「点击赞赏」标签",
    tip: "显示像素爱心右上方的「点击赞赏」标签；点击标签上的 × 将同步关闭此项，需要时可在此重新开启",
    read: () => { try { return localStorage.getItem("amh_donate_tip_off") !== "1"; } catch { return true; } },
    write: on => { try { if (on) localStorage.removeItem("amh_donate_tip_off"); else localStorage.setItem("amh_donate_tip_off", "1"); } catch {} },
  },
  {
    k: "ai",
    t: "底部导航显示 AI 助手",
    tip: "关闭后隐藏底部导航中的 AI 助手入口，需要时可在此重新开启",
    read: () => { try { return localStorage.getItem("amh_dock_ai") !== "0"; } catch { return true; } },
    write: (on, ctx) => {
      if (ctx.shell && typeof ctx.shell.setDockAIPref === "function") ctx.shell.setDockAIPref(on);
      else { try { if (on) localStorage.removeItem("amh_dock_ai"); else localStorage.setItem("amh_dock_ai", "0"); } catch {} }
    },
  },
];

const htmlEl = document.documentElement;
const sysLight = () => matchMedia("(prefers-color-scheme: light)").matches;

function readAppearance() {
  const d = htmlEl.dataset;
  return {
    mode: d.themePref || "auto",
    scheme: d.scheme || "craft",
    accent: d.accent || "auto",
  };
}

function glide(hl, x, y, w, hVal, animate) {
  if (!hl) return;
  const noAnim = !animate || reduced();
  if (noAnim) hl.style.transition = "none";
  hl.style.transform = `translate(${x}px, ${y}px)`;
  if (w != null) hl.style.width = `${w}px`;
  if (hVal != null) hl.style.height = `${hVal}px`;
  if (noAnim) {
    void hl.offsetWidth;
    hl.style.transition = "";
  }
}

export function mount(ctx) {
  const ap = readAppearance();
  let wp = getWallpaperState();
  let uploading = false;

  const root = h("div", { class: "sa" });

  // ---- 左栏：主题模式、配色方案、强调色 ----
  const modeGl = h("i", { class: "sa-sgl sa-glide", "aria-hidden": "true" });
  const modeSeg = h("div", { class: "sa-seg", role: "radiogroup", "aria-label": "主题模式" }, modeGl);
  const modeBtns = MODES.map(m => {
    const on = ap.mode === m.v;
    const b = h("button", {
      type: "button",
      role: "radio",
      class: on ? "is-on" : "",
      "data-mode": m.v,
      "aria-checked": String(on),
      "data-tip": m.tip || undefined,
    }, h("span", { html: icon(m.ic) }).firstElementChild, m.t);
    modeSeg.append(b);
    return b;
  });

  const schemeHl = h("i", { class: "sa-shl sa-glide", "aria-hidden": "true" });
  const schemeGrid = h("div", { class: "sa-schemes", role: "radiogroup", "aria-label": "配色方案" }, schemeHl);
  const curTheme = () => htmlEl.dataset.theme || "dark";
  const schemeBtns = SCHEMES.map(s => {
    const on = ap.scheme === s.id;
    const pv = h("span", {
      class: "sa-pv",
      "data-scheme": s.id,
      "data-theme": curTheme(),
      "data-accent": ap.accent,
      "aria-hidden": "true",
      html: `<span class="sa-pp"><span class="sa-pl"></span><span class="sa-pl is-s"></span><span class="sa-pb"></span></span><span class="sa-pc"><span></span><span></span><span></span></span>`,
    });
    const b = h("button", {
      type: "button",
      role: "radio",
      class: "sa-sc" + (on ? " is-on" : ""),
      "data-pick": s.id,
      "aria-checked": String(on),
      "data-tip": s.desc,
    }, pv, h("span", { class: "sa-sn", text: s.name }));
    schemeGrid.append(b);
    return b;
  });

  const accRing = h("i", { class: "sa-ring sa-glide", "aria-hidden": "true" });
  const accBox = h("div", { class: "sa-acc", role: "radiogroup", "aria-label": "强调色" }, accRing);
  const accAuto = h("button", {
    type: "button",
    role: "radio",
    class: "sa-auto" + (ap.accent === "auto" ? " is-on" : ""),
    "data-acc": "auto",
    "aria-checked": String(ap.accent === "auto"),
    text: "跟随方案",
  });
  accBox.append(accAuto);
  const accBtns = [accAuto];
  for (const c of ACCENTS) {
    const on = ap.accent === c.id;
    const sw = h("button", {
      type: "button",
      role: "radio",
      class: "sa-sw" + (on ? " is-on" : ""),
      "data-acc": c.id,
      "data-tip": c.name,
      "aria-label": c.name,
      "aria-checked": String(on),
    });
    accBox.append(sw);
    accBtns.push(sw);
  }

  const leftCol = h("section", { class: "sa-col", "aria-label": "主题与配色" },
    languagePicker && h("div", { class: "sa-f" }, h("div", { class: "sa-lb", text: tr("lang.title", "语言") }), languagePicker({ align: "left" })),
    h("div", { class: "sa-f" }, h("div", { class: "sa-lb" }, h("span", { text: "主题模式" })), modeSeg),
    h("div", { class: "sa-f" }, h("div", { class: "sa-lb" }, h("span", { "data-tip": "选择后立即应用到整个界面", text: "配色方案" })), schemeGrid),
    h("div", { class: "sa-f" }, h("div", { class: "sa-lb" }, h("span", { "data-tip": "按钮、选中项与链接使用的颜色；默认跟随配色方案", text: "强调色" })), accBox),
  );

  // ---- 右栏：背景图、卡片透明度、三个开关 ----
  const fileInput = h("input", {
    type: "file",
    accept: "image/png,image/jpeg,image/webp,image/gif,image/bmp,image/avif,image/*",
    class: "k-sr",
    tabindex: "-1",
    "aria-hidden": "true",
  });

  const bgBox = h("div", {
    class: "sa-bg" + (wp.name ? "" : " is-none"),
    role: "button",
    tabindex: "0",
    "data-sa": "bg",
    "aria-label": wp.name ? "更换背景图…" : "选择背景图…",
  });

  const cardGl = h("i", { class: "sa-sgl sa-glide", "aria-hidden": "true" });
  const cardSeg = h("div", { class: "sa-seg", role: "radiogroup", "aria-label": "卡片透明度" }, cardGl);
  const cardBtns = CARDS.map(c => {
    const on = wp.alpha === c.v;
    const b = h("button", {
      type: "button",
      role: "radio",
      class: on ? "is-on" : "",
      "data-card": String(c.v),
      "aria-checked": String(on),
      text: c.t,
    });
    cardSeg.append(b);
    return b;
  });
  const cardField = h("div", { class: "sa-f sa-cardf" },
    h("div", { class: "sa-lb" }, h("span", { "data-tip": CARD_TIP, text: "卡片透明度" })),
    cardSeg,
  );

  const tgsWrap = h("div", { class: "sa-tgs" });
  TOGGLES.forEach((g, idx) => {
    if (idx === 2) tgsWrap.append(h("i", { class: "sa-hr", "aria-hidden": "true" }));
    const sw = createSwitch({
      label: g.t,
      tip: g.tip,
      checked: g.read(),
      onChange: on => { g.write(on, ctx); },
    });
    sw.btn.dataset.tg = g.k;
    tgsWrap.append(h("div", { class: "sa-tg-row" }, sw.el));
  });

  const rightCol = h("section", { class: "sa-col sa-side", "aria-label": "背景图与界面显示" },
    h("div", { class: "sa-f" }, h("div", { class: "sa-lb" }, h("span", { text: "背景图" })), bgBox, fileInput),
    cardField,
    tgsWrap,
  );

  root.append(leftCol, rightCol);
  ctx.el.replaceChildren(root);

  // ---- 局域网禁用背景图上传（Linux 远程管理员可管理） ----
  let canManage = !appInfo.value || (appInfo.value.canManage ?? appInfo.value.local) !== false;
  function syncLocalBg() {
    if (!canManage) {
      setHold(bgBox, localOnly("background"));
      bgBox.tabIndex = -1;
    } else {
      setHold(bgBox, "");
      bgBox.tabIndex = 0;
      setTip(bgBox, wp.name ? `${wp.name}\n点击更换背景图` : "");
    }
  }
  ctx.sub(appInfo, info => {
    canManage = !info || (info.canManage ?? info.local) !== false;
    syncLocalBg();
  });

  // ---- 背景图框渲染与逐项过渡 ----
  let bgTok = 0;
  function paintBgBox(animate) {
    const tok = ++bgTok;
    const renderInner = () => {
      if (tok !== bgTok || !bgBox.isConnected) return;
      bgBox.classList.toggle("is-none", !wp.name);
      bgBox.setAttribute("aria-label", wp.name ? "更换背景图…" : "选择背景图…");
      if (wp.name) {
        const imgLayer = h("span", { class: "sa-bgi" });
        imgLayer.style.backgroundImage = `url("${wallpaperUrl(wp.name)}")`;
        const rmBtn = h("button", {
          type: "button",
          class: "sa-bgx",
          "data-sa": "bgx",
          "data-tip": "移除背景图",
          "aria-label": "移除背景图",
          html: icon("x"),
        });
        bgBox.replaceChildren(imgLayer, rmBtn);
      } else {
        bgBox.replaceChildren(
          h("span", { class: "sa-bge" },
            h("span", { html: icon("image") }).firstElementChild,
            h("span", { class: "sa-bgb", text: uploading ? "正在上传…" : "选择背景图…" }),
          ),
        );
      }
      syncLocalBg();
      if (animate && !reduced()) {
        [...bgBox.children].forEach((kid, i) => {
          play(kid, [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], {
            dur: "--dur-in",
            delay: i * 22,
            ease: "--ease-out",
            fill: "backwards",
          });
        });
      }
    };

    if (!animate || reduced() || !bgBox.children.length) {
      renderInner();
      return;
    }
    const kids = [...bgBox.children];
    Promise.all(kids.map(k => play(k, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], {
      dur: "--dur-out",
      ease: "--ease-in",
      fill: "forwards",
    }))).then(renderInner);
  }

  function paintCardState() {
    const has = !!wp.name;
    cardField.classList.toggle("is-off", !has);
    setTip(cardField, has ? "" : CARD_OFF);
    if (has) {
      setHold(cardSeg, "");
    } else {
      setHold(cardSeg, CARD_OFF, { target: bgBox });
    }
    for (const b of cardBtns) {
      const on = Number(b.dataset.card) === wp.alpha;
      b.classList.toggle("is-on", on);
      b.setAttribute("aria-checked", String(on));
      if (has) b.removeAttribute("tabindex");
      else b.tabIndex = -1;
    }
  }

  // ---- 滑块定位（兼容 zoom 整页缩放） ----
  function relRect(box, item) {
    const k = zoomK();
    const bb = box.getBoundingClientRect();
    const ib = item.getBoundingClientRect();
    return {
      x: (ib.left - bb.left) / k - box.clientLeft,
      y: (ib.top - bb.top) / k - box.clientTop,
      w: ib.width / k,
      h: ib.height / k,
    };
  }
  function placeSeg(seg, gl, animate) {
    const on = seg.querySelector("button.is-on");
    if (!on || !seg.offsetWidth) return;
    const r = relRect(seg, on);
    glide(gl, r.x, 0, r.w, null, animate);
  }
  function placeCardGrid(animate) {
    const on = schemeGrid.querySelector(".sa-sc.is-on");
    if (!on || !schemeGrid.offsetWidth) return;
    const r = relRect(schemeGrid, on);
    glide(schemeHl, r.x, r.y, r.w, r.h, animate);
  }
  function placeRing(animate) {
    const on = accBox.querySelector(".is-on");
    if (!on || !accBox.offsetWidth) return;
    const r = relRect(accBox, on);
    glide(accRing, r.x - 4, 0, r.w + 8, null, animate);
  }
  function placeAll(animate) {
    placeSeg(modeSeg, modeGl, animate);
    placeSeg(cardSeg, cardGl, animate);
    placeCardGrid(animate);
    placeRing(animate);
  }

  // ---- 应用主题 / 方案 / 强调色 ----
  function paintPreviews(key, val) {
    schemeGrid.querySelectorAll(".sa-pv").forEach(p => {
      if (p.dataset[key] !== val) p.dataset[key] = val;
    });
  }
  function saveAppearance() {
    try {
      localStorage.setItem("amh_theme", ap.mode);
      localStorage.setItem("amh_scheme", ap.scheme);
      localStorage.setItem("amh_accent", ap.accent);
    } catch { /* 存储受限 */ }
  }
  function applyMode(next) {
    ap.mode = next;
    const t = next === "auto" ? (sysLight() ? "light" : "dark") : next;
    instant(() => {
      htmlEl.dataset.themePref = next;
      htmlEl.dataset.theme = t;
    });
    paintPreviews("theme", t);
    saveAppearance();
    host.reportBg();
  }
  function applyScheme(next) {
    ap.scheme = next;
    instant(() => { htmlEl.dataset.scheme = next; });
    saveAppearance();
    host.reportBg();
  }
  function applyAccent(next) {
    ap.accent = next;
    instant(() => { htmlEl.dataset.accent = next; });
    paintPreviews("accent", next);
    saveAppearance();
    host.reportBg();
  }

  const pickOn = (list, pred) => {
    for (const el of list) {
      const on = pred(el);
      el.classList.toggle("is-on", on);
      el.setAttribute("aria-checked", String(on));
    }
  };

  // ---- 事件监听 ----
  modeSeg.addEventListener("click", e => {
    const b = e.target.closest("[data-mode]");
    if (!b || b.dataset.mode === ap.mode) return;
    pickOn(modeBtns, x => x === b);
    placeSeg(modeSeg, modeGl, true);
    applyMode(b.dataset.mode);
  });

  schemeGrid.addEventListener("click", e => {
    const b = e.target.closest("[data-pick]");
    if (!b || b.dataset.pick === ap.scheme) return;
    pickOn(schemeBtns, x => x === b);
    placeCardGrid(true);
    applyScheme(b.dataset.pick);
  });

  accBox.addEventListener("click", e => {
    const b = e.target.closest("[data-acc]");
    if (!b || b.dataset.acc === ap.accent) return;
    pickOn(accBtns, x => x === b);
    placeRing(true);
    applyAccent(b.dataset.acc);
  });

  cardSeg.addEventListener("click", e => {
    if (!wp.name) return;
    const b = e.target.closest("[data-card]");
    if (!b) return;
    const v = Number(b.dataset.card);
    if (v === wp.alpha) return;
    setCardAlpha(v);
    wp = getWallpaperState();
    pickOn(cardBtns, x => Number(x.dataset.card) === wp.alpha);
    placeSeg(cardSeg, cardGl, true);
  });

  bgBox.addEventListener("click", e => {
    if (!canManage || uploading) return;
    if (e.target.closest('[data-sa="bgx"]')) {
      e.stopPropagation();
      ctx.run(async () => {
        await clearWallpaper({ deleteFile: true });
      });
      return;
    }
    fileInput.value = "";
    fileInput.click();
  });

  bgBox.addEventListener("keydown", e => {
    if ((e.key === "Enter" || e.key === " ") && e.target === bgBox && canManage && !uploading) {
      e.preventDefault();
      fileInput.value = "";
      fileInput.click();
    }
  });

  fileInput.addEventListener("change", () => {
    const file = fileInput.files && fileInput.files[0];
    if (!file || uploading) return;
    uploading = true;
    if (!wp.name) paintBgBox(false);
    ctx.run(async () => {
      try {
        const prevWp = getWallpaperState();
        const fd = new FormData();
        fd.append("file", file, file.name);
        const res = await ctx.api.upload("/api/bg", fd);
        const name = (res && res.name) || "";
        if (!name) throw new Error("服务器未返回背景图文件名");
        setWallpaper(name, { uploaded: true, skipProbe: true });
        // 清理上一张由本界面上传的旧背景图，避免 bg/ 残留删不掉的文件；手动放入的不删，失败不打扰
        if (prevWp && prevWp.uploaded && prevWp.name && prevWp.name !== name) {
          ctx.api.del(`/api/bg/${encodeURIComponent(prevWp.name)}`).catch(() => {});
        }
      } catch (err) {
        toastErr("无法设置背景图", err);
      } finally {
        uploading = false;
        wp = getWallpaperState();
        if (bgBox.isConnected) {
          paintBgBox(false);
          paintCardState();
          placeSeg(cardSeg, cardGl, false);
        }
      }
    });
  });

  const unsubWp = subscribeWallpaper(next => {
    const changedBg = next.name !== wp.name;
    wp = next;
    if (!bgBox.isConnected) return;
    if (changedBg) paintBgBox(true);
    paintCardState();
    placeSeg(cardSeg, cardGl, false);
  });

  const mql = matchMedia("(prefers-color-scheme: light)");
  ctx.on(mql, "change", () => {
    if (ap.mode === "auto") paintPreviews("theme", curTheme());
  });
  ctx.on(window, "resize", () => placeAll(false));

  paintBgBox(false);
  paintCardState();
  requestAnimationFrame(() => { if (root.isConnected) placeAll(false); });
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(() => { if (root.isConnected) placeAll(false); });
  }

  return {
    unmount() {
      unsubWp();
    },
  };
}
