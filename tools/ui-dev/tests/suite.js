// 测试清单、CI 分片和本机调度。分片号从 1 起，和本机并行路数互相独立。
"use strict";
const os = require("node:os");
const path = require("node:path");
const { fork } = require("node:child_process");

function parseArgs(args) {
  const flags = new Map(), filters = [];
  for (const arg of args) {
    if (!arg.startsWith("--")) {
      filters.push(arg);
      continue;
    }
    const m = arg.match(/^--(jobs|part|report)=(.+)$/);
    if (!m || flags.has(m[1])) throw new Error("未知或重复的参数：" + arg + "（例如 --jobs=2）");
    flags.set(m[1], m[2]);
  }
  if (filters.length > 1) throw new Error("只能给一个正则");
  const jobs = flags.has("jobs") ? Number(flags.get("jobs")) : Math.max(1, Math.min(4, Math.floor(os.availableParallelism() / 2)));
  if (!Number.isSafeInteger(jobs) || jobs < 1) throw new Error("--jobs 要给正整数");
  const part = flags.get("part") || null;
  if (part) {
    const [k, n] = part.split("/").map(Number);
    if (!/^[1-9]\d*\/[1-9]\d*$/.test(part) || !Number.isSafeInteger(n) || k > n)
      throw new Error("分片号应在 1 到总片数之间，例如 --part=1/3");
  }
  return { pattern: new RegExp(filters[0] || ""), jobs, part, report: flags.get("report") };
}

function selectCases(all, pattern, part) {
  const selected = all.filter(c => pattern.test(c.full));
  if (!selected.length) throw new Error("没有名字匹配的用例");
  if (new Set(selected.map(c => c.full)).size !== selected.length) throw new Error("用例全名重复");
  if (!part) return selected;
  const [k, n] = part.split("/").map(Number);
  if (n > selected.length) throw new Error("分片数超过用例数");
  return selected.filter((_, i) => i % n === k - 1);
}

// 每路同时只交付一条，收到它的结果才派下一条。进程中途退出时保留缺报记录，不把失败用例悄悄分给另一路重跑。
async function runParallel(cases, jobs, record, spawn = () => fork(path.join(__dirname, "worker.js"))) {
  let next = 0;
  const errors = [];
  function lane(index) {
    return new Promise(resolve => {
      const child = spawn();
      let pending = null, stopped = false;
      const fail = reason => errors.push(`第 ${index} 路异常：${reason}`);
      child.on("error", e => fail(e.message));
      child.on("close", (code, signal) => {
        if (!stopped || code !== 0) fail(signal || "退出码 " + code);
        resolve();
      });
      function assign() {
        pending = cases[next++];
        if (!pending) stopped = true;
        child.send(pending || "stop");
      }
      child.on("message", result => {
        if (!pending || result?.name !== pending.full || typeof result.ok !== "boolean") {
          fail("结果与派发的用例不匹配");
          if (child.connected) child.disconnect();
          return;
        }
        record(result);
        assign();
      });
      assign();
    });
  }
  await Promise.all(Array.from({ length: jobs }, (_, i) => lane(i + 1)));
  return errors;
}

module.exports = { parseArgs, selectCases, runParallel };
