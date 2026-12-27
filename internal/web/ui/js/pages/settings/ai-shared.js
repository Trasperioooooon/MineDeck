// 设置 → AI 三个子页共用的小函数与文案（前端结构第二节：一页里东西多就拆文件，页内共用的放这里）。

import { appInfo } from "../../core/data.js";
import { h } from "../../core/dom.js";
import { env, localOnly, words } from "../../core/env.js";
import { icon } from "../../lib/icons.js";

export const LOCAL_ONLY = () => localOnly("AI 设置仅支持在本机修改（含 Key 和接口地址）");
export const MCP_LOCAL_ONLY = () => localOnly("MCP 接口设置仅支持在本机修改");

// 三项功能（每日额度、今日用量按这三个 id 计，同后端 quota 的键）
export const FEATS = [
  { id: "assistant", name: "AI 助手", tip: "底部导航中的「AI 助手」：查询日志与配置后解答 MineDeck 相关问题；涉及修改操作时会先生成确认卡片，经确认后执行。本机与局域网登录设备共用此额度。" },
  { id: "gamechat", name: "游戏内 AI", tip: "各服务器的「扩展 → 游戏内 AI」：玩家在游戏聊天中触发后，由 AI 在聊天栏回复。代理端不支持。" },
  { id: "companion", name: "AI 伙伴", tip: "NeoForge、Forge 服务器的「扩展 → AI 伙伴」：游戏内可交互的陪玩角色，可与玩家对话并协助操作。" },
];

export const PRIVACY_TIP = "API Key 加密存储于本机。对话内容由本机直接发送至所选服务商。";
export const QUOTA_HEAD_TIP = "三项功能共用「服务商」子页配置的服务商与 API Key，每日额度分别计算。按功能设置每日 token 上限（仅计入输入与输出，缓存不计入），超额后该功能暂停至次日 0 点。留空或填 0 表示不限。";
export const PRICE_HEAD_TIP = "仅供参考：按公开价格或自填单价估算，不做汇率换算（人民币与美元分别合计）；未匹配到价格时仅显示 token 用量。";
export const ASST_HEAD_TIP = "AI 助手会先查询日志与配置再作答；涉及修改操作时会先弹出确认卡片，经确认后执行。";
// Linux 无界面版（作者 12-16 定）：接入的是同一台服务器上的 AI 工具；脱敏换的是用户名和主机名
export const MCP_HEAD_TIP = () => (env.isLinux
  ? "允许同一台服务器上的 AI 工具通过 MCP 接入 MineDeck：可直接查询服务器、日志与配置；涉及修改操作时将在 MineDeck 中弹出确认卡片，确认后执行。默认关闭，仅接受这台服务器上的连接。\n"
    + "发送至外部 AI 的内容会先脱敏：路径中的用户名与程序文件夹、局域网 IP、主机名及 API Key 均会被替换，玩家名保留。删除服务器与修改设置不会开放给外部 AI。访问令牌仅供这台服务器上的程序使用，请勿泄露。"
  : "允许本机其他 AI 工具（Claude Desktop、Cherry Studio、Cursor、VS Code）通过 MCP 接入 MineDeck：可直接查询服务器、日志与配置；涉及修改操作时将在 MineDeck 中弹出确认卡片，确认后执行。默认关闭，仅接受本机连接。\n"
    + `发送至外部 AI 的内容会先脱敏：${words().pathUser}与程序文件夹、局域网 IP、计算机名及 API Key 均会被替换，玩家名保留。删除服务器与修改设置不会开放给外部 AI。访问令牌仅供本机程序使用，请勿泄露。`);

