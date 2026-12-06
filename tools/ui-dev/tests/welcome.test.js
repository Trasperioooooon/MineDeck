// 第一次打开：首次引导页、新版用户服务协议（B5-18 至 B5-23）与建议搬家卡。
"use strict";

module.exports = {
  "新用户首次打开：不挂胶囊、不上报窗口底色、未同意点主键拦停晃动、同意后同步写三条下载源进首页": async t => {
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    const page = await t.open("#/", { host: true, theme: "dark" });
    await page.waitForSelector(".wl-page");

    const init = await page.evaluate(() => ({
      dockHidden: document.getElementById("dock").hidden,
      dockKids: document.getElementById("dock").childElementCount,
      title: document.querySelector(".wl-ht h1")?.textContent,
      termsTitle: document.querySelector(".wl-h")?.textContent,
      hasAgpl: (document.querySelector(".wl-tx")?.textContent || "").includes("GNU AGPL-3.0"),
      hasEn: (document.querySelector(".wl-tx i[lang='en']")?.textContent || "").includes("NOT AN OFFICIAL MINECRAFT PRODUCT"),
      hasFields: !!document.querySelector(".wl-fields"),
      nextDisabled: document.querySelector('[data-wl="next"]')?.getAttribute("aria-disabled"),
    }));
    t.eq(init, {
      dockHidden: true,
      dockKids: 0,
      title: "欢迎使用 MineDeck",
      termsTitle: "用户服务协议与免责声明",
      hasAgpl: true,
      hasEn: true,
      hasFields: true,
      nextDisabled: "true",
    }, "新用户首屏形态、协议原文与未挂胶囊");

    // 同意前不往后端写 chromeColor（B5-18 零写入）
    await page.waitForTimeout(500);
    t.eq(t.mock.state.config.chromeColor, "", "同意协议前绝不应上报 chromeColor");

    // 未同意点灰着的主键：同意条标红并落焦点
    await page.click('[data-wl="next"]', { force: true });
    const blocked = await page.evaluate(() => ({
      bad: document.querySelector(".wl-agree")?.classList.contains("is-bad"),
      focused: document.activeElement === document.querySelector(".wl-agree .k-sw"),
    }));
    t.eq(blocked, { bad: true, focused: true }, "未同意时点击主键应标红同意条并聚焦开关");

    // 选「仅国内镜像」，再点开关同意 -> 主键恢复亮起，点完写入 source/modSource/updateSource 并进首页
    await page.click('.wl-fields [data-value="mirror"]');
    await page.click(".wl-agree .k-sw");
    t.eq(await page.getAttribute('[data-wl="next"]', "aria-disabled"), "false", "同意后主键可用");
    await page.click('[data-wl="next"]');

    await page.waitForSelector("#dock:not([hidden])");
    await t.until(() => t.mock.state.config.onboarded === true, "应提交 onboarded");
    t.eq([
      t.mock.state.config.tosAccepted,
      t.mock.state.config.tosVersion,
      t.mock.state.config.source,
      t.mock.state.config.modSource,
      t.mock.state.config.updateSource,
    ], [true, 2, "mirror", "mirror", "site"], "引导页下载源应同时写进全部三条（B5-21）");
  },

  "不同意并退出（B5-19）：直调 shutdown、不写配置、整页显示已退出": async t => {
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    let shutdownHits = 0;
    const page = await t.open("#/", {
      setup: async ctx => {
        await ctx.route("**/api/shutdown", r => {
          shutdownHits++;
          return r.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ ok: true, data: "bye" }) });
        });
      },
    });
    await page.waitForSelector('[data-wl="quit"]');
    await page.click('[data-wl="quit"]');
    await t.until(() => shutdownHits === 1, "应调用 POST /api/shutdown");
    await page.waitForSelector(".k-page-state");
    t.eq(await page.textContent(".k-page-t1"), "MineDeck 已退出", "应展示已退出状态");
    t.eq(t.mock.state.config.onboarded, false, "未同意退出不得保存任何配置");
  },

  "老用户只补新版协议（B5-22）：不问下载源和存放位置、不触发搬家": async t => {
    await t.state({
      onboarded: true,
      stage5: {
        tosVersion: 1,
        relocate: { shouldSuggest: true, loc: "desktop", currentDir: "C:\\Users\\demo\\Desktop", destDir: "D:\\MineDeck", dd: "" },
      },
    });
    const page = await t.open("#/");
    await page.waitForSelector(".wl-page");
    t.eq(await page.$(".wl-fields"), null, "老用户只补协议，不应再显示下载源和存放文件夹");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector("#dock:not([hidden])");
    t.eq(t.mock.state.config.tosVersion, 2, "老用户同意后升级 tosVersion");
  },

  "不合适位置弹出搬家建议卡（B5-20）：支持更改位置、留在这里与移动并重新打开": async t => {
    // 1) 更改位置 + 移动并重新打开
    await t.state({
      onboarded: false,
      stage5: {
        tosVersion: 0,
        relocate: {
          shouldSuggest: true,
          loc: "downloads",
          currentDir: "C:\\Users\\demo\\Downloads\\MineDeck",
          destDir: "C:\\MineDeck",
          dd: "low",
          dFreeBytes: 6 * 1024 * 1024 * 1024,
        },
      },
    });
    const page = await t.open("#/", {
      setup: async ctx => {
        await ctx.route("**/api/pickdir", r => r.fulfill({
          status: 200,
          contentType: "application/json",
          body: JSON.stringify({ ok: true, data: { path: "E:\\Games" } }),
        }));
      },
    });
    await page.waitForSelector(".wl-page");
    await page.click('.wl-fields [data-value="official"]');
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');

    await page.waitForSelector(".wl-mvc");
    t.eq(t.mock.state.config.onboarded, false, "切到搬家建议卡时先不写配置");
    const mvText = await page.evaluate(() => ({
      head: document.querySelector(".wl-q")?.textContent,
      why: document.querySelector(".wl-nt.is-warn")?.textContent,
      dd: document.querySelectorAll(".wl-nt")[1]?.textContent,
      dst: document.querySelector(".wl-dst .wl-pt")?.textContent,
    }));
    t.eq(mvText, {
      head: "建议将 MineDeck 移至专门的文件夹",
      why: "「下载」文件夹常被定期清理",
      dd: "D 盘空间不足，默认放在 C 盘",
      dst: "C:\\MineDeck",
    }, "搬家卡原因、D 盘回退说明与默认目标");

    await page.click('[data-wl="pick"]');
    await t.until(() => page.evaluate(() => document.querySelector(".wl-dst .wl-pt")?.textContent === "E:\\Games\\MineDeck"), "选文件夹后自动附加 MineDeck 子目录");
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".k-page-state");
    t.eq(await page.textContent(".k-page-t1"), "正在从新位置重新打开…", "提交移动后展示重新打开整页状态");
    t.eq(t.mock.state.stage5.lastRelocate, {
      destDir: "E:\\Games\\MineDeck",
      source: "official",
      modSource: "official",
      updateSource: "github",
    }, "POST /api/relocate 应携带目标路径与三条下载源");

    // 2) 留在这里：正常写配置进首页
    const page2 = await t.open("#/");
    await t.state({
      onboarded: false,
      stage5: {
        tosVersion: 0,
        relocate: { shouldSuggest: true, loc: "desktop", currentDir: "C:\\Users\\demo\\Desktop", destDir: "D:\\MineDeck", dd: "" },
      },
    });
    await page2.reload();
    await page2.waitForSelector(".wl-page");
    await page2.click(".wl-agree .k-sw");
    await page2.click('[data-wl="next"]');
    await page2.waitForSelector('[data-wl="stay"]:not(.is-off)');
    await page2.click('[data-wl="stay"]');
    await page2.waitForSelector("#dock:not([hidden])");
    t.eq(t.mock.state.config.onboarded, true, "点「留在这里」应写配置并进入首页");
  },

  "复审整改（引导页）：服务器路径用后端 serversRoot/base、目标已有 MineDeck 拒绝搬家并复原三步、快捷方式未建成照实标出、退出失败照实报错": async t => {
    // 1) 新用户引导页显示后端给的 base/serversRoot（非 D:\MineDeck）
    await t.state({
      onboarded: false,
      stage5: {
        base: "E:\\Games\\MD",
        tosVersion: 0,
        relocate: { shouldSuggest: true, loc: "downloads", currentDir: "C:\\Users\\demo\\Downloads", destDir: "D:\\MineDeck", dd: "" },
        existingCopies: ["D:\\MineDeck"],
      },
    });
    const page = await t.open("#/");
    await page.waitForSelector(".wl-page");
    const srvPath = await page.textContent(".wl-fields .wl-pt");
    t.eq(srvPath, "E:\\Games\\MD\\servers", "新用户引导页服务器存放文件夹应显示后端给的路径");

    // 2) 目标已有 MineDeck 时拒绝搬家：弹出原话报错、三步复原、按钮恢复可点
    t.allowErrors = true;
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".wl-mvc");
    await page.click('[data-wl="next"]');
    await t.until(() => page.evaluate(() => [...document.querySelectorAll(".k-toast-msg")].some(el => el.textContent.includes("这个文件夹里已经有一份 MineDeck"))), "目标已有 MineDeck 应弹出原话提示");
    const afterFail = await page.evaluate(() => ({
      okSteps: document.querySelectorAll('.wl-st[data-s="ok"]').length,
      onSteps: document.querySelectorAll('.wl-st[data-s="on"]').length,
      busy: document.querySelector('[data-wl="next"]')?.classList.contains("is-busy"),
      hasCover: !!document.querySelector(".k-page-state"),
    }));
    t.eq(afterFail, { okSteps: 0, onSteps: 0, busy: false, hasCover: false }, "搬家失败后三步与按钮应复原且不出重开遮罩");

    // 3) 换一个空目标且 shortcutCreated=false：快捷方式步骤不打勾，照实写没建成
    await t.state({
      stage5: { existingCopies: [], relocateShortcut: false },
    });
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".k-page-state");
    const linkStep = await page.evaluate(() => {
      const el = document.querySelector('.wl-st[data-k="link"]');
      return { s: el?.dataset.s, text: el?.textContent.trim(), tip: el?.dataset.tip };
    });
    t.eq(linkStep.s, "warn", "shortcutCreated=false 时快捷方式步骤不应打勾");
    t.ok(linkStep.text.includes("没能在桌面创建快捷方式"), "shortcutCreated=false 时应写明没建成：" + linkStep.text);

    // 4) 不同意并退出接口失败时照实报错、不显示「MineDeck 已退出」
    await t.state({
      onboarded: false,
      stage5: { tosVersion: 0, shutdownFail: "退出接口异常" },
    });
    const page2 = await t.open("#/");
    await page2.waitForSelector(".wl-page");
    await page2.click('[data-wl="quit"]');
    await t.until(() => page2.evaluate(() => [...document.querySelectorAll(".k-toast-msg")].some(el => el.textContent.includes("无法退出 MineDeck"))), "退出请求失败应弹出报错提示");
    t.eq(await page2.locator(".k-page-state").count(), 0, "退出请求失败时不应显示「MineDeck 已退出」");
    const unexpected = t.errors.filter(e => !e.includes("409") && !e.includes("500"));
    t.eq(unexpected, [], "除预期 409/500 外不应有其他页面报错");
  },

  "复审整改（第 11 条）：局域网打开且老用户 tosVersion=1 时不出引导页，直接进入首页": async t => {
    await t.state({
      local: false,
      onboarded: true,
      tosAccepted: true,
      stage5: { tosVersion: 1 },
    });
    const page = await t.open("#/");
    await page.waitForSelector("#dock:not([hidden])");
    t.eq(await page.locator(".wl-page").count(), 0, "局域网打开时不应弹出引导页");
  },

  "config.json 读不出来：两格下面一行说一句（另存了 / 没能另存 / 读得出来不出），悬停是怎么用回原来的设置，进首页后提示胶囊里接着有一条": async t => {
    const KEPT = "config.json 无法读取，本次按默认设置运行；原设置已另存为 config.json.broken-20261206-153012";
    const KEPT_TIP = "如需用回原设置，请先关闭 MineDeck，将另存的文件修正后重命名为 config.json。在此之前，接管的服务器和其他存放位置中的服务器不会显示。\n"
      + "按默认设置运行期间，备份保留份数为默认值（手动 10 份、定时 24 份），下次备份时将删除超出的旧备份。";
    const look = page => page.evaluate(() => {
      const nt = document.querySelector(".wl-cfg");
      const se = document.scrollingElement;
      const r = s => { const b = document.querySelector(s).getBoundingClientRect(); return [Math.round(b.top), Math.round(b.bottom)]; };
      if (!nt) return { nt: null, noScroll: se.scrollHeight <= se.clientHeight, pnl: r(".wl-pnl"), agree: r(".wl-agree") };
      const txt = nt.querySelector(":scope > span:last-child");
      const box = document.querySelector(".wl-fields .wl-pb").getBoundingClientRect();
      return {
        nt: nt.textContent,
        tip: nt.dataset.tip,
        inFields: nt.parentElement.classList.contains("wl-fields"),
        warn: nt.classList.contains("is-warn"),
        monos: [...nt.querySelectorAll(".k-mono")].map(e => e.textContent),
        fits: txt.scrollWidth <= txt.clientWidth,
        gap: Math.round(nt.getBoundingClientRect().top - box.bottom),
        noScroll: se.scrollHeight <= se.clientHeight,
        pnl: r(".wl-pnl"),
        agree: r(".wl-agree"),
      };
    });

    // 1) 读得出来：没有这一行（量一下面板和同意条的位置，下面对比）
    await t.state({ onboarded: false, empty: true, stage5: { tosVersion: 0 } });
    const page0 = await t.open("#/", { host: true, theme: "dark" });
    await page0.waitForSelector(".wl-fields");
    const plain = await look(page0);
    t.eq(plain.nt, null, "config.json 读得出来时不该有这一行");

    // 2) 没能另存：换一句
    await t.state({ configBroken: { kept: false } });
    const page1 = await t.open("#/", { host: true, theme: "dark" });
    await page1.waitForSelector(".wl-cfg");
    const lost = await look(page1);
    t.eq([lost.nt, lost.monos], ["config.json 无法读取，本次按默认设置运行；原文件未能另存，下次保存设置时将被覆盖", ["config.json"]], "没能另存时的那一句");
    t.ok(lost.tip.startsWith("如需保留原设置，请先关闭 MineDeck，自行复制一份 config.json。\n"), "没能另存时的悬停：" + lost.tip);

    // 3) 另存了：一行放得下、离框 6、不出滚动条，面板和同意条一像素不动
    await t.state({ configBroken: { kept: true, keptAs: "config.json.broken-20261206-153012" } });
    const page = await t.open("#/", { host: true, theme: "dark" });
    await page.waitForSelector(".wl-cfg");
    const kept = await look(page);
    t.eq({ nt: kept.nt, tip: kept.tip, inFields: kept.inFields, warn: kept.warn, monos: kept.monos, fits: kept.fits, gap: kept.gap, noScroll: kept.noScroll },
      { nt: KEPT, tip: KEPT_TIP, inFields: true, warn: true, monos: ["config.json", "config.json.broken-20261206-153012"], fits: true, gap: 6, noScroll: true },
      "另存了时的那一行（字、悬停、位置）");
    t.eq([kept.pnl, kept.agree], [plain.pnl, plain.agree], "加了这一行，面板和同意条的位置不变");

    // 4) 同意以后进首页（空首页）：顶上的提示胶囊里接着有一条
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".hm-hero");
    await page.waitForSelector(".hm-ntc:not([hidden])");
    t.eq((await page.textContent(".hm-ntc")).trim(), "1 项待处理", "进首页后提示胶囊算上这一条");
    await page.click(".hm-ntc");
    await page.waitForSelector("#menus .hm-ncol-cfg");
    t.eq(await page.textContent("#menus .hm-ncol-cfg .hm-nrow-t"), "config.json 无法读取，本次按默认设置运行", "首页那一条的第一行");
  },
};
