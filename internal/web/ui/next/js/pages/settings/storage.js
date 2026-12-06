// 全局设置 -> 存储位置（MASTER 第 4.2、6、12 节；B5-12）。
// 文件夹路径（服务器存放文件夹、备份存放文件夹、程序数据文件夹）与两类备份保留份数（手动 / 定时，步进 + 快捷预设 + 离开前未保存拦）。
// 「Windows 安全中心排除项」那一行（作者 12-05 定，草图 design-system/redesign/settings-storage.js）：只有窗口版有，
// 加的是 frpc 的两个文件夹和程序本身；点了由宿主以管理员身份跑 PowerShell，结果写在那一行里（共用状态在 parts/defender.js）。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { ms, reduced } from "../../core/motion.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { createStepper } from "../../kit/stepper.js";
import { swapEl } from "../../kit/swap.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import * as defender from "../../parts/defender.js";

const NAME = { servers: "服务器存放文件夹", backups: "备份存放文件夹", base: "程序数据文件夹" };
const CFG_KEY = { servers: "serversDir", backups: "backupsDir" };
const SUB = { servers: "servers", backups: "backups" };

const DESC = {
  servers: "新建的服务器将保存在此文件夹中，每台对应一个子文件夹（中文名称不会直接用作文件夹名）。\n更改后立即生效，仅影响之后新建的服务器，已有服务器不会移动且可正常使用。",
  backups: "全部备份（含运行中、已停止及手动、定时备份）均保存在此文件夹中，每台服务器对应一个子文件夹。\n更改后立即生效，仅影响之后创建的备份，已有备份不会移动且可正常使用。",
  base: "存放程序本体、已下载的 Java 及缓存文件，可整个文件夹直接复制迁移。",
};
const REMOTE = "仅限本机操作；通过手机远程管理时需在主机上更改";
const SAME_TIP = "可以设为同一位置，但备份会与服务器文件混在一起不易区分；磁盘损坏时两者会同时丢失。建议为备份另选独立文件夹，最好位于其他磁盘。";

const LAD = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 12, 15, 20, 24, 30, 48, 72, 100, 168, 200, 300, 500, 1000];
const SPLIT = "手动备份与定时备份分开计数，各自保留，互不挤占。";

function fmtSpan(mins) {
  if (mins % 1440 === 0) return `${mins / 1440} 天`;
  if (mins < 2880) return `${+(mins / 60).toFixed(1)} 小时`;
  return `${Math.round(mins / 1440)} 天`;
}

const KROWS = {
  m: {
    cfgKey: "backupKeep",
    name: "每台服务器手动备份保留份数",
    presets: [5, 10, 24, 48],
    tip: () => SPLIT + "此项适用于手动备份：「立即备份存档」、AI 助手创建的备份，以及还原前自动创建的备份。\n"
      + "创建新备份时，超出上限的最旧手动备份将自动删除（「还原前自动」备份计入此上限，定时备份不计入）。此上限对所有服务器生效，修改后于下次备份时起效。",
  },
  s: {
    cfgKey: "scheduledBackupKeep",
    name: "每台服务器定时备份保留份数",
    presets: [24, 48, 72, 168],
    tip: n => SPLIT + "此项适用于定时备份：定时任务创建的备份（标签「定时」），包括「每小时存档」。\n"
      + "创建新的定时备份时，超出上限的最旧定时备份将自动删除。此上限对所有服务器生效，修改后于下次备份时起效。\n"
      + `若每隔 1 小时备份一次，保留 ${n} 份约覆盖最近 ${fmtSpan(n * 60)}。`,
  },
};

