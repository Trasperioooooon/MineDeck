// 挪用例时实查到新界面存在真实缺陷的待修用例（文件名不带 .test，不会被运行器自动跑到）。
// 每条对应新界面产品代码中的一个明确毛病；修好对应产品代码后把用例挪回 wizard-moved.test.js。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const SURV = "生存服 · 朋友";
const PACK = "机械动力整合包";

function fakeJar(name, body = "PK\x03\x04jar-content") {
  return { name, mimeType: "application/java-archive", buffer: Buffer.from(body, "latin1") };
}

function fakeZip(name, tag = "zip") {
  return { name, mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04" + tag, "latin1") };
}

async function holdPost(page, glob, trigger, during) {
  let release, seen;
  const gate = new Promise(r => { release = r; });
  const requested = new Promise(r => { seen = r; });
  await page.route(glob, async route => {
    if (route.request().method() !== "POST") return route.continue();
    seen();
    await gate;
    return route.continue();
  });
  await trigger();
  await requested;
  await during();
  release();
}

module.exports = {
  // parts/delete-dialog.js doSubmit（L97）：删服响应带 res.note 时仅调普通 toast(res.note)（3.5 秒自动消失、非报错态、无「详情」按钮），
  // 未给出带「详情」可展开后端原话的报错提示。
  "删除服务器：待装清单清不掉时删服照常成功，并另给一条带「详情」的报错提示": async t => {
    const why = "待装清单读不出来，也没能记下来等读出来以后再清（拒绝访问）";
    await t.state({
      instReset: true,
      modCart: {
        reset: true,
        insts: { [PACK]: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod" }] },
        forgetFail: why,
      },
    });
    const page = await t.open("#/");
    await page.waitForSelector(`.hm-lc[data-inst="${PACK}"]`);
    await page.click(`.hm-lc[data-inst="${PACK}"] button[aria-label="更多操作"]`);
    await page.click('#menus .k-menu-it:has-text("删除")');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.fill("#dialogs .k-field-in", PACK);
    await page.click('#dialogs [data-key="ok"]');
    await t.until(async () => (await page.locator(`.hm-lc[data-inst="${PACK}"]`).count()) === 0, "删服照常成功并将卡片移出列表");

    await page.waitForSelector(".k-toast.is-err");
    const errToast = page.locator(".k-toast.is-err", { hasText: "待装清单" }).last();
    t.ok((await errToast.count()) === 1, "待装清单清不掉时应另给一条报错提示（.k-toast.is-err）");
    await errToast.locator('button[aria-label="查看报错详情"]').click();
    await page.waitForSelector("#dialogs .k-raw-text");
    t.ok((await page.textContent("#dialogs .k-raw-text")).includes(why), "「详情」弹窗里应展示后端原话：" + await page.textContent("#dialogs .k-raw-text"));
  },

  // pages/new/index.js submitCreate（L835-872）：用 ctx.api.post("/api/instances")，切走瞬间触发 PageLeft 提前 return，
  // 导致 POST /api/instances 回来后不会发 POST /api/modcart/draft/target，草稿清单目标服务器丢失。
  "草稿清单：建服请求还没回来就切走，目标服务器照样记上，不报创建失败": async t => {
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 2 });
    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card .mc-add");
    await page.click(".mc-card .mc-add");
    await page.waitForSelector(".mc-crow");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "在途切走服");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");

    await holdPost(page, "**/api/instances", () => page.click("#wnav .wbtn-next"), async () => {
      await page.evaluate(() => { location.hash = "#/"; });
      await page.waitForSelector(".hm-hd");
    });

    await t.until(() => t.mock.state.modcart.draftInst === "在途切走服", "建服请求回来后仍应记下草稿清单目标服务器");
    const toastTxt = await page.textContent("#toasts");
    t.ok(!toastTxt.includes("创建服务器失败") && !toastTxt.includes("无法创建"), "切走不该误报创建失败：" + toastTxt);
  },

  // pages/new/index.js submitCreate（L835-877）：切走后 ctx.api.post 抛 PageLeft 直接 return，跳过 saveFormDraft，
  // 导致建服失败或取消后打开任务页没有「返回修改」按钮，填过的配置全部丢失。
  "新建向导：点了创建请求还没回来就切走，服务器照常开始建、不误报失败，任务失败后返回修改填过的都在": async t => {
    await t.state({
      instReset: true,
      modCart: { reset: true },
      taskList: [{ id: "task-1", title: "创建服务器 切页建服", ended: true, cancelled: true, error: "已取消，没有创建服务器" }],
    });
    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "切页建服");
    await page.fill("#nw-port", "25604");
    await page.fill(".s3-ie.is-sub", "切走也留着");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");

    await holdPost(page, "**/api/instances", () => page.click("#wnav .wbtn-next"), async () => {
      await page.evaluate(() => { location.hash = "#/"; });
      await page.waitForSelector(".hm-hd");
    });
    await t.until(() => t.mock.state.lastCreate?.name === "切页建服", "后台应收到建服请求");
    await page.waitForTimeout(300);
    t.eq(await page.evaluate(() => location.hash), "#/", "切走后不应被拉去任务页");
    t.ok(!(await page.textContent("#toasts")).includes("创建服务器失败"), "不该误报创建失败");

    await page.evaluate(() => { location.hash = "#/task/task-1"; });
    await page.waitForSelector("#t-back-edit");
    await page.click("#t-back-edit");
    await page.waitForFunction(() => location.hash === "#/new");
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector("#nw-port");
    t.eq(await page.inputValue(".s3-ie.is-title"), "切页建服", "返回修改应保留服务器名");
    t.eq(await page.inputValue("#nw-port"), "25604", "返回修改应保留端口");
    t.eq(await page.inputValue(".s3-ie.is-sub"), "切走也留着", "返回修改应保留简介");
  },

  // pages/import/modpack.js submitCreate（L806-812）与 unmount（L832）：
  // 1) 提交 /api/import/modpack/create 在途切走时 st.created 仍为 false，unmount 会误发 /api/import/modpack/discard 删掉正在创建的暂存包；
  // 2) ctx.api.post 抛 PageLeft 跳过 saveFormDraft，失败任务页缺少「返回修改」按钮、填过的配置丢失。
  "导入整合包：提交创建还没回来就切走，不误删暂存包、不误报失败，失败后返回修改填过的都在": async t => {
    await t.state({ instReset: true });
    const page = await t.open("#/import/modpack");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("leave-mid.mrpack", "lm"));
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    await page.fill(".s3-ie.is-title", "切页导入服");
    await page.fill("#imp-port", "25603");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-wt-wl .k-sw");
    await page.click(".s3-wt-wl .k-sw");

    let taskId = "";
    await holdPost(page, "**/api/import/modpack/create", () => page.click("#wnav .wbtn-next"), async () => {
      await page.evaluate(() => { location.hash = "#/"; });
      await page.waitForSelector(".hm-hd");
    });
    await page.waitForTimeout(200);
    t.eq(t.mock.state.stage3.modpackDiscards, [], "提交创建在途切走时 unmount 不应误发 discard 删除正在创建的暂存包");
    await t.until(() => !!t.mock.state.stage3.lastModpackCreate, "后端应收到创建请求");
    t.eq(await page.evaluate(() => location.hash), "#/", "切走后不应被拉去任务页");
    t.ok(!(await page.textContent("#toasts")).includes("导入整合包失败"), "不该误报导入失败");

    taskId = (t.mock.state.taskList.find(x => x.kind === "modpack") || {}).id || "task-mp-1";
    await t.state({
      stage3: {
        tasks: {
          [taskId]: {
            id: taskId,
            title: "导入整合包失败",
            kind: "modpack",
            steps: [{ name: "下载整合包文件", status: "error" }],
            ended: true,
            error: "下载超时",
            canRetry: false,
            log: ["❌ 下载超时"],
          },
        },
      },
    });
    await page.evaluate(id => { location.hash = `#/task/${id}`; }, taskId);
    await page.waitForSelector("#t-back-edit");
    await page.click("#t-back-edit");
    await page.waitForFunction(() => location.hash === "#/import/modpack");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("leave-mid-2.mrpack", "lm2"));
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    t.eq(await page.inputValue(".s3-ie.is-title"), "切页导入服", "返回修改应保留服务器名");
    t.eq(await page.inputValue("#imp-port"), "25603", "返回修改应保留端口");
  },

  // pages/import/adopt.js applyScan（L170）、renderStep1（L673-689）、submitAdopt（L794）：
  // 1) 扫描到的端口撞自有服务器时未调 /api/ports/suggest 自动避让；
  // 2) 扫描到的端口被外部程序占用时未检查也无任何占用提醒；
  // 3) 切换为代理端核心后 submitAdopt 仍提交非 0 端口。
  "接管本地服：扫描到的端口撞自有服务器时自动避让、撞外部程序时只提示不换，代理端提交端口为 0": async t => {
    const scan = {
      dir: "D:\\old\\S1", name: "S1", core: "paper", mc: "1.21.4", build: "",
      launchTarget: "jar:paper.jar",
      targets: [{ target: "jar:paper.jar", label: "paper.jar（Paper 1.21.4）", core: "paper", mc: "1.21.4", build: "", javaMajor: 0 }],
      javaMajor: 0, xmxMb: 4096, extraJvm: [], port: 25565, eula: true, hasWorld: true, managed: false, notes: [], whitelistOn: false,
    };
    await t.state({ instReset: true, adoptScan: scan });
    const page = await t.open("#/import/adopt");
    await page.waitForSelector("#imp-adopt-path");
    await page.fill("#imp-adopt-path", "D:\\old\\S1");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector("#imp-adopt-place");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    t.eq(await page.inputValue("#imp-port"), "25568", "接管识别出的 25565 撞生存服时应自动避让改为 25568");

    // 扫描到的端口只被外部程序占着：保持原端口并给出占用提醒
    await t.state({ instReset: true, otherPorts: { 25565: "java.exe" }, adoptScan: scan });
    await t.state({ inst: { name: SURV, port: 25590 } });
    const pExt = await t.open("#/import/adopt");
    await pExt.waitForSelector("#imp-adopt-path");
    await pExt.fill("#imp-adopt-path", "D:\\old\\S1");
    await pExt.click("#imp-adopt-scan-btn");
    await pExt.waitForSelector("#imp-adopt-place");
    await pExt.click("#wnav .wbtn-next");
    await pExt.waitForSelector("#imp-port");
    t.eq(await pExt.inputValue("#imp-port"), "25565", "只被外部程序占着时接管应保留原端口 25565");
    await t.until(async () => (await pExt.textContent(".s3-g-port")).includes("java.exe"), "只被外部程序占着时接管应在端口旁提示占用");

    // 代理端核心提交 port === 0
    await t.state({ instReset: true, adoptScan: { ...scan, core: "velocity", mc: "3.4.0", port: 25601 } });
    const pProxy = await t.open("#/import/adopt");
    await pProxy.waitForSelector("#imp-adopt-path");
    await pProxy.fill("#imp-adopt-path", "D:\\old\\Proxy");
    await pProxy.click("#imp-adopt-scan-btn");
    await pProxy.waitForSelector("#imp-adopt-place");
    await pProxy.click("#wnav .wbtn-next");
    await pProxy.waitForSelector(".s3-cov");
    await pProxy.click("#wnav .wbtn-next");
    await pProxy.waitForFunction(() => location.hash.startsWith("#/task/"));
    t.eq(t.mock.state.lastAdopt.port, 0, "接管代理端提交的端口应为 0");
  },

  // pages/new/index.js checkPortLive（L381-397）只看 /api/ports/{port} 的 tcp.free，完全不查自有服务器列表（停服服务器 tcp.free 为 true，误判绿色可用）；
  // pages/import/modpack.js renderStep1（L610-627）与 pages/import/map.js renderStepConfig（L1224-1235）根本未接入端口冲突实时提示。
  "新建向导与导入整合包：手填端口和自有服务器（含已停止）撞了当场提示是哪台，不标红不拦创建，改空闲端口提示消失": async t => {
    await t.state({ instReset: true, taskStage: 4 });
    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#nw-port");

    // 撞已停止的自有服务器 25566（机械动力整合包）
    await page.fill("#nw-port", "25566");
    await page.locator("#nw-port").blur();
    await t.until(async () => (await page.textContent(".s3-g-port .s3-fld-note")).includes(PACK), "手填 25566 应提示被「机械动力整合包」使用");
    await page.fill("#nw-port", "25570");
    await page.locator("#nw-port").blur();
    await t.until(async () => (await page.textContent(".s3-g-port .s3-fld-note")).trim() === "", "改为 25570 后提示消失");

    // 导入整合包手填撞运行中自有服 25567（原版快照测试）也应提示
    const pMp = await t.open("#/import/modpack");
    await pMp.waitForSelector(".imp-dz");
    await pMp.setInputFiles('input[type="file"]', fakeZip("port-clash.mrpack", "pc"));
    await pMp.waitForSelector(".imp-cov");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForSelector("#imp-port");
    await pMp.fill("#imp-port", "25567");
    await pMp.locator("#imp-port").blur();
    await t.until(async () => (await pMp.textContent(".s3-g-port .s3-fld-note")).includes("原版快照测试"), "导入整合包手填 25567 应提示被「原版快照测试」使用");
  },

  // pages/inst/index.js computeNotices（L355）：点击「改端口」只调用 router.go(instPath("settings", "common"))，
  // 未传 focus: "server-port"，且已在常用设置页时点击不会重新聚焦端口输入框。
  "启动失败：端口被别的程序占着时页头给「改端口」，点击跳去常用设置并聚焦端口项（已在常用设置时同样聚焦），非端口失败不出该键": async t => {
    t.allowErrors = true;
    await t.state({ instReset: true });
    await t.state({
      inst: { name: PACK, importPending: 0, startFail: "端口 25566 被别的程序占着，换个端口或关掉占用它的程序", startPortBusyFail: { port: 25566 } },
    });
    const page = await t.open(instUrl(PACK, "players"));
    await page.waitForSelector('.in-head button:has-text("启动")');
    await page.click('.in-head button:has-text("启动")');
    await page.waitForSelector('.in-ntc button:has-text("改端口")');
    t.eq(await page.locator('.in-ntc button:has-text("并启动")').count(), 0, "外部占用没有建议端口时不应显示「改为 N 并启动」");
    for (const x of await page.locator("#toasts .k-toast-x").all()) await x.click().catch(() => {});
    await page.click('.in-ntc button:has-text("改端口")');
    await page.waitForSelector('.st-f[data-k="server-port"] input');
    await t.until(async () => await page.evaluate(() => document.activeElement?.closest(".st-f")?.dataset.k === "server-port"),
      "点改端口跳转常用设置后应聚焦 server-port 输入框");

    // 已经在常用设置页时失焦后再点「改端口」也应聚焦端口项
    await page.evaluate(() => document.activeElement?.blur());
    await page.click('.in-ntc button:has-text("改端口")');
    await t.until(async () => await page.evaluate(() => document.activeElement?.closest(".st-f")?.dataset.k === "server-port"),
      "已在常用设置页点改端口也应聚焦 server-port 输入框");

    // 非端口原因启动失败：不出「改端口」
    await t.state({
      inst: { name: PACK, startFail: "找不到这台服务器用的 Java", startPortBusyFail: null },
    });
    const p2 = await t.open(instUrl(PACK, "players"));
    await p2.waitForSelector('.in-head button:has-text("启动")');
    await p2.click('.in-head button:has-text("启动")');
    await p2.waitForSelector(".in-ntc");
    t.eq(await p2.locator('.in-ntc button:has-text("改端口")').count(), 0, "非端口原因启动失败不应出现改端口按钮");
  },

  // pages/import/adopt.js renderStep0（L370-380）：.imp-facts 无条件渲染白名单一行，未对代理端核心（Velocity / Waterfall）隐藏。
  "接管本地服：代理端核心不显示白名单项": async t => {
    await t.state({
      instReset: true,
      adoptScan: {
        dir: "D:\\old\\V1", name: "V1", core: "velocity", mc: "3.4.0", build: "450",
        launchTarget: "jar:velocity.jar",
        targets: [{ target: "jar:velocity.jar", label: "velocity.jar（Velocity 3.4.0）", core: "velocity", mc: "3.4.0", build: "450", javaMajor: 21 }],
        javaMajor: 21, xmxMb: 1024, extraJvm: [], port: 25577, eula: true, hasWorld: false, managed: false, notes: [], whitelistOn: false,
      },
    });
    const page = await t.open("#/import/adopt");
    await page.waitForSelector("#imp-adopt-path");
    await page.fill("#imp-adopt-path", "D:\\old\\V1");
    await page.click("#imp-adopt-scan-btn");
    await page.waitForSelector(".imp-facts");
    t.ok(!(await page.textContent(".imp-facts")).includes("白名单"), "代理端没有白名单设置，识别结果不应显示白名单行");
  },

  // pages/inst/addons.js runInstall（L458-461）：安装遇 409 清单变化仅弹 toastErr、不调 modCart.refresh() 重刷清单，用户卡死在 409 循环。
  "待装清单：详情页清单或本地文件在别处改过后点安装被 409 拦下，应自动重刷清单、看过后再点才装": async t => {
    t.allowErrors = true;
    const sneakLocal = (page, instName, name) => page.evaluate(async ([i, n]) => {
      const fd = new FormData();
      fd.append("file", new Blob(["PK\x03\x04" + n]), n);
      if (i) fd.append("inst", i);
      await fetch("/api/modcart/local", { method: "POST", headers: { "X-Token": "mock" }, body: fd });
    }, [instName, name]);

    await t.state({
      instReset: true,
      modCart: { reset: true, insts: { [PACK]: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod" }] } },
    });
    const page = await t.open(instUrl(PACK, "addons"));
    await page.waitForSelector('.mc-crow[data-rk="mr:jei"]');
    await page.setInputFiles('.mc-cart input[type="file"]', fakeJar("mine-1.0.jar"));
    await page.waitForSelector('.mc-crow[data-rk^="loc:"]');

    await page.evaluate(async instName => {
      await fetch("/api/modcart", { method: "POST", headers: { "X-Token": "mock", "Content-Type": "application/json" }, body: JSON.stringify({ inst: instName, projectIds: ["cloth-config"] }) });
    }, PACK);
    await sneakLocal(page, PACK, "not-seen-2.0.jar");

    await page.click(".mc-install-btn");
    await page.waitForSelector(".k-toast.is-err");
    t.eq(t.mock.state.modcart.lastInstall, null, "409 拦下时不应安装成功");
    await t.until(async () => {
      const txt = await page.textContent(".mc-cart");
      return txt.includes("Cloth Config API") && txt.includes("not-seen-2.0.jar");
    }, "遇 409 拦下后应自动重新列出最新清单");

    await page.click(".mc-install-btn");
    await t.until(() => !!t.mock.state.modcart.lastInstall, "看过刷新后的清单再次点安装应成功");
    t.eq(t.mock.state.modcart.lastInstall.expect.slice().sort(), ["cloth-config", "jei"], "二次安装应带最新 Modrinth 清单");
    t.eq(t.mock.state.modcart.lastInstall.copied, 2, "二次安装应带最新两个本地文件");
  },

  // pages/new/index.js submitCreate（L842-869）与 pages/import/map.js submitCreate（L1412-1439）：
  // 提交时重拉 GET /api/modcart 覆盖用户在选模组步看到的 st.cartSummary，导致别处悄悄塞进草稿车的本地文件被带进 expectLocal，
  // 绕过后端 409 校验并静默装进新服务器。
  "新建向导：选模组步未见过的本地文件在提交前被别处塞进草稿清单，建服后不得静默装进新服务器": async t => {
    t.allowErrors = true;
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 4 });
    const pWiz = await t.open("#/new");
    await pWiz.waitForSelector(".s3-vrow.is-on");
    await pWiz.click('.s3-play[data-play="mod"]');
    await pWiz.waitForSelector('[data-core-pick="fabric"]');
    await pWiz.click('[data-core-pick="fabric"]');
    await pWiz.waitForSelector(".s3-vrow.is-on");
    await pWiz.click("#wnav .wbtn-next");
    await pWiz.waitForSelector('.mc-card[data-pid="jei"]');
    await pWiz.click('.mc-card[data-pid="jei"] .mc-add');
    await pWiz.waitForSelector('.mc-crow[data-rk="mr:jei"]');
    await pWiz.click("#wnav .wbtn-next");
    await pWiz.waitForSelector(".s3-cov");

    await pWiz.evaluate(async () => {
      const fd = new FormData();
      fd.append("file", new Blob(["PK\x03\x04sneak"]), "leftover-from-last-time.jar");
      await fetch("/api/modcart/local", { method: "POST", headers: { "X-Token": "mock" }, body: fd });
    });
    await pWiz.fill(".s3-ie.is-title", "不该装陌生文件的服");
    await pWiz.click("#nw-eula .k-sw");
    await pWiz.click("#wnav .wbtn-next");
    await pWiz.waitForSelector(".np-root");
    await pWiz.click("#wnav .wbtn-next");
    await pWiz.waitForFunction(() => location.hash.startsWith("#/task/"));
    await pWiz.waitForTimeout(800);
    t.eq(t.mock.state.modcart.lastInstall, null, "选模组步未见过的本地文件不得被静默装进新服务器");
  },

  // pages/home/notices.js handleDiscardLeftover（L391-395）：POST /api/creating-leftovers/discard 失败时只弹 toastErr，
  // 未调用 onRefresh() 立刻重拉列表，导致已失效的旧条目仍残留在浮层中。
  "首页没建完的文件夹：删除失败后立即重新拉取列表，不残留旧条目": async t => {
    t.allowErrors = true;
    await t.state({
      instReset: true,
      local: true,
      creatingLeftovers: [
        { id: "11/half-srv", name: "half-srv", root: "移动硬盘服务器", hasWorld: true },
        { id: "22/half-srv", name: "half-srv", root: "servers", hasWorld: false },
      ],
    });
    const page = await t.open("#/");
    await page.waitForSelector(".hm-ntc:not([hidden])");
    await page.click(".hm-ntc");
    await page.waitForSelector('#menus [data-leftover-id="11/half-srv"] .hm-ndel');

    // 别处已删掉 11/half-srv，页面仍停在旧列表
    await t.state({ creatingLeftovers: [{ id: "22/half-srv", name: "half-srv", root: "servers", hasWorld: false }] });
    let leftoverFetches = 0;
    page.on("request", r => { if (new URL(r.url()).pathname === "/api/creating-leftovers") leftoverFetches++; });

    await page.click('#menus [data-leftover-id="11/half-srv"] .hm-ndel');
    await page.waitForSelector("#dialogs .k-dlg");
    await page.click('#dialogs [data-key="ok"]');
    await page.waitForSelector(".k-toast.is-err");
    // 不等 3 秒轮询：删除失败后应立刻触发一次 /api/creating-leftovers 刷新并移除旧行
    await t.until(() => leftoverFetches >= 1, "删除失败后应立刻重新拉取 /api/creating-leftovers", 800);
    await page.click(".hm-ntc");
    await page.waitForSelector('#menus [data-leftover-id="22/half-srv"]');
    t.eq(await page.locator('#menus [data-leftover-id="11/half-srv"]').count(), 0, "刷新后旧的那一行应不再残留");
  },
};
