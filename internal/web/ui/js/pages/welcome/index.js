// 第一次打开：首次引导与新版用户服务协议（B5-18 至 B5-23，草图 welcome.js）。
// 新用户一页放完（协议 + 下载源与存放文件夹 + 同意条）；老用户（tosVersion < 2）只补协议；
// 同意前零写入，本机新用户位置不合适时先弹出搬家建议卡再决定留在这里或搬过去。
// 12-06（作者要的，草图 welcome.html 开头 12-06 那段）：同意存好以后（不用搬的、点了「留在这里」的），再出一页「建议将 MineDeck 加入
// Windows 安全中心排除项」（下面叫排除项那一页）；点了「移动并重新打开」的，新位置上的程序打开以后直接出这一页（main.js 传 df）。
// 出不出照 parts/defender.js 的 needsAsk（窗口版能加排除项、配置里 defenderAsk 是 pending、还没加过），离开这一页时记成走过（done）。

import { api } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { esc, h, language, languagePicker, tr, trNodes } from "../../core/dom.js";
import { SHARED, env } from "../../core/env.js";
import { cancelTween, easeFn, ms, play, reduced, tweenPx } from "../../core/motion.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { showPageState } from "../../kit/states.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { configBrokenLine } from "../../parts/config-broken.js";
import * as defender from "../../parts/defender.js";

export const styles = ["pages/welcome.css"];

// 设置文件损坏的悬停说明与首页共用，它的文字在首页词包里。
export const packs = ["welcome", "home"];

// 仅由页面创建段落、列表和强调节点。词包不能提供 HTML。
function terms() {
  const first = [
    h("p", null, trNodes("welcome.terms.consent", "在下载、安装或使用 MineDeck（以下简称“本软件”）前，请仔细阅读本协议。{emphasis}", {
      emphasis: h("b", { class: "wl-em" }, tr("welcome.terms.consent.emphasis", "您点击同意或实际使用本软件，即视为您已充分理解并同意接受本协议的全部约束。")),
    })),
    h("p", null, trNodes("welcome.terms.scope", "本软件为开源、免费的 Minecraft Java 版服务端部署与管理辅助工具，仅从 Mojang、PaperMC 等公开上游渠道获取服务端程序并在本地配置运行环境。{emphasis}", {
      emphasis: h("b", null, tr("welcome.terms.scope.emphasis", "本软件不包含、不托管亦不分发任何游戏客户端，不修改游戏程序本体，亦不提供任何绕过或破解正版验证的功能。")),
    })),
  ];
  const items = [
    h("li", null, trNodes("welcome.terms.disclaimer", "{title}：本软件为独立开源项目，由个人作者发起并由开源社区贡献者共同参与开发与维护；随迹（杭州）信息技术有限公司仅为其提供官网托管、合规备案及相关基础设施支持，不改变本软件的社区开源属性。本项目及上述各方与 Mojang Studios、Microsoft 及网易公司（中国大陆地区《我的世界》运营方）均无任何隶属、合作、赞助或授权关系。{notice} “Minecraft”及相关商标归其各自权利人所有。", {
      title: h("b", null, tr("welcome.terms.disclaimer.title", "非官方声明与主体说明")),
      notice: h("i", { lang: "en", text: "NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT." }),
    })),
    h("li", null, trNodes("welcome.terms.upstream", "{title}：使用本软件搭建与运行服务端，您须严格遵守 {eula}、Microsoft 服务协议及上游服务端项目的相关条款。本软件仅适配国际 Java 版服务端架构，与中国版《我的世界》账号体系互不相通；如涉及中国版相关服务，请另行遵守网易用户协议。", {
      title: h("b", null, tr("welcome.terms.upstream.title", "第三方协议遵守")),
      eula: h("b", null, tr("welcome.terms.upstream.eula", "Minecraft 最终用户许可协议（EULA）")),
    })),
    h("li", null, trNodes("welcome.terms.authentication", "{title}：本项目强烈建议您使用正版授权账号并开启正版验证。本软件仅提供对服务端原生配置文件的标准参数管理接口，不对任何规避验证的行为提供支持或引导；是否调整离线模式等配置由您自行决定并独立承担全部法律与安全后果。", {
      title: h("b", null, tr("welcome.terms.authentication.title", "正版合规与参数配置")),
    })),
    h("li", null, trNodes("welcome.terms.network", "{title}：本软件不对其引导下载或接入的第三方服务端核心、运行环境及内网穿透工具的可用性、合法性与安全性作任何担保。当您通过公网映射或内网穿透向他人开放服务器时，您即作为该服务器的实际运营者，须独立遵守所在地法律法规（含网络安全、数据合规及未成年人保护相关规定），并对服务器内容与运营行为承担全部责任。", {
      title: h("b", null, tr("welcome.terms.network.title", "第三方服务与对外运营责任")),
    })),
    h("li", null, trNodes("welcome.terms.license", "{title}：本软件源代码遵循 {license} 协议按“现状（AS IS）”提供，不附带任何明示或默示担保；本协议不构成对 AGPL-3.0 所赋予源代码权利的额外限制。在法律允许的最大范围内，因使用或无法使用本软件引发的任何数据丢失、账号异常、设备故障或其他直接/间接损失，项目作者、全体社区贡献者及随迹（杭州）信息技术有限公司均不承担赔偿责任。", {
      title: h("b", null, tr("welcome.terms.license.title", "开源许可与责任限制")),
      license: h("b", { text: "GNU AGPL-3.0" }),
    })),
  ];
  return [...first, h("ol", null, items)];
}

