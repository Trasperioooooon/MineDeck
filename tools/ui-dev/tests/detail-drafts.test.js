"use strict";

const { scenes, visit } = require("../scenes");
const { checkDraft } = require("./drafts");

module.exports = {
  "详情页侧栏、启动步骤和 IPv6 地址完整可读": async t => {
    for (const scene of scenes("^detail/(starting|settings|ipv6|port)$")) {
      const width = scene.name === "settings" ? 1280 : 320;
      await visit(t.browser, scene, { width }, async page => {
        const { issues, changed } = await checkDraft(page, scene, "fr");
        t.ok(changed > 0, "试排了详情页文案");
        t.eq(issues, [], scene.name);
        if (scene.name === "settings") {
          t.eq(await page.locator(".in-snav").evaluate(el => el.offsetWidth), 200, "侧栏宽度不变");
          const aligned = await page.locator(".in-snav").evaluate(el => {
            const selected = el.querySelector(".in-tab.is-on").getBoundingClientRect();
            const slider = el.querySelector(".k-slide-hl").getBoundingClientRect();
            return Math.abs(selected.top - slider.top) <= 1 && Math.abs(selected.height - slider.height) <= 1;
          });
          t.ok(aligned, "上方分类折行后选中框仍对齐");
          const lines = await page.locator(".in-sub.is-on").evaluate(el => el.offsetHeight > parseFloat(getComputedStyle(el).minHeight));
          t.ok(lines, "启动与内存换行后增高");
        } else if (scene.name === "ipv6") {
          const addr = page.locator(".in-addr-v");
          t.eq(await addr.textContent(), scene.state.tunnels[0].publicAddr, "地址和端口不变");
          t.eq(await addr.locator("span").last().textContent(), "1234]:25565", "端口与最后一组地址相连");
          t.ok(await addr.evaluate(el => el.scrollWidth <= el.clientWidth + 1), "地址在复制键旁完整显示");
        } else if (scene.name === "starting") {
          t.ok(await page.locator(".in-boot-steps").evaluate(el => el.clientHeight > parseFloat(getComputedStyle(el).lineHeight)),
            "启动步骤放不下时换行");
        }
      });
    }
  },

  "停用自建隧道仅在使用同一全局配置时提示语音联动": async t => {
    const name = "生存服 · 朋友";
    for (const same of [true, false]) {
      const game = { id: "game", provider: "custom", purpose: "game", boundInstance: name, autoStart: true, remotePort: 25565 };
      const voice = { ...game, id: "voice", purpose: "voice", serverAddr: same ? "" : "voice.example.invalid" };
      await t.state({ stage3: { frps: { addr: "game.example.invalid", port: 7000, tokenSet: true } }, tunnels: [game, voice] });
      const page = await t.open("#/inst/" + encodeURIComponent(name) + "/net", { reducedMotion: "reduce" });
      await page.click(".np-frpp .k-sw");
      const tip = await page.getAttribute(".np-frps-foot button", "data-tip");
      t.eq(tip.includes("语音隧道"), same, "语音隧道是否联动");
      t.ok(tip.includes("跟随") && tip.includes("游戏隧道"), "说明影响对象及跟随启动设置");
    }
  },
};
