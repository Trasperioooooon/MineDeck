// 云服务器外壳（标题栏切换胶囊、标题栏下面的框与连接状态卡，js/shell/cloud.js；草图 design-system/redesign/cloud.js）：
// 胶囊的出现条件、切台流程与各状态卡、连上以后的框与 sandbox、本机页面藏起来不销毁、框里 minedeck:open-url 消息、
// 切回本机与 leave、状态轮询、设置里每行的「连接 / 切换」键、SSH 连法的九种状态卡（契约 docs/计划/2026-12-19-云服务器SSH连法-契约.md）。
// 仿真接口见 server.js 的 cloudHandler 那一段。用例名都带「云服务器外壳」，跑法：node tests/run.js 云服务器外壳
"use strict";
const { waitForMotion } = require("./motion");


const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });

// 两台示例（同 server.js 的初始数据）
const SERVERS = [
  { id: "a1b2c3d4", name: "东京 VPS", method: "url", url: "https://203.0.113.10:27333", rememberPassword: true },
  { id: "e5f6a7b8", name: "杭州 VPS", method: "ssh", sshHost: "198.51.100.24", sshPort: 22, sshUser: "ubuntu", sshAuth: "key", sshKeyPath: "C:\\Users\\you\\.ssh\\id_ed25519", rememberPassword: true },
];
const TOKYO = "a1b2c3d4";
const HZ = "e5f6a7b8"; // 杭州 VPS（SSH 连法）

// 指纹展示：大写、两位一组冒号分隔、分两行（同 cloud.js 的 fmtFingerprint）
const fmtFP = fp => {
  const groups = fp.toUpperCase().match(/../g) || [];
  const half = Math.ceil(groups.length / 2);
  return groups.slice(0, half).join(":") + (groups.length > half ? "\n" + groups.slice(half).join(":") : "");
};

const pillVisible = page => page.evaluate(() => {
  const p = document.querySelector(".cs-pill");
  return !!p && !p.hidden;
});
const pillName = page => page.evaluate(() => document.querySelector(".cs-pill .cs-pill-nm")?.textContent || "");
const overlayHidden = page => page.evaluate(() => {
  const o = document.querySelector(".cs-overlay");
  return !o || o.hidden;
});
const cardTitle = page => page.evaluate(() => document.querySelector(".cs-card-title")?.textContent || "");

// 点胶囊、在菜单里挑一项（"本机" 或服务器名）
async function pickFromMenu(page, name) {
  await page.click(".cs-pill");
  await page.waitForSelector(".cs-menu");
  await page.click(`.cs-menu .cs-mi:has-text("${name}")`);
}

// 点开胶囊菜单、读出所有项的文字（先关掉可能开着的旧菜单，免得点胶囊变成收菜单；读完菜单留着开着）
async function menuItems(page) {
  if (await page.evaluate(() => !!document.querySelector(".cs-menu"))) await page.keyboard.press("Escape");
  await page.click(".cs-pill");
  await page.waitForSelector(".cs-menu");
  return page.$$eval(".cs-menu .cs-mi .cs-mi-n", els => els.map(e => e.textContent));
}

// 开窗口版页面、等胶囊出现
async function openWithPill(t, hash = "#/", o = {}) {
  const page = await t.open(hash, { host: true, ...o });
  await ready(page);
  await t.until(() => pillVisible(page), "胶囊出现", 5000);
  return page;
}

// 里面装真的界面（嵌入模式）、停在文件管理上：切到 name 这台，返回里面那一页的 frame。
// 不给 far 时两边是同一个后端；far 是另一个端口的仿真后端，两边不同源，和真的一样（开页时带上 FAR_TOKEN，里面才算登录着）
const REMOTE = "机械动力整合包";
const FAR_TOKEN = { setup: ctx => ctx.addInitScript(() => { try { localStorage.setItem("amh_token", "mock"); } catch { /* 空白页不给存 */ } }) };
async function openRemoteFiles(t, page, name, far) {
  await t.state({ cloudEntry: `${far ? far.url.replace(/\/$/, "") : ""}/?embed=cloud#/inst/${encodeURIComponent(REMOTE)}/files` });
  await pickFromMenu(page, name);
  let frame = null;
  await t.until(() => {
    frame = page.frames().find(f => f !== page.mainFrame() && f.url().includes("embed=cloud"));
    return !!frame;
  }, "里面的页面出现", 5000);
  await frame.waitForSelector(".fm-list .fm-row[data-n]", { timeout: 8000 });
  await waitForMotion(frame, ".fm-col");
  return frame;
}
// 在一页（本机那一页或者里面的 frame）的文件管理里传两个文件，停在传完第一个的样子
async function uploadHalf(t, at, names) {
  await t.state({ files: { uploadHold: 1 } });
  await at.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", names.map(n => ({ name: n, mimeType: "text/plain", buffer: Buffer.from(n) })));
  await at.click('#dialogs [data-key="ok"]');
  await t.until(() => !!t.mock.state.files.uploadGo, "上传停在半路");
  await at.waitForFunction(() => !document.querySelector("#dialogs .k-dlg"));
}
// 上传到根文件夹会占用服务器。要在上传期间编辑，选不会占用服务器的 config 文件夹。
async function openConfig(at) {
  await at.click('.fm-row[data-n="config"] .fm-nm');
  await at.waitForSelector('.fm-row[data-n="fml.toml"]');
  await waitForMotion(at, ".fm-col, .fm-acts, .fm-crumb");
}
// 在一页的文件管理里改一个文件、不保存
const DRAFT = "eula=true\n# 没保存的一行\n";
async function editDraft(at, text = DRAFT, name = "eula.txt") {
  await at.click(`.fm-row[data-n="${name}"] .fm-nm`);
  await at.waitForSelector(".fm-ed .px-ed");
  await at.fill(".px-ed", text);
  await at.waitForSelector(".k-sbar.is-dirty");
}
// 外层正开着的框：[正文, 几颗键, 焦点在哪颗上]
const boxLook = page => page.evaluate(() => {
  const d = document.querySelector("#dialogs .k-mask:not(.is-leave):not(.cs-deferred) .k-dlg");
  return d && [d.querySelector(".k-dlg-body").textContent, [...d.querySelectorAll(".k-dlg-acts .k-btn")].map(b => b.textContent), document.activeElement.textContent];
});
const cutUpload = (t, first) => t.until(() => { const u = t.mock.state.files.uploads.slice(-1)[0]; return u && u.cut === true && u.names[0] === first; }, `${first} 那一次上传断了`);
// 一页里开着的框（不算正在收的）叫什么；没有是空串
const boxOf = at => at.evaluate(() => (document.querySelector("#dialogs .k-mask:not(.is-leave):not(.cs-deferred) .k-dlg-title") || {}).textContent || "");
const waitBox = (t, at, title) => t.until(async () => (await boxOf(at)) === title, `框「${title}」`);
const pressBox = (at, key) => at.click(`#dialogs .k-mask:not(.is-leave) [data-key="${key}"]`);
const hostCalls = page => page.evaluate(() => window.__host.filter(x => /Close|Quit|Hide/.test(x)));
const clearHost = page => page.evaluate(() => { window.__host.length = 0; });
const heldNow = page => page.evaluate(() => window.__held[window.__held.length - 1]);
// 照宿主的规矩关一次窗、从托盘退一次（cmd/minedeck/tray_windows.go 的 onClose、onTrayQuit，真的判断由那边的 Go 用例盯着）：
// 有服务器在运行（只算关窗）、或者页面报过有离开就会中断的事，来问页面；都没有就直接退出
const hostClose = (page, o) => page.evaluate(({ running = 0, quit = false }) => {
  if (window.__held[window.__held.length - 1] || (running > 0 && !quit)) window.__mdCloseAsk({ tray: true, running, quit });
  else window.__host.push("宿主直接退出");
}, o);
// 切到东京，框里是仿真后端的测试页：它自己什么都不报，由用例替它发消息。返回那个 frame
async function openEntry(t, page) {
  await pickFromMenu(page, "东京 VPS");
  let frame = null;
  await t.until(() => !!(frame = page.frames().find(f => f !== page.mainFrame() && f.url().includes("/__test/cloud-entry"))), "里面的测试页出现");
  await frame.waitForSelector("#cs-open-url");
  return frame;
}
// 替框里那一页给外层发一条消息，字段同 core/host.js 的 reportHeld、watchUnsaved
const postFromFrame = (frame, type, o) => frame.evaluate(m => parent.postMessage(m, "*"), { type: "minedeck:" + type, ...o });
// 像人一样停一下再动手。按页面自己的时钟等：机器忙的时候，框里在这以前发出的消息也已经处理完
const pause = (page, ms = 300) => page.evaluate(n => new Promise(r => setTimeout(r, n)), ms);
// 一种离开的办法最多试 times 次，返回第几次走成的，都没成是 0。
// 像人一样：看到确认框以后停 300 毫秒才点，里面那一页在这段时间里报的失败来得及先到。答了「离开」还要问服务器停不停的，同样停一下再点「停止服务器并退出」。
// 框没了、人还在原处，就是这一次被撤销了，接着试下一次
async function leaveWithin(page, times, start, done) {
  const press = () => page.evaluate(() => document.querySelector('#dialogs .k-mask:not(.is-leave):not(.cs-deferred) :is([data-key="leave"], [data-key="quit"])')?.click());
  for (let n = 1; n <= times; n++) {
    await start();
    for (const t0 = Date.now(); await boxOf(page) && Date.now() - t0 < 5000;) {
      await pause(page);
      await press(); // 框已经被收掉时，这一下什么都点不到
    }
    if (await done()) return n;
  }
  return 0;
}
// 标题栏的 × 接到上面那一套：hostWinClose 投一条关窗消息，宿主随后处理
const wireClose = (page, running) => page.evaluate(n => {
  window.hostWinClose = () => { window.__host.push("hostWinClose"); setTimeout(() => {
    if (window.__held[window.__held.length - 1] || n > 0) window.__mdCloseAsk({ tray: true, running: n, quit: false });
    else window.__host.push("宿主直接退出");
  }); };
}, running);

