// 和窗口宿主打交道（前端结构第八节）。宿主给页面的函数（window.host…）、宿主调页面的入口（window.__md…）只在这里碰。
// 局域网的浏览器里这些都不存在：这里给出同样的接口，什么都不做，或者退回网页自己的做法。
// 宿主那边的实现在 cmd/minedeck（hiddenstart、openurl、webviewbg、tray 这几个文件）。

import { api } from "./api.js";
import { appInfo } from "./data.js";

/** 是不是顶层页面（没有装在别的页面的框里）。比较放在 try 里，出错按不是顶层算。 */
const isTop = () => {
  try { return window.self === window.top; } catch { return false; }
};

/** 窗口版：宿主注入了 hostWin… 那几个函数，并且是顶层页面（WebView2 会把宿主函数的包装注入进框里，框里不算窗口）。别处经 core/env.js 的 env.isWindow 读，不直接碰 window.host…。 */
export const isWindow = typeof window.hostWinClose === "function" && isTop();
// 首帧标题栏早于 /api/app。只在实际的顶层窗口读取原生几何。
export const macFrame = isWindow && window.__MD_HOST?.platform === "darwin" ? window.__MD_HOST : null;

/**
 * 嵌入模式：地址查询串里 embed 等于 cloud，并且不是顶层页面（远端 MineDeck 装进本机窗口的框里，中转口的一次性入口最后 location.replace 到这儿）。
 * 只管版面（藏掉自己的标题栏、按 1280×760 排、外链交给外层页面开），绝不参与任何鉴权或权限判断。页面加载时算一次。
 */
export const isEmbed = !isTop() && new URLSearchParams(location.search).get("embed") === "cloud";

// ---- 嵌入模式下本机给的连接地址（做法说明 2026-12-19 第五节）----
// 中转口的一次性入口跳进远端界面时带 ?embed=cloud&addr=<主机>。只在嵌入模式下、页面加载时读一次：
// 只收由字母、数字、点、横线组成的主机名（最长 253）或合法的 IPv4、IPv6（IPv6 去掉方括号再判），别的一律当没有；
// 读到的存进 sessionStorage，整页刷新地址栏里没了也还在，地址栏里没有时从 sessionStorage 取。
// 它和 isEmbed 一样只管显示（联机页「直连」的地址从哪来），绝不参与任何鉴权或权限判断。
const EMBED_ADDR_KEY = "md_embed_addr";

/** 是不是合法的 IPv4 地址：四段 0–255 的十进制，不带前导零。 */
export function isIPv4(s) {
  const parts = String(s ?? "").split(".");
  if (parts.length !== 4) return false;
  return parts.every(p => /^\d{1,3}$/.test(p) && (p.length === 1 || p[0] !== "0") && Number(p) <= 255);
}

/**
 * 是不是合法的 IPv6 地址（不带方括号、不带区域标识）。交给浏览器的地址解析器判（它照标准严格解析，
 * 「192.168.1.1::」这类半截写法会被拒），自己只先挡掉不该出现的字符。
 */
export function isIPv6(s) {
  const v = String(s ?? "");
  if (!v.includes(":") || !/^[0-9a-fA-F:.]+$/.test(v)) return false;
  try { new URL(`http://[${v}]/`); return true; } catch { return false; }
}

// addr 合不合格：由字母、数字、点、横线组成的主机名（最长 253，IPv4 也长这样），或者合法的 IPv6（方括号先去掉）。
// 合格的给出不带方括号的值，不合格给空串。地址栏里的和 sessionStorage 里存的都过这一道。
const cleanAddr = raw => {
  const s = String(raw ?? "");
  if (/^[A-Za-z0-9.-]{1,253}$/.test(s)) return s;
  const v = s.startsWith("[") && s.endsWith("]") ? s.slice(1, -1) : s;
  return isIPv6(v) ? v : "";
};

