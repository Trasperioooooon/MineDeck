// 服务器详情页 →「设置 → 启动与内存」测试（B4-01 / B4-19 / B4-20 / B4-21 / C3 / C6 / A6 / A7）。
"use strict";

const jvmUrl = name => `#/inst/${encodeURIComponent(name)}/settings/jvm`;

module.exports = {
  "内存硬上限、B4-01 路径框、B4-19 堆内存标红、Aikar 预设、启动参数预览与 B4-20 换构建": async t => {
    await t.state({
      stage3: { ramMb: 16384, availMb: 8192 },
      stage4: { active: true },
    });

    const page = await t.open(jvmUrl("机械动力整合包"));
    await page.waitForSelector(".st-jv");

    // 1280×800 无外层竖向滚动条
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.eq(overflow, false, "1280×800 下不应出现外层竖向滚动条");

    // B4-01 服务器文件夹路径框分段显示 + 复制按钮存在
    t.ok((await page.textContent(".st-path .tl")).includes("create-pack"), "路径框末尾保留文件夹名");
    t.ok(await page.locator('.st-path button[aria-label="复制服务器文件夹路径"]').count() > 0, "路径框附带复制按钮");

    // B4-19：在底部参数框输入 -Xmx4G 应标红提示「请在左侧设置内存」并阻止加入
    const initCount = await page.locator(".st-jr").count();
    await page.fill(".st-jadd input", "-Xmx4G");
    await page.press(".st-jadd input", "Enter");
    t.ok(await page.evaluate(() => document.querySelector(".st-jadd").classList.contains("is-bad")), "-Xmx4G 触发标红");
    t.ok((await page.textContent(".st-jadd .st-msg")).includes("请在左侧设置内存"), "提示请在左侧设置内存");
    t.eq(await page.locator(".st-jr").count(), initCount, "被拦截的 -Xmx 不应加入参数列表");
    t.ok(!(await page.textContent(".st-jlist")).includes("-Xmx4G"), "列表中不含 -Xmx4G");

    // 清空后添加合法参数，再点击行内编辑改为 -XX:MaxHeapSize=6G 触发标红与保存拦截
    await page.fill(".st-jadd input", "-XX:+UseStringDeduplication");
    await page.press(".st-jadd input", "Enter");
    await t.until(async () => (await page.locator(".st-jr").count()) === initCount + 1, "添加合法 JVM 参数成功");
    await page.click(".st-jr:last-child .st-jt");
    await page.fill(".st-jr:last-child .st-jin", "-XX:MaxHeapSize=6G");
    await page.press(".st-jr:last-child .st-jin", "Enter");
    t.ok(await page.evaluate(() => document.querySelector(".st-jr:last-child").classList.contains("is-bad")), "行内改写堆内存参数标红");
    t.eq(await page.locator(".k-sbar-save").getAttribute("aria-disabled"), "true", "含非法参数时保存键置灰拦截");
    // Esc 恢复行内编辑
    await page.press(".st-jr:last-child .st-jin", "Escape");
    t.eq(await page.locator(".st-jr.is-bad").count(), 0, "Esc 取消后解除标红");

    // 套用 Aikar's Flags 并打开实际启动参数预览浮层
    await page.click(".st-aik");
    t.ok(await page.evaluate(() => document.querySelector(".st-aik").classList.contains("is-has")), "Aikar 按钮切为已套用态");
    t.ok((await page.locator(".st-jr").count()) >= 15, "展开全套 Aikar 参数");
    await page.click('.st-hb[data-act="preview"]');
    await page.waitForSelector(".st-pvp .st-pvt .st-a");
    t.ok((await page.textContent(".st-pvp .st-pvt")).includes("-XX:+UseG1GC"), "实际启动参数浮层包含 Aikar 参数");
    await page.keyboard.press("Escape");

    // B4-20：停服下切换构建并保存
    await page.click(".st-build");
    await page.waitForSelector(".k-menu .k-menu-it");
    await page.click('.k-menu .k-menu-it:has-text("231")');
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.stage4.lastBuildSet && t.mock.state.stage4.lastBuildSet.build === "231", "提交 PUT /api/instances/{name}/build 切换构建");

    // 点击端口按钮跳到「设置 → 常用」并聚焦 server-port
    await page.click(".st-port");
    await page.waitForSelector('.st-cm [data-k="server-port"] input');
    await t.until(async () => await page.evaluate(() => document.activeElement === document.querySelector('.st-cm [data-k="server-port"] input')), "点击端口跳到常用设置并聚焦 server-port");
  },

  "B4-21 低于 minJava 置灰、A7 模组服高版本 Java 标黄不阻断与 C3 损坏便携 Java 检查重下（浅色主题）": async t => {
    const brokenPath = "D:\\MineDeck\\runtimes\\java-17\\bin\\java.exe";
    await t.state({
      stage4: { active: true },
      stage5: {
        javaBrokenPaths: { [brokenPath]: "运行 java -version 失败：缺少 jvm.dll" },
      },
    });

    const page = await t.open(jvmUrl("机械动力整合包"), { theme: "light" });
    await page.waitForSelector(".st-jv");

    // C3：初次加载自动触发 POST /api/javas/check，检查不通过后标红并出现「重新下载 Java 17」
    await page.waitForSelector(".st-jv-hint.is-err");
    t.ok((await page.textContent(".st-jv-hint.is-err")).includes("缺少 jvm.dll"), "显示 C3 Java 检查失败原因");
    await page.click(".st-jv-redl-inline");
    await t.until(async () => (await page.locator(".st-jv-hint.is-err").count()) === 0, "重新下载 Java 17 成功后清除错误提示");

    // 打开 Java 下拉：Forge 1.20.1 最低要求 Java 17，Java 8 / 11 / 16 应置灰不可选（B4-21）
    await page.click(".st-java");
    await page.waitForSelector(".st-jmenu");
    t.eq(await page.locator('.st-jit[data-major="8"]').getAttribute("aria-disabled"), "true", "Java 8 低于 minJava 17 应置灰");
    t.eq(await page.locator('.st-jit[data-major="16"]').getAttribute("aria-disabled"), "true", "Java 16 低于 minJava 17 应置灰");

    // A7：选择 Java 21（高于 Forge 1.20.1 推荐的 Java 17），应温和标黄提醒且允许保存
    await page.click('.st-jit[data-jkey="portable:21"]');
    await page.waitForSelector(".st-jv-hint.is-warn");
    t.ok((await page.textContent(".st-jv-hint.is-warn")).includes("Java 17"), "模组服选过高 Java 显示黄色兼容提示");
    t.ok(await page.locator(".k-sbar-save").getAttribute("aria-disabled") !== "true", "A7 黄色提示不阻断保存");
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.lastJava && t.mock.state.lastJava.major === 21, "仍可正常保存 Java 21");
  },

  "运行中构建下拉置灰与保存重启提示；A6 原版/other/代理端隐藏构建下拉": async t => {
    await t.state({
      stage4: { active: true },
    });

    // 1. 运行中的 Paper 1.21.4：构建下拉置灰（aria-disabled="true"），改内存保存后出「立即重启」
    const page = await t.open(jvmUrl("生存服 · 朋友"));
    await page.waitForSelector(".st-jv .st-build");
    t.eq(await page.locator(".st-build").getAttribute("aria-disabled"), "true", "运行中构建下拉置灰");

    // 2. 点击内存预设 2 GB，出现「保存后需重启生效」，保存后出现「立即重启」
    await page.click('.mg-pre button:has-text("2 GB")');
    t.ok((await page.textContent(".k-sbar-note")).includes("保存后需重启生效"), "运行中改动显示保存后需重启生效");
    await page.click(".k-sbar-save");
    await page.waitForSelector(".st-restart-btn");
    t.ok((await page.textContent(".k-sbar-note")).includes("已保存，重启服务器后生效"), "保存后切为立即重启提醒");

    // 3. 原版（vanilla）、代理端（velocity）与 other 核心隐藏构建下拉（A6）
    const p2 = await t.open(jvmUrl("原版快照测试"));
    await p2.waitForSelector(".st-jv");
    t.eq(await p2.locator(".st-build").count(), 0, "vanilla 核心隐藏构建下拉");

    const p3 = await t.open(jvmUrl("群组代理"));
    await p3.waitForSelector(".st-jv .st-port.is-off");
    t.eq(await p3.locator(".st-build").count(), 0, "代理端隐藏构建下拉（A6）");

    await t.state({
      instances: [
        {
          name: "混合端自建服",
          core: "other",
          kind: "game",
          mc: "1.20.1",
          status: "stopped",
          port: 25566,
          xmxMb: 4096,
          javaMajor: 17,
          javaSource: "portable",
          javaPath: "D:\\MineDeck\\runtimes\\java-17\\bin\\java.exe",
          dir: "D:\\MineDeck\\servers\\other-1",
        },
      ],
    });
    const p4 = await t.open(jvmUrl("混合端自建服"));
    await p4.waitForSelector(".st-jv");
    t.eq(await p4.locator(".st-build").count(), 0, "other 核心隐藏构建下拉（A6）");
  },
};
