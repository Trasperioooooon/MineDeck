// 全局设置 -> 关于与其他（MASTER 第 4.2、6、12 节；B5-07、B5-15、B5-16）。
// 左栏三组：版本与更新（两步官网更新、无更新仓库框）、启动与托盘（含开机自启失败回弹）、通知与集成（Webhook 校验与离开前拦）+ 退出 MineDeck。
// 右栏：关于（OpenFrp OPENAPI、字体许可、GNU AGPL-3.0、Mojang 免责声明）。

import { api, hasAuthMeta, isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, SHARED, words } from "../../core/env.js";
import * as host from "../../core/host.js";
import { confirm } from "../../kit/confirm.js";
import { createField } from "../../kit/field.js";
import { formDialog } from "../../kit/form-dialog.js";
import { setIdle } from "../../kit/hold.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { showPageState } from "../../kit/states.js";
import { atLeast } from "../../kit/busy.js";
import { swapEl } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { errSummary, toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { CASES_CHANGED } from "../../parts/case-share.js";
import { openFeedback } from "../../parts/feedback.js";

const MASK = "***";
const CHECK_MS = 1200;
// 更新后等服务恢复：多久问一次、一次最多等多久、一共等多久（服务单元停服最多 90 秒，再留出启动的时间）
const RESTART_POLL_MS = 1000;
const RESTART_REPLY_MS = 5000;
const RESTART_WAIT_MS = 120000;

const CH_OPTS = [
  { value: "", label: "跟随当前版本", tip: "跟随当前版本（默认）：当前为正式版时仅接收正式版更新，当前为测试版时同时接收测试版；切回正式版后自动恢复仅接收正式版。" },
  { value: "stable", label: "稳定版", tip: "稳定版（仅正式版）：仅提示正式发布版本。" },
  { value: "latest", label: "最新版", tip: "最新版（含测试版）：同时接收正式版与测试版更新，优先提示最新版本。测试版可能存在未知问题。" },
];

const TIP_SILENT = "程序启动后将在后台按所选更新渠道检查一次新版本";
const TIP_TRAY = "开启后，点击关闭按钮将最小化至系统托盘，程序与服务器继续运行；点击托盘图标可恢复窗口（首次最小化时将发送一次系统通知）。"
  + "如需退出，可右键托盘图标，或在本页底部点击「退出 MineDeck」。关闭后，点击关闭按钮将停止服务器并退出程序（有运行中的服务器时会先确认）。";
// 「开机自动启动 MineDeck」（#47，作者 12-09 定）：写清它只启动 MineDeck、不启动服务器，指路到详情页「定时任务」；
// 悬停最后一行列出眼下随 MineDeck 启动的服务器（服务器列表里的 autoStart），只列出、不在这里改
const TIP_AUTO = "登录 Windows 后在系统托盘中静默启动 MineDeck，无需管理员权限（若移动过程序文件夹，需重新切换此开关以更新启动路径）。"
  + "此项不会启动服务器；需要随 MineDeck 启动的服务器，请在其详情页「定时任务」中开启「随 MineDeck 启动」。";
const autoTip = list => {
  const names = (Array.isArray(list) ? list : []).filter(s => s && s.autoStart).map(s => s.name);
  return `${TIP_AUTO}\n${names.length ? `当前随 MineDeck 启动：${names.join(" · ")}` : "当前没有服务器随 MineDeck 启动"}`;
};
const TIP_HOOK = "支持将服务器启停 / 崩溃、玩家进出、备份完成、隧道上线等事件推送至群机器人等外部服务。\n触发事件时将向该地址 POST 一条 JSON；留空即关闭推送。";
const TIP_HOOK_LAN = "\n通过局域网访问时仅显示地址前缀（路径与参数已隐藏），如需修改请重新填写完整地址。";

function makeIcon(name, cls = "") {
  const w = h("span", { html: icon(name, cls) });
  return w.firstElementChild;
}

function fmtMB(bytes) {
  return (Math.max(0, Number(bytes) || 0) / 1048576).toFixed(1);
}

function maskOf(u) {
  if (!u) return "";
  try {
    const p = new URL(u);
    return p.host ? `${p.protocol}//${p.host}/${MASK}` : MASK;
  } catch {
    return MASK;
  }
}

function hostOfWebhook(u) {
  const m = /^https?:\/\/([^/?#]*)/i.exec(u);
  if (!m) return "";
  const hp = m[1].split("@").pop();
  if (hp.startsWith("[")) {
    const end = hp.indexOf("]");
    return end > 0 ? hp.slice(1, end) : hp.slice(1);
  }
  return hp.split(":")[0];
}

function chName(ch) {
  return ch === "latest" ? "最新版" : "稳定版";
}

function fmtTag(tag) {
  const t = String(tag || "").trim();
  if (!t) return "";
  return /^[vV]/.test(t) ? t : "v" + t;
}

export function mount(ctx) {
  let alive = true;
  const st = {
    local: true,
    headless: false,
    version: "",
    chRaw: "",         // config.updateChannel: "" | "stable" | "latest"
    chEff: "stable",   // effective updateChannel
    upPhase: "idle",   // "idle" | "checking" | "latest" | "found" | "downloading" | "ready" | "error"
    upTag: "",
    upPre: false,
    upDone: 0,
    upTotal: 0,
    upError: "",
    upErrorHint: "",
    applying: false,
    silent: false,
    tray: false,
    autoStart: false,
    hookSaved: "",
    hookDraft: null,
    hookSaving: false,
    polling: false,
  };

  let hookTickTimer = 0;

  const hookDirty = () => st.hookDraft !== null && st.hookDraft !== st.hookSaved;

  function hookErr(u) {
    if (!st.local && u.includes(MASK)) return ["请填写完整地址", "地址中的 *** 为隐藏部分，修改时请重新填写完整地址"];
    if (u && !/^https?:\/\//.test(u)) return ["需以 http(s):// 开头", "Webhook 地址需以 http(s):// 开头"];
    if (u && (!hostOfWebhook(u) || /\s/.test(hostOfWebhook(u)))) return ["地址格式无效", "Webhook 地址格式无效，请按 https://主机名/路径 格式填写"];
    return null;
  }

  function chTipText() {
    return "手动检查与启动时检查均按所选渠道执行。"
      + (st.chRaw ? "" : `当前未指定渠道，已按当前版本自动设为「${chName(st.chEff)}」。`);
  }

  // =========================================================================
  // 左栏：品牌 + 三组设置 + 退出 MineDeck
  // =========================================================================
  const brandTag = h("div", { class: "sab-tag", text: words().brand });
  const brand = h("div", { class: "sab-brand" },
    h("img", { src: `${SHARED}img/logo-48.png`, alt: "", width: 48, height: 48, draggable: "false" }),
    h("div", null,
      h("div", { class: "sab-name", text: "MineDeck" }),
      brandTag,
    ),
  );

  // ---- 组 1：版本与更新（B5-07：无更新仓库框） ----
  const verEl = h("b", { class: "sab-v", text: `v${st.version}` });
  const upStateEl = h("div", { class: "sab-s" });
  const upActEl = h("div", { class: "sab-act" });
  const upBarFill = h("i");
  const upBar = h("span", { class: "sab-bar" }, upBarFill);
  const upCard = h("div", { class: "sab-up" },
    h("div", { class: "sab-txt" }, verEl, upStateEl),
    upActEl,
    upBar,
  );

  const chLblSpan = h("span", { class: "sab-cht", text: "更新渠道" });
  const chSeg = createSeg({
    options: CH_OPTS,
    value: "",
    label: "更新渠道",
    onChange: next => ctx.run(() => saveChannel(next)),
  });

  const silentSw = createSwitch({
    label: "启动时静默检查更新",
    checked: false,
    tip: TIP_SILENT,
    onChange: next => ctx.run(() => saveSimpleSwitch("checkUpdateOnStart", "silent", silentSw, next)),
  });

  const upTitle = h("div", { class: "sab-gt" });
  const chField = h("div", { class: "sab-f" }, h("div", { class: "sab-lb" }, chLblSpan), chSeg.el);
  const silentRow = h("div", { class: "sab-sws" }, h("div", { class: "sab-sw-row", "data-sab-sw": "checkUpdateOnStart" }, silentSw.el));
  const grpUpdate = h("div", { class: "sab-grp", role: "group" }, upTitle, upCard, chField, silentRow);
  // Mac 版还不能在程序里更新，这一组只留版本号
  const paintUpdateScope = () => {
    const title = env.isMac ? "版本" : "版本与更新";
    upTitle.textContent = title;
    grpUpdate.setAttribute("aria-label", title);
    for (const el of [upActEl, chField, silentRow]) el.hidden = env.isMac;
  };
  paintUpdateScope();

  // ---- 组 2：启动与托盘 ----
  const traySw = createSwitch({
    label: "关闭窗口时最小化到托盘（不退出）",
    checked: false,
    tip: TIP_TRAY,
    onChange: next => ctx.run(() => saveSimpleSwitch("minimizeToTray", "tray", traySw, next)),
  });
  const autoSw = createSwitch({
    label: "开机自动启动 MineDeck",
    checked: false,
    disabled: env.isMac,
    tip: env.isMac ? "Mac 版暂不支持" : autoTip(servers.value),
    onChange: next => ctx.run(() => saveAutoStart(next)),
  });
  const autoErrEl = h("span", { class: "sab-sm" });
  const autoRow = h("div", { class: "sab-sw-row", "data-sab-sw": "autoStart" }, autoSw.el, autoErrEl);

  const startupLabel = env.isMac ? "启动" : "启动与托盘";
  const grpStartup = h("div", { class: "sab-grp", role: "group", "aria-label": startupLabel },
    h("div", { class: "sab-gt", text: startupLabel }),
    h("div", { class: "sab-sws" },
      env.isMac ? null : h("div", { class: "sab-sw-row", "data-sab-sw": "minimizeToTray" }, traySw.el),
      autoRow,
    ),
  );

  // ---- 组 3：通知与集成（Webhook） ----
  const hookLblSpan = h("span", { text: "Webhook 事件推送（选填）" });
  const hookInput = h("input", {
    type: "text",
    placeholder: "https://example.com/hook（留空关闭）",
    spellcheck: "false",
    autocomplete: "off",
    "aria-label": "Webhook 地址",
  });
  const hookErrEl = h("span", { class: "sab-ie" });
  const hookSaveBtn = h("button", {
    type: "button",
    class: "k-btn-ico sab-hsave",
    "data-sab": "hook",
    "aria-label": "保存 Webhook 地址",
    html: icon("save"),
  });
  const hookBox = h("label", { class: "sab-in" }, hookInput, hookErrEl, hookSaveBtn);
  const grpNotify = h("div", { class: "sab-grp", role: "group", "aria-label": "通知与集成" },
    h("div", { class: "sab-gt", text: "通知与集成" }),
    h("div", { class: "sab-f" }, h("div", { class: "sab-lb" }, hookLblSpan), hookBox),
  );

  // ---- 底部：退出 MineDeck ----
  const quitBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-sdg sab-quit",
    "data-sab": "quit",
    "data-tip": "先保存存档并停止正在运行的服务器，随后退出程序",
  }, makeIcon("power"), "退出 MineDeck");

  const grpStartupHr = h("i", { class: "sab-hr" });
  const leftCol = h("section", { class: "sab-col sab-main", "aria-label": "更新与其他" },
    brand,
    grpUpdate,
    grpStartupHr,
    grpStartup,
    h("i", { class: "sab-hr" }),
    grpNotify,
    quitBtn,
  );

  // =========================================================================
  // 右栏：关于
  // =========================================================================
  function extBtn(url) {
    return h("button", {
      type: "button",
      class: "k-btn-ico",
      "data-tip": url,
      "aria-label": `打开 ${url}`,
      html: icon("share"),
      onclick: () => host.openURL(url),
    });
  }

  const aboutList = h("div", { class: "sab-ablist" },
    h("div", { class: "sab-it" },
      h("p", null, "内网穿透基于 ", h("b", { text: "OpenFrp OPENAPI" }), " 接入"),
      extBtn("https://www.openfrp.net"),
    ),
    h("div", { class: "sab-it" },
      h("p", null,
        "界面字体：Geist、Geist Mono（© The Geist Project Authors）与 Noto Sans SC（© Adobe），均为 SIL Open Font License 1.1，子集随程序内嵌，许可原文见 ",
        h("a", { class: "sab-tx", href: `${SHARED}fonts/OFL-Geist.txt`, target: "_blank", rel: "noopener", text: "OFL-Geist.txt" }),
        "、",
        h("a", { class: "sab-tx", href: `${SHARED}fonts/OFL-NotoSansSC.txt`, target: "_blank", rel: "noopener", text: "OFL-NotoSansSC.txt" }),
        "。",
      ),
    ),
    h("div", { class: "sab-it" },
      h("p", { text: "本软件以 GNU AGPL-3.0 开源，源码在 GitHub。" }),
      extBtn("https://github.com/Trasperioooooon/MineDeck"),
    ),
    h("div", { class: "sab-it sab-dis" },
      h("p", { text: "Minecraft 是 Mojang Studios 的商标，本工具与 Mojang / Microsoft / 网易均无隶属或授权关系。" }),
      h("p", { class: "is-en", text: "NOT AN OFFICIAL MINECRAFT PRODUCT. NOT APPROVED BY OR ASSOCIATED WITH MOJANG OR MICROSOFT." }),
    ),
  );
  const aboutLw = h("div", { class: "sab-lw" }, aboutList);
  // 反馈 MineDeck 自己的问题；键上写着还有几份草稿没提交（外部 AI 写的只有这里看得到）
  const fbBtn = h("button", { type: "button", class: "k-btn k-btn-sm", text: "反馈问题", onclick: () => ctx.run(async () => {
    if (fbBusy) return;
    fbBusy = true;
    try {
      await openFeedback({ wait: ctx.wait });
    } catch (e) {
      if (isLeft(e)) throw e;
      toastErr("无法打开反馈", e);
    } finally {
      fbBusy = false;
    }
  }) });
  let fbBusy = false;
  async function countDrafts() {
    try {
      const n = (await ctx.api.get("/api/feedback")).filter(x => !x.submitted).length;
      fbBtn.textContent = n ? `反馈问题（${n}）` : "反馈问题";
    } catch (e) {
      if (isLeft(e)) throw e; // 数不出来就不写数
    }
  }
  ctx.run(countDrafts);
  ctx.on(window, CASES_CHANGED, () => ctx.run(countDrafts));
  const rightCol = h("section", { class: "sab-col sab-ab", "aria-label": "关于" },
    h("div", { class: "sab-gt sab-gtf" }, h("span", { text: "关于" }), fbBtn),
    aboutLw,
  );

  const root = h("div", { class: "sab" }, leftCol, rightCol);
  ctx.el.replaceChildren(root);
  const aboutScroll = attachVScroll(aboutList, { fade: true });

  // =========================================================================
  // 版本与更新绘制 + 两步更新流程（B5-15、B5-16）
  // =========================================================================
  let lastUpKey = "";
  let lastActKey = "";

  function paintProgressBar() {
    const on = st.upPhase === "downloading";
    upBar.classList.toggle("is-on", on);
    if (on && st.upTotal > 0) {
      const pct = Math.min(100, Math.max(0, (st.upDone / st.upTotal) * 100));
      upBarFill.style.width = `${pct.toFixed(2)}%`;
    } else {
      upBarFill.style.width = "0%";
    }
    const gotEl = upStateEl.querySelector(".sab-got");
    if (gotEl) gotEl.textContent = fmtMB(st.upDone);
  }

  function buildUpStateNode() {
    const head = `当前渠道（${chName(st.chEff)}）：`;
    const tag = fmtTag(st.upTag);
    const kindTxt = st.upPre ? "测试版" : "正式版";
    const curKind = /-/.test(st.version) ? "测试版" : "正式版";
    const curVerTag = fmtTag(st.version);
    switch (st.upPhase) {
      case "checking":
        return h("span", { class: "sab-sx" }, makeIcon("spinner", "k-spin"), "正在检查…");
      case "latest": {
        const verInfo = curVerTag ? `${curVerTag}，${curKind}` : curKind;
        return h("span", { class: "sab-sx is-ok", "data-tip": `${head}已是最新版本（${verInfo}）` }, makeIcon("check"), "已是最新");
      }
      case "found":
        return h("span", { class: "sab-sx is-new", "data-tip": `${head}发现新版本 ${tag}（${kindTxt}），当前版本 ${curVerTag || "—"}` }, `发现新版本 ${tag}（${kindTxt}）`);
      case "downloading":
        return [
          h("span", { class: "sab-sx", text: `正在下载 ${tag}` }),
          st.upTotal > 0
            ? h("span", { class: "sab-mb" }, h("b", { class: "sab-got", text: fmtMB(st.upDone) }), ` / ${fmtMB(st.upTotal)} MB`)
            : null,
        ];
      case "ready":
        return h("span", { class: "sab-sx is-new", "data-tip": "已下载并通过校验，重启 MineDeck 时将应用新版本" }, `${tag} 已下载，重启后完成更新`);
      case "error": {
        const shortErr = st.upErrorHint || errSummary("下载更新失败", st.upError).text;
        return h("span", { class: "sab-sx is-err", "data-tip": st.upError || shortErr }, makeIcon("warn"), shortErr);
      }
      default:
        return h("span", { class: "sab-sx", text: curVerTag ? curKind : "—" });
    }
  }

  function buildUpActNode() {
    if (st.upPhase === "found") {
      return h("button", {
        type: "button",
        class: "k-btn k-btn-pri",
        "data-sab": "dl",
        onclick: () => ctx.run(() => startDownload()),
      }, makeIcon("download"), "下载更新");
    }
    if (st.upPhase === "ready") {
      return h("button", {
        type: "button",
        class: "k-btn k-btn-pri" + (st.applying ? " is-busy" : ""),
        "data-sab": "restart",
        disabled: st.applying || undefined,
        "aria-busy": st.applying ? "true" : undefined,
        onclick: () => ctx.run(() => applyRestart()),
      }, makeIcon(st.applying ? "spinner" : "refresh", st.applying ? "k-spin" : ""), "重启并更新");
    }
    if (st.upPhase === "downloading") return null;
    const busy = st.upPhase === "checking";
    const btn = h("button", {
      type: "button",
      class: "k-btn",
      "data-sab": "check",
      disabled: busy || undefined,
      "aria-busy": busy ? "true" : undefined,
      onclick: () => ctx.run(() => checkUpdate()),
    }, makeIcon("refresh", busy ? "k-spin" : ""), "检查更新");
    return btn;
  }

  function paintUpdate(animate = true) {
    verEl.textContent = fmtTag(st.version) || "—";
    const sKey = `${st.upPhase}|${st.upTag}|${st.upPre}|${st.upTotal}|${st.upError}|${st.upErrorHint}|${st.chEff}|${st.version}`;
    if (sKey !== lastUpKey) {
      lastUpKey = sKey;
      const node = buildUpStateNode();
      const apply = el => {
        if (Array.isArray(node)) el.replaceChildren(...node.filter(Boolean));
        else if (node) el.replaceChildren(node);
        else el.replaceChildren();
      };
      if (animate && upStateEl.childNodes.length) swapEl(upStateEl, apply);
      else apply(upStateEl);
    }
    const aKey = `${st.upPhase}|${st.applying}`;
    if (aKey !== lastActKey) {
      lastActKey = aKey;
      const act = buildUpActNode();
      const apply = el => {
        if (act) el.replaceChildren(act);
        else el.replaceChildren();
      };
      if (animate && upActEl.childNodes.length) swapEl(upActEl, apply);
      else apply(upActEl);
    }
    paintProgressBar();
  }

  function ingestUpdateStatus(s) {
    if (!s || typeof s !== "object") return;
    if (s.phase === "downloading") {
      st.upPhase = "downloading";
      st.upTag = s.tag || st.upTag;
      st.upPre = !!s.prerelease;
      st.upDone = Number(s.done) || 0;
      st.upTotal = Number(s.total) || 0;
      st.upError = "";
      st.upErrorHint = "";
    } else if (s.phase === "ready") {
      st.upPhase = "ready";
      st.upTag = s.tag || st.upTag;
      st.upPre = !!s.prerelease;
      st.upDone = Number(s.done) || Number(s.total) || 0;
      st.upTotal = Number(s.total) || st.upDone;
      st.upError = "";
      st.upErrorHint = "";
      if (typeof ctx.setUpdateDot === "function") ctx.setUpdateDot(true);
    } else if (s.phase === "error") {
      st.upPhase = "error";
      st.upError = s.error || "下载更新失败";
      st.upErrorHint = s.errHint || "";
    }
  }

  async function pollDownload() {
    if (st.polling) return;
    st.polling = true;
    try {
      while (alive && st.upPhase === "downloading") {
        try {
          await ctx.wait(new Promise(r => setTimeout(r, 180)));
        } catch (e) {
          if (isLeft(e)) return;
        }
        if (!alive) return;
        const s = await ctx.api.get("/api/update/status");
        if (!alive) return;
        ingestUpdateStatus(s);
        paintUpdate(true);
        if (s && s.phase !== "downloading") break;
      }
    } catch (e) {
      if (!isLeft(e)) {
        const sum = errSummary("读取更新进度失败", e);
        st.upPhase = "error";
        st.upError = sum.raw;
        st.upErrorHint = sum.text;
        paintUpdate(true);
      }
    } finally {
      st.polling = false;
    }
  }

  async function checkUpdate() {
    if (st.upPhase === "checking") return;
    const ch = st.chRaw;
    // 查着的时候换了渠道：查到的是原来那个渠道的，不能写在新渠道下面
    const outdated = () => {
      if (st.chRaw === ch) return false;
      st.upPhase = "idle";
      paintUpdate(true);
      return true;
    };
    st.upPhase = "checking";
    st.upError = "";
    st.upErrorHint = "";
    paintUpdate(true);
    try {
      const res = await ctx.wait(atLeast(ctx.api.post("/api/update/check", {}))); // 回来得快也看得出查过
      if (!alive || outdated()) return;
      if (res && res.hasUpdate && res.latest && res.latest.tag) {
        st.upPhase = "found";
        st.upTag = res.latest.tag;
        st.upPre = !!(res.prerelease || res.latest.prerelease);
        st.upTotal = Number(res.latest.sizeBytes) || 0;
        if (typeof ctx.setUpdateDot === "function") ctx.setUpdateDot(true);
      } else {
        st.upPhase = "latest";
        st.upTag = "";
        if (typeof ctx.setUpdateDot === "function") ctx.setUpdateDot(false);
      }
      paintUpdate(true);
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (!isLeft(e) && !outdated()) {
        const sum = errSummary("检查更新失败", e);
        st.upPhase = "error";
        st.upError = sum.raw;
        st.upErrorHint = sum.text;
        paintUpdate(true);
      }
    }
  }

  async function startDownload() {
    st.upPhase = "downloading";
    st.upDone = 0;
    st.upError = "";
    st.upErrorHint = "";
    paintUpdate(true);
    try {
      const res = await ctx.api.post("/api/update/download", {});
      if (!alive) return;
      ingestUpdateStatus(res);
      paintUpdate(true);
      if (st.upPhase === "downloading") await pollDownload();
    } catch (e) {
      if (!isLeft(e)) {
        const sum = errSummary("下载更新失败", e);
        st.upPhase = "error";
        st.upError = sum.raw;
        st.upErrorHint = sum.text;
        paintUpdate(true);
      }
    }
  }

  // Linux 无界面版没有跟着程序重开的窗口，浏览器里的这一页要自己等新进程应答，再整页重新加载。
  // 看版本号变没变，不看能不能连上：旧进程回了 apply 以后还会应答一小会儿。会话失效（401）也是新进程在应答，重新加载后去登录。
  // 用不绑页面的请求：遮罩盖着时按浏览器的后退离开了这一页，也要等到底。
  async function reloadAfterRestart(from, cover) {
    const deadline = Date.now() + RESTART_WAIT_MS;
    let last = null;
    while (Date.now() < deadline) {
      await new Promise(done => setTimeout(done, RESTART_POLL_MS));
      const ac = new AbortController();
      const timer = setTimeout(() => ac.abort(), RESTART_REPLY_MS);
      try {
        const info = await api.get("/api/app", { signal: ac.signal });
        last = null;
        if (info && info.version && info.version !== from) {
          location.reload();
          return;
        }
      } catch (e) {
        if (e && e.needLogin) {
          location.reload();
          return;
        }
        last = e && e.name === "AbortError" ? { raw: e.message, offline: true } : e;
      } finally {
        clearTimeout(timer);
      }
    }
    cover.close();
    st.applying = false;
    if (alive) paintUpdate(false);
    toastErr("应用更新失败", last);
  }

  async function applyRestart() {
    if (st.applying) return;
    st.applying = true;
    const from = st.version;
    paintUpdate(false);
    let cover = null;
    try {
      let running = [];
      try {
        const insts = await ctx.api.get("/api/instances");
        if (Array.isArray(insts)) running = insts.filter(i => i && i.status && i.status !== "stopped");
      } catch { /* 获取失败时直接走后端校验 */ }
      if (!alive) return;

      if (running.length > 0) {
        const namesNode = h("span", null,
          `更新前需先停止正在运行的 ${running.length} 台服务器：`,
          ...running.flatMap((s, i) => [i ? "、" : null, h("b", { text: s.name })]),
          `。将先保存存档，随后重启 MineDeck 并更新至 ${fmtTag(st.upTag) || "新版本"}。`,
        );
        const ans = await ctx.wait(confirm({
          icon: "arrowUp",
          danger: true,
          title: "停止服务器并更新？",
          body: namesNode,
          okText: "停止服务器并更新",
        }));
        if (ans !== "ok" || !alive) {
          st.applying = false;
          if (alive) paintUpdate(false);
          return;
        }
        cover = showPageState("updating", { title: "正在更新", subtitle: "程序将自动重启", spin: true });
      }

      // 停服、替换程序要好一会儿才回。无界面版要等到重启好再重新加载，这次请求也不绑页面：等的时候按后退离开了这一页，照样等到底
      const post = st.headless ? api.post : ctx.api.post;
      await post("/api/update/apply", running.length > 0 ? { stopRunning: true } : {});
      if (!alive && !st.headless) {
        if (cover) cover.close();
        return;
      }
      if (alive && typeof ctx.setUpdateDot === "function") ctx.setUpdateDot(false);
      if (!cover) {
        cover = showPageState("updating", { title: "正在更新", subtitle: "程序将自动重启", spin: true });
      }
      if (st.headless) reloadAfterRestart(from, cover);
    } catch (e) {
      if (cover) cover.close();
      st.applying = false;
      if (alive) paintUpdate(false);
      if (!isLeft(e)) toastErr("应用更新失败", e);
    }
  }

  // ---- 更新渠道与开关 ----
  async function saveChannel(next) {
    const prev = st.chRaw;
    st.chRaw = next;
    st.chEff = next || (/-/.test(st.version) ? "latest" : "stable");
    setTip(chLblSpan, chTipText());
    try {
      await ctx.api.put("/api/config", { updateChannel: next });
      if (!alive) return;
      if (st.upPhase === "latest" || st.upPhase === "found" || st.upPhase === "error") {
        st.upPhase = "idle";
        st.upTag = "";
        st.upError = "";
        paintUpdate(true);
      }
      if (typeof ctx.setUpdateDot === "function") ctx.setUpdateDot(false);
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (!alive) return;
      st.chRaw = prev;
      chSeg.setValue(prev, { silent: true, animate: true });
      if (!isLeft(e)) toastErr("保存更新渠道失败", e);
    }
  }

  async function saveSimpleSwitch(cfgKey, stateKey, swCtrl, next) {
    const prev = st[stateKey];
    st[stateKey] = next;
    try {
      await ctx.api.put("/api/config", { [cfgKey]: next });
      if (!alive) return;
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (!alive) return;
      st[stateKey] = prev;
      swCtrl.setChecked(prev, { silent: true });
      if (!isLeft(e)) toastErr("保存设置失败", e);
    }
  }

  async function saveAutoStart(next) {
    const prev = st.autoStart;
    st.autoStart = next;
    autoRow.classList.remove("is-bad");
    autoErrEl.textContent = "";
    setTip(autoErrEl, "");
    try {
      await ctx.api.put("/api/config", { autoStart: next });
      if (!alive) return;
      await appInfo.refresh().catch(() => {});
    } catch (e) {
      if (!alive) return;
      st.autoStart = prev;
      autoSw.setChecked(prev, { silent: true });
      if (!isLeft(e)) {
        autoErrEl.textContent = next ? "开启失败" : "关闭失败";
        setTip(autoErrEl, (e && e.message) || (next ? "无法开启「开机自动启动 MineDeck」" : "无法关闭「开机自动启动 MineDeck」"));
        autoRow.classList.add("is-bad");
        shake(autoRow);
      }
    }
  }

  // ---- Webhook 保存与校验 ----
  function untickHook() {
    if (!hookTickTimer) return;
    clearTimeout(hookTickTimer);
    hookTickTimer = 0;
    hookSaveBtn.classList.remove("is-done");
    hookSaveBtn.innerHTML = icon("save");
  }

  function tickHook() {
    untickHook();
    hookSaveBtn.classList.add("is-done");
    hookSaveBtn.innerHTML = icon("check");
    hookTickTimer = setTimeout(() => {
      hookTickTimer = 0;
      if (!hookSaveBtn.isConnected) return;
      hookSaveBtn.classList.remove("is-done");
      hookSaveBtn.innerHTML = icon("save");
      paintHook();
    }, CHECK_MS);
  }

  function showHookBad(shortText, fullText) {
    hookBox.classList.add("is-bad");
    hookErrEl.textContent = shortText;
    setTip(hookErrEl, fullText || shortText);
    shake(hookBox);
    hookInput.focus();
  }

  function paintHook() {
    const val = st.hookDraft !== null ? st.hookDraft : st.hookSaved;
    if (hookInput.value !== val) hookInput.value = val;
    setTip(hookLblSpan, TIP_HOOK + (!st.local ? TIP_HOOK_LAN : ""));
    const dirty = hookDirty();
    const err = dirty ? hookErr(val.trim()) : null;
    hookBox.classList.remove("is-bad");
    hookErrEl.textContent = "";
    hookBox.classList.toggle("is-dirty", dirty);
    if (dirty) untickHook();

    if (st.hookSaving) {
      setIdle(hookSaveBtn, true, "正在保存…");
    } else if (!dirty && !hookTickTimer) {
      hookSaveBtn.removeAttribute("aria-disabled");
      setIdle(hookSaveBtn, true, "暂无修改");
    } else if (err) {
      setIdle(hookSaveBtn, false);
      hookSaveBtn.setAttribute("aria-disabled", "true");
      setTip(hookSaveBtn, err[1]);
    } else {
      setIdle(hookSaveBtn, false);
      hookSaveBtn.removeAttribute("aria-disabled");
      setTip(hookSaveBtn, "保存");
    }
  }

  let hookRun = null; // 正在存的那一次
  async function saveHook() {
    while (hookRun) await hookRun; // 上一次还没存完：等它，途中又改了的接着存
    if (!hookDirty()) return true;
    hookRun = putHook();
    try { return await hookRun; } finally { hookRun = null; }
  }

  async function putHook() {
    const u = hookInput.value.trim();
    const err = hookErr(u);
    if (err) {
      showHookBad(err[0], err[1]);
      return false;
    }
    st.hookSaving = true;
    paintHook();
    try {
      await ctx.api.put("/api/config", { webhookUrl: u });
      if (!alive) return true;
      st.hookSaved = !st.local ? maskOf(u) : u;
      const same = st.hookDraft === null || st.hookDraft.trim() === u; // 途中又改了地址的留着，仍算没保存、不打勾
      if (same) st.hookDraft = null;
      st.hookSaving = false;
      paintHook();
      if (same) tickHook();
      await appInfo.refresh().catch(() => {});
      return true;
    } catch (e) {
      st.hookSaving = false;
      if (!alive) return false;
      paintHook();
      if (!isLeft(e)) showHookBad("保存失败", (e && e.message) || "保存 Webhook 地址失败");
      return false;
    }
  }

  function discardHook() {
    st.hookDraft = null;
    paintHook();
  }

  hookInput.addEventListener("input", () => {
    st.hookDraft = hookInput.value;
    paintHook();
  });
  hookInput.addEventListener("keydown", e => {
    if (e.key === "Enter" && !e.isComposing) {
      e.preventDefault();
      ctx.run(() => saveHook());
    }
  });
  hookInput.addEventListener("focus", () => {
    if (!st.local) hookInput.select();
  });
  hookSaveBtn.addEventListener("click", e => {
    e.preventDefault();
    ctx.run(() => saveHook());
  });

  ctx.guard({
    dirty: () => (hookRun || hookDirty() ? 1 : 0), // 正在存的也算：途中改回原样的，存上去的是改之前那个
    save: saveHook,
    discard: discardHook,
  });

  // ---- 退出 MineDeck ----
  quitBtn.addEventListener("click", () => {
    ctx.run(async () => {
      const isRemote = hasAuthMeta() && !st.local;
      if (isRemote && st.headless) {
        const pwField = createField({
          label: "当前访问密码",
          type: "password",
          autocomplete: "current-password",
          placeholder: "输入当前访问密码以确认",
          validate: v => (v ? "" : "请输入当前访问密码"),
        });
        try {
          const ok = await formDialog({
            icon: "power",
            danger: true,
            title: "退出 MineDeck？",
            body: "将先保存存档并停止正在运行的服务器，随后退出后台服务。停止后需通过服务器命令行或主机管理台重新启动，请输入当前访问密码以确认。",
            content: pwField.el,
            fields: [pwField],
            focusEl: pwField.input,
            okText: "退出",
            onSubmit: async dlg => {
              try {
                await ctx.api.post("/api/shutdown", { currentPassword: pwField.value });
                return true;
              } catch (e) {
                if (e && e.needLogin) {
                  dlg.close(null);
                  return false;
                }
                throw e;
              }
            },
          });
          if (ok && alive) showPageState("quitting");
        } finally {
          pwField.destroy();
        }
        return;
      }

      const ans = await confirm({
        icon: "power",
        danger: true,
        title: "退出 MineDeck？",
        body: st.headless
          ? "将先保存存档并停止正在运行的服务器，随后退出后台服务。停止后需通过服务器命令行或主机管理台重新启动。"
          : isRemote
            ? "将先保存存档并停止正在运行的服务器，随后退出程序。退出后需回到运行 MineDeck 的电脑前重新打开程序，确定停止正在运行的服务器并退出吗？"
            : "将先保存存档并停止正在运行的服务器，随后退出程序。",
        okText: "退出",
      });
      if (ans !== "ok" || !alive) return;
      try {
        await ctx.api.post("/api/shutdown", {});
        if (!alive) return;
        showPageState("quitting");
      } catch (e) {
        if (!isLeft(e)) toastErr("退出程序失败", e);
      }
    });
  });

  // ---- 同步 appInfo ----
  const syncInfo = info => {
    if (!info || typeof info !== "object") return;
    const cfg = info.config || {};
    const headless = !!info.headless;
    st.local = info.local !== false;
    st.headless = headless;
    st.version = info.version || "";
    brandTag.textContent = headless
      ? "无界面服务端 · Minecraft 开服工具"
      : words().brand;
    paintUpdateScope();
    quitBtn.dataset.tip = headless
      ? "先保存存档并停止正在运行的服务器，随后退出后台服务"
      : "先保存存档并停止正在运行的服务器，随后退出程序";
    grpStartupHr.hidden = headless;
    grpStartup.hidden = headless;
    // 首次请求失败时仍可进入设置，重试取得平台后再校正启动分组。
    if (env.isMac && grpStartup.getAttribute("aria-label") !== "启动") {
      grpStartup.setAttribute("aria-label", "启动");
      grpStartup.querySelector(".sab-gt").textContent = "启动";
      grpStartup.querySelector('[data-sab-sw="minimizeToTray"]')?.remove();
      autoSw.setTip("Mac 版暂不支持");
    }
    st.chRaw = cfg.updateChannel || "";
    st.chEff = info.updateChannel || (/-/.test(st.version) ? "latest" : "stable");
    st.silent = !!cfg.checkUpdateOnStart;
    st.tray = !!cfg.minimizeToTray;
    st.autoStart = !!info.autoStart;

    const nextHook = cfg.webhookUrl || "";
    if (!hookDirty()) st.hookSaved = nextHook;

    if (!env.isMac && st.upPhase === "idle" && info.startupUpdate && info.startupUpdate.tag) {
      st.upPhase = "found";
      st.upTag = info.startupUpdate.tag;
      st.upPre = !!info.startupUpdate.prerelease;
      st.upTotal = Number(info.startupUpdate.sizeBytes) || 0;
    }

    chSeg.setValue(st.chRaw, { silent: true, animate: false });
    setTip(chLblSpan, chTipText());
    silentSw.setChecked(st.silent, { silent: true });
    traySw.setChecked(st.tray, { silent: true });
    autoSw.setChecked(st.autoStart, { silent: true });
    if (env.isMac) autoSw.setDisabled(true, "Mac 版暂不支持");
    else if (!st.local) autoSw.setDisabled(true, "仅限本机操作；通过手机远程管理时需在主机上更改");
    else autoSw.setDisabled(false);

    paintUpdate(false);
    paintHook();
  };

  ctx.sub(appInfo, syncInfo);
  ctx.sub(servers, list => autoSw.setTip(env.isMac ? "Mac 版暂不支持" : autoTip(list)));
  paintUpdate(false);
  paintHook();

  ctx.run(async () => {
    const [info, upStatus] = await Promise.all([
      appInfo.load().catch(() => null),
      ctx.api.get("/api/update/status").catch(() => null),
      servers.refresh().catch(() => null), // 「开机自动启动 MineDeck」悬停里列的随 MineDeck 启动的服务器
    ]);
    if (!alive) return;
    if (info) syncInfo(info);
    if (upStatus && upStatus.phase && upStatus.phase !== "idle") {
      ingestUpdateStatus(upStatus);
      paintUpdate(false);
      if (st.upPhase === "downloading") await pollDownload();
    }
  });

  return {
    unmount() {
      alive = false;
      clearTimeout(hookTickTimer);
      chSeg.destroy();
      aboutScroll.destroy();
    },
  };
}
