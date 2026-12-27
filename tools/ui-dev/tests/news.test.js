// 资讯页（js/pages/news/）和底部胶囊上的新内容小点（js/core/news.js）。正文和外链在 news-links.test.js，窄屏在 narrow-news.test.js。
// 仿真数据在 news-mock.js：19 条，先后是两个专题、模组和插件、四个教程。
"use strict";

const PAPER = "生存服 · 朋友", FORGE = "机械动力整合包", VANILLA = "原版快照测试", PROXY = "群组代理";

async function openNews(t, o = {}) {
  const page = await t.open("#/news", o);
  await page.waitForSelector(".nw-page");
  return page;
}
const ready = page => page.waitForSelector(".nw-row.is-on");
const titles = page => page.$$eval(".nw-row-nm", els => els.map(e => e.textContent));
const cover = page => page.$eval(".nw-cover", e => [e.querySelector(".nw-title")?.textContent, e.querySelector(".nw-meta")?.textContent, [...e.querySelectorAll(".nw-kv b")].map(b => b.textContent)]);
const shows = (t, page, title) => t.until(async () => (await cover(page))[0] === title, "右边换成 " + title);
const pick = async (t, page, id, title) => { await page.click(`.nw-row[data-id="${id}"]`); await shows(t, page, title); await page.waitForTimeout(350); };
const calls = t => t.mock.state.news.calls;
// 仿真后端现在给的条目（改几条再用 news.items 摆回去）
const itemsOf = async t => { await t.startMock(); return (await (await fetch(t.url("/api/news"), { headers: { "X-Token": "mock" } })).json()).data.items; };
const dot = page => page.$eval(".dock-dot", e => !e.hidden);

// 菜单里每一项：名字、右边的字、灰没灰、为什么、还在不在核对。正在收起的那一份不算
const menu = page => page.$$eval(".k-menu:not(.is-leave) .k-menu-it", els => els.map(e => ({
  name: e.querySelector(".k-menu-lbl").textContent, right: e.querySelector(".k-menu-trail").textContent,
  off: e.getAttribute("aria-disabled") === "true", why: e.dataset.tip || "", busy: e.getAttribute("aria-busy") === "true",
})));
async function openMenu(t, page) {
  await page.click(".nw-main");
  await t.until(async () => { const m = await menu(page); return m.length > 0 && m.every(x => !x.busy); }, "菜单打开、核对完");
  return menu(page);
}

