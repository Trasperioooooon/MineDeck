// 全局设置 -> Java 运行时（MASTER 第 4.2、6、12 节；B5-10、B5-11、B5-35、B5-36）。
// 左右可拖双栏：左栏「MineDeck 下载的」（含残留、使用中的服务器胶囊、检查/重下/卸载、底部下载菜单）；
// 右栏「本机装的」（含重新扫描与底部手动添加路径）。

import { downloadableJava } from "../../core/java-versions.js";
import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h, zoomK } from "../../core/dom.js";
import { env, localOnly } from "../../core/env.js";
import { reduced } from "../../core/motion.js";
import * as router from "../../core/router.js";
import { spinWhile } from "../../kit/busy.js";
import { confirm } from "../../kit/confirm.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { skeletonRows } from "../../kit/states.js";
import { removeRow, swapBatch } from "../../kit/swap.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

const SPLIT_KEY = "amh_java_split";
const L_MIN = 332;
const R_MIN = 300;
const GAP = 8;
const STEP = 16;
const CAP_MIN = 76;


const REMOTE_MSG = () => localOnly("仅限本机操作；通过手机远程管理时需在主机上操作");
const TIP_P = "由 MineDeck 独立下载的 Java 运行时。新建服务器缺少合适版本时会自动下载，不影响系统已安装的 Java。\n"
  + "打开此页时会自动检查各项运行时能否正常启动；无法启动时可重新下载，检查通过后再替换原文件，服务器设置无需修改。\n"
  + "卸载仅删除对应运行时；若有服务器正在运行或配置使用该版本，则无法卸载。";
const TIP_S = "新建服务器时优先使用本机已安装的 Java；若无合适版本，则使用 MineDeck 已下载的运行时或自动下载。";
const TIP_INC = "上次下载或卸载未完成而残留的文件夹，无法用于开服，可点击右侧按钮清理。";
// Java 程序的名字同后端 java.exeName：只有 Windows 上是 java.exe，别的系统是 java（appInfo 还没取到时照 Windows）。
// 用到的提示都在渲染时现取：页面建起来时 appInfo 可能还没到。
const javaExe = () => (appInfo.value && appInfo.value.platform && appInfo.value.platform !== "windows" ? "java" : "java.exe");
const tipAdd = () => {
  if (javaExe() === "java.exe") return "粘贴 java.exe 或 JDK 文件夹的路径，如 C:\\Program Files\\Java\\jdk-21\\bin\\java.exe";
  const eg = env.isLinux ? "/usr/lib/jvm/java-21-openjdk-amd64/bin/java" : "/Library/Java/JavaVirtualMachines/jdk-21.jdk/Contents/Home/bin/java";
  return `粘贴 java 或 JDK 文件夹的路径，如 ${eg}`;
};
const addPh = () => `粘贴 ${javaExe()} 或 JDK 文件夹的路径`;

const BORING = /^(program files( \(x86\))?|programs|runtimes?|java|users|appdata|local|roaming)$/i;
const candCache = new Map();

function makeIcon(name, cls = "") {
  const wrap = h("span", { html: icon(name, cls) });
  return wrap.firstElementChild;
}

function normKey(p) {
  return String(p || "").trim().toLowerCase();
}

function joinRuntimesDir(base) {
  const b = String(base || "D:\\MineDeck");
  const sep = b.includes("/") && !b.includes("\\") ? "/" : "\\";
  return b.replace(/[\\/]+$/, "") + sep + "runtimes";
}

function sortUsers(list) {
  return [...(Array.isArray(list) ? list : [])].sort((a, b) => {
    if (!!b.running !== !!a.running) return b.running ? 1 : -1;
    return String(a.name || "").localeCompare(String(b.name || ""));
  });
}

function blockRemoveReason(major, usedBy) {
  if (!usedBy || !usedBy.length) return "";
  const running = usedBy.filter(u => u.running);
  if (running.length) {
    return `服务器正在使用 Java ${major} 运行（${running.map(u => u.name).join("、")}），请先停止服务器再卸载`;
  }
  return `服务器正配置使用 Java ${major}（${usedBy.map(u => u.name).join("、")}），请先在「设置 → 启动与内存」中更换后再卸载`;
}

function blockRedlReason(major, usedBy, broke) {
  if (broke || !usedBy || !usedBy.length) return "";
  const running = usedBy.filter(u => u.running);
  if (!running.length) return "";
  return `服务器正在使用 Java ${major} 运行（${running.map(u => u.name).join("、")}），请先停止服务器再重新下载`;
}

function badTip(isPortable, reason) {
  const why = reason || "运行 java -version 失败";
  return isPortable
    ? `检查未通过：${why}\n可点击右侧按钮重新下载，使用该版本的服务器设置无需修改`
    : `检查未通过：${why}\n新建服务器时不会使用此 Java，将改用 MineDeck 下载的运行时`;
}

function svTip(u, major) {
  return `「${u.name}」${u.running ? "（运行中）" : ""}正在使用 Java ${major}，点击前往「设置 → 启动与内存」更换`;
}

function foldTip(us, major) {
  return `正在使用 Java ${major} 的服务器：\n`
    + us.map(u => u.name + (u.running ? "（运行中）" : "")).join("\n")
    + "\n点击选择服务器，前往「设置 → 启动与内存」更换";
}

