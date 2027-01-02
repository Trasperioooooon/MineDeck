// 服务器详情页 · 联机标签测试（B3-06 / B3-07 / B4-07 / C1 / C9）。
"use strict";

const netUrl = name => `#/inst/${encodeURIComponent(name)}/net`;

// 数右边那块（.np-vdet）整块淡出淡入了几次：swapItems 给它的子项 animate，同一拍里的算一次。
// 开页以前 addInitScript 进去；window.__vdet 按先后记 { dir: "out" | "in", cls: 那一项的类名 }
function countDetailSwaps() {
  window.__vdet = [];
  const orig = Element.prototype.animate;
  let batch = "";
  Element.prototype.animate = function (kf, opt) {
    const p = this.parentElement;
    if (p && p.classList.contains("np-vdet") && Array.isArray(kf) && kf[0]) {
      const dir = Number(kf[0].opacity) === 1 ? "out" : "in";
      if (batch !== dir) {
        batch = dir;
        window.__vdet.push({ dir, cls: this.className });
        queueMicrotask(() => { batch = ""; });
      }
    }
    return orig.call(this, kf, opt);
  };
}

// 等下一轮页头的 3 秒轮询回来，再留一会儿给它触发的刷新（看它会不会再整块换一次）
async function afterShellPoll(page) {
  await page.waitForResponse(r => new URL(r.url()).pathname === "/api/instances", { timeout: 6000 });
  await page.waitForTimeout(300);
}

