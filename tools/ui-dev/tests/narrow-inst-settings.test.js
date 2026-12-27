// 窄屏（手机）下服务器详情页「定时任务」「设置 → 常用 / 启动与内存 / 全部配置」和代理端「设置 → 代理配置」的排法与要紧操作。
// 每页一条「两种手机上排得下」（PHONES 两种都量，checkPage 连滚到底一起量），再加这一页要紧的一两件事走得通；
// 很多条数据、空态、出错态、弹窗、展开的块、换了分段以后这些状态用仿真后端摆出来再量。
// 样式规则在 internal/web/ui/styles/pages/inst-tasks.css、inst-settings.css、parts/mem-grid.css 末尾「窄屏」一段；
// 脚本只在 settings-common.js（分组片滚到整页、填错项滚到屏幕中间）和 settings-jvm.js（新加的参数行滚进视野）里按 env.isNarrow 分了支。
"use strict";
const { PHONES, SMALL, openNarrow, audit, checkPage, touch } = require("./narrow");

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const SURV = "生存服 · 朋友"; // Paper 1.21.4，运行中，默认带两条定时任务
const MOD = "机械动力整合包"; // Forge 1.20.1，停服，带构建下拉和一条自定义 JVM 参数
const PROXY = "群组代理"; // Velocity 代理端

const showBad = bad => bad.map(x => `  ${x.kind}  ${x.what}  ${x.detail}`).join("\n");
const noBad = (t, page, root, title, minTap) =>
  audit(page, { root, minTap }).then(bad => t.ok(!bad.length, `${title}有 ${bad.length} 处排不下：\n${showBad(bad)}`));
// 量以前等淡入/滑入动画走完（菜单 k-dm-in、新行 growEl、保存条计数淡入都是 --dur-in 级）：
// 动到一半量会把按钮算成「藏着」（全透明却点得到）
const settle = (page, ms = 450) => page.waitForTimeout(ms);

// 保存条里的东西不能叠在一起：可见的直接子元素两两量矩形，相交就报（audit 里吸底的条不查叠字，这里单独量）
async function noOverlap(t, page, sel, title) {
  const bad = await page.evaluate(s => {
    const box = document.querySelector(s);
    if (!box) return ["找不到 " + s];
    const kids = [...box.children].filter(el => {
      const st = getComputedStyle(el);
      const r = el.getBoundingClientRect();
      return st.display !== "none" && st.visibility !== "hidden" && r.width > 1 && r.height > 1 && (el.textContent.trim() || el.querySelector("button, input, [role]"));
    });
    const out = [];
    for (let i = 0; i < kids.length; i++) {
      for (let j = i + 1; j < kids.length; j++) {
        const a = kids[i].getBoundingClientRect(), b = kids[j].getBoundingClientRect();
        const ox = Math.min(a.right, b.right) - Math.max(a.left, b.left);
        const oy = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
        if (ox > 1 && oy > 1) out.push(`${kids[i].className} 和 ${kids[j].className} 叠在一起（${Math.round(ox)}×${Math.round(oy)}）`);
      }
    }
    return out;
  }, sel);
  t.eq(bad, [], `${title}：里面的东西不叠在一起`);
}

// 键正中间那一点点得到（没被别的东西盖住）
async function hittable(t, page, sel, title) {
  const hit = await page.evaluate(s => {
    const el = document.querySelector(s);
    if (!el) return "找不到 " + s;
    const r = el.getBoundingClientRect();
    const h = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
    return h && (h === el || el.contains(h) || h.contains(el)) ? "" : `正中间点到的是 ${h ? h.className || h.tagName : "空"}`;
  }, sel);
  t.eq(hit, "", `${title}：点得到`);
}

// 保存条吸在底部胶囊上面，不压住胶囊
const sbarAboveDock = async (t, page, sel, title) => {
  const bad = await page.evaluate(s => {
    const bar = document.querySelector(s), dock = document.querySelector("#dock");
    if (!bar || !dock) return "找不到保存条或底部胶囊";
    const a = bar.getBoundingClientRect(), b = dock.getBoundingClientRect();
    return a.bottom <= b.top + 1 ? "" : `保存条底边 ${Math.round(a.bottom)} 压到了胶囊顶边 ${Math.round(b.top)}`;
  }, sel);
  t.eq(bad, "", title);
};