function instSettingsPath(name) {
  return "/inst/" + encodeURIComponent(name) + "/settings/jvm";
}

function lt3(x, y) {
  return x[0] !== y[0] ? x[0] < y[0] : x[1] !== y[1] ? x[1] < y[1] : x[2] < y[2];
}

// 路径中间省略候选档位：整条 -> 逐级省略上级目录（优先省略常见前缀目录）-> 只保留盘符与末尾文件/目录名
function pathCands(p) {
  const raw = String(p || "");
  if (candCache.has(raw)) return candCache.get(raw);
  const sep = raw.includes("/") && !raw.includes("\\") ? "/" : "\\";
  const s = raw.split(sep);
  const n = s.length;
  const out = [raw];
  const exe = n >= 4 && /^javaw?(\.exe)?$/i.test(s[n - 1]) && /^bin$/i.test(s[n - 2]);
  const a = 1;
  const b = n - (exe ? 3 : 1) - 1;
  const c = (a + b) / 2;
  const cut = (lo, hi) => [...s.slice(0, lo), "…", ...s.slice(hi + 1)].join(sep);
  for (let k = 1; k <= b - a + 1; k++) {
    let best = null;
    for (let lo = a; lo + k - 1 <= b; lo++) {
      const hi = lo + k - 1;
      const key = [s.slice(lo, hi + 1).filter(x => !BORING.test(x)).length, Math.abs((lo + hi) / 2 - c), -lo];
      if (!best || lt3(key, best.key)) best = { key, lo, hi };
    }
    if (best) out.push(cut(best.lo, best.hi));
  }
  const need = out.length - 1;
  if (n >= 3) out.push(cut(1, n - 2));
  const res = { list: [...new Set(out)], need };
  candCache.set(raw, res);
  return res;
}

function shortAddErr(err) {
  const msg = String((err && err.message) || err || "");
  // 没选到 Java 程序本身：Windows 上后端的话里带 java.exe；别的系统上是「请选择 java（或 Java 的安装文件夹）」（java.AddManual）。
  // 不能放宽成认「java」：每句报错里都有 Java
  if (javaExe() === "java.exe" ? /java\.exe/i.test(msg) : /请选择 java（/.test(msg)) return `未找到 ${javaExe()}`;
  if (/运行|启动|损坏|无效/.test(msg)) return "无法运行此 Java";
  if (/空|填写/.test(msg)) return "请先输入路径";
  return msg.length <= 16 ? msg : "无法添加此路径";
}

function loadSplit() {
  try {
    const raw = localStorage.getItem(SPLIT_KEY);
    if (raw !== null) {
      const n = Number(raw);
      if (n > 0 && n < 1) return n;
    }
  } catch { /* 隐私模式等 */ }
  return 0.5;
}

function saveSplit(r) {
  const val = +r.toFixed(4);
  try {
    if (val === 0.5) localStorage.removeItem(SPLIT_KEY);
    else localStorage.setItem(SPLIT_KEY, String(val));
  } catch { /* 忽略存储异常 */ }
  return val;
}

