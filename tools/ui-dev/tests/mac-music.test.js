"use strict";

const { openNarrow, checkPage } = require("./narrow");
const FORGE = "机械动力整合包";
const HASH = `#/inst/${encodeURIComponent(FORGE)}/ext/music`;
const START = '[data-act="start-cast"]', STOP = '[data-act="stop-cast"]';
const OPEN = '[data-act="open-audio-settings"]';
const WAIT = "请在系统询问中选择「允许」";
const SILENT = "没有录到声音，请允许 MineDeck 录制系统音频";
const ready = (permission, extra = {}) => ({
  platform: "darwin", stage4: { active: true }, inst: { name: FORGE, status: "running" },
  music: { reset: true, cap: "mac", permission, inst: { [FORGE]: { bridge: "main", mode: "system" } }, ...extra },
});

module.exports = {
  "旧后端沿用原入口规则，Linux 始终不显示，窗口与浏览器都按主机能力选择": async t => {
    const page = await t.open("#/");
    const entries = await page.evaluate(async () => {
      const { tabsOf } = await import("/js/pages/inst/index.js");
      const { appInfo } = await import("/js/core/data.js");
      const saved = appInfo.value;
      function has(platform, musicCapture, core = "forge") {
        const next = { ...saved, platform, musicCapture };
        if (musicCapture === undefined) delete next.musicCapture;
        appInfo.set(next);
        return tabsOf({ core }).find(tab => tab.id === "ext").subs.some(([id]) => id === "music");
      }
      const got = [has("darwin"), has("windows"), has("linux"), has("linux", true),
        has("windows", false), has("darwin", true), has("darwin", true, "paper")];
      appInfo.set(saved);
      return got;
    });
    t.eq(entries, [false, true, false, false, false, true, false], "入口与主机采集能力、核心一致");
  },

  "只允许按程序采集，等待满一秒显示授权提示，期间可停止并重试": async t => {
    t.allowStatus(409);
    await t.state(ready("waiting", { systemConfirmed: true }));
    const page = await t.open(HASH, { host: "mac", setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".ex-src.is-on");
    t.eq(await page.locator(".ex-src b").allTextContents(), ["网易云音乐（NeteaseMusic）", "音乐（Music）", "Google Chrome"], "显示 Mac 音源");
    t.eq(await page.locator('.ex-mus .k-seg, .ex-sys').count(), 0, "迁移过来的整机设置无效");
    await page.locator(".ex-src").nth(1).press("Space");
    t.eq(await page.locator(".ex-src.is-on b").textContent(), "音乐（Music）", "键盘选择");
    await page.clock.pauseAt(new Date(await page.evaluate(() => Date.now() + 1000)));
    await page.locator(START).evaluate(btn => btn.click());
    await t.until(() => t.mock.state.music.pending, "等待系统授权");
    await page.clock.fastForward(999);
    t.eq(await page.locator(".ex-why").textContent(), "", "未满一秒不显示提示");
    t.eq(await page.locator(".ex-btn-big").textContent(), "正在开始…", "等待按钮");
    await page.clock.fastForward(1);
    t.eq(await page.locator(".ex-why").textContent(), WAIT, "到时只提示一次");
    await page.clock.resume();
    await page.click(STOP);
    await page.waitForSelector(START + ":enabled");
    t.eq([t.mock.state.music.pending, t.mock.state.music.broadcast], [null, null], "取消等待成功");
    t.eq(await page.locator(".k-toast.is-err").count(), 0, "主动取消不报错");
    await t.state({ music: { permission: "allowed" } });
    await page.click(START);
    await page.waitForSelector(".ex-live");
    t.eq(await page.locator(".ex-lvt b").textContent(), "音乐", "广播中只显示程序名");
    t.eq([t.mock.state.music.broadcast.mode, t.mock.state.music.broadcast.pid], ["process", 640], "只采集选中的程序");
    t.eq(await page.locator(".ex-why").textContent(), "", "立即成功不提示授权");
    t.ok(!/Windows|高级选项|整机录音|采集方式|PID/.test(await page.innerText(".ex-mus")), "没有不适用的功能和进程号");
  },

  "静音提示随采集流更新，按钮仅限本机，允许后原广播自动恢复": async t => {
    await t.state(ready("allowed"));
    const page = await t.open(HASH, { theme: "light", setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".ex-src.is-on");
    await page.click(START);
    await page.waitForSelector(".ex-live");
    const original = t.mock.state.music.broadcast;
    const poll = async music => {
      await t.state({ music });
      const done = page.waitForResponse(r => r.url().endsWith("/music") && r.request().method() === "GET");
      await page.clock.fastForward(2100);
      await done;
    };
    await poll({ permission: "denied" });
    await page.waitForSelector(OPEN);
    t.eq(await page.locator(".ex-warn > span").textContent(), SILENT, "按代码显示定稿文案");
    t.eq(await page.locator(OPEN).textContent(), "打开系统设置", "设置按钮");
    await page.focus(OPEN);
    await poll({});
    t.ok(await page.locator(OPEN).evaluate(b => b === document.activeElement), "轮询保留键盘焦点");
    const req = page.waitForRequest("**/api/music/open-settings");
    await page.keyboard.press("Enter");
    const request = await req;
    t.eq([request.method(), request.postData()], ["POST", null], "只发无参数的本机操作");
    await t.until(() => t.mock.state.music.settingsOpened === 1, "打开一次设置");
    await poll({ local: false });
    await page.waitForSelector(OPEN, { state: "detached" });
    t.eq(await page.locator(".ex-warn > span").textContent(), SILENT, "非本机只显示提示");
    await poll({ local: true, permission: "allowed" });
    await page.waitForSelector(".ex-warn", { state: "detached" });
    t.ok(t.mock.state.music.broadcast === original, "没有重新发起广播");
    await page.click(STOP);
    await page.waitForSelector(".ex-src.is-on");
  },

  "等待授权时切换子页再回来，授权后能看到并停止原广播": async t => {
    await t.state(ready("waiting"));
    const page = await t.open(HASH, { host: "mac" });
    await page.waitForSelector(".ex-src.is-on");
    await page.click(START);
    await t.until(() => t.mock.state.music.pending, "启动请求到达后端");
    await page.click('.in-sub[data-sub="gameai"]');
    await page.waitForSelector(".ex-gai");
    await page.click('.in-sub[data-sub="music"]');
    await page.waitForSelector(STOP);
    t.eq(await page.locator(".ex-why").textContent(), WAIT, "重新进入后仍能看到授权提示");
    await t.state({ music: { permission: "allowed" } });
    await page.waitForSelector(".ex-live", { timeout: 5000 });
    t.eq(await page.locator(".ex-lvt b").textContent(), "网易云音乐", "仍是同一程序");
    await page.click(STOP);
    await page.waitForSelector(".ex-src.is-on");
  },

  "等待授权时切走再回来停止，原请求随后返回取消，不弹报错": async t => {
    t.allowStatus(409);
    await t.state(ready("waiting"));
    const page = await t.open(HASH, { host: "mac" });
    await page.waitForSelector(".ex-src.is-on");
    await page.click(START);
    await t.until(() => t.mock.state.music.pending, "启动请求到达后端");
    await page.click('.in-sub[data-sub="gameai"]');
    await page.waitForSelector(".ex-gai");
    await page.click('.in-sub[data-sub="music"]');
    const canceled = page.waitForResponse(r => r.url().endsWith("/music/start") && r.status() === 409);
    await page.click(STOP);
    await canceled;
    await page.waitForSelector(START + ":enabled");
    await page.waitForTimeout(200); // 报错提示在回应到达之后才弹
    t.eq(await page.locator("#toasts .k-toast").count(), 0, "主动取消不报错");
  },

  "停止后先恢复按钮，不等音源列表": async t => {
    t.allowStatus(409);
    await t.state(ready("waiting"));
    let held = 0;
    const page = await t.open(HASH, { host: "mac" });
    await page.waitForSelector(".ex-src.is-on");
    await page.route("**/api/music/sources", () => { held++; }); // 系统询问期间列举音源可能不返回
    await page.click(START);
    await page.click(STOP);
    await page.waitForSelector(START + ":enabled", { timeout: 3000 });
    await t.until(() => held > 0, "音源另外刷新");
    t.eq(await page.locator(".ex-src").count(), 3, "保留上次的音源");
  },

  "停止请求失败仍能跟踪授权结果并再次停止": async t => {
    t.allowStatus(500);
    await t.state(ready("waiting"));
    const page = await t.open(HASH, { setup: ctx => ctx.route("**/music/stop", route =>
      route.fulfill({ status: 500, json: { ok: false, error: "mock" } }), { times: 1 }) });
    await page.waitForSelector(".ex-src.is-on");
    await page.click(START);
    await page.click(STOP);
    await page.waitForSelector(".k-toast.is-err");
    await t.state({ music: { permission: "allowed" } });
    await page.waitForSelector(".ex-live", { timeout: 5000 });
    await page.click(STOP);
    await page.waitForSelector(".ex-src.is-on");
    t.eq(t.mock.state.music.broadcast, null, "第二次停止应生效");
  },

  "没有音源时拦住启动，刷新后的长程序名按文本显示且不影响广播": async t => {
    await t.state(ready("allowed", { sources: [] }));
    const page = await t.open(HASH, { theme: "light" });
    await page.waitForSelector(".ex-scroll-box.is-none");
    t.eq(await page.getAttribute(START, "aria-disabled"), "true", "没有音源不可启动");
    const name = "<audio>" + "Music".repeat(36);
    await t.state({ music: { sources: [{ pid: 20, exe: "Player", name, playing: true }] } });
    await page.click('[aria-label="刷新音源列表"]');
    await page.waitForSelector(".ex-src.is-on");
    await page.click(START);
    await page.waitForSelector(".ex-live");
    t.eq(await page.locator(".ex-lvt b").textContent(), name, "按文本写入完整的显示名");
    t.ok(await page.locator(".ex-live").evaluate(el => el.scrollWidth <= el.clientWidth && !el.querySelector("audio")), "长程序名没有撑宽面板");
  },

  "360 像素宽下三种状态排得下，设置和停止都可点": async t => {
    const page = await openNarrow(t, HASH, { viewport: { width: 360, height: 812 }, local: true,
      reducedMotion: "reduce", state: ready("waiting") });
    await page.waitForSelector(".ex-src.is-on");
    await checkPage(t, page, "选择音源", { root: ".ex-mus", scroll: false });
    await page.tap(START);
    await page.waitForSelector(".ex-why span");
    t.eq(await page.locator(".ex-why").textContent(), WAIT, "窄屏授权提示");
    await checkPage(t, page, "等待授权", { root: ".ex-mus", scroll: false });
    await t.state({ music: { permission: "denied" } });
    await page.waitForSelector(OPEN);
    await checkPage(t, page, "没有权限", { root: ".ex-mus", scroll: false });
    await page.tap(OPEN);
    await t.until(() => t.mock.state.music.settingsOpened === 1, "窄屏打开设置");
    await page.tap(STOP);
    await page.waitForSelector(".ex-src.is-on");
  },
};