function welcomeCopy() {
  const OPTS = [
    { value: "auto", label: tr("welcome.source.auto", "自动（推荐）"), tip: tr("welcome.source.autoTip", "下载服务端核心、模组与软件更新前测试国内镜像与官方源的速度，优先使用较快的线路，下载中速度持续过慢时自动切换；依赖库、版本列表与 Java 优先使用国内镜像。\n测速与下载一样直接连接各下载站，结果仅保存在本机内存中，MineDeck 不收集、不上传任何结果。") },
    { value: "mirror", label: tr("welcome.source.mirror", "仅国内镜像"), tip: tr("welcome.source.mirrorTip", "仅使用国内镜像（BMCLAPI、国内高校镜像站、MCIM、MineDeck 官网下载站）；Paper、Purpur、Leaves、Mohist 无国内镜像，仍从官方下载") },
    { value: "official", label: tr("welcome.source.official", "仅官方源"), tip: tr("welcome.source.officialTip", "仅使用官方源（Mojang、Forge、Adoptium、Modrinth、GitHub 等），海外网络适用") },
  ];
  const SRC_TIP = tr("welcome.source.description", "下载服务端核心、Java、模组与插件以及 MineDeck 更新时使用的线路，此处的选择同时应用于全部下载。\n之后可在「设置 → 下载与网络」中分别调整。");
  const PATH_TIP = tr("welcome.source.perServer", "每台服务器独立占用一个子文件夹。如需存放至 D 盘等大容量分区，可在底部导航「设置 → 存储位置」中更改。");
  // Linux 无界面版：服务单元只许写数据目录（ReadWritePaths），存储位置页也不给选文件夹（作者 12-16 定），不说能去那里改
  const PATH_TIP_LINUX = tr("welcome.source.storageTip", "每台服务器独立占用一个子文件夹。Linux 版的服务器放在数据目录里（MineDeck 服务只能写入数据目录），存放位置不能在界面上更改。");

  const LOC_TIP = tr("welcome.source.defaultPath", "MineDeck 会在程序所在的文件夹中建立 servers、backups、runtimes、cache 等文件夹，服务器存档、备份与 Java 都保存在其中，体积较大且需要长期保留。");
  const LOC_TEXT = {
    desktop: {
      why: tr("welcome.location.desktop", "桌面上的文件容易在整理时被移走或误删"),
      tip: tr("welcome.location.desktopHelp", "桌面上会直接多出这几个文件夹，整理桌面时容易被一并移走或删除。"),
    },
    downloads: {
      why: tr("welcome.location.downloads", "「下载」文件夹常被定期清理"),
      tip: tr("welcome.location.downloadsHelp", "Windows 的存储感知和各类清理软件常会清空「下载」文件夹，服务器与备份可能被一并删除。"),
    },
    documents: {
      why: tr("welcome.location.documents", "「文档」文件夹易与其他文件混放"),
      tip: tr("welcome.location.documentsHelp", "「文档」文件夹常被同步或整体备份，体积较大的服务器文件会一并占用空间，也容易与其他文件混在一起。"),
    },
    root: {
      why: tr("welcome.location.root", "盘根目录下的文件易与其他文件混放"),
      tip: tr("welcome.location.rootHelp", "盘根目录下会直接多出这几个文件夹，容易与其他程序的文件混在一起。"),
    },
    temp: {
      why: tr("welcome.location.archive", "正从压缩包中直接运行，关闭后文件可能被删除"),
      tip: tr("welcome.location.archiveHelp", "从压缩包中直接双击打开时，程序运行在解压软件的临时文件夹中，关闭后该文件夹可能被删除，服务器与备份会一起丢失。"),
    },
    onedrive: {
      why: tr("welcome.location.oneDrive", "此文件夹由 OneDrive 同步，服务器文件会被持续上传"),
      tip: tr("welcome.location.oneDriveHelp", "OneDrive 会持续上传服务器存档与备份，占用网络和云空间；服务器运行时文件不断变化，也容易产生同步冲突。"),
    },
  };

  const DD_TEXT = {
    none: {
      t: tr("welcome.location.missingDisk", "未找到 D 盘，默认放在 C 盘"),
      tip: tr("welcome.location.missingDiskHelp", "这台电脑没有 D 盘，默认放在 C 盘的 MineDeck 文件夹，可点「更改位置…」选择其他位置。"),
    },
    usb: {
      t: tr("welcome.location.removable", "D 盘不是本机硬盘，默认放在 C 盘"),
      tip: tr("welcome.location.removableHelp", "D 盘是 U 盘、移动硬盘或网络位置，拔出或断开后服务器将无法使用，因此默认放在 C 盘。"),
    },
    low: {
      t: tr("welcome.location.diskLow", "D 盘空间不足，默认放在 C 盘"),
      tip: tr("welcome.location.diskLowHelp", "D 盘剩余空间少于 10 GB，因此默认放在 C 盘。"),
    },
  };

  const MV_STEPS = [
    ["copy", tr("welcome.location.copy", "复制程序")],
    ["link", tr("welcome.location.shortcut", "在桌面创建快捷方式")],
    ["open", tr("welcome.location.reopen", "从新位置重新打开")],
  ];
  const MV_STEPS_TIP = tr("welcome.location.original", "旧程序退出后，将先删除原位置的 MineDeck.exe，再从新位置打开。\n第一次从新位置打开时，Windows 可能再次提示该文件来自网络，这是系统的正常保护，确认运行即可。");

  // 排除项那一页的字（12-06，逐字照草图 welcome.js 的 DF；没加成的几种照设置那一行，见 parts/defender.js 的 resultView）
  const DF = {
    head: tr("welcome.defender.recommend", "建议将 MineDeck 加入 Windows 安全中心排除项"),
    exe: tr("welcome.defender.addFolder", "将 MineDeck.exe 加入排除项"),
    exeTip: tr("welcome.defender.scope", "仅排除 MineDeck.exe 这一个文件；MineDeck 下载的服务端核心、模组与整合包仍照常扫描。"),
    frp: tr("welcome.defender.platforms", "使用 OpenFrp 或樱花穿透开设隧道"),
    frpTip: tr("welcome.defender.tunnel", "frp 等内网穿透程序常被误报为风险软件，frpc 在下载、解压或运行时可能被 Windows 安全中心隔离。OpenFrp、樱花穿透与自建 frps 均通过 frpc 连接。\n开启后将新建右侧两个空的 frpc 文件夹，并将其加入排除项（含其中的子文件夹与文件）。"),
    frpPaths: (a, b) => tr("welcome.defender.binary", "{a}（frpc 程序）\n{b}（frpc 下载缓存）", { a, b }),
    // 状态那条最右的说明图标：设置那一行名字悬停里的句子（「以下三处」改成「选中的位置」，这里加几处不一定），加一句以后去哪里改
    tip: tr("welcome.defender.security", "加入后，Windows 安全中心将不再扫描选中的位置，服务器、核心、模组与整合包仍照常扫描。此操作需要管理员权限，会弹出 Windows PowerShell 确认窗口。如果安装了其他杀毒软件，需在该软件中单独设置。\n之后可在「设置 → 存储位置」中加入或撤销。"),
    go: tr("welcome.defender.add", "加入排除项"),
    goTip: tr("welcome.defender.elevate", "以管理员身份加入（将弹出系统确认窗口）"),
    start: tr("welcome.defender.start", "开始使用"),
    skip: tr("welcome.defender.skip", "跳过"),
    skipTip: tr("welcome.defender.skipTip", "不加入排除项，直接进入首页"),
    idle: tr("welcome.defender.notAdded", "未加入"),
    wait: tr("welcome.defender.waiting", "等待系统确认…"),
    ok: at => (at ? tr("welcome.defender.addedCount", "已加入 · {at}", { at }) : tr("welcome.defender.added", "已加入")),
  };
  return { OPTS, SRC_TIP, PATH_TIP, PATH_TIP_LINUX, LOC_TIP, LOC_TEXT, DD_TEXT, MV_STEPS, MV_STEPS_TIP, DF };
}

