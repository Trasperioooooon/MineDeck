// 故障记录和「分享故障报告」：控制台横幅、预览弹窗、「···」里的列表、AI 助手对话末尾的入口。
// 最要紧的一条是「屏幕上的就是发出去的」：改过的字、去掉的段、后端又隐去的名字，提交上去的都要和看到的一样。
"use strict";
const { trackResize, observed } = require("./observe-resize");
const { openNarrow } = require("./narrow");

const INST = "生存服 · 朋友";
const url = (tab = "console") => `#/inst/${encodeURIComponent(INST)}/${tab}`;
const DLG = "#dialogs .k-dlg.csr-dlg";
const BAN = ".in-dg[data-case]";
const NO_DIAG = { [INST]: { findings: [], crashed: false, lines: 5 } };

/** 摆一台服务器的故障记录，打开它的控制台。 */
async function open(t, cases, { list = [{}], diag = NO_DIAG, ...o } = {}) {
  await t.state({ stage4: { active: true, diag }, cases: { list: { [INST]: list }, ...cases } });
  return t.open(url(), o);
}
const S = t => t.mock.state.cases;
const calls = (t, act) => S(t).calls.filter(c => c.act === act);

async function openShare(t, page) {
  await page.click(`${BAN} .in-dga`);
  await page.waitForSelector(`${DLG} [data-sec="mods"]`);
}
const btn = (page, key) => page.locator(`${DLG} [data-key="${key}"]`);
const note = page => page.locator(`${DLG} .csr-note`).textContent();

async function openList(page) {
  await page.click('.in-tools .in-rb[aria-label="更多操作"]');
  await page.click('#menus .k-menu-it:has-text("故障记录…")');
  await page.waitForSelector(DLG);
}