module.exports = {
  "联机列表按筛选结果计数，显示实际协议、封禁原因和读屏名称": async t => {
    const tunnels = ["http", "udp", "", "tcp", "tcp", "tcp"].map((type, i) => ({
      proxyId: String(i + 1), name: "test " + i, type, localPort: 25565,
      ...(i === 3 ? { banned: "已被平台封禁" } : {}),
      ...(i === 4 ? { banned: "reason", bannedReason: "reason" } : {}),
      ...(i === 5 ? { banned: "old", bannedReason: "" } : {}),
    }));
    await t.state({ tunnels: [], accounts: { openfrp: { state: "connected", tunnels, nodes: [
      { id: 1, name: "alpha", region: 1 }, { id: 2, name: "beta", region: 1 },
      { id: 3, name: "gamma", region: 1, tier: "other", block: "tier" },
    ] } } });
    const page = await t.open(netUrl("生存服 · 朋友"), { reducedMotion: "reduce" });
    await page.click('.np-vcard[data-via="openfrp"]');
    const search = page.locator(".np-nbar input");
    await search.fill("alpha");
    await page.waitForSelector(".np-ngh-cnt:text-is('1 个可用')");
    await search.fill("");
    await page.click('[data-ck="perm"]');
    t.eq(await page.getAttribute('[data-node="3"]', "data-tip"), "当前用户组不能使用这个节点", "未知等级");
    await page.click('.np-nbar [data-value="use"]');
    await page.waitForSelector(".np-trow");
    t.eq(await search.getAttribute("aria-label"), "搜索隧道", "已有隧道");
    const tips = await page.locator(".np-trow").evaluateAll(els => els.map(el => el.dataset.tip));
    t.ok(tips[0].includes("HTTP") && !tips[0].includes("UDP") && tips[1].includes("UDP") && !tips[2].includes("UDP"), "按实际协议提示");
    t.ok(!((await page.textContent(".np-trow-meta")).includes("#")), "缺少节点信息时省略编号");
    t.eq(tips[3], tips[5], "新旧响应都只提示一次封禁结论");
    t.ok(tips[4].includes("reason"), "保留平台原因");
    await page.click('.np-nbar [data-value="new"]');
    t.eq(await search.getAttribute("aria-label"), "搜索节点", "返回新建隧道");
  },

  "局域网广播开关、全局自建 frps 与老独立 frps 改用设置（B3-06/B3-07/C1）": async t => {
    await t.state({
      stage3: {
        frps: { addr: "frp.global.example", port: 7000, tokenSet: true },
        vlans: [{ name: "Radmin VPN", ip: "26.18.4.77" }],
        lanBroadcast: { "机械动力整合包": true },
      },
      tunnels: [
        {
          id: "tun-legacy",
          provider: "custom",
          name: "机械动力老自建",
          serverAddr: "old.frps.example",
          serverPort: 7001,
          remotePort: 25566,
          localPort: 25566,
          boundInstance: "机械动力整合包",
          purpose: "game",
          proto: "tcp",
          running: false,
          serverFromSettings: false,
        },
      ],
    });

    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-page .np-lan-split");

    // 1280×800 下页面无外层竖向滚动条
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.eq(overflow, false, "1280×800 下不应出现外层竖向滚动条");

    // 局域网广播开关即时生效
    const lanSw = page.locator('.np-lanp:not(.np-frpp) .k-sw');
    t.eq(await lanSw.getAttribute("aria-checked"), "true", "局域网广播默认开启");
    await lanSw.click();
    await t.until(() => t.mock.state.stage3.lanBroadcast["机械动力整合包"] === false, "关闭局域网广播已落盘");

    // 老独立服务端提示与「改用设置里的」
    await page.waitForSelector(".nt-legacy-frps");
    t.ok((await page.textContent(".nt-legacy-txt")).includes("old.frps.example:7001"), "展示老独立服务端地址");
    t.eq(await page.textContent(".np-frpp .np-bigaddr-mono"), "old.frps.example:25566", "迁移前公网联机地址取独立服务端");
    await page.click('.nt-legacy-frps button:has-text("改用设置里的")');
    await t.until(() => {
      const tun = t.mock.state.tunnels.find(x => x.id === "tun-legacy");
      return tun && tun.serverAddr === "" && tun.serverPort === 0;
    }, "老独立隧道已改用全局设置里的 frps");
    await t.until(async () => (await page.locator(".nt-legacy-frps").count()) === 0, "改用后老提示条消失");
    await t.until(async () => await page.textContent(".np-frpp .np-bigaddr-mono") === "frp.global.example:25566", "迁移后公网联机地址改用全局服务端");
  },

  "自建 frps 的 IPv6 地址显示和复制，未配置全局服务端时仍可管理独立隧道": async t => {
    const name = "机械动力整合包";
    for (const legacy of [false, true]) {
      const host = "2001:db8::1";
      await t.state({
        stage3: { frps: { addr: legacy ? "" : host, port: legacy ? 0 : 7000 } },
        tunnels: legacy ? [{ id: "legacy", name: "独立", provider: "custom", boundInstance: name, autoStart: true,
          serverAddr: host, serverPort: 7000, purpose: "game", localPort: 25566, remotePort: 25566 }] : [],
      });
      const page = await t.open(netUrl(name));
      await page.evaluate(() => Object.defineProperty(navigator, "clipboard", { value: { writeText: async s => { window.__copied = s; } } }));
      const sw = page.locator(".np-frpp .k-sw");
      if (!legacy) await sw.click();
      t.eq(await sw.getAttribute("aria-checked"), "true", "自建开关可用");
      const addr = page.locator(".np-frpp .np-bigaddr-mono");
      t.eq(await addr.textContent(), "[2001:db8::1]:25566", "默认公网端口与本地端口一致");
      if (legacy) t.ok((await page.textContent(".nt-legacy-txt")).includes("[2001:db8::1]:7000"), "独立服务端带方括号");
      else t.eq(await page.textContent(".np-frpp .np-fsrv .mono"), "[2001:db8::1]:7000", "服务端带方括号");
      const port = page.locator(".np-frps-sec input");
      const copy = page.locator(".np-frpp .np-bigaddr button");
      await port.fill("65536");
      t.ok(await copy.isDisabled(), "端口无效时不能复制");
      await port.fill("30001");
      await copy.click();
      t.eq(await page.evaluate(() => window.__copied), "[2001:db8::1]:30001", "复制的是公网联机地址");
      await page.click(".np-frps-foot button");
      await t.until(async () => (await page.textContent(".nt-frps-meta")).includes("连接中"), "进程启动后等待端口确认");
      await t.until(async () => (await page.textContent(".nt-frps-meta")).includes("运行中"), "映射确认后显示运行中", 6000);
      t.eq(t.mock.state.tunnels[0].publicAddr, "[2001:db8::1]:30001", "运行时公网地址与复制地址一致");
    }
  },

  "OpenFrp 新建隧道、运行中切跟随启动、Simple Voice Chat 语音隧道与 C9 更换节点": async t => {
    await t.state({
      accounts: {
        openfrp: { state: "connected" },
      },
      tunnels: [],
    });

    const page = await t.open(netUrl("生存服 · 朋友"), { theme: "light" });
    await page.waitForSelector(".np-vias");

    // 切到 OpenFrp 卡片并选节点新建隧道
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector(".np-nd");

    const buildBtn = page.locator(".nt-act-btn");
    t.eq(await buildBtn.getAttribute("aria-disabled"), "true", "未选节点前建隧道按钮置灰");

    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await buildBtn.getAttribute("aria-disabled")) !== "true", "选完节点建隧道按钮亮起");
    t.eq((await buildBtn.textContent()).trim(), "新建隧道", "无隧道时右上角按钮为「新建隧道」");
    await buildBtn.click();

    // 建好并启动后切到已绑定卡片视图
    await page.waitForSelector(".nt-bound .nt-card");
    const addr = () => page.textContent(".nt-card .nt-addr-val");
    t.eq(await addr(), "启动后显示公网地址", "刚建好、还在连接：先不给平台分好的地址");
    await t.until(() => t.mock.state.tunnels[0].running, "建好以后接着启动");
    await t.state({ tunnel: { id: t.mock.state.tunnels[0].id, online: true } });
    await t.until(async () => (await addr()).includes("openfrp"), "连上以后已绑定卡片显示公网地址", 6000);

    // 运行中直接拨动「跟随服务器启动」（走 PUT /api/tunnels/{id}/autostart）
    const autoBtn = page.locator('.nt-card:not(.nt-voice-card) .nt-card-foot .k-sw');
    t.eq(await autoBtn.getAttribute("aria-checked"), "false", "新建隧道跟随服务器启动默认关");
    await autoBtn.click();
    await t.until(() => t.mock.state.tunnels.some(x => x.boundInstance === "生存服 · 朋友" && x.autoStart === true), "运行中即时开启跟随启动");

    // 点「更换节点」走 C9 原子迁移成功
    await page.click('.nt-card-acts button:has-text("更换节点")');
    await page.waitForSelector(".nt-swap-left");
    await page.click('[data-nfil="udp"]');
    await page.fill(".np-nbar input", "#12");
    await page.waitForSelector(".np-ngh-cnt:text-is('0 个可用')");
    t.eq(await page.locator(".np-nd").count(), 1, "筛选后只剩当前节点，不计为可选");
    await page.fill(".np-nbar input", "");
    t.eq(await page.locator(".nt-swap-left .k-btn-ico").getAttribute("aria-label"), "返回隧道", "换节点返回按钮含无障碍名称（建议-19）");
    t.eq((await page.textContent(".nt-swap-left .k-btn-ico")).trim(), "", "换节点返回按钮为纯图标按钮（建议-19）");
    await page.click('.np-nd[data-node="17"]');
    await page.click('.nt-act-btn:has-text("确认更换")');
    await t.until(() => t.mock.state.stage4.lastTunnelMove && t.mock.state.stage4.lastTunnelMove.node === 17 && t.mock.state.stage4.lastTunnelMove.deleteOldOnPlatform === true, "触发 C9 POST /api/tunnels/{id}/move");
    await page.waitForSelector(".nt-bound .nt-card");
    t.ok((await page.textContent(".nt-node-tag")).includes("#17"), "换节点成功后卡片更新为新节点 #17");

    // 删除隧道弹窗（「同时删除 OpenFrp 上的隧道」默认开启）
    await page.click('.nt-card-acts button[aria-label="更多隧道操作"]');
    await page.waitForSelector("#menus .k-menu");
    await page.click('#menus .k-menu-it:has-text("删除隧道…")');
    await page.waitForSelector("#dialogs .nt-del-sw");
    const withPlatSw = page.locator("#dialogs .nt-del-sw .k-sw");
    t.eq(await withPlatSw.getAttribute("aria-checked"), "true", "连平台一起删开关默认开");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => !t.mock.state.tunnels.some(x => x.boundInstance === "生存服 · 朋友"), "确认后删除本地与平台隧道");
  },

  "联机页隧道卡片「···」里的「查看日志」打开「设置 → 内网穿透」里这条隧道的日志，只打开一次": async t => {
    const base = { provider: "natfrp", localPort: 25565, publicAddr: "", running: false, online: false };
    await t.state({
      accounts: { natfrp: { state: "connected" } },
      tunnels: [
        { ...base, id: "other", name: "别的隧道", boundInstance: "" },
        { ...base, id: "mine", name: "这条隧道", boundInstance: "生存服 · 朋友", purpose: "game", lastError: "登录樱花穿透节点失败：login to server failed: server said 原因" },
      ],
    });
    const page = await t.open(netUrl("生存服 · 朋友"));
    await page.waitForSelector(".nt-bound .nt-card");
    await page.click('.nt-card-acts button[aria-label="更多隧道操作"]');
    await page.click('#menus .k-menu-it:has-text("查看日志")');
    await page.waitForSelector('.stn-lg[data-lg="mine"]');
    t.eq(await page.evaluate(() => location.hash), "#/settings/tunnels", "日志在设置页里");
    await page.waitForFunction(() => document.querySelector(".stn-log")?.textContent.includes("start proxy success"));
    await page.click('.stn-lg [data-a="back"]');
    await page.waitForSelector(".stn-lg", { state: "detached" });

    // 再从别处回到这一页，不再自己打开
    await page.evaluate(() => { location.hash = "#/settings/java"; });
    await page.waitForSelector(".stn", { state: "detached" });
    await page.evaluate(() => { location.hash = "#/settings/tunnels"; });
    await page.waitForSelector('.stn-row[data-t="mine"]');
    t.eq(await page.locator(".stn-lg").count(), 0, "自己进来时停在列表");
  },

  "C9 更换节点失败保留原隧道不动": async t => {
    await t.state({
      accounts: { openfrp: { state: "connected" } },
      stage4: { failTunnelMove: true },
      tunnels: [
        {
          id: "tun-keep",
          provider: "openfrp",
          name: "survival_keep",
          proxyId: "203117",
          nodeId: 12,
          nodeName: "宿迁电信",
          boundInstance: "生存服 · 朋友",
          purpose: "game",
          running: true,
          online: true,
          publicAddr: "cn-sq-ct-1.openfrp.top:23456",
          autoStart: false,
        },
      ],
    });

    const page = await t.open(netUrl("生存服 · 朋友"));
    await page.waitForSelector(".nt-bound .nt-card");
    await page.click('.nt-card-acts button:has-text("更换节点")');
    await page.waitForSelector(".np-nd");
    await page.click('.np-nd[data-node="17"]');
    // 先把迁移请求拦住，看忙的样子：顶栏两头就地换，返回键灰着、主键写「更换中…」
    let release;
    const gate = new Promise(r => { release = r; });
    await page.route("**/api/tunnels/*/move", async route => { await gate; await route.continue(); });
    await page.click('.nt-act-btn:has-text("确认更换")');
    await t.until(async () => (await page.textContent(".nt-act-btn")).includes("更换中"), "主键写更换中");
    t.ok(await page.locator(".nt-swap-left .k-btn-ico").isDisabled(), "忙的时候返回键灰着");
    release();
    await page.waitForSelector(".k-toast");
    t.ok((await page.textContent(".k-toast")).includes("原隧道保持不变"), "迁移失败明确提示原隧道保持不变");
    t.ok(t.mock.state.tunnels.some(x => x.id === "tun-keep" && x.nodeId === 12), "后端原隧道未被删除");
    await t.until(async () => !(await page.locator(".nt-swap-left .k-btn-ico").isDisabled()) && !(await page.locator(".nt-act-btn").isDisabled()),
      "失败以后返回键和「确认更换」都恢复可点");
  },

  "C9 随迁语音隧道、动态语音端口（-1 同游戏端口）、old-platform-kept 告警与草图文案（三.2/三.12）": async t => {
    await t.state({
      accounts: { openfrp: { state: "connected" }, natfrp: { state: "connected" } },
      stage4: { active: true, warnOldPlatformKept: true, musicVoicePort: { "机械动力整合包": -1 } },
      music: { inst: { "机械动力整合包": { svc: true, svcVersion: "1.20.1-2.5.24" } } },
      inst: { name: "机械动力整合包", port: 25577 },
      tunnels: [
        {
          id: "tun-game-of",
          provider: "openfrp",
          name: "create_game",
          platformName: "create_game",
          proxyId: "1001",
          nodeId: 12,
          nodeName: "宿迁电信",
          boundInstance: "机械动力整合包",
          purpose: "game",
          running: true,
          online: true,
          publicAddr: "cn-sq.openfrp.top:31111",
          autoStart: false,
        },
      ],
    });

    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-bound .nt-voice-card.is-empty");

    // 三.12：已绑卡片起停按钮写「停止隧道」，未建语音卡按钮写「新建语音隧道」且提示与游戏同端口（25577）
    t.eq(await page.locator(".nt-card:not(.nt-voice-card) .nt-lb").getAttribute("data-tip"), "公网玩家在多人游戏中添加服务器时使用此地址", "游戏隧道地址标签含 data-tip（建议-19）");
    t.ok((await page.textContent(".nt-card:not(.nt-voice-card) .nt-card-foot")).includes("停止隧道"), "起停按钮写停止隧道（三.12）");
    t.ok((await page.textContent(".nt-voice-card")).includes("已安装 Simple Voice Chat（与游戏同端口 25577）"), "语音端口 -1 显示同游戏端口 25577（三.2）");
    t.ok((await page.textContent(".nt-voice-card button.k-btn-pri")).includes("新建语音隧道"), "语音按钮写新建语音隧道（三.12）");

    // 切到樱花穿透核对跨平台按钮写「切换至 樱花穿透」/「切换至樱花穿透」和「使用此隧道」
    await page.click('.np-vcard[data-via="natfrp"]');
    await page.waitForSelector(".nt-act-btn");
    t.ok((await page.textContent(".nt-act-btn")).includes("切换至"), "跨平台主键写切换至（三.12）");
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector(".nt-voice-card.is-empty button.k-btn-pri");

    // 新建语音隧道（#48 起交给后端一个任务：instance.voice.setup）：语音隧道的本地端口是当前游戏端口 25577（不是写死的 24454）
    await page.click(".nt-voice-card.is-empty button.k-btn-pri");
    await page.waitForSelector(".nt-voice-card .vs-steps");
    await t.until(() => t.mock.state.tunnels.some(x => x.purpose === "voice" && x.boundInstance === "机械动力整合包"), "建好语音隧道");
    t.eq(t.mock.state.tunnels.find(x => x.purpose === "voice" && x.boundInstance === "机械动力整合包").localPort, 25577, "voice.port=-1 时语音隧道使用当前游戏端口 25577（三.2）");
    await page.waitForSelector(".nt-voice-card:not(.is-empty)", { timeout: 6000 });
    t.eq(await page.locator(".nt-voice-card .nt-lb").getAttribute("data-tip"), "MineDeck 已自动写入 Simple Voice Chat 的 voice_host，玩家无需手动填写", "语音地址标签含 data-tip（建议-19）");
    t.eq(await page.locator(".nt-voice-card .nt-kv-row").getAttribute("data-tip"), "在 OpenFrp 控制台中对应的隧道名称", "语音隧道行含 data-tip（建议-19）");

    // 点「更换节点」核对顶栏写「更换节点」，选择支持 UDP 的 #17 执行 C9 随迁
    await page.click('.nt-card-acts button:has-text("更换节点")');
    await page.waitForSelector(".nt-swap-title");
    t.eq((await page.textContent(".nt-swap-title")).trim(), "更换节点", "换节点顶栏写更换节点（三.12）");
    await page.click('.np-nd[data-node="17"]');
    await page.click('.nt-act-btn:has-text("确认更换")');
    await t.until(() => t.mock.state.stage4.lastTunnelMove && t.mock.state.stage4.lastTunnelMove.moveVoice === true && t.mock.state.stage4.lastTunnelMove.voiceNode === 17, "C9 换节点带上 moveVoice 与 voiceNode（三.2）");

    // old-platform-kept 真实对象结构告警条照实显示（阻塞-1）
    await page.waitForSelector(".nt-warn-bar");
    const warnText = await page.textContent(".nt-warn-bar");
    t.ok(warnText.includes("旧隧道已从本机移除，但未能从原平台删除"), "显示 tasks.Warning.title（阻塞-1）");
    t.ok(warnText.includes("原平台上的旧隧道「create_game」请稍后在服务商后台手动清理"), "显示 tasks.Warning.note（阻塞-1）");
  },

  "状态刷新不重建公网端口输入与已绑卡片（三.4），503 隧道读取失败显示错误态并可重试（三.5）": async t => {
    // 1) 三.4 局域网/自建 frps 页：输入公网端口时隧道/实例刷新不丢焦点
    await t.state({
      stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } },
      tunnels: [],
    });
    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".np-frpp .k-sw");
    await page.click(".np-frpp .k-sw");
    const rpIn = page.locator('.np-frpp input[aria-label="公网端口"], .np-frpp input[placeholder*="公网端口"]').first();
    await rpIn.click();
    await rpIn.type("2558");
    // 触发一次实例状态轮询更新（status 改变触发 onInstUpdate）
    await t.state({ inst: { name: "机械动力整合包", status: "running" } });
    await t.until(async () => (await page.textContent(".in-head")).includes("在线人数"), "顶栏收到运行中状态", 6000);
    await page.waitForTimeout(200);
    const keep = await page.evaluate(() => {
      const inp = document.querySelector('.np-frpp input');
      return { val: inp ? inp.value : "", focused: document.activeElement === inp };
    });
    t.eq(keep.val, "2558", "轮询刷新后公网端口已打数字仍在（三.4）");
    t.ok(keep.focused, "轮询刷新后公网端口输入框焦点不丢（三.4）");

    // 2) 三.4 已绑卡片状态变化原地更新，不重建卡片 DOM
    await t.state({
      accounts: { openfrp: { state: "connected" } },
      tunnels: [
        {
          id: "tun-inplace",
          provider: "openfrp",
          name: "surv_live",
          platformName: "surv_live",
          nodeId: 12,
          nodeName: "宿迁电信",
          boundInstance: "生存服 · 朋友",
          purpose: "game",
          running: true,
          online: true,
          publicAddr: "cn-sq.openfrp.top:20001",
          autoStart: false,
        },
      ],
    });
    const p2 = await t.open(netUrl("生存服 · 朋友"));
    await p2.waitForSelector(".nt-bound .nt-card");
    // 等初次账户列表拉取落定后，再打节点标记验证后续状态轮询原地更新不重建卡片
    await t.until(async () => (await p2.locator('.nt-card-acts button:has-text("更换节点")').getAttribute("aria-disabled")) === null, "账户信息加载完成");
    await p2.evaluate(() => { document.querySelector(".nt-bound .nt-card").__sameCard = 1; });
    await t.state({
      tunnels: [
        {
          id: "tun-inplace",
          provider: "openfrp",
          name: "surv_live",
          platformName: "surv_live",
          nodeId: 12,
          nodeName: "宿迁电信",
          boundInstance: "生存服 · 朋友",
          purpose: "game",
          running: false,
          online: false,
          publicAddr: "cn-sq.openfrp.top:20001",
          autoStart: false,
        },
      ],
    });
    await t.until(async () => (await p2.textContent(".nt-card .nt-st")).includes("已停止"), "卡片状态原地变为已停止", 6000);
    t.ok(await p2.evaluate(() => document.querySelector(".nt-bound .nt-card")?.__sameCard === 1), "状态变化原地更新不重建卡片（三.4）");

    // 3) 三.5：/api/tunnels 返回 503 时显示错误态并可重试恢复
    t.allowErrors = true;
    let fail503 = true;
    const p3 = await t.open(netUrl("生存服 · 朋友"), {
      setup: async ctx => {
        await ctx.route("**/api/tunnels", async route => {
          if (fail503 && route.request().method() === "GET") {
            await route.fulfill({ status: 503, contentType: "application/json", body: JSON.stringify({ ok: false, error: "tunnels.json 损坏" }) });
            return;
          }
          await route.continue();
        });
      },
    });
    await p3.waitForSelector(".nt-err-state .k-state-t1");
    t.ok((await p3.textContent(".nt-err-state .k-state-t1")).includes("无法读取隧道配置"), "503 显示无法读取隧道配置错误态（三.5）");
    fail503 = false;
    await p3.click('.nt-err-state button:has-text("重试")');
    await p3.waitForSelector(".nt-bound .nt-card");
    const scriptErrs = t.errors.filter(e => !e.includes("Failed to load resource"));
    t.eq(scriptErrs, [], "不应存在未捕获脚本报错");
  },

  "自建 frps 保存并连接后自动跟随服务器启动（补 2）": async t => {
    await t.state({
      stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } },
      tunnels: [],
    });

    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".np-frpp .k-sw");

    // 1280×800 下不应出现外层竖向滚动条
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.eq(overflow, false, "1280×800 下自建 frps 面板不应溢出");

    const saveBtn = page.locator(".np-frps-foot button");
    t.eq((await saveBtn.textContent()).trim(), "保存并连接", "首次保存前按钮写「保存并连接」");

    await page.click(".np-frpp .k-sw");
    const rpIn = page.locator('.np-frpp input[aria-label="公网端口"], .np-frpp input[placeholder*="公网端口"]').first();
    await rpIn.fill("25588");
    await saveBtn.click();

    await t.until(() => t.mock.state.tunnels.some(x =>
      x.provider === "custom" &&
      x.boundInstance === "机械动力整合包" &&
      Number(x.remotePort) === 25588 &&
      x.running === true &&
      x.autoStart === true
    ), "保存并连接后仿真后端里已入列、已启动且跟随服务器启动");

    await t.until(async () => (await page.textContent(".np-frps-foot button")).trim() === "保存", "保存并连接成功后按钮变为「保存」");
    t.ok((await page.textContent('.np-vcard[data-via="lan"] .np-vcard-meta')).includes("跟随启动"), "顶栏联机卡照实显示跟随启动");
    t.ok((await page.textContent(".nt-frps-meta")).includes("跟随服务器启动"), "自建 frps 区域照实显示跟随服务器启动");

    // 关闭自建 frps 开关并点「保存」后，隧道停止且取消跟随启动
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => t.mock.state.tunnels.some(x =>
      x.provider === "custom" &&
      x.boundInstance === "机械动力整合包" &&
      x.running === false &&
      x.autoStart === false
    ), "关闭自建 frps 后停止隧道并取消跟随服务器启动");
  },

  "切换到自建 frps 要等端口映射成功，失败时保留原平台游戏与语音，重试复用新记录": async t => {
    const name = "机械动力整合包";
    const old = purpose => ({ id: purpose, provider: "openfrp", name: purpose, purpose, proxyId: purpose === "game" ? "42" : "43",
      boundInstance: name, running: true, online: true, autoStart: true, publicAddr: "old.example.com:25566" });
    await t.state({
      accounts: { openfrp: { state: "connected" } },
      stage3: { frps: { addr: "frp.example.com", port: 7000 } },
      tunnels: [old("game"), old("voice")],
    });
    const page = await t.open(netUrl(name));
    const current = () => t.mock.state.tunnels.find(x => x.provider === "custom");
    const previous = () => t.mock.state.tunnels.filter(x => x.provider === "openfrp");
    const kept = () => previous().length === 2 && previous().every(x => x.running && x.autoStart && x.boundInstance === name);
    await page.click('.np-vcard[data-via="lan"]');
    await page.click(".np-frpp .k-sw");
    await page.fill(".np-frps-sec input", "30001");
    const save = page.locator(".np-frps-foot button");
    await save.click();
    await t.until(() => current()?.running, "新 frpc 已启动");
    const id = current().id;
    t.ok(kept() && !current().autoStart, "连接中，原平台隧道仍在运行");
    t.ok((await save.textContent()).includes("连接中") && await save.isDisabled(), "连接中不能重复保存");
    await t.state({ tunnel: { id, lastError: "start error: port not allowed", online: false } });
    await t.until(async () => (await page.textContent(".nt-frps-meta")).includes("连接失败"), "端口被拒后显示连接失败");
    t.ok(kept() && !current().autoStart && !current().running, "失败的隧道不会在后台继续切换");
    t.eq(await page.inputValue(".np-frps-sec input"), "30001", "可从上次的端口继续改");
    await page.fill(".np-frps-sec input", "30002");
    await save.click();
    await t.until(() => current()?.running && +current().remotePort === 30002, "重试启动");
    t.ok(kept() && !current().online, "重试同样等待端口映射");
    await t.until(() => current().online && current().autoStart && previous().every(x => !x.running && !x.autoStart && !x.boundInstance), "上线后才解绑原平台游戏与语音", 6000);
    t.eq(t.mock.state.tunnels.filter(x => x.provider === "custom").map(x => x.id), [id], "重试没有增加重复记录");
  },

  "跨途径切换（自建 frps 与平台隧道互切）停止解绑旧游戏隧道且保留平台记录（阻塞-3）": async t => {
    await t.state({
      accounts: { openfrp: { state: "connected" } },
      stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } },
      tunnels: [
        {
          id: "tun-of-switch",
          provider: "openfrp",
          name: "create_of_game",
          platformName: "create_of_game",
          proxyId: "203117",
          nodeId: 12,
          nodeName: "宿迁电信",
          boundInstance: "机械动力整合包",
          purpose: "game",
          running: true,
          online: true,
          publicAddr: "cn-sq-ct-1.openfrp.top:23456",
          autoStart: true,
        },
      ],
    });

    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-bound .nt-card");

    // 1) 平台隧道 -> 自建 frps：停止并解绑旧平台游戏隧道、关闭跟随启动，绝不删除平台隧道
    await page.click('.np-vcard[data-via="lan"]');
    await page.waitForSelector(".np-frpp .k-sw");
    await page.click(".np-frpp .k-sw");
    const rpIn = page.locator('.np-frpp input[aria-label="公网端口"]').first();
    await rpIn.fill("25588");
    await page.click(".np-frps-foot button");

    await t.until(() => {
      const custom = t.mock.state.tunnels.find(x => x.provider === "custom" && x.boundInstance === "机械动力整合包");
      const oldOf = t.mock.state.tunnels.find(x => x.id === "tun-of-switch");
      return custom && custom.running === true && custom.autoStart === true &&
        oldOf && oldOf.running === false && !oldOf.boundInstance && oldOf.autoStart === false;
    }, "切到自建 frps 后旧 OpenFrp 游戏隧道已停止、解绑且关闭跟随启动");
    t.ok(t.mock.state.accounts.openfrp.tunnels.some(x => x.proxyId === "203117"), "切往自建 frps 未误删远端平台隧道");
    t.eq(t.mock.state.accounts.lastDelete, null, "未调用连平台删除接口");
    await t.until(async () => !(await page.textContent('.np-vcard[data-via="openfrp"] .np-vcard-meta')).includes("游戏隧道"), "OpenFrp 卡片同步清除游戏隧道运行态");

    // 2) 自建 frps -> 平台隧道：停止并解绑旧自建 frps 隧道、关闭跟随启动
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector('.np-nd[data-node="12"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "选定节点后新建按钮亮起");
    await page.click(".nt-act-btn");
    await page.waitForSelector(".nt-bound .nt-card");

    await t.until(() => {
      const custom = t.mock.state.tunnels.find(x => x.provider === "custom");
      const newOf = t.mock.state.tunnels.find(x => x.provider === "openfrp" && x.boundInstance === "机械动力整合包");
      return custom && custom.running === false && !custom.boundInstance && custom.autoStart === false &&
        newOf && newOf.running === true;
    }, "切回平台隧道后旧自建 frps 隧道已停止、解绑且关闭跟随启动");
    await t.until(async () => (await page.textContent('.np-vcard[data-via="lan"] .np-vcard-meta')).includes("同一 Wi-Fi"), "局域网卡片同步恢复普通提示");
  },

  "点「停止隧道」：连着时停的变「已停止」、报错收掉；没连上就停的原因还留着；两种都不再给公网地址": async t => {
    const PUB = "cn-sz-bgp-1.openfrp.top:23456";
    const card = page => page.evaluate(() => {
      const c = document.querySelector(".nt-bound .nt-card"), bar = c.querySelector(".nt-err-bar");
      return [c.querySelector(".nt-st").textContent, bar.hidden ? "" : bar.querySelector(".nt-err-txt").textContent, c.querySelector(".nt-addr-val").textContent];
    });
    for (const [what, online, err, before, after] of [
      ["连着", true, "[mc] connect to local service [127.0.0.1:25565] error: refused", ["运行中", PUB], ["已停止", "", "启动后显示公网地址"]],
      ["没连上", false, "login to server failed: i/o timeout", ["连接失败", "启动后显示公网地址"], ["连接失败", "login to server failed: i/o timeout", "启动后显示公网地址"]],
    ]) {
      await t.state({ tunnelsReset: true, tunnel: { id: "t1", running: true, online, lastError: err } });
      const page = await t.open(netUrl("生存服 · 朋友"));
      await page.waitForSelector(".nt-bound .nt-card");
      t.eq(await card(page), [before[0], err, before[1]], `${what}：停以前`);
      await page.click('.nt-bound .nt-card .k-btn:has-text("停止隧道")');
      await page.waitForSelector('.nt-bound .nt-card .k-btn:has-text("启动隧道")');
      t.eq(await card(page), after, `${what}：停以后`);
    }
  },

  "导入樱花穿透已有的隧道、不启动：页头给局域网地址，联机页不显示平台预分配的地址；启动后连接中不变，连上才给公网地址": async t => {
    const NAME = "生存服 · 朋友", PUB = "frp-node5.natfrp.cloud:40001", LAN = "192.168.1.23:25565", WAIT = "启动后显示公网地址";
    await t.state({ tunnels: [], accounts: { natfrp: { state: "connected" } } });
    // 只导入、不启动：界面上「使用此隧道」导入以后接着就启动，这里直接调导入接口
    const got = await fetch(t.url("/api/accounts/natfrp/tunnels/import"), { method: "POST",
      body: JSON.stringify({ proxyId: "700001", purpose: "game", boundInstance: NAME, localPort: 25565 }) }).then(r => r.json());
    t.ok(got.ok, "导入成功：" + JSON.stringify(got));
    const tun = t.mock.state.tunnels[0];
    t.eq([tun.publicAddr, !!tun.running, !!tun.online, tun.autoStart], [PUB, false, false, false], "导入时就有平台预分配的地址，隧道没有启动");
    const page = await t.open(netUrl(NAME));
    await page.waitForSelector(".nt-bound .nt-card");
    const view = () => page.evaluate(() => {
      const card = document.querySelector(".nt-bound .nt-card");
      return [document.querySelector(".in-addr-v").textContent, document.querySelector(".in-addr .k-btn-ico").getAttribute("aria-label"),
        card.querySelector(".nt-st").textContent, card.querySelector(".nt-addr-val").textContent, !!card.querySelector(".nt-copy-slot .k-btn-ico")];
    });
    const becomes = (want, what) => t.until(async () => JSON.stringify(await view()) === JSON.stringify(want), async () => what + "，现在是：" + JSON.stringify(await view()), 6000);
    t.eq(await view(), [LAN, "复制局域网联机地址", "已停止", WAIT, false], "导入以后没有启动");
    await page.click('.nt-bound .nt-card .k-btn:has-text("启动隧道")');
    await becomes([LAN, "复制局域网联机地址", "连接中", WAIT, false], "连接中：两处都不给公网地址");
    await t.state({ tunnel: { id: tun.id, online: true } });
    await becomes([PUB, "复制公网联机地址", "运行中", PUB, true], "连上以后两处都给公网地址");
    await page.click('.nt-bound .nt-card .k-btn:has-text("停止隧道")');
    await becomes([LAN, "复制局域网联机地址", "已停止", WAIT, false], "停止以后两处都收起公网地址");
  },

  "自建 frps 连不上、原因很长：「保存」照旧在面板里，截掉的原因悬停看全文；有语音那一行、有老服务端提示、两样都没有时都一样": async t => {
    const LONG = "login to the server failed: dial tcp 203.0.113.10:7000: connectex: No connection could be made because the target machine actively refused it. With loginFailExit enabled, no additional retries will be attempted";
    const down = (inst, o = {}) => ({ id: "tun-down", provider: "custom", name: "自建", serverAddr: "", serverPort: 0, serverFromSettings: true, remotePort: 25588, localPort: 25566,
      boundInstance: inst, purpose: "game", proto: "tcp", running: true, online: false, autoStart: true, lastError: LONG, ...o });
    for (const [what, inst, o, extra] of [
      ["有语音那一行", "机械动力整合包", {}, ".nt-fvoice"],
      ["有老服务端提示", "机械动力整合包", { serverAddr: "old.frps.example", serverPort: 7001, serverFromSettings: false }, ".nt-legacy-frps"],
      ["两样都没有", "原版快照测试", {}, ""],
    ]) {
      await t.state({ stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } }, tunnels: [down(inst, o)] });
      const page = await t.open(netUrl(inst));
      await page.waitForSelector(".nt-frps-extra .nt-err-bar");
      if (extra) await page.waitForSelector(extra);
      t.eq(await page.locator(".nt-fvoice, .nt-legacy-frps").count(), extra ? 1 : 0, what + "：这一块里的行");
      const m = await page.evaluate(() => {
        const pane = document.querySelector(".np-frpp"), btn = document.querySelector(".np-frps-foot button");
        return { left: Math.round(pane.getBoundingClientRect().bottom - btn.getBoundingClientRect().bottom), pad: parseFloat(getComputedStyle(pane).paddingBottom) };
      });
      t.eq(m.left, m.pad, what + "：「保存」离面板底边就是面板的内边距");
      await page.hover(".nt-frps-extra .nt-err-txt");
      await t.until(async () => (await page.locator("#tips").textContent()).includes("no additional retries will be attempted"), what + "：悬停看得到全文");
    }
  },

  "停服但自建 frps 跟随启动保开关、保存失败保草稿并展示原因、隐藏保存栏设 inert（阻塞-5b/建议-18）": async t => {
    t.allowErrors = true;
    await t.state({
      stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } },
      inst: { name: "机械动力整合包", status: "stopped" },
      tunnels: [
        {
          id: "tun-custom-auto",
          provider: "custom",
          name: "机械动力老自建",
          serverAddr: "old.frps.example",
          serverPort: 7001,
          remotePort: 25588,
          localPort: 25566,
          boundInstance: "机械动力整合包",
          purpose: "game",
          proto: "tcp",
          running: false,
          autoStart: true,
          serverFromSettings: false,
        },
      ],
    });

    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".np-frpp .k-sw");
    t.eq(await page.locator(".np-frpp .k-sw").getAttribute("aria-checked"), "true", "停服但 autoStart=true 时开关保持开启");
    await t.until(async () => (await page.locator(".np-frps-foot button").getAttribute("data-tip")) === "保存配置，并跟随服务器启动", "开启态保存按钮 data-tip 正确（建议-18）");

    // 迁移老自建触发 syncAll()，验证 running=false, autoStart=true 开关仍保持开启态（阻塞-5b）
    await page.click('.nt-legacy-frps button:has-text("改用设置里的")');
    await t.until(() => {
      const tun = t.mock.state.tunnels.find(x => x.id === "tun-custom-auto");
      return tun && tun.serverAddr === "" && tun.serverPort === 0;
    }, "已切换为全局自建 frps");
    await page.waitForTimeout(200);
    t.eq(await page.locator(".np-frpp .k-sw").getAttribute("aria-checked"), "true", "syncAll 刷新后 autoStart=true 仍保持开关开启（阻塞-5b）");

    // 改端口保存并触发 /start 失败：保留用户输入草稿并展示 lastError 具体原因（阻塞-5b / 建议-18）
    await t.state({ tunnel: { id: "tun-custom-auto", startError: "frpc 无法连接服务端" } });
    const rpIn = page.locator('.np-frpp input[aria-label="公网端口"]').first();
    await rpIn.fill("25599");
    await page.click(".np-frps-foot button");
    await page.waitForSelector(".k-toast");
    await t.until(() => page.locator(".nt-frps-extra .nt-err-bar").isVisible().catch(() => false), "自建连接失败展示具体错误横幅（建议-18）");
    t.ok((await page.textContent(".nt-frps-extra .nt-err-bar")).includes("frpc 无法连接服务端"), "错误横幅包含 lastError 原文（建议-18）");
    t.eq(await rpIn.inputValue(), "25599", "保存失败后不冲掉用户正在编辑的 remotePort 草稿（阻塞-5b）");
    t.eq(await page.locator(".np-frpp .k-sw").getAttribute("aria-checked"), "true", "保存失败后保持开关开启态");

    // 拨关开关后按钮 data-tip 动态切换（建议-18）
    await page.click(".np-frpp .k-sw");
    t.eq(await page.locator(".np-frps-foot button").getAttribute("data-tip"), "停止这台服务器的自建 frps 游戏隧道，并取消跟随服务器启动", "关闭态保存按钮 data-tip 不写跟随启动（建议-18）");

    // 初始未启用自建 frps 时隐藏保存栏设 inert，拨开后解除 inert（建议-18）
    await t.state({
      stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } },
      tunnels: [],
    });
    const pInert = await t.open(netUrl("机械动力整合包"));
    await pInert.waitForSelector(".np-frps-foot");
    await t.until(() => pInert.evaluate(() => document.querySelector(".np-frps-foot")?.inert === true), "开关初始关闭时保存栏设为 inert（建议-18）");
    await pInert.click(".np-frpp .k-sw");
    await t.until(() => pInert.evaluate(() => document.querySelector(".np-frps-foot")?.inert === false), "拨开开关后解除保存栏 inert（建议-18）");

    const scriptErrs = t.errors.filter(e => !e.includes("Failed to load resource"));
    t.eq(scriptErrs, [], "不应存在未捕获脚本报错");
  },

  "未绑定平台面板打字期间 3s 实例状态刷新保持内容与焦点不丢失（阻塞-5a）": async t => {
    await t.state({
      accounts: { openfrp: { state: "connected" }, natfrp: { state: "none" } },
      tunnels: [],
    });
    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".np-vias");

    // 1) 樱花穿透未连接：访问密钥框输入期间触发 3s 状态轮询
    await page.click('.np-vcard[data-via="natfrp"]');
    const keySel = '.np-keyrow input[aria-label="樱花访问密钥"]';
    await page.waitForSelector(keySel);
    const keyIn = page.locator(keySel);
    await keyIn.click();
    await keyIn.type("sakura-draft-key");

    await t.state({ inst: { name: "机械动力整合包", status: "running" } });
    await t.until(async () => (await page.textContent(".in-head")).includes("在线人数"), "顶栏收到运行中状态", 6000);
    await page.waitForTimeout(200);
    const keepKey = await page.evaluate(sel => {
      const inp = document.querySelector(sel);
      return { val: inp ? inp.value : "", focused: document.activeElement === inp };
    }, keySel);
    t.eq(keepKey.val, "sakura-draft-key", "轮询刷新后樱花密钥输入内容不丢失（阻塞-5a）");
    t.ok(keepKey.focused, "轮询刷新后樱花密钥输入框焦点不丢失（阻塞-5a）");

    // 2) OpenFrp 已连接但未绑隧道：节点搜索框输入期间触发 3s 状态轮询
    await page.click('.np-vcard[data-via="openfrp"]');
    const searchSel = ".np-nsearch input";
    await page.waitForSelector(searchSel);
    const searchIn = page.locator(searchSel);
    await searchIn.click();
    await searchIn.type("宿迁");

    await t.state({ inst: { name: "机械动力整合包", status: "stopped" } });
    await t.until(async () => (await page.textContent(".in-head .in-stbr")).includes("已停止"), "顶栏收到已停止状态", 6000);
    await page.waitForTimeout(200);
    const keepSearch = await page.evaluate(sel => {
      const inp = document.querySelector(sel);
      return { val: inp ? inp.value : "", focused: document.activeElement === inp };
    }, searchSel);
    t.eq(keepSearch.val, "宿迁", "轮询刷新后节点搜索框输入内容不丢失（阻塞-5a）");
    t.ok(keepSearch.focused, "轮询刷新后节点搜索框焦点不丢失（阻塞-5a）");
  },

  "跨平台已有隧道切换解绑旧语音隧道、C9 导入同步 proxyId 与多类对象告警展示（阻塞-1/建议-17/建议-20）": async t => {
    await t.state({
      accounts: { openfrp: { state: "connected" }, natfrp: { state: "connected" } },
      music: { inst: { "机械动力整合包": { svc: true, svcVersion: "1.20.1-2.5.24" } } },
      inst: { name: "机械动力整合包", port: 25565 },
      tunnels: [
        {
          id: "tun-of-g",
          provider: "openfrp",
          name: "create_game",
          platformName: "create_game",
          proxyId: "1001",
          nodeId: 12,
          nodeName: "宿迁电信",
          boundInstance: "机械动力整合包",
          purpose: "game",
          running: true,
          online: true,
          publicAddr: "cn-sq.openfrp.top:31111",
          autoStart: true,
        },
        {
          id: "tun-of-v",
          provider: "openfrp",
          name: "create_voice",
          platformName: "create_voice",
          proxyId: "1002",
          nodeId: 12,
          nodeName: "宿迁电信",
          boundInstance: "机械动力整合包",
          purpose: "voice",
          running: true,
          online: true,
          publicAddr: "cn-sq.openfrp.top:31112",
          autoStart: true,
        },
      ],
    });

    const page = await t.open(netUrl("机械动力整合包"));
    await page.route("**/api/tasks/task-tunnel-move-*", async route => {
      const resp = await route.fetch();
      const body = await resp.json();
      if (body && body.data) {
        body.data.warnings = [
          { kind: "old-local-kept", title: "未能移除旧隧道的本机记录", note: "新隧道已接管，请稍后手动删除旧隧道「create_game」" },
          { kind: "voice-move-failed", title: "游戏隧道已迁移成功，但语音隧道迁移失败", note: "请重新检查语音配置" },
        ];
      }
      await route.fulfill({ status: resp.status(), contentType: "application/json; charset=utf-8", body: JSON.stringify(body) });
    });

    await page.waitForSelector(".nt-bound .nt-voice-card:not(.is-empty)");
    await page.click('.np-vcard[data-via="natfrp"]');
    await page.waitForSelector('.np-nbar .k-seg-opt[data-value="use"]');
    await page.click('.np-nbar .k-seg-opt[data-value="use"]');
    await page.waitForSelector('.np-trow[data-proxy="700001"]');
    await page.click('.np-trow[data-proxy="700001"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "选中已有隧道后切换按钮亮起");
    await page.click(".nt-act-btn");

    await t.until(() => {
      const moved = t.mock.state.tunnels.find(x => x.provider === "natfrp" && x.boundInstance === "机械动力整合包" && x.purpose !== "voice");
      const oldV = t.mock.state.tunnels.find(x => x.id === "tun-of-v");
      return moved && moved.proxyId === "700001" &&
        oldV && oldV.running === false && !oldV.boundInstance && oldV.autoStart === false;
    }, "跨平台已有隧道切换后更新 proxyId 并停止解绑旧语音隧道");

    await page.waitForSelector(".nt-warn-bar");
    const warnTxt = await page.textContent(".nt-warn-bar");
    t.ok(warnTxt.includes("未能移除旧隧道的本机记录"), "展示 old-local-kept 对象告警标题（阻塞-1）");
    t.ok(warnTxt.includes("游戏隧道已迁移成功，但语音隧道迁移失败"), "展示 voice-move-failed 对象告警标题（阻塞-1）");
    t.ok(warnTxt.includes("原 OpenFrp 语音隧道已停止并解除本机绑定"), "提示旧平台语音隧道已解绑并提醒重配（建议-17）");
  },

  "建隧道时节点列表就地不动、忙的样子照旧，右边整块只在换成已绑隧道卡时换一次（12-06 闪烁）": async t => {
    // 节点多到能滚；搜「电信」藏掉镇江多线
    const nodes = [
      { id: 12, name: "宿迁电信", udp: true, comments: "推荐游戏联机", region: 1, bandwidth: 100, bandwidthMul: 1, portRange: [10000, 59999] },
      { id: 17, name: "镇江多线", udp: true, region: 1, bandwidth: 50, bandwidthMul: 1 },
      ...Array.from({ length: 24 }, (_, i) => ({ id: 100 + i, name: `测试电信 ${i + 1}`, udp: true, region: 1, bandwidth: 50, bandwidthMul: 1 })),
    ];
    await t.state({ accounts: { openfrp: { state: "connected", nodes } }, tunnels: [] });
    const page = await t.open(netUrl("生存服 · 朋友"), { setup: ctx => ctx.addInitScript(countDetailSwaps) });
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector('.np-nd[data-node="17"]');
    await page.fill(".np-nsearch input", "电信");
    await t.until(async () => (await page.locator('.np-nd[data-node="17"]').count()) === 0, "搜索生效");
    await t.until(() => page.evaluate(() => !document.querySelector(".np-nlist").getAnimations({ subtree: true }).length), "列表换完");
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "选完节点建隧道按钮亮起");

    const before = await page.evaluate(() => {
      const wrap = document.querySelector(".np-nwrap");
      wrap.scrollTop = 120;
      document.querySelector(".np-nlist").__keep = 1;
      document.querySelector(".np-nsearch input").__keep = 1;
      window.__vdet = [];
      return { top: wrap.scrollTop, canScroll: wrap.scrollHeight > wrap.clientHeight };
    });
    t.ok(before.canScroll && before.top > 0, "节点列表要能滚，才看得出滚动位置保没保住");

    await t.state({ accounts: { openfrp: { writeDelay: 1500 } } }); // 让新建慢一点，看得到忙的样子
    await page.click(".nt-act-btn");
    await t.until(async () => (await page.textContent(".nt-act-btn")).includes("创建中"), "主键转圈写创建中");
    const busy = await page.evaluate(() => ({
      btnOff: document.querySelector(".nt-act-btn").disabled,
      sameList: document.querySelector(".np-nlist")?.__keep === 1,
      sameSearch: document.querySelector(".np-nsearch input")?.__keep === 1,
      q: document.querySelector(".np-nsearch input")?.value,
      top: document.querySelector(".np-nwrap")?.scrollTop,
      swaps: window.__vdet.length,
    }));
    t.eq(busy, { btnOff: true, sameList: true, sameSearch: true, q: "电信", top: before.top, swaps: 0 },
      "忙的时候只换顶栏的按钮：节点列表、搜索框、滚动位置原样，右边没有整块换");

    await page.waitForSelector(".nt-bound .nt-card");
    await afterShellPoll(page);
    t.eq(await page.evaluate(() => window.__vdet), [{ dir: "out", cls: "np-panel" }, { dir: "in", cls: "nt-bound-wrap" }],
      "从点「新建隧道」到建好，右边整块只换一次：节点列表换成已绑隧道卡");
  },

  "跨平台切换时任务一步一步走，右边就地换（列表、搜索框的字和焦点都在），换成已绑隧道卡时整块换一次（12-06 闪烁）": async t => {
    await t.state({
      accounts: { openfrp: { state: "connected" }, natfrp: { state: "connected" } },
      tunnels: [{
        id: "tun-nf-game", provider: "natfrp", name: "surv_nf", platformName: "surv_nf", proxyId: "700088", nodeId: 9, nodeName: "某樱花节点",
        boundInstance: "生存服 · 朋友", purpose: "game", running: true, online: true, publicAddr: "frp-x.natfrp.cloud:12345", autoStart: false,
      }],
    });
    // 仿真的迁移一建就结束、隧道当场换好；真的要一步一步走。这里让任务查询先回第一步在跑、两轮以后一直回第二步在跑，
    // 用例看完了再放行（release）；没放行之前 /api/tunnels 回迁移前的样子
    let lastTunnels = "";
    let hold = false;
    let release = false;
    let polls = 0;
    const page = await t.open(netUrl("生存服 · 朋友"), {
      setup: async ctx => {
        await ctx.addInitScript(countDetailSwaps);
        await ctx.route("**/api/tunnels", async route => {
          if (route.request().method() !== "GET") return route.continue();
          if (hold && lastTunnels) return route.fulfill({ status: 200, contentType: "application/json; charset=utf-8", body: lastTunnels });
          const resp = await route.fetch();
          lastTunnels = await resp.text();
          return route.fulfill({ status: resp.status(), contentType: "application/json; charset=utf-8", body: lastTunnels });
        });
        await ctx.route("**/api/tasks/task-tunnel-move-*", async route => {
          const resp = await route.fetch();
          const body = await resp.json();
          polls++;
          if (!release) {
            const at = polls <= 2 ? 0 : 1;
            body.data.steps = body.data.steps.map((s, i) => ({ ...s, status: i < at ? "done" : i === at ? "running" : "pending" }));
            body.data.ended = false;
          } else {
            hold = false;
          }
          return route.fulfill({ status: resp.status(), contentType: "application/json; charset=utf-8", body: JSON.stringify(body) });
        });
      },
    });
    await page.waitForSelector(".nt-bound .nt-card");
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector('.np-nd[data-node="17"]');
    await page.fill(".np-nsearch input", "宿迁");
    await t.until(async () => (await page.locator('.np-nd[data-node="17"]').count()) === 0, "搜索生效");
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "选完节点切换按钮亮起");
    t.ok((await page.textContent(".nt-act-btn")).includes("切换至"), "已绑在樱花穿透，OpenFrp 这边主键写切换至");
    await page.evaluate(() => {
      document.querySelector(".np-nlist").__keep = 1;
      document.querySelector(".np-nsearch input").__keep = 1;
      window.__vdet = [];
    });

    hold = true;
    await page.click(".nt-act-btn");
    await page.focus(".np-nsearch input");
    // 第二步的字出来，说明点了以后又就地刷过；之后停在第二步再查两轮，主键不该每轮都换一颗（转圈会从头转）
    await t.until(async () => (await page.textContent(".nt-act-btn")).includes("启动并验证连接"), "主键跟着任务走到第二步");
    await page.evaluate(() => { document.querySelector(".nt-act-btn").__keep = 1; });
    // 下一轮查询发出来时上一轮的回音已经处理完（pollMoveTask 处理完再等 350 毫秒才查下一轮），所以等到第三轮
    const markAt = polls;
    await t.until(() => polls >= markAt + 3, "停在第二步又查了两轮");
    t.ok(await page.evaluate(() => document.querySelector(".nt-act-btn")?.__keep === 1), "步骤没变时主键不重画");
    const busy = await page.evaluate(() => {
      const inp = document.querySelector(".np-nsearch input");
      return {
        btnOff: document.querySelector(".nt-act-btn").disabled,
        sameList: document.querySelector(".np-nlist")?.__keep === 1,
        sameSearch: inp?.__keep === 1,
        q: inp?.value,
        focused: document.activeElement === inp,
        swaps: window.__vdet.length,
      };
    });
    t.eq(busy, { btnOff: true, sameList: true, sameSearch: true, q: "宿迁", focused: true, swaps: 0 },
      "任务每走一步只换顶栏的按钮：节点列表、搜索框的字和焦点原样，右边没有整块换");

    release = true;
    await page.waitForSelector(".nt-bound .nt-card");
    t.ok((await page.textContent(".nt-node-tag")).includes("#12"), "切过去以后是 OpenFrp #12 的已绑隧道卡");
    await afterShellPoll(page);
    t.eq(await page.evaluate(() => window.__vdet), [{ dir: "out", cls: "np-panel" }, { dir: "in", cls: "nt-bound-wrap" }],
      "从点「切换至 OpenFrp」到切好，右边整块只换一次：节点列表换成已绑隧道卡");
  },

  "联机页·Linux 无界面版设了公网地址（公网域名）：左边换成「直连」，地址、安全组那句、选连法卡片都跟着换": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck", publicHost: "mc.example.com" });
    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-page .np-lan-split");

    // 左边是「直连」那块：地球图标加「直连」，没有局域网列表开关、没有虚拟局域网
    t.eq(await page.locator(".np-direct").count(), 1, "左边应换成「直连」那块");
    t.eq(await page.textContent(".np-direct .np-lh-title"), "直连", "头上是「直连」");
    t.eq(await page.locator(".np-direct .k-sw").count(), 0, "没有「在局域网列表中显示」的开关");
    t.eq(await page.locator(".np-direct .np-vlan").count(), 0, "没有虚拟局域网那一块");
    t.ok(!(await page.textContent(".np-direct")).includes("在局域网列表中显示"), "不出现局域网列表的字样");

    // 地址：标签+悬停、大号地址
    t.eq(await page.textContent(".np-direct .np-lb"), "公网联机地址", "标签是「公网联机地址」");
    t.eq(await page.getAttribute(".np-direct .np-lb", "data-tip"), "玩家在多人游戏中添加服务器时使用此地址", "标签悬停");
    t.eq(await page.textContent(".np-direct .np-bigaddr-mono"), "mc.example.com:25566", "大号地址是 <主机>:<端口>");

    // 安全组那句：警告样式那行、悬停说得清楚
    const sg = await page.evaluate(() => {
      const el = document.querySelector(".np-direct .np-vnone.np-vps");
      const span = el && el.querySelector("span:last-child");
      return el ? { text: el.textContent, tip: (span && span.dataset.tip) || "" } : null;
    });
    t.ok(sg && sg.text.includes("需在云厂商控制台的安全组中放行 TCP 25566"), "安全组那句带端口号：" + (sg && sg.text));
    t.ok(sg && sg.tip.includes("「安全组」或「防火墙」") && sg.tip.includes("放行 TCP 25566") && sg.tip.includes("语音的 UDP 端口"), "悬停说清安全组与语音 UDP 端口");

    // 复制键复制公网地址
    await page.evaluate(() => {
      window.__copied = [];
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async txt => { window.__copied.push(txt); } } });
    });
    await page.click(".np-direct .np-bigaddr .k-btn-ico");
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "应复制公网地址");
    t.eq(await page.evaluate(() => window.__copied[0]), "mc.example.com:25566", "复制的是公网地址");

    // 选连法卡片：名字、小字、悬停
    const card = await page.evaluate(() => {
      const b = document.querySelector('.np-vcard[data-via="lan"]');
      return { name: b.querySelector(".np-vcard-name").textContent, meta: b.querySelector(".np-vcard-meta").textContent, tip: b.dataset.tip };
    });
    t.eq(card.name, "直连 / 自建 frps", "左边那张卡改名");
    t.eq(card.meta, "公网直连 / 连接自有服务端", "卡片小字");
    t.eq(card.tip, "云服务器有公网地址，玩家可直接连接，通常无需内网穿透；需在云厂商控制台的安全组中放行游戏端口", "卡片悬停");

    // 右边「自建 frps」那块不动；直连时不出现去设置的淡字
    t.eq(await page.locator(".np-frpp").count(), 1, "右边自建 frps 那块还在");
    t.eq(await page.locator(".np-pubhint").count(), 0, "直连时不出现去设置的淡字");

    // 详情页页头的联机地址也是公网地址（页头和首页共用 parts/inst-util.js 的 getAddrInfo；12-19 主控在真页面里看到页头还是局域网 IP 补的）
    await t.until(async () => (await page.textContent(".in-addr-v")) === "mc.example.com:25566", "页头的联机地址应换成公网地址");
    t.eq(await page.getAttribute(".in-addr .k-btn-ico", "aria-label"), "复制公网联机地址", "页头复制键是「复制公网联机地址」");
  },

  "联机页·Linux 无界面版设了公网地址、代理端还没启动过（端口不知道）：「直连」不写端口、不提示放行具体端口": async t => {
    // Codex 12-19 复审：详情页给面板的端口在代理端第一次启动前是 25565 兜底，「直连」那块原来会写成 mc.example.com:25565、提示放行 TCP 25565
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck", publicHost: "mc.example.com", inst: { name: "群组代理", connectPort: 0 } });
    const page = await t.open(netUrl("群组代理"));
    await page.waitForSelector(".nt-page .np-lan-split");
    t.eq(await page.locator(".np-direct").count(), 1, "左边是「直连」");
    t.eq(await page.textContent(".np-direct .np-bigaddr-mono"), "mc.example.com:", "端口不知道时地址不写端口");
    t.ok((await page.textContent(".np-direct .np-bigaddr")).includes("端口启动后才知道"), "写明端口启动后才知道");
    t.eq(await page.locator(".np-direct .np-bigaddr .k-btn-ico").count(), 0, "端口不知道时不给复制键");
    const sg = await page.textContent(".np-direct .np-vps");
    t.ok(sg.includes("放行游戏端口") && !/TCP \d/.test(sg), "安全组那句不写具体端口：" + sg);
  },

  "联机页·Linux 无界面版没设公网地址（页面开在回环地址上）：照旧局域网那块，底下有去「设置 → 内网穿透」的淡字链接": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-page .np-lan-split");

    t.eq(await page.locator(".np-direct").count(), 0, "取不到公网地址时不换「直连」");
    const left = page.locator(".np-lanp:not(.np-frpp)");
    t.eq(await left.locator(".np-lh-title").textContent(), "局域网", "照旧是局域网那块");
    t.eq(await left.locator(".k-sw").count(), 1, "「在局域网列表中显示」开关照旧在");
    t.eq(await left.locator(".np-vlan").count(), 1, "虚拟局域网那块照旧在");

    // 块底下那行淡字，「设置 → 内网穿透」能点、跳到那一格
    const hint = await page.evaluate(() => {
      const el = document.querySelector(".np-pubhint");
      const link = el && el.querySelector(".k-link");
      return el ? { text: el.textContent, link: link && link.textContent } : null;
    });
    t.ok(hint, "应有那行淡字");
    t.ok(hint.text.includes("云服务器可在") && hint.text.includes("中填写公网地址"), "淡字内容：" + hint.text);
    t.eq(hint.link, "「设置 → 内网穿透」", "链接文字");
    await page.click(".np-pubhint .k-link");
    await t.until(async () => (await page.evaluate(() => location.hash)) === "#/settings/tunnels", "点了链接去 #/settings/tunnels");
  },

  "联机页·Windows 版不变：即使设了 publicHost 也不换「直连」，没有那行淡字，卡片名字照旧": async t => {
    await t.state({ publicHost: "mc.example.com" }); // Windows 版即使设了也不换
    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-page .np-lan-split");
    t.eq(await page.locator(".np-direct").count(), 0, "Windows 不出「直连」");
    t.eq(await page.locator(".np-pubhint").count(), 0, "Windows 不出那行淡字");
    t.eq(await page.textContent(".np-lanp:not(.np-frpp) .np-lh-title"), "局域网", "左边照旧是局域网那块");
    const card = await page.evaluate(() => {
      const b = document.querySelector('.np-vcard[data-via="lan"]');
      return { name: b.querySelector(".np-vcard-name").textContent, meta: b.querySelector(".np-vcard-meta").textContent };
    });
    t.eq(card.name, "局域网 / 自建 frps", "卡片名字照旧");
    t.eq(card.meta, "同一 Wi-Fi / 连接自有服务端", "卡片小字照旧");
  },

  "联机页·appInfo 变了面板跟着换：公网地址无关的项变时不重建（输入框焦点与草稿都在），设了公网地址就换成「直连」": async t => {
    await t.state({
      platform: "linux", headless: true, base: "/var/lib/minedeck",
      stage3: { frps: { addr: "frp.example.com", port: 7000, tokenSet: true } },
    });
    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-page .np-lan-split");
    t.eq(await page.locator(".np-direct").count(), 0, "一开始没设公网地址，是局域网那块");

    // 自建 frps 开起来、公网端口框里打字并聚焦
    await page.click(".np-frpp .k-sw");
    await page.fill(".np-frps-sec .np-inp", "30000");
    const field = await page.waitForSelector(".np-frps-sec .np-inp");
    await field.evaluate(el => { el.focus(); el.setSelectionRange(1, 4, "backward"); });
    const checkPort = async () => {
      const result = await field.evaluate(el => [
        el === document.querySelector(".np-frps-sec .np-inp"), document.activeElement === el,
        el.value, el.selectionStart, el.selectionEnd, el.selectionDirection,
      ]);
      t.eq(result, [true, true, "30000", 1, 4, "backward"], "保留输入节点、焦点、草稿和选区");
    };

    // appInfo 变了但变的是公网地址无关的项（Webhook 地址）：面板不该整块重建
    await t.state({ webhookUrl: "https://hooks.example.com/x" });
    await page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      await appInfo.refresh();
    });
    await page.waitForTimeout(300); // 等可能的重画走完
    t.eq(await page.evaluate(() => !!document.activeElement && document.activeElement.classList.contains("np-inp")), true, "公网端口框不应丢焦点");
    t.eq(await page.inputValue(".np-frps-sec .np-inp"), "30000", "草稿不应丢");
    t.eq(await page.locator(".np-direct").count(), 0, "公网地址没变不该换块");

    // 设了公网地址：面板跟着换成「直连」
    await t.state({ publicHost: "mc.example.com" });
    await page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      await appInfo.refresh();
    });
    await t.until(async () => (await page.locator(".np-direct").count()) === 1, "设了公网地址后应换成「直连」");
    t.eq(await page.textContent(".np-direct .np-bigaddr-mono"), "mc.example.com:25566", "地址跟着换");
    t.eq(await page.textContent('.np-vcard[data-via="lan"] .np-vcard-name'), "直连 / 自建 frps", "卡片名字跟着换");
    await checkPort();
    const [first, second] = t.mock.state.stage3.lanIps;
    await t.state({ publicHost: "", stage3: { lanIps: [second, first] } });
    await page.evaluate(async () => (await import("./js/core/data.js")).appInfo.refresh());
    await page.waitForSelector(".np-lan-split .np-vlan");
    t.eq(await page.textContent(".np-lanp:not(.np-frpp) .np-bigaddr-mono"), second + ":25566", "切回局域网时直接使用最新地址");
    t.eq(await page.locator(".np-direct").count(), 0, "清空地址后恢复局域网");
    await checkPort();

    // 直连切回局域网后网卡也可能变化。新列表继续响应更新，右栏仍不动。
    await t.state({ stage3: { lanIps: [first], vlans: [{ name: "测试网络", ip: second }] } });
    await page.evaluate(() => dispatchEvent(new Event("focus")));
    await t.until(async () => await page.textContent(".np-vlan .np-netrow-name") === "测试网络", "网卡变化后恢复虚拟局域网列表");
    t.eq(await page.textContent(".np-lanp:not(.np-frpp) .np-bigaddr-mono"), first + ":25566", "使用新的局域网地址");
    await checkPort();
  },

  "联机页·公网地址从哪来（publicHostInfo）：设置里填的优先，Windows 一律不直连，没填时回环地址不算": async t => {
    const page = await t.open(netUrl("机械动力整合包"));
    await page.waitForSelector(".nt-page .np-lan-split");
    const info = () => page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      await appInfo.refresh();
      const m = await import("./js/core/public-host.js");
      return m.publicHostInfo();
    });

    // Windows（默认）：即使设了 publicHost 也不直连
    await t.state({ publicHost: "mc.example.com" });
    t.eq(await info(), { host: "mc.example.com", source: "config", direct: false }, "Windows 版一律 direct: false");

    // Linux 无界面版：设置里填的优先；填的是私网地址也以它为准（管理员自己定的）
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    t.eq(await info(), { host: "mc.example.com", source: "config", direct: true }, "Linux 无界面版+设了公网地址：直连");
    await t.state({ publicHost: "192.168.1.5" });
    t.eq(await info(), { host: "192.168.1.5", source: "config", direct: true }, "设置里填的即使私网地址也以它为准");

    // 没填时看地址栏：页面开在 127.0.0.1（回环）上，不算，取不到就空着
    await t.state({ publicHost: "" });
    t.eq(await info(), { host: "", source: "", direct: false }, "回环地址不算，取不到就空着");
  },
};
