// 设置 → 内网穿透的「全部隧道」和平台上的隧道对一遍（js/pages/settings/tunnels-platform.js）：
// 平台上的其他隧道（列出、刷新、绑定与撤销、从平台删除）、平台上查不到的标出来、已绑定的行也能删除。
"use strict";

const S = "生存服 · 朋友", PACK = "机械动力整合包", SNAP = "原版快照测试"; // 端口 25565、25566、25567
const plat = (proxyId, name, localPort, more = {}) => ({ proxyId, name, type: "tcp", nodeId: 12, nodeName: "宿迁电信", localPort, address: `cn-sq-ct-1.openfrp.top:2${proxyId.slice(-4)}`, ...more });
const local = (id, proxyId, more = {}) => ({ id, name: `隧道 ${id}`, provider: "openfrp", proxyId, nodeName: "宿迁电信", running: false, online: false, boundInstance: "", autoStart: false,
  publicAddr: `cn-sq-ct-1.openfrp.top:2${proxyId.slice(-4)}`, purpose: "game", hasCredential: true, ...more });
const both = (openfrp, natfrp = []) => ({ reset: true, openfrp: { state: "connected", tunnels: openfrp }, natfrp: { state: "connected", tunnels: natfrp } });

const names = page => page.$$eval(".stn-list .stn-row:not([data-leaving]) .stn-rn", els => els.map(e => e.textContent));
const head = page => page.evaluate(() => document.querySelector(".stn-gh")?.textContent ?? null);
const used = (page, p = "openfrp") => page.evaluate(k => document.querySelector(`[data-acc="${k}"] [data-kv="tun"]`)?.textContent, p);
const count = page => page.textContent("[data-count]");
const L = id => `.stn-row[data-t="${id}"]`, O = key => `.stn-row[data-o="${key}"]`;
const pill = (page, id) => page.textContent(`${L(id)} .stn-pill`);
const same = async (t, page, want, msg) => t.until(async () => JSON.stringify(await names(page)) === JSON.stringify(want), async () => `${msg}：${JSON.stringify(await names(page))}`);
// 记下向后端发的请求（方法、路径带查询串、请求体）
function record(page, re) {
  const seen = [];
  page.on("request", r => { const u = new URL(r.url()); if (re.test(u.pathname)) seen.push([r.method(), u.pathname + u.search, r.postDataJSON?.() ?? null]); });
  return seen;
}
const ok = page => page.click('#dialogs [data-key="ok"]');
const noDialog = page => page.waitForSelector("#dialogs .k-dlg", { state: "detached" });

