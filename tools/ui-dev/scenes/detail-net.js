"use strict";

// 共用面板由 network 场景检查。这里覆盖详情页提供的卡片、状态、操作与隧道读取错误。
const name = "Demo";
const instances = [{ name, status: "running", core: "vanilla", kind: "game", port: 25565, mc: "1.21.4" }];
const base = { hash: "#/inst/Demo/net", root: ".nt-bound", ready: ".nt-bound .nt-card" };
const game = { id: "game", name: "game", platformName: "Alpha", provider: "openfrp", purpose: "game", proxyId: "42",
  nodeId: 12345, nodeName: "East", boundInstance: name, running: true, online: true, autoStart: true,
  publicAddr: "play.example.invalid:23456" };
const state = { instances, tunnels: [game], accounts: { openfrp: { state: "connected" }, natfrp: { state: "connected" } } };
const custom = { id: "self", name: "self", provider: "custom", purpose: "game", boundInstance: name, running: true,
  localPort: 25565, remotePort: 25565, autoStart: true, online: true, publicAddr: "game.example.invalid:25565" };
const frps = { instances, stage3: { frps: { addr: "game.example.invalid", port: 7000, tokenSet: true } }, tunnels: [custom] };
const error = {
  ...base, name: "unavailable", root: ".nt-err-state", ready: ".nt-err-state .k-state",
  state, before: t => t.allowStatus(503),
  options: { setup: ctx => ctx.route("**/api/tunnels", r => r.fulfill({ status: 503, json: {
    ok: false, error: "当前仅允许本机访问", errorMsg: { id: "request.server.localOnly" }, safeSummary: true,
  } })) },
};
module.exports = [
  { ...base, name: "bound", state },
  { ...base, name: "sakura", state: { ...state, tunnels: [{ ...game, provider: "natfrp", running: false, online: false }] } },
  { ...base, name: "remote", state: { ...state, local: false } },
  { ...base, name: "disconnected", state: { ...state, accounts: { openfrp: { state: "none" } } } },
  { ...base, name: "connecting", state: { ...state, tunnels: [{ ...game, online: false, publicAddr: "" }] } },
  { ...base, name: "legacy-error", state: { ...state, tunnels: [{ ...game, running: false, online: false, lastError: "旧版隧道原因" }] },
    allow: [{ selector: ".nt-err-txt", reason: "旧隧道只给出原始错误字符串，保留原文及同文的悬停。" }] },
  { ...base, name: "more", state, root: ".k-menu", async act(page) {
    await page.click(".nt-card-acts .k-btn-ico");
    await page.waitForSelector(".k-menu");
  } },
  ...[false, true].map(legacyMove => ({
    ...base, name: legacyMove ? "moved-legacy" : "moved", root: ".nt-warn-bar",
    state: { ...state, stage4: { active: true, warnOldPlatformKept: true, legacyMove } },
    async act(page) {
      await page.click(".nt-card-acts .k-btn");
      await page.locator(".np-nd[data-node]:not([aria-disabled=true])").first().click();
      await page.click(".nt-act-btn");
      await page.waitForSelector(".nt-warn-bar");
    },
  })),
  { ...base, name: "custom", state: frps, root: ".nt-frps-extra", ready: ".nt-frps-meta" },
  { ...base, name: "standalone", state: { ...frps, tunnels: [{ ...custom, serverAddr: "self.example.invalid", serverPort: 7000 }] },
    root: ".nt-frps-extra", ready: ".nt-legacy-frps" },
  { ...base, name: "disable", state: frps, root: ".np-frps-foot", ready: ".nt-frps-meta", async act(page) {
    await page.click(".np-frpp .k-sw");
  } },
  { ...base, name: "new", state: { ...frps, tunnels: [] }, root: ".nt-frps-meta", ready: ".nt-frps-meta" },
  error,
  { ...error, name: "retry", root: ".nt-bound", async act(page) {
    await page.context().unroute("**/api/tunnels");
    await page.click(".nt-err-state .k-state-acts .k-btn");
    await page.waitForSelector(".nt-bound");
  } },
];
