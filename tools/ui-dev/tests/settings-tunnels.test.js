// 设置 -> 内网穿透页（按官方公开文档独立重写，B5-01 ~ B5-05）：
// 平台账户（OpenFrp 授权 / 樱花访问密钥 / 自建 frps 及离开前未保存拦）、OpenFrp 声明、
// 全部隧道（筛选片、已绑定跳转、未绑定就地改名、绑定与撤销、启停与日志、连平台删除与未连接仅删本地、读错重试、局域网只读）。
"use strict";

module.exports = {
  "樱花穿透的去官网复制链接可用键盘聚焦，回车只交给宿主一次": async t => {
    await t.state({ accounts: { reset: true, natfrp: { state: "none" } } });
    const page = await t.open("#/settings/tunnels", { host: true });
    await page.focus('[data-acc="natfrp"] .stn-kin');
    t.eq(await page.$eval('[data-a="getkey"]', el => getComputedStyle(el).textDecorationLine), "none", "仍仅在悬停时显示下划线");
    // macOS WebKit 用 Option+Tab 将链接纳入键盘导航。
    const prev = process.platform === "darwin" && process.env.PW_ENGINE === "webkit" ? "Alt+Shift+Tab" : "Shift+Tab";
    await page.keyboard.press(prev);
    t.eq(await page.evaluate(() => document.activeElement.dataset.a), "getkey", "密钥框前一项是官网链接");
    const href = await page.getAttribute('[data-a="getkey"]', "href");
    t.ok(href?.startsWith("https://"), "保留官网地址");
    await page.keyboard.press("Enter");
    t.eq(await page.evaluate(() => window.__host.filter(x => x.startsWith("hostOpenURL "))), ["hostOpenURL " + href], "没有重复打开");
  },

  "平台隧道意外退出隐藏旧地址和复制键，正常停止保留上次地址": async t => {
    const tunnels = ["openfrp", "natfrp"].flatMap(provider => ["failed", "stopped"].map(state => ({
      id: provider + state, provider, name: provider + state, publicAddr: "old.example:30001",
      running: false, online: false, localPort: 25565, lastError: state === "failed" ? "frpc 意外退出" : "",
    })));
    await t.state({ tunnels });
    const page = await t.open("#/settings/tunnels");
    for (const { id, lastError, publicAddr } of tunnels) {
      const addr = page.locator('.stn-row[data-t="' + id + '"] .stn-ra');
      t.eq([(await addr.textContent()).includes(publicAddr), await addr.locator(".stn-tag").count(), await addr.locator("button").count()],
        lastError ? [false, 0, 0] : [true, 1, 1], id);
    }
  },

  ...Object.fromEntries(["空", "较短", "中途断线"].map(mode => [
    "隧道日志回放" + mode + "后，实时输出和再次重连使用正确的滚动位置",
    async t => {
      await t.state({ tunnels: [{ id: "log", provider: "openfrp", name: "测试隧道", localPort: 25565 }] });
      const page = await t.open("#/settings/tunnels");
      // 保留原生连接，向同一个流补发仿真后端没有的分批回放和实时事件。
      await page.evaluate(() => {
        window.EventSource = class extends EventSource {
          constructor(url) {
            super(url);
            if (url.includes("/tunnels/log/console")) window.logStream = this;
          }
        };
        window.pushLines = count => {
          for (let i = 0; i < count; i++)
            logStream.dispatchEvent(new MessageEvent("message", { data: JSON.stringify("日志 " + i) }));
        };
      });
      await page.click('.stn-row[data-t="log"] [data-a="log"]');
      await page.waitForFunction(() => window.logStream && document.querySelector(".stn-log")?.textContent.includes("start proxy success"));
      const log = page.locator(".stn-log");
      await log.evaluate((el, mode) => {
        pushLines(80);
        el.scrollTop = 90;
        logStream.dispatchEvent(new Event("open"));
        if (mode !== "空") pushLines(2);
        if (mode === "中途断线") {
          logStream.dispatchEvent(new Event("error"));
          logStream.dispatchEvent(new Event("open"));
          pushLines(80);
        }
      }, mode);
      if (mode === "中途断线") {
        t.eq(await log.evaluate(el => el.scrollTop), 90, "回放中断后仍能回到原来的位置");
      } else {
        await page.waitForTimeout(300);
        await page.evaluate(() => pushLines(80));
        t.ok(await log.evaluate(el => el.scrollHeight - el.clientHeight - el.scrollTop < 2), "后续实时日志自动跟到底部");
      }
    },
  ])),

  "隧道日志重连按整份历史替换，保留相同的行和阅读位置，空历史清屏": async t => {
    await t.state({ tunnels: [{ id: "log", provider: "openfrp", name: "测试隧道", localPort: 25565 }] });
    const page = await t.open("#/settings/tunnels");
    const calls = [];
    await page.route("**/api/tunnels/log/console", route => { calls.push(route); });
    const log = page.locator(".stn-log"), rows = log.locator(":scope > div");
    const send = async lines => {
      await t.until(() => calls.length, "收到新的日志连接");
      await calls.shift().fulfill({
        contentType: "text/event-stream",
        body: "retry: 100\n\n" + lines.map(s => "data: " + JSON.stringify(s) + "\n\n").join(""),
      });
    };
    await page.click('.stn-row[data-t="log"] [data-a="log"]');
    const old = Array.from({ length: 80 }, (_, i) => "记录 " + i);
    await send(old);
    await t.until(async () => await rows.count() === old.length, "初始历史");
    await log.evaluate(el => { el.scrollTop = 90; });
    const next = [...old.slice(1), "重复", "重复", "重连后"];
    await send(next);
    await t.until(async () => (await rows.last().textContent()) === "重连后", "第二份历史");
    t.eq(await rows.allTextContents(), next, "服务端重发的整段历史只有一份");
    t.eq(await log.evaluate(el => el.scrollTop), 90, "暂停滚动后不跳到底部");
    await send([]);
    await t.until(async () => await rows.count() === 0 && await page.isVisible(".stn-le"), "空回放恢复空态");
    await page.keyboard.press("Escape");
    await page.waitForSelector(".stn-log", { state: "detached" });
  },

  "自建 frps 独立服务端的 IPv6 地址使用方括号，连接失败后隐藏旧地址": async t => {
    const custom = { provider: "custom", serverAddr: "2001:db8::1", serverPort: 7000, remotePort: 30001,
      localPort: 25565, running: false, online: false, boundInstance: "", purpose: "game" };
    await t.state({ tunnels: [
      { ...custom, id: "idle", name: "独立" },
      { ...custom, id: "failed", name: "失败", lastError: "start error: port unavailable", publicAddr: "old.example:30001" },
    ] });
    const page = await t.open("#/settings/tunnels");
    const row = id => page.locator(`.stn-row[data-t="${id}"]`);
    t.ok((await row("idle").textContent()).includes("[2001:db8::1]:30001"), "独立隧道展示实际公网端口");
    t.ok(!(await row("failed").textContent()).includes(":30001"), "不显示已失效的缓存地址或服务端地址");
  },

  "平台账户：OpenFrp 声明与浏览器授权、樱花密钥与原值流量、自建 frps 校验/清除令牌/离开前拦": async t => {
    await t.state({
      accounts: {
        reset: true,
        openfrp: { state: "none", authResult: "ok", authDelay: 200 },
        natfrp: { state: "none" },
      },
      stage5: { frpsAddr: "", frpsPort: 0, frpsToken: "" },
    });
    const page = await t.open("#/settings/tunnels", { host: true, theme: "dark" });
    await page.waitForSelector(".stn");

    // OpenFrp OPENAPI 显眼注明
    const attrText = await page.textContent(".stn-attr");
    t.ok(attrText.includes("OpenFrp OPENAPI") && attrText.includes("此项目由社区开发"), "应显眼注明 OpenFrp OPENAPI 与社区免责声明");

    // 1. OpenFrp 浏览器授权 -> 轮询连上 -> 显示 tunnelsOnPlatform「已用 2 / 5 条」
    await page.click('[data-acc="openfrp"] [data-a="auth"]');
    await t.until(() => page.evaluate(() => {
      const c = document.querySelector('[data-acc="openfrp"]');
      return c && c.textContent.includes("已连接") && c.textContent.includes("已用 2 / 5 条");
    }), "OpenFrp 授权完成后应展示账户概览与平台隧道数（tunnelsOnPlatform）");

    // 2. 樱花穿透：空提交标红晃动，填密钥连接成功 -> 原值流量（不编造 GiB）+「已用 2 / 4 条」
    await page.click('[data-acc="natfrp"] [data-a="skconnect"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector('[data-acc="natfrp"] [data-kmsg]')?.textContent.includes("请粘贴访问密钥")), "空密钥提交应就地报红");
    await page.fill('[data-acc="natfrp"] .stn-kin', "mock-sakura-key-123456");
    await page.click('[data-acc="natfrp"] [data-a="skconnect"]');
    await t.until(() => page.evaluate(() => {
      const c = document.querySelector('[data-acc="natfrp"]');
      return c && c.textContent.includes("已连接") && c.textContent.includes("已用 2 / 4 条");
    }), "樱花穿透连接后应展示账户概览与平台隧道数");
    const nfText = await page.textContent('[data-acc="natfrp"]');
    t.ok(!nfText.includes("GiB"), "樱花穿透流量未标单位，不得编造 GiB：" + nfText);
    t.ok(nfText.includes("5,368,709,120"), "樱花穿透流量应原值展示：" + nfText);

    // 断开樱花穿透确认框
    await page.click('[data-acc="natfrp"] [data-a="disc"]');
    await page.waitForSelector('.k-dlg [data-key="ok"]');
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => document.querySelector('[data-acc="natfrp"]')?.textContent.includes("未连接")), "断开后应回到未连接");

    // 3. 自建 frps：填错端口就地标红、保存生效、清除令牌、未保存切分类触发离开前拦
    await page.fill('[data-acc="frps"] input[aria-label="frps 地址"]', "frp.example.com");
    await page.fill('[data-acc="frps"] input[aria-label="frps 端口"]', "99999");
    await page.click('[data-acc="frps"] [data-a="fsave"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector('[data-acc="frps"] [data-fmsg]')?.textContent.includes("1～65535")), "非法端口应就地提示");

    await page.fill('[data-acc="frps"] input[aria-label="frps 端口"]', "7000");
    await page.fill('[data-acc="frps"] input[aria-label="frps 认证令牌"]', "secret-tok");
    await page.click('[data-acc="frps"] [data-a="fsave"]');
    await t.until(() => page.evaluate(() => {
      const clearBtn = document.querySelector('[data-acc="frps"] [data-a="tclear"]');
      return clearBtn && !clearBtn.hidden;
    }), "保存令牌后应出现清除令牌图标按钮");

    // 清除令牌确认 -> 发送 frpsTokenClear: true
    let putBody = null;
    await page.route("**/api/config", r => {
      if (r.request().method() === "PUT") putBody = JSON.parse(r.request().postData() || "{}");
      return r.continue();
    });
    await page.click('[data-acc="frps"] [data-a="tclear"]');
    await page.waitForSelector('.k-dlg [data-key="ok"]');
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(() => putBody && putBody.frpsTokenClear === true, "清除令牌应发送 frpsTokenClear: true");
    await t.until(() => page.evaluate(() => document.querySelector('[data-acc="frps"] [data-a="tclear"]')?.hidden === true), "清除后垃圾桶图标应隐藏");
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 修改后未保存切换设置分类 -> 触发路由统一离开前拦
    await page.fill('[data-acc="frps"] input[aria-label="frps 地址"]', "frp2.example.com");
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    const dlgTitle = await page.textContent(".k-mask:not(.is-leave) .k-dlg-title");
    t.ok(dlgTitle.includes("未保存"), "有未保存的自建 frps 修改时切分类应弹窗提醒：" + dlgTitle);
    // 点「不保存」放行
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="discard"]');
    await page.waitForSelector(".sa");
    t.eq(await page.evaluate(() => location.hash), "#/settings/appearance", "放弃修改后应切到外观页");
  },

  "全部隧道：筛选片、就地改名查重（B5-03）、绑定与撤销（B5-01）、日志覆层、连平台删除与未连仅删本地（B5-05）": async t => {
    await t.state({
      accounts: {
        reset: true,
        openfrp: { state: "connected" },
        natfrp: { state: "none" },
      },
      tunnels: [
        { id: "t1", name: "朋友联机", provider: "openfrp", proxyId: "203117", nodeName: "宿迁电信", running: true, online: true, boundInstance: "生存服 · 朋友", autoStart: true, publicAddr: "cn-sq-ct-1.openfrp.top:23456", purpose: "game", hasCredential: true },
        { id: "t2", name: "old_openfrp", provider: "openfrp", proxyId: "203150", nodeName: "镇江多线", running: false, boundInstance: "", autoStart: false, publicAddr: "cn-zj-bgp-1.openfrp.top:34567", purpose: "game", hasCredential: true },
        { id: "t3", name: "sakura_free", provider: "natfrp", proxyId: "700001", nodeName: "浙江移动PLUS1", running: false, boundInstance: "", autoStart: false, publicAddr: "frp-node5.natfrp.cloud:40001", purpose: "game", hasCredential: true },
      ],
    });
    const page = await t.open("#/settings/tunnels", { theme: "dark" });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 3), "应渲染 3 条隧道");

    // 平台筛选片：只看樱花 -> 再点取消回到全部
    await page.click('.stn-f[data-pf="natfrp"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 1), "筛樱花应只剩 1 条");
    await page.click('.stn-f[data-pf="natfrp"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 3), "再次点击同一平台应回到全部 3 条");

    // 未绑定隧道就地改名：与 t1 重名拦下，合法名提交保存
    await page.click('.stn-row[data-t="t3"] .stn-rn[data-a="ren"]');
    await page.waitForSelector('.stn-row[data-t="t3"] .stn-ri');
    await page.fill('.stn-row[data-t="t3"] .stn-ri', "朋友联机");
    await page.press('.stn-row[data-t="t3"] .stn-ri', "Enter");
    await t.until(() => page.evaluate(() => document.querySelector('.stn-row[data-t="t3"] .stn-r2')?.textContent.includes("已存在同名隧道")), "重名应就地报错");
    await page.fill('.stn-row[data-t="t3"] .stn-ri', "sakura_renamed");
    await page.press('.stn-row[data-t="t3"] .stn-ri', "Enter");
    await t.until(() => page.evaluate(() => document.querySelector('.stn-row[data-t="t3"] .stn-rn')?.textContent === "sakura_renamed"), "改名成功后应更新名称");

    // 绑定到服务器：已绑游戏隧道的「生存服 · 朋友」应置灰，选「机械动力整合包」立即生效并出「撤销」提示
    await page.click('.stn-row[data-t="t3"] [data-a="bind"]');
    await page.waitForSelector(".k-menu");
    const menuCheck = await page.evaluate(() => {
      const items = [...document.querySelectorAll(".k-menu-it")];
      const taken = items.find(b => b.textContent.includes("生存服 · 朋友"));
      const free = items.find(b => b.textContent.includes("机械动力整合包"));
      return { takenDis: taken?.getAttribute("aria-disabled"), freeDis: free?.getAttribute("aria-disabled") };
    });
    t.eq(menuCheck.takenDis, "true", "已有游戏隧道的服务器应置灰");
    t.ok(!menuCheck.freeDis, "空闲服务器可选");

    await page.click('.k-menu-it:has-text("机械动力整合包")');
    await t.until(() => page.evaluate(() => document.querySelector('.stn-row[data-t="t3"]')?.classList.contains("is-go")), "绑定后该行应变为已绑定可跳转行");
    await page.waitForSelector('.k-toast button:has-text("撤销")');
    // 点撤销 -> 恢复未绑定
    await page.click('.k-toast button:has-text("撤销")');
    await t.until(() => page.evaluate(() => !document.querySelector('.stn-row[data-t="t3"]')?.classList.contains("is-go")), "点撤销后应恢复未绑定状态");

    // 日志整栏覆层（SSE /api/tunnels/{id}/console）+ Esc 关闭
    await page.click('.stn-row[data-t="t3"] [data-a="log"]');
    await page.waitForSelector(".stn-lg");
    await t.until(() => page.evaluate(() => document.querySelector(".stn-log")?.textContent.includes("start proxy success")), "日志覆层应接收 SSE frpc 输出");
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector(".stn-lg")), "按 Esc 应关闭日志回到列表");

    // B5-05 删除未连账户的樱花隧道：无开关、有未连接说明、调 DELETE /api/tunnels/t3
    let delUrl1 = "";
    await page.route("**/api/tunnels/**", r => {
      if (r.request().method() === "DELETE") delUrl1 = new URL(r.request().url()).pathname;
      return r.continue();
    });
    await page.click('.stn-row[data-t="t3"] [data-a="del"]');
    await page.waitForSelector(".k-dlg");
    const delDlg1 = await page.evaluate(() => ({
      hasSwitch: !!document.querySelector('.k-dlg [role="switch"]'),
      body: document.querySelector(".k-dlg-body")?.textContent || "",
    }));
    t.eq(delDlg1.hasSwitch, false, "樱花账户未连接时不应显示同时删除平台开关");
    t.ok(delDlg1.body.includes("账户未连接") && delDlg1.body.includes("仅移除本地"), "应显示未连接仅删本地说明");
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(() => delUrl1 === "/api/tunnels/t3", "未连接账户应只删本地记录");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 2), "删除后应剩 2 条");

    // B5-05 删除已连账户的 OpenFrp 隧道：默认开开关 -> 调 DELETE /api/tunnels/t2/with-platform 且刷新平台用量
    let delUrl2 = "";
    await page.route("**/api/tunnels/**", r => {
      if (r.request().method() === "DELETE") delUrl2 = new URL(r.request().url()).pathname;
      return r.continue();
    });
    await page.click('.stn-row[data-t="t2"] [data-a="del"]');
    await page.waitForSelector('.k-dlg [role="switch"]');
    t.eq(await page.getAttribute('.k-dlg [role="switch"]', "aria-checked"), "true", "同时删除平台隧道开关应默认开启");
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(() => delUrl2 === "/api/tunnels/t2/with-platform", "开关开启时应调用 /with-platform");
    await t.until(() => page.evaluate(() => document.querySelector('[data-acc="openfrp"]')?.textContent.includes("已用 1 / 5 条")), "连平台删除后应刷新平台用量变为 1 / 5");

    // 已绑定行指向对应服务器联机页，点击触发路由跳转（阶段 4 合入前按 fallback 离开设置页）
    t.eq(
      await page.getAttribute('.stn-row[data-t="t1"]', "data-href"),
      "#/inst/" + encodeURIComponent("生存服 · 朋友") + "/net",
      "已绑定行应指向对应服务器的联机页路由",
    );
    await page.click('.stn-row[data-t="t1"]');
    await t.until(() => page.evaluate(() => location.hash !== "#/settings/tunnels"), "点击已绑定行应触发路由跳转离开设置页");
  },

  "读错重试与局域网只读：列表加载失败可重试恢复，局域网不拉平台概览": async t => {
    t.allowErrors = true;
    await t.state({
      local: false,
      accounts: { reset: true, openfrp: { state: "connected" }, natfrp: { state: "none" } },
      tunnelsLoadFail: "locked",
    });
    let overviewCalled = false;
    const page = await t.open("#/settings/tunnels", { theme: "dark" });
    await page.route("**/api/accounts/*/overview*", r => {
      overviewCalled = true;
      return r.continue();
    });
    await page.waitForSelector(".stn-err");

    t.ok((await page.textContent('[data-acc="openfrp"]')).includes("局域网访问时仅可查看连接状态"), "局域网下已连接账户应仅展示连接状态提示");
    t.eq(overviewCalled, false, "局域网下不应请求账户概览接口");
    t.eq(await page.evaluate(() => document.querySelector(".stn-fs")?.hidden), true, "读错时应隐藏平台筛选片");

    // 恢复 tunnels.json 并点重试
    await t.state({ tunnelsLoadFail: "" });
    await page.click('.stn-err [data-a="retry"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length >= 1), "点击重试后应恢复隧道列表");
    const unexpected = t.errors.filter(e => !e.includes("503"));
    t.eq(unexpected, [], "除预期 503 外不应有其他页面错误");
  },

  "复审整改：按钮与地址不含 null、frpc 路径用 base、连接中不冲掉改名框、切分类撤销有效、启停与授权防连点、读错自动重试": async t => {
    // 1) 无 null + frpc 路径用后端 base + OpenFrp 浏览器授权防连点
    await t.state({
      accounts: {
        reset: true,
        openfrp: { state: "none", authResult: "ok", authDelay: 300 },
        natfrp: { state: "none" },
      },
      stage5: { base: "E:\\Games\\MD", frpsAddr: "", frpsPort: 0, frpsToken: "" },
      tunnels: [
        { id: "t1", name: "conn_ing", provider: "openfrp", proxyId: "101", nodeName: "节点A", running: true, online: false, boundInstance: "", autoStart: false, publicAddr: "a.openfrp.top:11111", purpose: "game", hasCredential: true },
        { id: "t2", name: "idle_one", provider: "custom", serverAddr: "frp.test", serverPort: 7000, remotePort: 25565, localPort: 25565, running: false, online: false, boundInstance: "", autoStart: false, publicAddr: "frp.test:25565", purpose: "game", hasCredential: true },
        { id: "t3", name: "start_me", provider: "openfrp", proxyId: "103", nodeName: "节点B", running: false, online: false, boundInstance: "", autoStart: false, publicAddr: "", purpose: "game", hasCredential: true },
      ],
    });
    const page = await t.open("#/settings/tunnels", { theme: "dark", setup: ctx => ctx.clock.install() });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length === 3), "应渲染 3 条隧道");

    // 断言按钮文字和地址格不含 null
    const btnAndAddr = await page.evaluate(() => ({
      saveTxt: document.querySelector('[data-acc="frps"] [data-a="fsave"]')?.textContent.trim(),
      addrs: [...document.querySelectorAll(".stn-ra")].map(el => el.textContent),
      frpcTip: document.querySelector(".stn-frpc")?.dataset.tip || "",
      frpcLabel: document.querySelector(".stn-frpc span")?.textContent || "",
    }));
    t.eq(btnAndAddr.saveTxt, "保存", "自建 frps 保存按钮文本应恰好为「保存」");
    t.ok(btnAndAddr.addrs.every(s => !s.includes("null")), "隧道地址格不应出现 null：" + JSON.stringify(btnAndAddr.addrs));
    t.ok(btnAndAddr.frpcTip.includes("E:\\Games\\MD\\runtimes\\frpc\\natfrp"), "樱花 frpc 提示应使用后端 base：" + btnAndAddr.frpcTip);
    // 樱花的 frpc 改成自动下载：卡片上不再叫人首次手动放置，提示里不再教人自己起文件名
    t.ok(btnAndAddr.frpcLabel.includes("自动下载") && !btnAndAddr.frpcLabel.includes("手动")
      && btnAndAddr.frpcTip.includes("自动下载") && !btnAndAddr.frpcTip.includes("命名为"), "樱花 frpc 应说自动下载：" + btnAndAddr.frpcLabel + " / " + btnAndAddr.frpcTip);
    // 文件被安全软件删掉以后：加排除项、重新启动隧道就会重新下载，不叫人去翻保护历史记录
    t.ok(btnAndAddr.frpcTip.includes("若文件无故消失，多为安全软件误拦截。在「设置 → 存储位置」加入 Windows 安全中心排除项后重新启动隧道，会自动重新下载。"), "樱花 frpc 文件消失时的说明：" + btnAndAddr.frpcTip);

    // OpenFrp 浏览器授权防连点
    let authCalls = 0, auth;
    await page.route("**/api/accounts/openfrp/authorize", r => {
      if (++authCalls === 1) { auth = r; return; }
      return r.continue();
    });
    await page.click('[data-acc="openfrp"] [data-a="auth"]');
    await t.until(() => !!auth, "浏览器授权请求已发出");
    await page.click('[data-acc="openfrp"] [data-a="auth"]', { force: true });
    await Promise.all([page.waitForResponse("**/api/accounts/openfrp/authorize"), auth.continue()]);
    await t.until(() => page.evaluate(() => document.querySelector('[data-acc="openfrp"]')?.textContent.includes("授权中")), "点击授权后应进入授权中");
    t.eq(authCalls, 1, "连点浏览器授权只应发起 1 次请求");
    await page.unroute("**/api/accounts/openfrp/authorize");

    // 2) 连接中每秒轮询不冲掉另一行的改名框，且不提交半截改名
    let putT2 = 0;
    await page.route("**/api/tunnels/t2", r => {
      if (r.request().method() === "PUT") putT2++;
      return r.continue();
    });
    await page.click('.stn-row[data-t="t2"] .stn-rn[data-a="ren"]');
    await page.waitForSelector('.stn-row[data-t="t2"] .stn-ri');
    await page.fill('.stn-row[data-t="t2"] .stn-ri', "half");
    for (let i = 0; i < 2; i++) {
      const [response] = await Promise.all([page.waitForResponse("**/api/tunnels"), page.clock.fastForward(1000)]);
      await response.finished();
      await page.evaluate(() => new Promise(requestAnimationFrame));
    }
    const stillEditing = await page.evaluate(() => {
      const inp = document.querySelector('.stn-row[data-t="t2"] .stn-ri');
      return { exists: !!inp, val: inp ? inp.value : "" };
    });
    t.eq(stillEditing, { exists: true, val: "half" }, "连接中轮询数秒后改名框与输入值应完整保留");
    t.eq(putT2, 0, "轮询期间后端不应收到半截改名 PUT");
    await page.press('.stn-row[data-t="t2"] .stn-ri', "Escape");
    await t.until(() => page.evaluate(() => !document.querySelector('.stn-row[data-t="t2"] .stn-ri')), "Esc 应退出改名");
    await page.unroute("**/api/tunnels/t2");

    // 3) 启停隧道防连点 + 点下立刻显示「连接中」
    let startCalls = 0, start;
    await page.route("**/api/tunnels/t3/start", r => {
      if (++startCalls === 1) { start = r; return; }
      return r.continue();
    });
    await page.click('.stn-row[data-t="t3"] [data-a="run"]');
    // 点下后立即看到「连接中」（300ms 内）
    await t.until(() => page.evaluate(() => document.querySelector('.stn-row[data-t="t3"] .stn-pill')?.textContent.trim() === "连接中"), "点击启动后应立即显示「连接中」", 400);
    await t.until(() => !!start, "启动请求已发出");
    await page.click('.stn-row[data-t="t3"] [data-a="run"]', { force: true });
    await Promise.all([page.waitForResponse("**/api/tunnels/t3/start"), start.continue()]);
    t.eq(startCalls, 1, "启动隧道请求途中连点两下只应发 1 次请求");
    await page.unroute("**/api/tunnels/t3/start");

    // 4) 绑定隧道后切到别的设置分类再点「撤销」，后端应撤销成功
    await page.click('.stn-row[data-t="t2"] [data-a="bind"]');
    await page.waitForSelector(".k-menu");
    await page.click('.k-menu-it:has-text("机械动力整合包")');
    await page.waitForSelector('.k-toast button:has-text("撤销")');
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".sa");
    await page.click('.k-toast button:has-text("撤销")');
    await t.until(async () => {
      const t2 = t.mock.state.tunnels.find(x => x.id === "t2");
      return t2 && !t2.boundInstance;
    }, "切分类后点击撤销应把后端 boundInstance 还原为空");
  },

  "读错后自动重试：故障恢复无需手动点重试也能自动刷出隧道列表": async t => {
    t.allowErrors = true;
    await t.state({ tunnelsLoadFail: "locked" });
    const page = await t.open("#/settings/tunnels", { theme: "dark", setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".stn-err");
    await t.state({ tunnelsLoadFail: "" });
    await page.clock.fastForward(5000);
    await t.until(() => page.evaluate(() => document.querySelectorAll(".stn-row").length >= 1), "读错态恢复后应在自动轮询中刷出列表", 7000);
    const unexpected = t.errors.filter(e => !e.includes("503"));
    t.eq(unexpected, [], "除预期 503 外不应有其他页面报错");
  },

  "内网穿透设置·Linux 无界面版最上面有「公网地址」一格：占位字、保存只带 publicHost、成功后程序信息跟着刷新": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-pub");

    // 占位字：页面开在 127.0.0.1（回环）上取不到地址，给示例
    t.eq(await page.getAttribute('.stn-pub input[aria-label="公网地址"]', "placeholder"), "如 mc.example.com 或 203.0.113.10", "占位字给示例");
    t.ok((await page.textContent(".stn-pub-note")).includes("玩家直连本服务器时使用的地址"), "说明文字在");
    // 这一格在最上面（平台账户卡之前）
    t.eq(await page.evaluate(() => {
      const pub = document.querySelector(".stn-pub"), acc = document.querySelector(".stn-acc");
      return !!(pub && acc && (pub.compareDocumentPosition(acc) & Node.DOCUMENT_POSITION_FOLLOWING));
    }), true, "「公网地址」一格应在最上面");

    // 保存：只带 publicHost 这一项
    let putBody = null;
    await page.route("**/api/config", r => {
      if (r.request().method() === "PUT") putBody = JSON.parse(r.request().postData() || "{}");
      return r.continue();
    });
    await page.fill('.stn-pub input[aria-label="公网地址"]', "mc.example.com");
    await page.click('.stn-pub [data-a="pubsave"]');
    await t.until(() => putBody !== null, "应发出 PUT /api/config");
    t.eq(putBody, { publicHost: "mc.example.com" }, "只带 publicHost 这一项");
    await t.until(() => t.mock.state.config.publicHost === "mc.example.com", "应存进配置");

    // 成功后 appInfo 刷新了，输入框回到已保存状态
    await t.until(() => page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      return !!(appInfo.value && appInfo.value.config && appInfo.value.config.publicHost === "mc.example.com");
    }), "appInfo 应刷新成新的 publicHost");
    t.eq(await page.inputValue('.stn-pub input[aria-label="公网地址"]'), "mc.example.com", "输入框显示存好的值");
  },

  "内网穿透设置·公网地址填带端口的被后端拒时就地报错，草稿留着": async t => {
    t.allowErrors = true; // 400 会在控制台记一条
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-pub");
    await page.fill('.stn-pub input[aria-label="公网地址"]', "mc.example.com:25565");
    await page.click('.stn-pub [data-a="pubsave"]');
    await t.until(() => page.evaluate(() => {
      const msg = document.querySelector(".stn-pub [data-fmsg]");
      return !!(msg && msg.textContent.includes("公网地址仅可填写域名或 IP"));
    }), "后端 400 应就地报错");
    t.ok(await page.evaluate(() => document.querySelector(".stn-pub .stn-iw").classList.contains("is-bad")), "输入框应标红");
    t.eq(t.mock.state.config.publicHost, "", "没存进去");
    t.eq(await page.inputValue('.stn-pub input[aria-label="公网地址"]'), "mc.example.com:25565", "草稿留着");
  },

  "内网穿透设置·公网地址保存途中马上回首页：写入真正成功以后共用的程序信息才刷新，首页复制的是新地址": async t => {
    // Codex 12-19 复审两轮：原来离开页面时当场就去刷程序信息，可能早于写入、取回旧地址，首页又不重取 /api/app
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn-pub");
    let saving;
    await page.route("**/api/config", r => {
      if (r.request().method() === "PUT" && !saving) { saving = r; return; }
      return r.continue();
    });
    await page.fill('.stn-pub input[aria-label="公网地址"]', "mc.example.com");
    await page.click('.stn-pub [data-a="pubsave"]');
    await t.until(() => !!saving, "保存请求已发出");
    await page.evaluate(() => { location.hash = "#/"; }); // 不等保存回来就走
    await page.waitForSelector(".hm-hd");
    t.eq(t.mock.state.config.publicHost, "", "首页挂载时后端尚未写入");
    await saving.continue();
    await t.until(() => page.evaluate(() => {
      const b = document.querySelector('.hm-lc[data-inst="机械动力整合包"] .hm-act-copy');
      return !!(b && b.dataset.tip === "复制公网联机地址 mc.example.com:25566");
    }), "写入成功后首页卡片应换成公网地址", 8000);
    t.eq(t.mock.state.config.publicHost, "mc.example.com", "确实存进去了");
  },

  "内网穿透设置·Windows 版没有「公网地址」一格": async t => {
    const page = await t.open("#/settings/tunnels");
    await page.waitForSelector(".stn");
    await t.until(() => page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      return !!appInfo.value;
    }), "appInfo 应加载完成");
    t.eq(await page.locator(".stn-pub").count(), 0, "Windows 不出这一格");
    t.eq(await page.locator('input[aria-label="公网地址"]').count(), 0, "也没有这个输入框");
  },

  "已绑定的隧道行：焦点在行里的「复制」上按回车、空格是复制，不跳去联机页；焦点在行上按回车才跳": async t => {
    const page = await t.open("#/settings/tunnels", { theme: "dark" });
    await page.waitForSelector('.stn-row.is-go [data-a="copy"]');
    await page.evaluate(() => {
      window.__copied = [];
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async txt => { window.__copied.push(txt); } } });
    });
    const addr = await page.evaluate(() => document.querySelector(".stn-row.is-go .stn-ad").textContent);

    await page.focus('.stn-row.is-go [data-a="copy"]');
    await page.keyboard.press("Enter");
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "「复制」上按回车应复制地址");
    await page.keyboard.press(" ");
    await t.until(() => page.evaluate(() => window.__copied.length === 2), "「复制」上按空格应复制地址");
    t.eq(await page.evaluate(() => [window.__copied[0], location.hash]), [addr, "#/settings/tunnels"], "复制的是这一行的地址，页面没有跳走");

    await page.focus(".stn-row.is-go");
    await page.keyboard.press("Enter");
    await page.waitForFunction(() => location.hash.endsWith("/net"));
  },

  "已绑定的隧道也能看日志：点「日志」和键盘回车都打开日志，不跳联机页，关掉以后焦点回到原处": async t => {
    const base = { provider: "natfrp", localPort: 25565, publicAddr: "", online: false, lastError: "登录樱花穿透节点失败：login to server failed: server said 原因" };
    await t.state({ tunnels: [
      { ...base, id: "exited", name: "已退出", boundInstance: "生存服 · 朋友", running: false },
      { ...base, id: "retrying", name: "重试中", boundInstance: "机械动力整合包", running: true },
      { ...base, id: "voice", name: "语音", boundInstance: "生存服 · 朋友", purpose: "voice", running: false, lastError: "" },
    ] });
    const page = await t.open("#/settings/tunnels");
    await page.waitForSelector('.stn-row[data-t="voice"]');
    for (const id of ["exited", "retrying", "voice"]) {
      const btn = page.locator(`.stn-row.is-go[data-t="${id}"] [data-a="log"]`);
      if (id === "retrying") { await btn.focus(); await page.keyboard.press("Enter"); } else await btn.click();
      await page.waitForSelector(`.stn-lg[data-lg="${id}"]`);
      await page.waitForFunction(() => document.querySelector(".stn-log")?.textContent.includes("start proxy success"));
      t.eq(await page.evaluate(() => location.hash), "#/settings/tunnels", "看日志不离开这一页");
      await page.keyboard.press("Escape");
      await page.waitForSelector(".stn-lg", { state: "detached" });
      t.eq(await page.evaluate(() => [document.activeElement.dataset.a, document.activeElement.closest(".stn-row")?.dataset.t]), ["log", id], "焦点回到这一行的「日志」");
    }
    await page.click('.stn-row[data-t="exited"] .stn-rm');
    await page.waitForFunction(() => location.hash.endsWith("/net"));
  },

  // 现有「隧道日志回放中途断线后…」在同一个任务里先后派发 error 和 open，100 毫秒的收尾计时器来不及到点，
  // 去掉 onError: cancelSettle 也能通过。真实的重连至少隔 3 秒，所以断开和重连之间要隔开。
  "隧道日志回放中途断线，隔一会儿才重连，仍回到原来的阅读位置": async t => {
    await t.state({ tunnels: [{ id: "log", provider: "openfrp", name: "测试隧道", localPort: 25565 }] });
    const page = await t.open("#/settings/tunnels");
    await page.evaluate(() => {
      window.EventSource = class extends EventSource {
        constructor(url) { super(url); if (url.includes("/tunnels/log/console")) window.logStream = this; }
      };
      window.pushLines = n => { for (let i = 0; i < n; i++) logStream.dispatchEvent(new MessageEvent("message", { data: JSON.stringify("日志 " + i) })); };
    });
    await page.click('.stn-row[data-t="log"] [data-a="log"]');
    await page.waitForFunction(() => window.logStream && document.querySelector(".stn-log")?.textContent.includes("start proxy success"));
    const log = page.locator(".stn-log");
    await log.evaluate(el => { pushLines(80); el.scrollTop = 90; logStream.dispatchEvent(new Event("open")); pushLines(2); logStream.dispatchEvent(new Event("error")); });
    await page.waitForTimeout(300);
    await log.evaluate(() => { logStream.dispatchEvent(new Event("open")); pushLines(80); });
    t.eq(await log.evaluate(el => el.scrollTop), 90, "回放中断、隔一会儿重连后仍能回到原来的位置");
  },
};
