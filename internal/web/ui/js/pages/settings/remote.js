// 全局设置 -> 手机远程管理（MASTER 第 4.2、6、12 节；B5-14）。
// 左栏：总开关（未设密码时点击即就地拦下并记住想开）、访问密码（离开前未保存拦）、放行防火墙命令。
// 右栏：手机扫码访问二维码（离线 ES 模块 qrSvg 生成，四态切换 + 局域网 IP 排序与切换持久化）。
// 12-16 加：左栏访问密码下面「局域网设备的文件权限」两个开关（PUT /api/files/lan，点了即时生效）。打开「上传、修改和删除文件」时「浏览和下载文件」一起开，
// 关掉「浏览和下载文件」时另一个一起关，以返回值为准。只能在开服的电脑上拨：在局域网打开时两个开关灰着。

import { api as rawApi, hasAuthMeta, isLeft } from "../../core/api.js";
import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, linuxFirewall } from "../../core/env.js";
import { curve, ms, reduced } from "../../core/motion.js";
import { spinWhile } from "../../kit/busy.js";
import { confirm } from "../../kit/confirm.js";
import { copyText } from "../../kit/copy.js";
import { closeMenu, openMenu } from "../../kit/menu.js";
import { attachVScroll } from "../../kit/scroll.js";
import { shake } from "../../kit/shake.js";
import { skeletonRows } from "../../kit/states.js";
import { swapEl } from "../../kit/swap.js";
import { createSwitch } from "../../kit/switch.js";
import { setTip } from "../../kit/tip.js";
import { toastErr } from "../../kit/toast.js";
import { icon } from "../../lib/icons.js";
import { inOrder } from "../../lib/in-order.js";
import { qrSvg } from "../../lib/qrcode.js";
import { saveQueue } from "../../lib/save-queue.js";

const IP_STORE_KEY = "amh_lan_ip";
const DUMMY_QR = "MineDeck";
const CHECK_MS = 1200;
const CLI_CMD = "minedeck setup / minedeck config";

// 开关拨过以后要重启才生效：Linux 无界面版是 systemd 服务，写明重启命令
const tipOn = headless => "通过局域网内手机、平板或其他电脑的浏览器打开 MineDeck 管理页，需设置访问密码；"
  + (headless ? "开启后执行 sudo systemctl restart minedeck 生效。\n" : "开启后重启程序生效。\n")
  + "设备需与本机处于同一局域网（同一 Wi-Fi 或路由器）。\n"
  + "供玩家加入游戏的联机地址在各服务器的页头和卡片上，不在此处。";
const TIP_QR = "使用手机相机或浏览器扫码，输入访问密码即可管理；手机需与本机处于同一局域网（同一 Wi-Fi 或路由器）。";
const TIP_IPS = "切换局域网地址：若当前二维码无法访问，可切换其他网卡地址（家用路由器常见为 192.168.x.x）";
const tipRestart = headless => (headless
  ? "手机远程管理已开启，执行 sudo systemctl restart minedeck 后生效；重启后此处将显示扫码地址与二维码。"
  : "手机远程管理已开启，重启 MineDeck 后生效；重启后此处将显示扫码地址与二维码。");
const TIP_FW = "若局域网设备仍无法访问，请以管理员身份在 CMD 中运行此命令，放行防火墙端口。";
const FW_MAC = "macOS 询问是否允许传入连接时，请选择「允许」"; // Mac 的防火墙按程序放行，没有要运行的命令
const TIP_FW_LINUX = "Linux 环境可通过防火墙命令或路由器端口转发说明检查连通性。";
const TIP_CLI = "Linux 无界面版中，监听模式、TLS 证书与可信反向代理通过服务器命令行（minedeck setup / minedeck config）管理；修改后重启服务生效。";
const TIP_RO_LOCKED = "已配置可信反向代理或公网模式，不能在网页中开关；请在服务器命令行执行 minedeck config 修改并执行 sudo systemctl restart minedeck 重启服务生效。";
const NEED_PW = "请先设置访问密码；输入并点击保存后，将同时开启手机远程管理";
const TIP_FREAD = "允许局域网登录的设备在服务器详情的「文件」中浏览、查看和下载服务器文件夹内的文件。转发密钥与 MineDeck 的内部文件仍不可查看。";
const TIP_FWRITE = "允许局域网登录的设备上传、修改、重命名、移动和删除服务器文件夹内的文件。上传插件或模组即允许其在开服时运行，请仅在可信的网络中开启。MineDeck 的内部文件、运行中服务器的存档仍不可修改。";
const FILES_LOCAL_ONLY = "仅可在开服电脑上修改";

const AUDIT_LABELS = {
  login_success: "登录成功",
  login_failed: "密码错误",
  ban_triggered: "触发封禁",
  ban_suppressed_summary: "高频拦截摘要",
  logout: "退出登录",
  password_reset: "重置密码",
  session_kicked: "踢出设备",
  session_revoked: "会话吊销",
};

