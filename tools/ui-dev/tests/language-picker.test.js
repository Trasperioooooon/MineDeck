"use strict";
const { scenes, visit } = require("../scenes");

async function pick(page, index) {
  await page.click(".lang-open");
  await page.locator("#menus [role=option]").nth(index).click();
}

module.exports = {
  "推迟切换：失败不应用，保存或放弃成功才应用": async t => {
    const page = await t.open("#/settings/appearance", {
      lang: "en", reducedMotion: "reduce",
      setup: ctx => ctx.route("**/js/pages/settings/index.js", r => r.fulfill({
        contentType: "text/javascript", body: `
          import { languagePicker } from "../../core/dom.js";
          export function mount(ctx) {
            window.changes = 2;
            ctx.guard({
              dirty: () => changes,
              save() {
                if (!window.accept) return false;
                changes = 0;
                sessionStorage.setItem("saved", "1");
              },
              discard() { changes = 0; sessionStorage.setItem("discarded", "1"); },
            });
            ctx.el.append(languagePicker());
          }`,
      })),
    });
    await pick(page, 5);
    await page.waitForSelector(".lang-defer");
    const save = ".k-dlg-acts .k-btn-pri";
    await page.click(save);
    await page.waitForSelector(".lang-defer", { state: "detached" });
    t.eq(await page.evaluate(() => [localStorage.amh_lang, changes]), ["en", 2], "保存失败不改变语言和草稿");
    await page.evaluate(() => { window.accept = true; });
    await pick(page, 5);
    await page.click(save);
    await page.waitForSelector('html[lang="de"] .lang-open');
    t.eq(await page.evaluate(() => sessionStorage.saved), "1", "保存成功");
    await pick(page, 4);
    await page.click(".k-dlg-acts .k-btn-sdg");
    await page.waitForSelector('html[lang="ko"] .lang-open');
    t.eq(await page.evaluate(() => sessionStorage.discarded), "1", "明确放弃");
  },

  "存储被拒绝时仅本页生效，云端嵌入始终使用中文": async t => {
    const p = await t.open("#/settings/appearance", { query: "?i18n=1", setup: ctx => ctx.addInitScript(() => {
      Object.defineProperty(window, "localStorage", { get() { throw new Error("Storage unavailable"); } });
    }) });
    await pick(p, 5);
    await p.waitForSelector('html[lang="de"] .lang-open');
    await p.reload();
    await p.waitForSelector('html[lang="zh-CN"] .lang-open');
    const other = await t.open("#/", { lang: "fr" });
    await other.evaluate(() => {
      const frame = document.createElement("iframe");
      frame.src = "./?embed=cloud&i18n=1#/settings/appearance";
      document.body.append(frame);
    });
    const frame = other.frameLocator("iframe").first();
    await frame.locator(".sa-col").first().waitFor();
    t.eq(await frame.locator("html").getAttribute("lang"), "zh-CN", "嵌入的远端页保持简体中文");
    t.eq(await frame.locator(".lang-open").count(), 0, "嵌入页不出现入口");
  },

  "首次引导只在内存中保留勾选和下载源": async t => {
    const [scene] = scenes("^welcome/agreed$");
    await visit(t.browser, scene, { lang: "en", width: 390 }, async (p, c) => {
      const writes = c.mock.writes;
      await pick(p, 5);
      await p.waitForSelector('html[lang="de"] .lang-open');
      t.eq(await p.locator(".wl-agree .k-sw").getAttribute("aria-checked"), "true", "同意选择仍在");
      t.ok(await p.locator('.wl-fields [data-value="mirror"]').evaluate(el => el.classList.contains("is-on") ||
        ["aria-checked", "aria-selected", "aria-pressed"].some(k => el.getAttribute(k) === "true")), "下载源仍在");
      t.eq(c.mock.writes, writes, "没有写设置");
      await p.reload();
      await p.waitForSelector(".wl-agree");
      t.eq(await p.locator(".wl-agree .k-sw").getAttribute("aria-checked"), "false", "没有提前保存同意");
    });
  },

  "引导页换语言：标题栏三键一起换，词包没加载上时可以再选一次": async t => {
    await t.state({ onboarded: false, stage5: { tosVersion: 0 } });
    t.allowStatus(503);
    const p = await t.open("#/", { host: true, lang: "en" });
    await p.waitForSelector(".wl-agree");
    const keys = () => p.$$eval(".tb-wc", els => els.flatMap(el => [el.getAttribute("aria-label"), el.dataset.tip]));
    const before = await keys();
    let refused = 0;
    await p.route("**/locales/de/*.js*", r => (refused++ < 2 ? r.fulfill({ status: 503 }) : r.fallback())); // shell 和 welcome 各失败一次
    await pick(p, 5);
    await p.waitForSelector('html[lang="de"] .lang-open');
    t.ok((await p.textContent(".wl-ht h1")).includes("欢迎使用"), "词包没加载上时显示中文");
    await pick(p, 5);
    await t.until(async () => !(await p.textContent(".wl-ht h1")).includes("欢迎使用"), "再选同一种语言会重试");
    const after = await keys();
    t.eq(after.length, 6, "三键各有读屏名称和悬停提示");
    t.ok(after.every((s, i) => s !== before[i] && !/\p{Script=Han}/u.test(s)), `三键换成德语：${after}`);
  },

  "登录输入未提交时可取消，放弃后才切换": async t => {
    const [scene] = scenes("^login/password$");
    await visit(t.browser, scene, { lang: "fr", width: 360 }, async p => {
      await p.fill(".k-field-in", "draft");
      await pick(p, 3);
      t.eq(await p.locator(".lang-defer strong").textContent(), "日本語", "显示目标语言");
      await p.keyboard.press("Escape");
      await p.waitForSelector(".lang-defer", { state: "detached" });
      t.eq(await p.inputValue(".k-field-in"), "draft", "取消保留输入");
      t.eq(await p.evaluate(() => localStorage.amh_lang), "fr", "取消保留语言");
      await pick(p, 3);
      await p.click(".k-dlg-acts .k-btn-sdg");
      await p.waitForSelector('html[lang="ja"] .lang-open');
      t.eq(await p.inputValue(".k-field-in"), "", "放弃后无旧输入");
    });
  },

  "外观首项和跟随系统保留页面地址，关闭试验后不出现": async t => {
    const p = await t.open("#/settings/appearance", { path: "/next/", query: "?theme=light", lang: "de" });
    await p.waitForSelector(".sa-col > :first-child .lang-open");
    const url = p.url();
    await p.focus(".lang-open");
    await p.keyboard.press("Enter");
    t.eq(await p.locator("#menus [role=option]").count(), 7, "跟随系统与六种自称");
    await p.keyboard.press("Home");
    await p.keyboard.press("Enter");
    await p.waitForSelector('html[lang="zh-CN"] .lang-open');
    t.eq(p.url(), url, "保留地址");
    t.eq(await p.evaluate(() => localStorage.amh_lang), "auto", "恢复跟随系统");
    await p.goto(t.url("/?i18n=0#/settings/appearance"));
    await p.waitForSelector(".sa-col");
    t.eq(await p.locator(".lang-open").count(), 0, "关闭后无入口");
  },
};
