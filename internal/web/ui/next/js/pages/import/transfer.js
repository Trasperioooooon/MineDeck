// 导入交接包（#/import/transfer，仅 2 步：选择交接包 → 配置服务器参数）。
// 展示 B3-13 扩展摘要（modList / pluginList / icon / motd / eula），
// 第 2 步头像只读、无简介输入、右栏为 Java 运行时选择、eula 已同意时不显示 EULA 条。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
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
  bindArchiveDrop,
  createJavaPicker,
  createUploadProgress,
  fmtBytes,
  joinPath,
  validPortNum,
} from "./index.js";

const EULA_URL = "https://www.minecraft.net/eula";
const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

export function mountTransfer(ctx) {
  const restored = consumePendingDraft("/import/transfer", "transfer");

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
    javaPath: restored?.javaPath || "",
    eula: !!restored?.eula,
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
  let eulaRowEl = null;
  let uploadAc = null;

  let memInfo = { ramMb: 16384, availMb: 12288, capMb: 12288, availUnknown: false };
  let serversDir = appInfo.value?.serversDir || appInfo.value?.config?.serversDir || "MineDeck\\servers";
  let isLocal = appInfo.value?.local !== false;

  ctx.sub(appInfo, info => {
    if (!info) return;
    if (typeof info.local === "boolean") isLocal = info.local;
    if (info.serversDir || info.config?.serversDir) serversDir = info.serversDir || info.config.serversDir;
  });

  ctx.run(async () => {
    try {
      const mc = await ctx.api.get("/api/memcap");
      if (mc) {
        memInfo = mc;
        if (memGrid) memGrid.setMemInfo(memInfo);
      }
    } catch (e) { if (!isLeft(e)) { /* 忽略 */ } }
  });

  const qEl = h("h1", { class: "s3-q", id: "imp-q" });
  const stageEl = h("div", { class: "s3-stage", id: "imp-stage" });
  ctx.el.replaceChildren(h("div", { class: "s3-page" }, qEl, stageEl));

  function endStepCtx() {
    if (memGrid) { memGrid.destroy(); memGrid = null; }
    if (javaPicker) { javaPicker.destroy(); javaPicker = null; }
    if (listScroll) { listScroll.destroy(); listScroll = null; }
    coverCard = portInp = portStEl = pathTxtEl = eulaRowEl = null;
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
      why = st.uploading ? "正在上传并校验交接包" : "请先选择 .mdpack 交接包文件";
    } else if (st.step === 1) {
      if (!st.name.trim()) { disabled = true; why = "请填写服务器名称"; }
      else if (!isProxyCore(st.summary?.core) && !validPortNum(st.port)) { disabled = true; why = "端口需为 1～65535 之间的整数"; }
      else if (needEula() && !st.eula) { disabled = true; why = "开服前需要同意 Minecraft EULA"; }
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
      st.name = sum.name || "导入的服务器";
      st.xmxMb = Math.max(512, Math.min(Number(sum.xmxMb) || 4096, memInfo.capMb || 65536));
      st.port = String(sum.port || 25565);
      st.eula = !!sum.eula;
      st.javaMajor = 0;
      st.javaPath = "";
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
    qEl.textContent = "选择交接包";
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
          onclick: () => { st.summary = null; st.uploadErr = ""; renderStep0(); syncNav(); },
        }),
      );

      const leftCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: "交接包信息" }),
        h("dl", { class: "imp-facts" },
          h("dt", { text: "模式" }), h("dd", { text: s.mode === "distributable" ? "发给朋友的一份" : "服主交接" }),
          h("dt", { text: "核心与版本" }), h("dd", { text: `${coreLabel(s.core)} ${s.mc || ""}`.trim() }),
          h("dt", { text: "存档大小" }), h("dd", { class: "imp-mono", text: fmtBytes(s.worldBytes) }),
          h("dt", { text: "扩展数量" }), h("dd", { text: `模组 ${s.mods || 0} 个 · 插件 ${s.plugins || 0} 个` }),
          s.motd ? h("dt", { text: "原简介" }) : null,
          s.motd ? h("dd", { id: "imp-tr-motd", text: s.motd }) : null,
          h("dt", { text: "EULA" }), h("dd", { text: s.eula ? "包内已同意" : "导入前需确认同意" }),
        ),
      );

      const addons = [
        ...(Array.isArray(s.modList) ? s.modList : []),
        ...(Array.isArray(s.pluginList) ? s.pluginList : []),
      ];
      const addonEl = h("div", { class: "imp-flist", id: "imp-tr-addons" },
        ...(addons.length
          ? addons.map(name => h("div", { class: "imp-fitem", text: name, "data-tip": name }))
          : [h("div", { class: "s3-vempty", text: "无额外模组或插件" })]),
      );
      const wrap = h("div", { class: "s3-lwrap" }, addonEl);
      if (listScroll) { listScroll.destroy(); listScroll = null; }

      const rightCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: "随包扩展清单" }),
        wrap,
      );

      const trustStrip = h("div", {
        class: "imp-strip",
        "data-tip": "交接包中可能包含可执行服务端、模组、插件与配置文件，请确认来源可信后再导入。",
      },
        h("span", { html: icon("info") }),
        h("span", { class: "imp-strip-t", text: "只导入信得过的人给的包" }),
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
      "aria-label": "拖入或点击选择交接包文件",
      onclick: () => { if (!st.uploading) fileInp.click(); },
      onkeydown: e => { if ((e.key === "Enter" || e.key === " ") && !st.uploading) { e.preventDefault(); fileInp.click(); } },
    },
      h("div", { class: "imp-dzc" },
        h("span", { class: "imp-dzi" + (st.uploadErr ? " is-bad" : ""), html: icon(st.uploadErr ? "warn" : "archiveRestore") }),
        h("b", { class: "imp-dzt", text: st.uploadErr ? "无法读取交接包" : "拖入 .mdpack 交接包，或点击选择文件" }),
        h("div", {
          class: "imp-dzs" + (st.uploadErr ? " is-bad" : ""),
          text: st.uploadErr || "还原由 MineDeck 导出的完整服务器交接包（含存档、配置、模组与插件）",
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
    const full = joinPath(st.root || serversDir, st.name || st.summary?.name || "transfer");
    pathTxtEl.textContent = full;
    setTip(pathTxtEl, full);
  }

  function paintPortStatus() {
    if (!portInp || !portStEl) return;
    const n = validPortNum(st.port);
    if (!n) {
      portInp.classList.add("is-bad");
      portStEl.className = "s3-ist is-bad";
      portStEl.textContent = "1~65535";
    } else {
      portInp.classList.remove("is-bad");
      portStEl.className = "s3-ist";
      portStEl.innerHTML = icon("check");
    }
  }

  function renderStep1() {
    qEl.textContent = "配置服务器参数";
    const s = st.summary;
    const proxy = isProxyCore(s?.core);

    coverCard = createCoverCard({
      core: s?.core || "paper",
      name: st.name,
      iconDataUrl: s?.icon || "",
      editableIcon: false,
      showMotd: false,
      roIconTip: "沿用交接包内的服务器图标",
      onName: v => { st.name = v; paintPathDisplay(); syncNav(); },
    });

    memGrid = createMemGrid({
      value: st.xmxMb,
      ramMb: memInfo.ramMb,
      availMb: memInfo.availMb,
      capMb: memInfo.capMb,
      availUnknown: memInfo.availUnknown,
      proxy,
      kind: proxy ? "proxy" : "game",
      ctx: stepCtx,
      onChange: mb => { st.xmxMb = mb; },
    });

    pathTxtEl = h("span", { class: "s3-path-txt" });
    const pathBtn = h("button", {
      type: "button",
      class: "s3-pathf" + (!isLocal ? " is-ro" : ""),
      onclick: async () => {
        if (!isLocal) { showTip(pathBtn, "更改存放路径仅支持在本机操作"); return; }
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
        h("div", { class: "s3-fld s3-g-path" }, h("span", { class: "s3-fld-lb", text: "存储路径" }), pathBtn),
        portFld,
      ),
    );

    javaPicker = createJavaPicker({
      api: stepCtx.api,
      defaultLabel: s?.javaMajor ? `跟原来一样（Java ${s.javaMajor}）` : "自动匹配",
      valueMajor: st.javaMajor,
      valuePath: st.javaPath,
      onChange: ({ javaMajor, javaPath }) => {
        st.javaMajor = javaMajor;
        st.javaPath = javaPath;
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
    if (!st.name.trim()) {
      if (coverCard) { coverCard.setNameBad(true, "请填写服务器名称"); shake(coverCard.nameInput); coverCard.focusName(); }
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
        ...(st.javaPath ? { javaPath: st.javaPath } : {}),
        ...(st.root ? { root: st.root } : {}),
      };
      const res = await ctx.api.post("/api/transfer/import", body);
      const taskId = res && res.taskId;
      if (!taskId) throw new Error("未返回导入任务编号");
      saveFormDraft(taskId, { route: "/import/transfer", flow: "transfer", state: { ...st, submitting: false } });
      saveTaskMeta(taskId, { name, core: s.core, mc: s.mc, file: st.fileName, icon: s.icon, from: "new" });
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