function fmtTime(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  const pad = n => String(n).padStart(2, "0");
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

function makeIcon(name, cls = "") {
  const wrap = h("span", { html: icon(name, cls) });
  return wrap.firstElementChild;
}

// 局域网 IP 优先级：家用 192.168.* -> 10.* -> 172.16-31.*（多为虚拟网卡）-> 其他 -> 169.254.* 链路本地垫底
function lanIPRank(ip) {
  if (/^192\.168\./.test(ip)) return 0;
  if (/^10\./.test(ip)) return 1;
  if (/^172\.(1[6-9]|2\d|3[01])\./.test(ip)) return 2;
  if (/^169\.254\./.test(ip)) return 4;
  return 3;
}

function rankIPs(list) {
  const uniq = [...new Set((Array.isArray(list) ? list : []).filter(Boolean).map(String))];
  return uniq.sort((a, b) => (lanIPRank(a) - lanIPRank(b)) || a.localeCompare(b));
}

function readSavedIP() {
  try { return localStorage.getItem(IP_STORE_KEY) || ""; } catch { return ""; }
}

function saveIP(ip) {
  try {
    if (ip) localStorage.setItem(IP_STORE_KEY, ip);
    else localStorage.removeItem(IP_STORE_KEY);
  } catch { /* 忽略隐私模式异常 */ }
}

function utf8Bytes(s) {
  return new TextEncoder().encode(String(s || "")).length;
}

export function mount(ctx) {
  let alive = true;
  const st = {
    on: false,
    live: false,
    set: false,
    want: false,
    port: 27333,
    ips: [],
    ipIdx: 0,
    draft: "",
    lastUnderState: "",
    lastQrUrl: "",
    https: false,
    listenMode: "",
    local: true,
    headless: false,
    weakPassword: false,
    remoteSwitchLocked: false,
    tlsSelfSigned: false,
    authMode: "",
    localPort: 0,
    keyFileError: "",
    trustedProxies: [],
    unseenAuthAlerts: 0,
    sessions: [],
    audit: [],
    authLoaded: false,
    authGot: false, // 在线设备、登录记录第一次回来以前，两块列表放骨架
  };

  let saveTickTimer = 0;

  const curUrl = () => (st.ips[st.ipIdx] ? `${st.https ? "https" : "http"}://${st.ips[st.ipIdx]}:${st.port}` : "");
  const curState = () => (!st.on ? "off" : !st.live ? "restart" : st.ips.length ? "live" : "noip");
  const fwCmd = () => {
    if (st.headless) {
      return st.listenMode === "public"
        ? `公网 HTTPS 模式请放行端口 ${st.port}/tcp：${linuxFirewall(st.port, "tcp")}；并确认反向代理或 TLS 证书路径有效。`
        : `${linuxFirewall(st.port, "tcp")}。`;
    }
    if (env.isMac) return FW_MAC;
    return `netsh advfirewall firewall add rule name="MineDeck" dir=in action=allow protocol=TCP localport=${st.port}`;
  };
  const isSwitchLocked = () => st.headless
    && (st.remoteSwitchLocked || st.listenMode === "public" || st.trustedProxies.length > 0 || st.localPort > 0);
  const pwTip = () => st.headless
    ? (st.set
      ? "已设置访问密码（至少 12 个字符，最长 72 字节）；如需修改，输入新密码并保存即可"
      : "开启手机远程管理前必须先设置访问密码（至少 12 个字符，最长 72 字节）")
    : (st.set
      ? "已设置访问密码（最长 72 字节）；如需修改，输入新密码并保存即可"
      : "开启手机远程管理前必须先设置访问密码（最长 72 字节）");
  const pwPh = () => st.headless
    ? (st.set ? "已设置（至少 12 个字符，最长 72 字节）" : "至少 12 个字符，最长 72 字节（必填）")
    : (st.set ? "已设置（最长 72 字节）" : "输入访问密码（必填）");
  const pwNeed = () => (st.set ? "请输入新密码" : "请先输入访问密码");
  const tgNeedsPw = () => !st.on && !st.set && !st.draft;
  const qrAria = s => (
    s === "live" ? `访问地址二维码：${curUrl()}`
      : s === "restart" ? "访问地址二维码（重启后生效）"
        : s === "noip" ? "访问地址二维码（未检测到局域网 IP）"
          : "访问地址二维码（未开启）"
  );

  // ---- 左栏 ----
  const sw = createSwitch({
    label: "开启手机远程管理",
    checked: false,
    tip: tipOn(st.headless),
    onChange: next => {
      ctx.run(() => handleToggle(next));
    },
  });
  const secBanner = h("div", { class: "sr-sec-note", hidden: true });
  const weakBanner = h("div", { class: "sr-sec-note is-warn", hidden: true },
    makeIcon("warn"),
    h("span", { text: "当前访问密码较弱，建议修改为 12 位以上强密码" }),
  );
  const keyBanner = h("div", { class: "sr-sec-note is-warn", hidden: true },
    makeIcon("warn"),
    h("span", { text: "主密钥文件（secret.key）权限或读取异常，已保存的 API Key 与穿透令牌暂无法读写；请检查数据文件夹下 secret.key 的属主与 0600 权限" }),
  );
  const bannersWrap = h("div", { class: "sr-banners", hidden: true }, secBanner, weakBanner, keyBanner);

  const swWrap = h("div", { class: "sr-tg-row" }, sw.el);
  const roSwitchText = h("span", { class: "sr-ro-txt" });
  const roSwitchRow = h("div", { class: "sr-ro-row", hidden: true, "data-tip": TIP_RO_LOCKED },
    makeIcon("lock"),
    roSwitchText,
    h("span", { class: "sr-ro-tag", text: "由命令行管理" }),
  );

  const curInput = h("input", {
    type: "password",
    autocomplete: "current-password",
    spellcheck: "false",
    placeholder: "输入当前访问密码以确认身份",
    "aria-label": "当前访问密码",
  });
  const curMsg = h("span", { class: "sr-cur-msg" });
  const curBox = h("label", { class: "sr-cur-in" }, curInput, curMsg);
  const curField = h("div", { class: "sr-fld sr-cur", hidden: true },
    h("span", { class: "sr-lb" }, h("span", { text: "当前访问密码" })),
    curBox,
  );

  const pwLblSpan = h("span", { "data-sr-k": "pwtip", text: "访问密码" });
  const pwInput = h("input", {
    type: "password",
    autocomplete: "new-password",
    spellcheck: "false",
    "aria-label": "访问密码",
  });
  const pwMsg = h("span", { class: "sr-msg" });
  const pwSaveBtn = h("button", {
    type: "button",
    class: "k-btn-ico sr-save",
    "data-sr-act": "save",
    "aria-label": "保存访问密码",
    html: icon("save"),
  });
  const pwBox = h("label", { class: "sr-in" }, pwInput, pwMsg, pwSaveBtn);
  const pwField = h("div", { class: "sr-fld" },
    h("span", { class: "sr-lb" }, pwLblSpan),
    pwBox,
  );

  const cliModeVal = h("span", { class: "sr-cli-v" });
  const cliModeRow = h("div", { class: "sr-cli-r" }, h("span", { class: "sr-cli-k", text: "监听模式" }), cliModeVal);
  const cliCertVal = h("span", { class: "sr-cli-v" });
  const cliCertRow = h("div", { class: "sr-cli-r", "data-tip": "通过 minedeck setup、minedeck tls-regen 或安装自定义 TLS 证书配置" },
    h("span", { class: "sr-cli-k", text: "HTTPS 证书" }),
    cliCertVal,
  );
  const cliProxyVal = h("span", { class: "sr-cli-v k-mono" });
  const cliProxyRow = h("div", { class: "sr-cli-r", "data-tip": "拒绝 0.0.0.0/0 与 ::/0，仅填写可信反代地址或窄网段" },
    h("span", { class: "sr-cli-k", text: "可信反向代理" }),
    cliProxyVal,
  );
  const cliKeyRow = h("div", { class: "sr-cli-r", hidden: true },
    h("span", { class: "sr-cli-k", text: "主密钥文件" }),
    h("span", { class: "sr-cli-v is-warn", text: "读取异常" }),
  );
  const cliCopyBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sr-act": "cli",
    "aria-label": "复制命令行入口",
    "data-tip": "复制",
    html: icon("copy"),
    onclick: () => copyText(CLI_CMD, { trigger: cliCopyBtn }),
  });
  const cliField = h("div", { class: "sr-fld", hidden: true, "data-sr-cli": "" },
    h("span", { class: "sr-lb" },
      h("span", { "data-tip": TIP_CLI, text: "服务端接入配置" }),
      h("span", { class: "sr-lb-tag", "data-tip": TIP_CLI, text: "由命令行管理" }),
    ),
    h("div", { class: "sr-cli" },
      cliModeRow,
      cliCertRow,
      cliProxyRow,
      cliKeyRow,
      h("div", { class: "sr-cli-cmd" }, h("code", { text: CLI_CMD }), cliCopyBtn),
    ),
  );

  const localPortNote = h("div", { class: "sr-subnote", hidden: true });

  const fwLabelSpan = h("span", { "data-tip": TIP_FW, text: "放行防火墙" });
  const fwTextNode = document.createTextNode(fwCmd());
  const fwCopyBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "data-sr-act": "fw",
    "aria-label": "复制防火墙命令",
    "data-tip": "复制",
    html: icon("copy"),
    onclick: () => copyText(fwCmd(), { trigger: fwCopyBtn }),
  });
  const fwBox = h("div", { class: "sr-cmd" }, fwTextNode, fwCopyBtn);
  const fwField = h("div", { class: "sr-fld sr-fw" },
    h("span", { class: "sr-lb" }, fwLabelSpan),
    fwBox,
  );

  // 存完以后重新取程序信息，返回取到的。必须另取一次：保存以前就在路上的那次带回来的是旧值，搭上它，开关会被改回旧的状态。
  // 取的途中又取了一次的，前一次等后一次、交回它取到的：前一次自己交出来的是共用的那一份，这时可能还没换成新的；
  // 也不能只等订阅送来，后一次取到的与缓存相同时订阅者收不到通知（core/data.js）
  let infoLast = null;
  const refreshInfo = async () => {
    infoLast = appInfo.refresh(true).catch(() => null);
    let asked, info;
    do { asked = infoLast; info = await asked; } while (asked !== infoLast);
    return info;
  };
  const syncFiles = info => files.sync({ read: !!info.config?.lanFilesRead, write: !!info.config?.lanFilesWrite });

  // 局域网设备的文件权限：两个开关一行一个（12-16）
  let canManageFiles = true;
  const files = saveQueue({
    saved: { read: false, write: false },
    // 打开「修改」时「浏览」一起开，关掉「浏览」时「修改」一起关（同后端）
    merge: (now, patch) => ({
      read: patch.read ?? (patch.write || now.read),
      write: patch.write ?? (patch.read !== false && now.write),
    }),
    // 写请求不绑定在这一页上：操作后立即离开时，排着的也要保存完，否则界面上已经关闭的权限实际仍然开放
    save: async patch => {
      const r = await rawApi.put("/api/files/lan", patch);
      return r && typeof r === "object" ? { read: !!r.read, write: !!r.write } : undefined;
    },
    paint: () => { if (alive) paintFiles(); },
    fail: e => { if (!e || !e.needLogin) toastErr("保存局域网设备的文件权限失败", e); },
    // 取到的再对一遍，不靠订阅：它与缓存相同时订阅者收不到通知（core/data.js）。连着关了又开、后一次存上了却没收到回答时就是这样
    after: async () => {
      const info = await refreshInfo();
      if (!info) return;
      syncFiles(info);
      if (alive) paintFiles();
    },
  });
  const swFRead = createSwitch({ label: "浏览和下载文件", tip: TIP_FREAD, onChange: v => ctx.run(() => setFiles({ read: v })) });
  const swFWrite = createSwitch({ label: "上传、修改和删除文件", tip: TIP_FWRITE, onChange: v => ctx.run(() => setFiles({ write: v })) });
  swFRead.el.dataset.srAct = "fread";
  swFWrite.el.dataset.srAct = "fwrite";
  const filesField = h("div", { class: "sr-fld sr-files" },
    h("span", { class: "sr-lb" }, h("span", { text: "局域网设备的文件权限" })),
    h("div", { class: "sr-ftg" }, swFRead.el),
    h("div", { class: "sr-ftg" }, swFWrite.el),
  );

  async function askLogout(actionFn) {
    const ans = await confirm({
      icon: "kick",
      danger: true,
      title: "退出当前登录？",
      body: "将结束当前浏览器会话，下次打开管理页需重新输入访问密码。",
      okText: "退出登录",
    });
    if (ans !== "ok" || !alive) return;
    try {
      await actionFn();
      location.reload();
    } catch (e) {
      if (!isLeft(e)) toastErr("退出登录失败", e);
    }
  }

  const logoutBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-sdg sr-out",
    hidden: true,
    "data-tip": "结束当前会话并清除登录状态",
    onclick: () => ctx.run(() => askLogout(() => ctx.api.post("/api/logout", {}))),
  }, makeIcon("kick"), "退出当前登录");

  const leftBody = h("div", { class: "sr-body" },
    bannersWrap, swWrap, roSwitchRow, curField, pwField, cliField, localPortNote, filesField, fwField, logoutBtn);
  const leftCol = h("section", { class: "sr-col", "aria-label": "手机远程管理" },
    h("div", { class: "sr-lw" }, leftBody),
  );

  // ---- 右栏：扫码区 + 在线设备 + 登录记录 ----
  const qrBox = h("div", {
    class: "sr-qr is-dim",
    role: "img",
    "aria-label": qrAria("off"),
    html: qrSvg(DUMMY_QR),
  });
  st.lastQrUrl = DUMMY_QR;
  const underEl = h("div", { class: "sr-under", "data-st": "off" });

  const sessRefreshBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": "刷新在线设备",
    "data-tip": "刷新",
    html: icon("refresh"),
    onclick: () => ctx.run(() => refreshAuthPanels(sessRefreshBtn)),
  });
  const sessListEl = h("div", { class: "sr-list" });
  const sessSection = h("div", { class: "sr-sec", "data-sr-sec": "sessions", hidden: true },
    h("div", { class: "sr-sec-hd" },
      h("span", { class: "sr-lb" }, h("span", { text: "在线设备" })),
      sessRefreshBtn,
    ),
    sessListEl,
  );

  const auditSeenBtn = h("button", {
    type: "button",
    class: "k-btn k-btn-sm",
    hidden: true,
    text: "全部已读",
    onclick: () => ctx.run(async () => {
      try {
        await ctx.api.post("/api/auth/audit/seen", {});
        st.unseenAuthAlerts = 0;
        paintAuthPanels();
        await appInfo.refresh().catch(() => {});
      } catch (e) {
        if (!isLeft(e)) toastErr("标记已读失败", e);
      }
    }),
  });
  const auditRefreshBtn = h("button", {
    type: "button",
    class: "k-btn-ico",
    "aria-label": "刷新登录记录",
    "data-tip": "刷新",
    html: icon("refresh"),
    onclick: () => ctx.run(() => refreshAuthPanels(auditRefreshBtn)),
  });
  const auditListEl = h("div", { class: "sr-list" });
  const auditSection = h("div", { class: "sr-sec", "data-sr-sec": "audit", hidden: true },
    h("div", { class: "sr-sec-hd" },
      h("span", { class: "sr-lb" }, h("span", { text: "最近登录记录" })),
      auditSeenBtn,
      auditRefreshBtn,
    ),
    auditListEl,
  );

  const rightBody = h("div", { class: "sr-body" },
    h("span", { class: "sr-lb" }, h("span", { "data-tip": TIP_QR, text: "手机扫码访问" })),
    h("div", { class: "sr-qrw" }, qrBox, underEl),
    sessSection,
    auditSection,
  );
  const rightCol = h("section", { class: "sr-col", "aria-label": "手机扫码访问" },
    h("div", { class: "sr-lw" }, rightBody),
  );

  const root = h("div", { class: "sr" }, leftCol, rightCol);
  ctx.el.replaceChildren(root);
  const leftScroll = attachVScroll(leftBody, { fade: true });
  const rightScroll = attachVScroll(rightBody, { fade: true });
  ctx.on(window, "resize", () => {
    leftScroll.paint();
    rightScroll.paint();
  });

  function showCurBad(msg) {
    curBox.classList.add("is-bad");
    curMsg.textContent = msg;
    curInput.focus();
    shake(curBox);
  }

  function clearCurBad() {
    curBox.classList.remove("is-bad");
    curMsg.textContent = "";
  }

  function paintAuthPanels() {
    const authOk = hasAuthMeta();
    root.classList.toggle("has-auth", authOk);
    sessSection.hidden = !authOk;
    auditSection.hidden = !authOk;
    logoutBtn.hidden = !(authOk && st.authMode === "session");

    if (!authOk) {
      secBanner.hidden = true;
      weakBanner.hidden = true;
      keyBanner.hidden = true;
      bannersWrap.hidden = true;
      curField.hidden = true;
      cliField.hidden = true;
      localPortNote.hidden = true;
      leftScroll.paint();
      rightScroll.paint();
      return;
    }

    const active = st.on || st.live;
    if (st.headless && (!active || st.listenMode === "local")) {
      secBanner.hidden = false;
      secBanner.className = "sr-sec-note";
      secBanner.replaceChildren(makeIcon("shield"), h("span", { text: "当前仅监听本机回环地址，外部设备无法直连" }));
    } else if (active && st.https) {
      secBanner.hidden = false;
      secBanner.className = "sr-sec-note is-ok";
      secBanner.replaceChildren(makeIcon("shield"), h("span", { text: st.listenMode === "public" ? "已启用公网 HTTPS 加密访问" : "已启用 HTTPS 加密访问" }));
    } else if (st.headless && active) {
      secBanner.hidden = false;
      secBanner.className = "sr-sec-note is-warn";
      secBanner.replaceChildren(makeIcon("info"), h("span", {
        text: "当前为局域网明文访问（仅限私网 IP），请在可信局域网内使用",
      }));
    } else {
      secBanner.hidden = true;
    }

    weakBanner.hidden = !(st.headless && st.weakPassword && st.set);
    keyBanner.hidden = !st.keyFileError;
    if (st.keyFileError) setTip(keyBanner, st.keyFileError);
    bannersWrap.hidden = secBanner.hidden && weakBanner.hidden && keyBanner.hidden;
    curField.hidden = !(st.headless && !st.local && st.set);

    cliField.hidden = !st.headless;
    if (st.headless) {
      const m = st.listenMode || (active ? "lan" : "local");
      const modeLabel = m === "public" ? "公网 HTTPS" : m === "lan" ? "局域网（仅私网 IP）" : "仅本机（127.0.0.1）";
      const modeTip = m === "public"
        ? "监听公网或反代入口，仅通过 HTTPS 或受信任反向代理提供访问"
        : m === "lan" ? "仅允许私网网段与合法 Host 访问，不暴露公网" : "仅监听 127.0.0.1，需在本机或通过 SSH 端口转发访问";
      cliModeVal.textContent = modeLabel;
      setTip(cliModeRow, modeTip);

      if (st.https) {
        cliCertVal.textContent = st.localPort > 0
          ? "由反向代理终止 TLS"
          : st.tlsSelfSigned ? "已启用自签证书" : "已配置自定义证书";
        cliCertVal.className = "sr-cli-v is-ok";
      } else {
        cliCertVal.textContent = "未启用（明文 HTTP）";
        cliCertVal.className = m === "lan" ? "sr-cli-v is-warn" : "sr-cli-v";
      }
      cliProxyVal.textContent = st.trustedProxies.length
        ? st.trustedProxies.join(", ")
        : (st.localPort > 0 || m === "public" ? "已配置" : "未配置");
      cliKeyRow.hidden = !st.keyFileError;
      if (st.keyFileError) setTip(cliKeyRow, st.keyFileError);
    }

    if (st.localPort > 0) {
      localPortNote.hidden = false;
      localPortNote.textContent = `已启用反向代理回环分口，本机维护端口：127.0.0.1:${st.localPort}`;
    } else {
      localPortNote.hidden = true;
    }

    auditSeenBtn.hidden = !(st.unseenAuthAlerts > 0);

    if (!st.authGot) {
      sessListEl.replaceChildren(skeletonRows({ count: 2 }));
    } else if (!st.sessions.length) {
      sessListEl.replaceChildren(h("div", { class: "sr-empty", text: "暂无在线登录设备" }));
    } else {
      sessListEl.replaceChildren(...st.sessions.map(s => {
        const kickBtn = h("button", {
          type: "button",
          class: "k-btn k-btn-sm",
          text: s.current ? "退出" : "踢下线",
          onclick: () => ctx.run(async () => {
            if (s.current) {
              await askLogout(() => ctx.api.del(`/api/auth/sessions/${encodeURIComponent(s.id)}`));
              return;
            }
            try {
              await ctx.api.del(`/api/auth/sessions/${encodeURIComponent(s.id)}`);
              await loadAuthPanels();
            } catch (e) {
              if (!isLeft(e)) toastErr("踢出设备失败", e);
            }
          }),
        });
        const name = String(s.device || "浏览器设备").slice(0, 48);
        const ip = s.lastIp || s.createdIp || "未知地址";
        const loginAt = fmtTime(s.createdAt);
        const activeAt = fmtTime(s.lastActiveAt || s.createdAt);
        const sub = `${ip} · 登录 ${loginAt} · 活跃 ${activeAt}`;
        const subTip = `${ip} · 登录 ${loginAt} · 最近活跃 ${activeAt}`;
        return h("div", { class: "sr-item" },
          h("div", { class: "sr-item-m" },
            h("div", { class: "sr-item-t" },
              h("span", { text: name }),
              s.current ? h("span", { class: "sr-tag", text: "当前设备" }) : null,
            ),
            h("div", { class: "sr-item-s", "data-tip": subTip, text: sub }),
          ),
          kickBtn,
        );
      }));
    }

    const latestAudit = st.audit.slice(0, 12);
    if (!st.authGot) {
      auditListEl.replaceChildren(skeletonRows({ count: 2 }));
    } else if (!latestAudit.length) {
      auditListEl.replaceChildren(h("div", { class: "sr-empty", text: "暂无登录记录" }));
    } else {
      auditListEl.replaceChildren(...latestAudit.map(ev => {
        const label = AUDIT_LABELS[ev.event] || ev.event || "记录";
        const warn = ev.event === "login_failed" || ev.event === "ban_triggered" || ev.event === "ban_suppressed_summary" || ev.event === "session_revoked";
        const meta = [fmtTime(ev.ts), ev.ip, ev.detail].filter(Boolean).join(" · ");
        const evTip = ev.event === "login_success" && ev.detail && ev.detail.includes("新")
          ? "设备切换网络后正常登录成功不会触发安全警报"
          : undefined;
        return h("div", { class: "sr-item" },
          h("div", { class: "sr-item-m" },
            h("div", { class: "sr-item-t" },
              h("span", { class: "sr-aud-ev" + (warn ? " is-warn" : ""), "data-tip": evTip, text: label }),
            ),
            h("div", { class: "sr-item-s", text: meta }),
          ),
        );
      }));
    }
    leftScroll.paint();
    rightScroll.paint();
  }

  // say 是自己点的刷新：没取到要说一声（两份都没取到也只说一次）。自动取的不说。没取到的那份留着上次的
  // 踢下线以后马上会再取一次：先发后到的那次还带着刚踢掉的设备，不能盖回来
  const authOrder = inOrder();
  async function loadAuthPanels(say = false) {
    if (!hasAuthMeta() || !alive) return;
    const n = authOrder.ask();
    let err = null;
    const get = url => ctx.api.get(url).catch(e => { if (isLeft(e)) throw e; err ||= e; return null; });
    try {
      const [sr, ar] = await Promise.all([get("/api/auth/sessions"), get("/api/auth/audit")]);
      if (!alive || ((sr || ar) && !authOrder.use(n))) return;
      st.authGot = true;
      if (sr && Array.isArray(sr.sessions)) st.sessions = sr.sessions;
      if (ar && Array.isArray(ar.items)) st.audit = ar.items;
      if (ar && "unseenAlerts" in ar) st.unseenAuthAlerts = Number(ar.unseenAlerts) || 0;
      paintAuthPanels();
      if (say && err && !err.needLogin) toastErr("无法刷新在线设备和登录记录", err);
    } catch (e) {
      if (isLeft(e)) throw e;
    }
  }

  // 两颗刷新键取的是同一份数据：正在取的时候点另一颗，跟着转、不另发
  let refreshing = null;
  function refreshAuthPanels(btn) {
    return spinWhile(btn, () => refreshing ||= loadAuthPanels(true).finally(() => { refreshing = null; }));
  }

  // ---- 辅助反馈 ----
  function untickSave() {
    if (!saveTickTimer) return;
    clearTimeout(saveTickTimer);
    saveTickTimer = 0;
    pwSaveBtn.classList.remove("is-done");
    pwSaveBtn.innerHTML = icon("save");
  }

  function tickSave() {
    untickSave();
    pwSaveBtn.classList.add("is-done");
    pwSaveBtn.innerHTML = icon("check");
    saveTickTimer = setTimeout(() => {
      saveTickTimer = 0;
      if (!pwSaveBtn.isConnected) return;
      pwSaveBtn.classList.remove("is-done");
      pwSaveBtn.innerHTML = icon("save");
    }, CHECK_MS);
  }

  function showBad(shortText, fullText) {
    pwBox.classList.add("is-bad");
    pwMsg.textContent = shortText;
    setTip(pwMsg, fullText || shortText);
    shake(pwBox);
    pwInput.focus();
  }

  function clearBad() {
    pwBox.classList.remove("is-bad");
    pwMsg.textContent = "";
    setTip(pwMsg, "");
  }

  // ---- 绘左栏与灰态 ----
  function paintHoldState() {
    if (st.draft) {
      pwSaveBtn.removeAttribute("aria-disabled");
      setTip(pwSaveBtn, "保存");
    } else {
      pwSaveBtn.setAttribute("aria-disabled", "true");
      setTip(pwSaveBtn, pwNeed());
    }
    if (tgNeedsPw()) {
      sw.btn.setAttribute("aria-disabled", "true");
      setTip(sw.btn, NEED_PW);
    } else {
      sw.btn.removeAttribute("aria-disabled");
      setTip(sw.btn, tipOn(st.headless));
    }
  }

  function paintLeft() {
    const locked = isSwitchLocked();
    swWrap.hidden = locked;
    roSwitchRow.hidden = !locked;
    if (locked) {
      const roOn = st.listenMode === "public" || st.listenMode === "lan" || st.on;
      roSwitchRow.classList.toggle("is-on", roOn);
      roSwitchText.textContent = st.listenMode === "public"
        ? "远程访问已开启（公网模式）"
        : st.listenMode === "lan"
          ? "远程访问已开启（反代局域网模式）"
          : "远程访问由反向代理接管";
    }
    sw.setChecked(st.on, { silent: true });
    if (pwInput.placeholder !== pwPh()) pwInput.placeholder = pwPh();
    setTip(pwLblSpan, pwTip());
    pwBox.classList.toggle("is-dirty", !!st.draft);
    const fwText = st.headless || env.isMac; // 框里是一句说明，不是要复制去运行的命令
    fwLabelSpan.textContent = st.headless ? "放行端口说明" : env.isMac ? "防火墙" : "放行防火墙";
    setTip(fwLabelSpan, st.headless ? TIP_FW_LINUX : env.isMac ? "" : TIP_FW);
    fwBox.classList.toggle("is-txt", fwText);
    fwCopyBtn.hidden = fwText;
    fwTextNode.nodeValue = fwCmd();
    paintHoldState();
    paintAuthPanels();
  }

  // ---- 绘右栏（二维码 + 下方地址/状态） ----
  let qrSeq = 0;
  function paintQrContent(text, animate) {
    if (st.lastQrUrl === text && qrBox.firstElementChild) return;
    st.lastQrUrl = text;
    qrBox.dataset.u = text;
    const seq = ++qrSeq;
    const oldSvg = qrBox.firstElementChild;
    if (!animate || reduced() || !oldSvg || typeof oldSvg.animate !== "function") {
      qrBox.innerHTML = qrSvg(text);
      return;
    }
    const out = oldSvg.animate([{ opacity: 1 }, { opacity: 0 }], {
      duration: ms("--dur-out") || 90,
      easing: curve("--ease-in"),
      fill: "forwards",
    });
    out.finished.then(() => {
      if (seq !== qrSeq || !qrBox.isConnected) return;
      qrBox.innerHTML = qrSvg(text);
      const nextSvg = qrBox.firstElementChild;
      if (nextSvg && typeof nextSvg.animate === "function") {
        nextSvg.animate([{ opacity: 0 }, { opacity: 1 }], {
          duration: ms("--dur-in") || 220,
          easing: curve("--ease-out"),
        });
      }
    }, () => {});
  }

  function buildUnderNode(s) {
    if (s === "live") {
      const u = curUrl();
      const urlSpan = h("span", { class: "sr-u", text: u });
      const copyBtn = h("button", {
        type: "button",
        class: "k-btn-ico",
        "data-sr-act": "copy",
        "aria-label": "复制访问地址",
        "data-tip": "复制",
        html: icon("copy"),
        onclick: () => copyText(curUrl(), { trigger: copyBtn }),
      });
      const ipBtn = st.ips.length > 1
        ? h("button", {
            type: "button",
            class: "k-btn-ico",
            "data-sr-act": "ips",
            "aria-label": "切换局域网地址",
            "aria-haspopup": "menu",
            "aria-expanded": "false",
            "data-tip": TIP_IPS,
            html: icon("chevronDown", "sr-chev"),
            onclick: () => {
              openMenu(ipBtn, st.ips.map((ip, idx) => ({
                label: ip,
                mono: true,
                checked: idx === st.ipIdx,
                onSelect: () => {
                  if (idx === st.ipIdx) return;
                  st.ipIdx = idx;
                  saveIP(ip);
                  paintRight(true);
                },
              })), { align: "right", minWidth: 180 });
            },
          })
        : null;
      return h("div", { class: "sr-url" }, urlSpan, copyBtn, ipBtn);
    }
    if (s === "restart") {
      return h("div", { class: "sr-note" },
        makeIcon("info"),
        // Linux 上这一行不换行，放不下整条命令：写「重启服务后生效」，命令在悬停里
        h("span", { "data-tip": tipRestart(st.headless), text: st.headless ? "重启服务后生效" : "重启 MineDeck 后生效" }),
      );
    }
    if (s === "noip") {
      return h("div", { class: "sr-note" },
        makeIcon("warn"),
        h("span", { text: "未检测到本机局域网 IP，请确认已连接网络。" }),
      );
    }
    return null;
  }

  function paintRight(animate = false) {
    const s = curState();
    const live = s === "live";
    if (live) {
      const wasDim = qrBox.classList.contains("is-dim");
      paintQrContent(curUrl(), animate && !wasDim);
    } else {
      closeMenu({ instant: true });
    }
    qrBox.classList.toggle("is-dim", !live);
    qrBox.setAttribute("aria-label", qrAria(s));

    if (st.lastUnderState !== s) {
      st.lastUnderState = s;
      underEl.dataset.st = s;
      const node = buildUnderNode(s);
      if (animate) {
        swapEl(underEl, el => {
          if (node) el.replaceChildren(node);
          else el.replaceChildren();
        });
      } else {
        if (node) underEl.replaceChildren(node);
        else underEl.replaceChildren();
      }
    } else if (live) {
      const uEl = underEl.querySelector(".sr-u");
      const targetUrl = curUrl();
      if (uEl && uEl.textContent !== targetUrl) {
        if (animate) swapEl(uEl, targetUrl);
        else uEl.textContent = targetUrl;
      }
    }
  }

  // ---- 局域网设备的文件权限 ----
  function paintFiles() {
    const { read, write } = files.value;
    swFRead.setChecked(read, { silent: true });
    swFWrite.setChecked(write, { silent: true });
    const why = canManageFiles ? "" : FILES_LOCAL_ONLY;
    swFRead.setDisabled(!!why, why);
    swFWrite.setDisabled(!!why, why);
    if (!why) { swFRead.setTip(TIP_FREAD); swFWrite.setTip(TIP_FWRITE); }
  }
  // 拨一个：先照联动的规矩把两个开关拨好（看着即时），再存；存完以返回值为准，没存成拨回去
  async function setFiles(patch) {
    if (!canManageFiles) { paintFiles(); return; }
    await files.add(patch);
  }

  // ---- 交互：开关 / 保存密码 / 放弃 ----
  // 密码存上了就把框清空、保存键打勾；请求还没回来时框里又改过的不清，留着让人接着存（清了会以为存的是后来打的那个），
  // 也不打勾：框里现在这个还没存
  function clearSavedPw(saved) {
    if (pwInput.value !== saved) return;
    st.draft = "";
    pwInput.value = "";
    tickSave();
  }

  // 拨开关、存密码排成一队。上一次存完还要重新读程序信息和登录记录，这一会儿点保存不能没反应：等它收完尾再存
  let running = null;
  async function inLine(job) {
    running = job();
    try { return await running; } finally { running = null; }
  }

  async function handleToggle(turnOn) {
    if (running || isSwitchLocked()) {
      sw.setChecked(st.on, { silent: true });
      return;
    }
    await inLine(() => doToggle(turnOn));
  }

  async function doToggle(turnOn) {
    const v = pwInput.value;
    if (turnOn && !st.set && !v) {
      sw.setChecked(false, { silent: true });
      st.want = true;
      showBad("请先设置访问密码", NEED_PW);
      return;
    }
    const body = { listenLan: turnOn };
    if (v) {
      if (utf8Bytes(v) > 72) {
        sw.setChecked(st.on, { silent: true });
        showBad("最长 72 字节", "访问密码不能超过 72 字节（避免静默截断）");
        return;
      }
      if (st.headless && [...v].length < 12) {
        sw.setChecked(st.on, { silent: true });
        showBad("至少 12 个字符", "访问密码至少需要 12 个字符，建议包含字母、数字或符号");
        return;
      }
      body.lanPassword = v;
    }
    if (hasAuthMeta() && st.headless && !st.local && st.set) {
      if (!curInput.value) {
        sw.setChecked(st.on, { silent: true });
        showCurBad("请先输入当前密码");
        return;
      }
      body.currentPassword = curInput.value;
    }
    try {
      // 写请求不绑定在这一页上：保存途中离开的，存完也要刷新共用的程序信息，否则再回来时开关显示的是保存以前的状态
      await rawApi.put("/api/config", body);
      if (!alive) { await refreshInfo(); return; }
      if (body.lanPassword) {
        st.set = true;
        clearSavedPw(body.lanPassword);
        st.weakPassword = false;
        clearBad();
      }
      if (body.currentPassword) {
        curInput.value = "";
        clearCurBad();
      }
      st.on = turnOn;
      if (!turnOn) {
        st.live = false;
        if (st.headless) st.listenMode = "local";
      }
      st.want = false;
      paintLeft();
      paintRight(true);
      await refreshInfo();
      if (hasAuthMeta()) await loadAuthPanels().catch(() => {});
    } catch (e) {
      if (!alive) {
        if (!e || !e.needLogin) toastErr("保存手机远程管理设置失败", e);
        await refreshInfo();
        return;
      }
      sw.setChecked(st.on, { silent: true });
      if (!isLeft(e)) {
        if (body.currentPassword && e && (e.status === 403 || e.status === 401)) {
          showCurBad(e.message || "当前密码错误");
        } else if (body.lanPassword && e && e.status === 400) {
          showBad("密码强度不足", e.message || "访问密码不符合要求");
        } else {
          toastErr("保存手机远程管理设置失败", e);
        }
      }
      // 回答出错不等于没存上，存上了而回答没有送到的也有：重新取一次，开关照后端现在的值显示
      await refreshInfo();
    }
  }

  async function savePw() {
    if (running) {
      await running;
      if (!alive || !pwInput.value) return true; // 等的时候框清空了（连点了两下，或者离开时等上一次存完）：没有要存的了
      if (running) return savePw();
    }
    return inLine(doSavePw);
  }

  async function doSavePw() {
    const v = pwInput.value;
    if (!v) {
      showBad(pwNeed());
      return false;
    }
    if (utf8Bytes(v) > 72) {
      showBad("最长 72 字节", "访问密码不能超过 72 字节（避免静默截断）");
      return false;
    }
    if (st.headless && [...v].length < 12) {
      showBad("至少 12 个字符", "访问密码至少需要 12 个字符，建议包含字母、数字或符号");
      return false;
    }
    const body = { lanPassword: v };
    if (st.want) body.listenLan = true;
    if (hasAuthMeta() && st.headless && !st.local && st.set) {
      if (!curInput.value) {
        showCurBad("请先输入当前密码");
        return false;
      }
      body.currentPassword = curInput.value;
    }
    try {
      // 同 doToggle：这一次可能连总开关一起打开，保存途中离开的，存完也要刷新共用的程序信息
      await rawApi.put("/api/config", body);
      if (!alive) { await refreshInfo(); return true; }
      st.set = true;
      clearSavedPw(v);
      st.weakPassword = false;
      curInput.value = "";
      clearBad();
      clearCurBad();
      if (st.want) {
        st.on = true;
        st.want = false;
      }
      paintLeft();
      paintRight(true);
      await refreshInfo();
      if (hasAuthMeta()) await loadAuthPanels().catch(() => {});
      return true;
    } catch (e) {
      if (!alive) {
        if (!e || !e.needLogin) toastErr("保存访问密码失败", e);
        await refreshInfo();
        return false;
      }
      if (!isLeft(e)) {
        if (body.currentPassword && e && (e.status === 403 || e.status === 401)) {
          showCurBad(e.message || "当前密码错误");
        } else {
          showBad("保存失败", (e && e.message) || "保存访问密码失败");
        }
      }
      // 同 doToggle：这一次可能连总开关一起打开，回答出错时也照后端现在的值显示
      await refreshInfo();
      return false;
    }
  }

  function discardPw() {
    st.draft = "";
    st.want = false;
    pwInput.value = "";
    clearBad();
    paintLeft();
  }

  curInput.addEventListener("input", () => clearCurBad());
  pwInput.addEventListener("input", () => {
    st.draft = pwInput.value;
    clearBad();
    pwBox.classList.toggle("is-dirty", !!st.draft);
    if (st.draft) untickSave();
    paintHoldState();
  });
  pwInput.addEventListener("keydown", e => {
    if (e.key === "Enter") {
      e.preventDefault();
      ctx.run(() => savePw());
    }
  });
  pwSaveBtn.addEventListener("click", e => {
    e.preventDefault();
    ctx.run(() => savePw());
  });

  // 离开前未保存拦（仅有未保存密码输入时拦截）
  ctx.guard({
    dirty: () => (st.draft ? 1 : 0),
    save: savePw,
    discard: discardPw,
  });

  // ---- 同步 appInfo ----
  const syncInfo = info => {
    if (!info || typeof info !== "object") return;
    const cfg = info.config || {};
    st.on = !!cfg.listenLan;
    st.live = info.lanActive !== undefined ? !!info.lanActive : st.on;
    st.set = !!info.lanSet;
    st.port = Number(info.port) || 27333;
    st.https = !!info.https;
    st.listenMode = String(info.effectiveListenMode || info.listenMode || "");
    st.local = info.local !== false;
    st.headless = !!info.headless;
    st.weakPassword = !!info.weakPassword;
    st.remoteSwitchLocked = !!info.remoteSwitchLocked;
    st.tlsSelfSigned = !!info.tlsSelfSigned;
    st.authMode = String(info.authMode || "");
    st.localPort = Number(info.localPort) || 0;
    st.keyFileError = String(info.keyFileError || "");
    st.trustedProxies = Array.isArray(info.config && info.config.trustedProxies) ? info.config.trustedProxies : [];
    st.unseenAuthAlerts = Number(info.unseenAuthAlerts) || 0;
    syncFiles(info);
    // 同「局域网可用 AI 助手」：本机能拨；Linux 无界面版上用密码登录的远程管理员也能拨（Windows 上没有远程管理员，等于只看本机）
    canManageFiles = (info.canManage ?? info.local) !== false;
    paintFiles();

    const prevIP = st.ips[st.ipIdx] || readSavedIP();
    st.ips = rankIPs(info.ips);
    const hitIdx = prevIP ? st.ips.indexOf(prevIP) : -1;
    st.ipIdx = hitIdx >= 0 ? hitIdx : 0;

    paintLeft();
    paintRight(false);
    if (hasAuthMeta() && !st.authLoaded) {
      st.authLoaded = true;
      ctx.run(() => loadAuthPanels());
    }
  };

  ctx.sub(appInfo, syncInfo);
  paintFiles();
  paintLeft();
  paintRight(false);
  ctx.run(() => appInfo.load().then(syncInfo, e => {
    if (isLeft(e)) throw e;
    if (!e || !e.needLogin) toastErr("读取设置失败", e);
  }));

  return {
    unmount() {
      alive = false;
      clearTimeout(saveTickTimer);
      leftScroll.destroy();
      rightScroll.destroy();
      closeMenu({ instant: true });
    },
  };
}
