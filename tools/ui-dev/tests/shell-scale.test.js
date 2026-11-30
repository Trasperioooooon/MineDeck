// 整页缩放（js/shell/scale.js）：
// 局域网浏览器视口 < 1280×800 按 min(w/1280, h/800) 等比缩小、点击命中与悬停提示对齐；
// 窗口版不缩（绝不缩两次）；视口够大时不缩；视口动态变化时跟着切换。
"use strict";

const ready = page => page.waitForSelector("#pages > .pg", { state: "attached" });

module.exports = {
  "局域网 1024×640：按 0.8 等比缩小，不出滚动条，真鼠标点击命中、悬停提示对齐胶囊": async t => {
    const page = await t.open("#/", { theme: "dark", viewport: { width: 1024, height: 640 } });
    await ready(page);
    const info = await page.evaluate(() => {
      const r = document.documentElement;
      const se = document.scrollingElement;
      const dock = document.getElementById("dock").getBoundingClientRect();
      return {
        zoom: r.style.zoom,
        scale: r.dataset.scale,
        sw: se.scrollWidth,
        cw: se.clientWidth,
        sh: se.scrollHeight,
        ch: se.clientHeight,
        dockH: dock.height,
        dockCenterX: (dock.left + dock.right) / 2,
        dockBottomGap: window.innerHeight - dock.bottom,
      };
    });
    t.eq([info.zoom, info.scale], ["0.8", "0.8"], "1024×640 应按 0.8 缩放");
    t.ok(info.sw <= info.cw + 1 && info.sh <= info.ch + 1, `缩放后不应出滚动条：${info.sw}×${info.sh} / ${info.cw}×${info.ch}`);
    t.ok(Math.abs(info.dockH - 52 * 0.8) <= 1, "胶囊视觉高度应约为 41.6：" + info.dockH);
    t.ok(Math.abs(info.dockCenterX - 512) <= 1.5, "胶囊视觉上仍在 1024 视口正中：" + info.dockCenterX);
    t.ok(Math.abs(info.dockBottomGap - 18 * 0.8) <= 1.5, "胶囊离底视觉距离应约为 14.4：" + info.dockBottomGap);

    // 真鼠标悬停并量悬停提示与按钮的位置对齐
    const btn = page.locator('#dock [data-dock="settings"]');
    const box = await btn.boundingBox();
    t.ok(box && box.width > 25 && box.height > 25, "缩放后胶囊按钮应可命中：" + JSON.stringify(box));
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await t.until(() => page.$eval('#dock [data-dock="settings"] .dock-tip', el => parseFloat(getComputedStyle(el).opacity) > 0.9), "缩放后悬停应弹出提示");
    const align = await page.evaluate(() => {
      const b = document.querySelector('#dock [data-dock="settings"]').getBoundingClientRect();
      const tip = document.querySelector('#dock [data-dock="settings"] .dock-tip').getBoundingClientRect();
      return {
        dx: Math.abs((tip.left + tip.right) / 2 - (b.left + b.right) / 2),
        gap: b.top - tip.bottom,
      };
    });
    t.ok(align.dx <= 1.5, "缩放后悬停提示应与按钮水平居中对齐，偏差：" + align.dx);
    t.ok(align.gap >= 6 && align.gap <= 11, "缩放后悬停提示应在按钮正上方约 8px，实际：" + align.gap);

    // 真鼠标点击命中测试：在按钮上挂监听确认点正中能命中
    await page.evaluate(() => {
      window.__hit = 0;
      document.querySelector('#dock [data-dock="ai"]').addEventListener("click", () => { window.__hit++; });
    });
    const aiBox = await page.locator('#dock [data-dock="ai"]').boundingBox();
    await page.mouse.click(aiBox.x + aiBox.width / 2, aiBox.y + aiBox.height / 2);
    t.eq(await page.evaluate(() => window.__hit), 1, "缩放后用真鼠标点按钮应准确命中");

    // 真鼠标拖动测试：按 zoomFactor 折算拖动位移，与 CSS 像素一一对应
    const drag = await page.evaluate(async () => {
      const { zoomFactor } = await import("./js/shell/scale.js");
      const pg = document.querySelector("#pages > .pg");
      const box = document.createElement("div");
      box.id = "scale-drag";
      box.style.cssText = "position:fixed;left:540px;top:120px;width:200px;height:40px;z-index:20;";
      pg.append(box);
      let x0 = 0;
      window.__dragDx = 0;
      box.addEventListener("pointerdown", e => { x0 = e.clientX; });
      window.addEventListener("pointermove", e => { if (x0) window.__dragDx = (e.clientX - x0) / zoomFactor(); });
      window.addEventListener("pointerup", () => { x0 = 0; });
      const r = box.getBoundingClientRect();
      return { cx: r.left + r.width / 2, cy: r.top + r.height / 2, k: zoomFactor() };
    });
    t.ok(Math.abs(drag.k - 0.8) < 0.01, "zoomFactor 应反映 0.8 缩放：" + drag.k);
    await page.mouse.move(drag.cx, drag.cy);
    await page.mouse.down();
    await page.mouse.move(drag.cx + 80, drag.cy);
    await page.mouse.up();
    const cssDx = await page.evaluate(() => Math.round(window.__dragDx || 0));
    t.eq(cssDx, 100, "视口拖 80px 在 0.8 缩放下应精确折算为 100 CSS px");

    // 视口拉回 1280×800：清空缩放；再只压高到 1280×640：按 640/800=0.8 缩
    await page.setViewportSize({ width: 1280, height: 800 });
    await t.until(() => page.evaluate(() => document.documentElement.style.zoom === ""), "拉回 1280×800 应清空 zoom");
    t.eq(await page.evaluate(() => document.documentElement.dataset.scale), undefined, "还原后不应留 data-scale");
    await page.setViewportSize({ width: 1280, height: 640 });
    await t.until(() => page.evaluate(() => document.documentElement.style.zoom === "0.8"), "仅高度不足时按 640/800=0.8 缩放");
  },

  "窗口版 1024×640：宿主已管缩放，scale.js 什么都不做（不缩两次）": async t => {
    const page = await t.open("#/", { host: true, viewport: { width: 1024, height: 640 } });
    await ready(page);
    const r = await page.evaluate(() => [document.documentElement.style.zoom, document.documentElement.dataset.scale]);
    t.eq(r, ["", undefined], "窗口版不该设 zoom 或 data-scale");
  },

  "局域网视口够大（1440×900）：不缩放": async t => {
    const page = await t.open("#/", { viewport: { width: 1440, height: 900 } });
    await ready(page);
    const r = await page.evaluate(() => [document.documentElement.style.zoom, document.documentElement.dataset.scale]);
    t.eq(r, ["", undefined], "视口不小于 1280×800 时不该缩放");
  },
};
