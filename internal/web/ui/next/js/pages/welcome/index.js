// 第一次打开：首次引导与新版用户服务协议（B5-18 至 B5-23，草图 welcome.js）。
// 新用户一页放完（协议 + 下载源与存放文件夹 + 同意条）；老用户（tosVersion < 2）只补协议；
// 同意前零写入，本机新用户位置不合适时先弹出搬家建议卡再决定留在这里或搬过去。

import { api } from "../../core/api.js";
import { esc, h } from "../../core/dom.js";
import { SHARED } from "../../core/env.js";
import { play, reduced } from "../../core/motion.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { showPageState } from "../../kit/states.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { configBrokenText } from "../../parts/config-broken.js";

export const styles = ["pages/welcome.css"];

// 协议全文：作者 11-29 新版《用户服务协议与免责声明》，逐字照抄 design-system/redesign/welcome.js 的 TERMS。
const TERMS = `<p>在下载、安装或使用 MineDeck（以下简称“本软件”）前，请仔细阅读本协议。<b class="wl-em">您点击同意或实际使用本软件，即视为您已充分理解并同意接受本协议的全部约束。</b></p>`
  + `<p>本软件为开源、免费的 Minecraft Java 版服务端部署与管理辅助工具，仅从 Mojang、PaperMC 等公开上游渠道获取服务端程序并在本地配置运行环境。<b>本软件不包含、不托管亦不分发任何游戏客户端，不修改游戏程序本体，亦不提供任何绕过或破解正版验证的功能。</b></p>`
  + `<ol>`
  + `<li><b>非官方声明与主体说明</b>：本软件为独立开源项目，由个人作者发起并由开源社区贡献者共同参与开发与维护；随迹（杭州）信息技术有限公司仅为其提供官网托管、合规备案及相关基础设施支持，不改变本软件的社区开源属性。本项目及上述各方与 Mojang Studios、Microsoft 及网易公司（中国大陆地区《我的世界》运营方）均无任何隶属、合作、赞助或授权关系。<i lang="en">NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT.</i> “Minecraft”及相关商标归其各自权利人所有。</li>`
  + `<li><b>第三方协议遵守</b>：使用本软件搭建与运行服务端，您须严格遵守 <b>Minecraft 最终用户许可协议（EULA）</b>、Microsoft 服务协议及上游服务端项目的相关条款。本软件仅适配国际 Java 版服务端架构，与中国版《我的世界》账号体系互不相通；如涉及中国版相关服务，请另行遵守网易用户协议。</li>`
  + `<li><b>正版合规与参数配置</b>：本项目强烈建议您使用正版授权账号并开启正版验证。本软件仅提供对服务端原生配置文件的标准参数管理接口，不对任何规避验证的行为提供支持或引导；是否调整离线模式等配置由您自行决定并独立承担全部法律与安全后果。</li>`
  + `<li><b>第三方服务与对外运营责任</b>：本软件不对其引导下载或接入的第三方服务端核心、运行环境及内网穿透工具的可用性、合法性与安全性作任何担保。当您通过公网映射或内网穿透向他人开放服务器时，您即作为该服务器的实际运营者，须独立遵守所在地法律法规（含网络安全、数据合规及未成年人保护相关规定），并对服务器内容与运营行为承担全部责任。</li>`
  + `<li><b>开源许可与责任限制</b>：本软件源代码遵循 <b>GNU AGPL-3.0</b> 协议按“现状（AS IS）”提供，不附带任何明示或默示担保；本协议不构成对 AGPL-3.0 所赋予源代码权利的额外限制。在法律允许的最大范围内，因使用或无法使用本软件引发的任何数据丢失、账号异常、设备故障或其他直接/间接损失，项目作者、全体社区贡献者及随迹（杭州）信息技术有限公司均不承担赔偿责任。</li>`
  + `</ol>`;

