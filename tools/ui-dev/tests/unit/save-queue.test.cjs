// 即时保存的开关共用的保存队列（internal/web/ui/js/lib/save-queue.js）：不起浏览器，逐步核对显示的值和发出去的保存。
"use strict";
const { test } = require("node:test");
const assert = require("node:assert/strict");

// 值有两个键，一次操作改其中的几个。save 和 after 都停着，由用例逐个放行（done、fail），并等后面的步骤走完。
// log：sent 是依次发出去的保存和收尾，before 是每次保存拿到的「这次以前的值」，painted 是重画了几次。on 里的回调在记完以后调，用来抛错
async function queue(on = {}) {
  const { saveQueue } = await import("../../../../internal/web/ui/js/lib/save-queue.js");
  const log = { sent: [], before: [], errors: [], painted: 0 }, waiting = [];
  const stop = what => { log.sent.push(what); return new Promise((ok, no) => waiting.push({ ok, no })); };
  const next = async act => { act(waiting.shift()); await new Promise(setImmediate); };
  const q = saveQueue({
    saved: { a: false, b: false },
    merge: (now, op) => ({ ...now, ...op }),
    save: (op, before) => { log.before.push(before); return stop(op); },
    paint: () => { log.painted++; on.paint?.(); },
    fail: e => { log.errors.push(e.message); on.fail?.(); },
    after: () => stop("after"),
  });
  return { q, log, done: v => next(w => w.ok(v)), fail: why => next(w => w.no(new Error(why))) };
}

test("保存途中的操作按先后逐次保存，显示已保存的值加上尚未存完的操作；每次操作、每次存完各重画一次", async () => {
  const { q, log, done } = await queue();
  for (const op of [{ a: true }, { b: true }, { a: false }]) q.add(op);
  assert.deepEqual([q.value, log.sent, log.painted], [{ a: false, b: true }, [{ a: true }], 3]);
  await done();
  assert.deepEqual([q.value, log.sent, log.painted], [{ a: false, b: true }, [{ a: true }, { b: true }], 4]);
  await done();
  await done();
  assert.deepEqual([q.value, log.sent, log.painted], [{ a: false, b: true }, [{ a: true }, { b: true }, { a: false }, "after"], 6]);
  assert.deepEqual(log.before, [{ a: false, b: false }, { a: true, b: false }, { a: true, b: true }]);
});

test("都存完、收尾也结束以后再操作，照样能存", async () => {
  const { q, log, done } = await queue();
  q.add({ a: true });
  await done();
  await done();
  assert.deepEqual(log.sent, [{ a: true }, "after"]);
  q.add({ b: true });
  assert.deepEqual([q.value, log.sent], [{ a: true, b: true }, [{ a: true }, "after", { b: true }]]);
  await done();
  await done();
  assert.deepEqual([q.value, log.sent.length], [{ a: true, b: true }, 4]);
});

test("没存成的自行退回，排在后面的照样存；save 有返回值时以它为准", async () => {
  const { q, log, done, fail } = await queue();
  q.add({ a: true });
  q.add({ b: true });
  await fail("写入失败");
  assert.deepEqual([q.value, log.errors, log.sent], [{ a: false, b: true }, ["写入失败"], [{ a: true }, { b: true }]]);
  await done({ a: true, b: true });
  await done();
  assert.deepEqual([q.value, log.errors.length], [{ a: true, b: true }, 1]);
});

test("从后端读到的值：还有没存完的操作时不采用，收尾时和都存完以后采用；收尾时的操作接着存", async () => {
  const { q, log, done } = await queue();
  q.add({ a: true });
  q.sync({ a: false, b: true });
  await done();
  assert.deepEqual([q.value, log.sent], [{ a: true, b: false }, [{ a: true }, "after"]]);
  q.sync({ a: true, b: true });
  assert.deepEqual(q.value, { a: true, b: true });
  q.add({ b: false });
  assert.deepEqual([q.value, log.sent.length], [{ a: true, b: false }, 2]);
  await done();
  assert.deepEqual(log.sent, [{ a: true }, "after", { b: false }]);
  await done();
  await done();
  q.sync({ a: false, b: false });
  assert.deepEqual(q.value, { a: false, b: false });
});

test("paint、fail、after 出错都不打断队列，排着的接着存；错误异步再抛出去", async t => {
  const rethrown = [];
  t.mock.method(globalThis, "setTimeout", fn => { try { fn(); } catch (e) { rethrown.push(e.message); } });
  const { q, log, done, fail } = await queue({ paint: () => { throw new Error("重画出错"); }, fail: () => { throw new Error("提示出错"); } });
  q.add({ a: true });
  q.add({ b: true });
  assert.deepEqual([q.value, log.sent, rethrown], [{ a: true, b: true }, [{ a: true }], ["重画出错", "重画出错"]]);
  await fail("写入失败");
  assert.deepEqual([q.value, log.sent, rethrown.slice(2)], [{ a: false, b: true }, [{ a: true }, { b: true }], ["重画出错", "提示出错"]]);
  await done();
  q.add({ a: true }); // 收尾还没落定时操作，收尾随后失败
  await fail("收尾出错");
  assert.deepEqual([q.value, log.sent], [{ a: true, b: true }, [{ a: true }, { b: true }, "after", { a: true }]]);
  assert.ok(rethrown.includes("收尾出错"));
  await done();
  await done();
  q.add({ b: false });
  await done();
  await done();
  assert.deepEqual([q.value, log.sent.slice(-2)], [{ a: true, b: false }, [{ b: false }, "after"]]);
});
