// 第一次打开：首次引导页、新版用户服务协议（B5-18 至 B5-23）与建议搬家卡；
// 12-06 加的「建议将 MineDeck 加入 Windows 安全中心排除项」那一页（草图 welcome.html 开头 12-06 那段，下面叫排除项那一页）。
"use strict";

const { settle } = require("../scenes");

// 排除项那一页：窗口版、宿主给了排除项那两个函数（helpers.js 的 defenderStub，要加的三处同 hostDefenderTargets）
const BASE = "D:\\MineDeck";
const TARGETS = [`${BASE}\\runtimes\\frpc`, `${BASE}\\cache\\frpc`, `${BASE}\\MineDeck.exe`];
const WIN = { host: true, defender: TARGETS, theme: "dark" };
const DF_HEAD = "建议将 MineDeck 加入 Windows 安全中心排除项";
const LATER = "；可稍后在「设置 → 存储位置」中加入";
// 同意过协议、排除项那一页还没走（搬完从新位置重新打开以后、上次在这一页上关了窗口）
const AGREED = { onboarded: true, empty: true, defenderAsk: "pending", stage5: { tosVersion: 2 } };

// 排除项那一页眼下的样子：两条开关开着没有、锁住没有，状态那一句，主键的字（转圈时写「转圈」），「跳过」在不在
const dfLook = page => page.evaluate(() => {
  const q = s => document.querySelector(s);
  const next = q('[data-wl="next"]'), skip = q('[data-wl="skip"]');
  return {
    head: q(".wl-df") ? q(".wl-q")?.textContent : null,
    exe: q('.wl-tg[data-df="exe"] .k-sw')?.getAttribute("aria-checked") ?? null,
    frp: q('.wl-tg[data-df="frp"] .k-sw')?.getAttribute("aria-checked") ?? null,
    lock: !!q(".wl-df.is-lock"),
    line: q(".wl-dft")?.textContent ?? null,
    warn: !!q(".wl-dfl.is-warn"),
    next: next.classList.contains("is-busy") ? "转圈" : next.textContent.trim(),
    skip: skip && !skip.classList.contains("is-off") ? skip.textContent.trim() : null,
  };
});
// 等到排除项那一页的某几样是这个样子（主键换字有 0.09 秒的淡出，状态那一句等宿主的结果）
const dfUntil = (t, page, want, msg) => t.until(async () => {
  const v = await dfLook(page);
  return Object.entries(want).every(([k, x]) => v[k] === x);
}, async () => `${msg}：${JSON.stringify(await dfLook(page))}`);

