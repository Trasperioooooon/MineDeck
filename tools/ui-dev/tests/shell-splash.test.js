// 启动画面（js/shell/splash.js）：
// 窗口版冷启动（有 __MD_BOOT）播且 hostReady 触发时已是第一帧、同编号刷新不播、换编号又播、局域网不播；
// 点击或按任意键立即跳过且按键不触发别的快捷键；减少动态直接显示拼好画面就绪即收；封顶约 1 秒。
"use strict";

const hexToRgb = h => {
  const m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(h.trim());
  return m ? `rgb(${parseInt(m[1], 16)}, ${parseInt(m[2], 16)}, ${parseInt(m[3], 16)})` : "";
};

// 在 hostReady 被调那一瞬间抓下启动画面快照，验证窗口现身时已是启动画面第一帧
const hookReadySnapshot = () => {
  const orig = window.hostReady;
  window.hostReady = () => {
    const sp = document.getElementById("splash");
    const cs = sp ? getComputedStyle(sp) : null;
    window.__atReady = sp ? {
      hidden: sp.hidden,
      splashAttr: document.documentElement.dataset.splash || "",
      bg: cs.backgroundColor,
      tokenBg: getComputedStyle(document.documentElement).getPropertyValue("--bg").trim(),
      blocks: sp.querySelectorAll(".splash-blk").length,
      solidBlocks: sp.querySelectorAll(".splash-blk:not(.splash-empty)").length,
      hasWordmark: !!sp.querySelector(".splash-word svg"),
      barCells: sp.querySelectorAll(".splash-bar i").length,
      row7Delay: sp.querySelector('.splash-blk[data-row="7"]')?.style.animationDelay || "",
      top: Math.round(sp.getBoundingClientRect().top),
    } : null;
    if (orig) orig();
  };
};

