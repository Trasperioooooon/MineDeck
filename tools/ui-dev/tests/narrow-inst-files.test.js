// 窄屏（手机）下「插件 / 模组」和「文件」两页的排法与要紧操作。
// 排版用 tests/narrow.js 的 openNarrow + checkPage 量（PHONES 两种手机都量，checkPage 连滚到底一起量）；
// 要紧的操作用 page.tap 点、用 audit 量样子。仿真后端怎么摆见 inst-addons.test.js / inst-files.test.js。
// 手机上来的一律是局域网设备（openNarrow 默认非本机），「文件」页要先在仿真后端开 lanRead/lanWrite 两个权限。
"use strict";

const { PHONES, SMALL, openNarrow, audit, checkPage } = require("./narrow");

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const FORGE = "机械动力整合包"; // Forge，已停止
const PAPER = "生存服 · 朋友"; // Paper，运行中

const showBad = bad => bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n");
const row = name => `.fm-row[data-n="${name}"]`;
const names = page => page.evaluate(() => [...document.querySelectorAll(".fm-list .fm-row[data-n]:not(.is-gone)")].map(r => r.dataset.n));
const settle = page => page.waitForTimeout(400); // 等整栏换完（换文件夹、换视图的动效）
const waitDlgGone = page => page.waitForSelector("#dialogs .k-mask", { state: "detached" });
const scrollPageEnd = page => page.evaluate(() => { const pg = document.querySelector("#pages > .pg:not([inert])"); pg.scrollTop = pg.scrollHeight; });

// 已安装列表：名字有长有短、可更新、缺前置、停用、没识别出来的，把行撑到各种样子
const MANY_ADDONS = [
  { file: "create-0.5.1.jar", id: "create", name: "Create", version: "0.5.1", recognized: true, projectId: "create", projectUrl: "https://modrinth.com/mod/create",
    update: { from: "0.5.1", to: "0.5.2", versionId: "v1", fileName: "create-0.5.2.jar", url: "https://cdn.modrinth.com/a.jar", sha1: "1111111111111111111111111111111111111111", size: 1000 } },
  { file: "jei-1.20.1-15.2.0.27.jar", id: "jei", name: "Just Enough Items (JEI)", version: "15.2.0.27", recognized: true, projectId: "jei", projectUrl: "https://modrinth.com/mod/jei" },
  { file: "sophisticatedbackpacks-1.0.jar", id: "sophisticatedbackpacks", name: "Sophisticated Backpacks", version: "1.0.0", recognized: true, projectId: "sophbp",
    needs: ["create-0.5.1.jar"], missingDeps: ["Curios", "kotlinforforge"], missingSlugs: { Curios: "curios" },
    update: { from: "1.0.0", to: "1.2.0", versionId: "v2", fileName: "sophisticatedbackpacks-1.2.jar", url: "https://cdn.modrinth.com/b.jar", sha1: "2222222222222222222222222222222222222222", size: 2000 } },
  { file: "journeymap-1.0.jar.disabled", id: "journeymap", name: "JourneyMap", version: "1.0.0", disabled: true, recognized: true, projectId: "jmap" },
  { file: "some-very-long-mod-file-name-that-keeps-going-and-going-1.20.1-forge-47.3.0.jar", id: "", name: "", version: "", recognized: false },
  { file: "ftb-ultimine-1.0.jar", id: "ftbultimine", name: "FTB Ultimine", version: "1.0.0", recognized: true, projectId: "ftb-ultimine", projectUrl: "https://modrinth.com/mod/ftb-ultimine" },
  { file: "cloth-config-11.0.jar", id: "clothconfig", name: "Cloth Config API", version: "11.0.0", recognized: true, projectId: "cloth-config" },
  { file: "architectury-9.2.14.jar", id: "architectury", name: "Architectury API", version: "9.2.14", recognized: true, projectId: "architectury" },
];

