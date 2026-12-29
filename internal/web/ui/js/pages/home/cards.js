// 首页大卡区与「其他」小块区：排序、分栏、大卡与小块渲染（带结构签名，轮询时复用、只改会变的字）、损坏配置只读小块、
// 启停、复制地址、文件夹菜单与方案 1 删除入口。

import { isLeft, streamURL } from "../../core/api.js";
import { esc, h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import * as router from "../../core/router.js";
import { busyWhile } from "../../kit/busy.js";
import { confirm } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { setIdle } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { avatar, CORE_COLORS } from "../../lib/pixel16.js";
import { askVoiceBeforeStart } from "../../parts/voice-setup.js";
import { openDeleteDialog } from "./delete.js";
import {
  HYBRID_CORES, MOD_CORES, PLUGIN_CORES,
  coreLabel,
  formatRelativeTime,
  formatTotalHours,
  formatUptime,
  getAddrInfo,
} from "../../parts/inst-util.js";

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

// 首页的「其他」核心沿用原来的标识，详情页才展示完整名称。
function coreMeta({ core, mc }) {
  const label = core === "other" ? core : coreLabel(core);
  return mc ? `${label} · ${mc}` : label;
}

function coreKeyOf(core) {
  return Object.prototype.hasOwnProperty.call(CORE_COLORS, core) ? core : "unknown";
}

function makeAvatarNode(inst, cls = "") {
  const fallback = () => h("span", { html: avatar(coreKeyOf(inst.core), cls, 32) }).firstElementChild;
  if (!inst.iconUrl) return fallback();
  const src = inst.iconUrl.startsWith("/") ? streamURL(inst.iconUrl) : inst.iconUrl;
  const img = h("img", { src, alt: "", draggable: "false" });
  const wrap = h("span", { class: `px-avatar is-icon${cls ? " " + cls : ""}`, "aria-hidden": "true" }, img);
  img.addEventListener("error", () => {
    wrap.replaceWith(fallback());
  }, { once: true });
  return wrap;
}

function missingBackupDir(err) {
  if (typeof err?.fields?.dirMissing === "boolean") return err.fields.dirMissing;
  // 旧版 openpath 没有标志，保留首页原有的状态码和原文判断。
  const raw = String(err?.raw || err?.message || "");
  return err?.status === 400 || err?.status === 404 || /不存在|找不到|not exist|no such/i.test(raw);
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
          if (backupDir && missingBackupDir(e)) {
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
  if (PLUGIN_CORES.has(inst.core) || HYBRID_CORES.has(inst.core)) addDir("插件", "plug", "plugins");
  if (inst.kind !== "proxy") addDir("存档", "globe", "world");
  addDir("日志", "doc", "logs");
  if (inst.kind !== "proxy") addDir("崩溃报告", "warn", "crash-reports");
  if (inst.kind !== "proxy" && inst.backupDir) addDir("备份", "camera", "", inst.backupDir);
  return items;
}

/** 构造服务器卡片操作处理器（启停、文件夹菜单、删除、收藏、复制地址）。 */
export function createCardActions(ctx, { onRefresh, onTogglePin }) {
  const busy = new Set();

  // btn 是点的那颗键：后端先查过 Java 和端口才回话，等的时候图标转着
  async function startServer(inst, btn) {
    if (busy.has(inst.name)) return;
    busy.add(inst.name);
    await busyWhile(btn, async () => {
      try {
        // 开启远程语音（#48）：该问的先问一次；点遮罩、按 Esc 是这次不开服
        if (await askVoiceBeforeStart(ctx, inst) !== "start") return;
        await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/start`);
        await onRefresh();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("无法启动服务器", e);
        await onRefresh().catch(err => { if (isLeft(err)) throw err; });
      } finally {
        busy.delete(inst.name);
      }
    });
  }

  async function stopServer(inst, btn) {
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
    await busyWhile(btn, async () => {
      try {
        await ctx.api.post(`/api/instances/${encodeURIComponent(inst.name)}/stop`);
        await onRefresh();
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr("无法停止服务器", e);
      } finally {
        busy.delete(inst.name);
      }
    });
  }

  function openMore(anchor, inst, local) {
    const items = [
      // Linux 上打不开服务器上的文件夹：整组连同下面的分隔线都不出（作者 12-16 定）
      ...(env.isLinux ? [] : [...buildFolderItems(inst, local, ctx), { sep: true }]),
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

  // ---- 卡片复用（MASTER 第 0、8 节「不整块重画」）----
  // 每张卡带一个结构签名 _sig：签名不变时首页复用这张卡，只经 _patch 改会随时间变的几处文字（运行时间、在线人数、启动秒数、
  // 上次启动、时长总计）和收藏星标，不重建节点，键盘焦点、开着的菜单、复制键的对勾都留着。签名变了（状态、角标、地址……）才重建这一张。
  // 按钮的处理函数读 cur.inst（最近一次轮询的数据），不读建卡时的那份。

  function setText(el, text) {
    if (el && el.textContent !== text) el.textContent = text;
  }
  function setHTML(el, html) {
    if (el && el._html !== html) {
      el.innerHTML = html;
      el._html = html;
    }
  }
  // 几张卡片上的按键长得一样，读屏名字都带上是哪台，不然听着分不清
  const named = (label, inst) => `${label} ${inst.name}`;
  function paintPin(btn, pinned) {
    const on = !!pinned;
    if (btn._pinned === on) return;
    btn._pinned = on;
    btn.classList.toggle("is-on", on);
    btn.setAttribute("aria-pressed", String(on));
    btn.setAttribute("aria-label", `${on ? "取消收藏" : "收藏"} ${btn._name}`);
    setTip(btn, on ? "取消收藏" : "收藏");
    btn.innerHTML = icon(on ? "starOn" : "star");
  }
  function pinButton(name) {
    const btn = h("button", {
      type: "button",
      class: "hm-pin",
      onclick: e => {
        e.stopPropagation();
        onTogglePin(name);
      },
    });
    btn._name = name;
    return btn;
  }

  /** 大卡里会随时间变的字（轮询时只改这些）。 */
  function bigLive(inst) {
    const st = inst.status;
    if (st === "running" || st === "stopping") {
      const up = formatUptime(inst.uptimeSec);
      const max = Math.floor(Number(inst.maxPlayers) || 0);
      return {
        players: `${Math.floor(Number(inst.onlineCount) || 0)}${max > 0 ? `<small>/${max}</small>` : ""}`,
        up: `${esc(up.main)}${up.unit ? `<small>${esc(up.unit)}</small>` : ""}`,
      };
    }
    if (st === "starting") return { sec: `${Math.max(0, Math.floor(Number(inst.uptimeSec) || 0))} 秒`, world: inst.startStep === "world" };
    const total = formatTotalHours(inst.totalUptimeSec);
    return { last: formatRelativeTime(inst.lastStartedAt), total: `${esc(total.main)}<small>${esc(total.unit)}</small>` };
  }

  /** 大卡的结构签名：这些变了才重建这张卡。 */
  function bigSig(inst, { tunnels, lanIP, local }) {
    const addr = getAddrInfo(inst, tunnels, lanIP);
    return JSON.stringify([
      inst.name, inst.core, inst.mc || "", inst.kind || "", inst.status, inst.iconUrl || "",
      Math.floor(Number(inst.importPending) || 0), !!inst.javaMissing,
      inst.status === "stopped" ? inst.lastStartError || "" : "",
      !!local, addr.kind, addr.addr, addr.reason, addr.label,
    ]);
  }

  function renderBigCard(inst, { pinned, tunnels, lanIP, local }) {
    const cur = { inst };
    const coreKey = coreKeyOf(inst.core);
    const consoleHref = `#/inst/${encodeURIComponent(inst.name)}/console`;
    const addr = getAddrInfo(inst, tunnels, lanIP);

    const badges = [];
    const pending = Math.floor(Number(inst.importPending) || 0);
    if (pending > 0) {
      badges.push(h("button", {
        type: "button",
        class: "hm-warn-badge is-pending",
        "aria-label": named(`整合包中有 ${pending} 个文件未装上`, inst),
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
        "aria-label": named("找不到 Java", inst),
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
        "aria-label": named("上次启动失败", inst),
        "data-tip": `上次未能启动：${inst.lastStartError}`,
        html: icon("warn"),
        onclick: e => {
          e.stopPropagation();
          router.go(`/inst/${encodeURIComponent(inst.name)}/console`);
        },
      }));
    }

    const pinBtn = pinButton(inst.name);
    const moreBtn = h("button", {
      type: "button",
      class: "hm-more",
      "aria-label": named("更多操作", inst),
      "aria-haspopup": "menu",
      "aria-expanded": "false",
      "data-tip": "更多",
      html: icon("more"),
      onclick: e => {
        e.stopPropagation();
        openMore(moreBtn, cur.inst, local);
      },
    });

    const cover = h("div", { class: "hm-cover" },
      makeAvatarNode(inst),
      h("div", { class: "hm-title" },
        h("div", { class: "hm-nm-row" },
          h("a", { class: "hm-lc-nm", href: consoleHref, text: inst.name }),
          ...badges,
        ),
        h("div", { class: "hm-meta", text: coreMeta(inst) }),
      ),
      h("div", { class: "hm-tools" }, pinBtn, moreBtn),
    );

    const live = {};
    const stat = (k, cls, ref) => {
      live[ref] = h("div", { class: cls });
      return h("div", null, h("div", { class: "hm-stats-k", text: k }), live[ref]);
    };
    let mid;
    let statusEl;
    let powerBtn;

    if (inst.status === "running" || inst.status === "stopping") {
      // 停止中照运行中这张卡画（作者 11-30 定）：在线人数、运行时间照常，状态写「停止中」，停止键灰着
      const isStop = inst.status === "stopping";
      mid = h("div", { class: "hm-stats" },
        stat("在线人数", "hm-stats-v is-ok", "players"),
        stat("运行时间", "hm-stats-v", "up"),
      );
      statusEl = h("span", { class: `hm-stbr ${isStop ? "is-warm" : "is-ok"}`, html: `<i></i>${isStop ? "停止中" : "运行中"}` });
      powerBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sdg hm-act-btn",
        "aria-label": named("停止", inst),
        html: `${icon("stop")}<span>停止</span>`,
        onclick: e => { e.stopPropagation(); ctx.run(() => stopServer(cur.inst, powerBtn)); },
      });
      if (isStop) setIdle(powerBtn, true, "服务器正在停止中");
    } else if (inst.status === "starting") {
      // 进了「启动中」时 Java 已经找好、进程已经起来，「准备 Java」总是打勾；「加载存档」等后端看到控制台开始准备世界
      // （startStep 是 world）才算正在做（_patch 里就地标 is-cur，不为它重建卡片）；代理端没有存档。
      // 进度条是不定的（来回走），不编百分比（MASTER 第 0 节「不编数据」）
      const steps = h("div", { class: "hm-steps" },
        h("span", { class: "hm-steps-done", html: `准备 Java${icon("check", "hm-steps-ck")}` }),
        h("span", { text: "·" }),
      );
      if (inst.kind !== "proxy") {
        live.world = h("span", { text: "加载存档" });
        steps.append(live.world, h("span", { text: "·" }));
      }
      live.sec = h("span", { class: "hm-steps-sec" });
      steps.append(h("span", { text: "就绪" }), live.sec);
      mid = h("div", { class: "hm-boot" }, h("div", { class: "hm-bar", html: "<i></i>" }), steps);
      statusEl = h("span", { class: "hm-stbr is-warm", html: "<i></i>启动中" });
      powerBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sdg hm-act-btn",
        "aria-label": named("停止", inst),
        html: `${icon("stop")}<span>停止</span>`,
        onclick: e => { e.stopPropagation(); ctx.run(() => stopServer(cur.inst, powerBtn)); },
      });
    } else {
      mid = h("div", { class: "hm-stats" },
        stat("上次启动", "hm-stats-v", "last"),
        stat("时长总计", "hm-stats-v", "total"),
      );
      statusEl = h("span", { class: "hm-stbr is-off", html: "<i></i>已停止" });
      powerBtn = h("button", {
        type: "button",
        class: "k-btn hm-act-btn hm-btn-go",
        "aria-label": named("启动", inst),
        html: `${icon("play")}<span>启动</span>`,
        onclick: e => { e.stopPropagation(); ctx.run(() => startServer(cur.inst, powerBtn)); },
      });
    }

    const consoleLink = h("a", {
      class: "k-btn hm-act-btn",
      href: consoleHref,
      "aria-label": named("控制台", inst),
      html: `${icon("console")}<span>控制台</span>`,
    });

    const copyBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-ghost k-btn-ico-round hm-act-copy",
      "aria-label": named(addr.label, inst),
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
      "data-snow": "", // 节日飘雪时顶边积雪（标记的用法见 shell/snow.js 开头）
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

    card._sig = bigSig(inst, { tunnels, lanIP, local });
    card._patch = (next, { pinned: nextPinned }) => {
      cur.inst = next;
      paintPin(pinBtn, nextPinned);
      const t = bigLive(next);
      setHTML(live.players, t.players);
      setHTML(live.up, t.up);
      setText(live.sec, t.sec);
      if (live.world) live.world.classList.toggle("is-cur", !!t.world);
      setText(live.last, t.last);
      setHTML(live.total, t.total);
    };
    card._patch(inst, { pinned });
    return card;
  }

  /** 小块的结构签名：这些变了才重建这一块。 */
  function smallSig(inst) {
    return JSON.stringify([inst.name, inst.core, inst.mc || "", inst.status, inst.iconUrl || ""]);
  }

  function renderSmallTile(inst, { pinned }) {
    const cur = { inst };
    const consoleHref = `#/inst/${encodeURIComponent(inst.name)}/console`;
    let metaEl;
    let onlineEl = null;
    if (inst.status === "running") {
      onlineEl = h("span");
      metaEl = h("div", { class: "hm-rc-meta is-on", html: "<i></i>" }, onlineEl);
    } else if (inst.status === "starting" || inst.status === "stopping") {
      metaEl = h("div", { class: "hm-rc-meta is-warm", html: `<i></i>${inst.status === "stopping" ? "停止中" : "启动中"}` });
    } else {
      metaEl = h("div", { class: "hm-rc-meta", text: coreMeta(inst) });
    }

    const pinBtn = pinButton(inst.name);

    const isStopped = inst.status === "stopped";
    const isStopping = inst.status === "stopping";
    const actBtn = h("button", {
      type: "button",
      class: "hm-rc-act" + (isStopped ? "" : " is-stop"),
      "aria-label": named(isStopped ? "启动" : "停止", inst),
      "data-tip": isStopped ? "启动" : (isStopping ? "服务器正在停止中" : "停止"),
      html: icon(isStopped ? "play" : "stop"),
      onclick: e => {
        e.stopPropagation();
        ctx.run(() => (isStopped ? startServer(cur.inst, actBtn) : stopServer(cur.inst, actBtn)));
      },
    });
    if (isStopping) setIdle(actBtn, true, "服务器正在停止中");

    const tile = h("div", { class: "hm-rc", "data-inst": inst.name },
      makeAvatarNode(inst, "is-sm"),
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

    tile._sig = smallSig(inst);
    tile._patch = (next, { pinned: nextPinned }) => {
      cur.inst = next;
      paintPin(pinBtn, nextPinned);
      if (onlineEl) setText(onlineEl, `${Math.floor(Number(next.onlineCount) || 0)} 人在线`);
    };
    tile._patch(inst, { pinned });
    return tile;
  }

  /** 读不出配置的只读小块的签名。 */
  function brokenSig(broken, { local }) {
    return JSON.stringify([broken.id, broken.folder, broken.reason || "", !!local]);
  }

  function renderBrokenTile(broken, { local }) {
    const tip = `无法读取该服务器的设置文件：${broken.reason || "未知错误"}\n修复设置文件并重启 MineDeck 后，服务器才会重新显示。删除设置文件只会移除此异常条目，不能恢复服务器，其余服务器文件仍在原处；若无法修复，可尝试「接管本地服」重新加入。`;
    const openBtn = env.isLinux ? null : h("button", { // Linux 上打不开服务器上的文件夹：不出这一颗（作者 12-16 定）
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
    if (openBtn && !local) setIdle(openBtn, true, "请到运行 MineDeck 的电脑上打开这个文件夹");

    const tile = h("div", {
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
    tile._sig = brokenSig(broken, { local });
    return tile;
  }

  return {
    bigSig,
    smallSig,
    brokenSig,
    renderBigCard,
    renderSmallTile,
    renderBrokenTile,
    destroy() { closeMenu({ instant: true }); },
  };
}
