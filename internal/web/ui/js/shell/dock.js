// 底部导航胶囊与向导底栏（MASTER 第 4.2、5、6 节，草图 home.html 的 .cap 和 wizard.html 的 .wnav）。
// 胶囊：52 高、离底 18、半透明外壳内边距 5、每项 40 的圆只放图标、间距 4、字在胶囊上方悬停提示里；
// 顺序主页、工具箱、资讯、设置、AI 助手、新建（固定最右、唯一实心强调色）。
// 进向导、导入时页面经 ctx.shell 让胶囊沉下去，左下「上一步」、正中步骤小点、右下「下一步 / 创建服务器」浮上来；
// 换字和换步的宽度按整像素补间（MASTER 第 5 节）。页面离开时（.pg 被路由标上 inert 或移出 DOM）外壳自动复原：
// 向导底栏马上收起，胶囊等新页装上、确认它不是向导以后才浮回来。

import { appInfo } from "../core/data.js";
import { esc, h, tr } from "../core/dom.js";
import { SHARED } from "../core/env.js";
import { cancelTween, cancelTweens, easeFn, ms, play, reduced, tweenPx } from "../core/motion.js";
import { loadNews, watchUnread } from "../core/news.js";
import { current } from "../core/router.js";
import { icon } from "../lib/icons.js";

// 整像素补间（tweenPx、easeFn）在 core/motion.js：引导页底下的主键换字时也用它

// ---------- 地址匹配 ----------

