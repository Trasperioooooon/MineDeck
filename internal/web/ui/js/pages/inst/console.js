// 服务器详情页 · 控制台标签（design-system/redesign/detail.html、B4-04）。
// - 实时 SSE：GET /api/instances/{name}/console?expand=1，\x01 前缀行按补全省略堆栈淡色渲染；
// - 工具栏：Aa 字号与编码浮层（PUT .../settings consoleEncoding）、复制全部、导出 TXT（GET .../console/text?download=1）、
//   打开日志与崩溃报告文件夹、自动滚动开关、实时过滤框（Esc 清空）；
// - 终端内本地诊断横幅（GET .../diag，页头已有启动失败提示时过滤 start-failed；javaBroken 给「重新下载 Java」，coreBroken 给「重新安装核心」）；
// - 命令行（停服灰掉不能输入，支持 Tab/上下键命令与在线玩家补全、历史翻页、T / / 全局聚焦）。

import { ApiError, isLeft, streamURL } from "../../core/api.js";
import { h, language, msgText, tr, viewH, viewW, zoomK } from "../../core/dom.js";
import { env, localOnly } from "../../core/env.js";
import { ms, play, reduced } from "../../core/motion.js";
import { copyText } from "../../kit/copy.js";
import { createField } from "../../kit/field.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { createStepper } from "../../kit/stepper.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { copyLogSelection, readStorage, rememberLogPosition, setLogText, writeStorage } from "../../parts/inst-util.js";
import { openReinstallCoreDialog, reinstallWhyOf } from "../../parts/reinstall-core-dialog.js";
import { createCaseBanner } from "./console-case.js";

const FS_KEY = "amh_console_fs";
const HIST_KEY_PREFIX = "amh_console_hist_";
const MAX_LINES = 50000;
const TRACK_NAME = "[^\\s<>\\[\\]]{1,16}";
// 时间后面的毫秒：NeoForge 加载阶段的行才有（[11:51:02.264]），同后端 internal/mclog 的几条前缀
const LOG_PREFIX_RE = /^\[\d{2}:\d{2}:\d{2}(?:\.\d{3})?(?: [A-Z]+|\] \[[^\]]+\/[A-Z]+(?:\] \[[^\]]*)?)\]: (.*)$/;
const BODY_JOIN_RE = new RegExp(`^(${TRACK_NAME})(?: \\(formerly known as ${TRACK_NAME}\\))? joined the game$`);
const BODY_LOGIN_RE = new RegExp(`^(${TRACK_NAME})\\[[^\\]]*\\] logged in with entity id \\d+ at \\(.*\\)$`);
const BODY_LEFT_RE = new RegExp(`^(${TRACK_NAME}) left the game$`);
const BODY_LOST_RE = new RegExp(`^(${TRACK_NAME}) lost connection: .*$`);
const REPLAY_SETTLE_MS = 100;
const COMMON_CMDS = [
  "say ", "tell ", "op ", "deop ", "kick ", "ban ", "ban-ip ", "pardon ",
  "tp ", "give ", "gamemode ", "defaultgamemode ", "difficulty ",
  "time set day", "time set night", "weather clear", "weather rain",
  "whitelist ", "gamerule ", "kill ", "xp ", "effect ", "title ",
  "setworldspawn", "list", "save-all", "save-off", "save-on", "seed", "reload", "stop",
];
const PLAYER_CMDS = new Set([
  "op", "deop", "kick", "ban", "ban-ip", "pardon", "tp", "kill", "give",
  "gamemode", "xp", "effect", "tell", "title",
]);
const WL_SUB = ["add", "remove", "on", "off", "list", "reload"];

function lineClass(line) {
  if (line.startsWith(">") || line.startsWith("[MineDeck]")) return "cmd-echo";
  if (/ERROR|SEVERE|FATAL|Exception|^\tat |^Caused by/.test(line)) return "lv-err";
  if (/WARN/.test(line)) return "lv-warn";
  return "";
}

function makeLineEl(item) {
  const el = document.createElement("div");
  el.className = item.expanded ? "in-ln lv-err xp" : ("in-ln " + lineClass(item.text)).trim();
  if (item.expanded) el.setAttribute("data-tip", tr("console.expanded", "已按外层异常堆栈补全省略帧"));
  setLogText(el, item.text, item.display ?? item.text);
  return el;
}

function loadCmdHistory(name) {
  try {
    const raw = localStorage.getItem(HIST_KEY_PREFIX + name);
    if (!raw) return [];
    const arr = JSON.parse(raw);
    if (!Array.isArray(arr)) return [];
    return arr.filter(x => typeof x === "string" && x.trim()).slice(0, 50);
  } catch {
    return [];
  }
}

function saveCmdHistory(name, list) {
  try {
    localStorage.setItem(HIST_KEY_PREFIX + name, JSON.stringify(list.slice(0, 50)));
  } catch {
    // 忽略隐私模式或配额异常
  }
}

