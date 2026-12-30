// 仅在语言试验打开时加载。首帧的选择规则由 index.html 提供，语言名和包名都经过白名单。
import { interpolate } from "./dom.js";

export const names = { en: "English", "zh-CN": "简体中文", ja: "日本語", ko: "한국어", de: "Deutsch", fr: "Français" };
const pages = new Set(["shell", "welcome", "home", "create", "network", "progress", "detail", "install"]);
const chinese = "zh-CN";
const state = globalThis.__mdLanguage;
export let preference = state?.preference || "auto";
export const resolveLanguage = choice => state?.resolve(choice) || { lang: chinese, locale: chinese };
export let { lang, locale } = resolveLanguage(preference);
const test = globalThis.__mdLanguageTest;
let messages = new Map();
let loading = new Map();
const retries = new Map();
const formats = new Map();

function formatter(Type, options) {
  const key = Type.name + JSON.stringify(options);
  if (!formats.has(key)) formats.set(key, new Type(locale, options));
  return formats.get(key);
}

export function formatNumber(n, digits) {
  const fixed = digits !== undefined;
  if (lang === chinese) return fixed ? n.toFixed(digits) : String(n);
  return formatter(Intl.NumberFormat, fixed ? { minimumFractionDigits: digits, maximumFractionDigits: digits } : {}).format(n);
}

export function formatBytes(bytes) {
  const n = Math.max(0, Number(bytes) || 0);
  const i = n < 1024 ? 0 : n < 1048576 ? 1 : n < 1073741824 ? 2 : 3;
  const unit = (lang === "fr" ? ["o", "Ko", "Mo", "Go"] : ["B", "KB", "MB", "GB"])[i];
  return formatNumber(n / 1024 ** i, [0, 1, 1, 2][i]) + " " + unit;
}
export const formatRate = bytes => formatBytes(bytes) + "/s";
export function formatDuration(seconds, original) {
  if (lang === chinese && original != null) return original;
  const n = Math.max(0, Math.floor(seconds));
  const parts = [Math.floor(n / 3600), Math.floor(n / 60) % 60, n % 60];
  return parts.map((value, i) => {
    if (!value && (n || i !== 2)) return "";
    if (lang === chinese) return value + ["小时", "分钟", "秒"][i];
    return formatter(Intl.NumberFormat, { style: "unit", unit: ["hour", "minute", "second"][i], unitDisplay: "short" }).format(value);
  }).filter(Boolean).join(lang === chinese ? "" : " ");
}
export function formatDate(value, original, options = { dateStyle: "short", timeStyle: "short" }) {
  if (lang === chinese && original != null) return original;
  const date = typeof value === "string" && /^\d{4}-\d\d-\d\d$/.test(value)
    ? new Date(value + "T00:00:00") : new Date(value);
  if (!Number.isFinite(date.getTime())) return original || "";
  return formatter(Intl.DateTimeFormat, options).format(date);
}
export function formatList(items, separator = "、") {
  return lang === chinese ? items.join(separator) : formatter(Intl.ListFormat, { type: "conjunction" }).format(items);
}

export const failed = new Set(); // 没加载上的词包。界面还是中文，允许再选一次同一种语言
// import 失败也会进入浏览器的模块缓存。再次进入时使用新地址，只对失败的包重试。
async function load(name, catalog, requests) {
  const attempt = retries.get(name) || 0;
  try {
    const query = attempt ? "?retry=" + attempt : "";
    const data = (await import("../locales/" + lang + "/" + name + ".js" + query)).default;
    for (const [id, entry] of Object.entries(data)) if (entry) catalog.set(id, entry);
    failed.delete(name);
  } catch {
    failed.add(name);
    retries.set(name, attempt + 1);
    requests.delete(name);
    test?.failed?.push(name);
  }
}

export function loadPacks(list = []) {
  if (lang === chinese || !Object.hasOwn(names, lang)) return;
  return Promise.all(list.map(name => {
    if (!pages.has(name)) return;
    if (!loading.has(name)) loading.set(name, load(name, messages, loading));
    return loading.get(name);
  }));
}

function template(id, args) {
  const data = messages.get(id);
  if (typeof data === "string") return data;
  if (!data || !Number.isFinite(args?.[data.by])) return "";
  return data[formatter(Intl.PluralRules).select(args[data.by])] || data.other;
}

// 伪语言把整句放进一对界标。参数是数据，不经词包：含汉字的放到界标外，用例才查得出没有接入的中文。
function outside(value) {
  if (!test?.pseudo || typeof value !== "string" || !/\p{Script=Han}/u.test(value)) return value;
  const [open, close] = test.pseudo("");
  return close + value + open;
}

export function trNodes(id, source, args) {
  if (test?.pseudo && messages.has(id)) {
    return interpolate(test.pseudo(source), args && Object.fromEntries(Object.entries(args).map(([k, v]) => [k, outside(v)])));
  }
  const text = template(id, args);
  if (!text && lang !== chinese) test?.misses?.push(id);
  return interpolate(text || source, args, text ? formatNumber : String);
}
export function tr(id, source, args) {
  return trNodes(id, source, args).join("");
}

// 消息是展示数据。任一层未知、参数不全或格式不合法，整条回原文，详情仍使用原字段。
function message(msg, depth) {
  if (!msg || depth > 8 || typeof msg.id !== "string" || !messages.has(msg.id)) return null;
  const args = Object.create(null);
  if (msg.args !== undefined) {
    if (!msg.args || typeof msg.args !== "object" || Array.isArray(msg.args)) return null;
    const entries = Object.entries(msg.args);
    if (entries.length > 32) return null;
    for (const [key, v] of entries) {
      if (typeof v === "string" || Number.isFinite(v)) args[key] = outside(v);
      else if (Number.isFinite(v?.bytes) && v.bytes >= 0) args[key] = formatBytes(v.bytes);
      else args[key] = message(v, depth + 1);
      if (args[key] == null) return null;
    }
  }
  const text = template(msg.id, args);
  if (!text) return null;
  for (const [, key] of text.matchAll(/\{([\w.]+)\}/g)) if (!Object.hasOwn(args, key)) return null;
  return interpolate(text, args, formatNumber).join("") || null;
}
export function msgText(msg, original) {
  const translated = message(msg, 0);
  if (msg && translated == null && lang !== chinese) test?.misses?.push(msg.id); // 多半是这一页没有声明它所在的词包
  // 原文已经拼好，分不出哪一段是参数，所以伪语言用译文。
  if (test?.pseudo && translated) return test.pseudo(translated);
  return translated ?? original;
}

// 后端另给的提示没有消息时只有中文。报错本身是固定句子的，改用它的译文；带参数的可能含路径、
// 网址或系统的英文原文，不适合只放一句话的位置。不适用或取不到时返回空串，调用方照旧显示提示。
export function fixedText(msg) {
  return msg && !Object.keys(msg.args || {}).length ? msgText(msg, "") : "";
}

// 引导还没有保存的选项只留在当前页面。切换时不写入服务器设置，也不复用其他语言的格式化器。
export async function activate(choice, packs) {
  preference = choice;
  ({ lang, locale } = resolveLanguage(choice));
  formats.clear();
  messages = new Map();
  loading = new Map();
  failed.clear();
  await loadPacks(["shell", ...packs]);
}
