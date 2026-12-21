// 窄屏（手机）下「扩展」三子页（游戏内 AI、AI 伙伴、音乐共享）的排法与要紧操作。
// 排版用 tests/narrow.js 的 openNarrow + checkPage 量（PHONES 两种手机都量，checkPage 连滚到底一起量）；
// 要紧的操作用 page.tap 点、用 audit 量样子。仿真后端怎么摆见 inst-ext.test.js。
// 手机上来的一律是局域网设备（openNarrow 默认非本机）：游戏内 AI 是只读的（改设置要本机），
// 要量能编辑、带保存条的样子就传 local: true。音乐共享、AI 伙伴只有模组端（机械动力整合包）才画出来。
// 注意：同一条用例里几次 openNarrow 共用一个仿真后端，状态会留到下一次开页，
// 所以每块开页都把自己依赖的状态整份摆清楚（音乐用 reset，伙伴把模组/设置/伙伴列表重摆）。
"use strict";

const { PHONES, openNarrow, audit, checkPage } = require("./narrow");

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const PAPER = "生存服 · 朋友"; // Paper，运行中，游戏内 AI 带问答记录
const FORGE = "机械动力整合包"; // Forge 1.20.1，停着；音乐共享与 AI 伙伴只有它有
const CP_DENY = ["minecraft:villager", "minecraft:wandering_trader", "minecraft:iron_golem", "minecraft:snow_golem", "minecraft:allay"];

const showBad = bad => bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n");

// 点掉还留在屏幕上的普通提示（点一下就收），免得它盖住下面要量的东西
const clearToasts = async page => {
  for (let i = 0; i < 6 && (await page.locator(".k-toast").count()); i++) {
    await page.locator(".k-toast").first().tap().catch(() => {});
    await page.waitForTimeout(150);
  }
};
const auditOk = async (t, page, root, msg) => {
  await clearToasts(page);
  await settleSavebar(page);
  const bad = await audit(page, root ? { root } : {});
  t.ok(!bad.length, `${msg}：\n${showBad(bad)}`);
};
const check = async (t, page, title) => {
  await clearToasts(page);
  await settleSavebar(page);
  await checkPage(t, page, title);
};
// 保存条刚变脏时「放弃修改」在淡入，动画中途是全透明的，会被报成「藏着」
const settleSavebar = async page => {
  if (await page.locator(".k-sbar.is-dirty").count()) await page.waitForTimeout(400);
};
// 等弹窗的入场动画结束再量（动画中途是全透明的，会被报成「藏着」）
const settleDlg = page => page.waitForTimeout(400);
const segOpt = (page, root, v) => page.tap(`${root} .ex-top .k-seg-opt[data-value="${v}"]`);

// AI 伙伴「已经装好、开着、服务器运行中」的样子：模组齐、一个禁挖区域、两个伙伴（一个在采集、一个空闲）、两条事件
const CP_LIVE_STATE = {
  inst: { name: FORGE, status: "running" },
  cp: {
    inst: {
      [FORGE]: {
        mods: {
          minedeck_companion: { state: "ok", version: "0.2.0", files: [{ file: "minedeck-companion-forge-1.20.1-0.2.0.jar", version: "0.2.0", keep: true }] },
          playerengine: { state: "ok", version: "1.20.1-1.4.0", files: [{ file: "playerengine-forge-1.20.1-1.4.0.jar", version: "1.20.1-1.4.0", keep: true }] },
        },
        settings: { enabled: true, zones: [{ name: "base", dim: "minecraft:overworld", min: [-10, -64, -10], max: [10, 320, 10] }], attackDeny: [...CP_DENY] },
        nextId: 3, nextTask: 3, // 预设的两个伙伴占了 1、2，刷出新的从 3 起，别撞号
        comps: [
          { id: 1, uuid: "u1", name: "小方", owner: "Steve", dim: "minecraft:overworld", x: 32.5, y: 64, z: -383.5, health: 20, maxHealth: 20, state: "busy",
            task: { id: 1, companion: 1, op: "collect", args: { item: "minecraft:oak_log", count: 3 }, timeout: 600, startedAt: Date.now() }, lastResult: null },
          { id: 2, uuid: "u2", name: "阿木", owner: "", dim: "minecraft:the_nether", x: 1.5, y: 70, z: 2.5, health: 14.5, maxHealth: 20, state: "idle", task: null,
            lastResult: { task: { id: 2, companion: 2, op: "follow", args: { player: "Steve" } }, result: "done", seconds: 5, at: Date.now() } },
        ],
        events: [
          { t: new Date().toISOString(), level: "warn", text: "伙伴模组心跳超时，正在重连", event: "" },
          { t: new Date().toISOString(), level: "info", text: "刷出了伙伴「小方」（主人 Steve）", event: "spawned", companion: 1, name: "小方" },
        ],
      },
    },
  },
};

