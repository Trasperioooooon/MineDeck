// 全局设置 -> 存储位置（MASTER 第 4.2、6、12 节；B5-12）。
// 文件夹路径（服务器存放文件夹、备份存放文件夹、程序数据文件夹）与两类备份保留份数（手动 / 定时，步进 + 快捷预设 + 离开前未保存拦）。
// 「Windows 安全中心排除项」那一行（作者 12-05 定，草图 design-system/redesign/settings-storage.js）：只有窗口版有，
// 加的是 frpc 的两个文件夹和程序本身；点了由宿主以管理员身份跑 PowerShell，结果写在那一行里（共用状态在 parts/defender.js）。
// 12-06：首次引导里能只加其中一组，记着的是三处里的一部分时照实写加了哪些，「加入…」补上没加的，「撤销…」撤掉记着的全部（草图 &def=part）。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { localOnly } from "../../core/env.js";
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
// Linux 无界面版：程序可能装在 /usr/local/bin（--readonly-bin），搬到别的服务器也要重新装服务，不说「程序本体」「直接复制迁移」
const DESC_BASE_LINUX = "存放配置、已下载的 Java 与缓存文件。";
const REMOTE = () => localOnly("storage");
// Linux 无界面版弹不出选文件夹的框，服务单元也只许写数据目录：两个存放文件夹只显示路径、点不了，框底下写这一句（作者 12-16 定）
const FIXED_LINUX = { servers: "Linux 版的服务器放在数据目录里", backups: "Linux 版的备份放在数据目录里" };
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

// ---- Windows 安全中心排除项的字（照草图 settings-storage.js；没做成的几种的说法在 parts/defender.js 的 resultView，引导页那一页也用） ----
const DEF_NAMES = ["frpc 程序", "frpc 下载缓存", "MineDeck 程序本身"]; // 宿主给的三处依次是 runtimes\frpc、cache\frpc、程序本身
function defTip(targets) {
  const list = targets.length
    ? "加入后，Windows 安全中心将不再扫描以下三处：\n" + targets.map((p, i) => DEF_NAMES[i] ? `${p}（${DEF_NAMES[i]}）` : p).join("\n") + "\n"
    : "加入后，Windows 安全中心将不再扫描 frpc 所在的两个文件夹和 MineDeck 程序本身。\n";
  return "frp 等内网穿透程序常被误报为风险软件，frpc 在下载、解压或运行时可能被 Windows 安全中心隔离。" + list
    + "服务器、核心、模组与整合包仍照常扫描。此操作需要管理员权限，会弹出 Windows PowerShell 确认窗口。如果安装了其他杀毒软件，需在该软件中单独设置。"
    + "MineDeck 仅记录自身是否添加过排除项，如果在 Windows 安全中心手动移除，此处无法检测到。";
}
const DEF_ADD_TIP = "以管理员身份加入（将弹出系统确认窗口）";
const DEF_FILL_TIP = "以管理员身份补上未加入的位置（将弹出系统确认窗口）"; // 只加了一部分时的「加入…」
const DEF_DEL_TIP = "从排除项中移除（将弹出系统确认窗口）";
// 只加了一部分时（12-06，草图 &def=part）：框里那句写加了哪些——frpc 的两个文件夹都在叫「frpc 文件夹」，只有一个时照名字悬停里的叫法，
// 程序本身写 exe 的文件名；时间放不下（框里右边两颗键），写在悬停第一行。悬停分「已加入」「未加入」列出完整路径。has(i)：第 i 处记着没有
function defPartName(targets, has) {
  const exe = targets.length > 2 && has(2) ? splitPathParts(targets[2])[1].replace(/^[\\/]/, "") : "";
  const frpc = has(0) && has(1) ? ["frpc 文件夹"] : [0, 1].filter(has).map(i => DEF_NAMES[i]);
  return [exe, ...frpc].filter(Boolean).join("、");
}
function defPartTip(targets, has, at) {
  const rows = on => targets.map((p, i) => (has(i) === on ? `${p}（${DEF_NAMES[i] || ""}）` : "")).filter(Boolean).join("\n");
  return `${at ? `已加入（${at}）：` : "已加入："}\n${rows(true)}\n未加入：\n${rows(false)}`;
}

function makeIcon(name, cls = "") {
  const w = h("span", { html: icon(name, cls) });
  return w.firstElementChild;
}

