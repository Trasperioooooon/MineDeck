"use strict";

// 检查标记外的汉字。参数节点可以在同一条消息的两个标记之间。
// 例外必须逐项说明来源，不按整页忽略日文汉字或服务端返回的中文。
async function leaks(page, root, allow = []) {
  if (allow.some(a => !a.reason || !a.selector)) throw new Error("伪语言例外须写明选择器和理由");
  return page.locator(root).evaluateAll((roots, allow) => {
    const extras = [];
    const check = (el, value, attr = "") => {
      // 快捷键、结论等参数本身也可能来自一条取词消息，先消去内层标记。
      let text = value;
      while (/⟦[^⟦⟧]*⟧/.test(text)) text = text.replace(/⟦[^⟦⟧]*⟧/g, "");
      if (/\p{Script=Han}/u.test(text) && !allow.some(a => (!a.attr || attr === a.attr) && el.closest(a.selector))) extras.push(text);
    };
    for (const root of roots) {
      for (const el of [root, ...root.querySelectorAll("*")]) {
        if (!el.checkVisibility({ visibilityProperty: true })) continue;
        for (const attr of ["title", "data-tip", "aria-label", "alt", "placeholder"]) check(el, el.getAttribute(attr) || "", attr);
        if (Array.from(el.childNodes).some(n => n.nodeType === 3 && n.data.trim())) {
          const text = Array.from(el.childNodes, n => n.nodeType === 3 ? n.data : "").join("");
          check(el, text);
        }
      }
    }
    return extras;
  }, allow);
}
module.exports = { leaks };
