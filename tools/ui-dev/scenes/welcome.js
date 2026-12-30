"use strict";
const first = { hash: "#/", state: { onboarded: false, stage5: { tosVersion: 0 } }, ready: ".wl-pg:not(.is-hide) .wl-agree", root: ".wl-pg" };
module.exports = [
  { ...first, name: "first" },
  { ...first, name: "update", state: { onboarded: true, stage5: { tosVersion: 1 } } },
  ...[["config-saved", { kept: true, keptAs: "config.json.broken-20261206-153012" }], ["config-lost", { kept: false }]].map(([name, configBroken]) => ({
    ...first, name, state: { ...first.state, configBroken }, ready: ".wl-cfg",
  })),
  { ...first, name: "agreed", async act(page) {
    await page.click('.wl-fields [data-value="mirror"]');
    await page.click(".wl-agree .k-sw");
  } },
  { ...first, name: "required", async act(p) {
    await p.locator('[data-wl="next"]').dispatchEvent("click");
    await p.waitForSelector(".wl-agree.is-bad");
  } },
  ...["desktop", "downloads", "documents", "root", "temp", "onedrive"].map((loc, i) => ({
    ...first, name: "move-" + loc, state: { onboarded: false, stage5: { tosVersion: 0, relocate: {
      shouldSuggest: true, loc, currentDir: "Downloads", destDir: "Games", dd: ["none", "usb", "low"][i % 3], dFreeBytes: 6 * 1024 ** 3,
    } } },
    async act(p) {
      await p.click(".wl-agree .k-sw");
      await p.click('[data-wl="next"]');
      await p.waitForSelector(".wl-mvc");
    },
  })),
  ...["initial", "waiting", "cancelled", "unavailable", "blocked", "unapplied", "unsaved", "failed", "ok"].map(kind => ({
    name: "defender-" + kind, hash: "#/", root: ".wl-pg", ready: ".wl-pg:not(.is-hide) .wl-df",
    state: { onboarded: true, empty: true, defenderAsk: "pending", stage5: { tosVersion: 2 } },
    options: { host: true, defender: ["runtimes/frpc", "cache/frpc", "MineDeck.exe"] },
    allow: [{ selector: ".wl-dfl", reason: "宿主传来的错误原因和原文目前没有消息编号，只允许悬停原文。" , attr: "data-tip" }],
    async act(p) {
      if (kind === "initial") return;
      await p.click('[data-wl="next"]');
      await p.waitForSelector(".wl-df.is-lock");
      if (kind === "waiting") return;
      if (kind === "ok") {
        await p.evaluate(() => window.__mdDefenderDone({ kind: "ok", action: "add", paths: ["MineDeck.exe"] }));
      } else {
        await p.evaluate(kind => window.__mdDefenderDone({ kind, action: "add", msg: "Windows", detail: "detail" }), kind);
        await p.waitForSelector(".wl-df:not(.is-lock)");
      }
    },
  })),
];
