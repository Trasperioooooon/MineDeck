// 设置 → 手机远程管理：保存访问密码和开关时发出去的到底是什么。两个窗口同时开着、请求还没回来又接着改，
// 都不能把别处刚改的盖回去，也不能让人以为存上了没存的密码。从旧界面的用例挪过来（那边是独立评审和两个窗口走查查出来的）。
"use strict";

const watchPuts = page => {
  const puts = [];
  page.on("request", r => {
    if (r.method() !== "PUT" || new URL(r.url()).pathname !== "/api/config") return;
    const body = JSON.parse(r.postData());
    if (!("chromeColor" in body)) puts.push(body); // 窗口版自己会往同一个接口报窗口底色，不算
  });
  return puts;
};
const saveOff = page => page.getAttribute('[data-sr-act="save"]', "aria-disabled");

async function openRemote(t, state) {
  await t.state({ local: true, listenLan: true, lanActive: true, lanSet: true, ...state });
  const page = await t.open("#/settings/remote", { host: true });
  await page.waitForSelector(".sr-in input");
  return page;
}

module.exports = {
  "访问密码：框里填了新密码再拨开关，新密码和开关一起存": async t => {
    const page = await openRemote(t, { listenLan: false, lanActive: false });
    const puts = watchPuts(page);
    await page.fill(".sr-in input", "pw-new-777888x");
    await page.click('.sr .k-sw[aria-checked="false"] >> nth=0');
    await t.until(() => puts.length === 1, "拨开关马上存");
    t.eq(puts[0], { listenLan: true, lanPassword: "pw-new-777888x" }, "一起发出去");
    await t.until(async () => (await page.inputValue(".sr-in input")) === "", "存上以后框清空");
  },

  "访问密码：别处刚关掉了远程管理，这一页还显示开着，只改密码就只发密码，不会把它又打开": async t => {
    const page = await openRemote(t);
    await fetch(t.url("/api/config"), { method: "PUT", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: JSON.stringify({ listenLan: false }) }); // 另一个窗口关掉
    const puts = watchPuts(page);
    await page.fill(".sr-in input", "pw-two-win-9x");
    await page.click('[data-sr-act="save"]');
    await t.until(() => puts.length === 1, "保存密码");
    t.eq(puts[0], { lanPassword: "pw-two-win-9x" }, "只发密码，不带页面上过时的开关");
    await t.until(() => t.mock.state.config.listenLan === false, "远程管理还是关着的");
  },

  "访问密码：保存还没回来时接着打的字不清掉，再点一次保存能存上": async t => {
    const page = await openRemote(t);
    const puts = watchPuts(page);
    let release;
    const gate = new Promise(r => { release = r; });
    await page.route("**/api/config", async route => {
      if (route.request().method() === "PUT") await gate;
      return route.continue();
    });
    await page.fill(".sr-in input", "first-pw-12345");
    await page.click('[data-sr-act="save"]');
    await t.until(() => puts.length === 1, "第一次保存发出去了");
    await page.focus(".sr-in input");
    await page.keyboard.press("End");
    await page.keyboard.type("-more");
    release();
    await page.waitForTimeout(300);
    t.eq(await page.inputValue(".sr-in input"), "first-pw-12345-more", "途中接着打的还在框里");
    await t.until(async () => (await saveOff(page)) !== "true", "还能再存");
    // 第一次存完还要刷新一遍程序信息，这期间点保存不理：点到发出去为止
    await t.until(async () => { if (puts.length < 2) await page.click('[data-sr-act="save"]'); return puts.length === 2; }, "第二次保存");
    t.eq(puts[1].lanPassword, "first-pw-12345-more", "存的是后来打的");
    await t.until(async () => (await page.inputValue(".sr-in input")) === "", "这回清空");
  },
};
