// 保存条：点了「保存」、请求还没回来时这一页又改了。发出去的只能是点保存那一刻的值；途中改的留在页面上、仍算没保存，
// 不能被回来的结果盖掉，也不能被当成已经存上。2026-12 从旧界面的用例挪过来（那边是 Codex 复审 beta.3 查出来的），
// 挪的时候发现定时任务和 JVM 参数两页在新界面里又犯了同样的毛病，一起修了。
"use strict";
const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const SURV = "生存服 · 朋友", PACK = "机械动力整合包";

/* 把匹配 glob 的 PUT 扣住：body(发出去的请求体, 放行) 跑完才放行。返回发出去过的全部请求体。 */
async function holdPut(page, glob, save, during) {
  const bodies = [];
  let release, seen;
  const gate = new Promise(r => { release = r; }), requested = new Promise(r => { seen = r; });
  await page.route(glob, async route => {
    if (route.request().method() !== "PUT") return route.continue();
    bodies.push(JSON.parse(route.request().postData()));
    seen();
    await gate;
    return route.continue();
  });
  try {
    await save();
    await Promise.race([requested, new Promise((_, no) => setTimeout(() => no(new Error("点了保存，5 秒没有发出 PUT " + glob)), 5000))]);
    await during();
  } finally { release(); }
  return bodies;
}
const count = page => page.textContent(".k-sbar-count");
const saveOff = page => page.getAttribute(".k-sbar-save", "aria-disabled");
const addAt = async (page, at) => {
  await page.fill(".tk-at .tk-in", at);
  await page.locator(".tk-at .tk-in").blur();
  await page.click(".tk-addb");
};
const rowsOf = page => page.$$eval(".tk-row:not(.is-out)", els => els.map(el => el.textContent.replace(/\s+/g, " ")));
const elsewhere = (t, path, body) => fetch(t.url(path), { method: "PUT", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: JSON.stringify(body) }).then(r => { if (!r.ok) throw new Error("另一个窗口没存上：" + r.status); });
const openTasks = async t => {
  await t.state({ stage4: { active: true } });
  const page = await t.open(instUrl(SURV, "tasks"));
  await page.waitForSelector(".tk-row");
  await page.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="restart"]');
  return page;
};

