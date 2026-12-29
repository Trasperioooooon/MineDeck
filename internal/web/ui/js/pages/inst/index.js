// 服务器详情页壳层（#/inst/:name/:tab/:sub?）。
// 负责：120px 页头（封面条、核心像素头像、KPI、收藏、更多菜单、状态、重启、启停、联机地址、常驻提示胶囊与浮层），
// 200px 左侧滑动标签与子页导航（按核心过滤），以及右侧内容面板的 ctx.child 切换与 3 秒轮询防抖刷新。

import { isLeft, streamURL } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { esc, h, language, msgText, tr, viewW, zoomK } from "../../core/dom.js";
import { env } from "../../core/env.js";
import { ms, reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { busyWhile } from "../../kit/busy.js";
import { confirm } from "../../kit/confirm.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSlider } from "../../kit/slide.js";
import { emptyState, errorState, pageState, skeletonRows } from "../../kit/states.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { avatar, CORE_COLORS } from "../../lib/pixel16.js";
import { addressText } from "../../parts/create/address.js";
import { openDeleteDialog } from "../../parts/delete-dialog.js";
import { openExportDialog } from "../../parts/export-dialog.js";
import {
  HYBRID_CORES,
  PLUGIN_CORES,
  playersHTML,
  serverCoreLabel,
  formatRelativeTime,
  formatTotalHours,
  formatUptime,
  getAddrInfo,
  getPins,
  pickLanIP,
  togglePin,
} from "../../parts/inst-util.js";
import { openCaseList } from "../../parts/case-list.js";
import { styles as caseStyles } from "../../parts/case-share.js";
import { openPendingDialog } from "../../parts/pending-dialog.js";
import { openReinstallCoreDialog, reinstallWhyOf } from "../../parts/reinstall-core-dialog.js";
import { askVoiceBeforeStart, styles as voiceStyles } from "../../parts/voice-setup.js";
import { mountConsole } from "./console.js";

// 控制台、联机等子页由详情页自行挂载，由这里统一声明词包。
export const packs = ["home", "detail", "install", "progress", "network", "create"];
export const styles = ["pages/inst.css", ...caseStyles, ...voiceStyles];

const COMPANION_CORES = new Set(["forge", "neoforge"]);
const MUSIC_CORES = new Set(["forge", "neoforge", "mohist"]);

/** 根据核心与类型计算左侧可用标签及子页列表（detail.html tabsOf）。 */
export function tabsOf(inst) {
  const proxy = inst.kind === "proxy";
  const core = inst.core || "";
  const plug = PLUGIN_CORES.has(core);
  const hybrid = HYBRID_CORES.has(core);
  const list = [{ id: "console", label: tr("detail.nav.console", "控制台"), ic: "console" }];
  if (!proxy) list.push({ id: "players", label: tr("detail.nav.players", "玩家"), ic: "player" });
  list.push({ id: "net", label: tr("detail.nav.network", "联机"), ic: "globe" });
  if (!proxy) {
    list.push({ id: "world", label: tr("detail.nav.worlds", "世界与备份"), ic: "map", subs: [["backups", tr("detail.nav.backups", "备份")], ["map", tr("detail.nav.map", "换地图")]] });
  }
  if (core !== "vanilla") {
    list.push({
      id: "addons",
      label: hybrid ? tr("detail.nav.hybrid", "插件和模组") : plug ? tr("card.plugins", "插件") : tr("card.mods", "模组"),
      ic: plug ? "plug" : "package",
    });
  }
  list.push({ id: "tasks", label: tr("detail.nav.schedules", "定时任务"), ic: "clock" });
  list.push({ id: "files", label: tr("detail.nav.files", "文件"), ic: "folder" });
  list.push({
    id: "settings",
    label: tr("detail.nav.settings", "设置"),
    ic: "gear",
    subs: proxy
      ? [["jvm", tr("detail.nav.jvm", "启动与内存")], ["proxy", tr("detail.nav.proxy", "代理配置")]]
      : [["common", tr("detail.nav.common", "常用")], ["jvm", tr("detail.nav.jvm", "启动与内存")], ["raw", tr("detail.nav.raw", "全部配置")]],
  });
  const ext = [];
  if (!proxy) ext.push(["gameai", tr("detail.nav.gameAi", "游戏内 AI")]);
  if (COMPANION_CORES.has(core)) ext.push(["companion", tr("detail.nav.companion", "AI 伙伴")]);
  // 旧后端没有采集能力字段，沿用原先的入口范围。
  if (MUSIC_CORES.has(core) && !env.isLinux && (appInfo.value?.musicCapture ?? !env.isMac)) ext.push(["music", tr("detail.nav.music", "音乐共享")]);
  if (ext.length) list.push({ id: "ext", label: tr("detail.nav.extensions", "扩展"), ic: "sparkle", subs: ext });
  return list;
}

function resolveTab(tabs, reqTab, reqSub) {
  let t = tabs.find(x => x.id === reqTab);
  let redirected = false;
  if (!t) {
    t = tabs[0];
    redirected = true;
  }
  let sub = "";
  if (t.subs && t.subs.length) {
    if (reqSub && t.subs.some(x => x[0] === reqSub)) {
      sub = reqSub;
    } else {
      sub = t.subs[0][0];
      if (reqSub) redirected = true;
    }
  } else if (reqSub) {
    redirected = true;
  }
  return { tab: t.id, sub, redirected };
}

function coreKeyOf(core) {
  return Object.prototype.hasOwnProperty.call(CORE_COLORS, core) ? core : "unknown";
}

// 各标签按需加载注册表（前端结构第三节：每个标签自带 styles 清单，经 loadStyles 一次加载）
const TAB_LOADERS = {
  players: () => import("./players.js"),
  net: () => import("./net.js"),
  "world/backups": () => import("./world-backups.js"),
  "world/map": () => import("./world-map.js"),
  addons: () => import("./addons.js"),
  tasks: () => import("./tasks.js"),
  files: () => import("./files.js"),
  "settings/common": () => import("./settings-common.js"),
  "settings/jvm": () => import("./settings-jvm.js"),
  "settings/proxy": () => import("./settings-proxy.js"),
  "settings/raw": () => import("./settings-raw.js"),
  "ext/gameai": () => import("./ext-gameai.js"),
  "ext/companion": () => import("./ext-companion.js"),
  "ext/music": () => import("./ext-music.js"),
};

export function mount(ctx) {
  const page = h("div", { class: "in-page" });
  ctx.el.replaceChildren(page);

  let instName = ctx.params.name || "";
  let reqTab = ctx.params.tab || "console";
  let reqSub = ctx.params.sub || "";

  let inst = null;
  let tunnels = [];
  let pendingData = { pending: [], skipped: [] };
  let local = true;
  let canManage = true;
  let lanIP = pickLanIP(appInfo.value && appInfo.value.ips);
  let pins = getPins();
  let firstLoaded = false;
  const acting = new Map(); // 服务器名 → 正在做的启停操作（start、stop、restart），一台同时只做一件

  // 壳层常驻节点
  let shellNodes = null;
  const nameSize = new ResizeObserver(entries => {
    for (const { target } of entries) setTip(target, target.scrollHeight > target.clientHeight + 1 ? target.textContent : "");
  });
  // 常驻提示原本会收窄，保留查看全文的入口。只有收窄后仍挤掉操作时才换行。
  const actionSize = new ResizeObserver(() => {
    const row = shellNodes?.head.querySelector(".in-acts");
    if (!row) return;
    row.classList.remove("is-wrap");
    if (env.isNarrow) return;
    const notice = row.querySelector(".in-ntc");
    if (row.scrollWidth > row.clientWidth + 1 || (notice && notice.scrollWidth > notice.clientWidth + 1)) {
      row.classList.add("is-wrap");
    }
  });
  let navSlider = null;
  // 侧栏自身尺寸不变时，前一项换行仍会移动选中项。首帧交给切页动画定位。
  let navMeasured = false;
  const navSizes = new ResizeObserver(() => {
    if (navMeasured) navSlider?.place(false);
    navMeasured = true;
  });
  let activeTabKey = "";
  let activeTabCtx = null;
  let activeTabHandle = null;
  let tabMountSeq = 0;
  let lastHeadSig = "";
  let lastNavSig = "";
  let pendingFocus = "";
  let cachedAvatarKey = "";
  let cachedAvatarEl = null;
  let cachedAvatarFailed = false;

  // 常驻提示浮层
  let ntpEl = null;
  let ntpScroll = null;
  let ntpCloseTimer = 0;

  const instPath = (tab, sub = "") => {
    const base = `/inst/${encodeURIComponent(instName)}/${encodeURIComponent(tab)}`;
    return sub ? `${base}/${encodeURIComponent(sub)}` : base;
  };

  function closeNtp({ instant = false } = {}) {
    if (!ntpEl) return;
    const m = ntpEl;
    ntpEl = null;
    clearTimeout(ntpCloseTimer);
    if (ntpScroll) { ntpScroll.destroy(); ntpScroll = null; }
    page.querySelectorAll(".in-ntc-more.is-open").forEach(b => b.classList.remove("is-open"));
    if (instant || reduced()) {
      m.remove();
    } else {
      m.classList.remove("is-enter");
      m.classList.add("is-leave");
      ntpCloseTimer = setTimeout(() => m.remove(), ms("--dur-out") || 90);
    }
  }

  function destroyTab() {
    if (activeTabHandle && typeof activeTabHandle.destroy === "function") {
      try { activeTabHandle.destroy(); } catch (e) { reportError(e); }
    }
    activeTabHandle = null;
    if (activeTabCtx) {
      activeTabCtx.end();
      activeTabCtx = null;
    }
    activeTabKey = "";
  }

  function destroyShell() {
    closeNtp({ instant: true });
    closeMenu({ instant: true });
    destroyTab();
    nameSize.disconnect();
    actionSize.disconnect();
    navSizes.disconnect();
    if (navSlider) { navSlider.destroy(); navSlider = null; }
    shellNodes = null;
    lastHeadSig = "";
    lastNavSig = "";
    cachedAvatarKey = "";
    cachedAvatarEl = null;
    cachedAvatarFailed = false;
  }

  function renderLoading() {
    destroyShell();
    page.replaceChildren(h("div", { class: "in-skel" },
      h("div", { class: "in-skel-head" }, skeletonRows({ count: 2, widths: [48, 72] })),
      h("div", { class: "in-skel-body" },
        h("div", { class: "in-skel-side" }, skeletonRows({ count: 6, widths: [64, 52, 58, 70, 56, 48] })),
        h("div", { class: "in-skel-cp" }, skeletonRows({ count: 6, widths: [80, 62, 74, 58, 66, 44] })),
      ),
    ));
  }

  function renderMissing() {
    destroyShell();
    page.replaceChildren(pageState("missing", {
      name: instName,
      action: { label: tr("detail.home", "返回主页"), onClick: () => router.go("/") },
    }));
  }

  function renderError(err) {
    destroyShell();
    const node = errorState(tr("detail.loadFailed", "无法加载服务器信息"), err, {
      onRetry: async () => {
        renderLoading();
        await fetchAll();
      },
    });
    if (node) page.replaceChildren(h("div", { class: "in-err" }, node));
  }

  // ---- 服务器操作 ----
  // 启动要先查 Java 和端口，重启要等它真的停下来（最多 40 秒），后端才回话，等的时候点的那颗键（btn）转着。
  // 这中间页头随时可能重画，画出来的新键照 acting 接着转（见 paintHeader），做完再画一次收掉。
  // target 是点的时候那一台：等的时候可能已经换到别的服务器，不能拿 inst 现取
  async function act(kind, btn, target, run) {
    acting.set(target.name, kind);
    await busyWhile(btn, () => run(`/api/instances/${encodeURIComponent(target.name)}`)).finally(() => {
      acting.delete(target.name);
      lastHeadSig = "";
      paintHeader();
    });
  }

  async function startServer(btn) {
    if (!inst || acting.has(inst.name)) return;
    const target = inst;
    await act("start", btn, target, async url => {
      try {
        // 开启远程语音（#48）：该问的先问一次；点遮罩、按 Esc 是这次不开服（「改成 N 并启动」不问）
        if (await askVoiceBeforeStart(ctx, target) !== "start") return;
        await ctx.api.post(url + "/start");
        await fetchAll();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr(tr("detail.startFailed", "无法启动服务器"), e);
        await fetchAll().catch(err => { if (isLeft(err)) throw err; });
      }
    });
  }

  async function stopServer(btn) {
    if (!inst || acting.has(inst.name)) return;
    const target = inst;
    const online = Math.floor(Number(target.onlineCount) || 0);
    if (online > 0) {
      const choice = await ctx.wait(confirm({
        title: tr("card.stopConfirm", "停止「{name}」？", { name: target.name }),
        body: tr("card.stopPlayers", "当前有 {count} 名玩家在线，停止前会先保存存档。", { count: online }),
        icon: "warn",
        danger: true,
        width: 400,
        okText: tr("card.stopServer", "停止服务器"),
        cancelText: tr("home.notices.cancel", "取消"),
      }));
      if (choice !== "ok") return;
    }
    await act("stop", btn, target, async url => {
      try {
        await ctx.api.post(url + "/stop");
        await fetchAll();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr(tr("card.stopFailed", "无法停止服务器"), e);
      }
    });
  }

  async function restartServer(btn) {
    if (!inst || acting.has(inst.name)) return;
    await act("restart", btn, inst, async url => {
      try {
        await ctx.api.post(url + "/restart");
        await fetchAll();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr(tr("detail.restartFailed", "无法重启服务器"), e);
      }
    });
  }

  async function fixPortAndStart(nextPort) {
    if (!inst || !nextPort || acting.has(inst.name)) return;
    // 点的那颗可能在已经收起的浮层里：让页头的「启动」转着。没有「启动」就是已经不在停着的状态了，不用再启动
    const goBtn = shellNodes.head.querySelector(".in-btn-go");
    if (!goBtn) return;
    closeNtp({ instant: true });
    // 同一路由切到其他服务器时，原服务器的写入和启动请求仍会完成。
    const name = inst.name;
    const port = String(nextPort);
    await act("start", goBtn, inst, async url => {
      try {
        await ctx.api.put(url + "/properties", {
          pairs: [{ key: "server-port", value: port }],
        });
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr(instName === name
          ? tr("detail.changeFailed", "无法更换端口")
          : tr("detail.changeFailedOther", "无法更换服务器「{name}」的端口", { name }), e);
        return;
      }
      try {
        await ctx.api.post(url + "/start");
        toast(instName === name
          ? tr("detail.changed", "端口已改为 {port} 并开始启动", { port })
          : tr("detail.changedOther", "服务器「{name}」的端口已改为 {port}，正在启动", { name, port }));
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr(instName === name
          ? tr("detail.startFailedAfterChange", "端口已改为 {port}，但无法启动服务器", { port })
          : tr("detail.startFailedOther", "服务器「{name}」的端口已改为 {port}，但无法启动", { name, port }), e);
      }
      await fetchAll();
    });
  }

  async function dismissStartError() {
    if (!inst) return;
    try {
      await ctx.api.del(`/api/instances/${encodeURIComponent(inst.name)}/start-error`);
      await fetchAll();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr(tr("detail.dismissFailed", "无法关闭启动报错提示"), e);
    }
  }

  async function dismissMcdrNotice() {
    if (!inst) return;
    try {
      await ctx.api.del(`/api/instances/${encodeURIComponent(inst.name)}/mcdr-notice`);
      closeNtp({ instant: true });
      await fetchAll();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法关闭 MCDR 提示", e);
    }
  }

  // 去一个标签；focus 是到了以后要落光标的那一项，已经在那一页上就当场落
  async function goTab(t, s = "", { focus = "" } = {}) {
    if (focus) {
      if (activeTabKey === (s ? `${t}/${s}` : t) && activeTabHandle && typeof activeTabHandle.focusField === "function") {
        activeTabHandle.focusField(focus);
        return true;
      }
      if (!await router.confirmLeave()) return false;
      pendingFocus = focus;
    }
    router.go(instPath(t, s));
    return true;
  }

  // ---- 常驻提示计算（决策 A3：importPending 全核心生效） ----
  function computeNotices() {
    if (!inst) return [];
    const list = [];
    if (inst.status === "stopped" && inst.lastStartError) {
      const busy = inst.startPortBusy || null;
      const nextPort = busy && (busy.suggest || busy.suggested) > 0 ? (busy.suggest || busy.suggested) : 0;
      const fixLabel = nextPort
        ? tr("detail.suggest", "改为 {port} 并启动", { port: String(nextPort) })
        : (busy && busy.port > 0 && inst.kind !== "proxy" ? tr("detail.change", "改端口") : "");
      const onFix = nextPort
        ? () => ctx.run(() => fixPortAndStart(nextPort))
        : (busy && busy.port > 0 && inst.kind !== "proxy"
            ? () => { closeNtp({ instant: true }); ctx.run(() => goTab("settings", "common", { focus: "server-port" })); }
            : null);
      const error = msgText(inst.lastStartErrorMsg, inst.lastStartError);
      list.push({
        id: "start-error",
        short: tr("detail.previousFailure", "上次启动失败：{error}", { error }),
        full: tr("detail.previousError", "上次启动失败：{error}", { error }),
        raw: inst.lastStartError,
        fixLabel,
        onFix,
        copy: true,
        close: true,
        onClose: () => ctx.run(dismissStartError),
      });
    }
    if (inst.javaMissing) {
      list.push({
        id: "java-missing",
        short: tr("detail.javaMissing", "未找到该服务器配置的 Java"),
        full: inst.javaPath
          ? tr("detail.javaMissingDetail", "未找到该服务器配置的 Java（{jp}），当前无法启动。可能已被卸载或移动。", { jp: inst.javaPath })
          : tr("detail.javaMissingNoPath", "未找到该服务器配置的 Java，当前无法启动。可能已被卸载或移动。"),
        fixLabel: tr("detail.changeJava", "更换 Java"),
        onFix: () => { closeNtp({ instant: true }); router.go(instPath("settings", "jvm")); },
        copy: false,
        close: false,
      });
    }
    const pCount = pendingData.pending.length;
    const sCount = pendingData.skipped.length;
    const fallbackPending = Math.floor(Number(inst.importPending) || 0);
    const totalPending = pCount + sCount > 0 ? (pCount + sCount) : fallbackPending;
    if (inst.mcdr && inst.mcdr.note && !inst.mcdrNoticeDismissed) {
      const n = Math.floor(Number(inst.mcdr.plugins) || 0);
      const extra = n > 0
        ? `${inst.mcdr.pluginsAtLeast ? "至少认得出 " : "认得出 "}${n} 个 MCDR 插件文件。`
        : "";
      list.push({
        id: "mcdr",
        short: "有 MCDR 配置，直接启动不会加载 !! 插件",
        full: extra ? `${inst.mcdr.note}${extra}` : inst.mcdr.note,
        fixLabel: "",
        copy: false,
        close: true,
        closeLabel: "关闭 MCDR 提示",
        onClose: () => ctx.run(dismissMcdrNotice),
      });
    }
    if (totalPending > 0) {
      const short = pCount > 0
        ? `有 ${pCount} 个整合包文件没装上`
        : sCount > 0
          ? `有 ${sCount} 个整合包文件已跳过`
          : `有 ${totalPending} 个整合包文件没装上`;
      list.push({
        id: "import-pending",
        short,
        full: `${short}，缺失可能导致无法启动或玩家无法进入。`,
        fixLabel: "处理",
        onFix: () => {
          closeNtp({ instant: true });
          ctx.run(() => openPendingDialog(ctx, inst.name, {
            local,
            canManage,
            onChanged: next => {
              pendingData = next;
              paintHeader();
            },
          }));
        },
        copy: false,
        close: false,
      });
    }
    return list;
  }

  function openNtp(anchor, notices) {
    if (ntpEl) { closeNtp(); return; }
    if (!notices.length) return;
    const listEl = h("div", { class: "in-ntp-list" }, ...notices.map(n => h("div", { class: "in-ntp-row" },
      h("span", { html: icon("warn") }).firstElementChild,
      h("div", { class: "in-ntp-txt", text: n.full }),
      h("div", { class: "in-ntp-acts" },
        n.fixLabel ? h("button", { type: "button", class: "k-btn k-btn-sm", text: n.fixLabel, onclick: n.onFix }) : null,
        n.copy ? createCopyButton({ text: n.raw || n.full, label: tr("detail.copyError", "复制报错信息"), tip: tr("detail.copyErrorTip", "复制报错信息") }) : null,
        n.close ? h("button", {
          type: "button",
          class: "k-btn-ico",
          "aria-label": n.closeLabel || tr("detail.dismiss", "关闭提示"),
          "data-tip": n.closeLabel || tr("detail.dismissTip", "关闭提示"),
          html: icon("x"),
          onclick: () => { closeNtp({ instant: true }); n.onClose(); },
        }) : null,
      ),
    )));
    ntpEl = h("div", {
      class: "in-ntp" + (reduced() ? "" : " is-enter"),
      role: "dialog",
      "aria-label": tr("detail.notices", "常驻提示"),
    }, listEl);
    document.body.appendChild(ntpEl);
    ntpScroll = attachVScroll(listEl);

    const k = zoomK();
    const r = anchor.getBoundingClientRect();
    const w = ntpEl.offsetWidth || 460;
    const left = Math.min(Math.max(8, Math.round(r.left / k)), Math.max(8, viewW() - w - 8));
    ntpEl.style.left = `${left}px`;
    ntpEl.style.top = `${Math.round(r.bottom / k + 6)}px`;
    anchor.querySelectorAll(".in-ntc-more").forEach(b => b.classList.add("is-open"));
    ntpScroll.paint();
  }

  // ---- 壳层渲染与局部更新 ----
  function ensureShell() {
    if (shellNodes) return shellNodes;
    const head = h("section", { class: "in-head" });
    const snav = h("aside", { class: "in-snav k-side", "aria-label": tr("detail.navigation", "服务器功能导航") });
    const cp = h("div", { class: "in-cp" });
    const body = h("div", { class: "in-body" }, snav, cp);
    page.replaceChildren(head, body);
    navSlider = createSlider(snav, { itemSelector: ".in-tab.is-on", axis: "y", narrowAxis: "x", narrowFollow: ".in-sub.is-on" });
    shellNodes = { head, snav, cp };
    return shellNodes;
  }

  let headLiveNodes = null;

  async function askReinstall() {
    if (!activeTabHandle?.reinstallTargetDirty?.()) return openReinstallCoreDialog(ctx, inst);
    // 重装说明取决于实际保存的 Java 和构建。先处理草稿，再取后端的判断，不能沿用轮询缓存。
    const tab = activeTabCtx, name = inst.name;
    if (!await tab.wait(router.confirmLeave({ within: true }))) return;
    try {
      const list = await tab.api.get("/api/instances");
      const current = (list || []).find(x => x.name === name);
      if (!current || router.unsaved()) return;
      const why = reinstallWhyOf(current);
      if (why) return toast(why);
      return openReinstallCoreDialog(tab, current);
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr(tr("detail.reinstallFailed", "无法重新安装核心"), e);
    }
  }

  function getAvatarNode(targetInst) {
    const url = targetInst.iconUrl || "";
    const key = `${targetInst.name}|${targetInst.core}|${url}`;
    const fallback = () => h("span", { html: avatar(coreKeyOf(targetInst.core), "", 32) }).firstElementChild;
    if (cachedAvatarEl && cachedAvatarKey === key && !cachedAvatarFailed) {
      return cachedAvatarEl;
    }
    if (cachedAvatarKey === key && cachedAvatarFailed) {
      return fallback();
    }
    cachedAvatarKey = key;
    cachedAvatarFailed = false;
    if (!url) {
      cachedAvatarEl = fallback();
      return cachedAvatarEl;
    }
    const src = url.startsWith("/") ? streamURL(url) : url;
    const img = h("img", { src, alt: "", draggable: "false" });
    const wrap = h("span", { class: "px-avatar is-icon", "aria-hidden": "true" }, img);
    img.addEventListener("error", () => {
      if (cachedAvatarEl !== wrap) return;
      cachedAvatarFailed = true;
      const fb = fallback();
      cachedAvatarEl = fb;
      if (wrap.isConnected) wrap.replaceWith(fb);
    }, { once: true });
    cachedAvatarEl = wrap;
    return wrap;
  }

  function patchHeaderLive() {
    if (!inst || !headLiveNodes) return;
    const st = inst.status || "stopped";
    if ((st === "running" || st === "stopping") && headLiveNodes.playersV && headLiveNodes.upV) {
      const up = formatUptime(inst.uptimeSec);
      const pHtml = playersHTML(inst);
      const uHtml = `${esc(up.main)}${up.unit ? `<small>${esc(up.unit)}</small>` : ""}`;
      if (headLiveNodes.playersV.innerHTML !== pHtml) headLiveNodes.playersV.innerHTML = pHtml;
      if (headLiveNodes.upV.innerHTML !== uHtml) headLiveNodes.upV.innerHTML = uHtml;
    } else if (st === "starting" && headLiveNodes.bootSec) {
      const sec = tr("detail.seconds", "{seconds} 秒", { seconds: Math.max(0, Math.floor(Number(inst.uptimeSec) || 0)) });
      if (headLiveNodes.bootSec.textContent !== sec) headLiveNodes.bootSec.textContent = sec;
    } else if (headLiveNodes.lastV && headLiveNodes.totalV) {
      const last = formatRelativeTime(inst.lastStartedAt);
      const total = formatTotalHours(inst.totalUptimeSec);
      const tHtml = `${esc(total.main)}<small>${esc(total.unit)}</small>`;
      if (headLiveNodes.lastV.textContent !== last) headLiveNodes.lastV.textContent = last;
      if (headLiveNodes.totalV.innerHTML !== tHtml) headLiveNodes.totalV.innerHTML = tHtml;
    }
  }

  function paintHeader() {
    if (!inst || !shellNodes) return;
    const pinned = pins.has(inst.name);
    const addr = getAddrInfo(inst, tunnels, lanIP);
    const notices = computeNotices();
    const sig = JSON.stringify([
      inst.name, inst.core, inst.mc || "", inst.kind || "", inst.status, inst.iconUrl || "",
      inst.startStep || "", pinned, local, addr.kind, addr.addr, addr.reason,
      notices.map(n => [n.id, n.short, n.full, n.raw, n.fixLabel, n.id === "mcdr" ? (inst.mcdr && inst.mcdr.plugins) : ""]),
    ]);
    if (sig === lastHeadSig) {
      patchHeaderLive();
      return;
    }
    lastHeadSig = sig;
    headLiveNodes = {};

    const st = inst.status || "stopped";
    const cover = h("div", { class: "in-cover", "data-core": coreKeyOf(inst.core) });
    cover.appendChild(getAvatarNode(inst));
    cover.appendChild(h("div", { class: "in-title" },
      h("div", { class: "in-nm", text: inst.name }),
      h("div", { class: "in-meta", text: `${serverCoreLabel(inst.core)} · ${inst.mc || ""}` }),
    ));

    if (st === "running" || st === "stopping") {
      const up = formatUptime(inst.uptimeSec);
      const playersV = h("div", { class: "in-kv-v is-ok", html: playersHTML(inst) });
      const upV = h("div", { class: "in-kv-v", html: `${esc(up.main)}${up.unit ? `<small>${esc(up.unit)}</small>` : ""}` });
      headLiveNodes = { playersV, upV };
      const playerBlk = h(inst.kind === "proxy" ? "div" : "button", {
        type: inst.kind === "proxy" ? undefined : "button",
        class: "in-cb in-kv" + (inst.kind === "proxy" ? "" : " is-go"),
        "data-tip": inst.kind === "proxy" ? undefined : tr("detail.playersTip", "前往「玩家」"),
        onclick: inst.kind === "proxy" ? undefined : () => router.go(instPath("players")),
      },
        h("div", { class: "in-kv-k", text: tr("detail.players", "在线人数") }),
        playersV,
      );
      const upBlk = h("div", { class: "in-cb in-kv" },
        h("div", { class: "in-kv-k", text: tr("detail.uptime", "运行时间") }),
        upV,
      );
      cover.append(playerBlk, upBlk);
    } else if (st === "starting") {
      // 步骤同首页大卡（pages/home/cards.js）：进了「启动中」时 Java 已经找好，总是打勾；「加载存档」等 startStep 是 world 才加粗；
      // 代理端没有存档，没有这一步
      const sec = tr("detail.bootSeconds", "{seconds} 秒", { seconds: Math.max(0, Math.floor(Number(inst.uptimeSec) || 0)) });
      const bootSec = h("span", { class: "in-boot-sec", text: sec });
      headLiveNodes = { bootSec };
      const dot = () => h("span", { text: "·" });
      cover.appendChild(h("div", { class: "in-cb in-boot" },
        h("div", { class: "in-boot-bar" }, h("i")),
        h("div", { class: "in-boot-steps" },
          h("span", { class: "in-boot-done" }, tr("detail.java", "准备 Java"), h("span", { html: icon("check") }).firstElementChild),
          dot(),
          ...(inst.kind === "proxy" ? [] : [h("span", { class: inst.startStep === "world" ? "is-cur" : "", text: tr("detail.world", "加载存档") }), dot()]),
          h("span", { text: tr("detail.ready", "就绪") }),
          bootSec,
        ),
      ));
    } else {
      const total = formatTotalHours(inst.totalUptimeSec);
      const lastV = h("div", { class: "in-kv-v", text: formatRelativeTime(inst.lastStartedAt) });
      const totalV = h("div", { class: "in-kv-v", html: `${esc(total.main)}<small>${esc(total.unit)}</small>` });
      headLiveNodes = { lastV, totalV };
      cover.append(
        h("div", { class: "in-cb in-kv" },
          h("div", { class: "in-kv-k", text: tr("detail.last", "上次启动") }),
          lastV,
        ),
        h("div", { class: "in-cb in-kv" },
          h("div", { class: "in-kv-k", text: tr("detail.total", "时长总计") }),
          totalV,
        ),
      );
    }

    const pinBtn = h("button", {
      type: "button",
      class: "in-rb is-pin" + (pinned ? " is-on" : ""),
      "aria-pressed": String(pinned),
      "aria-label": pinned ? tr("detail.unpin", "取消收藏") : tr("detail.pin", "收藏"),
      "data-tip": pinned ? tr("detail.unpinTip", "取消收藏") : tr("detail.pinTip", "收藏"),
      html: icon(pinned ? "starOn" : "star"),
      onclick: () => {
        pins = togglePin(inst.name);
        lastHeadSig = "";
        paintHeader();
      },
    });
    const moreBtn = h("button", {
      type: "button",
      class: "in-rb",
      "aria-label": tr("detail.more", "更多操作"),
      "data-tip": tr("detail.moreTip", "更多"),
      html: icon("more"),
      onclick: e => {
        e.stopPropagation();
        const stopped = inst.status === "stopped";
        const rcWhy = reinstallWhyOf(inst);
        openMenu(moreBtn, [
          ...(env.isLinux ? [] : [{ // Linux 上打不开服务器上的文件夹：不出这一项（作者 12-16 定）
            label: tr("detail.folder", "打开服务器文件夹"),
            icon: "folder",
            disabled: !local,
            reason: !local ? tr("detail.local", "仅支持在运行 MineDeck 的电脑上打开文件夹") : "",
            onSelect: () => ctx.run(async () => {
              try {
                await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/opendir`);
              } catch (err) {
                if (isLeft(err)) throw err;
                toastErr(tr("detail.folderFailed", "无法打开文件夹"), err);
              }
            }),
          }]),
          {
            label: tr("detail.export", "导出交接包…"),
            icon: "share",
            disabled: !stopped,
            reason: !stopped ? tr("detail.stopExport", "需先停止服务器") : "",
            onSelect: () => ctx.run(() => openExportDialog(ctx, inst, { local })),
          },
          {
            // B5-34：开着时同导出、删除灰着；核心是「其他」、没记下构建号的灰着说后端给的原因
            label: tr("detail.reinstall", "重新安装核心…"),
            icon: "refresh",
            disabled: !!rcWhy,
            reason: rcWhy,
            onSelect: () => ctx.run(askReinstall),
          },
          {
            label: tr("detail.cases", "故障记录…"),
            icon: "clock",
            onSelect: () => ctx.run(() => openCaseList({ wait: ctx.wait, inst: inst.name })),
          },
          { sep: true },
          {
            label: tr("detail.delete", "删除服务器…"),
            icon: "trash",
            danger: true,
            disabled: !stopped,
            reason: !stopped ? tr("detail.stopFirst", "需先停止服务器") : "",
            onSelect: () => ctx.run(() => openDeleteDialog(ctx, inst, () => router.go("/"))),
          },
        ], { align: "right", minWidth: 208 });
      },
    });
    cover.appendChild(h("div", { class: "in-cb in-tools" }, pinBtn, moreBtn));

    // 第二排操作条
    const stCls = st === "running" ? "is-ok" : (st === "starting" || st === "stopping") ? "is-warm" : "is-off";
    const stLabel = st === "running" ? tr("detail.running", "运行中")
      : st === "starting" ? tr("detail.starting", "启动中")
      : st === "stopping" ? tr("detail.stopping", "停止中")
      : tr("detail.stopped", "已停止");
    const stBadge = h("span", { class: `in-stbr ${stCls}` }, h("i", { "aria-hidden": "true" }), document.createTextNode(stLabel));

    // 操作做到一半页头重画的，对应的那颗接着转
    const doing = acting.get(inst.name);
    const actBtn = (kind, cls, ico, text, go) => {
      const on = doing === kind;
      const btn = h("button", { type: "button", class: cls, "aria-busy": on ? "true" : undefined, onclick: () => ctx.run(() => go(btn)) },
        h("span", { class: "k-btn-lbl", html: on ? icon("spinner", "k-spin") : icon(ico) }, text));
      return btn;
    };
    const restartBtn = actBtn("restart", "k-btn", "refresh", tr("detail.restart", "重启"), restartServer);
    if (st !== "running" && doing !== "restart") setHold(restartBtn, tr("detail.restartTip", "服务器运行中才能重启"));

    const mainBtn = st === "stopped"
      ? actBtn("start", "k-btn in-btn-go", "play", tr("detail.start", "启动"), startServer)
      : actBtn("stop", "k-btn k-btn-sdg", "stop", tr("detail.stop", "停止"), stopServer);

    const address = addressText("in-addr-v", addr.addr || addr.label);
    // IPv6 已按组保留端口。域名在窄屏也要避免把端口拆成两段。
    if (language && language.lang !== "zh-CN" && addr.addr && !addr.addr.startsWith("[")) {
      const split = addr.addr.lastIndexOf(":");
      if (split > 0) address.replaceChildren(addr.addr.slice(0, split), h("wbr"), h("span", { text: addr.addr.slice(split) }));
    }
    const addrGo = h("button", {
      type: "button",
      class: "in-addr-go",
      "data-tip": st === "running" || !addr.addr ? tr("detail.address", "前往「联机」查看全部地址") : tr("detail.addressDisabled", "启动后可用此地址连接，前往「联机」查看全部地址"),
      onclick: () => router.go(instPath("net")),
    },
      h("span", { html: icon(addr.kind === "public" ? "globe" : "link") }).firstElementChild,
      address,
    );
    const addrCopy = addr.addr
      ? createCopyButton({ text: addr.addr, label: addr.label, tip: addr.tip })
      : null;
    const addrPill = h("span", { class: "in-addr" + (st === "running" && addr.addr ? "" : " is-off") }, addrGo, addrCopy);

    let ntcPill = null;
    if (notices.length) {
      const top = notices[0];
      const more = notices.length - 1;
      ntcPill = h("span", { class: "in-ntc" },
        h("span", { html: icon("warn") }).firstElementChild,
        h("button", {
          type: "button",
          class: "in-ntc-t",
          "data-tip": tr("detail.full", "查看全文"),
          text: top.short,
          onclick: e => { e.stopPropagation(); openNtp(ntcPill, notices); },
        }),
        h("span", { class: "in-ntc-acts" },
          top.fixLabel ? h("button", { type: "button", class: "k-btn k-btn-sm", text: top.fixLabel, onclick: top.onFix }) : null,
          more > 0 ? h("button", {
            type: "button",
            class: "in-ntc-more",
            "data-tip": tr("detail.moreNotices", "还有 {more} 条提示", { more }),
            text: `+${language?.formatNumber(more) ?? more}`,
            onclick: e => { e.stopPropagation(); openNtp(ntcPill, notices); },
          }) : null,
          top.close ? h("button", {
            type: "button",
            class: "in-rb",
            "aria-label": top.closeLabel || tr("detail.close", "关闭提示"),
            "data-tip": top.closeLabel || tr("detail.closeTip", "关闭提示"),
            html: icon("x"),
            onclick: top.onClose,
          }) : null,
        ),
      );
    }

    const acts = h("div", { class: "in-acts" }, stBadge, restartBtn, mainBtn, addrPill, ntcPill, h("span", { class: "k-sp" }));
    shellNodes.head.replaceChildren(cover, acts);
    nameSize.disconnect();
    actionSize.disconnect();
    nameSize.observe(cover.querySelector(".in-nm"));
    actionSize.observe(acts);
    for (const el of acts.querySelectorAll("button")) actionSize.observe(el);
  }

  function paintNavAndTab({ animateSlide = true } = {}) {
    if (!inst || !shellNodes) return;
    const tabs = tabsOf(inst);
    const { tab, sub, redirected } = resolveTab(tabs, reqTab, reqSub);
    if (redirected) {
      reqTab = tab;
      reqSub = sub;
      router.go(instPath(tab, sub), { replace: true });
      return;
    }

    const navSig = JSON.stringify([tabs.map(t => [t.id, t.label, t.subs || null]), tab, sub]);
    if (navSig !== lastNavSig) {
      lastNavSig = navSig;
      const hl = navSlider ? navSlider.el : null;
      const items = [];
      for (const t of tabs) {
        const on = t.id === tab;
        items.push(h("button", {
          type: "button",
          class: "in-tab" + (on ? " is-on" : ""),
          "data-tab": t.id,
          "aria-current": on ? "page" : undefined,
          onclick: () => {
            const defSub = t.subs && t.subs.length ? t.subs[0][0] : "";
            router.go(instPath(t.id, defSub));
          },
        }, h("span", { html: icon(t.ic) }).firstElementChild, document.createTextNode(t.label)));

        // 仅展开当前选中、且多于 1 个子页的分组（detail.html subsOf）
        if (on && t.subs && t.subs.length > 1) {
          items.push(h("div", { class: "in-subs" }, ...t.subs.map(([sid, slbl]) => h("button", {
            type: "button",
            class: "in-sub" + (sid === sub ? " is-on" : ""),
            "data-sub": sid,
            "aria-current": sid === sub ? "page" : undefined,
            text: slbl,
            onclick: () => router.go(instPath(t.id, sid)),
          }))));
        }
      }
      shellNodes.snav.replaceChildren(...(hl ? [hl] : []), ...items);
      navSizes.disconnect();
      navMeasured = false;
      for (const item of items) navSizes.observe(item);
      if (navSlider) requestAnimationFrame(() => { if (navSlider) navSlider.place(animateSlide); });
    }

    const tabKey = sub ? `${tab}/${sub}` : tab;
    if (tabKey === activeTabKey) {
      if (activeTabHandle && typeof activeTabHandle.onInstUpdate === "function") {
        activeTabHandle.onInstUpdate(inst, local, canManage);
      }
      return;
    }

    destroyTab();
    activeTabKey = tabKey;
    const mySeq = ++tabMountSeq;
    const childCtx = ctx.child(shellNodes.cp);
    activeTabCtx = childCtx;
    const tabShell = {
      name: inst.name,
      getInst: () => inst,
      isLocal: () => local,
      canManage: () => canManage,
      getTunnels: () => tunnels,
      getTunnelsError: () => tunnelsLoadErr,
      getLanIP: () => lanIP,
      getPending: () => pendingData,
      // 重新取页头和各标签用的数据。refresh() 给要等它取完再往下走的地方：离开这一页以后抛 PageLeft，await 它的到这里就停下。
      // 存完、操作完顺手刷一下、不等它的，用 refreshNoWait()：离开了就算了（同 update 里的 ctx.run(fetchAll)），
      // 不在控制台冒一条没人接的 PageLeft；别的错照旧冒出来。它不返回 Promise，要等就用 refresh()。
      refresh: () => fetchAll(),
      refreshNoWait: () => { ctx.run(fetchAll); },
      goTab,
      consumeFocus: () => {
        const f = pendingFocus;
        pendingFocus = "";
        return f;
      },
      openPending: () => openPendingDialog(ctx, inst.name, {
        local,
        canManage,
        onChanged: next => { pendingData = next; paintHeader(); },
      }),
    };

    if (tabKey === "console") {
      activeTabHandle = mountConsole(childCtx, tabShell);
    } else if (TAB_LOADERS[tabKey]) {
      const loadTab = () => {
        shellNodes.cp.replaceChildren(skeletonRows({ count: 6, widths: [72, 54, 66, 48, 60, 42] }));
        return childCtx.run(async () => {
          try {
            const mod = await TAB_LOADERS[tabKey]();
            if (mySeq !== tabMountSeq || activeTabCtx !== childCtx) return;
            if (mod && Array.isArray(mod.styles) && mod.styles.length) {
              await router.loadStyles(mod.styles);
            }
            if (mySeq !== tabMountSeq || activeTabCtx !== childCtx) return;
            if (mod && typeof mod.mount === "function") {
              const handle = await mod.mount(childCtx, tabShell);
              if (mySeq !== tabMountSeq || activeTabCtx !== childCtx) {
                if (handle && typeof handle.destroy === "function") handle.destroy();
                return;
              }
              activeTabHandle = handle;
            }
          } catch (e) {
            if (isLeft(e)) return;
            if (mySeq !== tabMountSeq || activeTabCtx !== childCtx) return;
            const node = errorState(tr("detail.pageFailed", "无法加载此页面"), e, { onRetry: loadTab });
            if (node) shellNodes.cp.replaceChildren(h("div", { class: "in-cp-ph" }, node));
          }
        });
      };
      loadTab();
    } else {
      shellNodes.cp.replaceChildren(h("div", { class: "in-cp-ph" }, emptyState({
        icon: "info",
        title: tr("detail.pageUnavailable", "页面不可用"),
        subtitle: tr("detail.tabUnavailable", "当前标签不适用于此服务器类型。"),
      })));
    }
  }

  let fetchSeq = 0;
  let tunnelsLoadErr = null;

  async function fetchAll() {
    const seq = ++fetchSeq;
    const targetName = instName;
    let instRes;
    let tunErr = null;
    try {
      const [ir, tu, pend] = await Promise.all([
        ctx.api.get("/api/instances", { full: true }),
        ctx.api.get("/api/tunnels").catch(e => { if (isLeft(e)) throw e; tunErr = e; return null; }),
        ctx.api.get(`/api/instances/${encodeURIComponent(targetName)}/import-pending`).catch(e => { if (isLeft(e)) throw e; return null; }),
      ]);
      instRes = ir;
      if (seq !== fetchSeq || targetName !== instName) return;
      if (Array.isArray(tu)) {
        tunnels = tu;
        tunnelsLoadErr = null;
      } else if (tunErr) {
        tunnelsLoadErr = tunErr;
      }
      if (pend && typeof pend === "object") {
        pendingData = {
          pending: Array.isArray(pend.pending) ? pend.pending : [],
          skipped: Array.isArray(pend.skipped) ? pend.skipped : [],
        };
      }
    } catch (e) {
      if (isLeft(e)) throw e;
      if (seq !== fetchSeq || targetName !== instName) return;
      if (e && e.needLogin) return;
      if (!firstLoaded) renderError(e);
      return;
    }

    const list = Array.isArray(instRes && instRes.data) ? instRes.data : [];
    local = instRes.local !== false;
    canManage = Boolean(appInfo.value?.canManage ?? instRes.canManage ?? local);
    servers.set(list);
    const found = list.find(x => x && x.name === instName) || null;
    firstLoaded = true;

    if (!found) {
      inst = null;
      renderMissing();
      return;
    }

    inst = found;
    ensureShell();
    paintHeader();
    paintNavAndTab({ animateSlide: false });
  }

  // 程序信息变了就重算页头的联机地址：局域网 IP 变了要换，Linux 无界面版的公网地址（publicHost、headless，见
  // core/public-host.js）变了或比页面晚到也要换。paintHeader 自己按签名比对，地址没变什么都不动。
  ctx.sub(appInfo, info => {
    lanIP = pickLanIP(info && info.ips);
    if (inst) paintHeader();
  });

  ctx.on(document, "click", e => {
    if (ntpEl && !ntpEl.contains(e.target) && !(e.target instanceof Element && e.target.closest(".in-ntc"))) {
      closeNtp();
    }
  });

  ctx.on(document, "keydown", e => {
    if (e.key === "Escape" && ntpEl) closeNtp();
  });

  renderLoading();
  ctx.poll(fetchAll, 3000);

  return {
    update(params, { again } = {}) {
      const nextName = params.name || "";
      const nextTab = params.tab || "console";
      const nextSub = params.sub || "";
      if (nextName !== instName) {
        instName = nextName;
        reqTab = nextTab;
        reqSub = nextSub;
        inst = null;
        tunnelsLoadErr = null;
        pendingData = { pending: [], skipped: [] };
        firstLoaded = false;
        renderLoading();
        ctx.run(fetchAll);
        return;
      }
      if (again) {
        reqTab = "console";
        reqSub = "";
      } else {
        reqTab = nextTab;
        reqSub = nextSub;
      }
      if (inst && shellNodes) paintNavAndTab({ animateSlide: true });
    },
    unmount() {
      destroyShell();
    },
  };
}
