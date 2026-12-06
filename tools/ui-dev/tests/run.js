// 新界面（internal/web/ui/next/，地址 /next/）的界面测试运行器：在 tools/ui-dev 下 node tests/run.js [正则] [--jobs=N]
// 只跑「文件名 · 用例名」匹配正则的用例（如 node tests/run.js 标题栏、node tests/run.js router）。全部通过时退出码为 0。
//
// 一页一个文件：tests/<页面>.test.js 导出 { "用例名": async t => { … } }，t 的用法见 helpers.js 的 Case。
// 每条用例都有自己全新的仿真后端（随机端口）和全新的浏览器上下文，互不影响；跑完统一查页面报错（t.allowErrors 关掉）。
// 失败时把原因整段打出来，连同页面上收集到的报错。旧界面的 tests.js 不动，两套各跑各的。
//
// 默认分几路同时跑（--jobs=N，不给时最多 4 路、不超过核数的一半）：用例按排好的先后轮流分给各路，每一路是一个单独的 node 进程，
// 有自己的浏览器，路与路之间什么都不共用。一条一条跑要八九分钟（2026-12-07 量的），四路两三分钟。结果谁先跑完谁先打出来，
// 所以先后和一条一条跑时不一样。--jobs=1 就是原来那样在本进程里一条一条跑；查偶发、要看先后的时候用它。
"use strict";
const fs = require("fs");
const os = require("os");
const path = require("path");
const { fork } = require("child_process");
const { launch } = require("../browser");
const { Case } = require("./helpers");

const args = process.argv.slice(2);
const flag = name => { const a = args.find(x => x.startsWith(`--${name}=`)); return a ? a.slice(name.length + 3) : ""; };
// 参数写错了就停下，不能猜：`--jobs 1`（中间是空格）要是放过去，「1」会被当成用例名的正则，只跑名字里带 1 的那几十条、还报全过。
const usage = msg => { console.error(`${msg}\n用法：node tests/run.js [正则] [--jobs=N]`); process.exit(2); };
for (const a of args) {
  if (!a.startsWith("--")) continue;
  if (!/^--(jobs|shard)=.+$/.test(a)) usage(`不认识的参数：${a}（选项和值之间用 =，如 --jobs=1）`);
}
const positional = args.filter(a => !a.startsWith("--"));
if (positional.length > 1) usage(`只能给一个正则，给了 ${positional.length} 个：${positional.join(" ")}`);
const pattern = positional[0] || "";
const ONLY = pattern ? new RegExp(pattern) : null;
const SHARD = flag("shard"); // 内部用：「第几路/一共几路」，父进程起子进程时带上
const indent = s => String(s).replace(/\n/g, "\n      ");

function collect() {
  const cases = [];
  for (const f of fs.readdirSync(__dirname).filter(f => f.endsWith(".test.js")).sort()) {
    const group = f.slice(0, -".test.js".length);
    for (const [name, fn] of Object.entries(require(path.join(__dirname, f)))) {
      const full = `${group} · ${name}`;
      if (!ONLY || ONLY.test(full)) cases.push({ full, fn });
    }
  }
  return cases;
}

// 跑一批用例（一条一条），每条的结果交给 report(ok, 整段要打的字, 用例的全名)。返回失败的条数。
async function runCases(cases, report) {
  let failed = 0;
  const browser = await launch();
  try {
    for (const c of cases) {
      const t = new Case(browser);
      let ok = true, text = "PASS  " + c.full;
      try {
        await c.fn(t);
        t.noErrors();
      } catch (e) {
        ok = false;
        failed++;
        text = "FAIL  " + c.full + "\n      " + indent((e && (e.stack || e.message)) || e);
        const seen = t.allowErrors ? [] : t.errors.filter(x => !String(e && e.message).includes(x));
        if (seen.length) text += "\n      页面上的报错：\n      " + indent(seen.join("\n"));
      } finally {
        await t.close();
      }
      await report(ok, text, c.full);
    }
  } finally {
    await browser.close();
  }
  return failed;
}

function jobsWanted(n) {
  const asked = flag("jobs");
  if (asked) {
    const j = Number(asked);
    if (!Number.isInteger(j) || j < 1) usage(`--jobs 要给正整数：${asked}`);
    return Math.min(j, n);
  }
  const cores = os.availableParallelism ? os.availableParallelism() : os.cpus().length; // 前一个要 Node 18.14 以上
  return Math.max(1, Math.min(4, Math.floor(cores / 2), n));
}

// 子进程：只跑分给这一路的用例，结果经进程间的消息交回父进程（不直接往屏幕上打，免得几路的字搅在一起）。
async function shardMain() {
  const [k, n] = SHARD.split("/").map(Number);
  const mine = collect().filter((_, i) => i % n === k);
  const send = msg => new Promise((res, rej) => process.send(msg, err => (err ? rej(err) : res())));
  try {
    const failed = await runCases(mine, (ok, text, full) => send({ ok, text, full }));
    process.exitCode = failed ? 1 : 0;
  } catch (e) {
    console.error(e); // 这一路自己出了岔子（比如浏览器起不来）：退出码 2，父进程按没正常结束算
    process.exitCode = 2;
  } finally {
    if (process.connected) process.disconnect(); // 不断开的话子进程不会退出
  }
}

// 父进程：分路、收结果、汇总。每一路报回来的条数加起来要和总数对得上，哪一路中途死了（没报完）算失败，不能当成全过。
async function parallelMain(cases, jobs) {
  const t0 = Date.now();
  const seen = new Set();
  let failed = 0;
  const filterArgs = pattern ? [pattern] : [];
  const exits = await Promise.all(Array.from({ length: jobs }, (_, k) => new Promise(resolve => {
    const child = fork(__filename, [...filterArgs, `--shard=${k}/${jobs}`], { stdio: ["ignore", "inherit", "inherit", "ipc"] });
    child.on("message", m => {
      seen.add(m.full);
      if (!m.ok) failed++;
      console.log(m.text);
    });
    child.on("error", e => resolve({ k, code: null, signal: null, error: e }));
    child.on("exit", (code, signal) => resolve({ k, code, signal }));
  })));
  const died = exits.filter(e => e.error || e.signal || (e.code !== 0 && e.code !== 1));
  const missing = cases.filter(c => !seen.has(c.full)).map(c => c.full);
  for (const e of died) console.log(`第 ${e.k + 1} 路没有正常结束：${e.error ? e.error.message : e.signal ? "被信号 " + e.signal + " 结束" : "退出码 " + e.code}`);
  if (missing.length) console.log(`有 ${missing.length} 条用例没有报回结果，算失败：\n  ` + missing.join("\n  "));
  console.log(`\n用时 ${((Date.now() - t0) / 1000).toFixed(0)} 秒（${jobs} 路）`);
  console.log(`${seen.size - failed} / ${cases.length} 通过`);
  process.exitCode = failed || missing.length || died.length ? 1 : 0;
}

(async () => {
  if (SHARD) return shardMain();
  const cases = collect();
  if (!cases.length) {
    console.log("没有名字匹配的用例");
    process.exitCode = 1;
    return;
  }
  const jobs = jobsWanted(cases.length);
  if (jobs > 1) return parallelMain(cases, jobs);
  const failed = await runCases(cases, (ok, text) => console.log(text));
  console.log(`\n${cases.length - failed} / ${cases.length} 通过`);
  process.exitCode = failed ? 1 : 0;
})().catch(e => { console.error(e); process.exitCode = 1; });
