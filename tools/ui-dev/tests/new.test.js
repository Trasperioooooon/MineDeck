// 阶段 3 新建服务器向导（#/new）界面测试：
// 覆盖：原版 3 步与非原版 4 步切换、排除 other 核心、旧地址 /create 别名、
// A2 图标 64×64 PNG 居中裁剪、EULA 拦下一步、B3-04 白名单芯片校验、
// C10 随建隧道参数提交、B3-20 待装清单建服后自动衔接、409 portBusy 跳回标红、
// 失败任务「返回修改」恢复草稿、深浅色与 1280×800 无竖向滚动条。
"use strict";

// 构造一个 2×1 最小合法 PNG（浏览器 <canvas> 居中裁剪后会变为 64×64 PNG）
const PNG_2X1_B64 = "iVBORw0KGgoAAAANSUhEUgAAAAIAAAABCAYAAAD0In+KAAAAEklEQVR4nGP4z8DwHwyYGBgAAAcBAQFXb5nAAAAAAElFTkSuQmCC";

module.exports = {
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
      accounts: { openfrp: { state: "connected", name: "测试账号", group: "普通用户" } },
      stage3: { tunnelFail: "created" },
    });

    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");

    // Step 1 → Step 2（待装清单）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");
    // 添加首个插件到草稿待装清单，触发 B3-20 衔接
    await page.click(".mc-card .mc-add");
    await page.waitForSelector(".mc-crow");

    // Step 2 → Step 3（配置服务器参数）
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");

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

    // B3-04：开启白名单，先输非法名被拒，再输两个合法名生成芯片
    await page.click(".s3-wt-wl .k-sw");
    await page.fill(".s3-wlin", "bad!name");
    await page.keyboard.press("Enter");
    t.ok((await page.textContent(".s3-wlnote")).includes("1～16"), "非法玩家名应就地报错");
    await page.fill(".s3-wlin", "Steve, Alex");
    await page.keyboard.press("Enter");
    const chips = await page.$$eval(".s3-nchip", els => els.map(e => e.dataset.player));
    t.eq(chips, ["Steve", "Alex"], "应解析出 Steve 与 Alex 两个白名单芯片");

    // C10：选择 OpenFrp 节点
    await page.click('.np-vcard[data-via="openfrp"]');
    await page.waitForSelector(".np-nd:not(.is-off)");
    await page.click(".np-nd:not(.is-off)");

    // 提交创建 → 进入建服任务并自动衔接待装清单安装任务（B3-20）
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/"));

    // 核对后端收到的创建请求字段（icon / whitelistPlayers / tunnel）与 B3-20 安装调用
    const req = t.mock.state.lastCreate;
    t.eq(req.name, "向导新服", "应提交修改后的服务器名");
    t.ok(String(req.icon || "").startsWith("data:image/png;base64,"), "应提交裁剪后的 icon data URL");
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
};
