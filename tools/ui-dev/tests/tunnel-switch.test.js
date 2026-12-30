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
  boundInstance: name, running: true, online: true, autoStart: true, publicAddr: "frp.example.com:30001",
});
const tunnel = (t, id) => t.mock.state.tunnels.find(x => x.id === id);
const original = x => x.boundInstance === name && x.running && x.autoStart;
const closed = t => ["custom-game", "custom-voice"].every(id => !tunnel(t, id).running && !tunnel(t, id).autoStart);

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
  const port = close ? 30001 : 30077; // 关闭时两条一起恢复；改端口时只撤语音的，游戏照新端口开着
  await t.until(() => original(tunnel(t, "custom-game")) && tunnel(t, "custom-game").remotePort === port &&
    original(tunnel(t, "custom-voice")) && tunnel(t, "custom-voice").remotePort === 30001, "语音恢复原来的端口并运行");
  if (!close) await t.until(async () => (await page.textContent("body")).includes("自建 frps 隧道已启动，但语音隧道未能一起启动"), "说明是语音没起来");
}

async function leave(page) {
  await page.evaluate(() => { location.hash = "#/"; });
  await page.waitForSelector(".np-vcard", { state: "detached" });
}

async function comeBack(page) {
  await page.evaluate(h => { location.hash = h; }, "#/inst/" + encodeURIComponent(name) + "/net");
  await page.waitForSelector(".np-vcard");
}