module.exports = {
  "资讯·版式照草图：版心 1080，左栏 352，封面 80、底下一条 52，行 60；页面不滚，滚的是列表和正文": async t => {
    const page = await openNews(t);
    await ready(page);
    const m = await page.evaluate(() => {
      const r = s => { const b = document.querySelector(s).getBoundingClientRect(); return [Math.round(b.width), Math.round(b.height)]; };
      const pg = document.querySelector("#pages > .pg");
      const hl = document.querySelector(".nw-rows > .k-slide-hl").getBoundingClientRect(), on = document.querySelector(".nw-row.is-on").getBoundingClientRect();
      const panel = document.querySelector(".nw-panel").getBoundingClientRect(), dock = document.querySelector("#dock").getBoundingClientRect();
      return { panelW: r(".nw-panel")[0], left: r(".nw-left")[0], cover: r(".nw-cover")[1], strip: r(".nw-strip")[1], row: r(".nw-row"), tile: r(".nw-row .mc-tile"), big: r(".nw-cover .mc-tile"),
        scrolls: pg.scrollHeight > pg.clientHeight + 1, hl: [hl.top - on.top, hl.height - on.height, hl.width - on.width].map(Math.round), gap: Math.round(dock.top - panel.bottom), on: document.querySelector('#dock [data-dock="news"]').classList.contains("on") };
    });
    t.eq(m, { panelW: 1080, left: 352, cover: 80, strip: 52, row: [336, 60], tile: [38, 38], big: [64, 64], scrolls: false, hl: [0, 0, 0], gap: 16, on: true }, "尺寸");
  },

  "资讯·分段和搜索：专题只在「全部」里，两种版本都有的两边都列；筛掉了选着的就看第一条；搜不到可以清除": async t => {
    const page = await openNews(t);
    await ready(page);
    const all = await titles(page);
    t.eq([all.length, all.slice(0, 3)], [19, ["Fabric 服务端优化组合", "Paper 服务器起步插件", "Lithium"]], "全部");
    const tab = async (v, want) => { await page.click(`.nw-left [data-value="${v}"]`); await t.until(async () => JSON.stringify(await titles(page)) === JSON.stringify(want), async () => v + " 列出：" + await titles(page)); };
    await tab("mod", ["Lithium", "FerriteCore", "Krypton", "Chunky", "spark", "LuckPerms", "ViaVersion", "Geyser", "SkinsRestorer"]);
    await shows(t, page, "Lithium");
    await tab("plugin", ["Chunky", "LuckPerms", "CoreProtect", "EssentialsX", "ViaVersion", "Geyser", "SkinsRestorer", "AuthMeReloaded", "Vault"]);
    await tab("guide", ["Paper 推荐的 JVM 启动参数", "Minecraft 使用准则", "服务器优化指南", "MineDeck 文档中心"]);
    await tab("all", all);

    await page.fill(".nw-left input", "常用指令");
    await t.until(async () => (await titles(page)).join() === "Paper 服务器起步插件,EssentialsX", "名称和说明里都搜");
    await page.fill(".nw-left input", "没有这种东西");
    await page.waitForSelector(".nw-none");
    t.eq(await page.textContent(".nw-none"), "没有符合条件的内容清除搜索", "搜不到");
    t.eq((await cover(page))[0], "Paper 服务器起步插件", "搜不到时右边留着原来的");
    await page.click(".nw-none button");
    await t.until(async () => (await titles(page)).length === 19, "清除以后回来");
    t.eq(await page.inputValue(".nw-left input"), "", "搜索框也清空");
  },

  "资讯·换一条：封面、正文、底下一条跟着换，选中框滑到那一行，键盘上下能选，连着点停在最后一次": async t => {
    const page = await openNews(t);
    await ready(page);
    await pick(t, page, "chunky", "Chunky");
    const [now, later, day] = await page.evaluate(async () => {
      const { updatedText } = await import("./js/pages/news/model.js");
      return [updatedText("2026-12-18", new Date(2026, 11, 23)), updatedText("2026-12-18", new Date(2027, 0, 5)), updatedText("2026-12-18")];
    });
    t.eq([now, later], ["12-18", "2026-12"], "今年的写月和日，更早的写年和月");
    t.eq(await cover(page), ["Chunky", "模组 / 插件 · Fabric · NeoForge · Forge · Paper 等", ["2154 万", day]], "封面");
    t.eq(await page.$eval(".nw-cover", e => e.dataset.kind), "modplugin", "封面颜色按类别");
    t.ok((await page.textContent(".nw-text")).includes("chunky center 0 0"), "正文");
    t.eq(await page.$$eval(".nw-strip a.k-btn-ico", els => els.map(a => [a.href, a.dataset.tip])), [
      ["https://modrinth.com/project/fALzjamp", "在 Modrinth 查看介绍"], ["https://github.com/pop4959/Chunky/wiki", "使用说明（英文）\ngithub.com"]], "外链");
    const at = () => page.evaluate(() => Math.round(document.querySelector(".nw-rows > .k-slide-hl").getBoundingClientRect().top - document.querySelector(".nw-row.is-on").getBoundingClientRect().top));
    await t.until(async () => (await at()) === 0, "选中框滑到位");

    await page.focus('.nw-row[data-id="chunky"]');
    await page.keyboard.press("ArrowDown");
    await shows(t, page, "spark");
    t.eq(await page.evaluate(() => document.activeElement.dataset.id), "spark", "焦点跟着走");
    await page.keyboard.press("End");
    await shows(t, page, "MineDeck 文档中心");
    t.eq([(await cover(page))[1], await page.textContent(".nw-site"), await page.textContent(".nw-main")], ["教程 · 中文", "minedeck.cn", "打开教程"], "教程写语言和域名，主键是打开教程");
    await t.until(() => page.$eval(".nw-row.is-on", e => { const r = e.getBoundingClientRect(), b = e.closest(".nw-scroll").getBoundingClientRect(); return r.bottom <= b.bottom + 1; }), "选中的滚到看得见的地方");
    await page.keyboard.press("Home");
    await shows(t, page, "Fabric 服务端优化组合");

    for (const id of ["lithium", "krypton", "spark", "lithium"]) await page.click(`.nw-row[data-id="${id}"]`);
    await page.waitForTimeout(600);
    t.eq([(await cover(page))[0], await page.$$eval(".nw-cover .nw-title", e => e.length), await page.$$eval(".nw-main", e => e.length)], ["Lithium", 1, 1], "连着点停在最后一次，只有一份");
  },

  "资讯·专题的成员点了看它自己；它不在现在的列表里时先回到「全部」": async t => {
    const page = await openNews(t);
    await ready(page);
    t.eq(await page.$$eval(".nw-mem-t", els => els.map(e => e.textContent)), ["Lithium", "FerriteCore", "Krypton", "Chunky", "spark"], "成员照写的先后");
    await page.fill(".nw-left input", "Fabric 服务端");
    await t.until(async () => (await titles(page)).length === 1, "只剩专题自己");
    await page.click('.nw-mem[data-id="krypton"]');
    await shows(t, page, "Krypton");
    await t.until(async () => (await titles(page)).length === 19, "列表回到全部");
    t.eq([await page.inputValue(".nw-left input"), await page.$eval(".nw-row.is-on", e => e.dataset.id)], ["", "krypton"], "搜索清空，选中的是它");
    await t.until(() => page.evaluate(() => document.activeElement.dataset.id === "krypton"), "焦点接到列表里的这一条");
    await pick(t, page, "topic-fabric", "Fabric 服务端优化组合");
    await page.focus('.nw-mem[data-id="spark"]');
    await page.keyboard.press("Enter");
    await shows(t, page, "spark");
    t.eq(await page.evaluate(() => document.activeElement.className), "nw-row is-on", "键盘进来的也接得住");
    await page.keyboard.press("ArrowUp");
    await shows(t, page, "Chunky");
  },

  "资讯·第一次取还没有缓存：先出骨架，取到换上内容；分段和搜索这时点不了": async t => {
    await t.state({ news: { cached: false, fetching: true }, holdReq: "GET /api/news" });
    const page = await openNews(t);
    await page.waitForSelector(".nw-row.k-skel");
    await page.waitForTimeout(200);
    t.eq(t.mock.state.heldReqs.length, 1, "胶囊和页面同时要，只发一个请求");
    await t.state({ holdReq: null });
    await t.until(() => calls(t).includes("list wait"), "后端正在取，接着等");
    t.eq([await page.textContent(".nw-when"), await page.$$eval(".nw-row.k-skel", e => e.length), await page.$eval(".nw-left input", e => e.disabled)], ["正在获取", 6, true], "骨架");
    t.eq(await dot(page), false, "没有内容就没有小点");
    await t.state({ news: { fetching: false } });
    await ready(page);
    t.eq([(await titles(page)).length, (await cover(page))[0], await page.$eval(".nw-left input", e => e.disabled)], [19, "Fabric 服务端优化组合", false], "换上内容");
    t.ok(/^更新于 \d\d-\d\d \d\d:\d\d$/.test(await page.textContent(".nw-when")), "更新时间：" + await page.textContent(".nw-when"));
    t.eq(calls(t).filter(x => x.startsWith("list")), ["list", "list wait"], "先问一次，正在取再等一次");
  },

  "资讯·这次没取到、有本机缓存：内容照常，栏底多一个警告点，悬停说原因；连上了但内容不能用的不说连不上": async t => {
    await t.state({ news: { fail: "offline" } });
    let page = await openNews(t);
    await ready(page);
    t.eq((await titles(page)).length, 19, "内容照常");
    const foot = () => page.$eval(".nw-foot", e => [e.classList.contains("is-stale"), getComputedStyle(e.querySelector(".nw-warn")).display, e.querySelector(".nw-upd").dataset.tip || ""]);
    t.eq(await foot(), [true, "block", "这次没有取到最新内容（连不上 minedeck.cn 和 GitHub），显示的是本机缓存"], "栏底");
    await t.state({ news: { fail: "bad" } });
    page = await openNews(t);
    await ready(page);
    t.eq((await foot())[2], "这次没有取到最新内容，显示的是本机缓存", "不是连不上的");
    await t.state({ news: { fail: "" } });
    await page.click('.nw-foot [aria-label="刷新"]');
    await t.until(async () => !(await foot())[0], "取到以后警告点收起");
  },

  "资讯·没取到又没有缓存：整块一个状态，重试取到以后换上内容": async t => {
    await t.state({ news: { cached: false, fail: "offline" } });
    const page = await openNews(t);
    await page.waitForSelector(".nw-panel.is-failed:not([hidden])");
    const see = () => page.$eval(".nw-panel.is-failed", e => [e.querySelector(".k-state-t1").textContent, e.querySelector(".k-state-t1").dataset.tip, e.querySelector("button").textContent]);
    t.eq(await see(), ["暂时无法获取资讯", "minedeck.cn 和 GitHub 都连不上，本机也还没有缓存", "重试"], "状态");
    t.eq(await page.$eval(".nw-panel:not(.is-failed)", e => e.hidden), true, "没有空着的列表");
    await t.state({ news: { fetching: true } });
    await page.click(".nw-panel.is-failed button");
    await page.waitForSelector(".nw-row.k-skel");
    await t.state({ news: { fetching: false } });
    await page.waitForSelector(".nw-panel.is-failed:not([hidden])");
    await t.state({ news: { fail: "" } });
    await page.click(".nw-panel.is-failed button");
    await ready(page);
    t.eq((await titles(page)).length, 19, "重试以后有内容");
  },

  "资讯·刷新：取的时候转圈、连点只发一次；有新内容就换上，看着的那一条不动，正文也不跳": async t => {
    const page = await openNews(t);
    await ready(page);
    await pick(t, page, "geyser", "Geyser");
    const items = await itemsOf(t);
    items.splice(2, 0, { ...items[2], id: "carpet", title: "Carpet", modrinth: "TQTTVgYE" });
    await t.state({ news: { fetching: true, next: items } });
    const btn = '.nw-foot [aria-label="刷新"]';
    await page.click(btn);
    await page.click(btn);
    t.eq(await page.$eval(btn, e => [e.classList.contains("is-busy"), e.getAttribute("aria-busy")]), [true, "true"], "转圈");
    await page.$eval(".nw-md", e => { e.dataset.same = "1"; });
    const top = await page.$eval(".nw-scroll", e => e.scrollTop);
    t.ok(top > 0, "选的那一条在下面，列表滚下去了");
    await t.state({ news: { fetching: false } });
    await t.until(async () => (await titles(page))[2] === "Carpet", "新内容插进列表");
    t.eq(calls(t).filter(x => x === "refresh").length, 1, "连点只发一次");
    t.eq([(await cover(page))[0], await page.$eval(".nw-md", e => e.dataset.same), await page.$eval(".nw-row.is-on", e => e.dataset.id)], ["Geyser", "1", "geyser"], "看着的那一条原样");
    t.eq(await page.$eval(".nw-scroll", e => e.scrollTop), top, "列表停在原来的地方");
    await t.until(() => page.$eval(btn, e => !e.classList.contains("is-busy") && !e.hasAttribute("aria-busy")), "转完停下");
  },

  "资讯·小点：这台设备第一次打开时都算看过；后来新增的名字前和胶囊上各一个，看过就收，重开也记得": async t => {
    const page = await t.open("#/");
    await page.waitForSelector("#pages > .pg");
    await t.until(() => calls(t).length === 1, "启动以后在首页也取一次");
    t.eq([await dot(page), await page.getAttribute('#dock [data-dock="news"]', "aria-label")], [false, "资讯"], "第一次都算看过");
    const items = await itemsOf(t);
    await t.state({ news: { items: [...items.slice(0, 2), { ...items[2], id: "carpet", title: "Carpet", modrinth: "TQTTVgYE" }, { ...items[2], id: "syncmatica", title: "Syncmatica", modrinth: "bfneejKo" }, ...items.slice(2)] } });
    await page.reload();
    await t.until(() => dot(page), "有新的，胶囊上出小点");
    t.eq(await page.getAttribute('#dock [data-dock="news"]', "aria-label"), "资讯，有新内容", "读屏也说得出来");
    const place = await page.evaluate(() => { const d = document.querySelector(".dock-dot").getBoundingClientRect(), b = document.querySelector('#dock [data-dock="news"]').getBoundingClientRect(); return [Math.round(d.width), Math.round(d.top - b.top), Math.round(b.right - d.right)]; });
    t.eq(place, [7, 7, 7], "小点在图标右上角（草图：7 见方，离上、离右各 7）");
    await page.click('#dock [data-dock="news"]');
    await ready(page);
    const marked = () => page.$$eval(".nw-row", els => els.filter(e => e.querySelector(".nw-dot")).map(e => e.dataset.id));
    t.eq(await marked(), ["carpet", "syncmatica"], "名字前的小点");
    await pick(t, page, "carpet", "Carpet");
    t.eq([await marked(), await dot(page)], [["syncmatica"], true], "看了一条，还剩一条");
    await pick(t, page, "syncmatica", "Syncmatica");
    t.eq([await marked(), await dot(page)], [[], false], "都看过，胶囊上的也收起");
    await page.reload();
    await ready(page);
    t.eq([await marked(), await dot(page)], [[], false], "重开还记得");
  },

  "资讯·图标和下载量晚到时只改那几处，正文不跳；取不到就用首字母、不显示两个数，也不报错": async t => {
    const long = (await itemsOf(t)).map(x => (x.id === "chunky" ? { ...x, body: Array(40).fill("一段话。").join("\n\n") } : x));
    await t.state({ news: { items: long }, holdReq: "GET /api/news/projects" });
    let page = await openNews(t);
    await ready(page);
    await pick(t, page, "chunky", "Chunky");
    t.eq(await cover(page), ["Chunky", "模组 / 插件", []], "还没到时");
    const room = await page.$eval(".nw-text", e => { e.scrollTop = 40; e.querySelector(".nw-md").dataset.same = "1"; return e.scrollTop; });
    t.ok(room > 0, "正文滚得动");
    await t.state({ holdReq: null });
    await t.until(async () => (await cover(page))[2].length === 2, "到了补上两个数");
    t.eq(await page.$eval(".nw-text", e => [e.scrollTop, e.querySelector(".nw-md").dataset.same]), [room, "1"], "正文没重画，也没跳回顶上");

    t.allowErrors = true;
    await t.state({ news: { factsFail: true } });
    page = await openNews(t);
    await ready(page);
    await t.until(() => calls(t).filter(x => x === "projects").length >= 2, "问过了");
    await page.waitForTimeout(150);
    t.eq([await page.$$eval("#toasts > *", e => e.length), await page.$$eval(".nw-row .mc-tile img", e => e.length), await page.textContent('.nw-row[data-id="lithium"] .mc-tile')], [0, 0, "L"], "不出声，首字母");
  },

  "资讯·加入待装清单：逐台核对，装不上的灰着说原因；选一台加进去，底下一条写结果，去那台的插件页": async t => {
    const page = await openNews(t);
    await ready(page);
    await pick(t, page, "luckperms", "LuckPerms");
    await t.state({ holdReq: "GET /api/news/fit" });
    await page.click(".nw-main");
    await page.waitForSelector(".k-menu");
    const wait = await menu(page);
    t.eq([wait.map(x => x.name), wait.every(x => x.busy && !x.off)], [[PAPER, FORGE, VANILLA, PROXY], true], "先列出服务器，都在核对");
    await page.click(".k-menu .k-menu-it");
    t.eq([await page.$$eval(".k-menu", e => e.length), t.mock.state.modcart.insts[PAPER]], [1, undefined], "核对完以前点了没反应");
    await t.state({ holdReq: null });
    await t.until(async () => (await menu(page)).every(x => !x.busy), "核对完");
    t.eq((await menu(page)).map(x => [x.right, x.off, x.why]), [
      ["Paper 1.21.4", false, ""], ["Forge 1.20.1", false, ""], ["原版 26.2", true, "原版服务器无法安装模组或插件"], ["Velocity 3.4.0", false, ""]], "结果");
    await page.click(`.k-menu-it:has-text("${VANILLA}")`, { force: true });
    t.eq(await page.$$eval(".k-menu:not(.is-leave)", e => e.length), 1, "灰着的点了菜单不收");

    await page.click(`.k-menu-it:has-text("${PAPER}")`);
    await page.waitForSelector(".nw-res");
    t.eq(await page.textContent(".nw-res"), `已加入「${PAPER}」的待装清单前往安装`, "写在底下一条");
    t.eq(t.mock.state.modcart.insts[PAPER].map(x => x.projectId), ["Vebnzrzj"], "加进去的是它的项目 ID");
    t.eq(await page.$$eval("#toasts > *", e => e.length), 0, "不弹提示");

    t.eq((await openMenu(t, page)).slice(0, 2).map(x => [x.off, x.why]), [[true, "已在这台服务器的待装清单中"], [false, ""]], "再打开时那台灰着");
    await page.keyboard.press("Escape");
    // 换一条再回来，结果还在；别的条没有
    await pick(t, page, "chunky", "Chunky");
    t.eq(await page.$$eval(".nw-res", e => e.length), 0, "别的条不写");
    await pick(t, page, "luckperms", "LuckPerms");
    await page.click(".nw-res a");
    await t.until(async () => decodeURIComponent(await page.evaluate(() => location.hash)) === `#/inst/${PAPER}/addons`, "去那台的插件页");
  },

  "资讯·几种装不上的说法：核心、加载器、版本、仅客户端、Modrinth 上没有": async t => {
    await t.state({ instances: [
      { name: "a", core: "fabric", mc: "1.21.1", kind: "game", status: "stopped" }, { name: "b", core: "neoforge", mc: "1.21.1", kind: "game", status: "stopped" },
      { name: "c", core: "paper", mc: "1.21.4", kind: "game", status: "stopped" }, { name: "d", core: "other", mc: "1.21.1", kind: "game", status: "stopped" }, { name: "e", core: "waterfall", mc: "1.21", kind: "proxy", status: "stopped" }] });
    const page = await openNews(t);
    await ready(page);
    const why = async (id, title) => { await pick(t, page, id, title); const m = await openMenu(t, page); await page.keyboard.press("Escape"); return m.map(x => x.why); };
    await t.state({ news: { facts: { fQEb0iXm: { noVersion: ["1.21.1"] } } } });
    t.eq(await why("krypton", "Krypton"), ["没有适用于 Fabric 1.21.1 的版本", "没有适用于 NeoForge 的版本", "这台使用 Paper 核心，只能安装插件", "核心为「其他」时不支持从 Modrinth 安装", "代理端只能安装代理端插件"], "模组");
    t.eq((await why("coreprotect", "CoreProtect")).slice(0, 3), ["这台使用 Fabric 核心，只能安装模组", "这台使用 NeoForge 核心，只能安装模组", ""], "插件");
    await t.state({ news: { facts: { gvQqBUqZ: { fit: "client" }, uXXizFIs: { fit: "type" }, l6YH9Als: { fit: "loader-version" }, fALzjamp: { fit: "missing" } } } });
    for (const [id, title, text] of [["lithium", "Lithium", "仅客户端，服务端无需安装"], ["ferrite-core", "FerriteCore", "不是模组或插件"],
      ["spark", "spark", "没有适用于 Fabric 1.21.1 的版本"], ["chunky", "Chunky", "Modrinth 上没有这个项目"]]) t.eq((await why(id, title))[0], text, title);
  },

  "资讯·专题全部加入：每台写几项可装，加进去的只有装得上的，没加的在悬停里说原因": async t => {
    const page = await openNews(t);
    await ready(page);
    t.eq(await page.textContent(".nw-main"), "全部加入待装清单…", "主键");
    const m = await openMenu(t, page);
    t.eq(m.map(x => [x.name, x.right, x.off]), [[PAPER, "1 项可装", false], [FORGE, "3 项可装", false], [VANILLA, "原版 26.2", true], [PROXY, "Velocity 3.4.0", true]], "菜单");
    t.eq([m[2].why, m[3].why], ["专题里的模组都装不上这台：原版服务器无法安装模组或插件", "专题里的模组都装不上这台：代理端只能安装代理端插件"], "都装不上的原因");
    await page.click(`.k-menu-it:has-text("${FORGE}")`);
    await page.waitForSelector(".nw-res");
    const why = "Lithium：没有适用于 Forge 的版本，未加入\nKrypton：没有适用于 Forge 的版本，未加入";
    t.eq(await page.$eval(".nw-res", e => [e.querySelector(".nw-res-t").textContent, e.dataset.tip, e.querySelector(".k-sr").textContent]), [`已将 3 项加入「${FORGE}」的待装清单`, why, why], "结果，没加的原因读屏也念得到");
    t.eq(t.mock.state.modcart.insts[FORGE].map(x => x.projectId), ["uXXizFIs", "fALzjamp", "l6YH9Als"], "加进去的");
    t.eq((await openMenu(t, page))[1].why, "能装的都已在这台的待装清单中", "再打开");
    await page.keyboard.press("Escape");

    // 核对时可以装、真加入时后端又查出不合适的：不算进项数，原因写在一起
    await t.state({ modCart: { reset: true, addSkip: { l6YH9Als: "Modrinth 上找不到这个项目" } } });
    await openMenu(t, page);
    await page.click(`.k-menu-it:has-text("${FORGE}")`);
    await t.until(async () => (await page.textContent(".nw-res-t")) === `已将 2 项加入「${FORGE}」的待装清单`, "只算加进去的");
    t.eq(await page.getAttribute(".nw-res", "data-tip"), why + "\nspark：Modrinth 上找不到这个项目", "原因写在后面");
    t.eq(t.mock.state.modcart.insts[FORGE].map(x => x.projectId), ["uXXizFIs", "fALzjamp"], "加进去的");
  },

  "资讯·核对失败、加入失败都弹提示，主键还能再点；核对时收起菜单的不再说": async t => {
    t.allowErrors = true;
    const page = await openNews(t);
    await ready(page);
    await pick(t, page, "chunky", "Chunky");
    await t.state({ news: { fitFail: true } });
    await page.click(".nw-main");
    await page.waitForSelector("#toasts > *");
    t.ok((await page.textContent("#toasts")).includes("无法核对能装到哪些服务器"), "核对失败：" + await page.textContent("#toasts"));
    t.eq([await page.$$eval(".k-menu:not(.is-leave)", e => e.length), await page.evaluate(() => document.activeElement.classList.contains("nw-main"))], [0, true], "菜单收起，焦点回到主键");
    await t.state({ news: { fitFail: false }, modCart: { loadFail: "locked" } });
    await page.click(".nw-main");
    await t.until(async () => (await page.textContent("#toasts")).includes("cart.json 读不出来，可能被别的程序占着"), "待装清单读不出来：说原因");
    t.eq(await page.$$eval(".k-menu:not(.is-leave)", e => e.length), 0, "菜单收起");
    await t.state({ modCart: { loadFail: "" } });

    await t.state({ news: { fitFail: false }, modCart: { addFail: "磁盘已满" } });
    await openMenu(t, page);
    await page.click(`.k-menu-it:has-text("${PAPER}")`);
    await t.until(async () => (await page.textContent("#toasts")).includes("加入待装清单失败"), "加入失败");
    t.eq([await page.$$eval(".nw-res", e => e.length), await page.getAttribute(".nw-main", "aria-busy")], [0, null], "不写已加入，主键放开");
    await t.state({ modCart: { addFail: "" } });
    await openMenu(t, page);
    await page.click(`.k-menu-it:has-text("${PAPER}")`);
    await page.waitForSelector(".nw-res");

    // 核对着就收起菜单：晚到的失败不再弹
    await pick(t, page, "geyser", "Geyser");
    await t.state({ news: { fitFail: true }, holdReq: "GET /api/news/fit" });
    const n = await page.$$eval("#toasts > *", e => e.length);
    await page.click(".nw-main");
    await page.waitForSelector(".k-menu:not(.is-leave)");
    await page.keyboard.press("Escape");
    await t.state({ holdReq: null });
    await page.waitForTimeout(200);
    t.ok(await page.$$eval("#toasts > *", e => e.length) <= n, "不多弹");
  },

  "资讯·正在加入时再点没有反应；换到别的条、离开这一页，结果都落在该在的地方": async t => {
    const page = await openNews(t);
    await ready(page);
    await pick(t, page, "chunky", "Chunky");
    await openMenu(t, page);
    await t.state({ holdReq: { method: "POST", path: "/api/modcart", once: false } });
    await page.click(`.k-menu-it:has-text("${PAPER}")`);
    await t.until(() => t.mock.state.heldReqs.length === 1, "请求发出去了");
    t.eq(await page.getAttribute(".nw-main", "aria-busy"), "true", "主键忙着");
    await page.click(".nw-main");
    await page.waitForTimeout(150);
    t.eq([await page.$$eval(".k-menu:not(.is-leave)", e => e.length), t.mock.state.heldReqs.length], [0, 1], "再点不开菜单，也不多发");
    await pick(t, page, "geyser", "Geyser");
    t.eq([await page.getAttribute(".nw-main", "aria-busy"), (await openMenu(t, page))[0].name], [null, PAPER], "别的条照常能加");
    await page.keyboard.press("Escape");
    await pick(t, page, "chunky", "Chunky");
    t.eq(await page.getAttribute(".nw-main", "aria-busy"), "true", "回到那一条，还在忙");
    await pick(t, page, "geyser", "Geyser");
    await t.state({ holdReq: null });
    await page.waitForTimeout(200);
    t.eq(await page.$$eval(".nw-res", e => e.length), 0, "结果不写到别的条上");
    await pick(t, page, "chunky", "Chunky");
    t.eq([await page.textContent(".nw-res-t"), await page.getAttribute(".nw-main", "aria-busy")], [`已加入「${PAPER}」的待装清单`, null], "回到那一条看得到，主键放开");

    // 离开这一页：菜单跟着收，没有报错
    await page.click(".nw-main");
    await page.waitForSelector(".k-menu:not(.is-leave)");
    await page.evaluate(() => { location.hash = "#/toolbox"; });
    await page.waitForSelector(".tb-cards");
    await t.until(() => page.$$eval(".k-menu", e => e.length === 0), "菜单不留在别的页上");

    // 正在加入时离开：照样加完，加进去了不出声；没加进去的在右上角报
    t.allowErrors = true;
    for (const [id, title, addFail] of [["geyser", "Geyser", ""], ["luckperms", "LuckPerms", "磁盘已满"]]) {
      await page.click('#dock [data-dock="news"]');
      await ready(page);
      await pick(t, page, id, title);
      await openMenu(t, page);
      await t.state({ holdReq: { method: "POST", path: "/api/modcart", once: false } });
      await page.click(`.k-menu-it:has-text("${PAPER}")`);
      await t.until(() => t.mock.state.heldReqs.length === 1, "请求发出去了");
      await page.evaluate(() => { location.hash = "#/toolbox"; });
      await page.waitForSelector(".tb-cards");
      await t.state({ modCart: { addFail } });
      await t.state({ holdReq: null });
      if (addFail) await t.until(async () => (await page.textContent("#toasts")).includes("操作失败"), "没加进去要报");
      else await t.until(() => t.mock.state.modcart.insts[PAPER].some(x => x.projectId === "wKkoqHrH"), "照样加进去");
      await page.waitForTimeout(150);
      t.eq(await page.$$eval("#toasts > *", e => e.length), addFail ? 1 : 0, title + "：提示的条数");
    }
  },

  "资讯·还在取服务器列表就换了一条：上一条的菜单不弹、失败也不报，新的这一条照常能开": async t => {
    t.allowErrors = true;
    const page = await openNews(t);
    await ready(page);
    const menus = () => page.$$eval(".k-menu:not(.is-leave)", e => e.length);
    const held = () => t.until(() => t.mock.state.heldReqs.length === 1, "正在取服务器列表");

    // 上一条的键还在淡出（停住动画），列表就回来了
    await pick(t, page, "chunky", "Chunky");
    await t.state({ holdReq: "GET /api/instances" });
    await page.click(".nw-main");
    await held();
    await page.evaluate(() => { document.querySelector('.nw-row[data-id="geyser"]').click(); for (const a of document.getAnimations()) a.pause(); });
    t.eq((await cover(page))[0], "Chunky", "旧的还在");
    await t.state({ holdReq: null });
    await page.waitForTimeout(250);
    t.eq([await menus(), calls(t).filter(x => x.startsWith("fit"))], [0, []], "不弹菜单，也不去核对");
    await page.evaluate(() => { for (const a of document.getAnimations()) a.play(); });
    await shows(t, page, "Geyser");
    await page.waitForTimeout(350);

    // 先换了条，再点到正在淡出的旧键：不算
    await page.evaluate(() => {
      document.querySelector('.nw-row[data-id="chunky"]').click();
      for (const a of document.getAnimations()) a.pause();
      document.querySelector(".nw-main").click();
    });
    await page.waitForTimeout(250);
    t.eq([(await cover(page))[0], await menus(), calls(t).filter(x => x.startsWith("fit"))], ["Geyser", 0, []], "旧键点了没反应");
    await page.evaluate(() => { for (const a of document.getAnimations()) a.play(); });
    await shows(t, page, "Chunky");
    await page.waitForTimeout(350);

    // 上一条的还没回来，这一条就点了：只开这一条的
    await t.state({ holdReq: "GET /api/instances" });
    await page.click(".nw-main");
    await held();
    await pick(t, page, "spark", "spark");
    await page.click(".nw-main");
    await t.state({ holdReq: null });
    await t.until(async () => { const m = await menu(page); return m.length > 0 && m.every(x => !x.busy); }, "这一条的菜单开了");
    t.eq([await menus(), calls(t).filter(x => x.startsWith("fit"))], [1, ["fit spark"]], "只有这一条的");
    await page.keyboard.press("Escape");

    // 上一条的失败了
    let fail;
    await page.route("**/api/instances", async r => { await new Promise(go => { fail = go; }); await r.fulfill({ status: 500, contentType: "application/json", body: '{"ok":false,"error":"读不出来"}' }); });
    await page.click(".nw-main");
    await t.until(() => !!fail, "正在取服务器列表");
    await pick(t, page, "chunky", "Chunky");
    fail();
    await page.waitForTimeout(250);
    t.eq([await page.$$eval("#toasts > *", e => e.length), await menus()], [0, 0], "不在这一条上报错");
    await page.unroute("**/api/instances");
    t.eq((await openMenu(t, page)).length, 4, "这一条照常能开");
  },

  "资讯·看着的时候内容更新了：选着的不合筛选了就看第一条，列表里的焦点接得住；专题里成员的说明跟着换，停在原来看到的地方": async t => {
    const edit = (list, changes) => list.map(x => (changes[x.id] ? { ...x, ...changes[x.id] } : x));
    const first = edit(await itemsOf(t), { "topic-paper-start": { body: Array(40).fill("一段话。").join("\n\n") } });
    const second = edit(first, { essentialsx: { summary: "传送与家园管理" } });
    await t.state({ news: { items: first, fetching: true, next: second } });
    const page = await openNews(t);
    await ready(page);
    await page.fill(".nw-left input", "常用指令");
    await t.until(async () => (await titles(page)).length === 2, "筛出两条");
    await pick(t, page, "essentialsx", "EssentialsX");
    await page.focus(".nw-row.is-on");
    await t.state({ news: { fetching: false } });
    await shows(t, page, "Paper 服务器起步插件");
    t.eq(await page.$$eval(".nw-row", els => els.map(e => [e.dataset.id, e.tabIndex, e === document.activeElement])), [["topic-paper-start", 0, true]], "剩下的那一条选中、能用键盘进来，焦点在它上面");

    // 只改了专题的一个成员
    const top = await page.$eval(".nw-text", e => { e.scrollTop = 60; return e.scrollTop; });
    t.ok(top > 0, "正文滚得动");
    const third = edit(second, { luckperms: { summary: "说明改过了" } });
    await t.state({ news: { next: third } });
    await page.click('.nw-foot [aria-label="刷新"]');
    await t.until(() => page.$eval('.nw-mem[data-id="luckperms"] .nw-row-s', e => e.textContent === "说明改过了"), "成员的说明换上");
    t.eq(await page.$eval(".nw-text", e => e.scrollTop), top, "停在原来的地方");

    // 一条都筛不出来了：右边不动，焦点落在「清除搜索」上
    await t.state({ news: { fetching: true, next: edit(third, { "topic-paper-start": { summary: "权限、破坏追查和地图预生成" } }) } });
    await page.waitForSelector('.nw-foot [aria-label="刷新"]:not([aria-busy])'); // 上一次的图标还在转时点了不算
    await page.evaluate(() => { document.querySelector('.nw-foot [aria-label="刷新"]').click(); document.querySelector(".nw-row.is-on").focus(); });
    await t.state({ news: { fetching: false } });
    await page.waitForSelector(".nw-none button");
    t.eq([(await cover(page))[0], await page.evaluate(() => document.activeElement.textContent)], ["Paper 服务器起步插件", "清除搜索"], "搜不到时");
  },

  "资讯·内容更新时项目信息会再问一次：先问的后回也不盖掉新的；没取到的点「刷新」再问": async t => {
    const next = (await itemsOf(t)).map(x => (x.id === "vault" ? { ...x, summary: "改过了" } : x));
    await t.state({ news: { fetching: true, next } });
    const asked = [];
    const setup = ctx => ctx.route("**/api/news/projects", r => { asked.push(r); });
    let page = await openNews(t, { setup });
    await ready(page);
    await pick(t, page, "lithium", "Lithium");
    await t.until(() => asked.length === 1, "打开时问一次");
    await t.state({ news: { fetching: false } });
    await t.until(() => asked.length === 2, "内容更新了再问一次");
    const reply = (r, downloads) => r.fulfill({ json: { ok: true, data: { projects: { gvQqBUqZ: { loaders: ["fabric"], downloads } } } } });
    await reply(asked[1], 5e8);
    await t.until(async () => (await cover(page))[2][0] === "5 亿", "后问的先回来");
    await reply(asked[0], 1e8);
    await page.waitForTimeout(200);
    t.eq((await cover(page))[2], ["5 亿"], "先问的不盖掉它");

    // 两次都没取到，先问的后回：照样记着没取到，点「刷新」再问
    t.allowErrors = true;
    asked.length = 0;
    await t.state({ news: { items: null, fetching: true, next } });
    page = await openNews(t, { setup });
    await ready(page);
    await pick(t, page, "lithium", "Lithium");
    await t.until(() => asked.length === 1, "打开时问一次");
    await t.state({ news: { fetching: false } });
    await t.until(() => asked.length === 2, "再问一次");
    for (const r of [asked[1], asked[0]]) {
      await r.fulfill({ status: 502, json: { ok: false, error: "连不上 Modrinth" } });
      await page.waitForTimeout(100);
    }
    await page.click('.nw-foot [aria-label="刷新"]');
    await t.until(() => asked.length === 3, "点「刷新」又问");
    await reply(asked[2], 5e8);
    await t.until(async () => (await cover(page))[2][0] === "5 亿", "补上");

    await t.state({ news: { factsFail: true } });
    page = await openNews(t);
    await ready(page);
    await pick(t, page, "lithium", "Lithium");
    const n = calls(t).filter(x => x === "projects").length;
    await t.state({ news: { factsFail: false } });
    await page.click('.nw-foot [aria-label="刷新"]');
    await t.until(async () => (await cover(page))[2].length === 2, "内容没变也再问，补上两个数");
    await page.click('.nw-foot [aria-label="刷新"]');
    await t.until(() => page.$eval('.nw-foot [aria-label="刷新"]', e => !e.hasAttribute("aria-busy")), "又刷新一次");
    await page.waitForTimeout(150);
    t.eq(calls(t).filter(x => x === "projects").length, n + 1, "已经有了就不再问");
  },

  "资讯·局域网里没登录就打开：只弹登录框，不另报取不到；登录以后换上内容": async t => {
    t.allowErrors = true;
    await t.state({ requireLogin: true, local: false, listenMode: "lan", listenLan: true, lanActive: true, lanSet: true, lanPassword: "remote-pass-123" });
    const page = await openNews(t, { token: null });
    await page.waitForSelector('.k-dlg input[type="password"]');
    await page.waitForTimeout(400);
    t.eq(await page.$$eval("#toasts > *", e => e.length), 0, "没有别的提示");
    await page.fill('.k-dlg input[type="password"]', "remote-pass-123");
    await page.click('.k-dlg [data-key="ok"]');
    await ready(page);
    t.eq([(await titles(page)).length, await page.$$eval("#toasts > *", e => e.length)], [19, 0], "换上内容");
  },

  "资讯·一台服务器都没有时说一声；再点亮着的「资讯」回到起点": async t => {
    await t.state({ empty: true });
    const page = await openNews(t);
    await ready(page);
    await pick(t, page, "chunky", "Chunky");
    await page.click(".nw-main");
    await t.until(async () => (await page.textContent("#toasts")).includes("还没有服务器"), "提示");
    t.eq(await page.$$eval(".k-menu", e => e.length), 0, "不开空菜单");
    await page.click('.nw-left [data-value="plugin"]');
    await page.fill(".nw-left input", "皮肤");
    await t.until(async () => (await titles(page)).length === 1, "筛着");
    await page.click('#dock [data-dock="news"]');
    await t.until(async () => (await titles(page)).length === 19 && (await cover(page))[0] === "Fabric 服务端优化组合", "回到全部、第一条");
    t.eq([await page.inputValue(".nw-left input"), await page.$eval(".nw-left .k-seg-opt.is-on", e => e.textContent)], ["", "全部"], "分段和搜索复原");
  },

  "资讯·主链接不在名单里的：主键也先弹确认框；推荐收录是普通外链": async t => {
    const items = await itemsOf(t);
    await t.state({ news: { items: [{ ...items.find(x => x.id === "guide-opt"), url: "https://blog.example.com/tune" }] } });
    const page = await openNews(t, { host: true });
    await ready(page);
    t.eq(await page.textContent(".nw-site"), "blog.example.com", "底下写出域名");
    await page.click(".nw-main");
    await page.waitForSelector("#dialogs .k-dlg");
    const opened = () => page.evaluate(() => window.__host.filter(x => x.startsWith("hostOpenURL")));
    t.eq(await opened(), [], "确认以前不开");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await opened()).length === 1, "确认以后打开");
    await page.click(".nw-foot a");
    await t.until(async () => (await opened()).length === 2, "推荐收录直接开");
    t.eq(await opened(), ["hostOpenURL https://blog.example.com/tune", "hostOpenURL https://minedeck.cn/feedback/?kind=suggestion"], "各开各的");
  },
};
