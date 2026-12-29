"use strict";

const core = { hash: "#/new", root: ".s3-page", ready: ".s3-vrow.is-on" };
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

async function openAccess(page) {
  await configure(page);
  await page.click("#nw-eula .k-sw");
  await page.click("#wnav .wbtn-next");
  await page.waitForSelector(".np-root");
}

const config = { ...core, act: configure, allow: [{ selector: ".s3-page, #wnav", text: "生存服 · 朋友", reason: "仿真后端里用户起的服务器名" }] };
const access = { ...core, act: openAccess };
const toast = "#toasts .k-toast";

function noMemory(error) {
  return {
    ...config, name: error ? "config-memory-error" : "config-memory-loading",
    state: { stage3: { ramMb: 0 } },
    before(t) { if (error) t.allowStatus(500); },
    options: { setup: ctx => ctx.route("**/api/memcap", error
      ? route => route.fulfill({ status: 500, json: { ok: false, error: "Unavailable", safeSummary: false } })
      : () => {}) },
    root: error ? toast : core.root,
    async act(page) {
      await configure(page);
      if (error) await page.waitForSelector(".k-toast.is-err");
    },
  };
}

function busyPort(name, state, legacy = false) {
  return {
    ...config, name, state, before(t) { t.allowStatus(409); },
    // 旧后端的 409 响应没有消息，原文同时出现在字段下和悬停中。
    allow: legacy ? [{ selector: ".s3-g-port .s3-fld-note", reason: "旧版端口提示逐字保留" }] : [],
    async act(page) {
      await configure(page);
      await page.fill("#nw-port", "25676");
      await page.click("#nw-eula .k-sw");
      await page.click("#wnav .wbtn-next");
      await page.waitForSelector(".np-root");
      if (legacy) await page.route("**/api/instances", route => route.request().method() === "POST"
        ? route.fulfill({ status: 409, json: { ok: false, error: "端口 25676 现在被别的程序占着，请换个端口再创建", portBusy: { port: 25676 } } })
        : route.continue());
      await page.click("#wnav .wbtn-next");
      await page.waitForSelector("#nw-port.is-bad:focus");
    },
  };
}

