"use strict";

const { scenes, visit } = require("../scenes");
const { waitForMotion } = require("./motion");
const { audit } = require("./narrow");
const { leaks } = require("./pseudo");

module.exports = {
  "选择核心的五种外语、真实词包和版本来源消息": async t => {
    const [scene] = scenes("^new/core$");
    for (const lang of ["en", "ja", "ko", "de", "fr"]) {
      await visit(t.browser, scene, { lang, width: 320 }, async p => {
        t.eq(await audit(p, { root: ".s3-page" }), [], lang);
        const result = await p.evaluate(async () => {
          const { msgText } = await import("./js/core/dom.js");
          // 版本选择页按 safeSummary 收起技术详情，任务页也会用到这些错误。
          const core = "Paper", version = "1.21.4", build = "00123";
          const error = { id: "download.failure", args: { host: "example.invalid", reason: { id: "download.parse", args: { error: "EOF" } } } };
          const messages = [
            ["list", { core, error }], ["builds", { core: "Forge", error: { id: "versions.officialOnly" } }],
            ["latest", { core, error }], ["empty", { core, version }], ["missing", { core, build }],
            ["missingDownload", { core, build }], ["leavesDownload", { build }], ["buildInfo", { error }],
            ["unrecorded"], ["noMatch", { core, version }], ["dedicated", { core }], ["forgeVersions"],
            ["noLoader", { core, version }], ["neoEmpty"], ["fabricLoaders", { error }],
            ["fabricUnsupported", { version }], ["fabricInstaller", { error }], ["fabricEmpty"],
            ["hybridPath", { path: "A/{server}" }], ["parse"], ["fetch", { error }], ["unknown", { version }],
            ["metadata", { version, error }], ["unavailable", { version }], ["advice"],
          ].map(([id, args]) => msgText({ id: "versions." + id, args }, "fallback"));
          return [document.documentElement.lang, messages.every(v => v && v !== "fallback"),
            messages.some(v => v.includes(build)), messages.some(v => v.includes("A/{server}")),
            window.__mdLanguageTest.misses, window.__mdLanguageTest.failed];
        });
        t.eq(result, [lang, true, true, true, [], []], lang);
        if (lang === "en") {
          t.eq(await p.textContent("#nw-q"), "Choose server software");
          t.eq(await p.getAttribute(".s3-vfind-in", "aria-label"), "Search game versions");
          t.eq(await p.textContent(".s3-rec"), "Recommended");
        }
      });
    }
  },

  "选择核心的伪语言覆盖分类、核心介绍、加载、空、失败、重试及访问限制": async t => {
    for (const scene of scenes("^new/(core.*|vanilla)$")) {
      await visit(t.browser, scene, { lang: "pseudo" }, async p => {
        t.eq(await leaks(p, ".s3-page, #wnav", scene.allow), [], scene.id);
        t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], scene.id);
      });
    }
  },

  "版本失败先显示修复建议，旧后端保留可显示的原文": async t => {
    for (const scene of scenes("^new/core-(hint|error|legacy)$")) {
      await visit(t.browser, scene, { lang: "en" }, async p => {
        const text = await p.textContent(".s3-vercol .k-state-t1");
        const title = "Couldn’t load the version list";
        if (scene.name === "core-hint") t.ok(text.startsWith(title + ": Check your network connection"), text);
        if (scene.name === "core-error") t.eq(text, title, "技术报错仅供复制");
        if (scene.name === "core-legacy") t.eq(text, title + ": 清单解析失败", "旧版没有消息字段");
        t.eq(await p.getAttribute("#wnav .wbtn-next", "data-tip"), "Select a game version first");
        t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], scene.id);
      });
    }
  },

  "选择核心开启动画时同排封面、玩法标题对齐，双击版本保留选择": async t => {
    const p = await t.open("#/new", { lang: "de", reducedMotion: "no-preference" });
    await p.waitForSelector(".s3-vrow.is-on");
    await p.evaluate(() => document.fonts.ready);
    const aligned = await p.evaluate(() => [".s3-play .s3-pcov", ".s3-pt"].every(selector => {
      const tops = [...document.querySelectorAll(selector)].map(el => el.getBoundingClientRect().top);
      return tops.length === 4 && Math.max(...tops) - Math.min(...tops) < 1;
    }));
    t.ok(aligned, "副标题折行不挪动同排图标和标题");
    await p.click('[data-play="vanilla"]');
    await p.waitForSelector(".s3-pick.is-two .s3-vrow.is-on");
    await waitForMotion(p, ".s3-cpicker, #wnav");
    await p.dblclick('[data-ver="1.21.4"]');
    await p.waitForSelector("#nw-port");
    await p.click("#wnav .wbtn-back");
    await p.waitForSelector('.s3-vrow.is-on[data-ver="1.21.4"]');
    t.eq(await p.evaluate(() => window.__mdLanguageTest.misses), [], "控件状态仍按核心与版本标识判断");
  },
};
