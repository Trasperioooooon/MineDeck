// 导入地图存档（#/import/map，原版 4 步 / 非原版 5 步）：
// 选择地图存档（压缩包拖放上传 / 本机路径与挑文件夹 / B3-11 从启动器中查找）
// → 选择核心（B3-12 禁用代理端与旧于地图的游戏版本 + /api/world/plan 核对与升级确认开关）
// → [非原版] 选择模组 / 插件（待装清单）
// → 配置服务器参数（从 level.dat 预填名称、模式、难度、极限模式与图标）
// → 配置联机与访问 → POST /api/instances（附带 worldPlan / worldAck 与 B3-20 待装清单衔接）。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, localOnly } from "../../core/env.js";
import { openURL } from "../../core/host.js";
import { go } from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { CORES as PIXEL_CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { openModal } from "../../kit/confirm.js";
import { setHold } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip, showTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { createMemGrid } from "../../parts/mem-grid.js";
import { createModCart } from "../../parts/mod-cart.js";
import { createNetPanel } from "../../parts/net-panel.js";
import {
  coreLabel,
  createCorePicker,
  fetchLatestBuild,
  nounOfCore,
} from "../stage3-shared/core-picker.js";
import { createCoverCard } from "../stage3-shared/cover-card.js";
import {
  consumePendingDraft,
  saveFormDraft,
  saveModCartHandoff,
  saveTaskMeta,
} from "../stage3-shared/handoff.js";
import {
  renderPathDisplay,
  resolveServersRoot,
  rootPickWhy,
  validateServerName,
} from "../stage3-shared/path-name.js";
import { createWhoBar } from "../stage3-shared/whitelist-chips.js";
import {
  bindArchiveDrop,
  createUploadProgress,
  fmtBytes,
  fmtRelTime,
  memInfoFromApp,
  readFrpsFromInfo,
  validPortNum,
} from "./index.js";

const EULA_URL = "https://aka.ms/MinecraftEULA";
const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

const GAME_TYPES = ["survival", "creative", "adventure", "spectator"];
const GAME_TYPE_LABELS = { survival: "生存", creative: "创造", adventure: "冒险", spectator: "旁观" };
const DIFFICULTIES = ["peaceful", "easy", "normal", "hard"];
const DIFF_LABELS = { peaceful: "和平", easy: "简单", normal: "普通", hard: "困难" };
const DIM_LABELS = {
  "minecraft:overworld": "主世界",
  "minecraft:the_nether": "下界",
  "minecraft:the_end": "末地",
};

function candBlocked(c) {
  return !!(c && Array.isArray(c.issues) && c.issues.some(x => x.sev === "block"));
}

export function mountMap(ctx) {
  const restored = consumePendingDraft("/import/map", "map");

  const st = {
    stepId: restored?.scan ? (restored.stepId || "core") : "source",
    scan: restored?.scan || null,
    candidateId: restored?.candidateId || "",
    pickedSave: null,
    pathInput: restored?.pathInput || "",
    showLaunchers: false,
    launchersLoading: false,
    launchersErr: "",
    launchers: null,
    uploading: false,
    scanning: false,
    sourceErr: "",
    core: restored?.core || "paper",
    mc: restored?.mc || "",
    needsUpgrade: false,
    plan: null,
    planLoading: false,
    planErr: "",
    worldAck: false,
    verLoading: false,
    cartSummary: restored?.cartSummary
      ? {
          ...restored.cartSummary,
          items: Array.isArray(restored.cartSummary.items) ? restored.cartSummary.items.slice() : [],
          local: Array.isArray(restored.cartSummary.local) ? restored.cartSummary.local.slice() : [],
        }
      : { total: 0, items: [], local: [] },
    lastAddonFamily: restored?.lastAddonFamily || "",
    prefilledCand: "",
    name: restored?.name || "",
    motd: restored?.motd || "",
    icon: restored?.icon || "",
    xmxMb: Number(restored?.xmxMb) || 4096,
    root: restored?.root || "",
    port: restored?.port ? String(restored.port) : "",
    portBusyMsg: "",
    difficulty: restored?.difficulty || "easy",
    gamemode: restored?.gamemode || "survival",
    allowFlight: restored?.allowFlight ?? "1",
    eula: !!restored?.eula,
    onlineMode: !!restored?.onlineMode,
    whiteList: !!restored?.whiteList,
    whitelistPlayers: Array.isArray(restored?.whitelistPlayers) ? restored.whitelistPlayers.slice() : [],
    via: restored?.via || "lan",
    lanBroadcast: restored?.lanBroadcast !== false,
    frpsOn: !!restored?.frpsOn,
    remotePort: restored?.remotePort || "",
    tunnel: restored?.tunnel || null,
    restoredDraft: !!restored?.restoredDraft,
    submitting: false,
    created: false,
  };

  // 所有部件句柄提前声明，避免 ctx.sub 同步回调触发 TDZ
  let stepCtx = null;
  let corePicker = null;
  let modCart = null;
  let coverCard = null;
  let memGrid = null;
  let netPanel = null;
  let whoBar = null;
  let listScroll = null;
  let candScroll = null;
  let portInp = null;
  let portStEl = null;
  let portNoteEl = null;
  let pathTxtEl = null;
  let pathBtnEl = null;
  let pathNoteEl = null;
  let eulaRowEl = null;
  let mchkEl = null;
  let uploadAc = null;
  let planReqTok = 0;
  let cartClearSeq = 0;
  let cartClearPromise = null;

  function clearDraftCart() {
    const seq = ++cartClearSeq;
    st.cartSummary = { total: 0, items: [], local: [] };
    const p = ctx.api.post("/api/modcart/clear", {})
      .catch(e => { if (!isLeft(e)) { /* 忽略清理偶发异常 */ } })
      .finally(() => {
        if (cartClearSeq === seq && cartClearPromise === p) cartClearPromise = null;
      });
    cartClearPromise = p;
    return p;
  }

  let memInfo = memInfoFromApp(appInfo.value);
  let serversDir = resolveServersRoot(appInfo.value);
  let isLocal = appInfo.value?.local !== false;
  let canManage = Boolean(appInfo.value?.canManage ?? isLocal);
  let globalFrps = readFrpsFromInfo(appInfo.value);
  let srcLinux = null; // 选地图那一步上次照哪个平台画的（还没画过是 null）：平台晚到时（登录前就装上了这一页）重画那一步

  ctx.sub(appInfo, info => {
    if (!info) return;
    if (typeof info.local === "boolean") isLocal = info.local;
    canManage = Boolean(info.canManage ?? isLocal);
    serversDir = resolveServersRoot(info, serversDir);
    if (!(memInfo.ramMb > 0)) {
      const fromApp = memInfoFromApp(info);
      if (fromApp.ramMb > 0) {
        memInfo = fromApp;
        if (memGrid) memGrid.setMemInfo(memInfo);
      }
    }
    globalFrps = readFrpsFromInfo(info);
    if (pathTxtEl) paintPathDisplay();
    if (netPanel) {
      netPanel.setFrps(globalFrps);
      netPanel.setLocal(canManage);
    }
    if (srcLinux !== null && env.isLinux !== srcLinux && st.stepId === "source" && !st.uploading && !st.scanning) renderStep0();
  });
  ctx.sub(servers, () => {
    if (st.stepId === "config") syncNav();
  });

  appInfo.load().catch(() => {});
  servers.load().catch(() => {});

  ctx.run(async () => {
    const [mcRes, portRes] = await Promise.allSettled([
      ctx.api.get("/api/memcap"),
      st.port ? Promise.resolve(null) : ctx.api.get("/api/ports/suggest?from=25565"),
    ]);
    if (mcRes.status === "fulfilled" && mcRes.value) {
      memInfo = mcRes.value;
      st.xmxMb = Math.min(st.xmxMb, memInfo.capMb || st.xmxMb);
      if (memGrid) {
        memGrid.setMemInfo(memInfo);
        memGrid.setValue(st.xmxMb, { silent: true });
      }
    } else if (mcRes.status === "rejected" && !isLeft(mcRes.reason)) {
      memInfo = { ...memInfo, loadFailed: true };
      if (memGrid) memGrid.setMemInfo(memInfo);
      toastErr("读取系统内存信息失败", mcRes.reason);
    }
    if (portRes.status === "fulfilled" && portRes.value && !st.port) {
      st.port = String(portRes.value.port || 25565);
      if (portInp) { portInp.value = st.port; paintPortStatus(); }
    }
  });

  const qEl = h("h1", { class: "s3-q", id: "imp-q" });
  const qsubEl = h("p", { class: "s3-qsub", id: "imp-qsub", hidden: true });
  const stageEl = h("div", { class: "s3-stage", id: "imp-stage" });
  ctx.el.replaceChildren(h("div", { class: "s3-page" }, qEl, qsubEl, stageEl));

  function stepsList() {
    return st.core === "vanilla"
      ? ["source", "core", "config", "net"]
      : ["source", "core", "cart", "config", "net"];
  }

  function currentCand() {
    if (!st.scan || !Array.isArray(st.scan.candidates)) return null;
    return st.scan.candidates.find(c => c.id === st.candidateId) || null;
  }

  function hasUsableScan() {
    if (!st.scan || st.scan.kind !== "java-world") return false;
    const c = currentCand();
    return !!(c && !candBlocked(c));
  }

  function discardScan(scan) {
    if (!scan || !scan.id) return;
    ctx.api.post("/api/world/discard", { scanId: scan.id }, { keepalive: true }).catch(() => {});
  }

  function endStepCtx() {
    if (corePicker) { corePicker.destroy(); corePicker = null; }
    if (modCart) { modCart.destroy(); modCart = null; }
    if (memGrid) { memGrid.destroy(); memGrid = null; }
    if (netPanel) { netPanel.destroy(); netPanel = null; }
    if (whoBar) { whoBar.destroy(); whoBar = null; }
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    if (candScroll) { candScroll.destroy(); candScroll = null; }
    coverCard = portInp = portStEl = portNoteEl = pathTxtEl = pathBtnEl = pathNoteEl = eulaRowEl = mchkEl = null;
    if (stepCtx) { stepCtx.end(); stepCtx = null; }
  }

  function applyScan(scan) {
    st.scan = scan;
    st.plan = null;
    st.planErr = "";
    st.worldAck = false;
    st.showLaunchers = false;
    st.prefilledCand = "";
    const usable = (scan.candidates || []).find(c => !candBlocked(c));
    st.candidateId = usable ? usable.id : (scan.candidates?.[0]?.id || "");
    if (!st.restoredDraft || !st.mc) {
      if (usable && usable.meta?.versionName) {
        st.mc = usable.meta.versionName;
      } else {
        st.mc = "";
      }
    }
  }

  function prefillFromCandidate(cand) {
    if (!cand) return;
    const key = `${st.scan?.id || ""}:${cand.id}`;
    if (st.prefilledCand === key) return;
    st.prefilledCand = key;
    const m = cand.meta || {};
    if (st.restoredDraft) {
      if (!st.name.trim()) st.name = m.levelName || cand.folderName || st.pickedSave?.name || "导入的地图服";
      if (!st.icon) st.icon = cand.icon || st.pickedSave?.icon || "";
      if (m.hardcore) {
        st.gamemode = "survival";
        st.difficulty = "hard";
      }
      st.xmxMb = Math.max(512, Math.min(st.xmxMb || 4096, memInfo.capMb || 65536));
      st.restoredDraft = false;
      return;
    }
    st.name = m.levelName || cand.folderName || st.pickedSave?.name || "导入的地图服";
    st.icon = cand.icon || st.pickedSave?.icon || "";
    if (m.hardcore) {
      st.gamemode = "survival";
      st.difficulty = "hard";
    } else {
      if (m.hasGameType && GAME_TYPES[m.gameType]) st.gamemode = GAME_TYPES[m.gameType];
      if (m.hasDifficulty && DIFFICULTIES[m.difficulty]) st.difficulty = DIFFICULTIES[m.difficulty];
    }
  }

  function syncNav() {
    const list = stepsList();
    const idx = Math.max(0, list.indexOf(st.stepId));
    const isLast = idx === list.length - 1;
    let disabled = st.submitting || st.uploading || st.scanning;
    let why = "";

    if (st.stepId === "source") {
      if (!hasUsableScan()) {
        disabled = true;
        why = st.uploading ? "正在上传并检测地图"
          : st.scanning ? "正在扫描地图文件夹"
          : st.scan ? "当前选择的来源无法作为 Java 版地图导入"
          : "请先选择地图";
      }
    } else if (st.stepId === "core") {
      const needAck = !!(st.plan?.needConfirm || st.needsUpgrade);
      if (st.verLoading) { disabled = true; why = "正在加载版本列表"; }
      else if (!st.core || !st.mc) { disabled = true; why = "请先选择服务器核心和游戏版本"; }
      else if (st.planLoading) { disabled = true; why = "正在核对地图版本兼容性"; }
      else if (st.planErr || !st.plan) { disabled = true; why = st.planErr || "尚未生成地图导入计划"; }
      else if (st.plan.blocked) { disabled = true; why = "当前核心或版本无法加载这张地图"; }
      else if (needAck && !st.worldAck) { disabled = true; why = "请先确认地图升级或兼容提醒"; }
    } else if (st.stepId === "config") {
      const nameErr = validateServerName(st.name, servers.value);
      if (nameErr) { disabled = true; why = nameErr; }
      else if (!validPortNum(st.port)) { disabled = true; why = "端口需为 1～65535 的整数"; }
      else if (!st.eula) { disabled = true; why = "开服前需要同意 EULA"; }
    } else if (st.stepId === "net" && netPanel) {
      const nWhy = netPanel.getWhy();
      if (nWhy) { disabled = true; why = nWhy; }
    }

    ctx.shell?.setWizard({
      back: {
        label: "上一步",
        icon: true,
        disabled: st.submitting,
        onClick: () => {
          if (st.submitting) return;
          if (idx > 0) {
            st.stepId = list[idx - 1];
            renderStep();
          } else if (st.showLaunchers) {
            st.showLaunchers = false;
            renderStep0();
            syncNav();
          } else {
            go("/new");
          }
        },
      },
      next: {
        label: isLast ? (st.submitting ? "正在创建…" : "创建服务器") : "下一步",
        icon: !isLast,
        disabled,
        why,
        onClick: () => {
          if (st.submitting || st.uploading || st.scanning) return;
          if (st.stepId === "source") {
            if (!hasUsableScan()) {
              const target = stageEl.querySelector(".imp-dz, .imp-srcp");
              if (target) shake(target);
              return;
            }
            st.stepId = "core";
            renderStep();
            return;
          }
          if (st.stepId === "core") {
            const needAck = !!(st.plan?.needConfirm || st.needsUpgrade);
            if (!st.plan || st.plan.blocked || (needAck && !st.worldAck)) {
              if (mchkEl) shake(mchkEl);
              return;
            }
            st.stepId = stepsList()[2];
            renderStep();
            return;
          }
          if (st.stepId === "cart") {
            st.stepId = "config";
            renderStep();
            return;
          }
          if (st.stepId === "config") {
            if (!validateConfig()) return;
            st.stepId = "net";
            renderStep();
            return;
          }
          submitCreate();
        },
      },
      steps: {
        total: list.length,
        current: idx,
        onSelect: targetIdx => {
          if (st.submitting || targetIdx === idx) return;
          if (targetIdx < idx) {
            st.stepId = list[targetIdx];
            renderStep();
          }
        },
      },
    });
  }

  // ---- Step 0: 选择地图存档 ----
  async function uploadArchive(file) {
    if (!file || st.uploading || st.scanning) return;
    if (st.scan) { discardScan(st.scan); st.scan = null; }
    st.pickedSave = null;
    st.uploading = true;
    st.sourceErr = "";
    renderStep0();
    syncNav();

    const up = createUploadProgress(file.name || "world.zip", () => { if (uploadAc) uploadAc.abort(); });
    const dz = stageEl.querySelector(".imp-dz");
    if (dz) {
      dz.classList.add("is-busy");
      dz.replaceChildren(up.el);
    }

    uploadAc = new AbortController();
    const form = new FormData();
    form.append("file", file, file.name);
    try {
      const scan = await ctx.api.upload("/api/world/upload", form, {
        signal: uploadAc.signal,
        onProgress: (loaded, total) => up.setProgress(loaded, total),
      });
      up.setScanning();
      st.uploading = false;
      applyScan(scan);
      renderStep0();
      syncNav();
    } catch (e) {
      st.uploading = false;
      if (isLeft(e)) return;
      st.sourceErr = e.name === "AbortError" ? "" : (e.raw || e.message || "检测地图文件失败");
      renderStep0();
      syncNav();
    } finally {
      uploadAc = null;
    }
  }

  async function scanLocalPath(rawPath, fromSave = null) {
    const pth = String(rawPath || "").trim();
    if (!pth || st.uploading || st.scanning) return;
    if (st.scan) { discardScan(st.scan); st.scan = null; }
    st.pickedSave = fromSave;
    st.pathInput = pth;
    st.scanning = true;
    st.sourceErr = "";
    renderStep0();
    syncNav();
    try {
      const scan = await ctx.api.post("/api/world/scan", { path: pth });
      st.scanning = false;
      applyScan(scan);
      renderStep0();
      syncNav();
    } catch (e) {
      st.scanning = false;
      if (isLeft(e)) return;
      st.sourceErr = e.raw || e.message || "扫描地图文件夹失败";
      st.showLaunchers = false;
      renderStep0();
      syncNav();
    }
  }

  async function loadLaunchers() {
    st.showLaunchers = true;
    st.launchersLoading = true;
    st.launchersErr = "";
    renderStep0();
    syncNav();
    try {
      const data = await ctx.api.get("/api/world/launchers");
      st.launchersLoading = false;
      st.launchers = data || { roots: [], saves: [] };
      renderStep0();
      syncNav();
    } catch (e) {
      st.launchersLoading = false;
      if (isLeft(e)) return;
      st.launchersErr = e.raw || e.message || "未能扫描启动器存档";
      renderStep0();
      syncNav();
    }
  }

  async function openReadme(file) {
    if (!st.scan || !st.candidateId) return;
    try {
      const res = await ctx.api.post("/api/world/readme", {
        scanId: st.scan.id,
        candidate: st.candidateId,
        file,
      });
      const pre = h("pre", { class: "imp-readme-pre", text: (res && res.text) || "（说明文件为空）" });
      openModal({
        title: file.split(/[\\/]/).pop() || "地图说明",
        width: 560,
        extra: pre,
        buttons: [{ key: "ok", label: "关闭", tone: "primary" }],
      });
    } catch (e) {
      if (!isLeft(e)) toastErr("读取地图说明失败", e);
    }
  }

  function renderLaunchersView() {
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    const backBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      onclick: () => { st.showLaunchers = false; renderStep0(); syncNav(); },
    }, h("span", { html: icon("arrowLeft") }), h("span", { text: "返回" }));

    const refBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": "重新扫描启动器存档",
      "data-tip": "重新扫描",
      html: icon("refresh"),
      onclick: () => loadLaunchers(),
    });

    const bar = h("div", { class: "imp-sv-bar" },
      backBtn,
      h("span", { class: "imp-sv-title", text: "从启动器中选择单人存档" }),
      h("span", { class: "k-sp" }),
      refBtn,
    );

    const head = h("div", { class: "imp-svh" },
      h("span", { text: "存档" }),
      h("span", { text: "游戏版本" }),
      h("span", { text: "最后游玩" }),
      h("span", { text: "大小" }),
    );

    const bodyList = h("div", { id: "imp-launcher-list" });
    if (st.launchersLoading) {
      bodyList.appendChild(h("div", { class: "imp-svr-empty", text: "正在扫描本机启动器中的单人存档…" }));
    } else if (st.launchersErr) {
      bodyList.appendChild(h("div", { class: "imp-svr-empty is-bad", text: st.launchersErr }));
    } else {
      const roots = Array.isArray(st.launchers?.roots) ? st.launchers.roots : [];
      const saves = Array.isArray(st.launchers?.saves) ? st.launchers.saves : [];
      const matched = new Set();

      const renderGroup = (label, dirPath, custom, groupSaves, emptyText) => {
        const rmBtn = custom
          ? h("button", {
              type: "button",
              class: "k-btn-ico",
              "aria-label": `移除 ${label}`,
              "data-tip": "移除这个启动器目录",
              "data-remove-root": dirPath,
              html: icon("x"),
              onclick: async () => {
                try {
                  const res = await ctx.api.del(`/api/world/launchers?path=${encodeURIComponent(dirPath)}`);
                  st.launchers = res || { roots: [], saves: [] };
                  renderStep0();
                } catch (e) { if (!isLeft(e)) toastErr("移除目录失败", e); }
              },
            })
          : null;

        const grp = h("div", { class: "imp-sgrp", "data-root-path": dirPath },
          h("div", { class: "imp-sgh" },
            h("span", { text: label }),
            h("span", { class: "imp-sgh-src", text: dirPath, "data-tip": dirPath }),
            h("span", { class: "k-sp" }),
            rmBtn,
          ),
        );

        if (!groupSaves.length) {
          grp.appendChild(h("div", { class: "imp-svr-empty", text: emptyText || "未发现单人存档" }));
        } else {
          for (const sv of groupSaves) {
            const dis = !!sv.disabledReason;
            const note = sv.disabledNote || (dis ? "当前存档无法导入" : "");
            const ic = h("span", { class: "imp-svr-ic" },
              sv.icon ? h("img", { src: sv.icon, alt: "" }) : null,
            );
            if (!sv.icon) ic.innerHTML = icon("map");
            const row = h("button", {
              type: "button",
              class: "imp-svr" + (dis ? " is-dis" : ""),
              "data-save-folder": sv.folder || "",
              "data-disabled-reason": sv.disabledReason || "",
              "aria-disabled": dis ? "true" : undefined,
              "data-tip": note || sv.path,
              onclick: () => {
                if (dis) { showTip(row, note); return; }
                scanLocalPath(sv.path, sv);
              },
            },
              h("span", { class: "imp-svr-nm" }, ic, h("b", { text: sv.name || sv.folder })),
              h("span", { class: "imp-svr-v", text: sv.mcVersion || "未知" }),
              h("span", { class: "imp-svr-t", text: fmtRelTime(sv.lastPlayed) }),
              h("span", { class: "imp-svr-sz", text: fmtBytes(sv.sizeBytes) }),
            );
            grp.appendChild(row);
          }
        }
        bodyList.appendChild(grp);
      };

      for (const r of roots) {
        const low = String(r.path || "").toLowerCase();
        const gs = saves.filter(sv => {
          const ok = String(sv.sourceDir || "").toLowerCase() === low;
          if (ok) matched.add(sv);
          return ok;
        });
        renderGroup(r.label || r.path, r.path, !!r.custom, gs, r.exists === false ? "目录不存在" : "未发现单人存档");
      }
      const rest = saves.filter(sv => !matched.has(sv));
      if (rest.length) renderGroup("其他存档", "", false, rest);
      if (!roots.length && !rest.length) {
        // Linux 上没有「添加启动器文件夹…」（弹不出选文件夹的框），不说「点下方」
        bodyList.appendChild(h("div", { class: "imp-svr-empty", text: env.isLinux ? "未检测到常见启动器目录" : "未检测到常见启动器目录，可点下方手动添加" }));
      }
    }

    const wrap = h("div", { class: "s3-lwrap" }, bodyList);
    const addBtn = env.isLinux ? null : h("button", { // Linux 上弹不出选文件夹的框：不出这一颗（作者 12-16 定）
      type: "button",
      class: "imp-sv-add",
      id: "imp-launcher-add",
      onclick: async () => {
        try {
          const picked = await ctx.api.post("/api/pickdir", { title: "选择启动器或 .minecraft 文件夹" });
          if (picked && picked.path) {
            const res = await ctx.api.post("/api/world/launchers", { path: picked.path });
            st.launchers = res || st.launchers;
            renderStep0();
          }
        } catch (e) { if (!isLeft(e)) toastErr("添加启动器目录失败", e); }
      },
    }, h("span", { html: icon("plus") }), h("span", { text: "添加启动器文件夹…" }));

    stageEl.replaceChildren(h("div", { class: "imp-srcp is-tall" },
      h("div", { class: "imp-svcol" }, bar, head, wrap, addBtn),
    ));
    listScroll = attachVScroll(wrap);
  }

  function renderScanResultView() {
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    if (candScroll) { candScroll.destroy(); candScroll = null; }
    const s = st.scan;
    const resetScan = () => {
      discardScan(s);
      st.scan = null;
      st.candidateId = "";
      st.pickedSave = null;
      st.sourceErr = "";
      renderStep0();
      syncNav();
    };

    if (s.kind !== "java-world" || !(s.candidates || []).some(c => !candBlocked(c))) {
      const blockMsgs = [
        ...(s.issues || []).filter(x => x.sev === "block").map(x => x.msg),
        ...(s.candidates || []).flatMap(c => (c.issues || []).filter(x => x.sev === "block").map(x => x.msg)),
      ];
      const msg = blockMsgs[0] || "这个来源不是可用的 Java 版地图存档";
      const altBtn = s.kind === "modpack"
        ? h("button", {
            type: "button",
            class: "k-btn k-btn-pri k-btn-sm",
            text: "前往导入整合包",
            onclick: () => { discardScan(s); st.scan = null; go("/import/modpack"); },
          })
        : null;
      if (altBtn && !canManage) setHold(altBtn, localOnly("导入整合包仅支持在本机操作"));
      stageEl.replaceChildren(h("div", { class: "imp-srcp is-tall" },
        h("div", { class: "imp-zone" },
          h("div", { class: "imp-dz is-bad is-busy" },
            h("div", { class: "imp-dzc" },
              h("span", { class: "imp-dzi is-bad", html: icon("warn") }),
              h("b", { class: "imp-dzt", text: "无法导入这张地图" }),
              h("div", { class: "imp-dzs is-bad", text: msg }),
              h("div", { class: "imp-dz-acts" },
                altBtn,
                h("button", { type: "button", class: "k-btn k-btn-sm", text: "重新选择", onclick: resetScan }),
              ),
            ),
          ),
        ),
      ));
      return;
    }

    const cand = currentCand() || s.candidates.find(c => !candBlocked(c));
    const m = cand.meta || {};
    const iconUrl = cand.icon || st.pickedSave?.icon || "";
    const cava = h("span", { class: "imp-cava" + (iconUrl ? " is-img" : ""), "data-core": "vanilla" },
      iconUrl ? h("img", { src: iconUrl, alt: "" }) : null,
    );
    if (!iconUrl) cava.innerHTML = pixelSvg("vanilla", 32);

    const dimNames = (cand.dimensions || []).map(d => DIM_LABELS[d.id] || d.id).join("、") || "主世界";
    const subParts = [
      m.versionName ? `MC ${m.versionName}` : "版本未知",
      fmtBytes(cand.bytes),
      dimNames,
    ];
    const cov = h("div", { class: "imp-cov", "data-core": "vanilla" },
      cava,
      h("div", { class: "imp-ct" },
        h("div", { class: "imp-cn", text: m.levelName || cand.folderName || s.source?.name || "地图存档" }),
        h("div", { class: "imp-cs", text: subParts.join(" · ") }),
      ),
      h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": "重新选择地图",
        "data-tip": "重新选择地图",
        html: icon("x"),
        onclick: resetScan,
      }),
    );

    const facts = h("dl", { class: "imp-facts" },
      h("dt", { text: "保存版本" }), h("dd", { class: "imp-mono", text: m.versionName || "未记录" }),
      h("dt", { text: "包含维度" }), h("dd", { text: dimNames }),
      h("dt", { text: "默认模式" }), h("dd", { text: m.hardcore ? "极限模式（困难生存）" : (m.hasGameType ? (GAME_TYPE_LABELS[GAME_TYPES[m.gameType]] || "未知") : "未记录") }),
      h("dt", { text: "难度" }), h("dd", { text: m.hardcore ? "困难（锁定）" : (m.hasDifficulty ? (DIFF_LABELS[DIFFICULTIES[m.difficulty]] || "未知") : "未记录") }),
      h("dt", { text: "大小与文件" }), h("dd", { class: "imp-mono", text: `${fmtBytes(cand.bytes)} · ${cand.files || 0} 个文件` }),
      cand.datapacks?.length ? h("dt", { text: "自带数据包" }) : null,
      cand.datapacks?.length ? h("dd", { text: cand.datapacks.join("、") }) : null,
    );

    const readmeRow = Array.isArray(cand.readme) && cand.readme.length
      ? h("div", { class: "imp-readme-row" },
          ...cand.readme.map(f => h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            onclick: () => openReadme(f),
          }, h("span", { html: icon("doc") }), h("span", { text: `查看说明：${f.split(/[\\/]/).pop()}` }))),
        )
      : null;

    const allIssues = [...(s.issues || []).filter(x => x.code !== "multi"), ...(cand.issues || [])];
    const notesEl = h("div", { class: "imp-notes" },
      ...allIssues.slice(0, 4).map(it => {
        const cls = it.sev === "block" ? " is-bad" : (it.sev === "warn" || it.sev === "confirm" ? " is-warn" : "");
        return h("div", { class: "imp-nt" + cls },
          h("span", { html: icon(cls ? "warn" : "info") }),
          h("span", { text: it.msg }),
        );
      }),
    );

    const detailBody = h("div", null, facts, readmeRow, notesEl);
    const detailWrap = h("div", { class: "s3-lwrap" }, detailBody);
    const detailCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "地图信息" }),
      detailWrap,
    );

    let colsNode;
    let candWrap = null;
    if (s.candidates.length > 1) {
      const cList = h("div", { class: "imp-cand-list", role: "radiogroup", "aria-label": "选择要导入的地图" });
      for (const c of s.candidates) {
        const blk = candBlocked(c);
        const on = c.id === cand.id;
        const why = blk ? ((c.issues || []).find(x => x.sev === "block")?.msg || "此地图损坏，无法导入") : "";
        const row = h("button", {
          type: "button",
          role: "radio",
          "aria-checked": String(on),
          "aria-disabled": blk ? "true" : undefined,
          "data-tip": why || c.root || c.folderName,
          class: "imp-cand-row" + (on ? " is-on" : "") + (blk ? " is-dis" : ""),
          onclick: () => {
            if (blk) { showTip(row, why); return; }
            st.candidateId = c.id;
            st.mc = c.meta?.versionName || "";
            st.plan = null;
            st.worldAck = false;
            st.prefilledCand = "";
            renderStep0();
            syncNav();
          },
        },
          h("span", { class: "imp-cand-name", text: c.meta?.levelName || c.folderName }),
          h("span", { class: "imp-cand-sub", text: blk ? "无法导入" : (c.meta?.versionName || fmtBytes(c.bytes)) }),
        );
        cList.appendChild(row);
      }
      candWrap = h("div", { class: "s3-lwrap" }, cList);
      const candCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: `包含 ${s.candidates.length} 张地图` }),
        candWrap,
      );
      colsNode = h("div", { class: "imp-scols is-c2a" }, candCol, detailCol);
    } else {
      colsNode = h("div", { class: "imp-scols is-c1" }, detailCol);
    }

    stageEl.replaceChildren(h("div", { class: "imp-srcp is-tall" }, cov, colsNode));
    listScroll = attachVScroll(detailWrap);
    if (candWrap) candScroll = attachVScroll(candWrap);
  }

  function renderStep0() {
    srcLinux = env.isLinux;
    qEl.textContent = "选择地图以进行下一步";
    if (st.restoredDraft && !st.scan && !st.showLaunchers) {
      qEl.classList.add("has-sub");
      qsubEl.textContent = "请重新选择地图存档，已填写的配置将保留";
      qsubEl.hidden = false;
    } else {
      qEl.classList.remove("has-sub");
      qsubEl.hidden = true;
    }

    if (st.scan) { renderScanResultView(); return; }
    if (st.showLaunchers) { renderLaunchersView(); return; }

    const fileInp = h("input", {
      type: "file",
      class: "k-sr",
      accept: ".zip,.tar.gz,.tgz,.mcworld",
      "aria-label": "选择地图压缩包",
      onchange: () => {
        const f = fileInp.files && fileInp.files[0];
        fileInp.value = "";
        if (f) uploadArchive(f);
      },
    });

    const dz = h("div", {
      class: "imp-dz" + (st.sourceErr ? " is-bad" : "") + (st.scanning ? " is-busy" : ""),
      tabindex: "0",
      role: "button",
      "aria-label": "拖入地图压缩包，或点击选择",
      "data-tip": "支持下载的冒险、空岛、跑酷地图，以及单人存档或旧服存档。压缩包内存在多层嵌套或附带说明与资源包时均可识别；包含多张地图时将列出供选择",
      onclick: () => { if (!st.uploading && !st.scanning) fileInp.click(); },
      onkeydown: e => { if ((e.key === "Enter" || e.key === " ") && !st.uploading && !st.scanning) { e.preventDefault(); fileInp.click(); } },
    },
      h("div", { class: "imp-dzc" },
        h("span", {
          class: "imp-dzi" + (st.sourceErr ? " is-bad" : ""),
          html: icon(st.scanning ? "spinner" : (st.sourceErr ? "warn" : "map"), st.scanning ? "k-spin" : ""),
        }),
        h("b", {
          class: "imp-dzt",
          text: st.scanning ? "正在扫描地图文件夹…"
            : st.sourceErr ? "未能识别这张地图"
            : "拖入地图压缩包，或点击选择",
        }),
        h("div", {
          class: "imp-dzs" + (st.sourceErr ? " is-bad" : ""),
          text: st.sourceErr || ".zip · 最大 8 GB",
        }),
      ),
    );
    // A4：仅允许压缩包拖放；文件夹统一走 /api/pickdir 与路径输入框
    bindArchiveDrop(dz, file => uploadArchive(file));

    const pathInp = h("input", {
      type: "text",
      id: "imp-map-path",
      value: st.pathInput,
      placeholder: !isLocal ? localOnly("选择本机文件夹仅支持在本机操作，请上方上传 .zip")
        : env.isLinux ? "输入服务器上地图文件夹的完整路径" // Linux 上右侧没有选文件夹的键
        : "输入本机地图文件夹路径，或点右侧选择文件夹",
      disabled: !isLocal || st.scanning,
      "aria-label": "本机地图文件夹路径",
      oninput: () => { st.pathInput = pathInp.value; },
      onkeydown: e => { if (e.key === "Enter" && st.pathInput.trim()) scanLocalPath(st.pathInput); },
    });

    const pickDirBtn = env.isLinux ? null : h("button", { // Linux 上弹不出选文件夹的框：不出这一颗，路径照样能手填
      type: "button",
      class: "k-btn-ico",
      "aria-label": "选择地图文件夹",
      "data-tip": isLocal ? "选择本机地图文件夹" : localOnly("仅支持在本机操作"),
      disabled: !isLocal || st.scanning,
      html: icon("folder"),
      onclick: async () => {
        if (env.isLinux) return; // 平台晚到、这一颗还没来得及拿掉
        try {
          const res = await ctx.api.post("/api/pickdir", { title: "选择地图存档文件夹" });
          if (res && res.path) {
            st.pathInput = res.path;
            pathInp.value = res.path;
            scanLocalPath(res.path);
          }
        } catch (e) { if (!isLeft(e)) toastErr("选择文件夹失败", e); }
      },
    });

    const scanBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      text: "检测",
      disabled: !isLocal || st.scanning,
      onclick: () => {
        if (!st.pathInput.trim()) { shake(prow); pathInp.focus(); return; }
        scanLocalPath(st.pathInput);
      },
    });

    const prow = h("div", { class: "imp-prow" + (st.sourceErr ? " is-bad" : "") },
      h("span", { html: icon("folder") }),
      pathInp,
      pickDirBtn,
      scanBtn,
    );

    const launchBtn = h("button", {
      type: "button",
      class: "imp-lfind",
      id: "imp-map-launchers",
      "aria-disabled": !isLocal ? "true" : undefined,
      "data-tip": !isLocal ? localOnly("扫描本机启动器存档仅支持在本机操作") : "自动扫描官方启动器、HMCL、PCL 等单人游戏存档",
      onclick: () => {
        if (!isLocal) { showTip(launchBtn, localOnly("扫描本机启动器存档仅支持在本机操作")); return; }
        loadLaunchers();
      },
    }, h("span", { html: icon("launcher") }), h("span", { text: "从启动器中查找" }));

    stageEl.replaceChildren(h("div", { class: "imp-srcp is-tall" },
      h("div", { class: "imp-zone" }, dz),
      h("div", { class: "imp-srow" }, prow, launchBtn),
      fileInp,
    ));
  }

  // ---- Step 1: 选择服务器核心（B3-12）----
  function paintPlanCheck() {
    if (!mchkEl) return;
    mchkEl.classList.remove("is-bad");
    if (!st.core || !st.mc || st.planLoading) {
      mchkEl.replaceChildren(h("span", { class: "imp-mchk-warn", text: st.planLoading ? "正在核对地图与版本兼容性…" : "请选择服务器核心与游戏版本" }));
      return;
    }
    if (st.planErr) {
      mchkEl.classList.add("is-bad");
      mchkEl.replaceChildren(
        h("span", { class: "imp-mchk-bad" }, h("span", { html: icon("warn") }), h("span", { text: st.planErr })),
        h("button", { type: "button", class: "k-btn k-btn-sm", text: "重试", onclick: () => requestPlan() }),
      );
      return;
    }
    if (!st.plan) {
      mchkEl.replaceChildren();
      return;
    }
    if (st.plan.blocked) {
      mchkEl.classList.add("is-bad");
      const blk = (st.plan.issues || []).find(x => x.sev === "block");
      mchkEl.replaceChildren(
        h("span", { class: "imp-mchk-bad" },
          h("span", { html: icon("warn") }),
          h("span", { text: blk?.msg || "此核心与版本无法安全加载这张地图" }),
        ),
      );
      return;
    }
    const needAck = !!(st.plan.needConfirm || st.needsUpgrade);
    if (needAck) {
      const confirmIssue = (st.plan.issues || []).find(x => x.sev === "confirm");
      const label = (st.plan.relation === "older" || st.needsUpgrade)
        ? `我已了解：地图将在首次启动时升级至 ${st.mc}（升级后无法退回旧版本）`
        : `我已了解兼容提醒，仍使用 ${coreLabel(st.core)} ${st.mc} 创建服务器`;
      const sw = createSwitch({
        label,
        checked: st.worldAck,
        tip: confirmIssue?.msg || "",
        onChange: on => {
          st.worldAck = on;
          syncNav();
        },
      });
      sw.el.id = "imp-map-ack";
      mchkEl.replaceChildren(sw.el);
      return;
    }
    mchkEl.replaceChildren(
      h("span", { class: "imp-nt" },
        h("span", { html: icon("check") }),
        h("span", { text: `地图版本与 ${coreLabel(st.core)} ${st.mc} 完全匹配，可直接继续` }),
      ),
    );
  }

  async function requestPlan() {
    if (!st.scan || !st.candidateId || !st.core || !st.mc) return;
    const tok = ++planReqTok;
    st.planLoading = true;
    st.planErr = "";
    st.plan = null;
    st.worldAck = false;
    paintPlanCheck();
    syncNav();
    try {
      const plan = await stepCtx.api.post("/api/world/plan", {
        scanId: st.scan.id,
        candidate: st.candidateId,
        newInst: true,
        core: st.core,
        mc: st.mc,
      });
      if (tok !== planReqTok) return;
      st.planLoading = false;
      st.plan = plan;
      paintPlanCheck();
      syncNav();
    } catch (e) {
      if (isLeft(e) || tok !== planReqTok) return;
      st.planLoading = false;
      st.planErr = e.raw || e.message || "生成导入计划失败";
      paintPlanCheck();
      syncNav();
    }
  }

  function renderStep1Core() {
    qEl.textContent = "选择核心以进行下一步";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;

    const cand = currentCand();
    const mapFilter = {
      mcVersion: cand?.meta?.versionName || "",
      versionOrder: Number(cand?.meta?.versionOrder) || Number(st.pickedSave?.versionOrder) || 0,
    };

    mchkEl = h("div", { class: "imp-mchk", id: "imp-map-chk" });
    corePicker = createCorePicker({
      api: stepCtx.api,
      core: st.core,
      mc: st.mc,
      mapFilter,
      onChange: ps => {
        const prevFamily = st.lastAddonFamily;
        const nextFamily = ps.core === "vanilla" ? "" : nounOfCore(ps.core);
        const changed = ps.core !== st.core || ps.mc !== st.mc;
        st.core = ps.core;
        st.mc = ps.mc;
        st.verLoading = !!ps.loading;
        st.needsUpgrade = !!ps.needsUpgrade;
        if (prevFamily && prevFamily !== nextFamily) {
          // 切换插件系与模组系，或切回原版时清理草稿待装清单
          clearDraftCart();
        }
        st.lastAddonFamily = nextFamily;
        if (ps.loading) {
          planReqTok++;
          st.plan = null;
          st.planLoading = false;
          st.planErr = "";
          st.worldAck = false;
          paintPlanCheck();
          syncNav();
          return;
        }
        if (ps.core && ps.mc && (changed || !st.plan)) {
          requestPlan();
        } else {
          paintPlanCheck();
          syncNav();
        }
      },
    });

    stageEl.replaceChildren(corePicker.el, mchkEl);
    paintPlanCheck();
  }

  // ---- Step 2 (non-vanilla): 待装清单 ----
  function renderStepCart() {
    const noun = nounOfCore(st.core);
    qEl.textContent = `选择预装${noun}`;
    qEl.classList.add("has-sub");
    qsubEl.hidden = false;
    qsubEl.textContent = "暂不预装可直接进入下一步";

    modCart = createModCart({
      mode: "draft",
      core: st.core,
      mc: st.mc,
      coreLabel: coreLabel(st.core),
      ctx: stepCtx,
      waitForClear: () => cartClearPromise,
      onChange: summary => {
        st.cartSummary = summary || { total: 0, items: [], local: [] };
      },
    });
    stageEl.replaceChildren(h("div", { class: "s3-cart-host" }, modCart.el));
  }

  // ---- Step 3: 配置服务器参数 ----
  function paintPathDisplay() {
    if (!pathTxtEl) return;
    renderPathDisplay(pathTxtEl, pathBtnEl, pathNoteEl, {
      base: st.root || serversDir,
      name: st.name || "map-server",
      core: st.core,
      isLocal,
    });
  }

  function paintPortStatus() {
    if (!portInp || !portStEl || !portNoteEl) return;
    const n = validPortNum(st.port);
    if (!n) {
      portInp.classList.add("is-bad");
      portStEl.className = "s3-ist is-bad";
      portStEl.textContent = "1～65535";
      portNoteEl.textContent = "";
      return;
    }
    if (st.portBusyMsg) {
      portInp.classList.add("is-bad");
      portStEl.className = "s3-ist is-bad";
      portStEl.innerHTML = icon("warn");
      portNoteEl.textContent = st.portBusyMsg;
      portNoteEl.className = "s3-fld-note is-bad";
      return;
    }
    portInp.classList.remove("is-bad");
    portStEl.className = "s3-ist";
    portStEl.innerHTML = icon("check");
    portNoteEl.textContent = "";
    portNoteEl.className = "s3-fld-note";
  }

  function validateConfig() {
    const nameErr = validateServerName(st.name, servers.value);
    if (nameErr) {
      if (coverCard) { coverCard.setNameBad(true, nameErr); shake(coverCard.nameInput); coverCard.focusName(); }
      return false;
    }
    if (!validPortNum(st.port)) {
      paintPortStatus();
      if (portInp) { shake(portInp); portInp.focus(); }
      return false;
    }
    if (!st.eula) {
      if (eulaRowEl) { eulaRowEl.classList.add("is-bad"); shake(eulaRowEl); }
      return false;
    }
    return true;
  }

  function renderStepConfig() {
    qEl.textContent = "配置服务器参数";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;

    const cand = currentCand();
    prefillFromCandidate(cand);
    const hardcore = !!cand?.meta?.hardcore;
    if (!st.port) st.port = "25565";

    coverCard = createCoverCard({
      core: st.core,
      name: st.name,
      motd: st.motd,
      iconDataUrl: st.icon,
      editableIcon: true,
      showMotd: true,
      validateName: val => validateServerName(val, servers.value),
      onName: v => { st.name = v; paintPathDisplay(); syncNav(); },
      onMotd: v => { st.motd = v; },
      onIcon: v => { st.icon = v; },
    });

    memGrid = createMemGrid({
      value: st.xmxMb,
      ramMb: memInfo.ramMb,
      availMb: memInfo.availMb,
      capMb: memInfo.capMb,
      availUnknown: memInfo.availUnknown,
      loadFailed: memInfo.loadFailed,
      proxy: false,
      kind: st.core,
      ctx: stepCtx,
      onChange: mb => { st.xmxMb = mb; },
    });

    pathTxtEl = h("span", { class: "s3-path-txt" });
    pathNoteEl = h("div", { class: "s3-fld-note" });
    pathBtnEl = h("button", {
      type: "button",
      class: "s3-pathf" + (rootPickWhy(isLocal) ? " is-ro" : ""),
      onclick: async () => {
        const why = rootPickWhy(isLocal); // Linux 上点不了（放在数据目录里），别的设备打开时仅本机
        if (why) { showTip(pathBtnEl, why); return; }
        try {
          const res = await stepCtx.api.post("/api/pickdir", { title: "选择服务器存放文件夹" });
          if (res && res.path) { st.root = res.path; paintPathDisplay(); }
        } catch (e) { if (!isLeft(e)) toastErr("选择文件夹失败", e); }
      },
    }, h("span", { html: icon("folder") }), pathTxtEl);

    portInp = h("input", {
      type: "text",
      id: "imp-port",
      class: "s3-inp",
      inputmode: "numeric",
      value: st.port,
      "aria-label": "端口配置",
      oninput: () => { st.port = portInp.value.trim(); st.portBusyMsg = ""; paintPortStatus(); syncNav(); },
    });
    portStEl = h("span", { class: "s3-ist" });
    portNoteEl = h("div", { class: "s3-fld-note" });
    paintPortStatus();

    const leftCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "服务器配置" }),
      h("div", { class: "s3-lgrid" },
        h("div", { class: "s3-g-mem" }, memGrid.el),
        h("div", { class: "s3-fld s3-g-path" }, h("span", { class: "s3-fld-lb", text: "存储路径" }), pathBtnEl, pathNoteEl),
        h("div", { class: "s3-fld s3-g-port" },
          h("label", { class: "s3-fld-lb", for: "imp-port", text: "端口配置" }),
          h("div", { class: "s3-iwrap" }, portInp, portStEl),
          portNoteEl,
        ),
      ),
    );

    const diffSeg = createSeg({
      options: [["peaceful", "和平"], ["easy", "简单"], ["normal", "普通"], ["hard", "困难"]],
      value: st.difficulty,
      disabled: hardcore,
      label: "难度",
      onChange: v => { st.difficulty = v; },
    });
    const modeSeg = createSeg({
      options: [["survival", "生存"], ["creative", "创造"], ["adventure", "冒险"], ["spectator", "旁观"]],
      value: st.gamemode,
      disabled: hardcore,
      label: "默认游戏模式",
      onChange: v => { st.gamemode = v; },
    });
    const flySeg = createSeg({
      options: [["1", "开"], ["0", "关"]],
      value: st.allowFlight,
      label: "允许飞行",
      onChange: v => { st.allowFlight = v; },
    });

    const rightCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "游戏规则" }),
      h("div", { class: "s3-fld" + (hardcore ? " is-off" : ""), "data-tip": hardcore ? "极限模式地图难度固定为困难" : undefined },
        h("span", { class: "s3-fld-lb", text: "难度" }),
        diffSeg.el,
      ),
      h("div", { class: "s3-fld" + (hardcore ? " is-off" : ""), "data-tip": hardcore ? "极限模式地图默认固定为生存" : undefined },
        h("span", { class: "s3-fld-lb", text: "默认游戏模式" }),
        modeSeg.el,
      ),
      h("div", { class: "s3-fld s3-g-fly" },
        h("span", { class: "s3-fld-lb", text: "允许飞行" }),
        flySeg.el,
      ),
    );

    const eulaSw = createSwitch({
      ariaLabel: "同意 Minecraft EULA",
      checked: st.eula,
      onChange: on => { st.eula = on; if (on && eulaRowEl) eulaRowEl.classList.remove("is-bad"); syncNav(); },
    });
    eulaRowEl = h("div", { class: "s3-eula", id: "imp-eula" },
      eulaSw.el,
      h("span", null,
        "我已阅读并同意 ",
        h("a", {
          class: "k-link",
          href: EULA_URL,
          text: "Minecraft 最终用户许可协议（EULA）",
          onclick: e => { e.preventDefault(); openURL(EULA_URL); },
        }),
      ),
      h("span", { class: "s3-eula-msg", text: "开服前需要同意 EULA" }),
    );

    stageEl.replaceChildren(h("div", { class: "s3-setp" }, coverCard.el, leftCol, rightCol, eulaRowEl));
    paintPathDisplay();
  }

  // ---- Step 4: 配置联机与访问 ----
  function renderStepNet() {
    qEl.textContent = "配置联机与访问";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;

    netPanel = createNetPanel({
      mode: "pick",
      via: st.via,
      port: validPortNum(st.port) || 25565,
      proxy: false,
      lanBroadcast: st.lanBroadcast,
      lanIps: appInfo.value?.lanIps || [],
      vlans: appInfo.value?.vlans || [],
      frps: globalFrps,
      frpsOn: st.frpsOn,
      remotePort: st.remotePort,
      local: canManage,
      ctx: stepCtx,
      onChange: v => {
        st.via = v.via;
        st.lanBroadcast = v.lanBroadcast;
        st.frpsOn = v.frpsOn;
        st.remotePort = v.remotePort;
        st.tunnel = v.tunnel;
        syncNav();
      },
    });

    whoBar = createWhoBar({
      proxy: false,
      onlineMode: st.onlineMode,
      whiteList: st.whiteList,
      players: st.whitelistPlayers,
      onChange: v => {
        st.onlineMode = v.onlineMode;
        st.whiteList = v.whiteList;
        st.whitelistPlayers = v.whitelistPlayers;
      },
    });

    stageEl.replaceChildren(h("div", { class: "s3-link" },
      h("div", { class: "s3-link-main" }, netPanel.el),
      whoBar.el,
    ));
  }

  function renderStep() {
    endStepCtx();
    stepCtx = ctx.child(stageEl);
    if (st.stepId === "source") renderStep0();
    else if (st.stepId === "core") renderStep1Core();
    else if (st.stepId === "cart") renderStepCart();
    else if (st.stepId === "config") renderStepConfig();
    else renderStepNet();
    syncNav();
  }

  async function submitCreate() {
    if (st.submitting || !st.plan) return;
    if (netPanel) {
      const nv = netPanel.validate();
      if (!nv.ok) return;
      const v = netPanel.getValue();
      st.via = v.via; st.lanBroadcast = v.lanBroadcast; st.frpsOn = v.frpsOn; st.remotePort = v.remotePort; st.tunnel = v.tunnel;
    }
    if (whoBar) {
      const wv = whoBar.validate();
      if (!wv.ok) return;
      const v = whoBar.getValue();
      st.onlineMode = v.onlineMode; st.whiteList = v.whiteList; st.whitelistPlayers = v.whitelistPlayers;
    }
    st.submitting = true;
    syncNav();
    try {
      const build = await fetchLatestBuild(ctx.api, st.core, st.mc);
      const name = st.name.trim() || "导入的地图服";
      const body = {
        name,
        core: st.core,
        mc: st.mc,
        ...(build ? { build } : {}),
        xmxMb: st.xmxMb || 4096,
        port: validPortNum(st.port) || 25565,
        motd: st.motd,
        difficulty: st.difficulty,
        gamemode: st.gamemode,
        allowFlight: st.allowFlight === "1",
        onlineMode: st.onlineMode,
        whitelist: st.whiteList,
        ...(st.whiteList && st.whitelistPlayers.length ? { whitelistPlayers: st.whitelistPlayers.slice() } : {}),
        lanBroadcast: st.lanBroadcast,
        eula: true,
        worldPlan: st.plan.id,
        worldAck: !!(st.plan.needConfirm ? st.worldAck : true),
        ...(st.root ? { root: st.root } : {}),
        ...(st.icon ? { icon: st.icon } : {}),
        ...(st.tunnel ? { tunnel: st.tunnel } : {}),
      };
      const res = await ctx.api.post("/api/instances", body);
      const taskId = res && res.taskId;
      if (!taskId) throw new Error("未返回建服任务编号");

      if (st.core !== "vanilla") {
        if (cartClearPromise) await cartClearPromise;
        let cartTotal = st.cartSummary.total || 0;
        let cartItems = st.cartSummary.items || [];
        let cartLocal = st.cartSummary.local || [];
        try {
          const qs = new URLSearchParams({ core: st.core, mc: st.mc }).toString();
          const curCart = await ctx.api.get(`/api/modcart?${qs}`);
          if (curCart) {
            cartTotal = curCart.total || 0;
            cartItems = Array.isArray(curCart.items) ? curCart.items : [];
            cartLocal = Array.isArray(curCart.local) ? curCart.local : [];
            st.cartSummary = {
              count: curCart.count || cartItems.length,
              localCount: cartLocal.length,
              total: cartTotal,
              items: cartItems.slice(),
              local: cartLocal.slice(),
            };
          }
        } catch (e) { if (isLeft(e)) return; }
        if (cartTotal > 0) {
          try { await ctx.api.post("/api/modcart/draft/target", { inst: name }); } catch (e) { if (isLeft(e)) return; }
          saveModCartHandoff(taskId, {
            inst: name,
            expect: cartItems.map(x => x.projectId).filter(Boolean),
            expectLocal: cartLocal.map(x => x.sha1).filter(Boolean),
          });
        }
      }

      st.created = true;
      saveFormDraft(taskId, {
        route: "/import/map",
        flow: "map",
        state: { ...st, scan: null, plan: null, submitting: false, restoredDraft: true },
      });
      saveTaskMeta(taskId, { name, core: st.core, mc: st.mc, icon: st.icon, from: "new" });
      go(`/task/${encodeURIComponent(taskId)}`);
    } catch (e) {
      if (isLeft(e)) return;
      st.submitting = false;
      if (e.status === 409 && e.fields && e.fields.portBusy) {
        st.portBusyMsg = e.raw || `端口 ${st.port} 已被占用`;
        st.stepId = "config";
        renderStep();
        if (portInp) { shake(portInp); portInp.focus(); }
        return;
      }
      toastErr("用地图创建服务器失败", e);
      syncNav();
    }
  }

  renderStep();

  return {
    unmount() {
      if (uploadAc) uploadAc.abort();
      if (!st.created && st.scan) discardScan(st.scan);
      endStepCtx();
    },
  };
}
