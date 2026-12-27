// 整合包转服务端包（#/toolbox/serverpack），4 步：选择整合包 → 确认模组分类 → 开服验证 → 生成服务端包。
// 分析、开服验证、生成三件事是后台任务（kind serverpack），这一页轮询任务看进度、能取消；任务页也看得到。
// 这次转换的编号存在 sessionStorage，离开再回来接着用；后端只留最近两次，过期了就从第一步重来。
// 回来时模组开关和净化选项按后端记着的生成、验证记录里较新的那条还原（没有记录、或者任务还在跑时按 sessionStorage 里记的），
// 较新的是生成就回第 4 步，是验证就回第 3 步。
// 选本机的游戏文件夹、存进文件夹、直接导入只限本机，局域网打开时灰掉并说原因。接口见 docs/设计与参考/API.md「工具箱」。

import { isLeft, streamURL } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, localOnly } from "../../core/env.js";
import { openURL } from "../../core/host.js";
import * as router from "../../core/router.js";
import { busyWhile } from "../../kit/busy.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { candidatePicker, openLocalArchive, pickClient, takeConversion } from "../../parts/clientpack.js";
import { createSelect, openMenu } from "../../kit/menu.js";
import { createSeg } from "../../kit/seg.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { errSummary, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { svg as coreSvg } from "../../lib/pixel16.js";
import { setPendingDraft } from "../../parts/create/handoff.js";

const SS_KEY = "md_tb_serverpack";
const SS_PLAN = "md_tb_serverpack_plan"; // 这一页的选择 { sid, choices, opts }
const STEPS = ["选择要转换的整合包", "确认服务端使用的模组", "开服验证", "生成服务端包"];
const GROUPS = [
  { id: "server", title: "服务端也要的", tip: "带服务端内容（方块、物品、配方、网络包等）或在双端必留名单中，服务端保留" },
  { id: "client", title: "只给客户端的", tip: "只在客户端使用，服务端默认禁用（改名为 .jar.disabled，不删除）" },
  { id: "unsure", title: "拿不准的", tip: "证据不足以下结论：默认按分类处置，可逐个调整；不确定时可先开服验证" },
];
const CORE_NAME = { forge: "Forge", neoforge: "NeoForge", fabric: "Fabric" };
const LAN_TIP = () => localOnly("仅支持在运行 MineDeck 的电脑上操作");
const EULA_URL = "https://aka.ms/MinecraftEULA";
const POLL_MS = 800;
const LOG_SHOW = 300;

function fmtBytes(n) {
  const v = Number(n) || 0;
  if (v >= 1024 ** 3) return `${(v / 1024 ** 3).toFixed(2)} GB`;
  if (v >= 1024 ** 2) return `${(v / 1024 ** 2).toFixed(1)} MB`;
  if (v >= 1024) return `${Math.round(v / 1024)} KB`;
  return `${v} B`;
}

function ico(name, cls) {
  return h("span", { html: icon(name, cls) }).firstElementChild;
}

function sameList(a, b) {
  const x = [...(a || [])].sort();
  const y = [...(b || [])].sort();
  return x.length === y.length && x.every((v, i) => v === y[i]);
}

const defaultOpts = () => ({ stripResourcePacks: true, stripShaders: true, promoteWorld: true });

function sameOpts(a, b) {
  return !!a && !!b && a.stripResourcePacks === b.stripResourcePacks && a.stripShaders === b.stripShaders && a.promoteWorld === b.promoteWorld && (a.world || "") === (b.world || "");
}

