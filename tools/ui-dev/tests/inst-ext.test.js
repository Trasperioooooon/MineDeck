// 服务器详情页 · 扩展标签三子页测试（阶段 4 第 11 步，B4-23）。
// 覆盖：游戏内 AI（总开关暗色蒙层 inert、草稿保存与拦截、未保存草稿识别测试、问答记录）、
// AI 伙伴（安装模组、设置草稿保存、运行态刷出与移除伙伴）、
// 音乐共享（安装桥接模组、单程序与整机录音广播、排除玩家名与手动 voice_host）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;

module.exports = {
  "游戏内 AI：关态蒙层 inert、草稿编辑与未保存拦截、未保存草稿识别测试、问答记录": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("生存服 · 朋友", "ext/gameai"));
    await page.waitForSelector(".ex-gai .ex-pane");

    // 1) 默认总开关关闭 -> 设置区蒙暗色并 inert
    t.ok(await page.locator(".ex-gai .ex-pane").evaluate(el => el.classList.contains("is-off")), "总开关关闭时设置面板呈暗色蒙层");
    t.ok(await page.locator('[data-ex-in="prefix"] input').evaluate(el => el.inert), "总开关关闭时内部输入为 inert");

    // 2) 开启总开关（即时生效，不进草稿）
    await page.locator(".ex-gai .ex-top .k-sw").click();
    await t.until(async () => !(await page.locator(".ex-gai .ex-pane").evaluate(el => el.classList.contains("is-off"))), "开启总开关解除蒙层");
    t.ok(!(await page.locator(".ex-gai .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "切换总开关不进草稿保存条");

    // 3) 修改前缀、授权 Steve、启用 gamemode 模板 -> 草稿计数 3
    await page.locator('[data-ex-in="prefix"] input').fill("@小矿");
    await page.locator('.ex-pr[data-name="Steve"] .k-sw').click();
    await page.locator('.ex-tr[data-tpl="gamemode"] .k-sw').click();
    await t.until(async () => (await page.locator(".ex-gai .k-sbar-count").textContent()).includes("3 项修改未保存"), "保存条显示 3 项未保存");

    // 4) 切到「识别测试」：使用未保存草稿前缀 @小矿 与放宽名字规则测试 Mr-X（B4-23）
    await page.locator('.ex-gai .ex-top .k-seg-opt[data-value="test"]').click();
    await page.waitForSelector('[data-ex-in="line"] input');
    await page.locator('.ex-advrow [data-dk="looseNames"] .k-sw').click();
    await page.locator('[data-ex-in="line"] input').fill("[20:15:31] [Server thread/INFO]: <Mr-X> @小矿 你好");
    await page.locator('[data-act="run-test"]').click();
    await t.until(async () => (await page.locator(".ex-verdict").textContent()).includes("Mr-X 提问"), "识别测试命中未保存草稿前缀与放宽名字规则");

    // 5) 离开前未保存拦截 -> 取消 -> 点击保存持久化
    await page.locator('.in-tab[data-tab="players"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.locator('#dialogs .k-dlg .k-btn:has-text("取消")').click();
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消离开关闭确认框");

    await page.locator(".ex-gai .k-sbar-save").click();
    await t.until(async () => !(await page.locator(".ex-gai .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存成功恢复干净");

    // 6) 问答记录渲染且不含子集外符号 ✓ / ✗
    await page.locator('.ex-gai .ex-top .k-seg-opt[data-value="log"]').click();
    await page.waitForSelector(".ex-rec");
    const logText = await page.locator(".ex-gai .ex-pane").textContent();
    t.ok(!/[✓✗]/.test(logText), "问答记录不使用 ✓/✗ 字符");
  },

  "AI 伙伴：缺模组默认落安装、一键安装、设置草稿保存、运行态刷出与移除伙伴": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("机械动力整合包", "ext/companion"));
    await page.waitForSelector(".ex-cpn .ex-pane");

    // 1) 缺模组时默认在「安装」分段，点击安装
    t.ok((await page.locator('[data-act="cp-install"]').count()) === 1, "缺模组时默认打开安装分段");
    await page.locator('[data-act="cp-install"]').click();
    await t.until(async () => (await page.locator(".ex-strip").textContent()).includes("所需模组均已安装"), "模组安装完成");

    // 2) 开启总开关并切到「设置」：改伙伴上限 + 添加禁挖区域 -> 草稿保存
    await page.locator(".ex-cpn .ex-top .k-sw").click();
    await page.locator('.ex-cpn .ex-top .k-seg-opt[data-value="set"]').click();
    await page.waitForSelector('[data-act="zone-add"]');
    await page.locator('.ex-lim[data-dk="max"] .k-step .k-btn-ico').last().click();
    await page.locator('[data-act="zone-add"]').click();
    await page.waitForSelector("#dialogs .k-dlg");
    await page.locator('#dialogs .k-dlg input[aria-label="区域名称"]').fill("base");
    await page.locator('#dialogs .k-dlg input[aria-label="角 1 x"]').fill("-10");
    await page.locator('#dialogs .k-dlg input[aria-label="角 1 y"]').fill("-64");
    await page.locator('#dialogs .k-dlg input[aria-label="角 1 z"]').fill("-10");
    await page.locator('#dialogs .k-dlg input[aria-label="角 2 x"]').fill("10");
    await page.locator('#dialogs .k-dlg input[aria-label="角 2 y"]').fill("320");
    await page.locator('#dialogs .k-dlg input[aria-label="角 2 z"]').fill("10");
    await page.locator('#dialogs .k-dlg .k-btn-pri:has-text("添加")').click();
    await t.until(async () => (await page.locator('.ex-zr[data-zone="base"]').count()) === 1, "草稿列表新增禁挖区域 base");

    await page.locator(".ex-cpn .k-sbar-save").click();
    await t.until(async () => !(await page.locator(".ex-cpn .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "保存 AI 伙伴设置成功");

    // 3) 服务器切为 running 重新打开 -> 刷出伙伴并移除
    await t.state({ inst: { name: "机械动力整合包", status: "running" } });
    const page2 = await t.open(instUrl("机械动力整合包", "ext/companion"));
    await page2.waitForSelector('[data-act="spawn"]');
    await t.until(async () => (await page2.locator(".ex-cpn .ex-top .ex-pill").textContent()).includes("已连接"), "运行态已连接伙伴模组");

    await page2.locator('[data-act="spawn"]').click();
    await page2.waitForSelector("#dialogs .k-dlg");
    await page2.locator('#dialogs .k-dlg input[aria-label="名字"]').fill("小方");
    await page2.locator('#dialogs .k-dlg .k-btn-pri:has-text("刷出")').click();
    await t.until(async () => (await page2.locator(".ex-cr").count()) === 1, "刷出伙伴小方成功");

    await page2.locator('.ex-cr button[aria-label="移除伙伴 小方"]').click();
    await page2.waitForSelector("#dialogs .k-dlg");
    await page2.locator('#dialogs .k-dlg .k-btn-dgr:has-text("移除伙伴")').click();
    await t.until(async () => (await page2.locator(".ex-cr").count()) === 0, "移除伙伴成功");
  },

  "音乐共享：安装桥接模组、单程序与整机录音广播、排除玩家名与手动 voice_host": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("机械动力整合包", "ext/music"));
    await page.waitForSelector(".ex-mus");

    // 1) 停服时安装桥接模组
    await page.locator('[data-act="install-bridge"]').click();
    await t.until(async () => (await page.locator('.ex-ck2[data-ck="bridge"] .ex-ckv').textContent()).includes("0.2.0"), "桥接模组安装成功");

    // 2) 切为运行中，单程序采集开始并停止广播
    await t.state({ inst: { name: "机械动力整合包", status: "running" } });
    const page2 = await t.open(instUrl("机械动力整合包", "ext/music"));
    await page2.waitForSelector(".ex-mus .ex-src");
    await page2.locator('[data-act="start-cast"]').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 1, "单程序采集开始广播");
    await page2.locator('[data-act="stop-cast"]').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 0, "停止广播恢复音源列表");

    // 3) 整机录音首次触发确认弹窗 -> 确认后开始广播再停止
    await page2.locator('.ex-mus .k-seg[aria-label="采集方式"] .k-seg-opt[data-value="system"]').click();
    await page2.locator('[data-act="start-cast"]').click();
    await page2.waitForSelector("#dialogs .k-dlg");
    await page2.locator('#dialogs .k-dlg .k-btn-dgr:has-text("继续广播")').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 1, "确认整机录音后开始广播");
    await page2.locator('[data-act="stop-cast"]').click();
    await t.until(async () => (await page2.locator(".ex-live").count()) === 0, "停止整机录音广播");

    // 4) 保存排除玩家名与手动 voice_host
    await page2.locator('input[aria-label="我在游戏里的名字"]').fill("Steve");
    await page2.locator('[data-act="save-exclude"]').click();
    await t.until(async () => (await page2.locator(".ex-lis").textContent()).includes("不再发给"), "保存排除玩家名后听众列表出现不再发给");

    await page2.locator('[data-act="vh-menu"]').click();
    await page2.locator('#menus .k-menu-it:has-text("手动填写 voice_host")').click();
    await page2.waitForSelector("#menus .ex-pop input");
    await page2.locator("#menus .ex-pop input").fill("frp.example.com:24454");
    await page2.locator("#menus .ex-pop .k-btn-ico").click();
    await t.until(async () => (await page2.locator('.ex-ck2[data-ck="remote"] .ex-ckv').textContent()).includes("frp.example.com:24454"), "手动保存 voice_host 显示在检查清单");
  },

  "老版本 1.16.5 Forge 打开音乐共享与 AI 伙伴显示不支持标题和说明（二.9）": async t => {
    await t.state({
      stage4: { active: true },
      instances: [
        {
          name: "老版本工业服",
          core: "forge",
          kind: "game",
          mc: "1.16.5",
          status: "stopped",
          port: 25570,
          xmxMb: 4096,
          javaMajor: 8,
          dir: "D:\\MineDeck\\servers\\old-forge",
        },
      ],
    });

    const p1 = await t.open(instUrl("老版本工业服", "ext/music"));
    await p1.waitForSelector(".ex-state .k-state-t1");
    t.ok((await p1.textContent(".ex-state .k-state-t1")).includes("暂不支持"), "音乐共享老版本显示标题（二.9）");
    t.eq((await p1.textContent(".ex-state .k-state-t2")).trim(), "桥接模组要 Forge 1.20.1 或更新（这台是 1.16.5）：更早的 Forge 没有它用的加载方式", "音乐共享老版本显示说明文字（二.9）");

    const p2 = await t.open(instUrl("老版本工业服", "ext/companion"));
    await p2.waitForSelector(".ex-state .k-state-t1");
    t.ok((await p2.textContent(".ex-state .k-state-t1")).includes("暂不支持"), "AI 伙伴老版本显示标题（二.9）");
    t.ok((await p2.textContent(".ex-state .k-state-t2")).includes("1.16.5"), "AI 伙伴老版本显示说明文字（二.9）");
  },

  "音乐共享的核心与版本门槛同真后端一致（supportOf）：状态给 supported 和原因，开始广播与装桥接回 400 带同一句，/voice 的 music 和 bridge 跟着门槛；装 SVC 只看核心": async t => {
    await t.startMock();
    const call = async (p, method = "GET", body) => {
      const r = await fetch(t.url(p), { method, headers: { "X-Token": "mock" }, body: body === undefined ? undefined : JSON.stringify(body) });
      return { status: r.status, body: await r.json() };
    };
    // 原因的文字逐字照 internal/musicshare/checks.go 的 supportOf
    const FORGE_1165 = "桥接模组要 Forge 1.20.1 或更新（这台是 1.16.5）：更早的 Forge 没有它用的加载方式";
    const FORGE_1192 = "桥接模组要 Forge 1.20.1 或更新（这台是 1.19.2）：更早的 Forge 没有它用的加载方式";
    const NEO_1204 = "桥接模组要 NeoForge 1.20.5 或更新（这台是 1.20.4）：更早的 NeoForge 读的是旧的 mods.toml，模组会加载失败";
    const FABRIC = "Fabric 版的桥接模组还没做，现在只支持 NeoForge 和 Forge 服";
    const OTHER = "音乐共享要用 Simple Voice Chat 和桥接模组，只支持 NeoForge、Forge 服";
    const mk = (name, core, mc, port) => ({ name, core, kind: "game", mc, status: "stopped", port, xmxMb: 4096, javaMajor: 17, dir: `D:\\MineDeck\\servers\\gate-${port}` });
    await t.state({ instances: [
      mk("门槛-旧Forge", "forge", "1.16.5", 25601),
      mk("门槛-新Forge", "forge", "1.20.1", 25602),
      mk("门槛-旧Mohist", "mohist", "1.19.2", 25603),
      mk("门槛-新Mohist", "mohist", "1.20.1", 25604),
      mk("门槛-旧NeoForge", "neoforge", "1.20.4", 25605),
      mk("门槛-临界NeoForge", "neoforge", "1.20.5", 25606),
      mk("门槛-新NeoForge", "neoforge", "1.21.1", 25607),
      mk("门槛-新版本Forge", "forge", "26.1", 25608),
      mk("门槛-Fabric", "fabric", "1.21.1", 25609),
      mk("门槛-Paper", "paper", "1.21.4", 25610),
      mk("门槛-Banner", "banner", "1.20.1", 25611),
      { ...mk("门槛-代理端", "velocity", "3.4.0", 25612), kind: "proxy" },
    ], music: { inst: { "门槛-旧Forge": { bridge: "main" }, "门槛-新Forge": { bridge: "main" } } } }); // 两台都装着桥接模组，才看得出 bridge 跟不跟门槛
    // 状态接口：supported 和 reason 逐台核对（支持的不带 reason）
    const expect = [
      ["门槛-旧Forge", false, FORGE_1165],
      ["门槛-新Forge", true, ""],
      ["门槛-旧Mohist", false, FORGE_1192],
      ["门槛-新Mohist", true, ""],
      ["门槛-旧NeoForge", false, NEO_1204],
      ["门槛-临界NeoForge", true, ""],
      ["门槛-新NeoForge", true, ""],
      ["门槛-新版本Forge", true, ""],
      ["门槛-Fabric", false, FABRIC],
      ["门槛-Paper", false, OTHER],
    ];
    for (const [name, supported, reason] of expect) {
      const r = await call(`/api/instances/${encodeURIComponent(name)}/music`);
      t.eq(r.status, 200, `${name} 的状态接口应 200`);
      t.eq(r.body.data.supported, supported, `${name} 的 supported`);
      t.eq(r.body.data.reason || "", reason, `${name} 的原因`);
    }
    // 不支持的台：开始广播和装桥接模组都回 400，报错是状态里同一句原因（版本门槛和核心门槛各取一台）
    for (const [name, reason] of [["门槛-旧Forge", FORGE_1165], ["门槛-Fabric", FABRIC]]) {
      const st = await call(`/api/instances/${encodeURIComponent(name)}/music/start`, "POST", { mode: "process", pid: 1 });
      t.eq(st.status, 400, `${name} 开始广播应 400`);
      t.eq(st.body.error, reason, `${name} 开始广播的报错带同一句原因`);
      const inst = await call(`/api/instances/${encodeURIComponent(name)}/music/install`, "POST", {});
      t.eq(inst.status, 400, `${name} 装桥接模组应 400`);
      t.eq(inst.body.error, reason, `${name} 装桥接模组的报错带同一句原因`);
    }
    // /voice：老版本 Forge 照样一键装得了 SVC（capable），音乐共享和桥接按门槛都是 false，哪怕桥接模组装着；版本够的那台都是 true
    for (const [name, okd] of [["门槛-旧Forge", false], ["门槛-新Forge", true]]) {
      const v = await call(`/api/instances/${encodeURIComponent(name)}/voice`);
      t.eq([v.status, v.body.data.capable, v.body.data.music, v.body.data.bridge], [200, true, okd, okd], `${name} 的 /voice`);
    }
    // 装 SVC 只看核心，不看音乐共享的门槛：装在哪一层、文件名跟着核心走，再装一次说已经有了；代理端和 Banner 装不了
    const svc = name => call(`/api/instances/${encodeURIComponent(name)}/music/svc`, "POST", {});
    for (const [name, place, file, version] of [
      ["门槛-旧Forge", "mods", "voicechat-forge-1.16.5-2.6.27.jar", "1.16.5-2.6.27"],
      ["门槛-新NeoForge", "mods", "voicechat-neoforge-1.21.1-2.6.27.jar", "1.21.1-2.6.27"],
      ["门槛-Fabric", "mods", "voicechat-fabric-1.21.1-2.6.27.jar", "1.21.1-2.6.27"],
      ["门槛-Paper", "plugins", "voicechat-bukkit-2.6.27.jar", "2.6.27"],
    ]) {
      const r = await svc(name);
      t.eq([r.status, r.body.data.place, r.body.data.file, r.body.data.version], [200, place, file, version], `${name} 装 SVC`);
      const again = await svc(name);
      t.eq([again.status, again.body.error], [400, `${place} 里已经有 Simple Voice Chat ${version}（${file}），不用再装`], `${name} 再装一次`);
    }
    for (const [name, why] of [["门槛-代理端", "代理端暂不支持一键开启远程语音，请在后端服务器上开启"], ["门槛-Banner", "这种核心暂不支持一键安装 Simple Voice Chat"]]) {
      const r = await svc(name);
      t.eq([r.status, r.body.error], [400, why], `${name} 装不了 SVC`);
    }
  },

  "音乐共享：connecting 不出现 -1 并轮询转 live、外部停播回音源页与上次广播于、-1 端口显示与游戏同端口（二.7/三.7/三.12）": async t => {
    await t.state({
      stage4: { active: true, musicConnectingPolls: 1, musicVoicePort: { "机械动力整合包": -1 } },
      music: { inst: { "机械动力整合包": { bridge: "main" } } },
      inst: { name: "机械动力整合包", status: "running" },
    });

    const page = await t.open(instUrl("机械动力整合包", "ext/music"));
    await page.waitForSelector(".ex-mus .ex-src");

    // 三.7：voice.port === -1 显示「与游戏同端口」，不出现 UDP -1
    const portTxt = (await page.textContent('.ex-ck2[data-ck="port"] .ex-ckv')).trim();
    t.eq(portTxt, "与游戏同端口", "voice.port 为 -1 时显示与游戏同端口（三.7）");
    t.ok(!portTxt.includes("-1"), "不应显示 UDP -1");

    // 二.7：开始广播先进入 connecting，显示「连接中…」且不出现 -1
    await page.click('[data-act="start-cast"]');
    await page.waitForSelector(".ex-live");
    await page.evaluate(() => { const sl = document.querySelector(".ex-sl"); if (sl) sl.__keepSlider = 1; });
    const connText = await page.textContent(".ex-mus");
    t.ok(connText.includes("连接中…"), "连接中阶段显示「连接中…」（二.7）");
    t.ok(connText.includes("连接桥接模组后显示听众数"), "连接中不写人数而是提示连接后显示");
    t.ok(!connText.includes("-1"), "连接中绝不出现 -1（二.7）");

    // 2 秒轮询自动切为 live 并显示听众数，不重建音量条
    await t.until(async () => {
      const txt = await page.textContent(".ex-mus");
      return txt.includes("广播中") && txt.includes("2 人在听");
    }, "轮询转为 live 并显示听众数（二.7）", 5000);
    t.ok(await page.evaluate(() => document.querySelector(".ex-sl")?.__keepSlider === 1), "轮询原地更新不重建音量滑杆");

    // 模拟音乐软件退出导致外部停播，轮询回到音源页并显示草图「上次广播于」
    await t.state({ stage4: { musicForceStop: { inst: "机械动力整合包", reason: "音源程序已退出" } } });
    await t.until(async () => (await page.locator(".ex-mus .ex-src").count()) > 0, "外部停播后轮询回到音源列表（二.7）", 5000);
    const lastTxt = await page.textContent(".ex-last");
    t.ok(lastTxt.includes("上次广播于") && lastTxt.includes("音源程序已退出"), "停播文案对齐草图「上次广播于」（三.12）");
  },

  "AI 伙伴：六种连接态、3 秒轮询从等待变已连接使刷出可点、opendir 传 sub=mods 且局域网置灰（二.8/二.12）": async t => {
    await t.state({
      stage4: { active: true, companionLink: { "机械动力整合包": { state: "waiting" } } },
      inst: { name: "机械动力整合包", status: "running" },
    });
    // 先安装并开启 AI 伙伴
    const pInit = await t.open(instUrl("机械动力整合包", "ext/companion"));
    await pInit.waitForSelector('[data-act="cp-install"]');
    await pInit.click('[data-act="cp-install"]');
    await t.until(async () => (await pInit.locator(".ex-strip").textContent()).includes("安装完成"), "安装完成");
    await pInit.click(".ex-cpn .ex-top .k-sw");

    // 切到伙伴分段：此时 state=waiting，刷出键置灰
    await pInit.click('.ex-cpn .ex-top .k-seg-opt[data-value="comp"]');
    await pInit.waitForSelector('[data-act="spawn"]');
    t.ok((await pInit.textContent(".ex-cpn .ex-top .ex-pill")).includes("等待启动"), "waiting 显示等待启动");
    t.eq(await pInit.locator('[data-act="spawn"]').getAttribute("aria-disabled"), "true", "未连接时刷出伙伴置灰");

    // 验证 retrying / failed 两种状态也能正确显示
    await t.state({ stage4: { companionLink: { "机械动力整合包": { state: "retrying", error: "连接断开" } } } });
    await t.until(async () => (await pInit.textContent(".ex-cpn .ex-top .ex-pill")).includes("重连中"), "retrying 显示重连中（二.8）", 5000);
    await t.state({ stage4: { companionLink: { "机械动力整合包": { state: "failed", error: "端口未开放" } } } });
    await t.until(async () => (await pInit.textContent(".ex-cpn .ex-top .ex-pill")).includes("连接失败"), "failed 显示连接失败（二.8）", 5000);

    // 切到 live：3 秒轮询后状态变「已连接」且「刷出伙伴」解除置灰变可点
    await t.state({ stage4: { companionLink: { "机械动力整合包": { state: "live", mod: "0.2.0", rttMs: 2 } } } });
    await t.until(async () => (await pInit.textContent(".ex-cpn .ex-top .ex-pill")).includes("已连接"), "轮询后状态变为已连接（二.8）", 5000);
    t.eq(await pInit.locator('[data-act="spawn"]').getAttribute("aria-disabled"), null, "连上后刷出伙伴变为可点（二.8）");

    // 二.12：打开 mods 文件夹传查询串 sub=mods
    await pInit.click('.ex-cpn .ex-top .k-seg-opt[data-value="inst"]');
    await pInit.waitForSelector('[data-act="cp-opendir"]');
    await pInit.click('[data-act="cp-opendir"]');
    await t.until(() => t.mock.state.lastOpenDir && t.mock.state.lastOpenDir.sub === "mods", "打开 mods 文件夹应传查询串 sub=mods（二.12）");

    // 二.12：局域网打开时该按钮置灰
    await t.state({ local: false, ai: { local: false } });
    const pLan = await t.open(instUrl("机械动力整合包", "ext/companion"));
    await pLan.waitForSelector('.ex-cpn .ex-top .k-seg-opt[data-value="inst"]');
    await pLan.click('.ex-cpn .ex-top .k-seg-opt[data-value="inst"]');
    await pLan.waitForSelector('[data-act="cp-opendir"]');
    t.eq(await pLan.locator('[data-act="cp-opendir"]').getAttribute("aria-disabled"), "true", "局域网下打开 mods 文件夹按钮置灰（二.12）");
  },

  "游戏内 AI：局域网访问显示只读提示、禁用编辑并隐藏保存条，识别测试仍可用（三.8）": async t => {
    await t.state({
      gc: { inst: { "生存服 · 朋友": { settings: { enabled: true } } } },
      stage4: { active: true, gameaiLocal: false },
    });
    const page = await t.open(instUrl("生存服 · 朋友", "ext/gameai"));
    await page.waitForSelector(".ex-gai .ex-pane");

    t.eq(await page.locator('[data-ro="lan"]').count(), 1, "局域网显示只读提示胶囊（三.8）");
    t.eq(await page.locator(".ex-gai .k-sbar").isHidden(), true, "局域网隐藏保存条（三.8）");
    t.eq(await page.locator(".ex-gai .ex-top .k-sw").getAttribute("aria-disabled"), "true", "局域网总开关不可修改");
    t.eq(await page.locator('[data-ex-in="prefix"] input').isDisabled(), true, "局域网前缀输入禁用");

    // 建议-13：局域网访问时步进器与中右栏开关均显式置灰，点击 .k-step-val 不弹出输入框
    t.ok(await page.locator('.ex-lim[data-dk="cooldown"] .k-step').evaluate(el => el.classList.contains("is-disabled")), "局域网步进器具备 is-disabled 置灰态");
    await page.click('.ex-lim[data-dk="cooldown"] .k-step-val');
    t.eq(await page.locator('.ex-lim[data-dk="cooldown"] .k-step-in').count(), 0, "局域网点击步进器中间数字不应弹出输入框（建议-13）");
    t.ok(await page.locator(".ex-pr .k-sw-row").first().evaluate(el => el.classList.contains("is-disabled")), "局域网中栏授权开关具备 is-disabled 置灰态");
    t.ok(await page.locator(".ex-tr .k-sw-row").first().evaluate(el => el.classList.contains("is-disabled")), "局域网右栏模板开关具备 is-disabled 置灰态");

    // 切到识别测试：上方识别测试可用，下方高级识别编辑禁用
    await page.click('.ex-gai .ex-top .k-seg-opt[data-value="test"]');
    await page.waitForSelector('[data-act="run-test"]');
    t.eq(await page.locator('[data-ex-in="pattern"] input').isDisabled(), true, "局域网高级正则输入禁用");
    await page.click('button:has-text("填入示例")');
    await page.click('[data-act="run-test"]');
    await page.waitForSelector(".ex-verdict");
  },
};
