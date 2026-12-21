// 窄屏（手机）下详情页「联机」标签的排法与要紧操作，以及共用件 parts/net-panel 在新建向导第四步的排法
// （向导第四步、导入联机步、详情页「联机」三处共用 net-panel，规则要两处都成立）。
// 排版用 tests/narrow.js 的 openNarrow + checkPage 量（PHONES 两种手机都量，checkPage 连滚到底一起量）；
// 各状态用仿真后端摆出来再量：几张联机方式卡之间切换每种都量、连上平台账号后的节点列表与选节点、
// 自建 frps 填端口（含报错字样）、语音隧道卡的几种样子（没建、就地走步骤、失败重试、建好）、
// 自建 frps 的「语音 UDP」一行。仿真后端怎么摆见 inst-net.test.js / parts-net-panel.test.js / voice-setup.test.js。
"use strict";

const { PHONES, SMALL, TABLET, openNarrow, audit, checkPage, fakeKeyboard } = require("./narrow");

const netUrl = name => `#/inst/${encodeURIComponent(name)}/net`;
const SURV = "生存服 · 朋友"; // Paper 1.21.4，默认仿真后端里绑着一条 OpenFrp 游戏隧道
const MOD = "机械动力整合包"; // Forge 1.20.1，一键装得了 Simple Voice Chat

const showBad = bad => bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n");
// 量以前先安定下来：换视图是淡出淡入（swapItems），平台数据回来也会触发一次；淡到一半量会把按钮
// 算成「藏着」（全透明却点得到）。等一小会儿、再等有限长的动画走完（转圈那种无限动画不算）。
async function settle(t, page) {
  await page.waitForTimeout(500);
  await t.until(() => page.evaluate(() => {
    const v = document.querySelector(".np-vdet");
    if (!v) return true;
    return !v.getAnimations({ subtree: true }).some(a => {
      const timing = a.effect && a.effect.getTiming ? a.effect.getTiming() : {};
      return timing.iterations !== Infinity && a.playState === "running";
    });
  }), "视图换完");
}
// 量一块：先安定下来再照 checkPage 量（连滚到底一起量，滚到底还压在底部胶囊下面的也查）。
async function okAudit(t, page, root, title) {
  await settle(t, page);
  await checkPage(t, page, title, { root });
}

// 绑在 MOD 上的 OpenFrp 游戏隧道、语音隧道、自建 frps 游戏隧道（用设置里的服务端、跟随服务器启动）
const gameTun = (o = {}) => ({ id: "tun-g", provider: "openfrp", name: "create_game", platformName: "create_game", proxyId: "1001",
  nodeId: 12, nodeName: "宿迁电信", boundInstance: MOD, purpose: "game", running: true, online: true,
  publicAddr: "cn-sq-ct-1.openfrp.top:23456", autoStart: true, ...o });
const voiceTun = (o = {}) => ({ id: "tun-v", provider: "openfrp", name: "create_voice", platformName: "create_voice", proxyId: "1002",
  nodeId: 12, nodeName: "宿迁电信", boundInstance: MOD, purpose: "voice", running: true, online: true,
  publicAddr: "cn-sq-ct-1.openfrp.top:23457", autoStart: true, ...o });
const customTun = (o = {}) => ({ id: "tun-c", provider: "custom", name: "机械动力-frps", boundInstance: MOD, purpose: "game", proto: "tcp",
  running: true, online: true, autoStart: true, remotePort: 25566, localPort: 25566, publicAddr: "frp.global.example:25566", ...o });

// 节点多到一屏放不下、名字有长有短，量「很多条数据」时的排法
const MANY_NODES = [
  { id: 12, name: "宿迁电信", udp: true, comments: "推荐游戏联机", region: 1, bandwidth: 100, bandwidthMul: 1, portRange: [10000, 59999] },
  { id: 17, name: "镇江多线", udp: true, region: 1, bandwidth: 50, bandwidthMul: 1, extAddress: true },
  { id: 23, name: "香港 CN2", udp: true, region: 2, bandwidth: 30, bandwidthMul: 2, tier: "vip", block: "tier" },
  ...Array.from({ length: 12 }, (_, i) => ({ id: 100 + i, name: `测试节点番号${i + 1}号线路`, udp: true, region: 1, bandwidth: 50, bandwidthMul: 1,
    comments: "这是一条用来撑长列表的测试节点说明文字，看看描述折几行" })),
];

