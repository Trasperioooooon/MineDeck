// 服务器详情页 →「定时任务」（B4-13/14/15/16，对应 design-system/redesign/detail-tasks.js）。
// 左任务列表（未分组在上、文件夹在下，可收起/重命名/删除、行菜单移动与新建文件夹）+
// 右添加表单（两颗预设、类型分段、每天/每隔分段、时刻框/步进、命令框、文件夹下拉、添加键）+
// 底部保存条（左崩溃自动重启、随 MineDeck 启动两个开关，右未保存数、放弃修改、保存 + 离开前未保存拦截）。
// 随 MineDeck 启动（#47，作者 12-09 定）：同崩溃自动重启进草稿、只发改过的那一项（autoStart）；另一台也开着、联机端口又相同时
// 关着的开关照「条件没满足的键」拦下（点了弹原因，原因同后端那句），已经开着的照常能关。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h, viewH, viewW, zoomK } from "../../core/dom.js";
import { env, words } from "../../core/env.js";
import { curve as ease, ms, reduced } from "../../core/motion.js";
import { confirm } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { createSavebar } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { createStepper } from "../../kit/stepper.js";
import { createSwitch } from "../../kit/switch.js";
import { swapItems } from "../../kit/swap.js";
import { hideTip, setTip, showTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

export const styles = ["pages/inst-tasks.css"];

const TYPES = {
  restart: { name: "重启", ic: "refresh" },
  command: { name: "命令", ic: "console" },
  backup: { name: "备份", ic: "camera" },
};
const MIN_EVERY = { command: 5, backup: 30, restart: 60 };
const MAX_EVERY = 720;
const STEPS = [5, 10, 15, 20, 30, 45, 60, 90, 120, 180, 240, 360, 480, MAX_EVERY];
const SWEEP = "kill @e[type=item]";

const CRASH_TIP = "异常退出后依次间隔 10 秒、30 秒、60 秒自动重启；连续崩溃 3 次后停止重试并提示";
// Linux 上 MineDeck 是 systemd 服务，开机时由 systemd 拉起（渲染时才看平台：appInfo 可能还没取到）
const autoTip = () => (env.isLinux
  ? "MineDeck 服务启动后自动启动这台服务器（包括开机时由 systemd 拉起服务），多台时依次启动。启动失败不会重试，原因显示在这台服务器的提示中。"
  : `MineDeck 启动后自动启动这台服务器（包括${words().autoStart} 时），多台时依次启动。启动失败不会重试，原因显示在这台服务器的提示中。`);
// 另一台也随 MineDeck 启动、联机端口又相同：字同后端 PatchPolicies 拦下时那句
const autoClashText = (other, port) => `「${other}」也随 MineDeck 启动，且端口同为 ${port}，两台无法同时运行`;
const AT_TIP = "每天在指定时间执行一次（24 小时制）";
const EVERY_TIP = "从每日 00:00 起对齐周期（如每隔 1 小时即整点执行）\n最短间隔：命令 5 分钟、备份 30 分钟、重启 1 小时；最长 12 小时，更长周期请选「每天」";
const AT_BAD = "请按 24 小时制填写时:分，如 04:00 或 21:30";
const CMD_NEED = "定时命令需要填写命令内容";
const PROXY_NO_BACKUP = "代理端没有存档，不支持备份";
const PROXY_NO_SWEEP = "代理端不支持 kill 命令";

const pad2 = n => String(n).padStart(2, "0");
const hm = m => `${pad2(Math.floor(m / 60))}:${pad2(m % 60)}`;
const dur = m => (m % 60 ? `${m} 分钟` : `${m / 60} 小时`);
const whenText = t => (t.every ? `每隔 ${dur(t.every)}` : `每天 ${t.at}`);
const span = m => (m % 1440 === 0 ? `${m / 1440} 天` : m < 2880 ? `${+(m / 60).toFixed(1)} 小时` : `${Math.round(m / 1440)} 天`);

export function skeepN() {
  const info = appInfo.value;
  if (info && Number(info.scheduledBackupKeep) > 0) return Number(info.scheduledBackupKeep);
  const cfg = info && info.config;
  const s = Number(cfg && cfg.scheduledBackupKeep) || 0;
  const m = Number(cfg && cfg.backupKeep) || 10;
  return s > 0 ? Math.min(1000, s) : Math.max(24, m);
}

const PRESETS = [
  {
    id: "save",
    label: "每小时存档",
    task: { type: "backup", every: 60, group: "存档" },
    proxy: PROXY_NO_BACKUP,
    tip: () => `每隔 1 小时备份一次存档，放入「存档」文件夹；服务器未运行时不执行。定时备份保留最近 ${skeepN()} 份（约为最近 ${span(skeepN() * 60)}，所有服务器共用，可在「设置 → 存储位置」中修改），超出时自动删除最旧的定时备份；手动备份单独计数，不受影响`,
  },
  {
    id: "sweep",
    label: "每小时扫地",
    task: { type: "command", every: 60, args: SWEEP, group: "扫地" },
    proxy: PROXY_NO_SWEEP,
    tip: () => `每隔 1 小时执行 ${SWEEP}，清理地面掉落物，放入「扫地」文件夹；服务器未运行时不执行`,
  },
];

function parseDur(v, unit) {
  const m = String(v).replace(/\s/g, "").match(/^(\d+(?:\.\d+)?)(分钟?|小时|时|min|m|h)?$/i);
  if (!m) return NaN;
  const mul = m[2] ? (/^(小时|时|h)$/i.test(m[2]) ? 60 : 1) : unit;
  return Math.round(Number(m[1]) * mul * 1e6) / 1e6;
}

function parseHM(v) {
  const s = String(v || "").trim();
  const m = s.match(/^(\d{1,2})[:：.](\d{1,2})$/) || s.match(/^(\d{1,2})(\d{2})$/);
  if (!m || Number(m[1]) > 23 || Number(m[2]) > 59) return "";
  return `${pad2(Number(m[1]))}:${pad2(Number(m[2]))}`;
}

function whatKey(t) {
  return JSON.stringify([t.type, t.every ? "" : (parseHM(t.at) || t.at || ""), Number(t.every) || 0, t.args || ""]);
}

function fullKey(t) {
  return JSON.stringify([t.type, t.every ? "" : (parseHM(t.at) || t.at || ""), Number(t.every) || 0, t.args || "", (t.group || "").trim()]);
}

function sameTask(a, b) {
  return whatKey(a) === whatKey(b);
}

function keyOf(t) {
  return `t:${t.id}|${t.group || ""}`;
}

/**
 * 两份清单差在哪：n 是改了几项，ids 是 now 里算改过的那几条的编号。
 * 内容一样的（可以分在不同文件夹里）先把文件夹也一样的对掉，剩下的两两配成「挪了文件夹」、算一项，配不上的是加的、删的。
 */
function diffTasks(base, now) {
  const left = new Map(); // 内容 → base 里还没对上的几条的文件夹
  for (const t of base) left.set(whatKey(t), [...(left.get(whatKey(t)) || []), t.group || ""]);
  const ids = new Set(), extra = new Map();
  for (const t of now) {
    const k = whatKey(t), groups = left.get(k) || [], i = groups.indexOf(t.group || "");
    if (i >= 0) { groups.splice(i, 1); continue; }
    ids.add(t.id);
    extra.set(k, (extra.get(k) || 0) + 1);
  }
  let n = 0;
  for (const k of new Set([...left.keys(), ...extra.keys()])) n += Math.max((left.get(k) || []).length, extra.get(k) || 0);
  return { n, ids };
}

// 文件夹名写得对不对（同后端 internal/inst/policy.go：最多 32 个字）
function folderNameErr(v) {
  if (!v) return "请填写名称";
  if (/[\u0000-\u001f\u007f]/.test(v)) return "名称包含不可用的字符";
  if ([...v].length > 32) return "名称最多 32 个字";
  return "";
}

function toWire(t) {
  const o = { type: t.type };
  if (t.every) o.every = Number(t.every);
  else o.at = parseHM(t.at) || t.at;
  if (t.args) o.args = t.args;
  if (t.group) o.group = t.group.trim();
  return o;
}

function nextRun(t) {
  const d = new Date();
  const now = d.getHours() * 60 + d.getMinutes();
  if (!t.every && t.at) {
    const parts = (parseHM(t.at) || t.at).split(":").map(Number);
    const mins = (parts[0] || 0) * 60 + (parts[1] || 0);
    return `${mins > now ? "今天" : "明天"} ${parseHM(t.at) || t.at}`;
  }
  const ev = Math.max(1, Number(t.every) || 60);
  const n = (Math.floor(now / ev) + 1) * ev;
  return n >= 1440 ? "明天 00:00" : `今天 ${hm(n)}`;
}

function slots(m) {
  return [0, m, 2 * m].filter(x => x < 1440).map(hm).join("、") + "……";
}

function keepText(t) {
  const n = skeepN();
  return `定时备份保留最近 ${n} 份${t.every ? `（按此间隔约为最近 ${span(t.every * n)}）` : ""}，超出时自动删除最旧的定时备份；手动备份单独计数，不受影响`;
}

export function mount(ctx, shell) {
  let inst = shell.getInst();
  let seq = 0;
  let loaded = false;
  let folderMenu = null;
  let noneTimer = 0;

  const state = {
    crash: false,
    auto: false,
    list: [],
    order: [],
    shut: new Set(),
    base: { crash: false, auto: false, list: [], order: [] },
    form: { type: "restart", mode: "at", at: "04:00", every: 60, args: "", group: "" },
  };

  let root = null;
  let boxEl = null;
  let listEl = null;
  let vscroll = null;
  let presetBtns = new Map();
  let typeSeg = null;
  let modeSeg = null;
  let whenSlot = null;
  let atWrap = null;
  let atInput = null;
  let stepper = null;
  let cmdWrap = null;
  let cmdInput = null;
  let folderBtnEl = null;
  let folderValEl = null;
  let addBtnEl = null;
  let crashSw = null;
  let autoSw = null;
  let savebar = null;

  const isProxy = () => inst && inst.kind === "proxy";
  const isStopped = () => !inst || inst.status === "stopped";
  const isIdle = t => isStopped() && (t.type !== "backup" || !!t.every);

  function rowTip(t) {
    const out = [
      isIdle(t)
        ? (t.type === "backup" ? "服务器未运行时不执行定时备份" : "服务器未运行时不执行")
        : `下次 ${nextRun(t)}`,
    ];
    if (t.every) out.push(`从每日 00:00 起算：${slots(t.every)}`);
    if (t.type === "backup") out.push(keepText(t));
    return out.join("\n");
  }

  function fixOrder() {
    state.order = state.order.filter(g => state.list.some(t => t.group === g));
    for (const t of state.list) {
      if (t.group && !state.order.includes(t.group)) state.order.push(t.group);
    }
    for (const g of [...state.shut]) {
      if (!state.order.includes(g)) state.shut.delete(g);
    }
  }

  const snapshot = () => ({
    crash: state.crash,
    auto: state.auto,
    list: state.list.map(t => ({ ...t })),
    order: [...state.order],
  });
  function commitBase() {
    state.base = snapshot();
  }

  const draftIds = () => diffTasks(state.base.list, state.list).ids;

  function dirtyCount(base = state.base) {
    if (!loaded) return 0;
    return (state.crash !== base.crash ? 1 : 0) + (state.auto !== base.auto ? 1 : 0) + diffTasks(base.list, state.list).n;
  }

  function addWhy() {
    const F = state.form;
    if (F.mode === "at" && !parseHM(F.at)) return AT_BAD;
    if (F.type === "command" && !F.args.trim()) return CMD_NEED;
    return "";
  }

  // ---- 内嵌新建文件夹菜单（挂在 #menus，复用 kit.css 菜单样式） ----
  function closeFolderMenu({ instant = false, restoreFocus = false } = {}) {
    if (!folderMenu) return;
    const cur = folderMenu;
    folderMenu = null;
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
  }

  function openFolderMenu(anchor, { header = "", names = [], current = "", showDelete = false, align = "right", matchWidth = false, onMove, onDelete }) {
    if (folderMenu && folderMenu.anchor === anchor) {
      closeFolderMenu();
      return;
    }
    closeMenu({ instant: true });
    closeFolderMenu({ instant: true });

    const host = document.getElementById("menus") || document.body;
    const list = h("div", { class: "k-menu-list" });
    if (header) list.appendChild(h("div", { class: "k-menu-hd", text: header }));

    const addOption = ({ ic, label, value, checked = false, danger = false, onClick }) => {
      const btn = h("button", {
        type: "button",
        class: "k-menu-it" + (danger ? " is-danger" : ""),
        role: "menuitem",
      },
        h("span", { html: icon(ic) }).firstElementChild,
        h("span", { class: "k-menu-lbl", text: label }),
        checked ? h("span", { class: "k-menu-ck", html: icon("check") }) : null,
      );
      if (value !== undefined) btn.dataset.mv = value;
      btn.addEventListener("click", e => {
        e.stopPropagation();
        if (checked) {
          closeFolderMenu({ restoreFocus: true });
          return;
        }
        onClick(btn);
      });
      list.appendChild(btn);
      return btn;
    };

    for (const g of names) {
      addOption({
        ic: "folder",
        label: g,
        value: g,
        checked: g === current,
        onClick: () => {
          closeFolderMenu({ restoreFocus: true });
          onMove(g);
        },
      });
    }
    addOption({
      ic: "doc",
      label: "无文件夹",
      value: "",
      checked: !current,
      onClick: () => {
        closeFolderMenu({ restoreFocus: true });
        onMove("");
      },
    });

    // 「新建文件夹…」点开就地换成输入框
    const newBtn = addOption({
      ic: "plus",
      label: "新建文件夹…",
      onClick: btn => {
        const inp = h("input", {
          type: "text",
          class: "tk-nf-in",
          maxlength: "32",
          placeholder: "如 存档、扫地、活动提醒",
          autocomplete: "off",
          spellcheck: "false",
          "aria-label": "新建文件夹名称",
        });
        const box = h("label", { class: "tk-nf" },
          h("span", { html: icon("folder") }).firstElementChild,
          inp,
        );
        inp.addEventListener("input", () => box.classList.remove("is-bad"));
        inp.addEventListener("keydown", e => {
          if (e.isComposing || e.keyCode === 229) return;
          if (e.key === "Enter") {
            e.preventDefault();
            const v = inp.value.trim();
            const bad = folderNameErr(v);
            if (bad) {
              box.classList.add("is-bad");
              shake(box);
              showTip(box, bad);
              return;
            }
            closeFolderMenu({ restoreFocus: true });
            onMove(v);
          } else if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            closeFolderMenu({ restoreFocus: true });
          }
        });
        btn.replaceWith(box);
        inp.focus();
      },
    });
    newBtn.dataset.newFolder = "1";

    if (showDelete) {
      list.appendChild(h("div", { class: "k-menu-sep", role: "separator" }));
      addOption({
        ic: "trash",
        label: "删除",
        danger: true,
        onClick: () => {
          closeFolderMenu({ restoreFocus: true });
          if (typeof onDelete === "function") onDelete();
        },
      });
    }

    const menu = h("div", {
      class: "k-menu" + (reduced() ? "" : " is-enter"),
      role: "menu",
      tabindex: "-1",
    }, list);
    host.appendChild(menu);

    const k = zoomK();
    const rect = anchor.getBoundingClientRect();
    const r = { left: rect.left / k, right: rect.right / k, top: rect.top / k, bottom: rect.bottom / k, width: rect.width / k };
    if (matchWidth) menu.style.width = Math.round(r.width) + "px";

    const w = menu.offsetWidth;
    const hgt = menu.offsetHeight;
    const vw = viewW();
    const vh = viewH();
    const up = (vh - 8 - (r.bottom + 4)) < hgt && (r.top - 12) > (vh - 8 - (r.bottom + 4));
    menu.classList.toggle("is-up", up);

    const rawLeft = align === "left" ? r.left : r.right - w;
    const left = Math.min(Math.max(8, rawLeft), Math.max(8, vw - w - 8));
    const top = up ? Math.max(8, r.top - 4 - hgt) : Math.min(r.bottom + 4, Math.max(8, vh - hgt - 8));
    menu.style.left = Math.round(left) + "px";
    menu.style.top = Math.round(top) + "px";

    anchor.classList.add("is-open");
    if (anchor.hasAttribute("aria-expanded")) anchor.setAttribute("aria-expanded", "true");

    const onDocDown = e => {
      if (e.target instanceof Node && (menu.contains(e.target) || anchor.contains(e.target))) return;
      closeFolderMenu();
    };
    const onDocKey = e => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        closeFolderMenu({ restoreFocus: true });
      }
    };
    const onResize = () => closeFolderMenu();
    document.addEventListener("pointerdown", onDocDown, true);
    document.addEventListener("keydown", onDocKey, true);
    addEventListener("resize", onResize);

    folderMenu = {
      anchor,
      el: menu,
      cleanup() {
        document.removeEventListener("pointerdown", onDocDown, true);
        document.removeEventListener("keydown", onDocKey, true);
        removeEventListener("resize", onResize);
      },
    };
  }

  // ---- 列表渲染与增量 diff ----
  function fitWhat(row) {
    const w = row.querySelector(".tk-what.is-mono");
    if (w) setTip(w, w.scrollWidth > w.clientWidth + 1 ? w.textContent : "");
  }

  function makeTaskRow(t, isDraft) {
    const isCmd = t.type === "command";
    const ty = TYPES[t.type] || TYPES.command;
    const moreBtn = h("button", {
      type: "button",
      class: "k-btn-ico tk-more",
      "data-tip": "更多",
      "aria-label": `${whenText(t)} ${isCmd ? t.args : ty.name}：移至文件夹、删除`,
      html: icon("more"),
    });
    moreBtn.addEventListener("click", e => {
      e.stopPropagation();
      openFolderMenu(moreBtn, {
        header: "移至文件夹",
        names: [...state.order],
        current: t.group || "",
        showDelete: true,
        align: "right",
        onMove: g => moveTask(t, g),
        onDelete: () => removeTask(t),
      });
    });

    const row = h("div", {
      class: "tk-row" + (t.group ? " is-in" : "") + (isDraft ? " is-draft" : "") + (isIdle(t) ? " is-idle" : ""),
      role: "listitem",
      "data-key": keyOf(t),
      "data-id": String(t.id),
      "data-tip": rowTip(t),
    },
      h("span", { class: "tk-ti", html: icon(ty.ic) }),
      h("span", { class: "tk-when", text: whenText(t) }),
      h("span", { class: "tk-what" + (isCmd ? " is-mono" : ""), text: isCmd ? t.args : ty.name }),
      h("span", { class: "tk-dot", "data-tip": "未保存" }),
      moreBtn,
    );
    return row;
  }

  function patchTaskRow(el, t, isDraft) {
    el.classList.toggle("is-draft", isDraft);
    el.classList.toggle("is-idle", isIdle(t));
    setTip(el, rowTip(t));
  }

  function buildFolderContent(fd, g, count, open) {
    const foldBtn = h("button", {
      type: "button",
      class: "tk-fh",
      "aria-expanded": String(open),
    },
      h("span", { class: "tk-fi", html: icon("folder") }),
      h("span", { class: "tk-fn", text: g }),
      h("span", { class: "tk-fc", text: String(count) }),
      h("span", { class: "tk-fv", html: icon("chevronDown") }),
    );
    foldBtn.addEventListener("click", () => {
      const curG = fd.dataset.folder;
      if (!state.shut.delete(curG)) state.shut.add(curG);
      syncList();
    });

    const moreBtn = h("button", {
      type: "button",
      class: "k-btn-ico tk-more",
      "data-tip": "更多",
      "aria-label": `文件夹「${g}」：重命名、删除`,
      html: icon("more"),
    });
    moreBtn.addEventListener("click", e => {
      e.stopPropagation();
      const curG = fd.dataset.folder;
      closeFolderMenu({ instant: true });
      openMenu(moreBtn, [
        { label: "重命名", icon: "pencil", onSelect: () => startRenameFolder(curG) },
        { sep: true },
        { label: "删除文件夹", icon: "trash", danger: true, onSelect: () => removeFolder(curG) },
      ], { align: "right" });
    });

    fd.replaceChildren(
      foldBtn,
      h("span", { class: "tk-dot", "data-tip": "未保存" }),
      moreBtn,
    );
  }

  function makeFolderRow(g, count, shut, isDraft) {
    const fd = h("div", {
      class: "tk-fd" + (shut ? " is-shut" : "") + (isDraft ? " is-draft" : ""),
      role: "listitem",
      "data-key": "f:" + g,
      "data-folder": g,
    });
    buildFolderContent(fd, g, count, !shut);
    return fd;
  }

  function patchFolderRow(el, count, shut, isDraft) {
    el.classList.toggle("is-shut", shut);
    el.classList.toggle("is-draft", isDraft);
    const fc = el.querySelector(".tk-fc");
    const fh = el.querySelector(".tk-fh");
    if (!fh) return;
    if (fc && fc.textContent !== String(count)) fc.textContent = String(count);
    if (fh.getAttribute("aria-expanded") !== String(!shut)) fh.setAttribute("aria-expanded", String(!shut));
  }

  function wantRows() {
    const W = [];
    const dr = draftIds();
    const pushTask = t => W.push({
      key: keyOf(t),
      make: () => makeTaskRow(t, dr.has(t.id)),
      patch: el => patchTaskRow(el, t, dr.has(t.id)),
    });
    state.list.filter(t => !t.group).forEach(pushTask);
    for (const g of state.order) {
      const ts = state.list.filter(t => t.group === g);
      const shut = state.shut.has(g);
      const hasDraft = ts.some(t => dr.has(t.id));
      W.push({
        key: "f:" + g,
        make: () => makeFolderRow(g, ts.length, shut, hasDraft),
        patch: el => patchFolderRow(el, ts.length, shut, hasDraft),
      });
      if (!shut) ts.forEach(pushTask);
    }
    return W;
  }

  function rowOf(id) {
    return listEl ? listEl.querySelector(`.tk-row[data-id="${id}"]:not(.is-out)`) : null;
  }

  function folderElOf(g) {
    if (!listEl) return null;
    return [...listEl.children].find(el => el.dataset.key === "f:" + g && !el.classList.contains("is-out")) || null;
  }

  function paintListScroll() {
    if (vscroll) vscroll.paint();
  }

  function growEl(el, idx) {
    if (reduced()) return;
    const hPx = el.offsetHeight + "px";
    const anim = el.animate([
      { height: "0px", marginTop: "-2px", opacity: 0, transform: "translateY(5px)", easing: ease("--ease-slide") },
      { height: hPx, marginTop: "0px", opacity: 0, transform: "translateY(5px)", offset: 0.4, easing: ease("--ease-out") },
      { height: hPx, marginTop: "0px", opacity: 1, transform: "none" },
    ], { duration: 360, delay: idx * (ms("--stagger") || 22), fill: "backwards" });
    anim.onfinish = paintListScroll;
  }

  function dropEl(el) {
    if (reduced()) {
      el.remove();
      paintListScroll();
      return;
    }
    el.classList.add("is-out");
    const hPx = el.offsetHeight + "px";
    el.animate([
      { opacity: 1, transform: "none", height: hPx, marginBottom: "0px", easing: ease("--ease-in") },
      { opacity: 0, transform: "translateX(32px)", height: hPx, marginBottom: "0px", offset: 0.55, easing: ease("--ease-slide") },
      { opacity: 0, transform: "translateX(32px)", height: "0px", marginBottom: "-2px" },
    ], { duration: 320, fill: "forwards" }).onfinish = () => {
      el.remove();
      paintListScroll();
    };
  }

  function foldEl(el) {
    if (reduced()) {
      el.remove();
      paintListScroll();
      return;
    }
    el.classList.add("is-out");
    const hPx = el.offsetHeight + "px";
    const o = Number(getComputedStyle(el).opacity) || 1;
    el.getAnimations().forEach(a => a.cancel());
    el.animate([
      { opacity: o, transform: "none", height: hPx, marginBottom: "0px", easing: ease("--ease-in") },
      { opacity: 0, transform: "translateY(-5px)", height: hPx, marginBottom: "0px", offset: 0.3, easing: ease("--ease-slide") },
      { opacity: 0, transform: "translateY(-5px)", height: "0px", marginBottom: "-2px" },
    ], { duration: 300, fill: "forwards" }).onfinish = () => {
      el.remove();
      paintListScroll();
    };
  }

  function isFoldedChild(el) {
    const id = Number(el.dataset.id);
    if (!id) return false;
    const t = state.list.find(x => x.id === id);
    return !!t && !!t.group && state.shut.has(t.group) && keyOf(t) === el.dataset.key;
  }

  function revealRow(id) {
    const el = rowOf(id);
    if (!el || !vscroll) return;
    el.scrollIntoView({ block: "nearest", behavior: reduced() ? "auto" : "smooth" });
  }

  function flashRow(id) {
    const el = rowOf(id);
    if (!el) return;
    revealRow(id);
    el.classList.remove("is-flash");
    void el.offsetWidth;
    el.classList.add("is-flash");
  }

  function paintNone() {
    if (!boxEl) return;
    clearTimeout(noneTimer);
    if (state.list.length) {
      boxEl.classList.remove("is-none");
    } else if (reduced()) {
      boxEl.classList.add("is-none");
    } else {
      noneTimer = setTimeout(() => {
        if (!state.list.length && boxEl) boxEl.classList.add("is-none");
      }, 300);
    }
  }

  function syncList(revealId = 0, { animate = true } = {}) {
    if (!listEl) return;
    const live = [...listEl.children].filter(el => !el.classList.contains("is-out"));
    const have = new Map(live.map(el => [el.dataset.key, el]));
    const W = wantRows();
    const wantKeys = new Set(W.map(w => w.key));

    for (const el of live) {
      if (!wantKeys.has(el.dataset.key)) {
        if (!animate) el.remove();
        else if (isFoldedChild(el)) foldEl(el);
        else dropEl(el);
      }
    }

    let prev = null;
    const born = [];
    for (const w of W) {
      let el = have.get(w.key);
      if (el) {
        w.patch(el);
        if (prev && !(prev.compareDocumentPosition(el) & Node.DOCUMENT_POSITION_FOLLOWING)) {
          prev.after(el);
        }
      } else {
        listEl.querySelectorAll(".is-out").forEach(o => { if (o.dataset.key === w.key) o.remove(); });
        el = w.make();
        if (prev) prev.after(el);
        else listEl.prepend(el);
        born.push(el);
      }
      prev = el;
    }

    born.forEach((el, i) => {
      if (animate) growEl(el, i);
      fitWhat(el);
    });
    paintNone();
    paintListScroll();
    if (revealId) setTimeout(() => revealRow(revealId), reduced() ? 0 : 200);
  }

  function paintPresets() {
    const proxy = isProxy();
    for (const p of PRESETS) {
      const b = presetBtns.get(p.id);
      if (!b) continue;
      if (proxy) {
        b.classList.remove("is-has");
        setHold(b, p.proxy);
        b.replaceChildren(h("span", { html: icon("plus") }).firstElementChild, document.createTextNode(p.label));
      } else {
        setHold(b, "");
        const had = state.list.find(t => sameTask(t, p.task));
        const has = !!had;
        b.classList.toggle("is-has", has);
        b.replaceChildren(
          h("span", { html: icon(has ? "check" : "plus") }).firstElementChild,
          document.createTextNode(p.label),
        );
        setTip(b, had ? `已存在该任务${had.group ? `（位于「${had.group}」文件夹）` : ""}` : p.tip());
      }
    }
  }

  function paintCmdBox() {
    if (!cmdWrap || !cmdInput) return;
    const off = state.form.type !== "command";
    cmdWrap.classList.toggle("is-off", off);
    cmdInput.disabled = off;
    setTip(cmdWrap, off ? "仅「命令」类型需要填写" : "");
    if (off) cmdWrap.classList.remove("is-bad");
  }

  function paintAddBtn() {
    if (!addBtnEl) return;
    const why = addWhy();
    if (why) {
      setHold(addBtnEl, why, { passive: true });
    } else {
      setHold(addBtnEl, "");
      setTip(addBtnEl, "");
    }
  }

  function paintFolderBtn() {
    if (!folderValEl) return;
    folderValEl.textContent = state.form.group || "无文件夹";
    folderValEl.classList.toggle("is-ph", !state.form.group);
  }

  function paintStepperRange() {
    if (!stepper) return;
    const lo = MIN_EVERY[state.form.type] || 5;
    const allowed = STEPS.filter(x => x >= lo);
    stepper.setRange({ steps: allowed, min: lo, max: MAX_EVERY });
    if (state.form.every < lo) {
      state.form.every = lo;
      stepper.setValue(lo, { silent: true });
    }
  }

  function onDataChanged(revealId = 0) {
    fixOrder();
    syncList(revealId);
    paintPresets();
    if (savebar) savebar.update();
  }

  // ---- 业务操作 ----
  function insertTask(task) {
    const had = state.list.find(x => sameTask(x, task));
    if (had) {
      if (had.group && state.shut.delete(had.group)) {
        syncList();
        setTimeout(() => flashRow(had.id), reduced() ? 0 : 200);
      } else {
        flashRow(had.id);
      }
      return false;
    }
    const added = { ...task, id: ++seq };
    state.list.push(added);
    if (added.group) state.shut.delete(added.group);
    onDataChanged(added.id);
    return true;
  }

  function addFromForm() {
    const F = state.form;
    const why = addWhy();
    if (why) {
      const targetWrap = why === AT_BAD ? atWrap : cmdWrap;
      const targetInp = why === AT_BAD ? atInput : cmdInput;
      if (targetWrap) {
        targetWrap.classList.add("is-bad");
        shake(targetWrap);
      }
      if (targetInp) targetInp.focus();
      return;
    }
    const t = { type: F.type };
    if (F.mode === "at") {
      const norm = parseHM(F.at);
      F.at = norm;
      t.at = norm;
      if (atInput) atInput.value = norm;
    } else {
      t.every = Math.max(F.every, MIN_EVERY[F.type] || 5);
    }
    if (F.type === "command") t.args = F.args.trim();
    if (F.group) t.group = F.group;
    if (insertTask(t) && t.args) {
      F.args = "";
      if (cmdInput) cmdInput.value = "";
      paintAddBtn();
    }
  }

  // 行上的菜单记着的是建行那时的那一份；保存、放弃修改都会把清单换成新的一份，所以按编号去现在的清单里找
  function moveTask({ id }, g) {
    const t = state.list.find(x => x.id === id);
    if (!t || (t.group || "") === g) return;
    state.list = state.list.filter(x => x !== t);
    if (g) t.group = g;
    else delete t.group;
    state.list.push(t);
    if (g) state.shut.delete(g);
    onDataChanged(t.id);
  }

  function removeTask({ id }) {
    state.list = state.list.filter(x => x.id !== id);
    onDataChanged();
  }

  function startRenameFolder(g) {
    const fd = folderElOf(g);
    if (!fd || !listEl) return;
    fd.classList.add("is-edit");
    listEl.classList.add("is-renaming");
    const msgEl = h("span", { class: "tk-msg" });
    const inp = h("input", {
      type: "text",
      class: "tk-fe-in",
      maxlength: "32",
      value: g,
      autocomplete: "off",
      spellcheck: "false",
      "aria-label": "文件夹名称",
    });
    const box = h("label", { class: "tk-fe" },
      h("span", { html: icon("folder") }).firstElementChild,
      inp,
      msgEl,
    );
    fd.replaceChildren(box);

    let done = false;
    const finish = how => {
      if (done) return;
      const v = inp.value.trim();
      const bad = how === "esc" || v === g
        ? ""
        : folderNameErr(v) || (state.order.includes(v) ? "已存在同名文件夹" : "");
      if (bad && how === "enter") {
        box.classList.add("is-bad");
        msgEl.textContent = bad;
        shake(box);
        return;
      }
      done = true;
      const to = how === "esc" || bad ? g : v;
      if (to !== g) {
        for (const t of state.list) {
          if (t.group !== g) continue;
          const el = rowOf(t.id);
          t.group = to;
          if (el) el.dataset.key = keyOf(t);
        }
        const idx = state.order.indexOf(g);
        if (idx >= 0) state.order[idx] = to;
        if (state.shut.delete(g)) state.shut.add(to);
        if (state.form.group === g) {
          state.form.group = to;
          paintFolderBtn();
        }
        fd.dataset.key = "f:" + to;
        fd.dataset.folder = to;
      }
      fd.classList.remove("is-edit");
      listEl.classList.remove("is-renaming");
      const count = state.list.filter(t => t.group === to).length;
      buildFolderContent(fd, to, count, !state.shut.has(to));
      if (how !== "blur") {
        const fh = fd.querySelector(".tk-fh");
        if (fh) fh.focus({ preventScroll: true });
      }
      if (to !== g) onDataChanged();
    };

    inp.addEventListener("input", () => box.classList.remove("is-bad"));
    inp.addEventListener("keydown", e => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Enter") {
        e.preventDefault();
        finish("enter");
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        finish("esc");
      }
    });
    inp.addEventListener("blur", () => finish("blur"));
    inp.focus();
    inp.select();
  }

  async function removeFolder(g) {
    const n = state.list.filter(t => t.group === g).length;
    const choice = await ctx.wait(confirm({
      icon: "trash",
      danger: true,
      title: `删除文件夹「${g}」？`,
      body: `将删除该文件夹及其中的 ${n} 项任务，保存后生效。`,
      okText: "删除",
      cancelText: "取消",
    }));
    if (choice !== "ok") return;
    state.list = state.list.filter(t => t.group !== g);
    if (state.form.group === g) {
      state.form.group = "";
      paintFolderBtn();
    }
    onDataChanged();
  }

  function buildPatchPayload() {
    const patch = {};
    if (state.crash !== state.base.crash) patch.crashRestart = state.crash;
    if (state.auto !== state.base.auto) patch.autoStart = state.auto;

    const countByFull = list => {
      const m = new Map();
      for (const t of list) {
        const k = fullKey(t);
        const cur = m.get(k);
        if (cur) cur.n++;
        else m.set(k, { n: 1, sample: t });
      }
      return m;
    };
    const baseMap = countByFull(state.base.list);
    const curMap = countByFull(state.list);
    const removeSchedules = [];
    const addSchedules = [];

    for (const [k, b] of baseMap) {
      const c = curMap.get(k);
      const diff = b.n - (c ? c.n : 0);
      for (let i = 0; i < diff; i++) removeSchedules.push(toWire(b.sample));
    }
    for (const [k, c] of curMap) {
      const b = baseMap.get(k);
      const diff = c.n - (b ? b.n : 0);
      for (let i = 0; i < diff; i++) addSchedules.push(toWire(c.sample));
    }

    if (removeSchedules.length) patch.removeSchedules = removeSchedules;
    if (addSchedules.length) patch.addSchedules = addSchedules;
    return patch;
  }

  async function savePolicies() {
    if (!dirtyCount()) return true;
    const payload = buildPatchPayload();
    const sent = snapshot(); // 点保存那一刻的样子
    try {
      // 编辑按删旧、加新提交。只核对本次将写入的命令，不因已有命令而拦下备份或开关。
      const commands = (payload.addSchedules || []).filter(t => t.type === "command");
      if (commands.length) {
        const choice = await ctx.wait(confirm({
          title: "确认定时执行以下命令？",
          danger: true,
          body: commands.map(t => h("div", { style: "white-space: pre-wrap" }, h("b", { text: whenText(t) }), "：", document.createTextNode(t.args))),
          okText: "确认保存",
        }));
        if (choice !== "ok") return false;
      }
      await ctx.api.put(`/api/instances/${encodeURIComponent(inst.name)}/policies`, payload);
      const fresh = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/policies`).catch(() => null);
      if (fresh) {
        applyServerPolicies(fresh, { keepOrder: true, sent });
      } else if (dirtyCount(sent)) {
        // 重新读没读出来，途中又改过：发出去的那些算存上了，途中改的留着、仍算没保存
        state.base = sent;
        onDataChanged();
      } else {
        commitBase();
        syncList(0, { animate: false });
      }
      paintPresets();
      toast("已保存定时任务");
      return true;
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("保存定时任务失败", e);
      return false;
    }
  }

  function discardPolicies() {
    if (!dirtyCount()) return;
    state.crash = state.base.crash;
    state.auto = state.base.auto;
    state.list = state.base.list.map(t => ({ ...t }));
    state.order = [...state.base.order];
    if (crashSw) crashSw.setChecked(state.crash, { silent: true });
    if (autoSw) autoSw.setChecked(state.auto, { silent: true });
    paintAuto();
    onDataChanged();
  }

  // 后端那份换成这一页的清单。内容一样的接着用原来的编号：行不用重画，正开着的菜单也还认得自己那条
  function rowsFrom(data) {
    const ids = new Map();
    for (const t of state.list) ids.set(fullKey(t), [...(ids.get(fullKey(t)) || []), t.id]);
    return (Array.isArray(data.schedules) ? data.schedules : []).map(s => {
      const t = {
        type: s.type || "command",
        at: s.every ? "" : (parseHM(s.at) || s.at || ""),
        every: Number(s.every) || 0,
        args: s.args || "",
        group: (s.group || "").trim(),
      };
      const same = ids.get(fullKey(t));
      return { id: same && same.length ? same.shift() : ++seq, ...t };
    });
  }

  // 保存途中这一页又加、又删的（now 和发出去的 sent 比），照样加删到后端现在的 rows 上。
  // 别处这时也做了同样的改动、rows 里已经是改完的样子，就不再重做一遍（再加会加出两条一样的，同一件事跑两次）
  function replay(now, sent, rows) {
    const count = list => list.reduce((m, t) => m.set(fullKey(t), (m.get(fullKey(t)) || 0) + 1), new Map());
    const was = count(sent), cur = count(now), has = count(rows);
    let out = rows;
    for (const k of new Set([...was.keys(), ...cur.keys()])) {
      const mine = (cur.get(k) || 0) - (was.get(k) || 0); // 这一页途中多了几条（负的是少了几条）
      const theirs = (has.get(k) || 0) - (was.get(k) || 0); // 后端比发出去的多了几条
      if (mine > 0) {
        const used = new Set(out.map(t => t.id));
        const extra = now.filter(t => fullKey(t) === k && !used.has(t.id));
        out = [...out, ...extra.slice(0, Math.max(0, mine - Math.max(0, theirs)))];
      } else if (mine < 0) {
        let drop = Math.max(0, -mine - Math.max(0, -theirs));
        out = out.filter(t => !(drop > 0 && fullKey(t) === k && drop--));
      }
    }
    return out;
  }

  // sent：保存时传发出去的那一份。途中这一页又改过的接着摆在后端现在的样子上面，仍算没保存
  function applyServerPolicies(data, { keepOrder = false, sent = null } = {}) {
    const mine = { crash: state.crash, auto: state.auto, list: state.list };
    const prevOrder = keepOrder ? [...state.order] : [];
    const prevShut = keepOrder ? [...state.shut] : [];
    state.crash = !!data.crashRestart;
    state.auto = !!data.autoStart;
    state.list = rowsFrom(data);
    state.order = [...prevOrder];
    state.shut = new Set(prevShut);
    fixOrder();
    commitBase();
    if (sent) {
      if (mine.crash !== sent.crash) state.crash = mine.crash;
      if (mine.auto !== sent.auto) state.auto = mine.auto;
      state.list = replay(mine.list, sent.list, state.list);
      state.order = [...prevOrder];
      state.shut = new Set(prevShut);
      fixOrder();
    }
    if (crashSw) crashSw.setChecked(state.crash, { silent: true });
    if (autoSw) autoSw.setChecked(state.auto, { silent: true });
    paintAuto();
    if (listEl) syncList(0, { animate: false });
    paintPresets();
    if (savebar) savebar.update();
  }

  // ---- 时间输入 / 步进控件切换 ----
  function makeAtControl() {
    atInput = h("input", {
      type: "text",
      class: "tk-in",
      value: state.form.at,
      maxlength: "5",
      inputmode: "numeric",
      placeholder: "时:分",
      autocomplete: "off",
      spellcheck: "false",
      "aria-label": "每日执行时间（时:分）",
    });
    const msg = h("span", { class: "tk-msg", "data-tip": AT_BAD, text: "时间无效" });
    atWrap = h("label", { class: "tk-iw tk-at", "data-tip": "24 小时制，如 04:00、21:30" }, atInput, msg);
    atInput.addEventListener("input", () => {
      atWrap.classList.remove("is-bad");
      state.form.at = atInput.value;
      paintAddBtn();
    });
    atInput.addEventListener("blur", () => {
      const v = parseHM(atInput.value);
      if (v) {
        atInput.value = v;
        state.form.at = v;
        atWrap.classList.remove("is-bad");
        paintAddBtn();
      }
    });
    atInput.addEventListener("keydown", e => {
      if (e.key === "Enter") {
        e.preventDefault();
        addFromForm();
      }
    });
    stepper = null;
    return atWrap;
  }

  function makeEveryControl() {
    atWrap = null;
    atInput = null;
    const lo = MIN_EVERY[state.form.type] || 5;
    if (state.form.every < lo) state.form.every = lo;
    stepper = createStepper({
      value: state.form.every,
      steps: STEPS.filter(x => x >= lo),
      min: lo,
      max: MAX_EVERY,
      int: true,
      label: "执行间隔",
      minusTip: "缩短间隔",
      plusTip: "延长间隔",
      format: dur,
      editText: dur,
      parse: raw => parseDur(raw, state.form.every % 60 ? 1 : 60),
      hint: ({ min, max }) => `请输入 ${dur(min)}～${dur(max)}之间的间隔，如「90 分钟」「1.5 小时」`,
      onChange: v => {
        state.form.every = v;
      },
    });
    return stepper.el;
  }

  function mountWhenControl(dir = 0) {
    if (!whenSlot) return;
    const render = el => {
      el.replaceChildren(state.form.mode === "at" ? makeAtControl() : makeEveryControl());
    };
    if (!dir || !whenSlot.childNodes.length) {
      render(whenSlot);
      return;
    }
    swapItems(whenSlot, render, { dir, axis: "x" });
  }

  // ---- 页面搭建 ----
  function renderPage() {
    const proxy = isProxy();
    if (proxy && state.form.type === "backup") state.form.type = "restart";

    listEl = h("div", { class: "tk-list", role: "list" });
    const scrollWrap = h("div", { class: "tk-scroll" }, listEl);
    boxEl = h("section", { class: "tk-box" + (state.list.length ? "" : " is-none"), "aria-label": "定时任务" },
      scrollWrap,
      h("div", { class: "tk-none", text: "暂无定时任务" }),
    );

    // 预设胶囊
    presetBtns = new Map();
    const preRow = h("div", { class: "tk-pre" });
    for (const p of PRESETS) {
      const btn = h("button", { type: "button", class: "tk-chip", "data-pre": p.id });
      btn.addEventListener("click", () => {
        if (isProxy()) return;
        insertTask({ ...p.task });
      });
      presetBtns.set(p.id, btn);
      preRow.appendChild(btn);
    }

    // 类型分段选（B4-14：代理端禁用备份）
    typeSeg = createSeg({
      label: "任务类型",
      value: state.form.type,
      options: [
        { value: "restart", label: "重启" },
        { value: "command", label: "命令" },
        { value: "backup", label: "备份", disabled: proxy, reason: proxy ? PROXY_NO_BACKUP : "" },
      ],
      onChange: v => {
        state.form.type = v;
        paintCmdBox();
        paintStepperRange();
        paintAddBtn();
      },
    });

    // 时间分段选（每天 / 每隔）
    modeSeg = createSeg({
      label: "执行方式",
      value: state.form.mode,
      options: [
        { value: "at", label: "每天", tip: AT_TIP },
        { value: "every", label: "每隔", tip: EVERY_TIP },
      ],
      onChange: (v, prev) => {
        state.form.mode = v;
        mountWhenControl(v === "every" && prev === "at" ? 1 : -1);
        paintAddBtn();
      },
    });

    whenSlot = h("div", { class: "tk-whenv" });
    mountWhenControl(0);

    // 命令输入框
    cmdInput = h("input", {
      type: "text",
      class: "tk-in is-mono",
      value: state.form.args,
      placeholder: proxy ? "如 velocity reload" : "如 say 大家好",
      autocomplete: "off",
      spellcheck: "false",
      "aria-label": "命令内容",
    });
    cmdInput.addEventListener("input", () => {
      cmdWrap.classList.remove("is-bad");
      state.form.args = cmdInput.value;
      paintAddBtn();
    });
    cmdInput.addEventListener("keydown", e => {
      if (e.key === "Enter") {
        e.preventDefault();
        addFromForm();
      }
    });
    cmdWrap = h("label", { class: "tk-iw tk-cmd" },
      cmdInput,
      h("span", { class: "tk-msg", "data-tip": CMD_NEED, text: "请填写命令" }),
    );

    // 文件夹选择按钮
    folderValEl = h("span", { class: "tk-selv is-ph", text: "无文件夹" });
    folderBtnEl = h("button", {
      type: "button",
      class: "tk-sel",
      "aria-haspopup": "menu",
      "aria-expanded": "false",
    },
      h("span", { html: icon("folder") }).firstElementChild,
      folderValEl,
      h("span", { class: "tk-sel-chev", html: icon("chevronDown") }),
    );
    folderBtnEl.addEventListener("click", () => {
      const names = [...state.order];
      if (state.form.group && !names.includes(state.form.group)) names.push(state.form.group);
      openFolderMenu(folderBtnEl, {
        names,
        current: state.form.group,
        align: "left",
        matchWidth: true,
        onMove: g => {
          state.form.group = g;
          paintFolderBtn();
        },
      });
    });

    // 添加按钮
    addBtnEl = h("button", { type: "button", class: "k-btn tk-addb" },
      h("span", { html: icon("plus") }).firstElementChild,
      h("span", { text: "添加" }),
    );
    addBtnEl.addEventListener("click", () => addFromForm());

    const fld = (label, ctl) => h("div", { class: "tk-fld" }, h("span", { class: "tk-lb", text: label }), ctl);
    const addSection = h("section", { class: "tk-add", "aria-label": "添加定时任务" },
      preRow,
      h("div", { class: "tk-hr" }),
      fld("类型", typeSeg.el),
      fld("时间", h("div", { class: "tk-wrow" }, modeSeg.el, whenSlot)),
      fld("命令", cmdWrap),
      fld("文件夹", folderBtnEl),
      h("div", { class: "tk-foot" }, addBtnEl),
    );

    // 底部保存条（左崩溃自动重启开关，右 kit/savebar）
    crashSw = createSwitch({
      label: "崩溃自动重启",
      checked: state.crash,
      tip: CRASH_TIP,
      onChange: on => {
        state.crash = on;
        if (savebar) savebar.update();
      },
    });
    autoSw = createSwitch({
      label: "随 MineDeck 启动",
      checked: state.auto,
      tip: autoTip(),
      onChange: on => {
        state.auto = on;
        if (savebar) savebar.update();
      },
    });
    paintAuto();
    savebar = createSavebar({
      ctx,
      dirty: dirtyCount,
      save: savePolicies,
      discard: discardPolicies,
    });
    savebar.setNote(h("div", { class: "tk-sws" }, crashSw.el, autoSw.el), "crash", { animate: false });

    root = h("div", { class: "tk" }, boxEl, addSection, savebar.el);
    ctx.el.replaceChildren(root);

    vscroll = attachVScroll({ wrap: scrollWrap, list: listEl });
    listEl.addEventListener("scroll", () => {
      if (folderMenu && root && root.contains(folderMenu.anchor)) closeFolderMenu();
    }, { passive: true });

    paintPresets();
    paintCmdBox();
    paintFolderBtn();
    paintAddBtn();
    syncList(0, { animate: false });
    savebar.update();

    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(() => {
        if (!root || !root.isConnected) return;
        listEl.querySelectorAll(".tk-row").forEach(fitWhat);
        typeSeg.place(false);
        modeSeg.place(false);
      });
    }
  }

  // 随 MineDeck 启动：另一台也开着、联机端口又相同时（服务器列表里的 autoStart、connectPort），关着的开关拦下
  function autoClash() {
    const list = servers.value;
    const port = Number(inst && inst.connectPort) || 0;
    if (!Array.isArray(list) || port <= 0) return "";
    const other = list.find(s => s && s.name !== inst.name && s.autoStart && Number(s.connectPort) === port);
    return other ? autoClashText(other.name, port) : "";
  }

  function paintAuto() {
    if (!autoSw) return;
    const why = state.auto ? "" : autoClash();
    autoSw.setDisabled(!!why, why);
  }

  ctx.sub(servers, () => paintAuto());
  ctx.sub(appInfo, () => autoSw?.setTip(autoTip()));

  function renderLoading() {
    ctx.el.replaceChildren(h("div", { class: "tk-state" }, skeletonRows({ count: 5, widths: [70, 56, 64, 48, 60] })));
  }

  function renderError(err) {
    const node = errorState("无法加载定时任务", err, { onRetry: () => ctx.run(load) });
    if (node) ctx.el.replaceChildren(h("div", { class: "tk-state" }, node));
  }

  async function load() {
    renderLoading();
    try {
      const data = await ctx.api.get(`/api/instances/${encodeURIComponent(inst.name)}/policies`);
      loaded = true;
      state.crash = !!data.crashRestart;
      state.auto = !!data.autoStart;
      state.list = (Array.isArray(data.schedules) ? data.schedules : []).map(s => ({
        id: ++seq,
        type: s.type || "command",
        at: s.every ? "" : (parseHM(s.at) || s.at || ""),
        every: Number(s.every) || 0,
        args: s.args || "",
        group: (s.group || "").trim(),
      }));
      state.order = [];
      state.shut.clear();
      fixOrder();
      commitBase();
      renderPage();
    } catch (e) {
      if (isLeft(e)) return;
      renderError(e);
    }
  }

  ctx.run(load);

  return {
    onInstUpdate(nextInst) {
      const prevStatus = inst && inst.status;
      inst = nextInst;
      if (loaded && prevStatus !== (inst && inst.status)) {
        syncList(0, { animate: false });
      }
      paintAuto();
    },
    destroy() {
      clearTimeout(noneTimer);
      closeFolderMenu({ instant: true });
      closeMenu({ instant: true });
      if (vscroll) { vscroll.destroy(); vscroll = null; }
      if (typeSeg) { typeSeg.destroy(); typeSeg = null; }
      if (modeSeg) { modeSeg.destroy(); modeSeg = null; }
      if (savebar) { savebar.destroy(); savebar = null; }
    },
  };
}
