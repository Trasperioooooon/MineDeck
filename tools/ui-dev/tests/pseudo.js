"use strict";

// 例外必须逐项说明来源。节点参数可能分隔一对界标，按 DOM 顺序跨节点跟踪嵌套深度。
// 作为参数插进译文的中文也在界标外。写了 text 的例外只放过这几段数据，同一处的其余文字照查。
async function leaks(page, root, allow = []) {
  if (allow.some(a => !a.reason || !a.selector)) throw new Error("伪语言例外须写明选择器和理由");
  return page.locator(root).evaluateAll((roots, allow) => {
    const extras = [];
    function check(el, value, attr, depth = 0) {
      let text = "";
      for (const c of value) {
        if (c === "⟦") depth++;
        else if (c === "⟧") depth = Math.max(0, depth - 1);
        else if (!depth) text += c;
      }
      for (const a of allow) {
        if (a.attr && attr !== a.attr || !el.closest(a.selector)) continue;
        text = a.text ? [a.text].flat().reduce((rest, data) => rest.replaceAll(data, ""), text) : "";
      }
      if (/\p{Script=Han}/u.test(text)) extras.push(text);
      return depth;
    }
    for (const root of roots) {
      const walker = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
      let depth = 0;
      do {
        const node = walker.currentNode;
        const el = node.nodeType === Node.TEXT_NODE ? node.parentElement : node;
        if (!el.checkVisibility({ visibilityProperty: true })) continue;
        if (node !== el) depth = check(el, node.data, "text", depth);
        else for (const attr of ["title", "data-tip", "data-source", "aria-label", "alt", "placeholder"]) {
          check(el, el.getAttribute(attr) || "", attr);
        }
      } while (walker.nextNode());
    }
    return extras;
  }, allow);
}
module.exports = { leaks };
