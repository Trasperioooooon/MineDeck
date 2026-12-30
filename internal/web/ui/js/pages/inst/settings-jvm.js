// 服务器详情页 →「设置 → 启动与内存」（B4-01 / B4-19 / B4-20 / B4-21 / C3 / C6 / A6 / A7）。
// 左栏：内存分配网格（parts/mem-grid.js + C6 /api/memcap）、Java 选择（B4-21 低于 minJava 置灰 + C3 检查与重新下载 + A7 过高版本温和标黄提醒）、
//       指定构建（B4-20 + A6 排除 vanilla/other/proxy）、服务器文件夹路径框带复制（B4-01）、只读端口跳常用设置。
// 右栏：自定义 JVM 参数清单（就地编辑、空格多添、Aikar's Flags 12G 分档、实际启动参数预览浮层、清空保留 log4j 缓解、B4-19 堆内存参数标红拦截）。
// 底部：createSavebar 统一脏状态、运行中重启提示与离开前拦截。

import { downloadableJava } from "../../core/java-versions.js";
import { isLeft } from "../../core/api.js";
import { h, viewH, viewW, zoomK } from "../../core/dom.js";
import { env, words } from "../../core/env.js";
import { ms, reduced } from "../../core/motion.js";
import { confirm } from "../../kit/confirm.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { createSavebar } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { errorState, skeletonRows } from "../../kit/states.js";
import { removeRow } from "../../kit/swap.js";
import { hideTip, setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { MOD_CORES, coreLabel } from "../../parts/inst-util.js";
import { createMemGrid, styles as memGridStyles } from "../../parts/mem-grid.js";

export const styles = [...memGridStyles, "pages/inst-settings.css"];


const LOG4J_FIX = [
  "-Dlog4j2.formatMsgNoLookups=true",
  "-Dlog4j.configurationFile=log4j2_112-116.xml",
  "-Dlog4j.configurationFile=log4j2_17-111.xml",
  "-Dlog4j.configurationFile=log4j2_112-116_craftbukkit.xml",
  "-Dlog4j.configurationFile=log4j2_17-111_craftbukkit.xml",
];
const MEM_FLAG = /^-(Xmx|Xms|XX:(MaxHeapSize|InitialHeapSize|MinHeapSize)(=|$))/i;
const JADD_TIP = "添加参数（以空格分隔可一次添加多项）";

function aikarsFlags(xmx) {
  const big = xmx >= 12288;
  return [
    "-XX:+UseG1GC",
    "-XX:+ParallelRefProcEnabled",
    "-XX:MaxGCPauseMillis=200",
    "-XX:+UnlockExperimentalVMOptions",
    "-XX:+DisableExplicitGC",
    "-XX:+AlwaysPreTouch",
    big ? "-XX:G1NewSizePercent=40" : "-XX:G1NewSizePercent=30",
    big ? "-XX:G1MaxNewSizePercent=50" : "-XX:G1MaxNewSizePercent=40",
    big ? "-XX:G1HeapRegionSize=16M" : "-XX:G1HeapRegionSize=8M",
    big ? "-XX:G1ReservePercent=15" : "-XX:G1ReservePercent=20",
    "-XX:G1HeapWastePercent=5",
    "-XX:G1MixedGCCountTarget=4",
    big ? "-XX:InitiatingHeapOccupancyPercent=20" : "-XX:InitiatingHeapOccupancyPercent=15",
    "-XX:G1MixedGCLiveThresholdPercent=90",
    "-XX:G1RSetUpdatingPauseTimePercent=5",
    "-XX:SurvivorRatio=32",
    "-XX:+PerfDisableSharedMem",
    "-XX:MaxTenuringThreshold=1",
    "-Dusing.aikars.flags=https://mcflags.emc.gs",
    "-Daikars.new.flags=true",
  ];
}

function splitArgs(raw) {
  return String(raw || "").split(/\s+/).map(s => s.trim()).filter(Boolean);
}

function argBad(token) {
  if (token.includes('"')) return ["不可含双引号", "JVM 参数不可包含双引号"];
  if (/[\x00-\x1f\x7f]/.test(token)) return ["不可含控制字符", "JVM 参数不可包含换行或控制字符"];
  if (MEM_FLAG.test(token)) return ["请在左侧设置内存", "-Xmx、-Xms 等堆内存参数由左侧内存分配自动生成，请在左侧设置内存"];
  return null;
}

function supportsBuild(inst) {
  if (!inst) return false;
  return inst.core !== "vanilla" && inst.core !== "other" && inst.kind !== "proxy";
}

function formatBuildName(core, id) {
  const s = String(id || "").trim();
  if (!s) return "";
  if (core === "forge" || core === "neoforge") return s;
  return s.startsWith("#") ? s : `#${s}`;
}

// 老版本 Forge 的一部分构建号带分支后缀（10.13.4.1614-1.7.10）。接管来的、旧版本记下的可能只有前面的数字，
// 列表里没有一样的、只有一个「数字-后缀」时就是它；认不出的原样返回
function fullBuildOf(core, id, list) {
  if (core !== "forge" || !id || id.includes("-") || list.some(b => b.id === id)) return id;
  const hits = list.filter(b => b.id.startsWith(`${id}-`));
  return hits.length === 1 ? hits[0].id : id;
}

function normBuilds(raw, curBuild, core) {
  const arr = Array.isArray(raw) ? raw : [];
  const list = [];
  const seen = new Set();
  for (let idx = 0; idx < arr.length; idx++) {
    const it = arr[idx];
    const id = typeof it === "string" ? it.trim() : String((it && it.id) || "").trim();
    if (!id || seen.has(id)) continue;
    seen.add(id);
    list.push({
      id,
      label: typeof it === "object" && it && it.label ? String(it.label) : "",
      recommended: typeof it === "object" && it ? !!it.recommended : idx === 0,
    });
  }
  const cb = fullBuildOf(core, String(curBuild || "").trim(), list);
  if (cb && list.length && !seen.has(cb)) {
    list.push({ id: cb, label: "", recommended: false });
  }
  return list;
}

function buildJavaOptions(inst, javasResp) {
  const list = [];
  const incompleteSet = new Set(Array.isArray(javasResp && javasResp.incomplete) ? javasResp.incomplete.map(Number) : []);
  if (inst && inst.javaMissing) {
    list.push({
      key: "missing",
      major: Number(inst.javaMajor) || 0,
      path: String(inst.javaPath || ""),
      missing: true,
      portable: false,
      download: false,
      incomplete: false,
      broken: true,
      why: "未找到该 Java 路径（可能已被卸载或移动），当前无法启动服务器",
      check: null,
    });
  }

  const portableMap = new Map();
  for (const p of (javasResp && javasResp.portable) || []) {
    const major = Number(p && p.major);
    if (!major) continue;
    const chk = p.check || null;
    const inc = incompleteSet.has(major);
    const broken = inc || (chk && chk.ok === false);
    const why = inc
      ? "便携 Java 未下载完整，请重新下载"
      : (chk && chk.ok === false ? (chk.reason || "运行 java -version 失败") : "");
    const opt = {
      key: `portable:${major}`,
      major,
      path: String(p.path || ""),
      version: String(p.version || ""),
      portable: true,
      download: false,
      missing: false,
      incomplete: inc,
      broken,
      why,
      check: chk,
    };
    portableMap.set(major, opt);
    list.push(opt);
  }

  for (const major of incompleteSet) {
    if (!major || portableMap.has(major)) continue;
    const opt = {
      key: `portable:${major}`,
      major,
      path: "",
      version: "",
      portable: true,
      download: false,
      missing: false,
      incomplete: true,
      broken: true,
      why: "便携 Java 未下载完整，请重新下载",
      check: null,
    };
    portableMap.set(major, opt);
    list.push(opt);
  }

  const seenPaths = new Set(list.map(x => x.path.toLowerCase()).filter(Boolean));
  for (const s of (javasResp && javasResp.scanned) || []) {
    const major = Number(s && s.major);
    const pth = String((s && s.path) || "");
    if (!major || !pth || seenPaths.has(pth.toLowerCase())) continue;
    seenPaths.add(pth.toLowerCase());
    const chk = s.check || null;
    const broken = !!(chk && chk.ok === false);
    list.push({
      key: `scanned:${pth.toLowerCase()}`,
      major,
      path: pth,
      version: String(s.version || ""),
      portable: false,
      download: false,
      missing: false,
      incomplete: false,
      broken,
      why: broken ? (chk.reason || "运行 java -version 失败") : "",
      check: chk,
    });
  }

  const haveMajors = new Set(list.filter(x => !x.missing).map(x => x.major));
  for (const m of downloadableJava()) {
    if (!haveMajors.has(m)) {
      list.push({
        key: `dl:${m}`,
        major: m,
        path: "",
        version: "",
        portable: false,
        download: true,
        missing: false,
        incomplete: false,
        broken: false,
        why: "",
        check: null,
      });
    }
  }
  return list;
}

function pickInitialJavaKey(inst, options) {
  if (!options.length) return "";
  if (inst && inst.javaMissing) return "missing";
  const wantPath = String((inst && inst.javaPath) || "").toLowerCase();
  if (wantPath) {
    const byPath = options.find(o => !o.missing && o.path && o.path.toLowerCase() === wantPath);
    if (byPath) return byPath.key;
  }
  const major = Number(inst && inst.javaMajor) || 0;
  if (inst && inst.javaSource === "portable" && major) {
    const p = options.find(o => o.portable && o.major === major);
    if (p) return p.key;
  }
  if (major) {
    const same = options.find(o => !o.missing && o.major === major);
    if (same) return same.key;
  }
  return options[0].key;
}

function placePopover(pop, anchor, { align = "left", minWidth = 0 } = {}) {
  const k = zoomK();
  const rect = anchor.getBoundingClientRect();
  const r = { left: rect.left / k, right: rect.right / k, top: rect.top / k, bottom: rect.bottom / k, width: rect.width / k };
  if (minWidth === "anchor") pop.style.minWidth = Math.round(r.width) + "px";
  else if (minWidth > 0) pop.style.minWidth = minWidth + "px";
  const w = pop.offsetWidth;
  const hgt = pop.offsetHeight;
  const vw = viewW();
  const vh = viewH();
  const up = (r.bottom + 4 + hgt) > (vh - 8) && (r.top - 4 - hgt) >= 8;
  pop.classList.toggle("is-up", up);
  const rawLeft = align === "right" ? r.right - w : r.left;
  const left = Math.min(Math.max(8, rawLeft), Math.max(8, vw - w - 8));
  const top = up ? Math.max(8, r.top - 4 - hgt) : Math.min(r.bottom + 4, Math.max(8, vh - hgt - 8));
  pop.style.left = Math.round(left) + "px";
  pop.style.top = Math.round(top) + "px";
}

export async function mount(ctx, shell) {
  const encName = encodeURIComponent(shell.name);
  let inst = shell.getInst();
  let local = shell.isLocal();
  let canManage = typeof shell.canManage === "function" ? shell.canManage() : local;

  let memCap = { ramMb: 16384, availMb: 8192, capMb: 8192, availUnknown: false };
  let javasResp = { portable: [], scanned: [], incomplete: [] };
  let javaOptions = [];
  let builds = [];
  let buildsLoading = false;
  let buildsErr = "";
  const checkedPaths = new Set();

  let seqId = 0;
  let base = { xmx: 4096, javaKey: "", build: "", args: [] };
  let cur = { xmx: 4096, javaKey: "", build: "", args: [], form: "" };
  let pendingRestart = false;
  let javaBusyPhase = ""; // "" | "dl" | "redl" | "check"
  let javaBusyMajor = 0;
  let restarting = false;

  let rootEl = null;
  let memGrid = null;
  let memWrapEl = null;
  let javaBuildRowEl = null;
  let javaFieldEl = null;
  let javaBtnEl = null;
  let javaValEl = null;
  let javaHintEl = null;
  let buildFieldEl = null;
  let buildBtnEl = null;
  let buildValEl = null;
  let argHeadEl = null;
  let aikarBtnEl = null;
  let clearBtnEl = null;
  let previewBtnEl = null;
  let listWrapEl = null;
  let listEl = null;
  let listScroll = null;
  let addWrapEl = null;
  let addInpEl = null;
  let addMsgEl = null;
  let addBtnEl = null;
  let savebar = null;
  let activePop = null; // { kind: "java" | "preview", anchor, el, cleanup }

  const isLive = () => !!inst && (inst.status === "running" || inst.status === "starting" || inst.status === "stopping");
  const isStopped = () => !inst || inst.status === "stopped";
  const minJavaOf = () => Math.max(8, Number(inst && inst.minJava) || 8);
  const needWhoOf = () => (inst && inst.kind === "proxy"
    ? `${coreLabel(inst.core)}${inst.mc ? " " + inst.mc : ""}`
    : `Minecraft ${(inst && inst.mc) || ""}`.trim());

  const findJava = key => javaOptions.find(o => o.key === key) || javaOptions[0] || null;
  const isJavaLow = o => !!o && !o.missing && o.major > 0 && o.major < minJavaOf();
  const isJavaHighWarn = o => {
    if (!o || o.missing || o.broken || isJavaLow(o) || !inst) return false;
    if (!MOD_CORES.has(inst.core)) return false;
    const need = minJavaOf();
    if (o.major <= need) return false;
    return inst.core === "forge" || inst.core === "mohist" || (need <= 17 && o.major >= 21);
  };

  const curArgs = () => cur.args.map(a => a.t);
  const argsEqual = (a, b) => a.length === b.length && a.every((v, idx) => v === b[idx]);
  const isNewArg = t => !base.args.includes(t);

  function dirtyFlags() {
    return {
      xmx: cur.xmx !== base.xmx,
      args: !argsEqual(curArgs(), base.args),
      java: cur.javaKey !== base.javaKey,
      build: builds.length > 0 && cur.build !== base.build,
    };
  }

  function dirtyCount() {
    const f = dirtyFlags();
    return Number(f.xmx) + Number(f.args) + Number(f.java) + Number(f.build);
  }

  function closePop({ instant = false } = {}) {
    if (!activePop) return;
    const p = activePop;
    activePop = null;
    p.cleanup();
    hideTip();
    if (p.anchor) {
      p.anchor.classList.remove("is-open");
      if (p.anchor.hasAttribute("aria-expanded")) p.anchor.setAttribute("aria-expanded", "false");
    }
    if (instant || reduced()) {
      p.el.remove();
    } else {
      p.el.classList.remove("is-enter");
      p.el.classList.add("is-leave");
      setTimeout(() => p.el.remove(), ms("--dur-out") || 90);
    }
  }

  function mountPop(kind, anchor, el, opts = {}) {
    closeMenu({ instant: true });
    closePop({ instant: true });
    const host = document.getElementById("menus") || document.body;
    host.appendChild(el);
    placePopover(el, anchor, opts);
    anchor.classList.add("is-open");
    if (anchor.hasAttribute("aria-expanded")) anchor.setAttribute("aria-expanded", "true");

    const onDocDown = e => {
      if (e.target instanceof Node && (el.contains(e.target) || anchor.contains(e.target))) return;
      closePop();
    };
    const onDocKey = e => {
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        closePop();
        anchor.focus({ preventScroll: true });
      }
    };
    const onResize = () => closePop({ instant: true });
    document.addEventListener("pointerdown", onDocDown, true);
    document.addEventListener("keydown", onDocKey, true);
    addEventListener("resize", onResize);

    activePop = {
      kind,
      anchor,
      el,
      cleanup() {
        document.removeEventListener("pointerdown", onDocDown, true);
        document.removeEventListener("keydown", onDocKey, true);
        removeEventListener("resize", onResize);
      },
    };
    return el;
  }

  function scriptWarning(snapshot) {
    return snapshot?.warnings?.find(w => w.kind === "launch-script")?.title;
  }

  async function pollTask(taskId, onTick) {
    for (;;) {
      const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(taskId)}`);
      if (onTick) onTick(snap);
      if (snap && snap.ended) {
        if (snap.error) throw new Error(snap.error);
        return snap;
      }
      await ctx.wait(new Promise(r => setTimeout(r, 320)));
    }
  }

  // ---- Java 子文案与提示 ----
  function javaSub(o, inMenu) {
    if (!o) return "";
    let s = o.missing
      ? "未找到"
      : o.download
        ? "需下载（保存后自动下载）"
        : o.portable
          ? "MineDeck 已下载"
          : `本机已安装${o.version ? " " + o.version : ""}`;
    if (o.broken && !o.missing) s += " · 无法启动";
    if (inMenu && o.key === base.javaKey && !o.missing) s += " · 当前使用";
    return s;
  }

  function javaTip(o) {
    if (!o) return "";
    if (o.missing) return `${o.path ? o.path + "\n" : ""}未找到该 Java 路径（可能已被卸载或移动），当前无法启动服务器`;
    if (o.broken) return `Java ${o.major} 检查未通过：${o.why || "无法启动"}${o.portable && canManage ? "\n可在下拉菜单中重新下载，或更换其他 Java" : ""}`;
    if (isJavaLow(o)) return `${needWhoOf()} 需要 Java ${minJavaOf()} 及以上`;
    return o.path || "";
  }

  async function maybeCheckJava(o) {
    if (!canManage || !o || !o.path || o.missing || o.download || o.incomplete || o.check) return;
    const key = o.path.toLowerCase();
    if (checkedPaths.has(key)) return;
    checkedPaths.add(key);
    try {
      const res = await ctx.api.post("/api/javas/check", { path: o.path });
      o.check = res && typeof res === "object" ? res : { ok: true };
      o.broken = o.check.ok === false;
      o.why = o.broken ? (o.check.reason || "运行 java -version 失败") : "";
      paintJava();
      if (activePop && activePop.kind === "java") openJavaDropdown(true);
      if (savebar) savebar.update();
    } catch (e) {
      if (!isLeft(e)) checkedPaths.delete(key);
    }
  }

  async function runRedownloadJava(o) {
    if (!o || !o.portable || !canManage || javaBusyPhase) return;
    closePop({ instant: true });
    javaBusyPhase = "redl";
    javaBusyMajor = o.major;
    paintJava();
    try {
      const res = await ctx.api.post("/api/javas/redownload", { major: o.major });
      const tid = res && res.taskId;
      if (!tid) throw new Error("未返回任务编号");
      await pollTask(tid, snap => {
        const running = snap && Array.isArray(snap.steps) ? snap.steps.find(st => st.status === "running") : null;
        if (running && /检查/.test(running.name || "")) {
          javaBusyPhase = "check";
          paintJava();
        }
      });
      javasResp = await ctx.api.get("/api/javas");
      const prevKey = cur.javaKey;
      const prevBaseKey = base.javaKey;
      javaOptions = buildJavaOptions(inst, javasResp);
      if (javaOptions.some(x => x.key === prevKey)) cur.javaKey = prevKey;
      if (javaOptions.some(x => x.key === prevBaseKey)) base.javaKey = prevBaseKey;
      checkedPaths.clear();
      toast(`Java ${o.major} 已重新下载并通过检查`);
      await shell.refresh();
    } catch (e) {
      if (!isLeft(e)) toastErr(`重新下载 Java ${o.major} 失败`, e);
    } finally {
      javaBusyPhase = "";
      javaBusyMajor = 0;
      paintJava();
      if (savebar) savebar.update();
    }
  }

  // ---- 绘制各块 ----
  function paintJava() {
    if (!javaBtnEl || !javaValEl) return;
    const o = findJava(cur.javaKey);
    const busy = !!javaBusyPhase;
    if (busy) {
      const label = javaBusyPhase === "check"
        ? `正在检查 Java ${javaBusyMajor}…`
        : javaBusyPhase === "redl"
          ? `正在重新下载 Java ${javaBusyMajor}…`
          : `正在下载 Java ${javaBusyMajor}…`;
      javaValEl.replaceChildren(
        h("span", { html: icon("spinner", "k-spin") }).firstElementChild,
        h("span", { text: label }),
      );
    } else if (o) {
      javaValEl.replaceChildren(
        h("span", { text: `Java ${o.major || "?"}` }),
        h("span", { class: "st-sel-sub", text: javaSub(o, false) }),
      );
    }
    const isBad = !busy && !!o && (o.missing || o.broken || isJavaLow(o));
    const isWarn = !busy && !isBad && isJavaHighWarn(o);
    javaBtnEl.classList.toggle("is-bad", isBad);
    javaBtnEl.classList.toggle("is-warn", isWarn);
    javaBtnEl.disabled = busy;
    setTip(javaBtnEl, busy ? "" : javaTip(o));
    if (javaFieldEl) javaFieldEl.classList.toggle("is-mod", cur.javaKey !== base.javaKey);

    // 底部提示行：坏了可一键重下（C3）；模组服高版本标黄提醒但不阻断（A7）
    if (javaHintEl) {
      javaHintEl.replaceChildren();
      javaHintEl.className = "st-jv-hint";
      if (!busy && o && o.broken && !o.missing) {
        javaHintEl.classList.add("is-err");
        javaHintEl.hidden = false;
        javaHintEl.append(
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", { class: "st-jv-htxt", text: o.why || `Java ${o.major} 检查未通过` }),
        );
        if (o.portable && canManage) {
          javaHintEl.appendChild(h("button", {
            type: "button",
            class: "k-btn k-btn-sm st-jv-redl-inline",
            text: `重新下载 Java ${o.major}`,
            onclick: () => ctx.run(() => runRedownloadJava(o)),
          }));
        }
      } else if (!busy && o && isJavaHighWarn(o)) {
        javaHintEl.classList.add("is-warn");
        javaHintEl.hidden = false;
        javaHintEl.append(
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", {
            class: "st-jv-htxt",
            text: `当前核心搭配 Java ${minJavaOf()} 更稳妥，Java ${o.major} 可能与部分旧模组不兼容（仍可保存）`,
          }),
        );
      } else {
        javaHintEl.hidden = true;
      }
    }
  }

  function paintBuild() {
    if (!buildBtnEl || !buildValEl) return;
    if (buildsLoading) {
      const curLabel = formatBuildName(inst.core, cur.build);
      buildValEl.replaceChildren(
        h("span", { html: icon("spinner", "k-spin") }).firstElementChild,
        h("span", { class: "st-sel-sub", text: curLabel ? `${curLabel} · 加载列表…` : "正在加载构建列表…" }),
      );
      if (isStopped()) {
        buildBtnEl.disabled = true;
        setHold(buildBtnEl, "");
      } else {
        buildBtnEl.disabled = false;
        setHold(buildBtnEl, "请先停止服务器再更换构建");
      }
      if (buildFieldEl) buildFieldEl.classList.toggle("is-mod", false);
      return;
    }
    buildBtnEl.disabled = false;
    const isLatest = builds.length > 0 && cur.build === builds[0].id;
    const nodes = [
      h("span", { class: "st-mono", text: formatBuildName(inst.core, cur.build) || (buildsErr ? "无法获取" : "未指定") }),
    ];
    if (isLatest) nodes.push(h("span", { class: "st-sel-sub", text: "最新" }));
    else if (buildsErr) nodes.push(h("span", { class: "st-sel-sub", text: "加载失败，点此重试" }));
    buildValEl.replaceChildren(...nodes);
    if (buildFieldEl) buildFieldEl.classList.toggle("is-mod", builds.length > 0 && cur.build !== base.build);
    if (buildsErr) {
      setHold(buildBtnEl, "");
      setTip(buildBtnEl, buildsErr);
    } else {
      setTip(buildBtnEl, "");
      setHold(buildBtnEl, isStopped() ? "" : "请先停止服务器再更换构建");
    }
  }

  function openJavaDropdown(forceReopen = false) {
    if (!javaBtnEl || javaBusyPhase) return;
    if (!forceReopen && activePop && activePop.kind === "java") {
      closePop();
      return;
    }
    const list = h("div", { class: "st-jmenu-list", role: "listbox", "aria-label": "选择 Java 版本" });
    for (const o of javaOptions) {
      const low = isJavaLow(o);
      const here = o.key === cur.javaKey;
      const off = o.missing || (low && !here);
      const tip = javaTip(o);
      const row = h("div", {
        class: "st-jit"
          + (here ? " is-here" : "")
          + (o.missing ? " is-miss" : "")
          + (o.broken && !o.missing ? " is-broke" : "")
          + (low ? " is-low" : ""),
        role: "option",
        "aria-selected": String(here),
        "aria-disabled": off ? "true" : undefined,
        "data-jkey": o.key,
        "data-major": String(o.major),
      },
        h("span", { class: "st-jim", text: `Java ${o.major || "?"}` }),
        h("span", { class: "st-jis", text: javaSub(o, true) }),
      );
      if (tip) setTip(row, tip);

      if (o.broken && o.portable && canManage) {
        const redlBtn = h("button", {
          type: "button",
          class: "st-redl",
          "aria-label": `重新下载 Java ${o.major}`,
          "data-tip": `重新下载 Java ${o.major}`,
          html: icon("download"),
          onclick: e => {
            e.stopPropagation();
            ctx.run(() => runRedownloadJava(o));
          },
        });
        row.appendChild(redlBtn);
      } else if (o.download && !low) {
        row.appendChild(h("span", { class: "st-jdl", html: icon("download") }));
      }
      if (here) {
        row.appendChild(h("span", { class: "st-jck", html: icon("check") }));
      }

      if (!off) {
        row.addEventListener("click", () => {
          closePop();
          if (cur.javaKey === o.key) return;
          cur.javaKey = o.key;
          paintJava();
          paintSaveNote();
          if (savebar) savebar.update();
          ctx.run(() => maybeCheckJava(o));
        });
      }
      list.appendChild(row);
    }

    const pop = h("div", { class: "st-jmenu" + (reduced() ? "" : " is-enter") }, list);
    mountPop("java", javaBtnEl, pop, { align: "left", minWidth: "anchor" });
  }

  function openBuildDropdown() {
    if (!buildBtnEl || buildsLoading) return;
    if (buildsErr) {
      ctx.run(loadBuildsAsync);
      return;
    }
    if (!builds.length || !isStopped()) return;
    closePop({ instant: true });
    const items = builds.map((b, idx) => {
      const tags = [];
      if (idx === 0) tags.push("最新");
      if (b.id === base.build) tags.push("当前使用");
      if (b.label) tags.push(b.label);
      return {
        label: formatBuildName(inst.core, b.id),
        value: b.id,
        mono: true,
        sub: tags.join(" · "),
        checked: b.id === cur.build,
      };
    });
    openMenu(buildBtnEl, items, {
      align: "left",
      minWidth: "anchor",
      role: "listbox",
      onSelect: it => {
        if (!it || it.value === cur.build) return;
        cur.build = it.value;
        paintBuild();
        paintSaveNote();
        if (savebar) savebar.update();
      },
    });
  }

  // ---- JVM 参数清单 ----
  function paintAikar() {
    if (!aikarBtnEl) return;
    const nonLog = curArgs().filter(t => !LOG4J_FIX.includes(t));
    const same = argsEqual(nonLog, aikarsFlags(cur.xmx));
    aikarBtnEl.classList.toggle("is-has", same);
    aikarBtnEl.replaceChildren(
      h("span", { html: icon(same ? "check" : "plus") }).firstElementChild,
      document.createTextNode("Aikar's Flags"),
    );
    setTip(aikarBtnEl, same ? "已套用当前内存对应的 Aikar's Flags 参数" : "套用 Aikar's Flags（G1GC 优化）\n将替换下方全部自定义参数（保留 log4j 防护参数）");
  }

  function paintJaddState() {
    if (!addWrapEl || !addInpEl || !addMsgEl || !addBtnEl) return;
    const list = splitArgs(cur.form);
    const bad = list.map(argBad).find(Boolean) || null;
    if (bad) {
      addWrapEl.classList.add("is-bad");
      addMsgEl.textContent = bad[0];
      setTip(addMsgEl, bad[1]);
    } else if (!cur.form.trim()) {
      addWrapEl.classList.remove("is-bad");
      addMsgEl.textContent = "";
      setTip(addMsgEl, "");
    } else {
      addWrapEl.classList.remove("is-bad");
      addMsgEl.textContent = "";
      setTip(addMsgEl, "");
    }
    const disabled = !list.length || !!bad;
    addBtnEl.setAttribute("aria-disabled", disabled ? "true" : "false");
    setTip(addBtnEl, bad ? bad[1] : !list.length ? "请输入 JVM 参数，如 -XX:+UseG1GC" : JADD_TIP);
  }

  function makeArgRow(a) {
    const row = h("div", {
      class: "st-jr" + (isNewArg(a.t) ? " is-mod" : ""),
      role: "listitem",
      "data-aid": String(a.id),
    });

    const txt = h("span", { class: "st-jt", text: a.t });
    setTip(txt, a.t);
    txt.addEventListener("click", () => startEditRow(row, a));

    const dot = h("i", { class: "st-dot", "data-tip": "未保存" });
    const delBtn = h("button", {
      type: "button",
      class: "st-jx",
      "aria-label": `删除 ${a.t}`,
      "data-tip": "删除",
      html: icon("x"),
      onclick: async () => {
        cur.args = cur.args.filter(x => x.id !== a.id);
        await removeRow(row);
        paintArgsUI();
      },
    });
    row.append(txt, dot, delBtn);
    return row;
  }

  function startEditRow(row, a) {
    if (row.querySelector(".st-jin")) return;
    const inp = h("input", {
      type: "text",
      class: "st-jin",
      value: a.t,
      autocomplete: "off",
      spellcheck: "false",
      "aria-label": "编辑 JVM 参数",
    });
    const span = row.querySelector(".st-jt");
    if (!span) return;
    span.replaceWith(inp);
    row.classList.add("is-edit");
    inp.focus();
    inp.select();

    const origVal = a.t;
    const origBad = argBad(origVal);

    let done = false;
    const commit = (cancel, fromBlur = false) => {
      if (done) return;
      const unchangedBlur = !cancel && fromBlur && (inp.value === origVal || inp.value.trim() === origVal.trim());
      const revertOrig = cancel || unchangedBlur;
      const list = revertOrig ? [origVal] : splitArgs(inp.value);
      const bad = revertOrig ? null : list.map(argBad).find(Boolean);
      if (bad) {
        row.classList.add("is-bad");
        row.dataset.why = bad[0];
        setTip(inp, bad[1]);
        shake(row);
        inp.focus();
        if (savebar) savebar.update();
        return;
      }
      done = true;
      row.classList.remove("is-edit");
      if (revertOrig && origBad) {
        row.classList.add("is-bad");
        row.dataset.why = origBad[0];
        setTip(row, origBad[1]);
      } else {
        row.classList.remove("is-bad");
        delete row.dataset.why;
        setTip(row, "");
      }
      if (!list.length) {
        cur.args = cur.args.filter(x => x.id !== a.id);
        row.remove();
        paintArgsUI();
        return;
      }
      a.t = list[0];
      const nextSpan = h("span", { class: "st-jt", text: a.t });
      setTip(nextSpan, a.t);
      nextSpan.addEventListener("click", () => startEditRow(row, a));
      inp.replaceWith(nextSpan);
      if (list.length > 1) {
        const idx = cur.args.indexOf(a);
        const extras = list.slice(1).filter(t => !cur.args.some(x => x.t === t)).map(t => ({ id: ++seqId, t }));
        cur.args.splice(idx + 1, 0, ...extras);
        let prev = row;
        for (const m of extras) {
          const nRow = makeArgRow(m);
          prev.after(nRow);
          prev = nRow;
        }
      }
      paintArgsUI();
    };

    inp.addEventListener("input", () => {
      if (row.classList.contains("is-bad")) {
        const bad = splitArgs(inp.value).map(argBad).find(Boolean);
        if (!bad) {
          row.classList.remove("is-bad");
          delete row.dataset.why;
          setTip(inp, "");
          if (savebar) savebar.update();
        }
      }
    });
    inp.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); commit(false, false); }
      else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); commit(true, false); }
    });
    inp.addEventListener("blur", () => commit(false, true));
  }

  function flashArgRow(id) {
    const el = listEl && listEl.querySelector(`.st-jr[data-aid="${id}"]`);
    if (!el) return;
    el.scrollIntoView({ block: "nearest", behavior: "smooth" });
    el.classList.remove("is-flash");
    void el.offsetWidth;
    el.classList.add("is-flash");
  }

  function addArgsFromBox() {
    const list = splitArgs(addInpEl.value);
    const bad = !list.length
      ? ["请填写参数", "请输入 JVM 参数，如 -XX:+UseG1GC"]
      : list.map(argBad).find(Boolean) || null;
    if (bad) {
      addWrapEl.classList.add("is-bad");
      addMsgEl.textContent = bad[0];
      setTip(addMsgEl, bad[1]);
      shake(addWrapEl);
      addInpEl.focus();
      if (savebar) savebar.update();
      return;
    }
    cur.form = "";
    addInpEl.value = "";
    paintJaddState();
    let addedAny = false;
    for (const t of list) {
      const had = cur.args.find(a => a.t === t);
      if (had) {
        flashArgRow(had.id);
        continue;
      }
      const a = { id: ++seqId, t };
      cur.args.push(a);
      listEl.appendChild(makeArgRow(a));
      addedAny = true;
    }
    if (addedAny) {
      // 窄屏里列表不限高、整页自己滚：让新加的那行滚到屏幕中间（宽屏照旧把列表滚到底）
      if (env.isNarrow) listEl.lastElementChild?.scrollIntoView({ block: "center", behavior: reduced() ? "auto" : "smooth" });
      else listEl.scrollTop = listEl.scrollHeight;
    }
    paintArgsUI();
  }

  function rebuildArgRows() {
    if (!listEl) return;
    listEl.replaceChildren(...cur.args.map(makeArgRow));
  }

  // 换成 list 这一份参数。原来就有的那几条连行一起留着、不挪动，只补上多的、拿掉少的：
  // 保存的结果回来时可能正在某一行里打字，整份重画会把那个框连字一起弄没（挪一下也会让它失焦、当场提交）
  function adoptArgs(list) {
    const had = new Map();
    for (const a of cur.args) had.set(a.t, [...(had.get(a.t) || []), a]);
    cur.args = list.map(t => (had.get(t) || []).shift() || { id: ++seqId, t });
    if (!listEl) return;
    const rows = new Map([...listEl.children].map(el => [Number(el.dataset.aid), el]));
    let prev = null;
    for (const a of cur.args) {
      let row = rows.get(a.id);
      if (row) rows.delete(a.id);
      else row = makeArgRow(a);
      const ok = row.isConnected && (!prev || prev.compareDocumentPosition(row) & Node.DOCUMENT_POSITION_FOLLOWING);
      if (!ok) { if (prev) prev.after(row); else listEl.prepend(row); }
      prev = row;
    }
    for (const el of rows.values()) el.remove();
  }

  function paintArgsUI() {
    const mod = !argsEqual(curArgs(), base.args);
    if (argHeadEl) argHeadEl.classList.toggle("is-mod", mod);
    if (listWrapEl) listWrapEl.classList.toggle("is-none", cur.args.length === 0);
    if (listEl) {
      listEl.querySelectorAll(".st-jr").forEach(el => {
        const a = cur.args.find(x => x.id === Number(el.dataset.aid));
        if (a) el.classList.toggle("is-mod", isNewArg(a.t));
      });
    }
    if (clearBtnEl) {
      const none = !cur.args.some(a => !LOG4J_FIX.includes(a.t));
      clearBtnEl.setAttribute("aria-disabled", none ? "true" : "false");
      setTip(clearBtnEl, none ? "暂无可清空的参数" : "清空自定义参数（保留 log4j 防护参数）");
    }
    paintAikar();
    paintSaveNote();
    if (listScroll) requestAnimationFrame(() => listScroll && listScroll.paint());
    if (savebar) savebar.update();
    if (activePop && activePop.kind === "preview") refreshPreviewPop();
  }

  // ---- 实际启动参数预览浮层（三.10：失败时照实提示，绝不编造参数） ----
  let previewSeq = 0;
  async function refreshPreviewPop() {
    if (!activePop || activePop.kind !== "preview") return;
    const txtBox = activePop.el.querySelector(".st-pvt");
    const copyBtn = activePop.el.querySelector(".st-pv-copy");
    const noteEl = activePop.el.querySelector(".st-pvn");
    if (!txtBox) return;
    const seq = ++previewSeq; // 一边改一边问，只认最后一次
    let args = null;
    let errMsg = "";
    let note = "";
    try {
      const res = await ctx.api.post(`/api/instances/${encName}/settings/preview`, {
        // 同保存（saveAll）：没改最大内存就不带，带了后端会把自己设过的最小内存重算掉，预览就和存上以后的不一样
        ...(cur.xmx !== base.xmx ? { xmxMb: cur.xmx } : {}),
        extraJvm: curArgs(),
      });
      note = (res && res.note) || "";
      if (res && Array.isArray(res.launchArgs)) args = ["java", ...res.launchArgs];
      else errMsg = "接口未返回有效的启动参数";
    } catch (e) {
      if (isLeft(e)) return;
      errMsg = (e && e.message) || "请稍后重试";
    }
    if (seq !== previewSeq || !activePop || activePop.kind !== "preview") return;
    noteEl.hidden = !note;
    noteEl.textContent = note;
    if (!args) {
      activePop.el.dataset.cmdline = "";
      txtBox.classList.add("is-err");
      txtBox.textContent = `无法读取实际启动参数：${errMsg}`;
      if (copyBtn) copyBtn.disabled = true;
      placePopover(activePop.el, previewBtnEl, { align: "right" });
      return;
    }
    txtBox.classList.remove("is-err");
    activePop.el.dataset.cmdline = args.join(" ");
    if (copyBtn) copyBtn.disabled = false;
    txtBox.replaceChildren(...args.flatMap((t, idx) => (idx ? [document.createTextNode(" "), h("span", { class: "st-a", text: t })] : [h("span", { class: "st-a", text: t })])));
    placePopover(activePop.el, previewBtnEl, { align: "right" });
  }

  function openPreviewPopover() {
    if (!previewBtnEl) return;
    if (activePop && activePop.kind === "preview") {
      closePop();
      return;
    }
    const copyBtn = createCopyButton({
      text: () => (activePop && activePop.el && activePop.el.dataset.cmdline) || "",
      label: "复制实际启动参数",
      tip: "复制启动参数",
    });
    copyBtn.classList.add("st-pv-copy");
    copyBtn.disabled = true;
    const txtBox = h("div", { class: "st-pvt", text: "正在计算启动参数…" });
    const wrap = h("div", { class: "st-pvw" }, txtBox);
    const pop = h("div", {
      class: "st-pvp" + (reduced() ? "" : " is-enter"),
      role: "dialog",
      "aria-label": "实际启动参数",
    },
      h("div", { class: "st-pvh" },
        h("span", { text: "实际启动参数" }),
        h("span", { class: "k-sp" }),
        copyBtn,
      ),
      wrap,
      h("div", { class: "st-pvn", hidden: true }),
    );
    mountPop("preview", previewBtnEl, pop, { align: "right" });
    ctx.run(() => refreshPreviewPop());
  }

  // ---- 保存条提醒与校验 ----
  async function doRestart() {
    if (restarting || !inst) return;
    const online = Math.floor(Number(inst.onlineCount) || 0);
    if (online > 0) {
      const ch = await ctx.wait(confirm({
        icon: "refresh",
        danger: true,
        title: `重启「${inst.name}」？`,
        body: `当前有 ${online} 名玩家在线，重启将断开其连接。`,
        okText: "立即重启",
        cancelText: "取消",
      }));
      if (ch !== "ok") return;
    }
    restarting = true;
    paintSaveNote();
    try {
      await ctx.api.post(`/api/instances/${encName}/restart`);
      pendingRestart = false;
      toast("已发起重启");
      await shell.refresh();
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("重启服务器失败", e);
    } finally {
      restarting = false;
      paintSaveNote();
    }
  }

  function paintSaveNote() {
    if (!savebar) return;
    if (!isLive()) {
      savebar.setNote("", "none", { animate: false });
      return;
    }
    const n = dirtyCount();
    if (n > 0) {
      savebar.setNote("保存后需重启生效", "dirty");
      return;
    }
    if (pendingRestart) {
      const btn = h("button", {
        type: "button",
        class: "k-btn k-btn-sm st-restart-btn",
        disabled: restarting,
        text: restarting ? "正在重启…" : "立即重启",
        onclick: () => ctx.run(doRestart),
      });
      savebar.setNote([
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "已保存，重启服务器后生效" }),
        btn,
      ], restarting ? "restarting" : "saved");
      return;
    }
    savebar.setNote("", "none", { animate: false });
  }

  function whyInvalid() {
    const badRow = listEl && listEl.querySelector(".st-jr.is-bad");
    if (badRow) return `JVM 参数：${badRow.dataset.why || "格式不正确"}`;
    if (addWrapEl && addWrapEl.classList.contains("is-bad") && cur.form.trim()) {
      return `JVM 参数：${addMsgEl.textContent || "格式不正确"}`;
    }
    const f = dirtyFlags();
    if (f.java) {
      const o = findJava(cur.javaKey);
      if (o && o.missing) return "所选 Java 路径不存在，请改选其他版本";
      if (o && isJavaLow(o)) return `${needWhoOf()} 需要 Java ${minJavaOf()} 及以上`;
    }
    if (f.build && !isStopped()) return "请先停止服务器再更换构建";
    return "";
  }

  function checkBeforeSave() {
    const badRow = listEl && listEl.querySelector(".st-jr.is-bad");
    if (badRow) {
      badRow.scrollIntoView({ block: "nearest" });
      shake(badRow);
      badRow.querySelector(".st-jin")?.focus({ preventScroll: true });
      return false;
    }
    if (addWrapEl && addWrapEl.classList.contains("is-bad") && cur.form.trim()) {
      shake(addWrapEl);
      addInpEl.focus({ preventScroll: true });
      return false;
    }
    const why = whyInvalid();
    if (why) {
      toastErr("无法保存", why);
      return false;
    }
    return true;
  }

  function markBadMemArgRows(err) {
    if (!listEl || !err) return;
    const raw = String(err.raw || err.message || "");
    if (!/Xmx|Xms|MaxHeapSize|InitialHeapSize|MinHeapSize|堆内存|内存/i.test(raw)) return;
    let firstRow = null;
    for (const a of cur.args) {
      if (!MEM_FLAG.test(a.t)) continue;
      const row = listEl.querySelector(`.st-jr[data-aid="${a.id}"]`);
      if (!row) continue;
      row.classList.add("is-bad");
      row.dataset.why = "请在左侧设置内存";
      setTip(row, "-Xmx、-Xms 等堆内存参数由左侧内存分配自动生成，请删除该行并在左侧设置内存");
      if (!firstRow) firstRow = row;
    }
    if (firstRow) {
      firstRow.scrollIntoView({ block: "nearest", behavior: "smooth" });
      shake(firstRow);
    }
  }

  async function saveAll() {
    const f = dirtyFlags();
    // 点保存那一刻的值：发出去的、算作存上了的都是它。途中这一页又改了的留着、仍算没保存，不拿回来的结果盖掉
    const want = { xmx: cur.xmx, args: curArgs(), javaKey: cur.javaKey, build: cur.build };
    const savedNames = [];
    // 同次保存的内存、Java 和构建可能遇到同一份只读脚本。
    const shown = new Set();
    const showScriptWarning = warning => {
      if (typeof warning !== "string" || !warning || shown.has(warning)) return;
      shown.add(warning);
      toast(warning, { warn: true });
    };
    let curStepName = "";
    try {
      if (f.xmx || f.args) {
        curStepName = f.xmx && f.args ? "内存与启动参数" : f.xmx ? "内存分配" : "JVM 参数";
        const body = {};
        if (f.xmx) body.xmxMb = want.xmx;
        if (f.args) body.extraJvm = want.args;
        const res = await ctx.api.put(`/api/instances/${encName}/settings`, body);
        base.xmx = want.xmx;
        base.args = want.args;
        if (res && typeof res === "object") {
          if (Number(res.xmxMb) > 0) base.xmx = Number(res.xmxMb);
          if ("extraJvm" in res) base.args = Array.isArray(res.extraJvm) ? res.extraJvm : []; // 一条都没有时后端回的是 null
          // note 为旧界面保留完整提示。单独显示脚本警告，其余参数说明沿用普通提示。
          if (typeof res.note === "string") {
            const note = res.note.split(/\r?\n/).filter(line => line && line !== res.scriptWarning).join("\n");
            if (note) toast(note);
          }
          showScriptWarning(res.scriptWarning);
        }
        if (cur.xmx === want.xmx) cur.xmx = base.xmx;
        if (argsEqual(curArgs(), want.args) && !argsEqual(want.args, base.args)) {
          adoptArgs(base.args);
        }
        if (memGrid) {
          memGrid.setValue(cur.xmx, { silent: true });
          memGrid.setModified(cur.xmx !== base.xmx);
        }
        paintArgsUI();
        savedNames.push(curStepName);
      }

      if (f.java) {
        curStepName = "Java 版本";
        const sel = findJava(want.javaKey);
        if (sel) {
          let savedKey = want.javaKey;
          const payload = { major: sel.major };
          if (sel.path && !sel.download) payload.path = sel.path;
          const res = await ctx.api.put(`/api/instances/${encName}/java`, payload);
          showScriptWarning(res?.note);
          if (res && res.taskId) {
            javaBusyPhase = "dl";
            javaBusyMajor = sel.major;
            paintJava();
            try {
              showScriptWarning(scriptWarning(await pollTask(res.taskId)));
            } finally {
              javaBusyPhase = "";
              javaBusyMajor = 0;
            }
            javasResp = await ctx.api.get("/api/javas");
            javaOptions = buildJavaOptions(inst, javasResp);
            const portableMatch = javaOptions.find(x => x.portable && x.major === sel.major);
            if (portableMatch) savedKey = portableMatch.key;
          }
          if (cur.javaKey === want.javaKey) cur.javaKey = savedKey;
          base.javaKey = savedKey;
          paintJava();
          savedNames.push("Java 版本");
        }
      }

      if (f.build) {
        curStepName = "核心构建";
        const res = await ctx.api.put(`/api/instances/${encName}/build`, { build: want.build });
        if (res && res.taskId) showScriptWarning(scriptWarning(await pollTask(res.taskId)));
        base.build = want.build;
        paintBuild();
        savedNames.push("核心构建");
      }

      if (isLive()) pendingRestart = true;
      await shell.refresh();
      paintJava();
      paintBuild();
      paintArgsUI();
      paintSaveNote();
      if (!isLive()) toast("已保存启动与内存设置");
      return true;
    } catch (e) {
      if (isLeft(e)) return false;
      if (e && e.status === 400) markBadMemArgRows(e);
      if (savedNames.length > 0) {
        if (isLive()) pendingRestart = true;
        shell.refreshNoWait();
        toastErr(`${savedNames.join("、")}已保存，${curStepName || "其余项"}失败`, e);
      } else {
        toastErr(`${curStepName || "设置"}保存失败`, e);
      }
      paintJava();
      paintBuild();
      paintArgsUI();
      paintSaveNote();
      if (savebar) savebar.update();
      return false;
    }
  }

  function discardAll() {
    cur.xmx = base.xmx;
    cur.javaKey = base.javaKey;
    cur.build = base.build;
    cur.args = base.args.map(t => ({ id: ++seqId, t }));
    cur.form = "";
    if (addInpEl) addInpEl.value = "";
    if (memGrid) {
      memGrid.setValue(cur.xmx, { silent: true });
      memGrid.setModified(false);
    }
    rebuildArgRows();
    paintJaddState();
    paintJava();
    paintBuild();
    paintArgsUI();
    paintSaveNote();
  }

  // ---- 渲染主体 ----
  function renderPage() {
    if (memGrid) { memGrid.destroy(); memGrid = null; }
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    if (savebar) { savebar.destroy(); savebar = null; }
    closePop({ instant: true });
    closeMenu({ instant: true });

    // 左栏：内存分配
    memGrid = createMemGrid({
      ctx,
      settings: true,
      value: cur.xmx,
      ramMb: memCap.ramMb,
      availMb: memCap.availMb,
      capMb: memCap.capMb,
      availUnknown: memCap.availUnknown,
      proxy: inst.kind === "proxy",
      kind: inst.core,
      showDot: true,
      onChange: mb => {
        cur.xmx = mb;
        memGrid.setModified(cur.xmx !== base.xmx);
        paintAikar();
        paintSaveNote();
        if (savebar) savebar.update();
        if (activePop && activePop.kind === "preview") refreshPreviewPop();
      },
    });
    memGrid.setModified(cur.xmx !== base.xmx);
    memWrapEl = h("div", { class: "st-jv-mem" }, memGrid.el);

    // 左栏：Java 与构建
    javaValEl = h("span", { class: "st-sel-v" });
    javaBtnEl = h("button", {
      type: "button",
      class: "st-jv-sel st-java",
      "aria-haspopup": "listbox",
      "aria-expanded": "false",
      "aria-label": "服务器 Java 版本",
      onclick: () => openJavaDropdown(false),
    },
      h("span", { class: "st-sel-ic", html: icon("coffee") }),
      javaValEl,
      h("span", { class: "st-sel-ch", html: icon("chevronDown") }),
    );
    javaHintEl = h("div", { class: "st-jv-hint", hidden: true });
    const javaLabel = h("span", {
      class: "st-lt",
      text: "Java",
      "data-tip": inst.kind === "proxy"
        ? "如需更换运行所用的 Java 版本，保存后下次启动生效；本地未安装的版本将在保存时自动下载。"
        : "新建时已按 Minecraft 版本自动匹配。如需更换版本，保存后下次启动生效；本地未安装的版本将在保存时自动下载。",
    });
    javaFieldEl = h("div", { class: "st-jv-fld st-javaf" },
      h("div", { class: "st-lb" }, javaLabel, h("i", { class: "st-dot", "data-tip": "未保存" })),
      javaBtnEl,
      javaHintEl,
    );

    const showBuild = supportsBuild(inst) && (buildsLoading || builds.length > 0 || !!buildsErr);
    buildFieldEl = null;
    buildBtnEl = null;
    buildValEl = null;
    if (showBuild) {
      buildValEl = h("span", { class: "st-sel-v" });
      buildBtnEl = h("button", {
        type: "button",
        class: "st-jv-sel st-build",
        "aria-haspopup": "listbox",
        "aria-expanded": "false",
        "aria-label": "指定构建",
        onclick: openBuildDropdown,
      },
        buildValEl,
        h("span", { class: "st-sel-ch", html: icon("chevronDown") }),
      );
      buildFieldEl = h("div", { class: "st-jv-fld st-buildf" },
        h("div", { class: "st-lb" },
          h("span", {
            class: "st-lt",
            text: "构建",
            "data-tip": "同一游戏版本的服务端可能发布多次构建更新，若与某些插件或模组不兼容，可在停服后切换旧版构建。",
          }),
          h("i", { class: "st-dot", "data-tip": "未保存" }),
        ),
        buildBtnEl,
      );
    }

    // 左栏：服务器文件夹（B4-01）与端口
    const dir = String((inst && inst.dir) || "");
    const sep = Math.max(dir.lastIndexOf("\\"), dir.lastIndexOf("/"));
    const hd = sep > 0 ? dir.slice(0, sep) : "";
    const tl = sep > 0 ? dir.slice(sep) : dir;
    const copyPathBtn = createCopyButton({ text: () => dir, label: "复制服务器文件夹路径", tip: "复制路径" });
    const pathBox = h("div", { class: "st-path" },
      h("span", { class: "st-path-ic", html: icon("folder") }),
      h("b", {},
        hd ? h("span", { class: "hd", text: hd }) : null,
        h("span", { class: "tl", text: tl || "—" }),
      ),
      copyPathBtn,
    );
    if (dir) setTip(pathBox, `${dir}\n${words().runTip}`);

    const isProxy = inst.kind === "proxy";
    const portText = String(isProxy ? (inst.connectPort || inst.port || "未生成") : (inst.port || 25565));
    const portEl = isProxy
      ? h("button", {
        type: "button",
        class: "st-port",
        "data-tip": "到「设置 → 代理配置」里改（Velocity 为 velocity.toml，Waterfall 为 config.yml）",
        "aria-label": `端口 ${portText}，前往代理配置`,
        onclick: () => ctx.run(() => shell.goTab("settings", "proxy")),
      }, h("b", { text: portText }), h("span", { html: icon("arrowRight") }))
      : h("button", {
        type: "button",
        class: "st-port",
        "data-tip": "在「常用」中修改端口",
        "aria-label": `端口 ${portText}，前往常用设置修改`,
        onclick: () => ctx.run(() => shell.goTab("settings", "common", { focus: "server-port" })),
      }, h("b", { text: portText }), h("span", { html: icon("arrowRight") }));

    javaBuildRowEl = h("div", { class: "st-r2" + (showBuild ? "" : " is-one") }, javaFieldEl, buildFieldEl);
    const leftCol = h("section", { class: "st-jv-col st-jv-left", "aria-label": "内存与 Java" },
      memWrapEl,
      javaBuildRowEl,
      h("div", { class: "st-r2" },
        h("div", { class: "st-jv-fld" },
          h("div", { class: "st-lb" }, h("span", { class: "st-lt", text: "服务器文件夹" })),
          pathBox,
        ),
        h("div", { class: "st-jv-fld" },
          h("div", { class: "st-lb" }, h("span", { class: "st-lt", text: "端口" })),
          portEl,
        ),
      ),
    );

    // 右栏：自定义 JVM 参数（B4-19）
    aikarBtnEl = h("button", {
      type: "button",
      class: "st-aik",
      onclick: () => {
        if (aikarBtnEl.classList.contains("is-has")) return;
        const keep = cur.args.filter(a => LOG4J_FIX.includes(a.t)).map(a => a.t);
        cur.args = [...aikarsFlags(cur.xmx), ...keep].map(t => ({ id: ++seqId, t }));
        rebuildArgRows();
        paintArgsUI();
      },
    });
    previewBtnEl = h("button", {
      type: "button",
      class: "k-btn-ico st-hb",
      "data-act": "preview",
      "aria-label": "查看实际启动参数",
      "data-tip": "实际启动参数",
      "aria-haspopup": "dialog",
      html: icon("doc"),
      onclick: openPreviewPopover,
    });
    clearBtnEl = h("button", {
      type: "button",
      class: "k-btn-ico st-hb",
      "data-act": "clear",
      "aria-label": "清空自定义 JVM 参数",
      html: icon("trash"),
      onclick: () => {
        if (clearBtnEl.getAttribute("aria-disabled") === "true") return;
        cur.args = cur.args.filter(a => LOG4J_FIX.includes(a.t));
        rebuildArgRows();
        paintArgsUI();
      },
    });
    argHeadEl = h("div", { class: "st-jh" },
      h("span", {
        class: "st-lt",
        text: "JVM 参数",
        "data-tip": "每行一项；-Xmx、-Xms 由左侧内存分配自动生成，无需在此填写",
      }),
      h("i", { class: "st-dot", "data-tip": "未保存" }),
      h("span", { class: "k-sp" }),
      aikarBtnEl,
      previewBtnEl,
      clearBtnEl,
    );

    listEl = h("div", { class: "st-jlist", role: "list" });
    listWrapEl = h("div", { class: "st-jlw" },
      listEl,
      h("div", { class: "st-jnone", text: "暂无自定义参数" }),
    );

    addInpEl = h("input", {
      type: "text",
      class: "st-in",
      value: cur.form,
      placeholder: "如 -XX:+UseG1GC",
      autocomplete: "off",
      spellcheck: "false",
      "aria-label": "添加 JVM 参数",
    });
    addMsgEl = h("span", { class: "st-msg" });
    addBtnEl = h("button", {
      type: "button",
      class: "k-btn-ico st-jadd-btn",
      "aria-label": "添加参数",
      html: icon("plus"),
      onclick: addArgsFromBox,
    });
    addWrapEl = h("label", { class: "st-iw is-mono st-jadd" }, addInpEl, addMsgEl, addBtnEl);
    addInpEl.addEventListener("input", () => {
      cur.form = addInpEl.value;
      paintJaddState();
      if (savebar) savebar.update();
    });
    addInpEl.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.isComposing) {
        e.preventDefault();
        addArgsFromBox();
      }
    });

    const rightCol = h("section", { class: "st-jv-col st-jv-right", "aria-label": "自定义 JVM 参数" },
      argHeadEl,
      listWrapEl,
      addWrapEl,
    );

    savebar = createSavebar({
      ctx,
      dirty: dirtyCount,
      why: whyInvalid,
      check: checkBeforeSave,
      save: saveAll,
      discard: discardAll,
    });

    const grid = h("div", { class: "st-jv-grid" }, leftCol, rightCol);
    rootEl = h("div", { class: "st-jv" }, grid, savebar.el);
    ctx.el.replaceChildren(rootEl);
    listScroll = attachVScroll({ wrap: listWrapEl, list: listEl });

    rebuildArgRows();
    paintJaddState();
    paintJava();
    paintBuild();
    paintArgsUI();
    paintSaveNote();
    savebar.update();

    const curJava = findJava(cur.javaKey);
    if (curJava) ctx.run(() => maybeCheckJava(curJava));
  }

  // ---- 后台异步获取构建列表（三.6：不阻塞首屏本地设置渲染） ----
  async function loadBuildsAsync() {
    if (!supportsBuild(inst)) return;
    buildsLoading = true;
    buildsErr = "";
    paintBuild();
    try {
      const bRes = await ctx.api.get(`/api/builds?core=${encodeURIComponent(inst.core)}&mc=${encodeURIComponent(inst.mc)}`);
      builds = normBuilds(bRes, inst.build, inst.core);
      base.build = fullBuildOf(inst.core, base.build, builds);
      cur.build = fullBuildOf(inst.core, cur.build, builds);
      buildsLoading = false;
      buildsErr = "";
      if (!builds.length) {
        if (buildFieldEl) buildFieldEl.hidden = true;
        if (javaBuildRowEl) javaBuildRowEl.classList.add("is-one");
      } else {
        if (buildFieldEl) buildFieldEl.hidden = false;
        if (javaBuildRowEl) javaBuildRowEl.classList.remove("is-one");
        // 没记构建号的（接管来的、从改了名的 jar 认来的）不拿第一项充当「当前使用」：那样选最新的一项不算改动，存不了，
        // 也就没法靠选构建把核心重新装一遍。留空显示「未指定」，选了哪一项都算改动
      }
      paintBuild();
      paintSaveNote();
      if (savebar) savebar.update();
    } catch (e) {
      if (isLeft(e)) return;
      buildsLoading = false;
      buildsErr = (e && e.message) || "无法加载构建列表";
      paintBuild();
    }
  }

  // ---- 初次加载（三.6：先等本地 memcap/javas 立刻画页面，构建列表后台补齐） ----
  async function load() {
    ctx.el.replaceChildren(h("div", { class: "st-state" }, skeletonRows({ count: 6, widths: [70, 56, 64, 48, 60, 44] })));
    try {
      const [mcRes, jvRes] = await Promise.all([
        ctx.api.get(`/api/memcap?inst=${encName}`),
        ctx.api.get("/api/javas"),
      ]);
      if (mcRes && typeof mcRes === "object") memCap = mcRes;
      if (jvRes && typeof jvRes === "object") javasResp = jvRes;
      builds = [];
      buildsLoading = supportsBuild(inst);
      buildsErr = "";
      javaOptions = buildJavaOptions(inst, javasResp);

      const initXmx = Math.max(512, Number(inst && inst.xmxMb) || 4096);
      const initJavaKey = pickInitialJavaKey(inst, javaOptions);
      const initBuild = String((inst && inst.build) || "").trim();
      const initArgs = Array.isArray(inst && inst.extraJvm) ? inst.extraJvm.map(String) : [];

      base = { xmx: initXmx, javaKey: initJavaKey, build: initBuild, args: initArgs.slice() };
      cur = { xmx: initXmx, javaKey: initJavaKey, build: initBuild, args: initArgs.map(t => ({ id: ++seqId, t })), form: "" };
      renderPage();
      if (supportsBuild(inst)) ctx.run(loadBuildsAsync);
    } catch (e) {
      if (isLeft(e)) return;
      const node = errorState("无法加载启动与内存设置", e, { onRetry: () => ctx.run(load) });
      if (node) ctx.el.replaceChildren(h("div", { class: "st-state" }, node));
    }
  }

  await load();

  return {
    reinstallTargetDirty() {
      const f = dirtyFlags();
      return f.java || f.build;
    },
    onInstUpdate(nextInst, nextLocal, nextManage) {
      const prevStatus = inst ? inst.status : "";
      inst = nextInst;
      local = nextLocal;
      canManage = typeof nextManage === "boolean"
        ? nextManage
        : (typeof shell.canManage === "function" ? shell.canManage() : nextLocal);
      if (!rootEl) return;
      if ((inst && inst.status) !== prevStatus) {
        if (!isLive()) pendingRestart = false;
        paintBuild();
        paintSaveNote();
        if (savebar) savebar.update();
        ctx.run(async () => {
          try {
            const mcRes = await ctx.api.get(`/api/memcap?inst=${encName}`);
            if (mcRes && typeof mcRes === "object") {
              memCap = mcRes;
              if (memGrid) memGrid.setMemInfo(memCap);
            }
          } catch { /* 静默忽略内存上限后台刷新失败 */ }
        });
      }
    },
    destroy() {
      closePop({ instant: true });
      closeMenu({ instant: true });
      hideTip();
      if (memGrid) { memGrid.destroy(); memGrid = null; }
      if (listScroll) { listScroll.destroy(); listScroll = null; }
      if (savebar) { savebar.destroy(); savebar = null; }
    },
  };
}
