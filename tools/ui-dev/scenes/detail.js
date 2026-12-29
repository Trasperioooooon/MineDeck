"use strict";

const inst = "Demo";
const server = {
  name: inst, status: "running", core: "vanilla", kind: "game", port: 25565, mc: "1.21.4",
  maxPlayers: 20, onlineCount: 1, uptimeSec: 130, lastStartedAt: "2026-06-01T09:00:00Z",
};
const detail = {
  hash: "#/inst/Demo/console", ready: ".in-out .in-ln", root: ".in-page",
  state: { tunnels: [], instances: [server], stage4: { consoleLines: { Demo: ["Server ready"] } } },
};
function page(name, changes, tab = "console") {
  const instance = { ...server, ...changes };
  return { ...detail, name, hash: "#/inst/" + encodeURIComponent(instance.name) + "/" + tab,
    state: { ...detail.state, instances: [instance], stage4: { consoleLines: { [instance.name]: ["Server ready"] } } } };
}
const stopped = { status: "stopped", onlineCount: 0, totalUptimeSec: 7200 };
const failed = { ...stopped, lastStartError: "端口 25565 已被其他程序占用，请更换端口或关闭占用该端口的程序",
  lastStartErrorMsg: { id: "start.port.occupied", args: { port: "25565" } }, startPortBusy: { port: 25565, suggest: 25568 } };
const missingJava = { ...stopped, javaMissing: true };
const failure = {
  ...detail, name: "failure", ready: ".in-err", before: t => t.allowStatus(403),
  options: { setup: ctx => ctx.route("**/api/instances", r => r.fulfill({ status: 403, json: {
    ok: false, error: "当前仅允许本机访问", errorMsg: { id: "request.server.localOnly" }, safeSummary: true,
  } }), { times: 1 }) },
};
async function notice(page) {
  await page.click(".in-ntc-t");
  await page.waitForSelector(".in-ntp");
}

module.exports = [
  { ...detail, name: "loading", state: { ...detail.state, holdReq: ["GET /api/instances"] }, ready: ".in-skel" },
  failure,
  { ...failure, name: "retry", async act(page) {
    await page.click(".in-err .k-state-acts .k-btn");
    await page.waitForSelector(".in-out .in-ln");
  } },
  { ...detail, name: "missing", state: { empty: true }, before: t => t.allowStatus(404), ready: ".k-page-state" },
  { ...detail, name: "running" },
  page("long", { name: "Vanilla".repeat(10) }),
  page("stopped", stopped),
  page("stopping", { status: "stopping" }),
  page("starting", { status: "starting", startStep: "world", uptimeSec: 123 }),
  page("port", failed),
  page("proxy", { ...stopped, core: "velocity", kind: "proxy", connectPort: 0 }),
  { ...page("legacy", { ...stopped, lastStartError: "旧版原因" }), root: ".in-ntp", act: notice,
    allow: [{ selector: ".in-ntp-txt", text: "旧版原因", reason: "旧后端没有 lastStartErrorMsg，按原文显示" }] },
  { ...page("notice", { ...failed, javaMissing: true, javaPath: "runtime/bin/java" }), root: ".in-ntp", act: notice },
  { ...page("missing-java", missingJava), root: ".in-ntp", act: notice },
  { ...detail, name: "menu", state: { ...detail.state, local: false }, root: ".k-menu", async act(page) {
    await page.click(".in-tools .in-rb:not(.is-pin)");
    await page.waitForSelector(".k-menu");
  } },
  { ...detail, name: "stop", root: ".k-dlg", async act(page) {
    await page.click(".in-acts .k-btn-sdg");
    await page.waitForSelector(".k-dlg");
  } },
  { ...page("world", {}, "world/backups"), ready: ".in-sub.is-on", root: ".in-snav" },
  { ...page("settings", {}, "settings/jvm"), ready: ".st-jv-mem", root: ".in-snav" },
  { ...page("ipv6", {}, "net"), ready: ".np-root", root: ".in-head", state: { ...detail.state,
    tunnels: [{ id: "game", name: "game", provider: "custom", boundInstance: inst,
      purpose: "game", running: true, online: true, publicAddr: "[2001:db8:abcd:1234:4567:89ab:cdef:1234]:25565" }],
  } },
];
