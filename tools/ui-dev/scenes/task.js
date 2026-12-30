"use strict";

const names = ["解析版本信息", "准备 Java 运行时", "下载服务端核心", "安装服务端", "写入配置文件", "生成启动脚本"];
const ids = ["resolveVersion", "prepareJava", "downloadCore", "installCore", "writeConfig", "writeScripts"];
const keys = ["resolve", "prepare", "download", "install", "configure", "scripts"];
const steps = (current, state = "running") => names.map((name, i) => ({
  stepId: ids[i], name, nameMsg: { id: "install." + keys[i] }, status: i < current ? "done" : i === current ? state : "pending",
}));
const taskPage = { hash: "#/task/progress", root: ".tk-page" };
function scene(name, changes, ready = ".tk-cn") {
  const inst = changes.inst || "Vanilla";
  const task = {
    id: "progress", inst, title: "创建服务器 " + inst + "（vanilla 1.21.4）", kind: "", core: "vanilla", mc: "1.21.4",
    titleMsg: { id: "install.title", args: { name: inst, core: "vanilla", version: "1.21.4" } },
    steps: steps(2), log: ["Java 就绪: java", "server.jar"],
    logMeta: [{ index: 0, kind: "message", omittedCount: 0, msg: { id: "install.javaReady", args: { javaPath: "java" } } }],
    ...changes,
  };
  return { ...taskPage, name, state: { stage3: { tasks: { progress: task } } }, ready };
}
const downloading = { label: "下载 server.jar", labelMsg: { id: "install.downloading", args: { file: "server.jar" } },
  progress: { kind: "download", itemId: "file.server.jar" }, done: 2, total: 3, canCancel: true };
const finished = { ended: true, result: "Vanilla", steps: steps(6) };
const failed = { ended: true, steps: steps(2, "error"), error: "下载失败", errorMsg: { id: "install.failed" },
  errHint: "请检查网络，或在「设置 → 下载与网络」切换下载源", errHintMsg: { id: "versions.advice" }, canRetry: true,
  log: ["server.jar", "❌ 下载失败"], logMeta: [{ index: 1, kind: "message", omittedCount: 0,
    msg: { id: "install.retry.failure", args: { error: { id: "install.failed" } } } }] };
const connection = {
  ...scene("offline", downloading, ".tk-gone .k-state"), root: ".tk-gone", before: t => t.allowStatus(403),
  options: { setup: ctx => ctx.route("**/api/tasks/progress", r => r.fulfill({ status: 403, json: {
    ok: false, error: "当前仅允许本机访问", errorMsg: { id: "request.server.localOnly" }, safeSummary: true,
  } }), { times: 1 }) },
};
module.exports = [
  { ...taskPage, name: "loading", state: { holdReq: ["GET /api/tasks/progress"] }, ready: ".tk-page .k-skel-wrap" },
  connection,
  { ...connection, name: "retry", root: ".tk-page", async act(page) {
    await page.click(".tk-gone .k-state-acts .k-btn");
    await page.waitForSelector(".tk-cn");
  } },
  scene("download", downloading),
  scene("unknown", { ...downloading, done: 1572864, total: 0 }),
  scene("long", { ...downloading, inst: "Vanilla".repeat(12), done: 2 ** 30, total: 2 ** 31 }),
  scene("configure", { steps: steps(4), log: [], logMeta: [] }),
  scene("cancel", { ...downloading, cancelling: true }),
  { ...scene("confirm", downloading), root: ".k-dlg", async act(page) {
    await page.click("#t-cancel");
    await page.waitForSelector(".k-dlg");
  } },
  scene("cancelled", { ended: true, cancelled: true, steps: steps(2, "cancelled"),
    log: ["已取消，没有创建服务器"], logMeta: [{ index: 0, kind: "message", omittedCount: 0, msg: { id: "install.cancelled" } }] }),
  scene("failed", { ...failed, cleanupFailed: true }),
  { ...scene("draft", failed), options: { setup: ctx => ctx.addInitScript(() => {
    sessionStorage.setItem("md_s3_handoff", JSON.stringify({ drafts: { progress: { route: "/new", flow: "new", state: {}, ts: Date.now() } } }));
  }) } },
  scene("switch", { ...downloading, netSwitch: { host: "mirror", from: "upstream", ago: 1 } }, ".tk-slow"),
  ...["mirror", ""].map(host => scene(host ? "retry-host" : "retry-empty", { ...downloading,
    net: { count: 2, host, what: "下载失败", whatMsg: { id: "install.failed" }, ago: 1 } }, ".tk-slow")),
  scene("done", finished),
  scene("warning", { ...finished, warnings: [{
    kind: "tunnel-create", title: "内网穿透隧道未完成配置", titleMsg: { id: "install.extra.incomplete" },
    note: "节点已满载，暂无法创建隧道。服务器已正常创建，可稍后到「联机」重新配置。",
    noteMsg: { id: "install.extra.incompleteHelp", args: { error: { id: "network.block.full" } } },
  }] }, ".tk-wt"),
  { ...scene("legacy", { title: "创建服务器 Vanilla", titleMsg: undefined, steps: [{ name: "旧步骤", status: "running" }],
    label: "旧进度", log: ["第三方输出"], logMeta: undefined }),
    allow: [
      { selector: ".tk-step", attr: "text", reason: "旧任务没有步骤消息。" },
      { selector: ".tk-lbl", attr: "text", reason: "旧任务没有进度标签消息。" },
      { selector: "#t-log > :first-child", attr: "text", reason: "第三方进程的原始输出。" },
    ] },
  { name: "missing", hash: "#/task/missing", root: ".tk-gone", ready: ".tk-gone", before: t => t.allowStatus(404) },
];
