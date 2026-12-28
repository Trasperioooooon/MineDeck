"use strict";

const names = ["解析版本信息", "准备 Java 运行时", "下载服务端核心", "安装服务端", "写入配置文件", "生成启动脚本"];
const ids = ["resolveVersion", "prepareJava", "downloadCore", "installCore", "writeConfig", "writeScripts"];
function scene(name, changes, ready = ".tk-cn") {
  const task = {
    id: "progress", inst: "Vanilla", title: "创建服务器 Vanilla", kind: "", core: "vanilla", mc: "1.21.4",
    steps: names.map((label, i) => ({ stepId: ids[i], name: label, status: i < 2 ? "done" : i === 2 ? "running" : "pending" })),
    log: ["server.jar"], ...changes,
  };
  return { name, hash: "#/task/progress", state: { stage3: { tasks: { progress: task } } },
    ready, root: ".tk-page", tables: ["进度", "安装与下载"] };
}
const downloading = { label: "下载 server.jar", progress: { kind: "download", itemId: "server.jar" }, done: 2, total: 3, canCancel: true };
const finished = { ended: true, steps: names.map((label, i) => ({ stepId: ids[i], name: label, status: i === 3 ? "skipped" : "done" })) };
module.exports = [
  scene("download", downloading),
  scene("long", { ...downloading, inst: "Vanilla".repeat(12) }),
  scene("configure", { steps: names.map((label, i) => ({ stepId: ids[i], name: label,
    status: i < 4 ? "done" : i === 4 ? "running" : "pending" })) }),
  scene("cancel", { ...downloading, cancelling: true }),
  scene("cancelled", { ended: true, cancelled: true }),
  scene("failed", { ended: true, error: "timeout", canRetry: true, cleanupFailed: true }),
  scene("done", finished),
  scene("warning", { ...finished, warnings: [{ kind: "tunnel-create", title: "穿透隧道已在平台上建好" }] }),
  { name: "missing", hash: "#/task/missing", root: ".tk-gone", ready: ".tk-gone", tables: ["进度"],
    async before(t) { t.allowStatus(404); } },
];