module.exports = {
  "云服务器外壳：一台都没登记时胶囊照样出现（菜单里是「本机」和「添加云服务器…」，点它去设置）；Linux、局域网设备和普通浏览器上没有": async t => {
    // Linux 无界面版（即使模拟窗口宿主）：不出现，也不该去请求接口（400 会进控制台报错，最后统一检查）
    await t.state({ cloudServers: SERVERS, platform: "linux", headless: true });
    let page = await t.open("#/", { host: true });
    await ready(page);
    await page.waitForTimeout(400);
    t.ok(await page.evaluate(() => { const p = document.querySelector(".cs-pill"); return !p || p.hidden; }), "Linux 上不应出现胶囊");

    // 局域网设备打开（local: false）：不出现
    await t.state({ platform: "windows", headless: false, local: false });
    page = await t.open("#/", { host: true });
    await ready(page);
    await page.waitForTimeout(400);
    t.ok(await page.evaluate(() => { const p = document.querySelector(".cs-pill"); return !p || p.hidden; }), "局域网设备上不应出现胶囊");

    // 本机普通浏览器（没有窗口宿主）：不出现
    await t.state({ local: true });
    page = await t.open("#/");
    await ready(page);
    await page.waitForTimeout(400);
    t.ok(await page.evaluate(() => !document.querySelector(".cs-pill")), "普通浏览器里不应出现胶囊");

    // 一台都没登记：条件成立胶囊就一直显示，菜单里是「本机」（打勾）和「添加云服务器…」。
    // 放在最后：点「添加云服务器…」会跳到设置页、那里还有列表请求在飞，之后不能再换仿真状态（会撞上 Linux 的 400）
    await t.state({ cloudServers: [] });
    page = await t.open("#/", { host: true });
    await ready(page);
    await t.until(() => pillVisible(page), "一台都没登记时胶囊出现", 5000);
    t.eq(await pillName(page), "本机", "胶囊显示「本机」");
    t.eq(await menuItems(page), ["本机", "添加云服务器…"], "菜单里是「本机」和「添加云服务器…」");
    t.eq(await page.$$eval('.cs-menu .cs-mi[aria-checked="true"] .cs-mi-n', els => els.map(e => e.textContent)), ["本机"], "「本机」打勾");
    // 点「添加云服务器…」：关菜单、切回本机，再去 #/settings/cloud
    await page.click('.cs-menu .cs-mi:has-text("添加云服务器…")');
    await t.until(() => page.evaluate(() => location.hash === "#/settings/cloud"), "点「添加云服务器…」去 #/settings/cloud");
    await t.until(() => page.evaluate(() => !document.querySelector(".cs-menu")), "菜单关掉了");
  },

  "云服务器外壳：有云服务器时菜单照旧（「本机」、各台、「管理云服务器…」，没有「添加云服务器…」项）": async t => {
    const page = await openWithPill(t);
    t.eq(await pillName(page), "本机", "胶囊显示「本机」");
    const items = await menuItems(page);
    t.eq(items, ["本机", "东京 VPS", "杭州 VPS", "管理云服务器…"], "菜单照旧：本机、各台、管理云服务器…");
    t.ok(!items.some(x => x.includes("添加云服务器")), "有云服务器时没有「添加云服务器…」项");
    await page.keyboard.press("Escape");
  },

  "云服务器外壳：本机还没走完首次引导时不出胶囊，走完引导以后不用刷新页面就出现（契约 12-19 第 3 条）": async t => {
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } }); // 云服务器列表用初始的两台
    const page = await t.open("#/", { host: true });
    await page.waitForSelector(".wl-page");
    await page.waitForTimeout(400); // 等程序信息与列表请求落定
    t.ok(await page.evaluate(() => { const p = document.querySelector(".cs-pill"); return !p || p.hidden; }), "没走完首次引导时不应出现胶囊");

    // 走完引导（同意协议、写配置、进首页）：不用刷新页面，胶囊出现
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector("#dock:not([hidden])");
    await t.until(() => pillVisible(page), "走完引导以后胶囊出现（没有刷新页面）", 5000);
    t.eq(await pillName(page), "本机", "胶囊显示「本机」");
  },

  "云服务器外壳：引导里排除项那一页还开着时也不出胶囊（同意协议后进那一页、启动直接进那一页两种），点「跳过」走完以后才出现（12-19 Codex 审查）": async t => {
    const DF = ["D:\\MineDeck\\runtimes\\frpc", "D:\\MineDeck\\cache\\frpc", "D:\\MineDeck\\MineDeck.exe"];
    const hidden = page => page.evaluate(() => { const p = document.querySelector(".cs-pill"); return !p || p.hidden; });
    // 一：新用户同意协议以后进排除项那一页
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    let page = await t.open("#/", { host: true, defender: DF });
    await page.waitForSelector(".wl-page");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector('[data-wl="skip"]:not(.is-off)');
    await page.waitForTimeout(400);
    t.ok(await hidden(page), "同意协议以后、排除项那一页还开着时不出胶囊");
    await page.click('[data-wl="skip"]');
    await page.waitForSelector("#dock:not([hidden])");
    await t.until(() => pillVisible(page), "点「跳过」走完引导以后胶囊出现", 5000);
    // 二：同意过协议、启动时直接进排除项那一页
    await t.state({ onboarded: true, defenderAsk: "pending", stage5: { tosVersion: 2 } });
    page = await t.open("#/", { host: true, defender: DF });
    await page.waitForSelector('[data-wl="skip"]:not(.is-off)');
    await page.waitForTimeout(400);
    t.ok(await hidden(page), "启动直接进排除项那一页时不出胶囊");
    await page.click('[data-wl="skip"]');
    await page.waitForSelector("#dock:not([hidden])");
    await t.until(() => pillVisible(page), "点「跳过」以后胶囊出现", 5000);
  },

  "云服务器外壳：引导保存失败带着报错进了首页、再从设置里连到云服务器时，胶囊照样在，能切回本机（12-19 Codex 审查）": async t => {
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    const page = await t.open("#/", { host: true });
    await page.waitForSelector(".wl-page");
    // 第一次保存配置失败
    let failed = false;
    await page.route("**/api/config", route => {
      if (route.request().method() === "PUT" && !failed) { failed = true; return route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "磁盘写入失败" }) }); }
      return route.continue();
    });
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector("#dock:not([hidden])", { timeout: 8000 });
    t.ok(failed, "引导的那次保存确实失败了");
    t.errors = t.errors.filter(e => !e.includes("status of 500")); // 预期的那一条 500
    t.ok(await page.evaluate(() => { const p = document.querySelector(".cs-pill"); return !p || p.hidden; }), "引导没走完时本机不出胶囊");
    // 从设置里连到东京。先等首页装好：路由正要落到首页的那一刻改地址栏，会被它写回 #/，设置页就不来了
    await page.waitForSelector("#pages > .pg:not([inert]) .hm-hd");
    await page.evaluate(() => { location.hash = "#/settings/cloud"; });
    await page.waitForSelector(`.sc-row[data-id="${TOKYO}"] .sc-conn`);
    await page.click(`.sc-row[data-id="${TOKYO}"] .sc-conn`);
    await page.waitForSelector(".cs-iframe");
    await t.until(() => pillVisible(page), "正看着云服务器时胶囊在", 5000);
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "能切回本机");
  },

  "云服务器外壳：胶囊与菜单（本机、各台带状态点、管理云服务器…）；证书核对卡指纹分组显示、信任后连上装框": async t => {
    const FP = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
    await t.state({ cloudConn: { [TOKYO]: { connect: "certUnknown", seenFingerprint: FP } } });
    const page = await openWithPill(t);

    // 本机时胶囊是淡字「本机」
    t.eq(await pillName(page), "本机", "本机时胶囊显示「本机」");
    t.ok(await page.evaluate(() => !document.querySelector(".cs-pill").classList.contains("cs-remote")), "本机时不是强调色浅底");

    // 点开菜单：本机、每台云服务器、管理云服务器…
    await page.click(".cs-pill");
    await page.waitForSelector(".cs-menu");
    const items = await page.$$eval(".cs-menu .cs-mi .cs-mi-n", els => els.map(e => e.textContent));
    t.eq(items, ["本机", "东京 VPS", "杭州 VPS", "管理云服务器…"], "菜单项");
    t.eq(await page.$$eval(".cs-menu .cs-dot", els => els.length), 2, "每台云服务器带状态小点");
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector(".cs-menu")), "Esc 收起菜单");

    // 切到东京 VPS：证书核对卡
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "核对「东京 VPS」的证书", "证书核对卡出现");
    // 指纹：大写、两位一组冒号分隔、分两行
    t.eq(await page.textContent(".cs-card .cs-code"), fmtFP(FP), "指纹按大写两位一组冒号分隔、分两行显示");
    // 胶囊换成这台的样子
    t.eq(await pillName(page), "东京 VPS", "胶囊显示现在管的是哪台");
    t.ok(await page.evaluate(() => document.querySelector(".cs-pill").classList.contains("cs-remote")), "换到云服务器以后是强调色浅底");

    // 信任并连接 → 连上 → 标题栏下面铺框
    await page.click('.cs-card-acts .k-btn:has-text("信任并连接")');
    await page.waitForSelector(".cs-iframe");
    const f = await page.evaluate(() => {
      const el = document.querySelector(".cs-iframe");
      return { sandbox: el.getAttribute("sandbox"), src: el.getAttribute("src") };
    });
    t.eq(f.sandbox, "allow-scripts allow-same-origin allow-forms allow-downloads", "框带 sandbox，不给顶层跳转和弹窗");
    t.ok(f.src.includes("/__test/cloud-entry"), "框的 src 是 entry 给的一次性地址");
    t.ok(await page.evaluate(() => document.querySelector(".cs-card-layer").hidden), "连上以后状态卡收起");
    // cert 传的是原样的 seenFingerprint（不传展示用的分组格式）
    const certOp = t.mock.state.cloudOps.find(o => o.op === "cert");
    t.eq(certOp && certOp.fingerprint, FP, "cert 传原样的 seenFingerprint");

    // 本机页面还在，只是藏起来（不销毁）
    const local = await page.evaluate(() => ({
      on: document.body.classList.contains("cs-on"),
      vis: getComputedStyle(document.getElementById("pages")).visibility,
      pg: document.querySelectorAll("#pages > .pg").length,
      inert: document.getElementById("pages").inert,
    }));
    t.eq([local.on, local.vis, local.pg > 0, local.inert], [true, "hidden", true, true], "本机页面藏起来但不销毁");
  },

  "云服务器外壳：证书变了卡并列显示新旧指纹、「仍然信任」是危险键、默认焦点在「切回本机」": async t => {
    const OLD = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa";
    const NEW = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb";
    await t.state({ cloudConn: { [TOKYO]: { connect: "certChanged", savedFingerprint: OLD, seenFingerprint: NEW } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "「东京 VPS」的证书已变更", "证书变了卡出现");

    const codes = await page.$$eval(".cs-card .cs-code", els => els.map(e => e.textContent));
    t.eq(codes, [fmtFP(OLD), fmtFP(NEW)], "并列显示上次记录和本次的指纹");
    const labels = await page.$$eval(".cs-card .cs-lb", els => els.map(e => e.textContent));
    t.ok(labels.includes("上次记录") && labels.includes("本次"), "两个指纹各有小标题");

    // 「仍然信任」是危险键；默认不信任：焦点落在「切回本机」
    const dgr = await page.evaluate(() => {
      const b = [...document.querySelectorAll(".cs-card-acts .k-btn")].find(x => x.textContent === "仍然信任");
      return b ? b.className : "";
    });
    t.ok(dgr.includes("k-btn-dgr"), "「仍然信任」是危险键");
    t.eq(await page.evaluate(() => document.activeElement && document.activeElement.textContent), "切回本机", "默认焦点落在「切回本机」");

    // 点「仍然信任」→ 连上装框
    await page.click('.cs-card-acts .k-btn:has-text("仍然信任")');
    await page.waitForSelector(".cs-iframe");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "cert").length, 1, "调了一次 cert");
  },

  "云服务器外壳：密码卡（记住开关默认取 rememberPassword）、空密码拦下、密码错提示、输对连上": async t => {
    await t.state({
      cloudServers: [{ id: TOKYO, name: "东京 VPS", method: "url", url: "https://203.0.113.10:27333", rememberPassword: false }],
      cloudConn: { [TOKYO]: { password: "pw-correct-123" } },
    });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "登录「东京 VPS」", "密码卡出现");

    // 记住访问密码开关默认取这台的 rememberPassword（这里是 false → 关着）
    t.eq(await page.getAttribute(".cs-card .k-sw", "aria-checked"), "false", "记住开关默认取这台的 rememberPassword");

    // 切台流程自己已经发过一次 connect（正是它拿到 needPassword 的）；空密码点「连接」应被拦下，不再发请求
    const connectsBefore = t.mock.state.cloudOps.filter(o => o.op === "connect").length;
    t.eq(connectsBefore, 1, "切台流程发过一次 connect");
    await page.click('.cs-card-acts .k-btn:has-text("连接")', { force: true });
    await page.waitForTimeout(250);
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, connectsBefore, "密码为空时不发连接请求");

    // 输错密码 → badPassword：框下说清密码不对
    await page.fill(".cs-card .cs-in", "wrong-pw");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(() => page.evaluate(() => (document.querySelector(".cs-msg") || {}).textContent.includes("访问密码错误")), "密码错的提示出现");
    const ops1 = t.mock.state.cloudOps.filter(o => o.op === "connect");
    t.eq(ops1.length, connectsBefore + 1, "输错密码发了一次连接请求");
    t.eq(ops1[ops1.length - 1].hasPassword, true, "请求带了密码");

    // 输对密码、打开「记住访问密码」→ 连上装框，请求带上 remember
    await page.fill(".cs-card .cs-in", "pw-correct-123");
    await page.click(".cs-card .k-sw");
    t.eq(await page.getAttribute(".cs-card .k-sw", "aria-checked"), "true", "开关打开");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await page.waitForSelector(".cs-iframe");
    const ops2 = t.mock.state.cloudOps.filter(o => o.op === "connect");
    t.eq(ops2.length, connectsBefore + 2, "输对密码又发了一次连接请求");
    t.eq(ops2[ops2.length - 1].remember, true, "连接请求带上 remember 开关");
  },

  "云服务器外壳：限流倒计时期间连接键不可点，倒计时结束后可用": async t => {
    await t.state({ cloudConn: { [TOKYO]: { connect: "rateLimited", retryAfter: 2 } } });
    const page = await openWithPill(t, "#/", { setup: ctx => ctx.clock.install() });
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "登录尝试过多", "限流卡出现");

    const r1 = await page.evaluate(() => {
      const b = [...document.querySelectorAll(".cs-card-acts .k-btn")].find(x => x.textContent === "重试");
      return { disabled: b && b.disabled, count: (document.querySelector(".cs-count-num") || {}).textContent || "" };
    });
    t.eq(r1.disabled, true, "倒计时期间重试键不可点");
    t.ok(/^\d+:\d{2}$/.test(r1.count), `倒计时显示 mm:ss（实际 ${r1.count}）`);

    // 倒计时没走完时点也不行（disabled 的键点不出事件）
    await page.click('.cs-card-acts .k-btn:has-text("重试")', { force: true }).catch(() => {});
    await page.waitForTimeout(200);
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, 1, "倒计时期间点重试不发请求（只有最初那次 connect）");

    // 倒计时结束（2 秒）后键可用
    await page.clock.fastForward(2000);
    await t.until(() => page.evaluate(() => {
      const b = [...document.querySelectorAll(".cs-card-acts .k-btn")].find(x => x.textContent === "重试");
      return !!b && !b.disabled;
    }), "倒计时结束后重试键可用", 8000);
  },

  "云服务器外壳：密码错且带 retryAfter 时写「请等待 N 秒后重试」倒计时、连接键到点前不能点；不带时和现在一样（契约 12-19 第 1 条）": async t => {
    await t.state({ cloudConn: { [TOKYO]: { password: "pw-correct-123", badRetryAfter: 2 } } });
    const page = await openWithPill(t, "#/", { setup: ctx => ctx.clock.install() });
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "登录「东京 VPS」", "密码卡出现");
    // 输错密码 → badPassword 带 retryAfter
    await page.fill(".cs-card .cs-in", "wrong-pw");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(() => page.evaluate(() => !!document.querySelector(".cs-card .cs-wait")), "「请等待 N 秒后重试」出现");
    const look = () => page.evaluate(() => {
      const b = [...document.querySelectorAll(".cs-card-acts .k-btn")].find(x => x.textContent === "连接");
      return { wait: (document.querySelector(".cs-card .cs-wait") || {}).textContent || "", disabled: b ? b.disabled : null };
    });
    const r1 = await look();
    t.ok(/^请等待 [12] 秒后重试$/.test(r1.wait), `「访问密码错误」下面写「请等待 N 秒后重试」并倒数（实际「${r1.wait}」）`);
    t.eq(r1.disabled, true, "倒计时期间「连接」键不能点");
    // 输入框照常能输
    await page.fill(".cs-card .cs-in", "still-typing");
    t.eq(await page.inputValue(".cs-card .cs-in"), "still-typing", "倒计时期间输入框照常能输");
    // 倒计时期间点「连接」不发请求（disabled 的键点不出事件）
    const n0 = t.mock.state.cloudOps.filter(o => o.op === "connect").length;
    await page.click('.cs-card-acts .k-btn:has-text("连接")', { force: true }).catch(() => {});
    await page.waitForTimeout(200);
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, n0, "倒计时期间点连接不发请求");
    // 数到 0：那行字消失、键恢复
    await page.clock.fastForward(2000);
    await t.until(async () => {
      const r = await look();
      return r.wait === "" && r.disabled === false;
    }, "数到 0 那行字消失、键恢复", 8000);

    // 还在等的时候切回本机再回来：直接给密码卡继续倒数，不提前去连（12-19 Codex 审查）
    await t.state({ cloudConn: { [TOKYO]: { badRetryAfter: 3 } } });
    await page.fill(".cs-card .cs-in", "wrong-pw-2");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(() => page.evaluate(() => !!document.querySelector(".cs-card .cs-wait")), "又输错，又要等");
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "切回本机");
    const n1 = t.mock.state.cloudOps.filter(o => o.op === "connect").length;
    await pickFromMenu(page, "东京 VPS");
    await t.until(() => page.evaluate(() => !!document.querySelector(".cs-card .cs-wait")), "切回来直接是还在倒数的密码卡");
    t.eq((await look()).disabled, true, "切回来键仍不能点");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, n1, "切回来没有提前去连");
    await page.clock.fastForward(3000);
    await t.until(async () => { const r = await look(); return r.wait === "" && r.disabled === false; }, "到点以后键恢复", 8000);

    // 不带 retryAfter 时和现在一样：没有那行字、键能点
    await t.state({ cloudConn: { [TOKYO]: { badRetryAfter: 0 } } });
    await page.fill(".cs-card .cs-in", "wrong-again");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(() => page.evaluate(() => (document.querySelector(".cs-card .cs-msg") || {}).textContent.includes("访问密码错误")), "又输错一次");
    const r2 = await look();
    t.eq(r2.wait, "", "不带 retryAfter 时没有「请等待 N 秒后重试」那行字");
    t.eq(r2.disabled, false, "不带 retryAfter 时键能点");
  },

  "云服务器外壳：版本过旧卡；连不上卡显示 message、重试与「编辑…」（去设置）": async t => {
    await t.state({ cloudConn: { [TOKYO]: { connect: "tooOld", message: "服务器上的 MineDeck 版本过旧，请先更新" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)).includes("版本过旧"), "版本过旧卡出现");
    t.ok((await page.textContent(".cs-card-body")).includes("服务器上的 MineDeck 版本过旧，请先更新"), "显示说明文字");

    // 换成连不上：点「重试」走一次 connect
    await t.state({ cloudConn: { [TOKYO]: { connect: "unreachable", message: "dial tcp 203.0.113.10:27333: i/o timeout" } } });
    await page.click('.cs-card-acts .k-btn:has-text("重试")');
    await t.until(async () => (await cardTitle(page)) === "无法连接到「东京 VPS」", "连不上的卡出现");
    t.ok((await page.textContent(".cs-err")).includes("dial tcp 203.0.113.10:27333: i/o timeout"), "显示后端给的 message");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, 2, "重试又发了一次 connect");

    // 「编辑…」：回本机并去设置里编辑这台
    await page.click('.cs-card-acts .k-btn:has-text("编辑…")');
    await t.until(() => page.evaluate(() => location.hash === "#/settings/cloud"), "「编辑…」去设置 → 云服务器");
    await t.until(() => overlayHidden(page), "回到本机，整块收起");
  },

  "云服务器外壳：连接中卡带「取消」，取消调 disconnect 并回本机": async t => {
    await t.state({ cloudConn: { [TOKYO]: { connect: "connecting" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "正在连接「东京 VPS」", "连接中卡出现");

    await page.click('.cs-card-acts .k-btn:has-text("取消")');
    await t.until(() => overlayHidden(page), "取消后回本机");
    await t.until(() => t.mock.state.cloudOps.some(o => o.op === "disconnect" && o.id === TOKYO), "取消调了 disconnect"); // 发出去不等回话
    t.eq(await pillName(page), "本机", "胶囊回到「本机」");
  },

  "云服务器外壳：框里发来的 minedeck:open-url 交给宿主打开；别的来源、别的类型、非 http/https 一律不交": async t => {
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    // 等框里的测试页加载出来
    let frame = null;
    await t.until(() => {
      frame = page.frames().find(f => f !== page.mainFrame() && f.url().includes("/__test/cloud-entry"));
      return !!frame;
    }, "框里的测试页出现");

    // 框里点「打开外链」→ 交给宿主（测试里模拟的 hostOpenURL 记录在 window.__host）
    await frame.click("#cs-open-url");
    await t.until(() => page.evaluate(() => window.__host.includes("hostOpenURL https://example.com/from-cloud")), "外链交给宿主打开");

    // 非 http/https 的地址、别的类型的消息都不交
    await frame.click("#cs-open-bad");
    await frame.click("#cs-open-other");
    // 别的来源（顶层页面自己）发相同的消息也不交
    await page.evaluate(() => window.postMessage({ type: "minedeck:open-url", url: "https://example.com/evil" }, "*"));
    await page.waitForTimeout(400);
    const opened = await page.evaluate(() => window.__host.filter(x => x.startsWith("hostOpenURL")));
    t.eq(opened, ["hostOpenURL https://example.com/from-cloud"], "只有这个框发来的 http/https 外链交给宿主");
  },

  "云服务器外壳：框里发 minedeck:leave 切回本机并发 leave；别的来源发同样的消息不理（契约 12-19 第 2 条）": async t => {
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    let frame = null;
    await t.until(() => {
      frame = page.frames().find(f => f !== page.mainFrame() && f.url().includes("/__test/cloud-entry"));
      return !!frame;
    }, "框里的测试页出现");
    // 框里发 minedeck:leave → 同在胶囊菜单里选「本机」：切回本机、发 leave（连接留十分钟）。它说自己在上传也不问，是它自己要走
    await frame.evaluate(() => { for (const m of [{ type: "minedeck:held", on: true }, { type: "minedeck:leave" }]) window.parent.postMessage(m, "*"); });
    await t.until(() => overlayHidden(page), "框里要求切回本机，整块收起");
    t.eq([await boxOf(page), await heldNow(page)], ["", false], "没有问，告诉宿主没有了");
    await t.until(() => t.mock.state.cloudOps.some(o => o.op === "leave" && o.id === TOKYO), "切回本机发了 leave"); // 发出去不等回话
    t.eq(await pillName(page), "本机", "胶囊回到「本机」");
    t.eq(await page.evaluate(() => document.querySelectorAll(".cs-iframe").length), 0, "框移除了");

    // 再切回这台（留着的连接直接取新入口），别的来源（顶层页面自己）发同样的消息不理
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    const leaves = t.mock.state.cloudOps.filter(o => o.op === "leave").length;
    await page.evaluate(() => window.postMessage({ type: "minedeck:leave" }, "*"));
    await page.waitForTimeout(400);
    t.eq(await pillName(page), "东京 VPS", "别的来源发的 minedeck:leave 不理，还看着这台");
    t.ok(!(await overlayHidden(page)), "整块还展开着");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "leave").length, leaves, "没有再发 leave");
  },

  "云服务器外壳：切回本机调 leave、框收起、本机页面恢复；留着的连接再切回直接取新入口": async t => {
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");

    // 切回本机
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "切回本机，整块收起");
    await t.until(() => t.mock.state.cloudOps.some(o => o.op === "leave" && o.id === TOKYO), "切回本机调了 leave"); // 发出去不等回话
    t.eq(await page.evaluate(() => document.querySelectorAll(".cs-iframe").length), 0, "框移除了（免得后台还在跑）");
    t.eq(await page.evaluate(() => getComputedStyle(document.getElementById("pages")).visibility), "visible", "本机页面恢复显示");
    t.eq(await page.evaluate(() => document.getElementById("pages").inert), false, "本机页面重新可交互");
    t.eq(await pillName(page), "本机", "胶囊回到「本机」");

    // 十分钟内再切回这台：后端还留着连接，直接 entry 取新地址重新装框，不重新 connect
    const connectsBefore = t.mock.state.cloudOps.filter(o => o.op === "connect").length;
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    const ops = t.mock.state.cloudOps;
    t.eq(ops.filter(o => o.op === "connect").length, connectsBefore, "留着的连接不重新 connect");
    t.eq(ops.filter(o => o.op === "entry" && o.id === TOKYO).length, 2, "两次都取了新入口");
  },

  "云服务器外壳：轮询发现 needPassword 时在框上盖密码卡；切回本机后停止轮询": async t => {
    const page = await openWithPill(t, "#/", { setup: ctx => ctx.clock.install() });
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");

    // 会话失效：后端状态变成 needPassword
    await t.state({ cloudConn: { [TOKYO]: { state: "needPassword" } } });
    // 等轮询（每 5 秒一次）发现，在框上面盖上密码卡
    await page.clock.fastForward(5000);
    await t.until(() => page.evaluate(() => {
      const layer = document.querySelector(".cs-card-layer");
      return !!layer && !layer.hidden && !!document.querySelector(".cs-card .cs-in");
    }), "轮询发现 needPassword 时盖上密码卡", 9000);
    t.eq(await page.evaluate(() => document.querySelectorAll(".cs-iframe").length), 1, "框还留着，只是被状态卡盖住");
    t.eq(await cardTitle(page), "登录「东京 VPS」", "盖的是密码卡");

    // 切回本机后停止轮询：再改状态也不请求、不弹卡
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "切回本机");
    const getsBefore = t.mock.state.cloudConnGets || 0;
    await t.state({ cloudConn: { [TOKYO]: { state: "connected" } } });
    const polls = [];
    page.on("request", req => { if (new URL(req.url()).pathname === "/api/cloud/conn") polls.push(req.method()); });
    await page.clock.fastForward(5500); // 超过一个轮询周期
    await page.evaluate(() => new Promise(requestAnimationFrame));
    t.eq(polls, [], "轮询计时器不再发出请求");
    t.eq(t.mock.state.cloudConnGets || 0, getsBefore, "切回本机后不再请求 /api/cloud/conn");
    t.ok(await overlayHidden(page), "切回本机后不弹卡");
  },

  "云服务器外壳：设置里每行的「连接 / 切换」键走同样的切台流程": async t => {
    const page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".sc-row");
    await t.until(() => pillVisible(page), "胶囊出现", 5000);
    // 默认都没连着：每行是「连接」
    await t.until(() => page.evaluate(() => [...document.querySelectorAll(".sc-conn")].length === 2 && [...document.querySelectorAll(".sc-conn")].every(b => b.textContent === "连接")), "默认每行是「连接」");

    // 点第一行的「连接」：走切台流程，标题栏下面换成那台的界面
    await page.click(`.sc-row[data-id="${TOKYO}"] .sc-conn`);
    await page.waitForSelector(".cs-iframe");
    t.ok(t.mock.state.cloudOps.some(o => o.op === "connect" && o.id === TOKYO), "点设置里的键走了连接流程");
    t.eq(await pillName(page), "东京 VPS", "胶囊显示切过去的那台");

    // 回本机，重新进设置页：连着的那台改叫「切换」
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "回本机");
    await page.evaluate(() => { location.hash = "#/settings/about"; });
    await t.until(() => page.evaluate(() => location.hash === "#/settings/about"), "先去别的分类");
    await page.evaluate(() => { location.hash = "#/settings/cloud"; });
    await page.waitForSelector(`.sc-row[data-id="${TOKYO}"] .sc-conn`);
    await t.until(() => page.evaluate(id => document.querySelector(`.sc-row[data-id="${id}"] .sc-conn`)?.textContent === "切换", TOKYO), "连着的那台叫「切换」");
  },

  // ---- 12-19 主会话照 Codex 审查改的几条（本机对话框推迟、换台清旧卡、窗口藏起不取入口、刷新发 leave、删除后胶囊更新等）----

  "云服务器外壳：本机有对话框开着时不让切到云服务器；看着云服务器时本机新弹的框推迟、胶囊加点，关窗确认照常；本机提示只读并标「本机：」": async t => {
    const page = await openWithPill(t);
    // 本机弹一个确认框：菜单里云服务器项灰着，点了也不连
    await page.evaluate(async () => { const { confirm } = await import(new URL("js/kit/confirm.js", document.baseURI).href); window.__d1 = confirm({ title: "本机测试框", body: "x" }); });
    await page.waitForSelector("#dialogs > .k-mask");
    await page.evaluate(() => document.querySelector(".cs-pill").click());
    await page.waitForSelector(".cs-menu");
    t.eq(await page.evaluate(() => document.querySelector(`.cs-menu .cs-mi:nth-of-type(2)`)?.getAttribute("aria-disabled")), "true", "本机有对话框时云服务器项灰着");
    await page.evaluate(() => [...document.querySelectorAll(".cs-menu .cs-mi")].find(b => b.textContent.includes("东京 VPS")).click());
    await page.waitForTimeout(300);
    t.ok(!t.mock.state.cloudOps.some(o => o.op === "connect"), "灰着的项点了不连");
    t.eq(await pillName(page), "本机", "还在本机");
    await page.keyboard.press("Escape"); // 关菜单
    await page.evaluate(() => { document.querySelector("#dialogs > .k-mask .k-dlg-acts .k-btn")?.click(); });
    await t.until(() => page.evaluate(() => !document.querySelector("#dialogs > .k-mask:not(.is-leave)")), "本机的框关掉了");

    // 切到云服务器；这时本机弹的框推迟：藏起来、inert，胶囊上加点
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    await page.evaluate(async () => { const { confirm } = await import(new URL("js/kit/confirm.js", document.baseURI).href); window.__d2 = confirm({ title: "看云时本机弹的框", body: "x" }); });
    await t.until(() => page.evaluate(() => { const m = document.querySelector("#dialogs > .k-mask"); return !!m && m.classList.contains("cs-deferred") && m.inert && getComputedStyle(m).display === "none"; }), "本机新弹的框推迟了");
    await t.until(() => page.evaluate(() => !!document.querySelector(".cs-pill .cs-pill-wait")), "胶囊上加了提醒小点");

    // 关窗确认（打了 is-window）照常显示
    const winShown = await page.evaluate(async () => {
      const { confirm } = await import(new URL("js/kit/confirm.js", document.baseURI).href);
      const d = confirm({ title: "窗口级的框", body: "x" });
      d.api.mask.classList.add("is-window");
      await new Promise(r => setTimeout(r, 50));
      const shown = getComputedStyle(d.api.mask).display !== "none" && !d.api.mask.inert;
      d.api.mask.querySelector(".k-dlg-acts .k-btn")?.click();
      return shown;
    });
    t.ok(winShown, "关窗确认这类窗口级的框不被推迟");

    // 本机提示：看着云服务器时不带操作键、文字前标「本机：」
    const toastLook = await page.evaluate(async () => {
      const { toast } = await import(new URL("js/kit/toast.js", document.baseURI).href);
      toast("配置已修改", { actions: [{ label: "撤销", onClick: () => {} }] });
      await new Promise(r => setTimeout(r, 300));
      const el = [...document.querySelectorAll("#toasts .k-toast")].pop();
      const acts = el && el.querySelector(".k-toast-acts");
      const msg = el && el.querySelector(".k-toast-msg");
      return { acts: acts ? getComputedStyle(acts).display : "none", before: msg ? getComputedStyle(msg, "::before").content : "" };
    });
    t.eq(toastLook.acts, "none", "本机提示的操作键藏起来");
    t.ok(toastLook.before.includes("本机："), "本机提示前标「本机：」：" + toastLook.before);

    // 切回本机：推迟的框都放出来、可操作，胶囊的点没了，焦点在最上面那个默认的键上
    await page.evaluate(async () => { const { confirm } = await import(new URL("js/kit/confirm.js", document.baseURI).href); confirm({ title: "看云时后弹的框", body: "x" }); });
    await t.until(() => page.evaluate(() => document.querySelectorAll("#dialogs > .cs-deferred").length === 2), "后弹的也推迟了");
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "切回本机");
    t.eq(await page.evaluate(() => [...document.querySelectorAll("#dialogs > .k-mask:not(.is-leave)")].map(m => [m.querySelector(".k-dlg-title").textContent, m.classList.contains("cs-deferred"), m.inert,
      getComputedStyle(m).display !== "none", m.contains(document.activeElement) ? document.activeElement.dataset.key : ""])),
    [["看云时本机弹的框", false, false, true, ""], ["看云时后弹的框", false, false, true, "ok"]], "推迟的框放出来了");
    await page.evaluate(() => { document.querySelector("#dialogs > .k-mask .k-dlg-acts .k-btn")?.click(); });
  },

  "云服务器外壳：看着云服务器时点标题栏的 ×、按刷新键，本机还在传文件、有没保存的修改时问离开的框照常显示，不藏在下面": async t => {
    const FORGE = "机械动力整合包";
    const page = await openWithPill(t, `#/inst/${encodeURIComponent(FORGE)}/files`);
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await page.waitForTimeout(400);
    await t.state({ files: { uploadHold: 1 } });
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", [{ name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("a") }]);
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => !!t.mock.state.files.uploadGo, "上传停在半路");
    await page.click('.fm-row[data-n="eula.txt"] .fm-nm');
    await page.waitForSelector(".fm-ed .px-ed");
    await page.fill(".px-ed", "eula=true\n# 改了\n");
    await page.waitForSelector(".k-sbar.is-dirty");
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    t.ok(t.mock.state.files.uploadGo, "切过去以后本机接着传");

    // 最上面那个框叫什么、看不看得见、点不点得到
    const box = () => page.evaluate(() => {
      const m = document.querySelector("#dialogs > .k-mask:not(.is-leave)");
      if (!m) return null;
      const b = m.querySelector(".k-dlg-acts .k-btn"), r = b.getBoundingClientRect();
      return [m.querySelector(".k-dlg-title").textContent, getComputedStyle(m).display !== "none" && !m.inert, b.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2))];
    });
    // 刷新键：框里没有在传的，问的是本机这一页，也要看得见；取消就不刷新
    await page.evaluate(() => { window.__same = true; });
    await page.focus(".cs-pill");
    await page.keyboard.press("F5");
    await page.waitForTimeout(300); // 等入场动画走完再量点不点得到
    t.eq(await box(), ["有未保存的修改", true, true], "按刷新键：框看得见");
    await page.keyboard.press("Escape");
    await t.until(async () => (await box()) === null, "取消：框收掉");
    await page.waitForTimeout(200);
    t.eq(await page.evaluate(() => window.__same), true, "取消：没刷新");

    await page.click("#titlebar .tb-close");
    await page.waitForTimeout(300);
    t.eq(await box(), ["有未保存的修改", true, true], "没保存的修改先问，看得见");
    await page.click('#dialogs [data-key="discard"]');
    await t.until(async () => ((await box()) || [])[0] === "文件正在上传", "接着问上传");
    await page.waitForTimeout(300);
    t.eq(await box(), ["文件正在上传", true, true], "正在上传的也看得见");
    await page.click('#dialogs > .k-mask:not(.is-leave) [data-key="stay"]');
    await t.until(async () => (await box()) === null, "继续上传：框收掉");
    t.eq([await page.evaluate(() => window.__host.includes("hostWinClose")), !!t.mock.state.files.uploadGo], [false, true], "没关窗口，还在传");
  },

  "云服务器外壳：看着云服务器时本机先问出来的离开框是藏着的（后退引出来的）；关窗口、从托盘退出、点标题栏的 × 都把它放出来，看得见了才回执；没有显示出来的不回执": async t => {
    const page = await openWithPill(t);
    await page.evaluate(h => { location.hash = h; }, `#/inst/${encodeURIComponent(REMOTE)}/files`); // 前面留着一条历史
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await page.waitForTimeout(400);
    const here = await page.evaluate(() => location.hash);
    await uploadHalf(t, page, ["a.txt", "b.txt"]);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    // 后退：本机要换页，问离开的框弹了、但藏着，胶囊上有小点
    const back = async title => {
      await page.evaluate(() => history.back());
      await t.until(() => page.evaluate(() => !!document.querySelector("#dialogs > .cs-deferred")), "后退：本机的框藏着");
      t.eq(await page.evaluate(() => {
        const m = document.querySelector("#dialogs > .k-mask:not(.is-leave)");
        return [m.querySelector(".k-dlg-title").textContent, m.inert, getComputedStyle(m).display, !!document.querySelector(".cs-pill-wait")];
      }), [title, true, "none", true], "藏着、点不了，胶囊上有小点");
      await clearHost(page);
    };
    // 放出来以后：看得见、点得到，焦点在默认那颗键上，胶囊上的小点收掉
    const out = async (title, key, what) => {
      await waitBox(t, page, title);
      await page.waitForTimeout(300); // 等入场动画走完再量点不点得到
      t.eq(await page.evaluate(k => {
        const all = [...document.querySelectorAll("#dialogs > .k-mask:not(.is-leave)")], m = all[0], b = m.querySelector(`[data-key="${k}"]`), r = b.getBoundingClientRect();
        return [all.length, m.inert, b.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)), document.activeElement === b, !!document.querySelector(".cs-pill-wait")];
      }, key), [1, false, true, true, false], `${what}：放出来了，焦点在默认的键上`);
    };
    const still = async what => {
      await page.waitForTimeout(200);
      t.eq([await boxOf(page), await page.evaluate(() => location.hash), await pillName(page), !!t.mock.state.files.uploadGo], ["", here, "东京 VPS", true], `${what}：留下，都没变、还在传`);
    };

    for (const [what, ask, calls] of [
      ["关窗口", () => hostClose(page, { running: 0 }), ["hostCloseAck"]],
      ["从托盘退出", () => hostClose(page, { running: 0, quit: true }), ["hostCloseAck"]],
      ["标题栏的 ×", () => page.click("#titlebar .tb-close"), []],
      ["外层 F5", () => page.keyboard.press("F5"), []],
      ["外层 Ctrl+R", () => page.keyboard.press("Control+r"), []],
    ]) {
      await back("文件正在上传");
      await ask();
      await out("文件正在上传", "stay", what);
      t.eq(await hostCalls(page), calls, `${what}：该回执的回一声`);
      await page.keyboard.press("Escape"); // 按键也接得到了
      await still(what);
    }

    // 框没有真的显示出来（这里拿样式盖掉）：不回执，宿主等不到回音，下一次就直接退出
    await back("文件正在上传");
    await page.evaluate(() => { const s = document.createElement("style"); s.id = "x-hide"; s.textContent = "#dialogs { display: none !important; }"; document.head.append(s); });
    for (const n of ["问", "再问"]) {
      await hostClose(page, { running: 0 });
      await page.waitForTimeout(150);
      t.eq(await hostCalls(page), [], `没有显示出来：${n}，不回执`);
    }
    await page.evaluate(() => document.getElementById("x-hide").remove());
    await hostClose(page, { running: 0 });
    t.eq(await hostCalls(page), ["hostCloseAck"], "显示出来了：回执");
    await pressBox(page, "leave");
    await t.until(async () => (await hostCalls(page)).includes("hostWinQuit"), "选离开：退出");
    await cutUpload(t, "a.txt");
  },

  "云服务器外壳：看着云服务器时本机先问出来的「有未保存的修改」也一样放出来；接着问上传、再问关窗，每个框都看得见、各回一声": async t => {
    const page = await openWithPill(t);
    await page.evaluate(h => { location.hash = h; }, `#/inst/${encodeURIComponent(REMOTE)}/files`);
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await page.waitForTimeout(400);
    await uploadHalf(t, page, ["a.txt", "b.txt"]);
    await page.click('.fm-row[data-n="eula.txt"] .fm-nm');
    await page.waitForSelector(".fm-ed .px-ed");
    await page.fill(".px-ed", "eula=true\n# 改了\n");
    await page.waitForSelector(".k-sbar.is-dirty");
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    const back = async () => {
      await page.evaluate(() => history.back());
      await t.until(() => page.evaluate(() => (document.querySelector("#dialogs > .cs-deferred .k-dlg-title") || {}).textContent === "有未保存的修改"), "后退：本机的框藏着");
      await clearHost(page);
    };
    const acks = async () => (await hostCalls(page)).filter(x => x === "hostCloseAck").length;
    const focused = () => page.evaluate(() => (document.activeElement.dataset || {}).key || "");
    await back();
    await hostClose(page, { running: 1 });
    await waitBox(t, page, "有未保存的修改");
    t.eq([await acks(), await focused()], [1, "save"], "没保存的修改：放出来，回一声");
    await pressBox(page, "cancel");
    await waitBox(t, page, "");
    await page.waitForTimeout(200);
    t.eq([(await hostCalls(page)).slice(1), await page.inputValue(".px-ed"), !!t.mock.state.files.uploadGo], [[], "eula=true\n# 改了\n", true], "取消：没退出，修改和上传都在");
    await back();
    await hostClose(page, { running: 1 });
    await waitBox(t, page, "有未保存的修改");
    await pressBox(page, "discard");
    await waitBox(t, page, "文件正在上传");
    t.eq([await acks(), await focused()], [2, "stay"], "接着问上传：看得见，再回一声");
    await pressBox(page, "leave");
    await waitBox(t, page, "有 1 台服务器正在运行");
    t.eq(await acks(), 3, "接着问关窗：又回一声");
    await cutUpload(t, "a.txt");
    await pressBox(page, "quit");
    await t.until(async () => (await hostCalls(page)).includes("hostWinQuit"), "停止并退出");
  },

  "云服务器外壳：里面正在上传时切回本机、换一台、去设置先问，框弹在外层最上面；继续上传、Esc、点遮罩都留下，问着时又选别的只问一次、离开就去最后选的那一个": async t => {
    const page = await openWithPill(t);
    let frame = await openRemoteFiles(t, page, "东京 VPS");
    t.eq(await heldNow(page), false, "里面还没在传");
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    await t.until(async () => (await heldNow(page)) === true, "里面开始传：外壳告诉宿主有");
    const inTokyo = async what => {
      t.eq([await pillName(page), await overlayHidden(page), !!t.mock.state.files.uploadGo], ["东京 VPS", false, true], `${what}：还看着东京、还在传`);
    };
    // 切回本机：框照定好的样子，在外层、看得见点得到，焦点落在「继续上传」上；里面没有框
    await pickFromMenu(page, "本机");
    await waitBox(t, page, "文件正在上传");
    await page.waitForTimeout(300); // 等入场动画走完再量点不点得到
    t.eq(await page.evaluate(() => {
      const d = document.querySelector("#dialogs .k-mask:not(.is-leave) .k-dlg"), b = d.querySelector('[data-key="stay"]'), r = b.getBoundingClientRect();
      return [d.offsetWidth, d.querySelector(".k-dlg-body").textContent, [...d.querySelectorAll(".k-dlg-acts .k-btn")].map(x => x.textContent),
        b.contains(document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2)), document.activeElement === b];
    }), [380, "离开此页将取消尚未传完的文件，已传完的文件会保留。", ["离开", "继续上传"], true, true], "宽、正文、两颗键、最上层、默认焦点");
    t.eq(await boxOf(frame), "", "里面没有框");
    await inTokyo("问着");
    // 留下的三种
    for (const [what, how] of [["继续上传", () => pressBox(page, "stay")], ["Esc", () => page.keyboard.press("Escape")], ["点遮罩", () => page.mouse.click(30, 400)]]) {
      if (!(await boxOf(page))) { await pickFromMenu(page, "本机"); await waitBox(t, page, "文件正在上传"); }
      await how();
      await waitBox(t, page, "");
      await page.waitForTimeout(150);
      await inTokyo(what);
    }
    // 「管理云服务器…」也一样，留下就不去设置
    const hash = await page.evaluate(() => location.hash);
    await pickFromMenu(page, "管理云服务器…");
    await waitBox(t, page, "文件正在上传");
    await pressBox(page, "stay");
    await page.waitForTimeout(200);
    await inTokyo("管理云服务器");
    t.eq(await page.evaluate(() => location.hash), hash, "没去设置页");
    // 问着的时候又选了别的：还是一个框；离开以后只去最后选的那一个
    const ops = () => t.mock.state.cloudOps.filter(o => o.op === "connect" || o.op === "leave").map(o => o.op + " " + o.id);
    await pickFromMenu(page, "杭州 VPS");
    await waitBox(t, page, "文件正在上传");
    await pickFromMenu(page, "本机");
    await page.waitForTimeout(200);
    t.eq(await page.evaluate(() => document.querySelectorAll("#dialogs .k-dlg").length), 1, "还是一个框");
    await inTokyo("又选了别的");
    await pressBox(page, "leave");
    await t.until(() => overlayHidden(page), "回到本机");
    await cutUpload(t, "a.txt");
    await t.until(async () => (await heldNow(page)) === false, "离开以后告诉宿主没有了");
    await page.waitForTimeout(200);
    t.eq([await pillName(page), ops()], ["本机", ["connect " + TOKYO, "leave " + TOKYO]], "没去连先选的杭州");

    // 直接换到另一台：同样先问，离开就过去
    frame = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, frame, ["c.txt", "d.txt"]);
    await t.state({ cloudEntry: "" });
    await pickFromMenu(page, "杭州 VPS");
    await waitBox(t, page, "文件正在上传");
    await inTokyo("换一台");
    await pressBox(page, "leave");
    await t.until(async () => (await pillName(page)) === "杭州 VPS", "换过去了");
    await cutUpload(t, "c.txt");
    await t.until(() => ops().length >= 4, "连杭州的请求发出去了"); // 胶囊先换，请求随后才发
    t.eq(ops().slice(2), ["leave " + TOKYO, "connect " + HZ], "离开东京、连上杭州");
  },

  "云服务器外壳：里面正在上传时关窗口（标题栏的 ×、宿主来问）、从托盘退出：只问一次上传，再走本机自己的关窗；没关成的，框和上传都还在，下次再问": async t => {
    const page = await openWithPill(t);
    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    await t.until(async () => (await heldNow(page)) === true, "告诉宿主有");
    const still = async what => t.eq([await pillName(page), !!t.mock.state.files.uploadGo, await heldNow(page)], ["东京 VPS", true, true], `${what}：还看着东京、还在传`);
    const acts = async () => (await hostCalls(page)).filter(x => x !== "hostCloseAck" && x !== "hostWinClose");

    // 标题栏的 ×，没有服务器在运行：交给宿主，由它来问。只弹一次；继续上传就不关
    await wireClose(page, 0);
    await clearHost(page);
    await page.click("#titlebar .tb-close");
    await waitBox(t, page, "文件正在上传");
    t.eq([await hostCalls(page), await boxOf(frame)], [["hostWinClose", "hostCloseAck"], ""], "宿主来问的、框弹出来就回了一声；里面没有框");
    await hostClose(page, { running: 0 }); // 框开着又关一次：再回一声，不叠框
    t.eq([(await hostCalls(page)).slice(2), await page.evaluate(() => document.querySelectorAll("#dialogs .k-dlg").length)], [["hostCloseAck"], 1], "再问再回，不叠框");
    await pressBox(page, "stay");
    await waitBox(t, page, "");
    await page.waitForTimeout(150);
    t.eq(await acts(), [], "继续上传：不退出");
    await still("继续上传");
    await clearHost(page);
    await page.click("#titlebar .tb-close");
    await waitBox(t, page, "文件正在上传");
    await pressBox(page, "leave");
    await t.until(async () => (await acts()).length === 1, "退出");
    await page.waitForTimeout(200);
    t.eq([await acts(), await boxOf(page), (await hostCalls(page)).filter(x => x === "hostCloseAck").length], [["hostWinQuit"], "", 1], "选离开：直接退出，前后只弹过一个框");

    // 有服务器在运行：离开以后接着问关窗。选了取消，框和上传都还在；下次关窗从头问起
    for (const [key, call] of [["cancel", []], ["tray", ["hostWinHide"]]]) {
      await clearHost(page);
      await hostClose(page, { running: 2 });
      await waitBox(t, page, "文件正在上传");
      await pressBox(page, "leave");
      await waitBox(t, page, "有 2 台服务器正在运行");
      await pressBox(page, key);
      await waitBox(t, page, "");
      await page.waitForTimeout(150);
      t.eq(await acts(), call, `关窗确认选了 ${key}`);
      await still(`关窗确认选了 ${key}`);
    }
    // 关窗确认开着时又去切回本机：这一次关窗里已经答过离开了，不在它上面再叠一个框
    await hostClose(page, { running: 2 });
    await waitBox(t, page, "文件正在上传");
    await pressBox(page, "leave");
    await waitBox(t, page, "有 2 台服务器正在运行");
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "切回了本机");
    t.eq(await page.evaluate(() => document.querySelectorAll("#dialogs .k-mask:not(.is-leave)").length), 1, "只有关窗确认");
    await cutUpload(t, "a.txt");
    await pressBox(page, "cancel");
    await waitBox(t, page, "");

    // 从托盘退出：离开以后直接退，不再问服务器停不停
    const f2 = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, f2, ["c.txt", "d.txt"]);
    await t.until(async () => (await heldNow(page)) === true, "又在传");
    await clearHost(page);
    await hostClose(page, { running: 2, quit: true });
    await waitBox(t, page, "文件正在上传");
    await pressBox(page, "leave");
    await t.until(async () => (await acts()).length === 1, "退出");
    t.eq([await acts(), await boxOf(page)], [["hostWinQuit"], ""], "没有别的框");
  },

  "云服务器外壳：本机这一页和里面都在上传时关窗口：先问里面的，再问本机的，一次一个框；问着本机的时候宿主再来只回一声；后一个选了留下就不关，两边都还在传": async t => {
    // 两边传到同一个仿真后端：本机传的是另一台服务器，先扣住它的请求
    const LOCAL = "生存服 · 朋友";
    const page = await openWithPill(t, `#/inst/${encodeURIComponent(LOCAL)}/files`);
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await page.waitForTimeout(400);
    await page.route("**/files/upload?*", async route => { if (route.request().frame() === page.mainFrame()) return; await route.continue(); }); // 本机的那一个一直不放
    let localCut = 0; // 本机那一次上传断过没有：两个框文字一样，靠它认先问的是哪边（答了离开就会停掉本机的）
    page.on("requestfailed", r => { if (/\/files\/upload\?/.test(r.url()) && r.frame() === page.mainFrame()) localCut++; });
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", [{ name: "local.txt", mimeType: "text/plain", buffer: Buffer.from("x") }]);
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await heldNow(page)) === true, "本机在传");
    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    // 两个框文字一样：记下弹过几个，按先后认
    await page.evaluate(() => { window.__boxes = 0; new MutationObserver(l => { for (const m of l) for (const n of m.addedNodes) if (n.classList && n.classList.contains("k-mask")) window.__boxes++; }).observe(document.getElementById("dialogs"), { childList: true }); });
    const boxes = () => page.evaluate(() => [window.__boxes, document.querySelectorAll("#dialogs .k-mask:not(.is-leave)").length]);
    await wireClose(page, 0);
    await clearHost(page);
    await page.click("#titlebar .tb-close");
    await t.until(async () => (await boxes())[0] === 1, "第一个框");
    await pressBox(page, "leave");
    await t.until(async () => (await boxes())[0] === 2, "第二个框");
    t.eq([await boxes(), !!t.mock.state.files.uploadGo, localCut, await boxOf(page)], [[2, 1], true, 0, "文件正在上传"], "问完里面的再问本机的，这时两边都还在传");
    await hostClose(page, { running: 0 });
    await page.waitForTimeout(150);
    t.eq([await boxes(), (await hostCalls(page)).slice(-1)], [[2, 1], ["hostCloseAck"]], "宿主再来：只回一声，不把里面的又问一遍");
    // 明确报告完成后又开始上传。未报告结果的旧页面按失败处理，另有用例。
    await frame.evaluate(() => {
      parent.postMessage({ type: "minedeck:held", on: false, failed: false }, "*");
      parent.postMessage({ type: "minedeck:held", on: true }, "*");
    });
    await page.waitForTimeout(100);
    await hostClose(page, { running: 0 });
    await page.waitForTimeout(150);
    t.eq([await boxes(), await heldNow(page)], [[2, 1], true], "里面改口也不在本机的框上再叠一个");
    await pressBox(page, "stay");
    await waitBox(t, page, "");
    await page.waitForTimeout(150);
    t.eq([(await hostCalls(page)).includes("hostWinQuit"), localCut, !!t.mock.state.files.uploadGo], [false, 0, true], "继续上传：不关，两边都还在传");
    await hostClose(page, { running: 0 });
    await t.until(async () => (await boxes())[0] === 3, "再关一次：又从里面的问起");
    await pressBox(page, "stay");
    await waitBox(t, page, "");
    t.eq((await boxes())[0], 3, "选了留下就不再问本机的");
    // 刷新键也是这个先后：本机的选了留下就不刷新，对里面答过的离开也不算数了，下次照样两边都问
    await page.evaluate(() => { window.__same = true; });
    for (const at of [4, 6]) {
      await page.focus(".cs-pill");
      await page.keyboard.press("F5");
      await t.until(async () => (await boxes())[0] === at, `刷新：第 ${at} 个框，里面的`);
      await pressBox(page, "leave");
      await t.until(async () => (await boxes())[0] === at + 1, `刷新：第 ${at + 1} 个框，本机的`);
      await pressBox(page, "stay");
      await waitBox(t, page, "");
      await page.waitForTimeout(200);
      t.eq([await page.evaluate(() => window.__same), (await boxes())[0], localCut, !!t.mock.state.files.uploadGo], [true, at + 1, 0, true], "没刷新，两边都还在传");
    }
  },

  ...Object.fromEntries(["刷新", "上传失败"].map(action => [
    "云服务器外壳：询问停服时" + action + "不会绕过确认",
    async t => {
      t.allowStatus(507);
      const page = await openWithPill(t);
      const frame = await openRemoteFiles(t, page, "东京 VPS");
      await uploadHalf(t, frame, ["a.txt", "b.txt"]);
      await t.until(() => heldNow(page), "外层已知上传中");
      await hostClose(page, { running: 1 });
      await waitBox(t, page, "文件正在上传");
      await pressBox(page, "leave");
      const title = "有 1 台服务器正在运行";
      await waitBox(t, page, title);
      if (action === "刷新") {
        await page.evaluate(() => { window.__same = true; });
        await page.keyboard.press("F5");
        await page.waitForTimeout(300);
        t.eq([await page.evaluate(() => window.__same), await boxOf(page)], [true, title], "原确认仍开着");
        await pressBox(page, "cancel");
      } else {
        await t.state({ files: { uploadErr: "磁盘空间不足", uploadHold: 0 } });
        await frame.waitForSelector(".k-toast.is-err");
        await waitBox(t, page, "");
        t.eq((await hostCalls(page)).includes("hostWinQuit"), false, "不退出");
      }
    },
  ])),

  "云服务器外壳：里面的上传答过离开、正问着服务器停不停时又从托盘退出：收掉确认框直接退出，只退一次；只是又关一次窗的，照旧只回执": async t => {
    const page = await openWithPill(t);
    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    await t.until(async () => (await heldNow(page)) === true, "里面在传");
    await hostClose(page, { running: 2 });
    await waitBox(t, page, "文件正在上传");
    await pressBox(page, "leave");
    await waitBox(t, page, "有 2 台服务器正在运行");
    await clearHost(page);
    await hostClose(page, { running: 2 });
    await page.waitForTimeout(150);
    t.eq([await hostCalls(page), await boxOf(page), await heldNow(page)], [["hostCloseAck"], "有 2 台服务器正在运行", true], "又关一次窗：只回执，还等着选");
    await clearHost(page);
    await hostClose(page, { running: 2, quit: true });
    await t.until(async () => (await hostCalls(page)).includes("hostWinQuit"), "退出");
    await page.waitForTimeout(300);
    t.eq([await hostCalls(page), await boxOf(page)], [["hostWinQuit"], ""], "从托盘退出：确认框收掉，只退出一次");
  },

  "云服务器外壳：从没报过在上传的（旧版本）不问、一点不等；一直报有、报完不再出声、忽有忽无的，选离开都切得走、关得掉": async t => {
    const page = await openWithPill(t);
    const entry = () => page.frames().find(f => f !== page.mainFrame() && f.url().includes("/__test/cloud-entry"));
    // how：里面的页面怎么报。它什么都不答，也不理外层
    const enter = async how => {
      await pickFromMenu(page, "东京 VPS");
      await page.waitForSelector(".cs-iframe");
      await t.until(() => !!entry(), "里面的测试页出现");
      await entry().waitForSelector("#cs-open-url");
      await entry().evaluate(kind => {
        window.__got = 0;
        addEventListener("message", () => { window.__got++; });
        const say = on => parent.postMessage({ type: "minedeck:held", on }, "*");
        if (kind) say(true);
        if (kind === "一直报有") setInterval(() => say(true), 10);
        if (kind === "忽有忽无") { let on = true; setInterval(() => say(on = !on), 40); }
      }, how);
      if (how) await t.until(async () => (await page.evaluate(() => window.__held.includes(true))), "报到了宿主那边");
    };
    const goLocal = () => page.evaluate(async () => { // 从点下菜单到整块收起过了多少毫秒（在页面里量，不算测试自己的来回）
      document.querySelector(".cs-pill").click();
      const t0 = performance.now();
      [...document.querySelectorAll(".cs-menu .cs-mi")].find(b => b.textContent.includes("本机")).click();
      while (!document.querySelector(".cs-overlay").hidden) { if (performance.now() - t0 > 2000) return -1; await new Promise(r => setTimeout(r, 5)); }
      return performance.now() - t0;
    });
    await enter("");
    const ms = await goLocal();
    t.ok(ms >= 0 && ms < 150, `从没报过：马上切走（用了 ${Math.round(ms)} 毫秒）`);
    t.eq(await boxOf(page), "", "没有框");

    for (const how of ["报完不再出声", "一直报有"]) {
      await page.evaluate(() => { window.__held.length = 0; });
      await enter(how);
      // 关窗：继续上传留下，离开退得掉
      await clearHost(page);
      await hostClose(page, { running: 0 });
      await waitBox(t, page, "文件正在上传");
      await page.waitForTimeout(700); // 里面不出声、或者一直报，都不会替用户拿主意
      t.eq(await boxOf(page), "文件正在上传", `${how}：等用户选`);
      await pressBox(page, "stay");
      await waitBox(t, page, "");
      await hostClose(page, { running: 0 });
      await waitBox(t, page, "文件正在上传");
      await pressBox(page, "leave");
      await t.until(async () => (await hostCalls(page)).includes("hostWinQuit"), `${how}：关得掉`);
      // 切走
      await pickFromMenu(page, "本机");
      await waitBox(t, page, "文件正在上传");
      t.eq(await entry().evaluate(() => window.__got), 0, `${how}：外层不向里面发什么、也不等它`);
      await pressBox(page, "leave");
      await t.until(() => overlayHidden(page), `${how}：切得走`);
      await page.waitForTimeout(150);
      t.eq([await pillName(page), await boxOf(page), await heldNow(page)], ["本机", "", false], `${how}：回到本机，没有别的框，告诉宿主没有了`);
    }
    // 忽有忽无（旧版本不说结果，分不出传完还是失败）：头一次报没有时可能把人留下，之后不再替用户拿主意，再选一次离开一定切得走
    await page.evaluate(() => { window.__held.length = 0; });
    await enter("忽有忽无");
    const n = await leaveWithin(page, 2, () => pickFromMenu(page, "本机"), () => overlayHidden(page));
    t.ok(n > 0, `忽有忽无：最多两次就切得走（第 ${n} 次）`);
    await waitBox(t, page, "");
  },

  "云服务器外壳：框里的页面反复报上传失败、马上又说在传，只撤销一次离开，再选一次一定切得走、关得掉、退得出": async t => {
    // 有服务器在运行时，答了「离开」还要问停服，那时框里照样在报
    for (const [way, how] of [["切回本机"], ["关窗口", { running: 0 }], ["有服务器在运行时关窗口", { running: 1 }], ["从托盘退出", { quit: true }]]) {
      const page = await openWithPill(t);
      const frame = await openEntry(t, page);
      // 远端的页面可信程度比本机的低：它一直这样报，也不能把用户困在这一页。
      // 只在外层开着确认框时报：平时也报的话，选离开的那一刻可能正好轮到「没在传」，不问就走了，量不到撤销
      await frame.evaluate(() => {
        const say = m => parent.postMessage({ type: "minedeck:held", ...m }, "*");
        say({ on: true });
        setInterval(() => {
          if (!parent.document.querySelector("#dialogs .k-mask:not(.is-leave)")) return;
          say({ on: false, failed: true });
          say({ on: true });
        }, 100);
      });
      await t.until(() => heldNow(page), "报到了宿主那边");
      const n = await leaveWithin(page, 2, () => how ? hostClose(page, how) : pickFromMenu(page, "本机"),
        () => how ? page.evaluate(() => window.__host.some(x => x === "hostWinQuit" || x === "宿主直接退出")) : overlayHidden(page));
      t.eq(n, 2, `${way}：头一次被撤销，第二次走得掉`);
      await page.close();
    }
  },

  "云服务器外壳：已经撤销过一次离开，上传确认框开着时又报失败：框里接着发消息、用户又选了别处都不收确认框，点了「离开」才走；框没了才自己收掉": async t => {
    t.allowStatus(404); // 最后切回本机时照例告诉后端离开那一台，它已经被删了
    const page = await openWithPill(t);
    const look = async () => [await pillName(page), await boxOf(page), await page.locator("#dialogs .k-mask:not(.is-leave)").count()];
    const lost = { on: false, failed: true }, mute = { on: false }; // 说了没传成的；旧版本不说结果的
    // 头一次撤销这次离开，第二次确认框留着
    const failTwice = async end => {
      const frame = await openEntry(t, page);
      for (const [what, want] of [["头一次：撤销这次离开", ["东京 VPS", "", 0]], ["第二次：确认框留着", ["东京 VPS", "文件正在上传", 1]]]) {
        await postFromFrame(frame, "held", { on: true });
        await t.until(() => heldNow(page), "在传");
        await pickFromMenu(page, "本机");
        await waitBox(t, page, "文件正在上传");
        await postFromFrame(frame, "held", end);
        await pause(page);
        t.eq(await look(), want, what);
      }
      return frame;
    };
    for (const [what, end, next, to] of [
      ["同步没保存的项数", lost, frame => postFromFrame(frame, "unsaved", { count: 0 }), "本机"],
      ["又报一次没在传", mute, frame => postFromFrame(frame, "held", mute), "本机"],
      ["用户又选了另一台", lost, () => pickFromMenu(page, "杭州 VPS"), "杭州 VPS"],
    ]) {
      await next(await failTwice(end));
      await pause(page);
      t.eq(await look(), ["东京 VPS", "文件正在上传", 1], `${what}：还是那一个确认框，没有离开`);
      await pressBox(page, "leave");
      await t.until(async () => (await pillName(page)) === to, `${what}：点了离开才走`);
    }
    await failTwice(lost);
    await t.state({ cloudServers: SERVERS.filter(s => s.id !== TOKYO) });
    await page.evaluate(async () => { const { appInfo } = await import("./js/core/data.js"); appInfo.set({ ...appInfo.value, touched: 1 }); }); // 程序信息变了，列表跟着重取
    await t.until(() => overlayHidden(page), "这台被删了：回到本机");
    await waitBox(t, page, "");
  },

  "云服务器外壳：已经撤销过一次离开，问没保存的修改时上传又失败：选了「不保存」仍接着问上传；留下以后再离开，不再提上一次的失败": async t => {
    const page = await openWithPill(t);
    const frame = await openEntry(t, page);
    const look = async () => [await pillName(page), await boxOf(page)];
    const leave = async () => { await pickFromMenu(page, "本机"); await waitBox(t, page, "有未保存的修改"); };
    await postFromFrame(frame, "unsaved", { count: 1 });
    for (const [what, want] of [["头一次报失败：撤销这次离开", ["东京 VPS", ""]], ["第二次报失败：确认框留着", ["东京 VPS", "有未保存的修改"]]]) {
      await postFromFrame(frame, "held", { on: true });
      await pause(page);
      await leave();
      await postFromFrame(frame, "held", { on: false, failed: true });
      await pause(page);
      t.eq(await look(), want, what);
    }
    await pressBox(page, "discard");
    await waitBox(t, page, "文件正在上传");
    await pause(page);
    t.eq(await look(), ["东京 VPS", "文件正在上传"], "接着问上传，没有直接离开");
    await pressBox(page, "stay");
    await waitBox(t, page, "");
    t.eq(await pillName(page), "东京 VPS", "留在原处");
    await leave();
    await pressBox(page, "discard");
    await t.until(() => overlayHidden(page), "已经没有在传的：只问没保存的修改就切走");
  },

  ...Object.fromEntries(["本机", "云服务器"].map(where => [
    where + "上传在整窗刷新询问另一页的修改时失败，撤销刷新",
    async t => {
      t.allowStatus(507);
      const local = where === "本机";
      const far = local ? await t.startAnother() : null;
      const page = await openWithPill(t, "#/inst/" + encodeURIComponent(REMOTE) + "/files", FAR_TOKEN);
      await page.waitForSelector(".fm-list .fm-row[data-n]");
      await waitForMotion(page, ".fm-col");
      const upload = at => uploadHalf(t, at, ["a.txt", "b.txt"]);
      if (local) await upload(page);
      else await editDraft(page);
      const frame = await openRemoteFiles(t, page, "东京 VPS", far);
      if (local) await editDraft(frame);
      else await upload(frame);
      await page.focus(".cs-pill");
      await page.keyboard.press("F5");
      if (!local) {
        await waitBox(t, page, "文件正在上传");
        await pressBox(page, "leave");
      }
      await waitBox(t, page, "有未保存的修改");
      await t.state({ files: { uploadErr: "磁盘空间不足", uploadHold: 0 } });
      await (local ? page : frame).waitForSelector(".k-toast.is-err", { state: "attached" });
      await waitBox(t, page, "");
      t.eq(await (local ? frame : page).inputValue(".px-ed"), DRAFT, "草稿仍可编辑");
      await page.focus(".cs-pill");
      await page.keyboard.press("F5");
      await waitBox(t, page, "有未保存的修改");
      await pressBox(page, "cancel");
    },
  ])),

  "云服务器外壳：询问上传时框内上传失败，取消这次切换并保留报错": async t => {
    t.allowStatus(507);
    const page = await openWithPill(t);
    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    await t.until(() => heldNow(page), "收到上传状态");
    await pickFromMenu(page, "本机");
    await waitBox(t, page, "文件正在上传");
    await t.state({ files: { uploadErr: "磁盘空间不足", uploadHold: 0 } });
    await waitBox(t, page, "");
    await t.until(async () => !(await heldNow(page)), "本次上传已结束");
    t.eq(await pillName(page), "东京 VPS", "失败仍留在原处");
    t.ok((await frame.textContent(".k-toast.is-err")).includes("磁盘空间不足"), "还能看到失败原因");
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "再次切换正常放行");
  },

  ...Object.fromEntries(["本机", "云服务器"].map(where => [
    where + "询问未保存修改时上传失败，不丢弃草稿或继续离开",
    async t => {
      t.allowStatus(507);
      const local = where === "本机";
      const page = await openWithPill(t, local ? "#/inst/" + encodeURIComponent(REMOTE) + "/files" : "#/");
      const at = local ? page : await openRemoteFiles(t, page, "东京 VPS");
      await at.waitForSelector(".fm-list .fm-row[data-n]");
      await waitForMotion(at, ".fm-col");
      await openConfig(at);
      await uploadHalf(t, at, ["a.txt", "b.txt"]);
      // 让窗口获焦后的列表刷新落在上传期间，避免只覆盖刷新先完成的情况。
      await Promise.all([
        page.waitForResponse(r => r.request().frame() === (local ? page.mainFrame() : at) && /\/files\?path=/.test(r.url())),
        at.evaluate(() => dispatchEvent(new Event("focus"))),
      ]);
      await editDraft(at, DRAFT, "fml.toml");
      const leave = () => local ? page.evaluate(() => { location.hash = "#/news"; }) : pickFromMenu(page, "本机");
      await leave();
      await waitBox(t, page, "有未保存的修改");
      await t.state({ files: { uploadErr: "磁盘空间不足", uploadHold: 0 } });
      await at.waitForSelector(".k-toast.is-err");
      await waitBox(t, page, "");
      t.eq(await at.inputValue(".px-ed"), DRAFT, "草稿还在");
      await leave();
      await waitBox(t, page, "有未保存的修改");
      await pressBox(page, "discard");
      if (local) await page.waitForSelector(".fm-col", { state: "detached" });
      else await t.until(() => overlayHidden(page), "再次确认能离开");
    },
  ])),

  "云服务器外壳：问着的时候里面传完了、这台被删了、自动重连换了新的框：框自己收掉，照用户要去的地方走": async t => {
    t.allowStatus(404); // 切回本机时照例告诉后端离开那一台，它已经被删了
    let page = await openWithPill(t);
    let frame = await openRemoteFiles(t, page, "东京 VPS");
    const start = async names => {
      await uploadHalf(t, frame, names);
      await t.until(async () => (await heldNow(page)) === true, "在传");
      await pickFromMenu(page, "本机");
      await waitBox(t, page, "文件正在上传");
    };
    await start(["a.txt", "b.txt"]);
    await t.state({ files: { uploadHold: 0 } });
    await t.until(() => overlayHidden(page), "传完了：切回本机");
    await waitBox(t, page, "");
    t.eq([t.mock.state.files.uploads.slice(-1)[0].names, t.mock.state.files.uploads.slice(-1)[0].cut], [["a.txt", "b.txt"], undefined], "两个都传完了，没断过");

    frame = await openRemoteFiles(t, page, "东京 VPS");
    await start(["c.txt", "d.txt"]);
    await t.state({ cloudServers: SERVERS.filter(s => s.id !== TOKYO) });
    await page.evaluate(async () => { const { appInfo } = await import("./js/core/data.js"); appInfo.set({ ...appInfo.value, touched: 1 }); }); // 程序信息变了，列表跟着重取
    await t.until(() => overlayHidden(page), "这台被删了：回到本机");
    await waitBox(t, page, "");

    await t.state({ cloudServers: SERVERS });
    page = await openWithPill(t, "#/", { setup: ctx => ctx.clock.install() });
    frame = await openRemoteFiles(t, page, "东京 VPS");
    await start(["e.txt", "f.txt"]);
    await t.state({ cloudConn: { [TOKYO]: { state: "connecting" } } });
    await t.state({ cloudConn: { [TOKYO]: { state: "connected" } } }); // 断过又连上：下一次轮询换新的框
    await page.clock.fastForward(5000);
    await t.until(() => overlayHidden(page), "换了新的框：原来那一页没了，切回本机", 9000);
    await waitBox(t, page, "");
  },

  "云服务器外壳：别的来源说在上传不认；状态卡盖着框时，卡上的「切回本机」「取消」「编辑…」照样先问，留下时卡还在、还在传": async t => {
    const page = await openWithPill(t, "#/", { setup: ctx => ctx.clock.install() });
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    await page.evaluate(() => window.postMessage({ type: "minedeck:held", on: true }, "*")); // 顶层页面自己发的
    await page.waitForTimeout(200);
    t.eq(await heldNow(page), false, "别的来源说在上传：不理");
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "没有问，直接切回本机");

    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    await t.until(async () => (await heldNow(page)) === true, "里面在传");
    await pickFromMenu(page, "本机");
    await waitBox(t, page, "文件正在上传");
    await page.evaluate(() => window.postMessage({ type: "minedeck:held", on: false }, "*")); // 别的来源替它说传完了
    await page.waitForTimeout(200);
    t.eq([await pillName(page), await boxOf(page)], ["东京 VPS", "文件正在上传"], "别的来源说没有了：也不理");
    await pressBox(page, "stay");
    await waitBox(t, page, "");

    // 会话过期、正在重连、连不上：卡盖住了框，框还在下面接着传
    const press = async btn => {
      await page.click(`.cs-card-acts .k-btn:has-text("${btn}")`);
      await waitBox(t, page, "文件正在上传");
    };
    for (const [state, title, btn] of [["needPassword", "登录「东京 VPS」", "切回本机"], ["connecting", "正在连接「东京 VPS」", "取消"], ["unreachable", "无法连接到「东京 VPS」", "编辑…"]]) {
      await t.state({ cloudConn: { [TOKYO]: { state } } });
      await page.clock.fastForward(5000);
      await t.until(async () => (await cardTitle(page)) === title, `盖上「${title}」`, 9000);
      await press(btn);
      await pressBox(page, "stay");
      await waitBox(t, page, "");
      await page.waitForTimeout(150);
      t.eq([await pillName(page), await cardTitle(page), !!t.mock.state.files.uploadGo], ["东京 VPS", title, true], `${btn}：留下，卡还在、还在传`);
    }
    await press("编辑…");
    await pressBox(page, "leave");
    await t.until(() => overlayHidden(page), "离开：收起");
    await page.waitForFunction(() => location.hash === "#/settings/cloud");
    await cutUpload(t, "a.txt");
  },

  "云服务器外壳：旧页面没有上传结果时不自动离开，再次操作仍可切走": async t => {
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    const frame = page.frames().find(f => f !== page.mainFrame());
    await frame.waitForSelector("#cs-open-url");
    const say = on => frame.evaluate(on => parent.postMessage({ type: "minedeck:held", on }, "*"), on);
    await say(true);
    await t.until(() => heldNow(page), "旧页面正在上传");
    await pickFromMenu(page, "本机");
    await waitBox(t, page, "文件正在上传");
    await say(false);
    await waitBox(t, page, "");
    await t.until(async () => !(await heldNow(page)), "上传已结束");
    t.eq(await pillName(page), "东京 VPS", "旧页面没有报告结果，保留现场");
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "用户仍可离开");
  },

  "云服务器外壳：内嵌页正在询问离开时，刷新键只显示已推迟的本机确认": async t => {
    const page = await openWithPill(t, "#/", FAR_TOKEN);
    await page.evaluate(name => { location.hash = "#/inst/" + encodeURIComponent(name) + "/files"; }, REMOTE);
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await waitForMotion(page, ".fm-col");
    await editDraft(page);
    const frame = await openRemoteFiles(t, page, "东京 VPS", await t.startAnother());
    await editDraft(frame);
    await page.evaluate(() => { location.hash = "#/news"; });
    await page.waitForSelector("#dialogs .cs-deferred", { state: "attached" });
    await frame.evaluate(() => { location.hash = "#/news"; });
    await waitBox(t, frame, "有未保存的修改");
    await frame.focus('.k-dlg [data-key="cancel"]');
    await page.keyboard.press("F5");
    await waitBox(t, page, "有未保存的修改");
    t.eq((await boxLook(page))[0], "当前页面有修改尚未保存。", "显示本机原有的确认");
    await pressBox(page, "cancel");
    await waitBox(t, page, "");
    t.eq(await boxOf(frame), "有未保存的修改", "内层未被代答");
  },

  "云服务器外壳：框内改回原值后立即刷新，外层不以过期的计数询问": async t => {
    const page = await openWithPill(t, "#/", { setup: ctx => ctx.clock.install() });
    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await frame.click('.fm-row[data-n="eula.txt"] .fm-nm');
    const original = await frame.inputValue(".px-ed");
    await frame.fill(".px-ed", DRAFT);
    await t.until(() => heldNow(page), "外层收到未保存计数");
    await page.clock.pauseAt(new Date(await page.evaluate(() => Date.now() + 50)));
    await frame.evaluate(original => {
      const el = document.querySelector(".px-ed");
      el.value = original;
      el.dispatchEvent(new Event("input", { bubbles: true }));
      el.focus();
    }, original);
    t.eq(await frame.evaluate(async () => (await import("./js/core/router.js")).unsaved()), 0, "框内已无修改");
    await page.evaluate(() => {
      window.__same = true;
      new MutationObserver(() => { sessionStorage.hadQuestion = "yes"; })
        .observe(document.querySelector("#dialogs"), { childList: true });
    });
    t.ok(await heldNow(page), "外层计数还未同步");
    await page.keyboard.press("Control+r");
    await t.until(async () => page.evaluate(() => !window.__same || !!sessionStorage.hadQuestion).catch(() => false), "收到刷新键");
    t.eq(await page.evaluate(() => sessionStorage.hadQuestion), undefined, "不应短暂弹出过期的确认框");
  },

  "云服务器外壳：焦点在框里时由外层处理刷新键，询问修改并在确认后回到本机": async t => {
    const page = await openWithPill(t, "#/", FAR_TOKEN);
    const far = await t.startAnother();
    const frame = await openRemoteFiles(t, page, "东京 VPS", far);
    await editDraft(frame);
    await page.evaluate(() => { window.__same = true; });
    for (const key of ["F5", "Control+r"]) {
      await frame.focus(".px-ed");
      await page.keyboard.press(key);
      await waitBox(t, page, "有未保存的修改");
      t.eq(await boxOf(frame), "", "只在外层询问");
      if (key === "F5") {
        await pressBox(page, "cancel");
        await waitBox(t, page, "");
        t.eq(await frame.inputValue(".px-ed"), DRAFT, "取消保留修改");
      } else {
        await Promise.all([page.waitForNavigation(), pressBox(page, "discard")]);
        await t.until(() => pillVisible(page), "刷新后胶囊出现");
        t.eq([await page.evaluate(() => !!window.__same), await pillName(page)], [false, "本机"], "整窗刷新回到本机");
      }
    }
  },

  "云服务器外壳：框里发来的刷新请求不要求在用户操作期间，几秒没有操作以后照样由外层处理": async t => {
    const page = await openWithPill(t, "#/", FAR_TOKEN);
    const far = await t.startAnother();
    const frame = await openRemoteFiles(t, page, "东京 VPS", far);
    await editDraft(frame); // 焦点留在框里的编辑框
    // 请求到达外层的那一刻，记下浏览器是否还把它算在「用户操作期间」
    await page.evaluate(() => addEventListener("message", e => {
      if (e.data && e.data.type === "minedeck:refresh") window.__actAtRefresh = navigator.userActivation ? navigator.userActivation.isActive : null;
    }));
    // 浏览器只在操作后的几秒内算「用户操作期间」，测试工具执行脚本也会算一次操作：
    // 让框里的页面自己过 6 秒再发请求，这期间测试不碰页面
    await frame.evaluate(() => { setTimeout(() => parent.postMessage({ type: "minedeck:refresh" }, "*"), 6000); });
    await new Promise(r => setTimeout(r, 6600));
    const act = await page.evaluate(() => window.__actAtRefresh);
    if (process.env.PW_ENGINE !== "webkit") t.eq(act, false, "请求到达时已经不在用户操作期间");
    await waitBox(t, page, "有未保存的修改");
    t.eq(await boxOf(frame), "", "只在外层询问");
    await pressBox(page, "cancel");
    await waitBox(t, page, "");
    t.eq(await frame.inputValue(".px-ed"), DRAFT, "取消保留修改");
  },

  "云服务器外壳：里面正在上传时在外层按刷新键先问：继续上传不刷新，离开才刷新；里面没在传的照常刷新": async t => {
    const page = await openWithPill(t);
    await openRemoteFiles(t, page, "东京 VPS");
    // 拦下的话 dispatchEvent 回 false
    const passes = () => page.evaluate(() => document.querySelector(".cs-pill").dispatchEvent(new KeyboardEvent("keydown", { key: "F5", bubbles: true, cancelable: true })));
    // 里面没在传：不问。窗口版里宿主关掉了浏览器自带的功能键，由页面自己刷新（按键拦下），刷新以后回到本机
    await page.evaluate(() => { window.__same = true; });
    t.eq(await passes().catch(() => false), false, "里面没在传：按键拦下，由页面自己刷新");
    await page.waitForFunction(() => window.__same === undefined && document.querySelector("#pages > .pg"));
    await t.until(() => pillVisible(page), "刷新以后胶囊还在", 5000);
    t.eq([await pillName(page), await boxOf(page)], ["本机", ""], "里面没在传：没有问，刷新以后在本机");
    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    await t.until(async () => (await heldNow(page)) === true, "里面在传");
    await page.evaluate(() => { window.__same = true; });
    for (const key of ["F5", "Control+r"]) {
      await page.focus(".cs-pill");
      await page.keyboard.press(key);
      await waitBox(t, page, "文件正在上传");
      t.eq([await passes(), await page.evaluate(() => document.querySelectorAll("#dialogs .k-dlg").length)], [false, 1], `${key}：框开着再按只拦下，不叠框`);
      await pressBox(page, "stay");
      await waitBox(t, page, "");
      await page.waitForTimeout(200);
      t.eq([await page.evaluate(() => window.__same), await pillName(page), !!t.mock.state.files.uploadGo], [true, "东京 VPS", true], `${key}：继续上传，没刷新`);
    }
    await page.focus(".cs-pill");
    await page.keyboard.press("F5");
    await waitBox(t, page, "文件正在上传");
    await pressBox(page, "leave");
    await page.waitForFunction(() => window.__same === undefined && document.querySelector("#pages > .pg"));
    await cutUpload(t, "a.txt");
    t.eq([await pillName(page), await heldNow(page)], ["本机", false], "刷新以后在本机，告诉宿主没有了");

    // 框是切回本机问出来的，开着时按刷新：只拦下。答了离开只切回本机，不顺带刷新
    const f2 = await openRemoteFiles(t, page, "东京 VPS");
    await uploadHalf(t, f2, ["c.txt", "d.txt"]);
    await t.until(async () => (await heldNow(page)) === true, "又在传");
    await page.evaluate(() => { window.__same = true; });
    await pickFromMenu(page, "本机");
    await waitBox(t, page, "文件正在上传");
    t.eq(await passes(), false, "框开着：拦下");
    await pressBox(page, "leave");
    await t.until(() => overlayHidden(page), "切回本机");
    await page.waitForTimeout(300);
    t.eq(await page.evaluate(() => window.__same), true, "没有顺带刷新");
  },

  "云服务器外壳：里面有没保存的修改时（两边不同源），按刷新键、切回本机、换一台、去设置以前先问；取消留在原处、改的还在，存好了不再问，不保存才走": async t => {
    const far = await t.startAnother();
    const page = await openWithPill(t, "#/", FAR_TOKEN);
    let frame = await openRemoteFiles(t, page, "东京 VPS", far);
    t.ok(new URL(frame.url()).origin !== new URL(page.url()).origin, "两边不同源");
    await page.evaluate(() => { window.__same = true; });
    await editDraft(frame);
    await t.until(async () => (await heldNow(page)) === true, "外层知道有没保存的了");
    const press = key => async () => { await page.focus(".cs-pill"); await page.keyboard.press(key); };
    for (const [what, go] of [["F5", press("F5")], ["Ctrl+R", press("Control+r")], ["切回本机", () => pickFromMenu(page, "本机")],
      ["换一台", () => pickFromMenu(page, "杭州 VPS")], ["去设置", () => pickFromMenu(page, "管理云服务器")]]) {
      await go();
      await waitBox(t, page, "有未保存的修改");
      t.eq(await boxLook(page), ["「东京 VPS」的页面有修改尚未保存。", ["取消", "不保存"], "取消"], `${what}：写明是哪台，这边替它存不了，默认落在取消`);
      await page.keyboard.press("Escape");
      await waitBox(t, page, "");
      await page.waitForTimeout(200);
      t.eq([await page.evaluate(() => window.__same), await pillName(page), await frame.inputValue(".px-ed")], [true, "东京 VPS", DRAFT], `${what}：取消，留在原处，改的还在`);
    }
    // 里面存好了：不再问，直接刷新
    await frame.click(".k-sbar-save");
    await t.until(async () => (await heldNow(page)) === false, "存好了：告诉宿主没有了");
    await page.focus(".cs-pill");
    await Promise.all([page.waitForNavigation(), page.keyboard.press("F5")]);
    await t.until(() => pillVisible(page), "刷新以后胶囊还在", 5000);
    t.eq([await pillName(page), await boxOf(page)], ["本机", ""], "存好了：没有问，刷新以后在本机");
    // 不保存：切回本机；再来一次，刷新
    frame = await openRemoteFiles(t, page, "东京 VPS", far);
    await editDraft(frame, "eula=false\n");
    await pickFromMenu(page, "本机");
    await waitBox(t, page, "有未保存的修改");
    await pressBox(page, "discard");
    await t.until(() => overlayHidden(page), "不保存：切回本机");
    t.eq([await pillName(page), await heldNow(page)], ["本机", false], "回到本机，告诉宿主没有了");
    frame = await openRemoteFiles(t, page, "东京 VPS", far);
    await editDraft(frame, "eula=false\n");
    await t.until(async () => (await heldNow(page)) === true, "外层知道有没保存的了");
    await page.focus(".cs-pill");
    await page.keyboard.press("F5");
    await waitBox(t, page, "有未保存的修改");
    await Promise.all([page.waitForNavigation(), pressBox(page, "discard")]);
  },

  "云服务器外壳：里面有没保存的修改时关窗口（标题栏的 ×、宿主来问）、从托盘退出都先问；接着问服务器停不停时选取消，下次从头问起": async t => {
    const far = await t.startAnother();
    const page = await openWithPill(t, "#/", FAR_TOKEN);
    const frame = await openRemoteFiles(t, page, "东京 VPS", far);
    await editDraft(frame);
    await t.until(async () => (await heldNow(page)) === true, "告诉宿主关窗以前先来问");
    await clearHost(page);
    await wireClose(page, 0);
    for (const [what, go] of [["标题栏的 ×", () => page.click("#titlebar .tb-close")], ["宿主来问", () => hostClose(page, { running: 0 })], ["从托盘退出", () => hostClose(page, { quit: true })]]) {
      await clearHost(page);
      await go();
      await waitBox(t, page, "有未保存的修改");
      await pressBox(page, "cancel");
      await waitBox(t, page, "");
      await page.waitForTimeout(200);
      t.eq([(await hostCalls(page)).filter(x => x !== "hostWinClose"), await frame.inputValue(".px-ed")], [["hostCloseAck"], DRAFT], `${what}：回一声，取消以后没退出，改的还在`);
    }
    for (const last of ["cancel", "quit"]) {
      await clearHost(page);
      await hostClose(page, { running: 1 });
      await waitBox(t, page, "有未保存的修改");
      await pressBox(page, "discard");
      await waitBox(t, page, "有 1 台服务器正在运行");
      await pressBox(page, last);
      await waitBox(t, page, "");
    }
    await t.until(async () => (await hostCalls(page)).includes("hostWinQuit"), "都答了离开：退出");
  },

  "云服务器外壳：里面有没保存的修改又在上传、本机也有没保存的修改：一次一个框，先里面的修改、再里面的上传、再本机的；最后一个选取消时都还在，再按从头问起": async t => {
    const page = await openWithPill(t, `#/inst/${encodeURIComponent(REMOTE)}/files`);
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await page.waitForTimeout(400);
    await editDraft(page);
    const frame = await openRemoteFiles(t, page, "东京 VPS");
    await openConfig(frame);
    await uploadHalf(t, frame, ["a.txt", "b.txt"]);
    await editDraft(frame, DRAFT, "fml.toml");
    await page.evaluate(() => { window.__same = true; });
    const steps = [["「东京 VPS」的页面有修改尚未保存。", "discard"], ["离开此页将取消尚未传完的文件，已传完的文件会保留。", "leave"], ["当前页面有修改尚未保存。", ""]];
    for (const last of ["cancel", "discard"]) {
      await page.focus(".cs-pill");
      await page.keyboard.press("F5");
      for (const [body, key] of steps) {
        await t.until(async () => ((await boxLook(page)) || [])[0] === body, `接着问：${body}`);
        t.eq(await page.evaluate(() => document.querySelectorAll("#dialogs .k-mask:not(.is-leave)").length), 1, "一次一个框");
        await (key || last === "cancel" ? pressBox(page, key || last) : Promise.all([page.waitForNavigation(), pressBox(page, last)]));
      }
      if (last === "discard") break;
      await waitBox(t, page, "");
      await page.waitForTimeout(200);
      t.eq([await page.evaluate(() => window.__same), await frame.inputValue(".px-ed"), await page.inputValue(".px-ed"), !!t.mock.state.files.uploadGo], [true, DRAFT, DRAFT, true], "最后一个选取消：没刷新，两边改的都在，还在传");
    }
    await cutUpload(t, "a.txt");
  },

  "云服务器外壳：里面报来的未保存项数不对的当没有，别的来源报的不认；问着的时候存好了，框自己收掉、照用户要去的地方走": async t => {
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-iframe");
    let entry;
    await t.until(() => !!(entry = page.frames().find(f => f !== page.mainFrame() && f.url().includes("/__test/cloud-entry"))), "里面的测试页出现");
    await entry.waitForSelector("#cs-open-url");
    const say = count => entry.evaluate(n => parent.postMessage({ type: "minedeck:unsaved", count: n }, "*"), count);
    const before = await page.evaluate(() => window.__held.length);
    for (const bad of [-1, 1.5, "3", null, true, {}]) await say(bad);
    await page.evaluate(() => window.postMessage({ type: "minedeck:unsaved", count: 2 }, "*"));
    await page.waitForTimeout(200);
    t.eq(await page.evaluate(() => window.__held.length), before, "都不算有");
    await say(3);
    await t.until(async () => (await heldNow(page)) === true, "报对了才算");
    await pickFromMenu(page, "本机");
    await waitBox(t, page, "有未保存的修改");
    t.eq((await boxLook(page))[0], "「东京 VPS」的页面有 3 项修改尚未保存。", "写明几项");
    await say(0);
    await t.until(() => overlayHidden(page), "存好了：接着切回本机");
    t.eq([await pillName(page), await heldNow(page)], ["本机", false], "回到本机，没有了");
  },

  "云服务器外壳：换台时旧台的卡立刻换掉，旧卡上的键不再作用到旧台": async t => {
    const OSAKA = "c9d0e1f2";
    await t.state({
      cloudServers: [...SERVERS, { id: OSAKA, name: "大阪 VPS", method: "url", url: "https://203.0.113.20:27333", rememberPassword: true }],
      cloudConn: { [TOKYO]: { password: "pw-tokyo" }, [OSAKA]: { password: "pw-osaka" } },
    });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-card .cs-in");
    // 留住东京密码卡上的「连接」键
    await page.evaluate(() => { window.__oldLogin = [...document.querySelectorAll(".cs-card .k-btn")].find(b => b.textContent === "连接"); document.querySelector(".cs-card .cs-in").value = "pw-tokyo"; });
    await pickFromMenu(page, "大阪 VPS");
    await t.until(async () => (await cardTitle(page)).includes("大阪"), "卡换成大阪的");
    t.ok(await page.evaluate(() => !document.querySelector(".cs-card-title")?.textContent.includes("东京")), "东京的卡不在了");
    const before = t.mock.state.cloudOps.filter(o => o.op === "connect" && o.id === TOKYO).length;
    await page.evaluate(() => window.__oldLogin && window.__oldLogin.click());
    await page.waitForTimeout(300);
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect" && o.id === TOKYO).length, before, "旧卡上的键点了不发请求");
  },

  "云服务器外壳：窗口藏着时连上了也不取入口，窗口回来再取；刷新或关掉窗口时发 leave": async t => {
    const page = await openWithPill(t);
    const setHidden = v => page.evaluate(h => { Object.defineProperty(document, "hidden", { configurable: true, get: () => h }); document.dispatchEvent(new Event("visibilitychange")); }, v);
    await setHidden(true);
    await page.evaluate(() => [...document.querySelectorAll(".cs-pill")][0].click());
    await page.waitForSelector(".cs-menu");
    await page.evaluate(() => [...document.querySelectorAll(".cs-menu .cs-mi")].find(b => b.textContent.includes("东京 VPS")).click());
    await t.until(() => t.mock.state.cloudOps.some(o => o.op === "connect" && o.id === TOKYO), "连了");
    await page.waitForTimeout(400);
    t.ok(!t.mock.state.cloudOps.some(o => o.op === "entry"), "窗口藏着时不取入口");
    await setHidden(false);
    await page.waitForSelector(".cs-iframe");
    t.ok(t.mock.state.cloudOps.some(o => o.op === "entry" && o.id === TOKYO), "窗口回来以后取了入口");

    // 刷新或关掉窗口（pagehide）：正看着的这台发 leave
    const leavesBefore = t.mock.state.cloudOps.filter(o => o.op === "leave").length;
    await page.evaluate(() => window.dispatchEvent(new Event("pagehide")));
    await t.until(() => t.mock.state.cloudOps.filter(o => o.op === "leave" && o.id === TOKYO).length > leavesBefore, "pagehide 时发了 leave");
  },

  "云服务器外壳：设置里删掉以后胶囊和菜单马上更新，删光了胶囊还在（菜单里只剩「本机」和「添加云服务器…」）": async t => {
    const page = await t.open("#/settings/cloud", { host: true });
    await page.waitForSelector(".sc-row");
    await t.until(() => pillVisible(page), "胶囊出现", 5000);
    for (const [id, name] of [[TOKYO, "东京 VPS"], ["e5f6a7b8", "杭州 VPS"]]) {
      await page.click(`.sc-row[data-id="${id}"] .sc-more`);
      await page.click('.k-menu .k-menu-it:has-text("删除…")');
      await page.click("#dialogs .k-btn-dgr");
      await t.until(() => page.evaluate(i => !document.querySelector(`.sc-row[data-id="${i}"]`), id), `${name} 从列表里删掉了`);
      if (id === TOKYO) {
        // 删掉一台以后：菜单里不再有它
        await page.click(".cs-pill");
        await page.waitForSelector(".cs-menu");
        t.ok(await page.evaluate(() => ![...document.querySelectorAll(".cs-menu .cs-mi")].some(b => b.textContent.includes("东京 VPS"))), "菜单里没有删掉的那台");
        await page.keyboard.press("Escape");
      }
    }
    // 删光以后胶囊还在（条件成立就一直显示）；等外壳刷新完，菜单里只剩「本机」和「添加云服务器…」
    await t.until(() => pillVisible(page), "删光以后胶囊还在", 5000);
    t.eq(await pillName(page), "本机", "胶囊显示「本机」");
    let items = [];
    await t.until(async () => {
      items = await menuItems(page);
      return items.join("|") === "本机|添加云服务器…";
    }, "删光以后菜单里只剩「本机」和「添加云服务器…」", 5000);
    t.eq(items, ["本机", "添加云服务器…"], "删光以后菜单项");
    await page.keyboard.press("Escape");
  },

  "云服务器外壳：还在限流时切回本机再回来，直接给倒计时卡、不提前重连；胶囊里没有多余的 null": async t => {
    await t.state({ cloudConn: { [TOKYO]: { state: "rateLimited", retryAfter: 120 } } });
    const page = await openWithPill(t);
    t.eq(await page.evaluate(() => document.querySelector(".cs-pill").textContent.trim()), "本机", "本机胶囊的文字只有「本机」");
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "登录尝试过多", "直接给倒计时卡");
    t.ok(!t.mock.state.cloudOps.some(o => o.op === "connect"), "限流中不重新连");
  },

  "云服务器外壳：密码错以后「记住访问密码」保留刚才拨的选择": async t => {
    await t.state({ cloudConn: { [TOKYO]: { password: "pw-tokyo" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await page.waitForSelector(".cs-card .cs-in");
    await page.click(".cs-card [role=switch]");
    t.eq(await page.getAttribute(".cs-card [role=switch]", "aria-checked"), "false", "拨成不记住");
    await page.fill(".cs-card .cs-in", "wrong");
    await page.press(".cs-card .cs-in", "Enter");
    await t.until(() => page.evaluate(() => document.querySelector(".cs-card .cs-in")?.classList.contains("is-bad")), "密码错的卡");
    t.eq(await page.getAttribute(".cs-card [role=switch]", "aria-checked"), "false", "密码错以后仍是不记住");
    const last = t.mock.state.cloudOps.filter(o => o.op === "connect").pop();
    t.eq(last.remember, false, "提交时带的是不记住");
  },

  "云服务器外壳：台数多时菜单不出窗口、可以滚到最后一项": async t => {
    const many = Array.from({ length: 24 }, (_, i) => ({ id: (0x10000000 + i).toString(16), name: `测试机 ${i + 1}`, method: "url", url: `https://203.0.113.${i + 30}:27333`, rememberPassword: true }));
    await t.state({ cloudServers: many });
    const page = await openWithPill(t);
    await page.click(".cs-pill");
    await page.waitForSelector(".cs-menu");
    const m = await page.evaluate(() => { const el = document.querySelector(".cs-menu"); const r = el.getBoundingClientRect(); return { bottom: r.bottom, vh: innerHeight, scroll: el.scrollHeight > el.clientHeight, oy: getComputedStyle(el).overflowY }; });
    t.ok(m.bottom <= m.vh, "菜单不出窗口");
    t.ok(m.scroll && m.oy === "auto", "超出的部分可以滚动");
    await page.evaluate(() => { const items = document.querySelectorAll(".cs-menu .cs-mi"); items[items.length - 1].scrollIntoView(); });
    t.ok(await page.evaluate(() => { const items = document.querySelectorAll(".cs-menu .cs-mi"); const r = items[items.length - 1].getBoundingClientRect(); return r.bottom <= innerHeight; }), "能滚到「管理云服务器…」");
  },

  "云服务器外壳：连不上卡上点「重试」真的再连一次": async t => {
    await t.state({ cloudConn: { [TOKYO]: { connect: "unreachable", message: "连接超时" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)).includes("无法连接"), "连不上卡");
    const before = t.mock.state.cloudOps.filter(o => o.op === "connect").length;
    await t.state({ cloudConn: { [TOKYO]: { connect: "connected" } } });
    await page.click('.cs-card .k-btn:has-text("重试")');
    await page.waitForSelector(".cs-iframe");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, before + 1, "重试又连了一次");
  },

  // ---- SSH 连法的状态卡（契约 docs/计划/2026-12-19-云服务器SSH连法-契约.md，仿真见 server.js 的 cloudSSHNext）----

  "云服务器外壳：SSH 连接中卡文案换成建立 SSH 连接、读取本机令牌": async t => {
    await t.state({ cloudConn: { [HZ]: { connect: "connecting" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "正在连接「杭州 VPS」", "连接中卡出现");
    t.ok((await page.textContent(".cs-card-body")).includes("正在建立 SSH 连接、读取本机令牌并打开管理页，请稍候。"), "SSH 连法的连接中文案");
  },

  "云服务器外壳：SSH 主机密钥核对卡（指纹原样显示、查看命令按类型带复制键、「指纹一致，继续」调 hostkey）": async t => {
    const SEEN = "ssh-ed25519 SHA256:AbCdEf0123456789AbCdEf0123456789AbCdEf0123456789Ab";
    await t.state({ cloudConn: { [HZ]: { hostKey: "new", seenHostKey: SEEN } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "核对「杭州 VPS」的主机密钥", "主机密钥核对卡出现");
    // 等用户拿主意：胶囊的状态点是黄的
    t.ok(await page.evaluate(() => document.querySelector(".cs-pill .cs-dot").classList.contains("warm")), "状态点是黄色");
    // 指纹原样显示：不转大写、不加冒号；查看命令按 ssh-ed25519 给，带复制键
    const codes = await page.$$eval(".cs-card .cs-code", els => els.map(e => e.textContent));
    t.eq(codes[0], SEEN, "指纹原样显示（等宽、可换行，不转大写不加冒号）");
    t.eq(codes[1], "ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub", "查看命令按 ssh-ed25519 给");
    t.eq(await page.$$eval(".cs-card .cs-copy-row .k-btn-ico", els => els.length), 1, "命令旁有复制键");
    // 点「指纹一致，继续」→ 调 hostkey，传原样的 seenHostKey → 连上装框
    await page.click('.cs-card-acts .k-btn:has-text("指纹一致，继续")');
    await page.waitForSelector(".cs-iframe");
    const op = t.mock.state.cloudOps.find(o => o.op === "hostkey");
    t.eq(op && op.hostKey, SEEN, "hostkey 传原样的 seenHostKey");
  },

  "云服务器外壳：SSH 主机密钥变了卡（新旧对照、说明写重装系统、「仍然信任」危险键、默认焦点在「切回本机」)": async t => {
    const OLD = "ssh-rsa SHA256:OldSavedHostKeyFingerprint1111111111111111111111111";
    const NEW = "ecdsa-sha2-nistp256 SHA256:NewSeenHostKeyFingerprint2222222222222222222222222";
    await t.state({ cloudConn: { [HZ]: { hostKey: "changed", seenHostKey: NEW, savedHostKey: OLD } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "「杭州 VPS」的主机密钥已变更", "主机密钥变了卡出现");
    const codes = await page.$$eval(".cs-card .cs-code", els => els.map(e => e.textContent));
    t.eq(codes, [OLD, NEW, "ssh-keygen -lf /etc/ssh/ssh_host_ecdsa_key.pub"], "上次记录、本次原样对照，查看命令按 ecdsa 类型给");
    t.ok((await page.textContent(".cs-card-body")).includes("若服务器刚重装过系统，属正常情况；否则可能有人冒充该服务器"), "说明里写重装系统那句");
    t.eq(await page.evaluate(() => document.activeElement && document.activeElement.textContent), "切回本机", "默认焦点落在「切回本机」");
    const dgr = await page.evaluate(() => {
      const b = [...document.querySelectorAll(".cs-card-acts .k-btn")].find(x => x.textContent === "仍然信任");
      return b ? b.className : "";
    });
    t.ok(dgr.includes("k-btn-dgr"), "「仍然信任」是危险键");
    await page.click('.cs-card-acts .k-btn:has-text("仍然信任")');
    await page.waitForSelector(".cs-iframe");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "hostkey").length, 1, "调了一次 hostkey");
  },

  "云服务器外壳：SSH 要密码卡（标签与记住开关、空输入拦下、输错进认证失败、输对连上且不带 password 键）": async t => {
    await t.state({
      cloudServers: [SERVERS[0], { ...SERVERS[1], sshAuth: "password" }],
      cloudConn: { [HZ]: { sshPassword: "ssh-pw-123", detail: "Permission denied (publickey,password)." } },
    });
    const page = await openWithPill(t);
    // 抓 connect 的请求体，断言带了哪个键、没带 password
    const bodies = [];
    await page.route("**/api/cloud/servers/*/connect", route => { bodies.push(route.request().postDataJSON()); return route.continue(); });
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "登录「杭州 VPS」", "要 SSH 密码的卡出现");
    t.eq(await page.textContent(".cs-card .cs-lb"), "SSH 密码", "标签是「SSH 密码」");
    t.eq(await page.textContent(".cs-card .k-sw-lbl"), "记住 SSH 密码", "开关是「记住 SSH 密码」");
    t.eq(await page.getAttribute(".cs-card .k-sw", "data-tip"), "保存 SSH 密码相当于在本机存储整台服务器的登录凭据", "开关旁悬停提醒");
    // 空输入点「连接」被前端拦下，不发请求
    const n0 = t.mock.state.cloudOps.filter(o => o.op === "connect").length;
    await page.click('.cs-card-acts .k-btn:has-text("连接")', { force: true });
    await page.waitForTimeout(250);
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, n0, "密码为空时不发连接请求");
    // 输错 → sshAuthFailed（密码法这张卡带密码框可以重输）
    await page.fill(".cs-card .cs-in", "wrong-pw");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(async () => (await cardTitle(page)) === "「杭州 VPS」的 SSH 认证失败", "输错进认证失败卡");
    t.ok((await page.textContent(".cs-card-body")).includes("用户名或 SSH 密码错误。"), "密码法的说明");
    t.ok(await page.evaluate(() => !!document.querySelector(".cs-card .cs-in")), "密码法带密码框重输");
    // 输对 → 连上装框
    await page.fill(".cs-card .cs-in", "ssh-pw-123");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await page.waitForSelector(".cs-iframe");
    const last = bodies[bodies.length - 1];
    t.eq(last.sshPassword, "ssh-pw-123", "提交带 sshPassword 键");
    t.eq(last.remember, true, "提交带 remember");
    // 每一次请求都查（空体建连、输错、重输），不只看最后一次
    t.eq(bodies.length, 3, "建连、输错、输对一共三次 connect");
    t.eq(bodies[1].sshPassword, "wrong-pw", "输错那次带的是输错的密码");
    for (const [i, b] of bodies.entries()) t.ok(!("password" in (b || {})) && !("keyPassphrase" in (b || {})), `第 ${i + 1} 次 SSH 请求不带 password、keyPassphrase 键`);
    const op = t.mock.state.cloudOps.filter(o => o.op === "connect").pop();
    t.eq(op.hasSSHPassword, true, "操作记录记 hasSSHPassword 布尔值");
    t.ok(!("hasPassword" in op), "SSH 的操作记录不记 hasPassword");
  },

  "云服务器外壳：SSH 私钥口令卡（副标题写文件名、输错标红写「私钥口令错误」、输对连上带 keyPassphrase）": async t => {
    await t.state({ cloudConn: { [HZ]: { keyPassphrase: "key-pw-123" } } });
    const page = await openWithPill(t);
    const bodies = [];
    await page.route("**/api/cloud/servers/*/connect", route => { bodies.push(route.request().postDataJSON()); return route.continue(); });
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "输入私钥口令", "要口令的卡出现");
    t.eq(await page.textContent(".cs-card .cs-card-sub"), "id_ed25519", "副标题写私钥的文件名");
    t.eq(await page.textContent(".cs-card .cs-lb"), "私钥口令", "标签是「私钥口令」");
    t.eq(await page.textContent(".cs-card .k-sw-lbl"), "记住私钥口令", "开关是「记住私钥口令」");
    // 输错口令 → badKeyPassphrase：输入框标红、下面写「私钥口令错误」
    await page.fill(".cs-card .cs-in", "wrong");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(() => page.evaluate(() => document.querySelector(".cs-card .cs-in")?.classList.contains("is-bad")), "口令错的卡出现");
    t.eq(await page.textContent(".cs-card .cs-msg"), "私钥口令错误", "写「私钥口令错误」");
    // 输对 → 连上装框；带 keyPassphrase，不带 password / sshPassword
    await page.fill(".cs-card .cs-in", "key-pw-123");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await page.waitForSelector(".cs-iframe");
    const last = bodies[bodies.length - 1];
    t.eq(last.keyPassphrase, "key-pw-123", "提交带 keyPassphrase 键");
    for (const [i, b] of bodies.entries()) t.ok(!("password" in (b || {})) && !("sshPassword" in (b || {})), `第 ${i + 1} 次请求不带 password、sshPassword 键`);
  },

  "云服务器外壳：SSH 认证失败卡（密钥法说清用户与密钥文件名、detail 带复制键、悬停说明不自动重试、「编辑…」去设置）": async t => {
    await t.state({ cloudConn: { [HZ]: { connect: "sshAuthFailed", detail: "Permission denied (publickey)." } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "「杭州 VPS」的 SSH 认证失败", "认证失败卡出现");
    // 出错的状态点是红的
    t.ok(await page.evaluate(() => document.querySelector(".cs-pill .cs-dot").classList.contains("bad")), "状态点是红色");
    const body = await page.textContent(".cs-card-body");
    t.ok(body.includes("服务器拒绝了用户 ubuntu 使用私钥 id_ed25519 登录。请确认对应公钥已添加到服务器该用户的 ~/.ssh/authorized_keys 中。"), "密钥法说清用户与密钥文件名");
    t.ok(body.includes("Permission denied (publickey)."), "下面一行 detail");
    t.eq(await page.$$eval(".cs-card .cs-copy-row .k-btn-ico", els => els.length), 1, "detail 带复制键");
    t.eq(await page.getAttribute(".cs-card .cs-card-title", "data-tip"), "不会自动重试，以避免触发服务器上的 fail2ban 等安全封禁机制", "标题旁悬停说明不自动重试");
    t.eq(await page.$$eval(".cs-card .cs-in", els => els.length), 0, "密钥法不带密码框");
    await page.click('.cs-card-acts .k-btn:has-text("编辑…")');
    await t.until(() => page.evaluate(() => location.hash === "#/settings/cloud"), "「编辑…」去设置 → 云服务器");
  },

  "云服务器外壳：SSH 私钥用不了卡（标题、后端 message、detail 一行、「编辑…」）": async t => {
    await t.state({ cloudConn: { [HZ]: { connect: "keyError", message: "私钥是 PuTTY 的 .ppk 格式，请先用 PuTTYgen 转换为 OpenSSH 格式", detail: "load key: invalid format" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "无法使用该私钥", "keyError 卡出现");
    const body = await page.textContent(".cs-card-body");
    t.ok(body.includes("PuTTYgen"), "正文显示后端给的 message");
    t.ok(body.includes("invalid format"), "下面一行 detail");
    await page.click('.cs-card-acts .k-btn:has-text("编辑…")');
    await t.until(() => page.evaluate(() => location.hash === "#/settings/cloud"), "「编辑…」去设置 → 云服务器");
  },

  "云服务器外壳：SSH 读不到本机令牌卡（command 带复制键、格式错就地标红报错、贴对连上）": async t => {
    await t.state({ cloudConn: { [HZ]: { token: "paste", command: "sudo -u minedeck minedeck url", detail: "sudo: a password is required" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "无法读取 MineDeck 本机令牌", "needToken 卡出现");
    const body = await page.textContent(".cs-card-body");
    t.ok(body.includes("未能自动读取服务器上 MineDeck 的本机令牌"), "说明文字（原因写成条件句，root 没装好时也不误导）");
    const codes = await page.$$eval(".cs-card .cs-code", els => els.map(e => e.textContent));
    t.ok(codes.includes("sudo -u minedeck minedeck url"), "command 原样显示");
    // 命令那一行自己的复制键，复制的是命令原文（不是报错那一行的）
    await page.evaluate(() => { window.__copied = []; navigator.clipboard.writeText = async v => { window.__copied.push(v); }; });
    const rowsInfo = await page.$$eval(".cs-card .cs-copy-row", rows => rows.map(r => ({ code: !!r.querySelector(".cs-code"), err: !!r.querySelector(".cs-err"), btn: !!r.querySelector(".k-btn-ico") })));
    t.ok(rowsInfo.some(r => r.code && r.btn), "command 那一行带复制键");
    t.ok(rowsInfo.some(r => r.err && r.btn), "detail 那一行带复制键");
    await page.click(".cs-card .cs-copy-row:has(.cs-code) .k-btn-ico");
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "点了命令那一行的复制键");
    t.eq(await page.evaluate(() => window.__copied[0]), "sudo -u minedeck minedeck url", "复制的是命令原文");
    const tokenRes = [];
    page.on("response", r => { if (r.url().endsWith("/token")) tokenRes.push(r.status()); });
    const tokenBodies = [];
    await page.route("**/api/cloud/servers/*/token", route => { tokenBodies.push(route.request().postDataJSON()); return route.continue(); });
    t.eq(await page.getAttribute(".cs-card .cs-in", "placeholder"), "http://127.0.0.1:27333/next/#token=…", "输入框占位写格式示例");
    // 粘贴格式错的 → 回 400：错误写在输入框下面、输入框标红，卡还在（不弹提示）
    await page.fill(".cs-card .cs-in", "http://example.com/not-a-token");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(() => page.evaluate(() => document.querySelector(".cs-card .cs-in")?.classList.contains("is-bad")), "格式错的输入框标红");
    t.ok((await page.textContent(".cs-card .cs-msg")).includes("格式错误"), "错误写在输入框下面");
    t.eq(await cardTitle(page), "无法读取 MineDeck 本机令牌", "卡还在，就地报错不跳走");
    t.eq(await page.$$eval("#toasts .k-toast", els => els.length), 0, "格式错不弹提示");
    // 预期的那一条 400：浏览器会记成一条控制台报错，只放过这一条，其余页面报错照查
    await t.until(() => t.errors.some(e => e.includes("status of 400")), "浏览器记下了那一条 400");
    t.errors.splice(t.errors.findIndex(e => e.includes("status of 400")), 1);
    // 贴对的整行 → 调 token 连上装框
    const line = "http://127.0.0.1:27333/next/#token=" + "a".repeat(32);
    await page.fill(".cs-card .cs-in", line);
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await page.waitForSelector(".cs-iframe");
    t.eq(tokenBodies.length, 2, "两次 token 请求");
    t.eq(tokenBodies[0].line, "http://example.com/not-a-token", "第一次带的是格式错的那一行");
    t.eq(tokenBodies[1].line, line, "第二次带的是贴对的那一行");
    t.eq(JSON.stringify(tokenRes), JSON.stringify([400, 200]), "第一次 400、第二次 200");
    const ops = t.mock.state.cloudOps.filter(o => o.op === "token");
    t.eq(JSON.stringify(ops), JSON.stringify([{ op: "token", id: HZ, hasLine: true }, { op: "token", id: HZ, hasLine: true }]), "操作记录只记有没有传，不记原文");
  },

  "云服务器外壳：贴令牌以后进连不上卡时，卡上不出现取令牌的命令（command 只在 needToken 与查服务状态两处出现）": async t => {
    await t.state({ cloudConn: { [HZ]: { token: "paste", connect: "unreachable", message: "SSH 已连接，但服务器上的 MineDeck 未运行" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "无法读取 MineDeck 本机令牌", "needToken 卡出现");
    // 没配 command：卡上显示缺省的取令牌命令，但不写回记录
    t.ok((await page.textContent(".cs-card-body")).includes("sudo -u minedeck minedeck url"), "needToken 卡上显示缺省的取令牌命令");
    t.eq(t.mock.state.cloudConn[HZ].command, undefined, "缺省命令不写回记录");
    const apiCmd = await page.evaluate(async id => (await (await fetch("/api/cloud/conn", { headers: { "X-Token": localStorage.getItem("amh_token") || "" } })).json()).data.states.find(s => s.id === id).command, HZ);
    t.eq(apiCmd, "sudo -u minedeck minedeck url", "接口回的 needToken 状态里真的带取令牌命令（不是卡上自己补的）");
    // 贴对的整行 → 走 connect 指定的 unreachable
    const line = "http://127.0.0.1:27333/next/#token=" + "a".repeat(32);
    await page.fill(".cs-card .cs-in", line);
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(async () => (await cardTitle(page)) === "无法连接到「杭州 VPS」", "贴完进连不上卡");
    const body = await page.textContent(".cs-card-body");
    t.ok(!body.includes("sudo -u minedeck minedeck url"), "连不上卡上不出现取令牌的命令");
    t.eq(await page.$$eval(".cs-card .cs-code", els => els.length), 0, "连不上卡上没有任何命令行（没配 statusCommand）");
  },

  "云服务器外壳：SSH 服务器禁止端口转发卡（说明写 sshd_config、detail 一行、「重试」重新 connect）": async t => {
    await t.state({ cloudConn: { [HZ]: { connect: "forwardingDisabled", detail: "channel open failed: administratively prohibited" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "服务器禁止了 SSH 端口转发", "forwardingDisabled 卡出现");
    const body = await page.textContent(".cs-card-body");
    t.ok(body.includes("请在服务器的 /etc/ssh/sshd_config 中将 AllowTcpForwarding 设为 yes 或 local，然后重启 SSH 服务（sudo systemctl restart ssh 或 sshd）。"), "说明文字");
    t.ok(body.includes("authorized_keys") && body.includes("no-port-forwarding"), "说明里也提到公钥前的 no-port-forwarding");
    // 契约 12-19 第 6 条：不叫用户删 restrict——写 no-port-forwarding 就去掉；写 restrict 就保留它、在后面加上 port-forwarding
    t.ok(body.includes("在其后追加 port-forwarding") && body.includes("permitopen="), "提到 restrict 保留、后面加上 port-forwarding（还可加 permitopen 只放行 MineDeck）");
    t.ok(!body.includes("也要去掉"), "不再叫用户删 restrict");
    t.ok(body.includes("若含有 restrict，请保留该限制"), "明确说 restrict 要保留");
    t.ok(body.includes("administratively prohibited"), "detail 一行");
    const n0 = t.mock.state.cloudOps.filter(o => o.op === "connect").length;
    await t.state({ cloudConn: { [HZ]: { connect: "connected" } } });
    await page.click('.cs-card-acts .k-btn:has-text("重试")');
    await page.waitForSelector(".cs-iframe");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "connect").length, n0 + 1, "「重试」重新 connect");
  },

  "云服务器外壳：SSH 连不上卡（detail 危险色带复制键、说明写放行 SSH 端口）": async t => {
    await t.state({
      cloudServers: [SERVERS[0], { ...SERVERS[1], sshPort: 2222 }],
      cloudConn: { [HZ]: { connect: "unreachable", message: "SSH 端口连不上", detail: "dial tcp 198.51.100.24:2222: connect: connection refused" } },
    });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "无法连接到「杭州 VPS」", "连不上卡出现");
    const body = await page.textContent(".cs-card-body");
    t.ok(body.includes("dial tcp 198.51.100.24:2222: connect: connection refused"), "detail 危险色一行");
    t.ok(body.includes("请确认 SSH 主机和端口无误，并已在云厂商控制台的安全组中放行 TCP 2222。"), "说明里写放行 SSH 端口");
    t.eq(await page.$$eval(".cs-card .cs-copy-row .k-btn-ico", els => els.length), 1, "detail 带复制键");
    t.ok(await page.evaluate(() => document.querySelector(".cs-pill .cs-dot").classList.contains("bad")), "状态点是红色");
  },

  "云服务器外壳：SSH 连上了、MineDeck 不通时给查服务状态的命令，不提示放行 SSH 端口（12-19 真机）": async t => {
    await t.state({ cloudConn: { [HZ]: { connect: "unreachable", message: "SSH 已连接，但服务器上的 MineDeck 未运行或端口有误", detail: "HTTP 400", statusCommand: "sudo systemctl status minedeck" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "无法连接到「杭州 VPS」", "连不上卡出现");
    const body = await page.textContent(".cs-card-body");
    t.ok(body.includes("SSH 已连接，但服务器上的 MineDeck 无法访问"), "说明问题在 MineDeck");
    t.ok(!body.includes("放行 TCP"), "不提示放行 SSH 端口");
    const codes = await page.$$eval(".cs-card .cs-code", els => els.map(e => e.textContent));
    t.ok(codes.includes("sudo systemctl status minedeck"), "给出查服务状态的命令");
    t.eq(await page.$$eval(".cs-card .cs-copy-row .k-btn-ico", els => els.length), 2, "detail 和命令各带一颗复制键");
    // 像令牌卡那条一样真的点命令那一行的复制键、核对复制的是命令原文
    await page.evaluate(() => { window.__copied = []; navigator.clipboard.writeText = async v => { window.__copied.push(v); }; });
    await page.click(".cs-card .cs-copy-row:has(.cs-code) .k-btn-ico");
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "点了命令那一行的复制键");
    t.eq(await page.evaluate(() => window.__copied[0]), "sudo systemctl status minedeck", "复制的是命令原文");
  },

  "云服务器外壳：SSH 完整流程（主机密钥核对 → 输口令 → 贴令牌 → 装上框；确认过的主机密钥不再问）": async t => {
    const SEEN = "ssh-rsa SHA256:FullFlowSeenHostKey3333333333333333333333333333333";
    const line = "https://127.0.0.1:27333/next/#token=" + "b".repeat(64);
    await t.state({ cloudConn: { [HZ]: { hostKey: "new", seenHostKey: SEEN, keyPassphrase: "key-pw-123", token: "paste" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    // 1. 先核对主机密钥（ssh-rsa 的查看命令）
    await t.until(async () => (await cardTitle(page)) === "核对「杭州 VPS」的主机密钥", "先核对主机密钥");
    const codes = await page.$$eval(".cs-card .cs-code", els => els.map(e => e.textContent));
    t.eq(codes[1], "ssh-keygen -lf /etc/ssh/ssh_host_rsa_key.pub", "查看命令按 ssh-rsa 给");
    await page.click('.cs-card-acts .k-btn:has-text("指纹一致，继续")');
    // 2. 确认以后接着连：要私钥口令
    await t.until(async () => (await cardTitle(page)) === "输入私钥口令", "确认主机密钥以后要口令");
    const bodies = [];
    await page.route("**/api/cloud/servers/*/connect", route => { bodies.push(route.request().postDataJSON()); return route.continue(); });
    await page.click(".cs-card [role=switch]"); // 这一次不记住口令
    await page.fill(".cs-card .cs-in", "key-pw-123");
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await t.until(() => bodies.length === 1, "提交了口令");
    t.eq(bodies[0].remember, false, "提交带 remember: false");
    // 3. 口令对了以后自动读不到本机令牌，进 needToken
    await t.until(async () => (await cardTitle(page)) === "无法读取 MineDeck 本机令牌", "接着进 needToken");
    await page.fill(".cs-card .cs-in", line);
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    // 4. 连上装框
    await page.waitForSelector(".cs-iframe");
    const ops = t.mock.state.cloudOps.map(o => o.op);
    t.eq(ops.filter(o => o === "hostkey").length, 1, "调了一次 hostkey");
    t.eq(ops.filter(o => o === "token").length, 1, "调了一次 token");
    // 5. 确认过的主机密钥不再问：断开重连直接要口令
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "回本机");
    await t.state({ cloudConn: { [HZ]: { state: "idle" } } }); // 模拟连接已断开
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "输入私钥口令", "重连不再问主机密钥；口令没记住，所以要口令");
    t.eq(t.mock.state.cloudServers.find(s => s.id === HZ).sshHostKey, SEEN, "确认过的主机密钥写进了列表的 sshHostKey");
  },

  "云服务器外壳：SSH 记住了口令时重连直接连上；主机密钥换了一把照样再问，改了主机以后旧的确认作废": async t => {
    const A = "ssh-ed25519 SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA";
    const B = "ssh-ed25519 SHA256:BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB";
    await t.state({ cloudConn: { [HZ]: { hostKey: "new", seenHostKey: A, keyPassphrase: "key-pw-123" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "核对「杭州 VPS」的主机密钥", "先核对 A");
    await page.click('.cs-card-acts .k-btn:has-text("指纹一致，继续")');
    await t.until(async () => (await cardTitle(page)) === "输入私钥口令", "要口令");
    await page.fill(".cs-card .cs-in", "key-pw-123"); // 开关默认记住
    await page.click('.cs-card-acts .k-btn:has-text("连接")');
    await page.waitForSelector(".cs-iframe");
    // 记住了口令、A 也确认过：断开重连直接连上
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "回本机");
    await t.state({ cloudConn: { [HZ]: { state: "idle" } } });
    await pickFromMenu(page, "杭州 VPS");
    await page.waitForSelector(".cs-iframe");
    t.ok(true, "记住了口令、确认过的主机密钥，重连直接装上框");
    // 服务器换成 B：照样再问（不是「确认过一次就永远不问」）
    await pickFromMenu(page, "本机");
    await t.until(() => overlayHidden(page), "回本机");
    await t.state({ cloudConn: { [HZ]: { state: "idle", hostKey: "changed", seenHostKey: B, savedHostKey: A } } });
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "「杭州 VPS」的主机密钥已变更", "换了一把照样再问");
    // 拿着这张卡时设置里改了主机：旧的确认作废（400），列表里记下的主机密钥清掉
    const r = await page.evaluate(async ([id, b]) => {
      const tok = localStorage.getItem("amh_token");
      const put = await fetch(`/api/cloud/servers/${id}`, { method: "PUT", headers: { "Content-Type": "application/json", "X-Token": tok }, body: JSON.stringify({ name: "杭州 VPS", method: "ssh", sshHost: "198.51.100.99", sshPort: 22, sshUser: "ubuntu", sshAuth: "key", sshKeyPath: "C:\\Users\\you\\.ssh\\id_ed25519" }) });
      const hk = await fetch(`/api/cloud/servers/${id}/hostkey`, { method: "POST", headers: { "Content-Type": "application/json", "X-Token": tok }, body: JSON.stringify({ hostKey: b }) });
      const bad = await fetch(`/api/cloud/servers/${id}/hostkey`, { method: "POST", headers: { "Content-Type": "application/json", "X-Token": tok }, body: JSON.stringify({ hostKey: [b] }) });
      return { put: put.status, hk: hk.status, bad: bad.status };
    }, [HZ, B]);
    t.eq(r.put, 200, "改主机成功");
    t.eq(r.hk, 400, "改了主机以后旧的主机密钥确认作废");
    t.eq(r.bad, 400, "主机密钥不是字符串的不认");
    t.ok(!t.mock.state.cloudServers.find(s => s.id === HZ).sshHostKey, "主机变了，列表里记下的主机密钥清掉");
    const n = t.errors.filter(e => e.includes("status of 400")).length;
    t.eq(n, 2, "浏览器记下了预期的两条 400");
    t.errors = t.errors.filter(e => !e.includes("status of 400"));
  },

  "云服务器外壳：留住旧卡上的「切回本机」「编辑…」，换台以后再点不作用到新台": async t => {
    await t.state({ cloudConn: { [HZ]: { connect: "sshAuthFailed", detail: "Permission denied (publickey)." }, [TOKYO]: { password: "pw-tokyo" } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "杭州 VPS");
    await t.until(async () => (await cardTitle(page)) === "「杭州 VPS」的 SSH 认证失败", "杭州的认证失败卡");
    await page.evaluate(() => {
      const btns = [...document.querySelectorAll(".cs-card-acts .k-btn")];
      window.__oldBack = btns.find(b => b.textContent === "切回本机");
      window.__oldEdit = btns.find(b => b.textContent === "编辑…");
    });
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "登录「东京 VPS」", "换成东京的卡");
    const hash0 = await page.evaluate(() => location.hash);
    const leaves0 = t.mock.state.cloudOps.filter(o => o.op === "leave" || o.op === "disconnect").length;
    await page.evaluate(() => { window.__oldBack.click(); window.__oldEdit.click(); });
    await page.waitForTimeout(400);
    t.eq(await pillName(page), "东京 VPS", "还在东京");
    t.eq(await cardTitle(page), "登录「东京 VPS」", "东京的卡还在");
    t.eq(t.mock.state.cloudOps.filter(o => o.op === "leave" || o.op === "disconnect").length, leaves0, "没有给东京发 leave 或 disconnect");
    t.eq(await page.evaluate(() => location.hash), hash0, "路由没变");
  },

  "云服务器外壳：证书核对卡换成 minedeck tls-fingerprint 命令（带复制键），旧办法留一行淡字": async t => {
    const FP = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
    await t.state({ cloudConn: { [TOKYO]: { connect: "certUnknown", seenFingerprint: FP } } });
    const page = await openWithPill(t);
    await pickFromMenu(page, "东京 VPS");
    await t.until(async () => (await cardTitle(page)) === "核对「东京 VPS」的证书", "证书核对卡出现");

    const card = await page.evaluate(() => {
      const c = document.querySelector(".cs-card");
      const row = [...c.querySelectorAll(".cs-copy-row")].find(r => r.textContent.includes("tls-fingerprint"));
      const faint = c.querySelector(".cs-faint");
      return {
        text: c.textContent,
        cmd: row ? row.querySelector(".cs-code").textContent : "",
        hasCopy: row ? !!row.querySelector('button[aria-label="复制命令"]') : false,
        faint: faint ? faint.textContent : "",
      };
    });
    t.eq(card.cmd, "sudo -u minedeck minedeck tls-fingerprint", "新命令排成带复制键的命令行");
    t.ok(card.hasCopy, "新命令右边有复制键");
    t.ok(card.text.includes("运行上述命令可查看证书指纹，输出应与上方一致。"), "说明输出应与上方一致");
    t.ok(card.faint.includes("较早版本无此命令，可运行 sudo openssl x509 -in /var/lib/minedeck/data/tls-selfsigned.crt -noout -fingerprint -sha256"), "旧办法留一行淡字：" + card.faint);

    // 复制键真的复制命令
    await page.evaluate(() => {
      window.__copied = [];
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async txt => { window.__copied.push(txt); } } });
    });
    await page.click('.cs-card .cs-copy-row:has-text("tls-fingerprint") button[aria-label="复制命令"]');
    await t.until(() => page.evaluate(() => window.__copied.length === 1), "应复制命令");
    t.eq(await page.evaluate(() => window.__copied[0]), "sudo -u minedeck minedeck tls-fingerprint", "复制的是新命令");
  },
};
