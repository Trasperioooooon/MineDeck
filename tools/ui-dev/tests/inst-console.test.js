// 服务器详情页壳层、共用弹窗与控制台页测试（阶段 4 第 6 步，B4-04）。
"use strict";

const instUrl = (name, tail = "") => `#/inst/${encodeURIComponent(name)}${tail ? "/" + tail : ""}`;

module.exports = {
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
      ["gameai", "/ext/gameai"],
    ]) {
      await page.evaluate(h => { location.hash = h; }, instUrl("生存服 · 朋友", from));
      await t.until(() => page.evaluate(w => location.hash.endsWith(w), want), `${from} 应转向 ${want}`);
    }

    // 原版服没有 addons，访问 /addons 应静默回退到 console
    await page.evaluate(h => { location.hash = h; }, instUrl("原版快照测试", "addons"));
    await t.until(() => page.evaluate(() => location.hash.endsWith("/console")), "原版服访问 addons 回退 console");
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
    await page.waitForTimeout(80);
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

    // Velocity 代理端：隐藏 players / world / ext；设置仅启动与内存（单子页不展开）
    await page.evaluate(h => { location.hash = h; }, instUrl("群组代理", "settings/jvm"));
    await t.until(async () => (await page.textContent(".in-nm")) === "群组代理", "切到代理端");
    const proxyTabs = await tabsOfPage();
    t.eq(proxyTabs.map(([id]) => id), ["console", "net", "addons", "tasks", "settings"], "代理端仅保留 5 个标签");
    t.eq(await page.locator(".in-snav .in-sub").count(), 0, "代理端设置单子页不展开");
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
    t.ok(src && src.includes("/icon?v=") && src.includes("token="), "详情页头图标地址应携带版本参数与本机鉴权 token：" + src);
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
      const nodes = document.querySelectorAll(".in-out .in-ln");
      return nodes.length === 50000 && nodes[nodes.length - 1].textContent.includes("line-50000");
    }), "5 万行日志应全部渲染到位", 30000);
    const elapsed = Date.now() - t0;
    t.ok(elapsed < 30000, `5 万行回放耗时过长：${elapsed}ms`);

    // 开着过滤：只有匹配行可见，且再推一条新匹配行时照样贴底（三.11）
    await page.fill(".in-cs .k-field-in", "BOSS_ALERT");
    await t.until(async () => page.evaluate(() => {
      const visible = [...document.querySelectorAll(".in-out .in-ln")].filter(el => !el.hidden);
      return visible.length === 11 && visible.every(el => el.textContent.includes("BOSS_ALERT"));
    }), "过滤后应只显示匹配的 11 行", 10000);

    await t.state({
      stage4: {
        consolePush: { "生存服 · 朋友": "[12:01:00 INFO]: BOSS_ALERT tail-live-hit" },
      },
    });
    await t.until(async () => page.evaluate(() => {
      const visible = [...document.querySelectorAll(".in-out .in-ln")].filter(el => !el.hidden);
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
};
