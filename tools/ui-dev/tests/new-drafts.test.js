"use strict";

const { scenes, visit, settle } = require("../scenes");
const { checkDraft } = require("./drafts");
const { audit } = require("./narrow");

module.exports = {
  "导入入口按内容增高，游戏模式纵排后键盘和选中框跟随选项": async t => {
    for (const scene of scenes("^new/(core|config)$")) {
      const lang = scene.name === "core" ? "fr" : undefined;
      await visit(t.browser, scene, { width: 320, lang }, async page => {
        if (scene.name === "core") {
          t.eq(await audit(page, { root: ".s3-page" }), [], scene.name);
          t.ok(await page.locator(".s3-alt-link").evaluateAll(els => els.some(el =>
            el.offsetHeight > parseFloat(getComputedStyle(el).minHeight))), "导入入口能显示多行");
          return;
        }
        const { changed, issues } = await checkDraft(page, scene, "fr");
        t.ok(changed > 10, "试排新建页初稿");
        t.eq(issues, [], scene.name);
        const mode = page.locator('.k-seg:has([data-value="survival"])');
        await mode.locator(".is-on").focus();
        await page.keyboard.press("ArrowDown");
        await settle(page);
        const matches = await mode.evaluate(el => {
          const selected = el.querySelector(".is-on");
          const r = selected.getBoundingClientRect();
          const b = el.querySelector(".k-slide-hl").getBoundingClientRect();
          return el.classList.contains("is-vertical") && selected.dataset.value === "creative" &&
            ["left", "top", "height", "width"].every(k => Math.abs(r[k] - b[k]) <= 1);
        });
        t.ok(matches, "纵排选项和选中框对齐");
        await page.setViewportSize({ width: 768, height: 1024 });
        await settle(page);
        t.ok(!await mode.evaluate(el => el.classList.contains("is-vertical")), "放得下时恢复横排");
      });
    }
  },

  "分段选：字占进内边距但没有超出按键时仍横排": async t => {
    for (const [hash, label, width] of [
      [`#/inst/${encodeURIComponent("机械动力整合包")}/ext/music`, "采集方式", 1280],
      [`#/inst/${encodeURIComponent("机械动力整合包")}/ext/music`, "采集方式", 1920],
      [`#/inst/${encodeURIComponent("生存服 · 朋友")}/settings/common`, "区块压缩算法", 360],
    ]) {
      const page = await t.open(hash, { host: width >= 1024, mobile: width < 1024, viewport: { width, height: 800 }, reducedMotion: "reduce" });
      const seg = page.locator(`.k-seg[aria-label="${label}"]`);
      await seg.waitFor();
      await settle(page);
      const r = await seg.evaluate(el => {
        const range = document.createRange();
        const room = [...el.querySelectorAll(".k-seg-opt")].map(b => {
          range.selectNodeContents(b);
          const cs = getComputedStyle(b);
          return [b.clientWidth - range.getBoundingClientRect().width, parseFloat(cs.paddingLeft) + parseFloat(cs.paddingRight)];
        });
        return { vertical: el.classList.contains("is-vertical"), inside: room.every(([left]) => left > 0), tight: room.some(([left, padding]) => left < padding) };
      });
      t.eq(r, { vertical: false, inside: true, tight: true }, `${label} ${width} px`);
      await page.close();
    }
  },

  "分段选：按内容收缩的控件纵排以后，外面变宽能变回横排": async t => {
    const page = await t.open("#/", { viewport: { width: 320, height: 640 }, reducedMotion: "reduce" });
    await page.waitForSelector("#dock a");
    await page.evaluate(async () => {
      const { createSeg } = await import("./js/kit/seg.js");
      const seg = createSeg({ options: [["a", "Démarrages récents"], ["b", "Temps de jeu total"], ["c", "Favoris"]], value: "a", size: "pill" });
      const row = document.createElement("div");
      row.id = "seg-row";
      row.style.cssText = "position:fixed;inset:80px auto auto 0;display:flex;width:240px";
      seg.el.style.flex = "0 1 auto";
      row.append(seg.el);
      document.body.append(row);
    });
    const vertical = () => page.$eval("#seg-row .k-seg", el => el.classList.contains("is-vertical"));
    await t.until(vertical, "240 px 放不下，纵排");
    await page.$eval("#seg-row", el => { el.style.width = "800px"; });
    await t.until(async () => !await vertical(), "外面变宽后恢复横排");
    await page.$eval("#seg-row", el => { el.style.width = "240px"; });
    await t.until(vertical, "变窄后再次纵排");
  },
};
