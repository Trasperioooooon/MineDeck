// 服务器详情页 →「文件」（2026-12-16）。仿真后端的文件树和规矩见 server.js 末尾「文件管理」那一段。
"use strict";
const { trackResize, observed } = require("./observe-resize");
const { waitForMotion } = require("./motion");

const instUrl = (name, tail = "") => `#/inst/${encodeURIComponent(name)}${tail ? "/" + tail : ""}`;
const PAPER = "生存服 · 朋友"; // 运行中
const FORGE = "机械动力整合包"; // 已停止
const PROXY = "群组代理"; // Velocity，已停止

const row = name => `.fm-row[data-n="${name}"]`;
const names = page => page.evaluate(() => [...document.querySelectorAll(".fm-list .fm-row[data-n]:not(.is-gone)")].map(r => r.dataset.n));
const tipOf = (page, sel) => page.getAttribute(sel, "data-tip");
const tipShown = page => page.evaluate(() => { const t = document.querySelector(".k-tip.is-on"); return t ? t.textContent : ""; });
const foot = page => page.evaluate(() => (document.querySelector(".fm-foot") || {}).textContent || "");
const node = (state, inst, rel) => {
  let list = state.files.trees[inst];
  let n = null;
  for (const s of rel.split("/")) { n = (list || []).find(x => x.n === s); if (!n) return null; list = n.c; }
  return n;
};
// 扣住已经从后端取到的快照。等后发请求改完界面，再交回这份旧答复并等页面处理。
async function holdResponse(page, route) {
  const response = await route.fetch();
  return async () => {
    const [received] = await Promise.all([
      page.waitForResponse(r => r.request() === route.request()),
      route.fulfill({ response }),
    ]);
    await received.finished();
    await page.evaluate(() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))));
  };
}
async function openFiles(t, name, o) {
  const page = await t.open(instUrl(name, "files"), o);
  await page.waitForSelector(".fm-list .fm-row[data-n]");
  await settle(page);
  return page;
}
const settle = page => waitForMotion(page, ".fm-col, .fm-acts, .fm-crumb");
// 打开一行的「···」菜单：先把那一行滚进来（Playwright 自己滚列表时发的 scroll 会把刚打开的菜单收掉）。
// 在页面里一次滚好：scrollIntoViewIfNeeded 要等元素静止，机器忙时列表正好重画，等的那一行已经不在页面上
async function menuOf(page, name) {
  await page.locator(row(name)).evaluate(el => el.scrollIntoView({ block: "nearest" }));
  await page.evaluate(() => new Promise(requestAnimationFrame));
  await page.hover(row(name));
  await page.click(`${row(name)} .fm-more`);
  await page.waitForSelector(".k-menu");
  await waitForMotion(page, ".k-menu");
}
const menuItem = (page, label) => page.locator(`.k-menu .k-menu-it:has(.k-menu-lbl:text-is("${label}"))`);
async function waitDlg(page, text) {
  await page.waitForSelector("#dialogs .k-dlg");
  if (text) await page.waitForFunction(s => document.querySelector("#dialogs .k-dlg").textContent.includes(s), text);
}
// 传几个文本文件，停在前 hold 个已经放好的样子（仿真后端的 uploadHold，写 0 放行）
async function startUpload(t, page, files, hold = 1) {
  await t.state({ files: { uploadHold: hold } });
  await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", files.map(n => ({ name: n, mimeType: "text/plain", buffer: Buffer.from(n) })));
  await waitDlg(page, "上传文件");
  await page.click('#dialogs [data-key="ok"]');
  await t.until(() => !!t.mock.state.files.uploadGo, "上传停在半路");
  await noDlg(page);
  await t.until(async () => (await foot(page)).includes("正在上传"), "栏底下写着正在上传");
}
const uploading = t => !!t.mock.state.files.uploadGo; // 请求还没断、也还没传完
const lastUpload = t => t.mock.state.files.uploads[t.mock.state.files.uploads.length - 1];
const goTabBtn = (page, tab) => page.click(`.in-snav .in-tab[data-tab="${tab}"]`);
const onTab = (page, tab) => page.waitForSelector(`.in-snav .in-tab.is-on[data-tab="${tab}"]`);
const noDlg = page => page.waitForFunction(() => !document.querySelector("#dialogs .k-dlg"));
const dlgTitle = page => page.evaluate(() => (document.querySelector("#dialogs .k-mask:not(.is-leave) .k-dlg-title") || {}).textContent || "");

