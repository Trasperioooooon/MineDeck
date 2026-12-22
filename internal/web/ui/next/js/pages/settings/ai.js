// 全局设置 -> AI（可选）（MASTER 第 4.2、6、12 节；B5-13、B6-05、#19）。
// 左栏：AI 服务商表单 + 测试连接 + 底部保存条（含停用 AI 同步隐藏底部导航 AI 入口、rev 乐观锁与清旧 Key 确认）。
// 右栏：每日额度（含「AI 能做的三件事」悬停说明）、费用估算与自填单价、AI 助手（含读取本机其他文件三档）、MCP 接口与配置预览。

import { isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h, viewH, viewW, zoomK } from "../../core/dom.js";
import { env, localOnly } from "../../core/env.js";
import { confirm, openModal } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { formDialog } from "../../kit/form-dialog.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { closeMenu, createSelect, openMenu } from "../../kit/menu.js";
import { keepPlaced, placeBox } from "../../kit/place.js";
import { createSavebar, keepEdits } from "../../kit/savebar.js";
import { attachVScroll } from "../../kit/scroll.js";
import { createSeg } from "../../kit/seg.js";
import { shake } from "../../kit/shake.js";
import { removeRow } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";

const LOCAL_ONLY = () => localOnly("AI 设置仅支持在本机修改（含 Key 和接口地址）");
const MCP_LOCAL_ONLY = () => localOnly("MCP 接口设置仅支持在本机修改");
const CHECK_MS = 1200;

const PROTOS = [["openai", "OpenAI 兼容"], ["anthropic", "Claude"]];
const AUTHS = [["", "默认"], ["bearer", "仅 Bearer"], ["api-key", "仅 api-key"], ["both", "同时发送"]];
const ECHOS = [["auto", "自动"], ["on", "总是回传"], ["off", "不回传"]];
const EFFORTS = [
  ["", "默认（由模型决定）"],
  ["low", "低（最快、最省）"],
  ["medium", "中"],
  ["high", "高"],
  ["xhigh", "很高"],
  ["max", "最高（最慢、最贵）"],
];
const ECHO_TIP = {
  auto: "收到思考内容时原样传回；若服务端不支持该字段，将自动移除并重试，后续请求不再携带。",
  on: "每次请求均回传思考内容；工具调用轮次若未返回则补空串，避免思考模式返回 400 错误。",
  off: "不回传思考内容；部分思考模型在多轮工具调用时可能因此返回 400 错误。",
};

// #19：AI 能做的三件事与隐私说明保持在悬停提示中
const FEATS = [
  { id: "assistant", name: "AI 助手", tip: "底部导航中的「AI 助手」：查询日志与配置后解答 MineDeck 相关问题；涉及修改操作时会先生成确认卡片，经确认后执行。本机与局域网登录设备共用此额度。" },
  { id: "gamechat", name: "游戏内 AI", tip: "各服务器的「扩展 → 游戏内 AI」：玩家在游戏聊天中触发后，由 AI 在聊天栏回复。代理端不支持。" },
  { id: "companion", name: "AI 伙伴", tip: "NeoForge、Forge 服务器的「扩展 → AI 伙伴」：游戏内可交互的陪玩角色，可与玩家对话并协助操作。" },
];
const PRIVACY_TIP = "隐私说明：使用 AI 时，提问内容与查询结果（服务器信息、配置、日志片段等）会发送至所选服务商，各服务商的数据保留策略不同；如有顾虑可使用本机 Ollama。\n"
  + "API Key 加密存储于本机，不会回传至界面，也不会写入日志与操作记录。获取公开价格仅下载公开价格表（经 GitHub 加速镜像），不发送任何用户数据。";
const PV_TITLE_TIP = "配置服务商、API Key（本机 Ollama 除外）与模型后启用。未配置时 MineDeck 不连接任何 AI 服务，也不下载价格数据。预设仅为配置模板，不代表推荐。";
const QUOTA_HEAD_TIP = "三项功能共用左侧配置的服务商与 API Key，每日额度分别计算。按功能设置每日 token 上限（仅计入输入与输出，缓存不计入），超额后该功能暂停至次日 0 点。留空或填 0 表示不限。";
const PRICE_HEAD_TIP = "仅供参考：按公开价格或自填单价估算，不做汇率换算（人民币与美元分别合计）；未匹配到价格时仅显示 token 用量。";
const ASST_HEAD_TIP = "AI 助手会先查询日志与配置再作答；涉及修改操作时会先弹出确认卡片，经确认后执行。";
// Linux 无界面版（作者 12-16 定）：接入的是同一台服务器上的 AI 工具；脱敏换的是用户名和主机名（不是 Windows 用户名、计算机名）
const MCP_HEAD_TIP = () => (env.isLinux
  ? "允许同一台服务器上的 AI 工具通过 MCP 接入 MineDeck：可直接查询服务器、日志与配置；涉及修改操作时将在 MineDeck 中弹出确认卡片，确认后执行。默认关闭，仅接受这台服务器上的连接。\n"
    + "发送至外部 AI 的内容会先脱敏：路径中的用户名与程序文件夹、局域网 IP、主机名及 API Key 均会被替换，玩家名保留。删除服务器与修改设置不会开放给外部 AI。访问令牌仅供这台服务器上的程序使用，请勿泄露。"
  : "允许本机其他 AI 工具（Claude Desktop、Cherry Studio、Cursor、VS Code）通过 MCP 接入 MineDeck：可直接查询服务器、日志与配置；涉及修改操作时将在 MineDeck 中弹出确认卡片，确认后执行。默认关闭，仅接受本机连接。\n"
    + "发送至外部 AI 的内容会先脱敏：路径中的 Windows 用户名与程序文件夹、局域网 IP、计算机名及 API Key 均会被替换，玩家名保留。删除服务器与修改设置不会开放给外部 AI。访问令牌仅供本机程序使用，请勿泄露。");

// B6-05：读取本机其他文件（后端值为 ask / always / never）
const READ_OPTS = [
  { value: "ask", label: "每次询问", tip: "每次读取前在对话中询问，可选择允许本次、总是允许或拒绝" },
  { value: "always", label: "总是允许", tip: "AI 读取本机文件时不再询问；存放密钥与密码的文件（MineDeck 的密钥文件、.ssh、浏览器配置、密码库等）始终不读取" },
  { value: "never", label: "不允许", tip: "AI 不读取 MineDeck 文件夹以外的文件，需要时会在回答中说明" },
];
const READ_TIP = "AI 回答时需要读取 MineDeck 文件夹以外的文件（如客户端日志）时如何处理。MineDeck 文件夹里的服务器日志与配置不受此项限制；读取的内容发送前同样会替换 Windows 用户名、局域网 IP、API Key 与令牌。\n"
  + "仅对在本机使用的 AI 助手生效：从手机等局域网设备使用时，以及外部 AI（MCP），均不能读取本机其他文件。";
const READ_ALWAYS_BODY = "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外）。可在此处改回「每次询问」。";

const Q_BAD = ["需大于等于 0", "请填写不小于 0 的数值（单位：万 token）"];

function makeIcon(name, cls = "") {
  const w = h("span", { html: icon(name, cls) });
  return w.firstElementChild;
}

function hostOf(u) {
  try { return new URL(String(u || "").trim()).hostname.toLowerCase(); } catch { return ""; }
}

function siteOf(u) {
  try {
    const x = new URL(String(u || "").trim());
    return /^https?:$/.test(x.protocol) ? x.origin : "";
  } catch { return ""; }
}

function sameUrl(a, b) {
  return String(a || "").trim().replace(/\/+$/, "") === String(b || "").trim().replace(/\/+$/, "");
}

