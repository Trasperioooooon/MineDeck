// 同一套操作既可用于中文对照，也可用于伪语言和排版检查。
"use strict";
const fs = require("node:fs");
const path = require("node:path");
const { start } = require("../server");
const { Case } = require("../tests/helpers");

const widths = [320, 360, 390, 768, 1024, 1280];

function scenes(pattern = ".") {
  const list = [];
  const re = new RegExp(pattern);
  for (const f of fs.readdirSync(__dirname).sort()) {
    if (!f.endsWith(".js") || ["index.js", "compare.js"].includes(f)) continue;
    for (const scene of require("./" + f)) {
      const id = path.basename(f, ".js") + "/" + scene.name;
      if (!re.test(id)) continue;
      if (!scene.name || list.some(s => s.id === id)) throw new Error("场景名缺失或重复 " + id);
      list.push({ ...scene, id });
    }
  }
  if (!list.length) throw new Error("没有匹配的场景 " + pattern);
  return list;
}

async function settle(page) {
  await page.evaluate(async () => {
    const frame = () => new Promise(requestAnimationFrame);
    await frame();
    await document.fonts.ready;
    // 不等待无限循环的加载指示器。
    for (const a of document.getAnimations()) {
      if (Number.isFinite(a.effect?.getComputedTiming().endTime)) a.finish();
    }
    await frame();
    await frame();
  });
}

// 每个页面实际发出的请求。固定时钟以后 performance 的资源记录是空的，不能用它来比较加载了哪些文件。
const requested = new WeakMap();

async function openScene(t, scene, { width = 1280, lang, ui } = {}) {
  if (ui) t.mock = await start({ ui });
  await t.state(scene.state || {});
  if (scene.before) await scene.before(t);
  const urls = [];
  const page = await t.open(scene.hash, {
    viewport: { width, height: width === 768 ? 1024 : 800 }, mobile: width < 1024,
    reducedMotion: "reduce", timezone: "UTC", ...scene.options, lang,
    setup: async ctx => {
      // 固定墙上时钟，保留正常的计时器和动画帧。
      await ctx.clock.setFixedTime(new Date("2026-06-01T12:00:00Z"));
      ctx.on("request", request => urls.push(request.url()));
      await scene.options?.setup?.(ctx);
    },
  });
  requested.set(page, urls);
  if (scene.ready) await page.waitForSelector(scene.ready);
  if (scene.act) await scene.act(page, t);
  await settle(page);
  return page;
}

async function visit(browser, scene, opts, fn) {
  const t = new Case(browser);
  try {
    const page = await openScene(t, scene, opts);
    const result = await fn(page, t);
    t.noErrors();
    return result;
  } finally { await t.close(); }
}

// 只记录显示内容和操作位置。容器多一层、类名变化不应产生差异。
async function snapshot(page, scene = {}) {
  const root = page.locator(scene.root || "body");
  await root.first().waitFor({ state: "visible" });
  const rows = await root.evaluateAll(roots => {
    const out = { text: [], names: [], tips: [], placeholders: [], controls: [] };
    for (const root of roots) {
      const walk = document.createTreeWalker(root, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT);
      do {
        const n = walk.currentNode;
        if (n.nodeType === Node.TEXT_NODE) {
          if (!n.textContent.trim() || !n.parentElement.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
          const r = document.createRange();
          r.selectNodeContents(n);
          if (r.getBoundingClientRect().width) out.text.push(n.textContent);
          continue;
        }
        if (!n.checkVisibility({ visibilityProperty: true })) continue;
        for (const key of ["aria-label", "aria-description", "alt"]) {
          if (n.hasAttribute(key)) out.names.push([key, n.getAttribute(key)]);
        }
        for (const key of ["title", "data-tip"]) if (n.hasAttribute(key)) out.tips.push(n.getAttribute(key));
        if (n.matches(".dock-tip")) out.tips.push(n.textContent);
        if (n.hasAttribute("placeholder")) out.placeholders.push(n.getAttribute("placeholder"));
        if (!n.matches("button,a[href],summary,input,textarea,select,[role],[tabindex],[contenteditable],[data-tip]")) continue;
        const { x, y, width, height } = n.getBoundingClientRect();
        if (width && height) out.controls.push([n.getAttribute("role") || n.localName, x, y, width, height]);
      } while (walk.nextNode());
    }
    return out;
  });
  // 读屏名称也可能来自关联的 label、aria-labelledby 或子节点。
  rows.aria = [];
  for (const el of await root.all()) rows.aria.push(...(await el.ariaSnapshot()).split("\n"));
  // 只看界面自己的静态文件。外部链接和 blob 地址每次不同，不参与比较。
  const origin = new URL(page.url()).origin + "/";
  rows.files = [...new Set((requested.get(page) || []).filter(u => u.startsWith(origin))
    .map(u => new URL(u).pathname).filter(p => /\.(js|mjs|css|woff2|png|svg|jpg)$/.test(p)))].sort();
  if (scene.mask) scene.mask(rows);
  return rows;
}

module.exports = { scenes, widths, openScene, settle, visit, snapshot };
