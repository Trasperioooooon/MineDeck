"use strict";
const { visit, scenes, snapshot } = require("../scenes");
const { differences } = require("../scenes/compare");
const { leaks } = require("./pseudo");

const files = page => page.evaluate(() => performance.getEntriesByType("resource").map(e => new URL(e.name).pathname)
  .filter(p => /\/(locales\/|core\/i18n\.js)/.test(p)));
// 主导航先于首页和助手模块挂载。等两者都就绪再切入口，否则 WebKit 会取消上一次的模块请求。
const ready = page => page.waitForFunction(() =>
  document.querySelector("#dock [data-dock=new]") && document.querySelector("#assistant-root") &&
  !!document.querySelector(".hm-hd, .hm-hero"));

module.exports = {
  "默认关闭、显式开关、两个入口和首帧语言": async t => {
    const first = ctx => ctx.addInitScript(() => {
      Object.defineProperty(navigator, "languages", { value: ["bad_tag", "zh-Hant-TW", "de-AT"] });
      document.addEventListener("readystatechange", () => { window.firstLang ??= document.documentElement.lang; });
    });
    const p = await t.open("#/", { path: "/next/", setup: first });
    await ready(p);
    t.eq(await p.evaluate(() => firstLang), "zh-CN", "关闭时首帧");
    t.eq(await files(p), [], "关闭时不加载语言模块和词包");
    await p.goto(t.url("/next/?i18n=1#/"));
    await ready(p);
    t.eq(await p.evaluate(async () => [firstLang, (await import("./js/core/i18n.js")).locale]), ["de", "de-AT"], "自动匹配并保留地区");
    const requests = await files(p);
    t.eq(requests.slice(0, 2), ["/next/js/core/i18n.js", "/next/js/locales/de/shell.js"], "先加载外壳");
    t.eq(requests.slice(2).sort(), ["detail", "home", "install"].map(pack => `/next/js/locales/de/${pack}.js`), "首页及后端消息词包");
    await p.goto(t.url("/#/"));
    await ready(p);
    t.eq(await p.locator("#dock").getAttribute("aria-label"), "Hauptnavigation", "同源保留试验");
    await p.goto(t.url("/?i18n=0#/"));
    await ready(p);
    t.eq(await files(p), [], "关闭后恢复原请求");
    t.eq(await p.evaluate(() => [document.documentElement.lang, localStorage.amh_i18n]), ["zh-CN", "0"], "关闭优先");
    const zh = await t.open("#/", { lang: "zh-CN" });
    await ready(zh);
    t.eq((await files(zh)).filter(p => p.includes("/locales/")), [], "简体没有词包");
  },

  "六语匹配、数量、节点、后端参数和重试": async t => {
    const p = await t.open("#/", { lang: "en", host: true, boot: "language-test" });
    await ready(p);
    const result = await p.evaluate(async () => {
      const m = await import("./js/core/i18n.js");
      const langs = [["zh-TW"], ["zh-Hant", "fr-CA"], ["zh-SG"], ["ru"], ["ja-JP"], ["ko-KR"], ["zh-Hans"]].map(value => {
        Object.defineProperty(navigator, "languages", { value, configurable: true });
        return m.resolveLanguage("auto").lang;
      });
      const raw = "<i>{count}</i>";
      const icon = document.createElement("button");
      const nodes = m.trNodes("unknown", "前{icon}后", { icon });
      const fallback = msg => m.msgText(msg, "原文");
      return [langs, m.tr("toast.queued", "", { count: 1 }), m.tr("toast.queued", "", { count: 12000 }),
        m.tr("nav.position", "", { step: "12345", total: raw }), nodes[1] === icon,
        fallback(null), fallback({ id: "bad" }), fallback({ id: "toast.queued", args: {} }),
        fallback({ id: "toast.offline", args: { what: { id: "bad" } } }),
        fallback({ id: "toast.offline", args: { what: { id: "request.server.tooLarge", args: { maxSize: { bytes: 1024 } } } } }),
        document.querySelector("#splash").getAttribute("aria-label"),
        fallback({ id: "welcome.heading" }), window.__mdLanguageTest.misses.slice(-1)];
    });
    t.eq(result.slice(0, 9), [["zh-CN", "fr", "zh-CN", "en", "ja", "ko", "zh-CN"], "1 more notification", "12,000 more notifications",
      "Step 12345 of <i>{count}</i>", true, "原文", "原文", "原文", "原文"], "不重新解释参数");
    t.ok(result[9].includes("1.0 KB"), "嵌套消息的字节数");
    t.eq(result[10], "MineDeck is starting", "启动画面");
    t.eq(result.slice(11), ["原文", ["welcome.heading"]], "词包没声明：显示原文，用例里能查到");
    t.allowStatus(503);
    await p.route("**/locales/en/welcome.js", r => r.fulfill({ status: 503 }), { times: 1 });
    const load = () => p.evaluate(async () => {
      const m = await import("./js/core/i18n.js");
      await m.loadPacks(["welcome"]);
      return m.tr("welcome.heading", "欢迎使用 MineDeck");
    });
    t.eq(await load(), "欢迎使用 MineDeck", "词包失败保留原文");
    t.eq(await load(), "Welcome to MineDeck", "再次进入重试");
  },

  "首屏的外壳词包没加载上，换页时再试": async t => {
    t.allowStatus(503);
    let asked = 0;
    const p = await t.open("#/", { lang: "en",
      setup: ctx => ctx.route("**/locales/en/shell.js*", r => (asked++ ? r.fallback() : r.fulfill({ status: 503 }))) });
    await ready(p);
    await t.until(() => asked === 2, "装第一页时重试一次");
    t.eq(await p.evaluate(async () => (await import("./js/core/i18n.js")).tr("shell.close", "关闭")), "Close", "之后的外壳文字用译文");
    await p.goto(t.url("/#/toolbox"));
    await p.waitForTimeout(200);
    t.eq(asked, 2, "加载上以后不再请求");
  },

  "共用场景的伪语言、漏译和中文差异": async t => {
    const [scene] = scenes("^shell/dock$");
    await visit(t.browser, scene, { width: 390, lang: "pseudo" }, async page => {
      t.eq(await page.locator("#dock").getAttribute("aria-label"), "⟦主导航～～⟧", "加长四成并取整");
      t.eq(await leaks(page, scene.root), [], "底部导航无漏译");
      const before = await snapshot(page, scene);
      await page.locator("#dock a").first().evaluate(el => {
        el.setAttribute("aria-label", "漏译");
        el.dataset.tip = "漏译";
        el.style.transform = "translateX(1px)";
      });
      const changed = differences(before, await snapshot(page, scene)).map(d => d.field);
      for (const field of ["names", "tips", "controls", "aria"]) t.ok(changed.includes(field), field);
      t.ok((await leaks(page, scene.root)).length >= 2, "能发现标记外的汉字");
    });
  },
};
