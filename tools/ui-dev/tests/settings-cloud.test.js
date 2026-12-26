// 设置 → 云服务器（2026-12，草图 design-system/redesign/settings-cloud.js）：分类可见性、列表、添加 / 编辑表单、删除。
// 这一轮只测界面与仿真接口（凭据、连接、在线探测以后另测）。用例名都带「云服务器」，跑法：node tests/run.js 云服务器
"use strict";

// 表单里的格子（cloud.js 里打了 data-sc-f / data-sc-seg 标记）
const fld = k => `[data-sc-f="${k}"]`;
const fldIn = k => `${fld(k)} .k-field-in`;
const segOpt = (seg, v) => `[data-sc-seg="${seg}"] .k-seg-opt[data-value="${v}"]`;
const DLG = ".k-mask:not(.is-leave) .k-dlg";
const OK = `${DLG} .k-dlg-acts [data-key="ok"]`;
const CANCEL = `${DLG} .k-dlg-acts [data-key="cancel"]`;
const cloudNavHidden = () => {
  const b = document.querySelector('.st-nav-item[data-sec="cloud"]');
  return !b || b.hidden;
};

// 换掉 cloud-promos.js 的测试数据（不改产品代码）：开页前用 route 拦下这个模块的请求，回一份测试用的数据
const promosSetup = list => async ctx => {
  await ctx.route("**/cloud-promos.js", route => route.fulfill({
    contentType: "text/javascript; charset=utf-8",
    body: `export const CLOUD_PROMOS = ${JSON.stringify(list)};\n`,
  }));
};

