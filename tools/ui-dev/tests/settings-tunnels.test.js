// 设置 -> 内网穿透页（按官方公开文档独立重写，B5-01 ~ B5-05）：
// 平台账户（OpenFrp 授权 / 樱花访问密钥 / 自建 frps 及离开前未保存拦）、OpenFrp 声明、
// 全部隧道（筛选片、已绑定跳转、未绑定就地改名、绑定与撤销、启停与日志、连平台删除与未连接仅删本地、读错重试、局域网只读）。
"use strict";

module.exports = {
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
};
