// 服务器详情页 · 插件 / 模组标签测试（B4-11 / B4-12 / C5 / A31）。
"use strict";

const addonsUrl = name => `#/inst/${encodeURIComponent(name)}/addons`;

module.exports = {
  "插件页切换已安装和添加时，只有当前列表的滚动外层占用左栏空间": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(addonsUrl("生存服 · 朋友"), { reducedMotion: "reduce" });
    const browse = ".mc-browse > .mc-scroll.k-scroll";
    await page.waitForSelector(".ad-list-wrap .ad-row");
    await page.waitForSelector(browse, { state: "attached" });
    t.ok(await page.isHidden(browse), "已安装视图隐藏整个浏览区");
    await page.click('.mc-browse .k-seg-opt[data-value="add"]');
    await page.waitForSelector(browse + ".can-down > .k-thumb");
    t.ok(await page.isHidden(".ad-list-wrap"), "添加视图隐藏已安装列表");
    await page.click('.mc-browse .k-seg-opt[data-value="installed"]');
    await page.waitForSelector(".ad-list-wrap .ad-row");
    t.ok(await page.isHidden(browse), "切回后浏览区不占位");
  },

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
              missingDeps: ["Curios", "kotlinforforge"],
              missingSlugs: { Curios: "curios" },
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

    // 点击「缺前置 Curios」跳到「添加」并填入搜索词：后端知道它在 Modrinth 上的 slug（missingSlugs）就搜 slug，并带上 dep（#46）
    await page.click('.ad-dep-chip:has-text("缺前置 Curios")');
    await t.until(async () => await page.evaluate(() => document.querySelector(".ad-page").classList.contains("ad-mode-add")), "点缺前置自动切到添加视图");
    t.eq(await page.inputValue(".mc-findin input"), "curios", "知道 slug 的按 slug 搜");
    await t.until(() => t.mock.state.modcart.searches.some(x => x.q === "curios" && x.dep === true), "缺前置的搜索带上 dep");
    // 不知道 slug 的（只有模组 ID）原样搜，后端会自己推
    await page.click('.mc-browse .k-seg button:first-of-type');
    await page.click('.ad-dep-chip:has-text("缺前置 kotlinforforge")');
    await t.until(async () => (await page.inputValue(".mc-findin input")) === "kotlinforforge", "只有模组 ID 的按模组 ID 搜");
    await t.until(() => t.mock.state.modcart.searches.some(x => x.q === "kotlinforforge" && x.dep === true), "同样带上 dep");

    // 切回已安装，删除停用项
    await page.click('.mc-browse .k-seg button:first-of-type');
    await page.waitForSelector('.ad-row[data-file="journeymap-1.1.jar.disabled"]');
    await page.click('.ad-row[data-file="journeymap-1.1.jar.disabled"] .ad-del-btn');
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("保留最近 5 次"), "删除确认框说明移入已删除并保留最近 5 次");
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

  "40 个模组可滚到最后一项（二.13）、筛选与开关不重建列表（三.4）及首屏不卡查更新（三.6）": async t => {
    const many = Array.from({ length: 40 }, (_, idx) => {
      const n = String(idx + 1).padStart(2, "0");
      return {
        file: `mod-${n}.jar`,
        id: `mod${n}`,
        name: `Test Mod ${n}`,
        version: "1.0.0",
        recognized: true,
        projectId: `pid-${n}`,
        ...(idx === 0 ? {
          update: {
            from: "1.0.0",
            to: "1.1.0",
            versionId: "v2",
            fileName: "mod-01-1.1.jar",
            url: "https://cdn.modrinth.com/mod-01.jar",
            sha1: "4444444444444444444444444444444444444444",
            size: 1024,
          },
        } : {}),
      };
    });
    await t.state({
      stage4: {
        active: true,
        addons: { "机械动力整合包": many },
      },
    });

    let releaseUpdates;
    const updatesHeld = new Promise(r => { releaseUpdates = r; });
    const page = await t.open(addonsUrl("机械动力整合包"), {
      setup: async ctx => {
        await ctx.route("**/api/instances/*/addons*", async route => {
          if (route.request().url().includes("updates=1")) await updatesHeld;
          await route.continue();
        });
      },
    });
    // 三.6：?updates=1 尚未返回时，40 个本地已装模组应已立刻渲染
    await page.waitForSelector('.ad-row[data-file="mod-40.jar"]');
    t.eq(await page.locator(".ad-row").count(), 40, "本地 40 个模组先于查更新渲染完成（三.6）");
    t.eq(await page.locator(".ad-allup-btn").count(), 0, "查更新返回前不显示全部更新");

    // 放行 ?updates=1 后，原地补齐全部更新按钮
    releaseUpdates();
    await page.waitForSelector(".ad-allup-btn");
    t.ok((await page.textContent(".ad-allup-btn")).includes("全部更新 · 1"), "后台查更新返回后补齐全部更新（三.6）");

    // 二.13：滚动已安装列表到底部，第 40 项可见且有自定义细滚动条
    const scrollInfo = await page.evaluate(() => {
      const wrap = document.querySelector(".ad-list-wrap");
      const list = document.querySelector(".ad-list");
      const last = document.querySelector('.ad-row[data-file="mod-40.jar"]');
      if (!wrap || !list || !last) return null;
      list.scrollTop = list.scrollHeight;
      const lr = list.getBoundingClientRect();
      const er = last.getBoundingClientRect();
      return {
        hasScroll: wrap.classList.contains("k-scroll") && !!wrap.querySelector(":scope > .k-thumb"),
        canScroll: list.scrollHeight > list.clientHeight,
        scrolled: list.scrollTop > 0,
        lastVisible: er.bottom <= lr.bottom + 2 && er.top >= lr.top - 2,
      };
    });
    t.ok(scrollInfo && scrollInfo.hasScroll && scrollInfo.canScroll && scrollInfo.scrolled && scrollInfo.lastVisible, "40 个模组可滚动到第 40 项并可见（二.13）");

    // 三.4：打标记在第一行和第二行 DOM 上，筛选和开关切换均不重建行节点
    await page.evaluate(() => {
      document.querySelector('.ad-row[data-file="mod-01.jar"]').__keepRef = "r1";
      document.querySelector('.ad-row[data-file="mod-02.jar"]').__keepRef = "r2";
    });
    const filterIn = page.locator(".ad-filter .k-field-in");
    await filterIn.fill("Test Mod 01");
    await t.until(async () => await page.locator('.ad-row[data-file="mod-02.jar"]').evaluate(el => el.hidden), "过滤隐藏不匹配行");
    await filterIn.fill("");
    await t.until(async () => !(await page.locator('.ad-row[data-file="mod-02.jar"]').evaluate(el => el.hidden)), "清空过滤恢复显示");
    await page.click('.ad-row[data-file="mod-01.jar"] .k-sw');
    await t.until(async () => (await page.locator('.ad-row[data-file="mod-01.jar.disabled"]').count()) === 1, "停用 mod-01 成功");
    const sameNodes = await page.evaluate(() => {
      const r1 = document.querySelector('.ad-row[data-file="mod-01.jar.disabled"]');
      const r2 = document.querySelector('.ad-row[data-file="mod-02.jar"]');
      return !!(r1 && r1.__keepRef === "r1" && r2 && r2.__keepRef === "r2");
    });
    t.ok(sameNodes, "筛选和开关切换均原地更新不重建行节点（三.4）");
  },

  "慢速 ?updates=1 等待期间停用与删除不被回包覆盖，再切换不报 404 且防连点（阻塞-4 / 建议-12）": async t => {
    const initialItems = [
      {
        file: "alpha-mod-1.0.jar",
        id: "alphamod",
        name: "Alpha Mod",
        version: "1.0.0",
        recognized: true,
        projectId: "pid-alpha",
        update: {
          from: "1.0.0",
          to: "1.2.0",
          versionId: "v2",
          fileName: "alpha-mod-1.2.jar",
          url: "https://cdn.modrinth.com/alpha.jar",
          sha1: "5555555555555555555555555555555555555555",
          size: 1024,
        },
      },
      {
        file: "beta-mod-1.0.jar",
        id: "betamod",
        name: "Beta Mod",
        version: "1.0.0",
        recognized: true,
        projectId: "pid-beta",
        update: {
          from: "1.0.0",
          to: "1.5.0",
          versionId: "v2",
          fileName: "beta-mod-1.5.jar",
          url: "https://cdn.modrinth.com/beta.jar",
          sha1: "6666666666666666666666666666666666666666",
          size: 2048,
        },
      },
      {
        file: "gamma-mod-1.0.jar",
        id: "gammamod",
        name: "Gamma Mod",
        version: "1.0.0",
        recognized: true,
        projectId: "pid-gamma",
        update: {
          from: "1.0.0",
          to: "2.0.0",
          versionId: "v2",
          fileName: "gamma-mod-2.0.jar",
          url: "https://cdn.modrinth.com/gamma.jar",
          sha1: "7777777777777777777777777777777777777777",
          size: 3072,
        },
      },
    ];
    await t.state({
      stage4: {
        active: true,
        addons: { "机械动力整合包": initialItems },
      },
    });

    const staleUpdatesPayload = {
      dir: "mods",
      core: "forge",
      rtype: "mod",
      noBrowse: false,
      count: initialItems.length,
      disabled: 0,
      updatable: 3,
      items: JSON.parse(JSON.stringify(initialItems)),
    };

    let releaseUpdates;
    let updatesHits = 0;
    const updatesHeld = new Promise(r => { releaseUpdates = r; });
    let releaseToggleHold;
    let toggleHoldArmed = false;
    let toggleHitsDuringHold = 0;
    const toggleHeld = new Promise(r => { releaseToggleHold = r; });

    const page = await t.open(addonsUrl("机械动力整合包"), {
      setup: async ctx => {
        await ctx.route("**/api/instances/*/addons*", async route => {
          if (route.request().url().includes("updates=1")) {
            updatesHits++;
            await updatesHeld;
            await route.fulfill({
              status: 200,
              contentType: "application/json",
              body: JSON.stringify({ ok: true, data: staleUpdatesPayload }),
            });
            return;
          }
          await route.continue();
        });
        await ctx.route("**/api/instances/*/mods/toggle", async route => {
          if (toggleHoldArmed) {
            toggleHitsDuringHold++;
            await toggleHeld;
          }
          await route.continue();
        });
      },
    });

    await page.waitForSelector('.ad-row[data-file="alpha-mod-1.0.jar"]');
    await t.until(() => updatesHits === 1, "后台已发出 ?updates=1 请求");
    await page.waitForSelector(".ad-chk-hint");

    // 1) 在 ?updates=1 返回前停用第一项 Alpha Mod，并核对 aria-label 正确同步（建议-12 b）
    await page.click('.ad-row[data-file="alpha-mod-1.0.jar"] .k-sw');
    await t.until(async () => (await page.locator('.ad-row[data-file="alpha-mod-1.0.jar.disabled"]').count()) === 1, "停用后文件名为 .disabled");
    const disabledAria = await page.getAttribute('.ad-row[data-file="alpha-mod-1.0.jar.disabled"] .k-sw', "aria-label");
    t.ok(disabledAria && disabledAria.startsWith("启用 "), "停用后开关 aria-label 更新为启用（建议-12 b）");

    // 2) 在 ?updates=1 返回前删除第二项 Beta Mod
    await page.click('.ad-row[data-file="beta-mod-1.0.jar"] .ad-del-btn');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.locator('.ad-row[data-file="beta-mod-1.0.jar"]').count()) === 0, "删除 Beta Mod 成功");

    // 3) 放行慢速陈旧 ?updates=1 回包
    releaseUpdates();
    await t.until(async () => (await page.locator(".ad-chk-hint").count()) === 0, "后台更新检查结束");
    await page.waitForSelector(".ad-allup-btn");

    // 断言：已停用项仍为停用态且文件名仍为 .disabled；已删除项未复活；未删可更新项 Gamma Mod 显示更新信息；计数准确
    t.eq(await page.locator('.ad-row[data-file="alpha-mod-1.0.jar.disabled"]').count(), 1, "慢回包后已停用项仍保持 .disabled");
    t.eq(await page.locator('.ad-row[data-file="alpha-mod-1.0.jar"]').count(), 0, "慢回包未将已停用项还原为启用文件名");
    t.eq(await page.getAttribute('.ad-row[data-file="alpha-mod-1.0.jar.disabled"] .k-sw', "aria-checked"), "false", "慢回包后开关仍为关闭态");
    t.eq(await page.locator('.ad-row[data-file="beta-mod-1.0.jar"]').count(), 0, "慢回包未复活已删除项");
    t.ok((await page.textContent('.ad-row[data-file="gamma-mod-1.0.jar"]')).includes("可更新 1.0.0"), "未删可更新项成功显示更新信息");
    t.eq(await page.locator('.ad-row[data-file="gamma-mod-1.0.jar"] .ad-up-btn').count(), 1, "未删可更新项显示更新按钮");
    t.ok((await page.textContent(".ad-allup-btn")).includes("全部更新 · 2"), "顶部全部更新计数排除已删除项");
    t.ok((await page.textContent('.mc-browse .k-seg button:first-of-type')).includes("已安装 2"), "已安装计数同步更新为 2");

    // 4) 再次点击已停用行开关重新启用，确认不报 404（无错误弹窗/toast）
    const [reToggleRes] = await Promise.all([
      page.waitForResponse(r => r.url().includes("/mods/toggle") && r.request().method() === "POST"),
      page.click('.ad-row[data-file="alpha-mod-1.0.jar.disabled"] .k-sw'),
    ]);
    t.eq(reToggleRes.status(), 200, "慢回包后再次切换停用项不应报 404");
    await page.waitForSelector('.ad-row[data-file="alpha-mod-1.0.jar"]');
    t.eq(await page.locator("#toasts .k-toast").count(), 0, "再次切换无报错 toast");

    // 5) 验证 runToggle 按行防连点锁（建议-12 a）
    toggleHoldArmed = true;
    await page.click('.ad-row[data-file="gamma-mod-1.0.jar"] .k-sw');
    await page.click('.ad-row[data-file="gamma-mod-1.0.jar"] .k-sw');
    await page.waitForTimeout(60);
    t.eq(toggleHitsDuringHold, 1, "同一行未返回前重复点击只发送 1 次 toggle 请求（建议-12 a）");
    releaseToggleHold();
    await page.waitForSelector('.ad-row[data-file="gamma-mod-1.0.jar.disabled"]');
  },
};
