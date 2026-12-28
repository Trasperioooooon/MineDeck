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
];
