import { h } from "../../core/dom.js";

// IPv6 只在组间换行，连续冒号和最后一组的端口保持完整。复制仍用原字符串。
export function addressText(className, text) {
  const end = text.indexOf("]:");
  if (!text.startsWith("[") || end < 0) return h("span", { class: className, text });
  const parts = text.slice(0, end).match(/[^:]*:+|[^:]+$/g);
  parts[parts.length - 1] += text.slice(end);
  const el = h("span", { class: className + " is-ipv6" });
  for (const part of parts) {
    if (el.firstChild) el.appendChild(h("wbr"));
    el.appendChild(h("span", { text: part }));
  }
  return el;
}
