"use strict";

const { scenes, visit } = require("../scenes");
const { audit } = require("./narrow");
const { checkLayout } = require("./language-layout");

module.exports = {
  "联机面板在说明、标签和 IPv6 地址换行时保留全部内容": async t => {
    for (const scene of scenes("^network/(linux|tags)$")) {
      await visit(t.browser, scene, { width: 1280, lang: "fr" }, async page => {
        t.eq(await audit(page, { root: ".np-root", minTap: 0 }), [], scene.name);
        t.eq(await page.evaluate(() => window.__mdLanguageTest.misses), [], scene.name);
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

  "外语的隧道状态较长时节点标签换到下一行，仍放不下的由悬停给出全名": async t => {
    // 这台服务器装得了语音模组，游戏隧道卡只占左边一半多，卡头最窄。
    const inst = "机械动力整合包";
    const open = (lang, nodeName) => visit(t.browser, {
      hash: "#/inst/" + encodeURIComponent(inst) + "/net", ready: ".nt-voice-card",
      state: { accounts: { openfrp: { state: "connected" } }, tunnels: [{ id: "game", name: "game", provider: "openfrp", purpose: "game",
        proxyId: "42", nodeId: 17, nodeName, boundInstance: inst, running: false, online: false, autoStart: true, lastError: "timeout" }] },
    }, { width: 1280, lang }, async p => {
      t.eq(await checkLayout(p, ".nt-bound"), [], `${lang} ${nodeName}`);
      return p.locator(".nt-node-tag").evaluate(tag => {
        const box = el => el.getBoundingClientRect();
        const name = tag.parentElement.querySelector(".nt-voice-nm");
        return {
          clipped: tag.scrollWidth > tag.clientWidth + 1, tip: tag.dataset.tip || "",
          below: box(tag).top >= box(name).bottom, oneLine: name.offsetHeight <= parseFloat(getComputedStyle(name).lineHeight) + 1,
        };
      });
    });
    for (const lang of ["en", "de", "fr"]) {
      t.eq(await open(lang, "镇江多线"), { clipped: false, tip: "", below: true, oneLine: true }, lang);
    }
    const long = "Shanghai-Telecom-Backbone-Premium-01-Extended";
    t.eq(await open("de", long), { clipped: true, tip: "#17 " + long, below: true, oneLine: true }, "超长的节点名");
    // 简体中文保持原来的一行，也不增加悬停。
    const zh = await open(undefined, long);
    t.eq([zh.below, zh.tip], [false, ""], "简体中文");
  },
};
