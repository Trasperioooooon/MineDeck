// 接管本地已有服务器（#/import/adopt，仅 2 步：选择服务器文件夹 → 配置服务器参数）。
// A3：支持识别 MCSManager 实例配置名称；A4：无文件夹拖放，只用 /api/pickdir 与路径输入框；
// B3-14 / B3-15：底部「放在」放置方式条，默认复制到 MineDeck，空间不足自动禁用复制并切回原位接管；
// B3-16 / B3-17：单行核心展示 + 「识别有误？更改」行内展开紧凑核心选择器（含 other「其他（按原样启动）」）。

import { isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, localOnly, words } from "../../core/env.js";
import { openLink } from "../../core/host.js";
import { go } from "../../core/router.js";
import { icon } from "../../lib/icons.js";
import { CORES as PIXEL_CORES, svg as pixelSvg } from "../../lib/pixel16.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { createSwitch } from "../../kit/switch.js";
import { showTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { createMemGrid } from "../../parts/mem-grid.js";
import {
  coreLabel,
  createCompactCoreEditor,
  isProxyCore,
} from "../../parts/create/core-picker.js";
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
import {
  createJavaPicker,
  fmtBytes,
  memInfoFromApp,
} from "./index.js";

const EULA_URL = "https://aka.ms/MinecraftEULA";
const KNOWN_PIXEL = new Set(PIXEL_CORES);
const pxKey = k => (KNOWN_PIXEL.has(k) ? k : "unknown");

export function mountAdopt(ctx) {
  const restored = consumePendingDraft("/import/adopt", "adopt");
  let hasDraft = !!restored;

  const st = {
    step: restored?.scan ? (restored.step || 1) : 0,
    scan: restored?.scan || null,
    dirInput: restored?.dirInput || "",
    scanning: false,
    scanErr: "",
    launchTarget: restored?.launchTarget || "",
    core: restored?.core || "",
    mc: restored?.mc || "",
    build: restored?.build || "",
    editingCore: false,
    place: restored?.place || "copy",
    name: restored?.name || "",
    xmxMb: Number(restored?.xmxMb) || 4096,
    root: restored?.root || "",
    port: restored?.port ? String(restored.port) : "",
    portMove: restored?.portMove || null, // 接管时替人换过端口：{ from, to, by }
    javaMajor: Number(restored?.javaMajor) || 0,
    javaPath: restored?.javaPath || "",
    eula: !!restored?.eula,
    submitting: false,
  };

  ctx = wizardContext(ctx, () => hasDraft || !!st.dirInput || st.scanning);

  // 所有部件句柄提前声明，避免 ctx.sub 同步回调触发 TDZ
  let stepCtx = null;
  let coreEditor = null;
  let placeSeg = null;
  let coverCard = null;
  let memGrid = null;
  let javaPicker = null;
  let targetScroll = null;
  let infoScroll = null;
  let portField = null;
  let pathTxtEl = null;
  let pathBtnEl = null;
  let pathNoteEl = null;
  let eulaRowEl = null;

  let memInfo = memInfoFromApp(appInfo.value);
  let serversDir = resolveServersRoot(appInfo.value);
  let isLocal = appInfo.value?.local !== false;
  let canManage = Boolean(appInfo.value?.canManage ?? isLocal);

  ctx.sub(appInfo, info => {
    if (!info) return;
    const prevLocal = isLocal;
    const prevManage = canManage;
    if (typeof info.local === "boolean") isLocal = info.local;
    canManage = Boolean(info.canManage ?? isLocal);
    if (!isLocal && canManage && st.place === "inplace") st.place = "copy";
    serversDir = resolveServersRoot(info, serversDir);
    if (!(memInfo.ramMb > 0)) {
      const fromApp = memInfoFromApp(info);
      if (fromApp.ramMb > 0) {
        memInfo = fromApp;
        if (memGrid) memGrid.setMemInfo(memInfo);
      }
    }
    if (pathTxtEl) paintPathDisplay();
    if ((prevLocal !== isLocal || prevManage !== canManage) && st.step === 0 && !st.scan && !st.scanning) {
      renderStep0();
    }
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
  const stageEl = h("div", { class: "s3-stage", id: "imp-stage" });
  ctx.el.replaceChildren(h("div", { class: "s3-page" }, qEl, stageEl));

  function endStepCtx() {
    if (coreEditor) { coreEditor.destroy(); coreEditor = null; }
    if (placeSeg) { placeSeg.destroy(); placeSeg = null; }
    if (memGrid) { memGrid.destroy(); memGrid = null; }
    if (javaPicker) { javaPicker.destroy(); javaPicker = null; }
    if (targetScroll) { targetScroll.destroy(); targetScroll = null; }
    if (infoScroll) { infoScroll.destroy(); infoScroll = null; }
    coverCard = portField = pathTxtEl = pathBtnEl = pathNoteEl = eulaRowEl = null;
    if (stepCtx) { stepCtx.end(); stepCtx = null; }
  }

  function needEula() {
    if (!st.scan) return true;
    if (isProxyCore(st.core)) return false;
    return !st.scan.eula;
  }

  // 原来的端口被别的服务器用着就换一个没人用的；被别的程序占着不换，多半就是这台服务器自己还没停
  async function dodgePort(scan) {
    st.portMove = null;
    const from = Number(scan.port) || 25565;
    if (isProxyCore(scan.core)) return from;
    try {
      const res = await ctx.api.get(`/api/ports/suggest?from=${from}`);
      if (!res || !res.usedBy || !validPortNum(res.port)) return from;
      st.portMove = { from, to: Number(res.port), by: res.usedBy };
      return st.portMove.to;
    } catch (e) {
      if (isLeft(e)) throw e;
      return from; // 问不到就照原来的，撞了端口框下面会说
    }
  }

  function applyScan(scan, port) {
    hasDraft = true;
    st.scan = scan;
    st.dirInput = scan.dir || st.dirInput;
    st.launchTarget = scan.launchTarget || scan.targets?.[0]?.target || "";
    st.core = scan.core || "";
    st.mc = scan.mc || "";
    st.build = scan.build || "";
    st.editingCore = !st.core || !st.mc;
    st.place = scan.canCopy === false ? "inplace" : "copy";
    st.name = scan.name || "接管的服务器";
    st.xmxMb = Math.max(512, Math.min(Number(scan.xmxMb) || 4096, memInfo.capMb || 65536));
    st.port = String(port);
    st.javaMajor = 0;
    st.javaPath = "";
    st.eula = !!scan.eula;
  }

  function syncNav() {
    const isLast = st.step === 1;
    let disabled = st.submitting || st.scanning;
    let why = "";
    if (st.step === 0) {
      if (!st.scan) {
        disabled = true;
        why = st.scanning ? "正在识别服务器文件夹" : "请先选择服务器文件夹";
      } else if (!st.core) {
        disabled = true;
        why = "请先选择服务端核心";
      } else if (!st.mc.trim()) {
        disabled = true;
        why = "请填写游戏版本";
      }
    } else if (st.step === 1) {
      const nameErr = validateServerName(st.name, servers.value);
      if (nameErr) { disabled = true; why = nameErr; }
      else if (!isProxyCore(st.core) && !validPortNum(st.port)) { disabled = true; why = "端口需为 1～65535 的整数"; }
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
        label: isLast ? (st.submitting ? "正在接管…" : "接管服务器") : "下一步",
        icon: !isLast,
        disabled,
        why,
        onClick: () => {
          if (st.submitting || st.scanning) return;
          if (st.step === 0) {
            if (!st.scan) {
              const target = ((!isLocal && canManage) || env.isLinux) // Linux 上没有大块的选择区，抖路径框
                ? stageEl.querySelector(".imp-prow")
                : stageEl.querySelector(".imp-dz");
              if (target) shake(target);
              return;
            }
            if (coreEditor) {
              const v = coreEditor.validate();
              if (!v.ok) return;
            }
            if (!st.core || !st.mc.trim()) return;
            st.step = 1;
            renderStep();
            return;
          }
          submitAdopt();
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

  async function scanDir(rawDir) {
    const dir = String(rawDir || "").trim();
    if (!dir || st.scanning) return;
    st.dirInput = dir;
    st.scanning = true;
    st.scanErr = "";
    renderStep0();
    syncNav();
    try {
      const scan = await ctx.api.post("/api/adopt/scan", { dir, ...(st.root ? { root: st.root } : {}) });
      const port = await dodgePort(scan);
      st.scanning = false;
      applyScan(scan, port);
      renderStep0();
      syncNav();
    } catch (e) {
      st.scanning = false;
      if (isLeft(e)) return;
      st.scanErr = e.raw || e.message || "无法识别这个服务器文件夹";
      renderStep0();
      syncNav();
    }
  }

  function renderStep0() {
    qEl.textContent = "选择服务器文件夹以进行下一步";
    if (coreEditor) { coreEditor.destroy(); coreEditor = null; }
    if (placeSeg) { placeSeg.destroy(); placeSeg = null; }
    if (targetScroll) { targetScroll.destroy(); targetScroll = null; }
    if (infoScroll) { infoScroll.destroy(); infoScroll = null; }

    if (st.scan) {
      const s = st.scan;
      const coreKey = pxKey(st.core || s.core);
      const cava = h("span", { class: "imp-cava" + (s.icon ? " is-img" : ""), "data-core": coreKey },
        s.icon ? h("img", { src: s.icon, alt: "" }) : null,
      );
      if (!s.icon) cava.innerHTML = pixelSvg(coreKey, 32);

      const cov = h("div", { class: "imp-cov", "data-core": coreKey },
        cava,
        h("div", { class: "imp-ct" },
          h("div", { class: "imp-cn", text: st.name || s.name }),
          h("div", { class: "imp-cs imp-mono", text: s.dir }),
        ),
        s.mcsmNickname ? h("span", { class: "imp-mcsm-tag", id: "imp-adopt-mcsm", text: "已识别 MCSManager 名称" }) : null,
        s.mcdr ? h("span", { class: "imp-mcdr-tag", id: "imp-adopt-mcdr", text: "已识别 MCDR" }) : null,
        h("button", {
          type: "button",
          class: "k-btn-ico",
          "aria-label": "重新选择文件夹",
          "data-tip": "重新选择文件夹",
          html: icon("x"),
          onclick: () => { st.scan = null; st.scanErr = ""; renderStep0(); syncNav(); },
        }),
      );

      // 左栏：启动文件列表
      const targets = Array.isArray(s.targets) ? s.targets : [];
      const tList = h("div", { class: "imp-cand-list", role: "radiogroup", "aria-label": "选择启动文件" });
      if (targets.length) {
        for (const t of targets) {
          const on = t.target === st.launchTarget;
          tList.appendChild(h("button", {
            type: "button",
            role: "radio",
            "aria-checked": String(on),
            class: "imp-cand-row" + (on ? " is-on" : ""),
            "data-target": t.target,
            onclick: () => {
              st.launchTarget = t.target;
              st.core = t.core || "";
              st.mc = t.mc || "";
              st.build = t.build || "";
              st.editingCore = st.editingCore || !st.core || !st.mc;
              renderStep0();
              syncNav();
            },
          },
            h("span", { class: "imp-cand-name", text: t.label || t.target }),
          ));
        }
      } else {
        tList.appendChild(h("div", { class: "s3-vempty", text: s.launchTarget || "未检测到候选启动文件" }));
      }
      const tWrap = h("div", { class: "s3-lwrap" }, tList);
      const leftCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: "启动文件" }),
        tWrap,
      );

      // 右栏：识别结果（B3-16 / B3-17 核心摘要与行内展开编辑）
      let coreSection;
      if (st.core && st.mc && !st.editingCore) {
        coreSection = h("div", { class: "imp-core-sum", id: "imp-adopt-core-sum" },
          h("span", { class: "imp-core-val", text: `${coreLabel(st.core)} ${st.mc}` }),
          h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            id: "imp-adopt-edit-core",
            text: "识别有误？更改",
            onclick: () => { st.editingCore = true; renderStep0(); syncNav(); },
          }),
        );
      } else {
        coreEditor = createCompactCoreEditor({
          api: stepCtx.api,
          core: st.core,
          mc: st.mc,
          includeOther: true,
          onChange: ({ core, mc }) => {
            if (core !== st.core || mc !== st.mc) st.build = "";
            st.core = core;
            st.mc = mc;
            syncNav();
          },
        });
        coreSection = coreEditor.el;
      }

      const worldsDesc = Array.isArray(s.worlds) && s.worlds.length
        ? s.worlds.map(w => `${w.name || w.folder}（${fmtBytes(w.sizeBytes)}）`).join("、")
        : (s.hasWorld ? "检测到已有世界" : "暂无世界");

      const wlState = s.hasWhitelist === false ? null : (typeof s.whitelistOn === "boolean" ? s.whitelistOn : null);
      const wlText = wlState === true ? "开启（沿用原配置）" : wlState === false ? "关闭（沿用原配置）" : "未配置（按服务端默认）";
      const wlTip = wlState === true
        ? "沿用原配置：仅允许名单内的玩家加入，接管后可在「玩家」页管理或关闭"
        : wlState === false
          ? "沿用原配置：知晓地址的任意玩家均可加入，如需限制可在接管后于「玩家」页开启"
          : "原 server.properties 未配置此项，将按服务端默认值生效";
      // 代理端没有白名单
      const facts = h("dl", { class: "imp-facts" },
        h("dt", { text: "世界存档" }), h("dd", { text: worldsDesc }),
        h("dt", { text: "EULA" }), h("dd", { text: s.eula ? "已同意" : "未同意" }),
        ...(isProxyCore(st.core) ? [] : [h("dt", { text: "白名单" }), h("dd", { text: wlText, "data-tip": wlTip })]),
      );

      const notes = [];
      if (s.managed) {
        notes.push({ sev: "info", text: "该文件夹曾由 MineDeck 管理，原有的名称、内存和定时任务配置将自动恢复" });
      }
      for (const n of s.notes || []) notes.push({ sev: "info", text: n });
      const notesEl = h("div", { class: "imp-notes" },
        ...notes.map(nt => h("div", { class: "imp-nt" + (nt.sev === "bad" ? " is-bad" : "") },
          h("span", { html: icon(nt.sev === "bad" ? "warn" : "info") }),
          h("span", { text: nt.text }),
        )),
      );

      const infoWrap = h("div", { class: "s3-lwrap" }, h("div", null, coreSection, facts, notesEl));
      const rightCol = h("div", { class: "s3-col" },
        h("h3", { class: "s3-col-h", text: "识别结果" }),
        infoWrap,
      );

      // 底部「放在」放置方式条（B3-14 / B3-15）
      const canCopy = s.canCopy !== false;
      const forceCopy = !isLocal && canManage;
      if (forceCopy) st.place = "copy";
      else if (!canCopy && st.place === "copy") st.place = "inplace";
      placeSeg = createSeg({
        options: [
          {
            value: "copy",
            label: "复制到 MineDeck 的服务器文件夹（原文件夹保持不变）",
            disabled: !forceCopy && !canCopy,
            reason: "目标盘空间不足，无法复制整个服务器文件夹",
          },
          {
            value: "inplace",
            label: "在原位置接管",
            disabled: !isLocal,
            reason: "远程接管仅支持复制到 MineDeck 的服务器文件夹",
          },
        ],
        value: st.place,
        label: "服务器放置方式",
        onChange: v => { st.place = v; syncNav(); },
      });

      const szText = s.dirBytes > 0 || s.diskFreeBytes > 0
        ? [
            s.dirBytes > 0 ? `约 ${fmtBytes(s.dirBytes)}` : "",
            s.diskFreeBytes > 0 ? `${s.diskDrive || "目标盘"} 剩余 ${fmtBytes(s.diskFreeBytes)}` : "",
          ].filter(Boolean).join(" · ")
        : "";
      const astrip = h("div", { class: "imp-astrip", id: "imp-adopt-place" },
        h("span", { class: "imp-astrip-t", text: "放在" }),
        placeSeg.el,
        h("span", { class: "imp-asz" },
          h("span", { class: canCopy ? "" : "is-low", text: szText }),
        ),
        !canCopy
          ? h("div", { class: "imp-awhy", id: "imp-adopt-lowdisk" },
              h("span", { html: icon("warn") }),
              h("span", { text: "目标盘空间不足，已改为在原位置接管" }),
            )
          : null,
      );

      stageEl.replaceChildren(h("div", { class: "imp-srcp is-adopt" },
        cov,
        h("div", { class: "imp-scols is-c2a" }, leftCol, rightCol),
        astrip,
      ));
      targetScroll = attachVScroll(tWrap);
      infoScroll = attachVScroll(infoWrap);
      return;
    }

    // 未扫描态：A4 无拖放，只提供挑文件夹按钮 + 路径输入框
    const pickBtn = async () => {
      if (!isLocal) { toast(localOnly("接管本机服务器仅支持在本机操作")); return; }
      try {
        const res = await ctx.api.post("/api/pickdir", { title: "选择已有 Minecraft 服务器文件夹" });
        if (res && res.path) scanDir(res.path);
      } catch (e) { if (!isLeft(e)) toastErr("选择文件夹失败", e); }
    };

    const dz = h("div", {
      class: "imp-dz" + (st.scanErr ? " is-bad" : "") + (st.scanning ? " is-busy" : ""),
      tabindex: "0",
      role: "button",
      id: "imp-adopt-pick",
      "aria-label": "选择服务器文件夹",
      "data-tip": "包含服务端核心或启动文件的文件夹。默认先复制一份至 MineDeck 的服务器文件夹再接管，原文件夹保持不变；也可选择在原位置接管。仅支持在运行 MineDeck 的本机操作",
      onclick: () => { if (!st.scanning) pickBtn(); },
      onkeydown: e => { if ((e.key === "Enter" || e.key === " ") && !st.scanning) { e.preventDefault(); pickBtn(); } },
    },
      h("div", { class: "imp-dzc" },
        h("span", {
          class: "imp-dzi" + (st.scanErr ? " is-bad" : ""),
          html: icon(st.scanning ? "spinner" : (st.scanErr ? "warn" : "folderInput"), st.scanning ? "k-spin" : ""),
        }),
        h("b", {
          class: "imp-dzt",
          text: st.scanning ? "正在识别…"
            : st.scanErr ? "未能识别这个文件夹"
            : "选择服务器文件夹",
        }),
        h("div", {
          class: "imp-dzs" + (st.scanErr ? " is-bad" : ""),
          text: st.scanErr || "",
        }),
      ),
    );

    const dirInp = h("input", {
      type: "text",
      id: "imp-adopt-path",
      value: st.dirInput,
      placeholder: isLocal
        ? "输入服务器文件夹完整路径，按回车识别"
        : canManage
          ? "输入 imports/<子文件夹> 路径，按回车识别"
          : localOnly("接管本机服务器仅支持在本机操作"),
      disabled: !canManage || st.scanning,
      "aria-label": "服务器文件夹路径",
      oninput: () => { st.dirInput = dirInp.value; },
      onkeydown: e => { if (e.key === "Enter" && st.dirInput.trim()) scanDir(st.dirInput); },
    });

    const scanBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      id: "imp-adopt-scan-btn",
      text: "识别",
      disabled: !canManage || st.scanning,
      onclick: () => {
        if (!st.dirInput.trim()) { shake(prow); dirInp.focus(); return; }
        scanDir(st.dirInput);
      },
    });

    const prow = h("div", { class: "imp-prow" + (st.scanErr ? " is-bad" : "") },
      h("span", { html: icon("folder") }),
      dirInp,
      env.isLinux ? null : h("button", { // Linux 上弹不出选文件夹的框：不出这一颗，路径照样能手填
        type: "button",
        class: "k-btn-ico",
        hidden: !isLocal,
        "aria-label": "浏览文件夹",
        "data-tip": isLocal ? "浏览文件夹" : localOnly("仅支持在本机操作"),
        disabled: !isLocal || st.scanning,
        html: icon("folder"),
        onclick: pickBtn,
      }),
      scanBtn,
    );

    const remoteErr = ((!isLocal || env.isLinux) && canManage && st.scanErr) // Linux 上没有大块的选择区，识别不了的原因写在路径框下面
      ? h("div", {
          class: "s3-fld-note is-bad",
          id: "imp-adopt-err",
          role: "alert",
          text: st.scanErr,
        })
      : null;

    const remoteHint = (!isLocal && canManage)
      ? h("div", {
          class: "s3-fld-note",
          id: "imp-adopt-remote-hint",
          text: "远程管理时，请先将服务器文件夹放到数据目录的 imports 文件夹下，再填写 imports/<子文件夹> 识别并复制到服务器文件夹接管。",
        })
      : env.isLinux && isLocal // Linux 上没有大块的选择区：路径框底下说填什么（例子同后端 inst.adoptDirExample）
        ? h("div", {
            class: "s3-fld-note",
            id: "imp-adopt-linux-hint",
            text: "填写服务器上包含服务端核心或启动文件的文件夹的完整路径，如 /var/lib/minedeck/imports/MyServer。",
          })
        : null;

    stageEl.replaceChildren(h("div", { class: "imp-srcp is-adopt" },
      // 点这一块只会弹选文件夹的框：Linux 上弹不出，整块不出，只留路径框（作者 12-16 定）
      env.isLinux ? null : h("div", { class: "imp-zone", hidden: !isLocal && canManage }, dz),
      h("div", { class: "imp-srow" }, prow),
      remoteErr,
      remoteHint,
    ));
  }

  // ---- Step 1: 配置服务器参数 ----
  function paintPathDisplay() {
    if (!pathTxtEl) return;
    renderPathDisplay(pathTxtEl, pathBtnEl, pathNoteEl, {
      base: st.root || serversDir,
      name: st.name || st.scan?.name || "adopted",
      core: st.core,
      inplaceDir: st.place === "inplace" ? (st.scan?.dir || "") : "",
      isLocal,
      isAdoptCopy: st.place === "copy",
    });
    if (pathBtnEl) {
      pathBtnEl.classList.toggle("is-ro", !(st.place === "copy" && !rootPickWhy(isLocal)));
    }
  }

  function renderStep1() {
    qEl.textContent = "配置服务器参数";
    const s = st.scan;
    const proxy = isProxyCore(st.core);

    coverCard = createCoverCard({
      core: st.core || "unknown",
      name: st.name,
      iconDataUrl: s?.icon || "",
      editableIcon: false,
      showMotd: false,
      roIconTip: "沿用原服务器文件夹中的图标",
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
      kind: proxy ? "proxy" : (st.core || "game"),
      wantMb: proxy ? 1024 : (Number(s?.xmxMb) || 4096),
      recTip: s?.xmxMb ? `原服务器配置 ${Math.round((s.xmxMb / 1024) * 10) / 10} GB` : "",
      ctx: stepCtx,
      onChange: mb => { st.xmxMb = mb; },
    });

    pathTxtEl = h("span", { class: "s3-path-txt" });
    pathNoteEl = h("div", { class: "s3-fld-note" });
    const canPickRoot = st.place === "copy" && !rootPickWhy(isLocal); // Linux 上复制接管也点不了（放在数据目录里）
    pathBtnEl = h("button", {
      type: "button",
      id: "imp-adopt-root",
      class: "s3-pathf" + (!canPickRoot ? " is-ro" : ""),
      "data-tip": st.place === "inplace" ? "在原位置接管，文件保持在原文件夹中" : (env.isLinux ? rootPickWhy(isLocal) : isLocal ? "点击更改复制目标文件夹" : localOnly("仅支持在本机操作")),
      onclick: async () => {
        const why = st.place === "inplace" ? "在原位置接管，文件保持在原文件夹中" : rootPickWhy(isLocal);
        if (why) {
          showTip(pathBtnEl, why);
          return;
        }
        try {
          const picked = await stepCtx.api.post("/api/pickdir", { title: "选择复制到哪个文件夹" });
          if (picked && picked.path) {
            st.root = picked.path;
            // B3-14：换盘后重新探测目标盘剩余空间
            const re = await stepCtx.api.post("/api/adopt/scan", { dir: s.dir, root: st.root });
            if (re) {
              st.scan = { ...st.scan, diskFreeBytes: re.diskFreeBytes, diskDrive: re.diskDrive, canCopy: re.canCopy };
              if (re.canCopy === false) {
                st.place = "inplace";
                toast("目标盘空间不足，已改为在原位置接管");
                renderStep1();
                syncNav();
                return;
              }
            }
            paintPathDisplay();
          }
        } catch (e) { if (!isLeft(e)) toastErr("检查目标文件夹失败", e); }
      },
    }, h("span", { html: icon("folder") }), pathTxtEl);

    if (!proxy) {
      const mv = st.portMove;
      portField = createPortField({
        ctx: stepCtx,
        id: "imp-port",
        value: st.port,
        original: Number(s?.port) || 0,
        hint: n => (mv && n === mv.to ? `${mv.from} 已被「${mv.by}」使用，已改为 ${n}` : ""),
        onInput: raw => { st.port = raw; syncNav(); },
      });
    }

    const mcdrStepText = s?.mcdr
      ? (st.place === "copy"
          ? (s.mcdr.where === "parent"
              ? "已识别 MCDR：只复制游戏文件夹，原目录的 MCDR 配置与插件留在原处。"
              : "已识别 MCDR：复制到新目录后将由 MineDeck 直接管理，原目录保持不变。")
          : `已识别 MCDR：原位置接管会改写 ${words().run}（原有的另存）；再用 MCDR 启动时，端口已被占用会拦下。`)
      : "";
    const mcdrNote = mcdrStepText
      ? h("div", { class: "imp-nt is-warn", id: "imp-adopt-mcdr-step" },
          h("span", { html: icon("warn") }),
          h("span", { text: mcdrStepText }),
        )
      : null;
    const leftCol = h("div", { class: "s3-col" },
      h("h3", { class: "s3-col-h", text: "服务器配置" }),
      mcdrNote,
      h("div", { class: "s3-lgrid" + (proxy ? " is-proxy" : "") },
        h("div", { class: "s3-g-mem" }, memGrid.el),
        h("div", { class: "s3-fld s3-g-path" }, h("span", { class: "s3-fld-lb", text: "存储路径" }), pathBtnEl, pathNoteEl),
        portField && portField.el,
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

  function renderStep() {
    endStepCtx();
    stepCtx = ctx.child(stageEl);
    if (st.step === 0) renderStep0();
    else renderStep1();
    syncNav();
  }

  async function submitAdopt() {
    if (st.submitting || !st.scan) return;
    const nameErr = validateServerName(st.name, servers.value);
    if (nameErr) {
      if (coverCard) { coverCard.setNameBad(true, nameErr); shake(coverCard.nameInput); coverCard.focusName(); }
      return;
    }
    if (!isProxyCore(st.core) && !validPortNum(st.port)) {
      if (portField) portField.reject();
      return;
    }
    if (needEula() && !st.eula) {
      if (eulaRowEl) { eulaRowEl.classList.add("is-bad"); shake(eulaRowEl); }
      return;
    }
    st.submitting = true;
    syncNav();
    try {
      const s = st.scan;
      const name = st.name.trim() || s.name || "接管的服务器";
      const body = {
        dir: s.dir,
        name,
        core: st.core,
        mc: st.mc.trim(),
        ...(st.build ? { build: st.build } : {}),
        launchTarget: st.launchTarget,
        xmxMb: st.xmxMb || 4096,
        port: isProxyCore(st.core) ? 0 : validPortNum(st.port) || 25565, // 代理端的端口在它自己的配置里，这里不管
        javaMajor: st.javaMajor || 0,
        ...(st.javaPath ? { javaPath: st.javaPath } : {}),
        eula: true,
        place: st.place,
        ...(st.place === "copy" && st.root ? { root: st.root } : {}),
      };
      const taskId = await submitTask(ctx, {
        send: api => api.post("/api/adopt", body),
        record: id => {
          saveFormDraft(id, { route: "/import/adopt", flow: "adopt", state: { ...st, submitting: false } });
          saveTaskMeta(id, { name, core: st.core, mc: st.mc, dir: s.dir, place: st.place, icon: s.icon || "", from: "new" });
        },
        failTitle: "接管服务器失败",
      });
      go(`/task/${encodeURIComponent(taskId)}`);
    } catch (e) {
      if (isLeft(e)) return;
      st.submitting = false;
      toastErr("接管服务器失败", e);
      syncNav();
    }
  }

  renderStep();

  return {
    unmount() {
      endStepCtx();
    },
  };
}
