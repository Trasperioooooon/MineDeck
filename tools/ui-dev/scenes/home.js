"use strict";

const home = { hash: "#/", root: ".hm-page" };
const instances = ["running", "starting", "stopped", "stopped"].map((status, i) => ({
  name: "Vanilla " + (i + 1), core: "vanilla", kind: "game", mc: "1.21.4",
  port: 25565 + i, status, onlineCount: i ? 0 : 12, maxPlayers: 20, uptimeSec: 123,
  startStep: "world", createdAt: "2026-05-01", lastStartedAt: "2026-05-30",
}));
const state = { instances, tunnels: [] };
const cards = { ...home, ready: ".hm-lc", state };
const failure = {
  ...home, state, before: t => t.allowStatus(403), ready: ".hm-err",
  options: { setup: ctx => ctx.route("**/api/instances", r => r.fulfill({ status: 403, json: {
    ok: false, error: "当前仅允许本机访问", errorMsg: { id: "request.server.localOnly" }, safeSummary: true,
  } }), { times: 1 }) },
};
const task = {
  title: "创建服务器 Alpha（vanilla 1.21.4）", titleMsg: { id: "install.title", args: { name: "Alpha", core: "vanilla", version: "1.21.4" } },
  label: "", ended: true,
};
const tasks = [
  { ...task, id: "done" }, { ...task, id: "cancelled", cancelled: true },
  { ...task, id: "warning", warnings: [{ kind: "tunnel" }] }, { ...task, id: "failed", error: "failure" },
  { ...task, id: "cancel", cancelling: true, ended: false },
  { ...task, id: "label", ended: false, label: "下载 Java 21", labelMsg: { id: "install.javaProgress", args: { major: "21" } } },
  { ...task, id: "step", ended: false, steps: [{ name: "生成启动脚本", status: "running", nameMsg: { id: "install.scripts" } }] },
];
const panel = { ...home, ready: ".hm-ntc", root: ".hm-npanel", async act(page) {
  await page.click(".hm-ntc");
  await page.waitForSelector(".hm-npanel");
} };
const creatingLeftovers = [true, false].map((hasWorld, i) => ({ id: "0/demo" + i, name: "demo" + i, root: "servers", hasWorld }));

module.exports = [
  { ...home, name: "loading", state: { ...state, holdReq: [{ method: "GET", path: "/api/instances" }] }, ready: ".hm-skel" },
  { ...failure, name: "failure" },
  { ...failure, name: "retry", async act(page) {
    await page.click(".hm-err .k-state-acts .k-btn");
    await page.waitForSelector(".hm-lc");
  } },
  { ...home, name: "empty", state: { empty: true }, ready: ".hm-hero" },
  { ...cards, name: "cards" },
  { ...cards, name: "search", async act(page) {
    await page.fill(".hm-find-in", "zzz");
    await page.waitForSelector(".hm-no-match");
  } },
  { ...cards, name: "favorites", async act(page) {
    await page.click(".hm-pin");
    await page.click('.hm-sec [data-value="pin"]');
  } },
  { ...cards, name: "broken", state: { ...state,
    brokenInstances: [{ id: "broken", folder: "demo", reason: "没有权限读取设置文件", reasonMsg: { id: "card.config.permission" } }],
    instances: [{ ...instances[2], javaMissing: true, lastStartError: "端口 25567 已被其他程序占用，请更换端口或关闭占用该端口的程序",
      lastStartErrorMsg: { id: "start.port.occupied", args: { port: "25567" } } }],
  }, ready: ".hm-rc.is-broken" },
  { ...cards, name: "long", state: { ...state,
    instances: instances.map((s, i) => i === 1 || i === 3 ? { ...s, name: "Vanilla".repeat(8) + i } : s),
  } },
  { ...cards, name: "stop", root: ".k-dlg", async act(page) {
    await page.click(".hm-lc .k-btn-sdg");
    await page.waitForSelector(".k-dlg");
  } },
  { ...cards, name: "remote", state: { ...state, local: false }, root: ".k-menu", async act(page) {
    await page.click(".hm-more");
    await page.waitForSelector(".k-menu");
  } },
  { ...cards, name: "pill", state: { ...state, taskList: tasks } },
  { ...panel, name: "tasks", state: { ...state, taskList: tasks }, async act(page) {
    await panel.act(page);
    await page.click(".hm-nfold");
    await page.waitForSelector(".hm-nrow.is-folded");
  } },
  { ...panel, name: "settings", state: { ...state, configBroken: { kept: true, keptAs: "config.json.broken-20261206-153012" },
    duplicateDirs: [{ dir: "new", name: "Alpha", keptDir: "old" }], unseenAuthAlerts: 2, creatingLeftovers } },
  { ...panel, name: "overwrite", state: { empty: true, configBroken: { kept: false } } },
  ...creatingLeftovers.map(({ hasWorld }, i) => ({ ...panel, name: hasWorld ? "world" : "folder", root: ".k-dlg",
    state: { ...state, creatingLeftovers }, async act(page) {
      await panel.act(page);
      await page.locator(".hm-ndel").nth(i).click();
      await page.waitForSelector(".k-dlg");
    } })),
  { ...panel, name: "legacy", state: { ...state, taskList: [{ id: "old", title: "旧任务", label: "旧步骤", ended: false }] },
    allow: [
      { selector: '[data-task-id="old"] .hm-nrow-t', reason: "旧后端只有任务标题原文，含同文的悬停提示。" },
      { selector: '[data-task-id="old"] .hm-nrow-s', attr: "text", reason: "旧后端没有 labelMsg，保留进度标签原文。" },
    ] },
];