export function mount(ctx) {
  let alive = true;
  const st = {
    local: appInfo.value ? appInfo.value.local !== false : true,
    canManage: appInfo.value ? (appInfo.value.canManage ?? appInfo.value.local) !== false : true,
    base: (appInfo.value && appInfo.value.base) || "D:\\MineDeck",
    loaded: false,
    portable: [],   // [{ major, path, check?, usedBy? }]
    incomplete: [], // [major]
    scanned: [],    // [{ major, version, path, check?, usedBy? }]
    checks: new Map(),      // lower(path) -> { ok, reason? }
    checkingAll: false,
    checkingPaths: new Set(),
    scanning: false,
    jobs: new Map(),        // major -> { kind: "dl" | "redl", stage: "dl" | "check", pct: number, label: string }
    split: loadSplit(),
  };

  // ---- 左栏：MineDeck 下载的 ----
  const checkBtn = h("button", {
    type: "button",
    class: "sj-corner",
    "data-sj-act": "check",
    "aria-label": "重新检查全部 Java",
    "data-tip": "重新检查",
    html: icon("refresh"),
  });
  const leftList = h("div", { class: "sj-list" });
  const leftNone = h("div", { class: "sj-none", text: "暂无 MineDeck 下载的 Java", hidden: true });
  const leftLw = h("div", { class: "sj-lw", "data-sj-lw": "p" }, leftList, leftNone);
  const dlBtn = h("button", {
    type: "button",
    class: "sj-dlb",
    "data-sj-act": "dl",
    "aria-haspopup": "menu",
    "aria-expanded": "false",
  }, makeIcon("download"), h("span", { text: "下载 Java" }), makeIcon("chevronUp", "sj-chev"));
  const leftCol = h("section", { class: "sj-col", "aria-label": "MineDeck 下载的 Java" },
    h("div", { class: "sj-hd" }, h("span", { class: "sj-t", "data-tip": TIP_P, text: "MineDeck 下载的" })),
    checkBtn,
    leftLw,
    dlBtn,
  );

  // ---- 分隔手柄 ----
  const splitEl = h("div", {
    class: "sj-split",
    role: "separator",
    "aria-orientation": "vertical",
    tabindex: "0",
    "aria-label": "调整两栏宽度",
  });

  // ---- 右栏：本机装的 ----
  const scanBtn = h("button", {
    type: "button",
    class: "sj-corner",
    "data-sj-act": "scan",
    "aria-label": "重新扫描本机 Java",
    "data-tip": "重新扫描本机 Java",
    html: icon("refresh"),
  });
  const rightList = h("div", { class: "sj-list" });
  const rightNone = h("div", { class: "sj-none", text: "未检测到", hidden: true });
  const rightLw = h("div", { class: "sj-lw", "data-sj-lw": "s" }, rightList, rightNone);
  const addInput = h("input", {
    type: "text",
    placeholder: addPh(),
    spellcheck: "false",
    autocomplete: "off",
    "aria-label": "手动添加 Java 路径",
  });
  const addMsg = h("span", { class: "sj-msg" });
  const addBtn = h("button", {
    type: "button",
    class: "k-btn-ico sj-plus",
    "data-sj-act": "add",
    "aria-label": "添加 Java",
    "data-tip": "添加",
    html: icon("plus"),
  });
  const addBox = h("label", { class: "sj-add", "data-tip": tipAdd() }, addInput, addMsg, addBtn);
  const rightCol = h("section", { class: "sj-col", "aria-label": "本机装的 Java" },
    h("div", { class: "sj-hd" }, h("span", { class: "sj-t", "data-tip": TIP_S, text: "本机装的" })),
    scanBtn,
    rightLw,
    addBox,
  );

  const root = h("div", { class: "sj" }, leftCol, splitEl, rightCol);
  root.style.setProperty("--sj-r", String(st.split));
  ctx.el.replaceChildren(root);

  const leftScroll = attachVScroll(leftList, { fade: true });
  const rightScroll = attachVScroll(rightList, { fade: true });

  // ---- 分栏拖拽与键盘调整 ----
  function setSplit(r, persist = false) {
    const W = root.clientWidth - GAP;
    if (W <= 0) {
      root.style.setProperty("--sj-r", String(r));
      st.split = persist ? saveSplit(r) : r;
      return st.split;
    }
    const lo = Math.min(0.5, L_MIN / W);
    const hi = Math.max(0.5, 1 - R_MIN / W);
    const clamped = Math.min(hi, Math.max(lo, r));
    root.style.setProperty("--sj-r", String(clamped));
    splitEl.setAttribute("aria-valuenow", String(Math.round(clamped * 100)));
    splitEl.setAttribute("aria-valuemin", String(Math.round(lo * 100)));
    splitEl.setAttribute("aria-valuemax", String(Math.round(hi * 100)));
    st.split = persist ? saveSplit(clamped) : clamped;
    return st.split;
  }

  function leftWidthPx() {
    return leftCol.getBoundingClientRect().width / zoomK();
  }

  let dragCleanup = null;
  splitEl.addEventListener("pointerdown", e => {
    if (e.button !== 0) return;
    e.preventDefault();
    try { splitEl.setPointerCapture(e.pointerId); } catch { /* 忽略合成指针 */ }
    const k = zoomK();
    const W = root.clientWidth - GAP;
    const l0 = leftWidthPx();
    const x0 = e.clientX;
    let cur = st.split;
    splitEl.classList.add("is-drag");
    document.documentElement.classList.add("sj-dragging");
    const onMove = ev => {
      if (W <= 0) return;
      cur = setSplit(Math.round(l0 + (ev.clientX - x0) / k) / W, false);
    };
    const finish = () => {
      splitEl.classList.remove("is-drag");
      document.documentElement.classList.remove("sj-dragging");
      removeEventListener("pointermove", onMove);
      removeEventListener("pointerup", finish);
      removeEventListener("pointercancel", finish);
      dragCleanup = null;
      saveSplit(cur);
    };
    dragCleanup = finish;
    addEventListener("pointermove", onMove);
    addEventListener("pointerup", finish);
    addEventListener("pointercancel", finish);
  });

  splitEl.addEventListener("dblclick", () => setSplit(0.5, true));
  splitEl.addEventListener("keydown", e => {
    const W = root.clientWidth - GAP;
    if (W <= 0) return;
    const cur = leftWidthPx();
    const d = e.shiftKey ? STEP * 4 : STEP;
    const map = { ArrowLeft: cur - d, ArrowRight: cur + d, Home: 0, End: W };
    if (!(e.key in map)) return;
    e.preventDefault();
    setSplit(Math.round(map[e.key]) / W, true);
  });

  // ---- 路径中间省略与胶囊折行计算 ----
  function measureRow(row) {
    const main = row.querySelector(".sj-main");
    const use = row.querySelector(".sj-use");
    const pathEl = row.querySelector(".sj-path");
    const l1 = row.querySelector(".sj-l1");
    if (!main || !l1) return null;
    if (use) {
      use.classList.remove("is-fold");
      use.style.width = "0px";
    }
    const rowRect = row.getBoundingClientRect();
    const mainRect = main.getBoundingClientRect();
    const m = { fixed: rowRect.width - mainRect.width };
    const gap = parseFloat(getComputedStyle(l1).columnGap) || 0;
    m.l1 = [...l1.children].reduce((w, x) => w + x.getBoundingClientRect().width + gap, -gap);
    if (m.l1 < 0) m.l1 = 0;
    if (use) {
      use.style.width = "max-content";
      m.full = use.getBoundingClientRect().width;
      m.fold = m.full;
      if (use.querySelector(".sj-fold")) {
        use.classList.add("is-fold");
        m.fold = use.getBoundingClientRect().width;
        use.classList.remove("is-fold");
      }
    }
    if (pathEl && pathEl.dataset.p) {
      const pc = pathCands(pathEl.dataset.p);
      const probe = pathEl.cloneNode(false);
      probe.removeAttribute("data-tip");
      probe.style.cssText = "position:absolute;visibility:hidden;width:auto;overflow:visible;";
      main.appendChild(probe);
      m.cands = pc.list.map(s => {
        probe.textContent = s;
        const w = probe.getBoundingClientRect().width;
        return { s, w, e: Math.max(w, m.l1) };
      });
      probe.remove();
      m.need = m.cands[Math.min(pc.need, m.cands.length - 1)].e;
    } else {
      m.cands = [{ s: null, w: 0, e: m.l1 }];
      m.need = m.l1;
    }
    row._sjM = m;
    return m;
  }

  function fitRow(row, rw) {
    const m = row._sjM || measureRow(row);
    if (!m) return;
    const use = row.querySelector(".sj-use");
    const pathEl = row.querySelector(".sj-path");
    const avail = (rw ?? row.getBoundingClientRect().width) - m.fixed;
    const last = m.cands[m.cands.length - 1];
    let useW = 0;
    if (use) {
      let fold = false;
      if (m.full + m.need <= avail) {
        useW = m.full;
      } else {
        fold = m.fold < m.full;
        const hit = m.cands.find(x => x.e <= avail - Math.min(m.fold, CAP_MIN)) || last;
        useW = Math.max(0, Math.min(m.fold, avail - hit.e));
      }
      useW = Math.ceil(useW);
      use.classList.toggle("is-fold", fold);
      use.style.width = useW + "px";
    }
    if (pathEl && m.cands[0].s !== null) {
      const room = avail - useW - 1;
      let i = m.cands.findIndex(x => x.w <= room);
      if (i < 0) i = m.cands.length - 1;
      if (pathEl.textContent !== m.cands[i].s) {
        pathEl.textContent = m.cands[i].s;
        while (i < m.cands.length - 1 && pathEl.scrollWidth > pathEl.clientWidth) {
          pathEl.textContent = m.cands[++i].s;
        }
      }
    }
  }

  function fitRows(scope, fresh = false) {
    if (!scope || !scope.isConnected) return;
    const rows = scope.classList && scope.classList.contains("sj-row")
      ? [scope]
      : [...scope.querySelectorAll(".sj-row")];
    if (fresh) {
      for (const r of rows) delete r._sjM;
    }
    for (const r of rows) {
      if (!r._sjM) measureRow(r);
    }
    const ws = rows.map(r => r.getBoundingClientRect().width);
    rows.forEach((r, i) => fitRow(r, ws[i]));
    for (const v of scope.querySelectorAll(".sj-ver")) {
      setTip(v, v.scrollWidth > v.clientWidth + 1 ? v.textContent : "");
    }
  }

  // ---- 辅助：构建「谁在用」胶囊 ----
  function buildUsersBlock(usedBy, major) {
    const us = sortUsers(usedBy);
    if (!us.length) return null;
    const wrap = h("div", { class: "sj-use" });
    for (const u of us) {
      const href = "#" + instSettingsPath(u.name);
      const a = h("a", {
        class: "sj-sv",
        href,
        "data-href": href,
        "data-tip": svTip(u, major),
        onclick: e => {
          if (e.button || e.ctrlKey || e.metaKey || e.shiftKey) return;
          e.preventDefault();
          router.go(instSettingsPath(u.name));
        },
      }, u.running ? h("i") : null, h("span", { text: u.name }));
      wrap.append(a);
    }
    if (us.length > 1) {
      const foldBtn = h("button", {
        type: "button",
        class: "sj-sv sj-fold",
        "data-sj-act": "users",
        "data-major": String(major),
        "aria-haspopup": "menu",
        "aria-expanded": "false",
        "data-tip": foldTip(us, major),
        onclick: e => {
          e.stopPropagation();
          openMenu(foldBtn, us.map(u => ({
            label: u.name,
            sub: u.running ? "运行中" : "",
            tip: svTip(u, major),
            onSelect: () => router.go(instSettingsPath(u.name)),
          })), { align: "right", minWidth: 180 });
        },
      }, us[0].running ? h("i") : null, h("span", { text: us[0].name }), h("b", { text: `+${us.length - 1}` }));
      wrap.append(foldBtn);
    }
    return wrap;
  }

  function progText(job) {
    if (job.stage === "wait") return "等待下载…";
    if (job.stage === "check") return "正在检查…";
    if (job.kind === "redl") {
      return job.pct > 0 ? `正在重新下载… ${job.pct}%` : (job.label || "正在重新下载…");
    }
    return job.pct > 0 ? `正在下载… ${job.pct}%` : (job.label || "正在下载…");
  }

  function buildPortableRow(item) {
    const m = item.major;
    const pKey = normKey(item.path);
    const job = st.jobs.get(m) || null;
    const check = st.checks.get(pKey) || item.check || null;
    const checking = job ? job.stage === "check" : (st.checkingAll || st.checkingPaths.has(pKey));
    const broke = !job && !checking && check && check.ok === false;
    const us = sortUsers(item.usedBy);

    const statusNode = checking
      ? makeIcon("spinner", "k-spin sj-chk")
      : (broke ? h("span", { class: "sj-tg is-bad", "data-tip": badTip(true, check.reason), text: "无法启动" }) : null);

    const subNode = job
      ? h("span", { class: "sj-prog", text: progText(job) })
      : h("span", { class: "sj-path", "data-p": item.path, "data-tip": item.path, text: item.path });

    const rdBtn = h("button", {
      type: "button",
      class: "k-btn-ico sj-rd" + (broke ? " is-hot" : "") + (job ? " is-busy" : ""),
      "data-sj-act": "redl",
      "data-major": String(m),
      "aria-label": `重新下载 MineDeck 下载的 Java ${m}`,
      html: icon(job && job.stage === "dl" ? "spinner" : "download", job && job.stage === "dl" ? "k-spin" : ""),
    });
    if (!st.canManage) {
      setHold(rdBtn, REMOTE_MSG());
    } else if (job) {
      setIdle(rdBtn, true, job.stage === "wait" ? "正在等待下载…" : job.stage === "check" ? "正在检查…" : "正在下载…");
    } else {
      const rdWhy = blockRedlReason(m, us, broke);
      if (rdWhy) setHold(rdBtn, rdWhy);
      else setTip(rdBtn, `重新下载 Java ${m}`);
    }
    rdBtn.addEventListener("click", () => startJavaTask(m, "redl"));

    const rmBtn = h("button", {
      type: "button",
      class: "k-btn-ico sj-rm",
      "data-sj-act": "rm",
      "data-major": String(m),
      "aria-label": `卸载 MineDeck 下载的 Java ${m}`,
      html: icon("trash"),
    });
    if (!st.canManage) {
      setHold(rmBtn, REMOTE_MSG());
    } else if (job) {
      setIdle(rmBtn, true, job.stage === "wait" ? "正在等待下载，完成后才能卸载" : "正在下载，完成后才能卸载");
    } else {
      const rmWhy = blockRemoveReason(m, us);
      if (rmWhy) setHold(rmBtn, rmWhy);
      else setTip(rmBtn, "卸载");
    }
    rmBtn.addEventListener("click", () => askRemove(m, false));

    return h("div", { class: "sj-row", "data-sj-k": `p${m}`, "data-major": String(m) },
      h("div", { class: "sj-main" },
        h("div", { class: "sj-l1" }, h("span", { class: "sj-nm", text: `Java ${m}` }), statusNode),
        subNode,
      ),
      buildUsersBlock(us, m),
      rdBtn,
      rmBtn,
    );
  }

  function buildIncompleteRow(m) {
    const dir = joinRuntimesDir(st.base) + (st.base.includes("/") && !st.base.includes("\\") ? "/" : "\\") + `java-${m}`;
    const cleanBtn = h("button", {
      type: "button",
      class: "k-btn-ico sj-rm",
      "data-sj-act": "clean",
      "data-major": String(m),
      "aria-label": `清理 MineDeck 下载的 Java ${m} 的残留文件夹`,
      html: icon("trash"),
    });
    if (!st.canManage) setHold(cleanBtn, REMOTE_MSG());
    else setTip(cleanBtn, "清理");
    cleanBtn.addEventListener("click", () => askRemove(m, true));

    return h("div", { class: "sj-row is-inc", "data-sj-k": `i${m}`, "data-major": String(m) },
      h("div", { class: "sj-main" },
        h("div", { class: "sj-l1" },
          h("span", { class: "sj-nm", text: `Java ${m}` }),
          h("span", { class: "sj-tg is-warn", "data-tip": TIP_INC, text: "残留" }),
        ),
        h("span", { class: "sj-path", "data-p": dir, "data-tip": dir, text: dir }),
      ),
      cleanBtn,
    );
  }

  function buildScannedRow(item) {
    const pKey = normKey(item.path);
    const check = st.checks.get(pKey) || item.check || null;
    const checking = st.checkingAll || st.checkingPaths.has(pKey);
    const broke = !checking && check && check.ok === false;
    const statusNode = checking
      ? makeIcon("spinner", "k-spin sj-chk")
      : (broke ? h("span", { class: "sj-tg is-bad", "data-tip": badTip(false, check.reason), text: "无法启动" }) : null);

    return h("div", { class: "sj-row", "data-sj-k": `s${pKey}` },
      h("div", { class: "sj-main" },
        h("div", { class: "sj-l1" },
          h("span", { class: "sj-nm", text: `Java ${item.major}` }),
          item.version ? h("span", { class: "sj-ver", text: item.version }) : null,
          statusNode,
        ),
        h("span", { class: "sj-path", "data-p": item.path, "data-tip": item.path, text: item.path }),
      ),
      buildUsersBlock(item.usedBy, item.major),
    );
  }

  // 左栏合并便携与残留，按大版本号降序排列；正在下载的新版本也插进对应位置
  function leftItems() {
    const map = new Map();
    for (const j of st.portable) map.set(j.major, { type: "p", item: j });
    for (const m of st.incomplete) {
      if (!map.has(m)) map.set(m, { type: "i", major: m });
    }
    for (const m of st.jobs.keys()) {
      if (!map.has(m) || map.get(m).type === "i") {
        const sep = st.base.includes("/") && !st.base.includes("\\") ? "/" : "\\";
        const path = `${joinRuntimesDir(st.base)}${sep}java-${m}${sep}bin${sep}${javaExe()}`;
        map.set(m, { type: "p", item: { major: m, path, usedBy: [] } });
      }
    }
    return [...map.entries()].sort((a, b) => b[0] - a[0]).map(e => e[1]);
  }

  function paintLeft() {
    const items = leftItems();
    leftList.replaceChildren(...items.map(x => (x.type === "p" ? buildPortableRow(x.item) : buildIncompleteRow(x.major))));
    leftNone.hidden = !st.loaded || items.length > 0;
    leftScroll.paint();
    fitRows(leftCol, true);
  }

  function paintRight(animate = false) {
    const render = () => {
      const sorted = [...st.scanned].sort((a, b) => (b.major - a.major) || String(a.path).localeCompare(String(b.path)));
      rightList.replaceChildren(...sorted.map(buildScannedRow));
      rightNone.hidden = !st.loaded || sorted.length > 0;
      rightScroll.paint();
      fitRows(rightCol, true);
    };
    if (animate) swapBatch(rightList, render, { dir: 0, scrollContainer: rightList, resetScroll: false });
    else render();
  }

  function paintChrome() {
    if (!st.canManage) {
      setIdle(checkBtn, false);
      setHold(checkBtn, REMOTE_MSG());
    } else if (st.checkingAll) {
      setHold(checkBtn, "");
      setIdle(checkBtn, true, "检查中…");
    } else {
      setHold(checkBtn, "");
      setIdle(checkBtn, false);
      setTip(checkBtn, "重新检查");
    }

    if (st.scanning) {
      setIdle(scanBtn, true, "扫描中…（约数秒）");
    } else {
      setIdle(scanBtn, false);
      setTip(scanBtn, "重新扫描本机 Java");
    }

    if (!st.canManage) {
      setHold(dlBtn, REMOTE_MSG());
    } else {
      setHold(dlBtn, "");
    }

    if (!st.local) {
      setHold(addBtn, REMOTE_MSG());
      addInput.disabled = true;
      setTip(addBox, REMOTE_MSG());
    } else {
      setHold(addBtn, "");
      setTip(addBtn, "添加");
      addInput.disabled = false;
      setTip(addBox, tipAdd());
    }
    if (addInput.placeholder !== addPh()) addInput.placeholder = addPh();
  }

  function flashRow(key) {
    const row = [...root.querySelectorAll(".sj-row")].find(el => el.dataset.sjK === key);
    if (!row) return;
    row.scrollIntoView({ block: "nearest", behavior: reduced() ? "instant" : "smooth" });
    row.classList.remove("is-flash");
    void row.offsetWidth;
    row.classList.add("is-flash");
  }

  // ---- 数据加载与自动检查（B5-35） ----
  function ingestJavas(data) {
    if (!data || typeof data !== "object") return;
    st.loaded = true;
    st.portable = Array.isArray(data.portable) ? data.portable : [];
    st.incomplete = Array.isArray(data.incomplete) ? data.incomplete : [];
    st.scanned = Array.isArray(data.scanned) ? data.scanned : [];
    for (const j of [...st.portable, ...st.scanned]) {
      if (j && j.path && j.check) st.checks.set(normKey(j.path), j.check);
    }
  }

  async function loadJavas({ animateRight = false } = {}) {
    try {
      const data = await ctx.api.get("/api/javas");
      ingestJavas(data);
      paintLeft();
      paintRight(animateRight);
      return true;
    } catch (e) {
      if (isLeft(e)) return false;
      if (!st.loaded) { paintLeft(); paintRight(); } // 收掉骨架
      toastErr("读取 Java 列表失败", e);
      return false;
    }
  }

  async function checkOnePath(path) {
    if (!st.canManage || !path) return;
    const key = normKey(path);
    st.checkingPaths.add(key);
    try {
      const res = await ctx.api.post("/api/javas/check", { path });
      st.checks.set(key, res && res.ok === false ? { ok: false, reason: res.reason || "运行 java -version 失败" } : { ok: true });
    } catch (e) {
      if (isLeft(e)) return;
      // 忽略单条检查异常，保留原状
    } finally {
      st.checkingPaths.delete(key);
    }
  }

  // asked：点了「重新检查」的；进页面、扫描完自己查的那次不用让图标转满
  async function checkAll(asked = false) {
    if (!st.canManage || st.checkingAll) return;
    const paths = [...st.portable, ...st.scanned].map(j => j.path).filter(Boolean);
    if (!paths.length) return;
    await spinWhile(checkBtn, async () => {
      st.checkingAll = true;
      paintChrome();
      paintLeft();
      paintRight();
      try {
        await Promise.all(paths.map(p => checkOnePath(p)));
      } finally {
        st.checkingAll = false;
        if (alive) {
          paintChrome();
          paintLeft();
          paintRight();
        }
      }
    }, asked);
  }

  // ---- 卸载 / 清理（POST /api/javas/remove） ----
  async function askRemove(major, isIncomplete) {
    if (!st.canManage) return;
    const ans = await confirm({
      icon: "trash",
      danger: true,
      title: isIncomplete ? `清理 MineDeck 下载的 Java ${major} 的残留？` : `卸载 MineDeck 下载的 Java ${major}？`,
      body: isIncomplete
        ? `将删除未完整安装或卸载残留的 Java ${major} 文件夹，不影响系统已安装的 Java。`
        : `仅删除 MineDeck 下载的 Java ${major}，不影响系统已安装的 Java。`,
      okText: isIncomplete ? "清理" : `卸载 Java ${major}`,
    });
    if (ans !== "ok" || !alive) return;
    try {
      await ctx.api.post("/api/javas/remove", { major, confirm: true });
      const key = (isIncomplete ? "i" : "p") + major;
      const row = [...leftList.querySelectorAll(".sj-row")].find(el => el.dataset.sjK === key);
      if (row) await removeRow(row, { gap: 2 });
      if (!alive) return;
      await loadJavas();
    } catch (e) {
      if (!isLeft(e)) toastErr(isIncomplete ? `清理 Java ${major} 残留失败` : `卸载 Java ${major} 失败`, e);
    }
  }

  // ---- 下载 / 重新下载（B5-11、B5-36） ----
  async function pollJavaTask(major, taskId, kind) {
    while (alive) {
      let t;
      try {
        t = await ctx.api.get("/api/tasks/" + encodeURIComponent(taskId));
      } catch (e) {
        if (isLeft(e)) return;
        st.jobs.delete(major);
        paintLeft();
        toastErr("读取下载任务进度失败", e);
        return;
      }
      if (!alive) return;
      if (t && t.ended) {
        st.jobs.delete(major);
        if (t.error) {
          toastErr(kind === "redl" ? `重新下载 Java ${major} 失败` : `下载 Java ${major} 失败`, { message: t.error, hint: t.errHint });
          await loadJavas();
          return;
        }
        await loadJavas();
        if (alive) {
          const item = st.portable.find(j => j.major === major);
          if (item && st.canManage) {
            await checkOnePath(item.path);
            if (alive) paintLeft();
          }
          if (alive) flashRow("p" + major);
        }
        return;
      }
      const steps = Array.isArray(t && t.steps) ? t.steps : [];
      const checking = steps.some(s => s && s.status === "running" && /检查/.test(String(s.name || "")));
      const pct = t && t.total > 0 ? Math.min(99, Math.round((t.done || 0) * 100 / t.total)) : 0;
      const lbl = String((t && t.label) || "").trim();
      const waiting = !checking && pct === 0 && (Number(t && t.done) || 0) === 0 && (Number(t && t.total) || 0) === 0 && !lbl;
      const job = st.jobs.get(major);
      if (job) {
        const nextStage = checking ? "check" : waiting ? "wait" : "dl";
        const stageChanged = job.stage !== nextStage;
        job.stage = nextStage;
        job.pct = pct;
        job.label = lbl;
        const row = [...leftList.querySelectorAll(".sj-row")].find(el => el.dataset.sjK === `p${major}`);
        const progEl = row && row.querySelector(".sj-prog");
        if (progEl && !checking && !stageChanged) progEl.textContent = progText(job);
        else paintLeft();
      }
      try {
        await ctx.wait(new Promise(r => setTimeout(r, 250)));
      } catch (e) {
        if (isLeft(e)) return;
      }
    }
  }

  async function startJavaTask(major, kind) {
    if (!st.canManage || st.jobs.has(major)) return;
    const hasActive = st.jobs.size > 0;
    st.jobs.set(major, { kind, stage: hasActive ? "wait" : "wait", pct: 0, label: "" });
    paintLeft();
    try {
      const endpoint = kind === "redl" ? "/api/javas/redownload" : "/api/javas/download";
      const res = await ctx.api.post(endpoint, { major });
      if (!alive) return;
      const tid = res && res.taskId;
      if (tid) {
        await pollJavaTask(major, tid, kind);
      } else {
        st.jobs.delete(major);
        await loadJavas();
        if (alive) flashRow("p" + major);
      }
    } catch (e) {
      st.jobs.delete(major);
      if (!isLeft(e)) {
        toastErr(kind === "redl" ? `重新下载 Java ${major} 失败` : `下载 Java ${major} 失败`, e);
        paintLeft();
      }
    }
  }

  // ---- 下载菜单 ----
  dlBtn.addEventListener("click", () => {
    if (!st.canManage) return;
    const items = downloadableJava().reverse().map(m => {
      const job = st.jobs.get(m);
      const has = st.portable.some(j => j.major === m);
      const inc = !has && st.incomplete.includes(m);
      const disabled = !!job || has;
      return {
        label: `Java ${m}`,
        sub: job ? (job.stage === "wait" ? "等待下载" : job.stage === "check" ? "正在检查" : "正在下载") : has ? "已下载" : inc ? "残留" : "",
        icon: disabled ? "" : "download",
        disabled,
        reason: job ? (job.stage === "wait" ? `Java ${m} 正在等待下载` : `Java ${m} 正在下载中`) : has ? `Java ${m} 已下载` : "",
        tip: inc ? "下载后替换残留的文件夹" : "",
        onSelect: () => startJavaTask(m, "dl"),
      };
    });
    openMenu(dlBtn, items, { align: "left", minWidth: "anchor" });
  });

  // ---- 重新检查 / 重新扫描 ----
  checkBtn.addEventListener("click", () => {
    if (!st.canManage || st.checkingAll) return;
    ctx.run(() => checkAll(true));
  });

  scanBtn.addEventListener("click", () => {
    ctx.run(() => spinWhile(scanBtn, async () => {
      st.scanning = true;
      paintChrome();
      try {
        await ctx.api.post("/api/javas/scan", {});
        if (!alive) return;
        await loadJavas({ animateRight: true });
        if (alive && st.canManage) await checkAll();
      } catch (e) {
        if (!isLeft(e)) toastErr("扫描本机 Java 失败", e);
      } finally {
        st.scanning = false;
        if (alive) paintChrome();
      }
    }));
  });

  // ---- 手动添加本机 Java ----
  function showAddError(shortText, fullText) {
    addBox.classList.add("is-bad");
    addMsg.textContent = shortText;
    setTip(addMsg, fullText || shortText);
    shake(addBox);
    addInput.focus();
  }

  let adding = false;
  async function submitAdd() {
    if (!st.local || adding) return;
    const raw = addInput.value.trim();
    if (!raw) {
      addInput.focus();
      return;
    }
    adding = true;
    try {
      const res = await ctx.api.post("/api/javas/add", { path: raw });
      if (!alive) return;
      addInput.value = "";
      addBox.classList.remove("is-has", "is-bad");
      addMsg.textContent = "";
      const key = "s" + normKey((res && res.path) || raw);
      const existed = st.scanned.some(j => normKey(j.path) === normKey((res && res.path) || raw));
      await loadJavas();
      if (!alive) return;
      if (res && res.path && !existed) {
        await checkOnePath(res.path);
        if (alive) paintRight();
      }
      if (alive) flashRow(key);
    } catch (e) {
      if (!isLeft(e)) showAddError(shortAddErr(e), (e && e.message) || "无法添加该路径");
    } finally {
      adding = false;
    }
  }

  addInput.addEventListener("input", () => {
    addBox.classList.remove("is-bad");
    addMsg.textContent = "";
    addBox.classList.toggle("is-has", !!addInput.value.trim());
  });
  addInput.addEventListener("keydown", e => {
    if (e.key === "Enter") {
      e.preventDefault();
      ctx.run(() => submitAdd());
    }
  });
  addBtn.addEventListener("click", e => {
    e.preventDefault();
    ctx.run(() => submitAdd());
  });

  // ---- 监听窗口、栏宽与字体变化 ----
  let ro = null;
  if (typeof ResizeObserver === "function") {
    ro = new ResizeObserver(entries => {
      for (const entry of entries) {
        if (!entry.target.isConnected) continue;
        if (entry.target === root) setSplit(st.split, false);
        else fitRows(entry.target, false);
      }
    });
    ro.observe(root);
    ro.observe(leftCol);
    ro.observe(rightCol);
  }

  const onFontsDone = () => {
    if (root.isConnected) fitRows(root, true);
  };
  if (document.fonts) {
    document.fonts.ready.then(onFontsDone);
    document.fonts.addEventListener("loadingdone", onFontsDone);
  }

  // ---- 同步 appInfo（local / base） ----
  const syncInfo = info => {
    if (!info || typeof info !== "object") return;
    const prevLocal = st.local;
    const prevManage = st.canManage;
    st.local = info.local !== false;
    st.canManage = Boolean(info.canManage ?? st.local);
    st.base = info.base || "D:\\MineDeck";
    paintChrome();
    if ((prevLocal !== st.local || prevManage !== st.canManage) && st.loaded) {
      paintLeft();
      paintRight();
    }
  };
  ctx.sub(appInfo, syncInfo);
  paintChrome();
  for (const el of [leftList, rightList]) el.replaceChildren(skeletonRows({ count: 3 }));

  async function resumeRunningJavaTasks() {
    let list;
    try {
      list = await ctx.api.get("/api/tasks");
    } catch {
      return;
    }
    if (!alive || !Array.isArray(list)) return;
    let added = false;
    for (const t of list) {
      if (!t || t.ended || t.kind !== "java") continue;
      const m = /(?:重新)?下载\s*Java\s*(\d+)/i.exec(String(t.title || ""));
      if (!m) continue;
      const major = Number(m[1]);
      if (!Number.isInteger(major) || major < 8 || st.jobs.has(major)) continue;
      const kind = /重新/.test(String(t.title || "")) ? "redl" : "dl";
      const checking = /检查/.test(String(t.step || ""));
      const lbl = String(t.label || "").trim();
      const stage = checking ? "check" : (lbl ? "dl" : "wait");
      st.jobs.set(major, { kind, stage, pct: 0, label: lbl });
      added = true;
      ctx.run(() => pollJavaTask(major, t.id, kind));
    }
    if (added && alive) paintLeft();
  }

  // ---- 首次载入并自动检查 ----
  ctx.run(async () => {
    const info = await appInfo.load().catch(() => null);
    if (info && alive) syncInfo(info);
    const ok = await loadJavas();
    if (ok && alive) {
      setSplit(st.split, false);
      await resumeRunningJavaTasks();
      if (alive && st.canManage) await checkAll();
    }
  });

  return {
    unmount() {
      alive = false;
      closeMenu({ instant: true });
      if (dragCleanup) dragCleanup();
      if (ro) ro.disconnect();
      if (document.fonts) document.fonts.removeEventListener("loadingdone", onFontsDone);
      leftScroll.destroy();
      rightScroll.destroy();
    },
  };
}
