"use strict";

const name = "Demo";
const first = { name, core: "vanilla", kind: "game", mc: "1.21.4", status: "running", port: 25565, onlineCount: 1, maxPlayers: 20, uptimeSec: 85 };
const closed = { line: "[MineDeck] 服务器已正常关闭", msg: { id: "start.closed" } };
const trace = ["IllegalStateException", "\tat game.A", "\tat game.B", "Caused by: server", "\t... 2 more"];
const raw = [...trace, closed, "Server ready"];
const port = {
  rule: "port-in-use", severity: "error", title: "端口被占", titleMsg: { id: "diagnostic.port.busy" },
  summary: "端口 25565 已被占用，服务器无法绑定（可能存在未关闭的残留进程、端口重复或被其他程序占用）",
  summaryMsg: { id: "diagnostic.port.occupied", args: { port: "25565" } },
  details: ["server-port=25565", "排查并关闭占用该端口的程序"], detailsMsg: [null, { id: "diagnostic.port.close" }],
  fixes: ["排查并关闭占用该端口的程序", "server.properties", "或在 server.properties 中将 server-port 修改为其他端口（如 25566），好友连接时需同步更换端口"],
  fixesMsg: [{ id: "diagnostic.port.close" }, null, { id: "diagnostic.port.change" }], // 空位夹在中间，下标错开时会显示成后一条
  evidence: ["[server] 端口 25565", "BindException"],
};
const java = {
  rule: "java-broken", severity: "error", javaBroken: { major: 21 },
  title: "Java 无法启动", titleMsg: { id: "diagnostic.java.broken" },
  summary: "MineDeck 下载的 Java 21 无法启动，文件可能被误删或磁盘异常",
  summaryMsg: { id: "diagnostic.java.cannotRun", args: { javaMajor: "21", reason: { id: "diagnostic.java.missing" } } },
  fixes: ["重新下载 Java 21：先下载至临时位置，检查通过后再替换，服务器设置无需修改"],
  fixesMsg: [{ id: "diagnostic.java.redownload", args: { javaMajor: "21" } }],
};
const core = {
  rule: "core-broken", severity: "error", coreBroken: true,
  title: "核心文件缺失或已损坏", titleMsg: { id: "diagnostic.missing" },
  summary: "找不到启动文件 server.jar，核心可能没有装完整，或文件已被删除",
  summaryMsg: { id: "diagnostic.file", args: { file: "server.jar" } },
  fixes: ["重新安装核心：只重新下载并替换核心文件，存档、模组、插件与配置保持不变"],
  fixesMsg: [{ id: "diagnostic.reinstallPlain" }],
};
const warning = { rule: "test", severity: "warn", title: "内存不够", titleMsg: { id: "diagnostic.memory.title" },
  summary: "最大内存设置过高，本机可用内存不足，Java 虚拟机未能启动", summaryMsg: { id: "diagnostic.memory.reserve" },
  fixes: ["将最大内存调低至 2048 MB 左右（当前 4096 MB，本机可用约 3072 MB）"],
  fixesMsg: [{ id: "diagnostic.memory.lower", args: { suggested: 2048, current: 4096, available: 3072 } }] };
function scene(id, { findings = [], lines = raw, status = "running", ...rest } = {}) {
  const state = {
    instances: [{ ...first, status }], tunnels: [],
    stage4: { active: true, consoleLines: { [name]: lines }, diag: { [name]: { findings } } }, ...rest,
  };
  return { name: id, hash: "#/inst/Demo/console", root: ".in-con", state,
    ready: findings.length ? ".in-dgm" : lines.length ? ".in-ln" : ".in-out" };
}
const details = scene("details", { findings: [port, warning] });
const evidence = [{ selector: ".in-dgf pre", attr: "text", reason: "诊断证据保留原始日志。" }];
module.exports = [
  scene("loading", { lines: [], holdReq: ["GET /api/instances/Demo/console", "GET /api/instances/Demo/diag"] }),
  scene("empty", { lines: [], status: "stopped" }),
  scene("replay"),
  { ...scene("filter"), async act(page) {
    await page.fill(".in-cs input", "unmatched");
    await page.waitForSelector(".in-nomatch");
  } },
  { ...scene("font"), root: ".in-cpop", async act(page) {
    await page.click(".in-ctb button");
    await page.waitForSelector(".in-cpop");
  } },
  { ...details, allow: evidence, async act(page) {
    await page.click(".in-dgm");
    await page.waitForSelector(".in-dg.is-open");
  } },
  scene("java", { findings: [java], status: "stopped" }),
  { ...scene("java-failed", { findings: [java], status: "stopped", stage5: { javaRedlFail: {
    error: "暂不支持在 linux/riscv64 平台自动下载便携 Java", errorMsg: { id: "runtime.unsupported", args: { os: "linux", arch: "riscv64" } },
  } } }), root: "#toasts", async act(page) {
    await page.click(".in-dgj");
    await page.waitForSelector(".k-toast.is-err");
  } },
  scene("remote", { findings: [java], local: false, status: "stopped" }),
  scene("core", { findings: [core] }),
  { ...scene("recovered", { cases: { list: { [name]: [{ state: "fixed", fixedAt: "2026-06-01T11:55:00Z", title: "Java", change: "JDK 21" }] } } }),
    ready: ".in-dg[data-case]" },
  { ...scene("previous", { cases: { list: { [name]: [{ state: "open", confirm: true, title: "Java", change: "JDK 21" }] } } }),
    ready: ".in-dg[data-case]" },
  { ...scene("failure", { lines: [] }), before: t => t.allowStatus(503),
    options: { setup: ctx => ctx.route("**/api/instances/Demo/diag", r => r.fulfill({ status: 503, json: { ok: false, error: "offline" } })) } },
  { ...scene("reconnect"), async act(page, t) {
    await t.state({ stage4: { consoleDisconnect: name, consoleLines: { [name]: [closed, "reconnected"] } } });
    await page.waitForSelector('.in-ln:text-is("reconnected")');
  } },
  { ...scene("legacy", { findings: [{ rule: "crash", title: "旧结论", summary: "旧摘要", fixes: ["旧建议"] }], lines: ["用户发言"] }),
    allow: [
      { selector: ".in-dgt", attr: "text", reason: "旧诊断的标题和摘要没有消息编号。" },
      { selector: ".in-dgf", attr: "text", reason: "旧诊断的摘要和建议保留原文。" },
      { selector: ".in-ln", attr: "text", reason: "第三方日志或玩家发言没有 lineMsg。" },
    ] },
];
