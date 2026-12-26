// 开发时按改动筛选，CI 和发版直接用 tests/run.js 跑全量。
"use strict";
const fs = require("node:fs");
const path = require("node:path");
const { execFileSync, spawnSync } = require("node:child_process");

function changedFiles(root, base) {
  const git = (...args) => execFileSync("git", args, { cwd: root, encoding: "utf8" });
  const rev = git("rev-parse", "--verify", "--end-of-options", base + "^{commit}").trim();
  const scope = ["--", "internal/web/ui", "tools/ui-dev", ".github/workflows/ui.yml"];
  // 直接比较基准和工作区。重命名按删除和新增分别处理，避免漏掉原页面。
  const diff = git("diff", "--name-only", "-z", "--no-renames", rev, ...scope);
  const untracked = git("ls-files", "--others", "--exclude-standard", "-z", ...scope);
  return (diff + untracked).split("\0").filter(Boolean);
}

// 页面同名组、窄屏组、直接访问页面地址的组自动加入。这里补上通过操作进入的页面、
// 使用旧地址的用例和跨页面回归。new.css 也由导入页加载。
const extra = {
  home: ["wizard-moved", "linux", "narrow-shell", "cloud-shell"],
  new: ["import", "wizard-moved", "shell"],
  import: ["new", "wizard-moved", "narrow-new", "shell"],
  inst: ["voice-setup", "cases", "save-race", "startup-auto", "shell"],
  news: ["shell-dock", "narrow-shell"],
  settings: ["cloud-shell", "defender", "save-race", "startup-auto", "cases", "shell"],
  task: ["narrow-task-toolbox", "wizard-moved", "inst-net"],
  toolbox: ["narrow-task-toolbox", "app-moved", "shell"],
  welcome: ["cloud-shell", "app-moved", "narrow-task-toolbox"],
};

function select(files, groups) {
  if (!files.length) throw new Error("未发现界面改动，未执行测试。已提交的改动请用 --base=基准提交 或直接运行 npm test。");
  const picked = new Set(), pages = new Set();
  for (const file of files) {
    const test = /^tools\/ui-dev\/tests\/([^/]+)\.test\.js$/.exec(file);
    if (test && groups.has(test[1])) {
      picked.add(test[1]);
      continue;
    }
    const js = /^internal\/web\/ui\/js\/pages\/([^/]+)\/.+\.js$/.exec(file);
    const css = /^internal\/web\/ui\/styles\/pages\/([a-z]+)(?:-[a-z-]+)?\.css$/.exec(file);
    const page = (js || css)?.[1];
    // 共用代码、未知页面、运行器、删除用例等都走全量。
    if (!Object.hasOwn(extra, page)) return { all: true, reason: file };
    pages.add(page);
    if (css && page === "new") pages.add("import");
  }
  for (const page of pages) {
    const route = page === "home" ? /#\/["'\x60]|\.hm-|t\.open\(\)/ : new RegExp("#/" + page + "\\b");
    const direct = new RegExp("^(?:narrow-)?" + page + "(?:-|$)");
    if (![...groups.keys()].some(name => direct.test(name))) return { all: true, reason: page + " 未匹配到页面用例" };
    for (const [name, source] of groups) {
      if (direct.test(name) || extra[page].includes(name) || route.test(source)) picked.add(name);
    }
  }
  const names = [...picked].sort();
  const quoted = names.map(n => n.replace(/[.*+?^$()|[\]{}\\]/g, "\\$&"));
  return { all: false, names, pattern: "^(?:" + quoted.join("|") + ") · " };
}

function main(args) {
  let base = "HEAD", jobs = "", list = false;
  for (const arg of args) {
    if (arg === "--list") list = true;
    else if (/^--base=.+$/.test(arg)) base = arg.slice(7);
    else if (/^--jobs=[1-9]\d*$/.test(arg)) jobs = arg;
    else throw new Error("用法：node changed.js [--base=基准提交] [--jobs=N] [--list]");
  }
  const files = changedFiles(path.resolve(__dirname, "../.."), base);
  const dir = path.join(__dirname, "tests");
  const groups = new Map(fs.readdirSync(dir).filter(f => f.endsWith(".test.js")).map(f =>
    [f.slice(0, -".test.js".length), fs.readFileSync(path.join(dir, f), "utf8")]));
  const plan = select(files, groups);
  console.log(plan.all ? "界面全量，触发原因：" + plan.reason : "开发自测（部分用例）：" + plan.names.join("、"));
  if (list) return;
  const run = spawnSync(process.execPath, ["tests/run.js", plan.pattern, jobs].filter(Boolean), {
    cwd: __dirname, stdio: "inherit",
  });
  if (run.error) throw run.error;
  process.exitCode = run.status ?? 1;
}

if (require.main === module) {
  try { main(process.argv.slice(2)); }
  catch (e) { console.error(e.message); process.exitCode = 2; }
}
module.exports = { changedFiles, select };