// 取地址栏里的 addr：合格的收下（不 trim，前后带空白的也当不合格）；没有或不合格就从 sessionStorage 取（同样再核一遍），也没有就空串
const readEmbedAddr = () => {
  let raw = "";
  try { raw = new URLSearchParams(location.search).get("addr") || ""; } catch { raw = ""; }
  const v = cleanAddr(raw);
  if (v) {
    try { sessionStorage.setItem(EMBED_ADDR_KEY, v); } catch { /* 存不下就只用这一次 */ }
    return v;
  }
  try { return cleanAddr(sessionStorage.getItem(EMBED_ADDR_KEY) || ""); } catch { return ""; }
};

/** 嵌入模式下本机给的连接地址（不带方括号；没有就空串）。只在 isEmbed 为真时读，别处恒为空串。 */
export const embedAddr = isEmbed ? readEmbedAddr() : "";

const call = (name, ...args) => {
  try { return typeof window[name] === "function" ? window[name](...args) : undefined; } catch { return undefined; }
};
/** 嵌入模式下发给外层页面（本机窗口）的消息。外层只认它自己打开的那个框发来的，不认识的类型不理（shell/cloud.js）。 */
const tellParent = msg => {
  try { window.parent.postMessage(msg, "*"); } catch { /* 外层页面没了就算了 */ }
};

/** 窗口三键和拖动。浏览器里什么都不做（标题栏也不画三键）。 */
export const winMin = () => { call("hostWinMin"); };
export const winMaxToggle = () => { call("hostWinMaxToggle"); };
export const winClose = () => { call("hostWinClose"); };
export const closeAck = () => { call("hostCloseAck"); };
export const winHide = () => { call("hostWinHide"); };
export const winQuit = () => { call("hostWinQuit"); };
/** 标题栏空白处按下：交给系统的拖动循环（松开键被它收走，网页收不到这一下的 mouseup 和 dblclick）。 */
export const winDrag = () => { call("hostWinDrag"); };
/** 窗口现在是不是最大化的。浏览器里永远是 false。 */
export const winIsMax = async () => { try { return !!(await call("hostWinIsMax")); } catch { return false; } };
/** 系统的双击间隔（毫秒），取不到按 Windows 默认的 500。 */
export const dblClickTime = async () => {
  try { const v = await call("hostDblClickTime"); return v > 0 ? v : 500; } catch { return 500; }
};

/** 每次启动的编号（宿主在文档创建时注入，刷新后不变）：启动画面靠它判断是不是冷启动。浏览器里是空串。 */
export const bootId = () => String(window.__MD_BOOT || "");
/** 宿主是不是已经显示过拼好的图标和字标（Mac 重开时等待上次的服务器停止）：启动画面接着显示，不从头再拼。 */
export const splashShown = () => !!window.__MD_HOST?.splash;

/**
 * 今天有没有节日效果（宿主建窗口时按本机日期算好注入，见 cmd/minedeck/season.go）："snow" 是两个半球都下雪，"snow-north"、"snow-south"
 * 是只有那个半球下（本机在哪个半球由 shell/season.js 判断），没有是空串。浏览器里恒为空串。
 */
export const season = () => (isWindow ? String(window.__MD_SEASON || "") : "");

/**
 * 冷启动时宿主先把窗口藏着，等页面真画出两帧（主题的底色已经上去）再叫它现身，不然现身那一下会白一两帧。
 * 万一一直不出帧，宿主过 3 秒自己现身。浏览器里和嵌入的框里什么都不做。
 */
export function ready() {
  if (!isWindow || typeof window.hostReady !== "function") return;
  requestAnimationFrame(() => requestAnimationFrame(() => call("hostReady")));
}

// 新外层确认支持整窗刷新以前，保留旧版的页内刷新确认。
let windowRefresh = false;
let syncUnsaved = null;
if (isEmbed) addEventListener("message", e => {
  if (e.source === window.parent && e.data?.type === "minedeck:refresh-ready") windowRefresh = true;
});

export function requestWindowRefresh(revealOnly) {
  if (!isEmbed || !windowRefresh) return false;
  // 与定时上报共用计数，先同步最后一次改动（包括刚改回原值），再交给外层。
  syncUnsaved?.();
  tellParent({ type: "minedeck:refresh", revealOnly });
  return true;
}

