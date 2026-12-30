// 服务器共用纯工具（核心标签和分类、本地偏好、收藏、局域网 IP、时长与联机地址计算；供 parts/ 与 pages/inst/ 共用，不跨页面引用 pages/home/）。

import { esc, language, tr, trNodes, zoomK } from "../core/dom.js";
import { hostPort, publicHostInfo } from "../core/public-host.js";

const PINS_KEY = "amh_pins";
const LAN_IP_KEY = "amh_lan_ip";

export const CORE_LABELS = {
  vanilla: "原版",
  paper: "Paper",
  purpur: "Purpur",
  leaves: "Leaves",
  folia: "Folia",
  fabric: "Fabric",
  forge: "Forge",
  neoforge: "NeoForge",
  mohist: "Mohist",
  banner: "Taiyitist",
  velocity: "Velocity",
  waterfall: "Waterfall",
  other: "其他（按原样启动）",
};

export function coreLabel(core) {
  return CORE_LABELS[core] || core || "未知";
}

// 其他页面没有加载首页词包，仍由 coreLabel 返回原文。
export function serverCoreLabel(core) {
  if (!core) return tr("server.unknown", "未知");
  if (core === "vanilla") return tr("server.vanilla", "原版");
  if (core === "other") return tr("server.other", "其他（按原样启动）");
  return coreLabel(core);
}

/* 核心按能装什么分，各页都取这几份，不各写一份：HYBRID_CORES 模组和插件都能装，也算在 MOD_CORES 里（界面上按模组叫）；
   PLUGIN_CORES 只能装插件，含代理端。原版和「其他」两边都不在。 */
export const HYBRID_CORES = new Set(["mohist", "banner"]);
export const MOD_CORES = new Set(["neoforge", "fabric", "forge", ...HYBRID_CORES]);
const PROXY_CORES = new Set(["velocity", "waterfall"]);
export const PLUGIN_CORES = new Set(["paper", "purpur", "leaves", "folia", ...PROXY_CORES]);

export const isProxyCore = core => PROXY_CORES.has(String(core || "").toLowerCase());
// 混合核心沿用模组分类。显示名称不参与待装清单的兼容性判断。
export const addonKindOfCore = core => (PLUGIN_CORES.has(String(core || "").toLowerCase()) ? "plugin" : "mod");
export const nounOfCore = core => (addonKindOfCore(core) === "plugin" ? "插件" : "模组");

export function readStorage(key, fallback = "") {
  try {
    const v = localStorage.getItem(key);
    return v == null ? fallback : v;
  } catch {
    return fallback;
  }
}

export function writeStorage(key, val) {
  try {
    localStorage.setItem(key, String(val));
  } catch { /* 存储不可用时静默忽略 */ }
}

export function getPins() {
  const raw = readStorage(PINS_KEY, "");
  if (!raw) return new Set();
  try {
    const arr = JSON.parse(raw);
    return new Set(Array.isArray(arr) ? arr.filter(x => typeof x === "string") : []);
  } catch {
    return new Set();
  }
}

export function savePins(set) {
  writeStorage(PINS_KEY, JSON.stringify([...set]));
}

export function togglePin(name) {
  const set = getPins();
  if (set.has(name)) set.delete(name);
  else set.add(name);
  savePins(set);
  return set;
}

export function removePin(name) {
  const set = getPins();
  if (set.delete(name)) savePins(set);
  return set;
}

function ipRank(ip) {
  const s = String(ip || "").trim();
  if (/^192\.168\./.test(s)) return 0;
  if (/^10\./.test(s)) return 1;
  if (/^172\.(1[6-9]|2\d|3[0-1])\./.test(s)) return 2;
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(s)) return 3;
  return 4;
}

export function pickLanIP(ips) {
  if (!Array.isArray(ips) || !ips.length) return "";
  const list = ips.map(x => String(x || "").trim()).filter(Boolean);
  if (!list.length) return "";
  const pref = readStorage(LAN_IP_KEY, "").trim();
  if (pref && list.includes(pref)) return pref;
  return list.slice().sort((a, b) => ipRank(a) - ipRank(b))[0];
}

// 首页和详情页共用统计格。数字参与复数选择，单位和人数上限用原有的小字样式。
export function playersHTML(inst) {
  const online = Math.floor(Number(inst.onlineCount) || 0);
  const max = Math.floor(Number(inst.maxPlayers) || 0);
  if (max <= 0) return esc(language?.formatNumber(online) ?? online);
  const [prefix, count, sep, limit, suffix] = trNodes("card.playersRatio", "{online}/{max}", { online, max });
  return `${esc(prefix)}${esc(count)}<small>${esc(sep)}${esc(limit)}${esc(suffix)}</small>`;
}

