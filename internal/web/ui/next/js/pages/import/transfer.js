// 导入交接包（#/import/transfer，仅 2 步：选择交接包 → 配置服务器参数）。
// 展示 B3-13 扩展摘要（modList / pluginList / icon / motd / eula），
// 第 2 步头像只读、无简介输入、右栏为 Java 运行时选择、eula 已同意时不显示 EULA 条。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { openURL } from "../../core/host.js";
import { go } from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { CORES as PIXEL_CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip, showTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { createMemGrid } from "../../parts/mem-grid.js";
import { coreLabel, isProxyCore } from "../stage3-shared/core-picker.js";
import { createCoverCard } from "../stage3-shared/cover-card.js";
import { consumePendingDraft, saveFormDraft, saveTaskMeta } from "../stage3-shared/handoff.js";
import {
  renderPathDisplay,
  resolveServersRoot,
  rootPickWhy,
  validateServerName,
} from "../stage3-shared/path-name.js";
import { submitTask } from "../stage3-shared/submit.js";
import {
  bindArchiveDrop,
  createJavaPicker,
  createUploadProgress,
  fmtBytes,
  memInfoFromApp,
  validPortNum,
} from "./index.js";

const EULA_URL = "https://aka.ms/MinecraftEULA";
const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

export function mountTransfer(ctx) {
  const restored = consumePendingDraft("/import/transfer", "transfer");

  const initUserEula = !!(restored && (restored.userEula !== undefined ? restored.userEula : restored.eula));

  const st = {
    step: restored?.summary ? (restored.step || 1) : 0,
    summary: restored?.summary || null,
    fileName: restored?.fileName || "",
    uploading: false,
    uploadErr: "",
    name: restored?.name || "",
    xmxMb: Number(restored?.xmxMb) || 4096,
    root: restored?.root || "",
    port: restored?.port ? String(restored.port) : "",
    javaMajor: Number(restored?.javaMajor) || 0,
    eula: initUserEula || !!restored?.summary?.eula,
    userEula: initUserEula,
    restoredDraft: !!restored?.restoredDraft,
    submitting: false,
  };

  let stepCtx = null;
  let coverCard = null;
  let memGrid = null;
  let javaPicker = null;
  let listScroll = null;
  let portInp = null;
  let portStEl = null;
  let pathTxtEl = null;
  let pathBtnEl = null;
  let pathNoteEl = null;
  let eulaRowEl = null;
  let uploadAc = null;

  let memInfo = memInfoFromApp(appInfo.value);
  let serversDir = resolveServersRoot(appInfo.value);
  let isLocal = appInfo.value?.local !== false;

  ctx.sub(appInfo, info => {
    if (!info) return;
    if (typeof info.local === "boolean") isLocal = info.local;
    serversDir = resolveServersRoot(info, serversDir);
    if (!(memInfo.ramMb > 0)) {
      const fromApp = memInfoFromApp(info);
      if (fromApp.ramMb > 0) {
        memInfo = fromApp;
        if (memGrid) memGrid.setMemInfo(memInfo);
      }
    }
    if (pathTxtEl) paintPathDisplay();
  });
  ctx.sub(servers, () => {
    if (st.step === 1) syncNav();
  });

  appInfo.load().catch(() => {});
  servers.load().catch(() => {});

  ctx.run(async () => {
    try {
      const mc = await ctx.api.get("/api/memcap");
      if (mc) {
        memInfo = mc;
        st.xmxMb = Math.min(st.xmxMb, memInfo.capMb || st.xmxMb);
        if (memGrid) {
          memGrid.setMemInfo(memInfo);
          memGrid.setValue(st.xmxMb, { silent: true });
        }
      }
    } catch (e) {
      if (!isLeft(e)) {
        memInfo = { ...memInfo, loadFailed: true };
        if (memGrid) memGrid.setMemInfo(memInfo);
        toastErr("读取系统内存信息失败", e);
      }
    }
  });

  const qEl = h("h1", { class: "s3-q", id: "imp-q" });
  const qsubEl = h("p", { class: "s3-qsub", id: "imp-qsub", hidden: true });
  const stageEl = h("div", { class: "s3-stage", id: "imp-stage" });
  ctx.el.replaceChildren(h("div", { class: "s3-page" }, qEl, qsubEl, stageEl));

  function endStepCtx() {
    if (memGrid) { memGrid.destroy(); memGrid = null; }
    if (javaPicker) { javaPicker.destroy(); javaPicker = null; }
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    coverCard = portInp = portStEl = pathTxtEl = pathBtnEl = pathNoteEl = eulaRowEl = null;
    if (stepCtx) { stepCtx.end(); stepCtx = null; }
  }

  function needEula() {
    if (!st.summary) return true;
    if (isProxyCore(st.summary.core)) return false;
    return !st.summary.eula;
  }

  function syncNav() {
    const isLast = st.step === 1;
    let disabled = st.submitting || st.uploading;
    let why = "";
    if (st.step === 0 && !st.summary) {
      disabled = true;
      why = st.uploading ? "正在上传并校验交接包" : "请先选择交接包";
    } else if (st.step === 1) {
      const nameErr = validateServerName(st.name, servers.value);
      if (nameErr) { disabled = true; why = nameErr; }
      else if (!isProxyCore(st.summary?.core) && !validPortNum(st.port)) { disabled = true; why = "端口需为 1～65535 的整数"; }
      else if (needEula() && !st.eula) { disabled = true; why = "开服前需要同意 EULA"; }
    }

    ctx.shell?.setWizard({
      back: {
        label: "上一步",
        icon: true,
        disabled: st.submitting,
        onClick: () => {
          if (st.submitting) return;
          if (st.step > 0) { st.step = 0; renderStep(); }
          else go("/new");
        },
      },
      next: {
        label: isLast ? (st.submitting ? "正在导入…" : "导入交接包") : "下一步",
        icon: !isLast,
        disabled,
        why,
        onClick: () => {
          if (st.submitting || st.uploading) return;
          if (st.step === 0) {
            if (!st.summary) {
              const dz = stageEl.querySelector(".imp-dz");
              if (dz) shake(dz);
              return;
            }
            if (st.restoredDraft) {
              if (!st.name.trim()) st.name = st.summary.name || "导入的服务器";
              st.xmxMb = Math.max(512, Math.min(st.xmxMb || Number(st.summary.xmxMb) || 4096, memInfo.capMb || 65536));
              if (!st.port) st.port = String(st.summary.port || 25565);
              st.restoredDraft = false;
            }
            st.step = 1;
            renderStep();
            return;
          }
          submitImport();
        },
      },
      steps: {
        total: 2,
        current: st.step,
        onSelect: idx => {
          if (st.submitting || idx === st.step) return;
          if (idx === 0) { st.step = 0; renderStep(); }
        },
      },
    });
  }

  async function uploadFile(file) {
    if (!file || st.uploading) return;
    st.uploading = true;
    st.uploadErr = "";
    st.fileName = file.name || "server.mdpack";
    renderStep0();
    syncNav();

    const up = createUploadProgress(st.fileName, () => { if (uploadAc) uploadAc.abort(); });
    const dz = stageEl.querySelector(".imp-dz");
    if (dz) {
      dz.classList.add("is-busy");
      dz.replaceChildren(up.el);
    }

    uploadAc = new AbortController();
    const form = new FormData();
    form.append("file", file, file.name);
    try {
      const sum = await ctx.api.upload("/api/transfer/upload", form, {
        signal: uploadAc.signal,
        onProgress: (loaded, total) => up.setProgress(loaded, total),
      });
      up.setScanning();
      st.uploading = false;
      st.summary = sum;
      st.eula = !!(st.userEula || sum.eula);
      if (!st.restoredDraft) {
        st.name = sum.name || "导入的服务器";
        st.xmxMb = Math.max(512, Math.min(Number(sum.xmxMb) || 4096, memInfo.capMb || 65536));
        st.port = String(sum.port || 25565);
        st.javaMajor = 0;
      }
      renderStep0();
      syncNav();
    } catch (e) {
      st.uploading = false;
      if (isLeft(e)) return;
      st.uploadErr = e.name === "AbortError" ? "" : (e.raw || e.message || "无法读取这个交接包");
      renderStep0();
      syncNav();
    } finally {
      uploadAc = null;
    }
  }

  function renderStep0() {
    qEl.textContent = "选择交接包以进行下一步";
    if (st.restoredDraft && !st.summary) {
      qEl.classList.add("has-sub");
      qsubEl.textContent = "请重新选择交接包文件，已填写的配置将保留";
      qsubEl.hidden = false;
    } else {
      qEl.classList.remove("has-sub");
      qsubEl.hidden = true;
    }
    const fileInp = h("input", {
      type: "file",
      class: "k-sr",
      accept: ".mdpack,.zip",
      "aria-label": "选择交接包文件",
      onchange: () => {
        const f = fileInp.files && fileInp.files[0];
        fileInp.value = "";
        if (f) uploadFile(f);
      },
    });

    if (st.summary) {
      const s = st.summary;
      const coreKey = pxKey(s.core);
      const cava = h("span", { class: "imp-cava" + (s.icon ? " is-img" : ""), "data-core": coreKey },
        s.icon ? h("img", { src: s.icon, alt: "" }) : null,
      );
      if (!s.icon) cava.innerHTML = pixelSvg(coreKey, 32);

      const cov = h("div", { class: "imp-cov", "data-core": coreKey },
        cava,
        h("div", { class: "imp-ct" },
          h("div", { class: "imp-cn", text: s.name || st.fileName }),
          h("div", { class: "imp-cs", text: [coreLabel(s.core), s.mc, st.fileName].filter(Boolean).join(" · ") }),
        ),
        h("button", {
          type: "button",
          class: "k-btn-ico",
          "aria-label": "重新选择交接包",
          "data-tip": "重新选择交接包",
          html: icon("x"),
          onclick: () => { st.summary = null; st.uploadErr = ""; st.eula = st.userEula; renderStep0(); syncNav(); },
        }),
      );

      const isHybrid = s.core === "mohist" || s.core === "banner";
      const isPlugin = ["paper", "purpur", "leaves", "folia", "velocity", "waterfall"].includes(s.core);
      const extTitle = isHybrid ? "插件和模组" : isPlugin ? "插件" : "模组";
      const extText = s.core === "vanilla" ? "存档与配置" : extTitle;
      const isFull = !!(s.full || s.hasCore || s.includeCore);

      const leftCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: "交接包" }),
        h("dl", { class: "imp-facts" },
          h("dt", { text: "包用途" }),
          h("dd", {
            text: s.mode === "distributable" ? "好友分享（新建同款服务器）" : "服主交接（整台移交）",
            "data-tip": "由导出方在导出时选择；两种交接包的内容完全一致，仅用途说明不同",
          }),
          h("dt", { text: "存档" }), h("dd", { class: "imp-mono", text: fmtBytes(s.worldBytes) }),
          h("dt", { text: "核心文件" }),
          h("dd", {
            text: isFull ? "已包含" : "导入时下载",
            "data-tip": isFull ? "完整模式：包内已含服务端核心与依赖库，导入时无需下载" : "瘦身包：包内不含服务端核心，导入时将在本机重新下载安装",
          }),
          s.motd ? h("dt", { text: "原简介" }) : null,
          s.motd ? h("dd", { id: "imp-tr-motd", text: s.motd }) : null,
          h("dt", { text: "不导入" }),
          h("dd", {
            text: "JVM 参数、定时任务等",
            "data-tip": "原服务器的 JVM 参数、定时任务、崩溃自动重启、游戏内 AI、AI 伙伴与音乐共享不会随包导入；原已开启的 RCON 将自动关闭。原 JVM 参数将在导入日志中列出",
          }),
        ),
      );

      const addons = [
        ...(Array.isArray(s.modList) ? s.modList : []),
        ...(Array.isArray(s.pluginList) ? s.pluginList : []),
      ];
      const addonEl = h("div", { class: "imp-flist", id: "imp-tr-addons" },
        ...(addons.length
          ? addons.map(name => h("div", { class: "imp-fitem", text: name, "data-tip": name }))
          : [h("div", { class: "s3-vempty", text: `无额外${extTitle}` })]),
      );
      const wrap = h("div", { class: "s3-lwrap" }, addonEl);
      if (listScroll) { listScroll.destroy(); listScroll = null; }

      const rightCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: `${extTitle}（${addons.length}）` }),
        wrap,
      );

      const trustStrip = h("div", {
        class: "imp-strip is-warn",
        "data-tip": `包内${extText}${isFull ? "及服务端核心" : ""}来自导出方设备，启动服务器时将在本机运行，请仅导入可信来源提供的交接包`,
      },
        h("span", { html: icon("warn") }),
        h("span", { class: "imp-strip-t", text: `包内${extText}将在本机运行，请仅导入来自可信来源的交接包` }),
      );

      stageEl.replaceChildren(h("div", { class: "imp-srcp" },
        cov,
        h("div", { class: "imp-scols is-c2a" }, leftCol, rightCol),
        trustStrip,
        fileInp,
      ));
      listScroll = attachVScroll(wrap);
      return;
    }

    const dz = h("div", {
      class: "imp-dz" + (st.uploadErr ? " is-bad" : ""),
      tabindex: "0",
      role: "button",
      "aria-label": "拖入交接包，或点击选择",
      "data-tip": "MineDeck 导出的 .mdpack 交接包：包含存档、配置、模组与插件，导入后可直接启动。若文件扩展名被修改，请在文件选择窗口中切换为「所有文件」",
      onclick: () => { if (!st.uploading) fileInp.click(); },
      onkeydown: e => { if ((e.key === "Enter" || e.key === " ") && !st.uploading) { e.preventDefault(); fileInp.click(); } },
    },
      h("div", { class: "imp-dzc" },
        h("span", { class: "imp-dzi" + (st.uploadErr ? " is-bad" : ""), html: icon(st.uploadErr ? "warn" : "archiveRestore") }),
        h("b", { class: "imp-dzt", text: st.uploadErr ? "无法读取交接包" : "拖入交接包，或点击选择" }),
        h("div", {
          class: "imp-dzs" + (st.uploadErr ? " is-bad" : ""),
          text: st.uploadErr || ".mdpack · 最大 8 GB",
        }),
      ),
    );
    bindArchiveDrop(dz, file => uploadFile(file));

    stageEl.replaceChildren(h("div", { class: "imp-srcp" },
      h("div", { class: "imp-zone" }, dz),
      fileInp,
    ));
  }

  function paintPathDisplay() {
    if (!pathTxtEl) return;
    renderPathDisplay(pathTxtEl, pathBtnEl, pathNoteEl, {
      base: st.root || serversDir,
      name: st.name || st.summary?.name || "transfer",
      core: st.summary?.core || "",
      isLocal,
    });
  }

  function paintPortStatus() {
    if (!portInp || !portStEl) return;
    const n = validPortNum(st.port);
    if (!n) {
      portInp.classList.add("is-bad");
      portStEl.className = "s3-ist is-bad";
      portStEl.textContent = "1～65535";
    } else {
      portInp.classList.remove("is-bad");
      portStEl.className = "s3-ist";
      portStEl.innerHTML = icon("check");
    }
  }

  function renderStep1() {
    qEl.textContent = "配置服务器参数";
    qEl.classList.remove("has-sub");
    qsubEl.hidden = true;
    const s = st.summary;
    const proxy = isProxyCore(s?.core);

    coverCard = createCoverCard({
      core: s?.core || "paper",
      name: st.name,
      iconDataUrl: s?.icon || "",
      editableIcon: false,
      showMotd: false,
      roIconTip: "沿用交接包内的服务器图标",
      validateName: val => validateServerName(val, servers.value),
      onName: v => { st.name = v; paintPathDisplay(); syncNav(); },
    });

    memGrid = createMemGrid({
      value: st.xmxMb,
      ramMb: memInfo.ramMb,
      availMb: memInfo.availMb,
      capMb: memInfo.capMb,
      availUnknown: memInfo.availUnknown,
      loadFailed: memInfo.loadFailed,
      proxy,
      kind: proxy ? "proxy" : (s?.core || "game"),
      wantMb: proxy ? 1024 : (Number(s?.xmxMb) || 4096),
      recTip: s?.xmxMb ? `原服务器配置 ${Math.round((s.xmxMb / 1024) * 10) / 10} GB` : "",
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

    let portFld = null;
    if (!proxy) {
      portInp = h("input", {
        type: "text",
        id: "imp-port",
        class: "s3-inp",
        inputmode: "numeric",
        value: st.port,
        "aria-label": "端口配置",
        oninput: () => { st.port = portInp.value.trim(); paintPortStatus(); syncNav(); },
      });
      portStEl = h("span", { class: "s3-ist" });
      portFld = h("div", { class: "s3-fld s3-g-port" },
        h("label", { class: "s3-fld-lb", for: "imp-port", text: "端口配置" }),
        h("div", { class: "s3-iwrap" }, portInp, portStEl),
      );
      paintPortStatus();
    }

    const leftCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "服务器配置" }),
      h("div", { class: "s3-lgrid" + (proxy ? " is-proxy" : "") },
        h("div", { class: "s3-g-mem" }, memGrid.el),
        h("div", { class: "s3-fld s3-g-path" }, h("span", { class: "s3-fld-lb", text: "存储路径" }), pathBtnEl, pathNoteEl),
        portFld,
      ),
    );

    javaPicker = createJavaPicker({
      api: stepCtx.api,
      defaultLabel: s?.javaMajor ? `跟原来一样（Java ${s.javaMajor}）` : "自动匹配",
      valueMajor: st.javaMajor,
      allowPath: false,
      onChange: ({ javaMajor }) => {
        st.javaMajor = javaMajor;
      },
    });
    const rightCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "Java 运行时" }),
      javaPicker.el,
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
            onclick: e => { e.preventDefault(); openURL(EULA_URL); },
          }),
        ),
        h("span", { class: "s3-eula-msg", text: "开服前需要同意 EULA" }),
      );
      eulaNode = eulaRowEl;
    }

    stageEl.replaceChildren(h("div", { class: "s3-setp" }, coverCard.el, leftCol, rightCol, eulaNode));
    paintPathDisplay();
  }

  function renderStep() {
    endStepCtx();
    stepCtx = ctx.child(stageEl);
    if (st.step === 0) renderStep0();
    else renderStep1();
    syncNav();
  }

  async function submitImport() {
    if (st.submitting || !st.summary) return;
    const nameErr = validateServerName(st.name, servers.value);
    if (nameErr) {
      if (coverCard) { coverCard.setNameBad(true, nameErr); shake(coverCard.nameInput); coverCard.focusName(); }
      return;
    }
    if (!isProxyCore(st.summary.core) && !validPortNum(st.port)) {
      paintPortStatus();
      if (portInp) { shake(portInp); portInp.focus(); }
      return;
    }
    if (needEula() && !st.eula) {
      if (eulaRowEl) { eulaRowEl.classList.add("is-bad"); shake(eulaRowEl); }
      return;
    }
    st.submitting = true;
    syncNav();
    try {
      const s = st.summary;
      const name = st.name.trim() || s.name || "导入的服务器";
      const body = {
        file: s.file,
        name,
        xmxMb: st.xmxMb || 4096,
        port: validPortNum(st.port) || 25565,
        eula: true,
        ...(st.javaMajor ? { javaMajor: st.javaMajor } : {}),
        ...(st.root ? { root: st.root } : {}),
      };
      const taskId = await submitTask(ctx, {
        send: api => api.post("/api/transfer/import", body),
        record: id => {
          saveFormDraft(id, {
            route: "/import/transfer",
            flow: "transfer",
            state: { ...st, summary: null, submitting: false, restoredDraft: true },
          });
          saveTaskMeta(id, { name, core: s.core, mc: s.mc, file: st.fileName, icon: s.icon, from: "new" });
        },
        failTitle: "导入交接包失败",
      });
      go(`/task/${encodeURIComponent(taskId)}`);
    } catch (e) {
      if (isLeft(e)) return;
      st.submitting = false;
      toastErr("导入交接包失败", e);
      syncNav();
    }
  }

  renderStep();

  return {
    unmount() {
      if (uploadAc) uploadAc.abort();
      endStepCtx();
    },
  };
}
