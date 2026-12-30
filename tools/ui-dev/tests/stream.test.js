// 在真实 EventSource 重连时模拟反向代理暂时不可用。
"use strict";

module.exports = {
  "代理返回 502 后新建的流仍接收命名事件，断开的流不再修改译文": async t => {
    const name = "生存服 · 朋友", source = "[MineDeck] 服务器已正常关闭";
    const closed = { line: source, msg: { id: "start.closed" } };
    const translated = "[MineDeck] Server stopped cleanly";
    await t.state({ stage4: { active: true, consoleLines: { [name]: ["旧记录"] } } });
    const page = await t.open("#/inst/" + encodeURIComponent(name) + "/console", {
      lang: "en",
      setup: ctx => ctx.addInitScript(() => {
        window.logStreams = [];
        window.EventSource = class extends EventSource {
          constructor(url) {
            super(url);
            if (url.includes("/console?")) logStreams.push(this);
          }
        };
      }),
    });
    const rows = page.locator(".in-out .in-ln");
    await t.until(async () => (await rows.allTextContents()).includes("旧记录"), "收到首轮历史");
    t.allowStatus(502);
    await page.route("**/console?*", r => r.fulfill({ status: 502, body: "Bad Gateway" }), { times: 1 });
    await t.state({ stage4: { consoleDisconnect: name, consoleLines: { [name]: [closed, "第二行"] } } });
    await page.waitForSelector(".k-toast-msg");
    const notice = await page.textContent(".k-toast-msg");
    t.eq(await page.locator(".k-toast.is-err").count(), 1, "连接失败使用警告图标");
    t.eq(await page.locator(".k-toast button").count(), 0, "没有原始错误可供查看，不提供详情键");
    await t.until(async () => (await rows.allTextContents()).includes("第二行"), "新连接收到回放", 6000);
    await t.until(async () => await rows.first().textContent() === translated, "新连接从第零行开始接收译文");
    await t.state({ stage4: { consolePush: { [name]: closed } } });
    await t.until(async () => await rows.count() === 3 && await rows.last().textContent() === translated, "实时译文");
    await page.evaluate(() => {
      logStreams[0].dispatchEvent(new MessageEvent("lineMsg", {
        data: JSON.stringify({ index: 1, msg: { id: "start.closed" } }),
      }));
      return new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
    });
    t.eq(await rows.allTextContents(), [translated, "第二行", translated], "旧连接上的命名事件已解绑");
    t.eq(notice, "Can’t receive live logs. Retrying automatically.", "重试提示使用已加载的英文词包");
    t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "重连后没有缺词");
  },

  "登录框打开期间暂停日志重试，保留草稿的页面登录后立即恢复": async t => {
    t.allowStatus(401);
    await t.state({ tunnels: [{ id: "wait", name: "测试", provider: "openfrp", localPort: 25565 }] });
    const page = await t.open("#/settings/tunnels", { reducedMotion: "reduce" });
    const host = '[data-acc="frps"] input[aria-label="frps 地址"]';
    await page.fill(host, "example.org");
    const expired = r => r.fulfill({ status: 401, json: { ok: false, error: "需要登录" } });
    let requests = 0, loggedIn = false;
    await page.route("**/api/tunnels/wait/console", r => {
      requests++;
      return loggedIn ? r.continue() : expired(r);
    });
    await page.route("**/api/login", r => {
      loggedIn = true;
      return r.fulfill({ json: { ok: true, data: {} } });
    });
    await page.click('.stn-row[data-t="wait"] [data-a="log"]');
    await page.waitForSelector(".k-toast-msg");
    // EventSource 不提供 HTTP 状态，由普通请求的 401 打开登录框。
    await page.route("**/api/expired", expired);
    await page.evaluate(async () => {
      const { api } = await import("./js/core/api.js");
      await api.get("/api/expired").catch(() => {});
    });
    await page.fill('.k-dlg input[type="password"]', "mock");
    await page.waitForTimeout(1300);
    t.eq([requests, await page.locator(".k-toast-msg").count()], [1, 0], "等登录时不再重试或提示");
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(async () => (await page.textContent(".stn-log")).includes("start proxy success"), "直接重连");
    t.eq([requests, await page.inputValue(host)], [2, "example.org"], "原草稿和日志页保留");
  },

  "隧道日志收到 502 后返回列表或切换设置分类会停止重试": async t => {
    t.allowStatus(502);
    await t.state({ tunnels: [{ id: "wait", name: "测试", provider: "openfrp", localPort: 25565 }] });
    const page = await t.open("#/settings/tunnels", { reducedMotion: "reduce" });
    let requests = 0;
    await page.route("**/api/tunnels/wait/console", r => {
      requests++;
      return r.fulfill({ status: 502, body: "Bad Gateway" });
    });
    for (const back of [true, false]) {
      await page.click('.stn-row[data-t="wait"] [data-a="log"]');
      await page.waitForSelector(".k-toast-msg");
      if (back) await page.click('.stn-lg [data-a="back"]');
      else await page.evaluate(() => { location.hash = "#/settings/storage"; });
      await page.waitForSelector(".stn-lg, .k-toast-msg", { state: "detached" });
      const n = requests;
      await page.waitForTimeout(1300);
      t.eq(requests, n, "没有重建已关闭的日志连接");
    }
  },

  "控制台重连连续收到 502，提示一次并恢复，离开后停止重试": async t => {
    const name = "生存服 · 朋友";
    await t.state({ stage4: { active: true, consoleLines: { [name]: ["断线前"] } } });
    const page = await t.open("#/inst/" + encodeURIComponent(name) + "/console");
    const rows = page.locator(".in-out .in-ln");
    await page.waitForSelector(".in-out .in-ln");
    t.allowStatus(502);
    let requests = 0;
    await page.route("**/console?*", route => {
      requests++;
      if (requests === 3) return route.continue();
      return route.fulfill({ status: 502, body: "Bad Gateway" });
    });
    await t.state({ stage4: { consoleDisconnect: name, consoleLines: { [name]: ["已恢复"] } } });
    await t.until(() => requests >= 2, "收到 502 后另建日志流", 5000);
    t.eq(await page.locator(".k-toast-msg").allTextContents(), ["无法获取实时日志，正在自动重试"], "连续断线只提示一次");
    t.eq(await rows.allTextContents(), ["断线前"], "恢复前仍可查看旧日志");
    await t.until(async () => (await rows.allTextContents()).includes("已恢复"), "无需换页即可重连", 6000);
    await page.waitForSelector(".k-toast", { state: "detached" });
    t.eq(await rows.allTextContents(), ["已恢复"], "恢复后只有新历史");
    await t.state({ stage4: { consoleDisconnect: name } });
    await page.waitForSelector(".k-toast");
    await page.evaluate(() => { location.hash = "#/news"; });
    await page.waitForSelector(".in-out, .k-toast", { state: "detached" });
    const left = requests;
    await page.waitForTimeout(1400);
    t.eq(requests, left, "切页取消待执行的重试");
  },

  // 间隔逐次加倍，恢复以后从 1 秒重新开始。只记录 connect 要等的毫秒数，把实际等待压缩到五十分之一。
  "日志流连着 502 时间隔逐次加倍、最多 30 秒，恢复后从头开始": async t => {
    t.allowStatus(502);
    await t.state({ tunnels: [{ id: "wait", name: "测试", provider: "openfrp", localPort: 25565 }] });
    const page = await t.open("#/settings/tunnels", { reducedMotion: "reduce" });
    let bad = true;
    await page.route("**/api/tunnels/wait/console", r => (bad ? r.fulfill({ status: 502, body: "Bad Gateway" })
      : r.fulfill({ contentType: "text/event-stream", body: "retry: 50\n\ndata: \"好了\"\n\n" })));
    await page.evaluate(() => {
      const native = window.setTimeout;
      window.waits = [];
      window.setTimeout = (fn, ms, ...a) => { if (fn?.name === "connect") { waits.push(ms); ms /= 50; } return native(fn, ms, ...a); };
    });
    await page.click('.stn-row[data-t="wait"] [data-a="log"]');
    await page.waitForFunction(() => waits.length >= 7);
    t.eq(await page.evaluate(() => waits.slice(0, 7)), [1000, 2000, 4000, 8000, 16000, 30000, 30000], "退避间隔");
    bad = false;
    await t.until(async () => (await page.textContent(".stn-log")).includes("好了"), "恢复");
    await page.evaluate(() => { waits.length = 0; });
    bad = true;
    await page.waitForFunction(() => waits.length >= 2);
    t.eq(await page.evaluate(() => waits.slice(0, 2)), [1000, 2000], "恢复以后从头退避");
  },

  // 重试途中离开了日志页，之后重新登录，不能替已经离开的页面再开一条流。
  "日志重试途中离开页面，之后重新登录，不再为它建立连接": async t => {
    t.allowStatus(401, 502);
    await t.state({ tunnels: [{ id: "wait", name: "测试", provider: "openfrp", localPort: 25565 }] });
    const page = await t.open("#/settings/tunnels", { reducedMotion: "reduce" });
    let requests = 0;
    await page.route("**/api/tunnels/wait/console", r => { requests++; return r.fulfill({ status: 502, body: "Bad Gateway" }); });
    await page.click('.stn-row[data-t="wait"] [data-a="log"]');
    await page.waitForSelector(".k-toast-msg");
    await page.click('.stn-lg [data-a="back"]');
    await page.waitForSelector(".stn-lg", { state: "detached" });
    await page.route("**/api/expired", r => r.fulfill({ status: 401, json: { ok: false, error: "需要登录" } }));
    await page.route("**/api/login", r => r.fulfill({ json: { ok: true, data: {} } }));
    const left = requests;
    await page.evaluate(async () => { const { api } = await import("./js/core/api.js"); await api.get("/api/expired").catch(() => {}); });
    await page.fill('.k-dlg input[type="password"]', "mock");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".k-dlg", { state: "detached" });
    await page.waitForTimeout(500);
    t.eq(requests, left, "已经离开的日志页不再连接");
  },
};
