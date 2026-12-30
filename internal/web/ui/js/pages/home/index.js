// 新界面首页入口（#/）：三态与 3 秒轮询防抖重绘、空首页、方案 D 页头与赞赏、顶部提示胶囊、概览条与搜索、大卡与「其他」区。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h, tr, trNodes, zoomK } from "../../core/dom.js";
import { SHARED } from "../../core/env.js";
import { ms, reduced } from "../../core/motion.js";
import { publicHostInfo } from "../../core/public-host.js";
import * as router from "../../core/router.js";
import { closeMenu } from "../../kit/menu.js";
import { attachRail } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { errorState, skeletonCard } from "../../kit/states.js";
import { setTip } from "../../kit/tip.js";
import { icon } from "../../lib/icons.js";
import { svg as wordmarkSvg } from "../../lib/wordmark.js";
import { createCardActions, partitionInstances } from "./cards.js";
import { styles as voiceStyles } from "../../parts/voice-setup.js";
import { createNotices } from "./notices.js";
import { createSponsor } from "./sponsor.js";
import { getMode, setMode } from "./util.js";
import { getPins, pickLanIP, readStorage, togglePin, writeStorage } from "../../parts/inst-util.js";

export const packs = ["home", "detail", "install"];
export const styles = ["pages/home.css", ...voiceStyles];

// 原文和译文中数量的位置不同，仅更新发生变化的文本节点。
function countChip(running = false) {
  const before = document.createTextNode("");
  const value = h("b");
  const after = document.createTextNode("");
  const el = h("div", { class: running ? "hm-chip is-ok" : "hm-chip" },
    running ? h("span", { class: "hm-chip-dot", "aria-hidden": "true" }) : null,
    before, value, after);
  return {
    el,
    update([prefix, number, suffix]) {
      if (before.data !== prefix) before.data = prefix;
      if (value.textContent !== number) value.textContent = number;
      if (after.data !== suffix) after.data = suffix;
    },
  };
}

const DONATE_TIP_OFF_KEY = "amh_donate_tip_off";
const HEART_HOP_KEY = "amh_heart_hop";

// 大卡和窄屏小块的名称最多两行，宽屏小块一行，显示不全的把全文放进悬停提示。
// 尺寸或字体发生变化时重新按一行操作栏的可用宽度计算。
function fitCards(page) {
  for (const el of page.querySelectorAll(".hm-lc-nm, a.hm-rc-nm")) {
    el.classList.toggle("is-long", el.clientHeight > parseFloat(getComputedStyle(el).lineHeight) + 1);
    setTip(el, el.scrollHeight > el.clientHeight + 1 || el.scrollWidth > el.clientWidth + 1 ? el.textContent : "");
  }
  const bars = [...page.querySelectorAll(".hm-acts, .hm-stats, .hm-steps")];
  for (const bar of bars) bar.classList.remove("is-wrap");
  const wrap = bars.filter(bar => {
    if (!bar.clientWidth) return false;
    if (bar.classList.contains("hm-steps")) return bar.clientHeight > parseFloat(getComputedStyle(bar).lineHeight) + 1;
    if (bar.classList.contains("hm-stats")) {
      // scrollWidth 是整数。文字只比格子宽出不到 1 px 时它看不出来，样式却已经把末尾换成省略号，所以按小数宽度比较。
      return [...bar.querySelectorAll(".hm-stats-k, .hm-stats-v")].some(el => {
        const range = document.createRange();
        range.selectNodeContents(el);
        return range.getBoundingClientRect().width > el.getBoundingClientRect().width + 0.05 ||
          el.clientHeight > parseFloat(getComputedStyle(el).lineHeight) * 1.5;
      });
    }
    return [...bar.querySelectorAll(".hm-stbr, .hm-act-btn")].some(el => {
      const range = document.createRange();
      range.selectNodeContents(el);
      const content = range.getBoundingClientRect();
      const rect = el.getBoundingClientRect();
      return content.width > rect.width + 1;
    });
  });
  for (const bar of wrap) bar.classList.add("is-wrap");
}

