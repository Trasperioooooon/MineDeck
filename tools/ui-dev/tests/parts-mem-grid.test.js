// C8 跨页部件测试：parts/mem-grid.js（内存分配网格、>32G 两块模式、步进就地输入、非 512MB 与超上限既有值、代理预设、深浅色）
"use strict";

const HARNESS = `<!DOCTYPE html>
<html lang="zh-CN" data-theme="dark" data-theme-pref="dark" data-scheme="craft" data-accent="auto">
<head><meta charset="utf-8"><title>mem-grid 夹具</title>
<link rel="stylesheet" href="../themes.css">
<link rel="stylesheet" href="styles/tokens.css">
<link rel="stylesheet" href="styles/base.css">
<link rel="stylesheet" href="styles/kit.css">
<link rel="stylesheet" href="styles/shell.css">
</head><body>
<header class="tb" id="titlebar"></header>
<main class="pages" id="pages"><section class="pg" id="root" style="padding:24px;max-width:560px;display:flex;flex-direction:column;gap:20px"></section></main>
<div id="dialogs"></div><div id="menus"></div><div id="toasts" aria-live="polite"></div><div id="tips"></div>
<script type="module">
import { api } from "./js/core/api.js";
import { loadStyles } from "./js/core/router.js";
import { installHold } from "./js/kit/hold.js";
import { installTip } from "./js/kit/tip.js";
import { createMemGrid, styles } from "./js/parts/mem-grid.js";
installTip();
installHold();
await loadStyles(styles);

const root = document.getElementById("root");
window.__log = [];
const mc = await api.get("/api/memcap");
const grid = createMemGrid({
  value: 4096,
  ramMb: mc.ramMb,
  availMb: mc.availMb,
  capMb: mc.capMb,
  availUnknown: mc.availUnknown,
  showDot: true,
  onChange: (v, prev) => window.__log.push([v, prev]),
});
root.appendChild(grid.el);
window.MG = { grid, mc, createMemGrid, api };
</script></body></html>`;

async function openHarness(t, { theme = "dark" } = {}) {
  const page = await t.open("#/", {
    theme,
    path: "/parts-mem-grid.html",
    setup: async ctx => {
      await ctx.route("**/parts-mem-grid.html", r => r.fulfill({ contentType: "text/html; charset=utf-8", body: HARNESS }));
    },
  });
  await page.waitForFunction(() => !!window.MG);
  return page;
}

