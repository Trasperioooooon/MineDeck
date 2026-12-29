// 阶段 3 后台任务进度页（#/task/:id）界面测试：
// 覆盖：运行中步骤括号归一化（B3-19）、30 格经验条、慢提示黄条（B3-18）、日志完整折行（A1）、取消确认、
// 整合包完成主按钮（A5）与完成后展开待决/提示/日志分段、C10 隧道告警、C2 原请求重试、404 任务不存在、
// 交接包导出与接管复制完成态、按来源联动底部胶囊高亮、1280×800 无竖向滚动条。
"use strict";

module.exports = {
  "创建标题仅在下载时给出下载提示，百分比向下取整": async t => {
    const send = kind => t.state({ stage3: { tasks: { progress: {
      id: "progress", inst: "Vanilla", title: "创建服务器 Vanilla", kind: "",
      steps: [{ name: "Step", status: "running" }], label: "payload",
      progress: { kind, itemId: "artifact" }, done: 2, total: 3,
    } } } });
    await send("download");
    const page = await t.open("#/task/progress");
    t.eq(await page.textContent(".tk-pct"), "66%", "可见百分比");
    t.eq(await page.getAttribute(".tk-xp", "aria-valuenow"), "66", "读屏百分比");
    t.ok((await page.getAttribute("#t-title span", "data-tip")).includes("下载"), "下载时说明");
    await send("other");
    await t.until(async () => !(await page.getAttribute("#t-title span", "data-tip")), "下载结束时移除说明");
  },

  "仿真代理端新建：Java 版本与任务详情、任务列表和运行时清单一致": async t => {
    await t.state({ taskStage: 0 });
    const request = async (path, payload) => {
      const r = await fetch(t.url(path), {
        method: payload ? "POST" : "GET", headers: { "Content-Type": "application/json", "X-Token": "mock" },
        body: payload ? JSON.stringify(payload) : undefined,
      });
      const j = await r.json();
      if (!r.ok || !j.ok) throw new Error(j.error || path);
      return j.data;
    };
    for (const [core, mc, java] of [["velocity", "4.3.2-SNAPSHOT", 25], ["velocity", "3.4.0-SNAPSHOT", 21], ["waterfall", "1.21", 17]]) {
      const name = core + "-" + mc;
      const { taskId } = await request("/api/instances", { name, core, mc, build: "59", xmxMb: 1024 });
      const task = await request("/api/tasks/" + taskId);
      const summary = (await request("/api/tasks")).find(x => x.id === taskId);
      t.eq(task.steps[0].name, `下载 Java ${java} 运行时`, name + " 的任务步骤");
      t.eq(summary.step, task.steps[0].name, "列表和详情相同");
      t.ok(task.log.includes(`代理端 ${core} 使用 Java ${java}`), "任务日志使用同一版本");
      t.ok(task.steps[1].name.includes(mc) && task.label.includes(core), "下载步骤使用实际代理端");
      const inst = (await request("/api/instances")).find(x => x.name === name);
      const runtimes = (await request("/api/javas")).portable.filter(j => j.major === java);
      t.eq([inst.javaMajor, runtimes.length, runtimes[0]?.path], [java, 1, inst.javaPath], "便携运行时存在且不重复");
      t.ok(runtimes[0].usedBy.some(x => x.name === name), "运行时清单包含刚创建的代理端");
    }
  },

  "任务日志滚动保留尾部，等长快照重置慢提示并保留阅读位置": async t => {
    const send = (cut, tail, legacy = false) => t.state({ stage3: { tasks: { rolling: {
      id: "rolling", title: "Vanilla", kind: "", steps: [],
      log: ["head", `……（中间的 ${cut} 行太多，没有保留）……`, ...Array.from({ length: 80 }, (_, i) => "line " + (cut + i)), tail],
      logMeta: legacy ? undefined : [{ index: 1, kind: "cut", omittedCount: cut }],
    } } } });
    await send(1, "A");
    const page = await t.open("#/task/rolling", { query: "?slowMs=1200", reducedMotion: "reduce" });
    await page.waitForSelector(".tk-slow");
    const log = page.locator("#t-log");
    await log.evaluate(el => {
      el.scrollTop = el.scrollHeight / 2;
      window.reading = el.children[50];
      window.startY = window.reading.getBoundingClientRect().y - el.getBoundingClientRect().y;
    });
    await send(2, "B");
    await page.waitForSelector('#t-log > :last-child:text-is("B")');
    t.ok(!await page.isVisible("#t-note.is-open"), "等长日志有进展时重新计时");
    t.ok(await log.evaluate(el => el.children[49] === window.reading &&
      Math.abs(window.startY - window.reading.getBoundingClientRect().y + el.getBoundingClientRect().y) <= 1), "仍能读到原行");
    await log.evaluate(el => { el.scrollTop = el.scrollHeight; });
    await send(3, "C");
    await page.waitForSelector('#t-log > :last-child:text-is("C")');
    t.ok(await log.evaluate(el => el.scrollTop + el.clientHeight >= el.scrollHeight - 1), "原来在底部时继续跟随");
    await send(4, "D", true);
    await page.waitForSelector('#t-log > :last-child:text-is("D")');
    t.ok((await page.textContent("#t-log .is-cut")).includes("4"), "旧快照仍识别省略行");
  },

  "任务快照：按字段显示名称、核心、进度、慢提示与日志省略行": async t => {
    const id = "typed-progress";
    const base = {
      id, kind: "adopt", title: "接管服务器 错误名称（paper 1.0）",
      inst: "测试服（A 1）", core: "fabric", mc: "1.21.4",
      steps: [{ stepId: "copyServer", name: "Step A", status: "running" }],
      label: "Step A (1/2)", progress: { kind: "copy", itemId: "server", hideLabel: true },
      log: ["……（已省略）", "cut", "line A", "line B"],
      logMeta: [{ index: 1, kind: "cut", omittedCount: 2 }],
    };
    const send = diff => t.state({ stage3: { tasks: { [id]: { ...base, ...diff } } } });
    await send({});
    const page = await t.open("#/task/" + id, { query: "?slowMs=100" });
    await page.waitForSelector(".tk-slow");
    t.eq(await page.textContent(".tk-cn"), base.inst, "名称里的括号不是版本");
    t.eq(await page.textContent(".tk-cs"), "Fabric · 1.21.4", "快照自带核心和版本");
    t.eq(await page.textContent(".tk-lbl"), "", "进度标签由字段隐藏");
    t.ok((await page.getAttribute(".tk-slow", "data-tip")).includes("复制耗时较长"), "接管复制阶段");
    t.ok((await page.getAttribute("#t-title span", "data-tip")).includes("正在复制服务器文件"), "复制接管使用对应说明");
    t.eq(await page.locator(".tk-log-line.is-cut").allTextContents(), ["cut"], "仅标记省略行");
    await send({
      label: "payload", progress: { kind: "download", itemId: "artifact", detail: "1/2" },
      log: ["……（已省略）", "cut 3", "line B", "line C"],
      logMeta: [{ index: 1, kind: "cut", omittedCount: 3 }],
    });
    await t.until(async () => (await page.textContent(".tk-lbl")) === "1/2", "只显示进度补充内容");
    t.eq(await page.locator(".tk-log-line").allTextContents(), ["……（已省略）", "cut 3", "line B", "line C"], "行数相同时更新省略行和尾部");
    await t.until(async () => (await page.getAttribute(".tk-slow", "data-tip")).includes("下载较慢"), "下载提示不用标签前缀");
    await send({
      steps: [{ stepId: "checkServer", name: "复制服务器文件", status: "running" }],
      label: "下载", progress: { kind: "other", itemId: "check" },
      log: [...base.log, "line C"],
    });
    await t.until(async () => (await page.textContent(".tk-lbl")) === "下载", "完整标签");
    t.eq(await page.locator(".tk-log-line").allTextContents(), [...base.log, "line C"], "行数增加时只追加新行");
    t.eq(await page.locator(".tk-log-line.is-cut").allTextContents(), ["cut"], "追加后保持省略行样式");
    await t.until(async () => (await page.getAttribute(".tk-slow", "data-tip")).includes("检查与登记"), "结构化字段优先于旧名称");
  },

  "导入服务端：按步骤标识区分安装流程，来源名称与实际跳转目标分开": async t => {
    const inst = "机械动力整合包";
    const task = {
      id: "typed-install", kind: "server-in", title: "other", inst, sourceName: "pack",
      core: "forge", mc: "1.20.1", steps: [{ stepId: "downloadCore", name: "Step", status: "running" }],
      label: "Step", progress: { kind: "other", itemId: "step" }, canCancel: true,
    };
    await t.state({ stage3: { tasks: { [task.id]: task } } });
    const page = await t.open("#/task/" + task.id);
    await page.waitForSelector("#t-cancel");
    t.eq(await page.textContent(".tk-cn"), "pack", "无本地草稿的导入中封面保留包名");
    t.eq(await page.textContent(".tk-lbl"), "Step", "结构化标签不按步骤名消除");
    t.ok((await page.getAttribute("#t-title span", "data-tip")).includes("按包内声明的版本安装服务端"), "步骤标识指定安装流程");
    await t.state({ stage3: { tasks: { [task.id]: { ...task, ended: true, canCancel: false } } } });
    await page.waitForSelector("#t-go");
    await page.click("#t-go");
    await page.waitForFunction(name => decodeURIComponent(location.hash) === "#/inst/" + name + "/console", inst);
  },

  "运行中任务：步骤括号归一化、30格经验条、慢提示黄条、日志折行与取消确认": async t => {
    await t.state({
      stage3: {
        nonDirPaths: ["D:\\MissingDir"],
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
    await page.waitForSelector(".tk-col");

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

  "导入服务端：只带启动脚本的服务端包（先装核心再解压）页头说明与取消确认框换说法，现成服务端照旧": async t => {
    const running = (id, title, steps) => ({
      id, title, kind: "server-in", steps,
      label: "", done: 0, total: 0, ended: false, canCancel: true, canRetry: false, log: [],
    });
    const pending = names => names.map(name => ({ name, status: "pending" }));
    await t.state({
      stage3: {
        tasks: {
          // 同 Go 的 importServerPackAsync：新建那六步加「解压服务端文件」，运行时步骤名带括号
          "t-srvpack-run": running("t-srvpack-run", "导入服务端 暮色森林服（forge 1.20.1）", [
            { name: "解析版本信息", status: "done" },
            { name: "准备 Java 运行时", status: "done" },
            { name: "下载服务端核心（Forge 47.4.29）", status: "running" },
            ...pending(["安装服务端", "写入配置文件", "生成启动脚本", "解压服务端文件"]),
          ]),
          "t-srv-run": running("t-srv-run", "导入服务端 生存服", [
            { name: "解压服务端文件", status: "running" },
            ...pending(["识别核心和版本", "准备 Java", "登记到 MineDeck"]),
          ]),
        },
      },
    });
    const check = async (id, sub, body) => {
      const page = await t.open(`#/task/${id}`);
      await page.waitForSelector("#t-title span[data-tip]");
      t.eq(await page.getAttribute("#t-title span", "data-tip"), sub, `${id} 页头说明`);
      await page.click("#t-cancel");
      await page.waitForSelector(".k-dlg .k-dlg-body");
      t.eq((await page.textContent(".k-dlg .k-dlg-body")).trim(), body, `${id} 取消确认框`);
    };
    await check("t-srvpack-run",
      "正在准备 Java、按包内声明的版本安装服务端，再解压压缩包中的存档、模组、插件和配置。",
      "将删除未建完的文件夹，已下载的文件会保留在缓存中。");
    await check("t-srv-run",
      "正在解压服务端文件并准备 Java，沿用压缩包中的存档、模组、插件和配置。",
      "将删除未解压完的文件夹。");
  },

  "整合包完成态（A5）与完成后分段：Go 待决字段、外链、trust 带 url、局域网只读与 C10 隧道告警": async t => {
    t.allowErrors = true;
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
                kind: "cf-unresolved",
                title: "1 个 CurseForge 文件无法自动解析",
                note: "未配置 CurseForge API Key，请手动下载或本地补充。",
                items: [
                  { name: "mods/a.jar（Example Mod）", url: "https://www.curseforge.com/minecraft/mc-mods/example" },
                ],
              },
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
                options: ["skip", "local"],
              },
              {
                id: "p2",
                path: "mods/b.jar",
                reason: "host",
                host: "files.example.org",
                note: "来源站点不在允许列表中，需确认风险后下载",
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
    await page.waitForSelector(".tk-col");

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

    // #4/#6：验证 Go reason 映射中文短句，且 cf 项不带 urls 时通过 cf-unresolved（含末尾项目名）匹配出外链按钮
    const p1Why = (await page.textContent('.tk-pnd[data-pid="p1"] .tk-pwhy')).trim();
    const p2Why = (await page.textContent('.tk-pnd[data-pid="p2"] .tk-pwhy')).trim();
    t.ok(p1Why.startsWith("未配置 CurseForge API Key"), "#6 cf reason 应映射为中文短句：" + p1Why);
    t.ok(p2Why.startsWith("站点不在允许列表中"), "#6 host reason 应映射为中文短句：" + p2Why);
    const p1ExtSel = '.tk-pnd[data-pid="p1"] button[aria-label="在浏览器中打开下载地址"]';
    t.ok(await page.$(p1ExtSel), "#4 具名 cf-unresolved 剥离（项目名）后应为 cf 项匹配外链按钮");
    await page.click(p1ExtSel);
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("https://www.curseforge.com/minecraft/mc-mods/example"))), "#4 点击 cf 外链按钮应打开 CurseForge 页面");

    const extSel = '.tk-pnd[data-pid="p2"] button[aria-label="在浏览器中打开下载地址"]';
    t.ok(await page.$(extSel), "#6 urls[0] 应渲染外链按钮");
    await page.click(extSel);
    await t.until(() => page.evaluate(() => (window.__host || []).some(x => x.includes("https://files.example.org/b.jar"))), "#6 点击外链按钮应通过宿主打开 urls[0]");

    // 验证仿真后端拒绝不带 url 的 trust 请求及非 host 项的 trust 请求
    const badTrust = await page.evaluate(async () => {
      const r1 = await fetch(`/api/instances/${encodeURIComponent("匠魂整合")}/import-pending`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ items: [{ id: "p2", act: "trust", ack: true }] }),
      });
      const r2 = await fetch(`/api/instances/${encodeURIComponent("匠魂整合")}/import-pending`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ items: [{ id: "p1", act: "trust", url: "https://www.curseforge.com/minecraft/mc-mods/example", ack: true }] }),
      });
      return { j1: await r1.json(), j2: await r2.json() };
    });
    t.eq(badTrust.j1.data?.resolved?.[0]?.ok, false, "#6 仿真后端应拒绝不带 url 的 trust");
    t.eq(badTrust.j2.data?.resolved?.[0]?.ok, false, "仿真后端应拒绝非 host 原因的 trust");

    // #2：对 p1 选本地文件代替，对 p2 用批量全选可下载项 + 确认风险（无任何 skip），应用后 pending=[] && skipped=[]
    await page.click('.tk-pnd[data-pid="p1"] .k-seg-opt[data-value="local"]');
    await page.fill('.tk-pnd[data-pid="p1"] .tk-pinp', "D:\\LocalMods\\a.jar");
    await page.click('button:has-text("全选可下载项")');
    await page.click('button:has-text("确认这些站点的风险")');
    await page.click('button:has-text("应用所选的处理")');
    await page.waitForSelector(".tk-pdone");
    t.ok((await page.textContent(".tk-pdone")).includes("已全部处理完成"), "#2 全部处理无跳过应展示完成态");
    t.eq((await page.textContent('#t-tabs .k-seg-opt[data-value="pend"]')).trim(), "没装上的文件", "#2 全部处理后「没装上的文件」分段应保留且显示无数字标题");
    t.ok(await page.$eval('#t-tabs .k-seg-opt[data-value="pend"]', el => el.classList.contains("is-on")), "#2 应停留在「没装上的文件」分段");
    t.eq((await page.textContent('#t-tabs .k-seg-opt[data-value="warn"]')).trim(), "提示 1", "#2 全部处理后 import-pending 与 cf-unresolved 告警不应回弹");

    const trustAct = (lastPendBody?.items || []).find(x => x.id === "p2");
    t.eq(trustAct?.url, "https://files.example.org/b.jar", "#6 trust 请求必须带上 urls[0]");

    // 切到「提示」查看 C10 隧道告警按钮且不重复渲染正文 note，且无回弹的待决/cf 告警
    await page.click('#t-tabs .k-seg-opt[data-value="warn"]');
    await page.waitForSelector('.tk-wb[data-warn-kind="tunnel-create"]');
    t.eq(await page.$('.tk-wb[data-warn-kind="import-pending"]'), null, "#2 不应回弹 import-pending 告警");
    t.eq(await page.$('.tk-wb[data-warn-kind="cf-unresolved"]'), null, "#2 不应回弹 cf-unresolved 告警");
    t.eq(await page.$('.tk-wb[data-warn-kind="tunnel-create"] .tk-wnote'), null, "建议 #8 告警 note 只放悬停，不应正文重复");
    const warnBtn = await page.textContent('.tk-wb[data-warn-kind="tunnel-create"] .tk-wa button');
    t.eq(warnBtn.trim(), "前往联机", "C10 隧道告警应提供前往联机按钮");

    // #6 局域网只读态（local: false）：操作按钮消失且 POST 返回 403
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
    t.eq(await lanPage.$$eval(".tk-pnd .k-seg-opt", els => els.length), 0, "#6 局域网设备上不应渲染待决操作分段");
    t.eq(await lanPage.$$eval(".tk-pbar button", els => els.length), 0, "#6 局域网设备上不应渲染批量操作按钮");
    const lanPostStatus = await lanPage.evaluate(async () => {
      const r = await fetch(`/api/instances/${encodeURIComponent("匠魂整合")}/import-pending`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ items: [{ id: "p3", act: "skip" }] }),
      });
      return r.status;
    });
    t.eq(lanPostStatus, 403, "#6 局域网下 POST import-pending 应返回 403");
    const unexpected = t.errors.filter(e => !String(e).includes("403 (Forbidden)"));
    t.eq(unexpected, [], "除预期的 403 响应日志外不应有其他页面报错");
  },

  "失败任务 C2 原请求重试、404 任务不存在与来源胶囊高亮": async t => {
    t.allowErrors = true;
    await t.state({
      stage3: {
        nonDirPaths: ["D:\\MissingDir"],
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
          "t-export-missing": {
            id: "t-export-missing",
            title: "导出交接包 缺失目录",
            kind: "transfer-out",
            inst: "生存服 · 朋友",
            steps: [{ name: "打包交接包", status: "done" }],
            ended: true,
            result: "D:\\MissingDir\\out.mdpack",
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

    // #12：导出打开所在文件夹失败应弹 toastErr
    await page.evaluate(() => { location.hash = "#/task/t-export-missing"; });
    await page.waitForFunction(() => document.querySelector("#t-sub")?.textContent.includes("D:\\MissingDir\\out.mdpack"));
    await page.click('#t-sub button[aria-label="打开所在文件夹"]');
    await page.waitForSelector(".k-toast.is-err");
    t.ok((await page.textContent(".k-toast.is-err .k-toast-msg")).includes("无法打开交接包所在的文件夹"), "#12 打开不存在的父目录应弹出 toastErr");

    // 3. 404 任务不存在（直接走对齐后的仿真后端原生 404，无需 route 假造）
    await page.evaluate(() => { location.hash = "#/task/no-such-task-404"; });
    await page.waitForSelector(".tk-gone");
    t.eq((await page.textContent(".tk-gone-t1")).trim(), "任务不存在", "404 应显示任务不存在");
    t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), [], "404 页胶囊不高亮");
    const unexpected = t.errors.filter(e => !String(e).includes("404 (Not Found)") && !String(e).includes("400 (Bad Request)"));
    t.eq(unexpected, [], "除预期的 404/400 响应日志外不应有其他页面报错");
  },

  "复审回归（#1/#5/#7/#11/#13/#14/#15 及建议 #6/#8）：net ago 黄条与超时隐藏、三类新任务、局域网无 null、子页跳转、轮询不重建与 B3-20 告警停原页": async t => {
    t.allowErrors = true;
    const baseInsts = (await t.state()).instances || [];
    const withWarnInst = baseInsts.some(x => x.name === "告警服")
      ? baseInsts
      : [...baseInsts, { name: "告警服", core: "paper", kind: "game", mc: "1.21.4", status: "stopped", port: 25571, xmxMb: 4096, dir: "D:\\MineDeck\\servers\\warn-srv" }];
    await t.state({
      local: true,
      instances: withWarnInst,
      modCart: {
        draft: [{ projectId: "essentialsx", slug: "essentialsx", title: "EssentialsX", kind: "plugin", license: "GPL-3.0" }],
      },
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
            net: { host: "api.papermc.io", what: "下载失败", count: 2, ago: 5 },
            log: ["……（中间的 120 行太多，没有保留）……", "正在重试下载"],
          },
          "t-net-stale": {
            id: "t-net-stale",
            title: "创建服务器 网络过期测试（paper 1.21.4）",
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
            net: { host: "api.papermc.io", what: "下载失败", count: 2, ago: 65 },
            log: ["正在下载核心"],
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
          "t-java-req": {
            id: "t-java-req",
            title: "导入整合包 需高版本Java（fabric 1.21.4）",
            kind: "modpack",
            inst: "生存服 · 朋友",
            steps: [{ name: "应用整合包覆盖", status: "done" }],
            ended: true,
            result: "生存服 · 朋友",
            warnings: [
              {
                kind: "java-req",
                title: "有模组要求 Java 25，这台服务器现在是 Java 17",
                note: "这只是提醒，不影响导入结果。",
                items: [{ name: "modded-fabric.jar（要 Java 25）" }],
              },
            ],
            log: ["整合包导入完成 ✔"],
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
            warnings: [{ kind: "tunnel-create", title: "穿透隧道已在平台上建好", note: "请前往联机导入" }],
            log: ["服务器创建完成 ✔"],
          },
          "t-warn-chain-go": {
            id: "t-warn-chain-go",
            title: "创建服务器 告警服（paper 1.21.4）",
            kind: "",
            steps: [{ name: "配置内网穿透隧道", status: "done" }],
            ended: true,
            result: "告警服",
            warnings: [{ kind: "tunnel-create", title: "穿透隧道已在平台上建好", note: "请前往联机导入" }],
            log: ["服务器创建完成 ✔"],
          },
          "t-warn-chain-409": {
            id: "t-warn-chain-409",
            title: "创建服务器 告警服（paper 1.21.4）",
            kind: "",
            steps: [{ name: "配置内网穿透隧道", status: "done" }],
            ended: true,
            result: "告警服",
            warnings: [{ kind: "tunnel-create", title: "穿透隧道已在平台上建好", note: "请前往联机导入" }],
            log: ["服务器创建完成 ✔"],
          },
          "t-mods-direct": {
            id: "t-mods-direct",
            title: "安装待装清单 神秘服（fabric 1.21.4）",
            kind: "mods",
            inst: "不存在的神秘服",
            steps: [{ name: "下载文件", status: "running" }],
            ended: false,
            log: ["正在下载模组"],
          },
        },
      },
    });

    // 1. #7/#13/#15 + 建议 #8：net ago=5 显示黄条、ago=65 隐藏黄条、截断日志行、轮询 3 次标题/封面/转圈/断连复制键均不重建、不可取消任务回 409
    const page = await t.open("#/task/t-net-spin", { query: "?slowMs=60000" });
    await page.waitForSelector(".tk-slow");
    const slowTxt = (await page.textContent(".tk-slow-txt")).trim();
    t.ok(slowTxt.includes("api.papermc.io") && slowTxt.includes("2 次"), "#7/#13 net.ago=5 应渲染重试黄条：" + slowTxt);
    t.ok(await page.$(".tk-log-line.is-cut"), "建议 #8 Go 截断日志行应识别为 .is-cut");

    const refsOk = await page.evaluate(() => {
      window.__spinRef = document.querySelector(".tk-step.is-running .tk-si");
      window.__titleSpanRef = document.querySelector("#t-title span");
      window.__coverRef = document.querySelector(".tk-cava");
      return !!(window.__spinRef && window.__titleSpanRef && window.__coverRef);
    });
    t.eq(refsOk, true, "#15 应能取到正在转的步骤图标、标题与封面节点");
    let pollSeen = 0;
    page.on("response", res => { if (res.url().includes("/api/tasks/t-net-spin")) pollSeen++; });
    await t.until(() => pollSeen >= 3, "应至少轮询 3 次");
    const sameNodes = await page.evaluate(() => ({
      spin: document.querySelector(".tk-step.is-running .tk-si") === window.__spinRef,
      title: document.querySelector("#t-title span") === window.__titleSpanRef,
      cover: document.querySelector(".tk-cava") === window.__coverRef,
    }));
    t.eq(sameNodes, { spin: true, title: true, cover: true }, "#15 多次轮询后步骤图标、标题与封面节点均不得重建");

    // 断连重试期间副标题复制按钮不重建
    let lostCount = 0;
    const lostRoute = async route => {
      lostCount++;
      return route.fulfill({ status: 502, contentType: "application/json", body: JSON.stringify({ ok: false, error: "模拟轮询断连" }) });
    };
    await page.route("**/api/tasks/t-net-spin", lostRoute);
    await page.waitForSelector('#t-sub button[aria-label="复制报错信息"]');
    const beforeLostCount = lostCount;
    await page.evaluate(() => {
      window.__lostCopyRef = document.querySelector('#t-sub button[aria-label="复制报错信息"]');
    });
    await t.until(() => lostCount >= beforeLostCount + 2, "应连续经历至少 2 次断连轮询");
    t.eq(await page.evaluate(() => document.querySelector('#t-sub button[aria-label="复制报错信息"]') === window.__lostCopyRef), true, "#15 断连重试期间复制报错按钮不得重建");
    await page.unroute("**/api/tasks/t-net-spin", lostRoute);

    const cancel409 = await page.evaluate(async () => {
      const r = await fetch("/api/tasks/t-net-spin/cancel", { method: "POST" });
      return r.status;
    });
    t.eq(cancel409, 409, "不可取消任务调 /cancel 应返回 409");

    // #13：net.ago = 65 (> 60s) 时不应显示慢提示黄条
    let stalePolls = 0;
    const onStaleRes = res => { if (res.url().includes("/api/tasks/t-net-stale")) stalePolls++; };
    page.on("response", onStaleRes);
    await page.evaluate(() => { location.hash = "#/task/t-net-stale"; });
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.trim() === "正在创建服务器");
    await t.until(() => stalePolls >= 1, "应拉取 t-net-stale 快照");
    page.off("response", onStaleRes);
    // 两页标题相同，响应头到达时仍可能显示上一页的重试提示，须核对新快照独有的日志。
    await page.waitForSelector('#pages > .pg:not([inert]) .tk-log-line:has-text("正在下载核心")');
    t.eq(await page.locator(".tk-slow").count(), 0, "#13 net.ago=65（> 60 秒）时应隐藏慢提示黄条");
    t.eq(await page.$eval("#t-note", el => el.classList.contains("is-open")), false, "#13 net.ago=65 时提示折叠区不应展开");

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

    // 3. #14：world 完成跳 world/map，java 完成跳 settings/jvm，java-req 告警条跳 settings/jvm
    await page.evaluate(() => { location.hash = "#/task/t-world-done"; });
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.trim() === "地图更换完成");
    await page.click("#t-go");
    await page.waitForFunction(() => location.hash.endsWith("/world/map"));

    await page.evaluate(() => { location.hash = "#/task/t-java-done"; });
    await page.waitForFunction(() => document.querySelector("#t-title")?.textContent.trim() === "Java 已更换");
    await page.click("#t-go");
    await page.waitForFunction(() => location.hash.endsWith("/settings/jvm"));

    await page.evaluate(() => { location.hash = "#/task/t-java-req"; });
    await page.waitForSelector('#t-tabs.is-open .k-seg-opt[data-value="warn"]');
    await page.click('#t-tabs .k-seg-opt[data-value="warn"]');
    await page.waitForSelector('.tk-wb[data-warn-kind="java-req"] .tk-wa button');
    t.eq((await page.textContent('.tk-wb[data-warn-kind="java-req"] .tk-wa button')).trim(), "更换 Java", "#14 java-req 告警应渲染更换 Java 按钮");
    await page.click('.tk-wb[data-warn-kind="java-req"] .tk-wa button');
    await page.waitForFunction(() => location.hash.endsWith("/settings/jvm"));

    // 4. #5 + #1 + 建议 #6：建服任务带告警停原页时左侧提供次要 #t-go 出口，右侧主按钮为 #t-chain-cart；
    //    点左 #t-go 进入控制台，实点 #t-chain-cart 跳转无 taskMeta.core 缓存的 mods 任务页不崩溃，409 失败回退 #t-go 不卡死
    await page.evaluate(() => {
      sessionStorage.setItem("md_s3_handoff", JSON.stringify({
        drafts: {},
        pending: null,
        modcart: {
          "t-warn-chain-go": { inst: "告警服", expect: ["essentialsx"], expectLocal: [] },
          "t-warn-chain": { inst: "告警服", expect: ["essentialsx"], expectLocal: [] },
          "t-warn-chain-409": { inst: "告警服", expect: ["luckperms"], expectLocal: [] },
        },
        meta: {},
      }));
      location.hash = "#/task/t-warn-chain-go";
    });
    await page.waitForSelector(".tk-slot-r #t-chain-cart");
    await page.waitForSelector(".tk-slot-l #t-go");
    t.eq((await page.textContent(".tk-slot-l #t-go")).trim(), "进入控制台", "#5 B3-20 带告警停原页左侧应提供进入控制台出口");
    t.eq(await page.$eval(".tk-slot-l #t-go", el => el.classList.contains("is-pri")), false, "#5 左侧 #t-go 应为次要按钮（无 is-pri）");
    t.eq((await page.textContent(".tk-slot-r #t-chain-cart")).trim(), "继续安装待装清单", "建议 #6 右侧主按钮应为继续安装待装清单");
    t.eq(await page.$eval(".tk-slot-r #t-chain-cart", el => el.classList.contains("is-pri")), true, "#5 右侧 #t-chain-cart 应为主按钮");
    t.eq(await page.evaluate(() => location.hash), "#/task/t-warn-chain-go", "建议 #6 建服有告警时不应自动跳走");
    await page.click(".tk-slot-l #t-go");
    await page.waitForFunction(h => location.hash === h, `#/inst/${encodeURIComponent("告警服")}/console`);

    // 实点 #t-chain-cart 走 POST /modcart/install 跳转无本地 taskMeta.core 且实例未入 servers.value 的 mods 任务页
    await page.evaluate(() => { location.hash = "#/task/t-warn-chain"; });
    await page.waitForSelector(".tk-slot-r #t-chain-cart");
    await page.click(".tk-slot-r #t-chain-cart");
    await page.waitForFunction(() => location.hash === "#/task/task-cart");
    await page.waitForSelector(".tk-col");
    await page.waitForFunction(() => (document.querySelector("#t-title")?.textContent || "").includes("待装清单"));

    // #1：直接新开带核心标题的 mods 任务页（无 taskMeta 且实例不在列表中），parseMetaFromTitle 正常解析 fabric 不崩溃
    const directMods = await t.open("#/task/t-mods-direct");
    await directMods.waitForSelector(".tk-col");
    t.ok((await directMods.getAttribute("#t-title span", "data-tip") || "").includes("mods 文件夹"), "#1 无 taskMeta 时 resolveInstCore 应由标题正确解析出 fabric 的 mods 提示");

    // #5：/modcart/install 返回 409 时消费失效 handoff 并恢复右侧主按钮 #t-go，不卡死
    await t.state({
      modCart: {
        draft: [{ projectId: "luckperms", slug: "luckperms", title: "LuckPerms", kind: "plugin" }],
      },
    });
    await directMods.evaluate(() => {
      sessionStorage.setItem("md_s3_handoff", JSON.stringify({
        drafts: {},
        pending: null,
        modcart: {
          "t-warn-chain-409": { inst: "告警服", expect: ["wrong-item"], expectLocal: [] },
        },
        meta: {},
      }));
      location.hash = "#/task/t-warn-chain-409";
    });
    await directMods.waitForSelector(".tk-slot-r #t-chain-cart");
    await directMods.click(".tk-slot-r #t-chain-cart");
    await directMods.waitForSelector(".tk-slot-r #t-go.is-pri");
    t.eq(await directMods.$("#t-chain-cart"), null, "#5 /modcart/install 返回 409 后应移除 #t-chain-cart");
    t.eq((await directMods.textContent(".tk-slot-r #t-go")).trim(), "完成，进入控制台", "#5 返回 409 后右侧应恢复主按钮「完成，进入控制台」");
    const handoffAfter409 = await directMods.evaluate(() => JSON.parse(sessionStorage.getItem("md_s3_handoff") || "{}"));
    t.eq("t-warn-chain-409" in (handoffAfter409.modcart || {}), false, "#5 409 失败后应清理失效 modcart handoff");
    await directMods.click(".tk-slot-r #t-go");
    await directMods.waitForFunction(h => location.hash === h, `#/inst/${encodeURIComponent("告警服")}/console`);

    // 5. #13：局域网设备看导出完成任务，副标题末尾不应出现字面量 "null"
    await t.state({ local: false });
    const lanExp = await t.open("#/task/t-export-lan");
    await lanExp.waitForFunction(() => document.querySelector("#t-title")?.textContent.includes("交接包已导出"));
    const subTxt = await lanExp.textContent("#t-sub");
    t.ok(!subTxt.includes("null"), "#13 局域网导出完成副标题不应出现 null：" + subTxt);

    const unexpected = t.errors.filter(e => !String(e).includes("409 (Conflict)") && !String(e).includes("502 (Bad Gateway)"));
    t.eq(unexpected, [], "除预期的 409/502 响应日志外不应有其他页面报错");
  },

  "复审回归（#3/#6）：pending-dialog 省略 sha1 不渲染信任下载，以及任务页/弹窗 >500 项分批半途报错保留前序同步": async t => {
    t.allowErrors = true;
    const instName = "机械动力整合包";
    const instEnc = encodeURIComponent(instName);

    // 1. #3：pending-dialog 对缺少 sha1（Go omitempty 省略字段）的 host 项不得渲染「信任下载」
    await t.state({
      stage3: {
        instPending: {
          [instName]: {
            pending: [
              {
                id: "p_no_sha",
                path: "mods/no-sha.jar",
                reason: "host",
                host: "files.example.org",
                urls: ["https://files.example.org/no-sha.jar"],
                options: ["skip", "local", "trust"],
              },
              {
                id: "p_with_sha",
                path: "mods/with-sha.jar",
                reason: "host",
                host: "files.example.org",
                urls: ["https://files.example.org/with-sha.jar"],
                sha1: "da39a3ee5e6b4b0d3255bfef95601890afd80709",
                options: ["skip", "local", "trust"],
              },
            ],
            skipped: [],
          },
        },
      },
    });
    const instPage = await t.open(`#/inst/${instEnc}/console`);
    await instPage.waitForFunction(() => document.querySelector(".in-ntc")?.textContent.includes("2 个整合包文件没装上"));
    await instPage.click('.in-ntc .k-btn:has-text("处理")');
    await instPage.waitForSelector('#dialogs .in-pend-row[data-pend-id="p_no_sha"]');
    t.eq(await instPage.locator('#dialogs .in-pend-row[data-pend-id="p_no_sha"] button:has-text("信任下载")').count(), 0, "#3 省略 sha1 的 host 项不得渲染「信任下载」");
    t.eq(await instPage.locator('#dialogs .in-pend-row[data-pend-id="p_no_sha"] button:has-text("本地文件")').count(), 1, "#3 无 sha1 项仍应保留「本地文件」");
    t.eq(await instPage.locator('#dialogs .in-pend-row[data-pend-id="p_with_sha"] button:has-text("信任下载")').count(), 1, "#3 有 sha1 的 host 项应正常渲染「信任下载」");

    // 2. #6（pending-dialog.js）：505 项分批全部跳过，第 1 批（500 项）落盘成功、第 2 批（5 项）报错 502，弹窗与页头仍同步为剩余 5 项 + 已跳过 500 项
    const batch505Skip = Array.from({ length: 505 }, (_, i) => ({
      id: `d${i}`,
      path: `mods/dlg-${i}.jar`,
      reason: "nohash",
      options: ["skip", "local"],
    }));
    await t.state({
      stage3: {
        instPending: {
          [instName]: { pending: batch505Skip, skipped: [] },
        },
      },
    });
    const dlgPage = await t.open(`#/inst/${instEnc}/console`);
    await dlgPage.waitForFunction(() => document.querySelector(".in-ntc")?.textContent.includes("505 个整合包文件没装上"));
    await dlgPage.click('.in-ntc .k-btn:has-text("处理")');
    await dlgPage.waitForFunction(() => document.querySelector("#dialogs .in-pend-cnt")?.textContent.trim() === "待处理 505 项");

    let dlgBatch = 0;
    const dlgRoute = async route => {
      if (route.request().method() !== "POST") return route.continue();
      dlgBatch++;
      if (dlgBatch === 2) {
        return route.fulfill({ status: 502, contentType: "application/json", body: JSON.stringify({ ok: false, error: "模拟弹窗第2批失败" }) });
      }
      return route.continue();
    };
    await dlgPage.route("**/api/instances/*/import-pending", dlgRoute);
    await dlgPage.click('#dialogs button:has-text("全部跳过")');
    await dlgPage.waitForSelector(".k-toast.is-err");
    await dlgPage.waitForFunction(() => document.querySelector("#dialogs .in-pend-cnt")?.textContent.trim() === "待处理 5 项");
    t.eq(await dlgPage.locator("#dialogs .in-pend-row:not(.is-skip)").count(), 5, "#6 弹窗第 2 批报错后待处理应只剩 5 项");
    t.ok((await dlgPage.textContent("#dialogs .in-pend-fold")).includes("已跳过 (500)"), "#6 弹窗第 2 批报错后应已同步第 1 批的 500 个跳过项");
    t.ok((await dlgPage.textContent(".in-ntc")).includes("有 5 个整合包文件没装上"), "#6 弹窗同步结果后页头常驻提示应更新为 5 个");
    await dlgPage.unroute("**/api/instances/*/import-pending", dlgRoute);

    // 3. #6（pages/task/index.js）：505 项 host 待决全选可下载项分批提交，第 1 批成功、第 2 批报 502，任务页仍同步为剩余 5 项
    const batch505Host = Array.from({ length: 505 }, (_, i) => ({
      id: `t${i}`,
      path: `mods/task-${i}.jar`,
      reason: "host",
      host: "files.example.org",
      urls: [`https://files.example.org/task-${i}.jar`],
      sha1: "da39a3ee5e6b4b0d3255bfef95601890afd80709",
      options: ["skip", "local", "trust"],
    }));
    await t.state({
      trustedHosts: [],
      stage3: {
        tasks: {
          "t-batch-fail": {
            id: "t-batch-fail",
            title: "导入整合包 分批测试（forge 1.20.1）",
            kind: "modpack",
            steps: [{ name: "下载整合包文件", status: "done" }],
            ended: true,
            result: instName,
            warnings: [{ kind: "import-pending", title: "505 个文件待处理" }],
            log: ["整合包导入完成 ✔"],
          },
        },
        instPending: {
          [instName]: { pending: batch505Host, skipped: [] },
        },
      },
    });
    const taskBatchPage = await t.open("#/task/t-batch-fail");
    await taskBatchPage.waitForSelector('.tk-pnd[data-pid="t0"]');
    await taskBatchPage.click('button:has-text("全选可下载项")');
    await taskBatchPage.click('button:has-text("确认这些站点的风险")');

    let tkBatch = 0;
    const tkRoute = async route => {
      if (route.request().method() !== "POST") return route.continue();
      tkBatch++;
      if (tkBatch === 2) {
        return route.fulfill({ status: 502, contentType: "application/json", body: JSON.stringify({ ok: false, error: "模拟任务页第2批失败" }) });
      }
      return route.continue();
    };
    await taskBatchPage.route("**/api/instances/*/import-pending", tkRoute);
    await taskBatchPage.click('button:has-text("应用所选的处理")');
    await taskBatchPage.waitForSelector(".k-toast.is-err");
    await taskBatchPage.waitForFunction(() => document.querySelector('#t-tabs .k-seg-opt[data-value="pend"]')?.textContent.trim() === "没装上的文件 5");
    t.eq(await taskBatchPage.$$eval(".tk-pnd", els => els.length), 5, "#6 任务页第 2 批报错后应已移除第 1 批成功的 500 项，只剩 5 项");
    await taskBatchPage.unroute("**/api/instances/*/import-pending", tkRoute);

    const unexpected = t.errors.filter(e => !String(e).includes("502 (Bad Gateway)"));
    t.eq(unexpected, [], "除预期的 502 响应日志外不应有其他页面报错");
  },

  "重新安装核心任务（kind core）：进行中五步、封面与胶囊高亮，取消确认，取消后标题下写原有核心保持不变、右边给返回服务器": async t => {
    await t.state({ stage4: { coreReinstall: { hold: true } } });
    const id = await rcStart(t, "机械动力整合包");
    const page = await t.open(`#/task/${id}`);
    await page.waitForSelector(".tk-col");
    await t.until(() => page.evaluate(() => (document.querySelector(".tk-lbl")?.textContent || "").includes("forge-1.20.1-47.3.0-installer.jar")),
      "停在下载服务端核心那一步", 5000);
    t.eq(await page.textContent("#t-title"), "正在重新安装核心", "进行中的标题");
    t.eq(await page.$$eval(".tk-step > span:last-child", els => els.map(e => e.textContent)),
      ["解析版本信息", "准备 Java 运行时", "下载服务端核心", "安装服务端", "替换核心文件"], "五步");
    t.eq(await page.textContent(".tk-cn"), "机械动力整合包", "封面是这台服务器");
    t.ok((await page.textContent(".tk-cs")).includes("1.20.1"), "封面副行带版本：" + await page.textContent(".tk-cs"));
    t.eq(await page.$$eval("#dock .dock-item.on", els => els.map(e => e.dataset.dock)), ["home"], "从详情页发起的任务高亮主页");
    t.eq((await page.textContent("#t-cancel")).trim(), "取消安装", "取消键的字");

    await page.click("#t-cancel");
    await page.waitForSelector("#dialogs .k-dlg");
    t.eq(await page.evaluate(() => {
      const d = document.querySelector("#dialogs .k-dlg");
      return [d.querySelector(".k-dlg-title").textContent, d.querySelector(".k-dlg-body").textContent,
        ...[...d.querySelectorAll(".k-dlg-acts .k-btn")].map(b => b.textContent.trim())];
    }), ["取消重新安装「机械动力整合包」的核心？", "将停止安装并清理临时文件，原有核心保持不变。", "继续安装", "取消安装"], "取消确认框");
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.textContent("#t-title")) === "已取消重新安装", "取消后标题", 5000);
    t.eq(await page.textContent("#t-sub"), "原有核心保持不变", "取消后标题下面");
    t.eq(await page.locator("#t-retry").count(), 0, "取消后没有重试");
    const snap = t.mock.state.taskList.find(x => x.id === id);
    t.eq([snap.cancelled, snap.error], [true, "已取消，原有核心保持不变"], "仿真后端按已取消结束");
    // 12-06 作者定：和换地图一样，取消以后右边给「返回服务器」，回到这台的控制台
    t.eq(await page.locator("#t-back-edit").count(), 0, "没有表单可回，不给「返回修改」");
    t.eq((await page.textContent("#t-go")).trim(), "返回服务器", "取消后右边的键");
    await page.click("#t-go");
    await t.until(() => page.evaluate(() => decodeURIComponent(location.hash).endsWith("/inst/机械动力整合包/console")), "回到这台的控制台");
  },

  "重新安装核心任务（kind core）：失败标题下写原有核心保持不变，重试另起一个并跑完，完成回到服务器": async t => {
    await t.state({ stage4: { coreReinstall: { fail: "多次尝试后仍下载失败（api.papermc.io: 读取超时）" } } });
    const id = await rcStart(t, "群组代理");
    const page = await t.open(`#/task/${id}`);
    await page.waitForSelector(".tk-col");
    await t.until(async () => (await page.textContent("#t-title")) === "重新安装核心失败", "任务失败", 6000);
    t.eq(await page.textContent("#t-sub"), "原有核心保持不变", "失败时标题下面写原有核心保持不变");
    t.eq((await page.textContent("#t-retry")).trim(), "重试", "失败了有重试");
    t.eq(await page.locator("#t-back-edit").count(), 0, "没有表单可回，不给「返回修改」");

    await t.state({ stage4: { coreReinstall: { fail: "" } } });
    await page.click("#t-retry");
    await t.until(() => page.evaluate(() => location.hash === "#/task/task-core-2"), "重试另起一个任务");
    await t.until(async () => (await page.textContent("#t-title")) === "核心已重新安装", "重试的任务跑完", 10000);
    t.eq(await page.textContent("#t-sub"), "下次启动该服务器时生效", "完成后标题下面");
    t.eq((await page.textContent("#t-go")).trim(), "完成，返回服务器", "完成键的字");
    await page.click("#t-go");
    await t.until(() => page.evaluate(() => decodeURIComponent(location.hash).endsWith("/inst/群组代理/console")), "回到这台的控制台");
  },

  "下载中换线路（B5-40）：netSwitch 写「已切换至 xxx（原线路速度过慢）」，悬停说明，和重试同时有时说更近的那件": async t => {
    const base = {
      title: "导入整合包 齿轮之城（forge 1.20.1）",
      kind: "modpack",
      steps: [{ name: "下载服务端核心", status: "running" }],
      label: "下载 server.jar",
      done: 17 * 1024 * 1024,
      total: 47 * 1024 * 1024,
      ended: false,
      log: ["从 bmclapi2.bangbang93.com 下载 server.jar 速度过慢（约 38 KB/秒），已切换至 piston-data.mojang.com"],
    };
    await t.state({
      stage3: {
        tasks: {
          "t-sw": { ...base, id: "t-sw", netSwitch: { host: "piston-data.mojang.com", from: "bmclapi2.bangbang93.com", ago: 2 } },
          // 换过线路以后新线路又重试了一次（更近）：说重试
          "t-sw-retry": {
            ...base, id: "t-sw-retry",
            netSwitch: { host: "piston-data.mojang.com", from: "bmclapi2.bangbang93.com", ago: 6 },
            net: { count: 1, host: "piston-data.mojang.com", what: "下载失败", ago: 1 },
          },
          // 待装清单、已装模组的在线更新也接了换线路（复审 5-2）：任务页照样出这条黄条
          "t-sw-mods": {
            ...base, id: "t-sw-mods", title: "安装待装清单 生存服", kind: "mods",
            steps: [{ name: "下载模组", status: "running" }], label: "下载 sodium-0.5.8.jar",
            log: ["从 mod.mcimirror.top 下载 sodium-0.5.8.jar 速度过慢（约 38 KB/秒），已切换至 cdn.modrinth.com"],
            netSwitch: { host: "cdn.modrinth.com", from: "mod.mcimirror.top", ago: 1 },
          },
          "t-sw-upd": {
            ...base, id: "t-sw-upd", title: "更新「生存服」的 sodium-0.5.8.jar", kind: "mods-update",
            steps: [{ name: "下载新版本文件", status: "running" }], label: "下载 sodium-0.6.0.jar",
            log: ["从 mod.mcimirror.top 下载 sodium-0.6.0.jar 速度过慢（约 38 KB/秒），已切换至 cdn.modrinth.com"],
            netSwitch: { host: "cdn.modrinth.com", from: "mod.mcimirror.top", ago: 1 },
          },
        },
      },
    });
    const page = await t.open("#/task/t-sw", { query: "?slowMs=60000" });
    await page.waitForSelector(".tk-slow");
    t.eq((await page.textContent(".tk-slow-txt")).trim(), "已切换至 piston-data.mojang.com（原线路速度过慢）", "换线路以后黄条照草图写");
    t.eq(await page.$eval(".tk-slow", el => el.getAttribute("data-tip") || el.getAttribute("title")),
      "原线路下载速度持续过慢，已自动切换至测速更快的线路继续下载。", "换线路的悬停说明照草图");

    await page.evaluate(() => { location.hash = "#/task/t-sw-retry"; });
    await page.waitForFunction(() => (document.querySelector(".tk-slow-txt")?.textContent || "").includes("已重试"));
    t.ok((await page.textContent(".tk-slow-txt")).includes("piston-data.mojang.com 下载失败，已重试 1 次"), "重试比换线路更近时说重试");

    for (const id of ["t-sw-mods", "t-sw-upd"]) {
      await page.evaluate(h => { location.hash = h; }, `#/task/${id}`);
      await page.waitForFunction(() => (document.querySelector(".tk-slow-txt")?.textContent || "").includes("cdn.modrinth.com"));
      t.eq((await page.textContent(".tk-slow-txt")).trim(), "已切换至 cdn.modrinth.com（原线路速度过慢）", `${id} 的任务页也出换线路的黄条`);
    }
  },
};

// 重新安装核心（B5-34）：直接向仿真后端发起一次，返回任务编号
async function rcStart(t, name) {
  await t.startMock();
  const r = await fetch(t.url(`/api/instances/${encodeURIComponent(name)}/core/reinstall`), { method: "POST" });
  const j = await r.json();
  if (!r.ok) throw new Error(`发起重新安装核心失败：HTTP ${r.status} ${j.error}`);
  return j.data.taskId;
}