function timeParts([prefix, number, unit], less = false) {
  return { main: prefix + (less ? tr("server.shortTime", "< 1") : number), unit };
}

export function formatUptime(sec) {
  const n = Math.max(0, Math.floor(Number(sec) || 0));
  if (n === 0) return { main: tr("server.zeroTime", "0:00"), unit: "" };
  if (n < 60) return timeParts(trNodes("server.minutes", "{minutes} 分钟", { minutes: 1 }), true);
  const mins = Math.floor(n / 60);
  const h = String(Math.floor(mins / 60));
  const m = String(mins % 60).padStart(2, "0");
  return { main: tr("server.hoursMinutes", "{h}:{m}", { h, m }), unit: "" };
}

export function formatTotalHours(sec) {
  const n = Math.max(0, Number(sec) || 0);
  if (n <= 0) return timeParts(trNodes("server.totalZero", "{hours} 小时", { hours: 0 }));
  if (n < 3600) return timeParts(trNodes("server.totalUnderHour", "{hours} 小时", { hours: 1 }), true);
  return timeParts(trNodes("server.totalHours", "{hours} 小时", { hours: Math.floor(n / 3600) }));
}

export function formatRelativeTime(iso) {
  if (!iso) return tr("server.never", "从未");
  const ts = Date.parse(iso);
  if (!Number.isFinite(ts) || ts <= 0) return tr("server.invalidTime", "从未");
  const diffSec = Math.floor((Date.now() - ts) / 1000);
  if (diffSec < 60) return tr("server.now", "刚刚");
  if (diffSec < 3600) return tr("server.minutesAgo", "{minutes} 分钟前", { minutes: Math.floor(diffSec / 60) });
  if (diffSec < 86400) return tr("server.hoursAgo", "{hours} 小时前", { hours: Math.floor(diffSec / 3600) });
  const days = Math.floor(diffSec / 86400);
  if (days === 1) return tr("server.yesterday", "昨天");
  if (days < 7) return tr("server.daysAgo", "{days} 天前", { days });
  if (days < 14) return tr("server.lastWeek", "上周");
  if (days < 30) return tr("server.weeksAgo", "{weeks} 周前", { weeks: Math.floor(days / 7) });
  if (days < 60) return tr("server.lastMonth", "上个月");
  if (days < 365) return tr("server.monthsAgo", "{months} 个月前", { months: Math.floor(days / 30) });
  return tr("server.yearsAgo", "{years} 年前", { years: Math.floor(days / 365) });
}

/** 连接失败或意外退出时隐藏旧地址，正常停止时保留。平台预分配的地址可以先显示，
    自建隧道每次连接都要等 frps 确认端口映射。 */
export function tunnelAddr(t) {
  if (!t.online && (t.lastError || (t.provider === "custom" && t.running))) return "";
  return t.publicAddr || "";
}

export function getAddrInfo(inst, tunnels, lanIP) {
  const gameTunnels = (Array.isArray(tunnels) ? tunnels : []).filter(
    t => t && t.boundInstance === inst.name && (!t.purpose || t.purpose === "game") && tunnelAddr(t),
  );
  const hit = gameTunnels.find(t => t.online) || gameTunnels.find(t => t.running) || gameTunnels[0];
  if (hit) {
    const addr = tunnelAddr(hit);
    return {
      kind: "public",
      addr,
      label: tr("server.copyPublic", "复制公网联机地址"),
      tip: tr("server.publicTip", "复制公网联机地址 {address}", { address: addr }),
      reason: "",
    };
  }
  const port = Number(inst.connectPort ?? inst.port) || 0;
  if (port <= 0) {
    return {
      kind: "none",
      addr: "",
      label: tr("server.noAddress", "暂无可用联机地址"),
      tip: "",
      reason: inst.kind === "proxy" ? tr("server.proxyPort", "代理端端口启动后才知道") : tr("server.unavailable", "暂无可用联机地址"),
    };
  }
  // Linux 无界面版取到公网地址（core/public-host.js）时用公网地址：云服务器网卡上的私网地址玩家连不上（做法说明 12-19 第二节）
  const pub = publicHostInfo();
  if (pub.direct && pub.host) {
    const addr = hostPort(pub.host, port);
    return {
      kind: "public",
      addr,
      label: tr("server.copyDirect", "复制公网联机地址"),
      tip: tr("server.directTip", "复制公网联机地址 {address}", { address: addr }),
      reason: "",
    };
  }
  if (!lanIP) {
    return {
      kind: "none",
      addr: "",
      label: tr("server.noLan", "暂无可用联机地址"),
      tip: "",
      reason: tr("server.noLanReason", "未检测到局域网地址"),
    };
  }
  const addr = `${lanIP}:${port}`;
  return {
    kind: "lan",
    addr,
    label: tr("server.copyLan", "复制局域网联机地址"),
    tip: tr("server.lanTip", "复制局域网联机地址 {address}", { address: addr }),
    reason: "",
  };
}