module.exports = {
  "窗口版冷启动：hostReady 时已是启动画面第一帧，播完淡出；同编号刷新不播、换编号又播": async t => {
    const t0 = Date.now();
    const page = await t.open("#/", {
      host: true,
      boot: "boot-alpha",
      theme: "dark",
      setup: async ctx => { await ctx.addInitScript(hookReadySnapshot); },
    });
    await t.until(() => page.evaluate(() => !!window.__atReady), "hostReady 应被调用");
    const snap = await page.evaluate(() => window.__atReady);
    t.eq([snap.hidden, snap.splashAttr, snap.blocks, snap.hasWordmark, snap.barCells],
      [false, "play", 64, true, 8], "hostReady 时启动画面应已挂载第一帧（64 格、字标、8 格进度）");
    t.ok(snap.solidBlocks > 40, "应包含非空像素方块：" + snap.solidBlocks);
    t.eq(snap.bg, hexToRgb(snap.tokenBg), "启动画面底色应等于 --bg");
    t.ok(snap.row7Delay.endsWith("ms"), "底行方块应排好进场延迟：" + snap.row7Delay);
    t.eq(snap.top, 40, "启动画面从标题栏下面盖起（作者 11-30 定），标题栏照样能拖、能点");

    // 等待启动画面播完并淡出收起
    await t.until(() => page.evaluate(() => document.getElementById("splash").hidden && !document.documentElement.dataset.splash), "启动画面应自动淡出收起", 2500);
    const elapsed = Date.now() - t0;
    t.ok(elapsed <= 2200, `冷启动画面总时长应约 1 秒内收完，实际 ${elapsed}ms`);

    // 同一编号刷新页面：不再播
    await page.reload();
    await page.waitForSelector("#pages > .pg", { state: "attached" });
    await t.until(() => page.evaluate(() => !!window.__atReady), "刷新后 hostReady 仍应调用");
    const afterReload = await page.evaluate(() => window.__atReady);
    t.eq([afterReload.hidden, afterReload.splashAttr], [true, ""], "同一 __MD_BOOT 刷新后不应再播启动画面");

    // 换一个新编号重新打开（模拟重新启动程序）：又播
    const page2 = await t.open("#/", {
      host: true,
      boot: "boot-beta",
      theme: "light",
      setup: async ctx => { await ctx.addInitScript(hookReadySnapshot); },
    });
    await t.until(() => page2.evaluate(() => !!window.__atReady), "新编号 hostReady 应被调用");
    const snap2 = await page2.evaluate(() => window.__atReady);
    t.eq([snap2.hidden, snap2.splashAttr], [false, "play"], "换一个 __MD_BOOT 后应再次播放启动画面");
    t.eq(snap2.bg, hexToRgb(snap2.tokenBg), "浅色模式下启动画面底色应等于浅色 --bg");
    await t.until(() => page2.evaluate(() => document.getElementById("splash").hidden), "新编号启动画面应自动收起", 2500);
  },

  "局域网浏览器不播启动画面（即使注入 __MD_BOOT）": async t => {
    const page = await t.open("#/", { host: false, boot: "lan-boot" });
    await page.waitForSelector("#pages > .pg", { state: "attached" });
    const r = await page.evaluate(() => [document.getElementById("splash").hidden, document.documentElement.dataset.splash || ""]);
    t.eq(r, [true, ""], "局域网浏览器不应播放启动画面");
  },

  "点击和按任意键立即跳过，且跳过的按键不触发别的快捷键": async t => {
    // 1) 点击跳过
    let releaseHome;
    const homeGate = new Promise(r => { releaseHome = r; });
    const page = await t.open("#/", {
      host: true,
      boot: "boot-click",
      setup: async ctx => {
        await ctx.route("**/next/js/pages/home/index.js", async r => { await homeGate; await r.continue(); });
      },
    });
    await page.waitForSelector("#splash:not([hidden])");
    const tClick = Date.now();
    await page.click("#splash");
    await t.until(() => page.evaluate(() => document.getElementById("splash").hidden), "点击应立即跳过启动画面", 800);
    t.ok(Date.now() - tClick < 500, "点击跳过应在极短时间内完成");
    releaseHome();

    // 2) 按键跳过且不触发别的快捷键
    let releaseHome2;
    const homeGate2 = new Promise(r => { releaseHome2 = r; });
    const page2 = await t.open("#/", {
      host: true,
      boot: "boot-key",
      setup: async ctx => {
        await ctx.route("**/next/js/pages/home/index.js", async r => { await homeGate2; await r.continue(); });
      },
    });
    await page2.waitForSelector("#splash:not([hidden])");
    await page2.evaluate(() => {
      window.__shortcutHits = [];
      window.addEventListener("keydown", e => window.__shortcutHits.push("win:" + e.key));
      document.addEventListener("keydown", e => window.__shortcutHits.push("doc:" + e.key));
    });
    await page2.keyboard.press("t");
    await t.until(() => page2.evaluate(() => document.getElementById("splash").hidden), "按任意键应立即跳过启动画面", 800);
    t.eq(await page2.evaluate(() => window.__shortcutHits), [], "跳过启动画面那一下的按键不能触发别的快捷键");
    // 跳过以后的正常按键应恢复
    await page2.keyboard.press("t");
    t.eq(await page2.evaluate(() => window.__shortcutHits), ["doc:t", "win:t"], "跳过完成后普通按键应恢复正常");
    releaseHome2();
  },

  "减少动态：不播动画，直接显示拼好的图标和字标，第一页就绪即收": async t => {
    let releaseHome;
    const homeGate = new Promise(r => { releaseHome = r; });
    const page = await t.open("#/", {
      host: true,
      boot: "boot-reduced",
      reducedMotion: "reduce",
      setup: async ctx => {
        await ctx.route("**/next/js/pages/home/index.js", async r => { await homeGate; await r.continue(); });
      },
    });
    await page.waitForSelector("#splash:not([hidden])");
    const still = await page.evaluate(() => {
      const sp = document.getElementById("splash");
      const blks = [...sp.querySelectorAll(".splash-blk:not(.splash-empty)")];
      const word = sp.querySelector(".splash-word");
      const bars = [...sp.querySelectorAll(".splash-bar i")];
      return {
        attr: document.documentElement.dataset.splash,
        allOpaque: blks.every(b => getComputedStyle(b).opacity === "1"),
        noAnim: blks.every(b => getComputedStyle(b).animationName === "none"),
        wordOpaque: getComputedStyle(word).opacity === "1",
        wordNoAnim: getComputedStyle(word).animationName === "none",
        barsLit: bars.every(b => b.classList.contains("on")),
      };
    });
    t.eq(still, { attr: "still", allOpaque: true, noAnim: true, wordOpaque: true, wordNoAnim: true, barsLit: true },
      "减少动态时应直接显示拼好的图标、字标和进度，不播动画");
    const tRel = Date.now();
    releaseHome();
    await t.until(() => page.evaluate(() => document.getElementById("splash").hidden), "第一页就绪后应立即收起", 600);
    t.ok(Date.now() - tRel < 450, "减少动态就绪即收，不应等到 740ms 动画结束");
  },

  "封顶约 1 秒：首页迟迟不就绪也会在封顶后自动淡出": async t => {
    let releaseHome;
    const homeGate = new Promise(r => { releaseHome = r; });
    const t0 = Date.now();
    const page = await t.open("#/", {
      host: true,
      boot: "boot-cap",
      setup: async ctx => {
        await ctx.route("**/next/js/pages/home/index.js", async r => { await homeGate; await r.continue(); });
      },
    });
    await page.waitForSelector("#splash:not([hidden])");
    await t.until(() => page.evaluate(() => document.getElementById("splash").hidden), "封顶时间到后应自动淡出隐藏", 2400);
    const dt = Date.now() - t0;
    t.ok(dt >= 850 && dt <= 2200, `封顶淡出时间应在约 1 秒左右，实际 ${dt}ms`);
    releaseHome();
  },
};
