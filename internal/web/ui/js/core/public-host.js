// 云服务器上联机页「直连」的公网地址从哪来（做法说明 2026-12-19 第二节）：按先后取第一个有的——
//   1. 设置里填的 publicHost（GET /api/app 的 config.publicHost）；
//   2. 嵌入模式下本机中转口带来的 addr（core/host.js 的 embedAddr）；
//   3. 直接用浏览器打开时地址栏的主机名（不是回环地址）。
// 什么时候换成「直连」（direct）：只在 Linux 无界面版（appInfo 的 headless）上，并且设置里填了，
// 或者第 2、3 条取到的是公网地址；取不到、或取到的是私网地址（家里的迷你主机这一类）照旧显示局域网那块。
// 这里算出来的只管显示（联机页、首页复制键、设置页占位字），绝不参与任何鉴权、允许的访问地址或证书判断。

import { appInfo } from "./data.js";
import { embedAddr, isEmbed, isIPv4, isIPv6 } from "./host.js";

// 去掉 IPv6 外面的方括号（location.hostname 和 addr 都可能带着）
const unbracket = h => {
  const s = String(h || "").trim();
  return s.startsWith("[") && s.endsWith("]") ? s.slice(1, -1) : s;
};

// 判断用的写法：域名去掉末尾的根域点（「nas.local.」「localhost.」），IPv6 交给浏览器规范成最短写法（「::01」→「::1」）
const canon = h => {
  const s = unbracket(h).toLowerCase().replace(/\.$/, "");
  if (!isIPv6(s)) return s;
  try { return new URL(`http://[${s}]/`).hostname.slice(1, -1); } catch { return s; }
};

// 主机名是不是回环（localhost、127.x、::1）：地址栏是回环时不算「连接管理页时的地址」
const isLoopbackName = h => {
  const v = canon(h);
  return v === "localhost" || v === "::1" || /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(v);
};

/**
 * 不看设置里填的 publicHost 时取到的地址（第 2、3 条）：嵌入模式下本机给的 addr，否则地址栏的主机名（回环不算）。
 * 没有就空串。设置页「公网地址」输入框的占位字用它。
 */
export function connectHost() {
  if (isEmbed) return embedAddr;
  const hn = unbracket(location.hostname);
  return hn && !isLoopbackName(hn) ? hn : "";
}

/**
 * 是不是公网地址：
 *   域名——带点、不以 .local、.lan、.home.arpa、.internal 结尾、不是 localhost，算公网；没点的单个名字不算；
 *   IPv4——不在 10/8、172.16/12、192.168/16、100.64/10（运营商级 NAT）、127/8、169.254/16、0/8 里，算公网；
 *   IPv6——不是 ::1、fc00::/7（唯一本地）、fe80::/10（链路本地），算公网。
 */
export function isPublicHost(host) {
  const s = canon(host);
  if (!s) return false;
  if (isIPv6(s)) {
    const low = s;
    if (low === "::1" || low === "::") return false;
    const first = low.startsWith("::") ? 0 : parseInt(low.split(":")[0], 16);
    if (first >= 0xfc00 && first <= 0xfdff) return false; // fc00::/7
    if (first >= 0xfe80 && first <= 0xfebf) return false; // fe80::/10
    return true;
  }
  if (isIPv4(s)) {
    const [a, b] = s.split(".").map(Number);
    if (a === 0 || a === 10 || a === 127) return false;
    if (a === 172 && b >= 16 && b <= 31) return false;
    if (a === 192 && b === 168) return false;
    if (a === 100 && b >= 64 && b <= 127) return false;
    if (a === 169 && b === 254) return false;
    return true;
  }
  if (!s.includes(".")) return false; // 没点的单个名字不算
  const low = s.toLowerCase();
  if (low === "localhost") return false;
  return !/\.(local|lan|home\.arpa|internal)$/.test(low);
}

/** 现在是不是 Linux 无界面版（GET /api/app 的 headless）。「直连」和设置页「公网地址」一格都只在这上面出。 */
export const isHeadless = () => !!(appInfo.value && appInfo.value.headless);

/**
 * 公网地址从哪来、要不要换成「直连」。每次调用现算（appInfo 变了下一次调用就跟着变）：
 *   { host, source, direct }——host 是不带方括号的主机（没有就空串）；source 是 "config" | "connect" | ""；
 *   direct 只有 Linux 无界面版上才可能为真：设置里填了（source === "config"），或者取到的是公网地址。
 *   Windows 版（不是 headless）一律 direct: false。
 */
export function publicHostInfo() {
  const info = appInfo.value;
  const cfg = (info && info.config) || {};
  const configured = unbracket(cfg.publicHost);
  let host = "", source = "";
  if (configured) {
    host = configured;
    source = "config";
  } else {
    const c = connectHost();
    if (c) {
      host = c;
      source = "connect";
    }
  }
  const direct = isHeadless() && host !== "" && (source === "config" || isPublicHost(host));
  return { host, source, direct };
}

/** 拼「主机:端口」：IPv6 加方括号；端口空着就只给主机（不带冒号）。 */
export function hostPort(host, port) {
  const h = unbracket(host);
  const p = String(port ?? "").trim();
  const hh = h.includes(":") ? `[${h}]` : h;
  return p ? `${hh}:${p}` : hh;
}