module.exports = {
  "文件页收尾：上传确认单的同名、拒绝列表和分段关闭时释放": async t => {
    const page = await openFiles(t, FORGE, { setup: trackResize });
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])",
      ["eula.txt", "instance.json"].map(name => ({ name, mimeType: "text/plain", buffer: Buffer.from("abc") })));
    await waitDlg(page, "上传文件");
    const lists = ".fm-ul, .fm-sh .k-seg";
    t.eq(await observed(page, ".fm-ul"), 2, "两个列表各有一个滚动控制器");
    t.eq(await observed(page, ".fm-sh .k-seg"), 2, "分段选中框和横纵排切换分别观察尺寸");
    await page.click('#dialogs [data-key="cancel"]');
    await noDlg(page);
    t.eq(await observed(page, lists), 0, "取消上传后释放全部控制器");
  },

  "文件页收尾：最近删除有记录时切走也释放滚动控制器": async t => {
    const page = await openFiles(t, FORGE, { setup: trackResize });
    await menuOf(page, "ops.json");
    await menuItem(page, "删除").click();
    await waitDlg(page, "删除「ops.json」");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("删除")');
    await t.until(async () => !(await names(page)).includes("ops.json"), "仿真文件移到最近删除");
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    t.eq(await observed(page, ".fm-list:has(.fm-tr)"), 1, "最近删除列表已挂上");
    await goTabBtn(page, "console");
    await page.waitForSelector(".in-out");
    t.eq(await observed(page, ".fm-list:has(.fm-tr)"), 0, "换标签后释放最近删除列表");
  },

  "列出一层，点文件夹进去，路径点哪一段回到哪一层": async t => {
    const page = await openFiles(t, PAPER);
    const top = await names(page);
    t.ok(top.indexOf("plugins") >= 0 && top.indexOf("bukkit.yml") > top.indexOf("world_the_end"), `文件夹排在文件前面：${top.join(",")}`);
    await t.until(async () => (await foot(page)).includes("26 项"), "最底下一行说这一层有几项");
    await page.click(`${row("plugins")} .fm-nm`);
    await t.until(async () => (await names(page)).includes("voicechat-bukkit-2.6.25.jar"), "进到 plugins");
    await page.click(`${row("voicechat")} .fm-nm`);
    await t.until(async () => (await names(page)).includes("voicechat-server.properties"), "再进一层");
    const crumbs = await page.evaluate(() => [...document.querySelectorAll(".fm-crumb .fm-cg:not(.is-gone)")].map(g => g.textContent.trim()));
    t.eq(crumbs, ["服务器文件夹", "plugins", "voicechat"], "路径三段");
    await page.click('.fm-crumb .fm-cs[data-i="1"]');
    await t.until(async () => (await names(page)).includes("bStats"), "点 plugins 回到那一层");
    await page.click(".fm-crumb .fm-cs.is-root");
    await t.until(async () => (await names(page)).includes("world"), "点服务器文件夹回到最上面");
    // jar、存档这类不是文本：名字不是链接，悬停说只能下载
    await page.click(`${row("plugins")} .fm-nm`);
    await page.waitForSelector(row("voicechat-bukkit-2.6.25.jar"));
    t.eq(await tipOf(page, `${row("voicechat-bukkit-2.6.25.jar")} .fm-nm`), "无法在此查看，可下载", "jar 不能在这里打开");
    t.eq(await page.locator(`${row("voicechat-bukkit-2.6.25.jar")} .fm-nm.is-go`).count(), 0, "jar 的名字不是链接");
  },

  "服务器开着时存档和插件 jar 上锁，MineDeck 自己的文件也上锁，悬停说原因": async t => {
    const page = await openFiles(t, PAPER);
    t.eq(await tipOf(page, `${row("world")} .fm-lk`), "服务器运行中，存档仅可查看和下载", "存档上锁");
    t.eq(await tipOf(page, `${row("server.jar")} .fm-lk`), "服务器运行中，核心文件被占用，停止后方可修改", "核心 jar 上锁");
    t.ok((await tipOf(page, `${row("instance.json")} .fm-lk`)).includes("仅可查看和下载"), "instance.json 只读");
    t.ok((await tipOf(page, `${row(".minedeck")} .fm-lk`)).includes("最近删除"), ".minedeck 只读，已删除的去「最近删除」");
    t.eq(await page.locator(`${row("bukkit.yml")} .fm-lk`).count(), 0, "配置照常能改");
    // 菜单里改名、移动、删除灰着，点了弹原因
    await menuOf(page, "world");
    const del = menuItem(page, "删除");
    t.eq(await del.getAttribute("aria-disabled"), "true", "删除灰着");
    await del.click({ force: true });
    await t.until(async () => (await tipShown(page)).includes("存档仅可查看和下载"), "点了弹原因");
    t.eq(await menuItem(page, "下载（打包为 zip）").getAttribute("aria-disabled"), null, "存档照样能下载");
    // 停了服就不锁了
    await page.keyboard.press("Escape");
    await t.state({ status: { [PAPER]: "stopped" } });
    await t.until(async () => (await page.locator(`${row("world")} .fm-lk`).count()) === 0, "停服以后存档不再上锁", 6000);
    t.eq(await page.locator(`${row("instance.json")} .fm-lk`).count(), 1, "MineDeck 自己的文件照旧只读");
  },

  "点行是选中，选了以后右边换成批量的几样，全选和取消选择": async t => {
    const page = await openFiles(t, FORGE);
    await page.click(`${row("ops.json")} .fm-sz`);
    await page.waitForSelector(".fm-seln");
    t.eq(await page.textContent(".fm-seln"), "已选 1 项", "已选 1 项");
    t.eq(await page.locator(".fm-q").count(), 0, "筛选框让给批量的按钮");
    await page.click(`${row("whitelist.json")} .fm-cb`);
    await t.until(async () => (await page.textContent(".fm-seln")) === "已选 2 项", "勾选框也能选");
    t.eq(await page.getAttribute(row("whitelist.json"), "aria-selected"), "true", "行标成选中");
    // 选了 instance.json（MineDeck 自己的）：删除、移动灰着
    await page.click(`${row("instance.json")} .fm-sz`);
    t.ok((await page.getAttribute('.fm-acts [aria-label="删除"]', "data-hold")).includes("仅可查看和下载"), "选了只读的，删除灰着说原因");
    await page.click(".fm-hd .fm-cb");
    await t.until(async () => /已选 \d+ 项/.test(await page.textContent(".fm-seln")) && (await page.textContent(".fm-seln")) !== "已选 3 项", "表头的勾选框全选");
    await page.click('.fm-acts [aria-label="取消选择"]');
    await page.waitForSelector(".fm-q");
    t.eq(await page.locator(".fm-row.is-on").count(), 0, "取消选择以后一行都不选");
  },

  "新建文件夹：名字不能用就描红、后面一句原因；能用就加进列表": async t => {
    const page = await openFiles(t, FORGE);
    await page.click('.fm-acts [aria-label="新建文件夹"]');
    await page.waitForSelector(".fm-row.is-edit .fm-in");
    await page.fill(".fm-in", "CON");
    await page.press(".fm-in", "Enter");
    await t.until(async () => (await page.textContent(".fm-row.is-edit .fm-err")) === "不能使用 Windows 设备名", "设备名不能用");
    t.ok((await tipOf(page, ".fm-row.is-edit .fm-err")).includes("LPT1"), "悬停看全");
    t.ok(await page.evaluate(() => document.querySelector(".fm-row.is-edit").classList.contains("is-bad")), "描红");
    await page.fill(".fm-in", "Config");
    await page.press(".fm-in", "Enter");
    await t.until(async () => (await page.textContent(".fm-row.is-edit .fm-err")) === "已存在仅大小写不同的同名项", "只差大小写算重名");
    await page.fill(".fm-in", "worlds.");
    await page.press(".fm-in", "Enter");
    await t.until(async () => (await page.textContent(".fm-row.is-edit .fm-err")) === "不能以点或空格结尾", "结尾是点");
    t.eq(t.mock.state.files.last, null, "前面几次都没发请求");
    await page.fill(".fm-in", "backups");
    await page.press(".fm-in", "Enter");
    await t.until(async () => (await names(page)).includes("backups"), "新的文件夹加进列表");
    t.ok(node(t.mock.state, FORGE, "backups") && node(t.mock.state, FORGE, "backups").d, "后端建了文件夹");
    t.eq(await page.locator(".fm-row.is-edit").count(), 0, "行里的框收掉");
    await t.until(async () => (await foot(page)).includes("已新建文件夹 backups"), "底下一行说一句");
    // 新建文件，Esc 放弃
    await page.click('.fm-acts [aria-label="新建文件"]');
    await page.waitForSelector(".fm-row.is-edit .fm-in");
    await page.fill(".fm-in", "notes.txt");
    await page.press(".fm-in", "Escape");
    await t.until(async () => (await page.locator(".fm-row.is-edit").count()) === 0, "Esc 放弃");
    t.eq(node(t.mock.state, FORGE, "notes.txt"), null, "放弃了不建");
  },

  "改名在行里改，回车确定；服务器说不能用时原话放进同一格": async t => {
    const page = await openFiles(t, FORGE);
    await menuOf(page, "run.sh");
    await menuItem(page, "重命名").click();
    await page.waitForSelector(".fm-row.is-edit .fm-in");
    t.eq(await page.evaluate(() => { const i = document.querySelector(".fm-in"); return [i.value, i.selectionStart, i.selectionEnd]; }), ["run.sh", 0, 3], "选中扩展名前面那段");
    await page.fill(".fm-in", "start.sh");
    await page.press(".fm-in", "Enter");
    await t.until(async () => (await names(page)).includes("start.sh") && !(await names(page)).includes("run.sh"), "改好了");
    t.ok(node(t.mock.state, FORGE, "start.sh"), "后端改了名");
    // 服务器那边拒了（这里摆成任务占着）：原话放进那一格
    await menuOf(page, "start.sh");
    await menuItem(page, "重命名").click();
    await page.waitForSelector(".fm-row.is-edit .fm-in");
    t.allowErrors = true; // 400 在控制台记一条
    await t.state({ files: { busy: { [FORGE]: "还原备份" } } });
    await page.fill(".fm-in", "start2.sh");
    await page.press(".fm-in", "Enter");
    await t.until(async () => (await page.textContent(".fm-row.is-edit .fm-err")) === "正在还原备份，完成后方可修改文件", "服务器的原话");
    const other = t.errors.filter(e => !String(e).includes("400"));
    t.eq(other, [], "除了 400 没有别的报错");
  },

  "删除先问一句，移进「最近删除」；最近删除里能恢复、彻底删除": async t => {
    const page = await openFiles(t, FORGE);
    await page.click(`${row("ops.json")} .fm-sz`);
    await page.click(`${row("usercache.json")} .fm-sz`);
    await page.click('.fm-acts [aria-label="删除"]');
    await waitDlg(page, "删除 2 项？");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("将移入「最近删除」"), "说移进最近删除");
    t.eq(await page.evaluate(() => document.activeElement && document.activeElement.textContent), "取消", "默认聚焦取消");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("删除")');
    await t.until(async () => !(await names(page)).includes("ops.json") && !(await names(page)).includes("usercache.json"), "两行划掉");
    t.eq(node(t.mock.state, FORGE, "ops.json"), null, "后端删了");
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    t.ok((await page.textContent(".fm-thd")).includes("保留最近 10 次删除"), "说留几次");
    t.ok((await page.textContent(".fm-tr")).includes("ops.json"), "这一次删了什么");
    t.ok((await page.textContent(".fm-crumb")).includes("最近删除"), "路径上写最近删除");
    await page.click('.fm-tr .fm-rst');
    await t.until(async () => (await page.locator(".fm-tr").count()) === 0, "恢复以后这一次划掉");
    t.ok(node(t.mock.state, FORGE, "ops.json"), "放回原来的位置");
    await page.click('.fm-acts [aria-label="关闭最近删除"]');
    await t.until(async () => (await names(page)).includes("ops.json"), "回到列表，恢复的那一项在");
    await settle(page);
    // 再删一个，彻底删除
    await menuOf(page, "run.sh");
    await menuItem(page, "删除").click();
    await waitDlg(page, "删除「run.sh」？");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("删除")');
    await t.until(async () => !(await names(page)).includes("run.sh"), "删掉了");
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    await page.click('.fm-tr [aria-label="彻底删除"]');
    await waitDlg(page, "彻底删除此次删除的 1 项？");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("删除后无法找回"), "说找不回来");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("彻底删除")');
    await t.until(async () => (await page.locator(".fm-tr").count()) === 0, "彻底删除以后这一次划掉");
    await page.waitForSelector('.fm-col .k-state-t1:has-text("暂无已删除的文件")');
    t.eq((t.mock.state.files.trash[FORGE] || []).length, 0, "后端那一次也没了");
  },
  "最近删除里点了恢复、彻底删除马上关掉：不报错，回到列表": async t => {
    const page = await openFiles(t, FORGE);
    for (const n of ["ops.json", "run.sh"]) {
      await menuOf(page, n);
      await menuItem(page, "删除").click();
      await waitDlg(page, `删除「${n}」？`);
      await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("删除")');
      await t.until(async () => !(await names(page)).includes(n), `删掉 ${n}`);
      await settle(page);
    }
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    // 恢复的请求、划掉那一行的动画都还没完就关掉
    await page.click(".fm-tr .fm-rst");
    await page.click('.fm-acts [aria-label="关闭最近删除"]');
    await t.until(async () => (await names(page)).includes("run.sh"), "回到列表，恢复的那一项在");
    await settle(page);
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    await page.click('.fm-tr [aria-label="彻底删除"]');
    await waitDlg(page, "彻底删除此次删除的 1 项？");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("彻底删除")');
    await page.click('.fm-acts [aria-label="关闭最近删除"]');
    await t.until(async () => (t.mock.state.files.trash[FORGE] || []).length === 0, "后端那一批删了");
    await page.waitForSelector(row("run.sh"));
    await settle(page);
    t.eq(await page.locator(".fm-tr").count(), 0, "彻底删除后关闭最近删除，回到文件列表");
  },
  "代理端：转发密钥删掉、原处又有了一份时，恢复回 409、不加编号，这一批留着、列表重取": async t => {
    t.allowErrors = true; // 恢复回 409，控制台记一条
    const page = await openFiles(t, PROXY);
    await page.click(`${row("forwarding.secret")} .fm-sz`);
    await page.click('.fm-acts [aria-label="删除"]');
    await waitDlg(page, "删除「forwarding.secret」？");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("删除")');
    await t.until(async () => !(await names(page)).includes("forwarding.secret"), "删掉了");
    await settle(page);
    await page.click('.fm-acts [aria-label="新建文件"]');
    await page.waitForSelector(".fm-row.is-edit .fm-in");
    await page.fill(".fm-in", "forwarding.secret");
    await page.press(".fm-in", "Enter");
    await t.until(async () => !!node(t.mock.state, PROXY, "forwarding.secret"), "原处新建了一份");
    await settle(page);
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    t.ok(((await tipOf(page, ".fm-tr .fm-rst")) || "").includes("转发密钥与主配置除外"), "恢复键的提示说了例外");
    await page.click(".fm-tr .fm-rst");
    await t.until(async () => (await page.evaluate(() => document.body.innerText)).includes("原位置已有 forwarding.secret"), "报原位置已有");
    await t.until(async () => (await page.locator(".fm-tr").count()) === 1, "这一批还在列表里");
    t.eq((t.mock.state.files.trash[PROXY] || []).length, 1, "后端这一批没动");
    const top = (t.mock.state.files.trees[PROXY] || []).map(x => x.n);
    t.ok(!top.some(n => /^forwarding \(\d+\)\.secret$/.test(n)), "没放出加编号的转发密钥");
    const errs = t.errors.filter(e => !e.includes("409"));
    t.eq(errs.length, 0, "除了那一条 409 没有别的报错：" + errs.join(" | "));
  },
  "上传时没列出同名的：按保留两份提交，核对以后才冒出来的同名项不会被不声不响地覆盖": async t => {
    const page = await openFiles(t, FORGE);
    const modes = [];
    page.on("request", r => { const u = r.url(); if (/\/files\/upload\?/.test(u)) modes.push(new URL(u).searchParams.get("mode")); });
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", [{ name: "fresh.txt", mimeType: "text/plain", buffer: Buffer.from("new\n") }]);
    await waitDlg(page, "上传文件");
    t.ok(!(await page.textContent("#dialogs .k-dlg")).includes("同名"), "单子上没有同名的");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await names(page)).includes("fresh.txt"), "传上去了");
    t.eq(modes, ["rename"], "没列出同名的时按保留两份提交");
  },
  "编辑区重问能不能写：先发的晚回来不能把后发的盖回去": async t => {
    const page = await openFiles(t, FORGE);
    let n = -1, late; // 打开以后才开始数
    await page.route("**/files/text?*", async route => {
      if (n < 0) { await route.continue(); return; }
      n++;
      if (n === 1) { // 先取到能写的答复，等第二次重问的只读状态生效后再交给页面
        late = await holdResponse(page, route);
      } else if (n === 2) { // 第二次重问：马上回来，说只读
        const resp = await route.fetch();
        const body = await resp.json();
        await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ ...body, data: { ...body.data, lock: "服务器运行中，仅可查看和下载" } }) });
      } else {
        await route.continue();
      }
    });
    await page.click(`${row("ops.json")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await settle(page);
    await page.waitForSelector(".fm-ed .px-ed:not([readonly])");
    n = 0;
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await t.until(() => late, "第一次取到了可写的答复");
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await t.until(async () => n >= 2, "重问了两次");
    await page.waitForSelector(".fm-ed .px-ed[readonly]");
    await late();
    t.eq(await page.getAttribute(".px-ed", "readonly"), "", "照后发的那一次只读");
  },
  "最近删除重取的时候又彻底删除了一批：晚回来的旧清单不再把那一批列回来": async t => {
    t.allowErrors = true; // 恢复回 409，控制台记一条
    const page = await openFiles(t, PROXY);
    for (const n of ["forwarding.secret", "lang"]) {
      await page.click(`${row(n)} .fm-tm`);
      await page.click('.fm-acts [aria-label="删除"]');
      await page.waitForSelector("#dialogs .k-dlg");
      await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("删除")');
      await t.until(async () => !(await names(page)).includes(n), `删掉 ${n}`);
      await settle(page);
    }
    await page.click('.fm-acts [aria-label="新建文件"]');
    await page.waitForSelector(".fm-row.is-edit .fm-in");
    await page.fill(".fm-in", "forwarding.secret");
    await page.press(".fm-in", "Enter");
    await t.until(async () => !!node(t.mock.state, PROXY, "forwarding.secret"), "原处新建了一份");
    await settle(page);
    let n = 0, late;
    await page.route("**/files/trash", async route => {
      n++;
      if (n === 2) { // 恢复回 409 以后的那次重取：拿的是彻底删除之前的清单，晚回来
        late = await holdResponse(page, route);
      } else {
        await route.continue();
      }
    });
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    const [secretBatch, langBatch] = (t.mock.state.files.trash[PROXY] || []).slice().sort((a, b) => (a.items[0] === "forwarding.secret" ? -1 : 1));
    await page.click(`.fm-tr[data-id="${secretBatch.id}"] .fm-rst`);
    await t.until(() => late, "回 409 以后取到了删除之前的清单");
    await page.click(`.fm-tr[data-id="${langBatch.id}"] [aria-label="彻底删除"]`);
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("彻底删除")');
    await t.until(async () => !(t.mock.state.files.trash[PROXY] || []).some(b => b.id === langBatch.id), "后端那一批删了");
    await page.locator(`.fm-tr[data-id="${langBatch.id}"]`).waitFor({ state: "detached" });
    await late();
    await settle(page);
    t.eq(await page.locator(`.fm-tr[data-id="${langBatch.id}"]`).count(), 0, "旧清单晚回来也不再列出彻底删除的那一批");
    t.eq(await page.locator(`.fm-tr[data-id="${secretBatch.id}"]`).count(), 1, "恢复不了的那一批还在");
  },
  "复制到：选文件夹的框，后台复制完新的一行淡进来；同一层同名的加编号": async t => {
    const page = await openFiles(t, FORGE);
    await page.click(`${row("ops.json")} .fm-sz`);
    await page.click('.fm-acts [aria-label="复制到…"]');
    await waitDlg(page, "复制「ops.json」到…");
    t.ok((await page.textContent("#dialogs .fm-to")).includes("服务器文件夹"), "先落在现在这一层");
    await page.click('#dialogs .fm-nd[data-p="config"]');
    await t.until(async () => (await page.textContent("#dialogs .fm-to")).includes("config/"), "点哪个文件夹复制到哪");
    t.ok(await page.locator('#dialogs .fm-nd[data-p="config/minedeck"]').count() === 1, "选中以后展开下一层");
    await page.click('#dialogs .fm-nd[data-p="config/minedeck"]');
    // 键上的说明要等后台核对回来才写上：等它出现，不在点完的同一刻读（12-20 起本机上常读到空）
    await t.until(async () => ((await page.getAttribute('#dialogs [data-key="ok"]', "data-hold")) || "").includes("不能放入文件"), "MineDeck 的内部文件夹放不进去");
    await page.click('#dialogs .fm-nd[data-p="config"]');
    await t.until(async () => !(await page.getAttribute('#dialogs [data-key="ok"]', "aria-disabled")), "换回能放的");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await foot(page)).includes("已复制 1 项到 config"), "做完底下说一句", 5000);
    t.ok(node(t.mock.state, FORGE, "config/ops.json"), "后端复制了");
    // 复制到现在这一层：加编号，新的一行淡进来
    await menuOf(page, "eula.txt");
    await menuItem(page, "复制到…").click();
    await waitDlg(page, "复制「eula.txt」到…");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await names(page)).includes("eula (2).txt"), "同名的加编号", 5000);
  },

  "移动到：已在此文件夹、移进自己里面不行；移走的行划掉": async t => {
    const page = await openFiles(t, FORGE);
    await page.click(`${row("config")} .fm-tm`);
    t.ok((await page.getAttribute('.fm-acts [aria-label="移动到…"]', "data-hold")).includes("config/minedeck"), "里面有 MineDeck 的内部文件的整个文件夹不能移走");
    await page.click(`${row("config")} .fm-tm`);
    await page.click(`${row("logs")} .fm-tm`);
    await page.click(`${row("run.sh")} .fm-sz`);
    await page.click('.fm-acts [aria-label="移动到…"]');
    await waitDlg(page, "移动 2 项到…");
    t.eq(await page.getAttribute('#dialogs [data-key="ok"]', "data-hold"), "已在此文件夹中", "现在这一层灰着");
    t.eq(await page.getAttribute('#dialogs .fm-nd[data-p="logs"]', "data-tip"), "不能移入自身", "移进自己里面不行");
    await page.click('#dialogs .fm-nd[data-p="logs"]', { force: true });
    await t.until(async () => (await tipShown(page)) === "不能移入自身", "点了说原因");
    t.eq(await page.getAttribute('#dialogs [data-key="ok"]', "data-hold"), "已在此文件夹中", "没选上");
    await page.focus('#dialogs .fm-nd[data-p="defaultconfigs"]'); // 键盘也能选：回车
    await page.keyboard.press("Enter");
    await t.until(async () => !(await page.getAttribute('#dialogs [data-key="ok"]', "aria-disabled")), "别的文件夹可以");
    t.eq(await page.evaluate(() => document.activeElement && document.activeElement.dataset.p), "defaultconfigs", "重画以后焦点还在这一行");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => !(await names(page)).includes("run.sh") && !(await names(page)).includes("logs"), "移走的两行划掉");
    t.ok(node(t.mock.state, FORGE, "defaultconfigs/run.sh") && node(t.mock.state, FORGE, "defaultconfigs/logs"), "后端移过去了");
    await t.until(async () => (await foot(page)).includes("已移动 2 项到 defaultconfigs"), "底下说一句");
  },

  "压缩、解压是后台任务：进度在栏底下，解压先核对再弹单子，同名的选保留两份": async t => {
    const page = await openFiles(t, FORGE, { setup: trackResize });
    await menuOf(page, "eula.txt");
    await menuItem(page, "压缩为 zip").click();
    await t.until(async () => (await names(page)).includes("eula.zip"), "压出来 eula.zip", 5000);
    await t.until(async () => (await foot(page)).includes("已压缩为 eula.zip"), "底下说一句");
    t.ok(t.mock.state.taskList.some(x => x.kind === "files" && x.inst === FORGE && x.ended), "是一个后台任务");
    await settle(page);
    await menuOf(page, "eula.zip");
    t.ok(await menuItem(page, "解压到此处").count() === 1 && await menuItem(page, "解压到…").count() === 1, "zip 上才有解压");
    await menuItem(page, "解压到此处").click();
    await waitDlg(page, "解压「eula.zip」");
    const txt = await page.textContent("#dialogs .k-dlg");
    t.ok(txt.includes("解压到 服务器文件夹：1 项") && txt.includes("1 个同名") && txt.includes("10 万个文件"), `单子上写清楚：${txt}`);
    await page.click('#dialogs .k-seg-opt[data-value="rename"]');
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await names(page)).includes("eula (2).txt"), "保留两份：解出来的加编号", 5000);
    t.eq(t.mock.state.files.last.body.mode, "rename", "按选的同名处理");
    t.eq(await observed(page, ".fm-ul, .fm-sh .k-seg"), 0, "确认解压后释放同名列表和分段");
    // 再解一次、同名的选跳过：一个都没解出来，那一句照任务结果说，不退回核对时的个数
    await settle(page);
    await menuOf(page, "eula.zip");
    await menuItem(page, "解压到此处").click();
    await waitDlg(page, "解压「eula.zip」");
    await page.click('#dialogs .k-seg-opt[data-value="skip"]');
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await foot(page)).includes("没有解出文件"), "跳过了全部：说没有解出文件", 5000);
    // 压缩包里的文件和已有的文件夹同名、MineDeck 自己的文件：列在不能解的里面，不拿文件盖文件夹
    await settle(page);
    await menuOf(page, "config");
    await menuItem(page, "压缩为 zip").click();
    await t.until(async () => (await names(page)).includes("config.zip"), "压出来 config.zip", 5000);
    t.mock.state.files.trees[FORGE].find(x => x.n === "config.zip").zipOf.push({ n: "mods", s: 4, text: "x" });
    await settle(page);
    await menuOf(page, "config.zip");
    await menuItem(page, "解压到此处").click();
    await waitDlg(page, "解压「config.zip」");
    const txt2 = await page.textContent("#dialogs .k-dlg");
    t.ok(txt2.includes("已有同名的文件夹，不能用文件覆盖") && txt2.includes("MineDeck 的内部文件") && txt2.includes("2 项不能解出"), `不能解的列出来：${txt2}`);
    await page.click('#dialogs [data-key="cancel"]');
  },

  "任务半路可以取消；任务占着这台服务器时改动的按钮灰着、底下说正在做什么": async t => {
    await t.state({ files: { hold: true } });
    const page = await openFiles(t, FORGE);
    await menuOf(page, "logs");
    await menuItem(page, "压缩为 zip").click();
    await page.waitForSelector(".fm-prog .fm-bar");
    await t.until(async () => (await foot(page)).includes("正在压缩"), "底下一条进度");
    t.ok((await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold")).includes("正在压缩"), "压着的时候别的长操作灰着");
    await page.click('.fm-prog [aria-label="取消压缩"]');
    await t.until(async () => (await foot(page)).includes("已取消压缩"), "取消了", 5000);
    t.eq(await page.locator('.fm-row[data-n="logs.zip"]').count(), 0, "没压出东西");
    // 任务占着
    await t.state({ files: { hold: false, busy: { [FORGE]: "还原备份" } } });
    await page.click('.fm-acts [aria-label="刷新"]');
    await t.until(async () => (await foot(page)).includes("正在还原备份，完成后方可修改文件"), "底下说正在做什么");
    t.eq(await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "data-hold"), "正在还原备份，完成后方可修改文件", "新建灰着");
    await page.click('.fm-acts [aria-label="新建文件夹"]', { force: true });
    await t.until(async () => (await tipShown(page)).includes("正在还原备份"), "点了弹原因");
    t.eq(await page.locator(".fm-row.is-edit").count(), 0, "没出新建的框");
    await page.click(`${row("eula.txt")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    t.eq(await page.getAttribute(".fm-ed .px-ed", "readonly"), "", "浏览照常，编辑区只读");
    t.ok(!(await page.isHidden(".fm-ed .px-ro")), "左下写只读");
  },

  "上传：先核对、弹单子（同名的怎么办、不能传的原因、单次上限），再传；传完新的几行淡进来": async t => {
    const page = await openFiles(t, FORGE);
    const [fc] = await Promise.all([
      page.waitForEvent("filechooser"),
      (async () => { await page.click('.fm-acts [aria-label="上传…"]'); await page.waitForSelector(".k-menu"); await waitForMotion(page, ".k-menu"); await menuItem(page, "上传文件…").click(); })(),
    ]);
    await fc.setFiles([
      { name: "eula.txt", mimeType: "text/plain", buffer: Buffer.from("eula=false\n") },
      { name: "notes.txt", mimeType: "text/plain", buffer: Buffer.from("hello\n") },
      { name: "instance.json", mimeType: "application/json", buffer: Buffer.from("{}") },
      { name: "CON.yml", mimeType: "text/plain", buffer: Buffer.from("x: 1\n") },
      { name: "mods", mimeType: "text/plain", buffer: Buffer.from("x") },
    ]);
    await waitDlg(page, "上传文件");
    const txt = await page.textContent("#dialogs .k-dlg");
    t.ok(txt.includes("上传到 服务器文件夹：2 个文件"), `传到哪、几个：${txt}`);
    t.ok(txt.includes("1 个同名文件") && txt.includes("3 项不能上传") && txt.includes("MineDeck 的内部文件") && txt.includes("不能使用 Windows 设备名")
      && txt.includes("已有同名的文件夹，不能用文件覆盖"), `同名的、不能传的都列出来：${txt}`);
    // 上传文件夹时路径中间那一段已经是个文件：也不能传（接口直接问）
    const chk = await page.evaluate(async n => (await (await fetch(`/api/instances/${encodeURIComponent(n)}/files/upload/check`, { method: "POST", headers: { "X-Token": "mock" },
      body: JSON.stringify({ path: "", files: [{ name: "eula.txt/a.yml", size: 1 }] }) })).json()).data, FORGE);
    t.eq(chk.refused, [{ name: "eula.txt/a.yml", why: "已有同名的文件「eula.txt」，不能当文件夹用" }], "中间那一段是文件");
    t.ok(txt.includes("单次最多 4 GB"), "上限这一句看得见");
    await page.click('#dialogs .k-seg-opt[data-value="skip"]');
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await names(page)).includes("notes.txt"), "新的一行淡进来", 5000);
    const up = t.mock.state.files.uploads[t.mock.state.files.uploads.length - 1];
    t.eq(up.names.sort(), ["eula.txt", "notes.txt"], "不能传的没发出去");
    t.eq(up.mode, "skip", "同名的按选的跳过");
    t.eq(node(t.mock.state, FORGE, "eula.txt").text.includes("eula=true"), true, "跳过的那份没被盖掉");
    await t.until(async () => (await foot(page)).includes("已上传 1 个文件"), "底下说一句");
    // 超过上限：上传键灰着，单子上那一句标红。上一张单子还在淡出时标题一样，等它真没了再选文件
    await page.waitForSelector("#dialogs .k-dlg", { state: "detached" });
    await t.state({ files: { uploadLimit: 4 } });
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", [{ name: "big.txt", mimeType: "text/plain", buffer: Buffer.from("0123456789") }]);
    await waitDlg(page, "上传文件");
    t.ok((await page.textContent("#dialogs .fm-lim.is-bad")).includes("超过单次"), "超限那一句标红");
    t.ok((await page.getAttribute('#dialogs [data-key="ok"]', "data-hold")).includes("超过单次"), "上传键灰着说原因");
  },

  "从资源管理器拖进来：整栏出虚线框写传到哪，松手弹单子（窗口版也接得住）": async t => {
    const page = await openFiles(t, FORGE, { host: true });
    await page.click(`${row("mods")} .fm-nm`);
    await page.waitForSelector(row("voicechat-forge-1.20.1-2.6.22.jar"));
    await settle(page);
    await page.evaluate(() => {
      window.__dt = new DataTransfer();
      window.__dt.items.add(new File(["PK"], "jei-1.20.1.jar", { type: "application/java-archive" }));
      const col = document.querySelector(".fm-col");
      for (const type of ["dragenter", "dragover"]) col.dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true, dataTransfer: window.__dt }));
    });
    await page.waitForSelector(".fm-drop.is-on");
    t.ok((await page.textContent(".fm-drop")).includes("松开以上传到 mods/") && (await page.textContent(".fm-drop")).includes("单次最多 4 GB"), "虚线框写传到哪");
    const prevented = await page.evaluate(() => {
      const e = new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer: window.__dt });
      document.querySelector(".fm-col").dispatchEvent(e);
      return e.defaultPrevented;
    });
    t.ok(prevented, "接住了，不让窗口打开文件");
    await waitDlg(page, "上传文件");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("上传到 mods/：1 个文件"), "单子上是拖进来的文件");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await names(page)).includes("jei-1.20.1.jar"), "传上去了", 5000);
    t.eq(await page.locator(".fm-drop.is-on").count(), 0, "虚线框收掉");
  },

  "报错的说法：压缩失败的原因只说一遍；「另存为」还开着时再点下载，说的是「另存为」窗口": async t => {
    t.allowStatus(409); // 第二处故意撞一次
    const page = await openFiles(t, FORGE);
    // 后端的原句自己就以「压缩失败：」开头
    const why = "压缩失败：文件被占用或没有权限（服务器或别的程序可能正开着它）";
    await t.state({ files: { failNext: "zip", failWhy: why } });
    await menuOf(page, "logs");
    await menuItem(page, "压缩为 zip").click();
    await page.waitForSelector("#toasts .k-toast.is-err", { timeout: 8000 });
    t.eq(await page.textContent("#toasts .k-toast.is-err .k-toast-msg"), why, "「压缩失败」只说一遍");
    await page.click("#toasts .k-toast-x");
    await t.until(async () => (await page.locator("#toasts .k-toast").count()) === 0, "关掉这一条");
    await t.state({ files: { saveAs: "busy" } });
    await page.click(`${row("eula.txt")} .fm-sz`);
    await page.click('.fm-acts [aria-label="下载"]');
    await page.waitForSelector("#toasts .k-toast.is-err");
    t.eq(await page.textContent("#toasts .k-toast.is-err .k-toast-msg"), "无法另存为：「另存为」窗口已经开着了，先在那个窗口里选好，或者把它关掉", "说的是「另存为」窗口");
  },

  "下载：本机走另存为，不是窗口版时退回浏览器下载；局域网直接下载": async t => {
    const page = await openFiles(t, FORGE);
    await page.click(`${row("eula.txt")} .fm-sz`);
    await page.click('.fm-acts [aria-label="下载"]');
    await t.until(() => t.mock.state.files.last && t.mock.state.files.last.op === "saveas", "本机先问另存为");
    t.eq(t.mock.state.files.last.body.paths, ["eula.txt"], "另存的是选的那一项");
    await t.until(async () => (await page.locator('.fm-acts [aria-label="下载"].is-copied').count()) === 1, "存好了图标换成勾");
    await t.state({ files: { saveAs: "fallback" } });
    const [dl] = await Promise.all([page.waitForEvent("download"), menuOf(page, "logs").then(() => menuItem(page, "下载（打包为 zip）").click())]);
    t.ok(dl.url().includes("/files/download?path=logs"), `退回浏览器下载：${dl.url()}`);
    t.eq(dl.suggestedFilename(), `${FORGE}-logs.zip`, "文件夹打成 zip，名字带服务器名");
    // 局域网：直接下载，不问另存为
    await t.state({ local: false, files: { lanRead: true } });
    const p2 = await openFiles(t, FORGE);
    t.mock.state.files.last = null;
    await p2.click(`${row("eula.txt")} .fm-sz`);
    const [dl2] = await Promise.all([p2.waitForEvent("download"), p2.click('.fm-acts [aria-label="下载"]')]);
    t.ok(dl2.url().includes("path=eula.txt"), "局域网直接下载");
    t.eq(t.mock.state.files.last, null, "局域网不问另存为");
    t.ok(t.mock.state.files.downloads.some(x => x.lan && x.paths[0] === "eula.txt"), "局域网的下载记一条");
  },

  "编辑文本：保存、放弃、恢复上一份，服务器开着时提示重启": async t => {
    const page = await openFiles(t, PAPER);
    await page.click(`${row("bukkit.yml")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    t.ok((await page.inputValue(".px-ed")).includes("monsters: 70"), "读进来了");
    t.ok((await page.textContent(".fm-crumb")).includes("bukkit.yml"), "路径上加了文件名");
    t.eq(await page.locator(".fm-foot").count(), 0, "底下那一行换成保存条");
    await page.waitForSelector(".k-sbar");
    t.eq(await page.getAttribute(".px-undo", "aria-disabled"), "true", "还没有备份：恢复上一份灰着");
    t.eq(await page.getAttribute(".px-undo", "title"), null, "不用浏览器的 title");
    const orig = await page.inputValue(".px-ed");
    await page.fill(".px-ed", orig.replace("monsters: 70", "monsters: 50"));
    await page.waitForSelector(".k-sbar.is-dirty");
    await t.until(async () => (await page.textContent(".k-sbar-note")).includes("保存后需重启生效"), "开着服：保存后需重启生效");
    await page.click(".k-sbar-discard");
    await t.until(async () => (await page.inputValue(".px-ed")) === orig, "放弃修改回到原样");
    await page.fill(".px-ed", orig.replace("monsters: 70", "monsters: 50"));
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.files.last && t.mock.state.files.last.op === "write", "存了");
    t.ok(t.mock.state.files.last.body.content.includes("monsters: 50") && t.mock.state.files.last.body.base, "带着打开时的指纹");
    await t.until(async () => (await page.textContent(".k-sbar-note")).includes("已保存，重启服务器后生效"), "存完提示重启");
    await t.until(async () => (await page.getAttribute(".px-undo", "aria-disabled")) === null, "有备份了");
    await page.click(".px-undo");
    await waitDlg(page, "恢复上一份 bukkit.yml？");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认恢复")');
    await t.until(async () => (await page.inputValue(".px-ed")) === orig, "恢复成上一份");
    await page.click('.fm-acts [aria-label="关闭文件"]');
    await t.until(async () => (await names(page)).includes("bukkit.yml"), "关掉回到列表");
    await page.waitForSelector(".fm-foot");
  },

  "编辑区改了没存：点路径、关闭、换标签都先问": async t => {
    const page = await openFiles(t, FORGE);
    await page.click(`${row("eula.txt")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await page.fill(".px-ed", "eula=true\n# 改了\n");
    await page.waitForSelector(".k-sbar.is-dirty");
    await page.click(".fm-crumb .fm-cs.is-root");
    await waitDlg(page, "有未保存的修改");
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消");
    t.eq(await page.inputValue(".px-ed"), "eula=true\n# 改了\n", "留在编辑区，改的还在");
    await page.click('.in-snav .in-tab[data-tab="console"]');
    await waitDlg(page, "有未保存的修改");
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "换标签也问");
    await page.click('.fm-acts [aria-label="关闭文件"]');
    await waitDlg(page, "有未保存的修改");
    await page.click('#dialogs .k-dlg [data-key="save"]');
    await t.until(async () => (await names(page)).includes("eula.txt"), "存完关掉");
    t.ok(node(t.mock.state, FORGE, "eula.txt").text.includes("# 改了"), "选保存就存了");
  },

  "打开以后别处改过了：保存时不覆盖，问重新读还是留着": async t => {
    t.allowErrors = true;
    const page = await openFiles(t, FORGE);
    await page.click(`${row("server.properties")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await t.state({ files: { text: { [FORGE]: { "server.properties": "server-port=25599\n" } } } });
    await page.fill(".px-ed", "server-port=25570\n");
    await page.click(".k-sbar-save");
    await waitDlg(page, "这份文件在别处改过了");
    await page.click('#dialogs .k-dlg button:has-text("保留当前修改")');
    t.eq(await page.inputValue(".px-ed"), "server-port=25570\n", "留着自己改的");
    t.eq(node(t.mock.state, FORGE, "server.properties").text, "server-port=25599\n", "没盖掉别处改的");
    await page.click(".k-sbar-save");
    await waitDlg(page, "这份文件在别处改过了");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("重新读取")');
    await t.until(async () => (await page.inputValue(".px-ed")) === "server-port=25599\n", "重新读进来");
    t.eq(t.errors.filter(e => !String(e).includes("409")), [], "除了 409 没有别的报错");
  },

  "MineDeck 自己的文件打开是只读，左下写只读、悬停说原因": async t => {
    const page = await openFiles(t, FORGE);
    await page.click(`${row("user_jvm_args.txt")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    t.eq(await page.getAttribute(".px-ed", "readonly"), "", "编辑框只读");
    t.ok((await page.getAttribute(".px-ro", "data-tip")).includes("启动与内存"), "悬停说去哪改");
    t.ok((await page.getAttribute(".px-undo", "data-hold")).includes("启动与内存"), "恢复上一份也灰着");
  },

  "局域网没开：栏里是空状态两句，不去列目录": async t => {
    await t.state({ local: false });
    const asked = [];
    const page = await t.open(instUrl(FORGE, "files"), { setup: ctx => ctx.on("request", r => { if (/\/files\?path=/.test(r.url())) asked.push(r.url()); }) });
    await page.waitForSelector('.fm-col .k-state-t1:has-text("开服电脑未允许局域网设备浏览文件")');
    t.ok((await page.textContent(".fm-col")).includes("可在开服电脑的「设置 → 手机远程管理」中开启"), "下面一句说去哪开");
    t.eq(asked, [], "没去列目录");
    t.eq(await page.getAttribute('.fm-acts [aria-label="打开服务器文件夹"]', "data-hold"), "仅可在开服电脑上打开文件夹", "打开文件夹灰着");
    t.eq(await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "data-hold"), "开服电脑未允许局域网设备浏览文件", "新建灰着");
  },

  "局域网只读：改动的按钮灰着，MineDeck 的内部文件看不到，转发密钥上的是钥匙": async t => {
    t.allowErrors = true; // 最后把开关关掉以后列目录回 403，控制台记一条
    await t.state({ local: false, files: { lanRead: true } });
    const page = await openFiles(t, PROXY);
    t.eq(await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "data-hold"), "开服电脑未允许局域网设备修改文件", "新建灰着");
    t.eq(await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold"), "开服电脑未允许局域网设备修改文件", "上传灰着");
    t.ok((await tipOf(page, `${row(".minedeck")} .fm-nm`)).includes("局域网设备不能查看 MineDeck 的内部文件"), ".minedeck 点不进去");
    t.eq(await page.locator(`${row("forwarding.secret")} .fm-lk.is-key`).count(), 1, "转发密钥上是钥匙");
    t.ok(!(await foot(page)).includes("未允许"), "底下照常写几项，不当成任务占着");
    await page.click(`${row("velocity.toml")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    t.eq(await page.getAttribute(".px-ed", "readonly"), "", "只开了浏览：编辑区只读");
    t.eq(await page.getAttribute(".px-ro", "data-tip"), "开服电脑未允许局域网设备修改文件", "左下说为什么");
    // 开服电脑上把「浏览」也关了：再取的时候 403，重问开关以后换成没开的空状态
    await page.click('.fm-acts [aria-label="关闭文件"]');
    await page.waitForSelector(row("velocity.toml"));
    await t.state({ files: { lanRead: false } });
    await page.click('.fm-acts [aria-label="刷新"]');
    await page.waitForSelector('.fm-col .k-state-t1:has-text("开服电脑未允许局域网设备浏览文件")');
    t.eq(t.errors.filter(e => !String(e).includes("403")), [], "除了 403 没有别的报错");
  },

  "局域网打开转发密钥：只能整份换，保存先问、带上确认": async t => {
    await t.state({ local: false, files: { lanRead: true, lanWrite: true } });
    const page = await openFiles(t, PROXY);
    await page.click(`${row("forwarding.secret")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-new");
    t.eq(await page.inputValue(".px-new"), "", "看不到现在的密钥");
    t.ok(!(await page.textContent(".fm")).includes("secret-from-velocity"), "页面上没有原文");
    t.eq(await page.getAttribute('.fm-acts [aria-label="下载"]', "aria-disabled"), "true", "不能下载");
    await page.fill(".px-new", "new-secret-123");
    await page.click(".k-sbar-save");
    await waitDlg(page, "保存转发密钥？");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")');
    await t.until(() => t.mock.state.files.last && t.mock.state.files.last.op === "write", "存了");
    t.eq(t.mock.state.files.last.body.ack, true, "带上 ack");
    t.eq(node(t.mock.state, PROXY, "forwarding.secret").text, "new-secret-123", "整份换了");
    await t.until(async () => (await page.inputValue(".px-new")) === "", "存完输入框清空");
    // 恢复上一份：同样先问，确认以后带上 ack
    await t.until(async () => (await page.getAttribute(".px-undo", "aria-disabled")) === null, "存过以后有备份");
    await page.click(".px-undo");
    await waitDlg(page, "恢复上一份转发密钥？");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认恢复")');
    await t.until(() => t.mock.state.files.last && t.mock.state.files.last.op === "undo", "恢复了");
    t.eq(t.mock.state.files.last.body.ack, true, "恢复也带上 ack");
    t.eq(node(t.mock.state, PROXY, "forwarding.secret").text, "secret-from-velocity\n", "换回上一份");
  },

  "往 MineDeck 的内部文件夹里放不进东西；一层太多只列前面的、末尾说一句": async t => {
    await t.state({ files: { listMax: 6 } });
    const page = await openFiles(t, PAPER);
    t.eq((await names(page)).length, 6, "只列了 6 项");
    await t.until(async () => (await page.textContent(".fm-list .fm-tail")).includes("仅列出前 6 项，可用筛选查找"), "末尾一句");
    await page.click(`${row(".minedeck")} .fm-nm`);
    await page.waitForSelector(row("config-backups"));
    t.eq(await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "data-hold"), "此处为 MineDeck 的内部文件夹，不能放入文件", "不能新建");
    t.eq(await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold"), "此处为 MineDeck 的内部文件夹，不能放入文件", "不能上传");
  },

  "一层很多时先画一批，往下滚自动接着画；筛选只筛这一层": async t => {
    const many = Array.from({ length: 450 }, (_, k) => ({ n: `file-${String(k).padStart(3, "0")}.txt`, s: 10 + k, t: Date.parse("2026-12-10T10:00:00+08:00") }));
    await t.state({ files: { tree: { [FORGE]: [{ n: "big", d: true, c: many }, { n: "eula.txt", s: 10, text: "eula=true\n" }] } } });
    const page = await openFiles(t, FORGE);
    await page.click(`${row("big")} .fm-nm`);
    await page.waitForSelector(row("file-000.txt"));
    await settle(page);
    t.eq((await names(page)).length, 200, "先画 200 行");
    await page.evaluate(() => { const l = document.querySelector(".fm-list"); l.scrollTop = l.scrollHeight; });
    await t.until(async () => (await names(page)).length === 400, "滚到底接着画");
    await page.fill(".fm-q input", "file-44");
    await t.until(async () => (await names(page)).length === 10, "边打边筛");
    await page.fill(".fm-q input", "zzz");
    await t.until(async () => (await page.textContent(".fm-list")).includes("未找到名称包含「zzz」的项"), "没找到说一句");
  },

  "1280×800 下不出竖向滚动条；深浅两色都没有报错": async t => {
    for (const theme of ["dark", "light"]) {
      const page = await openFiles(t, PAPER, { theme });
      const m = await page.evaluate(() => ({ sh: document.documentElement.scrollHeight, ch: document.documentElement.clientHeight }));
      t.ok(m.sh <= m.ch, `${theme}：整页不滚（${m.sh} / ${m.ch}）`);
      const sb = await page.evaluate(() => getComputedStyle(document.querySelector(".fm-list")).scrollbarWidth);
      t.eq(sb, "none", `${theme}：列表不出系统滚动条`);
      t.eq(await page.locator(".fm-lw > .k-thumb").count(), 1, `${theme}：用自己画的细条`);
    }
  },

  "手机远程管理：局域网设备的文件权限两个开关联动，局域网打开时灰着": async t => {
    const page = await t.open("#/settings/remote");
    await page.waitForSelector('[data-sr-act="fread"] [role="switch"]');
    const on = sel => page.getAttribute(`[data-sr-act="${sel}"] [role="switch"]`, "aria-checked");
    t.eq([await on("fread"), await on("fwrite")], ["false", "false"], "默认都关");
    await page.click('[data-sr-act="fwrite"] [role="switch"]');
    await t.until(async () => (await on("fread")) === "true" && (await on("fwrite")) === "true", "开「修改」时「浏览」一起开");
    await t.until(() => t.mock.state.config.lanFilesRead === true && t.mock.state.config.lanFilesWrite === true, "存进配置");
    t.eq(t.mock.state.files.last.body, { write: true }, "只传改的那个键");
    await page.click('[data-sr-act="fread"] [role="switch"]');
    await t.until(async () => (await on("fread")) === "false" && (await on("fwrite")) === "false", "关「浏览」时「修改」一起关");
    await t.until(() => !t.mock.state.config.lanFilesRead && !t.mock.state.config.lanFilesWrite, "配置里也关了");
    t.ok((await page.getAttribute('[data-sr-act="fwrite"] [role="switch"]', "data-tip")).includes("开服时运行"), "悬停写明上传插件等于让它运行");
    await t.state({ local: false });
    const p2 = await t.open("#/settings/remote");
    await p2.waitForSelector('[data-sr-act="fread"] [role="switch"]');
    await t.until(async () => (await p2.getAttribute('[data-sr-act="fread"] [role="switch"]', "data-hold")) === "仅可在开服电脑上修改", "局域网打开时灰着说原因");
    await p2.click('[data-sr-act="fread"] [role="switch"]', { force: true });
    await t.until(async () => (await tipShown(p2)) === "仅可在开服电脑上修改", "点了弹原因");
    t.eq(await p2.getAttribute('[data-sr-act="fread"] [role="switch"]', "aria-checked"), "false", "没拨动");
  },
  "把行拖到列表里的文件夹上就移过去；锁着的拖不动、说原因": async t => {
    const page = await openFiles(t, FORGE);
    const drag = (from, to) => page.evaluate(([a, b]) => {
      const dt = new DataTransfer();
      const src = document.querySelector(`.fm-row[data-n="${a}"]`), dst = document.querySelector(`.fm-row[data-n="${b}"]`);
      const start = new DragEvent("dragstart", { bubbles: true, cancelable: true, dataTransfer: dt });
      src.dispatchEvent(start);
      if (start.defaultPrevented) return "refused";
      const over = new DragEvent("dragover", { bubbles: true, cancelable: true, dataTransfer: dt });
      dst.dispatchEvent(over);
      const marked = dst.classList.contains("is-drop");
      dst.dispatchEvent(new DragEvent("drop", { bubbles: true, cancelable: true, dataTransfer: dt }));
      src.dispatchEvent(new DragEvent("dragend", { bubbles: true, dataTransfer: dt }));
      return over.defaultPrevented && marked ? "moved" : "not-target";
    }, [from, to]);
    t.eq(await drag("run.sh", "defaultconfigs"), "moved", "拖到文件夹上接得住");
    await t.until(async () => !(await names(page)).includes("run.sh"), "那一行划掉");
    t.ok(node(t.mock.state, FORGE, "defaultconfigs/run.sh"), "后端移过去了");
    t.eq(await page.locator(".fm-row.is-drop").count(), 0, "放下以后不留标记");
    t.eq(await drag("eula.txt", "banned-ips.json"), "not-target", "拖到文件上不算");
    t.eq(await drag("instance.json", "defaultconfigs"), "refused", "MineDeck 自己的文件拖不动");
    await t.until(async () => (await tipShown(page)).includes("仅可查看和下载"), "说原因");
  },

  "打开服务器文件夹（只有本机能用）；链接标出来，指到外面的点不进去；读不出来的文件夹写原因、能重试": async t => {
    t.allowErrors = true; // 文件夹被别处删掉以后列目录回 404，控制台会记一条
    const now = Date.parse("2026-12-15T10:00:00+08:00");
    await t.state({ files: { tree: { [FORGE]: [
      { n: "inner", d: true, t: now, c: [{ n: "a.txt", s: 3, t: now, text: "a\n" }] },
      { n: "shared", d: true, t: now, link: "inside", c: [] },
      { n: "elsewhere", d: true, t: now, link: "outside", c: [] },
      { n: "eula.txt", s: 10, t: now, text: "eula=true\n" },
    ] } } });
    const page = await openFiles(t, FORGE);
    await page.click('.fm-acts [aria-label="打开服务器文件夹"]');
    await t.until(() => t.mock.state.lastOpenDir && t.mock.state.lastOpenDir.inst === FORGE, "本机打开文件夹");
    t.eq(await page.locator(`${row("shared")} .fm-lnk`).count(), 1, "链接标一个记号");
    t.eq(await tipOf(page, `${row("elsewhere")} .fm-nm`), "链接指向服务器文件夹以外，不能打开", "指到外面的点不进去");
    t.eq(await page.locator(`${row("shared")} .fm-nm.is-go`).count(), 1, "指到里面的能点进去");
    await menuOf(page, "shared");
    t.eq(await menuItem(page, "删除").getAttribute("data-tip"), "链接请在资源管理器里处理", "链接本身不能在这里删");
    await page.keyboard.press("Escape");
    await page.click(`${row("inner")} .fm-nm`);
    await page.waitForSelector(row("a.txt"));
    t.mock.state.files.trees[FORGE] = t.mock.state.files.trees[FORGE].filter(x => x.n !== "inner"); // 别处把这个文件夹删了
    await page.click('.fm-acts [aria-label="刷新"]');
    await page.waitForSelector('.fm-list .k-state-t1:has-text("无法读取这个文件夹")');
    t.mock.state.files.trees[FORGE].push({ n: "inner", d: true, t: now, c: [{ n: "b.txt", s: 3, t: now, text: "b\n" }] });
    await page.click('.fm-list .k-state button:has-text("重试")');
    await t.until(async () => (await names(page)).includes("b.txt"), "重试以后读出来");
    t.eq(t.errors.filter(e => !String(e).includes("404")), [], "除了 404 没有别的报错");
  },
  "右键出同一张菜单、落在指针处；点表头换排序；空文件夹是空状态": async t => {
    const page = await openFiles(t, PAPER);
    await page.locator(row("bukkit.yml")).scrollIntoViewIfNeeded();
    await page.waitForTimeout(150);
    const box = await page.locator(`${row("bukkit.yml")} .fm-tm`).boundingBox();
    const x = Math.round(box.x + 10), y = Math.round(box.y + box.height / 2);
    await page.mouse.click(x, y, { button: "right" });
    await page.waitForSelector(".k-menu");
    await page.waitForTimeout(200);
    const mb = await page.locator(".k-menu").boundingBox();
    t.ok(Math.abs(mb.x - x) <= 2 && mb.y >= y && mb.y - y <= 8, `菜单落在指针处：菜单 ${mb.x},${mb.y}，指针 ${x},${y}`);
    t.ok(await menuItem(page, "打开").count() === 1 && await menuItem(page, "重命名").count() === 1, "和「···」同一张");
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator(".k-menu:not(.is-leave)").count()) === 0, "Esc 收起");
    // 落点的小东西随菜单的收起动画一起去掉：等它没了，不在菜单刚标成收起的同一刻数（12-20 起本机上常数到 1）
    await t.until(async () => (await page.locator(".fm-ptr").count()) === 0, "落点那个小东西收掉");
    // 点表头「大小」：文件夹照旧在前，文件从小到大；再点一次从大到小
    const fileOrder = async () => page.evaluate(() => [...document.querySelectorAll('.fm-list .fm-row[data-k="file"]')].map(r => r.dataset.n));
    await page.click('.fm-hd .fm-hb[data-k="s"]');
    await t.until(async () => (await fileOrder())[0] !== "banned-ips.json" || (await fileOrder()).slice(-1)[0] === "server.jar", "按大小排");
    await settle(page);
    t.eq((await fileOrder()).slice(-1)[0], "server.jar", "最大的在最后");
    t.eq((await names(page))[0], ".minedeck", "文件夹照旧排在前面");
    await page.click('.fm-hd .fm-hb[data-k="s"]');
    await t.until(async () => (await fileOrder())[0] === "server.jar", "再点一次倒过来");
    t.eq(await page.locator('.fm-hd .fm-hb[data-k="s"].is-on').count(), 1, "表头标着按哪一列排");
    // 空文件夹
    await page.click(`${row("world")} .fm-nm`);
    await page.waitForSelector(row("datapacks"));
    await page.click(`${row("datapacks")} .fm-nm`);
    await page.waitForSelector('.fm-col .k-state-t1:has-text("文件夹为空")');
    t.eq(await names(page), [], "一行都没有");
  },
  "上传文件夹：同名按最上面一层认，单子上列出同名的文件夹，覆盖时合并、旧的文件进最近删除": async t => {
    const os = require("node:os"), fs = require("node:fs"), path = require("node:path");
    const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "md-files-"));
    try {
      fs.mkdirSync(path.join(tmp, "config", "extra"), { recursive: true });
      fs.writeFileSync(path.join(tmp, "config", "fml.toml"), "# new fml\n");
      fs.writeFileSync(path.join(tmp, "config", "extra", "new.toml"), "a = 1\n");
      const page = await openFiles(t, FORGE);
      await page.setInputFiles(".fm > input[type=file][webkitdirectory]", path.join(tmp, "config"));
      await waitDlg(page, "上传文件");
      const txt = await page.textContent("#dialogs .k-dlg");
      t.ok(txt.includes("上传到 服务器文件夹：2 个文件") && txt.includes("1 个同名文件夹") && txt.includes("config/") && txt.includes("文件夹 · 2 个文件"), `同名的文件夹列出来：${txt}`);
      t.eq(await page.locator("#dialogs .k-seg").count(), 1, "能选同名的怎么办");
      const chk = t.mock.state.files.last; // 核对不记 last：直接问一遍接口看 conflicts 的样子
      void chk;
      const conflicts = await page.evaluate(async n => (await (await fetch(`/api/instances/${encodeURIComponent(n)}/files/upload/check`, { method: "POST", headers: { "X-Token": "mock" },
        body: JSON.stringify({ path: "", files: [{ name: "config/fml.toml", size: 1 }, { name: "config/extra/new.toml", size: 1 }] }) })).json()).data.conflicts, FORGE);
      t.eq(conflicts, ["config"], "后端的同名是最上面一层的名字");
      await page.click('#dialogs [data-key="ok"]'); // 默认覆盖：文件夹合并
      await t.until(() => node(t.mock.state, FORGE, "config/extra/new.toml"), "新文件放进去了", 5000);
      t.eq(node(t.mock.state, FORGE, "config/fml.toml").text, "# new fml\n", "同名的文件盖上了");
      t.ok(node(t.mock.state, FORGE, "config/voicechat"), "文件夹是合并，原来别的东西还在");
      t.ok((t.mock.state.files.trash[FORGE] || []).some(b => b.items.includes("config/fml.toml")), "旧的那份进了最近删除");
      t.eq(t.mock.state.files.uploads.slice(-1)[0].mode, "overwrite", "按覆盖传的");
      // 等本次上传的弹窗退出、列表刷新完毕。后端已落盘时，旧弹窗可能仍在淡出。
      await noDlg(page);
      await t.until(async () => (await foot(page)).includes("已上传 2 个文件"), "首次覆盖上传已完成");
      // 再传一次选「保留两份」：最上面一层加编号
      await page.setInputFiles(".fm > input[type=file][webkitdirectory]", path.join(tmp, "config"));
      await waitDlg(page, "上传文件");
      await page.click('#dialogs .k-seg-opt[data-value="rename"]');
      await page.click('#dialogs [data-key="ok"]');
      await t.until(async () => (await names(page)).includes("config (2)"), "保留两份：新的一份文件夹加编号", 5000);
      t.ok(node(t.mock.state, FORGE, "config (2)/extra/new.toml"), "整个文件夹放成 config (2)");
    } finally {
      fs.rmSync(tmp, { recursive: true, force: true });
    }
  },

  "局域网开了修改：代理端主配置列表上锁着（不能改名、移动、删除），编辑区里能改": async t => {
    await t.state({ local: false, files: { lanRead: true, lanWrite: true } });
    const page = await openFiles(t, PROXY);
    t.ok((await tipOf(page, `${row("velocity.toml")} .fm-lk`)).includes("只能在编辑区修改"), "列表上锁着");
    await page.click(`${row("velocity.toml")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    t.eq(await page.getAttribute(".px-ed", "readonly"), null, "编辑区能改（以读文本回的 lock 为准）");
    t.ok(await page.isHidden(".fm-ed .px-ro"), "不写只读");
    const v = await page.inputValue(".px-ed");
    await page.fill(".px-ed", v.replace("show-max-players = 500", "show-max-players = 200"));
    await page.click(".k-sbar-save");
    await t.until(() => node(t.mock.state, PROXY, "velocity.toml").text.includes("show-max-players = 200"), "存进去了");
    // 列表刷新（关掉再回来）不把它盖成只读
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await page.waitForTimeout(500);
    t.eq(await page.getAttribute(".px-ed", "readonly"), null, "回到眼前重取以后照旧能改");
    // 局域网压缩：带行内密钥的主配置照样打进去（真后端把那一行遮成 ***），没有整份跳过的就不说「未包含转发密钥」
    await page.click('.fm-acts [aria-label="关闭文件"]');
    await page.waitForSelector(row("lang"));
    await settle(page);
    await page.click(`${row("velocity.toml")} .fm-sz`);
    await page.click(`${row("run.bat")} .fm-sz`);
    await page.click('.fm-acts [aria-label="压缩为 zip"]');
    await t.until(async () => /已压缩为/.test(await foot(page)), "压缩完了", 5000);
    t.ok(!(await foot(page)).includes("未包含转发密钥"), "没有整份跳过的，不说没带转发密钥");
    const made = (t.mock.state.files.trees[PROXY] || []).find(x => /\.zip$/.test(x.n) && x.zipOf);
    t.ok(made && made.zipOf.some(x => x.n === "velocity.toml"), "velocity.toml 在压缩包里");
  },

  "别的窗口开始了占着服务器的任务：回到眼前时重取，按钮、最近删除和编辑区跟着灰": async t => {
    const page = await openFiles(t, FORGE);
    t.eq(await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "aria-disabled"), null, "一开始能新建");
    await t.state({ files: { busy: { [FORGE]: "打包交接包" } } });
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await t.until(async () => (await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "data-hold")) === "正在打包交接包，完成后方可修改文件", "回到眼前以后灰着说原因");
    await t.until(async () => (await foot(page)).includes("正在打包交接包"), "底下说正在做什么");
    t.ok((await names(page)).includes("eula.txt"), "列表不动");
    // 最近删除
    await t.state({ files: { busy: { [FORGE]: "" } } });
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await t.until(async () => (await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "aria-disabled")) === null, "任务做完、再回到眼前：又能改了");
    await page.click(`${row("ops.json")} .fm-sz`);
    await page.click('.fm-acts [aria-label="删除"]');
    await waitDlg(page, "删除「ops.json」？");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => !(await names(page)).includes("ops.json"), "删掉了");
    await page.click('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr .fm-rst");
    t.eq(await page.getAttribute(".fm-tr .fm-rst", "aria-disabled"), null, "恢复能点");
    await t.state({ files: { busy: { [FORGE]: "还原备份" } } });
    await page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
    await t.until(async () => (await page.getAttribute(".fm-tr .fm-rst", "data-hold")) === "正在还原备份，完成后方可修改文件", "最近删除里的恢复也灰着");
    // 编辑区
    await t.state({ files: { busy: { [FORGE]: "" } } });
    await page.click('.fm-acts [aria-label="关闭最近删除"]');
    await page.waitForSelector(row("eula.txt"));
    await settle(page);
    await page.click(`${row("eula.txt")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    t.eq(await page.getAttribute(".px-ed", "readonly"), null, "能改");
    await t.state({ files: { busy: { [FORGE]: "还原备份" } } });
    await page.evaluate(() => window.dispatchEvent(new Event("focus")));
    await t.until(async () => (await page.getAttribute(".px-ed", "readonly")) === "", "编辑区变成只读");
    t.eq(await page.getAttribute(".px-ro", "data-tip"), "正在还原备份，完成后方可修改文件", "左下说为什么");
  },

  "取消上传：传完的留下、没传完的不留，按钮马上能用（后端过一会儿才放开这台服务器，不会一直灰着）": async t => {
    const page = await openFiles(t, FORGE);
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await page.click('.fm-foot [aria-label="取消上传"]');
    await t.until(async () => (await foot(page)).includes("已取消上传，已完成的文件已保留"), "栏底下写着已取消");
    await t.until(async () => (await names(page)).includes("a.txt"), "传完的那个在列表里");
    t.eq([(await names(page)).includes("b.txt"), lastUpload(t).cut], [false, true], "没传完的不留");
    await t.until(async () => (await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold") || "") === "", "「上传」能用了");
    await settle(page);
    await startUpload(t, page, ["c.txt"]);
    await t.state({ files: { uploadHold: 0 } });
    await t.until(async () => (await foot(page)).includes("已上传 1 个文件"), "接着又能传");

    // 真有别的任务占着的：照样灰着，写着原因
    await settle(page);
    await startUpload(t, page, ["d.txt", "e.txt"]);
    await t.state({ files: { busy: { [FORGE]: "还原备份" } } });
    let lists = 0;
    page.on("requestfinished", r => {
      if (r.method() === "GET" && new URL(r.url()).pathname.endsWith("/files")) lists++;
    });
    await page.click('.fm-foot [aria-label="取消上传"]');
    await t.until(async () => (await foot(page)).includes("已取消上传"), "取消了");
    await t.until(() => lists >= 4, "取消后立即刷新一次，另有三次占用复查");
    await page.evaluate(() => new Promise(requestAnimationFrame));
    t.eq(await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold"), "正在还原备份，完成后方可修改文件", "别的任务占着：还是灰的");
    await t.state({ files: { busy: { [FORGE]: "" } } });
  },

  "请求体还没发完就取消上传（大文件传到一半）：收完的那个留下，这台服务器照样放开，接着能传": async t => {
    const page = await openFiles(t, FORGE);
    const cdp = await t.ctx.newCDPSession(page);
    const speed = bytes => cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: bytes });
    await cdp.send("Network.enable");
    await speed(200 * 1024);
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", [
      { name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("a") },
      { name: "big.bin", mimeType: "application/octet-stream", buffer: Buffer.alloc(8 << 20) },
    ]);
    await waitDlg(page, "上传文件");
    await page.click('#dialogs [data-key="ok"]');
    const f = t.mock.state.files;
    await t.until(() => f.uploading[FORGE] === "修改存档文件", "开始收了，占着这台服务器");
    await t.until(async () => (await foot(page)).includes("正在上传"), "栏底下写着正在上传");
    await page.waitForTimeout(500); // 小的那个收完了，大的要四十秒
    t.eq([f.uploading[FORGE], f.uploads.length], ["修改存档文件", 0], "请求体还没收完");
    await page.click('.fm-foot [aria-label="取消上传"]');
    await t.until(() => !f.uploading[FORGE], "断开以后放开这台服务器", 3000);
    await t.until(async () => (await names(page)).includes("a.txt"), "收完的那个在列表里");
    t.eq([(await names(page)).includes("big.bin"), lastUpload(t).names, lastUpload(t).cut], [false, ["a.txt"], true], "没收完的不留");
    await t.until(async () => (await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold") || "") === "", "「上传」能用了");
    await speed(-1);
    await settle(page);
    await startUpload(t, page, ["c.txt"]);
    await t.state({ files: { uploadHold: 0 } });
    await t.until(async () => (await foot(page)).includes("已上传 1 个文件"), "接着又能传");
  },

  "往根文件夹传着的时候进了别的文件夹：那里的按钮这时灰着，传完就能用": async t => {
    const page = await openFiles(t, FORGE);
    const hold = async () => (await page.getAttribute('.fm-acts [aria-label="新建文件夹"]', "data-hold")) || "";
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await page.click(`${row("config")} .fm-nm`);
    await page.waitForSelector(row("fml.toml"));
    await t.until(async () => (await hold()) === "正在修改存档文件，完成后方可修改文件", "上传占着：灰着");
    await t.state({ files: { uploadHold: 0 } });
    await t.until(async () => (await foot(page)).includes("已上传 2 个文件"), "传完了");
    await t.until(async () => (await hold()) === "", "传完就能用了");
    t.eq((await names(page)).includes("fml.toml"), true, "还在 config 里");
  },

  "正在上传时离开先问：框照定好的样子；继续上传、Esc、点遮罩都留在原处，传完照常提示；传完以后再走不问": async t => {
    const page = await openFiles(t, FORGE);
    await goTabBtn(page, "console");
    await onTab(page, "console");
    await goTabBtn(page, "files"); // 前面有一条历史，下面试后退
    await page.waitForSelector(row("mods"));
    await settle(page);
    await startUpload(t, page, ["a.txt", "b.txt"]);

    await goTabBtn(page, "console");
    await waitDlg(page, "文件正在上传");
    t.eq(await page.evaluate(() => {
      const d = document.querySelector("#dialogs .k-dlg"), f = document.activeElement;
      return {
        w: Math.round(d.getBoundingClientRect().width), title: d.querySelector(".k-dlg-title").textContent, body: d.querySelector(".k-dlg-body").textContent,
        btns: [...d.querySelectorAll(".k-dlg-acts .k-btn")].map(b => [b.dataset.key, b.textContent, b.classList.contains("k-btn-sdg"), b.classList.contains("k-btn-pri")]),
        focus: [f.dataset.key, f.classList.contains("k-fk")],
      };
    }), {
      w: 380, title: "文件正在上传", body: "离开此页将取消尚未传完的文件，已传完的文件会保留。",
      btns: [["leave", "离开", true, false], ["stay", "继续上传", false, true]], focus: ["stay", true],
    }, "框的宽、标题、正文、两颗键和默认焦点");

    // 留下的四种：按键、Esc、点遮罩、（后退进来的）按键。换页、后退、刷新键、点底部胶囊都问
    const stays = async (what, leave, stay) => {
      if (leave) await leave();
      await waitDlg(page, "文件正在上传");
      await stay();
      await noDlg(page);
      t.eq([await page.evaluate(() => location.hash), uploading(t), (await foot(page)).includes("正在上传")], [instUrl(FORGE, "files").replace(FORGE, encodeURIComponent(FORGE)), true, true], `${what}：留在原处，还在传`);
    };
    const press = () => page.click('#dialogs [data-key="stay"]');
    await stays("换标签，点「继续上传」", null, press);
    await stays("换标签，按 Esc", () => goTabBtn(page, "console"), () => page.keyboard.press("Escape"));
    await stays("点底部胶囊，点遮罩", () => page.click('#dock [data-dock="home"]'), () => page.mouse.click(12, 90));
    await stays("后退", () => page.evaluate(() => history.back()), press);
    await page.evaluate(() => { window.__same = true; });
    await stays("刷新键", () => page.keyboard.press("F5"), press);
    t.eq(await page.evaluate(() => window.__same), true, "没有刷新");

    await t.state({ files: { uploadHold: 0 } });
    await t.until(async () => (await names(page)).includes("b.txt"), "传完，两行都进来了");
    await t.until(async () => (await foot(page)).includes("已上传 2 个文件"), "照常提示");
    t.eq(lastUpload(t).cut, undefined, "没有断过");
    await goTabBtn(page, "console");
    await onTab(page, "console");
    t.eq(await dlgTitle(page), "", "传完以后再走不问");
  },

  "正在上传时选「离开」：请求断掉，传完的留下、没传完的不留，去原本要去的地方；连点两次只走一次": async t => {
    const page = await openFiles(t, FORGE);
    const failed = [];
    page.on("requestfailed", r => { if (/\/files\/upload\?/.test(r.url())) failed.push(r.failure().errorText); });
    await startUpload(t, page, ["first.txt", "second.txt"]);
    const len = await page.evaluate(() => history.length);
    await goTabBtn(page, "console");
    await waitDlg(page, "文件正在上传");
    await page.dblclick('#dialogs [data-key="leave"]');
    await onTab(page, "console");
    // 后端得知连接断开与浏览器送达 requestfailed 没有固定先后。两边都到齐再核对次数和错误。
    await t.until(() => lastUpload(t)?.cut === true && failed.length > 0, "后端和浏览器都收到了上传中断");
    t.eq([failed, lastUpload(t).names], [["net::ERR_ABORTED"], ["first.txt"]], "只断了这一次，传完的那个留下");
    t.eq([await page.evaluate(() => [location.hash, history.length]), await dlgTitle(page)], [[instUrl(FORGE, "console").replace(FORGE, encodeURIComponent(FORGE)), len + 1], ""], "到了控制台，历史只多一条，没有第二个框");
    await goTabBtn(page, "files");
    await page.waitForSelector(row("first.txt"));
    t.ok(!(await names(page)).includes("second.txt"), "没传完的不留");

    // 换到别的页面也一样
    await settle(page);
    await startUpload(t, page, ["third.txt"]);
    await page.click('#dock [data-dock="home"]');
    await waitDlg(page, "文件正在上传");
    await page.click('#dialogs [data-key="leave"]');
    await page.waitForSelector(".hm-hd");
    await t.until(() => lastUpload(t).cut && failed.length === 2, "这一次也断了");
  },

  "正在上传时连着后退两次：只弹一个框，继续上传就留在原处、不再弹第二次；这时上传失败也不会被带走": async t => {
    t.allowStatus(507); // 第二段故意让它传不成
    const page = await openFiles(t, FORGE);
    for (const tab of ["console", "net", "files"]) { await goTabBtn(page, tab); await onTab(page, tab); }
    await page.waitForSelector(row("mods"));
    await settle(page);
    const here = await page.evaluate(() => [location.hash, history.state.mdIdx]);
    const backTwice = async () => {
      await page.evaluate(() => history.back());
      await waitDlg(page, "文件正在上传");
      await page.evaluate(() => history.back());
      await t.until(() => page.evaluate(() => location.hash.endsWith("/console")), "第二次后退也动了地址");
    };
    const stayed = async what => {
      await t.until(async () => (await page.evaluate(() => location.hash)) === here[0], `${what}：地址回来了`);
      await page.waitForTimeout(300); // 等可能冒出来的第二个框
      t.eq([await dlgTitle(page), await page.evaluate(() => [location.hash, history.state.mdIdx])], ["", here], `${what}：没有第二个框，还在文件页`);
    };
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await backTwice();
    await page.click('#dialogs [data-key="stay"]');
    await stayed("继续上传");
    t.ok(uploading(t), "还在传");

    await backTwice();
    await t.state({ files: { uploadErr: "磁盘空间不足", uploadHold: 0 } });
    await page.waitForSelector("#toasts .k-toast.is-err");
    await stayed("上传失败");
  },

  "问着的时候上传自己结束了：传完的收掉框、去要去的地方；没传成的收掉框、留在原处、看得见报错": async t => {
    t.allowStatus(507); // 第二段故意让它传不成
    const page = await openFiles(t, FORGE);
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await goTabBtn(page, "console");
    await waitDlg(page, "文件正在上传");
    await t.state({ files: { uploadHold: 0 } });
    await onTab(page, "console");
    await noDlg(page);
    t.eq([lastUpload(t).names, lastUpload(t).cut], [["a.txt", "b.txt"], undefined], "两个都传完了，没有断过");

    await goTabBtn(page, "files");
    await page.waitForSelector(row("a.txt"));
    await settle(page);
    await startUpload(t, page, ["c.txt", "d.txt"]);
    await goTabBtn(page, "console");
    await waitDlg(page, "文件正在上传");
    await t.state({ files: { uploadErr: "磁盘空间不足", uploadHold: 0 } });
    await noDlg(page);
    await page.waitForSelector("#toasts .k-toast.is-err");
    t.eq(await page.textContent("#toasts .k-toast.is-err .k-toast-msg"), "上传失败：已保存 1 个文件；磁盘空间不足", "报错");
    await onTab(page, "files");
    await t.until(async () => (await names(page)).includes("c.txt"), "留在文件页，传完的那个在列表里");
    // 文件列表和底栏分开过渡。等底栏退出上传状态，再检查失败文件不能出现在列表里。
    await t.until(async () => !(await foot(page)).includes("正在上传"), "失败后底栏退出上传状态");
    t.ok(!(await names(page)).includes("d.txt"), "没传成的不在");
    t.ok(!node(t.mock.state, FORGE, "d.txt"), "失败文件未写入仿真后端");
    await goTabBtn(page, "console");
    await onTab(page, "console");
    t.eq(await dlgTitle(page), "", "已经不在传了，再走不问");
  },

  "编辑区有没保存的修改、又正在上传：一次一个框，先问修改；都答完才动手，留下时改的还在；只关编辑区不问上传": async t => {
    const page = await openFiles(t, FORGE);
    // 往 config 里传：后端只登记、不挡别的修改，传着的时候照样能存（往根文件夹传时不行，见下一条）
    await page.click(`${row("config")} .fm-nm`);
    await page.waitForSelector(row("fml.toml"));
    await settle(page);
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await page.click(`${row("fml.toml")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await page.fill(".px-ed", "# 改了\n");
    await page.waitForSelector(".k-sbar.is-dirty");

    await goTabBtn(page, "console");
    await waitDlg(page, "有未保存的修改");
    t.eq(await page.locator("#dialogs .k-dlg").count(), 1, "一次只有一个框");
    await page.click('#dialogs [data-key="discard"]');
    await waitDlg(page, "文件正在上传");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="stay"]');
    await noDlg(page);
    t.eq([await page.inputValue(".px-ed"), await page.locator(".k-sbar.is-dirty").count(), uploading(t)], ["# 改了\n", 1, true], "选了「不保存」又留下：改的还在，还在传");

    // 只关编辑区：人还在这一页，不断上传，只问没保存的修改
    await page.click('.fm-acts [aria-label="关闭文件"]');
    await waitDlg(page, "有未保存的修改");
    await page.click('#dialogs [data-key="discard"]');
    await page.waitForSelector(row("fml.toml"));
    await noDlg(page);
    t.ok(uploading(t), "关掉编辑区以后还在传");
    await t.until(async () => (await foot(page)).includes("正在上传"), "栏底下接着写进度");

    // 都选走：存上、断掉、离开
    await settle(page);
    await page.click(`${row("fml.toml")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await page.fill(".px-ed", "# 存上\n");
    await page.waitForSelector(".k-sbar.is-dirty");
    await goTabBtn(page, "console");
    await waitDlg(page, "有未保存的修改");
    await page.click('#dialogs [data-key="save"]');
    await waitDlg(page, "文件正在上传");
    const saved = () => node(t.mock.state, FORGE, "config/fml.toml").text === "# 存上\n";
    t.ok(!saved(), "后一个框还没答，先不存");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="leave"]');
    await onTab(page, "console");
    await t.until(() => (lastUpload(t) || {}).cut === true, "上传断了");
    t.ok(saved(), "修改存上了");
  },

  "往根文件夹传着的时候存不了编辑（上传占着这台服务器）：直接保存、离开时选保存都没存成，留在原处，改的和上传都还在": async t => {
    t.allowStatus(400); // 被挡住的两次保存
    const page = await openFiles(t, FORGE);
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await page.click(`${row("eula.txt")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await page.fill(".px-ed", "eula=true\n# 改了\n");
    await page.waitForSelector(".k-sbar.is-dirty");
    const kept = async what => {
      t.eq([await page.inputValue(".px-ed"), await page.locator(".k-sbar.is-dirty").count(), uploading(t), await dlgTitle(page)], ["eula=true\n# 改了\n", 1, true, ""], `${what}：改的还在、还在传、没有别的框`);
      t.ok(!node(t.mock.state, FORGE, "eula.txt").text.includes("# 改了"), `${what}：没有存进去`);
      await onTab(page, "files");
    };
    const refused = async n => {
      await t.until(async () => (await page.locator("#toasts .k-toast.is-err").count()) >= n, `第 ${n} 次报错`);
      t.ok((await page.locator("#toasts .k-toast.is-err .k-toast-msg").last().textContent()).includes("正在修改存档文件"), "说清被什么占着");
    };
    await page.click(".k-sbar .k-btn-pri");
    await refused(1);
    await kept("直接保存");
    await goTabBtn(page, "console");
    await waitDlg(page, "有未保存的修改");
    await page.click('#dialogs [data-key="save"]');
    await waitDlg(page, "文件正在上传");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="leave"]');
    await noDlg(page);
    await refused(2);
    await kept("离开时选保存");
    // 传完就放开，再存就存得上
    await t.state({ files: { uploadHold: 0 } });
    await t.until(() => !uploading(t) && lastUpload(t) && !lastUpload(t).cut, "传完了");
    await page.click(".k-sbar .k-btn-pri");
    await t.until(() => node(t.mock.state, FORGE, "eula.txt").text.includes("# 改了"), "传完以后存上了");
  },

  "正在上传时点页头提示里的「改端口」：只问一次，选离开就到那一项、光标落好": async t => {
    await t.state({ inst: { name: FORGE, status: "stopped", lastStartError: "端口 25566 被别的程序占着", startPortBusy: { port: 25566 } } });
    const page = await openFiles(t, FORGE);
    await startUpload(t, page, ["a.txt"]);
    await page.click('.in-ntc .k-btn:has-text("改端口")');
    await waitDlg(page, "文件正在上传");
    await page.click('#dialogs [data-key="leave"]');
    await onTab(page, "settings");
    await t.until(() => page.evaluate(() => !!document.activeElement.closest('.in-cp') && document.activeElement.tagName === "INPUT"), "光标落到端口那一格");
    t.eq(await dlgTitle(page), "", "没有再问第二次");
    await t.until(() => (lastUpload(t) || {}).cut === true, "上传断了");
  },

  "只在上传时问：弹着上传的单子、压缩这类后台任务跑着时离开，和以前一样直接走": async t => {
    const page = await openFiles(t, FORGE);
    await t.state({ files: { hold: true } });
    await menuOf(page, "logs");
    await menuItem(page, "压缩为 zip").click();
    await t.until(async () => (await foot(page)).includes("正在压缩"), "压缩跑着");
    await goTabBtn(page, "console");
    await onTab(page, "console");
    t.eq(await dlgTitle(page), "", "压缩时离开不问");
    await goTabBtn(page, "files");
    await page.waitForSelector(row("mods"));
    await settle(page);
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", [{ name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("a") }]);
    await waitDlg(page, "上传文件");
    t.eq(await page.evaluate(async () => (await import("./js/core/router.js")).confirmLeave()), true, "还没点「上传」：没有要问的");
  },

  "窗口版关窗口：正在上传先问，框弹出来就回宿主；继续上传不关，离开断掉它再关；关到托盘的不问；问着时传完了接着往下走": async t => {
    const page = await openFiles(t, FORGE, { host: true });
    const host = () => page.evaluate(() => window.__host.splice(0));
    const setTray = on => page.evaluate(async v => {
      const { appInfo } = await import("./js/core/data.js");
      appInfo.set({ ...appInfo.value, config: { ...appInfo.value.config, minimizeToTray: v } });
    }, on);
    const closeAsk = running => page.evaluate(r => { window.__mdCloseAsk({ tray: true, running: r }); }, running);
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await host();

    // 设了关窗到托盘：页面还在、接着传，不问
    await setTray(true);
    await page.click("#titlebar .tb-close");
    t.eq([await host(), await dlgTitle(page), uploading(t)], [["hostWinClose"], "", true], "关到托盘不问");
    await setTray(false);

    // 标题栏的 ×
    await page.click("#titlebar .tb-close");
    await waitDlg(page, "文件正在上传");
    await page.click('#dialogs [data-key="stay"]');
    await noDlg(page);
    t.eq([await host(), uploading(t)], [[], true], "继续上传：不关窗口");

    // 宿主来问（Alt+F4 这类，有服务器开着）：框弹出来就回一声，再来问时框还在也回；继续上传就到此为止
    await closeAsk(2);
    await waitDlg(page, "文件正在上传");
    t.eq(await host(), ["hostCloseAck"], "框弹出来就回");
    await closeAsk(2);
    t.eq([await host(), await page.locator("#dialogs .k-dlg").count()], [["hostCloseAck"], 1], "再问一次：照样回，不叠框");
    await page.click('#dialogs [data-key="stay"]');
    await noDlg(page);
    t.eq([await host(), uploading(t)], [[], true], "继续上传：不再往下问");

    // 问着的时候传完了：框收掉，接着问服务器停不停
    await closeAsk(2);
    await waitDlg(page, "文件正在上传");
    await t.state({ files: { uploadHold: 0 } });
    await waitDlg(page, "有 2 台服务器正在运行");
    t.eq(lastUpload(t).cut, undefined, "传完的，没断过");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="cancel"]');
    await noDlg(page);
    await host();

    // × 选「离开」：断掉上传、交给宿主关；宿主接着来问时不再问上传。在后一个框点了「取消」的，人还在这一页，能再传
    await settle(page);
    await startUpload(t, page, ["e.txt", "f.txt"]);
    await page.click("#titlebar .tb-close");
    await waitDlg(page, "文件正在上传");
    await page.click('#dialogs [data-key="leave"]');
    await t.until(async () => (await page.evaluate(() => window.__host.slice())).includes("hostWinClose"), "交给宿主关");
    await closeAsk(2);
    await waitDlg(page, "有 2 台服务器正在运行");
    t.eq(await page.locator("#dialogs .k-mask:not(.is-leave)").count(), 1, "只有关窗确认，不再问上传");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="cancel"]');
    await noDlg(page);
    await t.until(async () => (await names(page)).includes("e.txt"), "传完的那个在列表里");
    t.eq([(await names(page)).includes("f.txt"), lastUpload(t).cut], [false, true], "没传完的不留");
    await host();

    // 又有没保存的修改、又在上传：两个框一个接一个，都算这次关窗的；都答完了关窗口，上传断掉
    await settle(page);
    await startUpload(t, page, ["c.txt", "d.txt"]);
    await page.click(`${row("eula.txt")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await page.fill(".px-ed", "eula=true\n# 改了\n");
    await page.waitForSelector(".k-sbar.is-dirty");
    await closeAsk(0);
    await waitDlg(page, "有未保存的修改");
    await page.click('#dialogs [data-key="discard"]');
    await waitDlg(page, "文件正在上传");
    t.eq(await page.evaluate(() => [...document.querySelectorAll("#dialogs .k-mask")].every(m => m.classList.contains("is-window"))), true, "两个框都是窗口本身的事");
    t.eq(await host(), ["hostCloseAck", "hostCloseAck"], "两个框弹出来时都回了");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="leave"]');
    await t.until(async () => (await page.evaluate(() => window.__host.slice())).includes("hostWinQuit"), "没有服务器开着：直接退出");
    await t.until(() => lastUpload(t).names[0] === "c.txt", "这一次上传有了结果");
    t.eq([lastUpload(t).names, lastUpload(t).cut], [["c.txt"], true], "上传断了，传完的那个留下");
  },

  "正在上传时告诉宿主，传完、失败、取消、离开以后告诉它没有了；每次加载页面先报一次没有": async t => {
    t.allowStatus(507); // 故意让它传不成的那一次
    const page = await openFiles(t, FORGE, { host: true });
    const held = () => page.evaluate(() => window.__held.splice(0));
    t.eq(await held(), [false], "页面一加载就报没有");
    const done = async what => { await t.until(async () => (await page.evaluate(() => window.__held.length)) === 2, `${what}：报了两次`); t.eq(await held(), [true, false], what); };
    await startUpload(t, page, ["a.txt", "b.txt"]);
    t.eq(await page.evaluate(() => window.__held), [true], "开始传：报有（只说有没有，不带别的）");
    await t.state({ files: { uploadHold: 0 } });
    await done("传完");
    await settle(page);
    await startUpload(t, page, ["c.txt", "d.txt"]);
    await t.state({ files: { uploadErr: "磁盘空间不足", uploadHold: 0 } });
    await done("没传成");
    await settle(page);
    await startUpload(t, page, ["e.txt", "f.txt"]);
    await page.click('.fm-foot [aria-label="取消上传"]');
    await done("取消");
    await t.until(async () => (await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold") || "") === "", "又能传了");
    await settle(page);
    await startUpload(t, page, ["g.txt", "h.txt"]);
    await goTabBtn(page, "console");
    await waitDlg(page, "文件正在上传");
    t.eq(await page.evaluate(() => window.__held), [true], "问着的时候还算有");
    await page.click('#dialogs [data-key="leave"]');
    await onTab(page, "console");
    await done("离开");
    await page.reload();
    await page.waitForSelector("#pages > .pg");
    t.eq(await held(), [false], "重新加载：先报没有");
  },

  "从托盘选了「全部停止并退出」：正在上传先问；继续上传就不退，选离开直接停服退出、不再问关窗；问着的时候改从托盘退、问着时传完了也一样": async t => {
    const page = await openFiles(t, FORGE, { host: true });
    const host = () => page.evaluate(() => window.__host.splice(0));
    const ask = o => page.evaluate(x => { window.__mdCloseAsk({ tray: true, running: 2, ...x }); }, o);
    const quit = async what => {
      await t.until(async () => (await page.evaluate(() => window.__host.slice())).includes("hostWinQuit"), `${what}：退出`);
      await noDlg(page);
      t.eq((await host()).filter(x => x !== "hostCloseAck"), ["hostWinQuit"], `${what}：直接退出，没有别的框`);
    };
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await host();
    await ask({ quit: true });
    await waitDlg(page, "文件正在上传");
    t.eq(await host(), ["hostCloseAck"], "框弹出来就回");
    await ask({ quit: true });
    t.eq([await host(), await page.locator("#dialogs .k-dlg").count()], [["hostCloseAck"], 1], "又点一次：照样回，不叠框");
    await page.click('#dialogs [data-key="stay"]');
    await noDlg(page);
    t.eq([await host(), uploading(t)], [[], true], "继续上传：不退出");
    await ask({ quit: true });
    await waitDlg(page, "文件正在上传");
    await host();
    await page.click('#dialogs [data-key="leave"]');
    await quit("选离开");
    await t.until(() => (lastUpload(t) || {}).cut === true, "上传断了");

    // 先是关窗口问出来的框，开着时又从托盘选了退出：照后一次的意思，不再问服务器停不停
    await t.until(async () => (await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold") || "") === "", "又能传了");
    await settle(page);
    await startUpload(t, page, ["c.txt", "d.txt"]);
    await ask({});
    await waitDlg(page, "文件正在上传");
    await ask({ quit: true });
    await ask({}); // 再按一次关窗，不会把托盘那次的意思冲掉
    t.eq(await page.locator("#dialogs .k-dlg").count(), 1, "还是一个框");
    await host();
    await page.click('#dialogs [data-key="leave"]');
    await quit("关窗的框开着时改从托盘退");

    // 问着的时候传完了：接着退出
    await t.until(async () => (await page.getAttribute('.fm-acts [aria-label="上传…"]', "data-hold") || "") === "", "又能传了");
    await settle(page);
    await startUpload(t, page, ["e.txt", "f.txt"]);
    await ask({ quit: true });
    await waitDlg(page, "文件正在上传");
    await host();
    await t.state({ files: { uploadHold: 0 } });
    await quit("问着时传完了");
    t.eq([lastUpload(t).names, lastUpload(t).cut], [["e.txt", "f.txt"], undefined], "都传完了，没断过");
  },

  "换标签、标题栏的 × 已经把确认框问出来了，宿主又来问关窗：框开着就回一声，答完接着走这次关窗；页面上别的框不算": async t => {
    const page = await openFiles(t, FORGE, { host: true });
    const host = () => page.evaluate(() => window.__host.splice(0));
    const closeAsk = running => page.evaluate(r => { window.__mdCloseAsk({ tray: true, running: r }); }, running);
    await startUpload(t, page, ["a.txt", "b.txt"]);
    await host();

    // 换标签问出来的框
    await goTabBtn(page, "console");
    await waitDlg(page, "文件正在上传");
    await closeAsk(1);
    t.eq([await host(), await page.locator("#dialogs .k-dlg").count()], [["hostCloseAck"], 1], "换标签的框开着：认它、回一声，不叠框");
    await page.click('#dialogs [data-key="stay"]');
    await noDlg(page);
    await page.waitForTimeout(150);
    t.eq([await host(), await dlgTitle(page), uploading(t)], [[], "", true], "继续上传：换标签和关窗口都到此为止");
    await onTab(page, "files");

    // 标题栏 × 问出来的框；选离开：× 自己接着关，宿主那次也接着往下走
    await page.click("#titlebar .tb-close");
    await waitDlg(page, "文件正在上传");
    await closeAsk(1);
    t.eq(await host(), ["hostCloseAck"], "× 的框开着：认它、回一声");
    await page.click('#dialogs [data-key="leave"]');
    await waitDlg(page, "有 1 台服务器正在运行");
    t.eq((await host()).sort(), ["hostCloseAck", "hostWinClose"], "接着是关窗确认，也回了一声");
    await page.click('#dialogs .k-mask:not(.is-leave) [data-key="cancel"]');
    await noDlg(page);
    await t.until(() => lastUpload(t).cut === true, "上传断了");

    // 页面上开着别的框（删除确认）：不是问离开的，不能当成关窗的回应
    await settle(page);
    await menuOf(page, "a.txt");
    await menuItem(page, "删除").click();
    await waitDlg(page, "删除");
    await host();
    await closeAsk(0);
    await t.until(async () => (await page.evaluate(() => window.__host.slice())).includes("hostWinQuit"), "没有要问的：直接退出");
    t.eq(await host(), ["hostWinQuit"], "删除确认不算，没有回执");
  },

  "浏览器里关标签页、刷新：正在上传时用浏览器自带的离开确认兜底，传完了不拦": async t => {
    const page = await openFiles(t, FORGE);
    const seen = [];
    page.on("dialog", d => { seen.push(d.type()); d.dismiss(); });
    await startUpload(t, page, ["a.txt"]);
    await page.close({ runBeforeUnload: true });
    await t.until(() => seen.length === 1, "关标签页时拦了");
    await page.evaluate(() => { window.__same = true; location.reload(); });
    await t.until(() => seen.length === 2, "刷新时拦了");
    t.eq([seen, await page.evaluate(() => window.__same), uploading(t)], [["beforeunload", "beforeunload"], true, true], "选了留下：页面还在，还在传");
    await t.state({ files: { uploadHold: 0 } });
    await t.until(async () => (await foot(page)).includes("已上传 1 个文件"), "传完了");
    const closed = page.waitForEvent("close");
    await page.close({ runBeforeUnload: true });
    await closed;
    t.eq(seen.length, 2, "传完以后关标签页不拦");
  },
};
