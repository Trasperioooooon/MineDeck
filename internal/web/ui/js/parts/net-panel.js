// 联机方式与穿透节点面板部件（C8：按穿透平台公开接口文档、API.md 与草图独立重写）。
// 向导第四步、导入的联机一步（mode: "pick"）与详情页「联机」（mode: "manage"）共用。

import { addressText } from "./create/address.js";
import { api as rawApi, isLeft } from "../core/api.js";
import { appInfo } from "../core/data.js";
import { h, language, msgText, tr, trNodes } from "../core/dom.js";
import { env, linuxFirewall, localOnly, words } from "../core/env.js";
import { openURL } from "../core/host.js";
import { hostPort, isHeadless, publicHostInfo } from "../core/public-host.js";
import * as router from "../core/router.js";
import { icon } from "../lib/icons.js";
import { inOrder } from "../lib/in-order.js";
import { atLeast, spinWhile } from "../kit/busy.js";
import { createCopyButton } from "../kit/copy.js";
import { setHold } from "../kit/hold.js";
import { attachVScroll } from "../kit/scroll.js";
import { createSeg } from "../kit/seg.js";
import { shake } from "../kit/shake.js";
import { createSlider } from "../kit/slide.js";
import { errorState, skeletonRows } from "../kit/states.js";
import { swapBatch, swapEl, swapItems } from "../kit/swap.js";
import { createSwitch } from "../kit/switch.js";
import { setTip } from "../kit/tip.js";
import { toastErr } from "../kit/toast.js";

export const styles = ["parts/net-panel.css"];

const PROXY_VIA_TIP = "代理端端口需在首次启动生成配置文件后确定，启动后可在服务器的「联机」页开启内网穿透";
const FRPS_PROXY_TIP = "代理端端口需在首次启动生成配置文件后确定，启动后可在服务器的「联机」页开启自建 frps";
const LAN_LIST_TIP_PROXY = "服务器运行时，在局域网内广播本服务器（同单人游戏「对局域网开放」）。同一局域网及 Radmin、ZeroTier 等虚拟局域网中的玩家，可在「多人游戏」的「局域网世界」中直接看到本服务器，无需输入地址。广播不会传出局域网，能否加入由代理端自身的配置决定";

function openFrpRegions() {
  return [
    { id: 1, title: tr("network.mainland", "中国大陆"), sub: tr("network.mainlandTip", "均需实名") },
    { id: 2, title: tr("network.hk", "中国香港 / 中国台湾 / 中国澳门"), sub: tr("network.hkTip", "免备建站") },
    { id: 3, title: tr("network.overseas", "海外"), sub: tr("network.overseasTip", "不建议中国大陆使用") },
  ];
}

const normVia = v => (v === "sakura" ? "natfrp" : v === "openfrp" || v === "natfrp" ? v : "lan");

function isSafeOpenFrpAuthURL(raw) {
  try {
    const u = new URL(raw);
    if (u.protocol !== "https:") return false;
    const host = u.hostname.toLowerCase();
    return host === "openfrp.net" || host.endsWith(".openfrp.net") || host === "naids.com" || host.endsWith(".naids.com");
  } catch {
    return false;
  }
}

function remotePortOk(s) {
  const t = String(s ?? "").trim();
  if (!t) return true;
  if (!/^\d+$/.test(t)) return false;
  const n = Number(t);
  return n >= 1 && n <= 65535;
}

function isNatFrpPublicGame(node) {
  if (!node) return false;
  if (typeof node.publicGame === "boolean") return node.publicGame;
  if (typeof node.flag === "number" && (node.flag & 2048) !== 0) return true;
  return String(node.name || "").includes("多线");
}

function fmtOpenFrpBW(node) {
  const bw = Number(node.bandwidth) || 0;
  if (!bw) return "";
  const gigabit = bw >= 1000 && bw % 1000 === 0;
  const value = gigabit ? bw / 1000 : bw;
  const base = `${language?.formatNumber(value) ?? value} ${gigabit ? "Gbps" : "Mbps"}`;
  const mul = Number(node.bandwidthMul);
  if (mul && mul !== 1) return `${base} × ${language?.formatNumber(mul) ?? mul}`;
  return base;
}

function nodeBlockWhy(prov, node, publicGameOn) {
  const blk = node.block || "";
  if (blk === "offline") return ["off", tr("network.offline", "离线")];
  if (blk === "full") return ["full", tr("network.full", "节点已满载，暂无法创建隧道")];
  if (blk === "tier") {
    const tierName = node.tier ? String(node.tier).toUpperCase() : "";
    return ["perm", ["VIP", "SVIP"].includes(tierName) ? tr("network.tier", "仅限 {tierName} 用户使用", { tierName }) : tr("network.permission", "当前用户组不能使用这个节点")];
  }
  if (blk === "realname") return ["perm", tr("network.realName", "需先完成 OpenFrp 实名认证")];
  if (blk === "vip") return ["perm", tr("network.vip", "VIP 等级不足")];
  if (prov === "natfrp" && publicGameOn && !isNatFrpPublicGame(node)) {
    return ["pub", tr("network.publicOnly", "公开招人模式仅限使用公开游戏节点")];
  }
  return null;
}

function formatVlanTip(name) {
  // 原有的中西文间距只在中文中补。其他语言的空格与标点由模板决定。
  if (!language || language.lang === "zh-CN") {
    const lead = /^[A-Za-z0-9]/.test(name || "") ? " " : "";
    const tail = /[A-Za-z0-9]$/.test(name || "") ? " " : "";
    name = lead + name + tail;
  }
  return tr("network.vlanTip", "已加入同一{name}网络的玩家可使用此地址连接", { name });
}

// 修复提示可能只有中文，例如系统的密钥存储拒绝访问，或者旧后端回答的网络故障。外语界面改用报错自己的消息：
// 没有参数的是固定句子，单独也能说明发生了什么；连不上平台的那句只带平台名，并且包含同样的操作建议。
// 参数里可能有平台原话的不替换，不把技术报错和平台返回的细节提到摘要。中文界面没有词包，仍显示原来的提示。
function platformFailure(err) {
  const msg = err?.errorMsg;
  if (!err?.hint || err.hintMsg || !msg) return err;
  if (Object.keys(msg.args || {}).length && msg.id !== "network.failure.unreachable") return err;
  return { ...err, hintMsg: msg };
}

function authFailure(error, fallback) {
  const e = platformFailure(error);
  return e.hint ? msgText(e.hintMsg, e.hint) : msgText(e.errorMsg, e.raw || e.message) || fallback;
}

/**
 * 创建联机方式与穿透节点面板。
 * opts: {
 *   ctx?, mode?: "pick"|"manage", port?: number, proxy?: boolean, local?: boolean,
 *   lanIps?: string[], vlans?: Array<{name,ip}>, frps?: {addr,port,tokenSet}|null,
 *   frpsTarget?: () => string, // 老隧道单独指定的服务端；未迁移时优先于全局设置
 *   lanBroadcast?: boolean, lanBroadcastHold?: string,
 *   via?: "lan"|"openfrp"|"natfrp", frpsOn?: boolean, remotePort?: string,
 *   portKnown?: boolean,  // 端口是不是真知道（默认是）；只影响「直连」那块，见 st.portKnown
 *   currentNodeId?: number, swapMode?: boolean,
 *   renderBound?: (prov, state) => Node|null,
 *   hasBound?: (prov) => boolean,  // renderBound 会不会画出东西，不画；rerender() 靠它判断视图换没换，没给就照旧整块换
 *   onToggleLanBroadcast?: (on) => void|Promise<void>,
 *   onSaveFrps?: ({frpsOn, remotePort}) => void|Promise<void>,
 *   onOpenSettings?: () => void,
 *   onChange?: (val) => void,
 * }
 */
