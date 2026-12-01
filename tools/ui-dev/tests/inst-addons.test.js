// 服务器详情页 · 插件 / 模组标签测试（B4-11 / B4-12 / C5 / A31）。
"use strict";

const addonsUrl = name => `#/inst/${encodeURIComponent(name)}/addons`;

module.exports = {
  "已安装列表、缺前置跳搜索、双向联动更新（保留 .disabled）与删除进已删除（B4-11/B4-12）": async t => {
    await t.state({
      stage4: {
        active: true,
        addons: {
          "机械动力整合包": [
            {
              file: "sophisticatedcore-1.0.jar",
              id: "sophisticatedcore",
              name: "Sophisticated Core",
              version: "1.0.0",
              recognized: true,
              projectId: "sophcore",
              update: { from: "1.0.0", to: "1.2.0", versionId: "v2", fileName: "sophisticatedcore-1.2.jar", url: "https://cdn.modrinth.com/a.jar", sha1: "1111111111111111111111111111111111111111", size: 1000 },
            },
            {
              file: "sophisticatedbackpacks-1.0.jar",
              id: "sophisticatedbackpacks",
              name: "Sophisticated Backpacks",
              version: "1.0.0",
              recognized: true,
              projectId: "sophbp",
              needs: ["sophisticatedcore-1.0.jar"],
              missingDeps: ["Curios"],
              update: { from: "1.0.0", to: "1.2.0", versionId: "v2", fileName: "sophisticatedbackpacks-1.2.jar", url: "https://cdn.modrinth.com/b.jar", sha1: "2222222222222222222222222222222222222222", size: 2000 },
            },
            {
              file: "journeymap-1.0.jar.disabled",
              id: "journeymap",
              name: "JourneyMap",
              version: "1.0.0",
              disabled: true,
              recognized: true,
              projectId: "jmap",
              needs: ["sophisticatedbackpacks-1.0.jar"],
              update: { from: "1.0.0", to: "1.1.0", versionId: "v2", fileName: "journeymap-1.1.jar", url: "https://cdn.modrinth.com/c.jar", sha1: "3333333333333333333333333333333333333333", size: 3000 },
            },
          ],
        },
      },
      instPending: {
        "机械动力整合包": {
          pending: [{ id: "p1", path: "mods/x.jar", reason: "nohash", options: ["skip", "local"] }],
          skipped: [],
        },
      },
    });

    const page = await t.open(addonsUrl("机械动力整合包"));
    await page.waitForSelector(".ad-row");

    // 1280×800 无外层竖向滚动条
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.eq(overflow, false, "1280×800 下不应出现外层竖向滚动条");

    // 顶部显示整合包未装上文件提示
    t.ok((await page.textContent(".ad-notice-row")).includes("有 1 个整合包文件没装上"), "已安装顶部展示未装上提示行");

    // 全部更新 · 3 按钮存在
    t.ok((await page.textContent(".ad-allup-btn")).includes("全部更新 · 3"), "显示全部更新数量");

    // 点中间项 Sophisticated Backpacks 的「更新」，应双向联动更新前置 Core 与下游停用项 JourneyMap 且保留 .disabled
    await page.click('.ad-row[data-file="sophisticatedbackpacks-1.0.jar"] .ad-up-btn');
    await t.until(() => t.mock.state.stage4.lastModUpdate && t.mock.state.stage4.lastModUpdate.planned.length === 3, "双向联动计划含全部 3 项");
    await page.waitForSelector('.ad-row[data-file="journeymap-1.1.jar.disabled"]');
    t.ok((await page.textContent('.ad-row[data-file="sophisticatedbackpacks-1.2.jar"]')).includes("已更新 1.2.0"), "直接更新项显示已更新标签");
    t.ok((await page.textContent('.ad-row[data-file="sophisticatedcore-1.2.jar"]')).includes("随 Sophisticated Backpacks 更新"), "联动前置显示随源项更新标签");
    t.eq(t.mock.state.stage4.modTrash["机械动力整合包"].length, 3, "旧包移入已删除列表");

    // 点击「缺前置 Curios」跳到「添加」并填入搜索词
    await page.click('.ad-dep-chip:has-text("缺前置 Curios")');
    await t.until(async () => await page.evaluate(() => document.querySelector(".ad-page").classList.contains("ad-mode-add")), "点缺前置自动切到添加视图");
    t.eq(await page.inputValue(".mc-findin input"), "Curios", "自动填入缺前置名称到搜索框");

    // 切回已安装，删除停用项
    await page.click('.mc-browse .k-seg button:first-of-type');
    await page.waitForSelector('.ad-row[data-file="journeymap-1.1.jar.disabled"]');
    await page.click('.ad-row[data-file="journeymap-1.1.jar.disabled"] .ad-del-btn');
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("保留最近 5 份"), "删除确认框说明移入已删除并保留最近 5 份");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.locator('.ad-row[data-file="journeymap-1.1.jar.disabled"]').count()) === 0, "删除后从已安装列表移除");
  },

  "运行中置灰开关/删除/更新；A31 未装完草稿提示块与待装清单全部安装（浅色主题）": async t => {
    await t.state({
      stage4: { active: true },
      modCart: {
        draftInst: "生存服 · 朋友",
        draft: [{ projectId: "spark", slug: "spark", title: "spark", kind: "plugin" }],
      },
    });

    const page = await t.open(addonsUrl("生存服 · 朋友"), { theme: "light" });
    await page.waitForSelector(".ad-row");

    // 生存服 · 朋友 正在运行：开关、更新、删除全部 aria-disabled
    const firstRow = page.locator(".ad-row").first();
    t.eq(await firstRow.locator(".k-sw").getAttribute("aria-disabled"), "true", "运行中开关置灰");
    t.eq(await firstRow.locator(".ad-del-btn").getAttribute("aria-disabled"), "true", "运行中删除置灰");
    t.eq(await page.locator(".ad-allup-btn").getAttribute("aria-disabled"), "true", "运行中全部更新置灰");

    // 右栏顶部出现 A31 未装完草稿提示块，点击「一并安装」并带上草稿 expect
    await page.waitForSelector(".ad-draft-box");
    t.ok((await page.textContent(".ad-draft-box")).includes("新建时挑的 1 项插件还没装上"), "显示 A31 草稿提示块");
    await page.click('.ad-draft-box button:has-text("一并安装")');
    await t.until(() => t.mock.state.modcart.lastInstall && t.mock.state.modcart.lastInstall.includeDraft === true, "点击一并安装触发带 includeDraft 的安装请求");
    await t.until(async () => (await page.locator(".ad-draft-box").count()) === 0, "一并安装完成后隐藏草稿提示块");

    // 切到「添加」，加入一项并点「全部安装」
    await page.click('.mc-browse .k-seg button:nth-of-type(2)');
    await page.waitForSelector(".mc-card:not(.is-done):not(.is-in)");
    await page.click(".mc-card:not(.is-done):not(.is-in)");
    await t.until(async () => (await page.textContent(".mc-install-btn")).includes("全部安装 · "), "待装清单数量更新");
    await page.click(".mc-install-btn");
    await t.until(() => t.mock.state.modcart.lastInstall && t.mock.state.modcart.lastInstall.inst === "生存服 · 朋友" && t.mock.state.modcart.lastInstall.includeDraft === false, "触发待装清单全部安装接口");
  },

  "C5 other 核心单栏仅展示已安装列表、不挂 Modrinth 推荐与更新": async t => {
    await t.state({
      instances: [
        {
          name: "混合端自建服",
          core: "other",
          kind: "game",
          mc: "1.20.1",
          status: "stopped",
          port: 25565,
          xmxMb: 4096,
          javaMajor: 17,
          dir: "D:\\MineDeck\\servers\\other-1",
        },
      ],
    });

    const page = await t.open(addonsUrl("混合端自建服"));
    await page.waitForSelector(".ad-other-col");
    t.eq(await page.locator(".mc-root").count(), 0, "other 核心不挂载 mod-cart 推荐与待装清单");
    t.eq(await page.locator(".ad-allup-btn").count(), 0, "other 核心不显示全部更新");
    t.ok((await page.textContent(".ad-other-tip")).includes("其他（按原样启动）"), "展示 other 核心说明条");
    t.eq(await page.locator(".ad-row").count(), 1, "展示本地文件夹内已有文件");
  },
};
