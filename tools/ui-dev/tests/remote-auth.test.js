// PR #43 远程访问安全与 Linux 无界面交互测试：
// 覆盖：会话登录与 X-CSRF-Token、退出当前登录、拒绝 ?token=、远程访问设置（横幅/弱密码/在线设备踢下线/登录记录与已读/12字符72字节/currentPassword）、
// Linux headless 模式（命令行接入卡/回环分口/首页安全提醒胶囊/关于页隐藏托盘+退出二次验证/交接包下载）。
"use strict";

module.exports = {
  "会话登录、X-CSRF-Token 写请求、退出当前登录与拒绝 ?token= 查询参数": async t => {
    t.allowErrors = true;
    await t.state({
      requireLogin: true,
      local: false,
      listenLan: true,
      lanActive: true,
      lanSet: true,
      lanPassword: "remote-pass-123",
    });

    // 后端应坚决拒绝 ?token= 查询参数认证
    const qTokRes = await fetch(t.url("/api/app?token=mock"));
    t.eq(qTokRes.status, 401, "带 ?token= 的 /api/* 请求必须被拒绝");

    const cfgHeaders = [];
    const page = await t.open("#/settings/remote", {
      token: null,
      theme: "dark",
      setup: async ctx => {
        ctx.on("request", req => {
          const u = new URL(req.url());
          if (u.pathname === "/api/config" && req.method() === "PUT") {
            cfgHeaders.push(req.headers()["x-csrf-token"] || "");
          }
        });
      },
    });

    // 1. 弹出登录框 -> 输入正确密码登录
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.fill('.k-dlg input[type="password"]', "remote-pass-123");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".sr");
    await page.waitForSelector(".sr-out");

    // 2. 缺少或伪造 X-CSRF-Token 时后端拦截写请求，前端正常请求携带正确 csrfToken
    const badCsrf = await page.evaluate(async () => {
      const r = await fetch("/api/config", {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": "wrong-csrf" },
        body: JSON.stringify({ updateChannel: "latest" }),
      });
      return r.status;
    });
    t.eq(badCsrf, 403, "会话模式下无效 X-CSRF-Token 的写请求应返回 403");

    cfgHeaders.length = 0;
    await page.fill(".sr-cur-in input", "remote-pass-123");
    await page.fill(".sr-in input", "next-strong-pw-99");
    await page.click('[data-sr-act="save"]');
    await t.until(() => cfgHeaders.length >= 1, "修改密码后应发送带 X-CSRF-Token 的 PUT /api/config");
    t.eq(cfgHeaders[0], "csrf-mock-cur", "写请求应自动携带登录拿到的 csrfToken");

    // 3. 退出当前登录 -> 确认框 -> 回到登录框态
    await page.click(".sr-out");
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    t.ok((await page.textContent(".k-dlg-title")).includes("退出当前登录"), "点击退出当前登录应先弹确认框");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector('.k-dlg input[autocomplete="current-password"]');

    const unexpected = t.errors.filter(e => !e.includes("401") && !e.includes("403"));
    t.eq(unexpected, [], "除预期的 401/403 鉴权演示日志外不应有其他报错");
  },

  "远程管理页：HTTPS/明文横幅、弱密码提醒、在线设备踢下线、登录记录与全部已读、12字符规则与 currentPassword 校验": async t => {
    t.allowErrors = true;
    const now = Date.now();
    const isoAgo = sec => new Date(now - sec * 1000).toISOString();
    await t.state({
      requireLogin: true,
      local: false,
      listenLan: true,
      lanActive: true,
      lanSet: true,
      https: false,
      listenMode: "lan",
      lanPassword: "old-strong-pass-1",
      weakPassword: true,
      unseenAuthAlerts: 2,
      authAudit: [
        { id: 1, event: "login_success", ts: isoAgo(120), ip: "100.64.2.18", device: "Edge", detail: "新网络正常登录（不计为异常警报）" },
        { id: 2, event: "ban_triggered", ts: isoAgo(300), ip: "203.0.113.45", device: "bot", detail: "连续多次密码错误，已临时封禁" },
        { id: 3, event: "login_failed", ts: isoAgo(360), ip: "203.0.113.45", device: "bot", detail: "访问密码校验未通过" },
      ],
    });

    // GET /api/auth/audit?markSeen=1 在有 Token 时也必须保持只读
    const readOnlyAudit = await fetch(t.url("/api/auth/audit?markSeen=1"), {
      headers: { "X-Token": "mock" },
    }).then(r => r.json());
    t.eq(readOnlyAudit.data.unseenAlerts, 2, "GET /api/auth/audit?markSeen=1 不得清空未读告警计数");

    let seenPosts = 0;
    let getMarkSeenCalls = 0;
    const page = await t.open("#/settings/remote", {
      token: null,
      theme: "dark",
      setup: async ctx => {
        ctx.on("request", req => {
          const u = new URL(req.url());
          if (u.pathname === "/api/auth/audit/seen" && req.method() === "POST") seenPosts++;
          if (u.pathname === "/api/auth/audit" && u.searchParams.get("markSeen")) getMarkSeenCalls++;
        });
      },
    });
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.fill('.k-dlg input[type="password"]', "old-strong-pass-1");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".sr.has-auth .sr-sec");

    // 1. 无原生滚动条、使用自定义细滚动条 .k-scroll，文案不把服务器称作实例
    const scrollState = await page.evaluate(() => {
      const sr = document.querySelector(".sr");
      const cols = [...document.querySelectorAll(".sr-col")];
      return {
        hasNativeColOverflow: cols.some(c => getComputedStyle(c).overflowY === "auto" || getComputedStyle(c).overflowY === "scroll"),
        kScrollCount: document.querySelectorAll(".sr-lw > .k-scroll").length,
        hasWeakWord: (sr?.textContent || "").includes("实例"),
      };
    });
    t.eq(scrollState, { hasNativeColOverflow: false, kScrollCount: 2, hasWeakWord: false }, "远程管理页应使用 .k-scroll 细滚动条、禁止原生滚动条和「实例」误称");

    // 2. 明文局域网横幅 & 弱密码横幅 & 密码提示口径
    const banners = await page.$$eval(".sr-banners .sr-sec-note:not([hidden])", els => els.map(e => e.textContent.trim()));
    t.ok(banners.some(x => x.includes("当前为局域网明文访问")), "局域网 HTTP 应显示明文安全提示：" + banners.join(" | "));
    t.ok(banners.some(x => x.includes("当前访问密码较弱")), "弱密码时应显示强密码提醒：" + banners.join(" | "));
    t.ok((await page.getAttribute(".sr-in input", "placeholder")).includes("至少 12 个字符"), "密码占位文案应写「至少 12 个字符，最长 72 字节」");

    // 3. 在线设备：当前设备标记 + 「踢下线」+ 「登录 … · 活跃 …」；点击踢下线移除目标设备
    const sessTxt = await page.textContent('[data-sr-sec="sessions"]');
    t.ok(sessTxt.includes("当前设备") && sessTxt.includes("踢下线") && sessTxt.includes("登录 ") && sessTxt.includes(" · 活跃 "), "在线设备区应标出当前设备、踢下线和登录/活跃时间：" + sessTxt);
    await page.click('[data-sr-sec="sessions"] button.k-btn-sm:has-text("踢下线")');
    await t.until(() => page.evaluate(() => !(document.querySelector('[data-sr-sec="sessions"]')?.textContent || "").includes("Safari（iOS）")), "踢下线后该移动设备会话应从在线设备列表消失");

    // 4. 最近登录记录：「新网络正常登录」不高亮为异常告警，点击「全部已读」走 POST /api/auth/audit/seen
    const normalLoginWarn = await page.evaluate(() => {
      const evs = [...document.querySelectorAll(".sr-aud-ev")];
      const okEv = evs.find(e => e.textContent === "登录成功");
      const banEv = evs.find(e => e.textContent === "触发封禁");
      return { okWarn: !!okEv?.classList.contains("is-warn"), banWarn: !!banEv?.classList.contains("is-warn") };
    });
    t.eq(normalLoginWarn, { okWarn: false, banWarn: true }, "正常新网络登录不应标为异常，触发封禁应标为警告色");
    await page.click('button.k-btn-sm:has-text("全部已读")');
    await t.until(() => seenPosts === 1 && (t.mock.state.unseenAuthAlerts === 0), "点击全部已读应调用 POST /api/auth/audit/seen 并清零计数");
    t.eq(getMarkSeenCalls, 0, "前端不得再请求带 ?markSeen=1 的 GET /api/auth/audit");

    // 5. 12 字符校验与 currentPassword 校验
    await page.fill(".sr-in input", "short-pw1");
    await page.click('[data-sr-act="save"]');
    await t.until(() => page.evaluate(() => (document.querySelector(".sr-msg")?.textContent || "").includes("12 个字符")), "少于 12 字符应在密码框就地提示");

    await page.fill(".sr-cur-in input", "wrong-cur-pw");
    await page.fill(".sr-in input", "brand-new-strong-pw1");
    await page.click('[data-sr-act="save"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sr-cur-in")?.classList.contains("is-bad")), "currentPassword 错误应在当前密码框标红报错");

    await page.fill(".sr-cur-in input", "old-strong-pass-1");
    await page.click('[data-sr-act="save"]');
    await t.until(async () => !(await t.state()).weakPassword && (await page.evaluate(() => document.querySelector(".sr-in input")?.value === "")), "验证 currentPassword 通过后应保存新密码并清除弱密码状态");

    // 6. 切换公网 HTTPS 态 & 拨关开关校验 currentPassword
    await t.state({ https: true, listenMode: "public" });
    await page.reload();
    await page.waitForSelector(".sr-banners");
    await t.until(() => page.evaluate(() => (document.querySelector(".sr-banners")?.textContent || "").includes("已启用公网 HTTPS 加密访问")), "公网 HTTPS 下应显示绿色加密提示");

    await page.fill(".sr-cur-in input", "brand-new-strong-pw1");
    await page.click('.sr-tg-row [role="switch"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector('.sr-tg-row [role="switch"]')?.getAttribute("aria-checked") === "false"), "携带正确 currentPassword 应成功关闭远程管理");

    const unexpected = t.errors.filter(e => !e.includes("401") && !e.includes("403") && !e.includes("400"));
    t.eq(unexpected, [], "除预期的鉴权/校验响应外不应有其他控制台报错");
  },

  "Linux 无界面（headless: true）：服务端接入卡、首页安全提醒胶囊、关于页隐藏托盘与退出二次密码、交接包下载": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux",
      headless: true,
      listenMode: "public",
      https: true,
      tlsActive: true,
      listenLan: true,
      lanActive: true,
      lanSet: true,
      localPort: 27334,
      trustedProxies: ["127.0.0.1"],
      local: false,
      requireLogin: true,
      lanPassword: "linux-strong-pass1",
      weakPassword: true,
      unseenAuthAlerts: 2,
      taskList: [
        {
          id: "t-exp-linux",
          title: "导出交接包 生存服 · 朋友",
          kind: "transfer-out",
          inst: "生存服 · 朋友",
          steps: [{ name: "打包交接包", status: "done" }],
          label: "",
          done: 0,
          total: 0,
          ended: true,
          error: "",
          warnings: [],
          log: ["交接包已生成"],
          result: "survival.mdpack",
          canCancel: false,
          canRetry: false,
        },
      ],
    });

    // 1. 首页登录并验证「安全提醒」胶囊（异常登录提醒 + 弱密码提醒）
    let seenCalls = 0;
    const page = await t.open("#/", {
      token: null,
      theme: "dark",
      setup: async ctx => {
        ctx.on("request", req => {
          const u = new URL(req.url());
          if (u.pathname === "/api/auth/audit/seen" && req.method() === "POST") seenCalls++;
        });
      },
    });
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.fill('.k-dlg input[type="password"]', "linux-strong-pass1");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".hm-ntc");

    await page.click(".hm-ntc");
    await page.waitForSelector(".hm-ncol-auth");
    const authPanelTxt = await page.textContent(".hm-ncol-auth");
    t.ok(authPanelTxt.includes("近期有 2 条异常登录安全提醒") && authPanelTxt.includes("可前往「设置 → 手机远程管理」查看登录记录"), "安全提醒栏应展示异常登录条目：" + authPanelTxt);
    t.ok(authPanelTxt.includes("当前远程访问密码较弱") && authPanelTxt.includes("修改为 12 位以上强密码"), "安全提醒栏应展示弱密码提醒条目：" + authPanelTxt);

    // 点「查看」跳转至远程管理设置页并标为已读
    await page.click('.hm-ncol-auth .hm-nrow[data-auth-kind="alert"] .hm-nbtn.is-go');
    await page.waitForSelector(".sr [data-sr-cli]");
    t.eq(seenCalls, 1, "点击异常登录「查看」后应标记告警已读并跳入设置页");

    // 2. 远程访问页验证 Linux 服务端接入配置卡 + 回环分口 + 无「实例」字样
    const cliInfo = await page.evaluate(() => ({
      cli: document.querySelector("[data-sr-cli]")?.textContent || "",
      subnote: document.querySelector(".sr-subnote")?.textContent || "",
      fw: document.querySelector(".sr-fw")?.textContent || "",
      body: document.querySelector(".sr")?.textContent || "",
    }));
    t.ok(cliInfo.cli.includes("服务端接入配置") && cliInfo.cli.includes("由命令行管理") && cliInfo.cli.includes("公网 HTTPS") && cliInfo.cli.includes("由反向代理终止 TLS") && cliInfo.cli.includes("127.0.0.1") && cliInfo.cli.includes("minedeck setup / minedeck config"), "Linux 无界面应完整展示命令行配置卡：" + cliInfo.cli);
    t.ok(cliInfo.subnote.includes("127.0.0.1:27334"), "有 localPort 时应展示回环维护分口提示：" + cliInfo.subnote);
    t.ok(cliInfo.fw.includes("放行端口说明") && cliInfo.fw.includes("公网 HTTPS 模式请放行端口"), "Linux 无界面应显示放行端口说明：" + cliInfo.fw);
    t.ok(!cliInfo.body.includes("实例"), "远程访问页不得出现「实例」称呼");

    // 3. 任务页导出完成 -> 下载交接包按钮 + 真实下载响应（无需 ?token=）
    await page.goto(t.url("/next/#/task/t-exp-linux"));
    await page.waitForSelector("#t-dl-transfer");
    t.eq((await page.textContent("#t-dl-transfer")).trim(), "下载交接包", "导出交接包完成时左侧主辅按钮应为「下载交接包」");
    t.eq(await page.getAttribute("#t-dl-transfer", "data-tip"), "将已导出的 .mdpack 交接包下载到当前设备", "下载交接包悬停文案应与草图一致");
    const dlCheck = await page.evaluate(async () => {
      const r = await fetch("/api/transfer/download/t-exp-linux");
      const buf = new Uint8Array(await r.arrayBuffer());
      return { status: r.status, sig: String.fromCharCode(buf[0] || 0, buf[1] || 0) };
    });
    t.eq(dlCheck, { status: 200, sig: "PK" }, "会话登录后下载交接包接口应直接凭 Cookie 返回 zip 内容");

    // 验证本机 #token= 登录后凭 amh_local_media_<port> 也能无 ?token= 下载交接包
    await t.state({ requireLogin: true, local: true });
    const localTokenRes = await fetch(t.url("/api/app"), { headers: { "X-Token": "mock" } });
    const setCookie = localTokenRes.headers.get("set-cookie") || "";
    t.ok(setCookie.includes(`amh_local_media_${t.mock.port}=mock-media`), "带 X-Token 请求应种下按端口隔离的 amh_local_media_<port> Cookie：" + setCookie);
    const cookieDl = await fetch(t.url("/api/transfer/download/t-exp-linux"), {
      headers: { Cookie: `amh_local_media_${t.mock.port}=mock-media` },
    });
    t.eq(cookieDl.status, 200, "凭 amh_local_media_<port> 应能免 ?token= 下载交接包");

    // 4. 设置 -> 关于与其他：无界面文案 + 隐藏启动与托盘 + 退出后台服务校验 currentPassword
    await t.state({ requireLogin: true, local: false });
    await page.goto(t.url("/next/#/settings/about"));
    await page.waitForSelector(".sab");
    const aboutInfo = await page.evaluate(() => ({
      tag: document.querySelector(".sab-tag")?.textContent || "",
      startupHidden: document.querySelector('.sab-grp[aria-label="启动与托盘"]')?.hidden,
      quitTip: document.querySelector('[data-sab="quit"]')?.getAttribute("data-tip") || "",
    }));
    t.eq(aboutInfo, {
      tag: "无界面服务端 · Minecraft 开服工具",
      startupHidden: true,
      quitTip: "先保存存档并停止正在运行的服务器，随后退出后台服务",
    }, "Linux 无界面关于页应展示无界面服务端说明并隐藏启动与托盘");

    await page.click('[data-sab="quit"]');
    await page.waitForSelector('.k-dlg input[autocomplete="current-password"]');
    t.eq(await page.getAttribute('.k-dlg input[autocomplete="current-password"]', "placeholder"), "输入当前访问密码以确认", "退出确认框密码占位文案应与草图一致");

    await page.fill('.k-dlg input[autocomplete="current-password"]', "wrong-pass-x");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".k-dlg-err");

    await page.fill('.k-dlg input[autocomplete="current-password"]', "linux-strong-pass1");
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => !!document.querySelector(".k-page-state.is-block")), "校验通过后应显示阻塞退出状态页");
    t.eq((await t.state()).stage5.shutdownCalled, true, "确认退出后应触发 POST /api/shutdown");

    const unexpected = t.errors.filter(e => !e.includes("401") && !e.includes("403"));
    t.eq(unexpected, [], "除预期的 401/403 测试响应外不应有其他控制台报错");
  },
};