function hashPath() {
  const segs = String(location.hash || "").replace(/^#/, "").split("/").filter(Boolean);
  return "/" + segs.join("/");
}

function activeKeyOf(path) {
  if (path === "/toolbox" || path.startsWith("/toolbox/")) return "toolbox";
  if (path === "/news") return "news";
  if (path === "/settings" || path.startsWith("/settings/")) return "settings";
  if (path === "/new" || path.startsWith("/import/")) return "new";
  if (path === "/" || path.startsWith("/inst/")) return "home";
  return "";
}

// ---------- 外壳挂载 ----------

const freshWizard = () => ({
  back: { label: "上一步", icon: true, hidden: false, disabled: false, why: "", onClick: null },
  next: { label: "下一步", icon: true, hidden: false, disabled: false, why: "", onClick: null },
  steps: null,
});

/**
 * 装底部导航胶囊和向导底栏，返回交给 router.start({ shell }) 的 ctx.shell 对象。
 * 参数：{ dock, wnav, pages }（分别对应 #dock、#wnav、#pages）。
 */
export function mountDock({ dock, wnav, pages }) {
  const img = name => SHARED + "img/" + name;

  // 胶囊按钮不用 data-tip（避免与全局共用悬停提示重复弹出），自带 .dock-tip 浮在胶囊正上方
  const tipNode = text => h("span", { class: "dock-tip", "aria-hidden": "true", text });
  const navLink = (key, href, label, tip, cls, content) => h("a", {
    class: "dock-item" + (cls ? " " + cls : ""),
    href,
    "data-dock": key,
    "aria-label": label,
  }, content, tipNode(tip));

  const homeLogo = h("img", {
    class: "dock-logo",
    alt: "",
    width: 20,
    height: 20,
    draggable: "false",
    src: img("logo-20.png"),
    srcset: `${img("logo-20.png")} 1x, ${img("logo-24.png")} 1.25x, ${img("logo-32.png")} 1.5x, ${img("logo-48.png")} 2x`,
  });
  const icWrap = name => h("span", { class: "dock-ic", "aria-hidden": "true", html: icon(name) });

  let aiHandler = null;
  const aiBtn = h("button", {
    type: "button",
    class: "dock-item dock-ai",
    "data-dock": "ai",
    "aria-label": tr("nav.assistant", "AI 助手"),
    "aria-expanded": "false",
    onclick: () => { if (typeof aiHandler === "function") aiHandler(); },
  }, icWrap("sparkle"), tipNode(tr("nav.assistantTip", "AI 助手")));

  const items = {
    home: navLink("home", "#/", tr("nav.home", "服务器（主页）"), tr("nav.homeShort", "服务器"), "dock-home", homeLogo),
    toolbox: navLink("toolbox", "#/toolbox", tr("nav.toolbox", "工具箱"), tr("nav.toolboxTip", "工具箱"), "", icWrap("toolbox")),
    news: navLink("news", "#/news", tr("nav.news", "资讯"), tr("nav.newsTip", "资讯"), "", icWrap("news")),
    settings: navLink("settings", "#/settings/tunnels", tr("nav.settings", "设置"), tr("nav.settingsTip", "设置"), "", icWrap("gear")),
    ai: aiBtn,
    new: navLink("new", "#/new", tr("nav.create", "新建服务器"), tr("nav.createTip", "新建服务器"), "dock-new", icWrap("plus")),
  };

  dock.classList.add("dock");
  dock.replaceChildren(items.home, items.toolbox, items.news, items.settings, items.ai, items.new);
  dock.hidden = false;

  // ---- 跟随当前地址高亮 ----
  let seenRoute = false;
  let activeOverride = null; // { path, key }：任务页等动态按来源决定胶囊高亮，换页自动失效
  const syncActive = () => {
    const c = current();
    if (c) seenRoute = true;
    else if (seenRoute) return; // 换页淡出途中 cur 暂时为空，等新页挂上再切高亮，避免闪一下
    const curPath = c ? c.path : hashPath();
    if (activeOverride && activeOverride.path !== curPath) activeOverride = null;
    const key = activeOverride ? activeOverride.key : activeKeyOf(curPath);
    for (const k of ["home", "toolbox", "news", "settings", "new"]) {
      const el = items[k];
      const on = k === key;
      el.classList.toggle("on", on);
      if (on) el.setAttribute("aria-current", "page");
      else el.removeAttribute("aria-current");
    }
  };
  const setDockActive = key => {
    const c = current();
    const curPath = c ? c.path : hashPath();
    activeOverride = key === null || key === undefined ? null : { path: curPath, key: String(key) };
    syncActive();
  };
  syncActive();

  // ---- AI 助手显隐（外观偏好 amh_dock_ai 与后端 aiDisabled 共同生效；保留 setAIVisible 供测试直接切换） ----
  let aiPref = true;
  try { aiPref = localStorage.getItem("amh_dock_ai") !== "0"; } catch { /* 存储不可用 */ }
  let aiBackendOn = true;
  let aiPending = false; // 没连服务商也可能有外部 AI 的操作等着确认，这时要有地方点进去
  const syncAIVisible = () => {
    aiBtn.hidden = !(aiPref && (aiBackendOn || aiPending));
  };
  const setAIPending = on => {
    if (aiPending === !!on) return;
    aiPending = !!on;
    syncAIVisible();
  };
  const setAIVisible = visible => {
    aiBackendOn = !!visible;
    aiBtn.hidden = !visible;
  };
  const setDockAIPref = on => {
    aiPref = !!on;
    try {
      if (aiPref) localStorage.removeItem("amh_dock_ai");
      else localStorage.setItem("amh_dock_ai", "0");
    } catch { /* 存储不可用 */ }
    syncAIVisible();
  };
  const setAIActive = active => {
    const on = !!active;
    aiBtn.classList.toggle("on", on);
    aiBtn.setAttribute("aria-expanded", String(on));
  };
  syncAIVisible();
  appInfo.subscribe(info => {
    const cfg = info && info.config;
    if (!cfg || typeof cfg !== "object") return;
    if (typeof cfg.aiDisabled === "boolean") aiBackendOn = !cfg.aiDisabled;
    else if (typeof cfg.aiEnabled === "boolean") aiBackendOn = cfg.aiEnabled;
    else if (typeof cfg.aiAssistant === "boolean") aiBackendOn = cfg.aiAssistant;
    syncAIVisible();
  });

  // ---- 「资讯」上的新内容小点：有没看过的条目时出 ----
  const newsDot = h("i", { class: "dock-dot", "aria-hidden": "true" });
  items.news.append(newsDot);
  watchUnread(on => {
    newsDot.hidden = !on;
    items.news.setAttribute("aria-label", on ? tr("nav.unread", "资讯，有新内容") : tr("nav.newsRead", "资讯"));
  });
  // 等程序信息到了再取：局域网里没登录时发出去只会回 401。取不到不出声，打开资讯页时会再取、在那里说
  let newsAsked = false;
  appInfo.subscribe(info => {
    if (!info || newsAsked) return;
    newsAsked = true;
    loadNews().catch(() => {});
  });

  // ---- 向导底栏（#wnav）：左下「上一步」、正中步骤小点、右下「下一步 / 创建服务器」 ----
  let wizardOn = false;
  let state = freshWizard();
  let hideTimer = 0;
  let nextTok = 0;
  let ownerPage = null; // 让胶囊沉下去的那个 .pg，它一离开就自动复原
  let risePending = false; // ownerPage 已经离开、新页还没装上：胶囊先沉着

  const backBtn = h("button", {
    type: "button",
    class: "wbtn wbtn-back",
    onclick: () => {
      if (wizardOn && typeof state.back.onClick === "function") {
        state.back.onClick({ disabled: !!state.back.disabled });
      }
    },
  });
  const dotsEl = h("div", { class: "wnav-dots", role: "group", "aria-label": tr("nav.steps", "步骤进度"), hidden: true });
  const nextBtn = h("button", {
    type: "button",
    class: "wbtn wbtn-next",
    onclick: () => {
      if (wizardOn && typeof state.next.onClick === "function") {
        state.next.onClick({ disabled: !!state.next.disabled });
      }
    },
  });

  wnav.classList.add("wnav", "wnav-hidden");
  const bar = h("div", { class: "wnav-in" }, backBtn, dotsEl, nextBtn);
  wnav.replaceChildren(bar);
  wnav.inert = true;
  wnav.hidden = true;

  const activePage = () => (pages ? pages.querySelector(":scope > .pg:not([inert])") : null);

  function sinkDock() {
    ownerPage = activePage();
    risePending = false;
    dock.classList.add("dock-sunk");
    dock.inert = true;
  }

  function riseDock() {
    dock.classList.remove("dock-sunk");
    dock.inert = false;
    risePending = false;
    if (!wizardOn) ownerPage = null;
  }

  function applyBtnState(btn, cfg) {
    btn.hidden = !!cfg.hidden;
    if (cfg.disabled) btn.setAttribute("aria-disabled", "true");
    else btn.removeAttribute("aria-disabled");
    if (cfg.why) btn.dataset.tip = cfg.why;
    else delete btn.dataset.tip;
  }

  // 先按原来的单行排法量净距。窄屏步骤点的透明点击区也要算在内。
  // 测量前恢复单行，才能在放宽窗口、换回短按钮时收回第二行。
  function fitWizard() {
    if (!wizardOn || wnav.hidden) return;
    bar.classList.remove("wnav-wrap");
    const first = dotsEl.firstElementChild;
    if (dotsEl.hidden || !first) return;
    // 换字时主键从旧宽度补间到新宽度，途中字比按钮宽。按补间结束后的宽度判断，否则放得下的一行也会闪成两行。
    const tweened = nextBtn.style.width;
    nextBtn.style.width = "";
    const dots = dotsEl.getBoundingClientRect();
    const edge = Math.max(0, -parseFloat(getComputedStyle(first, "::before").left) || 0);
    const hit = edge * dots.width / dotsEl.offsetWidth;
    const clipped = b => b.scrollWidth > b.clientWidth + 1;
    const left = !backBtn.hidden && (backBtn.getBoundingClientRect().right > dots.left - hit || clipped(backBtn));
    const right = !nextBtn.hidden && (nextBtn.getBoundingClientRect().left < dots.right + hit || clipped(nextBtn));
    nextBtn.style.width = tweened;
    if (left || right) bar.classList.add("wnav-wrap");
  }
  // 字体加载、按钮宽度补间和步骤数改变都可能发生在首次绘制以后。
  // 分行也会改变被观察的尺寸。在通知期间同步换行会让 WebKit 丢弃同一帧的后续通知。
  let fitFrame = 0;
  const fit = new ResizeObserver(() => {
    if (!wizardOn || fitFrame) return;
    fitFrame = requestAnimationFrame(() => {
      fitFrame = 0;
      fitWizard();
    });
  });
  for (const el of [bar, dotsEl, backBtn, nextBtn]) fit.observe(el);

  function paintBack() {
    const b = state.back;
    applyBtnState(backBtn, b);
    backBtn.classList.toggle("wbtn-plain", !b.icon);
    backBtn.innerHTML = `<span class="wbtn-lbl">${b.icon ? icon("chevronRight") : ""}${esc(b.label)}</span>`;
  }

  function paintNext(immediate) {
    const n = state.next;
    applyBtnState(nextBtn, n);
    const key = `${n.label}|${n.icon ? 1 : 0}`;
    if (nextBtn.dataset.key === key) return;
    const first = !nextBtn.dataset.key || immediate;
    const tok = ++nextTok;
    nextBtn.dataset.key = key;
    const markup = `<span class="wbtn-lbl">${esc(n.label)}${n.icon ? icon("chevronRight") : ""}</span>`;
    const swap = () => {
      if (tok !== nextTok) return;
      const w0 = Math.round(nextBtn.offsetWidth);
      nextBtn.style.width = "";
      nextBtn.classList.toggle("wbtn-plain", !n.icon);
      nextBtn.innerHTML = markup;
      if (first || reduced()) return;
      const w1 = Math.round(nextBtn.offsetWidth);
      const lbl = nextBtn.querySelector(".wbtn-lbl");
      if (lbl) play(lbl, [{ opacity: 0 }, { opacity: 1 }], { dur: "--dur-in", delay: 60, ease: "--ease-out", fill: "backwards" });
      if (w0 === w1 || w0 <= 0) return;
      nextBtn.style.width = w0 + "px";
      tweenPx("nextw", ms("--dur-slide"), easeFn("--ease-slide"), e => {
        nextBtn.style.width = Math.round(w0 + (w1 - w0) * e) + "px";
      }, () => {
        if (tok === nextTok) nextBtn.style.width = "";
      });
    };
    const oldLbl = nextBtn.querySelector(".wbtn-lbl");
    if (first || !oldLbl || reduced()) {
      cancelTween("nextw");
      swap();
      return;
    }
    play(oldLbl, [{ opacity: 1 }, { opacity: 0 }], { dur: "--dur-out", ease: "--ease-in", fill: "forwards" }).then(swap);
  }

  function createDot() {
    const dot = h("button", { type: "button", class: "wnav-dot" });
    dot.addEventListener("click", () => {
      if (!wizardOn || !state.steps || typeof state.steps.onSelect !== "function") return;
      const live = [...dotsEl.querySelectorAll(".wnav-dot:not(.out)")];
      const idx = live.indexOf(dot);
      if (idx >= 0) state.steps.onSelect(idx);
    });
    return dot;
  }

  function cancelDotTweens() {
    cancelTween("dots");
    cancelTweens("dotn");
  }

  function paintDots(immediate) {
    const s = state.steps;
    if (!s || !(s.total > 0)) {
      cancelDotTweens();
      dotsEl.hidden = true;
      dotsEl.replaceChildren();
      return;
    }
    dotsEl.hidden = false;
    const want = Math.max(1, Math.floor(s.total));
    const idx = Math.max(0, Math.min(want - 1, Math.floor(s.current || 0)));
    const interactive = typeof s.onSelect === "function";

    // 停掉上一次增减的补间，把正在缩回去还没移除的点救回来
    cancelTweens("dotn");
    for (const x of dotsEl.querySelectorAll(".wnav-dot.out")) {
      x.classList.remove("out");
      x.style.cssText = "";
    }

    const existing = [...dotsEl.querySelectorAll(".wnav-dot")];
    if (immediate || existing.length === 0 || reduced()) {
      cancelTween("dots");
      dotsEl.replaceChildren();
      for (let i = 0; i < want; i++) dotsEl.append(createDot());
    } else if (existing.length !== want) {
      const setDot = (x, w) => {
        x.style.width = w + "px";
        x.style.marginLeft = (w - 8) + "px";
        x.style.opacity = String(w / 8);
      };
      for (let i = existing.length; i < want; i++) {
        const x = createDot();
        dotsEl.append(x);
        setDot(x, 0);
        tweenPx("dotn" + i, ms("--dur-in"), easeFn("--ease-slide"), e => setDot(x, Math.round(8 * e)), () => {
          x.style.cssText = "";
        });
      }
      for (let i = existing.length - 1; i >= want; i--) {
        const x = existing[i];
        x.classList.add("out");
        tweenPx("dotn" + i, ms("--dur-page-out"), easeFn("--ease-in"), e => setDot(x, 8 - Math.round(8 * e)), () => {
          if (x.classList.contains("out")) x.remove();
        });
      }
    }

    const live = [...dotsEl.querySelectorAll(".wnav-dot:not(.out)")];
    const from = live.find(x => x.classList.contains("on"));
    const to = live[idx];
    live.forEach((x, i) => {
      const on = i === idx;
      x.classList.toggle("on", on);
      x.classList.toggle("wnav-dot-pick", interactive);
      x.setAttribute("aria-label", tr("nav.position", "第 {step} 步，共 {total} 步", { step: String(i + 1), total: String(want) }));
      if (on) x.setAttribute("aria-current", "step");
      else x.removeAttribute("aria-current");
      x.tabIndex = interactive ? 0 : -1;
    });

    if (immediate || !from || !to || from === to || reduced()) {
      cancelTween("dots");
      live.forEach(x => { x.style.width = ""; });
      return;
    }
    const a = parseFloat(from.style.width) || 22;
    const b = parseFloat(to.style.width) || 8;
    tweenPx("dots", ms("--dur-slide"), easeFn("--ease-slide"), e => {
      const k = Math.round((22 - b) * e);
      to.style.width = (b + k) + "px";
      from.style.width = (a - Math.round((a - 8) * e)) + "px";
    }, () => {
      live.forEach(x => { x.style.width = ""; });
    });
  }

  // 只收起向导底栏，胶囊的沉浮由调用的地方决定
  function hideWizard() {
    const wasOn = wizardOn;
    wizardOn = false;
    state = freshWizard();
    ownerPage = null;
    nextTok++;
    cancelTween("nextw");
    cancelDotTweens();
    nextBtn.style.width = "";
    delete nextBtn.dataset.key;
    delete nextBtn.dataset.tip;
    delete backBtn.dataset.tip;
    wnav.classList.add("wnav-hidden");
    wnav.inert = true;
    clearTimeout(hideTimer);
    if (wasOn) {
      const wait = reduced() ? 0 : ms("--dur-slide");
      hideTimer = setTimeout(() => {
        if (!wizardOn) {
          wnav.hidden = true;
          dotsEl.replaceChildren();
        }
      }, wait);
    } else {
      wnav.hidden = true;
    }
  }

  function clearWizard() {
    hideWizard();
    riseDock();
  }

  function setWizard(opts) {
    if (!opts) {
      clearWizard();
      return;
    }
    const entering = !wizardOn;
    if (entering) {
      state = freshWizard();
      delete nextBtn.dataset.key;
      nextBtn.style.width = "";
    }
    clearTimeout(hideTimer);
    wizardOn = true;
    sinkDock();

    if (opts.back === false) state.back.hidden = true;
    else if (opts.back && typeof opts.back === "object") state.back = { ...state.back, ...opts.back };
    if (typeof opts.onBack === "function") state.back.onClick = opts.onBack;

    if (opts.next === false) state.next.hidden = true;
    else if (opts.next && typeof opts.next === "object") state.next = { ...state.next, ...opts.next };
    if (typeof opts.onNext === "function") state.next.onClick = opts.onNext;

    if ("steps" in opts) {
      state.steps = opts.steps && typeof opts.steps === "object" ? { ...opts.steps } : null;
    }

    if (entering) {
      wnav.hidden = false;
      wnav.inert = false;
      paintBack();
      paintNext(true);
      paintDots(true);
      if (reduced()) {
        wnav.classList.remove("wnav-hidden");
      } else {
        wnav.classList.add("wnav-hidden");
        void wnav.offsetWidth;
        requestAnimationFrame(() => { if (wizardOn) wnav.classList.remove("wnav-hidden"); });
      }
    } else {
      paintBack();
      paintNext(false);
      paintDots(false);
    }
    fitWizard();
  }

  // ---- 观测路由换页（不改 js/core/router.js）：同步高亮 + 离开页面自动复原外壳 ----
  if (pages) {
    const mo = new MutationObserver(() => {
      if (ownerPage && (!ownerPage.isConnected || ownerPage.inert)) {
        if (wizardOn) hideWizard();
        ownerPage = null;
        risePending = true;
      }
      // 旧页淡出、新页加载期间不知道下一页是不是向导。这时浮起胶囊，向导之间切换时它会闪现，而且点得到。
      // 向导页在 mount 里同步调 setWizard，路由装完新页才轮到这里：还在等的，就是新页没有让胶囊沉下去。
      if (risePending && activePage()) riseDock();
      syncActive();
    });
    mo.observe(pages, { childList: true, subtree: true, attributes: true, attributeFilter: ["inert"] });
  }
  addEventListener("hashchange", syncActive);
  addEventListener("popstate", syncActive);
  if (window.navigation && typeof window.navigation.addEventListener === "function") {
    window.navigation.addEventListener("currententrychange", () => queueMicrotask(syncActive));
  }

  const shell = {
    sinkDock,
    riseDock,
    setWizard,
    clearWizard,
    setDockActive,
    setAIVisible,
    setDockAIPref,
    setAIActive,
    setAIPending,
    onAI(fn) {
      aiHandler = typeof fn === "function" ? fn : null;
      return () => { if (aiHandler === fn) aiHandler = null; };
    },
  };
  return shell;
}
