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
  "设置只显示停用的自启，退出遮罩避开红绿灯": async t => {
    const p = await t.open("#/settings/about", { host: "mac" });
    await p.waitForSelector("[data-sab-sw=autoStart] .is-disabled");
    t.eq(await p.evaluate(() => {
      const group = document.querySelector("[data-sab-sw=autoStart]").closest(".sab-grp");
      return [group.getAttribute("aria-label"), group.querySelectorAll("[data-sab-sw]").length, group.querySelector(".k-sw-lbl").dataset.tip];
    }), ["启动", 1, "Mac 版暂不支持"], "启动设置");
    t.eq(await p.evaluate(async () => {
      const { showPageState, pageState } = await import("/js/kit/states.js");
      const { el } = showPageState("quitting");
      const custom = pageState("quitting", { subtitle: "未同意协议", block: false });
      return [el.getBoundingClientRect().top, el.textContent.includes("可以关闭此页面了"), custom.textContent.includes("未同意协议")];
    }), [40, false, true], "退出状态");
  },
};