// 很多条任务：三个文件夹（活动、扫地、存档）+ 两条未分组，命令有长有短
const MANY_TASKS = {
  crashRestart: true,
  schedules: [
    { type: "restart", at: "04:00", args: "" },
    { type: "command", at: "20:00", args: "say 今晚 8 点打龙集合！", group: "活动" },
    { type: "command", every: 60, args: "kill @e[type=item]", group: "扫地" },
    { type: "backup", every: 60, group: "存档" },
    { type: "backup", at: "03:00", group: "存档" },
    { type: "command", every: 30, args: "say 整点报时，现在是整点，大家准备一下", group: "活动" },
    { type: "restart", every: 720, args: "" },
    { type: "command", at: "12:30", args: "tellraw @a {\\\"text\\\":\\\"中午了，该吃饭了\\\"}", group: "活动" },
  ],
};

module.exports = {
  "窄屏·定时任务：两种手机上排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(SURV, "tasks"), { viewport: v });
      await page.waitForSelector(".tk-row");
      await checkPage(t, page, `定时任务（${v.width}×${v.height}）`);
    }
  },

  "窄屏·定时任务：很多条任务与文件夹、收起展开、行菜单、换成「每隔」、空态、读错都排得下": async t => {
    const page = await openNarrow(t, instUrl(SURV, "tasks"), {
      viewport: SMALL,
      state: { inst: { name: SURV, policies: MANY_TASKS } },
    });
    await page.waitForSelector(".tk-fd");
    await t.until(() => page.evaluate(() => document.querySelectorAll(".tk-row").length === 8), "八条任务都渲染出来");
    await noBad(t, page, ".tk", "很多条任务");

    // 收起「活动」文件夹，再展开
    await page.tap('.tk-fd[data-folder="活动"] .tk-fh');
    await t.until(() => page.evaluate(() => document.querySelector('.tk-fd[data-folder="活动"]').classList.contains("is-shut")), "活动文件夹收起");
    await settle(page, 400); // 收起的折叠动画走完再量
    await noBad(t, page, ".tk", "收起文件夹以后");
    await page.tap('.tk-fd[data-folder="活动"] .tk-fh');
    await t.until(() => page.evaluate(() => !document.querySelector('.tk-fd[data-folder="活动"]').classList.contains("is-shut")), "活动文件夹展开");
    await settle(page, 400);

    // 行尾「更多」菜单打得开（窄屏里一直显示，点得到）
    await page.tap(".tk-row .tk-more");
    await page.waitForSelector("#menus .k-menu .k-menu-it");
    await settle(page);
    await noBad(t, page, "#menus .k-menu", "行菜单", 40);
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector("#menus .k-menu")), "菜单收起");

    // 换成「每隔」：时刻框换成步进器
    await page.tap('.tk-add .k-seg[aria-label="执行方式"] .k-seg-opt[data-value="every"]');
    await page.waitForSelector(".tk-whenv .k-step");
    await page.waitForTimeout(400); // 换控件是滑入动画
    await noBad(t, page, ".tk", "换成「每隔」以后");

    // 空态：一条任务没有
    const empty = await openNarrow(t, instUrl(SURV, "tasks"), {
      viewport: SMALL,
      state: { inst: { name: SURV, policies: { crashRestart: false, schedules: [] } } },
    });
    await empty.waitForSelector(".tk-box.is-none");
    await noBad(t, empty, ".tk", "空态");

    // 读错：policies 接口 500，出错态排得下、重试键点得到
    t.allowErrors = true; // 500 会在控制台留一条
    const err = await openNarrow(t, instUrl(SURV, "tasks"), {
      viewport: SMALL,
      setup: async ctx => {
        await ctx.route("**/api/instances/*/policies", r => r.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "仿真故障" }) }));
      },
    });
    await err.waitForSelector(".tk-state .k-state");
    await noBad(t, err, ".tk-state", "读错态");
  },

  "窄屏·定时任务：添加一条，保存条出现「1 项修改未保存」，保存点得到、吸在胶囊上面，保存成功": async t => {
    const page = await openNarrow(t, instUrl(SURV, "tasks"), { viewport: SMALL });
    await page.waitForSelector(".tk-row");

    // 改时间再添加（默认 04:00 重启已存在，直接添加会被去重）
    await page.fill(".tk-at .tk-in", "06:15");
    await page.tap(".tk-addb");
    await t.until(() => page.evaluate(() => [...document.querySelectorAll(".tk-row .tk-when")].some(e => e.textContent.includes("06:15"))), "新任务加进列表");

    // 保存条：Dirty 计数出现，条里的两个开关、计数、保存键不叠在一起
    await t.until(() => page.evaluate(() => document.querySelector(".tk > .k-sbar").classList.contains("is-dirty")), "保存条变脏");
    t.ok((await page.textContent(".tk > .k-sbar .k-sbar-count")).includes("1 项修改未保存"), "计数显示「1 项修改未保存」");
    await noOverlap(t, page, ".tk > .k-sbar", "保存条");
    await noOverlap(t, page, ".tk-sws", "保存条里的两个开关");
    await sbarAboveDock(t, page, ".tk > .k-sbar", "保存条吸在底部胶囊上面");
    await hittable(t, page, ".tk > .k-sbar .k-sbar-save", "保存键");
    await settle(page); // 新行的滑入动画走完再量
    await noBad(t, page, ".tk", "添加以后");

    // 保存成功：仿真后端里多出这条任务，保存条变干净
    await page.tap(".tk > .k-sbar .k-sbar-save");
    await t.until(() => page.evaluate(() => !document.querySelector(".tk > .k-sbar").classList.contains("is-dirty")), "保存后变干净");
    const saved = await page.evaluate(() => fetch("/api/instances/" + encodeURIComponent("生存服 · 朋友") + "/policies", { headers: { "X-Token": "mock" } }).then(r => r.json()));
    t.ok(saved.data.schedules.some(s => s.type === "restart" && s.at === "06:15"), "仿真后端里存上了 06:15 的重启任务");
  },

  "窄屏·常用设置：两种手机上排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(SURV, "settings/common"), { viewport: v, state: { stage4: { active: true } } });
      await page.waitForSelector('.st-f[data-k="motd"]');
      await checkPage(t, page, `常用设置（${v.width}×${v.height}）`);
    }
  },

  "窄屏·常用设置：改一项，保存条出现「1 项修改未保存」且「保存」点得到、保存成功；搜不到时空态排得下": async t => {
    const page = await openNarrow(t, instUrl(SURV, "settings/common"), { viewport: SMALL, state: { stage4: { active: true } } });
    await page.waitForSelector('.st-sw-wrap[data-k="pvp"] .k-sw');

    // 改一项：拨动 pvp 开关（服务器运行中，保存条提示「保存后需重启生效」）
    await page.tap('.st-sw-wrap[data-k="pvp"] .k-sw');
    await t.until(() => page.evaluate(() => document.querySelector(".st-cm > .k-sbar").classList.contains("is-dirty")), "保存条变脏");
    t.ok((await page.textContent(".st-cm > .k-sbar .k-sbar-count")).includes("1 项修改未保存"), "计数显示「1 项修改未保存」");
    t.ok((await page.textContent(".st-cm > .k-sbar .k-sbar-note")).includes("保存后需重启生效"), "运行中提示保存后需重启生效");
    await noOverlap(t, page, ".st-cm > .k-sbar", "保存条");
    await sbarAboveDock(t, page, ".st-cm > .k-sbar", "保存条吸在底部胶囊上面");
    await hittable(t, page, ".st-cm > .k-sbar .k-sbar-save", "保存键");
    await settle(page); // 计数和「放弃修改」的淡入走完再量
    await noBad(t, page, ".st-cm", "改了一项以后");

    // 保存成功：提交了 pvp，保存条变干净并换成「已保存，重启服务器后生效 + 立即重启」，也不叠在一起
    await page.tap(".st-cm > .k-sbar .k-sbar-save");
    await t.until(() => page.evaluate(() => !document.querySelector(".st-cm > .k-sbar").classList.contains("is-dirty")), "保存后变干净");
    t.ok((t.mock.state.lastPropsPut || { pairs: [] }).pairs.some(p => p.key === "pvp" && p.value === "false"), "提交了 pvp=false");
    await t.until(() => page.evaluate(() => (document.querySelector(".st-cm > .k-sbar .k-sbar-note") || {}).textContent.includes("已保存")), "换成已保存提示");
    await noOverlap(t, page, ".st-cm > .k-sbar", "保存成功后的保存条");
    await hittable(t, page, ".st-cm > .k-sbar .st-sbar-re", "「立即重启」键");

    // 搜不到任何项：空态排得下
    await page.fill(".st-search .k-field-in", "zzz没有这个配置项");
    await t.until(() => page.evaluate(() => document.querySelector(".st-box").classList.contains("is-none")), "搜索进入空态");
    await noBad(t, page, ".st-cm", "搜索空态");
  },

  "窄屏·常用设置：分组片点一下整页滚到那一组，MOTD 调色板打得开且色格按得到": async t => {
    const page = await openNarrow(t, instUrl(SURV, "settings/common"), { viewport: SMALL, state: { stage4: { active: true } } });
    await page.waitForSelector('.st-f[data-k="motd"]');

    // 点第二个分组片：整页滚到那一组（窄屏里列表不自己滚，走的是 settings-common.js 的 env.isNarrow 分支）
    const g = await page.evaluate(() => document.querySelectorAll(".st-chips .st-chip")[1].dataset.g);
    await page.tap(".st-chips .st-chip >> nth=1");
    await t.until(() => page.evaluate(i => {
      const el = document.querySelector(`.st-g[data-g="${i}"]`);
      if (!el) return false;
      const r = el.getBoundingClientRect();
      return r.top >= 0 && r.top < innerHeight / 2;
    }, g), "整页滚到第二组");
    await noBad(t, page, ".st-cm", "点分组片以后");

    // MOTD 调色板：打得开，色格不小于手指按得到的大小
    await page.tap('.st-f[data-k="motd"] .k-btn-ico');
    await page.waitForSelector("#menus .st-palp");
    await settle(page);
    await noBad(t, page, "#menus .st-palp", "调色板");
    const cell = await page.evaluate(() => {
      const r = document.querySelector("#menus .st-palp .st-pc").getBoundingClientRect();
      return { w: Math.round(r.width), h: Math.round(r.height) };
    });
    t.ok(cell.w >= 30 && cell.h >= 30, `色格至少 30 见方，实际 ${cell.w}×${cell.h}`);
    await page.keyboard.press("Escape");
    await t.until(() => page.evaluate(() => !document.querySelector("#menus .st-palp")), "调色板收起");
  },

  "窄屏·启动与内存：两种手机上排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(MOD, "settings/jvm"), {
        viewport: v,
        state: { stage3: { ramMb: 16384, availMb: 8192 }, stage4: { active: true } },
      });
      await page.waitForSelector(".st-jv .mg-root");
      await page.waitForSelector(".st-build");
      await checkPage(t, page, `启动与内存（${v.width}×${v.height}）`);
    }
  },

  "窄屏·启动与内存：内存快捷预设点得到、Java 下拉打得开可选、加一条参数新行滚进视野": async t => {
    const page = await openNarrow(t, instUrl(MOD, "settings/jvm"), {
      viewport: SMALL,
      state: { stage3: { ramMb: 16384, availMb: 8192 }, stage4: { active: true } },
    });
    await page.waitForSelector(".st-jv .mg-root");
    await page.waitForSelector(".st-build");

    // 内存快捷预设：点「2 GB」，步进文字跟着变，保存条变脏且不叠在一起
    await page.tap('.mg-pre button[data-val="2048"]');
    await t.until(() => page.evaluate(() => document.querySelector(".mg-root .k-step-val").textContent === "2 GB"), "预设生效成 2 GB");
    await t.until(() => page.evaluate(() => document.querySelector(".st-jv > .k-sbar").classList.contains("is-dirty")), "保存条变脏");
    await noOverlap(t, page, ".st-jv > .k-sbar", "保存条");
    await hittable(t, page, '.mg-pre button[data-val="4096"]', "另一颗预设键");
    await settle(page); // 保存条计数和「放弃修改」的淡入走完再量
    await noBad(t, page, ".st-jv", "改了内存以后");

    // Java 下拉：打得开，里面的行排得下；选 Java 21（Forge 1.20.1 会标黄提醒但不阻断）
    await page.tap(".st-java");
    await page.waitForSelector(".st-jmenu .st-jit");
    await settle(page);
    await noBad(t, page, ".st-jmenu", "Java 下拉");
    await page.tap('.st-jit[data-jkey="portable:21"]');
    await t.until(() => page.evaluate(() => !!document.querySelector(".st-jv-hint.is-warn")), "选高版本 Java 出黄色提醒");
    await t.until(() => page.evaluate(() => !document.querySelector(".st-jmenu")), "选完下拉收起");
    await settle(page);
    await noBad(t, page, ".st-jv", "换了 Java 以后");

    // 加一条 JVM 参数：新行出现在列表里且滚进视野（窄屏走 settings-jvm.js 的 env.isNarrow 分支，滚动是平滑的，轮询等它停）
    await page.fill(".st-jadd input", "-XX:+UseStringDeduplication");
    await page.press(".st-jadd input", "Enter");
    await t.until(() => page.evaluate(() => [...document.querySelectorAll(".st-jr .st-jt")].some(e => e.textContent === "-XX:+UseStringDeduplication")), "参数加进列表");
    await t.until(() => page.evaluate(() => {
      const el = [...document.querySelectorAll(".st-jr")].find(r => r.textContent.includes("UseStringDeduplication"));
      if (!el) return false;
      const r = el.getBoundingClientRect();
      return r.top >= 0 && r.bottom <= innerHeight;
    }), "新加的参数行滚进视野里了");
    await settle(page);
    await noBad(t, page, ".st-jv", "加了参数以后");
  },

  "窄屏·启动与内存：参数一条没有时空态排得下": async t => {
    const page = await openNarrow(t, instUrl(MOD, "settings/jvm"), {
      viewport: SMALL,
      state: { stage3: { ramMb: 16384, availMb: 8192 }, stage4: { active: true }, inst: { name: MOD, extraJvm: [] } },
    });
    await page.waitForSelector(".st-jlw.is-none");
    await noBad(t, page, ".st-jv", "参数空态");
  },

  "窄屏·全部配置：两种手机上排得下": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(SURV, "settings/raw"), { viewport: v, state: { stage4: { active: true } } });
      await page.waitForSelector(".rw-row");
      await checkPage(t, page, `全部配置（${v.width}×${v.height}）`);
    }
  },

  "窄屏·全部配置：搜一项、改它的值，保存条与保存走得通；配置文件还没生成时排得下": async t => {
    const page = await openNarrow(t, instUrl(SURV, "settings/raw"), { viewport: SMALL, state: { stage4: { active: true } } });
    await page.waitForSelector(".rw-row");

    // 搜一项
    await page.fill(".rw-search .k-field-in", "max-players");
    await t.until(() => page.evaluate(() => document.querySelector(".rw-c").textContent === "找到 1 项"), "搜索找到 1 项");
    await noBad(t, page, ".rw", "搜索以后");

    // 改它的值：行折成两行，输入框铺满一行
    await page.fill('.rw-row[data-k="max-players"] input.rw-v', "30");
    await t.until(() => page.evaluate(() => document.querySelector(".rw > .k-sbar").classList.contains("is-dirty")), "保存条变脏");
    t.ok((await page.textContent(".rw > .k-sbar .k-sbar-count")).includes("1 项修改未保存"), "计数显示「1 项修改未保存」");
    await noOverlap(t, page, ".rw > .k-sbar", "保存条");
    await hittable(t, page, ".rw > .k-sbar .k-sbar-save", "保存键");
    const twoLines = await page.evaluate(() => {
      const row = document.querySelector('.rw-row[data-k="max-players"]');
      const k = row.querySelector(".rw-k").getBoundingClientRect();
      const v = row.querySelector("input.rw-v").getBoundingClientRect();
      return v.top >= k.bottom - 1 && v.width > k.width;
    });
    t.ok(twoLines, "行折成两行：键名在上，输入框在下铺满");

    // 保存成功
    await page.tap(".rw > .k-sbar .k-sbar-save");
    await t.until(() => page.evaluate(() => !document.querySelector(".rw > .k-sbar").classList.contains("is-dirty")), "保存后变干净");
    t.ok((t.mock.state.lastPropsPut || { pairs: [] }).pairs.some(p => p.key === "max-players" && p.value === "30"), "提交了 max-players=30");

    // 配置文件还没生成（一对键都没有）：空态排得下
    const empty = await openNarrow(t, instUrl(SURV, "settings/raw"), {
      viewport: SMALL,
      state: { stage4: { active: true, props: { [SURV]: [] } } },
    });
    await empty.waitForSelector(".rw-empty");
    await noBad(t, empty, ".rw", "配置尚未生成");
  },

  "窄屏·代理配置：两种手机上排得下；换到转发密钥是整份替换框，打字后保存条出现且不叠在一起": async t => {
    for (const v of PHONES) {
      const page = await openNarrow(t, instUrl(PROXY, "settings/proxy"), { viewport: v });
      await page.waitForSelector(".px-edw .px-ed");
      await checkPage(t, page, `代理配置（${v.width}×${v.height}）`);
    }

    const page = await openNarrow(t, instUrl(PROXY, "settings/proxy"), { viewport: SMALL });
    await page.waitForSelector(".px-edw .px-ed");

    // 文件那一排横着滑：点「forwarding.secret」换成整份替换框（远程看不到原值）
    await page.tap('.px-files .st-chip[data-px="forwarding.secret"]');
    await page.waitForSelector(".px-new");
    await noBad(t, page, ".px", "转发密钥替换框");

    // 打字后保存条出现「1 项修改未保存」，条里不叠在一起，保存键点得到
    await page.fill(".px-new", "new-secret-from-phone");
    await t.until(() => page.evaluate(() => document.querySelector(".px > .k-sbar").classList.contains("is-dirty")), "保存条变脏");
    t.ok((await page.textContent(".px > .k-sbar .k-sbar-count")).includes("1 项修改未保存"), "计数显示「1 项修改未保存」");
    await noOverlap(t, page, ".px > .k-sbar", "保存条");
    await sbarAboveDock(t, page, ".px > .k-sbar", "保存条吸在底部胶囊上面");
    await hittable(t, page, ".px > .k-sbar .k-sbar-save", "保存键");
    await settle(page); // 计数和「放弃修改」的淡入走完再量
    await noBad(t, page, ".px", "打了字以后");
  },

  "窄屏·内存条：长按看说明、竖着划过都不改数值；点一下、横着拖才改": async t => {
    const page = await openNarrow(t, instUrl(SURV, "settings/jvm"), { state: { stage4: { active: true } } });
    await page.waitForSelector(".mg-bar .mg-cell");
    const bar = page.locator(".mg-bar");
    const now = () => bar.getAttribute("aria-valuenow");
    const tip = () => page.evaluate(() => document.querySelector("#tips .k-tip.is-on")?.textContent || "");
    const at = async f => { const b = await bar.boundingBox(); return { x: b.x + b.width * f, y: b.y + b.height / 2 }; };
    const was = await now();
    await touch(t, page, await at(0.9), { hold: 700 });
    t.ok((await tip()) !== "", "长按弹出说明");
    t.eq(await now(), was, "长按不改数值");
    // 松手后页面还会惯性滚动，内存条可能滑到固定标签栏下面。等实际滚完再定位下一次触摸。
    await bar.evaluate(el => {
      const pg = el.closest(".pg"), start = pg.scrollTop;
      pg.addEventListener("scrollend", () => { window.__memScrolled = pg.scrollTop > start; }, { once: true });
    });
    const p = await at(0.9);
    await touch(t, page, p, { path: [8, 20, 40, 70].map(d => ({ x: p.x, y: p.y - d })) });
    await page.waitForFunction(() => window.__memScrolled);
    t.eq(await now(), was, "竖着划过去是滚页面，不改数值");
    await bar.evaluate(el => el.scrollIntoView({ block: "center", behavior: "instant" }));
    const b = await bar.boundingBox();
    await bar.tap({ position: { x: b.width * 0.62, y: b.height / 2 } });
    const tapped = await now();
    t.ok(tapped !== was, `点一下改到点的地方：${was} → ${tapped}`);
    const r = await at(0.62), to = await at(0.7);
    await touch(t, page, r, { path: [0.3, 0.6, 1].map(k => ({ x: r.x + (to.x - r.x) * k, y: r.y })) });
    t.ok(Number(await now()) > Number(tapped), `横着拖跟着手指走：${tapped} → ${await now()}`);
  },
};
