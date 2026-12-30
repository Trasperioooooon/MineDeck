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
// 「局域网设备的文件权限」的两个开关：fread 浏览和下载，fwrite 上传、修改和删除
const filesSw = key => `[data-sr-act="${key}"] [role="switch"]`;
const filesOn = page => page.$$eval('.sr-files [role="switch"]', els => els.map(el => el.getAttribute("aria-checked") === "true"));
const filesCfg = t => [!!t.mock.state.config.lanFilesRead, !!t.mock.state.config.lanFilesWrite];

// 扣住保存总开关和密码的请求（窗口版自己报底色的不算，照常放行）：gate.hold 是现在的闸，gate.fail 为真时放行以后回 500
async function gateConfig(t, page) {
  const gate = { hold: t.hold(), fail: false };
  await page.route("**/api/config", async route => {
    const r = route.request();
    if (r.method() !== "PUT" || "chromeColor" in r.postDataJSON()) return route.continue();
    await gate.hold.wait;
    return gate.fail ? route.fulfill({ status: 500, json: { ok: false, error: "磁盘写入失败" } }) : route.continue();
  });
  return gate;
}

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

  "访问密码：保存还没回来时接着打的字不清掉、不打勾，再点一下保存就存上": async t => {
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
    t.ok(!(await page.$eval('[data-sr-act="save"]', el => el.classList.contains("is-done"))), "框里的还没存，保存键不打勾");
    await page.click('[data-sr-act="save"]'); // 只点一下：第一次存完还在刷新程序信息时点的也算
    await t.until(() => puts.length === 2, "第二次保存");
    t.eq(puts[1].lanPassword, "first-pw-12345-more", "存的是后来打的");
    await t.until(async () => (await page.inputValue(".sr-in input")) === "", "这回清空");
  },

  "访问密码：第一次存完还在刷新程序信息时点保存，等刷新完就存；连点两下不会报「请填写密码」": async t => {
    const page = await openRemote(t);
    const puts = watchPuts(page);
    let release;
    const gate = new Promise(r => { release = r; });
    let hold = false;
    await page.route("**/api/app", async route => { if (hold) await gate; return route.continue(); });
    hold = true;
    await page.fill(".sr-in input", "first-pw-12345");
    await page.click('[data-sr-act="save"]');
    await t.until(async () => puts.length === 1 && (await page.inputValue(".sr-in input")) === "", "第一次存上了，在刷新程序信息");
    await page.fill(".sr-in input", "second-pw-67890");
    await page.click('[data-sr-act="save"]');
    await page.click('[data-sr-act="save"]');
    release();
    await t.until(() => puts.length === 2, "刷新完接着存第二个");
    t.eq(puts[1].lanPassword, "second-pw-67890", "存的是第二个");
    await t.until(async () => (await page.inputValue(".sr-in input")) === "", "清空");
    await page.waitForTimeout(200);
    t.eq([puts.length, await page.locator(".sr-in.is-bad").count()], [2, 0], "没有多存一次，也没有报错");
  },

  "手机远程管理总开关：保存途中离开，再回来显示的是存上的状态；离开以后才失败的照样报错": async t => {
    t.allowStatus(500); // 第二次故意让它存不成
    const page = await openRemote(t, { listenLan: false, lanActive: false });
    const sw = ".sr-tg-row .k-sw", shown = async () => (await page.getAttribute(sw, "aria-checked")) === "true";
    const puts = watchPuts(page), gate = await gateConfig(t, page);
    const toggleAndLeave = async nth => {
      gate.hold = t.hold();
      await page.click(sw);
      await t.until(() => puts.length === nth, "总开关在存");
      await page.click('#dock [data-dock="home"]');
      await page.waitForSelector(".hm-hd");
      gate.hold.open();
    };
    const back = async () => { await page.evaluate(() => { location.hash = "#/settings/remote"; }); await page.waitForSelector(sw); };
    await toggleAndLeave(1);
    await t.until(() => t.mock.state.config.listenLan === true, "离开以后存上了");
    await back();
    await t.until(shown, "再回来显示开着");

    gate.fail = true;
    await toggleAndLeave(2);
    await page.waitForSelector("#toasts .k-toast.is-err");
    t.eq(await page.textContent("#toasts .k-toast.is-err .k-toast-msg"), "保存手机远程管理设置失败：磁盘写入失败", "离开以后才失败：报错");
    await back();
    t.eq([await shown(), t.mock.state.config.listenLan], [true, true], "没关成，还是开着");
  },

  "手机远程管理总开关：存上了却回一个错的，报错以后照重新取到的显示": async t => {
    t.allowStatus(500); // 请求照常送到后端并存上，回给页面的却是一个错
    const page = await openRemote(t, { listenLan: false, lanActive: false });
    const sw = ".sr-tg-row .k-sw", shown = async () => (await page.getAttribute(sw, "aria-checked")) === "true";
    await page.route("**/api/config", async route => {
      const r = route.request();
      if (r.method() !== "PUT" || "chromeColor" in r.postDataJSON()) return route.continue();
      await route.fetch();
      return route.fulfill({ status: 500, json: { ok: false, error: "回答没有送到" } });
    });
    await page.click(sw);
    await page.waitForSelector("#toasts .k-toast.is-err");
    await t.until(shown, "后端已经打开，开关照它显示");
    t.eq(t.mock.state.config.listenLan, true, "后端确实存上了");
  },

  "访问密码：连总开关一起存的途中选「不保存」离开，再回来显示的是存上的状态；离开以后才失败的照样报错": async t => {
    t.allowStatus(500); // 第二次故意让它存不成
    const page = await openRemote(t, { listenLan: false, lanActive: false, lanSet: false });
    const sw = ".sr-tg-row .k-sw", puts = watchPuts(page), gate = await gateConfig(t, page);
    const saveAndLeave = async (pw, nth) => {
      gate.hold = t.hold();
      await page.fill(".sr-in input", pw);
      await page.click('[data-sr-act="save"]');
      await t.until(() => puts.length === nth, "密码在存");
      await page.click('#dock [data-dock="home"]');
      await page.click('#dialogs .k-mask:not(.is-leave) [data-key="discard"]');
      await page.waitForSelector(".hm-hd");
      gate.hold.open();
    };
    await page.click(sw, { force: true }); // 还没设密码，开关灰着：点了记下想开，存密码时一起打开
    await page.waitForSelector(".sr-in.is-bad");
    await saveAndLeave("first-pw-12345", 1);
    t.eq(puts[0], { lanPassword: "first-pw-12345", listenLan: true }, "密码和总开关一起存");
    await t.until(() => t.mock.state.config.listenLan === true, "离开以后存上了");
    await page.evaluate(() => { location.hash = "#/settings/remote"; });
    await page.waitForSelector(sw);
    await t.until(async () => (await page.getAttribute(sw, "aria-checked")) === "true", "再回来显示开着");
    t.ok((await page.getAttribute(".sr-in input", "placeholder")).startsWith("已设置"), "密码也显示已设置");

    gate.fail = true;
    await saveAndLeave("second-pw-67890", 2);
    await page.waitForSelector("#toasts .k-toast.is-err");
    t.eq(await page.textContent("#toasts .k-toast.is-err .k-toast-msg"), "保存访问密码失败：磁盘写入失败", "离开以后才失败：报错");
  },

  "手机远程管理：保存以前就在路上的程序信息晚到，总开关和文件权限都不会改回旧值，离开再回来也一样": async t => {
    const page = await openRemote(t, { listenLan: false, lanActive: false });
    const sw = ".sr-tg-row .k-sw";
    const all = async () => [(await page.getAttribute(sw, "aria-checked")) === "true", ...await filesOn(page)];
    const saved = () => [t.mock.state.config.listenLan, ...filesCfg(t)];
    const frames = () => page.evaluate(() => new Promise(ok => requestAnimationFrame(() => requestAnimationFrame(ok))));
    // 两次保存各引出一次程序信息，都扣着。先交回第一次的（它是第二次保存以前取到的），再交回第二次的，每次都要与后端一致
    const lateInfo = async (first, second, path, want, msg) => {
      const infos = [];
      const hold = async route => {
        const it = t.hold();
        infos.push({ req: route.request(), open: it.open });
        const response = await route.fetch();
        await it.wait;
        return route.fulfill({ response });
      };
      await page.route("**/api/app", hold);
      await page.click(first);
      await t.until(() => infos.length === 1, "第一次存完，在取程序信息");
      await Promise.all([page.waitForResponse(r => r.request().method() === "PUT" && r.url().endsWith(path)), page.click(second)]);
      await t.until(() => infos.length === 2, "第二次存完，另取一次");
      for (const [i, it] of infos.entries()) {
        await Promise.all([page.waitForResponse(r => r.request() === it.req), it.open()]);
        await frames();
        t.eq([await all(), saved()], [want, want], `${msg}，第 ${i + 1} 次程序信息回来`);
      }
      await page.unroute("**/api/app", hold);
    };
    await lateInfo(filesSw("fread"), sw, "/api/config", [true, true, false], "先拨文件权限、再拨总开关");
    await lateInfo(sw, filesSw("fwrite"), "/api/files/lan", [false, true, true], "先拨总开关、再拨文件权限");
    await page.click('#dock [data-dock="home"]');
    await page.waitForSelector(".hm-hd");
    await page.evaluate(() => { location.hash = "#/settings/remote"; });
    await page.waitForSelector(sw);
    t.eq(await all(), saved(), "离开再回来：与后端一致");
  },

  "局域网设备的文件权限：上一次还没存完、存完还在刷新程序信息时又拨，都马上显示、按先后存；拨完马上离开，排着的也存完": async t => {
    const page = await openRemote(t);
    const sent = [];
    let save = t.hold(), info = t.hold(), infos = 0;
    await page.route("**/api/files/lan", async route => { sent.push(route.request().postDataJSON()); await save.wait; return route.continue(); });
    await page.route("**/api/app", async route => { infos++; await info.wait; return route.continue(); });
    await page.click(filesSw("fwrite"));
    await t.until(() => sent.length === 1, "第一次保存发出去了");
    await page.click(filesSw("fread"));
    t.eq([await filesOn(page), sent.length], [[false, false], 1], "后拨的马上显示，等上一次存完再发");
    save.open();
    await t.until(() => sent.length === 2 && infos > 0 && filesCfg(t).join() === "false,false", "两次都存完，在刷新程序信息");
    t.eq(sent, [{ write: true }, { read: false }], "按拨的先后存，只传改的那个键");

    await page.click(filesSw("fread"));
    t.eq([await filesOn(page), sent.length], [[true, false], 2], "刷新程序信息时拨的也马上显示");
    save = t.hold();
    info.open();
    await t.until(() => sent.length === 3, "刷新完接着存");
    await page.click(filesSw("fwrite"));
    await page.click('#dock [data-dock="home"]');
    await page.waitForSelector(".hm-hd");
    save.open();
    await t.until(() => sent.length === 4 && filesCfg(t).join() === "true,true", "离开以后排着的也存完");
    t.eq(sent.slice(2), [{ read: true }, { write: true }], "离开前拨的两次");
  },

  "局域网设备的文件权限：没存成的拨回去、报错，排在后面的照样存；回答出错、后端其实存上了的，照重新取到的显示": async t => {
    t.allowStatus(500); // 第一次故意让它存不成，第三次存上了却回一个错
    const page = await openRemote(t);
    const sent = [], save = t.hold();
    await page.route("**/api/files/lan", async route => {
      const nth = sent.push(route.request().postDataJSON());
      await save.wait;
      if (nth === 3) await route.fetch();
      return nth === 2 ? route.continue() : route.fulfill({ status: 500, json: { ok: false, error: "磁盘写入失败" } });
    });
    await page.click(filesSw("fwrite"));
    await t.until(() => sent.length === 1, "第一次保存发出去了");
    await page.click(filesSw("fwrite"));
    t.eq(await filesOn(page), [true, false], "打开「修改」又关掉：「浏览」跟着打开过，还开着");
    save.open();
    await t.until(async () => sent.length === 2 && (await filesOn(page)).join() === "false,false", "打开「修改」没存成，跟着打开的「浏览」拨回去");
    t.eq([sent[1], filesCfg(t)], [{ write: false }, [false, false]], "排在后面的照样存");
    t.eq(await page.textContent("#toasts .k-toast.is-err .k-toast-msg"), "保存局域网设备的文件权限失败：磁盘写入失败", "报错");

    await page.click(filesSw("fwrite"));
    await t.until(async () => (await page.locator("#toasts .k-toast.is-err").count()) === 2, "又报一次错");
    await t.until(async () => (await filesOn(page)).join() === "true,true", "重新取到的是两个都开着");
    t.eq(filesCfg(t), [true, true], "后端确实存上了");
  },

  "局域网设备的文件权限：连着关了又开，后一次存上了却没收到回答：重新取到的与缓存相同，也照它显示": async t => {
    t.allowStatus(500); // 第二次存上了却回一个错
    const page = await openRemote(t, { files: { lanRead: true, lanWrite: true } });
    await t.until(async () => (await filesOn(page)).join() === "true,true", "原来两个都开着");
    const sent = [], save = t.hold();
    await page.route("**/api/files/lan", async route => {
      const nth = sent.push(route.request().postDataJSON());
      await save.wait;
      if (nth === 1) return route.continue();
      await route.fetch();
      return route.fulfill({ status: 500, json: { ok: false, error: "写入失败" } });
    });
    await page.click(filesSw("fread"));
    await t.until(() => sent.length === 1, "关「浏览」在存");
    await page.click(filesSw("fwrite"));
    save.open();
    await page.waitForSelector("#toasts .k-toast.is-err");
    await t.until(async () => (await filesOn(page)).join() === "true,true", "照重新取到的显示");
    t.eq([sent, filesCfg(t)], [[{ read: false }, { write: true }], [true, true]], "后端两个都开着");
  },

  "局域网设备的文件权限：重新取程序信息的途中总开关没存成、又取了一次，照后一次取到的显示": async t => {
    t.allowStatus(500); // 文件权限第二次存上了却回一个错；总开关故意让它存不成
    const page = await openRemote(t, { listenLan: false, lanActive: false, files: { lanRead: true, lanWrite: true } });
    await t.until(async () => (await filesOn(page)).join() === "true,true", "原来两个都开着");
    const sent = [], save = t.hold(), info = t.hold();
    let asked = 0;
    await page.route("**/api/files/lan", async route => {
      const nth = sent.push(route.request().postDataJSON());
      await save.wait;
      if (nth === 1) return route.continue();
      await route.fetch();
      return route.fulfill({ status: 500, json: { ok: false, error: "写入失败" } });
    });
    await page.route("**/api/app", async route => { asked++; await info.wait; return route.continue(); });
    const puts = watchPuts(page), gate = await gateConfig(t, page);
    gate.fail = true;
    await page.click(filesSw("fread"));
    await t.until(() => sent.length === 1, "关「浏览」在存");
    await page.click(filesSw("fwrite"));
    await page.click(".sr-tg-row .k-sw");
    await t.until(() => puts.length === 1, "总开关在存");
    save.open();
    await t.until(() => asked === 1, "文件权限存完，在重新取程序信息");
    gate.hold.open();
    await t.until(() => asked === 2, "总开关没存成，又取了一次");
    info.open();
    await t.until(async () => (await filesOn(page)).join() === "true,true", "照后一次取到的显示");
    t.eq([sent, filesCfg(t), t.mock.state.config.listenLan], [[{ read: false }, { write: true }], [true, true], false], "后端：文件权限两个都开着，总开关没动");
  },

  "局域网设备的文件权限：登录失效时只弹登录框，不另外报错": async t => {
    t.allowStatus(401);
    const page = await openRemote(t);
    await page.route(/\/api\/(files\/lan|app)$/, route => route.fulfill({ status: 401, json: { ok: false, error: "需要登录" } }));
    await Promise.all([page.waitForResponse(r => r.url().endsWith("/api/app")), page.click(filesSw("fread"))]);
    await page.waitForSelector("#dialogs .k-mask:not(.is-leave) .lg-brand");
    t.eq([await filesOn(page), await page.locator("#toasts .k-toast").count()], [[false, false], 0], "开关拨回去，没有报错提示");
  },
};
