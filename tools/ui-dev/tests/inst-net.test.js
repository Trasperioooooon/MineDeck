// 服务器详情页 · 联机标签测试（B3-06 / B3-07 / B4-07 / C1 / C9）。
"use strict";

const netUrl = name => `#/inst/${encodeURIComponent(name)}/net`;

module.exports = {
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
    await page.click('.nt-legacy-frps button:has-text("改用设置里的")');
    await t.until(() => {
      const tun = t.mock.state.tunnels.find(x => x.id === "tun-legacy");
      return tun && tun.serverAddr === "" && tun.serverPort === 0;
    }, "老独立隧道已改用全局设置里的 frps");
    await t.until(async () => (await page.locator(".nt-legacy-frps").count()) === 0, "改用后老提示条消失");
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
    t.ok((await buildBtn.textContent()).includes("建隧道"), "无隧道时右上角按钮为「建隧道」");
    await buildBtn.click();

    // 建好并启动后切到已绑定卡片视图
    await page.waitForSelector(".nt-bound .nt-card");
    t.ok((await page.textContent(".nt-card .nt-addr-val")).includes("openfrp"), "已绑定卡片显示公网地址");

    // 运行中直接拨动「跟随服务器启动」（走 PUT /api/tunnels/{id}/autostart）
    const autoBtn = page.locator('.nt-card:not(.nt-voice-card) .nt-card-foot .k-sw');
    t.eq(await autoBtn.getAttribute("aria-checked"), "false", "新建隧道跟随服务器启动默认关");
    await autoBtn.click();
    await t.until(() => t.mock.state.tunnels.some(x => x.boundInstance === "生存服 · 朋友" && x.autoStart === true), "运行中即时开启跟随启动");

    // 点「更换节点」走 C9 原子迁移成功
    await page.click('.nt-card-acts button:has-text("更换节点")');
    await page.waitForSelector(".nt-swap-left");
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
    await page.click('.nt-act-btn:has-text("确认更换")');
    await page.waitForSelector(".k-toast");
    t.ok((await page.textContent(".k-toast")).includes("原隧道保持不变"), "迁移失败明确提示原隧道保持不变");
    t.ok(t.mock.state.tunnels.some(x => x.id === "tun-keep" && x.nodeId === 12), "后端原隧道未被删除");
  },
};