module.exports = {
  "定时任务：保存途中又加的一条仍标没保存，保存条算一项、离开时照样拦，途中不叠着再存一次": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl(SURV, "tasks"));
    await page.waitForSelector(".tk-row");
    const add = async at => {
      await page.fill(".tk-at .tk-in", at);
      await page.locator(".tk-at .tk-in").blur();
      await page.click(".tk-addb");
    };
    await page.click('.tk-add .k-seg[aria-label="任务类型"] .k-seg-opt[data-value="restart"]');
    await add("05:00");
    let off = "";
    const bodies = await holdPut(page, "**/policies", () => page.click(".k-sbar-save"), async () => {
      await add("06:30");
      off = await saveOff(page);
      await page.click(".k-sbar-save", { force: true });
    });
    await t.until(async () => (await saveOff(page)) !== "true", "保存完，途中加的那条还能存");
    t.eq(bodies.length, 1, "保存途中再点保存不叠着发");
    t.eq(off, "true", "保存途中保存键灰着");
    t.eq((bodies[0].addSchedules || []).map(s => s.at), ["05:00"], "只发了点保存时加的那条");
    t.ok((await count(page)).includes("1 项修改未保存"), "途中加的算一项没保存：" + await count(page));
    const rows = await page.$$eval(".tk-row", els => els.map(el => el.textContent.replace(/\s+/g, " ")));
    t.ok(rows.some(x => x.includes("05:00")) && rows.some(x => x.includes("06:30")), "两条都在：" + rows.join(" | "));
    await page.click('#dock [data-dock="settings"]');
    await t.until(() => page.isVisible('.k-dlg:has-text("未保存")'), "离开时拦下");
    await page.click('.k-dlg [data-key="save"]');
    await t.until(() => bodies.length === 2, "选「保存」把剩下的那条存上");
    t.eq((bodies[1].addSchedules || []).map(s => s.at), ["06:30"], "第二次只发剩下的那条");
  },

  "常用设置：保存途中又改的一项仍算没保存，后端只收到点保存时的值": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl(SURV, "settings/common"));
    const hard = page.getByRole("switch", { name: "极限模式" });
    await hard.waitFor();
    await hard.click();
    const inc = page.locator('[data-k="max-players"] .k-step button').last();
    const bodies = await holdPut(page, "**/properties", () => page.click(".k-sbar-save"), async () => { await inc.click(); });
    await t.until(async () => (await saveOff(page)) !== "true", "保存完，途中改的那项还能存");
    const keys = (bodies[0].pairs || []).map(p => p.key);
    t.eq(keys, ["hardcore"], "只发了点保存时改的那项");
    t.ok((await count(page)).includes("1 项修改未保存"), "途中改的算一项没保存：" + await count(page));
  },

  "定时任务：保存还没回来又加了一条，马上离开选「保存」，两条都存上了才走": async t => {
    const page = await openTasks(t);
    await addAt(page, "05:00");
    const bodies = await holdPut(page, "**/policies", () => page.click(".k-sbar-save"), async () => {
      await addAt(page, "06:30");
      await page.click('#dock [data-dock="settings"]');
      await page.click('.k-dlg [data-key="save"]');
      await page.waitForTimeout(100);
    });
    await t.until(() => page.evaluate(() => location.hash.startsWith("#/settings")), "存完离开");
    t.eq(bodies.map(b => (b.addSchedules || []).map(s => s.at)), [["05:00"], ["06:30"]], "后加的那条也发出去了");
    t.ok(t.mock.state.instances.find(i => i.name === SURV).policies.schedules.some(s => s.at === "06:30"), "后端有后加的那条");
  },

  "定时任务：保存途中别处也加了同样的一条，读回来以后不再算这一页的，不会存出两条一样的": async t => {
    const page = await openTasks(t);
    const had = (await rowsOf(page)).length;
    await addAt(page, "05:00");
    const bodies = await holdPut(page, "**/policies", () => page.click(".k-sbar-save"), async () => {
      await addAt(page, "06:30");
      await addAt(page, "07:45");
      await elsewhere(t, `/api/instances/${encodeURIComponent(SURV)}/policies`, { addSchedules: [{ type: "restart", at: "06:30" }] });
    });
    await t.until(async () => (await saveOff(page)) !== "true", "保存完，只剩 07:45 没存");
    t.ok((await count(page)).includes("1 项修改未保存"), "两条里有一条别处已经加过了：" + await count(page));
    const rows = await rowsOf(page);
    t.eq(["05:00", "06:30", "07:45"].map(at => rows.filter(r => r.includes(at)).length), [1, 1, 1], "清单上各一条：" + rows.join(" | "));
    await page.click(".k-sbar-save");
    await t.until(async () => bodies.length === 2 && (await saveOff(page)) === "true", "再存一次");
    t.eq((bodies[1].addSchedules || []).map(s => s.at), ["07:45"], "只发剩下的那条");
    const all = t.mock.state.instances.find(i => i.name === SURV).policies.schedules;
    t.eq([all.length, all.filter(s => s.at === "06:30").length], [had + 3, 1], "后端没有重复的");
  },

  "定时任务：保存途中加的一条放弃以后，已经存上的那条照样能移、能删": async t => {
    const page = await openTasks(t);
    await addAt(page, "05:00");
    await holdPut(page, "**/policies", () => page.click(".k-sbar-save"), () => addAt(page, "06:30"));
    await t.until(async () => (await saveOff(page)) !== "true", "途中加的还没存");
    await page.click(".k-sbar-discard");
    await t.until(async () => (await rowsOf(page)).every(r => !r.includes("06:30")), "途中加的放弃了");
    const more = async () => {
      const row = page.locator(".tk-row:not(.is-out)", { hasText: "05:00" });
      await row.hover();
      await row.locator(".tk-more").click({ force: true });
    };
    const five = async () => (await rowsOf(page)).filter(r => r.includes("05:00")).length;
    await more();
    await page.locator("#menus button", { hasText: "新建文件夹" }).click();
    await page.fill("#menus .tk-nf-in", "夜里");
    await page.press("#menus .tk-nf-in", "Enter");
    await t.until(async () => (await count(page)).includes("1 项修改未保存"), "移进新文件夹算一项");
    t.eq(await five(), 1, "移过去还是一条，没有多出一份");
    await more();
    await page.locator("#menus button", { hasText: "删除" }).click();
    await t.until(async () => (await five()) === 0, "删掉了");
  },

  "常用设置：保存途中把改的那项又改了回去，离开时照样拦，选「保存」存上改回去的样子": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(instUrl(SURV, "settings/common"));
    const hard = page.getByRole("switch", { name: "极限模式" });
    await hard.waitFor();
    await hard.click();
    const bodies = await holdPut(page, "**/properties", () => page.click(".k-sbar-save"), async () => {
      await hard.click();
      await page.click('#dock [data-dock="settings"]');
      await page.click('.k-dlg [data-key="save"]');
      await page.waitForTimeout(100);
    });
    await t.until(() => page.evaluate(() => location.hash.startsWith("#/settings")), "存完离开");
    t.eq(bodies.map(b => b.pairs.map(p => [p.key, p.value])), [[["hardcore", "true"]], [["hardcore", "false"]]], "先存了开，又存了关");
  },

  "启动与内存：别处把参数清空了，这一页只存内存，参数跟着清空，不会以后又写回去": async t => {
    await t.state({ stage4: { active: true }, legacy: { name: SURV, mc: "1.21.4", extraJvm: ["-XX:+UseG1GC"], forceFlags: [] } });
    const page = await t.open(instUrl(SURV, "settings/jvm"));
    await page.waitForSelector(".st-jr .st-jt");
    await elsewhere(t, `/api/instances/${encodeURIComponent(SURV)}/settings`, { extraJvm: [] });
    const bodies = [];
    page.on("request", r => { if (r.method() === "PUT" && r.url().endsWith("/settings")) bodies.push(JSON.parse(r.postData())); });
    await page.click('.mg-mp:not([disabled]):not(.is-on)');
    await page.click(".k-sbar-save");
    await t.until(async () => bodies.length === 1 && !(await page.$(".st-jr")), "参数清单跟着空了");
    t.eq("extraJvm" in bodies[0], false, "只发了内存");
    await page.fill(".st-jadd input", "-XX:+AlwaysPreTouch");
    await page.press(".st-jadd input", "Enter");
    await page.click(".k-sbar-save");
    await t.until(() => bodies.length === 2, "再存参数");
    t.eq(bodies[1].extraJvm, ["-XX:+AlwaysPreTouch"], "别处删掉的那条没有被带回去");
  },

  "启动与内存：存的结果补回参数时正在一行里打字，字和框都还在，接着能提交": async t => {
    const FIX = ["-Dlog4j2.formatMsgNoLookups=true", "-Dlog4j.configurationFile=log4j2_112-116.xml"];
    await t.state({ stage4: { active: true }, legacy: { name: PACK, mc: "1.16.5", extraJvm: ["-XX:+UseG1GC", ...FIX], forceFlags: FIX } });
    const page = await t.open(instUrl(PACK, "settings/jvm"));
    await page.waitForSelector(".st-jr .st-jt");
    const args = () => page.$$eval(".st-jr .st-jt", els => els.map(el => el.textContent.trim()));
    const first = page.locator(".st-jr", { hasText: "formatMsgNoLookups" });
    await first.hover();
    await first.locator(".st-jx").click();
    await t.until(async () => (await args()).length === 2, "删掉一条防护参数");
    await holdPut(page, "**/api/instances/*/settings", () => page.click(".k-sbar-save"), async () => {
      await page.click('.st-jt:has-text("-XX:+UseG1GC")');
      await page.fill(".st-jin", "-XX:+UseZGC");
    });
    await t.until(async () => (await args()).some(a => a.includes("formatMsgNoLookups")), "删掉的那条防护参数补回来了");
    t.eq(await page.inputValue(".st-jin"), "-XX:+UseZGC", "正在打的字还在");
    t.eq(await page.evaluate(() => document.activeElement.className), "st-jin", "光标还在那个框里");
    await page.press(".st-jin", "Enter");
    t.eq(await args(), ["-XX:+UseZGC", FIX[1], FIX[0]], "提交以后各一条");
    t.ok((await count(page)).includes("1 项修改未保存"), "途中改的那行仍算没保存");
  },

  "启动与内存：保存途中又改了参数，后端补回来的参数不盖掉新填的，新填的仍算没保存；「放弃修改」回到存上的样子": async t => {
    const FIX = ["-Dlog4j2.formatMsgNoLookups=true", "-Dlog4j.configurationFile=log4j2_112-116.xml"];
    await t.state({ stage4: { active: true }, legacy: { name: PACK, mc: "1.16.5", extraJvm: ["-XX:+UseG1GC", ...FIX], forceFlags: FIX } }); // 后端保存时会补回这两条
    const page = await t.open(instUrl(PACK, "settings/jvm"));
    await page.waitForSelector(".st-jr .st-jt");
    const args = () => page.$$eval(".st-jr .st-jt", els => els.map(el => el.textContent.trim()));
    const add = async v => { await page.fill(".st-jadd input", v); await page.press(".st-jadd input", "Enter"); };
    await add("-XX:+UseStringDeduplication");
    const bodies = await holdPut(page, "**/api/instances/*/settings", () => page.click(".k-sbar-save"), () => add("-XX:+AlwaysPreTouch"));
    await t.until(async () => (await saveOff(page)) !== "true", "保存完，途中加的参数还能存");
    t.ok(bodies[0].extraJvm.includes("-XX:+UseStringDeduplication") && !bodies[0].extraJvm.includes("-XX:+AlwaysPreTouch"), "只发了点保存时的参数：" + bodies[0].extraJvm.join(" "));
    t.ok((await args()).includes("-XX:+AlwaysPreTouch"), "途中填的还在：" + (await args()).join(" "));
    t.ok((await count(page)).includes("1 项修改未保存"), "途中填的算一项没保存：" + await count(page));
    await page.click(".k-sbar-discard");
    await t.until(async () => (await saveOff(page)) === "true", "放弃以后没有要存的了");
    const left = await args();
    t.ok(left.includes("-XX:+UseStringDeduplication") && !left.includes("-XX:+AlwaysPreTouch"), "回到存上的样子：" + left.join(" "));
  },

  "AI 设置：服务商和每日额度都还没存完时改回原样、马上离开，照样拦；选「保存」把改回去的也存上": async t => {
    await t.state({ ai: { reset: true, preset: "deepseek", protocol: "openai", baseUrl: "https://api.deepseek.com", model: "deepseek-chat", key: "sk-x" } });
    const page = await t.open("#/settings/ai", { host: true });
    const model = page.locator('input[data-in="model"]'), quota = page.locator('input[data-in="q"][data-q="assistant"]');
    await model.waitFor();
    const was = await model.inputValue();
    const bodies = await holdPut(page, "**/api/ai/provider", async () => { await model.fill("deepseek-reasoner"); await page.click(".k-sbar-save"); }, async () => {
      await model.fill(was);
      await page.click('#dock [data-dock="home"]');
      await page.click('.k-dlg [data-key="save"]');
      await page.waitForTimeout(100);
    });
    await t.until(() => page.evaluate(() => location.hash === "#/"), "存完离开");
    t.eq(bodies.map(b => b.model), ["deepseek-reasoner", was], "先存了改的，又存了改回去的");

    // 每日额度：一项一项排着存，后改的不会被先发的那次盖掉
    await page.click('#dock [data-dock="settings"]');
    await page.evaluate(() => { location.hash = "#/settings/ai"; });
    await quota.waitFor();
    const q = await holdPut(page, "**/api/ai/quota", async () => { await quota.fill("5"); await quota.press("Enter"); }, async () => {
      await quota.fill("8");
      await quota.press("Enter");
      await page.waitForTimeout(150);
    });
    await t.until(() => q.length === 2, "两次都存");
    await t.until(async () => (await quota.inputValue()) === "8" && !(await quota.evaluate(el => !!el.closest(".is-dirty"))), "停在后改的那个、已保存");
    t.eq(q.map(b => b.assistant), [50000, 80000], "按先后各存一次");
  },

  "Webhook：保存途中改回原样再离开，照样拦；选「保存」存上改回去的": async t => {
    const page = await t.open("#/settings/about", { host: true });
    const box = page.locator('input[placeholder^="https://example.com/hook"]');
    await box.waitFor();
    const bodies = await holdPut(page, "**/api/config", async () => { await box.fill("https://a.example.com/hook"); await box.press("Enter"); }, async () => {
      await box.fill("");
      await page.click('#dock [data-dock="home"]');
      await page.click('.k-dlg [data-key="save"]');
      await page.waitForTimeout(100);
    });
    await t.until(() => page.evaluate(() => location.hash === "#/"), "存完离开");
    t.eq(bodies.filter(b => "webhookUrl" in b).map(b => b.webhookUrl), ["https://a.example.com/hook", ""], "先存了填的，又存了清空的");
  },
};
