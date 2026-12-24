// 资讯页里不碰界面的部分：分类、搜索、给人看的字，和「这台装不装得上」怎么说。条目和核对结果的形状见 docs/设计与参考/API.md「资讯」。

import { coreLabel } from "../../parts/inst-util.js";

/** 左栏顶上的分段。模组版、插件版都有的（modplugin）两边都列；专题只在「全部」里。 */
export const TABS = [["all", "全部"], ["mod", "模组"], ["plugin", "插件"], ["guide", "教程"]];

const KINDS = { topic: "专题", mod: "模组", plugin: "插件", modplugin: "模组 / 插件", guide: "教程" };
export const kindLabel = it => KINDS[it.kind] || "";

const inTab = (it, tab) => tab === "all" || it.kind === tab || (it.kind === "modplugin" && (tab === "mod" || tab === "plugin"));

/** 分段和搜索合起来筛一遍，搜名称和一句话说明。先后照原来的。 */
export function filterItems(items, tab, query) {
  const q = query.trim().toLowerCase();
  return items.filter(it => inTab(it, tab) && (!q || it.title.toLowerCase().includes(q) || it.summary.toLowerCase().includes(q)));
}

const LOADERS = {
  fabric: "Fabric", neoforge: "NeoForge", forge: "Forge", quilt: "Quilt", paper: "Paper", purpur: "Purpur", folia: "Folia",
  spigot: "Spigot", bukkit: "Bukkit", velocity: "Velocity", waterfall: "Waterfall", bungeecord: "BungeeCord", sponge: "Sponge",
};
const RANK = Object.keys(LOADERS);

/** 支持的加载器写成一行，超过四个的只写前四个。 */
export function loadersText(list) {
  const names = [...list].filter(l => LOADERS[l]).sort((a, b) => RANK.indexOf(a) - RANK.indexOf(b)).map(l => LOADERS[l]);
  return names.length > 4 ? names.slice(0, 4).join(" · ") + " 等" : names.join(" · ");
}

/** 封面上名字下面那一行。fact 是 /api/news/projects 里这个项目的，还没取到时没有。 */
export function metaText(it, fact) {
  if (it.kind === "topic") return `专题 · 适用于 ${it.fit}`;
  if (it.kind === "guide") return `教程 · ${it.lang === "zh" ? "中文" : "英文"}`;
  const loaders = loadersText(fact ? fact.loaders : it.loaders);
  return kindLabel(it) + (loaders ? " · " + loaders : "");
}

/** 最近更新：今年的写「月-日」，更早的写「年-月」。 */
export const updatedText = (day, now = new Date()) => (day.startsWith(now.getFullYear() + "-") ? day.slice(5) : day.slice(0, 7));

/** 这一条装不上（或者不用再加）这台服务器的原因。fit 是 /api/news/fit 给的，srv 是那台服务器。 */
export function fitReason(fit, srv) {
  const core = coreLabel(srv.core);
  switch (fit) {
    case "cart": return "已在这台服务器的待装清单中";
    case "vanilla": return "原版服务器无法安装模组或插件";
    case "other": return "核心为「其他」时不支持从 Modrinth 安装";
    case "proxy": return "代理端只能安装代理端插件";
    case "plugin-only": return `这台使用 ${core} 核心，只能安装插件`;
    case "mod-only": return `这台使用 ${core} 核心，只能安装模组`;
    case "loader": return `没有适用于 ${core} 的版本`;
    case "version":
    case "loader-version": return `没有适用于 ${core} ${srv.mc} 的版本`;
    case "client": return "仅客户端，服务端无需安装";
    case "type": return "不是模组或插件";
    default: return "Modrinth 上没有这个项目"; // missing
  }
}

// 专题里的东西统称什么
function noun(members) {
  if (members.every(m => m.kind !== "plugin")) return "模组";
  return members.every(m => m.kind !== "mod") ? "插件" : "项目";
}

/**
 * 服务器菜单里的一项：{ ok, reason, add, skip }。
 * srv 是 /api/news/fit 的 servers 里的一台；members 是要加的几条（单条就是它自己）；topic 是不是专题。
 * ok 为假时不能选，reason 是原因；add 是要加进去的几条，skip 是没加进去的「名字：原因」。
 */
export function pickFor(srv, members, topic) {
  const fits = new Map(srv.items.map(x => [x.id, x.fit]));
  const at = f => members.filter(m => (fits.get(m.id) || "missing") === f);
  const add = at("ok"), inCart = at("cart");
  const rest = members.filter(m => !add.includes(m) && !inCart.includes(m));
  if (add.length) return { ok: true, reason: "", add, skip: rest.map(m => `${m.title}：${fitReason(fits.get(m.id), srv)}，未加入`) };
  if (!topic) return { ok: false, reason: fitReason(fits.get(members[0].id), srv), add, skip: [] };
  if (inCart.length) return { ok: false, reason: "能装的都已在这台的待装清单中", add, skip: [] };
  return { ok: false, reason: `专题里的${noun(members)}都装不上这台：${fitReason(fits.get(members[0].id), srv)}`, add, skip: [] };
}