module.exports = {
  "<=32GB 格子模式：硬上限、快捷预设、键盘步进与就地输入": async t => {
    await t.state({ stage3: { ramMb: 16384, availMb: 7900 } }); // capMb = 7680 (7.5 GB)
    const page = await openHarness(t);

    // 1280x800 下页面不出竖向滚动条
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280x800 下不应出现竖向滚动条");

    // 16 GB -> 每格 512 MB，共 32 格（<= 40 格），硬上限 7680 MB，8G/16G 预设灰掉
    const init = await page.evaluate(() => ({
      cells: document.querySelectorAll(".mg-cell").length,
      blk: document.querySelector(".mg-cells").classList.contains("is-blk"),
      cap: window.MG.grid.capMb,
      valText: document.querySelector(".k-step-val").textContent,
      dis: [...document.querySelectorAll(".mg-mp")].map(b => [b.textContent, b.disabled]),
    }));
    t.eq(init.cells, 32, "16 GB 应按 512 MB 一格画 32 格");
    t.eq(init.blk, false, "16 GB 不应进入两块模式");
    t.eq(init.cap, 7680, "7900 MB 可用向下取整上限应为 7680 MB");
    t.eq(init.valText, "4 GB", "初始显示 4 GB");
    t.eq(init.dis, [["2 GB", false], ["4 GB", false], ["8 GB", true], ["16 GB", true]], "超过上限的 8 GB / 16 GB 预设应禁用");

    // 键盘方向键、End、Home
    await page.focus(".mg-bar");
    await page.keyboard.press("ArrowRight");
    t.eq(await page.evaluate(() => window.MG.grid.value), 4608, "ArrowRight 应增加 512 MB 到 4.5 GB");
    t.eq(await page.textContent(".k-step-val"), "4.5 GB", "步进文字应更新为 4.5 GB");
    await page.keyboard.press("End");
    t.eq(await page.evaluate(() => window.MG.grid.value), 7680, "End 应直达硬上限 7680 MB");
    await page.keyboard.press("Home");
    t.eq(await page.evaluate(() => window.MG.grid.value), 512, "Home 应回到最小 512 MB");

    for (const [raw, mb] of [["0,5 GB", 512], ["1,5 Go", 1536], ["512 Mo", 512], ["2,5", 2560]]) {
      await page.click(".k-step-val");
      await page.fill(".k-step-in", raw);
      await page.keyboard.press("Enter");
      t.eq(await page.evaluate(() => window.MG.grid.value), mb, raw);
    }
    for (const raw of ["0,5.0 GB", "0,5,0", "511 Mo", "12 Go"]) {
      await page.click(".k-step-val");
      await page.fill(".k-step-in", raw);
      await page.keyboard.press("Enter");
      t.ok(await page.isVisible(".k-step.is-bad"), raw + " 不能提交");
      await page.keyboard.press("Escape");
    }

    // 就地输入：支持 4.5g、.5g、3000m 原样保留、超上限拒绝
    await page.click(".k-step-val");
    await page.fill(".k-step-in", "4.5g");
    await page.keyboard.press("Enter");
    t.eq(await page.evaluate(() => window.MG.grid.value), 4608, "输入 4.5g 应生效为 4608 MB");

    await page.click(".k-step-val");
    await page.fill(".k-step-in", ".5g");
    await page.keyboard.press("Enter");
    t.eq(await page.evaluate(() => window.MG.grid.value), 512, "输入 .5g 应生效为 512 MB");

    await page.click(".k-step-val");
    await page.fill(".k-step-in", "3000m");
    await page.keyboard.press("Enter");
    t.eq(await page.evaluate(() => window.MG.grid.value), 3000, "输入 3000m 应按草图原样保留为 3000 MB");

    await page.click(".k-step-val");
    await page.fill(".k-step-in", "12g");
    await page.keyboard.press("Enter");
    t.ok(await page.evaluate(() => document.querySelector(".k-step").classList.contains("is-bad")), "输入超过上限应标红拦截");
    await page.keyboard.press("Escape");
    t.eq(await page.evaluate(() => window.MG.grid.value), 3000, "按 Esc 应维持原值 3000 MB");
  },

  ">32GB 两块模式、既有非 512MB 与超上限回落、代理预设及浅色主题": async t => {
    await t.state({ stage3: { ramMb: 65536, availMb: 20480 } });
    const page = await openHarness(t, { theme: "light" });

    // > 32 GB 进入两块模式
    const blkInfo = await page.evaluate(() => ({
      blk: document.querySelector(".mg-cells").classList.contains("is-blk"),
      hasBu: !!document.querySelector(".mg-bu"),
      hasBa: !!document.querySelector(".mg-ba"),
    }));
    t.eq(blkInfo, { blk: true, hasBu: true, hasBa: true }, "64 GB 应进入两块圆角矩形模式");

    // 既有非 512MB（3000 MB）：原样显示，减号落 2560，设回 3000 加号落 3072
    await page.evaluate(() => window.MG.grid.setValue(3000, { silent: true }));
    t.eq(await page.textContent(".k-step-val"), "3000 MB", "非 512 MB 整数倍应原样显示 MB");
    await page.click(".k-step button:first-of-type");
    t.eq(await page.evaluate(() => window.MG.grid.value), 2560, "3000 MB 点减应落到 2560 MB");
    await page.evaluate(() => window.MG.grid.setValue(3000, { silent: true }));
    await page.click(".k-step button:last-of-type");
    t.eq(await page.evaluate(() => window.MG.grid.value), 3072, "3000 MB 点加应落到 3072 MB");

    // 既有超上限（当前 24576 MB > capMb 20480 MB）：标黄、出「超过可用内存」、加号禁用、减号一步回落上限
    await page.evaluate(() => window.MG.grid.setValue(24576, { silent: true }));
    const over = await page.evaluate(() => ({
      warn: document.querySelector(".k-step").classList.contains("is-warn"),
      plusDis: document.querySelector(".k-step button:last-of-type").disabled,
      low: document.querySelector(".mg-low").textContent.trim(),
    }));
    t.eq(over, { warn: true, plusDis: true, low: "超过可用内存" }, "超上限既有值应标黄、禁用加号并显示超过可用内存");
    await page.click(".k-step button:first-of-type");
    t.eq(await page.evaluate(() => window.MG.grid.value), 20480, "超上限点减号应一步回落到上限 20480 MB");

    // 代理端预设切换为 0.5 GB / 1 GB / 2 GB
    await page.evaluate(() => window.MG.grid.setProxy(true));
    const proxyPres = await page.evaluate(() => [...document.querySelectorAll(".mg-mp")].map(b => b.textContent));
    t.eq(proxyPres, ["0.5 GB", "1 GB", "2 GB"], "代理端快捷预设应切为 0.5 GB / 1 GB / 2 GB");

    // 可用上限低于默认（4 GB）时在预设右侧展示「可用内存不足」
    await page.evaluate(() => {
      window.MG.grid.setProxy(false);
      window.MG.grid.setMemInfo({ ramMb: 8192, availMb: 2048, capMb: 2048 });
      window.MG.grid.setValue(2048, { silent: true });
    });
    const lowTxt = await page.textContent(".mg-low");
    t.eq(lowTxt.trim(), "可用内存不足", "可用上限低于默认 4 GB 时应显示「可用内存不足」");
  },
};