const OPTS = [
  { value: "auto", label: "自动（推荐）", tip: "下载服务端核心、模组与软件更新前测试国内镜像与官方源的速度，优先使用较快的线路，下载中速度持续过慢时自动切换；依赖库、版本列表与 Java 优先使用国内镜像。\n测速与下载一样直接连接各下载站，结果仅保存在本机内存中，MineDeck 不收集、不上传任何结果。" },
  { value: "mirror", label: "仅国内镜像", tip: "仅使用国内镜像（BMCLAPI、清华镜像、MCIM、MineDeck 官网下载站）；Paper、Purpur、Leaves、Mohist 无国内镜像，仍从官方下载" },
  { value: "official", label: "仅官方源", tip: "仅使用官方源（Mojang、Forge、Adoptium、Modrinth、GitHub 等），海外网络适用" },
];
const SRC_TIP = "下载服务端核心、Java、模组与插件以及 MineDeck 更新时使用的线路，此处的选择同时应用于全部下载。\n之后可在「设置 → 下载与网络」中分别调整。";
const PATH_TIP = "每台服务器独立占用一个子文件夹。如需存放至 D 盘等大容量分区，可在底部导航「设置 → 存储位置」中更改。";

const LOC_TIP = "MineDeck 会在程序所在的文件夹中建立 servers、backups、runtimes、cache 等文件夹，服务器存档、备份与 Java 都保存在其中，体积较大且需要长期保留。";
const LOC_TEXT = {
  desktop: {
    why: "桌面上的文件容易在整理时被移走或误删",
    tip: "桌面上会直接多出这几个文件夹，整理桌面时容易被一并移走或删除。",
  },
  downloads: {
    why: "「下载」文件夹常被定期清理",
    tip: "Windows 的存储感知和各类清理软件常会清空「下载」文件夹，服务器与备份可能被一并删除。",
  },
  documents: {
    why: "「文档」文件夹易与其他文件混放",
    tip: "「文档」文件夹常被同步或整体备份，体积较大的服务器文件会一并占用空间，也容易与其他文件混在一起。",
  },
  root: {
    why: "盘根目录下的文件易与其他文件混放",
    tip: "盘根目录下会直接多出这几个文件夹，容易与其他程序的文件混在一起。",
  },
  temp: {
    why: "正从压缩包中直接运行，关闭后文件可能被删除",
    tip: "从压缩包中直接双击打开时，程序运行在解压软件的临时文件夹中，关闭后该文件夹可能被删除，服务器与备份会一起丢失。",
  },
  onedrive: {
    why: "此文件夹由 OneDrive 同步，服务器文件会被持续上传",
    tip: "OneDrive 会持续上传服务器存档与备份，占用网络和云空间；服务器运行时文件不断变化，也容易产生同步冲突。",
  },
};

const DD_TEXT = {
  none: {
    t: "未找到 D 盘，默认放在 C 盘",
    tip: "这台电脑没有 D 盘，默认放在 C 盘的 MineDeck 文件夹，可点「更改位置…」选择其他位置。",
  },
  usb: {
    t: "D 盘不是本机硬盘，默认放在 C 盘",
    tip: "D 盘是 U 盘、移动硬盘或网络位置，拔出或断开后服务器将无法使用，因此默认放在 C 盘。",
  },
  low: {
    t: "D 盘空间不足，默认放在 C 盘",
    tip: "D 盘剩余空间少于 10 GB，因此默认放在 C 盘。",
  },
};

const MV_STEPS = [
  ["copy", "复制程序"],
  ["link", "在桌面创建快捷方式"],
  ["open", "从新位置重新打开"],
];
const MV_STEPS_TIP = "原位置的 MineDeck.exe 将在新位置打开后删除。\n第一次从新位置打开时，Windows 可能再次提示该文件来自网络，这是系统的正常保护，确认运行即可。";

function withSep(d) {
  if (!d) return "";
  return /[\\/]$/.test(d) ? d : d + "\\";
}

function splitPath(p) {
  const s = String(p || "");
  const m = /^(.*[\\/])([^\\/]+)[\\/]?$/.exec(s);
  return m ? [m[1], m[2]] : ["", s];
}

function pathSpan(p) {
  const [hd, tl] = splitPath(p);
  return `<span class="hd">${esc(hd)}</span><span class="tl">${esc(tl)}</span>`;
}

