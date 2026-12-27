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

module.exports = {
  "从平台切换到自建 frps，等待端口映射时离开联机页会停止试连": t => leaveTrial(t, false),
  "从平台切换到自建 frps，启动已生效、响应在离开后才返回时也会停止试连": t => leaveTrial(t, true),
};
