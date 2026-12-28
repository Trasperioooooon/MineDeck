// 阶段 3 四条导入流程（#/import/modpack | map | transfer | adopt）界面测试：
// 覆盖：
// 1. 路由与旧地址别名（/import -> /import/modpack、/import/world -> /import/map、/create/*）与 1280×800 无竖向滚动条；
// 2. 导入整合包（.mrpack 上传 + 替换时 discard + CurseForge 缺 Key 提醒 + A6 现成服务端 zip 置灰允许飞行与正版验证 + 提交建服进任务页）；
// 3. 导入地图存档（B3-11 启动器存档列表含 locked/newer/broken 置灰 + 添加/移除自定义目录 + B3-12 禁用旧版本与升级确认开关拦下一步 + level.dat 预填 + worldPlan/worldAck 建服）；
// 4. 导入交接包（仅 2 步 + B3-13 扩展清单与简介展示 + 条件 EULA 显示/隐藏 + Java 选择器 + 提交）；
// 5. 接管本地服（仅 2 步 + A4 无拖放 + A3 MCSManager 名称识别 + B3-17「识别有误？更改」与 B3-16 other 核心 + B3-14/B3-15 默认复制与空间不足自动退回原位接管 + 4 步复制任务）。
"use strict";

// 2×1 最小合法 PNG，供封面图标裁剪与保留回归测试使用
const PNG_2X1_B64 = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAYAAAD0In+KAAAAEklEQVR4nGP4z8DwHwyYGBgAAAcBAQFXb5nAAAAAAElFTkSuQmCC";

