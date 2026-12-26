// 同一路复用浏览器实例，用例的仿真后端和浏览器上下文互相独立。
"use strict";
const { on } = require("node:events");
const { Case } = require("./helpers");
const { launch } = require("../browser");

async function runOne(browser, c) {
  const t = new Case(browser);
  const start = Date.now();
  let error = null;
  try {
    await require("./" + c.file)[c.name](t);
    t.noErrors();
  } catch (e) {
    error = String(e?.stack || e || "用例失败");
    const seen = t.unallowedErrors().filter(x => !error.includes(x));
    if (seen.length) error += "\n页面上的报错：\n" + seen.join("\n");
    if (t.failedResources.length) error += "\n请求失败：\n" + t.failedResources.join("\n");
  } finally {
    await t.close();
  }
  return { ok: error === null, name: c.full, ms: Date.now() - start, opens: t.opens, reopens: t.reopens, error };
}

async function work() {
  // 先接收任务再启动浏览器，启动期间发来的第一条也要保留。
  const tasks = on(process, "message", { close: ["disconnect"] });
  const browser = await launch();
  try {
    for await (const [task] of tasks) {
      if (task === "stop") break;
      const result = await runOne(browser, task);
      if (process.connected) process.send(result);
    }
  } finally {
    await browser.close();
  }
}

if (require.main === module) {
  work().catch(e => { console.error(e); process.exitCode = 2; })
    .finally(() => { if (process.connected) process.disconnect(); });
}

module.exports = { runOne };
