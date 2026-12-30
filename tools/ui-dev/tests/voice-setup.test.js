// #48「开启远程语音」（作者 12-09 定，草图 design-system/redesign/voice-ask.js、detail-net.js、task.js）：
// 首页、详情页点「启动」时按后端的 askNow 问一次（询问、进行中、某一步失败的样子，「不需要」记下来），
// 联机页语音卡（没装 SVC 也显示、就地一步步走、失败给重试、拦下的原因），自建 frps 的「语音 UDP」一行，任务页认得 voice。
"use strict";

const CREATE = "机械动力整合包"; // Forge 1.20.1、停着、装了 Simple Voice Chat（仿真后端音乐共享那一份）
const SURV = "生存服 · 朋友"; // Paper 1.21.4、运行中、没装 Simple Voice Chat
const enc = encodeURIComponent;
const startBtn = name => `[data-inst="${name}"] .hm-btn-go, [data-inst="${name}"] .hm-rc-act`;
const gameTunnel = (inst, o = {}) => ({ id: "g-" + inst.length, name: "create_game", platformName: "create_game", provider: "openfrp", proxyId: "203117",
  nodeId: 17, nodeName: "镇江多线", boundInstance: inst, purpose: "game", running: false, autoStart: true, publicAddr: "cn-zj-bgp-1.openfrp.top:23456",
  hasCredential: true, ...o });
// 仿真后端的启动只记一笔（state.starts），不改状态
const starts = (t, name) => (t.mock.state.starts || []).filter(x => x.inst === name).length;
const dlg = '#dialogs .k-dlg:has(.vs-steps)';

async function rowStates(page) {
  return page.$$eval(`${dlg} .vs-row`, rs => rs.map(r => r.dataset.vsK + ":" + r.className.replace("vs-row is-", "")));
}

