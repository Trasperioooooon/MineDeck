"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { execFileSync, spawnSync } = require("node:child_process");
const test = require("node:test");
const { changedFiles, select } = require("../../changed");

const ui = "internal/web/ui/", tests = "tools/ui-dev/tests/";
const groups = new Map([
  ["news", ""], ["news-links", ""], ["narrow-news", ""], ["page-leave", 't.open("#/news")'],
  ["new", ""], ["import", ""], ["clientpack", 't.open("#/import/modpack")'], ["wizard-moved", ""],
  ["settings-ai-about", ""], ["narrow-settings-b", ""], ["test.v2", ""],
]);

test("页面改动包含窄屏和跨页用例，并与改动的测试文件取并集，组名按字面精确匹配", () => {
  const plan = select([ui + "js/pages/news/model.js", ui + "styles/pages/news.css", tests + "test.v2.test.js"], groups);
  assert.deepEqual(plan.names, ["narrow-news", "news", "news-links", "page-leave", "test.v2"]);
  const filter = new RegExp(plan.pattern);
  for (const name of plan.names) assert.match(name + " · 示例", filter);
  for (const name of ["new", "testXv2", "other · news", "news-link"]) assert.doesNotMatch(name + " · 示例", filter);
});

test("拆分样式包括所属页面的全部组，共用 new.css 还覆盖导入流程", () => {
  assert.deepEqual(select([ui + "styles/pages/settings-cloud.css"], groups).names, ["narrow-settings-b", "settings-ai-about"]);
  assert.deepEqual(select([ui + "styles/pages/new.css"], groups).names, ["clientpack", "import", "new", "wizard-moved"]);
});

test("未知、共用、已删除或缺少对应组的改动一律全量，无改动报错", () => {
  for (const file of [ui + "js/core/router.js", ui + "js/pages/unknown/index.js", ui + "js/pages/task/index.js",
    tests + "deleted.test.js", tests + "helpers.js", "tools/ui-dev/server.js", ".github/workflows/ui.yml"]) {
    assert.equal(select([tests + "news.test.js", file], groups).all, true, file);
  }
  assert.throws(() => select([], groups), /未发现界面改动/);
});

test("对临时仓库读取暂存、未暂存和未跟踪文件，重命名保留两端，预览不执行，运行透传失败", t => {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "ui-changed-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const git = (...args) => execFileSync("git", args, { cwd: root });
  const dev = path.join(root, "tools/ui-dev");
  fs.mkdirSync(path.join(dev, "tests"), { recursive: true });
  fs.copyFileSync(require.resolve("../../changed"), path.join(dev, "changed.js"));
  fs.writeFileSync(path.join(dev, "tests/run.js"), "process.exitCode = 9;");
  for (const name of ["home", "news"]) fs.writeFileSync(path.join(dev, "tests", name + ".test.js"), "");
  git("init", "-q");
  git("add", ".");
  git("-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture");
  const cli = (...args) => spawnSync(process.execPath, ["changed.js", ...args], { cwd: dev, encoding: "utf8" });
  assert.equal(cli().status, 2);
  fs.writeFileSync(path.join(root, tests + "news.test.js"), "// changed");
  assert.equal(cli("--list").status, 0);
  assert.match(cli("--list").stdout, /news/);
  assert.equal(cli("--base=HEAD", "--jobs=2").status, 9);
  assert.equal(cli("--jobs", "2").status, 2);
  git("mv", tests + "home.test.js", tests + "next.test.js");
  fs.writeFileSync(path.join(root, tests + "新增 用例.test.js"), "");
  fs.writeFileSync(path.join(root, "readme.md"), "");
  assert.deepEqual(changedFiles(root, "HEAD").sort(), ["home", "news", "next", "新增 用例"].map(n => tests + n + ".test.js"));
  assert.match(cli("--list").stdout, /全量/);
});
