// 英文页里夹着的中文（程序里的按钮名、版本说明）标上 lang="zh-CN"：读屏换成中文发音，浏览器按中文选字形。
// 只处理本站模板生成的 HTML，标签都是成对闭合的，不是通用解析器。

const TOKEN = /<!--[\s\S]*?-->|<(script|style|title|textarea|option|svg)\b[\s\S]*?<\/\1>|<!DOCTYPE[^>]*>|<\/?[a-zA-Z][^>]*>|[^<]+/gi;
const VOID = new Set(['area', 'base', 'br', 'col', 'embed', 'hr', 'img', 'input', 'link', 'meta', 'source', 'track', 'wbr']);
// 一段中文：汉字开头，中间允许夹着中文标点、数字、空格和「→」，仍以汉字或中文标点收尾；外面的「」一起包进去
const HAN = '\\u3400-\\u4dbf\\u4e00-\\u9fff';
export const ZH_RUN = new RegExp(`[「（《]?[${HAN}](?:[${HAN}\\u3000-\\u303f\\uff00-\\uffef]|[ 0-9A-Za-z→·/]+(?=[${HAN}]))*`, 'g');
export const HAS_HAN = new RegExp(`[${HAN}]`);

/** 遍历文字节点。fn(text, inZh) 返回替换后的文字 */
function mapText(html, fn) {
  const stack = [];
  return html.replace(TOKEN, (tok) => {
    if (tok[0] !== '<') return fn(tok, stack.some((x) => x.zh));
    if (/^<(?:!|script|style|title|textarea|option|svg)/i.test(tok)) return tok;
    const close = tok.match(/^<\/([a-zA-Z][\w-]*)/);
    if (close) {
      const name = close[1].toLowerCase();
      for (let i = stack.length - 1; i >= 0; i--) if (stack[i].name === name) { stack.length = i; break; }
      return tok;
    }
    const name = tok.match(/^<([a-zA-Z][\w-]*)/)[1].toLowerCase();
    if (!VOID.has(name) && !/\/>$/.test(tok)) stack.push({ name, zh: /\slang="zh/i.test(tok) });
    return tok;
  });
}

export const markZh = (html) => mapText(html, (text, inZh) => (inZh || !HAS_HAN.test(text) ? text : text.replace(ZH_RUN, (m) => `<span lang="zh-CN">${m}</span>`)));

/** 没标语言的中文片段，给构建检查用 */
export function unmarkedZh(html) {
  const found = [];
  mapText(html, (text, inZh) => { if (!inZh && HAS_HAN.test(text)) found.push(text.trim().slice(0, 40)); return text; });
  return found;
}