// 开一页「外层页面套 iframe」：外层是 /__test/frame，框里是 src 指定的地址（同 embed.test.js 的 openFramed）。
// 返回 { page, frame }：page 是外层页面（收到的 postMessage 按顺序记在 window.__msgs 里），frame 是框里的页面
async function openFramed(t, src, o = {}) {
  const page = await t.open("", { path: "/__test/frame", query: "?src=" + encodeURIComponent(src), ...o });
  let frame = null;
  await t.until(() => {
    frame = page.frames().find(f => f !== page.mainFrame() && /^https?:/.test(f.url()));
    return !!frame;
  }, "框里的页面出现");
  return { page, frame };
}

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

    t.ok((await page.getAttribute('.wl-fields [data-value="mirror"]', "data-tip")).includes("（BMCLAPI、国内高校镜像站、MCIM、MineDeck 官网下载站）"), "「仅国内镜像」列出的镜像");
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

  "窄屏停在协议开头点主键：同意条滚进可视区再标红": async t => {
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    for (const viewport of [{ width: 390, height: 664 }, { width: 960, height: 900 }]) {
      const page = await t.open("#/", { viewport, reducedMotion: "reduce" });
      await page.waitForSelector(".wl-agree");
      await settle(page); // 灰着的主键只能强制点击，不等它停稳会点空
      const seen = () => page.evaluate(() => {
        const bar = document.querySelector(".wl-agree").getBoundingClientRect();
        return [document.querySelector(".wl-agree").classList.contains("is-bad"),
          bar.top >= 0 && bar.bottom <= document.querySelector(".wl-nav").getBoundingClientRect().top + 1];
      });
      t.eq(await seen(), [false, false], viewport.width + " px：开始时同意条不在可视区");
      await page.click('[data-wl="next"]', { force: true });
      t.eq(await seen(), [true, true], viewport.width + " px：标红的同意条看得见");
      await page.close();
    }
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
    const tip = await page.getAttribute(".wl-steps .wl-sinfo", "data-tip");
    t.eq(tip.split("\n")[0], "旧程序退出后，将先删除原位置的 MineDeck.exe，再从新位置打开。", "与搬移脚本的执行顺序一致");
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
      + "本次运行期间，不会按保留份数自动删除旧备份；下次启动后恢复清理，默认保留手动 10 份、定时 24 份。";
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

  "排除项那一页：同意以后接着出，默认只开 MineDeck.exe；加入时等系统确认、加好了记成走过并停在这一页，点「开始使用」进首页": async t => {
    await t.state({ onboarded: false, empty: true, stage5: { tosVersion: 0 } });
    const page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-agree");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".wl-df");
    t.eq([t.mock.state.config.onboarded, t.mock.state.config.defenderAsk], [true, "pending"], "同意的那一次一起记下排除项那一页还没走");
    await dfUntil(t, page, { next: "加入排除项" }, "主键换成「加入排除项」");
    t.eq(await dfLook(page), { head: DF_HEAD, exe: "true", frp: "false", lock: false, line: "未加入", warn: false, next: "加入排除项", skip: "跳过" },
      "一进来：两条开关默认 MineDeck.exe 开、OpenFrp 和樱花关，「跳过」浮上来");
    const look = await page.evaluate(() => ({
      dock: document.getElementById("dock").hidden,
      quit: document.querySelector('[data-wl="quit"]').classList.contains("is-off"),
      logo: !!document.querySelector(".wl-logo"),
      right: [...document.querySelectorAll(".wl-dp")].map(e => [e.textContent, e.dataset.tip]),
      labels: [...document.querySelectorAll(".wl-tg .wl-at")].map(e => [e.textContent, e.dataset.tip]),
      info: document.querySelector(".wl-dfs .wl-sinfo")?.dataset.tip,
      nextTip: document.querySelector('[data-wl="next"]').dataset.tip,
      skipTip: document.querySelector('[data-wl="skip"]').dataset.tip,
    }));
    t.eq(look, {
      dock: true, quit: true, logo: false,
      right: [[TARGETS[2], TARGETS[2]], ["runtimes\\frpc、cache\\frpc", `${TARGETS[0]}（frpc 程序）\n${TARGETS[1]}（frpc 下载缓存）`]],
      labels: [
        ["将 MineDeck.exe 加入排除项", "仅排除 MineDeck.exe 这一个文件；MineDeck 下载的服务端核心、模组与整合包仍照常扫描。"],
        ["使用 OpenFrp 或樱花穿透开设隧道", "frp 等内网穿透程序常被误报为风险软件，frpc 在下载、解压或运行时可能被 Windows 安全中心隔离。OpenFrp、樱花穿透与自建 frps 均通过 frpc 连接。\n"
          + "开启后将新建右侧两个空的 frpc 文件夹，并将其加入排除项（含其中的子文件夹与文件）。"],
      ],
      info: "加入后，Windows 安全中心将不再扫描选中的位置，服务器、核心、模组与整合包仍照常扫描。此操作需要管理员权限，会弹出 Windows PowerShell 确认窗口。"
        + "如果安装了其他杀毒软件，需在该软件中单独设置。\n之后可在「设置 → 存储位置」中加入或撤销。",
      nextTip: "以管理员身份加入（将弹出系统确认窗口）",
      skipTip: "不加入排除项，直接进入首页",
    }, "胶囊还没装、页头没有图标，路径、悬停照草图");

    // 只有开关本身能点：点旁边的字不拨开关
    await page.click('.wl-tg[data-df="frp"] .wl-at');
    t.eq((await dfLook(page)).frp, "false", "点开关旁边的字不拨开关");

    // 加入：等系统确认时主键转圈、「跳过」沉下去、两条开关锁住；只加开着的那一组
    await page.click('[data-wl="next"]');
    await dfUntil(t, page, { line: "等待系统确认…", next: "转圈", skip: null, lock: true }, "点了以后等系统确认");
    t.eq(await page.evaluate(() => window.__def.calls), ["add exe"], "只加开着的那一组（MineDeck.exe）");
    await page.click('.wl-tg[data-df="frp"] .k-sw', { force: true });
    await page.click('[data-wl="next"]', { force: true });
    t.eq([(await dfLook(page)).frp, await page.evaluate(() => window.__def.calls)], ["false", ["add exe"]], "等系统确认时开关拨不动、主键点了没反应");

    // 加好了：「已加入 · 时间」，主键换成「开始使用」，「跳过」沉着，停在这一页不自动进首页
    await page.evaluate(() => window.__def.finish());
    await dfUntil(t, page, { next: "开始使用", skip: null, lock: true, warn: false }, "加好了");
    t.ok(/^已加入 · \d{4}-\d{2}-\d{2} \d{2}:\d{2}$/.test((await dfLook(page)).line), "加好了写「已加入 · 时间」：" + (await dfLook(page)).line);
    t.eq(t.mock.state.config.defenderExclusion.paths, [TARGETS[2]], "记下的是实际加了的那一处");
    await page.waitForTimeout(400);
    t.eq([await page.locator(".wl-df").count(), t.mock.state.config.defenderAsk], [1, "done"], "成功记录后仍停在这一页，直接关窗也已记成走过");
    await page.click('[data-wl="next"]');
    await page.waitForSelector("#dock:not([hidden])");
    await t.until(() => t.mock.state.config.defenderAsk === "done", "点「开始使用」以后记成走过");
  },

  "排除项那一页：两条开关的几种组合；未通过确认、安全中心未运行、别的失败照设置那一行的字，能再试；两条都关时主键变「开始使用」；跳过": async t => {
    // 同意过、这一页还没走：一打开就停在这一页（搬完从新位置重新打开以后就是这样）
    await t.state(AGREED);
    const page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-df");
    await dfUntil(t, page, { next: "加入排除项", skip: "跳过" }, "一打开就是排除项那一页");

    // 两条都开：一次加两组；未通过管理员确认
    await page.click('.wl-tg[data-df="frp"] .k-sw');
    await dfUntil(t, page, { exe: "true", frp: "true", next: "加入排除项" }, "两条都开");
    await page.click('[data-wl="next"]');
    await dfUntil(t, page, { line: "等待系统确认…" }, "等系统确认");
    await page.evaluate(() => window.__def.finish("cancelled"));
    await dfUntil(t, page, { line: "未加入：未通过管理员确认" + LATER, warn: false, next: "加入排除项", skip: "跳过", lock: false },
      "未通过管理员确认：照设置那一行的字，后面接一句以后去哪里加，主键能再试，「跳过」浮上来");

    // 只开 frpc 那一条：安全中心未运行（标黄，原因进悬停）
    await page.click('.wl-tg[data-df="exe"] .k-sw');
    await dfUntil(t, page, { exe: "false", frp: "true" }, "只开 frpc 那一条");
    await page.click('[data-wl="next"]');
    await dfUntil(t, page, { line: "等待系统确认…" }, "再试一次");
    await page.evaluate(() => window.__def.finish("unavailable"));
    await dfUntil(t, page, { line: "加入失败：Windows 安全中心未在进行实时防护" + LATER, warn: true, next: "加入排除项" }, "安全中心未运行");
    t.eq(await page.getAttribute(".wl-dfl", "data-tip"), "Windows 安全中心未在进行实时防护（可能安装了其他杀毒软件，或已被关闭），加入后不会生效。"
      + "使用其他杀毒软件时，可在该软件中将上述位置设为信任。\n\n加入 Windows 安全中心的排除项：D:\\MineDeck\\runtimes\\frpc、D:\\MineDeck\\cache\\frpc\n"
      + "以管理员身份运行：C:\\Windows\\System32\\WindowsPowerShell\\v1.0\\powershell.exe\nPowerShell 退出码：20\nPowerShell 的原话：AMRunningMode: Passive Mode | RealTimeProtectionEnabled: True",
    "未运行的原因和原文在前面那句的悬停");

    // 别的失败：框里只写结论
    await page.click('[data-wl="next"]');
    await dfUntil(t, page, { line: "等待系统确认…" }, "再试一次");
    await page.evaluate(() => window.__def.finish("failed"));
    await dfUntil(t, page, { line: "加入失败" + LATER, warn: true }, "别的失败");
    t.ok((await page.getAttribute(".wl-dfl", "data-tip")).startsWith("等待两分钟仍未完成，PowerShell 可能仍在运行，请稍后再试\n\n"), "别的失败的悬停");
    // 已经加进去、只是 MineDeck 没记下：不能再叫人去设置里加一遍
    await page.click('[data-wl="next"]');
    await dfUntil(t, page, { line: "等待系统确认…" }, "再试一次");
    await page.evaluate(() => window.__def.finish("unsaved"));
    await dfUntil(t, page, { line: "已加入，但 MineDeck 未能记录", warn: true }, "已加入但没记下");
    t.eq(await page.evaluate(() => window.__def.calls), ["add exe,frpc", "add frpc", "add frpc", "add frpc"], "开着哪组加哪组");
    t.eq(t.mock.state.config.defenderExclusion, undefined, "没加成不记");
    t.eq(t.mock.state.config.defenderAsk, "pending", "取消或失败不提前结束引导");

    // 两条都关：主键变「开始使用」、「跳过」沉下去，主键不带悬停；点了进首页、记成走过，不交给宿主
    await page.click('.wl-tg[data-df="frp"] .k-sw');
    await dfUntil(t, page, { exe: "false", frp: "false", next: "开始使用", skip: null }, "两条都关");
    t.eq(await page.getAttribute('[data-wl="next"]', "data-tip"), null, "「开始使用」不带悬停");
    // 再开一条：又是「加入排除项」，「跳过」浮上来；点「跳过」进首页
    await page.click('.wl-tg[data-df="exe"] .k-sw');
    await dfUntil(t, page, { next: "加入排除项", skip: "跳过" }, "再开一条");
    await page.click('[data-wl="skip"]');
    await page.waitForSelector("#dock:not([hidden])");
    await t.until(() => t.mock.state.config.defenderAsk === "done", "跳过以后记成走过");
    t.eq(await page.evaluate(() => window.__def.calls.length), 4, "跳过不交给宿主");

    // 两条都关时点「开始使用」：同跳过
    await t.state({ defenderAsk: "pending" });
    const page2 = await t.open("#/", WIN);
    await page2.waitForSelector(".wl-df");
    await page2.click('.wl-tg[data-df="exe"] .k-sw');
    await dfUntil(t, page2, { next: "开始使用", skip: null }, "两条都关");
    await page2.click('[data-wl="next"]');
    await page2.waitForSelector("#dock:not([hidden])");
    await t.until(() => t.mock.state.config.defenderAsk === "done", "两条都关点「开始使用」以后记成走过");
    t.eq(await page2.evaluate(() => window.__def.calls), [], "两条都关时不交给宿主");
  },

  "排除项那一页什么时候出：搬家「留在这里」以后出；点了「移动并重新打开」的在新位置上打开以后直接出；在这一页上关了窗口，再打开照样出": async t => {
    const suggest = { shouldSuggest: true, loc: "desktop", currentDir: "C:\\Users\\demo\\Desktop", destDir: "D:\\MineDeck", dd: "" };
    // 留在这里：存好以后接着出，「留在这里」跟着沉下去
    await t.state({ onboarded: false, empty: true, stage5: { tosVersion: 0, relocate: suggest } });
    let page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-agree");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector('[data-wl="stay"]:not(.is-off)');
    await page.click('[data-wl="stay"]');
    await page.waitForSelector(".wl-df");
    await dfUntil(t, page, { head: DF_HEAD, next: "加入排除项", skip: "跳过" }, "留在这里以后出排除项那一页");
    t.eq([t.mock.state.config.onboarded, t.mock.state.config.defenderAsk], [true, "pending"], "留在这里：配置写在这里，排除项那一页还没走");
    t.eq(await page.evaluate(() => [...document.querySelectorAll('[data-wl="stay"], [data-wl="quit"]')].map(b => b.classList.contains("is-off"))), [true, true],
      "「留在这里」「不同意并退出」都沉下去");

    // 在这一页上关了窗口（没点跳过、开始使用）：再打开照样出
    page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-df");
    t.eq(await page.evaluate(() => document.getElementById("dock").hidden), true, "再打开照样停在这一页");

    // 移动并重新打开：新位置的配置里记着还没走；新位置上打开以后直接停在这一页
    await t.state({ onboarded: false, empty: true, defenderAsk: null, stage5: { tosVersion: 0, relocate: suggest } });
    page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-agree");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".wl-mvc");
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".k-page-state");
    t.eq(t.mock.state.config.defenderAsk, "pending", "搬家时新位置的配置里记着排除项那一页还没走");
    page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-df");
    await dfUntil(t, page, { head: DF_HEAD, exe: "true", frp: "false", line: "未加入", next: "加入排除项", skip: "跳过" }, "新位置上打开以后直接出");
  },

  "排除项那一页不出：老用户（配置里没有这一项）、补同意新协议的老用户、加不了排除项、已经加过排除项、写配置失败": async t => {
    // 升级上来、早就同意过协议的老用户：配置里没有 defenderAsk，当走过，直接进首页
    await t.state({ onboarded: true, empty: true, stage5: { tosVersion: 2 } });
    let page = await t.open("#/", WIN);
    await page.waitForSelector("#dock:not([hidden])");
    t.eq(await page.locator(".wl-page").count(), 0, "老用户直接进首页");

    // 补同意新协议的老用户：同意以后进首页，不记 defenderAsk
    await t.state({ stage5: { tosVersion: 1 } });
    page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-agree");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector("#dock:not([hidden])");
    t.eq([await page.locator(".wl-df").count(), t.mock.state.config.defenderAsk], [0, undefined], "补同意新协议的老用户不出、不记");

    // 加不了排除项（窗口版但宿主没给排除项的函数；浏览器里打开）：同意以后照原来进首页
    for (const o of [{ host: true }, {}]) {
      await t.state({ onboarded: false, empty: true, defenderAsk: null, stage5: { tosVersion: 0 } });
      page = await t.open("#/", o);
      await page.waitForSelector(".wl-agree");
      await page.click(".wl-agree .k-sw");
      await page.click('[data-wl="next"]');
      await page.waitForSelector("#dock:not([hidden])");
      t.eq(await page.locator(".wl-df").count(), 0, "加不了排除项时不出：" + JSON.stringify(o));
    }

    // 已经在设置里加过排除项：还没走也不出
    await t.state({ ...AGREED, defenderExclusion: { paths: TARGETS, at: "2026-12-05T10:20:00Z" } });
    page = await t.open("#/", WIN);
    await page.waitForSelector("#dock:not([hidden])");
    t.eq(await page.locator(".wl-page").count(), 0, "已经加过排除项时不出");

    // 写配置失败：照原来弹报错进首页，不出这一页（下次打开从引导页重新走）
    t.allowErrors = true;
    await t.state({ onboarded: false, empty: true, defenderAsk: null, defenderExclusion: null, stage5: { tosVersion: 0 } });
    page = await t.open("#/", { ...WIN, setup: ctx => ctx.route("**/api/config", r => (r.request().method() === "PUT"
      ? r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "open config.json: Access is denied." }) })
      : r.continue())) });
    await page.waitForSelector(".wl-agree");
    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector("#dock:not([hidden])");
    await t.until(() => page.evaluate(() => [...document.querySelectorAll("#toasts .k-toast-msg")].some(e => e.textContent.includes("无法保存首次使用的设置"))), "写配置失败照原来弹报错");
    t.eq(await page.locator(".wl-df").count(), 0, "写配置失败时不出排除项那一页");
  },

  "欢迎页（嵌入模式）：「不同意并退出」改叫「不同意，切回本机」，点了向外壳发 minedeck:leave、不调 shutdown、不存设置；非嵌入模式照旧（契约 12-19 第 2 条）": async t => {
    // 远端那一头也是同一套新界面，以嵌入模式装在本机窗口的框里：外层 /__test/frame 套一个 iframe，框里是 /?embed=cloud
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    const { page, frame } = await openFramed(t, "/?embed=cloud#/");
    await frame.waitForSelector(".wl-page");
    // 记下点键期间有没有写配置的请求（父页和框里的请求都经这个 page 走）
    const writes = [];
    page.on("request", r => { if (r.method() !== "GET" && /\/api\/(config|shutdown)/.test(r.url())) writes.push(r.method() + " " + new URL(r.url()).pathname); });
    // 嵌入模式：键叫「不同意，切回本机」
    t.eq((await frame.textContent('[data-wl="quit"]')).trim(), "不同意，切回本机", "嵌入模式下键的名字");
    await frame.click('[data-wl="quit"]');
    // 点了向父页（外壳）发 minedeck:leave：外层页面把收到的消息记在 window.__msgs 里
    await t.until(() => page.evaluate(() => window.__msgs.some(m => m && m.type === "minedeck:leave")), "向父页发了 minedeck:leave");
    await frame.waitForTimeout(300);
    t.eq(t.mock.state.stage5.shutdownCalled, false, "没有调 /api/shutdown");
    t.eq(t.mock.state.config.onboarded, false, "没有保存任何设置");
    t.eq(JSON.stringify(writes), "[]", "点键期间没有任何写配置或退出的请求");
    t.eq(await frame.locator(".k-page-state").count(), 0, "不显示「MineDeck 已退出」那一页");

    // 非嵌入模式一字不改：键仍是「不同意并退出」，点了照旧调 /api/shutdown、显示已退出那一页
    const page2 = await t.open("#/");
    await page2.waitForSelector(".wl-page");
    t.eq((await page2.textContent('[data-wl="quit"]')).trim(), "不同意并退出", "非嵌入模式仍是「不同意并退出」");
    await page2.click('[data-wl="quit"]');
    await t.until(() => t.mock.state.stage5.shutdownCalled === true, "非嵌入模式照旧调 /api/shutdown");
    await page2.waitForSelector(".k-page-state");
    t.eq(await page2.textContent(".k-page-t1"), "MineDeck 已退出", "非嵌入模式照旧显示已退出那一页");
  },

  "沉下去的键看不见也按不到：Tab 不经过它们；排除项页上「不同意并退出」点了不退出": async t => {
    await t.state({ onboarded: false, empty: true, stage5: { tosVersion: 0 } });
    const page = await t.open("#/", WIN);
    await page.waitForSelector(".wl-agree");
    // 每颗键：[沉着没有, inert 没有]
    const sunk = () => page.evaluate(() => Object.fromEntries(["quit", "stay", "skip"].map(k => {
      const b = document.querySelector(`[data-wl="${k}"]`);
      return [k, [b.classList.contains("is-off"), b.inert]];
    })));
    // 按一圈 Tab，记下经过了底下哪几颗键
    const tabbed = async () => {
      await page.evaluate(() => document.activeElement?.blur());
      const seen = new Set();
      for (let i = 0; i < 14; i++) {
        await page.keyboard.press("Tab");
        const k = await page.evaluate(() => document.activeElement?.getAttribute("data-wl") || "");
        if (k) seen.add(k);
      }
      return [...seen].sort();
    };

    t.eq(await sunk(), { quit: [false, false], stay: [true, true], skip: [true, true] }, "协议页：「留在这里」「跳过」沉着，也不能聚焦");
    t.eq(await tabbed(), ["next", "quit"], "协议页：Tab 只经过「不同意并退出」和主键");

    await page.click(".wl-agree .k-sw");
    await page.click('[data-wl="next"]');
    await page.waitForSelector(".wl-df");
    await dfUntil(t, page, { next: "加入排除项", skip: "跳过" }, "到了排除项那一页");
    t.eq(await sunk(), { quit: [true, true], stay: [true, true], skip: [false, false] }, "排除项页：「不同意并退出」「留在这里」沉着，也不能聚焦");
    t.eq(await tabbed(), ["next", "skip"], "排除项页：Tab 只经过「跳过」和主键");

    // 协议已经同意、配置已经写下：这时候就算点到了那颗沉下去的键，也不该退出程序
    await page.evaluate(() => document.querySelector('[data-wl="quit"]').click());
    // 退出的请求要是发了，会比下面这一问先到仿真后端：等这一问回来再看，不靠固定的等待
    await page.evaluate(() => fetch("/__mock/state", { method: "POST", body: "{}" }).then(r => r.text()));
    t.eq([t.mock.state.stage5.shutdownCalled, await page.locator(".k-page-state").count(), t.mock.state.config.onboarded], [false, 0, true],
      "排除项页上点「不同意并退出」：不调 /api/shutdown，不显示「MineDeck 已退出」");
    t.eq((await dfLook(page)).head, DF_HEAD, "仍停在排除项那一页");
  },
};
