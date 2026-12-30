// 服务器详情页 →「设置 → 启动与内存」测试（B4-01 / B4-19 / B4-20 / B4-21 / C3 / C6 / A6 / A7）。
"use strict";

const jvmUrl = name => `#/inst/${encodeURIComponent(name)}/settings/jvm`;

async function checkScriptAlert(t, page) {
  const warning = page.locator('.k-toast:has-text("未能写入启动脚本")');
  t.eq(await warning.count(), 1, "脚本警告只显示一次");
  t.eq(await warning.getAttribute("role"), "alert", "脚本失败应发出警告");
  t.ok(await warning.evaluate(el => el.classList.contains("is-err")), "脚本失败不用成功图标");
  t.eq(await warning.locator("button").count(), 0, "警告不带详情键");
}

async function taskScriptWarning(t, kind, withArgs = false) {
  await t.state({ stage4: { active: true } });
  const page = await t.open(jvmUrl("机械动力整合包"));
  const note = "未能写入启动脚本 run.sh，请先通过 MineDeck 启动服务器，暂勿直接运行该脚本";
  const task = "test-warning-" + kind;
  await page.route("**/api/instances/*/" + kind, async route => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ok: true, data: { taskId: task } } });
  });
  await page.route("**/api/tasks/" + task, route => route.fulfill({ json: {
    ok: true, data: { ended: true, warnings: [{ kind: "launch-script", title: note }] },
  } }));
  const argsNote = "原参数提示";
  if (withArgs) {
    await page.route("**/api/instances/*/settings", async route => {
      if (route.request().method() !== "PUT") return route.continue();
      const response = await route.fetch();
      const body = await response.json();
      body.data.note = argsNote + "\n" + note;
      body.data.scriptWarning = note;
      await route.fulfill({ response, json: body });
    });
    await page.fill(".st-jadd input", "-XX:+UseStringDeduplication");
    await page.press(".st-jadd input", "Enter");
  }
  if (kind === "java") {
    await page.click(".st-java");
    await page.click('.st-jit[data-jkey="portable:21"]');
  } else {
    await page.click(".st-build");
    await page.click('.k-menu .k-menu-it:has-text("231")');
  }
  await page.click(".k-sbar-save");
  await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "完成后不再保留为草稿");
  const messages = await page.textContent("#toasts");
  t.eq(messages.split(note).length - 1, 1, "同一脚本警告只显示一次");
  await checkScriptAlert(t, page);
  if (withArgs) {
    t.ok(messages.includes(argsNote), "不同的参数提示也应保留");
    t.eq(await page.locator('.k-toast[role="status"]').filter({ hasText: argsNote }).count(), 1, "参数说明使用普通提示");
  }
}

