// 服务器详情页壳层、共用弹窗与控制台页测试（阶段 4 第 6 步，B4-04）。
"use strict";

const instUrl = (name, tail = "") => `#/inst/${encodeURIComponent(name)}${tail ? "/" + tail : ""}`;
const { openNarrow } = require("./narrow");

async function checkConsoleReplay(t, mode) {
  const name = "生存服 · 朋友", url = instUrl(name, "console");
  const first = ["旧记录", "同一行", "同一行"];
  await t.state({ stage4: { active: true, consoleLines: { [name]: first } } });
  const page = mode === "窄屏" ? await openNarrow(t, url)
    : await t.open(url, { host: mode === "窗口", theme: mode === "窗口" ? "light" : "dark" });
  const rows = page.locator(".in-out .in-ln");
  await t.until(async () => await rows.count() === first.length, "收到第一份历史");
  await page.fill(".in-cs input", "旧记录");
  await page.fill(".in-cin input", "say 草稿");
  const replay = ["同一行", "同一行", "断线期间新增"];
  await t.state({
    holdReq: { method: "GET", path: `/api/instances/${name}/console` },
    stage4: { consoleDisconnect: name, consoleLines: { [name]: replay } },
  });
  await t.until(() => t.mock.state.heldReqs?.length === 1, "浏览器已发起重连");
  t.eq(await rows.allTextContents(), first, "断开期间仍可查看已有日志");
  await t.state({ releaseHold: true });
  await t.until(async () => (await rows.allTextContents()).includes("断线期间新增"), "收到重连后的历史");
  t.eq(await rows.allTextContents(), replay, "整份历史只有一份，原本相同的两行都要保留");
  t.eq(await page.inputValue(".in-cin input"), "say 草稿", "未发送的命令保留");
  t.eq(await page.inputValue(".in-cs input"), "旧记录", "过滤条件保留");
  t.ok(await page.isVisible(".in-nomatch"), "已移出历史的匹配行不再计数");
  await t.state({ stage4: { consolePush: { [name]: "旧记录再次出现" } } });
  await page.waitForSelector(".in-out .in-ln:not([hidden])");
  t.eq(await rows.allTextContents(), [...replay, "旧记录再次出现"], "重连后继续接收新行");
  await t.state({ stage4: { consoleDisconnect: name, consoleLines: { [name]: [] } } });
  await t.until(async () => await rows.count() === 0, "再次重连，空历史清除全部旧行");
  t.ok(await page.isVisible(".in-nomatch"), "空历史仍按当前条件显示无匹配");
  t.eq(await page.locator(".in-out .in-ofill").count(), 1, "终端占位仍在");
}

