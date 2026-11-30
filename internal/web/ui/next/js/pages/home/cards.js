// 首页大卡区与「其他」小块区：排序、分栏、大卡与小块渲染、损坏配置只读小块、启停、复制地址、文件夹菜单与方案 1 删除入口。

import { isLeft } from "../../core/api.js";
import { esc, h } from "../../core/dom.js";
import * as router from "../../core/router.js";
import { confirm } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { setIdle } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { avatar, CORE_COLORS } from "../../lib/pixel16.js";
import { openDeleteDialog } from "./delete.js";
import {
  coreLabel,
  formatRelativeTime,
  formatTotalHours,
  formatUptime,
  getAddrInfo,
} from "./util.js";

const MOD_CORES = new Set(["fabric", "forge", "neoforge", "mohist", "banner"]);
const PLUGIN_CORES = new Set(["paper", "purpur", "leaves", "folia", "mohist", "banner", "velocity", "waterfall"]);

const isActive = s => s.status === "running" || s.status === "starting" || s.status === "stopping";
const lastStartTs = s => Date.parse(s.lastStartedAt || s.createdAt || "") || 0;
const totalUptime = s => Number(s.totalUptimeSec ?? s.uptimeSec ?? 0) || 0;

function cmpRecent(a, b) {
  const actDiff = (isActive(b) ? 1 : 0) - (isActive(a) ? 1 : 0);
  if (actDiff) return actDiff;
  const tsDiff = lastStartTs(b) - lastStartTs(a);
  if (tsDiff) return tsDiff;
  return (Number(b.uptimeSec) || 0) - (Number(a.uptimeSec) || 0);
}

function cmpHours(a, b) {
  const diff = totalUptime(b) - totalUptime(a);
  if (diff) return diff;
  return cmpRecent(a, b);
}

function cmpPin(pins) {
  return (a, b) => {
    const pinDiff = (pins.has(b.name) ? 1 : 0) - (pins.has(a.name) ? 1 : 0);
    if (pinDiff) return pinDiff;
    return cmpRecent(a, b);
  };
}

/** 按当前展示模式排序并拆出大卡区与「其他」区。 */
export function partitionInstances(list, mode, pins) {
  const arr = list.slice();
  if (mode === "hours") arr.sort(cmpHours);
  else if (mode === "pin") arr.sort(cmpPin(pins));
  else arr.sort(cmpRecent);

  const pinned = arr.filter(s => pins.has(s.name));
  const manyPinned = mode === "pin" && pinned.length > 3;
  const top = manyPinned ? pinned : arr.slice(0, 3);
  const rest = manyPinned ? arr.filter(s => !pins.has(s.name)) : arr.slice(3);
  return { top, rest, manyPinned, pinnedCount: pinned.length };
}

function coreKeyOf(core) {
  return Object.prototype.hasOwnProperty.call(CORE_COLORS, core) ? core : "unknown";
}

function avatarHTML(inst, cls = "") {
  if (inst.iconUrl) {
    return `<span class="px-avatar is-icon${cls ? " " + cls : ""}" aria-hidden="true"><img src="${esc(inst.iconUrl)}" alt="" draggable="false"></span>`;
  }
  return avatar(coreKeyOf(inst.core), cls, 32);
}

