// node tests/drafts.js '^home/' [320,360] [de,fr,ja] [截图文件夹]
// 在仿真页面上试排译文表中的初稿。只替换文本和占位，不将译文当 HTML 执行。
"use strict";
const fs = require("node:fs");
const path = require("node:path");
const { launch } = require("../browser");
const { scenes, visit, settle, widths } = require("../scenes");
const { checkLayout } = require("./language-layout");

// 表中含跨行字段、双引号和复数 JSON。逐字段读取，不按行拆分。
function readTable(file) {
  const data = fs.readFileSync(path.join(__dirname, "../../../i18n", file + ".csv"), "utf8");
  const field = /(?:"((?:[^"]|"")*)"|([^",\n\r]*))(,|\r?\n|$)/y;
  const rows = [];
  let row = [];
  while (field.lastIndex < data.length) {
    const m = field.exec(data);
    if (!m) throw new Error(file + " CSV 字段格式有误");
    row.push(m[1] === undefined ? m[2] : m[1].replaceAll('""', '"'));
    if (m[3] !== ",") { rows.push(row); row = []; }
  }
  const header = rows.shift();
  return rows.map(values => {
    if (values.length !== header.length) throw new Error(file + " 列数有误 " + values[0]);
    return Object.fromEntries(header.map((key, i) => [key, values[i]]));
  });
}

const cache = new Map();
async function replaceDrafts(page, scene, lang) {
  if (lang === "zh-CN") return 0;
  const byKey = {}, plain = {};
  for (const table of scene.tables) {
    if (!cache.has(table)) cache.set(table, readTable(table));
    for (const row of cache.get(table)) {
      const value = row[lang];
      if (!value) throw new Error(row.语义键 + " 缺少 " + lang);
      byKey[row.语义键] = value.startsWith('{"') ? JSON.parse(value).other : value;
      // 同一文字在多处使用时，优先取本页的无参数项。图标旁的文字单独匹配。
      const source = row.原文.replace(/^<i><\/i>/, "").replace(/^`([^$]+)\$\{icon\([^}]+\)\}`$/, "$1")
        .replace(/^`\$\{icon\([^}]+\)\}<span>([^<]+)<\/span>`$/, "$1");
      if (row.参数 === "无" && /[\u3400-\u9fff]/.test(source)) plain[source] ??= value;
    }
  }
  const count = await page.evaluate(({ root, byKey, plain, lang, samples }) => {
    document.documentElement.lang = lang;
    let changed = 0;
    const scope = document.querySelector(root);
    // 清单中拆开的链接、数量和动态参数由场景指定原文及真实节点。
    for (const [selector, key, original, args = {}] of samples) {
      if (!byKey[key]) throw new Error("缺少样例键 " + key);
      for (const el of scope.querySelectorAll(selector)) {
        if (el.textContent.trim() !== original) continue;
        const nodes = byKey[key].split(/(\{\w+\})/).map(chunk => {
          if (!chunk.startsWith("{")) return chunk;
          const v = args[chunk.slice(1, -1)];
          const node = typeof v === "object" ? el.querySelector(v.node) : v;
          if (node == null) throw new Error("缺少样例参数 " + key + chunk);
          return node;
        });
        el.replaceChildren(...el.querySelectorAll(":scope > .hm-chip-dot"), ...nodes);
        changed++;
      }
    }
    const walk = document.createTreeWalker(scope, NodeFilter.SHOW_TEXT);
    while (walk.nextNode()) {
      const n = walk.currentNode;
      if (n.parentElement.closest("svg,code,pre,[contenteditable]")) continue;
      const s = n.data.trim();
      if (Object.hasOwn(plain, s)) {
        n.data = n.data.replace(s, () => plain[s]);
        changed++;
      }
    }
    for (const el of scope.querySelectorAll("[placeholder]")) {
      if (Object.hasOwn(plain, el.placeholder)) { el.placeholder = plain[el.placeholder]; changed++; }
    }
    return changed;
  }, { root: scene.root, byKey, plain, lang, samples: scene.samples || [] });
  await settle(page);
  return count;
}

async function checkDraft(page, scene, lang) {
  const changed = await replaceDrafts(page, scene, lang);
  const issues = await checkLayout(page, scene.root);
  return { changed, issues };
}

async function run([pattern, sizes, langs, shots]) {
  const browser = await launch();
  try {
    for (const scene of scenes(pattern).filter(s => s.tables)) {
      for (const width of sizes ? sizes.split(",").map(Number) : widths) {
        for (const lang of (langs || "de,fr,ja").split(",")) {
          await visit(browser, scene, { width }, async page => {
            const result = await checkDraft(page, scene, lang);
            console.log(JSON.stringify({ scene: scene.id, width, lang, ...result }));
            if (result.issues.length) process.exitCode = 1;
            if (shots) await page.screenshot({ path: path.join(shots, scene.id.replace("/", "-") + "-" + lang + "-" + width + ".png") });
          });
        }
      }
    }
  } finally { await browser.close(); }
}

module.exports = { checkDraft, replaceDrafts };
if (require.main === module) run(process.argv.slice(2)).catch(e => { console.error(e); process.exitCode = 2; });