module.exports = {
  "下载 Java 的后台任务完成时显示脚本警告": t => taskScriptWarning(t, "java"),
  "更换构建的后台任务完成时显示脚本警告": t => taskScriptWarning(t, "build"),
  "参数提示与脚本警告合并返回时，下载 Java 后不重复警告": t => taskScriptWarning(t, "java", true),
  "参数提示与脚本警告合并返回时，换构建后不重复警告": t => taskScriptWarning(t, "build", true),
  "同时保存内存和 Java，脚本写入警告不阻断保存且只显示一次": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(jvmUrl("机械动力整合包"));
    const writes = [];
    for (const endpoint of ["settings", "java"]) {
      await page.route("**/api/instances/*/" + endpoint, async route => {
        if (route.request().method() !== "PUT") return route.continue();
        const response = await route.fetch();
        const body = await response.json();
        writes.push(endpoint);
        body.data = { ...body.data, note: "未能写入启动脚本 run.sh，请先通过 MineDeck 启动服务器" };
        if (endpoint === "settings") body.data.scriptWarning = body.data.note;
        await route.fulfill({ response, json: body });
      });
    }
    await page.click('.mg-pre button:has-text("2 GB")');
    await page.click(".st-java");
    await page.click('.st-jit[data-jkey="portable:21"]');
    await page.click(".k-sbar-save");
    await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "两项均已保存");
    t.eq(writes, ["settings", "java"], "脚本警告不阻断后续的 Java 设置");
    t.eq(await page.locator('.k-toast-msg:has-text("未能写入启动脚本")').count(), 1, "相同脚本警告只显示一次");
    await checkScriptAlert(t, page);
    t.eq(t.mock.state.lastJava.major, 21, "新 Java 已保存");
  },

  "Java 已保存但启动脚本写入失败时提示并接受新设置": async t => {
    await t.state({ stage4: { active: true } });
    const page = await t.open(jvmUrl("机械动力整合包"));
    await page.route("**/api/instances/*/java", async route => {
      const response = await route.fetch();
      const body = await response.json();
      body.data = { note: "未能写入启动脚本 run.sh，请先通过 MineDeck 启动服务器" };
      await route.fulfill({ response, json: body });
    });
    await page.click(".st-java");
    await page.click('.st-jit[data-jkey="portable:21"]');
    await page.click(".k-sbar-save");
    await t.until(async () => (await page.textContent("body")).includes("未能写入启动脚本"), "应显示脚本警告");
    await t.until(async () => !(await page.locator(".st-jv .k-sbar").evaluate(el => el.classList.contains("is-dirty"))), "已生效的配置不应保留为草稿");
    await checkScriptAlert(t, page);
    t.ok((await page.textContent(".st-java")).includes("21"), "应显示已保存的版本");
  },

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
    await p3.waitForSelector(".st-jv .st-port");
    t.eq(await p3.locator(".st-build").count(), 0, "代理端隐藏构建下拉（A6）");
    await p3.click(".st-port");
    await p3.waitForSelector(".px");
    t.ok(decodeURIComponent(await p3.evaluate(() => location.hash)).endsWith("/settings/proxy"), "代理端端口跳到代理配置");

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

  "非最新构建无 null、最新只给第一项、首屏不卡 builds、预览失败不编造、分步保存照实与 400 标红（二.10/三.3/三.6/三.10/三.11）": async t => {
    t.allowErrors = true; // 本用例主动注入 400/500 响应，最后手动校验无未捕获脚本错误
    await t.state({
      stage4: { active: true },
      inst: { name: "机械动力整合包", build: "231", extraJvm: ["-Xmx2G", "-XX:+UseG1GC"] },
    });

    // 1) 三.6：/api/builds 延迟时不卡首屏，本地内存条先画出
    let releaseBuilds;
    const buildsHeld = new Promise(r => { releaseBuilds = r; });
    const pSlow = await t.open(jvmUrl("机械动力整合包"), {
      setup: async ctx => {
        await ctx.route("**/api/builds*", async route => {
          await buildsHeld;
          await route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify({
              ok: true,
              data: [
                { id: "232", label: "2026-10-20", recommended: false },
                { id: "231", label: "2026-10-18", recommended: true },
              ],
            }),
          });
        });
      },
    });
    await pSlow.waitForSelector(".st-jv .mg-root");
    t.ok((await pSlow.textContent(".st-build")).includes("加载"), "builds 未返回前本地内存条先画出、构建处显示加载中（三.6）");
    releaseBuilds();
    await t.until(async () => !(await pSlow.textContent(".st-build")).includes("加载"), "builds 返回后补齐构建列表");

    // 2) 二.10：当前为非最新构建 231，构建按钮中不含 "null"
    const buildBtnText = await pSlow.textContent(".st-build");
    t.ok(!buildBtnText.includes("null"), "非最新构建名里绝不含 null（二.10）");

    // 3) 三.3：打开构建下拉，只有第一项（232）标「最新」，recommended:true 的第二项（231）不标「最新」
    await pSlow.click(".st-build");
    await pSlow.waitForSelector("#menus .k-menu-it");
    const menuItems = await pSlow.evaluate(() => [...document.querySelectorAll("#menus .k-menu-it")].map(el => el.textContent.trim()));
    t.ok(menuItems[0].includes("最新"), "构建列表第一项应标「最新」（三.3）");
    t.ok(!menuItems[1].includes("最新"), "非第一项即使 recommended=true 也不标「最新」（三.3）");
    await pSlow.keyboard.press("Escape");

    // 4) 三.10：/settings/preview 失败时不编造 -jar server.jar，显示读不到且复制键禁用
    await pSlow.route("**/settings/preview", route => route.fulfill({
      status: 500,
      contentType: "application/json",
      body: JSON.stringify({ ok: false, error: "预览服务暂不可用" }),
    }));
    await pSlow.click('.st-hb[data-act="preview"]');
    await pSlow.waitForSelector(".st-pvp .st-pvt.is-err");
    const pvText = await pSlow.textContent(".st-pvp .st-pvt");
    t.ok(pvText.includes("无法读取") && !pvText.includes("server.jar"), "预览失败照实显示读不到且不编造 server.jar（三.10）");
    t.eq(await pSlow.locator(".st-pvp .st-pv-copy").isDisabled(), true, "预览失败时禁用复制按钮");
    await pSlow.keyboard.press("Escape");

    // 5) 三.10：后端因为老的 -Xmx 回 400 时，把对应那一行 .st-jr 标红
    await pSlow.route("**/api/instances/*/settings", route => route.fulfill({
      status: 400,
      contentType: "application/json",
      body: JSON.stringify({ ok: false, error: "自定义 JVM 参数中不要包含 -Xmx/-Xms" }),
    }));
    await pSlow.click('.mg-pre button[data-val="2048"]');
    await pSlow.click(".k-sbar-save");
    await t.until(async () => await pSlow.evaluate(() => {
      const row = [...document.querySelectorAll(".st-jr")].find(r => r.textContent.includes("-Xmx2G"));
      return !!(row && row.classList.contains("is-bad"));
    }), "后端因 -Xmx 回 400 时将对应参数行标红（三.10）");
    await pSlow.unroute("**/api/instances/*/settings");

    // 建议-15：老 -Xmx 标红行点开编辑后按 Escape 或未改动失焦均可正常退出并保留 .is-bad
    await pSlow.click('.st-jr:has-text("-Xmx2G") .st-jt');
    await pSlow.waitForSelector('.st-jr.is-edit .st-jin');
    await pSlow.press('.st-jr.is-edit .st-jin', "Escape");
    await t.until(async () => (await pSlow.locator(".st-jr.is-edit").count()) === 0, "按 Escape 退出老 -Xmx 行内编辑（建议-15）");
    t.ok(await pSlow.locator('.st-jr:has-text("-Xmx2G")').evaluate(el => el.classList.contains("is-bad")), "按 Escape 退出后保留 .is-bad 标红样式（建议-15）");

    await pSlow.click('.st-jr:has-text("-Xmx2G") .st-jt');
    await pSlow.waitForSelector('.st-jr.is-edit .st-jin');
    await pSlow.focus(".st-jadd input");
    await t.until(async () => (await pSlow.locator(".st-jr.is-edit").count()) === 0, "未改动直接失焦退出老 -Xmx 行内编辑（建议-15）");
    t.ok(await pSlow.locator('.st-jr:has-text("-Xmx2G")').evaluate(el => el.classList.contains("is-bad")), "未改动失焦退出后保留 .is-bad 标红样式（建议-15）");

    // 删掉老的 -Xmx2G 行恢复可保存
    await pSlow.click('.st-jr:has-text("-Xmx2G") .st-jx');
    await t.until(async () => (await pSlow.locator(".st-jr.is-bad").count()) === 0, "删除冲突行后清除标红");

    // 6) 三.10：同时改内存和构建，构建保存失败时明确提示内存已保存、构建失败
    await pSlow.route("**/api/instances/*/build", route => route.fulfill({
      status: 500,
      contentType: "application/json",
      body: JSON.stringify({ ok: false, error: "下载构建超时" }),
    }));
    await pSlow.click(".st-build");
    await pSlow.waitForSelector("#menus .k-menu-it");
    await pSlow.click('#menus .k-menu-it:has-text("232")');
    await pSlow.click(".k-sbar-save");
    await t.until(async () => {
      const txt = await pSlow.textContent("#toasts");
      return txt.includes("已保存") && txt.includes("核心构建") && txt.includes("失败");
    }, "部分保存成功、构建失败时照实说明各自结果（三.10）");

    // 7) 三.11：有玩家在线时点「立即重启」先弹确认框
    await t.state({
      stage4: { active: true },
      inst: { name: "生存服 · 朋友", status: "running", onlineCount: 3 },
    });
    const pRe = await t.open(jvmUrl("生存服 · 朋友"));
    await pRe.waitForSelector(".st-jv");
    await pRe.click('.mg-pre button:has-text("2 GB")');
    await pRe.click(".k-sbar-save");
    await pRe.waitForSelector(".st-restart-btn");
    await pRe.click(".st-restart-btn");
    await pRe.waitForSelector("#dialogs .k-dlg");
    t.ok((await pRe.textContent("#dialogs .k-dlg")).includes("3 名玩家在线"), "JVM 页有玩家在线点立即重启先弹确认框（三.11）");
    await pRe.click('#dialogs [data-key="cancel"]');
    const scriptErrs = t.errors.filter(e => !e.includes("Failed to load resource"));
    t.eq(scriptErrs, [], "不应存在未捕获脚本报错");
  },

  "清空、套用 Aikar 时留着 log4shell 防护参数，Spigot 用的 MineDeck 自带日志配置也算（A02）": async t => {
    const FIX = ["-Dlog4j2.formatMsgNoLookups=true", "-Dlog4j.configurationFile=log4j2_112-116_craftbukkit.xml"];
    await t.state({ legacy: { name: "机械动力整合包", mc: "1.16.5", extraJvm: ["-XX:+UseG1GC", ...FIX], forceFlags: FIX } });
    const page = await t.open(jvmUrl("机械动力整合包"));
    await page.waitForSelector(".st-jv");
    const rows = () => page.$$eval(".st-jr .st-jt", els => els.map(e => e.textContent));
    await page.click('.st-hb[data-act="clear"]');
    t.eq(await rows(), FIX, "清空以后只留两条防护参数");
    t.eq(await page.locator('.st-hb[data-act="clear"]').getAttribute("aria-disabled"), "true", "只剩防护参数时清空键置灰");
    await page.click(".st-aik");
    const after = await rows();
    t.ok(FIX.every(f => after.includes(f)) && after.includes("-XX:+UseG1GC"), "套用 Aikar 以后防护参数还在：" + JSON.stringify(after));
    t.ok(await page.evaluate(() => document.querySelector(".st-aik").classList.contains("is-has")), "防护参数不算在 Aikar 参数之外，按钮是已套用态");
  },

  "老版本 Forge 记下的构建号不带分支后缀时，和列表里带后缀的当成同一个": async t => {
    await t.state({
      stage4: { active: true },
      legacy: { name: "机械动力整合包", mc: "1.7.10", extraJvm: [] },
      inst: { name: "机械动力整合包", build: "10.13.4.1614" },
    });
    const page = await t.open(jvmUrl("机械动力整合包"), {
      setup: ctx => ctx.route("**/api/builds*", route => route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true, data: [
          { id: "10.13.4.1614-1.7.10", recommended: true },
          { id: "10.13.4.1558-1.7.10", recommended: false },
          { id: "10.13.2.1291", recommended: false },
        ] }),
      })),
    });
    await page.waitForSelector(".st-jv");
    await t.until(async () => (await page.textContent(".st-build")).includes("10.13.4.1614-1.7.10"), "构建按钮显示带后缀的完整构建号");
    t.eq(await page.locator(".st-build").evaluate(el => !!el.closest(".is-mod")), false, "换成完整写法不算改动");
    await page.click(".st-build");
    await page.waitForSelector("#menus .k-menu-it");
    const items = await page.$$eval("#menus .k-menu-it", els => els.map(e => e.textContent.trim()));
    t.eq(items.length, 3, "不多出一条只有数字的：" + JSON.stringify(items));
    t.ok(items[0].includes("当前使用") && items[0].includes("最新"), "带后缀的那一条标「当前使用」：" + items[0]);
    // 换到另一个构建照常提交
    await page.click('#menus .k-menu-it:has-text("10.13.2.1291")');
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.stage4.lastBuildSet && t.mock.state.stage4.lastBuildSet.build === "10.13.2.1291", "换构建照常提交");
  },

  "没有记构建号的服务器：不把最新的一项标成「当前使用」，选它也算改动、能提交": async t => {
    // 接管来的、从改了名的 jar 认来的服务器没有构建号。以前列表一到就把第一项当成现在用的，选最新的一项不算改动，存不了
    await t.state({
      stage4: { active: true },
      inst: { name: "机械动力整合包", build: "" },
    });
    const page = await t.open(jvmUrl("机械动力整合包"), {
      setup: ctx => ctx.route("**/api/builds*", route => route.fulfill({
        status: 200,
        contentType: "application/json",
        body: JSON.stringify({ ok: true, data: [
          { id: "47.4.29", recommended: false },
          { id: "47.4.20", recommended: true },
        ] }),
      })),
    });
    await page.waitForSelector(".st-jv");
    await t.until(async () => (await page.textContent(".st-build")).includes("未指定"), "构建按钮显示「未指定」");
    t.eq(await page.locator(".st-build").evaluate(el => !!el.closest(".is-mod")), false, "什么都没选时不算改动");
    await page.click(".st-build");
    await page.waitForSelector("#menus .k-menu-it");
    const items = await page.$$eval("#menus .k-menu-it", els => els.map(e => e.textContent.trim()));
    t.ok(items.length === 2 && items[0].includes("最新") && !items.some(x => x.includes("当前使用")), "没有哪一项标「当前使用」：" + JSON.stringify(items));
    await page.click('#menus .k-menu-it:has-text("47.4.29")');
    await t.until(async () => (await page.textContent(".st-build")).includes("47.4.29"), "选了最新的一项");
    t.eq(await page.locator(".st-build").evaluate(el => !!el.closest(".is-mod")), true, "选最新的一项也算改动");
    await page.click(".k-sbar-save");
    await t.until(() => t.mock.state.stage4.lastBuildSet && t.mock.state.stage4.lastBuildSet.build === "47.4.29", "最新的一项照常提交");
  },
};