// frpc 的文件夹在页面上只写最后两级（runtimes\frpc、cache\frpc，相对程序数据文件夹），完整路径在悬停
const tail2 = p => String(p || "").split(/[\\/]+/).filter(Boolean).slice(-2).join("\\");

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

/**
 * 挂载首次引导 / 新版协议页（不经路由，完成时回调 onDone）。
 * df 为 true 时直接停在排除项那一页（启动时 parts/defender.js 的 needsAsk 说要出：搬完从新位置重新打开以后、上次在这一页上关了窗口）。
 */
export function mountWelcome({ el, info, onDone, df = false, labelShell, choices }) {
  const { OPTS, SRC_TIP, PATH_TIP, PATH_TIP_LINUX, LOC_TIP, LOC_TEXT, DD_TEXT, MV_STEPS, MV_STEPS_TIP, DF } = welcomeCopy();
  const cfg = (info && info.config) || {};
  const isOld = !!cfg.onboarded;
  const isLocal = !info || info.local !== false;

  const state = {
    agree: choices?.agree ?? false,
    src: choices?.src ?? (OPTS.some(o => o.value === cfg.source) ? cfg.source : "auto"),
    mode: "main", // "main" | "move" | "df"
    saving: false,
    moving: false,
    leaving: false,
    relocate: null, // GET /api/relocate/check 返回值
    targetDir: "",
    customPicked: false,
    // 排除项那一页：两条开关（默认 MineDeck.exe 开、OpenFrp 和樱花关，作者 12-06 照草图定）、宿主给的要加的几处（frpc 的两个文件夹在前，程序本身最后）
    dfExe: true,
    dfFrp: false,
    dfTargets: [],
  };

  let vscroll = null;
  let segCtl = null;
  let agreeBar = null;
  let agreeSw = null;
  let dfPnl = null; // 排除项那一页的面板、两条开关、状态那一句（画出来以后才有）
  let dfRows = [];
  let dfLine = null;
  let dfShown = null;
  let dfUnsub = null;

  el.classList.add("is-hide");
  const page = h("main", { class: "wl-page" });

  // 嵌入模式（远端界面装在本机窗口的框里，契约 12-19 第 2 条）：「不同意并退出」改叫「不同意，切回本机」，
  // 点了只向外壳发 minedeck:leave 切回本机，不调 /api/shutdown、不保存任何设置；非嵌入模式一字不改
  const quitBtn = h("button", {
    type: "button",
    class: "wl-b wl-b-quit",
    "data-wl": "quit",
    "data-tip": env.isEmbed
      ? tr("welcome.rejectCloud", "不同意本协议时切回本机，不保存任何设置；下次切换至该服务器时将再次显示本协议")
      : tr("welcome.rejectDesktop", "不同意本协议时直接退出 MineDeck，不保存任何设置；下次打开时将再次显示本协议"),
    text: env.isEmbed ? tr("welcome.backLocal", "不同意，切回本机") : tr("welcome.reject", "不同意并退出"),
  });
  const stayBtn = h("button", {
    type: "button",
    class: "wl-b wl-b-quit is-off",
    "data-wl": "stay",
    "data-tip": tr("welcome.title", "MineDeck 保留在当前位置，服务器与备份将建在此文件夹中"),
    text: tr("welcome.stay", "留在这里"),
  });
  // 排除项那一页的「跳过」：同「留在这里」的位置和样子（不加，进首页）
  const skipBtn = h("button", {
    type: "button",
    class: "wl-b wl-b-quit is-off",
    "data-wl": "skip",
    "data-tip": DF.skipTip,
    text: DF.skip,
  });
  const nextBtn = h("button", {
    type: "button",
    class: "wl-b wl-b-next",
    "data-wl": "next",
  });
  const nav = h("div", { class: "wl-nav" }, h("div", { class: "wl-in" }, quitBtn, stayBtn, skipBtn, nextBtn));
  el.replaceChildren(page, nav);

  // ---- 主键换字：宽度按整像素平滑变，旧字淡掉、新字淡进来（同草图 navLabel、向导「下一步」变「创建服务器」）。
  // 转圈（正在进行中的那颗）时 navKey 是 "busy"，转完从转圈时的宽度变到新字的宽度 ----
  let navKey = "";
  let navTok = 0;
  function navLabel(key, text) {
    if (navKey === key) return;
    const first = !navKey;
    const tok = ++navTok;
    navKey = key;
    const swap = () => {
      if (tok !== navTok) return;
      const w0 = Math.round(nextBtn.offsetWidth);
      nextBtn.style.width = "";
      nextBtn.classList.remove("is-busy");
      nextBtn.removeAttribute("aria-busy");
      nextBtn.replaceChildren(h("span", { class: "wl-lbl", text }));
      if (first || reduced()) return;
      const w1 = Math.round(nextBtn.offsetWidth);
      play(nextBtn.firstElementChild, [{ opacity: 0 }, { opacity: 1 }], { dur: "--dur-in", delay: 60, ease: "--ease-out", fill: "backwards" });
      if (w0 === w1 || w0 <= 0) return;
      nextBtn.style.width = w0 + "px";
      tweenPx("wl-next", ms("--dur-slide"), easeFn("--ease-slide"), e => {
        nextBtn.style.width = Math.round(w0 + (w1 - w0) * e) + "px";
      }, () => {
        if (tok === navTok) nextBtn.style.width = "";
      });
    };
    const old = nextBtn.querySelector(".wl-lbl");
    if (first || !old || reduced()) {
      cancelTween("wl-next");
      swap();
      return;
    }
    play(old, [{ opacity: 1 }, { opacity: 0 }], { dur: "--dur-out", ease: "--ease-in", fill: "forwards" }).then(swap);
  }
  // 键里转圈（正在进行中的那颗，点了没反应）：宽度钉住，字换成转圈
  function busyBtn(btn) {
    if (btn === nextBtn) {
      if (navKey === "busy") return;
      navKey = "busy";
      navTok++;
      cancelTween("wl-next");
    }
    const prevW = btn.offsetWidth;
    if (prevW > 0) btn.style.width = prevW + "px";
    btn.classList.add("is-busy");
    btn.setAttribute("aria-busy", "true");
    btn.innerHTML = icon("spinner", "k-spin");
  }

  // 沉下去的键只是透明加下移（welcome.css 的 .is-off），还得从 Tab 顺序和读屏里拿掉：不然看不见也聚焦得到、按得到
  function sink(btn, off) {
    btn.classList.toggle("is-off", off);
    btn.inert = off;
  }
  sink(stayBtn, true);
  sink(skipBtn, true);

  function paintNav() {
    const inMove = state.mode === "move";
    const inDf = state.mode === "df";
    sink(quitBtn, state.mode !== "main");
    sink(stayBtn, !inMove || state.moving);
    // 「跳过」：等系统确认时、加好以后、两条都关时（主键已经是「开始使用」，两颗做的是同一件事）沉下去
    sink(skipBtn, !inDf || state.leaving || dfLocked() || dfNone());
    const off = state.mode === "main" && !state.agree;
    nextBtn.setAttribute("aria-disabled", String(off));
    setTip(nextBtn, off ? tr("welcome.needAgreement", "请先同意《用户服务协议与免责声明》及 Minecraft EULA")
      : inDf && !dfLocked() && !dfNone() ? DF.goTip : "");
    if (inDf && defender.pending()) busyBtn(nextBtn);
    else if (inDf) navLabel(dfOk() || dfNone() ? "dfgo" : "df", dfOk() || dfNone() ? DF.start : DF.go);
    else if (!state.saving && !state.moving) navLabel(inMove ? "move" : "agree", inMove ? tr("welcome.move", "移动并重新打开") : tr("welcome.accept", "同意并开始使用"));
  }

  // 整页换一张（同向导换步）：往走的方向挪 16 像素淡掉，新的从另一边挪进来
  async function swapPage(render) {
    if (!reduced()) {
      await play(page, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateX(-16px)" }], { dur: "--dur-page-out", ease: "--ease-in" });
    }
    render();
    if (!reduced()) {
      play(page, [{ opacity: 0, transform: "translateX(16px)" }, { opacity: 1, transform: "none" }], { dur: "--dur-page-in", ease: "--ease-out" });
    }
  }

  function renderMain() {
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    if (segCtl) { segCtl.destroy(); segCtl = null; }
    page.classList.remove("is-mv");

    const head = h("div", { class: "wl-head" },
      h("img", { class: "wl-logo", src: SHARED + "img/logo-16.png", alt: "", width: 48, height: 48, draggable: "false" }),
      h("div", { class: "wl-ht" },
        h("h1", { text: tr("welcome.heading", "欢迎使用 MineDeck") }),
        h("p", { text: tr("welcome.description", "Minecraft 开服工具") }),
      ),
    );

    const txEl = h("div", { class: "wl-tx", tabindex: "0", "aria-label": tr("welcome.agreement", "用户服务协议与免责声明") }, terms());
    const scrollWrap = h("div", { class: "wl-scroll-wrap" }, txEl);
    const termsCol = h("div", { class: "wl-col wl-terms" },
      h("h2", { class: "wl-h", text: tr("welcome.agreementTip", "用户服务协议与免责声明") }),
      scrollWrap,
    );

    let fieldsCol = null;
    if (!isOld) {
      segCtl = createSeg({
        options: OPTS,
        value: state.src,
        size: "field",
        label: tr("welcome.source", "下载源"),
        onChange: v => { state.src = v; },
      });
      const srvDir = (info && info.serversRoot) || (cfg.serversDir) || (withSep(info && info.base) + "servers");
      fieldsCol = h("div", { class: "wl-col wl-fields" },
        h("div", { class: "wl-f" },
          h("div", { class: "wl-lb" }, h("span", { "data-tip": SRC_TIP, text: tr("welcome.sourceAria", "下载源") })),
          segCtl.el,
        ),
        h("div", { class: "wl-f", "data-tip": info && info.platform === "linux" ? PATH_TIP_LINUX : PATH_TIP },
          h("div", { class: "wl-lb" }, h("span", { text: tr("welcome.storage", "服务器存放文件夹") })),
          h("div", { class: "wl-pb" },
            h("span", { html: icon("folder") }).firstElementChild,
            h("span", { class: "wl-pt", html: pathSpan(srvDir) }),
          ),
        ),
      );
      // config.json 读不出来、照默认设置运行时（所以才又出了这一页）：两格下面一行说一句，横跨两列（草图 welcome.js 的 CFGB）
      const cb = configBrokenLine(info && info.configBroken, "k-mono");
      if (cb) {
        fieldsCol.append(h("div", { class: "wl-nt is-warn wl-cfg", "data-tip": cb.tip },
          h("span", { html: icon("warn") }).firstElementChild,
          h("span", null, cb.nodes),
        ));
      }
    }

    agreeSw = createSwitch({
      ariaLabel: tr("welcome.read", "我已阅读并同意上述《用户服务协议与免责声明》及 Minecraft EULA"),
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
      "data-tip": tr("welcome.openBrowser", "在浏览器里打开 aka.ms/MinecraftEULA"),
      text: tr("welcome.eulaLink", "Minecraft EULA"),
    });
    agreeBar = h("div", { class: "wl-agree" },
      agreeSw.btn,
      h("span", { class: "wl-at" }, trNodes("welcome.readAria", "我已阅读并同意上述《用户服务协议与免责声明》及 {eula}", { eula: eulaLink })),
      h("span", { class: "wl-msg", text: tr("welcome.requirement", "请先同意上述协议") }),
    );

    const pnl = h("section", { class: "wl-pnl", "aria-label": tr("welcome.termsLink", "用户服务协议与免责声明") },
      termsCol,
      fieldsCol,
      agreeBar,
    );
    page.replaceChildren(head, pnl);
    if (languagePicker) page.prepend(languagePicker({
      busy: () => state.mode !== "main" || state.saving || state.moving || state.leaving,
      container: el,
      packs,
      refresh() {
        vscroll?.destroy();
        segCtl?.destroy();
        labelShell?.();
        mountWelcome({ el, info, onDone, labelShell, choices: { agree: state.agree, src: state.src } });
        requestAnimationFrame(() => el.querySelector(".lang-open")?.focus({ preventScroll: true }));
      },
    }));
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
    const locMeta = LOC_TEXT[rel.loc] || { why: tr("welcome.relocate.unsuitable", "当前位置不适合存放服务器文件"), tip: "" };
    const ddMeta = !state.customPicked && rel.dd ? DD_TEXT[rel.dd] : null;
    const freeGB = rel.dFreeBytes > 0 ? (rel.dFreeBytes / (1024 ** 3)) : 0;
    const ddTip = ddMeta
      ? (rel.dd === "low" && freeGB > 0 ? tr("welcome.relocate.freeSpace", "D 盘剩余 {freeGB} GB，少于 10 GB，因此默认放在 C 盘。", { freeGB: language?.formatNumber(freeGB, 1) ?? freeGB.toFixed(1) }) : ddMeta.tip)
      : "";

    const head = h("div", { class: "wl-head" }, h("h1", { class: "wl-q", text: tr("welcome.relocate.suggest", "建议将 MineDeck 移至专门的文件夹") }));

    const dstPt = h("span", { class: "wl-pt", html: pathSpan(target) });
    const pickBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm",
      "data-wl": "pick",
      "data-tip": tr("welcome.relocate.otherFolder", "选择其他文件夹，将在其中新建 MineDeck 文件夹"),
      text: tr("welcome.relocate.change", "更改位置…"),
    });
    const dstBox = h("div", {
      class: "wl-pb wl-dst",
      "data-tip": tr("welcome.relocate.target", "MineDeck.exe 将复制到 {target}（文件夹不存在时自动新建）", { target }),
    }, h("span", { html: icon("folder") }).firstElementChild, dstPt, pickBtn);

    const ddNote = h("div", { class: "wl-nt", "data-tip": ddTip || undefined });
    if (ddMeta) {
      ddNote.append(h("span", { html: icon("info") }).firstElementChild, h("span", { text: ddMeta.t }));
    }

    pickBtn.addEventListener("click", async () => {
      if (state.moving || state.saving) return;
      try {
        const res = await api.post("/api/pickdir", { title: tr("welcome.relocate.pick", "选择 MineDeck 存放位置") });
        if (!res || !res.path) return;
        const nextDir = appendMineDeckDir(res.path);
        if (!nextDir) return;
        state.targetDir = nextDir;
        state.customPicked = true;
        dstPt.innerHTML = pathSpan(nextDir);
        setTip(dstBox, tr("welcome.relocate.newTarget", "MineDeck.exe 将复制到 {nextDir}（文件夹不存在时自动新建）", { nextDir }));
        ddNote.replaceChildren();
        setTip(ddNote, "");
      } catch (e) {
        toastErr(tr("welcome.relocate.unavailable", "无法选择文件夹"), e);
      }
    });

    const mvc = h("div", { class: "wl-col wl-mvc" },
      h("div", { class: "wl-lb" }, h("span", { text: tr("welcome.relocate.current", "当前位置") })),
      h("i"),
      h("div", { class: "wl-lb" }, h("span", { text: tr("welcome.relocate.destination", "移动到") })),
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

    const stepsRow = h("div", { class: "wl-steps", role: "list", "aria-label": tr("welcome.relocate.steps", "移动步骤"), "aria-live": "polite" });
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

    const pnl = h("section", { class: "wl-pnl is-fit", "aria-label": tr("welcome.relocate.recommendation", "建议将 MineDeck 移至专门的文件夹") }, mvc, stepsRow);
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
      // 12-06：排除项那一页记成「还没走」，和同意写在同一次（老用户补同意新协议时不写：配置里没有这一项的当走过，不出那一页）
      defenderAsk: "pending",
    };
  }

  // 收起引导、进首页：底下的键沉下去，页面往上 5 像素淡掉（同草图 leavePage）
  async function leave() {
    state.leaving = true;
    el.classList.add("is-hide");
    if (!reduced()) {
      await play(page, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-5px)" }], { dur: "--dur-page-out", ease: "--ease-in", fill: "forwards" });
    }
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    if (segCtl) { segCtl.destroy(); segCtl = null; }
    if (dfUnsub) { dfUnsub(); dfUnsub = null; }
    if (typeof onDone === "function") onDone();
  }

  async function finishSave(btn) {
    if (state.saving || state.leaving) return;
    state.saving = true;
    busyBtn(btn);
    let saved = false;
    try {
      await api.put("/api/config", configPayload());
      saved = true;
    } catch (e) {
      // 照程序与草图：写配置失败弹报错提示，引导照样收起（下次打开再弹）；排除项那一页这时不出，下次从引导页重新走时再出
      toastErr(tr("welcome.result.saveFailed", "无法保存首次使用的设置"), e);
    }
    // 12-06：存好以后，要出排除项那一页的接着出（同启动时的判断），不出的照原来进首页
    if (saved && await loadDf()) {
      state.saving = false;
      if (btn === stayBtn) { // 「留在这里」那颗换回字，跟着沉下去；主键从转圈时的宽度变到新字（paintNav 里的 navLabel）
        stayBtn.style.width = "";
        stayBtn.classList.remove("is-busy");
        stayBtn.removeAttribute("aria-busy");
        stayBtn.textContent = tr("welcome.result.stay", "留在这里");
      }
      state.mode = "df";
      paintNav();
      await swapPage(renderDf);
      return;
    }
    leave();
  }

  async function startMove() {
    if (state.moving || state.saving) return;
    state.moving = true;
    busyBtn(nextBtn);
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
        setStep("link", "warn", tr("welcome.result.shortcutFailed", "没能在桌面创建快捷方式"), tr("welcome.result.shortcutHelp", "没能在桌面创建快捷方式"));
      } else {
        setStep("link", "ok");
      }
      setStep("open", "on");
      const finalDir = (res && res.destDir) || target;
      showPageState("updating", {
        title: tr("welcome.result.reopening", "正在从新位置重新打开…"),
        subtitle: tr("welcome.executable", "{finalDir}MineDeck.exe", { finalDir: withSep(finalDir) }),
        spin: true,
        block: false,
      });
    } catch (e) {
      state.moving = false;
      if (pickBtn) pickBtn.disabled = false;
      setStep("copy", "");
      setStep("link", "");
      setStep("open", "");
      paintNav(); // 主键从转圈换回「移动并重新打开」（navLabel 把转圈时钉住的宽度、忙着的样子一起放回去）
      toastErr(tr("welcome.result.moveFailed", "无法移动 MineDeck"), e);
    }
  }

  // ---- 排除项那一页（12-06，草图 welcome.js 的 dfHTML / paintDf / runDf / leaveDf） ----

  // 要不要出、出的话先取回要加的几处：同启动时的判断（parts/defender.js 的 needsAsk，用刚存好的配置）；宿主给不出要加的位置时不出
  // （配置里照旧是 pending，下次打开再问）
  async function loadDf() {
    if (!defender.available) return false;
    const fresh = await appInfo.refresh().catch(() => null);
    if (!defender.needsAsk(fresh)) return false;
    const t = await defender.targets();
    if (t.length < 2) return false;
    state.dfTargets = t;
    return true;
  }
  // 加好了：记录在、没有没加成的结果（加成了宿主写配置，parts/defender.js 先照结果摆、取回来以后照配置）
  const dfOk = () => !defender.pending() && !defender.result() && !!defender.record();
  // 等系统确认时、加好以后，两条开关拨不动
  const dfLocked = () => !!defender.pending() || dfOk();
  // 两条都关：主键「开始使用」，「跳过」沉下去
  const dfNone = () => !state.dfExe && !state.dfFrp;
  // 状态那一句：等待系统确认… / 已加入 · 时间 / 没加成的那种（同设置那一行，后面接淡字「；可稍后在……中加入」，原因、原文在前面那句的悬停）/ 未加入
  function dfView() {
    if (defender.pending()) return { line: DF.wait, warn: false, tip: "", later: false };
    const res = defender.result();
    if (res) return { ...defender.resultView(res, tr), later: res.kind !== "unsaved" }; // 已经加入、只是没记下的，不再叫人去加
    const rec = defender.record();
    if (rec) {
      const at = defender.fmtAt(rec.at);
      return { line: DF.ok(language?.formatDate(rec.at, at) ?? at), warn: false, tip: "", later: false };
    }
    return { line: DF.idle, warn: false, tip: "", later: false };
  }

  function renderDf() {
    if (vscroll) { vscroll.destroy(); vscroll = null; }
    if (segCtl) { segCtl.destroy(); segCtl = null; }
    page.classList.add("is-mv"); // 内容少，整页竖着居中（同搬家那张）

    const t = state.dfTargets, exe = t[t.length - 1], [d0, d1] = t;
    const head = h("div", { class: "wl-head" }, h("h1", { class: "wl-q", text: DF.head }));
    // 两条开关：同同意那条（52 高、圆角 18、开关在字的左边，只有开关本身能点），右边淡的等宽字是要加的东西，开关关着时淡到 0.7
    const row = (key, label, tip, right, rtip) => {
      const sw = createSwitch({
        ariaLabel: label,
        checked: state[key],
        onChange: on => { state[key] = on; paintDf(); },
      });
      const el = h("div", { class: "wl-tg", "data-df": key === "dfExe" ? "exe" : "frp" },
        sw.btn,
        h("span", { class: "wl-at", "data-tip": tip, text: label }),
        h("span", { class: "wl-dp", "data-tip": rtip, html: right }),
      );
      return { key, sw, el };
    };
    const paths = language && language.lang !== "zh-CN"
      ? esc(language.formatList([tail2(d0), tail2(d1)]))
      : `<span>${esc(tail2(d0))}</span><i>、</i><span>${esc(tail2(d1))}</span>`;
    dfRows = [
      row("dfExe", DF.exe, DF.exeTip, pathSpan(exe), exe),
      row("dfFrp", DF.frp, DF.frpTip, paths, DF.frpPaths(d0, d1)),
    ];
    // 一条状态（同搬家那张的三步那条）：锁图标加一句，最右一颗说明图标
    dfLine = h("span", { class: "wl-dft" });
    dfShown = null;
    const status = h("div", { class: "wl-steps wl-dfs", role: "status", "aria-live": "polite" },
      h("span", { html: icon("lock", "wl-dfi") }).firstElementChild,
      dfLine,
      h("span", { class: "k-sp" }),
      h("span", { class: "wl-sinfo", "data-tip": DF.tip, html: icon("info") }),
    );
    dfPnl = h("section", { class: "wl-pnl is-fit wl-df", "aria-label": DF.head }, ...dfRows.map(r => r.el), status);
    page.replaceChildren(head, dfPnl);
    if (!dfUnsub) dfUnsub = defender.subscribe(paintDf); // 开始等、结果回来、记录取回来
    paintDf();
  }

  // 只动变了的：两条开关开着没有、锁住没有，状态那一句（变了才换，新的从下面淡进来），底下两颗键
  function paintDf() {
    if (state.mode !== "df" || !dfPnl) return;
    const lock = dfLocked();
    dfPnl.classList.toggle("is-lock", lock);
    for (const r of dfRows) {
      r.el.classList.toggle("is-on", state[r.key]);
      r.sw.setDisabled(lock);
    }
    const v = dfView();
    const key = `${v.warn}|${v.line}|${v.later}|${v.tip}`;
    if (dfShown !== key) {
      const result = h("span", { class: "wl-dfl" + (v.warn ? " is-warn" : ""), "data-tip": v.tip || undefined, text: v.line });
      const parts = v.later ? trNodes("welcome.defender.later", "{result}；可稍后在「设置 → 存储位置」中加入", { result }) : [result];
      dfLine.replaceChildren(...parts.filter(Boolean).map(part =>
        typeof part === "string" ? h("span", { class: "wl-dfm", text: part }) : part));
      if (dfShown !== null) play(dfLine, [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { dur: "--dur-in", ease: "--ease-out" });
      dfShown = key;
    }
    paintNav();
  }

  // 加入排除项：交给宿主（一次系统确认，把开着的那几组都加进去），马上进「等待系统确认…」，结果回来再换
  function runDf() {
    if (dfLocked() || dfNone()) return;
    const groups = [state.dfExe && "exe", state.dfFrp && "frpc"].filter(Boolean);
    defender.start("add", groups).catch(e => toastErr(tr("welcome.result.defenderFailed", "加入排除项失败"), e));
  }

  // 走：「跳过」、两条都关时的「开始使用」、加好以后的「开始使用」都进首页，同时记下这一页走过了。
  // 记不下来（配置写不进去）不报：下次打开再出这一页，什么都没丢
  async function leaveDf() {
    if (state.leaving || defender.pending()) return;
    const mark = api.put("/api/config", { defenderAsk: "done" }).catch(() => {});
    const out = leave();
    await mark;
    await out;
  }

  function blockNotAgreed() {
    if (!agreeBar) return;
    agreeBar.classList.add("is-bad");
    agreeBar.scrollIntoView({ block: "nearest" }); // 窄屏的主键固定在底部，停在协议开头时同意条还在可视区以外
    shake(agreeBar);
    if (agreeSw && agreeSw.btn) agreeSw.btn.focus({ preventScroll: true });
  }

  nextBtn.addEventListener("click", async () => {
    if (state.saving || state.moving || state.leaving) return;
    if (state.mode === "df") { // 排除项那一页：加好了、两条都关时是「开始使用」，不然是「加入排除项」；等系统确认时点了没反应
      if (defender.pending()) return;
      if (dfOk() || dfNone()) leaveDf();
      else runDf();
      return;
    }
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
          paintNav(); // 底下的键和页面一起换（主键换字、「不同意并退出」沉下去、「留在这里」浮上来）
          await swapPage(renderMove);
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

  // 排除项那一页的「跳过」：不加，进首页（等系统确认时、加好以后沉下去了，点不到）
  skipBtn.addEventListener("click", () => {
    if (state.mode !== "df" || dfLocked() || state.leaving) return;
    leaveDf();
  });

  // 只在协议页有效：到了搬家建议、排除项那两页，协议已经同意，这颗键也沉下去了
  quitBtn.addEventListener("click", async () => {
    if (state.mode !== "main" || state.saving || state.moving || state.leaving) return;
    state.leaving = true;
    // 嵌入模式：不同意只是切回本机——向外壳发 minedeck:leave（外壳只认框的 contentWindow 发来的），
    // 不调 /api/shutdown、不保存任何设置、不显示「MineDeck 已退出」那一页，下次切过来照样出协议
    if (env.isEmbed) {
      window.parent.postMessage({ type: "minedeck:leave" }, "*");
      return;
    }
    try {
      await api.post("/api/shutdown", {});
    } catch (e) {
      // 后端已开始退出导致连接断开属正常；其余报错（403/500 等）照实提示并恢复可点
      const disconnected = !!(e && (e.offline || e instanceof TypeError || e.name === "TypeError"));
      if (!disconnected) {
        state.leaving = false;
        toastErr(tr("welcome.result.quitFailed", "无法退出 MineDeck"), e);
        return;
      }
    }
    showPageState("quitting", {
      title: tr("welcome.result.title", "MineDeck 已退出"),
      subtitle: tr("welcome.result.rejected", "未同意协议，未保存任何设置。下次打开时将再次显示本协议。"),
      block: false,
    });
  });

  // 进场：底下的键从下面浮上来（同向导）
  const reveal = () => requestAnimationFrame(() => requestAnimationFrame(() => el.classList.remove("is-hide")));
  if (!df) {
    renderMain();
    reveal();
    return;
  }
  // 直接停在排除项那一页（main.js 启动时判断要出）：先取回要加的几处；宿主给不出时不出，直接进首页（配置里照旧是 pending，下次打开再问）
  state.mode = "df";
  defender.targets().then(t => {
    if (t.length < 2) { onDone(); return; }
    state.dfTargets = t;
    renderDf();
    reveal();
  });
}
