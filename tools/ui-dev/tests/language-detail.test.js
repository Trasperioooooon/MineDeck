"use strict";

const instance = { name: "Origin", status: "stopped", core: "vanilla", kind: "game", port: 25565, mc: "1.21.4" };
const other = { ...instance, name: "Second", port: 25570 };

module.exports = {
  "改端口并启动时切到另一台，成功、写入失败和启动失败均写清原服务器": async t => {
    for (const [lang, fail] of [[undefined, ""], ["de", "write"], ["en", "start"]]) {
      const origin = { ...instance, lastStartError: "端口被占用", startPortBusy: { port: 25565, suggest: 25568 } };
      await t.state({ instances: [origin, other], starts: [], tunnels: [] });
      const page = await t.open("#/inst/Origin/console", { lang, reducedMotion: "reduce" });
      await page.waitForSelector(".in-ntc .k-btn");
      t.allowStatus(409);
      const calls = [];
      const hold = t.hold();
      const reject = r => r.fulfill({ status: 409, json: {
        ok: false, error: "服务器已经在运行了", errorMsg: { id: "start.running" }, safeSummary: true,
      } });
      await page.route("**/instances/*/properties", async r => {
        calls.push(new URL(r.request().url()).pathname);
        await hold.wait;
        return fail === "write" ? reject(r) : r.continue();
      });
      await page.route("**/instances/*/start", r => {
        calls.push(new URL(r.request().url()).pathname);
        return fail === "start" ? reject(r) : r.continue();
      });
      await page.click(".in-ntc .k-btn");
      await t.until(() => calls.length === 1, "发出修改端口请求");
      await page.evaluate(() => { location.hash = "#/inst/Second/console"; });
      await page.waitForSelector('.in-nm:text-is("Second")');
      hold.open();
      const text = await page.textContent(".k-toast-msg");
      t.ok(text.includes("Origin") && !text.includes("Second"), text);
      t.eq(text.includes("25568"), fail !== "write", "只在端口已改好时给出新端口");
      t.eq(calls, fail === "write" ? ["/api/instances/Origin/properties"] :
        ["/api/instances/Origin/properties", "/api/instances/Origin/start"], "所有操作只针对发起时的服务器");
      if (lang) {
        t.ok(!/\p{Script=Han}/u.test(text), text);
        t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "切换服务器后仍能取词");
      }
    }
  },

  "停止自建隧道的结果按实际关联关系说明游戏与语音，不关闭其他服务器": async t => {
    for (const linked of [false, true]) {
      const game = { id: "game", provider: "custom", purpose: "game", autoStart: true, running: true, online: true,
        boundInstance: instance.name, remotePort: 25565, localPort: 25565 };
      const voice = { ...game, id: "voice", purpose: "voice", serverAddr: linked ? "" : "voice.example.invalid" };
      const spare = { ...game, id: "other", boundInstance: other.name, remotePort: 25570 };
      await t.state({ instances: [instance, other], tunnels: [game, voice, spare],
        stage3: { frps: { addr: "game.example.invalid", port: 7000, tokenSet: true } } });
      const page = await t.open("#/inst/Origin/net", { reducedMotion: "reduce" });
      await page.click(".np-frpp .k-sw");
      await page.click(".np-frps-foot button");
      const text = await page.textContent(".k-toast-msg");
      t.ok(text.includes("这台服务器") && text.includes("游戏隧道") && text.includes("取消") && text.includes("跟随"), text);
      t.eq(text.includes("语音隧道"), linked, "只说明实际联动的隧道");
      for (const item of t.mock.state.tunnels) {
        const stopped = item.id === "game" || (linked && item.id === "voice");
        t.eq([item.running, item.autoStart], [!stopped, !stopped], item.id);
      }
    }
  },
};
