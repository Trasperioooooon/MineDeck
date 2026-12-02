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

  "整合包完成态（A5）与完成后分段：Go 待决字段、外链、trust 带 url、局域网只读与 C10 隧道告警": async t => {
    const baseInsts = (await t.state()).instances || [];
    const withTinker = baseInsts.some(x => x.name === "匠魂整合")
      ? baseInsts
      : [...baseInsts, { name: "匠魂整合", core: "neoforge", kind: "game", mc: "1.21.1", status: "stopped", port: 25568, xmxMb: 4096, dir: "D:\\MineDeck\\servers\\tinkers" }];
    await t.state({
      instances: withTinker,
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
                reason: "cf",
                note: "缺少 CurseForge API Key，无法解析下载地址",
                urls: ["https://www.curseforge.com/minecraft/mc-mods/example"],
                options: ["skip", "local"],
              },
              {
                id: "p2",
                path: "mods/b.jar",
                reason: "host",
                note: "来源站点不在允许列表中，需确认风险后下载",
                host: "files.example.org",
                urls: ["https://files.example.org/b.jar"],
                sha1: "da39a3ee5e6b4b0d3255bfef95601890afd80709",
                options: ["skip", "local", "trust"],
              },
            ],
            skipped: [],
          },
        },
      },
    });

    const page = await t.open("#/task/t-mp", { host: true });
    await page.waitForSelector(".tk-panel");

    // 拦截 POST import-pending 检查 trust 请求体是否带 url
    let lastPendBody = null;
    await page.route("**/api/instances/*/import-pending", async route => {
      if (route.request().method() === "POST") {
        lastPendBody = route.request().postDataJSON();
      }
      await route.continue();
    });

    // A5：标题与主按钮文案
    t.eq((await page.textContent("#t-title")).trim(), "整合包已导入", "整合包完成标题应为整合包已导入");
    t.eq((await page.textContent("#t-go")).trim(), "完成，进入控制台", "A5：整合包主按钮应保持「完成，进入控制台」");

    // 完成后应自动展开分段，默认停在「没装上的文件」
    await page.waitForSelector('#t-tabs.is-open .k-seg-opt');
    const tabTexts = await page.$$eval("#t-tabs .k-seg-opt", els => els.map(e => e.textContent.trim()));
    t.ok(tabTexts[0].startsWith("没装上的文件"), "首项应为没装上的文件：" + JSON.stringify(tabTexts));
    t.ok(tabTexts.some(x => x.startsWith("提示")), "应包含提示分段：" + JSON.stringify(tabTexts));
    t.ok(tabTexts.includes("日志"), "应包含日志分段：" + JSON.stringify(tabTexts));

    // #6：验证 Go reason 映射中文短句与外链按钮存在
    const p1Why = (await page.textContent('.tk-pnd[data-pid="p1"] .tk-pwhy')).trim();
    const p2Why = (await page.textContent('.tk-pnd[data-pid="p2"] .tk-pwhy')).trim();
    t.ok(p1Why.startsWith("未配置 CurseForge API Key"), "#6 cf reason 应映射为中文短句：" + p1Why);
    t.ok(p2Why.startsWith("站点不在允许列表中"), "#6 host reason 应映射为中文短句：" + p2Why);
    const extSel = '.tk-pnd[data-pid="p2"] button[aria-label="在浏览器中打开下载地址"]';
    t.ok(await page.$(extSel), "#6 urls[0] 应渲染外链按钮");
    await page.click(extSel);
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("https://files.example.org/b.jar"))), "#6 点击外链按钮应通过宿主打开 urls[0]");

    // 验证仿真后端拒绝不带 url 的 trust 请求
    const badTrust = await page.evaluate(async () => {
      const r = await fetch(`/api/instances/${encodeURIComponent("匠魂整合")}/import-pending`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ items: [{ id: "p2", act: "trust", ack: true }] }),
      });
      return r.json();
    });
    t.eq(badTrust.data?.resolved?.[0]?.ok, false, "#6 仿真后端应拒绝不带 url 的 trust");

    // 对 p1 选跳过，对 p2 用批量全选可下载项 + 确认风险，然后应用
    await page.click('.tk-pnd[data-pid="p1"] .k-seg-opt[data-value="skip"]');
    await page.click('button:has-text("全选可下载项")');
    await page.click('button:has-text("确认这些站点的风险")');
    await page.click('button:has-text("应用所选的处理")');
    await page.waitForSelector(".tk-pdone");

    const trustAct = (lastPendBody?.items || []).find(x => x.id === "p2");
    t.eq(trustAct?.url, "https://files.example.org/b.jar", "#6 trust 请求必须带上 urls[0]");

    // 切到「提示」查看 C10 隧道告警按钮且不重复渲染正文 note
    await page.click('#t-tabs .k-seg-opt[data-value="warn"]');
    await page.waitForSelector('.tk-wb[data-warn-kind="tunnel-create"]');
    t.eq(await page.$('.tk-wb[data-warn-kind="tunnel-create"] .tk-wnote'), null, "建议 #8 告警 note 只放悬停，不应正文重复");
    const warnBtn = await page.textContent('.tk-wb[data-warn-kind="tunnel-create"] .tk-wa button');
    t.eq(warnBtn.trim(), "前往网络与联机", "C10 隧道告警应提供前往网络与联机按钮");

    // #6 局域网只读态（local: false）
    await t.state({
      local: false,
      stage3: {
        instPending: {
          "匠魂整合": {
            pending: [{ id: "p3", path: "mods/c.jar", reason: "nohash", urls: ["https://files.example.org/c.jar"], options: ["skip", "local"] }],
            skipped: [],
          },
        },
      },
    });
    const lanPage = await t.open("#/task/t-mp");
    await lanPage.waitForSelector(".tk-pro");
    t.ok((await lanPage.textContent(".tk-pro")).includes("本机"), "#6 局域网设备上待决文件应只读提示仅限本机操作");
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
            errHint: "请检查网络或代理后重试",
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

    // 1. 失败任务显示错误块、Go errHint 修复建议、未清理提示与 C2 重试按钮；点重试跳新 taskId
    const page = await t.open("#/task/t-fail");
    await page.waitForSelector(".tk-fail");
    t.eq((await page.textContent(".tk-fh")).trim(), "请检查网络或代理后重试", "#7 应读取 Go 字段 errHint 显示修复建议");
    t.ok((await page.textContent(".tk-flo")).includes("未建完的文件夹"), "cleanupFailed 时应展示未清理引导");
    await page.click("#t-retry");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-retry-"));

    // 2. 实例发起的换 Java 与导出交接包应高亮主页胶囊；无 inst 的换 Java 高亮设置胶囊；#14 跳转正确子页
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
    // #12：点「打开所在文件夹」发父目录 D:\MC 而非文件路径
    await page.click('#t-sub button[aria-label="打开所在文件夹"]');
    await t.until(() => t.mock.state.stage3.lastOpenPath === "D:\\MC", "#12 导出打开所在文件夹应传父目录 D:\\MC，实际：" + t.mock.state.stage3.lastOpenPath);
    const badOpen = await page.evaluate(async () => {
      const r = await fetch("/api/openpath", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path: "D:\\MC\\out.mdpack" }),
      });
      return r.status;
    });
    t.eq(badOpen, 400, "#12 仿真后端 /api/openpath 收到文件路径应返回 400");

    // 3. 404 任务不存在（直接走对齐后的仿真后端原生 404，无需 route 假造）
    await page.evaluate(() => { location.hash = "#/task/no-such-task-404"; });
    await page.waitForSelector(".tk-gone");
    t.eq((await page.textContent(".tk-gone-t1")).trim(), "任务不存在", "404 应显示任务不存在");
    t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), [], "404 页胶囊不高亮");
    const unexpected = t.errors.filter(e => !String(e).includes("404 (Not Found)") && !String(e).includes("400 (Bad Request)"));
    t.eq(unexpected, [], "除预期的 404/400 响应日志外不应有其他页面报错");
  },

  "复审回归（#7/#11/#13/#14/#15 及建议 #6/#8）：net 黄条、三类新任务、局域网无 null、子页跳转、轮询不重建与告警停原页": async t => {
    t.allowErrors = true;
    const nowSec = Math.floor(Date.now() / 1000);
    await t.state({
      local: true,
      stage3: {
        tasks: {
          "t-net-spin": {
            id: "t-net-spin",
            title: "创建服务器 轮询测试（paper 1.21.4）",
            kind: "",
            steps: [
              { name: "解析版本信息", status: "done" },
              { name: "下载服务端核心", status: "running" },
            ],
            label: "下载 paper-1.21.4-232.jar",
            done: 10 * 1024 * 1024,
            total: 50 * 1024 * 1024,
            ended: false,
            canCancel: false,
            net: { host: "api.papermc.io", what: "下载失败", count: 2, at: nowSec },
            log: ["……（中间的 120 行太多，没有保留）……", "正在重试下载"],
          },
          "t-build": {
            id: "t-build",
            title: "更换服务端构建",
            kind: "build",
            inst: "生存服 · 朋友",
            steps: [{ name: "下载目标构建", status: "running" }],
            ended: false,
            log: ["正在下载 Paper 233"],
          },
          "t-modsup": {
            id: "t-modsup",
            title: "更新插件或模组",
            kind: "mods-update",
            inst: "生存服 · 朋友",
            steps: [{ name: "下载新版本文件", status: "running" }],
            ended: false,
            log: ["正在更新 EssentialsX"],
          },
          "t-tmove": {
            id: "t-tmove",
            title: "迁移隧道",
            kind: "tunnel-move",
            inst: "生存服 · 朋友",
            steps: [{ name: "在新节点建立隧道", status: "running" }],
            ended: false,
            log: ["正在建立新隧道"],
          },
          "t-world-done": {
            id: "t-world-done",
            title: "更换地图",
            kind: "world",
            inst: "生存服 · 朋友",
            steps: [{ name: "替换为新地图", status: "done" }],
            ended: true,
            result: "地图存档已导入",
            log: ["地图更换完成"],
          },
          "t-java-done": {
            id: "t-java-done",
            title: "更换 Java",
            kind: "java",
            inst: "生存服 · 朋友",
            steps: [{ name: "应用新 Java", status: "done" }],
            ended: true,
            result: "生存服 · 朋友",
            log: ["Java 21 就绪"],
          },
          "t-export-lan": {
            id: "t-export-lan",
            title: "导出交接包 生存服 · 朋友",
            kind: "transfer-out",
            inst: "生存服 · 朋友",
            steps: [{ name: "收尾", status: "done" }],
            ended: true,
            result: "D:\\MC\\lan-out.mdpack",
            log: ["导出完成"],
          },
          "t-warn-chain": {
            id: "t-warn-chain",
            title: "创建服务器 告警服（paper 1.21.4）",
            kind: "",
            steps: [{ name: "配置内网穿透隧道", status: "done" }],
            ended: true,
            result: "告警服",
            warnings: [{ kind: "tunnel-create", title: "穿透隧道已在平台上建好", note: "请前往网络与联机导入" }],
            log: ["服务器创建完成 ✔"],
          },
        },
      },
    });

    // 1. #7 + #15 + 建议 #8：net 黄条、Go 截断日志行、轮询 3 次转圈节点保持同一 DOM 节点、不可取消任务回 409
    const page = await t.open("#/task/t-net-spin");
    await page.waitForSelector(".tk-slow");
    const slowTxt = (await page.textContent(".tk-slow-txt")).trim();
    t.ok(slowTxt.includes("api.papermc.io") && slowTxt.includes("2 次"), "#7 Go net 字段应渲染重试黄条：" + slowTxt);
    t.ok(await page.$(".tk-log-line.is-cut"), "建议 #8 Go 截断日志行应识别为 .is-cut");

    // 标记当前正在转的图标节点，等 3 轮轮询（~2s）后断言仍是同一个节点
    const hasSpin = await page.evaluate(() => {
      window.__spinRef = document.querySelector(".tk-step.is-running .tk-si");
      return !!window.__spinRef;
    });
    t.eq(hasSpin, true, "#15 应能取到正在转的步骤图标节点");
    let pollSeen = 0;
    page.on("response", res => { if (res.url().includes("/api/tasks/t-net-spin")) pollSeen++; });
    await t.until(() => pollSeen >= 3, "应至少轮询 3 次");
    const sameNode = await page.evaluate(() => document.querySelector(".tk-step.is-running .tk-si") === window.__spinRef);
    t.eq(sameNode, true, "#15 多次轮询后正在转的步骤图标应为同一个 DOM 节点（不得重建）");

    const cancel409 = await page.evaluate(async () => {
      const r = await fetch("/api/tasks/t-net-spin/cancel", { method: "POST" });
      return r.status;
    });
    t.eq(cancel409, 409, "不可取消任务调 /cancel 应返回 409");

    // 2. #11：build / mods-update / tunnel-move 均显示各自标题与主页胶囊高亮（不是「正在创建服务器」）
    for (const [id, wantTitle] of [
      ["t-build", "正在更换服务端构建"],
      ["t-modsup", "正在更新插件或模组"],
      ["t-tmove", "正在迁移隧道"],
    ]) {
      await page.evaluate(tid => { location.hash = `#/task/${tid}`; }, id);
      await page.waitForFunction(w => document.querySelector("#t-title")?.textContent.trim() === w, wantTitle);
      t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), ["home"], `#11 ${id} 应高亮主页胶囊`);
    }

    // 3. #14：world 完成跳 world/map，java 完成跳 settings/jvm
    await page.evaluate(() => { location.hash = "#/task/t-world-done"; });
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.trim() === "地图更换完成");
    await page.click("#t-go");
    await page.waitForFunction(() => location.hash.endsWith("/world/map"));

    await page.evaluate(() => { location.hash = "#/task/t-java-done"; });
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.trim() === "Java 已更换");
    await page.click("#t-go");
    await page.waitForFunction(() => location.hash.endsWith("/settings/jvm"));

    // 4. 建议 #6：建服任务带告警时，即使有 B3-20 待装清单衔接也停在原页并提供「继续安装待装清单」按钮
    await page.evaluate(() => {
      sessionStorage.setItem("md_s3_handoff", JSON.stringify({
        drafts: {},
        pending: null,
        modcart: {
          "t-warn-chain": {
            inst: "告警服",
            expect: ["essentialsx"],
            expectLocal: [],
          },
        },
        meta: {},
      }));
      location.hash = "#/task/t-warn-chain";
    });
    await page.waitForSelector("#t-chain-cart");
    t.eq((await page.textContent("#t-chain-cart")).trim(), "继续安装待装清单", "建议 #6 建服有告警时应停在原页并提供继续安装待装清单按钮");
    t.eq(await page.evaluate(() => location.hash), "#/task/t-warn-chain", "建议 #6 建服有告警时不应自动跳走");

    // 5. #13：局域网设备看导出完成任务，副标题末尾不应出现字面量 "null"
    await t.state({ local: false });
    const lanExp = await t.open("#/task/t-export-lan");
    await lanExp.waitForFunction(() => document.querySelector("#t-title")?.textContent.includes("交接包已导出"));
    const subTxt = await lanExp.textContent("#t-sub");
    t.ok(!subTxt.includes("null"), "#13 局域网导出完成副标题不应出现 null：" + subTxt);
  },
};