// AI 伙伴「模组还没装」的样子（每轮都整份重摆，前面的轮次装过、改过的状态不能漏进来）
const CP_MISSING_STATE = {
  inst: { name: FORGE, status: "stopped" },
  cp: {
    inst: {
      [FORGE]: {
        mods: {
          minedeck_companion: { state: "missing", files: [] },
          playerengine: { state: "missing", files: [] },
          architectury: { state: "ok", version: "9.2.14", files: [{ file: "architectury-9.2.14-forge.jar", version: "9.2.14", keep: true }] },
        },
        settings: { enabled: false, zones: [], attackDeny: [...CP_DENY] },
        comps: [], events: [], restart: false,
      },
    },
  },
};

// 音乐共享「服务器运行中、桥接模组已装」的样子（reset 清掉前面轮次留下的广播、local 等）
const musicReady = () => ({
  inst: { name: FORGE, status: "running" },
  music: { reset: true, local: true, inst: { [FORGE]: { bridge: "main" } } },
});

module.exports = {
  "游戏内 AI：两种手机上排得下（设置、问答记录、识别测试三段，总开关关着和开着都量）": async t => {
    for (const v of PHONES) {
      for (const enabled of [false, true]) {
        const page = await openNarrow(t, instUrl(PAPER, "ext/gameai"), {
          viewport: v,
          state: {
            stage4: { active: true },
            // 开着的时候顺便把「未开启白名单」的警告行也摆出来量
            gc: { inst: { [PAPER]: { whitelistOn: false, settings: { enabled, allowed: enabled ? ["Steve"] : [] } } } },
          },
        });
        await page.waitForSelector(".ex-gai .ex-pane");
        const tag = `游戏内AI·${enabled ? "开着" : "关着"}`;
        await check(t, page, `${tag}·设置`);

        await segOpt(page, ".ex-gai", "log");
        await page.waitForSelector(".ex-rec");
        await check(t, page, `${tag}·问答记录`);

        await segOpt(page, ".ex-gai", "test");
        await page.waitForSelector('[data-act="run-test"]');
        await page.tap('button:has-text("填入示例")');
        await page.tap('[data-act="run-test"]');
        await page.waitForSelector(".ex-verdict");
        await check(t, page, `${tag}·识别测试`);
      }
    }
  },

  "游戏内 AI：窄屏里拨开一个命令模板并保存、开白名单弹窗、前缀输错拦住（本机可编辑的样子）": async t => {
    const page = await openNarrow(t, instUrl(PAPER, "ext/gameai"), {
      local: true,
      state: { stage4: { active: true }, gc: { inst: { [PAPER]: { whitelistOn: false, settings: { enabled: true, allowed: ["Steve"] } } } } },
    });
    await page.waitForSelector(".ex-gai .ex-pane");

    // 未开启白名单的警告行里的键点得开弹窗，弹窗里的勾选列表排得下
    await page.waitForSelector(".ex-warn .ex-gbtn");
    await page.tap(".ex-warn .ex-gbtn");
    await page.waitForSelector("#dialogs .k-dlg");
    await settleDlg(page);
    await auditOk(t, page, "#dialogs .k-dlg", "开白名单弹窗排得下");
    await page.tap('#dialogs .k-dlg .k-btn:has-text("取消")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消关闭弹窗");

    // 拨开一个命令模板：保存条出来，吸在底下也量一量，然后保存
    await page.tap('.ex-tr[data-tpl="gamemode"] .k-sw');
    await page.waitForSelector(".ex-gai .k-sbar.is-dirty");
    await page.waitForTimeout(400); // 等保存条里「放弃修改」的淡入结束
    await auditOk(t, page, ".ex-gai", "拨开模板、保存条出来以后排得下");
    await page.tap(".ex-gai .k-sbar-save");
    await t.until(async () => !(await page.locator(".ex-gai .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存成功恢复干净");
    t.eq(t.mock.state.gc.insts[PAPER].settings.templates.gamemode, true, "模板改动存进去了");

    // 前缀清空：保存键变灰并说明原因（点不下去），整条还是排得下
    await page.fill('[data-ex-in="prefix"] input', "");
    await t.until(async () => (await page.locator(".ex-gai .k-sbar-save").getAttribute("aria-disabled")) === "true", "前缀为空时保存键变灰");
    t.ok((await page.locator(".ex-gai .k-sbar-save").getAttribute("data-tip")).includes("不可为空"), "保存键的提示说原因");
    await auditOk(t, page, ".ex-gai", "前缀输错、保存键变灰以后排得下");
  },

  "AI 伙伴：两种手机上排得下（安装、设置、伙伴三段，总开关开着和关着都量）": async t => {
    for (const v of PHONES) {
      // 一、缺模组 → 装上 → 开总开关 → 设置段（加区域、加禁打生物、保存）→ 关总开关
      {
        const page = await openNarrow(t, instUrl(FORGE, "ext/companion"), { viewport: v, state: { stage4: { active: true }, ...CP_MISSING_STATE } });
        await page.waitForSelector('[data-act="cp-install"]');
        await check(t, page, "AI伙伴·安装缺模组");

        await page.tap('[data-act="cp-install"]');
        await t.until(async () => (await page.textContent(".ex-strip")).includes("所需模组均已安装"), "模组安装完成");
        await auditOk(t, page, ".ex-cpn", "装完模组以后排得下");

        await page.tap(".ex-cpn .ex-top .k-sw");
        await page.waitForSelector(".ex-cpn .ex-top .ex-pill");
        await segOpt(page, ".ex-cpn", "set");
        await page.waitForSelector('[data-act="zone-add"]');
        await check(t, page, "AI伙伴·设置开着");

        // 添加禁挖区域：弹窗里的两栏、三列坐标都量一量
        await page.tap('[data-act="zone-add"]');
        await page.waitForSelector("#dialogs .k-dlg");
        await settleDlg(page);
        await auditOk(t, page, "#dialogs .k-dlg", "添加禁挖区域弹窗排得下");
        await page.fill('#dialogs .k-dlg input[aria-label="区域名称"]', "base");
        await page.fill('#dialogs .k-dlg input[aria-label="角 1 x"]', "-10");
        await page.fill('#dialogs .k-dlg input[aria-label="角 1 y"]', "-64");
        await page.fill('#dialogs .k-dlg input[aria-label="角 1 z"]', "-10");
        await page.fill('#dialogs .k-dlg input[aria-label="角 2 x"]', "10");
        await page.fill('#dialogs .k-dlg input[aria-label="角 2 y"]', "320");
        await page.fill('#dialogs .k-dlg input[aria-label="角 2 z"]', "10");
        await page.tap('#dialogs .k-dlg .k-btn-pri:has-text("添加")');
        await page.waitForSelector('.ex-zr[data-zone="base"]');
        // 区域行里原来悬停才露出的删除键，窄屏里一直显示着，一并量进去了
        await auditOk(t, page, ".ex-cpn", "添加禁挖区域以后排得下");

        // 再加一个禁止攻击的生物：芯片里的叉按得到
        await page.fill('input[aria-label="添加禁止攻击的生物"]', "minecraft:creeper");
        await page.tap('button[aria-label="添加"]');
        await page.waitForSelector('.ex-chip[data-id="minecraft:creeper"]');
        await auditOk(t, page, ".ex-cpn", "添加禁打生物芯片以后排得下");

        await page.tap(".ex-cpn .k-sbar-save");
        await t.until(async () => !(await page.locator(".ex-cpn .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存 AI 伙伴设置成功");
        t.eq(t.mock.state.cp.insts[FORGE].settings.zones.length, 1, "禁挖区域存进去了");
        t.ok(t.mock.state.cp.insts[FORGE].settings.attackDeny.includes("minecraft:creeper"), "禁打生物存进去了");

        await page.tap(".ex-cpn .ex-top .k-sw");
        await t.until(async () => await page.locator(".ex-cpn .ex-pane").evaluate(el => el.classList.contains("is-off")), "关总开关后设置段蒙层");
        await check(t, page, "AI伙伴·设置关着");
      }

      // 二、摆成已装好、开着、运行中：伙伴段、设置段、安装段各量一遍
      {
        const page = await openNarrow(t, instUrl(FORGE, "ext/companion"), { viewport: v, state: { stage4: { active: true }, ...CP_LIVE_STATE } });
        await page.waitForSelector(".ex-cr");
        await check(t, page, "AI伙伴·伙伴连着");

        await segOpt(page, ".ex-cpn", "set");
        await page.waitForSelector('[data-act="zone-add"]');
        await check(t, page, "AI伙伴·设置连着");

        await segOpt(page, ".ex-cpn", "inst");
        await page.waitForSelector(".ex-mr");
        await check(t, page, "AI伙伴·安装已装");
      }
    }
  },

  "AI 伙伴：窄屏里刷出伙伴、停止任务、移除伙伴都走得通": async t => {
    const page = await openNarrow(t, instUrl(FORGE, "ext/companion"), { state: { stage4: { active: true }, ...CP_LIVE_STATE } });
    await page.waitForSelector(".ex-cr");

    // 刷出伙伴：弹窗里的 picks（在线玩家）排得下
    await page.tap('[data-act="spawn"]');
    await page.waitForSelector("#dialogs .k-dlg");
    await settleDlg(page);
    await auditOk(t, page, "#dialogs .k-dlg", "刷出伙伴弹窗排得下");
    await page.fill('#dialogs .k-dlg input[aria-label="名字"]', "小美");
    await page.tap('#dialogs .k-dlg .k-btn-pri:has-text("刷出")');
    await t.until(async () => (await page.locator(".ex-cr").count()) === 3, "刷出伙伴小美成功");
    await auditOk(t, page, ".ex-cpn", "刷出伙伴以后排得下");

    // 停止进行中的任务
    await page.tap('.ex-cr[data-id="1"] .k-btn:has-text("停止")');
    await t.until(() => !t.mock.state.cp.insts[FORGE].comps.find(c => c.id === 1).task, "小方的采集任务停下了");

    // 移除伙伴：确认框排得下
    await page.tap('button[aria-label="移除伙伴 小方"]');
    await page.waitForSelector("#dialogs .k-dlg");
    await settleDlg(page);
    await auditOk(t, page, "#dialogs .k-dlg", "移除伙伴确认框排得下");
    await page.tap('#dialogs .k-dlg .k-btn-dgr:has-text("移除伙伴")');
    await t.until(async () => (await page.locator(".ex-cr").count()) === 2, "移除伙伴成功");
  },

  "音乐共享：两种手机上排得下（停服缺桥接、局域网不能录、运行可广播、广播中）": async t => {
    for (const v of PHONES) {
      // 停服、没装桥接模组：开始广播的键按不住，原因行折行
      {
        const page = await openNarrow(t, instUrl(FORGE, "ext/music"), {
          viewport: v,
          state: { stage4: { active: true }, inst: { name: FORGE, status: "stopped" }, music: { reset: true, local: true } },
        });
        await page.waitForSelector(".ex-mus .ex-src");
        await check(t, page, "音乐·停服缺桥接");
      }
      // 局域网打开：音频采集只支持本机，音源列表是空的
      {
        const page = await openNarrow(t, instUrl(FORGE, "ext/music"), {
          viewport: v,
          state: { stage4: { active: true }, inst: { name: FORGE, status: "stopped" }, music: { reset: true, local: false } },
        });
        await page.waitForSelector(".ex-mus .ex-scroll-box.is-none");
        await check(t, page, "音乐·局域网不能录");
      }
      // 运行中、桥接已装：开始广播 → 广播中（听众分组、停止键）→ 停止
      {
        const page = await openNarrow(t, instUrl(FORGE, "ext/music"), { viewport: v, state: { stage4: { active: true }, ...musicReady() } });
        await page.waitForSelector(".ex-mus .ex-src");
        await check(t, page, "音乐·运行可广播");
        await page.tap('[data-act="start-cast"]');
        await page.waitForSelector(".ex-live");
        await check(t, page, "音乐·广播中");
        await page.tap('[data-act="stop-cast"]');
        await page.waitForSelector(".ex-mus .ex-src");
      }
    }
  },

  "音乐共享：窄屏里整机录音确认、voice_host 浮层、排除名保存都走得通": async t => {
    const page = await openNarrow(t, instUrl(FORGE, "ext/music"), { state: { stage4: { active: true }, ...musicReady() } });
    await page.waitForSelector(".ex-mus .ex-src");

    // 整机录音：警告与设备选择排得下；首次开始要确认，确认框排得下；广播中带警告行
    await page.tap('.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="system"]');
    await page.waitForSelector(".ex-sys");
    await auditOk(t, page, ".ex-mus", "整机录音的样子排得下");
    await page.tap('[data-act="start-cast"]');
    await page.waitForSelector("#dialogs .k-dlg");
    await settleDlg(page);
    await auditOk(t, page, "#dialogs .k-dlg", "整机录音确认框排得下");
    await page.tap('#dialogs .k-dlg .k-btn-dgr:has-text("继续广播")');
    await page.waitForSelector(".ex-live");
    await auditOk(t, page, ".ex-mus", "整机录音广播中排得下");
    await page.tap('[data-act="stop-cast"]');
    // 停掉以后采集方式还停在「整机录音」，中间是设备选择而不是音源列表
    await page.waitForSelector('.ex-mus [data-act="start-cast"]');

    // 手动填写 voice_host：浮层别比屏幕宽；输错标红，存得进
    await page.tap('[data-act="vh-menu"]');
    await page.tap('#menus .k-menu-it:has-text("手动填写 voice_host")');
    await page.waitForSelector("#menus .ex-pop input");
    await auditOk(t, page, "#menus .ex-pop", "voice_host 浮层排得下");
    await page.fill("#menus .ex-pop input", "bad host!");
    await page.tap("#menus .ex-pop .k-btn-ico");
    await page.waitForSelector("#menus .ex-pop .ex-in.is-bad");
    await auditOk(t, page, "#menus .ex-pop", "voice_host 输错标红以后排得下");
    await page.fill("#menus .ex-pop input", "frp.example.com:24454");
    await page.tap("#menus .ex-pop .k-btn-ico");
    await t.until(async () => (await page.textContent('.ex-ck2[data-ck="remote"] .ex-ckv')).includes("frp.example.com:24454"), "voice_host 存进检查清单");

    // 排除玩家名：输错标红；存进以后听众分组多出「不再发给」
    await page.fill('input[aria-label="我在游戏里的名字"]', "a=b");
    await page.tap('[data-act="save-exclude"]');
    await page.waitForSelector(".ex-lis .ex-in.is-bad");
    await auditOk(t, page, ".ex-lis", "排除名输错标红以后排得下");
    await page.fill('input[aria-label="我在游戏里的名字"]', "Steve");
    await page.tap('[data-act="save-exclude"]');
    await t.until(async () => (await page.textContent(".ex-lis")).includes("不再发给"), "保存排除名后出现不再发给分组");
    await auditOk(t, page, ".ex-lis", "排除名存进以后排得下");
  },

  "三页空的、不支持的样子也排得下": async t => {
    // 游戏内 AI：问答记录空着（机械动力整合包没有记录）
    {
      const page = await openNarrow(t, instUrl(FORGE, "ext/gameai"), { state: { stage4: { active: true } } });
      await page.waitForSelector(".ex-gai .ex-pane");
      await segOpt(page, ".ex-gai", "log");
      await page.waitForSelector(".ex-gai .ex-scroll-box.is-none");
      await auditOk(t, page, ".ex-gai", "问答记录空着排得下");
    }
    // 老版本 Forge 1.16.5：音乐共享与 AI 伙伴都显示「暂不支持」
    {
      const state = {
        stage4: { active: true },
        instances: [
          { name: "老版本工业服", core: "forge", kind: "game", mc: "1.16.5", status: "stopped", port: 25570, xmxMb: 4096, javaMajor: 8, dir: "D:\\MineDeck\\servers\\old-forge" },
        ],
      };
      const p1 = await openNarrow(t, instUrl("老版本工业服", "ext/music"), { state });
      await p1.waitForSelector(".ex-state .k-state-t1");
      await auditOk(t, p1, ".in-cp", "音乐共享不支持排得下");
      const p2 = await openNarrow(t, instUrl("老版本工业服", "ext/companion"), { state });
      await p2.waitForSelector(".ex-state .k-state-t1");
      await auditOk(t, p2, ".in-cp", "AI 伙伴不支持排得下");
    }
  },
};