module.exports = {
  "改端口后启动失败仍说明写入结果，写入失败不启动": async t => {
    const name = "机械动力整合包";
    for (const failWrite of [true, false]) {
      await t.state({ inst: { name, status: "stopped", lastStartError: "端口被占用", startPortBusy: { port: 25566, suggest: 25568 } } });
      const page = await t.open(instUrl(name, "console"), { reducedMotion: "reduce" });
      t.allowStatus(409);
      let started = false;
      const fail = route => route.fulfill({ status: 409, json: { ok: false, error: "请求失败" } });
      if (failWrite) await page.route("**/properties", fail);
      await page.route("**/start", route => { started = true; return fail(route); });
      await page.click(".in-ntc .k-btn");
      const text = await page.textContent(".k-toast.is-err .k-toast-msg");
      t.eq(started, !failWrite, "只在写入成功后请求启动");
      t.eq(text.includes("25568"), !failWrite, "仅启动失败时说明已写入的端口");
    }
    await t.state({ inst: { name: "群组代理", status: "stopped", connectPort: 0 }, tunnels: [] });
    const proxy = await t.open(instUrl("群组代理", "console"));
    await proxy.waitForSelector(".in-addr-go");
    t.eq(await proxy.locator(".in-addr button").count(), 1, "没有可复制的地址");
    t.eq(await proxy.getAttribute(".in-addr-go", "data-tip"), "前往「联机」查看全部地址", "无地址时只说明跳转目标");
  },

  "控制台重连只保留一份历史（窗口）": t => checkConsoleReplay(t, "窗口"),
  "控制台重连只保留一份历史（浏览器）": t => checkConsoleReplay(t, "浏览器"),
  "控制台重连只保留一份历史（窄屏）": t => checkConsoleReplay(t, "窄屏"),

  "控制台重连：暂停自动滚动时保留阅读位置，仍能手动滚回底部": async t => {
    const name = "生存服 · 朋友";
    await t.state({ stage4: { active: true, consoleFill: { [name]: 100 } } });
    const page = await t.open(instUrl(name, "console"));
    const log = page.locator(".in-out");
    const auto = () => page.getAttribute(".in-ctb .k-sw", "aria-checked");
    await t.until(async () => await log.locator(".in-ln").count() === 100, "初始回放完成");
    await log.evaluate(el => { el.scrollTop = 120; });
    await t.until(async () => await auto() === "false", "上翻后暂停");
    await t.state({ stage4: { consoleFill: { [name]: 104 }, consoleDisconnect: name } });
    await t.until(async () => (await log.textContent()).includes("line-104"), "收到新一轮历史");
    await log.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
    t.eq([await auto(), await log.evaluate(el => el.scrollTop)], ["false", 120], "重连没有跳回底部");
    await log.evaluate(el => { el.scrollTop = el.scrollHeight; });
    await t.until(async () => await auto() === "true", "滚到底部恢复自动滚动");
  },

  "控制台重连：历史分批慢慢到达时，仍保留阅读位置": async t => {
    const name = "生存服 · 朋友";
    await t.state({ stage4: { active: true, consoleFill: { [name]: 300 } } });
    const page = await t.open(instUrl(name, "console"));
    const log = page.locator(".in-out");
    await t.until(async () => await log.locator(".in-ln").count() === 300, "初始回放完成");
    await log.evaluate(el => { el.scrollTop = el.scrollHeight / 2; });
    await t.until(async () => await page.getAttribute(".in-ctb .k-sw", "aria-checked") === "false", "上翻后暂停");
    const top = await log.evaluate(el => el.scrollTop);
    // 相邻两批的间隔比「没有新行就当作回放结束」的等待更长
    await t.state({ stage4: { consoleBatch: { size: 100, gap: 220 }, consoleDisconnect: name } });
    await t.until(async () => await log.locator(".in-ln").count() < 300, "收到新一轮历史的第一批");
    await t.until(async () => await log.locator(".in-ln").count() === 300, "历史收齐");
    await log.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
    t.eq(await log.evaluate(el => el.scrollTop), top, "阅读位置不变");
  },

  "控制台重连：同步断线期间进退服的玩家，不把历史当作在线名单": async t => {
    const name = "生存服 · 朋友";
    const players = online => ({ [name]: { online, whitelist: [], ops: [], banned: [] } });
    await t.state({ stage4: { active: true, consoleLines: { [name]: ["启动完成"] }, players: players(["Steve"]) } });
    const page = await t.open(instUrl(name, "console"));
    await page.waitForSelector(".in-out .in-ln");
    await page.fill(".in-cin input", "op ");
    const suggestions = page.locator(".in-sg .in-si");
    await t.until(async () => (await suggestions.allTextContents()).includes("Steve"), "重连前有 Steve");
    await t.state({ stage4: {
      consoleDisconnect: name, players: players(["Bob"]),
      consoleLines: { [name]: ["[09:00:00 INFO]: OldGhost joined the game", "[09:01:00 INFO]: Steve left the game", "[09:02:00 INFO]: Bob joined the game"] },
    } });
    await t.until(async () => (await page.textContent(".in-out")).includes("Bob joined"), "已重连");
    await t.until(async () => (await suggestions.allTextContents()).join() === "Bob", "输入不变也刷新为当前的在线名单");
  },

  // ctx.stream 不再调 onError 时，重连后的回放会被当成实时日志，早已离开的玩家进命令补全。
  // 现有的「同步断线期间进退服的玩家」没有等首轮回放收尾就断线，replayDone 本来就是 false，去掉 onError 也能通过。
  "控制台重连：首轮回放已经收尾以后断线，回放里的旧玩家仍不进补全": async t => {
    const name = "生存服 · 朋友", url = "#/inst/" + encodeURIComponent(name) + "/console";
    const players = online => ({ [name]: { online, whitelist: [], ops: [], banned: [] } });
    await t.state({ stage4: { active: true, consoleLines: { [name]: ["启动完成"] }, players: players(["Steve"]) } });
    const page = await t.open(url);
    await page.waitForSelector(".in-out .in-ln");
    await page.fill(".in-cin input", "op ");
    const names = async () => (await page.locator(".in-sg .in-si").allTextContents()).sort().join();
    await t.until(async () => await names() === "Steve", "首次名单");
    // 实时进服的名字只有在回放收尾以后才会进补全，以此确认已经收尾。两行之间隔开 200 毫秒：每来一行，收尾都重新计时
    let n = 0;
    await t.until(async () => {
      await t.state({ stage4: { consolePush: { [name]: `[09:00:00 INFO]: Live${n++} joined the game` } } });
      await page.waitForTimeout(200);
      return (await names()).includes("Live");
    }, "回放已经收尾");
    await t.state({ stage4: { consoleDisconnect: name, players: players(["Bob"]),
      consoleLines: { [name]: ["[08:00:00 INFO]: OldGhost joined the game", "[09:02:00 INFO]: Bob joined the game"] } } });
    await t.until(async () => (await page.textContent(".in-out")).includes("OldGhost"), "已重连");
    await t.until(async () => (await names()).includes("Bob"), "名单已刷新");
    await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
    t.eq(await names(), "Bob", "回放里的旧玩家不进补全");
  },

  "控制台重连：在线名单晚到不覆盖新日志和下一次重连": async t => {
    const name = "生存服 · 朋友";
    const state = (line, online) => ({ stage4: {
      active: true, consoleLines: { [name]: [line] }, players: { [name]: { online } }, consoleDisconnect: name,
    } });
    await t.state(state("首次", ["Steve"]));
    const page = await t.open(instUrl(name, "console"), { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".in-out .in-ln");
    await page.fill(".in-cin input", "op ");
    const names = () => page.locator(".in-sg .in-si").allTextContents().then(a => a.sort().join());
    await t.until(async () => await names() === "Steve", "初次收到名单");
    for (const repeat of [false, true]) {
      let release, ready = false;
      const hold = new Promise(r => { release = r; });
      await page.route("**/api/instances/*/players", async route => {
        const response = await route.fetch();
        ready = true;
        await hold;
        await route.fulfill({ response });
      }, { times: 1 });
      try {
        const label = repeat ? "再次断开" : "第二次";
        await t.state(state(label, ["Alex", "Steve"]));
        await t.until(async () => ready && (await page.textContent(".in-out")).includes(label), "新历史已到，名单在路上");
        if (repeat) {
          await t.state(state("最后一次", ["Eve"]));
          await t.until(async () => await names() === "Eve", "下一次重连已经收到新的名单");
        } else {
          await page.clock.runFor(300);
          await t.state({ stage4: { consolePush: { [name]: ["[09:03:00 INFO]: Steve left the game", "[09:03:01 INFO]: Bob joined the game"] } } });
          await t.until(async () => await names() === "Bob", "先处理实时进退服");
        }
        const response = page.waitForResponse(r => new URL(r.url()).pathname.endsWith("/players"));
        release();
        await (await response).finished();
        await page.clock.runFor(100);
        t.eq(await names(), repeat ? "Eve" : "Alex,Bob", "晚回的名单不能覆盖新记录");
      } finally {
        release();
      }
    }
  },

  "旧地址别名与无权限标签回退": async t => {
    const page = await t.open(instUrl("生存服 · 朋友"));
    await page.waitForSelector(".in-head");
    await t.until(() => page.evaluate(() => location.hash.endsWith("/console")), "缺省跳到 console");

    // 别名：/jvm -> /settings/jvm, /raw -> /settings/raw, /backups -> /world/backups, /mods -> /addons
    for (const [from, want] of [
      ["jvm", "/settings/jvm"],
      ["raw", "/settings/raw"],
      ["backups", "/world/backups"],
      ["mods", "/addons"],
      ["res", "/addons"], // 旧界面 beta.3 以前的标签编号
      ["cart", "/addons"],
      ["gameai", "/ext/gameai"],
    ]) {
      await page.evaluate(h => { location.hash = h; }, instUrl("生存服 · 朋友", from));
      await t.until(() => page.evaluate(w => location.hash.endsWith(w), want), `${from} 应转向 ${want}`);
    }

    // 原版服没有 addons，访问 /addons 应静默回退到 console
    await page.evaluate(h => { location.hash = h; }, instUrl("原版快照测试", "addons"));
    await t.until(() => page.evaluate(() => location.hash.endsWith("/console")), "原版服访问 addons 回退 console");

    // 老书签从旧地址 /next/ 打开（同一套界面的另一个入口）：落到 addons，不是退回控制台
    for (const from of ["res", "cart"]) {
      const p2 = await t.open(instUrl("生存服 · 朋友", from), { path: "/next/" });
      await p2.waitForSelector(".in-head");
      await t.until(() => p2.evaluate(() => location.hash.endsWith("/addons")), async () => `旧地址打开 ${from} 应落到 addons：` + await p2.evaluate(() => location.hash));
    }
  },

  "Linux：看不到「打开文件夹」——页头「···」里没有「打开服务器文件夹」，控制台没有打开日志、崩溃报告文件夹的键（本机和别的设备都一样；Windows 照旧有）": async t => {
    const NAME = "生存服 · 朋友";
    const dirBtns = p => p.$$eval('.in-ctb button[aria-label^="打开"]', els => els.map(e => e.getAttribute("aria-label")));
    const menuLabels = async p => {
      await rcOpenMore(p);
      const labels = await p.$$eval("#menus .k-menu-it .k-menu-lbl", els => els.map(e => e.textContent));
      await p.keyboard.press("Escape");
      return labels;
    };

    let page = await t.open(instUrl(NAME, "console"));
    await page.waitForSelector(".in-ctb");
    t.eq(await dirBtns(page), ["打开崩溃报告文件夹", "打开日志文件夹"], "Windows 上控制台有两颗打开文件夹的键");
    t.eq((await menuLabels(page))[0], "打开服务器文件夹", "Windows 上「···」第一项是「打开服务器文件夹」");

    for (const local of [true, false]) {
      await t.state({ platform: "linux", headless: true, local });
      page = await t.open(instUrl(NAME, "console"));
      await page.waitForSelector(".in-ctb");
      const where = local ? "经 SSH 转发打开（本机）" : "别的设备打开";
      t.eq(await dirBtns(page), [], `Linux ${where}：控制台不出打开文件夹的键`);
      t.eq(await menuLabels(page), ["导出交接包…", "重新安装核心…", "故障记录…", "删除服务器…"], `Linux ${where}：「···」里不出「打开服务器文件夹」`);
    }
  },

  "Linux：详情页「扩展」里没有音乐共享，直接打开音乐共享的地址也回到别的子页（Windows 上 Forge 服有）": async t => {
    const NAME = "机械动力整合包"; // Forge 1.20.1：Windows 上扩展有游戏内 AI、AI 伙伴、音乐共享三个子页
    const extSubs = p => p.evaluate(() => [...document.querySelectorAll(".in-snav .in-sub")].map(b => b.dataset.sub));

    let page = await t.open(instUrl(NAME, "ext/gameai"));
    await page.waitForSelector(".in-snav .in-sub");
    t.eq(await extSubs(page), ["gameai", "companion", "music"], "Windows 上有音乐共享");

    await t.state({ platform: "linux", headless: true });
    page = await t.open(instUrl(NAME, "ext/gameai"));
    await page.waitForSelector(".in-snav .in-sub");
    t.eq(await extSubs(page), ["gameai", "companion"], "Linux 上扩展里没有音乐共享");
    await page.evaluate(h => { location.hash = h; }, instUrl(NAME, "ext/music"));
    await t.until(() => page.evaluate(() => !location.hash.endsWith("/ext/music") && !document.querySelector(".ex-mus")),
      async () => "Linux 上直接打开音乐共享的地址应回到别的子页：" + await page.evaluate(() => location.hash));
  },

  "核心导航矩阵：Paper / 原版 / 代理端 / Forge": async t => {
    const page = await t.open(instUrl("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-snav");

    const tabsOfPage = () => page.evaluate(() => [...document.querySelectorAll(".in-snav .in-tab")].map(b => [b.dataset.tab, b.textContent.trim()]));

    // Paper：有玩家、世界、插件、设置(3子页)、扩展(仅游戏内 AI，单子页不展开)
    const paperTabs = await tabsOfPage();
    t.ok(paperTabs.some(([id, lbl]) => id === "addons" && lbl === "插件"), "Paper 显示「插件」");
    t.ok(paperTabs.some(([id]) => id === "players"), "Paper 显示「玩家」");
    await page.click('.in-snav .in-tab[data-tab="ext"]');
    await page.waitForSelector('.in-snav .in-tab[data-tab="ext"][aria-current="page"]');
    t.eq(await page.locator(".in-snav .in-sub").count(), 0, "Paper 扩展只有游戏内 AI，不展开子页");

    // 原版：隐藏 addons
    await page.evaluate(h => { location.hash = h; }, instUrl("原版快照测试", "console"));
    await t.until(async () => (await page.textContent(".in-nm")) === "原版快照测试", "切到原版服");
    const vanTabs = await tabsOfPage();
    t.ok(!vanTabs.some(([id]) => id === "addons"), "原版隐藏插件/模组标签");

    // Forge：模组 + 扩展 3 子页（游戏内 AI、AI 伙伴、音乐共享）
    await page.evaluate(h => { location.hash = h; }, instUrl("机械动力整合包", "ext/gameai"));
    await t.until(async () => (await page.textContent(".in-nm")) === "机械动力整合包", "切到 Forge 服");
    const forgeTabs = await tabsOfPage();
    t.ok(forgeTabs.some(([id, lbl]) => id === "addons" && lbl === "模组"), "Forge 显示「模组」");
    const extSubs = await page.evaluate(() => [...document.querySelectorAll(".in-snav .in-sub")].map(b => b.dataset.sub));
    t.eq(extSubs, ["gameai", "companion", "music"], "Forge 扩展展开三子页");

    // Velocity 代理端：隐藏 players / world / ext；设置展开启动与内存和代理配置
    await page.evaluate(h => { location.hash = h; }, instUrl("群组代理", "settings/jvm"));
    await t.until(async () => (await page.textContent(".in-nm")) === "群组代理", "切到代理端");
    const proxyTabs = await tabsOfPage();
    t.eq(proxyTabs.map(([id]) => id), ["console", "net", "addons", "tasks", "files", "settings"], "代理端仅保留 6 个标签（12-16 加了「文件」）");
    const proxySubs = await page.evaluate(() => [...document.querySelectorAll(".in-snav .in-sub")].map(b => b.dataset.sub));
    t.eq(proxySubs, ["jvm", "proxy"], "代理端设置展开启动与内存和代理配置");
  },

  "页头启停、停服重启拦住与冲突端口一键改端口启动": async t => {
    await t.state({
      stage4: { active: true },
      inst: {
        name: "机械动力整合包",
        lastStartError: "端口 25565 被服务器「生存服 · 朋友」占用",
        startPortBusy: { port: 25565, owner: "生存服 · 朋友", suggest: 25568 },
      },
    });
    const page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-ntc");

    // 页头严格 120px 高
    const headH = await page.evaluate(() => Math.round(document.querySelector(".in-head").getBoundingClientRect().height));
    t.eq(headH, 120, "页头高度恒定 120px");

    // 停服时「重启」带 aria-disabled + hold，点了弹原因不发请求
    const restartBtn = page.locator('.in-acts .k-btn:has-text("重启")');
    t.eq(await restartBtn.getAttribute("aria-disabled"), "true", "停服时重启置灰");
    await restartBtn.click({ force: true });
    await page.waitForSelector(".k-tip.is-on");
    t.ok((await page.textContent(".k-tip")).includes("运行中"), "点重启弹出原因提示");

    // 常驻提示胶囊含「改为 25568 并启动」，点击改 server-port 并启动
    const fixBtn = page.locator('.in-ntc .k-btn:has-text("改为 25568 并启动")');
    t.eq(await fixBtn.count(), 1, "常驻提示带一键改端口并启动按钮");
    await fixBtn.click();
    await t.until(() => t.mock.state.lastPropsPut && t.mock.state.lastPropsPut.inst === "机械动力整合包", "应提交 server-port 修改");
    t.eq(t.mock.state.lastPropsPut.pairs, [{ key: "server-port", value: "25568" }], "端口改为 25568");
    await t.until(() => (t.mock.state.starts || []).some(s => s.inst === "机械动力整合包"), "改端口后紧接着发启动");
  },

  "决策 A3：原版服有未装上文件时页头照常提示，弹窗可跳过处理": async t => {
    await t.state({
      instPending: {
        "原版快照测试": {
          pending: [{ id: "p1", path: "mods/a.jar", reason: "nohash", options: ["skip", "local"] }],
          skipped: [],
        },
      },
    });
    const page = await t.open(instUrl("原版快照测试", "console"));
    await page.waitForSelector(".in-ntc");
    t.ok((await page.textContent(".in-ntc")).includes("有 1 个整合包文件没装上"), "原版服页头显示未装上文件提示");

    await page.click('.in-ntc .k-btn:has-text("处理")');
    await page.waitForSelector("#dialogs .in-pend-row");
    await page.click('#dialogs .in-pend-row[data-pend-id="p1"] button:has-text("跳过")');
    await t.until(async () => (await page.locator('#dialogs .in-pend-fold').count()) === 1, "跳过后折叠区出现「已跳过 (1)」");
    t.ok((await page.textContent("#dialogs .in-pend-fold")).includes("已跳过 (1)"), "折叠按钮计数正确");
  },

  "控制台完整输出、展开省略堆栈 .xp、过滤清空、发命令与 TXT 导出（B4-04）": async t => {
    await t.state({
      stage4: {
        active: true,
        consoleLines: {
          "生存服 · 朋友": [
            "[21:30:02 INFO]: Starting minecraft server version 1.21.4",
            "org.bukkit.event.EventException: null",
            "\tat com.example.Outer.run(Outer.java:10)",
            "\tat com.example.Base.exec(Base.java:20)",
            "Caused by: java.lang.NullPointerException: boom",
            "\tat com.example.Inner.hit(Inner.java:5)",
            "\t... 2 more",
          ],
        },
        diag: {
          "生存服 · 朋友": {
            findings: [{
              id: "mod-mismatch",
              severity: "warn",
              title: "玩家无法加入（模组不一致）",
              summary: "TesterA 连接时因模组不一致被断开",
              fixes: ["请同步客户端模组版本"],
              evidence: ["mismatched mod channel list"],
            }],
            crashed: false,
            lines: 7,
          },
        },
      },
    });

    const page = await t.open(instUrl("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-out .in-ln");

    // 验证 ?expand=1 展开了 ... 2 more，且两行带 .xp 类与悬停提示
    await t.until(async () => (await page.locator(".in-out .in-ln.xp").count()) === 2, "应有 2 行 .xp 展开帧");
    const xpTexts = await page.locator(".in-out .in-ln.xp").allTextContents();
    t.ok(xpTexts[0].includes("Outer.run") && xpTexts[1].includes("Base.exec"), "展开内容匹配外层末 2 帧");
    t.ok(!(await page.textContent(".in-out")).includes("... 2 more"), "终端里不留 ... 2 more 省略行");

    // 终端内诊断横幅与展开修复建议
    await page.waitForSelector(".in-dg");
    t.ok((await page.textContent(".in-dg")).includes("玩家无法加入"), "显示本地诊断横幅");
    await page.click(".in-dgm");
    t.ok(await page.evaluate(() => document.querySelector(".in-dg").classList.contains("is-open")), "点击修复建议展开详情");

    // 过滤与无匹配提示、清空
    await page.fill(".in-cs .k-field-in", "NullPointer");
    await t.until(async () => (await page.locator(".in-out .in-ln:not([hidden])").count()) === 1, "过滤后剩 1 行");
    await page.fill(".in-cs .k-field-in", "不存在的关键字");
    await t.until(async () => !(await page.locator(".in-nomatch").isHidden()), "无匹配时显示中央淡字");
    await page.click(".in-cs .k-search-clear");
    await t.until(async () => (await page.locator(".in-out .in-ln:not([hidden])").count()) >= 7, "清空后恢复全部日志");

    // 发命令
    await page.fill(".in-cin input", "say hello");
    await page.keyboard.press("Enter");
    await t.until(() => (t.mock.state.commands || []).some(c => c.inst === "生存服 · 朋友" && c.cmd === "say hello"), "发送命令成功");

    // 完整纯文本接口返回展开后的纯文本（无 \x01）
    const txtRes = await fetch(t.url(`/api/instances/${encodeURIComponent("生存服 · 朋友")}/console/text?download=1`), {
      headers: { "X-Token": "mock" },
    });
    const txt = await txtRes.text();
    t.eq(txtRes.status, 200, "console/text 返回 200");
    t.ok(txt.includes("Outer.run") && txt.includes("Base.exec") && !txt.includes("\x01"), "导出 TXT 为纯文本且展开无 \\x01");
  },

  "停服时命令行灰掉禁用，更多菜单导出交接包弹窗可用": async t => {
    const page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-cin.is-off");
    t.eq(await page.locator(".in-cin input").isDisabled(), true, "停服时命令行不可输入");
    t.eq(await page.locator(".in-cin input").getAttribute("placeholder"), "开服后才能发命令", "停服占位字正确");

    // 「···」打开导出交接包弹窗，提交后带 taskId
    await page.click('.in-tools .in-rb[aria-label="更多操作"]');
    await page.waitForSelector("#menus .k-menu");
    await page.click('#menus .k-menu-it:has-text("导出交接包…")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => t.mock.state.lastTransferExport && t.mock.state.lastTransferExport.inst === "机械动力整合包", "成功触发交接包导出接口");
  },

  "导出交接包：文件夹里有转发密钥时多一行提醒，瘦身、完整和两种用途都在，局域网也有，别的核心留着这个文件的也有；没有这个文件不出": async t => {
    const PROXY = "群组代理", LINE = "交接包包含转发密钥（forwarding.secret），仅发给接手的人；转交后建议更换。";
    const COMMON = "交接包包含存档、白名单及配置文件中的密码或令牌，交接前请确认内容并征得成员同意。";
    const openExport = async name => {
      const page = await t.open(instUrl(name, "console"));
      await page.click('.in-tools .in-rb[aria-label="更多操作"]');
      await page.click('#menus .k-menu-it:has-text("导出交接包…")');
      await page.waitForSelector("#dialogs .k-dlg");
      return page;
    };
    const rows = page => page.$$eval("#dialogs .k-dlg-warn", els => els.map(e => e.textContent.trim()));

    const page = await openExport(PROXY);
    t.eq(await rows(page), [COMMON, LINE], "瘦身模式（默认）");
    await page.click("#dialogs .k-sw");
    t.eq(await rows(page), [COMMON, LINE], "完整模式");
    await page.click('#dialogs [data-value="distributable"]');
    t.eq(await rows(page), [COMMON, LINE], "分享给朋友开服");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => t.mock.state.lastTransferExport, "照常提交");
    t.eq(t.mock.state.lastTransferExport, { inst: PROXY, full: true, mode: "distributable" }, "提交的内容不变");

    await t.state({ local: false });
    t.eq(await rows(await openExport(PROXY)), [COMMON, LINE], "局域网设备也看得到");
    await t.state({ local: true });

    const FORGE = "机械动力整合包";
    t.eq(await rows(await openExport(FORGE)), [COMMON], "Forge 服务器没有这个文件：没有这一行");
    await t.state({ files: { tree: { [FORGE]: [{ n: "server.properties", s: 10, t: 0 }, { n: "forwarding.secret", s: 12, t: 0 }] } } });
    t.eq(await rows(await openExport(FORGE)), [COMMON, LINE], "Forge 服务器的文件夹里留着这个文件：一样提醒");
    await t.state({ files: { tree: { [PROXY]: [{ n: "velocity.toml", s: 10, t: 0 }, { n: "forwarding.secret", d: true, t: 0, c: [] }] } } });
    t.eq(await rows(await openExport(PROXY)), [COMMON], "没有这个文件（同名的是文件夹）时没有这一行");
  },

  "控制台识别 javaBroken 显示重新下载 Java 按钮并自动滤除 rule=start-failed（C3/B4-02）": async t => {
    await t.state({
      inst: {
        name: "机械动力整合包",
        lastStartError: "Java 17 无法启动",
      },
      stage4: {
        diag: {
          "机械动力整合包": {
            findings: [
              {
                rule: "start-failed",
                severity: "error",
                title: "上次未能启动",
                summary: "Java 17 无法启动",
              },
              {
                rule: "java-broken",
                severity: "error",
                title: "便携 Java 17 无法启动",
                summary: "缺少 bin/server/jvm.dll，可能被安全软件误删",
                fixes: ["点击右侧「重新下载 Java 17」自动修复便携运行时"],
                javaBroken: { major: 17 },
              },
            ],
            crashed: true,
            lines: 4,
          },
        },
      },
    });

    const page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-dg");

    // rule: "start-failed" 已被滤除，横幅主标题应为「便携 Java 17 无法启动」且没有 +1 按钮
    t.ok((await page.textContent(".in-dgt b")).includes("便携 Java 17 无法启动"), "应滤除 start-failed 并突出显示 javaBroken 结论");
    t.eq(await page.locator(".in-dgk").count(), 0, "滤除后只剩 1 条，不显示 +1");

    const redlBtn = page.locator(".in-dgj");
    t.eq(await redlBtn.count(), 1, "应出现「重新下载 Java 17」按钮");
    t.ok((await redlBtn.textContent()).includes("重新下载 Java 17"), "按钮文案包含版本号");

    await redlBtn.click();
    await t.until(async () => (await page.locator(".in-dg").count()) === 0, "重新下载完成后横幅关闭");
    await t.until(
      async () => (await page.textContent(".in-out")).includes("[MineDeck] Java 17 已重新下载并通过检查，现可启动服务器"),
      "终端应追加 Java 重新下载完成提示行",
    );
  },

  "带自定义图标的服务器在详情页头显示 64×64 PNG 图标（补 4）": async t => {
    const page = await t.open(instUrl("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-head");
    await t.until(() => page.evaluate(() => {
      const img = document.querySelector(".in-head .px-avatar.is-icon img");
      return !!(img && img.complete && img.naturalWidth === 64 && img.naturalHeight === 64);
    }), "详情页头应成功加载 64×64 自定义图标");
    const src = await page.getAttribute(".in-head .px-avatar.is-icon img", "src");
    t.ok(src && src.includes("/icon?v=") && !src.includes("token="), "详情页头图标地址应携带版本参数且不泄漏 token：" + src);
  },

  "控制台 5 万行回放 30 秒内完成，且过滤与贴底均正常（二.1 / 三.11）": async t => {
    await t.state({
      stage4: {
        active: true,
        consoleFill: { "生存服 · 朋友": { count: 50000, matchEvery: 5000, matchTag: "BOSS_ALERT" } },
      },
    });
    const t0 = Date.now();
    const page = await t.open(instUrl("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-out .in-ln");
    await t.until(async () => page.evaluate(() => {
      // 回放途中只看末行，等它出现再数全量，避免每轮都遍历几万行。
      const out = document.querySelector(".in-out");
      const last = out?.lastElementChild;
      return last?.matches(".in-ln") && last.textContent.includes("line-50000") && out.querySelectorAll(".in-ln").length === 50000;
    }), "5 万行日志应全部渲染到位", 30000);
    const elapsed = Date.now() - t0;
    t.ok(elapsed < 30000, `5 万行回放耗时过长：${elapsed}ms`);

    // 开着过滤：只有匹配行可见，且再推一条新匹配行时照样贴底（三.11）
    await page.fill(".in-cs .k-field-in", "BOSS_ALERT");
    await t.until(async () => page.evaluate(() => {
      const visible = [...document.querySelectorAll(".in-out .in-ln:not([hidden])")];
      return visible.length === 11 && visible.every(el => el.textContent.includes("BOSS_ALERT"));
    }), "过滤后应只显示匹配的 11 行", 10000);

    await t.state({
      stage4: {
        consolePush: { "生存服 · 朋友": "[12:01:00 INFO]: BOSS_ALERT tail-live-hit" },
      },
    });
    await t.until(async () => page.evaluate(() => {
      const visible = document.querySelectorAll(".in-out .in-ln:not([hidden])");
      const last = visible[visible.length - 1];
      const out = document.querySelector(".in-out");
      const atBottom = Math.abs(out.scrollHeight - out.scrollTop - out.clientHeight) <= 24;
      return !!(last && last.textContent.includes("tail-live-hit") && atBottom);
    }), "过滤开启时新匹配行应显示且自动贴底", 10000);

    // 清空过滤后上翻暂停自动滚动，手动滚回底部自动恢复（建议-9）
    await page.click(".in-cs .k-search-clear");
    await t.until(async () => page.evaluate(() => {
      const out = document.querySelector(".in-out");
      return !!(out && out.scrollHeight > out.clientHeight + 200);
    }), "清空过滤后 5 万行恢复可滚动高度");
    await page.evaluate(() => {
      const out = document.querySelector(".in-out");
      if (out) out.scrollTop = 0;
    });
    await t.until(async () => (await page.getAttribute(".in-ctb .k-sw", "aria-checked")) === "false", "手动上翻应暂停自动滚动");
    await page.evaluate(() => {
      const out = document.querySelector(".in-out");
      if (out) out.scrollTop = out.scrollHeight;
    });
    await t.until(async () => (await page.getAttribute(".in-ctb .k-sw", "aria-checked")) === "true", "手动滚回底部后自动滚动开关恢复开启（建议-9）");
  },

  "加载中切标签：拖慢模组接口后立刻切控制台再开服，命令行恢复可输入（二.3）": async t => {
    await t.state({
      stage4: { active: true },
      holdReq: [{ method: "GET", path: "/api/instances/机械动力整合包/addons", once: true }],
    });
    const page = await t.open(instUrl("机械动力整合包", "addons"));
    await t.until(() => (t.mock.state.heldReqs || []).length === 1, "addons 接口应已挂起");

    // 趁 addons 还在加载中立刻切到控制台
    await page.click('.in-snav .in-tab[data-tab="console"]');
    await page.waitForSelector(".in-con .in-cin");
    t.ok(await page.locator(".in-cin input").isDisabled(), "停服时命令行先处于禁用");

    // 释放被拖慢的 addons 请求，再把服务器切到 running（模拟开服）
    await t.state({ releaseHold: true });
    await page.waitForTimeout(150);
    await t.state({ status: { "机械动力整合包": "running" } });
    await page.click(".in-btn-go");
    await t.until(async () => !(await page.locator(".in-cin input").isDisabled()), "开服后控制台命令行应收到状态更新并变为可输入", 6000);
  },

  "发送命令只出现一行回显、历史跨标签保留、玩家进出即时刷新补全（二.5 / 三.11）": async t => {
    await t.state({
      stage4: {
        active: true,
        consoleLines: {
          "生存服 · 朋友": [
            "[09:00:00 INFO]: OldGhost joined the game",
            "[09:00:05 INFO]: Server started",
          ],
        },
        players: { "生存服 · 朋友": { online: ["Steve"], whitelist: [], ops: [], banned: [] } },
      },
    });
    const page = await t.open(instUrl("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-out .in-ln");

    // 初始历史回放中的未退服玩家 OldGhost 不得污染 /players 补全名单（建议-6）
    await page.focus(".in-cin input");
    await page.fill(".in-cin input", "op Ol");
    await page.waitForTimeout(60);
    t.eq(await page.locator(".in-sg .in-si", { hasText: "OldGhost" }).count(), 0, "初始回放历史进服行不得污染补全名单（建议-6）");

    await page.fill(".in-cin input", "say single-echo-test");
    await page.press(".in-cin input", "Enter");
    await t.until(async () => page.evaluate(() => {
      const hits = [...document.querySelectorAll(".in-out .in-ln")].filter(el => el.textContent.trim() === "> say single-echo-test");
      return hits.length >= 1;
    }), "控制台应收到命令回显");
    await page.waitForTimeout(200);
    const echoCount = await page.evaluate(() =>
      [...document.querySelectorAll(".in-out .in-ln")].filter(el => el.textContent.trim() === "> say single-echo-test").length,
    );
    t.eq(echoCount, 1, "发一条命令回显只能出现 1 行");

    // 推送新玩家加入日志 -> 补全应包含该玩家；离开后移除
    await t.state({
      stage4: { consolePush: { "生存服 · 朋友": "[12:02:00 INFO]: Alex joined the game" } },
    });
    await t.until(async () => (await page.textContent(".in-out")).includes("Alex joined the game"), "收到加入日志");
    await page.focus(".in-cin input");
    await page.fill(".in-cin input", "op Al");
    await t.until(async () => (await page.locator(".in-sg .in-si", { hasText: "Alex" }).count()) === 1, "加入的玩家应进入命令补全");

    // 公屏聊天伪造 joined the game 不得污染补全名单（建议-6）
    await t.state({
      stage4: { consolePush: { "生存服 · 朋友": "[12:02:05 INFO]: <Steve> : Notch joined the game" } },
    });
    await t.until(async () => (await page.textContent(".in-out")).includes("<Steve> : Notch joined the game"), "收到伪造聊天日志");
    await page.fill(".in-cin input", "op No");
    await page.waitForTimeout(60);
    t.eq(await page.locator(".in-sg .in-si", { hasText: "Notch" }).count(), 0, "公屏伪造 joined the game 不得进入补全（建议-6）");

    // 兼容 Floodgate 带点前缀与 lost connection 退服（建议-6）
    await t.state({
      stage4: { consolePush: { "生存服 · 朋友": "[12:02:07 INFO]: .BedrockUser joined the game" } },
    });
    await t.until(async () => (await page.textContent(".in-out")).includes(".BedrockUser joined the game"), "收到 Floodgate 玩家加入日志");
    await page.fill(".in-cin input", "op .Be");
    await t.until(async () => (await page.locator(".in-sg .in-si", { hasText: ".BedrockUser" }).count()) === 1, "Floodgate 玩家应进入命令补全");

    // 几种前缀都认：Forge 一系带记录器名，NeoForge 有的行时间带毫秒
    for (const [who, prefix] of [["ForgeUser", "[12:02:08] [Server thread/INFO] [minecraft/MinecraftServer]"], ["NeoUser", "[12:02:08.264] [Server thread/INFO] [minecraft/MinecraftServer]"]]) {
      await t.state({ stage4: { consolePush: { "生存服 · 朋友": `${prefix}: ${who} joined the game` } } });
      await t.until(async () => (await page.textContent(".in-out")).includes(`${who} joined the game`), `收到 ${who} 的加入日志`);
      await page.fill(".in-cin input", "op " + who.slice(0, 3));
      await t.until(async () => (await page.locator(".in-sg .in-si", { hasText: who }).count()) === 1, `${prefix} 的行也认得出玩家`);
    }
    await t.state({
      stage4: { consolePush: { "生存服 · 朋友": "[12:02:08 INFO]: .BedrockUser lost connection: Disconnected" } },
    });
    await t.until(async () => (await page.textContent(".in-out")).includes(".BedrockUser lost connection"), "收到 lost connection 退服日志");
    await page.fill(".in-cin input", "op .Be");
    await t.until(async () => (await page.locator(".in-sg .in-si", { hasText: ".BedrockUser" }).count()) === 0, "lost connection 后玩家移出命令补全");

    await t.state({
      stage4: { consolePush: { "生存服 · 朋友": "[12:02:10 INFO]: Alex left the game" } },
    });
    await t.until(async () => (await page.textContent(".in-out")).includes("Alex left the game"), "收到离开日志");
    await page.fill(".in-cin input", "op Al");
    await t.until(async () => (await page.locator(".in-sg .in-si", { hasText: "Alex" }).count()) === 0, "离开的玩家应移出命令补全");

    // 切去玩家标签再切回控制台 -> 按上方向键历史仍在
    await page.click('.in-snav .in-tab[data-tab="players"]');
    await page.waitForSelector(".pl");
    await page.click('.in-snav .in-tab[data-tab="console"]');
    await page.waitForSelector(".in-cin input");
    await page.focus(".in-cin input");
    await page.press(".in-cin input", "ArrowUp");
    t.eq(await page.inputValue(".in-cin input"), "say single-echo-test", "切标签回来后命令历史仍存在");
  },

  "启动中的页头：「准备 Java」打勾，「加载存档」等后端说开始了才加粗，代理端没有这一步；代理端读不到人数上限时只写在线人数，首页大卡也是": async t => {
    const PROXY = "群组代理", VAN = "原版快照测试";
    const steps = page => page.$eval(".in-boot-steps", el => ({
      text: el.textContent.replace(/\s+/g, "").replace(/\d+秒$/, "N秒"),
      bold: [...el.querySelectorAll(".is-cur")].map(b => b.textContent),
      ck: !!el.querySelector(".in-boot-done .ico"),
    }));
    await t.state({ inst: { name: PROXY, status: "starting", uptimeSec: 3 } });
    let page = await t.open(instUrl(PROXY), { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".in-boot-steps");
    t.eq(await steps(page), { text: "准备Java·就绪N秒", bold: [], ck: true }, "代理端没有存档这一步");

    // 起来以后：上限读得到写「/上限」，读不到（0）只写在线人数
    const online = () => page.$eval(".in-head .in-kv-v.is-ok", el => el.textContent.trim());
    await t.state({ inst: { name: PROXY, status: "running", onlineCount: 2, maxPlayers: 500 } });
    await page.clock.fastForward(3000);
    await t.until(async () => (await page.locator(".in-head .in-kv-v.is-ok").count()) === 1 && (await online()) === "2/500", "写在线人数和上限", 8000);
    await t.state({ inst: { name: PROXY, maxPlayers: 0 } });
    await page.clock.fastForward(3000);
    await t.until(async () => (await online()) === "2", "读不到上限时只写在线人数", 8000);
    await t.state({ inst: { name: PROXY, onlineCount: 0 } });
    await page.clock.fastForward(3000);
    await t.until(async () => (await online()) === "0", "没人在线写 0，不写 0/0", 8000);
    page = await t.open("#/");
    await page.waitForSelector(`.hm-lc[data-inst="${PROXY}"] .hm-stats-v.is-ok`);
    t.eq((await page.textContent(`.hm-lc[data-inst="${PROXY}"] .hm-stats-v.is-ok`)).trim(), "0", "首页大卡一样");

    page = await t.open(instUrl(VAN), { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".in-boot-steps");
    t.eq(await steps(page), { text: "准备Java·加载存档·就绪N秒", bold: ["加载存档"], ck: true }, "开始加载存档以后加粗");
    await t.state({ inst: { name: VAN, startStep: "" } });
    await page.clock.fastForward(3000);
    await t.until(async () => (await steps(page)).bold.length === 0, "还没开始加载存档时不加粗", 8000);
    t.eq((await steps(page)).ck, true, "进了启动中，「准备 Java」就打勾");
  },

  "控制台连得慢、历史晚到：历史里早就不在线的名字不进命令补全，之后真进来的照样进": async t => {
    const NAME = "生存服 · 朋友";
    await t.state({
      stage4: {
        active: true,
        consoleLines: { [NAME]: ["[09:00:00 INFO]: OldGhost joined the game", "[09:00:05 INFO]: Server started"] },
        players: { [NAME]: { online: ["Steve"], whitelist: [], ops: [], banned: [] } },
      },
      holdReq: { method: "GET", path: `/api/instances/${NAME}/console` }, // 按住日志流：远程打开、电脑忙的时候连得慢
    });
    const page = await t.open(instUrl(NAME, "console"), { setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".in-cin input");
    await t.until(() => (t.mock.state.heldReqs || []).length === 1, "日志流应已按住");
    await page.clock.runFor(500); // 比页面判断「历史放完了」的那一小段长得多
    await t.state({ releaseHold: true });
    await t.until(async () => (await page.textContent(".in-out")).includes("OldGhost joined the game"), "历史到了");
    await page.fill(".in-cin input", "op St");
    await t.until(async () => (await page.locator(".in-sg .in-si", { hasText: "Steve" }).count()) === 1, "在线名单里的照样补全");
    await page.fill(".in-cin input", "op Ol");
    t.eq(await page.locator(".in-sg .in-si").allTextContents(), [], "晚到的历史不得当成新来的行、把早就离开的 OldGhost 放进补全");

    await page.clock.runFor(300); // 历史放完、过了那一小段
    await t.state({ stage4: { consolePush: { [NAME]: "[09:10:00 INFO]: Alex joined the game" } } });
    await t.until(async () => (await page.textContent(".in-out")).includes("Alex joined the game"), "收到新的加入日志");
    await page.fill(".in-cin input", "op Al");
    await t.until(async () => (await page.locator(".in-sg .in-si", { hasText: "Alex" }).count()) === 1, "历史放完以后真进来的玩家照样进补全");
  },

  "控制台页开着时服务器在别处启动、一两秒就报错退出：两次刷新之间状态没变，报错横幅照样出来；忽略过上一次的也一样": async t => {
    const NAME = "机械动力整合包"; // 停着
    const crash = (title, at) => ({
      inst: { name: NAME, lastStartedAt: at }, // 别处启动过：上次启动的时间变了，状态还是「已停止」
      stage4: { diag: { [NAME]: { findings: [{ rule: "crash", severity: "error", title, summary: "启动到一半退出" }], crashed: true, lines: 12 } } },
    });
    await t.state({ stage4: { diag: { [NAME]: { findings: [], crashed: false, lines: 0 } } } });
    // 控制台画完诊断横幅才去取 cases。等到这一步再检查「没有横幅」。
    let checkedDiag = false;
    const page = await t.open(instUrl(NAME, "console"), { setup: async ctx => {
      await ctx.clock.install();
      ctx.on("request", r => { if (new URL(r.url()).pathname.endsWith("/cases")) checkedDiag = true; });
    } });
    await page.waitForSelector(".in-cin.is-off");
    await t.until(() => checkedDiag, "已处理第一轮诊断");
    t.eq(await page.locator(".in-dg").count(), 0, "一开始没有报错横幅");

    await t.state(crash("缺少前置模组", "2026-12-23T10:00:00+09:00"));
    await page.clock.fastForward(3000);
    await t.until(async () => (await page.locator(".in-dgt b").allTextContents())[0] === "缺少前置模组", "下一次刷新后出报错横幅", 6000);

    // 忽略这一次以后又在别处启动、又马上退出：是新的一次，照样提示
    await page.click(".in-dgx");
    await t.until(async () => (await page.locator(".in-dg").count()) === 0, "忽略以后横幅收起");
    await t.state(crash("端口被占用", "2026-12-23T10:05:00+09:00"));
    await page.clock.fastForward(3000);
    await t.until(async () => (await page.locator(".in-dgt b").allTextContents())[0] === "端口被占用", "再启动、再退出时换成这一次的结论", 6000);
  },

  "报错横幅「让 AI 分析」：配好 AI 时出现并弹预览确认，未配好时不显示（二.6）": async t => {
    const diagPayload = {
      "生存服 · 朋友": {
        findings: [{ rule: "crash", severity: "error", title: "服务端异常退出", summary: "主线程异常" }],
        crashed: true,
        lines: 10,
      },
    };
    // 1) 未配置 AI：不显示「让 AI 分析」
    await t.state({ stage4: { active: true, diag: diagPayload }, ai: { reset: true } });
    const page1 = await t.open(instUrl("生存服 · 朋友", "console"));
    await page1.waitForSelector(".in-dg");
    t.eq(await page1.locator('.in-dga:has-text("让 AI 分析")').count(), 0, "AI 未配置时不应出现「让 AI 分析」按钮");

    // 2) 已配置 AI：显示按钮，点击调 ctx.shell.analyze 弹出预览确认框
    await t.state({
      stage4: { active: true, diag: diagPayload },
      ai: { preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-test" },
    });
    const page2 = await t.open(instUrl("生存服 · 朋友", "console"));
    await page2.waitForSelector('.in-dga:has-text("让 AI 分析")');
    await page2.click('.in-dga:has-text("让 AI 分析")');
    await page2.waitForSelector("#dialogs .k-dlg");
    t.ok((await page2.textContent("#dialogs .k-dlg")).includes("AI"), "点击「让 AI 分析」应弹出预览确认框");
  },

  "重新安装核心：「···」第四项开着时灰着点了弹原因，停着弹确认框（Forge），取消不发请求、确认后去任务页跑完回到服务器": async t => {
    let page = await t.open(instUrl("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-head");
    await rcOpenMore(page);
    const labels = await page.$$eval("#menus .k-menu-it .k-menu-lbl", els => els.map(e => e.textContent));
    t.eq(labels, ["打开服务器文件夹", "导出交接包…", "重新安装核心…", "故障记录…", "删除服务器…"], "「···」第四项是「重新安装核心…」，在导出交接包下面");
    t.eq(await rcItem(page), { dis: "true", tip: "需先停止服务器" }, "开着时灰着并写明原因");
    await page.click(RC_ITEM, { force: true }); // 灰着的照样能点（aria-disabled，Playwright 默认不点）
    await t.until(() => page.evaluate(() => document.querySelector(".k-tip.is-on")?.textContent === "需先停止服务器"), "开着时点了在那一项旁边弹出原因");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "开着时点了不弹确认框");

    page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-head");
    await rcOpenMore(page);
    t.eq(await rcItem(page), { dis: null, tip: null }, "停着、能装时不灰");
    await page.click(RC_ITEM);
    await page.waitForSelector("#dialogs .k-dlg");
    const dlg = await rcDialog(page);
    t.eq(dlg.title, "重新安装「机械动力整合包」的核心？", "确认框标题");
    t.eq(dlg.ps, [
      ["in-rc-p", "将重新下载 Forge 1.20.1-47.3.0，重新运行官方安装器，替换核心文件与依赖库。"],
      ["in-rc-p is-dim", "存档、模组、配置和启动设置不变；安装失败时保留原有核心。"],
    ], "Forge 的确认框写全核心、版本、构建，说要跑安装器和什么不变；不是接管来的没有黄字");
    t.eq(dlg.mono, "Forge 1.20.1-47.3.0", "要装的那个用等宽字");
    t.ok(dlg.colors[0] !== dlg.colors[1], "第一句正文色、第二句淡：" + dlg.colors.join(" / "));
    t.eq(dlg.btns, ["取消", "重新安装"], "确认框两颗键");
    await page.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "点取消关掉确认框");
    t.eq((t.mock.state.stage4.coreRe || {}).last, undefined, "点取消不发请求");

    await rcOpenMore(page);
    await page.click(RC_ITEM);
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => page.evaluate(() => location.hash === "#/task/task-core-1"), "确认以后去这次重装的任务页");
    t.eq(t.mock.state.stage4.coreRe.last, { inst: "机械动力整合包", taskId: "task-core-1" }, "发了 POST .../core/reinstall");
    await t.until(async () => (await page.textContent("#t-title")) === "核心已重新安装", "任务跑完", 10000);
    t.eq(await page.textContent("#t-sub"), "下次启动该服务器时生效", "完成后标题下写何时生效");
    t.eq(t.mock.state.instances.find(x => x.name === "机械动力整合包").coreForeign, false, "重装完核心记成 MineDeck 装的（同后端，确认框不再多那句黄字）");
    const listed = await page.evaluate(() => fetch("/api/instances").then(r => r.json()).then(j => j.data.find(x => x.name === "机械动力整合包")));
    t.ok(listed && !("coreForeign" in listed), "列表里为 false 时不带 coreForeign（同后端的 omitempty）");
    await page.click("#t-go");
    await t.until(() => page.evaluate(() => decodeURIComponent(location.hash).endsWith("/inst/机械动力整合包/console")), "「完成，返回服务器」回到这台的控制台");
  },

  "重新安装核心：Paper 与接管来的确认框字样，核心「其他」、没记下构建号灰着弹原因，占位 409 报错不跳": async t => {
    await t.state({ status: { "生存服 · 朋友": "stopped" } });
    let page = await t.open(instUrl("生存服 · 朋友", "console"));
    await page.waitForSelector(".in-head");
    await rcOpenMore(page);
    await page.click(RC_ITEM);
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq((await rcDialog(page)).ps, [
      ["in-rc-p", "将重新下载 Paper 1.21.4（构建 232），替换核心文件。"],
      ["in-rc-p is-dim", "存档、插件、配置和启动设置不变；安装失败时保留原有核心。"],
    ], "Paper 的确认框写构建号、只换核心文件，插件服说存档、插件、配置不变");

    await t.state({ inst: { name: "机械动力整合包", adopted: true } });
    page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-head");
    await rcOpenMore(page);
    await page.click(RC_ITEM);
    await page.waitForSelector("#dialogs .k-dlg");
    const dlg = await rcDialog(page);
    t.eq(dlg.ps.length, 3, "接管来的多一句");
    t.eq(dlg.ps[2], ["in-rc-p is-warn", "该服务器的核心并非由 MineDeck 安装，重新安装后将改用官方发布的版本，对核心文件所做的改动不会保留。"], "接管来的那句是警告色");
    t.ok(dlg.colors[2] !== dlg.colors[0] && dlg.colors[2] !== dlg.colors[1], "黄字和前两句颜色不同：" + dlg.colors.join(" / "));

    // 占位：这台正在打包交接包之类，后端回 409 和原因，照 toastErr 报，不去任务页
    await t.state({ stage4: { coreReinstall: { busy: "这台服务器正在打包交接包，请等它完成" } } });
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => page.evaluate(() => [...document.querySelectorAll("#toasts .k-toast-msg")]
      .some(e => e.textContent === "无法重新安装核心：这台服务器正在打包交接包，请等它完成")), "409 时报出后端给的原因");
    t.ok(await page.evaluate(() => decodeURIComponent(location.hash).endsWith("/inst/机械动力整合包/console")), "409 时留在详情页");
    t.eq(t.mock.state.taskList.filter(x => x.kind === "core").length, 0, "409 时没有建任务");

    for (const [patch, why] of [
      [{ core: "other" }, "核心为「其他」，MineDeck 无法得知从何处下载，不能重新安装"],
      [{ core: "velocity", build: "" }, "未记录该服务器的构建号，无法按原样重新安装"],
    ]) {
      await t.state({ inst: { name: "群组代理", ...patch } });
      page = await t.open(instUrl("群组代理", "console"));
      await page.waitForSelector(".in-head");
      await rcOpenMore(page);
      t.eq(await rcItem(page), { dis: "true", tip: why }, `停着也灰着：${why}`);
      await page.click(RC_ITEM, { force: true });
      await t.until(() => page.evaluate(w => document.querySelector(".k-tip.is-on")?.textContent === w, why), "点了弹出后端给的原因：" + why);
      t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "不能装时点了不弹确认框");
    }
    t.eq(t.errors.filter(e => !/409 \(Conflict\)/.test(e)), [], "除预期的 409 外没有别的页面报错");
    t.allowErrors = true;
  },

  "重新安装核心：代理端的确认框不把 latest 或空白当成原构建号": async t => {
    for (const [core, mc, build, label] of [
      ["velocity", "3.4.0", "latest", "Velocity 3.4.0"],
      ["waterfall", "1.21", " LATEST ", "Waterfall 1.21"],
      ["velocity", "3.4.0", "  ", "Velocity 3.4.0"],
    ]) {
      await t.state({ inst: { name: "群组代理", core, mc, build, reinstallWhy: "" } });
      const page = await t.open(instUrl("群组代理", "console"));
      await page.waitForSelector(".in-head");
      await rcOpenMore(page);
      await page.click(RC_ITEM);
      await page.waitForSelector("#dialogs .k-dlg");
      t.eq((await rcDialog(page)).ps[0], ["in-rc-p", "将重新下载 " + label + "，替换核心文件。"], "只显示已经确定的版本");
      await page.click('#dialogs [data-key="cancel"]');
    }
  },

  "重新安装核心：代理端的 Java 不够时确认框写明从几换成几、重装完换上；够用的（含低于默认的）不提也不换": async t => {
    const listed = page => page.evaluate(() => fetch("/api/instances").then(r => r.json()).then(j => j.data.find(x => x.name === "群组代理")));
    const askReinstall = async patch => {
      await t.state({ inst: { name: "群组代理", ...patch } });
      const page = await t.open(instUrl("群组代理", "console"));
      await page.waitForSelector(".in-head");
      await rcOpenMore(page);
      await page.click(RC_ITEM);
      await page.waitForSelector("#dialogs .k-dlg");
      return page;
    };
    const finish = async page => {
      await page.click('#dialogs [data-key="ok"]');
      await t.until(async () => (await page.textContent("#t-title").catch(() => "")) === "核心已重新安装", "任务跑完", 10000);
      return t.mock.state.taskList.filter(x => x.kind === "core").pop().log.join("\n");
    };

    // 旧版给 Velocity 4 配了 21
    let page = await askReinstall({ mc: "4.3.2-SNAPSHOT", build: "59", javaMajor: 21 });
    const dlg = await rcDialog(page);
    t.eq(dlg.ps, [
      ["in-rc-p", "将重新下载 Velocity 4.3.2-SNAPSHOT（构建 59），替换核心文件。"],
      ["in-rc-p", "当前的 Java 21 低于该版本的要求，将一并更换为 Java 25。"],
      ["in-rc-p is-dim", "插件、配置和其他启动设置不变；安装失败时保留原有核心。"],
    ], "会换 Java 时写明从几换成几，不再说启动设置全都不变");
    let log = await finish(page);
    t.ok(log.includes("这个版本需要 Java 25 或更高，已从 Java 21 换成 Java 25"), "任务日志说换了：" + log);
    let i = await listed(page);
    t.eq([i.javaMajor, i.javaPath, "reinstallJava" in i], [25, "D:\\MineDeck\\runtimes\\java-25\\bin\\java.exe", false], "重装完配的就是 Java 25，再重装不用换");

    // 3.4.0 只要求 17：自己配的 17 低于默认的 21，但够用
    page = await askReinstall({ mc: "3.4.0", build: "450", javaMajor: 17 });
    t.eq((await rcDialog(page)).ps.slice(1), [["in-rc-p is-dim", "插件、配置和启动设置不变；安装失败时保留原有核心。"]], "够用的不提 Java");
    log = await finish(page);
    t.ok(log.includes("继续使用这台服务器现在的 Java 17") && !log.includes("换成"), "任务日志说接着用：" + log);
    i = await listed(page);
    t.eq(i.javaMajor, 17, "够用的 Java 原样留着");

    // 仿真的新建同真后端：Velocity 4 配 25，3.x 照旧 21
    const made = await page.evaluate(async () => {
      for (const [name, mc] of [["新代理4", "4.3.2-SNAPSHOT"], ["新代理3", "3.4.0-SNAPSHOT"]]) {
        await fetch("/api/instances", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name, core: "velocity", mc, build: "59", xmxMb: 1024 }) });
      }
      const all = (await fetch("/api/instances").then(r => r.json())).data;
      return ["新代理4", "新代理3"].map(n => all.find(x => x.name === n)).map(x => x && [x.javaMajor, x.javaPath.includes(`java-${x.javaMajor}\\`)]);
    });
    t.eq(made, [[25, true], [21, true]], "新建的代理端按版本配 Java");
  },

  "重新安装核心：控制台横幅核心坏了给「重新安装核心」，开着时灰着点了弹原因，停着点了弹同一个确认框并去任务页": async t => {
    await t.state({
      stage4: {
        diag: {
          "机械动力整合包": {
            findings: [{
              rule: "core-broken",
              severity: "error",
              title: "核心文件缺失或已损坏",
              summary: "找不到启动文件 libraries\\net\\minecraftforge\\forge\\1.20.1-47.3.0\\win_args.txt，核心可能没有装完整，或文件已被删除",
              fixes: ["重新安装核心：只重新下载核心、重新运行安装器，存档、模组与配置保持不变", "若文件是被杀毒软件删除的，请先将服务器文件夹加入它的排除项，再重新安装"],
              evidence: ["Error: could not open `libraries\\net\\minecraftforge\\forge\\1.20.1-47.3.0\\win_args.txt'"],
              coreBroken: true,
            }],
            crashed: true,
            lines: 3,
          },
        },
      },
      status: { "机械动力整合包": "running" },
    });
    const page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-dg .in-dgr");
    t.eq(await page.textContent(".in-dgt b"), "核心文件缺失或已损坏", "横幅结论");
    t.eq((await page.textContent(".in-dgr")).trim(), "重新安装核心", "横幅上一颗「重新安装核心」");
    t.eq(await page.locator(".in-dgj:not(.in-dgr)").count(), 0, "没有 javaBroken 时不出「重新下载 Java」");
    t.eq(await page.getAttribute(".in-dgr", "aria-disabled"), "true", "开着时灰着");
    await page.click(".in-dgr", { force: true });
    await t.until(() => page.evaluate(() => document.querySelector(".k-tip.is-on")?.textContent === "需先停止服务器"), "开着时点了弹原因");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "开着时点了不弹确认框");

    await t.state({ status: { "机械动力整合包": "stopped" } });
    await t.until(async () => (await page.locator(".in-dgr").count()) === 1 && (await page.getAttribute(".in-dgr", "aria-disabled")) === null,
      "停了以后横幅上的键不再灰", 8000);
    await page.click(".in-dgr");
    await page.waitForSelector("#dialogs .k-dlg");
    const dlg = await rcDialog(page);
    t.eq(dlg.title, "重新安装「机械动力整合包」的核心？", "同「···」里那一项的确认框");
    t.eq(dlg.ps[0], ["in-rc-p", "将重新下载 Forge 1.20.1-47.3.0，重新运行官方安装器，替换核心文件与依赖库。"], "确认框正文同菜单那一项");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => page.evaluate(() => location.hash === "#/task/task-core-1"), "确认以后去任务页");
  },

  "重新安装核心：先处理 Java 草稿，按保存或放弃后的设置确认，取消不发请求": async t => {
    const name = "群组代理";
    for (const choice of ["cancel", "discard", "save"]) {
      await t.state({ inst: { name, javaMajor: 11, javaPath: "" } });
      const page = await t.open(instUrl(name, "settings/jvm"));
      await page.click(".st-java");
      await page.click('.st-jit[data-jkey="portable:21"]');
      await rcOpenMore(page);
      await page.click(RC_ITEM);
      await page.waitForSelector("#dialogs .k-dlg-title");
      t.eq(await page.textContent("#dialogs .k-dlg-title"), "有未保存的修改", "确认前先决定要使用的 Java");
      await page.click(`#dialogs [data-key="${choice}"]`);
      if (choice === "cancel") {
        await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });
        t.ok(await page.isVisible(".k-sbar-save"), "取消时草稿还在");
      } else {
        await page.waitForSelector("#dialogs .in-rc-p");
        const text = await page.textContent("#dialogs .k-dlg-body:has(.in-rc-p)");
        t.eq(text.includes("当前的 Java 11 低于该版本的要求，将一并更换为 Java 21"), choice === "discard", "只有放弃修改后才需要更换 Java");
        t.eq(text.includes("插件、配置和启动设置不变"), choice === "save", "保存以后不再提示更换 Java");
        await page.click('#dialogs .k-dlg:has(.in-rc-p) [data-key="cancel"]');
      }
      t.eq(t.mock.state.lastJava?.major, choice === "save" ? 21 : undefined, "只按选择保存");
      t.ok(!t.mock.state.stage4?.coreRe?.last, "未确认重装前不发请求");
    }
  },

  "重新安装核心：设置子页有没保存的修改时，确认以后先问「有未保存的修改」，存好或丢掉才发请求（取消不发、留在设置页）": async t => {
    const props = [{ key: "pvp", value: "true" }, { key: "max-players", value: "20" }];
    await t.state({ stage4: { active: true, props: { "机械动力整合包": props, "生存服 · 朋友": props } }, status: { "生存服 · 朋友": "stopped" } });
    const leaveTitle = async page => page.evaluate(() => document.querySelector("#dialogs .k-dlg-title")?.textContent || "");
    for (const [name, choice, taskId] of [["机械动力整合包", "save", "task-core-1"], ["生存服 · 朋友", "discard", "task-core-2"]]) {
      const page = await t.open(instUrl(name, "settings/raw"));
      await page.waitForSelector(".rw-row");
      const pvp = page.locator('.rw-row[data-k="pvp"]');
      await pvp.locator('.k-seg-opt[data-value="false"]').click();
      t.ok(await pvp.evaluate(el => el.classList.contains("is-mod")), `${name}：改了一项还没保存`);
      const before = t.mock.state.lastPropsPut;

      // 先点取消：不发请求，留在设置页，修改还在
      await rcOpenMore(page);
      await page.click(RC_ITEM);
      await page.waitForSelector("#dialogs .k-dlg");
      await page.click('#dialogs [data-key="ok"]');
      await t.until(async () => (await leaveTitle(page)) === "有未保存的修改", `${name}：确认重装以后先问有未保存的修改`);
      t.eq((t.mock.state.stage4.coreRe || {}).last?.inst === name, false, `${name}：问的时候还没发重装请求（后台还没占上维护的位）`);
      await page.click('#dialogs [data-key="cancel"]');
      await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, `${name}：点取消关掉`);
      t.eq((t.mock.state.stage4.coreRe || {}).last?.inst === name, false, `${name}：点取消不发重装请求`);
      t.ok(await page.evaluate(n => decodeURIComponent(location.hash).endsWith(`/inst/${n}/settings/raw`), name), `${name}：点取消留在设置页`);
      t.ok(await pvp.evaluate(el => el.classList.contains("is-mod")), `${name}：点取消修改还在`);

      // 再来一次，选「保存」或「不保存」：处理完草稿才发请求，然后去任务页
      await rcOpenMore(page);
      await page.click(RC_ITEM);
      await page.waitForSelector("#dialogs .k-dlg");
      await page.click('#dialogs [data-key="ok"]');
      await t.until(async () => (await leaveTitle(page)) === "有未保存的修改", `${name}：再确认一次又先问`);
      await page.click(`#dialogs [data-key="${choice}"]`);
      await t.until(() => page.evaluate(id => location.hash === "#/task/" + id, taskId), `${name}：选「${choice === "save" ? "保存" : "不保存"}」以后发请求并去任务页`);
      t.eq(t.mock.state.stage4.coreRe.last, { inst: name, taskId }, `${name}：发了重装请求`);
      if (choice === "save") {
        const put = t.mock.state.lastPropsPut || {};
        t.ok(put.inst === name && (put.pairs || []).some(p => p.key === "pvp" && p.value === "false"), `${name}：改的那一项先存上了`);
      } else {
        t.eq(t.mock.state.lastPropsPut, before, `${name}：不保存时不发保存请求`);
      }
    }
    // 存好以后顺手刷新页头、紧接着离开这一页：刷新离开就算了，不冒没人接的 PageLeft（跑完统一查页面报错）
  },

  "页头 MCDR 提示显示、点关闭走单独的接口记下，刷新或重进不再出现": async t => {
    const mcdrInfo = {
      where: "parent",
      workingDirectory: "server",
      handler: "bukkit_handler",
      plugins: 2,
      hasPermission: true,
      note: "上一级文件夹是 MCDReforged（MCDR）根目录，working_directory 指向这里。MineDeck 直接启动游戏核心，不会启动 MCDR，!! 插件不会加载；只看 permission.yml 的默认权限档，不读名单、不修改，也不接入 !! 指令。",
    };
    await t.state({ inst: { name: "机械动力整合包", mcdr: mcdrInfo } });
    const page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-ntc");
    t.ok((await page.textContent(".in-ntc")).includes("有 MCDR 配置，直接启动不会加载 !! 插件"), "页头应显示 MCDR 提示胶囊");

    // 展开提示浮层核对完整说明与插件计数
    await page.click(".in-ntc .in-ntc-t");
    await page.waitForSelector(".in-ntp");
    const full = await page.textContent(".in-ntp");
    t.ok(full.includes("只看 permission.yml 的默认权限档") && full.includes("认得出 2 个 MCDR 插件文件"), "展开浮层应展示完整 MCDR 说明与插件数：" + full);

    // 点关闭按钮：发 DELETE /api/instances/{name}/mcdr-notice（instance.mcdrnotice.dismiss），提示消失；不再借保存运行参数的接口
    const xmxBefore = t.mock.state.instances.find(x => x.name === "机械动力整合包").xmxMb;
    await page.click('.in-ntp button[aria-label="关闭 MCDR 提示"]');
    await t.until(async () => (await page.locator(".in-ntc").count()) === 0, "点关闭后页头 MCDR 提示应消失");
    t.eq(t.mock.state.mcdrDismissed, ["机械动力整合包"], "关闭应调一次 DELETE .../mcdr-notice");
    t.eq(t.mock.state.instances.find(x => x.name === "机械动力整合包").xmxMb, xmxBefore, "关闭提示不该动运行参数");

    // 验证列表接口仍保留 mcdr 且持久化了 mcdrNoticeDismissed: true
    const listed = await page.evaluate(() => fetch("/api/instances", { headers: { "X-Token": "mock" } })
      .then(r => r.json()).then(j => j.data.find(x => x.name === "机械动力整合包")));
    t.ok(listed && listed.mcdr && listed.mcdrNoticeDismissed === true, "列表应保留 mcdr 并持久化 mcdrNoticeDismissed: true");

    // 刷新页面不再出现
    await page.reload();
    await page.waitForSelector(".in-head .in-nm");
    t.eq(await page.locator(".in-ntc").count(), 0, "刷新后已关闭的 MCDR 提示不应再出现");

    // 切走再重进详情页不再出现
    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".hm-grid, .hm-empty, .hm-page");
    await page.evaluate(h => { location.hash = h; }, instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-head .in-nm");
    t.eq(await page.locator(".in-ntc").count(), 0, "离开再重进详情页后 MCDR 提示不应再出现");
  },

  "页头 MCDR 提示：直接点胶囊上的 × 也走单独的接口": async t => {
    await t.state({ inst: { name: "机械动力整合包", mcdr: { where: "self", workingDirectory: ".", handler: "forge_handler", note: "这是 MCDReforged（MCDR）工作目录。" } } });
    const page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-ntc .in-rb");
    t.eq(await page.getAttribute(".in-ntc .in-rb", "aria-label"), "关闭 MCDR 提示", "胶囊上 × 的读屏名");
    await page.click(".in-ntc .in-rb");
    await t.until(async () => (t.mock.state.mcdrDismissed || []).length === 1, "点 × 应调一次 DELETE .../mcdr-notice");
    await t.until(async () => !((await page.textContent(".in-head")) || "").includes("有 MCDR 配置"), "点 × 以后页头不再有 MCDR 提示");
  },

  "PR #43 M5b：Linux 远程管理员控制台排错横幅「重新下载 Java」不灰且可点击修复，Windows 局域网仍置灰": async t => {
    const diagPayload = {
      "机械动力整合包": {
        findings: [
          {
            rule: "java-broken",
            severity: "error",
            title: "便携 Java 17 无法启动",
            summary: "缺少 bin/server/jvm.dll",
            fixes: ["点击右侧「重新下载 Java 17」自动修复便携运行时"],
            javaBroken: { major: 17 },
          },
        ],
        crashed: true,
        lines: 4,
      },
    };

    // 1. Linux 远程管理员（local: false, headless: true -> canManage: true）：按钮不灰且点击可修复
    await t.state({
      platform: "linux",
      headless: true,
      local: false,
      inst: { name: "机械动力整合包", lastStartError: "Java 17 无法启动" },
      stage4: { diag: diagPayload },
    });
    const page = await t.open(instUrl("机械动力整合包", "console"));
    await page.waitForSelector(".in-dg .in-dgj");
    const btn = page.locator(".in-dg .in-dgj");
    t.eq(await btn.getAttribute("aria-disabled"), null, "Linux 远程管理员下「重新下载 Java 17」不应置灰");
    t.eq(await page.locator('.in-ctb button[aria-label="打开日志文件夹"]').count(), 0, "Linux 上不出打开日志文件夹的键（作者 12-16 定）");
    await btn.click();
    await t.until(async () => (await page.locator(".in-dg").count()) === 0, "点击重新下载 Java 17 后横幅应完成关闭");
    await t.until(
      async () => (await page.textContent(".in-out")).includes("[MineDeck] Java 17 已重新下载并通过检查，现可启动服务器"),
      "终端应追加 Java 17 重下完成提示行",
    );

    // 2. Windows 局域网非管理员（local: false, headless: false -> canManage: false）：按钮保持置灰
    await t.state({
      platform: "windows",
      headless: false,
      local: false,
      inst: { name: "机械动力整合包", lastStartError: "Java 17 无法启动" },
      stage4: { diag: diagPayload },
    });
    const lanPage = await t.open(instUrl("机械动力整合包", "console"));
    await lanPage.waitForSelector(".in-dg .in-dgj");
    const lanBtn = lanPage.locator(".in-dg .in-dgj");
    t.eq(await lanBtn.getAttribute("aria-disabled"), "true", "Windows 局域网非管理员下「重新下载 Java 17」应保持置灰");
    const disStyle = await lanPage.evaluate(() => {
      const el = document.querySelector(".in-dg .in-dgj");
      const dg = document.querySelector(".in-dg");
      const probe = document.createElement("span");
      probe.style.background = "var(--term-field)";
      dg.appendChild(probe);
      try {
        const cs = getComputedStyle(el);
        return {
          cursor: cs.cursor,
          opacity: parseFloat(cs.opacity),
          bg: cs.backgroundColor,
          wantBg: getComputedStyle(probe).backgroundColor,
        };
      } finally {
        probe.remove();
      }
    });
    t.eq(disStyle.cursor, "not-allowed", "灰着时鼠标指针应为禁用态");
    t.ok(disStyle.opacity < 1, `灰着时透明度应小于 1（实际 ${disStyle.opacity}）`);
    t.eq(disStyle.bg, disStyle.wantBg, "灰着时底色应换为次要底而非强调色");
    await lanBtn.click({ force: true });
    await lanPage.waitForSelector(".k-tip.is-on");
    t.ok(
      (await lanPage.textContent(".k-tip")).includes("重新下载 Java 仅支持在运行 MineDeck 的电脑上操作"),
      "灰着时点击仍应弹出不可操作原因",
    );
    t.ok(!(await lanBtn.evaluate(el => el.classList.contains("is-busy"))), "灰着时点击不应进入下载中状态");
    t.eq(await lanPage.locator(".in-dg").count(), 1, "灰着时点击后横幅应保持显示");
  },
  "控制台的过滤框：输入法组字时按 Esc 不清空，上屏以后按一次才清空": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl("生存服 · 朋友", "console"));
    const qIn = page.locator(".in-cs .k-field-in");
    await qIn.fill("玩家");
    // 组字期间的按键带着 isComposing；有的浏览器在头尾两个按键上只有 keyCode 229。这时的 Esc 是取消候选字
    for (const init of [{ isComposing: true }, { keyCode: 229 }]) {
      await qIn.evaluate((el, o) => el.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true, ...o })), init);
      t.eq(await qIn.inputValue(), "玩家", `组字时的 Esc 留给输入法（${Object.keys(init)[0]}）`);
    }
    await qIn.press("Escape");
    t.eq(await qIn.inputValue(), "", "没有组字时按一次 Esc 清空");
  },
};

// ---- 重新安装核心（B5-34）用例共用 ----
const RC_ITEM = '#menus .k-menu-it:has-text("重新安装核心…")';

async function rcOpenMore(page) {
  await page.click('.in-tools .in-rb[aria-label="更多操作"]');
  await page.waitForSelector("#menus .k-menu");
}

async function rcItem(page) {
  return page.$eval(RC_ITEM, el => ({ dis: el.getAttribute("aria-disabled"), tip: el.getAttribute("data-tip") }));
}

async function rcDialog(page) {
  return page.evaluate(() => {
    const d = document.querySelector("#dialogs .k-dlg");
    const ps = [...d.querySelectorAll(".k-dlg-body .in-rc-p")];
    return {
      title: d.querySelector(".k-dlg-title").textContent,
      ps: ps.map(p => [p.className, p.textContent]),
      colors: ps.map(p => getComputedStyle(p).color),
      mono: d.querySelector(".k-dlg-body .k-mono")?.textContent,
      btns: [...d.querySelectorAll(".k-dlg-acts .k-btn")].map(b => b.textContent.trim()),
    };
  });
}