// 任务页和控制台的行都会因译文折行而改变高度。保留视口首行及其位置，
// 不能用总高度差推算：同一批里还可能追加新行，或改变视口下方的行。
// evicted 是这一批要淘汰的行，按先后相连，须在移除以前传进来。首行也在其中时，改用它们后面第一条显示着的行，
// 否则没有基准可以恢复，还在阅读的几行会跟着上方的行一起上移。
export function rememberLogPosition(list, evicted = []) {
  if (!list.scrollTop || !list.clientHeight) return null;
  const rect = list.getBoundingClientRect();
  let row = document.elementFromPoint(rect.left + rect.width / 2, Math.max(0, rect.top) + 1);
  if (row?.parentElement !== list) {
    // 弹窗盖住列表时，按从上到下的顺序在未过滤的行里找。
    const rows = list.querySelectorAll(":scope > :not([hidden])");
    let lo = 0, hi = rows.length;
    while (lo < hi) {
      const mid = Math.floor((lo + hi) / 2);
      if (rows[mid].getBoundingClientRect().bottom <= rect.top) lo = mid + 1;
      else hi = mid;
    }
    row = rows[lo];
  }
  if (evicted.includes(row)) {
    row = evicted[evicted.length - 1].nextElementSibling;
    while (row?.hidden) row = row.nextElementSibling;
  }
  if (!row) return null;
  const offset = () => row.getBoundingClientRect().top - list.getBoundingClientRect().top;
  const y = offset();
  return () => {
    if (row.parentElement !== list) return;
    const delta = offset() - y;
    if (!delta) return;
    const k = zoomK();
    const target = list.scrollTop + delta / k;
    list.scrollTop = target;
    // WebKit 在整页缩放时会把 scrollTop 取整。按目标值补偿一次，防止每批累积偏移。
    if (k !== 1) {
      const remainder = offset() - y;
      if (Math.abs(remainder) > 0.5) list.scrollTop = target + remainder / k;
    }
  };
}

const rawLogLines = new WeakMap();

export function setLogText(row, raw, text) {
  if (text === raw) rawLogLines.delete(row);
  else rawLogLines.set(row, raw);
  if (row.textContent !== text) row.textContent = text;
}

// 译文中的字符位置和原文没有一一对应的关系，选到译文时复制这条完整的原始记录。
// 选区两端的普通输出按实际选中文字复制，隐藏的行不在选区内。还选了列表以外的文字时不接管。
// 只走选区首尾之间的行。日志上限是几万行，逐行与选区比较的耗时按行数的平方增长，复制一次会卡住几秒。
// 只在显示译文的语言下挂这个函数。
export function copyLogSelection(event) {
  const list = event.currentTarget;
  const selection = window.getSelection();
  if (!event.clipboardData || !selection?.rangeCount || selection.isCollapsed) return;
  const range = selection.getRangeAt(0);
  if (!list.contains(range.startContainer)) return;
  // 端点所在的行。端点落在列表自身时，偏移量就是行的下标。
  const rowAt = (node, offset) => {
    if (node === list) return list.childNodes[offset] || null;
    while (node.parentNode !== list) node = node.parentNode;
    return node;
  };
  let last = null; // 留空表示一直选到列表末尾
  if (list.contains(range.endContainer)) last = rowAt(range.endContainer, range.endOffset);
  else {
    // 三击最后一行时，选区的终点落在列表后面那个元素的开头，列表以外其实没有选中文字。
    const outside = document.createRange();
    outside.selectNodeContents(list);
    outside.collapse(false);
    outside.setEnd(range.endContainer, range.endOffset);
    if (outside.toString().trim()) return;
  }
  const lines = [];
  let translated = false;
  for (let row = rowAt(range.startContainer, range.startOffset); row; row = row.nextSibling) {
    const node = row.firstChild;
    const size = row.textContent.length;
    const start = range.startContainer === node ? range.startOffset
      : range.startContainer === row && range.startOffset > 0 ? size : 0;
    // 三击选中一行时，选区的终点落在下一行的开头，下一行没有选中任何文字。
    const end = row !== last ? size
      : range.endContainer === node ? range.endOffset
      : range.endContainer === row && range.endOffset > 0 ? size : 0;
    const empty = end <= start && (size > 0 || row === last);
    if (!empty && !row.hidden && row.getAttribute("aria-hidden") !== "true") {
      if (rawLogLines.has(row)) {
        translated = true;
        lines.push(rawLogLines.get(row));
      } else lines.push(row.textContent.slice(start, end));
    }
    if (row === last) break;
  }
  if (!translated) return;
  event.clipboardData.setData("text/plain", lines.join("\n"));
  event.preventDefault();
}
