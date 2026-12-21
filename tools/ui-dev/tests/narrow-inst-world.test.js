// 窄屏（手机）下「玩家」「世界与备份（换地图、备份）」三页的排法与要紧操作。
// 排版用 tests/narrow.js 的 openNarrow + checkPage 量（PHONES 两种手机都量，滚到底再量一遍）；
// 要紧的操作用 page.tap 点、用 audit 量样子。仿真后端怎么摆见 inst-players.test.js / inst-world.test.js。
"use strict";

const { PHONES, openNarrow, audit, checkPage } = require("./narrow");

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const SURVIVAL = "生存服 · 朋友";
const MODPACK = "机械动力整合包";

// 各栏都塞几条、名字有长有短，量「很多条数据」时的排法
const MANY_PLAYERS = {
  online: ["Steve", "Alex", "Notch_CN", "LongNamePlayer16", "Zoe"],
  ops: [{ name: "Steve" }, { name: "Alex" }, { name: "Moderator_One" }],
  banned: [{ name: "Griefer233" }, { name: "BadActor_2024" }],
  whitelist: [{ name: "Steve" }, { name: "Alex" }, { name: "Friend_With_Long_Name" }, { name: "OldPlayer99" }, { name: "Newcomer_2026" }],
};

// 备份清单：带标签的、不带标签的、定时的、还原前自动的、还留在原文件夹的
const MANY_BACKUPS = [
  { file: "20261220-210000.000000000.zip", sizeMb: 512.4, time: "2026-12-20 21:00:00", label: "更新插件前" },
  { file: "20261220-040000.000000000.zip", sizeMb: 498.1, time: "2026-12-20 04:00:00", label: "定时" },
  { file: "20261219-210000.000000000.zip", sizeMb: 475.0, time: "2026-12-19 21:00:00" },
  { file: "20261219-040000.000000000.zip", sizeMb: 460.2, time: "2026-12-19 04:00:00", label: "定时" },
  { file: "20261218-183000.000000000-搬家前.zip", sizeMb: 1024.6, time: "2026-12-18 18:30:00", label: "搬家前", elsewhere: true, dir: "D:\\OldBackups\\生存服" },
  { file: "20261218-040000.000000000.zip", sizeMb: 440.9, time: "2026-12-18 04:00:00", label: "还原前自动" },
];

const showBad = bad => bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n");

// checkPage 加「滚到底再量一遍」。滚到底时吸在屏幕顶上的标签条（.k-side）会盖住正滚到它下面的内容，
// audit 把这报成「压住」——和底部胶囊一样，滚一下就出来，不算毛病；可 narrow.js 的豁免清单只写了
// #dock/#wnav/.k-sbar/.k-dlg-acts，没算 .k-side（已汇报主会话）。这里只豁免详情里点到标签条的那一种，
// 别的「压住」照样报。
async function checkPageBottom(t, page, title) {
  await checkPage(t, page, title, { scroll: false });
  const end = await page.evaluate(() => {
    const pg = document.querySelector("#pages > .pg:not([inert])");
    if (pg.scrollLeft !== 0) return "页面被横着滚开了";
    pg.scrollTop = pg.scrollHeight;
    return "";
  });
  t.ok(!end, title + end);
  await page.waitForTimeout(80);
  const bad = (await audit(page)).filter(x => !(x.kind === "压住" && /in-tab|in-sub|k-side/.test(x.detail)));
  t.ok(!bad.length, `${title}滚到底以后有 ${bad.length} 处排不下：\n` + showBad(bad));
}

// 等确认框彻底从 DOM 移除（退场动画 --dur-page-out 之后才 remove，不能只等 is-leave）
const waitDialogGone = page => page.waitForSelector("#dialogs .k-mask", { state: "detached" });