module.exports = {
  "刚连上账户、本机一条都没有：平台上的直接列出来，不出小标题；点刷新带出刚在官网建好的，条数和账户卡对得上": async t => {
    await t.state({ accounts: both([plat("203117", "mc_25567_k3fd", 25567)], [plat("700001", "sakura_lobby", 25577, { nodeName: "浙江移动PLUS1" })]), tunnels: [] });
    const page = await t.open("#/settings/tunnels");
    await same(t, page, ["mc_25567_k3fd", "sakura_lobby"], "两家平台上的都列出来");
    t.eq(await head(page), null, "上面没有本机的，不出小标题");
    t.eq([await count(page), await used(page), await used(page, "natfrp")], ["2", "已用 1 / 5 条", "已用 1 / 4 条"], "条数");
    t.eq(await page.$$eval(".stn-fn", els => els.map(e => e.textContent)), ["1", "1", "0"], "筛选片上的条数");
    const row = await page.$eval(O("openfrp:203117"), e => [e.querySelector(".stn-tag").textContent, e.querySelector(".stn-r2").textContent, e.querySelector(".stn-ra").textContent, e.querySelector(".stn-rs").textContent]);
    t.eq(row, ["TCP", "OpenFrp · 宿迁电信 · 隧道 203117", "本地端口 25567", ""], "一行写什么");

    await t.state({ accounts: { openfrp: { tunnels: [plat("203117", "mc_25567_k3fd", 25567), plat("203206", "mc_new", 25566)] } } });
    const seen = record(page, /^\/api\/accounts\/openfrp\//);
    await page.click('[aria-label="刷新 OpenFrp 账户和隧道"]');
    await same(t, page, ["mc_25567_k3fd", "mc_new", "sakura_lobby"], "刷新以后");
    t.eq(seen.map(x => x[1]).sort(), ["/api/accounts/openfrp/overview?refresh=1", "/api/accounts/openfrp/tunnels?refresh=1"], "两样都带 refresh 取一次");
    await t.until(async () => (await used(page)) === "已用 2 / 5 条" && (await count(page)) === "3", "条数跟着变");
  },

  "上面有本机的隧道：下面单独一组带小标题；筛一家只看那一家": async t => {
    await t.state({ accounts: both([plat("203117", "used_one", 25565), plat("203150", "free_one", 25567)], [plat("700001", "sakura_lobby", 25577)]),
      tunnels: [local("a", "0203117"), { ...local("b", "1"), provider: "custom", proxyId: "", serverAddr: "frp.example.com", serverPort: 7000, remotePort: 30001, localPort: 25565 }] });
    const page = await t.open("#/settings/tunnels");
    await same(t, page, ["隧道 a", "隧道 b", "free_one", "sakura_lobby"], "已经在用的（编号带前导零）不重复列");
    t.eq([await head(page), await count(page), await used(page)], ["平台上的其他隧道2", "4", "已用 2 / 5 条"], "小标题和条数");
    await page.click('.stn-f[data-pf="natfrp"]');
    await same(t, page, ["sakura_lobby"], "只看樱花");
    t.eq(await head(page), null, "上面没有了，小标题也收起");
    await page.click('.stn-f[data-pf="custom"]');
    await same(t, page, ["隧道 b"], "只看自建");
    await page.click('.stn-f[data-pf="custom"]');
    await same(t, page, ["隧道 a", "隧道 b", "free_one", "sakura_lobby"], "回到全部");
    t.eq(await head(page), "平台上的其他隧道2", "小标题回来");
  },

  "绑定到服务器：端口对不上、已有游戏隧道的灰着说原因；绑上以后挪到上面，撤销回到下面": async t => {
    await t.state({ accounts: both([plat("203117", "mine", 25565), plat("203150", "free_one", 25567)]), tunnels: [local("a", "203117", { boundInstance: S })] });
    const page = await t.open("#/settings/tunnels");
    await page.click(`${O("openfrp:203150")} [data-a="bind"]`);
    const items = await page.$$eval(".k-menu-it", els => els.map(e => [e.querySelector(".k-menu-l, .k-menu-lbl, span")?.textContent ?? e.textContent, e.getAttribute("aria-disabled") === "true", e.dataset.tip || ""]));
    const of = n => items.find(x => x[0].includes(n) || x[2].includes(n)) || items.find(x => JSON.stringify(x).includes(n));
    t.eq([of(S)[1], of(PACK)[1], of(SNAP)[1]], [true, true, false], "能选的只有端口对得上的：" + JSON.stringify(items));
    t.ok(of(S)[2].includes("已绑定游戏隧道"), "已有游戏隧道的先说这个：" + of(S)[2]);
    t.eq(of(PACK)[2], "服务器端口为 25566，与隧道的本地端口 25567 不一致；请先在平台将本地端口改为 25566", "端口对不上的原因");
    const seen = record(page, /^\/api\/(accounts\/openfrp\/tunnels|tunnels\/)/);
    await page.click(`.k-menu-it:has-text("${SNAP}")`);
    await same(t, page, [S, SNAP], "绑上以后是上面的一行");
    const { account, ...body } = seen[0][2];
    t.eq([seen[0][0], seen[0][1], body], ["POST", "/api/accounts/openfrp/tunnels/import", { proxyId: "203150", purpose: "game", boundInstance: SNAP, localPort: 25567 }], "请求带上服务器和它的端口");
    t.eq([await head(page), await count(page), await used(page)], [null, "2", "已用 2 / 5 条"], "平台上的条数不变");
    const made = t.mock.state.tunnels.find(x => x.proxyId === "203150");
    t.eq([made.boundInstance, made.autoStart], [SNAP, false], "跟随服务器启动关着");

    await page.click('.k-toast button:has-text("撤销")');
    await same(t, page, [S, "free_one"], "撤销以后回到下面");
    t.eq([t.mock.state.tunnels.length, t.mock.state.accounts.openfrp.tunnels.length], [1, 2], "只拿掉本机的记录，平台上的不动");
  },

  "绑定没成：报错，平台上的重新取一遍；UDP 的当语音隧道绑，不核对端口": async t => {
    t.allowStatus(404);
    await t.state({ accounts: both([plat("203150", "gone_soon", 25567), plat("203151", "voice_one", 24454, { type: "udp" })]), tunnels: [] });
    const page = await t.open("#/settings/tunnels");
    await same(t, page, ["gone_soon", "voice_one"], "列出来");
    await t.state({ accounts: { openfrp: { tunnels: [plat("203151", "voice_one", 24454, { type: "udp" })] } } }); // 刚在官网删了一条
    await page.click(`${O("openfrp:203150")} [data-a="bind"]`);
    await page.click(`.k-menu-it:has-text("${SNAP}")`);
    await t.until(async () => (await page.textContent("#toasts")).includes("绑定隧道失败"), "报错");
    await same(t, page, ["voice_one"], "重新取过，没有了的拿掉");
    await page.click(`${O("openfrp:203151")} [data-a="bind"]`);
    await page.click(`.k-menu-it:has-text("${S}")`);
    await same(t, page, [S], "绑上了");
    t.eq([t.mock.state.accounts.lastImport.purpose, t.mock.state.accounts.lastImport.localPort], ["voice", 0], "按语音绑");
    t.ok((await page.textContent(L(t.mock.state.tunnels[0].id))).includes("语音"), "标成语音");
  },

  "从平台删除：确认框写明不能恢复、默认落在取消；删着时转圈、再点不重复；删完划掉，本机的不动": async t => {
    await t.state({ accounts: both([plat("203117", "mine", 25565), plat("203150", "free_one", 25567)]), tunnels: [local("a", "203117")] });
    const hold = t.hold();
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/accounts/openfrp/tunnels/203150*", async r => { await hold.wait; await r.continue(); }) });
    const del = `${O("openfrp:203150")} [data-a="del"]`;
    await page.click(del);
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq(await page.textContent(".k-dlg-title"), "删除 OpenFrp 上的隧道「free_one」？", "标题点名");
    t.ok((await page.textContent(".k-dlg-body")).includes("无法恢复"), "写明后果");
    t.eq(await page.locator('.k-dlg [role="switch"]').count(), 0, "没有开关：本来就只在平台上");
    t.eq(await page.evaluate(() => document.activeElement.dataset.key), "cancel", "默认落在取消");
    await page.keyboard.press("Escape");
    await noDialog(page);
    t.eq(t.mock.state.accounts.openfrp.tunnels.length, 2, "取消了什么都不删");
    const seen = record(page, /^\/api\/accounts\/openfrp\/tunnels\/203150$/);
    await page.click(del);
    await ok(page);
    await noDialog(page);
    await t.until(() => seen.length === 1, "发出删除");
    t.ok(await t.turned(page, `${del} .ico`) > 10, "垃圾桶的位置转着");
    await page.click(del);
    await page.waitForTimeout(150);
    t.eq([seen.length, await page.locator("#dialogs .k-dlg").count()], [1, 0], "再点不出确认框、不重复发");
    hold.open();
    await same(t, page, ["隧道 a"], "划掉了");
    await t.until(async () => (await page.locator(".stn-list > *").count()) === 1, "小标题和划掉的行都收干净");
    t.eq([await count(page), await used(page), seen[0][0]], ["1", "已用 1 / 5 条", "DELETE"], "条数");
    t.eq([t.mock.state.tunnels.length, t.mock.state.accounts.openfrp.tunnels.length], [1, 1], "本机的不动");
  },

  "筛着一家时把它平台上的删光：最后一行划完才说「暂无隧道」，筛选回到全部": async t => {
    await t.state({ accounts: both([plat("203150", "only_one", 25567)]), tunnels: [] });
    const page = await t.open("#/settings/tunnels");
    await page.click('.stn-f[data-pf="openfrp"]');
    await page.waitForSelector('.stn-f[data-pf="openfrp"].is-on');
    await same(t, page, ["only_one"], "筛着");
    await page.evaluate(() => { // 记下「暂无隧道」出来的那一刻，那一行还在不在
      window.__cut = [];
      const l = document.querySelector(".stn-list");
      new MutationObserver(() => { const row = !!l.querySelector(".stn-row"), note = !!l.querySelector(".stn-empty"); window.__cut.push([row, note]); }).observe(l, { childList: true });
    });
    await page.click(`${O("openfrp:203150")} [data-a="del"]`);
    await ok(page);
    await t.until(async () => (await page.textContent(".stn-list")) === "暂无隧道", "划完以后");
    t.eq(await page.evaluate(() => window.__cut.filter(([row, note]) => !row && !note).length > 0), true, "先划完、收掉那一行，再出这一句");
    await t.state({ accounts: { openfrp: { tunnels: [] }, natfrp: { tunnels: [plat("700001", "sakura_lobby", 25577)] } } });
    await page.click('[aria-label="刷新樱花穿透账户和隧道"]');
    await same(t, page, ["sakura_lobby"], "回到全部以后，别家的看得到");
    t.eq(await page.locator(".stn-f.is-on").count(), 0, "没有筛着");
  },

  "从平台删除没成：平台拒绝的那条还在；结果不明的报错后重新取一遍": async t => {
    t.allowStatus(502, 504);
    await t.state({ accounts: both([plat("203150", "one", 25567), plat("203151", "two", 25567)]), tunnels: [] });
    await t.state({ accounts: { openfrp: { deleteFail: "platform" } } });
    const page = await t.open("#/settings/tunnels");
    const del = async id => { await page.click(`${O("openfrp:" + id)} [data-a="del"]`); await ok(page); await noDialog(page); };
    await del("203150");
    await t.until(async () => (await page.textContent("#toasts")).includes("删除隧道失败"), "报错");
    await page.waitForSelector(`${O("openfrp:203150")} [data-a="del"]:not([aria-busy])`);
    t.eq(await names(page), ["one", "two"], "没删成的还在，键恢复原样");
    await t.state({ accounts: { openfrp: { deleteFail: "maybe" } } }); // 平台其实删了，没有回音
    await del("203151");
    await same(t, page, ["one"], "重新取过，已经没有了");
    t.ok((await page.textContent("#toasts")).includes("可能已经删了"), "说清说不准：" + (await page.textContent("#toasts")));
  },

  "在官网删掉的：切回窗口就标成「平台上未找到」，不给旧地址；删除只移除本地记录，不出「同时删除」": async t => {
    await t.state({ accounts: both([plat("203117", "mine", 25565), plat("203150", "other", 25567)]), tunnels: [local("a", "203117", { boundInstance: PACK, lastError: "" }), local("b", "203150")] });
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(`${L("a")} .stn-ad`);
    await t.until(async () => (await used(page)) === "已用 2 / 5 条", "取过一次");
    await t.state({ accounts: { openfrp: { tunnels: [plat("203150", "other", 25567)] } } });
    const seen = record(page, /^\/api\/accounts\/openfrp\/tunnels$/);
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.waitForTimeout(200);
    t.eq([seen.length, await pill(page, "a")], [0, "已停止"], "刚取过，切回来不再问平台");
    await page.clock.fastForward(5000);
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await t.until(async () => (await pill(page, "a")) === "平台上未找到", "切回窗口以后标出来");
    t.eq(seen.map(x => x[1]), ["/api/accounts/openfrp/tunnels?refresh=1"], "要的是现在的样子");
    const row = await page.$eval(L("a"), e => [e.querySelector(".stn-ra").textContent, e.querySelector(".stn-r2").textContent, e.querySelector(".stn-r2").className, e.querySelector(".stn-pill").dataset.tip]);
    t.eq(row.slice(0, 3), ["—", "可能已在官网删除，或已更换账户", "stn-r2 is-warn"], "这一行");
    t.eq(row[3], "当前连接的 OpenFrp 账户下没有这条隧道，可能已在官网删除。如更换过账户，原账户的隧道仍可启动。", "悬停说全");
    t.eq([await pill(page, "b"), await used(page), await count(page)], ["已停止", "已用 1 / 5 条", "2"], "还在的不标；账户卡上的条数跟着变");

    const sent = record(page, /^\/api\/tunnels\//);
    await page.click(`${L("a")} [data-a="del"]`);
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq([await page.locator('.k-dlg [role="switch"]').count(), await page.textContent(".k-dlg-body")],
      [0, "当前连接的 OpenFrp 账户下没有这条隧道，此次删除仅移除本地记录。"], "确认框");
    await ok(page);
    await same(t, page, ["隧道 b"], "删掉了");
    t.eq(sent, [["DELETE", "/api/tunnels/a", null]], "只删本机记录，不去动平台");
  },

  "查不到的还能启动（换过账户）：启动了就不标，停下又标；上次的报错在悬停里": async t => {
    await t.state({ accounts: both([]), tunnels: [local("a", "555001", { lastError: "frpc 意外退出" })] });
    const page = await t.open("#/settings/tunnels");
    await t.until(async () => (await pill(page, "a")) === "平台上未找到", "标出来");
    t.ok((await page.getAttribute(`${L("a")} .stn-pill`, "data-tip")).endsWith("\nfrpc 意外退出"), "连着上次的报错");
    await page.click(`${L("a")} [data-a="run"]`);
    await t.until(async () => ["连接中", "运行中"].includes(await pill(page, "a")), "启动了不标");
    await page.click(`${L("a")} [data-a="run"][aria-label^="停止"]:not([aria-busy="true"])`);
    await t.until(async () => (await pill(page, "a")) === "平台上未找到", "停了又标");
  },

  "已绑定的行：停着的能删，运行中的灰着说原因，点别处照旧进联机页": async t => {
    await t.state({ accounts: both([plat("203117", "run", 25565), plat("203150", "idle", 25566)]),
      tunnels: [local("a", "203117", { boundInstance: S, running: true, online: true }), local("b", "203150", { boundInstance: PACK })] });
    const page = await t.open("#/settings/tunnels");
    await page.click(`${L("a")} [data-a="del"]`, { force: true });
    await page.waitForFunction(() => document.querySelector("#tip.is-on, .k-tip")?.textContent.includes("请先停止隧道，再删除"));
    t.eq([await page.locator("#dialogs .k-dlg").count(), await page.evaluate(() => location.hash)], [0, "#/settings/tunnels"], "不出确认框，也不跳走");
    await page.click(`${L("b")} [data-a="del"]`);
    await page.waitForSelector('.k-dlg [role="switch"][aria-checked="true"]');
    t.eq([await page.textContent(".k-dlg-title"), await page.textContent(".k-dlg-extra")], ["删除游戏隧道「隧道 b」？", "同时删除 OpenFrp 上的这条隧道"], "确认框");
    await ok(page);
    await same(t, page, [S], "删掉了，也没有落到下面那一组");
    t.eq([t.mock.state.accounts.lastDelete, t.mock.state.accounts.openfrp.tunnels.length], [{ id: "b" }, 1], "平台上的一起删");
    await t.until(async () => (await used(page)) === "已用 1 / 5 条", "条数");
    await page.click(`${L("a")} .stn-rs`);
    await t.until(() => page.evaluate(() => location.hash.endsWith("/net")), "进联机页");
  },

  "删除绑着的游戏隧道时，同一平台的语音隧道一起删；关掉开关只删本机的，挪到下面一组": async t => {
    await t.state({ accounts: both([plat("203117", "game_one", 25565), plat("203118", "voice_one", 24454, { type: "udp" })]),
      tunnels: [local("g", "203117", { boundInstance: S, platformName: "game_one" }), local("v", "203118", { boundInstance: S, purpose: "voice", running: true, online: true })] });
    const page = await t.open("#/settings/tunnels");
    await page.click(`${L("g")} [data-a="del"]`, { force: true });
    await page.waitForTimeout(200);
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "语音隧道还在运行：先停");
    await t.state({ tunnel: { id: "v", running: false, online: false } });
    await page.waitForSelector(`${L("g")} [data-a="del"]:not([aria-disabled])`, { timeout: 8000 });
    await page.click(`${L("g")} [data-a="del"]`);
    await page.waitForSelector('.k-dlg [role="switch"]');
    t.eq([await page.textContent(".k-dlg-body"), await page.textContent(".k-dlg-extra")], ["关联的语音隧道「隧道 v」也将一并删除。", "同时删除 OpenFrp 上的这两条隧道"], "写明两条");
    await page.click('.k-dlg [role="switch"]');
    await page.waitForSelector('.k-dlg [role="switch"][aria-checked="false"]');
    const sent = record(page, /^\/api\/tunnels\//);
    await ok(page);
    await same(t, page, ["game_one", "voice_one"], "本机的没了，平台上的两条列在下面");
    t.eq(sent.map(x => x.slice(0, 2)), [["DELETE", "/api/tunnels/v"], ["DELETE", "/api/tunnels/g"]], "先语音、后游戏，只删本机的");
    t.eq([t.mock.state.accounts.openfrp.tunnels.length, await used(page)], [2, "已用 2 / 5 条"], "平台上的都在");
  },

  "一起删时游戏隧道没删成：已经删掉的语音隧道收掉，游戏的留着、键恢复原样": async t => {
    t.allowStatus(502);
    await t.state({ accounts: both([plat("203117", "game_one", 25565), plat("203118", "voice_one", 24454, { type: "udp" })]),
      tunnels: [local("g", "203117", { boundInstance: S }), local("v", "203118", { boundInstance: S, purpose: "voice" })] });
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/tunnels/g/with-platform", r => r.fulfill({ status: 502, contentType: "application/json", body: JSON.stringify({ ok: false, error: "OpenFrp 拒绝了这次请求：隧道删除失败" }) })) });
    await page.click(`${L("g")} [data-a="del"]`);
    await page.waitForSelector('.k-dlg [role="switch"]');
    await ok(page);
    await t.until(async () => (await page.textContent("#toasts")).includes("删除隧道失败"), "报错");
    await t.until(async () => (await page.locator(L("v")).count()) === 0, "语音的收掉");
    await page.waitForSelector(`${L("g")} [data-a="del"]:not([aria-busy])`);
    t.eq([await page.locator(".stn-row").count(), t.mock.state.accounts.openfrp.tunnels.length], [1, 1], "游戏的两边都在");
  },

  "读不出来：只多一行带重试，另一家照常；取到过以后再失败留着原来的，自己点的才报": async t => {
    t.allowStatus(502);
    await t.state({ accounts: both([plat("203150", "free_one", 25567)], [plat("700001", "sakura_lobby", 25577)]), tunnels: [local("a", "1")] });
    await t.state({ accounts: { natfrp: { tunnelsFail: true } } });
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.clock.install() });
    await page.waitForSelector('.stn-ge[data-ge="natfrp"]');
    await same(t, page, ["隧道 a", "free_one"], "OpenFrp 的照常");
    t.ok((await page.textContent(".stn-ge")).startsWith("无法读取樱花穿透上的隧道"), "写明哪一家");
    t.ok(await page.getAttribute(".stn-ge > span", "data-tip"), "悬停给原因");
    await t.state({ accounts: { natfrp: { tunnelsFail: false } } });
    await page.click('.stn-ge [data-a="retry"]');
    await same(t, page, ["隧道 a", "free_one", "sakura_lobby"], "重试读出来了");
    t.eq(await page.locator(".stn-ge").count(), 0, "那一行收掉");

    await t.state({ accounts: { natfrp: { tunnelsFail: true } } });
    await page.clock.fastForward(6000);
    const back = page.waitForResponse(r => r.url().includes("/natfrp/tunnels") && r.status() === 502);
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await back;
    await page.waitForTimeout(150);
    t.eq([await page.locator("#toasts .k-toast").count(), (await names(page)).length], [0, 3], "自动取的没取到不说，留着原来的");
    await page.click('[aria-label="刷新樱花穿透账户和隧道"]');
    await t.until(async () => (await page.textContent("#toasts")).includes("无法刷新樱花穿透上的隧道"), "自己点的要说");
    t.eq((await names(page)).length, 3, "还是留着原来的");
  },

  "还在读：很快回来的不闪小标题；过了 0.6 秒才出小标题和转圈；本机一条都没有时写「正在读取」": async t => {
    await t.state({ accounts: both([plat("203150", "free_one", 25567)]), tunnels: [local("a", "1")] });
    let hold = t.hold();
    const setup = async ctx => { await ctx.clock.install(); await ctx.route("**/api/accounts/openfrp/tunnels*", async r => { await hold.wait; await r.continue().catch(() => {}); }); };
    let page = await t.open("#/settings/tunnels", { setup });
    await t.until(async () => (await used(page)) === "已用 1 / 5 条", "账户卡先出来");
    t.eq([await head(page), await pill(page, "a")], [null, "已停止"], "还没读到：不出小标题，也不标");
    await page.clock.fastForward(700);
    await page.waitForSelector(".stn-gh .k-spin");
    hold.open();
    await same(t, page, ["隧道 a", "free_one"], "读到了");
    t.eq([await head(page), await pill(page, "a")], ["平台上的其他隧道1", "平台上未找到"], "小标题换成条数，查不到的标出来");

    await t.state({ tunnels: [] });
    hold = t.hold();
    page = await t.open("#/settings/tunnels", { setup });
    await t.until(async () => (await page.textContent(".stn-list")) === "正在读取平台上的隧道…", "空着时写正在读取，不说「暂无隧道」");
    t.eq(await page.locator(".stn-empty .k-spin").count(), 1, "转着");
    hold.open();
    await same(t, page, ["free_one"], "读到了");
  },

  "断开账户：下面一组和标记都撤掉；断开以前发出的晚到了不写进来；重新连上再取": async t => {
    await t.state({ accounts: both([plat("203150", "free_one", 25567)], [plat("700001", "sakura_lobby", 25577)]), tunnels: [local("a", "1"), { ...local("n", "9"), provider: "natfrp" }] });
    const page = await t.open("#/settings/tunnels");
    await same(t, page, ["隧道 a", "隧道 n", "free_one", "sakura_lobby"], "都列出来");
    const late = t.hold();
    await page.route("**/api/accounts/natfrp/tunnels?refresh=1", async r => { const res = await r.fetch(); await late.wait; await r.fulfill({ response: res }).catch(() => {}); });
    await page.click('[aria-label="刷新樱花穿透账户和隧道"]');
    await page.click('[data-acc="natfrp"] [data-a="disc"]');
    await ok(page);
    await same(t, page, ["隧道 a", "隧道 n", "free_one"], "樱花的收起");
    t.eq([await pill(page, "n"), await pill(page, "a")], ["已停止", "平台上未找到"], "没连着就不知道，不标；另一家照旧");
    late.open();
    await page.waitForTimeout(300);
    t.eq((await names(page)).length, 3, "断开以前的晚到了不算");
    await page.unroute("**/api/accounts/natfrp/tunnels?refresh=1");
    await page.fill('[data-acc="natfrp"] .stn-kin', "mock-sakura-key-123456");
    await page.click('[data-acc="natfrp"] [data-a="skconnect"]');
    await same(t, page, ["隧道 a", "隧道 n", "free_one", "sakura_lobby"], "重新连上，自动列出来");
  },

  "用不了的：HTTP、被封禁的不能绑定并说原因，仍能从平台删除": async t => {
    await t.state({ accounts: both([plat("198806", "my_blog", 8080, { type: "http" })], [plat("700002", "old_test", 25566, { banned: "违反服务条款" })]), tunnels: [] });
    const page = await t.open("#/settings/tunnels");
    await same(t, page, ["my_blog", "old_test"], "也列出来，条数才对得上");
    const why = key => page.getAttribute(`${O(key)} [data-a="bind"]`, "data-tip");
    t.eq([await why("openfrp:198806"), await why("natfrp:700002")], ["此为 HTTP 隧道，游戏联机需使用 TCP 隧道", "这条隧道已被平台封禁：违反服务条款"], "原因");
    t.eq(await page.textContent(`${O("natfrp:700002")} .stn-r2.is-bad`), "这条隧道已被平台封禁：违反服务条款", "封禁的写在行里");
    await page.click(`${O("openfrp:198806")} [data-a="bind"]`, { force: true });
    await page.waitForTimeout(150);
    t.eq(await page.locator(".k-menu").count(), 0, "不出菜单");
    await page.click(`${O("openfrp:198806")} [data-a="del"]`);
    await ok(page);
    await same(t, page, ["old_test"], "删得掉");
    const last = t.mock.state.accounts.lastRemoteDelete;
    t.eq([last.provider, last.proxyId], ["openfrp", "198806"], "删的是它");
  },

  "局域网里打开：不向平台取，也不标；删除仍只删本机记录": async t => {
    await t.state({ local: false, accounts: both([plat("203150", "free_one", 25567)]), tunnels: [local("a", "1")] });
    const seen = [];
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/accounts/openfrp/tunnels*", r => { seen.push(r.request().url()); return r.continue(); }) }); // 首屏发的也要记到
    await page.waitForSelector(L("a"));
    await t.until(async () => (await page.textContent('[data-acc="openfrp"]')).includes("仅可查看连接状态"), "账户卡只读");
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.waitForTimeout(300);
    t.eq([seen.length, await names(page), await pill(page, "a")], [0, ["隧道 a"], "已停止"], "列表只有本机的");
    await page.click(`${L("a")} [data-a="del"]`);
    t.ok((await page.textContent(".k-dlg-body")).includes("局域网访问时仅移除本地的隧道记录"), "说明照旧");
  },

  "自动更新不打断：绑定菜单开着、正在改名时，轮询和切回窗口取来新的，菜单和改名框都留着": async t => {
    await t.state({ accounts: both([plat("203150", "free_one", 25567)]), tunnels: [local("a", "1")] });
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.clock.install() });
    await same(t, page, ["隧道 a", "free_one"], "列出来");
    const pull = async list => {
      await t.state({ accounts: { openfrp: { tunnels: list } } });
      await page.clock.fastForward(6000);
      const got = page.waitForResponse(r => r.url().includes("/openfrp/tunnels"));
      await page.evaluate(() => window.dispatchEvent(new Event("focus")));
      await (await got).finished();
      await page.evaluate(() => new Promise(requestAnimationFrame));
    };
    await page.click(`${O("openfrp:203150")} [data-a="bind"]`);
    await page.waitForSelector(".k-menu-it");
    await pull([plat("203150", "free_one", 25567), plat("203151", "second", 25566)]);
    await same(t, page, ["隧道 a", "free_one", "second"], "新来的排在后面");
    t.ok(await page.evaluate(() => { const b = document.querySelector('[data-o="openfrp:203150"] [data-a="bind"]'); return b.isConnected && b.getAttribute("aria-expanded") === "true" && !!document.querySelector(".k-menu"); }), "菜单还开着，挂在原来那颗键上");
    await page.keyboard.press("Escape");
    await page.click(`${L("a")} .stn-rn[data-a="ren"]`);
    await page.fill(`${L("a")} .stn-ri`, "改到一半");
    await pull([plat("203151", "second", 25566)]);
    await t.until(async () => (await page.locator(O("openfrp:203150")).count()) === 0, "没有了的拿掉");
    t.eq(await page.inputValue(`${L("a")} .stn-ri`), "改到一半", "改名框和打的字都在");
  },

  // ---- 一起删两条 ----
  "游戏隧道在官网删了、语音隧道还在：删除只移除本地记录，不出开关；平台上的语音隧道留着，列到下面": async t => {
    await t.state({ accounts: both([plat("203118", "voice_one", 24454, { type: "udp" })]),
      tunnels: [local("g", "203117", { boundInstance: S }), local("v", "203118", { boundInstance: S, purpose: "voice" })] });
    const page = await t.open("#/settings/tunnels");
    await t.until(async () => (await pill(page, "g")) === "平台上未找到", "游戏的标出来");
    await page.click(`${L("g")} [data-a="del"]`);
    await page.waitForSelector("#dialogs .k-dlg");
    const body = await page.textContent(".k-dlg-body");
    t.ok(body.includes("关联的语音隧道「隧道 v」也将一并删除。") && body.includes("当前连接的 OpenFrp 账户下没有这条隧道，此次删除仅移除本地记录。"), "两句都写明：" + body);
    t.eq(await page.locator('.k-dlg [role="switch"]').count(), 0, "不出「同时删除」");
    const sent = record(page, /^\/api\/tunnels\//);
    await ok(page);
    await same(t, page, ["voice_one"], "本机的两条都没了，平台上的语音隧道列在下面");
    t.eq(sent.map(x => x.slice(0, 2)), [["DELETE", "/api/tunnels/v"], ["DELETE", "/api/tunnels/g"]], "都只删本机记录");
    t.eq(t.mock.state.accounts.openfrp.tunnels.length, 1, "平台上的语音隧道没有动");
  },

  "语音隧道在官网删了、游戏隧道还在：开关只说这一条": async t => {
    await t.state({ accounts: both([plat("203117", "game_one", 25565)]),
      tunnels: [local("g", "203117", { boundInstance: S }), local("v", "203118", { boundInstance: S, purpose: "voice" })] });
    const page = await t.open("#/settings/tunnels");
    await t.until(async () => (await pill(page, "v")) === "平台上未找到", "语音的标出来");
    await page.click(`${L("g")} [data-a="del"]`);
    await page.waitForSelector('.k-dlg [role="switch"]');
    t.eq(await page.textContent(".k-dlg-extra"), "同时删除 OpenFrp 上的这条隧道", "平台上只剩一条");
    await ok(page);
    await t.until(async () => (await page.textContent(".stn-list")) === "暂无隧道", "都删掉了");
    t.eq([t.mock.state.tunnels.length, t.mock.state.accounts.openfrp.tunnels.length], [0, 0], "两边都删了");
  },

  "一起删两条时中途离开：切到别的设置分类、回到首页，第二条照样删掉，没有报错": async t => {
    for (const to of ["#/settings/appearance", "#/"]) {
      await t.state({ accounts: both([plat("203117", "game_one", 25565), plat("203118", "voice_one", 24454, { type: "udp" })]),
        tunnels: [local("g", "203117", { boundInstance: S }), local("v", "203118", { boundInstance: S, purpose: "voice" })] });
      const hold = t.hold(), page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/tunnels/v/with-platform", async r => { await hold.wait; await r.continue(); }) });
      const sent = record(page, /^\/api\/tunnels\/.*with-platform$/);
      await page.click(`${L("g")} [data-a="del"]`);
      await page.waitForSelector('.k-dlg [role="switch"]');
      await ok(page);
      await t.until(() => sent.length === 1, "第一条发出去了");
      await page.evaluate(h => { location.hash = h; }, to);
      await page.waitForSelector(".stn", { state: "detached" });
      hold.open();
      await t.until(() => t.mock.state.tunnels.length === 0, () => `离开到 ${to} 以后两条都删掉，还剩 ${t.mock.state.tunnels.map(x => x.id)}`);
      t.eq(t.mock.state.accounts.openfrp.tunnels.length, 0, "平台上的也都删了");
      await page.waitForTimeout(200);
      t.noErrors();
    }
  },

  "语音隧道正在删的时候去删游戏隧道：不重复发，语音那颗键一直转到删完": async t => {
    await t.state({ accounts: both([plat("203117", "game_one", 25565), plat("203118", "voice_one", 24454, { type: "udp" })]),
      tunnels: [local("g", "203117", { boundInstance: S }), local("v", "203118", { boundInstance: S, purpose: "voice" })] });
    const hold = t.hold(), page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/tunnels/v/with-platform", async r => { await hold.wait; await r.continue(); }) });
    const sent = record(page, /^\/api\/tunnels\/.*with-platform$/);
    await page.click(`${L("v")} [data-a="del"]`);
    await page.waitForSelector('.k-dlg [role="switch"]');
    await ok(page);
    await noDialog(page);
    await t.until(() => sent.length === 1, "语音的发出去了");
    await page.click(`${L("g")} [data-a="del"]`, { force: true });
    await page.waitForTimeout(250);
    if (await page.locator("#dialogs .k-dlg").count()) { await ok(page); await noDialog(page); } // 出了框的，确认以后也不能重复发
    await page.waitForTimeout(250);
    t.eq(sent.filter(x => x[1].includes("/v/")).length, 1, "语音的只发一次");
    t.ok(await page.locator(`${L("v")} [data-a="del"][aria-busy="true"]`).count(), "还没删完，那颗键还转着");
    hold.open();
    await t.until(async () => (await page.locator(L("v")).count()) === 0, "语音的删掉了");
  },

  // ---- 晚到的、变了的 ----
  "删掉以后，删之前发出的那次刷新才回来：不把它带回来（从平台删的、连平台一起删本机的都一样）": async t => {
    for (const mine of [false, true]) {
      await t.state({ accounts: both([plat("203150", "gone_one", 25567), plat("203151", "stays", 25567)]), tunnels: mine ? [local("a", "203150")] : [] });
      const late = t.hold();
      let held = 0;
      const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/accounts/openfrp/tunnels?refresh=1", async r => {
        if (held++) return r.continue();
        const res = await r.fetch(); // 发出那一刻的样子
        await late.wait;
        await r.fulfill({ response: res }).catch(() => {});
      }) });
      const before = mine ? ["隧道 a", "stays"] : ["gone_one", "stays"];
      await same(t, page, before, "列出来");
      await page.click('[aria-label="刷新 OpenFrp 账户和隧道"]');
      await t.until(() => held === 1, "刷新发出去了");
      await page.click(`${mine ? L("a") : O("openfrp:203150")} [data-a="del"]`);
      await ok(page);
      await same(t, page, ["stays"], "删掉了");
      late.open();
      await page.waitForTimeout(900);
      t.eq([await names(page), await used(page)], [["stays"], "已用 1 / 5 条"], "旧的晚到了不算");
    }
  },

  "绑定、删除时才发现凭据失效：账户卡回到未连接，下面一组和标记都撤掉": async t => {
    t.allowStatus(409);
    for (const what of ["bind", "del"]) {
      await t.state({ accounts: both([plat("203150", "free_one", 25567)]), tunnels: [local("a", "1")] });
      const page = await t.open("#/settings/tunnels");
      await same(t, page, ["隧道 a", "free_one"], "列出来");
      await t.state({ accounts: { openfrp: { readFail: "expired" } } }); // 在官网重置了密钥
      await page.click(`${O("openfrp:203150")} [data-a="${what}"]`);
      if (what === "bind") await page.click(`.k-menu-it:has-text("${SNAP}")`);
      else await ok(page);
      await t.until(async () => (await page.textContent('[data-acc="openfrp"]')).includes("未连接"), `${what}：账户卡`);
      await same(t, page, ["隧道 a"], `${what}：平台上的收起`);
      t.eq(await pill(page, "a"), "已停止", `${what}：没连着就不标`);
    }
  },

  "头一次取就发现凭据失效、账户状态又没取到：不会一直转，给重试": async t => {
    t.allowStatus(409, 500);
    await t.state({ accounts: both([plat("203150", "free_one", 25567)]), tunnels: [] });
    await t.state({ accounts: { natfrp: { state: "none" } } });
    let asked = 0, broken = true;
    const page = await t.open("#/settings/tunnels", { setup: async ctx => {
      await ctx.route(/\/api\/accounts$/, r => (asked++ && broken ? r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "内部错误" }) }) : r.continue()));
      await ctx.route("**/api/accounts/openfrp/tunnels*", r => (broken ? r.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ ok: false, error: "OpenFrp 授权已失效，请重新连接", reason: "expired" }) }) : r.continue()));
    } });
    await t.until(async () => (await page.locator(".stn-ge, .stn-list .k-btn").count()) > 0 && (await page.locator(".stn-list .k-spin").count()) === 0, async () => "停下来并给重试：" + (await page.textContent(".stn-list")));
    broken = false;
    await page.click('.stn-list [data-a="retry"]');
    await same(t, page, ["free_one"], "重试以后出来了");
  },

  "绑定菜单开着的时候端口才读到：端口对不上的选不了，不会发出去": async t => {
    await t.state({ accounts: both([plat("203150", "mine", 25567)]), tunnels: [local("a", "203150")] });
    const hold = t.hold(), page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/accounts/openfrp/tunnels*", async r => { await hold.wait; await r.continue().catch(() => {}); }) });
    await page.waitForSelector(`${L("a")} [data-a="bind"]`);
    await page.click(`${L("a")} [data-a="bind"]`);
    await page.waitForSelector(".k-menu-it");
    const sent = record(page, /^\/api\/tunnels\/a$/);
    const got = page.waitForResponse(r => r.url().includes("/openfrp/tunnels"));
    hold.open();
    await (await got).finished();
    await page.waitForTimeout(150);
    const it = page.locator(`.k-menu-it:has-text("${PACK}")`); // 端口 25566，对不上
    if (await it.count()) await it.click({ force: true });
    await page.waitForTimeout(300);
    t.eq([sent.filter(x => x[0] === "PUT").length, t.mock.state.tunnels[0].boundInstance || ""], [0, ""], "没有绑上端口对不上的");
  },

  "两家平台各有一条、同时往同一台服务器绑：第一条还没绑完，第二条就选不了它": async t => {
    await t.state({ accounts: both([plat("203150", "of_one", 25567)], [plat("700001", "nf_one", 25567)]), tunnels: [] });
    const hold = t.hold(), page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/accounts/openfrp/tunnels/import", async r => { await hold.wait; await r.continue(); }) });
    const sent = record(page, /\/tunnels\/import$/);
    await page.click(`${O("openfrp:203150")} [data-a="bind"]`);
    await page.click(`.k-menu-it:has-text("${SNAP}")`);
    await t.until(() => sent.length === 1, "第一条发出去了");
    await page.click(`${O("natfrp:700001")} [data-a="bind"]`);
    await page.waitForSelector(".k-menu-it");
    await page.locator(`.k-menu-it:has-text("${SNAP}")`).click({ force: true });
    await page.waitForTimeout(300);
    t.eq(sent.length, 1, "第二条没有发到同一台服务器上");
    hold.open();
    await t.until(() => t.mock.state.tunnels.length === 1, "第一条绑上了");
  },

  "绑定以后离开设置页再点「撤销」：照样撤销（平台上的、本机的都一样）": async t => {
    for (const mine of [false, true]) {
      await t.state({ accounts: both([plat("203150", "free_one", 25567)]), tunnels: mine ? [local("a", "203150")] : [] });
      const page = await t.open("#/settings/tunnels");
      await same(t, page, [mine ? "隧道 a" : "free_one"], "列出来");
      await page.click(`${mine ? L("a") : O("openfrp:203150")} [data-a="bind"]`);
      await page.click(`.k-menu-it:has-text("${SNAP}")`);
      await same(t, page, [SNAP], "绑上了");
      await page.click(`.stn-row[data-t] .stn-rs`);
      await t.until(() => page.evaluate(() => location.hash.endsWith("/net")), "进了联机页");
      await page.click('.k-toast button:has-text("撤销")');
      await t.until(() => (mine ? !t.mock.state.tunnels[0].boundInstance : t.mock.state.tunnels.length === 0), "撤销了");
      await page.waitForTimeout(150);
      t.noErrors();
    }
  },

  // ---- 在另一个窗口换了账户 ----
  "在另一个窗口换了账户：切回来时卡片和列表一起换成新账户的": async t => {
    await t.state({ accounts: both([], [plat("700001", "a_one", 25567)]), tunnels: [] });
    await t.state({ accounts: { natfrp: { account: "A", overview: { name: "account_a" } } } });
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.clock.install() });
    await same(t, page, ["a_one"], "账户 A 的");
    await t.state({ accounts: { natfrp: { account: "B", overview: { name: "account_b" }, tunnels: [plat("700009", "b_one", 25567), plat("700010", "b_two", 25566)] } } });
    await page.clock.fastForward(6000);
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await same(t, page, ["b_one", "b_two"], "账户 B 的");
    await t.until(async () => (await page.textContent('[data-acc="natfrp"]')).includes("account_b"), "卡片也换成账户 B");
    t.ok(!(await page.textContent('[data-acc="natfrp"]')).includes("account_a"), "不留着账户 A");
  },

  "在另一个窗口换了账户、这边还没发现就去删、去绑：后端按账户标记拒绝，什么都没动，页面换成新账户的": async t => {
    t.allowStatus(409);
    for (const what of ["del", "bind"]) {
      await t.state({ accounts: both([], [plat("700001", "a_one", 25567)]), tunnels: [] });
      await t.state({ accounts: { natfrp: { account: "A", overview: { name: "account_a" } } } });
      const page = await t.open("#/settings/tunnels");
      await same(t, page, ["a_one"], "账户 A 的");
      // 账户 B 里恰好也有编号一样的一条
      await t.state({ accounts: { natfrp: { account: "B", overview: { name: "account_b" }, tunnels: [plat("700001", "b_one", 25567)] } } });
      await page.click(`${O("natfrp:700001")} [data-a="${what}"]`);
      if (what === "bind") await page.click(`.k-menu-it:has-text("${SNAP}")`);
      else await ok(page);
      await t.until(async () => (await page.textContent("#toasts")).includes("账户在这期间被断开或更换"), `${what}：说明没做成`);
      await same(t, page, ["b_one"], `${what}：换成新账户的`);
      await t.until(async () => (await page.textContent('[data-acc="natfrp"]')).includes("account_b"), `${what}：卡片也换了`);
      t.eq([t.mock.state.tunnels.length, t.mock.state.accounts.natfrp.tunnels.length], [0, 1], `${what}：什么都没动`);
    }
  },

  "换了账户，概览和隧道只回来一样：原来账户的另一样先撤下，不和新账户的放在一起": async t => {
    for (const late of ["tunnels", "overview"]) {
      await t.state({ accounts: both([], [plat("700001", "a_one", 25567)]), tunnels: [local("m", "799999", { provider: "natfrp" })] });
      await t.state({ accounts: { natfrp: { account: "A", overview: { name: "account_a" } } } });
      const hold = t.hold();
      let slow = false;
      const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route(`**/api/accounts/natfrp/${late}*`, async r => { if (slow) await hold.wait; await r.continue().catch(() => {}); }) });
      const card = () => page.textContent('[data-acc="natfrp"]');
      await same(t, page, ["隧道 m", "a_one"], "账户 A 的");
      await t.until(async () => (await card()).includes("account_a") && (await pill(page, "m")) === "平台上未找到", "卡片和标记");
      await t.state({ accounts: { natfrp: { account: "B", overview: { name: "account_b" }, tunnels: [plat("700009", "b_one", 25567), plat("799999", "m", 25565)] } } });
      slow = true;
      await page.click('[aria-label="刷新樱花穿透账户和隧道"]');
      if (late === "tunnels") {
        await t.until(async () => (await card()).includes("account_b"), "概览先回来");
        t.eq([await names(page), await pill(page, "m")], [["隧道 m"], "已停止"], "账户 A 的隧道和标记先撤下");
      } else {
        await same(t, page, ["隧道 m", "b_one"], "隧道先回来");
        t.ok(!(await card()).includes("account_a"), "账户 A 的名字先撤下：" + (await card()));
      }
      hold.open();
      await same(t, page, ["隧道 m", "b_one"], `${late} 晚到：都是账户 B 的`);
      await t.until(async () => (await card()).includes("account_b") && (await pill(page, "m")) === "已停止", "卡片和标记也是账户 B 的");
    }
  },

  "同一轮的概览和隧道分属两个账户：不拼在一起，重新取一遍": async t => {
    await t.state({ accounts: both([], [plat("700001", "a_one", 25567)]), tunnels: [] });
    await t.state({ accounts: { natfrp: { account: "A", overview: { name: "account_a" } } } });
    const swapped = t.hold(), got = {};
    const page = await t.open("#/settings/tunnels", { setup: async ctx => {
      // 概览在更换以前就取好了，隧道在更换以后才到后端
      await ctx.route("**/api/accounts/natfrp/overview*", async r => {
        if (got.overview) return r.continue();
        const res = await r.fetch();
        got.overview = true;
        await swapped.wait;
        await r.fulfill({ response: res });
      });
      await ctx.route("**/api/accounts/natfrp/tunnels*", async r => {
        if (!got.tunnels) { got.tunnels = true; await swapped.wait; }
        await r.continue();
      });
    } });
    await t.until(() => got.overview && got.tunnels, "两样都发出去了");
    await t.state({ accounts: { natfrp: { account: "B", overview: { name: "account_b" }, tunnels: [plat("700009", "b_one", 25567)] } } });
    swapped.open();
    await same(t, page, ["b_one"], "账户 B 的隧道");
    await t.until(async () => (await page.textContent('[data-acc="natfrp"]')).includes("account_b"), async () => "卡片也是账户 B 的：" + (await page.textContent('[data-acc="natfrp"]')));
    t.ok(!(await page.textContent('[data-acc="natfrp"]')).includes("account_a"), "不留着账户 A");
  },

  "删掉、绑上以后，之前发出的那次本机列表才回来：不把旧的带回来": async t => {
    for (const what of ["del", "bind"]) {
      await t.state({ accounts: both([plat("203150", "one", 25567)]), tunnels: [local("a", "203150"), local("b", "1", { running: true })] }); // b 在连接中：每秒取一次
      const late = t.hold(), next = t.hold();
      let armed = false, asked = 0;
      const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/tunnels", async r => {
        if (!armed || r.request().method() !== "GET") return r.continue();
        if (asked++) { await next.wait; return r.continue().catch(() => {}); } // 写完以后重新取的：压住，旧的先到
        const res = await r.fetch();
        await late.wait;
        await r.fulfill({ response: res }).catch(() => {});
      }) });
      await same(t, page, ["隧道 a", "隧道 b"], "列出来");
      armed = true;
      await t.until(() => asked === 1, "一次轮询发出去了");
      await page.click(`${L("a")} [data-a="${what}"]`);
      if (what === "del") await ok(page);
      else await page.click(`.k-menu-it:has-text("${SNAP}")`);
      const want = what === "del" ? ["隧道 b"] : [SNAP, "隧道 b"]; // 绑上以后行名是服务器的名字
      await same(t, page, want, `${what}：做完了`);
      late.open();
      await page.waitForTimeout(300);
      t.eq(await names(page), want, `${what}：旧的晚到了不算`);
      next.open();
      await page.waitForTimeout(150);
      await same(t, page, want, `${what}：重新取到的也一样`);
    }
  },

  "概览里的条数和列表对不上（两样的缓存时限不同）：卡片上的「已用」以列表为准，谁先回来都一样": async t => {
    for (const late of ["tunnels", "overview"]) {
      await t.state({ accounts: both([plat("203150", "one", 25567), plat("203151", "two", 25567)]), tunnels: [] });
      const hold = t.hold();
      const page = await t.open("#/settings/tunnels", { setup: async ctx => {
        await ctx.route("**/api/accounts/openfrp/overview*", async r => { // 后端给概览算条数用的是早一点的列表
          const res = await r.fetch(), body = await res.json();
          body.data.tunnelsOnPlatform = 1;
          if (late === "overview") await hold.wait;
          await r.fulfill({ response: res, json: body }).catch(() => {});
        });
        if (late === "tunnels") await ctx.route("**/api/accounts/openfrp/tunnels*", async r => { await hold.wait; await r.continue().catch(() => {}); });
      } });
      if (late === "tunnels") await t.until(async () => (await used(page)) === "已用 1 / 5 条", "列表没到以前照概览的写");
      else await same(t, page, ["one", "two"], "列表先到");
      hold.open();
      await same(t, page, ["one", "two"], `${late} 晚到：列表`);
      await t.until(async () => (await used(page)) === "已用 2 / 5 条", async () => `${late} 晚到：以列表为准，是 ${await used(page)}`);
    }
  },

  "同一家平台上接着删下一条：排着队删，不报「正在处理另一条」；另一家不用等": async t => {
    await t.state({ accounts: both([plat("203150", "one", 25567), plat("203151", "two", 25567), plat("203152", "three", 25567)], [plat("700001", "nf", 25577)]), tunnels: [local("a", "203152")] });
    const hold = t.hold();
    const page = await t.open("#/settings/tunnels", { setup: ctx => ctx.route("**/api/accounts/openfrp/tunnels/203150*", async r => { await hold.wait; await r.continue(); }) });
    const sent = [];
    page.on("request", r => { if (r.method() === "DELETE") sent.push(new URL(r.url()).pathname.replace("/api/", "")); });
    const del = async sel => { await page.click(`${sel} [data-a="del"]`); await ok(page); await noDialog(page); };
    await del(O("openfrp:203150"));
    await t.until(() => sent.length === 1, "第一条发出去了");
    await del(O("openfrp:203151"));
    await del(L("a")); // 连平台一起删的也要排
    await page.waitForTimeout(200);
    t.eq(sent, ["accounts/openfrp/tunnels/203150"], "前一条没回来，后面的先不发");
    t.eq([await page.locator(`${O("openfrp:203151")} [data-a="del"][aria-busy="true"]`).count(), await page.locator(`${L("a")} [data-a="del"][aria-busy="true"]`).count()], [1, 1], "排着队的也转着");
    await del(O("natfrp:700001"));
    await t.until(() => sent.includes("accounts/natfrp/tunnels/700001"), "另一家不用等");
    hold.open();
    await t.until(async () => (await page.textContent(".stn-list")) === "暂无隧道", async () => "都删掉了：" + (await page.textContent(".stn-list")));
    t.eq(sent.filter(x => x.includes("openfrp") || x.startsWith("tunnels/")), ["accounts/openfrp/tunnels/203150", "accounts/openfrp/tunnels/203151", "tunnels/a/with-platform"], "按确认的先后");
    t.eq(await page.locator("#toasts .k-toast").count(), 0, "没有报错");
    t.eq([t.mock.state.tunnels.length, t.mock.state.accounts.openfrp.tunnels.length, t.mock.state.accounts.natfrp.tunnels.length], [0, 0, 0], "平台上和本机都没有了");
  },

  "删除被拒、账户没有变：重新取的时候卡片和列表留着，不先清空": async t => {
    t.allowStatus(409);
    await t.state({ accounts: both([plat("203150", "one", 25567), plat("203151", "two", 25567)]), tunnels: [] });
    const hold = t.hold();
    let refused = false;
    const page = await t.open("#/settings/tunnels", { setup: async ctx => {
      await ctx.route("**/api/accounts/openfrp/tunnels/203150*", r => { refused = true; return r.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ ok: false, error: "这条隧道正在 MineDeck 中使用（「刚导入的」），请刷新后在「全部隧道」中删除" }) }); });
      await ctx.route(/\/api\/accounts(\/openfrp\/(overview|tunnels))?(\?|$)/, async r => { if (refused) await hold.wait; await r.continue().catch(() => {}); });
    } });
    await same(t, page, ["one", "two"], "列出来");
    await t.until(async () => (await used(page)) === "已用 2 / 5 条", "卡片也取到了");
    await page.click(`${O("openfrp:203150")} [data-a="del"]`);
    await ok(page);
    await t.until(async () => (await page.textContent("#toasts")).includes("正在 MineDeck 中使用"), "说明原因");
    await page.waitForTimeout(150);
    t.eq([await names(page), await used(page)], [["one", "two"], "已用 2 / 5 条"], "还在重新取：原来的留着");
    hold.open();
    await page.waitForTimeout(250);
    t.eq([await names(page), await used(page)], [["one", "two"], "已用 2 / 5 条"], "取回来以后");
  },
};