module.exports = {
  "插件页：两种手机上排得下（已安装多条；换到「添加」后也量一遍）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(FORGE, "addons"), {
        viewport: v,
        state: {
          stage4: { active: true, addons: { [FORGE]: MANY_ADDONS } },
          // 顶部提示条（整合包没装上文件）+ 待装清单顶部的草稿提示块，也一并量进去了
          instPending: { [FORGE]: { pending: [{ id: "p1", path: "mods/x.jar", reason: "nohash", options: ["skip", "local"] }], skipped: [] } },
          modCart: { draftInst: FORGE, draft: [{ projectId: "spark", slug: "spark", title: "spark", kind: "mod" }] },
        },
      });
      await page.waitForSelector(".ad-row");
      await page.waitForSelector(".ad-allup-btn"); // 等后台查更新回来：可更新标签、全部更新键都出了
      await page.waitForSelector(".ad-notice-row");
      await page.waitForSelector(".ad-draft-box");
      await checkPage(t, page, "插件页·已安装");

      // 换到「添加」：搜索框、分类片、卡片、待装清单另一个样子，再量一遍。
      // 先切「魔法」分类（只有十来条，不再触发往下滚取下一批），免得 checkPage 滚到底时
      // 正撞上新卡片的错峰入场动画（新版 audit 会把动画中途全透明的卡片报成「藏着」）
      await page.tap(".mc-browse .k-seg button:nth-of-type(2)");
      await page.waitForSelector(".mc-card:not(.is-skel)");
      await page.tap('.mc-chip[data-cat="magic"]');
      await t.until(async () => (await page.locator(".mc-card[data-pid]").count()) > 0
        && (await page.locator(".mc-card.is-skel").count()) === 0, "切到魔法分类的卡片");
      await settle(page);
      await checkPage(t, page, "插件页·添加");
    }
  },

  "插件页（其他核心）：单栏只有已安装列表，也排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl("混合端自建服", "addons"), {
        viewport: v,
        state: {
          instances: [
            { name: "混合端自建服", core: "other", kind: "game", mc: "1.20.1", status: "stopped", port: 25565, xmxMb: 4096, javaMajor: 17, dir: "D:\\MineDeck\\servers\\other-1" },
          ],
        },
      });
      await page.waitForSelector(".ad-other-col .ad-row");
      await checkPage(t, page, "插件页·其他核心");
    }
  },

  "插件页：窄屏里换到「添加」、搜一个、加进清单，往下滚自动取下一批": async t => {
    const page = await openNarrow(t, instUrl(FORGE, "addons"), {
      state: { stage4: { active: true, addons: { [FORGE]: MANY_ADDONS } } },
    });
    await page.waitForSelector(".ad-row");
    await page.tap(".mc-browse .k-seg button:nth-of-type(2)");
    await page.waitForSelector(".mc-card:not(.is-skel)");

    // 搜一个（hot-mod-010 不在已安装里）：边打边搜，只剩一张卡
    await page.fill(".mc-findin input", "hot-mod-010");
    await page.waitForSelector('.mc-card[data-pid="hot010"]');
    await t.until(async () => (await page.locator(".mc-card[data-pid]").count()) === 1, "搜索只剩一张卡");
    await page.waitForTimeout(350); // 等换批的入场动画结束（新版 audit 查「全透明但能点」）
    let bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "搜索结果排得下：\n" + showBad(bad));

    // 点卡片加进待装清单：清单多一行，「全部安装」带上数量
    await page.tap('.mc-card[data-pid="hot010"]');
    await page.waitForSelector('.mc-crow[data-rk="mr:hot010"]');
    await t.until(async () => (await page.textContent(".mc-install-btn")).includes("全部安装 · 1"), "待装清单计数更新");
    await settle(page); // 等清单行的入场动画结束
    bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "加进清单以后排得下：\n" + showBad(bad));

    // 清空搜索回到热门清单：第一批一屏，往下滚到清单底边自动取下一批
    await page.fill(".mc-findin input", "");
    await t.until(async () => (await page.locator(".mc-card[data-pid]").count()) >= 15, "回到热门清单第一批");
    const firstBatch = await page.locator(".mc-card[data-pid]").count();
    await scrollPageEnd(page);
    await t.until(async () => (await page.locator(".mc-card[data-pid]").count()) > firstBatch, "往下滚自动取了下一批", 5000);
    await page.waitForTimeout(600); // 等错峰入场动画全部结束（最晚一张 9×22ms 延迟 + 220ms）
    bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "取了下一批以后排得下：\n" + showBad(bad));
  },

  "文件页：两种手机上排得下（局域网开着权限，列表多条）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(FORGE, "files"), {
        viewport: v,
        state: { files: { lanRead: true, lanWrite: true } },
      });
      await page.waitForSelector(".fm-list .fm-row[data-n]");
      await settle(page);
      await checkPage(t, page, "文件页·列表");
    }
  },

  "文件页：窄屏里进文件夹再回来、选中后下载和删除、打开文本文件改一个字保存": async t => {
    const page = await openNarrow(t, instUrl(FORGE, "files"), {
      state: { files: { lanRead: true, lanWrite: true } },
    });
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await settle(page);

    // 点进一个文件夹再回来：路径多一段，回来路径恢复
    await page.tap(`${row("config")} .fm-nm`);
    await t.until(async () => (await page.textContent(".fm-crumb")).includes("config"), "进到 config");
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await settle(page);
    let bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "文件夹里面排得下：\n" + showBad(bad));
    await page.tap(".fm-crumb .fm-cs.is-root");
    await t.until(async () => (await names(page)).includes("config"), "点路径回到最上面");
    await settle(page);

    // 右键菜单手机上打不开，但每行的「···」开同一张菜单：点开量一量，里面的操作手机上都做得到
    await page.tap(`${row("eula.txt")} .fm-more`);
    await page.waitForSelector(".k-menu");
    await page.waitForTimeout(350); // 等菜单的入场动画结束
    const menuText = await page.textContent(".k-menu");
    for (const label of ["打开", "下载", "重命名", "复制到", "移动到", "压缩为 zip", "删除"]) {
      t.ok(menuText.includes(label), `「···」菜单里有「${label}」`);
    }
    bad = await audit(page, { root: ".k-menu" });
    t.ok(!bad.length, "行菜单排得下：\n" + showBad(bad));
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator(".k-menu:not(.is-leave)").count()) === 0, "菜单收起");

    // 选中一个文件：右边换成「已选 N 项」和批量的键，下载、删除都点得到
    await page.tap(`${row("ops.json")} .fm-tm`);
    await page.waitForSelector(".fm-seln");
    t.eq(await page.textContent(".fm-seln"), "已选 1 项", "已选 1 项");
    await settle(page); // 等右边换键的动画结束
    bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "选中以后排得下：\n" + showBad(bad));
    const [dl] = await Promise.all([
      page.waitForEvent("download"),
      page.tap('.fm-acts [aria-label="下载"]'),
    ]);
    t.ok(dl.url().includes("path=ops.json"), "局域网直接下载选中的文件");
    await page.tap('.fm-acts [aria-label="删除"]');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.waitForTimeout(350); // 等确认框的入场动画结束
    bad = await audit(page, { root: "#dialogs .k-dlg" });
    t.ok(!bad.length, "删除确认框排得下：\n" + showBad(bad));
    await page.tap('#dialogs .k-dlg .k-btn-dgr:has-text("删除")');
    await t.until(async () => !(await names(page)).includes("ops.json"), "删掉了");
    await waitDlgGone(page);

    // 打开一个文本文件，改一个字并保存
    await page.tap(`${row("eula.txt")} .fm-nm`);
    await page.waitForSelector(".fm-ed .px-ed");
    await settle(page);
    bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "编辑区排得下：\n" + showBad(bad));
    const orig = await page.inputValue(".px-ed");
    const edited = orig.replace("eula=true", "eula=false");
    t.ok(edited !== orig, "eula.txt 里有能改的那一处");
    await page.fill(".px-ed", edited);
    await page.waitForSelector(".k-sbar.is-dirty");
    await page.tap(".k-sbar-save");
    await t.until(() => t.mock.state.files.last && t.mock.state.files.last.op === "write", "存了");
    t.ok(t.mock.state.files.last.body.content.includes("eula=false"), "改的那一处存进去了");
    await page.tap('.fm-acts [aria-label="关闭文件"]');
    await t.until(async () => (await names(page)).includes("eula.txt"), "关掉回到列表");

    // 最近删除：刚删的那一批在里面，恢复、彻底删除两颗键排得下
    await page.tap('.fm-acts [aria-label="最近删除"]');
    await page.waitForSelector(".fm-tr");
    await settle(page);
    bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "最近删除排得下：\n" + showBad(bad));
    t.ok((await page.textContent(".fm-tr")).includes("ops.json"), "最近删除里是刚删的那一批");
  },

  "文件页：手机上正在上传时换标签，确认框排得下、点得到；选「继续上传」留下，选「离开」就走": async t => {
    const page = await openNarrow(t, instUrl(FORGE, "files"), {
      state: { files: { lanRead: true, lanWrite: true, uploadHold: 1 } },
    });
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await settle(page);
    await page.setInputFiles(".fm > input[type=file]:not([webkitdirectory])", [{ name: "a.txt", mimeType: "text/plain", buffer: Buffer.from("a") }]);
    await page.waitForSelector("#dialogs .k-dlg");
    await page.tap('#dialogs [data-key="ok"]');
    await t.until(() => !!t.mock.state.files.uploadGo, "上传停在半路");
    const ask = async () => {
      await page.tap('.in-snav .in-tab[data-tab="console"]');
      await page.waitForFunction(() => (document.querySelector("#dialogs .k-mask:not(.is-leave) .k-dlg-title") || {}).textContent === "文件正在上传");
      await page.waitForTimeout(350); // 等确认框的入场动画结束
    };
    await ask();
    const bad = await audit(page, { root: "#dialogs .k-dlg" });
    t.ok(!bad.length, "确认框排得下：\n" + showBad(bad));
    await page.tap('#dialogs [data-key="stay"]');
    await page.waitForFunction(() => !document.querySelector("#dialogs .k-dlg"));
    t.ok(t.mock.state.files.uploadGo && (await page.textContent(".fm-foot")).includes("正在上传"), "留下：还在传");
    await ask();
    await page.tap('#dialogs [data-key="leave"]');
    await page.waitForSelector('.in-snav .in-tab.is-on[data-tab="console"]');
    await t.until(() => (t.mock.state.files.uploads.slice(-1)[0] || {}).cut === true, "离开：上传断了");
  },

  "文件页：空文件夹和筛选找不到的样子也排得下": async t => {
    const page = await openNarrow(t, instUrl(PAPER, "files"), {
      state: { files: { lanRead: true, lanWrite: true } },
    });
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await settle(page);
    // 空文件夹：world/datapacks 是空的
    await page.tap(`${row("world")} .fm-nm`);
    await page.waitForSelector(`${row("datapacks")}`);
    await settle(page);
    await page.tap(`${row("datapacks")} .fm-nm`);
    await page.waitForSelector('.fm-col .k-state-t1:has-text("文件夹为空")');
    await settle(page);
    let bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "空文件夹排得下：\n" + showBad(bad));
    // 筛选找不到：末尾一句
    await page.tap(".fm-crumb .fm-cs.is-root");
    await t.until(async () => (await names(page)).includes("world"), "回到最上面");
    await settle(page);
    await page.fill(".fm-q input", "zzz-none");
    await t.until(async () => (await page.textContent(".fm-list")).includes("未找到名称包含「zzz-none」的项"), "没找到说一句");
    bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "筛选找不到排得下：\n" + showBad(bad));
  },

  "文件页：320 窄屏上列表和选中后的那排键也排得下": async t => {
    const page = await openNarrow(t, instUrl(FORGE, "files"), {
      viewport: SMALL,
      state: { files: { lanRead: true, lanWrite: true } },
    });
    await page.waitForSelector(".fm-list .fm-row[data-n]");
    await settle(page);
    await checkPage(t, page, "文件页·320");
    // 选中两项：那排键最多（已选 N 项 + 下载/复制/移动/压缩/删除/取消），最容易挤
    await page.tap(`${row("ops.json")} .fm-tm`);
    await page.tap(`${row("whitelist.json")} .fm-tm`);
    await page.waitForSelector(".fm-seln");
    t.eq(await page.textContent(".fm-seln"), "已选 2 项", "已选 2 项");
    await settle(page);
    const bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "320 上选中以后排得下：\n" + showBad(bad));
  },

  "添加模组：换分类没取到时，报错底下不再接着加载旧列表的下一页（窄屏里列表跟着整页滚，到底就取）": async t => {
    t.allowErrors = true;
    const page = await openNarrow(t, instUrl(FORGE, "addons"), { state: { stage4: { active: true }, modCart: {} } });
    await page.waitForSelector(".ad-row");
    await page.tap(".mc-browse .k-seg button:nth-of-type(2)");
    await page.waitForSelector(".mc-card[data-pid]");
    await settle(page);
    const mc = t.mock.state.modcart;
    mc.searchFail = "Modrinth 这边挂了";
    mc.searches.length = 0;
    await page.tap('.mc-chip[data-cat="optimization"]');
    await page.waitForSelector(".mc-grid-msg .k-state");
    await page.waitForTimeout(600);
    t.eq(mc.searches.map(s => s.category), ["optimization"], "只取过一次");
    t.eq(await page.evaluate(() => [...document.querySelector(".mc-grid").children].map(e => e.className)), ["mc-grid-msg"], "只有报错，底下没有别的");
  },

  "两页出错的样子也排得下（搜索失败、文件夹读不出来）": async t => {
    t.allowErrors = true; // 502 和 404 在控制台各记一条，是这条用例故意摆出来的
    // 插件页「添加」搜索失败：卡片区换成出错状态带重试
    {
      const page = await openNarrow(t, instUrl(FORGE, "addons"), {
        state: { stage4: { active: true }, modCart: { searchFail: "Modrinth 这边挂了" } },
      });
      await page.waitForSelector(".ad-row");
      await page.tap(".mc-browse .k-seg button:nth-of-type(2)");
      await page.waitForSelector(".mc-grid-msg .k-state");
      await settle(page);
      const bad = await audit(page, { root: ".in-cp" });
      t.ok(!bad.length, "插件页搜索出错排得下：\n" + showBad(bad));
      t.ok((await page.textContent(".mc-grid-msg")).includes("重试"), "出错状态带重试键");
    }
    // 文件页文件夹读不出来：出错状态带重试
    {
      const page = await openNarrow(t, instUrl(FORGE, "files"), {
        state: { files: { lanRead: true, lanWrite: true } },
      });
      await page.waitForSelector(".fm-list .fm-row[data-n]");
      await settle(page);
      t.mock.state.files.trees[FORGE] = t.mock.state.files.trees[FORGE].filter(x => x.n !== "config"); // 别处把文件夹删了
      await page.tap(`${row("config")} .fm-nm`);
      await page.waitForSelector('.fm-list .k-state-t1:has-text("无法读取这个文件夹")');
      await settle(page);
      const bad = await audit(page, { root: ".in-cp" });
      t.ok(!bad.length, "文件页读不出排得下：\n" + showBad(bad));
      t.ok((await page.textContent(".fm-list .k-state")).includes("重试"), "出错状态带重试键");
    }
  },

  "窄屏·插件页：版本号很长、没认出来的插件名字就是长文件名，都折行显示全": async t => {
    const from = "2.6.22+1.20.1-forge-build.4781", to = "2.6.31+1.20.1-forge-build.5102-beta";
    const file = "some-private-integration-library-for-create-1.20.1-forge-0.5.1.f-all.jar";
    const page = await openNarrow(t, instUrl(FORGE, "addons"), {
      state: { stage4: { active: true, addons: { [FORGE]: [
        { file: "voicechat-forge.jar", name: "Simple Voice Chat", version: from, projectId: "vc", update: { from, to }, missingDeps: ["architectury_api_extended"] },
        { file, name: file },
      ] } } },
    });
    await page.waitForSelector(".ad-row .ad-tag.is-acc");
    const cut = await page.$$eval(".ad-tag, .ad-name", els => els.filter(el => el.scrollWidth > el.clientWidth + 1 || el.getBoundingClientRect().right > innerWidth).map(el => el.textContent));
    t.eq(cut, [], "都显示全");
    t.eq(await audit(page, { root: ".ad-page" }), [], "排得下");
  },

  "窄屏·文件页：进几百个文件的文件夹，只有屏幕上那几行淡进来，后面的不会排着队透明好几秒": async t => {
    const page = await openNarrow(t, instUrl(FORGE, "files"), { state: { files: { lanRead: true, lanWrite: true } } });
    await page.waitForSelector(row("mods"));
    const mods = t.mock.state.files.trees[FORGE].find(x => x.n === "mods");
    for (let n = 0; n < 220; n++) mods.c.push({ n: `extra-${String(n).padStart(3, "0")}.jar`, size: 1000 + n });
    await page.tap(`${row("mods")} .fm-nm`);
    await page.waitForSelector(row("extra-150.jar"), { state: "attached" });
    await page.waitForTimeout(30);
    const n = await page.$$eval(".fm-list .fm-row", els => els.filter(el => el.getAnimations().length).length);
    t.ok(n <= 30, `带着动画的行只有屏幕上那几行：${n}`);
  },
};