function normPath(p) {
  return String(p || "").replace(/\//g, "\\").replace(/\\+$/, "").toLowerCase();
}

// a 里的每一条是不是都在 b 里（不管先后；大小写、末尾的反斜杠不算，同宿主的 allIn）。两边都在对方里就是同一组
function allIn(a, b) {
  return a.every(p => b.some(x => normPath(x) === normPath(p)));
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
    headless: !!appInfo.value?.headless, // 已经知道是 Linux 的：打开文件夹的键一开始就不建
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
    // 打开文件夹：Linux（无界面版）上整颗不进页面（作者 12-16 定），平台晚到时 paint 里拿掉
    const makeOpenBtn = () => {
      const b = h("button", {
        type: "button",
        class: "k-btn-ico",
        "data-ss": "open",
        "data-w": which,
        "aria-label": `打开${NAME[which]}`,
        "data-tip": "打开文件夹",
        html: icon("share"),
      });
      b.addEventListener("click", e => {
        e.stopPropagation();
        if (!st.local || st.headless) return;
        ctx.run(async () => {
          try {
            await ctx.api.post("/api/openpath", { path: currentPath() });
          } catch (err) {
            toastErr("打开文件夹失败", err);
          }
        });
      });
      return b;
    };
    let openBtn = st.headless ? null : makeOpenBtn();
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

    const lbSpan = h("span", { "data-tip": DESC[which], text: NAME[which] });
    const noteEl = pickable ? h("div", { class: "k-field-note" }) : null; // Linux 上说为什么点不了；空着时不占地方
    const field = h("div", { class: "ss-f" + (fullSpan ? " is-full" : "") },
      h("div", { class: "ss-lb" },
        lbSpan,
        which === "backups" ? h("span", { class: "ss-sp" }) : null,
        which === "backups" ? sameWarnEl : null,
      ),
      box,
      noteEl,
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
        if (!st.local || st.headless) return;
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

    function paint() {
      const p = currentPath();
      const [hd, tl] = splitPathParts(p);
      hdSpan.textContent = hd;
      tlSpan.textContent = tl;
      if (pickable) {
        // Linux（无界面版）上框只显示路径：不当按钮、Tab 不到，底下写一句为什么
        box.classList.toggle("is-pick", !st.headless);
        if (st.headless) {
          box.removeAttribute("role");
          box.removeAttribute("tabindex");
          box.removeAttribute("aria-label");
        } else {
          box.setAttribute("role", "button");
          box.setAttribute("tabindex", "0");
          box.setAttribute("aria-label", `更改${NAME[which]}…`);
        }
        noteEl.textContent = st.headless ? FIXED_LINUX[which] : "";
        if (st.headless) {
          setHold(box, "");
          setTip(box, `${p}\n${FIXED_LINUX[which]}`);
        } else if (!st.local) {
          setHold(box, REMOTE());
        } else {
          setHold(box, "");
          setTip(box, `${p}\n点击更改文件夹（${REMOTE()}）`);
        }
        const hasCustom = !!rawValue();
        if (!st.local) {
          setIdle(resetBtn, false);
          setHold(resetBtn, REMOTE());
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
      if (st.headless && openBtn) { // 平台晚到：建过的拿掉
        openBtn.remove();
        openBtn = null;
      } else if (!st.headless && !openBtn) {
        openBtn = makeOpenBtn();
        box.insertBefore(openBtn, resetBtn); // 位置同原来：在「恢复默认」前面（没有它时放最后）
      }
      if (which === "base") setTip(lbSpan, st.headless ? DESC_BASE_LINUX : DESC.base);
      if (openBtn && !st.local) {
        setHold(openBtn, REMOTE());
      } else if (openBtn) {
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
  // 正在等系统确认、上一次没做成的结果三样定；结果下一次点之前一直在。要加的三处由宿主给，名字的悬停写出来，也拿来和记录比是不是同一组。
  // 记着的是三处里的一部分时（12-06）右边两颗：「加入…」（不分组，宿主在记着的上面补齐）、「撤销…」（撤掉记着的全部）
  function buildDefField() {
    let targets = [], targetsLoaded = false, act = "add", shown = null;
    const lbl = h("span", { text: "Windows 安全中心排除项" });
    const line = h("span", { class: "ss-ds" });
    const btn = h("button", { type: "button", class: "k-btn k-btn-sm ss-def-btn", "data-ss": "def" });
    const delBtn = h("button", { type: "button", class: "k-btn k-btn-sm ss-def-del", "data-ss": "def-del", hidden: true, text: "撤销…" });
    const box = h("div", { class: "ss-db" }, makeIcon("lock"), line, btn, delBtn);
    const field = h("div", { class: "ss-f ss-def" }, h("div", { class: "ss-lb" }, lbl), box);

    // v.btn / v.act：主键（只加了一部分时是「加入…」）；v.part：只加了一部分，多一颗「撤销…」；v.busy：正在等的动作（空串 = 没在等）
    function view() {
      const rec = defender.record(), pend = defender.pending(), res = defender.result();
      // 记着的和现在要加的是不是同一组：三处还没从宿主取回来时先算同一组，免得一打开闪一下「旧位置」
      const here = rec && (!targetsLoaded || (allIn(rec.paths, targets) && allIn(targets, rec.paths)));
      // 只加了一部分：记着的都在现在这三处里、又不是全部（记着的里有别处的，照旧是旧位置）
      const part = !!rec && !here && allIn(rec.paths, targets);
      const full = !!rec && !part;
      const v = { line: "未加入", warn: false, tip: "", btn: full ? "撤销…" : "加入…", act: full ? "remove" : "add", part, busy: "",
        btip: full ? DEF_DEL_TIP : part ? DEF_FILL_TIP : DEF_ADD_TIP };
      if (pend) {
        // 只加了一部分时两颗照旧在，点的那颗转圈；只有一颗时它写正在做的那件事
        const one = part ? {} : { btn: pend === "add" ? "加入…" : "撤销…", act: pend };
        return { ...v, ...one, line: "等待系统确认…", busy: pend, btip: "" };
      }
      if (here) v.line = defender.fmtAt(rec.at) ? `已加入 · ${defender.fmtAt(rec.at)}` : "已加入";
      else if (part) {
        const has = i => rec.paths.some(p => normPath(p) === normPath(targets[i]));
        v.line = `已加入 ${defPartName(targets, has)}`;
        v.tip = defPartTip(targets, has, defender.fmtAt(rec.at));
      } else if (rec) { v.line = "当前排除项为旧位置"; v.tip = `此前加入的是以下位置，撤销将移除它们：\n${rec.paths.join("\n")}`; }
      if (res) {
        const result = defender.resultView(res);
        if (part && res.action === "add" && res.kind === "cancelled") result.line = "未补齐：未通过管理员确认";
        // 补加或撤销失败不改变已有记录。保留已加入和未加入的路径，另附这次操作的详情。
        if (v.tip) result.tip = [v.tip, result.tip].filter(Boolean).join("\n\n");
        Object.assign(v, result);
      }
      return v;
    }
    // 一颗键的样子：正在进行中的那颗转圈；等系统确认时几颗都灰着、点了没反应（规范第九节），同草图不带悬停
    function paintBtn(b, label, spin, tip, busy) {
      const want = (spin ? "~" : "") + label;
      if (b.dataset.look !== want) { b.dataset.look = want; b.replaceChildren(...(spin ? [makeIcon("spinner", "k-spin")] : []), label); }
      if (busy) { setIdle(b, true); setTip(b, ""); } else { setIdle(b, false); setTip(b, tip); }
    }
    function paint() {
      const v = view();
      act = v.act;
      if (shown === null) line.textContent = v.line; // 状态那一句逐项换（第一次直接画）
      else if (shown !== v.line) swapEl(line, v.line);
      shown = v.line;
      line.classList.toggle("is-warn", v.warn);
      setTip(line, v.tip);
      if (v.tip) line.tabIndex = 0;
      else line.removeAttribute("tabindex");
      setTip(lbl, defTip(targets));
      paintBtn(btn, v.btn, v.busy === v.act, v.btip, !!v.busy);
      delBtn.hidden = !v.part;
      if (v.part) paintBtn(delBtn, "撤销…", v.busy === "remove", DEF_DEL_TIP, !!v.busy);
    }
    const run = a => {
      if (defender.pending()) return;
      ctx.run(async () => {
        try {
          await defender.start(a);
        } catch (e) {
          toastErr(a === "add" ? "加入排除项失败" : "撤销排除项失败", e);
        }
      });
    };
    btn.addEventListener("click", () => run(act));
    delBtn.addEventListener("click", () => run("remove"));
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
      // 三处取回来以后那一句直接画（一打开那一下还在淡进来，只加了一部分、旧位置的这时才认得出，不做逐项换）
      setTargets(t) { targets = t; targetsLoaded = true; shown = null; paint(); },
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
    st.headless = !!info.headless;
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
