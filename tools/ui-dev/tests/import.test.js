// 阶段 3 四条导入流程（#/import/modpack | map | transfer | adopt）界面测试：
// 覆盖：
// 1. 路由与旧地址别名（/import -> /import/modpack、/import/world -> /import/map、/create/*）与 1280×800 无竖向滚动条；
// 2. 导入整合包（.mrpack 上传 + 替换时 discard + CurseForge 缺 Key 提醒 + A6 现成服务端 zip 置灰允许飞行与正版验证 + 提交建服进任务页）；
// 3. 导入地图存档（B3-11 启动器存档列表含 locked/newer/broken 置灰 + 添加/移除自定义目录 + B3-12 禁用旧版本与升级确认开关拦下一步 + level.dat 预填 + worldPlan/worldAck 建服）；
// 4. 导入交接包（仅 2 步 + B3-13 扩展清单与简介展示 + 条件 EULA 显示/隐藏 + Java 选择器 + 提交）；
// 5. 接管本地服（仅 2 步 + A4 无拖放 + A3 MCSManager 名称识别 + B3-17「识别有误？更改」与 B3-16 other 核心 + B3-14/B3-15 默认复制与空间不足自动退回原位接管 + 4 步复制任务）。
"use strict";

module.exports = {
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

    // 进入第 2 步「选择服务器核心」（B3-12）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-vrow.is-on");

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

    // 切换到原版以走 4 步直接到配置页，也顺带确认步骤点数
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card"); // Paper 非原版第 3 步：待装清单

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
      }
    }

    // 3. 建议 #7：交接包 Java 选择器不提供自选 java.exe、禁用损坏项、且提交不含 javaPath
    await t.state({
      stage3: { transferOverride: { eula: true, name: "交接测试服" } },
      stage5: { javaChecks: { 17: { ok: false, error: "文件已损坏" } } },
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
    await tp.waitForSelector(".imp-jrow");
    const jTexts = await tp.$$eval(".imp-jrow", els => els.map(e => e.textContent.trim()));
    t.ok(!jTexts.some(x => x.includes("（系统）")), "建议 #7 Java 列表不应再显示「（系统）」：" + JSON.stringify(jTexts));
    t.eq(await tp.$(".imp-jcustom"), null, "建议 #7 交接包不应提供本地 java.exe 选择按钮");
    await tp.click("#wnav .wbtn-next");
    await tp.waitForFunction(() => location.hash.startsWith("#/task/"));
    const trReq = (await t.state()).lastTransferImport;
    t.eq("javaPath" in (trReq || {}), false, "建议 #7 交接包提交请求不应包含 javaPath");

    // 4. #10（方案 A）：整合包、地图、交接包失败后「返回修改」落回第一步，重新选文件/地图后保留已改名称与端口
    const checkOptionA = async (flow, failId, uploadFn, stepToCfg) => {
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
      await uploadFn(p);
      await stepToCfg(p, `保留名_${flow}`, "25591");
      await p.waitForFunction(id => location.hash === `#/task/${id}`, failId);
      await p.waitForSelector("#t-back-edit");
      await p.click("#t-back-edit");
      await p.waitForFunction(f => location.hash === `#/import/${f}`, flow);
      await p.waitForSelector("#imp-qsub:not([hidden])");
      t.ok((await p.textContent("#imp-qsub")).includes("已填写的配置将保留"), `#10(${flow}) 返回修改应落回第一步并提示保留配置`);
      // 重新选择来源并进入配置步，验证名称与端口仍保留
      await uploadFn(p);
      await p.click("#wnav .wbtn-next");
      if (flow === "map") {
        await p.waitForSelector(".s3-vrow.is-on");
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".mc-card");
        await p.click("#wnav .wbtn-next");
      }
      await p.waitForSelector(".s3-cov");
      t.eq(await p.inputValue(".s3-ie.is-title"), `保留名_${flow}`, `#10(${flow}) 重选来源后应保留已修改的名称`);
      t.eq(await p.inputValue("#imp-port"), "25591", `#10(${flow}) 重选来源后应保留已修改的端口`);
    };

    await checkOptionA(
      "modpack",
      "t-mp-fail-a",
      async p => {
        await p.waitForSelector(".imp-dz");
        await p.setInputFiles('input[type="file"]', { name: "pack-a.mrpack", mimeType: "application/octet-stream", buffer: Buffer.from("PK\x03\x04a") });
        await p.waitForSelector(".imp-cov");
      },
      async (p, nm, port) => {
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-cov");
        await p.fill(".s3-ie.is-title", nm);
        await p.fill("#imp-port", port);
        await p.click("#imp-eula .k-sw");
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-link");
        await p.click("#wnav .wbtn-next");
      },
    );

    await checkOptionA(
      "transfer",
      "t-tr-fail-a",
      async p => {
        await p.waitForSelector(".imp-dz");
        await p.setInputFiles('input[type="file"]', { name: "tr-a.mdpack", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04b") });
        await p.waitForSelector(".imp-cov");
      },
      async (p, nm, port) => {
        await p.click("#wnav .wbtn-next");
        await p.waitForSelector(".s3-cov");
        await p.fill(".s3-ie.is-title", nm);
        await p.fill("#imp-port", port);
        await p.click("#wnav .wbtn-next");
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
    );
  },
};
