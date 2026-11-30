// 新界面首页入口（#/）：三态与 3 秒轮询防抖重绘、空首页、方案 D 页头与赞赏、顶部提示胶囊、概览条与搜索、大卡与「其他」区。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { SHARED } from "../../core/env.js";
import { ms, reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { attachRail } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { errorState, skeletonCard } from "../../kit/states.js";
import { icon } from "../../lib/icons.js";
import { svg as wordmarkSvg } from "../../lib/wordmark.js";
import { createCardActions, partitionInstances } from "./cards.js";
import { createNotices } from "./notices.js";
import { createSponsor } from "./sponsor.js";
import {
  getMode,
  getPins,
  pickLanIP,
  readStorage,
  setMode,
  togglePin,
  writeStorage,
  zoomK,
} from "./util.js";

export const styles = ["pages/home.css"];

const MODE_META = {
  recent: { title: "最近游玩", label: "最近启动", icon: "clock" },
  hours: { title: "游玩最久", label: "游玩时长", icon: "bolt" },
  pin: { title: "我的收藏", label: "收藏", icon: "star" },
};

const DONATE_TIP_OFF_KEY = "amh_donate_tip_off";
const HEART_HOP_KEY = "amh_heart_hop";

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
  let lanIP = pickLanIP(appInfo.value && appInfo.value.ips);
  let mode = getMode();
  let pins = getPins();
  let query = "";
  let firstLoaded = false;

  // 各区域签名：轮询数据不变时绝不触碰 DOM
  let lastViewKey = "";
  let lastNoticesSig = "";
  let lastStatsSig = "";
  let lastListSig = "";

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

  function destroyReadyShell() {
    if (segCtrl) { segCtrl.destroy(); segCtrl = null; }
    if (topRail) { topRail.destroy(); topRail = null; }
    if (restRail) { restRail.destroy(); restRail = null; }
    readyNodes = null;
    lastStatsSig = "";
    lastListSig = "";
  }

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
    const node = errorState("无法加载服务器列表", err, {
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
      "aria-label": "新建服务器",
      "data-tip": "新建服务器",
      html: icon("plus"),
      onclick: () => router.go("/new"),
    });
    const hero = h("div", { class: "hm-hero" },
      h("img", {
        class: "hm-hero-logo",
        src: `${SHARED}img/logo-48.png`,
        alt: "",
        draggable: "false",
        width: 112,
        height: 112,
      }),
      h("div", { class: "hm-hero-mark", html: wordmarkSvg({ cell: 7 }) }),
      h("p", { class: "hm-hero-tip" },
        document.createTextNode("点击底部导航栏的"),
        plusBtn,
        document.createTextNode("开始创建服务器，或者……探索一下本应用？"),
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
      "aria-label": "赞赏",
      "data-tip": "赞赏",
      html: wordmarkSvg({ text: "\u2665", cell: 5, label: "赞赏" }),
      onclick: () => sponsor.open(),
    });

    const mark = h("div", { class: "hm-mark" },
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
        "aria-label": "不再提示",
        "data-tip": "不再提示",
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
        "aria-label": "点击赞赏",
        onclick: () => sponsor.open(),
        onkeydown: e => {
          if (e.target === closeCallBtn) return;
          if (e.key === "Enter" || e.key === " ") {
            e.preventDefault();
            sponsor.open();
          }
        },
      }, document.createTextNode("点击赞赏"), closeCallBtn);

      mark.append(lineSvg, callPill);
    }

    // 概览条：运行中 / 在线人数 / 总数 + 实时搜索框
    const runNum = h("b", { text: "0" });
    const onlineNum = h("b", { text: "0" });
    const totalNum = h("b", { text: "0" });

    const searchInput = h("input", {
      type: "text",
      class: "hm-find-in",
      placeholder: "搜索服务器",
      "aria-label": "搜索服务器",
      autocomplete: "off",
      spellcheck: "false",
      value: query,
    });
    const clearBtn = h("button", {
      type: "button",
      class: "hm-find-clear",
      "aria-label": "清空搜索",
      "data-tip": "清空",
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

    const strip = h("div", { class: "hm-strip" },
      h("div", { class: "hm-chip is-ok" }, h("span", { class: "hm-chip-dot", "aria-hidden": "true" }), runNum, document.createTextNode("台运行中")),
      h("div", { class: "hm-chip" }, onlineNum, document.createTextNode("人在线")),
      h("div", { class: "hm-chip" }, totalNum, document.createTextNode("台服务器")),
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
      label: "服务器展示方式",
      value: mode,
      options: [
        { value: "recent", label: MODE_META.recent.label },
        { value: "hours", label: MODE_META.hours.label },
        { value: "pin", label: MODE_META.pin.label },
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
      const m = MODE_META[btn.dataset.value];
      if (m) btn.insertAdjacentHTML("afterbegin", icon(m.icon, "hm-seg-ic"));
    }

    const topSec = h("div", { class: "hm-sec" }, topTitle, topHint, h("span", { class: "hm-sec-sp" }), segCtrl.el);
    const liveTrack = h("div", { class: "hm-live" });
    const topCar = h("div", { class: "hm-car" }, liveTrack);
    const noMatchEl = h("div", { class: "hm-no-match", hidden: true });

    // 第二节：「其他」小块区
    const restSec = h("div", { class: "hm-sec" }, h("h2", { text: "其他" }));
    const restTrack = h("div", { class: "hm-rest" });
    const restCar = h("div", { class: "hm-car hm-rest-car" }, restTrack);

    page.replaceChildren(hd, topSec, topCar, noMatchEl, restSec, restCar);

    topRail = attachRail(topCar, liveTrack, {
      step: () => {
        const card = liveTrack.querySelector(".hm-lc");
        return card ? card.offsetWidth + 16 : 365;
      },
      prevLabel: "向左滑动收藏服务器",
      nextLabel: "向右滑动收藏服务器",
    });
    restRail = attachRail(restCar, restTrack, {
      step: () => {
        const tile = restTrack.querySelector(".hm-rc");
        return tile ? tile.offsetWidth + 12 : 273;
      },
      prevLabel: "向左滑动其他服务器",
      nextLabel: "向右滑动其他服务器",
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
    const noticesSig = JSON.stringify({ tasks, leftovers, duplicates, local });
    if (noticesSig !== lastNoticesSig) {
      lastNoticesSig = noticesSig;
      notices.update({ tasks, leftovers, duplicates, local });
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

    // 2) 概览统计：只更新变了的数字
    const running = instances.filter(s => s.status === "running");
    const online = running.reduce((sum, s) => sum + (Math.floor(Number(s.onlineCount) || 0)), 0);
    const statsSig = `${running.length}|${online}|${instances.length}`;
    if (statsSig !== lastStatsSig) {
      lastStatsSig = statsSig;
      ui.runNum.textContent = String(running.length);
      ui.onlineNum.textContent = String(online);
      ui.totalNum.textContent = String(instances.length);
    }

    // 3) 过滤、排序与列表区签名比对：不变绝不重绘 DOM
    const q = query.trim().toLowerCase();
    const filteredInsts = q ? instances.filter(s => String(s.name || "").toLowerCase().includes(q)) : instances;
    const filteredBroken = q ? broken.filter(b => String(b.folder || "").toLowerCase().includes(q)) : broken;

    const listSig = JSON.stringify({
      mode,
      q,
      lanIP,
      local,
      pins: [...pins].sort(),
      filteredInsts,
      filteredBroken,
      tunnels: tunnels.map(t => [t.id, t.boundInstance, t.purpose || "game", t.running, t.online, t.publicAddr]),
    });
    if (listSig === lastListSig) return;
    lastListSig = listSig;

    const meta = MODE_META[mode] || MODE_META.recent;
    ui.topTitle.textContent = meta.title;

    if (q && filteredInsts.length === 0 && filteredBroken.length === 0) {
      ui.topHint.textContent = "";
      ui.topCar.hidden = true;
      ui.noMatchEl.hidden = false;
      ui.noMatchEl.textContent = `没有名称包含「${query.trim()}」的服务器`;
      ui.restSec.hidden = true;
      ui.restCar.hidden = true;
      return;
    }

    ui.noMatchEl.hidden = true;
    const { top, rest, manyPinned, pinnedCount } = partitionInstances(filteredInsts, mode, pins);
    ui.topHint.textContent = !q && mode === "pin" && pinnedCount < 3
      ? (pinnedCount > 0 ? "不足 3 台时按最近启动补齐" : "点击卡片星标收藏")
      : "";

    ui.topCar.hidden = top.length === 0;
    ui.topCar.classList.toggle("is-scroll", manyPinned);
    ui.liveTrack.replaceChildren(
      ...top.map(s => actions.renderBigCard(s, { pinned: pins.has(s.name), tunnels, lanIP, local })),
    );

    const hasRest = filteredBroken.length > 0 || rest.length > 0;
    ui.restSec.hidden = !hasRest;
    ui.restCar.hidden = !hasRest;
    if (hasRest) {
      ui.restTrack.replaceChildren(
        ...filteredBroken.map(b => actions.renderBrokenTile(b, { local })),
        ...rest.map(s => actions.renderSmallTile(s, { pinned: pins.has(s.name) })),
      );
    } else {
      ui.restTrack.replaceChildren();
    }

    if (topRail) topRail.paint();
    if (restRail) restRail.paint();
  }

  let fetchSeq = 0;

  async function fetchAll() {
    const seq = ++fetchSeq;
    let instRes;
    try {
      const [ir, tr, tu] = await Promise.all([
        ctx.api.get("/api/instances", { full: true }),
        ctx.api.get("/api/tasks").catch(e => { if (isLeft(e)) throw e; return null; }),
        ctx.api.get("/api/tunnels").catch(e => { if (isLeft(e)) throw e; return null; }),
      ]);
      instRes = ir;
      if (seq !== fetchSeq) return;
      if (Array.isArray(tr)) tasks = tr;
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

  // 订阅程序信息以实时更新局域网 IP
  ctx.sub(appInfo, info => {
    const nextIP = pickLanIP(info && info.ips);
    if (nextIP !== lanIP) {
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
