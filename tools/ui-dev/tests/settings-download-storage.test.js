// 设置 -> 下载与网络（B5-08、B5-09、B5-23）与 存储位置（B5-12、无 Windows Defender 行）。
"use strict";

module.exports = {
  "下载与网络：三项线路即时切换、CurseForge Key 存/清/损坏提示、移除信任站点与清理下载缓存": async t => {
    await t.state({
      cfKey: "",
      cfKeyBroken: true,
      stage5: {
        modSource: "auto",
        updateSource: "auto",
        trustedHosts: [
          { host: "mediafilez.forgecdn.net", scope: "modpack", at: "2026-11-26T10:00:00Z" },
          { host: "edge.forgecdn.net", scope: "modpack", at: "2026-11-20T10:00:00Z" },
        ],
        cache: { core: 612 * 1048576, java: 487 * 1048576, mods: 236 * 1048576 },
      },
    });
    const page = await t.open("#/settings/download", { host: true, theme: "dark" });
    await page.waitForSelector(".sd");

    // 1. 三组线路分段即时切换
    await page.click('[data-line="source"] [data-value="mirror"]');
    await page.click('[data-line="modSource"] [data-value="official"]');
    await page.click('[data-line="updateSource"] [data-value="site"]');
    await t.until(async () => {
      const st = await t.state();
      return st.config.source === "mirror" && st.config.modSource === "official" && st.config.updateSource === "site";
    }, "三组线路切换应即时写入后端配置");

    // 2. CurseForge API Key：初始损坏警告可见，空保存触发条件未满足标红；填入保存后警告消失；点清除弹出确认并清空
    t.eq(await page.evaluate(() => document.querySelector(".sd-warn")?.hidden), false, "损坏的 Key 应显示黄色警告");
    await page.click('[data-sd="save"]', { force: true });
    await t.until(() => page.evaluate(() => document.querySelector(".sd-iw")?.classList.contains("k-held-bad")), "空着点保存应标红输入框");

    await page.fill(".sd-in", "cf-secret-key-999");
    await page.click('[data-sd="save"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sd-warn")?.hidden === true && document.querySelector(".sd-in")?.placeholder.includes("已设置")), "保存 Key 后应清除损坏提示并切换占位字");

    await page.click('[data-sd="clear"]');
    await page.waitForSelector('.k-dlg [data-key="ok"]');
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => document.querySelector('[data-sd="clear"]')?.hidden === true), "确认清除后应隐藏清除按钮");
    await page.waitForSelector(".k-mask", { state: "detached" });

    // 3. B5-08 信任的下载站点：2 条 -> 逐条移除 -> 展示「暂无信任的站点」
    t.eq(await page.$$eval(".sd-tr", els => els.length), 2, "初始应展示 2 个信任站点");
    await page.click('.sd-tr[data-host="mediafilez.forgecdn.net"] [data-sd="untrust"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".sd-tr").length === 1), "移除第一条后应剩 1 条");
    await page.click('.sd-tr[data-host="edge.forgecdn.net"] [data-sd="untrust"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sd-te")?.textContent.includes("暂无信任的站点")), "全部移除后应显示空态");

    // 4. B5-09 下载缓存：显示总占用与分项 -> 清理确认 -> 归零且按钮禁用
    await t.until(() => page.evaluate(() => document.querySelector(".sd-ct")?.textContent.includes("GB")), "应加载缓存总占用（约 1.3 GB）");
    t.ok((await page.textContent(".sd-cp")).includes("核心") && (await page.textContent(".sd-cp")).includes("Java"), "应展示分项大小");
    await page.click('[data-sd="clean"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sd-ct")?.textContent === "0 B"), "清理完成后应归零为 0 B");
    t.eq(await page.getAttribute('[data-sd="clean"]', "aria-disabled"), "true", "缓存为空后清理按钮应禁用");
  },

  "存储位置：跳过 Windows 安全中心行、改路径与撤销、同文件夹提醒、手动/定时保留份数与离开前拦（B5-12）": async t => {
    await t.state({ pickDir: "E:\\MC-Servers" });
    const page = await t.open("#/settings/storage", { theme: "dark" });
    await page.waitForSelector(".ss");

    // 确认不包含 Windows 安全中心排除项
    const fullText = await page.textContent(".ss");
    t.ok(!fullText.includes("安全中心") && !fullText.includes("排除项"), "存储位置页不应包含 Windows 安全中心排除项");

    // 1. 点击服务器存放文件夹 -> pickdir -> 立即生效并弹带「撤销」的提示 -> 点撤销恢复默认
    await page.click('.ss-pb[data-w="servers"]');
    await t.until(() => page.evaluate(() => document.querySelector('.ss-pb[data-w="servers"]')?.textContent.includes("MC-Servers")), "选择新路径后应立即更新显示");
    await page.waitForSelector('.k-toast button:has-text("撤销")');
    await page.click('.k-toast button:has-text("撤销")');
    await t.until(() => page.evaluate(() => document.querySelector('.ss-pb[data-w="servers"]')?.textContent.includes("servers")), "点撤销应恢复原默认文件夹");

    // 2. 更改备份文件夹为和服务器相同 -> 出现黄色同文件夹提醒 -> 点恢复默认还原
    await t.state({ pickDir: "D:\\MineDeck\\servers" });
    await page.click('.ss-pb[data-w="backups"]');
    await t.until(() => page.evaluate(() => document.querySelector(".ss-same")?.hidden === false), "服务器与备份设成同一目录应显示提醒");
    await page.click('[data-ss="reset"][data-w="backups"]');
    await t.until(() => page.evaluate(() => document.querySelector(".ss-same")?.hidden === true), "恢复默认后同目录提醒应收起");

    // 3. 打开程序数据文件夹 -> POST /api/openpath
    await page.click('[data-ss="open"][data-w="base"]');
    await t.until(async () => (await t.state()).lastOpenPath === "D:\\MineDeck", "点击打开按钮应调用 /api/openpath");

    // 4. B5-12 手动/定时备份保留份数：点预设 -> 保存手动；改定时未保存切页触发离开前拦 -> 点保存两处落盘并放行
    await page.click('[data-keep="m"][data-n="24"]');
    await page.click('[data-ss="save"][data-k="m"]');
    await t.until(async () => (await t.state()).config.backupKeep === 24, "点击手动保存应更新 backupKeep=24");

    await page.click('[data-keep="s"][data-n="72"]');
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".k-mask:not(.is-leave) .k-dlg");
    t.ok((await page.textContent(".k-mask:not(.is-leave) .k-dlg-title")).includes("未保存"), "未保存定时保留份数切页应触发离开前拦");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="save"]');
    await page.waitForSelector(".sa");
    t.eq((await t.state()).config.scheduledBackupKeep, 72, "在离开前拦点击保存应写入 scheduledBackupKeep=72");
  },
};
