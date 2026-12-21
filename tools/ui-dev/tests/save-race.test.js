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
  await save();
  await requested;
  await during();
  release();
  return bodies;
}
const count = page => page.textContent(".k-sbar-count");
const saveOff = page => page.getAttribute(".k-sbar-save", "aria-disabled");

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
};
