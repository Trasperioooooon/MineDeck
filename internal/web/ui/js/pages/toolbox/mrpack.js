// 导出 Modrinth 整合包（#/toolbox/mrpack，旧地址 #/toolbox/mrpack-export 自动重定向）。
// 支持两条流程：
//   - draft（自选模组，3 步）：配置整合包信息 → 选择整合包模组（复用 parts/mod-cart.js mode:"toolbox"）→ 确认导出清单
//   - instance（从已有模组服务器导出，2 步）：配置整合包信息 → 确认导出清单
// 保留底部导航胶囊；左右放 44 高悬浮「上一步」与主操作钮；草稿元数据按字段差量自动保存（带 X-Draft-Client / X-Draft-Seq 与 keepalive）。

import { api as rawApi, isLeft, streamURL } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env } from "../../core/env.js";
import * as router from "../../core/router.js";
import { spinWhile } from "../../kit/busy.js";
import { createCopyButton } from "../../kit/copy.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { createSlider } from "../../kit/slide.js";
import { skeletonRows } from "../../kit/states.js";
import { createSwitch } from "../../kit/switch.js";
import { toast, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { svg as coreSvg } from "../../lib/pixel16.js";
import { MOD_CORES } from "../../parts/inst-util.js";
import { createModCart } from "../../parts/mod-cart.js";

const EXPORT_AS = { mohist: "forge", banner: "fabric" };
const CORE_NAME = {
  fabric: "Fabric",
  forge: "Forge",
  neoforge: "NeoForge",
  mohist: "Mohist",
  banner: "Banner",
};
const CORE_NOTE = {
  mohist: "Mohist 是 Forge + Bukkit 混合端：导出时将按 Forge 客户端整合包写入依赖，仅包含模组，不会打包服务端插件。",
  banner: "Banner 是 Fabric + Bukkit 混合端：导出时将按 Fabric 客户端整合包写入依赖，仅包含模组，不会打包服务端插件。",
};
// 按 Modrinth 上支持 Fabric 的项目数从多到少（2026-12-23 查的）。没存过草稿时的默认版本由后端给（toolbox 的 readDraft），不在这里定
const MC_CHIPS = ["1.21.1", "1.20.1", "1.21.11", "26.2"];
const ENV_CN = { required: "必需", optional: "可选", unsupported: "不支持" };
const SRC_TIP = {
  draft: "从 Modrinth 挑选模组加入导出清单，同时支持添加仅客户端模组（如小地图、光影加载器）；该清单仅用于导出整合包，不会安装至任何服务器，且会自动保存",
  instance: "导出指定模组服务器 mods 文件夹中的模组；Modrinth 已收录的模组将由启动器在线下载，未收录的将完整打包至整合包内",
};
const NO_MODS_TIP = "暂无模组服务器（Fabric、Forge、NeoForge、Mohist、Banner），请先使用「自选模组」";

function parseMC(raw) {
  let s = String(raw || "").trim().replace(/^[vV]/, "");
  if (!s) return null;
  const cut = s.search(/[-+ ]/);
  if (cut >= 0) s = s.slice(0, cut);
  const parts = s.split(".");
  if (parts.length < 2 || parts.length > 3 || parts.some(p => !/^\d+$/.test(p))) return null;
  return [+parts[0], +parts[1], +(parts[2] || 0)];
}

function fmtBytes(n) {
  const v = Number(n) || 0;
  if (v < 1024) return `${v} B`;
  if (v < 1024 * 1024) return `${(v / 1024).toFixed(1)} KB`;
  return `${(v / (1024 * 1024)).toFixed(2)} MB`;
}

function hueOf(key) {
  let sum = 0;
  for (const ch of String(key || "")) sum += ch.charCodeAt(0);
  return sum % 10;
}

function envOf(f) {
  const ss = f.serverEnv || "required";
  const cs = f.clientEnv || "required";
  if (ss === "unsupported") {
    return ["仅客户端", "is-co", "服务端标记为不支持，仅需在客户端安装"];
  }
  if (cs === "unsupported") {
    return ["仅服务端", "", "仅需在服务端安装，客户端启动器导入时将跳过此项"];
  }
  if (cs === "required" && ss === "required") {
    return ["客户端 + 服务端", "", "客户端与服务端均需安装"];
  }
  return [
    `客户端${ENV_CN[cs] ?? "必需"}`,
    "",
    `Modrinth 标记：客户端${ENV_CN[cs] ?? "必需"}，服务端${ENV_CN[ss] ?? "必需"}。启动器导入整合包时，可选项将由玩家自行选择是否安装`,
  ];
}

function makeDraftClientId() {
  return "tb_" + Date.now().toString(36) + "_" + Math.random().toString(36).slice(2, 8);
}

function shakeNode(el) {
  if (!el) return;
  el.classList.remove("k-shake");
  void el.offsetWidth;
  el.classList.add("k-shake");
}

export function mountMrpack(ctx) {
  const draftClientId = makeDraftClientId();
  let draftSeq = 0;
  let draftTimer = 0;
  let draftLoaded = false;
  let draftSent = null;
  let destroyed = false;

  const st = {
    step: 0,
    src: "draft", // "draft" | "instance"
    name: "我的整合包",
    nameTouched: false,
    ver: "1.0.0",
    sum: "",
    core: "fabric",
    mc: "1.20.1",
    lv: "",
    inst: "",
    includeConfig: false,
    withDeps: true,
    dest: "",
    local: appInfo.value?.local !== false,
    modServers: [],
    draftErr: false,
    cartTotal: 0,
    loaded: false,
    previewSeq: 0,
    preview: null,
    previewErr: "",
    busy: false,
    result: null,
  };

  let stepCleanup = [];
  let modCart = null;
  let navBackBtn = null;
  let navNextBtn = null;
  let pageWrap = null;
  let msgEl = null;

  const stepsOf = () => (st.src === "draft"
    ? ["配置整合包信息", "选择整合包模组", "确认导出清单"]
    : ["配置整合包信息", "确认导出清单"]);
  const isLastStep = () => st.step === stepsOf().length - 1;
  const currentServer = () => st.modServers.find(s => s.name === st.inst) || st.modServers[0] || null;
  const exportCore = () => {
    if (st.src === "draft") return st.core;
    const srv = currentServer();
    if (!srv) return "fabric";
    return EXPORT_AS[srv.core] || srv.core;
  };

  function draftSnapshot() {
    return {
      name: st.name.trim(),
      versionId: st.ver.trim(),
      summary: st.sum.trim(),
      core: st.core,
      mc: st.mc.trim(),
      loaderVersion: st.lv.trim(),
      includeConfig: !!st.includeConfig,
    };
  }

  const failed = new Set(); // 没存成、还没放回「没发过」的那几次

  // hiding：正在刷新、关页。这时在途的请求是浏览器断掉的，多半已经送到，不当成没存成
  function flushDraftNow({ hiding = false } = {}) {
    if (draftTimer) {
      clearTimeout(draftTimer);
      draftTimer = 0;
    }
    if (!hiding) for (const back of [...failed]) back();
    if (!draftLoaded || st.draftErr || !draftSent) return;
    const cur = draftSnapshot();
    const diff = {};
    let has = false;
    for (const k of Object.keys(cur)) {
      if (cur[k] !== draftSent[k]) {
        diff[k] = cur[k];
        has = true;
      }
    }
    if (!has) return;
    const seq = ++draftSeq;
    const prevSent = { ...draftSent };
    draftSent = { ...draftSent, ...diff };
    rawApi.put("/api/toolbox/mrpack/draft", diff, {
      headers: {
        "X-Draft-Client": draftClientId,
        "X-Draft-Seq": String(seq),
      },
      keepalive: true,
    }).catch(() => {
      // 失败时把没发成功的键恢复，方便下次继续自动保存。缓一秒再恢复：刷新、关页时浏览器先断掉还没回来的请求，
      // 紧接着才是 pagehide，那些请求多半已经送到了，当成没发过再补发，就拿旧值盖掉了别的窗口刚存的。
      // 这一秒里换步骤、离开这一页要存草稿的，不等，先恢复再发（见 flushDraftNow）
      const back = () => {
        if (!failed.delete(back)) return;
        for (const k of Object.keys(diff)) {
          if (draftSent && draftSent[k] === diff[k]) draftSent[k] = prevSent[k];
        }
      };
      failed.add(back);
      setTimeout(back, 1000);
    });
  }

  function scheduleDraftSave(delay = 400) {
    if (!draftLoaded || st.draftErr) return;
    if (draftTimer) clearTimeout(draftTimer);
    if (delay <= 0) {
      flushDraftNow();
      return;
    }
    draftTimer = setTimeout(() => {
      draftTimer = 0;
      flushDraftNow();
    }, delay);
  }

  const onPageHide = () => flushDraftNow({ hiding: true });
  window.addEventListener("pagehide", onPageHide);

  function cleanStep() {
    for (const fn of stepCleanup) {
      try { fn(); } catch { /* ignore */ }
    }
    stepCleanup = [];
    if (modCart) {
      modCart.destroy();
      modCart = null;
    }
  }

  function setMsg(txt) {
    if (msgEl) msgEl.textContent = txt || "";
  }

  function whyNextHeld() {
    if (st.busy) return "";
    if (st.step === 0) {
      if (st.src === "draft" && !parseMC(st.mc)) return "无法识别版本号";
      if (st.src === "instance" && !currentServer()) return "暂无可导出的模组服务器";
      return "";
    }
    if (!isLastStep()) {
      return st.cartTotal <= 0 ? "请至少选择一个模组" : "";
    }
    if (st.result) return "";
    if (!st.loaded) return "";
    if (st.previewErr) return st.previewErr;
    const p = st.preview;
    if (!p || ((p.downloadCount || 0) + (p.overrideCount || 0) === 0)) {
      return "清单里没有可打包的文件";
    }
    return "";
  }

  function syncNav() {
    if (!navNextBtn) return;
    if (st.busy) {
      navNextBtn.disabled = true;
      setHold(navNextBtn, "");
      navNextBtn.replaceChildren(
        h("span", { class: "wbtn-lbl" },
          h("span", { html: icon("spinner", "tb-spin") }).firstElementChild,
          "生成中",
        ),
      );
      return;
    }
    navNextBtn.disabled = false;

    const why = whyNextHeld();
    if (!isLastStep()) {
      navNextBtn.replaceChildren(
        h("span", { class: "wbtn-lbl" },
          "下一步",
          h("span", { html: icon("chevronRight") }).firstElementChild,
        ),
      );
      setHold(navNextBtn, why, {
        onHold: () => {
          if (st.step === 0 && st.src === "draft" && !parseMC(st.mc)) {
            const mcInp = pageWrap.querySelector("#mp-mc");
            shakeNode(mcInp);
            mcInp?.focus({ preventScroll: true });
          } else if (st.step === 1 && st.src === "draft" && st.cartTotal <= 0) {
            setMsg("请至少选择一个模组");
            shakeNode(pageWrap.querySelector(".mc-cart .mc-lwrap"));
          }
        },
      });
      return;
    }

    if (st.result) {
      setHold(navNextBtn, "");
      navNextBtn.dataset.tip = "玩家获取后可在启动器中选择「导入整合包」（支持 Modrinth App、Prism、HMCL、PCL2 等），选择此 .mrpack 文件即可自动创建对应版本与加载器并下载模组。";
      navNextBtn.replaceChildren(
        h("span", { class: "wbtn-lbl" },
          h("span", { html: icon("download") }).firstElementChild,
          "下载整合包",
        ),
      );
      return;
    }

    delete navNextBtn.dataset.tip;
    navNextBtn.disabled = !st.loaded && !st.previewErr;
    navNextBtn.replaceChildren(h("span", { class: "wbtn-lbl", text: "生成整合包" }));
    setHold(navNextBtn, why, {
      onHold: () => setMsg(why),
    });
  }

  // ---- 第 1 步：配置整合包信息 ----
  function renderStep1(panelHost) {
    const panel = h("div", { class: "tb-panel tb-mp1" });

    // 左栏：整合包信息
    const infoCol = h("div", { class: "tb-col" }, h("h3", { class: "tb-col-hd", text: "整合包信息" }));

    const renderDraftErrNote = () => {
      const old = infoCol.querySelector(".tb-dnote");
      if (!st.draftErr || st.src !== "draft") {
        old?.remove();
        return;
      }
      if (old) return;
      const retryBtn = h("button", {
        type: "button",
        class: "tb-ib",
        "data-act": "retry-draft",
        "aria-label": "重新读取草稿",
        "data-tip": "重新读取草稿；读取成功后将恢复已保存内容，当前修改不会保留",
        html: icon("refresh"),
        onclick: () => spinWhile(retryBtn, async () => {
          try {
            await loadDraft(true);
            renderDraftErrNote();
            nameInp.value = st.name;
            verInp.value = st.ver;
            sumInp.value = st.sum;
            renderDet();
            syncNav();
            toast("已恢复上次保存的草稿");
          } catch (e) {
            if (!isLeft(e)) toastErr("读取草稿失败", e);
          }
        }),
      });
      const note = h("div", { class: "tb-dnote" },
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: "无法读取上次保存的草稿，当前修改不会自动保存" }),
        retryBtn,
      );
      infoCol.querySelector(".tb-col-hd").after(note);
    };

    const nameInp = h("input", {
      id: "mp-name",
      type: "text",
      class: "tb-inp",
      maxlength: "100",
      placeholder: "我的整合包",
      value: st.name,
      oninput: () => {
        st.name = nameInp.value;
        st.nameTouched = true;
        if (st.src === "draft") scheduleDraftSave(400);
      },
    });
    const verInp = h("input", {
      id: "mp-ver",
      type: "text",
      class: "tb-inp is-mono",
      maxlength: "50",
      placeholder: "1.0.0",
      value: st.ver,
      "data-tip": "整合包自身版本号；更新内容重新分发时递增，供启动器区分版本新旧",
      oninput: () => {
        st.ver = verInp.value;
        if (st.src === "draft") scheduleDraftSave(400);
      },
    });
    const sumInp = h("input", {
      id: "mp-sum",
      type: "text",
      class: "tb-inp",
      maxlength: "300",
      placeholder: "一句话介绍",
      value: st.sum,
      oninput: () => {
        st.sum = sumInp.value;
        if (st.src === "draft") scheduleDraftSave(400);
      },
    });

    infoCol.append(
      h("div", { class: "tb-fld" }, h("label", { class: "tb-lb", for: "mp-name", text: "整合包名称" }), nameInp),
      h("div", { class: "tb-fld" }, h("label", { class: "tb-lb", for: "mp-ver", text: "版本号" }), verInp),
      h("div", { class: "tb-fld" }, h("label", { class: "tb-lb", for: "mp-sum", text: "简介（选填）" }), sumInp),
    );
    renderDraftErrNote();

    // 右栏：模组来源
    const hasMods = st.modServers.length > 0;
    const srcSeg = createSeg({
      label: "模组来源",
      value: st.src,
      options: [
        { value: "draft", label: "自选模组", tip: SRC_TIP.draft },
        {
          value: "instance",
          label: "从已有服务器导出",
          tip: hasMods ? SRC_TIP.instance : undefined,
          disabled: !hasMods,
          reason: hasMods ? "" : NO_MODS_TIP,
        },
      ],
      onChange: v => {
        if (v === st.src) return;
        if (st.src === "draft" && v === "instance") flushDraftNow();
        st.src = v;
        if (v === "instance") {
          const srv = currentServer();
          if (srv) {
            st.inst = srv.name;
            if (!st.nameTouched) {
              st.name = srv.name;
              nameInp.value = srv.name;
            }
          }
        } else if (!st.nameTouched) {
          st.name = (draftSent && draftSent.name) || "我的整合包";
          nameInp.value = st.name;
        }
        renderDraftErrNote();
        renderDet();
        syncNav();
      },
    });
    stepCleanup.push(() => srcSeg.destroy());

    const detHost = h("div", { class: "tb-det", id: "mp-det" });
    let detCleanups = [];
    const clearDet = () => {
      for (const fn of detCleanups) {
        try { fn(); } catch { /* ignore */ }
      }
      detCleanups = [];
    };
    stepCleanup.push(clearDet);

    function renderDet() {
      clearDet();
      detHost.replaceChildren();

      if (st.src === "draft") {
        const coreSeg = createSeg({
          label: "加载器",
          value: st.core,
          options: [
            { value: "fabric", label: "Fabric" },
            { value: "neoforge", label: "NeoForge" },
            { value: "forge", label: "Forge" },
          ],
          onChange: c => {
            st.core = c;
            scheduleDraftSave(0);
          },
        });
        detCleanups.push(() => coreSeg.destroy());

        const mcNote = h("div", { class: "tb-fnote is-bad", id: "mp-mcnote" });
        const syncMcNote = () => {
          const valid = !!parseMC(st.mc);
          mcInp.classList.toggle("is-bad", !valid);
          mcNote.replaceChildren();
          if (!valid) {
            mcNote.append(h("span", { html: icon("warn") }).firstElementChild, "无法识别版本号");
          }
          chipsBox.querySelectorAll(".tb-chip").forEach(b => {
            b.classList.toggle("is-on", b.dataset.mc === st.mc.trim());
          });
        };

        const mcInp = h("input", {
          id: "mp-mc",
          type: "text",
          class: "tb-inp is-mono",
          maxlength: "40",
          placeholder: "1.20.1",
          spellcheck: "false",
          autocomplete: "off",
          value: st.mc,
          oninput: () => {
            st.mc = mcInp.value;
            syncMcNote();
            syncNav();
            scheduleDraftSave(400);
          },
        });

        const chipsBox = h("div", { class: "tb-chips", id: "mp-chips" }, ...MC_CHIPS.map(v => h("button", {
          type: "button",
          class: "tb-chip" + (st.mc.trim() === v ? " is-on" : ""),
          "data-mc": v,
          text: v,
          onclick: () => {
            st.mc = v;
            mcInp.value = v;
            syncMcNote();
            syncNav();
            scheduleDraftSave(0);
          },
        })));

        const lvInp = h("input", {
          id: "mp-lv",
          type: "text",
          class: "tb-inp is-mono",
          maxlength: "80",
          placeholder: "留空使用官方推荐",
          spellcheck: "false",
          autocomplete: "off",
          value: st.lv,
          "data-tip": "写入整合包的加载器版本；留空时将在导出时自动获取对应游戏版本的官方推荐版本",
          oninput: () => {
            st.lv = lvInp.value;
            scheduleDraftSave(400);
          },
        });

        syncMcNote();
        detHost.append(
          h("div", { class: "tb-fld" }, h("span", { class: "tb-lb", text: "加载器" }), coreSeg.el),
          h("div", { class: "tb-g2" },
            h("div", { class: "tb-fld" }, h("label", { class: "tb-lb", for: "mp-mc", text: "游戏版本" }), mcInp, chipsBox, mcNote),
            h("div", { class: "tb-fld" }, h("label", { class: "tb-lb", for: "mp-lv", text: "加载器版本（选填）" }), lvInp),
          ),
        );
        return;
      }

      // instance 模式：模组服务器列表 + 一并打包 config/ + 混合端提示
      const curSrv = currentServer();
      if (curSrv) st.inst = curSrv.name;

      const hl = h("i", { class: "tb-hl", "aria-hidden": "true" });
      const listEl = h("div", { class: "tb-srv-list", id: "mp-srv" }, hl);
      const hybridNote = h("div", { class: "tb-cfgrow-note", id: "mp-cnote" });

      const paintHybridNote = srv => {
        hybridNote.replaceChildren();
        if (!srv || !CORE_NOTE[srv.core]) return;
        hybridNote.dataset.tip = CORE_NOTE[srv.core];
        hybridNote.append(
          h("span", { html: icon("info") }).firstElementChild,
          `按 ${CORE_NAME[EXPORT_AS[srv.core]]} 导出，不含插件`,
        );
      };

      const rows = st.modServers.map(srv => {
        const on = srv.name === st.inst;
        const btn = h("button", {
          type: "button",
          class: "tb-srow-srv" + (on ? " is-on" : ""),
          "data-srv": srv.name,
          onclick: () => {
            if (st.inst === srv.name) return;
            st.inst = srv.name;
            if (!st.nameTouched) {
              st.name = srv.name;
              nameInp.value = srv.name;
            }
            rows.forEach(r => r.classList.toggle("is-on", r.dataset.srv === srv.name));
            slider.place(true);
            paintHybridNote(srv);
          },
        },
          h("span", { html: coreSvg(srv.core || "unknown", 32) }).firstElementChild,
          h("span", { class: "tb-srow-srv-n", text: srv.name }),
          h("span", { class: "tb-srow-srv-k", text: `${CORE_NAME[srv.core] || srv.core} ${srv.mc || ""}`.trim() }),
        );
        listEl.appendChild(btn);
        return btn;
      });

      const srvWrap = h("div", { class: "tb-srvw" }, listEl);
      const slider = createSlider(listEl, { indicator: hl, itemSelector: ".tb-srow-srv.is-on", axis: "y" });
      const vs = attachVScroll(listEl);
      detCleanups.push(() => { slider.destroy(); vs.destroy(); });

      const cfgSw = createSwitch({
        ariaLabel: "一并打包 config/",
        checked: st.includeConfig,
        onChange: on => {
          st.includeConfig = on;
          scheduleDraftSave(0);
        },
      });
      const cfgRow = h("div", { class: "tb-cfgrow" },
        h("div", {
          class: "tb-cfgrow-lb",
          "data-tip": "将 config 文件夹打包至 overrides/config/。系统会自动尽量排除疑似包含密码、令牌或密钥的配置文件，但可能存在遗漏，分享前请在下一步核对已包含的配置文件列表",
        }, cfgSw.el, h("span", { text: "一并打包 config/" })),
        hybridNote,
      );

      paintHybridNote(curSrv);
      detHost.append(srvWrap, cfgRow);
      requestAnimationFrame(() => {
        if (listEl.isConnected) slider.place(false);
      });
    }

    const srcCol = h("div", { class: "tb-col" }, h("h3", { class: "tb-col-hd", text: "模组来源" }), srcSeg.el, detHost);
    renderDet();

    panel.append(infoCol, srcCol);
    panelHost.replaceChildren(panel);
  }

  // ---- 第 2 步（仅自选模组）：复用 parts/mod-cart.js ----
  function renderStep2(panelHost) {
    const panel = h("div", { class: "tb-panel tb-addon" + (st.withDeps ? "" : " is-no-deps") });

    const emptySub = () => `点击左侧 + 添加${st.withDeps ? "，前置依赖将自动补全" : ""}。`;
    modCart = createModCart({
      ctx,
      mode: "toolbox",
      core: st.core,
      mc: st.mc.trim() || "1.20.1",
      coreLabel: CORE_NAME[st.core] || st.core,
      emptySub: emptySub(),
      onChange: summary => {
        st.cartTotal = (summary.count || 0) + (summary.localCount || 0);
        if (st.cartTotal > 0) setMsg("");
        syncNav();
      },
    });

    // 在待装清单栏 .mc-drop 之前插入「自动添加必装前置」开关与拦截提示行（不修改 parts/mod-cart.js）
    const cartCol = modCart.el.querySelector(".mc-cart");
    const dropEl = cartCol?.querySelector(".mc-drop");
    msgEl = h("span", { class: "tb-msg", id: "mp-cmsg" });
    const depsSw = createSwitch({
      ariaLabel: "自动添加必装前置",
      checked: st.withDeps,
      onChange: on => {
        st.withDeps = on;
        panel.classList.toggle("is-no-deps", !on);
      },
    });
    const cdepsEl = h("div", {
      class: "tb-cdeps",
      "data-tip": "添加模组时自动将其必装前置加入清单，避免客户端启动时缺少依赖",
    }, depsSw.el, h("span", { class: "tb-cdeps-t", text: "自动添加必装前置" }), msgEl);

    if (cartCol && dropEl) {
      cartCol.insertBefore(cdepsEl, dropEl);
    } else if (cartCol) {
      cartCol.appendChild(cdepsEl);
    }

    panel.appendChild(modCart.el);
    panelHost.replaceChildren(panel);
  }

  // ---- 最后一步：确认导出清单（自动预演 + 保存文件夹 + 生成 + SHA-1 复制 + 下载） ----
  function renderStep3(panelHost) {
    const core = exportCore();
    const srv = currentServer();
    const mc = st.src === "draft" ? (st.mc.trim() || "1.20.1") : (srv?.mc || "");
    const lv = st.src === "draft" && st.lv.trim() ? st.lv.trim() : "官方推荐版本";
    const packTitle = st.name.trim() || (st.src === "instance" && srv ? srv.name : "我的整合包");
    const packVer = st.ver.trim() || "1.0.0";
    const sub = st.sum.trim() || (st.src === "draft"
      ? `Minecraft ${mc} · ${CORE_NAME[core] || core} ${lv}`
      : `从「${srv?.name || ""}」导出 · Minecraft ${mc} · ${CORE_NAME[core] || core}`);

    const cov = h("div", { class: "tb-mcov", "data-cover": core },
      h("span", { class: "tb-mcov-av", html: coreSvg(core, 32) }),
      h("div", { class: "tb-mcov-tt" },
        h("div", { class: "tb-mcov-nm" },
          h("span", { class: "tb-mcov-nm-t", text: packTitle }),
          h("span", { class: "tb-mcov-v", text: packVer }),
        ),
        h("div", {
          class: "tb-mcov-sb",
          text: sub,
          "data-tip": `写入 modrinth.index.json 的依赖：minecraft ${mc} · ${core === "fabric" ? "fabric-loader" : core} ${lv}`,
        }),
      ),
    );

    const fCnt = h("span", { class: "tb-col-cnt", id: "mp-fcnt" });
    const oCnt = h("span", { class: "tb-col-cnt", id: "mp-ocnt" });
    const fList = h("div", { class: "tb-mp3-list", id: "mp-flist" });
    const oList = h("div", { class: "tb-mp3-list", id: "mp-olist" });

    const leftCol = h("div", { class: "tb-col" },
      h("h3", { class: "tb-col-hd" },
        h("span", { text: "在线下载", "data-tip": "写入 modrinth.index.json，导入时由启动器从 Modrinth 官方下载" }),
        fCnt,
      ),
      fList,
    );
    const rightCol = h("div", { class: "tb-col" },
      h("h3", { class: "tb-col-hd" },
        h("span", { text: "打包至 overrides", "data-tip": "完整打包至压缩包内的 overrides 文件夹，玩家无需额外下载" }),
        oCnt,
      ),
      oList,
    );

    const vsLeft = attachVScroll(fList);
    const vsRight = attachVScroll(oList);
    stepCleanup.push(() => { vsLeft.destroy(); vsRight.destroy(); });

    const strip = h("div", { class: "tb-strip", id: "mp-strip" });
    msgEl = h("span", { class: "tb-msg", id: "mp-msg" });

    function renderStrip() {
      strip.replaceChildren();
      if (st.result) {
        const r = st.result;
        const tip = r.fileName + (r.savedPath ? `\n已保存至 ${r.savedPath}` : "");
        const copyBtn = createCopyButton({
          text: r.sha1 || "",
          label: "复制 SHA-1",
          tip: "复制 SHA-1",
        });
        strip.append(
          h("div", { class: "tb-res" },
            h("span", { class: "tb-res-ok", html: icon("check") }),
            h("span", { class: "tb-res-fn", text: r.fileName || "modpack.mrpack", "data-tip": tip }),
            h("span", { class: "tb-res-facts", text: `${fmtBytes(r.size)}${r.savedPath ? " · 已保存至文件夹" : ""}` }),
            h("span", { class: "tb-sp" }),
            h("span", { class: "tb-res-hk", text: "SHA-1" }),
            h("span", { class: "tb-res-hv", text: r.sha1 || "" }),
            copyBtn,
          ),
          msgEl,
        );
        return;
      }

      // 同时存一份到文件夹：只能靠选文件夹的框，Linux 上弹不出，整个框不出，只用浏览器下载（作者 12-16 定）
      if (env.isLinux) {
        strip.append(h("span", { class: "tb-sp" }), msgEl);
        return;
      }
      const pathBtn = h("button", {
        type: "button",
        class: "tb-pathf" + (st.local ? "" : " is-off"),
        "aria-disabled": st.local ? undefined : "true",
        "data-tip": st.local
          ? (st.dest ? `已选文件夹：${st.dest}` : "可选：除浏览器下载外，同时保存一份到本机指定文件夹")
          : "远程管理时无法直接写入主机文件夹，生成后点击「下载整合包」即可保存到当前设备",
        onclick: async () => {
          if (!st.local) return;
          try {
            const res = await ctx.api.post("/api/pickdir", { title: "选择整合包保存文件夹" });
            if (res && res.path) {
              st.dest = res.path;
              renderStrip();
            }
          } catch (e) {
            if (!isLeft(e)) toastErr("选择文件夹失败", e);
          }
        },
      },
        h("span", { html: icon("folder") }).firstElementChild,
        st.dest
          ? h("span", { class: "tb-pathf-val", text: st.dest })
          : h("span", { class: "tb-pathf-ph", text: "同时保存至本机文件夹（选填）…" }),
      );

      if (st.local && st.dest) {
        const clr = h("button", {
          type: "button",
          class: "tb-ib",
          "aria-label": "清除保存文件夹",
          "data-tip": "清除保存文件夹",
          html: icon("x"),
          onclick: e => {
            e.stopPropagation();
            st.dest = "";
            renderStrip();
          },
        });
        pathBtn.appendChild(clr);
      }

      strip.append(pathBtn, h("span", { class: "tb-sp" }), msgEl);
    }

    function makeSkels(n) {
      const frag = document.createDocumentFragment();
      for (let i = 0; i < n; i++) {
        frag.appendChild(h("div", { class: "tb-frow is-skel", "aria-hidden": "true" },
          h("span", { class: "tb-fmt" }),
          h("div", { class: "tb-fm-body" }, h("i"), h("i")),
        ));
      }
      return frag;
    }

    function buildPayload() {
      const base = {
        source: st.src,
        name: packTitle,
        versionId: packVer,
        summary: st.sum.trim(),
      };
      if (st.src === "instance") {
        base.inst = srv ? srv.name : st.inst;
        base.includeConfig = !!st.includeConfig;
      } else {
        base.core = st.core;
        base.mc = mc;
        base.loaderVersion = st.lv.trim();
        base.withDeps = !!st.withDeps;
      }
      return base;
    }

    async function runPreview() {
      const seq = ++st.previewSeq;
      st.loaded = false;
      st.preview = null;
      st.previewErr = "";
      setMsg("");
      fCnt.textContent = "";
      oCnt.textContent = "";
      fList.dataset.tip = "正在整理导出清单与 Modrinth 校验信息…";
      oList.dataset.tip = "正在整理导出清单与 Modrinth 校验信息…";
      fList.replaceChildren(makeSkels(5));
      oList.replaceChildren(makeSkels(2));
      syncNav();

      try {
        const res = await ctx.api.post("/api/toolbox/mrpack/preview", buildPayload());
        if (destroyed || seq !== st.previewSeq) return;
        st.preview = res;
        st.loaded = true;
        delete fList.dataset.tip;
        delete oList.dataset.tip;

        const files = Array.isArray(res?.files) ? res.files : [];
        const overrides = Array.isArray(res?.overrides) ? res.overrides : [];
        const warnings = Array.isArray(res?.warnings) ? res.warnings : [];

        fCnt.textContent = `· ${files.length}`;
        oCnt.textContent = `· ${overrides.length}`;

        // 左栏：在线下载
        fList.replaceChildren();
        if (!files.length) {
          fList.appendChild(h("div", { class: "tb-rnone", text: "无在线下载项" }));
        } else {
          for (const f of files) {
            const title = f.title || f.fileName || "未命名模组";
            const letter = (title.replace(/^[^A-Za-z]*\s?/, "")[0] || title[0] || "?").toUpperCase();
            const [envLabel, envCls, envTip] = envOf(f);
            fList.appendChild(h("div", { class: "tb-frow" },
              h("span", { class: "tb-fmt", "data-hue": String(hueOf(title)), text: letter }),
              h("div", { class: "tb-fm-body" },
                h("div", { class: "tb-fm-n" },
                  h("span", { class: "tb-fm-nt", text: title }),
                  f.fromDep ? h("span", { class: "tb-ftag", text: "前置" }) : null,
                ),
                h("div", { class: "tb-fm-why", text: f.packPath || f.fileName || "", "data-tip": f.packPath || f.fileName || "" }),
              ),
              h("span", { class: "tb-env" + (envCls ? " " + envCls : ""), text: envLabel, "data-tip": envTip }),
            ));
          }
        }

        // 右栏：overrides + 打包提醒
        oList.replaceChildren();
        if (!overrides.length) {
          oList.appendChild(h("div", { class: "tb-rnone", text: "无" }));
        } else {
          for (const o of overrides) {
            const packPath = o.packPath || "";
            const isCfg = packPath.includes("/config/") || packPath.startsWith("overrides/config/");
            const displayName = o.fileName || (o.title || packPath).split("/").pop();
            oList.appendChild(h("div", { class: "tb-frow" },
              h("span", { class: "tb-fmt is-jar", html: icon(isCfg ? "doc" : "package") }),
              h("div", { class: "tb-fm-body" },
                h("div", { class: "tb-fm-n" }, h("span", { class: "tb-fm-nt", text: displayName })),
                h("div", { class: "tb-fm-why", text: packPath || o.title || "", "data-tip": o.note || packPath }),
              ),
            ));
          }
        }

        if (warnings.length) {
          oList.appendChild(h("div", { class: "tb-lh3" },
            "打包提醒",
            h("span", { class: "tb-col-cnt", text: `· ${warnings.length}` }),
          ));
          for (const w of warnings) {
            const txt = typeof w === "string" ? w : String(w?.text || w || "");
            oList.appendChild(h("div", { class: "tb-wrow", "data-tip": txt },
              h("span", { html: icon("warn") }).firstElementChild,
              h("span", { text: txt }),
            ));
          }
        }

        vsLeft.paint();
        vsRight.paint();
        syncNav();
      } catch (e) {
        if (isLeft(e) || destroyed || seq !== st.previewSeq) return;
        st.previewErr = (e && (e.hint || e.raw || e.message)) || "预览导出清单失败";
        st.loaded = true;
        delete fList.dataset.tip;
        delete oList.dataset.tip;
        fList.replaceChildren(h("div", { class: "tb-wrow" },
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", { text: st.previewErr }),
        ));
        oList.replaceChildren();
        syncNav();
      }
    }

    renderStrip();
    panelHost.replaceChildren(h("div", { class: "tb-panel tb-mp3" }, cov, leftCol, rightCol, strip));
    runPreview();

    // 暴露给 handleNext 执行 build 时刷新结果条
    panelHost._renderStrip = renderStrip;
    panelHost._buildPayload = buildPayload;
  }

  // ---- 步骤总渲染 ----
  const titleEl = h("h1", { class: "tb-q" });
  const panelHost = h("div", { style: "width: 100%;" });

  function renderStep() {
    cleanStep();
    const names = stepsOf();
    if (st.step >= names.length) st.step = names.length - 1;
    if (st.step < 0) st.step = 0;
    titleEl.textContent = names[st.step];

    if (st.step === 0) {
      st.result = null;
      renderStep1(panelHost);
    } else if (st.src === "draft" && st.step === 1) {
      st.result = null;
      renderStep2(panelHost);
    } else {
      renderStep3(panelHost);
    }
    syncNav();
  }

  async function handleBack() {
    if (st.busy) return;
    if (st.step === 0) {
      flushDraftNow();
      router.go("/toolbox");
      return;
    }
    st.result = null;
    st.step -= 1;
    renderStep();
  }

  async function handleNext() {
    if (st.busy) return;
    if (!isLastStep()) {
      if (whyNextHeld()) return;
      if (st.step === 0 && st.src === "draft") flushDraftNow();
      st.step += 1;
      renderStep();
      return;
    }

    if (st.result) {
      const a = h("a", {
        href: streamURL(`/api/toolbox/mrpack/download/${encodeURIComponent(st.result.downloadId)}`),
        download: st.result.fileName || "modpack.mrpack",
        hidden: true,
      });
      document.body.appendChild(a);
      a.click();
      a.remove();
      return;
    }

    if (!st.loaded || whyNextHeld()) return;
    const buildPayload = panelHost._buildPayload;
    if (typeof buildPayload !== "function") return;

    st.busy = true;
    setMsg("");
    syncNav();
    try {
      const payload = buildPayload();
      if (st.local && st.dest.trim()) payload.destDir = st.dest.trim();
      const res = await ctx.api.post("/api/toolbox/mrpack/build", payload);
      if (destroyed) return;
      st.result = res;
      if (typeof panelHost._renderStrip === "function") panelHost._renderStrip();
    } catch (e) {
      if (!isLeft(e) && !destroyed) {
        const reason = (e && (e.hint || e.raw || e.message)) || "生成整合包失败";
        setMsg(reason);
        toastErr("生成整合包失败", e);
      }
    } finally {
      if (!destroyed) {
        st.busy = false;
        syncNav();
      }
    }
  }

  async function loadDraft(applyToForm = true) {
    const d = await ctx.api.get("/api/toolbox/mrpack/draft");
    if (destroyed) return;
    st.draftErr = false;
    draftLoaded = true;
    const norm = {
      name: String(d?.name || "我的整合包").trim() || "我的整合包",
      versionId: String(d?.versionId || "1.0.0").trim() || "1.0.0",
      summary: String(d?.summary || "").trim(),
      core: ["fabric", "neoforge", "forge"].includes(d?.core) ? d.core : "fabric",
      mc: String(d?.mc || "1.20.1").trim() || "1.20.1",
      loaderVersion: String(d?.loaderVersion || "").trim(),
      includeConfig: !!d?.includeConfig,
    };
    draftSent = { ...norm };
    if (applyToForm) {
      st.name = norm.name;
      st.nameTouched = false;
      st.ver = norm.versionId;
      st.sum = norm.summary;
      st.core = norm.core;
      st.mc = norm.mc;
      st.lv = norm.loaderVersion;
      st.includeConfig = norm.includeConfig;
    }
  }

  // ---- 骨架挂入 ----
  navBackBtn = h("button", {
    type: "button",
    class: "wbtn wbtn-back",
    onclick: () => handleBack(),
  }, h("span", { class: "wbtn-lbl" }, h("span", { html: icon("chevronRight") }).firstElementChild, "上一步"));

  navNextBtn = h("button", {
    type: "button",
    class: "wbtn wbtn-next",
    onclick: () => handleNext(),
  });

  pageWrap = h("div", { class: "tb-page" }, titleEl, panelHost);
  const navBar = h("div", { class: "tb-nav" },
    h("div", { class: "tb-nav-in" }, navBackBtn, h("span", { class: "tb-sp" }), navNextBtn),
  );
  ctx.el.replaceChildren(pageWrap, navBar);
  // 草稿回来以前：标题、按键照第一步画好，面板里放骨架，下一步先点不了
  titleEl.textContent = stepsOf()[0];
  panelHost.replaceChildren(h("div", { class: "tb-panel" }, skeletonRows({ count: 5 })));
  syncNav();
  setIdle(navNextBtn, true);

  // 初始化并行加载：程序信息、服务器列表与持久化草稿
  Promise.all([
    appInfo.load().then(info => {
      if (!destroyed && info) st.local = info.local !== false;
    }).catch(() => {}),
    servers.load().then(list => {
      if (destroyed) return;
      st.modServers = (list || []).filter(s => MOD_CORES.has(s.core));
      if (st.modServers.length && !st.inst) st.inst = st.modServers[0].name;
    }).catch(() => {}),
    loadDraft(true).catch(e => {
      if (!isLeft(e) && !destroyed) {
        st.draftErr = true;
        draftLoaded = false;
      }
    }),
  ]).finally(() => {
    if (!destroyed) renderStep();
  });

  return () => {
    destroyed = true;
    window.removeEventListener("pagehide", onPageHide);
    flushDraftNow();
    cleanStep();
  };
}
