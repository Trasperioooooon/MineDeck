"use strict";

const client = name => ({ name, mimeType: "application/zip", buffer: Buffer.from("PK\x05\x06" + "\x00".repeat(18)) });

module.exports = {
  "客户端整包：导入页多版本选择后只上传一次，跳过验证直接回到配置": async t => {
    const page = await t.open("#/import/modpack");
    const uploads = [];
    page.on("request", req => { if (req.url().endsWith("/upload")) uploads.push(req.url()); });
    await page.locator('.imp-srcp input[type="file"]').setInputFiles(client("client-multi.zip"));
    const picker = page.getByRole("button", { name: "客户端版本" });
    await t.until(() => picker.isVisible(), "客户端应转入版本选择");
    const run = page.getByRole("button", { name: "分析此版本" });
    t.eq(await run.getAttribute("aria-disabled"), "true", "不能擅自选择第一个版本");
    await picker.click();
    await page.getByRole("option").filter({ hasText: "科技世界" }).click();
    await run.click();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "应进入模组确认", 15000);
    t.ok((await page.locator(".tb-mcov").innerText()).includes("科技世界"), "使用选定的版本");
    t.eq(await page.locator('.tb-spopts .k-select-val').textContent(), "新建世界", "完整客户端默认不带存档");
    await page.click(".tb-nav .wbtn-next");
    await page.getByRole("button", { name: "跳过验证" }).click();
    await t.until(() => page.locator("#imp-q").filter({ hasText: "配置服务器参数" }).isVisible(), "导入页应接住扫描结果", 15000);
    t.eq(uploads.length, 1, "整个流程只上传一次");
    t.ok(t.mock.state.toolbox.spLastBuild.options.promoteWorld === false, "产物没有带入个人存档");
  },

  "客户端整包：标准包可以选择检查模组，沿用上传文件": async t => {
    const page = await t.open("#/import/modpack");
    await page.locator('.imp-srcp input[type="file"]').setInputFiles(client("sample.mrpack"));
    await page.getByRole("button", { name: "检查客户端模组" }).click();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "应进入模组检查", 15000);
  },

  "客户端整包：本机可指定大文件路径，局域网不提供该入口": async t => {
    const page = await t.open("#/toolbox/serverpack");
    await page.getByRole("button", { name: "本机文件路径" }).click();
    await page.getByPlaceholder("本机 ZIP 或 MRPACK 文件的完整路径").fill(require("node:path").resolve("client.zip"));
    await page.getByRole("button", { name: "分析整合包", exact: true }).click();
    await t.until(() => page.locator(".tb-sp2").isVisible(), "应直接读取本机文件", 15000);
    await t.state({ local: false });
    const remote = await t.open("#/toolbox/serverpack");
    await remote.waitForSelector(".tb-sp1");
    t.eq(await remote.getByRole("button", { name: "本机文件路径" }).count(), 0, "远程不应出现读取本机路径的操作");
  },

  "客户端整包：工具箱单版本跳过选择，可选存档": async t => {
    const page = await t.open("#/toolbox/serverpack");
    await page.locator('.tb-sp1 input[type="file"]').setInputFiles(client("client-single.zip"));
    await t.until(() => page.locator(".tb-sp2").isVisible(), "应直接进入模组确认", 15000);
    await page.locator('[data-group="server"] .tb-sprow .k-sw').first().click();
    await t.until(() => !!t.mock.state.toolbox.spLastCheck, "应按当前开关复查依赖");
    await t.until(() => page.locator('.tb-spwarn:has-text("条提醒")').isVisible(), "应显示依赖复查结果");
    await page.locator(".tb-spopts .k-select").click();
    await page.getByRole("option").filter({ hasText: "world" }).click();
    await page.click(".tb-nav .wbtn-next");
    await page.getByRole("button", { name: "跳过验证" }).click();
    await page.click(".tb-nav .wbtn-next");
    await t.until(() => t.mock.state.toolbox.spLastBuild?.options?.world === "world", "应提交选定的存档");
  },
};