// ---- Windows 安全中心排除项的字（照草图 settings-storage.js；Go 那边给的一句 msg 和原文 detail 接进悬停） ----
const DEF_NAMES = ["frpc 程序", "frpc 下载缓存", "MineDeck 程序本身"]; // 宿主给的三处依次是 runtimes\frpc、cache\frpc、程序本身
function defTip(targets) {
  const list = targets.length
    ? "加入后，Windows 安全中心将不再扫描以下三处：\n" + targets.map((p, i) => DEF_NAMES[i] ? `${p}（${DEF_NAMES[i]}）` : p).join("\n") + "\n"
    : "加入后，Windows 安全中心将不再扫描 frpc 所在的两个文件夹和 MineDeck 程序本身。\n";
  return "frp 等内网穿透程序常被误报为风险软件，frpc 在下载、解压或运行时可能被 Windows 安全中心隔离。" + list
    + "服务器、核心、模组与整合包仍照常扫描。此操作需要管理员权限，会弹出 Windows PowerShell 确认窗口。如果安装了其他杀毒软件，需在该软件中单独设置。"
    + "MineDeck 仅记录自身是否添加过排除项，如果在 Windows 安全中心手动移除，此处无法检测到。";
}
const defManual = verb => `可在 Windows 安全中心手动${verb}：病毒和威胁防护 → 管理设置 → 排除项`;
// 没做成的几种：框里那句（短）、悬停（Go 给的那句，后面接手动做的路径和原文）。cancelled 是用户自己选的，不标黄
function defResultView(r) {
  const add = r.action !== "remove", verb = add ? "添加" : "删除", msg = String(r.msg || ""), detail = String(r.detail || "");
  const withDetail = s => [s, detail].filter(Boolean).join("\n\n");
  switch (r.kind) {
    case "cancelled":
      return { warn: false, line: `${add ? "未加入" : "未撤销"}：在系统确认窗口中选择了「否」`, tip: "" };
    case "blocked":
      return { warn: true, line: `${add ? "加入失败" : "撤销失败"}：组策略禁止运行 PowerShell`, tip: withDetail(`${msg}。\n${defManual(verb)}`) };
    case "unavailable":
      return { warn: true, line: `${add ? "加入失败" : "撤销失败"}：Windows 安全中心未运行`,
        tip: withDetail(add ? `${msg}。使用其他杀毒软件时，可在该软件中将上述位置设为信任。` : `${msg}。`) };
    case "unapplied":
      return { warn: true, line: add ? "加入失败：未生效，可能受单位策略管理" : "撤销失败：仍在排除项中，可能受单位策略管理",
        tip: withDetail(`${msg}。\n${defManual(verb)}`) };
    case "unsaved":
      return { warn: true, line: add ? "已加入，但 MineDeck 未能记录" : "已撤销，但 MineDeck 未能记录", tip: detail || msg };
    default: // failed、refused：框里只写结论
      return { warn: true, line: add ? "加入失败" : "撤销失败", tip: withDetail(msg) };
  }
}
const P2 = n => String(n).padStart(2, "0");
function fmtAt(iso) {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? "" : `${d.getFullYear()}-${P2(d.getMonth() + 1)}-${P2(d.getDate())} ${P2(d.getHours())}:${P2(d.getMinutes())}`;
}

function makeIcon(name, cls = "") {
  const w = h("span", { html: icon(name, cls) });
  return w.firstElementChild;
}

