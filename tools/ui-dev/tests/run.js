// node tests/run.js [正则] [--jobs=N] [--part=K/N] [--report=文件.json]
// 分片按固定顺序轮流取用例，片内按空闲进度分配。各路独立进程、浏览器，每次开页仍有独立的上下文。
"use strict";
const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");
const { parseArgs, selectCases, runParallel } = require("./suite");

function collect() {
  const cases = [];
  for (const file of fs.readdirSync(__dirname).filter(f => f.endsWith(".test.js")).sort()) {
    const group = file.slice(0, -".test.js".length);
    for (const name of Object.keys(require(path.join(__dirname, file)))) {
      cases.push({ file, name, full: group + " · " + name });
    }
  }
  return cases;
}

function runUnit() {
  const dir = path.join(__dirname, "unit");
  const tests = fs.readdirSync(dir).filter(f => f.endsWith(".test.cjs")).sort().map(f => path.join(dir, f));
  if (!tests.length) throw new Error("没有找到单元测试");
  const p = spawnSync(process.execPath, ["--test", "--test-reporter=tap", ...tests], { encoding: "utf8", stdio: ["ignore", "pipe", "inherit"] });
  if (p.error) throw p.error;
  // Node 对跳过或待办用例也返回 0。只有每条都通过才能算这一轮成功。
  const total = Number(p.stdout.match(/^# tests (\d+)$/m)?.[1]);
  const passed = Number(p.stdout.match(/^# pass (\d+)$/m)?.[1]);
  if (p.status !== 0 || !total || total !== passed) {
    console.error(p.stdout);
    return false;
  }
  console.log(`单元测试 ${passed} / ${total} 通过`);
  return true;
}

async function main() {
  const start = Date.now();
  const { pattern, jobs, part, report } = parseArgs(process.argv.slice(2));
  const cases = selectCases(collect(), pattern, part);
  const count = Math.min(jobs, cases.length);
  // 单测不需要浏览器，按名称筛选、在多台机器上分片时也一起运行。
  const unit = runUnit();
  const results = [];
  const record = ({ error, ...info }) => {
    results.push(info);
    console.log((info.ok ? "PASS  " : "FAIL  ") + info.name +
      (error ? "\n      " + error.replace(/\n/g, "\n      ") : ""));
  };
  console.log(`界面测试 ${cases.length} 条（${count} 路${part ? "，分片 " + part : ""}）`);
  let errors = [];
  if (count === 1) {
    const { runOne } = require("./worker");
    const browser = await require("../browser").launch();
    try {
      for (const c of cases) record(await runOne(browser, c));
    } finally {
      await browser.close();
    }
  } else {
    errors = await runParallel(cases, count, record);
  }

  const ms = Date.now() - start;
  const seen = new Set(results.map(r => r.name));
  const missing = cases.filter(c => !seen.has(c.full)).map(c => c.full);
  const passed = results.filter(r => r.ok).length;
  const ok = unit && !errors.length && !missing.length && passed === cases.length;
  for (const message of errors) console.error(message);
  if (missing.length) console.error("有用例没有报回结果，算失败：\n  " + missing.join("\n  "));
  if (!unit) console.error("单元测试未通过");
  console.log("\n耗时最长的界面用例：");
  for (const r of results.toSorted((a, b) => b.ms - a.ms).slice(0, 5)) {
    console.log(`  ${(r.ms / 1000).toFixed(1)} 秒，新建上下文 ${r.opens} 次  ${r.name}`);
  }
  console.log(`\n用时 ${(ms / 1000).toFixed(1)} 秒（${count} 路）\n${passed} / ${cases.length} 通过`);
  // 只保存用例名和统计值。异常堆栈、路径和页面内容不进 CI 产物。
  if (report) fs.writeFileSync(report, JSON.stringify({
    ok, unit, jobs: count, part, ms, total: cases.length, passed, missing, results,
  }, null, 2) + "\n");
  process.exitCode = ok ? 0 : 1;
}

main().catch(e => { console.error(e); process.exitCode = 2; });