function mapUpdateSource(src) {
  if (src === "mirror") return "site";
  if (src === "official") return "github";
  return "auto";
}

function appendMineDeckDir(dir) {
  const clean = String(dir || "").replace(/[\\/]+$/, "");
  if (!clean) return "";
  if (/[\\/]minedeck$/i.test(clean)) return clean;
  const sep = clean.includes("/") && !clean.includes("\\") ? "/" : "\\";
  return clean + sep + "MineDeck";
}

/** 挂载首次引导 / 新版协议页（不经路由，完成时回调 onDone）。 */
export function mountWelcome({ el, info, onDone }) {
  const cfg = (info && info.config) || {};
  const isOld = !!cfg.onboarded;
  const isLocal = !info || info.local !== false;

  const state = {
    agree: false,
    src: OPTS.some(o => o.value === cfg.source) ? cfg.source : "auto",
    mode: "main", // "main" | "move"
    saving: false,
    moving: false,
    leaving: false,
    relocate: null, // GET /api/relocate/check 返回值
    targetDir: "",
    customPicked: false,
  };

  let vscroll = null;
  let segCtl = null;
  let agreeBar = null;
  let agreeSw = null;

  el.classList.add("is-hide");
  const page = h("main", { class: "wl-page" });

  const quitBtn = h("button", {
    type: "button",
    class: "wl-b wl-b-quit",
    "data-wl": "quit",
    "data-tip": "不同意本协议时直接退出 MineDeck，不保存任何设置；下次打开时将再次显示本协议",
    text: "不同意并退出",
  });
  const stayBtn = h("button", {
    type: "button",
    class: "wl-b wl-b-quit is-off",
    "data-wl": "stay",
    "data-tip": "MineDeck 保留在当前位置，服务器与备份将建在此文件夹中",
    text: "留在这里",
  });
  const nextBtn = h("button", {
    type: "button",
    class: "wl-b wl-b-next",
    "data-wl": "next",
    text: "同意并开始使用",
  });
  const nav = h("div", { class: "wl-nav" }, h("div", { class: "wl-in" }, quitBtn, stayBtn, nextBtn));
  el.replaceChildren(page, nav);

  function paintNav() {
    const inMove = state.mode === "move";
    quitBtn.classList.toggle("is-off", inMove);
    stayBtn.classList.toggle("is-off", !inMove || state.moving);
    const off = !inMove && !state.agree;
    nextBtn.setAttribute("aria-disabled", String(off));
    setTip(nextBtn, off ? "请先同意《用户服务协议与免责声明》及 Minecraft EULA" : "");
    if (!state.saving && !state.moving) {
      nextBtn.textContent = inMove ? "移动并重新打开" : "同意并开始使用";
    }
  }

  function renderMain() {
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    if (segCtl) { segCtl.destroy(); segCtl = null; }
    page.classList.remove("is-mv");

    const head = h("div", { class: "wl-head" },
      h("img", { class: "wl-logo", src: SHARED + "img/logo-16.png", alt: "", width: 48, height: 48, draggable: "false" }),
      h("div", { class: "wl-ht" },
        h("h1", { text: "欢迎使用 MineDeck" }),
        h("p", { text: "Minecraft 开服工具" }),
      ),
    );

    const txEl = h("div", { class: "wl-tx", tabindex: "0", "aria-label": "用户服务协议与免责声明", html: TERMS });
    const scrollWrap = h("div", { class: "wl-scroll-wrap" }, txEl);
    const termsCol = h("div", { class: "wl-col wl-terms" },
      h("h2", { class: "wl-h", text: "用户服务协议与免责声明" }),
      scrollWrap,
    );

    let fieldsCol = null;
    if (!isOld) {
      segCtl = createSeg({
        options: OPTS,
        value: state.src,
        size: "field",
        label: "下载源",
        onChange: v => { state.src = v; },
      });
      const srvDir = (info && info.serversRoot) || (cfg.serversDir) || (withSep(info && info.base) + "servers");
      fieldsCol = h("div", { class: "wl-col wl-fields" },
        h("div", { class: "wl-f" },
          h("div", { class: "wl-lb" }, h("span", { "data-tip": SRC_TIP, text: "下载源" })),
          segCtl.el,
        ),
        h("div", { class: "wl-f", "data-tip": PATH_TIP },
          h("div", { class: "wl-lb" }, h("span", { text: "服务器存放文件夹" })),
          h("div", { class: "wl-pb" },
            h("span", { html: icon("folder") }).firstElementChild,
            h("span", { class: "wl-pt", html: pathSpan(srvDir) }),
          ),
        ),
      );
      // config.json 读不出来、照默认设置运行时（所以才又出了这一页）：两格下面一行说一句，横跨两列（草图 welcome.js 的 CFGB）
      const cb = configBrokenText(info && info.configBroken, "k-mono");
      if (cb) {
        fieldsCol.append(h("div", { class: "wl-nt is-warn wl-cfg", "data-tip": cb.tip },
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", { html: `${cb.head}；${cb.sub}` }),
        ));
      }
    }

    agreeSw = createSwitch({
      ariaLabel: "我已阅读并同意上述《用户服务协议与免责声明》及 Minecraft EULA",
      checked: state.agree,
      onChange: on => {
        state.agree = on;
        if (on && agreeBar) agreeBar.classList.remove("is-bad");
        paintNav();
      },
    });
    const eulaLink = h("a", {
      href: "https://aka.ms/MinecraftEULA",
      target: "_blank",
      rel: "noopener noreferrer",
      "data-tip": "在浏览器里打开 aka.ms/MinecraftEULA",
      text: "Minecraft EULA",
    });
    agreeBar = h("div", { class: "wl-agree" },
      agreeSw.btn,
      h("span", { class: "wl-at" }, "我已阅读并同意上述《用户服务协议与免责声明》及 ", eulaLink),
      h("span", { class: "wl-msg", text: "请先同意上述协议" }),
    );

    const pnl = h("section", { class: "wl-pnl", "aria-label": "用户服务协议与免责声明" },
      termsCol,
      fieldsCol,
      agreeBar,
    );
    page.replaceChildren(head, pnl);
    vscroll = attachVScroll(txEl);
    paintNav();
  }

  function stepIconHtml(st) {
    if (st === "on") return icon("spinner", "k-spin");
    if (st === "ok") return icon("check");
    if (st === "warn") return icon("warn");
    return "";
  }

  function renderMove() {
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    if (segCtl) { segCtl.destroy(); segCtl = null; }
    page.classList.add("is-mv");

    const rel = state.relocate || {};
    const curDir = rel.currentDir || "";
    const target = state.targetDir || rel.destDir || "D:\\MineDeck";
    const locMeta = LOC_TEXT[rel.loc] || { why: "当前位置不适合存放服务器文件", tip: "" };
    const ddMeta = !state.customPicked && rel.dd ? DD_TEXT[rel.dd] : null;
    const freeGB = rel.dFreeBytes > 0 ? (rel.dFreeBytes / (1024 ** 3)) : 0;
    const ddTip = ddMeta
      ? (rel.dd === "low" && freeGB > 0 ? `D 盘剩余 ${freeGB.toFixed(1)} GB，少于 10 GB，因此默认放在 C 盘。` : ddMeta.tip)
      : "";

    const head = h("div", { class: "wl-head" }, h("h1", { class: "wl-q", text: "建议将 MineDeck 移至专门的文件夹" }));

    const dstPt = h("span", { class: "wl-pt", html: pathSpan(target) });
    const pickBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      "data-wl": "pick",
      "data-tip": "选择其他文件夹，将在其中新建 MineDeck 文件夹",
      text: "更改位置…",
    });
    const dstBox = h("div", {
      class: "wl-pb wl-dst",
      "data-tip": `MineDeck.exe 将复制到 ${target}（文件夹不存在时自动新建）`,
    }, h("span", { html: icon("folder") }).firstElementChild, dstPt, pickBtn);

    const ddNote = h("div", { class: "wl-nt", "data-tip": ddTip || undefined });
    if (ddMeta) {
      ddNote.append(h("span", { html: icon("info") }).firstElementChild, h("span", { text: ddMeta.t }));
    }

    pickBtn.addEventListener("click", async () => {
      if (state.moving || state.saving) return;
      try {
        const res = await api.post("/api/pickdir", { title: "选择 MineDeck 存放位置" });
        if (!res || !res.path) return;
        const nextDir = appendMineDeckDir(res.path);
        if (!nextDir) return;
        state.targetDir = nextDir;
        state.customPicked = true;
        dstPt.innerHTML = pathSpan(nextDir);
        setTip(dstBox, `MineDeck.exe 将复制到 ${nextDir}（文件夹不存在时自动新建）`);
        ddNote.replaceChildren();
        setTip(ddNote, "");
      } catch (e) {
        toastErr("无法选择文件夹", e);
      }
    });

    const mvc = h("div", { class: "wl-col wl-mvc" },
      h("div", { class: "wl-lb" }, h("span", { text: "当前位置" })),
      h("i"),
      h("div", { class: "wl-lb" }, h("span", { text: "移动到" })),
      h("div", { class: "wl-pb", "data-tip": withSep(curDir) + "MineDeck.exe" },
        h("span", { html: icon("folder") }).firstElementChild,
        h("span", { class: "wl-pt", html: pathSpan(curDir) }),
      ),
      h("span", { class: "wl-arr", html: icon("arrowRight") }),
      dstBox,
      h("div", { class: "wl-nt is-warn", "data-tip": LOC_TIP + (locMeta.tip ? "\n" + locMeta.tip : "") },
        h("span", { html: icon("warn") }).firstElementChild,
        h("span", { text: locMeta.why }),
      ),
      h("i"),
      ddNote,
    );

    const stepsRow = h("div", { class: "wl-steps", role: "list", "aria-label": "移动步骤", "aria-live": "polite" });
    MV_STEPS.forEach(([k, label], i) => {
      if (i > 0) stepsRow.append(h("span", { html: icon("chevronRight", "wl-sep") }).firstElementChild);
      stepsRow.append(h("span", { class: "wl-st", role: "listitem", "data-k": k },
        h("span", { class: "wl-sti", "data-s": "" }),
        h("span", { text: label }),
      ));
    });
    stepsRow.append(
      h("span", { class: "k-sp" }),
      h("span", { class: "wl-sinfo", "data-tip": MV_STEPS_TIP, html: icon("info") }),
    );

    const pnl = h("section", { class: "wl-pnl is-fit", "aria-label": "建议将 MineDeck 移至专门的文件夹" }, mvc, stepsRow);
    page.replaceChildren(head, pnl);
    paintNav();
  }

  function setStep(k, st, label = "", tip = "") {
    const row = page.querySelector(`.wl-st[data-k="${k}"]`);
    if (!row) return;
    row.dataset.s = st;
    const ic = row.querySelector(".wl-sti");
    if (ic) {
      ic.dataset.s = st;
      ic.innerHTML = stepIconHtml(st);
    }
    const lblEl = row.querySelector(":scope > span:not(.wl-sti)");
    if (lblEl) {
      const def = MV_STEPS.find(([key]) => key === k);
      lblEl.textContent = label || (def ? def[1] : lblEl.textContent);
    }
    setTip(row, tip);
  }

  function configPayload() {
    if (isOld) return { tosAccepted: true };
    return {
      onboarded: true,
      tosAccepted: true,
      source: state.src,
      modSource: state.src,
      updateSource: mapUpdateSource(state.src),
    };
  }

  async function finishSave(btn) {
    if (state.saving || state.leaving) return;
    state.saving = true;
    const prevW = btn.offsetWidth;
    if (prevW > 0) btn.style.width = prevW + "px";
    btn.classList.add("is-busy");
    btn.setAttribute("aria-busy", "true");
    btn.innerHTML = icon("spinner", "k-spin");
    try {
      await api.put("/api/config", configPayload());
    } catch (e) {
      // 照程序与草图：写配置失败弹报错提示，引导照样收起（下次打开再弹）
      toastErr("无法保存首次使用的设置", e);
    }
    state.leaving = true;
    el.classList.add("is-hide");
    if (!reduced()) {
      await play(page, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { dur: "--dur-page-out", ease: "--ease-in", fill: "forwards" });
    }
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    if (segCtl) { segCtl.destroy(); segCtl = null; }
    if (typeof onDone === "function") onDone();
  }

  async function startMove() {
    if (state.moving || state.saving) return;
    state.moving = true;
    const prevW = nextBtn.offsetWidth;
    if (prevW > 0) nextBtn.style.width = prevW + "px";
    nextBtn.classList.add("is-busy");
    nextBtn.setAttribute("aria-busy", "true");
    nextBtn.innerHTML = icon("spinner", "k-spin");
    const pickBtn = page.querySelector('[data-wl="pick"]');
    if (pickBtn) pickBtn.disabled = true;
    paintNav();

    setStep("copy", "on");
    try {
      const target = state.targetDir || (state.relocate && state.relocate.destDir) || "";
      const res = await api.post("/api/relocate", {
        destDir: target,
        source: state.src,
        modSource: state.src,
        updateSource: mapUpdateSource(state.src),
      });
      setStep("copy", "ok");
      if (res && res.shortcutCreated === false) {
        setStep("link", "warn", "没能在桌面创建快捷方式", "没能在桌面创建快捷方式");
      } else {
        setStep("link", "ok");
      }
      setStep("open", "on");
      const finalDir = (res && res.destDir) || target;
      showPageState("updating", {
        title: "正在从新位置重新打开…",
        subtitle: withSep(finalDir) + "MineDeck.exe",
        spin: true,
        block: false,
      });
    } catch (e) {
      state.moving = false;
      nextBtn.style.width = "";
      nextBtn.classList.remove("is-busy");
      nextBtn.removeAttribute("aria-busy");
      if (pickBtn) pickBtn.disabled = false;
      setStep("copy", "");
      setStep("link", "");
      setStep("open", "");
      paintNav();
      toastErr("无法移动 MineDeck", e);
    }
  }

  function blockNotAgreed() {
    if (!agreeBar) return;
    agreeBar.classList.add("is-bad");
    shake(agreeBar);
    if (agreeSw && agreeSw.btn) agreeSw.btn.focus({ preventScroll: true });
  }

  nextBtn.addEventListener("click", async () => {
    if (state.saving || state.moving || state.leaving) return;
    if (state.mode === "move") {
      startMove();
      return;
    }
    if (!state.agree) {
      blockNotAgreed();
      return;
    }
    if (!isOld && isLocal) {
      try {
        const check = await api.get("/api/relocate/check");
        if (check && check.shouldSuggest) {
          state.relocate = check;
          state.targetDir = check.destDir || "D:\\MineDeck";
          state.mode = "move";
          if (!reduced()) {
            await play(page, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(-16px)" }], { dur: "--dur-page-out", ease: "--ease-in" });
          }
          renderMove();
          if (!reduced()) {
            play(page, [{ opacity: 0, transform: "translateX(16px)" }, { opacity: 1, transform: "none" }], { dur: "--dur-page-in", ease: "--ease-out" });
          }
          return;
        }
      } catch {
        // 检测接口不可用时照原流程保存进入首页
      }
    }
    finishSave(nextBtn);
  });

  stayBtn.addEventListener("click", () => {
    if (state.mode !== "move" || state.moving || state.saving || state.leaving) return;
    finishSave(stayBtn);
  });

  quitBtn.addEventListener("click", async () => {
    if (state.saving || state.moving || state.leaving) return;
    state.leaving = true;
    try {
      await api.post("/api/shutdown", {});
    } catch (e) {
      // 后端已开始退出导致连接断开属正常；其余报错（403/500 等）照实提示并恢复可点
      const disconnected = !!(e && (e.offline || e instanceof TypeError || e.name === "TypeError"));
      if (!disconnected) {
        state.leaving = false;
        toastErr("无法退出 MineDeck", e);
        return;
      }
    }
    showPageState("quitting", {
      title: "MineDeck 已退出",
      subtitle: "未同意协议，未保存任何设置。下次打开时将再次显示本协议。",
      block: false,
    });
  });

  renderMain();
  requestAnimationFrame(() => requestAnimationFrame(() => el.classList.remove("is-hide")));
}