module.exports = {
  "报告正文收尾：折叠立即释放，其他展开的段保留，关闭时全部释放": async t => {
    const page = await open(t, {}, { setup: trackResize });
    await openShare(t, page);
    const toggle = id => page.click(`${DLG} [data-sec="${id}"] .csr-x`);
    await toggle("env");
    for (let i = 0; i < 3; i++) {
      await toggle("log");
      t.eq(await observed(page, ".csr-pre"), 2, "两段展开");
      await toggle("log");
      t.eq(await observed(page, ".csr-pre"), 1, "只保留仍展开的环境段");
    }
    await page.click(`${DLG} [aria-label="关闭"]`);
    await page.waitForSelector(DLG, { state: "detached" });
    t.eq(await observed(page, ".csr-list, .csr-pre"), 0, "弹窗内外列表全部释放");
  },

  "修好以后控制台出横幅，逐段预览，去掉的段不发，提交后横幅收起、列表里写已提交": async t => {
    const page = await open(t, {}, { list: [{ fix: "装上 Flywheel" }] });
    await page.waitForSelector(BAN);
    t.eq(await page.locator(`${BAN} b`).textContent(), "故障已解决", "横幅标题");
    t.ok((await page.locator(BAN).textContent()).includes("缺少前置模组，装上 Flywheel"), "横幅写明是什么问题、怎么修的");
    await openShare(t, page);
    t.eq(await page.$$eval(`${DLG} .csr-x b`, els => els.map(e => e.textContent)), ["故障", "原因", "解决办法", "改动内容", "环境", "关键日志", "模组清单"], "各段的先后");
    t.eq(await note(page), "提交后仅 MineDeck 作者可见", "写明谁能看见");
    t.ok((await page.locator(`${DLG} [data-sec="cause"] .csr-sum`).textContent()) === "未填写", "没写的原因写「未填写」");

    // 「故障」一段关不掉；展开看原文
    await page.click(`${DLG} [data-sec="problem"] .k-sw`, { force: true });
    t.eq(await page.getAttribute(`${DLG} [data-sec="problem"] .k-sw`, "aria-checked"), "true", "故障一段必须包含");
    await page.click(`${DLG} [data-sec="log"] .csr-x`);
    t.ok((await page.locator(`${DLG} [data-sec="log"] pre`).textContent()).includes("Mod ID: 'flywheel'"), "展开是要发出去的原文");
    await page.click(`${DLG} [data-sec="mods"] .k-sw`);
    await page.click(`${DLG} [data-sec="env"] .k-sw`);
    await page.click(`${DLG} [data-sec="cause"] .csr-x`);
    await page.fill(`${DLG} [data-sec="cause"] textarea`, "Create 需要单独安装 Flywheel");
    t.eq(await page.locator(`${DLG} [data-sec="cause"] .csr-sum`).textContent(), "Create 需要单独安装 Flywheel", "改字时那一行跟着变");

    await btn(page, "send").click();
    await page.waitForSelector(`${DLG} .csr-ok`);
    t.eq(S(t).sent.length, 1, "提交了一份");
    const text = S(t).sent[0].text;
    t.ok(text.includes("Create 需要单独安装 Flywheel") && text.includes("关键日志"), "改过的字发出去了");
    t.ok(!text.includes("模组清单") && !text.includes("环境"), "去掉的段没有发");
    await page.click(`${DLG} .k-dlg-acts .k-btn`);
    await t.until(async () => (await page.locator(BAN).count()) === 0, "提交以后横幅收起");
    await openList(page);
    await t.until(async () => (await page.locator(`${DLG} .csr-m span`).textContent()) === "装上 Flywheel · 已提交", "列表里写已提交");
  },

  "打开弹窗直接按回车：不提交，弹窗还在，用键盘照样走得到「提交」（故障报告、反馈问题都一样）": async t => {
    const page = await open(t, { names: [] });
    const enterDoesNothing = async what => {
      await t.until(async () => (await btn(page, "send").getAttribute("aria-disabled")) !== "true", what + "：读出来以后「提交」点得了");
      for (let i = 0; i < 3; i++) await page.keyboard.press("Enter");
      await page.waitForTimeout(300);
      t.eq([calls(t, "submit").length, S(t).sent.length], [0, 0], what + "：直接按回车没有提交");
      t.eq(await note(page), "提交后仅 MineDeck 作者可见", what + "：弹窗原样开着");
      t.eq(await page.evaluate(() => getComputedStyle(document.activeElement).outlineStyle), "none", what + "：弹窗外面不画一圈焦点框");
    };
    // 整个用键盘：横幅上的键按回车打开，手快又按了几下
    await page.waitForSelector(BAN);
    await page.focus(`${BAN} .in-dga`);
    await page.keyboard.press("Enter");
    await page.waitForSelector(`${DLG} [data-sec="mods"]`);
    await enterDoesNothing("故障报告");
    await page.keyboard.press("Shift+Tab");
    t.ok(await btn(page, "send").evaluate(el => el === document.activeElement), "Tab 走得到「提交」");
    await page.keyboard.press("Enter");
    await page.waitForSelector(`${DLG} .csr-ok`);
    t.eq(S(t).sent.length, 1, "自己走到「提交」上按回车才发");
    await page.keyboard.press("Enter"); // 提交成功后焦点在「完成」上
    await t.until(async () => (await page.locator(DLG).count()) === 0, "按「完成」关掉");

    // 写到一半的反馈再打开：光标不在框里，同样不能一按回车就发
    await page.evaluate(() => { location.hash = "#/settings/about"; });
    await page.click(".sab-gtf button");
    await page.waitForSelector(`${DLG} [data-sec="env"]`);
    await page.fill(`${DLG} [data-sec="problem"] textarea`, "点按钮没反应");
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator(".sab-gtf button").textContent()) === "反馈问题（1）", "草稿留着");
    await page.waitForSelector(DLG, { state: "detached" }); // 退场时旧框还在，里面也有一颗「提交」
    S(t).calls.length = 0;
    S(t).sent.length = 0;
    await page.click(".sab-gtf button");
    await page.locator(`${DLG} [aria-label="查看并提交"]`).click();
    await page.waitForSelector(`${DLG} [data-sec="env"]`);
    await enterDoesNothing("反馈问题");
  },

  "写进去的名字被后端隐去：先停下来给人看，再点才发": async t => {
    const page = await open(t, { names: ["小明"] });
    await openShare(t, page);
    await page.click(`${DLG} [data-sec="fix"] .csr-x`);
    await page.fill(`${DLG} [data-sec="fix"] textarea`, "让小明装上 Flywheel");
    await btn(page, "send").click();
    await t.until(async () => (await note(page)) === "内容已更新，请确认后再次提交", "提示内容变了");
    t.eq(await page.inputValue(`${DLG} [data-sec="fix"] textarea`), "让<玩家>装上 Flywheel", "屏幕上换成隐去以后的");
    t.eq(await page.locator(`${DLG} .csr-mk`).textContent(), "已隐去 1 处个人信息", "右上角的处数");
    t.eq(S(t).sent.length, 0, "这一下没有发");
    await btn(page, "send").click();
    await page.waitForSelector(`${DLG} .csr-ok`);
    t.ok(S(t).sent[0].text.includes("让<玩家>装上 Flywheel"), "发出去的和屏幕上的一样");
  },

  "看着的时候内容变了（又认出一个名字）：不发，换成新的让人再看": async t => {
    const page = await open(t, {}, { list: [{ logExtra: "Kicked 小红" }] });
    await openShare(t, page);
    await page.click(`${DLG} [data-sec="log"] .csr-x`);
    S(t).names = ["小红"];
    await btn(page, "send").click();
    await t.until(async () => (await page.locator(`${DLG} [data-sec="log"] pre`).textContent()).includes("Kicked <玩家>"), "展开着的那一段换成新的");
    t.eq(S(t).sent.length, 0, "没有发");
  },

  "连点两下只发一次；提交途中 Esc 不关；失败停在原处，写明原因，能再试": async t => {
    t.allowErrors = true;
    const page = await open(t, { delay: 300, submitFail: { code: 502, msg: "官网暂时连不上" } });
    await openShare(t, page);
    await btn(page, "send").dblclick();
    await page.keyboard.press("Escape");
    t.ok(await page.locator(DLG).count() === 1, "途中 Esc 不关");
    t.eq(await btn(page, "send").textContent(), "正在提交…", "键上写明正在提交");
    await t.until(async () => (await note(page)) === "提交失败，可稍后重试或复制报告", "失败写在原处");
    t.eq(calls(t, "submit").length, 1, "只发了一次");
    t.eq(await page.getAttribute(`${DLG} .csr-note`, "data-tip"), "官网暂时连不上", "悬停看原因");
    t.eq(await btn(page, "send").textContent(), "提交", "键恢复");
    S(t).submitFail = null;
    await btn(page, "send").click();
    await page.waitForSelector(`${DLG} .csr-ok`);
    t.eq(S(t).sent.length, 1, "再试成功");
  },

  "复制报告：复制的是去掉以后的全文": async t => {
    const page = await open(t, {}, { setup: ctx => ctx.addInitScript(() => { window.__clip = []; Object.defineProperty(navigator, "clipboard", { value: { writeText: async s => { window.__clip.push(s); } } }); }) });
    await openShare(t, page);
    await page.click(`${DLG} [data-sec="log"] .k-sw`);
    await btn(page, "copy").click();
    await t.until(async () => (await btn(page, "copy").textContent()) === "已复制", "键上写已复制");
    const s = await page.evaluate(() => window.__clip[0]);
    t.ok(s.startsWith("### 故障") && !s.includes("关键日志"), "复制的内容");
    t.eq(calls(t, "submit").length, 0, "复制不等于提交");
  },

  "开服很久才出的故障：横幅让人确认，点了变成可以分享；收起以后不再出，记录还在": async t => {
    const page = await open(t, {}, { list: [{ state: "open", confirm: true, title: "内存不够", change: "最大内存从 4096 MB 改成 6144 MB" }] });
    await page.waitForSelector(`${BAN}.is-warn`);
    t.eq(await page.locator(`${BAN} b`).textContent(), "上次异常退出：内存不够", "黄色横幅");
    await page.click(`${BAN} .in-dga`);
    await page.waitForSelector(`${BAN}.is-ok`);
    t.eq(await page.locator(`${BAN} .in-dga`).textContent(), "查看并分享报告", "确认以后能分享");
    await page.click(`${BAN} .in-dgx`);
    await t.until(async () => (await page.locator(BAN).count()) === 0, "收起");
    await openList(page);
    await page.waitForSelector(`${DLG} .csr-it`);
    t.eq(await page.locator(`${DLG} .csr-m b`).textContent(), "内存不够", "记录还在");
  },

  "还有报错时先出报错横幅；修好的、没改动的、提交过的各出不出": async t => {
    let page = await open(t, {}, { diag: { [INST]: { findings: [{ rule: "mixin", title: "Mixin 冲突", severity: "error" }], crashed: true, lines: 5 } } });
    await page.waitForSelector(".in-dg:not([data-case])");
    t.eq(await page.locator(BAN).count(), 0, "报错横幅占着时不出");
    await page.click(".in-dg:not([data-case]) .in-dgx");
    await page.waitForSelector(BAN);
    for (const [why, c] of Object.entries({ "提交过的": { submitted: true }, "收起过的": { hidden: true }, "修好超过一天的": { fixedAt: new Date(Date.now() - 25 * 36e5).toISOString() }, "还没修好的": { state: "open", change: "" } })) {
      page = await open(t, {}, { list: [c] });
      await page.waitForSelector(".in-out .in-ln");
      await t.until(() => S(t).list[INST], "摆好了");
      await new Promise(r => setTimeout(r, 200));
      t.eq(await page.locator(BAN).count(), 0, `${why}不出横幅`);
    }
  },

  "服务器开着、故障还没定下来：隔一会儿自己看一眼，修好了横幅自己出来": async t => {
    const page = await open(t, {}, { list: [{ state: "open", change: "新增 flywheel" }], setup: ctx => ctx.clock.install() });
    await page.waitForSelector(".in-term");
    await t.until(async () => { await page.clock.runFor(200); return (await page.locator(".in-out .in-ln").count()) > 0; }, "控制台有内容");
    t.eq(await page.locator(BAN).count(), 0, "还没好");
    Object.assign(S(t).list[INST][0], { state: "fixed", fixedAt: await page.evaluate(() => new Date().toISOString()) });
    await t.until(async () => { await page.clock.runFor(5000); return (await page.locator(BAN).count()) === 1; }, "修好以后自己出来");
  },

  "故障记录：空着、撤回、标记已解决、删除；删提交过的要先确认": async t => {
    const page = await open(t, {}, { list: [] });
    await page.waitForSelector(".in-head");
    await openList(page);
    await page.waitForSelector(`${DLG} .csr-none`);
    t.eq(await page.locator(`${DLG} .csr-none`).textContent(), "暂无故障记录", "空着");
    await page.keyboard.press("Escape");

    await t.state({ cases: { list: { [INST]: [{ title: "甲", submitted: true }, { title: "乙", state: "open", confirm: true, change: "改了内存" }, { title: "丙" }] } } });
    await openList(page);
    await page.waitForSelector(`${DLG} .csr-it`);
    const row = n => page.locator(`${DLG} .csr-it:has(b:text-is("${n}"))`);
    t.eq(await row("乙").locator(".csr-m span").textContent(), "改了内存，等待确认", "等人确认的写明");
    await row("甲").locator('[aria-label="撤回提交"]').click();
    await row("甲").locator('[aria-label="查看并分享报告"]').waitFor();
    await row("乙").locator('[aria-label="标记为已解决"]').click();
    await row("乙").locator('[aria-label="查看并分享报告"]').waitFor();
    await row("丙").locator('[aria-label="删除"]').click();
    await t.until(async () => (await row("丙").count()) === 0, "没提交过的直接删");

    // 从列表里分享：叠一层弹窗，交完回到列表、那一行变了
    await row("甲").locator('[aria-label="查看并分享报告"]').click();
    await page.waitForSelector(`${DLG} [data-sec="mods"]`);
    await btn(page, "send").click();
    await page.click(`${DLG}.is-sent .k-dlg-acts .k-btn`);
    await row("甲").locator('[aria-label="撤回提交"]').waitFor();
    await row("甲").locator('[aria-label="删除"]').click();
    await page.waitForSelector("#dialogs .k-dlg:not(.csr-dlg)");
    await page.click('#dialogs .k-dlg:not(.csr-dlg) [data-key="cancel"]');
    t.eq(await row("甲").count(), 1, "取消就不删");
    await t.until(async () => (await page.locator("#dialogs .k-dlg:not(.csr-dlg)").count()) === 0, "确认框关掉");
    await row("甲").locator('[aria-label="删除"]').click();
    await page.click('#dialogs .k-dlg:not(.csr-dlg) [data-key="ok"]');
    await t.until(async () => (await row("甲").count()) === 0, "确认以后删掉");
  },

  "读不出报告：写明并能重试；请求途中换页不报错": async t => {
    t.allowErrors = true;
    const page = await open(t, {});
    await page.waitForSelector(BAN);
    const keep = S(t).list[INST];
    S(t).list[INST] = [];
    await page.click(`${BAN} .in-dga`);
    await page.waitForSelector(`${DLG} .k-state, ${DLG} [class*="k-err"], ${DLG} button:has-text("重试")`);
    S(t).list[INST] = keep;
    await page.click(`${DLG} button:has-text("重试")`);
    await page.waitForSelector(`${DLG} [data-sec="mods"]`);
    S(t).delay = 400;
    await btn(page, "send").click();
    await page.evaluate(() => { location.hash = "#/"; });
    await t.until(async () => (await page.locator(DLG).count()) === 0, "换页以后弹窗收掉");
  },

  "已经隐去过的字又改回真名：框里要换回隐去以后的，不能只有发出去的是对的": async t => {
    const page = await open(t, { names: ["小明"] }, { list: [{ cause: "<玩家>进服时崩溃" }] });
    await openShare(t, page);
    await page.click(`${DLG} [data-sec="cause"] .csr-x`);
    await page.fill(`${DLG} [data-sec="cause"] textarea`, "小明进服时崩溃");
    await btn(page, "send").click();
    await t.until(async () => (await note(page)) === "内容已更新，请确认后再次提交", "停下来");
    t.eq(await page.inputValue(`${DLG} [data-sec="cause"] textarea`), "<玩家>进服时崩溃", "框里换成隐去以后的");
  },

  "离开页面：弹窗跟着关，写过的字存下": async t => {
    const page = await open(t, {});
    await openShare(t, page);
    await page.click(`${DLG} [data-sec="cause"] .csr-x`);
    await page.fill(`${DLG} [data-sec="cause"] textarea`, "写了一半");
    await page.evaluate(() => { location.hash = "#/settings/about"; });
    await t.until(async () => (await page.locator(DLG).count()) === 0, "分享弹窗关了");
    await t.until(() => S(t).list[INST][0].cause === "写了一半", "字存下了");
    // 旧页先关闭弹窗，再淡出。等设置页真正挂上再返回，避免读到仍留在 DOM 里的旧横幅。
    await page.waitForSelector("#pages > .pg:not([inert]) .st-page");
    // 列表上面叠着分享弹窗，两层一起关
    await page.evaluate(h => { location.hash = h; }, url());
    await page.waitForSelector("#pages > .pg:not([inert]) " + BAN);
    await openList(page);
    await page.click(`${DLG} [aria-label="查看并分享报告"]`);
    await page.waitForSelector(`${DLG} [data-sec="mods"]`);
    await page.evaluate(() => { location.hash = "#/settings/about"; });
    await t.until(async () => (await page.locator(DLG).count()) === 0, "两层都关了");
  },

  "提交后没等到回应：写明未确认，能撤回；撤回途中别的行做完，这一行仍锁着": async t => {
    t.allowErrors = true;
    const page = await open(t, { submitFail: { code: 500, msg: "没有收到官网的回应，结果未确认", unsure: true } }, { list: [{ fix: "装上 Flywheel" }, { state: "open", title: "内存不够", change: "" }] });
    await openShare(t, page);
    await btn(page, "send").click();
    await t.until(async () => (await note(page)).startsWith("提交失败"), "写明没成功");
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator(BAN).count()) === 0, "横幅收起");
    await openList(page);
    const row = n => page.locator(`${DLG} .csr-it`).nth(n);
    await row(0).waitFor();
    t.eq(await row(0).locator(".csr-m span").textContent(), "装上 Flywheel · 提交结果未确认", "写明未确认");
    await t.state({ cases: { delay: 1500, delayOn: "withdraw" } });
    await row(0).locator('[aria-label="撤回提交"]').click();
    await row(1).locator('[aria-label="标记为已解决"]').click();
    await row(1).locator('[aria-label="查看并分享报告"]').waitFor();
    t.ok(await row(0).evaluate(el => el.inert), "整列重画以后仍锁着");
    await row(0).locator('[aria-label="查看并分享报告"]').waitFor();
    t.ok(!(await row(0).evaluate(el => el.inert)), "做完放开");
    t.eq(calls(t, "withdraw").length, 1, "只撤回一次");
    await page.waitForSelector(BAN); // 横幅不用重新进页面就出来
  },

  "AI 助手：这个会话里修好的，对话末尾出一行，分享完收起；不是这台、不是这次的不出": async t => {
    await t.state({ stage4: { active: true, diag: NO_DIAG }, ai: { preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-x" }, cases: { list: { [INST]: [{ fixedAt: new Date(Date.now() - 864e5).toISOString(), opened: new Date(Date.now() - 9e7).toISOString() }] } } });
    const page = await t.open("#/");
    await page.waitForSelector("#assistant-root", { state: "attached" });
    await page.click('[data-dock="ai"]');
    await page.waitForSelector(".as-ta");
    await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话连上");
    const s = t.mock.state.asst.sessions[0];
    const push = async () => {
      const r = await fetch(t.url(`/api/assistant/sessions/${s.id}`), { headers: { "X-Token": "mock" } });
      const session = { ...(await r.json()).data, inst: INST, busy: false, items: [{ id: "u1", kind: "user", text: "启动不了" }, { id: "a1", kind: "assistant", text: "已装上 Flywheel，服务器已启动。" }] };
      for (const x of s.subs) x.write(`data: ${JSON.stringify({ type: "session", session })}\n\n`);
    };
    await push();
    await page.waitForSelector('.as-msgs [data-item="a1"]');
    await new Promise(r => setTimeout(r, 200));
    t.eq(await page.locator(".csr-as").count(), 0, "昨天修好的不在这次对话里出");
    S(t).list[INST].unshift({ ...S(t).list[INST][0], id: "c_00000000000f", fixedAt: new Date(Date.now() + 1000).toISOString() });
    await push();
    await page.waitForSelector(".csr-as");
    t.ok(await page.evaluate(() => document.querySelector(".as-msgs").lastElementChild.classList.contains("csr-as")), "排在最后");
    for (const x of s.subs) x.write(`data: ${JSON.stringify({ type: "item", item: { id: "u2", kind: "user", text: "谢谢" } })}\n\n`);
    await page.waitForSelector('.as-msgs [data-item="u2"]');
    t.ok(await page.evaluate(() => document.querySelector(".as-msgs").lastElementChild.classList.contains("csr-as")), "来了新消息仍排在最后");
    await page.click(".csr-as button");
    await page.waitForSelector(`${DLG} [data-sec="mods"]`);
    await btn(page, "send").click();
    await page.click(`${DLG}.is-sent .k-dlg-acts .k-btn`);
    await t.until(async () => (await page.locator(".csr-as").count()) === 0, "分享完收起");
  },

  "反馈问题：没有草稿时直接填；问题空着不能提交；没提交就关掉的字留着；提交过的能撤回": async t => {
    await t.state({ cases: { names: ["小明"] } });
    const page = await t.open("#/settings/about");
    const fb = page.locator(".sab-gtf button");
    await fb.click();
    await page.waitForSelector(`${DLG} [data-sec="env"]`);
    t.eq(await page.locator(`${DLG} .k-dlg-title`).textContent(), "反馈问题", "标题");
    t.eq(await page.locator(`${DLG} textarea`).count(), 3, "能填的三段都展开");
    t.ok(await page.evaluate(sel => document.activeElement === document.querySelector(sel), `${DLG} [data-sec="problem"] textarea`), "光标在「问题」里");
    await btn(page, "send").click();
    await t.until(async () => (await note(page)) === "请先填写问题", "空着时拦下");
    t.eq(calls(t, "submit").length, 0, "没有发请求");
    await page.fill(`${DLG} [data-sec="problem"] textarea`, "小明点按钮没反应");
    await btn(page, "send").click();
    await t.until(async () => (await note(page)) === "内容已更新，请确认后再次提交", "隐去名字以后先停下来");
    await page.keyboard.press("Escape");
    await t.until(async () => (await fb.textContent()) === "反馈问题（1）", "关掉以后草稿留着，键上写有几份");
    await page.waitForSelector(DLG, { state: "detached" }); // 退场时旧框还在，里面也有一颗「提交」

    await fb.click();
    await page.waitForSelector(`${DLG} .csr-it`);
    t.eq(await page.locator(`${DLG} .csr-m span`).textContent(), "尚未提交", "先列出来");
    await page.locator(`${DLG} [aria-label="查看并提交"]`).click();
    await page.waitForSelector(`${DLG} [data-sec="env"]`);
    await btn(page, "send").click();
    await page.waitForSelector(`${DLG} .csr-ok`);
    t.eq(await page.locator(`${DLG} .csr-ok b`).textContent(), "反馈已提交", "提交成功");
    t.ok(S(t).sent[0].text.startsWith("### 问题") && S(t).sent[0].text.includes("<玩家>点按钮没反应"), "发出去的内容");
    await page.click(`${DLG}.is-sent .k-dlg-acts .k-btn`);
    await page.locator(`${DLG} [aria-label="撤回提交"]`).click();
    await page.locator(`${DLG} [aria-label="查看并提交"]`).waitFor();
    t.eq(S(t).sent.length, 0, "撤回了");
    // 列表里新建一份：叠在上面，空着关掉不留下
    await page.click(`${DLG} button:has-text("新建反馈")`);
    await page.waitForSelector(`${DLG} [data-sec="env"]`);
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator(DLG).count()) === 1, "只关上面那层");
    t.eq(await page.locator(`${DLG} .csr-it`).count(), 1, "空的不列");
  },

  "反馈问题：只写了步骤就关掉也找得回；新建连点只开一层；请求途中换页不报错": async t => {
    await t.state({ cases: { bugs: [{ steps: "先点还原" }] } });
    const page = await t.open("#/settings/about");
    await page.click(".sab-gtf button");
    await page.waitForSelector(`${DLG} .csr-it`);
    t.eq(await page.locator(`${DLG} .csr-m b`).textContent(), "未填写问题", "列得出来");
    await t.state({ cases: { delay: 300, delayOn: "feedback" } });
    await page.evaluate(() => { const b = [...document.querySelectorAll(".csr-dlg button")].find(x => x.textContent === "新建反馈"); b.click(); b.click(); });
    await page.waitForSelector(`${DLG} [data-sec="env"]`);
    await new Promise(r => setTimeout(r, 500));
    t.eq(await page.locator(DLG).count(), 2, "列表上面只叠一层");
    await page.fill(`${DLG} [data-sec="problem"] textarea`, "第二条");
    await page.keyboard.press("Escape");
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator(".sab-gtf button").textContent()) === "反馈问题（2）", "连按两下 Esc，份数也对");
    await page.click(".sab-gtf button");
    await page.waitForSelector(`${DLG} .csr-it`);
    await page.click(`${DLG} button:has-text("新建反馈")`);
    await page.evaluate(() => { location.hash = "#/"; });
    await t.until(async () => (await page.locator(DLG).count()) === 0, "都关了");
    await new Promise(r => setTimeout(r, 500));
    t.eq(await page.locator("#toasts > *").count(), 0, "换页不当成失败");
  },

  "点了提交就换页：后台没提交成，要说一声": async t => {
    t.allowErrors = true;
    const page = await open(t, { submitFail: { code: 500, msg: "连不上官网" }, delay: 300 });
    await openShare(t, page);
    await btn(page, "send").click();
    await page.evaluate(() => { location.hash = "#/settings/about"; });
    await t.until(async () => (await page.locator("body").innerText()).includes("未能提交故障报告"), "有提示");
  },

  "反馈问题：外部 AI 写的在关于页看得到是谁写的；助手写的在那个会话末尾出一行": async t => {
    await t.state({ ai: { preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-v4-flash", key: "sk-x" }, cases: { bugs: [{ problem: "说法不对", by: "Cursor" }] } });
    const page = await t.open("#/settings/about");
    await t.until(async () => (await page.locator(".sab-gtf button").textContent()) === "反馈问题（1）", "有一份没提交");
    await page.click(".sab-gtf button");
    await page.waitForSelector(`${DLG} .csr-it`);
    t.eq(await page.locator(`${DLG} .csr-m span`).textContent(), "尚未提交 · 由 Cursor 记录", "写明是谁写的");
    await page.keyboard.press("Escape");
    await page.click('[data-dock="ai"]');
    await page.waitForSelector(".as-ta");
    await t.until(() => t.mock.state.asst.sessions[0]?.subs.size > 0, "会话连上");
    await new Promise(r => setTimeout(r, 200));
    t.eq(await page.locator(".csr-as").count(), 0, "别处写的不在这个会话里出");
    const s = t.mock.state.asst.sessions[0];
    S(t).bugs.unshift({ ...S(t).bugs[0], id: "c_00000000000e", by: "", session: s.id, problem: "Java 换了不生效" });
    const session = { ...(await (await fetch(t.url(`/api/assistant/sessions/${s.id}`), { headers: { "X-Token": "mock" } })).json()).data, busy: false, items: [{ id: "a1", kind: "assistant", text: "这是 MineDeck 的问题。" }] };
    for (const x of s.subs) x.write(`data: ${JSON.stringify({ type: "session", session })}\n\n`);
    await page.waitForSelector(".csr-as.is-plain");
    t.ok((await page.locator(".csr-as").textContent()).includes("记录了 MineDeck 的一处问题"), "末尾一行");
    await page.click(".csr-as button");
    await page.waitForSelector(`${DLG} [data-sec="env"]`);
    await btn(page, "send").click();
    await page.click(`${DLG}.is-sent .k-dlg-acts .k-btn`);
    await t.until(async () => (await page.locator(".csr-as").count()) === 0, "提交以后收起");
  },

  "窄屏：弹窗不横着溢出，键点得到": async t => {
    await t.state({ stage4: { active: true, diag: NO_DIAG }, cases: { list: { [INST]: [{ fix: "很长的解决办法".repeat(12) }] } } });
    const page = await openNarrow(t, url());
    await page.waitForSelector(BAN);
    await openShare(t, page);
    await page.click(`${DLG} [data-sec="log"] .csr-x`);
    const r = await page.evaluate(sel => {
      const d = document.querySelector(sel), b = d.getBoundingClientRect();
      return { over: d.scrollWidth - d.clientWidth, left: b.left, right: innerWidth - b.right, send: d.querySelector('[data-key="send"]').getBoundingClientRect().height };
    }, DLG);
    t.ok(r.over <= 0 && r.left >= 0 && r.right >= 0, "没有横着溢出：" + JSON.stringify(r));
    await btn(page, "send").click();
    await page.waitForSelector(`${DLG} .csr-ok`);
  },
};