module.exports = {
  "玩家页：两种手机上排得下（各栏多条数据）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(SURVIVAL, "players"), {
        viewport: v,
        state: {
          stage4: { active: true, players: { [SURVIVAL]: MANY_PLAYERS } },
          inst: { name: SURVIVAL, status: "running", whitelistOn: true },
        },
      });
      await page.waitForSelector(".pl .pl-row");
      await checkPageBottom(t, page, "玩家页");
    }
  },

  "玩家页：窄屏里给在线玩家点操作键、往白名单里加一个名字": async t => {
    const page = await openNarrow(t, instUrl(SURVIVAL, "players"), {
      state: {
        stage4: { active: true, players: { [SURVIVAL]: { online: ["Steve", "Alex"], ops: [], banned: [], whitelist: [{ name: "Steve" }] } } },
        inst: { name: SURVIVAL, status: "running", whitelistOn: true },
      },
    });
    await page.waitForSelector('.pl-row[data-pl-name="Alex"]');

    // 在线 Alex 点王冠 → 设为管理员（操作键窄屏里一直显示，不用悬停）
    await page.tap('[data-pl-col="online"] .pl-row[data-pl-name="Alex"] .pl-op');
    await t.until(() => {
      const op = t.mock.state.stage4.lastPlayerOp;
      return op && op.action === "op" && op.player === "Alex";
    }, "发出 op 请求");
    await t.until(async () => (await page.locator('[data-pl-col="ops"] .pl-row[data-pl-name="Alex"]').count()) === 1, "Alex 进入管理员栏");

    // 白名单输入框打一个名字，点「+」加入
    await page.fill('[data-pl-col="wl"] .pl-add input', "NewPlayer_1");
    await page.tap('[data-pl-col="wl"] .pl-plus');
    await t.until(() => {
      const op = t.mock.state.stage4.lastPlayerOp;
      return op && op.action === "whitelist-add" && op.player === "NewPlayer_1";
    }, "发出 whitelist-add 请求");
    await t.until(async () => (await page.locator('[data-pl-col="wl"] .pl-row[data-pl-name="NewPlayer_1"]').count()) === 1, "新名字进入白名单");

    // 操作之后（栏目变高了）再量一遍这一页
    const bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "操作后玩家页仍排得下：\n" + showBad(bad));
  },

  "备份页：两种手机上排得下（多条备份、定时、原文件夹标签），空清单也占位": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(SURVIVAL, "world/backups"), {
        viewport: v,
        state: {
          stage4: { active: true },
          inst: {
            name: SURVIVAL, status: "running",
            policies: { crashRestart: true, schedules: [{ type: "backup", at: "04:00" }, { type: "backup", at: "12:30" }] },
            backups: MANY_BACKUPS,
            worldFrom: { backup: MANY_BACKUPS[0].file, backupTime: "2026-12-20 21:00", at: "2026-12-20 21:05" },
          },
        },
      });
      await page.waitForSelector(".wd-bk .wd-row");
      await checkPageBottom(t, page, "备份页");
    }
    // 空清单：「暂无备份」要自己占位显示，不能叠到别处
    const page = await openNarrow(t, instUrl(SURVIVAL, "world/backups"), {
      state: { stage4: { active: true }, inst: { name: SURVIVAL, backups: [] } },
    });
    await page.waitForSelector(".wd-bk .wd-none");
    await checkPageBottom(t, page, "备份页（空清单）");
  },

  "备份页：点「立即备份存档」、打开一份备份的「还原」确认框并量那个框": async t => {
    const page = await openNarrow(t, instUrl(SURVIVAL, "world/backups"), {
      state: {
        stage4: { active: true },
        inst: { name: SURVIVAL, status: "running", worldFrom: { backup: "20261201-000000.000000000.zip", backupTime: "2026-12-01 00:00", at: "2026-12-01 00:10" } },
      },
    });
    await page.waitForSelector(".wd-bk .wd-row");
    // 「当前存档」提示条是长文字，先量一遍整页
    let bad = await audit(page, { root: ".in-cp" });
    t.ok(!bad.length, "备份页（带当前存档提示条）排得下：\n" + showBad(bad));

    // 点「立即备份存档」
    await page.tap(".wd-go");
    await t.until(() => !!t.mock.state.lastBackup, "提交了立即备份");
    await t.until(async () => (await page.locator(".wd-bk .wd-row").count()) === 4, "备份列表多出一行");

    // 打开第一份备份的「还原」确认框，量那个框
    await page.locator('.wd-bk .wd-row [data-act="restore"]').first().tap();
    await page.waitForSelector("#dialogs .k-dlg");
    bad = await audit(page, { root: "#dialogs .k-dlg" });
    t.ok(!bad.length, "还原确认框排得下：\n" + showBad(bad));
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("还原前会自动备份当前存档"), "确认框文案在");
    await page.tap('#dialogs [data-key="cancel"]');
    await waitDialogGone(page);
  },

  "换地图页：两种手机上排得下（无恢复点与有恢复点）": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(SURVIVAL, "world/map"), {
        viewport: v,
        state: { stage4: { active: true }, world: { reset: true } },
      });
      await page.waitForSelector(".wd-home");
      await checkPageBottom(t, page, "换地图页（无恢复点）");
    }
    // 有恢复点的服务器：卡片里的「换回导入前的存档」键要排得下
    const page = await openNarrow(t, instUrl(MODPACK, "world/map"), {
      state: { stage4: { active: true }, world: { reset: true } },
    });
    await page.waitForSelector(".wd-pt");
    await checkPageBottom(t, page, "换地图页（有恢复点）");
  },

  "换地图向导：选候选、核对、进度三屏在窄屏里都排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(MODPACK, "world/map"), {
        viewport: v,
        local: true,
        state: { stage4: { active: true }, world: { reset: true, quick: true } },
      });
      await page.waitForSelector(".wd-home");

      // 一个来源里三张地图 → 选候选屏
      await page.fill(".wd-prow input", "D:\\Maps\\multi");
      await page.tap('.wd-prow button[aria-label="检测地图路径"]');
      await page.waitForSelector(".wd-cand");
      t.eq(await page.locator(".wd-cand").count(), 3, "三张候选地图");
      await checkPageBottom(t, page, "换地图·选候选");

      // 下一步 → 核对屏（这张地图比服务器版本新，被拦下）
      await page.tap(".wd-foot .k-btn-pri");
      await page.waitForSelector(".wd-rel");
      await checkPageBottom(t, page, "换地图·核对（被拦下）");

      // 回首页，换一张版本一致的地图走完全程 → 进度屏
      await page.tap(".wd-foot .k-btn:not(.k-btn-pri)");
      await page.waitForSelector(".wd-cand");
      await page.tap(".wd-foot .k-btn:not(.k-btn-pri)");
      await page.waitForSelector(".wd-home");
      await page.fill(".wd-prow input", "D:\\Maps\\plain");
      await page.tap('.wd-prow button[aria-label="检测地图路径"]');
      await page.waitForSelector(".wd-cand");
      await page.tap(".wd-foot .k-btn-pri");
      await page.waitForSelector(".wd-rel");
      await checkPageBottom(t, page, "换地图·核对");
      await page.tap(".wd-foot .k-btn-pri");
      await page.waitForSelector("#dialogs .k-dlg");
      await page.tap('#dialogs [data-key="ok"]');
      await waitDialogGone(page); // 退场动画期间别量，框还叠在进度页上
      await page.waitForSelector(".wd-task .wd-step");
      await checkPageBottom(t, page, "换地图·进度");
    }
  },
};
