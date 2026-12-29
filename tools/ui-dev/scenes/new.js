"use strict";

const core = { hash: "#/new", root: ":is(.s3-page, #wnav)", ready: ".s3-vrow.is-on" };
const step = { ...core, root: ".s3-page", tables: ["新建"] };
const failed = {
  ...core, state: { stage3: { versionFailure: "paper" } }, ready: ".s3-vercol .k-state",
  before(t) { t.allowStatus(502); },
};

async function selectVanilla(page) {
  await page.click('.s3-play[data-play="vanilla"]');
  await page.waitForSelector(".s3-pick.is-two .s3-vrow.is-on");
}
async function configure(page) {
  await selectVanilla(page);
  await page.click("#wnav .wbtn-next");
  await page.waitForSelector(".s3-g-port input");
}

module.exports = [
  { ...core, name: "core" },
  { ...core, name: "vanilla", act: selectVanilla },
  ...["purpur", "leaves", "folia"].map(id => ({
    ...core, name: "core-" + id, async act(page) {
      await page.click(`[data-core-pick="${id}"]`);
      await page.waitForSelector(".s3-vrow.is-on");
    },
  })),
  // Windows 宿主先缩放 WebView2。页面看到的始终是桌面尺寸。
  { ...core, name: "core-window", state: { local: true, platform: "windows" },
    options: { host: true, viewport: { width: 1280, height: 800 }, mobile: false },
    async act(page) { await page.waitForSelector(".s3-cloudlink"); } },
  { ...core, name: "core-remote", state: { local: false, canManage: false }, async act(page) { await page.waitForSelector(".s3-alt-link[aria-disabled=true]"); } },
  { ...core, name: "core-loading", ready: ".s3-vercol .k-skel-wrap", options: {
    setup: ctx => ctx.route("**/api/mcversions?*", () => {}), // 请求保持未完成，直到场景关闭。
  } },
  { ...core, name: "core-empty", ready: ".s3-vempty", options: {
    setup: ctx => ctx.route("**/api/mcversions?*", route => route.fulfill({ json: { ok: true, data: [] } })),
  } },
  { ...core, name: "core-search", async act(page) {
    await page.fill(".s3-vfind-in", "9999");
    await page.waitForSelector(".s3-vempty");
  } },
  { ...failed, name: "core-error" },
  { ...failed, name: "core-hint", state: { stage3: { versionFailure: "vanilla" } }, ready: core.ready, async act(page) {
    await page.click('[data-play="vanilla"]');
    await page.waitForSelector(".s3-vercol .k-state");
  } },
  { ...failed, name: "core-retry", async act(page, t) {
    await t.state({ stage3: { versionFailure: "" } });
    await page.click(".s3-vercol .k-state .k-btn");
    await page.waitForSelector(".s3-vrow.is-on");
  } },
  { ...failed, name: "core-legacy", state: {}, options: {
    setup: ctx => ctx.route("**/api/mcversions?*", route => route.fulfill({
      status: 502, json: { ok: false, error: "清单解析失败" },
    })),
  } },
  { ...step, name: "config", act: configure },
  { ...step, name: "invalid", async act(page) {
    await configure(page);
    await page.fill(".s3-g-port input", "0");
    await page.waitForSelector(".s3-g-port .is-bad");
  } },
  { ...step, name: "access", async act(page) {
    await configure(page);
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
  } },
];
