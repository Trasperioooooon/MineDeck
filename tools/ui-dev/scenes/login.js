"use strict";
const state = { requireLogin: true, local: false, listenMode: "lan", listenLan: true, lanActive: true, lanSet: true };
const form = { hash: "#/", state, options: { token: null }, ready: ".lg-brand", root: "#dialogs", before: t => t.allowStatus(401) };
module.exports = [
  { ...form, name: "password" },
  { ...form, name: "linux", state: { ...state, platform: "linux", headless: true } },
  { ...form, name: "empty", async act(page) {
    await page.click(".k-dlg-acts .k-btn-pri");
    await page.waitForSelector(".k-field.is-bad");
  } },
  { ...form, name: "incorrect", async act(p) {
    await p.route("**/api/login", r => r.fulfill({ status: 401, json: { ok: false, error: "密码错误", errorMsg: { id: "login.server.incorrect" } } }));
    await p.fill(".k-field-in", "mock");
    await p.click(".k-dlg-acts .k-btn-pri");
    await p.waitForSelector(".k-field.is-bad");
  } },
  { ...form, name: "limited", async act(p, t) {
    t.allowStatus(429);
    await p.route("**/api/login", r => r.fulfill({ status: 429, headers: { "Retry-After": "12" }, json: { ok: false } }));
    await p.fill(".k-field-in", "mock");
    await p.click(".k-dlg-acts .k-btn-pri");
    await p.waitForSelector(".k-dlg-err");
  } },
  { ...form, name: "offline", async act(p, t) {
    t.allowErrors = true;
    await p.route("**/api/login", r => r.abort("failed"));
    await p.fill(".k-field-in", "mock");
    await p.click(".k-dlg-acts .k-btn-pri");
    await p.waitForSelector(".k-dlg-err");
  } },
  { ...form, name: "failure", async act(p, t) {
    t.allowStatus(503);
    await p.route("**/api/login", r => r.fulfill({ status: 503, body: "offline" }));
    await p.fill(".k-field-in", "mock");
    await p.click(".k-dlg-acts .k-btn-pri");
    await p.waitForSelector(".k-dlg-err");
  } },
];
