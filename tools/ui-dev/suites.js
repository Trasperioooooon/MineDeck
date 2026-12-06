// 按改动决定跑哪几套界面测试，跑完汇总：在 tools/ui-dev 下
//   node suites.js --base=<提交或分支>   和它比，改了哪些文件就跑对应的几套（没提交的改动也算）
//   node suites.js --all                 三套都跑（发版前、拿不准的时候）
//   加 --list 只说要跑哪几套、为什么，不真的跑
//
// 三套各管什么（2026-12-07 量的用时）：
//   新界面       tests/run.js      246 条，并行两三分钟    internal/web/ui/next/
//   旧界面       tests.js          295 条，约 17 分钟      internal/web/ui/ 里 next/ 以外的（只留给局域网里的手机用）
//   界面原型自检 proto-check.js    162 个场景，约 4 分钟   打开的也是旧界面
//
// 规矩（宁可多跑，不漏跑）：
//   - internal/web/ui/ 或 tools/ui-dev/ 下面只要有改动，新界面那套就跑。
//   - 旧界面的两套只在这些有改动时跑：internal/web/ui/ 里 next/ 以外的文件（旧界面自己的，加上两套界面共用的 img/、fonts/、
//     themes.css）；仿真后端和起浏览器的脚本（server.js、browser.js）、依赖（package.json、package-lock.json）；它们各自的
//     脚本（tests.js；proto.js、proto-check.js、proto/）。新界面的活常常要改 server.js，那种时候旧界面的两套照样会跑。
//   - 这两处都没碰（比如只改了 Go）：三套都不用跑。
// 没给 --base 时：不在 main 上就和 main 比；在 main 上不猜，要给 --base 或 --all。和基准比下来一个文件都没改也不当成「不用跑」，
// 同样要给 --base（更早的提交）或 --all：多半是基准选错了（比如改动已经推上去、和 origin/main 一样了）。
"use strict";
const path = require("path");
const { spawnSync } = require("child_process");

const ROOT = path.resolve(__dirname, "../..");
const UI = "internal/web/ui", TOOL = "tools/ui-dev";
const under = (f, dir) => f.startsWith(dir + "/");
const sharedTool = f => [`${TOOL}/server.js`, `${TOOL}/browser.js`, `${TOOL}/package.json`, `${TOOL}/package-lock.json`].includes(f);
const oldUI = f => under(f, UI) && !under(f, `${UI}/next`); // 旧界面自己的文件，加上两套界面共用的 img/、fonts/、themes.css

const SUITES = [
  { id: "new", title: "新界面", script: "tests/run.js", needs: f => under(f, UI) || under(f, TOOL) },
  { id: "old", title: "旧界面", script: "tests.js", needs: f => oldUI(f) || sharedTool(f) || f === `${TOOL}/tests.js` },
  { id: "proto", title: "界面原型自检", script: "proto-check.js",
    needs: f => oldUI(f) || sharedTool(f) || f === `${TOOL}/proto.js` || f === `${TOOL}/proto-check.js` || under(f, `${TOOL}/proto`) },
];

const args = process.argv.slice(2);
const has = name => args.includes(`--${name}`);
const val = name => { const a = args.find(x => x.startsWith(`--${name}=`)); return a ? a.slice(name.length + 3) : ""; };
const die = msg => { console.error(msg); process.exit(2); };
// 参数写错了就停下，不能猜：`--base origin/main`（中间是空格）、`--al` 要是放过去，会悄悄换成和 main 比，可能得出「都不用跑」。
for (const a of args) {
  if (a === "--all" || a === "--list" || /^--base=.+$/.test(a)) continue;
  die(`不认识的参数：${a}\n用法：node suites.js --base=<提交或分支> | --all　［--list］（选项和值之间用 =）`);
}

function git(...a) {
  const r = spawnSync("git", ["-C", ROOT, "-c", "core.quotepath=false", ...a], { encoding: "utf8" });
  if (r.error || r.status !== 0) return null;
  return r.stdout.split(/\r?\n/).filter(Boolean);
}

// 和 base 比改了哪些文件：从分叉的地方到现在提交了的、还没提交的、还没加进版本库的新文件。
function changedFiles(base) {
  const committed = git("diff", "--name-only", "--no-renames", `${base}...HEAD`);
  if (!committed) die(`和 ${base} 比不出来（没有这个提交或分支？）`);
  const uncommitted = git("diff", "--name-only", "--no-renames", "HEAD") || [];
  const untracked = git("ls-files", "--others", "--exclude-standard") || [];
  return [...new Set([...committed, ...uncommitted, ...untracked])].sort();
}

function plan() {
  if (has("all")) return SUITES.map(s => ({ ...s, why: "--all" }));
  let base = val("base");
  if (!base) {
    const branch = (git("rev-parse", "--abbrev-ref", "HEAD") || [""])[0];
    if (branch === "main" || branch === "HEAD" || !branch) die("现在在 main 上（或者没在分支上）：给 --base=<这批改动之前的提交>，或者 --all 三套都跑。");
    base = "main";
  }
  const files = changedFiles(base);
  if (!files.length) die(`和 ${base} 比一个文件都没改：多半是基准选错了。给 --base=<更早的提交>，或者 --all 三套都跑。`);
  console.log(`和 ${base} 比改了 ${files.length} 个文件。`);
  const out = [];
  for (const s of SUITES) {
    const hits = files.filter(s.needs);
    if (hits.length) out.push({ ...s, why: `改了 ${hits.slice(0, 3).join("、")}${hits.length > 3 ? ` 等 ${hits.length} 个` : ""}` });
    else console.log(`不用跑　${s.title}：它管的文件没有改动`);
  }
  return out;
}

const todo = plan();
for (const s of todo) console.log(`要跑　　${s.title}（${s.script}）：${s.why}`);
if (!todo.length) { console.log("这批改动没有碰界面和界面测试的文件，三套都不用跑。"); process.exit(0); }
if (has("list")) process.exit(0);

// 一套接一套跑（旧界面那套和原型自检各占一个浏览器，新界面那套自己会分几路），前面的没过后面的照样跑，最后一起说。
const results = [];
for (const s of todo) {
  console.log(`\n===== ${s.title}（node ${s.script}）=====`);
  const t0 = Date.now();
  const r = spawnSync(process.execPath, [path.join(__dirname, s.script)], { cwd: __dirname, stdio: "inherit" });
  results.push({ ...s, ok: !r.error && r.status === 0, seconds: Math.round((Date.now() - t0) / 1000) });
}
console.log("\n===== 汇总 =====");
for (const r of results) console.log(`${r.ok ? "通过" : "没过"}　${r.title}　${r.seconds} 秒`);
for (const s of SUITES) if (!todo.some(t => t.id === s.id)) console.log(`没跑　${s.title}（它管的文件没有改动）`);
process.exit(results.every(r => r.ok) ? 0 : 1);