let heldTold = null; // 最近一次告诉宿主的，还没告诉过是 null
/**
 * 告诉宿主有没有离开就会中断的事（文件管理正在上传）：没有服务器在运行时关窗口、从托盘退出，宿主本来直接就退了，有的话它才先来问。
 * 嵌入模式里告诉外层页面：它收起这个框以前据此决定要不要先问用户（shell/cloud.js 的 askFrame）。
 * 只说有没有，变了才说；页面一加载先说一次没有（main.js），上一次页面留下的不算数。浏览器里什么都不做。
 */
export function reportHeld(on, stay = false) {
  if (heldTold === !!on) return;
  const initial = heldTold === null;
  heldTold = !!on;
  if (isWindow) call("hostPageHeld", heldTold);
  else if (isEmbed) {
    const msg = { type: "minedeck:held", on: heldTold };
    if (initial) msg.refresh = true;
    else if (!on) msg.failed = stay;
    tellParent(msg);
  }
}

/**
 * 嵌入模式里把「有几项没保存的修改」告诉外层页面，它收起这个框以前据此先问（shell/cloud.js 的 askFrame）。count 返回现在的项数。
 * 各页自己记着改没改、不发通知，这里隔一秒看一次；焦点离开这一页时马上看，用户接着就可能去点外层的标题栏。
 * 从没有变成有的那一下也马上看：刚打完字就按 Alt+F4 关窗口的，等不到下一秒。
 * 变了才说；页面一加载先说一次，上一次页面留下的不算数。
 */
export function watchUnsaved(count) {
  if (!isEmbed) return;
  let told = -1;
  const look = () => {
    const n = count();
    if (n === told) return;
    told = n;
    tellParent({ type: "minedeck:unsaved", count: n });
  };
  syncUnsaved = look;
  look();
  setInterval(look, 1000);
  addEventListener("blur", look);
  // 页面自己处理完这个事件才记下改了，晚一步再看。已经说过有的不用每敲一个字都看
  const soon = () => { if (told <= 0) setTimeout(look); };
  for (const type of ["input", "change", "click"]) addEventListener(type, soon, true);
}

let closeAsk = () => {};
/** Mac 窗口：宿主开始停服退出时调 window.__mdQuitting()，由页面盖上「正在停止服务器并退出」。 */
export function onMacQuitting(fn) {
  if (macFrame) window.__mdQuitting = fn;
}

/**
 * 窗口版里关窗确认入口：宿主在关窗、从托盘退出以前调 window.__mdCloseAsk({ tray, running, quit })，
 * quit 为真是从托盘菜单选了「全部停止并退出」。浏览器里不挂全局回调。
 */
export function onCloseAsk(fn) {
  closeAsk = typeof fn === "function" ? fn : () => {};
  if (isWindow) window.__mdCloseAsk = opts => closeAsk(opts || {});
}

let dropsGuarded = false;
/**
 * 窗口版和嵌入模式里防拖放另开小窗：没地方接的文件和链接一律拦下并标为不可放置，避免 WebView2 另开窗口。
 * 局部拖放区先 e.preventDefault() 的放行；非文件拖入文本输入区（input / textarea / contenteditable）放行。普通浏览器里空操作。
 */
