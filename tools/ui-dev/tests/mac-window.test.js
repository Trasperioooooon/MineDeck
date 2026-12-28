"use strict";

module.exports = {
  "退出确认只问停服，默认选取消，退出后不重复遮罩": async t => {
    const p = await t.open("#/", { host: "mac" });
    await p.waitForSelector(".hm-strip");
    await p.evaluate(() => { window.__mdCloseAsk({ tray: false, running: 2 }); });
    await p.waitForSelector("#dialogs [data-key=cancel]:focus");
    t.eq(await p.evaluate(() => {
      const dlg = document.querySelector("#dialogs .k-dlg");
      return [Array.from(dlg.querySelectorAll("[data-key]"), el => el.textContent.trim()), dlg.textContent.includes("托盘"), window.__host.includes("hostCloseAck")];
    }), [["取消", "停止服务器并退出"], false, true], "Mac 退出确认");
    await p.keyboard.press("Escape");
    await p.waitForSelector("#dialogs .k-dlg", { state: "detached" });
    t.ok(!await p.evaluate(() => window.__host.includes("hostWinQuit")), "取消后不退");
    await p.evaluate(() => { window.__mdCloseAsk({ tray: false, running: 1 }); });
    await p.click("#dialogs [data-key=quit]");
    await t.until(() => p.evaluate(() => window.__host.includes("hostWinQuit")), "确认后通知退出");
    await p.evaluate(() => { window.__mdQuitting(); window.__mdQuitting(); });
    t.eq(await p.locator(".k-page-state.is-block").count(), 1, "只显示一次");
  },
  "原生标题栏保留拖动与双击，飘雪键靠右": async t => {
    for (const theme of ["light", "dark"]) {
      const p = await t.open("#/", { host: "mac", theme, setup: ctx => ctx.addInitScript(() => { window.__MD_SEASON = "snow"; }) });
      await p.waitForSelector(".tb-snow");
      t.eq(await p.evaluate(() => {
        const bar = document.querySelector("#titlebar");
        const btn = bar.querySelector(".tb-snow");
        return [bar.offsetHeight, getComputedStyle(bar).paddingLeft, bar.querySelectorAll(".tb-logo,.tb-win,.tb-wc").length,
          innerWidth - btn.getBoundingClientRect().right, btn.getAttribute("aria-label")];
      }), [40, "72px", 0, 12, "飘雪"], "只留原生按键和雪花");
      await p.mouse.dblclick(550, 20);
      t.eq(await p.evaluate(() => window.__host.filter(n => n.startsWith("hostWin"))), ["hostWinDrag", "hostWinMaxToggle"], "拖动与双击");
    }
  },
  "设置可以切换登录时打开，退出遮罩避开红绿灯": async t => {
    await t.state({ platform: "darwin", inst: { name: "生存服 · 朋友", autoStart: true } });
    const p = await t.open("#/settings/about", { host: "mac" });
    const sw = p.getByRole("switch", { name: "登录时打开 MineDeck" });
    await sw.waitFor();
    await t.until(async () => (await sw.getAttribute("data-tip") || "").includes("当前随 MineDeck 启动：生存服 · 朋友"), "列出随程序启动的服务器");
    t.eq(await p.evaluate(() => {
      const group = document.querySelector("[data-sab-sw=autoStart]").closest(".sab-grp");
      return [group.getAttribute("aria-label"), group.querySelectorAll("[data-sab-sw]").length, group.querySelector(".k-sw-lbl").dataset.tip.split("。")[0]];
    }), ["启动", 1, "登录 macOS 后静默启动 MineDeck，不显示窗口（若移动过应用，需重新切换此开关以更新启动路径）"], "启动设置");
    t.ok(await sw.isEnabled(), "本机开关可用");
    await sw.click();
    await t.until(() => p.evaluate(async () => (await import("./js/core/data.js")).appInfo.value.autoStart), "开启并重新读取登录项");
    await sw.press("Space");
    await t.until(() => !t.mock.state.autoStart && p.evaluate(async () => !(await import("./js/core/data.js")).appInfo.value.autoStart), "键盘关闭登录项");
    t.ok(t.mock.state.instances.find(i => i.name === "生存服 · 朋友").autoStart, "未改变服务器的启动设置");
    t.eq(await p.evaluate(async () => {
      const { showPageState, pageState } = await import("/js/kit/states.js");
      const { el } = showPageState("quitting");
      const custom = pageState("quitting", { subtitle: "未同意协议", block: false });
      return [el.getBoundingClientRect().top, el.textContent.includes("可以关闭此页面了"), custom.textContent.includes("未同意协议")];
    }), [40, false, true], "退出状态");
  },
  "浏览器晚收到 Mac 平台时更新登录项，局域网不能切换": async t => {
    await t.state({ local: false });
    const p = await t.open("#/settings/about", { theme: "light", viewport: { width: 390, height: 844 } });
    await p.waitForSelector("[data-sab-sw=autoStart] .is-disabled");
    await t.state({ platform: "darwin" });
    await p.evaluate(() => import("./js/core/data.js").then(m => m.appInfo.refresh(true)));
    const sw = p.getByRole("switch", { name: "登录时打开 MineDeck" });
    t.eq(await sw.getAttribute("aria-disabled"), "true", "远程不能修改");
    t.eq(await sw.getAttribute("data-tip"), "登录时打开仅支持在本机修改", "远程提示");
    t.ok((await p.getAttribute("[data-sab-sw=autoStart] .k-sw-lbl", "data-tip")).startsWith("登录 macOS"), "悬停切换平台");
    await sw.click({ force: true });
    t.eq(await sw.getAttribute("aria-checked"), "false", "点击不切换");
    t.eq(await p.locator("[data-sab-sw=minimizeToTray]").count(), 0, "移除托盘设置");
  },
  "Mac 登录项写入失败时开关回弹并保留原因": async t => {
    await t.state({ platform: "darwin" });
    t.allowStatus(500);
    const p = await t.open("#/settings/about");
    const sw = p.getByRole("switch", { name: "登录时打开 MineDeck" });
    const reason = "无法开启「登录时打开 MineDeck」：同名文件";
    await p.route("**/api/config", r => r.fulfill({ status: 500, json: { ok: false, error: reason } }));
    await sw.click();
    const err = p.locator("[data-sab-sw=autoStart].is-bad .sab-sm");
    await err.waitFor();
    t.eq([await sw.getAttribute("aria-checked"), await err.textContent(), await err.getAttribute("data-tip")], ["false", "开启失败", reason], "登录项写入失败");
  },
};