const screens = [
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
  { ...failed, name: "core-legacy", state: {}, allow: [{ selector: ".k-state-t1", text: "清单解析失败", reason: "旧后端没有消息字段，按原文显示" }], options: {
    setup: ctx => ctx.route("**/api/mcversions?*", route => route.fulfill({
      status: 502, json: { ok: false, error: "清单解析失败" },
    })),
  } },
  { ...config, name: "config" },
  { ...config, name: "invalid", async act(page) {
    await configure(page);
    await page.fill("#nw-port", "0");
    await page.waitForSelector("#nw-port.is-bad");
  } },
  { ...config, name: "config-empty", async act(page) {
    await configure(page);
    await page.fill(".s3-ie.is-sub", "");
    await page.fill(".s3-ie.is-title", "");
    await page.locator(".s3-ie.is-title").blur();
    await page.waitForSelector(".s3-name-err");
  } },
  { ...config, name: "config-duplicate", async act(page) {
    await configure(page);
    await page.fill(".s3-ie.is-title", "生存服 · 朋友");
    await page.locator(".s3-ie.is-title").blur();
    await page.waitForSelector(".s3-name-err");
  } },
  { ...config, name: "config-eula", async act(page) {
    await configure(page);
    // 未同意时按钮带 aria-disabled，仍响应键盘激活并标出缺少的协议确认。
    await page.press("#wnav .wbtn-next", "Enter");
    await page.waitForSelector("#nw-eula.is-bad");
  } },
  { ...config, name: "config-remote", state: { local: false, canManage: false } },
  { ...config, name: "config-linux", state: { platform: "linux", headless: true } },
  { ...config, name: "config-folder", state: { local: true, stage3: { pickDirError: "busy" } },
    root: toast, before(t) { t.allowStatus(409); }, async act(page) {
      await configure(page);
      await page.click(".s3-pathf");
      await page.waitForSelector(".k-toast.is-err");
    } },
  { ...config, name: "config-retry", state: { local: true, stage3: { pickDirError: "unavailable" } },
    before(t) { t.allowStatus(500); }, async act(page, t) {
      await configure(page);
      await page.click(".s3-pathf");
      await page.click(".k-toast .k-toast-x");
      await t.state({ stage3: { pickDirError: "" }, pickDir: "Backup/Servers" });
      await page.click(".s3-pathf");
      await page.waitForFunction(() => document.querySelector(".s3-path-hd")?.textContent === "Backup/Servers");
    } },
  { ...config, name: "config-icon", async act(page) {
    await configure(page);
    const png = await page.evaluate(() => document.createElement("canvas").toDataURL().split(",")[1]);
    await page.setInputFiles(".s3-cov input[type=file]", { name: "icon.png", mimeType: "image/png", buffer: Buffer.from(png, "base64") });
    await page.waitForSelector(".s3-avx:not([hidden])");
  } },
  { ...config, name: "config-icon-error", root: toast, async act(page) {
    await configure(page);
    await page.setInputFiles(".s3-cov input[type=file]", { name: "data.txt", mimeType: "text/plain", buffer: Buffer.from("text") });
    await page.waitForSelector(".k-toast.is-err");
  } },
  { ...config, name: "config-low", state: { stage3: { availMb: 1792 } } },
  { ...config, name: "config-large", state: { stage3: { ramMb: 65536, availUnknown: true } }, async act(page) {
    await configure(page);
    await page.click(".mg-step-wrap .k-step-val");
    await page.fill(".mg-step-wrap input", "24");
    await page.press(".mg-step-wrap input", "Enter");
  } },
  { ...config, name: "config-over", state: { stage3: { availMb: 2048 } },
    ready: ".mg-low:not(:empty)", act: undefined, options: { setup: ctx => ctx.addInitScript(() => {
      // 上次提交时内存充足。返回修改时按新的上限提示，不覆盖手动输入值。
      sessionStorage.setItem("md_s3_handoff", JSON.stringify({ pending: {
        route: "/new", state: { core: "vanilla", mc: "1.21.4", stepId: "config", xmxMb: 12345, memTouched: true },
      } }));
    }) } },
  { ...config, name: "config-edit", async act(page) {
    await configure(page);
    await page.click(".mg-step-wrap .k-step-val");
    await page.fill(".mg-step-wrap input", "3000 MB");
    await page.press(".mg-step-wrap input", "Enter");
    await page.click(".mg-step-wrap .k-step-val");
  } },
  noMemory(false), noMemory(true),
  busyPort("config-busy", { otherPorts: { 25676: "java" } }),
  busyPort("config-reserved", { reservedPorts: [25676] }),
  busyPort("config-legacy", {}, true),
  { ...access, name: "access" },
  { ...access, name: "access-empty", async act(page) {
    await openAccess(page);
    await page.click(".s3-wt-wl .k-sw");
    await page.waitForSelector(".s3-wt-wl.is-open");
  } },
  { ...access, name: "access-pending", async act(page) {
    await openAccess(page);
    await page.route("**/api/instances", route => {
      if (route.request().method() !== "POST") return route.continue();
    });
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector('#wnav .wbtn-back[aria-disabled="true"]');
  } },
  { ...access, name: "access-players", async act(page) {
    await openAccess(page);
    await page.click(".s3-wt-wl .k-sw");
    await page.fill(".s3-wlin", "Alex Steve");
    await page.press(".s3-wlin", "Enter");
    await page.fill(".s3-wlin", "bad!");
    await page.press(".s3-wlin", "Enter");
    await page.waitForSelector(".s3-wlnote:not(:empty)");
  } },
];

// 正文可滚动，底栏固定在屏幕下方。两者分别量，避免把滚动经过按钮的内容算作彼此重叠。
const navigation = new Set(["core-loading", "core-empty", "config", "invalid", "access", "access-pending"]);
module.exports = screens.concat(screens.filter(s => navigation.has(s.name)).map(s => ({
  ...s, name: "nav-" + s.name, root: "#wnav",
})));
