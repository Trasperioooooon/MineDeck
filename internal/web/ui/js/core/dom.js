// 建节点、事件代理、转义（前端结构第二节）。和页面无关，谁都能用。

const PROPS = new Set(["value", "checked", "selected"]); // 设成元素的属性：写成 HTML 特性的话，用户改过以后就不起作用了

/**
 * 建一个元素。props（可以是 null）：class、text（textContent）、html（innerHTML，只给自己拼的、不含用户内容的片段，比如图标）、
 * on…（事件，如 onclick、onClick，事件名按小写），value / checked / selected（设成元素的属性；<select> 的 value 在子节点挂上以后再设），
 * 其余照写成特性（true 写成空特性，null、undefined、false 不写）。kids：子节点或字，可以嵌套数组。
 * 样子用类名，不写内联的颜色、圆角、阴影（前端结构第六节）。
 */
export function h(tag, props, ...kids) {
  const el = document.createElement(tag);
  const later = [];
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || (v === false && !PROPS.has(k))) continue;
    if (k === "class") el.className = v;
    else if (k === "text") el.textContent = v;
    else if (k === "html") el.innerHTML = v;
    else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2).toLowerCase(), v);
    else if (PROPS.has(k)) later.push([k, v]);
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  el.append(...kids.flat(Infinity).filter(x => x != null && x !== false));
  for (const [k, v] of later) el[k] = v;
  return el;
}

/** 事件代理：root 里命中 selector 的元素上发生 type 时调 fn(事件, 命中的元素)。返回解绑的函数。 */
export function delegate(root, type, selector, fn, opts) {
  const f = e => {
    const t = e.target instanceof Element ? e.target.closest(selector) : null;
    if (t && (root === document || root.contains(t))) fn(e, t);
  };
  root.addEventListener(type, f, opts);
  return () => root.removeEventListener(type, f, opts);
}

const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
/** 拼进 HTML 的字一律先过它（用户的服务器名、后端的原文都算）。 */
export const esc = s => String(s ?? "").replace(/[&<>"']/g, c => ESC[c]);

// ---- 整页缩放下的坐标换算（局域网的浏览器放不下 1280×800 时 html 上有 zoom，见 shell/scale.js）----
// 浮层、悬停提示、拖动这类按视口坐标摆的东西，量出来的 getBoundingClientRect() 要除以 zoomK() 换回设计像素。

/** 整页缩放比：body 量出来的宽 ÷ 它的布局宽（没缩放时是 1）。 */
export const zoomK = () => (document.body && document.body.offsetWidth > 0
  ? document.body.getBoundingClientRect().width / document.body.offsetWidth
  : 1) || 1;
/** 设计像素下的视口宽。 */
export const viewW = () => document.documentElement.offsetWidth || innerWidth;
/** 设计像素下的视口高。 */
export const viewH = () => document.documentElement.offsetHeight || innerHeight;

// 中文渲染直接使用随调用传入的原文。只在打开试验时由 main.js 接入 i18n.js，
// 关闭时静态依赖图不增加请求。文本和节点使用同一次替换，参数不再解析。
export let language = null;
export let languagePicker = null;
export function useLanguage(module, picker) {
  language = module;
  languagePicker = picker;
}

export function interpolate(text, args, format = String) {
  if (!args) return [text];
  return text.split(/\{([\w.]+)\}/g).map((part, i) => {
    if (i % 2 === 0) return part;
    const value = Object.hasOwn(args, part) ? args[part] : "";
    return typeof value === "number" ? format(value) : value ?? "";
  });
}

export function trNodes(id, source, args) {
  if (language) return language.trNodes(id, source, args);
  if (globalThis.__mdLanguageTest && globalThis.__mdLanguage) throw new Error("语言尚未就绪 " + id);
  return interpolate(source, args);
}
export function tr(id, source, args) {
  return trNodes(id, source, args).join("");
}
export function msgText(msg, original) {
  return language ? language.msgText(msg, original) : original;
}
export function loadPacks(names) {
  return language?.loadPacks(names);
}