export function guardDrops() {
  if (!(isWindow || isEmbed) || dropsGuarded) return;
  dropsGuarded = true;
  const intoText = e => {
    const types = e.dataTransfer && e.dataTransfer.types ? Array.from(e.dataTransfer.types) : [];
    if (types.includes("Files")) return false;
    const el = e.target instanceof Element ? e.target : e.target && e.target.parentElement;
    return !!(el && el.closest('input, textarea, [contenteditable]:not([contenteditable="false"])'));
  };
  const guard = e => {
    if (e.defaultPrevented || intoText(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = "none";
  };
  window.addEventListener("dragover", guard);
  window.addEventListener("drop", guard);
}

// ---- 外链交给系统默认浏览器（只在窗口版里）----
// 不拦的话 WebView2 会用自带的小窗打开，用不了自己浏览器里的密码管理器、扩展和登录状态。主窗口也不许被带到别的网站去。
// MineDeck 自己的地址（同源）和别的协议照旧。宿主那边再查一遍，只认 http / https。
// 嵌入模式（框里）没有自己的窗口可开新窗口：外链发消息交给外层页面（本机窗口）打开，本机那边怎么接这条消息是另一份的事。

let openFailed = () => {};
/** 宿主在后台打开浏览器、打不开时（很少见）回头调的回调。main.js 交进来，弹提示是共用件那一批的事。 */
export function onOpenURLFailed(fn) {
  openFailed = fn;
  if (isWindow) window.__mdOpenURLFailed = e => openFailed(e);
}

let downloadDone = () => {};
/**
 * Mac 窗口：WebKit 没有自带的下载条，一次下载存好或没存成时由宿主调 window.__mdDownloadDone({ folder, error })。
 * folder 是存到的文件夹的显示名；error 不为空表示没存成。选了取消的不报。main.js 交进来，弹提示。
 */
export function onDownloadDone(fn) {
  downloadDone = fn;
  if (macFrame) window.__mdDownloadDone = r => downloadDone(r || {});
}

// 交给宿主的是浏览器整理过的绝对地址；不是别的网站的 http / https 地址时给空串
export const externalURL = href => {
  let u;
  try { u = new URL(href, location.href); } catch { return ""; }
  return (u.protocol === "http:" || u.protocol === "https:") && u.origin !== location.origin ? u.href : "";
};
const hostOpen = url => {
  try { Promise.resolve(window.hostOpenURL(url)).catch(e => openFailed(e)); } catch (e) { openFailed(e); }
};

/** 嵌入模式下把外链交给外层页面。只发 http / https 的外站地址（照 externalURL 的检查）。 */
const parentOpen = url => tellParent({ type: "minedeck:open-url", url });

/** 用系统的浏览器打开一个外链：窗口版交给宿主，嵌入模式交给外层页面，浏览器里开一个新标签页。 */
export function openURL(url) {
  const ext = externalURL(url);
  if (!ext) return;
  if (isEmbed) parentOpen(ext);
  else if (typeof window.hostOpenURL === "function") hostOpen(ext);
  else window.open(ext, "_blank", "noopener,noreferrer");
}

/**
 * 带 href 的外链自己要接点击时用它，不要直接调 openURL。窗口版和嵌入模式的 handOffLinks 已将点击交给宿主或外层页面（默认动作也取消了），
 * 再调 openURL 同一个地址就交出去两次；浏览器里没有人先接，由这里开新标签页。
 */
export function openLink(e, url) {
  if (e.defaultPrevented) return;
  e.preventDefault();
  openURL(url);
}

/**
 * 窗口版里拦下界面上指向别的网站的链接（左键、带 Ctrl / Shift 的点、中键、键盘回车）和脚本里的 window.open，交给宿主打开；
 * 嵌入模式里同样拦下，改成发消息交给外层页面打开。main.js 启动时调一次。
 * 浏览器里（没有 hostOpenURL 且不在嵌入模式）什么都不做，链接照浏览器自己的规矩开。
 */
export function handOffLinks() {
  if (!isEmbed && typeof window.hostOpenURL !== "function") return;
  const send = isEmbed ? parentOpen : hostOpen;
  const onLink = e => {
    // click 只接左键（在链接上按回车也算左键）；auxclick 只接中键
    if (e.defaultPrevented || e.button !== (e.type === "auxclick" ? 1 : 0)) return;
    const a = e.target instanceof Element ? e.target.closest("a[href], area[href]") : null;
    const href = !a ? "" : typeof a.href === "string" ? a.href : a.getAttribute("href") || ""; // SVG 里的 <a> 的 href 不是字符串
    const url = href ? externalURL(href) : "";
    if (!url) return;
    e.preventDefault();
    // 链接自身的 openLink 会检查 defaultPrevented。保留冒泡，让浮层收到点在外面的这次点击。
    send(url);
  };
  // 捕获阶段接：页面里别处 stopPropagation 也挡不住
  document.addEventListener("click", onLink, true);
  document.addEventListener("auxclick", onLink, true);
  const nativeOpen = window.open;
  window.open = function (url) {
    const ext = url == null ? "" : externalURL(String(url));
    if (!ext) return nativeOpen.apply(window, arguments);
    send(ext);
    return null; // 没有窗口对象可给，同弹窗被浏览器拦下
  };
}

// ---- Windows 安全中心排除项（cmd/minedeck/defender_windows.go）----
// 只有窗口版有：宿主 Bind 了 hostDefenderExclusion（加入 / 撤销，弹系统的管理员确认，结果过一会儿经 window.__mdDefenderDone 回来）
// 和 hostDefenderTargets（要加的那几处）。几页共用的状态在 parts/defender.js，这里只管碰宿主。

/** 有没有排除项这一行：窗口版、宿主给了这两个函数（Mac 版和局域网的浏览器里没有）。 */
export const hasDefender = isWindow && typeof window.hostDefenderExclusion === "function" && typeof window.hostDefenderTargets === "function";

/** 要加的那几处（frpc 的两个文件夹和程序本身），取不到给空数组。 */
export async function defenderTargets() {
  try {
    const v = await window.hostDefenderTargets();
    return Array.isArray(v) ? v.map(String) : [];
  } catch { return []; }
}

/**
 * 开始加入（"add"）或撤销（"remove"）：宿主马上回 "started"，上一次还没做完时回 "busy"（接着等上一次的结果）。
 * 加入时 groups 是要加的那几组（"exe" 程序本身、"frpc" 两个 frpc 文件夹；空 = 全部，路径由宿主定），一组一个参数交过去。
 * 动作、组不对时抛错。
 */
export async function defenderStart(action, groups = []) {
  return String(await window.hostDefenderExclusion(action, ...groups));
}

/** 结果回来时调 fn({ action, kind, paths, msg, detail })。只认最后一次交进来的 fn。 */
export function onDefenderDone(fn) {
  if (hasDefender) window.__mdDefenderDone = r => fn(r && typeof r === "object" ? r : {});
}

// ---- 窗口底色 ----
// 页面把窗口底色报给后端存起来（配置项 chromeColor），下次冷启动宿主在建 WebView2 以前先用这个颜色，不白闪。
// 新界面的窗口底是 --bg（MASTER 第 2.3 节），宿主的默认值也是 --bg（MASTER 第 9 节第 8 条）。
// 只在窗口版里报：局域网里的设备各有各的外观，不能盖掉主机的。

let lastBg = null; // 后端现在存着的值；读到 /api/app 以前是 null，不报
let bgTimer = 0;

const hex = v => {
  v = String(v || "").trim().toLowerCase();
  let m = v.match(/^#([0-9a-f]{3})$/);
  if (m) return "#" + m[1].split("").map(c => c + c).join("");
  if (/^#[0-9a-f]{6}$/.test(v)) return v;
  m = v.match(/^rgba?\(\s*(\d+)[\s,]+(\d+)[\s,]+(\d+)/);
  return m ? "#" + m.slice(1, 4).map(n => Math.min(255, +n).toString(16).padStart(2, "0")).join("") : "";
};

/** 外观变了（或者刚读到配置）以后调：值没变不重复写，连着变的合成一次。 */
export function reportBg() {
  if (!isWindow) return;
  if (lastBg === null) {
    const cfg = appInfo.value && appInfo.value.config;
    if (!cfg) return;
    lastBg = cfg.chromeColor || "";
  }
  clearTimeout(bgTimer);
  bgTimer = setTimeout(() => {
    const c = hex(getComputedStyle(document.documentElement).getPropertyValue("--bg"));
    if (!c || c === lastBg) return;
    const prev = lastBg;
    lastBg = c;
    api.put("/api/config", { chromeColor: c }).catch(() => { lastBg = prev; });
  }, 400);
}
