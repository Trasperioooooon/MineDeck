// 服务器详情页 →「设置 → 代理配置」。
"use strict";

const instUrl = (name, tail = "") => `#/inst/${encodeURIComponent(name)}${tail ? "/" + tail : ""}`;

module.exports = {
  "Velocity 能打开并保存主配置，只列出一层插件配置": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px-ed");
    t.ok((await page.textContent(".px-note")).includes("不能上传、删除"), "写明不是文件管理器");
    const chips = await page.evaluate(() => [...document.querySelectorAll(".px-files .st-chip")].map(b => b.dataset.px));
    t.eq(chips, ["velocity.toml", "forwarding.secret", "plugins/ViaVersion/config.yml"], "主配置加上一层插件配置，更深的不列");
    t.ok((await page.inputValue(".px-ed")).includes('bind = "0.0.0.0:25577"'), "打开 velocity.toml");

    const ed = page.locator(".px-ed");
    await ed.fill('bind = "0.0.0.0:25580"\nmotd = "大厅"\n');
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.lastProxyCfg && t.mock.state.lastProxyCfg.path === "velocity.toml", "应提交这份配置");
    t.eq(t.mock.state.lastProxyCfg.mode, "replace", "整份替换");
    t.ok(t.mock.state.lastProxyCfg.content.includes("25580"), "新的监听端口写进去了");
    await t.until(async () => (await page.locator(".k-sbar.is-dirty").count()) === 0, "保存后不再算未保存");
    t.eq(t.mock.state.lastProxyCfg.ack, false, "普通配置不用确认");
  },

  "保存转发密钥要先确认，取消不写入": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector('.px-files .st-chip[data-px="forwarding.secret"]');
    await page.click('.px-files .st-chip[data-px="forwarding.secret"]');
    await t.until(async () => (await page.inputValue(".px-ed")).includes("secret-from-velocity"), "打开转发密钥");
    await page.fill(".px-ed", "new-secret-value\n");
    await page.click(".k-sbar-save");
    await page.waitForSelector("#dialogs .k-dlg");
    t.ok((await page.textContent("#dialogs .k-dlg")).includes("保存转发密钥"), "先问一句");
    await page.click('#dialogs .k-dlg button:has-text("取消")');
    await t.until(async () => (await page.locator("#dialogs .k-dlg").count()) === 0, "取消关掉确认框");
    t.eq(t.mock.state.lastProxyCfg, null, "取消不应写入");
    await page.click(".k-sbar-save");
    await page.click('#dialogs .k-dlg .k-btn-dgr:has-text("确认保存")');
    await t.until(() => t.mock.state.lastProxyCfg && t.mock.state.lastProxyCfg.path === "forwarding.secret", "确认后才保存");
    t.eq(t.mock.state.lastProxyCfg.ack, true, "确认以后带上 ack");
    t.ok(t.mock.state.lastProxyCfg.content.includes("new-secret-value"), "新密钥写进去了");
  },

  "还没有主配置时说明要等第一次启动，远程管理写明能改不能开文件夹": async t => {
    t.allowErrors = true; // 还没有的主配置会去读一次，接口按原来的约定回 404，浏览器控制台会记一条
    await t.state({
      local: false,
      proxyCfg: { "群组代理": { "forwarding.secret": "only\n" } },
    });
    const page = await t.open(instUrl("群组代理", "settings/proxy"));
    await page.waitForSelector(".px");
    t.ok((await page.textContent(".px")).includes("还没有 velocity.toml"), "缺文件时说明第一次启动后生成");
    t.ok((await page.textContent(".px")).includes("正在远程管理"), "远程管理说明可以改配置、不能打开文件夹");
    t.eq(await page.locator(".px-ed").count(), 0, "还没有的文件不给一个空编辑器");
    const other = t.errors.filter(e => !String(e).includes("404"));
    t.eq(other, [], "除了还没有的配置文件，不该有别的报错");
  },

  "浅色主题下编辑框的字和底色分得开": async t => {
    const page = await t.open(instUrl("群组代理", "settings/proxy"), { theme: "light" });
    await page.waitForSelector(".px-ed");
    const ratio = await page.evaluate(() => {
      const cs = getComputedStyle(document.querySelector(".px-ed"));
      const nums = c => (String(c).match(/\d+/g) || []).slice(0, 3).map(Number);
      const lin = v => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; };
      const L = c => 0.2126 * lin(c[0]) + 0.7152 * lin(c[1]) + 0.0722 * lin(c[2]);
      const a = L(nums(cs.color));
      const b = L(nums(cs.backgroundColor));
      return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
    });
    t.ok(ratio >= 4.5, "对比度应至少 4.5，实际 " + ratio);
  },

  "游戏服的设置里没有代理配置": async t => {
    const page = await t.open(instUrl("生存服 · 朋友", "settings/proxy"));
    await page.waitForSelector(".st-cm, .rw, .st-jv");
    t.eq(await page.locator('.in-sub[data-sub="proxy"]').count(), 0, "游戏服不出现代理配置");
    t.ok(!decodeURIComponent(await page.evaluate(() => location.hash)).endsWith("/settings/proxy"), "用不了的地址会离开代理配置");
  },
};
