"use strict";
const { visit, scenes } = require("../scenes");
const { leaks } = require("./pseudo");

module.exports = {
  "引导六语的协议、强调、外链与固定操作": async t => {
    for (const lang of ["en", "zh-CN", "ja", "ko", "de", "fr"]) {
      const [scene] = scenes("^welcome/first$");
      await visit(t.browser, scene, { lang, width: 320 }, async p => {
        const v = await p.evaluate(() => {
          const nav = document.querySelector(".wl-nav");
          const start = nav.getBoundingClientRect();
          const q = s => document.querySelector(s);
          const box = q(".wl-page");
          const visible = el => {
            const r = el.getBoundingClientRect();
            return r.top >= 0 && r.bottom <= innerHeight && r.x >= 0 && r.right <= innerWidth + 1;
          };
          const buttons = [q('[data-wl="quit"]'), q('[data-wl="next"]')];
          const reachable = buttons.every(visible);
          box.scrollTop = box.scrollHeight;
          return [document.documentElement.lang, reachable, start.y === nav.getBoundingClientRect().y,
            document.querySelectorAll(".wl-tx li").length, document.querySelectorAll(".wl-tx b").length,
            q(".wl-em").textContent.length > 0, q(".wl-tx i").lang, q(".wl-at a").href,
            q(".wl-tx").textContent.includes("NOT AN OFFICIAL MINECRAFT PRODUCT."),
            q(".wl-tx").textContent.includes("GNU AGPL-3.0"), window.__mdLanguageTest.misses];
        });
        t.eq(v, [lang, true, true, 5, 9, true, "en", "https://aka.ms/MinecraftEULA", true, true, []], lang);
      });
    }
  },

  "引导伪语言覆盖协议、搬移和管理员确认": async t => {
    for (const scene of scenes("^welcome/(first|update|required|move-(temp|onedrive)|defender-(initial|cancelled|blocked))$")) {
      await visit(t.browser, scene, { lang: "pseudo" }, async p => {
        t.eq(await leaks(p, scene.root, scene.allow), [], scene.id);
      });
    }
  },

  "设置文件损坏的提示整句取词，悬停说明用首页词包，中文界面不请求词包": async t => {
    const sources = {
      "config-saved": "config.json 无法读取，本次按默认设置运行；原设置已另存为 config.json.broken-20261206-153012",
      "config-lost": "config.json 无法读取，本次按默认设置运行；原文件未能另存，下次保存设置时将被覆盖",
    };
    for (const scene of scenes("^welcome/config-")) {
      const source = sources[scene.name];
      const packs = [];
      const setup = ctx => { ctx.on("request", r => { if (r.url().includes("/locales/")) packs.push(r.url().split("/").pop()); }); };
      const look = p => p.evaluate(() => {
        const el = document.querySelector(".wl-cfg");
        return { text: el.textContent, tip: el.dataset.tip, files: [...el.querySelectorAll(".k-mono")].map(x => x.textContent), misses: window.__mdLanguageTest?.misses };
      });
      const files = source.match(/config\.json[\w.-]*/g);
      await visit(t.browser, { ...scene, options: { ...scene.options, setup } }, {}, async p => {
        const { text, files: shown } = await look(p);
        t.eq([text, shown, packs], [source, files, []], "中文 " + scene.name);
      });
      await visit(t.browser, scene, { lang: "en", width: 320 }, async p => {
        // 只有两段共用的说明需要首页词包。引导页自己的两句还没有译文时整句显示原文，不能一半外语、中间夹着中文分号。
        const check = async lang => {
          const { text, tip, files: shown, misses } = await look(p);
          t.ok(text === source || !/[\p{Script=Han}；，]/u.test(text), lang + " " + text);
          t.eq(shown, files, lang + " 文件名原样显示");
          t.ok(tip && !/\p{Script=Han}/u.test(tip), lang + " " + tip);
          t.eq(misses.filter(id => !id.startsWith("welcome.config.")), [], lang + " 词包齐全");
        };
        await check("en");
        await p.click(".lang-open");
        await p.locator("#menus [role=option]").nth(5).click();
        await p.waitForSelector('html[lang="de"] .wl-cfg');
        await check("de");
      });
    }
  },

  "更新协议时也可直接拒绝，拒绝不保存设置": async t => {
    const [scene] = scenes("^welcome/update$");
    await visit(t.browser, scene, { lang: "fr", width: 360 }, async (p, c) => {
      t.eq(await p.locator(".wl-page").evaluate(el => el.scrollTop), 0, "仍在协议开头");
      const before = JSON.stringify(c.mock.state.config);
      await p.tap('[data-wl="quit"]');
      await p.waitForSelector(".k-page-state");
      t.eq(JSON.stringify(c.mock.state.config), before, "未保存设置");
    });
  },
};