export function mount(ctx) {
  const page = h("div", { class: "hm-page" });
  ctx.el.replaceChildren(page);

  let viewKind = "loading"; // "loading" | "error" | "empty" | "ready"
  let instances = [];
  let duplicates = [];
  let broken = [];
  let tasks = [];
  let leftovers = [];
  let tunnels = [];
  let local = true;
  let configBroken = (appInfo.value && appInfo.value.configBroken) || null; // 这次启动时 config.json 读不出来（提示胶囊里一条）
  let unseenAuthAlerts = Number(appInfo.value && appInfo.value.unseenAuthAlerts) || 0;
  let weakPassword = !!(appInfo.value && appInfo.value.weakPassword);
  let lanIP = pickLanIP(appInfo.value && appInfo.value.ips);
  let lastPub = JSON.stringify(publicHostInfo());
  const modes = {
    recent: { title: tr("home.recent", "最近游玩"), label: tr("home.last", "最近启动"), icon: "clock" },
    hours: { title: tr("home.longest", "游玩最久"), label: tr("home.duration", "游玩时长"), icon: "bolt" },
    pin: { title: tr("home.favorites", "我的收藏"), label: tr("home.pinned", "收藏"), icon: "star" },
  };
  let mode = getMode();
  let pins = getPins();
  let query = "";
  let firstLoaded = false;

  // 各区域签名：轮询数据不变时绝不触碰 DOM
  let lastViewKey = "";
  let lastNoticesSig = "";
  let lastStatsSig = "";
  // 两排卡片按服务器名记着节点：结构签名不变的复用、只改会变的字（cards.js 的 _sig / _patch），不整排重建
  let bigCache = new Map();
  let smallCache = new Map();

  // 常驻节点引用（正常态视图复用，避免重绘破坏搜索框焦点与轨道滚动位置）
  let readyNodes = null;
  let segCtrl = null;
  let topRail = null;
  let restRail = null;
  let tipCallDismissed = readStorage(DONATE_TIP_OFF_KEY, "") === "1";

  let sponsorOpen = false;
  let noticesOpen = false;

  function syncOverlayMask() {
    if (readyNodes && readyNodes.hd) {
      readyNodes.hd.classList.toggle("is-overlay-open", sponsorOpen || noticesOpen);
    }
  }

  const sponsor = createSponsor(ctx, {
    onToggle: open => {
      sponsorOpen = open;
      syncOverlayMask();
    },
  });

  const notices = createNotices(ctx, {
    onRefresh: () => fetchAll(),
    onToggle: open => {
      noticesOpen = open;
      syncOverlayMask();
    },
  });

  const actions = createCardActions(ctx, {
    onRefresh: () => fetchAll(),
    onTogglePin: name => {
      pins = togglePin(name);
      paint();
    },
  });

  const cardChanges = new MutationObserver(() => fitCards(page));
  // 调整会改变卡片自身的高度，等下一帧再做，避免在同一轮尺寸通知中再次触发观察器。
  let fitFrame = 0;
  const cardWidths = new ResizeObserver(() => {
    if (!fitFrame) fitFrame = requestAnimationFrame(() => { fitFrame = 0; fitCards(page); });
  });

  function destroyReadyShell() {
    cardChanges.disconnect();
    cardWidths.disconnect();
    cancelAnimationFrame(fitFrame);
    fitFrame = 0;
    if (segCtrl) { segCtrl.destroy(); segCtrl = null; }
    if (topRail) { topRail.destroy(); topRail = null; }
    if (restRail) { restRail.destroy(); restRail = null; }
    readyNodes = null;
    lastStatsSig = "";
    bigCache = new Map();
    smallCache = new Map();
  }

  /**
   * 把 track 里的卡片摆成 items 的样子：签名没变的节点原样留着（经 _patch 改会变的字），变了的才换掉这一张，
   * 已经在对的位置上的不挪（挪动会让里面的焦点丢掉）。返回有没有增删或挪动，有才重算长排的箭头。
   */
  function reconcile(track, items, cache) {
    let changed = false;
    const next = new Map();
    const els = items.map(it => {
      let el = cache.get(it.key);
      if (el && el._sig === it.sig) {
        if (el._patch) el._patch(it.data, it.opts);
      } else {
        el = it.build();
        el._sig = it.sig;
        changed = true;
      }
      next.set(it.key, el);
      return el;
    });
    for (const [key, el] of cache) {
      if (next.get(key) !== el) {
        // 这张卡上的「···」菜单还开着（锚点在它里面）：卡没了菜单跟着收，不留一个挂空的菜单
        if (el.querySelector(".is-open[aria-expanded=\"true\"]")) closeMenu({ instant: true });
        el.remove();
        changed = true;
      }
    }
    els.forEach((el, idx) => {
      const at = track.children[idx];
      if (at !== el) {
        track.insertBefore(el, at || null);
        changed = true;
      }
    });
    cache.clear();
    for (const [key, el] of next) cache.set(key, el);
    return changed;
  }

  const setText = (el, text) => { if (el.textContent !== text) el.textContent = text; };
  const setHidden = (el, on) => { if (el.hidden !== on) el.hidden = on; };

  /** 按设计像素量出像素心与外挂「点击赞赏」标签，画弯曲虚线箭头（坐标除以 zoomK()）。 */
  function placeTipCall() {
    if (!readyNodes || !readyNodes.mark) return;
    const mk = readyNodes.mark;
    const heart = mk.querySelector(".hm-tipme");
    const call = mk.querySelector(".hm-tipcall");
    const svg = mk.querySelector(".hm-tipline");
    if (!heart || !call || !svg) return;

    const k = zoomK();
    const m = mk.getBoundingClientRect();
    const hrRect = heart.getBoundingClientRect();
    if (!m.width || !hrRect.width) return;

    const ht = (hrRect.top - m.top) / k;
    const hr = (hrRect.right - m.left) / k;
    const hh = hrRect.height / k;
    const cl = Math.round(hr + 64);
    const ct = Math.round(ht - 18);
    call.style.left = `${cl}px`;
    call.style.top = `${ct}px`;

    const cw = call.offsetWidth;
    const ch = call.offsetHeight;
    const x0 = cl - 6;
    const y0 = ct + ch / 2;
    const x1 = Math.round(hr + 2);
    const y1 = Math.round(ht + hh * 0.36);
    svg.setAttribute("width", String(Math.max(1, Math.ceil(cl + cw))));
    svg.setAttribute("height", String(Math.max(1, Math.ceil(Math.max(ht + hh, ct + ch)))));

    const c2x = x1 + 30;
    const c2y = y1 - 26;
    svg.querySelector(".hm-tl").setAttribute("d", `M${x0} ${y0} C${x0 - 26} ${y0 + 2} ${c2x} ${c2y} ${x1} ${y1}`);

    const len = 7;
    const dist = Math.hypot(x1 - c2x, y1 - c2y) || 1;
    const ux = (x1 - c2x) / dist;
    const uy = (y1 - c2y) / dist;
    const wing = a => [
      (x1 - len * (ux * Math.cos(a) - uy * Math.sin(a))).toFixed(1),
      (y1 - len * (uy * Math.cos(a) + ux * Math.sin(a))).toFixed(1),
    ];
    const [l1, l2] = [wing(0.5), wing(-0.5)];
    svg.querySelector(".hm-ta").setAttribute("d", `M${l1[0]} ${l1[1]} L${x1} ${y1} L${l2[0]} ${l2[1]}`);
  }

  function renderLoading() {
    destroyReadyShell();
    const wrap = h("div", { class: "hm-skel" },
      h("div", { class: "hm-skel-head" },
        h("span", { class: "k-sk k-skel hm-skel-mark" }),
        h("div", { class: "k-skel hm-skel-strip" }),
      ),
      skeletonCard({ count: 3 }),
    );
    page.replaceChildren(wrap);
  }

  function renderError(err) {
    destroyReadyShell();
    const node = errorState(tr("home.loadFailed", "无法加载服务器列表"), err, {
      onRetry: async () => {
        viewKind = "loading";
        lastViewKey = "loading";
        renderLoading();
        await fetchAll();
      },
    });
    if (node) page.replaceChildren(h("div", { class: "hm-err" }, node));
  }

  function renderEmpty() {
    destroyReadyShell();
    const plusBtn = h("button", {
      type: "button",
      class: "hm-hero-plus",
      "aria-label": tr("home.create", "新建服务器"),
      "data-tip": tr("home.createAria", "新建服务器"),
      html: icon("plus"),
      onclick: () => router.go("/new"),
    });
    // data-snow、data-snow-cube、data-snow-shade 是给节日飘雪认的标记（shell/snow.js 开头）：概览条顶边积雪、右上角放小方块，
    // 大卡顶边积雪（cards.js），字标、小标题、「其他」这几处的字让雪粒经过时减淡。不下雪时这些标记没有任何作用
    const hero = h("div", { class: "hm-hero" },
      h("img", {
        class: "hm-hero-logo",
        "data-snow-shade": "",
        src: `${SHARED}img/logo-48.png`,
        alt: "",
        draggable: "false",
        width: 112,
        height: 112,
      }),
      h("div", { class: "hm-hero-mark", "data-snow-shade": "", html: wordmarkSvg({ cell: 7 }) }),
      h("p", { class: "hm-hero-tip", "data-snow-shade": "" },
        trNodes("home.empty", "点击底部导航栏的{icon}开始创建服务器，或者……探索一下本应用？", { icon: plusBtn }),
      ),
    );
    page.replaceChildren(hero);
    notices.attach(page, { emptyPos: true });
  }

  function ensureReadyShell() {
    if (readyNodes) return readyNodes;

    const noHop = readStorage(HEART_HOP_KEY, "") === "0";
    const heartBtn = h("button", {
      type: "button",
      class: "hm-tipme" + (noHop ? " is-no-hop" : ""),
      "aria-label": tr("home.support", "赞赏"),
      "data-tip": tr("home.supportAria", "赞赏"),
      html: wordmarkSvg({ text: "\u2665", cell: 5, label: tr("home.supportTip", "赞赏") }),
      onclick: () => sponsor.open(),
    });

    const mark = h("div", { class: "hm-mark", "data-snow-shade": "" },
      h("span", { html: wordmarkSvg({ cell: 5 }) }).firstElementChild,
      heartBtn,
    );

    if (!tipCallDismissed) {
      const lineSvg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
      lineSvg.setAttribute("class", "hm-tipline");
      lineSvg.setAttribute("aria-hidden", "true");
      lineSvg.innerHTML = '<path class="hm-tl"/><path class="hm-ta"/>';

      const closeCallBtn = h("button", {
        type: "button",
        class: "hm-tipcall-x",
        "aria-label": tr("home.dismiss", "不再提示"),
        "data-tip": tr("home.dismissTip", "不再提示"),
        html: icon("x"),
        onclick: e => {
          e.stopPropagation();
          tipCallDismissed = true;
          writeStorage(DONATE_TIP_OFF_KEY, "1");
          if (reduced()) {
            callPill.remove();
            lineSvg.remove();
          } else {
            callPill.classList.add("is-gone");
            lineSvg.classList.add("is-gone");
            ctx.timer(() => {
              callPill.remove();
              lineSvg.remove();
            }, ms("--dur-state") || 200);
          }
        },
      });

      const callPill = h("div", {
        class: "hm-tipcall",
        role: "button",
        tabindex: "0",
        "aria-label": tr("home.supportHint", "点击赞赏"),
        onclick: () => sponsor.open(),
        onkeydown: e => {
          if (e.target === closeCallBtn) return;
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            sponsor.open();
          }
        },
      }, document.createTextNode(tr("home.supportHover", "点击赞赏")), closeCallBtn);

      mark.append(lineSvg, callPill);
    }

    // 概览条：运行中 / 在线人数 / 总数 + 实时搜索框
    const runNum = countChip(true);
    const onlineNum = countChip();
    const totalNum = countChip();

    const searchInput = h("input", {
      type: "text",
      class: "hm-find-in",
      placeholder: tr("home.search", "搜索服务器"),
      "aria-label": tr("home.searchAria", "搜索服务器"),
      autocomplete: "off",
      spellcheck: "false",
      value: query,
    });
    const clearBtn = h("button", {
      type: "button",
      class: "hm-find-clear",
      "aria-label": tr("home.clear", "清空搜索"),
      "data-tip": tr("home.clearTip", "清空"),
      html: icon("x"),
      onclick: () => {
        searchInput.value = "";
        query = "";
        findBox.classList.remove("has-val");
        paint();
        searchInput.focus({ preventScroll: true });
      },
    });
    const findBox = h("div", { class: "hm-find" + (query ? " has-val" : "") },
      h("span", { class: "hm-find-ico", html: icon("search") }),
      searchInput,
      clearBtn,
    );
    findBox.addEventListener("mousedown", e => {
      if (e.target === findBox) {
        e.preventDefault();
        searchInput.focus();
      }
    });
    searchInput.addEventListener("input", () => {
      query = searchInput.value;
      findBox.classList.toggle("has-val", query.length > 0);
      paint();
    });

    const strip = h("div", { class: "hm-strip", "data-snow": "main", "data-snow-cube": "" },
      runNum.el, onlineNum.el, totalNum.el,
      h("span", { class: "hm-strip-sp" }),
      findBox,
    );

    const hd = h("header", { class: "hm-hd" }, mark, strip);
    notices.attach(hd, { emptyPos: false });

    // 第一节：大卡标题与模式分段选
    const topTitle = h("h2");
    const topHint = h("span", { class: "hm-sec-hint" });
    segCtrl = createSeg({
      size: "pill",
      label: tr("home.layout", "服务器展示方式"),
      value: mode,
      options: [
        { value: "recent", label: modes.recent.label },
        { value: "hours", label: modes.hours.label },
        { value: "pin", label: modes.pin.label },
      ],
      onChange: val => {
        mode = val;
        setMode(val);
        if (topRail) topRail.reset();
        if (restRail) restRail.reset();
        paint();
      },
    });
    for (const btn of segCtrl.el.querySelectorAll(".k-seg-opt")) {
      const m = modes[btn.dataset.value];
      if (m) btn.insertAdjacentHTML("afterbegin", icon(m.icon, "hm-seg-ic"));
    }

    const topSec = h("div", { class: "hm-sec", "data-snow-shade": "" }, topTitle, topHint, h("span", { class: "hm-sec-sp" }), segCtrl.el);
    const liveTrack = h("div", { class: "hm-live" });
    const topCar = h("div", { class: "hm-car" }, liveTrack);
    const noMatchEl = h("div", { class: "hm-no-match", hidden: true });

    // 第二节：「其他」小块区
    const restSec = h("div", { class: "hm-sec", "data-snow-shade": "" }, h("h2", { text: tr("home.other", "其他") }));
    const restTrack = h("div", { class: "hm-rest", "data-snow-shade": "" });
    const restCar = h("div", { class: "hm-car hm-rest-car" }, restTrack);

    page.replaceChildren(hd, topSec, topCar, noMatchEl, restSec, restCar);

    for (const track of [liveTrack, restTrack]) {
      cardChanges.observe(track, { childList: true, subtree: true, characterData: true });
      cardWidths.observe(track);
    }
    document.fonts.ready.then(() => { if (liveTrack.isConnected) fitCards(page); });

    topRail = attachRail(topCar, liveTrack, {
      step: () => {
        const card = liveTrack.querySelector(".hm-lc");
        return card ? card.offsetWidth + 16 : 365;
      },
      prevLabel: tr("home.prevFavorite", "向左滑动收藏服务器"),
      nextLabel: tr("home.nextFavorite", "向右滑动收藏服务器"),
    });
    restRail = attachRail(restCar, restTrack, {
      step: () => {
        const tile = restTrack.querySelector(".hm-rc");
        return tile ? tile.offsetWidth + 12 : 273;
      },
      prevLabel: tr("home.prevOther", "向左滑动其他服务器"),
      nextLabel: tr("home.nextOther", "向右滑动其他服务器"),
    });

    readyNodes = {
      hd, mark, runNum, onlineNum, totalNum,
      topTitle, topHint, topCar, liveTrack, noMatchEl,
      restSec, restCar, restTrack,
    };

    syncOverlayMask();
    placeTipCall();
    requestAnimationFrame(() => {
      if (segCtrl) segCtrl.place(false);
      placeTipCall();
    });
    return readyNodes;
  }

  function paint() {
    // 1) 提示胶囊与浮层签名（空首页与正常首页均生效）
    const noticesSig = JSON.stringify({ tasks, leftovers, duplicates, local, configBroken, unseenAuthAlerts, weakPassword });
    if (noticesSig !== lastNoticesSig) {
      lastNoticesSig = noticesSig;
      notices.update({ tasks, leftovers, duplicates, local, configBroken, unseenAuthAlerts, weakPassword });
    }

    if (viewKind === "loading" || viewKind === "error") return;

    const nextView = instances.length === 0 && broken.length === 0 ? "empty" : "ready";
    viewKind = nextView;
    if (nextView === "empty") {
      if (lastViewKey !== "empty") {
        lastViewKey = "empty";
        renderEmpty();
      }
      return;
    }

    lastViewKey = "ready";
    const ui = ensureReadyShell();

    // 2) 概览统计：数字变化时，数量单位的复数形式也可能变化。
    const running = instances.filter(s => s.status === "running");
    const online = running.reduce((sum, s) => sum + (Math.floor(Number(s.onlineCount) || 0)), 0);
    const statsSig = `${running.length}|${online}|${instances.length}`;
    if (statsSig !== lastStatsSig) {
      lastStatsSig = statsSig;
      ui.runNum.update(trNodes("home.running", "{count}台运行中", { count: running.length }));
      ui.onlineNum.update(trNodes("home.online", "{count}人在线", { count: online }));
      ui.totalNum.update(trNodes("home.servers", "{count}台服务器", { count: instances.length }));
    }

    // 3) 过滤、排序，两排卡片按服务器名复用：数据不变时一个节点都不动；运行时间、在线人数这类每次轮询都在变的，
    //    只改那几处文字（MASTER 第 0、8 节）。服务器开着时 uptimeSec、totalUptimeSec 每秒在涨，不能拿整份数据比
    const q = query.trim().toLowerCase();
    const filteredInsts = q ? instances.filter(s => String(s.name || "").toLowerCase().includes(q)) : instances;
    const filteredBroken = q ? broken.filter(b => String(b.folder || "").toLowerCase().includes(q)) : broken;

    const meta = modes[mode] || modes.recent;
    setText(ui.topTitle, meta.title);

    if (q && filteredInsts.length === 0 && filteredBroken.length === 0) {
      setText(ui.topHint, "");
      setHidden(ui.topCar, true);
      setHidden(ui.noMatchEl, false);
      setText(ui.noMatchEl, tr("home.noMatch", "没有名称包含「{query}」的服务器", { query: query.trim() }));
      setHidden(ui.restSec, true);
      setHidden(ui.restCar, true);
      return;
    }

    setHidden(ui.noMatchEl, true);
    const { top, rest, manyPinned, pinnedCount } = partitionInstances(filteredInsts, mode, pins);
    setText(ui.topHint, !q && mode === "pin" && pinnedCount < 3
      ? (pinnedCount > 0 ? tr("home.few", "不足 3 台时按最近启动补齐") : tr("home.pinHelp", "点击卡片星标收藏"))
      : "");

    setHidden(ui.topCar, top.length === 0);
    ui.topCar.classList.toggle("is-scroll", manyPinned);
    const topChanged = reconcile(ui.liveTrack, top.map(s => {
      const opts = { pinned: pins.has(s.name), tunnels, lanIP, local };
      return { key: s.name, sig: actions.bigSig(s, opts), data: s, opts, build: () => actions.renderBigCard(s, opts) };
    }), bigCache);

    const hasRest = filteredBroken.length > 0 || rest.length > 0;
    setHidden(ui.restSec, !hasRest);
    setHidden(ui.restCar, !hasRest);
    const restChanged = reconcile(ui.restTrack, [
      ...filteredBroken.map(b => ({
        key: `broken:${b.id}`, sig: actions.brokenSig(b, { local }), data: b, opts: {}, build: () => actions.renderBrokenTile(b, { local }),
      })),
      ...rest.map(s => {
        const opts = { pinned: pins.has(s.name) };
        return { key: s.name, sig: actions.smallSig(s), data: s, opts, build: () => actions.renderSmallTile(s, opts) };
      }),
    ], smallCache);

    if (topChanged && topRail) topRail.paint();
    if (restChanged && restRail) restRail.paint();
  }

  let fetchSeq = 0;

  async function fetchAll() {
    const seq = ++fetchSeq;
    let instRes;
    try {
      const [ir, taskList, tu] = await Promise.all([
        ctx.api.get("/api/instances", { full: true }),
        ctx.api.get("/api/tasks").catch(e => { if (isLeft(e)) throw e; return null; }),
        ctx.api.get("/api/tunnels").catch(e => { if (isLeft(e)) throw e; return null; }),
      ]);
      instRes = ir;
      if (seq !== fetchSeq) return;
      if (Array.isArray(taskList)) tasks = taskList;
      if (Array.isArray(tu)) tunnels = tu;
      else if (tu === null && !firstLoaded) tunnels = [];
    } catch (e) {
      if (isLeft(e)) throw e;
      if (e && e.needLogin) return;
      if (!firstLoaded) {
        viewKind = "error";
        lastViewKey = "error";
        renderError(e);
      }
      return;
    }

    const nextLocal = instRes.local !== false;
    let nextLeftovers = [];
    if (nextLocal) {
      const lr = await ctx.api.get("/api/creating-leftovers").catch(e => { if (isLeft(e)) throw e; return null; });
      if (seq !== fetchSeq) return;
      if (lr && Array.isArray(lr.items)) nextLeftovers = lr.items;
      else nextLeftovers = leftovers;
    }

    instances = Array.isArray(instRes.data) ? instRes.data : [];
    duplicates = Array.isArray(instRes.duplicates) ? instRes.duplicates : [];
    broken = Array.isArray(instRes.broken) ? instRes.broken : [];
    local = nextLocal;
    leftovers = nextLeftovers;
    firstLoaded = true;
    viewKind = instances.length === 0 && broken.length === 0 ? "empty" : "ready";

    servers.set(instances);
    paint();
  }

  // 订阅程序信息以实时更新局域网 IP，和 config.json 读不出来的那条提示（局域网里打开时 /api/app 可能比首页晚到）
  ctx.sub(appInfo, info => {
    const nextIP = pickLanIP(info && info.ips);
    const nextCfg = (info && info.configBroken) || null;
    const nextAuthAlerts = Number(info && info.unseenAuthAlerts) || 0;
    const nextWeak = !!(info && info.weakPassword);
    const cfgChanged = JSON.stringify(nextCfg) !== JSON.stringify(configBroken);
    const authChanged = nextAuthAlerts !== unseenAuthAlerts || nextWeak !== weakPassword;
    // Linux 无界面版的公网地址（publicHost、headless）变了，卡片上的复制地址跟着换（core/public-host.js）
    const nextPub = JSON.stringify(publicHostInfo());
    const pubChanged = nextPub !== lastPub;
    lastPub = nextPub;
    configBroken = nextCfg;
    unseenAuthAlerts = nextAuthAlerts;
    weakPassword = nextWeak;
    if (nextIP !== lanIP || cfgChanged || authChanged || pubChanged) {
      lanIP = nextIP;
      if (firstLoaded) paint();
    }
  });

  ctx.on(window, "resize", () => {
    placeTipCall();
    if (segCtrl) segCtrl.place(false);
    if (topRail) topRail.paint();
    if (restRail) restRail.paint();
  });

  renderLoading();
  ctx.poll(fetchAll, 3000);

  return {
    unmount() {
      destroyReadyShell();
      actions.destroy();
      notices.destroy();
      sponsor.destroy();
    },
  };
}
