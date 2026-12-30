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

async function openNet(t, tunnels, options) {
  await t.state({
    accounts: { openfrp: { state: "connected" } },
    stage3: { frps: { addr: "frp.example.com", port: 7000 } },
    tunnels,
  });
  return t.open("#/inst/" + encodeURIComponent(name) + "/net", options);
}

async function openTrial(t, addrDelay) {
  const page = await openNet(t, [platform("game"), platform("voice"),
    { ...custom("game"), running: false, online: false, autoStart: false, addrDelay }]);
  await page.click('.np-vcard[data-via="lan"]');
  await page.click(".np-frpp .k-sw");
  await page.fill(".np-frps-sec input", "30001");
  return page;
}

async function leaveTrial(t, delayResponse) {
  const page = await openTrial(t, 1000);
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  if (delayResponse) {
    await page.route("**/api/tunnels/game/switch", async route => {
      const response = await route.fetch();
      await gate;
      await route.fulfill({ response });
    });
  }
  try {
    await page.click(".np-frps-foot button");
    await t.until(() => tunnel(t, "custom-game").running, "试连进程已启动");
    t.ok(original(tunnel(t, "game")), "上线前不能停止原游戏隧道");
    await leave(page);
  } finally {
    release();
  }
  await t.until(() => tunnel(t, "custom-game").online && tunnel(t, "custom-game").autoStart &&
    !tunnel(t, "game").boundInstance && !tunnel(t, "voice").boundInstance, "离开后由后台任务继续完成切换");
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
  const page = await openTrial(t, 100);
  t.mock.state.stage4.switchFailure = id;
  await page.click(".np-frps-foot button");
  await t.until(() => !!t.mock.state.stage4.lastSwitch, "提交后台切换任务");
  await page.waitForSelector(".k-toast");
  t.ok(["game", "voice"].every(k => original(tunnel(t, k))) &&
    !tunnel(t, "custom-game").running && !tunnel(t, "custom-game").autoStart, "保存失败时原平台游戏和语音均保持原样");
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

// 从自建切向平台失败并重新打开页面。平台记录还在，当前游戏隧道仍是自建的那条。
async function pendingPlatform(t) {
  await t.state({ accounts: { natfrp: { state: "connected" } } });
  const pending = { ...platform("game"), nodeId: 12, running: false, online: false, autoStart: false, switchFrom: "custom-game", lastError: "试连失败" };
  const page = await openNet(t, [custom("game"), custom("voice"), pending]);
  await page.waitForSelector(".nt-card .nt-card-foot");
  return page;
}

async function replacePending(t, samePlatform) {
  const page = await pendingPlatform(t);
  if (samePlatform) {
    await page.click('.nt-card-acts button:has-text("更换节点")');
    await page.click('.np-nd[data-node="17"]');
  } else {
    await page.click('.np-vcard[data-via="natfrp"]');
    await page.click('.np-nd[data-node="5"]');
  }
  const request = page.waitForRequest(r => r.method() === "POST" && /\/(move|switch)$/.test(new URL(r.url()).pathname));
  await page.click(".nt-act-btn");
  const sent = await request;
  t.eq(new URL(sent.url()).pathname, "/api/tunnels/custom-game/switch", "从仍在用的自建隧道切换");
  t.eq(sent.postDataJSON().replaceId, "game", "明确替换上一次失败的记录");
  await t.until(() => closed(t) && !tunnel(t, "custom-game").boundInstance, "新节点上线后停掉原游戏和语音隧道");
  const active = t.mock.state.tunnels.filter(x => x.boundInstance === name && x.running && x.purpose !== "voice");
  t.ok(active.length === 1 && active[0].online && active[0].provider === (samePlatform ? "openfrp" : "natfrp"), "只启用本次选择的目标");
  t.ok(!tunnel(t, "game").boundInstance && !tunnel(t, "game").switchFrom, "上次尝试的本机记录已解绑");
  t.eq(t.mock.state.accounts.lastDelete, null, "不删除平台记录");
}

module.exports = {
  "平台试连失败后改选节点仍通过原自建隧道切换": t => replacePending(t, true),
  "平台试连失败后改用另一平台仍通过原自建隧道切换": t => replacePending(t, false),
  "平台试连失败后不能直接开启跟随，仍能保存原自建端口": async t => {
    const page = await pendingPlatform(t);
    const sw = page.locator(".nt-card:not(.nt-voice-card) .nt-card-foot .k-sw");
    const disabled = await sw.getAttribute("aria-disabled");
    await page.click('.np-vcard[data-via="lan"]');
    await page.locator('.np-frpp input[aria-label="公网端口"]').first().fill("30077");
    await page.click(".np-frps-foot button");
    await t.until(() => !!t.mock.state.stage4.lastSwitch || tunnel(t, "custom-game").remotePort === 30077, "提交端口修改");
    t.ok(!t.mock.state.stage4.lastSwitch, "没有把未接管的目标当作原隧道");
    t.eq(disabled, "true", "待重试的记录不能开启跟随");
    await t.until(() => original(tunnel(t, "custom-game")) && original(tunnel(t, "custom-voice")) &&
      tunnel(t, "custom-voice").remotePort === 30077, "原自建游戏和关联语音都能修改");
  },
  "平台隧道创建期间离开再返回仍需等待当前任务": async t => {
    const page = await openNet(t, [custom("game")]);
    let release;
    t.mock.state.stage4.switchPrepare = new Promise(resolve => { release = resolve; });
    try {
      await page.click('.np-vcard[data-via="openfrp"]');
      await page.click('.np-nd[data-node="12"]');
      await page.click(".nt-act-btn");
      await t.until(() => !!t.mock.state.stage4.lastSwitch, "已提交切换");
      await leave(page);
      await comeBack(page);
      t.eq(t.mock.state.tunnels.length, 1, "平台还没返回，没有试连目标");
      t.ok(await page.locator(".np-frps-foot button").isDisabled(), "准备期间不能再改原隧道");
    } finally {
      release();
    }
    await t.until(() => !tunnel(t, "custom-game").boundInstance, "切换完成");
    await t.until(async () => !(await page.locator(".np-frps-foot button").isDisabled()), "完成后解除忙碌状态");
  },
  "切回自建时仅恢复同端口的全局语音": async t => {
    const page = await openNet(t, [platform("game"), { ...custom("game"), running: false, online: false, autoStart: false },
      { ...custom("voice"), running: false, online: false, autoStart: false }]);
    await page.click('.np-vcard[data-via="lan"]');
    await page.click(".np-frpp .k-sw");
    await page.fill(".np-frps-sec input", "30077");
    await page.click(".np-frps-foot button");
    await t.until(() => tunnel(t, "custom-game").online && !tunnel(t, "game").boundInstance, "游戏已切换");
    const voice = tunnel(t, "custom-voice");
    t.ok(original(voice) && voice.remotePort === 30077, "关联语音随游戏改端口并恢复启动");
  },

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
  "切到平台要等本次上线，单独设置的自建语音隧道保留": async t => {
    const own = { ...custom("voice"), serverAddr: "own.example.com", serverPort: 7000 };
    const page = await openNet(t, [custom("game"), own]);
    const writes = [];
    page.on("request", r => {
      const path = new URL(r.url()).pathname;
      if (r.method() !== "GET" && /\/(tunnels|accounts)\//.test(path)) writes.push(path);
    });
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await page.click(".nt-act-btn");
    const next = () => t.mock.state.tunnels.find(x => x.provider === "openfrp");
    await t.until(() => next()?.running, "已开始试连");
    t.ok(!next().online && original(tunnel(t, "custom-game")), "启动进程不能视为上线");
    await t.until(() => next().online && !tunnel(t, "custom-game").boundInstance, "上线后交接");
    t.ok(original(tunnel(t, "custom-voice")), "保留单独设置的语音隧道");
    t.eq(writes, ["/api/tunnels/custom-game/switch"], "页面只提交一个任务");
  },
  "第一次用平台，启动途中离开页面，隧道仍绑定并运行": async t => {
    const page = await openNet(t, []);
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    const added = () => t.mock.state.tunnels.find(x => x.provider === "openfrp");
    await leaveMidway(t, page, "*/start", () => !!added() && added().boundInstance === name && added().running, "新隧道仍绑定并运行");
  },
  "局域网设备可从平台切到自建 frps，不能切回平台": async t => {
    await t.state({ local: false });
    const page = await openNet(t, [platform("game")]);
    await page.click('.np-vcard[data-via="lan"]');
    await page.click(".np-frpp .k-sw");
    await page.fill(".np-frps-sec input", "30001");
    const saved = page.waitForResponse("**/api/tunnels/game/switch");
    await page.click(".np-frps-foot button");
    t.eq((await saved).status(), 200, "局域网会话应能提交自建隧道切换");
    const current = () => t.mock.state.tunnels.find(x => x.provider === "custom" && x.boundInstance === name);
    await t.until(() => current()?.online && !tunnel(t, "game").boundInstance, "自建映射已上线并接管");
    const denied = await fetch(t.url("/api/tunnels/" + current().id + "/switch"), {
      method: "POST", body: JSON.stringify({ inst: name, provider: "openfrp", node: 12 }),
    });
    t.eq(denied.status, 403, "切到平台仍需账户操作权限");
  },
  "切换平台失败时，联机页按任务的提示编号显示译文": async t => {
    const page = await openNet(t, [custom("game")], { lang: "en" });
    await page.route("**/api/tasks/task-tunnel-move-*", route => route.fulfill({ json: { ok: true, data: {
      ended: true, error: "HTTP 503", errHint: "隧道状态已改变，请重试", errHintMsg: { id: "detail.address.changed" },
    } } }));
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await page.click(".nt-act-btn");
    await page.locator(".k-toast").filter({ hasText: "Couldn’t switch platforms" }).filter({ hasText: "Tunnel status changed. Try again." }).waitFor();
  },
  "从自建 frps 切换到平台，启动失败时原隧道不动，在卡片上重试成功后再换下来，不再多建": async t => {
    const page = await openNet(t, [custom("game"), custom("voice")]);
    t.mock.state.stage4.switchFailure = "start";
    await page.route("**/api/tasks/task-tunnel-move-*", async route => {
      const response = await route.fetch();
      const json = await response.json();
      if (json.data?.error) Object.assign(json.data, {
        error: "新隧道启动失败，已保留原隧道：frpc HTTP 503",
        errHint: "请检查网络，下次启动隧道会自动再试下载",
      });
      await route.fulfill({ response, json });
    });
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    await page.click(".nt-act-btn");
    await t.until(() => !!t.mock.state.stage4.lastSwitch, "已提交后台切换任务");
    const added = () => t.mock.state.tunnels.filter(x => x.provider === "openfrp");
    await t.until(() => !!added()[0]?.lastError && !added()[0].switchTask, "说明是启动没成");
    await page.locator(".k-toast").filter({ hasText: "切换平台失败（原隧道保持不变）：请检查网络，下次启动隧道会自动再试下载" }).waitFor();
    t.ok(added().length === 1 && added()[0].boundInstance === name && !added()[0].running, "新隧道仍绑着这台服务器");
    t.ok(["custom-game", "custom-voice"].every(id => original(tunnel(t, id))), "自建游戏和语音仍可用");
    t.eq(t.mock.state.accounts.lastDelete, null, "没有删除平台记录");
    t.mock.state.stage4.switchFailure = "";
    await page.reload();
    await page.click('button:has-text("启动隧道")');
    await t.until(() => added()[0].running, "在卡片上重试即可启动");
    await t.until(() => closed(t) && ["custom-game", "custom-voice"].every(id => !tunnel(t, id).boundInstance), "重试成功以后，原来的自建游戏和语音停止并解绑");
    t.eq(added().length, 1, "没有在平台上多建一条");
  },
  "从自建 frps 切换到平台，解绑原隧道失败时恢复原样，在卡片上重试成功后再换下来": async t => {
    const page = await openNet(t, [custom("game"), custom("voice")]);
    t.mock.state.stage4.switchFailure = "save";
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "可新建");
    await page.click(".nt-act-btn");
    await t.until(() => !!t.mock.state.stage4.lastSwitch, "已提交后台切换任务");
    const added = () => t.mock.state.tunnels.find(x => x.provider === "openfrp");
    await t.until(() => !added().running && ["custom-game", "custom-voice"].every(id => original(tunnel(t, id))), "新隧道停下，自建游戏和语音恢复");
    t.mock.state.stage4.switchFailure = "";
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
  "从平台切换到自建 frps，等待端口映射时离开联机页仍完成切换": t => leaveTrial(t, false),
  "从平台切换到自建 frps，任务响应在离开后才返回时仍完成切换": t => leaveTrial(t, true),
};