// 离开页面不撤销已经点下去的操作：剩下的几步在后台照样做完。
async function leaveMidway(t, page, slow, done, why) {
  await page.route("**/api/tunnels/" + slow, async route => {
    const response = await route.fetch();
    await new Promise(r => setTimeout(r, 300));
    await route.fulfill({ response });
  });
  const sent = page.waitForRequest(r => r.method() !== "GET" && new URL(r.url()).pathname.startsWith("/api/tunnels/"));
  await page.click(slow.includes("start") ? ".nt-act-btn" : ".np-frps-foot button");
  await sent;
  await page.evaluate(() => { location.hash = "#/"; });
  await page.waitForSelector(".np-frpp, .nt-act-btn", { state: "detached" });
  await t.until(done, why);
  await page.waitForTimeout(400);
  t.ok(done(), why + "，之后也没有被撤回");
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
  "改公网端口时语音隧道启动失败，只撤语音的改动，游戏用新端口": t => rejectVoice(t, false),
  "手动保存与隧道相同的语音地址后，关闭自建 frps 时仍然保留": async t => {
    const addr = custom("voice").publicAddr;
    await t.state({ music: { inst: { [name]: { svc: true, voiceFound: true, voicePort: 24454, voiceHost: addr, voiceHostWritten: addr } } } });
    const page = await openNet(t, [custom("game"), custom("voice")]);
    await page.waitForSelector(".nt-fvoice .nt-fv-st");
    // 另一窗口按原值手动保存。联机页关闭时要重新读取归属。
    const result = await page.evaluate(async ([inst, value]) => {
      const res = await fetch("/api/instances/" + encodeURIComponent(inst) + "/music/voicehost", {
        method: "PUT", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: JSON.stringify({ value }),
      });
      return res.json();
    }, [name, addr]);
    t.ok(result.ok && !result.data.changed, "只改维护方式，地址不变");
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => closed(t), "游戏和语音隧道已停用");
    await page.waitForSelector(".np-frps-foot button:enabled", { state: "attached" });
    t.eq(t.mock.state.music.inst[name].voiceHost, addr, "保留手填地址");
  },
  "关闭自建 frps 途中离开页面，两条隧道照样关掉，语音地址一起清空": async t => {
    const page = await openNet(t, [custom("game"), custom("voice")]);
    await t.state({ music: { inst: { [name]: { svc: true, voiceFound: true, voicePort: 24454, voiceHost: "frp.example.com:30001", voiceHostWritten: "frp.example.com:30001" } } } });
    await page.click(".np-frpp .k-sw");
    await leaveMidway(t, page, "custom-game/stop", () => closed(t) && !t.mock.state.music.inst[name].voiceHost, "两条都停止且不再跟随，语音地址已清空");
  },
  "关闭自建 frps 途中离开再回来，做完以前不能再改，做完以后两条都关着": async t => {
    const page = await openNet(t, [custom("game"), custom("voice")]);
    let release, held = false;
    const gate = new Promise(resolve => { release = resolve; });
    await page.route("**/api/tunnels/custom-game/stop", async route => {
      const response = await route.fetch();
      if (!held) { held = true; await gate; }
      await route.fulfill({ response });
    });
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => !tunnel(t, "custom-game").running, "游戏隧道已停止，响应还没有回来");
    await leave(page);
    await comeBack(page);
    const save = page.locator(".np-frps-foot button");
    try {
      // 再关一次。键没有拦住的话，两组修改会同时进行，先点的那一组最后把隧道恢复成开着
      await page.click(".np-frpp .k-sw");
      const blocked = await save.isDisabled();
      await save.evaluate(b => b.click());
      await page.waitForTimeout(500);
      t.ok(blocked, "上一次的修改做完以前，保存键不能点");
    } finally {
      release();
    }
    await t.until(() => closed(t), "先点的那一次照样做完");
    await page.waitForTimeout(400);
    t.ok(closed(t), "两条都关着，没有被恢复");
    await t.until(async () => !(await save.isDisabled()), "做完以后可以再改");
  },
  "第一次用平台，启动途中离开页面，隧道仍绑定并运行": async t => {
    const page = await openNet(t, []);
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    const added = () => t.mock.state.tunnels.find(x => x.provider === "openfrp");
    await leaveMidway(t, page, "*/start", () => !!added() && added().boundInstance === name && added().running, "新隧道仍绑定并运行");
  },
  "从自建 frps 切换到平台，启动失败时原隧道不动，在卡片上重试成功后再换下来，不再多建": async t => {
    const page = await openNet(t, [custom("game"), custom("voice")]);
    const rejected = await rejectOnce(t, page, "*/start");
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    await page.click(".nt-act-btn");
    await t.until(rejected, "已尝试启动新平台隧道");
    const added = () => t.mock.state.tunnels.filter(x => x.provider === "openfrp");
    await t.until(async () => (await page.textContent("body")).includes("隧道已创建，但自动启动失败"), "说明是启动没成");
    t.ok(added().length === 1 && added()[0].boundInstance === name && !added()[0].running, "新隧道仍绑着这台服务器");
    t.ok(["custom-game", "custom-voice"].every(id => original(tunnel(t, id))), "自建游戏和语音仍可用");
    t.eq(t.mock.state.accounts.lastDelete, null, "没有删除平台记录");
    await leave(page);
    await comeBack(page);
    await page.click('button:has-text("启动隧道")');
    await t.until(() => added()[0].running, "在卡片上重试即可启动");
    await t.until(() => closed(t) && ["custom-game", "custom-voice"].every(id => !tunnel(t, id).boundInstance), "重试成功以后，原来的自建游戏和语音停止并解绑");
    t.eq(added().length, 1, "没有在平台上多建一条");
  },
  "从自建 frps 切换到平台，解绑原隧道失败时恢复原样，在卡片上重试成功后再换下来": async t => {
    const page = await openNet(t, [custom("game"), custom("voice")]);
    const rejected = await rejectOnce(t, page, "custom-game");
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    await page.click(".nt-act-btn");
    await t.until(rejected, "已尝试解绑原来的自建隧道");
    const added = () => t.mock.state.tunnels.find(x => x.provider === "openfrp");
    await t.until(() => !added().running && ["custom-game", "custom-voice"].every(id => original(tunnel(t, id))), "新隧道停下，自建游戏和语音恢复");
    await page.click('button:has-text("启动隧道")');
    await t.until(() => added().running && closed(t) && ["custom-game", "custom-voice"].every(id => !tunnel(t, id).boundInstance), "重试成功以后换下原来的隧道");
  },
  "隧道还在启动时离开再回来，不能删除，做完以后可以": async t => {
    const page = await openNet(t, []);
    let release;
    const gate = new Promise(resolve => { release = resolve; });
    await page.route("**/api/tunnels/*/start", async route => {
      await gate;
      await route.continue();
    });
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    const started = page.waitForRequest(r => new URL(r.url()).pathname.endsWith("/start"));
    await page.click(".nt-act-btn");
    await started;
    await leave(page);
    await comeBack(page);
    const del = async () => {
      await page.click('[aria-label="更多隧道操作"]');
      await page.click("text=删除隧道…");
    };
    try {
      await del();
      await t.until(async () => (await page.textContent("body")).includes("正在修改隧道，请稍后再删除"), "说明正在修改");
      t.eq(await page.getByText("删除游戏隧道「").count(), 0, "没有弹出删除确认");
    } finally {
      release();
    }
    const added = () => t.mock.state.tunnels.find(x => x.provider === "openfrp");
    await t.until(() => added().running, "先点的启动照样做完");
    await t.until(async () => !(await page.locator('button:has-text("停止隧道")').isDisabled()), "做完以后可以再改");
    await del();
    await page.getByText("删除游戏隧道「").waitFor();
  },
  "从平台切换到自建 frps，等待端口映射时离开联机页会停止试连": t => leaveTrial(t, false),
  "从平台切换到自建 frps，启动已生效、响应在离开后才返回时也会停止试连": t => leaveTrial(t, true),
};
