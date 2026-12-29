"use strict";
const { execFileSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");
const os = require("node:os");
const { isDeepStrictEqual } = require("node:util");
const { launch } = require("../browser");
const { scenes, widths, visit, snapshot } = require("./index");

function extract(rev, dir) {
  if (rev === ".") return path.resolve(__dirname, "../../../internal/web/ui");
  const commit = execFileSync("git", ["rev-parse", "--verify", "--end-of-options", rev + "^{commit}"], { encoding: "utf8" }).trim();
  fs.mkdirSync(dir);
  const archive = path.join(dir, "ui.tar");
  execFileSync("git", ["archive", "-o", archive, commit, "internal/web/ui"], { cwd: path.resolve(__dirname, "../../..") });
  execFileSync("tar", ["-xf", archive, "-C", dir]);
  return path.join(dir, "internal/web/ui");
}

function differences(before, after) {
  const diff = [];
  for (const key of Object.keys(before)) {
    const a = before[key], b = after[key];
    for (let i = 0; i < Math.max(a.length, b.length); i++) {
      if (!isDeepStrictEqual(a[i], b[i])) diff.push({ field: key, index: i, before: a[i], after: b[i] });
    }
  }
  return diff;
}

async function run([base, head, pattern, sizes]) {
  if (!base || !head) throw new Error("node scenes/compare.js <基准提交> <对照提交或 .> [场景正则] [宽度,宽度]");
  const list = scenes(pattern);
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "ui-scenes-"));
  let browser;
  try {
    const dirs = [extract(base, path.join(tmp, "base")), extract(head, path.join(tmp, "head"))];
    browser = await launch();
    for (const scene of list) {
      for (const width of sizes ? sizes.split(",").map(Number) : widths) {
        const shots = [];
        for (const ui of dirs) shots.push(await visit(browser, scene, { ui, width }, p => snapshot(p, scene)));
        const diff = differences(...shots);
        if (diff.length) process.exitCode = 1;
        console.log(JSON.stringify({ scene: scene.id, width, diff }));
      }
    }
  } finally {
    await browser?.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}

module.exports = { differences };
if (require.main === module) run(process.argv.slice(2)).catch(e => { console.error(e); process.exitCode = 2; });
