// 首页工具函数：局域网 IP 排序、时间与游玩时长格式化、本地偏好读写与联机地址计算；整页缩放比转出 core/dom.js 的那一份。

import { hostPort, publicHostInfo } from "../../core/public-host.js";

const PINS_KEY = "amh_pins";
const MODE_KEY = "amh_home_mode";
const LAN_IP_KEY = "amh_lan_ip";
const VALID_MODES = new Set(["recent", "hours", "pin"]);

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
};

export function coreLabel(core) {
  return CORE_LABELS[core] || core || "未知";
}

// 整页缩放比和设计像素下的视口宽高用 core/dom.js 那一份（全程序只此一份）
export { viewH, viewW, zoomK } from "../../core/dom.js";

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

export function getMode() {
  const m = readStorage(MODE_KEY, "recent");
  return VALID_MODES.has(m) ? m : "recent";
}

export function setMode(mode) {
  if (VALID_MODES.has(mode)) writeStorage(MODE_KEY, mode);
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

/** 选出首选局域网 IP：尊重 amh_lan_ip 偏好，否则优先家用私网（192.168 > 10 > 172.16-31）。 */
export function pickLanIP(ips) {
  if (!Array.isArray(ips) || !ips.length) return "";
  const list = ips.map(x => String(x || "").trim()).filter(Boolean);
  if (!list.length) return "";
  const pref = readStorage(LAN_IP_KEY, "").trim();
  if (pref && list.includes(pref)) return pref;
  return list.slice().sort((a, b) => ipRank(a) - ipRank(b))[0];
}

/** 运行时长格式化（如 7980 秒 -> "2:13"；不足 1 分钟显示 "< 1 分钟"）。 */
export function formatUptime(sec) {
  const n = Math.max(0, Math.floor(Number(sec) || 0));
  if (n === 0) return { main: "0:00", unit: "" };
  if (n < 60) return { main: "< 1", unit: " 分钟" };
  const mins = Math.floor(n / 60);
  const h = Math.floor(mins / 60);
  const m = String(mins % 60).padStart(2, "0");
  return { main: `${h}:${m}`, unit: "" };
}

/** 累计游玩时长换算：0 显示 "0 小时"，< 3600 显示 "< 1 小时"，其余按整小时计。 */
export function formatTotalHours(sec) {
  const n = Math.max(0, Number(sec) || 0);
  if (n <= 0) return { main: "0", unit: " 小时" };
  if (n < 3600) return { main: "< 1", unit: " 小时" };
  return { main: String(Math.floor(n / 3600)), unit: " 小时" };
}

/** 上次启动相对时间：无值或解析失败时返回「从未」。 */
export function formatRelativeTime(iso) {
  if (!iso) return "从未";
  const ts = Date.parse(iso);
  if (!Number.isFinite(ts) || ts <= 0) return "从未";
  const diffSec = Math.floor((Date.now() - ts) / 1000);
  if (diffSec < 60) return "刚刚";
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)} 分钟前`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`;
  const days = Math.floor(diffSec / 86400);
  if (days === 1) return "昨天";
  if (days < 7) return `${days} 天前`;
  if (days < 14) return "上周";
  if (days < 30) return `${Math.floor(days / 7)} 周前`;
  if (days < 60) return "上个月";
  if (days < 365) return `${Math.floor(days / 30)} 个月前`;
  return `${Math.floor(days / 365)} 年前`;
}

/** 计算单台服务器的复制联机地址方案：优先绑定游戏隧道公网地址；没有隧道时，Linux 无界面版取到公网地址就用公网地址（做法说明 12-19 第二节），否则局域网 IP + connectPort。 */
export function getAddrInfo(inst, tunnels, lanIP) {
  const gameTunnels = (Array.isArray(tunnels) ? tunnels : []).filter(
    t => t && t.boundInstance === inst.name && (!t.purpose || t.purpose === "game") && t.publicAddr,
  );
  const hit = gameTunnels.find(t => t.online) || gameTunnels.find(t => t.running) || gameTunnels[0];
  if (hit) {
    return {
      kind: "public",
      addr: hit.publicAddr,
      label: "复制公网联机地址",
      tip: `复制公网联机地址 ${hit.publicAddr}`,
      reason: "",
    };
  }
  const port = Number(inst.connectPort ?? inst.port) || 0;
  if (port <= 0) {
    return {
      kind: "none",
      addr: "",
      label: "暂无可用联机地址",
      tip: "",
      reason: inst.kind === "proxy" ? "代理端端口启动后才知道" : "暂无可用联机地址",
    };
  }
  const pub = publicHostInfo();
  if (pub.direct && pub.host) {
    const addr = hostPort(pub.host, port);
    return {
      kind: "public",
      addr,
      label: "复制公网联机地址",
      tip: `复制公网联机地址 ${addr}`,
      reason: "",
    };
  }
  if (!lanIP) {
    return {
      kind: "none",
      addr: "",
      label: "暂无可用联机地址",
      tip: "",
      reason: "未检测到局域网地址",
    };
  }
  const addr = `${lanIP}:${port}`;
  return {
    kind: "lan",
    addr,
    label: "复制局域网联机地址",
    tip: `复制局域网联机地址 ${addr}`,
    reason: "",
  };
}