module.exports = {
  "联机页·已绑隧道（游戏+语音两张卡）：两种手机上排得下，320 窄屏与竖屏平板也量一遍": async t => {
    for (const v of [...PHONES, SMALL, TABLET]) {
      const page = await openNarrow(t, netUrl(MOD), {
        viewport: v,
        local: true,
        state: {
          accounts: { openfrp: { state: "connected" } },
          music: { inst: { [MOD]: { svc: true, svcVersion: "1.20.1-2.5.24" } } },
          tunnels: [gameTun(), voiceTun()],
        },
      });
      await page.waitForSelector(".nt-bound .nt-voice-card:not(.is-empty)");
      await settle(t, page);
      await checkPage(t, page, `联机页·已绑（${v.width}×${v.height}）`);
    }
  },

  "联机页·三张联机方式卡之间切换，每一种都量一遍（局域网/自建 frps、OpenFrp 节点列表、樱花密钥）": async t => {
    const page = await openNarrow(t, netUrl(MOD), {
      local: true,
      state: {
        accounts: { openfrp: { state: "connected" }, natfrp: { state: "none" } },
        stage3: {
          frps: { addr: "frp.global.example", port: 7000, tokenSet: true },
          vlans: [{ name: "Radmin VPN", ip: "26.18.4.77" }, { name: "ZeroTier One", ip: "10.147.20.3" }],
        },
        tunnels: [],
      },
    });
    await page.waitForSelector(".np-lan-split");
    await okAudit(t, page, ".nt-page", "局域网/自建 frps");

    // OpenFrp：账号连着，直接是节点列表
    await page.tap('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector(".np-nd");
    await okAudit(t, page, ".nt-page", "OpenFrp 节点列表");

    // 樱花穿透：没连，是访问密钥框
    await page.tap('.np-vcard[data-via="natfrp"]');
    await page.waitForSelector(".np-keyrow input");
    await okAudit(t, page, ".nt-page", "樱花密钥框");

    // 切回局域网，两栏是否还排得下
    await page.tap('.np-vcard[data-via="lan"]');
    await page.waitForSelector(".np-lan-split");
    await okAudit(t, page, ".nt-page", "切回局域网");
  },

  "联机页·连上 OpenFrp 后节点列表排得下：筛一片、勾一个、选一个节点，再切「已有隧道」选一条": async t => {
    const page = await openNarrow(t, netUrl(SURV), {
      local: true,
      state: { accounts: { openfrp: { state: "connected", nodes: MANY_NODES } }, tunnels: [] },
    });
    await page.tap('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector(".np-nd");
    await settle(t, page);
    await checkPage(t, page, "OpenFrp 节点列表（多条）", { root: ".nt-page" });

    // 筛选片横着滑的条：换一片「支持 UDP」
    await page.tap('.np-nf[data-nfil="udp"]');
    await page.waitForTimeout(200);
    await okAudit(t, page, ".nt-page", "筛「支持 UDP」以后");

    // 勾选键：把满载的也显示出来
    await page.tap('[data-ck="full"]');
    await page.waitForTimeout(200);
    await okAudit(t, page, ".nt-page", "勾选「满载」以后");

    // 选一个节点，右上角主键亮起
    await page.tap('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "选完节点主键亮起");
    await okAudit(t, page, ".nt-page", "选了节点以后");

    // 切「已有隧道」：行信息放不下一行要折得开
    await page.tap('.np-nbar .k-seg-opt[data-value="use"]');
    await page.waitForSelector(".np-trow");
    await okAudit(t, page, ".nt-page", "已有隧道列表");
    await page.tap('.np-trow[data-proxy="203117"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "选完隧道主键亮起");
    await okAudit(t, page, ".nt-page", "选了已有隧道以后");
  },

  "联机页·自建 frps 那块填端口：报错字样独占一行排得下，填合法端口地址实时拼上": async t => {
    const page = await openNarrow(t, netUrl(MOD), {
      local: true,
      state: { stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } }, tunnels: [] },
    });
    await page.waitForSelector(".np-frpp .k-sw");
    await okAudit(t, page, ".nt-page", "自建 frps 关着");

    // 拨开开关，填一个非法端口点保存 → 报错字样出来
    await page.tap(".np-frpp .k-sw");
    await page.fill(".np-frps-sec .np-inp", "99999");
    await page.tap(".np-frps-foot button");
    await page.waitForSelector(".np-fmsg:not(:empty)");
    await okAudit(t, page, ".nt-page", "端口报错");

    // 改成合法端口：报错收起，公网地址实时拼上
    await page.fill(".np-frps-sec .np-inp", "25588");
    await page.waitForSelector(".np-fmsg:empty", { state: "attached" });
    t.eq((await page.textContent(".np-frpp .np-bigaddr-mono")).trim(), "frp.global.example:25588", "公网地址实时拼上端口");
    await okAudit(t, page, ".nt-page", "填了合法端口");
  },

  "联机页·软键盘弹出时：自建 frps 端口框聚焦打字，键盘盖住 320 高也滚得到、点得到，整页照旧排得下": async t => {
    const page = await openNarrow(t, netUrl(MOD), {
      local: true,
      setup: fakeKeyboard,
      state: { stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } }, tunnels: [] },
    });
    await page.waitForSelector(".np-frpp .k-sw");
    await page.tap(".np-frpp .k-sw"); // 拨开自建 frps，端口框才可打字
    const inp = page.locator(".np-frps-sec .np-inp");
    await inp.focus(); // 焦点在能打字的地方，键盘才算开着
    await page.evaluate(() => __setKb(320));
    await t.until(() => page.evaluate(() => document.documentElement.hasAttribute("data-kb")
      && getComputedStyle(document.documentElement).getPropertyValue("--kb").trim() === "320px"), "仿真键盘生效（data-kb、--kb=320px）");
    await inp.fill("25588");
    t.eq(await inp.inputValue(), "25588", "键盘开着照常打字");

    // 输入框滚到屏幕中间，正中间那一点点得到（没被键盘或胶囊盖住）
    const hit = await page.evaluate(() => {
      const el = document.querySelector(".np-frps-sec .np-inp");
      el.scrollIntoView({ block: "center" });
      const r = el.getBoundingClientRect();
      const h = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return !!h && (h === el || el.contains(h) || h.contains(el));
    });
    t.ok(hit, "端口框正中间点得到");
    await okAudit(t, page, ".nt-page", "键盘开着");
  },

  "联机页·语音隧道卡：没建的虚线框、就地走步骤的样子都排得下": async t => {
    const page = await openNarrow(t, netUrl(MOD), {
      local: true,
      state: {
        accounts: { openfrp: { state: "connected" } },
        music: { inst: { [MOD]: { svc: true, svcVersion: "1.20.1-2.5.24" } } },
        tunnels: [gameTun()],
        startflow: { stepMs: 5000 }, // 步子放慢，量得到进行中的样子
      },
    });
    await page.waitForSelector(".nt-voice-card.is-empty");
    await okAudit(t, page, ".nt-page", "语音卡（没建）");

    // 点「新建语音隧道」：卡片里就地一行一行走
    await page.tap(".nt-voice-card.is-empty button.k-btn-pri");
    await page.waitForSelector(".nt-voice-card .vs-steps");
    await page.waitForTimeout(300);
    await okAudit(t, page, ".nt-page", "语音卡（走步骤中）");
  },

  "联机页·语音隧道卡：某一步失败给报错加「重试」，重试以后建好换成语音隧道卡": async t => {
    const page = await openNarrow(t, netUrl(MOD), {
      local: true,
      state: {
        accounts: { openfrp: { state: "connected" } },
        music: { inst: { [MOD]: { svc: true, svcVersion: "1.20.1-2.5.24" } } },
        tunnels: [gameTun()],
        startflow: { fail: "tunnel", stepMs: 120 }, // 只失败一次，重试就好
      },
    });
    await page.waitForSelector(".nt-voice-card.is-empty");
    await page.tap(".nt-voice-card.is-empty button.k-btn-pri");
    await page.waitForSelector(".nt-voice-card .vs-err", { timeout: 8000 });
    await okAudit(t, page, ".nt-page", "语音卡（失败）");

    // 重试：从没做完的那一步接着做，做完换成建好的语音隧道卡
    await page.tap(".nt-vretry button");
    await page.waitForSelector(".nt-voice-card:not(.is-empty)", { timeout: 15000 });
    await okAudit(t, page, ".nt-page", "语音卡（建好）");
    t.ok(t.mock.state.tunnels.some(x => x.purpose === "voice" && x.boundInstance === MOD), "仿真后端里已建成语音隧道");
  },

  "联机页·自建 frps 的「语音 UDP」一行：开启、走步骤、失败重试、建好几种样子都排得下": async t => {
    const page = await openNarrow(t, netUrl(MOD), {
      local: true,
      state: {
        stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } },
        music: { inst: { [MOD]: { svc: true, svcVersion: "1.20.1-2.5.24" } } },
        tunnels: [customTun()],
        startflow: { fail: "tunnel", stepMs: 3000 }, // 先走到「正在新建语音隧道」，再失败一次
      },
    });
    await page.waitForSelector(".nt-fvoice");
    await okAudit(t, page, ".nt-page", "语音 UDP 行（没开）");

    // 点「开启」：右边写正在做哪一步
    await page.tap(".nt-fvoice button");
    await page.waitForSelector(".nt-fv-spin");
    await okAudit(t, page, ".nt-page", "语音 UDP 行（走步骤中）");

    // 失败：一句短话加「重试」
    await page.waitForSelector(".nt-fv-bad", { timeout: 15000 });
    await okAudit(t, page, ".nt-page", "语音 UDP 行（失败）");

    // 重试以后建好：状态加删除键
    await page.tap(".nt-fvoice button:has-text(\"重试\")");
    await page.waitForSelector(".nt-fvoice button[aria-label=\"删除语音隧道\"]", { timeout: 15000 });
    await okAudit(t, page, ".nt-page", "语音 UDP 行（建好）");
  },

  "联机页·删除隧道的「更多」菜单与确认框在窄屏里排得下": async t => {
    const page = await openNarrow(t, netUrl(MOD), {
      local: true,
      state: {
        accounts: { openfrp: { state: "connected" } },
        music: { inst: { [MOD]: { svc: true, svcVersion: "1.20.1-2.5.24" } } },
        tunnels: [gameTun(), voiceTun()],
      },
    });
    await page.waitForSelector(".nt-bound .nt-card");
    await settle(t, page);

    // 卡片右上角「更多」→ 菜单
    await page.tap('.nt-card-acts button[aria-label="更多隧道操作"]');
    await page.waitForSelector("#menus .k-menu");
    await page.waitForTimeout(300);
    let bad = await audit(page, { root: "#menus .k-menu" });
    t.ok(!bad.length, "「更多」菜单有 " + bad.length + " 处排不下：\n" + showBad(bad));

    // 「删除隧道…」→ 确认框（里面是 nt-del-* 那几行）
    await page.tap('#menus .k-menu-it:has-text("删除隧道…")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.waitForTimeout(400);
    bad = await audit(page, { root: "#dialogs .k-dlg" });
    t.ok(!bad.length, "删除确认框有 " + bad.length + " 处排不下：\n" + showBad(bad));
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("同时删除"), "确认框里的开关行在");
    await page.tap('#dialogs [data-key="cancel"]');
  },

  "新建向导第四步（net-panel pick 模式）：两种手机上排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, "#/new", { viewport: v });
      await page.waitForSelector(".s3-vrow.is-on");
      // 选玩法、核心、版本，一路「下一步」走到第四步（同 narrow-new.test.js 的走法）
      await page.tap('.s3-play[data-play="mod"]');
      await page.waitForSelector('[data-core-pick="fabric"]');
      await page.tap('[data-core-pick="fabric"]');
      await page.waitForSelector(".s3-vrow.is-on");
      await page.tap(".s3-vrow:not(.is-on):not(.is-dis) >> nth=0");
      await page.waitForTimeout(150);
      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".mc-card");
      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".s3-cov");
      await page.fill(".s3-ie.is-title", `窄屏联机服${v.width}`);
      await page.waitForTimeout(300);
      await page.tap("#nw-eula .k-sw");
      await page.tap("#wnav .wbtn-next");
      await page.waitForSelector(".np-root");
      await page.waitForTimeout(600);
      await settle(t, page);
      await checkPage(t, page, `向导第四步（${v.width}×${v.height}）`, { root: ".np-root" });
    }
  },
};
