"use strict";

const { scenes, visit } = require("../scenes");
const { checkLanguage, tapReach } = require("./language-layout");

module.exports = {
  "首页伪语言核对按钮、读屏名称、任务、失败与旧记录": async t => {
    for (const scene of scenes("^home/(empty|broken|failure|stop|remote|tasks|settings|world|folder|legacy)$")) {
      await visit(t.browser, scene, { width: 360, lang: "pseudo" }, async page => {
        t.eq(await checkLanguage(page, scene, "pseudo"), [], scene.id);
      });
    }
  },

  "轮询更新数量、复数和加粗位置，启动失败按原始端口取词": async t => {
    const [cards] = scenes("^home/cards$");
    const one = { ...cards.state.instances[0], onlineCount: 1 };
    await t.state({ instances: [one], tunnels: [] });
    const page = await t.open("#/", { lang: "en", setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".hm-lc");
    const counts = () => page.locator(".hm-chip").allTextContents();
    t.eq(await counts(), ["1 running", "1 player online", "1 server"], "单数");
    const button = await page.locator(".hm-chip b").nth(1).elementHandle();
    const two = { ...cards.state.instances[2], port: one.port };
    await t.state({ instances: [{ ...one, onlineCount: 1200, maxPlayers: 2000 }, two] });
    await page.clock.fastForward(3100);
    await page.waitForSelector(".hm-btn-go");
    t.eq(await counts(), ["1 running", "1,200 players online", "2 servers"], "复数和数字分组");
    t.eq(await button.evaluate(el => [el.isConnected, el.textContent]), [true, "1,200"], "只改数字和单位");
    t.eq(await page.textContent(".hm-stats-v.is-ok"), "1,200/2,000", "人数和上限");
    t.allowStatus(400);
    await page.click(".hm-btn-go");
    await page.waitForSelector(".hm-warn-badge.is-err");
    const tip = await page.getAttribute(".hm-warn-badge.is-err", "data-tip");
    t.ok(tip.includes("Port 25565") && tip.includes(one.name) && !/\p{Script=Han}/u.test(tip), tip);
    t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "启动失败所用词包齐全");
    const [scene] = scenes("^home/cards$");
    await visit(t.browser, scene, { width: 320, lang: "ja" }, async p => {
      const total = p.locator(".hm-chip").last();
      t.eq(await total.textContent(), "サーバー 4 台", "日文数量在句中");
      t.eq(await total.locator("b").innerText(), "4", "只加粗数量");
    });
  },

  "任务标题、步骤和标签按消息显示，旧后端原文和文件名作为文本": async t => {
    const [scene] = scenes("^home/tasks$");
    await visit(t.browser, scene, { lang: "en" }, async page => {
      const row = id => page.locator('[data-task-id="' + id + '"] .hm-nrow-s');
      t.eq(await row("step").textContent(), "Generate launch script", "步骤消息");
      t.eq(await row("label").textContent(), "Downloading Java 21", "进度标签优先");
      t.ok((await page.textContent(".hm-nrow-t")).includes("Create server Alpha"), "标题");
      t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], "没有缺译");
    });
    const name = "<b>{name}</b>";
    await t.state({ configBroken: { kept: true, keptAs: name }, taskList: [{ id: "old", title: "旧标题", label: "旧进度" }] });
    const page = await t.open("#/", { lang: "fr" });
    await page.click(".hm-ntc");
    t.eq(await page.textContent(".hm-ncol-cfg .hm-nrow-s .hm-mono"), name, "文件名原样显示");
    t.eq(await page.textContent(".hm-ncol-tasks .hm-nrow-t"), "旧标题", "标题回退");
    t.eq(await page.textContent(".hm-ncol-tasks .hm-nrow-s"), "旧进度", "标签回退");
  },

  "空首页的加号：德文的逗号紧跟图标，中文前后仍各空 6 px": async t => {
    const [scene] = scenes("^home/empty$");
    for (const [lang, char, gap] of [["de", ",", 0], [undefined, "开", 6]]) await visit(t.browser, scene, { lang }, async page => {
      const got = await page.locator(".hm-hero-plus").evaluate(plus => {
        const range = document.createRange();
        range.setStart(plus.nextSibling, 0);
        range.setEnd(plus.nextSibling, 1);
        return [range.toString(), range.getBoundingClientRect().left - plus.getBoundingClientRect().right];
      });
      t.ok(got[0] === char && Math.abs(got[1] - gap) < 1, (lang || "中文") + " " + got);
    });
  },

  "平板空首页保留实际可点的未建完文件夹操作": async t => {
    const [scene] = scenes("^home/folder$");
    await visit(t.browser, { ...scene, state: { empty: true, creatingLeftovers: scene.state.creatingLeftovers } },
      { width: 768, lang: "de" }, async page => {
        t.ok(await page.isVisible(".k-dlg .k-danger-text"), "点击后看到不可恢复的后果");
        t.eq(await checkLanguage(page, scene, "de"), [], "确认框");
      });
  },

  "统计值只比格子宽出不到 1 px 时也折行，不换成省略号": async t => {
    const [scene] = scenes("^home/long$");
    await visit(t.browser, scene, { width: 1280, lang: "fr" }, async page => {
      const got = await page.locator(".hm-lc .hm-stats").first().evaluate(async bar => {
        const value = bar.querySelector(".hm-stats-v"), cell = value.parentElement;
        const width = el => { const range = document.createRange(); range.selectNodeContents(el); return range.getBoundingClientRect().width; };
        const text = "Il y a 2 min";
        value.textContent = text;
        // 把这一格定成恰好比文字窄半个像素，再写一次文字，让页面重新判断。
        const style = getComputedStyle(cell);
        bar.style.gridTemplateColumns = `${width(value) + parseFloat(style.paddingLeft) + parseFloat(style.paddingRight) - 0.5}px minmax(0, 1fr)`;
        value.textContent = text;
        await new Promise(done => setTimeout(done, 300));
        const nowrap = getComputedStyle(value).whiteSpace === "nowrap";
        return { wrap: bar.classList.contains("is-wrap"), cut: nowrap && width(value) > value.getBoundingClientRect().width + 0.05, text: value.textContent };
      });
      t.eq(got, { wrap: true, cut: false, text: "Il y a 2 min" });
    });
  },

  "长名称最多两行，控制台与启停操作放不下时状态独占一行": async t => {
    const [scene] = scenes("^home/long$");
    await visit(t.browser, scene, { width: 320, lang: "ja" }, async page => {
      const names = await page.locator(".hm-rc-nm.is-long,.hm-lc-nm.is-long").evaluateAll(els =>
        els.map(el => el.dataset.tip === el.textContent && el.clientHeight <= parseFloat(getComputedStyle(el).lineHeight) * 2 + 1));
      t.eq(names, [true, true], "大卡和小块均保留全文");
      t.eq(await checkLanguage(page, scene, "ja"), [], "日文操作完整可见");
      t.ok((await page.locator(".hm-act-btn").first().innerText()).includes("コンソール"), "日文控制台入口");
      t.ok(await page.locator(".hm-acts.is-wrap").count() > 0, "按内容触发折行");
    });
    await visit(t.browser, scene, { width: 1280 }, async page => {
      const heights = await page.locator(".hm-lc").evaluateAll(els => els.map(e => e.offsetHeight));
      t.ok(new Set(heights).size === 1 && heights[0] > 188, "桌面大卡同排等高");
    });
  },

  "窄屏的告警角标只在相邻一侧收窄点击区，单独一个时四边照旧各伸出 8 px": async t => {
    const [scene] = scenes("^home/broken$");
    const [both] = scene.state.instances;
    const state = { tunnels: [], instances: [{ ...both, name: "One", lastStartError: "", lastStartErrorMsg: undefined }, { ...both, name: "Two" }] };
    for (const lang of [undefined, "de"]) {
      await visit(t.browser, { ...scene, state, ready: ".hm-lc" }, { width: 360, lang }, async page => {
        const reach = await tapReach(page.locator(".hm-warn-badge"));
        t.eq(reach.length, 3, "一张卡片一个告警，另一张两个");
        const near = (got, want) => Math.abs(got - want) <= 1;
        const [one, java, error] = reach, side = lang ? 6 : 8; // 名称也是链接，外语界面里这一侧不和它重叠
        t.ok(near(one.left, side) && [one.right, one.top, one.bottom].every(n => near(n, 8)), `${lang || "中文"} 单独一个 ${JSON.stringify(one)}`);
        t.ok(near(java.left, side) && near(java.right, 3) && near(error.left, 3) && near(error.right, 8), `${lang || "中文"} 相邻两个 ${JSON.stringify([java, error])}`);
        if (lang) t.eq(await checkLanguage(page, scene, lang), [], "没有重叠");
      });
    }
  },

  "基准窗口排满两排长名称的小块：名称一行，全文在悬停提示，启动键不被底部胶囊盖住": async t => {
    const names = ["和同学们一起玩的生存服务器第二季", "模组", "快照", "小游戏服务器大厅", "机械动力 1.20.1 整合包", "Better MC Fabric 1.21", "空岛生存第二季服务器", "测试"];
    await t.state({ tunnels: [], instances: names.map((name, i) => ({
      name, core: "paper", kind: "game", mc: "1.21.4", port: 25565 + i, status: "stopped", onlineCount: 0, maxPlayers: 20,
      uptimeSec: 0, createdAt: "2026-05-01", lastStartedAt: new Date(Date.UTC(2026, 4, 9, 0, 60 - i)).toISOString(),
    })) });
    const page = await t.open("#/", { viewport: { width: 1280, height: 800 }, reducedMotion: "reduce" });
    await page.waitForSelector(".hm-rc");
    await page.evaluate(() => document.fonts.ready);
    await page.waitForTimeout(100);
    const r = await page.evaluate(() => {
      const dock = document.querySelector("#dock").getBoundingClientRect();
      return [...document.querySelectorAll(".hm-rc")].map(el => {
        const act = el.querySelector(".hm-rc-act"), box = act.getBoundingClientRect(), name = el.querySelector(".hm-rc-nm");
        const hit = document.elementFromPoint(box.x + box.width / 2, box.bottom - 2);
        return { name: name.textContent, height: el.offsetHeight, covered: Math.round(el.getBoundingClientRect().bottom - dock.top) > 0, act: act.contains(hit),
          tip: name.scrollWidth > name.clientWidth + 1 ? name.dataset.tip === name.textContent : !name.dataset.tip };
      });
    });
    t.eq(r.length, 5, "「其他」里排成两排");
    t.eq(r.filter(x => x.height !== 54 || x.covered || !x.act || !x.tip), [], "小块不加高、不压到胶囊");
    t.ok(await page.locator("a.hm-rc-nm[data-tip]").count() > 0, "确有放不下的名称");
  },
};
