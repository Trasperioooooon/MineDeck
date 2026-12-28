// 从旧界面 tests.js 挪到新界面的回归用例，覆盖首页、新建向导、四条导入流程、任务进度页、插件与待装清单、以及导出交接包弹窗。
// 重点盯默认端口避让与冲突提示、草稿待装清单衔接与容错、本地文件上传与校验、导入/接管表单防误操作与返回修改、
// 任务页告警/跳过清单/待决校验与取消态、导出交接包目录自建与 Linux/远程边界。
// 挪的过程中查出新界面自己的一些毛病，修好以后用例也并在这里（2026-12-21）。
"use strict";

const instUrl = (name, tail) => `#/inst/${encodeURIComponent(name)}/${tail}`;
const SURV = "生存服 · 朋友";
const PACK = "机械动力整合包";

function watchReqs(page, pred) {
  const list = [];
  page.on("request", req => {
    const u = new URL(req.url());
    const pathname = decodeURIComponent(u.pathname);
    if (!pred(req, pathname, u)) return;
    let body = null;
    try { body = req.postData() ? JSON.parse(req.postData()) : null; } catch { body = req.postData(); }
    list.push({ method: req.method(), path: pathname, query: u.search, body });
  });
  return list;
}

function fakeJar(name, body = "PK\x03\x04jar-content") {
  return { name, mimeType: "application/java-archive", buffer: Buffer.from(body, "latin1") };
}

function fakeZip(name, tag = "zip") {
  return { name, mimeType: "application/zip", buffer: Buffer.from("PK\x03\x04" + tag, "latin1") };
}

// 把 glob 的 POST 扣住：发出去以后先跑 during，再放行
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

// 按住第一次读草稿清单的请求（GET /api/modcart），后面的照常放行；reads() 是读回来过几次
async function holdFirstCartRead(page) {
  let release = null, reads = 0;
  page.on("response", r => { if (r.request().method() === "GET" && new URL(r.url()).pathname === "/api/modcart") reads++; });
  await page.route("**/api/modcart", async route => {
    if (!release) await new Promise(r => { release = r; });
    await route.continue();
  });
  return { held: () => !!release, release: () => release(), reads: () => reads };
}

async function openExportFromInst(page, name = PACK) {
  await page.evaluate(h => { location.hash = h; }, instUrl(name, "console"));
  await page.waitForSelector('.in-head button[aria-label="更多操作"]');
  for (const x of await page.locator("#toasts .k-toast-x").all()) await x.click().catch(() => {});
  await page.click('.in-head button[aria-label="更多操作"]');
  await page.waitForSelector('#menus .k-menu-it:has-text("导出交接包")');
  await page.click('#menus .k-menu-it:has-text("导出交接包")');
  await page.waitForSelector("#dialogs .k-dlg");
}

async function wizardToPaperCart(page) {
  await page.waitForSelector(".s3-vrow.is-on");
  await page.click("#wnav .wbtn-next");
  await page.waitForSelector(".mc-card");
}

async function wizardToConfig(page, { play = "vanilla", core = "" } = {}) {
  await page.waitForSelector(".s3-vrow.is-on");
  if (play) {
    await page.click(`.s3-play[data-play="${play}"]`);
    if (core) {
      await page.waitForSelector(`[data-core-pick="${core}"]`);
      await page.click(`[data-core-pick="${core}"]`);
    }
    await page.waitForSelector(".s3-vrow.is-on");
  }
  await page.click("#wnav .wbtn-next");
  if (play !== "vanilla") {
    await page.waitForSelector(".mc-card");
    await page.click("#wnav .wbtn-next");
  }
  await page.waitForSelector("#nw-port");
}

// 用仿真后端触发过期，走页面现有的登录框。等共享数据重新取回，避免只检查退场中的旧节点。
async function loginAgain(t, page, { paste = false, trigger } = {}) {
  t.allowStatus(401);
  await t.state({ requireLogin: true, listenMode: "lan", lanSet: true, lanPassword: "mock-password" });
  if (trigger) await trigger();
  else await page.evaluate(async () => {
    const { api } = await import("./js/core/api.js");
    await api.get("/api/app").catch(e => { if (!e.needLogin) throw e; });
  });
  const pw = '.k-dlg input[type="password"]';
  await page.waitForSelector(pw);
  const fresh = ["/api/app", "/api/instances"].map(path => page.waitForResponse(r => new URL(r.url()).pathname === path && r.status() === 200));
  if (paste) await page.evaluate(() => { location.hash = "#token=mock"; });
  else {
    await page.fill(pw, "mock-password");
    await page.click('.k-dlg [data-key="ok"]');
  }
  await Promise.all(fresh);
  await page.waitForSelector(pw, { state: "detached" });
  await page.waitForSelector("#pages > .pg:not([inert])");
}