function buildFolderItems(inst, local, ctx) {
  const items = [{ header: "打开文件夹" }];
  const addDir = (label, ic, sub, backupDir = "") => {
    items.push({
      label,
      icon: ic,
      disabled: !local,
      reason: !local ? "仅支持在运行 MineDeck 的电脑上打开文件夹" : "",
      onSelect: () => ctx.run(async () => {
        try {
          if (backupDir) {
            await ctx.api.post("/api/openpath", { path: backupDir });
          } else {
            const q = sub ? `?sub=${encodeURIComponent(sub)}` : "";
            await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/opendir${q}`);
          }
        } catch (e) {
          if (isLeft(e)) throw e;
          const raw = String((e && (e.raw || e.message)) || "");
          if (backupDir && (e.status === 400 || e.status === 404 || /不存在|找不到|not exist|no such/i.test(raw))) {
            toast("还没有创建过备份，备份文件夹尚未生成");
          } else {
            toastErr("无法打开文件夹", e);
          }
        }
      }),
    });
  };

  addDir("服务器文件夹", "folder", "");
  if (MOD_CORES.has(inst.core)) addDir("模组", "package", "mods");
  if (PLUGIN_CORES.has(inst.core)) addDir("插件", "plug", "plugins");
  if (inst.kind !== "proxy") addDir("存档", "globe", "world");
  addDir("日志", "doc", "logs");
  if (inst.kind !== "proxy") addDir("崩溃报告", "warn", "crash-reports");
  if (inst.kind !== "proxy" && inst.backupDir) addDir("备份", "camera", "", inst.backupDir);
  return items;
}

/** 构造服务器卡片操作处理器（启停、文件夹菜单、删除、收藏、复制地址）。 */
export function createCardActions(ctx, { onRefresh, onTogglePin }) {
  const busy = new Set();

  async function startServer(inst) {
    if (busy.has(inst.name)) return;
    busy.add(inst.name);
    try {
      await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/start`);
      await onRefresh();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法启动服务器", e);
      await onRefresh().catch(err => { if (isLeft(err)) throw err; });
    } finally {
      busy.delete(inst.name);
    }
  }

  async function stopServer(inst) {
    if (busy.has(inst.name)) return;
    const online = Math.floor(Number(inst.onlineCount) || 0);
    if (online > 0) {
      const choice = await ctx.wait(confirm({
        title: `停止「${inst.name}」？`,
        body: `当前有 ${online} 名玩家在线，停止前会先保存存档。`,
        icon: "warn",
        danger: true,
        width: 400,
        okText: "停止服务器",
        cancelText: "取消",
      }));
      if (choice !== "ok") return;
    }
    busy.add(inst.name);
    try {
      await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/stop`);
      await onRefresh();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法停止服务器", e);
    } finally {
      busy.delete(inst.name);
    }
  }

  function openMore(anchor, inst, local) {
    const items = [
      ...buildFolderItems(inst, local, ctx),
      { sep: true },
      {
        label: "删除服务器…",
        icon: "trash",
        danger: true,
        disabled: inst.status !== "stopped",
        reason: inst.status !== "stopped" ? "请先停止服务器再删除" : "",
        onSelect: () => ctx.run(() => openDeleteDialog(ctx, inst, onRefresh)),
      },
    ];
    openMenu(anchor, items, { align: "right", minWidth: 210 });
  }

  async function openBrokenDir(broken) {
    try {
      await ctx.api.post(`/api/instances/${encodeURIComponent(broken.id)}/opendir`);
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法打开文件夹", e);
    }
  }

  function renderBigCard(inst, { pinned, tunnels, lanIP, local }) {
    const coreKey = coreKeyOf(inst.core);
    const consoleHref = `#/inst/${encodeURIComponent(inst.name)}/console`;
    const addr = getAddrInfo(inst, tunnels, lanIP);

    const badges = [];
    const pending = Math.floor(Number(inst.importPending) || 0);
    if (pending > 0) {
      badges.push(h("button", {
        type: "button",
        class: "hm-warn-badge is-pending",
        "aria-label": `整合包中有 ${pending} 个文件未装上`,
        "data-tip": `整合包中有 ${pending} 个文件未装上，点击进入详情页处理`,
        html: `${icon("warn")}<span>${pending}</span>`,
        onclick: e => {
          e.stopPropagation();
          router.go(`/inst/${encodeURIComponent(inst.name)}/console`);
        },
      }));
    }
    if (inst.javaMissing) {
      badges.push(h("button", {
        type: "button",
        class: "hm-warn-badge is-java",
        "aria-label": "找不到 Java",
        "data-tip": "找不到这台服务器配置的 Java，点击前往设置更换",
        html: icon("warn"),
        onclick: e => {
          e.stopPropagation();
          router.go(`/inst/${encodeURIComponent(inst.name)}/jvm`);
        },
      }));
    }
    if (inst.status === "stopped" && inst.lastStartError) {
      badges.push(h("button", {
        type: "button",
        class: "hm-warn-badge is-err",
        "aria-label": "上次启动失败",
        "data-tip": `上次未能启动：${inst.lastStartError}`,
        html: icon("warn"),
        onclick: e => {
          e.stopPropagation();
          router.go(`/inst/${encodeURIComponent(inst.name)}/console`);
        },
      }));
    }

    const pinBtn = h("button", {
      type: "button",
      class: "hm-pin" + (pinned ? " is-on" : ""),
      "aria-label": pinned ? "取消收藏" : "收藏",
      "aria-pressed": String(pinned),
      "data-tip": pinned ? "取消收藏" : "收藏",
      html: icon(pinned ? "starOn" : "star"),
      onclick: e => {
        e.stopPropagation();
        onTogglePin(inst.name);
      },
    });
    const moreBtn = h("button", {
      type: "button",
      class: "hm-more",
      "aria-label": "更多操作",
      "aria-haspopup": "menu",
      "aria-expanded": "false",
      "data-tip": "更多",
      html: icon("more"),
      onclick: e => {
        e.stopPropagation();
        openMore(moreBtn, inst, local);
      },
    });

    const cover = h("div", { class: "hm-cover" },
      h("span", { html: avatarHTML(inst) }).firstElementChild,
      h("div", { class: "hm-title" },
        h("div", { class: "hm-nm-row" },
          h("a", { class: "hm-lc-nm", href: consoleHref, text: inst.name }),
          ...badges,
        ),
        h("div", { class: "hm-meta", text: `${coreLabel(inst.core)}${inst.mc ? ` · ${inst.mc}` : ""}` }),
      ),
      h("div", { class: "hm-tools" }, pinBtn, moreBtn),
    );

    let mid;
    let statusEl;
    let powerBtn;

    if (inst.status === "running") {
      const up = formatUptime(inst.uptimeSec);
      const playersHtml = `${Math.floor(Number(inst.onlineCount) || 0)}${inst.maxPlayers > 0 ? `<small>/${inst.maxPlayers}</small>` : ""}`;
      const upHtml = `${esc(up.main)}${up.unit ? `<small>${esc(up.unit)}</small>` : ""}`;
      mid = h("div", { class: "hm-stats" },
        h("div", null,
          h("div", { class: "hm-stats-k", text: "在线人数" }),
          h("div", { class: "hm-stats-v is-ok", html: playersHtml }),
        ),
        h("div", null,
          h("div", { class: "hm-stats-k", text: "运行时间" }),
          h("div", { class: "hm-stats-v", html: upHtml }),
        ),
      );
      statusEl = h("span", { class: "hm-stbr is-ok", html: "<i></i>运行中" });
      powerBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sdg hm-act-btn",
        html: `${icon("stop")}<span>停止</span>`,
        onclick: e => { e.stopPropagation(); ctx.run(() => stopServer(inst)); },
      });
    } else if (inst.status === "starting" || inst.status === "stopping") {
      const sec = Math.max(0, Math.floor(Number(inst.uptimeSec) || 0));
      const isStop = inst.status === "stopping";
      mid = h("div", { class: "hm-boot" },
        h("div", { class: "hm-bar", html: "<i></i>" }),
        h("div", {
          class: "hm-steps",
          html: isStop
            ? `<span>保存存档</span><span>·</span><b>正在停止</b><span class="hm-steps-sec">${sec} 秒</span>`
            : `<span>准备 Java</span><span>·</span><b>加载存档</b><span>·</span><span>就绪</span><span class="hm-steps-sec">${sec} 秒</span>`,
        }),
      );
      statusEl = h("span", { class: "hm-stbr is-warm", html: `<i></i>${isStop ? "停止中" : "启动中"}` });
      powerBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sdg hm-act-btn",
        html: `${icon("stop")}<span>${isStop ? "停止中" : "停止"}</span>`,
        onclick: e => { e.stopPropagation(); ctx.run(() => stopServer(inst)); },
      });
      if (isStop) setIdle(powerBtn, true, "服务器正在停止中");
    } else {
      const last = formatRelativeTime(inst.lastStartedAt);
      const total = formatTotalHours(inst.totalUptimeSec);
      mid = h("div", { class: "hm-stats" },
        h("div", null,
          h("div", { class: "hm-stats-k", text: "上次启动" }),
          h("div", { class: "hm-stats-v", text: last }),
        ),
        h("div", null,
          h("div", { class: "hm-stats-k", text: "时长总计" }),
          h("div", { class: "hm-stats-v", html: `${esc(total.main)}<small>${esc(total.unit)}</small>` }),
        ),
      );
      statusEl = h("span", { class: "hm-stbr is-off", html: "<i></i>已停止" });
      powerBtn = h("button", {
        type: "button",
        class: "k-btn hm-act-btn hm-btn-go",
        html: `${icon("play")}<span>启动</span>`,
        onclick: e => { e.stopPropagation(); ctx.run(() => startServer(inst)); },
      });
    }

    const consoleLink = h("a", {
      class: "k-btn hm-act-btn",
      href: consoleHref,
      html: `${icon("console")}<span>控制台</span>`,
    });

    const copyBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-ghost k-btn-ico-round hm-act-copy",
      "aria-label": addr.label,
      "data-tip": addr.tip || undefined,
      html: icon(addr.kind === "public" ? "globe" : "link"),
      onclick: e => {
        e.stopPropagation();
        if (addr.addr) copyText(addr.addr, { trigger: copyBtn });
      },
    });
    if (addr.kind === "none") setIdle(copyBtn, true, addr.reason);

    const card = h("article", {
      class: "hm-lc",
      "data-core": coreKey,
      "data-inst": inst.name,
    },
      cover,
      h("div", { class: "hm-inner" },
        mid,
        h("div", { class: "hm-acts" }, consoleLink, statusEl, powerBtn, copyBtn),
      ),
    );

    card.addEventListener("click", e => {
      if (e.defaultPrevented) return;
      if (e.target instanceof Element && e.target.closest("a, button")) return;
      router.go(`/inst/${encodeURIComponent(inst.name)}/console`);
    });

    return card;
  }

  function renderSmallTile(inst, { pinned }) {
    const consoleHref = `#/inst/${encodeURIComponent(inst.name)}/console`;
    let metaEl;
    if (inst.status === "running") {
      metaEl = h("div", { class: "hm-rc-meta is-on", html: `<i></i>${Math.floor(Number(inst.onlineCount) || 0)} 人在线` });
    } else if (inst.status === "starting" || inst.status === "stopping") {
      metaEl = h("div", { class: "hm-rc-meta is-warm", html: `<i></i>${inst.status === "stopping" ? "停止中" : "启动中"}` });
    } else {
      metaEl = h("div", { class: "hm-rc-meta", text: `${coreLabel(inst.core)}${inst.mc ? ` · ${inst.mc}` : ""}` });
    }

    const pinBtn = h("button", {
      type: "button",
      class: "hm-pin" + (pinned ? " is-on" : ""),
      "aria-label": pinned ? "取消收藏" : "收藏",
      "aria-pressed": String(pinned),
      "data-tip": pinned ? "取消收藏" : "收藏",
      html: icon(pinned ? "starOn" : "star"),
      onclick: e => {
        e.stopPropagation();
        onTogglePin(inst.name);
      },
    });

    const isStopped = inst.status === "stopped";
    const isStopping = inst.status === "stopping";
    const actBtn = h("button", {
      type: "button",
      class: "hm-rc-act" + (isStopped ? "" : " is-stop"),
      "aria-label": isStopped ? `启动 ${inst.name}` : `停止 ${inst.name}`,
      "data-tip": isStopped ? "启动" : (isStopping ? "服务器正在停止中" : "停止"),
      html: icon(isStopped ? "play" : "stop"),
      onclick: e => {
        e.stopPropagation();
        ctx.run(() => (isStopped ? startServer(inst) : stopServer(inst)));
      },
    });
    if (isStopping) setIdle(actBtn, true, "服务器正在停止中");

    const tile = h("div", { class: "hm-rc", "data-inst": inst.name },
      h("span", { html: avatarHTML(inst, "is-sm") }).firstElementChild,
      h("div", { class: "hm-rc-info" },
        h("a", { class: "hm-rc-nm", href: consoleHref, text: inst.name }),
        metaEl,
      ),
      pinBtn,
      actBtn,
    );

    tile.addEventListener("click", e => {
      if (e.defaultPrevented) return;
      if (e.target instanceof Element && e.target.closest("a, button")) return;
      router.go(`/inst/${encodeURIComponent(inst.name)}/console`);
    });

    return tile;
  }

  function renderBrokenTile(broken, { local }) {
    const tip = `无法读取该服务器的设置文件：${broken.reason || "未知错误"}\n修复或删除后重启 MineDeck，服务器将重新显示在列表中`;
    const openBtn = h("button", {
      type: "button",
      class: "hm-rc-act is-open",
      "aria-label": local ? `打开 ${broken.folder} 文件夹` : "请在主机上打开文件夹",
      "data-tip": local ? "打开文件夹" : "请到运行 MineDeck 的电脑上打开这个文件夹",
      html: icon("folder"),
      onclick: e => {
        e.stopPropagation();
        if (local) ctx.run(() => openBrokenDir(broken));
      },
    });
    if (!local) setIdle(openBtn, true, "请到运行 MineDeck 的电脑上打开这个文件夹");

    return h("div", {
      class: "hm-rc is-broken",
      "data-broken-id": broken.id,
      "data-tip": tip,
    },
      h("span", { class: "hm-bk-ico", html: icon("warn") }),
      h("div", { class: "hm-rc-info" },
        h("div", { class: "hm-rc-nm is-mono", text: broken.folder }),
        h("div", { class: "hm-rc-meta is-bad", html: "<i></i>设置文件无法读取" }),
      ),
      openBtn,
    );
  }

  return {
    renderBigCard,
    renderSmallTile,
    renderBrokenTile,
    destroy() { closeMenu({ instant: true }); },
  };
}