module.exports = {
  "云服务器：本机 Windows 窗口里这一类排在「手机远程管理」后面；Linux 和局域网设备看不到，直达地址回第一类": async t => {
    // 本机 Windows 窗口：九类，cloud 紧跟 remote，直达地址留在本类
    let page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".sc");
    const nav = await page.evaluate(() => [...document.querySelectorAll(".st-nav-item")].filter(b => !b.hidden).map(b => b.dataset.sec));
    t.eq(nav, ["tunnels", "download", "java", "storage", "ai", "remote", "cloud", "appearance", "about"], "本机窗口的分类顺序");
    t.eq(await page.evaluate(() => location.hash), "#/settings/cloud", "直达地址应留在本类");

    // Linux 无界面版：这一类不出现，直达 #/settings/cloud 回第一类
    await t.state({ platform: "linux", headless: true });
    page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".st-nav");
    await t.until(() => page.evaluate(() => location.hash === "#/settings/tunnels"), "Linux 上直达地址应回第一类（内网穿透）");
    t.ok(await page.evaluate(cloudNavHidden), "Linux 上不应出现云服务器这一类");

    // 局域网设备打开：同样不出现、回第一类
    await t.state({ platform: "windows", headless: false, local: false });
    page = await t.open("#/settings/cloud");
    await page.waitForSelector(".st-nav");
    await t.until(() => page.evaluate(() => location.hash === "#/settings/tunnels"), "局域网设备上直达地址应回第一类（内网穿透）");
    t.ok(await page.evaluate(cloudNavHidden), "局域网设备上不应出现云服务器这一类");

    // 本机 Windows 普通浏览器（无窗口宿主，如 WebView2 回退）：同样不出现、回第一类
    await t.state({ platform: "windows", headless: false, local: true });
    page = await t.open("#/settings/cloud");
    await page.waitForSelector(".st-nav");
    await t.until(() => page.evaluate(() => location.hash === "#/settings/tunnels"), "本机普通浏览器上直达地址应回第一类（内网穿透）");
    t.ok(await page.evaluate(cloudNavHidden), "本机普通浏览器上不应出现云服务器这一类");

    // macOS 本机（即使模拟窗口宿主）：同样不出现、回第一类
    await t.state({ platform: "darwin", headless: false, local: true });
    page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".st-nav");
    await t.until(() => page.evaluate(() => location.hash === "#/settings/tunnels"), "macOS 上直达地址应回第一类（内网穿透）");
    t.ok(await page.evaluate(cloudNavHidden), "macOS 上不应出现云服务器这一类");

    // 仿真后端顺序同真实后端：Linux 非本机先按 LocalOnly 回 403，Linux 本机再回 400
    await t.state({ platform: "linux", headless: true, local: false });
    const r403 = await fetch(t.url("/api/cloud/servers"), { headers: { "X-Token": "mock" } });
    t.eq(r403.status, 403, "Linux 非本机调用接口应先判仅本机回 403");
    await t.state({ platform: "linux", headless: true, local: true });
    const r400 = await fetch(t.url("/api/cloud/servers"), { headers: { "X-Token": "mock" } });
    t.eq(r400.status, 400, "Linux 本机调用接口应回 400");
  },

  "云服务器：空态、添加一台网址的（公网 http:// 就地拦下、填错标红并聚焦、名称留空用主机名）": async t => {
    await t.state({ cloudServers: [] });
    const page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".sc-empty");
    // 空态：栏正中一颗「添加云服务器」，不显示头部行
    t.ok(await page.evaluate(() => document.querySelector(".sc-hd")?.hidden === true), "空态不应显示头部行");
    t.ok((await page.textContent(".sc-empty")).includes("添加云服务器"), "空态应有一颗「添加云服务器」");

    await page.click(".sc-empty .sc-add");
    await page.waitForSelector(DLG);
    t.eq(await page.textContent(`${DLG} .k-dlg-title`), "添加云服务器", "对话框标题");
    // 地址还没填：保存键看着灰（aria-disabled），仍可点
    t.eq(await page.getAttribute(OK, "aria-disabled"), "true", "地址没填时保存键应看着灰");

    // 公网 http:// 就地拦下：标红、晃一下、光标落过去，对话框不关（保存键灰着仍可点，force 绕过 Playwright 对 aria-disabled 的拦）
    await page.fill(fldIn("url"), "http://203.0.113.10:27333");
    await page.click(OK, { force: true });
    await t.until(() => page.evaluate(() => {
      const f = document.querySelector('[data-sc-f="url"]');
      return f?.classList.contains("is-bad") && f.querySelector(".k-field-lmsg")?.textContent.includes("https");
    }), "公网 http:// 应就地拦下并说明须用 https");
    t.ok(await page.evaluate(() => document.activeElement === document.querySelector('[data-sc-f="url"] .k-field-in')), "光标应落在第一处填错的格上");
    t.ok(await page.evaluate(() => !!document.querySelector(".k-mask:not(.is-leave) .k-dlg")), "拦下时对话框不关");
    t.eq(t.mock.state.cloudServers.length, 0, "拦下时不应存进后端");

    // 数字网段开头的公网域名同样不能绕过 http:// 拦截
    for (const badUrl of ["http://10.example.com:27333", "http://192.168.example.com:27333"]) {
      await page.fill(fldIn("url"), badUrl);
      await page.click(OK, { force: true });
      await t.until(() => page.evaluate(() => {
        const f = document.querySelector('[data-sc-f="url"]');
        return f?.classList.contains("is-bad") && f.querySelector(".k-field-lmsg")?.textContent.includes("https");
      }), `公网域名 ${badUrl} 应被 http:// 规则拦下`);
      t.eq(t.mock.state.cloudServers.length, 0, `${badUrl} 被拦下时不应存进后端`);
    }

    // 局域网地址的 http:// 可以：红字跟着输入清掉
    await page.fill(fldIn("url"), "http://192.168.1.20:27333");
    await t.until(() => page.evaluate(() => !document.querySelector('[data-sc-f="url"]')?.classList.contains("is-bad")), "改成局域网地址后红字应清掉");

    // 名称留空 -> 保存 -> 用地址里的主机名当名称
    await page.click(OK);
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.waitForSelector(".sc-row");
    t.eq(await page.textContent(".sc-row .sc-nm span"), "192.168.1.20", "名称留空应使用地址里的主机名");
    t.eq(await page.textContent(".sc-row .sc-via"), "网址与访问密码", "连接方式显示");
    t.eq(await page.textContent(".sc-row .sc-ad"), "http://192.168.1.20:27333", "地址显示");
    t.eq(await page.textContent(".sc-n"), "1", "台数应为 1");
    t.eq(t.mock.state.cloudServers.length, 1, "仿真后端应存上一台");
    t.eq(t.mock.state.cloudServers[0].method, "url", "存的是网址连法");
    t.eq(t.mock.state.cloudServers[0].name, "192.168.1.20", "后端存的名称是主机名");
  },

  "云服务器：添加一台 SSH 的（主机与用户必填标红聚焦、端口默认 22、.ppk 就地说明、名称留空用主机）": async t => {
    await t.state({ cloudServers: [] });
    const page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".sc-empty");
    await page.click(".sc-empty .sc-add");
    await page.waitForSelector(DLG);

    // 切到「SSH 通道」：下面换成主机 / 端口 / 用户名 / 认证方式
    await page.click(segOpt("via", "ssh"));
    await page.waitForSelector(fldIn("host"));

    // 主机、用户名都空着直接保存：第一处（主机）标红、光标落过去，对话框不关（灰键 force 点）
    await page.click(OK, { force: true });
    await t.until(() => page.evaluate(() => {
      const f = document.querySelector('[data-sc-f="host"]');
      return f?.classList.contains("is-bad") && f.querySelector(".k-field-lmsg")?.textContent.includes("请填写主机");
    }), "主机必填应就地标红");
    t.ok(await page.evaluate(() => document.activeElement === document.querySelector('[data-sc-f="host"] .k-field-in')), "光标应落在主机格上");
    t.ok(await page.evaluate(() => !!document.querySelector(".k-mask:not(.is-leave) .k-dlg")), "填错时对话框不关");

    // 填好主机但用户名仍为空：用户名单独标红、光标落过去，对话框不关且未提交
    await page.fill(fldIn("host"), "198.51.100.24");
    await page.click(OK, { force: true });
    await t.until(() => page.evaluate(() => {
      const f = document.querySelector('[data-sc-f="user"]');
      return f?.classList.contains("is-bad") && f.querySelector(".k-field-lmsg")?.textContent.includes("请填写用户名");
    }), "用户名必填应就地标红");
    t.ok(await page.evaluate(() => document.activeElement === document.querySelector('[data-sc-f="user"] .k-field-in')), "光标应落在用户名格上");
    t.ok(await page.evaluate(() => !!document.querySelector(".k-mask:not(.is-leave) .k-dlg")), "用户名空着时对话框不关");
    t.eq(t.mock.state.cloudServers.length, 0, "用户名空着时不应存进后端");

    // .ppk 结尾的密钥就地说明要先转换成 OpenSSH 格式
    await page.fill(fldIn("user"), "ubuntu");
    await page.fill(fldIn("key"), "C:\\Users\\you\\.ssh\\server.ppk");
    await page.click(OK, { force: true });
    await t.until(() => page.evaluate(() => {
      const f = document.querySelector('[data-sc-f="key"]');
      return f?.classList.contains("is-bad") && f.querySelector(".k-field-lmsg")?.textContent.includes("OpenSSH");
    }), ".ppk 应就地说明要先转换成 OpenSSH 格式");

    // 换成 OpenSSH 格式的密钥路径 -> 保存成功；端口没动，按默认 22 存
    await page.fill(fldIn("key"), "C:\\Users\\you\\.ssh\\id_ed25519");
    await page.click(OK);
    await page.waitForSelector(".k-mask", { state: "detached" });
    await page.waitForSelector(".sc-row");
    t.eq(await page.textContent(".sc-row .sc-nm span"), "198.51.100.24", "名称留空应使用主机");
    t.eq(await page.textContent(".sc-row .sc-via"), "SSH 通道", "连接方式显示");
    t.eq(await page.textContent(".sc-row .sc-ad"), "ubuntu@198.51.100.24", "SSH 地址显示「用户@主机」，端口 22 不带");
    const s = t.mock.state.cloudServers[0];
    t.eq(s.method, "ssh", "存的是 SSH 连法");
    t.eq(s.sshPort, 22, "SSH 端口默认 22");
    t.eq(s.sshUser, "ubuntu", "用户名");
    t.eq(s.sshAuth, "key", "认证方式默认密钥");
    t.eq(s.sshKeyPath, "C:\\Users\\you\\.ssh\\id_ed25519", "私钥文件路径");
  },

  "云服务器：后端回 400 时中文说明显示在表单里、不关表单": async t => {
    // 默认两台示例；添加一台与现有的重名
    const page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".sc-row");
    await page.click(".sc-hd .sc-add");
    await page.waitForSelector(DLG);
    await page.fill(fldIn("name"), "东京 VPS");
    await page.fill(fldIn("url"), "https://198.51.100.99:27333");
    t.allowErrors = true; // 这一下预期后端回 400（重名），浏览器会把 400 记成一条控制台报错
    await page.click(OK);
    await t.until(() => page.evaluate(() => {
      const err = document.querySelector(".k-mask:not(.is-leave) .k-dlg-err");
      return !!err && err.textContent.includes("已存在名为「东京 VPS」的云服务器");
    }), "后端 400 的中文说明应显示在表单里");
    t.ok(await page.evaluate(() => !!document.querySelector(".k-mask:not(.is-leave) .k-dlg")), "400 时不关表单");
    t.eq(t.mock.state.cloudServers.length, 2, "没存成，列表不变");

    // 改名以后保存成功
    await page.fill(fldIn("name"), "备用 VPS");
    await page.click(OK);
    await page.waitForSelector(".k-mask", { state: "detached" });
    await t.until(() => page.evaluate(() => document.querySelectorAll(".sc-row").length === 3), "改名后应保存成功、列表多一台");
    t.eq(t.errors.filter(e => !e.includes("400")).length, 0, "除预期的 400 外不应有其他报错");
  },

  "云服务器：编辑与删除（确认框说清只删本机记录；取消不变，确认后列表少一台）": async t => {
    // 两台示例，其中第一台带已有 publicAddr：只改名称后应保留原公网地址
    await t.state({
      cloudServers: [
        { id: "a1b2c3d4", name: "东京 VPS", method: "url", url: "https://203.0.113.10:27333", rememberPassword: true, publicAddr: "mc.example.com" },
        { id: "e5f6a7b8", name: "杭州 VPS", method: "ssh", sshHost: "198.51.100.24", sshPort: 22, sshUser: "ubuntu", sshAuth: "key", sshKeyPath: "C:\\Users\\you\\.ssh\\id_ed25519", rememberPassword: true },
      ],
    });
    const page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector('.sc-row[data-id="a1b2c3d4"]');
    t.eq(await page.$$eval(".sc-row", els => els.length), 2, "默认应有两台示例");

    // 编辑第一台：表单带出原来的值，改名称后保存，行跟着更新且原有 publicAddr 不丢失
    await page.click('.sc-row[data-id="a1b2c3d4"] .sc-more');
    await page.waitForSelector(".k-menu .k-menu-it");
    await page.click('.k-menu .k-menu-it:has-text("编辑…")');
    await page.waitForSelector(DLG);
    t.eq(await page.textContent(`${DLG} .k-dlg-title`), "编辑云服务器", "编辑对话框标题");
    t.eq(await page.inputValue(fldIn("name")), "东京 VPS", "名称应带出原来的值");
    t.eq(await page.inputValue(fldIn("url")), "https://203.0.113.10:27333", "地址应带出原来的值");
    await page.fill(fldIn("name"), "东京 VPS（改）");
    await page.click(OK);
    await page.waitForSelector(".k-mask", { state: "detached" });
    await t.until(() => page.evaluate(() => document.querySelector('.sc-row[data-id="a1b2c3d4"] .sc-nm span')?.textContent === "东京 VPS（改）"), "编辑后行应更新");
    t.eq(t.mock.state.cloudServers[0].name, "东京 VPS（改）", "仿真后端应更新");
    t.eq(t.mock.state.cloudServers[0].publicAddr, "mc.example.com", "只改名称后应保留原有 publicAddr");

    // 删除第二台：先点取消，列表不变
    await page.click('.sc-row[data-id="e5f6a7b8"] .sc-more');
    await page.waitForSelector(".k-menu .k-menu-it");
    await page.click('.k-menu .k-menu-it:has-text("删除…")');
    await page.waitForSelector(DLG);
    t.ok((await page.textContent(`${DLG} .k-dlg-title`)).includes("杭州 VPS"), "确认框标题应带名称");
    t.ok((await page.textContent(`${DLG} .k-dlg-body`)).includes("不影响服务器上的 MineDeck"), "说明里应写清只删本机记录、不影响服务器上的 MineDeck");
    await page.click(CANCEL);
    await page.waitForSelector(".k-mask", { state: "detached" });
    t.eq(await page.$$eval(".sc-row", els => els.length), 2, "取消后列表不变");

    // 再删一次，这次确认：列表少一台
    await page.click('.sc-row[data-id="e5f6a7b8"] .sc-more');
    await page.waitForSelector(".k-menu .k-menu-it");
    await page.click('.k-menu .k-menu-it:has-text("删除…")');
    await page.waitForSelector(DLG);
    await page.click(OK);
    await t.until(() => page.evaluate(() => document.querySelectorAll(".sc-row").length === 1), "确认删除后列表应少一台");
    t.eq(t.mock.state.cloudServers.length, 1, "仿真后端应少一台");
    t.eq(await page.textContent(".sc-n"), "1", "台数应更新为 1");
  },

  "云服务器：弹窗未关闭就后退离开分类时自动收起表单与确认框": async t => {
    const page = await t.open("#/settings/about", { host: true });
    await page.waitForSelector('.st-nav-item[data-sec="cloud"]');
    await page.click('.st-nav-item[data-sec="cloud"]');
    await page.waitForSelector(".sc-row");

    // 打开添加表单后浏览器后退：表单应随卸载关闭
    await page.click(".sc-hd .sc-add");
    await page.waitForSelector(DLG);
    await page.goBack();
    await t.until(() => page.evaluate(() => location.hash === "#/settings/about"), "后退应回到「关于与其他」");
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 再切回云服务器，打开删除确认框后浏览器后退：确认框同样应关闭
    await page.click('.st-nav-item[data-sec="cloud"]');
    await page.waitForSelector('.sc-row[data-id="a1b2c3d4"]');
    await page.click('.sc-row[data-id="a1b2c3d4"] .sc-more');
    await page.waitForSelector(".k-menu .k-menu-it");
    await page.click('.k-menu .k-menu-it:has-text("删除…")');
    await page.waitForSelector(DLG);
    await page.goBack();
    await t.until(() => page.evaluate(() => location.hash === "#/settings/about"), "再次后退应回到「关于与其他」");
    await page.waitForSelector(".k-mask", { state: "detached" });
  },

  "云服务器：空态推广卡片——只显示合法 https 链接的项，「广告」标签带悬停说明，点「前往了解」交给宿主打开": async t => {
    await t.state({ cloudServers: [] });
    const page = await t.open("#/settings/cloud", { host: true, setup: promosSetup([
      { id: "a", name: "甲云", desc: "甲的介绍", url: "https://example.com/a" },
      { id: "b", name: "乙云", desc: "乙的介绍", url: "https://example.com/b" },
      { id: "c", name: "丙云", desc: "丙的介绍", url: "" },
      { id: "d", name: "丁云", desc: "丁的介绍", url: "http://example.com/d" },
    ]) });
    await page.waitForSelector(".sc-empty");
    // 两项 https、一项空链接、一项 http://：只出两张卡
    await page.waitForSelector(".sc-promo-card");
    t.eq(await page.$$eval(".sc-promo-card", els => els.length), 2, "一共两张卡");
    t.eq(await page.$$eval(".sc-promo-card .sc-promo-name", els => els.map(e => e.textContent)), ["甲云", "乙云"], "只显示两项合法 https 链接的卡片");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "1280×800 下整页不出竖向滚动条");
    // 小标题 + 右边「广告」标签
    t.eq(await page.textContent(".sc-promo-title"), "云服务器提供商", "小标题");
    t.eq(await page.textContent(".sc-promo-ad"), "广告", "「广告」标签");
    // 悬停「广告」标签：返佣说明
    await page.hover(".sc-promo-ad");
    await page.waitForSelector(".k-tip.is-on");
    const tip = await page.textContent(".k-tip");
    t.ok(tip.includes("推广返佣") && tip.includes("不影响购买价格"), "悬停写返佣说明：" + tip);
    // 点「前往了解」：交给宿主打开（window.__host 记下 hostOpenURL），程序里不跳转
    await page.click('.sc-promo-card:has-text("甲云") .sc-promo-go');
    await t.until(() => page.evaluate(() => window.__host.includes("hostOpenURL https://example.com/a")), "「前往了解」交给宿主打开");
    t.eq(await page.evaluate(() => location.hash), "#/settings/cloud", "程序里不跳转");
    await page.click('.sc-promo-card:has-text("乙云") .sc-promo-go');
    await t.until(() => page.evaluate(() => window.__host.includes("hostOpenURL https://example.com/b")), "第二张卡也交给宿主打开");
  },

  "云服务器：空态推广——产品自带的推广数据每项都是合法 https 链接、编号不重复，空着时全部显示出来": async t => {
    // 守住 cloud-promos.js：以后改链接时打错（http://、漏了协议、编号重复）这里就挡下来，不会悄悄少一张卡
    await t.state({ cloudServers: [] });
    const page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".sc-empty");
    const data = await page.evaluate(async () => (await import("./js/pages/settings/cloud-promos.js")).CLOUD_PROMOS);
    t.ok(Array.isArray(data) && data.length > 0, "推广数据不为空");
    for (const p of data) {
      let ok = false;
      try { const u = new URL(p.url); ok = u.protocol === "https:" && !!u.hostname; } catch { ok = false; }
      t.ok(ok, `${p.name} 的链接应是合法 https：${p.url}`);
      t.ok(!!p.name && !!p.desc, `${p.id} 要有名字和介绍`);
    }
    t.eq(new Set(data.map(p => p.id)).size, data.length, "编号不重复");
    await page.waitForSelector(".sc-promo:not([hidden])");
    t.eq(await page.$$eval(".sc-promo-card", els => els.length), data.length, "每一项都出一张卡");
  },

  "云服务器：空态推广——列表还没读回来、或者读失败时不出（已经登记了云服务器的用户不该看到广告闪一下）": async t => {
    // Codex 12-20 复审：页面先按空列表画一次，列表读得慢时推广卡片会闪出来，读失败时会一直留着
    await t.state({ cloudServers: [{ id: "a1b2c3d4", name: "东京 VPS", method: "url", url: "https://203.0.113.10:27333", rememberPassword: true }] });
    let release, pending = false;
    const gate = new Promise(r => { release = r; });
    let page = await t.open("#/settings/cloud", { host: true, setup: async p => {
      await promosSetup([{ id: "a", name: "甲云", desc: "甲的介绍", url: "https://example.com/a" }])(p);
      await p.route("**/api/cloud/servers", async r => { if (r.request().method() === "GET") { pending = true; await gate; } return r.continue(); });
    } });
    await page.waitForSelector(".sc-col");
    await t.until(() => pending, "列表读取请求已发出，响应仍在等待");
    t.eq(await page.$$eval(".sc-promo-card", els => els.filter(e => e.offsetParent !== null).length), 0, "列表还没读回来时不出推广卡片");
    release();
    await page.waitForSelector(".sc-row");
    t.eq(await page.$$eval(".sc-promo-card", els => els.filter(e => e.offsetParent !== null).length), 0, "读回来有云服务器，推广卡片不出");

    // 列表读失败：也不出
    t.allowStatus(500); // 读失败会在控制台记一条、弹一条提示
    await t.state({ cloudServers: [] });
    page = await t.open("#/settings/cloud", { host: true, setup: async p => {
      await promosSetup([{ id: "a", name: "甲云", desc: "甲的介绍", url: "https://example.com/a" }])(p);
      await p.route("**/api/cloud/servers", r => r.request().method() === "GET"
        ? r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "模拟读失败" }) })
        : r.continue());
    } });
    await page.waitForSelector(".sc-col");
    await page.waitForSelector('.k-toast.is-err:has-text("模拟读失败")');
    t.eq(await page.$$eval(".sc-promo-card", els => els.filter(e => e.offsetParent !== null).length), 0, "列表读失败时推广卡片不出");
  },

  "云服务器：空态推广——一项合法链接都没有时整块不出；加了一台云服务器以后这一块也不出": async t => {
    // 空链接、http://、ftp:// 都不算：整块不出
    await t.state({ cloudServers: [] });
    let page = await t.open("#/settings/cloud", { host: true, setup: promosSetup([
      { id: "a", name: "甲云", desc: "甲的介绍", url: "" },
      { id: "b", name: "乙云", desc: "乙的介绍", url: "http://example.com/b" },
      { id: "c", name: "丙云", desc: "丙的介绍", url: "ftp://example.com/c" },
    ]) });
    await page.waitForSelector(".sc-empty");
    t.eq(await page.$$eval(".sc-promo", els => els.length), 0, "没有合法 https 链接时整块不出");
    t.ok((await page.textContent(".sc-empty")).includes("添加云服务器"), "空态的「添加云服务器」键还在");

    // 有合法链接、但列表里已经有一台云服务器：空态藏起来，推广块跟着不出
    await t.state({ cloudServers: [{ id: "a1b2c3d4", name: "东京 VPS", method: "url", url: "https://203.0.113.10:27333", rememberPassword: true }] });
    page = await t.open("#/settings/cloud", { host: true, setup: promosSetup([
      { id: "a", name: "甲云", desc: "甲的介绍", url: "https://example.com/a" },
    ]) });
    await page.waitForSelector(".sc-row");
    t.eq(await page.evaluate(() => document.querySelector(".sc-empty")?.hidden), true, "有云服务器时空态藏起来");
    t.eq(await page.$$eval(".sc-promo-card", els => els.filter(e => e.offsetParent !== null).length), 0, "推广卡片不显示");
  },
};