module.exports = {
  "向导待装清单：兼容旧草稿，原版单独分类，混合核心按模组核对": async t => {
    const page = await t.open("#/");
    const got = await page.evaluate(async () => {
      const { createDraftCheck } = await import("./js/parts/create/submit.js");
      const { nounOfCore } = await import("./js/parts/inst-util.js");
      const check = async (family, core, items = [], local = []) => {
        const calls = [];
        const api = {
          get: async path => { calls.push(path); return { items, local }; },
          post: async path => { calls.push(path); },
        };
        const draft = createDraftCheck(api, family);
        const changed = draft.pick(core);
        await draft.pending;
        return [changed, draft.fields, calls];
      };
      return [
        await check("", "paper", [], [{}]),
        await check("插件", "velocity", [], [{}]),
        await check("plugin", "paper", [], [{}]),
        await check("模组", "mohist", [], [{}]),
        await check("原版", "vanilla", [], [{}]),
        await check("plugin", "banner", [{ pickedCore: "mohist", kind: "plugin" }]),
        await check("mod", "purpur", [{ kind: "plugin" }]),
        await check("plugin", "forge", [{ kind: "mod" }]),
        await check("mod", "vanilla", [{ kind: "mod" }]),
        await check("vanilla", "waterfall", [], [{}]),
        await check("mod", "paper", [{ pickedCore: "fabric", kind: "plugin" }]),
        [nounOfCore("PAPER"), nounOfCore("velocity"), nounOfCore("mohist"), nounOfCore("banner")],
      ];
    });
    const plugin = { lastAddonFamilyId: "plugin", lastAddonFamily: "插件" };
    const mod = { lastAddonFamilyId: "mod", lastAddonFamily: "模组" };
    const vanilla = { lastAddonFamilyId: "vanilla", lastAddonFamily: "原版" };
    const read = ["/api/modcart"], clear = [...read, "/api/modcart/clear"];
    t.eq(got, [
      [false, plugin, []], [false, plugin, []], [false, plugin, []], [false, mod, []], [false, vanilla, []],
      [true, mod, read], [true, plugin, read], [true, mod, read],
      [true, vanilla, clear], [true, plugin, clear], [true, plugin, clear],
      ["插件", "插件", "模组", "模组"],
    ], "首选或同类不读，跨类按项目选择时的核心或类型核对");
  },

  "重登恢复：再次进入新建时默认版本已缓存，仍能取得建议端口和可用内存": async t => {
    await t.state({ local: false, instReset: true });
    const page = await t.open("#/new", { token: null });
    await page.waitForSelector(".s3-vrow.is-on");
    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".hm-hd");
    const mem = watchReqs(page, (r, p) => p === "/api/memcap");
    await loginAgain(t, page, { trigger: () => page.evaluate(() => { location.hash = "#/new"; }) });
    await page.waitForSelector(".s3-vrow.is-on");
    await wizardToConfig(page, { play: "vanilla" });
    await t.until(async () => await page.inputValue("#nw-port") === "25568", "空表单按新建议避开已有端口");
    t.ok(mem.length >= 2, "重新读取系统内存");
  },

  "重登恢复：切换玩法时重新取版本并核对草稿待装清单": async t => {
    await t.state({ local: false, modCart: { reset: true, draft: [{ projectId: "plug", title: "插件", kind: "plugin" }] } });
    const page = await t.open("#/new", { token: null });
    await page.waitForSelector(".s3-vrow.is-on");
    await loginAgain(t, page, { trigger: () => page.click('.s3-play[data-play="mod"]') });
    await t.until(async () => await page.isVisible('.s3-play.is-on[data-play="mod"]') && await page.isVisible(".s3-vrow.is-on"), "保留玩法并恢复版本列表");
    await t.until(() => !t.mock.state.modcart.draft.length, "完成被中断的大类核对");
  },

  "重登恢复：从核心进入插件页时重新读取浏览列表和已有清单": async t => {
    await t.state({ local: false, modCart: { reset: true, draft: [{ projectId: "plug", title: "预选插件", kind: "plugin" }] } });
    const page = await t.open("#/new", { token: null });
    await page.waitForSelector(".s3-vrow.is-on");
    await loginAgain(t, page, { trigger: () => page.click("#wnav .wbtn-next") });
    await t.until(async () => await page.isVisible(".mc-card[data-pid]") && await page.isVisible('.mc-crow[data-rk="mr:plug"]'), "两栏分别重取，不丢预装项");
    t.eq(await page.locator(".mc-crow[data-rk]").count(), 1, "没有重复添加");
  },

  "重登恢复：旧的浏览请求在登录完成后才回 401，只补取一次": async t => {
    await t.state({ local: false });
    const page = await t.open("#/new", { token: null });
    await page.waitForSelector(".s3-vrow.is-on");
    let first, requests = 0;
    await page.route("**/api/modcart/search?**", route => {
      if (++requests === 1) { first = route; return; }
      return route.continue();
    });
    // 清单请求先触发登录，列表请求在重登完成以后才到达页面。
    await loginAgain(t, page, { trigger: () => page.click("#wnav .wbtn-next") });
    await t.until(() => !!first, "已发出列表请求");
    await first.fulfill({ status: 401, json: { ok: false, error: "需要登录" } });
    await t.until(() => page.isVisible(".mc-card[data-pid]"), "原步骤恢复显示");
    t.eq(requests, 2, "仅重读一次");
    t.eq(await page.locator('.k-dlg input[type="password"]').count(), 0, "不要求再次登录");
  },

  "重登恢复：地图的检测结果只认原来的登录，退回重选，填过的配置仍在，能建成": async t => {
    await t.state({ local: false, world: { reset: true }, stage4: { active: true } });
    const page = await t.open("#/import/map", { token: null });
    const next = async () => {
      await page.waitForSelector("#wnav .wbtn-next:not([aria-disabled=true])");
      await page.click("#wnav .wbtn-next");
    };
    const pick = async () => {
      await page.setInputFiles('input[type="file"]', fakeZip("skycity.zip", "sky"));
      await page.waitForSelector(".imp-cov");
      await next();
      await page.waitForSelector(".s3-vrow.is-on");
    };
    const toConfig = async () => {
      await next();
      await page.waitForSelector(".s3-cart-host");
      await next();
      await page.waitForSelector("#imp-port");
    };
    await pick();
    await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    await toConfig();
    await page.fill(".s3-ie.is-title", "我改的名字");
    await page.fill("#imp-port", "25777");
    await page.click("#imp-eula .k-sw");

    await loginAgain(t, page);
    await page.waitForSelector(".imp-dz");
    t.ok((await page.textContent("#imp-qsub")).includes("已填写的配置将保留"), "说明要重新选择地图");

    await pick();
    await toConfig();
    t.eq([await page.inputValue(".s3-ie.is-title"), await page.inputValue("#imp-port"), await page.getAttribute("#imp-eula .k-sw", "aria-checked")],
      ["我改的名字", "25777", "true"], "名称、端口和协议都还在");
    await next();
    await page.waitForSelector(".np-root");
    await next();
    await t.until(() => t.mock.state.lastCreate?.name === "我改的名字", "用新的检测结果建成");
  },

  "重登恢复：进入联机步骤时补齐平台状态，之前的服务器参数仍在": async t => {
    await t.state({ local: true, accounts: { openfrp: { state: "connected" } } });
    const page = await t.open("#/new", { token: null });
    await wizardToConfig(page);
    await page.fill(".s3-ie.is-title", "联机测试");
    await page.click("#nw-eula .k-sw");
    await loginAgain(t, page, { paste: true, trigger: () => page.click("#wnav .wbtn-next") });
    await page.click('.np-vcard[data-via="openfrp"]');
    await t.until(() => page.isVisible(".np-nd"), "已经连接的平台能选节点");
    await page.click("#wnav .wbtn-back");
    t.eq(await page.inputValue(".s3-ie.is-title"), "联机测试", "填过的参数仍在");
  },

  "重登恢复：停在联机步骤时，登录框开多久都不攒网卡查询": async t => {
    await t.state({ local: false });
    const page = await t.open("#/new", { token: null, setup: ctx => ctx.clock.install() });
    await wizardToConfig(page);
    await page.fill(".s3-ie.is-title", "轮询");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    const done = [];
    page.on("response", r => { if (new URL(r.url()).pathname === "/api/net/interfaces" && r.status() === 200) done.push(r); });
    let before = 0;
    await loginAgain(t, page, { trigger: async () => {
      for (let k = 0; k < 12; k++) await page.clock.runFor(5000); // 登录框开着一分钟
      await page.waitForSelector('.k-dlg input[type="password"]');
      before = done.length;
    } });
    await page.waitForTimeout(500);
    t.ok(done.length - before <= 1, `登录后只补一次，实际 ${done.length - before} 次`);
  },

  "重登恢复：交接包与接管进入第二步时取回实际 Java 列表": async t => {
    for (const kind of ["transfer", "adopt"]) {
      await t.state({ requireLogin: false, local: true, stage5: { scannedJavas: [{ major: 19, version: "19.0.1", path: "test/java" }] } });
      const page = await t.open("#/import/" + kind, { token: null });
      if (kind === "transfer") await page.setInputFiles('input[type="file"]', fakeZip("test.mdpack"));
      else {
        await page.fill("#imp-adopt-path", "imports/MyServer");
        await page.click("#imp-adopt-scan-btn");
      }
      await page.waitForSelector(".imp-cov");
      await loginAgain(t, page, { paste: true, trigger: () => page.click("#wnav .wbtn-next") });
      await t.until(() => page.isVisible('.imp-jrow[data-java-major="19"]'), kind + " 重登后能选扫描到的 Java");
    }
  },

  "重登恢复：返回修改后重选包遇到 401，保留端口和名称且不自动重传": async t => {
    for (const [kind, file] of [["modpack", "test.mrpack"], ["transfer", "test.mdpack"], ["map", "skycity.zip"]]) {
      const id = "retry-" + kind;
      await t.state({ local: true, requireLogin: false, world: { reset: true }, stage3: { tasks: {
        [id]: { id, title: "导入失败", kind: kind === "map" ? "" : kind, ended: true, error: "下载超时",
          steps: [{ name: "导入", status: "error" }], log: ["下载超时"] },
      } } });
      const page = await t.open("#/", { token: null });
      // 首次路由会写回首页地址。先等首页挂载，再切到测试任务，避免覆盖刚写入的任务地址。
      await page.waitForSelector(".hm-hd");
      await page.evaluate(async ({ id, kind }) => {
        const { saveFormDraft } = await import("./js/parts/create/handoff.js");
        saveFormDraft(id, { route: "/import/" + kind, flow: kind, state: {
          restoredDraft: true, name: "返回修改", port: "25748", core: "vanilla", mc: "1.19.4",
        } });
        location.hash = "#/task/" + id;
      }, { id, kind });
      await page.click("#t-back-edit");
      await page.waitForSelector(".imp-dz");
      const uploads = watchReqs(page, (r, p) => p.endsWith("/upload"));
      const pick = () => page.setInputFiles('input[type="file"]', fakeZip(file, "sky"));
      await loginAgain(t, page, { paste: true, trigger: pick });
      t.eq(uploads.length, 1, "登录不自动重传");
      t.ok((await page.textContent("#pages")).includes("已填写的配置将保留"), kind + " 仍有返回修改的草稿");
      await pick();
      await page.waitForSelector(".imp-cov");
      await page.click("#wnav .wbtn-next");
      if (kind === "map") {
        await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
        await page.waitForSelector("#wnav .wbtn-next:not([aria-disabled=true])");
        await page.click("#wnav .wbtn-next");
      }
      await page.waitForSelector("#imp-port");
      t.eq(await page.inputValue("#imp-port"), "25748", kind + " 沿用草稿端口");
      t.eq(await page.inputValue(".s3-ie.is-title"), "返回修改", kind + " 沿用草稿名称");
      t.eq(uploads.length, 2, "只手动重传一次");
    }
  },

  "重登恢复：已有配置退回更换整合包，登录后继续保留手动勾选的协议": async t => {
    const page = await t.open("#/import/modpack", { token: null });
    const pick = name => page.setInputFiles('input[type="file"]', fakeZip(name));
    await pick("first.mrpack");
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-back");
    await page.click('[aria-label="重新选择文件"]');
    await loginAgain(t, page, { paste: true, trigger: () => pick("next.mrpack") });
    await pick("next.mrpack");
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    t.eq(await page.getAttribute("#imp-eula .k-sw", "aria-checked"), "true", "换包前的显式选择仍在");
  },

  "登录失效后保留新建向导参数，刷新服务器列表且可以继续创建": async t => {
    await t.state({ local: false });
    const page = await t.open("#/new", { token: null });
    await wizardToConfig(page);
    await page.fill(".s3-ie.is-title", "重登后创建");
    await page.fill("#nw-port", "25749");
    await page.click("#nw-eula .k-sw");
    await loginAgain(t, page);
    t.ok(await page.isVisible("#nw-port"), "停在参数步骤");
    t.eq(await page.inputValue("#nw-port"), "25749", "端口保留");
    t.eq(await page.inputValue(".s3-ie.is-title"), "重登后创建", "名称保留");
    t.eq(await page.getAttribute("#nw-eula .k-sw", "aria-checked"), "true", "手动勾选的协议仍在");
    t.ok(!t.mock.state.lastCreate, "登录不自动提交");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.click("#wnav .wbtn-next");
    await t.until(() => t.mock.state.lastCreate?.name === "重登后创建", "可以继续提交");
    t.eq(t.mock.state.lastCreate.port, 25749, "提交用的仍是原端口");
  },

  "登录失效后保留最后一步：创建请求回 401，重新登录不自动重发": async t => {
    await t.state({ local: false });
    const page = await t.open("#/new", { token: null });
    const posts = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/instances");
    await wizardToConfig(page);
    await page.fill(".s3-ie.is-title", "手动重提");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await loginAgain(t, page, { trigger: () => page.click("#wnav .wbtn-next") });
    t.ok(await page.isVisible(".np-root"), "仍在联机步骤");
    t.eq(posts.length, 1, "登录本身不重试写请求");
    await page.click("#wnav .wbtn-next");
    await t.until(() => t.mock.state.lastCreate?.name === "手动重提", "手动重试后才创建");
    t.eq(posts.map(x => x.body.name), ["手动重提", "手动重提"], "提交使用原来的名称");
  },

  "登录失效后保留地图和接管页未送出的路径，正常离开不拦截": async t => {
    for (const kind of ["map", "adopt"]) {
      await t.state({ requireLogin: false, local: true, headless: true, platform: "linux" });
      const page = await t.open("#/import/" + kind, { token: null, path: "/next/" });
      const input = `#imp-${kind}-path`;
      await page.fill(input, "imports/my-server");
      await loginAgain(t, page, { paste: true });
      t.eq(await page.inputValue(input), "imports/my-server", kind + " 未送出的路径还在");
      await page.evaluate(() => { location.hash = "#/"; });
      await page.waitForSelector(".hm-lc");
      t.eq(await page.locator("#dialogs .k-dlg").count(), 0, "不额外询问是否保存");
      await page.evaluate(k => { location.hash = "#/import/" + k; }, kind);
      t.eq(await page.inputValue(input), "", "离开后不带回上一份草稿");
    }
  },

  "登录失效后保留导入整合包和交接包的扫描结果与参数": async t => {
    for (const [kind, file] of [["modpack", "pack.mrpack"], ["transfer", "server.mdpack"]]) {
      await t.state({ requireLogin: false, local: true });
      const page = await t.open("#/import/" + kind, { token: null, path: "/next/" });
      const discard = watchReqs(page, (r, p) => p === "/api/import/modpack/discard");
      await page.waitForSelector(".imp-dz");
      await page.setInputFiles('input[type="file"]', fakeZip(file));
      await page.waitForSelector(".imp-cov");
      await page.click("#wnav .wbtn-next");
      await page.fill(".s3-ie.is-title", "待导入服务器");
      await page.fill("#imp-port", "25750");
      await loginAgain(t, page, { paste: true });
      t.eq(discard.length, 0, "重登期间不能丢弃暂存包");
      t.ok(await page.isVisible("#imp-port"), kind + " 停在参数步骤");
      t.eq(await page.inputValue("#imp-port"), "25750", "导入端口保留");
      t.eq(await page.inputValue(".s3-ie.is-title"), "待导入服务器", "导入名称保留");
      await page.click("#wnav .wbtn-back");
      await page.waitForSelector(".imp-cov");
      if (kind === "modpack") {
        await page.evaluate(() => { location.hash = "#/import/map"; });
        await t.until(() => discard.length === 1, "切换导入流程时清理暂存包");
        const empty = await page.waitForSelector("#imp-map-launchers");
        await page.evaluate(async () => (await import("./js/core/router.js")).reload());
        await t.until(async () => !await empty.evaluate(el => el.isConnected), "旧流程不阻止空白地图页重装");
        await page.waitForSelector("#imp-map-launchers");
        t.eq(discard.length, 1, "清理只执行一次");
      }
    }
  },

  "登录失效后地图向导保留选中的核心版本，要求重新选择地图": async t => {
    await t.state({ local: false, world: { reset: true } });
    const page = await t.open("#/import/map", { token: null });
    const pick = async () => {
      await page.setInputFiles('input[type="file"]', fakeZip("skycity.zip", "sky"));
      await page.waitForSelector(".imp-cov");
      await page.click("#wnav .wbtn-next");
    };
    await pick();
    await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    await loginAgain(t, page, { trigger: () => page.click('.s3-vrow[data-ver="1.21.4"]') });
    await page.waitForSelector(".imp-dz");
    await pick();
    await page.waitForSelector('.s3-vrow[data-ver="1.21.4"].is-on');
    await t.until(() => page.isVisible("#imp-map-ack"), "按选定的版本重新核对");
  },

  "默认端口避开已有服务器与外部程序，向导失焦查外部占用不拦创建，返回修改保留已填端口": async t => {
    // 1) 新建向导、用已有地图开服、导入整合包三处默认端口均调用 /api/ports/suggest 避开 25565~25567 -> 25568
    await t.state({ instReset: true, taskStage: 4, modCart: { reset: true } });
    const page = await t.open("#/new");
    await wizardToConfig(page, { play: "vanilla" });
    await t.until(async () => (await page.inputValue("#nw-port")) === "25568", "新建向导默认端口应避开已有服务器落到 25568");
    t.ok(!(await page.textContent(".s3-g-port")).includes("默认 25565"), "端口标签不应写死默认 25565");
    await page.fill(".s3-ie.is-title", "端口默认值新服");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash === "#/task/task-1");
    t.eq(t.mock.state.lastCreate.port, 25568, "新建提交应带上避让后的默认端口 25568");

    // 用已有地图开服：同样避开 25565~25567 落到 25568
    await t.state({ instReset: true });
    await page.evaluate(() => { location.hash = "#/import/map"; });
    await page.waitForSelector("#imp-map-launchers");
    await page.click("#imp-map-launchers");
    await page.waitForSelector('.imp-svr[data-save-folder="Survival3"]');
    await page.click('.imp-svr[data-save-folder="Survival3"]');
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    await page.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    t.eq(await page.inputValue("#imp-port"), "25568", "导入地图默认端口应避开已有服务器落到 25568");

    // 导入整合包：同样避开落到 25568，且提交请求带上 25568
    await page.evaluate(() => { location.hash = "#/import/modpack"; });
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("port-def.mrpack", "mr1"));
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    t.eq(await page.inputValue("#imp-port"), "25568", "导入整合包默认端口应避开已有服务器落到 25568");
    await page.fill(".s3-ie.is-title", "端口整合包服");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-link");
    const asked = page.waitForResponse(r => r.url().includes("/import-pending"));
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-mp-"));
    t.eq(t.mock.state.stage3.lastModpackCreate.port, 25568, "导入整合包请求应带上默认端口 25568");
    await asked; // 任务页还要问一次有没有没装上的文件；不等它就重置服务器列表，它会拿到 404

    // 2) 返回修改：填回来的端口不被 /api/ports/suggest 盖掉
    await t.state({
      instReset: true,
      stage3: {
        tasks: {
          "t-mp-port-fail": {
            id: "t-mp-port-fail",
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
    const pRet = await t.open("#/import/modpack");
    await pRet.route("**/api/import/modpack/create", route => route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ ok: true, data: { taskId: "t-mp-port-fail" } }),
    }));
    await pRet.waitForSelector(".imp-dz");
    await pRet.setInputFiles('input[type="file"]', fakeZip("ret-port.mrpack", "mr2"));
    await pRet.waitForSelector(".imp-cov");
    await pRet.click("#wnav .wbtn-next");
    await pRet.waitForSelector("#imp-port");
    await pRet.fill("#imp-port", "25566");
    await pRet.click("#imp-eula .k-sw");
    await pRet.click("#wnav .wbtn-next");
    await pRet.waitForSelector(".s3-link");
    await pRet.click("#wnav .wbtn-next");
    await pRet.waitForSelector("#t-back-edit");
    await pRet.click("#t-back-edit");
    await pRet.waitForSelector(".imp-dz");
    await pRet.setInputFiles('input[type="file"]', fakeZip("ret-port-2.mrpack", "mr3"));
    await pRet.waitForSelector(".imp-cov");
    await pRet.click("#wnav .wbtn-next");
    await pRet.waitForSelector("#imp-port");
    t.eq(await pRet.inputValue("#imp-port"), "25566", "返回修改填回来的端口 25566 不得被推荐端口盖掉");

    // 3) 外部程序占用与系统保留段：默认端口避开 otherPorts -> 25569；向导手填被占端口失焦当场提示且不拦下一步，改回空闲端口提示消失；
    //    撞自有服务器端口时照常允许提交创建
    await t.state({ instReset: true, taskStage: 4, otherPorts: { 25565: "java.exe", 25568: "" } });
    await t.state({ inst: { name: SURV, port: 25590 } });
    const pExt = await t.open("#/new");
    await wizardToConfig(pExt, { play: "vanilla" });
    await t.until(async () => (await pExt.inputValue("#nw-port")) === "25569", "默认端口应跳过外部程序占用落到 25569");

    // 手填无进程名的外部占用端口 25568 -> 失焦提示占用、不拦下一步
    await pExt.fill("#nw-port", "25568");
    await pExt.locator("#nw-port").blur();
    await t.until(async () => (await pExt.textContent(".s3-g-port .s3-fld-note")).includes("25568"), "手填外部占用的 25568 应提示占用");
    t.ok((await pExt.textContent(".s3-g-port .s3-fld-note")).includes("已被占用"), "未知进程名时提示已被占用");

    // 手填有进程名的外部占用端口 25565 -> 写出 java.exe
    await pExt.fill("#nw-port", "25565");
    await pExt.locator("#nw-port").blur();
    await t.until(async () => (await pExt.textContent(".s3-g-port .s3-fld-note")).includes("java.exe"), "手填被 java.exe 占用的 25565 应写出进程名");

    // 换成空闲端口 25570 -> 提示消失
    await pExt.fill("#nw-port", "25570");
    await pExt.locator("#nw-port").blur();
    await t.until(async () => (await pExt.textContent(".s3-g-port .s3-fld-note")).trim() === "", "改为空闲端口后占用提示消失");

    // 当 portBusy 命中运行中自有服 25565：提示服务器名，且不拦下一步；手填撞停服自有端口 25566 可直接提交创建
    await t.state({ otherPorts: {}, portBusy: 25565 });
    await pExt.fill("#nw-port", "25565");
    await pExt.locator("#nw-port").blur();
    await t.until(async () => (await pExt.textContent(".s3-g-port .s3-fld-note")).includes(SURV), "命中运行中自有服应写出服务器名");
    await pExt.fill(".s3-ie.is-title", "撞端口可建服");
    await pExt.click("#nw-eula .k-sw");
    t.eq(await pExt.getAttribute("#wnav .wbtn-next", "aria-disabled"), null, "端口占用提示不应拦住下一步");
    await pExt.fill("#nw-port", "25566");
    await pExt.click("#wnav .wbtn-next");
    await pExt.waitForSelector(".np-root");
    await pExt.click("#wnav .wbtn-next");
    await pExt.waitForFunction(() => location.hash === "#/task/task-1");
    t.eq(t.mock.state.lastCreate.port, 25566, "与自有服务器撞端口时应允许创建并提交 25566");

    // 开表单时 25565 空闲，之后被外部程序占上，手填回 25565 照样查并提示（不免查）
    await t.state({ instReset: true, otherPorts: {}, portBusy: null });
    await t.state({ inst: { name: SURV, port: 25590 } });
    const pRe = await t.open("#/new");
    await wizardToConfig(pRe, { play: "vanilla" });
    await t.until(async () => (await pRe.inputValue("#nw-port")) === "25565", "25565 空闲时默认用 25565");
    await pRe.fill("#nw-port", "25599");
    await pRe.locator("#nw-port").blur();
    await t.state({ otherPorts: { 25565: "java.exe" } });
    await pRe.fill("#nw-port", "25565");
    await pRe.locator("#nw-port").blur();
    await t.until(async () => (await pRe.textContent(".s3-g-port .s3-fld-note")).includes("java.exe"), "改后再填回默认端口 25565 仍须重新检查并提示");
  },

  "新建向导：只从电脑添加本地文件时两栏布局且无全部安装键，建服后照常自动安装并带文件哈希，完成后前往控制台": async t => {
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 4 });
    const page = await t.open("#/new");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click('.s3-play[data-play="mod"]');
    await page.waitForSelector('[data-core-pick="fabric"]');
    await page.click('[data-core-pick="fabric"]');
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card");

    // 两栏并排，草稿模式下无「全部安装」按钮
    const lay = await page.evaluate(() => {
      const b = document.querySelector(".mc-browse")?.getBoundingClientRect();
      const c = document.querySelector(".mc-cart")?.getBoundingClientRect();
      return { side: !!(b && c && c.left >= b.right - 2), hasInstall: !!document.querySelector(".mc-install-btn") };
    });
    t.eq(lay, { side: true, hasInstall: false }, "向导选模组步应两栏并排且无全部安装按钮");

    // 仅上传本地 jar，不挑 Modrinth 项目
    await page.setInputFiles('.mc-cart input[type="file"]', fakeJar("my-own-mod-1.0.jar"));
    await page.waitForSelector('.mc-crow[data-rk^="loc:"]');
    t.ok((await page.textContent(".mc-cart")).includes("my-own-mod-1.0.jar"), "草稿清单应列出上传的本地文件");

    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "只带本地文件的服");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.click("#wnav .wbtn-next");

    // 自动衔接跳到 #/task/task-cart
    await page.waitForFunction(() => location.hash === "#/task/task-cart", null, { timeout: 8000 });
    const li = t.mock.state.modcart.lastInstall;
    t.ok(!!li && li.inst === "只带本地文件的服" && li.includeDraft === true, "应以 includeDraft 触发待装清单安装：" + JSON.stringify(li));
    t.eq(li.expect, [], "未选 Modrinth 项目时 expect 应为空数组");
    t.ok(Array.isArray(li.expectLocal) && li.expectLocal.length === 1 && /^[0-9a-f]{40}$/.test(li.expectLocal[0]) && li.copied === 1,
      "expectLocal 应带该本地文件的 40 位 SHA-1 且成功复制：" + JSON.stringify(li));

    // 安装任务结束后主按钮前往该服务器控制台
    await page.waitForSelector("#t-go", { timeout: 8000 });
    await page.click("#t-go");
    await page.waitForFunction(() => decodeURIComponent(location.hash) === "#/inst/只带本地文件的服/console");
  },

  "新建向导：清单里已经有按模组核心挑好的（AI 放的），选「模组」时留着，换成合不上的核心才清，空清单不发清空": async t => {
    const put = picked => t.state({ instReset: true, modCart: { reset: true,
      draft: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod", ...(picked ? { pickedCore: picked, pickedMc: "1.21.4" } : {}) }] } });
    const clears = page => watchReqs(page, (r, path) => r.method() === "POST" && path === "/api/modcart/clear");
    const pick = async (page, play) => {
      const read = page.waitForResponse(r => new URL(r.url()).pathname === "/api/modcart" && r.request().method() === "GET");
      await page.click(`.s3-play[data-play="${play}"]`);
      await read;
    };
    for (const picked of ["fabric", ""]) { // 没记下核心的按 Modrinth 的类型看
      await put(picked);
      const page = await t.open("#/new"), sent = clears(page);
      await page.waitForSelector(".s3-vrow.is-on");
      await pick(page, "mod");
      await page.click('[data-core-pick="fabric"]');
      await page.waitForSelector(".s3-vrow.is-on");
      await page.click("#wnav .wbtn-next");
      await page.waitForSelector('.mc-crow[data-rk="mr:jei"]');
      t.eq(sent.length, 0, "合得上的清单不清");
      await page.click("#wnav .wbtn-back");
      await page.waitForSelector('.s3-play[data-play="vanilla"]');
      await pick(page, "vanilla");
      await t.until(() => sent.length === 1, "换成原版：清一次");
      await t.until(async () => (await t.state({})).modcart.draft.length === 0, "清单已经空了");
      await page.click('.s3-play[data-play="mod"]'); // 从原版换过来没有要清的，不查清单
      await page.waitForSelector('[data-core-pick="fabric"]');
      await pick(page, "vanilla");
      await page.waitForTimeout(150);
      t.eq(sent.length, 1, "清单空着时来回换不再发清空");
    }
    // 点了「原版」马上又点回「模组」：清单还没读回来，前一次不算数，清单没动过。从电脑添加的文件一核对就会清，也得留着
    await put("fabric");
    const page = await t.open("#/new"), sent = clears(page);
    await page.waitForSelector(".s3-vrow.is-on");
    await pick(page, "mod");
    await t.state({ modCart: { localDraft: [{ sha1: "a".repeat(40), file: "my-own-mod.jar", loader: "fabric", size: 1024 }] } });
    const first = await holdFirstCartRead(page);
    await page.click('.s3-play[data-play="vanilla"]');
    await t.until(() => first.held(), "正在读清单");
    await page.click('.s3-play[data-play="mod"]');
    await page.waitForSelector('[data-core-pick="fabric"]');
    first.release();
    await t.until(() => first.reads() === 1, "点「原版」时的那次读完了");
    await page.waitForTimeout(400);
    t.eq([sent.length, (await t.state({})).modcart.localDraft.length], [0, 1], "很快换回来的不清，从电脑添加的文件还在");
  },

  "新建向导：换大类时清单偶尔没读出来，之后再换照样重新核对，不当成核对过": async t => {
    t.allowStatus(500); // 故意让读清单失败一次
    await t.state({ instReset: true, modCart: { reset: true } });
    const page = await t.open("#/new");
    const sent = watchReqs(page, (r, path) => r.method() === "POST" && path === "/api/modcart/clear");
    await page.waitForSelector(".s3-vrow.is-on"); // 开头默认是插件核心
    let fail = 1;
    await page.route("**/api/modcart", route => (fail-- > 0
      ? route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "清单读不出来" }) })
      : route.continue()));
    const bad = page.waitForResponse(r => new URL(r.url()).pathname === "/api/modcart" && r.status() === 500);
    await page.click('.s3-play[data-play="mod"]');
    await bad;
    // 接着在模组那一步挑了一个，再退回来换成插件
    await t.state({ modCart: { draft: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod", pickedCore: "fabric", pickedMc: "1.21.4" }] } });
    await page.waitForTimeout(150);
    await page.click('.s3-play[data-play="plugin"]');
    await t.until(() => sent.length === 1, "换到「插件」要重新核对，清单里的模组合不上，应清掉");
    await t.until(async () => (await t.state({})).modcart.draft.length === 0, "清单已经空了");
  },

  "新建向导、导入地图：点「原版」以后清单还没读回来又点另一个大类，按新选的重新核对，合不上的照样清": async t => {
    const PLUGIN = { projectId: "essentialsx", slug: "essentialsx", title: "EssentialsX", kind: "plugin", pickedCore: "paper", pickedMc: "1.21.4" };
    const toCoreStep = {
      "新建向导": async page => { await page.waitForSelector(".s3-vrow.is-on"); },
      "导入地图": async page => {
        await page.waitForSelector(".imp-dz");
        await page.setInputFiles('input[type="file"]', fakeZip("skycity.zip", "sky"));
        await page.waitForSelector(".imp-cov");
        await page.click("#wnav .wbtn-next");
        await page.waitForSelector(".s3-vrow.is-on");
      },
    };
    for (const [who, hash] of [["新建向导", "#/new"], ["导入地图", "#/import/map"]]) {
      await t.state({ instReset: true, world: { reset: true }, modCart: { reset: true, draft: [PLUGIN] } });
      const page = await t.open(hash);
      const sent = watchReqs(page, (r, path) => r.method() === "POST" && path === "/api/modcart/clear");
      await toCoreStep[who](page);
      const first = await holdFirstCartRead(page);
      await page.click('.s3-play[data-play="vanilla"]');
      await t.until(() => first.held(), `${who}：点了「原版」，正在读清单`);
      await page.click('.s3-play[data-play="mod"]');
      await page.waitForSelector('[data-core-pick="fabric"]');
      first.release();
      await t.until(() => sent.length === 1, `${who}：换到「模组」要重新核对，清单里的插件合不上，应清掉`);
      await t.until(async () => (await t.state({})).modcart.draft.length === 0, `${who}：清单已经空了`);
    }
  },

  "新建向导草稿清单边界：回头换原版不记不装、空清单不发记号、读清单偶发失败仍记目标、记号失败照常建服并安装": async t => {
    // 1) 挑了模组后回头换成原版：没有选模组这一步，不发 draft/target，建好后不装草稿清单
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 4 });
    const p1 = await t.open("#/new");
    const postUrls1 = watchReqs(p1, r => r.method() === "POST");
    await p1.waitForSelector(".s3-vrow.is-on");
    await p1.click('.s3-play[data-play="mod"]');
    await p1.waitForSelector('[data-core-pick="fabric"]');
    await p1.click('[data-core-pick="fabric"]');
    await p1.waitForSelector(".s3-vrow.is-on");
    await p1.click("#wnav .wbtn-next");
    await p1.waitForSelector('.mc-card[data-pid="jei"]');
    await p1.click('.mc-card[data-pid="jei"] .mc-add');
    await p1.waitForSelector('.mc-crow[data-rk="mr:jei"]');

    await p1.click("#wnav .wbtn-back");
    await p1.waitForSelector('.s3-play[data-play="vanilla"]');
    await p1.click('.s3-play[data-play="vanilla"]');
    await p1.waitForFunction(() => document.querySelectorAll("#wnav .wnav-dot").length === 3);
    // 即便外部又往草稿车放回一项，原版分支仍不得登记目标也不得自动安装
    await t.state({ modCart: { draft: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod" }] } });
    await p1.click("#wnav .wbtn-next");
    await p1.waitForSelector(".s3-cov");
    await p1.fill(".s3-ie.is-title", "换成原版的服");
    await p1.click("#nw-eula .k-sw");
    await p1.click("#wnav .wbtn-next");
    await p1.waitForSelector(".np-root");
    await p1.click("#wnav .wbtn-next");
    await p1.waitForFunction(() => location.hash === "#/task/task-1");
    await p1.waitForSelector("#t-go");
    t.ok(!postUrls1.some(r => r.path === "/api/modcart/draft/target"), "原版服不得发 /api/modcart/draft/target");
    t.eq(t.mock.state.modcart.draftInst, "", "原版服不得记目标服务器");
    t.eq(t.mock.state.modcart.lastInstall, null, "原版服不得自动安装草稿清单");

    // 2) 非原版选模组步什么都不挑就建服：不发 /api/modcart/draft/target
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 4 });
    const p2 = await t.open("#/new");
    const postUrls2 = watchReqs(p2, r => r.method() === "POST");
    await wizardToPaperCart(p2);
    await p2.click("#wnav .wbtn-next");
    await p2.waitForSelector(".s3-cov");
    await p2.fill(".s3-ie.is-title", "空清单新建服");
    await p2.click("#nw-eula .k-sw");
    await p2.click("#wnav .wbtn-next");
    await p2.waitForSelector(".np-root");
    await p2.click("#wnav .wbtn-next");
    await p2.waitForFunction(() => location.hash === "#/task/task-1");
    await p2.waitForSelector("#t-go");
    t.ok(postUrls2.some(r => r.path === "/api/instances") && !postUrls2.some(r => r.path === "/api/modcart/draft/target"),
      "空草稿清单建服只应发 /api/instances，不发 draft/target");

    // 3) 建服时读 /api/modcart 偶发 500：退回本地已选摘要，照样发 draft/target 并去建服任务页
    t.allowErrors = true;
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 2 });
    const p3 = await t.open("#/new");
    await wizardToPaperCart(p3);
    await p3.click(".mc-card .mc-add");
    await p3.waitForSelector(".mc-crow");
    await p3.click("#wnav .wbtn-next");
    await p3.waitForSelector(".s3-cov");
    await p3.route("**/api/modcart*", route => {
      if (route.request().method() === "GET" && new URL(route.request().url()).pathname === "/api/modcart") {
        return route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ ok: false, error: "读取待装清单失败" }) });
      }
      return route.continue();
    });
    await p3.fill(".s3-ie.is-title", "读清单失败的服");
    await p3.click("#nw-eula .k-sw");
    await p3.click("#wnav .wbtn-next");
    await p3.waitForSelector(".np-root");
    await p3.click("#wnav .wbtn-next");
    await p3.waitForFunction(() => location.hash === "#/task/task-1");
    await t.until(() => t.mock.state.modcart.draftInst === "读清单失败的服", "读草稿清单 500 时也应照样记下目标服务器");

    // 4) POST /api/modcart/draft/target 返回 500：不报创建失败，建服照常完成并自动安装草稿清单
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 4 });
    const p4 = await t.open("#/new");
    await p4.route("**/api/modcart/draft/target", route => route.fulfill({
      status: 500,
      contentType: "application/json",
      body: JSON.stringify({ ok: false, error: "保存待装清单失败：磁盘满了" }),
    }));
    await wizardToPaperCart(p4);
    await p4.click(".mc-card .mc-add");
    await p4.waitForSelector(".mc-crow");
    await p4.click("#wnav .wbtn-next");
    await p4.waitForSelector(".s3-cov");
    await p4.fill(".s3-ie.is-title", "记号失败的服");
    await p4.click("#nw-eula .k-sw");
    await p4.click("#wnav .wbtn-next");
    await p4.waitForSelector(".np-root");
    await p4.click("#wnav .wbtn-next");
    await p4.waitForFunction(() => location.hash === "#/task/task-cart", null, { timeout: 8000 });
    t.eq(t.mock.state.modcart.lastInstall?.inst, "记号失败的服", "记号失败后仍应正常安装到目标服");
    t.eq(t.mock.state.modcart.lastInstall?.includeDraft, true, "记号失败后仍应带 includeDraft: true");
    const toastTxt = await p4.textContent("#toasts");
    t.ok(!toastTxt.includes("创建服务器失败") && !toastTxt.includes("无法创建"), "记目标失败不应误报创建失败：" + toastTxt);
    const badErrs = t.errors.filter(e => !String(e).includes("500 (Internal Server Error)"));
    t.eq(badErrs, [], "除预期 500 控制台记录外不应有其他页面报错");
  },

  "草稿清单详情页：建服切走后只有目标服显示未装完提示，清除只清草稿保本服清单，一并安装发两份并集并清记号": async t => {
    // 1) 向导发起建服进入任务页后切走，后台建服完成：仅目标服显示未装完草稿块，别的服不显示
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 2 });
    const page = await t.open("#/new");
    await wizardToPaperCart(page);
    await page.click(".mc-card .mc-add");
    await page.waitForSelector(".mc-crow");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "切走新建服");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash === "#/task/task-1");
    t.eq(t.mock.state.modcart.draftInst, "切走新建服", "发起建服后已记下目标服务器");

    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".hm-hd");
    await t.state({ taskStage: 4 });

    // 其他服务器详情页不显示草稿块
    await page.evaluate(h => { location.hash = h; }, instUrl(PACK, "addons"));
    await page.waitForSelector(".ad-page");
    await page.waitForSelector(".mc-cart");
    t.eq(await page.locator(".ad-draft-box").count(), 0, "其他服务器的插件/模组页不应显示未装完草稿提示块");

    // 目标服务器详情页显示草稿块
    await page.evaluate(h => { location.hash = h; }, instUrl("切走新建服", "addons"));
    await page.waitForSelector(".ad-draft-box");
    t.ok((await page.textContent(".ad-draft-box")).includes("新建时挑的 1 项"), "目标服应显示新建时挑的 1 项还没装上");

    // 2) 点「清除」只清草稿清单和 draftInst，保留本服自己待装清单里的项
    await t.state({
      instReset: true,
      modCart: {
        reset: true,
        insts: { [PACK]: [{ projectId: "cloth-config", slug: "cloth-config", title: "Cloth Config API", kind: "mod" }] },
        draft: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod", pickedCore: "forge", pickedMc: "1.20.1" }],
        draftInst: PACK,
      },
    });
    const p2 = await t.open(instUrl(PACK, "addons"));
    await p2.waitForSelector(".ad-draft-box");
    await p2.waitForSelector('.mc-crow[data-rk="mr:cloth-config"]');
    await p2.click('.ad-draft-box button:has-text("清除")');
    await t.until(async () => (await p2.locator(".ad-draft-box").count()) === 0, "点击清除后草稿提示块消失");
    t.eq(t.mock.state.modcart.draft, [], "后端草稿清单已清空");
    t.eq(t.mock.state.modcart.draftInst, "", "后端草稿目标记号已清空");
    t.eq((t.mock.state.modcart.insts[PACK] || []).map(x => x.projectId), ["cloth-config"], "本服自己的待装清单不得被清空");
    t.ok((await p2.textContent(".mc-cart")).includes("Cloth Config API"), "页面上本服清单里的 Cloth Config API 仍在");

    // 3) 本服清单和草稿清单同时非空时点「一并安装」：发 includeDraft: true，expect 是两份的并集，装完清掉 draftInst
    await t.state({
      instReset: true,
      modCart: {
        reset: true,
        insts: { [PACK]: [{ projectId: "cloth-config", slug: "cloth-config", title: "Cloth Config API", kind: "mod" }] },
        draft: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod", pickedCore: "forge", pickedMc: "1.20.1" }],
        draftInst: PACK,
      },
    });
    const p3 = await t.open(instUrl(PACK, "addons"));
    const installs = watchReqs(p3, (r, p) => r.method() === "POST" && p.endsWith("/modcart/install"));
    await p3.waitForSelector(".ad-draft-box");
    await p3.waitForSelector('.mc-crow[data-rk="mr:cloth-config"]');
    await p3.click('.ad-draft-box button:has-text("一并安装")');
    await t.until(() => installs.length === 1, "点一并安装发出 POST /modcart/install");
    t.eq(installs[0].body.includeDraft, true, "一并安装应携带 includeDraft: true");
    t.eq(installs[0].body.expect.slice().sort(), ["cloth-config", "jei"], "expect 应为本服清单与草稿清单的并集");
    await t.until(async () => (await p3.locator(".ad-draft-box").count()) === 0, "安装完成后草稿提示块消失");
    t.eq(t.mock.state.modcart.draftInst, "", "安装完成后草稿目标记号应清掉");
  },

  "待装清单：上传回 503 报原话且保原清单、恢复后可加；拦非 jar 与坏 jar、混装计数、加可选前置、非法 slug 不出外链": async t => {
    t.allowErrors = true;
    await t.state({
      instReset: true,
      modCart: {
        reset: true,
        insts: { [PACK]: [{ projectId: "jei", slug: "jei", title: "JEI", kind: "mod" }] },
        localUploadFail: "unknown-disk",
      },
    });
    const page = await t.open(instUrl(PACK, "addons"));
    const localUploads = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/modcart/local");
    await page.waitForSelector('.mc-crow[data-rk="mr:jei"]');

    // 1) 上传本地 jar 遇 503：弹报错显示原话，不当成清单读不出来，原清单 JEI 仍在
    const jar = fakeJar("custom-1.0.jar");
    await page.setInputFiles('.mc-cart input[type="file"]', jar);
    await page.waitForSelector(".k-toast.is-err");
    const errTxt = await page.textContent("#toasts");
    t.ok(errTxt.includes("custom-1.0.jar") && errTxt.includes("暂时查不到接收上传文件所在磁盘的剩余空间，没有接收文件。请稍后重试"),
      "503 失败提示应写出文件名与后端原话：" + errTxt);
    t.eq(await page.locator(".mc-cart .k-state").count(), 0, "上传 503 不得把清单画成读取失败状态");
    t.ok((await page.textContent(".mc-cart")).includes("JEI"), "原来的清单项 JEI 应保留");

    // 2) 恢复开关后重新上传：加进清单，与 JEI 混装计数正确
    await t.state({ modCart: { localUploadFail: "" } });
    await page.setInputFiles('.mc-cart input[type="file"]', jar);
    await page.waitForSelector('.mc-crow[data-rk^="loc:"]');
    t.ok((await page.textContent(".mc-cart")).includes("custom-1.0.jar") && (await page.textContent(".mc-cart")).includes("JEI"), "恢复后本地文件应加入清单");
    t.ok((await page.textContent(".mc-install-btn")).includes("2"), "混装时全部安装按钮应计入本地文件（2 项）：" + await page.textContent(".mc-install-btn"));

    // 3) 非 .jar 文件客户端就地拦下不发请求；损坏的 .jar 后端拒收报原因且不破坏清单
    const upBefore = localUploads.length;
    await page.setInputFiles('.mc-cart input[type="file"]', { name: "readme.txt", mimeType: "text/plain", buffer: Buffer.from("hello") });
    await t.until(async () => (await page.textContent("#toasts")).includes("不是 .jar 文件"), "非 .jar 文件应就地报错");
    t.eq(localUploads.length, upBefore, "非 .jar 文件不得发出 /api/modcart/local 请求");

    await page.setInputFiles('.mc-cart input[type="file"]', fakeJar("broken-1.0.jar", "NOT_A_ZIP_HEADER"));
    const badToast = page.locator(".k-toast.is-err", { hasText: "broken-1.0.jar" }).last();
    await badToast.waitFor();
    await badToast.locator('button[aria-label="查看报错详情"]').click();
    await page.waitForSelector("#dialogs .k-raw-text");
    t.ok((await page.textContent("#dialogs .k-raw-text")).includes("不是一个完整的 jar 文件"), "损坏 .jar 报错详情应包含后端拒收原话");
    await page.click('#dialogs [data-key="close"]');
    t.ok((await page.textContent(".mc-cart")).includes("JEI") && (await page.textContent(".mc-cart")).includes("custom-1.0.jar"), "损坏文件被拒后原清单项仍在");

    // 4) 可选前置（Cloth Config API）点击加入清单
    await page.waitForSelector('.mc-opt-el[data-rk="opt:cloth-config"]');
    await page.click('.mc-opt-el[data-rk="opt:cloth-config"] button');
    await page.waitForSelector('.mc-crow[data-rk="mr:cloth-config"]');
    t.ok((t.mock.state.modcart.insts[PACK] || []).some(x => x.projectId === "cloth-config"), "点击可选前置应将其加入本服待装清单");

    // 5) safeModrinthURL：非法 slug（../evil）与 javascript: 外链不得渲染项目外链按钮
    await page.route("**/api/modcart/search*", route => route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        ok: true,
        data: {
          hits: [
            { project_id: "bad-slug", slug: "../evil", title: "BadSlugMod", description: "x", project_type: "mod", downloads: 10 },
            { project_id: "bad-url", slug: "..", title: "BadUrlMod", description: "x", project_type: "mod", project_url: "javascript:alert(1)", downloads: 10 },
            { project_id: "good-mod", slug: "good-mod", title: "GoodMod", description: "x", project_type: "mod", downloads: 10 },
          ],
          total: 3,
          offset: 0,
          limit: 20,
          more: false,
        },
      }),
    }));
    await page.click('.k-seg[aria-label="视图切换"] .k-seg-opt[data-value="add"]');
    await page.fill(".mc-findin input", "safe-check");
    await page.waitForSelector('.mc-card[data-pid="bad-slug"]');
    t.eq(await page.locator('.mc-card[data-pid="bad-slug"] .mc-ext').count(), 0, "非法 slug（../evil）不得渲染外链按钮");
    t.eq(await page.locator('.mc-card[data-pid="bad-url"] .mc-ext').count(), 0, "javascript: 地址与 .. slug 不得渲染外链按钮");
    t.eq(await page.locator('.mc-card[data-pid="good-mod"] .mc-ext').count(), 1, "合法 slug 应正常渲染外链按钮");

    const badErrs = t.errors.filter(e => !String(e).includes("503 (Service Unavailable)") && !String(e).includes("400 (Bad Request)"));
    t.eq(badErrs, [], "除预期 503/400 响应外不应有其他页面报错");
  },

  "导入整合包白名单开关与接管白名单显示、非法目录拦截、换启动文件切核心、条件 EULA 及接管失败返回修改": async t => {
    // 1) 导入整合包白名单开关默认关闭，勾选后提交 whitelist: true
    await t.state({ instReset: true });
    const page = await t.open("#/import/modpack");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("wl-pack.mrpack", "wl"));
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-eula");
    await page.fill(".s3-ie.is-title", "整合包白名单服");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-wt-wl .k-sw");
    t.eq(await page.getAttribute(".s3-wt-wl .k-sw", "aria-checked"), "false", "导入整合包白名单默认应关闭");
    t.ok((await page.getAttribute(".s3-wt-wl .k-sw", "data-tip") || "").includes("任意玩家均可加入"), "白名单开关应提示关闭时任意玩家可加入");
    await page.click(".s3-wt-wl .k-sw");
    const asked = page.waitForResponse(r => r.url().includes("/import-pending"));
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash.startsWith("#/task/task-mp-"));
    t.eq(t.mock.state.stage3.lastModpackCreate.whitelist, true, "导入整合包开启白名单应提交 whitelist: true");
    await asked; // 同上：任务页问完没装上的文件再重置

    // 2) 接管：无效文件夹扫描就地提示、不出候选区
    t.allowErrors = true;
    await t.state({ instReset: true, adoptScan: null });
    const pAd = await t.open("#/import/adopt");
    await pAd.waitForSelector("#imp-adopt-path");
    await pAd.route("**/api/adopt/scan", route => route.fulfill({
      status: 400,
      contentType: "application/json",
      body: JSON.stringify({ ok: false, error: "这个文件夹里找不到服务端核心文件" }),
    }));
    await pAd.fill("#imp-adopt-path", "D:\\EmptyDir");
    await pAd.click("#imp-adopt-scan-btn");
    await t.until(async () => (await pAd.textContent(".imp-dz")).includes("找不到服务端核心文件"), "无效文件夹应就地报错");
    t.eq(await pAd.locator(".imp-cand-row").count(), 0, "扫描失败时不得出现候选启动文件列表");
    await pAd.unroute("**/api/adopt/scan");

    // 3) 接管白名单显示（true / false / null）与切换候选启动文件同步切换核心和版本、条件 EULA
    const baseScan = {
      dir: "D:\\old\\S1", name: "S1", core: "neoforge", mc: "1.21.1", build: "21.1.265",
      launchTarget: "args:libraries/net/neoforged/neoforge/21.1.265/win_args.txt",
      targets: [
        { target: "args:libraries/net/neoforged/neoforge/21.1.265/win_args.txt", label: "NeoForge 21.1.265（Minecraft 1.21.1）", core: "neoforge", mc: "1.21.1", build: "21.1.265", javaMajor: 0 },
        { target: "jar:server.jar", label: "server.jar（Vanilla 原版 1.20.4）", core: "vanilla", mc: "1.20.4", build: "", javaMajor: 21 },
      ],
      javaMajor: 0, xmxMb: 4096, extraJvm: [], port: 25601, eula: true, hasWorld: true, managed: false, notes: [],
    };
    for (const [w, want] of [[true, "开启（沿用原配置）"], [false, "关闭（沿用原配置）"], [null, "未配置（按服务端默认）"]]) {
      await t.state({ adoptScan: { ...baseScan, whitelistOn: w } });
      await pAd.evaluate(() => { location.hash = "#/import/adopt"; });
      await pAd.waitForSelector("#imp-adopt-path");
      await pAd.fill("#imp-adopt-path", "D:\\old\\S1");
      await pAd.click("#imp-adopt-scan-btn");
      await pAd.waitForSelector(".imp-facts");
      t.ok((await pAd.textContent(".imp-facts")).includes(want), `接管白名单状态 ${w} 应显示「${want}」`);
      // 回到空态以供下轮扫描
      if (w !== null) {
        await pAd.click('.imp-cov button[aria-label="重新选择文件夹"]');
        await pAd.waitForSelector("#imp-adopt-path");
      }
    }

    // 切换启动文件：核心与版本同步从 NeoForge 1.21.1 切为 原版 1.20.4
    t.ok((await pAd.textContent("#imp-adopt-core-sum")).includes("NeoForge 1.21.1"), "初始识别为 NeoForge 1.21.1");
    await pAd.click('.imp-cand-row[data-target="jar:server.jar"]');
    await t.until(async () => (await pAd.textContent("#imp-adopt-core-sum")).includes("原版 1.20.4"), "切换启动文件后识别核心与版本应同步变为 原版 1.20.4");

    // scan.eula === true：第 2 步隐藏 #imp-eula 且可直接提交
    await pAd.click("#wnav .wbtn-next");
    await pAd.waitForSelector(".s3-cov");
    t.eq(await pAd.locator("#imp-eula").count(), 0, "已同意过 EULA 的接管服不应显示 EULA 开关");
    t.eq(await pAd.getAttribute("#wnav .wbtn-next", "aria-disabled"), null, "已同意 EULA 时接管按钮可直接点");

    // 代理端核心（即使 eula: false）：同样隐藏 #imp-eula
    await t.state({ adoptScan: { ...baseScan, eula: false, core: "velocity", mc: "3.4.0" } });
    const pProxyAd = await t.open("#/import/adopt");
    await pProxyAd.waitForSelector("#imp-adopt-path");
    await pProxyAd.fill("#imp-adopt-path", "D:\\old\\Proxy1");
    await pProxyAd.click("#imp-adopt-scan-btn");
    await pProxyAd.waitForSelector("#imp-adopt-place");
    await pProxyAd.click("#wnav .wbtn-next");
    await pProxyAd.waitForSelector(".s3-cov");
    t.eq(await pProxyAd.locator("#imp-eula").count(), 0, "代理端接管服不应显示 EULA 开关");

    // 4) 接管失败后点「返回修改」：名称、内存、Java 与文件夹识别状态都保留
    await t.state({ instReset: true, adoptScan: null });
    const pBack = await t.open("#/import/adopt");
    await pBack.route("**/api/tasks/task-adopt*", route => route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        ok: true,
        data: {
          id: "task-adopt",
          kind: "adopt",
          title: "接管服务器 接管回填服",
          ended: true,
          error: "文件夹被别的程序占着",
          canRetry: false,
          steps: [{ name: "检查服务器文件夹", status: "error" }],
          log: ["❌ 文件夹被别的程序占着"],
        },
      }),
    }));
    await pBack.waitForSelector("#imp-adopt-path");
    await pBack.fill("#imp-adopt-path", "E:\\MCServers\\create-pack");
    await pBack.click("#imp-adopt-scan-btn");
    await pBack.waitForSelector("#imp-adopt-place");
    // 选在原位置接管（走 task-adopt）
    await pBack.click('#imp-adopt-place .k-seg-opt[data-value="inplace"]');
    await pBack.click("#wnav .wbtn-next");
    await pBack.waitForSelector(".s3-cov");
    await pBack.fill(".s3-ie.is-title", "接管回填服");
    await pBack.click('.mg-mp[data-val="3072"], .mg-mp[data-val="2048"]');
    const pickedMem = (await pBack.textContent(".k-step-val")).trim();
    await pBack.waitForSelector('.imp-jrow[data-java-major="17"]');
    await pBack.click('.imp-jrow[data-java-major="17"]');
    await pBack.click("#imp-eula .k-sw");
    await pBack.click("#wnav .wbtn-next");
    await pBack.waitForFunction(() => location.hash === "#/task/task-adopt");
    await pBack.waitForSelector("#t-back-edit");
    await pBack.click("#t-back-edit");
    await pBack.waitForFunction(() => location.hash === "#/import/adopt");
    await pBack.waitForSelector(".s3-cov");
    t.eq(await pBack.inputValue(".s3-ie.is-title"), "接管回填服", "返回修改应保留接管名称");
    t.eq((await pBack.textContent(".k-step-val")).trim(), pickedMem, "返回修改应保留接管内存");
    await pBack.waitForSelector('.imp-jrow[data-java-major="17"].is-on');
    await pBack.click("#wnav .wbtn-back");
    await pBack.waitForSelector(".imp-cov .imp-cs");
    t.ok((await pBack.textContent(".imp-cov .imp-cs")).includes("E:\\MCServers\\create-pack"), "返回上一步仍保留原扫描文件夹");

    const badErrs = t.errors.filter(e => !String(e).includes("400 (Bad Request)"));
    t.eq(badErrs, [], "除预期 400 扫描拒绝外不应有其他页面报错");
  },

  "任务页：跳过文件清单与仅本机打开服务器文件夹、接管非官方 log4j 告警与日志、取消态变化与 cleanupFailed 字段判定": async t => {
    // 1) 导入整合包完成：列出跳过的文件；有待决清单且本机时显示「打开服务器文件夹」，无清单或局域网时不显示
    const skipTask = {
      id: "task-skip",
      kind: "modpack",
      title: "导入整合包 原版包（vanilla 1.20.1）",
      ended: true,
      result: PACK,
      steps: [{ name: "应用整合包覆盖", status: "done" }],
      log: ["整合包导入完成"],
      warnings: [{
        kind: "import-skipped",
        title: "2 个文件没有装进来",
        note: "导入时跳过了这些文件，原因写在每一项后面。",
        items: [
          { name: "resourcepacks/光影.zip（整合包清单里写明只给客户端用）" },
          { name: "config/CON.txt（名字在 Windows 上写不出来）" },
        ],
      }],
      pending: [{ id: "p1", path: "datapacks/x.zip", reason: "nohash", options: ["skip", "local"] }],
    };
    await t.state({ instReset: true, local: true, taskList: [skipTask] });
    const page = await t.open("#/task/task-skip");
    await page.waitForSelector('.tk-pbar button[aria-label="打开服务器文件夹"]');
    await page.click('.tk-pbar button[aria-label="打开服务器文件夹"]');
    await t.until(() => t.mock.state.lastOpenDir && t.mock.state.lastOpenDir.inst === PACK && !t.mock.state.lastOpenDir.sub,
      "本机点击打开服务器文件夹应调用 /opendir 且不带 sub");

    // 切到「提示」分段：列出跳过的文件与原因
    await page.click('.tk-tabs-row .k-seg-opt:has-text("提示")');
    await page.waitForSelector('.tk-wb[data-warn-kind="import-skipped"]');
    const skipTxt = await page.textContent('.tk-wb[data-warn-kind="import-skipped"]');
    t.ok(skipTxt.includes("2 个文件没有装进来") && skipTxt.includes("resourcepacks/光影.zip（整合包清单里写明只给客户端用）") && skipTxt.includes("config/CON.txt"),
      "提示区应完整列出跳过的文件及原因：" + skipTxt);

    // 没有待决清单时不再出现「打开服务器文件夹」
    await t.state({ instReset: true, local: true, taskList: [{ ...skipTask, pending: [] }] });
    const pNoPend = await t.open("#/task/task-skip");
    await pNoPend.waitForSelector('.tk-wb[data-warn-kind="import-skipped"]');
    t.eq(await pNoPend.locator('button[aria-label="打开服务器文件夹"]').count(), 0, "没有留下未装清单时不应出现打开服务器文件夹按钮");

    // 局域网打开时隐藏「打开服务器文件夹」
    await t.state({ instReset: true, local: false, taskList: [skipTask] });
    const pLan = await t.open("#/task/task-skip");
    await pLan.waitForSelector(".tk-pro");
    t.eq(await pLan.locator('button[aria-label="打开服务器文件夹"]').count(), 0, "局域网打开时不应出现打开服务器文件夹按钮");

    // 2) A26：接管自带非官方 log4j 配置时，任务结果告警与日志均写出等于没防及处理办法
    const customTitle = "log4shell 防护：这台 1.12.2 的服务器没有套上 Mojang 的日志配置，等于没防";
    const customNote = "服务器文件夹里已经有一份 log4j2_112-116.xml，内容和官方的不一样，MineDeck 没有覆盖它，也没有替它加上引用。要用官方的那份，把这个文件改名或挪走以后重开 MineDeck；要用自己的，在「启动与内存」里加上 -Dlog4j.configurationFile=log4j2_112-116.xml";
    await t.state({
      instReset: true,
      local: true,
      taskList: [],
      adoptScan: {
        dir: "D:\\OldServers\\mc112", name: "老112服", core: "vanilla", mc: "1.12.2", build: "",
        launchTarget: "jar:server.jar",
        targets: [{ target: "jar:server.jar", label: "server.jar（Vanilla 原版 1.12.2）", core: "vanilla", mc: "1.12.2", build: "", javaMajor: 8 }],
        javaMajor: 8, xmxMb: 2048, extraJvm: [], port: 25575, eula: true, hasWorld: true, managed: false, notes: [], whitelistOn: false,
      },
      adoptTask: {
        warnings: [{ kind: "custom-log4j", title: customTitle, note: customNote }],
        log: ["服务器文件夹：D:\\OldServers\\mc112", "⚠ " + customTitle + "。" + customNote, "接管完成 ✔"],
      },
    });
    const pLog4j = await t.open("#/import/adopt");
    await pLog4j.waitForSelector("#imp-adopt-path");
    await pLog4j.fill("#imp-adopt-path", "D:\\OldServers\\mc112");
    await pLog4j.click("#imp-adopt-scan-btn");
    await pLog4j.waitForSelector("#imp-adopt-place");
    await pLog4j.click('#imp-adopt-place .k-seg-opt[data-value="inplace"]');
    await pLog4j.click("#wnav .wbtn-next");
    await pLog4j.waitForSelector(".s3-cov");
    await pLog4j.click("#wnav .wbtn-next");
    await pLog4j.waitForFunction(() => location.hash === "#/task/task-adopt");
    await pLog4j.waitForSelector('.tk-wb[data-warn-kind="custom-log4j"]');
    const wtTxt = await pLog4j.textContent('.tk-wb[data-warn-kind="custom-log4j"] .tk-wt');
    const wtTip = (await pLog4j.getAttribute('.tk-wb[data-warn-kind="custom-log4j"] .tk-wt', "data-tip")) || "";
    t.ok(wtTxt.includes("等于没防"), "告警标题应写明等于没防：" + wtTxt);
    t.ok(wtTip.includes("-Dlog4j.configurationFile=log4j2_112-116.xml") && wtTip.includes("改名或挪走"), "告警说明应写出处理办法：" + wtTip);
    await pLog4j.click('.tk-tabs-row .k-seg-opt:has-text("日志")');
    await pLog4j.waitForSelector("#t-log");
    const logTxt = await pLog4j.textContent("#t-log");
    t.ok(logTxt.includes("等于没防") && logTxt.includes("-Dlog4j.configurationFile=log4j2_112-116.xml"), "任务日志也应写出等于没防及处理办法");

    // 3) 可取消动态变不可取消（进入提交阶段）隐藏取消键；确认取消后进入 cancelling 隐藏取消键且只发一次 /cancel
    let phase = 0;
    const cancels = [];
    const pCx = await t.open("#/task/task-cx-dyn", {
      setup: async ctx => {
        await ctx.route("**/api/tasks/task-cx-dyn", route => {
          phase++;
          const canCancel = phase === 1;
          return route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify({
              ok: true,
              data: {
                id: "task-cx-dyn",
                title: "创建服务器 动态取消测试",
                steps: [{ name: "下载服务端核心", status: canCancel ? "running" : "done" }, { name: "写入配置文件", status: canCancel ? "pending" : "running" }],
                label: canCancel ? "下载核心" : "写入配置",
                done: 10,
                total: 20,
                ended: false,
                canCancel,
                log: ["进行中"],
              },
            }),
          });
        });
      },
    });
    await pCx.waitForSelector("#t-cancel");
    await t.until(async () => (await pCx.locator("#t-cancel").count()) === 0, "进入不可取消阶段后取消按钮应消失", 5000);

    // 确认取消：发出一次 /cancel 后按钮立即隐藏不再重复发
    await t.state({
      stage3: {
        tasks: {
          "task-cx-do": {
            id: "task-cx-do",
            title: "创建服务器 取消等待清理",
            steps: [{ name: "下载服务端核心", status: "running" }],
            ended: false,
            canCancel: true,
            log: ["正在下载"],
          },
        },
      },
    });
    const pCx2 = await t.open("#/task/task-cx-do", {
      setup: async ctx => {
        await ctx.route("**/api/tasks/task-cx-do/cancel", route => {
          cancels.push(route.request().url());
          return route.continue();
        });
      },
    });
    await pCx2.waitForSelector("#t-cancel");
    await pCx2.click("#t-cancel");
    await pCx2.waitForSelector("#dialogs .k-dlg");
    await pCx2.click('#dialogs [data-key="ok"]');
    await t.until(() => cancels.length === 1, "确认后发出 /cancel");
    await t.until(async () => (await pCx2.locator("#t-cancel").count()) === 0, "取消中应隐藏取消按钮");
    t.eq(cancels.length, 1, "不应重复发送 /cancel");

    // 4) A48 反向校验：不带 cleanupFailed 时，即便 error 里有「清理半成品失败」也不误出 .tk-flo，重试悬停照常保留
    await t.state({
      taskList: [{
        id: "task-no-cf",
        title: "创建服务器 字面测试",
        ended: true,
        error: "服务端日志提到清理半成品失败但实际已清理干净",
        canRetry: true,
        steps: [{ name: "下载服务端核心", status: "error" }],
        log: ["❌ 失败"],
      }],
    });
    const pNoCf = await t.open("#/task/task-no-cf");
    await pNoCf.waitForSelector(".tk-fail");
    t.eq(await pNoCf.locator(".tk-flo").count(), 0, "未带 cleanupFailed 字段时不应误判显示未建完文件夹提示");
    t.ok(((await pNoCf.getAttribute("#t-retry", "data-tip")) || "").length > 0, "未带 cleanupFailed 时重试提示应保留");
  },

  "待决文件处理：全选跳过缺哈希项且不自动勾选风险、未勾选或本地路径空拦截不发请求、全跳过收尾与详情页全清消提示": async t => {
    // 1) 任务页待决面板校验与全选分步
    const pendTask = {
      id: "task-pend-chk",
      kind: "modpack",
      title: "导入整合包 待决校验包（forge 1.20.1）",
      ended: true,
      result: PACK,
      steps: [{ name: "下载整合包文件", status: "done" }],
      log: ["完成"],
      pending: [
        { id: "p-trust", path: "mods/ext-a.jar", reason: "host", host: "cdn.example.org", sha1: "a".repeat(40), urls: ["https://cdn.example.org/ext-a.jar"], options: ["skip", "local", "trust"] },
        { id: "p-nosha", path: "mods/ext-nosha.jar", reason: "host", host: "cdn.example.org", sha1: "", urls: ["https://cdn.example.org/ext-nosha.jar"], options: ["skip", "local", "trust"] },
        { id: "p-loc", path: "mods/local-only.jar", reason: "nohash", options: ["skip", "local"] },
      ],
    };
    await t.state({ instReset: true, local: true, taskList: [pendTask] });
    const page = await t.open("#/task/task-pend-chk");
    const pendPosts = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/import-pending"));
    await page.waitForSelector('.tk-pnd[data-pid="p-trust"]');

    // 全选可下载项：只选有 sha1 的 p-trust，跳过缺 sha1 的 p-nosha，且不自动勾选风险确认框
    await page.click('.tk-pbar button:has-text("全选可下载项")');
    t.eq(await page.locator('.tk-pnd[data-pid="p-trust"] .tk-ck').getAttribute("aria-checked"), "false", "全选可下载项不得自动勾选信任风险");
    t.eq(await page.locator('.tk-pnd[data-pid="p-nosha"] .tk-ck').count(), 0, "缺 sha1 的外部项不得被全选为信任下载");

    // 未勾选信任直接强点应用：拦下提示并不发请求
    await page.click('.tk-pfoot button:has-text("应用所选的处理")', { force: true });
    t.ok((await page.textContent(".tk-pmsg")).includes("请先确认信任该站点的下载"), "未确认信任应拦截并提示");
    t.eq(pendPosts.length, 0, "未确认信任不得发 POST /import-pending");

    // 点「确认这些站点的风险」勾选风险框
    await page.click('.tk-pbar button:has-text("确认这些站点的风险")');
    t.eq(await page.locator('.tk-pnd[data-pid="p-trust"] .tk-ck').getAttribute("aria-checked"), "true", "确认风险按钮应勾选已选信任项");

    // 选本地代替但留空路径：强点应用拦下、标红聚焦、不发请求
    await page.click('.tk-pnd[data-pid="p-loc"] .k-seg-opt[data-value="local"]');
    await page.waitForSelector('.tk-pnd[data-pid="p-loc"] .tk-pinp');
    await page.click('.tk-pfoot button:has-text("应用所选的处理")', { force: true });
    t.ok(await page.locator('.tk-pnd[data-pid="p-loc"] .tk-pinp').evaluate(el => el.classList.contains("is-bad")), "空本地路径应标红");
    t.ok((await page.textContent(".tk-pmsg")).includes("完整路径"), "空本地路径应就地提示");
    t.eq(pendPosts.length, 0, "空本地路径不得发 POST /import-pending");

    // 填好本地路径并跳过 p-nosha 后提交成功
    await page.fill('.tk-pnd[data-pid="p-loc"] .tk-pinp', "D:\\mods\\local-only.jar");
    await page.click('.tk-pnd[data-pid="p-nosha"] .k-seg-opt[data-value="skip"]');
    await page.click('.tk-pfoot button:has-text("应用所选的处理")');
    await t.until(() => pendPosts.length === 1, "补全后应发出一次 POST /import-pending");
    await page.waitForSelector(".tk-pdone.is-info");
    t.ok((await page.textContent(".tk-pdone.is-info")).includes("已跳过 1 个文件，未安装"), "剩余仅跳过项时应展示已跳过收尾态");

    // 2) 普通完成任务（无待决文件）不拉 /import-pending，不出「没装上的文件」分段
    await t.state({
      instReset: true,
      taskList: [{
        id: "task-plain-ok",
        kind: "",
        title: "创建服务器 普通服",
        ended: true,
        result: SURV,
        steps: [{ name: "生成启动脚本", status: "done" }],
        log: ["创建完成"],
      }],
    });
    const pPlain = await t.open("#/task/task-plain-ok");
    const pendGets = watchReqs(pPlain, (r, p) => p.endsWith("/import-pending"));
    await pPlain.waitForSelector("#t-go");
    t.eq(await pPlain.locator('.tk-tabs-row .k-seg-opt:has-text("没装上的文件")').count(), 0, "无待决文件的普通任务不应出现没装上的文件分段");
    t.eq(pendGets.length, 0, "普通完成任务不应多余请求 /import-pending");

    // 3) 详情页弹窗把 pending 与 skipped 全部以本地文件处理完：页头 .in-ntc 与模组页 .ad-notice-row 均彻底消失
    await t.state({
      instReset: true,
      local: true,
      instPending: {
        [PACK]: {
          pending: [{ id: "pp1", path: "mods/a.jar", reason: "nohash", options: ["skip", "local"] }],
          skipped: [{ id: "ps1", path: "mods/b.jar", reason: "nohash", options: ["skip", "local"] }],
        },
      },
    });
    const pInst = await t.open(instUrl(PACK, "addons"));
    await pInst.waitForSelector(".in-ntc");
    await pInst.waitForSelector(".ad-notice-row");
    await pInst.click('.ad-notice-row button:has-text("处理")');
    await pInst.waitForSelector('.in-pend-row[data-pend-id="pp1"]');

    // 先用本地文件处理 pp1
    await pInst.click('.in-pend-row[data-pend-id="pp1"] button:has-text("本地文件")');
    await pInst.fill('.in-pend-row[data-pend-id="pp1"] .in-pend-in', "D:\\mods\\a.jar");
    await pInst.click('.in-pend-row[data-pend-id="pp1"] button:has-text("应用")');
    await t.until(async () => (await pInst.locator('.in-pend-row[data-pend-id="pp1"]').count()) === 0, "pp1 已处理并移除");

    // 展开已跳过处理 ps1
    await pInst.click(".in-pend-fold");
    await pInst.waitForSelector('.in-pend-row[data-pend-id="ps1"]');
    await pInst.click('.in-pend-row[data-pend-id="ps1"] button:has-text("本地文件")');
    await pInst.fill('.in-pend-row[data-pend-id="ps1"] .in-pend-in', "D:\\mods\\b.jar");
    await pInst.click('.in-pend-row[data-pend-id="ps1"] button:has-text("应用")');
    await pInst.waitForSelector('#dialogs .k-state-t1:has-text("所有文件都已处理完毕")');
    await pInst.click('#dialogs [data-key="close"]');
    await t.until(async () => (await pInst.locator(".in-ntc").count()) === 0, "全部处理完后详情页头提示应消失");
    await t.until(async () => (await pInst.locator(".ad-notice-row").count()) === 0, "全部处理完后模组页未装提示行应消失");
  },

  "导出交接包：缺目录确认新建带 mkdir、上一级不在保留弹窗与路径并叠开详情、用途与隐私提醒、Linux 路径与远程读清单保远程态": async t => {
    t.allowErrors = true;
    await t.state({ instReset: true, madeDirs: [], local: true });
    const page = await t.open(instUrl(PACK, "console"));
    await openExportFromInst(page, PACK);

    // 1) 导出用途两项说明 + 隐私警告条可见
    const tips = await page.$$eval('#dialogs .k-seg[aria-label="导出用途"] .k-seg-opt', els => els.map(e => [e.textContent.trim(), e.dataset.tip || ""]));
    t.ok(tips.length === 2 && tips[0][1].includes("接手") && tips[1][1].includes("包内文件相同"), "用途两项应各自说明导入差异：" + JSON.stringify(tips));
    t.ok((await page.textContent("#dialogs .k-dlg-warn")).includes("密码或令牌"), "隐私警告条应可见");

    // 2) 目标文件夹缺最后一级：弹出「目标文件夹不存在 / 新建并导出」，确认前不建，确认后带 mkdir: true 提交并可去任务页
    const NEW_DIR = "E:\\Exports\\新文件夹";
    await page.fill("#dialogs .k-field-in", NEW_DIR);
    await page.click('#dialogs [data-key="ok"]');
    await page.waitForSelector('#dialogs .k-dlg-title:has-text("目标文件夹不存在")');
    t.ok(!t.mock.state.lastTransferMkdir, "未点新建并导出前不得建文件夹");
    await page.click('#dialogs .k-dlg:has-text("目标文件夹不存在") [data-key="ok"]');
    await t.until(() => t.mock.state.lastTransferMkdir === NEW_DIR, "点新建并导出后应携带 mkdir: true 成功创建并导出");
    t.eq(t.mock.state.lastTransferExport.mkdir, true, "导出请求应带 mkdir: true");
    t.eq(t.mock.state.lastTransferExport.dest, NEW_DIR, "导出请求应带 dest");
    await page.waitForSelector('#toasts button:has-text("查看进度")');
    await page.click('#toasts button:has-text("查看进度")');
    await page.waitForFunction(() => location.hash === "#/task/task-transfer-out");

    // 3) 选「分享给朋友开服」提交 mode: "distributable"
    await openExportFromInst(page, PACK);
    await page.click('#dialogs .k-seg[aria-label="导出用途"] .k-seg-opt[data-value="distributable"]');
    await page.click('#dialogs [data-key="ok"]');
    await t.until(() => t.mock.state.lastTransferExport?.mode === "distributable", "分享给朋友开服应提交 mode: distributable");
    await t.until(async () => (await page.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "提交后关闭弹窗");

    // 4) 上一级不在：报错留在弹窗内、输入路径仍在；点遮罩不关；点「详情」叠开报错信息，Esc 只关顶层
    await openExportFromInst(page, PACK);
    const BAD_DIR = "Z:\\没有的盘\\新文件夹";
    await page.fill("#dialogs .k-field-in", BAD_DIR);
    await page.click('#dialogs [data-key="ok"]');
    await page.waitForSelector('#dialogs .k-dlg-title:has-text("目标文件夹不存在")');
    await page.click('#dialogs .k-dlg:has-text("目标文件夹不存在") [data-key="ok"]');
    await page.waitForSelector("#dialogs .k-dlg-err");
    t.ok((await page.textContent("#dialogs .k-dlg-err")).includes("上一级文件夹「Z:\\没有的盘」不在"), "上一级不在应在弹窗内写明原因");
    t.eq(await page.inputValue("#dialogs .k-field-in"), BAD_DIR, "报错后填过的路径应保留");
    // 点遮罩不关表单框
    await page.mouse.click(10, 80);
    await page.waitForTimeout(150);
    t.eq(await page.locator('#dialogs .k-dlg:has-text("导出「")').count(), 1, "表单弹窗点遮罩不应误关");
    // 点「详情」叠开报错信息，按 Esc 只关顶层
    await page.click('#dialogs .k-dlg-err button:has-text("详情")');
    await page.waitForSelector("#dialogs .k-raw-text");
    t.ok((await page.textContent("#dialogs .k-raw-text")).includes("Z:\\没有的盘"), "详情框应显示后端原话");
    await page.keyboard.press("Escape");
    await t.until(async () => (await page.locator("#dialogs .k-raw-text").count()) === 0, "Esc 关闭顶层报错详情");
    t.eq(await page.inputValue("#dialogs .k-field-in"), BAD_DIR, "关闭详情后导出弹窗与路径仍在");
    await page.click('#dialogs [data-key="cancel"]');

    // 5) Linux 本机：无「浏览…」，占位提示 Linux 路径，填 / 开头路径提交成功
    await t.state({ instReset: true, platform: "linux", headless: true, base: "/var/lib/minedeck", local: true });
    const pLin = await t.open(instUrl(PACK, "console"));
    await openExportFromInst(pLin, PACK);
    t.eq(await pLin.locator('#dialogs button:has-text("浏览")').count(), 0, "Linux 上导出弹窗不出浏览按钮");
    t.ok((await pLin.getAttribute("#dialogs .k-field-in", "placeholder") || "").includes("/var/lib/minedeck/exports"), "Linux 占位应示例 / 路径");
    await pLin.fill("#dialogs .k-field-in", "/var/lib/minedeck/exports");
    await pLin.click('#dialogs [data-key="ok"]');
    await t.until(() => t.mock.state.lastTransferExport?.dest === "/var/lib/minedeck/exports", "Linux 本机 / 路径应原样提交");

    // 6) Linux 远程管理员：无路径输入框，说明存缓存目录，请求不带 dest，任务页给「下载交接包」；读 /api/modcart 不破坏远程判定
    await t.state({ instReset: true, platform: "linux", headless: true, base: "/var/lib/minedeck", local: false });
    const pRem = await t.open(instUrl(PACK, "console"));
    await openExportFromInst(pRem, PACK);
    t.eq(await pRem.locator("#dialogs .k-field-in").count(), 0, "远程管理员导出弹窗不出路径输入框");
    t.ok((await pRem.textContent("#dialogs .k-field-note")).includes("缓存目录"), "远程管理员应说明保存到缓存目录");
    await pRem.click('#dialogs [data-key="ok"]');
    await t.until(() => !!t.mock.state.lastTransferExport && !("dest" in t.mock.state.lastTransferExport), "远程导出请求不应携带 dest");
    t.ok(!("mkdir" in t.mock.state.lastTransferExport), "远程导出请求也不应携带 mkdir");
    await pRem.waitForSelector('#toasts button:has-text("查看进度")');
    await pRem.click('#toasts button:has-text("查看进度")');
    await pRem.waitForSelector("#t-dl-transfer");

    // 读一次 /api/modcart（回包带 local: [] 数组），之后再开导出弹窗仍保持远程态、不出路径框
    await pRem.evaluate(async () => {
      const { api } = await import("./js/core/api.js");
      await api.get("/api/modcart");
    });
    await openExportFromInst(pRem, PACK);
    t.eq(await pRem.locator("#dialogs .k-field-in").count(), 0, "读过 /api/modcart 后远程判定不被破坏，仍不出路径输入框");

    const badErrs = t.errors.filter(e => !String(e).includes("400 (Bad Request)"));
    t.eq(badErrs, [], "除预期 400 目录校验外不应有其他页面报错");
  },

  "首页：大卡空白进详情而点更多不跳、仅损坏服不回空首页且点卡不跳、同名没建完文件夹确认框区分存放位置": async t => {
    // 1) 大卡点击空白处进详情，点击「···」只弹菜单不跳转
    await t.state({ instReset: true, local: true });
    const page = await t.open("#/");
    await page.waitForSelector(".hm-lc");
    const firstCard = page.locator(".hm-lc").first();
    const cardName = await firstCard.getAttribute("data-inst");
    await firstCard.locator(".hm-more").click();
    await page.waitForSelector("#menus .k-menu-it");
    t.eq(await page.evaluate(() => location.hash), "#/", "点更多操作弹出菜单且停在首页");
    await page.keyboard.press("Escape");
    await firstCard.locator(".hm-inner").click({ position: { x: 20, y: 20 } });
    await page.waitForFunction(n => decodeURIComponent(location.hash) === `#/inst/${n}/console`, cardName);

    // 2) 同名没建完文件夹位于不同存放位置时，确认框分别写明 item.root
    await t.state({
      instReset: true,
      local: true,
      creatingLeftovers: [
        { id: "11/half-srv", name: "half-srv", root: "移动硬盘服务器", hasWorld: true },
        { id: "22/half-srv", name: "half-srv", root: "servers", hasWorld: false },
      ],
    });
    const pLeft = await t.open("#/");
    await pLeft.waitForSelector(".hm-ntc:not([hidden])");
    await pLeft.click(".hm-ntc");
    await pLeft.waitForSelector('#menus [data-leftover-id="11/half-srv"] .hm-ndel');
    await pLeft.click('#menus [data-leftover-id="11/half-srv"] .hm-ndel');
    await pLeft.waitForSelector("#dialogs .k-dlg");
    const dlg1 = await pLeft.textContent("#dialogs .k-dlg");
    t.ok(dlg1.includes("移动硬盘服务器") && dlg1.includes("存档文件"), "第一条确认框应写明存放位置「移动硬盘服务器」：" + dlg1);
    await pLeft.click('#dialogs [data-key="cancel"]');
    await t.until(async () => (await pLeft.locator("#dialogs .k-mask:not(.is-leave)").count()) === 0, "取消关闭第一条确认框");

    // 首个弹窗标记为离场后还在 DOM 中，完全移除后再打开同名文件夹的第二个确认框。
    await pLeft.waitForSelector("#dialogs .k-dlg", { state: "detached" });
    await pLeft.click(".hm-ntc");
    await pLeft.waitForSelector('#menus [data-leftover-id="22/half-srv"] .hm-ndel');
    await pLeft.click('#menus [data-leftover-id="22/half-srv"] .hm-ndel');
    await pLeft.waitForSelector("#dialogs .k-dlg");
    const dlg2 = await pLeft.textContent("#dialogs .k-dlg");
    t.ok(dlg2.includes("servers") && !dlg2.includes("移动硬盘服务器"), "第二条确认框应区分存放位置「servers」：" + dlg2);
    await pLeft.click('#dialogs [data-key="cancel"]');

    // 3) 只有损坏服务器、没有正常实例时，首页不得落回空首页，且点击损坏卡片空白处不跳转
    const pBk = await t.open("#/", {
      setup: async ctx => {
        await ctx.route("**/api/instances", route => {
          if (route.request().method() !== "GET") return route.continue();
          return route.fulfill({
            status: 200,
            contentType: "application/json",
            body: JSON.stringify({
              ok: true,
              data: [],
              duplicates: [],
              broken: [{ id: "broken-only", folder: "bad-srv", reason: "unexpected end of JSON input" }],
              local: true,
            }),
          });
        });
      },
    });
    await pBk.waitForSelector('.hm-rc.is-broken[data-broken-id="broken-only"]');
    t.eq(await pBk.locator(".hm-empty").count(), 0, "仅有损坏服时不应落回空首页");
    await pBk.click('.hm-rc.is-broken[data-broken-id="broken-only"] .hm-rc-nm');
    await pBk.waitForTimeout(200);
    t.eq(await pBk.evaluate(() => location.hash), "#/", "点击损坏配置小块空白处不应跳转");
  },

  "新建向导防误操作：非法端口拦截不发请求、关白名单发 false、取消任务中性态且返回修改只恢复一次、热门清单失败不弹窗且不拦下一步": async t => {
    t.allowErrors = true;
    await t.state({ instReset: true, modCart: { reset: true } });
    const page = await t.open("#/new");
    const creates = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/instances");

    // 1) 热门清单加载失败：列表区说明并给重试，不弹右上角报错 toast；向导下一步照常可点
    await page.route("**/api/modcart/search*", route => route.fulfill({
      status: 502,
      contentType: "application/json",
      body: JSON.stringify({ ok: false, error: "Modrinth 连接超时" }),
    }));
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-browse .k-state");
    t.eq(await page.locator("#toasts .k-toast.is-err").count(), 0, "热门清单加载失败只在列表区提示，不得弹右上角报错");
    t.eq(await page.getAttribute("#wnav .wbtn-next", "aria-disabled"), null, "热门清单失败时向导下一步照常可点");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#nw-port");

    // 2) 非法端口（70000 / 0 / abc）就地标红拦截下一步，不发 /api/instances
    await page.fill(".s3-ie.is-title", "非法端口拦截服");
    await page.click("#nw-eula .k-sw");
    for (const bad of ["70000", "0", "abc"]) {
      await page.fill("#nw-port", bad);
      t.eq(await page.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", `非法端口 ${bad} 下一步应置灰`);
      await page.click("#wnav .wbtn-next", { force: true });
      t.ok(await page.locator("#nw-port").evaluate(el => el.classList.contains("is-bad")), `非法端口 ${bad} 输入框应标红`);
      t.eq(await page.locator(".np-root").count(), 0, `非法端口 ${bad} 不得进入下一步`);
    }
    t.eq(creates.length, 0, "拦截期间不应发出建服请求");

    // 3) 改为合法端口，保持白名单关闭，提交到已取消任务：断言 whitelist: false、中性取消态与返回修改只消费一次
    await page.fill("#nw-port", "25610");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.route("**/api/tasks/task-1", route => route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        ok: true,
        data: {
          id: "task-1",
          title: "创建服务器 非法端口拦截服",
          steps: [{ name: "下载服务端核心", status: "done" }, { name: "写入配置文件", status: "cancelled" }],
          ended: true,
          cancelled: true,
          error: "已取消，没有创建服务器",
          canRetry: false,
          log: ["已取消"],
        },
      }),
    }));
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash === "#/task/task-1");
    t.eq(creates.length, 1, "发出一次建服请求");
    t.eq(creates[0].body.whitelist, false, "白名单保持关闭时请求体应显式发 whitelist: false");

    await page.waitForSelector("#t-back-edit");
    t.eq(await page.locator(".tk-fail").count(), 0, "取消态不得显示红色失败框");
    t.ok((await page.textContent("#t-title")).includes("已取消"), "取消态页头应为中性的已取消");
    await page.click("#t-back-edit");
    await page.waitForFunction(() => location.hash === "#/new");
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector("#nw-port");
    t.eq(await page.inputValue(".s3-ie.is-title"), "非法端口拦截服", "首次返回修改应恢复名称");
    t.eq(await page.inputValue("#nw-port"), "25610", "首次返回修改应恢复端口");

    // 再次从首页重新打开 #/new：草稿已消费，不再重复恢复旧值
    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".hm-hd");
    await page.evaluate(() => { location.hash = "#/new"; });
    await wizardToConfig(page, { play: "vanilla" });
    t.ok((await page.inputValue(".s3-ie.is-title")) !== "非法端口拦截服", "返回修改草稿只应恢复一次");

    const badErrs = t.errors.filter(e => !String(e).includes("502 (Bad Gateway)"));
    t.eq(badErrs, [], "除预期 502 搜索失败外不应有其他页面报错");
  },

  "导入地图存档：换版本重算计划并复位升级开关、不在列表版本不预选、换源丢旧扫描、带清单衔接、白名单与完整参数及 409 回跳": async t => {
    t.allowErrors = true;
    await t.state({ instReset: true, modCart: { reset: true }, world: { reset: true }, taskStage: 4 });
    const page = await t.open("#/import/map");
    const plans = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/world/plan");
    const discards = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/world/discard");
    const creates = watchReqs(page, (r, p) => r.method() === "POST" && p === "/api/instances");

    // 1) 先上传 1.19.3 地图（不在可选版本列表中）：落到兼容核对开关且未确认前下一步禁用
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("map-1193.zip", "1193"));
    await page.waitForSelector(".imp-cov");
    const firstScanId = t.mock.state.world.lastScan?.id || "";
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-vrow");
    await page.waitForSelector("#imp-map-ack .k-sw");
    t.eq(await page.locator('.s3-vrow[data-ver="1.19.3"]').count(), 0, "版本列表中不存在 1.19.3");
    t.eq(await page.getAttribute("#imp-map-ack .k-sw", "aria-checked"), "false", "地图版本不在列表时默认不勾选兼容确认");
    t.eq(await page.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "未确认版本兼容前下一步应禁用");

    // 2) 退回第 0 步换另一张地图（1.19.4 天空之城）：旧 scanId 应发 /api/world/discard 清理
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector('.imp-cov button[aria-label="重新选择地图"]');
    await page.click('.imp-cov button[aria-label="重新选择地图"]');
    await t.until(() => discards.some(d => d.body?.scanId === firstScanId), "替换地图来源应调用 /api/world/discard 清理旧扫描");

    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("skycity.zip", "sky"));
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');

    // 3) 切到 1.21.4 勾选升级确认开关 -> 再切到 1.21.1：重新触发 /api/world/plan 且升级确认开关复位为未勾选
    await page.click('.s3-vrow[data-ver="1.21.4"]');
    await page.waitForSelector("#imp-map-ack .k-sw");
    await page.click("#imp-map-ack .k-sw");
    t.eq(await page.getAttribute("#imp-map-ack .k-sw", "aria-checked"), "true", "已勾选 1.21.4 升级确认");
    const plansBeforeSwitch = plans.length;
    await page.click('.s3-vrow[data-ver="1.21.1"]');
    await t.until(() => plans.length > plansBeforeSwitch && plans[plans.length - 1].body.mc === "1.21.1", "切换版本应重新请求 /api/world/plan");
    await page.waitForSelector("#imp-map-ack .k-sw");
    t.eq(await page.getAttribute("#imp-map-ack .k-sw", "aria-checked"), "false", "切换版本后升级确认开关必须复位未勾选");
    t.eq(await page.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "复位后未重新确认前下一步应拦截");
    await page.click("#imp-map-ack .k-sw");
    await page.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");

    // 4) 第 3 步选一个插件加入草稿清单，第 4 步先用被外部占用的端口触发 409 portBusy 回跳标红，改端口后成功提交并衔接 B3-20
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".mc-card .mc-add");
    await page.click(".mc-card .mc-add");
    await page.waitForSelector(".mc-crow");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    await t.state({ otherPorts: { 25620: "java.exe" } });
    await page.fill(".s3-ie.is-title", "地图带清单服");
    await page.fill("#imp-port", "25620");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-wt-wl .k-sw");
    await page.click(".s3-wt-wl .k-sw");

    // 第一次提交：25620 被外部占用 -> 409 portBusy 回跳配置步标红端口，不建服
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port.is-bad");
    t.ok((await page.textContent(".s3-g-port .s3-fld-note")).includes("25620"), "地图导入遇 409 portBusy 应回跳配置步并标红提示");

    // 改为空闲端口再次提交 -> 核对完整请求体参数并自动衔接待装清单安装
    await page.fill("#imp-port", "25621");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-wt-wl .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForFunction(() => location.hash === "#/task/task-cart", null, { timeout: 8000 });

    const req = creates[creates.length - 1].body;
    t.ok(!!req.worldPlan && req.worldAck === true, "应携带 worldPlan 与 worldAck: true：" + JSON.stringify(req));
    t.eq(req.core, "paper", "应携带所选 core");
    t.eq(req.mc, "1.21.1", "应携带所选 mc");
    t.eq(req.gamemode, "adventure", "应携带预填的 gamemode");
    t.eq(req.whitelist, true, "地图导入开启白名单应提交 whitelist: true");
    t.eq(t.mock.state.modcart.lastInstall?.inst, "地图带清单服", "带待装清单的地图建服完成后应自动衔接安装");

    const badErrs = t.errors.filter(e => !String(e).includes("409 (Conflict)"));
    t.eq(badErrs, [], "除预期 409 冲突外不应有其他页面报错");
  },

  "导入整合包与交接包：未同意 EULA 拦截不发请求、返回修改保留全部选项并二次提交、整合包 409 端口冲突回跳标红": async t => {
    t.allowErrors = true;
    // 1) 导入交接包：未选包拦截；未同意 EULA 强点不发 /api/transfer/import；失败返回修改保留 EULA/端口/Java 并验证二次提交请求体
    await t.state({
      instReset: true,
      stage3: {
        tasks: {
          "t-tr-fail-2": {
            id: "t-tr-fail-2",
            title: "导入交接包失败",
            kind: "transfer-in",
            steps: [{ name: "解包", status: "error" }],
            ended: true,
            error: "磁盘写入失败",
            canRetry: false,
            log: ["❌ 磁盘写入失败"],
          },
        },
      },
    });
    const pTr = await t.open("#/import/transfer");
    const trPosts = watchReqs(pTr, (r, p) => r.method() === "POST" && p === "/api/transfer/import");
    let trHit = 0;
    await pTr.route("**/api/transfer/import", route => {
      trHit++;
      if (trHit === 1) {
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ ok: true, data: { taskId: "t-tr-fail-2" } }) });
      }
      return route.continue();
    });
    await pTr.waitForSelector(".imp-dz");
    t.eq(await pTr.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "未选交接包时下一步置灰");
    await pTr.setInputFiles('input[type="file"]', fakeZip("tr-1.mdpack", "tr1"));
    await pTr.waitForSelector(".imp-strip.is-warn");
    t.ok((await pTr.textContent(".imp-facts")).includes("不导入"), "交接包摘要应列出不导入项");
    t.ok((await pTr.textContent(".imp-strip.is-warn")).includes("可信来源"), "交接包摘要应展示可信来源警告");

    await pTr.click("#wnav .wbtn-next");
    await pTr.waitForSelector("#imp-eula");
    await pTr.click("#wnav .wbtn-next", { force: true });
    t.eq(trPosts.length, 0, "未同意 EULA 强点导入不得发 /api/transfer/import");

    await pTr.fill(".s3-ie.is-title", "交接二次提交服");
    await pTr.fill("#imp-port", "25631");
    await pTr.waitForSelector('.imp-jrow[data-java-major="21"]');
    await pTr.click('.imp-jrow[data-java-major="21"]');
    await pTr.click("#imp-eula .k-sw");
    await pTr.click("#wnav .wbtn-next");
    await pTr.waitForFunction(() => location.hash === "#/task/t-tr-fail-2");
    await pTr.waitForSelector("#t-back-edit");
    await pTr.click("#t-back-edit");
    await pTr.waitForSelector(".imp-dz");
    await pTr.setInputFiles('input[type="file"]', fakeZip("tr-2.mdpack", "tr2"));
    await pTr.waitForSelector(".imp-cov");
    await pTr.click("#wnav .wbtn-next");
    await pTr.waitForSelector("#imp-eula");
    t.eq(await pTr.getAttribute("#imp-eula .k-sw", "aria-checked"), "true", "交接包返回修改后 EULA 开关应保持勾选");
    await pTr.click("#wnav .wbtn-next");
    await pTr.waitForFunction(() => location.hash === "#/task/task-transfer-in");
    await pTr.waitForSelector("#t-go");
    t.eq(trPosts.length, 2, "二次提交应发出第二次 /api/transfer/import");
    t.eq(trPosts[1].body.name, "交接二次提交服", "二次提交应保留名称");
    t.eq(trPosts[1].body.port, 25631, "二次提交应保留端口");
    t.eq(trPosts[1].body.javaMajor, 21, "二次提交应保留 Java 21");
    t.eq(trPosts[1].body.eula, true, "二次提交应保留 eula: true");

    // 2) 导入整合包：返回修改保留 localSource / allowFlight / onlineMode / whitelist / whitelistPlayers，并验证 409 portBusy 回跳标红
    await t.state({
      instReset: true,
      otherPorts: { 25640: "java.exe" },
      stage3: {
        tasks: {
          "t-mp-ret-all": {
            id: "t-mp-ret-all",
            title: "导入整合包失败",
            kind: "modpack",
            steps: [{ name: "下载整合包文件", status: "error" }],
            ended: true,
            error: "网络超时",
            canRetry: false,
            log: ["❌ 网络超时"],
          },
        },
      },
    });
    const pMp = await t.open("#/import/modpack");
    const mpPosts = watchReqs(pMp, (r, p) => r.method() === "POST" && p === "/api/import/modpack/create");
    let mpHit = 0;
    await pMp.route("**/api/pickdir", route => route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ ok: true, data: { path: "D:\\LocalModsRet" } }) }));
    await pMp.route("**/api/import/modpack/create", route => {
      mpHit++;
      if (mpHit === 1) {
        return route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ ok: true, data: { taskId: "t-mp-ret-all" } }) });
      }
      return route.continue();
    });
    await pMp.waitForSelector(".imp-dz");
    await pMp.setInputFiles('input[type="file"]', fakeZip("opt-ret.mrpack", "mpr1"));
    await pMp.waitForSelector("#imp-pend-strip");
    await pMp.click("#imp-pend-strip button");
    await pMp.waitForFunction(() => document.querySelector("#imp-pend-strip button")?.textContent.includes("已选本地来源"));
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForSelector("#imp-port");
    await pMp.fill(".s3-ie.is-title", "整合包全字段服");
    await pMp.fill("#imp-port", "25640");
    await pMp.click('[aria-label="允许飞行"] .k-seg-opt[data-value="0"]');
    await pMp.click("#imp-eula .k-sw");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForSelector(".s3-wt-on .k-sw");
    await pMp.click(".s3-wt-on .k-sw");
    await pMp.click(".s3-wt-wl .k-sw");
    await pMp.fill(".s3-wlin", "Steve");
    await pMp.keyboard.press("Enter");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForFunction(() => location.hash === "#/task/t-mp-ret-all");

    // 返回修改 -> 重选文件 -> 提交遇 409 portBusy（25640 被占用）回跳标红 -> 改端口 25641 后成功提交且全字段仍在
    await pMp.click("#t-back-edit");
    await pMp.waitForSelector(".imp-dz");
    await pMp.setInputFiles('input[type="file"]', fakeZip("opt-ret-2.mrpack", "mpr2"));
    await pMp.waitForSelector("#imp-pend-strip");
    t.ok((await pMp.textContent("#imp-pend-strip")).includes("已选本地来源"), "返回修改应保留已选 localSource");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForSelector("#imp-port");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForSelector(".s3-wt-wl .k-sw");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForSelector("#imp-port.is-bad");
    t.ok((await pMp.textContent(".s3-g-port .s3-fld-note")).includes("25640"), "整合包提交遇 409 portBusy 应回跳配置步标红提示");

    await pMp.fill("#imp-port", "25641");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForSelector(".s3-wt-wl .k-sw");
    await pMp.click("#wnav .wbtn-next");
    await pMp.waitForFunction(() => location.hash.startsWith("#/task/task-mp-"));

    const finalBody = mpPosts[mpPosts.length - 1].body;
    t.eq(finalBody.localSource, "D:\\LocalModsRet", "二次提交应保留 localSource");
    t.eq(finalBody.allowFlight, false, "二次提交应保留 allowFlight: false");
    t.eq(finalBody.onlineMode, true, "二次提交应保留 onlineMode: true");
    t.eq(finalBody.whitelist, true, "二次提交应保留 whitelist: true");
    t.eq(finalBody.whitelistPlayers, ["Steve"], "二次提交应保留白名单玩家");
    t.eq(finalBody.port, 25641, "改端口后应提交 25641");

    const badErrs = t.errors.filter(e => !String(e).includes("409 (Conflict)"));
    t.eq(badErrs, [], "除预期 409 冲突外不应有其他页面报错");
  },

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
    // 打开时上一次端口被占的横幅还在，等它换成这一次的原因再数
    await t.until(async () => ((await p2.locator(".in-ntc").first().textContent()) || "").includes("找不到这台服务器用的 Java"), "横幅应换成这一次的原因");
    t.eq(await p2.locator('.in-ntc button:has-text("改端口")').count(), 0, "非端口原因启动失败不应出现改端口按钮");
  },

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
    await page.click(`.hm-lc[data-inst="${PACK}"] .hm-more`);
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

  "新建向导：刚点「加入」、清单还没回来就点下一步，等它落定再走，那一项照样自动装上": async t => {
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 4 });
    const page = await t.open("#/new");
    await wizardToPaperCart(page);
    await holdPost(page, "**/api/modcart", async () => {
      await page.click(".mc-card .mc-add");
      await page.click("#wnav .wbtn-next");
    }, async () => {
      await page.waitForTimeout(200);
      t.eq(await page.locator(".s3-cov").count(), 0, "没落定以前还停在选插件这一步");
      t.eq(await page.getAttribute("#wnav .wbtn-next", "aria-disabled"), "true", "等的时候下一步灰着");
    });
    await page.waitForSelector(".s3-cov");
    // 回去再拖一个本地文件，没传完就点下一步：同样等它落定
    await page.click("#wnav .wbtn-back");
    await page.waitForSelector(".mc-crow");
    await holdPost(page, "**/api/modcart/local", async () => {
      await page.setInputFiles('.mc-cart input[type="file"]', fakeJar("quick-1.0.jar"));
      await page.click("#wnav .wbtn-next");
    }, async () => {
      await page.waitForTimeout(200);
      t.eq(await page.locator(".s3-cov").count(), 0, "本地文件没传完以前还停在这一步");
    });
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "手快的服");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.click("#wnav .wbtn-next");
    await t.until(() => !!t.mock.state.modcart.lastInstall, "建好以后自动接着装", 6000);
    t.eq(t.mock.state.modcart.lastInstall.expect.length, 1, "刚加的那一项在内");
    t.eq(t.mock.state.modcart.lastInstall.copied, 1, "刚传的本地文件也在内");
  },

  "导入整合包、导入地图：点了创建马上切走，后来失败了才清掉暂存的那一份，并报出来；地图成功时不清": async t => {
    t.allowErrors = true; // 故意回 409
    await t.state({ instReset: true });
    const page = await t.open("#/import/modpack");
    await page.waitForSelector(".imp-dz");
    await page.setInputFiles('input[type="file"]', fakeZip("leave-fail.mrpack", "lf"));
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector("#imp-port");
    await page.fill(".s3-ie.is-title", "切走才失败");
    await page.click("#imp-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-link");
    let release;
    const gate = new Promise(r => { release = r; });
    await page.route("**/api/import/modpack/create", async route => {
      await gate;
      await route.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ ok: false, error: "磁盘空间不够" }) });
    });
    await page.click("#wnav .wbtn-next");
    await page.evaluate(() => { location.hash = "#/"; });
    await page.waitForSelector(".hm-hd");
    t.eq(t.mock.state.stage3.modpackDiscards, [], "请求没回来以前不清");
    release();
    await page.waitForSelector('.k-toast.is-err:has-text("导入整合包失败")');
    await t.until(() => t.mock.state.stage3.modpackDiscards.length === 1, "失败以后清掉暂存的整合包");

    // 地图：在途切走时不清这次检测，建起来了也不清
    await t.state({ instReset: true, taskStage: 1 });
    const p2 = await t.open("#/import/map");
    await p2.waitForSelector("#imp-map-launchers");
    await p2.click("#imp-map-launchers");
    await p2.click('.imp-svr[data-save-folder="Survival3"]');
    await p2.waitForSelector(".imp-cov");
    await p2.click("#wnav .wbtn-next");
    await p2.waitForSelector(".s3-vrow.is-on");
    await p2.click('.s3-play[data-play="vanilla"]');
    await p2.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    await p2.waitForFunction(() => document.querySelector("#wnav .wbtn-next")?.getAttribute("aria-disabled") !== "true");
    await p2.click("#wnav .wbtn-next");
    await p2.waitForSelector("#imp-port");
    await p2.fill(".s3-ie.is-title", "切走的地图服");
    await p2.click("#imp-eula .k-sw");
    await p2.click("#wnav .wbtn-next");
    await p2.waitForSelector(".s3-link");
    const before = t.mock.state.world.discards.length;
    await holdPost(p2, "**/api/instances", () => p2.click("#wnav .wbtn-next"), async () => {
      await p2.evaluate(() => { location.hash = "#/"; });
      await p2.waitForSelector(".hm-hd");
    });
    await t.until(() => t.mock.state.lastCreate?.name === "切走的地图服", "后端照样收到建服请求");
    await p2.waitForTimeout(200);
    t.eq(t.mock.state.world.discards.length, before, "正在用的那次地图检测不能清");
  },

  "用地图开服：照地图的版本选好的那一行滚到看得见，不停在列表最上面": async t => {
    await t.state({ instReset: true });
    const page = await t.open("#/import/map");
    await page.waitForSelector("#imp-map-launchers");
    await page.click("#imp-map-launchers");
    await page.click('.imp-svr[data-save-folder="Survival3"]');
    await page.waitForSelector(".imp-cov");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-vrow.is-on");
    await page.click('.s3-play[data-play="vanilla"]');
    await page.waitForSelector('.s3-vrow[data-ver="1.19.4"].is-on');
    const seen = await page.evaluate(() => {
      const row = document.querySelector(".s3-vrow.is-on"), list = row.closest(".s3-list");
      const r = row.getBoundingClientRect(), l = list.getBoundingClientRect();
      return { scrolls: list.scrollHeight > list.clientHeight + 1, top: r.top >= l.top - 1, bottom: r.bottom <= l.bottom + 1 };
    });
    t.eq(seen, { scrolls: true, top: true, bottom: true }, "列表长到要滚，选中的那一行在框里");
  },

  "新建向导：刚进选插件这一步、清单还没读回来就点「加入」，晚到的旧清单不盖掉刚加的；没读回来就走的，不带没看过的": async t => {
    await t.state({ instReset: true, modCart: { reset: true }, taskStage: 4 });
    const page = await t.open("#/new");
    // 头一次读清单：后端当场答（那时还是空的），送到页面晚一步
    let release, held = false;
    const gate = new Promise(r => { release = r; });
    await page.route("**/api/modcart?*", async route => {
      if (held || route.request().method() !== "GET") return route.continue();
      held = true;
      const resp = await route.fetch();
      await gate;
      await route.fulfill({ response: resp });
    });
    await wizardToPaperCart(page);
    await t.until(() => held, "读清单的请求扣住了");
    await page.click(".mc-card .mc-add");
    await page.waitForSelector(".mc-crow");
    const again = page.waitForResponse(r => r.request().method() === "GET" && r.url().includes("/api/modcart?") && r.ok());
    release();
    await again;
    await page.waitForTimeout(200);
    t.eq(await page.locator(".mc-crow").count(), 1, "晚到的旧清单没有盖掉刚加的");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".s3-cov");
    await page.fill(".s3-ie.is-title", "慢网的服");
    await page.click("#nw-eula .k-sw");
    await page.click("#wnav .wbtn-next");
    await page.waitForSelector(".np-root");
    await page.click("#wnav .wbtn-next");
    await t.until(() => !!t.mock.state.modcart.lastInstall, "建好以后自动接着装", 6000);
    t.eq(t.mock.state.modcart.lastInstall.expect.length, 1, "刚加的那一项在内");

    // 清单里有别处留下的东西，还没读回来、人没看到就点了下一步：不等它读完，也不把里面的当成看过的
    await t.state({ instReset: true, modCart: { reset: true, draft: [{ projectId: "vault", slug: "vault", title: "Vault", kind: "plugin", pickedCore: "paper", pickedMc: "1.21.4" }] }, taskStage: 4 });
    const p2 = await t.ctx.newPage();
    p2.setDefaultTimeout(5000);
    await p2.route("**/api/modcart?*", () => {}); // 一直不回
    await p2.goto(t.url("/#/new"));
    await wizardToPaperCart(p2);
    await p2.click("#wnav .wbtn-next");
    await p2.waitForSelector(".s3-cov");
    await p2.fill(".s3-ie.is-title", "没看过清单的服");
    await p2.click("#nw-eula .k-sw");
    await p2.click("#wnav .wbtn-next");
    await p2.waitForSelector(".np-root");
    await p2.click("#wnav .wbtn-next");
    await p2.waitForFunction(() => location.hash.startsWith("#/task/"));
    await p2.waitForTimeout(800);
    t.eq(t.mock.state.modcart.lastInstall, null, "没看过的不自动装");
  },

  "插件页：刚点「加入」、清单还没回来就点「全部安装」，等它落定再装，不会当成别处改过被拦": async t => {
    await t.state({ instReset: true, modCart: { reset: true, insts: { [PACK]: [{ projectId: "cloth-config", slug: "cloth-config", title: "Cloth Config API", kind: "mod" }] } } });
    const page = await t.open(instUrl(PACK, "addons"));
    const installs = watchReqs(page, (r, p) => r.method() === "POST" && p.endsWith("/modcart/install"));
    await page.waitForSelector('.mc-crow[data-rk="mr:cloth-config"]');
    await page.click('.k-seg[aria-label="视图切换"] .k-seg-opt[data-value="add"]');
    await page.waitForSelector('.mc-card[data-pid="jei"]');
    await holdPost(page, "**/api/modcart", async () => {
      await page.click('.mc-card[data-pid="jei"] .mc-add');
      await page.click(".mc-install-btn");
    }, async () => {
      await page.waitForTimeout(200);
      t.eq(installs.length, 0, "没落定以前不发安装");
    });
    await t.until(() => installs.length === 1, "落定以后发安装");
    t.eq(installs[0].body.expect.slice().sort(), ["cloth-config", "jei"], "带的是落定以后的清单");
    await t.until(() => (t.mock.state.modcart.lastInstall || {}).inst === PACK, "后端核对得上、收下了这次安装");
  },

  "插件页：新建时没装上的草稿把每一项都列出来，本地文件写在前面并注明": async t => {
    const mod = id => ({ projectId: id, slug: id, title: id, kind: "mod", pickedCore: "forge", pickedMc: "1.20.1" });
    await t.state({ instReset: true, modCart: { reset: true, draft: ["jei", "create", "architectury", "cloth-config"].map(mod), draftInst: PACK } });
    const page = await t.open(instUrl(PACK, "addons"));
    // 别的窗口往草稿里塞了一个本地文件
    const fd = new FormData();
    fd.append("core", "forge");
    fd.append("mc", "1.20.1");
    fd.append("file", new Blob([Buffer.from("PK\x03\x04other", "latin1")]), "other-window.jar");
    t.ok((await fetch(t.url("/api/modcart/local"), { method: "POST", headers: { "X-Token": "mock" }, body: fd })).ok, "另一个窗口加上了本地文件");
    await page.reload();
    await page.waitForSelector(".ad-draft-box");
    const txt = await page.textContent(".ad-draft-sub");
    for (const n of ["other-window", "（本地文件）", "jei", "create", "architectury", "cloth-config"]) t.ok(txt.includes(n), `「${n}」要写出来：${txt}`);
    t.ok(txt.indexOf("other-window") < txt.indexOf("jei"), "本地文件写在最前面：" + txt);
  },
};