function badBaseUrl(u) {
  const s = String(u || "").trim();
  const m = /^https?:\/\/([^/?#]*)/i.exec(s);
  if (!m || !m[1]) return "接口地址需以 http:// 或 https:// 开头";
  if (m[1].includes("@")) return "接口地址不能包含账号密码、问号或井号";
  const pm = /:(\d+)$/.exec(m[1]);
  if (pm && Number(pm[1]) > 65535) return "接口地址端口无效";
  try {
    const x = new URL(s);
    if (!/^https?:$/.test(x.protocol) || !x.host) return "接口地址需以 http:// 或 https:// 开头";
    if (x.username || x.password || x.search || x.hash) return "接口地址不能包含账号密码、问号或井号";
  } catch {
    return "接口地址需以 http:// 或 https:// 开头";
  }
  return "";
}

function fmtTokens(n) {
  const v = Number(n) || 0;
  return v >= 10000 ? `${Math.round(v / 1000) / 10} 万` : v.toLocaleString("en-US");
}

function fmtMoney(amount, cur) {
  const a = Number(amount) || 0;
  const sym = cur === "CNY" ? "¥" : "$";
  return sym + (a > 0 && a < 0.01 ? a.toFixed(4) : a.toFixed(2));
}

function fmtCost(cost) {
  if (!cost || typeof cost !== "object") return "";
  const parts = ["USD", "CNY"].filter(c => Number(cost[c]) > 0).map(c => fmtMoney(cost[c], c));
  return parts.length ? "约 " + parts.join(" + ") : "";
}

function fmtUnitPrice(x, cur) {
  const sym = cur === "CNY" ? "¥" : "$";
  return sym + String(Math.round((Number(x) || 0) * 10000) / 10000);
}

function priceLineText(p) {
  const base = `输入 ${fmtUnitPrice(p.input, p.currency)} · 输出 ${fmtUnitPrice(p.output, p.currency)}`;
  return p.cacheRead != null ? `${base} · 缓存命中 ${fmtUnitPrice(p.cacheRead, p.currency)}` : base;
}

function quotaErr(raw) {
  const s = String(raw || "").trim();
  if (!s) return null;
  const n = Number(s);
  return !(n >= 0) || n > 1e8 ? Q_BAD : null;
}

function snipLabel(s) {
  const name = String(s.name || "");
  if (/（(HTTP|stdio)）$/.test(name)) return name;
  return name + (s.transport === "stdio" ? "（stdio）" : "（HTTP）");
}

export function mount(ctx) {
  let alive = true;
  const st = {
    local: appInfo.value ? appInfo.value.local !== false : true,
    canManage: appInfo.value ? (appInfo.value.canManage ?? appInfo.value.local) !== false : true,
    headless: Boolean(appInfo.value?.headless || appInfo.value?.platform === "linux"),
    presets: [],
    rev: "",
    saved: { preset: "", protocol: "openai", baseUrl: "", model: "", auth: "", echo: "auto", effort: "" },
    cur: { preset: "", protocol: "openai", baseUrl: "", model: "", auth: "", echo: "auto", effort: "", key: "" },
    keySet: false,
    keyBroken: false,
    enabled: false,
    missing: "",
    testing: false,
    testResult: null,
    modelsCache: new Map(),
    quota: { assistant: "", gamechat: "", companion: "" },
    quotaDraft: {},
    today: {},
    month: {},
    priceNeeded: false,
    pricesMeta: { source: "LiteLLM 公开价格", updated: "", count: 0 },
    modelPrice: null,
    customPrices: [],
    priceBusy: false,
    lanAssistant: false,
    readFiles: "ask",
    sessionCount: 0,
    mcp: { enabled: false, local: true, url: "", tokenSet: false, clients: [] },
  };
  let modelPop = null; // 开着的模型列表浮层：{ el, anchor, src, cleanup }
  let modelsSeq = 0; // 第几次拉模型列表
  let providerSeq = 0; // 保存的配置换过后，旧测试即使迟到也不能覆盖当前结论

  const presetOf = id => st.presets.find(p => p.id === (id ?? st.cur.preset)) || null;
  const isCustom = () => st.cur.preset === "custom";

  function protoOf(f) {
    const p = presetOf(f.preset);
    if (!p) return f.protocol || "openai";
    if (p.id === "custom") return f.protocol || "openai";
    const alt = (p.altUrls || []).find(a => a.protocol && sameUrl(a.url, f.baseUrl));
    return alt ? alt.protocol : (p.protocol || "openai");
  }

  function authOf(f) {
    if (f.preset === "custom") return f.auth || "";
    const p = presetOf(f.preset);
    return (p && p.auth) || "";
  }

  function echoOf(f) {
    if (f.preset === "custom") return f.echo || "auto";
    const p = presetOf(f.preset);
    return (p && p.echo) || "auto";
  }

  // 换了服务商或网站，又没填新 Key：保存会清掉旧 Key，要先问；换到不用 Key 的服务商（Ollama）也一样。
  // 读不出来的也算有旧 Key：钥匙串锁着时后端只说「解不开」，用户解了锁、没刷新这一页再点保存，那把其实还是好的。
  function dropsOldKey() {
    return (st.keySet || st.keyBroken) && keyGone() && !st.cur.key.trim();
  }

  function keyGone() {
    if (!st.saved.preset) return false;
    return st.cur.preset !== st.saved.preset || !siteOf(st.cur.baseUrl) || siteOf(st.cur.baseUrl) !== siteOf(st.saved.baseUrl);
  }

  function keyWarnText() {
    const p = presetOf();
    const k = st.cur.key.trim();
    if (!p || !Array.isArray(p.keyHints) || !k) return "";
    let best = null;
    let bestLen = 0;
    for (const hItem of p.keyHints) {
      for (const px of hItem.prefixes || []) {
        if (k.startsWith(px) && px.length > bestLen) {
          best = hItem;
          bestLen = px.length;
        }
      }
    }
    const hst = hostOf(st.cur.baseUrl);
    return best && hst && !(best.hosts || []).includes(hst) ? (best.note || "") : "";
  }

  function modOf(k) {
    const c = st.cur;
    const s = st.saved;
    if (k === "key") return !!c.key.trim();
    if (k === "protocol") return isCustom() && s.preset === "custom" && (c.protocol || "openai") !== (s.protocol || "openai");
    if (k === "auth") return isCustom() && (c.auth || "") !== (s.auth || "");
    if (k === "echo") return isCustom() && (c.echo || "auto") !== (s.echo || "auto");
    if (k === "effort") return protoOf(c) === "anthropic" && (c.effort || "") !== (s.effort || "");
    return String(c[k] || "").trim() !== String(s[k] || "").trim();
  }

  const PV_FIELDS = ["preset", "model", "baseUrl", "key", "protocol", "auth", "echo", "effort"];
  const dirtyProviderCount = () => PV_FIELDS.filter(modOf).length;
  const quotaRuns = new Map(); // 正在存的那几项：id → 那一次的结果。同一项排着队存，正在存的也算没保存
  const dirtyQuotaIds = () => FEATS.map(f => f.id).filter(id => quotaRuns.has(id) || (st.quotaDraft[id] !== undefined && st.quotaDraft[id] !== st.quota[id]));

  // =========================================================================
  // 左栏：AI 服务商表单 + 测试连接 + 保存条
  // =========================================================================
  const statSlot = h("span", { class: "sai-stat" });
  const offBtn = h("button", {
    type: "button",
    class: "sai-hb",
    "data-sai": "off",
    "aria-label": "停用 AI",
    html: icon("power"),
  });
  const pvHead = h("div", { class: "sai-hd" },
    h("span", { class: "sai-t", "data-tip": PV_TITLE_TIP, text: "AI 服务商" }),
    statSlot,
    h("span", { class: "sai-sp" }),
    h("span", { class: "sai-hi", "data-tip": PRIVACY_TIP, html: icon("lock") }),
    offBtn,
  );

  function buildFieldShell(k, label, ctrl, span2 = false) {
    const lblSpan = h("span", { class: "sai-lt", text: label });
    const el = h("div", { class: "sai-f" + (span2 ? " is-span" : ""), "data-k": k },
      h("div", { class: "sai-lb" }, lblSpan, h("i", { class: "sai-dot", "aria-hidden": "true" })),
      ctrl,
    );
    return { el, lblSpan };
  }

  // 服务商下拉
  const presetSel = createSelect({
    options: [],
    value: "",
    placeholder: "未选择",
    label: "AI 服务商",
    onChange: id => pickPreset(id),
  });
  const fPreset = buildFieldShell("preset", "服务商", presetSel.el);

  // 模型输入框 + 拉取列表浮层按钮
  const modelIn = h("input", {
    type: "text",
    "data-in": "model",
    placeholder: "模型名",
    spellcheck: "false",
    autocomplete: "off",
    "aria-label": "模型",
  });
  const modelsBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sai": "models",
    "aria-label": "模型列表",
    "aria-haspopup": "listbox",
    "data-tip": "模型列表",
    html: icon("chevronDown"),
  });
  const modelBox = h("label", { class: "sai-in is-mono" }, modelIn, modelsBtn);
  const fModel = buildFieldShell("model", "模型", modelBox);

  // 接口地址 + 可选地址菜单
  const urlIn = h("input", {
    type: "text",
    "data-in": "baseUrl",
    placeholder: "https://…",
    spellcheck: "false",
    autocomplete: "off",
    "aria-label": "接口地址",
  });
  const altsBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sai": "alts",
    "aria-label": "切换可选地址",
    "aria-haspopup": "menu",
    "data-tip": "切换可选地址",
    hidden: true,
    html: icon("chevronDown"),
  });
  const urlBox = h("label", { class: "sai-in is-mono" }, urlIn, altsBtn);
  const urlErrEl = h("div", { class: "sai-ferr", hidden: true });
  const fUrl = buildFieldShell("baseUrl", "接口地址", urlBox, true);
  fUrl.el.append(urlErrEl);

  function setUrlErr(msg) {
    urlBox.classList.toggle("is-bad", !!msg);
    urlErrEl.textContent = msg || "";
    urlErrEl.hidden = !msg;
  }

  // API Key + 前缀警告 + 清除按钮
  const keyIn = h("input", {
    type: "password",
    "data-in": "key",
    placeholder: "粘贴 API Key",
    spellcheck: "false",
    autocomplete: "off",
    "aria-label": "API Key",
  });
  const keyWarnEl = h("span", { class: "sai-kw", hidden: true, html: icon("warn") });
  const clearKeyBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sai": "clearkey",
    "aria-label": "清除 API Key",
    "data-tip": "清除 API Key",
    hidden: true,
    html: icon("trash"),
  });
  const keyBox = h("label", { class: "sai-in is-mono" }, keyIn, keyWarnEl, clearKeyBtn);
  const fKey = buildFieldShell("key", "API Key", keyBox, true);

  // 协议 / 鉴权 / 思考回传 / 思考深度
  const protoSeg = createSeg({
    options: PROTOS,
    value: "openai",
    label: "协议",
    onChange: v => {
      st.cur.protocol = v;
      paintForm();
      paintBar();
    },
  });
  const fProto = buildFieldShell("protocol", "协议", protoSeg.el);

  const authSel = createSelect({
    options: AUTHS,
    value: "",
    label: "鉴权",
    onChange: v => {
      st.cur.auth = v;
      paintForm();
      paintBar();
    },
  });
  const fAuth = buildFieldShell("auth", "鉴权", authSel.el);

  const echoSeg = createSeg({
    options: ECHOS,
    value: "auto",
    label: "思考回传",
    onChange: v => {
      st.cur.echo = v;
      paintForm();
      paintBar();
    },
  });
  const fEcho = buildFieldShell("echo", "思考回传", echoSeg.el);

  const effortSel = createSelect({
    options: EFFORTS,
    value: "",
    label: "思考深度",
    align: "right",
    onChange: v => {
      st.cur.effort = v;
      paintForm();
      paintBar();
    },
  });
  const fEffort = buildFieldShell("effort", "思考深度", effortSel.el);

  const formGrid = h("div", { class: "sai-grid" },
    fPreset.el, fModel.el, fUrl.el, fKey.el, fProto.el, fAuth.el, fEcho.el, fEffort.el,
  );

  // 测试连接条
  const testBtn = h("button", {
    type: "button",
    class: "k-btn",
    "data-sai": "test",
  }, makeIcon("bolt"), "测试连接");
  const testResultEl = h("div", { class: "sai-tr", "aria-live": "polite" });
  const testBar = h("div", { class: "sai-test" }, testBtn, testResultEl);

  const pvCol = h("section", { class: "sai-col sai-pv", "aria-label": "AI 服务商" },
    pvHead,
    formGrid,
    testBar,
  );

  // 保存条（ctx 传 null，由本页统一注册含额度的 ctx.guard）
  const savebar = createSavebar({
    ctx: null,
    dirty: () => dirtyProviderCount(),
    why: () => {
      if (!st.canManage) return LOCAL_ONLY();
      if (!st.cur.preset) return "请先选择服务商";
      const bad = badBaseUrl(st.cur.baseUrl);
      if (bad) return bad;
      return "";
    },
    check: () => validateProviderForm(),
    save: () => saveProvider(),
    discard: () => discardProvider(),
  });
  const barSlot = h("div", { class: "sai-bar-slot" }, savebar.el);

  // =========================================================================
  // 右栏：每日额度、费用估算、AI 助手、MCP 接口
  // =========================================================================
  // 1. 每日额度
  const quotaRefs = new Map();
  const quotaTickTimers = new Map();

  function untickQuota(id) {
    const t = quotaTickTimers.get(id);
    if (!t) return;
    clearTimeout(t);
    quotaTickTimers.delete(id);
    const ref = quotaRefs.get(id);
    if (ref) {
      ref.saveBtn.classList.remove("is-done");
      ref.saveBtn.innerHTML = icon("save");
    }
  }

  function tickQuota(id) {
    untickQuota(id);
    const ref = quotaRefs.get(id);
    if (!ref) return;
    ref.saveBtn.classList.add("is-done");
    ref.saveBtn.innerHTML = icon("check");
    quotaTickTimers.set(id, setTimeout(() => {
      quotaTickTimers.delete(id);
      if (!ref.saveBtn.isConnected) return;
      ref.saveBtn.classList.remove("is-done");
      ref.saveBtn.innerHTML = icon("save");
      paintQuotaRow(id);
    }, CHECK_MS));
  }

  function buildQuotaRow(feat) {
    const useSpan = h("span", { class: "sai-use" });
    const inp = h("input", {
      type: "text",
      "data-in": "q",
      "data-q": feat.id,
      placeholder: "不限",
      inputmode: "decimal",
      autocomplete: "off",
      "aria-label": `${feat.name} 每日额度（万 token）`,
    });
    const msgSpan = h("span", { class: "sai-msg" });
    const saveBtn = h("button", {
      type: "button",
      class: "k-btn-ico sai-qsave",
      "data-sai": "q",
      "data-q": feat.id,
      "aria-label": `保存${feat.name}每日额度`,
      html: icon("save"),
    });
    const box = h("label", { class: "sai-in" }, inp, h("span", { class: "sai-unit", text: "万 token / 天" }), msgSpan, saveBtn);
    const row = h("div", { class: "sai-f", "data-q": feat.id },
      h("div", { class: "sai-lb" }, h("span", { class: "sai-lt", "data-tip": feat.tip, text: feat.name }), useSpan),
      box,
    );

    inp.addEventListener("input", () => {
      st.quotaDraft[feat.id] = inp.value;
      untickQuota(feat.id);
      paintQuotaRow(feat.id);
    });
    inp.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.isComposing) {
        e.preventDefault();
        ctx.run(() => saveQuota(feat.id));
      }
    });
    saveBtn.addEventListener("click", e => {
      e.preventDefault();
      ctx.run(() => saveQuota(feat.id));
    });

    quotaRefs.set(feat.id, { row, useSpan, inp, box, msgSpan, saveBtn });
    return row;
  }

  function paintQuotaRow(id) {
    const ref = quotaRefs.get(id);
    if (!ref) return;
    const tObj = (st.today && st.today[id]) || {};
    const mObj = (st.month && st.month[id]) || {};
    const tTok = fmtTokens(tObj.tokens);
    const mTok = fmtTokens(mObj.tokens);
    const tCost = fmtCost(tObj.cost);
    const mCost = fmtCost(mObj.cost);
    ref.useSpan.textContent = `今日 ${tTok} · 本月 ${mTok}`;
    setTip(ref.useSpan, `今日已用 ${tTok} token${tCost ? `（${tCost}）` : ""} · 本月 ${mTok} token${mCost ? `（${mCost}）` : ""}`);

    const val = st.quotaDraft[id] !== undefined ? st.quotaDraft[id] : st.quota[id];
    if (ref.inp.value !== val) ref.inp.value = val;
    ref.inp.disabled = !st.canManage;

    const dirty = st.quotaDraft[id] !== undefined && st.quotaDraft[id] !== st.quota[id];
    const err = quotaErr(val);
    ref.box.classList.toggle("is-dirty", dirty);
    ref.box.classList.toggle("is-bad", !!err);
    ref.msgSpan.textContent = err ? err[0] : "";
    setTip(ref.msgSpan, err ? err[1] : "");

    if (!st.canManage) {
      setIdle(ref.saveBtn, false);
      setHold(ref.saveBtn, LOCAL_ONLY());
    } else if (err) {
      setHold(ref.saveBtn, "");
      setIdle(ref.saveBtn, false);
      ref.saveBtn.setAttribute("aria-disabled", "true");
      setTip(ref.saveBtn, err[1]);
    } else if (!dirty && !quotaTickTimers.has(id)) {
      setHold(ref.saveBtn, "");
      setIdle(ref.saveBtn, true, "暂无修改");
    } else {
      setHold(ref.saveBtn, "");
      setIdle(ref.saveBtn, false);
      ref.saveBtn.removeAttribute("aria-disabled");
      setTip(ref.saveBtn, "保存");
    }
  }

  async function saveQuota(id) {
    while (quotaRuns.has(id)) await quotaRuns.get(id);
    const run = putQuota(id);
    quotaRuns.set(id, run);
    try { return await run; } finally { quotaRuns.delete(id); }
  }

  async function putQuota(id) {
    if (!st.canManage) return false;
    const ref = quotaRefs.get(id);
    if (!ref) return true;
    const dirty = st.quotaDraft[id] !== undefined && st.quotaDraft[id] !== st.quota[id];
    if (!dirty) return true;
    const raw = ref.inp.value.trim();
    const err = quotaErr(raw);
    if (err) {
      paintQuotaRow(id);
      shake(ref.box);
      ref.inp.focus();
      return false;
    }
    const wan = raw === "" ? 0 : Number(raw);
    const tokens = Math.round(wan * 10000);
    try {
      const data = await ctx.api.put("/api/ai/quota", { [id]: tokens });
      if (!alive) return true;
      const same = ref.inp.value.trim() === raw; // 途中又改了数的留着，仍算没保存、不打勾
      if (same) delete st.quotaDraft[id];
      ingestSettings(data);
      if (same) tickQuota(id);
      return true;
    } catch (e) {
      if (!isLeft(e)) toastErr("保存每日额度失败", e);
      return false;
    }
  }

  const quotaSec = h("div", { class: "sai-sec" },
    h("div", { class: "sai-sh" }, h("span", { "data-tip": QUOTA_HEAD_TIP, text: "每日额度" })),
    h("div", { class: "sai-qs" }, ...FEATS.map(buildQuotaRow)),
  );

  // 2. 费用估算
  const priceRefreshBtn = h("button", {
    type: "button",
    class: "sai-hb is-sm",
    "data-sai": "prices",
    "aria-label": "刷新价格数据",
    "data-tip": "刷新价格数据",
    html: icon("refresh"),
  });
  const priceSrcLine = h("div", { class: "sai-line" });
  const modelPriceLine = h("div", { class: "sai-line", hidden: true });
  const priceListEl = h("div", { class: "sai-pl" });
  const addPriceBtn = h("button", {
    type: "button",
    class: "sai-add",
    "data-sai": "addprice",
    "data-tip": "为指定模型设置每百万 token 单价（人民币或美元），优先级高于公开价格，也可用于补充未收录模型",
  }, makeIcon("plus"), "自填单价");

  const priceSec = h("div", { class: "sai-sec" },
    h("div", { class: "sai-sh" },
      h("span", { "data-tip": PRICE_HEAD_TIP, text: "费用估算" }),
      h("span", { class: "sai-sp" }),
      priceRefreshBtn,
    ),
    priceSrcLine,
    modelPriceLine,
    priceListEl,
    addPriceBtn,
  );

  // 3. AI 助手
  const lanAsstSw = createSwitch({
    label: "局域网可用 AI 助手",
    checked: false,
    tip: "允许局域网登录的设备（如手机）使用 AI 助手，与本机共用每日额度；确认卡片由对应设备用户自行确认。关闭后，局域网界面不显示 AI 助手入口。",
    onChange: next => ctx.run(() => saveLanAssistant(next)),
  });
  const readSeg = createSeg({
    options: READ_OPTS,
    value: "ask",
    label: "读取本机其他文件",
    onChange: (next, prev) => ctx.run(() => handleReadFilesChange(next, prev)),
  });
  const clearSessBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-chip k-btn-sdg",
    "data-sai": "sess",
    text: "清空",
  });
  const readFilesField = h("div", { class: "sai-f sai-rd", "data-read-files": "1", hidden: st.headless },
    h("div", { class: "sai-lb" }, h("span", { class: "sai-lt", "data-tip": READ_TIP, text: "读取本机其他文件" })),
    readSeg.el,
  );
  const asstSec = h("div", { class: "sai-sec" },
    h("div", { class: "sai-sh" }, h("span", { "data-tip": ASST_HEAD_TIP, text: "AI 助手" })),
    h("div", { class: "sai-sw-wrap" }, lanAsstSw.el),
    readFilesField,
    h("div", { class: "sai-kv" },
      h("span", { "data-tip": "本机保留最近 20 个会话记录；清空后无法恢复。", text: "会话记录" }),
      h("span", { class: "sai-sp" }),
      clearSessBtn,
    ),
  );

  // 4. MCP 接口
  const mcpSw = createSwitch({
    label: "开启 MCP 接口",
    checked: false,
    tip: "关闭时外部 AI 无法连接 MineDeck；开启时将自动生成访问令牌。",
    onChange: next => ctx.run(() => toggleMcp(next)),
  });
  const mcpUrlText = h("span", { class: "sai-mono" });
  const mcpCopyUrlBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sai": "copyurl",
    "aria-label": "复制 MCP 接口地址",
    "data-tip": "复制接口地址",
    html: icon("copy"),
    onclick: () => copyText(st.mcp.url || "", { trigger: mcpCopyUrlBtn }),
  });
  const mcpResetTokenBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-chip",
    "data-sai": "token",
    text: "重置令牌",
  });
  const mcpSnipsBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-chip",
    "data-sai": "snips",
    "aria-haspopup": "menu",
    "aria-expanded": "false",
  }, makeIcon("copy"), "复制配置…");
  const mcpClientsBox = h("div");
  // 这两句按平台说：平台晚到（登录前就装上了这一页）时 paintMcp 再按平台写一遍
  const mcpUrlTip = () => `HTTP 方式连接此地址；stdio 方式（${env.isLinux ? "minedeck -mcp" : "MineDeck.exe -mcp"}）不受端口变化影响。`;
  const mcpUrlLb = h("span", { "data-tip": mcpUrlTip(), text: "接口地址" });
  const mcpHeadLb = h("span", { "data-tip": MCP_HEAD_TIP(), text: "MCP 接口" });
  const mcpDetails = h("div", { class: "sai-mcp", hidden: true },
    h("div", { class: "sai-kv" },
      mcpUrlLb,
      h("span", { class: "sai-sp" }),
      mcpUrlText,
      mcpCopyUrlBtn,
    ),
    h("div", { class: "sai-kv" },
      h("span", { "data-tip": "已生成并加密存储于本机，仅在复制配置时附带。若令牌泄露请立即重置；重置后需更新 HTTP 客户端配置，stdio 方式无需修改。", text: "访问令牌" }),
      h("span", { class: "sai-sp" }),
      h("span", { class: "sai-mono is-faint", text: "********" }),
      mcpResetTokenBtn,
    ),
    h("div", { class: "sai-kv" },
      h("span", { "data-tip": "选择目标 AI 工具，复制配置片段并按说明粘贴至其 MCP 配置文件", text: "客户端配置" }),
      h("span", { class: "sai-sp" }),
      mcpSnipsBtn,
    ),
    mcpClientsBox,
  );
  const mcpSec = h("div", { class: "sai-sec" },
    h("div", { class: "sai-sh" }, mcpHeadLb),
    h("div", { class: "sai-sw-wrap" }, mcpSw.el),
    mcpDetails,
  );

  const rightList = h("div", { class: "sai-rlist" }, quotaSec, priceSec, asstSec, mcpSec);
  const rightLw = h("div", { class: "sai-lw" }, rightList);
  const rightCol = h("section", { class: "sai-col sai-rt", "aria-label": "额度、费用、AI 助手、MCP 接口" }, rightLw);

  const root = h("div", { class: "sai" }, pvCol, barSlot, rightCol);
  ctx.el.replaceChildren(root);
  const rightScroll = attachVScroll(rightList, { fade: true });

  // =========================================================================
  // 渲染同步
  // =========================================================================
  function paintStat() {
    const pill = st.enabled
      ? h("span", { class: "sai-pill-st is-ok" }, h("i"), "已启用")
      : h("span", { class: "sai-pill-st is-warn" }, h("i"), st.missing ? `未启用 · 缺少：${st.missing}` : "未启用");
    statSlot.replaceChildren(pill);

    if (!st.canManage) {
      setIdle(offBtn, false);
      setHold(offBtn, LOCAL_ONLY());
    } else if (!st.saved.preset) {
      setHold(offBtn, "");
      setIdle(offBtn, true, "尚未配置 AI");
    } else {
      setHold(offBtn, "");
      setIdle(offBtn, false);
      setTip(offBtn, "停用 AI：清除服务商配置与 API Key；用量记录、每日额度与自填单价将保留。");
    }
  }

  function paintForm() {
    // 模型列表开着时服务商、地址、协议、Key 变了：列的、正在拉的都不是现在这一家的了
    if (modelPop && modelPop.src !== modelsSrc()) closeModelsPop();
    const p = presetOf();
    const custom = isCustom();
    const effProto = protoOf(st.cur);
    const keepKey = st.keySet && !keyGone();

    presetSel.setOptions(st.presets.map(x => ({ value: x.id, label: x.name })));
    presetSel.setValue(st.cur.preset, { silent: true });
    presetSel.setDisabled(!st.canManage, st.canManage ? "" : LOCAL_ONLY());
    setTip(fPreset.lblSpan, p ? (p.note || "预设仅为配置模板，不代表推荐") : "请选择 AI 服务商；预设仅为配置模板，不代表推荐");

    if (modelIn.value !== st.cur.model) modelIn.value = st.cur.model;
    modelIn.disabled = !st.canManage;
    if (!st.canManage) setHold(modelsBtn, LOCAL_ONLY());
    else { setHold(modelsBtn, ""); setTip(modelsBtn, "模型列表"); }

    if (urlIn.value !== st.cur.baseUrl) urlIn.value = st.cur.baseUrl;
    urlIn.disabled = !st.canManage;
    altsBtn.hidden = !(p && Array.isArray(p.altUrls) && p.altUrls.length > 0);
    setTip(fUrl.lblSpan, p && p.id !== "custom" ? `预设地址：${p.baseUrl}` : "填写任意 OpenAI 兼容接口地址，或 Claude 协议中转地址");

    const noKey = !!(p && p.noKey);
    keyIn.disabled = !st.canManage || noKey;
    if (noKey && st.cur.key) {
      st.cur.key = "";
      keyIn.value = "";
    }
    keyIn.placeholder = noKey ? "无需 API Key" : st.keyBroken && !keyGone() ? "旧 Key 无法解密，请重新填写" : keepKey ? "已设置（留空不修改）" : "粘贴 API Key";
    clearKeyBtn.hidden = !keepKey && !(st.keyBroken && !keyGone());
    if (!st.canManage) setHold(clearKeyBtn, LOCAL_ONLY());
    else { setHold(clearKeyBtn, ""); setTip(clearKeyBtn, "清除 API Key"); }

    const kw = keyWarnText();
    keyWarnEl.hidden = !kw;
    setTip(keyWarnEl, kw);
    setTip(fKey.lblSpan, noKey ? "本机模型无需 API Key" : (env.isLinux ? "加密保存，换机器或 secret.key 丢失后需要重填" : "加密存储于本机，更换电脑或 Windows 用户后需重新填写") + (custom ? "。注意：中转服务商可查看全部对话内容与 API Key" : ""));

    // 协议 / 鉴权 / 思考回传 / 思考深度
    protoSeg.setValue(effProto, { silent: true, animate: false });
    protoSeg.setDisabled(!st.canManage || !custom);
    const protoOff = !custom ? (p ? "仅「自定义」服务商可修改，预设已自动匹配协议" : "请先选择服务商") : "";
    fProto.el.classList.toggle("is-off", !!protoOff);
    setTip(fProto.el, protoOff);
    setTip(fProto.lblSpan, protoOff ? "" : "自定义接口使用的协议类型");

    authSel.setValue(authOf(st.cur), { silent: true });
    authSel.setDisabled(!st.canManage || !custom, !st.canManage ? LOCAL_ONLY() : "");
    const authOff = !custom ? (p ? "仅「自定义」服务商可修改" : "请先选择服务商") : "";
    const authTip = effProto === "anthropic"
      ? "指定 API Key 所在的请求头。默认发送 x-api-key，中转地址会额外附加 Authorization: Bearer。"
      : "指定 API Key 所在的请求头。默认发送 Authorization: Bearer；部分服务商（如小米 MiMo）同时支持 api-key。";
    fAuth.el.classList.toggle("is-off", !!authOff);
    setTip(fAuth.el, authOff);
    setTip(fAuth.lblSpan, authOff ? "" : authTip);

    echoSeg.setValue(echoOf(st.cur), { silent: true, animate: false });
    echoSeg.setDisabled(!st.canManage || !custom);
    const echoOff = !custom ? (p ? "仅「自定义」服务商可修改" : "请先选择服务商") : "";
    fEcho.el.classList.toggle("is-off", !!echoOff);
    setTip(fEcho.el, echoOff);
    setTip(fEcho.lblSpan, echoOff ? "" : (ECHO_TIP[echoOf(st.cur)] || ECHO_TIP.auto));

    effortSel.setValue(st.cur.effort || "", { silent: true });
    const effortOn = effProto === "anthropic";
    effortSel.setDisabled(!st.canManage || !effortOn, !st.canManage ? LOCAL_ONLY() : "");
    const effortTip = "仅对 Claude 协议生效；深度越高响应越慢、消耗越高（claude-opus-5-5 默认为「中」）";
    const effortOff = !effortOn ? effortTip : "";
    fEffort.el.classList.toggle("is-off", !!effortOff);
    setTip(fEffort.el, effortOff);
    setTip(fEffort.lblSpan, effortOff ? "" : effortTip);

    const fieldMap = {
      preset: fPreset.el,
      model: fModel.el,
      baseUrl: fUrl.el,
      key: fKey.el,
      protocol: fProto.el,
      auth: fAuth.el,
      echo: fEcho.el,
      effort: fEffort.el,
    };
    for (const k of PV_FIELDS) {
      fieldMap[k].classList.toggle("is-mod", modOf(k));
    }
  }

  function paintTest() {
    const dirty = dirtyProviderCount();
    if (st.testing) {
      setHold(testBtn, "");
      setIdle(testBtn, true, "测试中…");
      testBtn.replaceChildren(makeIcon("spinner", "k-spin"), "测试连接");
      testResultEl.replaceChildren(h("span", { class: "sai-tf", text: "测试中…" }));
      return;
    }
    testBtn.replaceChildren(makeIcon("bolt"), "测试连接");
    if (!st.canManage) {
      setIdle(testBtn, false);
      setHold(testBtn, LOCAL_ONLY());
    } else if (!st.enabled) {
      setIdle(testBtn, false);
      setHold(testBtn, "请先填写并保存服务商、API Key 与模型");
    } else if (dirty > 0) {
      setIdle(testBtn, false);
      setHold(testBtn, "请先保存服务商修改，再测试连接");
    } else {
      setHold(testBtn, "");
      setIdle(testBtn, false);
      setTip(testBtn, "按已保存的配置发送轻量测试请求，检测延迟及工具调用能力（消耗少量 token，不计入每日额度）");
    }

    const capability = {
      multi: "支持连续调用工具",
      single: "能调用工具，交回结果后第二轮失败",
      none: "不支持工具调用，只能提供建议",
    };
    if (dirty || !st.enabled) {
      testResultEl.replaceChildren();
    } else if (!st.testResult) {
      testResultEl.textContent = capability[st.toolCapability] || "";
    } else if (st.testResult.ok) {
      const r = st.testResult;
      const totTok = (r.usage && ((Number(r.usage.input) || 0) + (Number(r.usage.output) || 0))) || 0;
      const parts = [
        "连接正常",
        r.latencyMs ? `首次响应 ${Number(r.latencyMs).toLocaleString("en-US")} ms` : "",
        capability[r.toolCapability] || (r.tools === "yes" ? "支持工具调用" : r.tools === "no" ? "不支持工具调用" : "工具能力未确认"),
        totTok ? `消耗 ${totTok.toLocaleString("en-US")} token` : "",
      ].filter(Boolean);
      const costStr = r.cost && r.cost.source === "local"
        ? "（本机不计费）"
        : r.cost && r.cost.amount > 0
          ? `（约 ${fmtMoney(r.cost.amount, r.cost.currency || "USD")}）`
          : "";
      testResultEl.replaceChildren(
        h("span", { class: "sai-tok" }, makeIcon("check"), parts.join(" · ") + costStr),
      );
    } else {
      const label = capability[st.testResult.toolCapability];
      const msg = (label ? label + "。 " : "") + (st.testResult.hint || st.testResult.error || "连接测试失败");
      testResultEl.replaceChildren(
        h("span", { class: "sai-terr", "data-tip": st.testResult.error || msg, text: msg }),
      );
    }
  }

  const clearNote = h("span", { text: "保存将清除旧 API Key" });

  function paintBar() {
    savebar.update();
    const p = presetOf();
    const willClear = dropsOldKey() && !!st.cur.preset;
    if (willClear) {
      // 换着选服务商时字不变、提示会变：同一个元素只换提示，不重画
      setTip(clearNote, st.cur.preset === st.saved.preset
        ? "接口地址已切换至其他域名：保存后原有 API Key 将被清除（不会发送至新地址），需重新填写。"
        : p && p.noKey
          ? "已更换服务商：保存后原有 API Key 将被清除（不会发送至新地址），换回原服务商时需重新填写。"
          : "已更换服务商：保存后原有 API Key 将被清除（不会发送至新地址），需重新填写；也可先在上方填入新 API Key 后保存。");
      savebar.setNote([makeIcon("warn"), clearNote], "clear-key");
    } else {
      savebar.setNote("", "none");
    }
    paintTest();
  }

  function paintPrices() {
    const p = presetOf(st.saved.preset);
    const need = st.priceNeeded || (!!p && !p.local && st.enabled);
    const srcText = !need
      ? (p && p.local ? "本机模型不计费，不下载公开价格" : "配置付费服务商后自动下载公开价格（仅配置 Ollama 时不下载）")
      : st.priceBusy
        ? "正在下载公开价格…"
        : st.pricesMeta.updated
          ? `公开价格 · ${st.pricesMeta.updated} 更新 · ${(st.pricesMeta.count || 0).toLocaleString("en-US")} 个模型`
          : "公开价格尚未下载，点击右侧按钮刷新";
    priceSrcLine.replaceChildren(h("span", { "data-tip": need ? "按公开价格估算，每 7 天自动刷新一次" : "", text: srcText }));

    const ico = priceRefreshBtn.querySelector(".ico");
    if (ico) ico.classList.toggle("k-spin", st.priceBusy);
    if (!st.canManage) {
      setIdle(priceRefreshBtn, false);
      setHold(priceRefreshBtn, LOCAL_ONLY());
    } else if (!need || st.priceBusy) {
      setHold(priceRefreshBtn, "");
      setIdle(priceRefreshBtn, true, st.priceBusy ? "正在刷新…" : "当前无需下载公开价格");
    } else {
      setHold(priceRefreshBtn, "");
      setIdle(priceRefreshBtn, false);
      setTip(priceRefreshBtn, "刷新价格数据");
    }

    const curModel = st.saved.model;
    const hasCustom = st.customPrices.some(c => c.model === curModel);
    let mpText = "";
    if (st.saved.preset && curModel && !hasCustom) {
      const mp = st.modelPrice;
      if (mp && mp.local) mpText = "当前模型：本机模型，不计费";
      else if (mp && mp.found) mpText = `当前模型公开价：${priceLineText(mp)}`;
      else mpText = `未找到 ${curModel} 的公开价格，仅统计 token 用量，可在下方自填单价`;
    }
    modelPriceLine.hidden = !mpText;
    modelPriceLine.replaceChildren(...(mpText ? [h("span", { text: mpText })] : []));

    priceListEl.replaceChildren(...st.customPrices.map(c => {
      const delBtn = h("button", {
        type: "button",
        class: "sai-px",
        "data-sai": "delprice",
        "aria-label": `删除 ${c.model} 的自填单价`,
        "data-tip": "删除",
        html: icon("x"),
        onclick: () => ctx.run(() => deleteCustomPrice(c.model, row)),
      });
      if (!st.canManage) setHold(delBtn, LOCAL_ONLY());
      const row = h("div", {
        class: "sai-pr" + (c.model === curModel ? " is-cur" : ""),
        "data-m": c.model,
        "data-tip": `${priceLineText(c)}（每百万 token）`,
      },
        h("span", { class: "sai-pm", text: c.model }),
        h("span", { class: "sai-ptag", text: "当前" }),
        h("span", { class: "sai-pp", text: priceLineText(c) }),
        delBtn,
      );
      return row;
    }));

    if (!st.canManage) setHold(addPriceBtn, LOCAL_ONLY());
    else { setHold(addPriceBtn, ""); setTip(addPriceBtn, "为指定模型设置每百万 token 单价（人民币或美元），优先级高于公开价格，也可用于补充未收录模型"); }
    rightScroll.paint();
  }

  function paintAssistant() {
    lanAsstSw.setChecked(st.lanAssistant, { silent: true });
    lanAsstSw.setDisabled(!st.canManage, st.canManage ? "" : LOCAL_ONLY());

    readFilesField.hidden = st.headless;
    readSeg.setValue(st.readFiles, { silent: true, animate: false });
    readSeg.setDisabled(!st.local);

    if (!st.canManage) {
      setIdle(clearSessBtn, false);
      setHold(clearSessBtn, LOCAL_ONLY());
    } else if (st.sessionCount <= 0) {
      setHold(clearSessBtn, "");
      setIdle(clearSessBtn, true, "暂无会话记录");
    } else {
      setHold(clearSessBtn, "");
      setIdle(clearSessBtn, false);
      setTip(clearSessBtn, `清空全部 ${st.sessionCount} 个会话记录`);
    }
  }

  function fmtMcpAgo(t) {
    if (!t) return "";
    const d = new Date(t);
    if (Number.isNaN(d.getTime())) return String(t);
    const s = Math.round((Date.now() - d.getTime()) / 1000);
    if (s < 60) return "刚刚";
    if (s < 3600) return `${Math.floor(s / 60)} 分钟前`;
    const p = n => String(n).padStart(2, "0");
    const hm = `${p(d.getHours())}:${p(d.getMinutes())}`;
    return d.toDateString() === new Date().toDateString() ? hm : `${p(d.getMonth() + 1)}-${p(d.getDate())} ${hm}`;
  }

  function paintMcp() {
    const m = st.mcp;
    const canEdit = st.local && m.local !== false;
    setTip(mcpUrlLb, mcpUrlTip());
    setTip(mcpHeadLb, MCP_HEAD_TIP());
    mcpSw.setChecked(!!m.enabled, { silent: true });
    mcpSw.setDisabled(!canEdit, canEdit ? "" : MCP_LOCAL_ONLY());
    mcpSw.setTip(m.enabled ? "已开启。写操作与危险操作需在 MineDeck 中确认后执行。" : "关闭时外部 AI 无法连接 MineDeck；开启时将自动生成访问令牌。");

    mcpDetails.hidden = !m.enabled;
    mcpUrlText.textContent = m.url || "http://127.0.0.1:27333/mcp";
    if (!canEdit) {
      setHold(mcpResetTokenBtn, MCP_LOCAL_ONLY());
      setHold(mcpSnipsBtn, MCP_LOCAL_ONLY());
    } else {
      setHold(mcpResetTokenBtn, "");
      setHold(mcpSnipsBtn, "");
    }

    const clients = Array.isArray(m.clients) ? m.clients : [];
    if (clients.length) {
      mcpClientsBox.replaceChildren(
        h("div", { class: "sai-sub", text: "连接过的 AI 工具（本次启动以来）" }),
        ...clients.map(c => {
          const isStdio = c.transport === "stdio";
          const mode = isStdio ? "stdio" : "HTTP";
          const ago = fmtMcpAgo(c.last);
          const brief = [mode, c.calls ? `${c.calls} 次` : "", ago].filter(Boolean).join(" · ");
          const full = [c.name, mode, c.protocol ? `协议 ${c.protocol}` : "", c.calls ? `调用工具 ${c.calls} 次` : "", ago].filter(Boolean).join(" · ");
          return h("div", { class: "sai-cl", "data-tip": full },
            makeIcon(isStdio ? "monitor" : "globe"),
            h("span", { class: "sai-cn", text: c.name || "外部 AI" }),
            h("span", { class: "sai-cm", text: brief }),
          );
        }),
      );
    } else {
      mcpClientsBox.replaceChildren();
    }
    rightScroll.paint();
  }

  function paintAll() {
    paintStat();
    paintForm();
    paintBar();
    for (const f of FEATS) paintQuotaRow(f.id);
    paintPrices();
    paintAssistant();
    paintMcp();
  }

  // =========================================================================
  // 数据吸收
  // =========================================================================
  function ingestSettings(v, { resetDraft = false } = {}) {
    if (!v || typeof v !== "object") return;
    if (Array.isArray(v.presets) && v.presets.length) st.presets = v.presets;
    st.local = v.local !== false && (appInfo.value ? appInfo.value.local !== false : true);
    st.canManage = Boolean((v.canManage ?? appInfo.value?.canManage) ?? st.local);
    st.headless = Boolean(appInfo.value?.headless || appInfo.value?.platform === "linux");
    const pv = v.provider || {};
    if (st.rev !== (pv.rev || "") || st.keySet !== !!v.keySet) {
      providerSeq++;
      st.testResult = null;
      st.testing = false; // 还没回来的那次测的是旧配置：不等它，新配置马上能测
    }
    st.rev = pv.rev || "";
    st.toolCapability = pv.toolCapability || "";
    const wasClean = dirtyProviderCount() === 0;
    st.saved = {
      preset: pv.preset || "",
      protocol: pv.protocol || "openai",
      baseUrl: pv.baseUrl || "",
      model: pv.model || "",
      auth: pv.auth || "",
      echo: pv.echo || "auto",
      effort: pv.effort || "",
    };
    if (resetDraft || wasClean) {
      st.cur = { ...st.saved, key: "" };
      keyIn.value = "";
    }
    st.keySet = !!v.keySet;
    st.keyBroken = !!v.keyBroken;
    st.enabled = !!v.enabled;
    st.missing = v.missing || "";
    st.today = v.today || {};
    st.month = v.month || {};
    const q = v.quota || {};
    for (const f of FEATS) {
      st.quota[f.id] = Number(q[f.id]) > 0 ? String(Math.round((Number(q[f.id]) / 10000) * 10000) / 10000) : "";
    }
    st.priceNeeded = !!v.priceNeeded;
    if (v.prices) st.pricesMeta = v.prices;
    st.modelPrice = v.modelPrice || null;
    st.customPrices = Array.isArray(v.customPrices) ? v.customPrices : [];
    if ("lanAssistant" in v) st.lanAssistant = !!v.lanAssistant;
    if (typeof v.readFiles === "string" && ["ask", "always", "never"].includes(v.readFiles)) st.readFiles = v.readFiles;
    paintAll();
  }

  // =========================================================================
  // 服务商动作：选预设 / 校验 / 保存 / 放弃 / 停用 / 清 Key / 测试 / 拉模型
  // =========================================================================
  function pickPreset(id) {
    const p = presetOf(id);
    st.cur.preset = id;
    st.cur.baseUrl = id === "custom" ? (st.saved.preset === "custom" ? st.saved.baseUrl : "") : ((p && p.baseUrl) || "");
    st.cur.model = id === st.saved.preset ? st.saved.model : ((p && p.model) || "");
    if (id === "custom" && st.saved.preset !== "custom") {
      st.cur.protocol = "openai";
      st.cur.auth = "";
      st.cur.echo = "auto";
    }
    presetSel.setError(false);
    setUrlErr("");
    paintForm();
    paintBar();
  }

  function validateProviderForm() {
    if (!st.cur.preset) {
      presetSel.setError(true);
      shake(presetSel.el);
      presetSel.el.focus();
      return false;
    }
    const bad = badBaseUrl(st.cur.baseUrl);
    if (bad) {
      setUrlErr(bad);
      shake(urlBox);
      urlIn.focus();
      return false;
    }
    setUrlErr("");
    return true;
  }

  async function saveProvider() {
    if (!st.canManage) return false;
    if (!dirtyProviderCount()) return true;
    if (!validateProviderForm()) return false;

    const p = presetOf();
    const typedKey = st.cur.key.trim();
    if (dropsOldKey()) {
      closeModelsPop();
      closeMenu({ instant: true });
      const ans = await confirm({
        icon: "key",
        danger: true,
        title: "清除旧 API Key 并保存？",
        body: st.cur.preset === st.saved.preset
          ? "接口地址已切换至新域名，原有 API Key 不会发送至新地址，保存后将被清除。可先在上方输入新 API Key 后再保存。"
          : p && p.noKey
            ? `服务商已切换为「${p.name}」，无需 API Key。保存后原有 API Key 将被清除，换回原服务商时需重新填写。`
            : `服务商已切换为「${p ? p.name : st.cur.preset}」，原有 API Key 不会迁移，保存后将被清除。可先在上方输入新 API Key 后再保存。`,
        okText: "清除 API Key 并保存",
      });
      if (ans !== "ok" || !alive) return false;
    }

    const body = {
      preset: st.cur.preset,
      baseUrl: st.cur.baseUrl.trim(),
      model: st.cur.model.trim(),
      rev: st.rev,
    };
    if (isCustom()) {
      body.protocol = st.cur.protocol || "openai";
      body.auth = st.cur.auth || "";
      body.echo = st.cur.echo || "auto";
    }
    if (protoOf(st.cur) === "anthropic") {
      body.effort = st.cur.effort || "";
    }
    if (typedKey) body.key = typedKey;

    const sent = { ...st.cur };
    try {
      const data = await ctx.api.put("/api/ai/provider", body);
      if (!alive) return true;
      st.testResult = null;
      if (typedKey) { providerSeq++; st.testing = false; } // 只换了 Key 时版本号不变，在途的那次测的是旧 Key
      if (typedKey || !data.keySet) st.modelsCache.clear(); // 换了 Key、清了 Key：以前那个 Key 拉到的不算了
      const now = { ...st.cur };
      ingestSettings(data, { resetDraft: true });
      st.cur = keepEdits(now, sent, st.cur); // 途中又改的几项（含新填的 Key）留着，仍算没保存
      keyIn.value = st.cur.key;
      paintForm();
      paintBar();
      await appInfo.refresh().catch(() => {});
      return true;
    } catch (e) {
      if (!isLeft(e)) {
        if (e && e.status === 409) {
          const fresh = await ctx.api.get("/api/ai/settings").catch(() => null);
          if (fresh && alive) ingestSettings(fresh, { resetDraft: true });
        }
        toastErr("保存 AI 服务商设置失败", e);
      }
      return false;
    }
  }

  function discardProvider() {
    st.cur = { ...st.saved, key: "" };
    keyIn.value = "";
    presetSel.setError(false);
    setUrlErr("");
    paintForm();
    paintBar();
  }

  // 合并离开前未保存拦（服务商草稿 + 额度草稿）
  async function saveAll() {
    for (const id of dirtyQuotaIds()) {
      const ok = await saveQuota(id);
      if (!ok) return false;
    }
    if (savebar.dirty() > 0) return savebar.save();
    return true;
  }

  function discardAll() {
    discardProvider();
    st.quotaDraft = {};
    for (const f of FEATS) paintQuotaRow(f.id);
    paintBar();
  }

  ctx.guard({
    dirty: () => savebar.dirty() + dirtyQuotaIds().length,
    save: saveAll,
    discard: discardAll,
  });

  // ---- 模型列表搜索浮层 ----
  const modelsProto = () => (isCustom() ? (st.cur.protocol || "openai") : protoOf(st.cur));
  // 这份列表是照哪些设置拉的：缓存用它当键（不带 Key，见 fetchModels），开着的浮层拿它看还对不对得上
  const modelsKey = () => [st.cur.preset, st.cur.baseUrl.trim(), modelsProto(), isCustom() ? st.cur.auth || "" : ""].join("|");
  const modelsSrc = () => `${modelsKey()}|${st.cur.key.trim()}`;
  function closeModelsPop() {
    if (!modelPop) return;
    const p = modelPop;
    modelPop = null;
    modelsSeq++; // 还没回来的不要了
    p.cleanup();
    p.anchor.classList.remove("is-open");
    p.el.remove();
  }

  function placeModelsPop(el, anchorBox) {
    const k = zoomK();
    const r = anchorBox.getBoundingClientRect();
    const box = { left: r.left / k, top: r.top / k, bottom: r.bottom / k, width: r.width / k };
    el.style.width = Math.max(Math.round(box.width), 280) + "px";
    const w = el.offsetWidth;
    const hgt = el.offsetHeight;
    const up = box.bottom + 4 + hgt > viewH() - 8 && box.top - 4 - hgt >= 8;
    el.style.left = Math.round(Math.max(8, Math.min(box.left, viewW() - w - 8))) + "px";
    if (env.isNarrow) { placeBox(el, anchorBox, el.querySelector(".sai-ml")); return; }
    el.style.top = Math.round(up ? box.top - hgt - 4 : box.bottom + 4) + "px";
  }

  function openModelsPop() {
    if (!st.canManage) return;
    if (modelPop) { closeModelsPop(); return; }
    closeMenu({ instant: true });
    if (!st.cur.preset) {
      presetSel.setError(true);
      shake(presetSel.el);
      presetSel.el.focus();
      return;
    }
    const qIn = h("input", { type: "text", placeholder: "搜索模型", autocomplete: "off", spellcheck: "false", "aria-label": "搜索模型" });
    const reloadBtn = h("button", { type: "button", class: "k-btn-ico", "aria-label": "重新获取模型列表", "data-tip": "重新获取模型列表", html: icon("refresh") });
    const listEl = h("div", { class: "sai-ml", role: "listbox" });
    const msgEl = h("div", { class: "sai-mmsg" });
    const popEl = h("div", { class: "sai-pop" },
      h("div", { class: "sai-ph2" }, h("label", { class: "sai-qq" }, makeIcon("search"), qIn), reloadBtn),
      listEl,
      msgEl,
    );
    (document.getElementById("menus") || document.body).appendChild(popEl);
    modelsBtn.classList.add("is-open");

    let items = [];
    let warning = "";
    let loading = false;

    const renderList = () => {
      const q = qIn.value.trim().toLowerCase();
      const rows = items.filter(m => !q || m.id.toLowerCase().includes(q) || (m.name && m.name.toLowerCase().includes(q)));
      listEl.replaceChildren(...rows.map(m => h("button", {
        type: "button",
        class: "sai-mo" + (m.id === st.cur.model.trim() ? " is-on" : ""),
        role: "option",
        onclick: () => {
          st.cur.model = m.id;
          closeModelsPop();
          paintForm();
          paintBar();
          modelIn.focus();
        },
      }, makeIcon("check"), h("span", { text: m.id }))));
      msgEl.textContent = loading ? "正在获取模型列表…" : warning || (!items.length ? "未获取到模型列表，请直接输入模型名" : !rows.length ? "无匹配模型，可直接在输入框填写" : `共 ${items.length} 个模型，也可直接输入`);
      placeModelsPop(popEl, modelBox);
    };

    const fetchModels = async force => {
      const seq = ++modelsSeq; // 连点「重新获取」时只认最后一次，先发的晚到了不算
      const cacheKey = modelsKey();
      const typedKey = st.cur.key.trim(); // 框里还没存的 Key 拉到的不进缓存，也不拿已存的 Key 拉到的充数
      if (!force && !typedKey && st.modelsCache.has(cacheKey)) {
        const cached = st.modelsCache.get(cacheKey);
        items = cached.items;
        warning = cached.warning;
        renderList();
        return;
      }
      items = [];
      warning = "";
      loading = true;
      renderList();
      const ico = reloadBtn.querySelector(".ico");
      if (ico) ico.classList.add("k-spin");
      try {
        const body = { preset: st.cur.preset, baseUrl: st.cur.baseUrl.trim() };
        if (isCustom()) {
          body.protocol = st.cur.protocol || "openai";
          body.auth = st.cur.auth || "";
          body.echo = st.cur.echo || "auto";
        }
        if (typedKey) body.key = typedKey;
        const res = await ctx.api.post("/api/ai/models", body);
        if (!alive || seq !== modelsSeq) return;
        loading = false;
        items = Array.isArray(res && res.models) ? res.models.map(x => (typeof x === "string" ? { id: x } : x)) : [];
        warning = (res && res.warning) || "";
        if (!typedKey) st.modelsCache.set(cacheKey, { items, warning });
        renderList();
      } catch (e) {
        if (!isLeft(e) && seq === modelsSeq) {
          loading = false;
          warning = (e && e.message) || "获取模型列表失败，可直接输入模型名";
          renderList();
        }
      } finally {
        if (ico && seq === modelsSeq) ico.classList.remove("k-spin");
      }
    };

    qIn.addEventListener("input", renderList);
    qIn.addEventListener("keydown", e => {
      if (e.key === "Enter") {
        const first = listEl.querySelector(".sai-mo");
        if (first) first.click();
      }
    });
    reloadBtn.addEventListener("click", () => ctx.run(() => fetchModels(true)));

    const onDocDown = e => {
      if (e.target instanceof Node && (popEl.contains(e.target) || modelsBtn.contains(e.target))) return;
      closeModelsPop();
    };
    const onKey = e => { if (e.key === "Escape") closeModelsPop(); };
    document.addEventListener("pointerdown", onDocDown, true);
    document.addEventListener("keydown", onKey, true);
    const offPlace = env.isNarrow ? keepPlaced(() => placeModelsPop(popEl, modelBox)) : () => {};
    const cleanup = () => {
      offPlace();
      document.removeEventListener("pointerdown", onDocDown, true);
      document.removeEventListener("keydown", onKey, true);
    };
    modelPop = { el: popEl, anchor: modelsBtn, src: modelsSrc(), cleanup };
    placeModelsPop(popEl, modelBox);
    if (!env.isNarrow) qIn.focus(); // 手机上一聚焦就弹键盘、挡掉半屏，让人先看清单，要搜再点
    ctx.run(() => fetchModels(false));
  }

  // ---- 其他动作 ----
  offBtn.addEventListener("click", () => {
    if (!st.canManage || !st.saved.preset) return;
    ctx.run(async () => {
      const ans = await confirm({
        icon: "power",
        danger: true,
        title: "停用 AI？",
        body: "将清除服务商配置与 API Key，并隐藏底部导航中的「AI 助手」；用量记录、每日额度与自填单价将保留，后续可随时重新配置。",
        okText: "停用",
      });
      if (ans !== "ok" || !alive) return;
      try {
        const data = await ctx.api.put("/api/ai/provider", { preset: "", rev: st.rev });
        if (!alive) return;
        st.testResult = null;
        st.modelsCache.clear();
        ingestSettings(data, { resetDraft: true });
        await appInfo.refresh().catch(() => {});
      } catch (e) {
        if (!isLeft(e)) {
          if (e && e.status === 409) {
            const fresh = await ctx.api.get("/api/ai/settings").catch(() => null);
            if (fresh && alive) ingestSettings(fresh, { resetDraft: true });
          }
          toastErr("停用 AI 失败", e);
        }
      }
    });
  });

  clearKeyBtn.addEventListener("click", e => {
    e.preventDefault();
    if (!st.canManage) return;
    ctx.run(async () => {
      const ans = await confirm({
        icon: "trash",
        danger: true,
        title: "清除 API Key？",
        body: "清除后 AI 功能将停用，需要时可重新填写。",
        okText: "清除",
      });
      if (ans !== "ok" || !alive) return;
      try {
        const data = await ctx.api.put("/api/ai/provider", { key: "", rev: st.rev });
        if (!alive) return;
        st.testResult = null;
        st.modelsCache.clear();
        ingestSettings(data, { resetDraft: false });
      } catch (e) {
        if (!isLeft(e)) {
          if (e && e.status === 409) {
            const fresh = await ctx.api.get("/api/ai/settings").catch(() => null);
            if (fresh && alive) ingestSettings(fresh, { resetDraft: false });
          }
          toastErr("清除 API Key 失败", e);
        }
      }
    });
  });

  testBtn.addEventListener("click", () => {
    if (!st.canManage || st.testing || !st.enabled || dirtyProviderCount() > 0) return;
    const seq = providerSeq;
    st.testing = true;
    st.testResult = null;
    paintTest();
    ctx.run(async () => {
      try {
        const res = await ctx.api.post("/api/ai/test", {});
        if (!alive || seq !== providerSeq) return;
        st.testResult = res || { ok: false, error: "无返回结果" };
      } catch (e) {
        if (!isLeft(e) && seq === providerSeq) st.testResult = { ok: false, error: (e && e.message) || "连接测试失败" };
      } finally {
        if (seq === providerSeq) {
          st.testing = false;
          if (alive) paintTest();
        }
      }
    });
  });

  modelsBtn.addEventListener("click", e => {
    e.preventDefault();
    openModelsPop();
  });

  altsBtn.addEventListener("click", e => {
    e.preventDefault();
    const p = presetOf();
    if (!p || !Array.isArray(p.altUrls) || !p.altUrls.length) return;
    const list = [{ label: "默认", url: p.baseUrl }, ...p.altUrls];
    openMenu(altsBtn, list.map(a => ({
      label: a.label,
      sub: String(a.url || "").replace(/^https?:\/\//, ""),
      mono: true,
      tip: a.url,
      checked: sameUrl(a.url, st.cur.baseUrl),
      onSelect: () => {
        st.cur.baseUrl = a.url;
        setUrlErr("");
        paintForm();
        paintBar();
      },
    })), { align: "right", minWidth: 260 });
  });

  modelIn.addEventListener("input", () => {
    st.cur.model = modelIn.value;
    paintForm();
    paintBar();
  });
  urlIn.addEventListener("input", () => {
    st.cur.baseUrl = urlIn.value;
    if (urlBox.classList.contains("is-bad")) setUrlErr(badBaseUrl(st.cur.baseUrl));
    paintForm();
    paintBar();
  });
  urlIn.addEventListener("blur", () => {
    setUrlErr(badBaseUrl(st.cur.baseUrl));
  });
  keyIn.addEventListener("input", () => {
    st.cur.key = keyIn.value;
    paintForm();
    paintBar();
  });

  // 刷新价格
  priceRefreshBtn.addEventListener("click", () => {
    if (!st.canManage || st.priceBusy) return;
    st.priceBusy = true;
    paintPrices();
    ctx.run(async () => {
      try {
        const data = await ctx.api.post("/api/ai/prices/refresh", {});
        if (!alive) return;
        ingestSettings(data);
      } catch (e) {
        if (!isLeft(e)) toastErr("刷新价格数据失败", e);
      } finally {
        st.priceBusy = false;
        if (alive) paintPrices();
      }
    });
  });

  async function deleteCustomPrice(model, rowEl) {
    if (!st.canManage) return;
    try {
      const data = await ctx.api.put("/api/ai/prices", { removePrices: [model] });
      if (!alive) return;
      if (rowEl && rowEl.isConnected) await removeRow(rowEl, { gap: 2 });
      if (!alive) return;
      ingestSettings(data);
    } catch (e) {
      if (!isLeft(e)) toastErr("删除自填单价失败", e);
    }
  }

  // 自填单价弹窗（formDialog）
  addPriceBtn.addEventListener("click", () => {
    if (!st.canManage) return;
    const mIn = h("input", { type: "text", value: st.saved.model || "", placeholder: "模型名", autocomplete: "off", spellcheck: "false", "aria-label": "模型名" });
    const mMsg = h("span", { class: "sai-msg" });
    const mBox = h("label", { class: "sai-in is-mono", "data-pf": "model" }, mIn, mMsg);

    const curSeg = createSeg({ options: [["CNY", "人民币（¥）"], ["USD", "美元（$）"]], value: "CNY", label: "币种" });

    const mkNumBox = (k, ph, aria) => {
      const inp = h("input", { type: "text", placeholder: ph, inputmode: "decimal", autocomplete: "off", spellcheck: "false", "aria-label": aria });
      const msg = h("span", { class: "sai-msg" });
      const box = h("label", { class: "sai-in", "data-pf": k }, inp, msg);
      return { inp, msg, box };
    };
    const inF = mkNumBox("in", "每百万 token", "输入单价");
    const outF = mkNumBox("out", "每百万 token", "输出单价");
    const cacheF = mkNumBox("cache", "选填", "缓存命中单价");

    const fields = [
      { k: "model", name: "模型名", inp: mIn, msg: mMsg, box: mBox, req: true, num: false },
      { k: "in", name: "输入单价", inp: inF.inp, msg: inF.msg, box: inF.box, req: true, num: true },
      { k: "out", name: "输出单价", inp: outF.inp, msg: outF.msg, box: outF.box, req: true, num: true },
      { k: "cache", name: "缓存命中单价", inp: cacheF.inp, msg: cacheF.msg, box: cacheF.box, req: false, num: true },
    ];

    const checkOne = f => {
      const v = f.inp.value.trim();
      if (!f.num) return v ? null : { s: "必填", t: "请填写模型名" };
      if (v === "") return f.req ? { s: "必填", t: `请填写不小于 0 的${f.name}` } : null;
      return Number(v) >= 0 ? null : { s: "无效", t: `${f.name}需为不小于 0 的数值`, fmt: true };
    };

    const content = h("div", { class: "sai-pform" },
      h("div", { class: "sai-f" }, h("div", { class: "sai-lb" }, h("span", { text: "模型名" })), mBox),
      h("div", { class: "sai-f" }, h("div", { class: "sai-lb" }, h("span", { "data-tip": "不做汇率换算，人民币与美元分别合计", text: "币种" })), curSeg.el),
      h("div", { class: "sai-p3" },
        h("div", { class: "sai-f" }, h("div", { class: "sai-lb" }, h("span", { "data-tip": "每百万 token", text: "输入" })), inF.box),
        h("div", { class: "sai-f" }, h("div", { class: "sai-lb" }, h("span", { "data-tip": "每百万 token", text: "输出" })), outF.box),
        h("div", { class: "sai-f" }, h("div", { class: "sai-lb" }, h("span", { "data-tip": "每百万 token；选填", text: "缓存命中" })), cacheF.box),
      ),
    );

    ctx.run(async () => {
      await formDialog({
        title: "自填单价",
        okText: "添加",
        cancelText: "取消",
        width: 460,
        content,
        focusEl: () => (st.saved.model ? inF.inp : mIn),
        onMount: api => {
          const syncHold = () => {
            const firstErr = fields.map(checkOne).find(Boolean);
            api.setSubmitHold(firstErr ? firstErr.t : "");
          };
          for (const f of fields) {
            f.inp.addEventListener("input", () => {
              const e = checkOne(f);
              const show = !!(e && e.fmt);
              f.box.classList.toggle("is-bad", show);
              f.msg.textContent = show ? e.s : "";
              setTip(f.msg, show ? e.t : "");
              syncHold();
            });
          }
          syncHold();
        },
        validate: () => {
          for (const f of fields) {
            const e = checkOne(f);
            if (e) {
              f.box.classList.add("is-bad");
              f.msg.textContent = e.s;
              setTip(f.msg, e.t);
              shake(f.box);
              f.inp.focus();
              return false;
            }
          }
          return true;
        },
        onSubmit: async () => {
          const item = {
            model: mIn.value.trim(),
            currency: curSeg.value,
            input: Number(inF.inp.value.trim()),
            output: Number(outF.inp.value.trim()),
          };
          if (cacheF.inp.value.trim() !== "") item.cacheRead = Number(cacheF.inp.value.trim());
          const data = await ctx.api.put("/api/ai/prices", { addPrices: [item] });
          if (alive) ingestSettings(data);
          return true;
        },
      });
      curSeg.destroy();
    });
  });

  // AI 助手操作
  async function saveLanAssistant(next) {
    if (!st.canManage) return;
    try {
      const data = await ctx.api.put("/api/ai/assistant", { lan: next });
      if (!alive) return;
      ingestSettings(data);
    } catch (e) {
      lanAsstSw.setChecked(st.lanAssistant, { silent: true });
      if (!isLeft(e)) toastErr("保存局域网 AI 助手开关失败", e);
    }
  }

  // B6-05：读取本机其他文件（ask / always / never）
  async function handleReadFilesChange(next, prev) {
    if (!st.local || next === st.readFiles) return;
    if (next === "always") {
      readSeg.setValue(prev, { silent: true, animate: false });
      const ans = await confirm({
        icon: "lock",
        danger: true,
        title: "总是允许 AI 读取本机文件？",
        body: READ_ALWAYS_BODY,
        okText: "总是允许",
      });
      if (ans !== "ok" || !alive) return;
      readSeg.setValue("always", { silent: true, animate: true });
    }
    try {
      const data = await ctx.api.put("/api/ai/read-files", { mode: next });
      if (!alive) return;
      ingestSettings(data);
    } catch (e) {
      readSeg.setValue(st.readFiles, { silent: true, animate: true });
      if (!isLeft(e)) toastErr("保存读取本机文件权限失败", e);
    }
  }

  clearSessBtn.addEventListener("click", () => {
    if (!st.canManage || st.sessionCount <= 0) return;
    ctx.run(async () => {
      const ans = await confirm({
        icon: "trash",
        danger: true,
        title: "清空全部会话？",
        body: "将删除本机保存的全部 AI 助手会话记录（含局域网设备创建的会话），删除后无法恢复。",
        okText: "清空",
      });
      if (ans !== "ok" || !alive) return;
      try {
        await ctx.api.del("/api/assistant/sessions");
        if (!alive) return;
        st.sessionCount = 0;
        paintAssistant();
      } catch (e) {
        if (!isLeft(e)) toastErr("清空会话记录失败", e);
      }
    });
  });

  // MCP 接口操作
  async function toggleMcp(next) {
    try {
      const data = await ctx.api.put("/api/mcp", { enabled: next });
      if (!alive) return;
      st.mcp = data || { ...st.mcp, enabled: next };
      paintMcp();
    } catch (e) {
      mcpSw.setChecked(!!st.mcp.enabled, { silent: true });
      if (!isLeft(e)) toastErr("切换 MCP 接口失败", e);
    }
  }

  mcpResetTokenBtn.addEventListener("click", () => {
    ctx.run(async () => {
      const ans = await confirm({
        icon: "key",
        danger: true,
        title: "重置 MCP 访问令牌？",
        body: "重置后旧令牌立即失效。通过 HTTP 连接的 AI 工具（Cherry Studio、Cursor、VS Code 等）需更新为新令牌；stdio 方式（Claude Desktop）无需修改。",
        okText: "重置",
      });
      if (ans !== "ok" || !alive) return;
      try {
        const data = await ctx.api.post("/api/mcp/token", {});
        if (!alive) return;
        st.mcp = data || st.mcp;
        paintMcp();
      } catch (e) {
        if (!isLeft(e)) toastErr("重置 MCP 令牌失败", e);
      }
    });
  });

  mcpSnipsBtn.addEventListener("click", () => {
    ctx.run(async () => {
      try {
        const cfg = await ctx.api.get("/api/mcp/config");
        if (!alive) return;
        const snippets = Array.isArray(cfg && cfg.snippets) ? cfg.snippets : [];
        if (!snippets.length) return;
        openMenu(mcpSnipsBtn, [
          { header: "选择目标 AI 工具" },
          ...snippets.map(s => ({
            label: snipLabel(s),
            icon: s.transport === "stdio" ? "monitor" : "globe",
            onSelect: () => {
              // 令牌不摆在屏幕上，复制的才是全文
              const text = s.text || "";
              const pre = h("pre", { class: "sai-pre", text: cfg.token ? text.replaceAll(cfg.token, "<令牌，复制时自动带上>") : text });
              openModal({
                title: `${s.name}${String(s.name || "").endsWith("）") ? "" : " "}配置`,
                body: s.where || "",
                extra: pre,
                width: 520,
                buttons: [
                  { key: "close", label: "关闭" },
                  {
                    key: "copy",
                    label: "复制配置",
                    tone: "primary",
                    onClick: async () => {
                      await copyText(text, { trigger: mcpSnipsBtn });
                      return true;
                    },
                  },
                ],
                cancelValue: "close",
              });
            },
          })),
        ], { align: "right", minWidth: 220 });
      } catch (e) {
        if (!isLeft(e)) toastErr("读取 MCP 配置片段失败", e);
      }
    });
  });

  // ---- 首次载入 ----
  paintAll();
  ctx.run(async () => {
    await appInfo.load().catch(() => {});
    st.local = appInfo.value ? appInfo.value.local !== false : st.local;
    st.canManage = Boolean(appInfo.value?.canManage ?? st.local);
    st.headless = Boolean(appInfo.value?.headless || appInfo.value?.platform === "linux");
    const [aiData, mcpData, sessData] = await Promise.all([
      ctx.api.get("/api/ai/settings").catch(e => { if (!isLeft(e)) toastErr("读取 AI 设置失败", e); return null; }),
      ctx.api.get("/api/mcp").catch(() => null),
      ctx.api.get("/api/assistant/sessions").catch(() => null),
    ]);
    if (!alive) return;
    if (mcpData) st.mcp = mcpData;
    if (Array.isArray(sessData)) st.sessionCount = sessData.length;
    if (aiData) ingestSettings(aiData, { resetDraft: true });
    else paintAll();
  });

  return {
    unmount() {
      alive = false;
      closeModelsPop();
      closeMenu({ instant: true });
      for (const t of quotaTickTimers.values()) clearTimeout(t);
      quotaTickTimers.clear();
      protoSeg.destroy();
      echoSeg.destroy();
      readSeg.destroy();
      savebar.destroy();
      rightScroll.destroy();
    },
  };
}