export function mountServerPack(ctx) {
  const incoming = takeConversion();
  const st = {
    fromImport: !!incoming,
    step: 0,
    local: appInfo.value?.local !== false,
    canManage: appInfo.value ? (appInfo.value.canManage ?? appInfo.value.local) !== false : true,
    sid: "",
    view: null, // GET /api/toolbox/serverpack/{sid}
    taskId: "",
    taskWhat: "", // analyze、verify、build
    snap: null, // 正在跑的任务快照
    choices: {}, // 文件名 → 是否禁用（只记和默认不一样的）
    trustPrev: null, // 点「信任并重新下载」前的 choices：重新下载没做完（后端退回上一次的结果）时放回去
    opts: defaultOpts(),
    eula: false,
    xmx: 4096,
    wait: 10,
    saveForm: "zip",
    savedPath: "",
    uploading: false,
    upPct: 0,
    err: null, // 这一页要说的报错：{ text: 一句中文结论, raw: 原文（进「复制报错信息」）}（errSummary）
  };
  let destroyed = false;
  let analyzeCandidate = null;
  let stopPoll = null;
  let stepCleanup = [];
  let msgEl = null;
  let msgCopy = null; // 底条报错后面的「复制报错信息」
  let liveLog = null; // 正在显示任务日志的那一块：轮询时只换它
  let liveProg = null;

  const titleEl = h("h1", { class: "tb-q" });
  const panelHost = h("div", { class: "tb-sphost" });
  const navBack = h("button", { type: "button", class: "wbtn wbtn-back", onclick: () => handleBack() },
    h("span", { class: "wbtn-lbl" }, ico("chevronRight"), "上一步"));
  const navNext = h("button", { type: "button", class: "wbtn wbtn-next", onclick: () => handleNext() });
  ctx.el.replaceChildren(
    h("div", { class: "tb-page" }, titleEl, panelHost),
    h("div", { class: "tb-nav" }, h("div", { class: "tb-nav-in" }, navBack, h("span", { class: "tb-sp" }), navNext)),
  );

  const mods = () => (st.view && Array.isArray(st.view.mods) ? st.view.mods : []);
  const disabledOf = m => (Object.prototype.hasOwnProperty.call(st.choices, m.file) ? st.choices[m.file] : !!m.disable);
  const disabledFiles = () => mods().filter(disabledOf).map(m => m.file);
  const busy = () => !!st.taskId || st.uploading;
  const matches = r => !!r && sameList(r.disabledFiles, disabledFiles()) && sameOpts(r.options, st.opts);
  // 验证过、而且对得上现在的选择；没跑完的（带 error）不算，主键照旧是「开始验证」
  const verified = () => { const r = st.view && st.view.verify; return !!r && !r.error && matches(r); };
  const planBody = () => ({ choices: { ...st.choices }, options: { ...st.opts } });

  const copyErr = raw => createCopyButton({ text: raw, label: "复制报错信息", tip: "复制报错信息" });
  const taskErr = sn => ({ raw: sn.error, hint: sn.errHint || "" }); // 任务的报错按接口报错的样子交给 errSummary

  // 底条的一句话：拦下一步的原因只有字；报错另给原文（raw），后面跟「复制报错信息」，原文不铺在页面上（MASTER 第 11 节第 8 条）。
  // 第 2 步的底条挤（净化开关、提醒、信任键都在），一句结论也会被省略号截掉：悬停看全文，同页上文件名、原因那几处
  function setMsg(t, raw = "") {
    if (!msgEl) return;
    msgEl.textContent = t || "";
    setTip(msgEl, t || "");
    if (msgCopy) { msgCopy.remove(); msgCopy = null; }
    if (t && raw) { msgCopy = copyErr(raw); msgEl.after(msgCopy); }
  }

  const showErr = (what, e) => { const er = errSummary(what, e); setMsg(er.text, er.raw); };

  function cleanStep() {
    analyzeCandidate = null;
    for (const fn of stepCleanup) {
      try { fn(); } catch { /* ignore */ }
    }
    stepCleanup = [];
    liveLog = null;
    liveProg = null;
    msgEl = null;
    msgCopy = null;
  }

  // ---------- 会话和任务 ----------

  async function loadView() {
    if (!st.sid) return;
    try {
      const v = await ctx.api.get(`/api/toolbox/serverpack/${encodeURIComponent(st.sid)}`);
      if (destroyed) return;
      st.view = v;
    } catch (e) {
      if (isLeft(e)) return;
      if (e && e.status === 404) {
        forget();
        return;
      }
      throw e;
    }
  }

  function remember(sid) {
    st.sid = sid;
    try { sessionStorage.setItem(SS_KEY, sid); } catch { /* ignore */ }
  }

  // 这次转换没了（过期、换了新的）：跟着它的选择一起清掉，EULA 回到默认关着（设计说明第三节），「已保存」也不留着
  function forget() {
    st.sid = "";
    st.view = null;
    st.choices = {};
    st.opts = defaultOpts();
    st.eula = false;
    st.savedPath = "";
    try { sessionStorage.removeItem(SS_KEY); sessionStorage.removeItem(SS_PLAN); } catch { /* ignore */ }
  }

  // 选择（模组开关、净化选项）跟着会话编号记一份：验证、生成还在跑时离开再回来，后端还没有这次的记录，靠它接上
  function savePlan() {
    try { sessionStorage.setItem(SS_PLAN, JSON.stringify({ sid: st.sid, choices: st.choices, opts: st.opts })); } catch { /* ignore */ }
  }

  function readPlan() {
    try {
      const p = JSON.parse(sessionStorage.getItem(SS_PLAN) || "null");
      return p && p.sid === st.sid ? p : null;
    } catch { return null; }
  }

  // 一条验证或生成的记录当时的选择（只记和默认处置不一样的，同 st.choices）
  function planFrom(rec) {
    const off = new Set(rec.disabledFiles || []);
    const choices = {};
    for (const m of mods()) if (off.has(m.file) !== !!m.disable) choices[m.file] = off.has(m.file);
    return { choices, opts: rec.options };
  }

  // 生成和验证的记录里较新的那条（都有时比 at）：回到这一页时按它还原选择、回到它那一步
  function latestRecord(v) {
    const b = v.build, r = v.verify;
    if (!b || !r) return b || r || null;
    return Date.parse(r.at) > Date.parse(b.at) ? r : b;
  }

  // 回到这一页时还原选择：后端的记录为准（latestRecord），sessionStorage 兜底；任务还在跑时反过来，
  // 后端这时还没有这一次的记录（可能还留着上一次的）。会话里已经没有的文件名丢掉，不然验证、生成会被拒。
  function restorePlan() {
    const v = st.view;
    st.opts = defaultsFor(v);
    const rec = latestRecord(v);
    const saved = readPlan();
    const p = v.busy ? saved || (rec && planFrom(rec)) : (rec && planFrom(rec)) || saved;
    if (!p) return;
    const known = new Set(mods().map(m => m.file));
    st.choices = Object.fromEntries(Object.entries(p.choices || {}).filter(([f, d]) => known.has(f) && typeof d === "boolean"));
    st.opts = { ...defaultOpts(), ...(p.opts || {}) };
  }

  // 新的一次转换建好了才丢掉上一次的：新来源被拒（没有 mods、原版包、已经是服务端包）时上一次的照旧能用。后端也只留最近两次。
  function adopt(sid) {
    st.fromImport = false;
    const old = st.sid;
    forget();
    remember(sid);
    if (old && old !== sid) ctx.api.post(`/api/toolbox/serverpack/${encodeURIComponent(old)}/discard`, {}, { keepalive: true }).catch(() => {});
  }

  function defaultsFor(v) {
    const client = ["folder", "client"].includes(v?.info?.format);
    return { ...defaultOpts(), promoteWorld: !client && (v?.scan?.worlds || []).length <= 1 };
  }

  async function acceptSource(res) {
    if (destroyed) return;
    adopt(res.session);
    if (res.taskId) watchTask(res.taskId, "analyze");
    else await loadView();
    renderStep();
  }

  function watchTask(taskId, what) {
    if (stopPoll) stopPoll();
    st.taskId = taskId;
    st.taskWhat = what;
    st.snap = null;
    st.err = null;
    syncNav();
    stopPoll = ctx.poll(async () => {
      if (!st.taskId) return;
      const snap = await ctx.api.get(`/api/tasks/${encodeURIComponent(st.taskId)}`);
      if (destroyed) return;
      st.snap = snap;
      paintLive();
      if (!snap.ended) return;
      if (stopPoll) { stopPoll(); stopPoll = null; }
      st.taskId = "";
      await loadView();
      if (destroyed) return;
      const v = st.view;
      const back = what === "analyze" && !!snap.error && !!v && v.state === "ready"; // 信任站点后的重新下载没做完，后端退回了上一次的结果
      if (what === "analyze") {
        if (v && v.state === "ready") st.step = 1;
        if (back) {
          if (st.trustPrev) st.choices = st.trustPrev;
          else restorePlan(); // 中途离开过这一页：按记录还原
          savePlan();
        } else if (!snap.error) {
          // 分析做完（含信任站点后的重新分析）：上一次的产物作废了，同 forget 的口径，「已保存」不留着、EULA 要重新同意
          st.eula = false;
          if (v) st.opts = defaultsFor(v);
          st.savedPath = "";
        }
        st.trustPrev = null;
      }
      // 验证的结论（通过、没通过、没跑完）在第 3 步的结果里说；只有连一条结果都没记下时才在底条说
      if (snap.error && !snap.cancelled && (what !== "verify" || !(v && v.verify))) {
        st.err = back
          // 任务的报错开头已经说过一遍「上一次的结果留着」，这里不再接原文，只接 errhint 的建议（有的话）
          ? errSummary("重新下载没有完成，已退回上一次的分析结果", { raw: snap.error, hint: snap.errHint || "重新下载没有完成，已退回上一次的分析结果" })
          : errSummary(what === "build" ? "生成服务端包失败" : what === "verify" ? "开服验证没能完成" : "分析整合包失败", taskErr(snap));
      }
      renderStep();
      if (what === "build" && st.fromImport && !snap.error && !snap.cancelled && v?.build && matches(v.build)) await importNow();
    }, POLL_MS);
  }

  async function cancelTask() {
    if (!st.taskId) return;
    try {
      await ctx.api.post(`/api/tasks/${encodeURIComponent(st.taskId)}/cancel`);
    } catch (e) {
      if (!isLeft(e)) toastErr("取消失败", e);
    }
  }

  // 正在跑的任务：步骤、进度条、日志末尾（终端样式）。轮询时只换这一块，不重画整页。
  function progBlock() {
    const box = h("div", { class: "tb-spprog" });
    liveProg = box;
    paintProg();
    return box;
  }

  function paintProg() {
    if (!liveProg) return;
    const sn = st.snap;
    const steps = Array.isArray(sn?.steps) ? sn.steps : [];
    const cur = steps.find(s => s.status === "running");
    const pct = sn && sn.total > 0 ? Math.min(100, Math.round((sn.done / sn.total) * 100)) : -1;
    const cancelBtn = h("button", {
      type: "button",
      class: "tb-ib",
      "aria-label": "取消",
      "data-tip": sn?.cancelling ? "正在取消" : "取消",
      html: icon("x"),
      onclick: () => cancelTask(),
    });
    if (sn?.cancelling) cancelBtn.disabled = true;
    liveProg.replaceChildren(
      h("div", { class: "tb-spprog-hd" },
        ico("spinner", "tb-spin"),
        h("span", { class: "tb-spprog-t", text: cur ? cur.name : "准备中" }),
        sn?.label && pct >= 0 ? h("span", { class: "tb-col-cnt", text: `${sn.label} · ${pct}%` }) : null,
        h("span", { class: "tb-sp" }),
        cancelBtn,
      ),
      h("div", { class: "tb-spbar" }, h("i", { style: `width: ${pct >= 0 ? pct : 0}%` })),
      h("div", { class: "tb-spsteps" }, ...steps.map(s => h("span", { class: "tb-spstep is-" + (s.status || "pending"), text: s.name }))),
    );
  }

  function logBlock(lines) {
    const list = h("div", { class: "tb-splog", role: "log" });
    liveLog = list;
    paintLog(list, lines);
    const box = h("div", { class: "tb-splogw" }, list);
    const vs = attachVScroll(list); // 列表先放进框里再挂：包出来的那层 k-scroll（带细滚动条）才落在页面里（同 mrpack.js）
    stepCleanup.push(() => vs.destroy());
    // 这时还没挂进页面，滚不动（scrollHeight 是 0）：挂上以后的下一帧再滚到底（同 mrpack.js 挂上以后再摆）
    requestAnimationFrame(() => { if (list.isConnected && !list.dataset.seen) logToBottom(list); });
    return box;
  }

  function paintLog(list, lines) {
    const arr = (lines || []).slice(-LOG_SHOW);
    const atBottom = list.scrollTop + list.clientHeight >= list.scrollHeight - 8;
    list.replaceChildren(...arr.map(l => {
      const s = String(l);
      const cls = /\/(ERROR|FATAL)\]|Exception/.test(s) ? " is-err" : /\/WARN\]/.test(s) ? " is-warn" : "";
      return h("div", { class: "tb-splog-l" + cls, text: s });
    }));
    // 头一次滚到底、之后停在底下的跟着滚；还没挂进页面时不算「看过」（原来在这时记了，挂上以后停在第一行）
    if (list.isConnected && (atBottom || !list.dataset.seen)) logToBottom(list);
  }

  function logToBottom(list) {
    list.scrollTop = list.scrollHeight;
    list.dataset.seen = "1";
  }

  function paintLive() {
    paintProg();
    if (liveLog && st.snap) paintLog(liveLog, st.snap.log || []);
  }

  // ---------- 第 1 步：选择整合包 ----------

  async function startUpload(file) {
    if (!file || busy()) return;
    st.uploading = true;
    st.upPct = 0;
    st.err = null;
    renderStep();
    const form = new FormData();
    form.append("file", file, file.name);
    try {
      const res = await ctx.api.upload("/api/toolbox/serverpack/upload", form, {
        onProgress: (loaded, total) => {
          st.upPct = total > 0 ? Math.round((loaded / total) * 100) : 0;
          const pv = panelHost.querySelector(".tb-spup-pct");
          if (pv) pv.textContent = `${st.upPct}%`;
        },
      });
      if (destroyed) return;
      st.uploading = false;
      await acceptSource(res);
    } catch (e) {
      st.uploading = false;
      if (isLeft(e)) return;
      st.err = errSummary("识别整合包失败", e);
      renderStep();
    }
  }

  async function analyzeFolder(path) {
    if (busy()) return;
    if (!st.local) return;
    try {
      if (!path || destroyed) return;
      st.err = null;
      await acceptSource(await ctx.api.post("/api/toolbox/serverpack/analyze", { source: "folder", path }));
    } catch (e) {
      if (isLeft(e)) return;
      st.err = errSummary("读取游戏文件夹失败", e);
      renderStep();
    }
  }

  function renderStep0() {
    const panel = h("div", { class: "tb-panel tb-sp1" });
    const fileInp = h("input", {
      type: "file",
      class: "k-sr",
      tabindex: "-1", // 看不见的文件框不占 Tab 位：键盘走下面「选择或拖入整合包文件」那颗键
      accept: ".mrpack,.zip",
      "aria-label": "选择整合包文件",
      onchange: () => {
        const f = fileInp.files && fileInp.files[0];
        fileInp.value = "";
        if (f) startUpload(f);
      },
    });
    const off = busy(); // 上传、分析中：两颗都真的不可用（Tab 不到、拖进来不亮）
    const drop = h("button", {
      type: "button",
      class: "tb-drop tb-spdrop" + (off ? " is-off" : ""),
      disabled: off,
      "data-tip": "支持 PCL、HMCL 客户端 ZIP、MCBBS、Modrinth、CurseForge，最大 4 GB",
      onclick: () => { if (!busy()) fileInp.click(); },
      ondragover: e => { if (busy()) return; e.preventDefault(); drop.classList.add("is-drag"); },
      ondragleave: () => drop.classList.remove("is-drag"),
      ondrop: e => {
        e.preventDefault();
        drop.classList.remove("is-drag");
        const f = !busy() && e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
        if (f) startUpload(f);
      },
    }, ico("upload"), h("span", { text: "选择或拖入整合包文件" }));
    // 读客户端的游戏文件夹只能靠选文件夹的框：Linux 上弹不出，这一颗不出，只能上传整合包文件（作者 12-16 定）
    const folderBtn = env.isLinux ? null : h("button", {
      type: "button",
      class: "tb-drop tb-spdrop" + (st.local && !off ? "" : " is-off"),
      disabled: off,
      "data-tip": st.local ? "选择客户端的游戏文件夹（.minecraft 或启动器的版本文件夹），只读取、不改动" : LAN_TIP(),
      onclick: e => pickClient(ctx.api, e.currentTarget, false, analyzeFolder),
    }, ico("folder"), h("span", { text: "选择客户端游戏文件夹" }));
    if (folderBtn && !st.local) setHold(folderBtn, LAN_TIP());

    const left = h("div", { class: "tb-col" },
      h("h3", { class: "tb-col-hd", text: "来源" }),
      drop, folderBtn, fileInp,
      folderBtn && st.local ? h("div", { class: "imp-client-actions" },
        h("button", { type: "button", class: "tb-tbtn", text: "从启动器中查找", disabled: off,
          onclick: e => pickClient(ctx.api, e.currentTarget, true, analyzeFolder) }),
        h("button", { type: "button", class: "tb-tbtn", text: "本机文件路径", disabled: off,
          "data-tip": "直接读取本机整合包，适合超过 4 GB 的文件", onclick: () => openLocalArchive(ctx.api, acceptSource) }),
      ) : null,
    );
    if (st.err) {
      left.append(h("div", { class: "tb-wrow is-err", role: "alert" }, ico("warn"), h("span", { text: st.err.text }), h("span", { class: "tb-sp" }), copyErr(st.err.raw)));
    }

    const right = h("div", { class: "tb-col" }, h("h3", { class: "tb-col-hd", text: "进度" }));
    if (st.uploading) {
      right.append(h("div", { class: "tb-spprog" },
        h("div", { class: "tb-spprog-hd" }, ico("spinner", "tb-spin"), h("span", { class: "tb-spprog-t", text: "上传整合包" }),
          h("span", { class: "tb-col-cnt tb-spup-pct", text: `${st.upPct}%` }))));
    } else if (st.taskId && st.taskWhat === "analyze") {
      right.append(progBlock(), logBlock(st.snap?.log || []));
    } else if (st.view?.state === "select") {
      right.firstElementChild.textContent = "选择游戏版本";
      const sid = st.sid;
      let active = true;
      stepCleanup.push(() => { active = false; });
      right.append(candidatePicker(ctx.api, st.view, async choice => {
        if (busy() || sid !== st.sid) return;
        const res = await ctx.api.post("/api/toolbox/serverpack/" + encodeURIComponent(sid) + "/select", choice);
        if (destroyed || sid !== st.sid) return;
        watchTask(res.taskId, "analyze");
        renderStep();
      }, action => {
        if (active && !destroyed && sid === st.sid) {
          analyzeCandidate = action;
          syncNav();
        }
      }));
    } else if (st.view && st.view.state === "ready") {
      right.append(coverBlock(), h("div", { class: "tb-rnone", text: "已分析完成，可进行下一步" }));
    } else {
      right.append(h("div", { class: "tb-rnone", text: "选择整合包后将自动下载其中的文件并分析模组" }));
    }
    panel.append(left, right);
    panelHost.replaceChildren(panel);
  }

  function coverBlock() {
    const info = st.view?.info || {};
    const core = info.core || "forge";
    const sub = [`Minecraft ${info.mc || ""}`, `${CORE_NAME[core] || core} ${info.loader || ""}`.trim(),
      info.launcher || ({ folder: "客户端游戏文件夹", client: "客户端整包", curseforge: "CurseForge 整合包", mrpack: "Modrinth 整合包", mcbbs: "MCBBS 整合包", hmcl: "HMCL 整合包", "hmcl-server": "HMCL 更新包" })[info.format] || "整合包"];
    return h("div", { class: "tb-mcov", "data-cover": core },
      h("span", { class: "tb-mcov-av", html: coreSvg(core, 32) }),
      h("div", { class: "tb-mcov-tt" },
        h("div", { class: "tb-mcov-nm" },
          h("span", { class: "tb-mcov-nm-t", text: info.name || "整合包" }),
          info.version ? h("span", { class: "tb-mcov-v", text: info.version }) : null),
        h("div", { class: "tb-mcov-sb", text: sub.join(" · "), "data-tip": (info.evidence || []).join("\n") }),
      ),
      st.view?.skipped?.length ? h("button", { type: "button", class: "tb-tbtn", text: "已忽略的文件",
        onclick: e => openMenu(e.currentTarget, st.view.skipped.map(label => ({ label, tip: label })), { label: "已忽略的文件" }),
      }) : null,
    );
  }

  // ---------- 第 2 步：确认模组 ----------

  function renderStep1() {
    const v = st.view;
    const panel = h("div", { class: "tb-panel tb-sp2" });
    const cols = GROUPS.map(g => {
      const list = mods().filter(m => m.group === g.id);
      const cnt = h("span", { class: "tb-col-cnt" });
      const paintCnt = () => {
        const off = list.filter(disabledOf).length;
        cnt.textContent = `· ${list.length}` + (off ? ` · 禁用 ${off}` : "");
      };
      const box = h("div", { class: "tb-mp3-list tb-splist" });
      if (!list.length) box.append(h("div", { class: "tb-rnone", text: "无" }));
      for (const m of list) {
        const name = m.name || m.id || m.file;
        const row = h("div", { class: "tb-frow tb-sprow" + (disabledOf(m) ? " is-off" : ""), "data-file": m.file });
        const tag = h("span", { class: "tb-ftag", text: "已改", hidden: !Object.prototype.hasOwnProperty.call(st.choices, m.file) });
        const sw = createSwitch({
          ariaLabel: `在服务端启用 ${name}`,
          checked: !disabledOf(m),
          tip: "开：服务端加载；关：禁用（改名为 .jar.disabled）",
          onChange: on => {
            const dis = !on;
            if (dis === !!m.disable) delete st.choices[m.file];
            else st.choices[m.file] = dis;
            row.classList.toggle("is-off", dis);
            tag.hidden = !Object.prototype.hasOwnProperty.call(st.choices, m.file);
            paintCnt();
            savePlan();
            refreshChecks();
          },
        });
        stepCleanup.push(() => sw.destroy && sw.destroy());
        const why = (m.reasons || []).concat(m.risk && m.risk.length ? ["没有加保护的客户端引用：", ...m.risk] : []).join("\n");
        row.append(sw.el, h("div", { class: "tb-fm-body" },
          h("div", { class: "tb-fm-n" },
            h("span", { class: "tb-fm-nt", text: name }),
            tag),
          h("div", { class: "tb-fm-why", text: (m.reasons && m.reasons[0]) || m.file, "data-tip": `${m.file}\n${why}` }),
        ));
        box.append(row);
      }
      paintCnt();
      const col = h("div", { class: "tb-col", "data-group": g.id },
        h("h3", { class: "tb-col-hd" }, h("span", { text: g.title, "data-tip": g.tip }), cnt), box);
      const vs = attachVScroll(box); // 同 logBlock：先放进栏里再挂
      stepCleanup.push(() => vs.destroy());
      return col;
    });

    // 底条：净化选项和没下载到的文件
    const sc = v.scan || {};
    const rpOff = (sc.resourcePacks || []).filter(r => !r.keep).length;
    const optSw = (key, label, tip) => {
      const sw = createSwitch({
        label,
        tip,
        checked: !!st.opts[key],
        onChange: on => { st.opts[key] = on; savePlan(); },
      });
      stepCleanup.push(() => sw.destroy && sw.destroy());
      return sw.el;
    };
    msgEl = h("span", { class: "tb-msg" });
    const miss = (v.missing || []).filter(m => !m.client);
    const warns = Array.isArray(v.warnings) ? v.warnings : []; // 分类的提醒：留下的模组缺前置、前置被判成只在客户端用、有没加保护的客户端引用
    const checkEl = h("button", { type: "button", class: "tb-tbtn", hidden: true });
    function paintChecks(items) {
      checkEl.hidden = !items.length;
      checkEl.classList.toggle("tb-spwarn", !!items.length);
      checkEl.replaceChildren(ico("warn"), items.length + " 条提醒");
      setTip(checkEl, items.map(w => w.message).join("\n"));
      checkEl.onclick = () => openMenu(checkEl, items.map(w => ({
        label: w.message, tip: w.message, onSelect: () => {
          const row = [...panel.querySelectorAll(".tb-sprow")].find(r => r.dataset.file === w.file);
          row?.scrollIntoView({ block: "nearest" });
          row?.querySelector("button")?.focus({ preventScroll: true });
        },
      })), { label: "模组提醒" });
    }
    paintChecks(warns);
    let checkTimer, checkSeq = 0;
    function refreshChecks() {
      if (!v.canCheck) return;
      clearTimeout(checkTimer);
      const seq = ++checkSeq;
      checkTimer = setTimeout(async () => {
        try {
          const checks = await ctx.api.post("/api/toolbox/serverpack/" + encodeURIComponent(v.id) + "/check", planBody());
          if (seq === checkSeq && !destroyed) paintChecks(checks || []);
        } catch (err) {
          if (!isLeft(err) && seq === checkSeq) setMsg("无法核对模组依赖");
        }
      }, 150);
    }
    stepCleanup.push(() => { clearTimeout(checkTimer); checkSeq++; });
    if (Object.keys(st.choices).length) refreshChecks();
    const hosts = Array.isArray(v.pendingHosts) ? v.pendingHosts : [];
    let trustBtn = null;
    if (hosts.length) {
      const n = miss.filter(m => m.host).length;
      trustBtn = h("button", {
        type: "button",
        class: "tb-tbtn",
        id: "sp-trust",
        "data-tip": `${n} 个文件的下载地址不在内置的下载来源中：${hosts.join("、")}。信任后重新下载并分析，下载的文件仍会校验 SHA-1。下载成功的站点会记入「设置 → 下载 → 信任的下载站点」，与导入整合包共用`,
        onclick: () => trustHosts(hosts),
      }, ico("shield"), "信任并重新下载");
      if (!st.canManage) setHold(trustBtn, LAN_TIP());
    }
    const worlds = sc.worlds || [];
    const world = worlds.length && (worlds.length > 1 || ["client", "folder"].includes(v.info?.format)) ? createSelect({
      label: "服务器世界",
      value: st.opts.promoteWorld ? st.opts.world || worlds[0].dir : "",
      options: [["", "新建世界"], ...worlds.map(w => [w.dir, w.dir])],
      onChange: value => {
        st.opts.promoteWorld = !!value;
        st.opts.world = value;
        savePlan();
      },
    }) : null;
    if (world) stepCleanup.push(() => world.close());
    const strip = h("div", { class: "tb-strip tb-spopts" },
      optSw("stripResourcePacks", "去除纯资源包", `纯资源包 ${rpOff} 个将被去除；带服务端数据（data/）的资源包保留`),
      optSw("stripShaders", "去除光影", `光影包 ${(sc.shaders || []).length} 个`),
      world ? world.el : optSw("promoteWorld", "存档提为世界", (sc.worlds || []).length
        ? `将 saves 中的存档（${sc.worlds.map(w => w.dir).join("、")}）作为服务端世界，去除单机玩家数据`
        : "整合包中没有自带存档"),
      h("span", { class: "tb-sp" }),
      miss.length ? h("span", {
        class: "tb-spwarn",
        "data-tip": miss.map(m => `${m.path}：${m.reason}`).join("\n"),
      }, ico("warn"), `${miss.length} 个文件未能下载`) : null,
      checkEl,
      trustBtn,
      st.local && !env.isLinux && miss.some(m => m.verifiable) ? h("button", {
        type: "button", class: "tb-tbtn", text: "本地补齐", "data-tip": "仅匹配同名且校验值一致的模组，重新分析后需再次确认分类",
        onclick: e => { const b = e.currentTarget; busyWhile(b, supplement); },
      }) : null,
      v.prevDisabled ? h("span", { class: "tb-env", text: `原本已禁用 ${v.prevDisabled} 个`, "data-tip": "整合包中原本就禁用的模组，保持禁用" }) : null,
      msgEl,
    );
    panel.append(coverBlock(), ...cols, strip);
    panelHost.replaceChildren(panel);
  }

  async function supplement() {
    if (busy() || !st.local) return;
    try {
      const pick = await ctx.api.post("/api/pickdir", { title: "选择同版本客户端的 mods 文件夹" });
      if (!pick?.path || destroyed) return;
      const res = await ctx.api.post("/api/toolbox/serverpack/" + encodeURIComponent(st.sid) + "/supplement", { dir: pick.path });
      if (destroyed) return;
      st.trustPrev = st.choices;
      st.choices = {};
      watchTask(res.taskId, "analyze");
      toStep(0);
    } catch (e) { if (!isLeft(e)) showErr("补齐模组失败", e); }
  }

  async function trustHosts(hosts) {
    if (!st.canManage || busy()) return;
    try {
      const r = await ctx.api.post(`/api/toolbox/serverpack/${encodeURIComponent(st.sid)}/trust`, { hosts });
      if (destroyed) return;
      st.trustPrev = st.choices;
      st.choices = {}; // 重新分析做完以后之前的处置作废
      savePlan();
      st.step = 0;
      st.view = { ...st.view, state: "analyzing" };
      watchTask(r.taskId, "analyze");
      renderStep();
    } catch (e) {
      if (!isLeft(e)) showErr("信任站点失败", e);
    }
  }

  // ---------- 第 3 步：开服验证 ----------

  async function startVerify() {
    try {
      const res = await ctx.api.post(`/api/toolbox/serverpack/${encodeURIComponent(st.sid)}/verify`, {
        ...planBody(), eula: st.eula, xmxMb: st.xmx, timeoutMin: st.wait,
      });
      if (destroyed) return;
      watchTask(res.taskId, "verify");
      renderStep();
    } catch (e) {
      if (isLeft(e)) return;
      showErr("开服验证没能开始", e);
    }
  }

  function renderStep2() {
    const v = st.view;
    const panel = h("div", { class: "tb-panel tb-sp3" });
    const left = h("div", { class: "tb-col tb-spset" }, h("h3", { class: "tb-col-hd", text: "验证设置" }));
    const running = st.taskId && st.taskWhat === "verify";

    const eulaSw = createSwitch({
      ariaLabel: "同意 Minecraft EULA",
      checked: st.eula,
      disabled: !!running,
      onChange: on => { st.eula = on; eulaRow.classList.remove("is-bad"); syncNav(); },
    });
    stepCleanup.push(() => eulaSw.destroy && eulaSw.destroy());
    const eulaRow = h("div", { class: "tb-speula", id: "sp-eula" },
      eulaSw.el,
      h("span", { text: "同意 Minecraft EULA" }),
      h("button", { type: "button", class: "tb-ib", "aria-label": "查看 Minecraft EULA", "data-tip": "查看 Minecraft EULA", html: icon("link"), onclick: () => openURL(EULA_URL) }),
    );
    const memSeg = createSeg({
      label: "内存",
      value: String(st.xmx),
      options: [2048, 4096, 6144, 8192].map(n => ({ value: String(n), label: `${n / 1024} GB` })),
      onChange: x => { st.xmx = Number(x); },
    });
    const waitSeg = createSeg({
      label: "最长等待",
      value: String(st.wait),
      options: [5, 10, 20].map(n => ({ value: String(n), label: `${n} 分钟` })),
      onChange: x => { st.wait = Number(x); },
    });
    stepCleanup.push(() => { memSeg.destroy(); waitSeg.destroy(); });
    if (running) { memSeg.setDisabled(true); waitSeg.setDisabled(true); }
    const disk = v.cacheFree >= 0
      ? `预计占用 ${fmtBytes(v.verifyNeed)}，缓存所在磁盘剩余 ${fmtBytes(v.cacheFree)}`
      : `预计占用 ${fmtBytes(v.verifyNeed)}`;
    left.append(
      eulaRow,
      h("div", { class: "tb-fld" }, h("span", { class: "tb-lb", text: "内存" }), memSeg.el),
      h("div", { class: "tb-fld" }, h("span", { class: "tb-lb", text: "最长等待" }), waitSeg.el),
      h("div", {
        class: "tb-spdisk" + (v.cacheFree >= 0 && v.cacheFree < v.verifyNeed ? " is-bad" : ""),
        text: disk,
        "data-tip": "在缓存中的临时文件夹安装服务端核心并启动一次，只监听本机端口；验证结束后删除临时文件夹",
      }),
    );

    const right = h("div", { class: "tb-col" });
    const r = v.verify;
    if (running) {
      right.append(h("h3", { class: "tb-col-hd", text: "验证中" }), progBlock(), logBlock(st.snap?.log || []));
    } else if (r) {
      const stale = !matches(r);
      // 没跑完的（装核心、起进程时出错）：一句结论，原始报错收进「复制报错信息」
      const er = r.error ? errSummary(r.title || "开服验证没能完成", { raw: r.error, hint: r.reason || "" }) : null;
      const head = er
        ? h("div", { class: "tb-spres is-bad", role: "alert" },
          h("span", { class: "tb-res-ok", html: icon("warn") }),
          h("div", { class: "tb-fm-body" }, h("div", { class: "tb-fm-n" }, h("span", { class: "tb-fm-nt", text: er.text }))),
          copyErr(er.raw))
        : h("div", { class: "tb-spres" + (r.passed ? " is-ok" : " is-bad") },
          h("span", { class: "tb-res-ok", html: icon(r.passed ? "check" : "warn") }),
          h("div", { class: "tb-fm-body" },
            h("div", { class: "tb-fm-n" }, h("span", { class: "tb-fm-nt", text: r.title || "" })),
            r.reason ? h("div", { class: "tb-fm-why", text: r.reason, "data-tip": r.reason }) : null),
        );
      right.append(h("h3", { class: "tb-col-hd", text: "验证结果" }), head);
      // 结论、崩溃摘要、没删掉的临时文件夹：多了这一块自己滚、最多占半栏，下面的日志框不被挤没
      const det = h("div");
      if (stale) det.append(h("div", { class: "tb-wrow", text: "分类或选项已改动，验证结果不再对应当前选择" }));
      for (const f of r.findings || []) {
        // 不兼容摘要只列前三处，悬停使用完整的逐项说明。旧结果可能没有 details。
        const reasons = f.rule === "incompatible-mods" && f.details?.length ? f.details : [f.summary];
        det.append(h("div", { class: "tb-wrow", "data-tip": [...reasons, ...(f.files || []), ...(f.fixes || [])].filter(Boolean).join("\n") },
          ico("warn"), h("span", { text: `${f.title}${f.files && f.files.length ? "：" + f.files.join("、") : ""}` })));
      }
      if (r.crash) det.append(crashRow(r.crash));
      if (r.leftover) {
        det.append(h("div", { class: "tb-wrow" }, ico("warn"), h("span", { text: "验证用的临时文件夹没删干净，下次启动 MineDeck 时会再清一次" }),
          h("span", { class: "tb-sp" }), copyErr(r.leftover)));
      }
      if (r.benign && r.benign.length) {
        det.append(h("div", { class: "tb-env", text: `${r.benign.length} 条不影响启动的提示`, "data-tip": r.benign.slice(0, 12).join("\n") }));
      }
      if (det.childElementCount) {
        const box = h("div", { class: "k-scroll tb-spdet" }, det);
        const vs = attachVScroll(box);
        stepCleanup.push(() => vs.destroy());
        right.append(box);
      }
      right.append(logBlock(r.log || []));
    } else {
      right.append(h("h3", { class: "tb-col-hd", text: "验证结果" }),
        h("div", { class: "tb-rnone", text: "尚未验证" }));
    }
    msgEl = h("span", { class: "tb-msg" });
    const skip = h("button", {
      type: "button",
      class: "tb-tbtn",
      text: "跳过验证",
      "data-tip": "不进行开服验证，直接生成服务端包",
      onclick: () => { if (!busy()) proceedToBuild(); },
    });
    const strip = h("div", { class: "tb-strip" }, msgEl, h("span", { class: "tb-sp" }), running ? null : skip);
    panel.append(left, right, strip);
    panelHost.replaceChildren(panel);
  }

  // 崩溃报告的摘要（diag.CrashSummary）：页面上只写 Description 那一句，开头几行进悬停，整份能复制
  function crashRow(text) {
    const lines = String(text).split(/\r?\n/).map(l => l.trim()).filter(l => l && !l.startsWith("----") && !l.startsWith("//"));
    const desc = lines.find(l => /^Description:/i.test(l));
    const say = desc ? desc.replace(/^Description:\s*/i, "") : lines[0] || "";
    return h("div", { class: "tb-wrow", "data-tip": lines.slice(0, 8).join("\n") },
      ico("warn"), h("span", { text: `崩溃报告：${say}` }), h("span", { class: "tb-sp" }),
      createCopyButton({ text, label: "复制崩溃报告摘要", tip: "复制崩溃报告摘要" }));
  }

  // ---------- 第 4 步：生成 ----------

  function proceedToBuild() {
    toStep(3);
    if (st.fromImport) {
      if (st.view?.build && matches(st.view.build)) importNow();
      else startBuild();
    }
  }

  async function startBuild() {
    try {
      const res = await ctx.api.post(`/api/toolbox/serverpack/${encodeURIComponent(st.sid)}/build`, planBody());
      if (destroyed) return;
      st.savedPath = "";
      watchTask(res.taskId, "build");
      renderStep();
    } catch (e) {
      if (isLeft(e)) return;
      showErr("生成服务端包失败", e);
    }
  }

  async function saveToFolder() {
    if (!st.local || busy()) return;
    try {
      const pick = await ctx.api.post("/api/pickdir", { title: "选择保存服务端包的文件夹" });
      if (!pick || !pick.path || destroyed) return;
      const res = await ctx.api.post(`/api/toolbox/serverpack/${encodeURIComponent(st.sid)}/save`, { destDir: pick.path, form: st.saveForm });
      if (destroyed) return;
      st.savedPath = res.path || "";
      renderStep();
    } catch (e) {
      if (!isLeft(e)) toastErr("保存到文件夹失败", e);
    }
  }

  async function importNow() {
    if (!st.canManage || busy()) return;
    try {
      const scan = await ctx.api.post(`/api/toolbox/serverpack/${encodeURIComponent(st.sid)}/import`, {});
      if (destroyed) return;
      setPendingDraft("/import/modpack", "modpack", {
        scan,
        step: 1, // 导入页的「配置服务器参数」那一步（带着扫描结果时它不再从选择文件开始）
        fileName: st.view?.build?.fileName || scan.name || "",
        name: scan.name || st.view?.info?.name || "",
        motd: scan.motd || "",
        icon: scan.icon || "",
        port: scan.port || "",
      });
      router.go("/import/modpack");
    } catch (e) {
      if (!isLeft(e)) toastErr("导入失败", e);
    }
  }

  function download() {
    const b = st.view?.build;
    if (!b) return;
    const a = h("a", { href: streamURL(`/api/toolbox/serverpack/${encodeURIComponent(st.sid)}/download`), download: b.fileName, hidden: true });
    document.body.appendChild(a);
    a.click();
    a.remove();
  }

  function renderStep3() {
    const v = st.view;
    const b = v.build && matches(v.build) ? v.build : null;
    const running = st.taskId && st.taskWhat === "build";
    const panel = h("div", { class: "tb-panel tb-sp4" });
    const kept = mods().filter(m => !disabledOf(m)).length;
    const off = mods().length - kept;
    const sc = v.scan || {};
    const facts = [
      ["保留模组", String(kept)],
      ["禁用模组", String(off)],
      ["世界", st.opts.promoteWorld && (sc.worlds || []).length ? "使用整合包自带存档" : "首次启动时生成"],
      ["开服验证", verified() ? (v.verify.passed ? "已通过" : "未通过") : "未验证"],
    ];
    const left = h("div", { class: "tb-col" }, h("h3", { class: "tb-col-hd", text: "服务端包内容" }),
      ...facts.map(([k, val]) => h("div", { class: "tb-spfact" }, h("span", { class: "tb-spfact-k", text: k }), h("span", { class: "tb-spfact-v", text: val }))));

    // 存入文件夹只能靠选文件夹的框：Linux 上弹不出，「保存形式」和「存入本机文件夹」都不出，栏头只说导入（作者 12-16 定）
    const right = h("div", { class: "tb-col" }, h("h3", { class: "tb-col-hd", text: running ? "生成中" : env.isLinux ? "导入" : "保存与导入" }));
    if (running) {
      right.append(progBlock());
    } else {
      const impBtn = h("button", {
        type: "button",
        class: "tb-drop tb-spdrop" + (st.canManage && b ? "" : " is-off"),
        "data-tip": st.canManage ? "复制一份服务端包到导入页，按包中写明的加载器安装后创建服务器" : LAN_TIP(),
        onclick: () => importNow(),
      }, ico("server"), h("span", { text: "直接导入为服务器" }));
      if (!st.canManage) setHold(impBtn, LAN_TIP());
      else if (!b) setHold(impBtn, "请先生成服务端包");
      if (env.isLinux) {
        right.append(impBtn);
      } else {
        const formSeg = createSeg({
          label: "保存形式",
          value: st.saveForm,
          options: [{ value: "zip", label: "压缩包" }, { value: "folder", label: "文件夹" }],
          disabled: !st.local || !b,
          onChange: x => { st.saveForm = x; },
        });
        stepCleanup.push(() => formSeg.destroy());
        const saveBtn = h("button", { type: "button", class: "tb-drop tb-spdrop" + (st.local && b ? "" : " is-off"), onclick: () => busyWhile(saveBtn, saveToFolder) },
          ico("folder"), h("span", { text: "存入本机文件夹" }));
        if (!st.local) setHold(saveBtn, LAN_TIP());
        else if (!b) setHold(saveBtn, "请先生成服务端包");
        right.append(h("div", { class: "tb-fld" }, h("span", { class: "tb-lb", text: "保存形式" }), formSeg.el), saveBtn, impBtn);
        // 存下的是生成的那份：产物对不上现在的选择（回第 2 步改过）时不说「已保存」
        if (st.savedPath && b) right.append(h("div", { class: "tb-env", text: "已保存", "data-tip": st.savedPath }));
      }
    }
    msgEl = h("span", { class: "tb-msg" });
    const strip = h("div", { class: "tb-strip" });
    if (b && !running) {
      strip.append(
        h("span", { class: "tb-res-ok", html: icon("check") }),
        h("span", { class: "tb-res-fn", text: b.fileName, "data-tip": b.fileName }),
        h("span", { class: "tb-res-facts", text: fmtBytes(b.size) }),
        h("span", { class: "tb-sp" }),
        h("span", { class: "tb-res-hk", text: "SHA-1" }),
        h("span", { class: "tb-res-hv", text: b.sha1 }),
        createCopyButton({ text: b.sha1, label: "复制 SHA-1", tip: "复制 SHA-1" }),
        msgEl,
      );
    } else {
      strip.append(msgEl);
    }
    panel.append(coverBlock(), left, right, strip);
    panelHost.replaceChildren(panel);
  }

  // ---------- 导航 ----------

  function syncNav() {
    navBack.disabled = !!st.taskId;
    const v = st.view;
    let label = "下一步";
    let why = "";
    let lead = null;
    let target = null;
    if (busy()) {
      navNext.disabled = true;
      setHold(navNext, "");
      navNext.replaceChildren(h("span", { class: "wbtn-lbl" }, ico("spinner", "tb-spin"),
        st.taskWhat === "verify" ? "验证中" : st.taskWhat === "build" ? "生成中" : "分析中"));
      return;
    }
    navNext.disabled = false;
    if (st.step === 0) {
      if (v?.state === "select") {
        label = "分析此版本";
        if (!analyzeCandidate) why = "请选择游戏版本";
      } else if (!v || v.state !== "ready") why = "请先选择整合包";
    } else if (st.step === 2) {
      if (!verified()) {
        label = "开始验证";
        if (!st.eula) { why = "开服验证前需要同意 Minecraft EULA"; target = "#sp-eula"; }
      }
    } else if (st.step === 3) {
      if (v && v.build && matches(v.build)) { label = "下载服务端包"; lead = "download"; }
      else label = "生成服务端包";
    }
    navNext.replaceChildren(h("span", { class: "wbtn-lbl" }, lead ? ico(lead) : null, label, lead || st.step === 3 ? null : ico("chevronRight")));
    setHold(navNext, why, {
      target,
      onHold: () => {
        setMsg(why);
        if (target) panelHost.querySelector(target)?.classList.add("is-bad");
      },
    });
  }

  function renderStep() {
    if (destroyed) return;
    cleanStep();
    if (!st.view || st.view.state !== "ready") st.step = 0;
    titleEl.textContent = STEPS[st.step];
    if (st.step === 0) renderStep0();
    else if (st.step === 1) renderStep1();
    else if (st.step === 2) renderStep2();
    else renderStep3();
    syncNav();
    if (st.err && st.step > 0) setMsg(st.err.text, st.err.raw);
  }

  // 换一步：上一步底条里的那句报错不跟过去
  function toStep(n) {
    st.step = n;
    st.err = null;
    renderStep();
  }

  function handleBack() {
    if (st.taskId) return;
    if (st.step === 0) {
      router.go(st.fromImport ? "/import/modpack" : "/toolbox");
      return;
    }
    toStep(st.step - 1);
  }

  function handleNext() {
    if (busy()) return;
    const v = st.view;
    if (st.step === 0) {
      if (v?.state === "select") analyzeCandidate?.();
      else if (v && v.state === "ready") toStep(1);
      return;
    }
    if (st.step === 1) { toStep(2); return; }
    if (st.step === 2) {
      if (verified()) { proceedToBuild(); return; }
      if (st.eula) startVerify();
      return;
    }
    if (v.build && matches(v.build)) download();
    else startBuild();
  }

  // ---------- 进页 ----------

  ctx.sub(appInfo, info => {
    if (!info) return;
    const nextLocal = typeof info.local === "boolean" ? info.local : st.local;
    const nextManage = Boolean(info.canManage ?? nextLocal);
    if (nextLocal !== st.local || nextManage !== st.canManage) {
      st.local = nextLocal;
      st.canManage = nextManage;
      renderStep();
    }
  });
  appInfo.load().catch(() => {});

  renderStep();
  ctx.run(async () => {
    let saved = "";
    try { saved = sessionStorage.getItem(SS_KEY) || ""; } catch { /* ignore */ }
    if (incoming) {
      remember(incoming.session);
      if (incoming.taskId) {
        watchTask(incoming.taskId, "analyze");
        renderStep();
        return;
      }
    } else {
      if (!saved) return;
      st.sid = saved;
    }
    await loadView();
    if (destroyed || !st.view) { renderStep(); return; }
    const v = st.view;
    if (v.state === "ready") {
      restorePlan();
      savePlan(); // 还原出来的才是现在的选择：不改就再跑任务、中途离开时，回来别被更早记下的盖掉
    }
    if (v.busy && v.taskId) {
      watchTask(v.taskId, v.busy);
      st.step = v.busy === "verify" ? 2 : v.busy === "build" ? 3 : 0;
    } else if (v.state === "ready") {
      const rec = latestRecord(v);
      st.step = !rec ? 1 : rec === v.build ? 3 : 2;
    }
    renderStep();
  });

  return () => {
    destroyed = true;
    if (stopPoll) stopPoll();
    cleanStep();
  };
}
