// 全局设置外壳（MASTER 第 4.2 节，草图 settings.html）：
// 左栏 200 宽分类导航 + 滑动选中块 + 新版本小点；「AI（可选）」下面展开三个子页（服务商 / 外部 AI 工具 / 用量与权限，
// 做法同详情页的 .in-subs/.in-sub），「外部 AI 工具」 后面带待确认数量；右栏内容面板，换分类、换子页都走 router.go
// 统一触发离开前未保存拦。路由：#/settings/:sec/:sub?，#/settings/ai 就是服务商页。

import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { ms, reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { createSlider } from "../../kit/slide.js";
import { icon } from "../../lib/icons.js";
import { styles as caseStyles } from "../../parts/case-share.js";

// 外壳一份、分类各一份，一进设置就全部挂上，先后固定：分类的样式不跟着点开的先后挂，层叠的次序才不会因人而异
export const styles = [
  "pages/settings.css", "pages/settings-appearance.css", "pages/settings-tunnels.css", "pages/settings-download.css",
  "pages/settings-storage.css", "pages/settings-java.css", "pages/settings-remote.css", "pages/settings-cloud.css",
  "pages/settings-ai.css", "pages/settings-about.css", ...caseStyles,
];

const SECS = [
  { id: "tunnels", label: "内网穿透", ic: "link", load: () => import("./tunnels.js") },
  { id: "download", label: "下载与网络", ic: "globe", load: () => import("./download.js") },
  { id: "java", label: "Java 运行时", ic: "coffee", load: () => import("./java.js") },
  { id: "storage", label: "存储位置", ic: "folder", load: () => import("./storage.js") },
  {
    id: "ai", label: "AI（可选）", ic: "sparkle",
    // 子页：「" 就是服务商页（#/settings/ai），另两个是 tools、usage；无效的子页回到第一个
    subs: [["", "服务商"], ["tools", "外部 AI 工具"], ["usage", "用量与权限"]],
    load: sub => (sub === "tools" ? import("./ai-tools.js") : sub === "usage" ? import("./ai-usage.js") : import("./ai-providers.js")),
  },
  { id: "remote", label: "手机远程管理", ic: "phone", load: () => import("./remote.js") },
  // 云服务器只在本机的 Windows 窗口里出现：非窗口版（含本机普通浏览器 / Mac 版）、非 Windows、Linux 无界面版、
  // 局域网设备打开都不出现，直接输入 #/settings/cloud 也回到第一类（后端四个接口同样仅本机、Linux 无界面版上不可用）
  { id: "cloud", label: "云服务器", ic: "cloud", load: () => import("./cloud.js"),
    vis: () => env.isWindow && env.isLocal && !env.isLinux && !appInfo.value?.headless && (!appInfo.value?.platform || appInfo.value.platform === "windows") },
  { id: "appearance", label: "外观", ic: "palette", load: () => import("./appearance.js") },
  { id: "about", label: "关于与其他", ic: "info", load: () => import("./about.js") },
];

const SEC_ALIAS = { startup: "about", notify: "about", downloads: "download" };

const secVisible = s => typeof s.vis !== "function" || s.vis();

function resolveSec(raw) {
  const id = Object.hasOwn(SEC_ALIAS, raw) ? SEC_ALIAS[raw] : raw;
  const hit = SECS.find(s => s.id === id);
  return hit && secVisible(hit) ? id : SECS[0].id;
}

// 子页：分类没有子页时 sub 必须为空；有子页时无效的回到第一个
function resolveSub(secId, raw) {
  const sec = SECS.find(s => s.id === secId);
  const subs = sec && sec.subs;
  if (!subs || !subs.length) return "";
  const hit = subs.find(x => x[0] === (raw || ""));
  return hit ? hit[0] : subs[0][0];
}

const secPath = (sec, sub = "") => "/settings/" + sec + (sub ? "/" + encodeURIComponent(sub) : "");

function hasUpdateDot(info) {
  if (env.isMac || !info || typeof info !== "object") return false; // Mac 版不在程序里更新
  return !!(info.startupUpdate && info.startupUpdate.tag);
}

export function mount(ctx) {
  const page = h("div", { class: "st-page" });
  const nav = h("aside", { class: "st-nav k-side", role: "navigation", "aria-label": "设置分类" });
  const cp = h("div", { class: "st-cp" });
  page.append(nav, cp);
  ctx.el.replaceChildren(page);

  let curSec = resolveSec(ctx.params.sec);
  let curSub = resolveSub(curSec, ctx.params.sub);
  let subCtx = null;
  let subInst = null;
  let swapSeq = 0;
  let pendCount = 0;
  let stopPendPoll = null;

  // 若地址缺少分类段、落在老别名/无效段、或子页无效，原地规范到目标地址，不增历史
  if (ctx.params.sec !== curSec || (ctx.params.sub || "") !== curSub) {
    router.go(secPath(curSec, curSub), { replace: true });
  }

  const updateDot = h("span", { class: "st-nav-dot", "data-tip": "有新版本", hidden: true });
  const navBtns = new Map();
  const subBtns = new Map(); // sub id → 按钮（「外部 AI 工具」那颗带待确认数量）
  const pendBadge = h("span", { class: "st-cnt", hidden: true });

  function buildNav() {
    navBtns.clear();
    subBtns.clear();
    const items = [];
    for (const s of SECS) {
      const btn = h("button", {
        type: "button",
        class: "st-nav-item" + (s.id === curSec ? " is-on" : ""),
        "data-sec": s.id,
        hidden: !secVisible(s) || undefined,
        "aria-current": s.id === curSec ? "page" : undefined,
        onclick: () => {
          if (s.id === curSec) return;
          router.go(secPath(s.id, resolveSub(s.id, "")));
        },
      },
        h("span", { html: icon(s.ic) }).firstElementChild,
        h("span", { text: s.label }),
        s.id === "about" ? updateDot : null,
      );
      navBtns.set(s.id, btn);
      items.push(btn);
      // 只有选中的那一个分类展开子页（同详情页）
      if (s.subs && s.subs.length && s.id === curSec) {
        const subEls = s.subs.map(([sid, label]) => {
          const b = h("button", {
            type: "button",
            class: "st-sub" + (sid === curSub ? " is-on" : ""),
            "data-sub": sid,
            "aria-current": sid === curSub ? "page" : undefined,
            onclick: () => {
              if (sid === curSub) return;
              router.go(secPath(curSec, sid));
            },
          }, h("span", { text: label }), sid === "tools" ? pendBadge : null);
          subBtns.set(sid, b);
          return b;
        });
        items.push(h("div", { class: "st-subs" }, subEls));
      }
    }
    const hl = nav.querySelector(":scope > .k-slide-hl");
    nav.replaceChildren(...(hl ? [hl] : []), ...items);
    paintPend();
  }

  buildNav();
  const slider = createSlider(nav, { itemSelector: ".st-nav-item.is-on", axis: "y", narrowAxis: "x", narrowFollow: ".st-sub.is-on" });
  requestAnimationFrame(() => { if (nav.isConnected) slider.place(false); });

  const syncDot = info => {
    updateDot.hidden = !hasUpdateDot(info);
  };
  ctx.sub(appInfo, syncDot);
  if (appInfo.value) syncDot(appInfo.value);

  // 分类的可见性跟着程序信息走（平台、是不是本机晚到时补上）：正在这么一类、它变得不可见了就回第一类
  const syncVis = () => {
    for (const s of SECS) {
      const btn = navBtns.get(s.id);
      if (btn) btn.hidden = !secVisible(s);
    }
    const cur = SECS.find(s => s.id === curSec);
    if (cur && !secVisible(cur)) router.go(secPath(SECS[0].id), { replace: true });
  };
  ctx.sub(appInfo, syncVis);
  syncVis();

  function setActiveNav(id, sub, animate) {
    for (const [k, btn] of navBtns) {
      const on = k === id;
      btn.classList.toggle("is-on", on);
      if (on) btn.setAttribute("aria-current", "page");
      else btn.removeAttribute("aria-current");
    }
    for (const [k, btn] of subBtns) {
      const on = k === sub;
      btn.classList.toggle("is-on", on);
      if (on) btn.setAttribute("aria-current", "page");
      else btn.removeAttribute("aria-current");
    }
    slider.place(animate);
  }

  // 「外部 AI 工具」后面的待确认数量：只在 AI 这一类里显示，取 GET /api/mcp 的 pending
  function paintPend() {
    const show = curSec === "ai" && pendCount > 0;
    pendBadge.hidden = !show;
    pendBadge.textContent = show ? String(pendCount) : "";
    if (show) pendBadge.dataset.tip = `${pendCount} 项操作待确认`;
    else delete pendBadge.dataset.tip;
  }

  async function pollPend() {
    try {
      const v = await ctx.api.get("/api/mcp");
      const n = v && Number(v.pending) || 0;
      if (n !== pendCount) {
        pendCount = n;
        paintPend();
      }
    } catch { /* 取不到就保持原样 */ }
  }

  function syncPendPoll() {
    if (curSec === "ai" && !stopPendPoll) {
      stopPendPoll = ctx.poll(pollPend, 5000);
    } else if (curSec !== "ai" && stopPendPoll) {
      stopPendPoll();
      stopPendPoll = null;
    }
    paintPend();
  }

  async function mountSection(id, sub, animateSwap) {
    const seq = ++swapSeq;
    const prevInst = subInst;
    const prevSub = subCtx;
    subInst = null;
    subCtx = null;

    if (prevInst && typeof prevInst.unmount === "function") {
      try { prevInst.unmount(); } catch (e) { reportError(e); }
    }
    if (prevSub) prevSub.end();

    if (animateSwap && !reduced() && cp.childElementCount > 0) {
      for (const child of cp.children) child.classList.add("is-fade-out");
      await new Promise(r => setTimeout(r, ms("--dur-out") || 90));
      if (seq !== swapSeq || !cp.isConnected) return;
    }

    const def = SECS.find(s => s.id === id) || SECS[0];
    let mod = null;
    if (typeof def.load === "function") {
      try {
        mod = await def.load(sub);
      } catch {
        mod = null;
      }
    }
    if (seq !== swapSeq || !cp.isConnected) return;

    cp.replaceChildren();
    const kid = ctx.child(cp);
    // 撤销这类挂在右上角提示上的动作交给设置外壳生命周期，切分类后点击依然生效
    kid.outer = { run: fn => ctx.run(fn), api: ctx.api };
    kid.goSec = nextId => router.go(secPath(resolveSec(nextId), ""));
    kid.setUpdateDot = on => { updateDot.hidden = !on; };
    subCtx = kid;

    if (!mod || typeof mod.mount !== "function") {
      cp.append(h("div", { class: "st-empty" }));
      return;
    }

    try {
      const inst = await mod.mount(kid);
      if (seq !== swapSeq || !cp.isConnected) {
        if (inst && typeof inst.unmount === "function") inst.unmount();
        return;
      }
      subInst = inst || null;
      if (animateSwap && !reduced()) {
        for (const child of cp.children) child.classList.add("is-fade-in");
      }
    } catch (e) {
      reportError(e);
    }
  }

  mountSection(curSec, curSub, false);
  syncPendPoll();

  return {
    update(params, { again } = {}) {
      const nextSec = resolveSec(params && params.sec);
      const nextSub = resolveSub(nextSec, params && params.sub);
      if ((params && params.sec !== nextSec) || ((params && (params.sub || "")) !== nextSub)) {
        router.go(secPath(nextSec, nextSub), { replace: true });
      }
      if (nextSec === curSec && nextSub === curSub) {
        if (again && subInst && typeof subInst.reset === "function") subInst.reset();
        return;
      }
      const secChanged = nextSec !== curSec;
      curSec = nextSec;
      curSub = nextSub;
      if (secChanged) buildNav(); // 有子页的分类要展开、收起：左栏重画
      setActiveNav(curSec, curSub, true);
      syncPendPoll();
      mountSection(curSec, curSub, true);
    },
    unmount() {
      swapSeq++;
      if (stopPendPoll) { stopPendPoll(); stopPendPoll = null; }
      if (subInst && typeof subInst.unmount === "function") {
        try { subInst.unmount(); } catch (e) { reportError(e); }
      }
      subInst = null;
      if (subCtx) subCtx.end();
      subCtx = null;
      slider.destroy();
    },
  };
}
