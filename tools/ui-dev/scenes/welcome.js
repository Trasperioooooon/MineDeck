"use strict";
const first = { hash: "#/", state: { onboarded: false, stage5: { tosVersion: 0 } }, ready: ".wl-agree", root: ".wl-pg" };
module.exports = [
  { ...first, name: "first" },
  { ...first, name: "update", state: { onboarded: true, stage5: { tosVersion: 1 } } },
  { ...first, name: "agreed", async act(page) {
    await page.click('.wl-fields [data-value="mirror"]');
    await page.click(".wl-agree .k-sw");
  } },
];