export function createNetPanel(opts = {}) {
  const api = opts.ctx?.api || rawApi;
  const mode = opts.mode === "manage" ? "manage" : "pick";
  const frpsConfig = cfg => cfg?.addr ? { addr: cfg.addr, port: Number(cfg.port) || 7000, tokenSet: !!cfg.tokenSet } : null;
  let destroyed = false;

  const st = {
    via: normVia(opts.via || "lan"),
    proxy: !!opts.proxy,
    port: Number(opts.port) || 25565,
    // 端口是不是真知道（manage 模式下代理端第一次启动以前不知道，详情页传进来的 port 只是 25565 兜底）。
    // 只给「直连」那块用：不知道时不写端口、不提示去安全组放行某个具体端口（Codex 12-19 复审）；局域网那块照旧
    portKnown: opts.portKnown !== false,
    local: opts.local !== false,
    lanIps: Array.isArray(opts.lanIps) ? opts.lanIps.slice() : [],
    vlans: Array.isArray(opts.vlans) ? opts.vlans.slice() : [],
    frps: frpsConfig(opts.frps),
    lanBroadcast: opts.lanBroadcast !== false,
    lanBroadcastHold: opts.lanBroadcastHold || "",
    frpsOn: !!opts.frpsOn,
    remotePort: String(opts.remotePort ?? ""),
    remoteBad: false,
    accounts: { openfrp: { state: "none" }, natfrp: { state: "none" } },
    links: { openfrp: {}, natfrp: {} },
    accountsLoaded: false,
    overviews: { openfrp: null, natfrp: null },
    nodes: { openfrp: null, natfrp: null },
    tunnels: { openfrp: null, natfrp: null },
    loading: { openfrp: false, natfrp: false },
    err: { openfrp: null, natfrp: null },
    tunErr: { openfrp: null, natfrp: null },
    tab: { openfrp: "new", natfrp: "new" },
    filter: { openfrp: "all", natfrp: "all" },
    q: { openfrp: "", natfrp: "" },
    show: { full: false, off: false, perm: false },
    publicGame: false,
    selectedNode: { openfrp: null, natfrp: null },
    selectedTunnel: { openfrp: "", natfrp: "" },
    keyInput: "",
    rememberKey: true,
    connectingKey: false,
    authBusy: false,
    authErr: { openfrp: "", natfrp: "" },
    swapMode: !!opts.swapMode,
    currentNodeId: opts.currentNodeId || 0,
  };

  let authPollTimer = 0;
  let netPollTimer = 0;
  let searchTimer = 0;
  let activeScrolls = [];
  let activeSliders = [];
  let activeSegs = [];
  let detailRefs = {};
  let detailKey = ""; // 右边已经换上的是哪一种视图（viewKey）
  let detailSwap = null; // 整块换正在淡出、新内容还没换上时是那一次的记号，换上了就清掉

  // 公网地址有关的签名（做法说明 12-19 第二节）：appInfo 变了以后靠它认出左边那块要不要换（直连 ↔ 局域网）、卡片上的名字要不要换
  const pubSigOf = pub => JSON.stringify([pub, isHeadless()]);
  let lastPubSig = pubSigOf(publicHostInfo());

  function clearDetailHelpers() {
    detailRefs.vlan?.scroll.destroy();
    for (const sc of activeScrolls) sc.destroy();
    activeScrolls = [];
    for (const sl of activeSliders) sl.destroy();
    activeSliders = [];
    for (const sg of activeSegs) sg.destroy();
    activeSegs = [];
    detailRefs = {};
  }

  function effectiveVia() {
    return (st.proxy || !st.local) && mode === "pick" ? "lan" : st.via;
  }

  function emitChange() {
    if (detailRefs.refreshBarRight) detailRefs.refreshBarRight();
    if (typeof opts.onChange === "function") opts.onChange(getValue());
  }

  function stopAuthPoll() {
    if (authPollTimer) {
      clearTimeout(authPollTimer);
      authPollTimer = 0;
    }
  }

  function scheduleAuthPoll() {
    stopAuthPoll();
    if (destroyed || st.accounts.openfrp?.state !== "pending") return;
    authPollTimer = setTimeout(async () => {
      authPollTimer = 0;
      if (destroyed) return;
      try {
        const res = await api.get("/api/accounts");
        if (destroyed) return;
        applyAccounts(res);
        if (st.accounts.openfrp?.state === "pending") {
          scheduleAuthPoll();
        } else {
          paintViaMeta();
          if (effectiveVia() === "openfrp") {
            if (st.accounts.openfrp?.state === "connected") {
              await loadPlatformData("openfrp", false);
            } else {
              renderDetail(0, "y");
            }
          }
          emitChange();
        }
      } catch (e) {
        if (!isLeft(e) && !destroyed) scheduleAuthPoll();
      }
    }, 1000);
  }

  function applyAccounts(res) {
    if (!res) return;
    st.accountsLoaded = true;
    st.accounts.openfrp = res.openfrp || { state: "none" };
    st.accounts.natfrp = res.natfrp || { state: "none" };
    st.links = res.links || { openfrp: {}, natfrp: {} };
    if (st.accounts.openfrp.state === "pending") scheduleAuthPoll();
    else stopAuthPoll();
  }

  // ---- 顶部三张联机方式卡 ----
  const openFrp = tr("network.openFrp", "OpenFrp");
  const sakura = tr("network.sakura", "樱花穿透");
  const vias = [
    ["lan", tr("network.lan", "局域网 / 自建 frps"), tr("network.lanTip", "同一局域网内可直接联机；如有自有 frps，开启「自建 frps」即可公网联机")],
    ["openfrp", openFrp, tr("network.openTip", "通过 OpenFrp 实现公网联机；MineDeck 将在平台创建隧道并绑定到该服务器")],
    ["natfrp", sakura, tr("network.sakuraTip", "通过樱花穿透实现公网联机；MineDeck 将在平台创建隧道并绑定到该服务器")],
  ];
  const frpsBad = tr("network.invalidPort", "请输入 1～65535 之间的整数");
  const viaBtns = {};
  const viaMetaEls = {};
  const viaNameEls = {};
  const viasEl = h("div", { class: "np-vias", role: "tablist", "aria-label": tr("network.address.method", "联机方式") });
  vias.forEach((_, idx) => {
    viasEl.appendChild(h("i", { class: `np-vslot np-vslot-${idx + 1}`, "aria-hidden": "true" }));
  });
  const vhlEl = h("i", { class: "np-vhl", "aria-hidden": "true" });
  viasEl.appendChild(vhlEl);

  vias.forEach(([key, label], idx) => {
    const metaEl = h("div", { class: "np-vcard-meta" });
    const nameEl = h("div", { class: "np-vcard-name", text: label });
    const btn = h("button", {
      type: "button",
      role: "tab",
      class: `np-vcard np-vcard-${idx + 1}`,
      "data-via": key,
    },
      nameEl,
      metaEl,
    );
    btn.addEventListener("click", () => {
      if (btn.classList.contains("is-off")) return;
      pickVia(key);
    });
    viaBtns[key] = btn;
    viaMetaEls[key] = metaEl;
    viaNameEls[key] = nameEl;
    viasEl.appendChild(btn);
  });

  const viaSlider = createSlider(viasEl, { indicator: vhlEl, itemSelector: ".np-vcard.is-on", axis: "x" });
  const vdetEl = h("div", { class: "np-vdet" });
  const rootEl = h("div", { class: "np-root" }, viasEl, vdetEl);

  function paintViaMeta() {
    const cur = effectiveVia();
    const lockProxy = st.proxy && mode === "pick";
    const lockRemote = !st.local && mode === "pick";
    const pub = publicHostInfo(); // Linux 无界面版取到公网地址时，左边那张卡换成「直连」的名字、小字和悬停
    const offTip = lockProxy ? PROXY_VIA_TIP : tr("network.localOnly", "仅可在运行 MineDeck 的本机配置内网穿透");
    for (const [key, label, tip] of vias) {
      const btn = viaBtns[key];
      const meta = viaMetaEls[key];
      const off = (lockProxy || lockRemote) && key !== "lan";
      const direct = key === "lan" && pub.direct;
      btn.classList.toggle("is-on", cur === key);
      btn.classList.toggle("is-off", off);
      btn.setAttribute("aria-selected", String(cur === key));
      if (key === "lan") viaNameEls.lan.textContent = direct ? tr("network.direct", "直连 / 自建 frps") : label;
      setTip(btn, off ? offTip : direct ? tr("network.directTip", "云服务器有公网地址，玩家可直接连接，通常无需内网穿透；需在云厂商控制台的安全组中放行游戏端口") : tip);

      const customMeta = typeof opts.viaMeta === "function"
        ? opts.viaMeta(key, { accounts: st.accounts, overviews: st.overviews })
        : null;
      if (customMeta) {
        if (Array.isArray(customMeta)) meta.replaceChildren(...customMeta.filter(Boolean));
        else meta.replaceChildren(customMeta);
      } else if (key === "lan") {
        meta.textContent = direct ? tr("network.directMeta", "公网直连 / 连接自有服务端") : tr("network.address.localNetwork", "同一 Wi-Fi / 连接自有服务端");
      } else if (off) {
        meta.textContent = lockProxy ? "首次启动后开启" : tr("network.address.local", "仅限本机");
      } else {
        const acct = st.accounts[key] || { state: "none" };
        const ov = st.overviews[key];
        if (acct.state === "connected") {
          const info = ov ? [ov.name, ov.group].filter(Boolean).join(" · ") : tr("network.address.connected", "已连接");
          meta.replaceChildren(h("i", { class: "np-dot is-ok" }), info);
        } else if (acct.state === "pending") {
          meta.replaceChildren(h("i", { class: "np-dot is-warn" }), tr("network.address.pending", "等待授权…"));
        } else if (acct.state === "unreadable") {
          meta.replaceChildren(h("i", { class: "np-dot is-warn" }), tr("network.address.expired", "凭据需重连"));
        } else {
          meta.replaceChildren(h("i", { class: "np-dot" }), tr("network.address.disconnected", "未连接"));
        }
      }
    }
    viaSlider.place(false);
  }

  function pickVia(key) {
    const k = normVia(key);
    if (st.via === k) return;
    const order = vias.map(x => x[0]);
    const dir = order.indexOf(k) > order.indexOf(st.via) ? 1 : -1;
    st.via = k;
    for (const [vk] of vias) {
      viaBtns[vk].classList.toggle("is-on", vk === k);
      viaBtns[vk].setAttribute("aria-selected", String(vk === k));
    }
    viaSlider.place(true);
    emitChange();
    if (k !== "lan" && st.local && st.accounts[k]?.state === "connected" && !st.nodes[k] && !st.loading[k]) {
      renderDetail(dir, "x");
      loadPlatformData(k, false);
    } else {
      renderDetail(dir, "x");
    }
  }

  // ---- 局域网 / 自建 frps 视图 ----
  function primaryLanIP() {
    return st.lanIps[0] || "";
  }

  function buildVlanRowNodes() {
    const portUnknown = st.proxy && mode === "pick";
    return st.vlans.map(v => {
      const addr = portUnknown ? `${v.ip}:` : `${v.ip}:${st.port}`;
      const row = h("div", { class: "np-netrow" },
        h("span", { class: "np-netrow-name", text: v.name }),
        h("span", { class: "np-netrow-addr", text: addr }),
        portUnknown ? null : createCopyButton({ text: addr, label: tr("network.address.copyVlan", "复制"), tip: tr("network.address.copyVlanTip", "复制") }),
      );
      setTip(row, formatVlanTip(v.name));
      return row;
    });
  }

  const frpsHost = () => opts.frpsTarget?.() || st.frps?.addr || "";

  function buildFrpsAddrNodes() {
    const host = frpsHost();
    const portUnknown = st.proxy && mode === "pick";
    const rPort = st.remotePort.trim() || (portUnknown ? "" : String(st.port));
    const full = host && rPort ? hostPort(host, rPort) : "";
    const copyBtn = createCopyButton({ text: full, label: tr("network.address.copyFrps", "复制"), tip: tr("network.address.copyFrpsTip", "复制") });
    copyBtn.disabled = !full || !remotePortOk(rPort);
    if (host) {
      const sp = addressText("np-bigaddr-mono", full || `${hostPort(host, "")}:`);
      setTip(sp, full);
      return [sp, copyBtn];
    }
    return [
      h("span", { class: "np-bigaddr-ph", text: tr("network.address.frps", "frps 地址") }),
      h("span", { class: "np-bigaddr-mono", text: `:${rPort}` }),
      copyBtn,
    ];
  }

  // 「直连」那块（只有 Linux 无界面版取到公网地址时才画，草图 detail-net.js 里 VPS 那版，做法说明 12-19 第二、三节）：
  // 头上地球图标加「直连」，没有「在局域网列表中显示」的开关、没有虚拟局域网；地址底下那行警告色的字说去安全组放行端口
  function paintDirectPane(pane, pub, portUnknown) {
    const addrText = portUnknown ? `${hostPort(pub.host, "")}:` : hostPort(pub.host, st.port);
    const addrLabel = h("span", { class: "np-lb", text: tr("network.address.public", "公网联机地址") });
    setTip(addrLabel, tr("network.address.publicTip", "玩家在多人游戏中添加服务器时使用此地址"));
    const bigAddr = h("div", { class: "np-bigaddr" },
      addressText("np-bigaddr-mono", addrText),
      portUnknown
        ? (() => {
          const u = h("span", { class: "np-bigaddr-unk", text: "端口启动后才知道" });
          setTip(u, "代理端监听端口写入自身配置文件，将于首次启动时生成");
          return u;
        })()
        : createCopyButton({ text: addrText, label: tr("network.address.copyPublic", "复制"), tip: tr("network.address.copyPublicTip", "复制") }),
    );
    // 端口未知时不编端口数字（同局域网那块「端口启动后才知道」的处理）
    const sgText = portUnknown ? "需在云厂商控制台的安全组中放行游戏端口" : tr("network.address.firewallHint", "需在云厂商控制台的安全组中放行 TCP {port}", { port: String(st.port) });
    const sgSpan = h("span", { text: sgText });
    setTip(sgSpan, portUnknown
      ? "在云厂商控制台的「安全组」或「防火墙」中添加入方向规则，放行游戏端口；开启远程语音时另需放行语音的 UDP 端口"
      : tr("network.address.cloudRule", "在云厂商控制台的「安全组」或「防火墙」中添加入方向规则，放行 TCP {port}；开启远程语音时另需放行语音的 UDP 端口", { port: String(st.port) }));
    pane.replaceChildren(
      h("div", { class: "np-lh" },
        h("span", { html: icon("globe") }),
        h("span", { class: "np-lh-title", text: tr("network.address.direct", "直连") }),
      ),
      h("div", { class: "np-lbody" }, addrLabel, bigAddr),
      h("div", { class: "np-vnone np-vps" }, h("span", { html: icon("warn") }), sgSpan),
    );
  }

  function paintAddressPane(pane) {
    detailRefs.vlan?.scroll.destroy();
    detailRefs.vlan = null;
    const portUnknown = st.proxy && mode === "pick";
    const pub = publicHostInfo();
    lastPubSig = pubSigOf(pub);
    pane.classList.toggle("np-direct", pub.direct);
    if (pub.direct) return paintDirectPane(pane, pub, portUnknown || !st.portKnown);

    const lanIp = primaryLanIP();
    const lanAddrText = lanIp ? (portUnknown ? `${lanIp}:` : `${lanIp}:${st.port}`) : "";

    const lanHold = st.lanBroadcastHold;
    const lanSw = createSwitch({
      label: tr("network.address.announce", "在局域网列表中显示"),
      checked: lanHold ? false : st.lanBroadcast,
      disabled: !!lanHold,
      reason: lanHold || "",
      tip: lanHold || (st.proxy ? LAN_LIST_TIP_PROXY : tr("network.broadcast", "服务器运行时，在局域网内广播本服务器（同单人游戏「对局域网开放」）。同一局域网及 Radmin、ZeroTier 等虚拟局域网中的玩家，可在「多人游戏」的「局域网世界」中直接看到本服务器，无需输入地址。广播不会传出局域网，能否加入仍由白名单与正版验证决定")),
      onChange: async on => {
        st.lanBroadcast = on;
        emitChange();
        if (typeof opts.onToggleLanBroadcast === "function") {
          try {
            await opts.onToggleLanBroadcast(on);
          } catch (e) {
            if (!isLeft(e)) {
              st.lanBroadcast = !on;
              lanSw.setChecked(!on, { silent: true });
            }
          }
        }
      },
    });

    const lanHead = h("div", { class: "np-lh" },
      h("span", { html: icon("wifi") }),
      h("span", { class: "np-lh-title", text: tr("network.address.lan", "局域网") }),
      h("span", { class: "np-lh-right" }, lanSw.el),
    );

    const lanAddrLabel = h("span", { class: "np-lb", text: tr("network.address.lanAddress", "局域网联机地址") });
    // Linux 服务器上要自己放行游戏端口（作者 12-16 定：同远程访问页的说法）
    const lanTips = [tr("network.address.lanTip", "同一局域网内的玩家在多人游戏中添加服务器时使用此地址")];
    if (env.isLinux && st.port && !portUnknown) {
      lanTips.push(tr("network.address.lanHelp", "玩家连不上时：{firewallHelp}。", { firewallHelp: linuxFirewall(st.port, "tcp") }));
    }
    setTip(lanAddrLabel, lanTips.join("\n"));

    const lanBigAddr = lanIp
      ? h("div", { class: "np-bigaddr" },
        addressText("np-bigaddr-mono", lanAddrText),
        portUnknown
          ? (() => {
            const u = h("span", { class: "np-bigaddr-unk", text: "端口启动后才知道" });
            setTip(u, "代理端监听端口写入自身配置文件，将于首次启动时生成");
            return u;
          })()
          : createCopyButton({ text: lanAddrText, label: tr("network.address.copyLan", "复制"), tip: tr("network.address.copyLanTip", "复制") }),
      )
      : h("div", { class: "np-bigaddr" },
        h("span", { class: "np-bigaddr-ph", text: tr("network.address.noIp", "未检测到局域网地址") }),
      );

    const vLabel = h("span", { class: "np-lb", text: tr("network.address.vlan", "虚拟局域网") });
    setTip(vLabel, tr("network.address.vlanHelp", "所有玩家运行同一款虚拟局域网工具（如 Radmin VPN、ZeroTier）并加入同一网络后，可输入对应地址联机；MineDeck 仅读取本机网卡地址，不负责安装或组网"));

    const vRefreshBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "aria-label": tr("network.address.detect", "重新检测"),
      html: icon("refresh"),
    });
    setTip(vRefreshBtn, tr("network.address.detectAria", "重新检测"));

    const vRowsEl = h("div", { class: "np-vrows" }, ...buildVlanRowNodes());
    const vWrap = h("div", { class: "np-vwrap" }, vRowsEl);
    const vScroll = attachVScroll(vWrap);

    const vNoneEl = h("div", { class: "np-vnone" + (st.vlans.length ? " is-gone" : "") },
      h("span", { html: icon("info") }),
      h("span", { text: tr("network.address.noVlan", "未检测到虚拟局域网，启动 Radmin、ZeroTier 等组网工具后将自动识别") }),
    );

    vRefreshBtn.addEventListener("click", () => spinWhile(vRefreshBtn, () => fetchInterfaces(true, true)));

    detailRefs.vlan = { rows: vRowsEl, empty: vNoneEl, scroll: vScroll };
    pane.replaceChildren(
      lanHead,
      h("div", { class: "np-lbody" },
        lanAddrLabel,
        lanBigAddr,
        h("div", { class: "np-vlan" },
          h("div", { class: "np-vlh" }, vLabel, vRefreshBtn),
          vScroll.wrap,
        ),
        vNoneEl,
      ),
    );
    if (isHeadless()) {
      // Linux 无界面版但没取到公网地址：局域网那块照旧画，块底下加一行淡字，「设置 → 内网穿透」能点、跳到那一格（做法说明 12-19 第二节）
      const link = h("button", { type: "button", class: "k-link", text: tr("network.address.settings", "「设置 → 内网穿透」") });
      link.addEventListener("click", () => router.go("/settings/tunnels"));
      const note = trNodes("network.address.cloud", "云服务器可在{link}中填写公网地址", { link });
      pane.appendChild(h("div", { class: "np-pubhint" },
        note.filter(Boolean).map(part => typeof part === "string" ? h("span", { text: part }) : part),
      ));
    }
  }

  // 公网地址或网卡变化只影响左栏。保留右栏的输入节点，以免打断端口编辑。
  function refreshAddressPane() {
    const pane = detailRefs.lanPane;
    if (!pane || detailSwap || effectiveVia() !== "lan") return;
    swapEl(pane, el => {
      if (!destroyed && detailRefs.lanPane === el) paintAddressPane(el);
    }, { dir: 0 });
  }

  function buildLanSplit() {
    const portUnknown = st.proxy && mode === "pick";
    const frpsDisabledWhy = (!st.local && mode === "pick")
      ? tr("network.customLocal", "仅可在运行 MineDeck 的本机配置自建 frps")
      : portUnknown
        ? FRPS_PROXY_TIP
        : !frpsHost()
          ? tr("network.customRequired", "需先在「设置 → 内网穿透」中填写自建 frps 的地址与端口")
          : "";
    const frpsActive = st.frpsOn && !frpsDisabledWhy;

    const frpsSw = createSwitch({
      label: tr("network.address.custom", "自建 frps"),
      checked: frpsActive,
      disabled: !!frpsDisabledWhy,
      reason: frpsDisabledWhy,
      tip: frpsDisabledWhy || tr("network.address.managed", "由 MineDeck 启动 frpc 连接自有 frps，实现公网联机"),
      onChange: on => {
        st.frpsOn = on;
        updateFrpsState();
        emitChange();
      },
    });

    const frpsAddrLabel = h("span", { class: "np-lb", text: tr("network.address.external", "公网联机地址") });
    setTip(frpsAddrLabel, tr("network.address.externalTip", "公网玩家连接时使用此地址，由 frps 地址与公网端口组成（公网端口留空时默认与本地端口一致）"));

    const frpsBigAddr = h("div", { class: "np-bigaddr" }, ...buildFrpsAddrNodes());

    const remoteInp = h("input", {
      type: "text",
      class: "np-inp" + (st.remoteBad ? " is-bad" : ""),
      placeholder: tr("network.address.port", "公网端口"),
      value: st.remotePort,
      inputmode: "numeric",
      autocomplete: "off",
      spellcheck: "false",
      tabindex: frpsActive ? "0" : "-1",
      "aria-label": tr("network.address.portAria", "公网端口"),
    });
    setTip(remoteInp, tr("network.address.portTip", "公网联机使用的端口，留空时默认与本地端口一致（{port}）", { port: String(st.port) }));

    const fmsgEl = h("span", { class: "np-fmsg", text: st.remoteBad ? frpsBad : "" });

    remoteInp.addEventListener("input", () => {
      st.remotePort = remoteInp.value;
      if (st.remoteBad && remotePortOk(st.remotePort)) {
        st.remoteBad = false;
        remoteInp.classList.remove("is-bad");
        fmsgEl.textContent = "";
      }
      frpsBigAddr.replaceChildren(...buildFrpsAddrNodes());
      emitChange();
    });

    const srvFooter = st.frps
      ? (() => {
        const gearBtn = mode === "manage" && typeof opts.onOpenSettings === "function"
          ? (() => {
            const gb = h("button", {
              type: "button",
              class: "k-btn-ico",
              "aria-label": tr("detail.address.settings", "前往自建 frps 设置"),
              html: icon("gear"),
            });
            setTip(gb, tr("detail.address.settingsTip", "在「设置 → 内网穿透」中修改"));
            gb.addEventListener("click", () => opts.onOpenSettings());
            return gb;
          })()
          : null;
        const address = h("span", { class: "mono", text: hostPort(st.frps.addr, st.frps.port) });
        const server = opts.frpsTarget?.()
          ? trNodes("network.address.globalServer", "全局 frps 服务端：{address}", { address })
          : trNodes("network.address.server", "frps 服务端：{address}", { address });
        const el = h("div", { class: "np-fsrv" },
          h("span", null, server),
          gearBtn,
        );
        setTip(el, tr("network.address.serviceTip", "在「设置 → 内网穿透」中修改"));
        return el;
      })()
      : h("div", { class: "np-fsrv" },
        h("span", { html: icon("info") }),
        h("span", { text: opts.frpsTarget?.() ? tr("network.address.globalUnset", "尚未配置全局 frps 服务端") : tr("network.address.unset", "尚未配置自建 frps") }),
        mode === "manage" && typeof opts.onOpenSettings === "function"
          ? (() => {
            const link = h("button", { type: "button", class: "k-link", text: tr("detail.address.goSettings", "前往设置") });
            link.addEventListener("click", () => opts.onOpenSettings());
            return link;
          })()
          : null,
      );

    const frpsExtraEl = mode === "manage" && typeof opts.renderFrpsExtra === "function"
      ? opts.renderFrpsExtra()
      : null;

    let frpsFootEl = null;
    if (mode === "manage" && typeof opts.onSaveFrps === "function") {
      const saveLabel = typeof opts.frpsSaveLabel === "function"
        ? opts.frpsSaveLabel({ frpsOn: st.frpsOn, remotePort: st.remotePort.trim() })
        : (opts.frpsSaveLabel || tr("detail.address.save", "保存"));
      const saveBtn = h("button", { type: "button", class: "k-btn k-btn-pri", text: saveLabel });
      saveBtn.addEventListener("click", () => {
        if (st.frpsOn && !remotePortOk(st.remotePort)) {
          st.remoteBad = true;
          remoteInp.classList.add("is-bad");
          fmsgEl.textContent = frpsBad;
          shake(remoteInp);
          remoteInp.focus();
          return;
        }
        opts.onSaveFrps({ frpsOn: st.frpsOn, remotePort: st.remotePort.trim() });
      });
      frpsFootEl = h("div", { class: "np-frps-foot" }, saveBtn);
    }

    const frpsPane = h("div", {
      class: "np-lanp np-frpp" + (frpsActive ? " is-on" : "") + (frpsDisabledWhy ? " is-off" : ""),
    },
      h("div", { class: "np-lh" }, frpsSw.el),
      h("div", { class: "np-lbody" },
        frpsAddrLabel,
        frpsBigAddr,
        h("div", { class: "np-frps-sec" }, remoteInp, fmsgEl),
        srvFooter,
        frpsExtraEl,
        frpsFootEl,
      ),
    );
    const frpsOffTip = tr("network.customTip", "适用于自有 frps 服务端，点击开启");
    setTip(frpsPane, frpsDisabledWhy || (frpsActive ? "" : frpsOffTip));

    frpsPane.addEventListener("click", e => {
      if (frpsDisabledWhy || st.frpsOn) return;
      if (e.target.closest(".k-sw") || e.target.closest("button") || e.target.closest("input")) return;
      st.frpsOn = true;
      frpsSw.setChecked(true, { silent: true });
      updateFrpsState();
      emitChange();
    });

    function updateFrpsState() {
      const active = st.frpsOn && !frpsDisabledWhy;
      frpsPane.classList.toggle("is-on", active);
      setTip(frpsPane, frpsDisabledWhy || (active ? "" : frpsOffTip));
      remoteInp.tabIndex = active ? 0 : -1;
      if (!active) {
        st.remoteBad = false;
        remoteInp.classList.remove("is-bad");
        fmsgEl.textContent = "";
      }
    }

    const lanPane = h("div", { class: "np-lanp" });
    detailRefs = { lanPane, remoteInp, fmsgEl };
    paintAddressPane(lanPane);
    return h("div", { class: "np-lan-split" }, lanPane, frpsPane);
  }

  // ---- 平台未连接视图 ----
  function buildLanReadOnlyView() {
    return h("div", { class: "np-nph", text: tr("detail.address.remoteOnly", "仅支持在运行 MineDeck 的本机连接穿透账号与选择节点") });
  }

  function buildOpenFrpConnectView() {
    const acct = st.accounts.openfrp || { state: "none" };
    const isPending = acct.state === "pending";
    const errText = st.authErr.openfrp || (acct.state !== "pending" ? msgText(acct.lastErrorMsg, acct.lastError) || "" : "");

    const authBtn = h("button", {
      type: "button",
      class: "np-kbtn",
      disabled: st.authBusy || isPending,
    },
      isPending || st.authBusy ? h("span", { html: icon("spinner", "np-spin") }) : null,
      isPending ? tr("network.account.waiting", "正在等待浏览器完成授权…") : st.authBusy ? tr("network.account.requesting", "正在发起授权…") : tr("network.account.open", "前往 OpenFrp 授权连接"),
    );

    const cancelBtn = isPending
      ? h("button", { type: "button", class: "k-btn", text: tr("network.account.cancel", "取消授权") })
      : null;

    authBtn.addEventListener("click", async () => {
      if (st.authBusy || isPending) return;
      st.authBusy = true;
      st.authErr.openfrp = "";
      renderDetail(0, "y");
      try {
        const res = await api.post("/api/accounts/openfrp/authorize", {});
        if (destroyed) return;
        st.authBusy = false;
        const url = res?.authorizationUrl || "";
        if (!isSafeOpenFrpAuthURL(url)) {
          st.authErr.openfrp = tr("network.account.unsafe", "授权地址校验失败，请重试");
          renderDetail(0, "y");
          return;
        }
        openURL(url);
        st.accounts.openfrp = { state: "pending", pendingUntil: res?.expiresAt || "" };
        paintViaMeta();
        renderDetail(0, "y");
        scheduleAuthPoll();
      } catch (e) {
        if (isLeft(e) || destroyed) return;
        st.authBusy = false;
        st.authErr.openfrp = authFailure(e, tr("network.account.authFailed", "发起 OpenFrp 授权失败"));
        renderDetail(0, "y");
      }
    });

    if (cancelBtn) {
      cancelBtn.addEventListener("click", async () => {
        try {
          const res = await api.post("/api/accounts/openfrp/authorize/cancel", {});
          if (destroyed) return;
          stopAuthPoll();
          st.accounts.openfrp = res || { state: "none" };
          paintViaMeta();
          renderDetail(0, "y");
        } catch (e) {
          if (isLeft(e) || destroyed) return;
          st.authErr.openfrp = authFailure(e, tr("network.account.cancelFailed", "取消授权失败"));
          renderDetail(0, "y");
        }
      });
    }

    const box = h("div", { class: "np-keyb" },
      h("span", { class: "np-lb", text: tr("network.account.openHelp", "OpenFrp 账号授权") }),
      h("div", { class: "np-auth-row" }, authBtn, cancelBtn),
      errText ? h("div", { class: "np-auth-err" }, h("span", { html: icon("warn") }), h("span", { text: errText })) : null,
    );
    const ph = h("div", { class: "np-nph", text: isPending ? tr("network.account.browser", "请在打开的浏览器页面中完成授权，授权完成后将自动加载节点") : tr("network.account.connectFirst", "请先连接 OpenFrp 账号，以加载并选择可用节点") });
    detailRefs = { authBtn };
    return h("div", { class: "np-auth-wrap" }, box, ph);
  }

  function buildNatFrpKeyView() {
    const acct = st.accounts.natfrp || { state: "none" };
    const errText = st.authErr.natfrp || msgText(acct.lastErrorMsg, acct.lastError) || "";

    const getKeyLink = h("button", { type: "button", class: "k-link", text: tr("network.account.getKey", "去官网复制") });
    setTip(getKeyLink, tr("network.account.openSite", "在浏览器中打开樱花穿透官网的用户信息页，复制「访问密钥」"));
    getKeyLink.addEventListener("click", () => {
      openURL(st.links?.natfrp?.getKey || "https://www.natfrp.com/user/profile");
    });

    const keyInp = h("input", {
      type: "password",
      class: "np-inp",
      placeholder: tr("network.account.paste", "粘贴访问密钥"),
      value: st.keyInput,
      autocomplete: "off",
      spellcheck: "false",
      "aria-label": tr("network.account.accessKey", "樱花访问密钥"),
    });

    const connectBtn = h("button", {
      type: "button",
      class: "np-kbtn",
      disabled: st.connectingKey,
    },
      st.connectingKey ? h("span", { html: icon("spinner", "np-spin") }) : null,
      st.connectingKey ? tr("network.account.connecting", "连接中") : tr("network.account.connect", "连接"),
    );

    const errEl = h("div", { class: "np-auth-err" });
    function paintErr(msg) {
      if (msg) {
        errEl.replaceChildren(h("span", { html: icon("warn") }), h("span", { text: msg }));
      } else {
        errEl.replaceChildren();
      }
    }
    paintErr(errText);

    function syncConnectHold() {
      if (st.connectingKey) return;
      const empty = !st.keyInput.trim();
      setHold(connectBtn, empty ? tr("network.missingKey", "请粘贴访问密钥") : "", { target: keyInp, passive: true });
    }
    syncConnectHold();

    keyInp.addEventListener("input", () => {
      st.keyInput = keyInp.value;
      keyInp.classList.remove("is-bad");
      if (st.authErr.natfrp) {
        st.authErr.natfrp = "";
        paintErr("");
      }
      syncConnectHold();
    });

    async function doConnect() {
      if (st.connectingKey) return;
      const key = st.keyInput.trim();
      if (!key) {
        keyInp.classList.add("is-bad");
        shake(keyInp);
        keyInp.focus();
        return;
      }
      st.connectingKey = true;
      st.authErr.natfrp = "";
      renderDetail(0, "y");
      try {
        const res = await api.put("/api/accounts/natfrp/key", {
          accessKey: key,
          remember: st.rememberKey,
        });
        if (destroyed) return;
        st.connectingKey = false;
        st.keyInput = "";
        st.accounts.natfrp = res || { state: "connected", session: !st.rememberKey };
        paintViaMeta();
        renderDetail(0, "y");
        emitChange();
        await loadPlatformData("natfrp", false);
      } catch (e) {
        if (isLeft(e) || destroyed) return;
        st.connectingKey = false;
        st.authErr.natfrp = authFailure(e, tr("network.account.failed", "连接樱花穿透失败"));
        renderDetail(0, "y");
      }
    }

    connectBtn.addEventListener("click", doConnect);
    keyInp.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.isComposing) {
        e.preventDefault();
        doConnect();
      }
    });

    const saveSw = createSwitch({
      label: tr("network.account.remember", "记住密钥"),
      checked: st.rememberKey,
      tip: tr("network.account.rememberTip", "{tunnelKey}后续配置其他服务器时无需重复粘贴；可在「设置 → 内网穿透」中更换或删除。\n若关闭此项，当前隧道仍可正常使用（凭据随隧道单独保存），密钥只保留到 MineDeck 退出，重启后新建隧道时需重新输入。", { tunnelKey: words().tunnelKey() }),
      onChange: on => { st.rememberKey = on; },
    });

    const box = h("div", { class: "np-keyb" },
      h("div", { class: "np-keyb-head" }, h("span", { class: "np-lb", text: tr("network.account.keyTitle", "樱花访问密钥") }), getKeyLink),
      h("div", { class: "np-keyrow" }, keyInp, connectBtn),
      saveSw.el,
      errEl,
    );
    const ph = h("div", { class: "np-nph", text: tr("network.account.required", "请先连接账号，以加载并选择可用节点") });
    detailRefs = { keyInp, connectBtn };
    return h("div", { class: "np-auth-wrap" }, box, ph);
  }

  // ---- 节点卡片与已有隧道列表 ----
  function nodeShown(prov, node) {
    const f = st.filter[prov] || "all";
    if (f === "udp" && !node.udp) return false;
    if (f === "pub" && !isNatFrpPublicGame(node)) return false;
    const why = nodeBlockWhy(prov, node, prov === "natfrp" && st.publicGame);
    if (why && why[0] !== "pub" && !st.show[why[0]]) return false;
    const q = (st.q[prov] || "").trim().toLowerCase();
    if (!q) return true;
    const hay = `#${node.id} ${node.name || ""} ${node.comments || node.description || ""}`.toLowerCase();
    return hay.includes(q);
  }

  function isCurrentNode(node) {
    return st.swapMode && st.currentNodeId && Number(node.id) === Number(st.currentNodeId);
  }

  function buildNodeCard(prov, node) {
    const why = nodeBlockWhy(prov, node, prov === "natfrp" && st.publicGame);
    const isCurrent = isCurrentNode(node);
    const on = !why && !isCurrent && Number(st.selectedNode[prov]) === Number(node.id);
    const desc = node.comments || node.description || "";
    const tip = isCurrent
      ? tr("network.nodes.currentTip", "当前隧道正在使用此节点")
      : why
        ? why[1]
        : `${prov === "openfrp" ? `#${node.id} ` : ""}${node.name}${desc ? "\n" + desc : ""}`;

    const card = h("button", {
      type: "button",
      class: "np-nd" + (on ? " is-on" : "") + (why || isCurrent ? " is-off" : ""),
      "data-node": String(node.id),
    });
    setTip(card, tip);

    const statusTag = node.block === "offline"
      ? h("span", { class: "np-tag np-tag-bad", text: tr("network.nodes.offline", "离线") })
      : node.block === "full"
        ? h("span", { class: "np-tag np-tag-plain", text: tr("network.nodes.full", "满载") })
        : isCurrent
          ? h("span", { class: "np-tag np-tag-plain", text: tr("network.nodes.current", "当前") })
          : null;

    if (prov === "openfrp") {
      const tier = String(node.tier || "").toLowerCase();
      const tierTag = tier === "svip"
        ? h("span", { class: "np-tag np-tag-svip", text: "SVIP" })
        : tier === "vip"
          ? h("span", { class: "np-tag np-tag-vip", text: "VIP" })
          : null;
      const bw = fmtOpenFrpBW(node);
      const extTag = node.extAddress ? h("span", { class: "np-tag np-tag-warn", text: tr("network.nodes.extended", "扩展地址") }) : null;
      if (extTag) setTip(extTag, tr("network.nodes.extendedTip", "主地址受限时，需使用扩展地址连接"));
      card.append(
        h("div", { class: "np-nd-r1" },
          tierTag,
          h("span", { class: "np-nd-name" }, h("span", { class: "np-nd-id", text: `#${node.id}` }), node.name || ""),
          statusTag,
        ),
        h("div", { class: "np-nd-desc is-one", text: desc || "\u00A0" }),
        h("div", { class: "np-nd-r3" },
          bw ? h("span", { class: "np-tag np-tag-good", text: bw }) : null,
          node.udp ? h("span", { class: "np-tag np-tag-plain", text: "UDP" }) : null,
          node.https ? h("span", { class: "np-tag np-tag-plain", text: "HTTPS" }) : null,
          node.needRealname && Number(node.region) !== 1 ? h("span", { class: "np-tag np-tag-warn", text: tr("network.nodes.verified", "实名") }) : null,
          extTag,
        ),
      );
    } else {
      const pub = isNatFrpPublicGame(node);
      card.append(
        h("div", { class: "np-nd-r1" },
          h("span", { class: "np-nd-name", text: node.name || `#${node.id}` }),
          pub ? h("span", { class: "np-tag np-tag-pub", text: tr("network.nodes.publicGame", "公开游戏") }) : null,
          node.udp === false ? h("span", { class: "np-tag np-tag-bad", text: tr("network.nodes.noUdp", "无 UDP") }) : null,
          node.beta ? h("span", { class: "np-tag np-tag-warn", text: "BETA" }) : null,
          statusTag,
        ),
        h("div", { class: "np-nd-desc", text: desc || "\u00A0" }),
      );
    }

    card.addEventListener("click", () => {
      if (why || isCurrent) return;
      st.selectedNode[prov] = Number(st.selectedNode[prov]) === Number(node.id) ? null : Number(node.id);
      if (detailRefs.listEl) {
        detailRefs.listEl.querySelectorAll(".np-nd").forEach(el => {
          el.classList.toggle("is-on", Number(el.dataset.node) === Number(st.selectedNode[prov]));
        });
      }
      if (detailRefs.msgEl) detailRefs.msgEl.classList.remove("is-show");
      emitChange();
    });
    return card;
  }

  function buildNodeGroups(prov) {
    const list = st.nodes[prov] || [];
    const groups = prov === "openfrp"
      ? openFrpRegions().map(r => ({
        title: r.title,
        sub: r.sub,
        all: list.filter(n => (r.id === 1 ? Number(n.region) === 1 : r.id === 2 ? Number(n.region) === 2 : Number(n.region) !== 1 && Number(n.region) !== 2)),
      }))
      : (() => {
        const hasVip = list.some(n => Number(n.vip) > 0);
        const specs = [
          { title: tr("network.nodes.standard", "普通节点（内地）"), match: n => !(Number(n.vip) > 0) && !!n.inland },
          { title: tr("network.nodes.standardTip", "普通节点（其他）"), match: n => !(Number(n.vip) > 0) && !n.inland },
        ];
        if (hasVip) {
          specs.push(
            { title: tr("network.nodes.vip", "VIP 节点（内地）"), match: n => Number(n.vip) > 0 && !!n.inland },
            { title: tr("network.nodes.vipTip", "VIP 节点（其他）"), match: n => Number(n.vip) > 0 && !n.inland },
          );
        }
        return specs.map(s => ({ title: s.title, sub: "", all: list.filter(s.match) }));
      })();

    const frag = document.createDocumentFragment();
    let totalShown = 0;
    for (const g of groups) {
      const shown = g.all.filter(n => nodeShown(prov, n));
      if (!shown.length) continue;
      totalShown += shown.length;
      const availCnt = shown.filter(n => !isCurrentNode(n) && !nodeBlockWhy(prov, n, prov === "natfrp" && st.publicGame)).length;
      frag.appendChild(h("div", { class: "np-ngrp" },
        h("div", { class: "np-ngh" },
          h("h4", { text: g.title }),
          g.sub ? h("span", { class: "np-ngh-sub", text: g.sub }) : null,
          h("span", { class: "np-ngh-cnt", text: tr("network.nodes.available", "{count} 个可用", { count: availCnt }) }),
        ),
        h("div", { class: "np-ncards" }, ...shown.map(n => buildNodeCard(prov, n))),
      ));
    }
    if (!totalShown) {
      frag.appendChild(h("div", { class: "np-empty", text: tr("network.nodes.noMatch", "没有匹配的节点") }));
    }
    return frag;
  }

  function buildTunnelRows(prov) {
    const raw = st.tunnels[prov] || [];
    const q = (st.q[prov] || "").trim().toLowerCase();
    const list = raw.filter(t => !q || `${t.name || ""} ${t.nodeName || ""} ${t.proxyId || ""}`.toLowerCase().includes(q));
    const frag = document.createDocumentFragment();
    if (!list.length) {
      frag.appendChild(h("div", { class: "np-empty", text: tr("network.nodes.noTunnel", "平台上没有匹配的隧道") }));
      return frag;
    }
    for (const t of list) {
      const proto = String(t.type || "").toLowerCase();
      let bad = "";
      if (t.banned) {
        // 旧响应只有 banned，缺少原因时用通用结论代替，不能再把它当作原因重复显示。
        const reason = t.bannedReason ?? (t.banned === "已被平台封禁" ? "" : t.banned);
        bad = reason
          ? tr("network.nodes.occupied", "这条隧道已被平台封禁：{reason}", { reason: msgText(t.bannedReasonMsg, reason) })
          : msgText(t.bannedMsg, tr("network.nodes.banned", "这条隧道已被平台封禁"));
      } else if (proto === "udp") {
        bad = tr("network.nodes.udp", "此为 UDP 隧道（通常用于语音），游戏联机需使用 TCP 隧道；语音隧道可在创建服务器后于「联机」页添加");
      } else if (proto !== "tcp") {
        bad = proto ? tr("network.nodes.protocol", "此为 {protocol} 隧道，游戏联机需使用 TCP 隧道", { protocol: proto.toUpperCase() }) : tr("network.nodes.noProtocol", "游戏联机需使用 TCP 隧道");
      } else if (t.imported) bad = tr("network.nodes.imported", "此隧道已导入 MineDeck，请勿重复绑定");
      else if (Number(t.localPort) !== Number(st.port)) {
        bad = tr("network.nodes.mismatch", "本地端口为 {tunnelPort}，与当前服务器端口 {serverPort} 不一致；请先在平台将本地端口改为 {serverPort}", {
          tunnelPort: String(t.localPort), serverPort: String(st.port),
        });
      }

      const node = t.nodeName || (t.nodeId ? tr("network.nodes.fallback", "节点 #{nodeId}", { nodeId: String(t.nodeId) }) : "");
      const port = String(t.localPort);
      const on = !bad && String(st.selectedTunnel[prov]) === String(t.proxyId);
      const row = h("button", {
        type: "button",
        class: "np-trow" + (on ? " is-on" : "") + (bad ? " is-off" : ""),
        "data-proxy": String(t.proxyId),
      },
        h("span", { class: "np-trow-name", text: t.name || `#${t.proxyId}` }),
        proto ? h("span", { class: "np-tag np-tag-plain", text: proto.toUpperCase() }) : null,
        h("span", { class: "np-trow-sp" }),
        h("span", { class: "np-trow-meta", text: node
          ? tr("network.nodes.localPort", "{node} · 本地端口 {port}", { node, port })
          : tr("network.nodes.portOnly", "本地端口 {port}", { port }) }),
      );
      setTip(row, bad || tr("network.nodes.use", "使用此隧道"));
      row.addEventListener("click", () => {
        if (bad) return;
        st.selectedTunnel[prov] = String(st.selectedTunnel[prov]) === String(t.proxyId) ? "" : String(t.proxyId);
        if (detailRefs.listEl) {
          detailRefs.listEl.querySelectorAll(".np-trow").forEach(el => {
            el.classList.toggle("is-on", el.dataset.proxy === String(st.selectedTunnel[prov]));
          });
        }
        if (detailRefs.msgEl) detailRefs.msgEl.classList.remove("is-show");
        emitChange();
      });
      frag.appendChild(row);
    }
    return frag;
  }

  // 初次打开、切换列表和刷新共用一套状态，错误详情仍保留后端原文。
  function paintPlatformList(el, prov, tab) {
    const tunnels = tab === "use";
    const data = tunnels ? st.tunnels[prov] : st.nodes[prov];
    const err = tunnels ? st.tunErr[prov] : st.err[prov];
    if (st.loading[prov] && !data) {
      el.replaceChildren(skeletonRows({ count: 4 }));
    } else if (err) {
      const provider = prov !== "openfrp" ? sakura
        : !language || language.lang === "zh-CN" ? ` ${openFrp} ` : openFrp;
      const title = tunnels
        ? tr("network.list.tunnelFailed", "加载{provider}隧道列表失败", { provider })
        : tr("network.list.nodeFailed", "加载{provider}节点失败", { provider });
      const state = errorState(title, platformFailure(err), { onRetry: () => loadPlatformData(prov, true) });
      el.replaceChildren(...(state ? [state] : []));
    } else {
      el.replaceChildren(tunnels ? buildTunnelRows(prov) : buildNodeGroups(prov));
    }
  }

  function renderListContents(prov, dir = 0) {
    const listEl = detailRefs.listEl;
    if (!listEl) return;
    const renderFn = el => paintPlatformList(el, prov, st.swapMode ? "new" : (st.tab[prov] || "new"));
    swapBatch(listEl, renderFn, { dir, scrollContainer: detailRefs.scroll?.list || listEl }).then(() => {
      detailRefs.scroll?.paint();
    });
  }

  function buildNodeBody(prov) {
    const tab = st.swapMode ? "new" : (st.tab[prov] || "new");
    const frag = document.createDocumentFragment();

    if (tab === "new") {
      const filters = [["all", tr("network.list.all", "全部")], ["udp", tr("network.list.udp", "支持 UDP")], ...(prov === "natfrp" ? [["pub", tr("network.list.public", "公开游戏")]] : [])];
      const nfilsEl = h("div", { class: "np-nfils" });
      const nfhl = h("i", { class: "np-nfhl", "aria-hidden": "true" });
      nfilsEl.appendChild(nfhl);
      const nfBtns = filters.map(([val, lbl]) => {
        const b = h("button", {
          type: "button",
          class: "np-nf" + ((st.filter[prov] || "all") === val ? " is-on" : ""),
          text: lbl,
          "data-nfil": val,
        });
        b.addEventListener("click", () => {
          const prev = st.filter[prov] || "all";
          if (prev === val) return;
          const idxPrev = filters.findIndex(x => x[0] === prev);
          const idxNext = filters.findIndex(x => x[0] === val);
          st.filter[prov] = val;
          nfBtns.forEach(x => x.classList.toggle("is-on", x.dataset.nfil === val));
          filSlider.place(true);
          renderListContents(prov, idxNext > idxPrev ? 1 : -1);
        });
        nfilsEl.appendChild(b);
        return b;
      });
      const filSlider = createSlider(nfilsEl, { indicator: nfhl, itemSelector: ".np-nf.is-on", axis: "x" });
      activeSliders.push(filSlider);

      const mkCk = (key, lbl, tip) => {
        const ck = h("button", {
          type: "button",
          role: "checkbox",
          class: "np-ck" + (st.show[key] ? " is-on" : ""),
          "aria-checked": String(!!st.show[key]),
          "data-ck": key,
        },
          h("span", { class: "np-ck-bx", html: icon("check") }),
          h("span", { text: lbl }),
        );
        setTip(ck, tip);
        ck.addEventListener("click", () => {
          st.show[key] = !st.show[key];
          ck.classList.toggle("is-on", st.show[key]);
          ck.setAttribute("aria-checked", String(st.show[key]));
          renderListContents(prov, 0);
        });
        return ck;
      };

      const pubWrap = prov === "natfrp"
        ? (() => {
          const sw = createSwitch({
            label: tr("network.list.recruit", "公开招人"),
            checked: st.publicGame,
            tip: tr("network.publicTip", "发布到论坛、服务器列表、QQ 大群，或在 B 站、抖音宣传招人的服务器需开启；樱花穿透规定此类服务器仅限使用公开游戏节点，违规使用将被封号。仅熟人联机无需开启"),
            onChange: on => {
              st.publicGame = on;
              if (on && st.selectedNode.natfrp) {
                const chosen = (st.nodes.natfrp || []).find(n => Number(n.id) === Number(st.selectedNode.natfrp));
                if (chosen && !isNatFrpPublicGame(chosen)) st.selectedNode.natfrp = null;
              }
              emitChange();
              renderListContents("natfrp", 0);
            },
          });
          return h("span", { class: "np-pub-wrap" }, sw.el);
        })()
        : null;

      frag.appendChild(h("div", { class: "np-nfil" },
        nfilsEl,
        h("span", { class: "np-nfil-sp" }),
        mkCk("full", tr("network.list.full", "满载"), tr("network.list.showFull", "显示满载节点（不可选）")),
        mkCk("off", tr("network.list.offline", "离线"), tr("network.list.showOffline", "显示离线节点（不可选）")),
        mkCk("perm", tr("network.list.forbidden", "无权限"), tr("network.list.showForbidden", "显示无权限节点（不可选）")),
        pubWrap,
      ));
    }

    const listEl = h("div", { class: "np-nlist" });
    const wrapEl = h("div", { class: "np-nwrap" }, listEl);
    const sc = attachVScroll(wrapEl);
    activeScrolls.push(sc);
    detailRefs.listEl = listEl;
    detailRefs.wrapEl = wrapEl;
    detailRefs.scroll = sc;

    paintPlatformList(listEl, prov, tab);
    requestAnimationFrame(() => sc.paint());

    frag.appendChild(sc.wrap);
    return frag;
  }

  function buildConnectedPanel(prov) {
    const tab = st.swapMode ? "new" : (st.tab[prov] || "new");
    const newTip = prov === "openfrp"
      ? tr("network.list.createOpen", "在 OpenFrp 自动创建隧道：本地端口 {port}，公网端口将在节点允许范围内自动分配，其余保持平台默认", { port: String(st.port) })
      : tr("network.list.createSakura", "在樱花穿透自动创建隧道：本地端口 {port}，公网端口由平台自动分配，其余保持平台默认", { port: String(st.port) });

    function labelControls(mode) {
      const search = mode === "use" ? tr("network.list.searchTunnels", "搜索隧道") : tr("network.list.searchNodes", "搜索节点");
      const reload = mode === "use" ? tr("network.list.reloadTunnels", "刷新隧道列表") : tr("network.list.reloadNodes", "刷新节点列表");
      searchInp.placeholder = search;
      searchInp.setAttribute("aria-label", search);
      refreshBtn.setAttribute("aria-label", reload);
      setTip(refreshBtn, reload);
    }

    const seg = st.swapMode ? null : createSeg({
      size: "pill",
      label: tr("network.list.mode", "隧道方式"),
      value: tab,
      options: [
        { value: "new", label: tr("network.list.new", "新建隧道"), tip: newTip },
        { value: "use", label: tr("network.list.existing", "已有隧道"), tip: tr("network.list.existingTip", "从平台已创建的隧道中选择一条绑定到当前服务器") },
      ],
      onChange: (nextVal, prevVal) => {
        st.tab[prov] = nextVal;
        labelControls(nextVal);
        msgEl.classList.remove("is-show");
        emitChange();
        swapItems(nbodyEl, el => {
          for (const sc of activeScrolls) sc.destroy();
          activeScrolls = [];
          for (const sl of activeSliders) sl.destroy();
          activeSliders = [];
          el.replaceChildren(buildNodeBody(prov));
        }, { dir: nextVal === "use" ? 1 : -1, axis: "x" });
      },
    });
    if (seg) activeSegs.push(seg);

    const msgEl = h("span", { class: "np-nmsg" });
    const searchInp = h("input", {
      type: "text",
      value: st.q[prov] || "",
      autocomplete: "off",
      spellcheck: "false",
    });
    searchInp.addEventListener("input", () => {
      st.q[prov] = searchInp.value;
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => {
        if (!destroyed) renderListContents(prov, 0);
      }, 180);
    });

    const refreshBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      html: icon("refresh"),
    });
    labelControls(tab);
    refreshBtn.addEventListener("click", () => spinWhile(refreshBtn, () => loadPlatformData(prov, true)));

    const snapOf = () => ({
      tab: st.swapMode ? "new" : (st.tab[prov] || "new"),
      swapMode: st.swapMode,
      currentNodeId: st.currentNodeId,
      selectedNode: st.selectedNode[prov],
      selectedTunnel: st.selectedTunnel[prov],
      nodes: st.nodes[prov] || [],
      tunnels: st.tunnels[prov] || [],
      publicGame: st.publicGame,
    });

    const swapLeft = st.swapMode && typeof opts.renderBarLeft === "function";
    let leftSlot = swapLeft ? opts.renderBarLeft(prov, snapOf()) : (seg ? seg.el : null);

    let rightSlot = null;
    let refreshBarRight = null;
    if (typeof opts.renderBarRight === "function") {
      rightSlot = h("div", { class: "np-bar-right" });
      refreshBarRight = () => {
        const node = opts.renderBarRight(prov, snapOf());
        if (Array.isArray(node)) rightSlot.replaceChildren(...node.filter(Boolean));
        else if (node) rightSlot.replaceChildren(node);
        else rightSlot.replaceChildren();
      };
      refreshBarRight();
    }
    // rerender() 还是这一页时只换顶栏两头（宿主那边忙了、字变了），节点列表、滚动位置、搜索框和焦点都不动
    const refreshBar = () => {
      if (swapLeft && leftSlot) {
        const next = opts.renderBarLeft(prov, snapOf());
        if (next) {
          leftSlot.replaceWith(next);
          leftSlot = next;
        }
      }
      if (refreshBarRight) refreshBarRight();
    };

    const nbodyEl = h("div", { class: "np-nbody" });
    detailRefs = { msgEl, searchInp, refreshBtn, nbodyEl, refreshBarRight, refreshBar };
    nbodyEl.replaceChildren(buildNodeBody(prov));

    return h("div", { class: "np-panel" },
      h("div", { class: "np-nbar" },
        leftSlot,
        msgEl,
        h("label", { class: "np-nsearch" }, h("span", { html: icon("search") }), searchInp),
        refreshBtn,
        rightSlot,
      ),
      nbodyEl,
    );
  }

  // 详情页「联机」不在换节点时，这个平台上绑着隧道的话右边是宿主画的已绑隧道卡
  const boundSlot = () => mode === "manage" && !st.swapMode && typeof opts.renderBound === "function";

  // 右边是哪一种视图。rerender() 拿它和已经换上的比：同一种就地换，换了才整块淡出淡入
  function viewKey(bound) {
    const v = effectiveVia();
    if (v === "lan") return "lan";
    if (bound) return `bound:${v}`;
    if (!st.local) return "readonly";
    if (st.accounts[v]?.state !== "connected") return `auth:${v}`;
    return `list:${v}:${st.swapMode ? "swap" : "pick"}`;
  }

  function buildDetailNode() {
    const v = effectiveVia();
    const bound = v !== "lan" && boundSlot()
      ? opts.renderBound(v, { accounts: st.accounts, overviews: st.overviews })
      : null;
    detailKey = viewKey(!!bound);
    if (v === "lan") return buildLanSplit();
    if (bound) return bound;
    if (!st.local) return buildLanReadOnlyView();
    const acct = st.accounts[v] || { state: "none" };
    if (acct.state !== "connected") {
      return v === "openfrp" ? buildOpenFrpConnectView() : buildNatFrpKeyView();
    }
    return buildConnectedPanel(v);
  }

  function renderDetail(dir = 0, axis = "x") {
    if (destroyed) return;
    const tok = {};
    detailSwap = tok;
    swapItems(vdetEl, el => {
      detailSwap = null;
      clearDetailHelpers();
      el.replaceChildren(buildDetailNode());
    }, { dir, axis }).then(() => { if (detailSwap === tok) detailSwap = null; });
  }

  // ---- 数据加载 ----
  // 自己点的刷新是现向平台要的，自动取的可能是后端存着的旧数据：刷新在路上、或者发出以后又刷新过的，自动取到的不用
  const platAsk = {}; // 平台 → { n: 刷新过几次, on: 正在刷新 }
  async function loadPlatformData(prov, refresh = false) {
    if (destroyed || !st.local) return;
    const ask = platAsk[prov] ||= { n: 0, on: false };
    if (refresh) { ask.n++; ask.on = true; }
    const my = ask.n;
    const qs = refresh ? "?refresh=1" : "";
    st.loading[prov] = true;
    st.err[prov] = null;
    st.tunErr[prov] = null;
    const blank = !st.nodes[prov] || !st.tunnels[prov];
    if (effectiveVia() === prov && detailRefs.listEl && blank) {
      renderListContents(prov, 0);
    }
    const job = Promise.allSettled([
      api.get(`/api/accounts/${prov}/overview${qs}`),
      api.get(`/api/accounts/${prov}/nodes${qs}`),
      api.get(`/api/accounts/${prov}/tunnels${qs}`),
    ]);
    // 上次没取到、点了重试的：列表已经换成骨架，又马上失败的话一闪而过，看不出点过
    const [ovRes, ndRes, tnRes] = await (refresh && blank ? atLeast(job) : job);
    if (destroyed || my !== ask.n || (!refresh && ask.on)) return;
    if (refresh) ask.on = false;
    const errs = [ovRes, ndRes, tnRes].filter(r => r.status === "rejected").map(r => r.reason);
    if (errs.some(isLeft)) return;
    if (errs.some(e => e && (e.status === 409 || e.fields?.reason === "expired"))) {
      st.loading[prov] = false;
      await fetchAccounts();
      return;
    }
    st.loading[prov] = false;
    if (ovRes.status === "fulfilled" && ovRes.value) {
      st.overviews[prov] = ovRes.value;
    }
    if (ndRes.status === "fulfilled") {
      st.nodes[prov] = Array.isArray(ndRes.value?.nodes) ? ndRes.value.nodes : [];
      st.err[prov] = null;
    } else {
      st.err[prov] = ndRes.reason;
    }
    if (tnRes.status === "fulfilled") {
      st.tunnels[prov] = Array.isArray(tnRes.value?.tunnels) ? tnRes.value.tunnels : [];
      st.tunErr[prov] = null;
    } else {
      st.tunnels[prov] = null;
      st.tunErr[prov] = tnRes.reason;
    }
    paintViaMeta();
    if (effectiveVia() === prov) {
      if (detailRefs.listEl) renderListContents(prov, 0);
      else renderDetail(0, "y");
      if (detailRefs.refreshBarRight) detailRefs.refreshBarRight();
    }
    emitChange();
  }

  async function fetchAccounts() {
    if (destroyed) return;
    try {
      const res = await api.get("/api/accounts");
      if (destroyed) return;
      applyAccounts(res);
      paintViaMeta();
      const v = effectiveVia();
      if (v !== "lan") {
        if (st.local && st.accounts[v]?.state === "connected") {
          await loadPlatformData(v, false);
        } else {
          renderDetail(0, "y");
        }
      }
      emitChange();
      // 顺带为已连接但当前未切过去的平台补一份用户名/用户组概览
      if (st.local) {
        for (const p of ["openfrp", "natfrp"]) {
          if (p !== v && st.accounts[p]?.state === "connected" && !st.overviews[p]) {
            api.get(`/api/accounts/${p}/overview`).then(ov => {
              if (!destroyed && ov) {
                st.overviews[p] = ov;
                paintViaMeta();
              }
            }).catch(() => {});
          }
        }
      }
    } catch (e) {
      if (!isLeft(e) && !destroyed) {
        paintViaMeta();
        emitChange();
      }
    }
  }

  // say 是自己点的「重新检测」：没取到要说一声。自动取的不说，都留着上次的
  const ifOrder = inOrder(); // 定时、切回窗口、自己点的都会取：先发后到的不盖新的
  async function fetchInterfaces(animate = false, say = false) {
    // 「直连」那块不显示局域网地址：不轮询网卡，也免得网卡变化触发重画、打断公网端口框的输入
    if (destroyed || publicHostInfo().direct) return;
    const n = ifOrder.ask();
    try {
      const res = await api.get("/api/net/interfaces");
      if (destroyed || !res || !ifOrder.use(n)) return;
      const nextLan = Array.isArray(res.lanIps) ? res.lanIps : [];
      const nextVlan = Array.isArray(res.vlans) ? res.vlans : [];
      const sameVlan = JSON.stringify(nextVlan) === JSON.stringify(st.vlans);
      const sameLan = JSON.stringify(nextLan) === JSON.stringify(st.lanIps);
      st.lanIps = nextLan;
      st.vlans = nextVlan;
      if (effectiveVia() === "lan") {
        if (!sameLan) {
          refreshAddressPane();
          return;
        }
        const vlan = detailRefs.vlan;
        if (vlan && (!sameVlan || animate)) {
          // 空提示和内容一起换，不等行的入场动画播完，否则会和新出现的行同时显示
          const update = el => {
            el.replaceChildren(...buildVlanRowNodes());
            vlan.empty.classList.toggle("is-gone", st.vlans.length > 0);
          };
          if (animate) await swapBatch(vlan.rows, update, { dir: 0 });
          else update(vlan.rows);
          if (detailRefs.vlan === vlan) vlan.scroll.paint();
        }
      }
    } catch (e) {
      if (say && !destroyed && !e.needLogin) toastErr(tr("network.validation.detectFailed", "无法检测虚拟局域网"), e);
    }
  }

  function onWindowFocus() {
    if (!destroyed && effectiveVia() === "lan") fetchInterfaces(false);
  }
  const offFocus = opts.ctx?.on
    ? opts.ctx.on(window, "focus", onWindowFocus)
    : (() => {
        window.addEventListener("focus", onWindowFocus);
        return () => window.removeEventListener("focus", onWindowFocus);
      })();
  let polling = false; // 上一轮没回来就不再发：向导里回了 401 的会一直等到重新登录，登录框开多久就攒多少
  netPollTimer = setInterval(async () => {
    if (polling || destroyed || document.hidden || effectiveVia() !== "lan") return;
    polling = true;
    try { await fetchInterfaces(false); } finally { polling = false; }
  }, 5000);

  // ---- 对外方法 ----
  function getValue() {
    const v = effectiveVia();
    const rPortStr = st.remotePort.trim();
    const lockFrps = (st.proxy || !st.local) && mode === "pick";
    let tunnel = null;
    if (v === "lan") {
      if (st.frpsOn && frpsHost() && !lockFrps) {
        tunnel = { provider: "custom", remotePort: rPortStr ? Number(rPortStr) : st.port };
      }
    } else if (st.local && st.accounts[v]?.state === "connected") {
      const tab = st.swapMode ? "new" : (st.tab[v] || "new");
      if (tab === "new" && st.selectedNode[v] != null) {
        tunnel = {
          provider: v,
          node: Number(st.selectedNode[v]),
          ...(v === "natfrp" && st.publicGame ? { publicGame: true } : {}),
        };
      } else if (tab === "use" && st.selectedTunnel[v]) {
        tunnel = { provider: v, proxyId: String(st.selectedTunnel[v]) };
      }
    }
    return {
      via: v,
      lanBroadcast: st.lanBroadcastHold ? false : st.lanBroadcast,
      frpsOn: lockFrps ? false : st.frpsOn,
      remotePort: rPortStr,
      tunnel,
    };
  }

  function getWhy() {
    const v = effectiveVia();
    if (v === "lan") {
      const lockFrps = (st.proxy || !st.local) && mode === "pick";
      if (!lockFrps && st.frpsOn && frpsHost() && !remotePortOk(st.remotePort)) {
        return tr("network.validation.invalidPort", "公网端口需为 1～65535 的整数");
      }
      return "";
    }
    if (!st.local) return localOnly("selectNode");
    if (st.accounts[v]?.state !== "connected") {
      return v === "openfrp" ? tr("network.validation.pending", "请先完成 OpenFrp 授权连接") : tr("network.validation.signIn", "请先连接账号，以加载并选择可用节点");
    }
    const tab = st.swapMode ? "new" : (st.tab[v] || "new");
    if (tab === "new") return st.selectedNode[v] != null ? "" : tr("network.validation.node", "请先选择节点");
    return st.selectedTunnel[v] ? "" : tr("network.validation.tunnel", "请先选择隧道");
  }

  function validate() {
    const v = effectiveVia();
    if (v === "lan") {
      const lockFrps = (st.proxy || !st.local) && mode === "pick";
      if (!lockFrps && st.frpsOn && frpsHost() && !remotePortOk(st.remotePort)) {
        st.remoteBad = true;
        if (detailRefs.remoteInp) {
          detailRefs.remoteInp.classList.add("is-bad");
          shake(detailRefs.remoteInp);
          detailRefs.remoteInp.focus();
        }
        if (detailRefs.fmsgEl) detailRefs.fmsgEl.textContent = frpsBad;
        return { ok: false, why: frpsBad };
      }
      return { ok: true, why: "" };
    }
    if (!st.local) {
      return { ok: false, why: localOnly("selectNode") };
    }
    if (st.accounts[v]?.state !== "connected") {
      const why = v === "openfrp" ? tr("network.validation.auth", "请先完成 OpenFrp 授权连接") : tr("network.validation.sakura", "请先连接樱花穿透账号");
      if (detailRefs.keyInp) {
        detailRefs.keyInp.classList.add("is-bad");
        shake(detailRefs.keyInp);
        detailRefs.keyInp.focus();
      } else if (detailRefs.authBtn) {
        shake(detailRefs.authBtn);
      }
      return { ok: false, why };
    }
    const tab = st.swapMode ? "new" : (st.tab[v] || "new");
    if (tab === "new" && st.selectedNode[v] == null) {
      const why = tr("network.validation.nodeMissing", "请先选择节点");
      if (detailRefs.msgEl) {
        detailRefs.msgEl.textContent = why;
        detailRefs.msgEl.classList.add("is-show");
      }
      if (detailRefs.wrapEl || detailRefs.listEl) shake(detailRefs.wrapEl || detailRefs.listEl);
      return { ok: false, why };
    }
    if (tab === "use" && !st.selectedTunnel[v]) {
      const why = tr("network.validation.tunnelMissing", "请先选择隧道");
      if (detailRefs.msgEl) {
        detailRefs.msgEl.textContent = why;
        detailRefs.msgEl.classList.add("is-show");
      }
      if (detailRefs.wrapEl || detailRefs.listEl) shake(detailRefs.wrapEl || detailRefs.listEl);
      return { ok: false, why };
    }
    return { ok: true, why: "" };
  }

  // appInfo 变了（比如在设置里改了公网地址）：卡片上的名字和左边那块跟着换；
  // 签名没变（还都是局域网或还都是直连）就什么都不动，免得整块重建让输入框失焦
  function syncPublicHost() {
    if (destroyed) return;
    const pub = publicHostInfo();
    const sig = pubSigOf(pub);
    if (sig === lastPubSig) return;
    lastPubSig = sig;
    // 直连期间不轮询网卡。恢复局域网时使用此次程序信息中的地址，忽略切换前发出的网卡请求。
    ifOrder.use(ifOrder.ask());
    if (!pub.direct) {
      const info = appInfo.value;
      if (Array.isArray(info?.lanIps)) st.lanIps = info.lanIps.slice();
      if (Array.isArray(info?.vlans)) st.vlans = info.vlans.slice();
    }
    paintViaMeta();
    refreshAddressPane();
  }

  let offCtx = null;
  let offPubSub = null;
  function destroy() {
    if (destroyed) return;
    destroyed = true;
    const off = offCtx;
    offCtx = null;
    if (off) off();
    if (offPubSub) { offPubSub(); offPubSub = null; }
    stopAuthPoll();
    clearInterval(netPollTimer);
    clearTimeout(searchTimer);
    offFocus();
    viaSlider.destroy();
    clearDetailHelpers();
  }
  if (opts.ctx?.sub) {
    let ctxAlive = false;
    offCtx = opts.ctx.sub({
      subscribe: () => {
        ctxAlive = true;
        return () => {
          offCtx = null;
          destroy();
        };
      },
    }, () => {});
    if (!ctxAlive) destroy();
  }
  // appInfo 变了面板自己跟着换（做法说明 12-19 第二节）；没有 ctx 的宿主（夹具页）靠外面调 syncPublicHost()
  if (!destroyed && opts.ctx && typeof opts.ctx.sub === "function") {
    offPubSub = opts.ctx.sub(appInfo, () => syncPublicHost());
  }

  // 初始渲染 + 后台拉取账户与网卡
  paintViaMeta();
  vdetEl.replaceChildren(buildDetailNode());
  if (!destroyed) {
    requestAnimationFrame(() => { if (!destroyed) viaSlider.place(false); });
    fetchAccounts();
    if (!st.lanIps.length) fetchInterfaces(false);
  }

  return {
    el: rootEl,
    getValue,
    getWhy,
    validate,
    // 端口知不知道变了（代理端第一次启动后知道了）：只有「直连」那块看它，换一下左边
    setPortKnown(known) {
      if (destroyed) return;
      const k = known !== false;
      if (k === st.portKnown) return;
      st.portKnown = k;
      if (publicHostInfo().direct) refreshAddressPane();
    },
    setPort(port) {
      if (destroyed) return;
      const n = Number(port) || 25565;
      if (n === st.port) return;
      st.port = n;
      // 端口变化后，校验已有隧道选择是否仍然匹配
      for (const p of ["openfrp", "natfrp"]) {
        if (st.selectedTunnel[p]) {
          const hit = (st.tunnels[p] || []).find(t => String(t.proxyId) === String(st.selectedTunnel[p]));
          if (hit && Number(hit.localPort) !== n) st.selectedTunnel[p] = "";
        }
      }
      renderDetail(0, "y");
      emitChange();
    },
    setProxy(isProxy) {
      if (destroyed) return;
      const next = !!isProxy;
      if (next === st.proxy) return;
      st.proxy = next;
      paintViaMeta();
      renderDetail(0, "y");
      emitChange();
    },
    setLocal(nextLocal) {
      if (destroyed) return;
      const next = nextLocal !== false;
      if (next === st.local) return;
      st.local = next;
      paintViaMeta();
      renderDetail(0, "y");
      emitChange();
      if (st.local) fetchAccounts();
    },
    setLanBroadcast(on, holdReason) {
      if (destroyed) return;
      const hold = holdReason === undefined ? st.lanBroadcastHold : holdReason || "";
      if (st.lanBroadcast === !!on && st.lanBroadcastHold === hold) return;
      st.lanBroadcast = !!on;
      st.lanBroadcastHold = hold;
      if (!publicHostInfo().direct) refreshAddressPane();
    },
    setFrps(frpsCfg) {
      if (destroyed) return;
      const next = frpsConfig(frpsCfg);
      // 向导每次收到程序信息都传入全局设置。详情页还要同步独立隧道的实际服务端。
      if (mode === "pick" && next?.addr === st.frps?.addr && next?.port === st.frps?.port &&
          next?.tokenSet === st.frps?.tokenSet) return;
      st.frps = next;
      if (effectiveVia() === "lan") renderDetail(0, "y");
      emitChange();
    },
    setSwapMode(on, currentNodeId = 0) {
      if (destroyed) return;
      st.swapMode = !!on;
      st.currentNodeId = currentNodeId || 0;
      const v = effectiveVia();
      if (st.swapMode && v !== "lan" && st.selectedNode[v] === st.currentNodeId) {
        st.selectedNode[v] = null;
      }
      renderDetail(on ? 1 : -1, "x");
      if (st.swapMode && v !== "lan" && st.local && st.accounts[v]?.state === "connected" && !st.nodes[v] && !st.loading[v]) {
        loadPlatformData(v, false);
      }
    },
    setVia(nextVia) {
      if (destroyed) return;
      pickVia(nextVia);
    },
    setFrpsState({ frpsOn, remotePort } = {}) {
      if (destroyed) return;
      if (frpsOn !== undefined) st.frpsOn = !!frpsOn;
      if (remotePort !== undefined) st.remotePort = String(remotePort ?? "");
      if (effectiveVia() === "lan") renderDetail(0, "y");
    },
    paintMeta() {
      if (!destroyed) paintViaMeta();
    },
    syncPublicHost,
    rerender() {
      if (destroyed) return;
      paintViaMeta();
      // 整块换还在淡出：换上去的时候照那时的状态现画，不再换一次（再换会把淡了一半的打回去重淡，看着就是闪）
      if (detailSwap) return;
      // 给了 renderBound 却没给 hasBound：看不出视图换没换，照旧整块换（同 opts 那里的说法，2026-12-06 Carbon 复核 N3-2）
      if (boundSlot() && typeof opts.hasBound !== "function") {
        renderDetail(0, "y");
        return;
      }
      const key = viewKey(boundSlot() && !!opts.hasBound(effectiveVia()));
      if (key === detailKey && key.startsWith("list:")) {
        detailRefs.refreshBar?.();
      } else if (key === detailKey && key.startsWith("bound:")) {
        clearDetailHelpers();
        vdetEl.replaceChildren(buildDetailNode());
      } else {
        renderDetail(0, "y");
      }
    },
    getState() {
      return {
        via: effectiveVia(),
        local: st.local,
        swapMode: st.swapMode,
        accounts: st.accounts,
        overviews: st.overviews,
        nodes: st.nodes,
        tunnels: st.tunnels,
        links: st.links,
      };
    },
    refresh() {
      if (destroyed) return Promise.resolve();
      const v = effectiveVia();
      if (v === "lan") return fetchInterfaces(true);
      if (st.accounts[v]?.state === "connected") return loadPlatformData(v, true);
      return fetchAccounts();
    },
    destroy,
  };
}