export function mountConsole(ctx, shell) {
  const instName = shell.name;
  const encName = encodeURIComponent(instName);
  let inst = shell.getInst();
  let local = shell.isLocal();
  let canManage = typeof shell.canManage === "function" ? shell.canManage() : local;
  let aiConfigured = false;
  const onlinePlayers = new Map(); // 小写名 → 补全显示名
  let playerChanges = null; // 取在线名单期间收到的实时进出记录

  let fontSize = Math.min(22, Math.max(9, Number(readStorage(FS_KEY, "12.5")) || 12.5));
  let encoding = (inst && inst.consoleEncoding) || "auto";
  let autoScroll = true;
  let filterQ = "";
  // 过滤、复制、行分类和玩家事件只读 text。display 仅供渲染。
  const lines = [];
  const translate = language && language.lang !== "zh-CN";
  const byIndex = new Map();
  const updates = new Set();
  let streamIndex = 0;
  let visibleCount = 0;
  let pendingRaw = [];
  let flushRaf = 0;
  let replaceHistory = false;
  let restoreTop = null;
  let programScrollTop = null;
  const hist = loadCmdHistory(instName);
  let hi = -1;
  let draft = "";
  let sugg = [];
  let si = -1;

  let diagData = null;
  let diagOpen = false;
  let diagClosed = false;
  let diagVScroll = null;

  let cpop = null;
  let cpopSeg = null;
  let cpopCloseTimer = 0;

  // ---- 工具栏 ----
  const aaBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": tr("console.font", "字号和编码"),
    "aria-expanded": "false",
    "data-tip": tr("console.fontTip", "字号和编码"),
    html: icon("textSize"),
  });
  const copyBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": tr("console.copyTip", "复制全部日志"),
    "data-tip": tr("console.copy", "复制全部"),
    html: icon("copy"),
    onclick: () => {
      const full = lines.map(x => x.text).join("\n");
      copyText(full, { trigger: copyBtn });
    },
  });
  const exportBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": tr("console.exportTip", "导出为 TXT"),
    "data-tip": tr("console.export", "导出为 TXT"),
    html: icon("download"),
    onclick: () => {
      const a = h("a", {
        href: streamURL(`/api/instances/${encName}/console/text?download=1`),
        download: `${instName}-console.txt`,
      });
      document.body.appendChild(a);
      a.click();
      a.remove();
    },
  });

  function openSubDir(sub) {
    return ctx.run(async () => {
      try {
        await ctx.api.post(`/api/instances/${encName}/opendir?sub=${encodeURIComponent(sub)}`);
      } catch (e) {
        if (isLeft(e)) throw e;
        toastErr(tr("console.folderFailed", "无法打开文件夹"), e);
      }
    });
  }

  // 打开崩溃报告、日志文件夹：Linux 上打不开服务器上的文件夹，两颗都不出（作者 12-16 定）
  const crashDirBtn = (inst && inst.kind === "proxy") || env.isLinux
    ? null
    : h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": tr("console.crashTip", "打开崩溃报告文件夹"),
        "data-tip": tr("console.crash", "打开崩溃报告文件夹"),
        html: icon("warn"),
        onclick: () => openSubDir("crash-reports"),
      });
  const logsDirBtn = env.isLinux ? null : h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": tr("console.logsTip", "打开日志文件夹"),
    "data-tip": tr("console.logs", "打开日志文件夹"),
    html: icon("folder"),
    onclick: () => openSubDir("logs"),
  });

  function syncLocalButtons() {
    // 回 401 再登录时，这一页可能先于程序信息装上、照 Windows 画了这两颗：知道是 Linux 以后（轮询到状态时）在这里拿掉
    if (env.isLinux) {
      if (crashDirBtn) crashDirBtn.remove();
      if (logsDirBtn) logsDirBtn.remove();
      return;
    }
    const why = local ? "" : tr("console.local", "仅支持在运行 MineDeck 的电脑上打开文件夹");
    if (crashDirBtn) setHold(crashDirBtn, why);
    if (logsDirBtn) setHold(logsDirBtn, why);
  }
  syncLocalButtons();

  const autoSw = createSwitch({
    label: tr("console.scroll", "自动滚动"),
    checked: autoScroll,
    className: "in-ctb-sw",
    onChange: on => {
      autoScroll = on;
      restoreTop = null;
      if (autoScroll) stickBottom();
    },
  });

  const searchField = createField({
    variant: "search",
    placeholder: tr("console.filter", "过滤日志"),
    ariaLabel: tr("console.filterAria", "过滤控制台日志"),
    tip: tr("console.placeholder", "如 ERROR / 玩家名"),
    debounce: 0,
    onInput: val => {
      filterQ = val;
      applyFilter();
    },
    onClear: () => {
      filterQ = "";
      applyFilter();
    },
  });
  searchField.el.classList.add("in-cs");
  const clear = searchField.el.querySelector(".k-search-clear");
  clear.setAttribute("aria-label", tr("home.clear", "清空搜索"));
  setTip(clear, tr("home.clearTip", "清空"));
  searchField.input.addEventListener("keydown", e => {
    if (e.isComposing || e.keyCode === 229) return; // 输入法正在组字：Esc 是取消候选字，不是清空搜索框
    if (e.key === "Escape" && searchField.value) {
      e.preventDefault();
      e.stopPropagation();
      searchField.setValue("");
      filterQ = "";
      applyFilter();
    }
  });

  const toolbar = h("div", { class: "in-ctb" },
    aaBtn,
    copyBtn,
    exportBtn,
    h("span", { class: "in-ctb-sep", "aria-hidden": "true" }),
    crashDirBtn,
    logsDirBtn,
    autoSw.el,
    h("span", { class: "k-sp" }),
    searchField.el,
  );

  // ---- 终端 ----
  const diagSlot = h("div", { class: "in-dg-slot" });
  const caseSlot = h("div", { class: "in-dg-slot" });
  const caseBanner = createCaseBanner(ctx, {
    name: instName,
    slot: caseSlot,
    blocked: () => !!diagSlot.firstChild,
    running: () => !!inst && inst.status === "running",
    onPaint: () => stickBottom(),
  });
  const filler = h("span", { class: "in-ofill", "aria-hidden": "true" });
  // 中文界面的日志就是原文，复制不用接管。
  const outEl = h("div", { class: "in-out", role: "log", "aria-live": "off", oncopy: translate ? copyLogSelection : null }, filler);
  outEl.style.fontSize = `${fontSize}px`;
  const nomatchEl = h("div", { class: "in-nomatch", hidden: true });
  const olw = h("div", { class: "in-olw" }, outEl, nomatchEl);
  const vscroll = attachVScroll({ wrap: olw, list: outEl });

  const cmdInput = h("input", {
    type: "text",
    autocomplete: "off",
    spellcheck: "false",
    "aria-label": tr("console.command", "控制台命令输入框"),
  });
  const sendBtn = h("button", {
    type: "button",
    class: "in-snd",
    "aria-label": tr("console.sendTip", "发送命令"),
    "data-tip": tr("console.send", "发送"),
    html: icon("arrowRight"),
  });
  const cinBar = h("div", { class: "in-cin" },
    h("b", { text: ">" }),
    cmdInput,
    sendBtn,
  );
  const sgBox = h("div", { class: "in-sg", role: "listbox", hidden: true });

  const term = h("div", { class: "in-term" }, diagSlot, caseSlot, olw, cinBar, sgBox);
  const root = h("div", { class: "in-con" }, toolbar, term);
  ctx.el.replaceChildren(root);

  function stickBottom() {
    if (!outEl.isConnected) return;
    if (autoScroll || restoreTop !== null) {
      outEl.scrollTop = autoScroll ? outEl.scrollHeight : restoreTop;
      // 浏览器延后派发 scroll。分批回放还不够一屏时，位置会暂时被限制为 0。
      programScrollTop = outEl.scrollTop;
      if (autoScroll || programScrollTop >= restoreTop) restoreTop = null;
    }
    vscroll.paint();
  }

  ctx.on(outEl, "scroll", () => {
    if (outEl.scrollTop === programScrollTop) return;
    programScrollTop = restoreTop = null;
    const dist = outEl.scrollHeight - outEl.scrollTop - outEl.clientHeight;
    if (dist > 24 && autoScroll) {
      autoScroll = false;
      autoSw.setChecked(false, { silent: true });
    } else if (dist <= 24 && !autoScroll) {
      autoScroll = true;
      autoSw.setChecked(true, { silent: true });
    }
  });

  function extractLogBody(text) {
    const clean = String(text || "").replace(/\x1b\[[0-?]*[ -/]*[@-~]|\x1b[@-Z\\-_]|§.?/g, "");
    const m = LOG_PREFIX_RE.exec(clean);
    return m ? m[1] : "";
  }

  function updatePlayersFromLine(text) {
    const body = extractLogBody(text);
    if (!body) return false;
    const jm = BODY_JOIN_RE.exec(body) || BODY_LOGIN_RE.exec(body);
    const p = (jm || BODY_LEFT_RE.exec(body) || BODY_LOST_RE.exec(body))?.[1];
    if (!p) return false;
    const key = p.toLowerCase();
    playerChanges?.set(key, jm ? p : null);
    if (!jm) return onlinePlayers.delete(key);
    if (onlinePlayers.has(key)) return false;
    onlinePlayers.set(key, p);
    return true;
  }

  function applyFilter() {
    const q = filterQ.trim().toLowerCase();
    visibleCount = 0;
    for (let i = 0; i < lines.length; i++) {
      const item = lines[i];
      const ok = !q || item.text.toLowerCase().includes(q);
      item.el.hidden = !ok;
      if (ok) visibleCount++;
    }
    if (q && visibleCount === 0) {
      nomatchEl.textContent = tr("console.noMatch", "没有包含「{query}」的日志", { query: filterQ.trim() });
      nomatchEl.hidden = false;
    } else {
      nomatchEl.hidden = true;
    }
    stickBottom();
  }

  function flushPendingLines() {
    flushRaf = 0;
    if ((!pendingRaw.length && !updates.size && !replaceHistory) || !outEl.isConnected) {
      pendingRaw.length = 0;
      return;
    }
    if (replaceHistory) {
      if (!autoScroll) restoreTop = outEl.scrollTop;
      lines.length = 0;
      visibleCount = 0;
    }
    const over = Math.max(0, lines.length + pendingRaw.length - MAX_LINES);
    const restore = !autoScroll && restoreTop === null && (updates.size || over)
      ? rememberLogPosition(outEl, lines.slice(0, over).map(x => x.el)) : null;
    for (const item of updates) setLogText(item.el, item.text, item.display);
    updates.clear();
    const batch = pendingRaw;
    pendingRaw = [];
    const q = filterQ.trim().toLowerCase();
    const frag = document.createDocumentFragment();
    let playersChanged = false;

    for (let i = 0; i < batch.length; i++) {
      const item = batch[i];
      item.el = makeLineEl(item);
      const ok = !q || item.text.toLowerCase().includes(q);
      if (!ok) item.el.hidden = true;
      else visibleCount++;
      lines.push(item);
      frag.appendChild(item.el);
      if (item.live && updatePlayersFromLine(item.text)) playersChanged = true;
    }

    if (lines.length > MAX_LINES) {
      const dropped = lines.splice(0, lines.length - MAX_LINES);
      for (let i = 0; i < dropped.length; i++) {
        if (!dropped[i].el.hidden) visibleCount = Math.max(0, visibleCount - 1);
        byIndex.delete(dropped[i].index);
        dropped[i].el.remove();
      }
    }

    if (replaceHistory) {
      outEl.replaceChildren(filler, frag);
      replaceHistory = false;
    } else outEl.appendChild(frag);
    if (q && visibleCount === 0) {
      nomatchEl.textContent = tr("console.noMatch", "没有包含「{query}」的日志", { query: filterQ.trim() });
      nomatchEl.hidden = false;
    } else {
      nomatchEl.hidden = true;
    }
    if (restore) {
      restore();
      programScrollTop = outEl.scrollTop;
    }
    stickBottom();
    if (playersChanged && document.activeElement === cmdInput) updateSugg();
  }

  // 只给本次 SSE 连接的默认事件编号。前端追加的 Java 检查结果不占用序号。
  function pushLine(raw, live = false, index = null, display) {
    const expanded = raw.charCodeAt(0) === 1;
    const item = { text: expanded ? raw.slice(1) : raw, expanded, live, index, display };
    if (translate && index !== null) byIndex.set(index, item);
    pendingRaw.push(item);
    if (!flushRaf) flushRaf = requestAnimationFrame(flushPendingLines);
  }

  function lineMessage(data) {
    const item = byIndex.get(data?.index);
    if (!item || !data.msg) return;
    const display = msgText(data.msg, item.text);
    if ((item.display ?? item.text) === display) return;
    item.display = display;
    // 同帧抵达时只建一次节点。晚到的消息按帧合并，就地改字并一次性恢复阅读位置。
    if (item.el) {
      updates.add(item);
      if (!flushRaf) flushRaf = requestAnimationFrame(flushPendingLines);
    }
  }

  // 命令输入框必须保持单行。只有完整译文放不下时才用短版，占位文字不参与命令解析。
  const measure = translate ? document.createElement("canvas").getContext("2d") : null;
  function fitCommandHint() {
    const stopped = cmdInput.disabled;
    const full = stopped ? tr("console.stopped", "开服后才能发命令") : tr("console.example", "如 op 玩家名 / say 大家好");
    let compact = false;
    if (measure && cmdInput.clientWidth) {
      const style = getComputedStyle(cmdInput);
      measure.font = style.fontWeight + " " + style.fontSize + " " + style.fontFamily;
      compact = measure.measureText(full).width > cmdInput.clientWidth;
    }
    cmdInput.placeholder = !compact ? full : stopped
      ? tr("console.stoppedShort", "开服后才能发命令")
      : tr("console.exampleShort", "如 op 玩家名 / say 大家好");
    cinBar.setAttribute("data-tip", stopped ? (compact ? full : "") : tr("console.shortcut", "无补全候选：上下键切换历史 · 回车发送\n有补全候选：上下键选择 · Tab 补全 · Esc 关闭 · 选中后回车应用，未选中回车仍发送\n按 T 或 / 聚焦"));
  }

  function syncStoppedState() {
    const stopped = !inst || inst.status === "stopped";
    cinBar.classList.toggle("is-off", stopped);
    cmdInput.disabled = stopped;
    sendBtn.disabled = stopped;
    fitCommandHint();
    if (stopped) closeSugg();
  }
  syncStoppedState();

  // ---- 诊断横幅 ----
  let javaRedlBusy = false;
  let jbBtn = null;
  let rcBtn = null; // 核心文件缺失或已损坏（core-broken）时横幅上的「重新安装核心」，同「···」里那一项（B5-34）

  function syncJbBtn() {
    if (jbBtn) setHold(jbBtn, canManage ? "" : localOnly("reinstallJava"));
  }

  function syncRcBtn() {
    if (rcBtn) setHold(rcBtn, reinstallWhyOf(inst));
  }

  async function redownloadBrokenJava(major, btn) {
    if (javaRedlBusy || !major) return;
    javaRedlBusy = true;
    const setBtn = (ic, txt) => {
      btn.disabled = true;
      btn.classList.add("is-busy");
      btn.replaceChildren(h("span", { html: icon(ic, ic === "spinner" ? "k-spin" : "") }).firstElementChild, document.createTextNode(txt));
    };
    setBtn("spinner", tr("console.javaDownloading", "正在重新下载…"));
    try {
      const res = await ctx.api.post("/api/javas/redownload", { major });
      const tid = res && res.taskId;
      if (!tid) throw Object.assign(new Error(tr("console.noTaskId", "未返回任务编号")), { safeSummary: true });
      for (;;) {
        const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(tid)}`);
        if (snap && Array.isArray(snap.steps) && snap.steps[1] && snap.steps[1].status === "running") {
          setBtn("spinner", tr("console.javaChecking", "正在检查…"));
        }
        if (snap && snap.ended) {
          if (snap.error) throw new ApiError({ raw: snap.error, fields: { errorMsg: snap.errorMsg } });
          break;
        }
        await ctx.wait(new Promise(r => setTimeout(r, 400)));
      }
      javaRedlBusy = false;
      diagClosed = true;
      renderDiag();
      // 这一行是界面生成的。与服务器发来的行一样，筛选和复制保留原文。
      pushLine(`[MineDeck] Java ${major} 已重新下载并通过检查，现可启动服务器`, false, null,
        tr("console.javaReady", "[MineDeck] Java {major} 已重新下载并通过检查，现可启动服务器", { major: String(major) }));
      shell.refreshNoWait();
    } catch (e) {
      javaRedlBusy = false;
      if (isLeft(e)) return;
      toastErr(tr("console.javaFailed", "重新下载 Java {major} 失败", { major: String(major) }), e);
      if (btn.isConnected) {
        btn.disabled = false;
        btn.classList.remove("is-busy");
        btn.replaceChildren(h("span", { html: icon("download") }).firstElementChild, document.createTextNode(tr("console.downloadJava", "重新下载 Java {major}", { major: String(major) })));
      }
    }
  }

  function renderDiag() {
    if (diagVScroll) { diagVScroll.destroy(); diagVScroll = null; }
    diagSlot.replaceChildren();
    jbBtn = null;
    rcBtn = null;
    if (diagClosed || !diagData || !Array.isArray(diagData.findings)) { caseBanner.paint(); return; }
    const hideStartFailed = inst && inst.status === "stopped" && !!inst.lastStartError;
    const findings = diagData.findings.filter(f => !(hideStartFailed && f && (f.rule === "start-failed" || f.id === "start-failed")));
    if (!findings.length) { caseBanner.paint(); return; }

    const top = findings[0];
    const allWarn = findings.every(f => f.severity === "warn" || f.warn);
    const n = findings.length;
    const jbFinding = findings.find(f => f && f.javaBroken && Number(f.javaBroken.major) > 0);
    const jbMajor = jbFinding ? Number(jbFinding.javaBroken.major) : 0;

    const dg = h("div", {
      class: "in-dg" + (allWarn ? " is-warn" : "") + (diagOpen ? " is-open" : ""),
      role: "status",
    });

    const titleEl = h("div", { class: "in-dgt" },
      h("b", { text: msgText(top.titleMsg, top.title) || tr("console.abnormal", "检测到异常") }),
      h("span", { text: msgText(top.summaryMsg, top.summary) || "" }),
    );

    const toggleExpand = () => {
      const from = titleEl.offsetHeight;
      for (const a of titleEl.getAnimations()) a.cancel(); // 连着点时从眼下的高度接着走
      diagOpen = !diagOpen;
      dg.classList.toggle("is-open", diagOpen);
      // 外语的摘要可以占几行，展开后不再显示。文字区和下面的详情一起过渡，横幅不会先缩一截再展开。中文前后一样高。
      const to = titleEl.offsetHeight;
      if (to !== from) play(titleEl, [{ height: from + "px" }, { height: to + "px" }], { dur: "--dur-slide", ease: "--ease-slide" });
      moreBtn.setAttribute("aria-expanded", String(diagOpen));
      if (diagOpen && diagVScroll) diagVScroll.paint();
      stickBottom();
    };

    const moreBtn = h("button", {
      type: "button",
      class: "in-dgm",
      "aria-expanded": String(diagOpen),
      "data-tip": tr("console.details", "查看详情与修复建议"),
      onclick: toggleExpand,
    }, document.createTextNode(tr("console.fixes", "修复建议")), h("span", { html: icon("chevronDown") }).firstElementChild);

    jbBtn = null;
    if (jbMajor > 0) {
      jbBtn = h("button", {
        type: "button",
        class: "in-dga in-dgj",
        onclick: () => ctx.run(() => redownloadBrokenJava(jbMajor, jbBtn)),
      }, h("span", { html: icon("download") }).firstElementChild, document.createTextNode(tr("console.downloadJava", "重新下载 Java {major}", { major: String(jbMajor) })));
      syncJbBtn();
    }

    // 核心文件缺失或已损坏：直接给「重新安装核心」，点了同「···」里那一项（先弹确认框；没停时照灰着的规矩弹原因）
    rcBtn = findings.some(f => f && f.coreBroken)
      ? h("button", {
          type: "button",
          class: "in-dga in-dgj in-dgr",
          onclick: () => ctx.run(() => openReinstallCoreDialog(ctx, inst)),
        }, h("span", { html: icon("refresh") }).firstElementChild, document.createTextNode(tr("console.reinstall", "重新安装核心")))
      : null;
    syncRcBtn();

    const head = h("div", { class: "in-dgh" },
      h("span", { class: "in-dgi", "data-tip": tr("console.localRules", "由本地规则离线分析，未联网"), html: icon("warn") }),
      titleEl,
      n > 1 ? h("button", {
        type: "button",
        class: "in-dgk",
        "data-tip": tr("console.issues", "共检测到 {count} 个问题", { count: n }),
        text: tr("console.moreIssues", "+{remaining}", { remaining: n - 1 }),
        onclick: toggleExpand,
      }) : null,
      moreBtn,
      jbBtn,
      rcBtn,
      aiConfigured ? h("button", {
        type: "button",
        class: "in-dga",
        onclick: () => {
          if (ctx.shell && typeof ctx.shell.analyze === "function") {
            ctx.shell.analyze(instName);
          }
        },
      }, h("span", { html: icon("sparkle") }).firstElementChild, document.createTextNode(tr("console.ai", "让 AI 分析"))) : null,
      h("button", {
        type: "button",
        class: "in-dgx",
        "aria-label": tr("console.ignore", "忽略本次提示"),
        "data-tip": tr("console.ignoreTip", "忽略本次提示"),
        html: icon("x"),
        onclick: () => {
          diagClosed = true;
          renderDiag();
          stickBottom();
        },
      }),
    );

    const listEl = h("div", { class: "in-dgb-list" });
    findings.forEach((f, idx) => {
      const fNode = h("div", { class: "in-dgf" },
        idx > 0 ? h("div", { class: "in-dgf-t" },
          h("span", { text: msgText(f.titleMsg, f.title) || "" }),
          (f.severity === "warn" || f.warn) ? h("span", { class: "in-dgf-tag", text: tr("console.notice", "提醒") }) : null,
        ) : null,
        h("div", { text: msgText(f.summaryMsg, f.summary) || "" }),
        Array.isArray(f.details) && f.details.length
          ? h("ul", null, ...f.details.map((d, i) => h("li", { text: msgText(f.detailsMsg?.[i], d) })))
          : null,
        Array.isArray(f.fixes) && f.fixes.length ? h("div", { class: "in-dgf-fx", text: tr("console.steps", "修复步骤") }) : null,
        Array.isArray(f.fixes) && f.fixes.length
          ? h("ol", null, ...f.fixes.map((d, i) => h("li", { text: msgText(f.fixesMsg?.[i], d) })))
          : null,
        Array.isArray(f.evidence) && f.evidence.length
          ? h("pre", { text: f.evidence.join("\n") })
          : null,
      );
      listEl.appendChild(fNode);
    });

    const dgb = h("div", { class: "in-dgb" }, listEl);
    const dgc = h("div", { class: "in-dgc" }, dgb);
    dg.append(head, dgc);
    diagSlot.appendChild(dg);
    diagVScroll = attachVScroll({ wrap: dgb, list: listEl });
    caseBanner.paint();
  }

  // ---- 字号与编码浮层 ----
  function closeCpop({ instant = false } = {}) {
    if (!cpop) return;
    const m = cpop;
    cpop = null;
    clearTimeout(cpopCloseTimer);
    if (cpopSeg) { cpopSeg.destroy(); cpopSeg = null; }
    aaBtn.classList.remove("is-open");
    aaBtn.setAttribute("aria-expanded", "false");
    if (instant || reduced()) {
      m.remove();
    } else {
      m.classList.remove("is-enter");
      m.classList.add("is-leave");
      cpopCloseTimer = setTimeout(() => m.remove(), ms("--dur-out") || 90);
    }
  }

  function openCpop() {
    if (cpop) { closeCpop(); return; }
    const stp = createStepper({
      value: Math.round(fontSize),
      min: 9,
      max: 22,
      step: 1,
      label: tr("console.fontSizeLabel", "控制台字号"),
      minusTip: translate ? tr("console.smaller", "减少控制台字号") : undefined,
      plusTip: translate ? tr("console.larger", "增加控制台字号") : undefined,
      hint: ({ min, max }) => tr("console.sizeRange", "请输入 {min}～{max} 之间的整数", { min, max }),
      format: v => `${v} px`,
      onChange: v => {
        labelSizeInput();
        fontSize = v;
        writeStorage(FS_KEY, String(v));
        outEl.style.fontSize = `${v}px`;
        stickBottom();
      },
    });
    // 步进器每次调整都会更新数值的提示，保持此处的读屏名称与提示一致。
    function labelSizeInput() {
      if (!translate) return;
      const value = stp.el.querySelector('[role="button"]');
      const label = tr("console.enterSize", "控制台字号，点击输入数值");
      value.setAttribute("aria-label", label);
      setTip(value, label);
    }
    labelSizeInput();
    stp.el.classList.add("in-cpop-ctrl");

    cpopSeg = createSeg({
      options: [
        { value: "auto", label: tr("console.autoEncoding", "自动") },
        { value: "utf-8", label: "UTF-8" },
        { value: "gbk", label: "GBK" },
      ],
      value: encoding,
      label: tr("console.encodingLabel", "控制台编码"),
      onChange: v => {
        encoding = v;
        ctx.run(async () => {
          try {
            await ctx.api.put(`/api/instances/${encName}/settings`, { consoleEncoding: v });
            toast(tr("console.encodingSaved", "已保存编码设置，对后续输出生效"));
            shell.refreshNoWait();
          } catch (e) {
            if (isLeft(e)) throw e;
            toastErr(tr("console.encodingFailed", "无法保存编码设置"), e);
          }
        });
      },
    });
    cpopSeg.el.classList.add("in-cpop-ctrl");
    cpopSeg.el.setAttribute("data-tip", tr("console.encodingTip", "保存至当前服务器设置，对后续输出生效；中文乱码时可切换为 GBK"));

    cpop = h("div", {
      class: "in-cpop" + (reduced() ? "" : " is-enter"),
      role: "dialog",
      "aria-label": tr("console.font", "字号和编码"),
    },
      h("div", { class: "in-cpop-r" }, h("span", { text: tr("console.fontSize", "字号") }), stp.el),
      h("div", { class: "in-cpop-r" }, h("span", { text: tr("console.encoding", "编码") }), cpopSeg.el),
    );
    document.body.appendChild(cpop);

    const k = zoomK();
    const r = aaBtn.getBoundingClientRect();
    const w = cpop.offsetWidth || 296;
    const left = Math.min(Math.max(8, Math.round(r.left / k)), Math.max(8, viewW() - w - 8));
    // 下面放不下（手机横着时）就往上收，整块留在屏幕里
    const top = Math.min(Math.round(r.bottom / k + 6), Math.max(8, viewH() - cpop.offsetHeight - 8));
    cpop.style.left = `${left}px`;
    cpop.style.top = `${top}px`;
    aaBtn.classList.add("is-open");
    aaBtn.setAttribute("aria-expanded", "true");
    cpopSeg.place(false);
  }

  aaBtn.addEventListener("click", e => {
    e.stopPropagation();
    openCpop();
  });

  // ---- 自动补全与发命令 ----
  function computeSugg(val) {
    if (!val) return [];
    const words = val.split(/\s+/).filter(Boolean);
    const trailing = /\s$/.test(val);
    const first = (words[0] || "").toLowerCase();
    const lastSpace = val.lastIndexOf(" ");
    const head = val.slice(0, lastSpace + 1);
    const token = val.slice(lastSpace + 1).toLowerCase();
    const matchPlayers = t => [...onlinePlayers.values()]
      .filter(n => n.toLowerCase().startsWith(t))
      .slice(0, 8)
      .map(n => ({ label: n, insert: head + n }));

    if (words.length <= 1 && !trailing) {
      const p = val.toLowerCase();
      return COMMON_CMDS
        .filter(c => c.toLowerCase().startsWith(p) && c.trim().toLowerCase() !== p)
        .slice(0, 8)
        .map(c => ({ label: c.trim(), insert: c }));
    }
    if (first === "whitelist") {
      if (words.length === 1 || (words.length === 2 && !trailing)) {
        return WL_SUB.filter(s => s.startsWith(token)).map(s => ({ label: s, insert: head + s + " " }));
      }
      if (words[1] === "add" || words[1] === "remove") return matchPlayers(token);
      return [];
    }
    if (PLAYER_CMDS.has(first)) return matchPlayers(token);
    return [];
  }

  function renderSugg() {
    if (!sugg.length) {
      sgBox.hidden = true;
      sgBox.replaceChildren();
      return;
    }
    sgBox.hidden = false;
    sgBox.replaceChildren(...sugg.map((s, idx) => h("div", {
      class: "in-si" + (idx === si ? " is-sel" : ""),
      role: "option",
      "aria-selected": String(idx === si),
      text: s.label,
      onmousedown: e => {
        e.preventDefault();
        applySugg(idx);
      },
    })));
  }

  function closeSugg() {
    sugg = [];
    si = -1;
    renderSugg();
  }

  function updateSugg() {
    if (cmdInput.disabled) { closeSugg(); return; }
    sugg = computeSugg(cmdInput.value);
    si = -1;
    renderSugg();
  }

  function applySugg(idx) {
    const s = sugg[idx];
    if (!s) return;
    cmdInput.value = s.insert;
    cmdInput.focus();
    updateSugg();
  }

  async function sendCmd() {
    if (cmdInput.disabled) return;
    const v = cmdInput.value.trim();
    if (!v) return;
    cmdInput.value = "";
    closeSugg();
    if (hist[0] !== v) {
      hist.unshift(v);
      if (hist.length > 50) hist.length = 50;
      saveCmdHistory(instName, hist);
    }
    hi = -1;
    try {
      await ctx.api.post(`/api/instances/${encName}/command`, { cmd: v });
    } catch (e) {
      if (isLeft(e)) return;
      toastErr(tr("console.sendFailed", "无法发送命令"), e);
    }
  }

  cmdInput.addEventListener("input", updateSugg);
  cmdInput.addEventListener("blur", () => {
    ctx.timer(() => {
      if (document.activeElement !== cmdInput) closeSugg();
    }, 120);
  });
  sendBtn.addEventListener("click", () => {
    ctx.run(sendCmd);
    cmdInput.focus();
  });

  ctx.on(document, "click", e => {
    if (cpop && !cpop.contains(e.target) && !aaBtn.contains(e.target)) closeCpop();
  });

  ctx.on(document, "keydown", e => {
    if (e.key === "Escape" && cpop) {
      closeCpop();
      return;
    }
    const inCin = e.target === cmdInput;
    if (!inCin) {
      const typing = e.target instanceof Element && e.target.closest("input, textarea, [contenteditable]");
      const hasDialog = !!document.querySelector("#dialogs .k-mask:not(.is-leave)");
      if (!typing && !hasDialog && !e.ctrlKey && !e.metaKey && !e.altKey && (e.key === "t" || e.key === "T" || e.key === "/") && !cmdInput.disabled) {
        e.preventDefault();
        cmdInput.focus();
      }
      return;
    }
    if (e.isComposing || e.keyCode === 229) return;
    const open = sugg.length > 0;
    if (open && e.key === "Tab") { e.preventDefault(); applySugg(si < 0 ? 0 : si); return; }
    if (open && e.key === "ArrowDown") { e.preventDefault(); si = (si + 1) % sugg.length; renderSugg(); return; }
    if (open && e.key === "ArrowUp") { e.preventDefault(); si = (si - 1 + sugg.length) % sugg.length; renderSugg(); return; }
    if (open && e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeSugg(); return; }
    if (open && e.key === "Enter" && si >= 0) { e.preventDefault(); applySugg(si); return; }
    if (e.key === "Enter") { e.preventDefault(); ctx.run(sendCmd); return; }
    if (e.key === "ArrowUp") {
      e.preventDefault();
      if (hi < hist.length - 1) {
        if (hi === -1) draft = cmdInput.value;
        hi++;
        cmdInput.value = hist[hi];
      }
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      if (hi > -1) {
        hi--;
        cmdInput.value = hi === -1 ? draft : hist[hi];
      }
    }
  }, true);

  // ---- 数据加载与 SSE ----
  let ro = null;
  if (typeof ResizeObserver === "function") {
    ro = new ResizeObserver(entries => {
      if (entries.some(e => e.target === cmdInput)) fitCommandHint();
      stickBottom();
    });
    ro.observe(outEl);
    if (measure) {
      ro.observe(cmdInput);
      document.fonts.ready.then(() => { if (cmdInput.isConnected) fitCommandHint(); });
    }
  }

  // 连上以后先把历史从头放一遍，放完没有只能看「有一小段时间没来新行」。这一小段从连上才开始算：远程打开、电脑忙的时候连得慢，
  // 从打开页面就算的话，历史会被当成新来的行，里面早就离开的玩家就混进了命令补全
  let opened = false;
  let replayDone = false;
  let stopReplayTimer = null;
  function stopReplaySettle() {
    if (stopReplayTimer) stopReplayTimer();
    stopReplayTimer = null;
  }
  function armReplaySettle() {
    stopReplaySettle();
    stopReplayTimer = ctx.timer(() => {
      stopReplayTimer = null;
      replayDone = true;
      if (replaceHistory && !flushRaf) flushPendingLines(); // 空历史也要替换
      // 不清 restoreTop：延迟高的远程连接上，历史分批到达，相邻两批的间隔可能比这里等的还长
    }, REPLAY_SETTLE_MS);
  }

  ctx.stream(`/api/instances/${encName}/console?expand=1`, data => {
    const raw = typeof data === "string" ? data : (data && typeof data.line === "string" ? data.line : null);
    if (raw === null) return;
    if (!replayDone) armReplaySettle();
    pushLine(raw, replayDone, streamIndex++);
  }, {
    events: translate ? { lineMsg: lineMessage } : undefined,
    onOpen() {
      streamIndex = 0;
      byIndex.clear();
      updates.clear();
      // 每次连上都会回放完整历史。旧行和新一批在同一帧替换，断线时仍可查看原文。
      if (opened) {
        pendingRaw.length = 0;
        replaceHistory = true;
        ctx.run(loadPlayers);
      }
      opened = true;
      armReplaySettle();
    },
    onError: () => { // 断了会自己重连，连上以后又从头放一遍
      replayDone = false;
      stopReplaySettle();
    },
  });

  async function loadPlayers() {
    if (!inst || inst.kind === "proxy") return;
    // 断线期间的进退服也会随历史回放，不能从历史推断谁还在线。只接收最近一次请求，
    // 并把请求发出以后实时收到的变化应用到名单上，避免迟到的快照覆盖新日志。
    const changes = new Map();
    playerChanges = changes;
    try {
      const res = await ctx.api.get(`/api/instances/${encName}/players`);
      if (playerChanges !== changes || !Array.isArray(res?.online)) return;
      onlinePlayers.clear();
      for (const item of res.online) {
        const name = typeof item === "string" ? item : item?.name;
        if (name) onlinePlayers.set(name.toLowerCase(), name);
      }
      for (const [key, name] of changes) {
        if (name) onlinePlayers.set(key, name);
        else onlinePlayers.delete(key);
      }
      if (document.activeElement === cmdInput) updateSugg();
    } catch (e) {
      if (isLeft(e)) throw e;
    } finally {
      if (playerChanges === changes) playerChanges = null;
    }
  }

  async function loadExtras() {
    ctx.run(loadPlayers);
    const [dRes, aiRes] = await Promise.all([
      ctx.api.get(`/api/instances/${encName}/diag`).catch(e => { if (isLeft(e)) throw e; return null; }),
      ctx.api.get("/api/ai/settings").catch(e => { if (isLeft(e)) throw e; return null; }),
    ]);
    aiConfigured = !!(aiRes && !aiRes.disabled && aiRes.enabled && (local || aiRes.lanAssistant !== false));
    if (dRes) {
      diagData = dRes;
      renderDiag();
    }
    await caseBanner.load();
  }
  ctx.run(loadExtras);

  return {
    onInstUpdate(nextInst, nextLocal, nextCanManage) {
      const prevStatus = inst ? inst.status : "";
      const prevErr = inst ? inst.lastStartError : "";
      const prevStarted = inst ? inst.lastStartedAt : "";
      inst = nextInst;
      local = nextLocal;
      canManage = typeof nextCanManage === "boolean"
        ? nextCanManage
        : (typeof shell.canManage === "function" ? shell.canManage() : nextLocal);
      if (inst && inst.consoleEncoding && !cpop) encoding = inst.consoleEncoding;
      syncLocalButtons();
      syncStoppedState();
      syncJbBtn();
      syncRcBtn();
      // 在别处（AI 助手、定时任务、别的设备）启动、一两秒就报错退出的，两次刷新看到的都是「已停止」：上次启动的时间变了也算
      if ((inst && inst.status) !== prevStatus || (inst && inst.lastStartError) !== prevErr || (inst && inst.lastStartedAt) !== prevStarted) {
        diagClosed = false;
        ctx.run(loadExtras);
      }
    },
    destroy() {
      if (flushRaf) {
        cancelAnimationFrame(flushRaf);
        flushRaf = 0;
      }
      pendingRaw.length = 0;
      byIndex.clear();
      updates.clear();
      closeCpop({ instant: true });
      if (ro) ro.disconnect();
      if (diagVScroll) diagVScroll.destroy();
      vscroll.destroy();
      searchField.destroy();
    },
  };
}
