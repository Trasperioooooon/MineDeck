// 服务器共用纯工具（核心标签和分类、本地偏好、收藏、局域网 IP、时长与联机地址计算；供 parts/ 与 pages/inst/ 共用，不跨页面引用 pages/home/）。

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

/* 核心按能装什么分，各页都取这几份，不各写一份：HYBRID_CORES 模组和插件都能装，也算在 MOD_CORES 里（界面上按模组叫）；
   PLUGIN_CORES 只能装插件，含代理端。原版和「其他」两边都不在。 */
export const HYBRID_CORES = new Set(["mohist", "banner"]);
export const MOD_CORES = new Set(["neoforge", "fabric", "forge", ...HYBRID_CORES]);
const PROXY_CORES = new Set(["velocity", "waterfall"]);
export const PLUGIN_CORES = new Set(["paper", "purpur", "leaves", "folia", ...PROXY_CORES]);

export const isProxyCore = core => PROXY_CORES.has(String(core || "").toLowerCase());
/** 这种核心装的东西叫「插件」还是「模组」。 */
export const nounOfCore = core => (PLUGIN_CORES.has(String(core || "").toLowerCase()) ? "插件" : "模组");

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

export function formatUptime(sec) {
  const n = Math.max(0, Math.floor(Number(sec) || 0));
  if (n === 0) return { main: "0:00", unit: "" };
  if (n < 60) return { main: "< 1", unit: " 分钟" };
  const mins = Math.floor(n / 60);
  const h = Math.floor(mins / 60);
  const m = String(mins % 60).padStart(2, "0");
  return { main: `${h}:${m}`, unit: "" };
}

export function formatTotalHours(sec) {
  const n = Math.max(0, Number(sec) || 0);
  if (n <= 0) return { main: "0", unit: " 小时" };
  if (n < 3600) return { main: "< 1", unit: " 小时" };
  return { main: String(Math.floor(n / 3600)), unit: " 小时" };
}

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

/** 这条隧道能给人用的公网地址，没有时是空串。没连上、又带着报错的不给，开着（还在重试）、停着（frpc 意外退出、没启动起来）都算：
    记着的是上次的地址，这时连不进来。刚建好、正在连的照旧给，地址是平台已经分好的；正常停下的也照旧给，
    后端在连着的时候被停下时会清掉报错（internal/tunnel 的 start）。 */
export function tunnelAddr(t) {
  return !t.online && t.lastError ? "" : t.publicAddr || "";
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
      label: "复制公网联机地址",
      tip: `复制公网联机地址 ${addr}`,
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
  // Linux 无界面版取到公网地址（core/public-host.js）时用公网地址：云服务器网卡上的私网地址玩家连不上（做法说明 12-19 第二节）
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

/** 「另存为」和「选择文件夹」在后端共用一套系统对话框，报错说的都是「选择文件夹的窗口」：从「另存为」来的换成对的名字，别的原样返回。 */
export function saveAsErr(e) {
  const picker = "选择文件夹的窗口";
  return e && typeof e.raw === "string" && e.raw.includes(picker) ? { ...e, raw: e.raw.replace(picker, "「另存为」窗口") } : e;
}
