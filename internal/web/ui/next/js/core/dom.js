// 建节点、事件代理、转义（前端结构第二节）。和页面无关，谁都能用。

/**
 * 建一个元素。props：class、text（textContent）、html（innerHTML，只给自己拼的、不含用户内容的片段，比如图标）、
 * on…（事件，如 onclick），其余照写成属性（true 写成空属性，null、undefined、false 不写）。kids：子节点或字，可以嵌套数组。
 * 样子用类名，不写内联的颜色、圆角、阴影（前端结构第六节）。
 */
export function h(tag, props = {}, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props)) {
    if (v == null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k === "text") el.textContent = v;
    else if (k === "html") el.innerHTML = v;
    else if (k.startsWith("on") && typeof v === "function") el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v === true ? "" : String(v));
  }
  el.append(...kids.flat(Infinity).filter(x => x != null && x !== false));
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
