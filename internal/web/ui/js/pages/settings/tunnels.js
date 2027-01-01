// 全局设置 -> 内网穿透（按官方公开文档独立重写，MASTER 第 4.2、6、9、12 节；B5-01 ~ B5-05）。
// 上栏：OpenFrp、樱花穿透（natfrp）、自建 frps 三块平台账户卡 + OpenFrp OPENAPI 显眼注明条；
// 下栏：全部隧道总览（平台筛选片、已绑定跳联机页、未绑定可启停 / 就地改名 / 绑定到服务器 / 删除，两种都能看日志）。

import { api as rawApi, isLeft } from "../../core/api.js";
import { appInfo, servers } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, localOnly, words } from "../../core/env.js";
import * as host from "../../core/host.js";
import { reduced } from "../../core/motion.js";
import { connectHost, hostPort, isHeadless } from "../../core/public-host.js";
import * as router from "../../core/router.js";
import { atLeast } from "../../kit/busy.js";
import { confirm } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { setHold, setIdle } from "../../kit/hold.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { removeRow, swapBatch } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toast, toastErr } from "../../kit/toast.js";
import { takeLog } from "../../parts/tunnel-log.js";
import { icon } from "../../lib/icons.js";
import { tunnelAddr } from "../../parts/inst-util.js";

const PLAT = { openfrp: "OpenFrp", natfrp: "樱花穿透", custom: "自建 frps" };
const PFS = ["openfrp", "natfrp", "custom"];

const platIn = (k, l = " ", r = " ") =>
  (/^[A-Za-z0-9]/.test(PLAT[k] || "") ? l : "") + (PLAT[k] || k) + (/[A-Za-z0-9]$/.test(PLAT[k] || "") ? r : "");

const FALLBACK_LINKS = {
  openfrp: {
    console: "https://console.openfrp.net/",
    sign: "https://console.openfrp.net/",
    buy: [
      { title: "增值服务 / 会员与加量", url: "https://console.openfrp.net/premium" },
      { title: "账户中心", url: "https://account.naids.com/dashboard" },
    ],
  },
  natfrp: {
    console: "https://www.natfrp.com/tunnel/",
    sign: "https://www.natfrp.com/user/",
    getKey: "https://www.natfrp.com/user/profile",
    buy: [
      { title: "SakuraFrp 商店", url: "https://www.natfrp.com/shop" },
      { title: "隧道套餐", url: "https://www.natfrp.com/tunnel/shop" },
      { title: "用户中心", url: "https://www.natfrp.com/user/" },
      { title: "获取访问密钥", url: "https://www.natfrp.com/user/profile" },
      { title: "付款说明", url: "https://doc.natfrp.com/faq/payment.html" },
    ],
  },
};

const TIP = {
  openfrp: "OpenFrp 部分基于 OpenFrp OPENAPI（github.com/ZGIT-Network/OPENFRP-APIDOC）。此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持，MineDeck 本身的问题请到 GitHub Issues 反馈。\n签到与购买仅打开官方网页，MineDeck 不代签、不代下单。",
  natfrp: "连接后，可在新建向导与各服务器的「联机」页中直接创建或选用平台已有隧道。访问密钥通过系统加密保存在本机。\n签到与购买仅打开官方网页，MineDeck 不代签、不代下单。",
  frps: "仅在已有自建 frps 服务端时使用。配置后，在各服务器「联机」页开启「自建 frps」即可连接该服务端，每台服务器只需再指定一个公网端口。",
  auth: "通过 OpenFrp 远程授权连接。MineDeck 不会接收或保存账号密码。",
  signOF: "OpenFrp 签到需在官方控制台完成人机验证，MineDeck 不代签。\n点击将在浏览器中打开 console.openfrp.net。",
  signNF: "樱花穿透（SakuraFrp）签到需在官网登录后完成，访问密钥无法用于签到。\n点击将在浏览器中打开 www.natfrp.com/user/。",
  buy: "仅打开官方网页，MineDeck 不代下单、不代收款。",
  getKey: "在浏览器中打开樱花穿透官网的用户信息页，复制「访问密钥」",
  lost: "已保存的凭据在本机无法解密（可能已更换电脑或系统用户），请重新连接账户。",
  ro: "局域网访问时仅可查看连接状态；连接、签到、购买和自建 frps 的设置请在运行 MineDeck 的电脑上操作。",
  last: "隧道当前已停止，此处显示上次运行时获取的地址。樱花穿透与 OpenFrp 的地址通常保持不变，再次启动后将自动刷新。",
  broken: "凭据无法解密，请删除此隧道后在服务器「联机」页中重新配置。\n凭据加密绑定本机与当前系统用户，更换电脑或用户后无法解密。",
  list: "此处为全部隧道总览，日常管理请前往各服务器的「联机」页；点击已绑定的隧道行可前往对应服务器。",
  busyRen: "请先停止隧道，再修改名称",
  busyBind: "请先停止隧道，再绑定到服务器",
  busyDel: "请先停止隧道，再删除",
  needKey: "请粘贴访问密钥",
  noRun: "凭据无法解密，无法启动此隧道",
  natfrpTraffic: "樱花穿透官方接口未标明流量数值单位，此处按接口原值显示。",
  loadErr: "原有隧道与凭据仍保留在配置文件中，未被修改。在成功读取前无法添加、修改或删除隧道，以免覆盖原数据；处理后此处会自动刷新，也可点击「重试」。",
};

function frpcStepsTip(info) {
  const base = (info && info.base) || "D:\\MineDeck";
  const sep = base.includes("/") && !base.includes("\\") ? "/" : "\\";
  const dir = base.replace(/[\\/]+$/, "") + sep + "runtimes" + sep + "frpc" + sep + "natfrp";
  return "启动樱花穿透的隧道时，MineDeck 会按这台电脑的系统从樱花官方下载 frpc，并核对官方给出的校验值，无需自己下载。\n"
    + "樱花发布新版本后，下次启动隧道时自动更换；未能更换时继续使用原来的，原因写在隧道日志中。\n"
    + `自动下载一直不成功时，可按隧道日志中写明的文件名，从樱花管理面板的「软件下载」下载后放入 ${dir}。\n`
    + words().frpcGone + "\n"
    + "OpenFrp 与自建 frps 所需的 frpc 同样由 MineDeck 自动下载。";
}

function makeIcon(name, cls = "") {
  const wrap = h("span", { html: icon(name, cls) });
  return wrap.firstElementChild;
}

function formatOpenFrpTraffic(mib) {
  if (typeof mib !== "number" || !Number.isFinite(mib)) return "—";
  if (mib >= 1024) return `剩余 ${(mib / 1024).toFixed(1)} GiB`;
  return `剩余 ${Math.max(0, Math.round(mib))} MiB`;
}

function formatNatFrpTraffic(tr) {
  if (!tr || typeof tr !== "object") return "—";
  const parts = [];
  if (typeof tr.today === "number" && Number.isFinite(tr.today)) {
    parts.push(`今日 ${tr.today.toLocaleString("en-US")}`);
  }
  if (typeof tr.left === "number" && Number.isFinite(tr.left)) {
    parts.push(`剩余 ${tr.left.toLocaleString("en-US")}`);
  }
  return parts.length ? parts.join(" · ") : "—";
}

// B5-04 / #10：平台账户卡片的「已用 N / 上限 条」统一使用后端概览返回的 tunnelsOnPlatform
function formatTunnelUsage(ov) {
  if (!ov || typeof ov !== "object") return "—";
  const used = typeof ov.tunnelsOnPlatform === "number" ? ov.tunnelsOnPlatform : null;
  const lim = typeof ov.tunnelLimit === "number" && ov.tunnelLimit > 0 ? ov.tunnelLimit : 0;
  if (used !== null && lim > 0) return `已用 ${used} / ${lim} 条`;
  if (used !== null) return `已用 ${used} 条`;
  if (lim > 0) return `上限 ${lim} 条`;
  return "—";
}

function formatNatFrpSign(sign) {
  if (!sign || typeof sign !== "object") return "";
  if (sign.enabled === false) return "签到已关闭";
  return `${sign.signed ? "今日已签" : "今日未签"} · 连续 ${Number(sign.days) || 0} 天`;
}

function tierTagClass(ov) {
  const tier = String(ov?.tier || "").toLowerCase();
  const grp = String(ov?.group || "").toLowerCase();
  if (tier === "svip" || grp.includes("svip")) return "is-svip";
  if (tier === "vip" || grp.includes("vip")) return "is-vip";
  return "is-plain";
}

function displayAddrOf(t) {
  if (t.credBroken) return "";
  if (t.running && !t.online) return ""; // 这次还没连上：上次的地址这时连不进来，不拿它充数
  if (t.provider !== "custom") return tunnelAddr(t);
  if (!t.online && t.lastError) return "";
  if (t.publicAddr) return t.publicAddr;
  if (t.serverAddr && t.remotePort) {
    return hostPort(t.serverAddr, t.remotePort);
  }
  return "";
}

function tunState(t) {
  if (t.credBroken) return ["is-warn", "凭据无法解密", env.isLinux ? "凭据无法解密，请删除此隧道后在服务器「联机」页中重新配置。\n凭据加密保存，换机器或 secret.key 丢失后无法解密。" : TIP.broken];
  if (t.running && t.online) return ["is-ok", "运行中", ""];
  if (t.lastError) return ["is-bad", "连接失败", t.lastError]; // 开着的也算：没连上就报错了，frpc 还在重试
  if (t.running) return ["is-warm", "连接中", ""];
  return ["is-off", "已停止", ""];
}

// 没连上的原因，写在行里（凭据解不开的另说）
const tunErrOf = t => (!t.credBroken && !(t.running && t.online) && t.lastError) || "";

function makePill([cls, label, tip]) {
  return h("span", {
    class: `stn-pill ${cls}`,
    "data-pill": "1",
    "data-tip": tip || undefined,
  }, h("i"), label);
}

function frpsValidation(hostVal, portVal) {
  const hostStr = String(hostVal || "").trim();
  const portStr = String(portVal || "").trim();
  if (!hostStr) return ["host", "请填写 frps 地址"];
  if (/^https?:\/\//i.test(hostStr) || /\s/.test(hostStr)) {
    return ["host", "请填写域名或 IP，不要带协议或空格"];
  }
  if (!/^\d+$/.test(portStr) || +portStr < 1 || +portStr > 65535) {
    return ["port", "端口需在 1～65535 之间"];
  }
  return null;
}

