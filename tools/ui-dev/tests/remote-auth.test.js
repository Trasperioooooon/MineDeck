// PR #43 远程访问安全与 Linux 无界面交互测试：
// 覆盖：会话登录与 X-CSRF-Token、退出当前登录、拒绝 ?token=、远程访问设置（横幅/弱密码/在线设备踢下线/登录记录与已读/12字符72字节/currentPassword）、
// Linux headless 模式（命令行接入卡/回环分口/首页安全提醒胶囊/关于页隐藏托盘+退出二次验证/交接包下载）。
"use strict";
const fs = require("node:fs");
const path = require("node:path");

async function saveShot(page, name) {
  const dir = process.env.MD_SHOT_DIR || "";
  if (!dir) return;
  fs.mkdirSync(dir, { recursive: true });
  await page.screenshot({ path: path.join(dir, name), fullPage: false });
}

module.exports = {
  "登录后程序信息晚回：新页等 /api/app 回来再装，Linux 上导入地图页一装上就没有选文件夹的键（Codex r2 第 4 条）": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux", headless: true, requireLogin: true, local: false,
      listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, lanPassword: "remote-pass-123",
    });
    let hold = null, release = () => {};
    const page = await t.open("#/import/map", {
      token: null,
      setup: async ctx => {
        await ctx.route("**/api/app", async route => { if (hold) await hold; await route.continue(); });
      },
    });
    const pickBtn = '.pg:not([inert]) [aria-label="选择地图文件夹"]';
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.fill('.k-dlg input[type="password"]', "remote-pass-123");
    hold = new Promise(r => { release = r; }); // 登录以后的 /api/app 先压住
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector('.k-dlg input[type="password"]', { state: "detached" });
    await page.waitForTimeout(800); // 旧页淡出、要是不等程序信息就重装的话新页这时已经装上了
    t.eq(await page.locator(pickBtn).count(), 0, "/api/app 还没回来时不该先照 Windows 装出带选文件夹键的页面");
    release();
    hold = null;
    await page.waitForSelector(".pg:not([inert]) .imp-prow input");
    t.eq(await page.locator(pickBtn).count(), 0, "Linux 上没有选文件夹的键");
    const ph = await page.getAttribute(".pg:not([inert]) .imp-prow input", "placeholder");
    t.ok(ph.includes("经 SSH 转发打开的管理页"), "路径框按 Linux 说去哪儿做：" + ph);
    const unexpected = t.errors.filter(e => !e.includes("401"));
    t.eq(unexpected, [], "除登录前的 401 外不应有别的报错");
  },

  "第一次打开就要登录（什么都没缓存）：Linux 的 401 带 headless，登录框说 minedeck passwd；Windows 照旧说去主机的设置页（作者 12-18 定）": async t => {
    for (const linux of [true, false]) {
      await t.state({
        platform: linux ? "linux" : "windows", headless: linux, requireLogin: true, local: false,
        listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, lanPassword: "remote-pass-123",
      });
      const page = await t.open("#/", { token: null }); // 新的浏览器上下文：没有 amh_headless 缓存，也还没拿到过 /api/app
      await page.waitForSelector(".k-dlg .k-field-note");
      // 上下文是新的，标记只可能是这次 401 带来的：Linux 记下了，Windows 什么都没记
      t.eq(await page.evaluate(() => localStorage.getItem("amh_headless")), linux ? "1" : null, "401 以后的 amh_headless");
      const note = await page.textContent(".k-dlg .k-field-note");
      if (linux) t.ok(note.includes("sudo minedeck passwd"), "Linux 第一次打开登录框应说 sudo minedeck passwd：" + note);
      else t.eq(note.trim(), "在主机的「设置 → 手机远程管理」里设置", "Windows 第一次打开登录框的字不变");
      // 同真后端 writeJSON：几项都在 data 里，顶层没有；Linux 的是 headless: true，Windows 没有这个键，needLogin、https 照旧
      const probe = await page.evaluate(() => fetch("/api/auth/probe").then(r => r.json()));
      t.eq({ ...probe.data }, linux ? { needLogin: true, https: false, headless: true, passwordLogin: true } : { needLogin: true, https: false }, "登录探测的 data");
      t.ok(!("headless" in probe), "登录探测的顶层不带 headless：" + JSON.stringify(probe));
      await page.close();
    }
    t.allowErrors = true; // 401 是预期的
  },

  "Linux 登录提示兼容缺少密码登录选项的旧后端，也识别仅本机接反向代理": async t => {
    t.allowStatus(401);
    const linux = { platform: "linux", headless: true, requireLogin: true, local: true, listenMode: "local", lanPassword: "remote-pass-123" };
    for (const legacy of [true, false]) {
      await t.state({ ...linux, trustedProxies: legacy ? [] : ["2001:db8::1"] });
      const page = await t.open("#/", {
        token: null,
        setup: async ctx => {
          if (legacy) await ctx.route("**/api/**", route => route.fulfill({ status: 401, json: { ok: false, error: "需要登录", headless: true } }));
        },
      });
      await page.waitForSelector('.k-dlg input[type="password"]');
      t.ok((await page.textContent(".k-dlg .k-field-note")).includes("sudo minedeck passwd"), "旧后端或已接反向代理时仍提示密码命令");
      await page.close();
    }
  },

  "同一个浏览器、同一个地址先连 Linux、换成 Windows 主机、再换回来：登录框照这一次的 401 说，换成 Windows 以后 Linux 记下的标记清掉（Codex r3 第 4 条）": async t => {
    t.allowErrors = true;
    const host = linux => t.state({
      platform: linux ? "linux" : "windows", headless: linux, requireLogin: true, local: false,
      listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, lanPassword: "remote-pass-123",
    });
    await host(true);
    const page = await t.open("#/", { token: null });
    let n = 0; // 每次地址都不一样（?step=），goto 才是整页重开、不是只换 # 后面
    for (const linux of [true, false, true]) {
      await host(linux);
      await page.goto(t.url(`/?step=${++n}#/`));
      await page.waitForSelector(".k-dlg .k-field-note");
      const note = (await page.textContent(".k-dlg .k-field-note")).trim();
      if (linux) t.ok(note.includes("minedeck passwd"), "新界面连 Linux：" + note);
      else t.eq(note, "在主机的「设置 → 手机远程管理」里设置", "新界面换成 Windows 主机以后照旧说去主机的设置页");
      t.eq(await page.evaluate(() => localStorage.getItem("amh_headless")), linux ? "1" : null, `新界面连 ${linux ? "Linux" : "Windows"} 以后的 amh_headless`);
    }
    const unexpected = t.errors.filter(e => !e.includes("401"));
    t.eq(unexpected, [], "除 401 外不应有别的报错");
  },

  "登录后程序信息一直不回：最多等 5 秒照常装页（不一直空着、不一直拦刷新键），回来以后 Linux 上补画掉选文件夹的键（Codex r3 第 1 条）": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux", headless: true, requireLogin: true, local: false,
      listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, lanPassword: "remote-pass-123",
    });
    let hold = null, release = () => {};
    const page = await t.open("#/import/map", {
      token: null,
      setup: async ctx => {
        await ctx.route("**/api/app", async route => { if (hold) await hold; await route.continue(); });
      },
    });
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.fill('.k-dlg input[type="password"]', "remote-pass-123");
    hold = new Promise(r => { release = r; }); // 登录以后的 /api/app 一直压着，直到下面放开
    try {
      await page.click('.k-dlg [data-key="ok"]');
      const t0 = Date.now();
      await page.waitForSelector('.k-dlg input[type="password"]', { state: "detached" });
      await page.waitForSelector(".pg:not([inert]) .imp-prow input", { timeout: 12000 });
      const waited = Date.now() - t0;
      t.ok(waited >= 4000 && waited < 9000, `程序信息不回时到点照常装页：等了 ${waited} 毫秒，应在 5 秒上下`);
    } finally {
      release();
      hold = null;
    }
    await t.until(async () => (await page.locator('.pg:not([inert]) [aria-label="选择地图文件夹"]').count()) === 0,
      "程序信息回来以后，Linux 上补画掉选文件夹的键", 5000);
    const unexpected = t.errors.filter(e => !e.includes("401"));
    t.eq(unexpected, [], "除登录前的 401 外不应有别的报错");
  },

  "Linux 仅限本机访问时用密码登录：报错说去执行 minedeck url，下面那句改密码的收起来；密码输错照旧留着": async t => {
    t.allowStatus(401, 403);
    const linux = { platform: "linux", headless: true, requireLogin: true, lanSet: true, lanPassword: "remote-pass-123" };
    const note = page => page.locator(".k-dlg .k-field-note").textContent();
    const login = async (page, pw) => { await page.fill('.k-dlg input[type="password"]', pw); await page.click('.k-dlg [data-key="ok"]'); };
    await t.state({ ...linux, local: true, listenMode: "local" });
    const page = await t.open("#/", { token: null });
    await page.waitForSelector('.k-dlg input[type="password"]');
    t.eq(await note(page), "", "仅限本机时第一次打开登录框就不应提示改密码");
    const probe = await page.evaluate(() => fetch("/api/auth/probe").then(r => r.json()));
    t.eq(probe.data.passwordLogin, false, "仅本机不能用密码登录");
    await login(page, "remote-pass-123");
    await t.until(async () => (await page.locator(".k-dlg-err").count()) === 1, "报错在下面");
    t.ok((await page.textContent(".k-dlg-err")).includes("请在服务器终端执行 sudo minedeck url"), "报错说该怎么办");
    t.eq([await note(page), await page.locator(".k-dlg .k-field-note").isVisible()], ["", false], "说反了的那句收起来");

    // 开了局域网以后再试：密码输错，那句又用得上了
    await t.state({ listenMode: "lan" });
    await login(page, "wrong-pass-456");
    await t.until(async () => (await page.textContent(".k-dlg .k-field-lmsg")) === "密码错误", "密码错误");
    t.ok((await note(page)).includes("sudo minedeck passwd"), "密码错时说怎么重置");
    t.eq(await page.locator(".k-dlg-err").count(), 0, "上一次的报错收掉");
    await login(page, "remote-pass-123");
    await page.waitForSelector(".k-dlg", { state: "detached" });
  },

  "登录框开着时在同一个标签页里粘贴 minedeck url 给的地址：令牌收下、登录框关掉、停在原来那一页；没保存的修改还在；令牌不对的照旧要登录": async t => {
    t.allowStatus(401);
    const linux = { platform: "linux", headless: true, requireLogin: true, local: true, listenMode: "local", lanSet: true, lanPassword: "remote-pass-123" };
    const LOGIN = ".k-mask:not(.is-leave) .k-dlg .lg-brand";
    // 粘贴以后回车。贴的是 minedeck url 打出来的原样（cmd/minedeck/cli_subcmd.go：…/next/#token=…），不拿当前地址去拼：
    // 页面开在 /next/ 下（从那一行进来的人就在这里），只有 # 后面变了，浏览器不重新载入这一页
    const paste = (page, tok) => page.evaluate(x => { location.href = location.origin + "/next/#token=" + x; }, tok);
    const urlOf = page => page.evaluate(() => location.pathname + location.search + location.hash);

    await t.state(linux);
    let page = await t.open("#/settings/java", { token: null, path: "/next/" });
    await page.waitForSelector(LOGIN);
    await page.evaluate(() => { window.__same = true; });
    await paste(page, "mock");
    await t.until(async () => (await page.locator(LOGIN).count()) === 0, "登录框关掉");
    await page.waitForSelector("#pages > .pg:not([inert]) .sj-row"); // 重装以后读得到东西了
    t.eq(await urlOf(page), "/next/#/settings/java", "停在原来那一页，令牌不留在地址里");
    t.eq(await page.evaluate(() => localStorage.getItem("amh_token")), "mock", "令牌记下来了");
    t.eq(await page.evaluate(() => window.__same), true, "没有整页重新载入");
    await page.waitForTimeout(600);
    t.eq(await page.locator(LOGIN).count(), 0, "没有再弹登录框");
    await paste(page, "mock"); // 已经登录着再粘贴一次：照样停在这一页，地址里不留
    await t.until(async () => (await urlOf(page)) === "/next/#/settings/java", "地址换回来");
    await page.waitForTimeout(400);
    t.eq(await page.locator("#pages > .pg:not([inert]) .sj-row").first().isVisible(), true, "页面照常");

    // 令牌失效时正好有没保存的修改：粘贴新的以后修改还在，接着就能存
    page = await t.open(`#/inst/${encodeURIComponent("机械动力整合包")}/settings/common`, { path: "/next/" });
    const inp = page.locator('.st-f[data-k="server-port"] input');
    await inp.fill("25599");
    await inp.blur();
    await page.waitForSelector(".k-sbar.is-dirty");
    await page.evaluate(() => localStorage.setItem("amh_token", "expired"));
    await page.waitForSelector(LOGIN, { timeout: 8000 });
    await paste(page, "mock");
    await t.until(async () => (await page.locator(LOGIN).count()) === 0, "登录框关掉");
    await page.waitForTimeout(400);
    t.eq(await inp.inputValue(), "25599", "没保存的修改还在");
    t.ok((await urlOf(page)).endsWith("/settings/common"), "还在这一页");
    await page.click('.k-sbar [data-act="save"], .k-sbar .k-btn-pri');
    await page.waitForSelector(".k-sbar:not(.is-dirty)");

    // 本来就登录着、向导填了一半时粘贴：页面不重装，填的都在
    page = await t.open("#/new", { path: "/next/" });
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.fill("#nw-port", "25599");
    const again = page.waitForResponse(r => new URL(r.url()).pathname === "/api/app" && r.status() === 200);
    await paste(page, "mock");
    await again;
    await t.until(async () => (await urlOf(page)) === "/next/#/new", "地址换回来");
    await page.waitForTimeout(400);
    t.eq(await page.inputValue("#nw-port"), "25599", "向导还在这一步，填的端口还在");

    // 令牌不对（重置过、抄错了）：照旧要登录，地址里也不留
    page = await t.open("#/settings/java", { token: null, path: "/next/" });
    await page.waitForSelector(LOGIN);
    await paste(page, "0".repeat(64));
    await t.until(async () => (await urlOf(page)) === "/next/#/settings/java", "地址换回来");
    await page.waitForTimeout(600);
    t.eq(await page.locator(LOGIN).count(), 1, "照旧要登录，只有一个登录框");

    // 从根地址进来的页面贴这一行：地址换到 /next/ 下、整页重新载入（路径不一样，浏览器不会只换 # 后面），令牌照样收下、登录框不再出来
    page = await t.open("#/settings/java", { token: null });
    await page.waitForSelector(LOGIN);
    await paste(page, "mock");
    await page.waitForURL(u => new URL(u).pathname === "/next/" && !new URL(u).hash.includes("token"));
    await page.waitForSelector("#pages > .pg");
    t.eq(await page.evaluate(() => localStorage.getItem("amh_token")), "mock", "令牌记下来了");
    await page.waitForTimeout(600);
    t.eq(await page.locator(LOGIN).count(), 0, "没有再弹登录框");
  },

  "登录前发出的请求拖到登录成功以后才回 401：不再弹一次登录框，服务器列表照样拿得到；之后会话真的失效照样弹": async t => {
    t.allowStatus(401);
    await t.state({
      platform: "linux", headless: true, requireLogin: true, local: false,
      listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, lanPassword: "remote-pass-123",
      holdReq: { method: "GET", path: "/api/instances" }, // 向导用的服务器列表是几页共用的数据，不绑在页面上，登录以后重装页面不会把它掐掉
    });
    const page = await t.open("#/new", { token: null });
    const pw = '.k-dlg input[type="password"]';
    await page.waitForSelector(pw);
    await t.until(() => (t.mock.state.heldReqs || []).length === 1, "登录前发出的那个请求已按住");
    await page.fill(pw, "remote-pass-123");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(pw, { state: "detached" });
    await page.waitForSelector(".pg:not([inert]) .s3-vrow.is-on"); // 登录以后重装好了
    const late = page.waitForResponse(r => new URL(r.url()).pathname === "/api/instances" && r.status() === 401);
    await t.state({ releaseHold: true });
    await late;
    await page.waitForTimeout(400);
    t.eq(await page.locator(pw).count(), 0, "已经登录了，登录以前的请求回的 401 不该再弹登录框");
    // 重装以后的页面不能搭上那个回 401 的请求：同名照样当场认出来
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#nw-port");
    await page.fill(".s3-ie.is-title", "机械动力整合包");
    await page.locator(".s3-ie.is-title").blur();
    await t.until(async () => (await page.textContent(".s3-name-err")).includes("已有同名服务器「机械动力整合包」"), "登录以后服务器列表拿得到");
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector('.s3-play[data-play="mod"]');

    await t.state({ authSessions: [] }); // 会话过期，或者在「在线设备」里被踢掉
    await page.click('.s3-play[data-play="mod"]'); // 要读另一个核心的版本列表
    await page.waitForSelector(pw);
  },

  "会话登录、X-CSRF-Token 写请求、退出当前登录与拒绝 ?token= 查询参数": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux",
      headless: true,
      requireLogin: true,
      local: false,
      listenMode: "lan",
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
      platform: "linux",
      headless: true,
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

    // 6. 切换局域网 HTTPS 态 & 拨关/拨开开关均校验 currentPassword；public 模式锁定只读行
    await t.state({ https: true, listenMode: "lan" });
    await page.reload();
    await page.waitForSelector(".sr-banners");
    await t.until(() => page.evaluate(() => (document.querySelector(".sr-banners")?.textContent || "").includes("已启用 HTTPS 加密访问")), "HTTPS 下应显示绿色加密提示");

    await page.fill(".sr-cur-in input", "brand-new-strong-pw1");
    await page.click('.sr-tg-row [role="switch"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector('.sr-tg-row [role="switch"]')?.getAttribute("aria-checked") === "false"), "携带正确 currentPassword 应成功关闭远程管理");
    // 开关一点就变样，存完才清空「当前密码」：清空以前再点，会带着它一起存上
    await t.until(async () => (await page.inputValue(".sr-cur-in input")) === "", "存完以后清空当前密码");

    // 存完还要重新读取程序信息和登录记录，读完以前点开关不起作用。不带当前密码时多点几次也只会报错，没有拦下就再点
    await t.until(async () => {
      await page.click('.sr-tg-row [role="switch"]', { force: true });
      return page.evaluate(() => document.querySelector(".sr-cur-in")?.classList.contains("is-bad"));
    }, "Linux 非本机重新开启远程开关未填 currentPassword 应拦截报错");
    await page.fill(".sr-cur-in input", "brand-new-strong-pw1");
    await page.click('.sr-tg-row [role="switch"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector('.sr-tg-row [role="switch"]')?.getAttribute("aria-checked") === "true"), "携带正确 currentPassword 应成功重新开启远程管理");
    await t.until(async () => (await page.inputValue(".sr-cur-in input")) === "", "存完了再往下走");

    await t.state({ listenMode: "public", trustedProxies: ["127.0.0.1"] });
    await page.reload();
    await page.waitForSelector(".sr-ro-row");
    t.ok((await page.textContent(".sr-banners")).includes("已启用公网 HTTPS 加密访问"), "公网 HTTPS 下应显示公网加密提示");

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
    await page.goto(t.url("/#/task/t-exp-linux"));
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
    await page.goto(t.url("/#/settings/about"));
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

  "Linux headless 远程开关锁定、secret.key 与证书区分、401 不清壁纸及全管理页能力核对": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux",
      headless: true,
      requireLogin: true,
      local: false,
      listenMode: "lan",
      listenLan: true,
      lanActive: true,
      lanSet: true,
      https: true,
      tlsActive: true,
      tlsSelfSigned: true,
      trustedProxies: ["127.0.0.1/32"],
      keyFileError: "secret.key 权限需为 0600",
      portableJavas: [
        { major: 16, path: "/opt/minedeck/runtimes/java-16/bin/java" },
        { major: 17, path: "/opt/minedeck/runtimes/java-17/bin/java" },
        { major: 21, path: "/opt/minedeck/runtimes/java-21/bin/java" },
      ],
      lanPassword: "linux-strong-pass1",
      weakPassword: true,
      stage5: {
        bgImages: ["wall.png"],
        trustedHosts: [{ host: "cdn.example.org", at: "2026-12-14", scope: "modpack" }],
      },
      ai: { preset: "deepseek", baseUrl: "https://api.deepseek.com/v1", model: "deepseek-chat", key: "sk-test" },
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
          log: ["交接包已暂存至远程下载缓存（24 小时内有效）"],
          result: "remote-downloads/survival.mdpack",
          canCancel: false,
          canRetry: false,
        },
        {
          id: "t-pend-linux",
          title: "导入整合包",
          kind: "modpack",
          inst: "机械动力整合包",
          steps: [{ name: "下载模组", status: "done" }],
          label: "",
          done: 1,
          total: 1,
          ended: true,
          error: "",
          warnings: [{ kind: "import-pending", title: "1 个文件待处理", note: "" }],
          log: ["完成，存在未自动下载的文件"],
          result: "机械动力整合包",
          pending: [{
            id: "mod-1",
            path: "mods/example.jar",
            reason: "host",
            host: "dl.example.org",
            urls: ["https://dl.example.org/example.jar"],
            sha1: "0123456789abcdef0123456789abcdef01234567",
            options: ["skip", "local", "trust"],
          }],
          canCancel: false,
          canRetry: false,
        },
      ],
    });

    const page = await t.open("#/settings/remote", {
      token: null,
      theme: "dark",
      setup: async ctx => {
        await ctx.addInitScript(() => {
          localStorage.setItem("amh_bg", "wall.png");
          localStorage.setItem("amh_bg_uploaded", "1");
        });
      },
    });

    // 1. 未登录态 401 返回时不得清除浏览器保存的壁纸配置
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.waitForTimeout(150);
    t.eq(await page.evaluate(() => localStorage.getItem("amh_bg")), "wall.png", "未登录 /bg/wall.png 返回 401 时不得清除 amh_bg");

    // 登录后应自动恢复壁纸挂载
    await page.fill('.k-dlg input[type="password"]', "linux-strong-pass1");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".sr-ro-row");
    t.eq(await page.evaluate(() => ({
      bg: localStorage.getItem("amh_bg"),
      hasBg: document.body.classList.contains("has-bg"),
      wp: document.body.style.getPropertyValue("--wp-url"),
      headlessCached: localStorage.getItem("amh_headless"),
    })), {
      bg: "wall.png",
      hasBg: true,
      wp: 'url("/bg/wall.png")',
      headlessCached: "1",
    }, "登录后壁纸应正常挂载且保留 amh_headless 标记");

    // 2. remoteSwitchLocked 只读开关行 + keyFileError 独立横幅 + 自签证书区分
    const remoteState = await page.evaluate(() => ({
      tgHidden: !!document.querySelector(".sr-tg-row")?.hidden,
      roText: document.querySelector(".sr-ro-txt")?.textContent || "",
      roTag: document.querySelector(".sr-ro-tag")?.textContent || "",
      banners: [...document.querySelectorAll(".sr-banners .sr-sec-note:not([hidden])")].map(e => e.textContent.trim()),
      cliText: document.querySelector("[data-sr-cli]")?.textContent || "",
    }));
    t.ok(remoteState.tgHidden && remoteState.roTag === "由命令行管理" && remoteState.roText.includes("反代局域网模式"), "配置 trustedProxies 时应替换为只读开关行：" + JSON.stringify(remoteState));
    t.ok(remoteState.banners.some(x => x.includes("主密钥文件（secret.key）") && !x.includes("data/secret.key")), "keyFileError 应提示数据文件夹根下的 secret.key，而非 data/secret.key：" + remoteState.banners.join(" | "));
    t.ok(remoteState.cliText.includes("已启用自签证书") && remoteState.cliText.includes("主密钥文件") && remoteState.cliText.includes("读取异常") && !remoteState.cliText.includes("证书异常"), "CLI 卡片应区分自签证书并单独显示主密钥异常：" + remoteState.cliText);
    await page.mouse.move(0, 0);
    await page.waitForTimeout(120);
    await saveShot(page, "headless-remote-locked-keyerr.png");

    // 网页 PUT /api/config 修改 allowRemoteJavaAgent 必须被拒绝
    const agentPutStatus = await page.evaluate(async () => {
      const r = await fetch("/api/config", {
        method: "PUT",
        headers: { "Content-Type": "application/json", "X-CSRF-Token": "csrf-mock-cur" },
        body: JSON.stringify({ allowRemoteJavaAgent: true }),
      });
      return r.status;
    });
    t.ok(agentPutStatus === 403, "网页 PUT /api/config 改 allowRemoteJavaAgent 应返回 403，实际：" + agentPutStatus);

    // 退出后重刷登录框应提示 minedeck passwd，且 401 依然不擦除壁纸
    await page.click(".sr-out");
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.waitForSelector('.k-dlg input[autocomplete="current-password"]');
    await page.reload();
    await page.waitForSelector(".k-dlg .k-field-note");
    const relogNote = await page.textContent(".k-dlg .k-field-note");
    t.ok(relogNote.includes("minedeck passwd"), "headless 退出后登录框应提示 minedeck passwd：" + relogNote);
    t.eq(await page.evaluate(() => localStorage.getItem("amh_bg")), "wall.png", "退出后刷新 401 也不得丢弃 amh_bg");

    await page.fill('.k-dlg input[type="password"]', "linux-strong-pass1");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".sr");

    // 切为自定义证书并解除反代锁定后验证自定义证书文本
    await t.state({ tlsSelfSigned: false, trustedProxies: [], listenMode: "lan", keyFileError: "" });
    await page.reload();
    await page.waitForSelector(".sr-tg-row:not([hidden])");
    t.ok((await page.textContent("[data-sr-cli]")).includes("已配置自定义证书"), "非自签 HTTPS 证书应显示「已配置自定义证书」");

    // 3. / 全部管理页按 canManage 放开、纯本机路径保持 local 限制
    await page.goto(t.url("/#/settings/ai"));
    // AI 设置的三个子页：服务商和局域网开关能改，MCP 只读，读取本机文件那一项不出现
    const held = sel => page.locator(sel).first().evaluate(x => x.getAttribute("aria-disabled") === "true");
    await page.waitForSelector(".sap .k-btn-pri:visible");
    const connectHeld = await held(".sap .k-btn-pri:visible");
    await page.goto(t.url("/#/settings/ai/tools"));
    await page.waitForSelector('.sat-sw [role="switch"][aria-disabled="true"]');
    await page.goto(t.url("/#/settings/ai/usage"));
    await page.waitForSelector(".sau-q");
    const aiCheck = { connectHeld, readFilesHidden: await page.locator(".sau-rd").isHidden(), asstDisabled: await held('.sau-sw [role="switch"]') };
    t.eq(aiCheck, { connectHeld: false, readFilesHidden: true, asstDisabled: false }, "Linux headless 会话 AI 页应可编辑、隐藏读本机文件并保持 MCP 只读");
    await page.mouse.move(0, 0);
    await page.waitForTimeout(120);
    await saveShot(page, "headless-ai-canmanage.png");

    await page.goto(t.url("/#/settings/tunnels"));
    await page.waitForSelector(".stn");
    const tunState = await page.evaluate(() => ({
      authHeld: document.querySelector('[data-acc="openfrp"] [data-a="auth"]')?.getAttribute("aria-disabled") === "true",
      frpsReadOnly: !!document.querySelector('[data-acc="frps"] input')?.readOnly,
    }));
    t.eq(tunState, { authHeld: false, frpsReadOnly: false }, "内网穿透账户与自建 frps 应对 Linux RemoteAdmin 放开");

    await page.goto(t.url("/#/settings/java"));
    await page.waitForSelector('.sj-row[data-sj-k="p16"]');
    const javaState = await page.evaluate(() => ({
      dlHeld: document.querySelector('[data-sj-act="dl"]')?.getAttribute("aria-disabled") === "true",
      rmHeld: document.querySelector('.sj-row[data-sj-k="p16"] [data-sj-act="rm"]')?.getAttribute("aria-disabled") === "true",
      redlHeld: document.querySelector('.sj-row[data-sj-k="p17"] [data-sj-act="redl"]')?.getAttribute("aria-disabled") === "true",
      addDisabled: !!document.querySelector('.sj-add input')?.disabled,
    }));
    t.eq(javaState, { dlHeld: false, rmHeld: false, redlHeld: false, addDisabled: true }, "便携 Java 下载/重下/卸载应放开，手动添加本机路径应保持禁用");

    await page.goto(t.url("/#/settings/download"));
    await page.waitForSelector(".sd");
    const dlPage = await page.evaluate(() => ({
      untrustHeld: document.querySelector('[data-sd="untrust"]')?.getAttribute("aria-disabled") === "true",
      cleanHeld: [...document.querySelectorAll(".sd button")].find(b => b.textContent.includes("清理"))?.getAttribute("aria-disabled") === "true",
    }));
    t.eq(dlPage, { untrustHeld: false, cleanHeld: false }, "下载设置信任站点删除与清缓存应放开");

    await page.goto(t.url("/#/settings/appearance"));
    await page.waitForSelector(".sa-bg");
    t.eq(await page.evaluate(() => document.querySelector(".sa-bg")?.tabIndex), 0, "外观页背景图上传应放开");

    await page.goto(t.url("/#/import/modpack"));
    await page.waitForSelector(".imp-dz");
    t.ok(await page.evaluate(() => document.querySelector(".imp-dz")?.getAttribute("aria-disabled") !== "true"), "导入整合包拖放区应放开");
    await page.setInputFiles('.imp-srcp input[type="file"]', { name: "pack.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await page.waitForSelector(".imp-cov");
    await page.click('button:has-text("下一步")');
    await page.waitForSelector(".s3-pathf");
    t.ok(await page.evaluate(() => !!document.querySelector(".s3-pathf")?.classList.contains("is-ro")), "两步导入扫描后目标存储路径选择应保持本机只读");

    await page.goto(t.url("/#/import/adopt"));
    await page.waitForSelector("#imp-adopt-path");
    const adoptUi = await page.evaluate(() => ({
      zoneGone: !document.querySelector(".imp-zone"), // Linux 上挑文件夹区整块不出（作者 12-16 定，不只是藏起来）
      pathDisabled: !!document.querySelector("#imp-adopt-path")?.disabled,
      ph: document.querySelector("#imp-adopt-path")?.getAttribute("placeholder") || "",
    }));
    t.ok(adoptUi.zoneGone && !adoptUi.pathDisabled && adoptUi.ph.includes("imports/"), "接管页在 Linux 远程会话应不出挑文件夹区、提示 imports/ 并放开路径输入：" + JSON.stringify(adoptUi));
    await page.fill("#imp-adopt-path", "imports/ext-srv");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector("#imp-adopt-place");
    t.ok(await page.evaluate(() => {
      const inplaceBtn = [...document.querySelectorAll('#imp-adopt-place [role="radio"]')].find(b => b.textContent.includes("原位置"));
      return inplaceBtn?.getAttribute("aria-disabled") === "true";
    }), "远程接管在识别后应禁用「在原位置接管」并强制复制接管");

    await page.goto(t.url("/#/toolbox/serverpack"));
    await page.waitForSelector(".tb-sp1");
    await page.setInputFiles('.tb-sp1 input[type="file"]', { name: "sp.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK") });
    await page.waitForSelector(".tb-sp2");
    t.ok(await page.evaluate(() => !document.querySelector("#sp-trust") || document.querySelector("#sp-trust")?.getAttribute("aria-disabled") !== "true"), "服务端包转换第 2 步「信任并重新下载」应放开");
    await page.click(".tb-nav .wbtn-next");
    await page.waitForSelector(".tb-sp3");
    await page.click('button:has-text("跳过验证")');
    await page.waitForSelector(".tb-sp4");
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => page.evaluate(() => !!document.querySelector('.tb-sp4 .tb-res-fn')), "生成服务端包应完成");
    const spBtns = await page.evaluate(() => {
      const btns = [...document.querySelectorAll(".tb-sp4 .tb-drop")];
      const saveB = btns.find(b => b.textContent.includes("存入本机文件夹"));
      const impB = btns.find(b => b.textContent.includes("直接导入为服务器"));
      return { saveGone: !saveB, impFound: !!impB, impOff: !!impB?.classList.contains("is-off") };
    });
    // 先确认「直接导入为服务器」这一颗在（不在时 impOff 也是 false，断言会白过）
    t.eq(spBtns, { saveGone: true, impFound: true, impOff: false }, "Linux 上服务端包不出「存入本机文件夹」（作者 12-16 定），「直接导入为服务器」应在且放开");

    const instEnc = encodeURIComponent("生存服 · 朋友");
    await page.goto(t.url(`/#/inst/${instEnc}/ext/gameai`));
    await page.waitForSelector(".ex-top");
    t.ok(await page.evaluate(() => document.querySelector('.ex-top [role="switch"]')?.getAttribute("aria-disabled") !== "true"), "实例游戏内 AI 应可编辑");

    await t.state({ accounts: { openfrp: { state: "connected" } } });
    await page.goto(t.url(`/#/inst/${instEnc}/net`));
    await t.until(() => page.evaluate(() => {
      const btn = [...document.querySelectorAll(".nt-page button")].find(b => b.textContent.includes("更换节点"));
      return !!btn && btn.getAttribute("aria-disabled") !== "true" && !document.querySelector(".np-nph");
    }), "实例联机页应向 RemoteAdmin 放开更换节点与平台通道");

    await page.goto(t.url("/#/task/t-pend-linux"));
    await page.waitForSelector(".tk-pnd-seg");
    const pendOpts = await page.$$eval('.tk-pnd-seg [role="radio"]', els => els.map(e => e.textContent.trim()));
    t.ok(pendOpts.includes("信任站点并下载") && pendOpts.includes("跳过") && !pendOpts.includes("用本地文件代替"), "远程待处理文件应允许信任/跳过并隐藏本地替代：" + pendOpts.join(","));

    await page.goto(t.url("/#/task/t-exp-linux"));
    await page.waitForSelector("#t-dl-transfer");
    t.ok((await page.textContent(".tk-qs")).includes("24 小时"), "导出任务页应展示 24 小时远程缓存提示");

    const unexpected = t.errors.filter(e => !e.includes("401") && !e.includes("403") && !e.includes("400"));
    t.eq(unexpected, [], "除预期的鉴权校验外不应有其他控制台报错");
  },

  "Windows 桌面本机与手机局域网会话回归核对（!headless）": async t => {
    t.allowErrors = true;
    const winExportTask = {
      id: "t-exp-win",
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
    };

    // A. Windows 桌面本机
    await t.state({
      platform: "windows",
      headless: false,
      local: true,
      listenLan: true,
      lanActive: true,
      lanSet: true,
      https: false,
      listenMode: "lan",
      weakPassword: true,
      taskList: [winExportTask],
    });
    const page = await t.open("#/settings/remote", { host: true, theme: "dark" });
    await page.waitForSelector(".sr");
    const winLocalRemote = await page.evaluate(() => ({
      curHidden: !!document.querySelector(".sr-cur")?.hidden,
      text: document.querySelector(".sr")?.innerText || "",
      banner: document.querySelector(".sr-sec-note")?.innerText || "",
    }));
    t.ok(winLocalRemote.curHidden && !winLocalRemote.text.includes("12 个字符") && !winLocalRemote.text.includes("12 位") && !winLocalRemote.banner.includes("仅限私网"), "Windows 本机不得出现 12 位密码提示、currentPassword 或私网 IP 字样：" + winLocalRemote.banner);
    await page.fill(".sr-in input", "win123");
    await page.click('[data-sr-act="save"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sr-in input")?.value === ""), "Windows 本机应允许保存短密码");

    await page.goto(t.url("/#/settings/about"));
    await page.waitForSelector(".sab-tag");
    t.eq(await page.textContent(".sab-tag"), "Windows 本地 Minecraft 开服工具", "Windows 本机关于标语不应变化");

    await page.goto(t.url("/#/task/t-exp-win"));
    await page.waitForSelector('button[aria-label="打开所在文件夹"]');
    t.eq(await page.$("#t-dl-transfer"), null, "Windows 本机导出完成页不显示「下载交接包」");

    // B. Windows 手机局域网会话
    await t.state({
      platform: "windows",
      headless: false,
      local: false,
      requireLogin: true,
      listenLan: true,
      lanActive: true,
      lanSet: true,
      lanPassword: "win-pass",
      https: false,
      listenMode: "lan",
      taskList: [winExportTask],
    });
    const phonePage = await t.open("#/settings/remote", { token: null, theme: "dark" });
    await phonePage.waitForSelector(".k-dlg .k-field-note");
    t.ok((await phonePage.textContent(".k-dlg .k-field-note")).includes("在主机的「设置 → 手机远程管理」里设置"), "Windows 手机登录框文案应保持原样");

    await phonePage.fill('.k-dlg input[type="password"]', "win-pass");
    await phonePage.click('.k-dlg [data-key="ok"]');
    await phonePage.waitForSelector(".sr");
    const winPhoneRemote = await phonePage.evaluate(() => ({
      curHidden: !!document.querySelector(".sr-cur")?.hidden,
      text: document.querySelector(".sr")?.innerText || "",
      banner: document.querySelector(".sr-sec-note")?.innerText || "",
    }));
    t.ok(winPhoneRemote.curHidden && !winPhoneRemote.text.includes("12 位") && !winPhoneRemote.banner.includes("仅限私网"), "Windows 手机会话也不得出现 12 位门槛、currentPassword 或私网 IP");

    await phonePage.click('.sr-tg-row [role="switch"]', { force: true });
    await t.until(() => phonePage.evaluate(() => document.querySelector('.sr-tg-row [role="switch"]')?.getAttribute("aria-checked") === "false"), "Windows 手机会话关闭远程管理不应要求 currentPassword");

    await phonePage.goto(t.url("/#/settings/ai"));
    await phonePage.waitForSelector('.sap .k-btn-pri[aria-disabled="true"]:visible');

    await phonePage.goto(t.url("/#/settings/java"));
    await phonePage.waitForSelector('.sj [data-sj-act="dl"][aria-disabled="true"]');

    await phonePage.goto(t.url("/#/import/adopt"));
    await phonePage.waitForSelector("#imp-adopt-path:disabled");

    await phonePage.goto(t.url("/#/task/t-exp-win"));
    await phonePage.waitForSelector("#t-go");
    t.eq(await phonePage.$("#t-dl-transfer"), null, "Windows 手机会话导出完成页也不得显示「下载交接包」");

    await phonePage.goto(t.url("/#/settings/about"));
    await phonePage.waitForSelector('[data-sab="quit"]');
    await phonePage.click('[data-sab="quit"]');
    await phonePage.waitForSelector(".k-dlg");
    const quitDlg = await phonePage.evaluate(() => ({
      body: document.querySelector(".k-dlg-body")?.textContent || "",
      hasCurPw: !!document.querySelector('.k-dlg input[autocomplete="current-password"]'),
    }));
    t.ok(quitDlg.body.includes("回到运行 MineDeck 的电脑前重新打开程序") && !quitDlg.body.includes("服务器命令行") && !quitDlg.hasCurPw, "Windows 远程退出确认框应提示回到电脑前重新打开，不得出现服务器命令行与当前密码框：" + JSON.stringify(quitDlg));

    const unexpected = t.errors.filter(e => !e.includes("401") && !e.includes("403"));
    t.eq(unexpected, [], "Windows 回归场景不应产生未预期控制台报错");
  },

  "PR #43 M3 & W3：Windows 手机短密码登录首页不出弱密码横幅且新旧远程页隐藏明文横幅（保留在线设备、登录记录与封禁提醒）": async t => {
    t.allowErrors = true;
    const now = Date.now();
    const isoAgo = sec => new Date(now - sec * 1000).toISOString();

    // 1. Windows（!headless）手机短密码会话登录：接口 weakPassword 恒为 false，首页仅留封禁安全提醒、不出 12 位弱密码提醒
    await t.state({
      platform: "windows",
      headless: false,
      local: false,
      requireLogin: true,
      listenLan: true,
      lanActive: true,
      lanSet: true,
      https: false,
      listenMode: "lan",
      lanPassword: "win-short",
      weakPassword: true,
      unseenAuthAlerts: 1,
      authAudit: [
        { id: 1, event: "ban_triggered", ts: isoAgo(180), ip: "192.168.1.99", device: "phone", detail: "连续多次密码错误，已临时封禁" },
      ],
    });

    let loginBody = null;
    const page = await t.open("#/", {
      token: null,
      theme: "dark",
      setup: async ctx => {
        ctx.on("response", async res => {
          const u = new URL(res.url());
          if (u.pathname === "/api/login" && res.status() === 200) {
            try { loginBody = await res.json(); } catch {}
          }
        });
      },
    });
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.fill('.k-dlg input[type="password"]', "win-short");
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForSelector(".hm-ntc");

    t.eq(Boolean(loginBody && loginBody.data && loginBody.data.weakPassword), false, "Windows 下 /api/login 返回的 weakPassword 应为 false");
    const apiWeak = await page.evaluate(async () => {
      const [appR, meR] = await Promise.all([
        fetch("/api/app").then(r => r.json()),
        fetch("/api/auth/me").then(r => r.json()),
      ]);
      return {
        appTop: appR.weakPassword,
        appData: appR.data && appR.data.weakPassword,
        me: meR.data && meR.data.weakPassword,
      };
    });
    t.eq(apiWeak, { appTop: false, appData: false, me: false }, "Windows 下 /api/app 与 /api/auth/me 的 weakPassword 必须恒为 false");

    await page.click(".hm-ntc");
    await page.waitForSelector(".hm-ncol-auth");
    t.eq(await page.locator('.hm-ncol-auth .hm-nrow[data-auth-kind="alert"]').count(), 1, "Windows 首页应保留封禁异常登录安全提醒");
    t.eq(await page.locator('.hm-ncol-auth .hm-nrow[data-auth-kind="weak"]').count(), 0, "Windows 手机短密码登录首页不得出现 12 位弱密码提醒");

    // 2. W3：Windows 远程设置页隐藏「当前为局域网明文访问」黄色横幅，但保留在线设备与最近登录记录
    await page.goto(t.url("/#/settings/remote"));
    await page.waitForSelector(".sr");
    const winNextRemote = await page.evaluate(() => ({
      visibleBanners: [...document.querySelectorAll(".sr-banners .sr-sec-note:not([hidden])")].map(e => e.textContent.trim()),
      sessionsVisible: !document.querySelector('[data-sr-sec="sessions"]')?.hidden,
      auditVisible: !document.querySelector('[data-sr-sec="audit"]')?.hidden,
    }));
    t.eq(winNextRemote.visibleBanners.some(x => x.includes("当前为局域网明文访问")), false, "Windows 新界面远程管理页应隐藏局域网明文黄色横幅：" + JSON.stringify(winNextRemote.visibleBanners));
    t.eq({ sessionsVisible: winNextRemote.sessionsVisible, auditVisible: winNextRemote.auditVisible }, { sessionsVisible: true, auditVisible: true }, "Windows 远程管理页应保留在线设备与最近登录记录");

    // 3. 对比 Linux headless（headless: true）弱密码仍正常出首页横幅与明文横幅
    await t.state({
      platform: "linux",
      headless: true,
      local: false,
      requireLogin: true,
      listenLan: true,
      lanActive: true,
      lanSet: true,
      https: false,
      listenMode: "lan",
      lanPassword: "short",
      weakPassword: true,
      unseenAuthAlerts: 0,
    });
    const linuxPage = await t.open("#/", { token: null, theme: "dark" });
    await linuxPage.waitForSelector('.k-dlg input[type="password"]');
    await linuxPage.fill('.k-dlg input[type="password"]', "short");
    await linuxPage.click('.k-dlg [data-key="ok"]');
    await linuxPage.waitForSelector(".hm-ntc");
    await linuxPage.click(".hm-ntc");
    await linuxPage.waitForSelector('.hm-ncol-auth .hm-nrow[data-auth-kind="weak"]');
    t.ok((await linuxPage.textContent('.hm-ncol-auth .hm-nrow[data-auth-kind="weak"]')).includes("12 位以上强密码"), "Linux headless 弱密码仍应在首页显示 12 位强密码提醒");

    const unexpected = t.errors.filter(e => !e.includes("401") && !e.includes("403"));
    t.eq(unexpected, [], "除预期的 401/403 鉴权响应外不应有其他报错");
  },
};

if (require.main === module) {
  (async () => {
    const { launch } = require("../browser");
    const { Case } = require("./helpers");
    const browser = await launch();
    let failed = 0;
    try {
      for (const [name, fn] of Object.entries(module.exports)) {
        const t = new Case(browser);
        try {
          await fn(t);
          t.noErrors();
          console.log("PASS  remote-auth · " + name);
        } catch (e) {
          failed++;
          console.error("FAIL  remote-auth · " + name + "\n      " + ((e && (e.stack || e.message)) || e));
        } finally {
          await t.close();
        }
      }
    } finally {
      await browser.close();
    }
    process.exit(failed ? 1 : 0);
  })();
}
