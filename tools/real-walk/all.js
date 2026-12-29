// 全套走查：各语言打开试验走一遍完整路径，简体中文不打开试验再走一遍；给了带断网注入的程序时，再做各外语的断网检查。
// 用法：node all.js --bin <程序> --out <仓库外的输出目录> [--netfail-bin <带断网注入的程序>] [--langs en,de,fr,ja,ko,zh-CN] [--parallel 2]
"use strict";
const fs = require("fs"), path = require("path");
const { spawn } = require("child_process");

const opt = { langs: "en,de,fr,ja,ko,zh-CN", parallel: "2" };
for (let i = 2; i < process.argv.length; i += 2) opt[process.argv[i].replace(/^--/, "")] = process.argv[i + 1];
if (!opt.bin || !opt.out) { console.error("用法：node all.js --bin <程序> --out <仓库外的输出目录> [--netfail-bin <带断网注入的程序>] [--langs en,de,fr,ja,ko,zh-CN] [--parallel 2]"); process.exit(2); }
const out = path.resolve(opt.out), langs = opt.langs.split(",").filter(Boolean), cache = path.join(out, "java-cache");
fs.mkdirSync(out, { recursive: true });

let index = 0;
const results = [];
// 每一遍的输出写进各自的日志，屏幕上只留每一步的结果行。
function walk(args, tag) {
  const log = fs.createWriteStream(path.join(out, `walk-${tag}.log`));
  const child = spawn(process.execPath, [path.join(__dirname, "walk.js"), "--out", out, "--index", String(++index), ...args], { stdio: ["ignore", "pipe", "pipe"] });
  for (const stream of [child.stdout, child.stderr]) stream.on("data", data => { log.write(data); process.stdout.write(data); });
  return new Promise(done => child.on("exit", code => { log.end(); results.push({ tag, code }); done(); }));
}
const full = (lang, trial) => walk(["--bin", opt.bin, "--lang", lang, "--trial", trial, "--java-cache", cache], lang + (trial === "off" ? "-off" : ""));

(async () => {
  const t0 = Date.now();
  const jobs = langs.map(lang => () => full(lang, "on"));
  if (langs.includes("zh-CN")) jobs.push(() => full("zh-CN", "off"));
  // 第一遍单独走，真实下载并安装 Java 运行时；后面的几遍复用它下载好的安装包，同时走 --parallel 份。
  await jobs.shift()();
  const width = Math.max(1, +opt.parallel || 1);
  while (jobs.length) await Promise.all(jobs.splice(0, width).map(job => job()));
  if (opt["netfail-bin"]) {
    for (const lang of langs.filter(l => l !== "zh-CN")) await walk(["--bin", opt["netfail-bin"], "--lang", lang, "--part", "offline"], lang + "-offline");
  }
  const summary = results.map(({ tag, code }) => {
    const file = path.join(out, `report-${tag}.json`);
    const report = fs.existsSync(file) ? JSON.parse(fs.readFileSync(file, "utf8")) : { steps: [] };
    return { tag, passed: code === 0, steps: report.steps.length, failed: report.steps.filter(s => !s.ok).map(s => s.step),
      leaks: report.steps.filter(s => s.leaks?.length).map(s => s.step), unexpected: report.steps.filter(s => s.unexpected?.length).map(s => s.step),
      localeFiles: (report.localeFiles || []).length, listRetries: report.listRetries || 0 };
  });
  fs.writeFileSync(path.join(out, "summary.json"), JSON.stringify(summary, null, 1));
  console.log(`\n全套结束，用时 ${Math.round((Date.now() - t0) / 60000)} 分钟`);
  for (const s of summary) {
    console.log(`${s.passed ? "通过" : "没过"}  ${s.tag}：${s.steps} 步` + (s.failed.length ? `，失败 ${s.failed.join("、")}` : "")
      + (s.unexpected.length ? `，有报错 ${s.unexpected.join("、")}` : "") + (s.leaks.length ? `，有残留中文 ${s.leaks.join("、")}` : ""));
  }
  process.exit(summary.every(s => s.passed) ? 0 : 1);
})();
