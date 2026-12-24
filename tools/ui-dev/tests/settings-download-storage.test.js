// 设置 -> 下载与网络（B5-08、B5-09、B5-23）与 存储位置（B5-12；浏览器里打开时没有 Windows 安全中心排除项那一行，窗口版的见 defender.test.js）。
"use strict";

module.exports = {
  "Linux：存储位置的两个存放文件夹只显示路径、点了不弹选择框，底下说放在数据目录里，也没有打开文件夹的键": async t => {
    let picks = 0;
    await t.state({ platform: "linux", headless: true, base: "/var/lib/minedeck" });
    const page = await t.open("#/settings/storage", {
      setup: async ctx => { ctx.on("request", r => { if (new URL(r.url()).pathname === "/api/pickdir") picks++; }); },
    });
    await page.waitForSelector(".ss");
    for (const [w, note] of [["servers", "Linux 版的服务器放在数据目录里"], ["backups", "Linux 版的备份放在数据目录里"]]) {
      const box = `.ss-pb[data-w="${w}"]`;
      await t.until(() => page.evaluate(b => !document.querySelector(b)?.classList.contains("is-pick"), box), `${w}：框不当按钮`);
      const attrs = await page.$eval(box, el => [el.getAttribute("role"), el.getAttribute("tabindex")]);
      t.eq(attrs, [null, null], `${w}：框不当按钮、Tab 不到`);
      t.eq(await page.$eval(box, el => el.parentElement.querySelector(".k-field-note")?.textContent), note, `${w}：框底下说为什么点不了`);
      t.eq(await page.locator(`${box} [data-ss="open"]`).count(), 0, `${w}：打开文件夹的键整颗不在页面里`);
      await page.click(box);
    }
    await page.waitForTimeout(200);
    t.eq(picks, 0, "Linux 上点了也不调 /api/pickdir");
    t.eq(await page.locator('[data-ss="open"]').count(), 0, "程序数据文件夹那一行也没有打开文件夹的键（整页一颗都没有）");
  },

  "Windows：存储位置三行都有打开文件夹的键，位置照旧（路径后面、「恢复默认」前面）": async t => {
    const page = await t.open("#/settings/storage");
    await page.waitForSelector(".ss");
    const order = await page.$$eval(".ss-pb[data-w]", els => els.map(el => [el.dataset.w, [...el.children].map(c => c.dataset.ss || c.tagName.toLowerCase())]));
    t.eq(order, [
      ["servers", ["svg", "b", "open", "reset"]],
      ["backups", ["svg", "b", "open", "reset"]],
      ["base", ["svg", "b", "open"]],
    ], "三行的键和顺序");
  },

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
    // Java 走几家高校镜像站，不止清华一家：字段名和两个选项的悬停都要这样说
    const srcTips = await page.evaluate(() => [".sd-lb [data-tip]", '[data-value="auto"]', '[data-value="mirror"]']
      .map(s => document.querySelector(`[data-line="source"] ${s}`)?.dataset.tip || ""));
    t.ok(srcTips[0].includes("Java 经国内高校镜像站下载；") && srcTips[1].includes("Java 优先使用国内高校镜像站。")
      && srcTips[2].startsWith("仅使用 BMCLAPI 与国内高校镜像站（"), "「服务端核心与 Java」的说明：" + JSON.stringify(srcTips));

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
    t.eq(
      (await page.textContent(".k-dlg-body")).trim(),
      "清除后，导入 CurseForge 格式的整合包时将无法自动下载模组，需要时可重新填写。",
      "清除 CurseForge Key 确认框正文应与草图一致",
    );
    await page.click('.k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => document.querySelector('[data-sd="clear"]')?.hidden === true), "确认清除后应隐藏清除按钮");
    await page.waitForSelector(".k-mask", { state: "detached" });
    t.eq(await page.locator(".k-toast:not(.is-err)").count(), 0, "清除 Key 成功后不应弹成功提示");

    // 3. B5-08 信任的下载站点：2 条 -> 逐条移除 -> 展示「暂无信任的站点」
    t.eq(await page.$$eval(".sd-tr", els => els.length), 2, "初始应展示 2 个信任站点");
    await page.click('.sd-tr[data-host="mediafilez.forgecdn.net"] [data-sd="untrust"]');
    await t.until(() => page.evaluate(() => document.querySelectorAll(".sd-tr").length === 1), "移除第一条后应剩 1 条");
    await page.click('.sd-tr[data-host="edge.forgecdn.net"] [data-sd="untrust"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sd-te")?.textContent.includes("暂无信任的站点")), "全部移除后应显示空态");

    // 4. B5-09 下载缓存：按钮文本精确为「清理」（无 null）、确认框与草图一致 -> 清理归零
    await t.until(() => page.evaluate(() => document.querySelector(".sd-ct")?.textContent.includes("GB")), "应加载缓存总占用（约 1.3 GB）");
    t.eq(await page.evaluate(() => document.querySelector('[data-sd="clean"]')?.textContent.trim()), "清理", "清理按钮文本应恰好为「清理」（不能出现 null）");
    t.ok((await page.textContent(".sd-cp")).includes("核心") && (await page.textContent(".sd-cp")).includes("Java"), "应展示分项大小");
    await page.click('[data-sd="clean"]');
    await page.waitForSelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    const cleanDlg = await page.evaluate(() => ({
      body: document.querySelector(".k-mask:not(.is-leave) .k-dlg-body")?.textContent || "",
      ok: document.querySelector('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]')?.textContent.trim() || "",
    }));
    t.ok(cleanDlg.body.includes("将删除全部下载缓存"), "清理缓存确认框正文应与草图一致：" + cleanDlg.body);
    t.eq(cleanDlg.ok, "清理", "清理缓存确认键名应为「清理」");
    await page.click('.k-mask:not(.is-leave) .k-dlg [data-key="ok"]');
    await t.until(() => page.evaluate(() => document.querySelector(".sd-ct")?.textContent === "0 B"), "清理完成后应归零为 0 B");
    t.eq(await page.getAttribute('[data-sd="clean"]', "aria-disabled"), "true", "缓存为空后清理按钮应禁用");
  },

  "下载与网络：缓存读取失败照实显示「读取失败」而不显示 0 B 或已清空": async t => {
    t.allowErrors = true;
    const page = await t.open("#/settings/download", {
      theme: "dark",
      setup: async ctx => {
        await ctx.route("**/api/cache", r => r.fulfill({
          status: 500,
          contentType: "application/json",
          body: JSON.stringify({ ok: false, error: "io error" }),
        }));
      },
    });
    await page.waitForSelector(".sd");
    await t.until(() => page.evaluate(() => document.querySelector(".sd-ct")?.textContent === "读取失败"), "缓存读错应显示「读取失败」");
    const tip = await page.evaluate(() => document.querySelector('[data-sd="clean"]')?.dataset.tip || "");
    t.ok(!tip.includes("缓存已清空"), "缓存读错时悬停不应写「缓存已清空」：" + tip);
  },

  "存储位置：跳过 Windows 安全中心行、改路径与跨分类撤销、同文件夹提醒、手动/定时保留份数与离开前拦（B5-12）": async t => {
    await t.state({ pickDir: "E:\\MC-Servers" });
    const page = await t.open("#/settings/storage", { theme: "dark" });
    await page.waitForSelector(".ss");

    // 浏览器里打开（不是窗口版）：没有 Windows 安全中心排除项那一行；两颗保存按钮文字精确为「保存」
    const fullText = await page.textContent(".ss");
    t.ok(!fullText.includes("安全中心") && !fullText.includes("排除项"), "浏览器里打开时存储位置页不应有 Windows 安全中心排除项（只有窗口版有）");
    const saveTexts = await page.$$eval('[data-ss="save"]', els => els.map(e => e.textContent.trim()));
    t.eq(saveTexts, ["保存", "保存"], "存储位置页两颗保存按钮文本应恰好为「保存」（不含 null）");

    // 1. 改存放文件夹 -> 切到别的分类 -> 点提示上的「撤销」-> 后端配置还原为空
    await page.click('.ss-pb[data-w="servers"]');
    await t.until(() => page.evaluate(() => document.querySelector('.ss-pb[data-w="servers"]')?.textContent.includes("MC-Servers")), "选择新路径后应立即更新显示");
    await page.waitForSelector('.k-toast button:has-text("撤销")');
    await page.click('.st-nav-item[data-sec="appearance"]');
    await page.waitForSelector(".sa");
    await page.click('.k-toast button:has-text("撤销")');
    await t.until(async () => !(await t.state()).config.serversDir, "切分类后点击撤销应把后端 serversDir 还原为空");

    // 切回存储位置页继续测其余项
    await page.click('.st-nav-item[data-sec="storage"]');
    await page.waitForSelector(".ss");

    // 2. 更改备份文件夹为和服务器相同 -> 出现草图原话同文件夹提醒 -> 点恢复默认弹「已恢复默认…」
    await t.state({ pickDir: "D:\\MineDeck\\servers" });
    await page.click('.ss-pb[data-w="backups"]');
    await t.until(() => page.evaluate(() => document.querySelector(".ss-same")?.hidden === false), "服务器与备份设成同一目录应显示提醒");
    t.eq((await page.textContent(".ss-same")).trim(), "服务器与备份共用同一文件夹", "同文件夹提醒文案应与草图一致");
    // 先关闭右上角撤销提示，免得遮挡备份路径框的恢复默认键
    if (await page.locator(".k-toast-x").count()) {
      await page.click(".k-toast-x");
      await t.until(() => page.evaluate(() => document.querySelectorAll(".k-toast").length === 0), "关闭前一条撤销提示");
    }
    await page.click('[data-ss="reset"][data-w="backups"]');
    await t.until(() => page.evaluate(() => document.querySelector(".ss-same")?.hidden === true), "恢复默认后同目录提醒应收起");
    await t.until(() => page.evaluate(() => [...document.querySelectorAll(".k-toast-msg")].some(el => el.textContent.includes("已恢复默认备份存放文件夹"))), "恢复默认提示应使用「已恢复默认…」");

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
