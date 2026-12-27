// #47「随 MineDeck 启动」（作者 12-09 定，草图 design-system/redesign/detail-tasks.js、settings-about.js）：
// 详情页「定时任务」保存条上的开关（进草稿、只发改过的那一项、另一台也开着且端口相同时照「条件没满足的键」拦下），
// 全局设置里「开机自动启动 MineDeck」的悬停（只启动 MineDeck、不启动服务器，列出现在随 MineDeck 启动的服务器）。
"use strict";

const tasksUrl = name => `#/inst/${encodeURIComponent(name)}/tasks`;
const CLASH = "「机械动力整合包」也随 MineDeck 启动，且端口同为 25565，两台无法同时运行";

module.exports = {
  "定时任务：平台晚到时把随程序启动的悬停更新为登录时打开": async t => {
    const page = await t.open(tasksUrl("生存服 · 朋友"));
    const sw = page.getByRole("switch", { name: "随 MineDeck 启动" });
    t.ok((await sw.getAttribute("data-tip")).includes("（包括开机自动启动 MineDeck 时）"), "Windows 说法不变");
    await t.state({ platform: "darwin" });
    await page.evaluate(() => import("./js/core/data.js").then(m => m.appInfo.refresh(true)));
    t.ok((await sw.getAttribute("data-tip")).includes("（包括登录时打开 MineDeck 时）"), "Mac 使用登录时打开");
  },

  "Linux：「随 MineDeck 启动」的悬停说开机时由 systemd 拉起服务；启动与内存页的路径悬停说运行 ./run.sh": async t => {
    await t.state({ platform: "linux" });
    const page = await t.open(tasksUrl("生存服 · 朋友"));
    await page.waitForSelector(".tk .k-sbar");
    const tip = await page.getByRole("switch", { name: "随 MineDeck 启动" }).getAttribute("data-tip");
    t.ok(tip.includes("MineDeck 服务启动后自动启动这台服务器（包括开机时由 systemd 拉起服务）"), "Linux 的悬停：" + tip);
    const jvm = await t.open(`#/inst/${encodeURIComponent("生存服 · 朋友")}/settings/jvm`);
    await jvm.waitForSelector(".st-path");
    const pathTip = await jvm.getAttribute(".st-path", "data-tip");
    t.ok(pathTip.includes("手动启动可在该文件夹中运行 ./run.sh") && !pathTip.includes("run.bat"), "路径框的悬停：" + pathTip);
  },

  "定时任务：「随 MineDeck 启动」进草稿、只发改过的那一项，保存后服务器列表带上；另一台也开着、端口相同时拦下并弹原因（深色）": async t => {
    // 另一台（机械动力整合包）也随 MineDeck 启动，联机端口改成和生存服一样的 25565
    await t.state({ inst: { name: "机械动力整合包", port: 25565, autoStart: true } });
    const page = await t.open(tasksUrl("生存服 · 朋友"), { theme: "dark" });
    await page.waitForSelector(".tk .k-sbar");
    const sw = page.getByRole("switch", { name: "随 MineDeck 启动" });
    t.eq(await sw.getAttribute("aria-checked"), "false", "默认关着");
    await t.until(async () => (await sw.getAttribute("aria-disabled")) === "true", "端口相同：开关看着灰（条件没满足的键）");
    t.ok(await page.locator(".tk-sws .k-sw-row.is-disabled").count() === 1, "只有这一个开关是灰的");
    await sw.click({ force: true });
    await page.waitForSelector(".k-tip");
    t.eq((await page.textContent(".k-tip")).trim(), CLASH, "点了弹原因，字同后端");
    t.eq(await sw.getAttribute("aria-checked"), "false", "拦下时不拨");
    t.ok(!(await page.locator(".tk .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "拦下时不进草稿");

    // 另一台关掉（经它自己的策略接口）：列表刷新以后能拨；拨了进草稿，保存只发 autoStart
    await page.evaluate(() => fetch("/api/instances/" + encodeURIComponent("机械动力整合包") + "/policies", {
      method: "PUT", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: JSON.stringify({ autoStart: false }) }));
    await page.evaluate(() => import("./js/core/data.js").then(m => m.servers.refresh()));
    await t.until(async () => (await sw.getAttribute("aria-disabled")) !== "true", "另一台关掉以后能拨");
    await sw.click();
    await t.until(async () => (await page.locator(".tk .k-sbar-count").textContent()).includes("1 项修改未保存"), "保存条 1 项未保存");
    let body = null;
    await page.route("**/policies", async route => {
      if (route.request().method() === "PUT") body = JSON.parse(route.request().postData() || "{}");
      await route.continue();
    });
    await page.click(".tk .k-sbar button:has-text(\"保存\")");
    await t.until(() => body, "发出保存");
    t.eq(JSON.stringify(body), JSON.stringify({ autoStart: true }), "只发改过的那一项");
    await t.until(() => t.mock.state.instances.find(i => i.name === "生存服 · 朋友").autoStart === true, "后端记下");
    const list = await page.evaluate(() => fetch("/api/instances", { headers: { "X-Token": "mock" } }).then(r => r.json()));
    t.ok(list.data.find(i => i.name === "生存服 · 朋友").autoStart === true, "服务器列表带上 autoStart");
    t.ok(list.data.find(i => i.name === "机械动力整合包").autoStart === undefined, "没开的不带");

    // 已经开着的照常能关（另一台又开了、端口相同也一样）
    await t.state({ inst: { name: "机械动力整合包", autoStart: true } });
    await page.evaluate(() => import("./js/core/data.js").then(m => m.servers.refresh()));
    await page.waitForTimeout(150);
    t.ok((await sw.getAttribute("aria-disabled")) !== "true", "开着的不拦");
    await sw.click();
    t.eq(await sw.getAttribute("aria-checked"), "false", "能关");
  },

  "定时任务：拨开以后另一台抢先开了（保存时后端 400）：报错带后端原因，草稿留着": async t => {
    t.allowStatus(400); // 保存回 400，浏览器控制台记一条加载失败，只放过这一条
    const page = await t.open(tasksUrl("生存服 · 朋友"));
    await page.waitForSelector(".tk .k-sbar");
    const sw = page.getByRole("switch", { name: "随 MineDeck 启动" });
    await sw.click();
    await t.state({ inst: { name: "机械动力整合包", port: 25565, autoStart: true } });
    await page.click(".tk .k-sbar button:has-text(\"保存\")");
    await page.waitForSelector(".k-toast.is-err");
    t.ok((await page.textContent(".k-toast.is-err")).includes(CLASH), "报错里带后端那句");
    t.ok((await page.locator(".tk .k-sbar-count").textContent()).includes("1 项修改未保存"), "草稿留着");
    t.ok(t.mock.state.instances.find(i => i.name === "生存服 · 朋友").autoStart !== true, "后端没改");
  },

  "全局设置：「开机自动启动 MineDeck」悬停写清不启动服务器、列出随 MineDeck 启动的服务器；局域网带着它 403": async t => {
    await t.state({ inst: { name: "生存服 · 朋友", autoStart: true } });
    const page = await t.open("#/settings/about");
    const lbl = page.locator('[data-sab-sw="autoStart"] .k-sw-lbl');
    await lbl.waitFor();
    t.eq((await lbl.textContent()).trim(), "开机自动启动 MineDeck", "改了名");
    await t.until(async () => ((await lbl.getAttribute("data-tip")) || "").includes("当前随 MineDeck 启动：生存服 · 朋友"), "悬停里列出随 MineDeck 启动的服务器");
    const tip = await lbl.getAttribute("data-tip");
    t.ok(tip.includes("此项不会启动服务器；需要随 MineDeck 启动的服务器，请在其详情页「定时任务」中开启「随 MineDeck 启动」。"), "指路到定时任务");

    await t.state({ inst: { name: "生存服 · 朋友", autoStart: false } });
    const page2 = await t.open("#/settings/about");
    const lbl2 = page2.locator('[data-sab-sw="autoStart"] .k-sw-lbl');
    await lbl2.waitFor();
    await t.until(async () => ((await lbl2.getAttribute("data-tip")) || "").endsWith("当前没有服务器随 MineDeck 启动"), "一台都没有时的说法");

    // 仿真后端照真后端：局域网带着 autoStart 整次 403
    t.allowStatus(403); // 下面那个 403，浏览器控制台记一条加载失败，只放过这一条
    await t.state({ local: false });
    const r = await page2.evaluate(() => fetch("/api/config", { method: "PUT", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: JSON.stringify({ autoStart: true }) }).then(x => x.json().then(j => [x.status, j.error])));
    t.eq(JSON.stringify(r), JSON.stringify([403, "开机自动启动仅支持在本机修改"]), "局域网 403");
  },
};
