// 在真实 EventSource 重连时模拟反向代理暂时不可用。
"use strict";

module.exports = {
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
};