module.exports = {
  "仿真一步导入整合包：仅本机和无界面远程管理员可用，仅本机接收路径": async t => {
    for (const [local, headless, status] of [[false, false, 403], [false, true, 200], [true, false, 200]]) {
      await t.state({ local, headless, platform: headless ? "linux" : "windows" });
      const body = new FormData();
      body.set("file", new Blob(["PK"]), "example.mrpack");
      body.set("name", "测试整合包");
      body.set("port", "25744");
      body.set("root", "servers");
      body.set("localSource", "imports");
      const r = await fetch(t.url("/api/import/modpack"), { method: "POST", headers: { "X-Token": "mock" }, body });
      t.eq(r.status, status, "按来源判断是否允许导入");
      const j = await r.json();
      if (status === 403) {
        t.eq(j, { ok: false, error: "「导入整合包」仅支持在本机操作" }, "同操作目录的拒绝提示");
        t.ok(!t.mock.state.lastImport, "拒绝时不记录任务参数");
      } else {
        t.ok(j.ok && j.data.taskId, "允许时返回任务编号");
        const fields = t.mock.state.lastImport;
        t.eq([fields.name, fields.root, fields.localSource], ["测试整合包", local ? "servers" : undefined, local ? "imports" : undefined], "远程管理员不使用本机路径字段");
      }
    }
  },

  "Linux：接管页不出选文件夹的大块和「浏览文件夹」，路径框照样能填；存放路径只显示、点了不弹选择框，底下说放在数据目录里（Windows 照旧）": async t => {
    let picks = 0;
    const countPicks = async ctx => {
      ctx.on("request", r => { if (new URL(r.url()).pathname === "/api/pickdir") picks++; });
    };
    const browse = '.imp-prow button[aria-label="浏览文件夹"]';

    let page = await t.open("#/import/adopt");
    await page.waitForSelector("#imp-adopt-path");
    t.eq(await page.locator("#imp-adopt-pick").count(), 1, "Windows 上有选文件夹的大块");
    t.eq(await page.locator(browse).count(), 1, "Windows 上路径框右边有「浏览文件夹」");

    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    page = await t.open("#/import/adopt", { setup: countPicks });
    await page.waitForSelector("#imp-adopt-path");
    t.eq(await page.locator(".imp-zone").count(), 0, "Linux 上不出选文件夹的大块");
    t.eq(await page.locator(browse).count(), 0, "Linux 上不出「浏览文件夹」");
    t.eq(await page.$eval("#imp-adopt-path", el => el.disabled), false, "路径框照样能填");
    t.ok((await page.textContent("#imp-adopt-linux-hint")).includes("/var/lib/minedeck/imports/MyServer"), "路径框底下说填什么（不留一大块空白）");
    t.eq(await page.locator("#imp-adopt-linux-hint").count(), 1, "Linux 本机打开时有这句");

    await page.fill("#imp-adopt-path", "/var/lib/minedeck/imports/realsrv");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector("#imp-adopt-place");
    t.eq(await page.$eval("#imp-adopt-place .k-seg-opt.is-on", el => el.dataset.value), "copy", "默认复制接管");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-adopt-root");
    t.ok(await page.$eval("#imp-adopt-root", el => el.classList.contains("is-ro")), "Linux 上存放路径只显示");
    t.eq(await page.textContent(".s3-g-path .s3-fld-note"), "Linux 版的服务器放在数据目录里", "存放路径底下说为什么点不了");
    t.ok((await page.getAttribute("#imp-adopt-root", "data-tip")).includes("Linux 版的服务器放在数据目录里"), "悬停里也说");
    await page.click("#imp-adopt-root");
    await t.until(() => page.evaluate(() => document.querySelector(".k-tip.is-on")?.textContent === "Linux 版的服务器放在数据目录里"),
      "点了在旁边弹出原因");
    t.eq(picks, 0, "Linux 上一次也不调 /api/pickdir");
  },

  "旧地址别名跳转与 1280×800 无竖向滚动条": async t => {
    const page = await t.open("#/import", { theme: "light" });
    await page.waitForFunction(() => location.hash === "#/import/modpack");
    await page.waitForSelector(".imp-dz");
    t.eq(await page.$$eval("#wnav .wnav-dot:not(.out)", els => els.length), 3, "导入整合包应为 3 步");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "导入整合包不应出现竖向滚动条");

    await page.evaluate(() => { location.hash = "#/import/world"; });
    await page.waitForFunction(() => location.hash === "#/import/map");
    await page.waitForSelector("#imp-map-launchers");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "导入地图不应出现竖向滚动条");

    await page.evaluate(() => { location.hash = "#/create/transfer"; });
    await page.waitForFunction(() => location.hash === "#/import/transfer");
    await page.waitForFunction(() => document.querySelector("#imp-q")?.textContent === "选择交接包以进行下一步");
    t.eq(await page.$$eval("#wnav .wnav-dot:not(.out)", els => els.length), 2, "导入交接包应为 2 步");

    await page.evaluate(() => { location.hash = "#/create/adopt"; });
    await page.waitForFunction(() => location.hash === "#/import/adopt");
    await page.waitForFunction(() => document.querySelector("#imp-q")?.textContent === "选择服务器文件夹以进行下一步");
    await page.waitForSelector("#imp-adopt-pick");
    t.eq(await page.$$eval("#wnav .wnav-dot:not(.out)", els => els.length), 2, "接管本地服应为 2 步");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "接管本地服不应出现竖向滚动条");
  },

  "导入整合包：上传识别、替换清理暂存、CF 缺 Key 提醒、A6 现成服务端置灰与提交建服": async t => {
    const page = await t.open("#/import/modpack");
    await page.waitForSelector(".imp-dz");

    // 1. 上传 CurseForge 整合包：展示 CF 缺 Key 提醒条
    await page.setInputFiles('input[type="file"]', {
      name: "create-cf-pack.zip",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04cf"),
    });
    await page.waitForSelector("#imp-cf-warn");
    const cfText = await page.textContent("#imp-cf-warn");
    t.ok(cfText.includes("CurseForge") && cfText.includes("API Key"), "CurseForge 缺 Key 时应显示提醒条");

    // 2. 点击重新选择：应触发 /api/import/modpack/discard 清理上次暂存
    await page.click('.imp-cov .k-btn-ico');
    await page.waitForSelector(".imp-dz");
    const stAfterDiscard = await t.state();
    t.ok(stAfterDiscard.stage3.modpackDiscards.length >= 1, "重新选择文件应调用 discard 清理服务端暂存");

    // 3. 上传现成服务端压缩包（含 server.properties，A6）
    await page.setInputFiles('input[type="file"]', {
      name: "ready-server.zip",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04srv"),
    });
    await page.waitForSelector(".imp-cov");
    t.ok((await page.textContent(".imp-cs")).includes("现成服务端"), "应识别为现成服务端压缩包");

    // Step 1 -> Step 2（配置服务器参数）：A6 允许飞行应置灰，eula 已在包内同意故不显示 EULA 条
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-mp-flight");
    t.ok(await page.$eval("#imp-mp-flight", el => el.classList.contains("is-off")), "A6：含 server.properties 时允许飞行应置灰");
    t.eq(await page.$("#imp-eula"), null, "现成服务端压缩包已含 eula.txt 时不应显示 EULA 条");

    // Step 2 -> Step 3（联机与访问）：A6 正版验证开关应禁用
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-wt-on .k-sw");
    t.eq(await page.$eval(".s3-wt-on .k-sw", el => el.getAttribute("aria-disabled")), "true", "A6：含 server.properties 时正版验证应置灰");

    // 点击「导入并创建」跳转到任务页
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-mp-"));
    await page.waitForSelector(".tk-step");
    const after = await t.state();
    t.ok(!!after.stage3.lastModpackCreate, "应向 /api/import/modpack/create 提交参数");
  },

  "导入整合包：客户端选存档后可修改并提交允许飞行和正版验证": async t => {
    const page = await t.open("#/import/modpack");
    await page.locator('.imp-srcp input[type="file"]').setInputFiles({
      name: "client-single.zip", mimeType: "application/zip", buffer: Buffer.from("PK"),
    });
    await page.locator(".tb-spopts .k-select").click();
    await page.getByRole("option", { name: "world" }).click();
    await page.click(".tb-nav .wbtn-next");
    await page.getByRole("button", { name: "跳过验证" }).click();
    await page.waitForSelector("#imp-mp-flight");
    t.eq(t.mock.state.toolbox.spLastBuild.options.world, "world", "应选中客户端存档");
    t.eq(await page.locator("#imp-mp-flight").getAttribute("data-tip"), null, "仅有世界名时不提示沿用包内设置");
    await page.click('#imp-mp-flight .k-seg-opt[data-value="0"]');
    t.eq(await page.locator("#imp-mp-flight .is-on").getAttribute("data-value"), "0", "允许飞行可以关闭");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    const online = page.locator(".s3-wt-on .k-sw");
    await online.click();
    t.eq(await online.getAttribute("aria-checked"), "true", "正版验证可以开启");
    await page.click("#wnav .wbtn-next");
    await t.until(() => !!t.mock.state.stage3.lastModpackCreate, "应提交建服请求");
    const body = t.mock.state.stage3.lastModpackCreate;
    t.eq(body.allowFlight, false, "应提交关闭飞行");
    t.eq(body.onlineMode, true, "应提交开启正版验证");
  },

  "导入整合包：只带启动脚本的服务端包（installCore）写明加载器导入时安装": async t => {
    const page = await t.open("#/import/modpack");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', {
      name: "QiQi-ServerPack.zip",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04spc"),
    });
    await page.waitForSelector(".imp-cov");
    const sub = await page.textContent(".imp-cs");
    t.ok(sub.includes("加载器导入时安装") && !sub.includes("现成服务端"), `副标题应写明加载器导入时安装：${sub}`);
    const first = await page.$eval(".imp-flist .imp-fitem", el => el.textContent);
    t.ok(first.includes("Forge 47.4.29") && first.includes("下载并安装"), `文件列表第一行应说明要装哪个加载器：${first}`);
    t.ok((await page.$$eval(".imp-flist .imp-fitem", els => els.map(el => el.textContent))).includes("variables.txt"), "压缩包内容照常列出");

    // 包里有 server.properties：允许飞行置灰；包里没有同意过的 eula.txt：要显示 EULA 条
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-mp-flight");
    t.ok(await page.$eval("#imp-mp-flight", el => el.classList.contains("is-off")), "含 server.properties 时允许飞行应置灰");
    t.ok(await page.$("#imp-eula"), "包里没有同意过的 eula.txt 时应显示 EULA 条");
  },

  "导入整合包：只带启动脚本的服务端包（installCore）Fabric 没写加载器版本时说装推荐版本": async t => {
    const page = await t.open("#/import/modpack");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', {
      name: "Fabric-ServerPack.zip",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04spc"),
    });
    await page.waitForSelector(".imp-cov");
    const first = await page.$eval(".imp-flist .imp-fitem", el => el.textContent);
    t.ok(first.includes("未附带 Fabric，") && first.includes("Minecraft 版本") && first.includes("推荐版本的 Fabric"),
      `没写加载器版本时应说按 Minecraft 版本装推荐版本的 Fabric：${first}`);
    t.ok(!first.includes("按包内声明的版本"), `不该说按包内声明的（加载器）版本：${first}`);
  },

  "导入整合包：只带启动脚本的服务端包（installCore）的任务标题带核心和版本，现成服务端不带（同 Go 后端）": async t => {
    await t.state({});
    const post = async (p, body) => {
      const r = await fetch(t.url(p), { method: "POST", headers: { "Content-Type": "application/json", "X-Token": "mock" }, body: JSON.stringify(body) });
      return (await r.json()).data;
    };
    const titleOf = async (file, name, port) => {
      const up = await post("/api/import/modpack/upload", { path: "D:\\packs\\" + file });
      const created = await post("/api/import/modpack/create", { uploadId: up.uploadId, name, xmxMb: 4096, port, eula: true });
      return (t.mock.state.taskList.find(x => x.id === created.taskId) || {}).title;
    };
    // 同 internal/inst/import_serverpack.go 的「导入服务端 %s（%s %s）」：任务页刷新以后封面条靠它认核心和版本
    t.eq(await titleOf("QiQi-ServerPack.zip", "七七服", 25601), "导入服务端 QiQi-ServerPack（forge 1.20.1）", "installCore 的任务标题应带核心和版本");
    // 同 internal/inst/import_server.go 的「导入服务端 %s」
    t.eq(await titleOf("ready-server.zip", "现成服", 25602), "导入服务端 ready-server", "现成服务端的任务标题照旧不带括号");
  },

  "导入地图存档：B3-11 启动器存档与增删目录、B3-12 版本筛选与升级确认开关、建服带 worldPlan": async t => {
    const page = await t.open("#/import/map");
    await page.waitForSelector("#imp-map-launchers");

    // 打开启动器存档列表（B3-11）
    await page.click("#imp-map-launchers");
    await page.waitForSelector("#imp-launcher-list .imp-svr");

    // 验证三种禁用态均置灰（locked / newer / broken）
    for (const reason of ["locked", "newer", "broken"]) {
      const dis = await page.$eval(`.imp-svr[data-disabled-reason="${reason}"]`, el => ({
        hasDis: el.classList.contains("is-dis"),
        aria: el.getAttribute("aria-disabled"),
      }));
      t.eq(dis, { hasDis: true, aria: "true" }, `启动器存档 ${reason} 应置灰不可选`);
    }

    // 添加自定义启动器文件夹（拦截 /api/pickdir）
    await page.route("**/api/pickdir", route => route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ ok: true, data: { path: "E:\\PCL2\\.minecraft" } }),
    }));
    await page.click("#imp-launcher-add");
    await page.waitForSelector('.imp-svr[data-save-folder="PCLAdventure"]');

    // 移除刚才添加的自定义目录
    await page.click('[data-remove-root="E:\\\\PCL2\\\\.minecraft"]');
    await page.waitForFunction(() => !document.querySelector('.imp-svr[data-save-folder="PCLAdventure"]'));

    // 点击一个可用存档（触发 /api/world/scan -> SkyCity 1.19.4）
    await page.click('.imp-svr[data-save-folder="Survival3"]');
    await page.waitForSelector(".imp-cov");
    t.ok((await page.textContent(".imp-cn")).includes("天空之城"), "扫描后应展示地图名称");

    // 进入第 2 步「选择核心以进行下一步」（B3-12）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-vrow.is-on");
    t.eq((await page.textContent("#imp-q")).trim(), "选择核心以进行下一步", "#11 地图导入第 1 步标题应对齐草图");

    // 验证代理端被禁用
    await page.click('.s3-play[data-play="other"]');
    await page.waitForSelector('[data-core-pick="velocity"]');
    t.ok(await page.$eval('[data-core-pick="velocity"]', el => el.classList.contains("is-dis")), "导入地图时代理端应置灰不可选");

    // 切回插件分类（Paper）：地图是 1.19.4，比它旧的 1.19.2 应置灰，1.19.4 应被自动选中并带「地图」标签
    await page.click('.s3-play[data-play="plugin"]');
    await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    t.ok(await page.$eval('.s3-vrow[data-ver="1.19.2"]', el => el.classList.contains("is-dis")), "B3-12：比地图旧的版本应置灰禁用");

    // 改选更新的版本 1.21.4：应弹出升级确认开关，且未勾选前下一步被拦下
    await page.click('.s3-vrow[data-ver="1.21.4"]');
    await page.waitForSelector("#imp-map-ack");
    t.eq(await page.$eval("#wnav .wbtn-next", el => el.getAttribute("aria-disabled")), "true", "未确认地图升级时下一步应禁用");
    await page.click("#imp-map-ack .k-sw");
    await page.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");

    // 保持 Paper 非原版：进入第 3 步待装清单（共 5 步）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card"); // Paper 非原版第 3 步：待装清单
    t.eq((await page.textContent("#imp-q")).trim(), "选择预装插件", "#11 地图导入第 2 步标题应对齐草图");
    t.eq((await page.textContent("#imp-qsub")).trim(), "暂不预装可直接进入下一步", "#11 地图导入第 2 步副标题应对齐草图");

    // 第 4 步：配置服务器参数（已从 level.dat 预填「天空之城」与冒险模式）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    t.eq(await page.$eval(".s3-ie.is-title", el => el.value), "天空之城", "应从 level.dat 预填地图名称");
    t.eq(await page.$eval('[aria-label="默认游戏模式"] .k-seg-opt.is-on', el => el.dataset.value), "adventure", "应从 level.dat 预填冒险模式");
    await page.click("#imp-eula .k-sw");

    // 第 5 步：联机与访问 -> 创建服务器
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-link");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/"));

    const after = await t.state();
    t.ok(!!after.world.lastPlan, "应生成地图导入计划");
  },

  "导入交接包的 Java 选择器按运行时列表滚动，窄屏随整页滚动": async t => {
    const scannedJavas = Array.from({ length: 12 }, (_, i) => ({ major: 9 + i }));
    await t.state({ portableJavas: [], stage5: { scannedJavas } });
    const page = await t.open("#/import/transfer", { reducedMotion: "reduce" });
    await page.setInputFiles('.imp-srcp input[type="file"]', {
      name: "handover.mdpack", mimeType: "application/zip", buffer: Buffer.from("PK"),
    });
    await page.waitForSelector("#imp-tr-addons");
    await page.click("#wnav .wbtn-next");
    const wrap = ".s3-setp .s3-lwrap.k-scroll";
    const list = wrap + " > .imp-jlist.k-scroll-body";
    await page.waitForSelector(list + ' [data-java-major="20"]');
    const thumb = await page.waitForSelector(wrap + ".can-down:not(.can-up) > .k-thumb");
    t.ok(await thumb.evaluate(el => el.offsetHeight > 0), "Java 运行时列表显示细条");
    t.eq(await page.$eval(list, el => el.clientHeight), 220, "运行时列表保持原限高");
    await page.$eval(list, el => { el.scrollTop = el.scrollHeight; });
    await page.waitForSelector(wrap + ".can-up:not(.can-down) > .k-thumb");

    await page.setViewportSize({ width: 375, height: 812 });
    await page.waitForSelector("html[data-narrow] " + wrap + ".is-fits:not(.can-up):not(.can-down)");
    t.ok(await page.$eval(list, el => el.clientHeight > 220 && el.scrollHeight <= el.clientHeight + 2), "窄屏展开全部运行时");
    t.ok(await thumb.isHidden(), "窄屏的 Java 列表不显示细条");
  },

  "接管服务器的版本下拉跟随内层列表滚动，短版本列表和短 Java 列表隐藏细条": async t => {
    await t.state({ platform: "darwin", portableJavas: [], stage5: { scannedJavas: [] } });
    const page = await t.open("#/import/adopt", { reducedMotion: "reduce" });
    await page.fill("#imp-adopt-path", "imports/MyServer");
    await page.click("#imp-adopt-scan-btn");
    await page.click("#imp-adopt-edit-core");
    await page.click('.s3-cchip[data-core="paper"]');
    await page.click(".s3-vcb-btn");
    const wrap = ".s3-vdm > .s3-lwrap.k-scroll";
    const list = wrap + " > .s3-vdm-list.k-scroll-body";
    const thumb = await page.waitForSelector(wrap + ".can-down:not(.can-up) > .k-thumb");
    t.ok(await thumb.evaluate(el => el.offsetHeight > 0), "版本下拉显示细条");
    t.eq(await page.$eval(list, el => el.clientHeight), 280, "桌面版本下拉保持原限高");
    await page.$eval(list, el => { el.scrollTop = el.scrollHeight; });
    await page.waitForSelector(wrap + ".can-up:not(.can-down) > .k-thumb");
    await page.click(".s3-vcb-btn");
    await page.click('.s3-cchip[data-core="banner"]');
    await page.click(".s3-vcb-btn");
    await page.waitForSelector(wrap + ".is-fits:not(.can-up):not(.can-down) .s3-vit");
    t.ok(await page.isHidden(wrap + " > .k-thumb"), "两项版本无需滚动");
    await page.locator(".s3-vit").first().click();
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-setp .s3-lwrap.k-scroll.is-fits > .imp-jlist.k-scroll-body > .imp-jrow");
    t.ok(await page.isHidden(".imp-jlist + .k-thumb"), "没有本机运行时的 Mac 列表无需滚动");
  },

  "导入交接包：2 步流程、B3-13 扩展与简介摘要、条件 EULA 显示与隐藏": async t => {
    // 1. 默认 TRANSFER_SUMMARY（eula: false）：应展示扩展清单、简介，且第 2 步显示 EULA 条
    const page = await t.open("#/import/transfer");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', {
      name: "handover.mdpack",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04tr"),
    });
    await page.waitForSelector("#imp-tr-addons");
    t.ok((await page.textContent("#imp-tr-addons")).includes("fabric-api-0.110.0.jar"), "B3-13：应展示随包扩展清单");
    t.ok((await page.textContent("#imp-tr-motd")).includes("来自服主 A 的生存服"), "B3-13：应展示原服务器简介");

    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-eula");
    await page.waitForSelector(".imp-jrow");
    t.eq(await page.$eval("#wnav .wbtn-next", el => el.getAttribute("aria-disabled")), "true", "包内未同意 EULA 时提交按钮应禁用");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/"));

    // 2. eula: true 时第 2 步不显示 EULA 条，可直接导入
    await t.state({ stage3: { transferOverride: { eula: true, name: "已同意服" } } });
    await page.evaluate(() => { location.hash = "#/import/transfer"; });
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', {
      name: "ready.mdpack",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04tr2"),
    });
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".imp-jrow");
    t.eq(await page.$("#imp-eula"), null, "包内已同意 EULA 时不应再显示 EULA 条");
  },

  "接管本地服：A3 MCSM 名称、B3-16/17 改核心含 other、B3-14/15 复制与空间不足回退": async t => {
    const page = await t.open("#/import/adopt");
    await page.waitForSelector("#imp-adopt-path");

    // 1. 扫描 MCSManager 实例路径（A3）：应自动识别为「社团二周目」，默认选复制模式
    await page.fill("#imp-adopt-path", "D:\\MCSM\\InstanceData\\abc123");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector("#imp-adopt-mcsm");
    t.eq(await page.textContent(".imp-cn"), "社团二周目", "A3：应从 MCSManager 配置识别实例名称");

    // B3-17：点「识别有误？更改」展开紧凑核心选择器，验证包含 other（B3-16）
    await page.click("#imp-adopt-edit-core");
    await page.waitForSelector('.s3-cchip[data-core="other"]');
    await page.click('.s3-cchip[data-core="other"]');
    t.ok(await page.$eval('.s3-cchip[data-core="other"]', el => el.classList.contains("is-on")), "B3-16：应可选「其他（按原样启动）」核心");

    // B3-14：默认选中「复制到 MineDeck」
    t.eq(await page.$eval("#imp-adopt-place .k-seg-opt.is-on", el => el.dataset.value), "copy", "B3-14：空间充足时应默认选复制模式");

    // 第 2 步：配置参数 + 改端口显示铅笔图标 + 勾 EULA + 提交 -> 4 步复制任务（B3-15）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    await page.fill("#imp-port", "25588");
    t.ok(await page.$eval(".s3-ist", el => el.classList.contains("is-chg")), "修改原端口后应展示铅笔提示");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-adopt-copy-"));
    await page.waitForSelector(".tk-step");
    t.eq(await page.$$eval(".tk-step", els => els.length), 4, "B3-15：接管复制模式应展示 4 步任务进度");
    const afterCopy = await t.state();
    t.eq(afterCopy.lastAdopt.place, "copy", "应提交 place=copy");
    t.eq(afterCopy.lastAdopt.core, "other", "应提交所选的 other 核心");
    t.eq("build" in afterCopy.lastAdopt, false, "#9 手动更改核心为 other 后提交不应残留原识别 build");

    // 2. 目标盘空间不足（canCopy: false）：禁用复制，自动选原位接管并提示原因
    await t.state({ stage3: { adoptOverride: { canCopy: false, diskFreeBytes: 200 * 1024 * 1024, dirBytes: 900 * 1024 * 1024 } } });
    await page.evaluate(() => { location.hash = "#/import/adopt"; });
    await page.waitForSelector("#imp-adopt-path");
    await page.fill("#imp-adopt-path", "E:\\MCServers\\low-disk-srv");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector("#imp-adopt-lowdisk");
    t.eq(await page.$eval("#imp-adopt-place .k-seg-opt.is-on", el => el.dataset.value), "inplace", "空间不足时应自动选中在原位置接管");
    t.eq(await page.$eval('#imp-adopt-place .k-seg-opt[data-value="copy"]', el => el.getAttribute("aria-disabled")), "true", "空间不足时复制选项应禁用");
  },

  "复审回归（#8/#9/#10/#16 及建议 #7/#9/#13）：localSource、managed 接管、返回修改方案 A、复制段不截字与交接包 Java": async t => {
    // 1. #8 & 建议 #13：整合包选择本地来源目录并开白名单，断言请求体发 localSource 与小写 whitelist
    const page = await t.open("#/import/modpack");
    await page.waitForSelector(".imp-dz");
    await page.route("**/api/pickdir", route => route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ ok: true, data: { path: "D:\\LocalMods" } }),
    }));
    await page.setInputFiles('input[type="file"]', {
      name: "opt-pack.mrpack",
      mimeType: "application/octet-stream",
      buffer: Buffer.from("PK\x03\x04mr"),
    });
    await page.waitForSelector("#imp-pend-strip");
    await page.click("#imp-pend-strip button");
    await page.waitForFunction(() => document.querySelector("#imp-pend-strip button")?.textContent.includes("已选本地来源"));

    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "本地来源服");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-wt-wl .k-sw");
    await page.click(".s3-wt-wl .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-mp-"));
    const mpReq = (await t.state()).stage3.lastModpackCreate;
    t.eq(mpReq.localSource, "D:\\LocalMods", "#8 整合包本地来源应发 localSource");
    t.eq("localDir" in mpReq, false, "#8 不应再发 localDir");
    t.eq(mpReq.whitelist, true, "建议 #13 整合包白名单字段应为小写 whitelist");

    // 1b. #8 + 无待决包不残留 localSource：自带 eula=true 的服务端包点 × 换回普通 .mrpack 后 EULA 必须复位为未勾选；
    //     先选过 localSource 的有待决包换为无待决包后，提交体不应携带残留 localSource
    const mpSwitchPage = await t.open("#/import/modpack");
    await mpSwitchPage.waitForSelector(".imp-dz");
    await mpSwitchPage.route("**/api/pickdir", route => route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ ok: true, data: { path: "D:\\OldMods" } }),
    }));
    await mpSwitchPage.setInputFiles('input[type="file"]', {
      name: "ready-server.zip",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04srv2"),
    });
    await mpSwitchPage.waitForSelector(".imp-cov");
    await mpSwitchPage.click(".imp-cov .k-btn-ico");
    await mpSwitchPage.waitForSelector(".imp-dz");
    await mpSwitchPage.setInputFiles('input[type="file"]', {
      name: "opt-pack.mrpack",
      mimeType: "application/octet-stream",
      buffer: Buffer.from("PK\x03\x04mr2"),
    });
    await mpSwitchPage.waitForSelector("#imp-pend-strip");
    await mpSwitchPage.click("#imp-pend-strip button");
    await mpSwitchPage.waitForFunction(() => document.querySelector("#imp-pend-strip button")?.textContent.includes("已选本地来源"));
    await mpSwitchPage.click("#wnav .wbtn-next");
    await mpSwitchPage.waitForSelector("#imp-eula");
    t.eq(await mpSwitchPage.getAttribute("#imp-eula .k-sw", "aria-checked"), "false", "#8 自带 eula 包点 × 换普通包后 EULA 开关应复位未勾选");
    t.eq(await mpSwitchPage.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "#8 未勾选 EULA 时下一步应拦截");

    await mpSwitchPage.click("#wnav .wbtn-back");
    await mpSwitchPage.waitForSelector(".imp-cov .k-btn-ico");
    await mpSwitchPage.click(".imp-cov .k-btn-ico");
    await mpSwitchPage.waitForSelector(".imp-dz");
    await mpSwitchPage.setInputFiles('input[type="file"]', {
      name: "create-cf-pack.zip",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04cf2"),
    });
    await mpSwitchPage.waitForSelector("#imp-cf-warn");
    await mpSwitchPage.click("#wnav .wbtn-next");
    await mpSwitchPage.waitForSelector(".s3-cov");
    await mpSwitchPage.fill(".s3-ie.is-title", "无待决换包服");
    await mpSwitchPage.click("#imp-eula .k-sw");
    await mpSwitchPage.click("#wnav .wbtn-next");
    await mpSwitchPage.waitForSelector(".s3-link");
    await mpSwitchPage.click("#wnav .wbtn-next");
    await mpSwitchPage.waitForFunction(() => location.hash.startsWith("#/task/task-mp-"));
    const cfReq = (await t.state()).stage3.lastModpackCreate;
    t.eq("localSource" in cfReq, false, "切到无待决包后提交体不应残留旧 localSource");

    // 2. #9/#16 + 建议 #9：接管 managed 文件夹不被拦、复制分段不截字（深浅两色）、第一步无「端口与内存」、切换未识别启动文件清空核心且保留编辑器
    await t.state({
      stage3: {
        adoptOverride: {
          managed: true,
          canCopy: true,
          targets: [
            { target: "paper-1.21.4.jar", label: "paper-1.21.4.jar", core: "paper", mc: "1.21.4", build: "230" },
            { target: "mystery.jar", label: "mystery.jar", core: "", mc: "", build: "" },
          ],
          launchTarget: "paper-1.21.4.jar",
          core: "paper",
          mc: "1.21.4",
          build: "230",
        },
      },
    });
    for (const theme of ["dark", "light"]) {
      const ap = await t.open("#/import/adopt", { theme });
      await ap.waitForSelector("#imp-adopt-path");
      await ap.fill("#imp-adopt-path", "D:\\OldServers\\ManagedSrv");
      await ap.click("#imp-adopt-scan-btn");
      await ap.waitForSelector("#imp-adopt-place");

      // #16：「复制到 MineDeck 的服务器文件夹（原文件夹保持不变）」不截字
      const clip = await ap.$eval('#imp-adopt-place .k-seg-opt[data-value="copy"]', el => ({
        sw: el.scrollWidth,
        cw: el.clientWidth,
        txt: el.textContent.trim(),
      }));
      t.ok(clip.sw <= clip.cw + 1, `#16(${theme}) 复制选项不应截字：scrollWidth=${clip.sw}, clientWidth=${clip.cw}`);

      if (theme === "dark") {
        // #9：managed 允许下一步且提示恢复配置
        t.ok((await ap.textContent(".imp-notes")).includes("曾由 MineDeck 管理"), "#9 managed 文件夹应展示恢复说明");
        t.ok(await ap.getAttribute("#wnav .wbtn-next", "aria-disabled") !== "true", "#9 managed 文件夹不应拦截下一步");
        // 建议 #9：第一步不出现「端口与内存」
        t.ok(!(await ap.textContent(".imp-facts")).includes("端口与内存"), "建议 #9 接管第一步不应再写「端口与内存」");
        // 建议 #9：点开「识别有误？更改」后切到未识别的 mystery.jar，编辑器保持打开且核心/版本清空拦截下一步
        await ap.click("#imp-adopt-edit-core");
        await ap.waitForSelector(".s3-cchip");
        await ap.click('.imp-cand-row[data-target="mystery.jar"]');
        await ap.waitForSelector(".s3-cchip");
        t.eq(await ap.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "建议 #9 切到未识别核心的启动文件后下一步应拦截");

        // 缺陷 #9：切回 paper(build=230) 再通过「识别有误？更改」手动改成 fabric，提交时应清空原 build
        await ap.click('.imp-cand-row[data-target="paper-1.21.4.jar"]');
        await ap.waitForSelector('.s3-cchip[data-core="fabric"]');
        await ap.click('.s3-cchip[data-core="fabric"]');
        await ap.waitForSelector('.s3-cchip[data-core="fabric"].is-on');
        await ap.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");
        await ap.click("#wnav .wbtn-next");
        await ap.waitForSelector(".s3-cov");
        await ap.fill(".s3-ie.is-title", "接管手动改核服");
        await ap.click("#imp-eula .k-sw");
        await ap.click("#wnav .wbtn-next");
        await ap.waitForFunction(() => location.hash.startsWith("#/task/"));
        const adoptReq = (await t.state()).lastAdopt;
        t.eq(adoptReq.core, "fabric", "#9 接管应提交手动改选的 fabric 核心");
        t.eq("build" in adoptReq, false, "#9 手动更改核心为 fabric 后提交不应残留原 paper build");
      }
    }

    // 3. 建议 #7 + 缺陷 #12：按 server.js 真实小写完整路径键注入损坏 javaChecks，断言禁用行、不可点击选中并测后恢复干净状态
    await t.state({
      stage3: { transferOverride: { eula: true, name: "交接测试服" } },
      stage5: {
        javaChecks: {
          "d:\\minedeck\\runtimes\\java-17\\bin\\java.exe": { ok: false, reason: "文件已损坏" },
        },
      },
    });
    const tp = await t.open("#/import/transfer");
    await tp.waitForSelector(".imp-dz");
    await tp.setInputFiles('input[type="file"]', {
      name: "demo.mdpack",
      mimeType: "application/zip",
      buffer: Buffer.from("PK\x03\x04t"),
    });
    await tp.waitForSelector(".imp-cov");
    await tp.click("#wnav .wbtn-next");
    await tp.waitForSelector(".imp-jrow.is-dis");
    const jTexts = await tp.$$eval(".imp-jrow", els => els.map(e => e.textContent.trim()));
    t.ok(!jTexts.some(x => x.includes("（系统）")), "建议 #7 Java 列表不应再显示「（系统）」：" + JSON.stringify(jTexts));
    t.eq(await tp.$(".imp-jcustom"), null, "建议 #7 交接包不应提供本地 java.exe 选择按钮");
    const disRow = await tp.$eval('.imp-jrow[data-java-major="17"].is-dis', el => ({
      text: el.textContent.trim(),
      ariaDisabled: el.getAttribute("aria-disabled"),
      ariaChecked: el.getAttribute("aria-checked"),
      hasDis: el.classList.contains("is-dis"),
    }));
    t.ok(disRow.text.includes("Java 17（便携版）") && disRow.text.includes("不可用"), "#12 损坏项应标为不可用：" + disRow.text);
    t.eq(disRow.ariaDisabled, "true", "#12 损坏 Java 应设置 aria-disabled=true");
    t.eq(disRow.hasDis, true, "#12 损坏 Java 应带 .is-dis 类");
    await tp.click('.imp-jrow[data-java-major="17"].is-dis', { force: true });
    t.eq(await tp.getAttribute('.imp-jrow[data-java-major="17"].is-dis', "aria-checked"), "false", "#12 点击损坏 Java 不应被选中");
    t.eq(await tp.getAttribute(".imp-jrow.is-on", "data-java-major"), "0", "#12 点击损坏 Java 后选中项应保持默认");
    await tp.click("#wnav .wbtn-next");
    await tp.waitForFunction(() => location.hash.startsWith("#/task/"));
    const trReq = (await t.state()).lastTransferImport;
    t.eq("javaPath" in (trReq || {}), false, "建议 #7 交接包提交请求不应包含 javaPath");
    await t.state({ stage5: { javaChecks: {} }, stage3: { transferOverride: null, adoptOverride: null } });

    // 4. #10（方案 A）+ 缺陷 #7/#8：整合包、地图、交接包失败后「返回修改」落回第一步，第 0 步点 × 换包仍保留已改名称/简介/图标/端口/内存与交接包 javaMajor，且自带 eula 包换普通包复位未勾选
    const checkOptionA = async (flow, failId, uploadFnA, uploadFnB, stepToCfg, verifyCfg) => {
      await t.state({
        stage3: {
          tasks: {
            [failId]: {
              id: failId,
              title: "导入任务失败",
              kind: flow === "modpack" ? "modpack" : flow === "transfer" ? "transfer-in" : "",
              steps: [{ name: "下载服务端核心", status: "error" }],
              ended: true,
              error: "模拟导入失败",
              canRetry: false,
              log: ["❌ 模拟导入失败"],
            },
          },
        },
      });
      const p = await t.open(`#/import/${flow}`);
      await p.route(flow === "modpack" ? "**/api/import/modpack/create" : flow === "transfer" ? "**/api/transfer/import" : "**/api/instances", async route => {
        if (route.request().method() !== "POST") return route.continue();
        return route.fulfill({
          status: 200,
          contentType: "application/json; charset=utf-8",
          body: JSON.stringify({ ok: true, data: { taskId: failId } }),
        });
      });
      await uploadFnA(p);
      const extra = await stepToCfg(p, `保留名_${flow}`, "25591");
      await p.waitForFunction(id => location.hash === `#/task/${id}`, failId);
      await p.waitForSelector("#t-back-edit");
      await p.click("#t-back-edit");
      await p.waitForFunction(f => location.hash === `#/import/${f}`, flow);
      await p.waitForSelector("#imp-qsub:not([hidden])");
      t.ok((await p.textContent("#imp-qsub")).includes("已填写的配置将保留"), `#10(${flow}) 返回修改应落回第一步并提示保留配置`);
      // 第 0 步先选来源 A，再点 × 清掉后重选来源 B（测 #7 不因首次识别清掉 restoredDraft）
      await uploadFnA(p);
      if (uploadFnB) {
        await p.click(".imp-cov .k-btn-ico");
        await p.waitForSelector(".imp-dz");
        await uploadFnB(p);
      }
      await p.click("#wnav .wbtn-next");
      if (flow === "map") {
        await p.waitForSelector(".s3-vrow.is-on");
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".mc-card");
        await p.click("#wnav .wbtn-next");
      }
      await p.waitForSelector(".s3-cov");
      t.eq(await p.inputValue(".s3-ie.is-title"), `保留名_${flow}`, `#7/#10(${flow}) 重选来源后应保留已修改的名称`);
      t.eq(await p.inputValue("#imp-port"), "25591", `#7/#10(${flow}) 重选来源后应保留已修改的端口`);
      if (verifyCfg) await verifyCfg(p, extra);
    };

    await checkOptionA(
      "modpack",
      "t-mp-fail-a",
      async p => {
        await p.waitForSelector(".imp-dz");
        await p.setInputFiles('input[type="file"]', { name: "pack-a.mrpack", mimeType: "application/octet-stream", buffer: Buffer.from("PK\x03\x04a") });
        await p.waitForSelector(".imp-cov");
      },
      async p => {
        await p.setInputFiles('input[type="file"]', { name: "pack-b.mrpack", mimeType: "application/octet-stream", buffer: Buffer.from("PK\x03\x04b") });
        await p.waitForSelector(".imp-cov");
      },
      async (p, nm, port) => {
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-cov");
        await p.fill(".s3-ie.is-title", nm);
        await p.fill(".s3-ie.is-sub", "保留简介_modpack");
        await p.setInputFiles('.s3-cov input[type="file"]', {
          name: "custom.png",
          mimeType: "image/png",
          buffer: Buffer.from(PNG_2X1_B64, "base64"),
        });
        await p.waitForFunction(() => (document.querySelector(".s3-sav.is-icon img")?.naturalWidth || 0) === 64);
        const iconSrc = await p.getAttribute(".s3-sav.is-icon img", "src");
        await p.click('.mg-mp[data-val="2048"]');
        await p.waitForFunction(() => document.querySelector(".k-step-val")?.textContent.trim() === "2 GB");
        await p.fill("#imp-port", port);
        await p.click("#imp-eula .k-sw");
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-link");
        await p.click("#wnav .wbtn-next");
        return iconSrc;
      },
      async (p, iconSrc) => {
        t.eq(await p.inputValue(".s3-ie.is-sub"), "保留简介_modpack", "#7 整合包换包后应保留已修改简介");
        t.eq(await p.getAttribute(".s3-sav.is-icon img", "src"), iconSrc, "#7 整合包换包后应保留自定义图标");
        t.eq((await p.textContent(".k-step-val")).trim(), "2 GB", "#7 整合包换包后应保留已修改内存");
      },
    );

    await checkOptionA(
      "transfer",
      "t-tr-fail-a",
      async p => {
        await p.waitForSelector(".imp-dz");
        await p.setInputFiles('input[type="file"]', { name: "tr-a.mdpack", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04b1") });
        await p.waitForSelector(".imp-cov");
      },
      async p => {
        await p.setInputFiles('input[type="file"]', { name: "tr-b.mdpack", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04b2") });
        await p.waitForSelector(".imp-cov");
      },
      async (p, nm, port) => {
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-cov");
        await p.fill(".s3-ie.is-title", nm);
        await p.fill("#imp-port", port);
        await p.click('.mg-mp[data-val="2048"]');
        await p.waitForFunction(() => document.querySelector(".k-step-val")?.textContent.trim() === "2 GB");
        await p.waitForFunction(() => (document.querySelector('.imp-jrow[data-java-major="21"]')?.textContent || "").includes("便携版"));
        await p.click('.imp-jrow[data-java-major="21"]');
        await p.waitForSelector('.imp-jrow[data-java-major="21"].is-on');
        await p.click("#imp-eula .k-sw");
        await p.click("#wnav .wbtn-next");
      },
      async p => {
        t.eq((await p.textContent(".k-step-val")).trim(), "2 GB", "#7 交接包换包后应保留已修改内存");
        await p.waitForSelector('.imp-jrow[data-java-major="21"].is-on');
        t.eq(await p.getAttribute(".imp-jrow.is-on", "data-java-major"), "21", "#7 交接包换包后应保留已选择的 Java 版本");
      },
    );

    await checkOptionA(
      "map",
      "t-map-fail-a",
      async p => {
        await p.waitForSelector("#imp-map-launchers");
        await p.click("#imp-map-launchers");
        await p.waitForSelector('.imp-svr[data-save-folder="Survival3"]');
        await p.click('.imp-svr[data-save-folder="Survival3"]');
        await p.waitForSelector(".imp-cov");
      },
      null,
      async (p, nm, port) => {
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".mc-card");
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-cov");
        await p.fill(".s3-ie.is-title", nm);
        await p.fill("#imp-port", port);
        await p.click("#imp-eula .k-sw");
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-link");
        await p.click("#wnav .wbtn-next");
      },
      null,
    );

    // #8（返回修改路径）：自带 eula=true 的包提交失败点「返回修改」后，改传未同意 EULA 的普通包时开关应复位未勾选
    await t.state({
      stage3: {
        tasks: {
          "t-mp-eula-fail": {
            id: "t-mp-eula-fail",
            title: "导入服务端失败",
            kind: "server-in",
            steps: [{ name: "解压服务端文件", status: "error" }],
            ended: true,
            error: "模拟服务端包失败",
            canRetry: false,
            log: ["❌ 模拟服务端包失败"],
          },
        },
      },
    });
    const ep = await t.open("#/import/modpack");
    await ep.route("**/api/import/modpack/create", route => route.fulfill({
      status: 200,
      contentType: "application/json; charset=utf-8",
      body: JSON.stringify({ ok: true, data: { taskId: "t-mp-eula-fail" } }),
    }));
    await ep.waitForSelector(".imp-dz");
    await ep.setInputFiles('input[type="file"]', { name: "ready-server.zip", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04e1") });
    await ep.waitForSelector(".imp-cov");
    await ep.click("#wnav .wbtn-next");
    await ep.waitForSelector(".s3-cov");
    await ep.click("#wnav .wbtn-next");
    await ep.waitForSelector(".s3-link");
    await ep.click("#wnav .wbtn-next");
    await ep.waitForFunction(() => location.hash === "#/task/t-mp-eula-fail");
    await ep.waitForSelector("#t-back-edit");
    await ep.click("#t-back-edit");
    await ep.waitForFunction(() => location.hash === "#/import/modpack");
    await ep.waitForSelector(".imp-dz");
    await ep.setInputFiles('input[type="file"]', { name: "plain-pack.mrpack", mimeType: "application/octet-stream", buffer: Buffer.from("PK\x03\x04e2") });
    await ep.waitForSelector(".imp-cov");
    await ep.click("#wnav .wbtn-next");
    await ep.waitForSelector("#imp-eula");
    t.eq(await ep.getAttribute("#imp-eula .k-sw", "aria-checked"), "false", "#8 返回修改从自带 eula 包改传普通包时 EULA 应复位未勾选");
  },

  "二次复审补强：四条导入路径 #4 名称标红、地图跨核心系清草稿清单（#10）与局域网锁穿透（#2）": async t => {
    // 1. #4：导入四条路径在配置步拦截非法字符与重名并就地标红
    const checkNameErr = async (flow, setupCfgStep) => {
      const p = await t.open(`#/import/${flow}`);
      await setupCfgStep(p);
      await p.fill(".s3-ie.is-title", "bad:name");
      await p.click("#wnav .wbtn-next", { force: true });
      t.ok(await p.$eval(".s3-ie.is-title", el => el.classList.contains("is-bad")), `#4(${flow}) 非法字符应标红`);
      t.ok((await p.textContent(".s3-name-err")).length > 0, `#4(${flow}) 应显示非法字符原因`);

      await p.fill(".s3-ie.is-title", "生存服 · 朋友");
      await p.click("#wnav .wbtn-next", { force: true });
      t.ok(await p.$eval(".s3-ie.is-title", el => el.classList.contains("is-bad")), `#4(${flow}) 重名应标红`);
      t.ok((await p.textContent(".s3-name-err")).includes("同名"), `#4(${flow}) 应提示重名`);
    };

    await checkNameErr("modpack", async p => {
      await p.waitForSelector(".imp-dz");
      await p.setInputFiles('input[type="file"]', { name: "pack-n.mrpack", mimeType: "application/octet-stream", buffer: Buffer.from("PK\x03\x04n1") });
      await p.waitForSelector(".imp-cov");
      await p.click("#wnav .wbtn-next");
      await p.waitForSelector(".s3-cov");
    });
    await checkNameErr("map", async p => {
      await p.waitForSelector("#imp-map-launchers");
      await p.click("#imp-map-launchers");
      await p.waitForSelector('.imp-svr[data-save-folder="Survival3"]');
      await p.click('.imp-svr[data-save-folder="Survival3"]');
      await p.waitForSelector(".imp-cov");
      await p.click("#wnav .wbtn-next");
      await p.waitForSelector(".s3-vrow.is-on");
      await p.click('.s3-play[data-play="vanilla"]');
      await p.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
      await p.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");
      await p.click("#wnav .wbtn-next");
      await p.waitForSelector(".s3-cov");
    });
    await checkNameErr("transfer", async p => {
      await p.waitForSelector(".imp-dz");
      await p.setInputFiles('input[type="file"]', { name: "tr-n.mdpack", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04n2") });
      await p.waitForSelector(".imp-cov");
      await p.click("#wnav .wbtn-next");
      await p.waitForSelector(".s3-cov");
    });
    await checkNameErr("adopt", async p => {
      await p.waitForSelector("#imp-adopt-path");
      await p.fill("#imp-adopt-path", "D:\\OldServers\\NameCheck");
      await p.click("#imp-adopt-scan-btn");
      await p.waitForSelector("#imp-adopt-place");
      await p.click("#wnav .wbtn-next");
      await p.waitForSelector(".s3-cov");
    });

    // 2. #10：地图导入第 1 步选 Paper 第 2 步挑插件，退回第 1 步改选 Fabric 应清空草稿待装清单且建服不衔接旧插件
    await t.state({ modCart: { reset: true } });
    const mp = await t.open("#/import/map");
    await mp.waitForSelector("#imp-map-launchers");
    await mp.click("#imp-map-launchers");
    await mp.waitForSelector('.imp-svr[data-save-folder="Survival3"]');
    await mp.click('.imp-svr[data-save-folder="Survival3"]');
    await mp.waitForSelector(".imp-cov");
    await mp.click("#wnav .wbtn-next");
    await mp.waitForSelector(".s3-vrow.is-on");
    await mp.click("#wnav .wbtn-next");
    await mp.waitForSelector('.mc-card[data-pid="essentialsx"]');
    await mp.click('.mc-card[data-pid="essentialsx"]');
    await mp.waitForSelector('.mc-crow[data-rk="mr:essentialsx"]');

    await mp.click("#wnav .wbtn-back");
    await mp.waitForSelector('.s3-play[data-play="mod"]');
    await mp.click('.s3-play[data-play="mod"]');
    await mp.waitForSelector('[data-core-pick="fabric"]');
    await mp.click('[data-core-pick="fabric"]');
    await mp.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    await t.until(async () => (await t.state()).modcart.draft.length === 0, "#10 地图导入跨插件/模组系切换核心应清空草稿清单");
    if (await mp.$("#imp-map-ack")) {
      await mp.click("#imp-map-ack .k-sw");
    }
    await mp.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");

    await mp.click("#wnav .wbtn-next");
    await mp.waitForSelector(".mc-card");
    t.eq((await mp.textContent("#imp-q")).trim(), "选择预装模组", "#11 切到模组核心后第 2 步应显示「选择预装模组」");
    t.eq(await mp.$$eval(".mc-crow:not(.is-out)", els => els.length), 0, "#10 切核心后第 2 步草稿待装清单应为空");
    await mp.click("#wnav .wbtn-next");
    await mp.waitForSelector(".s3-cov");
    await mp.fill(".s3-ie.is-title", "地图跨核清清单");
    await mp.click("#imp-eula .k-sw");
    await mp.click("#wnav .wbtn-next");
    await mp.waitForSelector(".s3-link");
    await mp.click("#wnav .wbtn-next");
    await mp.waitForFunction(() => location.hash.startsWith("#/task/"));
    t.eq((await t.state()).modcart.lastInstall, null, "#10 跨核心切换清清单后不应把旧 Paper 插件安装到 Fabric 服务器");

    // 3. #2：局域网设备（local: false）走地图上传导入，联机步三种穿透均置灰锁定且请求不带 tunnel 与 root
    await t.state({
      local: false,
      stage3: { serversRoot: "D:\\CustomServers", frps: { addr: "frp.example.com", port: 7000, tokenSet: true } },
    });
    const lanMap = await t.open("#/import/map");
    await lanMap.waitForSelector(".imp-dz");
    await lanMap.setInputFiles('input[type="file"]', { name: "skycity.zip", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04w") });
    await lanMap.waitForSelector(".imp-cov");
    await lanMap.click("#wnav .wbtn-next");
    await lanMap.waitForSelector(".s3-vrow.is-on");
    await lanMap.click('.s3-play[data-play="vanilla"]');
    await lanMap.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    if (await lanMap.$("#imp-map-ack")) {
      await lanMap.click("#imp-map-ack .k-sw");
    }
    await lanMap.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");
    await lanMap.click("#wnav .wbtn-next");
    await lanMap.waitForSelector(".s3-cov");
    await lanMap.fill(".s3-ie.is-title", "LanMapTest");
    await lanMap.click("#imp-eula .k-sw");
    await lanMap.click("#wnav .wbtn-next");
    await lanMap.waitForSelector(".np-root");
    t.ok(await lanMap.$eval('.np-vcard[data-via="openfrp"]', el => el.classList.contains("is-off")), "#2 局域网地图导入应锁定 OpenFrp");
    t.ok(await lanMap.$eval('.np-vcard[data-via="natfrp"]', el => el.classList.contains("is-off")), "#2 局域网地图导入应锁定樱花穿透");
    t.ok(await lanMap.$eval(".np-frpp", el => el.classList.contains("is-off")), "#2 局域网地图导入应锁定自建 frps");
    await lanMap.click("#wnav .wbtn-next");
    await lanMap.waitForFunction(() => location.hash.startsWith("#/task/"));
    const lanMapReq = (await t.state()).lastCreate;
    t.eq("tunnel" in lanMapReq, false, "#2 局域网地图建服请求不应携带 tunnel");
    t.eq("root" in lanMapReq, false, "#2 局域网地图建服请求不应携带 root");
  },

  "接管本地服：MCDR 根目录拦截、封面强调色标签无重复悬停，第二步无长句重复且区分复制与原位置": async t => {
    const page = await t.open("#/import/adopt");
    await page.waitForSelector("#imp-adopt-path");

    // 1. 选中 MCDR 根目录：拦截并提示改选 server 子文件夹
    await page.fill("#imp-adopt-path", "D:\\MCServers\\mcdr-root");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector(".imp-dz.is-bad");
    const errText = await page.textContent(".imp-dzs.is-bad");
    t.ok(errText.includes("MCDReforged") && errText.includes("「server」"), "选中 MCDR 根目录应拦下并提示改选 server：" + errText);

    // 2. 改选 MCDR 下属游戏文件夹（同时带 MCSM 路径段，便于同屏对比两枚强调色标签样式）
    await page.fill("#imp-adopt-path", "D:\\MCSM\\mcdr\\InstanceData\\abc123");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector("#imp-adopt-mcdr");
    await page.waitForSelector("#imp-adopt-mcsm");

    const tagCheck = await page.evaluate(() => {
      const mcdr = document.getElementById("imp-adopt-mcdr");
      const mcsm = document.getElementById("imp-adopt-mcsm");
      const ms = getComputedStyle(mcdr);
      const cs = getComputedStyle(mcsm);
      return {
        text: mcdr.textContent.trim(),
        tip: mcdr.getAttribute("data-tip"),
        title: mcdr.getAttribute("title"),
        sameBg: ms.backgroundColor === cs.backgroundColor,
        sameColor: ms.color === cs.color,
        mcdrColors: [ms.backgroundColor, ms.color],
        mcsmColors: [cs.backgroundColor, cs.color],
      };
    });
    t.eq(tagCheck.text, "已识别 MCDR", "封面应显示「已识别 MCDR」标签");
    t.eq(tagCheck.tip, null, "封面 MCDR 标签不应带重复长悬停 data-tip");
    t.eq(tagCheck.title, null, "封面 MCDR 标签不应带重复长悬停 title");
    t.ok(tagCheck.sameBg && tagCheck.sameColor, `「已识别 MCDR」应使用与「已识别 MCSManager 名称」一致的强调色：${JSON.stringify(tagCheck)}`);

    // 识别结果备注里保留完整说明，并包含复制与原位置接管说明（含端口占用）
    const notesText = await page.textContent(".imp-notes");
    t.ok(notesText.includes("!! 插件不会加载") && notesText.includes("只看 permission.yml 的默认权限档"), "识别结果备注应保留完整 MCDR 说明：" + notesText);
    t.ok(notesText.includes("只复制这个游戏文件夹") && notesText.includes("再用 MCDR 启动时，端口已被占用会拦下"), "识别结果备注应区分复制与原位置说明：" + notesText);

    // 3. 第二步（默认复制模式）：无重复长说明，提示复制只复制游戏文件夹
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-adopt-mcdr-step");
    const copyStep = (await page.textContent("#imp-adopt-mcdr-step")).trim();
    t.ok(copyStep.includes("只复制游戏文件夹") && copyStep.includes("留在原处"), "复制模式第二步应说明只复制游戏文件夹：" + copyStep);
    t.ok(!copyStep.includes("!! 插件不会加载") && !copyStep.includes("permission.yml"), "第二步不应重复识别结果里的长说明：" + copyStep);

    // 4. 返回第一步改为「在原位置接管」，再进第二步：提示改为原位置说明（run.bat + 端口占用），仍不重复长句
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector("#imp-adopt-place");
    await page.click('#imp-adopt-place .k-seg-opt[data-value="inplace"]');
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-adopt-mcdr-step");
    const inplaceStep = (await page.textContent("#imp-adopt-mcdr-step")).trim();
    t.ok(inplaceStep.includes("原位置接管") && inplaceStep.includes("run.bat") && inplaceStep.includes("再用 MCDR 启动时，端口已被占用会拦下"), "原位置模式第二步应提示脚本改写与端口占用：" + inplaceStep);
    t.ok(!inplaceStep.includes("!! 插件不会加载") && !inplaceStep.includes("permission.yml"), "原位置第二步不应重复长说明：" + inplaceStep);

    t.eq(t.errors.filter(e => !/400 \(Bad Request\)/.test(e)), [], "除预期的 MCDR 根目录 400 拦截外不应有页面报错");
    t.allowErrors = true;
  },

  "PR #43 M4：Linux 远程管理员接管仅放行 imports/<一级子文件夹>，越界路径回 403 且页面输入框下方可见报错": async t => {
    t.allowErrors = true;
    await t.state({
      platform: "linux",
      headless: true,
      local: false,
      base: "/var/lib/minedeck",
      listenLan: true,
      lanActive: true,
      lanSet: true,
    });

    const scanStatuses = [];
    const page = await t.open("#/import/adopt", {
      setup: async ctx => {
        ctx.on("response", res => {
          const u = new URL(res.url());
          if (u.pathname === "/api/adopt/scan") scanStatuses.push(res.status());
        });
      },
    });
    await page.waitForSelector("#imp-adopt-path");
    t.eq(await page.locator(".imp-zone").count(), 0, "Linux 上不出选文件夹区（作者 12-16 定）");

    // 1. 带任意前缀的越界路径 /tmp/imports/foo -> 403 且输入框下方可见报错文案
    await page.fill("#imp-adopt-path", "/tmp/imports/foo");
    await page.click("#imp-adopt-scan-btn");
    await t.until(() => scanStatuses.length >= 1, "扫描越界路径应发出 /api/adopt/scan 请求");
    t.eq(scanStatuses[0], 403, "越界前缀路径 /tmp/imports/foo 应返回 403");
    await t.until(() => page.evaluate(() => {
      const errEl = document.querySelector("#imp-adopt-err");
      const prow = document.querySelector(".imp-prow");
      if (!errEl || !prow) return false;
      const rErr = errEl.getBoundingClientRect();
      const rRow = prow.getBoundingClientRect();
      return rErr.width > 0 && rErr.height > 0 && rErr.top >= rRow.bottom - 1 && errEl.textContent.includes("imports");
    }), "远程模式下隐藏选文件夹区时，失败原因应清晰显示在路径输入框下方");

    // 2. 其他越界写法（相对前缀、多级子目录、..、.）均回 403，精确 <baseDir>/imports/<子文件夹> 放行
    const apiCheck = await page.evaluate(async () => {
      const hdrs = { "Content-Type": "application/json", "X-Token": "mock" };
      const post = async (url, body) => (await fetch(url, { method: "POST", headers: hdrs, body: JSON.stringify(body) })).status;
      return {
        relPrefix: await post("/api/adopt/scan", { dir: "a/b/imports/foo" }),
        nested: await post("/api/adopt/scan", { dir: "imports/foo/bar" }),
        dotdot: await post("/api/adopt/scan", { dir: "imports/.." }),
        dot: await post("/api/adopt/scan", { dir: "imports/." }),
        adoptBad: await post("/api/adopt", { dir: "/tmp/imports/foo", name: "BadAdopt", place: "copy", core: "paper", mc: "1.21.4", port: 25565, xmxMb: 2048 }),
        absValid: await post("/api/adopt/scan", { dir: "/var/lib/minedeck/imports/realsrv" }),
      };
    });
    t.eq(apiCheck, {
      relPrefix: 403,
      nested: 403,
      dotdot: 403,
      dot: 403,
      adoptBad: 403,
      absValid: 200,
    }, "仿真后端应严格按 imports/<一级子文件夹> 或 <baseDir>/imports/<一级子文件夹> 校验");

    // 3. 合法相对路径 imports/ext-srv：扫描成功、错误消失并可走通复制接管
    await page.fill("#imp-adopt-path", "imports/ext-srv");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector("#imp-adopt-place");
    t.eq(await page.$("#imp-adopt-err"), null, "重新识别成功后不应残留旧报错");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    if (await page.$("#imp-eula .k-sw")) await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-adopt-copy-"));
    const after = await t.state();
    t.eq(after.lastAdopt.dir, "imports/ext-srv", "应按 imports/ext-srv 提交接管");
    t.eq(after.lastAdopt.place, "copy", "远程接管应使用复制模式");

    const unexpected = t.errors.filter(e => !e.includes("403"));
    t.eq(unexpected, [], "除预期的 403 越界路径测试外不应有其他控制台报错");
  },

  "导入页看不见的文件框不占 Tab 位：键盘走拖放区那颗键": async t => {
    for (const [hash, label] of [["#/import/modpack", "选择整合包文件"], ["#/import/map", "选择地图压缩包"], ["#/import/transfer", "选择交接包文件"]]) {
      const page = await t.open(hash);
      await page.waitForSelector(".imp-dz");
      const got = await page.evaluate(l => {
        const inp = document.querySelector(`input[type="file"][aria-label="${l}"]`);
        const dz = document.querySelector(".imp-dz");
        return { found: !!inp, tab: inp ? inp.tabIndex : null, dzTab: dz.tabIndex, dzRole: dz.getAttribute("role") };
      }, label);
      t.eq(got, { found: true, tab: -1, dzTab: 0, dzRole: "button" }, `${hash}：文件框 tabindex 应为 -1，拖放区仍是可聚焦的按钮`);
    }
  },
};
