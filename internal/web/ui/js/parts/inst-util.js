// 服务器共用纯工具（核心标签和分类、本地偏好、收藏、局域网 IP、时长与联机地址计算；供 parts/ 与 pages/inst/ 共用，不跨页面引用 pages/home/）。

import { esc, language, tr, trNodes } from "../core/dom.js";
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
