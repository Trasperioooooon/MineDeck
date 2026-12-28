// Linux 无界面版（作者 12-16 定）：弹不出选文件夹的框、打不开服务器上的文件夹，这些键在 Linux 上不出现（不是置灰）。
// 这里是跨页的冒烟：挨页打开，查没有这类键、页面没报错（藏掉以后那一处没留下点了会出错的半截）。
// 各页细的说法（存放路径、接管页、页头菜单、控制台、音乐共享……）在各自页面的测试文件里。
"use strict";

const instUrl = (name, tail = "") => `#/inst/${encodeURIComponent(name)}${tail ? "/" + tail : ""}`;

// 页面上看得见的、跟选文件夹或打开文件夹有关的键（按无障碍名或字认）
const folderKeys = page => page.evaluate(() => {
  const RE = /打开.*文件夹|选择.*文件夹|浏览|选文件夹|存入本机文件夹|保存至本机文件夹|从文件夹批量匹配/;
  return [...document.querySelectorAll('button, [role="button"]')]
    .filter(el => el.offsetParent !== null || el.getClientRects().length)
    .map(el => (el.getAttribute("aria-label") || el.textContent || "").trim())
    .filter(s => RE.test(s));
});

module.exports = {
  "Linux 冒烟：世界、模组、AI 伙伴、导入地图、工具箱各页没有选文件夹和打开文件夹的键，也不报错": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const pages = [
      [instUrl("生存服 · 朋友", "world/backups"), ".wd-bk .wd-row"],
      [instUrl("机械动力整合包", "world/map"), ".wd-home"],
      [instUrl("机械动力整合包", "addons"), ".ad-row"],
      ["#/import/map", "#imp-map-path"],
      ["#/toolbox/skin", ".tb-aside"],
      ["#/toolbox/serverpack", ".tb-sp1"],
    ];
    for (const [hash, ready] of pages) {
      const page = await t.open(hash);
      await page.waitForSelector(ready);
      await page.waitForTimeout(150); // 底下那条（工具箱的存放框）是数据回来以后才画的
      t.eq(await folderKeys(page), [], `${hash}：不该有选文件夹或打开文件夹的键`);
    }

    // 世界两页：右上角那颗没了，标题也不再给它让位
    const world = await t.open(instUrl("机械动力整合包", "world/map"));
    await world.waitForSelector(".wd-home");
    t.eq(await world.locator(".wd-fd, .wd-hd.has-fd").count(), 0, "换地图页不留右上角的空位");
    t.eq(await world.locator(".wd-prow input").count(), 1, "换地图页的路径框照样在");

    // 导入地图：路径框的提示不再说「点右侧选择文件夹」
    const map = await t.open("#/import/map");
    await map.waitForSelector("#imp-map-path");
    t.eq(await map.getAttribute("#imp-map-path", "placeholder"), "输入服务器上地图文件夹的完整路径", "导入地图的路径框提示");

    // 导出整合包第 3 步：底条只有说明，没有「同时保存至本机文件夹」的框
    const mp = await t.open("#/toolbox/mrpack");
    await t.until(() => mp.locator(".tb-mp1").isVisible(), "导出整合包第 1 步");
    await mp.click('.k-seg-opt[data-value="instance"]');
    await mp.click(".tb-nav .wbtn-next");
    await t.until(() => mp.locator(".tb-mp3").isVisible(), "导出整合包第 3 步");
    await mp.waitForSelector(".tb-mp3 .tb-msg", { state: "attached" });
    t.eq(await mp.locator(".tb-pathf").count(), 0, "导出整合包没有本机保存文件夹的框");
    t.eq(await folderKeys(mp), [], "导出整合包第 3 步不该有选文件夹的键");

    // AI 伙伴：「好友的客户端」那一栏没有打开 mods 文件夹的键
    const cpn = await t.open(instUrl("机械动力整合包", "ext/companion"));
    await cpn.waitForSelector('.ex-cpn .ex-top .k-seg-opt[data-value="inst"]');
    await cpn.click('.ex-cpn .ex-top .k-seg-opt[data-value="inst"]');
    await cpn.waitForSelector('.ex-col .ex-t:has-text("好友的客户端")');
    t.eq(await cpn.locator('[data-act="cp-opendir"]').count(), 0, "AI 伙伴没有打开 mods 文件夹的键");
  },

  "Linux：「仅本机」的说法在嵌入模式外仍说「经 SSH 转发打开的管理页」（localOnly 只改说法不碰判断）": async t => {
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const page = await t.open("#/");
    await page.waitForSelector("#pages > .pg", { state: "attached" });
    const r = await page.evaluate(async () => {
      const { env, localOnly } = await import("./js/core/env.js");
      return {
        isEmbed: env.isEmbed, isLinux: env.isLinux,
        a: localOnly("changePath"),
        old: localOnly("公网地址仅支持在本机修改，或由远程管理员修改"),
        b: localOnly("pending"),
        c: localOnly("java"),
      };
    });
    t.eq([r.isEmbed, r.isLinux], [false, true], "普通页面不是嵌入模式");
    t.eq(r.old, "公网地址仅支持在经 SSH 转发打开的管理页里修改，或由远程管理员修改", "兼容穿透设置页");
    t.eq(r.a, "更改存放路径仅支持在经 SSH 转发打开的管理页里操作", "说法照旧");
    t.eq(r.b, "远程管理仅可查看清单；处理文件请在经 SSH 转发打开的管理页里操作。", "说法照旧");
    t.eq(r.c, "仅支持在经 SSH 转发打开的管理页里操作（在服务器上运行 minedeck url 查看地址）", "整句照旧");
  },
};
