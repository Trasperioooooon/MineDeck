// node tests/language-layout.js '^home/' [宽度列表] [语言列表] [截图文件夹]
// 用真实词包检查共用场景，伪语言只查漏接，不用加长的文字判断排版。
"use strict";
const path = require("node:path");
const { launch } = require("../browser");
const { scenes, visit, widths } = require("../scenes");
const { audit } = require("./narrow");
const { leaks } = require("./pseudo");

// narrow.audit 已检查文字相交、遮挡和外框。另量相邻操作（含向外扩展的透明点击区）。
async function overlaps(page, root) {
  return page.locator(root).evaluate(scope => {
    const items = [];
    const result = [];
    for (const el of scope.querySelectorAll("a[href],button,input,textarea,[role=button],[role=tab],[role=checkbox],[role=switch]")) {
      if (el.closest("[inert],.k-sr") || !el.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
      const cs = getComputedStyle(el);
      if (cs.pointerEvents === "none") continue;
      const r = el.getBoundingClientRect();
      if (!r.width || !r.height) continue;
      const box = { left: r.left, right: r.right, top: r.top, bottom: r.bottom };
      if (cs.overflow === "visible") for (const pseudo of ["::before", "::after"]) {
        const b = getComputedStyle(el, pseudo);
        if (b.content === "none" || b.position !== "absolute") continue;
        for (const side of Object.keys(box)) {
          const offset = Math.min(0, parseFloat(b[side]) || 0) * (el.currentCSSZoom || 1);
          box[side] += /left|top/.test(side) ? offset : -offset;
        }
      }
      // 滚动列表在视口外的行不会响应点击，透明区也会被祖先裁掉。
      for (let p = el.parentElement; p && p !== scope; p = p.parentElement) {
        const style = getComputedStyle(p);
        if (style.overflow === "visible") continue;
        const clip = p.getBoundingClientRect();
        if (style.overflowX !== "visible") {
          box.left = Math.max(box.left, clip.left);
          box.right = Math.min(box.right, clip.right);
        }
        if (style.overflowY !== "visible") {
          box.top = Math.max(box.top, clip.top);
          box.bottom = Math.min(box.bottom, clip.bottom);
        }
      }
      for (const { el: other, box: q } of items) {
        if (other.contains(el) || el.contains(other)) continue;
        const dx = Math.min(box.right, q.right) - Math.max(box.left, q.left);
        const dy = Math.min(box.bottom, q.bottom) - Math.max(box.top, q.top);
        if (dx > 1 && dy > 1) result.push({ kind: "点击区重叠", what: el.className, detail: other.className + " " + Math.round(dx) + "×" + Math.round(dy) });
      }
      items.push({ el, box });
    }
    // 含图标的居中按钮即使 scrollWidth 没变，文字也可能挤进内边距。
    for (const el of scope.querySelectorAll(".k-seg-opt,.hm-act-btn,.hm-stbr,.s3-alt-link,.in-tab,.in-sub,.tk-step > span:last-child,.np-tag")) {
      if (!el.clientWidth || el.closest("[inert]")) continue;
      const cs = getComputedStyle(el);
      const range = document.createRange();
      range.selectNodeContents(el);
      const b = el.getBoundingClientRect();
      const r = range.getBoundingClientRect();
      const k = el.currentCSSZoom || 1;
      const w = el.matches(".hm-act-btn,.hm-stbr") ? b.width
        : el.matches(".k-seg-opt") ? (el.clientWidth - 5) * k // 分段选允许占进内边距，左右各留 2 px，见 kit/seg.js
        : (el.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight)) * k;
      if (r.width > w + 1 || r.height > b.height + 1) {
        result.push({ kind: "文字超框", what: el.className || el.parentElement.className, detail: el.textContent.trim().slice(0, 36) });
      }
    }
    // 操作文字不能用省略号截断。名称一类的内容可以，条件是悬停能看到全文。菜单项的副标题、点开就是全文的页头提示不算操作文字。
    const action = ":is(button,a[href],[role=menuitem],[role=option],[role=tab])";
    for (const el of scope.querySelectorAll(action + "," + action + " *")) {
      if (el.matches(".k-menu-sub,.in-ntc-t") || el.scrollWidth <= el.clientWidth + 1 || !el.checkVisibility({ visibilityProperty: true })) continue;
      const { textOverflow, display } = getComputedStyle(el);
      if (textOverflow !== "ellipsis" || /flex|grid/.test(display)) continue; // 弹性和网格容器自己的文字不会画省略号
      const text = el.textContent.trim();
      if (!el.closest("[data-tip]")?.dataset.tip.includes(text)) result.push({ kind: "省略号", what: el.className, detail: text.slice(0, 36) + " " + el.scrollWidth + ">" + el.clientWidth });
    }
    return result;
  });
}

async function checkLayout(page, root) {
  const issues = await audit(page, { root, minTap: page.viewportSize().width < 1024 ? 30 : 0 });
  issues.push(...await overlaps(page, root));
  return issues;
}

async function checkLanguage(page, scene, lang) {
  const issues = lang === "pseudo" ? await leaks(page, scene.root, scene.allow) : await checkLayout(page, scene.root);
  const { misses, failed } = await page.evaluate(() => {
    const { misses, failed } = window.__mdLanguageTest;
    return { misses, failed };
  });
  if (misses.length || failed.length) issues.push({ misses, failed });
  return issues;
}

// 从元素的边往外逐像素找，直到点到别的东西。返回四边各多出多少，也就是透明点击区实际伸出的宽度。
function tapReach(locator) {
  return locator.evaluateAll(els => els.map(el => {
    el.scrollIntoView({ block: "center" });
    const r = el.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2;
    const far = at => { let n = 0; while (n < 20 && el.contains(document.elementFromPoint(...at(n + 0.5)))) n++; return n; };
    return { left: far(n => [r.left - n, y]), right: far(n => [r.right + n, y]), top: far(n => [x, r.top - n]), bottom: far(n => [x, r.bottom + n]) };
  }));
}

async function run([pattern, sizes, langs, shots]) {
  if (!pattern) throw new Error("请指定场景正则");
  const browser = await launch();
  try {
    for (const scene of scenes(pattern)) {
      for (const width of sizes ? sizes.split(",").map(Number) : widths) {
        for (const lang of (langs || "en,ja,ko,de,fr,pseudo").split(",")) {
          await visit(browser, scene, { width, lang }, async page => {
            const issues = await checkLanguage(page, scene, lang);
            console.log(JSON.stringify({ scene: scene.id, width, lang, issues }));
            if (issues.length) process.exitCode = 1;
            if (shots) await page.screenshot({ path: path.join(shots, scene.id.replace("/", "-") + "-" + lang + "-" + width + ".png") });
          });
        }
      }
    }
  } finally { await browser.close(); }
}

module.exports = { checkLayout, checkLanguage, tapReach };
if (require.main === module) run(process.argv.slice(2)).catch(e => { console.error(e); process.exitCode = 2; });