// 读取本机其他文件（后端值为 ask / always / never）
export const READ_OPTS = [
  { value: "ask", label: "每次询问", tip: "每次读取前在对话中询问，可选择允许本次、总是允许或拒绝" },
  { value: "always", label: "总是允许", tip: "AI 读取本机文件时不再询问；存放密钥与密码的文件（MineDeck 的密钥文件、.ssh、浏览器配置、密码库等）始终不读取" },
  { value: "never", label: "不允许", tip: "AI 不读取 MineDeck 文件夹以外的文件，需要时会在回答中说明" },
];
export const readTip = () => `AI 回答时需要读取 MineDeck 文件夹以外的文件（如客户端日志）时如何处理。MineDeck 文件夹里的服务器日志与配置不受此项限制；读取的内容发送前同样会${words().maskUser}、局域网 IP、API Key 与令牌。\n`
  + "仅对在本机使用的 AI 助手生效：从手机等局域网设备使用时，以及外部 AI（MCP），均不能读取本机其他文件。";
export const READ_ALWAYS_BODY = "以后 AI 读取本机文件不再询问（存放密钥与密码的文件除外）。可在此处改回「每次询问」。";

const Q_BAD = ["需大于等于 0", "请填写不小于 0 的数值（单位：万 token）"];

export function makeIcon(name, cls = "") {
  return h("span", { html: icon(name, cls) }).firstElementChild;
}

export function fmtTokens(n) {
  const v = Number(n) || 0;
  return v >= 10000 ? `${Math.round(v / 1000) / 10} 万` : v.toLocaleString("en-US");
}

function fmtMoney(amount, cur) {
  const a = Number(amount) || 0;
  const sym = cur === "CNY" ? "¥" : "$";
  return sym + (a > 0 && a < 0.01 ? a.toFixed(4) : a.toFixed(2));
}

// 一份 cost（{USD, CNY}）格式化成「$0.03 + ¥1.30」，没有就返回空串
export function fmtCost(cost) {
  if (!cost || typeof cost !== "object") return "";
  const parts = ["USD", "CNY"].filter(c => Number(cost[c]) > 0).map(c => fmtMoney(cost[c], c));
  return parts.length ? parts.join(" + ") : "";
}

// 今日三项功能的 cost 之和（几种货币分开合计）
export function sumCost(today) {
  const sum = {};
  for (const f of FEATS) {
    const c = (today && today[f.id] && today[f.id].cost) || null;
    if (!c || typeof c !== "object") continue;
    for (const cur of ["USD", "CNY"]) {
      const v = Number(c[cur]) || 0;
      if (v > 0) sum[cur] = (sum[cur] || 0) + v;
    }
  }
  return sum;
}

function fmtUnitPrice(x, cur) {
  const sym = cur === "CNY" ? "¥" : "$";
  return sym + String(Math.round((Number(x) || 0) * 10000) / 10000);
}

export function priceLineText(p) {
  const base = `输入 ${fmtUnitPrice(p.input, p.currency)} · 输出 ${fmtUnitPrice(p.output, p.currency)}`;
  return p.cacheRead != null ? `${base} · 缓存命中 ${fmtUnitPrice(p.cacheRead, p.currency)}` : base;
}

export function quotaErr(raw) {
  const s = String(raw || "").trim();
  if (!s) return null;
  const n = Number(s);
  return !(n >= 0) || n > 1e8 ? Q_BAD : null;
}

// 相对时间（MCP 客户端、最近操作）
export function fmtAgo(t) {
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

// 这一页能不能改：后端视图的 canManage 为准，拿不到时按程序信息（局域网设备只读）
export function canManageOf(v) {
  if (v && typeof v.canManage === "boolean") return v.canManage;
  const info = appInfo.value;
  return info ? (info.canManage ?? info.local) !== false : true;
}

// 页面可能先于程序信息装好。只在平台信息变化时更新已有控件，避免其他设置刷新打断编辑。
export function onPlatformChange(ctx, sync) {
  let last = appInfo.value;
  ctx.sub(appInfo, info => {
    const changed = info?.platform !== last?.platform || info?.headless !== last?.headless;
    last = info;
    if (changed) sync();
  });
}

export function isHeadless() {
  return Boolean(appInfo.value?.headless || appInfo.value?.platform === "linux");
}
