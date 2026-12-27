"use strict";

module.exports = {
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
