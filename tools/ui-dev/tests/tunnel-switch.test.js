// 联机页的多步修改。只拦截要模拟失败或晚到的那一步，其他请求走仿真后端。
"use strict";

const name = "机械动力整合包";
const platform = purpose => ({
  id: purpose, name: purpose, provider: "openfrp", purpose, proxyId: purpose === "game" ? "42" : "43",
  boundInstance: name, running: true, online: true, autoStart: true,
});
const custom = purpose => ({
  id: "custom-" + purpose, name: "custom-" + purpose, provider: "custom", purpose,
  proto: purpose === "game" ? "tcp" : "udp", localPort: purpose === "game" ? 25565 : 24454, remotePort: 30001,
  boundInstance: name, running: true, online: true, autoStart: true,
});
const tunnel = (t, id) => t.mock.state.tunnels.find(x => x.id === id);
const original = x => x.boundInstance === name && x.running && x.autoStart;

async function openNet(t, tunnels) {
  await t.state({
    accounts: { openfrp: { state: "connected" } },
    stage3: { frps: { addr: "frp.example.com", port: 7000 } },
    tunnels,
  });
  return t.open("#/inst/" + encodeURIComponent(name) + "/net");
}

async function openTrial(t, addrDelay) {
  const page = await openNet(t, [platform("game"), platform("voice"),
    { ...custom("game"), running: false, online: false, autoStart: false, addrDelay }]);
  await page.click('.np-vcard[data-via="lan"]');
  await page.click(".np-frpp .k-sw");
  await page.fill(".np-frps-sec input", "30001");
  return page;
}

async function leaveTrial(t, delayStart) {
  const page = await openTrial(t, 12000);
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  if (delayStart) {
    await page.route("**/api/tunnels/custom-game/start", async route => {
      const response = await route.fetch();
      await gate;
      await route.fulfill({ response });
    });
  }
  try {
    await page.click(".np-frps-foot button");
    await t.until(() => tunnel(t, "custom-game").running, "试连进程已启动");
    if (!delayStart) await page.waitForResponse(r => new URL(r.url()).pathname === "/api/tunnels" && r.request().method() === "GET");
    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".np-frpp", { state: "detached" });
  } finally {
    release();
  }
  await t.until(() => !tunnel(t, "custom-game").running, "离开联机页后停止本次试连");
  t.ok(!tunnel(t, "custom-game").autoStart, "试连不会跟随下次开服");
  t.ok(["game", "voice"].every(id => original(tunnel(t, id))), "原平台两条隧道都保持绑定、运行和跟随");
}

async function rejectOnce(t, page, pattern) {
  t.allowStatus(400);
  // 保持路由到测试结束。Playwright 处理一次就撤掉路由时，可能截断紧接着发出的恢复请求。
  let rejected = false;
  await page.route("**/api/tunnels/" + pattern, async route => {
    if (rejected) return route.continue();
    rejected = true;
    await route.fulfill({ status: 400, json: { ok: false, error: "模拟隧道修改失败" } });
  });
  return () => rejected;
}

async function rejectUnbind(t, id) {
  const page = await openTrial(t, 10);
  const rejected = await rejectOnce(t, page, id);
  const touched = [];
  page.on("request", r => {
    const path = new URL(r.url()).pathname;
    if (r.method() !== "GET" && path.startsWith("/api/tunnels/voice")) touched.push(path);
  });
  await page.click(".np-frps-foot button");
  await t.until(rejected, "已尝试解绑旧隧道");
  await t.until(() => ["game", "voice"].every(k => original(tunnel(t, k))) &&
    !tunnel(t, "custom-game").running && !tunnel(t, "custom-game").autoStart, "失败后试连已停止，原平台仍可用");
  if (id === "game") t.eq(touched, [], "解绑游戏隧道失败后不再处理语音");
}

async function rejectVoice(t, close) {
  const page = await openNet(t, [custom("game"), custom("voice")]);
  const rejected = await rejectOnce(t, page, close ? "custom-voice/autostart" : "custom-voice/start");
  if (close) await page.click(".np-frpp .k-sw");
  else await page.fill(".np-frps-sec input", "30077");
  await page.click(".np-frps-foot button");
  await t.until(rejected, "已尝试修改语音隧道");
  await t.until(() => ["custom-game", "custom-voice"].every(id => {
    const x = tunnel(t, id);
    return original(x) && x.remotePort === 30001;
  }), "两条隧道都恢复原先的运行、绑定、跟随和端口");
  if (!close) t.eq(await page.inputValue(".np-frps-sec input"), "30077", "保留未保存的端口");
}

module.exports = {
  "试连过程中在另一窗口改绑，原页面不能停止或改回新绑定": async t => {
    const page = await openTrial(t, 1200);
    await page.click(".np-frps-foot button");
    await t.until(() => tunnel(t, "custom-game").running, "试连已开始");
    await t.state({ tunnel: { id: "custom-game", boundInstance: "别的服", remotePort: 31666 } });
    await page.waitForSelector(".k-toast");
    const next = tunnel(t, "custom-game");
    t.ok(next.running && next.boundInstance === "别的服" && next.remotePort === 31666, "保留另一窗口的修改");
    t.ok(["game", "voice"].every(id => original(tunnel(t, id))), "旧平台不受影响");
  },
  "解绑平台游戏隧道失败时不再操作语音，原游戏隧道重新启动": t => rejectUnbind(t, "game"),
  "解绑平台语音隧道失败时恢复已解绑的游戏隧道和原语音隧道": t => rejectUnbind(t, "voice"),
  "关闭自建 frps 时语音跟随修改失败，两条隧道一起恢复": t => rejectVoice(t, true),
  "改公网端口时语音隧道启动失败，游戏和语音端口都还原": t => rejectVoice(t, false),
  "从自建 frps 切换到平台，启动失败时保留原隧道和平台记录": async t => {
    const page = await openNet(t, [custom("game"), custom("voice")]);
    const rejected = await rejectOnce(t, page, "*/start");
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    await page.click(".nt-act-btn");
    await t.until(rejected, "已尝试启动新平台隧道");
    const added = () => t.mock.state.tunnels.find(x => x.provider === "openfrp");
    await t.until(() => added() && !added().boundInstance && !added().autoStart && !added().running, "保留新平台记录并撤销本机绑定");
    t.ok(["custom-game", "custom-voice"].every(id => original(tunnel(t, id))), "自建游戏和语音仍可用");
    t.eq(t.mock.state.accounts.lastDelete, null, "没有删除平台记录");
  },
  "从平台切换到自建 frps，等待端口映射时离开联机页会停止试连": t => leaveTrial(t, false),
  "从平台切换到自建 frps，启动已生效、响应在离开后才返回时也会停止试连": t => leaveTrial(t, true),
};
