// 在真实 EventSource 重连时模拟反向代理暂时不可用。
"use strict";

module.exports = {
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
