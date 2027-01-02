// 阶段 3 新建服务器向导（#/new）界面测试：
// 覆盖：原版 3 步与非原版 4 步切换、排除 other 核心、旧地址 /create 别名、
// A2 图标 64×64 PNG 居中裁剪、EULA 拦下一步、B3-04 白名单芯片校验、
// C10 随建隧道参数提交、B3-20 待装清单建服后自动衔接、409 portBusy 跳回标红、
// 失败任务「返回修改」恢复草稿、深浅色与 1280×800 无竖向滚动条。
"use strict";
const { waitForMotion } = require("./motion");

// 构造一个 2×1 最小合法 PNG（浏览器 <canvas> 居中裁剪后会变为 64×64 PNG）
const PNG_2X1_B64 = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAYAAAD0In+KAAAAEklEQVR4nGP4z8DwHwyYGBgAAAcBAQFXb5nAAAAAAElFTkSuQmCC";

module.exports = {
  "端口标记支持悬停和长按，点击仍聚焦输入框，内存不足按页面提示": async t => {
    await t.state({ stage3: { availMb: 2048, capMb: 2048 }, inst: { name: "生存服 · 朋友", xmxMb: 1024 } });
    for (const mobile of [false, true]) {
      const page = await t.open("#/new", { mobile, viewport: { width: mobile ? 360 : 1280, height: 800 }, reducedMotion: "reduce" });
      await page.click('.s3-play[data-play="vanilla"]');
      await page.waitForSelector(".s3-pick.is-two .s3-vrow.is-on");
      await page.click("#wnav .wbtn-next");
      const mark = page.locator(".s3-g-port .s3-ist");
      for (const [value, tip] of [["0", "请输入 1～65535 的整数"], ["25580", "端口可用"]]) {
        await page.fill("#nw-port", value);
        await page.locator("#nw-port").blur();
        await mark.scrollIntoViewIfNeeded();
        if (mobile) {
          const b = await mark.boundingBox();
          await require("./narrow").touch(t, page, { x: b.x + b.width / 2, y: b.y + b.height / 2 }, { hold: 500 });
        } else await mark.hover();
        await t.until(async () => (await page.locator("#tips .k-tip.is-on").allTextContents()).includes(tip), tip);
        if (mobile) await mark.tap();
        else await mark.click();
        t.ok(await page.evaluate(() => document.activeElement.id === "nw-port"), "点击标记仍落在输入框");
      }
      t.ok((await page.getAttribute(".mg-low", "data-tip")).includes("向导"), "新建向导");
    }
    const settings = await t.open("#/inst/" + encodeURIComponent("生存服 · 朋友") + "/settings/jvm");
    const tip = await settings.getAttribute(".mg-low", "data-tip");
    t.ok(tip && !tip.includes("向导"), "服务器设置不提示重新打开向导");
  },

  "核心与游戏版本列表按内容显示细滚动条，支持拖动、搜索和切换核心": async t => {
    const page = await t.open("#/new", { reducedMotion: "reduce" });
    await page.waitForSelector(".s3-vrow.is-on");
    const cores = ".s3-corecol > .s3-lwrap.k-scroll";
    const versions = ".s3-vercol > .s3-lwrap.k-scroll";
    await page.waitForSelector(cores + ".is-fits");
    // 现有分类最多四个核心，正常高度能全部显示。只在用例中缩小可用高度。
    await page.$eval(cores, el => { el.style.maxHeight = "120px"; });
    for (const wrap of [cores, versions]) {
      const list = wrap + " > .s3-list.k-scroll-body";
      await page.hover(list);
      const thumb = await page.waitForSelector(wrap + ".can-down:not(.can-up) > .k-thumb");
      await t.until(() => thumb.evaluate(el => getComputedStyle(el).opacity === "1"), wrap + " 悬停时显示细条");
      const b = await thumb.boundingBox();
      t.ok(b.height > 0 && b.width === 4, wrap + " 细条宽 4 像素且高度为正");
      t.eq(await page.$eval(list, el => getComputedStyle(el).getPropertyValue("--fb").trim()), "28px", "底端淡出 28 像素");
      const x = b.x + b.width / 2;
      const height = await page.$eval(list, el => el.clientHeight);
      await page.mouse.move(x, b.y + b.height / 2);
      await page.mouse.down();
      await page.mouse.move(x, b.y + height);
      await page.mouse.up();
      await page.waitForSelector(wrap + ".can-up:not(.can-down) > .k-thumb");
      t.eq(await page.$eval(list, el => getComputedStyle(el).getPropertyValue("--ft").trim()), "28px", "顶端淡出 28 像素");
      t.ok(await page.$eval(list, el => el.scrollTop > 0 && el.scrollTop + el.clientHeight >= el.scrollHeight - 1), wrap + " 拖动到底");
    }

    await page.$eval(cores, el => { el.style.maxHeight = (el.firstElementChild.scrollHeight - 2) + "px"; });
    await page.waitForSelector(cores + ".is-fits:not(.can-up):not(.can-down)");
    t.eq(await page.$eval(cores + " > .s3-list", el => el.scrollHeight - el.clientHeight), 2, "构造 2 像素高度差");
    t.ok(await page.isHidden(cores + " > .k-thumb"), "仅差 2 像素时隐藏细条");

    await page.click('.s3-vrow[data-ver="1.12.2"]');
    await page.fill(".s3-vfind-in", "1.21.4");
    await page.waitForSelector(versions + ".is-fits .s3-vrow");
    t.eq(await page.locator(".s3-vrow").count(), 1, "筛选后旧选中框不占用滚动空间");
    await page.fill(".s3-vfind-in", "");
    await page.waitForSelector(versions + ".can-down > .k-thumb");
    await page.click('.s3-play[data-play="other"]');
    await page.click('[data-core-pick="banner"]');
    await page.waitForSelector(versions + ".is-fits .s3-vrow.is-on");
    t.eq(await page.locator(".s3-vrow").count(), 2, "切换核心后按新版本列表更新");
  },

  "原版 3 步与非原版 4 步、排除 other 核心、旧地址别名与深浅色无滚动条": async t => {
    const page = await t.open("#/create", { theme: "light" });
    await page.waitForFunction(() => location.hash === "#/new");
    await page.waitForSelector(".s3-plays");

    // 1280×800 浅色无竖向滚动条
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280×800 浅色下新建向导不应出现竖向滚动条");

    // 默认在插件分类（Paper），底部 #wnav 应显示 4 个步骤小点，底部 #dock 应沉下
    await page.waitForSelector("#wnav:not(.wnav-hidden) .wnav-dot");
    t.eq(await page.$$eval("#wnav .wnav-dot", els => els.length), 4, "非原版核心应为 4 步");
    t.ok(await page.$eval("#dock", el => el.classList.contains("dock-sunk")), "进入向导后底部胶囊应沉下");

    // 不出现 `other` 核心
    await page.click('.s3-play[data-play="other"]');
    const otherCores = await page.$$eval("[data-core-pick]", els => els.map(e => e.dataset.corePick));
    t.ok(!otherCores.includes("other"), "新建向导「其他」玩法分类不应出现 other（按原样启动）核心");

    // 切换到原版：步骤变为 3 步，核心列收起
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForFunction(() => document.querySelectorAll("#wnav .wnav-dot").length === 3);
    t.ok(await page.$eval(".s3-pick", el => el.classList.contains("is-two")), "原版玩法应切换为两列");

    // 底部 4 个导入捷径均存在
    const alts = await page.$$eval(".s3-alt-link", els => els.map(e => [e.textContent.trim(), e.getAttribute("href")]));
    t.eq(alts, [
      ["导入整合包", "#/import/modpack"],
      ["导入地图存档", "#/import/map"],
      ["导入交接包", "#/import/transfer"],
      ["接管本地服", "#/import/adopt"],
    ], "底部四条导入捷径应与规范一致");
  },

  "完整 4 步建服：草稿待装清单（B3-20）、64×64 图标裁剪（A2）、白名单芯片（B3-04）与 C10 随建隧道": async t => {
    await t.state({
      taskStage: 4,
      accounts: { openfrp: { state: "connected", name: "测试账号", group: "普通用户" } },
    });

    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "深色模式第一步不应有竖向滚动条");

    // 常用版本标签应出现（如 Paper 的 1.21.4 / 1.20.1）
    const tags = await page.$$eval(".s3-vrow .s3-tag", els => els.map(e => e.textContent.trim()));
    t.ok(tags.includes("最新") && tags.includes("常用"), "版本列表应包含最新与常用标签：" + JSON.stringify(tags));

    // Step 1 → Step 2（待装清单）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "深色模式第二步不应有竖向滚动条");
    // 添加首个插件到草稿待装清单，触发 B3-20 衔接
    await page.click(".mc-card .mc-add");
    await page.waitForSelector(".mc-crow");

    // Step 2 → Step 3（配置服务器参数）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "深色模式第三步不应有竖向滚动条");
    t.eq(await page.inputValue(".s3-ie.is-title"), "我的 Paper 服务器", "向导默认名称应照草图显示「我的 Paper 服务器」");
    t.eq(await page.getAttribute("#nw-eula a", "href"), "https://aka.ms/MinecraftEULA", "EULA 链接应使用 aka.ms/MinecraftEULA");
    const flyLabels = await page.$$eval('[aria-label="允许飞行"] .k-seg-opt', els => els.map(e => e.textContent.trim()));
    t.eq(flyLabels, ["开", "关"], "允许飞行分段文案应为「开 / 关」");

    // 修改名称与简介
    await page.fill(".s3-ie.is-title", "向导新服");
    await page.fill(".s3-ie.is-sub", "阶段3端到端测试");

    // A2：上传非 64×64 PNG，自动裁剪为 64×64 PNG data URL
    await page.setInputFiles('.s3-cov input[type="file"]', {
      name: "raw.png",
      mimeType: "image/png",
      buffer: Buffer.from(PNG_2X1_B64, "base64"),
    });
    await page.waitForSelector(".s3-sav.is-icon img");
    const iconSize = await page.evaluate(async () => {
      const src = document.querySelector(".s3-sav.is-icon img")?.src || "";
      if (!src.startsWith("data:image/png;base64,")) return { ok: false };
      const img = new Image();
      await new Promise((ok, fail) => { img.onload = ok; img.onerror = fail; img.src = src; });
      return { ok: true, w: img.naturalWidth, h: img.naturalHeight };
    });
    t.eq(iconSize, { ok: true, w: 64, h: 64 }, "A2 图标应被居中裁剪为精确 64×64 PNG");

    // EULA 未勾选时点下一步应拦下并标红（aria-disabled="true" 仍允许点击触发拦截）
    await page.click("#wnav .wbtn-next", { force: true });
    t.ok(await page.$eval("#nw-eula", el => el.classList.contains("is-bad")), "未同意 EULA 时点击下一步应标红拦下");
    await page.click("#nw-eula .k-sw");

    // Step 3 → Step 4（配置联机与访问）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "深色模式第四步不应有竖向滚动条");

    // B3-04：开启白名单，先输非法名被拒，再输两个合法名生成芯片
    await page.click(".s3-wt-wl .k-sw");
    await page.fill(".s3-wlin", "bad!name");
    await page.keyboard.press("Enter");
    t.ok((await page.textContent(".s3-wlnote")).includes("玩家名不合法"), "非法玩家名应就地报错「玩家名不合法」");
    await page.fill(".s3-wlin", "Steve, Alex");
    await page.keyboard.press("Enter");
    const chips = await page.$$eval(".s3-nchip", els => els.map(e => e.dataset.player));
    t.eq(chips, ["Steve", "Alex"], "应解析出 Steve 与 Alex 两个白名单芯片");

    // C10：切到 OpenFrp 未选节点时「创建服务器」应置为 aria-disabled 并给出原因提示，选节点后放行
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector(".np-nd:not(.is-off)");
    t.eq(await page.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "未选节点时创建按钮应置灰");
    t.eq(await page.getAttribute("#wnav .wbtn-next", "data-tip"), "请先选择节点", "未选节点时创建按钮应提示「请先选择节点」");
    await page.click(".np-nd:not(.is-off)");
    await page.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");

    // 提交创建 → 进入建服任务并自动衔接待装清单安装任务（B3-20）
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/"));

    // 核对后端收到的创建请求字段（icon / whitelist / whitelistPlayers / tunnel）与 B3-20 安装调用
    const req = t.mock.state.lastCreate;
    t.eq(req.name, "向导新服", "应提交修改后的服务器名");
    t.ok(String(req.icon || "").startsWith("data:image/png;base64,"), "应提交裁剪后的 icon data URL");
    t.eq(req.whitelist, true, "请求字段名应为小写 whitelist");
    t.eq(req.whitelistPlayers, ["Steve", "Alex"], "应提交 B3-04 白名单玩家数组");
    t.eq(req.tunnel?.provider, "openfrp", "应提交 C10 随建隧道参数");
    await t.until(() => !!t.mock.state.modcart.lastInstall, "B3-20：建服完成后应自动触发待装清单安装");
    t.eq(t.mock.state.modcart.lastInstall.inst, "向导新服", "B3-20 待装清单应安装到新建服务器");
  },

  "409 端口冲突跳回标红与失败任务返回修改恢复草稿": async t => {
    t.allowErrors = true;
    // 1. 409 portBusy 跳回配置步并标红端口框
    await t.state({
      portBusy: 25565,
      stage3: {
        tasks: {
          "t-back-fail": {
            id: "t-back-fail",
            title: "创建服务器 回退测试（vanilla 1.21.4）",
            kind: "",
            steps: [{ name: "下载服务端核心", status: "error" }],
            ended: true,
            error: "模拟建服失败",
            canRetry: false,
            log: ["❌ 模拟建服失败"],
          },
        },
      },
    });

    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    // 选原版快速走 3 步
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "冲突端口服");
    await page.fill("#nw-port", "25565");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");

    // 模拟 POST /api/instances 返回 409 portBusy，然后再次提交走失败任务验证返回修改
    let callCount = 0;
    await page.route("**/api/instances", async route => {
      if (route.request().method() !== "POST") return route.continue();
      callCount++;
      if (callCount === 1) {
        return route.fulfill({
          status: 409,
          contentType: "application/json; charset=utf-8",
          body: JSON.stringify({ ok: false, error: "端口 25565 已被占用", portBusy: { port: 25565 } }),
        });
      }
      return route.fulfill({
        status: 200,
        contentType: "application/json; charset=utf-8",
        body: JSON.stringify({ ok: true, data: { taskId: "t-back-fail" } }),
      });
    });

    await page.click("#wnav .wbtn-next");
    // 应自动跳回配置步并标红端口
    await page.waitForSelector("#nw-port.is-bad");
    t.ok((await page.textContent(".s3-g-port .s3-fld-note")).includes("25565"), "409 portBusy 应跳回配置步并就地提示端口冲突");

    // 改端口重新提交 → 进入失败任务 → 点「返回修改」恢复服务器名
    await page.fill("#nw-port", "25568");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash === "#/task/t-back-fail");
    await page.waitForSelector("#t-back-edit");
    await page.click("#t-back-edit");
    await page.waitForFunction(() => location.hash === "#/new");
    // 切回配置步验证名称与端口均已恢复
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector(".s3-cov");
    t.eq(await page.inputValue(".s3-ie.is-title"), "冲突端口服", "点「返回修改」后应恢复填写过的服务器名称");
    t.eq(await page.inputValue("#nw-port"), "25568", "点「返回修改」后应恢复填写过的端口");
    const unexpected = t.errors.filter(e => !String(e).includes("409 (Conflict)"));
    t.eq(unexpected, [], "除预期的 409 响应日志外不应有其他页面报错");
  },

  "复审回归（#1/#2/#3/#4/#5 及建议 #2/#11）：空名单白名单、局域网锁穿透、serversRoot 与 slugify、名称校验、返回修改衔接 B3-20 与代理端": async t => {
    t.allowErrors = true;

    // 1. #3/#4 + 建议 #11：自定义 serversRoot（含中文路径测 Mohist/Banner 告警）、中文名按创建时间命名、名称 maxlength=40 与第三步就地拦截非法/重名
    await t.state({ stage3: { serversRoot: "E:\\我的服务器" } });
    const page = await t.open("#/new", { theme: "light" });
    await page.waitForSelector(".s3-vrow.is-on");

    // 建议 #2：切换核心期间版本列表加载中应禁下一步
    let releaseVer = null;
    await page.route("**/api/mcversions*core=fabric*", async route => {
      await new Promise(r => { releaseVer = r; });
      await route.continue();
    });
    await page.click('.s3-play[data-play="mod"]');
    await page.waitForSelector('[data-core-pick="fabric"]');
    await page.click('[data-core-pick="fabric"]');
    await t.until(() => !!releaseVer, "应发出 fabric 版本请求");
    t.eq(await page.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "版本加载中下一步应置灰拦截");
    releaseVer();
    await page.waitForSelector(".s3-vrow.is-on");

    // 切到「其他」→ Banner（验证非 ASCII 路径提示）与 Velocity（代理端隐藏简介与规则说明）
    await page.click('.s3-play[data-play="other"]');
    await page.waitForSelector('[data-core-pick="banner"]');
    await page.click('[data-core-pick="banner"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next"); // step 2 cart
    await page.waitForSelector(".mc-card");
    await page.click("#wnav .wbtn-next"); // step 3 config
    await page.waitForSelector(".s3-cov");

    t.eq(await page.getAttribute(".s3-ie.is-title", "maxlength"), "40", "#4 名称框 maxlength 应为 40");
    await page.fill(".s3-ie.is-title", "天空之城");
    const pathInfo = await page.evaluate(() => ({
      txt: document.querySelector(".s3-path-txt")?.textContent || "",
      note: document.querySelector(".s3-g-path .s3-fld-note")?.textContent || "",
    }));
    t.ok(pathInfo.txt.includes("E:\\我的服务器") && pathInfo.txt.includes("按创建时间命名"), "#3 应读 serversRoot 且中文名回退按创建时间命名，实际：" + pathInfo.txt);
    t.ok(pathInfo.note.includes("Banner") || pathInfo.note.includes("英文"), "#3 Banner 遇非英文路径应标红告警，实际：" + pathInfo.note);

    // #4 非法字符、. / .. / 末尾点、超 40 字粘贴（不失焦直点下一步）与重名在第三步就地拦截标红
    await page.fill(".s3-ie.is-title", "bad:name");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next", { force: true });
    t.ok(await page.$eval(".s3-ie.is-title", el => el.classList.contains("is-bad")), "#4 非法字符应在第三步就地标红");
    t.ok((await page.textContent(".s3-name-err")).length > 0, "#4 应就地展示非法字符原因");

    for (const badDot of [".", "..", "name."]) {
      await page.fill(".s3-ie.is-title", badDot);
      await page.click("#wnav .wbtn-next", { force: true });
      t.ok(await page.$eval(".s3-ie.is-title", el => el.classList.contains("is-bad")), `#4 不失焦直点下一步应拦截「${badDot}」`);
      t.eq((await page.textContent(".s3-name-err")).trim(), "服务器名称不合法", `#4 「${badDot}」应就地提示不合法`);
    }

    await page.evaluate(() => {
      const inp = document.querySelector(".s3-ie.is-title");
      inp.value = "甲".repeat(41);
      inp.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await page.click("#wnav .wbtn-next", { force: true });
    t.ok(await page.$eval(".s3-ie.is-title", el => el.classList.contains("is-bad")), "#4 超 40 字粘贴应在第三步就地标红");
    t.ok((await page.textContent(".s3-name-err")).includes("40"), "#4 超 40 字应就地提示长度限制");

    await page.fill(".s3-ie.is-title", "生存服 · 朋友");
    await page.click("#wnav .wbtn-next", { force: true });
    t.ok(await page.$eval(".s3-ie.is-title", el => el.classList.contains("is-bad")), "#4 重名应在第三步就地标红");
    t.ok((await page.textContent(".s3-name-err")).includes("同名"), "#4 应就地提示重名");

    // #3：非英文 serversRoot 下 Mohist 同样触发路径标红告警
    await page.click("#wnav .wbtn-back");
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector('[data-core-pick="mohist"]');
    await page.click('[data-core-pick="mohist"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "中文测试服");
    const mohistWarn = await page.$eval(".s3-g-path .s3-fld-note", el => ({
      bad: el.classList.contains("is-bad"),
      txt: el.textContent.trim(),
    }));
    t.ok(mohistWarn.bad && mohistWarn.txt.includes("Mohist"), "#3 非英文 serversRoot 下 Mohist 应标红告警：" + JSON.stringify(mohistWarn));

    // 建议 #11：切回第一步选 Velocity 代理端，第三步不显示简介框且右栏显示代理说明
    await page.click("#wnav .wbtn-back");
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector('[data-core-pick="velocity"]');
    await page.click('[data-core-pick="velocity"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    t.eq(await page.$(".s3-ie.is-sub"), null, "建议 #11 代理端第三步不应显示简介输入框");
    t.eq((await page.textContent(".s3-pnote")).trim(), "代理端仅负责转发，无游戏规则", "建议 #11 代理端右栏应显示草图说明");

    // 2. #1 + #2：局域网设备（local: false）穿透全部锁死、白名单开启且空名单可直接建服且请求不带 tunnel；同时验证仿真后端非本机带 tunnel 回 403
    await t.state({
      local: false,
      stage3: { serversRoot: "D:\\CustomServers", frps: { addr: "frp.example.com", port: 7000, tokenSet: true } },
    });
    const lanPage = await t.open("#/new");
    await lanPage.waitForSelector(".s3-vrow.is-on");
    await lanPage.click('.s3-play[data-play="vanilla"]');
    await lanPage.waitForSelector(".s3-vrow.is-on");
    await lanPage.click("#wnav .wbtn-next");
    await lanPage.waitForSelector(".s3-cov");
    await lanPage.fill(".s3-ie.is-title", "LanEmptyWL");
    await lanPage.click("#nw-eula .k-sw");
    await lanPage.click("#wnav .wbtn-next");
    await lanPage.waitForSelector(".np-root");

    // 打开白名单但保持空名单：不应出现「名单是空的」且可建服
    await lanPage.click(".s3-wt-wl .k-sw");
    t.ok(!(await lanPage.textContent(".s3-who")).includes("名单是空的"), "#1 空名单不应显示「名单是空的」");
    t.ok(await lanPage.$eval('.np-vcard[data-via="openfrp"]', el => el.classList.contains("is-off")), "#2 局域网应锁定 OpenFrp");
    t.ok(await lanPage.$eval('.np-vcard[data-via="natfrp"]', el => el.classList.contains("is-off")), "#2 局域网应锁定樱花穿透");
    t.ok(await lanPage.$eval(".np-frpp", el => el.classList.contains("is-off")), "#2 局域网应锁定自建 frps");

    // 验证仿真后端非本机带 tunnel 回 403
    const status403 = await lanPage.evaluate(async () => {
      const r = await fetch("/api/instances", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: "BadLanTun", core: "vanilla", mc: "1.21.4", xmxMb: 2048, port: 25579, eula: true, tunnel: { provider: "openfrp", node: 12 } }),
      });
      return r.status;
    });
    t.eq(status403, 403, "#2 仿真后端非本机带 tunnel 应返回 403");

    await lanPage.click("#wnav .wbtn-next");
    await lanPage.waitForFunction(() => location.hash.startsWith("#/task/"));
    const lanReq = t.mock.state.lastCreate;
    t.eq(lanReq.name, "LanEmptyWL", "#1 空名单白名单应成功建服");
    t.eq(lanReq.whitelist, true, "#1/#13 应发送小写 whitelist: true");
    t.ok(!lanReq.whitelistPlayers || lanReq.whitelistPlayers.length === 0, "#1 空名单白名单不应携带玩家");
    t.eq("tunnel" in lanReq, false, "#2 局域网建服请求不应携带 tunnel");

    // 3. #5：建服失败点「返回修改」后再提交，仍调用 /api/modcart/draft/target 并衔接 B3-20 待装清单安装
    await t.state({
      local: true,
      taskStage: 4,
      modCart: { reset: true },
      stage3: {
        tasks: {
          "t-b320-fail": {
            id: "t-b320-fail",
            title: "创建服务器 回退待装服（paper 1.21.4）",
            kind: "",
            steps: [{ name: "下载服务端核心", status: "error" }],
            ended: true,
            error: "模拟首次建服失败",
            canRetry: false,
            log: ["❌ 模拟首次建服失败"],
          },
        },
      },
    });
    const b320Page = await t.open("#/new");
    let targetCalls = 0;
    let createCalls = 0;
    await b320Page.route("**/api/modcart/draft/target", async route => {
      targetCalls++;
      await route.continue();
    });
    await b320Page.route("**/api/instances", async route => {
      if (route.request().method() !== "POST") return route.continue();
      createCalls++;
      if (createCalls === 1) {
        return route.fulfill({
          status: 200,
          contentType: "application/json; charset=utf-8",
          body: JSON.stringify({ ok: true, data: { taskId: "t-b320-fail" } }),
        });
      }
      return route.continue();
    });
    await b320Page.waitForSelector(".s3-vrow.is-on");
    await b320Page.click("#wnav .wbtn-next");
    await b320Page.waitForSelector(".mc-card .mc-add");
    await b320Page.click(".mc-card .mc-add");
    await b320Page.waitForSelector(".mc-crow");
    await b320Page.click("#wnav .wbtn-next");
    await b320Page.waitForSelector(".s3-cov");
    await b320Page.fill(".s3-ie.is-title", "回退待装服");
    await b320Page.click("#nw-eula .k-sw");
    await b320Page.click("#wnav .wbtn-next");
    await b320Page.waitForSelector(".np-root");
    await b320Page.click("#wnav .wbtn-next");
    await b320Page.waitForFunction(() => location.hash === "#/task/t-b320-fail");

    // 点击「返回修改」后再点「创建服务器」
    await b320Page.waitForSelector("#t-back-edit");
    await b320Page.click("#t-back-edit");
    await b320Page.waitForFunction(() => location.hash === "#/new");
    await b320Page.waitForSelector(".np-root");
    const targetBefore = targetCalls;
    await b320Page.click("#wnav .wbtn-next");
    await b320Page.waitForFunction(() => location.hash.startsWith("#/task/"));
    await t.until(() => targetCalls > targetBefore, "#5 返回修改再提交应再次调用 /api/modcart/draft/target");
    await t.until(() => !!t.mock.state.modcart.lastInstall && t.mock.state.modcart.lastInstall.inst === "回退待装服", "#5 返回修改再提交后 B3-20 应继续安装待装清单");
  },

  "选好模组再退回去换游戏版本：新版本没有文件的模组在原行标出，不重复、不算缺前置；换回来前置恢复（#278）": async t => {
    await t.state({ modCart: { reset: true, mcOnly: { jei: ["1.20.4"] } } });
    const page = await t.open("#/new", { reducedMotion: "reduce" });
    const pickVersion = async mc => {
      await page.click(`.s3-vrow[data-ver="${mc}"]`);
      await page.waitForSelector(`.s3-vrow.is-on[data-ver="${mc}"]`);
      await page.click("#wnav .wbtn-next");
    };
    const goBack = async () => {
      await page.click("#wnav .wbtn-back");
      await page.waitForSelector(".s3-vrow.is-on");
    };
    const look = () => page.evaluate(() => ({
      rows: [...document.querySelectorAll(".mc-crow:not(.is-out)")].map(r => [r.dataset.rk, r.querySelector(".mc-ftag")?.textContent || ""]),
      count: document.querySelector(".mc-cnt").textContent,
      note: document.querySelector(".mc-cnote").textContent,
    }));
    const fits = { rows: [["mr:jei", ""], ["dep:architectury", "前置"]], count: " · 2", note: "" };

    await page.waitForSelector(".s3-vrow.is-on");
    await page.click('.s3-play[data-play="mod"]');
    await page.click('[data-core-pick="neoforge"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await pickVersion("1.20.4");
    await page.click('.mc-card[data-pid="jei"]');
    await page.waitForSelector('.mc-crow[data-rk="dep:architectury"]');
    t.eq(await look(), fits, "1.20.4：主模组和自动前置各一行");

    await goBack();
    await pickVersion("1.21.1");
    await t.until(async () => (await look()).note !== "", "按 1.21.1 核对完");
    t.eq(await look(), { rows: [["mr:jei", "无可用版本"]], count: " · 1", note: "可安装 0 项，1 项无可用版本" }, "1.21.1：只有原来那一行，写明装不了");
    t.eq(await page.textContent('.mc-crow[data-rk="mr:jei"] .mc-crow-why'), "没有 neoforge 1.21.1 能用的版本", "原因写在原行");

    await goBack();
    await pickVersion("1.20.4");
    await page.waitForSelector('.mc-crow[data-rk="dep:architectury"]');
    t.eq(await look(), fits, "换回 1.20.4：标记去掉，前置恢复");
  },

  "二次复审补强：纯英文 serversRoot + 中文名对 Mohist/Banner 不误报，以及 /api/memcap 失败弹错不画假格子": async t => {
    t.allowErrors = true;

    // 1. #3 反向断言：纯英文 serversRoot + 中文服务器名时，最终目录按创建时间命名且不含非 ASCII，Mohist 与 Banner 均不得误报
    await t.state({ stage3: { serversRoot: "D:\\Servers" } });
    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");

    for (const coreId of ["mohist", "banner"]) {
      await page.click('.s3-play[data-play="other"]');
      await page.waitForSelector(`[data-core-pick="${coreId}"]`);
      await page.click(`[data-core-pick="${coreId}"]`);
      await page.waitForSelector(".s3-vrow.is-on");
      await page.click("#wnav .wbtn-next");
      await page.waitForSelector(".mc-card");
      await page.click("#wnav .wbtn-next");
      await page.waitForSelector(".s3-cov");

      await page.fill(".s3-ie.is-title", "中文天空之城");
      const info = await page.evaluate(() => {
        const noteEl = document.querySelector(".s3-g-path .s3-fld-note");
        return {
          pathTxt: document.querySelector(".s3-path-txt")?.textContent || "",
          noteTxt: noteEl?.textContent.trim() || "",
          noteBad: !!noteEl?.classList.contains("is-bad"),
        };
      });
      t.ok(info.pathTxt.includes("D:\\Servers") && info.pathTxt.includes("按创建时间命名"), `#3 ${coreId} 纯英文 root + 中文名应按创建时间命名：` + info.pathTxt);
      t.eq(info.noteBad, false, `#3 ${coreId} 纯英文 root + 中文名不应标红误报`);
      t.eq(info.noteTxt, "", `#3 ${coreId} 纯英文 root + 中文名不应产生路径告警文案`);

      // 退回第一步以测下一个核心
      await page.click("#wnav .wbtn-back");
      await page.click("#wnav .wbtn-back");
      await page.waitForSelector(".s3-plays");
    }

    // 2. 建议 #3：/api/memcap 失败时弹出 toastErr 且不绘制 16 GB 假内存格子
    const memPage = await t.open("#/new", {
      setup: async ctx => {
        await ctx.route("**/api/app", async route => {
          const res = await route.fetch();
          const json = await res.json();
          if (json?.data) {
            delete json.data.ramMb;
            delete json.data.availRamMb;
          }
          return route.fulfill({ status: res.status(), contentType: "application/json; charset=utf-8", body: JSON.stringify(json) });
        });
        await ctx.route("**/api/memcap", route => route.fulfill({
          status: 500,
          contentType: "application/json; charset=utf-8",
          body: JSON.stringify({ ok: false, error: "模拟读取内存失败" }),
        }));
      },
    });
    await memPage.waitForSelector(".k-toast.is-err");
    t.ok((await memPage.textContent(".k-toast.is-err .k-toast-msg")).includes("读取系统内存信息失败"), "建议 #3 /api/memcap 失败应弹出错误提示");
    await memPage.click('.s3-play[data-play="vanilla"]');
    await memPage.waitForSelector(".s3-vrow.is-on");
    await memPage.click("#wnav .wbtn-next");
    await memPage.waitForSelector(".mg-cells");
    t.eq(await memPage.$$eval(".mg-cell", els => els.length), 0, "建议 #3 /api/memcap 失败时不应绘制 16 GB 假内存格子");
    t.ok((await memPage.textContent(".mg-leg")).includes("—"), "建议 #3 /api/memcap 失败时图例数值应显示占位符 —");

    const unexpected = t.errors.filter(e => !String(e).includes("500 (Internal Server Error)"));
    t.eq(unexpected, [], "除预期的 500 响应日志外不应有其他页面报错");
  },

  "模组核心默认选「常用」版本，插件核心默认最新；局域网上导入整合包灰掉、点了拦下说原因、不发上传": async t => {
    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    t.eq((await page.textContent(".s3-vrow.is-on .s3-tag")).trim(), "最新", "Paper 默认应选最新正式版");
    await page.click('.s3-play[data-play="mod"]');
    for (const [coreId, want] of [["forge", "1.20.1"], ["neoforge", "1.21.1"], ["fabric", "1.21.1"]]) {
      await page.waitForSelector(`[data-core-pick="${coreId}"]`);
      await page.click(`[data-core-pick="${coreId}"]`);
      await page.waitForSelector(`.s3-vrow[data-ver="${want}"].is-on`);
      t.eq((await page.textContent(".s3-vrow.is-on .s3-tag")).trim(), "常用", `${coreId} 默认应选标了「常用」的 ${want}`);
    }
    const localAlt = await page.$eval('.s3-alt-link[href="#/import/modpack"]', el => el.getAttribute("aria-disabled"));
    t.eq(localAlt, null, "本机打开时导入整合包捷径不应灰掉");

    await t.state({ local: false });
    const lan = await t.open("#/new");
    const uploads = [];
    lan.on("request", r => { if (r.url().includes("/api/import/modpack/upload")) uploads.push(r.url()); });
    await lan.waitForSelector('.s3-alt-link[href="#/import/modpack"][aria-disabled="true"]');
    const others = await lan.$$eval('.s3-alt-link:not([href="#/import/modpack"])', els => els.map(e => e.getAttribute("aria-disabled")));
    t.eq(others, [null, null, null], "局域网上其余三条导入捷径不灰");
    await lan.click('.s3-alt-link[href="#/import/modpack"]', { force: true });
    await lan.waitForSelector(".k-tip.is-on");
    t.ok((await lan.textContent(".k-tip")).includes("导入整合包仅支持在本机操作"), "点灰掉的捷径应弹出原因");
    t.eq(await lan.evaluate(() => location.hash), "#/new", "点灰掉的捷径不应跳转");

    // 移开鼠标并关闭第一次提示。换页期间还会有滚动、焦点和指针事件，都会收起提示。
    await lan.mouse.move(0, 0);
    await lan.keyboard.press("Escape");
    await lan.waitForSelector(".k-tip.is-on", { state: "hidden" });
    await lan.evaluate(() => { location.hash = "#/import/modpack"; });
    await lan.waitForSelector('#pages > .pg:not([inert]) .imp-dz[aria-disabled="true"]');
    await waitForMotion(lan, "#pages > .pg");
    await lan.setInputFiles('#pages > .pg:not([inert]) input[aria-label="选择整合包文件"]', { name: "lan-pack.mrpack", mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04lan") });
    await lan.waitForSelector(".k-tip.is-on");
    t.ok((await lan.textContent(".k-tip")).includes("导入整合包仅支持在本机操作"), "局域网选了文件应就地说原因");
    t.eq(uploads, [], "局域网上不应发出整合包上传请求");
    t.eq(t.errors, [], "不应有页面报错");
  },

  "PR #43 M5a：Linux 远程管理员（canManage）新建页底部「导入整合包」不灰且可跳转，权限变化可解除灰态": async t => {
    // 1. 先以 Windows 局域网非管理员打开，使 appInfo 缓存 canManage=false，验证初始灰态
    await t.state({ platform: "windows", headless: false, local: false });
    const page = await t.open("#/new");
    await page.waitForSelector('.s3-alt-link[href="#/import/modpack"][aria-disabled="true"]');

    // 2. 切为 Linux 远程管理员（local: false, headless: true -> canManage: true），就地刷新 appInfo 后应主动解除灰态
    await t.state({ platform: "linux", headless: true, local: false });
    await page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      await appInfo.refresh();
    });
    await t.until(() => page.evaluate(() => {
      const a = document.querySelector('.s3-alt-link[href="#/import/modpack"]');
      return !!a && a.getAttribute("aria-disabled") === null && !a.dataset.hold;
    }), "Linux 远程管理员下「导入整合包」捷径应解除灰态");

    // 3. 点击可正常跳转到 #/import/modpack 且上传区可用
    await page.click('.s3-alt-link[href="#/import/modpack"]');
    await t.until(() => page.evaluate(() => location.hash === "#/import/modpack"), "点击「导入整合包」应进入导入整合包页面");
    await page.waitForSelector(".imp-dz");
    t.eq(await page.$eval(".imp-dz", el => el.getAttribute("aria-disabled")), null, "Linux 远程管理员下整合包上传区不应灰掉");
    t.eq(t.errors, [], "不应有页面报错");
  },

  "新建向导：本机 Windows 窗口第一步标题行右边有云服务器链接（点了去 #/settings/cloud），切到第二步、局域网浏览器和 Linux 上没有": async t => {
    const LINK = ".s3-cloudlink";
    const linkShown = page => page.evaluate(() => {
      const a = document.querySelector(".s3-cloudlink");
      return !!a && !a.hidden;
    });
    // 等程序信息落定（链接是否出现要等 appInfo，负向断言不能等不到数据就当通过）
    const appReady = page => page.evaluate(async () => {
      const { appInfo } = await import("./js/core/data.js");
      await appInfo.load();
    });

    // 本机 Windows 窗口版：第一步有这行链接
    let page = await t.open("#/new", { host: true });
    await page.waitForSelector(".s3-vrow.is-on");
    await t.until(() => linkShown(page), "第一步出现云服务器链接", 5000);
    t.ok((await page.textContent(LINK)).includes("不想在本机开服？不妨看看云服务器！"), "链接文字");
    t.eq(await page.$$eval(`${LINK} .ico`, els => els.length), 1, "链接后面跟一个箭头图标");
    t.ok(!(await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight)), "1280×800 下不出竖向滚动条");
    // 点了去 #/settings/cloud
    await page.click(LINK);
    await t.until(() => page.evaluate(() => location.hash === "#/settings/cloud"), "点了去 #/settings/cloud");

    // 切到第二步就没有：回向导、走一步
    await page.evaluate(() => { location.hash = "#/new"; });
    await page.waitForSelector(".s3-vrow.is-on");
    await t.until(() => linkShown(page), "回第一步链接又在", 5000);
    await page.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");
    t.ok(!(await linkShown(page)), "切到第二步链接没了");

    // 局域网浏览器里（local: false，没有窗口宿主）：没有
    await t.state({ local: false });
    page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    await appReady(page);
    t.ok(!(await linkShown(page)), "局域网浏览器里没有");

    // Linux 无界面版（即使模拟窗口宿主）：没有
    // local 要恢复成 true：上一段设了 false，不恢复的话这里测的其实还是「不是本机」（Codex 12-20 复审）
    await t.state({ platform: "linux", headless: true, local: true });
    page = await t.open("#/new", { host: true });
    await page.waitForSelector(".s3-vrow.is-on");
    await appReady(page);
    t.ok(!(await linkShown(page)), "Linux 上没有");
  },

  "第 4 步白名单关着时，看不见的名单输入框聚焦不了；打开以后才行": async t => {
    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");

    // [名单框 inert 没有, 输入框聚焦上了没有]
    const look = () => page.evaluate(() => {
      const box = document.querySelector(".s3-wnames"), inp = box.querySelector(".s3-wlin");
      document.activeElement?.blur();
      inp.focus();
      return [box.inert, document.activeElement === inp];
    });
    t.eq(await look(), [true, false], "白名单关着：名单框是透明的，里面的输入框不该能聚焦");
    await page.click(".s3-wt-wl .k-sw");
    t.eq(await look(), [false, true], "白名单打开以后输入框能聚焦");
    await page.click(".s3-wt-wl .k-sw");
    t.eq(await look(), [true, false], "再关上，又聚焦不了");
  },
};
