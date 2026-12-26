"use strict";
const { test } = require("node:test");
const assert = require("node:assert/strict");
const { EventEmitter } = require("node:events");
const { parseArgs, selectCases, runParallel } = require("../suite");

const cases = Array.from({ length: 17 }, (_, i) => ({ full: "group · 用例 " + i }));

test("分片与本机并行数无关，筛选以后每条恰好出现一次", () => {
  for (const filter of ["", "^group · 用例 1"]) {
    const whole = selectCases(cases, new RegExp(filter));
    for (const n of [1, 2, 3, 5]) {
      const groups = Array.from({ length: n }, (_, i) => {
        const { pattern, part } = parseArgs([filter, "--part=" + (i + 1) + "/" + n, "--jobs=" + (i + 1)]);
        return selectCases(cases, pattern, part);
      });
      assert.deepEqual(groups.flat().map(c => c.full).sort(), whole.map(c => c.full).sort());
    }
  }
});

test("参数和筛选有误时不能少跑或空跑后通过", () => {
  for (const arg of ["--jobs", "--jobs=0", "--jobs=1.5", "--part=2/1", "--part=0/3", "--part=1/0", "--part=1", "--shard=0/3", "--report="]) {
    assert.throws(() => parseArgs([arg]), arg);
  }
  assert.throws(() => parseArgs(["--jobs=1", "--jobs=2"]));
  assert.throws(() => parseArgs(["a", "b"]));
  assert.throws(() => selectCases(cases, /不存在/));
  assert.throws(() => selectCases(cases, /./, "1/18"));
  assert.throws(() => selectCases([cases[0], cases[0]], /./));
});

// 手动交回结果控制顺序，不依赖机器速度。模拟 IPC 的 send、message、close。
function worker(dispatch) {
  const child = new EventEmitter();
  child.connected = true;
  child.disconnect = () => { child.connected = false; child.emit("close", 0); };
  child.send = task => queueMicrotask(() => task === "stop" ? child.disconnect() : dispatch(task, child));
  return child;
}
const done = (child, task, ok = true) => child.emit("message", { name: task.full, ok });

test("一路忙时另一路取走余下任务，失败结果不重试，不丢不重", async () => {
  const seen = [];
  let finishSlow;
  const errors = await runParallel(cases, 2, r => seen.push(r), () => worker((task, child) => {
    if (task === cases[0]) { finishSlow = () => done(child, task); return; }
    done(child, task, task !== cases[1]);
    if (task === cases.at(-1)) finishSlow();
  }));
  assert.deepEqual(errors, []);
  assert.deepEqual(seen.map(r => r.name), [...cases.slice(1), cases[0]].map(c => c.full));
  assert.deepEqual(seen.filter(r => !r.ok).map(r => r.name), [cases[1].full]);
});

test("途中退出（含退出码 0）、异常终止和错报结果都要失败", async () => {
  for (const fail of [
    c => c.emit("close", 0), c => c.emit("close", 1), c => c.emit("close", null, "SIGTERM"),
    c => c.emit("message", { name: "其他用例", ok: true }),
  ]) {
    const seen = [];
    const errors = await runParallel(cases, 2, r => seen.push(r), () => worker((task, c) => {
      if (task === cases[0]) fail(c);
      else done(c, task);
    }));
    assert.ok(errors.length);
    assert.deepEqual(seen.map(r => r.name), cases.slice(1).map(c => c.full));
  }
});
