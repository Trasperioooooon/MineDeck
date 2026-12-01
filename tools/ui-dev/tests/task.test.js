// 阶段 3 后台任务进度页（#/task/:id）界面测试：
// 覆盖：运行中步骤括号归一化（B3-19）、30 格经验条、慢提示黄条（B3-18）、日志完整折行（A1）、取消确认、
// 整合包完成主按钮（A5）与完成后展开待决/提示/日志分段、C10 隧道告警、C2 原请求重试、404 任务不存在、
// 交接包导出与接管复制完成态、按来源联动底部胶囊高亮、1280×800 无竖向滚动条。
"use strict";

module.exports = {
  "运行中任务：步骤括号归一化、30格经验条、慢提示黄条、日志折行与取消确认": async t => {
    await t.state({
      stage3: {
        tasks: {
          "t-run": {
            id: "t-run",
            title: "创建服务器 测试服（paper 1.21.4）",
            kind: "",
            steps: [
              { name: "解析版本信息（官方清单）", status: "done" },
              { name: "下载服务端核心（Paper 232）", status: "running" },
              { name: "写入配置文件", status: "pending" },
            ],
            label: "下载 paper-1.21.4-232.jar",
            done: 25 * 1024 * 1024,
            total: 50 * 1024 * 1024,
            ended: false,
            canCancel: true,
            canRetry: false,
            log: [
              "MC 1.21.4 需要 Java 21",
              "超长日志验证_" + "A".repeat(220),
            ],
          },
        },
      },
    });

    const page = await t.open("#/task/t-run", { query: "?slowMs=150" });
    await page.waitForSelector(".tk-panel");

    // 1280×800 下整页不出竖向滚动条
    const overflow = await page.evaluate(() => document.documentElement.scrollHeight > window.innerHeight);
    t.ok(!overflow, "1280×800 下任务页不应出现竖向滚动条");

    // 新建类任务底部胶囊不高亮
    const dockOn = await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock));
    t.eq(dockOn, [], "新建类任务底部胶囊不应高亮主页");

    // B3-19：步骤名去掉括号
    const stepNames = await page.$$eval(".tk-step > span:last-child", els => els.map(e => e.textContent));
    t.eq(stepNames, ["解析版本信息", "下载服务端核心", "写入配置文件"], "步骤名应去掉括号内补充细节");

    // 30 格经验条：50% 应点亮 15 格
    const xp = await page.evaluate(() => ({
      total: document.querySelectorAll(".tk-xp i").length,
      on: document.querySelectorAll(".tk-xp i.is-on").length,
      pct: document.querySelector(".tk-pct")?.textContent,
    }));
    t.eq(xp.total, 30, "像素经验条应为 30 格");
    t.eq(xp.on, 15, "50% 进度应点亮 15 格");
    t.eq(xp.pct, "50%", "进度百分比应为 50%");

    // A1：日志行完整折行样式
    const logStyle = await page.evaluate(() => {
      const el = document.querySelector(".tk-log-line");
      const cs = el ? getComputedStyle(el) : null;
      return cs ? { ws: cs.whiteSpace, wb: cs.wordBreak } : null;
    });
    t.eq(logStyle.ws, "pre-wrap", "日志应采用 pre-wrap 折行");
    t.eq(logStyle.wb, "break-word", "日志长词应按 break-word 折行");

    // 进行中不展开完成后分段
    const tabsOpen = await page.$eval("#t-tabs", el => el.classList.contains("is-open"));
    t.eq(tabsOpen, false, "任务未结束时不应展开待决/提示分段");

    // B3-18：超过 slowMs 后出现慢提示黄条
    await page.waitForSelector(".tk-slow", { timeout: 3000 });
    const slowText = await page.textContent(".tk-slow-txt");
    t.ok(slowText.includes("无新进度"), "应显示无新进度黄条，实际：" + slowText);

    // 取消任务：点取消弹危险确认框，确认后调用 /cancel 并进入已取消态
    await page.click("#t-cancel");
    await page.waitForSelector('.k-dlg [data-key="ok"]');
    await page.click('.k-dlg [data-key="ok"]');
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.includes("已取消创建"));
  },

  "整合包完成态（A5）与完成后分段：没装上的文件处理与 C10 隧道告警": async t => {
    await t.state({
      stage3: {
        tasks: {
          "t-mp": {
            id: "t-mp",
            title: "导入整合包 匠魂整合（neoforge 1.21.1）",
            kind: "modpack",
            steps: [
              { name: "解析版本信息", status: "done" },
              { name: "下载整合包文件", status: "done" },
            ],
            label: "",
            done: 0,
            total: 0,
            ended: true,
            canCancel: false,
            canRetry: false,
            result: "匠魂整合",
            warnings: [
              { kind: "import-pending", title: "2 个文件待处理", note: "合并到待决页" },
              {
                kind: "tunnel-create",
                title: "穿透隧道已在平台上建好，但未写入本机（alreadyOnPlatform）",
                note: "请到网络与联机里导入已有隧道，不要再次新建。",
              },
            ],
            log: ["整合包导入完成 ✔"],
          },
        },
        instPending: {
          "匠魂整合": {
            pending: [
              {
                id: "p1",
                path: "mods/a.jar",
                why: "未配置 CurseForge API Key",
                options: ["skip", "local"],
              },
              {
                id: "p2",
                path: "mods/b.jar",
                why: "站点不在允许列表中",
                host: "files.example.org",
                options: ["skip", "local", "trust"],
              },
            ],
            skipped: [],
          },
        },
      },
    });

    const page = await t.open("#/task/t-mp");
    await page.waitForSelector(".tk-panel");

    // A5：标题与主按钮文案
    t.eq((await page.textContent("#t-title")).trim(), "整合包已导入", "整合包完成标题应为整合包已导入");
    t.eq((await page.textContent("#t-go")).trim(), "完成，进入控制台", "A5：整合包主按钮应保持「完成，进入控制台」");

    // 完成后应自动展开分段，默认停在「没装上的文件」
    await page.waitForSelector('#t-tabs.is-open .k-seg-opt');
    const tabTexts = await page.$$eval("#t-tabs .k-seg-opt", els => els.map(e => e.textContent.trim()));
    t.ok(tabTexts[0].startsWith("没装上的文件"), "首项应为没装上的文件：" + JSON.stringify(tabTexts));
    t.ok(tabTexts.some(x => x.startsWith("提示")), "应包含提示分段：" + JSON.stringify(tabTexts));
    t.ok(tabTexts.includes("日志"), "应包含日志分段：" + JSON.stringify(tabTexts));

    // 对 p1 选跳过，对 p2 用批量全选可下载项 + 确认风险，然后应用
    await page.click('.tk-pnd[data-pid="p1"] .k-seg-opt[data-value="skip"]');
    await page.click('button:has-text("全选可下载项")');
    await page.click('button:has-text("确认这些站点的风险")');
    await page.click('button:has-text("应用所选的处理")');
    await page.waitForSelector(".tk-pdone");

    // 切到「提示」查看 C10 隧道告警按钮
    await page.click('#t-tabs .k-seg-opt[data-value="warn"]');
    await page.waitForSelector('.tk-wb[data-warn-kind="tunnel-create"]');
    const warnBtn = await page.textContent('.tk-wb[data-warn-kind="tunnel-create"] .tk-wa button');
    t.eq(warnBtn.trim(), "前往网络与联机", "C10 隧道告警应提供前往网络与联机按钮");
  },

  "失败任务 C2 原请求重试、404 任务不存在与来源胶囊高亮": async t => {
    t.allowErrors = true;
    await t.state({
      stage3: {
        tasks: {
          "t-fail": {
            id: "t-fail",
            title: "创建服务器 失败服（paper 1.21.4）",
            kind: "",
            steps: [{ name: "下载服务端核心", status: "error" }],
            ended: true,
            error: "下载 paper.jar 失败（超时）",
            errorHint: "请检查网络或代理后重试",
            cleanupFailed: true,
            canRetry: true,
            log: ["❌ 下载 paper.jar 失败（超时）"],
          },
          "t-java-inst": {
            id: "t-java-inst",
            title: "更换 Java",
            kind: "java",
            inst: "生存服 · 朋友",
            steps: [{ name: "准备 Java 运行时", status: "done" }],
            ended: true,
            result: "生存服 · 朋友",
            log: ["已更换为 Java 21"],
          },
          "t-java-sys": {
            id: "t-java-sys",
            title: "重新下载 Java 21",
            kind: "java",
            inst: "",
            steps: [{ name: "重新下载 Java 运行时", status: "done" }],
            ended: true,
            result: "java-21",
            log: ["Java 21 已重新下载"],
          },
          "t-export": {
            id: "t-export",
            title: "导出交接包 生存服 · 朋友",
            kind: "transfer-out",
            inst: "生存服 · 朋友",
            steps: [{ name: "打包交接包", status: "done" }],
            ended: true,
            result: "D:\\MC\\out.mdpack",
            log: ["交接包已生成"],
          },
        },
      },
    });

    // 1. 失败任务显示错误块、未清理提示与 C2 重试按钮；点重试跳新 taskId
    const page = await t.open("#/task/t-fail");
    await page.waitForSelector(".tk-fail");
    t.ok((await page.textContent(".tk-flo")).includes("未建完的文件夹"), "cleanupFailed 时应展示未清理引导");
    await page.click("#t-retry");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-retry-"));

    // 2. 实例发起的换 Java 与导出交接包应高亮主页胶囊；无 inst 的换 Java 高亮设置胶囊
    await page.evaluate(() => { location.hash = "#/task/t-java-inst"; });
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.includes("Java 已更换"));
    t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), ["home"], "实例换 Java 应高亮主页");

    await page.evaluate(() => { location.hash = "#/task/t-java-sys"; });
    await page.waitForFunction(() => document.querySelector("#t-go")?.textContent.trim() === "完成");
    t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), ["settings"], "全局换 Java 应高亮设置");

    await page.evaluate(() => { location.hash = "#/task/t-export"; });
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.includes("交接包已导出"));
    t.ok((await page.textContent("#t-sub")).includes("out.mdpack"), "导出完成副标题应显示输出路径");
    t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), ["home"], "导出交接包应高亮主页");

    // 3. 404 任务不存在（仿真服务端对任意未知 ID 兜底返回快照，此处经路由精确模拟后端 404）
    await page.route("**/api/tasks/no-such-task-404", route => route.fulfill({
      status: 404,
      contentType: "application/json; charset=utf-8",
      body: JSON.stringify({ ok: false, error: "任务不存在" }),
    }));
    await page.evaluate(() => { location.hash = "#/task/no-such-task-404"; });
    await page.waitForSelector(".tk-gone");
    t.eq((await page.textContent(".tk-gone-t1")).trim(), "任务不存在", "404 应显示任务不存在");
    t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), [], "404 页胶囊不高亮");
    const unexpected = t.errors.filter(e => !String(e).includes("404 (Not Found)"));
    t.eq(unexpected, [], "除预期的 404 响应日志外不应有其他页面报错");
  },
};