module.exports = {
  "Mac：只有主机能按程序采集时才出现同时安装音乐共享组件的开关": async t => {
    for (const cap of ["mac", "none"]) {
      await t.state({ platform: "darwin", accounts: { openfrp: { state: "connected" } },
        tunnels: [gameTunnel(CREATE)], music: { cap }, inst: { name: CREATE, importPending: 0 } });
      const page = await t.open(`#/inst/${enc(CREATE)}/console`, { host: "mac" });
      await page.click(".in-btn-go");
      await page.waitForSelector(dlg);
      t.eq(await page.locator(`${dlg} .k-sw-row:has-text("同时安装音乐共享组件")`).count(), cap === "mac" ? 1 : 0, "匹配音频采集能力");
    }
  },

  "首页点「启动」：该问时问一次，「不需要」记下来照常开服，以后不再问": async t => {
    await t.state({ accounts: { openfrp: { state: "connected" } }, tunnels: [gameTunnel(CREATE)] });
    const page = await t.open("#/", { theme: "light" });
    await page.locator(startBtn(CREATE)).first().click();
    await page.waitForSelector(dlg);
    t.eq((await page.textContent(`${dlg} .k-dlg-title`)).trim(), `为「${CREATE}」开启远程语音`, "标题点名是哪台服务器");
    t.eq(JSON.stringify(await rowStates(page)), JSON.stringify(["svc:skip", "tunnel:wait", "host:wait"]), "三行：已装的 SVC 跳过");
    t.ok((await page.textContent(`${dlg} [data-vs-k="svc"] .vs-v`)).includes("已安装"), "SVC 那一行写已安装的版本");
    t.eq((await page.textContent(`${dlg} [data-vs-k="tunnel"] .vs-v`)).trim(), "OpenFrp · #17 镇江多线", "隧道那一行写建在哪个节点");
    t.ok(await page.locator(`${dlg} .k-sw-row:has-text("同时安装音乐共享组件")`).count() === 1, "能用音乐共享：给开关");
    t.eq(await page.locator(`${dlg} [data-key="no"]`).getAttribute("data-tip"), "以后启动这台服务器时不再询问；可在「联机」页随时开启", "「不需要」的悬停");
    t.ok(starts(t, CREATE) === 0, "问的时候还没开服");
    await page.click(`${dlg} [data-key="no"]`);
    await t.until(() => starts(t, CREATE) === 1, "照常开服");
    t.eq(t.mock.state.startflow.ask[CREATE], "no", "记下「不需要」");
    t.ok(!t.mock.state.tunnels.some(x => x.purpose === "voice"), "没建语音隧道");

    // 再开一次：不再问
    await page.reload();
    await page.locator(startBtn(CREATE)).first().click();
    await t.until(() => starts(t, CREATE) === 2, "直接开服");
    t.ok(await page.locator(dlg).count() === 0, "不再问");
  },

  "详情页点「启动」：「开启并启动」一步一步做完再开服；勾了音乐共享组件多一行；进行中关不掉": async t => {
    await t.state({ accounts: { openfrp: { state: "connected" } }, tunnels: [gameTunnel(CREATE)], startflow: { stepMs: 400 },
      inst: { name: CREATE, importPending: 0 } }); // 不让待处理文件的弹窗先出来
    const page = await t.open(`#/inst/${enc(CREATE)}/console`);
    await page.click(".in-btn-go");
    await page.waitForSelector(dlg);
    await page.locator(`${dlg} .k-sw-row:has-text("同时安装音乐共享组件") .k-sw`).click();
    await t.until(async () => (await rowStates(page)).length === 4, "开关打开时多一行");
    t.eq((await page.textContent(`${dlg} [data-vs-k="bridge"] .vs-nm`)).trim(), "安装音乐共享组件", "多的那一行");
    await page.click(`${dlg} [data-key="go"]`);
    await t.until(async () => (await page.locator(`${dlg} [data-key="go"]`).textContent()).includes("开启中"), "主键写「开启中」");
    t.eq(await page.locator(`${dlg} [data-key="no"]`).getAttribute("aria-disabled"), "true", "进行中两颗都灰着");
    t.eq(await page.locator(`${dlg} [data-key="go"]`).getAttribute("aria-disabled"), "true", "进行中两颗都灰着（主键是中性灰）");
    await page.keyboard.press("Escape");
    await page.mouse.click(5, 300);
    t.ok(await page.locator(dlg).count() === 1, "进行中 Esc、点遮罩都关不掉");
    await t.until(async () => (await rowStates(page)).includes("tunnel:run"), "一行一行走");
    t.ok(starts(t, CREATE) === 0, "做完以前不开服");
    await t.until(() => starts(t, CREATE) === 1, "全部做完接着开服", 6000);
    await t.until(async () => (await page.locator(dlg).count()) === 0, "对话框收起");
    t.ok(t.mock.state.tunnels.some(x => x.purpose === "voice" && x.boundInstance === CREATE && x.autoStart === true), "建了语音隧道，跟随同游戏隧道");
    t.eq(t.mock.state.music.inst[CREATE].bridge, "main", "装了音乐共享组件");
    t.eq(t.mock.state.startflow.ask[CREATE], "yes", "记下开启过");
    t.ok(await page.locator(".k-toast").count() === 0, "做完不另弹提示");
  },

  "中途失败：那一行标红、一句报错加复制，两颗键换成「关闭」「仅启动服务器」；下次再问，从没做完的那一步接着做": async t => {
    await t.state({ accounts: { natfrp: { state: "connected" } }, startflow: { fail: "tunnel", stepMs: 150 },
      tunnels: [gameTunnel(CREATE, { provider: "natfrp", nodeId: 5, nodeName: "浙江移动PLUS1" })],
      music: { inst: { [CREATE]: { svc: false } } } });
    const page = await t.open("#/", { theme: "dark" });
    await page.locator(startBtn(CREATE)).first().click();
    await page.waitForSelector(dlg);
    t.eq(JSON.stringify(await rowStates(page)), JSON.stringify(["svc:wait", "tunnel:wait", "host:wait"]), "没装 SVC：三行都还没做");
    t.ok((await page.textContent(`${dlg} [data-vs-k="svc"] .vs-v`)).includes("Modrinth · Forge 1.20.1"), "从 Modrinth 装 Forge 1.20.1 的");
    await page.click(`${dlg} [data-key="go"]`);
    await page.waitForSelector(`${dlg} .vs-err`, { timeout: 6000 });
    t.eq(JSON.stringify(await rowStates(page)), JSON.stringify(["svc:ok", "tunnel:bad", "host:wait"]), "做完的打勾、失败的标红");
    t.eq((await page.textContent(`${dlg} .vs-err-txt`)).trim(), "新建语音隧道失败：隧道数量已达账户上限", "一句结论");
    t.ok(await page.locator(`${dlg} .vs-err button[aria-label="复制报错信息"]`).count() === 1, "复制原文");
    t.ok(await page.locator(`${dlg} .k-sw-row:has-text("同时安装音乐共享组件")`).count() === 0, "开关收起");
    t.eq((await page.textContent(`${dlg} [data-key="no"]`)).trim(), "关闭", "左键换成关闭");
    t.eq((await page.textContent(`${dlg} [data-key="go"]`)).trim(), "仅启动服务器", "主键换成仅启动服务器");
    t.ok(starts(t, CREATE) === 0, "失败了没开服");
    await page.click(`${dlg} [data-key="go"]`);
    await t.until(() => starts(t, CREATE) === 1, "点了照常开服");
    t.ok(!t.mock.state.startflow.ask[CREATE], "没回答过：下次还问");
    t.ok(t.mock.state.music.inst[CREATE].svc === true, "装好的 SVC 留着");

    // 再开：还问；这次做完（失败只摆了一次），SVC 那一步跳过
    await page.reload();
    await page.locator(startBtn(CREATE)).first().click();
    await page.waitForSelector(dlg);
    t.eq((await rowStates(page))[0], "svc:skip", "装过的 SVC 这次跳过");
    await page.click(`${dlg} [data-key="go"]`);
    await t.until(() => starts(t, CREATE) === 2, "做完开服", 6000);
    t.ok(t.mock.state.tunnels.some(x => x.purpose === "voice" && x.boundInstance === CREATE), "语音隧道建好了");

    // 「关闭」是这次不开服
    await t.state({ startflow: { ask: { [CREATE]: "" }, fail: "host" } });
    t.mock.state.tunnels = t.mock.state.tunnels.filter(x => x.purpose !== "voice");
    await t.state({ tunnels: t.mock.state.tunnels });
    await page.reload();
    await page.locator(startBtn(CREATE)).first().click();
    await page.waitForSelector(dlg);
    await page.click(`${dlg} [data-key="go"]`);
    await page.waitForSelector(`${dlg} .vs-err`, { timeout: 6000 });
    await page.click(`${dlg} [data-key="no"]`);
    await t.until(async () => (await page.locator(dlg).count()) === 0, "关掉");
    await page.waitForTimeout(200);
    t.ok(starts(t, CREATE) === 2, "「关闭」不开服");
  },

  "不问的情况：局域网、装不了 SVC 的核心、没有游戏隧道、账户没连；Esc 是这次不开服": async t => {
    // 账户没连：不问（后端 block），照常开服
    await t.state({ tunnels: [gameTunnel(CREATE)] });
    const page = await t.open("#/");
    await page.locator(startBtn(CREATE)).first().click();
    await t.until(() => starts(t, CREATE) === 1, "账户没连：照常开服");
    t.ok(await page.locator(dlg).count() === 0, "账户没连不问");

    // Esc：这次不开服
    await t.state({ accounts: { openfrp: { state: "connected" } } });
    await page.reload();
    await page.locator(startBtn(CREATE)).first().click();
    await page.waitForSelector(dlg);
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator(dlg).count()) === 0, "Esc 关掉");
    await page.waitForTimeout(200);
    t.ok(starts(t, CREATE) === 1, "Esc 不开服");
    t.ok(!t.mock.state.startflow || !t.mock.state.startflow.ask[CREATE], "Esc 不算回答");

    // 局域网：不问、不去取语音状态
    await t.state({ local: false });
    const lan = await t.open("#/");
    const asked = [];
    lan.on("request", r => { if (/\/api\/instances\/[^/]+\/voice/.test(r.url())) asked.push(r.url()); });
    await lan.locator(startBtn(CREATE)).first().click();
    await t.until(() => starts(t, CREATE) === 2, "局域网照常开服");
    t.ok(await lan.locator(dlg).count() === 0, "局域网不问");
    t.eq(JSON.stringify(asked), "[]", "局域网不去取语音状态");

    // 装不了 SVC 的核心（代理端）、没有游戏隧道的：不问
    await t.state({ local: true });
    const p2 = await t.open("#/");
    await p2.locator(startBtn("群组代理")).first().click();
    await t.until(() => starts(t, "群组代理") === 1, "代理端照常开服");
    t.ok(await p2.locator(dlg).count() === 0, "代理端不问");
    const v = await p2.evaluate(n => fetch(`/api/instances/${encodeURIComponent(n)}/voice`, { headers: { "X-Token": "mock" } }).then(r => r.json()), SURV);
    t.ok(!v.data.askNow && v.data.capable && v.data.block, "生存服绑的游戏隧道账户没连：不问");
  },

  "联机页语音卡：没装 SVC 也显示，就地一步步走，失败给重试；节点不支持 UDP、局域网时拦下": async t => {
    await t.state({ accounts: { openfrp: { state: "connected" } }, startflow: { fail: "tunnel", stepMs: 150 },
      tunnels: [gameTunnel(SURV, { nodeId: 31, nodeName: "十堰电信", running: true, online: true })] });
    const page = await t.open(`#/inst/${enc(SURV)}/net`, { theme: "light" });
    await page.waitForSelector(".nt-voice-card.is-empty");
    t.eq((await page.textContent(".nt-voice-card .nt-vline")).trim(), "未安装 Simple Voice Chat", "没装 SVC 也显示");
    const btn = page.locator(".nt-voice-card .k-btn-pri");
    t.ok((await btn.textContent()).includes("安装并新建语音隧道"), "没装时的主键");
    // 游戏隧道的节点不支持 UDP：拦下
    await t.until(async () => (await btn.getAttribute("aria-disabled")) === "true", "节点不支持 UDP 时拦下");
    await btn.click({ force: true });
    await page.waitForSelector(".k-tip");
    t.eq((await page.textContent(".k-tip")).trim(), "当前节点不支持 UDP，请先为游戏隧道更换支持 UDP 的节点", "点了说原因");

    // 换到支持 UDP 的节点：能点；第一次在新建隧道那一步失败，给重试
    const tun = t.mock.state.tunnels.find(x => x.boundInstance === SURV);
    await t.state({ tunnels: [{ ...tun, nodeId: 17, nodeName: "镇江多线" }] });
    await page.reload();
    await page.waitForSelector(".nt-voice-card.is-empty .k-btn-pri");
    await t.until(async () => (await page.locator(".nt-voice-card .k-btn-pri").getAttribute("aria-disabled")) !== "true", "能点");
    await page.click(".nt-voice-card .k-btn-pri");
    await page.waitForSelector(".nt-voice-card .vs-steps");
    await page.waitForSelector(".nt-voice-card .vs-err", { timeout: 6000 });
    t.ok((await page.textContent(".nt-voice-card .vs-err-txt")).includes("隧道数量已达账户上限"), "报错写原因");
    const retry = page.locator(".nt-voice-card .nt-vretry button");
    t.eq((await retry.textContent()).trim(), "重试", "给重试");
    t.eq(await retry.getAttribute("data-tip"), "从未完成的那一步继续", "重试的悬停");
    await retry.click();
    await page.waitForSelector(".nt-voice-card:not(.is-empty)", { timeout: 6000 });
    t.ok((await page.textContent(".nt-voice-card")).includes("语音地址"), "做完换成语音隧道那一块");
    t.ok(t.mock.state.music.inst[SURV].svc === true, "装了 SVC（Paper 装进 plugins）");

    // 局域网打开：拦下
    await t.state({ local: false, tunnels: [{ ...tun, nodeId: 17, nodeName: "镇江多线" }] });
    const lan = await t.open(`#/inst/${enc(SURV)}/net`);
    await lan.waitForSelector(".nt-voice-card.is-empty .k-btn-pri");
    t.eq((await lan.textContent(".nt-voice-card .nt-vline")).trim().startsWith("已安装 Simple Voice Chat"), true, "装过的写已安装");
    t.eq((await lan.textContent(".nt-voice-card .k-btn-pri")).trim(), "新建语音隧道", "装过的主键");
    await lan.locator(".nt-voice-card .k-btn-pri").click({ force: true });
    await lan.waitForSelector(".k-tip");
    t.eq((await lan.textContent(".k-tip")).trim(), "仅支持在运行 MineDeck 的电脑上操作", "局域网拦下");
  },

  "一键装不了 SVC 的核心（Banner）：自己装好了的，联机页照样给新建语音隧道，点「启动」不问；没装的不出语音卡": async t => {
    // 仿真后端里「机械动力整合包」装着 SVC；把它的核心换成 Banner（一键装不了，v3.3.x 的联机页认得出自己装的 SVC、给新建语音隧道）
    await t.state({ accounts: { openfrp: { state: "connected" } }, startflow: { stepMs: 150 },
      tunnels: [gameTunnel(CREATE, { running: true, online: true })], inst: { name: CREATE, core: "banner", importPending: 0 } });
    const page = await t.open(`#/inst/${enc(CREATE)}/net`, { theme: "light" });
    await page.waitForSelector(".nt-voice-card.is-empty .k-btn-pri");
    t.ok((await page.textContent(".nt-voice-card .nt-vline")).trim().startsWith("已安装 Simple Voice Chat"), "认出自己装的 SVC");
    t.eq((await page.textContent(".nt-voice-card .k-btn-pri")).trim(), "新建语音隧道", "给新建语音隧道");
    await t.until(async () => (await page.locator(".nt-voice-card .k-btn-pri").getAttribute("aria-disabled")) !== "true", "能点");
    await page.click(".nt-voice-card .k-btn-pri");
    await page.waitForSelector(".nt-voice-card:not(.is-empty)", { timeout: 6000 });
    t.ok(t.mock.state.tunnels.some(x => x.purpose === "voice" && x.boundInstance === CREATE), "建了语音隧道");
    t.eq(t.mock.state.music.inst[CREATE].voiceHost, t.mock.state.tunnels.find(x => x.purpose === "voice" && x.boundInstance === CREATE).publicAddr, "写了 voice_host");

    // 点「启动」不问：只对一键装得了的核心问
    await t.state({ tunnels: [gameTunnel(CREATE)], startflow: { reset: true } });
    const home = await t.open("#/");
    const view = n => home.evaluate(x => fetch(`/api/instances/${encodeURIComponent(x)}/voice`, { headers: { "X-Token": "mock" } }).then(r => r.json()), n);
    const v = await view(CREATE);
    t.ok(!v.data.capable && !v.data.askNow && !v.data.block, "后端：一键装不了、不问，但开得了");
    await home.locator(startBtn(CREATE)).first().click();
    await t.until(() => starts(t, CREATE) === 1, "照常开服");
    t.ok(await home.locator(dlg).count() === 0, "不问");

    // 没装 SVC 的 Banner：不出语音卡，后端说原因
    await t.state({ music: { inst: { [CREATE]: { svc: false } } } });
    t.eq((await view(CREATE)).data.block, "这种核心暂不支持一键安装 Simple Voice Chat", "没装的说原因");
    const p2 = await t.open(`#/inst/${enc(CREATE)}/net`);
    await p2.waitForSelector(".nt-bound .nt-card");
    t.ok(await p2.locator(".nt-voice-card").count() === 0, "没装 SVC：不出语音卡");
  },

  "自建 frps 的「语音 UDP」一行：开启、走的时候写哪一步、失败一句短话加重试、开了以后状态和删除": async t => {
    await t.state({ stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } }, startflow: { fail: "svc", stepMs: 250 },
      tunnels: [{ id: "cus1", name: "生存服-frps", provider: "custom", serverAddr: "", serverPort: 0, localPort: 25565, remotePort: 30001,
        boundInstance: SURV, autoStart: true, running: true, online: true, purpose: "game", proto: "tcp", hasCredential: false, publicAddr: "frp.global.example:30001" }] });
    const page = await t.open(`#/inst/${enc(SURV)}/net`, { theme: "light" });
    await page.waitForSelector(".nt-fvoice");
    t.ok((await page.textContent(".nt-fvoice .nt-fv-name")).includes("语音"), "一行「语音 UDP」");
    const on = page.locator(".nt-fvoice button:has-text(\"开启\")");
    t.eq(await on.getAttribute("data-tip"), "从 Modrinth 安装 Simple Voice Chat，新建 UDP 隧道，并自动写入 voice_host", "没装 SVC 时的悬停");
    await on.click();
    await t.until(async () => ((await page.textContent(".nt-fvoice")) || "").includes("正在安装 Simple Voice Chat"), "写正在做哪一步");
    await page.waitForSelector(".nt-fvoice .nt-fv-bad", { timeout: 6000 });
    t.eq((await page.textContent(".nt-fvoice .nt-fv-bad")).trim(), "安装 Simple Voice Chat 失败", "失败一句短话");
    t.ok((await page.locator(".nt-fvoice .nt-fv-bad").getAttribute("data-tip")).includes("api.modrinth.com"), "原句进悬停");
    await page.click(".nt-fvoice button:has-text(\"重试\")");
    await page.waitForSelector(".nt-fvoice .nt-fv-st .nt-dot", { timeout: 6000 });
    const v = t.mock.state.tunnels.find(x => x.purpose === "voice" && x.boundInstance === SURV);
    t.ok(v && v.provider === "custom" && v.proto === "udp" && v.remotePort === 30001 && v.autoStart === true, "UDP、公网端口同游戏、跟随同游戏");
    t.eq(t.mock.state.music.inst[SURV].voiceHost, "frp.global.example:30001", "写了 voice_host");

    // 删除：确认框点名
    await page.click(".nt-fvoice button[aria-label=\"删除语音隧道\"]");
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq((await page.textContent("#dialogs .k-dlg-title")).trim(), `删除语音隧道「${v.name}」？`, "确认框点名");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => !t.mock.state.tunnels.some(x => x.purpose === "voice"), "删掉了");
    await page.waitForSelector(".nt-fvoice button:has-text(\"开启\")");
  },

  "自建 frps 的语音隧道跟着游戏隧道：关掉一起关并清语音地址，再开一起开、地址写回，改公网端口跟着改": async t => {
    const FRPS = { stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } } };
    await t.state({ ...FRPS, tunnels: [
      { id: "cus1", name: "生存服-frps", provider: "custom", serverAddr: "", serverPort: 0, localPort: 25565, remotePort: 30001, boundInstance: SURV,
        autoStart: true, running: true, online: true, purpose: "game", proto: "tcp", hasCredential: false, publicAddr: "frp.global.example:30001" },
      { id: "cusv", name: "生存服-frps-voice", provider: "custom", serverAddr: "", serverPort: 0, localPort: 24454, remotePort: 30001, boundInstance: SURV,
        autoStart: true, running: true, online: true, purpose: "voice", proto: "udp", hasCredential: false, publicAddr: "frp.global.example:30001" },
    ], music: { inst: { [SURV]: { svc: true, svcVersion: "2.6.27", voiceFound: true, voicePort: 24454, voiceHost: "frp.global.example:30001", voiceHostWritten: "frp.global.example:30001" } } } });
    const page = await t.open(`#/inst/${enc(SURV)}/net`, { theme: "light" });
    await page.waitForSelector(".nt-fvoice .nt-fv-st");
    const tun = id => t.mock.state.tunnels.find(x => x.id === id);
    const host = () => t.mock.state.music.inst[SURV].voiceHost;

    // 关掉自建 frps：语音那一条一起停、一起取消跟随（还绑着，再开时接着用），MineDeck 照它写的语音地址清掉
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => tun("cus1").running === false && tun("cus1").autoStart === false && tun("cusv").running === false && tun("cusv").autoStart === false,
      "语音隧道跟着一起停、一起取消跟随");
    t.eq(tun("cusv").boundInstance, SURV, "语音隧道还绑着这台服务器");
    await t.until(() => host() === "", "语音地址清掉");
    await t.until(async () => (await page.locator(".nt-fvoice").count()) === 0, "关着的时候没有「语音 UDP」那一行");

    // 再开（公网端口没变）：两条一起连上、一起跟随，语音地址写回去
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => tun("cus1").running && tun("cus1").autoStart && tun("cusv").running && tun("cusv").autoStart, "两条一起连上、一起跟随");
    await t.until(() => host() === "frp.global.example:30001", "语音地址写回去");
    await page.waitForSelector(".nt-fvoice .nt-fv-st");

    // 改公网端口：语音那一条跟着改、重新连上；连上以后语音地址换成新的
    await page.locator('.np-frpp input[aria-label="公网端口"]').first().fill("30077");
    await page.click(".np-frps-foot button");
    await t.until(() => +tun("cus1").remotePort === 30077 && +tun("cusv").remotePort === 30077 && tun("cusv").running && tun("cusv").autoStart,
      "语音隧道的公网端口跟着改、重新连上");
    await t.until(() => host() === "frp.global.example:30077", "连上以后语音地址换成新的");

    // 这一页开着的时候，人在别处把语音地址改成了自己填的（页面上记着的还是旧样子）：关掉自建 frps 时不动它
    await t.state({ music: { inst: { [SURV]: { voiceHost: "voice.example.org:24454" } } } });
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => tun("cusv").running === false && tun("cusv").autoStart === false, "照样一起停");
    t.eq(host(), "voice.example.org:24454", "自己填的语音地址没有动");
    // 关着的时候语音地址是空的、页面上记着的也是空的，之后人在别处填了自己的地址：再打开时现取一次，不拿隧道地址盖它
    await t.state({ music: { inst: { [SURV]: { voiceHost: "" } } } });
    await page.reload();
    await page.waitForSelector(".np-frps-foot button");
    await t.state({ music: { inst: { [SURV]: { voiceHost: "voice.example.org:24454" } } } });
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => tun("cus1").running && tun("cusv").running && tun("cusv").autoStart, "照样一起开");
    await t.until(async () => (await page.textContent(".np-frps-foot button")).trim() === "保存", "这次保存做完了");
    t.eq(host(), "voice.example.org:24454", "再打开也不盖自己填的");
  },

  "特意另配的自建 frps 语音隧道不跟着动：单独填了服务端的、公网端口本来就和游戏不一样的": async t => {
    const game = { id: "cus1", name: "生存服-frps", provider: "custom", serverAddr: "", serverPort: 0, localPort: 25565, remotePort: 30001, boundInstance: SURV,
      autoStart: true, running: true, online: true, purpose: "game", proto: "tcp", hasCredential: false, publicAddr: "frp.global.example:30001" };
    const own = { id: "own", name: "自己配的语音", provider: "custom", serverAddr: "voice.example.org", serverPort: 7000, localPort: 24454, remotePort: 31000,
      boundInstance: SURV, autoStart: true, running: true, online: true, purpose: "voice", proto: "udp", hasCredential: false, publicAddr: "voice.example.org:31000" };
    await t.state({ stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } }, tunnels: [game, own],
      music: { inst: { [SURV]: { svc: true, svcVersion: "2.6.27", voiceFound: true, voicePort: 24454, voiceHost: "voice.example.org:31000" } } } });
    const page = await t.open(`#/inst/${enc(SURV)}/net`, { theme: "light" });
    await page.waitForSelector(".np-frps-foot button");
    const tun = id => t.mock.state.tunnels.find(x => x.id === id);
    const host = () => t.mock.state.music.inst[SURV].voiceHost;
    const untouched = id => { const v = tun(id); return v.running === true && v.autoStart === true && v.boundInstance === SURV; };

    // 单独填了服务端的：改游戏的公网端口、关掉自建 frps，它的端口、运行、跟随、语音地址都不变
    await page.locator('.np-frpp input[aria-label="公网端口"]').first().fill("30002");
    await page.click(".np-frps-foot button");
    await t.until(() => +tun("cus1").remotePort === 30002 && tun("cus1").running, "游戏隧道改了端口、连上了");
    t.ok(untouched("own") && +tun("own").remotePort === 31000, "另配的语音隧道没有被改端口");
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => tun("cus1").running === false && tun("cus1").autoStart === false, "游戏隧道关了");
    t.ok(untouched("own") && +tun("own").remotePort === 31000, "另配的语音隧道没有跟着停");
    t.eq(host(), "voice.example.org:31000", "语音地址没有动");

    // 用的是同一个 frps、公网端口却是自己另定的：一起关、一起开，端口不跟着游戏的改
    await t.state({ tunnels: [{ ...game, remotePort: 30002 }, { ...own, id: "same", name: "同一台的语音", serverAddr: "", serverPort: 0, publicAddr: "frp.global.example:31000" }],
      music: { inst: { [SURV]: { voiceHost: "frp.global.example:31000" } } } });
    await page.reload();
    await page.waitForSelector(".nt-fvoice .nt-fv-st");
    await page.locator('.np-frpp input[aria-label="公网端口"]').first().fill("30003");
    await page.click(".np-frps-foot button");
    await t.until(() => +tun("cus1").remotePort === 30003 && tun("cus1").running, "游戏隧道改了端口");
    t.ok(untouched("same") && +tun("same").remotePort === 31000, "端口本来就不一样的语音隧道不跟着改");
    t.eq(host(), "frp.global.example:31000", "语音地址没有动");

    // 游戏隧道还是老的、单独填了服务端的那种，语音走设置里的 frps、端口碰巧和游戏的一样：改游戏的端口不带它
    await t.state({ tunnels: [{ ...game, serverAddr: "old.example.net", serverPort: 7000, remotePort: 30001, publicAddr: "old.example.net:30001" },
      { ...own, id: "gv", name: "设置里那台的语音", serverAddr: "", serverPort: 0, remotePort: 30001, publicAddr: "frp.global.example:30001" }],
      music: { inst: { [SURV]: { voiceHost: "frp.global.example:30001" } } } });
    await page.reload();
    await page.waitForSelector(".np-frps-foot button");
    await page.locator('.np-frpp input[aria-label="公网端口"]').first().fill("30077");
    await page.click(".np-frps-foot button");
    await t.until(() => +tun("cus1").remotePort === 30077 && tun("cus1").running, "老的游戏隧道改了端口");
    t.ok(untouched("gv") && +tun("gv").remotePort === 30001, "走设置里那台 frps 的语音隧道不跟着改");

    // 同时绑着两条语音隧道，语音地址是照单独配的那条（还开着）写的：关掉自建 frps 只停设置里那台的，不清这个地址
    await t.state({ tunnels: [{ ...game }, { ...own }, { ...own, id: "gv", name: "设置里那台的语音", serverAddr: "", serverPort: 0, remotePort: 30001, publicAddr: "frp.global.example:30001" }],
      music: { inst: { [SURV]: { voiceHost: "voice.example.org:31000" } } } });
    await page.reload();
    await page.waitForSelector(".np-frps-foot button");
    await page.click(".np-frpp .k-sw");
    await page.click(".np-frps-foot button");
    await t.until(() => tun("cus1").running === false && tun("gv").running === false && tun("gv").autoStart === false, "设置里那台的语音隧道跟着游戏隧道关了");
    await t.until(async () => (await page.textContent(".np-frps-foot button")).trim() !== "保存", "这次保存做完了");
    t.ok(untouched("own"), "单独配的那条照旧开着");
    t.eq(host(), "voice.example.org:31000", "照单独那条写的语音地址没有清");
  },

  "在自建 frps 和平台之间换：另一边的语音隧道跟着停掉、解绑，新的这一边能新建": async t => {
    await t.state({ accounts: { openfrp: { state: "connected" } }, stage3: { frps: { addr: "frp.global.example", port: 7000, tokenSet: true } },
      startflow: { stepMs: 120 }, inst: { name: CREATE, importPending: 0 }, tunnels: [
        { id: "cus1", name: "create-frps", provider: "custom", serverAddr: "", serverPort: 0, localPort: 25565, remotePort: 30001, boundInstance: CREATE,
          autoStart: true, running: true, online: true, purpose: "game", proto: "tcp", hasCredential: false, publicAddr: "frp.global.example:30001" },
        { id: "cusv", name: "create-frps-voice", provider: "custom", serverAddr: "", serverPort: 0, localPort: 24454, remotePort: 30001, boundInstance: CREATE,
          autoStart: true, running: true, online: true, purpose: "voice", proto: "udp", hasCredential: false, publicAddr: "frp.global.example:30001" },
      ] });
    const page = await t.open(`#/inst/${enc(CREATE)}/net`, { theme: "light" });
    const tun = id => t.mock.state.tunnels.find(x => x.id === id);
    const ofVoice = () => t.mock.state.tunnels.find(x => x.purpose === "voice" && x.provider === "openfrp" && x.boundInstance === CREATE);

    // 自建 frps → OpenFrp：自建 frps 的游戏隧道解绑，它的语音隧道也一起停掉、解绑，提示里说一句
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector('.np-nd[data-node="12"]');
    await page.click('.np-nd[data-node="12"]');
    await t.until(async () => (await page.locator(".nt-act-btn").getAttribute("aria-disabled")) !== "true", "选定节点后新建按钮亮起");
    await page.click(".nt-act-btn");
    await t.until(() => !tun("cus1").boundInstance && !tun("cusv").boundInstance && tun("cusv").running === false && tun("cusv").autoStart === false,
      "自建 frps 的语音隧道跟着停掉、解绑");
    await page.waitForSelector(".nt-warn-bar");
    t.ok((await page.textContent(".nt-warn-bar")).includes("原自建 frps 的语音隧道已停止并解除绑定"), "提示里说了语音隧道的去向");
    // 这时 OpenFrp 的语音卡给「新建语音隧道」，点了真的在 OpenFrp 上新建（以前会复用自建 frps 的那条、报成功、卡片不变）
    await page.waitForSelector(".nt-voice-card.is-empty .k-btn-pri");
    await t.until(async () => (await page.locator(".nt-voice-card .k-btn-pri").getAttribute("aria-disabled")) !== "true", "能点");
    await page.click(".nt-voice-card.is-empty .k-btn-pri");
    await t.until(() => !!ofVoice(), "在 OpenFrp 上新建了语音隧道");
    await page.waitForSelector(".nt-voice-card:not(.is-empty)", { timeout: 6000 });
    t.eq(t.mock.state.music.inst[CREATE].voiceHost, ofVoice().publicAddr, "语音地址换成 OpenFrp 那条的");

    // OpenFrp → 自建 frps：平台的游戏隧道解绑，平台的语音隧道也一起停掉、解绑
    const ofId = ofVoice().id;
    await page.click('.np-vcard[data-via="lan"]');
    await page.waitForSelector(".np-frpp .k-sw");
    await page.click(".np-frpp .k-sw");
    await page.locator('.np-frpp input[aria-label="公网端口"]').first().fill("30055");
    await page.click(".np-frps-foot button");
    await t.until(() => { const v = tun(ofId); return v && !v.boundInstance && v.running === false && v.autoStart === false; }, "平台的语音隧道跟着停掉、解绑");
    t.ok(t.mock.state.tunnels.some(x => x.provider === "custom" && x.purpose !== "voice" && x.boundInstance === CREATE && x.running), "自建 frps 的游戏隧道连上了");
  },

  "任务页认得 voice：进行中、失败（返回服务器，没有重试）": async t => {
    t.allowStatus(409); // 下面故意撞一次 409，浏览器控制台记一条加载失败，只放过这一条
    await t.state({ accounts: { openfrp: { state: "connected" } }, startflow: { stepMs: 60000 },
      tunnels: [gameTunnel(CREATE), gameTunnel(SURV, { id: "g-surv", nodeId: 12, nodeName: "宿迁电信" })] });
    let page = await t.open("#/");
    const setup = n => page.evaluate(x => fetch(`/api/instances/${encodeURIComponent(x)}/voice/setup`, { method: "POST",
      headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: "{}" }).then(r => r.json()), n);
    const r = await setup(CREATE);
    const tp = page = await t.open(`#/task/${r.data.taskId}`);
    await t.until(async () => ((await tp.textContent("body")) || "").includes("正在开启远程语音"), "进行中的标题");
    t.ok(await tp.locator('[data-tip="正在安装 Simple Voice Chat、新建语音隧道并写入语音地址，不改动其他配置。"]').count() === 1, "说明进标题的悬停");
    t.ok(await tp.locator('button:has-text("取消")').count() === 0, "不能取消");
    const again = await setup(CREATE);
    t.ok(again.ok === false && again.error.includes("正在迁移隧道或开启远程语音"), "同一台正在开启时 409");

    await t.state({ startflow: { stepMs: 50, fail: "tunnel" } });
    const r2 = await setup(SURV);
    const fp = page = await t.open(`#/task/${r2.data.taskId}`);
    await t.until(async () => ((await fp.textContent("body")) || "").includes("远程语音未能开启"), "失败的标题", 6000);
    t.ok(await fp.locator('button:has-text("返回服务器")').count() >= 1, "失败给返回服务器");
    t.ok(await fp.locator('button:has-text("重试")').count() === 0, "没有重试");
  },
};
