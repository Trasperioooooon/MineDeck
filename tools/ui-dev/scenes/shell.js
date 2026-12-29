"use strict";

module.exports = [
  { name: "dock", hash: "#/", state: { empty: true }, ready: ".hm-hero", root: "#dock" },
  { name: "window", hash: "#/", state: { empty: true, platform: "windows", cloudServers: [] }, options: { host: true }, ready: ".cs-pill", root: "#titlebar" },
  { name: "switch", hash: "#/", state: { empty: true, platform: "windows", cloudServers: [] }, options: { host: true }, ready: ".cs-pill", root: ".cs-menu",
    async act(p) { await p.click(".cs-pill"); await p.waitForSelector(".cs-menu"); } },
  { name: "manual-copy", hash: "#/", state: { empty: true }, ready: ".hm-hero", root: "#dialogs",
    async act(p) {
      await p.evaluate(async () => { (await import("./js/kit/copy.js")).showCopyFallback("MineDeck"); });
      await p.waitForSelector(".k-dlg");
    } },
  { name: "notification", hash: "#/", state: { empty: true }, ready: ".hm-hero", root: "#toasts",
    async act(p) {
      await p.evaluate(async () => {
        const { toastErr } = await import("./js/kit/toast.js");
        const { tr = (_, source) => source } = await import("./js/core/dom.js");
        toastErr(tr("request.failed", "操作失败"), { offline: true, raw: "offline" });
      });
      await p.waitForSelector(".k-toast");
    } },
  { name: "details", hash: "#/", state: { empty: true }, ready: ".hm-hero", root: "#dialogs",
    async act(p) {
      await p.evaluate(async () => { (await import("./js/kit/toast.js")).errDetail("offline"); });
      await p.waitForSelector(".k-dlg");
    } },
  ...["loading", "missing", "retry"].map(name => ({
    name, hash: "#/", state: { empty: true }, ready: ".hm-hero", root: "#pages .pg",
    async act(p) {
      await p.evaluate(async name => {
        const states = await import("./js/kit/states.js");
        const { tr = (_, source) => source } = await import("./js/core/dom.js");
        const page = document.querySelector("#pages .pg");
        if (name === "loading") page.replaceChildren(states.skeletonCard(), states.skeletonRows());
        if (name === "missing") page.replaceChildren(states.pageState("missing", { name: "MineDeck" }));
        if (name === "retry") page.replaceChildren(states.errorState(tr("request.failed", "操作失败"),
          { offline: true, raw: "offline" }, { onRetry() {} }));
      }, name);
    },
  })),
];
