// 导入整合包（#/import/modpack，3 步：选择整合包 → 配置服务器参数 → 配置联机与访问）。
// 支持 .mrpack / CurseForge .zip / 现成服务端 .zip。转换器只写了世界名时，仍可调整允许飞行和正版验证。
// 切换文件或未提交离开时调用 POST /api/import/modpack/discard 清理服务端暂存。

import { api as rawApi, isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, localOnly } from "../../core/env.js";
import { openConversion, pickClient } from "../../parts/clientpack.js";
import { openLink } from "../../core/host.js";
import { go } from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { CORES as PIXEL_CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { attachVScroll } from "../../kit/scroll.js";
import { setHold } from "../../kit/hold.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { createSwitch } from "../../kit/switch.js";
import { showTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { createMemGrid } from "../../parts/mem-grid.js";
import { createNetPanel } from "../../parts/net-panel.js";
import { coreLabel, isProxyCore } from "../../parts/create/core-picker.js";
import { createCoverCard } from "../../parts/create/cover-card.js";
import { consumePendingDraft, saveFormDraft, saveTaskMeta } from "../../parts/create/handoff.js";
import { createPortField, validPortNum } from "../../parts/create/port-field.js";
import {
  renderPathDisplay,
  resolveServersRoot,
  rootPickWhy,
  validateServerName,
} from "../../parts/create/path-name.js";
import { submitTask } from "../../parts/create/submit.js";
import { wizardContext } from "../../parts/create/reauth.js";
import { createWhoBar } from "../../parts/create/whitelist-chips.js";
import {
  bindArchiveDrop,
  createUploadProgress,
  memInfoFromApp,
  readFrpsFromInfo,
} from "./index.js";

const EULA_URL = "https://aka.ms/MinecraftEULA";
const LAN_TIP = () => localOnly("importModpack");
const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

export function mountModpack(ctx) {
  const restored = consumePendingDraft("/import/modpack", "modpack");
  let hasDraft = !!restored;

  const initUserEula = !!(restored && (restored.userEula !== undefined ? restored.userEula : restored.eula));

  const st = {
    step: restored?.scan ? (restored.step || 1) : 0,
    scan: restored?.scan || null,
    fileName: restored?.fileName || "",
    uploading: false,
    uploadErr: "",
    localDir: restored?.localDir || "",
    name: restored?.name || "",
    motd: restored?.motd || "",
    icon: restored?.icon || "",
    xmxMb: Number(restored?.xmxMb) || 6144,
    root: restored?.root || "",
    port: restored?.port ? String(restored.port) : "",
    portBusyMsg: "",
    allowFlight: restored?.allowFlight ?? "1",
    eula: initUserEula || !!(restored?.scan?.format === "server" && restored?.scan?.eula),
    userEula: initUserEula,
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

  ctx = wizardContext(ctx, () => hasDraft || st.uploading);

  let stepCtx = null;
  let coverCard = null;
  let memGrid = null;
  let netPanel = null;
  let whoBar = null;
  let listScroll = null;
  let portField = null;
  let pathTxtEl = null;
  let pathBtnEl = null;
  let pathNoteEl = null;
  let eulaRowEl = null;
  let uploadAc = null;
  let dzEl = null;

  let memInfo = memInfoFromApp(appInfo.value);
  let serversDir = resolveServersRoot(appInfo.value);
  let isLocal = appInfo.value?.local !== false;
  let canManage = Boolean(appInfo.value?.canManage ?? isLocal);
  let globalFrps = readFrpsFromInfo(appInfo.value);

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
    syncDzHold();
    if (netPanel) {
      netPanel.setFrps(globalFrps);
      netPanel.setLocal(canManage);
    }
  });
  ctx.sub(servers, () => {
    if (st.step === 1) syncNav();
  });

  function syncDzHold() {
    if (dzEl && dzEl.isConnected) setHold(dzEl, canManage ? "" : LAN_TIP());
  }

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
      if (portField) portField.setValue(st.port);
    }
  });

  const qEl = h("h1", { class: "s3-q", id: "imp-q" });
  const qsubEl = h("p", { class: "s3-qsub", id: "imp-qsub", hidden: true });
  const stageEl = h("div", { class: "s3-stage", id: "imp-stage" });
  ctx.el.replaceChildren(h("div", { class: "s3-page" }, qEl, qsubEl, stageEl));

  function discardStaged(uploadId) {
    if (!uploadId) return;
    // keepalive 确保切换页面时也能发到后端；离开以后才收拾的也走这里（导入请求失败），所以不用 ctx.api
    rawApi.post("/api/import/modpack/discard", { uploadId }, { keepalive: true }).catch(() => {});
  }

  function endStepCtx() {
    if (memGrid) { memGrid.destroy(); memGrid = null; }
    if (netPanel) { netPanel.destroy(); netPanel = null; }
    if (whoBar) { whoBar.destroy(); whoBar = null; }
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    coverCard = portField = pathTxtEl = pathBtnEl = pathNoteEl = eulaRowEl = null;
    if (stepCtx) { stepCtx.end(); stepCtx = null; }
  }

  function needEula() {
    if (!st.scan) return true;
    if (isProxyCore(st.scan.core)) return false;
    return !(st.scan.format === "server" && st.scan.eula);
  }

  function syncNav() {
    const isLast = st.step === 2;
    let disabled = st.submitting || st.uploading;
    let why = "";
    if (st.step === 0 && (!st.scan || st.uploading)) {
      disabled = true;
      why = st.uploading ? "正在上传并识别整合包" : "请先选择整合包";
    } else if (st.step === 1) {
      const nameErr = validateServerName(st.name, servers.value);
      if (nameErr) { disabled = true; why = nameErr; }
      else if (!isProxyCore(st.scan?.core) && !validPortNum(st.port)) { disabled = true; why = "端口需为 1～65535 的整数"; }
      else if (needEula() && !st.eula) { disabled = true; why = "开服前需要同意 EULA"; }
    } else if (st.step === 2 && netPanel) {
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
          if (st.step > 0) { st.step--; renderStep(); }
          else go("/new");
        },
      },
      next: {
        label: isLast ? (st.submitting ? "正在导入…" : "导入并创建") : "下一步",
        icon: !isLast,
        disabled,
        why,
        onClick: () => {
          if (st.submitting || st.uploading) return;
          if (st.step === 0) {
            if (!st.scan) {
              const dz = stageEl.querySelector(".imp-dz");
              if (dz) shake(dz);
              return;
            }
            if (st.restoredDraft) {
              if (!st.name.trim()) st.name = st.scan.name || "整合包服务器";
              if (!st.icon && st.scan.icon) st.icon = st.scan.icon;
              if (!st.port && st.scan.port) st.port = String(st.scan.port);
              st.xmxMb = Math.max(512, Math.min(st.xmxMb || 6144, memInfo.capMb || 65536));
              st.restoredDraft = false;
            }
            if (!(st.scan.pendingCount > 0)) st.localDir = "";
            st.step = 1;
            renderStep();
            return;
          }
          if (st.step === 1) {
            if (!validateStep1()) return;
            st.step = 2;
            renderStep();
            return;
          }
          submitCreate();
        },
      },
      steps: {
        total: 3,
        current: st.step,
        onSelect: idx => {
          if (st.submitting || idx === st.step) return;
          if (idx < st.step) { st.step = idx; renderStep(); }
        },
      },
    });
  }

  function applyScanResult(scan, fname) {
    hasDraft = true;
    st.scan = scan;
    st.fileName = fname || scan.name || "整合包";
    st.eula = !!(st.userEula || (scan.format === "server" && scan.eula));
    if (!st.restoredDraft) {
      st.name = scan.name || "整合包服务器";
      st.motd = scan.motd || "";
      st.icon = scan.icon || "";
      if (scan.port) st.port = String(scan.port);
      st.xmxMb = Math.max(512, Math.min(6144, memInfo.capMb || 6144));
      if (!(scan.pendingCount > 0)) st.localDir = "";
    }
  }

  async function uploadFile(file) {
    if (!file || st.uploading) return;
    if (!canManage) {
      if (dzEl) showTip(dzEl, LAN_TIP());
      return;
    }
    if (st.scan?.uploadId) {
      discardStaged(st.scan.uploadId);
      st.scan = null;
      st.eula = st.userEula;
    }
    st.uploading = true;
    st.uploadErr = "";
    st.fileName = file.name || "pack.mrpack";
    renderStep0();
    syncNav();

    const up = createUploadProgress(st.fileName, () => {
      if (uploadAc) uploadAc.abort();
    });
    const dz = stageEl.querySelector(".imp-dz");
    if (dz) {
      dz.classList.add("is-busy");
      dz.replaceChildren(up.el);
    }

    uploadAc = new AbortController();
    const form = new FormData();
    form.append("file", file, file.name);
    try {
      const scan = await ctx.api.upload("/api/import/modpack/upload", form, {
        signal: uploadAc.signal,
        onProgress: (loaded, total) => up.setProgress(loaded, total),
      });
      up.setScanning();
      st.uploading = false;
      if (scan.action === "convert" && scan.conversion?.session) { openConversion(scan.conversion); return; }
      applyScanResult(scan, file.name);
      renderStep0();
      syncNav();
    } catch (e) {
      st.uploading = false;
      if (isLeft(e)) return;
      if (e.name === "AbortError") {
        st.uploadErr = "";
      } else {
        st.uploadErr = e.hint || e.raw || e.message || "识别整合包失败";
      }
      renderStep0();
      syncNav();
    } finally {
      uploadAc = null;
    }
  }

  async function analyzeClient(path) {
    if (st.uploading || !isLocal) return;
    st.uploading = true;
    syncNav();
    try {
      const result = await ctx.api.post("/api/toolbox/serverpack/analyze", { source: "folder", path });
      if (stageEl.isConnected) openConversion(result);
    } catch (e) {
      if (!isLeft(e)) toastErr("识别客户端失败", e);
    } finally { st.uploading = false; if (stageEl.isConnected) syncNav(); }
  }

  function renderStep0() {
    qEl.textContent = "选择整合包以进行下一步";
    if (st.restoredDraft && !st.scan) {
      qEl.classList.add("has-sub");
      qsubEl.textContent = "请重新选择整合包文件，已填写的配置将保留";
      qsubEl.hidden = false;
    } else {
      qEl.classList.remove("has-sub");
      qsubEl.hidden = true;
    }
    const fileInp = h("input", {
      type: "file",
      class: "k-sr",
      tabindex: "-1", // 看不见的文件框不占 Tab 位：键盘走上面那块拖放区（role="button"）
      accept: ".mrpack,.zip",
      "aria-label": "选择整合包文件",
      onchange: () => {
        const f = fileInp.files && fileInp.files[0];
        fileInp.value = "";
        if (f) uploadFile(f);
      },
    });

    if (st.scan) {
      const s = st.scan;
      const coreKey = pxKey(s.core);
      const cava = h("span", { class: "imp-cava" + (s.icon ? " is-img" : ""), "data-core": coreKey },
        s.icon ? h("img", { src: s.icon, alt: "" }) : null,
      );
      if (!s.icon) cava.innerHTML = pixelSvg(coreKey, 32);

      // installCore：只带启动脚本的服务端包（ServerPackCreator 这类），核心不在包里，导入时按包里写明的版本下载安装
      const fmtTag = s.format === "server"
        ? (s.installCore ? "服务端包（加载器导入时安装）" : "现成服务端")
        : s.format === "curseforge" ? "CurseForge 整合包" : "Modrinth 整合包";
      const subParts = [coreLabel(s.core), s.mc, fmtTag, st.fileName].filter(Boolean);
      const clearBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "aria-label": "重新选择文件",
        "data-tip": "重新选择文件",
        html: icon("x"),
        onclick: () => {
          discardStaged(s.uploadId);
          st.scan = null;
          st.uploadErr = "";
          st.eula = st.userEula;
          renderStep0();
          syncNav();
        },
      });
      const cov = h("div", { class: "imp-cov", "data-core": coreKey },
        cava,
        h("div", { class: "imp-ct" },
          h("div", { class: "imp-cn", text: s.name || st.fileName }),
          h("div", { class: "imp-cs", text: subParts.join(" · ") }),
        ),
        clearBtn,
      );

      // 摘要与文件列表
      const flist = h("div", { class: "imp-flist" });
      if (s.format === "server" && s.installCore) {
        // 只有 Fabric 可以不写加载器版本：这时装的是包里写明的 Minecraft 版本下的推荐版本
        const how = s.loader
          ? "导入时将按包内声明的版本下载并安装"
          : `导入时将按包内声明的 Minecraft 版本下载并安装推荐版本的 ${coreLabel(s.core)}`;
        flist.appendChild(h("div", {
          class: "imp-fitem",
          text: `压缩包内未附带 ${[coreLabel(s.core), s.loader].filter(Boolean).join(" ")}，${how}（需联网）`,
        }));
      }
      if (s.format === "server" && Array.isArray(s.files) && s.files.length) {
        for (const f of s.files) flist.appendChild(h("div", { class: "imp-fitem", text: f }));
      } else {
        const metaItems = [];
        if (s.filesTotal > 0) metaItems.push(`待下载模组 / 文件：${s.filesTotal} 个`);
        if (s.overridesCount > 0) metaItems.push(`配置覆盖文件：${s.overridesCount} 个`);
        if (s.clientOnly > 0) metaItems.push(`仅客户端（自动跳过）：${s.clientOnly} 个`);
        if (s.pendingCount > 0) metaItems.push(`需手动处理：${s.pendingCount} 个`);
        if (s.summary) metaItems.push(s.summary);
        for (const txt of metaItems) {
          flist.appendChild(h("div", { class: "imp-fitem" + (txt.startsWith("需手动") ? " is-warn" : ""), text: txt }));
        }
      }
      if (s.format !== "server" && ["forge", "neoforge", "fabric"].includes(s.core)) {
        flist.prepend(h("button", {
          class: "k-btn k-btn-sm", type: "button", text: "检查客户端模组",
          onclick: async e => {
            if (st.uploading || !canManage) return;
            const button = e.currentTarget;
            st.uploading = button.disabled = true;
            syncNav();
            try {
              const start = await ctx.api.post("/api/import/modpack/convert", { uploadId: s.uploadId });
              if (button.isConnected) { st.scan = null; openConversion(start); }
            } catch (err) {
              if (!isLeft(err)) toastErr("检查客户端模组失败", err);
            } finally { button.disabled = st.uploading = false; if (button.isConnected) syncNav(); }
          },
        }));
      }
      const listWrap = h("div", { class: "s3-lwrap" }, flist);
      if (listScroll) { listScroll.destroy(); listScroll = null; }

      const col = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: s.format === "server" ? "压缩包内容" : "整合包概览" }),
        listWrap,
      );

      // 底部提示条（CurseForge 缺 Key / 需处理文件 + 本地来源文件夹）
      let strip = null;
      if (s.cfCount > 0 && !s.hasCfKey) {
        strip = h("div", { class: "imp-strip is-warn", id: "imp-cf-warn" },
          h("span", { html: icon("warn") }),
          h("span", {
            class: "imp-strip-t",
            text: `未配置 CurseForge API Key，${s.cfCount} 个文件无法自动下载`,
            "data-tip": "解析 CurseForge 整合包需配置个人 API Key（可免费申请，在「设置 → 下载与网络」中配置）。未配置仍可导入，相关文件需手动补全：导入后将列于「没装上的文件」，同时写入服务器文件夹内的「未解析模组清单.txt」。Modrinth 整合包无此限制",
          }),
          h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            text: "去设置",
            onclick: () => go("/settings/download"),
          }),
        );
      } else if (s.pendingCount > 0) {
        const localBtn = isLocal && !env.isLinux // Linux 上弹不出选文件夹的框：不出这一颗（作者 12-16 定）
          ? h("button", {
              type: "button",
              class: "k-btn k-btn-sm",
              text: st.localDir ? "已选本地来源" : "本地来源文件夹（选填）",
              "data-tip": st.localDir || "若本机已有同版客户端 mods 文件夹，可指定用于优先本地匹配",
              onclick: async () => {
                try {
                  const res = await stepCtx.api.post("/api/pickdir", { title: "选择本地来源文件夹" });
                  if (res && res.path) { st.localDir = res.path; renderStep0(); }
                } catch (e) { if (!isLeft(e)) toastErr("选择文件夹失败", e); }
              },
            })
          : null;
        strip = h("div", { class: "imp-strip is-warn", id: "imp-pend-strip" },
          h("span", { html: icon("warn") }),
          h("span", {
            class: "imp-strip-t",
            text: `${s.pendingCount} 个文件无法自动下载，导入完成后可逐项处理`,
          }),
          localBtn,
        );
      }

      const panel = h("div", { class: "imp-srcp" },
        cov,
        h("div", { class: "imp-scols is-c1" }, col),
        strip,
        fileInp,
      );
      stageEl.replaceChildren(panel);
      listScroll = attachVScroll(listWrap);
      return;
    }

    const dz = h("div", {
      class: "imp-dz" + (st.uploadErr ? " is-bad" : ""),
      tabindex: "0",
      role: "button",
      "aria-label": "拖入整合包，或点击选择",
      "data-tip": "支持 PCL、HMCL 客户端 ZIP、MCBBS、Modrinth、CurseForge 及现成服务端",
      onclick: () => { if (!st.uploading) fileInp.click(); },
      onkeydown: e => {
        if ((e.key === "Enter" || e.key === " ") && !st.uploading) {
          e.preventDefault();
          if (canManage) fileInp.click();
          else showTip(dz, LAN_TIP());
        }
      },
    },
      h("div", { class: "imp-dzc" },
        h("span", { class: "imp-dzi" + (st.uploadErr ? " is-bad" : ""), html: icon(st.uploadErr ? "warn" : "package") }),
        h("b", { class: "imp-dzt", text: st.uploadErr ? "无法识别这个文件" : "拖入整合包，或点击选择" }),
        h("div", {
          class: "imp-dzs" + (st.uploadErr ? " is-bad" : ""),
          text: st.uploadErr || "PCL · HMCL · .mrpack · .zip · 最大 4 GB",
        }),
      ),
    );
    bindArchiveDrop(dz, file => uploadFile(file));
    dzEl = dz;

    const panel = h("div", { class: "imp-srcp" },
      h("div", { class: "imp-zone" }, dz,
        isLocal && canManage && !env.isLinux ? h("div", { class: "imp-client-actions" },
          ...["选择游戏文件夹", "从启动器中查找"].map((text, i) => h("button", {
            type: "button", class: "k-btn k-btn-sm", text,
            onclick: e => { if (!st.uploading) pickClient(ctx.api, e.currentTarget, i === 1, analyzeClient); },
          })),
        ) : null,
      ),
      fileInp,
    );
    stageEl.replaceChildren(panel);
    syncDzHold();
  }

  function paintPathDisplay() {
    if (!pathTxtEl) return;
    renderPathDisplay(pathTxtEl, pathBtnEl, pathNoteEl, {
      base: st.root || serversDir,
      name: st.name || st.scan?.name || "modpack",
      core: st.scan?.core || "",
      isLocal,
    });
  }

  function validateStep1() {
    const nameErr = validateServerName(st.name, servers.value);
    if (nameErr) {
      if (coverCard) { coverCard.setNameBad(true, nameErr); shake(coverCard.nameInput); coverCard.focusName(); }
      return false;
    }
    if (!isProxyCore(st.scan?.core) && !validPortNum(st.port)) {
      if (portField) portField.reject();
      return false;
    }
    if (needEula() && !st.eula) {
      if (eulaRowEl) { eulaRowEl.classList.add("is-bad"); shake(eulaRowEl); }
      return false;
    }
    return true;
  }

  function usePackSettings() {
    return !!st.scan?.hasServerProps && !st.scan.levelNameOnly;
  }

  function renderStep1() {
    qEl.textContent = "配置服务器参数";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;
    const s = st.scan;
    const proxy = isProxyCore(s?.core);
    const hasProps = usePackSettings();
    if (!st.port) st.port = String(s?.port || 25565);

    coverCard = createCoverCard({
      core: s?.core || "fabric",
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
      proxy,
      kind: proxy ? "proxy" : (s?.core || "mod"),
      wantMb: proxy ? 1024 : 6144,
      recTip: proxy ? "" : "建议 4～8 GB，大型整合包建议 8 GB 及以上",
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

    if (!proxy) {
      portField = createPortField({
        ctx: stepCtx,
        id: "imp-port",
        value: st.port,
        busy: st.portBusyMsg,
        onInput: raw => { st.port = raw; st.portBusyMsg = ""; syncNav(); },
      });
    }

    const leftCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "服务器配置" }),
      h("div", { class: "s3-lgrid" + (proxy ? " is-proxy" : "") },
        h("div", { class: "s3-g-mem" }, memGrid.el),
        h("div", { class: "s3-fld s3-g-path" }, h("span", { class: "s3-fld-lb", text: "存储路径" }), pathBtnEl, pathNoteEl),
        portField && portField.el,
      ),
    );

    const diffSeg = createSeg({
      options: [["peaceful", "和平"], ["easy", "简单"], ["normal", "普通"], ["hard", "困难"]],
      value: "easy",
      disabled: true,
      label: "难度",
    });
    const modeSeg = createSeg({
      options: [["survival", "生存"], ["creative", "创造"], ["adventure", "冒险"], ["spectator", "旁观"]],
      value: "survival",
      disabled: true,
      label: "默认游戏模式",
    });
    // A6：现成服务端压缩包自带 server.properties 时，允许飞行也置灰并提示原因
    const flySeg = createSeg({
      options: [["1", "开"], ["0", "关"]],
      value: st.allowFlight,
      disabled: hasProps,
      label: "允许飞行",
      onChange: v => { st.allowFlight = v; },
    });

    const rightCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "游戏规则" }),
      h("div", { class: "s3-fld is-off", "data-tip": "整合包导入沿用服务端默认难度" },
        h("span", { class: "s3-fld-lb", text: "难度" }),
        diffSeg.el,
      ),
      h("div", { class: "s3-fld is-off", "data-tip": "整合包导入沿用服务端默认游戏模式" },
        h("span", { class: "s3-fld-lb", text: "默认游戏模式" }),
        modeSeg.el,
      ),
      h("div", {
        class: "s3-fld s3-g-fly" + (hasProps ? " is-off" : ""),
        id: "imp-mp-flight",
        "data-tip": hasProps ? "沿用压缩包 server.properties 中的设置" : undefined,
      },
        h("span", { class: "s3-fld-lb", text: "允许飞行" }),
        flySeg.el,
      ),
    );

    let eulaNode = null;
    if (needEula()) {
      const eulaSw = createSwitch({
        ariaLabel: "同意 Minecraft EULA",
        checked: st.eula,
        onChange: on => { st.userEula = on; st.eula = on; if (on && eulaRowEl) eulaRowEl.classList.remove("is-bad"); syncNav(); },
      });
      eulaRowEl = h("div", { class: "s3-eula", id: "imp-eula" },
        eulaSw.el,
        h("span", null,
          "我已阅读并同意 ",
          h("a", {
            class: "k-link",
            href: EULA_URL,
            text: "Minecraft 最终用户许可协议（EULA）",
            onclick: e => openLink(e, EULA_URL),
          }),
        ),
        h("span", { class: "s3-eula-msg", text: "开服前需要同意 EULA" }),
      );
      eulaNode = eulaRowEl;
    }

    stageEl.replaceChildren(h("div", { class: "s3-setp" }, coverCard.el, leftCol, rightCol, eulaNode));
    paintPathDisplay();
  }

  function renderStep2() {
    qEl.textContent = "配置联机与访问";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;
    const s = st.scan;
    const proxy = isProxyCore(s?.core);
    const hasProps = usePackSettings();

    netPanel = createNetPanel({
      mode: "pick",
      via: st.via,
      port: validPortNum(st.port) || 25565,
      proxy,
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
      proxy,
      onlineMode: st.onlineMode,
      onlineModeDisabled: hasProps,
      onlineModeWhy: hasProps ? "沿用压缩包 server.properties 中的设置" : "",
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
    if (st.step === 0) renderStep0();
    else if (st.step === 1) renderStep1();
    else renderStep2();
    syncNav();
  }

  async function submitCreate() {
    if (st.submitting || !st.scan) return;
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
      const s = st.scan;
      const name = st.name.trim() || s.name || "整合包服务器";
      const body = {
        uploadId: s.uploadId,
        name,
        xmxMb: st.xmxMb || 6144,
        port: validPortNum(st.port) || 25565,
        motd: st.motd,
        allowFlight: st.allowFlight === "1",
        onlineMode: st.onlineMode,
        whitelist: st.whiteList,
        ...(st.whiteList && st.whitelistPlayers.length ? { whitelistPlayers: st.whitelistPlayers.slice() } : {}),
        lanBroadcast: st.lanBroadcast,
        eula: true,
        ...(st.root ? { root: st.root } : {}),
        ...(s.pendingCount > 0 && st.localDir ? { localSource: st.localDir } : {}),
        ...(st.icon ? { icon: st.icon } : {}),
        ...(st.tunnel ? { tunnel: st.tunnel } : {}),
      };
      const taskId = await submitTask(ctx, {
        send: api => api.post("/api/import/modpack/create", body),
        record: id => {
          st.created = true;
          saveFormDraft(id, {
            route: "/import/modpack",
            flow: "modpack",
            state: { ...st, scan: null, submitting: false, restoredDraft: true },
          });
          saveTaskMeta(id, { name, core: s.core, mc: s.mc, file: st.fileName, icon: st.icon, from: "new" });
        },
        failTitle: "导入整合包失败",
        onLeftFail: () => { if (!st.created) discardStaged(s.uploadId); },
      });
      go(`/task/${encodeURIComponent(taskId)}`);
    } catch (e) {
      if (isLeft(e)) return;
      st.submitting = false;
      if (e.status === 409 && e.fields && e.fields.portBusy) {
        st.portBusyMsg = e.raw || `端口 ${st.port} 已被占用`;
        st.step = 1;
        renderStep();
        if (portField) portField.reject();
        return;
      }
      toastErr("导入整合包失败", e);
      syncNav();
    }
  }

  renderStep();

  return {
    unmount() {
      if (uploadAc) uploadAc.abort();
      // 正在建的那一份不能丢：点了创建、请求还没回来就切走，后端正要用它
      if (!st.created && !st.submitting && st.scan?.uploadId) discardStaged(st.scan.uploadId);
      endStepCtx();
    },
  };
}
