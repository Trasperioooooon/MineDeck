// 服务器详情页 →「文件」（2026-12-16）。仿真后端的文件树和规矩见 server.js 末尾「文件管理」那一段。
"use strict";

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
async function openFiles(t, name, o) {
  const page = await t.open(instUrl(name, "files"), o);
  await page.waitForSelector(".fm-list .fm-row[data-n]");
  await settle(page);
  return page;
}
const settle = page => page.waitForTimeout(400); // 等整栏换完（换文件夹、换视图的动效）
// 打开一行的「···」菜单：先把那一行滚进来（Playwright 自己滚列表时发的 scroll 会把刚打开的菜单收掉）
async function menuOf(page, name) {
  await page.locator(row(name)).scrollIntoViewIfNeeded();
  await page.waitForTimeout(120);
  await page.hover(row(name));
  await page.click(`${row(name)} .fm-more`);
  await page.waitForSelector(".k-menu");
  await page.waitForTimeout(150);
}
const menuItem = (page, label) => page.locator(`.k-menu .k-menu-it:has(.k-menu-lbl:text-is("${label}"))`);
async function waitDlg(page, text) {
  await page.waitForSelector("#dialogs .k-dlg");
  if (text) await page.waitForFunction(s => document.querySelector("#dialogs .k-dlg").textContent.includes(s), text);
}

module.exports = {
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
};
