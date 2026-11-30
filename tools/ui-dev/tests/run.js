// 新界面（internal/web/ui/next/，地址 /next/）的界面测试运行器：在 tools/ui-dev 下 node tests/run.js [正则]
// 只跑「文件名 · 用例名」匹配正则的用例（如 node tests/run.js 标题栏、node tests/run.js router）。全部通过时退出码为 0。
//
// 一页一个文件：tests/<页面>.test.js 导出 { "用例名": async t => { … } }，t 的用法见 helpers.js 的 Case。
// 每条用例都有自己全新的仿真后端（随机端口）和全新的浏览器上下文，互不影响；跑完统一查页面报错（t.allowErrors 关掉）。
// 失败时把原因整段打出来，连同页面上收集到的报错。旧界面的 tests.js 不动，两套各跑各的。
"use strict";
const fs = require("fs");
const path = require("path");
const { launch } = require("../browser");
const { Case } = require("./helpers");

const ONLY = process.argv[2] ? new RegExp(process.argv[2]) : null;
const indent = s => String(s).replace(/\n/g, "\n      ");

(async () => {
  const cases = [];
  for (const f of fs.readdirSync(__dirname).filter(f => f.endsWith(".test.js")).sort()) {
    const group = f.slice(0, -".test.js".length);
    for (const [name, fn] of Object.entries(require(path.join(__dirname, f)))) {
      const full = `${group} · ${name}`;
      if (!ONLY || ONLY.test(full)) cases.push({ full, fn });
    }
  }
  if (!cases.length) {
    console.log("没有名字匹配的用例");
    process.exitCode = 1;
    return;
  }
  let failed = 0;
  const browser = await launch();
  try {
    for (const c of cases) {
      const t = new Case(browser);
      try {
        await c.fn(t);
        t.noErrors();
        console.log("PASS  " + c.full);
      } catch (e) {
        failed++;
        console.log("FAIL  " + c.full + "\n      " + indent((e && (e.stack || e.message)) || e));
        const seen = t.allowErrors ? [] : t.errors.filter(x => !String(e && e.message).includes(x));
        if (seen.length) console.log("      页面上的报错：\n      " + indent(seen.join("\n")));
      } finally {
        await t.close();
      }
    }
  } finally {
    await browser.close();
  }
  console.log(`\n${cases.length - failed} / ${cases.length} 通过`);
  process.exitCode = failed ? 1 : 0;
})().catch(e => { console.error(e); process.exitCode = 1; });
