"use strict";

const { scenes, visit } = require("../scenes");
const { checkDraft } = require("./drafts");

module.exports = {
  "联机面板在说明、标签和 IPv6 地址换行时保留全部内容": async t => {
    for (const scene of scenes("^network/(linux|tags)$")) {
      await visit(t.browser, scene, { width: 1280 }, async page => {
        const { changed, issues } = await checkDraft(page, scene, "fr");
        t.ok(changed > 5, "已试排联机初稿");
        t.eq(issues, [], scene.name);
        if (scene.name === "linux") {
          t.ok(await page.evaluate(() => document.querySelector(".np-vnone").getBoundingClientRect().bottom <=
            document.querySelector(".np-pubhint").getBoundingClientRect().top), "两段说明分别占位");
        } else {
          t.ok(await page.locator(".np-nd-r3").first().evaluate(el => el.clientHeight > el.firstElementChild.offsetHeight), "节点标签换行");
        }
      });
    }
    const host = "2001:db8:1234:5678::abcd:9999";
    await t.state({ tunnels: [], headless: true, platform: "linux", publicHost: host });
    const page = await t.open("#/inst/" + encodeURIComponent("生存服 · 朋友") + "/net", { viewport: { width: 320, height: 800 } });
    const addr = page.locator(".np-direct .np-bigaddr-mono");
    t.eq(await addr.textContent(), "[" + host + "]:25565", "换行不插入可复制的空白");
    t.eq(await addr.locator("span").last().textContent(), "9999]:25565", "保留最后一组和端口");
    t.ok(await addr.evaluate(el => el.scrollWidth <= el.clientWidth + 1), "IPv6 地址完整可见");
  },
};