export function mount(ctx) {
  const st = {
    local: appInfo.value ? appInfo.value.local !== false : true,
    canManage: appInfo.value ? (appInfo.value.canManage ?? appInfo.value.local) !== false : true,
    info: appInfo.value || null,
    serversList: Array.isArray(servers.value) ? servers.value : [],
    accounts: {
      openfrp: { state: "none", reason: "", lastError: "" },
      natfrp: { state: "none", reason: "", lastError: "" },
      links: FALLBACK_LINKS,
    },
    acctFirst: true, // 账户状态第一次还没读回来
    ov: {
      openfrp: { loading: false, data: null, err: "" },
      natfrp: { loading: false, data: null, err: "" },
    },
    natfrpForm: {
      key: "",
      busy: false,
      badMsg: "",
      replacing: false,
    },
    frps: {
      host: "",
      port: "7000",
      tokenSet: false,
      tokenBroken: false,
      h: "",
      p: "7000",
      tk: "",
      saving: false,
      bad: "",
      msg: "",
      inited: false,
    },
    // 公网地址（只在 Linux 无界面版出这一格，做法说明 12-19 第二节）
    pub: { host: "", h: "", saving: false, bad: false, msg: "", inited: false },
    tuns: [],
    tunsLoading: true,
    tunsErr: null,
    retrying: false,
    pf: "",
    lgId: "",
    authStarting: false,
    runPending: new Map(), // id -> "start" | "stop"
    deleting: new Set(), // 正在删的隧道编号：行随时可能重画，不能只记在那颗键上
  };

  let stopAuthPoll = null;
  let stopTunPoll = null;
  let stopLogStream = null;
  let logScroll = null;
  let saveFrpsPromise = null;
  let tunReqSeq = 0;
  let tunApplied = 0;
  let wantLog = takeLog(); // 联机页点「查看日志」过来的：列表读到以后打开这条的日志
  let listMode = "";
  let lastErrKey = "";

  const isDirtyFrps = () => {
    const f = st.frps;
    return (f.h.trim() !== f.host ? 1 : 0)
      + (f.p.trim() !== f.port ? 1 : 0)
      + (f.tk !== "" ? 1 : 0);
  };

  // 公网地址一格：只提交改过的项（和存着的值比）
  const pubDirty = () => (st.pub.h.trim() !== st.pub.host ? 1 : 0);

  const linksOf = prov => (st.accounts.links && st.accounts.links[prov]) || FALLBACK_LINKS[prov];
  const cntOf = prov => st.tuns.filter(t => t.provider === prov).length;
  const visTuns = () => st.tuns.filter(t => !st.pf || t.provider === st.pf);

  // ---- DOM 骨架 ----
  const root = h("div", { class: "stn" });

  // 上栏：三张平台账户卡 + 底部 OpenFrp OPENAPI 显眼声明
  const accSec = h("section", { class: "stn-acc", "aria-label": "平台账户" });
  const cardOpenFrp = h("div", { class: "stn-ab", "data-acc": "openfrp" });
  const cardNatFrp = h("div", { class: "stn-ab", "data-acc": "natfrp" });
  const cardFrps = h("div", { class: "stn-ab", "data-acc": "frps" });
  const attrBar = h("div", { class: "stn-attr", "data-tip": TIP.openfrp },
    makeIcon("info"),
    h("span", { text: "OpenFrp 功能基于 OpenFrp OPENAPI · 此项目由社区开发，OpenFrp 官方不负责除节点问题以外的技术支持；MineDeck 问题请至 GitHub Issues 反馈" }),
  );
  accSec.append(cardOpenFrp, cardNatFrp, cardFrps, attrBar);

  // 下栏：全部隧道
  const tunSec = h("section", { class: "stn-tl", "aria-label": "全部隧道" });
  const countEl = h("span", { class: "stn-tc", "data-count": "1" });
  const chipsWrap = h("div", { class: "stn-fs", role: "group", "aria-label": "按平台筛选", hidden: true });
  const chipsHl = h("i", { class: "stn-fhl", "aria-hidden": "true" });
  chipsWrap.append(chipsHl);
  const chipBtns = new Map();
  for (const k of PFS) {
    const numSpan = h("span", { class: "stn-fn", text: "0" });
    const btn = h("button", {
      type: "button",
      class: "stn-f",
      "data-pf": k,
      "aria-pressed": "false",
      "data-tip": `仅显示${platIn(k)}隧道`,
      onclick: () => pickFilter(k),
    }, PLAT[k], numSpan);
    chipBtns.set(k, { btn, numSpan });
    chipsWrap.append(btn);
  }
  const tunHead = h("div", { class: "stn-th" },
    h("span", { class: "stn-tt", "data-tip": TIP.list, text: "全部隧道" }),
    countEl,
    h("span", { class: "stn-sp" }),
    chipsWrap,
  );
  const listEl = h("div", { class: "stn-list" });
  const listWrap = h("div", { class: "stn-lw" }, listEl);
  tunSec.append(tunHead, listWrap);

  root.append(accSec, tunSec);
  ctx.el.replaceChildren(root);

  const listScroll = attachVScroll({ wrap: listWrap, list: listEl });
  ctx.on(listEl, "scroll", () => closeMenu({ restoreFocus: false }), { passive: true });

  // ---- 自建 frps 输入节点（持久保留 DOM，避免输入法与光标中断） ----
  const frpsMsgEl = h("span", { class: "stn-fmsg", "data-fmsg": "1" });
  const frpsHostIn = h("input", {
    class: "stn-fin-mono",
    placeholder: "frps 地址",
    autocomplete: "off",
    spellcheck: false,
    "aria-label": "frps 地址",
  });
  const frpsHostWrap = h("div", { class: "stn-iw" }, frpsHostIn);
  const frpsPortIn = h("input", {
    class: "stn-fin-mono",
    placeholder: "端口",
    inputmode: "numeric",
    autocomplete: "off",
    "aria-label": "frps 端口",
  });
  const frpsPortWrap = h("div", { class: "stn-iw is-port" }, frpsPortIn);
  const frpsTkIn = h("input", {
    type: "password",
    placeholder: "认证令牌（选填）",
    autocomplete: "off",
    spellcheck: false,
    "aria-label": "frps 认证令牌",
  });
  const frpsClearBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-a": "tclear",
    "aria-label": "清除已保存的认证令牌",
    "data-tip": "清除已保存的认证令牌",
    hidden: true,
    html: icon("trash"),
  });
  const frpsTkWrap = h("div", { class: "stn-iw" }, frpsTkIn, frpsClearBtn);
  const frpsSaveBtn = h("button", {
    type: "button",
    class: "k-btn stn-sv",
    "data-a": "fsave",
    text: "保存",
  });

  // ---- 公网地址一格（只在 Linux 无界面版出，做法说明 12-19 第二节）：这一页最上面，存走 PUT /api/config { publicHost } ----
  // 占位字写「不看设置时取到的那个地址」（嵌入模式本机给的 addr、或地址栏的主机名）；没有就给示例
  const pubMsgEl = h("span", { class: "stn-fmsg", "data-fmsg": "1" });
  const pubHostIn = h("input", {
    class: "stn-fin-mono",
    placeholder: connectHost() || "如 mc.example.com 或 203.0.113.10",
    autocomplete: "off",
    spellcheck: false,
    "aria-label": "公网地址",
  });
  const pubHostWrap = h("div", { class: "stn-iw" }, pubHostIn);
  const pubSaveBtn = h("button", {
    type: "button",
    class: "k-btn stn-sv",
    "data-a": "pubsave",
    text: "保存",
  });
  const pubSec = h("section", { class: "stn-pub", "aria-label": "公网地址" },
    h("div", { class: "stn-ah" },
      h("span", { class: "stn-an", text: "公网地址" }),
      h("span", { class: "stn-sp" }),
      pubMsgEl,
    ),
    h("div", { class: "stn-pub-row" }, pubHostWrap, pubSaveBtn),
    h("div", { class: "stn-pub-note", text: "玩家直连本服务器时使用的地址，显示在各服务器「联机」页；留空时使用连接管理页的地址" }),
  );
  let pubCellOn = false;
  // 只在 Linux 无界面版出这一格；appInfo 比页面晚到时在 syncAppInfo 里补插
  const syncPubCell = () => {
    const want = isHeadless();
    if (want === pubCellOn) return;
    pubCellOn = want;
    if (want) root.insertBefore(pubSec, accSec);
    else pubSec.remove();
  };

  function buildFrpsCard() {
    cardFrps.replaceChildren(
      h("div", { class: "stn-ah" },
        h("span", { class: "stn-an", "data-tip": TIP.frps, text: "自建 frps" }),
        h("span", { class: "stn-sp" }),
        frpsMsgEl,
      ),
      h("div", { class: "stn-abd" },
        h("div", { class: "stn-fr" }, frpsHostWrap, frpsPortWrap),
        frpsTkWrap,
        h("div", { class: "stn-acts" }, h("span", { class: "stn-sp" }), frpsSaveBtn),
      ),
    );
  }
  buildFrpsCard();

  const frpsGateBad = () => {
    const f = st.frps;
    return st.canManage && !f.saving && isDirtyFrps() > 0 && !!frpsValidation(f.h, f.p);
  };

  function paintFrps() {
    const f = st.frps;
    const ro = !st.canManage;
    frpsHostIn.readOnly = ro;
    frpsPortIn.readOnly = ro;
    frpsTkIn.readOnly = ro;
    frpsHostIn.tabIndex = ro ? -1 : 0;
    frpsPortIn.tabIndex = ro ? -1 : 0;
    frpsTkIn.tabIndex = ro ? -1 : 0;
    frpsHostWrap.classList.toggle("is-ro", ro);
    frpsPortWrap.classList.toggle("is-ro", ro);
    frpsTkWrap.classList.toggle("is-ro", ro);
    frpsHostWrap.classList.toggle("is-bad", f.bad === "host");
    frpsPortWrap.classList.toggle("is-bad", f.bad === "port");
    if (frpsHostIn.value !== f.h) frpsHostIn.value = f.h;
    if (frpsPortIn.value !== f.p) frpsPortIn.value = f.p;
    if (frpsTkIn.value !== f.tk) frpsTkIn.value = f.tk;
    frpsTkIn.placeholder = f.tokenSet ? "已设置（留空不修改）" : "认证令牌（选填）";
    frpsClearBtn.hidden = !f.tokenSet && !f.tokenBroken;
    if (ro) {
      setHold(frpsClearBtn, localOnly(TIP.ro));
    } else {
      setHold(frpsClearBtn, "");
      setTip(frpsClearBtn, "清除已保存的认证令牌");
    }

    const dirty = !ro && isDirtyFrps() > 0;
    const why = dirty ? frpsValidation(f.h, f.p) : null;
    frpsSaveBtn.classList.toggle("k-btn-pri", dirty && !why && !f.saving);
    if (ro) {
      setHold(frpsSaveBtn, localOnly(TIP.ro));
    } else if (f.saving) {
      setIdle(frpsSaveBtn, true, "正在保存…");
    } else if (!dirty) {
      setIdle(frpsSaveBtn, true, "暂无未保存的修改");
    } else if (why) {
      // 填错时灰着但放行点击，由 saveFrps 就地标红晃动
      setHold(frpsSaveBtn, why[1], { passive: true });
    } else {
      setHold(frpsSaveBtn, "");
      setIdle(frpsSaveBtn, false);
    }
    frpsSaveBtn.replaceChildren(
      ...(f.saving ? [makeIcon("spinner", "k-spin")] : []),
      "保存",
    );
    const headerMsg = f.msg || (f.tokenBroken ? "凭据无法解密" : "");
    frpsMsgEl.textContent = headerMsg;
  }

  frpsHostIn.addEventListener("input", () => {
    st.frps.h = frpsHostIn.value;
    if (st.frps.bad === "host") { st.frps.bad = ""; st.frps.msg = ""; }
    paintFrps();
  });
  frpsPortIn.addEventListener("input", () => {
    st.frps.p = frpsPortIn.value;
    if (st.frps.bad === "port") { st.frps.bad = ""; st.frps.msg = ""; }
    paintFrps();
  });
  frpsTkIn.addEventListener("input", () => {
    st.frps.tk = frpsTkIn.value;
    paintFrps();
  });
  for (const inp of [frpsHostIn, frpsPortIn, frpsTkIn]) {
    inp.addEventListener("keydown", e => {
      if (e.key !== "Enter" || e.isComposing) return;
      e.preventDefault();
      if (st.canManage && !st.frps.saving && isDirtyFrps() > 0) saveFrps();
    });
  }
  frpsSaveBtn.addEventListener("click", () => {
    if (!st.canManage || st.frps.saving) return;
    if (isDirtyFrps() === 0) return;
    saveFrps();
  });
  frpsClearBtn.addEventListener("click", () => {
    if (!st.canManage || st.frps.saving) return;
    ctx.run(async () => {
      const choice = await ctx.wait(confirm({
        title: "清除已保存的认证令牌？",
        body: "清除后连接自建 frps 将不再携带认证令牌。若 frps 启用了令牌验证，将无法连接，届时可重新填写。",
        okText: "清除令牌",
        danger: true,
        icon: "trash",
      }));
      if (choice !== "ok") return;
      try {
        await ctx.api.put("/api/config", { frpsTokenClear: true });
        st.frps.tokenSet = false;
        st.frps.tokenBroken = false;
        st.frps.tk = "";
        paintFrps();
        await appInfo.refresh().catch(() => {});
      } catch (e) {
        toastErr("清除认证令牌失败", e);
      }
    });
  });

  async function saveFrps() {
    const f = st.frps;
    if (f.saving) return saveFrpsPromise;
    const bad = frpsValidation(f.h, f.p);
    if (bad) {
      f.bad = bad[0];
      f.msg = bad[1];
      paintFrps();
      const wrap = bad[0] === "host" ? frpsHostWrap : frpsPortWrap;
      const inp = bad[0] === "host" ? frpsHostIn : frpsPortIn;
      shake(wrap);
      inp.focus({ preventScroll: true });
      return false;
    }
    const hostVal = f.h.trim();
    const portNum = Number(f.p.trim());
    const tkVal = f.tk;
    f.bad = "";
    f.msg = "";
    f.saving = true;
    paintFrps();
    const p = (async () => {
      try {
        const body = { frpsAddr: hostVal, frpsPort: portNum };
        if (tkVal) body.frpsToken = tkVal;
        const nextCfg = await ctx.api.put("/api/config", body);
        f.saving = false;
        f.host = (nextCfg && nextCfg.frpsAddr) ?? hostVal;
        f.port = nextCfg && nextCfg.frpsPort > 0 ? String(nextCfg.frpsPort) : String(portNum);
        f.h = f.host;
        f.p = f.port;
        if (tkVal || (nextCfg && nextCfg.frpsTokenSet)) {
          f.tokenSet = true;
          f.tokenBroken = false;
        }
        f.tk = "";
        paintFrps();
        await appInfo.refresh().catch(() => {});
        return true;
      } catch (e) {
        f.saving = false;
        paintFrps();
        if (!isLeft(e)) toastErr("保存自建 frps 设置失败", e);
        return false;
      }
    })();
    saveFrpsPromise = p;
    return p;
  }

  function discardFrps() {
    const f = st.frps;
    f.h = f.host;
    f.p = f.port;
    f.tk = "";
    f.bad = "";
    f.msg = "";
    paintFrps();
  }

  ctx.guard({
    dirty: () => (!st.canManage || st.frps.saving ? 0 : isDirtyFrps()),
    saving: () => st.frps.saving,
    save: saveFrps,
    discard: discardFrps,
  });

  // ---- 公网地址一格的存取（规矩照这一页已有的输入框：只提交改过的项、失败就地报错）----
  function paintPub() {
    const p = st.pub;
    const ro = !st.canManage;
    // 保存途中锁住输入框：免得请求回来时把途中又打的字盖掉（Codex 12-19 复审）
    pubHostIn.readOnly = ro || p.saving;
    pubHostIn.tabIndex = ro ? -1 : 0;
    pubHostWrap.classList.toggle("is-ro", ro);
    pubHostWrap.classList.toggle("is-bad", !!p.bad);
    if (pubHostIn.value !== p.h) pubHostIn.value = p.h;
    const dirty = !ro && pubDirty() > 0;
    if (ro) {
      setHold(pubSaveBtn, localOnly("公网地址仅支持在本机修改，或由远程管理员修改"));
    } else if (p.saving) {
      setIdle(pubSaveBtn, true, "正在保存…");
    } else if (!dirty) {
      setIdle(pubSaveBtn, true, "暂无未保存的修改");
    } else {
      setHold(pubSaveBtn, "");
      setIdle(pubSaveBtn, false);
    }
    pubSaveBtn.classList.toggle("k-btn-pri", dirty && !p.saving);
    pubSaveBtn.replaceChildren(...(p.saving ? [makeIcon("spinner", "k-spin")] : []), "保存");
    pubMsgEl.textContent = p.msg || "";
  }

  pubHostIn.addEventListener("input", () => {
    st.pub.h = pubHostIn.value;
    if (st.pub.bad) { st.pub.bad = false; st.pub.msg = ""; }
    paintPub();
  });
  pubHostIn.addEventListener("keydown", e => {
    if (e.key !== "Enter" || e.isComposing) return;
    e.preventDefault();
    if (st.canManage && !st.pub.saving && pubDirty() > 0) savePub();
  });
  pubSaveBtn.addEventListener("click", () => {
    if (!st.canManage || st.pub.saving) return;
    if (pubDirty() === 0) return;
    savePub();
  });

  let savePubPromise = null;
  async function savePub() {
    const p = st.pub;
    if (p.saving) return savePubPromise;
    const val = p.h.trim();
    if (val === p.host) return false;
    p.bad = false;
    p.msg = "";
    p.saving = true;
    paintPub();
    const promise = (async () => {
      // 写请求不绑在这一页上：共用的程序信息要在写入真正成功以后再刷新（强制重取，不复用路上的旧请求），
      // 和这一页还在不在无关。原来离开时 ctx.api 当场抛「已离开」，那时去刷可能早于写入、取回旧地址（Codex 12-19 复审两轮）。
      const req = rawApi.put("/api/config", { publicHost: val });
      req.then(() => appInfo.refresh(true)).catch(() => {});
      try {
        const nextCfg = await ctx.wait(req);
        p.saving = false;
        p.host = nextCfg && typeof nextCfg.publicHost === "string" ? nextCfg.publicHost : val;
        p.h = p.host;
        paintPub();
        return true;
      } catch (e) {
        p.saving = false;
        if (isLeft(e)) {
          // 保存途中离开了这一页：离开以后才失败的照全局的做法报出来（同 ctx.api 写请求的 failedAfterLeave）
          req.catch(err => { if (!(err && err.needLogin)) toastErr("操作失败", err); });
          return false;
        }
        // 后端拒了（带了协议/端口/路径、或身份不够）就地报错，不弹提示
        p.bad = true;
        p.msg = (e && (e.hint || e.raw)) || "保存失败";
        paintPub();
        shake(pubHostWrap);
        pubHostIn.focus({ preventScroll: true });
        return false;
      }
    })();
    savePubPromise = promise;
    return promise;
  }

  function discardPub() {
    const p = st.pub;
    p.h = p.host;
    p.bad = false;
    p.msg = "";
    paintPub();
  }

  ctx.guard({
    dirty: () => (!pubCellOn || !st.canManage || st.pub.saving ? 0 : pubDirty()),
    saving: () => st.pub.saving,
    save: savePub,
    discard: discardPub,
  });

  // ---- 平台账户操作按钮行 ----
  function makeAccountActs(prov) {
    const ro = !st.canManage;
    const links = linksOf(prov);
    const signBtn = h("button", {
      type: "button",
      class: "k-btn",
      "data-a": "sign",
      "data-tip": ro ? TIP.ro : (prov === "openfrp" ? TIP.signOF : TIP.signNF),
      onclick: () => {
        if (ro) return;
        host.openURL(links.sign || links.console);
      },
    }, "签到", makeIcon("share", "is-tr"));

    const buyBtn = h("button", {
      type: "button",
      class: "k-btn",
      "data-a": "buy",
      "aria-haspopup": "menu",
      "aria-expanded": "false",
      "data-tip": ro ? TIP.ro : TIP.buy,
      onclick: () => {
        if (ro) return;
        const list = Array.isArray(links.buy) && links.buy.length ? links.buy : FALLBACK_LINKS[prov].buy;
        openMenu(buyBtn, list.map(item => ({
          label: item.title,
          icon: "share",
          tip: item.url,
          onSelect: () => host.openURL(item.url),
        })), { align: "left" });
      },
    }, "购买", makeIcon("chevronDown", "is-tr"));

    const discBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sdg",
      "data-a": "disc",
      "data-tip": ro ? TIP.ro : undefined,
      onclick: () => {
        if (ro) return;
        disconnectProvider(prov);
      },
    }, "断开");

    if (ro) {
      setHold(signBtn, localOnly(TIP.ro));
      setHold(buyBtn, localOnly(TIP.ro));
      setHold(discBtn, localOnly(TIP.ro));
    }

    return h("div", { class: "stn-acts" }, signBtn, buyBtn, h("span", { class: "stn-sp" }), discBtn);
  }

  function disconnectProvider(prov) {
    const isNat = prov === "natfrp";
    ctx.run(async () => {
      const choice = await ctx.wait(confirm({
        title: `断开${platIn(prov, " ", "")}？`,
        body: isNat
          ? "将清除本机保存的樱花穿透访问密钥。已导入 MineDeck 的樱花穿透隧道中仍保存有该密钥，如需彻底清除请删除对应隧道，必要时可前往樱花穿透官网重置访问密钥。"
          : "将清除本机保存的平台凭据，已导入 MineDeck 的隧道不会被删除。",
        okText: "断开",
        danger: true,
        icon: "warn",
      }));
      if (choice !== "ok") return;
      try {
        await ctx.api.del(`/api/accounts/${prov}`);
        resetOverview(prov);
        if (isNat) {
          st.natfrpForm.replacing = false;
          st.natfrpForm.key = "";
          st.natfrpForm.badMsg = "";
        }
        await loadAccounts();
      } catch (e) {
        toastErr(`断开${platIn(prov, " ", "")}失败`, e);
      }
    });
  }

  // ---- 渲染 OpenFrp 卡 ----
  function pillOfAccount(prov) {
    const a = st.accounts[prov] || { state: "none" };
    if (a.state === "connected") return ["is-ok", "已连接", ""];
    if (a.state === "pending") return ["is-warm", "授权中", ""];
    if (a.state === "unreadable") return ["is-warn", "凭据无法解密", env.isLinux ? "已保存的凭据无法解密（可能已换机器或 secret.key 丢失），请重新连接账户。" : TIP.lost];
    return ["is-off", "未连接", a.lastError || ""];
  }

  function renderConnectedBody(prov) {
    const ro = !st.canManage;
    if (ro) {
      return [
        h("div", { class: "stn-ph" },
          h("span", { class: "stn-phs", "data-tip": TIP.ro, text: "局域网访问时仅可查看连接状态" }),
        ),
        makeAccountActs(prov),
      ];
    }
    const ovSt = st.ov[prov];
    if (ovSt.loading && !ovSt.data) {
      return [
        h("div", { class: "stn-ph" },
          h("span", { class: "stn-phs" }, makeIcon("spinner", "k-spin"), "正在获取账户概览…"),
        ),
        makeAccountActs(prov),
      ];
    }
    if (ovSt.err && !ovSt.data) {
      return [
        h("div", { class: "stn-ph" },
          h("span", { class: "stn-phs is-bad", "data-tip": ovSt.err, text: "无法读取账户概览" }),
          h("button", {
            type: "button",
            class: "k-btn k-btn-sm",
            onclick: () => loadOverview(prov, true),
          }, makeIcon("refresh"), "重试"),
        ),
        makeAccountActs(prov),
      ];
    }
    const ov = ovSt.data;
    if (!ov) {
      return [
        h("div", { class: "stn-ph" },
          h("span", { class: "stn-phs", text: "已连接" }),
        ),
        makeAccountActs(prov),
      ];
    }
    if (ov.frozen) {
      const fTitle = ov.frozen.title || "账户已冻结";
      const fReason = ov.frozen.reason || "";
      return [
        h("div", { class: "stn-ph" },
          h("span", { class: "stn-phs is-bad", "data-tip": fReason || fTitle, text: `${ov.name || "账户"}：${fTitle}` }),
        ),
        makeAccountActs(prov),
      ];
    }

    const refreshBtn = h("button", {
      type: "button",
      class: "k-btn-ico" + (ovSt.loading ? " is-busy" : ""),
      "aria-busy": ovSt.loading ? "true" : undefined,
      "data-a": "ovrefresh",
      "aria-label": `刷新${PLAT[prov]}账户概览`,
      "data-tip": "刷新账户概览",
      html: icon("refresh"),
      onclick: () => { if (!ovSt.loading) loadOverview(prov, true); },
    });
    const replaceBtn = prov === "natfrp"
      ? h("button", {
          type: "button",
          class: "k-btn-ico",
          "data-a": "replace",
          "aria-label": "更换樱花穿透访问密钥",
          "data-tip": "更换访问密钥",
          html: icon("key"),
          onclick: () => {
            st.natfrpForm.replacing = true;
            st.natfrpForm.key = "";
            st.natfrpForm.badMsg = "";
            paintNatFrpCard();
          },
        })
      : null;

    const who = h("div", { class: "stn-who" },
      h("b", { text: ov.name || "—" }),
      ov.group ? h("span", { class: `stn-tag ${tierTagClass(ov)}`, text: ov.group }) : null,
      h("span", { class: "stn-sp" }),
      h("span", { class: "stn-who-acts" }, refreshBtn, replaceBtn),
    );

    const kvRow = (k, val, opts = {}) => h("div", { class: "stn-kv" },
      h("span", { class: "k", text: k }),
      h("span", {
        class: "v",
        "data-kv": opts.kv || undefined,
        "data-tip": opts.tip || undefined,
        text: val,
      }),
    );

    const kvs = h("div", { class: "stn-kvs" },
      prov === "openfrp"
        ? kvRow("流量", formatOpenFrpTraffic(ov.trafficLeftMiB))
        : kvRow("流量", formatNatFrpTraffic(ov.traffic), { tip: TIP.natfrpTraffic }),
      kvRow("隧道", formatTunnelUsage(ov), { kv: "tun" }),
      prov === "natfrp" && ov.sign ? kvRow("签到", formatNatFrpSign(ov.sign)) : null,
    );

    return [who, kvs, makeAccountActs(prov)];
  }

  // 账户状态第一次回来以前：不知道连没连着，不画成「未连接」
  function paintAccountLoading(card, name) {
    card.replaceChildren(
      h("div", { class: "stn-ah" }, h("span", { class: "stn-an", text: name })),
      h("div", { class: "stn-abd" }, h("div", { class: "stn-ph" },
        h("span", { class: "stn-phs" }, makeIcon("spinner", "k-spin"), "正在获取账户概览…"),
      )),
    );
  }

  function paintOpenFrpCard() {
    if (st.acctFirst) { paintAccountLoading(cardOpenFrp, "OpenFrp"); return; }
    const a = st.accounts.openfrp || { state: "none" };
    const head = h("div", { class: "stn-ah" },
      h("span", { class: "stn-an", "data-tip": TIP.openfrp, text: "OpenFrp" }),
      h("span", { class: "stn-sp" }),
      makePill(pillOfAccount("openfrp")),
    );
    const body = h("div", { class: "stn-abd" });
    if (a.state === "connected") {
      body.append(...renderConnectedBody("openfrp"));
    } else if (a.state === "pending") {
      const cancelBtn = h("button", {
        type: "button",
        class: "k-btn",
        "data-a": "cancelauth",
        text: "取消等待",
        onclick: () => cancelOpenFrpAuth(),
      });
      if (!st.canManage) setHold(cancelBtn, localOnly(TIP.ro));
      body.append(
        h("div", { class: "stn-ph" },
          h("span", { class: "stn-phs" }, makeIcon("spinner", "k-spin"), "等待在浏览器中完成授权…"),
          cancelBtn,
        ),
      );
    } else {
      const authBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-pri",
        "data-a": "auth",
        "data-tip": st.canManage ? (st.authStarting ? "正在发起授权…" : TIP.auth) : TIP.ro,
        onclick: () => { if (st.canManage) startOpenFrpAuth(); },
      }, makeIcon(st.authStarting ? "spinner" : "link", st.authStarting ? "k-spin" : ""), "浏览器授权");
      if (!st.canManage) setHold(authBtn, localOnly(TIP.ro));
      else if (st.authStarting) setIdle(authBtn, true, "正在发起授权…");
      const ph = h("div", { class: "stn-ph" }, authBtn);
      if (st.canManage && a.lastError) {
        ph.append(h("span", { class: "stn-phs is-bad", "data-tip": a.lastError, text: a.lastError }));
      }
      body.append(ph);
    }
    cardOpenFrp.replaceChildren(head, body);
  }

  function startOpenFrpAuth() {
    if (st.authStarting || (st.accounts.openfrp?.state || "") === "pending") return;
    st.authStarting = true;
    paintOpenFrpCard();
    ctx.run(async () => {
      try {
        const res = await ctx.api.post("/api/accounts/openfrp/authorize", {});
        st.accounts.openfrp = { state: "pending", pendingUntil: res?.expiresAt || "", reason: "", lastError: "" };
        paintOpenFrpCard();
        if (res && res.authorizationUrl) host.openURL(res.authorizationUrl);
        scheduleAuthPoll();
      } catch (e) {
        toastErr("发起 OpenFrp 授权失败", e);
      } finally {
        st.authStarting = false;
        if ((st.accounts.openfrp?.state || "") !== "pending") paintOpenFrpCard();
      }
    });
  }

  function cancelOpenFrpAuth() {
    ctx.run(async () => {
      try {
        const res = await ctx.api.post("/api/accounts/openfrp/authorize/cancel", {});
        stopAuthPoll?.();
        stopAuthPoll = null;
        if (res && res.state) st.accounts.openfrp = res;
        else st.accounts.openfrp = { state: "none", reason: "", lastError: "" };
        paintOpenFrpCard();
      } catch (e) {
        toastErr("取消授权失败", e);
      }
    });
  }

  function scheduleAuthPoll() {
    stopAuthPoll?.();
    stopAuthPoll = null;
    if ((st.accounts.openfrp?.state || "") !== "pending") return;
    stopAuthPoll = ctx.timer(async () => {
      stopAuthPoll = null;
      try {
        const res = await ctx.api.get("/api/accounts");
        if (!res) return;
        st.accounts = {
          openfrp: res.openfrp || { state: "none" },
          natfrp: res.natfrp || { state: "none" },
          links: res.links || FALLBACK_LINKS,
        };
        paintOpenFrpCard();
        if (st.accounts.openfrp.state === "connected") {
          if (st.canManage) loadOverview("openfrp", true);
        } else if (st.accounts.openfrp.state === "pending") {
          scheduleAuthPoll();
        }
      } catch (e) {
        if (!isLeft(e)) scheduleAuthPoll();
      }
    }, 800);
  }

  // ---- 渲染樱花穿透（natfrp）卡 ----
  function paintNatFrpCard() {
    if (st.acctFirst) { paintAccountLoading(cardNatFrp, "樱花穿透"); return; }
    const a = st.accounts.natfrp || { state: "none" };
    const head = h("div", { class: "stn-ah" },
      h("span", { class: "stn-an", "data-tip": TIP.natfrp, text: "樱花穿透" }),
      h("span", { class: "stn-sp" }),
      makePill(pillOfAccount("natfrp")),
    );
    const body = h("div", { class: "stn-abd" });

    if (a.state === "connected" && !st.natfrpForm.replacing) {
      body.append(...renderConnectedBody("natfrp"));
      cardNatFrp.replaceChildren(head, body);
      return;
    }

    const s = st.natfrpForm;
    const ro = !st.canManage;
    const rep = s.replacing;
    const links = linksOf("natfrp");

    const kmsg = h("span", { class: "stn-bad", "data-kmsg": "1", text: s.badMsg });
    const getKeyLink = h("a", {
      class: "stn-lk",
      "data-a": "getkey",
      "data-tip": TIP.getKey,
      text: "去官网复制",
      href: host.externalURL(links.getKey || "") || FALLBACK_LINKS.natfrp.getKey,
      target: "_blank",
      rel: "noopener noreferrer",
    });
    const cancelRepBtn = rep
      ? h("button", {
          type: "button",
          class: "k-btn-ico",
          "data-a": "unreplace",
          "aria-label": "取消更换访问密钥",
          "data-tip": "取消更换",
          html: icon("x"),
          onclick: () => {
            s.replacing = false;
            s.key = "";
            s.badMsg = "";
            paintNatFrpCard();
          },
        })
      : null;

    const lbr = h("div", { class: "stn-lbr" },
      h("span", { class: "stn-lb", text: "访问密钥" }),
      kmsg,
      h("span", { class: "stn-sp" }),
      getKeyLink,
      cancelRepBtn,
    );

    const keyIn = h("input", {
      class: "stn-kin",
      type: "password",
      placeholder: rep ? "粘贴新的访问密钥" : "粘贴访问密钥",
      value: s.key,
      autocomplete: "off",
      spellcheck: false,
      "aria-label": "樱花穿透访问密钥",
      disabled: s.busy || ro,
    });
    const keyWrap = h("div", { class: "stn-iw" + (s.badMsg ? " is-bad" : "") + (ro ? " is-ro" : "") }, keyIn);
    const connBtn = h("button", {
      type: "button",
      class: "stn-kb",
      "data-a": "skconnect",
    }, s.busy ? makeIcon("spinner", "k-spin") : null, s.busy ? "连接中" : "连接");

    const syncConnBtn = () => {
      if (ro) {
        setHold(connBtn, localOnly(TIP.ro));
      } else if (s.busy) {
        setIdle(connBtn, true, "正在连接…");
      } else if (!s.key.trim()) {
        // 空着时灰着，点了仍由 submitNatFrpKey 就地标红晃动
        setHold(connBtn, TIP.needKey, { passive: true });
      } else {
        setHold(connBtn, "");
        setIdle(connBtn, false);
      }
    };
    syncConnBtn();

    const submitNatFrpKey = () => {
      if (ro || s.busy) return;
      const trimmed = s.key.trim();
      if (!trimmed) {
        s.badMsg = TIP.needKey;
        kmsg.textContent = s.badMsg;
        keyWrap.classList.add("is-bad");
        shake(keyWrap);
        keyIn.focus({ preventScroll: true });
        return;
      }
      ctx.run(async () => {
        s.busy = true;
        s.badMsg = "";
        paintNatFrpCard();
        try {
          await ctx.api.put("/api/accounts/natfrp/key", { accessKey: trimmed, remember: true });
          s.busy = false;
          s.replacing = false;
          s.key = "";
          s.badMsg = "";
          resetOverview("natfrp"); // 直接换了密钥的：原来那个账户的名称、流量不能留着
          await loadAccounts();
        } catch (e) {
          s.busy = false;
          if (!isLeft(e)) {
            if (e && e.status === 400) {
              s.badMsg = e.raw || "访问密钥无效";
              paintNatFrpCard();
              const kw = cardNatFrp.querySelector(".stn-iw");
              const ki = cardNatFrp.querySelector(".stn-kin");
              shake(kw);
              ki?.focus({ preventScroll: true });
            } else {
              paintNatFrpCard();
              toastErr("连接樱花穿透失败", e);
            }
          }
        }
      });
    };

    keyIn.addEventListener("input", () => {
      s.key = keyIn.value;
      if (s.badMsg) {
        s.badMsg = "";
        kmsg.textContent = "";
        keyWrap.classList.remove("is-bad");
      }
      syncConnBtn();
    });
    keyIn.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.isComposing) {
        e.preventDefault();
        submitNatFrpKey();
      }
    });
    connBtn.addEventListener("click", submitNatFrpKey);

    body.append(lbr, h("div", { class: "stn-kr" }, keyWrap, connBtn));
    if (!rep) {
      body.append(
        h("div", { class: "stn-frpc", "data-tip": frpcStepsTip(st.info) },
          makeIcon("info"),
          h("span", { text: "frpc 由 MineDeck 自动下载" }),
        ),
      );
    }
    cardNatFrp.replaceChildren(head, body);
  }

  // ---- 平台账户与概览拉取 ----
  // 重叠的只认最近一次。断开、换了账户也往前走一格：原来那个账户的晚到了不写进来
  const ovAsk = { openfrp: 0, natfrp: 0 };
  function resetOverview(prov) {
    ovAsk[prov]++;
    st.ov[prov] = { loading: false, data: null, err: "" };
  }
  async function loadOverview(prov, refresh = false) {
    if (!st.canManage) return;
    if ((st.accounts[prov]?.state || "") !== "connected") return;
    const my = ++ovAsk[prov];
    st.ov[prov].loading = true;
    st.ov[prov].err = "";
    if (prov === "openfrp") paintOpenFrpCard();
    else paintNatFrpCard();

    try {
      const job = ctx.api.get(`/api/accounts/${prov}/overview${refresh ? "?refresh=1" : ""}`);
      const data = await ctx.wait(refresh ? atLeast(job) : job); // 整张卡重画，刷新键跟着换掉
      if (my !== ovAsk[prov]) return;
      st.ov[prov] = { loading: false, data, err: "" };
    } catch (e) {
      if (isLeft(e) || my !== ovAsk[prov]) return;
      st.ov[prov].loading = false;
      if (e && e.status === 409 && e.fields && e.fields.reason === "expired") {
        st.ov[prov].data = null;
        await loadAccounts();
        return;
      }
      st.ov[prov].err = (e && (e.hint || e.raw)) || "获取失败";
    }
    if (prov === "openfrp") paintOpenFrpCard();
    else paintNatFrpCard();
  }

  async function loadAccounts() {
    try {
      const res = await ctx.api.get("/api/accounts");
      if (!res) return;
      st.acctFirst = false;
      st.accounts = {
        openfrp: res.openfrp || { state: "none" },
        natfrp: res.natfrp || { state: "none" },
        links: res.links || FALLBACK_LINKS,
      };
      paintOpenFrpCard();
      paintNatFrpCard();
      if (st.accounts.openfrp.state === "pending") scheduleAuthPoll();
      if (st.canManage) {
        if (st.accounts.openfrp.state === "connected" && !st.ov.openfrp.data && !st.ov.openfrp.loading) {
          loadOverview("openfrp");
        }
        if (st.accounts.natfrp.state === "connected" && !st.ov.natfrp.data && !st.ov.natfrp.loading) {
          loadOverview("natfrp");
        }
      }
    } catch (e) {
      if (isLeft(e)) return;
      if (st.acctFirst) {
        st.acctFirst = false;
        paintOpenFrpCard();
        paintNatFrpCard();
      }
      toastErr("读取穿透平台账户状态失败", e);
    }
  }

  // ---- 全部隧道：筛选片与计数 ----
  function placeHl(animate) {
    if (chipsWrap.hidden) return;
    const on = chipsWrap.querySelector(".stn-f.is-on");
    if (!on) {
      chipsWrap.classList.remove("is-has");
      return;
    }
    const slide = animate && !reduced() && chipsWrap.classList.contains("is-has");
    if (!slide) chipsHl.style.transition = animate && !reduced() ? "opacity var(--dur-state) var(--ease-std)" : "none";
    chipsHl.style.transform = `translateX(${on.offsetLeft}px)`;
    chipsHl.style.width = `${on.offsetWidth}px`;
    if (!slide) void chipsHl.offsetWidth;
    chipsWrap.classList.add("is-has");
    if (!slide) requestAnimationFrame(() => { chipsHl.style.transition = ""; });
  }

  function paintHeaderAndChips(animateHl = true) {
    const hide = !!st.tunsErr || st.tuns.length === 0;
    countEl.textContent = hide ? "" : String(st.tuns.length);
    for (const k of PFS) {
      const { btn, numSpan } = chipBtns.get(k);
      const on = st.pf === k;
      btn.classList.toggle("is-on", on);
      btn.setAttribute("aria-pressed", String(on));
      setTip(btn, on ? "再次点击以显示全部隧道" : `仅显示${platIn(k)}隧道`);
      numSpan.textContent = String(cntOf(k));
    }
    const wasHidden = chipsWrap.hidden;
    chipsWrap.hidden = hide;
    if (!hide) placeHl(animateHl && !wasHidden);
  }

  function pickFilter(k) {
    const prev = st.pf;
    const next = prev === k ? "" : k;
    const order = ["", ...PFS];
    const dir = order.indexOf(next) > order.indexOf(prev) ? 1 : -1;
    st.pf = next;
    closeMenu({ restoreFocus: false });
    paintHeaderAndChips(true);
    swapBatch(listEl, () => renderListContent(true), { dir, axis: "x", scrollContainer: listEl }).then(() => listScroll.paint());
  }

  // ---- 隧道行渲染与行内交互 ----
  function effectiveTunnel(t) {
    const pend = st.runPending.get(t.id);
    if (pend === "start") return { ...t, running: true, online: false, lastError: "" };
    return t;
  }

  function rowSig(t) {
    const eff = effectiveTunnel(t);
    const pend = st.runPending.get(t.id) || "";
    const bound = String(eff.boundInstance || "").trim();
    const addr = displayAddrOf(eff);
    const showLast = !eff.running && !!addr && eff.provider !== "custom";
    const pill = tunState(eff);
    return {
      main: JSON.stringify([eff.name || "", eff.purpose || "", bound, eff.provider || "", eff.nodeName || "", eff.proxyId || "", eff.localPort || 0, !!eff.running, tunErrOf(eff)]),
      addr: JSON.stringify([addr, showLast]),
      state: JSON.stringify(pill),
      act: JSON.stringify([bound, !!eff.running, !!eff.credBroken, eff.name || "", pend, st.deleting.has(t.id)]),
    };
  }

  function makeTunnelRow(t) {
    const eff = effectiveTunnel(t);
    const pend = st.runPending.get(t.id) || "";
    const bound = String(eff.boundInstance || "").trim();
    const isBusy = !!eff.running;
    const kindLbl = eff.purpose === "voice" ? "语音" : "游戏";
    const meta = [
      PLAT[eff.provider] || eff.provider,
      eff.nodeName || "",
      bound ? eff.name : (eff.proxyId ? `隧道 ${eff.proxyId}` : (eff.localPort ? `本地端口 ${eff.localPort}` : "")),
    ].filter(Boolean).join(" · ");

    // 左格：名称 + 类型标签 + 副行
    const nameEl = bound
      ? h("span", { class: "stn-rn", text: bound })
      : h("span", {
          class: "stn-rn",
          "data-a": isBusy ? undefined : "ren",
          role: isBusy ? undefined : "button",
          tabindex: isBusy ? undefined : "0",
          "aria-disabled": isBusy ? "true" : undefined,
          "data-hold": isBusy ? TIP.busyRen : undefined,
          "data-tip": isBusy ? TIP.busyRen : "单击以修改隧道名称",
          text: eff.name,
        });

    const r1 = h("div", { class: "stn-r1" },
      nameEl,
      h("span", { class: "stn-tag is-plain", text: kindLbl }),
      bound ? null : h("span", { class: "stn-nb", text: "未绑定服务器" }),
    );
    const err = tunErrOf(eff);
    const r2 = err
      ? h("div", { class: "stn-r2 is-bad", "data-tip": `${meta}\n${err}`, text: err })
      : h("div", { class: "stn-r2", text: meta });
    const cellMain = h("div", { class: "stn-rm" }, r1, r2);

    // 中左格：公网地址 + 上次 + 复制
    const addr = displayAddrOf(eff);
    const showLast = !eff.running && !!addr && eff.provider !== "custom";
    const cellAddr = h("div", { class: "stn-ra" });
    if (!addr) {
      cellAddr.append(h("span", { class: "stn-na", text: "—" }));
    } else {
      cellAddr.append(
        ...[
          h("span", { class: "stn-ad", "data-tip": showLast ? TIP.last : undefined, text: addr }),
          showLast ? h("span", { class: "stn-tag is-plain", "data-tip": TIP.last, text: "上次" }) : null,
          h("button", {
            type: "button",
            class: "k-btn-ico",
            "data-a": "copy",
            "aria-label": `复制 ${addr}`,
            "data-tip": "复制",
            html: icon("copy"),
            onclick: e => {
              e.stopPropagation();
              copyText(addr, { trigger: e.currentTarget });
            },
          }),
        ].filter(Boolean),
      );
    }

    // 中右格：状态胶囊
    const cellState = h("div", { class: "stn-rs" }, makePill(tunState(eff)));

    // 右格：已绑定 -> 日志 / 箭头；未绑定 -> 启停 / 日志 / 绑定到 / 删除
    const cellAct = h("div", { class: "stn-rx" });
    const logBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "data-a": "log",
      "aria-label": `查看隧道 ${eff.name} 的日志`,
      "data-tip": "日志",
      html: icon("doc"),
      onclick: () => openLog(t),
    });
    if (bound) {
      cellAct.append(logBtn, makeIcon("chevronRight", "stn-go"));
    } else {
      const runBtn = h("button", {
        type: "button",
        class: "k-btn-ico" + (pend ? " is-busy" : ""),
        "data-a": "run",
        "aria-label": `${isBusy ? "停止" : "启动"}隧道 ${eff.name}`,
        "aria-busy": pend ? "true" : undefined,
        "data-tip": eff.credBroken ? TIP.noRun : pend ? (pend === "stop" ? "正在停止…" : "正在启动…") : (isBusy ? "停止隧道" : "启动隧道"),
        html: icon(pend ? "spinner" : (isBusy ? "stop" : "play"), pend ? "k-spin" : ""),
        onclick: () => toggleRunTunnel(t),
      });
      if (eff.credBroken) setHold(runBtn, TIP.noRun);
      else if (pend) setIdle(runBtn, true, pend === "stop" ? "正在停止…" : "正在启动…");

      const bindBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        "data-a": "bind",
        "aria-haspopup": "menu",
        "aria-expanded": "false",
        text: "绑定到…",
        onclick: () => openBindMenu(t, bindBtn),
      });
      if (isBusy) setHold(bindBtn, TIP.busyBind);

      const deleting = st.deleting.has(t.id);
      const delBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "data-a": "del",
        "aria-label": `删除隧道 ${eff.name}`,
        "aria-busy": deleting ? "true" : undefined,
        "data-tip": isBusy ? TIP.busyDel : "删除",
        html: icon(deleting ? "spinner" : "trash", deleting ? "k-spin" : ""),
        onclick: () => deleteTunnel(t),
      });
      if (isBusy) setHold(delBtn, TIP.busyDel);

      cellAct.append(runBtn, logBtn, bindBtn, delBtn);
    }

    const row = h("div", {
      class: "stn-row" + (bound ? " is-go" : ""),
      "data-t": eff.id,
      "data-href": bound ? `#/inst/${encodeURIComponent(bound)}/net` : undefined,
      role: bound ? "link" : undefined,
      tabindex: bound ? "0" : undefined,
      "data-tip": bound ? `前往「${bound}」的联机页` : undefined,
    }, cellMain, cellAddr, cellState, cellAct);

    row._sig = rowSig(t);
    row._cells = { main: cellMain, addr: cellAddr, state: cellState, act: cellAct };

    if (bound) {
      const goInst = () => router.go(`/inst/${encodeURIComponent(bound)}/net`);
      row.addEventListener("click", e => {
        if (e.target instanceof Element && e.target.closest("button")) return;
        goInst();
      });
      row.addEventListener("keydown", e => {
        if (e.target !== row) return; // 行里的「复制」「日志」键按回车、空格是它们自己的动作，不是进联机页
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          goInst();
        }
      });
    } else if (!isBusy) {
      nameEl.addEventListener("click", () => startInlineRename(t, row, nameEl, r2, meta));
      nameEl.addEventListener("keydown", e => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          startInlineRename(t, row, nameEl, r2, meta);
        }
      });
    }

    return row;
  }

  function renderListContent(forceRebuild = false) {
    if (st.tunsLoading && !st.tuns.length && !st.tunsErr) {
      const msg = "正在读取隧道列表…";
      if (!forceRebuild && listMode === "loading" && listEl.firstElementChild?.textContent === msg) return;
      listMode = "loading";
      lastErrKey = "";
      listEl.replaceChildren(h("div", { class: "stn-empty", text: msg }));
      return;
    }
    if (st.tunsErr) {
      const errKey = `${st.retrying}|${st.tunsErr.hint || TIP.loadErr}`;
      if (!forceRebuild && listMode === "err" && errKey === lastErrKey) return;
      listMode = "err";
      lastErrKey = errKey;
      const retryBtn = h("button", {
        type: "button",
        class: "k-btn k-btn-sm",
        "data-a": "retry",
        "aria-busy": st.retrying ? "true" : undefined,
        onclick: () => ctx.run(async () => {
          if (st.retrying) return;
          st.retrying = true;
          renderListContent(true);
          await ctx.wait(atLeast(loadTunnels()));
          st.retrying = false;
          renderListContent(); // 又没读到的，图标停下来
        }),
      }, makeIcon(st.retrying ? "spinner" : "refresh", st.retrying ? "k-spin" : ""), "重试");
      if (st.retrying) setIdle(retryBtn, true);
      listEl.replaceChildren(
        h("div", { class: "stn-err" },
          h("span", { class: "stn-ei", html: icon("warn") }),
          h("span", { class: "stn-et", "data-tip": st.tunsErr.hint || TIP.loadErr, text: "无法读取隧道列表" }),
          retryBtn,
        ),
      );
      return;
    }
    if (!st.tuns.length) {
      const msg = "暂无隧道";
      if (!forceRebuild && listMode === "empty" && listEl.firstElementChild?.textContent === msg) return;
      listMode = "empty";
      lastErrKey = "";
      listEl.replaceChildren(h("div", { class: "stn-empty", text: msg }));
      return;
    }
    const items = visTuns();
    if (!items.length) {
      const msg = `暂无${platIn(st.pf)}隧道`;
      if (!forceRebuild && listMode === "filter-empty" && listEl.firstElementChild?.textContent === msg) return;
      listMode = "filter-empty";
      lastErrKey = "";
      listEl.replaceChildren(h("div", { class: "stn-empty", text: msg }));
      return;
    }

    lastErrKey = "";
    if (forceRebuild || listMode !== "rows") {
      listMode = "rows";
      listEl.replaceChildren(...items.map(makeTunnelRow));
      return;
    }

    // 就地按隧道 ID 比对，仅替换发生变化的单元格，不打断正在改名、打开菜单、焦点与悬停
    const existingMap = new Map();
    for (const child of [...listEl.children]) {
      const id = child.dataset && child.dataset.t;
      if (id) existingMap.set(id, child);
      else child.remove();
    }
    const nextIds = new Set(items.map(t => t.id));
    for (const [id, row] of existingMap) {
      if (!nextIds.has(id)) row.remove();
    }

    const ordered = [];
    for (const t of items) {
      const cur = existingMap.get(t.id);
      if (!cur || !cur._sig || !cur._cells) {
        const fresh = makeTunnelRow(t);
        if (cur && cur.isConnected) cur.replaceWith(fresh);
        ordered.push(fresh);
        continue;
      }
      if (cur._editing) {
        ordered.push(cur);
        continue;
      }
      const nextSig = rowSig(t);
      if (cur._sig.main !== nextSig.main) {
        const fresh = makeTunnelRow(t);
        cur.replaceWith(fresh);
        ordered.push(fresh);
        continue;
      }
      const diffKeys = ["addr", "state", "act"].filter(k => cur._sig[k] !== nextSig[k]);
      if (diffKeys.length > 0) {
        const fresh = makeTunnelRow(t);
        for (const k of diffKeys) {
          cur._cells[k].replaceWith(fresh._cells[k]);
          cur._cells[k] = fresh._cells[k];
        }
        cur._sig = nextSig;
      }
      ordered.push(cur);
    }

    // 仅在顺序变化或有新行时调整节点顺序，且尽量不搬动正在改名的行
    const curChildren = [...listEl.children];
    const sameOrder = curChildren.length === ordered.length && ordered.every((el, idx) => curChildren[idx] === el);
    if (!sameOrder) {
      for (let i = 0; i < ordered.length; i++) {
        const want = ordered[i];
        const at = listEl.children[i] || null;
        if (at !== want) {
          if (want._editing && want.isConnected) continue;
          listEl.insertBefore(want, at);
        }
      }
    }
  }

  function paintTunnels(animateHl = true) {
    paintHeaderAndChips(animateHl);
    renderListContent();
    listScroll.paint();
    if (st.lgId) paintLogHeader();
  }

  // ---- 就地改名（B5-03） ----
  function startInlineRename(t, row, nameEl, r2, metaText) {
    if (row._editing || t.running || t.boundInstance) return;
    row._editing = true;
    row.classList.add("is-ed");
    const inp = h("input", {
      class: "stn-ri",
      value: t.name,
      maxlength: "30",
      autocomplete: "off",
      spellcheck: false,
      "aria-label": "隧道名称",
    });
    nameEl.replaceWith(inp);
    inp.focus();
    inp.select();

    let done = false;
    const clearErr = () => {
      row.classList.remove("is-bad");
      r2.classList.remove("is-bad");
      r2.textContent = metaText;
    };
    const restoreRow = () => {
      done = true;
      row._editing = false;
      row.classList.remove("is-ed", "is-bad");
      const latest = st.tuns.find(x => x.id === t.id) || t;
      if (row.isConnected) row.replaceWith(makeTunnelRow(latest));
      paintTunnels(false);
    };
    const validateName = v => {
      if (!v) return "请填写隧道名称";
      if ([...v].length > 30) return "隧道名称最多 30 个字";
      if (st.tuns.some(x => x.id !== t.id && String(x.name || "").trim().toLowerCase() === v.toLowerCase())) {
        return "已存在同名隧道";
      }
      return "";
    };

    const commit = async quiet => {
      if (done) return false;
      const v = inp.value.trim();
      if (v === t.name) {
        restoreRow();
        return true;
      }
      const why = validateName(v);
      if (why) {
        if (quiet) {
          restoreRow();
          return false;
        }
        row.classList.add("is-bad");
        r2.classList.add("is-bad");
        r2.textContent = why;
        shake(inp);
        inp.focus();
        return false;
      }
      done = true;
      inp.disabled = true;
      try {
        await ctx.api.put(`/api/tunnels/${encodeURIComponent(t.id)}`, { name: v });
        t.name = v;
        const latest = st.tuns.find(x => x.id === t.id);
        if (latest) latest.name = v;
        row._editing = false;
        if (row.isConnected) row.replaceWith(makeTunnelRow(latest || t));
        paintTunnels(false);
        return true;
      } catch (e) {
        done = false;
        inp.disabled = false;
        if (!isLeft(e)) {
          const msg = (e && e.raw) || "修改名称失败";
          row.classList.add("is-bad");
          r2.classList.add("is-bad");
          r2.textContent = msg;
          shake(inp);
          inp.focus();
        }
        return false;
      }
    };

    inp.addEventListener("input", () => {
      if (row.classList.contains("is-bad")) clearErr();
    });
    inp.addEventListener("keydown", e => {
      if (e.isComposing) return;
      if (e.key === "Enter") {
        e.preventDefault();
        e.stopPropagation();
        commit(false);
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        restoreRow();
      }
    });
    inp.addEventListener("blur", () => {
      setTimeout(() => {
        if (done) return;
        if (!inp.isConnected) {
          done = true;
          row._editing = false;
          return;
        }
        if (document.activeElement === inp) return;
        commit(true);
      }, 0);
    });
  }

  // ---- 绑定到服务器（B5-01，带 20s 撤销提示） ----
  function openBindMenu(t, anchor) {
    const cur = st.tuns.find(x => x.id === t.id) || t;
    if (cur.running) return;
    const list = st.serversList || [];
    const items = [{ header: "绑定到" }];
    if (!list.length) {
      items.push({ label: "暂无服务器", disabled: true });
    } else {
      const kind = cur.purpose === "voice" ? "voice" : "game";
      for (const s of list) {
        const taken = st.tuns.find(x => x.id !== cur.id && x.boundInstance === s.name && (x.purpose || "game") === kind);
        const reason = taken
          ? `该服务器已绑定${kind === "voice" ? "语音" : "游戏"}隧道（每台服务器最多绑定游戏、语音隧道各一条）`
          : "";
        items.push({
          label: s.name,
          sub: s.port ? String(s.port) : "",
          mono: false,
          disabled: !!reason,
          reason,
          onSelect: () => bindTunnelTo(cur, s.name),
        });
      }
    }
    openMenu(anchor, items, { align: "right", minWidth: 208 });
  }

  function bindTunnelTo(t, serverName) {
    ctx.run(async () => {
      try {
        await ctx.api.put(`/api/tunnels/${encodeURIComponent(t.id)}`, {
          boundInstance: serverName,
          autoStart: false,
        });
        await loadTunnels();
        const outer = ctx.outer || ctx;
        toast(`已绑定到「${serverName}」`, {
          actions: [{
            label: "撤销",
            aria: `撤销将「${t.name}」绑定到「${serverName}」`,
            close: true,
            onClick: () => {
              outer.run(async () => {
                try {
                  await outer.api.put(`/api/tunnels/${encodeURIComponent(t.id)}`, {
                    boundInstance: "",
                    autoStart: false,
                  });
                  ctx.run(() => loadTunnels());
                } catch (e) {
                  toastErr("撤销绑定失败", e);
                }
              });
            },
          }],
        });
      } catch (e) {
        toastErr("绑定隧道失败", e);
      }
    });
  }

  // ---- 删除隧道（B5-05） ----
  function deleteTunnel(t) {
    const cur = st.tuns.find(x => x.id === t.id) || t;
    if (cur.running || st.deleting.has(t.id)) return;
    t = cur;
    const onPlat = t.provider === "openfrp" || t.provider === "natfrp";
    const provConnected = onPlat && (st.accounts[t.provider]?.state === "connected");
    const canDelPlatform = provConnected && st.canManage;
    const kindLbl = t.purpose === "voice" ? "语音" : "游戏";

    let sw = null;
    let body = "";
    if (canDelPlatform) {
      sw = createSwitch({
        label: `同时删除${platIn(t.provider)}上的这条隧道`,
        checked: true,
        tip: `关闭时仅删除 MineDeck 中的本地配置，${platIn(t.provider, "")}上的隧道将保留，之后可在服务器「联机」页的「已有隧道」中重新选用。`,
      });
    } else if (onPlat && !provConnected) {
      body = `${platIn(t.provider, "", " ")}账户未连接，此次删除仅移除本地的隧道记录；平台上的这条隧道需登录官网自行删除。`;
    } else if (onPlat && !st.canManage) {
      body = `局域网访问时仅移除本地的隧道记录；${platIn(t.provider, "", " ")}上的这条隧道需在本机或登录官网自行删除。`;
    }

    ctx.run(async () => {
      const choice = await ctx.wait(confirm({
        title: `删除${kindLbl}隧道「${t.name}」？`,
        body,
        extra: sw ? sw.el : null,
        okText: "删除隧道",
        danger: true,
        icon: "trash",
      }));
      if (choice !== "ok") return;

      const withPlatform = !!(sw && sw.checked);
      const url = withPlatform
        ? `/api/tunnels/${encodeURIComponent(t.id)}/with-platform`
        : `/api/tunnels/${encodeURIComponent(t.id)}`;
      st.deleting.add(t.id);
      paintTunnels(false);
      try {
        await ctx.api.del(url); // 连平台上的一起删要等平台回话，垃圾桶的位置转着
        const rowEl = [...listEl.children].find(r => r.dataset.t === t.id);
        if (rowEl) await removeRow(rowEl);
        await loadTunnels();
        if (withPlatform && st.canManage) loadOverview(t.provider, true);
      } catch (e) {
        toastErr("删除隧道失败", e);
      } finally {
        st.deleting.delete(t.id);
        paintTunnels(false);
      }
    });
  }

  // ---- 启停隧道 ----
  function toggleRunTunnel(t) {
    const cur = st.tuns.find(x => x.id === t.id) || t;
    if (cur.credBroken || st.runPending.has(cur.id)) return;
    const act = cur.running ? "stop" : "start";
    st.runPending.set(cur.id, act);
    paintTunnels(false);
    ctx.run(async () => {
      try {
        await ctx.api.post(`/api/tunnels/${encodeURIComponent(cur.id)}/${act}`, {});
      } catch (e) {
        toastErr(act === "stop" ? "停止隧道失败" : "启动隧道失败", e);
      } finally {
        st.runPending.delete(cur.id);
        await loadTunnels();
      }
    });
  }

  // ---- 隧道 frpc 日志整栏覆层（GET /api/tunnels/{id}/console SSE） ----
  let lgEl = null;
  let lgPillBox = null;
  let lgRunBox = null;
  let lgLogEl = null;
  let lgEmptyEl = null;

  function makeLogLine(text) {
    const s = String(text ?? "");
    const cls = /\[W\]|\[WARN\]/i.test(s) ? "is-warn" : /\[E\]|\[ERROR\]/i.test(s) ? "is-err" : "";
    return h("div", { class: cls || undefined, text: s });
  }

  function paintLogHeader() {
    const t = st.tuns.find(x => x.id === st.lgId);
    if (!t || !lgEl) return;
    const eff = effectiveTunnel(t);
    const pend = st.runPending.get(t.id) || "";
    lgPillBox.replaceChildren(makePill(tunState(eff)));
    const isBusy = !!eff.running;
    const runBtn = h("button", {
      type: "button",
      class: "k-btn k-btn-sm" + (pend ? " is-busy" : ""),
      "data-a": "lgrun",
      "aria-busy": pend ? "true" : undefined,
      onclick: () => toggleRunTunnel(t),
    }, makeIcon(pend ? "spinner" : (isBusy ? "stop" : "play"), pend ? "k-spin" : ""), pend ? (pend === "stop" ? "正在停止…" : "正在启动…") : (isBusy ? "停止隧道" : "启动隧道"));
    if (eff.credBroken && !isBusy) setHold(runBtn, TIP.noRun);
    else if (pend) setIdle(runBtn, true, pend === "stop" ? "正在停止…" : "正在启动…");
    lgRunBox.replaceChildren(runBtn);
  }

  function openLog(t) {
    t = st.tuns.find(x => x.id === t.id) || t;
    closeMenu({ restoreFocus: false });
    closeLog(true);
    st.lgId = t.id;
    tunSec.classList.add("is-lg");
    tunHead.inert = true;
    listWrap.inert = true;

    const backBtn = h("button", {
      type: "button",
      class: "k-btn-ico",
      "data-a": "back",
      "aria-label": "返回全部隧道",
      "data-tip": "返回全部隧道",
      html: icon("arrowLeft"),
      onclick: () => closeLog(false),
    });
    lgPillBox = h("span");
    lgRunBox = h("span");
    const head = h("div", { class: "stn-lh" },
      backBtn,
      h("span", { class: "stn-lt", text: t.name }),
      h("span", { class: "stn-tag is-plain", text: t.purpose === "voice" ? "语音" : "游戏" }),
      lgPillBox,
      h("span", { class: "stn-sp" }),
      lgRunBox,
    );
    lgLogEl = h("div", {
      class: "stn-log",
      tabindex: "0",
      "aria-label": `隧道 ${t.name} 的 frpc 日志`,
    });
    lgEmptyEl = h("div", { class: "stn-le", text: "暂无日志。启动隧道后，此处将显示 frpc 的输出。" });
    const termWrap = h("div", { class: "stn-term-wrap" }, lgLogEl, lgEmptyEl);

    lgEl = h("div", { class: "stn-lg", "data-lg": t.id }, head, termWrap);
    tunSec.append(lgEl);
    paintLogHeader();

    logScroll = attachVScroll({ wrap: termWrap, list: lgLogEl });
    backBtn.focus({ preventScroll: true });

    const atBottom = () => lgLogEl.scrollTop + lgLogEl.clientHeight >= lgLogEl.scrollHeight - 6;
    let restoreTop = null, stopSettle = null;
    function cancelSettle() {
      stopSettle?.();
      stopSettle = null;
    }
    // 后端没有回放结束标记。按控制台的间隔判断空回放和短回放，避免后续实时日志跳回旧位置。
    function waitForReplay() {
      cancelSettle();
      if (restoreTop !== null) {
        stopSettle = ctx.timer(() => { restoreTop = stopSettle = null; }, 100);
      }
    }
    const stop = ctx.stream(`/api/tunnels/${encodeURIComponent(t.id)}/console`, data => {
      if (!lgLogEl || st.lgId !== t.id) return;
      const line = typeof data === "string" ? data : (data && typeof data.line === "string" ? data.line : JSON.stringify(data));
      if (!line) return;
      const atEnd = atBottom();
      lgEmptyEl.hidden = true;
      lgLogEl.append(makeLogLine(line));
      if (restoreTop !== null) {
        // 历史可能分批送达。滚动范围恢复前先跟到底部，用户主动向上滚动时停止恢复。
        if (atEnd) lgLogEl.scrollTop = restoreTop;
        if (!atEnd || !atBottom()) restoreTop = null;
        waitForReplay();
      } else if (atEnd) lgLogEl.scrollTop = lgLogEl.scrollHeight;
      logScroll.paint();
    }, {
      onOpen() {
        // 每次连接都从头回放。等重连成功再清掉上一份，空回放也要恢复空状态。
        if (!lgLogEl || st.lgId !== t.id) return;
        if (!atBottom()) restoreTop = lgLogEl.scrollTop;
        waitForReplay();
        lgLogEl.replaceChildren();
        lgEmptyEl.hidden = false;
        logScroll.paint();
      },
      onError: cancelSettle, // 回放中途再次断开，留到下次连接时继续恢复阅读位置。
    });
    stopLogStream = () => { cancelSettle(); stop(); };
  }

  function closeLog(silent = false) {
    if (stopLogStream) { stopLogStream(); stopLogStream = null; }
    if (logScroll) { logScroll.destroy(); logScroll = null; }
    const prevId = st.lgId;
    st.lgId = "";
    if (lgEl) { lgEl.remove(); lgEl = null; }
    lgPillBox = lgRunBox = lgLogEl = lgEmptyEl = null;
    tunSec.classList.remove("is-lg");
    tunHead.inert = false;
    listWrap.inert = false;
    listScroll.paint();
    placeHl(false);
    if (!silent && prevId) {
      listEl.querySelector(`.stn-row[data-t="${CSS.escape(prevId)}"] [data-a="log"]`)?.focus({ preventScroll: true });
    }
  }

  ctx.on(document, "keydown", e => {
    if (e.key === "Escape" && st.lgId && !document.querySelector(".k-mask, .k-menu")) {
      e.preventDefault();
      closeLog(false);
    }
  });

  // ---- 拉取隧道列表 & 连接中/常规/读错自动刷新 ----
  function scheduleTunPoll() {
    stopTunPoll?.();
    stopTunPoll = null;
    const fast = !st.tunsErr && st.tuns.some(t => t.running && !t.online);
    stopTunPoll = ctx.timer(() => {
      stopTunPoll = null;
      loadTunnels();
    }, fast ? 1000 : 5000);
  }

  async function loadTunnels() {
    const my = ++tunReqSeq;
    try {
      const list = await ctx.api.get("/api/tunnels");
      if (my < tunApplied) return;
      tunApplied = my;
      st.tuns = Array.isArray(list) ? list : [];
      st.tunsLoading = false;
      st.tunsErr = null;
      if (!st.tuns.length) st.pf = "";
      paintTunnels(false);
      if (wantLog) {
        const hit = st.tuns.find(t => t.id === wantLog);
        wantLog = "";
        if (hit) openLog(hit);
      }
      scheduleTunPoll();
    } catch (e) {
      if (isLeft(e) || my < tunApplied) return;
      tunApplied = my;
      st.tunsLoading = false;
      st.tunsErr = {
        raw: (e && e.raw) || "无法读取隧道列表",
        hint: (e && e.hint) || TIP.loadErr,
      };
      paintTunnels(false);
      scheduleTunPoll();
    }
  }

  // ---- 订阅共享数据（appInfo、servers） ----
  const syncAppInfo = info => {
    if (!info || typeof info !== "object") return;
    const prevLocal = st.local;
    const prevManage = st.canManage;
    const prevBase = st.info && st.info.base;
    st.info = info;
    st.local = info.local !== false;
    st.canManage = Boolean(info.canManage ?? st.local);
    const cfg = info.config || {};
    const f = st.frps;
    const nextHost = cfg.frpsAddr || "";
    const nextPort = cfg.frpsPort > 0 ? String(cfg.frpsPort) : "7000";
    const nextTokenSet = !!cfg.frpsTokenSet;
    const nextTokenBroken = !!cfg.frpsTokenBroken;
    if (!f.inited || isDirtyFrps() === 0) {
      f.host = nextHost;
      f.port = nextPort;
      f.h = nextHost;
      f.p = nextPort;
      f.inited = true;
    } else {
      f.host = nextHost;
      f.port = nextPort;
    }
    f.tokenSet = nextTokenSet;
    f.tokenBroken = nextTokenBroken;
    paintFrps();
    // 公网地址一格：appInfo 里的 publicHost 同步进来（没在改的跟随，改着的草稿不打断）
    const p = st.pub;
    const nextPub = typeof cfg.publicHost === "string" ? cfg.publicHost : "";
    if (!p.inited || pubDirty() === 0) {
      p.host = nextPub;
      p.h = nextPub;
      p.inited = true;
    } else {
      p.host = nextPub;
    }
    syncPubCell();
    paintPub();
    if (prevLocal !== st.local || prevManage !== st.canManage) {
      paintOpenFrpCard();
      paintNatFrpCard();
    } else if (prevBase !== info.base) {
      const frpcEl = cardNatFrp.querySelector(".stn-frpc");
      if (frpcEl) setTip(frpcEl, frpcStepsTip(st.info));
    }
  };

  ctx.sub(appInfo, syncAppInfo);
  ctx.sub(servers, list => {
    st.serversList = Array.isArray(list) ? list : [];
  });

  // 首屏初始化
  paintOpenFrpCard();
  paintNatFrpCard();
  paintFrps();
  syncPubCell();
  paintPub();
  paintTunnels(false);

  ctx.run(async () => {
    await Promise.allSettled([
      appInfo.load().then(syncAppInfo),
      servers.load().then(list => { st.serversList = Array.isArray(list) ? list : []; }),
      loadAccounts(),
      loadTunnels(),
    ]);
  });

  return {
    reset() {
      closeLog(true);
    },
    unmount() {
      closeMenu({ restoreFocus: false, instant: true });
      if (stopLogStream) { stopLogStream(); stopLogStream = null; }
      if (logScroll) { logScroll.destroy(); logScroll = null; }
      if (stopAuthPoll) { stopAuthPoll(); stopAuthPoll = null; }
      if (stopTunPoll) { stopTunPoll(); stopTunPoll = null; }
      listScroll.destroy();
    },
  };
}