function normPath(p) {
  return String(p || "").replace(/\//g, "\\").replace(/\\+$/, "").toLowerCase();
}

// 两组路径是不是同一组（不管先后；大小写、末尾的反斜杠不算，同宿主的 samePaths）
function samePaths(a, b) {
  const has = (list, p) => list.some(x => normPath(x) === normPath(p));
  return a.every(p => has(b, p)) && b.every(p => has(a, p));
}

function joinSub(base, sub) {
  const b = String(base || "");
  if (!b) return sub;
  const sep = b.includes("/") && !b.includes("\\") ? "/" : "\\";
  return b.replace(/[\\/]+$/, "") + sep + sub;
}

function splitPathParts(p) {
  const s = String(p || "");
  const clean = s.replace(/[\\/]+$/, "");
  const i = Math.max(clean.lastIndexOf("\\"), clean.lastIndexOf("/"));
  return i <= 0 ? ["", s] : [s.slice(0, i), s.slice(i)];
}

export function mount(ctx) {
  const st = {
    local: true,
    base: "D:\\MineDeck",
    serversRoot: "D:\\MineDeck\\servers",
    backupsRoot: "D:\\MineDeck\\backups",
    serversRaw: "",
    backupsRaw: "",
    keep: {
      m: { val: 10, saved: 10, saving: false, inited: false },
      s: { val: 24, saved: 24, saving: false, inited: false },
    },
  };

  // ---- 路径块 ----
  const sameWarnEl = h("span", { class: "ss-same", hidden: true, "data-tip": SAME_TIP },
    makeIcon("warn"), "服务器与备份共用同一文件夹",
  );

  function buildPathField(which, fullSpan = false) {
    const pickable = which !== "base";
    const hdSpan = h("span", { class: "hd" });
    const tlSpan = h("span", { class: "tl" });
    const openBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "data-ss": "open",
      "data-w": which,
      "aria-label": `打开${NAME[which]}`,
      "data-tip": "打开文件夹",
      html: icon("share"),
    });
    const resetBtn = pickable
      ? h("button", {
          type: "button",
          class: "k-btn-ico",
          "data-ss": "reset",
          "data-w": which,
          "aria-label": `恢复默认${NAME[which]}`,
          html: icon("refresh"),
        })
      : null;

    const box = h("div", {
      class: "ss-pb" + (pickable ? " is-pick" : ""),
      "data-w": which,
      role: pickable ? "button" : undefined,
      tabindex: pickable ? "0" : undefined,
      "aria-label": pickable ? `更改${NAME[which]}…` : undefined,
    },
      makeIcon("folder"),
      h("b", { class: "ss-pt" }, hdSpan, tlSpan),
      openBtn,
      resetBtn,
    );

    const field = h("div", { class: "ss-f" + (fullSpan ? " is-full" : "") },
      h("div", { class: "ss-lb" },
        h("span", { "data-tip": DESC[which], text: NAME[which] }),
        which === "backups" ? h("span", { class: "ss-sp" }) : null,
        which === "backups" ? sameWarnEl : null,
      ),
      box,
    );

    const currentPath = () => (which === "base" ? st.base : which === "servers" ? st.serversRoot : st.backupsRoot);
    const rawValue = () => (which === "servers" ? st.serversRaw : st.backupsRaw);

    let lastToast = null;

    async function applyDir(nextRaw, prevRaw, undoable = true, customMsg = "") {
      const cfgKey = CFG_KEY[which];
      const outer = ctx.outer || ctx;
      try {
        await ctx.api.put("/api/config", { [cfgKey]: nextRaw });
        await appInfo.refresh().catch(() => {});
        if (lastToast) { lastToast.dismiss(); lastToast = null; }
        if (undoable) {
          lastToast = toast(customMsg || `已更改${NAME[which]}，立即生效`, {
            actions: [{
              label: "撤销",
              aria: `撤销更改${NAME[which]}`,
              close: true,
              onClick: () => {
                outer.run(async () => {
                  try {
                    await outer.api.put("/api/config", { [cfgKey]: prevRaw });
                    await appInfo.refresh().catch(() => {});
                  } catch (e) {
                    toastErr(`恢复${NAME[which]}失败`, e);
                  }
                });
              },
            }],
          });
        }
      } catch (e) {
        toastErr(`更改${NAME[which]}失败`, e);
      }
    }

    if (pickable) {
      const doPick = () => {
        if (!st.local) return;
        ctx.run(async () => {
          try {
            const res = await ctx.api.post("/api/pickdir", { title: `选择${NAME[which]}` });
            const chosen = String((res && res.path) || "").trim();
            if (!chosen) return;
            const prevRaw = rawValue();
            if (normPath(chosen) === normPath(currentPath())) return;
            await applyDir(chosen, prevRaw, true);
          } catch (e) {
            toastErr("打开文件夹选择框失败", e);
          }
        });
      };
      box.addEventListener("click", e => {
        if (e.target instanceof Element && e.target.closest("button")) return;
        doPick();
      });
      box.addEventListener("keydown", e => {
        if (e.target !== box) return;
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          doPick();
        }
      });
      resetBtn.addEventListener("click", e => {
        e.stopPropagation();
        const prevRaw = rawValue();
        if (!st.local || !prevRaw) return;
        ctx.run(() => applyDir("", prevRaw, true, `已恢复默认${NAME[which]}`));
      });
    }

    openBtn.addEventListener("click", e => {
      e.stopPropagation();
      if (!st.local) return;
      ctx.run(async () => {
        try {
          await ctx.api.post("/api/openpath", { path: currentPath() });
        } catch (err) {
          toastErr("打开文件夹失败", err);
        }
      });
    });

    function paint() {
      const p = currentPath();
      const [hd, tl] = splitPathParts(p);
      hdSpan.textContent = hd;
      tlSpan.textContent = tl;
      if (pickable) {
        if (!st.local) {
          setHold(box, REMOTE);
        } else {
          setHold(box, "");
          setTip(box, `${p}\n点击更改文件夹（${REMOTE}）`);
        }
        const hasCustom = !!rawValue();
        if (!st.local) {
          setIdle(resetBtn, false);
          setHold(resetBtn, REMOTE);
        } else if (!hasCustom) {
          setHold(resetBtn, "");
          setIdle(resetBtn, true, "当前已是默认文件夹");
        } else {
          setHold(resetBtn, "");
          setIdle(resetBtn, false);
          setTip(resetBtn, `恢复默认文件夹（${joinSub(st.base, SUB[which])}）`);
        }
      } else {
        setTip(box, p);
      }
      if (!st.local) {
        setHold(openBtn, REMOTE);
      } else {
        setHold(openBtn, "");
        setTip(openBtn, "打开文件夹");
      }
    }

    return { field, paint };
  }

  const fServers = buildPathField("servers");
  const fBackups = buildPathField("backups");
  const fBase = buildPathField("base", false);

  // ---- Windows 安全中心排除项（只有窗口版有；作者 12-05 定，草图 settings-storage.js） ----
  // 一个和路径框一样的框：锁图标、状态那一句、框里右边一颗 28 高的「加入…」或「撤销…」。状态照记录（parts/defender.js 的 record）、
  // 正在等系统确认、上一次没做成的结果三样定；结果下一次点之前一直在。要加的三处由宿主给，名字的悬停写出来，也拿来和记录比是不是同一组
  function buildDefField() {
    let targets = [], targetsLoaded = false, act = "add", shown = null;
    const lbl = h("span", { text: "Windows 安全中心排除项" });
    const line = h("span", { class: "ss-ds" });
    const btn = h("button", { type: "button", class: "k-btn k-btn-sm ss-def-btn", "data-ss": "def" });
    const box = h("div", { class: "ss-db" }, makeIcon("lock"), line, btn);
    const field = h("div", { class: "ss-f ss-def" }, h("div", { class: "ss-lb" }, lbl), box);

    function view() {
      const rec = defender.record(), pend = defender.pending(), res = defender.result();
      // 记着的和现在要加的是不是同一组：三处还没从宿主取回来时先算同一组，免得一打开闪一下「旧位置」
      const here = rec && (!targetsLoaded || samePaths(rec.paths, targets));
      const v = { line: "未加入", warn: false, tip: "", btn: rec ? "撤销…" : "加入…", act: rec ? "remove" : "add", busy: false,
        btip: rec ? "从排除项中移除（将弹出系统确认窗口）" : "以管理员身份加入（将弹出系统确认窗口）" };
      if (pend) return { ...v, line: "等待系统确认…", btn: pend === "add" ? "加入…" : "撤销…", busy: true, btip: "" };
      if (here) v.line = fmtAt(rec.at) ? `已加入 · ${fmtAt(rec.at)}` : "已加入";
      else if (rec) { v.line = "当前排除项为旧位置"; v.tip = `此前加入的是以下位置，撤销将移除它们：\n${rec.paths.join("\n")}`; }
      if (res) Object.assign(v, defResultView(res));
      return v;
    }
    function paint() {
      const v = view();
      act = v.act;
      if (shown === null) line.textContent = v.line; // 状态那一句逐项换（第一次直接画）
      else if (shown !== v.line) swapEl(line, v.line);
      shown = v.line;
      line.classList.toggle("is-warn", v.warn);
      setTip(line, v.tip);
      setTip(lbl, defTip(targets));
      btn.replaceChildren(...(v.busy ? [makeIcon("spinner", "k-spin")] : []), v.btn);
      if (v.busy) { setIdle(btn, true); setTip(btn, ""); } // 正在进行中的那颗：灰着、点了没反应（规范第九节），同草图不带悬停
      else { setIdle(btn, false); setTip(btn, v.btip); }
    }
    btn.addEventListener("click", () => {
      if (defender.pending()) return;
      const a = act;
      ctx.run(async () => {
        try {
          await defender.start(a);
        } catch (e) {
          toastErr(a === "add" ? "加入排除项失败" : "撤销排除项失败", e);
        }
      });
    });
    // 从联机页隧道报错里的「加入排除项…」跳过来：框外一圈强调色亮两下，光标落到键上（不替用户点）
    function flash() {
      if (!box.isConnected) return;
      box.classList.remove("is-flash");
      void box.offsetWidth;
      box.classList.add("is-flash");
      btn.focus({ preventScroll: true });
    }
    box.addEventListener("animationend", () => box.classList.remove("is-flash"));
    return {
      field, paint, flash,
      setTargets(t) { targets = t; targetsLoaded = true; paint(); },
    };
  }
  const fDef = defender.available ? buildDefField() : null;

  // ---- 两行保留份数（B5-12） ----
  const keepRows = {};

  function buildKeepRow(kid) {
    const def = KROWS[kid];
    const rowSt = st.keep[kid];
    const lblSpan = h("span", { "data-tip": def.tip(rowSt.val), text: def.name });
    const stepper = createStepper({
      value: rowSt.val,
      steps: LAD,
      min: 1,
      max: 1000,
      format: v => `${v} 份`,
      label: def.name,
      onChange: v => {
        rowSt.val = v;
        paint();
      },
    });
    const presetBtns = def.presets.map(n => h("button", {
      type: "button",
      class: "k-btn k-btn-chip",
      "data-keep": kid,
      "data-n": String(n),
      text: `${n} 份`,
      onclick: () => {
        if (rowSt.saving) return;
        stepper.setValue(n);
      },
    }));
    const saveBtn = h("button", {
      type: "button",
      class: "k-btn ss-save",
      "data-ss": "save",
      "data-k": kid,
      text: "保存",
      onclick: () => saveKeep(kid),
    });

    const el = h("div", { class: "ss-f ss-keep", "data-k": kid },
      h("div", { class: "ss-lb" }, lblSpan, h("i", { class: "ss-dot", "aria-hidden": "true" })),
      h("div", { class: "ss-kr" },
        h("div", { class: "ss-stp-wrap" }, stepper.el),
        h("div", { class: "ss-pre", role: "group", "aria-label": `${def.name}快捷预设` }, ...presetBtns),
        saveBtn,
      ),
    );

    function paint() {
      const dirty = rowSt.val !== rowSt.saved;
      el.classList.toggle("is-mod", dirty);
      setTip(lblSpan, def.tip(rowSt.val));
      if (stepper.value !== rowSt.val) stepper.setValue(rowSt.val, { silent: true });
      stepper.setDisabled(rowSt.saving);
      for (const b of presetBtns) {
        const on = Number(b.dataset.n) === rowSt.val;
        b.classList.toggle("is-on", on);
        b.setAttribute("aria-pressed", String(on));
        b.disabled = rowSt.saving;
      }
      saveBtn.classList.toggle("k-btn-pri", dirty && !rowSt.saving);
      if (rowSt.saving) {
        setIdle(saveBtn, true, "正在保存…");
      } else if (!dirty) {
        setIdle(saveBtn, true, "暂无未保存的修改");
      } else {
        setIdle(saveBtn, false);
      }
      saveBtn.replaceChildren(...(rowSt.saving ? [makeIcon("spinner", "k-spin")] : []), "保存");
    }

    keepRows[kid] = { el, paint, stepper };
    return el;
  }

  async function saveKeep(kid) {
    const rowSt = st.keep[kid];
    if (rowSt.saving || rowSt.val === rowSt.saved) return true;
    const want = rowSt.val;
    rowSt.saving = true;
    keepRows[kid].paint();
    try {
      await ctx.api.put("/api/config", { [KROWS[kid].cfgKey]: want });
      rowSt.saving = false;
      rowSt.saved = want;
      rowSt.val = want;
      keepRows[kid].paint();
      await appInfo.refresh().catch(() => {});
      return true;
    } catch (e) {
      rowSt.saving = false;
      keepRows[kid].paint();
      if (!isLeft(e)) toastErr(`保存${KROWS[kid].name}失败`, e);
      return false;
    }
  }

  async function saveAllKeep() {
    const patch = {};
    const dirtyIds = [];
    for (const kid of ["m", "s"]) {
      const r = st.keep[kid];
      if (r.val !== r.saved) {
        patch[KROWS[kid].cfgKey] = r.val;
        dirtyIds.push(kid);
      }
    }
    if (!dirtyIds.length) return true;
    for (const kid of dirtyIds) { st.keep[kid].saving = true; keepRows[kid].paint(); }
    try {
      await ctx.api.put("/api/config", patch);
      for (const kid of dirtyIds) {
        st.keep[kid].saving = false;
        st.keep[kid].saved = st.keep[kid].val;
        keepRows[kid].paint();
      }
      await appInfo.refresh().catch(() => {});
      return true;
    } catch (e) {
      for (const kid of dirtyIds) { st.keep[kid].saving = false; keepRows[kid].paint(); }
      if (!isLeft(e)) toastErr("保存备份保留份数失败", e);
      return false;
    }
  }

  function discardAllKeep() {
    for (const kid of ["m", "s"]) {
      st.keep[kid].val = st.keep[kid].saved;
      keepRows[kid].paint();
    }
  }

  ctx.guard({
    dirty: () => (st.keep.m.val !== st.keep.m.saved ? 1 : 0) + (st.keep.s.val !== st.keep.s.saved ? 1 : 0),
    save: saveAllKeep,
    discard: discardAllKeep,
  });

  // ---- 装配 ----
  const grid = h("div", { class: "ss-grid" },
    fServers.field,
    fBackups.field,
    fBase.field,
    fDef ? fDef.field : null,
    h("i", { class: "ss-hr" }),
    buildKeepRow("m"),
    buildKeepRow("s"),
  );
  const root = h("div", { class: "ss" },
    h("section", { class: "ss-col", "aria-label": "存储位置" }, grid),
  );
  ctx.el.replaceChildren(root);

  function paintAll() {
    sameWarnEl.hidden = normPath(st.serversRoot) !== normPath(st.backupsRoot);
    fServers.paint();
    fBackups.paint();
    fBase.paint();
    if (fDef) fDef.paint();
    keepRows.m.paint();
    keepRows.s.paint();
  }

  const syncInfo = info => {
    if (!info || typeof info !== "object") return;
    st.local = info.local !== false;
    const cfg = info.config || {};
    st.base = info.base || "D:\\MineDeck";
    st.serversRaw = cfg.serversDir || "";
    st.backupsRaw = cfg.backupsDir || "";
    st.serversRoot = info.serversRoot || st.serversRaw || joinSub(st.base, "servers");
    st.backupsRoot = info.backupsRoot || st.backupsRaw || joinSub(st.base, "backups");

    const nextM = Number(cfg.backupKeep) > 0 ? Number(cfg.backupKeep) : 10;
    const nextS = Number(info.scheduledBackupKeep) > 0
      ? Number(info.scheduledBackupKeep)
      : (Number(cfg.scheduledBackupKeep) > 0 ? Number(cfg.scheduledBackupKeep) : Math.max(24, nextM));
    if (!st.keep.m.inited || st.keep.m.val === st.keep.m.saved) {
      st.keep.m.val = nextM;
      st.keep.m.inited = true;
    }
    st.keep.m.saved = nextM;
    if (!st.keep.s.inited || st.keep.s.val === st.keep.s.saved) {
      st.keep.s.val = nextS;
      st.keep.s.inited = true;
    }
    st.keep.s.saved = nextS;
    paintAll();
  };

  ctx.sub(appInfo, syncInfo);
  paintAll();
  ctx.run(() => appInfo.load().then(syncInfo));
  if (fDef) {
    ctx.sub(defender, () => fDef.paint()); // 开始等、结果回来、记录取回来
    ctx.run(async () => { const t = await ctx.wait(defender.targets()); fDef.setTargets(t); });
    // 等这一页淡进来再闪（路由换页的淡入，「减少动态」开着时不播、不用等）
    if (defender.takeFlash()) ctx.timer(() => fDef.flash(), reduced() ? 0 : ms("--dur-page-in"));
  }

  return {};
}
